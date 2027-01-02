/* Pane-local special views: workspace search, Man, Samples, Options, Messages and Buffers.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* File-local forward declarations. */
static const ServicePane *host_man_target_pane(Host *h);
static void host_man_bury_ui(Host *h, const char *source);
static void host_samples_log_status(Host *h, const char *source);
static void host_options_log_status(Host *h, const char *source);
static int host_options_reload(Host *h, const char *source);
static void host_options_ensure_visible(Host *h);
static int host_builtin_entry_kind(const ServiceViewEntry *e);
static void host_options_close_ui(Host *h, const char *source,
                                  const char *action);
static const ServicePane *host_special_target_pane(Host *h);
static void host_special_add_pane(Host *h, const char *pane_id);
static void host_special_remove_pane(Host *h, const char *pane_id);
static void host_special_clear_panes(Host *h);
static void host_special_begin(Host *h, int kind, const char *pane_id);
static int host_special_pane_in_view(const ServiceView *v,
                                     const char *pane_id);
static const ServicePane *host_buffers_target_pane(Host *h);
static void host_buffers_close_ui(Host *h, const char *source,
                                  const char *action);
static int host_buffers_refresh(Host *h, const char *source);
static void host_buffers_filter_changed(Host *h, const char *event,
                                        const char *source);
static const ServicePane *host_describe_target_pane(Host *h);
static void host_describe_close_ui(Host *h, const char *source,
                                   const char *action);
static void host_about_close_ui(Host *h, const char *source,
                                const char *action);
static void host_test_buf_close_ui(Host *h, const char *source,
                                   const char *action);
static void host_test_buf_build_layout(const Host *h, const char *pane,
                                       int content_cols,
                                       HostTestBufLayout *lay);
typedef struct {
  HostTestBufLayout lay;
  const ServicePane *p;
  char pane[HOST_TEST_BUF_PANE_CAP];
  int x0;
  int x1;
  int y0;
  int y1;
  int content_y0;
  int content_rows;
  int content_bottom;
  int cols;
  int scroll;
  int pane_x1;
  int has_sb;
  HostScrollbarGeom sb;
} HostTestBufHit;
static int host_test_buf_active_geom(Host *h, HostTestBufHit *g);
static void host_describe_command_close_ui(Host *h, const char *source,
                                           const char *action);
static void host_describe_bindings_close_ui(Host *h, const char *source,
                                            const char *action);
static void host_messages_close_ui(Host *h, const char *source,
                                   const char *action);
static void host_attention_close_ui(Host *h, const char *source,
                                   const char *action);
static void host_messages_log_status(Host *h, const char *source);
static void host_messages_log_list(Host *h, const char *source);
static void host_search_resolve_dir(const Host *h, char *abs, size_t cap);



/* ---------- native workspace search (async read-only UI) ---------- */

static int host_search_option_recurse(const Host *h) {
  int i;

  if (!h)
    return 0;
  for (i = 0; i < h->options.count; i++) {
    const HostOption *o = &h->options.items[i];

    if (strcmp(o->name, "core.search.files.recurse") == 0 &&
        o->value && o->value->kind == PJ_BOOL)
      return o->value->boolean ? 1 : 0;
  }
  return 0;
}

int host_search_files_recurse_default(const Host *h) {
  return host_search_option_recurse(h);
}

int host_search_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_SEARCH;
}

static const ServicePane *host_search_target_pane(Host *h) {
  if (!host_search_active(h))
    return NULL;
  return host_special_target_pane(h);
}

static int host_search_body_rows(Host *h) {
  const ServicePane *p = host_search_target_pane(h);
  int rows;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  /* The first content row carries the query/state header. */
  if (rows > 1)
    rows--;
  if (rows < 1)
    rows = 1;
  return rows;
}

static void host_search_ensure_visible(Host *h) {
  int count;
  int sel;
  int body;
  int max_scroll;
  int before;

  if (!h)
    return;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  sel = h->search.selection;
  if (count <= 0) {
    h->search.selection = 0;
    h->search.scroll_top = 0;
    return;
  }
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->search.selection = sel;
  body = host_search_body_rows(h);
  max_scroll = count > body ? count - body : 0;
  before = h->search.scroll_top;
  if (h->search.scroll_top < 0)
    h->search.scroll_top = 0;
  if (h->search.scroll_top > max_scroll)
    h->search.scroll_top = max_scroll;
  if (sel < h->search.scroll_top)
    h->search.scroll_top = sel;
  if (sel >= h->search.scroll_top + body)
    h->search.scroll_top = sel - body + 1;
  if (h->search.scroll_top < 0)
    h->search.scroll_top = 0;
  if (h->search.scroll_top > max_scroll)
    h->search.scroll_top = max_scroll;
  if (h->svc && host_search_active(h) && h->search.scroll_top != before)
    host_builtin_scroll_sync_ui(h, h->search.scroll_top, "search");
}

static int host_search_open_result_view(Host *h, const char *source) {
  const char *view;
  const char *kind;

  if (!h || !h->svc)
    return 0;
  if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_SEARCH,
                            source ? source : "search", "open", 0))
    return 0;
  view = host_special_builtin_view_id(h, HOST_SPECIAL_VIEW_SEARCH);
  kind = h->search.kind == HOST_SEARCH_KIND_BUFFERS
             ? "buffers"
             : (h->search.kind == HOST_SEARCH_KIND_LINES ? "lines"
                                                         : "files");
  printf("info search_view action=open pane=%s view=\"%s\" kind=%s source=%s\n",
         h->special.pane[0] ? h->special.pane : "-",
         view ? view : "", kind, source ? source : "");
  fflush(stdout);
  return 1;
}

static void host_search_history_log(const Host *h, int kind, const char *action,
                                    int index, int count) {
  (void)h;
  printf("info search_history kind=%s hist=%s action=%s index=%d count=%d\n",
         kind == HOST_SEARCH_KIND_FILES ? "files" : "lines",
         kind == HOST_SEARCH_KIND_FILES ? "search files" : "search lines",
         action ? action : "", index, count);
  fflush(stdout);
}

static void host_search_history_add(Host *h, int kind, const char *query) {
  char (*hist)[HOST_SEARCH_HISTORY_TEXT_CAP];
  int *countp;
  int count;
  int i;

  if (!h || !query || !query[0])
    return;
  if (kind == HOST_SEARCH_KIND_FILES) {
    hist = h->search.hist_files;
    countp = &h->search.hist_files_count;
  } else {
    hist = h->search.hist_lines;
    countp = &h->search.hist_lines_count;
  }
  count = *countp;
  if (count > 0 && strcmp(hist[0], query) == 0)
    return;
  if (count < HOST_SEARCH_HISTORY_MAX)
    count++;
  for (i = count - 1; i > 0; i--)
    memcpy(hist[i], hist[i - 1], sizeof(hist[i]));
  snprintf(hist[0], sizeof(hist[0]), "%s", query);
  *countp = count;
  host_prompt_history_save(h);
}

void host_search_history_recall(Host *h, int dir) {
  char (*hist)[HOST_SEARCH_HISTORY_TEXT_CAP];
  int count;
  int kind;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "search-query") != 0)
    return;
  kind = h->search.kind;
  if (kind == HOST_SEARCH_KIND_FILES) {
    hist = h->search.hist_files;
    count = h->search.hist_files_count;
  } else {
    hist = h->search.hist_lines;
    count = h->search.hist_lines_count;
  }
  if (count <= 0) {
    host_search_history_log(h, kind, dir < 0 ? "prev_empty" : "next_empty", -1, 0);
    return;
  }
  if (dir < 0) {
    if (h->host_prompt_history_index < 0) {
      snprintf(h->host_prompt_draft, sizeof(h->host_prompt_draft), "%s",
               h->host_prompt_text);
      h->host_prompt_history_index = 0;
    } else if (h->host_prompt_history_index < count - 1) {
      h->host_prompt_history_index++;
    } else {
      return;
    }
    host_prompt_set_text(h, hist[h->host_prompt_history_index],
                         strlen(hist[h->host_prompt_history_index]));
  } else {
    if (h->host_prompt_history_index < 0)
      return;
    if (h->host_prompt_history_index > 0) {
      h->host_prompt_history_index--;
      host_prompt_set_text(h, hist[h->host_prompt_history_index],
                           strlen(hist[h->host_prompt_history_index]));
    } else {
      h->host_prompt_history_index = -1;
      host_prompt_set_text(h, h->host_prompt_draft,
                           strlen(h->host_prompt_draft));
    }
  }
  host_prompt_log(h, "history");
  host_search_history_log(h, kind, dir < 0 ? "prev" : "next",
                          h->host_prompt_history_index, count);
  h->redraw_needed = 1;
}

static void host_search_log_result(Host *h, const ServiceSearchResult *r,
                                   const char *source) {
  const char *status = r->status[0]
                           ? r->status
                           : (!r->ok ? "error"
                                     : (r->timed_out ? "timed_out"
                                                     : (r->cancelled ? "cancelled"
                                                                     : "complete")));

  {
    char kindbuf[48];

    kindbuf[0] = '\0';
    if (h->search.kind == HOST_SEARCH_KIND_BUFFERS)
      snprintf(kindbuf, sizeof(kindbuf), "kind=buffers ");
    else if (h->search.kind == HOST_SEARCH_KIND_LINES)
      snprintf(kindbuf, sizeof(kindbuf), "kind=lines ");
  printf("info search_result id=%s ok=%d status=%s matches=%d shown=%d "
         "match_count=%d truncated=%d per_file_capped=%d scan_truncated=%d "
         "timed_out=%d cancelled=%d files_scanned=%d files_skipped_binary=%d "
         "files_skipped_large=%d files_skipped_symlink=%d "
         "files_skipped_other=%d bytes_scanned=%lld timeout_ms=%d "
         "selection=%d mode=%s code=%s %ssource=%s\n",
         r->request_id ? r->request_id : "", r->ok, status,
         r->n_matches, r->n_matches, r->match_count, r->truncated,
         r->per_file_capped, r->scan_truncated, r->timed_out, r->cancelled,
         r->files_scanned, r->files_skipped_binary, r->files_skipped_large,
         r->files_skipped_symlink, r->files_skipped_other, r->bytes_scanned,
         r->timeout_ms, h->search.selection,
         r->mode && r->mode[0] ? r->mode : (h->search.regex ? "regex" : "literal"),
         r->code[0] ? r->code : "", kindbuf, source ? source : "");
  }
  fflush(stdout);
}


static void host_search_apply_result(Host *h, ServiceSearchResult *res,
                                     const char *source) {
  if (!h || !res)
    return;
  if (!h->search.in_flight || !res->request_id ||
      strcmp(res->request_id, h->search.request_id_str) != 0) {
    printf("info search_stale id=%s pending=%d source=%s\n",
           res->request_id ? res->request_id : "", h->search.in_flight,
           source ? source : "");
    fflush(stdout);
    return;
  }
  h->search.in_flight = 0;
  h->search.request_id = 0;
  h->search.request_id_str[0] = '\0';
  service_search_result_free(&h->search.result);
  h->search.result = *res;
  memset(res, 0, sizeof(*res));
  h->search.have_result = 1;
  h->search.selection = 0;
  h->search.scroll_top = 0;
  if (host_search_active(h))
    host_search_ensure_visible(h);
  host_search_log_result(h, &h->search.result, source);
  h->redraw_needed = 1;
}


void host_search_poll(Host *h) {
  ServiceSearchResult res;

  if (!h || !h->svc)
    return;
  while (service_client_take_workspace_search(h->svc, &res)) {
    if (host_view_search_poll_result(h, &res)) {
      service_search_result_free(&res);
      continue;
    }
    host_search_apply_result(h, &res, "poll");
    service_search_result_free(&res);
  }
}


static int host_search_cancel_inflight(Host *h, const char *source) {
  char rid[64];
  char esc[128];
  char fields[256];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !h->search.in_flight || !h->search.request_id_str[0])
    return 0;
  snprintf(rid, sizeof(rid), "%s", h->search.request_id_str);
  h->search.in_flight = 0;
  h->search.request_id = 0;
  h->search.request_id_str[0] = '\0';
  if (json_escape_string(rid, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"request_id\":\"%s\"", esc);
  ok = host_send_window_request(h, "workspace-search-cancel", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info search_cancel_request id=%s ok=%d response_ok=%d code=%s "
         "source=%s\n",
         rid, ok, response_ok, code ? code : "", source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return response_ok;
}


void host_search_log_status(Host *h, const char *source) {
  const ServiceSearchResult *r = &h->search.result;
  char esc_path[512];
  const char *kind = "";
  const char *status = "idle";
  int view_active = host_search_active(h);

  if (h->host_prompt_active)
    kind = h->host_prompt_kind;
  else if (view_active)
    kind = "search-results";
  if (h->search.have_result) {
    if (!r->ok)
      status = "error";
    else if (r->status[0])
      status = r->status;
    else
      status = r->timed_out ? "timed_out"
                           : (r->cancelled ? "cancelled" : "complete");
  }
  if (h->search.in_flight && !h->search.have_result)
    status = "searching";
  log_escape_text(h->search.path, esc_path, sizeof(esc_path));
  printf("info search_status active=%d kind=%s in_flight=%d pending=%d "
         "have_result=%d ok=%d status=%s match_count=%d shown=%d "
         "truncated=%d timed_out=%d cancelled=%d per_file_capped=%d "
         "scan_truncated=%d selection=%d mode=%s path=\"%s\" "
         "case_sensitive=%d limit=%d timeout_ms=%d query_len=%zu "
         "query_set=%d source=%s\n",
         h->host_prompt_active || view_active, kind, h->search.in_flight,
         h->svc ? service_client_workspace_search_pending(h->svc) : 0,
         h->search.have_result,
         h->search.have_result ? r->ok : 0, status,
         h->search.have_result ? r->match_count : 0,
         h->search.have_result && r->ok ? r->n_matches : 0,
         h->search.have_result ? r->truncated : 0,
         h->search.have_result ? r->timed_out : 0,
         h->search.have_result ? r->cancelled : 0,
         h->search.have_result ? r->per_file_capped : 0,
         h->search.have_result ? r->scan_truncated : 0,
         h->search.selection,
         h->search.have_result && r->mode && r->mode[0]
             ? r->mode
             : (h->search.regex ? "regex" : "literal"),
         esc_path, h->search.case_sensitive, h->search.max_results,
         h->search.timeout_ms, strlen(h->search.query),
         h->search.query[0] ? 1 : 0, source ? source : "");
  fflush(stdout);
}


void host_search_set_prompt_text(Host *h, const char *text,
                                        const char *event) {
  host_prompt_set_text(h, text ? text : "", strlen(text ? text : ""));
  h->host_prompt_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  host_execute_selection_reset(h);
  host_prompt_log(h, event ? event : "edit");
  h->redraw_needed = 1;
}


int host_search_start(Host *h, const char *source) {
  char err[256];
  char esc_path[512];
  char rid[32];
  const char *path;
  int id = 0;

  if (!h || !h->svc)
    return 0;
  if (h->search.in_flight)
    (void)host_search_cancel_inflight(h, source ? source : "new-search");
  if (!h->search.query[0]) {
    host_prompt_error_log(h, "empty_query");
    return 0;
  }
  if (strlen(h->search.query) > HOST_SEARCH_QUERY_CAP) {
    host_prompt_error_log(h, "query_too_long");
    return 0;
  }
  h->search.regex = h->search.prompt_regex ? 1 : 0;
  path = h->search.path[0] ? h->search.path : ".";
  service_search_result_free(&h->search.result);
  memset(&h->search.result, 0, sizeof(h->search.result));
  h->search.have_result = 0;
  h->search.selection = 0;
  h->search.scroll_top = 0;
  if (h->search.kind == HOST_SEARCH_KIND_FILES) {
    if (h->search.case_sensitive < 0)
      h->search.case_sensitive = 1;
  } else {
    h->search.case_sensitive = 0;
  }
  if (h->search.max_results < 1)
    h->search.max_results = HOST_SEARCH_DEFAULT_LIMIT;
  if (h->search.timeout_ms < 1)
    h->search.timeout_ms = HOST_SEARCH_DEFAULT_TIMEOUT_MS;
  if (h->search.kind == HOST_SEARCH_KIND_LINES && !h->search.source_view[0]) {
    const ServiceView *sv = service_client_view(h->svc);
    const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

    if (!ae && sv && sv->focus && sv->focus[0])
      ae = service_view_find_entry(sv, sv->focus);
    if (ae && ae->id)
      snprintf(h->search.source_view, sizeof(h->search.source_view), "%s",
               ae->id);
    if (ae && ae->title)
      snprintf(h->search.source_title, sizeof(h->search.source_title), "%s",
               ae->title);
  }
  host_search_history_add(h, h->search.kind, h->search.query);
  host_search_resolve_dir(h, h->search.resolved_dir,
                          sizeof(h->search.resolved_dir));
  err[0] = '\0';
  {
    const char *scope = "files";
    const char *view = NULL;

    if (h->search.kind == HOST_SEARCH_KIND_BUFFERS)
      scope = "buffers";
    else if (h->search.kind == HOST_SEARCH_KIND_LINES) {
      scope = "lines";
      view = h->search.source_view;
    }
    if (service_client_workspace_search(h->svc, &id, h->search.query, path,
                                        h->search.regex,
                                        h->search.case_sensitive,
                                        h->search.max_results,
                                        h->search.timeout_ms,
                                        scope, view,
                                        h->search.kind == HOST_SEARCH_KIND_FILES
                                            ? h->search.recurse : 0,
                                        err, sizeof(err)) != 0) {
    snprintf(rid, sizeof(rid), "w%d", id);
    printf("info search_request id=%s op=workspace-search ok=0 "
           "reason=send_failed source=%s\n",
           rid, source ? source : "");
    fflush(stdout);
    memset(&h->search.result, 0, sizeof(h->search.result));
    h->search.result.valid = 1;
    h->search.result.ok = 0;
    h->search.result.request_id = strdup(rid);
    snprintf(h->search.result.status, sizeof(h->search.result.status),
             "error");
    snprintf(h->search.result.code, sizeof(h->search.result.code),
             "send_failed");
    h->search.have_result = 1;
    h->search.in_flight = 0;
    h->search.request_id_str[0] = '\0';
    (void)host_search_open_result_view(h, source);
    host_search_log_result(h, &h->search.result, source);
    return 0;
  }
  }
  snprintf(rid, sizeof(rid), "w%d", id);
  h->search.in_flight = 1;
  h->search.request_id = id;
  snprintf(h->search.request_id_str, sizeof(h->search.request_id_str), "%s",
           rid);
  log_escape_text(path, esc_path, sizeof(esc_path));
  if (h->search.kind == HOST_SEARCH_KIND_FILES) {
    printf("info search_request id=%s op=workspace-search ok=1 mode=%s "
           "path=\"%s\" case_sensitive=%d limit=%d timeout_ms=%d "
           "source=%s\n",
           rid, h->search.regex ? "regex" : "literal", esc_path,
           h->search.case_sensitive, h->search.max_results,
           h->search.timeout_ms, source ? source : "");
  } else {
    printf("info search_request id=%s op=workspace-search ok=1 kind=%s "
           "mode=%s case_sensitive=%d limit=%d timeout_ms=%d source=%s\n",
           rid, h->search.kind == HOST_SEARCH_KIND_BUFFERS ? "buffers" : "lines",
           h->search.regex ? "regex" : "literal", h->search.case_sensitive,
           h->search.max_results, h->search.timeout_ms,
           source ? source : "");
  }
  fflush(stdout);
  (void)host_search_open_result_view(h, source);
  h->redraw_needed = 1;
  return 1;
}


void host_search_open_prompt_kind(Host *h, int kind, int regex, int recurse,
                                  const char *source) {
  const ServiceView *sv;
  const ServiceViewEntry *ae;

  if (!h || !h->svc)
    return;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_search_active(h) && h->search.in_flight)
    (void)host_search_cancel_inflight(h, source ? source : "open");
  h->search.kind = kind;
  h->search.prompt_regex = regex ? 1 : 0;
  h->search.regex = regex ? 1 : 0;
  h->search.recurse = recurse ? 1 : 0;
  if (kind == HOST_SEARCH_KIND_FILES) {
    h->search.case_sensitive = 1;
  } else {
    h->search.case_sensitive = 0;
  }
  h->search.query[0] = '\0';
  h->search.source_view[0] = '\0';
  h->search.source_title[0] = '\0';
  if (kind == HOST_SEARCH_KIND_LINES) {
    sv = service_client_view(h->svc);
    ae = sv ? service_active_entry(sv) : NULL;
    if (!ae && sv && sv->focus && sv->focus[0])
      ae = service_view_find_entry(sv, sv->focus);
    if (ae && ae->id) {
      snprintf(h->search.source_view, sizeof(h->search.source_view), "%s",
               ae->id);
      if (ae->title)
        snprintf(h->search.source_title, sizeof(h->search.source_title), "%s",
                 ae->title);
    }
  }
  if (!h->search.path[0] || kind == HOST_SEARCH_KIND_FILES)
    snprintf(h->search.path, sizeof(h->search.path), ".");
  host_prompt_open(h, "search-query", "", "", "", "");
  if (kind == HOST_SEARCH_KIND_FILES) {
    printf("info search_open mode=%s case_sensitive=%d limit=%d timeout_ms=%d "
           "source=%s recurse=%d\n",
           h->search.prompt_regex ? "regex" : "literal",
           h->search.case_sensitive, h->search.max_results,
           h->search.timeout_ms, source ? source : "", h->search.recurse);
  } else {
    printf("info search_open kind=%s mode=%s case_sensitive=%d limit=%d "
           "timeout_ms=%d source=%s\n",
           kind == HOST_SEARCH_KIND_BUFFERS ? "buffers" : "lines",
           h->search.prompt_regex ? "regex" : "literal",
           h->search.case_sensitive, h->search.max_results,
           h->search.timeout_ms, source ? source : "");
  }
  fflush(stdout);
  h->redraw_needed = 1;
}

void host_search_open_prompt(Host *h, int regex, const char *source) {
  if (!h)
    return;
  host_search_open_prompt_kind(h, HOST_SEARCH_KIND_FILES, regex,
                               h->search.recurse, source);
}


void host_search_submit_query(Host *h, const char *source) {
  const char *q = h->host_prompt_text;
  size_t used;

  if (!q[0]) {
    host_prompt_error_log(h, "empty_query");
    return;
  }
  if (strlen(q) > HOST_SEARCH_QUERY_CAP) {
    host_prompt_error_log(h, "query_too_long");
    return;
  }
  used = strlen(q);
  if (used >= sizeof(h->search.query))
    used = sizeof(h->search.query) - 1;
  memcpy(h->search.query, q, used);
  h->search.query[used] = '\0';
  host_prompt_clear(h, "submit");
  (void)host_search_start(h, source ? source : "prompt");
}


void host_search_submit_path(Host *h, const char *source) {
  char path[HOST_SEARCH_PATH_CAP];
  char *p;
  char *end;

  snprintf(path, sizeof(path), "%s", h->host_prompt_text);
  p = path;
  while (*p == ' ' || *p == '\t')
    p++;
  end = p + strlen(p);
  while (end > p && (end[-1] == ' ' || end[-1] == '\t' ||
                     end[-1] == '\r' || end[-1] == '\n'))
    end--;
  *end = '\0';
  if (!*p)
    snprintf(h->search.path, sizeof(h->search.path), ".");
  else
    snprintf(h->search.path, sizeof(h->search.path), "%s", p);
  if (!h->search.query[0]) {
    host_prompt_error_log(h, "empty_query");
    return;
  }
  host_prompt_clear(h, "submit");
  (void)host_search_start(h, source ? source : "prompt");
}


void host_search_cancel_ui(Host *h, const char *source) {
  int was_in_flight = h && h->search.in_flight ? 1 : 0;
  char kind[32];
  int ok = 1;

  if (!h)
    return;
  snprintf(kind, sizeof(kind), "%s",
           h->host_prompt_active ? h->host_prompt_kind : "");
  if (was_in_flight)
    ok = host_search_cancel_inflight(h, source);
  if (h->host_prompt_active)
    host_prompt_clear(h, "cancel");
  else if (host_search_active(h))
    snprintf(kind, sizeof(kind), "%s", "search-results");
  if (host_search_active(h))
    host_builtin_close_ui(h, HOST_SPECIAL_VIEW_SEARCH,
                          source ? source : "key", "close");
  h->search.query[0] = '\0';
  printf("info search_cancel kind=%s in_flight=%d ok=%d source=%s\n",
         kind, was_in_flight, ok, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_search_move(Host *h, int delta, const char *event) {
  int count;
  int sel;

  if (!h)
    return;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  sel = h->search.selection;
  if (count <= 0) {
    h->search.selection = 0;
    printf("info search_select action=%s index=-1 count=0 event=%s\n",
           delta > 0 ? "next" : "prev", event ? event : "");
    fflush(stdout);
    return;
  }
  if (sel < 0)
    sel = 0;
  sel += delta;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->search.selection = sel;
  host_search_ensure_visible(h);
  printf("info search_select action=%s index=%d count=%d event=%s\n",
         delta > 0 ? "next" : (delta < 0 ? "prev" : "move"),
         h->search.selection, count, event ? event : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_search_select_index(Host *h, int index, const char *event) {
  int count;
  int sel;

  if (!h)
    return;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  if (count <= 0) {
    h->search.selection = 0;
    printf("info search_select action=select index=-1 count=0 event=%s\n",
           event ? event : "");
    fflush(stdout);
    return;
  }
  sel = index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->search.selection = sel;
  host_search_ensure_visible(h);
  printf("info search_select action=select index=%d count=%d event=%s\n",
         h->search.selection, count, event ? event : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


int host_search_rerun(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (!h->search.query[0]) {
    host_prompt_error_log(h, "empty_query");
    return 0;
  }
  if (h->search.in_flight) {
    printf("info search_rerun ok=0 reason=busy source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (h->search.kind == HOST_SEARCH_KIND_LINES && !h->search.source_view[0]) {
    printf("info search_rerun ok=0 reason=no_source source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  (void)host_search_start(h, source ? source : "rerun");
  printf("info search_rerun ok=1 kind=%s source=%s\n",
         h->search.kind == HOST_SEARCH_KIND_FILES
             ? "files"
             : (h->search.kind == HOST_SEARCH_KIND_BUFFERS ? "buffers"
                                                           : "lines"),
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_search_open_selected(Host *h, const char *source) {
  const ServiceSearchResult *r;
  const ServiceSearchMatch *m;
  char esc_path[HOST_SEARCH_PATH_CAP * 2];
  char fields[8192];
  int sel;
  int line;
  int col;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  r = &h->search.result;
  if (!h->search.have_result || !r->ok || r->n_matches <= 0) {
    printf("info search_open_result ok=0 reason=no_match source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = h->search.selection;
  if (sel < 0)
    sel = 0;
  if (sel >= r->n_matches)
    sel = r->n_matches - 1;
  m = &r->matches[sel];
  line = m->line > 0 ? m->line : 1;
  col = m->col > 0 ? m->col : 1;
  host_prompt_clear(h, "submit");
  if (h->search.kind == HOST_SEARCH_KIND_FILES) {
    if (!m->path || !m->path[0]) {
      printf("info search_open_result index=%d ok=0 reason=no_path source=%s\n",
             sel, source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (json_escape_string(m->path, esc_path, sizeof(esc_path)) != 0) {
      printf("info search_open_result index=%d ok=0 reason=escape_failed "
             "source=%s\n", sel, source ? source : "");
      fflush(stdout);
      return 0;
    }
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true,"
             "\"base\":\"workspace\"",
             esc_path, line, col);
    ok = host_send_window_request(h, "open-file", fields);
    response_ok = ok ? service_client_last_ok(h->svc) : 0;
    code = ok ? service_client_last_code(h->svc) : "send_failed";
    printf("info search_open_result index=%d line=%d col=%d ok=%d "
           "response_ok=%d code=%s source=%s\n",
           sel, line, col, ok, response_ok, code ? code : "",
           source ? source : "");
    fflush(stdout);
    if (ok && response_ok)
      (void)host_recent_add_path(h, 0, m->path, "search");
    h->redraw_needed = 1;
    return response_ok ? 1 : 0;
  }
  {
    const char *vid = (m->view_id && m->view_id[0]) ? m->view_id
                                                    : h->search.source_view;
    char esc_view[256];
    char fields2[1024];

    if (!vid || !vid[0] || json_escape_string(vid, esc_view, sizeof(esc_view)) != 0) {
      printf("info search_open_result index=%d ok=0 reason=no_view source=%s\n",
             sel, source ? source : "");
      fflush(stdout);
      return 0;
    }
    snprintf(fields2, sizeof(fields2),
             "\"view\":\"%s\",\"buffer_id\":%d,\"line\":%d,"
             "\"col\":%d,\"offset\":%d,\"replace\":true",
             esc_view, m->buffer_id, line, col,
             m->offset >= 0 ? m->offset : 0);
    ok = host_send_window_request(h, "search-open", fields2);
    response_ok = ok ? service_client_last_ok(h->svc) : 0;
    code = ok ? service_client_last_code(h->svc) : "send_failed";
    printf("info search_open_result index=%d line=%d col=%d ok=%d "
           "response_ok=%d code=%s source=%s\n",
           sel, line, col, ok, response_ok, code ? code : "",
           source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return response_ok ? 1 : 0;
  }
}

/* Open selected search result in another pane (Bred `o`): focus the next
 * pane when one exists, else split horizontally, then show/open the result. */
int host_search_open_selected_other(Host *h, const char *source) {
  const ServiceView *v;
  int has_next = 0;
  int sel;
  int line;
  int col;
  int response_ok = 0;
  const ServiceSearchResult *r;
  const ServiceSearchMatch *m;
  char esc_path[HOST_SEARCH_PATH_CAP * 2];
  char fields[8192];
  const char *code;

  if (!h || !h->svc)
    return 0;
  r = &h->search.result;
  if (!h->search.have_result || !r->ok || r->n_matches <= 0) {
    printf("info search_open_result ok=0 reason=no_match source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = h->search.selection;
  if (sel < 0)
    sel = 0;
  if (sel >= r->n_matches)
    sel = r->n_matches - 1;
  m = &r->matches[sel];
  line = m->line > 0 ? m->line : 1;
  col = m->col > 0 ? m->col : 1;
  v = service_client_view(h->svc);
  if (v && v->n_panes > 1) {
    int i;
    int found = -1;

    for (i = 0; i < v->n_panes; i++) {
      if (v->active_pane && v->panes[i].id &&
          strcmp(v->panes[i].id, v->active_pane) == 0) {
        found = i;
        break;
      }
    }
    if (found >= 0) {
      const char *nextid = v->panes[(found + 1) % v->n_panes].id;

      if (nextid && nextid[0]) {
        char ev[160];
        char esc[128];

        if (json_escape_string(nextid, esc, sizeof(esc)) == 0) {
          snprintf(ev, sizeof(ev), "\"pane\":\"%s\"", esc);
          if (host_send_window_request(h, "focus", ev) &&
              service_client_last_ok(h->svc)) {
            has_next = 1;
            response_ok = 1;
          }
        }
      }
    }
  }
  host_prompt_clear(h, "submit");
  if (h->search.kind == HOST_SEARCH_KIND_FILES) {
    if (!m->path || !m->path[0] ||
        json_escape_string(m->path, esc_path, sizeof(esc_path)) != 0) {
      printf("info search_open_result index=%d ok=0 reason=no_path source=%s\n",
             sel, source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (has_next)
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":%d,"
               "\"replace\":true,\"base\":\"workspace\"",
               esc_path, line, col);
    else
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":%d,"
               "\"open_in\":\"split\",\"orientation\":\"horizontal\","
               "\"base\":\"workspace\"",
               esc_path, line, col);
    (void)host_send_window_request(h, "open-file", fields);
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  } else {
    const char *vid = (m->view_id && m->view_id[0]) ? m->view_id
                                                    : h->search.source_view;
    char esc_view[256];
    char fields2[1024];

    if (!vid || !vid[0] ||
        json_escape_string(vid, esc_view, sizeof(esc_view)) != 0) {
      printf("info search_open_result index=%d ok=0 reason=no_view source=%s\n",
             sel, source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (has_next)
      snprintf(fields2, sizeof(fields2),
               "\"view\":\"%s\",\"buffer_id\":%d,\"line\":%d,"
               "\"col\":%d,\"offset\":%d,\"replace\":true",
               esc_view, m->buffer_id, line, col,
               m->offset >= 0 ? m->offset : 0);
    else
      snprintf(fields2, sizeof(fields2),
               "\"view\":\"%s\",\"buffer_id\":%d,\"line\":%d,"
               "\"col\":%d,\"offset\":%d,\"open_in\":\"split\","
               "\"orientation\":\"horizontal\"",
               esc_view, m->buffer_id, line, col,
               m->offset >= 0 ? m->offset : 0);
    (void)host_send_window_request(h, "search-open", fields2);
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  printf("info search_open_result index=%d line=%d col=%d other=1 ok=1 "
         "response_ok=%d code=%s source=%s\n",
         sel, line, col, response_ok, code ? code : "", source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return response_ok ? 1 : 0;
}


void host_search_title_text(const Host *h, char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  if (h->search.kind == HOST_SEARCH_KIND_BUFFERS)
    snprintf(out, cap, "%s", "Search Buffers");
  else if (h->search.kind == HOST_SEARCH_KIND_LINES)
    snprintf(out, cap, "%s", "Search lines");
  else if (h->search.recurse)
    snprintf(out, cap, "%s", "Search files recursively");
  else
    snprintf(out, cap, "%s", "Search files");
}

#define HOST_SEARCH_PATH_MAX_TOKS 64

typedef struct {
  int start;        /* display column within the path display */
  int width;
  size_t off;       /* byte offset in the path display */
  size_t len;
  int is_home;
  int link;
  char label[256];
  char target[1024];
} HostSearchPathTok;

typedef struct {
  char title[96];
  char disp[1024];
  int title_cols;
  int query_col;
  int query_cols;
  int path_col;
  HostSearchPathTok toks[HOST_SEARCH_PATH_MAX_TOKS];
  int ntoks;
} HostSearchHeaderLayout;

static void host_search_resolve_dir(const Host *h, char *abs, size_t cap) {
  char base[1024];
  char combined[4096];

  if (!abs || cap == 0)
    return;
  abs[0] = '\0';
  if (!h)
    return;
  if (h->search.resolved_dir[0] == '/') {
    snprintf(abs, cap, "%s", h->search.resolved_dir);
    return;
  }
  if (h->search.path[0] == '/') {
    (void)host_current_dir_abs(h, h->search.path, abs, cap);
    return;
  }
  if (!host_active_current_dir(h, base, sizeof(base)) || !base[0] ||
      strcmp(base, ".") == 0)
    snprintf(base, sizeof(base), "%s", ".");
  if (strcmp(h->search.path, ".") == 0 || h->search.path[0] == '\0')
    snprintf(combined, sizeof(combined), "%s", base);
  else if (host_path_join(combined, sizeof(combined), base,
                          h->search.path) != 0)
    snprintf(combined, sizeof(combined), "%s", base);
  if (host_current_dir_abs(h, combined, abs, cap) != 0 ||
      abs[0] != '/')
    (void)host_current_dir_abs(h, base, abs, cap);
}

static void host_search_header_layout(const Host *h,
                                      HostSearchHeaderLayout *lay) {
  char abs[4096];
  const char *path;
  size_t len;
  size_t pos = 0;
  int col = 0;
  int n = 0;
  int nraw = 0;
  int home_marker;
  int k;
  int offset;
  const char *rp;

  if (!lay)
    return;
  memset(lay, 0, sizeof(*lay));
  if (!h)
    return;
  host_search_title_text(h, lay->title, sizeof(lay->title));
  lay->title_cols = display_width_segment(lay->title, strlen(lay->title), NULL);
  lay->query_col = lay->title_cols + 2; /* ": " */
  lay->query_cols = display_width_segment(h->search.query,
                                          strlen(h->search.query), NULL);
  lay->path_col = lay->query_col + lay->query_cols + 5; /* "  in " */
  if (h->search.kind != HOST_SEARCH_KIND_FILES)
    return;
  path = h->search.path[0] ? h->search.path : ".";
  (void)path;
  abs[0] = '\0';
  host_search_resolve_dir(h, abs, sizeof(abs));
  host_path_short_home(abs, lay->disp, sizeof(lay->disp));
  len = strlen(lay->disp);
  while (pos < len) {
    size_t tstart;
    int tstart_col;

    if (lay->disp[pos] == '/') {
      pos++;
      col++;
      continue;
    }
    tstart = pos;
    tstart_col = col;
    while (pos < len && lay->disp[pos] != '/') {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(lay->disp, len, pos, &cp, &valid);
      int w;

      if (step == 0)
        break;
      w = host_cp_display_width(cp, valid);
      if (w < 0)
        w = 0;
      col += w;
      pos += step;
    }
    if (n >= HOST_SEARCH_PATH_MAX_TOKS)
      break;
    memset(&lay->toks[n], 0, sizeof(lay->toks[n]));
    lay->toks[n].off = tstart;
    lay->toks[n].len = pos - tstart;
    lay->toks[n].start = tstart_col;
    lay->toks[n].width = col - tstart_col;
    lay->toks[n].is_home = (n == 0 && pos - tstart == 1 &&
                            lay->disp[tstart] == '~');
    if ((!lay->toks[n].is_home && lay->toks[n].width > 0) ||
        n == 0) {
      size_t ll = lay->toks[n].len;

      if (ll >= sizeof(lay->toks[n].label))
        ll = sizeof(lay->toks[n].label) - 1;
      memcpy(lay->toks[n].label, lay->disp + tstart, ll);
      lay->toks[n].label[ll] = '\0';
    }
    n++;
  }
  lay->ntoks = n;
  if (abs[0] != '/' || n <= 0)
    return;
  for (rp = abs; *rp;) {
    if (*rp == '/') {
      rp++;
      continue;
    }
    nraw++;
    while (*rp && *rp != '/')
      rp++;
  }
  home_marker = n > 0 && lay->toks[0].is_home ? 1 : 0;
  k = n - home_marker;
  offset = nraw - k;
  if (offset < 0)
    return;
  for (int i = 0; i < n; i++) {
    int ri;
    size_t used = 0;
    const char *ap = abs;
    int comp = 0;

    if (lay->toks[i].is_home || lay->toks[i].width <= 0)
      continue;
    ri = offset + (i - home_marker);
    if (ri < 0 || ri >= nraw)
      continue;
    lay->toks[i].target[used++] = '/';
    while (*ap) {
      const char *seg;

      if (*ap == '/') {
        ap++;
        continue;
      }
      seg = ap;
      while (*ap && *ap != '/')
        ap++;
      if (comp > 0) {
        if (used + 1 >= sizeof(lay->toks[i].target))
          break;
        lay->toks[i].target[used++] = '/';
      }
      if (used + (size_t)(ap - seg) >= sizeof(lay->toks[i].target))
        break;
      memcpy(lay->toks[i].target + used, seg, (size_t)(ap - seg));
      used += (size_t)(ap - seg);
      if (comp == ri)
        break;
      comp++;
    }
    lay->toks[i].target[used] = '\0';
    if (used > 1 && host_dir_header_target_reason(lay->toks[i].target) == NULL)
      lay->toks[i].link = 1;
  }
}

static int host_search_path_hover(const Host *h, const ServicePane *p,
                                  int x0, int content_y0, int x1,
                                  const HostSearchHeaderLayout *lay) {
  int s;
  int bx, by;
  int text_x0;
  int col;
  int i;

  if (!h || !p || !lay || !h->pointer_in || h->cell_w <= 0.0 ||
      h->line_h <= 0)
    return -1;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  if (bx < x0 || bx >= x1 || by < content_y0 ||
      by >= content_y0 + h->line_h)
    return -1;
  text_x0 = x0 + 4 * s;
  col = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
  for (i = 0; i < lay->ntoks; i++) {
    const HostSearchPathTok *t = &lay->toks[i];

    if (!t->link || t->width <= 0)
      continue;
    if (col >= lay->path_col + t->start &&
        col < lay->path_col + t->start + t->width)
      return i;
  }
  return -1;
}

int host_search_path_hit_at(Host *h, double lx, double ly,
                            char *out_target, size_t out_cap) {
  HostSearchHeaderLayout lay;
  const ServicePane *p;
  const ServiceView *v;
  int s;
  int bx, by;
  int x0, x1, y0, y1;
  int content_y0;
  int content_rows;
  int content_bottom;
  int text_x0;
  int col;
  int i;

  if (out_target && out_cap > 0)
    out_target[0] = '\0';
  if (!h || !host_search_active(h) || !h->svc ||
      h->search.kind != HOST_SEARCH_KIND_FILES)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 ||
      by >= content_y0 + h->line_h || content_y0 >= content_bottom)
    return 0;
  host_search_header_layout(h, &lay);
  text_x0 = x0 + 4 * s;
  col = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
  for (i = 0; i < lay.ntoks; i++) {
    const HostSearchPathTok *t = &lay.toks[i];

    if (!t->link || t->width <= 0)
      continue;
    if (col >= lay.path_col + t->start &&
        col < lay.path_col + t->start + t->width) {
      if (out_target && out_cap > 0)
        snprintf(out_target, out_cap, "%s", t->target);
      return 1;
    }
  }
  return 0;
}

static const char *host_search_state_note(const Host *h, int count) {
  const ServiceSearchResult *r = h ? &h->search.result : NULL;

  if (!h || !r)
    return "";
  if (h->search.in_flight && !h->search.have_result)
    return "  (searching...)";
  if (!h->search.have_result)
    return "";
  if (!r->ok)
    return (r->code[0] && strcmp(r->code, "invalid_request") == 0)
               ? "  (invalid pattern)" : "  (search failed)";
  if (r->timed_out)
    return "  (timed out)";
  if (r->cancelled)
    return "  (cancelled)";
  if (count <= 0)
    return "  (no matches)";
  if (r->truncated || r->per_file_capped || r->scan_truncated)
    return "  (truncated)";
  return "";
}

void host_search_status_text(Host *h, char *out, size_t cap, int log_safe) {
  const ServiceSearchResult *r;
  const char *path;
  const char *state;
  char qbuf[1100];
  int count;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  r = &h->search.result;
  path = h->search.path[0] ? h->search.path : ".";
  count = h->search.have_result && r->ok ? r->n_matches : 0;
  state = host_search_state_note(h, count);
  if (log_safe)
    snprintf(qbuf, sizeof(qbuf), "%s",
             h->search.query[0] ? "<redacted>" : "");
  else
    snprintf(qbuf, sizeof(qbuf), "%.1099s", h->search.query);
  if (h->search.kind == HOST_SEARCH_KIND_BUFFERS) {
    if (qbuf[0])
      snprintf(out, cap, "Host prompt [search-results]: %s  Search Buffers%s",
               qbuf, state);
    else
      snprintf(out, cap, "Host prompt [search-results]: Search Buffers%s",
               state);
  }
  else if (h->search.kind == HOST_SEARCH_KIND_LINES) {
    if (qbuf[0])
      snprintf(out, cap, "Host prompt [search-results]: %s  Search Lines%s",
               qbuf, state);
    else
      snprintf(out, cap, "Host prompt [search-results]: Search Lines%s",
               state);
  }
  else if (qbuf[0])
    snprintf(out, cap, "Host prompt [search-results]: %s  in %s%s", qbuf,
             path, state);
  else
    snprintf(out, cap, "Host prompt [search-results]: in %s%s", path,
             state);
}

void host_search_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                           int x0, int y0, int x1, int y1, int content_y0,
                           int content_rows, int has_tabs, int focused) {
  const HostPalette *pal = host_palette(h);
  const ServiceSearchResult *r = &h->search.result;
  int s = h && h->scale > 0 ? h->scale : 1;
  int count = h->search.have_result && r->ok ? r->n_matches : 0;
  int content_bottom;
  int list_rows;
  int row = 0;
  int sel = h->search.selection;
  int top;
  int i;
  const char *query = h->search.query[0] ? h->search.query : "";
  const char *state = host_search_state_note(h, count);
  HostSearchHeaderLayout lay;
  double cw;
  int text_x0;
  int baseline;
  int header_y1;
  int hover_tok;
  int prev_off = 0;
  int prev_col = 0;
  size_t disp_len;
  int path_end_col;

  (void)p;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  if (!h || !host_search_active(h) || !b)
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  header_y1 = content_y0 + h->line_h;
  if (header_y1 > content_bottom)
    header_y1 = content_bottom;
  text_x0 = x0 + 4 * s;
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  baseline = content_y0 + h->ascent_px;
  host_search_header_layout(h, &lay);
  hover_tok = host_search_path_hover(h, p, x0, content_y0, x1, &lay);
  /* Title prefix. */
  {
    char title[128];
    double pen;

    snprintf(title, sizeof(title), "%s: ", lay.title);
    pen = (double)text_x0;
    draw_text_run(h, b, title, strlen(title), pen, (double)baseline, x0,
                  content_y0, x1, header_y1, pal->text_emph, 0);
  }
  /* Highlight the live query in the first line. */
  if (query[0] && lay.query_cols > 0) {
    int qx0 = text_x0 + (int)llround((double)lay.query_col * cw);
    int qx1 = text_x0 + (int)llround((double)(lay.query_col +
                                              lay.query_cols) * cw);

    if (qx0 < x0)
      qx0 = x0;
    if (qx1 > x1)
      qx1 = x1;
    if (qx1 > qx0)
      buf_fill_color(b, qx0, content_y0, qx1, header_y1,
                     pal->selection_bg);
    draw_text_run(h, b, query, strlen(query),
                  (double)(text_x0 + (int)llround(
                      (double)lay.query_col * cw)),
                  (double)baseline, x0, content_y0, x1, header_y1,
                  pal->text_emph, 0);
  }
  if (h->search.kind == HOST_SEARCH_KIND_FILES) {
    static const char *in_text = "  in ";
    double in_pen = (double)text_x0 +
                    (double)(lay.query_col + lay.query_cols) * cw;

    draw_text_run(h, b, in_text, strlen(in_text), in_pen, (double)baseline,
                  x0, content_y0, x1, header_y1, pal->text_dim, 0);
    disp_len = strlen(lay.disp);
    for (i = 0; i < lay.ntoks; i++) {
      const HostSearchPathTok *t = &lay.toks[i];
      int tok_col = lay.path_col + t->start;
      double pen = (double)text_x0 + (double)tok_col * cw;

      if ((size_t)t->off > (size_t)prev_off) {
        size_t gl = t->off - (size_t)prev_off;
        double gpen = (double)text_x0 +
                      (double)(lay.path_col + prev_col) * cw;

        draw_text_run(h, b, lay.disp + prev_off, gl, gpen,
                      (double)baseline, x0, content_y0, x1, header_y1,
                      pal->text_dim, 0);
      }
      if (i == hover_tok && t->width > 0) {
        int hx0 = text_x0 + (int)llround((double)tok_col * cw);
        int hx1 = text_x0 + (int)llround((double)(tok_col +
                                                  t->width) * cw);

        if (hx0 < x0)
          hx0 = x0;
        if (hx1 > x1)
          hx1 = x1;
        if (hx1 > hx0)
          buf_fill_color(b, hx0, content_y0, hx1, header_y1,
                         pal->overlay_selected_bg);
      }
      draw_text_run(h, b, t->label, strlen(t->label), pen,
                    (double)baseline, x0, content_y0, x1, header_y1,
                    t->link ? (i == hover_tok ? pal->text_emph : pal->dir_link)
                            : pal->text_primary,
                    0);
      prev_off = (int)(t->off + t->len);
      prev_col = t->start + t->width;
    }
    if (disp_len > (size_t)prev_off) {
      double pen = (double)text_x0 +
                   (double)(lay.path_col + prev_col) * cw;

      draw_text_run(h, b, lay.disp + prev_off, disp_len - (size_t)prev_off,
                    pen, (double)baseline, x0, content_y0, x1, header_y1,
                    pal->text_dim, 0);
    }
    path_end_col = lay.path_col +
                   display_width_segment(lay.disp, disp_len, NULL);
  }
  else {
    path_end_col = lay.query_col + lay.query_cols;
  }
  if (state[0]) {
    double spen = (double)text_x0 + (double)path_end_col * cw;

    draw_text_run(h, b, state, strlen(state), spen, (double)baseline, x0,
                  content_y0, x1, header_y1, pal->text_dim, 0);
  }
  row = 1;
  list_rows = content_rows > 1 ? content_rows - 1 : 0;
  if (!h->search.have_result || !r->ok || count <= 0) {
    const char *msg = NULL;

    if (h->search.in_flight && !h->search.have_result)
      msg = "(searching...)";
    else if (h->search.have_result && !r->ok)
      msg = "(search failed)";
    else if (h->search.have_result && count <= 0)
      msg = "(no matches)";
    if (msg && list_rows > 0) {
      int row_y = content_y0 + row * h->line_h;

      if (row_y + h->line_h <= content_bottom)
        draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                      (double)row_y + (double)h->ascent_px, x0, row_y, x1,
                      row_y + h->line_h, pal->text_dim, 0);
    }
    return;
  }
  if (list_rows <= 0)
    return;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  top = h->search.scroll_top;
  if (sel < top)
    top = sel;
  else if (sel >= top + list_rows)
    top = sel - list_rows + 1;
  if (top < 0)
    top = 0;
  if (top > count - 1)
    top = count - 1;
  for (i = top; i < count; i++) {
    const ServiceSearchMatch *m = &r->matches[i];
    int row_y = content_y0 + row * h->line_h;
    char line[8192];
    char shown[1024];
    double baseline;

    if (row >= content_rows || row_y + h->line_h > content_bottom)
      break;
    if (i == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    if (h->search.kind == HOST_SEARCH_KIND_BUFFERS) {
      host_path_short_home(m->name && m->name[0]
                               ? m->name : (m->path ? m->path : ""),
                           shown, sizeof(shown));
      snprintf(line, sizeof(line), "%s:%d: %s%s",
               shown, m->line > 0 ? m->line : 1,
               m->text ? m->text : "",
               m->line_truncated ? " [truncated]" : "");
    }
    else if (h->search.kind == HOST_SEARCH_KIND_LINES)
      snprintf(line, sizeof(line), "%d: %s%s",
               m->line > 0 ? m->line : 1,
               m->text ? m->text : "",
               m->line_truncated ? " [truncated]" : "");
    else {
      host_path_short_home(m->path ? m->path : "", shown, sizeof(shown));
      snprintf(line, sizeof(line), "%s:%d:%d: %s%s",
               shown, m->line > 0 ? m->line : 1,
               m->col > 0 ? m->col : 1, m->text ? m->text : "",
               m->line_truncated ? " [truncated]" : "");
    }
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 4 * s), baseline,
                  x0, row_y, x1, row_y + h->line_h, pal->text_emph, 0);
    row++;
  }
}

int host_search_hit_at(Host *h, double lx, double ly, int *out_index) {
  const ServiceView *v;
  const ServicePane *p;
  int s;
  int bx;
  int by;
  int x0;
  int x1;
  int y0;
  int y1;
  int content_y0;
  int content_bottom;
  int content_rows;
  int row;
  int count;
  int index;

  if (out_index)
    *out_index = -1;
  if (!h || !host_search_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  if (row == 0)
    return 1;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  index = h->search.scroll_top + row - 1;
  if (out_index && index >= 0 && index < count)
    *out_index = index;
  return 1;
}

int host_search_pointer_click(Host *h, double lx, double ly) {
  int idx = -1;
  int count;
  int consumed;
  const char *reason = "row";
  char target[1024];

  if (!h || !host_search_active(h))
    return 0;
  if (host_search_path_hit_at(h, lx, ly, target, sizeof(target))) {
    char esc[2048];
    char fields[2560];
    int ok;
    int response_ok;
    const char *code;
    uint64_t hsh = 1469598103934665603ULL;
    const char *p;

    for (p = target; *p; p++) {
      hsh ^= (unsigned char)*p;
      hsh *= 1099511628211ULL;
    }
    if (json_escape_string(target, esc, sizeof(esc)) == 0) {
      snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
               esc);
      ok = host_send_window_request(h, "open-dir", fields);
    }
    else {
      ok = 0;
      esc[0] = '\0';
    }
    response_ok = ok ? service_client_last_ok(h->svc) : 0;
    code = ok ? service_client_last_code(h->svc) : "invalid_path";
    printf("info search_path_click action=navigate source=pointer "
           "target_hash=%016llx path_len=%zu ok=%d response_ok=%d code=%s\n",
           (unsigned long long)hsh, strlen(target), ok, response_ok,
           code ? code : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  consumed = host_search_hit_at(h, lx, ly, &idx);
  if (!consumed) {
    reason = "outside";
    printf("info prompt_pointer kind=search-results action=noop "
           "source=pointer row=-1 index=-1 count=%d reason=%s\n",
           count, reason);
    fflush(stdout);
    h->redraw_needed = 1;
    return 0;
  }
  if (count <= 0) {
    reason = (h->search.in_flight && !h->search.have_result) ? "pending"
             : (h->search.have_result ? "no_match" : "empty");
    printf("info prompt_pointer kind=search-results action=noop "
           "source=pointer row=1 index=-1 count=0 reason=%s\n", reason);
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (idx < 0) {
    const ServicePane *p = host_special_pane_at(h, lx, ly, NULL);
    int row = -1;

    if (p && h->line_h > 0) {
      int y0 = h->content_top + p->y * h->line_h;
      int content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;

      row = ((int)(ly * (double)(h->scale > 0 ? h->scale : 1)) -
             content_y0) / h->line_h;
    }
    reason = row <= 0 ? "header" : "blank";
    printf("info prompt_pointer kind=search-results action=noop "
           "source=pointer row=%d index=-1 count=%d reason=%s\n", row, count,
           reason);
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  {
    const ServicePane *p = host_special_pane_at(h, lx, ly, NULL);
    int row = -1;

    if (p && h->line_h > 0) {
      int y0 = h->content_top + p->y * h->line_h;
      int content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;

      row = ((int)(ly * (double)(h->scale > 0 ? h->scale : 1)) -
             content_y0) / h->line_h;
    }
    printf("info prompt_pointer kind=search-results action=activate "
           "source=pointer row=%d index=%d count=%d reason=row\n", row, idx,
           count);
    fflush(stdout);
  }
  host_search_select_index(h, idx, "pointer");
  (void)host_search_open_selected(h, "pointer");
  return 1;
}

int host_search_scroll_by(Host *h, int delta, const char *source) {
  int count;
  int before;
  int before_sel;

  if (!h || !host_search_active(h) || delta == 0)
    return 0;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  if (count <= 0)
    return 0;
  before = h->search.scroll_top;
  before_sel = h->search.selection;
  h->search.selection += delta;
  if (h->search.selection < 0)
    h->search.selection = 0;
  if (h->search.selection >= count)
    h->search.selection = count - 1;
  host_search_ensure_visible(h);
  printf("info search_select action=%s index=%d count=%d event=%s\n",
         delta > 0 ? "next" : "prev", h->search.selection, count,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return h->search.selection != before_sel ||
         h->search.scroll_top != before;
}

static void host_search_page_by(Host *h, int dir, const char *source) {
  int count;
  int body;
  int step;
  int max_scroll;
  int before;
  int sel;

  if (!host_search_active(h))
    return;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  if (count <= 0)
    return;
  body = host_search_body_rows(h);
  if (body < 1)
    body = 1;
  step = body > 1 ? body - 1 : 1;
  max_scroll = count > body ? count - body : 0;
  before = h->search.scroll_top;
  {
    long long want = (long long)before + (long long)dir * step;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->search.scroll_top = (int)want;
  }
  if (h->search.scroll_top == before) {
    sel = dir > 0 ? count - 1 : 0;
  }
  else {
    sel = h->search.selection;
    if (sel < h->search.scroll_top)
      sel = h->search.scroll_top;
    if (sel >= h->search.scroll_top + body)
      sel = h->search.scroll_top + body - 1;
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
  }
  h->search.selection = sel;
  host_search_ensure_visible(h);
  if (h->svc && host_search_active(h) && h->search.scroll_top != before)
    host_builtin_scroll_sync_ui(h, h->search.scroll_top,
                                source ? source : "key");
  printf("info search_select action=%s index=%d count=%d event=%s\n",
         dir > 0 ? "page-down" : "page-up", h->search.selection, count,
         source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_search_page_key(Host *h, const char *seq, const char *source) {
  int dir;

  if (!host_search_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  host_search_page_by(h, dir, source ? source : "key");
  return 1;
}

int host_search_key(Host *h, const char *seq) {
  if (!h || !host_search_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_search_open_selected(h, "key");
    return 1;
  }
  if (strcmp(seq, "o") == 0) {
    (void)host_search_open_selected_other(h, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_search_rerun(h, "key");
    return 1;
  }
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_search_cancel_ui(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
      strcmp(seq, "C-n") == 0 || strcmp(seq, "n") == 0) {
    host_search_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
      strcmp(seq, "C-p") == 0 || strcmp(seq, "p") == 0) {
    host_search_move(h, -1, "key");
    return 1;
  }
  if (host_search_page_key(h, seq, "key"))
    return 1;
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_search_select_index(h, 0, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_search_select_index(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_search_text(Host *h, const char *text) {
  if (!h || !host_search_active(h))
    return 0;
  if (text && text[0] && !text[1])
    return host_search_key(h, text);
  host_key_empty(h, text && text[0] ? text : "<text>", "text");
  return 1;
}

/* ---------- todo 068 workspace-symbol and references overlays ---------- */

#define HOST_SYMBOL_QUERY_CAP 128
#define HOST_SYMBOL_LIMIT_DEFAULT 50
#define HOST_SYMBOL_TIMEOUT_DEFAULT 5000

static void host_symbol_log_path(const char *path, char *out, size_t cap) {
  if (!path || !path[0]) {
    if (cap > 0)
      out[0] = '\0';
    return;
  }
  if (path[0] == '/' || (isalpha((unsigned char)path[0]) && path[1] == ':')) {
    snprintf(out, cap, "<outside>");
    return;
  }
  log_escape_text_limit(path, out, cap, 180);
}

static void host_symbol_trim_copy(const char *src, char *dst, size_t cap) {
  const char *p = src ? src : "";
  const char *end;
  size_t n;

  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n')
    p++;
  end = p + strlen(p);
  while (end > p && (end[-1] == ' ' || end[-1] == '\t' ||
                     end[-1] == '\r' || end[-1] == '\n'))
    end--;
  n = (size_t)(end - p);
  if (n >= cap)
    n = cap - 1;
  memcpy(dst, p, n);
  dst[n] = '\0';
}

static int host_symbol_nonneg_int(const char *s) {
  const char *p = s;

  if (!p || !*p)
    return 0;
  while (*p) {
    if (*p < '0' || *p > '9')
      return 0;
    p++;
  }
  return 1;
}

static int host_symbol_text_has_control(const char *s) {
  for (; s && *s; s++) {
    unsigned char c = (unsigned char)*s;

    if (c < 0x20 || c == 0x7f)
      return 1;
  }
  return 0;
}

static void host_symbol_send_cancel(Host *h, int *in_flight, int *request_id,
                                    const char *idstr, const char *kind,
                                    const char *source) {
  char err[128];
  char idbuf[64];
  int ok = 0;

  if (!h || !h->svc || !in_flight || !*in_flight || !idstr || !idstr[0])
    return;
  snprintf(idbuf, sizeof(idbuf), "%s", idstr);
  ok = service_client_symbol_cancel(h->svc, idbuf, err, sizeof(err)) == 0;
  printf("info host_symbol_cancel kind=%s id=%s ok=%d source=%s\n",
         kind ? kind : "", idbuf, ok, source ? source : "");
  fflush(stdout);
  *in_flight = 0;
  if (request_id)
    *request_id = 0;
}

int host_workspace_symbol_count(const Host *h) {
  const ServiceCandidates *c;

  if (!h || !h->wsym.have_result)
    return 0;
  c = &h->wsym.result.candidates;
  if (!c->present)
    return 0;
  return c->n_candidates;
}

int host_references_count(const Host *h) {
  const ServiceCandidates *c;

  if (!h || !h->refs.have_result)
    return 0;
  c = &h->refs.result.candidates;
  if (!c->present)
    return 0;
  return c->n_candidates;
}

static int host_symbol_result_is_openable(const ServiceCandidates *c) {
  const char *st;

  if (!c || !c->present || !c->ok || c->n_candidates <= 0)
    return 0;
  if (c->timed_out || c->cancelled || c->stale)
    return 0;
  st = c->status;
  return !st[0] || strcmp(st, "ok") == 0 || strcmp(st, "partial") == 0;
}

void host_workspace_symbol_log_status(Host *h, const char *source) {
  const ServiceCandidates *c = &h->wsym.result.candidates;
  const char *status = "idle";

  if (h->wsym.have_result) {
    if (!c->present)
      status = "none";
    else if (!c->ok)
      status = "error";
    else if (c->status[0])
      status = c->status;
    else
      status = c->timed_out ? "timed_out" :
               (c->cancelled ? "cancelled" : (c->stale ? "stale" : "ok"));
  }
  else if (h->wsym.in_flight)
    status = "searching";
  printf("info host_workspace_symbol_status active=%d kind=%s in_flight=%d "
         "pending=%d have_result=%d ok=%d status=%s candidate_count=%d "
         "shown=%d truncated=%d timed_out=%d cancelled=%d stale=%d "
         "selection=%d query_len=%zu query_set=%d limit=%d timeout_ms=%d "
         "source=%s\n",
         h->host_prompt_active &&
             strcmp(h->host_prompt_kind, "workspace-symbol") == 0,
         h->host_prompt_active ? h->host_prompt_kind : "",
         h->wsym.in_flight,
         h->svc ? service_client_symbols_pending(h->svc) : 0,
         h->wsym.have_result,
         h->wsym.have_result && c->present ? c->ok : 0, status,
         h->wsym.have_result && c->present ? c->candidate_count : 0,
         h->wsym.have_result ? c->n_candidates : 0,
         h->wsym.have_result && c->present ? c->truncated : 0,
         h->wsym.have_result && c->present ? c->timed_out : 0,
         h->wsym.have_result && c->present ? c->cancelled : 0,
         h->wsym.have_result && c->present ? c->stale : 0,
         h->wsym.selection, strlen(h->host_prompt_text),
         h->host_prompt_text[0] ? 1 : 0, h->wsym.limit,
         h->wsym.timeout_ms, source ? source : "");
  fflush(stdout);
}

void host_references_log_status(Host *h, const char *source) {
  const ServiceCandidates *c = &h->refs.result.candidates;
  const char *status = "idle";

  if (h->refs.have_result) {
    if (!c->present)
      status = "none";
    else if (!c->ok)
      status = "error";
    else if (c->status[0])
      status = c->status;
    else
      status = c->timed_out ? "timed_out" :
               (c->cancelled ? "cancelled" : (c->stale ? "stale" : "ok"));
  }
  else if (h->refs.in_flight)
    status = "searching";
  printf("info host_references_status active=%d kind=%s in_flight=%d "
         "pending=%d have_result=%d ok=%d status=%s candidate_count=%d "
         "shown=%d truncated=%d timed_out=%d cancelled=%d stale=%d "
         "selection=%d limit=%d timeout_ms=%d include_declaration=%d "
         "source=%s\n",
         h->host_prompt_active &&
             strcmp(h->host_prompt_kind, "references-list") == 0,
         h->host_prompt_active ? h->host_prompt_kind : "",
         h->refs.in_flight,
         h->svc ? service_client_symbols_pending(h->svc) : 0,
         h->refs.have_result,
         h->refs.have_result && c->present ? c->ok : 0, status,
         h->refs.have_result && c->present ? c->candidate_count : 0,
         h->refs.have_result ? c->n_candidates : 0,
         h->refs.have_result && c->present ? c->truncated : 0,
         h->refs.have_result && c->present ? c->timed_out : 0,
         h->refs.have_result && c->present ? c->cancelled : 0,
         h->refs.have_result && c->present ? c->stale : 0,
         h->refs.selection, h->refs.limit, h->refs.timeout_ms,
         h->refs.include_declaration, source ? source : "");
  fflush(stdout);
}

int host_workspace_symbol_open(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "workspace-symbol") == 0)
    host_workspace_symbol_cancel(h, source ? source : "reopen");
  else if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (h->wsym.in_flight)
    host_symbol_send_cancel(h, &h->wsym.in_flight, &h->wsym.request_id,
                            h->wsym.request_id_str, "workspace-symbol",
                            source);
  service_symbol_result_free(&h->wsym.result);
  h->wsym.have_result = 0;
  h->wsym.selection = 0;
  h->wsym.scroll_top = 0;
  h->wsym.last_query[0] = '\0';
  h->wsym.have_last_query = 0;
  h->wsym.message[0] = '\0';
  if (h->wsym.limit < 1)
    h->wsym.limit = HOST_SYMBOL_LIMIT_DEFAULT;
  if (h->wsym.timeout_ms < 1)
    h->wsym.timeout_ms = HOST_SYMBOL_TIMEOUT_DEFAULT;
  host_prompt_open(h, "workspace-symbol", "", "", "", "");
  printf("info host_workspace_symbol action=open source=%s limit=%d "
         "timeout_ms=%d\n",
         source ? source : "command", h->wsym.limit, h->wsym.timeout_ms);
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_workspace_symbol_start(Host *h, const char *query,
                                const char *source) {
  char q[129];
  char err[128];
  char rid[32];
  int id = 0;
  size_t qlen;

  if (!h || !h->svc)
    return 0;
  host_symbol_trim_copy(query, q, sizeof(q));
  qlen = strlen(q);
  if (qlen == 0 || qlen > HOST_SYMBOL_QUERY_CAP || host_symbol_text_has_control(q))
    return 0;
  if (h->wsym.in_flight)
    host_symbol_send_cancel(h, &h->wsym.in_flight, &h->wsym.request_id,
                            h->wsym.request_id_str, "workspace-symbol",
                            source);
  if (h->wsym.have_last_query && strcmp(h->wsym.last_query, q) == 0)
    return 1;
  snprintf(h->wsym.last_query, sizeof(h->wsym.last_query), "%s", q);
  h->wsym.have_last_query = 1;
  service_symbol_result_free(&h->wsym.result);
  h->wsym.have_result = 0;
  h->wsym.selection = 0;
  h->wsym.scroll_top = 0;
  h->wsym.message[0] = '\0';
  if (h->wsym.limit < 1)
    h->wsym.limit = HOST_SYMBOL_LIMIT_DEFAULT;
  if (h->wsym.timeout_ms < 1)
    h->wsym.timeout_ms = HOST_SYMBOL_TIMEOUT_DEFAULT;
  err[0] = '\0';
  if (service_client_workspace_symbol(h->svc, &id, q, h->wsym.limit,
                                      h->wsym.timeout_ms, err,
                                      sizeof(err)) != 0) {
    snprintf(h->wsym.message, sizeof(h->wsym.message), "failed");
    printf("info host_workspace_symbol action=request id=w0 ok=0 "
           "reason=send_failed query_len=%zu source=%s\n", qlen,
           source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return 0;
  }
  h->wsym.in_flight = 1;
  h->wsym.request_id = id;
  snprintf(rid, sizeof(rid), "w%d", id);
  snprintf(h->wsym.request_id_str, sizeof(h->wsym.request_id_str), "%s", rid);
  printf("info host_workspace_symbol action=request id=%s ok=1 query_len=%zu "
         "limit=%d timeout_ms=%d source=%s\n",
         rid, qlen, h->wsym.limit, h->wsym.timeout_ms,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

void host_workspace_symbol_text_changed(Host *h, const char *event) {
  char q[129];

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0)
    return;
  host_symbol_trim_copy(h->host_prompt_text, q, sizeof(q));
  if (!q[0] || !h->host_prompt_text[0]) {
    if (h->wsym.in_flight) {
      host_symbol_send_cancel(h, &h->wsym.in_flight, &h->wsym.request_id,
                              h->wsym.request_id_str, "workspace-symbol",
                              event ? event : "clear");
      printf("info host_workspace_symbol action=clear event=%s source=%s\n",
             event ? event : "edit", event ? event : "");
      fflush(stdout);
    }
    service_symbol_result_free(&h->wsym.result);
    h->wsym.have_result = 0;
    h->wsym.last_query[0] = '\0';
    h->wsym.have_last_query = 0;
    h->wsym.selection = 0;
    h->wsym.scroll_top = 0;
    h->wsym.message[0] = '\0';
    h->redraw_needed = 1;
    return;
  }
  if (strlen(q) > HOST_SYMBOL_QUERY_CAP || host_symbol_text_has_control(q)) {
    host_prompt_error_log(h, "query_too_long");
    return;
  }
  if (h->wsym.have_last_query && strcmp(h->wsym.last_query, q) == 0)
    return;
  (void)host_workspace_symbol_start(h, q, event ? event : "edit");
}

void host_symbols_note_prompt_edit(Host *h) {
  if (!h || !h->host_prompt_active)
    return;
  if (strcmp(h->host_prompt_kind, "workspace-symbol") == 0)
    host_workspace_symbol_text_changed(h, "edit");
}

static int host_symbol_overlay_rows(const Host *h, int header_rows) {
  int avail;

  if (!h || h->line_h <= 0)
    return 1;
  avail = (h->status_top - h->content_top) / h->line_h - header_rows;
  if (avail < 1)
    avail = 1;
  return avail < 12 ? avail : 12;
}

void host_workspace_symbol_move(Host *h, int delta, int page,
                               const char *source) {
  int count = host_workspace_symbol_count(h);
  int sel;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0)
    return;
  sel = h->wsym.selection;
  if (count <= 0) {
    sel = 0;
    printf("info host_symbol_select kind=workspace-symbol action=move "
           "index=0 count=0 source=%s\n", source ? source : "");
    fflush(stdout);
    return;
  }
  if (page == 1)
    sel = 0;
  else if (page == -1)
    sel = count - 1;
  else if (page == 2 || page == -2) {
    int rows = host_symbol_overlay_rows(h, 2);
    int step = rows > 1 ? rows - 1 : 1;
    int max_scroll = count > rows ? count - rows : 0;
    int before = h->wsym.scroll_top;
    int scroll = before;

    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll != before)
      before = scroll;
    scroll += page == 2 ? step : -step;
    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll == before) {
      sel = page == 2 ? count - 1 : 0;
    }
    else {
      if (sel < scroll)
        sel = scroll;
      if (sel >= scroll + rows)
        sel = scroll + rows - 1;
    }
    h->wsym.scroll_top = scroll;
  }
  else
    sel += delta;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->wsym.selection = sel;
  printf("info host_symbol_select kind=workspace-symbol action=move "
         "index=%d count=%d source=%s\n", sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}

void host_workspace_symbol_select_index(Host *h, int index,
                                       const char *candidate_id,
                                       const char *source) {
  const ServiceCandidates *c;
  int count = host_workspace_symbol_count(h);
  int sel = -1;
  int i;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0)
    return;
  c = &h->wsym.result.candidates;
  if (!c->present || count <= 0)
    return;
  if (candidate_id && candidate_id[0]) {
    for (i = 0; i < count; i++) {
      if (c->items[i].id && strcmp(c->items[i].id, candidate_id) == 0) {
        sel = i;
        break;
      }
    }
  }
  else if (index >= 0 && index < count)
    sel = index;
  if (sel < 0)
    return;
  h->wsym.selection = sel;
  printf("info host_symbol_select kind=workspace-symbol action=select "
         "index=%d count=%d source=%s\n", sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}

static const ServiceCandidate *host_symbol_selected(const Host *h,
                                                     int wsym) {
  const ServiceCandidates *c = wsym ? &h->wsym.result.candidates
                                    : &h->refs.result.candidates;
  int count = wsym ? host_workspace_symbol_count(h)
                   : host_references_count(h);
  int sel = wsym ? h->wsym.selection : h->refs.selection;

  if (!c || !c->present || count <= 0)
    return NULL;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  if (!c->items)
    return NULL;
  return &c->items[sel];
}

static int host_symbol_open_candidate(Host *h, const ServiceCandidate *it,
                                      int split, int *response_ok_out,
                                      const char **code_out) {
  char pathbuf[4100];
  char pth_esc[8300];
  char fields[9000];
  int ok;
  int response_ok;
  const char *code = "";

  if (response_ok_out)
    *response_ok_out = 0;
  if (code_out)
    *code_out = "failed";
  if (!h || !h->svc || !it || !it->path || !it->path[0])
    return 0;
  snprintf(pathbuf, sizeof(pathbuf), "%s", it->path);
  if (json_escape_string(pathbuf, pth_esc, sizeof(pth_esc)) != 0)
    return 0;
  if (split)
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,"
             "\"open_in\":\"split\",\"orientation\":\"vertical\","
             "\"replace\":true,\"base\":\"workspace\"",
             pth_esc, it->line > 0 ? it->line : 1,
             it->col > 0 ? it->col : 1);
  else
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true,"
             "\"base\":\"workspace\"",
             pth_esc, it->line > 0 ? it->line : 1,
             it->col > 0 ? it->col : 1);
  ok = host_send_window_request(h, "open-file", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  if (!(ok && response_ok)) {
    code = ok ? service_client_last_code(h->svc) : "send_failed";
    if (!code || !code[0])
      code = "failed";
  }
  if (response_ok_out)
    *response_ok_out = response_ok;
  if (code_out)
    *code_out = code;
  return ok && response_ok;
}

static int host_symbol_activate_log(Host *h, int wsym, const char *opname,
                                    const char *source, int split) {
  const ServiceCandidates *c = wsym ? &h->wsym.result.candidates
                                    : &h->refs.result.candidates;
  const ServiceCandidate *it;
  char pth_esc[256];
  char root_esc[128];
  char msg[128];
  int count = wsym ? host_workspace_symbol_count(h)
                   : host_references_count(h);
  int sel = wsym ? h->wsym.selection : h->refs.selection;
  int response_ok = 0;
  const char *code = "";
  int ok;
  int in_flight = wsym ? h->wsym.in_flight : h->refs.in_flight;

  if (in_flight) {
    snprintf(msg, sizeof(msg), "%s: searching",
             wsym ? "workspace symbols" : "find references");
    printf("info %s action=activate source=%s selection=%d count=%d ok=0 "
           "response_ok=0 reason=searching no_mutation=1\n",
           opname, source ? source : "", sel, count);
    fflush(stdout);
    host_yell(h, source ? source : "command", msg);
    return 0;
  }
  if (!host_symbol_result_is_openable(c)) {
    const char *reason = "no_result";

    if (!c->present || !c->ok)
      reason = "failed";
    else if (c->status[0] && strcmp(c->status, "ok") != 0)
      reason = c->status;
    printf("info %s action=activate source=%s selection=%d count=%d ok=0 "
           "response_ok=0 reason=%s no_mutation=1\n",
           opname, source ? source : "", sel, count, reason);
    fflush(stdout);
    if (strcmp(reason, "timed_out") == 0)
      snprintf(msg, sizeof(msg), "%s: timed out",
               wsym ? "workspace symbols" : "find references");
    else if (strcmp(reason, "cancelled") == 0)
      snprintf(msg, sizeof(msg), "%s: cancelled",
               wsym ? "workspace symbols" : "find references");
    else if (strcmp(reason, "stale") == 0)
      snprintf(msg, sizeof(msg), "%s: stale",
               wsym ? "workspace symbols" : "find references");
    else if (strcmp(reason, "no_word") == 0)
      snprintf(msg, sizeof(msg), "find references: no word");
    else if (count <= 0)
      snprintf(msg, sizeof(msg), "%s: %s",
               wsym ? "workspace symbols" : "find references",
               wsym ? "no symbols" : "no references");
    else
      snprintf(msg, sizeof(msg), "%s: cannot open",
               wsym ? "workspace symbols" : "find references");
    host_yell(h, source ? source : "command", msg);
    return 0;
  }
  it = host_symbol_selected(h, wsym);
  if (!it) {
    printf("info %s action=activate source=%s selection=%d count=%d ok=0 "
           "response_ok=0 reason=invalid_candidate no_mutation=1\n",
           opname, source ? source : "", sel, count);
    fflush(stdout);
    return 0;
  }
  host_symbol_log_path(it->path ? it->path : "", pth_esc, sizeof(pth_esc));
  host_symbol_log_path(it->root_path ? it->root_path : "", root_esc,
                       sizeof(root_esc));
  if (wsym) {
    h->wsym.in_flight = 0;
    h->wsym.request_id = 0;
  }
  else {
    h->refs.in_flight = 0;
    h->refs.request_id = 0;
  }
  host_prompt_clear(h, "submit");
  ok = host_symbol_open_candidate(h, it, split, &response_ok, &code);
  if (wsym) {
    printf("info host_workspace_symbol action=activate source=%s selection=%d "
           "count=%d id=%s path=\"%s\" line=%d col=%d provider=%s root_id=%s "
           "root_path=\"%s\" split=%d ok=%d response_ok=%d code=%s\n",
           source ? source : "", sel, count, it->id ? it->id : "", pth_esc,
           it->line, it->col, it->provider ? it->provider : "",
           it->root_id ? it->root_id : "", root_esc, split ? 1 : 0, ok,
           response_ok, code ? code : "");
    fflush(stdout);
  }
  else {
    printf("info host_references action=activate source=%s selection=%d "
           "count=%d id=%s path=\"%s\" line=%d col=%d provider=%s root_id=%s "
           "root_path=\"%s\" split=%d ok=%d response_ok=%d code=%s\n",
           source ? source : "", sel, count, it->id ? it->id : "", pth_esc,
           it->line, it->col, it->provider ? it->provider : "",
           it->root_id ? it->root_id : "", root_esc, split ? 1 : 0, ok,
           response_ok, code ? code : "");
    fflush(stdout);
  }
  if (ok)
    host_reveal_cursor(h);
  h->redraw_needed = 1;
  return ok;
}

int host_workspace_symbol_activate(Host *h, const char *source, int split) {
  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0 || !h->svc)
    return 0;
  return host_symbol_activate_log(h, 1, "host_workspace_symbol", source,
                                  split);
}

void host_workspace_symbol_cancel(Host *h, const char *source) {
  int was;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0)
    return;
  was = h->wsym.in_flight;
  if (h->wsym.in_flight)
    host_symbol_send_cancel(h, &h->wsym.in_flight, &h->wsym.request_id,
                            h->wsym.request_id_str, "workspace-symbol",
                            source);
  printf("info host_workspace_symbol action=cancel source=%s selection=%d "
         "count=%d in_flight=%d no_mutation=1\n",
         source ? source : "key", h->wsym.selection,
         host_workspace_symbol_count(h), was);
  fflush(stdout);
  host_prompt_clear(h, "cancel");
  h->redraw_needed = 1;
}

int host_workspace_symbol_closing(Host *h, const char *event) {
  if (!h || !h->wsym.in_flight)
    return 0;
  host_symbol_send_cancel(h, &h->wsym.in_flight, &h->wsym.request_id,
                          h->wsym.request_id_str, "workspace-symbol",
                          event ? event : "close");
  return 1;
}

int host_find_references(Host *h, const char *symbol, const char *path,
                         int include_declaration, int limit, int timeout_ms,
                         const char *source) {
  char sym[257];
  char pbuf[512];
  char err[128];
  char rid[32];
  int explicit_sym = 0;
  int id = 0;

  if (!h || !h->svc)
    return 0;
  host_symbol_trim_copy(symbol ? symbol : "", sym, sizeof(sym));
  host_symbol_trim_copy(path ? path : "", pbuf, sizeof(pbuf));
  explicit_sym = sym[0] != '\0';
  if (sym[0] && (strlen(sym) > 256 || host_symbol_text_has_control(sym))) {
    printf("info host_references action=request ok=0 reason=invalid_symbol "
           "no_mutation=1 source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (!explicit_sym &&
      (host_special_on_active_pane(h) ||
       host_entry_is_editable(host_focused_entry(h)) == 0)) {
    printf("info host_references action=request ok=0 reason=not_editable "
           "no_mutation=1 source=%s\n", source ? source : "");
    fflush(stdout);
    host_yell(h, source ? source : "command", "find references: not editable");
    return 0;
  }
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "references-list") == 0)
    host_references_cancel(h, source ? source : "reopen");
  else if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (h->refs.in_flight)
    host_symbol_send_cancel(h, &h->refs.in_flight, &h->refs.request_id,
                            h->refs.request_id_str, "references", source);
  service_symbol_result_free(&h->refs.result);
  h->refs.have_result = 0;
  h->refs.selection = 0;
  h->refs.scroll_top = 0;
  h->refs.message[0] = '\0';
  if (limit < 1 || limit > 200)
    limit = HOST_SYMBOL_LIMIT_DEFAULT;
  if (timeout_ms < 1 || timeout_ms > 30000)
    timeout_ms = HOST_SYMBOL_TIMEOUT_DEFAULT;
  h->refs.limit = limit;
  h->refs.timeout_ms = timeout_ms;
  h->refs.include_declaration = include_declaration ? 1 : 0;
  host_prompt_open(h, "references-list", "", "", "", "");
  printf("info host_references action=open source=%s explicit=%d "
         "include_declaration=%d limit=%d timeout_ms=%d\n",
         source ? source : "command", explicit_sym ? 1 : 0,
         h->refs.include_declaration, limit, timeout_ms);
  fflush(stdout);
  err[0] = '\0';
  if (service_client_references(h->svc, &id, explicit_sym ? sym : NULL,
                                pbuf[0] ? pbuf : NULL,
                                h->refs.include_declaration, limit,
                                timeout_ms, err, sizeof(err)) != 0) {
    snprintf(h->refs.message, sizeof(h->refs.message), "failed");
    printf("info host_references action=request id=w0 ok=0 "
           "reason=send_failed source=%s\n", source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return 0;
  }
  h->refs.in_flight = 1;
  h->refs.request_id = id;
  snprintf(rid, sizeof(rid), "w%d", id);
  snprintf(h->refs.request_id_str, sizeof(h->refs.request_id_str), "%s", rid);
  printf("info host_references action=request id=%s ok=1 explicit=%d "
         "include_declaration=%d limit=%d timeout_ms=%d source=%s\n",
         rid, explicit_sym ? 1 : 0, h->refs.include_declaration, limit,
         timeout_ms, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

void host_references_move(Host *h, int delta, int page, const char *source) {
  int count = host_references_count(h);
  int sel;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "references-list") != 0)
    return;
  sel = h->refs.selection;
  if (count <= 0) {
    sel = 0;
    printf("info host_symbol_select kind=references-list action=move "
           "index=0 count=0 source=%s\n", source ? source : "");
    fflush(stdout);
    return;
  }
  if (page == 1)
    sel = 0;
  else if (page == -1)
    sel = count - 1;
  else if (page == 2 || page == -2) {
    int rows = host_symbol_overlay_rows(h, 1);
    int step = rows > 1 ? rows - 1 : 1;
    int max_scroll = count > rows ? count - rows : 0;
    int before = h->refs.scroll_top;
    int scroll = before;

    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll != before)
      before = scroll;
    scroll += page == 2 ? step : -step;
    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll == before) {
      sel = page == 2 ? count - 1 : 0;
    }
    else {
      if (sel < scroll)
        sel = scroll;
      if (sel >= scroll + rows)
        sel = scroll + rows - 1;
    }
    h->refs.scroll_top = scroll;
  }
  else
    sel += delta;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->refs.selection = sel;
  printf("info host_symbol_select kind=references-list action=move "
         "index=%d count=%d source=%s\n", sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}

void host_references_select_index(Host *h, int index,
                                  const char *candidate_id,
                                  const char *source) {
  const ServiceCandidates *c;
  int count = host_references_count(h);
  int sel = -1;
  int i;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "references-list") != 0)
    return;
  c = &h->refs.result.candidates;
  if (!c->present || count <= 0)
    return;
  if (candidate_id && candidate_id[0]) {
    for (i = 0; i < count; i++) {
      if (c->items[i].id && strcmp(c->items[i].id, candidate_id) == 0) {
        sel = i;
        break;
      }
    }
  }
  else if (index >= 0 && index < count)
    sel = index;
  if (sel < 0)
    return;
  h->refs.selection = sel;
  printf("info host_symbol_select kind=references-list action=select "
         "index=%d count=%d source=%s\n", sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_references_activate(Host *h, const char *source, int split) {
  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "references-list") != 0 || !h->svc)
    return 0;
  return host_symbol_activate_log(h, 0, "host_references", source, split);
}

void host_references_cancel(Host *h, const char *source) {
  int was;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "references-list") != 0)
    return;
  was = h->refs.in_flight;
  if (h->refs.in_flight)
    host_symbol_send_cancel(h, &h->refs.in_flight, &h->refs.request_id,
                            h->refs.request_id_str, "references", source);
  printf("info host_references action=cancel source=%s selection=%d count=%d "
         "in_flight=%d no_mutation=1\n",
         source ? source : "key", h->refs.selection,
         host_references_count(h), was);
  fflush(stdout);
  host_prompt_clear(h, "cancel");
  h->redraw_needed = 1;
}

int host_references_closing(Host *h, const char *event) {
  if (!h || !h->refs.in_flight)
    return 0;
  host_symbol_send_cancel(h, &h->refs.in_flight, &h->refs.request_id,
                          h->refs.request_id_str, "references",
                          event ? event : "close");
  return 1;
}

static void host_symbol_result_message(ServiceCandidates *c, int wsym,
                                       char *msg, size_t cap) {
  const char *st = c->status;

  if (!c->present || !c->ok)
    snprintf(msg, cap, "failed");
  else if (c->timed_out || strcmp(st, "timed_out") == 0)
    snprintf(msg, cap, "timed out");
  else if (c->cancelled || strcmp(st, "cancelled") == 0)
    snprintf(msg, cap, "cancelled");
  else if (c->stale || strcmp(st, "stale") == 0)
    snprintf(msg, cap, "stale");
  else if (strcmp(st, "no_word") == 0)
    snprintf(msg, cap, "no word");
  else if (strcmp(st, "no_result") == 0 || c->n_candidates <= 0)
    snprintf(msg, cap, wsym ? "no symbols" : "no references");
  else
    msg[0] = '\0';
}

void host_symbols_poll(Host *h) {
  ServiceSymbolResult sr;

  if (!h || !h->svc)
    return;
  while (service_client_take_symbol(h->svc, &sr)) {
    const char *id = sr.request_id ? sr.request_id : "";
    int matched = 0;

    if (h->wsym.in_flight && h->wsym.request_id_str[0] &&
        strcmp(id, h->wsym.request_id_str) == 0) {
      h->wsym.in_flight = 0;
      h->wsym.request_id = 0;
      service_symbol_result_free(&h->wsym.result);
      h->wsym.result = sr;
      memset(&sr, 0, sizeof(sr));
      h->wsym.have_result = 1;
      h->wsym.selection = 0;
      h->wsym.scroll_top = 0;
      host_symbol_result_message(&h->wsym.result.candidates, 1,
                                 h->wsym.message, sizeof(h->wsym.message));
      printf("info host_workspace_symbol action=result id=%s status=%s "
             "candidate_count=%d shown=%d truncated=%d timed_out=%d "
             "cancelled=%d stale=%d query_id=%s index_revision=%lld code=%s "
             "source=poll\n",
             id, h->wsym.result.candidates.status,
             h->wsym.result.candidates.candidate_count,
             h->wsym.result.candidates.n_candidates,
             h->wsym.result.candidates.truncated,
             h->wsym.result.candidates.timed_out,
             h->wsym.result.candidates.cancelled,
             h->wsym.result.candidates.stale,
             h->wsym.result.candidates.query_id
                 ? h->wsym.result.candidates.query_id : "",
             h->wsym.result.candidates.index_revision,
             h->wsym.result.candidates.ok ? "" : "error");
      fflush(stdout);
      if (h->host_prompt_active &&
          strcmp(h->host_prompt_kind, "workspace-symbol") == 0 &&
          (!h->wsym.result.candidates.ok ||
           h->wsym.result.candidates.timed_out ||
           h->wsym.result.candidates.cancelled ||
           h->wsym.result.candidates.stale)) {
        char ymsg[96];

        snprintf(ymsg, sizeof(ymsg), "workspace symbols: %s",
                 h->wsym.message[0] ? h->wsym.message : "no result");
        host_yell(h, "symbol", ymsg);
      }
      matched = 1;
    }
    else if (h->refs.in_flight && h->refs.request_id_str[0] &&
             strcmp(id, h->refs.request_id_str) == 0) {
      h->refs.in_flight = 0;
      h->refs.request_id = 0;
      service_symbol_result_free(&h->refs.result);
      h->refs.result = sr;
      memset(&sr, 0, sizeof(sr));
      h->refs.have_result = 1;
      h->refs.selection = 0;
      h->refs.scroll_top = 0;
      host_symbol_result_message(&h->refs.result.candidates, 0,
                                 h->refs.message, sizeof(h->refs.message));
      printf("info host_references action=result id=%s status=%s "
             "candidate_count=%d shown=%d truncated=%d timed_out=%d "
             "cancelled=%d stale=%d query_id=%s index_revision=%lld code=%s "
             "source=poll\n",
             id, h->refs.result.candidates.status,
             h->refs.result.candidates.candidate_count,
             h->refs.result.candidates.n_candidates,
             h->refs.result.candidates.truncated,
             h->refs.result.candidates.timed_out,
             h->refs.result.candidates.cancelled,
             h->refs.result.candidates.stale,
             h->refs.result.candidates.query_id
                 ? h->refs.result.candidates.query_id : "",
             h->refs.result.candidates.index_revision,
             h->refs.result.candidates.ok ? "" : "error");
      fflush(stdout);
      if (h->host_prompt_active &&
          strcmp(h->host_prompt_kind, "references-list") == 0 &&
          h->refs.message[0] &&
          strcmp(h->refs.message, "no references") != 0) {
        char ymsg[96];

        snprintf(ymsg, sizeof(ymsg), "find references: %s",
                 h->refs.message);
        host_yell(h, "symbol", ymsg);
      }
      matched = 1;
    }
    if (!matched) {
      const char *st = sr.candidates.status[0] ? sr.candidates.status
                                                : "stale";
      int ws = h->wsym.request_id_str[0] &&
               strcmp(id, h->wsym.request_id_str) == 0;

      printf("info host_symbol_query action=stale kind=%s id=%s status=%s "
             "no_mutation=1 source=poll\n",
             ws ? "workspace-symbol" : "symbol", id, st);
      fflush(stdout);
    }
    service_symbol_result_free(&sr);
    h->redraw_needed = 1;
  }
}

void host_symbols_cleanup(Host *h) {
  if (!h)
    return;
  service_symbol_result_free(&h->wsym.result);
  service_symbol_result_free(&h->refs.result);
}

int host_symbols_script(Host *h, const char *cmd, char *rest) {
  char *c = rest;
  char action[32];
  int wsym = cmd && (strcmp(cmd, "symbols") == 0 ||
                     strcmp(cmd, "workspace-symbol") == 0 ||
                     strcmp(cmd, "workspace-symbols") == 0);

  if (!h || !cmd || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (wsym) {
    if (strcmp(action, "open") == 0) {
      if (!host_workspace_symbol_open(h, "script"))
        return -1;
    }
    else if (strcmp(action, "query") == 0 ||
             strcmp(action, "text") == 0 ||
             strcmp(action, "filter") == 0) {
      char *q = trim_script_rest(c);
      char plain[1024];

      unescape_script_text(q, plain, sizeof(plain));
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "workspace-symbol") != 0) {
        if (!host_workspace_symbol_open(h, "script"))
          return -1;
      }
      host_prompt_set_text(h, plain, strlen(plain));
      host_prompt_log(h, "edit");
      host_workspace_symbol_text_changed(h, "script");
    }
    else if (strcmp(action, "wait") == 0) {
      char tok[32];
      int timeout = HOST_SERVICE_WAIT_MS;
      double deadline;
      int ok;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!host_symbol_nonneg_int(tok))
          return -1;
        timeout = atoi(tok);
        if (timeout < 1)
          timeout = 1;
        if (timeout > 60000)
          timeout = 60000;
      }
      deadline = now_ms() + (double)timeout;
      for (;;) {
        int pending = h->wsym.in_flight ||
                      (h->svc &&
                       service_client_symbols_pending(h->svc) > 0);

        if (!pending)
          break;
        if (now_ms() >= deadline)
          break;
        if (host_pump_service(h, 10, 0) != 0)
          return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      ok = !h->wsym.in_flight &&
           (!h->svc || service_client_symbols_pending(h->svc) == 0);
      printf("info host_symbol_wait kind=workspace-symbol ok=%d pending=%d "
             "timeout_ms=%d source=script\n",
             ok, h->wsym.in_flight, timeout);
      fflush(stdout);
    }
    else if (strcmp(action, "next") == 0 ||
             strcmp(action, "down") == 0) {
      host_workspace_symbol_move(h, 1, 0, "script");
    }
    else if (strcmp(action, "prev") == 0 ||
             strcmp(action, "up") == 0) {
      host_workspace_symbol_move(h, -1, 0, "script");
    }
    else if (strcmp(action, "page-down") == 0) {
      host_workspace_symbol_move(h, 0, 2, "script");
    }
    else if (strcmp(action, "page-up") == 0) {
      host_workspace_symbol_move(h, 0, -2, "script");
    }
    else if (strcmp(action, "home") == 0) {
      host_workspace_symbol_move(h, 0, 1, "script");
    }
    else if (strcmp(action, "end") == 0) {
      host_workspace_symbol_move(h, 0, -1, "script");
    }
    else if (strcmp(action, "select") == 0) {
      char *arg = trim_script_rest(c);
      char *end = NULL;
      long idx = -1;

      if (!arg[0])
        return -1;
      idx = strtol(arg, &end, 10);
      if (end != arg && *end == '\0') {
        if (idx < 1 || idx > host_workspace_symbol_count(h))
          return -1;
        host_workspace_symbol_select_index(h, (int)idx - 1, NULL, "script");
      }
      else {
        int count = host_workspace_symbol_count(h);
        int found = 0;
        int i;
        const ServiceCandidates *sc = &h->wsym.result.candidates;

        for (i = 0; sc->present && i < count; i++) {
          if (sc->items[i].id && strcmp(sc->items[i].id, arg) == 0) {
            found = 1;
            break;
          }
        }
        if (!found)
          return -1;
        host_workspace_symbol_select_index(h, 0, arg, "script");
      }
    }
    else if (strcmp(action, "activate") == 0) {
      char tok[32];
      int split = 0;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (strcmp(tok, "split") == 0)
          split = 1;
        else if (strcmp(tok, "current") == 0 || strcmp(tok, "direct") == 0)
          split = 0;
        else
          return -1;
      }
      if (!host_workspace_symbol_activate(h, "script", split))
        return -1;
    }
    else if (strcmp(action, "cancel") == 0 ||
             strcmp(action, "close") == 0) {
      host_workspace_symbol_cancel(h, "script");
    }
    else if (strcmp(action, "timeout") == 0 ||
             strcmp(action, "timeout-ms") == 0) {
      char tok[32];
      int v;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !host_symbol_nonneg_int(tok))
        return -1;
      v = atoi(tok);
      if (v < 1 || v > 30000)
        return -1;
      h->wsym.timeout_ms = v;
      printf("info host_workspace_symbol action=option timeout_ms=%d "
             "source=script\n", v);
      fflush(stdout);
    }
    else if (strcmp(action, "limit") == 0) {
      char tok[32];
      int v;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !host_symbol_nonneg_int(tok))
        return -1;
      v = atoi(tok);
      if (v < 1 || v > 200)
        return -1;
      h->wsym.limit = v;
      printf("info host_workspace_symbol action=option limit=%d source=script\n",
             v);
      fflush(stdout);
    }
    else if (strcmp(action, "status") == 0) {
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      host_workspace_symbol_log_status(h, "script");
    }
    else
      return -1;
    h->redraw_needed = 1;
    return 0;
  }
  if (strcmp(action, "open") == 0) {
    if (!host_find_references(h, NULL, NULL, 0, 0, 0, "script"))
      return -1;
  }
  else if (strcmp(action, "run") == 0) {
    char *sym = trim_script_rest(c);
    char plain[512];
    char tok[512];
    char *restp;
    char *ptr;

    if (!sym[0])
      return -1;
    unescape_script_text(sym, plain, sizeof(plain));
    restp = plain;
    if (!split_script_word(&restp, tok, sizeof(tok)))
      return -1;
    ptr = restp;
    while (*ptr == ' ' || *ptr == '\t')
      ptr++;
    if (!host_find_references(h, tok, ptr[0] ? ptr : NULL,
                              h->refs.include_declaration, h->refs.limit,
                              h->refs.timeout_ms, "script"))
      return -1;
  }
  else if (strcmp(action, "wait") == 0) {
    char tok[32];
    int timeout = HOST_SERVICE_WAIT_MS;
    double deadline;
    int ok;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (!host_symbol_nonneg_int(tok))
        return -1;
      timeout = atoi(tok);
      if (timeout < 1)
        timeout = 1;
      if (timeout > 60000)
        timeout = 60000;
    }
    deadline = now_ms() + (double)timeout;
    for (;;) {
      int pending = h->refs.in_flight ||
                    (h->svc && service_client_symbols_pending(h->svc) > 0);

      if (!pending)
        break;
      if (now_ms() >= deadline)
        break;
      if (host_pump_service(h, 10, 0) != 0)
        return -1;
    }
    if (host_pump_service(h, 0, 0) != 0)
      return -1;
    ok = !h->refs.in_flight &&
         (!h->svc || service_client_symbols_pending(h->svc) == 0);
    printf("info host_symbol_wait kind=references-list ok=%d pending=%d "
           "timeout_ms=%d source=script\n",
           ok, h->refs.in_flight, timeout);
    fflush(stdout);
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    host_references_move(h, 1, 0, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    host_references_move(h, -1, 0, "script");
  }
  else if (strcmp(action, "page-down") == 0) {
    host_references_move(h, 0, 2, "script");
  }
  else if (strcmp(action, "page-up") == 0) {
    host_references_move(h, 0, -2, "script");
  }
  else if (strcmp(action, "home") == 0) {
    host_references_move(h, 0, 1, "script");
  }
  else if (strcmp(action, "end") == 0) {
    host_references_move(h, 0, -1, "script");
  }
  else if (strcmp(action, "select") == 0) {
    char *arg = trim_script_rest(c);
    char *end = NULL;
    long idx = -1;

    if (!arg[0])
      return -1;
    idx = strtol(arg, &end, 10);
    if (end != arg && *end == '\0') {
      if (idx < 1 || idx > host_references_count(h))
        return -1;
      host_references_select_index(h, (int)idx - 1, NULL, "script");
    }
    else {
      int count = host_references_count(h);
      int found = 0;
      int i;
      const ServiceCandidates *sc = &h->refs.result.candidates;

      for (i = 0; sc->present && i < count; i++) {
        if (sc->items[i].id && strcmp(sc->items[i].id, arg) == 0) {
          found = 1;
          break;
        }
      }
      if (!found)
        return -1;
      host_references_select_index(h, 0, arg, "script");
    }
  }
  else if (strcmp(action, "activate") == 0) {
    char tok[32];
    int split = 0;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "split") == 0)
        split = 1;
      else if (strcmp(tok, "current") == 0 || strcmp(tok, "direct") == 0)
        split = 0;
      else
        return -1;
    }
    if (!host_references_activate(h, "script", split))
      return -1;
  }
  else if (strcmp(action, "cancel") == 0 ||
           strcmp(action, "close") == 0) {
    host_references_cancel(h, "script");
  }
  else if (strcmp(action, "timeout") == 0 ||
           strcmp(action, "timeout-ms") == 0) {
    char tok[32];
    int v;

    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !host_symbol_nonneg_int(tok))
      return -1;
    v = atoi(tok);
    if (v < 1 || v > 30000)
      return -1;
    h->refs.timeout_ms = v;
    printf("info host_references action=option timeout_ms=%d source=script\n",
           v);
    fflush(stdout);
  }
  else if (strcmp(action, "limit") == 0) {
    char tok[32];
    int v;

    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !host_symbol_nonneg_int(tok))
      return -1;
    v = atoi(tok);
    if (v < 1 || v > 200)
      return -1;
    h->refs.limit = v;
    printf("info host_references action=option limit=%d source=script\n", v);
    fflush(stdout);
  }
  else if (strcmp(action, "include-declaration") == 0 ||
           strcmp(action, "include_declaration") == 0) {
    char tok[32];

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    if (strcmp(tok, "on") == 0 || strcmp(tok, "true") == 0 ||
        strcmp(tok, "1") == 0)
      h->refs.include_declaration = 1;
    else if (strcmp(tok, "off") == 0 || strcmp(tok, "false") == 0 ||
             strcmp(tok, "0") == 0)
      h->refs.include_declaration = 0;
    else
      return -1;
    printf("info host_references action=option include_declaration=%d "
           "source=script\n", h->refs.include_declaration);
    fflush(stdout);
  }
  else if (strcmp(action, "status") == 0) {
    if (host_pump_service(h, 0, 0) != 0)
      return -1;
    host_references_log_status(h, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


/* ---------- native man page viewer (async read-only UI) ---------- */

static int host_man_valid_page(const char *page) {
  size_t i;
  size_t len;

  if (!page || !page[0])
    return 0;
  len = strlen(page);
  if (len > HOST_MAN_PAGE_CAP)
    return 0;
  for (i = 0; i < len; i++) {
    unsigned char c = (unsigned char)page[i];

    if ((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'))
      continue;
    if (i > 0 && (c == '.' || c == '_' || c == '-'))
      continue;
    return 0;
  }
  return 1;
}


static int host_man_valid_section(const char *section) {
  size_t i;
  size_t len;

  if (!section || !section[0])
    return 1;
  len = strlen(section);
  if (len > HOST_MAN_SECTION_CAP)
    return 0;
  if (section[0] < '1' || section[0] > '9')
    return 0;
  for (i = 1; i < len; i++) {
    if (section[i] < 'a' || section[i] > 'z')
      return 0;
  }
  return 1;
}


/* Parse "page", "page section" or "page(section)" from a bounded prompt or
 * script string into safe page/section buffers. Never echoes the input. */
int host_man_parse_query(const char *text, char *page, size_t pagecap,
                                char *section, size_t seccap,
                                const char **reason) {
  char buf[2048];
  char *p;
  char *end;
  char *q;
  size_t n;

  if (reason)
    *reason = "invalid_page";
  if (page && pagecap)
    page[0] = '\0';
  if (section && seccap)
    section[0] = '\0';
  if (!text)
    text = "";
  n = strlen(text);
  if (n >= sizeof(buf))
    n = sizeof(buf) - 1;
  memcpy(buf, text, n);
  buf[n] = '\0';
  p = buf;
  while (*p == ' ' || *p == '\t')
    p++;
  end = p + strlen(p);
  while (end > p && (end[-1] == ' ' || end[-1] == '\t' ||
                     end[-1] == '\r' || end[-1] == '\n'))
    end--;
  *end = '\0';
  if (!*p) {
    if (reason)
      *reason = "empty_page";
    return 0;
  }
  for (q = p; *q; q++) {
    unsigned char c = (unsigned char)*q;

    if (c < 0x20 || c == 0x7f) {
      if (reason)
        *reason = "invalid_page";
      return 0;
    }
  }
  q = p;
  while (*q && *q != ' ' && *q != '\t' && *q != '(')
    q++;
  n = (size_t)(q - p);
  if (n == 0) {
    if (reason)
      *reason = "invalid_page";
    return 0;
  }
  if (n > HOST_MAN_PAGE_CAP) {
    if (reason)
      *reason = "page_too_long";
    return 0;
  }
  if (page && pagecap) {
    if (n >= pagecap)
      n = pagecap - 1;
    memcpy(page, p, n);
    page[n] = '\0';
  }
  {
    char pagebuf[HOST_MAN_PAGE_CAP + 1];
    size_t pn = (size_t)(q - p);
    char secbuf[HOST_MAN_SECTION_CAP + 1];

    if (pn > HOST_MAN_PAGE_CAP)
      pn = HOST_MAN_PAGE_CAP;
    memcpy(pagebuf, p, pn);
    pagebuf[pn] = '\0';
    secbuf[0] = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    if (*q == '(') {
      char *close = strchr(q + 1, ')');
      char *after;

      if (!close) {
        if (reason)
          *reason = "invalid_section";
        return 0;
      }
      n = (size_t)(close - (q + 1));
      if (n > HOST_MAN_SECTION_CAP) {
        if (reason)
          *reason = "invalid_section";
        return 0;
      }
      memcpy(secbuf, q + 1, n);
      secbuf[n] = '\0';
      after = close + 1;
      while (*after == ' ' || *after == '\t')
        after++;
      if (*after) {
        if (reason)
          *reason = "invalid_section";
        return 0;
      }
    }
    else if (*q) {
      char *s = q;

      while (*q && *q != ' ' && *q != '\t')
        q++;
      n = (size_t)(q - s);
      if (n > HOST_MAN_SECTION_CAP) {
        if (reason)
          *reason = "invalid_section";
        return 0;
      }
      memcpy(secbuf, s, n);
      secbuf[n] = '\0';
      while (*q == ' ' || *q == '\t')
        q++;
      if (*q) {
        if (reason)
          *reason = "invalid_section";
        return 0;
      }
    }
    if (!host_man_valid_page(pagebuf)) {
      if (reason)
        *reason = *pagebuf ? "invalid_page" : "empty_page";
      return 0;
    }
    if (secbuf[0] && !host_man_valid_section(secbuf)) {
      if (reason)
        *reason = "invalid_section";
      return 0;
    }
    if (page && pagecap)
      snprintf(page, pagecap, "%s", pagebuf);
    if (section && seccap)
      snprintf(section, seccap, "%s", secbuf);
  }
  return 1;
}


static void host_man_log_result(Host *h, const ServiceManResult *r,
                                const char *source) {
  const char *status;
  char statusbuf[32];

  if (!r || !h)
    return;
  status = r->status;
  if (!status || !status[0]) {
    if (!r->ok)
      status = "error";
    else if (r->timed_out)
      status = "timed_out";
    else if (r->cancelled)
      status = "cancelled";
    else
      status = "ok";
  }
  snprintf(statusbuf, sizeof(statusbuf), "%s", status);
  printf("info man_result id=%s ok=%d status=%s lines=%d line_count=%d "
         "output_bytes=%d sections=%d links=%d ambiguous_sections=%d "
         "truncated=%d truncated_bytes=%d truncated_lines=%d "
         "truncated_width=%d links_truncated=%d sections_truncated=%d "
         "timed_out=%d cancelled=%d timeout_ms=%d code=%s line_index=%d "
         "section_index=%d link_index=%d source=%s\n",
         r->request_id ? r->request_id : "", r->ok, statusbuf, r->n_lines,
         r->line_count, r->output_bytes, r->n_sections, r->n_links,
         r->n_ambiguous_sections, r->truncated, r->truncated_bytes,
         r->truncated_lines, r->truncated_width, r->links_truncated,
         r->sections_truncated, r->timed_out, r->cancelled, r->timeout_ms,
         r->code, h->man.scroll_top, h->man.section_index, h->man.link_index,
         source ? source : "");
  fflush(stdout);
}


int host_man_active(const Host *h) {
  return h && h->man.active && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_MAN;
}


static const ServicePane *host_man_target_pane(Host *h) {
  if (!host_man_active(h))
    return NULL;
  return host_special_target_pane(h);
}


static void host_man_attach_active_pane(Host *h) {
  const ServiceView *v;
  const ServicePane *p = NULL;

  if (!h)
    return;
  if (h->svc) {
    if (host_special_focused_builtin_kind(h) == HOST_SPECIAL_VIEW_MAN) {
      host_special_sync_ui(h);
    }
    else {
      (void)host_builtin_open_ui(h, HOST_SPECIAL_VIEW_MAN, "man", "open", 0);
    }
    v = service_client_view(h->svc);
    if (v)
      p = service_active_pane(v);
    if (p && p->id && p->id[0]) {
      if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_MAN) {
        host_special_add_pane(h, p->id);
        snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
      }
    }
    h->man.active = 1;
    return;
  }
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v)
    p = service_active_pane(v);
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_MAN) {
    if (p && p->id && p->id[0]) {
      host_special_add_pane(h, p->id);
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    }
  }
  else
    host_special_begin(h, HOST_SPECIAL_VIEW_MAN,
                       p && p->id && p->id[0] ? p->id : NULL);
  h->man.active = 1;
}


static void host_man_close_other_specials(Host *h, const char *source) {
  if (!h)
    return;
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "man", "close");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "man", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "man", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "man", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "man", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "man", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "man", "close");
}


static void host_man_reset_view(Host *h) {
  if (!h)
    return;
  h->man.active = 0;
  h->man.have_view = 0;
  h->man.suppress_close = 0;
  h->man.have_result = 0;
  h->man.scroll_top = 0;
  h->man.section_index = -1;
  h->man.link_index = -1;
  h->man.pick_selection = 0;
  h->man.pick_error[0] = '\0';
  h->man.page[0] = '\0';
  h->man.section[0] = '\0';
  service_man_result_free(&h->man.result);
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_MAN) {
    h->special.active = 0;
    h->special.kind = HOST_SPECIAL_VIEW_NONE;
    host_special_clear_panes(h);
  }
}


int host_man_pick_count(const Host *h) {
  if (!h || !h->man.have_result || h->man.result.ok)
    return 0;
  if (h->man.result.n_ambiguous_sections <= 0)
    return 0;
  return h->man.result.n_ambiguous_sections;
}


int host_man_pick_selected(const Host *h) {
  int count = host_man_pick_count(h);
  int sel;

  if (count <= 0)
    return -1;
  sel = h->man.pick_selection;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  return sel;
}


int host_man_pick_top(const Host *h, int rows) {
  int count = host_man_pick_count(h);
  int sel = host_man_pick_selected(h);
  int top = 0;

  if (count <= 0 || sel < 0)
    return 0;
  if (rows < 1)
    rows = 1;
  if (sel >= rows)
    top = sel - rows + 1;
  if (top + rows > count)
    top = count - rows;
  if (top < 0)
    top = 0;
  return top;
}


void host_man_pick_open(Host *h, const char *source) {
  if (!h || host_man_pick_count(h) <= 0)
    return;
  h->man.pick_selection = 0;
  h->man.pick_error[0] = '\0';
  host_prompt_open(h, "man-section", "", "", "", "");
  snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
           "%s", "section");
  printf("info host_prompt_placeholder active=1 kind=man-section present=1 "
         "len=%zu\n", strlen(h->host_prompt_placeholder));
  printf("info man_section_pick action=open count=%d source=%s\n",
         host_man_pick_count(h), source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_man_pick_move(Host *h, int delta, const char *source) {
  int count;
  int sel;

  if (!h)
    return;
  count = host_man_pick_count(h);
  if (count <= 0)
    return;
  sel = host_man_pick_selected(h);
  if (sel < 0)
    sel = 0;
  sel += delta;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->man.pick_selection = sel;
  h->man.pick_error[0] = '\0';
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "man-section") == 0 &&
      h->host_prompt_text[0])
    host_prompt_set_text(h, "", 0);
  printf("info man_section_pick action=move index=%d count=%d source=%s\n",
         sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


int host_man_pick_activate(Host *h, int index, const char *source) {
  const ServiceManResult *r;
  char page[HOST_MAN_PAGE_CAP + 1];
  char section[HOST_MAN_SECTION_CAP + 1];
  const char *src = source && source[0] ? source : "prompt";
  int count;
  int ok;

  if (!h || !h->svc)
    return 0;
  count = host_man_pick_count(h);
  if (count <= 0 || index < 0 || index >= count)
    return 0;
  r = &h->man.result;
  if (!r->ambiguous_sections || !r->ambiguous_sections[index] ||
      !r->ambiguous_sections[index][0])
    return 0;
  snprintf(section, sizeof(section), "%s", r->ambiguous_sections[index]);
  if (!host_man_valid_section(section))
    return 0;
  snprintf(page, sizeof(page), "%s", h->man.page);
  if (!host_man_valid_page(page))
    return 0;
  h->man.pick_selection = index;
  h->man.pick_error[0] = '\0';
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "man-section") == 0)
    host_prompt_clear(h, "submit");
  ok = host_man_start(h, page, section, src);
  printf("info man_section_pick action=activate index=%d count=%d ok=%d "
         "source=%s\n",
         index, count, ok, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return ok;
}


int host_man_pick_submit(Host *h, const char *source) {
  char typed[HOST_MAN_SECTION_CAP + 1];
  char *s;
  char *end;
  int count;
  int i;
  int idx = -1;

  if (!h)
    return 0;
  count = host_man_pick_count(h);
  if (count <= 0) {
    host_prompt_error_log(h, "no_sections");
    return 0;
  }
  snprintf(typed, sizeof(typed), "%.*s",
           (int)(sizeof(typed) - 1), h->host_prompt_text);
  s = typed;
  while (*s == ' ' || *s == '\t')
    s++;
  end = s + strlen(s);
  while (end > s && (end[-1] == ' ' || end[-1] == '\t' ||
                     end[-1] == '\r' || end[-1] == '\n'))
    *--end = '\0';
  if (!*s) {
    idx = host_man_pick_selected(h);
  }
  else {
    for (i = 0; i < count; i++) {
      const char *sec = h->man.result.ambiguous_sections
                            ? h->man.result.ambiguous_sections[i]
                            : NULL;

      if (sec && strcmp(sec, s) == 0) {
        idx = i;
        break;
      }
    }
  }
  if (idx < 0 || idx >= count) {
    snprintf(h->man.pick_error, sizeof(h->man.pick_error), "%s",
             "invalid_section");
    host_prompt_error_log(h, "invalid_section");
    h->redraw_needed = 1;
    return 0;
  }
  return host_man_pick_activate(h, idx, source ? source : "prompt");
}


static void host_man_apply_result(Host *h, ServiceManResult *res,
                                  const char *source) {
  if (!h || !res)
    return;
  if (!h->man.in_flight || !res->request_id ||
      strcmp(res->request_id, h->man.request_id_str) != 0) {
    printf("info man_stale id=%s pending=%d source=%s\n",
           res->request_id ? res->request_id : "", h->man.in_flight,
           source ? source : "");
    fflush(stdout);
    return;
  }
  h->man.in_flight = 0;
  h->man.request_id = 0;
  h->man.request_id_str[0] = '\0';
  service_man_result_free(&h->man.result);
  h->man.result = *res;
  memset(res, 0, sizeof(*res));
  h->man.have_result = 1;
  h->man.have_view = 1;
  if (h->man.active) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    const ServicePane *p = v ? service_active_pane(v) : NULL;

    if (!(h->special.active &&
          h->special.kind == HOST_SPECIAL_VIEW_MAN))
      host_special_begin(h, HOST_SPECIAL_VIEW_MAN, NULL);
    if (h->special.n_panes == 0 && p && p->id && p->id[0])
      host_special_add_pane(h, p->id);
  }
  if (h->man.result.ok) {
    if (h->man.result.page && h->man.result.page[0])
      snprintf(h->man.page, sizeof(h->man.page), "%s",
               h->man.result.page);
    if (h->man.result.section)
      snprintf(h->man.section, sizeof(h->man.section), "%s",
               h->man.result.section);
  }
  h->man.scroll_top = 0;
  h->man.section_index = h->man.result.n_sections > 0 ? 0 : -1;
  h->man.link_index = h->man.result.n_links > 0 ? 0 : -1;
  if (h->svc && host_man_active(h)) {
    host_builtin_scroll_sync_ui(h, 0, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MAN);
  }
  host_man_log_result(h, &h->man.result, source);
  if (!h->man.result.ok &&
      strcmp(h->man.result.code, "man_ambiguous") == 0 &&
      h->man.result.n_ambiguous_sections > 0 &&
      !h->man.section[0] && host_man_active(h))
    host_man_pick_open(h, source ? source : "result");
  h->redraw_needed = 1;
}


void host_man_poll(Host *h) {
  ServiceManResult res;

  if (!h || !h->svc)
    return;
  while (service_client_take_man(h->svc, &res)) {
    host_man_apply_result(h, &res, "poll");
    service_man_result_free(&res);
  }
}


static int host_man_cancel_inflight(Host *h, const char *source) {
  char rid[64];
  char esc[128];
  char fields[256];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !h->man.in_flight || !h->man.request_id_str[0])
    return 0;
  snprintf(rid, sizeof(rid), "%s", h->man.request_id_str);
  h->man.in_flight = 0;
  h->man.request_id = 0;
  h->man.request_id_str[0] = '\0';
  if (json_escape_string(rid, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"request_id\":\"%s\"", esc);
  {
    int prev_suppress = h->man.suppress_close;

    h->man.suppress_close = 1;
    ok = host_send_window_request(h, "man-cancel", fields);
    h->man.suppress_close = prev_suppress;
  }
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info man_cancel_request id=%s ok=%d response_ok=%d code=%s "
         "source=%s\n",
         rid, ok, response_ok, code ? code : "", source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return response_ok;
}


int host_man_start(Host *h, const char *page, const char *section,
                          const char *source) {
  char err[256];
  char rid[32];
  char keep_panes[HOST_SPECIAL_MAX_PANES][HOST_SPECIAL_PANE_CAP];
  int keep_n = 0;
  int id = 0;
  int i;

  if (!h || !h->svc || !page || !page[0])
    return 0;
  if (host_man_active(h)) {
    keep_n = h->special.n_panes;
    if (keep_n > HOST_SPECIAL_MAX_PANES)
      keep_n = HOST_SPECIAL_MAX_PANES;
    for (i = 0; i < keep_n; i++)
      snprintf(keep_panes[i], sizeof(keep_panes[i]), "%s",
               h->special.panes[i]);
  }
  if (h->man.in_flight)
    (void)host_man_cancel_inflight(h, source ? source : "new-man");
  host_man_close_other_specials(h, source ? source : "man");
  host_man_reset_view(h);
  if (keep_n > 0) {
    host_special_begin(h, HOST_SPECIAL_VIEW_MAN, NULL);
    for (i = 0; i < keep_n; i++)
      host_special_add_pane(h, keep_panes[i]);
    h->man.active = 1;
  }
  else
    host_man_attach_active_pane(h);
  h->man.have_view = 1;
  snprintf(h->man.page, sizeof(h->man.page), "%s", page);
  snprintf(h->man.section, sizeof(h->man.section), "%s",
           section ? section : "");
  if (h->man.timeout_ms < 1)
    h->man.timeout_ms = HOST_MAN_DEFAULT_TIMEOUT_MS;
  if (h->man.timeout_ms > HOST_MAN_MAX_TIMEOUT_MS)
    h->man.timeout_ms = HOST_MAN_MAX_TIMEOUT_MS;
  err[0] = '\0';
  if (service_client_man(h->svc, &id, page,
                         section ? section : "", h->man.timeout_ms, err,
                         sizeof(err)) != 0) {
    snprintf(rid, sizeof(rid), "m%d", id);
    printf("info man_request id=%s op=man ok=0 reason=send_failed "
           "source=%s\n", rid, source ? source : "");
    fflush(stdout);
    h->man.result.valid = 1;
    h->man.result.ok = 0;
    h->man.result.request_id = strdup(rid);
    snprintf(h->man.result.status, sizeof(h->man.result.status), "%s",
             "error");
    snprintf(h->man.result.code, sizeof(h->man.result.code), "%s",
             "send_failed");
    h->man.have_result = 1;
    h->man.in_flight = 0;
    h->man.request_id_str[0] = '\0';
    host_man_log_result(h, &h->man.result, source ? source : "");
    h->redraw_needed = 1;
    return 0;
  }
  snprintf(rid, sizeof(rid), "m%d", id);
  h->man.in_flight = 1;
  h->man.request_id = id;
  snprintf(h->man.request_id_str, sizeof(h->man.request_id_str), "%s", rid);
  printf("info man_request id=%s op=man ok=1 has_section=%d timeout_ms=%d "
         "source=%s\n",
         rid, section && section[0] ? 1 : 0, h->man.timeout_ms,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


int host_man_open_prompt(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (h->man.in_flight)
    (void)host_man_cancel_inflight(h, source ? source : "open");
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_man_close_other_specials(h, source ? source : "man");
  host_man_reset_view(h);
  host_prompt_open(h, "man-query", "", "", "", "");
  printf("info man_open action=prompt timeout_ms=%d source=%s\n",
         h->man.timeout_ms, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static int host_man_restore(Host *h, const char *source) {
  if (!h || !h->svc || !h->man.have_view)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_man_close_other_specials(h, source ? source : "man");
  host_man_attach_active_pane(h);
  h->man.have_view = 1;
  h->pending_prefix[0] = '\0';
  printf("info man_open action=restore timeout_ms=%d source=%s\n",
         h->man.timeout_ms, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


int host_man_show_or_prompt(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (host_man_active(h))
    return host_man_open_prompt(h, source);
  if (h->man.have_view)
    return host_man_restore(h, source);
  return host_man_open_prompt(h, source);
}


void host_man_prompt_set_text(Host *h, const char *text,
                                     const char *event) {
  host_prompt_set_text(h, text ? text : "", strlen(text ? text : ""));
  h->host_prompt_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  host_execute_selection_reset(h);
  host_prompt_log(h, event ? event : "edit");
  h->redraw_needed = 1;
}


void host_man_submit_prompt(Host *h, const char *source) {
  char page[HOST_MAN_PAGE_CAP + 1];
  char section[HOST_MAN_SECTION_CAP + 1];
  char query[2048];
  const char *raw;
  const char *reason = NULL;
  const char *start;
  const char *end;
  size_t n;

  if (!h || !h->svc)
    return;
  if (!h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "man-query") != 0)
    return;
  raw = h->host_prompt_text;
  if (!raw[0] && h->host_prompt_placeholder[0] &&
      strcmp(h->host_prompt_placeholder, "page [section]") != 0)
    raw = h->host_prompt_placeholder;
  if (!host_man_parse_query(raw, page, sizeof(page),
                            section, sizeof(section), &reason)) {
    host_prompt_error_log(h, reason ? reason : "invalid_page");
    return;
  }
  start = raw;
  while (*start == ' ' || *start == '\t')
    start++;
  end = start + strlen(start);
  while (end > start && (end[-1] == ' ' || end[-1] == '\t' ||
                         end[-1] == '\r' || end[-1] == '\n'))
    end--;
  n = (size_t)(end - start);
  if (n >= sizeof(query))
    n = sizeof(query) - 1;
  memcpy(query, start, n);
  query[n] = '\0';
  host_prompt_history_add(h, query);
  host_prompt_clear(h, "submit");
  (void)host_man_start(h, page, section, source ? source : "prompt");
}


int host_man_page_rows(const Host *h) {
  const ServicePane *p = host_man_target_pane((Host *)h);
  int total = 0;

  if (p)
    total = host_pane_content_rows(h, p);
  else
    total = h ? host_local_content_rows(h) : 1;
  if (total < 1)
    total = 1;
  if (total >= 4)
    return total - 3;
  if (total > 1)
    return total - 1;
  return 1;
}


void host_man_scroll_to(Host *h, int top, const char *action,
                               int delta, const char *source) {
  int lines = h->man.have_result && h->man.result.ok
                  ? h->man.result.n_lines : 0;
  int rows = host_man_page_rows(h);
  int max_top = lines > rows ? lines - rows : 0;

  if (top < 0)
    top = 0;
  if (top > max_top)
    top = max_top;
  h->man.scroll_top = top;
  if (h->svc) {
    host_builtin_scroll_sync_ui(h, h->man.scroll_top, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MAN);
  }
  printf("info man_scroll action=%s delta=%d line_index=%d max_line=%d "
         "line_count=%d rows=%d source=%s\n",
         action ? action : "move", delta, h->man.scroll_top, max_top, lines,
         rows, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_man_section_move(Host *h, int delta, const char *source) {
  int count = h->man.have_result && h->man.result.ok
                  ? h->man.result.n_sections : 0;
  int sel;
  int line = -1;

  if (!h || !host_man_active(h))
    return;
  if (count <= 0) {
    h->man.section_index = -1;
    printf("info man_section action=%s index=-1 count=0 line=-1 source=%s\n",
           delta >= 0 ? "next" : "prev", source ? source : "");
    fflush(stdout);
    return;
  }
  sel = h->man.section_index;
  if (sel < 0)
    sel = 0;
  else if (delta > 0)
    sel++;
  else if (delta < 0)
    sel--;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->man.section_index = sel;
  if (h->man.result.sections[sel].line >= 0)
    line = h->man.result.sections[sel].line;
  host_man_scroll_to(h, line, delta >= 0 ? "section-next" : "section-prev",
                     0, source);
  printf("info man_section action=%s index=%d count=%d line=%d source=%s\n",
         delta >= 0 ? "next" : "prev", sel, count, h->man.scroll_top,
         source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MAN);
}


void host_man_section_select(Host *h, int index, const char *source) {
  int count = h->man.have_result && h->man.result.ok
                  ? h->man.result.n_sections : 0;
  int sel;
  int line = -1;

  if (!h || !host_man_active(h))
    return;
  if (count <= 0) {
    h->man.section_index = -1;
    printf("info man_section action=select index=-1 count=0 line=-1 "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return;
  }
  sel = index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->man.section_index = sel;
  if (h->man.result.sections[sel].line >= 0)
    line = h->man.result.sections[sel].line;
  host_man_scroll_to(h, line, "section-select", 0, source);
  printf("info man_section action=select index=%d count=%d line=%d "
         "source=%s\n", sel, count, h->man.scroll_top, source ? source : "");
  fflush(stdout);
}


static void host_man_ensure_line_visible(Host *h, int line) {
  int rows = host_man_page_rows(h);
  int lines = h->man.have_result && h->man.result.ok
                  ? h->man.result.n_lines : 0;
  int max_top = lines > rows ? lines - rows : 0;

  if (line < 0)
    return;
  if (line < h->man.scroll_top)
    h->man.scroll_top = line;
  else if (line >= h->man.scroll_top + rows)
    h->man.scroll_top = line - rows + 1;
  if (h->man.scroll_top < 0)
    h->man.scroll_top = 0;
  if (h->man.scroll_top > max_top)
    h->man.scroll_top = max_top;
}


void host_man_link_move(Host *h, int delta, const char *source) {
  int count = h->man.have_result && h->man.result.ok
                  ? h->man.result.n_links : 0;
  int sel;
  int line = -1;

  if (!h || !host_man_active(h))
    return;
  if (count <= 0) {
    h->man.link_index = -1;
    printf("info man_link action=%s index=-1 count=0 line=-1 source=%s\n",
           delta >= 0 ? "next" : "prev", source ? source : "");
    fflush(stdout);
    return;
  }
  sel = h->man.link_index;
  if (sel < 0)
    sel = delta >= 0 ? 0 : count - 1;
  else if (delta > 0)
    sel = (sel + 1) % count;
  else if (delta < 0)
    sel = (sel - 1 + count) % count;
  if (sel < 0)
    sel = 0;
  h->man.link_index = sel;
  line = h->man.result.links[sel].line;
  host_man_ensure_line_visible(h, line);
  printf("info man_link action=%s index=%d count=%d line=%d source=%s\n",
         delta >= 0 ? "next" : "prev", sel, count, h->man.scroll_top,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


int host_man_open_link(Host *h, int index, int has_index,
                              const char *source) {
  const ServiceManLink *l;
  char page[HOST_MAN_PAGE_CAP + 1];
  char section[HOST_MAN_SECTION_CAP + 1];
  int count;
  int sel;

  if (!h || !h->svc || !host_man_active(h))
    return 0;
  count = h->man.have_result && h->man.result.ok
              ? h->man.result.n_links : 0;
  if (count <= 0) {
    printf("info man_open_link ok=0 reason=no_link link_index=-1 "
           "link_count=0 source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = has_index ? index : h->man.link_index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->man.link_index = sel;
  l = &h->man.result.links[sel];
  page[0] = '\0';
  section[0] = '\0';
  if (!l->href || strncmp(l->href, "man:", 4) != 0) {
    printf("info man_open_link ok=0 reason=unsupported_link link_index=%d "
           "link_count=%d source=%s\n",
           sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (l->page && l->page[0]) {
    snprintf(page, sizeof(page), "%s", l->page);
    if (l->section)
      snprintf(section, sizeof(section), "%s", l->section);
  }
  else {
    const char *p = l->href + 4;
    const char *lp = strchr(p, '(');
    const char *rp = lp ? strchr(lp + 1, ')') : NULL;
    size_t pn;
    size_t sn;

    if (!lp || !rp) {
      printf("info man_open_link ok=0 reason=unsafe_link link_index=%d "
             "link_count=%d source=%s\n",
             sel, count, source ? source : "");
      fflush(stdout);
      return 0;
    }
    pn = (size_t)(lp - p);
    sn = (size_t)(rp - (lp + 1));
    if (pn > HOST_MAN_PAGE_CAP)
      pn = HOST_MAN_PAGE_CAP;
    if (sn > HOST_MAN_SECTION_CAP)
      sn = HOST_MAN_SECTION_CAP;
    memcpy(page, p, pn);
    page[pn] = '\0';
    memcpy(section, lp + 1, sn);
    section[sn] = '\0';
  }
  if (!host_man_valid_page(page) ||
      (section[0] && !host_man_valid_section(section))) {
    printf("info man_open_link ok=0 reason=unsafe_link link_index=%d "
           "link_count=%d source=%s\n",
           sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  printf("info man_open_link ok=1 link_index=%d link_count=%d has_section=%d "
         "line=%d source=%s\n",
         sel, count, section[0] ? 1 : 0, l->line, source ? source : "");
  fflush(stdout);
  return host_man_start(h, page, section, source ? source : "link");
}


int host_man_refresh(Host *h, const char *source) {
  char page[HOST_MAN_PAGE_CAP + 1];
  char section[HOST_MAN_SECTION_CAP + 1];

  if (!h || !h->svc || !host_man_active(h) || !h->man.have_result ||
      !h->man.result.ok)
    return 0;
  page[0] = '\0';
  section[0] = '\0';
  if (h->man.result.page && h->man.result.page[0])
    snprintf(page, sizeof(page), "%s", h->man.result.page);
  else
    snprintf(page, sizeof(page), "%s", h->man.page);
  if (h->man.result.section)
    snprintf(section, sizeof(section), "%s", h->man.result.section);
  else
    snprintf(section, sizeof(section), "%s", h->man.section);
  if (!host_man_valid_page(page))
    return 0;
  printf("info man_refresh action=refresh page_len=%zu has_section=%d "
         "source=%s\n", strlen(page), section[0] ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  return host_man_start(h, page, section, "refresh");
}


void host_man_log_status(Host *h, const char *source) {
  const ServiceManResult *r = &h->man.result;
  const char *status = "idle";
  char statusbuf[32];

  if (h->man.in_flight && !h->man.have_result)
    status = "searching";
  else if (h->man.have_result) {
    if (!r->ok)
      status = "error";
    else if (r->status[0])
      status = r->status;
    else
      status = r->timed_out ? "timed_out"
                            : (r->cancelled ? "cancelled" : "ok");
  }
  snprintf(statusbuf, sizeof(statusbuf), "%s", status);
  printf("info man_status active=%d kind=%s in_flight=%d pending=%d "
         "have_result=%d ok=%d status=%s lines=%d line_count=%d "
         "line_index=%d sections=%d section_index=%d links=%d link_index=%d "
         "truncated=%d timed_out=%d cancelled=%d timeout_ms=%d code=%s "
         "source=%s\n",
         host_man_active(h) ? 1 : 0,
         h->host_prompt_active ? h->host_prompt_kind : "",
         h->man.in_flight,
         h->svc ? service_client_man_pending(h->svc) : 0,
         h->man.have_result, h->man.have_result ? r->ok : 0, statusbuf,
         h->man.have_result && r->ok ? r->n_lines : 0,
         h->man.have_result ? r->line_count : 0, h->man.scroll_top,
         h->man.have_result && r->ok ? r->n_sections : 0,
         h->man.section_index,
         h->man.have_result && r->ok ? r->n_links : 0, h->man.link_index,
         h->man.have_result ? r->truncated : 0,
         h->man.have_result ? r->timed_out : 0,
         h->man.have_result ? r->cancelled : 0,
         r->timeout_ms > 0 ? r->timeout_ms : h->man.timeout_ms, r->code,
         source ? source : "");
  fflush(stdout);
}


void host_man_cancel_ui(Host *h, const char *source) {
  int was_in_flight = h && h->man.in_flight ? 1 : 0;
  char kind[32];
  int ok = 1;

  if (!h)
    return;
  snprintf(kind, sizeof(kind), "%s",
           h->host_prompt_active ? h->host_prompt_kind
                                 : (h->man.active ? "man-view" : ""));
  if (h->svc && h->man.active && !h->builtin_hard_close &&
      !h->host_prompt_active) {
    if (was_in_flight)
      ok = host_man_cancel_inflight(h, source);
    if (was_in_flight) {
      host_man_reset_view(h);
      printf("info man_cancel kind=man-view in_flight=%d ok=%d source=%s\n",
             was_in_flight, ok, source ? source : "");
      fflush(stdout);
      h->redraw_needed = 1;
      return;
    }
    printf("info man_cancel kind=man-view in_flight=%d ok=1 source=%s\n",
           was_in_flight, source ? source : "");
    fflush(stdout);
    h->special.active = 0;
    h->special.kind = HOST_SPECIAL_VIEW_NONE;
    host_special_clear_panes(h);
    h->pending_prefix[0] = '\0';
    h->redraw_needed = 1;
    return;
  }
  if (was_in_flight)
    ok = host_man_cancel_inflight(h, source);
  if (h->host_prompt_active)
    host_prompt_clear(h, "cancel");
  host_man_reset_view(h);
  printf("info man_cancel kind=%s in_flight=%d ok=%d source=%s\n",
         kind, was_in_flight, ok, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


static void host_man_bury_ui(Host *h, const char *source) {
  if (!host_man_active(h))
    return;
  printf("info man_cancel kind=man-view in_flight=%d ok=1 source=%s\n",
         h->man.in_flight, source ? source : "");
  fflush(stdout);
  if (!(h->svc && !h->builtin_hard_close))
    h->man.active = 0;
  h->man.suppress_close = 0;
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


int host_man_page_key(Host *h, const char *seq, const char *source) {
  int dir;
  int page;

  if (!host_man_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir != 0) {
    page = host_man_page_rows(h);
    host_man_scroll_to(h, h->man.scroll_top + (dir > 0 ? page : -page),
                       dir > 0 ? "page-down" : "page-up",
                       dir > 0 ? page : -page, source ? source : "key");
    return 1;
  }
  return 0;
}


int host_man_key(Host *h, const char *seq) {
  if (!h || !host_man_active(h) || h->host_prompt_active)
    return 0;
  if (!seq)
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "n") == 0) {
    host_man_section_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "p") == 0) {
    host_man_section_move(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Tab") == 0 || strcmp(seq, "C-i") == 0) {
    host_man_link_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Shift-Tab") == 0 || strcmp(seq, "Backtab") == 0 ||
      strcmp(seq, "ISO_Left_Tab") == 0) {
    host_man_link_move(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
      strcmp(seq, "o") == 0) {
    (void)host_man_open_link(h, 0, 0, "key");
    return 1;
  }
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0 ||
      strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
      strcmp(seq, "C-v") == 0) {
    host_man_scroll_to(h, h->man.scroll_top + host_man_page_rows(h),
                       "page-down", host_man_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0 || strcmp(seq, "Page_Up") == 0 ||
      strcmp(seq, "PageUp") == 0 || strcmp(seq, "A-v") == 0) {
    host_man_scroll_to(h, h->man.scroll_top - host_man_page_rows(h),
                       "page-up", -host_man_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0) {
    host_man_scroll_to(h, h->man.scroll_top + 1, "line-down", 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0) {
    host_man_scroll_to(h, h->man.scroll_top - 1, "line-up", -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_man_scroll_to(h, 0, "top", 0, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_man_scroll_to(h, 0x7fffffff, "bottom", 0, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_man_refresh(h, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


/* ---------- native bundled samples (Trich-compatible Dir open) ---------- */

static int host_samples_dir_check(const char *raw, char *resolved, size_t cap,
                                  const char **reason) {
  struct stat lst;
  struct stat st;
  char rp[HOST_SAMPLES_DIR_CAP];

  if (reason)
    *reason = "dir_missing";
  if (!raw || !raw[0] || strlen(raw) >= HOST_SAMPLES_DIR_CAP ||
      host_file_path_has_control(raw)) {
    if (reason)
      *reason = "invalid_path";
    return 0;
  }
  if (lstat(raw, &lst) != 0) {
    if (reason)
      *reason = (errno == ENOENT || errno == ENOTDIR) ? "dir_missing"
                                                      : "dir_unreadable";
    return 0;
  }
  if (S_ISLNK(lst.st_mode)) {
    if (reason)
      *reason = "dir_symlink";
    return 0;
  }
  if (!S_ISDIR(lst.st_mode)) {
    if (reason)
      *reason = "dir_not_dir";
    return 0;
  }
  if (!realpath(raw, rp)) {
    if (reason)
      *reason = "dir_unreadable";
    return 0;
  }
  if (stat(rp, &st) != 0 || !S_ISDIR(st.st_mode)) {
    if (reason)
      *reason = "dir_not_dir";
    return 0;
  }
  if (access(rp, R_OK | X_OK) != 0) {
    if (reason)
      *reason = "dir_unreadable";
    return 0;
  }
  if (strlen(rp) >= cap) {
    if (reason)
      *reason = "invalid_path";
    return 0;
  }
  snprintf(resolved, cap, "%s", rp);
  return 1;
}


static int host_samples_default_dir(char *resolved, size_t cap,
                                    const char **reason) {
  char exe[HOST_SAMPLES_DIR_CAP];
  char cur[HOST_SAMPLES_DIR_CAP];
  ssize_t n;
  char *slash;
  int depth;

  if (reason)
    *reason = "default_unavailable";
  n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
  if (n <= 0 || (size_t)n >= sizeof(exe)) {
    if (reason)
      *reason = "default_unavailable";
    return 0;
  }
  exe[n] = '\0';
  slash = strrchr(exe, '/');
  if (slash)
    *slash = '\0';
  else
    snprintf(exe, sizeof(exe), "%s", ".");
  if (!exe[0])
    snprintf(exe, sizeof(exe), "%s", "/");
  snprintf(cur, sizeof(cur), "%s", exe);
  for (depth = 0; depth < 16; depth++) {
    char cand[HOST_SAMPLES_DIR_CAP];
    struct stat st;
    int k;

    {
      char parent[4096];
      struct stat pst;
      const char *base = strrchr(cur, '/');
      int kp;

      base = base ? base + 1 : cur;
      if (strcmp(base, "host-wayland") == 0) {
        snprintf(parent, sizeof(parent), "%s", cur);
        k = (int)strlen(parent);
        while (k > 1 && parent[k - 1] != '/')
          k--;
        if (k > 1)
          parent[k - 1] = '\0';
        else
          snprintf(parent, sizeof(parent), "%s", "/");
        kp = snprintf(cand, sizeof(cand), "%s/samples", parent);
      } else {
        kp = snprintf(cand, sizeof(cand), "%s/package.json", cur);
        if (kp <= 0 || (size_t)kp >= sizeof(cand) ||
            stat(cand, &pst) != 0 || !S_ISREG(pst.st_mode))
          kp = 0;
        if (kp)
          k = snprintf(cand, sizeof(cand), "%s/samples", cur);
      }
      if (kp > 0 && (k > 0) && (size_t)k < sizeof(cand) &&
          lstat(cand, &st) == 0 && S_ISDIR(st.st_mode))
        return host_samples_dir_check(cand, resolved, cap, reason);
    }
    if (strcmp(cur, "/") == 0 || !cur[0])
      break;
    slash = strrchr(cur, '/');
    if (!slash)
      break;
    if (slash == cur)
      snprintf(cur, sizeof(cur), "%s", "/");
    else
      *slash = '\0';
  }
  if (reason)
    *reason = "default_missing";
  return 0;
}


static int host_samples_resolve_dir(Host *h, char *resolved, size_t cap,
                                    const char **reason) {
  const char *raw = NULL;

  if (h->opt.samples_dir && h->opt.samples_dir[0])
    raw = h->opt.samples_dir;
  else {
    const char *env = getenv("TRICH_SAMPLES_DIR");

    if (env && env[0])
      raw = env;
  }
  if (raw)
    return host_samples_dir_check(raw, resolved, cap, reason);
  return host_samples_default_dir(resolved, cap, reason);
}


int host_samples_command(Host *h, const char *source) {
  char resolved[HOST_SAMPLES_DIR_CAP];
  char esc[8192];
  char fields[12000];
  const char *reason = NULL;
  const char *src = source ? source : "";
  const char *code = NULL;
  const ServiceView *v;
  const ServiceViewEntry *ae;
  int ok;
  int response_ok;
  int files = 0;
  int selection = -1;

  if (!h || !h->svc) {
    printf("info samples_open ok=0 active=0 mode=none files=0 selection=-1 "
           "reason=no_service source=%s\n", src);
    printf("info samples_error action=open reason=no_service source=%s\n",
           src);
    fflush(stdout);
    return 0;
  }
  if (!host_samples_resolve_dir(h, resolved, sizeof(resolved), &reason)) {
    printf("info samples_open ok=0 active=0 mode=none files=0 selection=-1 "
           "reason=%s source=%s\n", reason ? reason : "dir_unavailable", src);
    printf("info samples_error action=open reason=%s source=%s\n",
           reason ? reason : "dir_unavailable", src);
    fflush(stdout);
    return 0;
  }
  if (json_escape_string(resolved, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"dir\":\"%s\",\"replace\":true",
           esc);
  /* host_send_window_request redacts samples-open fields from window_request
   * logs; keys are also dropped explicitly below if the request fails early. */
  ok = host_send_window_request(h, "samples-open", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  if (!ok || !response_ok) {
    const char *why = code && code[0] ? code : "event_failed";

    if (strcmp(why, "invalid_request") == 0 || strcmp(why, "send_failed") == 0)
      why = "dir_unreadable";
    printf("info samples_open ok=0 active=0 mode=none files=0 selection=-1 "
           "reason=%s source=%s\n", why, src);
    printf("info samples_error action=open reason=%s source=%s\n", why, src);
    fflush(stdout);
    return 0;
  }
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (host_entry_is_dir(ae)) {
    files = ae->listing_entries;
    selection = ae->listing_cursor;
  }
  printf("info samples_open ok=1 active=1 mode=dir files=%d selection=%d "
         "source=%s\n", files, selection, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static void host_samples_log_status(Host *h, const char *source) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = h && h->svc ? service_active_entry(v) : NULL;
  int active = host_entry_is_dir(e) ? 1 : 0;

  if (!active) {
    printf("info samples_status active=0 mode=none files=0 selection=-1 "
           "source=%s\n", source ? source : "");
  }
  else {
    printf("info samples_status active=1 mode=dir files=%d selection=%d "
           "path=%s source=%s\n",
           e->listing_entries, e->listing_cursor,
           e->listing_path ? e->listing_path : ".", source ? source : "");
  }
  fflush(stdout);
}


int host_samples_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    (void)host_samples_command(h, "script");
    return 0;
  }
  if (strcmp(action, "status") == 0) {
    host_samples_log_status(h, "script");
    return 0;
  }
  return -1;
}


int host_open_recent_prompt(Host *h) {
  char paths[2048];
  size_t used = 0;
  int i;

  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_prompt_open(h, "open-recent", "", "", "", "");
  paths[0] = '\0';
  for (i = 0; i < h->host_recent_file_count && i < HOST_RECENT_CAP; i++) {
    char esc[256];
    int k;

    log_escape_text_limit(h->host_recent_files[i], esc, sizeof(esc), 180);
    k = snprintf(paths + used, sizeof(paths) - used, "%s%s", i ? "|" : "",
                 esc);
    if (k < 0 || (size_t)k >= sizeof(paths) - used)
      break;
    used += (size_t)k;
  }
  printf("info host_prompt_recent kind=open-recent action=list count=%d "
         "paths=\"%s\" event=open\n", h->host_recent_file_count, paths);
  fflush(stdout);
  return 1;
}


/* ---------- host-owned Options overlay + bounded option state ---------- */

static PJson *pj_clone(const PJson *src) {
  PJson *v;
  int i;

  if (!src)
    return NULL;
  v = calloc(1, sizeof(*v));
  if (!v)
    return NULL;
  v->kind = src->kind;
  v->boolean = src->boolean;
  v->num = src->num;
  if (src->kind == PJ_STR) {
    v->str = strdup(src->str ? src->str : "");
    if (!v->str) {
      free(v);
      return NULL;
    }
  }
  else if (src->kind == PJ_ARR || src->kind == PJ_OBJ) {
    if (src->n > 0) {
      v->items = calloc((size_t)src->n, sizeof(*v->items));
      if (!v->items) {
        pj_free(v);
        return NULL;
      }
      if (src->kind == PJ_OBJ) {
        v->keys = calloc((size_t)src->n, sizeof(*v->keys));
        if (!v->keys) {
          pj_free(v);
          return NULL;
        }
      }
      for (i = 0; i < src->n; i++) {
        if (src->kind == PJ_OBJ) {
          v->keys[i] = strdup(src->keys[i] ? src->keys[i] : "");
          if (!v->keys[i]) {
            v->n = i;
            pj_free(v);
            return NULL;
          }
        }
        v->items[i] = pj_clone(src->items[i]);
        if (!v->items[i]) {
          if (v->keys)
            free(v->keys[i]);
          v->n = i;
          pj_free(v);
          return NULL;
        }
        v->n = i + 1;
      }
    }
  }
  return v;
}


static int pj_equal(const PJson *a, const PJson *b) {
  int i;

  if (!a || !b)
    return a == b;
  if (a->kind != b->kind)
    return 0;
  switch (a->kind) {
  case PJ_NULL:
    return 1;
  case PJ_BOOL:
    return a->boolean == b->boolean;
  case PJ_NUM:
    return a->num == b->num;
  case PJ_STR:
    return strcmp(a->str ? a->str : "", b->str ? b->str : "") == 0;
  case PJ_ARR:
  case PJ_OBJ:
    if (a->n != b->n)
      return 0;
    for (i = 0; i < a->n; i++) {
      if (a->kind == PJ_OBJ &&
          strcmp(a->keys[i] ? a->keys[i] : "", b->keys[i] ? b->keys[i] : "") != 0)
        return 0;
      if (!pj_equal(a->items[i], b->items[i]))
        return 0;
    }
    return 1;
  default:
    return 0;
  }
}


static PJson *pj_make_bool(int b) {
  PJson *v = calloc(1, sizeof(*v));

  if (v) {
    v->kind = PJ_BOOL;
    v->boolean = b ? 1 : 0;
  }
  return v;
}


static PJson *pj_make_num(double d) {
  PJson *v = calloc(1, sizeof(*v));

  if (v) {
    v->kind = PJ_NUM;
    v->num = d;
  }
  return v;
}


static PJson *pj_make_str(const char *s) {
  PJson *v = calloc(1, sizeof(*v));

  if (!v)
    return NULL;
  v->kind = PJ_STR;
  v->str = strdup(s ? s : "");
  if (!v->str) {
    free(v);
    return NULL;
  }
  return v;
}


static PJson *pj_make_theme_palette_enum(void) {
  int n = host_theme_family_count();
  PJson *v;
  int i;

  if (n <= 0)
    return NULL;
  v = calloc(1, sizeof(*v));
  if (!v)
    return NULL;
  v->kind = PJ_ARR;
  v->items = calloc((size_t)n, sizeof(*v->items));
  if (!v->items) {
    free(v);
    return NULL;
  }
  for (i = 0; i < n; i++) {
    v->items[i] = pj_make_str(host_theme_family_name_at(i));
    if (!v->items[i]) {
      pj_free(v);
      return NULL;
    }
  }
  v->n = n;
  return v;
}

static PJson *pj_make_str_enum2(const char *a, const char *b) {
  PJson *v = calloc(1, sizeof(*v));

  if (!v)
    return NULL;
  v->kind = PJ_ARR;
  v->items = calloc(2, sizeof(*v->items));
  if (!v->items) {
    free(v);
    return NULL;
  }
  v->items[0] = pj_make_str(a);
  v->items[1] = pj_make_str(b);
  if (!v->items[0] || !v->items[1]) {
    pj_free(v);
    return NULL;
  }
  v->n = 2;
  return v;
}


static PJson *pj_make_str_enum3(const char *a, const char *b, const char *c) {
  PJson *v = calloc(1, sizeof(*v));

  if (!v)
    return NULL;
  v->kind = PJ_ARR;
  v->items = calloc(3, sizeof(*v->items));
  if (!v->items) {
    free(v);
    return NULL;
  }
  v->items[0] = pj_make_str(a);
  v->items[1] = pj_make_str(b);
  v->items[2] = pj_make_str(c);
  if (!v->items[0] || !v->items[1] || !v->items[2]) {
    pj_free(v);
    return NULL;
  }
  v->n = 3;
  return v;
}


static void pj_out_putn(PjOut *o, const char *s, size_t n) {
  size_t avail;

  if (!o || o->truncated || o->cap == 0)
    return;
  if (o->len + n + 1 > o->cap) {
    avail = o->cap > o->len + 1 ? o->cap - o->len - 1 : 0;
    if (avail > n)
      avail = n;
    if (avail > 0) {
      memcpy(o->buf + o->len, s, avail);
      o->len += avail;
    }
    o->truncated = 1;
    o->buf[o->len] = '\0';
    return;
  }
  memcpy(o->buf + o->len, s, n);
  o->len += n;
  o->buf[o->len] = '\0';
}


static void pj_out_puts(PjOut *o, const char *s) {
  if (s)
    pj_out_putn(o, s, strlen(s));
}


static void pj_out_indent(PjOut *o, int n) {
  int i;

  for (i = 0; i < n; i++)
    pj_out_puts(o, " ");
}


static void pj_out_string(PjOut *o, const char *s) {
  char tmp[8];

  pj_out_puts(o, "\"");
  for (; s && *s; s++) {
    unsigned char c = (unsigned char)*s;

    if (c == '"' || c == '\\') {
      char ec[2];

      ec[0] = '\\';
      ec[1] = (char)c;
      pj_out_putn(o, ec, 2);
    }
    else if (c == '\b') {
      pj_out_puts(o, "\\b");
    }
    else if (c == '\f') {
      pj_out_puts(o, "\\f");
    }
    else if (c == '\n') {
      pj_out_puts(o, "\\n");
    }
    else if (c == '\r') {
      pj_out_puts(o, "\\r");
    }
    else if (c == '\t') {
      pj_out_puts(o, "\\t");
    }
    else if (c < 0x20 || c == 0x7f) {
      snprintf(tmp, sizeof(tmp), "\\u%04x", (unsigned int)c);
      pj_out_puts(o, tmp);
    }
    else {
      pj_out_putn(o, (const char *)s, 1);
    }
  }
  pj_out_puts(o, "\"");
}


static void pj_out_num(PjOut *o, double d) {
  char tmp[64];

  if (d == 0.0)
    d = 0.0;
  if (isfinite(d) && floor(d) == d && fabs(d) <= 9007199254740992.0)
    snprintf(tmp, sizeof(tmp), "%.0f", d);
  else
    snprintf(tmp, sizeof(tmp), "%.17g", d);
  pj_out_puts(o, tmp);
}


static void pj_write_compact(PjOut *o, const PJson *v) {
  int i;

  if (!v || o->truncated) {
    pj_out_puts(o, "null");
    return;
  }
  switch (v->kind) {
  case PJ_NULL:
    pj_out_puts(o, "null");
    break;
  case PJ_BOOL:
    pj_out_puts(o, v->boolean ? "true" : "false");
    break;
  case PJ_NUM:
    pj_out_num(o, v->num);
    break;
  case PJ_STR:
    pj_out_string(o, v->str ? v->str : "");
    break;
  case PJ_ARR:
    pj_out_puts(o, "[");
    for (i = 0; i < v->n; i++) {
      if (i)
        pj_out_puts(o, ",");
      pj_write_compact(o, v->items[i]);
    }
    pj_out_puts(o, "]");
    break;
  case PJ_OBJ:
    pj_out_puts(o, "{");
    for (i = 0; i < v->n; i++) {
      if (i)
        pj_out_puts(o, ",");
      pj_out_string(o, v->keys[i] ? v->keys[i] : "");
      pj_out_puts(o, ":");
      pj_write_compact(o, v->items[i]);
    }
    pj_out_puts(o, "}");
    break;
  default:
    pj_out_puts(o, "null");
    break;
  }
}


static void pj_write_pretty(PjOut *o, const PJson *v, int indent) {
  int i;

  if (!v || o->truncated) {
    pj_out_puts(o, "null");
    return;
  }
  if (v->kind == PJ_ARR && v->n > 0) {
    pj_out_puts(o, "[\n");
    for (i = 0; i < v->n; i++) {
      pj_out_indent(o, indent + 2);
      pj_write_pretty(o, v->items[i], indent + 2);
      pj_out_puts(o, i + 1 < v->n ? ",\n" : "\n");
    }
    pj_out_indent(o, indent);
    pj_out_puts(o, "]");
  }
  else if (v->kind == PJ_OBJ && v->n > 0) {
    pj_out_puts(o, "{\n");
    for (i = 0; i < v->n; i++) {
      pj_out_indent(o, indent + 2);
      pj_out_string(o, v->keys[i] ? v->keys[i] : "");
      pj_out_puts(o, ": ");
      pj_write_pretty(o, v->items[i], indent + 2);
      pj_out_puts(o, i + 1 < v->n ? ",\n" : "\n");
    }
    pj_out_indent(o, indent);
    pj_out_puts(o, "}");
  }
  else {
    pj_write_compact(o, v);
  }
}


static int host_option_name_safe(const char *name) {
  const unsigned char *p;
  size_t n;

  if (!name || !name[0])
    return 0;
  n = strlen(name);
  if (n >= HOST_OPTION_NAME_CAP)
    return 0;
  for (p = (const unsigned char *)name; *p; p++)
    if (*p < 0x20 || *p == 0x7f)
      return 0;
  return 1;
}


static int host_option_name_sensitive(const char *name) {
  char lower[HOST_OPTION_NAME_CAP];
  char *seg;
  char *save = NULL;
  char work[HOST_OPTION_NAME_CAP];
  size_t i;

  if (!name)
    return 0;
  for (i = 0; name[i] && i + 1 < sizeof(lower); i++)
    lower[i] = (char)tolower((unsigned char)name[i]);
  lower[i] = '\0';
  snprintf(work, sizeof(work), "%s", lower);
  for (seg = strtok_r(work, "._-/:", &save); seg;
       seg = strtok_r(NULL, "._-/:", &save)) {
    if (strcmp(seg, "key") == 0 || strcmp(seg, "keys") == 0 ||
        strcmp(seg, "secret") == 0 || strcmp(seg, "token") == 0 ||
        strcmp(seg, "password") == 0 || strcmp(seg, "passwd") == 0 ||
        strcmp(seg, "auth") == 0 || strcmp(seg, "authorization") == 0 ||
        strstr(seg, "secret") || strstr(seg, "token") ||
        strstr(seg, "password") || strstr(seg, "passwd") ||
        strstr(seg, "credential") || strstr(seg, "apikey"))
      return 1;
  }
  return 0;
}


static const char *host_option_infer_type(const PJson *v) {
  if (!v)
    return "null";
  switch (v->kind) {
  case PJ_BOOL:
    return "bool";
  case PJ_NUM:
    if (isfinite(v->num) && floor(v->num) == v->num &&
        fabs(v->num) <= 9007199254740992.0)
      return "int";
    return "float";
  case PJ_STR:
    return "str";
  case PJ_ARR:
    return "array";
  case PJ_OBJ:
    return "struct";
  default:
    return "null";
  }
}


static void host_option_display_text(const HostOption *opt, char *out,
                                     size_t cap) {
  PjOut o;
  size_t usecap;
  size_t i;
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!opt)
    return;
  if (opt->sensitive) {
    snprintf(out, cap, "%s", "********");
    return;
  }
  if (!opt->value) {
    snprintf(out, cap, "%s", "undefined");
    return;
  }
  if (opt->value->kind == PJ_STR) {
    const char *s = opt->value->str ? opt->value->str : "";

    for (i = 0; s[i] && used + 5 < cap; i++) {
      unsigned char c = (unsigned char)s[i];

      if (c == '\n') {
        out[used++] = '\\';
        out[used++] = 'n';
      }
      else if (c == '\r') {
        out[used++] = '\\';
        out[used++] = 'r';
      }
      else if (c == '\t') {
        out[used++] = '\\';
        out[used++] = 't';
      }
      else if (c < 0x20 || c == 0x7f) {
        out[used++] = '?';
      }
      else {
        out[used++] = (char)c;
      }
    }
    if (s[i])
      snprintf(out + used, cap - used, "%s", "...");
    else
      out[used] = '\0';
    return;
  }
  if (opt->value->kind == PJ_BOOL) {
    snprintf(out, cap, "%s", opt->value->boolean ? "true" : "false");
    return;
  }
  if (opt->value->kind == PJ_NULL) {
    snprintf(out, cap, "%s", "null");
    return;
  }
  usecap = cap > 5 ? cap - 4 : cap;
  o.buf = out;
  o.cap = usecap;
  o.len = 0;
  o.truncated = 0;
  pj_write_compact(&o, opt->value);
  if (o.truncated && cap > 4)
    snprintf(out + o.len, cap - o.len, "%s", "...");
}


static void host_option_detail_text(const HostOption *opt, char *out,
                                    size_t cap) {
  PjOut o;
  size_t usecap;
  size_t i;
  int lines = 1;
  int line_cut = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!opt)
    return;
  if (opt->sensitive) {
    snprintf(out, cap, "%s", "********");
    return;
  }
  usecap = cap > 8 ? cap - 4 : cap;
  o.buf = out;
  o.cap = usecap;
  o.len = 0;
  o.truncated = 0;
  pj_write_pretty(&o, opt->value, 0);
  for (i = 0; out[i]; i++) {
    if (out[i] == '\n') {
      lines++;
      if (lines > HOST_OPTION_DETAIL_MAX_LINES) {
        out[i] = '\0';
        line_cut = 1;
        break;
      }
    }
  }
  if ((o.truncated || line_cut) && cap > 4) {
    size_t len = strlen(out);

    if (len + 4 < cap)
      snprintf(out + len, cap - len, "%s", "\n...");
  }
}


static int host_option_detail_line_count(const HostOption *opt) {
  char buf[HOST_OPTION_DETAIL_CAP];
  int lines = 1;
  size_t i;

  host_option_detail_text(opt, buf, sizeof(buf));
  for (i = 0; buf[i]; i++)
    if (buf[i] == '\n')
      lines++;
  return lines;
}


static int host_options_cmp(const void *a, const void *b) {
  const HostOption *oa = a;
  const HostOption *ob = b;

  return strcmp(oa->name, ob->name);
}


static int host_option_scope_index(const char *scope) {
  if (!scope)
    return -1;
  if (strcmp(scope, "global") == 0)
    return 0;
  if (strcmp(scope, "profile") == 0)
    return 1;
  if (strcmp(scope, "init") == 0)
    return 2;
  return -1;
}


static const char *host_option_scope_name(int idx) {
  if (idx == 0)
    return "global";
  if (idx == 1)
    return "profile";
  if (idx == 2)
    return "init";
  return "default";
}


static void host_option_free_item(HostOption *o) {
  int i;

  if (!o)
    return;
  pj_free(o->value);
  pj_free(o->initial);
  pj_free(o->default_value);
  pj_free(o->enum_values);
  for (i = 0; i < 3; i++) {
    pj_free(o->layer_value[i]);
    pj_free(o->orig_value[i]);
  }
  memset(o, 0, sizeof(*o));
}


static void host_options_free_items(Host *h) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.count; i++)
    host_option_free_item(&h->options.items[i]);
  h->options.count = 0;
  h->options.selection = 0;
  h->options.scroll = 0;
  h->options.truncated = 0;
}


static void host_options_free_pending(Host *h) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.n_pending; i++) {
    pj_free(h->options.pending[i].initial);
    pj_free(h->options.pending[i].value);
  }
  memset(h->options.pending, 0, sizeof(h->options.pending));
  h->options.n_pending = 0;
}


int host_options_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_OPTIONS;
}


static const ServicePane *host_options_target_pane(Host *h) {
  if (!host_options_active(h))
    return NULL;
  return host_special_target_pane(h);
}


void host_options_cleanup(Host *h) {
  if (!h)
    return;
  host_options_free_items(h);
  host_options_free_pending(h);
  h->options.active = 0;
  h->options.suppress_close = 0;
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_OPTIONS) {
    h->special.active = 0;
    h->special.kind = HOST_SPECIAL_VIEW_NONE;
    host_special_clear_panes(h);
  }
}


static int host_options_find(const Host *h, const char *name) {
  int i;

  if (!h || !name)
    return -1;
  for (i = 0; i < h->options.count; i++)
    if (strcmp(h->options.items[i].name, name) == 0)
      return i;
  return -1;
}


static int host_options_pending_find(const Host *h, const char *name) {
  int i;

  if (!h || !name)
    return -1;
  for (i = 0; i < h->options.n_pending; i++)
    if (strcmp(h->options.pending[i].name, name) == 0)
      return i;
  return -1;
}


static void host_options_pending_remove(Host *h, int idx) {
  int i;

  if (!h || idx < 0 || idx >= h->options.n_pending)
    return;
  pj_free(h->options.pending[idx].initial);
  pj_free(h->options.pending[idx].value);
  for (i = idx; i + 1 < h->options.n_pending; i++)
    h->options.pending[i] = h->options.pending[i + 1];
  h->options.n_pending--;
  memset(&h->options.pending[h->options.n_pending], 0,
         sizeof(h->options.pending[h->options.n_pending]));
}


static void host_option_set_layer(HostOption *o, int idx, int present,
                                  const PJson *value) {
  if (!o || idx < 0 || idx > 2)
    return;
  pj_free(o->layer_value[idx]);
  o->layer_value[idx] = NULL;
  o->layer_present[idx] = present ? 1 : 0;
  if (present && value)
    o->layer_value[idx] = pj_clone(value);
}


static void host_option_clear_layer(HostOption *o, int idx) {
  host_option_set_layer(o, idx, 0, NULL);
}


static void host_options_record_pending(Host *h, HostOption *o, int scope) {
  int present;
  int orig_present;
  const PJson *cur;
  const PJson *orig;
  int differs;
  int existing;
  HostOptionPending *p;
  PJson *new_initial = NULL;
  PJson *new_value = NULL;

  if (!h || !o || scope < 0 || scope > 1)
    return;
  present = o->layer_present[scope];
  orig_present = o->orig_present[scope];
  cur = present ? o->layer_value[scope] : NULL;
  orig = orig_present ? o->orig_value[scope] : NULL;
  differs = 0;
  if (present != orig_present)
    differs = 1;
  else if (present && !pj_equal(cur, orig))
    differs = 1;
  existing = host_options_pending_find(h, o->name);
  if (differs == 0) {
    if (existing >= 0)
      host_options_pending_remove(h, existing);
    return;
  }
  if (orig_present && orig)
    new_initial = pj_clone(orig);
  if (present && cur)
    new_value = pj_clone(cur);
  if ((orig_present && !new_initial) || (present && !new_value)) {
    pj_free(new_initial);
    pj_free(new_value);
    return;
  }
  if (existing < 0) {
    if (h->options.n_pending >= HOST_OPTIONS_MAX) {
      pj_free(new_initial);
      pj_free(new_value);
      return;
    }
    existing = h->options.n_pending++;
    memset(&h->options.pending[existing], 0,
           sizeof(h->options.pending[existing]));
    snprintf(h->options.pending[existing].name,
             sizeof(h->options.pending[existing].name), "%s", o->name);
  }
  p = &h->options.pending[existing];
  snprintf(p->scope, sizeof(p->scope), "%s", host_option_scope_name(scope));
  p->deleted = present ? 0 : 1;
  p->has_initial = orig_present;
  pj_free(p->initial);
  pj_free(p->value);
  p->initial = new_initial;
  p->value = new_value;
}


static int host_option_recompute_effective(Host *h, HostOption *o) {
  int idx;
  int changed = 0;
  const char *src = "default";
  PJson *nv = NULL;

  if (!h || !o)
    return 0;
  for (idx = 2; idx >= 0; idx--) {
    if (o->layer_present[idx] && o->layer_value[idx]) {
      src = host_option_scope_name(idx);
      nv = pj_clone(o->layer_value[idx]);
      break;
    }
  }
  if (!nv) {
    if (o->has_default && o->default_value)
      nv = pj_clone(o->default_value);
    else if (strcmp(o->name, "core.theme.mode") == 0)
      nv = pj_make_str(host_theme_mode_name(h));
    else if (strcmp(o->name, "core.theme.palette") == 0)
      nv = pj_make_str(host_theme_family_name(h));
    else if (strcmp(o->name, "core.fontSize") == 0)
      nv = pj_make_num((double)h->opt.size_px);
  }
  if (strcmp(o->source, src) != 0)
    changed = 1;
  if (o->value && nv && !pj_equal(o->value, nv))
    changed = 1;
  if (!o->value && nv)
    changed = 1;
  if (!o->value && !nv)
    changed = 0;
  if (changed) {
    pj_free(o->value);
    o->value = nv;
    snprintf(o->source, sizeof(o->source), "%s", src);
  }
  else {
    pj_free(nv);
  }
  return changed;
}


static void host_option_apply_fallback_meta(HostOption *o, int present) {
  if (!o)
    return;
  snprintf(o->source, sizeof(o->source), "%s",
           present ? "profile" : "default");
  if (present) {
    o->layer_present[1] = 1;
    pj_free(o->layer_value[1]);
    o->layer_value[1] = o->sensitive ? NULL : pj_clone(o->initial);
    o->orig_present[1] = 1;
    pj_free(o->orig_value[1]);
    o->orig_value[1] = o->sensitive ? NULL : pj_clone(o->initial);
  }
}


static void host_option_apply_meta(HostOption *o, const PJson *meta,
                                   int fallback_present) {
  PJson *v;
  int i;

  if (!o || !meta || meta->kind != PJ_OBJ)
    return;
  v = pj_get(meta, "type");
  if (v && v->kind == PJ_STR && v->str &&
      (strcmp(v->str, "bool") == 0 || strcmp(v->str, "int") == 0 ||
       strcmp(v->str, "float") == 0 || strcmp(v->str, "str") == 0 ||
       strcmp(v->str, "array") == 0 || strcmp(v->str, "struct") == 0 ||
       strcmp(v->str, "null") == 0))
    snprintf(o->type, sizeof(o->type), "%s", v->str);
  else if (!o->type[0])
    snprintf(o->type, sizeof(o->type), "%s",
             host_option_infer_type(o->value));
  v = pj_get(meta, "source");
  if (v && v->kind == PJ_STR && v->str &&
      host_option_scope_index(v->str) >= 0)
    snprintf(o->source, sizeof(o->source), "%s", v->str);
  else if (v && v->kind == PJ_STR && v->str &&
           strcmp(v->str, "default") == 0)
    snprintf(o->source, sizeof(o->source), "%s", "default");
  else
    snprintf(o->source, sizeof(o->source), "%s",
             fallback_present ? "profile" : "default");
  v = pj_get(meta, "shadowed");
  if (v && v->kind == PJ_BOOL)
    o->shadowed = v->boolean ? 1 : 0;
  v = pj_get(meta, "sensitive");
  if (v && v->kind == PJ_BOOL)
    o->sensitive = v->boolean ? 1 : 0;
  v = pj_get(meta, "dynamic");
  if (v && v->kind == PJ_BOOL)
    o->dynamic = v->boolean ? 1 : 0;
  v = pj_get(meta, "default");
  if (v && !o->sensitive) {
    pj_free(o->default_value);
    o->default_value = pj_clone(v);
    o->has_default = o->default_value ? 1 : 0;
  }
  v = pj_get(meta, "enum");
  if (v && v->kind == PJ_ARR) {
    pj_free(o->enum_values);
    o->enum_values = pj_clone(v);
  }
  v = pj_get(meta, "items");
  if (v && v->kind == PJ_ARR) {
    pj_free(o->enum_values);
    o->enum_values = pj_clone(v);
  }
  v = pj_get(meta, "min");
  if (v && v->kind == PJ_NUM && isfinite(v->num)) {
    o->has_min = 1;
    o->min_num = v->num;
  }
  v = pj_get(meta, "max");
  if (v && v->kind == PJ_NUM && isfinite(v->num)) {
    o->has_max = 1;
    o->max_num = v->num;
  }
  v = pj_get(meta, "value_type");
  if (v && v->kind == PJ_STR && v->str && strcmp(v->str, "str") == 0)
    o->struct_str_values = 1;
  v = pj_get(meta, "layers");
  if (v && v->kind == PJ_OBJ) {
    for (i = 0; i < 3; i++) {
      const char *name = host_option_scope_name(i);
      PJson *lv = pj_get(v, name);

      pj_free(o->layer_value[i]);
      o->layer_value[i] = NULL;
      o->layer_present[i] = 0;
      pj_free(o->orig_value[i]);
      o->orig_value[i] = NULL;
      o->orig_present[i] = 0;
      if (!lv)
        continue;
      o->layer_present[i] = 1;
      o->orig_present[i] = 1;
      if (!o->sensitive) {
        o->layer_value[i] = pj_clone(lv);
        o->orig_value[i] = pj_clone(lv);
      }
    }
  }
}


static void host_options_apply_meta_all(Host *h, const PJson *root) {
  const PJson *meta = pj_get(root, "option_meta");
  const PJson *opts = pj_get(root, "options");
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.count; i++) {
    HostOption *o = &h->options.items[i];
    const PJson *m = meta && meta->kind == PJ_OBJ
                     ? pj_get(meta, o->name) : NULL;
    int present = opts && opts->kind == PJ_OBJ &&
                  pj_get(opts, o->name) != NULL;

    if (m && m->kind == PJ_OBJ)
      host_option_apply_meta(o, m, present);
    else
      host_option_apply_fallback_meta(o, present);
  }
}


int host_option_value_valid(const HostOption *o, const PJson *v) {
  int i;

  if (!o || !v)
    return 0;
  if (strcmp(o->type, "bool") == 0)
    return v->kind == PJ_BOOL;
  if (strcmp(o->type, "int") == 0) {
    if (v->kind != PJ_NUM || !isfinite(v->num) ||
        floor(v->num) != v->num)
      return 0;
    if (o->has_min && v->num < o->min_num)
      return 0;
    if (o->has_max && v->num > o->max_num)
      return 0;
    return 1;
  }
  if (strcmp(o->type, "float") == 0)
    return v->kind == PJ_NUM && isfinite(v->num);
  if (strcmp(o->type, "str") == 0) {
    if (v->kind != PJ_STR)
      return 0;
    if (o->enum_values && o->enum_values->kind == PJ_ARR) {
      for (i = 0; i < o->enum_values->n; i++) {
        PJson *ev = o->enum_values->items[i];

        if (ev && ev->kind == PJ_STR && v->str &&
            strcmp(ev->str, v->str) == 0)
          return 1;
      }
      return 0;
    }
    return 1;
  }
  if (strcmp(o->type, "array") == 0) {
    if (v->kind != PJ_ARR)
      return 0;
    if (o->enum_values && o->enum_values->kind == PJ_ARR) {
      for (i = 0; i < v->n; i++) {
        PJson *item = v->items[i];
        int j;
        int found = 0;

        if (!item || item->kind != PJ_STR || !item->str)
          return 0;
        for (j = 0; j < o->enum_values->n; j++) {
          PJson *ev = o->enum_values->items[j];

          if (ev && ev->kind == PJ_STR && ev->str &&
              strcmp(ev->str, item->str) == 0) {
            found = 1;
            break;
          }
        }
        if (!found)
          return 0;
      }
    }
    return 1;
  }
  if (strcmp(o->type, "struct") == 0) {
    if (v->kind != PJ_OBJ)
      return 0;
    if (o->struct_str_values)
      for (i = 0; i < v->n; i++)
        if (!v->items[i] || v->items[i]->kind != PJ_STR)
          return 0;
    return 1;
  }
  if (strcmp(o->type, "null") == 0)
    return v->kind == PJ_NULL;
  return 1;
}


static int host_options_meta_type_valid(const char *type) {
  if (!type)
    return 0;
  return strcmp(type, "bool") == 0 || strcmp(type, "int") == 0 ||
         strcmp(type, "float") == 0 || strcmp(type, "str") == 0 ||
         strcmp(type, "array") == 0 || strcmp(type, "struct") == 0 ||
         strcmp(type, "null") == 0;
}


static const char *host_options_meta_type(const PJson *meta) {
  PJson *v = meta && meta->kind == PJ_OBJ ? pj_get(meta, "type") : NULL;

  if (v && v->kind == PJ_STR && v->str &&
      host_options_meta_type_valid(v->str))
    return v->str;
  return "null";
}


static PJson *host_options_make_kind(PjKind kind) {
  PJson *v = calloc(1, sizeof(*v));

  if (v)
    v->kind = kind;
  return v;
}


static int host_options_sort_key_numeric(const char *key) {
  static const char *keys[] = { "cpu_pct", "rss_bytes", "mem_pct",
                                "threads", "pid", "ppid" };
  size_t i;

  if (!key)
    return 0;
  for (i = 0; i < sizeof(keys) / sizeof(keys[0]); i++)
    if (strcmp(key, keys[i]) == 0)
      return 1;
  return 0;
}


static PJson *host_options_meta_fallback(const char *name, const char *type,
                                         const PJson *opts) {
  PJson *v;

  if (name && strcmp(name, "top.sort.direction") == 0) {
    const char *field = "cpu_pct";
    PJson *fv = opts && opts->kind == PJ_OBJ
                ? pj_get(opts, "top.sort.field") : NULL;

    if (fv && fv->kind == PJ_STR && fv->str && fv->str[0])
      field = fv->str;
    return pj_make_str(host_options_sort_key_numeric(field) ? "desc" : "asc");
  }
  if (!type || strcmp(type, "bool") == 0)
    return pj_make_bool(0);
  if (strcmp(type, "int") == 0 || strcmp(type, "float") == 0)
    return pj_make_num(0);
  if (strcmp(type, "str") == 0)
    return pj_make_str("");
  if (strcmp(type, "array") == 0)
    return host_options_make_kind(PJ_ARR);
  if (strcmp(type, "struct") == 0)
    return host_options_make_kind(PJ_OBJ);
  if (strcmp(type, "null") == 0)
    return host_options_make_kind(PJ_NULL);
  v = pj_make_str("");
  return v;
}


/* Materialize rows for schema-known options that only appear in option_meta
 * (dynamic or default-less known options absent from the effective options
 * map). Configured and static-default options already have rows. */
static void host_options_add_meta_rows(Host *h, const PJson *root,
                                       const PJson *opts) {
  const PJson *meta = pj_get(root, "option_meta");
  int i;

  if (!h || !meta || meta->kind != PJ_OBJ)
    return;
  for (i = 0; i < meta->n; i++) {
    const char *name = meta->keys[i];
    const PJson *m = meta->items[i];
    const char *type;
    const PJson *def;
    PJson *value;
    HostOption *o;
    int idx;
    int sensitive;

    if (!name || !host_option_name_safe(name) || !m || m->kind != PJ_OBJ)
      continue;
    if (host_options_find(h, name) >= 0)
      continue;
    /* Host-derived built-ins keep their own effective-value injection. */
    if (strcmp(name, "core.fontSize") == 0 ||
        strcmp(name, "core.theme.mode") == 0 ||
        strcmp(name, "core.theme.palette") == 0)
      continue;
    if (h->options.count >= HOST_OPTIONS_MAX - 3) {
      h->options.truncated = 1;
      continue;
    }
    type = host_options_meta_type(m);
    def = pj_get(m, "default");
    if (def)
      value = pj_clone(def);
    else
      value = host_options_meta_fallback(name, type, opts);
    if (!value)
      continue;
    sensitive = host_option_name_sensitive(name);
    idx = h->options.count++;
    o = &h->options.items[idx];
    memset(o, 0, sizeof(*o));
    snprintf(o->name, sizeof(o->name), "%s", name);
    snprintf(o->type, sizeof(o->type), "%s", type);
    snprintf(o->source, sizeof(o->source), "%s", "default");
    o->sensitive = sensitive;
    o->expanded = 0;
    o->value = value;
    o->initial = pj_clone(value);
    o->default_value = pj_clone(value);
    o->has_default = o->default_value ? 1 : 0;
    if (!o->initial || !o->default_value) {
      host_option_free_item(o);
      h->options.count--;
    }
  }
}


static int host_option_add_builtin(Host *h, const char *name, const char *type,
                                   PJson *value) {
  int idx;
  HostOption *o;

  if (!h || !name || h->options.count >= HOST_OPTIONS_MAX)
    return -1;
  idx = h->options.count++;
  o = &h->options.items[idx];
  memset(o, 0, sizeof(*o));
  snprintf(o->name, sizeof(o->name), "%s", name);
  snprintf(o->type, sizeof(o->type), "%s", type);
  snprintf(o->source, sizeof(o->source), "%s", "default");
  o->sensitive = 0;
  o->expanded = 0;
  o->value = value;
  o->initial = pj_clone(value);
  o->default_value = pj_clone(value);
  o->has_default = o->default_value ? 1 : 0;
  return idx;
}


static int host_options_ensure_code_default(Host *h, const char *name) {
  static const struct {
    const char *name;
    const char *def;
  } items[] = {
    {"code.agent", "planner"},
    {"code.model.agent", "deepseek-v4.1-flash:1214"},
    {"code.provider.agent", "ollama"},
    {"code.thinking", "mid"},
    {"code.variant.agent", ""},
  };
  const char *def = NULL;
  PJson *v;
  int idx;
  size_t i;

  if (!h || !name)
    return -1;
  idx = host_options_find(h, name);
  if (idx >= 0)
    goto enum_fix;
  for (i = 0; i < sizeof(items) / sizeof(items[0]); i++) {
    if (strcmp(items[i].name, name) == 0) {
      def = items[i].def;
      break;
    }
  }
  if (!def || h->options.count >= HOST_OPTIONS_MAX)
    return -1;
  v = pj_make_str(def);
  if (!v)
    return -1;
  idx = host_option_add_builtin(h, name, "str", v);
  if (idx < 0) {
    pj_free(v);
    return -1;
  }
  qsort(h->options.items, (size_t)h->options.count,
        sizeof(h->options.items[0]), host_options_cmp);
  idx = host_options_find(h, name);
enum_fix:
  if (strcmp(name, "code.thinking") == 0 && idx >= 0 &&
      !h->options.items[idx].enum_values)
    h->options.items[idx].enum_values =
        pj_make_str_enum3("mid", "full", "zen");
  return idx;
}


void host_options_sync_effective_values(Host *h) {
  PJson *v;
  int idx;
  HostOption *o;
  int pending_idx;

  if (!h)
    return;
  v = pj_make_num((double)h->opt.size_px);
  if (v) {
    idx = host_options_find(h, "core.fontSize");
    if (idx < 0) {
      if (h->options.count < HOST_OPTIONS_MAX) {
        idx = host_option_add_builtin(h, "core.fontSize", "int", pj_clone(v));
        qsort(h->options.items, (size_t)h->options.count,
              sizeof(h->options.items[0]), host_options_cmp);
      }
    }
    if (idx >= 0) {
      o = &h->options.items[host_options_find(h, "core.fontSize")];
      pj_free(o->value);
      o->value = pj_clone(v);
      pending_idx = host_options_pending_find(h, "core.fontSize");
      if (pending_idx < 0) {
        pj_free(o->initial);
        o->initial = pj_clone(v);
      }
    }
    pj_free(v);
  }
  v = pj_make_str(host_theme_mode_name(h));
  if (v) {
    idx = host_options_find(h, "core.theme.mode");
    if (idx < 0) {
      if (h->options.count < HOST_OPTIONS_MAX) {
        idx = host_option_add_builtin(h, "core.theme.mode", "str",
                                      pj_clone(v));
        qsort(h->options.items, (size_t)h->options.count,
              sizeof(h->options.items[0]), host_options_cmp);
      }
    }
    if (idx >= 0) {
      o = &h->options.items[host_options_find(h, "core.theme.mode")];
      if (!o->enum_values)
        o->enum_values = pj_make_str_enum2("dark", "light");
      pj_free(o->value);
      o->value = pj_clone(v);
      pending_idx = host_options_pending_find(h, "core.theme.mode");
      if (pending_idx < 0) {
        pj_free(o->initial);
        o->initial = pj_clone(v);
      }
    }
    pj_free(v);
  }
  v = pj_make_str(host_theme_family_name(h));
  if (v) {
    idx = host_options_find(h, "core.theme.palette");
    if (idx < 0) {
      if (h->options.count < HOST_OPTIONS_MAX) {
        idx = host_option_add_builtin(h, "core.theme.palette", "str",
                                      pj_clone(v));
        qsort(h->options.items, (size_t)h->options.count,
              sizeof(h->options.items[0]), host_options_cmp);
      }
    }
    if (idx >= 0) {
      o = &h->options.items[host_options_find(h, "core.theme.palette")];
      if (!o->enum_values)
        o->enum_values = pj_make_theme_palette_enum();
      pj_free(o->value);
      o->value = pj_clone(v);
      pending_idx = host_options_pending_find(h, "core.theme.palette");
      if (pending_idx < 0) {
        pj_free(o->initial);
        o->initial = pj_clone(v);
      }
    }
    pj_free(v);
  }
  if (host_options_find(h, "core.search.files.recurse") < 0 &&
      h->options.count < HOST_OPTIONS_MAX - 3) {
    PJson *def = pj_make_bool(0);

    if (def) {
      (void)host_option_add_builtin(h, "core.search.files.recurse", "bool",
                                    def);
      qsort(h->options.items, (size_t)h->options.count,
            sizeof(h->options.items[0]), host_options_cmp);
    }
  }
  if (h->options.selection >= h->options.count)
    h->options.selection = h->options.count > 0 ? h->options.count - 1 : 0;
}


static void host_options_apply_theme_effective(Host *h, HostOption *o);

static void host_options_reapply_pending(Host *h) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.n_pending; i++) {
    HostOptionPending *p = &h->options.pending[i];
    int idx = host_options_find(h, p->name);

    if (idx < 0)
      continue;
    HostOption *o = &h->options.items[idx];
    int scope = host_option_scope_index(p->scope);

    if (scope < 0)
      continue;
    if (scope == 2)
      continue;
    if (p->deleted)
      host_option_clear_layer(o, scope);
    else
      host_option_set_layer(o, scope, 1, p->value);
    if (host_option_recompute_effective(h, o) &&
        (strcmp(o->name, "core.theme.mode") == 0 ||
         strcmp(o->name, "core.theme.palette") == 0))
      host_options_apply_theme_effective(h, o);
  }
  host_processes_options_sync(h);
}


void host_options_load_from_root(Host *h, const PJson *root) {
  const PJson *opts;
  int i;

  if (!h)
    return;
  if (h->options.target_scope[0] == '\0')
    snprintf(h->options.target_scope, sizeof(h->options.target_scope), "%s",
             "profile");
  host_options_free_items(h);
  opts = pj_get(root, "options");
  if (opts && opts->kind == PJ_OBJ) {
    for (i = 0; i < opts->n; i++) {
      const char *name = opts->keys[i];
      const PJson *val = opts->items[i];
      HostOption *o;
      int idx;

      if (!host_option_name_safe(name))
        continue;
      if (strcmp(name, "core.fontSize") == 0 ||
          strcmp(name, "core.theme.mode") == 0 ||
          strcmp(name, "core.theme.palette") == 0)
        continue;
      if (h->options.count >= HOST_OPTIONS_MAX - 3) {
        h->options.truncated = 1;
        continue;
      }
      idx = h->options.count++;
      o = &h->options.items[idx];
      memset(o, 0, sizeof(*o));
      snprintf(o->name, sizeof(o->name), "%s", name);
      snprintf(o->type, sizeof(o->type), "%s",
               host_option_infer_type(val));
      snprintf(o->source, sizeof(o->source), "%s", "profile");
      o->sensitive = host_option_name_sensitive(name);
      o->expanded = 0;
      o->value = pj_clone(val);
      o->initial = pj_clone(val);
      if (!o->value || !o->initial) {
        host_option_free_item(o);
        h->options.count--;
      }
    }
  }
  host_options_add_meta_rows(h, root, opts);
  if (host_options_find(h, "core.search.files.recurse") < 0 &&
      h->options.count < HOST_OPTIONS_MAX - 3) {
    PJson *def = pj_make_bool(0);

    if (def)
      (void)host_option_add_builtin(h, "core.search.files.recurse", "bool",
                                    def);
  }
  host_options_sync_effective_values(h);
  host_options_apply_meta_all(h, root);
  qsort(h->options.items, (size_t)h->options.count,
        sizeof(h->options.items[0]), host_options_cmp);
  host_options_reapply_pending(h);
  host_processes_options_sync(h);
  host_code_defaults_load_options(h);
  if (h->options.selection >= h->options.count)
    h->options.selection = h->options.count > 0 ? h->options.count - 1 : 0;
  if (h->options.selection < 0)
    h->options.selection = 0;
}


int host_options_bridge_json(Host *h, char *out, size_t cap) {
  PjOut o;
  int i;
  int first = 1;
  int order[HOST_OPTIONS_MAX];
  int n = 0;
  int j;

  if (!h || !out || cap == 0)
    return 0;
  out[0] = '\0';
  if (h->options.n_pending <= 0)
    return 0;
  for (i = 0; i < h->options.n_pending && i < HOST_OPTIONS_MAX; i++)
    order[n++] = i;
  for (i = 1; i < n; i++) {
    int key = order[i];

    j = i - 1;
    while (j >= 0 && strcmp(h->options.pending[order[j]].name,
                            h->options.pending[key].name) > 0) {
      order[j + 1] = order[j];
      j--;
    }
    order[j + 1] = key;
  }
  o.buf = out;
  o.cap = cap;
  o.len = 0;
  o.truncated = 0;
  pj_out_puts(&o, "{");
  for (i = 0; i < n; i++) {
    const HostOptionPending *p = &h->options.pending[order[i]];

    if (!first)
      pj_out_puts(&o, ",");
    first = 0;
    pj_out_string(&o, p->name);
    pj_out_puts(&o, ":{\"scope\":");
    pj_out_string(&o, p->scope);
    if (p->deleted)
      pj_out_puts(&o, ",\"delete\":true}");
    else {
      pj_out_puts(&o, ",\"value\":");
      pj_write_compact(&o, p->value);
      pj_out_puts(&o, "}");
    }
  }
  pj_out_puts(&o, "}");
  if (o.truncated) {
    out[0] = '\0';
    return -1;
  }
  return 1;
}


static void host_options_log_items(Host *h, const char *source) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.count; i++) {
    const HostOption *o = &h->options.items[i];
    char nbuf[256];

    log_escape_text(o->name, nbuf, sizeof(nbuf));
    printf("info options_item index=%d name=\"%s\" type=%s expanded=%d "
           "sensitive=%d selected_scope=%s shadowed=%d target=%s source=%s\n",
           i, nbuf, o->type, o->expanded, o->sensitive,
           o->source[0] ? o->source : "default", o->shadowed,
           h->options.target_scope[0] ? h->options.target_scope : "profile",
           source ? source : "");
  }
  fflush(stdout);
}


static void host_options_log_list(Host *h, const char *source) {
  if (!h)
    return;
  if (host_options_active(h))
    (void)host_special_target_pane(h);
  printf("info options_list active=%d count=%d selection=%d scroll=%d "
         "pending=%d truncated=%d target=%s pane=%s source=%s\n",
         h->options.active, h->options.count, h->options.selection,
         h->options.scroll, h->options.n_pending, h->options.truncated,
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         host_options_active(h) ? h->special.pane : "",
         source ? source : "");
  host_options_log_items(h, source);
}


static void host_options_log_status(Host *h, const char *source) {
  const HostOption *sel = NULL;
  char nbuf[256] = "";
  int expanded_count = 0;
  int sensitive_count = 0;
  int i;

  if (!h)
    return;
  if (h->options.selection >= 0 &&
      h->options.selection < h->options.count)
    sel = &h->options.items[h->options.selection];
  if (sel)
    log_escape_text(sel->name, nbuf, sizeof(nbuf));
  for (i = 0; i < h->options.count; i++) {
    if (h->options.items[i].expanded)
      expanded_count++;
    if (h->options.items[i].sensitive)
      sensitive_count++;
  }
  if (host_options_active(h))
    (void)host_special_target_pane(h);
  printf("info options_status active=%d count=%d selection=%d "
         "selected_name=\"%s\" selected_type=%s selected_scope=%s "
         "selected_shadowed=%d target=%s expanded=%d expanded_count=%d "
         "sensitive_count=%d scroll=%d pending=%d truncated=%d pane=%s "
         "source=%s\n",
         h->options.active, h->options.count, h->options.selection, nbuf,
         sel ? sel->type : "-",
         sel ? (sel->source[0] ? sel->source : "default") : "-",
         sel ? sel->shadowed : 0,
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         sel ? sel->expanded : 0, expanded_count, sensitive_count,
         h->options.scroll, h->options.n_pending, h->options.truncated,
         host_options_active(h) ? h->special.pane : "",
         source ? source : "");
  fflush(stdout);
}


int host_options_set_scope(Host *h, const char *scope, const char *source) {
  char previous[HOST_OPTION_SCOPE_CAP];

  if (!h)
    return 0;
  if (!scope || (strcmp(scope, "profile") != 0 &&
                 strcmp(scope, "global") != 0)) {
    printf("info options_scope ok=0 reason=invalid_scope source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  snprintf(previous, sizeof(previous), "%s",
           h->options.target_scope[0] ? h->options.target_scope : "profile");
  snprintf(h->options.target_scope, sizeof(h->options.target_scope), "%s",
           scope);
  printf("info options_scope ok=1 scope=%s previous=%s active=%d "
         "source=%s\n", scope, previous, h->options.active,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


int host_options_open(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  const char *pane_id = "";

  if (!h)
    return 0;
  if (h->options.target_scope[0] == '\0')
    snprintf(h->options.target_scope, sizeof(h->options.target_scope), "%s",
             "profile");
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_man_active(h))
    host_man_cancel_ui(h, source ? source : "options");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "options", "activate");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "options", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "options", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "options", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "options", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "options", "close");
  {
    int was = h->svc
                  ? host_special_builtin_live(h, HOST_SPECIAL_VIEW_OPTIONS)
                  : host_options_active(h);

  if (h->svc) {
    v = service_client_view(h->svc);
    p = service_active_pane(v);
    if (p && p->id)
      pane_id = p->id;
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_OPTIONS, source, "open",
                              0)) {
      printf("info options_open ok=0 active=0 reason=service_error "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
    if (p && p->id)
      pane_id = p->id;
  }
  host_options_sync_effective_values(h);
  if (!h->svc) {
    if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_OPTIONS) {
      if (pane_id[0])
        host_special_add_pane(h, pane_id);
    }
    else
      host_special_begin(h, HOST_SPECIAL_VIEW_OPTIONS,
                         pane_id[0] ? pane_id : NULL);
    if (pane_id[0])
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", pane_id);
  }
  h->options.active = 1;
  h->options.suppress_close = 0;
  if (h->options.count <= 0)
    h->options.selection = 0;
  else if (h->options.selection < 0)
    h->options.selection = 0;
  if (h->options.selection >= h->options.count && h->options.count > 0)
    h->options.selection = h->options.count - 1;
  if (!was || !h->svc) {
    h->options.scroll = h->options.selection;
    if (h->svc)
      host_builtin_scroll_sync_ui(h, h->options.scroll, source);
  }
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_OPTIONS);
  h->pending_prefix[0] = '\0';
  }
  printf("info options_open ok=1 active=1 count=%d selection=%d scroll=%d "
         "pending=%d truncated=%d target=%s pane=%s source=%s\n",
         h->options.count, h->options.selection, h->options.scroll,
         h->options.n_pending, h->options.truncated,
         h->options.target_scope, h->special.pane,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static void host_options_close_ui(Host *h, const char *source,
                                  const char *action) {
  if (!h || (h->options.active == 0 && host_options_active(h) == 0))
    return;
  printf("info options_close action=%s count=%d selection=%d pane=%s "
         "source=%s\n",
         action ? action : "close", h->options.count, h->options.selection,
         host_options_active(h) ? h->special.pane : "",
         source ? source : "");
  fflush(stdout);
  if (!(h->svc && !h->builtin_hard_close))
    h->options.active = 0;
  h->options.suppress_close = 0;
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_OPTIONS) {
    h->special.active = 0;
    h->special.kind = HOST_SPECIAL_VIEW_NONE;
    host_special_clear_panes(h);
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


static void host_options_write_state_if_mapped(Host *h) {
  if (h && h->mapped && h->opt.window_state_file)
    host_write_window_state(h);
}


static int host_options_target_scope_index(const Host *h) {
  if (h && h->options.target_scope[0] &&
      strcmp(h->options.target_scope, "global") == 0)
    return 0;
  return 1;
}


static void host_options_log_change(Host *h, const HostOption *o,
                                    const char *action, int scope_idx,
                                    const char *source) {
  char nbuf[256];

  if (!h || !o)
    return;
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_change action=%s name=\"%s\" type=%s scope=%s "
         "pending=%d effective_scope=%s shadowed=%d source=%s\n",
         action ? action : "set", nbuf, o->type,
         host_option_scope_name(scope_idx), h->options.n_pending,
         o->source[0] ? o->source : "default", o->shadowed,
         source ? source : "");
  fflush(stdout);
}


static const char *host_options_effective_theme_value(Host *h,
                                                     const char *name,
                                                     const char *fallback) {
  int idx = host_options_find(h, name);
  const HostOption *o;

  if (idx < 0)
    return fallback;
  o = &h->options.items[idx];
  if (!o->value || o->value->kind != PJ_STR || !o->value->str ||
      !o->value->str[0])
    return fallback;
  return o->value->str;
}

static void host_options_apply_theme_effective(Host *h, HostOption *o) {
  const char *palette;
  const char *mode;

  if (!h || !o || (strcmp(o->name, "core.theme.mode") != 0 &&
                   strcmp(o->name, "core.theme.palette") != 0))
    return;
  palette = host_options_effective_theme_value(h, "core.theme.palette",
                                               host_theme_family_name(h));
  mode = host_options_effective_theme_value(h, "core.theme.mode",
                                            host_theme_mode_name(h));
  if (!host_theme_family_valid(palette) ||
      (strcmp(mode, "dark") != 0 && strcmp(mode, "light") != 0))
    return;
  if (strcmp(host_theme_family_name(h), palette) == 0 &&
      strcmp(host_theme_mode_name(h), mode) == 0)
    return;
  (void)host_theme_apply_family_mode(h, palette, mode, "options");
}


static void host_options_toggle_bool(Host *h, int idx, const char *source) {
  HostOption *o;
  int scope;
  int cur;
  PJson *nv;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->type, "bool") != 0)
    return;
  scope = host_options_target_scope_index(h);
  if (o->layer_present[scope] && o->layer_value[scope] &&
      o->layer_value[scope]->kind == PJ_BOOL)
    cur = o->layer_value[scope]->boolean ? 1 : 0;
  else if (o->value && o->value->kind == PJ_BOOL)
    cur = o->value->boolean ? 1 : 0;
  else {
    char nbuf2[256];

    log_escape_text(o->name, nbuf2, sizeof(nbuf2));
    printf("info options_toggle ok=0 action=toggle name=\"%s\" type=bool "
           "reason=no_value scope=%s source=%s\n", nbuf2,
           host_option_scope_name(scope), source ? source : "");
    fflush(stdout);
    return;
  }
  nv = pj_make_bool(cur ? 0 : 1);
  if (!nv)
    return;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_code_defaults_apply_option(h, o);
  host_processes_options_sync(h);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=bool "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}


/* Todo 137: toggle a named bool option in the profile layer (creating a
 * builtin default item if a handcrafted profile config omitted it). Used by
 * the Bred-parity `enable ruler` command; goes through the same pending
 * bridge/log path as an Options overlay toggle so the launcher persists the
 * change without touching global or leaking values. */
int host_options_toggle_bool_named(Host *h, const char *name, int default_val,
                                   const char *source) {
  HostOption *o;
  int idx;
  int cur;
  int scope = 1; /* profile */
  PJson *nv;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || !name || !name[0])
    return 0;
  idx = host_options_find(h, name);
  if (idx < 0) {
    if (h->options.count >= HOST_OPTIONS_MAX)
      return 0;
    idx = h->options.count++;
    o = &h->options.items[idx];
    memset(o, 0, sizeof(*o));
    snprintf(o->name, sizeof(o->name), "%s", name);
    snprintf(o->type, sizeof(o->type), "%s", "bool");
    snprintf(o->source, sizeof(o->source), "%s", "default");
    o->value = pj_make_bool(default_val ? 1 : 0);
    o->initial = pj_clone(o->value);
    o->default_value = pj_clone(o->value);
    o->has_default = o->default_value ? 1 : 0;
    if (!o->value || !o->initial) {
      host_option_free_item(o);
      h->options.count--;
      return 0;
    }
    qsort(h->options.items, (size_t)h->options.count,
          sizeof(h->options.items[0]), host_options_cmp);
    if (h->options.selection >= h->options.count)
      h->options.selection = h->options.count > 0 ? h->options.count - 1 : 0;
    idx = host_options_find(h, name);
    if (idx < 0)
      return 0;
  }
  o = &h->options.items[idx];
  if (strcmp(o->type, "bool") != 0)
    return 0;
  if (o->value && o->value->kind == PJ_BOOL)
    cur = o->value->boolean ? 1 : 0;
  else
    cur = default_val ? 1 : 0;
  nv = pj_make_bool(cur ? 0 : 1);
  if (!nv)
    return 0;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_code_defaults_apply_option(h, o);
  host_processes_options_sync(h);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=bool "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
  return 1;
}

/* Set a named profile bool exactly (Bred Ed.enable/Opt.set with a universal
 * argument: u == 4 disables, other u enables). Existing no-u command behavior
 * remains the local toggle. */
int host_options_set_bool_named(Host *h, const char *name, int default_val,
                                int value, const char *source) {
  int idx = h && name ? host_options_find(h, name) : -1;
  int cur = default_val ? 1 : 0;

  if (!h || !name || !name[0])
    return 0;
  if (idx >= 0) {
    HostOption *o = &h->options.items[idx];
    if (strcmp(o->type, "bool") != 0)
      return 0;
    if (o->value && o->value->kind == PJ_BOOL)
      cur = o->value->boolean ? 1 : 0;
  }
  if ((cur ? 1 : 0) == (value ? 1 : 0))
    return 1;
  return host_options_toggle_bool_named(h, name, default_val, source);
}


static void host_options_toggle_theme(Host *h, int idx, const char *source) {
  HostOption *o;
  int scope;
  const char *cur;
  const char *next;
  PJson *nv;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->name, "core.theme.mode") != 0)
    return;
  scope = host_options_target_scope_index(h);
  if (o->layer_present[scope] && o->layer_value[scope] &&
      o->layer_value[scope]->kind == PJ_STR && o->layer_value[scope]->str) {
    cur = o->layer_value[scope]->str;
  }
  else if (o->value && o->value->kind == PJ_STR && o->value->str) {
    cur = o->value->str;
  }
  else {
    cur = host_theme_name(h);
  }
  next = strcmp(cur, "light") == 0 ? "dark" : "light";
  nv = pj_make_str(next);
  if (!nv)
    return;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_options_apply_theme_effective(h, o);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=str "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}


static void host_options_toggle_palette(Host *h, int idx,
                                        const char *source) {
  HostOption *o;
  int scope;
  const char *cur;
  const char *next;
  PJson *nv;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->name, "core.theme.palette") != 0)
    return;
  scope = host_options_target_scope_index(h);
  if (o->layer_present[scope] && o->layer_value[scope] &&
      o->layer_value[scope]->kind == PJ_STR && o->layer_value[scope]->str) {
    cur = o->layer_value[scope]->str;
  }
  else if (o->value && o->value->kind == PJ_STR && o->value->str) {
    cur = o->value->str;
  }
  else {
    cur = host_theme_family_name(h);
  }
  {
    int n = host_theme_family_count();
    int cur_i = -1;
    int i;

    for (i = 0; i < n; i++) {
      if (strcmp(cur, host_theme_family_name_at(i)) == 0) {
        cur_i = i;
        break;
      }
    }
    if (cur_i < 0)
      cur_i = 0;
    next = n > 0 ? host_theme_family_name_at((cur_i + 1) % n) : "solarized";
  }
  nv = pj_make_str(next);
  if (!nv)
    return;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_options_apply_theme_effective(h, o);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=str "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}


static void host_options_toggle_enum(Host *h, int idx, const char *source) {
  HostOption *o;
  int scope;
  int n;
  int i;
  int cur_idx = -1;
  int next_idx;
  PJson *nv;
  const char *next;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->type, "str") != 0 || !o->enum_values ||
      o->enum_values->kind != PJ_ARR || o->enum_values->n <= 0)
    return;
  n = o->enum_values->n;
  scope = host_options_target_scope_index(h);
  if (o->layer_present[scope] && o->layer_value[scope] &&
      o->layer_value[scope]->kind == PJ_STR && o->layer_value[scope]->str)
    for (i = 0; i < n; i++) {
      PJson *ev = o->enum_values->items[i];

      if (ev && ev->kind == PJ_STR && ev->str &&
          strcmp(ev->str, o->layer_value[scope]->str) == 0) {
        cur_idx = i;
        break;
      }
    }
  else if (o->value && o->value->kind == PJ_STR && o->value->str)
    for (i = 0; i < n; i++) {
      PJson *ev = o->enum_values->items[i];

      if (ev && ev->kind == PJ_STR && ev->str &&
          strcmp(ev->str, o->value->str) == 0) {
        cur_idx = i;
        break;
      }
    }
  next_idx = (cur_idx + 1) % n;
  for (i = 0; i < n; i++) {
    int idx2 = (next_idx + i) % n;
    PJson *ev = o->enum_values->items[idx2];

    if (ev && ev->kind == PJ_STR && ev->str && ev->str[0]) {
      next = ev->str;
      next_idx = idx2;
      break;
    }
  }
  if (i >= n)
    return;
  nv = pj_make_str(next);
  if (!nv)
    return;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_options_apply_theme_effective(h, o);
  host_code_defaults_apply_option(h, o);
  host_processes_options_sync(h);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=str "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}

static void host_options_step_interval(Host *h, int idx, const char *source) {
  static const int presets[] = { 100, 250, 500, 1000, 2000, 5000, 10000 };
  HostOption *o;
  int scope;
  int cur = -1;
  int next = presets[0];
  int i;
  int found = 0;
  PJson *nv;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->name, "top.intervalMs") != 0)
    return;
  scope = host_options_target_scope_index(h);
  {
    PJson *val = NULL;

    if (o->layer_present[scope] && o->layer_value[scope])
      val = o->layer_value[scope];
    else if (o->value)
      val = o->value;
    if (val && val->kind == PJ_NUM && isfinite(val->num))
      cur = (int)val->num;
  }
  for (i = 0; i < (int)(sizeof(presets) / sizeof(presets[0])); i++) {
    if (presets[i] == cur) {
      next = presets[(i + 1) % (int)(sizeof(presets) / sizeof(presets[0]))];
      found = 1;
      break;
    }
  }
  if (!found) {
    for (i = 0; i < (int)(sizeof(presets) / sizeof(presets[0])); i++) {
      if (presets[i] > cur) {
        next = presets[i];
        found = 1;
        break;
      }
    }
  }
  if (!found)
    next = presets[0];
  nv = pj_make_num((double)next);
  if (!nv)
    return;
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  host_option_set_layer(o, scope, 1, nv);
  pj_free(nv);
  host_options_record_pending(h, o, scope);
  host_option_recompute_effective(h, o);
  host_processes_options_sync(h);
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_toggle ok=1 action=toggle name=\"%s\" type=int "
         "changed=1 source=%s\n", nbuf, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  printf("info options_scope_change action=toggle scope=%s effective=%s "
         "target=%s name=\"%s\" source=%s\n", scope_name,
         o->source[0] ? o->source : "default",
         h->options.target_scope[0] ? h->options.target_scope : "profile",
         nbuf, source ? source : "");
  fflush(stdout);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}

static void host_options_delete_index(Host *h, int idx, const char *source) {
  HostOption *o;
  int scope;
  int changed;
  char nbuf[256];
  char scope_name[HOST_OPTION_SCOPE_CAP];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  scope = host_options_target_scope_index(h);
  snprintf(scope_name, sizeof(scope_name), "%s", host_option_scope_name(scope));
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  if (!o->layer_present[scope]) {
    printf("info options_delete ok=0 action=delete name=\"%s\" type=%s "
           "scope=%s reason=absent pending=%d source=%s\n",
           nbuf, o->type, scope_name, h->options.n_pending,
           source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return;
  }
  host_option_clear_layer(o, scope);
  host_options_record_pending(h, o, scope);
  changed = host_option_recompute_effective(h, o);
  if (changed)
    host_options_apply_theme_effective(h, o);
  host_code_defaults_apply_option(h, o);
  host_processes_options_sync(h);
  printf("info options_delete ok=1 action=delete name=\"%s\" type=%s "
         "scope=%s pending=%d effective_scope=%s changed=%d source=%s\n",
         nbuf, o->type, scope_name, h->options.n_pending,
         o->source[0] ? o->source : "default", changed,
         source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "delete", scope, source);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
}


static int host_options_set_value(Host *h, int idx, int scope,
                                  const PJson *value, const char *source) {
  HostOption *o;
  int changed;
  char nbuf[256];

  if (!h || idx < 0 || idx >= h->options.count || !value || scope < 0 ||
      scope > 1)
    return 0;
  o = &h->options.items[idx];
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  if (!host_option_value_valid(o, value)) {
    printf("info options_set ok=0 action=set name=\"%s\" type=%s scope=%s "
           "reason=invalid_value source=%s\n", nbuf, o->type,
           host_option_scope_name(scope), source ? source : "");
    fflush(stdout);
    return 0;
  }
  host_option_set_layer(o, scope, 1, value);
  host_options_record_pending(h, o, scope);
  changed = host_option_recompute_effective(h, o);
  if (changed)
    host_options_apply_theme_effective(h, o);
  host_code_defaults_apply_option(h, o);
  host_processes_options_sync(h);
  printf("info options_set ok=1 action=set name=\"%s\" type=%s scope=%s "
         "pending=%d effective_scope=%s changed=%d source=%s\n",
         nbuf, o->type, host_option_scope_name(scope),
         h->options.n_pending, o->source[0] ? o->source : "default",
         changed, source ? source : "");
  fflush(stdout);
  host_options_log_change(h, o, "set", scope, source);
  host_options_write_state_if_mapped(h);
  h->redraw_needed = 1;
  return 1;
}


static void host_options_toggle_detail(Host *h, int idx, const char *source) {
  HostOption *o;
  int lines;
  char nbuf[256];

  if (!h || idx < 0 || idx >= h->options.count)
    return;
  o = &h->options.items[idx];
  if (strcmp(o->type, "array") != 0 && strcmp(o->type, "struct") != 0)
    return;
  o->expanded = o->expanded ? 0 : 1;
  lines = o->expanded ? host_option_detail_line_count(o) : 0;
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_detail ok=1 action=toggle_detail name=\"%s\" "
         "type=%s expanded=%d lines=%d sensitive=%d source=%s\n",
         nbuf, o->type, o->expanded, lines, o->sensitive,
         source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_OPTIONS);
  h->redraw_needed = 1;
}


int host_options_set_string_by_name(Host *h, const char *name,
                                    const char *value, const char *scope,
                                    const char *source) {
  PJson *v;
  int idx;
  int scope_idx;
  int ok;

  if (!h || !name || !value)
    return 0;
  scope_idx = host_option_scope_index(scope && scope[0] ? scope : "global");
  if (scope_idx < 0 || scope_idx > 1)
    return 0;
  host_options_sync_effective_values(h);
  idx = host_options_find(h, name);
  if (idx < 0)
    idx = host_options_ensure_code_default(h, name);
  if (idx < 0)
    return 0;
  v = pj_make_str(value);
  if (!v)
    return 0;
  ok = host_options_set_value(h, idx, scope_idx, v, source);
  pj_free(v);
  return ok;
}


static void host_options_open_edit(Host *h, int idx, const char *source) {
  HostOption *o;
  char nbuf[256];
  char initial[sizeof(h->host_prompt_text)];
  int scope;
  const char *scope_name;

  if (!h || idx < 0 || idx >= h->options.count) {
    printf("info options_edit action=open ok=0 reason=no_selection source=%s\n",
           source ? source : "");
    fflush(stdout);
    return;
  }
  o = &h->options.items[idx];
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  if (strcmp(o->type, "str") != 0) {
    printf("info options_edit action=open ok=0 name=\"%s\" type=%s "
           "reason=not_string source=%s\n", nbuf, o->type,
           source ? source : "key");
    fflush(stdout);
    return;
  }
  if (o->sensitive || host_option_name_sensitive(o->name)) {
    printf("info options_edit action=open ok=0 name=\"%s\" type=%s "
           "reason=sensitive no_mutation=1 source=%s\n",
           nbuf, o->type, source ? source : "key");
    fflush(stdout);
    return;
  }
  scope = host_options_target_scope_index(h);
  scope_name = host_option_scope_name(scope);
  initial[0] = '\0';
  if (o->layer_present[scope] && o->layer_value[scope] &&
      o->layer_value[scope]->kind == PJ_STR && o->layer_value[scope]->str)
    snprintf(initial, sizeof(initial), "%s", o->layer_value[scope]->str);
  else if (o->value && o->value->kind == PJ_STR && o->value->str)
    snprintf(initial, sizeof(initial), "%s", o->value->str);
  h->options.selection = idx;
  host_prompt_open(h, "option-edit", o->name, "", "", initial);
  snprintf(h->options_edit_scope, sizeof(h->options_edit_scope), "%s",
           scope_name);
  printf("info options_edit action=open ok=1 name=\"%s\" scope=%s "
         "value_len=%zu source=%s\n", nbuf, scope_name, strlen(initial),
         source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
}


static void host_options_activate_index(Host *h, int idx, const char *source) {
  HostOption *o;
  char nbuf[256];

  if (!h || idx < 0 || idx >= h->options.count) {
    printf("info options_activate ok=0 reason=no_selection source=%s\n",
           source ? source : "");
    fflush(stdout);
    return;
  }
  o = &h->options.items[idx];
  h->options.selection = idx;
  if (strcmp(o->type, "bool") == 0) {
    host_options_toggle_bool(h, idx, source);
    return;
  }
  if (strcmp(o->name, "core.theme.mode") == 0) {
    host_options_toggle_theme(h, idx, source);
    return;
  }
  if (strcmp(o->name, "core.theme.palette") == 0) {
    host_options_toggle_palette(h, idx, source);
    return;
  }
  if (strcmp(o->name, "top.intervalMs") == 0) {
    host_options_step_interval(h, idx, source);
    return;
  }
  if (strcmp(o->type, "str") == 0 && o->enum_values &&
      o->enum_values->kind == PJ_ARR && o->enum_values->n > 0) {
    host_options_toggle_enum(h, idx, source);
    return;
  }
  if (strcmp(o->name, "code.provider.agent") == 0 ||
      strcmp(o->name, "code.model.agent") == 0 ||
      strcmp(o->name, "code.variant.agent") == 0) {
    const char *scope = h->options.target_scope[0]
                            ? h->options.target_scope : "profile";

    host_code_picker_open_default_model(h, scope, source);
    return;
  }
  if (strcmp(o->name, "code.agent") == 0) {
    const char *scope = h->options.target_scope[0]
                            ? h->options.target_scope : "profile";

    host_code_picker_open_default_agent(h, scope, source);
    return;
  }
  if (strcmp(o->type, "str") == 0) {
    host_options_open_edit(h, idx, source);
    return;
  }
  if (strcmp(o->type, "array") == 0 || strcmp(o->type, "struct") == 0) {
    host_options_toggle_detail(h, idx, source);
    return;
  }
  log_escape_text(o->name, nbuf, sizeof(nbuf));
  printf("info options_activate ok=0 name=\"%s\" type=%s "
         "reason=not_actionable source=%s\n",
         nbuf, o->type, source ? source : "");
  fflush(stdout);
}


static void host_options_select_index(Host *h, int index, const char *action,
                                      const char *source) {
  HostOption *o = NULL;
  char nbuf[256] = "";

  if (!h)
    return;
  if (h->options.count <= 0) {
    h->options.selection = 0;
  }
  else {
    if (index < 0)
      index = 0;
    if (index >= h->options.count)
      index = h->options.count - 1;
    h->options.selection = index;
    o = &h->options.items[index];
    log_escape_text(o->name, nbuf, sizeof(nbuf));
  }
  printf("info options_select index=%d count=%d name=\"%s\" type=%s "
         "action=%s source=%s\n",
         h->options.selection, h->options.count, nbuf,
         o ? o->type : "-", action ? action : "select",
         source ? source : "");
  fflush(stdout);
  if (h->svc) {
    int before_scroll = h->options.scroll;

    host_options_ensure_visible(h);
    if (h->options.scroll != before_scroll)
      host_builtin_scroll_sync_ui(h, h->options.scroll, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_OPTIONS);
  }
  h->redraw_needed = 1;
}


static void host_options_move(Host *h, int delta, const char *source) {
  if (!h || h->options.count <= 0)
    return;
  host_options_select_index(h, h->options.selection + delta,
                            delta >= 0 ? "next" : "prev", source);
}


static int host_options_find_name(const Host *h, const char *name) {
  int i;

  if (!h || !name)
    return -1;
  for (i = 0; i < h->options.count; i++)
    if (strcmp(h->options.items[i].name, name) == 0)
      return i;
  return -1;
}


static int host_options_refresh(Host *h, const char *source) {
  char keep[HOST_OPTION_NAME_CAP];
  int had_keep = 0;
  int idx;
  int ok;

  if (!h)
    return 0;
  if (h->options.selection >= 0 &&
      h->options.selection < h->options.count) {
    snprintf(keep, sizeof(keep), "%s",
             h->options.items[h->options.selection].name);
    had_keep = 1;
  }
  ok = host_options_reload(h, source);
  if (had_keep) {
    idx = host_options_find_name(h, keep);
    if (idx >= 0)
      h->options.selection = idx;
  }
  if (h->options.selection >= h->options.count && h->options.count > 0)
    h->options.selection = h->options.count - 1;
  if (h->options.selection < 0)
    h->options.selection = 0;
  h->options.scroll = h->options.selection;
  if (h->svc) {
    host_builtin_scroll_sync_ui(h, h->options.scroll, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_OPTIONS);
  }
  printf("info options_refresh ok=%d count=%d selection=%d scroll=%d "
         "pending=%d truncated=%d source=%s\n",
         ok, h->options.count, h->options.selection, h->options.scroll,
         h->options.n_pending, h->options.truncated,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return ok;
}


static int host_options_reload(Host *h, const char *source) {
  PJson *root = NULL;
  char why[128];

  (void)source;
  if (!h)
    return 0;
  if (h->opt.profile_config_path && h->opt.profile_config_path[0]) {
    root = host_profile_read_json(h->opt.profile_config_path, why,
                                  sizeof(why));
    if (!root) {
      printf("info options_refresh ok=0 reason=%s source=%s\n",
             why[0] ? why : "unavailable", source ? source : "");
      fflush(stdout);
      host_options_sync_effective_values(h);
      return 0;
    }
  }
  host_options_load_from_root(h, root);
  pj_free(root);
  return 1;
}


static int host_options_page_rows(Host *h) {
  const ServicePane *p = host_options_target_pane(h);
  int rows;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  if (rows > 1)
    rows--;
  if (rows < 1)
    rows = 1;
  return rows;
}


static int host_options_option_lines(const HostOption *o) {
  if (!o)
    return 1;
  if (o->expanded)
    return 1 + host_option_detail_line_count(o);
  return 1;
}


static int host_options_span_lines(const Host *h, int from, int to) {
  int total = 0;
  int i;

  if (!h)
    return 0;
  if (from < 0)
    from = 0;
  if (to >= h->options.count)
    to = h->options.count - 1;
  for (i = from; i <= to; i++)
    total += host_options_option_lines(&h->options.items[i]);
  return total;
}


static void host_options_ensure_visible(Host *h) {
  int body_rows;
  int sel;

  if (!h || h->options.count <= 0)
    return;
  body_rows = host_options_page_rows(h);
  if (h->options.selection < 0)
    h->options.selection = 0;
  if (h->options.selection >= h->options.count)
    h->options.selection = h->options.count - 1;
  sel = h->options.selection;
  if (h->options.scroll < 0)
    h->options.scroll = 0;
  if (h->options.scroll > sel)
    h->options.scroll = sel;
  while (h->options.scroll < sel &&
         host_options_span_lines(h, h->options.scroll, sel) > body_rows)
    h->options.scroll++;
  if (h->options.scroll >= h->options.count)
    h->options.scroll = h->options.count - 1;
}


static void host_options_page(Host *h, int dir, const char *source) {
  int count;
  int body;
  int step;
  int max_scroll;
  int before;
  int sel;

  if (!host_options_active(h) || dir == 0)
    return;
  count = h->options.count;
  if (count <= 0)
    return;
  body = host_options_page_rows(h);
  if (body < 1)
    body = 1;
  step = body > 1 ? body - 1 : 1;
  max_scroll = count > body ? count - body : 0;
  before = h->options.scroll;
  {
    long long want = (long long)before + (long long)dir * step;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->options.scroll = (int)want;
  }
  if (h->options.scroll == before) {
    sel = dir > 0 ? count - 1 : 0;
  }
  else {
    sel = h->options.selection;
    if (sel < h->options.scroll)
      sel = h->options.scroll;
    if (sel >= h->options.scroll + body)
      sel = h->options.scroll + body - 1;
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
  }
  host_options_select_index(h, sel, dir > 0 ? "page-down" : "page-up",
                            source ? source : "key");
  if (h->svc && h->options.scroll != before)
    host_builtin_scroll_sync_ui(h, h->options.scroll,
                                source ? source : "key");
}

int host_options_page_key(Host *h, const char *seq,
                                 const char *source) {
  int dir;

  if (!host_options_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  host_options_page(h, dir, source ? source : "key");
  return 1;
}


int host_options_key(Host *h, const char *seq) {
  if (!host_options_active(h))
    return 0;
  if (!seq)
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    /* Options mode inherits View bury: hide the special buffer and bury the
     * focused view through the shared service ring. */
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
      strcmp(seq, "n") == 0 || strcmp(seq, "C-n") == 0) {
    host_options_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
      strcmp(seq, "p") == 0 || strcmp(seq, "C-p") == 0) {
    host_options_move(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
      strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0 ||
      strcmp(seq, "C-v") == 0) {
    host_options_page(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
      strcmp(seq, "Backspace") == 0 || strcmp(seq, "A-v") == 0) {
    host_options_page(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_options_select_index(h, 0, "home", "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_options_select_index(h, h->options.count - 1, "end", "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    host_options_activate_index(h, h->options.selection, "key");
    return 1;
  }
  if (strcmp(seq, "e") == 0) {
    host_options_open_edit(h, h->options.selection, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_options_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "t") == 0) {
    const char *next =
        h->options.target_scope[0] &&
        strcmp(h->options.target_scope, "global") == 0 ? "profile" : "global";

    (void)host_options_set_scope(h, next, "key");
    return 1;
  }
  if (strcmp(seq, "d") == 0 || strcmp(seq, "Delete") == 0) {
    host_options_delete_index(h, h->options.selection, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


int host_options_hit_at(Host *h, double lx, double ly,
                               int *out_index, int *out_detail) {
  const ServiceView *v;
  const ServicePane *p;
  int s;
  int bx;
  int by;
  int x0;
  int x1;
  int y0;
  int y1;
  int has_tabs;
  int content_y0;
  int content_rows;
  int content_bottom;
  int row_h;
  int line;
  int rem;
  int i;

  if (out_index)
    *out_index = -1;
  if (out_detail)
    *out_detail = 0;
  if (!host_options_active(h))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  v = h->svc ? service_client_view(h->svc) : NULL;
  p = v ? host_special_pane_at(h, lx, ly, NULL) : NULL;
  if (v && !p)
    return 0;
  if (p) {
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x0 < 0)
      x0 = 0;
    if (x1 > h->width * s)
      x1 = h->width * s;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    has_tabs = 0;
    (void)has_tabs;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_bottom = content_y0 + content_rows * h->line_h;
    if (content_bottom > y1)
      content_bottom = y1;
  }
  else {
    x0 = h->margin_px;
    x1 = h->width * s - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_y0 = host_local_content_y0(h);
    content_bottom = y1;
  }
  row_h = h->line_h > 0 ? h->line_h : 1;
  if (x1 <= x0 || content_bottom <= content_y0)
    return 0;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  line = (by - content_y0) / row_h;
  if (line < 1)
    return 0;
  rem = line - 1;
  for (i = h->options.scroll; i < h->options.count; i++) {
    const HostOption *o = &h->options.items[i];

    if (rem == 0) {
      if (out_index)
        *out_index = i;
      return 1;
    }
    rem--;
    if (o->expanded) {
      int dlines = host_option_detail_line_count(o);

      if (rem < dlines) {
        if (out_index)
          *out_index = i;
        if (out_detail)
          *out_detail = 1;
        return 1;
      }
      rem -= dlines;
    }
  }
  return 0;
}


int host_options_pointer_click(Host *h, double lx, double ly) {
  int index = -1;
  int detail = 0;

  if (!host_options_active(h))
    return 0;
  host_options_ensure_visible(h);
  if (!host_options_hit_at(h, lx, ly, &index, &detail))
    return 0;
  if (index < 0 || index >= h->options.count)
    return 1;
  if (detail) {
    host_options_select_index(h, index, "click", "pointer");
    host_options_toggle_detail(h, index, "pointer");
    return 1;
  }
  host_options_select_index(h, index, "click", "pointer");
  host_options_activate_index(h, index, "pointer");
  return 1;
}


int host_options_scroll_by(Host *h, int delta, const char *source) {
  int before;

  if (!host_options_active(h) || delta == 0)
    return 0;
  before = h->options.selection;
  host_options_select_index(h, h->options.selection + delta,
                            delta >= 0 ? "next" : "prev",
                            source ? source : "axis");
  return h->options.selection != before;
}


void host_options_draw_pane(Host *h, ShmBuffer *b,
                                   const ServicePane *p, int x0, int y0,
                                   int x1, int y1, int content_y0,
                                   int content_rows, int has_tabs,
                                   int focused) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom;
  int total_rows;
  int row = 1;
  int i;
  char header[512];

  (void)p;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  if (!host_options_active(h) || !b)
    return;
  host_options_sync_effective_values(h);
  host_options_ensure_visible(h);
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0)
    return;
  total_rows = content_rows;
  if (total_rows < 1)
    return;
  snprintf(header, sizeof(header), "Options  target: %s",
           h->options.target_scope[0] ? h->options.target_scope : "profile");
  draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                x1, content_bottom, pal->text_emph, 0);
  if (h->options.count <= 0) {
    const char *msg = "(no options)";

    if (total_rows > 1)
      draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                    (double)(content_y0 + h->line_h) +
                        (double)h->ascent_px, x0, content_y0, x1,
                    content_bottom, pal->text_dim, 0);
    return;
  }
  for (i = h->options.scroll; i < h->options.count && row < total_rows; i++) {
    HostOption *o = &h->options.items[i];
    int row_y = content_y0 + row * h->line_h;
    char line[HOST_OPTION_NAME_CAP + HOST_OPTION_DISPLAY_CAP + 96];
    char display[HOST_OPTION_DISPLAY_CAP];
    char marker[HOST_OPTION_SCOPE_CAP + 4];
    double baseline;

    if (i == h->options.selection)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    host_option_display_text(o, display, sizeof(display));
    snprintf(marker, sizeof(marker), "%s%s",
             o->source[0] ? o->source : "default",
             o->shadowed ? "*" : "");
    snprintf(line, sizeof(line), "%-28.28s  %-40.40s  %-7.7s  %s",
             o->name, display, o->type, marker);
    baseline = (double)row_y + (double)h->ascent_px;
    if (h->view_search.active &&
        h->view_search.kind == HOST_VIEW_SEARCH_OPTIONS)
      host_view_search_draw_matches(h, b, line, strlen(line), i, 0,
                                    (double)(x0 + 6 * s), row_y, 0, x0, x1);
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s), baseline,
                  x0, content_y0, x1, content_bottom,
                  i == h->options.selection ? pal->text_emph
                                            : pal->text_primary,
                  0);
    row++;
    if (o->expanded && row < total_rows) {
      char detail[HOST_OPTION_DETAIL_CAP];
      char *dp;
      char *nl;

      host_option_detail_text(o, detail, sizeof(detail));
      dp = detail;
      while (dp && row < total_rows) {
        char dline[HOST_OPTION_DETAIL_CAP + 8];
        size_t n;

        nl = strchr(dp, '\n');
        n = nl ? (size_t)(nl - dp) : strlen(dp);
        if (n > sizeof(dline) - 6)
          n = sizeof(dline) - 6;
        dline[0] = ' ';
        dline[1] = ' ';
        dline[2] = ' ';
        dline[3] = ' ';
        memcpy(dline + 4, dp, n);
        dline[4 + n] = '\0';
        row_y = content_y0 + row * h->line_h;
        baseline = (double)row_y + (double)h->ascent_px;
        draw_text_run(h, b, dline, strlen(dline),
                      (double)(x0 + 6 * s), baseline, x0, content_y0, x1,
                      content_bottom, pal->text_dim, 0);
        row++;
        if (!nl)
          break;
        dp = nl + 1;
      }
    }
  }
}


int host_options_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    (void)host_options_open(h, "script");
  }
  else if (strcmp(action, "list") == 0) {
    host_options_log_list(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0) {
    if (!h->options.active)
      host_options_open(h, "script");
    host_options_move(h, strcmp(action, "next") == 0 ? 1 : -1, "script");
  }
  else if (strcmp(action, "select") == 0) {
    char *target = trim_script_rest(c);

    if (!h->options.active)
      host_options_open(h, "script");
    if (!target[0]) {
      printf("info options_select ok=0 reason=empty_target source=script\n");
      fflush(stdout);
    }
    else {
      int digits = 1;
      int i;
      int found;

      for (i = 0; target[i]; i++)
        if (target[i] < '0' || target[i] > '9') {
          digits = 0;
          break;
        }
      if (digits) {
        long idx = strtol(target, NULL, 10);

        if (idx > 0x7fffffff)
          idx = 0x7fffffff;
        host_options_select_index(h, (int)idx, "select", "script");
      }
      else {
        found = host_options_find_name(h, target);
        if (found >= 0)
          host_options_select_index(h, found, "select", "script");
        else {
          printf("info options_select ok=0 reason=not_found source=script\n");
          fflush(stdout);
        }
      }
    }
  }
  else if (strcmp(action, "toggle") == 0 || strcmp(action, "activate") == 0) {
    char *target = trim_script_rest(c);
    int idx;

    if (!h->options.active)
      host_options_open(h, "script");
    idx = h->options.selection;
    if (target[0]) {
      int found = host_options_find_name(h, target);

      if (found >= 0)
        idx = found;
      else {
        printf("info options_toggle ok=0 reason=not_found source=script\n");
        fflush(stdout);
        h->redraw_needed = 1;
        return 0;
      }
    }
    host_options_activate_index(h, idx, "script");
  }
  else if (strcmp(action, "detail") == 0 || strcmp(action, "expand") == 0 ||
           strcmp(action, "collapse") == 0 ||
           strcmp(action, "toggle-detail") == 0) {
    char *target = trim_script_rest(c);
    int idx;

    if (!h->options.active)
      host_options_open(h, "script");
    idx = h->options.selection;
    if (target[0]) {
      int found = host_options_find_name(h, target);

      if (found >= 0)
        idx = found;
      else {
        printf("info options_detail ok=0 reason=not_found source=script\n");
        fflush(stdout);
        h->redraw_needed = 1;
        return 0;
      }
    }
    if (idx < 0 || idx >= h->options.count) {
      printf("info options_detail ok=0 reason=no_selection source=script\n");
      fflush(stdout);
    }
    else {
      HostOption *o = &h->options.items[idx];

      h->options.selection = idx;
      if (strcmp(o->type, "array") != 0 &&
          strcmp(o->type, "struct") != 0) {
        printf("info options_detail ok=0 reason=not_expandable source=script\n");
        fflush(stdout);
      }
      else if (strcmp(action, "expand") == 0) {
        if (!o->expanded)
          host_options_toggle_detail(h, idx, "script");
      }
      else if (strcmp(action, "collapse") == 0) {
        if (o->expanded)
          host_options_toggle_detail(h, idx, "script");
      }
      else
        host_options_toggle_detail(h, idx, "script");
    }
  }
  else if (strcmp(action, "scope") == 0 ||
           strcmp(action, "target") == 0) {
    char *target = trim_script_rest(c);

    if (!target[0]) {
      printf("info options_scope ok=0 reason=empty_target source=script\n");
      fflush(stdout);
    }
    else
      (void)host_options_set_scope(h, target, "script");
  }
  else if (strcmp(action, "delete") == 0 ||
           strcmp(action, "unset") == 0 ||
           strcmp(action, "reset") == 0) {
    char *target = trim_script_rest(c);
    char *cursor = target;
    char first[256];
    const char *key = target;
    int scope = -1;
    int found;

    if (!h->options.active)
      host_options_open(h, "script");
    scope = host_options_target_scope_index(h);
    if (split_script_word(&cursor, first, sizeof(first)) &&
        (strcmp(first, "profile") == 0 || strcmp(first, "global") == 0)) {
      char *restkey = trim_script_rest(cursor);

      if (restkey[0]) {
        scope = strcmp(first, "global") == 0 ? 0 : 1;
        key = restkey;
      }
    }
    if (!key || !key[0]) {
      printf("info options_delete ok=0 reason=empty_target source=script\n");
      fflush(stdout);
    }
    else {
      found = host_options_find_name(h, key);
      if (found < 0) {
        printf("info options_delete ok=0 reason=not_found scope=%s "
               "source=script\n", host_option_scope_name(scope));
        fflush(stdout);
      }
      else {
        char saved[HOST_OPTION_SCOPE_CAP];

        snprintf(saved, sizeof(saved), "%s",
                 h->options.target_scope[0] ? h->options.target_scope
                                            : "profile");
        snprintf(h->options.target_scope, sizeof(h->options.target_scope),
                 "%s", host_option_scope_name(scope));
        host_options_delete_index(h, found, "script");
        if (strcmp(saved, host_option_scope_name(scope)) != 0)
          snprintf(h->options.target_scope,
                   sizeof(h->options.target_scope), "%s", saved);
      }
    }
  }
  else if (strcmp(action, "set") == 0) {
    char *cursor = c;
    char first[256];
    char keybuf[256];
    char *key = keybuf;
    char *value_text = NULL;
    int scope = -1;
    int found;
    PJson *parsed;

    keybuf[0] = '\0';
    if (!h->options.active)
      host_options_open(h, "script");
    scope = host_options_target_scope_index(h);
    if (!split_script_word(&cursor, first, sizeof(first))) {
      printf("info options_set ok=0 reason=empty_target source=script\n");
      fflush(stdout);
    }
    else {
      char *next;

      snprintf(keybuf, sizeof(keybuf), "%s", first);
      next = cursor;
      if ((strcmp(first, "profile") == 0 || strcmp(first, "global") == 0)) {
        if (split_script_word(&next, keybuf, sizeof(keybuf))) {
          scope = strcmp(first, "global") == 0 ? 0 : 1;
        }
      }
      value_text = trim_script_rest(next);
      if (!value_text || !value_text[0]) {
        printf("info options_set ok=0 reason=invalid_json scope=%s "
               "source=script\n", host_option_scope_name(scope));
        fflush(stdout);
      }
      else {
        parsed = host_json_parse(value_text, strlen(value_text));
        if (!parsed) {
          printf("info options_set ok=0 reason=invalid_json scope=%s "
                 "source=script\n", host_option_scope_name(scope));
          fflush(stdout);
        }
        else {
          found = host_options_find_name(h, key);
          if (found < 0) {
            printf("info options_set ok=0 reason=not_found scope=%s "
                   "source=script\n", host_option_scope_name(scope));
            fflush(stdout);
          }
          else
            (void)host_options_set_value(h, found, scope, parsed, "script");
          pj_free(parsed);
        }
      }
    }
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!h->options.active)
      host_options_open(h, "script");
    (void)host_options_refresh(h, "script");
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_OPTIONS, "script", "close");
    else
      host_options_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    HostCmdResult br = host_service_bury_action(h, "script");

    if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
      return -1;
  }
  else if (strcmp(action, "status") == 0) {
    host_options_log_status(h, "script");
    host_options_log_items(h, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


/* ---------- pane-local Messages special view ---------- */

static int host_messages_body_rows(Host *h) {
  int rows = 1;

  if (!h)
    return 1;
  if (h->svc) {
    const ServicePane *p = host_special_target_pane(h);

    if (p)
      rows = host_pane_content_rows(h, p);
    else
      rows = host_local_content_rows(h);
  }
  else
    rows = host_local_content_rows(h);
  if (rows < 1)
    rows = 1;
  return rows;
}


static void host_messages_clamp(Host *h, int *count_out, int *scroll_out,
                                int *rows_out) {
  int count;
  int rows;
  int max_scroll;
  int scroll;

  if (!h)
    return;
  count = h->msglog.count;
  rows = host_messages_body_rows(h);
  max_scroll = count > rows ? count - rows : 0;
  scroll = h->messages.scroll;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  h->messages.scroll = scroll;
  if (count_out)
    *count_out = count;
  if (scroll_out)
    *scroll_out = scroll;
  if (rows_out)
    *rows_out = rows;
}


void host_messages_status_text(Host *h, char *out, size_t cap,
                                      int log_safe) {
  (void)log_safe;
  if (!h || !out || cap == 0)
    return;
  if (h->msglog.count <= 0)
    snprintf(out, cap, "%s", "Messages");
  else if (h->msglog.count == 1)
    snprintf(out, cap, "%s", "Messages: 1 message");
  else
    snprintf(out, cap, "Messages: %d messages", h->msglog.count);
}


static void host_messages_log_status(Host *h, const char *source) {
  int count = 0;
  int scroll = 0;
  int rows = 0;

  if (!h)
    return;
  host_messages_clamp(h, &count, &scroll, &rows);
  printf("info messages_status active=%d pane=%s entries=%d scroll=%d "
         "rows=%d source=%s\n",
         host_messages_active(h) ? 1 : 0,
         host_messages_active(h) && h->special.pane[0] ? h->special.pane : "-",
         count, scroll, rows, source ? source : "");
  fflush(stdout);
}


static void host_messages_log_list(Host *h, const char *source) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->msglog.count; i++) {
    const HostMessageEntry *e = &h->msglog.items[i];
    char esc[720];

    log_escape_text_limit(e->text, esc, sizeof(esc), 300);
    printf("info messages_item index=%d seq=%d type=%s time=%lld source=%s "
           "text=\"%s\"\n",
           i, e->seq, e->type == HOST_ECHO_YELL ? "yell" : "say",
           e->time_sec, e->source[0] ? e->source : "-", esc);
  }
  fflush(stdout);
  (void)source;
}


int host_messages_open(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  const char *pane_id = "";
  int count = 0;
  int scroll = 0;
  int rows = 0;

  if (!h)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "messages", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "messages");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "messages", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "messages", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "messages", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "messages", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "messages", "close");
  {
    int was = h->svc
                  ? host_special_builtin_live(h, HOST_SPECIAL_VIEW_MESSAGES)
                  : host_messages_active(h);

    if (h->svc) {
      v = service_client_view(h->svc);
      p = v ? service_active_pane(v) : NULL;
      if (!p || !p->id || !p->id[0]) {
        printf("info messages_open ok=0 active=0 reason=no_pane source=%s\n",
               source ? source : "");
        fflush(stdout);
        return 0;
      }
      if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_MESSAGES, source,
                                "open", 0)) {
        printf("info messages_open ok=0 active=0 reason=service_error "
               "source=%s\n", source ? source : "");
        fflush(stdout);
        return 0;
      }
      v = service_client_view(h->svc);
      p = v ? service_active_pane(v) : NULL;
      if (p && p->id)
        pane_id = p->id;
    }
    else {
      if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_MESSAGES) {
        if (pane_id[0])
          host_special_add_pane(h, pane_id);
      }
      else
        host_special_begin(h, HOST_SPECIAL_VIEW_MESSAGES,
                           pane_id[0] ? pane_id : NULL);
      if (pane_id[0])
        snprintf(h->special.pane, sizeof(h->special.pane), "%s", pane_id);
    }
  h->messages.suppress_close = 0;
  {
    int before_scroll = h->messages.scroll;

    if (!was || !h->svc)
      h->messages.scroll = 0x7fffffff;
    h->pending_prefix[0] = '\0';
    host_messages_clamp(h, &count, &scroll, &rows);
    if (h->svc && (!was || h->messages.scroll != before_scroll))
      host_builtin_scroll_sync_ui(h, h->messages.scroll, source);
    if (h->svc)
      host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MESSAGES);
  }
  }
  printf("info messages_open ok=1 active=1 pane=%s entries=%d scroll=%d "
         "rows=%d source=%s\n",
         h->special.pane[0] ? h->special.pane : "-", count, scroll, rows,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static void host_messages_close_ui(Host *h, const char *source,
                                   const char *action) {
  int count = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_messages_active(h))
    return;
  host_messages_clamp(h, &count, &scroll, &rows);
  printf("info messages_close action=%s pane=%s entries=%d scroll=%d "
         "source=%s\n",
         action ? action : "close",
         h->special.pane[0] ? h->special.pane : "-", count, scroll,
         source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close))
    h->messages.scroll = 0;
  h->messages.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


int host_messages_scroll_by(Host *h, int delta, const char *source) {
  int count = 0;
  int rows = 0;
  int before;
  long long want;
  int scrolled = 0;

  if (!host_messages_active(h) || delta == 0)
    return 0;
  host_messages_clamp(h, &count, NULL, &rows);
  before = h->messages.scroll;
  want = (long long)before + (long long)delta;
  if (want < 0)
    want = 0;
  if (want > 0x7fffffff)
    want = 0x7fffffff;
  h->messages.scroll = (int)want;
  host_messages_clamp(h, &count, &scrolled, &rows);
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->messages.scroll, source);
  printf("info messages_scroll action=%s delta=%d entries=%d scroll=%d "
         "old_scroll=%d rows=%d moved=%d source=%s\n",
         delta >= 0 ? "down" : "up", delta, count, h->messages.scroll,
         before, rows, h->messages.scroll != before ? 1 : 0,
         source ? source : "key");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MESSAGES);
  if (h->messages.scroll != before)
    h->redraw_needed = 1;
  return h->messages.scroll != before;
}


static int host_messages_refresh(Host *h, const char *source) {
  int count = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_messages_active(h))
    return 0;
  h->messages.scroll = 0x7fffffff;
  host_messages_clamp(h, &count, &scroll, &rows);
  if (h->svc) {
    host_builtin_scroll_sync_ui(h, h->messages.scroll, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_MESSAGES);
  }
  printf("info messages_refresh ok=1 pane=%s entries=%d scroll=%d rows=%d "
         "source=%s\n",
         h->special.pane[0] ? h->special.pane : "-", count, scroll, rows,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


int host_messages_page_key(Host *h, const char *seq,
                                  const char *source) {
  int body;
  int dir;

  if (!host_messages_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = host_messages_body_rows(h);
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_messages_scroll_by(h, dir > 0 ? body : -body,
                          source ? source : "key");
  return 1;
}


int host_messages_key(Host *h, const char *seq) {
  int body;

  if (!host_messages_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_messages_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_messages_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_messages_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_messages_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_messages_page_key(h, seq, "key"))
    return 1;
  body = host_messages_body_rows(h);
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_messages_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_messages_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_messages_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_messages_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


static void host_messages_draw_rows(Host *h, ShmBuffer *b, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int count = 0;
  int scroll = 0;
  int rows = 0;
  int content_bottom;
  int row;

  (void)y0;
  if (!host_messages_active(h) || !b)
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  host_messages_clamp(h, &count, &scroll, &rows);
  if (count <= 0) {
    const char *msg = "(no messages)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0,
                  content_y0, x1, content_bottom, pal->text_dim, 0);
    return;
  }
  for (row = 0; row < content_rows; row++) {
    int idx = scroll + row;
    const HostMessageEntry *e;
    struct tm tmv;
    time_t tt;
    char line[HOST_MESSAGE_TEXT_CAP + 32];
    double baseline;
    HostColor fg;

    if (idx < 0 || idx >= count)
      break;
    e = &h->msglog.items[idx];
    tt = (time_t)e->time_sec;
    if (localtime_r(&tt, &tmv) != NULL)
      snprintf(line, sizeof(line), "%02d:%02d  %c  %s", tmv.tm_hour,
               tmv.tm_min, e->type == HOST_ECHO_YELL ? 'Y' : 'S', e->text);
    else
      snprintf(line, sizeof(line), "--:--  %c  %s",
               e->type == HOST_ECHO_YELL ? 'Y' : 'S', e->text);
    baseline = (double)(content_y0 + row * h->line_h) +
               (double)h->ascent_px;
    fg = e->type == HOST_ECHO_YELL ? pal->syntax[SYN_ERROR]
                                   : pal->text_primary;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 4 * s),
                  baseline, x0, content_y0, x1, content_bottom, fg, 0);
  }
}


void host_messages_draw_pane(Host *h, ShmBuffer *b,
                                    const ServicePane *p, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows, int has_tabs,
                                    int focused) {
  (void)p;
  (void)has_tabs;
  (void)focused;
  if (!host_messages_active(h) || !b)
    return;
  host_messages_draw_rows(h, b, x0, y0, x1, y1, content_y0, content_rows);
}


int host_messages_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    (void)host_messages_open(h, "script");
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_MESSAGES, "script", "close");
    else
      host_messages_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_messages_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_messages_active(h) && !host_messages_open(h, "script"))
      return -1;
    (void)host_messages_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_messages_log_status(h, "script");
    host_messages_log_list(h, "script");
  }
  else if (strcmp(action, "list") == 0) {
    host_messages_log_list(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_messages_active(h))
      (void)host_messages_open(h, "script");
    host_messages_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_messages_active(h))
      (void)host_messages_open(h, "script");
    host_messages_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body;

    if (!host_messages_active(h))
      (void)host_messages_open(h, "script");
    body = host_messages_body_rows(h);
    if (body > 1)
      body--;
    if (body < 1)
      body = 1;
    host_messages_scroll_by(h,
                            strcmp(action, "page-down") == 0 ? body : -body,
                            "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_messages_active(h))
      (void)host_messages_open(h, "script");
    host_messages_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_messages_active(h))
      (void)host_messages_open(h, "script");
    host_messages_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


/* ---------- pane-local Buffers list (normal host special buffer) ---------- */

static int host_options_pseudo_live(const Host *h) {
  (void)h;
  return 1;
}


static void host_options_pseudo_activate(Host *h) {
  (void)host_options_open(h, "buffers");
}


int host_buffers_default_pseudo(Host *h, HostPseudoBuffer *out,
                                       int max) {
  /* Persistent service-backed built-ins now appear directly in the shared
   * ring/list; the legacy pseudo Options row is only kept for core/no-service
   * callers. */
  if (h && h->svc)
    return 0;
  /* Extensible provider for host normal-buffer entries. Options is a
   * singleton host buffer, listed as an openable pseudo row alongside service
   * views without entering the service ring or restore state. */
  if (!out || max <= 0)
    return 0;
  memset(&out[0], 0, sizeof(out[0]));
  snprintf(out[0].id, sizeof(out[0].id), "%s", "Options");
  snprintf(out[0].mode, sizeof(out[0].mode), "%s", "view");
  snprintf(out[0].name, sizeof(out[0].name), "%s", "Options");
  out[0].path[0] = '\0';
  out[0].is_live = host_options_pseudo_live;
  out[0].activate = host_options_pseudo_activate;
  return 1;
}


static void host_buffers_copy_safe(char *dst, size_t cap, const char *src) {
  size_t n = 0;

  if (!dst || cap == 0)
    return;
  dst[0] = '\0';
  if (!src)
    return;
  while (src[n] && n + 1 < cap) {
    unsigned char c = (unsigned char)src[n];

    if (c < 0x20 || c == 0x7f)
      dst[n] = ' ';
    else
      dst[n] = (char)c;
    n++;
  }
  dst[n] = '\0';
}


static const char *host_buffers_basename(const char *path) {
  const char *slash;

  if (!path || !path[0])
    return "";
  slash = strrchr(path, '/');
  return slash && slash[1] ? slash + 1 : path;
}


static int host_buffers_char_lower(int c) {
  if (c >= 'A' && c <= 'Z')
    return c + ('a' - 'A');
  return c;
}


static int host_buffers_contains_ci(const char *hay, const char *needle) {
  size_t nlen;
  const char *p;

  if (!needle || !needle[0])
    return 1;
  if (!hay)
    return 0;
  nlen = strlen(needle);
  for (p = hay; *p; p++) {
    size_t i;

    for (i = 0; i < nlen; i++) {
      if (!p[i])
        return 0;
      if (host_buffers_char_lower((unsigned char)p[i]) !=
          host_buffers_char_lower((unsigned char)needle[i]))
        break;
    }
    if (i == nlen)
      return 1;
  }
  return 0;
}


static int host_buffers_equals_ci(const char *a, const char *b) {
  size_t i = 0;

  if (!a || !b)
    return 0;
  while (a[i] && b[i]) {
    if (host_buffers_char_lower((unsigned char)a[i]) !=
        host_buffers_char_lower((unsigned char)b[i]))
      return 0;
    i++;
  }
  return a[i] == '\0' && b[i] == '\0';
}


static int host_buffers_starts_with_ci(const char *hay, const char *needle) {
  size_t i = 0;

  if (!hay || !needle)
    return 0;
  while (needle[i]) {
    if (!hay[i] ||
        host_buffers_char_lower((unsigned char)hay[i]) !=
            host_buffers_char_lower((unsigned char)needle[i]))
      return 0;
    i++;
  }
  return 1;
}


static void host_buffers_fill_row(const Host *h,
                                  const ServiceViewEntry *e,
                                  const char *id, HostBuffersRow *r,
                                  int ring_index) {
  const char *path = "";
  const char *name = id ? id : "";
  const char *mode = "View";
  char icon = 'V';
  char marker = ' ';

  if (!r)
    return;
  memset(r, 0, sizeof(*r));
  host_buffers_copy_safe(r->view, sizeof(r->view), id ? id : "");
  r->ring_index = ring_index;
  if (!e) {
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "missing");
    host_buffers_copy_safe(r->mode, sizeof(r->mode), "None");
    host_buffers_copy_safe(r->name, sizeof(r->name), name);
    host_buffers_copy_safe(r->path, sizeof(r->path), "");
    r->mode_icon = '?';
    r->marker = ' ';
    return;
  }
  if (host_entry_is_dir(e)) {
    mode = "Dir";
    icon = 'D';
    path = e->listing_path ? e->listing_path : "";
    name = e->title ? e->title : (path[0] ? path : name);
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "dir");
  }
  else if (host_entry_is_code(e)) {
    mode = "Code";
    icon = 'C';
    marker = '@';
    path = e->session_id ? e->session_id : (e->surface ? e->surface : "");
    name = e->title ? e->title
                    : (e->ext_title ? e->ext_title
                                    : (e->session_id ? e->session_id : name));
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "code");
  }
  else if (host_entry_is_output(e)) {
    int compile =
        (e->surface && strcmp(e->surface, "compile") == 0) ||
        (e->output_kind && strcmp(e->output_kind, "compile") == 0);

    mode = compile ? "Compile" : "Shell";
    icon = compile ? 'K' : 'S';
    marker = '~';
    path = e->output_cwd ? e->output_cwd : "";
    name = e->title ? e->title
                    : (e->output_command ? e->output_command : name);
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "output");
    r->running = (e->output_running ||
                  (e->output_status && strcmp(e->output_status, "running") == 0))
                     ? 1
                     : 0;
  }
  else if (host_entry_is_editable(e)) {
    mode = "File";
    icon = 'F';
    path = (e->buffer_name && e->buffer_name[0])
               ? e->buffer_name
               : (e->title ? e->title : "");
    name = path[0] ? host_buffers_basename(path)
                   : (e->buffer_name ? e->buffer_name : name);
    r->modified = e->modified ? 1 : 0;
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "editable");
  }
  else if (host_builtin_entry_kind(e) != HOST_SPECIAL_VIEW_NONE) {
    int bk = host_builtin_entry_kind(e);

    if (bk == HOST_SPECIAL_VIEW_SEARCH) {
      mode = "Search";
      icon = 'S';
      path = "";
      name = "Search";
    }
    else if (bk == HOST_SPECIAL_VIEW_CODE_NEW) {
      char shortdir[1024];

      mode = "New Code";
      icon = 'R';
      path = "";
      shortdir[0] = '\0';
      if (e->current_dir && e->current_dir[0])
        host_path_short_home(e->current_dir, shortdir, sizeof(shortdir));
      name = shortdir[0] ? shortdir : (e->title ? e->title : "New Code Session");
    }
    else {
      mode = "View";
      icon = 'V';
      path = "";
      name = e->title ? e->title : name;
    }
    r->modified = 0;
    host_buffers_copy_safe(r->kind, sizeof(r->kind), "builtin");
  }
  else {
    mode = "View";
    icon = 'V';
    path = e->title ? e->title : "";
    name = e->title ? e->title : name;
    host_buffers_copy_safe(r->kind, sizeof(r->kind),
                           e->kind ? e->kind : "view");
  }
  host_buffers_copy_safe(r->mode, sizeof(r->mode), mode);
  host_buffers_copy_safe(r->name, sizeof(r->name), name);
  host_buffers_copy_safe(r->path, sizeof(r->path), path);
  r->mode_icon = icon;
  r->marker = marker;
  {
    HostModeInfo mi;

    host_mode_info_for_entry_ctx(h, e, &mi);
    if (mi.valid) {
      /* keep mode metadata host-aware for outline overrides */
      snprintf(r->mode_key, sizeof(r->mode_key), "%s", mi.mode_key);
      snprintf(r->lang, sizeof(r->lang), "%s", mi.lang);
      snprintf(r->icon_name, sizeof(r->icon_name), "%s", mi.icon_name);
      snprintf(r->icon_badge, sizeof(r->icon_badge), "%s", mi.badge);
      r->icon_kind = mi.icon_kind;
    }
  }
}


static int host_buffers_row_matches(const HostBuffersRow *r,
                                    const char *filter) {
  if (!filter || !filter[0])
    return 1;
  return host_buffers_contains_ci(r->view, filter) ||
         host_buffers_contains_ci(r->kind, filter) ||
         host_buffers_contains_ci(r->mode, filter) ||
         host_buffers_contains_ci(r->name, filter) ||
         host_buffers_contains_ci(r->path, filter);
}


/* Match quality for a filtered row: exact name/id/path first, then name
 * prefix, name substring, and only-other-field matches. Ties keep ring order. */
static int host_buffers_match_rank(const HostBuffersRow *r,
                                   const char *filter) {
  if (!r || !filter || !filter[0])
    return 0;
  if (host_buffers_equals_ci(r->name, filter) ||
      host_buffers_equals_ci(r->view, filter) ||
      host_buffers_equals_ci(r->path, filter))
    return 0;
  if (host_buffers_starts_with_ci(r->name, filter))
    return 1;
  if (host_buffers_contains_ci(r->name, filter))
    return 2;
  return 3;
}


static void host_buffers_sort_matches(HostBuffersRow *rows, int count,
                                      const char *filter) {
  int i;

  if (count <= 1 || !filter || !filter[0])
    return;
  for (i = 1; i < count; i++) {
    HostBuffersRow key = rows[i];
    int key_rank = host_buffers_match_rank(&key, filter);
    int j = i - 1;

    while (j >= 0) {
      int rank = host_buffers_match_rank(&rows[j], filter);

      if (rank <= key_rank)
        break;
      rows[j + 1] = rows[j];
      j--;
    }
    rows[j + 1] = key;
  }
}


static int host_buffers_collect(Host *h, HostBuffersRow *rows, int max,
                                int *total_out, int *truncated_out) {
  const ServiceView *v;
  HostPseudoBuffer pbuf[HOST_BUFFERS_MAX_PSEUDO];
  HostBuffersRow focus_row;
  int have_focus = 0;
  int np = 0;
  int count = 0;
  int total = 0;
  int truncated = 0;
  int scan;
  int i;

  memset(&focus_row, 0, sizeof(focus_row));

  if (total_out)
    *total_out = 0;
  if (truncated_out)
    *truncated_out = 0;
  if (!h || !h->svc || !rows || max <= 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  memset(pbuf, 0, sizeof(pbuf));
  if (h->buflist.pseudo_hook)
    np = h->buflist.pseudo_hook(h, pbuf, HOST_BUFFERS_MAX_PSEUDO);
  if (np < 0)
    np = 0;
  if (np > HOST_BUFFERS_MAX_PSEUDO)
    np = HOST_BUFFERS_MAX_PSEUDO;
  total = v->n_ring + np;
  scan = v->n_ring < HOST_BUFFERS_MAX_SCAN ? v->n_ring
                                           : HOST_BUFFERS_MAX_SCAN;
  if (v->n_ring > HOST_BUFFERS_MAX_SCAN)
    truncated = 1;
  for (i = 0; i < scan; i++) {
    const char *id = v->ring ? v->ring[i] : NULL;
    const ServiceViewEntry *e;
    HostBuffersRow row;

    if (!id || !id[0])
      continue;
    e = service_view_find_entry(v, id);
    host_buffers_fill_row(h, e, id, &row, i);
    if (h->buflist.prompt_mode && v->focus && strcmp(id, v->focus) == 0) {
      if (host_buffers_row_matches(&row, h->buflist.filter)) {
        focus_row = row;
        have_focus = 1;
      }
      continue;
    }
    if (!host_buffers_row_matches(&row, h->buflist.filter))
      continue;
    if (count >= max) {
      truncated = 1;
      break;
    }
    rows[count++] = row;
  }
  for (i = 0; i < np; i++) {
    const HostPseudoBuffer *p = &pbuf[i];
    HostBuffersRow row;

    if (p->is_live && !p->is_live(h))
      continue;
    memset(&row, 0, sizeof(row));
    host_buffers_copy_safe(row.view, sizeof(row.view),
                           p->id[0] ? p->id : "pseudo");
    host_buffers_copy_safe(row.kind, sizeof(row.kind), "pseudo");
    host_buffers_copy_safe(row.mode, sizeof(row.mode),
                           p->mode[0] ? p->mode : "Host");
    host_buffers_copy_safe(row.name, sizeof(row.name),
                           p->name[0] ? p->name : row.view);
    host_buffers_copy_safe(row.path, sizeof(row.path),
                           p->path[0] ? p->path : "");
    row.mode_icon = 'P';
    row.marker = ' ';
    snprintf(row.mode_key, sizeof(row.mode_key), "%s", "host");
    row.icon_kind = HOST_MODE_ICON_TEXT;
    snprintf(row.icon_name, sizeof(row.icon_name), "%s", "text");
    row.ring_index = -1;
    row.pseudo = 1;
    row.pseudo_activate = p->activate;
    if (!host_buffers_row_matches(&row, h->buflist.filter))
      continue;
    if (count >= max) {
      truncated = 1;
      break;
    }
    rows[count++] = row;
  }
  host_buffers_sort_matches(rows, count, h->buflist.filter);
  if (have_focus) {
    if (count >= max)
      truncated = 1;
    else
      rows[count++] = focus_row;
  }
  if (total_out)
    *total_out = total;
  if (truncated_out)
    *truncated_out = truncated;
  return count;
}


int host_buffers_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_BUFFERS;
}



/* ---------- service-backed persistent built-in surface lifecycle (todo 118) ---------- */

int host_special_kind_for_surface(const char *surface) {
  if (!surface)
    return HOST_SPECIAL_VIEW_NONE;
  if (strcmp(surface, "about") == 0)
    return HOST_SPECIAL_VIEW_ABOUT;
  if (strcmp(surface, "options") == 0)
    return HOST_SPECIAL_VIEW_OPTIONS;
  if (strcmp(surface, "samples") == 0)
    return HOST_SPECIAL_VIEW_SAMPLES;
  if (strcmp(surface, "man") == 0)
    return HOST_SPECIAL_VIEW_MAN;
  if (strcmp(surface, "buffers") == 0)
    return HOST_SPECIAL_VIEW_BUFFERS;
  if (strcmp(surface, "describe") == 0 ||
      strcmp(surface, "describe-buffer") == 0)
    return HOST_SPECIAL_VIEW_DESCRIBE;
  if (strcmp(surface, "describe-command") == 0 ||
      strcmp(surface, "describe-cmd") == 0)
    return HOST_SPECIAL_VIEW_DESCRIBE_COMMAND;
  if (strcmp(surface, "describe-bindings") == 0 ||
      strcmp(surface, "key-bindings") == 0)
    return HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS;
  if (strcmp(surface, "messages") == 0)
    return HOST_SPECIAL_VIEW_MESSAGES;
  if (strcmp(surface, "vc") == 0)
    return HOST_SPECIAL_VIEW_VC;
  if (strcmp(surface, "search") == 0)
    return HOST_SPECIAL_VIEW_SEARCH;
  if (strcmp(surface, "docker") == 0)
    return HOST_SPECIAL_VIEW_DOCKER;
  if (strcmp(surface, "docker-details") == 0)
    return HOST_SPECIAL_VIEW_DOCKER_DETAILS;
  if (strcmp(surface, "test-buf") == 0)
    return HOST_SPECIAL_VIEW_TEST_BUF;
  if (strcmp(surface, "code-sessions") == 0)
    return HOST_SPECIAL_VIEW_CODE_SESSIONS;
  if (strcmp(surface, "code-new") == 0)
    return HOST_SPECIAL_VIEW_CODE_NEW;
  if (strcmp(surface, "attention") == 0)
    return HOST_SPECIAL_VIEW_ATTENTION;
  return HOST_SPECIAL_VIEW_NONE;
}

const char *host_special_surface_for_kind(int kind) {
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    return "about";
  case HOST_SPECIAL_VIEW_OPTIONS:
    return "options";
  case HOST_SPECIAL_VIEW_SAMPLES:
    return "samples";
  case HOST_SPECIAL_VIEW_MAN:
    return "man";
  case HOST_SPECIAL_VIEW_BUFFERS:
    return "buffers";
  case HOST_SPECIAL_VIEW_DESCRIBE:
    return "describe";
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    return "describe-command";
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    return "describe-bindings";
  case HOST_SPECIAL_VIEW_MESSAGES:
    return "messages";
  case HOST_SPECIAL_VIEW_VC:
    return "vc";
  case HOST_SPECIAL_VIEW_SEARCH:
    return "search";
  case HOST_SPECIAL_VIEW_DOCKER:
    return "docker";
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    return "docker-details";
  case HOST_SPECIAL_VIEW_TEST_BUF:
    return "test-buf";
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    return "code-sessions";
  case HOST_SPECIAL_VIEW_CODE_NEW:
    return "code-new";
  case HOST_SPECIAL_VIEW_ATTENTION:
    return "attention";
  default:
    return "";
  }
}

static int host_builtin_entry_kind(const ServiceViewEntry *e) {
  if (!e || !e->has_builtin)
    return HOST_SPECIAL_VIEW_NONE;
  if (e->kind && strcmp(e->kind, "builtin") != 0)
    return HOST_SPECIAL_VIEW_NONE;
  {
    const char *surface = e->builtin_surface ? e->builtin_surface
                                             : (e->surface ? e->surface : "");

    return host_special_kind_for_surface(surface);
  }
}

int host_builtin_open_kind_from_view(const ServiceView *v,
                                     const ServiceViewEntry *e) {
  (void)v;
  return host_builtin_entry_kind(e);
}

static const ServiceViewEntry *host_code_sessions_entry_for_pane(
    const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !h->svc || !p || !p->view || !p->view[0])
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  e = service_view_find_entry(v, p->view);
  if (!e || host_builtin_entry_kind(e) != HOST_SPECIAL_VIEW_CODE_SESSIONS)
    return NULL;
  return e;
}

const ServiceViewEntry *host_special_builtin_entry(const Host *h, int kind) {
  const ServiceView *v;
  const char *surface;
  int i;

  if (!h || !h->svc || kind == HOST_SPECIAL_VIEW_NONE)
    return NULL;
  surface = host_special_surface_for_kind(kind);
  if (!surface[0])
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  if (kind == HOST_SPECIAL_VIEW_CODE_SESSIONS) {
    const ServiceViewEntry *e;
    const ServicePane *ap;

    /* Code Sessions is a ByDir builtin: each dir has its own buffer. Resolve
     * the buffer actually shown by the host special pane (or, when another
     * pane is focused, the sibling pane presenting it) before falling back to
     * panes and detached entries. Never pick the first entry by view order. */
    if (h->special.active && h->special.kind == kind &&
        h->special.pane[0]) {
      for (i = 0; i < v->n_panes; i++) {
        if (v->panes[i].id &&
            strcmp(v->panes[i].id, h->special.pane) == 0) {
          e = host_code_sessions_entry_for_pane(h, &v->panes[i]);
          if (e)
            return e;
          break;
        }
      }
    }
    ap = service_active_pane(v);
    if (ap) {
      e = host_code_sessions_entry_for_pane(h, ap);
      if (e)
        return e;
    }
    for (i = 0; i < v->n_panes; i++) {
      e = host_code_sessions_entry_for_pane(h, &v->panes[i]);
      if (e)
        return e;
    }
    for (i = 0; i < v->n_entries; i++) {
      e = &v->entries[i];
      if (host_builtin_entry_kind(e) == kind)
        return e;
    }
    return NULL;
  }
  if (kind == HOST_SPECIAL_VIEW_CODE_NEW) {
    const ServiceViewEntry *ae = service_active_entry(v);

    if (ae && host_builtin_entry_kind(ae) == kind)
      return ae;
  }
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (host_builtin_entry_kind(e) == kind)
      return e;
  }
  (void)surface;
  return NULL;
}

const char *host_special_builtin_view_id(const Host *h, int kind) {
  const ServiceViewEntry *e = host_special_builtin_entry(h, kind);

  return e && e->id ? e->id : "";
}

int host_special_builtin_live(const Host *h, int kind) {
  return host_special_builtin_entry(h, kind) != NULL;
}

int host_special_builtin_surface_has_view(const Host *h, int kind) {
  return host_special_builtin_entry(h, kind) != NULL;
}

int host_special_focused_builtin_kind(const Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *e = NULL;
  const ServicePane *ap;

  if (!h || !h->svc)
    return h && h->special.active ? h->special.kind : HOST_SPECIAL_VIEW_NONE;
  v = service_client_view(h->svc);
  if (!v)
    return HOST_SPECIAL_VIEW_NONE;
  if (v->focus)
    e = service_view_find_entry(v, v->focus);
  if (!e) {
    ap = service_active_pane(v);
    if (ap && ap->view)
      e = service_view_find_entry(v, ap->view);
  }
  return host_builtin_entry_kind(e);
}

int host_special_pane_builtin_kind(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !p)
    return HOST_SPECIAL_VIEW_NONE;
  if (!h->svc) {
    if (h->special.active && p->id && host_special_has_pane(h, p->id))
      return h->special.kind;
    return HOST_SPECIAL_VIEW_NONE;
  }
  v = service_client_view(h->svc);
  if (!v || !p->view)
    return HOST_SPECIAL_VIEW_NONE;
  e = service_view_find_entry(v, p->view);
  return host_builtin_entry_kind(e);
}

int host_special_can_draw_pane(const Host *h, const ServicePane *p, int kind) {
  if (!h || !p || kind == HOST_SPECIAL_VIEW_NONE)
    return 0;
  if (h->svc)
    return host_special_pane_builtin_kind(h, p) == kind;
  return h->special.active && h->special.kind == kind &&
         host_special_has_pane(h, p->id);
}

int host_builtin_pane_scroll_y(Host *h, const ServicePane *p) {
  (void)h;
  if (!p)
    return 0;
  return p->first_line > 0 ? p->first_line : 0;
}

/* Project the focused service kind:"builtin" record onto Host.special for
 * the existing host content/key/log helpers, and mirror the focused pane's
 * service-owned scroll into the active surface's host scroll field. */
void host_vc_commit_pending_ui(Host *h) {
  if (!h || !h->svc || !h->vc_builtin_pending || !h->vc.active)
    return;
  if (h->vc.in_flight || !h->vc.have_result)
    return;
  h->vc_builtin_pending = 0;
  (void)host_builtin_open_ui(h, HOST_SPECIAL_VIEW_VC, "vc", "open", 0);
  host_special_sync_ui(h);
}

static int host_special_scroll_cache_get(const Host *h, int kind,
                                         const char *pane, int *out_y) {
  int i;

  if (!h || !pane || !pane[0] || !out_y)
    return 0;
  for (i = 0; i < h->special.n_scroll_cache &&
              i < HOST_SPECIAL_MAX_PANES; i++) {
    const HostSpecialScrollCache *c = &h->special.scroll_cache[i];

    if (c->kind == kind && c->pane[0] && strcmp(c->pane, pane) == 0) {
      *out_y = c->y;
      return 1;
    }
  }
  return 0;
}


static void host_special_scroll_cache_set(Host *h, int kind,
                                          const char *pane, int y) {
  int i;

  if (!h || !pane || !pane[0] || kind == HOST_SPECIAL_VIEW_NONE)
    return;
  for (i = 0; i < h->special.n_scroll_cache &&
              i < HOST_SPECIAL_MAX_PANES; i++) {
    HostSpecialScrollCache *c = &h->special.scroll_cache[i];

    if (c->kind == kind && c->pane[0] && strcmp(c->pane, pane) == 0) {
      c->y = y;
      return;
    }
  }
  if (h->special.n_scroll_cache < HOST_SPECIAL_MAX_PANES) {
    HostSpecialScrollCache *c =
        &h->special.scroll_cache[h->special.n_scroll_cache++];

    c->kind = kind;
    snprintf(c->pane, sizeof(c->pane), "%s", pane);
    c->y = y;
  }
}


static int host_builtin_host_scroll(Host *h, int kind);


void host_special_sync_ui(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *fe = NULL;
  const ServicePane *ap = NULL;
  int kind = HOST_SPECIAL_VIEW_NONE;
  int prev_active;
  int prev_kind;
  char prev_pane[HOST_SPECIAL_PANE_CAP];
  int i;

  if (!h || !h->svc)
    return;
  prev_active = h->special.active;
  prev_kind = h->special.kind;
  snprintf(prev_pane, sizeof(prev_pane), "%s", h->special.pane);
  v = service_client_view(h->svc);
  if (!v)
    return;
  if (h->vc_builtin_pending && h->vc.active) {
    ap = service_active_pane(v);
    h->special.active = 1;
    h->special.kind = HOST_SPECIAL_VIEW_VC;
    snprintf(h->special.pane, sizeof(h->special.pane), "%s",
             ap && ap->id ? ap->id : "");
    h->special.n_panes = 0;
    memset(h->special.panes, 0, sizeof(h->special.panes));
    if (ap && ap->id) {
      snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s",
               ap->id);
      h->special.n_panes = 1;
    }
    return;
  }
  if (v->focus)
    fe = service_view_find_entry(v, v->focus);
  ap = service_active_pane(v);
  if (!fe) {
    if (ap && ap->view)
      fe = service_view_find_entry(v, ap->view);
  }
  kind = host_builtin_entry_kind(fe);
  if (kind == HOST_SPECIAL_VIEW_NONE) {
    /* Focused pane is not a builtin; a split sibling may still present a
     * persistent builtin record (old host specials stayed active while any
     * pane showed them). Project that view for status/logs while key routing
     * still follows the focused pane via host_special_on_active_pane(). */
    const ServicePane *pick = NULL;

    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];
      const ServiceViewEntry *pe;

      if (!p->view)
        continue;
      pe = service_view_find_entry(v, p->view);
      if (host_builtin_entry_kind(pe) == HOST_SPECIAL_VIEW_NONE)
        continue;
      if (!pick || p == ap) {
        pick = p;
        fe = pe;
        kind = host_builtin_entry_kind(pe);
        if (p == ap)
          break;
      }
    }
    if (!pick) {
      h->special.active = 0;
      h->special.kind = HOST_SPECIAL_VIEW_NONE;
      h->special.pane[0] = '\0';
      h->special.n_panes = 0;
      memset(h->special.panes, 0, sizeof(h->special.panes));
      host_code_new_sync_ui(h);
      return;
    }
    ap = pick;
  }
  h->special.active = 1;
  h->special.kind = kind;
  snprintf(h->special.pane, sizeof(h->special.pane), "%s",
           ap && ap->id ? ap->id : "");
  h->special.n_panes = 0;
  memset(h->special.panes, 0, sizeof(h->special.panes));
  if (fe && fe->id) {
    for (i = 0; i < v->n_panes && h->special.n_panes < HOST_SPECIAL_MAX_PANES;
         i++) {
      const ServicePane *p = &v->panes[i];
      const ServiceViewEntry *pe;

      if (!p->id || !p->view)
        continue;
      pe = service_view_find_entry(v, p->view);
      if (!pe || !pe->id || strcmp(pe->id, fe->id) != 0)
        continue;
      snprintf(h->special.panes[h->special.n_panes],
               sizeof(h->special.panes[0]), "%s", p->id);
      h->special.n_panes++;
    }
  }
  if (ap && ap->first_line >= 0 &&
      (!prev_active || prev_kind != kind ||
       strcmp(prev_pane, ap->id ? ap->id : "") != 0)) {
    int py = ap->first_line;
    const char *new_pane = ap->id ? ap->id : "";

    if (prev_active && prev_kind == kind && prev_pane[0] &&
        (!new_pane[0] || strcmp(prev_pane, new_pane) != 0))
      host_special_scroll_cache_set(h, kind, prev_pane,
                                    host_builtin_host_scroll(h, kind));

#define HOST_SYNC_BUILTIN_SCROLL(field)                                      \
  do {                                                                       \
    int hy = (field);                                                        \
    int cached = 0;                                                          \
    int used_cache = 0;                                                      \
    int reopening = (!prev_active ||                                         \
                     prev_kind == HOST_SPECIAL_VIEW_NONE);                    \
    int pane_changed = (!new_pane[0] || !prev_pane[0] ||                     \
                        strcmp(prev_pane, new_pane) != 0);                    \
    int keep_host_saved;                                                     \
    if ((reopening || pane_changed) &&                                       \
        host_special_scroll_cache_get(h, kind, new_pane, &cached) &&         \
        cached > py && cached <= py + HOST_PANE_MODELINE_ROWS &&             \
        cached <= 1000000) {                                                 \
      hy = cached;                                                           \
      used_cache = 1;                                                        \
    }                                                                        \
    keep_host_saved = (reopening || pane_changed) && hy > 0 &&               \
                      hy <= 1000000 &&                                       \
                      (used_cache || (reopening && py == 0) ||               \
                       (py >= 0 && hy > py &&                                \
                        hy <= py + HOST_PANE_MODELINE_ROWS));                \
    if (!keep_host_saved)                                                     \
      (field) = py;                                                          \
    else                                                                      \
      (field) = hy;                                                          \
    host_special_scroll_cache_set(h, kind, new_pane, (field));               \
  } while (0)
    switch (kind) {
    case HOST_SPECIAL_VIEW_ABOUT:
      HOST_SYNC_BUILTIN_SCROLL(h->about.scroll);
      break;
    case HOST_SPECIAL_VIEW_OPTIONS:
      HOST_SYNC_BUILTIN_SCROLL(h->options.scroll);
      break;
    case HOST_SPECIAL_VIEW_MAN:
      HOST_SYNC_BUILTIN_SCROLL(h->man.scroll_top);
      break;
    case HOST_SPECIAL_VIEW_BUFFERS:
      HOST_SYNC_BUILTIN_SCROLL(h->buflist.scroll);
      break;
    case HOST_SPECIAL_VIEW_DESCRIBE:
      HOST_SYNC_BUILTIN_SCROLL(h->describe.scroll);
      break;
    case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
      HOST_SYNC_BUILTIN_SCROLL(h->dcmd.scroll);
      break;
    case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
      HOST_SYNC_BUILTIN_SCROLL(h->dbind.scroll);
      break;
    case HOST_SPECIAL_VIEW_MESSAGES:
      h->messages.scroll = py;
      break;
    case HOST_SPECIAL_VIEW_VC:
      HOST_SYNC_BUILTIN_SCROLL(h->vc.scroll_top);
      break;
    case HOST_SPECIAL_VIEW_SEARCH:
      HOST_SYNC_BUILTIN_SCROLL(h->search.scroll_top);
      break;
    case HOST_SPECIAL_VIEW_DOCKER:
      HOST_SYNC_BUILTIN_SCROLL(h->docker.scroll);
      break;
    case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
      HOST_SYNC_BUILTIN_SCROLL(h->docker.details_scroll);
      break;
    case HOST_SPECIAL_VIEW_TEST_BUF:
      HOST_SYNC_BUILTIN_SCROLL(h->testbuf.scroll);
      break;
    case HOST_SPECIAL_VIEW_CODE_SESSIONS:
      HOST_SYNC_BUILTIN_SCROLL(h->code_sessions.scroll);
      break;
    case HOST_SPECIAL_VIEW_ATTENTION:
      HOST_SYNC_BUILTIN_SCROLL(h->attention.scroll);
      break;
    default:
      break;
    }
#undef HOST_SYNC_BUILTIN_SCROLL
  }
  host_code_new_sync_ui(h);
}

static void host_builtin_host_scroll_set(Host *h, int kind, int v) {
  if (!h)
    return;
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    h->about.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_OPTIONS:
    h->options.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_MAN:
    h->man.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_BUFFERS:
    h->buflist.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    h->describe.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    h->dcmd.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    h->dbind.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_MESSAGES:
    h->messages.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_VC:
    h->vc.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_SEARCH:
    h->search.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_DOCKER:
    h->docker.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    h->docker.details_scroll = v;
    break;
  case HOST_SPECIAL_VIEW_TEST_BUF:
    h->testbuf.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    h->code_sessions.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_ATTENTION:
    h->attention.scroll = v;
    break;
  default:
    break;
  }
}


static int host_builtin_host_scroll(Host *h, int kind) {
  if (!h)
    return 0;
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    return h->about.scroll;
  case HOST_SPECIAL_VIEW_OPTIONS:
    return h->options.scroll;
  case HOST_SPECIAL_VIEW_MAN:
    return h->man.scroll_top;
  case HOST_SPECIAL_VIEW_BUFFERS:
    return h->buflist.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    return h->describe.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    return h->dcmd.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    return h->dbind.scroll;
  case HOST_SPECIAL_VIEW_MESSAGES:
    return h->messages.scroll;
  case HOST_SPECIAL_VIEW_VC:
    return h->vc.scroll_top;
  case HOST_SPECIAL_VIEW_SEARCH:
    return h->search.scroll_top;
  case HOST_SPECIAL_VIEW_DOCKER:
    return h->docker.scroll;
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    return h->docker.details_scroll;
  case HOST_SPECIAL_VIEW_TEST_BUF:
    return h->testbuf.scroll;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    return h->code_sessions.scroll;
  case HOST_SPECIAL_VIEW_ATTENTION:
    return h->attention.scroll;
  default:
    return 0;
  }
}

void host_builtin_restore_host_scroll(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *ap;
  int kind;
  int saved;

  if (!h || !h->svc)
    return;
  kind = host_special_focused_builtin_kind(h);
  if (kind == HOST_SPECIAL_VIEW_NONE || kind == HOST_SPECIAL_VIEW_MESSAGES)
    return;
  v = service_client_view(h->svc);
  ap = v ? service_active_pane(v) : NULL;
  if (!ap)
    return;
  saved = host_builtin_host_scroll(h, kind);
  if (saved <= 0 || saved > 1000000 || ap->first_line == saved)
    return;
  host_builtin_scroll_sync_ui(h, saved, source);
}

static int host_builtin_open_ui_flags(Host *h, int kind, const char *source,
                                      const char *action, int split,
                                      int replace) {
  const char *surface = host_special_surface_for_kind(kind);
  char fields[512];
  int ok;

  (void)source;
  if (!h || !h->svc || !surface[0])
    return 0;
  if (split)
    snprintf(fields, sizeof(fields),
             "\"action\":\"%s\",\"surface\":\"%s\","
             "\"open_in\":\"split\",\"orientation\":\"horizontal\"",
             action && strcmp(action, "focus") == 0 ? "focus" : "open",
             surface);
  else if (replace)
    snprintf(fields, sizeof(fields),
             "\"action\":\"%s\",\"surface\":\"%s\",\"replace\":true",
             action && strcmp(action, "focus") == 0 ? "focus" : "open",
             surface);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"%s\",\"surface\":\"%s\"",
             action && strcmp(action, "focus") == 0 ? "focus" : "open",
             surface);
  {
    int existed = host_special_builtin_live(h, kind);

    ok = host_send_window_request(h, "builtin", fields);
    if (ok && service_client_last_ok(h->svc)) {
      host_special_sync_ui(h);
      if (existed)
        host_builtin_restore_host_scroll(h, source);
      return 1;
    }
  }
  return 0;
}

int host_builtin_open_ui(Host *h, int kind, const char *source,
                         const char *action, int split) {
  return host_builtin_open_ui_flags(h, kind, source, action, split, 0);
}

int host_builtin_open_ui_replace(Host *h, int kind, const char *source,
                                 const char *action, int replace) {
  return host_builtin_open_ui_flags(h, kind, source, action, 0, replace);
}

void host_builtin_scroll_sync_ui(Host *h, int y, const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  char fields[256];
  int kind;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  if (h->scroll_target_pane[0]) {
    int i;

    p = NULL;
    for (i = 0; i < v->n_panes; i++) {
      if (v->panes[i].id &&
          strcmp(v->panes[i].id, h->scroll_target_pane) == 0) {
        p = &v->panes[i];
        break;
      }
    }
    kind = h->scroll_target_kind;
  }
  else {
    p = service_active_pane(v);
    kind = host_special_focused_builtin_kind(h);
  }
  if (!p || !p->id || !p->id[0])
    return;
  if (kind == HOST_SPECIAL_VIEW_NONE)
    return;
  if (y < 0)
    y = 0;
  if (y > 1000000)
    y = 1000000;
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", p->id, y);
  host_special_scroll_cache_set(h, kind, p->id, y);
  (void)host_send_window_request(h, "view-scroll", fields);
  if (!h->scroll_target_pane[0])
    host_special_sync_ui(h);
  (void)source;
}

/* Log-only transition for a built-in surface that loses focus: keep its host
 * content and service record alive for reuse/ring restoration. */
void host_builtin_transition_ui(Host *h, int kind, const char *source,
                                const char *action) {
  if (!h || !h->svc || kind == HOST_SPECIAL_VIEW_NONE)
    return;
  if (!h->special.active || h->special.kind != kind)
    return;
  h->builtin_hard_close = 0;
  host_special_close_ui(h, source ? source : "service",
                        action ? action : "close");
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
}

/* Explicit normal close: log/reset the host surface then remove the
 * persistent built-in record from the service (close-buffer semantics). */
static int host_builtin_close_would_drop_tab(Host *h,
                                             const char *view_id) {
  const ServiceView *v;
  int i;
  int other = 0;

  if (!h || !h->svc || !view_id || !view_id[0])
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_tabs <= 1 || v->n_panes <= 0)
    return 0;
  for (i = 0; i < v->n_panes; i++) {
    if (v->panes[i].view && v->panes[i].view[0] &&
        strcmp(v->panes[i].view, view_id) != 0) {
      other = 1;
      break;
    }
  }
  return !other;
}

void host_builtin_close_ui(Host *h, int kind, const char *source,
                           const char *action) {
  char view_id[HOST_BUFFERS_VIEW_CAP] = "";
  char fields[256];
  int was_focused;
  int drop_tab;

  if (!h)
    return;
  if (!h->svc) {
    host_special_close_ui(h, source, action);
    return;
  }
  was_focused = host_special_focused_builtin_kind(h) == kind;
  snprintf(view_id, sizeof(view_id), "%s",
           host_special_builtin_view_id(h, kind));
  drop_tab = was_focused && host_builtin_close_would_drop_tab(h, view_id);
  if (kind == HOST_SPECIAL_VIEW_VC)
    h->vc_return_focus[0] = '\0';
  if (kind == HOST_SPECIAL_VIEW_SEARCH && h->search.in_flight)
    (void)host_search_cancel_inflight(h, source ? source : "close");
  if (h->special.active && h->special.kind == kind) {
    h->builtin_hard_close = 1;
    host_special_close_ui(h, source ? source : "key",
                          action ? action : "close");
    h->builtin_hard_close = 0;
  }
  if (view_id[0]) {
    /* Return focus to the previous ring view before removing the record so
     * closing a builtin that is the only view in its own area tab does not
     * drop the user's underlying buffer/tab. */
    if (drop_tab)
      (void)host_send_window_request(h, "bury", "");
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", view_id);
    (void)host_send_window_request(h, "close-buffer", fields);
  }
  host_special_sync_ui(h);
}

static int host_special_find_pane(const Host *h, const char *pane_id) {
  int i;

  if (!h || !pane_id || !pane_id[0])
    return -1;
  for (i = 0; i < h->special.n_panes; i++) {
    if (strcmp(h->special.panes[i], pane_id) == 0)
      return i;
  }
  return -1;
}


int host_special_has_pane(const Host *h, const char *pane_id) {
  return host_special_find_pane(h, pane_id) >= 0;
}


static void host_special_sync_primary_pane(Host *h) {
  if (!h)
    return;
  if (h->special.n_panes > 0)
    snprintf(h->special.pane, sizeof(h->special.pane), "%s",
             h->special.panes[0]);
  else
    h->special.pane[0] = '\0';
}


static void host_special_clear_panes(Host *h) {
  if (!h)
    return;
  h->special.n_panes = 0;
  h->special.pane[0] = '\0';
  memset(h->special.panes, 0, sizeof(h->special.panes));
}


static void host_special_prune_to_layout(Host *h) {
  const ServiceView *v;
  int i = 0;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return;
  while (i < h->special.n_panes) {
    if (!host_special_pane_in_view(v, h->special.panes[i]))
      host_special_remove_pane(h, h->special.panes[i]);
    else
      i++;
  }
}

static void host_special_add_pane(Host *h, const char *pane_id) {
  host_special_prune_to_layout(h);
  if (!h || !pane_id || !pane_id[0])
    return;
  if (host_special_find_pane(h, pane_id) >= 0)
    return;
  if (h->special.n_panes >= HOST_SPECIAL_MAX_PANES)
    return;
  snprintf(h->special.panes[h->special.n_panes],
           sizeof(h->special.panes[0]), "%s", pane_id);
  h->special.n_panes++;
  if (!h->special.pane[0])
    snprintf(h->special.pane, sizeof(h->special.pane), "%s", pane_id);
}


static void host_special_remove_pane(Host *h, const char *pane_id) {
  int idx;
  int i;

  if (!h || !pane_id || !pane_id[0])
    return;
  idx = host_special_find_pane(h, pane_id);
  if (idx < 0)
    return;
  for (i = idx; i + 1 < h->special.n_panes; i++)
    memcpy(h->special.panes[i], h->special.panes[i + 1],
           sizeof(h->special.panes[0]));
  h->special.n_panes--;
  memset(h->special.panes[h->special.n_panes], 0,
         sizeof(h->special.panes[0]));
  if (strcmp(h->special.pane, pane_id) == 0)
    host_special_sync_primary_pane(h);
}


static void host_special_begin(Host *h, int kind, const char *pane_id) {
  if (!h)
    return;
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_VC &&
      kind != HOST_SPECIAL_VIEW_VC)
    host_vc_cancel_ui(h, "switch");
  h->special.active = 1;
  h->special.kind = kind;
  host_special_clear_panes(h);
  if (pane_id && pane_id[0])
    host_special_add_pane(h, pane_id);
}

void host_special_begin_ui(Host *h, int kind, const char *pane_id) {
  if (h && h->svc) {
    if (host_special_focused_builtin_kind(h) == kind)
      host_special_sync_ui(h);
    else
      (void)host_builtin_open_ui(h, kind, "ui", "open", 0);
    return;
  }
  host_special_begin(h, kind, pane_id);
}

void host_special_reset_ui(Host *h) {
  if (!h)
    return;
  h->vc_builtin_pending = 0;
  if (h->svc && !h->builtin_hard_close &&
      host_special_focused_builtin_kind(h) == HOST_SPECIAL_VIEW_VC) {
    const char *vid = host_special_builtin_view_id(h, HOST_SPECIAL_VIEW_VC);
    char closed[96] = "";
    char restore[HOST_BUFFERS_VIEW_CAP];

    snprintf(restore, sizeof(restore), "%s", h->vc_return_focus);
    h->vc_return_focus[0] = '\0';
    if (vid && vid[0])
      snprintf(closed, sizeof(closed), "%s", vid);
    if (restore[0] && strcmp(restore, closed) != 0) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *re = sv ? service_view_find_entry(sv, restore)
                                      : NULL;

      if (re)
        (void)host_send_window_request(h, "bury", "");
      (void)0;
    }
    if (closed[0]) {
      char fields[256];

      snprintf(fields, sizeof(fields), "\"view\":\"%s\"", closed);
      (void)host_send_window_request(h, "close-buffer", fields);
    }
  }
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (h->svc)
    host_special_sync_ui(h);
}

void host_special_attach_ui(Host *h, int kind) {
  const ServiceView *v;
  const ServicePane *p = NULL;

  if (!h || !h->svc)
    return;
  if (kind == HOST_SPECIAL_VIEW_VC &&
      host_special_focused_builtin_kind(h) != HOST_SPECIAL_VIEW_VC) {
    /* Keep the underlying editable focused until the vc request has been
     * sent so the service resolves the target repo/file from that buffer;
     * the persistent VC builtin record is focused once the result arrives. */
    v = service_client_view(h->svc);
    p = v ? service_active_pane(v) : NULL;
    if (v && v->focus && v->focus[0]) {
      const char *vid = host_special_builtin_view_id(h, HOST_SPECIAL_VIEW_VC);

      if (!vid[0] || strcmp(vid, v->focus) != 0)
        snprintf(h->vc_return_focus, sizeof(h->vc_return_focus), "%s",
                 v->focus);
    }
    h->vc_builtin_pending = 1;
    h->special.active = 1;
    h->special.kind = HOST_SPECIAL_VIEW_VC;
    snprintf(h->special.pane, sizeof(h->special.pane), "%s",
             p && p->id ? p->id : "");
    h->special.n_panes = 0;
    memset(h->special.panes, 0, sizeof(h->special.panes));
    if (p && p->id) {
      snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s",
               p->id);
      h->special.n_panes = 1;
    }
    return;
  }
  if (kind == HOST_SPECIAL_VIEW_VC)
    h->vc_builtin_pending = 0;
  if (host_special_focused_builtin_kind(h) == kind) {
    host_special_sync_ui(h);
    v = service_client_view(h->svc);
    if (v)
      p = service_active_pane(v);
    if (p && p->id && p->id[0]) {
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    }
    return;
  }
  if (host_builtin_open_ui(h, kind, "ui", "open", 0)) {
    v = service_client_view(h->svc);
    if (v)
      p = service_active_pane(v);
    if (p && p->id && p->id[0])
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
  }
}


static int host_special_active_pane_member(Host *h) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h || !h->special.active)
    return 0;
  if (!h->svc)
    return 1;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 1;
  p = service_active_pane(v);
  if (!p || !p->id || !p->id[0])
    return h->special.n_panes == 0;
  return host_special_has_pane(h, p->id);
}


int host_special_on_active_pane(const Host *h) {
  if (!h || !h->special.active || h->special.kind == HOST_SPECIAL_VIEW_NONE)
    return 0;
  if (h->svc)
    return host_special_focused_builtin_kind(h) != HOST_SPECIAL_VIEW_NONE;
  return host_special_active_pane_member((Host *)h);
}


static const ServicePane *host_special_target_pane(Host *h) {
  const ServiceView *v;
  const ServicePane *active;
  int i;

  if (!h || !h->special.active || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  if (h->scroll_target_pane[0]) {
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];

      if (p->id && strcmp(p->id, h->scroll_target_pane) == 0)
        return p;
    }
  }
  active = service_active_pane(v);
  if (active && active->id && host_special_has_pane(h, active->id)) {
    snprintf(h->special.pane, sizeof(h->special.pane), "%s", active->id);
    return active;
  }
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (p->id && host_special_has_pane(h, p->id)) {
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
      return p;
    }
  }
  if (h->special.n_panes > 0) {
    i = 0;
    while (i < h->special.n_panes) {
      if (!host_special_pane_in_view(v, h->special.panes[i]))
        host_special_remove_pane(h, h->special.panes[i]);
      else
        i++;
    }
  }
  if (active && active->id) {
    host_special_add_pane(h, active->id);
    snprintf(h->special.pane, sizeof(h->special.pane), "%s", active->id);
    return active;
  }
  if (v->n_panes > 0) {
    const ServicePane *p = &v->panes[0];

    if (p->id) {
      host_special_add_pane(h, p->id);
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    }
    return p;
  }
  return NULL;
}


const ServicePane *host_special_pane_at(Host *h, double lx,
                                               double ly,
                                               const ServiceView **out_v) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int cell_col;
  int cell_row;
  int i;

  if (out_v)
    *out_v = NULL;
  if (!h || !h->svc || !h->special.active || h->cell_w <= 0.0 ||
      h->line_h <= 0)
    return NULL;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return NULL;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
  cell_row = (by - h->content_top) / h->line_h;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (!p->id || !host_special_has_pane(h, p->id))
      continue;
    if (cell_col >= p->x && cell_col < p->x + p->cols &&
        cell_row >= p->y && cell_row < p->y + p->rows) {
      if (out_v)
        *out_v = v;
      return p;
    }
  }
  return NULL;
}


/* ---------- man page pointer link hit-testing ---------- */

typedef struct {
  int s;
  int bx;
  int by;
  int x0;
  int y0;
  int x1;
  int y1;
  int content_y0;
  int content_rows;
  int content_bottom;
  int row_h;
  int text_x0;
  int total_rows;
  int page_rows;
} HostManPaneGeom;

/* Mirror host_man_draw_pane's pane/full-window rectangle, header/body row
 * grid and text origin in physical pixels. */
static int host_man_pane_geom(Host *h, double lx, double ly,
                              HostManPaneGeom *g) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  int s;
  int W;
  int has_tabs;
  int content_rows;
  int content_y0;
  int x0;
  int y0;
  int x1;
  int y1;

  if (!h || !g || !host_man_active(h) || h->line_h <= 0 ||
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
    has_tabs = 0;
    (void)has_tabs;
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
        p == host_confirm_pane(h)) {
      int shift = host_confirm_shift_rows(h, p);

      content_y0 += shift * h->line_h;
      content_rows -= shift;
      if (content_rows < 1)
        content_rows = 1;
    }
    else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v)) {
      content_y0 += h->line_h;
      content_rows -= 1;
      if (content_rows < 1)
        content_rows = 1;
    }
  }
  else {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_y0 = host_local_content_y0(h);
    content_rows = host_local_content_rows(h);
    if (content_rows < 1)
      content_rows = 1;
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
  g->content_rows = content_rows;
  g->content_bottom = content_y0 + content_rows * h->line_h;
  if (g->content_bottom > y1)
    g->content_bottom = y1;
  if (g->content_bottom <= content_y0)
    return 0;
  g->row_h = h->line_h;
  g->text_x0 = x0 + 6 * s;
  g->total_rows = content_rows;
  g->page_rows = content_rows > 1 ? content_rows - 1 : 1;
  if (g->page_rows < 1)
    g->page_rows = 1;
  return 1;
}


static int host_man_inline_link_at(Host *h, const HostManPaneGeom *g,
                                   const char *line, int li,
                                   int *link_index) {
  const ServiceManResult *r = &h->man.result;
  int click_col;
  int i;

  if (!r->ok || !line || g->bx < g->text_x0)
    return 0;
  click_col = (int)floor(((double)g->bx - (double)g->text_x0) /
                         h->cell_w);
  if (click_col < 0)
    return 0;
  for (i = 0; i < r->n_links; i++) {
    const ServiceManLink *l = &r->links[i];
    const char *needle = l->text;
    const char *p;
    size_t nlen;

    if (!needle || !needle[0] || l->line != li)
      continue;
    nlen = strlen(needle);
    p = line;
    while ((p = strstr(p, needle)) != NULL) {
      size_t off = (size_t)(p - line);
      int c0 = display_width_segment(line, off, NULL);
      int c1 = display_width_segment(line, off + nlen, NULL);

      if (click_col >= c0 && click_col < c1) {
        *link_index = i;
        return 1;
      }
      p += nlen;
    }
  }
  return 0;
}


static int host_man_hit_test(Host *h, double lx, double ly,
                             HostManPaneGeom *g_out, int *link_index,
                             const char **region) {
  const ServiceManResult *r = &h->man.result;
  HostManPaneGeom g;
  int row;

  if (link_index)
    *link_index = -1;
  if (region)
    *region = "outside";
  if (!host_man_pane_geom(h, lx, ly, &g))
    return 0;
  if (g_out)
    *g_out = g;
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.y0 || g.by >= g.y1) {
    if (region)
      *region = "outside";
    return 0;
  }
  if (g.by < g.content_y0 || g.by >= g.content_bottom) {
    if (region)
      *region = "pane_chrome";
    return 1;
  }
  row = (g.by - g.content_y0) / g.row_h;
  if (row == 0) {
    if (region)
      *region = "header";
    return 1;
  }
  if (row >= 1 && row <= g.page_rows) {
    int li = h->man.scroll_top + row - 1;

    if (r->ok && h->man.have_result && li >= 0 && li < r->n_lines) {
      const char *line = r->lines[li] ? r->lines[li] : "";

      if (host_man_inline_link_at(h, &g, line, li, link_index)) {
        if (region)
          *region = "inline_link";
      }
      else if (region) {
        *region = "body";
      }
    }
    else if (region) {
      *region = "body";
    }
    return 1;
  }
  if (region)
    *region = "blank";
  return 1;
}


int host_man_link_hit_at(Host *h, double lx, double ly) {
  int link = -1;

  if (!host_man_active(h))
    return -1;
  (void)host_man_hit_test(h, lx, ly, NULL, &link, NULL);
  return link;
}


int host_man_pointer_click(Host *h, double lx, double ly,
                           const char *source) {
  const ServiceManResult *r = NULL;
  const char *region = "outside";
  const char *src = source ? source : "pointer";
  int link = -1;
  int count = 0;
  int hit;

  if (!host_man_active(h))
    return 0;
  if (h->man.have_result && h->man.result.ok) {
    r = &h->man.result;
    count = r->n_links;
  }
  hit = host_man_hit_test(h, lx, ly, NULL, &link, &region);
  if (hit && link >= 0) {
    printf("info man_pointer action=select source=%s region=%s link_index=%d "
           "link_count=%d\n", src, region ? region : "link", link, count);
    fflush(stdout);
    (void)host_man_open_link(h, link, 1, src);
    h->redraw_needed = 1;
    return 1;
  }
  printf("info man_pointer action=noop source=%s region=%s reason=%s "
         "link_index=-1 link_count=%d\n",
         src, hit ? (region ? region : "body") : "outside",
         hit ? "non_link" : "outside", count);
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static const ServicePane *host_buffers_target_pane(Host *h) {
  if (!host_buffers_active(h))
    return NULL;
  return host_special_target_pane(h);
}


static int host_buffers_prompt_row(const Host *h) {
  /* Only prompt-mode C-x b/Compare reserves an in-pane row for the title +
   * input; regular Buffers `/` filter editing puts the input in the modeline. */
  return h && host_buffers_active(h) && h->buflist.prompt_mode &&
         h->buflist.filter_edit ? 1 : 0;
}


static int host_buffers_body_rows(Host *h) {
  const ServicePane *p = host_buffers_target_pane(h);
  int rows;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  if (host_buffers_prompt_row(h) && rows > 1)
    rows--;
  if (rows < 1)
    rows = 1;
  return rows;
}


static int host_buffers_ensure(Host *h, HostBuffersRow *rows, int *count_out,
                               int *total_out, int *truncated_out) {
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int max_scroll;

  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0) {
    h->buflist.selection = 0;
    h->buflist.scroll = 0;
  }
  else {
    if (h->buflist.selection < 0)
      h->buflist.selection = 0;
    if (h->buflist.selection >= count)
      h->buflist.selection = count - 1;
    body = host_buffers_body_rows(h);
    max_scroll = count > body ? count - body : 0;
    if (h->buflist.scroll < 0)
      h->buflist.scroll = 0;
    if (h->buflist.scroll > max_scroll)
      h->buflist.scroll = max_scroll;
    if (h->buflist.selection < h->buflist.scroll)
      h->buflist.scroll = h->buflist.selection;
    if (h->buflist.selection >= h->buflist.scroll + body)
      h->buflist.scroll = h->buflist.selection - body + 1;
    if (h->buflist.scroll < 0)
      h->buflist.scroll = 0;
    if (h->buflist.scroll > max_scroll)
      h->buflist.scroll = max_scroll;
  }
  if (count_out)
    *count_out = count;
  if (total_out)
    *total_out = total;
  if (truncated_out)
    *truncated_out = truncated;
  return count;
}


static const char *host_buffers_marker_name(char marker) {
  if (marker == '~')
    return "shell";
  if (marker == '@')
    return "code";
  return "none";
}


static void host_buffers_log_items(Host *h, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int i;

  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  for (i = 0; i < count; i++) {
    const HostBuffersRow *r = &rows[i];
    char vbuf[128];

    log_escape_text(r->view, vbuf, sizeof(vbuf));
    printf("info buffers_item index=%d ring_index=%d view=\"%s\" kind=%s "
           "mode=%s marker=%s icon=%c modified=%d selected=%d pseudo=%d "
           "name_len=%zu path_len=%zu source=%s mode_key=%s lang=%s "
           "icon_name=%s\n",
           i, r->ring_index, vbuf, r->kind, r->mode,
           host_buffers_marker_name(r->marker), r->mode_icon, r->modified,
           i == h->buflist.selection ? 1 : 0, r->pseudo,
           strlen(r->name), strlen(r->path), source ? source : "",
           r->mode_key[0] ? r->mode_key : "-",
           r->lang[0] ? r->lang : "-",
           r->icon_name[0] ? r->icon_name : "-");
  }
  fflush(stdout);
}


static void host_buffers_log_list(Host *h, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h)) {
    printf("info buffers_list active=0 pane= total=0 count=0 selection=0 "
           "scroll=0 filter_active=0 filter_edit=0 filter_len=0 truncated=0 "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return;
  }
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  printf("info buffers_list active=1 pane=%s total=%d count=%d selection=%d "
         "scroll=%d filter_active=%d filter_edit=%d filter_len=%zu "
         "truncated=%d source=%s\n",
         h->special.pane, total, count, h->buflist.selection,
         h->buflist.scroll, h->buflist.filter[0] ? 1 : 0,
         h->buflist.filter_edit, strlen(h->buflist.filter), truncated,
         source ? source : "");
  fflush(stdout);
  (void)count;
  host_buffers_log_items(h, source);
}


static void host_buffers_log_status(Host *h, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  const HostBuffersRow *sel = NULL;
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h)) {
    printf("info buffers_status active=0 pane= total=0 count=0 selection=0 "
           "selected_view= selected_kind= selected_mode= scroll=0 rows=%d "
           "filter_active=0 filter_edit=0 filter_len=0 truncated=0 source=%s\n",
           host_buffers_body_rows(h), source ? source : "");
    fflush(stdout);
    return;
  }
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  if (count > 0 && h->buflist.selection >= 0 &&
      h->buflist.selection < count)
    sel = &rows[h->buflist.selection];
  {
    char vbuf[128] = "";

    if (sel)
      log_escape_text(sel->view, vbuf, sizeof(vbuf));
    printf("info buffers_status active=1 pane=%s total=%d count=%d "
           "selection=%d selected_view=\"%s\" selected_kind=%s "
           "selected_mode=%s scroll=%d rows=%d filter_active=%d "
           "filter_edit=%d filter_len=%zu truncated=%d source=%s\n",
           h->special.pane, total, count, h->buflist.selection, vbuf,
           sel ? sel->kind : "-", sel ? sel->mode : "-",
           h->buflist.scroll, host_buffers_body_rows(h),
           h->buflist.filter[0] ? 1 : 0, h->buflist.filter_edit,
           strlen(h->buflist.filter), truncated, source ? source : "");
  }
  fflush(stdout);
}


void host_buffers_status_text(Host *h, char *out, size_t cap,
                                     int log_safe) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  const HostBuffersRow *sel = NULL;
  int count;
  int total = 0;
  int truncated = 0;
  char fbuf[HOST_BUFFERS_FILTER_CAP];

  if (!h || !out || cap == 0)
    return;
  out[0] = '\0';
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  if (count > 0 && h->buflist.selection >= 0 &&
      h->buflist.selection < count)
    sel = &rows[h->buflist.selection];
  if (log_safe)
    snprintf(fbuf, sizeof(fbuf), "%s",
             h->buflist.filter[0] ? "<redacted>" : "");
  else
    snprintf(fbuf, sizeof(fbuf), "%s", h->buflist.filter);
  if (h->buflist.prompt_mode) {
    const char *label = h->buflist.compare_mode ? "Compare buffer" :
                        "Switch to Buffer";

    if (h->buflist.compare_mode) {
      if (fbuf[0] || h->buflist.filter[0])
        snprintf(out, cap, "Compare %s with: %s",
                 h->buflist.compare_a_name[0] ? h->buflist.compare_a_name
                                              : "buffer",
                 fbuf[0] ? fbuf : "<redacted>");
      else
        snprintf(out, cap, "Compare %s with",
                 h->buflist.compare_a_name[0] ? h->buflist.compare_a_name
                                              : "buffer");
    }
    else if (fbuf[0] || h->buflist.filter[0])
      snprintf(out, cap, "%s: %s", label, fbuf[0] ? fbuf : "<redacted>");
    else
      snprintf(out, cap, "%s", label);
  }
  else if (h->buflist.filter_edit) {
    if (fbuf[0] || h->buflist.filter[0])
      snprintf(out, cap, "Buffers filter: %s",
               fbuf[0] ? fbuf : (log_safe ? "<redacted>" : ""));
    else
      snprintf(out, cap, "Buffers filter");
  }
  else {
    if (h->buflist.filter[0])
      snprintf(out, cap, "Buffers: %s", fbuf);
    else
      snprintf(out, cap, "Buffers");
  }
  (void)count;
  (void)total;
  (void)truncated;
  (void)sel;
}


/* Modeline title for the Buffers builtin.  A committed or live host filter
 * stays visible after the in-pane prompt row closes; telemetry uses the
 * log-safe redacted form so raw filter text never reaches logs.  Returns 0
 * when e (or the active host special when e is NULL) is not Buffers. */
int host_buffers_modeline_label(const Host *h, const ServiceViewEntry *e,
                                int log_safe, char *out, size_t cap) {
  int is_buffers = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (e)
    is_buffers = host_builtin_entry_kind(e) == HOST_SPECIAL_VIEW_BUFFERS;
  else if (h)
    is_buffers = h->special.active &&
                 h->special.kind == HOST_SPECIAL_VIEW_BUFFERS;
  if (!is_buffers)
    return 0;
  if (h && h->buflist.filter[0]) {
    if (log_safe)
      snprintf(out, cap, "Buffers: <redacted>");
    else {
      char safe[HOST_BUFFERS_FILTER_CAP];

      host_buffers_copy_safe(safe, sizeof(safe), h->buflist.filter);
      snprintf(out, cap, "Buffers: %s", safe);
    }
  }
  else if (h && h->buflist.filter_edit && !h->buflist.prompt_mode)
    snprintf(out, cap, "%s", log_safe ? "Buffers:" : "Buffers: ");
  else
    snprintf(out, cap, "Buffers");
  return 1;
}


static void host_buffers_close_ui(Host *h, const char *source,
                                  const char *action) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int sel;
  int scroll;

  if (!host_buffers_active(h))
    return;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  sel = h->buflist.selection;
  scroll = h->buflist.scroll;
  printf("info buffers_close action=%s total=%d count=%d selection=%d "
         "scroll=%d truncated=%d source=%s\n",
         action ? action : "close", total, count, sel, scroll, truncated,
         source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  h->buflist.filter_edit = 0;
  h->buflist.prompt_mode = 0;
  h->buflist.compare_mode = 0;
  h->buflist.compare_a_view[0] = '\0';
  h->buflist.compare_a_name[0] = '\0';
  h->buflist.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


static void host_buffers_picker_return(Host *h, const char *source,
                                       const char *action) {
  char prev[HOST_BUFFERS_VIEW_CAP] = "";

  if (!h || !h->svc)
    return;
  snprintf(prev, sizeof(prev), "%s", h->builtin_return_focus);
  h->builtin_return_focus[0] = '\0';
  host_builtin_transition_ui(h, HOST_SPECIAL_VIEW_BUFFERS,
                             source ? source : "key",
                             action ? action : "close");
  if (prev[0]) {
    char esc[256];
    char fields[320];

    if (json_escape_string(prev, esc, sizeof(esc)) == 0) {
      snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
      (void)host_send_window_request(h, "focus", fields);
    }
  }
  h->redraw_needed = 1;
}


void host_special_close_ui(Host *h, const char *source,
                                  const char *action) {
  if (!h)
    return;
  /* A host-local utility overlay (Describe Key / ASCII) layered over a host
   * special view closes with the underlying special view, so a closed/reopened
   * builtin never resurrects a stale overlay or steals the special's keys. */
  if (host_utility_modal_active(h)) {
    const char *usrc = source ? source : "service";
    const char *uact = action ? action : "close";
    int closed = 0;

    if (h->svc) {
      int skind = h->special.active ? h->special.kind
                                    : host_special_focused_builtin_kind(h);
      char vid[HOST_BUFFERS_VIEW_CAP] = "";

      if (skind != HOST_SPECIAL_VIEW_NONE)
        snprintf(vid, sizeof(vid), "%s",
                 host_special_builtin_view_id(h, skind));
      if (vid[0])
        closed = host_utility_close_for_view(h, vid, usrc, uact);
    }
    if (!closed && h->special.pane[0])
      closed = host_utility_close_for_pane_id(h, h->special.pane, usrc,
                                               uact);
    if (!closed && h->svc) {
      const ServiceView *uv = service_client_view(h->svc);
      const ServicePane *ap = uv ? service_active_pane(uv) : NULL;

      if (ap && ap->id)
        closed = host_utility_close_for_pane_id(h, ap->id, usrc, uact);
    }
    if (!closed && host_utility_on_active_pane(h))
      host_utility_close_active(h, usrc, uact);
  }
  if (host_describe_active(h))
    host_describe_close_ui(h, source, action);
  else if (host_about_active(h))
    host_about_close_ui(h, source, action);
  else if (host_test_buf_active(h))
    host_test_buf_close_ui(h, source, action);
  else if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source, action);
  else if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source, action);
  else if (host_buffers_active(h))
    host_buffers_close_ui(h, source, action);
  else if (host_options_active(h))
    host_options_close_ui(h, source, action);
  else if (host_messages_active(h))
    host_messages_close_ui(h, source, action);
  else if (host_attention_active(h))
    host_attention_close_ui(h, source, action);
  else if (host_search_active(h)) {
    h->special.active = 0;
    h->special.kind = HOST_SPECIAL_VIEW_NONE;
    host_special_clear_panes(h);
    h->pending_prefix[0] = '\0';
    h->redraw_needed = 1;
  }
  else if (host_man_active(h)) {
    if (action && strcmp(action, "bury") == 0)
      host_man_bury_ui(h, source);
    else
      host_man_cancel_ui(h, source);
  }
  else if (host_vc_active(h)) {
    if (action && strcmp(action, "bury") == 0) {
      if (h->svc) {
        printf("info vc_cancel kind=vc-view in_flight=%d ok=1 source=%s\n",
               h->vc.in_flight, source ? source : "");
        fflush(stdout);
        h->vc.suppress_close = 0;
        h->special.active = 0;
        h->special.kind = HOST_SPECIAL_VIEW_NONE;
        host_special_clear_panes(h);
        h->pending_prefix[0] = '\0';
        h->redraw_needed = 1;
      }
      else
        host_vc_bury_ui(h, source);
    }
    else if (h->svc && !h->builtin_hard_close) {
      printf("info vc_cancel kind=vc-view in_flight=%d ok=1 source=%s\n",
             h->vc.in_flight, source ? source : "");
      fflush(stdout);
      h->special.active = 0;
      h->special.kind = HOST_SPECIAL_VIEW_NONE;
      host_special_clear_panes(h);
      h->pending_prefix[0] = '\0';
      h->redraw_needed = 1;
    }
    else
      host_vc_cancel_ui(h, source);
  }
}


/* Close/bury a special buffer from the active pane only. Splitting clones the
 * buffer view into another pane just like Electron Bred's same-Buf split, so
 * replacing/burying it in one pane leaves the other pane's view intact; the
 * full special state is reset only when the last pane view goes away. */
void host_special_dismiss_active(Host *h, const char *source,
                                        const char *action) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h || !h->special.active)
    return;
  if (h->svc) {
    int kind = h->special.kind;
    const char *act = action ? action : "close";
    const char *src = source ? source : "key";

    if (kind == HOST_SPECIAL_VIEW_NONE)
      return;
    if (strcmp(act, "bury") == 0) {
      (void)host_service_bury_action(h, src);
      return;
    }
    if (strcmp(src, "service") == 0 ||
        strcmp(act, "activate") == 0) {
      host_builtin_transition_ui(h, kind, src, act);
      host_special_sync_ui(h);
      return;
    }
    host_builtin_close_ui(h, kind, src, act);
    return;
  }
  if (h->svc) {
    v = service_client_view(h->svc);
    host_special_prune_to_layout(h);
    if (v && v->n_panes > 0) {
      p = service_active_pane(v);
      if (p && p->id && p->id[0] &&
          host_special_has_pane(h, p->id) && h->special.n_panes > 1) {
        host_special_remove_pane(h, p->id);
        h->pending_prefix[0] = '\0';
        h->redraw_needed = 1;
        return;
      }
      if (!p || !p->id || !p->id[0] ||
          !host_special_has_pane(h, p->id)) {
        /* If the special still belongs to another pane in the current layout
         * (for example a split sibling after burying this pane's copy), keep
         * it alive there. Otherwise the active pane/view switched away from
         * the pane that owned it, so dismiss the stale host-local special. */
        if (h->special.n_panes > 0)
          return;
        host_special_close_ui(h, source, action);
        return;
      }
    }
  }
  host_special_close_ui(h, source, action);
}


static int host_special_pane_in_view(const ServiceView *v,
                                     const char *pane_id) {
  int i;

  if (!v || !pane_id || !pane_id[0])
    return 0;
  for (i = 0; i < v->n_panes; i++) {
    if (v->panes[i].id && strcmp(v->panes[i].id, pane_id) == 0)
      return 1;
  }
  return 0;
}


static int host_special_pane_in_snapshot(
    char pre_panes[][HOST_SPECIAL_PANE_CAP], int pre_n_panes,
    const char *pane_id) {
  int i;

  if (!pane_id || !pane_id[0])
    return 0;
  for (i = 0; i < pre_n_panes; i++) {
    if (pre_panes[i][0] && strcmp(pre_panes[i], pane_id) == 0)
      return 1;
  }
  return 0;
}


void host_special_after_pane_request(
    Host *h, const char *fields_json,
    char pre_panes[][HOST_SPECIAL_PANE_CAP], int pre_n_panes,
    const char *pre_active_pane, int pre_active_special) {
  const ServiceView *v;
  int i;

  if (!h || !h->svc || !fields_json)
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  if (strstr(fields_json, "\"action\":\"split\"") != NULL) {
    if (h->special.active && pre_active_special &&
        strstr(fields_json, "\"view\":") == NULL) {
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];

        if (!p->id || !p->id[0])
          continue;
        if (!host_special_pane_in_snapshot(pre_panes, pre_n_panes, p->id)) {
          host_special_add_pane(h, p->id);
          if (h->special.kind == HOST_SPECIAL_VIEW_TEST_BUF &&
              pre_active_pane && pre_active_pane[0])
            (void)host_test_buf_clone_pane(h, pre_active_pane, p->id);
        }
      }
    }
    (void)pre_active_pane;
    return;
  }
  if (strstr(fields_json, "\"action\":\"close\"") != NULL ||
      strstr(fields_json, "\"action\":\"max\"") != NULL) {
    if (h->special.active) {
      i = 0;
      while (h->special.active && i < h->special.n_panes) {
        if (!host_special_pane_in_view(v, h->special.panes[i]))
          host_special_remove_pane(h, h->special.panes[i]);
        else
          i++;
      }
      if (h->special.active && h->special.n_panes == 0)
        host_special_close_ui(h, "service", "close");
    }
  }
}


int host_special_suppress_close(const Host *h) {
  if (host_describe_active(h) && h->describe.suppress_close)
    return 1;
  if (host_about_active(h) && h->about.suppress_close)
    return 1;
  if (host_test_buf_active(h) && h->testbuf.suppress_close)
    return 1;
  if (host_describe_command_active(h) && h->dcmd.suppress_close)
    return 1;
  if (host_describe_bindings_active(h) && h->dbind.suppress_close)
    return 1;
  if (host_buffers_active(h) && h->buflist.suppress_close)
    return 1;
  if (host_code_sessions_active(h) && h->code_sessions.suppress_close)
    return 1;
  if (host_options_active(h) && h->options.suppress_close)
    return 1;
  if (host_man_active(h) && h->man.suppress_close)
    return 1;
  if (host_vc_active(h) && h->vc.suppress_close)
    return 1;
  if (host_messages_active(h) && h->messages.suppress_close)
    return 1;
  return 0;
}


static int host_buffers_open_impl(Host *h, const char *source, int mode) {
  const ServiceView *v;
  const ServicePane *p;
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int was;
  int count;
  int total = 0;
  int truncated = 0;
  int prompt_mode = mode != 0;
  int compare_mode = mode == 2;
  char compare_a_view[HOST_BUFFERS_VIEW_CAP] = "";
  char compare_a_name[HOST_BUFFERS_NAME_CAP] = "";

  if (!h || !h->svc)
    return 0;
  if (compare_mode) {
    const ServiceViewEntry *fe = host_focused_entry(h);

    if (!fe || !fe->id || !fe->id[0] || !host_entry_is_text_editable(fe)) {
      printf("info host_compare action=picker_open ok=0 active=0 "
             "reason=not_text_buffer source=%s\n",
             source ? source : "command");
      fflush(stdout);
      host_yell(h, source ? source : "command", "Compare: not a text buffer");
      return 0;
    }
    snprintf(compare_a_view, sizeof(compare_a_view), "%s", fe->id);
    snprintf(compare_a_name, sizeof(compare_a_name), "%s",
             fe->buffer_name && fe->buffer_name[0]
                 ? fe->buffer_name
                 : (fe->title ? fe->title : fe->id));
  }
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "buffers", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "buffers");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "buffers", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "buffers", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "buffers", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "buffers", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "buffers", "close");
  v = service_client_view(h->svc);
  p = service_active_pane(v);
  if (!p || !p->id || !p->id[0]) {
    printf("info buffers_open ok=0 active=0 reason=no_pane source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (prompt_mode) {
    const char *bid = host_special_builtin_view_id(h, HOST_SPECIAL_VIEW_BUFFERS);

    if (v->focus && (!bid[0] || strcmp(v->focus, bid) != 0))
      snprintf(h->builtin_return_focus, sizeof(h->builtin_return_focus), "%s",
               v->focus);
    else
      h->builtin_return_focus[0] = '\0';
  }
  was = host_special_builtin_live(h, HOST_SPECIAL_VIEW_BUFFERS);
  if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_BUFFERS, source, "open",
                            0)) {
    printf("info buffers_open ok=0 active=0 reason=service_error source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  v = service_client_view(h->svc);
  p = service_active_pane(v);
  if (!p || !p->id || !p->id[0]) {
    printf("info buffers_open ok=0 active=0 reason=no_pane source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (!was || prompt_mode || h->buflist.prompt_mode != prompt_mode ||
      h->buflist.compare_mode != (compare_mode ? 1 : 0)) {
    h->buflist.selection = 0;
    h->buflist.scroll = 0;
    h->buflist.filter[0] = '\0';
    h->buflist.filter_before[0] = '\0';
    h->buflist.filter_cursor = 0;
    h->buflist.filter_edit = prompt_mode ? 1 : 0;
    h->buflist.prompt_mode = prompt_mode ? 1 : 0;
    h->buflist.compare_mode = compare_mode ? 1 : 0;
    if (compare_mode) {
      snprintf(h->buflist.compare_a_view,
               sizeof(h->buflist.compare_a_view), "%s", compare_a_view);
      snprintf(h->buflist.compare_a_name,
               sizeof(h->buflist.compare_a_name), "%s", compare_a_name);
    } else {
      h->buflist.compare_a_view[0] = '\0';
      h->buflist.compare_a_name[0] = '\0';
    }
    h->buflist.suppress_close = 0;
    host_builtin_scroll_sync_ui(h, 0, source);
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  } else if (compare_mode) {
    snprintf(h->buflist.compare_a_view, sizeof(h->buflist.compare_a_view),
             "%s", compare_a_view);
    snprintf(h->buflist.compare_a_name, sizeof(h->buflist.compare_a_name),
             "%s", compare_a_name);
  }
  if (!p || !p->id || !p->id[0]) {
    printf("info buffers_open ok=0 active=0 reason=no_pane source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_BUFFERS)
    host_special_add_pane(h, p->id);
  else
    host_special_begin(h, HOST_SPECIAL_VIEW_BUFFERS, p->id);
  snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
  h->pending_prefix[0] = '\0';
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_BUFFERS);
  printf("info buffers_open ok=1 active=1 pane=%s total=%d count=%d "
         "selection=%d scroll=%d filter_active=%d filter_len=%zu "
         "truncated=%d prompt_mode=%d compare_mode=%d refreshed=%d source=%s\n",
         h->special.pane, total, count, h->buflist.selection,
         h->buflist.scroll, h->buflist.filter[0] ? 1 : 0,
         strlen(h->buflist.filter), truncated, h->buflist.prompt_mode,
         h->buflist.compare_mode, was ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (compare_mode) {
    char evid[160] = "";
    char ename[256] = "";

    log_escape_text(h->buflist.compare_a_view, evid, sizeof(evid));
    log_escape_text(h->buflist.compare_a_name, ename, sizeof(ename));
    printf("info host_compare action=picker_open ok=1 a_view=\"%s\" "
           "a_name=\"%s\" total=%d count=%d source=%s\n",
           evid, ename, total, count, source ? source : "command");
    fflush(stdout);
  }
  if (prompt_mode)
    host_buffers_filter_changed(h, "prompt", source ? source : "key");
  (void)rows;
  h->redraw_needed = 1;
  return 1;
}


int host_buffers_open(Host *h, const char *source) {
  return host_buffers_open_impl(h, source, 0);
}


int host_buffers_open_switch(Host *h, const char *source) {
  return host_buffers_open_impl(h, source, 1);
}


int host_buffers_open_compare(Host *h, const char *source) {
  return host_buffers_open_impl(h, source, 2);
}


static void host_buffers_log_select(Host *h, const HostBuffersRow *row,
                                    int index, int count, const char *action,
                                    const char *source) {
  char vbuf[128] = "";

  (void)h;
  if (row)
    log_escape_text(row->view, vbuf, sizeof(vbuf));
  printf("info buffers_select index=%d view=\"%s\" kind=%s mode=%s count=%d "
         "action=%s source=%s\n",
         index, vbuf, row ? row->kind : "-", row ? row->mode : "-", count,
         action ? action : "select", source ? source : "");
  fflush(stdout);
  if (h && h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_BUFFERS);
}


static int host_buffers_select_index(Host *h, int index, const char *action,
                                     const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  const HostBuffersRow *row = NULL;

  if (!host_buffers_active(h))
    return 0;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count > 0) {
    if (index < 0)
      index = 0;
    if (index >= count)
      index = count - 1;
    h->buflist.selection = index;
    row = &rows[index];
  }
  else {
    index = 0;
    h->buflist.selection = 0;
  }
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  if (count > 0 && h->buflist.selection >= 0 &&
      h->buflist.selection < count)
    row = &rows[h->buflist.selection];
  else
    row = NULL;
  host_buffers_log_select(h, row, h->buflist.selection, count, action,
                          source);
  h->redraw_needed = 1;
  return 1;
}


void host_buffers_move(Host *h, int delta, const char *action,
                              const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h))
    return;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0) {
    host_buffers_select_index(h, 0, action, source);
    return;
  }
  if (h->buflist.selection < 0)
    h->buflist.selection = 0;
  if (h->buflist.selection >= count)
    h->buflist.selection = count - 1;
  host_buffers_select_index(h, h->buflist.selection + delta, action,
                            source);
}


static int host_buffers_refresh(Host *h, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h))
    return 0;
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  printf("info buffers_refresh ok=1 pane=%s total=%d count=%d selection=%d "
         "scroll=%d filter_active=%d filter_len=%zu truncated=%d source=%s\n",
         h->special.pane, total, count, h->buflist.selection,
         h->buflist.scroll, h->buflist.filter[0] ? 1 : 0,
         strlen(h->buflist.filter), truncated, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static void host_buffers_filter_changed(Host *h, const char *event,
                                        const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h))
    return;
  h->buflist.selection = 0;
  h->buflist.scroll = 0;
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  printf("info buffers_filter event=%s active=1 filter_len=%zu total=%d "
         "count=%d selection=%d scroll=%d truncated=%d source=%s\n",
         event ? event : "edit", strlen(h->buflist.filter), total, count,
         h->buflist.selection, h->buflist.scroll, truncated,
         source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


static int host_buffers_filter_append(Host *h, const char *text,
                                      const char *source) {
  size_t used = strlen(h->buflist.filter);
  size_t add = text ? strlen(text) : 0;
  size_t cur;
  size_t ins = 0;
  size_t i;

  if (!host_buffers_active(h) || !h->buflist.filter_edit)
    return 0;
  cur = h->buflist.filter_cursor;
  if (cur > used)
    cur = used;
  for (i = 0; i < add && used + ins + 1 < sizeof(h->buflist.filter); i++) {
    unsigned char c = (unsigned char)text[i];

    if (c < 0x20 || c == 0x7f)
      continue;
    ins++;
  }
  if (used + ins >= sizeof(h->buflist.filter))
    ins = sizeof(h->buflist.filter) - 1 - used;
  memmove(h->buflist.filter + cur + ins, h->buflist.filter + cur,
          used - cur + 1);
  {
    size_t out = cur;

    for (i = 0; i < add && out < cur + ins; i++) {
      unsigned char c = (unsigned char)text[i];

      if (c < 0x20 || c == 0x7f)
        continue;
      h->buflist.filter[out++] = (char)c;
    }
    h->buflist.filter_cursor = out;
  }
  host_buffers_filter_changed(h, "edit", source ? source : "key");
  return 1;
}


static void host_buffers_filter_backspace(Host *h, const char *source) {
  size_t len = strlen(h->buflist.filter);
  size_t cur = h->buflist.filter_cursor;
  size_t start;

  if (cur > len)
    cur = len;
  if (cur == 0)
    return;
  start = cur;
  while (start > 0 && ((unsigned char)h->buflist.filter[start - 1] & 0xc0) == 0x80)
    start--;
  if (start > 0)
    start--;
  memmove(h->buflist.filter + start, h->buflist.filter + cur,
          len - cur + 1);
  h->buflist.filter_cursor = start;
  host_buffers_filter_changed(h, "edit", source ? source : "key");
}


static int host_buffers_find_target(Host *h, const char *target) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int i;
  int digits = 1;

  if (!target || !target[0])
    return -1;
  for (i = 0; target[i]; i++) {
    if (target[i] < '0' || target[i] > '9') {
      digits = 0;
      break;
    }
  }
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0)
    return -1;
  if (digits) {
    long idx = strtol(target, NULL, 10);

    if (idx < 0)
      return -1;
    if (idx >= count)
      return count - 1;
    return (int)idx;
  }
  for (i = 0; i < count; i++) {
    if (strcmp(rows[i].view, target) == 0)
      return i;
  }
  for (i = 0; i < count; i++) {
    if (strcmp(rows[i].name, target) == 0 ||
        strcmp(host_buffers_basename(rows[i].name), target) == 0 ||
        strcmp(rows[i].path, target) == 0)
      return i;
  }
  for (i = 0; i < count; i++) {
    if (host_buffers_contains_ci(rows[i].name, target) ||
        host_buffers_contains_ci(rows[i].path, target) ||
        host_buffers_contains_ci(rows[i].view, target))
      return i;
  }
  return -1;
}


int host_buffers_activate_index(Host *h, int index,
                                       const char *action,
                                       const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  const HostBuffersRow *row;
  const ServicePane *p;
  const ServiceView *v;
  char escview[256];
  char escpane[256];
  char fields[1024];
  const char *op = "tab";
  const char *code = "";
  const char *focus = "";
  int count;
  int total = 0;
  int truncated = 0;
  int ok;
  int resp_ok;
  int seq = 0;

  if (!host_buffers_active(h) || !h->svc)
    return 0;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0 || index < 0) {
    printf("info buffers_activate ok=0 action=%s index=%d view= "
           "reason=no_selection count=%d source=%s\n",
           action ? action : "enter", index, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (index >= count)
    index = count - 1;
  h->buflist.selection = index;
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  row = &rows[index];
  if (h->buflist.compare_mode) {
    int cr;

    cr = host_compare_send_open(h, h->buflist.compare_a_view, row->view, 1,
                                source ? source : action);
    if (cr > 0) {
      host_special_dismiss_active(h, source, "activate");
      h->redraw_needed = 1;
      return 1;
    }
    host_buffers_picker_return(h, source, "activate");
    h->redraw_needed = 1;
    return cr == 0 ? 1 : 0;
  }
  if (row->pseudo) {
    printf("info buffers_activate ok=1 action=%s index=%d view=\"%s\" "
           "mode=%s pseudo=1 source=%s\n",
           action ? action : "enter", index, row->view, row->mode,
           source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    if (row->pseudo_activate)
      row->pseudo_activate(h);
    return 1;
  }
  if (json_escape_string(row->view, escview, sizeof(escview)) != 0) {
    printf("info buffers_activate ok=0 action=%s index=%d view= "
           "reason=escape_failed source=%s\n",
           action ? action : "enter", index, source ? source : "");
    fflush(stdout);
    return 0;
  }
  p = host_buffers_target_pane(h);
  v = service_client_view(h->svc);
  op = "focus";
  if (p && p->id && p->id[0] &&
      json_escape_string(p->id, escpane, sizeof(escpane)) == 0)
    snprintf(fields, sizeof(fields),
             "\"view\":\"%s\",\"pane\":\"%s\"", escview, escpane);
  else
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", escview);
  h->buflist.suppress_close = 1;
  ok = host_send_window_request(h, op, fields);
  resp_ok = ok && service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  h->buflist.suppress_close = 0;
  v = service_client_view(h->svc);
  if (v) {
    seq = v->seq;
    focus = v->focus ? v->focus : "";
  }
  printf("info buffers_activate ok=%d action=%s index=%d view=\"%s\" "
         "kind=%s mode=%s pane=%s op=%s response_ok=%d code=%s seq=%d "
         "focus=%s source=%s\n",
         resp_ok, action ? action : "enter", index, row->view, row->kind,
         row->mode, h->special.pane, op, resp_ok, code ? code : "", seq,
         focus, source ? source : "");
  fflush(stdout);
  if (resp_ok)
    host_special_dismiss_active(h, source, "activate");
  h->redraw_needed = 1;
  return resp_ok;
}


static void host_buffers_page(Host *h, int dir, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int step;
  int before;

  if (!host_buffers_active(h) || dir == 0)
    return;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0) {
    host_buffers_select_index(h, 0, dir > 0 ? "page-down" : "page-up",
                              source ? source : "key");
    return;
  }
  body = host_buffers_body_rows(h);
  if (body < 1)
    body = 1;
  step = body > 1 ? body - 1 : 1;
  before = h->buflist.scroll;
  (void)host_buffers_scroll_by(h, dir > 0 ? step : -step,
                               source ? source : "key");
  if (h->buflist.scroll == before)
    h->buflist.selection = dir > 0 ? count - 1 : 0;
  host_buffers_select_index(h, h->buflist.selection,
                            dir > 0 ? "page-down" : "page-up",
                            source ? source : "key");
}

int host_buffers_page_key(Host *h, const char *seq,
                                 const char *source) {
  int dir;

  if (!host_buffers_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  /* Todo 145: while the live filter is being edited (C-x b prompt or
   * Buffers `/` filter), Backspace edits the filter in host_buffers_key;
   * it must never fall through to the display page-up mapping. List-mode
   * Backspace (filter_edit=0) keeps the todo 125 page-up contract. */
  if (h->buflist.filter_edit &&
      (strcmp(seq, "Backspace") == 0 || strcmp(seq, "BS") == 0))
    return 0;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  host_buffers_page(h, dir, source ? source : "key");
  return 1;
}


int host_buffers_key(Host *h, const char *seq) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_buffers_active(h) || !seq)
    return 0;
  if (h->buflist.filter_edit) {
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      if (h->buflist.prompt_mode) {
        if (h->svc && h->special.active &&
            h->special.kind == HOST_SPECIAL_VIEW_BUFFERS) {
          if (h->buflist.compare_mode) {
            printf("info host_compare action=picker_cancel ok=1 source=key\n");
            fflush(stdout);
          }
          host_buffers_picker_return(h, "key", "close");
          return 1;
        }
        host_special_dismiss_active(h, "key", "close");
        return 1;
      }
      snprintf(h->buflist.filter, sizeof(h->buflist.filter), "%s",
               h->buflist.filter_before);
      h->buflist.filter_cursor = strlen(h->buflist.filter);
      h->buflist.filter_edit = 0;
      host_buffers_filter_changed(h, "cancel", "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      if (h->buflist.prompt_mode) {
        (void)host_buffers_activate_index(h, h->buflist.selection, "enter",
                                          "key");
        return 1;
      }
      h->buflist.filter_edit = 0;
      (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
      printf("info buffers_filter event=commit active=1 filter_len=%zu "
             "total=%d count=%d selection=%d scroll=%d truncated=%d "
             "source=key\n", strlen(h->buflist.filter), total, count,
             h->buflist.selection, h->buflist.scroll, truncated);
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    if (strcmp(seq, "Backspace") == 0 || strcmp(seq, "BS") == 0) {
      host_buffers_filter_backspace(h, "key");
      return 1;
    }
    if (strcmp(seq, "C-a") == 0) {
      h->buflist.filter_cursor = 0;
      h->redraw_needed = 1;
      return 1;
    }
    if (strcmp(seq, "C-e") == 0) {
      h->buflist.filter_cursor = strlen(h->buflist.filter);
      h->redraw_needed = 1;
      return 1;
    }
    if (strcmp(seq, "C-k") == 0) {
      size_t len = strlen(h->buflist.filter);
      size_t cur = h->buflist.filter_cursor;

      if (cur > len)
        cur = len;
      if (cur == 0) {
        h->buflist.filter[0] = '\0';
        h->buflist.filter_cursor = 0;
        host_buffers_filter_changed(h, "clear", "key");
        return 1;
      }
      if (cur < len) {
        h->buflist.filter[cur] = '\0';
        host_buffers_filter_changed(h, "edit", "key");
      }
      return 1;
    }
    if (h->buflist.prompt_mode) {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
          strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
        host_buffers_move(h, 1, "next", "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
          strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
        host_buffers_move(h, -1, "prev", "key");
        return 1;
      }
      if (host_buffers_page_key(h, seq, "key"))
        return 1;
      if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
        host_buffers_select_index(h, 0, "home", "key");
        return 1;
      }
      if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
        host_buffers_select_index(h, 0x7fffffff, "end", "key");
        return 1;
      }
      if (strcmp(seq, "g") == 0) {
        (void)host_buffers_refresh(h, "key");
        return 1;
      }
    }
    else {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0) {
        host_buffers_move(h, 1, "next", "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0) {
        host_buffers_move(h, -1, "prev", "key");
        return 1;
      }
    }
    if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
      host_buffers_filter_append(h, " ", "key");
      return 1;
    }
    if (strlen(seq) == 1) {
      unsigned char c = (unsigned char)seq[0];

      if (c >= 0x20 && c != 0x7f) {
        host_buffers_filter_append(h, seq, "key");
        return 1;
      }
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    /* Buffers mode inherits View bury: hide the list and bury the focused
     * buffer through the shared service ring. */
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_buffers_move(h, 1, "next", "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_buffers_move(h, -1, "prev", "key");
    return 1;
  }
  if (host_buffers_page_key(h, seq, "key"))
    return 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_buffers_page(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_buffers_page(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_buffers_select_index(h, 0, "home", "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_buffers_select_index(h, 0x7fffffff, "end", "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_buffers_activate_index(h, h->buflist.selection, "enter",
                                      "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_buffers_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "/") == 0) {
    snprintf(h->buflist.filter_before,
             sizeof(h->buflist.filter_before), "%s", h->buflist.filter);
    h->buflist.filter_cursor = strlen(h->buflist.filter);
    h->buflist.filter_edit = 1;
    host_buffers_filter_changed(h, "open", "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


int host_code_sessions_text(Host *h, const char *text) {
  if (!host_code_sessions_active(h))
    return 0;
  /* Real Wayland plain keyboard keys arrive through host_apply_text_input;
   * route single-character list keys (Space/q/c/t/d...) to the list key
   * handler so they behave like script key steps. */
  if (text && text[0] && !text[1])
    return host_code_sessions_key(h, text);
  return 1;
}

int host_buffers_text(Host *h, const char *text) {
  if (!host_buffers_active(h))
    return 0;
  if (h->buflist.filter_edit) {
    (void)host_buffers_filter_append(h, text, "key");
    return 1;
  }
  /* Real Wayland plain keyboard keys arrive through host_apply_text_input;
   * route single-character list keys (q/n/p/j/k/g/f/Space) to the list key
   * handler so they behave like script key steps. */
  if (text && text[0] && !text[1])
    return host_buffers_key(h, text);
  return 1;
}


int host_buffers_hit_at(Host *h, double lx, double ly,
                               int *out_index) {
  const ServiceView *v;
  const ServicePane *p;
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int s;
  int bx;
  int by;
  int x0;
  int x1;
  int y0;
  int y1;
  int has_tabs;
  int content_y0;
  int content_rows;
  int content_bottom;
  int row;
  int index;
  int count;
  int total = 0;
  int truncated = 0;

  if (out_index)
    *out_index = -1;
  if (!host_buffers_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  has_tabs = 0;
  (void)has_tabs;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  if (host_buffers_prompt_row(h)) {
    if (row == 0)
      return 1;
    row--;
  }
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  index = h->buflist.scroll + row;
  if (out_index && index >= 0 && index < count)
    *out_index = index;
  return 1;
}


int host_buffers_pointer_click(Host *h, double lx, double ly) {
  int index = -1;

  if (!host_buffers_active(h))
    return 0;
  if (!host_buffers_hit_at(h, lx, ly, &index))
    return 0;
  if (index >= 0)
    (void)host_buffers_activate_index(h, index, "click", "pointer");
  return 1;
}


int host_buffers_scroll_by(Host *h, int delta, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int max_scroll;
  int before;

  if (!host_buffers_active(h) || delta == 0)
    return 0;
  count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                               &truncated);
  if (count <= 0) {
    h->buflist.selection = 0;
    h->buflist.scroll = 0;
    return 0;
  }
  body = host_buffers_body_rows(h);
  max_scroll = count > body ? count - body : 0;
  before = h->buflist.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->buflist.scroll = (int)want;
  }
  if (h->buflist.selection < h->buflist.scroll)
    h->buflist.selection = h->buflist.scroll;
  if (h->buflist.selection >= h->buflist.scroll + body)
    h->buflist.selection = h->buflist.scroll + body - 1;
  if (h->buflist.selection < 0)
    h->buflist.selection = 0;
  if (h->buflist.selection >= count)
    h->buflist.selection = count - 1;
  if (h->svc && h->buflist.scroll != before)
    host_builtin_scroll_sync_ui(h, h->buflist.scroll, source);
  printf("info buffers_scroll action=scroll delta=%d total=%d count=%d "
         "scroll=%d old_scroll=%d selection=%d rows=%d moved=%d source=%s\n",
         delta, total, count, h->buflist.scroll, before,
         h->buflist.selection, body, h->buflist.scroll != before ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_BUFFERS);
  if (h->buflist.scroll != before)
    h->redraw_needed = 1;
  return h->buflist.scroll != before;
}


int host_buffers_fit_text(const char *src, int cols, char *out, size_t cap) {
  size_t len;
  size_t pos = 0;
  size_t used = 0;
  int width = 0;
  int budget;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!src)
    return 0;
  len = strlen(src);
  if (cols <= 0)
    return 0;
  width = display_width_segment(src, len, NULL);
  if (width <= cols) {
    snprintf(out, cap, "%s", src);
    return width;
  }
  width = 0;
  budget = cols - 1;
  if (budget < 0)
    budget = 0;
  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(src, len, pos, &cp, &valid);
    int cw;

    if (step == 0)
      break;
    if ((unsigned char)src[pos] == '\t')
      cw = TAB_WIDTH - (width % TAB_WIDTH);
    else
      cw = host_cp_display_width(cp, valid);
    if (width + cw > budget)
      break;
    if (used + step + 3 + 1 > cap)
      break;
    memcpy(out + used, src + pos, step);
    used += step;
    width += cw;
    pos += step;
  }
  memcpy(out + used, "\xe2\x80\xa6", 3);
  used += 3;
  out[used] = '\0';
  return width + 1;
}


void host_buffers_layout_columns(int avail_cols, int mode_max, int name_max,
                                 int path_max, int *gap_out, int *mode_out,
                                 int *name_out, int *path_out) {
  int gap;
  int mode_w;
  int name_w = 0;
  int path_w = 0;
  int rem;
  int cap;

  if (gap_out)
    *gap_out = 0;
  if (mode_out)
    *mode_out = 0;
  if (name_out)
    *name_out = 0;
  if (path_out)
    *path_out = 0;
  if (avail_cols <= 0)
    return;
  gap = avail_cols >= 20 ? 2 : (avail_cols >= 6 ? 1 : 0);
  if (mode_max < 1)
    mode_max = 1;
  if (name_max < 0)
    name_max = 0;
  if (path_max < 0)
    path_max = 0;
  cap = avail_cols / 3;
  if (cap < 1)
    cap = 1;
  mode_w = mode_max < cap ? mode_max : cap;
  rem = avail_cols - mode_w - 2 * gap;
  while (rem < 0 && gap > 0) {
    gap--;
    rem = avail_cols - mode_w - 2 * gap;
  }
  if (rem < 0)
    rem = 0;
  if (gap_out)
    *gap_out = gap;
  if (rem == 0) {
    if (mode_out)
      *mode_out = mode_w;
    return;
  }
  if (name_max + path_max <= rem) {
    name_w = name_max;
    path_w = rem - name_w;
  }
  else {
    int half = rem / 2;

    if (half < 1)
      half = 1;
    name_w = name_max < half ? name_max : half;
    if (name_w > rem)
      name_w = rem;
    path_w = rem - name_w;
    if (path_max < path_w && name_w < name_max) {
      int give = path_w - path_max;

      if (give > name_max - name_w)
        give = name_max - name_w;
      name_w += give;
      path_w -= give;
    }
  }
  if (mode_out)
    *mode_out = mode_w;
  if (name_out)
    *name_out = name_w;
  if (path_out)
    *path_out = path_w;
}


void host_buffers_draw_pane(Host *h, ShmBuffer *b,
                                   const ServicePane *p, int x0, int y0,
                                   int x1, int y1, int content_y0,
                                   int content_rows, int has_tabs,
                                   int focused) {
  const HostPalette *pal = host_palette(h);
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int s = h && h->scale > 0 ? h->scale : 1;
  int count;
  int total = 0;
  int truncated = 0;
  int content_bottom;
  int prompt_row;
  int list_y0;
  int list_rows;
  int list_bottom;
  int row;
  int i;
  int pad_x = 8 * s;
  int marker_cols = 2;
  int icon_cols = HOST_ML_ICON_COLS;
  int gap_cols = 1;
  int row_pad_y = 2 * s;
  int mode_cols = 0;
  int name_cols = 0;
  int path_cols = 0;
  int col_gap = 0;
  double cw = h && h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  double suffix_x = 0.0;

  if (!host_buffers_active(h) || !p || !b)
    return;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  prompt_row = host_buffers_prompt_row(h) && content_rows > 0 ? 1 : 0;
  list_y0 = content_y0 + prompt_row * h->line_h;
  list_rows = content_rows - prompt_row;
  if (list_rows < 0)
    list_rows = 0;
  list_bottom = list_y0 + list_rows * h->line_h;
  if (list_bottom > content_bottom)
    list_bottom = content_bottom;
  if (prompt_row) {
    HostColor fill = pal->prompt_bg;
    char prompt_text[HOST_BUFFERS_FILTER_CAP + 64];
    int label_cols;
    int filter_cols;
    double baseline = (double)content_y0 + (double)h->ascent_px;

    if (fill.r == pal->background.r && fill.g == pal->background.g &&
        fill.b == pal->background.b)
      fill = pal->status_bg;
    buf_fill_color(b, x0, content_y0, x1,
                   content_y0 + h->line_h < content_bottom
                       ? content_y0 + h->line_h : content_bottom,
                   fill);
    {
      char prompt_label[256];
      char ui_label[256];

      if (h->buflist.compare_mode) {
        snprintf(prompt_label, sizeof(prompt_label), "Compare %s with: ",
                 h->buflist.compare_a_name[0] ? h->buflist.compare_a_name
                                              : "buffer");
        snprintf(ui_label, sizeof(ui_label), "Compare %s with",
                 h->buflist.compare_a_name[0] ? h->buflist.compare_a_name
                                              : "buffer");
      } else {
        snprintf(prompt_label, sizeof(prompt_label), "Switch to Buffer: ");
        snprintf(ui_label, sizeof(ui_label), "Switch to Buffer");
      }
      host_ui_text_log(h, "buffers-prompt", ui_label);
      snprintf(prompt_text, sizeof(prompt_text), "%s%s", prompt_label,
               h->buflist.filter);
      draw_text_run(h, b, prompt_text, strlen(prompt_text),
                    (double)(x0 + 4 * s), baseline, x0, content_y0, x1,
                    content_y0 + h->line_h < content_bottom
                        ? content_y0 + h->line_h : content_bottom,
                    pal->text_emph, 0);
      label_cols = display_width_segment(prompt_label, strlen(prompt_label),
                                         NULL);
    }
    filter_cols = display_width_segment(h->buflist.filter,
                                        strlen(h->buflist.filter), NULL);
    {
      double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
      int cx = x0 + 4 * s + (int)llround((double)(label_cols + filter_cols) * cw);
      int cy0 = content_y0 + 2 * s;
      int cy1 = content_y0 + h->line_h - 2 * s;

      if (cx + 2 * s <= x1 && cy1 > cy0 && cy1 <= content_bottom)
        buf_fill_color(b, cx, cy0, cx + 2 * s, cy1, pal->cursor);
    }
  }
  if (count <= 0) {
    const char *msg = h->buflist.filter[0] ? "(no matching buffers)"
                                           : "(no buffers)";

    if (list_rows > 0)
      draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                    (double)list_y0 + (double)h->ascent_px, x0, list_y0,
                    x1, list_bottom, pal->text_dim, 0);
    return;
  }
  {
    int max_mode = 0;
    int max_name = 0;
    int max_path = 0;
    int avail_cols;

    for (i = 0; i < count; i++) {
      int mw = display_width_segment(rows[i].mode, strlen(rows[i].mode),
                                     NULL);
      int nw = display_width_segment(rows[i].name, strlen(rows[i].name),
                                     NULL);
      int pw = display_width_segment(rows[i].path, strlen(rows[i].path),
                                     NULL);

      if (mw > max_mode)
        max_mode = mw;
      if (nw > max_name)
        max_name = nw;
      if (pw > max_path)
        max_path = pw;
    }
    suffix_x = (double)(x0 + pad_x) +
               (double)(marker_cols + gap_cols + icon_cols +
                        gap_cols) * cw;
    avail_cols = (int)floor(((double)(x1 - pad_x) - suffix_x) / cw + 1e-6);
    if (avail_cols < 0)
      avail_cols = 0;
    host_buffers_layout_columns(avail_cols, max_mode, max_name, max_path,
                                &col_gap, &mode_cols, &name_cols, &path_cols);
  }
  for (row = 0; row < list_rows; row++) {
    int idx = h->buflist.scroll + row;
    int row_y = list_y0 + row * h->line_h;
    double baseline;
    HostColor fg;
    int icon_size = h->line_h - 4 * s;
    int icon_x;
    int text_x;
    int text_x1;

    if (idx < 0 || idx >= count)
      break;
    i = idx;
    text_x = x0 + pad_x;
    text_x1 = x1 - pad_x;
    if (text_x1 < text_x)
      text_x1 = text_x;
    if (i == h->buflist.selection)
      buf_fill_color(b, x0 + 4 * s, row_y + row_pad_y, x1 - 4 * s,
                     row_y + h->line_h - row_pad_y,
                     pal->overlay_selected_bg);
    fg = i == h->buflist.selection ? pal->text_emph : pal->text_primary;
    /* The internal view id stays in logs/selection/filter state, not in
     * the visible list: Bred marker icon (🌊 shell/output, 🤖 Code, blank for
     * other buffers), gap, mode icon, gap, then mode/name/path. The marker
     * slot is two cells wide so mode icons align on every row. */
    baseline = (double)row_y + (double)h->ascent_px;
    {
      const char *marker_text = rows[i].marker == '~' ? "\xf0\x9f\x8c\x8a"
                               : rows[i].marker == '@' ? "\xf0\x9f\xa4\x96"
                                                       : "  ";

      draw_text_run(h, b, marker_text, strlen(marker_text),
                    (double)text_x, baseline, text_x, list_y0, text_x1,
                    list_bottom, fg, 0);
    }
    if (icon_size < 6)
      icon_size = 6;
    if (icon_size > h->line_h - 2 * s)
      icon_size = h->line_h - 2 * s;
    icon_x = text_x +
             (int)llround((double)(marker_cols + gap_cols) * h->cell_w) +
             (int)llround(((double)icon_cols * h->cell_w -
                           (double)icon_size) / 2.0);
    if (rows[i].running && strcmp(rows[i].kind, "output") == 0) {
      /* Bred switch list shows 🌊 for running shell/compile buffers. */
      draw_text_run(h, b, "\xf0\x9f\x8c\x8a", 4,
                    (double)text_x +
                        (double)(marker_cols + gap_cols) * h->cell_w,
                    baseline, text_x, list_y0, text_x1, list_bottom, fg,
                    0);
    }
    else {
      host_draw_mode_icon(h, b, rows[i].icon_kind, rows[i].icon_name,
                          rows[i].icon_badge[0] ? rows[i].icon_badge : NULL,
                          icon_x, row_y + (h->line_h - icon_size) / 2,
                          icon_size, s, fg, text_x, list_y0, text_x1,
                          list_bottom);
    }
    {
      char fit[HOST_BUFFERS_PATH_CAP + 8];
      double cur_x = suffix_x;
      int cx0;
      int cx1;

      if (mode_cols > 0) {
        cx0 = (int)llround(cur_x);
        cx1 = (int)llround(cur_x + (double)mode_cols * cw);
        if (cx0 < text_x)
          cx0 = text_x;
        if (cx1 > text_x1)
          cx1 = text_x1;
        host_buffers_fit_text(rows[i].mode, mode_cols, fit, sizeof(fit));
        if (cx1 > cx0 && fit[0]) {
          if (h->view_search.active &&
              h->view_search.kind == HOST_VIEW_SEARCH_BUFFERS)
            host_view_search_draw_matches(h, b, fit, strlen(fit), i, 0, cur_x,
                                          row_y, 0, cx0, cx1);
          draw_text_run(h, b, fit, strlen(fit), cur_x, baseline, cx0,
                        list_y0, cx1, list_bottom, fg, 0);
        }
      }
      cur_x += (double)(mode_cols + col_gap) * cw;
      if (name_cols > 0) {
        cx0 = (int)llround(cur_x);
        cx1 = (int)llround(cur_x + (double)name_cols * cw);
        if (cx0 < text_x)
          cx0 = text_x;
        if (cx1 > text_x1)
          cx1 = text_x1;
        host_buffers_fit_text(rows[i].name, name_cols, fit, sizeof(fit));
        if (cx1 > cx0 && fit[0]) {
          if (h->view_search.active &&
              h->view_search.kind == HOST_VIEW_SEARCH_BUFFERS)
            host_view_search_draw_matches(h, b, fit, strlen(fit), i, 1, cur_x,
                                          row_y, 0, cx0, cx1);
          draw_text_run(h, b, fit, strlen(fit), cur_x, baseline, cx0,
                        list_y0, cx1, list_bottom, fg, 0);
        }
      }
      cur_x += (double)(name_cols + col_gap) * cw;
      if (path_cols > 0) {
        cx0 = (int)llround(cur_x);
        cx1 = (int)llround(cur_x + (double)path_cols * cw);
        if (cx0 < text_x)
          cx0 = text_x;
        if (cx1 > text_x1)
          cx1 = text_x1;
        host_buffers_fit_text(rows[i].path, path_cols, fit, sizeof(fit));
        if (cx1 > cx0 && fit[0]) {
          if (h->view_search.active &&
              h->view_search.kind == HOST_VIEW_SEARCH_BUFFERS)
            host_view_search_draw_matches(h, b, fit, strlen(fit), i, 2, cur_x,
                                          row_y, 0, cx0, cx1);
          draw_text_run(h, b, fit, strlen(fit), cur_x, baseline, cx0,
                        list_y0, cx1, list_bottom, fg, 0);
        }
      }
    }
    (void)icon_x;
  }
}


int host_buffers_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    (void)host_buffers_open(h, "script");
  }
  else if (strcmp(action, "prompt") == 0 ||
           strcmp(action, "switch") == 0) {
    (void)host_buffers_open_switch(h, "script");
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_BUFFERS, "script", "close");
    else
      host_buffers_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "list") == 0) {
    host_buffers_log_list(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_buffers_log_status(h, "script");
    host_buffers_log_items(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    host_buffers_move(h, strcmp(action, "next") == 0 ? 1 : -1, action,
                      "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    host_buffers_page(h, strcmp(action, "page-down") == 0 ? 1 : -1,
                      "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    host_buffers_select_index(h, 0, "home", "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    host_buffers_select_index(h, 0x7fffffff, "end", "script");
  }
  else if (strcmp(action, "select") == 0) {
    char *target = trim_script_rest(c);
    int found;

    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    if (!target[0]) {
      printf("info buffers_select ok=0 reason=empty_target source=script\n");
      fflush(stdout);
    }
    else {
      found = host_buffers_find_target(h, target);
      if (found >= 0)
        host_buffers_select_index(h, found, "select", "script");
      else {
        printf("info buffers_select ok=0 reason=not_found source=script\n");
        fflush(stdout);
      }
    }
  }
  else if (strcmp(action, "filter") == 0) {
    char *target = trim_script_rest(c);
    size_t n = strlen(target);

    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    if (n >= sizeof(h->buflist.filter))
      n = sizeof(h->buflist.filter) - 1;
    memcpy(h->buflist.filter, target, n);
    h->buflist.filter[n] = '\0';
    h->buflist.filter_cursor = n;
    h->buflist.filter_edit = h->buflist.prompt_mode ? 1 : 0;
    host_buffers_filter_changed(h, "script", "script");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    (void)host_buffers_refresh(h, "script");
  }
  else if (strcmp(action, "activate") == 0 ||
           strcmp(action, "enter") == 0 ||
           strcmp(action, "open-selected") == 0) {
    if (!host_buffers_active(h))
      (void)host_buffers_open(h, "script");
    (void)host_buffers_activate_index(h, h->buflist.selection, action,
                                      "script");
  }
  else if (strcmp(action, "bury") == 0) {
    HostCmdResult br = host_service_bury_action(h, "script");

    if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
      return -1;
  }
  else
    return -1;
  h->redraw_needed = 1;
  (void)host_buffers_scroll_by;
  return 0;
}


/* ---------- Attention overview buffer (builtin surface attention) ---------- */

int host_attention_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_ATTENTION;
}

static int host_attention_body_rows(Host *h) {
  const ServicePane *p = host_special_target_pane(h);
  int rows;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  if (rows < 1)
    rows = 1;
  return rows;
}

static void host_attention_item_key(const ServiceAttention *a, char *out,
                                    size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!a)
    return;
  snprintf(out, cap, "%s|%s", a->view ? a->view : "",
           a->row_id && a->row_id[0] ? a->row_id
                                     : (a->id ? a->id : ""));
}

#define HOST_ATTENTION_MAX_SESSIONS 128

static void host_attention_session_key(const ServiceSession *s, char *out,
                                       size_t cap) {
  if (!out || cap == 0)
    return;
  snprintf(out, cap, "s|%s", s && s->id ? s->id : "");
}

/* Live main Code sessions in this context (never closed Code Sessions
 * history), across all work dirs; live service sessions only. */
static int host_attention_session_eligible(const ServiceSession *s) {
  if (!s || !s->id || !s->id[0] || !s->view || !s->view[0])
    return 0;
  if (s->closed)
    return 0;
  if (s->parent_id && s->parent_id[0])
    return 0;
  if (s->lane_kind && s->lane_kind[0] && strcmp(s->lane_kind, "main") != 0)
    return 0;
  if (s->lane && s->lane[0] && strcmp(s->lane, "main") != 0)
    return 0;
  return 1;
}

/* Availability order: idle first, then completed/stopped/error, busy/running
 * last; deterministic title/id tie-break. */
static int host_attention_session_rank(const ServiceSession *s) {
  const char *st = s && s->status ? s->status : "";

  if (s && (s->running || s->prompt_active))
    return 4;
  if (strcmp(st, "idle") == 0 || !st[0])
    return 0;
  if (strcmp(st, "done") == 0 || strcmp(st, "completed") == 0)
    return 1;
  if (strcmp(st, "stopped") == 0)
    return 2;
  if (strcmp(st, "error") == 0 || strcmp(st, "failed") == 0)
    return 3;
  if (strcmp(st, "busy") == 0 || strcmp(st, "running") == 0)
    return 4;
  return 5;
}

static int host_attention_session_cmp(const ServiceSession *a,
                                      const ServiceSession *b) {
  int ra = host_attention_session_rank(a);
  int rb = host_attention_session_rank(b);
  const char *ta;
  const char *tb;
  int c;

  if (ra != rb)
    return ra < rb ? -1 : 1;
  ta = a && a->title ? a->title : (a && a->id ? a->id : "");
  tb = b && b->title ? b->title : (b && b->id ? b->id : "");
  c = strcasecmp(ta, tb);
  if (c != 0)
    return c;
  return strcmp(a && a->id ? a->id : "", b && b->id ? b->id : "");
}

static int host_attention_sessions_collect(const ServiceView *v,
                                           const ServiceSession **out,
                                           int cap) {
  int n = 0;
  int i;

  if (!v || !out || cap <= 0)
    return 0;
  for (i = 0; i < v->n_sessions && n < cap; i++) {
    const ServiceSession *s = &v->sessions[i];

    if (!host_attention_session_eligible(s))
      continue;
    {
      int j = n;

      while (j > 0 && host_attention_session_cmp(out[j - 1], s) > 0) {
        out[j] = out[j - 1];
        j--;
      }
      out[j] = s;
    }
    n++;
  }
  return n;
}

static int host_attention_display_rows(int n_att, int n_sess) {
  return n_att + n_sess + (n_sess > 0 ? 1 : 0);
}

/* Code Overview session rows use a real grid: fixed 2-cell state glyph,
 * computed title column, then a directory column starting at the same x for
 * every row. Directory cells reuse the modeline home-shortened tail-fit path
 * token/link rules, and carry a stable per-directory colour keyed by the
 * canonical work dir so sessions in different dirs are easy to tell apart. */
#define HOST_ATTENTION_TITLE_START_COL 3
#define HOST_ATTENTION_DIR_GAP_COLS 2
/* Structural floor only when a directory path is wider than the pane: the
 * content column normally takes all remaining width before the actual
 * directory column, rather than reserving a fixed fraction for dirs. */
#define HOST_ATTENTION_MIN_CONTENT_COLS 8

typedef struct {
  int ok;
  int pane_x0, pane_x1;
  int pad_px, right_px;
  int content_y0, line_h, scale;
  double cell_w;
  int avail_cols;
  int title_start_col, title_x, title_cols;
  int dir_start_col, dir_x, dir_cols, dir_w;
  int n_att, n_sess, display_rows;
} HostAttentionLayout;

typedef struct {
  int ok;
  char disp[1024];
  char abs[4096];
  int fit_cols;
  int seg_count;
  int seg_start[HOST_PATH_DIR_MAX_SEGS];
  int seg_width[HOST_PATH_DIR_MAX_SEGS];
  int seg_tok[HOST_PATH_DIR_MAX_SEGS];
} HostAttentionDir;

static const char *host_attention_session_display_title(
    const ServiceSession *s) {
  const char *title;

  if (!s)
    return "";
  title = s->title && s->title[0] ? s->title
          : (s->id ? s->id : "");
  if (strncmp(title, "Code: ", 6) == 0)
    title += 6;
  return title;
}

/* Stable per-directory colour keyed by the canonical directory path so
 * sessions in different work dirs are easy to tell apart. Reuses the lexical
 * palette classes, which are contrast-tuned for every theme. */
static HostColor host_attention_dir_color(const HostPalette *pal,
                                          const char *abs) {
  static const int classes[] = {
      SYN_COMMENT, SYN_KEYWORD, SYN_STRING,  SYN_NUMBER,
      SYN_TYPE,    SYN_FUNCTION, SYN_CONSTANT,
  };
  uint64_t h = host_path_dir_fingerprint(abs ? abs : "");
  unsigned mix = (unsigned)((h ^ (h >> 32)) & 0xffffffffu);
  size_t idx = (size_t)(mix % (sizeof(classes) / sizeof(classes[0])));

  return pal->syntax[classes[idx]];
}

/* Semantic attention-kind glyph colour. Keeps SYN_ERROR red reserved for
 * errors/attention and uses the same contrast-tuned palette classes as the
 * directory palette so every theme pack stays readable. */
static HostColor host_attention_kind_color(const HostPalette *pal,
                                           const char *kind,
                                           HostColor fallback) {
  if (!pal || !kind || !kind[0])
    return fallback;
  if (strcmp(kind, "permission") == 0)
    return pal->syntax[SYN_CONSTANT];
  if (strcmp(kind, "question") == 0)
    return pal->syntax[SYN_TYPE];
  if (strcmp(kind, "tool-error") == 0 || strcmp(kind, "error") == 0)
    return pal->syntax[SYN_ERROR];
  if (strcmp(kind, "ready") == 0)
    return pal->syntax[SYN_STRING];
  return fallback;
}

/* Resolve an attention row's owning Code view/session work dir (or a session
 * row's work dir) to a canonical absolute path. require_dir also checks that
 * the path is an existing directory; colour keying only needs the canonical
 * path so colours stay stable during a transient stat failure. */
static int host_attention_row_dir_abs(Host *h, const ServiceView *v,
                                      const ServiceSession *const *sess,
                                      int n_sess, const ServiceAttention *a,
                                      const ServiceSession *s, int require_dir,
                                      char *out, size_t cap) {
  const ServiceViewEntry *e;
  struct stat st;
  char raw[4096];
  char abs[4096];
  int i;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0)
    return 0;
  if (a && !v)
    return 0;
  raw[0] = '\0';
  if (a) {
    if (!a->view || !a->view[0])
      return 0;
    for (i = 0; i < n_sess; i++) {
      const ServiceSession *cs = sess[i];

      if (cs && cs->view && strcmp(cs->view, a->view) == 0 &&
          cs->work && cs->work[0]) {
        snprintf(raw, sizeof(raw), "%s", cs->work);
        break;
      }
    }
    if (!raw[0] && a->session && a->session[0]) {
      for (i = 0; i < n_sess; i++) {
        const ServiceSession *cs = sess[i];

        if (cs && cs->id && strcmp(cs->id, a->session) == 0 &&
            cs->work && cs->work[0]) {
          snprintf(raw, sizeof(raw), "%s", cs->work);
          break;
        }
      }
    }
    if (!raw[0]) {
      e = service_view_find_entry(v, a->view);
      if (e)
        (void)host_entry_current_dir(h, e, raw, sizeof(raw));
    }
  }
  else if (s) {
    if (s->work && s->work[0])
      snprintf(raw, sizeof(raw), "%s", s->work);
  }
  if (!raw[0])
    return 0;
  abs[0] = '\0';
  if (host_current_dir_abs(h, raw, abs, sizeof(abs)) != 0)
    return 0;
  if (abs[0] != '/' || host_file_path_has_control(abs) ||
      host_dir_header_target_reason(abs) != NULL)
    return 0;
  if (require_dir) {
    if (stat(abs, &st) != 0 || !S_ISDIR(st.st_mode))
      return 0;
  }
  if (strlen(abs) >= cap)
    return 0;
  snprintf(out, cap, "%s", abs);
  return 1;
}

static int host_attention_dir_short(const Host *h, const char *abs,
                                    char *out, size_t cap) {
  char shortp[4096];

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !abs || !abs[0] || !out || cap == 0)
    return 0;
  if (abs[0] != '/' || host_file_path_has_control(abs) ||
      host_dir_header_target_reason(abs) != NULL)
    return 0;
  host_path_short_home(abs, shortp, sizeof(shortp));
  host_path_dir_clean_text(shortp, out, cap);
  return out[0] ? 1 : 0;
}

static int host_attention_dir_prepare_abs(const Host *h, const char *abs,
                                          int dir_cols,
                                          HostAttentionDir *d) {
  if (!d)
    return 0;
  memset(d, 0, sizeof(*d));
  if (!h || !abs || !abs[0] || dir_cols <= 0)
    return 0;
  if (!host_attention_dir_short(h, abs, d->disp, sizeof(d->disp)))
    return 0;
  snprintf(d->abs, sizeof(d->abs), "%s", abs);
  (void)host_path_dir_segments(d->disp, dir_cols, &d->fit_cols,
                               d->seg_start, d->seg_width, d->seg_tok,
                               HOST_PATH_DIR_MAX_SEGS, &d->seg_count);
  d->ok = 1;
  return 1;
}

static int host_attention_session_dir_prepare(
    Host *h, const ServiceView *v, const ServiceSession *const *sess,
    int n_sess, const ServiceSession *s, int dir_cols,
    HostAttentionDir *d) {
  char abs[4096];

  if (d)
    memset(d, 0, sizeof(*d));
  if (!h || !s || dir_cols <= 0)
    return 0;
  if (!host_attention_row_dir_abs(h, v, sess, n_sess, NULL, s, 0, abs,
                                  sizeof(abs)))
    return 0;
  return host_attention_dir_prepare_abs(h, abs, dir_cols, d);
}

static void host_attention_layout_build(Host *h, const ServiceView *v,
                                        const ServiceSession *const *sess,
                                        int n_sess, int x0, int x1,
                                        int content_y0, int content_rows,
                                        HostAttentionLayout *lay) {
  int s;
  double cell_w;
  int max_dir_cols = 0;
  int budget, dir_cols, dir_start_col, title_cols;
  int i;

  (void)content_rows;
  if (!lay)
    return;
  memset(lay, 0, sizeof(*lay));
  if (!h || !v)
    return;
  s = h->scale > 0 ? h->scale : 1;
  cell_w = h->cell_w > 0.0 ? h->cell_w : 8.0;
  lay->ok = 1;
  lay->pane_x0 = x0;
  lay->pane_x1 = x1;
  lay->pad_px = x0 + 4 * s;
  lay->right_px = x1 - 2 * s;
  lay->content_y0 = content_y0;
  lay->line_h = h->line_h > 0 ? h->line_h : 1;
  lay->scale = s;
  lay->cell_w = cell_w;
  lay->avail_cols = (int)floor(((double)lay->right_px -
                                (double)lay->pad_px) / cell_w);
  if (lay->avail_cols < 1)
    lay->avail_cols = 1;
  lay->n_att = v->n_attention;
  lay->n_sess = n_sess;
  lay->display_rows = host_attention_display_rows(v->n_attention, n_sess);
  lay->title_start_col = HOST_ATTENTION_TITLE_START_COL;
  /* Size the directory column from the actual home-shortened dirs shown on
   * both attention and session rows; content/title takes all remaining pane
   * width instead of a fixed fraction. */
  for (i = 0; i < n_sess; i++) {
    char abs[4096];
    char disp[1024];
    int w;

    if (host_attention_row_dir_abs(h, v, sess, n_sess, NULL, sess[i], 0,
                                   abs, sizeof(abs)) &&
        host_attention_dir_short(h, abs, disp, sizeof(disp))) {
      w = display_width_segment(disp, strlen(disp), NULL);
      if (w > max_dir_cols)
        max_dir_cols = w;
    }
  }
  for (i = 0; i < v->n_attention; i++) {
    char abs[4096];
    char disp[1024];
    int w;

    if (host_attention_row_dir_abs(h, v, sess, n_sess,
                                   &v->attention[i], NULL, 0, abs,
                                   sizeof(abs)) &&
        host_attention_dir_short(h, abs, disp, sizeof(disp))) {
      w = display_width_segment(disp, strlen(disp), NULL);
      if (w > max_dir_cols)
        max_dir_cols = w;
    }
  }
  budget = lay->avail_cols - lay->title_start_col -
           HOST_ATTENTION_DIR_GAP_COLS;
  if (budget < 1)
    budget = 1;
  dir_cols = max_dir_cols;
  if (dir_cols > 0) {
    int dir_cap = budget - HOST_ATTENTION_MIN_CONTENT_COLS;

    if (dir_cap < 0)
      dir_cap = 0;
    if (dir_cols > dir_cap)
      dir_cols = dir_cap;
  }
  if (dir_cols < 0)
    dir_cols = 0;
  if (dir_cols > 0) {
    dir_start_col = lay->avail_cols - dir_cols;
    title_cols = dir_start_col - lay->title_start_col -
                 HOST_ATTENTION_DIR_GAP_COLS;
  }
  else {
    dir_start_col = lay->avail_cols;
    title_cols = lay->avail_cols - lay->title_start_col;
  }
  if (title_cols < 1)
    title_cols = 1;
  lay->title_cols = title_cols;
  lay->dir_start_col = dir_start_col;
  lay->dir_cols = dir_cols;
  lay->title_x = lay->pad_px + (int)llround((double)lay->title_start_col *
                                            cell_w);
  lay->dir_x = lay->pad_px + (int)llround((double)lay->dir_start_col *
                                           cell_w);
  lay->dir_w = dir_cols > 0
                   ? (int)llround((double)dir_cols * cell_w)
                   : 0;
}

static int host_attention_dir_segment_target(const HostAttentionDir *d,
                                             int seg, char *out,
                                             size_t cap) {
  if (out && cap > 0)
    out[0] = '\0';
  if (!d || !d->ok || seg < 0 || seg >= d->seg_count || !out || cap == 0)
    return 0;
  return host_path_dir_token_path(d->disp, d->abs, d->seg_tok[seg], out, cap);
}

static void host_attention_log_geometry(Host *h) {
  const ServiceView *v;
  const ServicePane *p;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_sess, s, x0, x1, y0, y1, content_y0, content_rows;
  HostAttentionLayout lay;
  int i;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  p = host_special_target_pane(h);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return;
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  host_attention_layout_build(h, v, sess, n_sess, x0, x1, content_y0,
                              content_rows, &lay);
  printf("info attention_buffer_layout pane=%s pane_x=%d pane_x1=%d "
         "content_y0=%d line_h=%d scale=%d cell_w=%.3f pad_x=%d "
         "avail_cols=%d title_x=%d title_start_col=%d title_cols=%d "
         "dir_x=%d dir_start_col=%d dir_cols=%d rows=%d\n",
         p->id && p->id[0] ? p->id : "-", lay.pane_x0, lay.pane_x1,
         lay.content_y0, lay.line_h, lay.scale, lay.cell_w, lay.pad_px,
         lay.avail_cols, lay.title_x, lay.title_start_col, lay.title_cols,
         lay.dir_x, lay.dir_start_col, lay.dir_cols, lay.display_rows);
  for (i = 0; i < v->n_attention; i++) {
    const ServiceAttention *a = &v->attention[i];
    const HostPalette *pal = host_palette(h);
    HostColor fallback = pal->text_primary;
    HostColor icon_color = host_attention_kind_color(pal, a->kind, fallback);
    HostColor title_color = fallback;
    char dir_abs[4096];
    int have_dir;
    uint64_t dir_hash = 0;

    dir_abs[0] = '\0';
    have_dir = host_attention_row_dir_abs(h, v, sess, n_sess, a, NULL, 0,
                                           dir_abs, sizeof(dir_abs));
    if (have_dir) {
      title_color = host_attention_dir_color(pal, dir_abs);
      dir_hash = host_path_dir_fingerprint(dir_abs);
    }
    printf("info attention_buffer_row row=%d index=%d kind=%s id=%s "
           "icon_color=%02x%02x%02x title_color=%02x%02x%02x "
           "title_source=%s dir_hash=%016llx\n",
           i, i, a->kind ? a->kind : "", a->id ? a->id : "",
           icon_color.r, icon_color.g, icon_color.b,
           title_color.r, title_color.g, title_color.b,
           have_dir ? "dir" : "text", (unsigned long long)dir_hash);
    if (have_dir && lay.dir_cols > 0 && lay.dir_w > 0) {
      HostAttentionDir d;
      HostColor dir_color;
      char dispbuf[1024];
      char fitbuf[1024];
      char fit[1024];

      if (host_attention_dir_prepare_abs(h, dir_abs, lay.dir_cols, &d)) {
        dir_color = host_attention_dir_color(pal, d.abs);
        dispbuf[0] = '\0';
        fitbuf[0] = '\0';
        fit[0] = '\0';
        (void)host_path_dir_fit_tail(d.disp, lay.dir_cols, fit,
                                     sizeof(fit));
        log_escape_text_limit(d.disp, dispbuf, sizeof(dispbuf), 500);
        log_escape_text_limit(fit, fitbuf, sizeof(fitbuf), 500);
        printf("info attention_buffer_row_dir row=%d index=%d kind=%s "
               "id=%s dir_x=%d dir_cols=%d segments=%d display=\"%s\" "
               "fit=\"%s\" target_hash=%016llx path_len=%zu "
               "color=%02x%02x%02x\n",
               i, i, a->kind ? a->kind : "", a->id ? a->id : "",
               lay.dir_x, lay.dir_cols, d.seg_count, dispbuf, fitbuf,
               (unsigned long long)host_path_dir_fingerprint(d.abs),
               strlen(d.abs), dir_color.r, dir_color.g, dir_color.b);
      }
    }
  }
  for (i = 0; i < n_sess; i++) {
    HostAttentionDir d;
    HostColor dir_color;
    char dispbuf[1024];
    char fitbuf[1024];
    char fit[1024];

    if (!host_attention_session_dir_prepare(h, v, sess, n_sess, sess[i],
                                            lay.dir_cols, &d))
      continue;
    dir_color = host_attention_dir_color(host_palette(h), d.abs);
    dispbuf[0] = '\0';
    fitbuf[0] = '\0';
    fit[0] = '\0';
    (void)host_path_dir_fit_tail(d.disp, lay.dir_cols, fit, sizeof(fit));
    log_escape_text_limit(d.disp, dispbuf, sizeof(dispbuf), 500);
    log_escape_text_limit(fit, fitbuf, sizeof(fitbuf), 500);
    printf("info attention_buffer_dir row=%d index=%d id=%s dir_x=%d "
           "dir_cols=%d segments=%d display=\"%s\" fit=\"%s\" "
           "target_hash=%016llx path_len=%zu color=%02x%02x%02x\n",
           lay.n_att + 1 + i, lay.n_att + i,
           sess[i]->id ? sess[i]->id : "", lay.dir_x, lay.dir_cols,
           d.seg_count, dispbuf, fitbuf,
           (unsigned long long)host_path_dir_fingerprint(d.abs),
           strlen(d.abs), dir_color.r, dir_color.g, dir_color.b);
  }
  fflush(stdout);
}

static int host_attention_selection_display_row(int n_att, int selection) {
  return selection < n_att ? selection : selection + 1;
}

static int host_attention_display_row_selection(int n_att, int n_sess,
                                                int row) {
  int sel;

  if (row < 0)
    return -1;
  if (row < n_att)
    return row;
  if (n_sess <= 0 || row == n_att)
    return -1;
  sel = n_att + (row - n_att - 1);
  return sel < n_att + n_sess ? sel : -1;
}

static void host_attention_sync_key(Host *h, const ServiceView *v) {
  const ServiceAttention *a;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_att;

  if (!h || !v) {
    if (h)
      h->attention.selected_key[0] = '\0';
    return;
  }
  n_att = v->n_attention;
  if (h->attention.selection < 0) {
    h->attention.selected_key[0] = '\0';
    return;
  }
  if (h->attention.selection < n_att) {
    a = &v->attention[h->attention.selection];
    host_attention_item_key(a, h->attention.selected_key,
                            sizeof(h->attention.selected_key));
    return;
  }
  {
    int n_sess = host_attention_sessions_collect(v, sess,
                                                HOST_ATTENTION_MAX_SESSIONS);
    int si = h->attention.selection - n_att;

    if (si >= 0 && si < n_sess)
      host_attention_session_key(sess[si], h->attention.selected_key,
                                 sizeof(h->attention.selected_key));
    else
      h->attention.selected_key[0] = '\0';
  }
}

/* Clamp scroll/selection against the live attention list + live main-session
 * section and the focused pane's content rows; reconcile the selection by
 * stable item key across live updates. Returns total selectable rows. */
static int host_attention_clamp(Host *h, int *body_out) {
  const ServiceView *v;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_att;
  int n_sess;
  int count;
  int display_rows;
  int body;
  int max_scroll;
  int found = -1;
  int i;
  char key[HOST_ATTENTION_SELECTED_CAP];

  if (!h)
    return 0;
  v = h->svc ? service_client_view(h->svc) : NULL;
  n_att = v ? v->n_attention : 0;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  display_rows = host_attention_display_rows(n_att, n_sess);
  body = host_attention_body_rows(h);
  if (body < 1)
    body = 1;
  if (count <= 0) {
    h->attention.selection = 0;
    h->attention.scroll = 0;
    h->attention.selected_key[0] = '\0';
    if (body_out)
      *body_out = body;
    return 0;
  }
  if (h->attention.selected_key[0]) {
    for (i = 0; i < n_att; i++) {
      host_attention_item_key(&v->attention[i], key, sizeof(key));
      if (strcmp(key, h->attention.selected_key) == 0) {
        found = i;
        break;
      }
    }
    if (found < 0) {
      for (i = 0; i < n_sess; i++) {
        host_attention_session_key(sess[i], key, sizeof(key));
        if (strcmp(key, h->attention.selected_key) == 0) {
          found = n_att + i;
          break;
        }
      }
    }
  }
  if (found >= 0)
    h->attention.selection = found;
  else if (h->attention.selection < 0)
    h->attention.selection = 0;
  else if (h->attention.selection >= count)
    h->attention.selection = count - 1;
  max_scroll = display_rows > body ? display_rows - body : 0;
  if (h->attention.scroll < 0)
    h->attention.scroll = 0;
  if (h->attention.scroll > max_scroll)
    h->attention.scroll = max_scroll;
  if (h->attention.selection < 0)
    h->attention.selection = 0;
  if (h->attention.selection >= count)
    h->attention.selection = count - 1;
  host_attention_sync_key(h, v);
  if (body_out)
    *body_out = body;
  return count;
}

static void host_attention_reveal(Host *h, int body) {
  const ServiceView *v;
  int count;
  int n_att;
  int n_sess;
  int display_rows;
  int max_scroll;
  int before;
  int sel_row;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  count = host_attention_clamp(h, &body);
  if (count <= 0)
    return;
  n_att = v ? v->n_attention : 0;
  n_sess = count - n_att;
  display_rows = host_attention_display_rows(n_att, n_sess);
  max_scroll = display_rows > body ? display_rows - body : 0;
  sel_row = host_attention_selection_display_row(n_att,
                                                 h->attention.selection);
  before = h->attention.scroll;
  if (sel_row < h->attention.scroll)
    h->attention.scroll = sel_row;
  if (sel_row >= h->attention.scroll + body)
    h->attention.scroll = sel_row - body + 1;
  if (h->attention.scroll < 0)
    h->attention.scroll = 0;
  if (h->attention.scroll > max_scroll)
    h->attention.scroll = max_scroll;
  if (h->svc && h->attention.scroll != before)
    host_builtin_scroll_sync_ui(h, h->attention.scroll, "attention");
  (void)v;
}

void host_attention_status_text(Host *h, char *out, size_t cap, int log_safe) {
  const ServiceView *v;
  int n = 0;

  (void)log_safe;
  if (!h || !out || cap == 0)
    return;
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v)
    n = v->n_attention;
  if (n <= 0)
    snprintf(out, cap, "%s", "Code Overview");
  else if (n == 1)
    snprintf(out, cap, "%s", "Code Overview: 1 pending");
  else
    snprintf(out, cap, "Code Overview: %d pending", n);
}

static void host_attention_log_list(Host *h, const char *source) {
  const ServiceView *v;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_att;
  int n_sess;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  n_att = v->n_attention;
  for (int i = 0; i < n_att; i++) {
    const ServiceAttention *a = &v->attention[i];
    printf("info attention_buffer_item index=%d kind=%s id=%s view=%s "
           "title_len=%zu selected=%d\n",
           i, a->kind ? a->kind : "", a->id ? a->id : "",
           a->view ? a->view : "",
           a->title ? strlen(a->title) : (size_t)0,
           i == h->attention.selection ? 1 : 0);
  }
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  for (int i = 0; i < n_sess; i++) {
    const ServiceSession *s = sess[i];
    printf("info attention_buffer_session order=%d index=%d id=%s status=%s "
           "work=%s title_len=%zu rank=%d selected=%d\n",
           i, n_att + i, s->id ? s->id : "",
           s->status ? s->status : "", s->work ? s->work : "",
           s->title ? strlen(s->title) : (size_t)0,
           host_attention_session_rank(s),
           n_att + i == h->attention.selection ? 1 : 0);
  }
  fflush(stdout);
  (void)source;
}

void host_attention_log_status(Host *h, const char *source) {
  const ServiceView *v;
  const ServiceAttention *a = NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  const ServiceSession *s = NULL;
  int body = 1;
  int count;
  int n_att;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  count = host_attention_clamp(h, &body);
  n_att = v ? v->n_attention : 0;
  if (v && count > 0 && h->attention.selection >= 0 &&
      h->attention.selection < count) {
    if (h->attention.selection < n_att) {
      a = &v->attention[h->attention.selection];
    }
    else {
      int n_sess = host_attention_sessions_collect(v, sess,
                                                   HOST_ATTENTION_MAX_SESSIONS);

      if (h->attention.selection - n_att < n_sess)
        s = sess[h->attention.selection - n_att];
    }
  }
  printf("info attention_buffer_status active=%d pane=%s total=%d selection=%d "
         "scroll=%d rows=%d selected_id=%s selected_kind=%s source=%s\n",
         host_attention_active(h) ? 1 : 0,
         host_attention_active(h) && h->special.pane[0] ? h->special.pane : "-",
         n_att, h->attention.selection, h->attention.scroll, body,
         a && a->id ? a->id : (s && s->id ? s->id : ""),
         a && a->kind ? a->kind : (s ? "session" : ""),
         source ? source : "");
  fflush(stdout);
  host_attention_log_geometry(h);
}

int host_attention_open(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  int was;
  int body = 1;
  int count;

  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  v = service_client_view(h->svc);
  p = v ? service_active_pane(v) : NULL;
  if (!p || !p->id || !p->id[0]) {
    printf("info attention_buffer_open ok=0 active=0 reason=no_pane "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  was = host_special_builtin_live(h, HOST_SPECIAL_VIEW_ATTENTION);
  if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_ATTENTION, source, "open",
                            0)) {
    printf("info attention_buffer_open ok=0 active=0 reason=service_error "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (!was) {
    h->attention.selection = 0;
    h->attention.scroll = 0;
    h->attention.selected_key[0] = '\0';
  }
  host_special_sync_ui(h);
  count = host_attention_clamp(h, &body);
  (void)count;
  host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_ATTENTION);
  v = service_client_view(h->svc);
  printf("info attention_buffer_open ok=1 active=1 pane=%s total=%d "
         "selection=%d scroll=%d reused=%d source=%s\n",
         h->special.pane[0] ? h->special.pane : "-",
         v ? v->n_attention : 0, h->attention.selection, h->attention.scroll,
         was ? 1 : 0, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_attention_refresh(Host *h, const char *source) {
  const ServiceView *v;
  int body = 1;
  int count;

  if (!host_attention_active(h))
    return 0;
  count = host_attention_clamp(h, &body);
  host_attention_reveal(h, body);
  count = host_attention_clamp(h, &body);
  (void)count;
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_ATTENTION);
  v = h->svc ? service_client_view(h->svc) : NULL;
  printf("info attention_buffer_refresh ok=1 total=%d selection=%d scroll=%d "
         "rows=%d source=%s\n",
         v ? v->n_attention : 0, h->attention.selection, h->attention.scroll,
         body, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

static void host_attention_select_index(Host *h, int index,
                                        const char *action,
                                        const char *source) {
  const ServiceView *v;
  const ServiceAttention *a = NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  const ServiceSession *s = NULL;
  int body = 1;
  int count;
  int n_att;
  int n_sess;
  int sel;

  if (!host_attention_active(h) || !h->svc)
    return;
  v = service_client_view(h->svc);
  n_att = v ? v->n_attention : 0;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  if (count > 0) {
    if (index < 0)
      index = 0;
    if (index >= count)
      index = count - 1;
    h->attention.selection = index;
    host_attention_sync_key(h, v);
  }
  else {
    h->attention.selection = 0;
    h->attention.selected_key[0] = '\0';
  }
  host_attention_clamp(h, &body);
  host_attention_reveal(h, body);
  sel = h->attention.selection;
  /* reveal may have sent a builtin selection/scroll request and refreshed
   * the service view; re-read the current view before reading item/session
   * pointers for the log. */
  v = service_client_view(h->svc);
  n_att = v ? v->n_attention : 0;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  if (v && count > 0 && sel >= 0 && sel < count) {
    if (sel < n_att)
      a = &v->attention[sel];
    else if (sel - n_att < n_sess)
      s = sess[sel - n_att];
  }
  printf("info attention_buffer_select index=%d id=%s kind=%s count=%d "
         "action=%s source=%s\n",
         sel, a && a->id ? a->id : (s && s->id ? s->id : ""),
         a && a->kind ? a->kind : (s ? "session" : ""), n_att,
         action ? action : "select", source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_ATTENTION);
  h->redraw_needed = 1;
}

static void host_attention_move(Host *h, int delta, const char *action,
                                const char *source) {
  int body = 1;
  int count;

  if (!host_attention_active(h))
    return;
  count = host_attention_clamp(h, &body);
  if (count <= 0) {
    host_attention_select_index(h, 0, action, source);
    return;
  }
  host_attention_select_index(h, h->attention.selection + delta, action,
                              source);
}

static int host_attention_activate_selected(Host *h, const char *source) {
  const ServiceView *v;
  const ServiceAttention *a = NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  const ServiceSession *s = NULL;
  int body = 1;
  int count;
  int n_att;
  int n_sess;
  int index;
  int ok;
  const char *code = "";
  char kind[128] = "";
  char id[256] = "";
  char view[128] = "";
  size_t title_len = 0;

  if (!host_attention_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  count = host_attention_clamp(h, &body);
  n_att = v ? v->n_attention : 0;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  index = h->attention.selection;
  if (v && count > 0 && index >= 0 && index < count) {
    if (index < n_att)
      a = &v->attention[index];
    else if (index - n_att < n_sess)
      s = sess[index - n_att];
  }
  if (a) {
    snprintf(kind, sizeof(kind), "%s", a->kind ? a->kind : "");
    snprintf(id, sizeof(id), "%s", a->id ? a->id : "");
    snprintf(view, sizeof(view), "%s", a->view ? a->view : "");
    title_len = a->title ? strlen(a->title) : (size_t)0;
    ok = host_attention_focus_index(h, index, source);
  }
  else if (s) {
    snprintf(kind, sizeof(kind), "%s", "session");
    snprintf(id, sizeof(id), "%s", s->id ? s->id : "");
    snprintf(view, sizeof(view), "%s", s->view ? s->view : "");
    title_len = s->title ? strlen(s->title) : (size_t)0;
    ok = host_session_select(h, s->id, "code-overview");
    if (!ok)
      host_yell(h, "service", "Session changed; no action taken");
  }
  else if (count <= 0) {
    ok = host_attention_focus_index(h, index, source);
  }
  else {
    ok = 0;
  }
  if (!ok) {
    if (count <= 0)
      code = "no_attention";
    else if (s)
      code = "session_not_found";
    else {
      const char *sc = service_client_last_code(h->svc);

      code = sc && sc[0] ? sc : "service_error";
    }
  }
  printf("info attention_buffer_activate index=%d kind=%s id=%s title_len=%zu "
         "view=%s ok=%d code=%s source=%s\n",
         index, kind, id, title_len, view, ok, code,
         source && source[0] ? source : "key");
  fflush(stdout);
  if (ok)
    h->redraw_needed = 1;
  return ok;
}

int host_attention_scroll_by(Host *h, int delta, const char *source) {
  const ServiceView *v;
  int body = 1;
  int count;
  int n_att;
  int n_sess;
  int display_rows;
  int max_scroll;
  int before;
  int sel;
  int sel_row;

  if (!host_attention_active(h) || delta == 0)
    return 0;
  count = host_attention_clamp(h, &body);
  if (count <= 0)
    return 0;
  v = h->svc ? service_client_view(h->svc) : NULL;
  n_att = v ? v->n_attention : 0;
  n_sess = count - n_att;
  display_rows = host_attention_display_rows(n_att, n_sess);
  max_scroll = display_rows > body ? display_rows - body : 0;
  before = h->attention.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->attention.scroll = (int)want;
  }
  sel = h->attention.selection;
  sel_row = host_attention_selection_display_row(n_att, sel);
  if (sel_row < h->attention.scroll) {
    int i;

    for (i = 0; i < count; i++) {
      int r = host_attention_selection_display_row(n_att, i);

      if (r >= h->attention.scroll) {
        sel = i;
        break;
      }
    }
  }
  else if (sel_row >= h->attention.scroll + body) {
    int i;

    for (i = 0; i < count; i++) {
      int r = host_attention_selection_display_row(n_att, i);

      if (r >= h->attention.scroll && r < h->attention.scroll + body)
        sel = i;
    }
  }
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->attention.selection = sel;
  if (h->svc)
    host_attention_sync_key(h, service_client_view(h->svc));
  if (h->svc && h->attention.scroll != before)
    host_builtin_scroll_sync_ui(h, h->attention.scroll, source);
  printf("info attention_buffer_scroll delta=%d total=%d scroll=%d "
         "old_scroll=%d selection=%d rows=%d moved=%d source=%s\n",
         delta, n_att, h->attention.scroll, before, h->attention.selection,
         body, h->attention.scroll != before ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_ATTENTION);
  if (h->attention.scroll != before)
    h->redraw_needed = 1;
  return h->attention.scroll != before;
}

static void host_attention_page(Host *h, int dir, const char *source) {
  int count = 0;
  int body;
  int step;
  int before;

  if (!host_attention_active(h) || dir == 0)
    return;
  body = host_attention_body_rows(h);
  if (body < 1)
    body = 1;
  step = body > 1 ? body - 1 : 1;
  before = h->attention.scroll;
  (void)host_attention_scroll_by(h, dir > 0 ? step : -step,
                                 source ? source : "key");
  if (h->attention.scroll == before) {
    count = host_attention_clamp(h, NULL);
    if (count > 0)
      h->attention.selection = dir > 0 ? count - 1 : 0;
  }
  host_attention_select_index(h, h->attention.selection,
                              dir > 0 ? "page-down" : "page-up",
                              source ? source : "key");
}

int host_attention_page_key(Host *h, const char *seq, const char *source) {
  int dir;

  if (!host_attention_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  host_attention_page(h, dir, source ? source : "key");
  return 1;
}

/* Resolve the Code buffer owned by the currently selected Code Overview row:
 * a live main-session row or an attention row (both carry the owning Code
 * view id). Returns 1 with sanitized buffer label + view target. */
static int host_attention_selected_buffer(Host *h, char *view, size_t view_cap,
                                          char *label, size_t label_cap,
                                          char *row_kind, size_t row_kind_cap,
                                          char *row_id, size_t row_id_cap) {
  const ServiceView *v;
  const ServiceAttention *a = NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  const ServiceSession *s = NULL;
  const ServiceViewEntry *e;
  const char *raw = "";
  int n_att;
  int n_sess;
  int count;
  int index;

  if (view && view_cap)
    view[0] = '\0';
  if (label && label_cap)
    label[0] = '\0';
  if (row_kind && row_kind_cap)
    row_kind[0] = '\0';
  if (row_id && row_id_cap)
    row_id[0] = '\0';
  if (!h || !h->svc || !view || !label || !row_kind || !row_id)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  host_attention_clamp(h, NULL);
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  index = h->attention.selection;
  if (count <= 0 || index < 0 || index >= count)
    return 0;
  if (index < n_att) {
    a = &v->attention[index];
    if (!a->view || !a->view[0])
      return 0;
    snprintf(view, view_cap, "%s", a->view);
    snprintf(row_kind, row_kind_cap, "%s",
             a->kind && a->kind[0] ? a->kind : "attention");
    snprintf(row_id, row_id_cap, "%s", a->id ? a->id : "");
    e = service_view_find_entry(v, view);
    if (e && e->title && e->title[0])
      raw = e->title;
    else if (e && e->buffer_name && e->buffer_name[0])
      raw = e->buffer_name;
    else if (a->title && a->title[0])
      raw = a->title;
    else
      raw = view;
  }
  else {
    s = sess[index - n_att];
    if (!s || !s->view || !s->view[0])
      return 0;
    snprintf(view, view_cap, "%s", s->view);
    snprintf(row_kind, row_kind_cap, "%s", "session");
    snprintf(row_id, row_id_cap, "%s", s->id ? s->id : "");
    e = service_view_find_entry(v, view);
    if (e && e->title && e->title[0])
      raw = e->title;
    else if (s->title && s->title[0])
      raw = s->title;
    else
      raw = view;
  }
  host_close_buffer_safe_target(raw, label, label_cap);
  return 1;
}

/* Resolve the work directory of the currently selected Code Overview row:
 * a session row's work dir, or an attention row's owning Code view/session
 * dir. Returns 1 only for an existing absolute directory; otherwise callers
 * keep the prior inherited-dir fallback. */
static int host_attention_selected_dir(Host *h, char *out, size_t cap) {
  const ServiceView *v;
  const ServiceAttention *a = NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  const ServiceSession *s = NULL;
  int n_att;
  int n_sess;
  int count;
  int index;

  if (out && cap)
    out[0] = '\0';
  if (!h || !h->svc || !out || cap == 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  host_attention_clamp(h, NULL);
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  index = h->attention.selection;
  if (count <= 0 || index < 0 || index >= count)
    return 0;
  if (index < n_att)
    a = &v->attention[index];
  else
    s = sess[index - n_att];
  return host_attention_row_dir_abs(h, v, sess, n_sess, a, s, 1, out, cap);
}

int host_attention_key(Host *h, const char *seq) {
  if (!host_attention_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "d") == 0) {
    char view[160];
    char label[256];
    char row_kind[128];
    char row_id[256];

    if (!host_attention_selected_buffer(h, view, sizeof(view), label,
                                        sizeof(label), row_kind,
                                        sizeof(row_kind), row_id,
                                        sizeof(row_id))) {
      printf("info attention_buffer_close_confirm "
             "kind=code-overview-close-confirm ok=0 reason=no_selection "
             "source=key\n");
      fflush(stdout);
      host_yell(h, "attention", "No Code buffer selected");
      return 1;
    }
    host_prompt_open(h, "code-overview-close-confirm", label, "", "", "");
    snprintf(h->host_prompt_target_view,
             sizeof(h->host_prompt_target_view), "%s", view);
    printf("info attention_buffer_close_confirm "
           "kind=code-overview-close-confirm row_kind=%s id=%s view=%s ok=1 "
           "source=key\n",
           row_kind, row_id, view);
    fflush(stdout);
    return 1;
  }
  if (strcmp(seq, "N") == 0) {
    char dir[4096];
    char dirlog[4200];
    int ok;

    dir[0] = '\0';
    (void)host_attention_selected_dir(h, dir, sizeof(dir));
    ok = host_open_code_new_prompt_in(h, "key", "",
                                          dir[0] ? dir : NULL);
    dirlog[0] = '\0';
    log_escape_text_limit(dir, dirlog, sizeof(dirlog), 4000);
    printf("info attention_code_new ok=%d dir=\"%s\" source=key\n", ok,
           dirlog);
    fflush(stdout);
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_attention_move(h, 1, "next", "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_attention_move(h, -1, "prev", "key");
    return 1;
  }
  if (host_attention_page_key(h, seq, "key"))
    return 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_attention_page(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_attention_page(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_attention_select_index(h, 0, "home", "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_attention_select_index(h, 0x7fffffff, "end", "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_attention_activate_selected(h, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_attention_refresh(h, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

static int host_attention_dir_hit_row_at(Host *h, double lx, double ly,
                                         int *out_row_kind,
                                         int *out_row_index, int *out_seg,
                                         int *out_in_dir, char *out_target,
                                         size_t out_cap) {
  const ServiceView *v;
  const ServicePane *p;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  HostAttentionLayout lay;
  HostAttentionDir d;
  const ServiceAttention *a = NULL;
  int s, bx, by, x0, x1, y0, y1;
  int content_y0, content_rows, content_bottom;
  int row, body = 1;
  int n_att, n_sess, display_rows, display_index;
  int row_kind = -1, row_index = -1;
  int i;
  double dir_x, dir_w;

  if (out_row_kind)
    *out_row_kind = -1;
  if (out_row_index)
    *out_row_index = -1;
  if (out_seg)
    *out_seg = -1;
  if (out_in_dir)
    *out_in_dir = 0;
  if (out_target && out_cap > 0)
    out_target[0] = '\0';
  if (!host_attention_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  (void)host_attention_clamp(h, &body);
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  display_rows = host_attention_display_rows(n_att, n_sess);
  display_index = h->attention.scroll + row;
  if (display_index < 0 || display_index >= display_rows)
    return 0;
  if (display_index < n_att) {
    row_kind = 0;
    row_index = display_index;
    a = &v->attention[row_index];
  }
  else if (display_index == n_att) {
    return 0; /* Sessions heading is not a directory row. */
  }
  else {
    row_index = display_index - n_att - 1;
    if (row_index < 0 || row_index >= n_sess)
      return 0;
    row_kind = 1;
  }
  host_attention_layout_build(h, v, sess, n_sess, x0, x1, content_y0,
                              content_rows, &lay);
  if (!lay.ok || lay.dir_cols <= 0 || lay.dir_w <= 0)
    return 0;
  dir_x = (double)lay.dir_x;
  dir_w = (double)lay.dir_w;
  if ((double)bx < dir_x || (double)bx >= dir_x + dir_w ||
      by < content_y0 + row * h->line_h ||
      by >= content_y0 + (row + 1) * h->line_h)
    return 0;
  if (row_kind == 0) {
    char abs[4096];

    if (!host_attention_row_dir_abs(h, v, sess, n_sess, a, NULL, 0, abs,
                                    sizeof(abs)))
      return 0;
    if (!host_attention_dir_prepare_abs(h, abs, lay.dir_cols, &d))
      return 0;
  }
  else if (!host_attention_session_dir_prepare(h, v, sess, n_sess,
                                               sess[row_index],
                                               lay.dir_cols, &d)) {
    return 0;
  }
  if (out_in_dir)
    *out_in_dir = 1;
  if (out_row_kind)
    *out_row_kind = row_kind;
  if (out_row_index)
    *out_row_index = row_index;
  {
    int col = (int)floor(((double)bx - dir_x) / lay.cell_w);

    for (i = 0; i < d.seg_count; i++) {
      if (col >= d.seg_start[i] &&
          col < d.seg_start[i] + d.seg_width[i]) {
        if (out_seg)
          *out_seg = i;
        if (out_target && out_cap > 0)
          (void)host_attention_dir_segment_target(&d, i, out_target,
                                                 out_cap);
        return 1;
      }
    }
  }
  return 1; /* Separator/ellipsis inside the dir cell: non-link text. */
}

int host_attention_dir_hit_at(Host *h, double lx, double ly,
                              int *out_session_index, int *out_seg,
                              int *out_in_dir, char *out_target,
                              size_t out_cap) {
  int row_kind = -1;
  int row_index = -1;

  if (out_session_index)
    *out_session_index = -1;
  if (!host_attention_dir_hit_row_at(h, lx, ly, &row_kind, &row_index,
                                     out_seg, out_in_dir, out_target,
                                     out_cap))
    return 0;
  if (out_session_index && row_kind == 1)
    *out_session_index = row_index;
  return 1;
}

int host_attention_dir_pointer_redraw(const Host *h, double lx, double ly) {
  int kind = -1;
  int idx = -1;
  int seg = -1;
  int in_dir = 0;

  if (!h || !host_attention_active(h))
    return 0;
  (void)host_attention_dir_hit_row_at((Host *)h, lx, ly, &kind, &idx, &seg,
                                      &in_dir, NULL, 0);
  return in_dir;
}

int host_attention_hit_at(Host *h, double lx, double ly, int *out_index) {
  const ServiceView *v;
  const ServicePane *p;
  int s;
  int bx;
  int by;
  int x0;
  int x1;
  int y0;
  int y1;
  int content_y0;
  int content_rows;
  int content_bottom;
  int row;
  int count;
  int n_att;
  int n_sess;
  int body = 1;
  int display_index;
  int display_rows;
  int index;

  if (out_index)
    *out_index = -1;
  if (!host_attention_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  count = host_attention_clamp(h, &body);
  n_att = v->n_attention;
  n_sess = count - n_att;
  display_rows = host_attention_display_rows(n_att, n_sess);
  display_index = h->attention.scroll + row;
  if (display_index < 0 || display_index >= display_rows)
    return 0;
  if (display_index == n_att && n_sess > 0)
    return 0; /* Sessions heading is not a clickable row. */
  index = host_attention_display_row_selection(n_att, n_sess, display_index);
  if (index < 0 || index >= count)
    return 0;
  if (out_index)
    *out_index = index;
  return 1;
}

int host_attention_pointer_click(Host *h, double lx, double ly) {
  int index = -1;
  int row_kind = -1;
  int row_index = -1;
  int seg = -1;
  int in_dir = 0;
  char target[4096];

  if (!host_attention_active(h))
    return 0;
  if (host_attention_dir_hit_row_at(h, lx, ly, &row_kind, &row_index, &seg,
                                    &in_dir, target, sizeof(target))) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
    char sidbuf[160];
    char ridbuf[260];
    const char *sid = "-";
    const char *rid = "";
    int n_sess;

    sidbuf[0] = '\0';
    ridbuf[0] = '\0';
    n_sess = v ? host_attention_sessions_collect(v, sess,
                                                 HOST_ATTENTION_MAX_SESSIONS)
               : 0;
    if (row_kind == 1 && row_index >= 0 && row_index < n_sess &&
        sess[row_index] && sess[row_index]->id && sess[row_index]->id[0]) {
      snprintf(sidbuf, sizeof(sidbuf), "%s", sess[row_index]->id);
      sid = sidbuf;
    }
    else if (row_kind == 0 && v && row_index >= 0 &&
             row_index < v->n_attention) {
      const ServiceAttention *a = &v->attention[row_index];

      snprintf(ridbuf, sizeof(ridbuf), "%s",
               a->id && a->id[0] ? a->id
                                 : (a->row_id ? a->row_id : ""));
      rid = ridbuf;
    }
    if (in_dir && seg < 0) {
      if (row_kind == 0)
        printf("info attention_dir_click action=none source=pointer "
               "session=- row_kind=attention row_id=%s segment=-1 "
               "reason=no_segment\n", rid);
      else
        printf("info attention_dir_click action=none source=pointer "
               "session=%s segment=-1 reason=no_segment\n", sid);
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    if (seg >= 0) {
      char esc[8200];
      char fields[8600];
      const char *reason = NULL;
      const char *code = "";
      int ok;
      int response_ok;

      if (target[0] != '/' || host_dir_header_target_reason(target) != NULL) {
        reason = "invalid_target";
        ok = 0;
        esc[0] = '\0';
      }
      else if (json_escape_string(target, esc, sizeof(esc)) != 0) {
        reason = "invalid_path";
        ok = 0;
      }
      else {
        snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
                 esc);
        ok = host_send_window_request(h, "open-dir", fields);
      }
      response_ok = ok && h->svc ? service_client_last_ok(h->svc) : 0;
      code = ok && h->svc ? service_client_last_code(h->svc) : "send_failed";
      if (row_kind == 0)
        printf("info attention_dir_click action=%s source=pointer "
               "session=- row_kind=attention row_id=%s segment=%d "
               "target_hash=%016llx path_len=%zu ok=%d response_ok=%d "
               "code=%s reason=%s\n",
               ok ? "navigate" : "none", rid, seg,
               (unsigned long long)host_path_dir_fingerprint(target),
               strlen(target), ok, response_ok, code ? code : "",
               ok && response_ok ? "" : (reason ? reason
                                                 : (ok ? "response_error"
                                                       : "send_failed")));
      else
        printf("info attention_dir_click action=%s source=pointer session=%s "
               "segment=%d target_hash=%016llx path_len=%zu ok=%d "
               "response_ok=%d code=%s reason=%s\n",
               ok ? "navigate" : "none", sid, seg,
               (unsigned long long)host_path_dir_fingerprint(target),
               strlen(target), ok, response_ok, code ? code : "",
               ok && response_ok ? "" : (reason ? reason
                                                 : (ok ? "response_error"
                                                       : "send_failed")));
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
  }
  if (!host_attention_hit_at(h, lx, ly, &index))
    return 0;
  if (index >= 0) {
    host_attention_select_index(h, index, "click", "pointer");
    (void)host_attention_activate_selected(h, "pointer");
  }
  else {
    host_yell(h, "pointer", "Attention changed; no action taken");
  }
  return 1;
}

static const char *host_attention_kind_icon(const char *kind) {
  if (!kind || !kind[0])
    return "";
  if (strcmp(kind, "permission") == 0)
    return "\xE2\x9A\x91"; /* ⚑ */
  if (strcmp(kind, "question") == 0)
    return "?";
  if (strcmp(kind, "tool-error") == 0)
    return "\xE2\x9C\x98"; /* ✘ */
  if (strcmp(kind, "error") == 0)
    return "!";
  if (strcmp(kind, "ready") == 0)
    return "\xE2\x9C\x94"; /* ✔ */
  return kind;
}

static const char *host_attention_session_icon(const ServiceSession *s) {
  const char *st = s && s->status ? s->status : "";

  if (!s)
    return "";
  if (s->running || s->prompt_active || strcmp(st, "busy") == 0 ||
      strcmp(st, "running") == 0)
    return "\xE2\x97\x8C"; /* ◌ */
  if (strcmp(st, "done") == 0 || strcmp(st, "completed") == 0)
    return "\xE2\x9C\x94"; /* ✔ */
  if (strcmp(st, "stopped") == 0)
    return "\xE2\x96\xAA"; /* ▪ */
  if (strcmp(st, "error") == 0 || strcmp(st, "failed") == 0)
    return "\xE2\x9C\x98"; /* ✘ */
  return "\xE2\x9C\x94"; /* ✔ */
}

/* Canonical visible text of one attention row (shared by drawing, search
 * matching and highlighting so offset/column mappings never drift). The
 * optional parts output records each coloured run's byte span and display
 * column in the same concatenated line. */
enum {
  HOST_ATTENTION_PART_ICON = 1,
  HOST_ATTENTION_PART_TITLE = 2,
  HOST_ATTENTION_PART_MESSAGE = 3,
  HOST_ATTENTION_MAX_PARTS = 3
};

typedef struct {
  int kind;
  size_t off;
  size_t len;
  int col;
} HostAttentionPart;

static int host_attention_item_parts(const ServiceAttention *a, char *line,
                                     size_t cap, HostAttentionPart *out_parts,
                                     int max_parts) {
  const char *kind = a && a->kind ? a->kind : "";
  const char *raw_title = a && a->title ? a->title : "";
  const char *title = raw_title;
  const char *message = a && a->message ? a->message : "";
  const char *texts[3];
  int kinds[3];
  char iconbuf[32];
  int nparts = 0;
  int nout = 0;
  int col = 0;
  size_t used = 0;
  int pi;

  if (!line || cap == 0)
    return 0;
  line[0] = '\0';
  if (strncmp(title, "Code: ", 6) == 0)
    title += 6;
  if (kind[0]) {
    const char *icon = host_attention_kind_icon(kind);
    int icon_w = (int)display_width_segment(icon, strlen(icon), NULL);

    /* Fixed 2-cell icon column so narrow glyphs (? / !) align their title
     * column with the 2-cell glyphs (⚑ / ✘ / ✔). */
    snprintf(iconbuf, sizeof(iconbuf), "%s%s", icon,
             icon_w == 1 ? " " : "");
    texts[nparts] = iconbuf;
    kinds[nparts] = HOST_ATTENTION_PART_ICON;
    nparts++;
  }
  if (title[0]) {
    texts[nparts] = title;
    kinds[nparts] = HOST_ATTENTION_PART_TITLE;
    nparts++;
  }
  if (message[0] && strcmp(message, raw_title) != 0) {
    texts[nparts] = message;
    kinds[nparts] = HOST_ATTENTION_PART_MESSAGE;
    nparts++;
  }
  for (pi = 0; pi < nparts; pi++) {
    const char *sep = pi == 0 ? "" : (pi == 1 ? " " : "  ");
    size_t sep_len = strlen(sep);
    int part_col;
    size_t part_off;
    int wrote;

    if (used + sep_len >= cap)
      break;
    if (sep_len) {
      memcpy(line + used, sep, sep_len);
      used += sep_len;
      col += (int)display_width_segment(sep, sep_len, NULL);
    }
    part_col = col;
    part_off = used;
    wrote = snprintf(line + used, cap - used, "%s", texts[pi]);
    if (wrote < 0 || (size_t)wrote >= cap - used) {
      line[used] = '\0';
      break;
    }
    used += (size_t)wrote;
    col += (int)display_width_segment(texts[pi], (size_t)wrote, NULL);
    if (out_parts && nout < max_parts) {
      out_parts[nout].kind = kinds[pi];
      out_parts[nout].off = part_off;
      out_parts[nout].len = (size_t)wrote;
      out_parts[nout].col = part_col;
      nout++;
    }
  }
  return nout;
}

static void host_attention_item_line(const ServiceAttention *a, char *line,
                                     size_t cap) {
  (void)host_attention_item_parts(a, line, cap, NULL, 0);
}

/* Prefix-fit an attention row's visible line to a content column count,
 * truncating byte spans in the coloured parts and appending a trailing
 * ellipsis. Returns the visible part count. */
static int host_attention_parts_fit(HostAttentionPart *parts, int n_parts,
                                    char *line, size_t cap, int max_cols,
                                    size_t *out_ell_off, int *out_ell_col) {
  size_t len, pos, cut;
  int total, used_cols, reserve, avail, new_n;

  if (out_ell_off)
    *out_ell_off = SIZE_MAX;
  if (out_ell_col)
    *out_ell_col = 0;
  if (!line || cap == 0)
    return n_parts;
  len = strlen(line);
  total = (int)display_width_segment(line, len, NULL);
  if (total <= max_cols)
    return n_parts;
  if (max_cols <= 0) {
    line[0] = '\0';
    return 0;
  }
  reserve = max_cols >= 2 ? 1 : 0;
  avail = max_cols - reserve;
  pos = 0;
  used_cols = 0;
  cut = 0;
  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    int w;
    size_t step = host_utf8_decode(line, len, pos, &cp, &valid);

    if (step == 0)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (used_cols + w > avail)
      break;
    used_cols += w;
    pos += step;
    cut = pos;
  }
  new_n = 0;
  for (int pi = 0; pi < n_parts; pi++) {
    size_t end;

    if (parts[pi].off >= cut)
      break;
    end = parts[pi].off + parts[pi].len;
    if (end > cut)
      end = cut;
    if (end > parts[pi].off) {
      parts[new_n] = parts[pi];
      parts[new_n].len = end - parts[pi].off;
      new_n++;
    }
  }
  if (reserve && cut + 4 <= cap && used_cols + 1 <= max_cols) {
    memcpy(line + cut, "\xe2\x80\xa6", 3);
    line[cut + 3] = '\0';
    if (out_ell_off)
      *out_ell_off = cut;
    if (out_ell_col)
      *out_ell_col = used_cols;
  }
  else {
    line[cut] = '\0';
  }
  return new_n;
}

static int host_attention_fit_head_text(const char *raw, int max_cols,
                                        char *out, size_t cap) {
  size_t len, pos, used;
  int total, limit, cols, reserve;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!raw || !raw[0] || max_cols <= 0)
    return 0;
  len = strlen(raw);
  total = (int)display_width_segment(raw, len, NULL);
  reserve = total > max_cols && max_cols >= 2 ? 1 : 0;
  limit = max_cols - reserve;
  pos = 0;
  used = 0;
  cols = 0;
  while (pos < len && used + 1 < cap) {
    uint32_t cp = 0;
    int valid = 0;
    int w;
    size_t step = host_utf8_decode(raw, len, pos, &cp, &valid);

    if (step == 0 || used + step + 1 > cap)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (cols + w > limit)
      break;
    memcpy(out + used, raw + pos, step);
    used += step;
    cols += w;
    pos += step;
  }
  if (reserve && used + 3 + 1 <= cap) {
    memcpy(out + used, "\xe2\x80\xa6", 3);
    used += 3;
    cols += 1;
  }
  out[used] = '\0';
  return cols;
}

static void host_attention_draw_dir_cell(Host *h, ShmBuffer *b,
                                         const HostAttentionLayout *lay,
                                         const HostPalette *pal,
                                         const HostAttentionDir *d,
                                         HostColor dir_color, int row_y,
                                         double baseline, int x1,
                                         int hover_seg) {
  char fit[1024];
  int fit_cols = 0;
  int fit_len;
  int dir_x = lay->dir_x;
  int dir_x1 = lay->dir_x + lay->dir_w;
  int draw_col = 0;
  int row_y1 = row_y + h->line_h;
  int i;

  if (!h || !b || !lay || !pal || !d || !d->ok)
    return;
  if (host_path_dir_fit_tail(d->disp, lay->dir_cols, fit, sizeof(fit)) <=
          0 ||
      !fit[0])
    return;
  fit_cols = d->fit_cols;
  fit_len = (int)strlen(fit);
  if (dir_x1 > x1)
    dir_x1 = x1;
  if (d->seg_count <= 0) {
    draw_text_run(h, b, fit, (size_t)fit_len, (double)dir_x, baseline,
                  dir_x, row_y, dir_x1, row_y1, dir_color, 0);
    return;
  }
  for (i = 0; i < d->seg_count; i++) {
    int sstart = d->seg_start[i];
    int sw = d->seg_width[i];
    size_t off0, off1, soff0, soff1;

    if (sw <= 0 || sstart < draw_col)
      continue;
    off0 = host_path_dir_byte_at_col(fit, draw_col);
    off1 = host_path_dir_byte_at_col(fit, sstart);
    if (off1 > off0)
      draw_text_run(h, b, fit + off0, off1 - off0,
                    (double)dir_x + (double)draw_col * lay->cell_w,
                    baseline, dir_x, row_y, dir_x1, row_y1, dir_color, 0);
    soff0 = off1;
    soff1 = host_path_dir_byte_at_col(fit, sstart + sw);
    if (i == hover_seg) {
      int hx0 = dir_x + (int)floor((double)sstart * lay->cell_w);
      int hx1 = dir_x + (int)ceil((double)(sstart + sw) * lay->cell_w);

      if (hx0 < dir_x)
        hx0 = dir_x;
      if (hx1 > dir_x1)
        hx1 = dir_x1;
      if (hx1 > hx0)
        buf_fill_color(b, hx0, row_y, hx1, row_y1, pal->selection_bg);
      if (soff1 > soff0)
        draw_text_run(h, b, fit + soff0, soff1 - soff0,
                      (double)dir_x + (double)sstart * lay->cell_w,
                      baseline, dir_x, row_y, dir_x1, row_y1,
                      pal->text_emph, 0);
    }
    else if (soff1 > soff0) {
      draw_text_run(h, b, fit + soff0, soff1 - soff0,
                    (double)dir_x + (double)sstart * lay->cell_w,
                    baseline, dir_x, row_y, dir_x1, row_y1, dir_color, 0);
    }
    draw_col = sstart + sw;
  }
  {
    size_t off0 = host_path_dir_byte_at_col(fit, draw_col);
    size_t off1 = host_path_dir_byte_at_col(fit, fit_cols);

    if ((int)off1 > fit_len)
      off1 = (size_t)fit_len;
    if (off0 < (size_t)fit_len && off1 > off0)
      draw_text_run(h, b, fit + off0, off1 - off0,
                    (double)dir_x + (double)draw_col * lay->cell_w,
                    baseline, dir_x, row_y, dir_x1, row_y1, dir_color, 0);
  }
}

void host_attention_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                              int x0, int y0, int x1, int y1,
                              int content_y0, int content_rows,
                              int has_tabs, int focused) {
  const HostPalette *pal = host_palette(h);
  const ServiceView *v;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  HostAttentionLayout lay;
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom;
  int body = 1;
  int count;
  int n_att;
  int n_sess;
  int display_rows;
  int hover_row = -1;
  int hover_seg = -1;
  int row;

  if (!host_attention_active(h) || !p || !b || !h->svc)
    return;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  v = service_client_view(h->svc);
  if (!v)
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  count = host_attention_clamp(h, &body);
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  display_rows = host_attention_display_rows(n_att, n_sess);
  host_attention_layout_build(h, v, sess, n_sess, x0, x1, content_y0,
                              content_rows, &lay);
  if (h->pointer_in) {
    int hit_kind = -1, hit_index = -1, hit_seg = -1, hit_in_dir = 0;

    if (host_attention_dir_hit_row_at(h, h->pointer_x, h->pointer_y,
                                      &hit_kind, &hit_index, &hit_seg,
                                      &hit_in_dir, NULL, 0) &&
        hit_seg >= 0) {
      hover_row = hit_kind == 0 ? hit_index : n_att + 1 + hit_index;
      hover_seg = hit_seg;
    }
  }
  (void)count;
  host_ui_text_log(h, "attention", "Code Overview");
  if (display_rows <= 0)
    return; /* Empty attention + no sessions: leave the pane blank. */
  for (row = 0; row < content_rows; row++) {
    int disp = h->attention.scroll + row;
    int row_y = content_y0 + row * h->line_h;
    char line[2000];
    double baseline;
    int selected;

    if (disp < 0 || disp >= display_rows)
      break;
    baseline = (double)row_y + (double)h->ascent_px;
    if (disp < n_att) {
      const ServiceAttention *a = &v->attention[disp];
      HostAttentionPart parts[HOST_ATTENTION_MAX_PARTS];
      HostColor row_fg;
      HostColor icon_color;
      char dir_abs[4096];
      HostAttentionDir dir_cell;
      HostColor title_color;
      int n_parts;
      int have_dir = 0;
      int have_dir_cell = 0;
      int attn_cols = lay.title_start_col + lay.title_cols;
      int content_right_x = lay.pad_px +
                            (int)llround((double)attn_cols *
                                         lay.cell_w);
      size_t ell_off = SIZE_MAX;
      int ell_col = 0;
      int pi;

      if (content_right_x > x1)
        content_right_x = x1;
      if (content_right_x < lay.pad_px)
        content_right_x = lay.pad_px;
      selected = disp == h->attention.selection;
      if (selected)
        buf_fill_color(b, x0 + 2 * s, row_y + 2 * s, x1 - 2 * s,
                       row_y + h->line_h - 2 * s, pal->overlay_selected_bg);
      row_fg = selected ? pal->text_emph : pal->text_primary;
      icon_color = host_attention_kind_color(pal, a->kind, row_fg);
      dir_abs[0] = '\0';
      have_dir = host_attention_row_dir_abs(h, v, sess, n_sess, a, NULL, 0,
                                            dir_abs, sizeof(dir_abs));
      title_color = have_dir ? host_attention_dir_color(pal, dir_abs)
                             : row_fg;
      memset(&dir_cell, 0, sizeof(dir_cell));
      if (have_dir && lay.dir_cols > 0 && lay.dir_w > 0 &&
          host_attention_dir_prepare_abs(h, dir_abs, lay.dir_cols,
                                         &dir_cell))
        have_dir_cell = 1;
      n_parts = host_attention_item_parts(a, line, sizeof(line), parts,
                                          HOST_ATTENTION_MAX_PARTS);
      n_parts = host_attention_parts_fit(parts, n_parts, line,
                                         sizeof(line), attn_cols, &ell_off,
                                         &ell_col);
      if (h->view_search.active &&
          h->view_search.kind == HOST_VIEW_SEARCH_ATTENTION)
        host_view_search_draw_matches(h, b, line, strlen(line), disp, 0,
                                      (double)lay.pad_px, row_y, 0, x0,
                                      content_right_x);
      for (pi = 0; pi < n_parts; pi++) {
        HostColor part_color = row_fg;

        if (parts[pi].kind == HOST_ATTENTION_PART_ICON)
          part_color = icon_color;
        else if (parts[pi].kind == HOST_ATTENTION_PART_TITLE)
          part_color = title_color;
        draw_text_run(h, b, line + parts[pi].off, parts[pi].len,
                      (double)lay.pad_px +
                          (double)parts[pi].col * lay.cell_w,
                      baseline, x0, row_y, content_right_x,
                      content_bottom, part_color, 0);
      }
      if (ell_off != SIZE_MAX && content_right_x > lay.pad_px) {
        HostColor ell_color = row_fg;

        if (n_parts > 0 &&
            parts[n_parts - 1].kind == HOST_ATTENTION_PART_TITLE)
          ell_color = title_color;
        draw_text_run(h, b, line + ell_off, strlen(line + ell_off),
                      (double)lay.pad_px +
                          (double)ell_col * lay.cell_w,
                      baseline, x0, row_y, content_right_x,
                      content_bottom, ell_color, 0);
      }
      if (have_dir_cell)
        host_attention_draw_dir_cell(h, b, &lay, pal, &dir_cell,
                                     title_color, row_y, baseline, x1,
                                     hover_row == disp ? hover_seg : -1);
      continue;
    }
    if (disp == n_att) {
      const char *heading = "Sessions";

      draw_text_run(h, b, heading, strlen(heading), (double)lay.pad_px,
                    baseline, x0, row_y, x1, content_bottom, pal->text_dim,
                    0);
      continue;
    }
    {
      int si = disp - n_att - 1;
      const ServiceSession *ss = sess[si];
      const char *icon = host_attention_session_icon(ss);
      int icon_w = (int)display_width_segment(icon, strlen(icon), NULL);
      char iconbuf[32];
      const char *title = host_attention_session_display_title(ss);
      HostAttentionDir dir_cell;
      HostColor row_fg;
      HostColor dir_color;
      int have_dir = 0;

      selected = disp == host_attention_selection_display_row(
                            n_att, h->attention.selection);
      if (selected)
        buf_fill_color(b, x0 + 2 * s, row_y + 2 * s, x1 - 2 * s,
                       row_y + h->line_h - 2 * s, pal->overlay_selected_bg);
      row_fg = selected ? pal->text_emph : pal->text_primary;
      memset(&dir_cell, 0, sizeof(dir_cell));
      if (lay.dir_cols > 0 && lay.dir_w > 0 &&
          host_attention_session_dir_prepare(h, v, sess, n_sess, ss,
                                             lay.dir_cols, &dir_cell))
        have_dir = 1;
      dir_color = have_dir ? host_attention_dir_color(pal, dir_cell.abs)
                           : row_fg;
      snprintf(iconbuf, sizeof(iconbuf), "%s%s", icon,
               icon_w == 1 ? " " : "");
      draw_text_run(h, b, iconbuf, strlen(iconbuf), (double)lay.pad_px,
                    baseline, lay.pad_px, row_y, lay.title_x,
                    row_y + h->line_h, row_fg, 0);
      {
        char title_fit[1024];
        int title_x1 = lay.title_x +
                       (int)llround((double)lay.title_cols * lay.cell_w);

        if (title_x1 > x1)
          title_x1 = x1;
        if (host_attention_fit_head_text(title, lay.title_cols, title_fit,
                                         sizeof(title_fit)) > 0 &&
            title_fit[0] && title_x1 > lay.title_x) {
          if (h->view_search.active &&
              h->view_search.kind == HOST_VIEW_SEARCH_ATTENTION)
            host_view_search_draw_matches(h, b, title_fit, strlen(title_fit),
                                          n_att + si, 0, (double)lay.title_x,
                                          row_y, 0, lay.title_x, title_x1);
          draw_text_run(h, b, title_fit, strlen(title_fit),
                        (double)lay.title_x, baseline, lay.title_x, row_y,
                        title_x1, row_y + h->line_h, dir_color, 0);
        }
      }
      if (lay.dir_cols > 0 && lay.dir_w > 0 && have_dir)
        host_attention_draw_dir_cell(h, b, &lay, pal, &dir_cell,
                                     dir_color, row_y, baseline, x1,
                                     hover_row == disp ? hover_seg : -1);
    }
  }
}

static void host_attention_close_ui(Host *h, const char *source,
                                    const char *action) {
  int count;
  int body = 1;
  int sel;
  int scroll;

  if (!host_attention_active(h))
    return;
  count = host_attention_clamp(h, &body);
  sel = h->attention.selection;
  scroll = h->attention.scroll;
  printf("info attention_buffer_close action=%s pane=%s total=%d selection=%d "
         "scroll=%d source=%s\n",
         action ? action : "close",
         h->special.pane[0] ? h->special.pane : "-", count, sel, scroll,
         source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->attention.scroll = 0;
    h->attention.selection = 0;
    h->attention.selected_key[0] = '\0';
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}

static int host_attention_resolve_target(const ServiceView *v,
                                         const char *target) {
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_att;
  int n_sess;
  int count;
  char buf[512];
  char *s;
  size_t n;
  int all_digits = 1;
  char *end;
  int i;

  if (!v)
    return -1;
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  count = n_att + n_sess;
  if (count <= 0 || !target)
    return -1;
  snprintf(buf, sizeof(buf), "%s", target);
  s = buf;
  while (*s == ' ' || *s == '\t')
    s++;
  n = strlen(s);
  while (n > 0 && (s[n - 1] == ' ' || s[n - 1] == '\t'))
    s[--n] = '\0';
  if (!*s)
    return -1;
  for (end = s; *end; end++) {
    if (*end < '0' || *end > '9') {
      all_digits = 0;
      break;
    }
  }
  if (all_digits) {
    long idx = strtol(s, NULL, 10);

    if (idx >= 0 && idx < count)
      return (int)idx;
    return -1;
  }
  for (i = 0; i < n_att; i++) {
    const ServiceAttention *a = &v->attention[i];

    if ((a->id && strcmp(a->id, s) == 0) ||
        (a->row_id && strcmp(a->row_id, s) == 0))
      return i;
  }
  for (i = 0; i < n_sess; i++) {
    const ServiceSession *ss = sess[i];

    if ((ss->id && strcmp(ss->id, s) == 0) ||
        (ss->view && strcmp(ss->view, s) == 0) ||
        (ss->title && strcasecmp(ss->title, s) == 0))
      return n_att + i;
  }
  for (i = 0; i < n_att; i++) {
    const ServiceAttention *a = &v->attention[i];

    if (a->kind && strcmp(a->kind, s) == 0)
      return i;
  }
  for (i = 0; i < n_att; i++) {
    const ServiceAttention *a = &v->attention[i];

    if ((a->id && strcasecmp(a->id, s) == 0) ||
        (a->row_id && strcasecmp(a->row_id, s) == 0))
      return i;
  }
  for (i = 0; i < n_att; i++) {
    const ServiceAttention *a = &v->attention[i];

    if (a->kind && strcasecmp(a->kind, s) == 0)
      return i;
  }
  for (i = 0; i < n_sess; i++) {
    const ServiceSession *ss = sess[i];

    if ((ss->id && strcasecmp(ss->id, s) == 0) ||
        (ss->view && strcasecmp(ss->view, s) == 0) ||
        (ss->title && strcasecmp(ss->title, s) == 0))
      return n_att + i;
  }
  return -1;
}

int host_attention_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0 || strcmp(action, "show") == 0 ||
      strcmp(action, "list") == 0) {
    if (!host_attention_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_ATTENTION, "script",
                            "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
  }
  else if (strcmp(action, "status") == 0) {
    host_attention_log_status(h, "script");
    host_attention_log_list(h, "script");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_attention_active(h) && !host_attention_open(h, "script"))
      return -1;
    (void)host_attention_refresh(h, "script");
  }
  else if (strcmp(action, "select") == 0) {
    char *target = trim_script_rest(c);
    int index;

    if (!target[0])
      return -1;
    if (!host_attention_active(h) && !host_attention_open(h, "script"))
      return -1;
    index = host_attention_resolve_target(
        service_client_view(h->svc), target);
    if (index < 0) {
      printf("info attention_buffer_select index=-1 id= kind= count=0 "
             "action=no_match source=script\n");
      fflush(stdout);
      return 0;
    }
    host_attention_select_index(h, index, "select", "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0) {
    if (!host_attention_active(h) && !host_attention_open(h, "script"))
      return -1;
    host_attention_move(h, strcmp(action, "next") == 0 ? 1 : -1, action,
                        "script");
  }
  else if (strcmp(action, "activate") == 0 ||
           strcmp(action, "submit") == 0 ||
           strcmp(action, "enter") == 0) {
    if (!host_attention_active(h) && !host_attention_open(h, "script"))
      return -1;
    (void)host_attention_activate_selected(h, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    if (!host_attention_active(h))
      return -1;
    host_attention_page(h, strcmp(action, "page-down") == 0 ? 1 : -1,
                        "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_attention_active(h))
      return -1;
    host_attention_select_index(h, 0, "home", "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_attention_active(h))
      return -1;
    host_attention_select_index(h, 0x7fffffff, "end", "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


/* ---------- Code Sessions browser (builtin surface code-sessions) ---------- */

int host_code_sessions_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_CODE_SESSIONS;
}

static int host_code_sessions_ci_contains(const char *haystack,
                                          const char *needle) {
  size_t nl;

  if (!needle || !needle[0])
    return 1;
  if (!haystack)
    return 0;
  nl = strlen(needle);
  for (; *haystack; haystack++) {
    size_t i;

    for (i = 0; i < nl; i++) {
      unsigned char a = (unsigned char)haystack[i];
      unsigned char b = (unsigned char)needle[i];

      if (!a)
        return 0;
      if (tolower(a) != tolower(b))
        break;
    }
    if (i == nl)
      return 1;
  }
  return 0;
}

static int host_code_sessions_body_rows(Host *h) {
  const ServicePane *p = host_special_target_pane(h);
  int rows;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  if (rows > 1)
    rows--;
  if (rows < 1)
    rows = 1;
  return rows;
}

static int host_code_sessions_session_is_root(const ServiceSession *s) {
  return s && (!s->parent_id || !s->parent_id[0]);
}

static int host_code_sessions_title_match(const HostCodeSessionRow *r,
                                          const char *filter) {
  if (!filter || !filter[0])
    return 1;
  return host_code_sessions_ci_contains(r->title, filter) ||
         host_code_sessions_ci_contains(r->first_message, filter) ||
         host_code_sessions_ci_contains(r->last_message, filter) ||
         host_code_sessions_ci_contains(r->id, filter) ||
         host_code_sessions_ci_contains(r->agent, filter) ||
         host_code_sessions_ci_contains(r->status, filter) ||
         host_code_sessions_ci_contains(r->state, filter);
}

static const ServiceSession *host_code_sessions_find_session(
    const ServiceView *v, const char *id) {
  int i;

  if (!v || !id || !id[0])
    return NULL;
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, id) == 0)
      return &v->sessions[i];
  }
  for (i = 0; i < v->n_history_sessions; i++) {
    if (v->history_sessions[i].id &&
        strcmp(v->history_sessions[i].id, id) == 0)
      return &v->history_sessions[i];
  }
  return NULL;
}

static int host_code_sessions_depth(const ServiceView *v,
                                    const ServiceSession *s) {
  int depth = 0;
  int guard = 0;

  if (!v || !s)
    return 0;
  while (s && s->parent_id && s->parent_id[0] && guard++ < 8) {
    const ServiceSession *p = host_code_sessions_find_session(v, s->parent_id);

    if (!p)
      break;
    s = p;
    depth++;
  }
  return depth > 4 ? 4 : depth;
}

static int host_code_sessions_dir_match(Host *h, const ServiceViewEntry *ce,
                                        const ServiceSession *s) {
  char dir[4096];

  if (!h || !h->svc || !ce || !s || !s->work || !s->work[0])
    return 0;
  dir[0] = '\0';
  if (!host_entry_current_dir(h, ce, dir, sizeof(dir)) || !dir[0])
    return 1;
  return host_dir_matches_work(h, dir, s->work);
}

static int host_code_sessions_has_attention(const ServiceView *v,
                                           const char *session_id,
                                           const char *kind) {
  int i;

  if (!v || !session_id || !session_id[0] || !kind)
    return 0;
  for (i = 0; i < v->n_attention; i++) {
    const ServiceAttention *a = &v->attention[i];

    if (a->kind && strcmp(a->kind, kind) == 0 && a->session &&
        strcmp(a->session, session_id) == 0)
      return 1;
  }
  return 0;
}

/**
 * The one glyph state shown in the first column. Pending requests outrank a
 * running turn (the run is blocked on the answer); errors outrank running,
 * and a successful turn's tick persists after the session is read/opened.
 */
const char *host_code_sessions_display_state(const ServiceView *v,
                                             const ServiceSession *s) {
  const char *status;
  const char *last;

  if (!s || !s->id || !s->id[0])
    return "idle";
  status = s->status ? s->status : "";
  last = s->last_turn ? s->last_turn : "";
  if (host_code_sessions_has_attention(v, s->id, "permission"))
    return "permission";
  if (host_code_sessions_has_attention(v, s->id, "question"))
    return "question";
  if (host_code_sessions_has_attention(v, s->id, "error") ||
      strcmp(status, "error") == 0 || strcmp(status, "failed") == 0)
    return "error";
  if (host_code_sessions_has_attention(v, s->id, "tool-error"))
    return "tool-error";
  if (s->running || s->prompt_active ||
      strcmp(status, "busy") == 0 || strcmp(status, "running") == 0)
    return "running";
  if (strcmp(last, "ok") == 0 || strcmp(status, "done") == 0 ||
      strcmp(status, "completed") == 0 ||
      (last[0] == '\0' && host_code_sessions_has_attention(v, s->id, "ready")))
    return "done";
  if (strcmp(status, "stopped") == 0 || strcmp(last, "stopped") == 0)
    return "stopped";
  return "idle";
}

static int host_code_sessions_collect_one(Host *h, const ServiceView *v,
                                          const ServiceViewEntry *ce,
                                          const ServiceSession *s,
                                          const char *active_sid,
                                          HostCodeSessionRow *rows, int max,
                                          int *count, int *total,
                                          int *truncated) {
  HostCodeSessionRow row;
  int is_root = host_code_sessions_session_is_root(s);

  if (!s || !s->id || !s->id[0])
    return 0;
  if (!h->code_sessions.show_closed && s->closed)
    return 0;
  if (!h->code_sessions.show_subagents && !is_root)
    return 0;
  if (!host_code_sessions_dir_match(h, ce, s))
    return 0;
  memset(&row, 0, sizeof(row));
  host_buffers_copy_safe(row.id, sizeof(row.id), s->id);
  host_buffers_copy_safe(row.view, sizeof(row.view),
                         s->view ? s->view : "");
  host_buffers_copy_safe(row.parent_id, sizeof(row.parent_id),
                         s->parent_id ? s->parent_id : "");
  host_buffers_copy_safe(row.adapter_id, sizeof(row.adapter_id),
                         s->adapter_id ? s->adapter_id : "");
  host_buffers_copy_safe(row.title, sizeof(row.title),
                         s->title && s->title[0] ? s->title : "New session");
  host_buffers_copy_safe(row.first_message, sizeof(row.first_message),
                         s->first_message ? s->first_message : "");
  host_buffers_copy_safe(row.last_message, sizeof(row.last_message),
                         s->last_message ? s->last_message : "");
  if (row.first_message[0] && row.last_message[0] &&
      strcmp(row.first_message, row.last_message) == 0)
    row.last_message[0] = '\0';
  host_buffers_copy_safe(row.agent, sizeof(row.agent),
                         s->agent && s->agent[0] ? s->agent : "agent");
  host_buffers_copy_safe(row.status, sizeof(row.status),
                         s->status && s->status[0] ? s->status : "idle");
  host_buffers_copy_safe(row.state, sizeof(row.state),
                         host_code_sessions_display_state(v, s));
  row.depth = host_code_sessions_depth(v, s);
  row.current = !s->closed && active_sid[0] &&
                strcmp(active_sid, s->id) == 0;
  row.closed = s->closed;
  row.running = s->running;
  row.updated_at = s->updated_at;
  if (!host_code_sessions_title_match(&row, h->code_sessions.filter))
    return 0;
  (*total)++;
  if (*count < max)
    rows[(*count)++] = row;
  else
    *truncated = 1;
  return 1;
}

static int host_code_sessions_collect(Host *h, const ServiceViewEntry *ce,
                                      HostCodeSessionRow *rows, int max,
                                      int *total_out, int *truncated_out) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const char *active_sid = "";
  int count = 0;
  int total = 0;
  int truncated = 0;
  int i;

  if (total_out)
    *total_out = 0;
  if (truncated_out)
    *truncated_out = 0;
  if (!h || !h->svc || !ce || !rows || max <= 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  ae = service_active_entry(v);
  if (ae && ae->session_id && ae->session_id[0])
    active_sid = ae->session_id;
  for (i = 0; i < v->n_sessions; i++)
    host_code_sessions_collect_one(h, v, ce, &v->sessions[i], active_sid,
                                   rows, max, &count, &total, &truncated);
  for (i = 0; i < v->n_history_sessions; i++)
    host_code_sessions_collect_one(h, v, ce, &v->history_sessions[i],
                                   active_sid, rows, max, &count, &total,
                                   &truncated);
  if (total_out)
    *total_out = total;
  if (truncated_out)
    *truncated_out = truncated;
  return count;
}

static int host_code_sessions_ensure(Host *h, const ServiceViewEntry *ce,
                                     HostCodeSessionRow *rows,
                                     int *count_out, int *total_out,
                                     int *truncated_out) {
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int max_scroll;
  int found = -1;
  int i;

  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  if (count <= 0) {
    h->code_sessions.selection = 0;
    h->code_sessions.scroll = 0;
    h->code_sessions.selected_id[0] = '\0';
  }
  else {
    if (h->code_sessions.selected_id[0]) {
      for (i = 0; i < count; i++) {
        if (strcmp(rows[i].id, h->code_sessions.selected_id) == 0) {
          found = i;
          break;
        }
      }
    }
    if (found >= 0)
      h->code_sessions.selection = found;
    else if (h->code_sessions.selection < 0)
      h->code_sessions.selection = 0;
    else if (h->code_sessions.selection >= count)
      h->code_sessions.selection = count - 1;
    snprintf(h->code_sessions.selected_id,
             sizeof(h->code_sessions.selected_id), "%s",
             rows[h->code_sessions.selection].id);
    body = host_code_sessions_body_rows(h);
    max_scroll = count > body ? count - body : 0;
    if (h->code_sessions.scroll < 0)
      h->code_sessions.scroll = 0;
    if (h->code_sessions.scroll > max_scroll)
      h->code_sessions.scroll = max_scroll;
    if (h->code_sessions.selection < h->code_sessions.scroll)
      h->code_sessions.scroll = h->code_sessions.selection;
    if (h->code_sessions.selection >= h->code_sessions.scroll + body)
      h->code_sessions.scroll = h->code_sessions.selection - body + 1;
    if (h->code_sessions.scroll < 0)
      h->code_sessions.scroll = 0;
    if (h->code_sessions.scroll > max_scroll)
      h->code_sessions.scroll = max_scroll;
  }
  if (count_out)
    *count_out = count;
  if (total_out)
    *total_out = total;
  if (truncated_out)
    *truncated_out = truncated;
  return count;
}

void host_code_sessions_log_status(Host *h, const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  const HostCodeSessionRow *sel = NULL;
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_code_sessions_active(h)) {
    printf("info code_sessions_status active=0 pane= total=0 count=0 "
           "selection=0 scroll=0 filter_len=0 show_subagents=0 source=%s\n",
           source ? source : "");
    fflush(stdout);
    return;
  }
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  if (count > 0 && h->code_sessions.selection >= 0 &&
      h->code_sessions.selection < count)
    sel = &rows[h->code_sessions.selection];
  printf("info code_sessions_status active=1 pane=%s total=%d count=%d "
         "selection=%d scroll=%d filter_len=%zu show_subagents=%d "
         "truncated=%d selected=\"%s\" current=%s closed=%s running=%s "
         "state=%s first_len=%zu last_len=%zu source=%s\n",
         h->special.pane, total, count, h->code_sessions.selection,
         h->code_sessions.scroll, strlen(h->code_sessions.filter),
         h->code_sessions.show_subagents, truncated,
         sel ? sel->id : "", sel && sel->current ? "1" : "0",
         sel && sel->closed ? "1" : "0", sel && sel->running ? "1" : "0",
         sel && sel->state[0] ? sel->state : "idle",
         sel ? strlen(sel->first_message) : (size_t)0,
         sel ? strlen(sel->last_message) : (size_t)0,
         source ? source : "");
  fflush(stdout);
}

static int host_code_sessions_existing_for_current_dir(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  char raw[4096];
  char abs[4096];
  int i;

  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  ae = service_active_entry(v);
  raw[0] = abs[0] = '\0';
  if (!ae || !host_entry_current_dir(h, ae, raw, sizeof(raw)) || !raw[0])
    return 0;
  if (host_current_dir_abs(h, raw, abs, sizeof(abs)) != 0 || !abs[0])
    return 0;
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];
    char edir[4096];
    char eabs[4096];

    if (!e || !e->has_builtin || !e->builtin_surface ||
        strcmp(e->builtin_surface, "code-sessions") != 0)
      continue;
    edir[0] = '\0';
    if (!host_entry_current_dir(h, e, edir, sizeof(edir)) || !edir[0])
      continue;
    if (host_current_dir_abs(h, edir, eabs, sizeof(eabs)) == 0 &&
        strcmp(abs, eabs) == 0)
      return 1;
  }
  return 0;
}

int host_code_sessions_open(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  int was;
  int count;
  int total = 0;
  int truncated = 0;
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;

  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  v = service_client_view(h->svc);
  p = service_active_pane(v);
  if (!p || !p->id || !p->id[0])
    return 0;
  was = host_code_sessions_existing_for_current_dir(h);
  if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS, source,
                            "open", 0)) {
    printf("info code_sessions_open ok=0 reason=service_error source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  {
    const char *vid = host_special_builtin_view_id(
        h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
    int view_changed = !h->code_sessions.view_id[0] ||
      strcmp(h->code_sessions.view_id, vid ? vid : "") != 0;

    if (view_changed) {
      h->code_sessions.selection = 0;
      h->code_sessions.scroll = 0;
      h->code_sessions.filter[0] = '\0';
      h->code_sessions.filter_before[0] = '\0';
      h->code_sessions.show_subagents = 0;
      h->code_sessions.show_closed = 1;
      h->code_sessions.closed_initialized = 1;
      h->code_sessions.selected_id[0] = '\0';
      h->code_sessions.suppress_close = 0;
      snprintf(h->code_sessions.view_id, sizeof(h->code_sessions.view_id),
               "%s", vid ? vid : "");
    } else if (!h->code_sessions.closed_initialized) {
      /* A restored/reused Code Sessions builtin starts on All (live + closed). */
      h->code_sessions.show_closed = 1;
      h->code_sessions.closed_initialized = 1;
    }
  }
  host_special_sync_ui(h);
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  {
    /* Selection sync pumps the service and replaces the parsed view, so the
     * pre-sync entry pointer is stale here; re-fetch it for the log. */
    const ServiceViewEntry *current =
        host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
    char cdir[4096];

    cdir[0] = '\0';
    if (current)
      (void)host_entry_current_dir(h, current, cdir, sizeof(cdir));
    printf("info code_sessions_open ok=1 active=1 pane=%s dir=\"%s\" "
           "view=\"%s\" total=%d count=%d "
           "selection=%d scroll=%d filter_len=%zu show_subagents=%d "
           "truncated=%d reused=%d source=%s\n",
           h->special.pane, cdir,
           host_special_builtin_view_id(h, HOST_SPECIAL_VIEW_CODE_SESSIONS),
           total, count, h->code_sessions.selection,
           h->code_sessions.scroll, strlen(h->code_sessions.filter),
           h->code_sessions.show_subagents, truncated, was ? 1 : 0,
           source ? source : "");
  }
  fflush(stdout);
  (void)rows;
  h->redraw_needed = 1;
  return 1;
}

int host_code_sessions_refresh(Host *h, const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_code_sessions_active(h))
    return 0;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  printf("info code_sessions_refresh ok=1 total=%d count=%d selection=%d "
         "scroll=%d filter_len=%zu show_subagents=%d truncated=%d source=%s\n",
         total, count, h->code_sessions.selection, h->code_sessions.scroll,
         strlen(h->code_sessions.filter), h->code_sessions.show_subagents,
         truncated, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

static void host_code_sessions_log_select(Host *h,
                                          const HostCodeSessionRow *row,
                                          int index, int count,
                                          const char *action,
                                          const char *source) {
  printf("info code_sessions_select index=%d id=\"%s\" title_len=%zu "
         "current=%d closed=%d running=%d state=%s count=%d action=%s source=%s\n",
         index, row ? row->id : "", row ? strlen(row->title) : 0,
         row && row->current ? 1 : 0, row && row->closed ? 1 : 0,
         row && row->running ? 1 : 0,
         row && row->state[0] ? row->state : "idle", count,
         action ? action : "select", source ? source : "");
  fflush(stdout);
  if (h && h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
}

static int host_code_sessions_select_index(Host *h, int index,
                                           const char *action,
                                           const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  const HostCodeSessionRow *row = NULL;
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_code_sessions_active(h))
    return 0;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  if (count > 0) {
    if (index < 0)
      index = 0;
    if (index >= count)
      index = count - 1;
    h->code_sessions.selection = index;
    snprintf(h->code_sessions.selected_id,
             sizeof(h->code_sessions.selected_id), "%s", rows[index].id);
  }
  else {
    h->code_sessions.selection = 0;
    h->code_sessions.selected_id[0] = '\0';
  }
  host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  if (count > 0 && h->code_sessions.selection >= 0 &&
      h->code_sessions.selection < count)
    row = &rows[h->code_sessions.selection];
  host_code_sessions_log_select(h, row, h->code_sessions.selection, count,
                               action, source);
  h->redraw_needed = 1;
  return 1;
}

static void host_code_sessions_move(Host *h, int delta, const char *action,
                                    const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;

  if (!host_code_sessions_active(h))
    return;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  if (count <= 0) {
    host_code_sessions_select_index(h, 0, action, source);
    return;
  }
  host_code_sessions_select_index(h, h->code_sessions.selection + delta,
                                  action, source);
}

static void host_code_sessions_toggle_subagents(Host *h,
                                                const char *source) {
  if (!host_code_sessions_active(h))
    return;
  h->code_sessions.show_subagents = !h->code_sessions.show_subagents;
  h->code_sessions.selection = 0;
  h->code_sessions.scroll = 0;
  h->code_sessions.selected_id[0] = '\0';
  host_code_sessions_refresh(h, source);
  printf("info code_sessions_toggle show_subagents=%d source=%s\n",
         h->code_sessions.show_subagents, source ? source : "");
  fflush(stdout);
}

static void host_code_sessions_toggle_closed(Host *h, const char *source) {
  if (!host_code_sessions_active(h))
    return;
  h->code_sessions.show_closed = !h->code_sessions.show_closed;
  h->code_sessions.selection = 0;
  h->code_sessions.scroll = 0;
  h->code_sessions.selected_id[0] = '\0';
  host_code_sessions_refresh(h, source);
  printf("info code_sessions_toggle_closed show_closed=%d source=%s\n",
         h->code_sessions.show_closed, source ? source : "");
  fflush(stdout);
}

void host_code_sessions_set_filter(Host *h, const char *text,
                                   const char *source) {
  if (!h)
    return;
  snprintf(h->code_sessions.filter, sizeof(h->code_sessions.filter), "%s",
           text ? text : "");
  h->code_sessions.selection = 0;
  h->code_sessions.scroll = 0;
  h->code_sessions.selected_id[0] = '\0';
  if (host_code_sessions_active(h))
    host_code_sessions_refresh(h, source ? source : "filter");
  printf("info code_sessions_filter filter_len=%zu source=%s\n",
         strlen(h->code_sessions.filter), source ? source : "");
  fflush(stdout);
}

void host_code_sessions_search_prompt(Host *h) {
  if (!h || !host_code_sessions_active(h))
    return;
  host_prompt_open(h, "code-sessions-search", "", "", "", "");
  snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
           h->code_sessions.filter);
  h->host_prompt_cursor = strlen(h->host_prompt_text);
  h->redraw_needed = 1;
}

static int host_code_sessions_selected(Host *h, HostCodeSessionRow *out) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;
  int sel;

  if (!h || !out || !host_code_sessions_active(h))
    return 0;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  sel = h->code_sessions.selection;
  if (count <= 0 || sel < 0 || sel >= count)
    return 0;
  *out = rows[sel];
  return 1;
}

static int host_code_sessions_activate_selected(Host *h, const char *source) {
  HostCodeSessionRow row;
  int ok;

  if (!host_code_sessions_selected(h, &row))
    return 0;
  if (row.current) {
    printf("info code_sessions_action action=open id=\"%s\" result=current "
           "ok=1 no_mutation=1 source=%s\n", row.id,
           source ? source : "key");
    fflush(stdout);
    return 1;
  }
  if (row.closed) {
    char esc_sid[HOST_CODE_SESSIONS_ID_CAP * 2];
    char esc_ad[256];
    char fields[1024];

    if (json_escape_string(row.id, esc_sid, sizeof(esc_sid)) == 0) {
      if (row.adapter_id[0] &&
          json_escape_string(row.adapter_id, esc_ad, sizeof(esc_ad)) == 0)
        snprintf(fields, sizeof(fields),
                 "\"action\":\"attach\",\"session\":\"%s\",\"adapter_id\":\"%s\"",
                 esc_sid, esc_ad);
      else
        snprintf(fields, sizeof(fields),
                 "\"action\":\"attach\",\"session\":\"%s\"", esc_sid);
      ok = host_send_window_request(h, "code-session", fields);
      ok = ok && service_client_last_ok(h->svc);
    }
    else
      ok = 0;
    printf("info code_sessions_action action=open id=\"%s\" result=%s ok=%d "
           "no_mutation=%d source=%s\n", row.id, ok ? "reopening" : "failed",
           ok, ok ? 0 : 1, source ? source : "key");
    fflush(stdout);
    if (ok) {
      host_code_sessions_refresh(h, source ? source : "key");
      h->redraw_needed = 1;
    }
    return ok;
  }
  ok = host_session_select(h, row.id, source ? source : "code-sessions");
  printf("info code_sessions_action action=open id=\"%s\" result=%s ok=%d "
         "no_mutation=%d source=%s\n", row.id, ok ? "switched" : "failed",
         ok, ok ? 0 : 1, source ? source : "key");
  fflush(stdout);
  if (ok)
    h->redraw_needed = 1;
  return ok;
}

void host_code_sessions_delete_prompt(Host *h, const char *source) {
  HostCodeSessionRow row;

  if (!host_code_sessions_selected(h, &row)) {
    host_yell(h, "code-sessions", "No Code session selected");
    return;
  }
  if (row.current) {
    printf("info code_sessions_action action=delete id=\"%s\" result=current "
           "ok=0 no_mutation=1 source=%s\n", row.id,
           source ? source : "key");
    fflush(stdout);
    host_yell(h, "code-sessions", "Cannot delete the current Code session");
    return;
  }
  host_prompt_open(h, "code-sessions-delete", row.id, row.adapter_id,
                   row.title, "");
  printf("info code_sessions_delete_prompt id=\"%s\" source=%s\n", row.id,
         source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
}

void host_code_sessions_delete_confirm(Host *h, const char *session_id,
                                       const char *adapter_id,
                                       const char *source) {
  char esc_sid[HOST_CODE_SESSIONS_ID_CAP * 2];
  char esc_ad[256];
  char fields[1024];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !session_id || !session_id[0])
    return;
  if (json_escape_string(session_id, esc_sid, sizeof(esc_sid)) != 0)
    return;
  if (adapter_id && adapter_id[0]) {
    if (json_escape_string(adapter_id, esc_ad, sizeof(esc_ad)) != 0)
      return;
    snprintf(fields, sizeof(fields),
             "\"action\":\"delete\",\"session\":\"%s\",\"adapter_id\":\"%s\"",
             esc_sid, esc_ad);
  }
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"delete\",\"session\":\"%s\"", esc_sid);
  ok = host_send_window_request(h, "code-session", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info code_sessions_action action=delete id=\"%s\" ok=%d "
         "response_ok=%d code=%s no_mutation=%d source=%s\n",
         session_id, ok, response_ok, code ? code : "",
         response_ok ? 0 : 1, source ? source : "prompt");
  fflush(stdout);
  if (response_ok) {
    host_code_sessions_refresh(h, source ? source : "prompt");
    host_yell(h, "code-sessions", "Session deleted");
  }
  else {
    host_yell(h, "code-sessions", "Session delete failed");
  }
  h->redraw_needed = 1;
}

int host_code_sessions_hit_at(Host *h, double lx, double ly,
                              int *out_index) {
  const ServiceView *v;
  const ServicePane *p;
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int s;
  int bx, by;
  int x0, x1, y0, y1;
  int content_y0, content_rows, content_bottom;
  int row;
  int count;
  int total = 0;
  int truncated = 0;
  int index;

  if (out_index)
    *out_index = -1;
  if (!host_code_sessions_active(h) || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, NULL);
  if (!v || !p || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h + h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows > 1)
    content_rows--;
  if (content_rows < 1)
    content_rows = 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  ce = host_code_sessions_entry_for_pane(h, p);
  if (!ce)
    return 0;
  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  index = h->code_sessions.scroll + row;
  if (out_index && index >= 0 && index < count)
    *out_index = index;
  return 1;
}

int host_code_sessions_pointer_click(Host *h, double lx, double ly) {
  int index = -1;

  if (!host_code_sessions_active(h))
    return 0;
  if (!host_code_sessions_hit_at(h, lx, ly, &index))
    return 0;
  if (index >= 0) {
    host_code_sessions_select_index(h, index, "click", "pointer");
    (void)host_code_sessions_activate_selected(h, "pointer");
  }
  return 1;
}

int host_code_sessions_scroll_by(Host *h, int delta, const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int max_scroll;
  int before;

  if (!host_code_sessions_active(h) || delta == 0)
    return 0;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  if (count <= 0)
    return 0;
  body = host_code_sessions_body_rows(h);
  max_scroll = count > body ? count - body : 0;
  before = h->code_sessions.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->code_sessions.scroll = (int)want;
  }
  if (h->code_sessions.selection < h->code_sessions.scroll)
    h->code_sessions.selection = h->code_sessions.scroll;
  if (h->code_sessions.selection >= h->code_sessions.scroll + body)
    h->code_sessions.selection = h->code_sessions.scroll + body - 1;
  if (h->code_sessions.selection < 0)
    h->code_sessions.selection = 0;
  if (h->code_sessions.selection >= count)
    h->code_sessions.selection = count - 1;
  if (h->svc && h->code_sessions.scroll != before)
    host_builtin_scroll_sync_ui(h, h->code_sessions.scroll, source);
  printf("info code_sessions_scroll delta=%d total=%d count=%d scroll=%d "
         "old_scroll=%d selection=%d rows=%d moved=%d source=%s\n",
         delta, total, count, h->code_sessions.scroll, before,
         h->code_sessions.selection, body,
         h->code_sessions.scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  if (h->code_sessions.scroll != before)
    h->redraw_needed = 1;
  return h->code_sessions.scroll != before;
}

static void host_code_sessions_page(Host *h, int dir,
                                     const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int step;
  int before;

  if (!host_code_sessions_active(h) || dir == 0)
    return;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                     &total, &truncated);
  if (count <= 0) {
    (void)host_code_sessions_select_index(
        h, 0, dir > 0 ? "page-down" : "page-up", source ? source : "key");
    return;
  }
  body = host_code_sessions_body_rows(h);
  if (body < 1)
    body = 1;
  step = body > 1 ? body - 1 : 1;
  before = h->code_sessions.scroll;
  (void)host_code_sessions_scroll_by(h, dir > 0 ? step : -step,
                                     source ? source : "key");
  if (h->code_sessions.scroll == before)
    h->code_sessions.selection = dir > 0 ? count - 1 : 0;
  (void)host_code_sessions_select_index(
      h, h->code_sessions.selection, dir > 0 ? "page-down" : "page-up",
      source ? source : "key");
}

int host_code_sessions_page_key(Host *h, const char *seq,
                                const char *source) {
  int dir;

  if (!host_code_sessions_active(h) || !seq)
    return 0;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  host_code_sessions_page(h, dir, source ? source : "key");
  return 1;
}

int host_code_sessions_key(Host *h, const char *seq) {
  if (!host_code_sessions_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0) {
    host_code_sessions_move(h, 1, "next", "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_code_sessions_move(h, -1, "prev", "key");
    return 1;
  }
  if (host_code_sessions_page_key(h, seq, "key"))
    return 1;
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_code_sessions_select_index(h, 0, "home", "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_code_sessions_select_index(h, 0x7fffffff, "end", "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_code_sessions_activate_selected(h, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_code_sessions_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "t") == 0) {
    host_code_sessions_toggle_subagents(h, "key");
    return 1;
  }
  if (strcmp(seq, "c") == 0) {
    host_code_sessions_toggle_closed(h, "key");
    return 1;
  }
  if (strcmp(seq, "s") == 0 || strcmp(seq, "/") == 0) {
    host_code_sessions_search_prompt(h);
    return 1;
  }
  if (strcmp(seq, "d") == 0 || strcmp(seq, "x") == 0) {
    host_code_sessions_delete_prompt(h, "key");
    return 1;
  }
  if (strcmp(seq, "N") == 0) {
    char dir[1024];
    const ServiceViewEntry *ce =
        host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
    int ok;

    dir[0] = '\0';
    if (ce && host_entry_current_dir(h, ce, dir, sizeof(dir)) == 0)
      dir[0] = '\0';
    ok = host_open_code_new_prompt(h, "key", "");
    printf("info code_sessions_new ok=%d dir=\"%s\" source=key\n", ok, dir);
    fflush(stdout);
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

static int host_code_sessions_ci_find(const char *haystack,
                                     const char *needle) {
  size_t nl;
  int i;

  if (!haystack || !needle || !needle[0])
    return -1;
  nl = strlen(needle);
  for (i = 0; haystack[i]; i++) {
    size_t j;

    for (j = 0; j < nl; j++) {
      unsigned char a = (unsigned char)haystack[i + (int)j];
      unsigned char b = (unsigned char)needle[j];

      if (!a)
        return -1;
      if (tolower(a) != tolower(b))
        break;
    }
    if (j == nl)
      return i;
  }
  return -1;
}

const char *host_code_sessions_state_glyph(const char *state) {
  if (!state)
    return "";
  if (strcmp(state, "permission") == 0)
    return "\xE2\x9A\x91"; /* ⚑ */
  if (strcmp(state, "question") == 0)
    return "?";
  if (strcmp(state, "error") == 0)
    return "!";
  if (strcmp(state, "tool-error") == 0)
    return "x";
  if (strcmp(state, "running") == 0)
    return "\xE2\x97\x8C"; /* ◌ */
  if (strcmp(state, "done") == 0)
    return "\xE2\x9C\x94"; /* ✔ */
  if (strcmp(state, "stopped") == 0)
    return "\xE2\x96\xAA"; /* ▪ */
  return "";
}

static HostColor host_code_sessions_state_color(const HostPalette *pal,
                                                const char *state) {
  if (!pal)
    return (HostColor){0, 0, 0};
  if (!state)
    return pal->text_dim;
  if (strcmp(state, "error") == 0 || strcmp(state, "tool-error") == 0)
    return pal->syntax[SYN_ERROR];
  if (strcmp(state, "permission") == 0 || strcmp(state, "question") == 0)
    return pal->syntax[SYN_NUMBER];
  if (strcmp(state, "running") == 0)
    return pal->syntax[SYN_KEYWORD];
  if (strcmp(state, "done") == 0)
    return pal->syntax[SYN_STRING];
  return pal->text_dim;
}

static void host_code_sessions_draw_text(Host *h, ShmBuffer *b,
                                         const char *text, size_t len,
                                         double x, double baseline,
                                         double clip_x0, double clip_y0,
                                         double clip_x1, double clip_y1,
                                         HostColor color, int bold) {
  if (!text || len == 0)
    return;
  if (bold)
    draw_text_run_scaled(h, b, text, len, x, baseline, 1.0, 1,
                         (int)clip_x0, (int)clip_y0, (int)clip_x1,
                         (int)clip_y1, color);
  else
    draw_text_run(h, b, text, len, x, baseline, (int)clip_x0, (int)clip_y0,
                  (int)clip_x1, (int)clip_y1, color, 0);
}

static void host_code_sessions_draw_cell(Host *h, ShmBuffer *b,
                                         const char *text, double x,
                                         double col_w, double baseline,
                                         double y0, double y1,
                                         HostColor base, HostColor hl,
                                         const char *filter, int bold) {
  int idx;
  size_t flen;
  double mx;

  if (!text || !text[0] || col_w <= 0.0)
    return;
  host_code_sessions_draw_text(h, b, text, strlen(text), x, baseline, x, y0,
                               x + col_w, y1, base, bold);
  if (!filter || !filter[0] || h->cell_w <= 0.0)
    return;
  idx = host_code_sessions_ci_find(text, filter);
  if (idx < 0)
    return;
  mx = x + (double)display_width_segment(text, (size_t)idx, NULL) *
              h->cell_w;
  if (mx >= x + col_w)
    return;
  flen = strlen(filter);
  host_code_sessions_draw_text(h, b, text + idx, flen, mx, baseline, mx, y0,
                               x + col_w, y1, hl, bold);
}

void host_code_sessions_draw_pane(Host *h, ShmBuffer *b,
                                  const ServicePane *p, int x0, int y0,
                                  int x1, int y1, int content_y0,
                                  int content_rows, int has_tabs,
                                  int focused) {
  const HostPalette *pal = host_palette(h);
  const ServiceViewEntry *ce;
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  int s = h && h->scale > 0 ? h->scale : 1;
  int count;
  int total = 0;
  int truncated = 0;
  int content_bottom;
  int body_rows;
  int avail_cols;
  int id_w;
  int msg_w;
  double cell_w;
  double pad_x;
  double id_x;
  double first_x;
  double last_x;
  double right_x;
  int row;

  if (!h || !p || !b)
    return;
  ce = host_code_sessions_entry_for_pane(h, p);
  if (!ce)
    return;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  cell_w = h->cell_w > 0.0 ? h->cell_w : 8.0;
  pad_x = (double)(x0 + 4 * s);
  right_x = (double)(x1 - 2 * s);
  avail_cols = (int)((right_x - pad_x) / cell_w);
  if (avail_cols < 40)
    avail_cols = 40;
  id_w = 9;
  msg_w = (avail_cols - id_w - 6) / 2;
  if (msg_w < 10)
    msg_w = 10;
  if (msg_w > 64)
    msg_w = 64;
  id_x = pad_x + 2.0 * cell_w;
  first_x = id_x + (double)(id_w + 2) * cell_w;
  last_x = first_x + (double)(msg_w + 2) * cell_w;
  body_rows = content_rows > 1 ? content_rows - 1 : 0;
  /* Header row with a filled band and column labels (Bred-like grid). */
  buf_fill_color(b, x0 + 2 * s, content_y0, x1 - 2 * s,
                 content_y0 + h->line_h, pal->status_bg);
  {
    double hb = (double)content_y0 + (double)h->ascent_px;

    draw_text_run(h, b, "ID", 2, id_x, hb, (int)id_x, content_y0,
                  (int)(first_x - cell_w), content_y0 + h->line_h,
                  pal->text_emph, 0);
    draw_text_run(h, b, "FIRST MESSAGE", 13, first_x, hb, (int)first_x,
                  content_y0, (int)(last_x - cell_w), content_y0 + h->line_h,
                  pal->text_emph, 0);
    draw_text_run(h, b, "LATEST MESSAGE", 14, last_x, hb, (int)last_x,
                  content_y0, (int)right_x, content_y0 + h->line_h,
                  pal->text_emph, 0);
  }
  if (body_rows <= 0)
    return;
  if (count <= 0) {
    const char *msg = h->code_sessions.filter[0]
                          ? "(no matching Code sessions)"
                          : "(no Code sessions)";

    draw_text_run(h, b, msg, strlen(msg), pad_x,
                  (double)(content_y0 + h->line_h) + (double)h->ascent_px,
                  x0, content_y0 + h->line_h, x1, content_bottom,
                  pal->text_dim, 0);
    return;
  }
  for (row = 0; row < body_rows; row++) {
    int idx = h->code_sessions.scroll + row;
    int row_y = content_y0 + (row + 1) * h->line_h;
    const char *sid;
    const char *first;
    const char *last;
    const char *glyph;
    double baseline;
    HostColor msg_fg;
    HostColor id_base;
    int selected;
    int current;
    int row_bold;
    int row_pad_y = 2 * s;

    if (idx < 0 || idx >= count)
      break;
    selected = idx == h->code_sessions.selection;
    current = rows[idx].current ? 1 : 0;
    row_bold = current;
    if (selected)
      buf_fill_color(b, x0 + 2 * s, row_y + row_pad_y, x1 - 2 * s,
                     row_y + h->line_h - row_pad_y,
                     pal->overlay_selected_bg);
    baseline = (double)row_y + (double)h->ascent_px;
    sid = rows[idx].id;
    if (strncmp(sid, "ses_", 4) == 0)
      sid += 4;
    msg_fg = selected || current ? pal->text_emph
             : (rows[idx].closed && !rows[idx].running ? pal->text_dim
                                                        : pal->text_primary);
    id_base = selected ? pal->text_emph
              : (current ? pal->syntax[SYN_KEYWORD] : pal->text_dim);
    /* One leading glyph per row: a live session's state replaces `+` (which
     * remains only for an idle open session); closed history keeps `-`/`~`,
     * with `~` itself meaning running. Current stays bold/accent, no marker. */
    glyph = rows[idx].closed ? "" : host_code_sessions_state_glyph(rows[idx].state);
    if (glyph[0])
      host_code_sessions_draw_text(h, b, glyph, strlen(glyph), pad_x,
                                   baseline, pad_x, row_y, id_x,
                                   row_y + h->line_h,
                                   host_code_sessions_state_color(
                                       pal, rows[idx].state),
                                   row_bold);
    else if (rows[idx].closed && rows[idx].running)
      host_code_sessions_draw_text(h, b, "~", 1, pad_x, baseline, pad_x,
                                   content_y0 + h->line_h, id_x,
                                   content_bottom, pal->syntax[SYN_KEYWORD],
                                   0);
    else if (rows[idx].closed)
      host_code_sessions_draw_text(h, b, "-", 1, pad_x, baseline, pad_x,
                                   content_y0 + h->line_h, id_x,
                                   content_bottom, pal->text_dim, 0);
    else if (!current)
      host_code_sessions_draw_text(h, b, "+", 1, pad_x, baseline, pad_x,
                                   content_y0 + h->line_h, id_x,
                                   content_bottom, pal->syntax[SYN_STRING],
                                   0);
    host_code_sessions_draw_cell(h, b, sid, id_x, (double)id_w * cell_w,
                                 baseline, row_y, row_y + h->line_h, id_base,
                                 pal->syntax[SYN_KEYWORD],
                                 h->code_sessions.filter, row_bold);
    first = rows[idx].first_message[0] ? rows[idx].first_message
                                       : rows[idx].title;
    last = rows[idx].last_message;
    host_code_sessions_draw_cell(h, b, first, first_x,
                                 (double)msg_w * cell_w, baseline, row_y,
                                 row_y + h->line_h, msg_fg,
                                 pal->syntax[SYN_KEYWORD],
                                 h->code_sessions.filter, row_bold);
    host_code_sessions_draw_cell(h, b, last, last_x,
                                 (double)msg_w * cell_w, baseline, row_y,
                                 row_y + h->line_h,
                                 pal->syntax[SYN_STRING],
                                 pal->syntax[SYN_KEYWORD],
                                 h->code_sessions.filter, row_bold);
  }
}

int host_code_sessions_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    (void)host_code_sessions_open(h, "script");
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_CODE_SESSIONS, "script",
                            "close");
  }
  else if (strcmp(action, "status") == 0) {
    host_code_sessions_log_status(h, "script");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    (void)host_code_sessions_refresh(h, "script");
  }
  else if (strcmp(action, "toggle") == 0 ||
           strcmp(action, "subagents") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_toggle_subagents(h, "script");
  }
  else if (strcmp(action, "toggle-closed") == 0 ||
           strcmp(action, "closed") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_toggle_closed(h, "script");
  }
  else if (strcmp(action, "filter") == 0 ||
           strcmp(action, "search") == 0) {
    char *text = trim_script_rest(c);

    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_set_filter(h, text, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_move(h, strcmp(action, "next") == 0 ? 1 : -1, action,
                            "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int dir = strcmp(action, "page-down") == 0 ? 1 : -1;

    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_page(h, dir, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_select_index(h, 0, "home", "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_select_index(h, 0x7fffffff, "end", "script");
  }
  else if (strcmp(action, "select") == 0) {
    char *target = trim_script_rest(c);
    const ServiceViewEntry *ce;
    HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
    int count;
    int total = 0;
    int truncated = 0;
    int found = -1;
    int i;

    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
    count = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                       &total, &truncated);
    if (target[0]) {
      char *end = NULL;
      long n = strtol(target, &end, 10);

      if (end && *end == '\0') {
        if (n >= 0 && n < count)
          found = (int)n;
      }
      else {
        for (i = 0; i < count; i++) {
          if (strcmp(rows[i].id, target) == 0 ||
              strcmp(rows[i].title, target) == 0) {
            found = i;
            break;
          }
        }
      }
    }
    if (found >= 0)
      host_code_sessions_select_index(h, found, "select", "script");
    else
      printf("info code_sessions_select ok=0 reason=not_found count=%d "
             "source=script\n", count);
  }
  else if (strcmp(action, "activate") == 0 ||
           strcmp(action, "enter") == 0 ||
           strcmp(action, "open-selected") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    (void)host_code_sessions_activate_selected(h, "script");
  }
  else if (strcmp(action, "delete") == 0) {
    HostCodeSessionRow row;

    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    if (host_code_sessions_selected(h, &row))
      host_code_sessions_delete_confirm(h, row.id, row.adapter_id, "script");
  }
  else if (strcmp(action, "prompt-delete") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_delete_prompt(h, "script");
  }
  else if (strcmp(action, "prompt-search") == 0) {
    if (!host_code_sessions_active(h))
      (void)host_code_sessions_open(h, "script");
    host_code_sessions_search_prompt(h);
  }
  else if (strcmp(action, "bury") == 0) {
    HostCmdResult br = host_service_bury_action(h, "script");

    if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
      return -1;
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

int host_describe_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE;
}


static const ServicePane *host_describe_target_pane(Host *h) {
  const ServiceView *v;

  if (!h || !h->svc)
    return NULL;
  if (host_describe_active(h))
    return host_special_target_pane(h);
  v = service_client_view(h->svc);
  return v ? service_active_pane(v) : NULL;
}


static void host_describe_dirname(const char *path, char *out, size_t cap) {
  const char *slash;
  size_t n;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!path || !path[0])
    return;
  slash = strrchr(path, '/');
  if (!slash) {
    snprintf(out, cap, "%s", ".");
    return;
  }
  n = (size_t)(slash - path);
  if (n == 0) {
    snprintf(out, cap, "%s", "/");
    return;
  }
  if (n >= cap)
    n = cap - 1;
  memcpy(out, path, n);
  out[n] = '\0';
}


static int host_describe_gather(Host *h, HostDescribeTarget *t) {
  if (!t)
    return 0;
  memset(t, 0, sizeof(*t));
  if (!h)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p;
    const ServiceViewEntry *e = NULL;

    if (!v)
      return 0;
    p = host_describe_target_pane(h);
    if (h->describe.target_view[0])
      e = service_view_find_entry(v, h->describe.target_view);
    if (!e)
      e = service_active_entry(v);
    if (e) {
      const char *path = "";
      int compile;

      host_mode_info_for_entry_ctx(h, e, &t->mi);
      t->var_modified = e->modified ? 1 : 0;
      snprintf(t->var_surface, sizeof(t->var_surface), "%s",
               e->surface ? e->surface : (e->kind ? e->kind : ""));
      snprintf(t->var_kind, sizeof(t->var_kind), "%s",
               e->kind ? e->kind : "");
      snprintf(t->var_view, sizeof(t->var_view), "%s",
               e->id ? e->id : "");
      if (e->kind && strcmp(e->kind, "editable") == 0) {
        t->var_has_point = 1;
        t->var_point_line = e->point_line;
        t->var_point_col = e->point_col;
      }
      if (host_entry_is_dir(e)) {
        path = e->listing_path ? e->listing_path : "";
        host_buffers_copy_safe(t->name, sizeof(t->name),
                               e->title ? e->title : path);
        host_buffers_copy_safe(t->file, sizeof(t->file), "");
        host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "dir");
        host_buffers_copy_safe(t->dir, sizeof(t->dir), path);
        host_buffers_copy_safe(t->path, sizeof(t->path), path);
      }
      else if (host_entry_is_code(e)) {
        const char *sess = e->session_id ? e->session_id : "";

        host_buffers_copy_safe(t->name, sizeof(t->name),
                               e->title ? e->title : sess);
        host_buffers_copy_safe(t->file, sizeof(t->file), "");
        host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "code");
        host_buffers_copy_safe(t->dir, sizeof(t->dir), "");
        host_buffers_copy_safe(t->path, sizeof(t->path), sess);
      }
      else if (host_entry_is_output(e)) {
        compile = (e->surface && strcmp(e->surface, "compile") == 0) ||
                  (e->output_kind && strcmp(e->output_kind, "compile") == 0);

        host_buffers_copy_safe(t->name, sizeof(t->name),
                               e->title ? e->title : (compile ? "Compile"
                                                              : "Shell"));
        host_buffers_copy_safe(t->file, sizeof(t->file), "");
        host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "output");
        host_buffers_copy_safe(t->dir, sizeof(t->dir),
                               e->output_cwd ? e->output_cwd : "");
        host_buffers_copy_safe(t->path, sizeof(t->path),
                               e->output_cwd ? e->output_cwd : "");
      }
      else if (host_entry_is_editable(e)) {
        const char *bpath = (e->buffer_name && e->buffer_name[0])
                                ? e->buffer_name
                                : (e->title ? e->title : "");

        host_buffers_copy_safe(t->name, sizeof(t->name),
                               e->title ? e->title
                                        : host_buffers_basename(bpath));
        host_buffers_copy_safe(t->file, sizeof(t->file), bpath);
        host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "file");
        host_describe_dirname(bpath, t->dir, sizeof(t->dir));
        host_buffers_copy_safe(t->path, sizeof(t->path), bpath);
      }
      else {
        host_buffers_copy_safe(t->name, sizeof(t->name),
                               e->title ? e->title : (e->id ? e->id : ""));
        host_buffers_copy_safe(t->file, sizeof(t->file), "");
        host_buffers_copy_safe(t->file_type, sizeof(t->file_type),
                               e->kind ? e->kind
                                       : (e->surface ? e->surface : "view"));
        host_buffers_copy_safe(t->dir, sizeof(t->dir), "");
        host_buffers_copy_safe(t->path, sizeof(t->path),
                               e->title ? e->title : "");
      }
      (void)p;
      host_mode_comment_tokens(t->mi.lang, t->comment_line,
                               sizeof(t->comment_line), t->comment_block,
                               sizeof(t->comment_block));
      return 1;
    }
    if (v->n_panes == 0 && v->has_buffer) {
      const char *name = v->buffer_name ? v->buffer_name : "";

      host_mode_from_syntax(host_view_buffer_effective_language(h, v),
                            "editable", v->modified ? 1 : 0, &t->mi);
      host_buffers_copy_safe(t->name, sizeof(t->name),
                             host_buffers_basename(name));
      host_buffers_copy_safe(t->file, sizeof(t->file), name);
      host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "file");
      host_describe_dirname(name, t->dir, sizeof(t->dir));
      host_buffers_copy_safe(t->path, sizeof(t->path), name);
      t->var_modified = v->modified ? 1 : 0;
      snprintf(t->var_surface, sizeof(t->var_surface), "%s", "window");
      snprintf(t->var_kind, sizeof(t->var_kind), "%s", "editable");
      snprintf(t->var_view, sizeof(t->var_view), "%s", "");
      host_mode_comment_tokens(t->mi.lang, t->comment_line,
                               sizeof(t->comment_line), t->comment_block,
                               sizeof(t->comment_block));
      return 1;
    }
    return 0;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    const char *name = slice_current_name(h->core);
    int line = 0;
    int col = 0;

    name = name ? name : "";
    host_mode_from_syntax(host_core_effective_language(h), "core",
                          slice_current_modified(h->core) ? 1 : 0, &t->mi);
    host_buffers_copy_safe(t->name, sizeof(t->name),
                           host_buffers_basename(name));
    host_buffers_copy_safe(t->file, sizeof(t->file), name);
    host_buffers_copy_safe(t->file_type, sizeof(t->file_type), "file");
    host_describe_dirname(name, t->dir, sizeof(t->dir));
    host_buffers_copy_safe(t->path, sizeof(t->path), name);
    t->var_modified = slice_current_modified(h->core) ? 1 : 0;
    snprintf(t->var_surface, sizeof(t->var_surface), "%s", "core");
    snprintf(t->var_kind, sizeof(t->var_kind), "%s", "core");
    snprintf(t->var_view, sizeof(t->var_view), "%s", name);
    core_cursor_line_col(h, &line, &col);
    t->var_has_point = 1;
    t->var_point_line = line + 1;
    t->var_point_col = col + 1;
    host_mode_comment_tokens(t->mi.lang, t->comment_line,
                             sizeof(t->comment_line), t->comment_block,
                             sizeof(t->comment_block));
    return 1;
  }
  return 0;
}


static void host_describe_add_line(char lines[][HOST_DESCRIBE_LINE_CAP],
                                   int max, int *count, const char *fmt, ...) {
  va_list ap;

  if (!lines || !count || max <= 0 || *count >= max || !fmt)
    return;
  va_start(ap, fmt);
  vsnprintf(lines[*count], HOST_DESCRIBE_LINE_CAP, fmt, ap);
  va_end(ap);
  (*count)++;
}


static int host_describe_build_lines(Host *h, HostDescribeTarget *t,
                                     char lines[][HOST_DESCRIBE_LINE_CAP],
                                     int max) {
  int n = 0;
  int i;
  const char *space = " ";

  if (!t || !lines || max <= 0)
    return 0;
  if (!host_describe_gather(h, t))
    return 0;
  host_describe_add_line(lines, max, &n, "%s", "Buffer Details");
  host_describe_add_line(lines, max, &n, "%s", "");
  host_describe_add_line(lines, max, &n, "Buffer Name: %s",
                         t->name[0] ? t->name : "-");
  host_describe_add_line(lines, max, &n, "Buffer File: %s",
                         t->file[0] ? t->file : "-");
  host_describe_add_line(lines, max, &n, "Buffer File Type: %s",
                         t->file_type[0] ? t->file_type : "-");
  host_describe_add_line(lines, max, &n, "Buffer Dir: %s",
                         t->dir[0] ? t->dir : "-");
  host_describe_add_line(lines, max, &n, "Buffer Path: %s",
                         t->path[0] ? t->path : "-");
  host_describe_add_line(lines, max, &n, "Mode Name: %s", t->mi.mode_name);
  host_describe_add_line(lines, max, &n, "Mode Key: %s", t->mi.mode_key);
  host_describe_add_line(lines, max, &n, "Mode Backend Lang: %s",
                         t->mi.lang[0] ? t->mi.lang : "-");
  host_describe_add_line(lines, max, &n, "Comment Token: Line: %s",
                         t->comment_line[0] ? t->comment_line : "-");
  host_describe_add_line(lines, max, &n, "Comment Token: Block: %s",
                         t->comment_block[0] ? t->comment_block : "-");
  host_describe_add_line(lines, max, &n, "Mode Icon Name: %s",
                         t->mi.icon_name[0] ? t->mi.icon_name : "-");
  host_describe_add_line(lines, max, &n, "Minor Modes: %s", "(none)");
  host_describe_add_line(lines, max, &n, "%s", "");
  host_describe_add_line(lines, max, &n, "%s", "Options");
  if (h && h->options.count > 0) {
    for (i = 0; i < h->options.count; i++) {
      const HostOption *o = &h->options.items[i];
      char disp[HOST_OPTION_DISPLAY_CAP];

      host_option_display_text(o, disp, sizeof(disp));
      host_describe_add_line(lines, max, &n, "  %s: %s (%s)", o->name,
                             disp[0] ? disp : "-", o->type);
    }
  }
  else
    host_describe_add_line(lines, max, &n, "  %s", "(none)");
  host_describe_add_line(lines, max, &n, "%s", "");
  host_describe_add_line(lines, max, &n, "%s", "Vars");
  host_describe_add_line(lines, max, &n, "  surface: %s",
                         t->var_surface[0] ? t->var_surface : space);
  host_describe_add_line(lines, max, &n, "  kind: %s",
                         t->var_kind[0] ? t->var_kind : space);
  host_describe_add_line(lines, max, &n, "  view: %s",
                         t->var_view[0] ? t->var_view : space);
  host_describe_add_line(lines, max, &n, "  modified: %d",
                         t->var_modified);
  if (t->var_has_point)
    host_describe_add_line(lines, max, &n, "  point: %d:%d",
                           t->var_point_line, t->var_point_col);
  return n;
}


static int host_describe_body_rows(Host *h) {
  int rows;

  if (!h)
    return 1;
  if (h->svc) {
    const ServicePane *p = host_describe_target_pane(h);

    if (p)
      rows = host_pane_content_rows(h, p);
    else
      rows = host_local_content_rows(h);
  }
  else
    rows = host_local_content_rows(h);
  if (rows < 1)
    rows = 1;
  return rows;
}


static void host_describe_clamp(Host *h, int *lines_out,
                                HostDescribeTarget *t_out,
                                int *scroll_out, int *rows_out) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n;
  int rows;
  int max_scroll;

  n = host_describe_active(h)
          ? host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES)
          : 0;
  rows = host_describe_body_rows(h);
  max_scroll = n > rows ? n - rows : 0;
  if (h) {
    if (h->describe.scroll < 0)
      h->describe.scroll = 0;
    if (h->describe.scroll > max_scroll)
      h->describe.scroll = max_scroll;
  }
  if (lines_out)
    *lines_out = n;
  if (t_out)
    *t_out = t;
  if (scroll_out)
    *scroll_out = h ? h->describe.scroll : 0;
  if (rows_out)
    *rows_out = rows;
}


static void host_describe_log_lines(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n;
  int i;

  n = h && host_describe_active(h)
          ? host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES)
          : 0;
  for (i = 0; i < n; i++) {
    char esc[HOST_DESCRIBE_LINE_CAP * 2];

    log_escape_text(lines[i], esc, sizeof(esc));
    printf("info describe_buffer_line index=%d text=\"%s\" source=%s\n",
           i, esc, source ? source : "");
  }
  fflush(stdout);
}


static void host_describe_log_status(Host *h, const char *source) {
  char vbuf[160] = "";
  int n = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_describe_active(h)) {
    printf("info describe_buffer_status active=0 pane= target_view= "
           "surface=- mode_key=- lang=- icon=- lines=0 scroll=0 rows=%d "
           "source=%s\n",
           host_describe_body_rows(h), source ? source : "");
    fflush(stdout);
    return;
  }
  host_describe_clamp(h, &n, NULL, &scroll, &rows);
  log_escape_text(h->describe.target_view, vbuf, sizeof(vbuf));
  printf("info describe_buffer_status active=1 pane=%s target_view=\"%s\" "
         "surface=%s mode_key=%s lang=%s icon=%s lines=%d scroll=%d rows=%d "
         "source=%s\n",
         h->special.pane, vbuf,
         h->describe.surface[0] ? h->describe.surface : "-",
         h->describe.mode_key[0] ? h->describe.mode_key : "-",
         h->describe.lang[0] ? h->describe.lang : "-",
         h->describe.icon_name[0] ? h->describe.icon_name : "-",
         n, scroll, rows, source ? source : "");
  fflush(stdout);
}


static void host_describe_close_ui(Host *h, const char *source,
                                   const char *action) {
  int n = 0;
  int scroll = 0;

  if (!host_describe_active(h))
    return;
  host_describe_clamp(h, &n, NULL, &scroll, NULL);
  printf("info describe_buffer_close action=%s pane=%s target_view=\"%s\" "
         "lines=%d scroll=%d source=%s\n",
         action ? action : "close", h->special.pane,
         h->describe.target_view, n, scroll, source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->describe.target_view[0] = '\0';
    h->describe.scroll = 0;
    h->describe.last_lines = 0;
    h->describe.surface[0] = '\0';
    h->describe.mode_key[0] = '\0';
    h->describe.lang[0] = '\0';
    h->describe.icon_name[0] = '\0';
  }
  h->describe.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


int host_describe_buffer_open(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n = 0;
  int was;
  int rows;
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceViewEntry *e = NULL;
  char vbuf[160] = "";

  if (!h || (!h->svc && !h->core))
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "describe", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "describe");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "describe", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "describe", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "describe", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "describe", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "describe", "close");
  if (h->svc) {
    char target_id[HOST_BUFFERS_VIEW_CAP] = "";

    v = service_client_view(h->svc);
    if (!v)
      return 0;
    p = service_active_pane(v);
    e = service_active_entry(v);
    if ((!p || !p->id) && !(v->n_panes == 0 && v->has_buffer)) {
      printf("info describe_buffer_open ok=0 active=0 reason=no_pane "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (e && host_builtin_entry_kind(e) == HOST_SPECIAL_VIEW_DESCRIBE)
      snprintf(target_id, sizeof(target_id), "%s", h->describe.target_view);
    else if (e && e->id)
      snprintf(target_id, sizeof(target_id), "%s", e->id);
    was = host_special_builtin_live(h, HOST_SPECIAL_VIEW_DESCRIBE);
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_DESCRIBE, source,
                              "open", 0)) {
      printf("info describe_buffer_open ok=0 active=0 reason=service_error "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    snprintf(h->describe.target_view, sizeof(h->describe.target_view), "%s",
             target_id);
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  }
  else {
    was = host_describe_active(h);
    if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE) {
      if (p && p->id)
        host_special_add_pane(h, p->id);
    }
    else
      host_special_begin(h, HOST_SPECIAL_VIEW_DESCRIBE,
                         p && p->id ? p->id : NULL);
    if (p && p->id)
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    else
      h->special.pane[0] = '\0';
    h->describe.target_view[0] = '\0';
  }
  if (!was)
    h->describe.scroll = 0;
  h->describe.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  n = host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES);
  if (n <= 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DESCRIBE, source, "close");
    else
      host_describe_close_ui(h, source, "close");
    printf("info describe_buffer_open ok=0 active=0 reason=no_buffer "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  snprintf(h->describe.surface, sizeof(h->describe.surface), "%s",
           t.mi.surface);
  snprintf(h->describe.mode_key, sizeof(h->describe.mode_key), "%s",
           t.mi.mode_key);
  snprintf(h->describe.lang, sizeof(h->describe.lang), "%s", t.mi.lang);
  snprintf(h->describe.icon_name, sizeof(h->describe.icon_name), "%s",
           t.mi.icon_name);
  h->describe.last_lines = n;
  host_describe_clamp(h, &n, &t, NULL, &rows);
  log_escape_text(h->describe.target_view, vbuf, sizeof(vbuf));
  printf("info describe_buffer_open ok=1 active=1 pane=%s target_view=\"%s\" "
         "surface=%s mode_key=%s lang=%s icon=%s lines=%d scroll=%d rows=%d "
         "refreshed=%d source=%s\n",
         h->special.pane, vbuf, t.mi.surface, t.mi.mode_key,
         t.mi.lang[0] ? t.mi.lang : "-", t.mi.icon_name, n,
         h->describe.scroll, rows, was ? 1 : 0, source ? source : "");
  fflush(stdout);
  host_describe_log_lines(h, source ? source : "open");
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE);
  (void)e;
  h->redraw_needed = 1;
  return 1;
}


static int host_describe_refresh(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n;
  int rows;

  if (!host_describe_active(h))
    return 0;
  n = host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES);
  if (n > 0) {
    snprintf(h->describe.surface, sizeof(h->describe.surface), "%s",
             t.mi.surface);
    snprintf(h->describe.mode_key, sizeof(h->describe.mode_key), "%s",
             t.mi.mode_key);
    snprintf(h->describe.lang, sizeof(h->describe.lang), "%s", t.mi.lang);
    snprintf(h->describe.icon_name, sizeof(h->describe.icon_name), "%s",
             t.mi.icon_name);
  }
  h->describe.last_lines = n;
  host_describe_clamp(h, &n, &t, NULL, &rows);
  printf("info describe_buffer_refresh ok=1 pane=%s target_view=\"%s\" "
         "surface=%s mode_key=%s lang=%s icon=%s lines=%d scroll=%d rows=%d "
         "source=%s\n",
         h->special.pane, h->describe.target_view,
         t.mi.surface, t.mi.mode_key, t.mi.lang[0] ? t.mi.lang : "-",
         t.mi.icon_name, n, h->describe.scroll, rows,
         source ? source : "");
  fflush(stdout);
  host_describe_log_lines(h, source ? source : "refresh");
  h->redraw_needed = 1;
  return 1;
}


int host_describe_scroll_by(Host *h, int delta, const char *source) {
  int n = 0;
  int rows = 0;
  int before;
  int max_scroll;

  if (!host_describe_active(h) || delta == 0)
    return 0;
  host_describe_clamp(h, &n, NULL, NULL, &rows);
  max_scroll = n > rows ? n - rows : 0;
  before = h->describe.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->describe.scroll = (int)want;
  }
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->describe.scroll, source);
  printf("info describe_buffer_scroll action=scroll delta=%d lines=%d "
         "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s\n",
         delta, n, h->describe.scroll, before, rows, max_scroll,
         h->describe.scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE);
  if (h->describe.scroll != before)
    h->redraw_needed = 1;
  return h->describe.scroll != before;
}


int host_describe_page_key(Host *h, const char *seq,
                                  const char *source) {
  int body;
  int dir;

  if (!host_describe_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = host_describe_body_rows(h);
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_describe_scroll_by(h, dir > 0 ? body : -body,
                          source ? source : "key");
  return 1;
}


int host_describe_key(Host *h, const char *seq) {
  int body;

  if (!host_describe_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_describe_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_describe_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_describe_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_describe_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_describe_page_key(h, seq, "key"))
    return 1;
  body = host_describe_body_rows(h);
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_describe_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_describe_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_describe_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_describe_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


int host_describe_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_describe_buffer_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DESCRIBE, "script",
                            "close");
    else
      host_describe_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_describe_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_describe_active(h) &&
        !host_describe_buffer_open(h, "script"))
      return -1;
    (void)host_describe_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_describe_log_status(h, "script");
    host_describe_log_lines(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_describe_active(h))
      (void)host_describe_buffer_open(h, "script");
    host_describe_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_describe_active(h))
      (void)host_describe_buffer_open(h, "script");
    host_describe_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body;

    if (!host_describe_active(h))
      (void)host_describe_buffer_open(h, "script");
    body = host_describe_body_rows(h);
    if (body > 1)
      body--;
    host_describe_scroll_by(h,
                            strcmp(action, "page-down") == 0 ? body : -body,
                            "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_describe_active(h))
      (void)host_describe_buffer_open(h, "script");
    host_describe_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_describe_active(h))
      (void)host_describe_buffer_open(h, "script");
    host_describe_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


static void host_describe_draw_lines(Host *h, ShmBuffer *b,
                                     char lines[][HOST_DESCRIBE_LINE_CAP],
                                     int n, int scroll, int x0, int y0,
                                     int x1, int y1, int content_y0,
                                     int content_rows) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int row;

  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  if (n <= 0) {
    const char *msg = "(no buffer details)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0,
                  content_y0, x1, content_bottom, pal->text_dim, 0);
    return;
  }
  if (scroll < 0)
    scroll = 0;
  for (row = 0; row < content_rows; row++) {
    int idx = scroll + row;
    int row_y = content_y0 + row * h->line_h;
    double baseline = (double)row_y + (double)h->ascent_px;
    int heading;

    if (idx < 0 || idx >= n)
      break;
    if (!lines[idx][0])
      continue;
    heading = strcmp(lines[idx], "Buffer Details") == 0 ||
              strcmp(lines[idx], "Options") == 0 ||
              strcmp(lines[idx], "Vars") == 0;
    draw_text_run(h, b, lines[idx], strlen(lines[idx]),
                  (double)(x0 + 4 * s), baseline, x0, content_y0, x1,
                  content_bottom,
                  heading ? pal->text_emph : pal->text_primary, 0);
  }
  (void)y0;
}


void host_describe_draw_pane(Host *h, ShmBuffer *b,
                                    const ServicePane *p, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows, int has_tabs,
                                    int focused) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n;
  int scroll;

  if (!host_describe_active(h) || !p || !b)
    return;
  (void)has_tabs;
  (void)focused;
  n = host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES);
  host_describe_clamp(h, &n, NULL, &scroll, NULL);
  host_describe_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1,
                           content_y0, content_rows);
}


void host_describe_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n;
  int scroll;
  int rows;
  int s = h && h->scale > 0 ? h->scale : 1;
  int x0;
  int x1;
  int y0;
  int y1;

  if (!host_describe_active(h) || !b)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      return;
  }
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->background);
  n = host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES);
  scroll = h->describe.scroll;
  rows = h->line_h > 0 ? (y1 - y0) / h->line_h : 1;
  if (rows < 1)
    rows = 1;
  if (n > rows) {
    if (scroll > n - rows)
      scroll = n - rows;
  }
  else
    scroll = 0;
  if (scroll < 0)
    scroll = 0;
  h->describe.scroll = scroll;
  host_describe_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1, y0,
                           rows);
  (void)s;
}


void host_describe_status_text(Host *h, char *out, size_t cap,
                                      int log_safe) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  HostDescribeTarget t;
  int n = 0;
  int scroll;
  int rows;

  if (!h || !out || cap == 0)
    return;
  out[0] = '\0';
  n = host_describe_build_lines(h, &t, lines, HOST_DESCRIBE_MAX_LINES);
  host_describe_clamp(h, &n, NULL, &scroll, &rows);
  (void)log_safe;
  (void)scroll;
  (void)rows;
  if (t.name[0])
    snprintf(out, cap, "Help: Buffer  %s", t.name);
  else if (log_safe && h->describe.target_view[0])
    snprintf(out, cap, "Help: Buffer");
  else if (t.mi.valid && t.mi.mode_name[0])
    snprintf(out, cap, "Help: Buffer  %s", t.mi.mode_name);
  else
    snprintf(out, cap, "Help: Buffer");
}


/* ---------- About help special view (C-h a / C-h C-a / "about") ---------- */

int host_about_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_ABOUT;
}


static int host_help_body_rows(Host *h, const ServicePane *p) {
  int rows = 1;

  if (p)
    rows = host_pane_content_rows(h, p);
  else
    rows = h ? host_local_content_rows(h) : 1;
  if (rows < 1)
    rows = 1;
  return rows;
}


#define HOST_ABOUT_MAX_LINKS 8
#define HOST_ABOUT_PATH_CAP 4096
#define HOST_ABOUT_LINK_DIR 1
#define HOST_ABOUT_LINK_FILE 2

typedef struct {
  int line;
  int byte_start;
  int byte_len;
  int kind;
  const char *target;
  char path[HOST_ABOUT_PATH_CAP];
} HostAboutLink;

typedef struct {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  HostAboutLink links[HOST_ABOUT_MAX_LINKS];
  int n_links;
} HostAboutModel;

/* Mirror the launcher/JS config-home resolution without spawning Node/Go:
 * prefer XDG_CONFIG_HOME when it is a bounded absolute path, otherwise
 * $HOME/.config. Normalize lexically (as the launcher's filepath.Join/Node
 * Path.join do), reject relative or control-bearing env values, and never
 * read or display anything beyond the resulting safe path. */
static int host_about_abs_norm(const char *raw, char *out, size_t cap) {
  char work[HOST_ABOUT_PATH_CAP];
  char *save = NULL;
  char *tok;
  size_t used = 0;
  size_t len;
  int n;

  if (!raw || raw[0] != '/' || host_file_path_has_control(raw) || cap < 2)
    return 0;
  n = snprintf(work, sizeof(work), "%s", raw);
  if (n <= 0 || (size_t)n >= sizeof(work))
    return 0;
  out[0] = '\0';
  for (tok = strtok_r(work, "/", &save); tok; tok = strtok_r(NULL, "/", &save)) {
    if (strcmp(tok, ".") == 0 || !tok[0])
      continue;
    if (strcmp(tok, "..") == 0) {
      if (used > 0) {
        while (used > 0 && out[used - 1] != '/')
          used--;
        if (used > 0)
          used--;
        out[used] = '\0';
      }
      continue;
    }
    len = strlen(tok);
    if (used + 1 + len + 1 >= cap)
      return 0;
    out[used++] = '/';
    memcpy(out + used, tok, len);
    used += len;
    out[used] = '\0';
  }
  if (used == 0)
    snprintf(out, cap, "/");
  return 1;
}

static int host_about_global_init_path(char *out, size_t cap) {
  char base[HOST_ABOUT_PATH_CAP];
  char joined[HOST_ABOUT_PATH_CAP];
  const char *xdg = getenv("XDG_CONFIG_HOME");
  const char *home = getenv("HOME");
  int n;

  if (!out || cap < 2)
    return 0;
  out[0] = '\0';
  if (xdg && xdg[0] && host_about_abs_norm(xdg, base, sizeof(base))) {
    if (strcmp(base, "/") == 0)
      n = snprintf(joined, sizeof(joined), "/trich/init.json");
    else
      n = snprintf(joined, sizeof(joined), "%s/trich/init.json", base);
    if (n > 0 && (size_t)n < sizeof(joined) &&
        host_about_abs_norm(joined, out, cap))
      return 1;
  }
  if (home && home[0] && host_about_abs_norm(home, base, sizeof(base))) {
    if (strcmp(base, "/") == 0)
      n = snprintf(joined, sizeof(joined), "/.config/trich/init.json");
    else
      n = snprintf(joined, sizeof(joined), "%s/.config/trich/init.json",
                   base);
    if (n > 0 && (size_t)n < sizeof(joined) &&
        host_about_abs_norm(joined, out, cap))
      return 1;
  }
  return 0;
}

/* Resolve the Trich app/checkout root from the running host executable without
 * spilling the path into logs (A-g e / goto trich uses the same rule in
 * host_commands.c; kept local so the About work stays host-only). */
static int host_about_app_dir_resolve(char *out, size_t cap) {
  char exe[4096];
  char cur[4096];
  char cand[4096];
  char rp[4096];
  ssize_t n;
  char *slash;
  int depth;

  if (!out || cap < 2)
    return 0;
  out[0] = '\0';
  n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
  if (n <= 0 || (size_t)n >= sizeof(exe))
    return 0;
  exe[n] = '\0';
  slash = strrchr(exe, '/');
  if (slash)
    *slash = '\0';
  else
    snprintf(exe, sizeof(exe), "%s", ".");
  if (!exe[0])
    snprintf(exe, sizeof(exe), "%s", "/");
  snprintf(cur, sizeof(cur), "%s", exe);
  for (depth = 0; depth < 16; depth++) {
    const char *base = strrchr(cur, '/');
    char *s;

    base = base ? base + 1 : cur;
    if (strcmp(base, "host-wayland") == 0) {
      struct stat st;

      snprintf(cand, sizeof(cand), "%s", cur);
      s = strrchr(cand, '/');
      if (s) {
        if (s == cand)
          snprintf(cand, sizeof(cand), "%s", "/");
        else
          *s = '\0';
        if (stat(cand, &st) == 0 && S_ISDIR(st.st_mode)) {
          if (realpath(cand, rp))
            snprintf(out, cap, "%s", rp);
          else
            snprintf(out, cap, "%s", cand);
          return 1;
        }
      }
    }
    {
      struct stat st;
      int k = snprintf(cand, sizeof(cand), "%s/package.json", cur);

      if (k > 0 && (size_t)k < sizeof(cand) &&
          stat(cand, &st) == 0 && S_ISREG(st.st_mode)) {
        if (realpath(cur, rp))
          snprintf(out, cap, "%s", rp);
        else
          snprintf(out, cap, "%s", cur);
        return 1;
      }
    }
    if (strcmp(cur, "/") == 0 || !cur[0])
      break;
    slash = strrchr(cur, '/');
    if (!slash)
      break;
    if (slash == cur)
      snprintf(cur, sizeof(cur), "%s", "/");
    else
      *slash = '\0';
  }
  return 0;
}

static void host_about_add_line(HostAboutModel *m, const char *fmt, ...) {
  va_list ap;

  if (!m || !fmt || m->n >= HOST_DESCRIBE_MAX_LINES)
    return;
  va_start(ap, fmt);
  vsnprintf(m->lines[m->n], HOST_DESCRIBE_LINE_CAP, fmt, ap);
  va_end(ap);
  m->n++;
}

/* Append a labelled path row and, when linkable, record only the path value
 * bytes as the clickable segment (labels stay plain text). */
static void host_about_add_path_line(HostAboutModel *m, const char *label,
                                     const char *path, int kind,
                                     const char *target, int linkable) {
  char prefix[128];
  int idx;
  size_t plen;
  size_t plen_line;

  if (!m || !label)
    return;
  if (!path || !path[0]) {
    host_about_add_line(m, "  %s: (none)", label);
    return;
  }
  if (!linkable) {
    host_about_add_line(m, "  %s: %s", label, path);
    return;
  }
  idx = m->n;
  if (idx >= HOST_DESCRIBE_MAX_LINES)
    return;
  plen = (size_t)snprintf(prefix, sizeof(prefix), "  %s: ", label);
  if (plen >= sizeof(prefix))
    return;
  m->n++;
  snprintf(m->lines[idx], HOST_DESCRIBE_LINE_CAP, "%s%s", prefix, path);
  plen_line = strlen(m->lines[idx]);
  if (m->n_links < HOST_ABOUT_MAX_LINKS && plen < plen_line &&
      strlen(path) < HOST_ABOUT_PATH_CAP) {
    HostAboutLink *l = &m->links[m->n_links];

    memset(l, 0, sizeof(*l));
    l->line = idx;
    l->byte_start = (int)plen;
    l->byte_len = (int)(plen_line - plen);
    l->kind = kind;
    l->target = target ? target : "path";
    snprintf(l->path, sizeof(l->path), "%s", path);
    m->n_links++;
  }
}

static int host_about_build_model(Host *h, HostAboutModel *m) {
  const char *profile;
  const char *profile_cfg;
  const char *workspace;
  const char *working;
  const char *service;
  char app_dir[4096];
  char copying[4104];
  char global_init[HOST_ABOUT_PATH_CAP];
  int app_ok;
  int schema = 0;
  int cfg_ok;
  int global_ok;
  int workspace_ok;
  int working_ok;

  if (!h || !m)
    return 0;
  memset(m, 0, sizeof(*m));
  profile = h->profile.loaded && h->profile.profile[0]
                ? h->profile.profile : "default";
  profile_cfg = h->opt.profile_config_path &&
                        h->opt.profile_config_path[0]
                    ? h->opt.profile_config_path : "(none)";
  workspace = h->host_file_root[0]
                  ? h->host_file_root
                  : (h->opt.work_dir && h->opt.work_dir[0]
                         ? h->opt.work_dir : "(unset)");
  working = h->opt.work_dir && h->opt.work_dir[0]
                ? h->opt.work_dir : "(unset)";
  cfg_ok = h->opt.profile_config_path && h->opt.profile_config_path[0];
  workspace_ok = workspace[0] && strcmp(workspace, "(unset)") != 0;
  working_ok = h->opt.work_dir && h->opt.work_dir[0];
  app_dir[0] = '\0';
  app_ok = host_about_app_dir_resolve(app_dir, sizeof(app_dir));
  global_ok = host_about_global_init_path(global_init, sizeof(global_init));
  if (!global_ok)
    snprintf(global_init, sizeof(global_init), "%s", "(unavailable)");
  if (app_ok)
    snprintf(copying, sizeof(copying), "%s/COPYING", app_dir);
  else
    snprintf(copying, sizeof(copying), "%s", "(unavailable)");
  if (h->svc) {
    schema = service_client_negotiated_schema(h->svc);
    service = "connected (trich-context v1)";
  }
  else
    service = "not connected (core mode)";

  host_about_add_line(m, "%s", "Trich");
  host_about_add_line(m, "%s", "");
  host_about_add_line(m, "%s",
                      "Browser editor thing.");
  host_about_add_line(m, "%s",
                      "Trich is the direct Wayland host and slice "
                      "core.");
  host_about_add_line(m, "%s", "");
  host_about_add_line(m, "%s", "Runtime");
  host_about_add_line(m, "  Host: Trich");
  host_about_add_line(m, "  Version: %s", TRICH_HOST_VERSION);
  host_about_add_line(m, "  Host PID: %ld", (long)getpid());
  host_about_add_line(m, "  Host Binary: trich-host");
  host_about_add_line(m, "  Host Build: trich");
  host_about_add_line(m,
                      "  Protocol: trich-context v1 (Unix socket)");
  host_about_add_line(m, "  Adapters: Wayland "
                      "(xdg-shell, wl_shm, xkbcommon), fontconfig/"
                      "FreeType/HarfBuzz, slice core");
  host_about_add_line(m, "  Service: %s", service);
  if (h->svc && schema > 0)
    host_about_add_line(m, "  View Schema: %d", schema);
  host_about_add_line(m, "  Backend: %s",
                      h->svc ? "context service" : "slice core");
  host_about_add_line(m, "%s", "");
  host_about_add_line(m, "%s", "Locations");
  host_about_add_line(m, "  Profile: %s", profile);
  host_about_add_path_line(m, "Profile Config", profile_cfg,
                           HOST_ABOUT_LINK_FILE, "profile_config", cfg_ok);
  host_about_add_path_line(m, "Init File", profile_cfg,
                           HOST_ABOUT_LINK_FILE, "init_file", cfg_ok);
  host_about_add_path_line(m, "Global Init", global_init,
                           HOST_ABOUT_LINK_FILE, "global_init", global_ok);
  host_about_add_path_line(m, "Workspace Root", workspace,
                           HOST_ABOUT_LINK_DIR, "workspace_root",
                           workspace_ok);
  host_about_add_path_line(m, "Working Dir", working,
                           HOST_ABOUT_LINK_DIR, "working_dir", working_ok);
  host_about_add_path_line(m, "App Dir",
                           app_ok ? app_dir : "(unavailable)",
                           HOST_ABOUT_LINK_DIR, "app_dir", app_ok);
  host_about_add_line(m, "  Options: Options buffer");
  host_about_add_line(m, "%s", "");
  host_about_add_line(m, "%s", "Licence");
  host_about_add_path_line(m, "COPYING", copying,
                           HOST_ABOUT_LINK_FILE, "copying", app_ok);
  host_about_add_line(m, "%s",
                      "  CC0 1.0 Universal public domain dedication.");
  host_about_add_line(m, "%s",
                      "  Distributed without warranty; see COPYING in the "
                      "Trich repository root.");
  return m->n;
}


static void host_about_clamp_scroll(Host *h, int n, int *scroll_out,
                                    int *rows_out) {
  const ServicePane *p = host_about_active(h)
                             ? host_special_target_pane(h) : NULL;
  int rows = host_help_body_rows(h, p);
  int max_scroll = n > rows ? n - rows : 0;

  if (h) {
    if (h->about.scroll < 0)
      h->about.scroll = 0;
    if (h->about.scroll > max_scroll)
      h->about.scroll = max_scroll;
  }
  if (scroll_out)
    *scroll_out = h ? h->about.scroll : 0;
  if (rows_out)
    *rows_out = rows;
}


static int host_about_clamp(Host *h, int *lines_out, int *scroll_out,
                            int *rows_out) {
  HostAboutModel m;
  int n = host_about_active(h)
              ? host_about_build_model(h, &m) : 0;

  host_about_clamp_scroll(h, n, scroll_out, rows_out);
  if (lines_out)
    *lines_out = n;
  return n;
}


static void host_about_log_lines(Host *h, const char *source) {
  HostAboutModel m;
  int n;
  int i;

  n = h && host_about_active(h)
          ? host_about_build_model(h, &m) : 0;
  for (i = 0; i < n; i++) {
    char esc[HOST_DESCRIBE_LINE_CAP * 2];

    log_escape_text(m.lines[i], esc, sizeof(esc));
    printf("info about_line index=%d text=\"%s\" source=%s\n",
           i, esc, source ? source : "");
  }
  fflush(stdout);
}


static void host_about_log_status(Host *h, const char *source) {
  int n = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_about_active(h)) {
    printf("info about_status active=0 pane= lines=0 scroll=0 rows=%d "
           "source=%s\n",
           host_help_body_rows(h, NULL), source ? source : "");
    fflush(stdout);
    return;
  }
  host_about_clamp(h, &n, &scroll, &rows);
  printf("info about_status active=1 pane=%s lines=%d scroll=%d rows=%d "
         "source=%s\n",
         h->special.pane, n, scroll, rows, source ? source : "");
  fflush(stdout);
}


static void host_about_close_ui(Host *h, const char *source,
                                const char *action) {
  int n = 0;
  int scroll = 0;

  if (!host_about_active(h))
    return;
  host_about_clamp(h, &n, &scroll, NULL);
  printf("info about_close action=%s pane=%s lines=%d scroll=%d source=%s\n",
         action ? action : "close", h->special.pane, n, scroll,
         source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->about.scroll = 0;
    h->about.last_lines = 0;
  }
  h->about.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


int host_about_open(Host *h, const char *source) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  HostAboutModel m;
  int n = 0;
  int was;
  int scroll = 0;
  int rows = 0;

  if (!h || (!h->svc && !h->core))
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "about", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "about");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "about", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "about", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "about", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "about", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "about", "close");
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    p = service_active_pane(v);
    if ((!p || !p->id) && !(v->n_panes == 0 && v->has_buffer)) {
      printf("info about_open ok=0 active=0 reason=no_pane source=%s\n",
             source ? source : "");
      fflush(stdout);
      return 0;
    }
  }
  was = h->svc ? host_special_builtin_live(h, HOST_SPECIAL_VIEW_ABOUT)
               : host_about_active(h);
  if (h->svc) {
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_ABOUT, source, "open",
                              0)) {
      printf("info about_open ok=0 active=0 reason=service_error source=%s\n",
             source ? source : "");
      fflush(stdout);
      return 0;
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  }
  else {
    if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_ABOUT) {
      if (p && p->id)
        host_special_add_pane(h, p->id);
    }
    else
      host_special_begin(h, HOST_SPECIAL_VIEW_ABOUT,
                         p && p->id ? p->id : NULL);
    if (p && p->id)
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    else
      h->special.pane[0] = '\0';
  }
  if (!was) {
    h->about.scroll = 0;
    h->about.suppress_close = 0;
  }
  h->pending_prefix[0] = '\0';
  n = host_about_build_model(h, &m);
  h->about.last_lines = n;
  host_about_clamp_scroll(h, n, &scroll, &rows);
  printf("info about_open ok=1 active=1 pane=%s lines=%d scroll=%d rows=%d "
         "refreshed=%d source=%s\n",
         h->special.pane, n, scroll, rows, was ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  host_about_log_lines(h, source ? source : "open");
  h->redraw_needed = 1;
  return 1;
}


static int host_about_refresh(Host *h, const char *source) {
  HostAboutModel m;
  int n;
  int scroll = 0;
  int rows = 0;

  if (!host_about_active(h))
    return 0;
  n = host_about_build_model(h, &m);
  h->about.last_lines = n;
  host_about_clamp_scroll(h, n, &scroll, &rows);
  printf("info about_refresh ok=1 pane=%s lines=%d scroll=%d rows=%d "
         "source=%s\n", h->special.pane, n, scroll, rows,
         source ? source : "");
  fflush(stdout);
  host_about_log_lines(h, source ? source : "refresh");
  h->redraw_needed = 1;
  return 1;
}


int host_about_scroll_by(Host *h, int delta, const char *source) {
  int n = 0;
  int rows = 0;
  int before;
  int max_scroll;

  if (!host_about_active(h) || delta == 0)
    return 0;
  host_about_clamp(h, &n, NULL, &rows);
  max_scroll = n > rows ? n - rows : 0;
  before = h->about.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->about.scroll = (int)want;
  }
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->about.scroll, source);
  printf("info about_scroll action=scroll delta=%d lines=%d scroll=%d "
         "old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s\n",
         delta, n, h->about.scroll, before, rows, max_scroll,
         h->about.scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_ABOUT);
  if (h->about.scroll != before)
    h->redraw_needed = 1;
  return h->about.scroll != before;
}


int host_about_page_key(Host *h, const char *seq, const char *source) {
  int body;
  int dir;

  if (!host_about_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = host_help_body_rows(h, host_special_target_pane(h));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_about_scroll_by(h, dir > 0 ? body : -body,
                       source ? source : "key");
  return 1;
}


int host_about_key(Host *h, const char *seq) {
  int body;

  if (!host_about_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_about_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_about_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_about_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_about_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_about_page_key(h, seq, "key"))
    return 1;
  body = host_help_body_rows(h, host_special_target_pane(h));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_about_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_about_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_about_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_about_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


int host_about_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_about_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_ABOUT, "script", "close");
    else
      host_about_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_about_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_about_active(h) && !host_about_open(h, "script"))
      return -1;
    (void)host_about_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_about_log_status(h, "script");
    host_about_log_lines(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_about_active(h))
      (void)host_about_open(h, "script");
    host_about_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_about_active(h))
      (void)host_about_open(h, "script");
    host_about_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body;

    if (!host_about_active(h))
      (void)host_about_open(h, "script");
    body = host_help_body_rows(h, host_special_target_pane(h));
    if (body > 1)
      body--;
    host_about_scroll_by(h,
                         strcmp(action, "page-down") == 0 ? body : -body,
                         "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_about_active(h))
      (void)host_about_open(h, "script");
    host_about_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_about_active(h))
      (void)host_about_open(h, "script");
    host_about_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


static void host_help_draw_lines(Host *h, ShmBuffer *b,
                                 char lines[][HOST_DESCRIBE_LINE_CAP],
                                 int n, int scroll, int x0, int y0,
                                 int x1, int y1, int content_y0,
                                 int content_rows, int dcmd) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int row;

  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  if (n <= 0) {
    const char *msg = dcmd ? "(no command details)" : "(no about details)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0,
                  content_y0, x1, content_bottom, pal->text_dim, 0);
    return;
  }
  if (scroll < 0)
    scroll = 0;
  for (row = 0; row < content_rows; row++) {
    int idx = scroll + row;
    int row_y = content_y0 + row * h->line_h;
    double baseline = (double)row_y + (double)h->ascent_px;
    int heading;

    if (idx < 0 || idx >= n)
      break;
    if (!lines[idx][0])
      continue;
    heading = strcmp(lines[idx], "Trich") == 0 ||
              strcmp(lines[idx], "Runtime") == 0 ||
              strcmp(lines[idx], "Locations") == 0 ||
              strcmp(lines[idx], "Licence") == 0 ||
              strcmp(lines[idx], "Describe Cmd") == 0;
    draw_text_run(h, b, lines[idx], strlen(lines[idx]),
                  (double)(x0 + 4 * s), baseline, x0, content_y0, x1,
                  content_bottom,
                  heading ? pal->text_emph : pal->text_primary, 0);
  }
  (void)y0;
}


static int host_about_heading(const char *line) {
  return strcmp(line, "Trich") == 0 ||
         strcmp(line, "Runtime") == 0 ||
         strcmp(line, "Locations") == 0 ||
         strcmp(line, "Licence") == 0;
}


/* Draw About rows with plain labels/headings and link-colored path values.
 * The link spans match HostAboutModel byte offsets and host_about_pane_geom's
 * display-column hit grid. */
static void host_about_draw_lines(Host *h, ShmBuffer *b,
                                  const HostAboutModel *m, int scroll,
                                  int x0, int y0, int x1, int y1,
                                  int content_y0, int content_rows) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int row;

  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  if (!m || m->n <= 0) {
    const char *msg = "(no about details)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0,
                  content_y0, x1, content_bottom, pal->text_dim, 0);
    return;
  }
  if (scroll < 0)
    scroll = 0;
  for (row = 0; row < content_rows; row++) {
    int idx = scroll + row;
    int row_y = content_y0 + row * h->line_h;
    double baseline = (double)row_y + (double)h->ascent_px;
    const char *line;
    size_t line_len;
    size_t off = 0;
    double pen_x = (double)(x0 + 4 * s);
    HostColor base_color;
    int li;

    if (idx < 0 || idx >= m->n)
      break;
    line = m->lines[idx];
    if (!line[0])
      continue;
    base_color = host_about_heading(line) ? pal->text_emph
                                          : pal->text_primary;
    line_len = strlen(line);
    for (li = 0; li < m->n_links; li++) {
      const HostAboutLink *l = &m->links[li];
      size_t st;
      size_t len;
      int cols;

      if (l->line != idx)
        continue;
      st = (size_t)l->byte_start;
      len = (size_t)l->byte_len;
      if (st > line_len)
        continue;
      if (st + len > line_len)
        len = line_len - st;
      if (st < off) {
        off = st + len;
        continue;
      }
      if (st > off) {
        size_t seg = st - off;

        draw_text_run(h, b, line + off, seg, pen_x, baseline, x0,
                      content_y0, x1, content_bottom, base_color, 0);
        cols = display_width_segment(line + off, seg, NULL);
        pen_x += (double)cols * h->cell_w;
      }
      if (len > 0) {
        draw_text_run(h, b, line + st, len, pen_x, baseline, x0,
                      content_y0, x1, content_bottom, pal->dir_link, 0);
        cols = display_width_segment(line + st, len, NULL);
        pen_x += (double)cols * h->cell_w;
      }
      off = st + len;
    }
    if (off < line_len) {
      draw_text_run(h, b, line + off, line_len - off, pen_x, baseline, x0,
                    content_y0, x1, content_bottom, base_color, 0);
    }
  }
  (void)y0;
}


void host_about_draw_pane(Host *h, ShmBuffer *b,
                                const ServicePane *p, int x0, int y0,
                                int x1, int y1, int content_y0,
                                int content_rows, int has_tabs,
                                int focused) {
  HostAboutModel m;
  int scroll = 0;

  if (!host_about_active(h) || !p || !b)
    return;
  (void)has_tabs;
  (void)focused;
  host_about_build_model(h, &m);
  host_about_clamp_scroll(h, m.n, &scroll, NULL);
  host_about_draw_lines(h, b, &m, scroll, x0, y0, x1, y1,
                        content_y0, content_rows);
}


void host_about_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  HostAboutModel m;
  int scroll;
  int rows;
  int x0;
  int x1;
  int y0;
  int y1;

  if (!host_about_active(h) || !b)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      return;
  }
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->background);
  host_about_build_model(h, &m);
  scroll = h->about.scroll;
  rows = h->line_h > 0 ? (y1 - y0) / h->line_h : 1;
  if (rows < 1)
    rows = 1;
  if (m.n > rows) {
    if (scroll > m.n - rows)
      scroll = m.n - rows;
  }
  else
    scroll = 0;
  if (scroll < 0)
    scroll = 0;
  h->about.scroll = scroll;
  host_about_draw_lines(h, b, &m, scroll, x0, y0, x1, y1, y0, rows);
}


typedef struct {
  int s;
  int bx;
  int by;
  int x0;
  int y0;
  int x1;
  int y1;
  int content_y0;
  int content_rows;
  int content_bottom;
  int row_h;
  int text_x0;
} HostAboutPaneGeom;

/* Mirror host_about_draw_pane/draw_core and the service pane grid in physical
 * pixels so pointer hit-testing shares the scaled drawing/scroll geometry. */
static int host_about_pane_geom(Host *h, double lx, double ly,
                                HostAboutPaneGeom *g) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  int s;
  int W;
  int content_rows;
  int content_y0;
  int x0;
  int y0;
  int x1;
  int y1;

  if (!h || !g || !host_about_active(h) || h->line_h <= 0 ||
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
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
        p == host_confirm_pane(h)) {
      int shift = host_confirm_shift_rows(h, p);

      content_y0 += shift * h->line_h;
      content_rows -= shift;
      if (content_rows < 1)
        content_rows = 1;
    }
    else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v)) {
      content_y0 += h->line_h;
      content_rows -= 1;
      if (content_rows < 1)
        content_rows = 1;
    }
  }
  else {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_y0 = host_local_content_y0(h);
    content_rows = host_local_content_rows(h);
    if (content_rows < 1)
      content_rows = 1;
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
  g->content_rows = content_rows;
  g->content_bottom = content_y0 + content_rows * h->line_h;
  if (g->content_bottom > y1)
    g->content_bottom = y1;
  if (g->content_bottom <= content_y0)
    return 0;
  g->row_h = h->line_h;
  g->text_x0 = x0 + 4 * s;
  return 1;
}


static int host_about_hit_test(Host *h, double lx, double ly,
                               HostAboutModel *m_out, int *link_index,
                               int *line_out, const char **region) {
  HostAboutModel m;
  HostAboutPaneGeom g;
  int n;
  int scroll;
  int rows_clamp;
  int max_scroll;
  int row;
  int idx;
  int click_col;
  int i;

  if (link_index)
    *link_index = -1;
  if (line_out)
    *line_out = -1;
  if (region)
    *region = "outside";
  if (!host_about_active(h))
    return 0;
  if (!host_about_pane_geom(h, lx, ly, &g))
    return 0;
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.y0 || g.by >= g.y1) {
    if (region)
      *region = "outside";
    return 0;
  }
  if (g.by < g.content_y0 || g.by >= g.content_bottom) {
    if (region)
      *region = "pane_chrome";
    return 1;
  }
  n = host_about_build_model(h, &m);
  rows_clamp = host_help_body_rows(h, host_special_target_pane(h));
  max_scroll = n > rows_clamp ? n - rows_clamp : 0;
  scroll = h ? h->about.scroll : 0;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  row = (g.by - g.content_y0) / g.row_h;
  if (row < 0 || row >= g.content_rows) {
    if (region)
      *region = "blank";
    return 1;
  }
  idx = scroll + row;
  if (line_out)
    *line_out = idx;
  if (idx < 0 || idx >= n || g.bx < g.text_x0) {
    if (region)
      *region = idx < 0 || idx >= n ? "out_of_range" : "text_prefix";
    return 1;
  }
  click_col = (int)floor(((double)g.bx - (double)g.text_x0) /
                         h->cell_w);
  if (click_col < 0)
    click_col = 0;
  for (i = 0; i < m.n_links; i++) {
    const HostAboutLink *l = &m.links[i];
    const char *line;
    size_t line_len;
    size_t st;
    size_t len;
    int c0;
    int c1;

    if (l->line != idx)
      continue;
    line = m.lines[idx];
    line_len = strlen(line);
    st = (size_t)l->byte_start;
    len = (size_t)l->byte_len;
    if (st > line_len)
      continue;
    if (st + len > line_len)
      len = line_len - st;
    c0 = display_width_segment(line, st, NULL);
    c1 = display_width_segment(line, st + len, NULL);
    if (click_col >= c0 && click_col < c1) {
      if (link_index)
        *link_index = i;
      if (m_out)
        *m_out = m;
      if (region)
        *region = "link";
      return 1;
    }
  }
  if (region)
    *region = "body";
  if (m_out)
    *m_out = m;
  return 1;
}


int host_about_link_hit_at(Host *h, double lx, double ly) {
  int link = -1;

  if (!host_about_active(h))
    return -1;
  (void)host_about_hit_test(h, lx, ly, NULL, &link, NULL, NULL);
  return link;
}


static void host_about_link_result_log(Host *h, const HostAboutLink *l,
                                       int line, const char *action,
                                       const char *region,
                                       const char *reason, const char *source,
                                       int ok, int response_ok,
                                       const char *code, int no_mutation) {
  char esc_path[768];
  char esc_code[128];

  (void)h;
  log_escape_text_limit(l && l->path[0] ? l->path : "",
                        esc_path, sizeof(esc_path), 240);
  log_escape_text_limit(code ? code : "", esc_code, sizeof(esc_code), 60);
  printf("info about_link action=%s source=%s region=%s target=%s kind=%s "
         "line=%d path=\"%s\" ok=%d response_ok=%d code=%s%s%s%s\n",
         action ? action : "noop", source ? source : "pointer",
         region ? region : "outside",
         l ? l->target : "-",
         l ? (l->kind == HOST_ABOUT_LINK_DIR ? "dir" : "file") : "-",
         line, esc_path, ok, response_ok, esc_code,
         reason && reason[0] ? " reason=" : "",
         reason && reason[0] ? reason : "",
         no_mutation ? " no_mutation=1" : "");
  fflush(stdout);
}


static int host_about_open_link(Host *h, const HostAboutLink *l, int line,
                                const char *source) {
  char esc_path[HOST_ABOUT_PATH_CAP * 2];
  char fields[HOST_ABOUT_PATH_CAP * 2 + 256];
  const char *op;
  const char *code;
  int ok;
  int response_ok;

  if (!h || !l || !l->path[0]) {
    host_about_link_result_log(h, l, line, "noop", "link", "invalid_path",
                               source, 0, 0, "invalid_path", 1);
    return 0;
  }
  op = l->kind == HOST_ABOUT_LINK_DIR ? "open-dir" : "open-file";
  if (!h->svc) {
    host_about_link_result_log(h, l, line, "noop", "link", "no_service",
                               source, 0, 0, "no_service", 1);
    return 0;
  }
  if (json_escape_string(l->path, esc_path, sizeof(esc_path)) != 0) {
    host_about_link_result_log(h, l, line, "noop", "link", "invalid_path",
                               source, 0, 0, "invalid_path", 1);
    return 0;
  }
  if (strcmp(op, "open-dir") == 0)
    snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
             esc_path);
  else
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":1,\"col\":1,\"replace\":true",
             esc_path);
  ok = host_send_window_request(h, op, fields);
  response_ok = ok && service_client_last_ok(h->svc) ? 1 : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  if (ok && response_ok) {
    if (l->kind == HOST_ABOUT_LINK_DIR)
      (void)host_recent_add_path(h, 1, l->path, "about");
    else
      (void)host_recent_add_path(h, 0, l->path, "about");
  }
  host_about_link_result_log(h, l, line, "select", "link", NULL, source,
                             ok && response_ok, response_ok, code, 0);
  h->redraw_needed = 1;
  return ok && response_ok;
}


int host_about_pointer_click(Host *h, double lx, double ly,
                             const char *source) {
  HostAboutModel m;
  const char *region = "outside";
  const char *src = source ? source : "pointer";
  int link = -1;
  int line = -1;
  int hit;

  if (!host_about_active(h))
    return 0;
  memset(&m, 0, sizeof(m));
  hit = host_about_hit_test(h, lx, ly, &m, &link, &line, &region);
  if (hit && link >= 0 && link < m.n_links) {
    const HostAboutLink *l = &m.links[link];

    (void)host_about_open_link(h, l, line, src);
    h->redraw_needed = 1;
    return 1;
  }
  {
    const char *reason = "outside";

    if (hit) {
      if (region && strcmp(region, "out_of_range") == 0)
        reason = "out_of_range";
      else
        reason = "non_link";
    }
    host_about_link_result_log(h, NULL, line, "noop",
                               hit ? (region ? region : "body") : "outside",
                               reason, src, 0, 0, "", 1);
  }
  h->redraw_needed = 1;
  return 1;
}


void host_about_status_text(Host *h, char *out, size_t cap, int log_safe) {
  if (!h || !out || cap == 0)
    return;
  (void)log_safe;
  snprintf(out, cap, "Help: About Trich");
}


/* ---------- Describe Cmd help special view (C-h c / "describe command") --- */

int host_describe_command_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE_COMMAND;
}


static int host_describe_command_build_lines(
    Host *h, char lines[][HOST_DESCRIBE_LINE_CAP], int max) {
  const HostCommand *cmd = NULL;
  char keys[512];
  char ctx[64];
  char surf[96];
  int n = 0;

  if (!h || !lines || max <= 0)
    return 0;
  if (h->dcmd.command[0])
    cmd = host_command_find_name(h, h->dcmd.command);
  if (cmd) {
    if (cmd->key && cmd->key[0]) {
      if (strcmp(cmd->name, "about") == 0)
        snprintf(keys, sizeof(keys), "%s (alias C-h C-a)", cmd->key);
      else
        snprintf(keys, sizeof(keys), "%s", cmd->key);
    }
    else
      snprintf(keys, sizeof(keys), "%s", "(unbound)");
    host_command_contexts_text(cmd, ctx, sizeof(ctx));
    host_command_modes_text(cmd, surf, sizeof(surf));
  }
  else {
    snprintf(keys, sizeof(keys), "%s", "(unbound)");
    snprintf(ctx, sizeof(ctx), "%s", "none");
    snprintf(surf, sizeof(surf), "%s", "none");
  }
  host_describe_add_line(lines, max, &n, "%s", "Describe Cmd");
  host_describe_add_line(lines, max, &n, "%s", "");
  host_describe_add_line(lines, max, &n, "Command: %s",
                         cmd ? cmd->name
                             : (h->dcmd.command[0] ? h->dcmd.command : "-"));
  host_describe_add_line(lines, max, &n, "Description: %s",
                         cmd && cmd->description && cmd->description[0]
                             ? cmd->description : "-");
  host_describe_add_line(lines, max, &n, "Keys: %s", keys);
  host_describe_add_line(lines, max, &n, "Contexts: %s", ctx);
  host_describe_add_line(lines, max, &n, "Surfaces: %s", surf);
  host_describe_add_line(lines, max, &n,
                         "Source File: host-wayland/host_commands.c");
  host_describe_add_line(lines, max, &n, "Source Symbol: host_commands[]");
  return n;
}


static int host_describe_command_clamp(Host *h, int *lines_out,
                                       int *scroll_out, int *rows_out) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  const ServicePane *p = host_describe_command_active(h)
                             ? host_special_target_pane(h) : NULL;
  int n = host_describe_command_active(h)
              ? host_describe_command_build_lines(
                    h, lines, HOST_DESCRIBE_MAX_LINES)
              : 0;
  int rows = host_help_body_rows(h, p);
  int max_scroll = n > rows ? n - rows : 0;

  if (h) {
    if (h->dcmd.scroll < 0)
      h->dcmd.scroll = 0;
    if (h->dcmd.scroll > max_scroll)
      h->dcmd.scroll = max_scroll;
  }
  if (lines_out)
    *lines_out = n;
  if (scroll_out)
    *scroll_out = h ? h->dcmd.scroll : 0;
  if (rows_out)
    *rows_out = rows;
  return n;
}


static void host_describe_command_log_lines(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int i;

  n = h && host_describe_command_active(h)
          ? host_describe_command_build_lines(h, lines,
                                              HOST_DESCRIBE_MAX_LINES)
          : 0;
  for (i = 0; i < n; i++) {
    char esc[HOST_DESCRIBE_LINE_CAP * 2];

    log_escape_text(lines[i], esc, sizeof(esc));
    printf("info describe_command_line index=%d text=\"%s\" source=%s\n",
           i, esc, source ? source : "");
  }
  fflush(stdout);
}


static void host_describe_command_log_status(Host *h, const char *source) {
  int n = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_describe_command_active(h)) {
    printf("info describe_command_status active=0 pane= command= lines=0 "
           "scroll=0 rows=%d source=%s\n",
           host_help_body_rows(h, NULL), source ? source : "");
    fflush(stdout);
    return;
  }
  host_describe_command_clamp(h, &n, &scroll, &rows);
  printf("info describe_command_status active=1 pane=%s command=\"%s\" "
         "lines=%d scroll=%d rows=%d source=%s\n",
         h->special.pane, h->dcmd.command, n, scroll, rows,
         source ? source : "");
  fflush(stdout);
}


static void host_describe_command_close_ui(Host *h, const char *source,
                                           const char *action) {
  int n = 0;
  int scroll = 0;

  if (!host_describe_command_active(h))
    return;
  host_describe_command_clamp(h, &n, &scroll, NULL);
  printf("info describe_command_close action=%s pane=%s command=\"%s\" "
         "lines=%d scroll=%d source=%s\n",
         action ? action : "close", h->special.pane, h->dcmd.command, n,
         scroll, source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->dcmd.scroll = 0;
    h->dcmd.last_lines = 0;
    h->dcmd.command[0] = '\0';
  }
  h->dcmd.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}


int host_describe_command_open(Host *h, const char *name,
                                      const char *source) {
  const HostCommand *cmd;
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n = 0;
  int was;
  int scroll = 0;
  int rows = 0;
  char canon[256];

  if (!h || !name || !name[0])
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_command_canon(name, canon, sizeof(canon));
  cmd = host_command_find_name(h, canon);
  if (!cmd) {
    printf("info describe_command_open ok=0 active=0 reason=unknown_command "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    p = service_active_pane(v);
    if ((!p || !p->id) && !(v->n_panes == 0 && v->has_buffer)) {
      printf("info describe_command_open ok=0 active=0 reason=no_pane "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
  }
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "describe-command", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "describe-command");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "describe-command", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "describe-command",
                           "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "describe-command", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "describe-command",
                           "close");
  was = h->svc
            ? host_special_builtin_live(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND)
            : host_describe_command_active(h);
  if (h->svc) {
    int same = h->dcmd.command[0] &&
               strcmp(h->dcmd.command, cmd->name) == 0;

    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND, source,
                              "open", 0)) {
      printf("info describe_command_open ok=0 active=0 reason=service_error "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (!was || !same) {
      snprintf(h->dcmd.command, sizeof(h->dcmd.command), "%s", cmd->name);
      h->dcmd.scroll = 0;
      h->dcmd.suppress_close = 0;
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  }
  else {
    if (!was || strcmp(h->dcmd.command, cmd->name) != 0) {
      h->dcmd.command[0] = '\0';
      snprintf(h->dcmd.command, sizeof(h->dcmd.command), "%s", cmd->name);
      h->dcmd.scroll = 0;
      h->dcmd.suppress_close = 0;
    }
    if (h->special.active &&
        h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE_COMMAND) {
      if (p && p->id)
        host_special_add_pane(h, p->id);
    }
    else
      host_special_begin(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND,
                         p && p->id ? p->id : NULL);
    if (p && p->id)
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    else
      h->special.pane[0] = '\0';
  }
  h->pending_prefix[0] = '\0';
  n = host_describe_command_build_lines(h, lines, HOST_DESCRIBE_MAX_LINES);
  h->dcmd.last_lines = n;
  host_describe_command_clamp(h, &n, &scroll, &rows);
  printf("info describe_command_open ok=1 active=1 pane=%s command=\"%s\" "
         "lines=%d scroll=%d rows=%d refreshed=%d source=%s\n",
         h->special.pane, cmd->name, n, scroll, rows, was ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  host_describe_command_log_lines(h, source ? source : "open");
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND);
  h->redraw_needed = 1;
  return 1;
}


static int host_describe_command_refresh(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int scroll;
  int rows;

  if (!host_describe_command_active(h))
    return 0;
  n = host_describe_command_build_lines(h, lines,
                                        HOST_DESCRIBE_MAX_LINES);
  h->dcmd.last_lines = n;
  host_describe_command_clamp(h, &n, &scroll, &rows);
  printf("info describe_command_refresh ok=1 pane=%s command=\"%s\" "
         "lines=%d scroll=%d rows=%d source=%s\n",
         h->special.pane, h->dcmd.command, n, scroll, rows,
         source ? source : "");
  fflush(stdout);
  host_describe_command_log_lines(h, source ? source : "refresh");
  h->redraw_needed = 1;
  return 1;
}


int host_describe_command_scroll_by(Host *h, int delta,
                                           const char *source) {
  int n = 0;
  int rows = 0;
  int before;
  int max_scroll;

  if (!host_describe_command_active(h) || delta == 0)
    return 0;
  host_describe_command_clamp(h, &n, NULL, &rows);
  max_scroll = n > rows ? n - rows : 0;
  before = h->dcmd.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->dcmd.scroll = (int)want;
  }
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->dcmd.scroll, source);
  printf("info describe_command_scroll action=scroll delta=%d lines=%d "
         "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s\n",
         delta, n, h->dcmd.scroll, before, rows, max_scroll,
         h->dcmd.scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND);
  if (h->dcmd.scroll != before)
    h->redraw_needed = 1;
  return h->dcmd.scroll != before;
}


int host_describe_command_page_key(Host *h, const char *seq,
                                          const char *source) {
  int body;
  int dir;

  if (!host_describe_command_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = host_help_body_rows(h, host_special_target_pane(h));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_describe_command_scroll_by(h, dir > 0 ? body : -body,
                                  source ? source : "key");
  return 1;
}


int host_describe_command_key(Host *h, const char *seq) {
  int body;

  if (!host_describe_command_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_describe_command_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_describe_command_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_describe_command_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_describe_command_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_describe_command_page_key(h, seq, "key"))
    return 1;
  body = host_help_body_rows(h, host_special_target_pane(h));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_describe_command_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_describe_command_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_describe_command_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_describe_command_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


int host_describe_command_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0 || strcmp(action, "prompt") == 0) {
    if (!host_describe_command_prompt_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "command") == 0 ||
           strcmp(action, "view") == 0) {
    char *target = trim_script_rest(c);

    if (!target[0] || !host_describe_command_open(h, target, "script"))
      return -1;
  }
  else if (strcmp(action, "select") == 0) {
    char *target = trim_script_rest(c);
    const HostCommand *list[HOST_COMMAND_PICKER_MAX];
    int n;
    int sel = -1;
    int i;
    int digits = 1;
    long idx;

    if (!h->host_prompt_active ||
        strcmp(h->host_prompt_kind, "describe-command") != 0 ||
        !target[0])
      return -1;
    n = host_describe_command_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
    if (n <= 0)
      return -1;
    for (i = 0; target[i]; i++)
      if (target[i] < '0' || target[i] > '9') {
        digits = 0;
        break;
      }
    if (digits) {
      idx = strtol(target, NULL, 10);
      if (idx < 0)
        idx = 0;
      if (idx >= n)
        idx = n - 1;
      sel = (int)idx;
    }
    else {
      char want[256];

      host_command_canon(target, want, sizeof(want));
      for (i = 0; i < n; i++)
        if (strcmp(list[i]->name, want) == 0) {
          sel = i;
          break;
        }
    }
    if (sel < 0)
      return -1;
    h->host_execute_selection = sel;
    host_execute_overlay_log(h, "select");
  }
  else if (strcmp(action, "submit") == 0) {
    if (!h->host_prompt_active ||
        strcmp(h->host_prompt_kind, "describe-command") != 0)
      return -1;
    host_describe_command_prompt_submit(h);
  }
  else if (strcmp(action, "cancel") == 0) {
    if (!h->host_prompt_active ||
        strcmp(h->host_prompt_kind, "describe-command") != 0)
      return -1;
    host_prompt_clear(h, "cancel");
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND, "script",
                            "close");
    else
      host_describe_command_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_describe_command_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_describe_command_active(h) &&
        !host_describe_command_open(h, h->dcmd.command, "script"))
      return -1;
    (void)host_describe_command_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_describe_command_log_status(h, "script");
    host_describe_command_log_lines(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_describe_command_active(h))
      return -1;
    host_describe_command_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_describe_command_active(h))
      return -1;
    host_describe_command_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body;

    if (!host_describe_command_active(h))
      return -1;
    body = host_help_body_rows(h, host_special_target_pane(h));
    if (body > 1)
      body--;
    host_describe_command_scroll_by(
        h, strcmp(action, "page-down") == 0 ? body : -body, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_describe_command_active(h))
      return -1;
    host_describe_command_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_describe_command_active(h))
      return -1;
    host_describe_command_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


void host_describe_command_draw_pane(Host *h, ShmBuffer *b,
                                            const ServicePane *p,
                                            int x0, int y0, int x1, int y1,
                                            int content_y0, int content_rows,
                                            int has_tabs, int focused) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int scroll;

  if (!host_describe_command_active(h) || !p || !b)
    return;
  (void)has_tabs;
  (void)focused;
  n = host_describe_command_build_lines(h, lines,
                                        HOST_DESCRIBE_MAX_LINES);
  host_describe_command_clamp(h, &n, &scroll, NULL);
  host_help_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1,
                       content_y0, content_rows, 1);
}


void host_describe_command_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int scroll;
  int rows;
  int x0;
  int x1;
  int y0;
  int y1;

  if (!host_describe_command_active(h) || !b)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      return;
  }
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->background);
  n = host_describe_command_build_lines(h, lines,
                                        HOST_DESCRIBE_MAX_LINES);
  scroll = h->dcmd.scroll;
  rows = h->line_h > 0 ? (y1 - y0) / h->line_h : 1;
  if (rows < 1)
    rows = 1;
  if (n > rows) {
    if (scroll > n - rows)
      scroll = n - rows;
  }
  else
    scroll = 0;
  if (scroll < 0)
    scroll = 0;
  h->dcmd.scroll = scroll;
  host_help_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1, y0, rows,
                       1);
}


void host_describe_command_status_text(Host *h, char *out, size_t cap,
                                              int log_safe) {
  if (!h || !out || cap == 0)
    return;
  (void)log_safe;
  if (h->dcmd.command[0])
    snprintf(out, cap, "Help: Describe Cmd  %s", h->dcmd.command);
  else
    snprintf(out, cap, "Help: Describe Cmd");
}


/* ---------- Describe Bindings help special view (C-h B / "describe bindings") ---------- */

int host_describe_bindings_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS;
}

enum {
  HOST_DB_LINE_TEXT = 0,
  HOST_DB_LINE_HEADER = 1,
  HOST_DB_LINE_SECTION = 2,
  HOST_DB_LINE_ROW_MODE = 3,
  HOST_DB_LINE_ROW_GLOBAL = 4,
  HOST_DB_LINE_BUFFER = 5
};

/* Fixed rows through the column header: Buffer, Surface, Context, Profile,
 * Bindings, KEY/COMMAND/DESCRIPTION. The pane modeline already carries the
 * built-in title (Key Bindings), so no duplicate content heading is drawn.
 * These rows stay pinned while the bindings body below scrolls. */
#define HOST_DB_PINNED_ROWS 6

static int host_describe_bindings_max_scroll(int n, int rows) {
  int body_lines = n > HOST_DB_PINNED_ROWS ? n - HOST_DB_PINNED_ROWS : 0;
  int body_rows = rows > HOST_DB_PINNED_ROWS ? rows - HOST_DB_PINNED_ROWS : 1;

  return body_lines > body_rows ? body_lines - body_rows : 0;
}

static int host_describe_bindings_page_rows(Host *h) {
  int rows = host_help_body_rows(h, host_special_target_pane(h));
  int body = rows - HOST_DB_PINNED_ROWS;

  if (body < 1)
    body = 1;
  if (body > 1)
    body--;
  return body;
}

static void host_describe_bindings_add_line(
    char lines[][HOST_DESCRIBE_LINE_CAP], unsigned char *kinds, int max,
    int *count, int kind, const char *fmt, ...) {
  va_list ap;

  if (!lines || !count || max <= 0 || *count >= max || !fmt)
    return;
  va_start(ap, fmt);
  vsnprintf(lines[*count], HOST_DESCRIBE_LINE_CAP, fmt, ap);
  va_end(ap);
  if (kinds)
    kinds[*count] = (unsigned char)kind;
  (*count)++;
}

static int host_describe_bindings_build_lines_ex(
    Host *h, char lines[][HOST_DESCRIBE_LINE_CAP], unsigned char *kinds,
    int max) {
  HostKeyBindingRow rows[HOST_DESCRIBE_MAX_LINES];
  int total = 0;
  int rowcap;
  int count;
  int n = 0;
  int i;
  int key_w = 8;
  int cmd_w = 16;
  int last_group = -1;

  if (!h || !lines || max <= 0)
    return 0;
  rowcap = max > 16 ? max - 16 : max;
  count = host_key_bindings_collect(
      h, h->dbind.surface[0] ? h->dbind.surface : "service", rows, rowcap,
      &total);
  h->dbind.last_bindings = total;
  for (i = 0; i < count; i++) {
    int kl = (int)strlen(rows[i].key);
    int cl = (int)strlen(rows[i].command);

    if (kl > key_w)
      key_w = kl;
    if (cl > cmd_w)
      cmd_w = cl;
  }
  if (key_w > 16)
    key_w = 16;
  if (cmd_w > 24)
    cmd_w = 24;
  h->dbind.key_cols = key_w;
  host_describe_bindings_add_line(
      lines, kinds, max, &n, HOST_DB_LINE_BUFFER, "Buffer: %s",
      h->dbind.buffer_name[0] ? h->dbind.buffer_name : "-");
  host_describe_bindings_add_line(
      lines, kinds, max, &n, HOST_DB_LINE_TEXT, "Surface: %s",
      h->dbind.surface[0] ? h->dbind.surface : "-");
  host_describe_bindings_add_line(
      lines, kinds, max, &n, HOST_DB_LINE_TEXT, "Context: %s",
      h->dbind.context[0] ? h->dbind.context : "-");
  if (h->profile.loaded && h->profile.profile[0])
    host_describe_bindings_add_line(
        lines, kinds, max, &n, HOST_DB_LINE_TEXT, "Profile: %s",
        h->profile.profile);
  else
    host_describe_bindings_add_line(
        lines, kinds, max, &n, HOST_DB_LINE_TEXT, "%s", "Profile: (none)");
  host_describe_bindings_add_line(
      lines, kinds, max, &n, HOST_DB_LINE_TEXT, "Bindings: %d%s", total,
      count < total ? " (truncated)" : "");
  host_describe_bindings_add_line(
      lines, kinds, max, &n, HOST_DB_LINE_HEADER, "%-*.*s %-*.*s %s", key_w,
      key_w, "KEY", cmd_w, cmd_w, "COMMAND", "DESCRIPTION");
  for (i = 0; i < count; i++) {
    int group = rows[i].group;
    const char *label = group == HOST_BINDING_GROUP_MODE ? "Mode"
                                                              : "Global";

    if (group != last_group) {
      host_describe_bindings_add_line(
          lines, kinds, max, &n, HOST_DB_LINE_SECTION, "%s", label);
      last_group = group;
    }
    host_describe_bindings_add_line(
        lines, kinds, max, &n,
        group == HOST_BINDING_GROUP_MODE ? HOST_DB_LINE_ROW_MODE
                                         : HOST_DB_LINE_ROW_GLOBAL,
        "%-*.*s %-*.*s %s", key_w, key_w, rows[i].key, cmd_w, cmd_w,
        rows[i].command, rows[i].description);
  }
  return n;
}

static int host_describe_bindings_build_lines(
    Host *h, char lines[][HOST_DESCRIBE_LINE_CAP], int max) {
  return host_describe_bindings_build_lines_ex(h, lines, NULL, max);
}

static int host_describe_bindings_clamp(Host *h, int *lines_out,
                                        int *scroll_out, int *rows_out) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  const ServicePane *p = host_describe_bindings_active(h)
                             ? host_special_target_pane(h)
                             : NULL;
  int n = host_describe_bindings_active(h)
              ? host_describe_bindings_build_lines(
                    h, lines, HOST_DESCRIBE_MAX_LINES)
              : 0;
  int rows = host_help_body_rows(h, p);
  int max_scroll = host_describe_bindings_max_scroll(n, rows);

  if (h) {
    if (h->dbind.scroll < 0)
      h->dbind.scroll = 0;
    if (h->dbind.scroll > max_scroll)
      h->dbind.scroll = max_scroll;
  }
  if (lines_out)
    *lines_out = n;
  if (scroll_out)
    *scroll_out = h ? h->dbind.scroll : 0;
  if (rows_out)
    *rows_out = rows;
  return n;
}

static void host_describe_bindings_log_lines(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int i;

  n = h && host_describe_bindings_active(h)
          ? host_describe_bindings_build_lines(h, lines,
                                               HOST_DESCRIBE_MAX_LINES)
          : 0;
  for (i = 0; i < n; i++) {
    char esc[HOST_DESCRIBE_LINE_CAP * 2];

    log_escape_text(lines[i], esc, sizeof(esc));
    printf("info describe_bindings_line index=%d text=\"%s\" source=%s\n",
           i, esc, source ? source : "");
  }
  fflush(stdout);
}

static void host_describe_bindings_log_status(Host *h,
                                              const char *source) {
  int n = 0;
  int scroll = 0;
  int rows = 0;

  if (!host_describe_bindings_active(h)) {
    printf("info describe_bindings_status active=0 pane= surface=- "
           "buffer= bindings=0 lines=0 scroll=0 rows=%d source=%s\n",
           host_help_body_rows(h, NULL), source ? source : "");
    fflush(stdout);
    return;
  }
  host_describe_bindings_clamp(h, &n, &scroll, &rows);
  printf("info describe_bindings_status active=1 pane=%s surface=%s "
         "buffer=\"%s\" bindings=%d lines=%d scroll=%d rows=%d source=%s\n",
         h->special.pane, h->dbind.surface, h->dbind.buffer_name,
         h->dbind.last_bindings, n, scroll, rows, source ? source : "");
  fflush(stdout);
}

static void host_describe_bindings_close_ui(Host *h, const char *source,
                                            const char *action) {
  int n = 0;
  int scroll = 0;

  if (!host_describe_bindings_active(h))
    return;
  host_describe_bindings_clamp(h, &n, &scroll, NULL);
  printf("info describe_bindings_close action=%s pane=%s surface=%s "
         "buffer=\"%s\" lines=%d scroll=%d source=%s\n",
         action ? action : "close", h->special.pane, h->dbind.surface,
         h->dbind.buffer_name, n, scroll, source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->dbind.scroll = 0;
    h->dbind.last_lines = 0;
    h->dbind.last_bindings = 0;
    h->dbind.target_view[0] = '\0';
    h->dbind.surface[0] = '\0';
    h->dbind.context[0] = '\0';
    h->dbind.buffer_name[0] = '\0';
  }
  h->dbind.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}

static void host_describe_bindings_buffer_name(Host *h,
                                               const ServiceViewEntry *e,
                                               const ServiceView *v,
                                               char *out, size_t cap) {
  const char *name = "";

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (e) {
    if (e->title && e->title[0])
      name = e->title;
    else if (host_entry_is_code(e) && e->session_id && e->session_id[0])
      name = e->session_id;
    else if (e->buffer_name && e->buffer_name[0])
      name = e->buffer_name;
  }
  else if (h && !h->svc && h->core) {
    const char *cur = slice_current_name(h->core);

    if (cur && cur[0])
      name = host_buffers_basename(cur);
  }
  else if (v && v->buffer_name && v->buffer_name[0]) {
    name = host_buffers_basename(v->buffer_name);
  }
  host_buffers_copy_safe(out, cap, name);
}

int host_describe_bindings_open(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceViewEntry *e = NULL;
  char target_id[HOST_BUFFERS_VIEW_CAP] = "";
  char surface[32] = "";
  char context[16] = "";
  char buffer_name[256] = "";
  int n = 0;
  int was = 0;
  int same_target = 0;
  int scroll = 0;
  int rows = 0;

  if (!h || (!h->svc && !h->core))
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "describe-bindings", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "describe-bindings");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "describe-bindings", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "describe-bindings", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "describe-bindings", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "describe-bindings",
                                   "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "describe-bindings", "close");
  if (host_describe_bindings_active(h) &&
      h->dbind.surface[0]) {
    snprintf(target_id, sizeof(target_id), "%s", h->dbind.target_view);
    snprintf(surface, sizeof(surface), "%s", h->dbind.surface);
    snprintf(context, sizeof(context), "%s", h->dbind.context);
    snprintf(buffer_name, sizeof(buffer_name), "%s", h->dbind.buffer_name);
    same_target = 1;
  }
  else if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    p = service_active_pane(v);
    e = service_active_entry(v);
    if ((!p || !p->id) && !(v->n_panes == 0 && v->has_buffer)) {
      printf("info describe_bindings_open ok=0 active=0 reason=no_pane "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (e && e->id)
      snprintf(target_id, sizeof(target_id), "%s", e->id);
    snprintf(surface, sizeof(surface), "%s", host_bindings_surface_name(h));
    snprintf(context, sizeof(context), "%s", "service");
    host_describe_bindings_buffer_name(h, e, v, buffer_name,
                                       sizeof(buffer_name));
    if (!h->dbind.target_view[0] ||
        strcmp(h->dbind.target_view, target_id) != 0 ||
        strcmp(h->dbind.surface, surface) != 0)
      same_target = 0;
    else
      same_target = 1;
  }
  else {
    snprintf(surface, sizeof(surface), "%s", host_bindings_surface_name(h));
    snprintf(context, sizeof(context), "%s", "core");
    if (h->core && slice_current_index(h->core) >= 0) {
      const char *cur = slice_current_name(h->core);

      if (cur) {
        snprintf(target_id, sizeof(target_id), "%s", cur);
        host_describe_bindings_buffer_name(h, NULL, NULL, buffer_name,
                                           sizeof(buffer_name));
      }
    }
    if (!h->dbind.target_view[0] ||
        strcmp(h->dbind.target_view, target_id) != 0 ||
        strcmp(h->dbind.surface, surface) != 0)
      same_target = 0;
    else
      same_target = 1;
  }
  if (h->svc) {
    was = host_special_builtin_live(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS);
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS,
                              source, "open", 0)) {
      printf("info describe_bindings_open ok=0 active=0 reason=service_error "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  }
  else {
    was = host_describe_bindings_active(h);
    if (h->special.active &&
        h->special.kind == HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS) {
      if (p && p->id)
        host_special_add_pane(h, p->id);
    }
    else
      host_special_begin(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS,
                         p && p->id ? p->id : NULL);
    if (p && p->id)
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
  }
  snprintf(h->dbind.target_view, sizeof(h->dbind.target_view), "%s",
           target_id);
  snprintf(h->dbind.surface, sizeof(h->dbind.surface), "%s", surface);
  snprintf(h->dbind.context, sizeof(h->dbind.context), "%s", context);
  snprintf(h->dbind.buffer_name, sizeof(h->dbind.buffer_name), "%s",
           buffer_name);
  if (!was || !same_target)
    h->dbind.scroll = 0;
  h->dbind.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  n = host_describe_bindings_build_lines(h, lines, HOST_DESCRIBE_MAX_LINES);
  h->dbind.last_lines = n;
  host_describe_bindings_clamp(h, &n, &scroll, &rows);
  printf("info describe_bindings_open ok=1 active=1 pane=%s surface=%s "
         "buffer=\"%s\" lines=%d scroll=%d rows=%d refreshed=%d source=%s\n",
         h->special.pane, h->dbind.surface, h->dbind.buffer_name, n, scroll,
         rows, was ? 1 : 0, source ? source : "");
  fflush(stdout);
  host_describe_bindings_log_lines(h, source ? source : "open");
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS);
  h->redraw_needed = 1;
  return 1;
}

static int host_describe_bindings_refresh(Host *h, const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int scroll;
  int rows;

  if (!host_describe_bindings_active(h))
    return 0;
  n = host_describe_bindings_build_lines(h, lines,
                                         HOST_DESCRIBE_MAX_LINES);
  h->dbind.last_lines = n;
  host_describe_bindings_clamp(h, &n, &scroll, &rows);
  printf("info describe_bindings_refresh ok=1 pane=%s surface=%s "
         "buffer=\"%s\" lines=%d scroll=%d rows=%d source=%s\n",
         h->special.pane, h->dbind.surface, h->dbind.buffer_name, n, scroll,
         rows, source ? source : "");
  fflush(stdout);
  host_describe_bindings_log_lines(h, source ? source : "refresh");
  h->redraw_needed = 1;
  return 1;
}

int host_describe_bindings_scroll_by(Host *h, int delta,
                                     const char *source) {
  int n = 0;
  int rows = 0;
  int before;
  int max_scroll;

  if (!host_describe_bindings_active(h) || delta == 0)
    return 0;
  host_describe_bindings_clamp(h, &n, NULL, &rows);
  max_scroll = host_describe_bindings_max_scroll(n, rows);
  before = h->dbind.scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    h->dbind.scroll = (int)want;
  }
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->dbind.scroll, source);
  printf("info describe_bindings_scroll action=scroll delta=%d lines=%d "
         "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s\n",
         delta, n, h->dbind.scroll, before, rows, max_scroll,
         h->dbind.scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (h->svc)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS);
  if (h->dbind.scroll != before)
    h->redraw_needed = 1;
  return h->dbind.scroll != before;
}

int host_describe_bindings_page_key(Host *h, const char *seq,
                                    const char *source) {
  int body;
  int dir;

  if (!host_describe_bindings_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = host_describe_bindings_page_rows(h);
  host_describe_bindings_scroll_by(h, dir > 0 ? body : -body,
                                   source ? source : "key");
  return 1;
}

int host_describe_bindings_key(Host *h, const char *seq) {
  int body;

  if (!host_describe_bindings_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_describe_bindings_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_describe_bindings_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_describe_bindings_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_describe_bindings_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_describe_bindings_page_key(h, seq, "key"))
    return 1;
  body = host_describe_bindings_page_rows(h);
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_describe_bindings_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_describe_bindings_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_describe_bindings_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_describe_bindings_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_describe_bindings_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_describe_bindings_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS, "script",
                            "close");
    else
      host_describe_bindings_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_describe_bindings_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_describe_bindings_active(h) &&
        !host_describe_bindings_open(h, "script"))
      return -1;
    (void)host_describe_bindings_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_describe_bindings_log_status(h, "script");
    host_describe_bindings_log_lines(h, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_describe_bindings_active(h))
      return -1;
    host_describe_bindings_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_describe_bindings_active(h))
      return -1;
    host_describe_bindings_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body;

    if (!host_describe_bindings_active(h))
      return -1;
    body = host_describe_bindings_page_rows(h);
    host_describe_bindings_scroll_by(
        h, strcmp(action, "page-down") == 0 ? body : -body, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_describe_bindings_active(h))
      return -1;
    host_describe_bindings_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_describe_bindings_active(h))
      return -1;
    host_describe_bindings_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

static void host_describe_bindings_draw_lines(
    Host *h, ShmBuffer *b, char lines[][HOST_DESCRIBE_LINE_CAP],
    const unsigned char *kinds, int n, int scroll, int x0, int y0,
    int x1, int y1, int content_y0, int content_rows) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int row;

  (void)y0;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  if (n <= 0) {
    const char *msg = "(no binding details)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0,
                  content_y0, x1, content_bottom, pal->text_dim, 0);
    return;
  }
  if (scroll < 0)
    scroll = 0;
  for (row = 0; row < content_rows; row++) {
    int idx = row < HOST_DB_PINNED_ROWS
                  ? row
                  : HOST_DB_PINNED_ROWS + scroll +
                        (row - HOST_DB_PINNED_ROWS);
    int row_y = content_y0 + row * h->line_h;
    int clip_bottom = row_y + h->line_h;
    int kind;
    double baseline = (double)row_y + (double)h->ascent_px;
    HostColor color;

    if (idx < 0 || idx >= n)
      break;
    if (clip_bottom > content_bottom)
      clip_bottom = content_bottom;
    if (clip_bottom <= row_y)
      break;
    if (!lines[idx][0])
      continue;
    kind = kinds ? kinds[idx] : HOST_DB_LINE_TEXT;
    if ((kind == HOST_DB_LINE_HEADER || kind == HOST_DB_LINE_SECTION) &&
        x1 - 2 * s > x0 + 2 * s)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, clip_bottom,
                     pal->status_bg);
    if (idx >= HOST_DB_PINNED_ROWS && h->view_search.active &&
        h->view_search.kind == HOST_VIEW_SEARCH_DESCRIBE_BINDINGS)
      host_view_search_draw_matches(h, b, lines[idx], strlen(lines[idx]), idx,
                                    0, (double)(x0 + 4 * s), row_y, 0, x0,
                                    x1);
    if (kind == HOST_DB_LINE_BUFFER &&
        strncmp(lines[idx], "Buffer: ", 8) == 0) {
      const char *name = lines[idx] + 8;
      double name_x = (double)(x0 + 4 * s) +
                      (double)display_width_segment("Buffer: ", 8, NULL) *
                          (h->cell_w > 0.0 ? h->cell_w : 8.0 * (double)s);

      draw_text_run(h, b, "Buffer: ", 8, (double)(x0 + 4 * s), baseline, x0,
                    row_y, x1, clip_bottom, pal->text_primary, 0);
      draw_text_run(h, b, name, strlen(name), name_x, baseline, x0, row_y, x1,
                    clip_bottom, pal->text_emph, 0);
      continue;
    }
    if (kind == HOST_DB_LINE_ROW_MODE || kind == HOST_DB_LINE_ROW_GLOBAL) {
      int klen = h->dbind.key_cols > 0 ? h->dbind.key_cols : 0;
      int llen = (int)strlen(lines[idx]);
      HostColor key_color = kind == HOST_DB_LINE_ROW_MODE
                                ? pal->syntax[SYN_KEYWORD]
                                : pal->syntax[SYN_STRING];

      if (klen > llen)
        klen = llen;
      if (klen > 0)
        draw_text_run(h, b, lines[idx], (size_t)klen,
                      (double)(x0 + 4 * s), baseline, x0, row_y, x1,
                      clip_bottom, key_color, 0);
      if (llen > klen)
        draw_text_run(h, b, lines[idx] + klen, (size_t)(llen - klen),
                      (double)(x0 + 4 * s) +
                          (double)klen *
                              (h->cell_w > 0.0 ? h->cell_w : 8.0 * (double)s),
                      baseline, x0, row_y, x1, clip_bottom,
                      pal->text_primary, 0);
      continue;
    }
    color = (kind == HOST_DB_LINE_HEADER || kind == HOST_DB_LINE_SECTION)
                ? pal->text_emph
                : pal->text_primary;
    draw_text_run(h, b, lines[idx], strlen(lines[idx]), (double)(x0 + 4 * s),
                  baseline, x0, row_y, x1, clip_bottom, color, 0);
  }
}

void host_describe_bindings_draw_pane(Host *h, ShmBuffer *b,
                                      const ServicePane *p,
                                      int x0, int y0, int x1, int y1,
                                      int content_y0, int content_rows,
                                      int has_tabs, int focused) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  unsigned char kinds[HOST_DESCRIBE_MAX_LINES];
  int n;
  int scroll;

  if (!host_describe_bindings_active(h) || !p || !b)
    return;
  (void)has_tabs;
  (void)focused;
  n = host_describe_bindings_build_lines_ex(h, lines, kinds,
                                            HOST_DESCRIBE_MAX_LINES);
  host_describe_bindings_clamp(h, &n, &scroll, NULL);
  host_describe_bindings_draw_lines(h, b, lines, kinds, n, scroll, x0, y0,
                                    x1, y1, content_y0, content_rows);
}

void host_describe_bindings_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  unsigned char kinds[HOST_DESCRIBE_MAX_LINES];
  int n;
  int scroll;
  int rows;
  int x0;
  int x1;
  int y0;
  int y1;

  if (!host_describe_bindings_active(h) || !b)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      return;
  }
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->background);
  n = host_describe_bindings_build_lines_ex(h, lines, kinds,
                                            HOST_DESCRIBE_MAX_LINES);
  scroll = h->dbind.scroll;
  rows = h->line_h > 0 ? (y1 - y0) / h->line_h : 1;
  if (rows < 1)
    rows = 1;
  {
    int max_scroll = host_describe_bindings_max_scroll(n, rows);

    if (scroll > max_scroll)
      scroll = max_scroll;
  }
  if (scroll < 0)
    scroll = 0;
  h->dbind.scroll = scroll;
  host_describe_bindings_draw_lines(h, b, lines, kinds, n, scroll, x0, y0,
                                    x1, y1, y0, rows);
}

void host_describe_bindings_status_text(Host *h, char *out, size_t cap,
                                        int log_safe) {
  if (!h || !out || cap == 0)
    return;
  (void)log_safe;
  if (h->dbind.surface[0])
    snprintf(out, cap, "Help: Key Bindings  %s", h->dbind.surface);
  else
    snprintf(out, cap, "%s", "Help: Key Bindings");
}


/* Minimal host-rendered Samples surface (todo 118): the existing `samples`
 * command keeps opening the bounded service Dir listing; this renders the
 * persistent service kind:"builtin" samples record if focused/restored. */
static int host_samples_model_lines(Host *h, char lines[][HOST_DESCRIBE_LINE_CAP],
                                    int max) {
  char resolved[HOST_SAMPLES_DIR_CAP];
  const char *reason = NULL;
  DIR *d;
  struct dirent *de;
  int n = 0;
  int count = 0;
  char names[64][HOST_DESCRIBE_LINE_CAP];

  if (!h || !lines || max <= 0)
    return 0;
  host_describe_add_line(lines, max, &n, "%s", "Samples");
  host_describe_add_line(lines, max, &n, "%s", "");
  if (!host_samples_resolve_dir(h, resolved, sizeof(resolved), &reason)) {
    host_describe_add_line(lines, max, &n, "(samples unavailable: %s)",
                           reason ? reason : "unavailable");
    return n;
  }
  d = opendir(resolved);
  if (!d) {
    host_describe_add_line(lines, max, &n, "(samples unavailable)");
    return n;
  }
  while ((de = readdir(d)) != NULL && count < 64) {
    const char *nm = de->d_name;

    if (!nm || !nm[0] || nm[0] == '.')
      continue;
    if (host_file_path_has_control(nm))
      continue;
    snprintf(names[count], sizeof(names[count]), "%s", nm);
    count++;
  }
  closedir(d);
  /* Deterministic lexical order without leaking the absolute samples path. */
  {
    int i;
    int j;

    for (i = 0; i < count; i++) {
      for (j = i + 1; j < count; j++) {
        if (strcmp(names[j], names[i]) < 0) {
          char tmp[HOST_DESCRIBE_LINE_CAP];

          snprintf(tmp, sizeof(tmp), "%s", names[i]);
          snprintf(names[i], sizeof(names[i]), "%s", names[j]);
          snprintf(names[j], sizeof(names[j]), "%s", tmp);
        }
      }
    }
    for (i = 0; i < count && n < max; i++)
      host_describe_add_line(lines, max, &n, "  %s", names[i]);
  }
  if (count == 0)
    host_describe_add_line(lines, max, &n, "(no samples)");
  return n;
}

void host_samples_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                            int x0, int y0, int x1, int y1,
                            int content_y0, int content_rows,
                            int has_tabs, int focused) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int scroll;

  if (!h || !b || !p || !host_special_can_draw_pane(h, p,
                                                     HOST_SPECIAL_VIEW_SAMPLES))
    return;
  (void)has_tabs;
  (void)focused;
  n = host_samples_model_lines(h, lines, HOST_DESCRIBE_MAX_LINES);
  scroll = p->first_line;
  if (scroll < 0)
    scroll = 0;
  if (scroll > n - 1 && n > 0)
    scroll = n - 1;
  if (scroll < 0)
    scroll = 0;
  host_help_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1, content_y0,
                       content_rows, 0);
}

int host_samples_active(const Host *h) {
  if (!h || !h->special.active ||
      h->special.kind != HOST_SPECIAL_VIEW_SAMPLES)
    return 0;
  if (h->svc)
    return host_special_focused_builtin_kind(h) == HOST_SPECIAL_VIEW_SAMPLES;
  return 1;
}

/* Display/view ("div") buffer rule (todo 125): every non-editable buffer gets
 * q bury and the usual scroll keys (line, page, Home/End). Host-rendered
 * Samples uses this shared viewport helper for line and page movement. */
static int host_samples_scroll_step(Host *h, long long step, int page,
                                    const char *action, const char *seq,
                                    const char *source) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  const ServicePane *p;
  char kbuf[64];
  int n;
  int rows;
  int old_scroll;
  int max_scroll;
  long long raw_target;
  int target;
  int moved;
  int clamped;

  p = host_special_target_pane(h);
  rows = p ? host_pane_content_rows(h, p)
           : (h->line_h > 0 ? (h->status_top - h->content_top) / h->line_h : 1);
  if (rows < 1)
    rows = 1;
  n = host_samples_model_lines(h, lines, HOST_DESCRIBE_MAX_LINES);
  max_scroll = n > rows ? n - rows : 0;
  old_scroll = p && p->first_line > 0 ? p->first_line : 0;
  if (old_scroll > max_scroll)
    old_scroll = max_scroll;
  raw_target = (long long)old_scroll + step;
  target = raw_target < 0 ? 0
           : (raw_target > max_scroll ? max_scroll : (int)raw_target);
  clamped = target != raw_target;
  moved = target != old_scroll;
  if (moved)
    host_builtin_scroll_sync_ui(h, target, source ? source : "key");
  log_escape_text(seq, kbuf, sizeof(kbuf));
  printf("info host_samples_scroll action=%s source=%s seq=%s kind=samples "
         "page=%d rows=%d lines=%d old_scroll=%d scroll=%d max_scroll=%d "
         "moved=%d clamped=%d no_mutation=%d\n",
         action ? action : "scroll", source ? source : "key", kbuf, page,
         rows, n, old_scroll, target, max_scroll, moved, clamped,
         moved ? 0 : 1);
  fflush(stdout);
  if (moved)
    h->redraw_needed = 1;
  return 1;
}

int host_samples_page_key(Host *h, const char *seq, const char *source) {
  const ServicePane *p;
  int dir;
  int rows;
  int page;

  if (!host_samples_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  p = host_special_target_pane(h);
  rows = p ? host_pane_content_rows(h, p)
           : (h->line_h > 0 ? (h->status_top - h->content_top) / h->line_h : 1);
  if (rows < 1)
    rows = 1;
  page = rows > 1 ? rows - 1 : 1;
  return host_samples_scroll_step(h, (long long)dir * page, page,
                                  dir > 0 ? "down" : "up", seq,
                                  source ? source : "key");
}

int host_samples_key(Host *h, const char *seq) {
  if (!host_samples_active(h) || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_special_dismiss_active(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_samples_scroll_step(h, 1, 1, "line-down", seq, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_samples_scroll_step(h, -1, 1, "line-up", seq, "key");
    return 1;
  }
  if (host_samples_page_key(h, seq, "key"))
    return 1;
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_samples_scroll_step(h, -0x7fffffff, 0, "top", seq, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_samples_scroll_step(h, 0x7fffffff, 0, "bottom", seq, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

/* ---------- live-only builtin selection/cursor/line_count sync (todo 118) ---------- */

static void host_builtin_selected_clean(const char *in, char *out, size_t cap) {
  const unsigned char *p = (const unsigned char *)(in ? in : "");
  size_t n = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  while (*p && n + 1 < cap && n < 127) {
    unsigned char c = *p++;

    if (c < 0x20 || c == 0x7f)
      continue;
    out[n++] = (char)c;
  }
  out[n] = '\0';
}

void host_builtin_selection_sync_ui(Host *h, int kind) {
  const ServiceViewEntry *e;
  char selected[160] = "";
  char esc_sel[320] = "";
  char esc_surface[64] = "";
  char fields[640];
  int cursor = 0;
  int line_count = 0;

  if (!h || !h->svc || kind == HOST_SPECIAL_VIEW_NONE)
    return;
  if (h->scroll_target_pane[0])
    return;
  e = host_special_builtin_entry(h, kind);
  if (!e)
    return;
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT: {
    int n = h->about.last_lines;

    if (n <= 0) {
      HostAboutModel m;

      n = host_about_build_model(h, &m);
    }
    cursor = h->about.scroll;
    line_count = n;
    break;
  }
  case HOST_SPECIAL_VIEW_DESCRIBE:
    cursor = h->describe.scroll;
    line_count = h->describe.last_lines;
    snprintf(selected, sizeof(selected), "%s", h->describe.target_view);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    cursor = h->dcmd.scroll;
    line_count = h->dcmd.last_lines;
    snprintf(selected, sizeof(selected), "%s", h->dcmd.command);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    cursor = h->dbind.scroll;
    line_count = h->dbind.last_lines;
    snprintf(selected, sizeof(selected), "%s", h->dbind.target_view);
    break;
  case HOST_SPECIAL_VIEW_BUFFERS: {
    HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
    int total = 0;
    int truncated = 0;
    int count;
    int sel;

    count = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &total,
                                 &truncated);
    sel = h->buflist.selection;
    cursor = sel;
    line_count = count;
    if (count > 0 && sel >= 0 && sel < count)
      snprintf(selected, sizeof(selected), "%s", rows[sel].view);
    break;
  }
  case HOST_SPECIAL_VIEW_OPTIONS: {
    int lines = 0;

    if (h->options.count > 0)
      lines = host_options_span_lines(h, 0, h->options.count - 1);
    cursor = h->options.selection;
    line_count = lines;
    if (h->options.selection >= 0 &&
        h->options.selection < h->options.count)
      snprintf(selected, sizeof(selected), "%s",
               h->options.items[h->options.selection].name);
    break;
  }
  case HOST_SPECIAL_VIEW_MESSAGES:
    cursor = h->messages.scroll;
    line_count = h->msglog.count;
    break;
  case HOST_SPECIAL_VIEW_MAN:
    cursor = h->man.scroll_top;
    if (h->man.have_result && h->man.result.ok) {
      line_count = h->man.result.n_lines;
      if (h->man.section_index >= 0 &&
          h->man.section_index < h->man.result.n_sections &&
          h->man.result.sections[h->man.section_index].title)
        snprintf(selected, sizeof(selected), "%s",
                 h->man.result.sections[h->man.section_index].title);
    }
    break;
  case HOST_SPECIAL_VIEW_VC:
    cursor = h->vc.scroll_top;
    line_count = host_vc_body_lines(h);
    snprintf(selected, sizeof(selected), "%s",
             h->vc.action[0] ? h->vc.action : "vc");
    break;
  case HOST_SPECIAL_VIEW_SEARCH:
    cursor = h->search.scroll_top;
    line_count = h->search.have_result && h->search.result.ok
                     ? h->search.result.n_matches + 1 : 1;
    break;
  case HOST_SPECIAL_VIEW_DOCKER:
    cursor = h->docker.selection >= 0 ? h->docker.selection : 0;
    line_count = h->docker.n_rows;
    snprintf(selected, sizeof(selected), "%s", h->docker.selected_id);
    break;
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    cursor = h->docker.details_scroll;
    line_count = h->docker.details_last_lines;
    snprintf(selected, sizeof(selected), "%s",
             h->docker.details_short_id[0] ? h->docker.details_short_id
                                           : h->docker.details_target_id);
    break;
  case HOST_SPECIAL_VIEW_SAMPLES: {
    char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
    const ServicePane *p = host_special_target_pane(h);

    cursor = p && p->first_line > 0 ? p->first_line : 0;
    line_count = host_samples_model_lines(h, lines,
                                          HOST_DESCRIBE_MAX_LINES);
    break;
  }
  case HOST_SPECIAL_VIEW_TEST_BUF: {
    HostTestBufHit tg;

    if (host_test_buf_active_geom(h, &tg)) {
      cursor = tg.scroll;
      line_count = tg.lay.total_rows;
    }
    else {
      HostTestBufLayout lay;
      const ServicePane *tp = host_special_target_pane(h);

      host_test_buf_build_layout(h, tp ? tp->id : "local", 80, &lay);
      cursor = h->testbuf.scroll;
      line_count = lay.total_rows;
    }
    break;
  }
  case HOST_SPECIAL_VIEW_CODE_NEW:
    return;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS: {
    HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
    int total = 0;
    int truncated = 0;
    int count;
    int sel;

    count = host_code_sessions_collect(h, e, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                       &total, &truncated);
    sel = h->code_sessions.selection;
    cursor = sel;
    line_count = count;
    if (count > 0 && sel >= 0 && sel < count)
      snprintf(selected, sizeof(selected), "%s", rows[sel].id);
    break;
  }
  case HOST_SPECIAL_VIEW_ATTENTION: {
    const ServiceView *av = service_client_view(h->svc);
    const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
    int count = host_attention_clamp(h, NULL);
    int n_att = av ? av->n_attention : 0;
    int sel = h->attention.selection;

    cursor = sel;
    line_count = count;
    if (av && count > 0 && sel >= 0 && sel < count) {
      if (sel < n_att && av->attention[sel].id)
        snprintf(selected, sizeof(selected), "%s", av->attention[sel].id);
      else if (sel >= n_att) {
        int n_sess = host_attention_sessions_collect(
            av, sess, HOST_ATTENTION_MAX_SESSIONS);

        if (sel - n_att < n_sess && sess[sel - n_att]->id)
          snprintf(selected, sizeof(selected), "%s",
                   sess[sel - n_att]->id);
      }
    }
    break;
  }
  default:
    return;
  }
  host_builtin_selected_clean(selected, selected, sizeof(selected));
  if (e->has_builtin && e->builtin_cursor == cursor &&
      e->builtin_line_count == line_count &&
      strcmp(e->builtin_selected ? e->builtin_selected : "", selected) == 0)
    return;
  {
    const char *surface = host_special_surface_for_kind(kind);

    if (!surface || !surface[0])
      return;
    if (json_escape_string(surface, esc_surface, sizeof(esc_surface)) != 0)
      return;
    if (json_escape_string(selected, esc_sel, sizeof(esc_sel)) != 0)
      return;
    snprintf(fields, sizeof(fields),
             "\"action\":\"select\",\"surface\":\"%s\",\"cursor\":%d,"
             "\"selected\":\"%s\",\"line_count\":%d",
             esc_surface, cursor, esc_sel, line_count);
    (void)host_send_window_request(h, "builtin", fields);
  }
}


/* ---------- Todo 173 native Test Buf (Bred Test Buffer equivalent) ---------- */

int host_test_buf_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_TEST_BUF;
}

static void host_test_buf_pane_key(const Host *h, const ServicePane *p,
                                   char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  if (p && p->id && p->id[0])
    snprintf(out, cap, "%s", p->id);
  else if (h && h->special.pane[0])
    snprintf(out, cap, "%s", h->special.pane);
  else
    snprintf(out, cap, "%s", "local");
}

static HostTestBufResize *host_test_buf_resize_find(Host *h,
                                                    const char *pane,
                                                    int create) {
  int i;

  if (!h || !pane)
    return NULL;
  for (i = 0; i < h->testbuf.resizes_n && i < HOST_TEST_BUF_MAX_PANES; i++) {
    if (h->testbuf.resizes[i].valid &&
        strcmp(h->testbuf.resizes[i].pane, pane) == 0)
      return &h->testbuf.resizes[i];
  }
  if (!create || h->testbuf.resizes_n >= HOST_TEST_BUF_MAX_PANES)
    return NULL;
  i = h->testbuf.resizes_n++;
  memset(&h->testbuf.resizes[i], 0, sizeof(h->testbuf.resizes[i]));
  h->testbuf.resizes[i].valid = 1;
  snprintf(h->testbuf.resizes[i].pane, sizeof(h->testbuf.resizes[i].pane),
           "%s", pane);
  return &h->testbuf.resizes[i];
}

static void host_test_buf_build_layout(const Host *h, const char *pane,
                                       int content_cols,
                                       HostTestBufLayout *lay) {
  int bw = 0;
  int bh = 0;
  int i;

  host_test_buf_box_default(content_cols, &bw, &bh);
  if (h && pane) {
    for (i = 0; i < h->testbuf.resizes_n &&
                i < HOST_TEST_BUF_MAX_PANES; i++) {
      const HostTestBufResize *r = &h->testbuf.resizes[i];

      if (r->valid && strcmp(r->pane, pane) == 0) {
        if (r->w > 0)
          bw = r->w;
        if (r->h > 0)
          bh = r->h;
        break;
      }
    }
  }
  host_test_buf_layout_build(lay, content_cols, bw, bh,
                             h ? h->testbuf.move_right : 0);
}

static int host_test_buf_cols_for(const Host *h, int x0, int x1) {
  int cols;

  if (!h || h->cell_w <= 0.0 || x1 <= x0)
    return 1;
  cols = (int)floor((double)(x1 - x0) / h->cell_w);
  return cols > 0 ? cols : 1;
}

static int host_test_buf_build_geom(Host *h, const ServicePane *p,
                                    const char *pane_id, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows, HostTestBufHit *g) {
  int scroll = 0;
  int s;
  int pane_x0;
  int pane_x1;
  HostScrollbarGeom sb;

  if (!h || !g)
    return 0;
  memset(g, 0, sizeof(*g));
  g->p = p;
  snprintf(g->pane, sizeof(g->pane), "%s", pane_id ? pane_id : "local");
  s = h->scale > 0 ? h->scale : 1;
  pane_x0 = x0;
  pane_x1 = x1;
  /* Match the host pane text origin (4 logical px left inset; the script
   * click grid uses the same origin for non-editable buffers). */
  x0 += 4 * s;
  if (x0 >= x1)
    x0 = x1 > 0 ? x1 - 1 : 0;
  g->x0 = x0;
  g->x1 = x1;
  g->pane_x1 = pane_x1;
  g->y0 = y0;
  g->y1 = y1;
  g->content_y0 = content_y0;
  g->content_rows = content_rows > 0 ? content_rows : 1;
  g->content_bottom = content_y0 + g->content_rows * h->line_h;
  if (g->content_bottom > y1)
    g->content_bottom = y1;
  if (g->content_bottom <= g->content_y0 || x1 <= x0)
    return 0;
  g->cols = host_test_buf_cols_for(h, x0, pane_x1);
  scroll = p ? (p->first_line > 0 ? p->first_line : 0)
             : (h->testbuf.scroll > 0 ? h->testbuf.scroll : 0);
  g->scroll = scroll;
  host_test_buf_build_layout(h, g->pane, g->cols, &g->lay);
  if (g->scroll > g->lay.total_rows - g->content_rows)
    g->scroll = g->lay.total_rows > g->content_rows
                    ? g->lay.total_rows - g->content_rows : 0;
  if (g->scroll < 0)
    g->scroll = 0;
  /* Reserve the normal right-edge vertical scrollbar strip whenever the
   * rendered Test Buf overflows the visible pane rows. Rebuild the layout
   * for the narrower content width so rich content/targets stay clear of
   * the scrollbar exactly like a normal scrollable buffer pane. */
  memset(&sb, 0, sizeof(sb));
  if (g->lay.total_rows > g->content_rows &&
      host_sb_v_geom(s, pane_x0, content_y0, pane_x1, y1,
                     g->lay.total_rows, g->content_rows, g->scroll, 0, 0,
                     &sb)) {
    int content_x1 = pane_x1 - SCROLLBAR_W_LOGICAL * s;
    int cols;
    HostTestBufLayout lay2;
    HostScrollbarGeom sb2;

    if (content_x1 < x0 + s)
      content_x1 = pane_x1;
    cols = host_test_buf_cols_for(h, x0, content_x1);
    host_test_buf_build_layout(h, g->pane, cols, &lay2);
    if (content_x1 != pane_x1 && lay2.total_rows > g->content_rows) {
      if (g->scroll > lay2.total_rows - g->content_rows)
        g->scroll = lay2.total_rows - g->content_rows;
      if (g->scroll < 0)
        g->scroll = 0;
      g->x1 = content_x1;
      g->cols = cols;
      g->lay = lay2;
      memset(&sb2, 0, sizeof(sb2));
      if (host_sb_v_geom(s, pane_x0, content_y0, pane_x1, y1,
                         g->lay.total_rows, g->content_rows, g->scroll, 0,
                         0, &sb2)) {
        g->sb = sb2;
        g->has_sb = 1;
      }
    }
    else if (content_x1 == pane_x1 && lay2.total_rows > g->content_rows) {
      g->sb = sb;
      g->has_sb = 1;
    }
  }
  if (!g->has_sb) {
    /* No valid scrollbar geometry: keep full pane width/content. */
    g->x1 = pane_x1;
    g->cols = host_test_buf_cols_for(h, x0, pane_x1);
    host_test_buf_build_layout(h, g->pane, g->cols, &g->lay);
    if (g->scroll > g->lay.total_rows - g->content_rows)
      g->scroll = g->lay.total_rows > g->content_rows
                      ? g->lay.total_rows - g->content_rows : 0;
    if (g->scroll < 0)
      g->scroll = 0;
  }
  return 1;
}

/* Resolve the pane under the pointer (or the host-local core rectangle). */
static int host_test_buf_geom_at(Host *h, double lx, double ly,
                                 HostTestBufHit *g) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  int s;
  int W;
  int x0, x1, y0, y1;
  int content_y0, content_rows;
  int bx, by;

  if (!h || !g || !host_test_buf_active(h) || h->line_h <= 0 ||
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
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
        p == host_confirm_pane(h)) {
      int shift = host_confirm_shift_rows(h, p);

      content_y0 += shift * h->line_h;
      content_rows -= shift;
      if (content_rows < 1)
        content_rows = 1;
    }
    else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v)) {
      content_y0 += h->line_h;
      content_rows -= 1;
      if (content_rows < 1)
        content_rows = 1;
    }
  }
  else {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_y0 = host_local_content_y0(h);
    content_rows = host_local_content_rows(h);
    if (content_rows < 1)
      content_rows = 1;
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
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (bx < x0 || bx >= x1 || by < y0 || by >= y1)
    return 0;
  {
    char pane_id[HOST_TEST_BUF_PANE_CAP];
    int ok;

    host_test_buf_pane_key(h, p, pane_id, sizeof(pane_id));
    ok = host_test_buf_build_geom(h, p, pane_id, x0, y0, x1, y1,
                                  content_y0, content_rows, g);
    if (!ok)
      return 0;
  }
  return 1;
}

static const HostTestBufTarget *host_test_buf_hit_geom(
    const Host *h, const HostTestBufHit *g, double lx, double ly,
    int *out_row, int *out_col) {
  int s = h->scale > 0 ? h->scale : 1;
  int bx = (int)(lx * (double)s);
  int by = (int)(ly * (double)s);
  int row;
  int col;

  if (out_row)
    *out_row = -1;
  if (out_col)
    *out_col = -1;
  if (!g || bx < g->x0 || bx >= g->x1 || by < g->content_y0 ||
      by >= g->content_bottom)
    return NULL;
  row = (by - g->content_y0) / (h->line_h > 0 ? h->line_h : 1);
  col = (int)floor(((double)bx - (double)g->x0) / h->cell_w);
  if (out_row)
    *out_row = row;
  if (out_col)
    *out_col = col;
  return host_test_buf_target_at(&g->lay, g->scroll, row, col);
}

static int host_test_buf_pane_geom(Host *h, const ServicePane *p,
                                   const char *pane_override,
                                   HostTestBufHit *g) {
  const ServiceView *v;
  int s;
  int W;
  int x0, x1, y0, y1;
  int content_y0, content_rows;
  char pane_id[HOST_TEST_BUF_PANE_CAP];

  if (!h || !g)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v && v->n_panes > 0) {
    if (!p || !p->id)
      return 0;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
        p == host_confirm_pane(h)) {
      int shift = host_confirm_shift_rows(h, p);

      content_y0 += shift * h->line_h;
      content_rows -= shift;
      if (content_rows < 1)
        content_rows = 1;
    }
    else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v)) {
      content_y0 += h->line_h;
      content_rows -= 1;
      if (content_rows < 1)
        content_rows = 1;
    }
  }
  else {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_y0 = host_local_content_y0(h);
    content_rows = host_local_content_rows(h);
    if (content_rows < 1)
      content_rows = 1;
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
  if (pane_override && pane_override[0])
    snprintf(pane_id, sizeof(pane_id), "%s", pane_override);
  else
    host_test_buf_pane_key(h, p, pane_id, sizeof(pane_id));
  return host_test_buf_build_geom(h, p, pane_id, x0, y0, x1, y1,
                                  content_y0, content_rows, g);
}

static int host_test_buf_active_geom(Host *h, HostTestBufHit *g) {
  const ServiceView *v;
  const ServicePane *p = NULL;

  if (!h || !g)
    return 0;
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v && v->n_panes > 0) {
    p = service_active_pane(v);
    if (!p || !p->id || !host_special_has_pane(h, p->id))
      p = host_special_target_pane(h);
  }
  return host_test_buf_pane_geom(h, p, NULL, g);
}

static int host_test_buf_scroll_by_pane(Host *h, const ServicePane *p,
                                        int delta, const char *source) {
  HostTestBufHit g;
  char pane[HOST_TEST_BUF_PANE_CAP];
  int before;
  int rows;
  int max_scroll;
  int moved;
  int scroll;

  if (!h || delta == 0)
    return 0;
  if (p && p->id && p->id[0])
    snprintf(pane, sizeof(pane), "%s", p->id);
  else if (!h->svc)
    snprintf(pane, sizeof(pane), "local");
  else {
    const ServicePane *tp = host_special_target_pane(h);

    host_test_buf_pane_key(h, tp, pane, sizeof(pane));
  }
  if (!host_test_buf_pane_geom(h, p, pane, &g)) {
    HostTestBufLayout lay;

    host_test_buf_build_layout(h, pane, 80, &lay);
    memset(&g, 0, sizeof(g));
    g.lay = lay;
    g.content_rows = h->svc ? 1 : host_local_content_rows(h);
    if (g.content_rows < 1)
      g.content_rows = 1;
    g.scroll = h->testbuf.scroll;
    snprintf(g.pane, sizeof(g.pane), "%s", pane);
  }
  rows = g.content_rows;
  max_scroll = g.lay.total_rows > rows ? g.lay.total_rows - rows : 0;
  before = h->svc ? g.scroll : h->testbuf.scroll;
  if (h->svc && p && p->id && p->id[0]) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *ap = v ? service_active_pane(v) : NULL;

    if (!ap || !ap->id || strcmp(ap->id, p->id) != 0) {
      const char *src = source ? source : "scroll";
      int want;

      if (before + delta < 0)
        want = 0;
      else if (before + delta > max_scroll)
        want = max_scroll;
      else
        want = before + delta;
      moved = want != before;
      if (moved) {
        char esc[128];
        char fields[256];

        if (json_escape_string(p->id, esc, sizeof(esc)) == 0) {
          snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", esc,
                   want);
          (void)host_send_window_request(h, "view-scroll", fields);
        }
        host_special_scroll_cache_set(h, HOST_SPECIAL_VIEW_TEST_BUF, p->id,
                                      want);
        h->redraw_needed = 1;
      }
      printf("info test_buf_scroll action=scroll pane=%s delta=%d lines=%d "
             "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d "
             "source=%s\n",
             g.pane[0] ? g.pane : "-", delta, g.lay.total_rows, want, before,
             rows, max_scroll, moved, src);
      fflush(stdout);
      return moved;
    }
  }
  h->testbuf.scroll = before;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    scroll = (int)want;
    h->testbuf.scroll = scroll;
  }
  moved = scroll != before;
  if (h->svc) {
    if (moved)
      host_builtin_scroll_sync_ui(h, scroll, source);
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_TEST_BUF);
  }
  printf("info test_buf_scroll action=scroll pane=%s delta=%d lines=%d "
         "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s\n",
         g.pane[0] ? g.pane : "-", delta, g.lay.total_rows, scroll, before,
         rows, max_scroll, moved, source ? source : "scroll");
  fflush(stdout);
  if (moved)
    h->redraw_needed = 1;
  return moved;
}

static void host_test_buf_log_status(Host *h, const char *event,
                                     const char *source, int refreshed) {
  HostTestBufHit g;
  int ok;

  if (!h)
    return;
  if (!host_test_buf_active(h)) {
    printf("info test_buf_%s active=0 pane= cols=0 lines=0 section_rows=0 "
           "scroll=0 rows=0 move=%s move_count=%d resizes=%d hover=none "
           "refreshed=%d source=%s\n",
           event ? event : "status", h->testbuf.move_right ? "right" : "left",
           h->testbuf.move_count, h->testbuf.resizes_n, refreshed,
           source ? source : "");
    fflush(stdout);
    return;
  }
  ok = host_test_buf_active_geom(h, &g);
  if (!ok) {
    HostTestBufLayout lay;
    char pane[HOST_TEST_BUF_PANE_CAP];

    host_test_buf_pane_key(h, host_special_target_pane(h), pane,
                           sizeof(pane));
    host_test_buf_build_layout(h, pane, 80, &lay);
    memset(&g, 0, sizeof(g));
    snprintf(g.pane, sizeof(g.pane), "%s", pane);
    g.lay = lay;
    g.content_rows = 10;
    g.scroll = h->testbuf.scroll;
  }
  printf("info test_buf_%s active=1 pane=%s cols=%d lines=%d section_rows=%d "
         "scroll=%d rows=%d move=%s move_count=%d resizes=%d hover=%s "
         "refreshed=%d source=%s\n",
         event ? event : "status", g.pane[0] ? g.pane : "-",
         g.lay.content_cols, g.lay.total_rows, g.lay.total_rows,
         h->svc ? g.scroll : h->testbuf.scroll, g.content_rows,
         h->testbuf.move_right ? "right" : "left", h->testbuf.move_count,
         h->testbuf.resizes_n,
         host_test_buf_target_name(h->testbuf.hover_kind),
         refreshed, source ? source : "");
  fflush(stdout);
}

static void host_test_buf_log_sections(Host *h, const char *source) {
  HostTestBufHit g;
  HostTestBufLayout lay;

  if (!h)
    return;
  if (!host_test_buf_active_geom(h, &g)) {
    host_test_buf_build_layout(h, "local", 80, &lay);
  }
  else
    lay = g.lay;
  printf("info test_buf_sections intro=1 circle=1 embedded=2 resize=1 move=1 "
         "icons=3 design=2 swatches=3 picker=3 alpha=26 end=1 emph=2 "
         "total_rows=%d swatches_stacked=%d intro_row=%d circle_row=%d "
         "embedded_panel_row=%d embedded_code_row=%d resize_row=%d resize_w=%d "
         "resize_h=%d move_row=%d icons_row=%d design_row=%d picker_row=%d "
         "alpha_row=%d end_row=%d source=%s\n",
         lay.total_rows, lay.swatches_stacked, lay.intro_row, lay.circle_row,
         lay.embedded_panel_row, lay.embedded_code_row, lay.resize_row,
         lay.box_w,
         lay.box_h, lay.move_row, lay.icons_row, lay.design_row,
         lay.picker_row, lay.alpha_row, lay.end_row,
         source ? source : "");
  fflush(stdout);
}

static void host_test_buf_log_geometry(Host *h, const char *source) {
  HostTestBufHit g;
  int i;

  if (!h || !host_test_buf_active_geom(h, &g))
    return;
  printf("info test_buf_geometry pane=%s x0=%d y0=%d x1=%d pane_x1=%d "
         "content_y0=%d content_bottom=%d cols=%d rows=%d cell=%.2f "
         "line_h=%d scroll=%d scale=%d has_sb=%d sb_x0=%d sb_y0=%d "
         "sb_x1=%d sb_y1=%d sb_track_y0=%d sb_track_y1=%d sb_thumb_y0=%d "
         "sb_thumb_y1=%d sb_total=%d sb_visible=%d sb_max=%d sb_pos=%d "
         "focused=1 source=%s\n",
         g.pane[0] ? g.pane : "-", g.x0, g.y0, g.x1, g.pane_x1,
         g.content_y0, g.content_bottom, g.lay.content_cols, g.content_rows,
         h->cell_w, h->line_h, g.scroll, h->scale > 0 ? h->scale : 1,
         g.has_sb, g.sb.x0, g.sb.y0, g.sb.x1, g.sb.y1, g.sb.track_y0,
         g.sb.track_y1, g.sb.thumb_pos, g.sb.thumb_pos + g.sb.thumb_len,
         g.sb.total, g.sb.visible, g.sb.max_scroll, g.sb.pos,
         source ? source : "");
  for (i = 0; i < g.lay.n_targets; i++) {
    const HostTestBufTarget *t = &g.lay.targets[i];

    printf("info test_buf_target name=%s section=%d row0=%d row1=%d col0=%d "
           "col1=%d pane=%s source=%s\n",
           t->name, t->section, t->row0, t->row1, t->col0, t->col1,
           g.pane[0] ? g.pane : "-", source ? source : "");
  }
  fflush(stdout);
}

static void host_test_buf_log_tokens(Host *h, const char *source) {
  const HostPalette *pal = h ? host_palette(h) : NULL;
  int i;

  if (!pal)
    return;
  printf("info test_buf_theme name=\"%s\" family=%s mode=%s source=%s\n",
         host_test_buf_theme_name(h), host_theme_family_name(h),
         host_theme_mode_name(h), source ? source : "");
  for (i = 0; i < HOST_TEST_BUF_SWATCH_ROWS; i++) {
    HostColor c = host_test_buf_token_color(pal, i);

    printf("info test_buf_token index=%d name=\"%s\" rgb=%u,%u,%u "
           "source=%s\n",
           i, host_test_buf_token_name(i), (unsigned)c.r, (unsigned)c.g,
           (unsigned)c.b, source ? source : "");
  }
  fflush(stdout);
}

int host_test_buf_open(Host *h, const char *source) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  int was;
  HostTestBufHit g;
  char pane[HOST_TEST_BUF_PANE_CAP];

  if (!h || (!h->svc && !h->core))
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  if (host_options_active(h))
    host_options_close_ui(h, source ? source : "testbuf", "close");
  if (host_man_active(h) || h->man.active)
    host_man_cancel_ui(h, source ? source : "testbuf");
  if (host_buffers_active(h))
    host_buffers_close_ui(h, source ? source : "testbuf", "close");
  if (host_describe_active(h))
    host_describe_close_ui(h, source ? source : "testbuf", "close");
  if (host_about_active(h))
    host_about_close_ui(h, source ? source : "testbuf", "close");
  if (host_describe_command_active(h))
    host_describe_command_close_ui(h, source ? source : "testbuf", "close");
  if (host_describe_bindings_active(h))
    host_describe_bindings_close_ui(h, source ? source : "testbuf", "close");
  if (host_messages_active(h))
    host_messages_close_ui(h, source ? source : "testbuf", "close");
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    p = service_active_pane(v);
    if ((!p || !p->id) && !(v->n_panes == 0 && v->has_buffer)) {
      printf("info test_buf_open ok=0 active=0 reason=no_pane source=%s\n",
             source ? source : "");
      fflush(stdout);
      return 0;
    }
  }
  was = h->svc ? host_special_builtin_live(h, HOST_SPECIAL_VIEW_TEST_BUF)
               : host_test_buf_active(h);
  if (h->svc) {
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_TEST_BUF, source, "open",
                              0)) {
      printf("info test_buf_open ok=0 active=0 reason=service_error "
             "source=%s\n", source ? source : "");
      fflush(stdout);
      return 0;
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
  }
  else {
    if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_TEST_BUF) {
      if (p && p->id)
        host_special_add_pane(h, p->id);
    }
    else {
      host_special_begin(h, HOST_SPECIAL_VIEW_TEST_BUF,
                         p && p->id ? p->id : NULL);
    }
    if (p && p->id)
      snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
    else
      h->special.pane[0] = '\0';
  }
  if (!was) {
    h->testbuf.scroll = 0;
    h->testbuf.suppress_close = 0;
    h->testbuf.move_right = 0;
    h->testbuf.move_count = 0;
    h->testbuf.resizes_n = 0;
    memset(h->testbuf.resizes, 0, sizeof(h->testbuf.resizes));
    h->testbuf.hover_kind = 0;
    h->testbuf.hover_pane[0] = '\0';
    h->testbuf.drag_active = 0;
  }
  h->pending_prefix[0] = '\0';
  host_test_buf_pane_key(h, host_special_target_pane(h), pane, sizeof(pane));
  if (h->svc) {
    v = service_client_view(h->svc);
    p = service_active_pane(v);
    if (p)
      host_test_buf_pane_key(h, p, pane, sizeof(pane));
  }
  if (host_test_buf_active_geom(h, &g)) {
    h->testbuf.last_lines = g.lay.total_rows;
    snprintf(pane, sizeof(pane), "%s", g.pane);
  }
  else {
    HostTestBufLayout lay;

    host_test_buf_build_layout(h, pane, 80, &lay);
    h->testbuf.last_lines = lay.total_rows;
  }
  printf("info test_buf_open ok=1 active=1 pane=%s lines=%d scroll=%d "
         "move=%s refreshed=%d source=%s\n",
         pane, h->testbuf.last_lines,
         h->svc ? ((g.content_rows > 0) ? g.scroll : h->testbuf.scroll)
                : h->testbuf.scroll,
         h->testbuf.move_right ? "right" : "left", was ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  host_test_buf_log_status(h, "status", source ? source : "open", was ? 1 : 0);
  host_test_buf_log_geometry(h, source ? source : "open");
  host_test_buf_log_sections(h, source ? source : "open");
  host_test_buf_log_tokens(h, source ? source : "open");
  h->redraw_needed = 1;
  return 1;
}

int host_test_buf_clone_pane(Host *h, const char *from_pane,
                             const char *to_pane) {
  HostTestBufResize *r;
  int src = -1;
  int i;

  if (!h || !from_pane || !to_pane || !from_pane[0] || !to_pane[0])
    return 0;
  if (strcmp(from_pane, to_pane) == 0)
    return 1;
  for (i = 0; i < h->testbuf.resizes_n &&
              i < HOST_TEST_BUF_MAX_PANES; i++) {
    if (h->testbuf.resizes[i].valid &&
        strcmp(h->testbuf.resizes[i].pane, from_pane) == 0) {
      src = i;
      break;
    }
  }
  r = host_test_buf_resize_find(h, to_pane, 1);
  if (!r)
    return 0;
  if (src >= 0) {
    r->w = h->testbuf.resizes[src].w;
    r->h = h->testbuf.resizes[src].h;
  }
  else {
    r->w = 0;
    r->h = 0;
  }
  return 1;
}

static void host_test_buf_log_action(Host *h, const HostTestBufTarget *t,
                                     const char *action, const char *pane,
                                     const char *source, int ok,
                                     int no_mutation) {
  char esc[160];

  log_escape_text_limit(pane ? pane : "-", esc, sizeof(esc), 96);
  printf("info test_buf_action action=%s target=%s pane=%s move=%s "
         "move_count=%d resizes=%d ok=%d response_ok=%d no_mutation=%d "
         "source=%s\n",
         action ? action : "noop", t ? t->name : "none",
         esc[0] ? esc : "-", h && h->testbuf.move_right ? "right" : "left",
         h ? h->testbuf.move_count : 0, h ? h->testbuf.resizes_n : 0,
         ok ? 1 : 0, ok ? 1 : 0, no_mutation ? 1 : 0,
         source ? source : "pointer");
  fflush(stdout);
}

int host_test_buf_move_toggle(Host *h, const char *source) {
  if (!h)
    return 0;
  if (!host_test_buf_active(h)) {
    printf("info test_buf_move active=0 move=left move_count=0 ok=0 "
           "reason=not_active source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  h->testbuf.move_right = !h->testbuf.move_right;
  h->testbuf.move_count++;
  printf("info test_buf_move active=1 move=%s move_count=%d panes=%d ok=1 "
         "source=%s\n",
         h->testbuf.move_right ? "right" : "left", h->testbuf.move_count,
         h->special.n_panes, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_test_buf_pointer_click(Host *h, double lx, double ly,
                                const char *source) {
  HostTestBufHit g;
  const HostTestBufTarget *t;
  const char *src = source ? source : "pointer";
  int ok = 1;
  int no_mutation = 0;

  if (!h || !host_test_buf_active(h))
    return 0;
  if (!host_test_buf_geom_at(h, lx, ly, &g)) {
    host_test_buf_log_action(h, NULL, "noop", "-", src, 0, 1);
    return 1;
  }
  t = host_test_buf_hit_geom(h, &g, lx, ly, NULL, NULL);
  if (!t) {
    host_test_buf_log_action(h, NULL, "noop", g.pane, src, 1, 1);
    h->redraw_needed = 1;
    return 1;
  }
  switch (t->kind) {
  case HOST_TEST_BUF_TARGET_CIRCLE:
    printf("info test_buf_circle action=click hover=%d pane=%s source=%s\n",
           (h->testbuf.hover_kind == HOST_TEST_BUF_TARGET_CIRCLE &&
            strcmp(h->testbuf.hover_pane, g.pane) == 0) ? 1 : 0,
           g.pane, src);
    fflush(stdout);
    host_test_buf_log_action(h, t, "circle", g.pane, src, 1, 1);
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_MOVE_BOX:
    (void)host_execute_named(h, "move", src, "run");
    host_test_buf_log_action(h, t, "move", g.pane, src, 1, 0);
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_INTRO_SPLIT:
  case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT:
  case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK:
    host_test_buf_log_action(h, t, "split", g.pane, src, 1, 0);
    (void)host_execute_named(h, "split", src, "run");
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_INTRO_TEST_BUF:
    host_test_buf_log_action(h, t, "test-buf", g.pane, src, 1, 0);
    (void)host_execute_named(h, "test buf", src, "run");
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_INTRO_BUFFERS:
    host_test_buf_log_action(h, t, "buffers", g.pane, src, 1, 0);
    (void)host_execute_named(h, "buffers", src, "run");
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_EMBEDDED_PANEL:
  case HOST_TEST_BUF_TARGET_EMBEDDED_CODE:
    host_test_buf_log_action(
        h, t,
        t->kind == HOST_TEST_BUF_TARGET_EMBEDDED_PANEL
            ? "embedded-panel" : "embedded-code",
        g.pane, src, 1, 1);
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_RESIZE_HANDLE:
    host_test_buf_log_action(h, t, "resize-handle", g.pane, src, 1, 1);
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT:
  case HOST_TEST_BUF_TARGET_YELL_WORDS_DARK:
  case HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT:
  case HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK:
    host_test_buf_log_action(h, t, "yell", g.pane, src, 1, 0);
    (void)host_execute_named(h, "yell", src, "run");
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT:
  case HOST_TEST_BUF_TARGET_DIR_ICON_DARK:
  case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT:
  case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK:
    host_test_buf_log_action(
        h, t,
        (t->kind == HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT ||
         t->kind == HOST_TEST_BUF_TARGET_DIR_ICON_DARK)
            ? "dir-icon" : "dir-nav",
        g.pane, src, 1, 0);
    (void)host_execute_named(h, "open dir", src, "run");
    h->redraw_needed = 1;
    return 1;
  case HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT:
  case HOST_TEST_BUF_TARGET_DIR_NAV_DARK:
    host_test_buf_log_action(h, t, "dir-nav", g.pane, src, 1, 0);
    (void)host_execute_named(h, "goto home", src, "run");
    h->redraw_needed = 1;
    return 1;
  default:
    ok = 0;
    no_mutation = 1;
    break;
  }
  host_test_buf_log_action(h, t, "noop", g.pane, src, ok, no_mutation);
  h->redraw_needed = 1;
  return 1;
}

int host_test_buf_pointer_press(Host *h, double lx, double ly,
                                const char *source) {
  HostTestBufHit g;
  const HostTestBufTarget *t;
  int row = -1;
  int col = -1;

  if (!h || !host_test_buf_active(h))
    return 0;
  if (!host_test_buf_geom_at(h, lx, ly, &g))
    return 0;
  t = host_test_buf_hit_geom(h, &g, lx, ly, &row, &col);
  if (t && t->kind == HOST_TEST_BUF_TARGET_RESIZE_HANDLE) {
    HostTestBufResize *r = host_test_buf_resize_find(h, g.pane, 1);

    h->testbuf.drag_active = 1;
    h->testbuf.drag_moved = 0;
    snprintf(h->testbuf.drag_pane, sizeof(h->testbuf.drag_pane), "%s",
             g.pane);
    h->testbuf.drag_start_col = col;
    h->testbuf.drag_start_abs_row = g.scroll + row;
    h->testbuf.drag_start_w = g.lay.box_w;
    h->testbuf.drag_start_h = g.lay.box_h;
    if (r) {
      r->w = g.lay.box_w;
      r->h = g.lay.box_h;
    }
    printf("info test_buf_resize action=start pane=%s w=%d h=%d pane_cols=%d "
           "pane_rows=%d source=%s\n",
           g.pane, g.lay.box_w, g.lay.box_h, g.cols, g.content_rows,
           source ? source : "pointer");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  return host_test_buf_pointer_click(h, lx, ly, source);
}

int host_test_buf_pointer_hover(Host *h, double lx, double ly,
                                const char *source) {
  HostTestBufHit g;
  const HostTestBufTarget *t = NULL;
  int new_kind = HOST_TEST_BUF_TARGET_NONE;
  char new_pane[HOST_TEST_BUF_PANE_CAP] = "";
  int old_kind;
  int changed;

  if (!h || !host_test_buf_active(h))
    return 0;
  if (host_test_buf_geom_at(h, lx, ly, &g)) {
    t = host_test_buf_hit_geom(h, &g, lx, ly, NULL, NULL);
    if (t) {
      new_kind = t->kind;
      snprintf(new_pane, sizeof(new_pane), "%s", g.pane);
    }
  }
  old_kind = h->testbuf.hover_kind;
  changed = old_kind != new_kind ||
            strcmp(h->testbuf.hover_pane, new_pane) != 0;
  if (changed) {
    h->testbuf.hover_kind = new_kind;
    snprintf(h->testbuf.hover_pane, sizeof(h->testbuf.hover_pane), "%s",
             new_pane);
    printf("info test_buf_hover active=%d target=%s pane=%s source=%s\n",
           new_kind != HOST_TEST_BUF_TARGET_NONE ? 1 : 0,
           host_test_buf_target_name(new_kind),
           new_pane[0] ? new_pane : "-", source ? source : "pointer");
    fflush(stdout);
    if (old_kind == HOST_TEST_BUF_TARGET_CIRCLE ||
        new_kind == HOST_TEST_BUF_TARGET_CIRCLE ||
        old_kind != HOST_TEST_BUF_TARGET_NONE ||
        new_kind != HOST_TEST_BUF_TARGET_NONE)
      h->redraw_needed = 1;
  }
  return new_kind != HOST_TEST_BUF_TARGET_NONE;
}

int host_test_buf_pointer_cursor_at(Host *h, double lx, double ly) {
  HostTestBufHit g;
  const HostTestBufTarget *t;

  if (!h || !host_test_buf_active(h))
    return 0;
  if (!host_test_buf_geom_at(h, lx, ly, &g))
    return 0;
  t = host_test_buf_hit_geom(h, &g, lx, ly, NULL, NULL);
  return t != NULL;
}

void host_test_buf_pointer_leave(Host *h) {
  if (!h || !host_test_buf_active(h))
    return;
  if (h->testbuf.hover_kind != HOST_TEST_BUF_TARGET_NONE ||
      h->testbuf.hover_pane[0]) {
    int old = h->testbuf.hover_kind;

    h->testbuf.hover_kind = HOST_TEST_BUF_TARGET_NONE;
    h->testbuf.hover_pane[0] = '\0';
    printf("info test_buf_hover active=0 target=none pane=- source=leave\n");
    fflush(stdout);
    if (old == HOST_TEST_BUF_TARGET_CIRCLE ||
        old != HOST_TEST_BUF_TARGET_NONE)
      h->redraw_needed = 1;
  }
  if (h->testbuf.drag_active) {
    h->testbuf.drag_active = 0;
    snprintf(h->testbuf.hover_pane, sizeof(h->testbuf.hover_pane), "%s", "");
    h->redraw_needed = 1;
  }
}

void host_test_buf_drag_motion(Host *h, double lx, double ly,
                               const char *source) {
  HostTestBufHit g;
  int row = -1;
  int col = -1;
  int new_w;
  int new_h;
  int bx;
  int maxw;
  HostTestBufResize *r;

  if (!h || !h->testbuf.drag_active)
    return;
  if (!host_test_buf_geom_at(h, lx, ly, &g))
    return;
  if (strcmp(g.pane, h->testbuf.drag_pane) != 0)
    return;
  if (!host_test_buf_hit_geom(h, &g, lx, ly, &row, &col)) {
    /* Still track drag when pointer leaves a target cell but stays in pane. */
    int s = h->scale > 0 ? h->scale : 1;
    int sx = (int)(lx * (double)s);
    int sy = (int)(ly * (double)s);

    if (sx < g.x0 || sx >= g.x1 || sy < g.content_y0 ||
        sy >= g.content_bottom)
      return;
    row = (sy - g.content_y0) / (h->line_h > 0 ? h->line_h : 1);
    col = (int)floor(((double)sx - (double)g.x0) / h->cell_w);
  }
  (void)row;
  bx = g.cols >= 10 ? 2 : 0;
  maxw = g.cols - bx;
  if (maxw > HOST_TEST_BUF_RESIZE_MAX_W)
    maxw = HOST_TEST_BUF_RESIZE_MAX_W;
  if (maxw < HOST_TEST_BUF_RESIZE_MIN_W)
    maxw = g.cols > 0 ? g.cols : 1;
  new_w = h->testbuf.drag_start_w + (col - h->testbuf.drag_start_col);
  new_h = h->testbuf.drag_start_h +
          ((g.scroll + row) - h->testbuf.drag_start_abs_row);
  if (new_w < HOST_TEST_BUF_RESIZE_MIN_W)
    new_w = HOST_TEST_BUF_RESIZE_MIN_W;
  if (new_w > maxw)
    new_w = maxw;
  if (new_h < HOST_TEST_BUF_RESIZE_MIN_H)
    new_h = HOST_TEST_BUF_RESIZE_MIN_H;
  if (new_h > HOST_TEST_BUF_RESIZE_MAX_H)
    new_h = HOST_TEST_BUF_RESIZE_MAX_H;
  if (new_w < 2)
    new_w = 2;
  r = host_test_buf_resize_find(h, g.pane, 1);
  if (!r)
    return;
  if (r->w != new_w || r->h != new_h) {
    r->w = new_w;
    r->h = new_h;
    h->testbuf.drag_moved = 1;
    printf("info test_buf_resize action=drag pane=%s w=%d h=%d source=%s\n",
           g.pane, r->w, r->h, source ? source : "pointer");
    fflush(stdout);
    h->redraw_needed = 1;
  }
}

void host_test_buf_drag_end(Host *h, double lx, double ly,
                            const char *source) {
  const char *pane;
  HostTestBufResize *r;
  int w = 0;
  int hgt = 0;

  if (!h || !h->testbuf.drag_active)
    return;
  host_test_buf_drag_motion(h, lx, ly, source ? source : "pointer");
  pane = h->testbuf.drag_pane;
  r = host_test_buf_resize_find(h, pane, 0);
  if (r) {
    w = r->w;
    hgt = r->h;
  }
  printf("info test_buf_resize action=end pane=%s w=%d h=%d moved=%d "
         "source=%s\n",
         pane[0] ? pane : "-", w, hgt, h->testbuf.drag_moved ? 1 : 0,
         source ? source : "pointer");
  fflush(stdout);
  h->testbuf.drag_active = 0;
  h->testbuf.drag_moved = 0;
  h->redraw_needed = 1;
}

int host_test_buf_scroll_by(Host *h, int delta, const char *source) {
  const ServicePane *p;

  if (!host_test_buf_active(h) || delta == 0)
    return 0;
  p = host_special_target_pane(h);
  return host_test_buf_scroll_by_pane(h, p, delta, source);
}

/* Scroll a service-backed host special pane that is not the active pane.
 * Existing special handlers operate on the active surface, so temporarily
 * bind the pane/kind/scroll mirror, send view-scroll for the explicit pane via
 * host_builtin_scroll_sync_ui, and restore the active surface afterwards. */
int host_special_scroll_by_pane(Host *h, const ServicePane *p, int kind,
                                int delta, const char *source) {
  HostSpecialView saved_special;
  char saved_target[HOST_SPECIAL_PANE_CAP];
  int saved_kind;
  int saved_scroll;
  int moved = 0;

  if (!h || !h->svc || !p || !p->id || !p->id[0] ||
      kind == HOST_SPECIAL_VIEW_NONE || delta == 0)
    return 0;
  saved_special = h->special;
  saved_scroll = host_builtin_host_scroll(h, kind);
  snprintf(saved_target, sizeof(saved_target), "%s", h->scroll_target_pane);
  saved_kind = h->scroll_target_kind;
  snprintf(h->scroll_target_pane, sizeof(h->scroll_target_pane), "%s", p->id);
  h->scroll_target_kind = kind;
  h->special.active = 1;
  h->special.kind = kind;
  snprintf(h->special.pane, sizeof(h->special.pane), "%s", p->id);
  h->special.n_panes = 1;
  memset(h->special.panes, 0, sizeof(h->special.panes));
  snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s", p->id);
  host_builtin_host_scroll_set(h, kind, p->first_line > 0 ? p->first_line : 0);
  switch (kind) {
  case HOST_SPECIAL_VIEW_TEST_BUF:
    moved = host_test_buf_scroll_by_pane(h, p, delta, source);
    break;
  case HOST_SPECIAL_VIEW_ABOUT:
    moved = host_about_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    moved = host_describe_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    moved = host_describe_command_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    moved = host_describe_bindings_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_BUFFERS:
    moved = host_buffers_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_OPTIONS:
    moved = host_options_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_MESSAGES:
    moved = host_messages_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_SEARCH:
    moved = host_search_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_MAN: {
    int before = h->man.scroll_top;

    host_man_scroll_to(h, h->man.scroll_top + delta,
                       delta >= 0 ? "axis-down" : "axis-up", delta,
                       source ? source : "axis");
    moved = h->man.scroll_top != before;
    break;
  }
  case HOST_SPECIAL_VIEW_VC: {
    int before = h->vc.scroll_top;

    host_vc_scroll_to(h, h->vc.scroll_top + delta,
                      delta >= 0 ? "axis-down" : "axis-up", delta,
                      source ? source : "axis");
    moved = h->vc.scroll_top != before;
    break;
  }
  case HOST_SPECIAL_VIEW_DOCKER:
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    moved = host_docker_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    moved = host_code_sessions_scroll_by(h, delta, source);
    break;
  case HOST_SPECIAL_VIEW_ATTENTION:
    moved = host_attention_scroll_by(h, delta, source);
    break;
  default:
    break;
  }
  host_builtin_host_scroll_set(h, kind, saved_scroll);
  h->special = saved_special;
  snprintf(h->scroll_target_pane, sizeof(h->scroll_target_pane), "%s",
           saved_target);
  h->scroll_target_kind = saved_kind;
  if (moved)
    h->redraw_needed = 1;
  return moved;
}

int host_test_buf_page_key(Host *h, const char *seq, const char *source) {
  int body;
  int dir;

  if (!host_test_buf_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  {
    const ServicePane *p = host_special_target_pane(h);

    body = p ? host_pane_content_rows(h, p) : host_local_content_rows(h);
  }
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_test_buf_scroll_by(h, dir > 0 ? body : -body,
                          source ? source : "key");
  return 1;
}

int host_test_buf_key(Host *h, const char *seq) {
  int body;

  if (!host_test_buf_active(h) || !seq)
    return 0;
  /* Test Buf is a regular read-only display/view ("div") buffer: Escape/C-g
   * are the normal keyboard-quit keys (clear transient state, never
   * close/bury), while q buries through the shared display-buffer rule
   * (service ring in service mode, host close/bury UI in core). Close and
   * explicit bury also remain available through C-x k / C-x C-b / A-x. */
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "Esc") == 0 ||
      strcmp(seq, "C-g") == 0) {
    if (h->host_prompt_active)
      host_prompt_clear(h, "cancel");
    h->pending_prefix[0] = '\0';
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    if (h->svc)
      (void)host_service_bury_action(h, "key");
    else
      host_test_buf_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_test_buf_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_test_buf_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_test_buf_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_test_buf_page_key(h, seq, "key"))
    return 1;
  {
    const ServicePane *p = host_special_target_pane(h);

    body = p ? host_pane_content_rows(h, p) : host_local_content_rows(h);
  }
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_test_buf_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_test_buf_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_test_buf_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_test_buf_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_test_buf_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_test_buf_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc)
      host_builtin_close_ui(h, HOST_SPECIAL_VIEW_TEST_BUF, "script",
                            "close");
    else
      host_test_buf_close_ui(h, "script", "close");
  }
  else if (strcmp(action, "bury") == 0) {
    if (h->svc) {
      HostCmdResult br = host_service_bury_action(h, "script");

      if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
        return -1;
    }
    else
      host_test_buf_close_ui(h, "script", "bury");
  }
  else if (strcmp(action, "status") == 0) {
    host_test_buf_log_status(h, "status", "script", 0);
  }
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0) {
    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    host_test_buf_log_status(h, "status", "script", 1);
  }
  else if (strcmp(action, "move") == 0 ||
           strcmp(action, "toggle-move") == 0) {
    if (!host_test_buf_active(h))
      return -1;
    (void)host_test_buf_move_toggle(h, "script");
  }
  else if (strcmp(action, "scroll") == 0 ||
           strcmp(action, "scroll-by") == 0) {
    char tok[32];
    char *end = NULL;
    long delta;

    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    delta = strtol(tok, &end, 10);
    if (end == tok || *end != '\0' || delta < -1000000 || delta > 1000000)
      return -1;
    host_test_buf_scroll_by(h, (int)delta, "script");
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    host_test_buf_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    host_test_buf_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    const ServicePane *p;
    int body;

    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    p = host_special_target_pane(h);
    body = p ? host_pane_content_rows(h, p) : host_local_content_rows(h);
    if (body > 1)
      body--;
    if (body < 1)
      body = 1;
    host_test_buf_scroll_by(h,
                            strcmp(action, "page-down") == 0 ? body : -body,
                            "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    host_test_buf_scroll_by(h, -0x7fffffff, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_test_buf_active(h) && !host_test_buf_open(h, "script"))
      return -1;
    host_test_buf_scroll_by(h, 0x7fffffff, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

static void host_test_buf_close_ui(Host *h, const char *source,
                                   const char *action) {
  int lines = 0;
  int scroll = 0;

  if (!host_test_buf_active(h))
    return;
  {
    HostTestBufHit g;

    if (host_test_buf_active_geom(h, &g)) {
      lines = g.lay.total_rows;
      scroll = h->svc ? g.scroll : h->testbuf.scroll;
    }
    else {
      HostTestBufLayout lay;

      host_test_buf_build_layout(h, "local", 80, &lay);
      lines = lay.total_rows;
      scroll = h->testbuf.scroll;
    }
  }
  printf("info test_buf_close action=%s pane=%s lines=%d scroll=%d "
         "move=%s resizes=%d source=%s\n",
         action ? action : "close",
         h->special.pane[0] ? h->special.pane : "-", lines, scroll,
         h->testbuf.move_right ? "right" : "left", h->testbuf.resizes_n,
         source ? source : "");
  fflush(stdout);
  h->special.active = 0;
  h->special.kind = HOST_SPECIAL_VIEW_NONE;
  host_special_clear_panes(h);
  if (!(h->svc && !h->builtin_hard_close)) {
    h->testbuf.scroll = 0;
    h->testbuf.last_lines = 0;
    h->testbuf.move_right = 0;
    h->testbuf.move_count = 0;
    h->testbuf.resizes_n = 0;
    memset(h->testbuf.resizes, 0, sizeof(h->testbuf.resizes));
    h->testbuf.hover_kind = 0;
    h->testbuf.hover_pane[0] = '\0';
    h->testbuf.drag_active = 0;
  }
  h->testbuf.suppress_close = 0;
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
}

void host_test_buf_status_text(Host *h, char *out, size_t cap, int log_safe) {
  if (!h || !out || cap == 0)
    return;
  (void)log_safe;
  snprintf(out, cap, "Test Buf");
}

void host_test_buf_draw_pane(Host *h, ShmBuffer *b,
                             const ServicePane *p, int x0, int y0,
                             int x1, int y1, int content_y0,
                             int content_rows, int has_tabs, int focused) {
  HostTestBufHit g;
  char pane[HOST_TEST_BUF_PANE_CAP];
  int ok;

  (void)has_tabs;
  if (!h || !b || !host_test_buf_active(h))
    return;
  host_test_buf_pane_key(h, p, pane, sizeof(pane));
  ok = host_test_buf_build_geom(h, p, pane, x0, y0, x1, y1, content_y0,
                                content_rows, &g);
  if (!ok)
    return;
  if (!h->svc) {
    if (g.scroll > g.lay.total_rows - g.content_rows)
      g.scroll = g.lay.total_rows > g.content_rows
                     ? g.lay.total_rows - g.content_rows : 0;
    if (g.scroll < 0)
      g.scroll = 0;
    h->testbuf.scroll = g.scroll;
  }
  host_test_buf_draw_rich(h, b, &g.lay, pane, g.x0, g.y0, g.x1, g.y1,
                          content_y0, content_rows, g.scroll, focused);
}

void host_test_buf_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  int x0, x1, y0, y1;
  int content_y0, content_rows;

  if (!h || !b || !host_test_buf_active(h))
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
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
  /* render_buffer() has already advanced content_top past the core modeline
   * row before calling core special draw callbacks. */
  content_y0 = h->content_top;
  content_rows = (y1 - content_y0) / (h->line_h > 0 ? h->line_h : 1);
  if (content_rows < 1)
    content_rows = 1;
  host_test_buf_draw_pane(h, b, NULL, x0, y0, x1, y1, content_y0,
                          content_rows, 0, 1);
}

/* Shared vertical scrollbar geometry for host-rendered builtin/special panes
 * (About/Options/Buffers/Describe/Describe Cmd/Messages/Samples/Docker/Test
 * Buf). Man/VC keep their specialized bars. Uses the pane's service scroll
 * position when a pane is provided so split panes stay independent, and keeps
 * the exact same host_sb_v_geom palette/arrow/thumb geometry as normal panes. */
int host_builtin_scrollbar_geom(Host *h, int kind, const ServicePane *p,
                                int x0, int y0, int x1, int y1,
                                int content_y0, int content_rows,
                                HostScrollbarGeom *g) {
  int s;
  int total = 0;
  int scroll = 0;
  int visible;
  int sb_y0 = content_y0;
  int sb_y1 = y1;
  int max_scroll;

  if (!h || !g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (kind == HOST_SPECIAL_VIEW_NONE || kind == HOST_SPECIAL_VIEW_MAN ||
      kind == HOST_SPECIAL_VIEW_VC)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  visible = content_rows > 0 ? content_rows : 1;
  if (kind == HOST_SPECIAL_VIEW_TEST_BUF) {
    HostTestBufHit tg;
    char pane[HOST_TEST_BUF_PANE_CAP];

    if (p && p->id && p->id[0])
      snprintf(pane, sizeof(pane), "%s", p->id);
    else
      host_test_buf_pane_key(h, p, pane, sizeof(pane));
    if (!host_test_buf_build_geom(h, p, pane, x0, y0, x1, y1, content_y0,
                                  content_rows, &tg))
      return 0;
    if (!tg.has_sb)
      return 0;
    *g = tg.sb;
    return 1;
  }
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT: {
    HostAboutModel m;

    total = host_about_build_model(h, &m);
    scroll = h->svc && p ? p->first_line : h->about.scroll;
    break;
  }
  case HOST_SPECIAL_VIEW_DESCRIBE: {
    char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
    HostDescribeTarget t;

    total = host_describe_build_lines(h, &t, lines,
                                      HOST_DESCRIBE_MAX_LINES);
    scroll = h->svc && p ? p->first_line : h->describe.scroll;
    break;
  }
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND: {
    char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];

    total = host_describe_command_build_lines(h, lines,
                                              HOST_DESCRIBE_MAX_LINES);
    scroll = h->svc && p ? p->first_line : h->dcmd.scroll;
    break;
  }
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS: {
    char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];

    total = host_describe_bindings_build_lines(h, lines,
                                               HOST_DESCRIBE_MAX_LINES);
    total = total > HOST_DB_PINNED_ROWS ? total - HOST_DB_PINNED_ROWS : 0;
    scroll = h->svc && p ? p->first_line : h->dbind.scroll;
    if (content_rows > HOST_DB_PINNED_ROWS) {
      sb_y0 = content_y0 + HOST_DB_PINNED_ROWS * h->line_h;
      visible = content_rows - HOST_DB_PINNED_ROWS;
    }
    else
      visible = 1;
    break;
  }
  case HOST_SPECIAL_VIEW_BUFFERS: {
    HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
    int all = 0;
    int truncated = 0;

    total = host_buffers_collect(h, rows, HOST_BUFFERS_MAX_ROWS, &all,
                                 &truncated);
    scroll = h->svc && p ? p->first_line : h->buflist.scroll;
    if (host_buffers_prompt_row(h) && content_rows > 1) {
      sb_y0 = content_y0 + h->line_h;
      visible = content_rows - 1;
    }
    break;
  }
  case HOST_SPECIAL_VIEW_OPTIONS:
    total = h->options.count;
    scroll = h->svc && p ? p->first_line : h->options.scroll;
    if (content_rows > 1) {
      sb_y0 = content_y0 + h->line_h;
      visible = content_rows - 1;
    }
    break;
  case HOST_SPECIAL_VIEW_MESSAGES:
    total = h->msglog.count;
    scroll = h->svc && p ? p->first_line : h->messages.scroll;
    break;
  case HOST_SPECIAL_VIEW_SEARCH: {
    int matches = h->search.have_result && h->search.result.ok
                      ? h->search.result.n_matches : 0;

    total = matches + 1;
    scroll = h->svc && p ? p->first_line : h->search.scroll_top;
    if (content_rows > 1) {
      sb_y0 = content_y0 + h->line_h;
      visible = content_rows - 1;
    }
    break;
  }
  case HOST_SPECIAL_VIEW_SAMPLES: {
    char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];

    total = host_samples_model_lines(h, lines, HOST_DESCRIBE_MAX_LINES);
    scroll = p ? p->first_line : 0;
    break;
  }
  case HOST_SPECIAL_VIEW_DOCKER:
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS: {
    int vis = visible;

    if (!host_docker_scrollbar_metrics(h,
                                       kind == HOST_SPECIAL_VIEW_DOCKER_DETAILS,
                                       content_rows, &total, &scroll, &vis))
      return 0;
    visible = vis;
    if (kind == HOST_SPECIAL_VIEW_DOCKER && content_rows > 1)
      sb_y0 = content_y0 + h->line_h;
    break;
  }
  case HOST_SPECIAL_VIEW_CODE_NEW:
    return 0;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS: {
    const ServiceViewEntry *ce = p
        ? host_code_sessions_entry_for_pane(h, p)
        : host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
    HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
    int truncated = 0;

    total = host_code_sessions_collect(h, ce, rows, HOST_CODE_SESSIONS_MAX_ROWS,
                                       &total, &truncated);
    scroll = h->svc && p ? p->first_line : h->code_sessions.scroll;
    if (content_rows > 1)
      visible = content_rows - 1;
    else
      visible = 1;
    break;
  }
  case HOST_SPECIAL_VIEW_ATTENTION: {
    const ServiceView *av = h->svc ? service_client_view(h->svc) : NULL;

    total = av ? av->n_attention : 0;
    scroll = h->svc && p ? p->first_line : h->attention.scroll;
    break;
  }
  default:
    return 0;
  }
  if (total <= 0 || visible <= 0 || total <= visible)
    return 0;
  max_scroll = total - visible;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  return host_sb_v_geom(s, x0, sb_y0, x1, sb_y1, total, visible, scroll, 0,
                        0, g);
}

int host_builtin_scrollbar_apply(Host *h, int kind, const char *pane,
                                 int value, int old, int max_scroll,
                                 const char *source, const char *action) {
  int delta;
  const char *src = source && source[0] ? source : "scrollbar";
  const char *act = action && action[0] ? action : "scroll";

  if (!h || kind == HOST_SPECIAL_VIEW_NONE)
    return 0;
  if (value < 0)
    value = 0;
  if (value > max_scroll)
    value = max_scroll;
  delta = value - old;
  if (kind == HOST_SPECIAL_VIEW_TEST_BUF) {
    const ServicePane *p = NULL;

    if (h->svc && pane && pane[0]) {
      const ServiceView *v = service_client_view(h->svc);
      int i;

      if (v) {
        for (i = 0; i < v->n_panes; i++) {
          if (v->panes[i].id && strcmp(v->panes[i].id, pane) == 0) {
            p = &v->panes[i];
            break;
          }
        }
      }
    }
    if (!p)
      p = host_special_target_pane(h);
    return host_test_buf_scroll_by_pane(h, p, delta, src);
  }
  if (h->svc && pane && pane[0]) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *tp = NULL;
    const ServicePane *ap = v ? service_active_pane(v) : NULL;
    int i;

    if (v) {
      for (i = 0; i < v->n_panes; i++) {
        if (v->panes[i].id && strcmp(v->panes[i].id, pane) == 0) {
          tp = &v->panes[i];
          break;
        }
      }
    }
    if (tp && (!ap || !ap->id || strcmp(ap->id, tp->id) != 0)) {
      char esc[128];
      char fields[256];

      if (json_escape_string(tp->id, esc, sizeof(esc)) == 0) {
        snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", esc,
                 value);
        (void)host_send_window_request(h, "view-scroll", fields);
        host_special_scroll_cache_set(h, kind, tp->id, value);
        h->redraw_needed = 1;
      }
      return 1;
    }
  }
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    return host_about_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_DESCRIBE:
    return host_describe_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    return host_describe_command_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    return host_describe_bindings_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_BUFFERS:
    return host_buffers_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_SEARCH:
    return host_search_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_MESSAGES:
    return host_messages_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_OPTIONS:
    host_options_select_index(h, value, act, src);
    return 1;
  case HOST_SPECIAL_VIEW_SAMPLES:
    if (h->svc) {
      host_builtin_scroll_sync_ui(h, value, src);
      host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_SAMPLES);
      h->redraw_needed = 1;
      return 1;
    }
    return 0;
  case HOST_SPECIAL_VIEW_DOCKER:
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    return host_docker_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    return host_code_sessions_scroll_by(h, delta, src);
  case HOST_SPECIAL_VIEW_ATTENTION:
    return host_attention_scroll_by(h, delta, src);
  default:
    return 0;
  }
}


/* ---------- general in-view C-s jump search (Buffers / Code Overview / Code) ---------- */

#define HOST_VS_MAX_OCC 2048

typedef struct {
  int row;
  int field;
  int col;
} HostVsOcc;

static const char *host_vs_scope_name(int kind) {
  switch (kind) {
  case HOST_VIEW_SEARCH_BUFFERS:
    return "buffers";
  case HOST_VIEW_SEARCH_ATTENTION:
    return "attention";
  case HOST_VIEW_SEARCH_DESCRIBE_BINDINGS:
    return "keybindings";
  case HOST_VIEW_SEARCH_OPTIONS:
    return "options";
  case HOST_VIEW_SEARCH_CODE:
    return "code";
  default:
    return "none";
  }
}

static int host_vs_current_selection(const Host *h) {
  const HostViewSearch *vs = h ? &h->view_search : NULL;

  if (!h || !vs)
    return -1;
  if (vs->kind == HOST_VIEW_SEARCH_BUFFERS ||
      (vs->kind == HOST_VIEW_SEARCH_NONE && host_buffers_active(h)))
    return h->buflist.selection;
  if (vs->kind == HOST_VIEW_SEARCH_ATTENTION ||
      (vs->kind == HOST_VIEW_SEARCH_NONE && host_attention_active(h)))
    return h->attention.selection;
  if (vs->kind == HOST_VIEW_SEARCH_DESCRIBE_BINDINGS ||
      (vs->kind == HOST_VIEW_SEARCH_NONE && host_describe_bindings_active(h)))
    return HOST_DB_PINNED_ROWS + h->dbind.scroll;
  if (vs->kind == HOST_VIEW_SEARCH_OPTIONS ||
      (vs->kind == HOST_VIEW_SEARCH_NONE && host_options_active(h)))
    return h->options.selection;
  if (vs->kind == HOST_VIEW_SEARCH_CODE ||
      (vs->kind == HOST_VIEW_SEARCH_NONE && !host_special_on_active_pane(h))) {
    const ServiceViewEntry *e = host_focused_entry(h);

    if (e && host_entry_is_code(e))
      return host_code_row_selected_index(e);
  }
  return -1;
}

static void host_vs_log(Host *h, const char *action, const char *reason,
                        const char *source) {
  HostViewSearch *vs = h ? &h->view_search : NULL;

  if (!h || !vs)
    return;
  printf("info view_search action=%s scope=%s active=%d query_len=%zu "
         "direction=%s have_match=%d failed=%d match_row=%d match_field=%d "
         "match_col=%d match_count=%d rows=%d truncated=%d selection=%d "
         "origin=%d in_flight=%d reason=%s source=%s\n",
         action ? action : "-", host_vs_scope_name(vs->kind), vs->active,
         vs->qlen, vs->backward ? "backward" : "forward", vs->have_match,
         vs->failed, vs->match_row, vs->match_field, vs->match_col,
         vs->match_count, vs->n_rows, vs->truncated,
         host_vs_current_selection(h), vs->origin_selection, vs->in_flight,
         reason ? reason : "-", source ? source : "-");
  fflush(stdout);
}

void host_view_search_log_status(Host *h, const char *source) {
  const HostViewSearch *vs = h ? &h->view_search : NULL;

  printf("info view_search_status active=%d scope=%s query_len=%zu "
         "direction=%s have_match=%d failed=%d match_row=%d match_field=%d "
         "match_col=%d match_count=%d rows=%d truncated=%d selection=%d "
         "origin=%d in_flight=%d pending=%d source=%s\n",
         h && h->view_search.active, host_vs_scope_name(vs ? vs->kind : 0),
         vs ? vs->qlen : 0,
         vs && vs->backward ? "backward" : "forward",
         vs ? vs->have_match : 0, vs ? vs->failed : 0,
         vs ? vs->match_row : 0, vs ? vs->match_field : 0,
         vs ? vs->match_col : 0, vs ? vs->match_count : 0,
         vs ? vs->n_rows : 0, vs ? vs->truncated : 0,
         host_vs_current_selection(h), vs ? vs->origin_selection : -1,
         vs ? vs->in_flight : 0,
         h && h->svc ? service_client_workspace_search_pending(h->svc) : 0,
         source ? source : "-");
  fflush(stdout);
}

int host_view_search_active(const Host *h) {
  return h && h->view_search.active;
}

int host_view_search_target_valid(const Host *h) {
  const HostViewSearch *vs = h ? &h->view_search : NULL;

  if (!h || !vs || !vs->active)
    return 0;
  switch (vs->kind) {
  case HOST_VIEW_SEARCH_BUFFERS:
    return host_buffers_active(h) && !h->buflist.filter_edit;
  case HOST_VIEW_SEARCH_ATTENTION:
    return host_attention_active(h);
  case HOST_VIEW_SEARCH_DESCRIBE_BINDINGS:
    return host_describe_bindings_active(h);
  case HOST_VIEW_SEARCH_OPTIONS:
    return host_options_active(h);
  case HOST_VIEW_SEARCH_CODE: {
    const ServiceViewEntry *e;

    if (host_special_on_active_pane(h))
      return 0;
    e = host_focused_entry(h);
    return e && host_entry_is_code(e) && e->id && e->id[0] &&
           strcmp(e->id, vs->view_id) == 0;
  }
  default:
    return 0;
  }
}

static int host_vs_can_open(const Host *h) {
  const ServiceViewEntry *e;

  if (!h || !h->svc || h->host_prompt_active || h->view_search.active)
    return 0;
  if (host_special_on_active_pane(h)) {
    if (host_buffers_active(h))
      return !h->buflist.filter_edit;
    if (host_attention_active(h))
      return 1;
    if (host_describe_bindings_active(h))
      return 1;
    if (host_options_active(h))
      return 1;
    return 0;
  }
  e = host_focused_entry(h);
  return e && host_entry_is_code(e) && e->id && e->id[0];
}

int host_view_search_key_local(const char *seq) {
  if (!seq || !seq[0])
    return 0;
  if (!seq[1]) {
    unsigned char c = (unsigned char)seq[0];

    if (c >= 32 && c < 127)
      return 1;
  }
  return strcmp(seq, "Space") == 0 || strcmp(seq, "SPC") == 0 ||
         strcmp(seq, "Enter") == 0 || strcmp(seq, "RET") == 0 ||
         strcmp(seq, "Return") == 0 || strcmp(seq, "C-m") == 0 ||
         strcmp(seq, "Backspace") == 0 || strcmp(seq, "BS") == 0 ||
         strcmp(seq, "C-g") == 0 || strcmp(seq, "Escape") == 0 ||
         strcmp(seq, "Esc") == 0 || strcmp(seq, "C-s") == 0 ||
         strcmp(seq, "C-r") == 0 || strcmp(seq, "C-w") == 0;
}

/* ---------- request tracking for async Code-view searches ---------- */

static void host_vs_track_id(Host *h, const char *id) {
  HostViewSearch *vs = &h->view_search;
  int i;

  if (!id || !id[0])
    return;
  if (vs->n_tracked >= HOST_VIEW_SEARCH_TRACKED_REQUESTS) {
    for (i = 1; i < vs->n_tracked; i++)
      memcpy(vs->tracked_ids[i - 1], vs->tracked_ids[i],
             sizeof(vs->tracked_ids[0]));
    vs->n_tracked = HOST_VIEW_SEARCH_TRACKED_REQUESTS - 1;
  }
  snprintf(vs->tracked_ids[vs->n_tracked], sizeof(vs->tracked_ids[0]), "%s",
           id);
  vs->n_tracked++;
}

static int host_vs_claim_id(Host *h, const char *id) {
  HostViewSearch *vs = &h->view_search;
  int i;

  if (!id || !id[0])
    return 0;
  for (i = 0; i < vs->n_tracked; i++) {
    if (strcmp(vs->tracked_ids[i], id) == 0) {
      int j;

      for (j = i + 1; j < vs->n_tracked; j++)
        memcpy(vs->tracked_ids[j - 1], vs->tracked_ids[j],
               sizeof(vs->tracked_ids[0]));
      vs->n_tracked--;
      vs->tracked_ids[vs->n_tracked][0] = '\0';
      return 1;
    }
  }
  return 0;
}

static void host_vs_cancel_request(Host *h, const char *source) {
  HostViewSearch *vs = &h->view_search;
  char rid[32];
  char esc[128];
  char fields[256];
  const char *code;
  int ok = 0;
  int response_ok = 0;

  if (!h || !vs->in_flight || !vs->request_id_str[0])
    return;
  snprintf(rid, sizeof(rid), "%s", vs->request_id_str);
  vs->in_flight = 0;
  vs->request_id = 0;
  vs->request_id_str[0] = '\0';
  if (json_escape_string(rid, esc, sizeof(esc)) != 0)
    return;
  snprintf(fields, sizeof(fields), "\"request_id\":\"%s\"", esc);
  if (h->svc)
    ok = host_send_window_request(h, "workspace-search-cancel", fields);
  if (ok && h->svc) {
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  else {
    code = "send_failed";
  }
  printf("info view_search_request id=%s action=cancel ok=%d response_ok=%d "
         "code=%s source=%s\n",
         rid, ok, response_ok, code ? code : "", source ? source : "-");
  fflush(stdout);
}

/* ---------- local host-rendered lists: Buffers / Code Overview ---------- */

static int host_vs_collect_buffers(Host *h, HostVsOcc *occ, int cap) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int n = 0;
  int i;

  count = host_buffers_ensure(h, rows, &count, &total, &truncated);
  (void)total;
  (void)truncated;
  for (i = 0; i < count && n < cap; i++) {
    const char *fields[3];
    int f;

    fields[0] = rows[i].mode;
    fields[1] = rows[i].name;
    fields[2] = rows[i].path;
    for (f = 0; f < 3; f++) {
      const char *s = fields[f];
      size_t len = strlen(s);
      size_t end = 0;
      size_t at = host_view_search_find_ci(h->view_search.query,
                                           h->view_search.qlen, s, len, 0,
                                           &end);

      if (at == SIZE_MAX || end <= at)
        continue;
      occ[n].row = i;
      occ[n].field = f;
      occ[n].col = (int)at;
      n++;
      break;
    }
  }
  return n;
}

static int host_vs_collect_attention(Host *h, HostVsOcc *occ, int cap) {
  const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
  const ServiceSession *sess[HOST_ATTENTION_MAX_SESSIONS];
  int n_att;
  int n_sess;
  int n = 0;
  int i;

  if (!v)
    return 0;
  n_att = v->n_attention;
  n_sess = host_attention_sessions_collect(v, sess,
                                           HOST_ATTENTION_MAX_SESSIONS);
  for (i = 0; i < n_att && n < cap; i++) {
    char line[2000];
    size_t len;
    size_t end = 0;
    size_t at;

    host_attention_item_line(&v->attention[i], line, sizeof(line));
    len = strlen(line);
    at = host_view_search_find_ci(h->view_search.query,
                                  h->view_search.qlen, line, len, 0, &end);
    if (at == SIZE_MAX || end <= at)
      continue;
    occ[n].row = i;
    occ[n].field = 0;
    occ[n].col = (int)at;
    n++;
  }
  for (i = 0; i < n_sess && n < cap; i++) {
    const char *title = host_attention_session_display_title(sess[i]);
    size_t len = strlen(title);
    size_t end = 0;
    size_t at = host_view_search_find_ci(h->view_search.query,
                                         h->view_search.qlen, title, len, 0,
                                         &end);

    if (at == SIZE_MAX || end <= at)
      continue;
    occ[n].row = n_att + i;
    occ[n].field = 0;
    occ[n].col = (int)at;
    n++;
  }
  return n;
}

static int host_vs_collect_keybindings(Host *h, HostVsOcc *occ, int cap) {
  char lines[HOST_DESCRIBE_MAX_LINES][HOST_DESCRIBE_LINE_CAP];
  int n;
  int count = 0;
  int i;

  if (!h || !host_describe_bindings_active(h))
    return 0;
  n = host_describe_bindings_build_lines_ex(h, lines, NULL,
                                            HOST_DESCRIBE_MAX_LINES);
  for (i = HOST_DB_PINNED_ROWS; i < n && count < cap; i++) {
    size_t len = strlen(lines[i]);
    size_t end = 0;
    size_t at;

    if (len == 0)
      continue;
    at = host_view_search_find_ci(h->view_search.query,
                                  h->view_search.qlen, lines[i], len, 0, &end);
    if (at == SIZE_MAX || end <= at)
      continue;
    occ[count].row = i;
    occ[count].field = 0;
    occ[count].col = (int)at;
    count++;
  }
  return count;
}

static int host_vs_collect_options(Host *h, HostVsOcc *occ, int cap) {
  int i;
  int count = 0;

  if (!h || !host_options_active(h))
    return 0;
  host_options_sync_effective_values(h);
  for (i = 0; i < h->options.count && count < cap; i++) {
    const HostOption *o = &h->options.items[i];
    char display[HOST_OPTION_DISPLAY_CAP];
    char marker[HOST_OPTION_SCOPE_CAP + 4];
    char line[HOST_OPTION_NAME_CAP + HOST_OPTION_DISPLAY_CAP + 96];
    size_t len;
    size_t end = 0;
    size_t at;

    host_option_display_text(o, display, sizeof(display));
    snprintf(marker, sizeof(marker), "%s%s",
             o->source[0] ? o->source : "default",
             o->shadowed ? "*" : "");
    snprintf(line, sizeof(line), "%-28.28s  %-40.40s  %-7.7s  %s",
             o->name, display, o->type, marker);
    len = strlen(line);
    at = host_view_search_find_ci(h->view_search.query,
                                  h->view_search.qlen, line, len, 0, &end);
    if (at == SIZE_MAX || end <= at)
      continue;
    occ[count].row = i;
    occ[count].field = 0;
    occ[count].col = (int)at;
    count++;
  }
  return count;
}

static int host_vs_collect_local(Host *h, HostVsOcc *occ, int cap) {
  if (h->view_search.kind == HOST_VIEW_SEARCH_BUFFERS)
    return host_vs_collect_buffers(h, occ, cap);
  if (h->view_search.kind == HOST_VIEW_SEARCH_ATTENTION)
    return host_vs_collect_attention(h, occ, cap);
  if (h->view_search.kind == HOST_VIEW_SEARCH_DESCRIBE_BINDINGS)
    return host_vs_collect_keybindings(h, occ, cap);
  if (h->view_search.kind == HOST_VIEW_SEARCH_OPTIONS)
    return host_vs_collect_options(h, occ, cap);
  return 0;
}

static int host_vs_occ_find(const HostVsOcc *occ, int n, int row, int field,
                            int col) {
  int i;

  for (i = 0; i < n; i++)
    if (occ[i].row == row && occ[i].field == field && occ[i].col == col)
      return i;
  return -1;
}

static int host_vs_occ_pick_new(const HostVsOcc *occ, int n, int origin,
                                int backward) {
  int i;

  if (n <= 0)
    return -1;
  if (!backward) {
    if (origin < 0)
      origin = 0;
    for (i = 0; i < n; i++)
      if (occ[i].row >= origin)
        return i;
    return -1;
  }
  for (i = n - 1; i >= 0; i--)
    if (occ[i].row <= origin)
      return i;
  return -1;
}

static void host_vs_apply_local(Host *h, const HostVsOcc *o, const char *action,
                                const char *source) {
  if (h->view_search.kind == HOST_VIEW_SEARCH_BUFFERS)
    (void)host_buffers_select_index(h, o->row, action, source);
  else if (h->view_search.kind == HOST_VIEW_SEARCH_ATTENTION)
    host_attention_select_index(h, o->row, action, source);
  else if (h->view_search.kind == HOST_VIEW_SEARCH_DESCRIBE_BINDINGS) {
    int n = 0;
    int rows = 0;
    int scroll;
    int target;
    int body_rows;
    int max_scroll;

    host_describe_bindings_clamp(h, &n, NULL, &rows);
    body_rows = rows > HOST_DB_PINNED_ROWS ? rows - HOST_DB_PINNED_ROWS : 1;
    max_scroll = host_describe_bindings_max_scroll(n, rows);
    scroll = h->dbind.scroll;
    target = o->row - HOST_DB_PINNED_ROWS;
    if (target >= 0) {
      if (target < scroll)
        scroll = target;
      else if (target >= scroll + body_rows)
        scroll = target - body_rows + 1;
    }
    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll != h->dbind.scroll)
      (void)host_describe_bindings_scroll_by(h, scroll - h->dbind.scroll,
                                            source ? source : action);
    h->redraw_needed = 1;
  }
  else if (h->view_search.kind == HOST_VIEW_SEARCH_OPTIONS)
    host_options_select_index(h, o->row, action, source);
}

static void host_vs_restore_local(Host *h, const char *action,
                                  const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (vs->kind == HOST_VIEW_SEARCH_OPTIONS) {
    host_options_select_index(h, vs->origin_selection, action, source);
    if (vs->origin_scroll >= 0) {
      h->options.scroll = vs->origin_scroll;
      if (h->svc)
        host_builtin_scroll_sync_ui(h, h->options.scroll, source);
    }
  }
  else if (vs->kind == HOST_VIEW_SEARCH_DESCRIBE_BINDINGS) {
    int n = 0;
    int scroll = 0;

    host_describe_bindings_clamp(h, &n, &scroll, NULL);
    if (vs->origin_scroll >= 0 && vs->origin_scroll != h->dbind.scroll)
      (void)host_describe_bindings_scroll_by(h,
                                             vs->origin_scroll - h->dbind.scroll,
                                             source ? source : action);
  }
  else if (vs->kind == HOST_VIEW_SEARCH_BUFFERS) {
    HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
    int count;
    int total = 0;
    int truncated = 0;

    (void)host_buffers_select_index(h, vs->origin_selection, action, source);
    count = host_buffers_ensure(h, rows, &count, &total, &truncated);
    (void)count;
    if (vs->origin_scroll >= 0)
      h->buflist.scroll = vs->origin_scroll;
    (void)host_buffers_ensure(h, rows, &count, &total, &truncated);
  }
  else if (vs->kind == HOST_VIEW_SEARCH_ATTENTION) {
    host_attention_select_index(h, vs->origin_selection, action, source);
    if (vs->origin_scroll >= 0) {
      h->attention.scroll = vs->origin_scroll;
      host_builtin_scroll_sync_ui(h, h->attention.scroll, source);
    }
  }
  h->redraw_needed = 1;
}

static int host_vs_local_update(Host *h, int advance, const char *action,
                                const char *source) {
  HostViewSearch *vs = &h->view_search;
  HostVsOcc occ[HOST_VS_MAX_OCC];
  int n;
  int idx = -1;

  if (vs->qlen == 0) {
    vs->have_match = 0;
    vs->failed = 0;
    vs->match_valid = 0;
    vs->match_row = 0;
    vs->match_field = 0;
    vs->match_col = 0;
    vs->match_count = 0;
    vs->n_rows = 0;
    if (vs->origin_valid)
      host_vs_restore_local(h, "search-reset", source);
    host_vs_log(h, action ? action : "update", "empty", source);
    return 1;
  }
  n = host_vs_collect_local(h, occ, HOST_VS_MAX_OCC);
  if (n <= 0) {
    vs->have_match = 0;
    vs->failed = 1;
    vs->match_valid = 0;
    vs->match_row = 0;
    vs->match_field = 0;
    vs->match_col = 0;
    vs->match_count = 0;
    vs->n_rows = 0;
    if (vs->origin_valid)
      host_vs_restore_local(h, "search-nomatch", source);
    host_vs_log(h, action ? action : "update", "no_match", source);
    return 1;
  }
  if (advance == 0) {
    int origin = vs->origin_selection;

    if (vs->recall_skip)
      origin += vs->backward ? -1 : 1;
    idx = host_vs_occ_pick_new(occ, n, origin, vs->backward);
    if (idx < 0) {
      vs->have_match = 0;
      vs->failed = 1;
      vs->match_valid = 0;
      vs->match_count = n;
      vs->n_rows = 0;
      if (vs->origin_valid)
        host_vs_restore_local(h, "search-nomatch", source);
      host_vs_log(h, action ? action : "update", "no_match", source);
      return 1;
    }
  }
  else {
    int cur = vs->match_valid
                  ? host_vs_occ_find(occ, n, vs->match_row, vs->match_field,
                                     vs->match_col)
                  : -1;

    if (cur < 0) {
      idx = host_vs_occ_pick_new(occ, n, vs->origin_selection, advance < 0);
      if (idx < 0) {
        vs->have_match = 0;
        vs->failed = 1;
        vs->match_valid = 0;
        vs->match_count = n;
        vs->n_rows = 0;
        if (vs->origin_valid)
          host_vs_restore_local(h, "search-nomatch", source);
        host_vs_log(h, action ? action : "update", "no_match", source);
        return 1;
      }
    }
    else {
      idx = cur + advance;
      if (idx < 0 || idx >= n) {
        /* Editable search does not wrap: stop at this end of the view and
         * keep the last match selected (failed/red bar), so the opposite
         * repeat direction can recover from here. */
        vs->have_match = 0;
        vs->failed = 1;
        vs->match_valid = 1;
        vs->match_count = n;
        vs->n_rows = 0;
        host_vs_log(h, action ? action : "update", "end_of_view", source);
        h->redraw_needed = 1;
        return 1;
      }
    }
  }
  vs->match_row = occ[idx].row;
  vs->match_field = occ[idx].field;
  vs->match_col = occ[idx].col;
  vs->have_match = 1;
  vs->failed = 0;
  vs->match_valid = 1;
  vs->match_count = n;
  vs->n_rows = 0;
  host_vs_apply_local(h, &occ[idx], action ? action : "search", source);
  host_vs_log(h, action ? action : "update", "match", source);
  return 1;
}

/* ---------- Go-backed Code transcript search (async workspace-search lines) ---------- */

static void host_vs_code_select(Host *h, int row, const char *action,
                                const char *source) {
  char esc[256];
  char fields[512];
  const char *view = h->view_search.view_id;

  if (!h->svc || !view || !view[0] || row < 0)
    return;
  if (json_escape_string(view, esc, sizeof(esc)) != 0)
    return;
  snprintf(fields, sizeof(fields),
           "\"view\":\"%s\",\"action\":\"select\",\"index\":%d", esc, row);
  (void)host_send_window_request(h, "code-row", fields);
  host_vs_log(h, action ? action : "search", "select", source);
}

static void host_vs_code_restore_origin(Host *h, const char *action,
                                        const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (!vs->origin_valid)
    return;
  if (!host_view_search_target_valid(h))
    return;
  host_vs_code_select(h, vs->origin_selection, action, source);
}

static int host_vs_code_send(Host *h, const char *action, const char *source) {
  HostViewSearch *vs = &h->view_search;
  char err[160];
  char rid[32];
  int id = 0;

  if (!h->svc || vs->qlen == 0)
    return 0;
  if (vs->in_flight)
    host_vs_cancel_request(h, source);
  err[0] = '\0';
  if (service_client_workspace_search(h->svc, &id, vs->query, ".", 0, 0,
                                      HOST_VIEW_SEARCH_MAX_ROWS, 5000, "lines",
                                      vs->view_id, 0, err, sizeof(err)) != 0) {
    vs->in_flight = 0;
    vs->have_match = 0;
    vs->failed = 1;
    vs->match_count = 0;
    vs->n_rows = 0;
    printf("info view_search_request op=workspace-search ok=0 scope=code "
           "query_len=%zu reason=send_failed source=%s\n",
           vs->qlen, source ? source : "-");
    fflush(stdout);
    host_vs_log(h, action ? action : "update", "send_failed", source);
    h->redraw_needed = 1;
    return 0;
  }
  snprintf(rid, sizeof(rid), "w%d", id);
  vs->in_flight = 1;
  vs->request_id = id;
  snprintf(vs->request_id_str, sizeof(vs->request_id_str), "%s", rid);
  host_vs_track_id(h, rid);
  printf("info view_search_request id=%s op=workspace-search ok=1 scope=code "
         "mode=literal case_sensitive=0 limit=%d timeout_ms=5000 "
         "query_len=%zu from=%d direction=%s source=%s\n",
         rid, HOST_VIEW_SEARCH_MAX_ROWS, vs->qlen, vs->pending_from_row,
         vs->pending_forward ? "forward" : "backward",
         source ? source : "-");
  fflush(stdout);
  host_vs_log(h, action ? action : "update", "searching", source);
  h->redraw_needed = 1;
  return 1;
}

static int host_vs_code_apply_result(Host *h, ServiceSearchResult *res) {
  HostViewSearch *vs = &h->view_search;
  int n = 0;
  int i;
  int idx = -1;
  int from;
  int forward;

  vs->in_flight = 0;
  vs->request_id = 0;
  vs->request_id_str[0] = '\0';
  if (!res || !res->valid || !res->ok) {
    vs->have_match = 0;
    vs->failed = 1;
    vs->match_valid = 0;
    vs->match_count = 0;
    vs->n_rows = 0;
    if (vs->origin_valid)
      host_vs_code_restore_origin(h, "search-nomatch", "poll");
    host_vs_log(h, "update", "error", "poll");
    h->redraw_needed = 1;
    return 1;
  }
  n = res->n_matches;
  if (n > HOST_VIEW_SEARCH_MAX_ROWS)
    n = HOST_VIEW_SEARCH_MAX_ROWS;
  for (i = 0; i < n; i++) {
    vs->rows[i] = res->matches[i].row;
    vs->cols[i] = res->matches[i].col > 0 ? res->matches[i].col - 1 : 0;
  }
  vs->n_rows = n;
  vs->truncated = (res->truncated || res->n_matches > HOST_VIEW_SEARCH_MAX_ROWS)
                      ? 1 : 0;
  if (n <= 0) {
    vs->have_match = 0;
    vs->failed = 1;
    vs->match_valid = 0;
    vs->match_row = 0;
    vs->match_field = 0;
    vs->match_col = 0;
    vs->match_count = 0;
    if (vs->origin_valid)
      host_vs_code_restore_origin(h, "search-nomatch", "poll");
    host_vs_log(h, "update", "no_match", "poll");
    h->redraw_needed = 1;
    return 1;
  }
  from = vs->pending_from_row;
  if (from < 0)
    from = 0;
  forward = vs->pending_forward;
  if (forward) {
    for (i = 0; i < n; i++)
      if (vs->rows[i] >= from) {
        idx = i;
        break;
      }
  }
  else {
    for (i = n - 1; i >= 0; i--)
      if (vs->rows[i] <= from) {
        idx = i;
        break;
      }
  }
  if (idx < 0) {
    /* No match at or after/before the origin row in the requested direction:
     * like editable search, do not wrap; keep origin and show failed. */
    vs->have_match = 0;
    vs->failed = 1;
    vs->match_valid = 0;
    vs->match_count = n;
    if (vs->origin_valid)
      host_vs_code_restore_origin(h, "search-nomatch", "poll");
    host_vs_log(h, "update", "no_match", "poll");
    h->redraw_needed = 1;
    return 1;
  }
  vs->match_row = vs->rows[idx];
  vs->match_field = 0;
  vs->match_col = vs->cols[idx];
  vs->have_match = 1;
  vs->failed = 0;
  vs->match_valid = 1;
  vs->match_count = n;
  printf("info view_search_result id=%s ok=1 scope=code matches=%d "
         "shown=%d truncated=%d status=%s source=poll\n",
         res->request_id ? res->request_id : "-", res->match_count, n,
         vs->truncated, res->status && res->status[0] ? res->status : "-");
  fflush(stdout);
  host_vs_code_select(h, vs->match_row, "search", "poll");
  return 1;
}

static void host_vs_code_move(Host *h, int direction, const char *source) {
  HostViewSearch *vs = &h->view_search;
  int i;
  int idx = -1;
  int next;

  if (vs->qlen == 0) {
    host_vs_log(h, direction > 0 ? "next" : "prev", "empty", source);
    return;
  }
  if (vs->n_rows > 0 && vs->match_valid) {
    for (i = 0; i < vs->n_rows; i++)
      if (vs->rows[i] == vs->match_row) {
        idx = i;
        break;
      }
    if (idx < 0)
      idx = 0;
    next = idx + (direction > 0 ? 1 : -1);
    if (next < 0 || next >= vs->n_rows) {
      /* No wrap: stop at the end of the transcript and keep the last match
       * selected (failed/red bar) so the opposite repeat can recover. */
      vs->have_match = 0;
      vs->failed = 1;
      vs->match_valid = 1;
      host_vs_log(h, direction > 0 ? "next" : "prev", "end_of_view", source);
      h->redraw_needed = 1;
      return;
    }
    vs->match_row = vs->rows[next];
    vs->match_field = 0;
    vs->match_col = vs->cols[next];
    vs->have_match = 1;
    vs->failed = 0;
    vs->match_valid = 1;
    host_vs_code_select(h, vs->match_row, direction > 0 ? "next" : "prev",
                        source);
    return;
  }
  if (vs->n_rows > 0 && !vs->match_valid) {
    int from = vs->origin_valid ? vs->origin_selection : 0;

    if (from < 0)
      from = 0;
    if (direction > 0) {
      for (i = 0; i < vs->n_rows; i++)
        if (vs->rows[i] >= from) {
          idx = i;
          break;
        }
    }
    else {
      for (i = vs->n_rows - 1; i >= 0; i--)
        if (vs->rows[i] <= from) {
          idx = i;
          break;
        }
    }
    if (idx < 0) {
      vs->have_match = 0;
      vs->failed = 1;
      vs->match_valid = 0;
      host_vs_log(h, direction > 0 ? "next" : "prev", "no_match", source);
      h->redraw_needed = 1;
      return;
    }
    vs->match_row = vs->rows[idx];
    vs->match_field = 0;
    vs->match_col = vs->cols[idx];
    vs->have_match = 1;
    vs->failed = 0;
    vs->match_valid = 1;
    host_vs_code_select(h, vs->match_row, direction > 0 ? "next" : "prev",
                        source);
    return;
  }
  vs->pending_from_row = vs->origin_valid ? vs->origin_selection : 0;
  vs->pending_forward = direction > 0;
  if (vs->in_flight) {
    host_vs_log(h, direction > 0 ? "next" : "prev", "pending", source);
    return;
  }
  (void)host_vs_code_send(h, direction > 0 ? "next" : "prev", source);
}

/* ---------- common session lifecycle ---------- */

int host_view_search_begin(Host *h, const char *source, int backward) {
  HostViewSearch *vs;
  const ServiceViewEntry *e;

  if (!host_vs_can_open(h))
    return 0;
  vs = &h->view_search;
  memset(vs, 0, sizeof(*vs));
  vs->active = 1;
  vs->backward = backward ? 1 : 0;
  if (host_special_on_active_pane(h) && host_buffers_active(h)) {
    vs->kind = HOST_VIEW_SEARCH_BUFFERS;
    vs->origin_selection = h->buflist.selection;
    vs->origin_scroll = h->buflist.scroll;
    vs->origin_valid = 1;
  }
  else if (host_special_on_active_pane(h) && host_attention_active(h)) {
    vs->kind = HOST_VIEW_SEARCH_ATTENTION;
    vs->origin_selection = h->attention.selection;
    vs->origin_scroll = h->attention.scroll;
    vs->origin_valid = 1;
  }
  else if (host_special_on_active_pane(h) &&
           host_describe_bindings_active(h)) {
    int n = 0;
    int scroll = 0;
    int rows = 0;
    int body_rows;
    int top;
    int bottom;

    host_describe_bindings_clamp(h, &n, &scroll, &rows);
    /* Key Bindings is a scroll-only view with no cursor: C-s searches from
     * the first visible body row downward, and C-r searches from the last
     * visible body row upward. Pinned rows are excluded; cancel restores the
     * original scroll position. */
    body_rows = rows > HOST_DB_PINNED_ROWS ? rows - HOST_DB_PINNED_ROWS : 1;
    top = HOST_DB_PINNED_ROWS + h->dbind.scroll;
    bottom = top + body_rows - 1;
    if (n > 0 && top >= n)
      top = n - 1;
    if (n > 0 && bottom >= n)
      bottom = n - 1;
    if (top < HOST_DB_PINNED_ROWS)
      top = HOST_DB_PINNED_ROWS;
    if (bottom < HOST_DB_PINNED_ROWS)
      bottom = HOST_DB_PINNED_ROWS;
    if (bottom < top)
      bottom = top;
    vs->kind = HOST_VIEW_SEARCH_DESCRIBE_BINDINGS;
    vs->origin_selection = backward ? bottom : top;
    vs->origin_scroll = h->dbind.scroll;
    vs->origin_valid = 1;
  }
  else if (host_special_on_active_pane(h) && host_options_active(h)) {
    host_options_sync_effective_values(h);
    vs->kind = HOST_VIEW_SEARCH_OPTIONS;
    vs->origin_selection = h->options.selection;
    vs->origin_scroll = h->options.scroll;
    vs->origin_valid = 1;
  }
  else {
    e = host_focused_entry(h);
    vs->kind = HOST_VIEW_SEARCH_CODE;
    snprintf(vs->view_id, sizeof(vs->view_id), "%s", e && e->id ? e->id : "");
    vs->origin_selection = e ? host_code_row_selected_index(e) : -1;
    vs->origin_valid = vs->origin_selection >= 0;
    if (vs->origin_selection < 0)
      vs->origin_selection = 0;
    vs->origin_scroll = -1;
  }
  host_vs_log(h, "open", "begin", source);
  h->redraw_needed = 1;
  return 1;
}

static void host_vs_clear(Host *h) {
  HostViewSearch *vs = &h->view_search;

  vs->active = 0;
  vs->kind = HOST_VIEW_SEARCH_NONE;
  vs->qlen = 0;
  vs->query[0] = '\0';
  vs->have_match = 0;
  vs->failed = 0;
  vs->match_valid = 0;
  vs->match_row = 0;
  vs->match_field = 0;
  vs->match_col = 0;
  vs->match_count = 0;
  vs->n_rows = 0;
  vs->in_flight = 0;
  vs->request_id = 0;
  vs->request_id_str[0] = '\0';
}

void host_view_search_reset(Host *h, const char *source) {
  if (!h)
    return;
  if (h->view_search.in_flight)
    host_vs_cancel_request(h, source);
  if (h->view_search.active) {
    host_vs_log(h, "reset", "invalid_target", source);
    host_vs_clear(h);
    h->redraw_needed = 1;
  }
}

static void host_vs_accept(Host *h, const char *action, const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (!vs->active)
    return;
  if (vs->in_flight)
    host_vs_cancel_request(h, source);
  if (vs->qlen > 0)
    snprintf(h->view_search_last_query, sizeof(h->view_search_last_query),
             "%s", vs->query);
  host_vs_log(h, action ? action : "accept", "keep", source);
  host_vs_clear(h);
  h->redraw_needed = 1;
}

static void host_vs_cancel(Host *h, const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (!vs->active)
    return;
  if (vs->in_flight)
    host_vs_cancel_request(h, source);
  if (vs->kind == HOST_VIEW_SEARCH_CODE) {
    if (vs->origin_valid)
      host_vs_code_restore_origin(h, "search-cancel", source);
  }
  else if (vs->origin_valid) {
    host_vs_restore_local(h, "search-cancel", source);
  }
  host_vs_log(h, "cancel", "restore", source);
  host_vs_clear(h);
  h->redraw_needed = 1;
}

void host_view_search_exit_keep(Host *h, const char *source) {
  if (!h || !h->view_search.active)
    return;
  host_vs_accept(h, "exit_keep", source);
}

static void host_vs_query_changed(Host *h, const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (vs->qlen == 0) {
    if (vs->kind == HOST_VIEW_SEARCH_CODE) {
      if (vs->in_flight)
        host_vs_cancel_request(h, source);
      vs->n_rows = 0;
      vs->have_match = 0;
      vs->failed = 0;
      vs->match_valid = 0;
      vs->match_row = 0;
      vs->match_field = 0;
      vs->match_col = 0;
      vs->match_count = 0;
      if (vs->origin_valid)
        host_vs_code_restore_origin(h, "search-reset", source);
      host_vs_log(h, "update", "empty", source);
      h->redraw_needed = 1;
    }
    else
      (void)host_vs_local_update(h, 0, "update", source);
    return;
  }
  if (vs->kind == HOST_VIEW_SEARCH_CODE) {
    vs->pending_from_row = vs->origin_valid ? vs->origin_selection : 0;
    if (vs->recall_skip)
      vs->pending_from_row += vs->backward ? -1 : 1;
    vs->pending_forward = !vs->backward;
    (void)host_vs_code_send(h, "update", source);
  }
  else
    (void)host_vs_local_update(h, 0, "update", source);
  h->redraw_needed = 1;
}

static void host_vs_backspace(Host *h, const char *source) {
  HostViewSearch *vs = &h->view_search;

  if (vs->qlen == 0)
    return;
  vs->qlen--;
  while (vs->qlen > 0 &&
         ((unsigned char)vs->query[vs->qlen] & 0xC0) == 0x80)
    vs->qlen--;
  vs->query[vs->qlen] = '\0';
  host_vs_query_changed(h, source);
}

static void host_vs_delete_word(Host *h, const char *source) {
  HostViewSearch *vs = &h->view_search;

  while (vs->qlen > 0 && vs->query[vs->qlen - 1] == ' ')
    vs->qlen--;
  while (vs->qlen > 0 && vs->query[vs->qlen - 1] != ' ') {
    vs->qlen--;
    while (vs->qlen > 0 &&
           ((unsigned char)vs->query[vs->qlen] & 0xC0) == 0x80)
      vs->qlen--;
  }
  vs->query[vs->qlen] = '\0';
  host_vs_query_changed(h, source);
}

int host_view_search_text(Host *h, const char *text) {
  HostViewSearch *vs = h ? &h->view_search : NULL;
  size_t i;
  size_t len;

  if (!h || !vs || !vs->active || !text)
    return 0;
  if (!host_view_search_target_valid(h)) {
    host_view_search_reset(h, "text");
    return 1;
  }
  len = strlen(text);
  for (i = 0; i < len && vs->qlen < HOST_VIEW_SEARCH_QUERY_CAP; i++) {
    unsigned char c = (unsigned char)text[i];

    if (c < 0x20 || c == 0x7f)
      continue;
    vs->query[vs->qlen++] = text[i];
  }
  vs->query[vs->qlen] = '\0';
  host_vs_query_changed(h, "text");
  return 1;
}

static int host_vs_recall_last(Host *h, int backward, const char *source) {
  HostViewSearch *vs = &h->view_search;
  const char *last = h->view_search_last_query;

  if (!last || !last[0])
    return 0;
  snprintf(vs->query, sizeof(vs->query), "%s", last);
  vs->qlen = strlen(vs->query);
  vs->backward = backward ? 1 : 0;
  vs->recall_skip = 1;
  host_vs_query_changed(h, source ? source : "key");
  vs->recall_skip = 0;
  host_vs_log(h, "recall", backward ? "backward" : "forward",
              source ? source : "key");
  h->redraw_needed = 1;
  return 1;
}

int host_view_search_key(Host *h, const char *seq) {
  HostViewSearch *vs = h ? &h->view_search : NULL;

  if (!h || !vs || !vs->active || !seq || !seq[0])
    return 0;
  if (!host_view_search_target_valid(h)) {
    host_view_search_reset(h, "key");
    return 0;
  }
  if (strcmp(seq, "C-g") == 0 || strcmp(seq, "Escape") == 0 ||
      strcmp(seq, "Esc") == 0) {
    host_vs_cancel(h, "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
      strcmp(seq, "RET") == 0 || strcmp(seq, "C-m") == 0) {
    host_vs_accept(h, "accept", "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0 || strcmp(seq, "BS") == 0) {
    host_vs_backspace(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-w") == 0) {
    host_vs_delete_word(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-s") == 0) {
    vs->backward = 0;
    if (vs->qlen == 0) {
      if (host_vs_recall_last(h, 0, "key"))
        return 1;
      host_vs_log(h, "direction", "forward", "key");
      return 1;
    }
    if (vs->kind == HOST_VIEW_SEARCH_CODE)
      host_vs_code_move(h, 1, "key");
    else
      (void)host_vs_local_update(h, 1, "next", "key");
    return 1;
  }
  if (strcmp(seq, "C-r") == 0) {
    vs->backward = 1;
    if (vs->qlen == 0) {
      if (host_vs_recall_last(h, 1, "key"))
        return 1;
      host_vs_log(h, "direction", "backward", "key");
      return 1;
    }
    if (vs->kind == HOST_VIEW_SEARCH_CODE)
      host_vs_code_move(h, -1, "key");
    else
      (void)host_vs_local_update(h, -1, "prev", "key");
    return 1;
  }
  if (strcmp(seq, "Space") == 0 || strcmp(seq, "SPC") == 0 ||
      strcmp(seq, " ") == 0)
    return host_view_search_text(h, " ");
  if (!seq[1]) {
    unsigned char c = (unsigned char)seq[0];

    if (c >= 32 && c < 127) {
      char buf[2];

      buf[0] = seq[0];
      buf[1] = '\0';
      return host_view_search_text(h, buf);
    }
  }
  return 0;
}

int host_options_pane_edge(Host *h, int bottom, const char *source) {
  int body;
  int top;
  int target;
  int i;

  if (!host_options_active(h))
    return 0;
  if (h->options.count <= 0)
    return 1;
  body = host_options_page_rows(h);
  if (body < 1)
    body = 1;
  top = h->options.scroll;
  if (top < 0)
    top = 0;
  if (top >= h->options.count)
    top = h->options.count - 1;
  target = top;
  if (bottom) {
    for (i = top + 1; i < h->options.count; i++) {
      if (host_options_span_lines(h, top, i) <= body)
        target = i;
      else
        break;
    }
  }
  host_options_select_index(h, target,
                            bottom ? "bottom-of-pane" : "top-of-pane",
                            source && source[0] ? source : "key");
  return 1;
}

int host_buffers_pane_edge(Host *h, int bottom, const char *source) {
  HostBuffersRow rows[HOST_BUFFERS_MAX_ROWS];
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int top;
  int target;

  if (!host_buffers_active(h))
    return 0;
  count = host_buffers_ensure(h, rows, &count, &total, &truncated);
  if (count <= 0) {
    host_buffers_select_index(h, 0,
                              bottom ? "bottom-of-pane" : "top-of-pane",
                              source && source[0] ? source : "key");
    return 1;
  }
  body = host_buffers_body_rows(h);
  top = h->buflist.scroll;
  if (top < 0)
    top = 0;
  if (top >= count)
    top = count - 1;
  target = top;
  if (bottom) {
    target = top + body - 1;
    if (target >= count)
      target = count - 1;
  }
  host_buffers_select_index(h, target,
                            bottom ? "bottom-of-pane" : "top-of-pane",
                            source && source[0] ? source : "key");
  return 1;
}

int host_search_pane_edge(Host *h, int bottom, const char *source) {
  int count;
  int body;
  int top;
  int target;

  if (!host_search_active(h))
    return 0;
  count = h->search.have_result && h->search.result.ok
              ? h->search.result.n_matches : 0;
  if (count <= 0)
    return 1;
  body = host_search_body_rows(h);
  top = h->search.scroll_top;
  if (top < 0)
    top = 0;
  if (top >= count)
    top = count - 1;
  target = top;
  if (bottom) {
    target = top + body - 1;
    if (target >= count)
      target = count - 1;
  }
  host_search_select_index(h, target,
                          bottom ? "bottom-of-pane" : "top-of-pane");
  (void)source;
  return 1;
}

int host_attention_pane_edge(Host *h, int bottom, const char *source) {
  const ServiceView *v;
  int body = 1;
  int count;
  int n_att;
  int n_sess;
  int display_rows;
  int top;
  int hi;
  int target = -1;
  int i;

  if (!host_attention_active(h))
    return 0;
  count = host_attention_clamp(h, &body);
  if (count <= 0)
    return 1;
  v = h->svc ? service_client_view(h->svc) : NULL;
  n_att = v ? v->n_attention : 0;
  n_sess = count - n_att;
  display_rows = host_attention_display_rows(n_att, n_sess);
  top = h->attention.scroll;
  if (top < 0)
    top = 0;
  if (top >= display_rows)
    top = display_rows - 1;
  hi = top + body - 1;
  if (hi >= display_rows)
    hi = display_rows - 1;
  if (bottom) {
    for (i = hi; i >= top; i--) {
      target = host_attention_display_row_selection(n_att, n_sess, i);
      if (target >= 0)
        break;
    }
  }
  else {
    for (i = top; i <= hi; i++) {
      target = host_attention_display_row_selection(n_att, n_sess, i);
      if (target >= 0)
        break;
    }
  }
  if (target >= 0)
    host_attention_select_index(h, target,
                                bottom ? "bottom-of-pane" : "top-of-pane",
                                source && source[0] ? source : "key");
  return 1;
}

int host_code_sessions_pane_edge(Host *h, int bottom, const char *source) {
  HostCodeSessionRow rows[HOST_CODE_SESSIONS_MAX_ROWS];
  const ServiceViewEntry *ce;
  int count;
  int total = 0;
  int truncated = 0;
  int body;
  int top;
  int target;

  if (!host_code_sessions_active(h))
    return 0;
  ce = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_CODE_SESSIONS);
  count = host_code_sessions_ensure(h, ce, rows, &count, &total, &truncated);
  if (count <= 0)
    return 1;
  body = host_code_sessions_body_rows(h);
  top = h->code_sessions.scroll;
  if (top < 0)
    top = 0;
  if (top >= count)
    top = count - 1;
  target = top;
  if (bottom) {
    target = top + body - 1;
    if (target >= count)
      target = count - 1;
  }
  host_code_sessions_select_index(h, target,
                                  bottom ? "bottom-of-pane" : "top-of-pane",
                                  source && source[0] ? source : "key");
  return 1;
}

int host_view_search_poll_result(Host *h, ServiceSearchResult *res) {
  const char *rid = res && res->request_id ? res->request_id : "";

  if (!h || !res)
    return 0;
  if (!host_vs_claim_id(h, rid))
    return 0;
  if (!h->view_search.active || h->view_search.kind != HOST_VIEW_SEARCH_CODE ||
      !h->view_search.in_flight || !h->view_search.request_id_str[0] ||
      strcmp(rid, h->view_search.request_id_str) != 0) {
    printf("info view_search_result id=%s action=discard reason=stale "
           "source=poll\n",
           rid[0] ? rid : "-");
    fflush(stdout);
    return 1;
  }
  return host_vs_code_apply_result(h, res);
}
