/* Todo 039: native bounded async VC/Git read view (diff/status/log/info).
 * Host-owned pane-local special buffer rendered from structured Go service
 * results. Never owns git or filesystem truth, never mutates Git state, never
 * logs paths/branch/line text/commit subjects. */
#include "host_internal.h"

#define HOST_VC_EQUAL_NONE 0
#define HOST_VC_EQUAL_WORKTREE 1
#define HOST_VC_EQUAL_HEADNUM 2
#define HOST_VC_EQUAL_LOG 3
#define HOST_VC_EQUAL_BRANCH 4

static void host_vc_reload_target_buffer(Host *h, const char *path);
static int host_vc_shell_request(Host *h, const char *command,
                                 const char *action, const char *source);
static void host_vc_commit_preflight_result(Host *h,
                                            const ServiceVcResult *res,
                                            const char *source);
static int host_vc_commit_run_shell(Host *h, const char *message,
                                    int add_untracked, const char *source);
static int host_vc_start_gh_impl(Host *h, const char *action,
                                 const char *path, const char *owner_repo,
                                 int number, const char *branch,
                                 const char *tag, const char *thread_id,
                                 int all, const char *source);
static int host_vc_request_hub_ex(Host *h, const char *source);

static int host_vc_is_patch_result(const ServiceVcResult *r) {
  return r && (strcmp(r->action, "diff") == 0 ||
               strcmp(r->action, "show") == 0);
}

static int host_vc_is_lines_result(const ServiceVcResult *r) {
  return r && r->ok &&
         (strcmp(r->action, "annotate") == 0 ||
          strcmp(r->action, "branch") == 0 ||
          strcmp(r->action, "stash") == 0 ||
          strcmp(r->action, "hub") == 0 ||
          strcmp(r->action, "prs") == 0 ||
          strcmp(r->action, "text") == 0);
}

static int host_vc_is_gh_action(const char *action) {
  static const char *const acts[] = {
    "hub", "prs", "hub-json", "prs-json", "hub-thread-json",
    "hub-pr-json", "pr-show", "pr-diff", "release-show", "issue-show",
    "discussion-show", "hub-mark-read", "hub-mark-done", "pr-branch",
    "review-info", "review-prepare"
  };
  size_t i;

  if (!action || !action[0])
    return 0;
  for (i = 0; i < sizeof(acts) / sizeof(acts[0]); i++)
    if (strcmp(action, acts[i]) == 0)
      return 1;
  return 0;
}

static int host_vc_scope_is_tree(const ServiceVcResult *r) {
  return r && r->scope[0] &&
         (strcmp(r->scope, "worktree") == 0 ||
          strcmp(r->scope, "branch") == 0 ||
          strcmp(r->scope, "commit") == 0);
}

static int host_vc_is_log_result(const Host *h) {
  return h && h->vc.have_result && h->vc.result.ok &&
         strcmp(h->vc.result.action, "log") == 0;
}

static int host_vc_log_is_one_line(const Host *h,
                                   const ServiceVcResult *r) {
  const char *format = NULL;

  if (r && r->format[0])
    format = r->format;
  else if (h && h->vc.format[0])
    format = h->vc.format;
  return format && strcmp(format, "one-line") == 0;
}

static int host_vc_log_body_lines(const Host *h) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;

  if (!r || !r->ok || strcmp(r->action, "log") != 0)
    return 0;
  if (r->n_log_lines > 0)
    return r->n_log_lines;
  return r->n_commits;
}

static int host_vc_log_line_for_commit(const Host *h, int commit) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;

  if (!r || !r->ok || strcmp(r->action, "log") != 0 || commit < 0)
    return commit < 0 ? 0 : commit;
  if (r->n_log_lines <= 0)
    return commit;
  for (i = 0; i < r->n_log_lines; i++) {
    if (r->log_lines[i].commit == commit &&
        (strcmp(r->log_lines[i].kind, "commit-hash") == 0 ||
         strcmp(r->log_lines[i].kind, "oneline") == 0))
      return i;
  }
  for (i = 0; i < r->n_log_lines; i++) {
    if (r->log_lines[i].commit == commit)
      return i;
  }
  return commit;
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
  if (strcmp(code, "apply_failed") == 0)
    return "hunk does not apply";
  if (strcmp(code, "stale_hunk") == 0)
    return "hunk is stale";
  if (strcmp(code, "unsaved_buffer") == 0)
    return "please save first";
  if (strcmp(code, "github_token") == 0)
    return "GitHub token not set";
  if (strcmp(code, "github_auth") == 0)
    return "GitHub authentication failed";
  if (strcmp(code, "github_not_found") == 0)
    return "GitHub resource not found";
  if (strcmp(code, "github_http") == 0)
    return "GitHub request failed";
  if (strcmp(code, "github_too_large") == 0)
    return "GitHub response too large";
  if (strcmp(code, "github_failed") == 0)
    return "GitHub request failed";
  if (strcmp(code, "vc_need_dir") == 0)
    return "Need a dir in core.vc.github.pr.dirs";
  if (strcmp(code, "vc_dirty") == 0)
    return "Changes present; commit or stash first";
  if (strcmp(code, "vc_fetch_failed") == 0)
    return "git fetch failed";
  if (strcmp(code, "vc_checkout_failed") == 0)
    return "git checkout failed";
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
  if (host_vc_is_patch_result(r))
    n = r->n_lines;
  else if (host_vc_is_lines_result(r))
    n = r->n_lines;
  else if (strcmp(r->action, "status") == 0)
    n = r->n_files > 0 ? r->n_files : 1;
  else if (strcmp(r->action, "log") == 0) {
    int lines = host_vc_log_body_lines(h);

    n = lines > 0 ? lines : 1;
  }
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
  if (strcmp(r->action, "show") == 0) {
    size_t used;
    const char *id = (r->commit_short && r->commit_short[0])
                         ? r->commit_short
                         : (r->commit && r->commit[0] ? r->commit : "");

    if (id[0])
      snprintf(out, cap, "VC: show %.40s", id);
    else
      snprintf(out, cap, "VC: show");
    used = strlen(out);
    if (r->file_count > 0 && used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d files",
                               r->file_count);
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
  if (strcmp(r->action, "diff") == 0) {
    size_t used;

    if (host_vc_scope_is_tree(r)) {
      if (strcmp(r->scope, "worktree") == 0)
        snprintf(out, cap, "VC: equal");
      else if (strcmp(r->scope, "branch") == 0)
        snprintf(out, cap, "VC: equal branch");
      else
        snprintf(out, cap, "VC: equal");
      used = strlen(out);
      if (used + 24 < cap)
        used += (size_t)snprintf(out + used, cap - used, "  %d files",
                                 r->file_count);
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
    const char *title = host_vc_log_is_one_line(h, r) ? "VC: log one-line"
                                                      : "VC: log";

    if (include_target && r->branch && r->branch[0])
      snprintf(out, cap, "%s %s", title, r->branch);
    else
      snprintf(out, cap, "%s", title);
    used = strlen(out);
    if (r->no_head && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (no HEAD)");
    if (r->search && used + 11 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  (search)");
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d commits",
                               r->commit_count);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "text") == 0) {
    size_t used;

    if (r->path && r->path[0])
      snprintf(out, cap, "VC: %.160s", r->path);
    else
      snprintf(out, cap, "VC: text");
    used = strlen(out);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "hub") == 0) {
    size_t used;

    snprintf(out, cap, "VC: hub");
    used = strlen(out);
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d items",
                               r->row_count > 0 ? r->row_count : 0);
    return;
  }
  if (strcmp(r->action, "prs") == 0) {
    size_t used;

    snprintf(out, cap, "VC: prs");
    used = strlen(out);
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d PRs",
                               r->row_count > 0 ? r->row_count : 0);
    return;
  }
  if (strcmp(r->action, "annotate") == 0) {
    size_t used;

    if (include_target && r->path && r->path[0])
      snprintf(out, cap, "VC: annotate %s", r->path);
    else
      snprintf(out, cap, "VC: annotate");
    used = strlen(out);
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d lines",
                               r->line_count > 0 ? r->line_count : 0);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "branch") == 0) {
    size_t used;

    snprintf(out, cap, "VC: branch");
    used = strlen(out);
    if (include_target && r->branch && r->branch[0] && used + 140 < cap)
      used += (size_t)snprintf(out + used, cap - used, " %s", r->branch);
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d branches",
                               r->line_count > 0 ? r->line_count : 0);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "stash") == 0) {
    size_t used;

    snprintf(out, cap, "VC: stash");
    used = strlen(out);
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d stashes",
                               r->line_count > 0 ? r->line_count : 0);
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
  if (strcmp(r->action, "log") == 0) {
    printf("info vc_result id=%s ok=%d action=%s status=%s files=%d "
           "file_count=%d commits=%d commit_count=%d lines=%d line_count=%d "
           "hunks=%d hunk_count=%d truncated=%d binary=%d large=%d empty=%d "
           "detached=%d no_head=%d dirty=%d timed_out=%d cancelled=%d "
           "timeout_ms=%d code=%s scope=%s commit_short=%s format=%s "
           "search=%d log_lines=%d limit=%d "
           "line_index=%d hunk_index=%d source=%s\n",
           r->request_id ? r->request_id : "", r->ok,
           r->action[0] ? r->action : "", statusbuf, r->n_files, r->file_count,
           r->n_commits, r->commit_count, r->n_lines, r->line_count,
           r->n_hunks, r->hunk_count, r->truncated, r->binary, r->large,
           r->empty, r->detached, r->no_head, r->dirty, r->timed_out,
           r->cancelled, r->timeout_ms, r->code,
           r->scope[0] ? r->scope : "",
           r->commit_short ? r->commit_short : "",
           r->format[0] ? r->format : (h->vc.format[0] ? h->vc.format : ""),
           r->search, r->n_log_lines, r->limit,
           h->vc.scroll_top, h->vc.hunk_index, source ? source : "");
  }
  else {
    printf("info vc_result id=%s ok=%d action=%s status=%s files=%d "
           "file_count=%d commits=%d commit_count=%d lines=%d line_count=%d "
           "hunks=%d hunk_count=%d truncated=%d binary=%d large=%d empty=%d "
           "detached=%d no_head=%d dirty=%d timed_out=%d cancelled=%d "
           "timeout_ms=%d code=%s scope=%s commit_short=%s "
           "line_index=%d hunk_index=%d source=%s\n",
           r->request_id ? r->request_id : "", r->ok,
           r->action[0] ? r->action : "", statusbuf, r->n_files, r->file_count,
           r->n_commits, r->commit_count, r->n_lines, r->line_count,
           r->n_hunks, r->hunk_count, r->truncated, r->binary, r->large,
           r->empty, r->detached, r->no_head, r->dirty, r->timed_out,
           r->cancelled, r->timeout_ms, r->code,
           r->scope[0] ? r->scope : "",
           r->commit_short ? r->commit_short : "",
           h->vc.scroll_top, h->vc.hunk_index, source ? source : "");
  }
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
  h->vc.scope[0] = '\0';
  h->vc.commit[0] = '\0';
  h->vc.untracked = -1;
  h->vc.equal_mode = HOST_VC_EQUAL_NONE;
  h->vc.equal_num = -1;
  h->vc.equal_hash[0] = '\0';
  h->vc.equal_log_count = 0;
  h->vc.equal_log_index = -1;
  h->vc.equal_pending = 0;
  h->vc.equal_pending_dir = 0;
  h->vc.log_index = 0;
  h->vc.cursor_line = 0;
  h->vc.apply_pending = 0;
  h->vc.apply_reverse = 0;
  h->vc.apply_source[0] = '\0';
  h->vc.apply_path[0] = '\0';
  h->vc.apply_hunk = -1;
  h->vc.apply_old_start = 0;
  h->vc.apply_new_start = 0;
  h->vc.format[0] = '\0';
  h->vc.search[0] = '\0';
  h->vc.range[0] = '\0';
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
  if (h->vc.mark_refresh_pending) {
    h->vc.mark_refresh_pending = 0;
    if (res->ok) {
      if (res->n_lines > 0 && res->lines && res->lines[0] &&
          res->lines[0][0])
        host_yell(h, "vc", res->lines[0]);
      (void)host_vc_request_hub_ex(h, "vc-mark");
      return;
    }
  }
  if (res->ok && strcmp(res->action, "review-info") == 0) {
    char owner[128];
    char branch[128];
    char commit[64];

    snprintf(owner, sizeof(owner), "%s", res->path ? res->path : "");
    snprintf(branch, sizeof(branch), "%s", res->branch ? res->branch : "");
    snprintf(commit, sizeof(commit), "%s", res->commit ? res->commit : "");
    snprintf(h->vc.gh_owner, sizeof(h->vc.gh_owner), "%s", owner);
    snprintf(h->vc.gh_branch, sizeof(h->vc.gh_branch), "%s", branch);
    if (commit[0]) {
      long n = strtol(commit, NULL, 10);

      if (n > 0) {
        h->vc.review_stage = 2;
        (void)host_vc_start_gh_impl(h, "review-prepare", h->vc.path, owner,
                                    (int)n, branch, "", "", -1, source);
        return;
      }
    }
    host_prompt_open(h, "vc-review-pr", "", "", "", "");
    return;
  }
  if (res->ok && strcmp(res->action, "review") == 0 && res->n_lines > 0 &&
      res->lines && res->lines[0] &&
      strncmp(res->lines[0], "Please review ", 14) == 0) {
    char prompt[4096];

    snprintf(prompt, sizeof(prompt), "%s", res->lines[0]);
    (void)host_execute_named(h, "code", "vc-review", "run");
    if (h->host_prompt_active &&
        strcmp(h->host_prompt_kind, "code-new") == 0) {
      host_prompt_text(h, prompt);
    }
    else
      (void)host_code_send_initial_prompt(h, prompt, "vc-review");
    return;
  }
  if (strcmp(res->action, "apply") == 0 ||
      (h->vc.apply_pending && !res->ok)) {
    int reverse = h->vc.apply_reverse;
    const char *src = h->vc.apply_source[0] ? h->vc.apply_source
                                            : (source ? source : "key");

    h->vc.apply_pending = 0;
    if (!res->ok) {
      printf("info vc_apply id=%s ok=0 action=apply status=error code=%s "
             "applied=0 reverse=%d source=%s\n",
             res->request_id ? res->request_id : "", res->code, reverse, src);
      fflush(stdout);
      if (res->code[0] && strcmp(res->code, "unsaved_buffer") == 0)
        host_yell(h, src, "Please save first");
      else if (res->code[0] && strcmp(res->code, "stale_hunk") == 0)
        host_yell(h, src, "Hunk is stale; refresh and try again");
      else
        host_yell(h, src, "Hunk did not apply");
      host_vc_note_dirty(h);
      return;
    }
    if (strcmp(res->status, "already_applied") == 0 && !reverse) {
      printf("info vc_apply id=%s ok=1 action=apply status=already_applied "
             "applied=0 reverse=0 source=%s\n",
             res->request_id ? res->request_id : "", src);
      fflush(stdout);
      host_prompt_open(h, "vc-apply-reverse", "", "", "", "");
      host_vc_note_dirty(h);
      return;
    }
    printf("info vc_apply id=%s ok=1 action=apply status=%s applied=%d "
           "reverse=%d source=%s\n",
           res->request_id ? res->request_id : "",
           res->status[0] ? res->status : "ok", res->applied ? 1 : 0,
           res->reverse ? 1 : 0, src);
    fflush(stdout);
    host_yell(h, src, res->reverse ? "Reversed hunk" : "Applied hunk");
    host_vc_reload_target_buffer(h, h->vc.apply_path);
    (void)host_vc_refresh(h, "apply");
    return;
  }
  if (!res->ok && res->code[0] && strcmp(res->code, "not_found") == 0 &&
      h->vc.equal_pending) {
    int dir = h->vc.equal_pending_dir;
    const char *action = dir > 0 ? "previous" : "next";
    const char *boundary = dir > 0 ? "End of log" : "Start of log";
    const char *result = dir > 0 ? "end_of_log" : "start_of_log";
    char src[16];

    snprintf(src, sizeof(src), "%s",
             h->vc.equal_pending_source[0] ? h->vc.equal_pending_source
                                           : (source ? source : "key"));
    h->vc.equal_pending = 0;
    printf("info vc_commit action=%s ok=0 result=%s source=%s\n",
           action, result, src);
    fflush(stdout);
    host_yell(h, src, boundary);
    host_vc_note_dirty(h);
    return;
  }
  if (res->ok && h->vc.equal_pending) {
    if (h->vc.equal_pending_mode == HOST_VC_EQUAL_HEADNUM) {
      h->vc.equal_mode = HOST_VC_EQUAL_HEADNUM;
      h->vc.equal_num = h->vc.equal_pending_num;
      h->vc.equal_hash[0] = '\0';
      h->vc.equal_log_count = 0;
      h->vc.equal_log_index = -1;
    }
    else if (h->vc.equal_pending_mode == HOST_VC_EQUAL_LOG) {
      h->vc.equal_mode = HOST_VC_EQUAL_LOG;
      h->vc.equal_log_index = h->vc.equal_pending_index;
      snprintf(h->vc.equal_hash, sizeof(h->vc.equal_hash), "%s",
               h->vc.equal_pending_hash);
      h->vc.equal_num = -1;
    }
    h->vc.equal_pending = 0;
  }
  service_vc_result_free(&h->vc.result);
  h->vc.result = *res;
  memset(res, 0, sizeof(*res));
  h->vc.have_result = 1;
  h->vc.have_view = 1;
  if (strcmp(h->vc.result.action, "log") == 0) {
    h->vc.log_index = 0;
    if (h->vc.result.format[0])
      snprintf(h->vc.format, sizeof(h->vc.format), "%s",
               h->vc.result.format);
  }
  if (h->vc.active) {
    if (!(h->special.active && h->special.kind == HOST_SPECIAL_VIEW_VC))
      host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
    if (h->special.n_panes == 0)
      host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
  }
  if (h->vc.result.ok) {
    h->vc.scroll_top = 0;
    h->vc.hunk_index = h->vc.result.n_hunks > 0 ? 0 : -1;
    if (host_vc_is_patch_result(&h->vc.result) && h->vc.result.n_lines > 0)
      h->vc.cursor_line =
          h->vc.result.n_hunks > 0 ? h->vc.result.hunks[0].line : 0;
    else
      h->vc.cursor_line = 0;
  }
  host_vc_log_result(h, &h->vc.result, source);
  host_vc_note_dirty(h);
}

void host_vc_poll(Host *h) {
  ServiceVcResult res;

  if (!h || !h->svc)
    return;
  while (service_client_take_vc(h->svc, &res)) {
    if (h->host_vc_commit_check_pending &&
        res.request_id && res.request_id[0] &&
        strcmp(res.request_id, h->host_vc_commit_check_id_str) == 0) {
      host_vc_commit_preflight_result(h, &res, "poll");
      service_vc_result_free(&res);
      continue;
    }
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

int host_vc_active_target_path(Host *h, char *out, size_t cap) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = v ? service_active_entry(v) : NULL;
  const char *src = NULL;
  size_t i;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!e)
    return 0;
  if (host_entry_is_editable(e)) {
    src = e->buffer_name && e->buffer_name[0] ? e->buffer_name : e->title;
    if (!src || !src[0] || strcmp(src, "*scratch*") == 0)
      return 0;
  }
  else if (host_entry_is_dir(e)) {
    src = e->listing_path && e->listing_path[0] ? e->listing_path : e->title;
  }
  else if (host_entry_is_output(e)) {
    src = e->output_cwd;
  }
  if (!src || !src[0])
    return 0;
  for (i = 0; src[i] && i + 1 < cap; i++) {
    unsigned char c = (unsigned char)src[i];

    out[i] = (c < 0x20 || c == 0x7f) ? '?' : (char)c;
  }
  out[i] = '\0';
  return out[0] ? 1 : 0;
}

static int host_vc_start_impl(Host *h, const char *action, const char *path,
                              const char *mode, const char *scope,
                              const char *commit, int untracked, int limit,
                              const char *format, const char *search,
                              const char *range, const char *source) {
  char err[256];
  char rid[32];
  char pathcopy[HOST_VC_PATH_CAP];
  int id = 0;
  int is_diff;
  int is_show;
  int is_log;
  int was_active;

  if (!h || !h->svc || !action || !action[0])
    return 0;
  snprintf(pathcopy, sizeof(pathcopy), "%s", path ? path : "");
  if (strcmp(action, "info") != 0 && strcmp(action, "status") != 0 &&
      strcmp(action, "log") != 0 && strcmp(action, "diff") != 0 &&
      strcmp(action, "show") != 0 && strcmp(action, "annotate") != 0 &&
      strcmp(action, "branch") != 0 && strcmp(action, "stash") != 0) {
    printf("info vc_request id=- op=vc ok=0 action=invalid reason=bad_action "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  is_diff = strcmp(action, "diff") == 0;
  is_show = strcmp(action, "show") == 0;
  is_log = strcmp(action, "log") == 0;
  was_active = host_vc_active(h);
  if (!was_active && host_special_on_active_pane(h))
    host_special_close_ui(h, source ? source : "vc", "close");
  if (h->vc.in_flight)
    (void)host_vc_cancel_inflight(h, source ? source : "new-vc");
  if (was_active) {
    /* Keep the current patch visible while a commit-step/refresh request is
     * in flight so a boundary no-op leaves the view unchanged. */
    if (strcmp(action, "show") != 0)
      host_vc_reset_content(h);
  }
  else {
    host_vc_reset_view(h);
    host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
  }
  h->vc.active = 1;
  h->vc.have_view = 1;
  h->vc.equal_pending = 0;
  h->vc.equal_pending_dir = 0;
  snprintf(h->vc.action, sizeof(h->vc.action), "%s", action);
  {
    const char *use_path = path ? path : "";

    /* Persistent VC builtin focus no longer leaves the source editable as
     * the service focus; resolve an explicit empty-path request against the
     * stored return-focus editable (todo 118 host integration). */
    if (!use_path[0] && h->vc_return_focus[0] && h->svc) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *re =
          sv ? service_view_find_entry(sv, h->vc_return_focus) : NULL;

      if (re && host_entry_is_editable(re) && re->buffer_name &&
          re->buffer_name[0] && re->buffer_name[0] != '*')
        use_path = re->buffer_name;
    }
    snprintf(pathcopy, sizeof(pathcopy), "%s", use_path);
    snprintf(h->vc.path, sizeof(h->vc.path), "%s", pathcopy);
  }
  snprintf(h->vc.mode, sizeof(h->vc.mode), "%s",
           mode && mode[0] ? mode : (is_diff ? "head" : ""));
  if (scope && scope[0])
    snprintf(h->vc.scope, sizeof(h->vc.scope), "%.15s", scope);
  else
    snprintf(h->vc.scope, sizeof(h->vc.scope), "%s",
             is_diff ? "file" : "");
  snprintf(h->vc.commit, sizeof(h->vc.commit), "%s",
           is_show && commit && commit[0] ? commit : (is_show ? "HEAD" : ""));
  if (is_log) {
    const char *fmt = format && format[0] ? format : "full";

    if (strcmp(fmt, "one-line") != 0)
      fmt = "full";
    snprintf(h->vc.format, sizeof(h->vc.format), "%s", fmt);
    snprintf(h->vc.search, sizeof(h->vc.search), "%s", search ? search : "");
    snprintf(h->vc.range, sizeof(h->vc.range), "%s", range ? range : "");
  }
  else {
    h->vc.format[0] = '\0';
    h->vc.search[0] = '\0';
    h->vc.range[0] = '\0';
  }
  h->vc.untracked = untracked;
  if (is_log)
    h->vc.limit = limit > 0 ? limit : 0;
  else
    h->vc.limit = limit > 0 ? limit : 0;
  if (h->vc.limit > HOST_VC_MAX_LOG_LIMIT)
    h->vc.limit = HOST_VC_MAX_LOG_LIMIT;
  if (h->vc.timeout_ms < 1)
    h->vc.timeout_ms = HOST_VC_DEFAULT_TIMEOUT_MS;
  if (h->vc.timeout_ms > HOST_VC_MAX_TIMEOUT_MS)
    h->vc.timeout_ms = HOST_VC_MAX_TIMEOUT_MS;
  err[0] = '\0';
  if (service_client_vc_ext2(h->svc, &id, action, pathcopy,
                             h->vc.mode, h->vc.scope[0] ? h->vc.scope : NULL,
                             h->vc.commit[0] ? h->vc.commit : NULL,
                             h->vc.untracked, h->vc.limit, h->vc.timeout_ms,
                             is_log ? h->vc.format : NULL,
                             is_log && h->vc.search[0] ? h->vc.search : NULL,
                             is_log && h->vc.range[0] ? h->vc.range : NULL,
                             err, sizeof(err)) != 0) {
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
  if (is_log) {
    printf("info vc_request id=%s op=vc ok=1 action=%s has_path=%d mode=%s "
           "scope=%s has_commit=%d untracked=%d limit=%d format=%s "
           "has_search=%d has_range=%d timeout_ms=%d source=%s\n",
           rid, action, pathcopy[0] ? 1 : 0, h->vc.mode,
           h->vc.scope[0] ? h->vc.scope : "",
           h->vc.commit[0] ? 1 : 0, h->vc.untracked, h->vc.limit,
           h->vc.format, h->vc.search[0] ? 1 : 0, h->vc.range[0] ? 1 : 0,
           h->vc.timeout_ms, source ? source : "");
  }
  else {
    printf("info vc_request id=%s op=vc ok=1 action=%s has_path=%d mode=%s "
           "scope=%s has_commit=%d untracked=%d limit=%d timeout_ms=%d source=%s\n",
           rid, action, pathcopy[0] ? 1 : 0, h->vc.mode,
           h->vc.scope[0] ? h->vc.scope : "",
           h->vc.commit[0] ? 1 : 0, h->vc.untracked, h->vc.limit,
           h->vc.timeout_ms, source ? source : "");
  }
  fflush(stdout);
  if (!was_active) {
    /* Open/focus the persistent VC patch buffer immediately after the vc
     * request has been sent, instead of waiting for the async git result.
     * The service processes this request before the builtin-open request on
     * the same connection, so the underlying editable still resolves the
     * target path/current dir while the user sees the loading patch view and
     * keys no longer go to the old buffer. */
    h->vc_builtin_pending = 0;
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_VC,
                              source ? source : "vc", "open", 0)) {
      h->vc_builtin_pending = 1;
    }
    else {
      host_special_sync_ui(h);
    }
  }
  h->redraw_needed = 1;
  return 1;
}

static int host_vc_start_ex(Host *h, const char *action, const char *path,
                            const char *mode, const char *scope,
                            const char *commit, int untracked, int limit,
                            const char *source) {
  return host_vc_start_impl(h, action, path, mode, scope, commit, untracked,
                            limit, NULL, NULL, NULL, source);
}

int host_vc_start(Host *h, const char *action, const char *path,
                         const char *mode, int limit, const char *source) {
  return host_vc_start_impl(h, action, path, mode, NULL, NULL, -1, limit,
                            NULL, NULL, NULL, source);
}

int host_vc_start_ex_public(Host *h, const char *action, const char *path,
                            const char *mode, const char *scope,
                            const char *commit, int untracked, int limit,
                            const char *source) {
  return host_vc_start_impl(h, action, path, mode, scope, commit, untracked,
                            limit, NULL, NULL, NULL, source);
}

static int host_vc_start_gh_impl(Host *h, const char *action,
                                 const char *path, const char *owner_repo,
                                 int number, const char *branch,
                                 const char *tag, const char *thread_id,
                                 int all, const char *source) {
  char err[256];
  char rid[32];
  char owner_copy[128];
  char branch_copy[128];
  char tag_copy[128];
  char thread_copy[64];
  char path_copy[HOST_VC_PATH_CAP];
  int id = 0;
  int was_active;

  if (!h || !h->svc || !action || !action[0] ||
      !host_vc_is_gh_action(action))
    return 0;
  snprintf(owner_copy, sizeof(owner_copy), "%s", owner_repo ? owner_repo : "");
  snprintf(branch_copy, sizeof(branch_copy), "%s", branch ? branch : "");
  snprintf(tag_copy, sizeof(tag_copy), "%s", tag ? tag : "");
  snprintf(thread_copy, sizeof(thread_copy), "%s", thread_id ? thread_id : "");
  snprintf(path_copy, sizeof(path_copy), "%s", path ? path : "");
  owner_repo = owner_copy;
  branch = branch_copy;
  tag = tag_copy;
  thread_id = thread_copy;
  path = path_copy;
  was_active = host_vc_active(h);
  if (!was_active && host_special_on_active_pane(h))
    host_special_close_ui(h, source ? source : "vc", "close");
  if (h->vc.in_flight)
    (void)host_vc_cancel_inflight(h, source ? source : "new-vc");
  if (was_active)
    host_vc_reset_content(h);
  else {
    host_vc_reset_view(h);
    host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
  }
  h->vc.active = 1;
  h->vc.have_view = 1;
  h->vc.equal_pending = 0;
  h->vc.equal_pending_dir = 0;
  snprintf(h->vc.action, sizeof(h->vc.action), "%s", action);
  snprintf(h->vc.path, sizeof(h->vc.path), "%s", path ? path : "");
  snprintf(h->vc.gh_owner, sizeof(h->vc.gh_owner), "%s",
           owner_repo ? owner_repo : "");
  h->vc.gh_number = number;
  snprintf(h->vc.gh_branch, sizeof(h->vc.gh_branch), "%s",
           branch ? branch : "");
  snprintf(h->vc.gh_tag, sizeof(h->vc.gh_tag), "%s", tag ? tag : "");
  snprintf(h->vc.gh_thread, sizeof(h->vc.gh_thread), "%s",
           thread_id ? thread_id : "");
  h->vc.gh_all = all;
  h->vc.format[0] = '\0';
  h->vc.search[0] = '\0';
  h->vc.range[0] = '\0';
  h->vc.mode[0] = '\0';
  h->vc.scope[0] = '\0';
  if (h->vc.timeout_ms < 1)
    h->vc.timeout_ms = HOST_VC_DEFAULT_TIMEOUT_MS;
  err[0] = '\0';
  if (service_client_vc_gh(h->svc, &id, action, path ? path : "",
                           owner_repo ? owner_repo : "", number,
                           branch ? branch : "", tag ? tag : "",
                           thread_id ? thread_id : "", all,
                           h->vc.timeout_ms, err, sizeof(err)) != 0) {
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
  printf("info vc_request id=%s op=vc ok=1 action=%s has_path=%d "
         "has_owner=%d has_number=%d has_branch=%d has_tag=%d has_thread=%d "
         "timeout_ms=%d source=%s\n",
         rid, action, path && path[0] ? 1 : 0, owner_repo && owner_repo[0] ? 1 : 0,
         number > 0, branch && branch[0] ? 1 : 0, tag && tag[0] ? 1 : 0,
         thread_id && thread_id[0] ? 1 : 0, h->vc.timeout_ms,
         source ? source : "");
  fflush(stdout);
  if (!was_active) {
    h->vc_builtin_pending = 0;
    if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_VC,
                              source ? source : "vc", "open", 0))
      h->vc_builtin_pending = 1;
    else
      host_special_sync_ui(h);
  }
  h->redraw_needed = 1;
  return 1;
}

int host_vc_request_log(Host *h, const char *format, const char *search,
                        const char *range, int limit, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;
  char searchcopy[HOST_VC_SEARCH_CAP];
  char rangecopy[HOST_VC_RANGE_CAP];
  const char *fmt = format && format[0] ? format : "full";

  if (!h || !h->svc)
    return 0;
  if (strcmp(fmt, "one-line") != 0)
    fmt = "full";
  snprintf(searchcopy, sizeof(searchcopy), "%s", search ? search : "");
  snprintf(rangecopy, sizeof(rangecopy), "%s", range ? range : "");
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_impl(h, "log", has_target ? target : "", "", "", "", -1,
                            limit, fmt, searchcopy, rangecopy, source);
}

int host_vc_open_log_search_prompt(Host *h, const char *format,
                                   const char *source) {
  const char *fmt = format && strcmp(format, "one-line") == 0 ? "one-line"
                                                              : "full";

  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_prompt_open(h, "vc-log-search", fmt, "", "", "");
  printf("info vc_search_prompt active=1 format=%s event=open source=%s\n",
         fmt, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

void host_vc_submit_search_prompt(Host *h, const char *source) {
  char term[HOST_VC_SEARCH_CAP + 1];
  char fmt[16];
  const char *s;
  size_t n;
  size_t i;
  int invalid = 0;

  if (!h || !h->svc || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "vc-log-search") != 0)
    return;
  snprintf(fmt, sizeof(fmt), "%s",
           strcmp(h->host_prompt_target, "one-line") == 0 ? "one-line"
                                                          : "full");
  s = h->host_prompt_text;
  while (*s == ' ' || *s == '\t' || *s == '\r' || *s == '\n')
    s++;
  n = strlen(s);
  while (n > 0 && (s[n - 1] == ' ' || s[n - 1] == '\t' ||
                   s[n - 1] == '\r' || s[n - 1] == '\n'))
    n--;
  if (n == 0) {
    host_prompt_error_log(h, "empty_search");
    printf("info vc_search action=submit ok=0 format=%s reason=empty_search "
           "source=%s\n", fmt, source ? source : "");
    fflush(stdout);
    return;
  }
  if (n > HOST_VC_SEARCH_CAP)
    invalid = 1;
  for (i = 0; !invalid && i < n; i++) {
    unsigned char c = (unsigned char)s[i];

    if (c < 0x20 || c == 0x7f)
      invalid = 1;
  }
  if (invalid) {
    host_prompt_error_log(h, n > HOST_VC_SEARCH_CAP ? "search_too_long"
                                                    : "invalid_search");
    printf("info vc_search action=submit ok=0 format=%s reason=%s source=%s\n",
           fmt, n > HOST_VC_SEARCH_CAP ? "search_too_long" : "invalid_search",
           source ? source : "");
    fflush(stdout);
    return;
  }
  memcpy(term, s, n);
  term[n] = '\0';
  host_prompt_history_add(h, term);
  host_prompt_clear(h, "submit");
  if (host_vc_request_log(h, fmt, term, "", 0,
                          source ? source : "prompt")) {
    printf("info vc_search action=submit ok=1 format=%s has_term=1 source=%s\n",
           fmt, source ? source : "");
  }
  else {
    printf("info vc_search action=submit ok=0 format=%s reason=send_failed "
           "source=%s\n", fmt, source ? source : "");
  }
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_vc_request_equal(Host *h, int branch, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;
  int was_active;
  const char *scope = branch ? "branch" : "worktree";
  int ok;

  if (!h || !h->svc)
    return 0;
  was_active = host_vc_active(h);
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  if (!has_target && was_active && h->vc.path[0]) {
    snprintf(target, sizeof(target), "%s", h->vc.path);
    has_target = 1;
  }
  ok = host_vc_start_ex(h, "diff", has_target ? target : "", "head", scope,
                        "", branch ? 0 : 1, 0, source);
  if (ok) {
    h->vc.equal_mode = branch ? HOST_VC_EQUAL_BRANCH : HOST_VC_EQUAL_WORKTREE;
    h->vc.equal_num = -1;
    h->vc.equal_hash[0] = '\0';
    h->vc.equal_log_count = 0;
    h->vc.equal_log_index = -1;
  }
  return ok;
}

int host_vc_request_action(Host *h, const char *action,
                                  const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;
  const char *path;

  if (!h || !h->svc || !action)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  path = has_target ? target : "";
  if (strcmp(action, "diff") == 0)
    return host_vc_start(h, "diff", path, "head", 0, source);
  if (strcmp(action, "status") == 0)
    return host_vc_start(h, "status", path, "", 0, source);
  if (strcmp(action, "log") == 0)
    return host_vc_request_log(h, "full", "", "", 0, source);
  if (strcmp(action, "info") == 0)
    return host_vc_start(h, "info", path, "", 0, source);
  return 0;
}

int host_vc_refresh(Host *h, const char *source) {
  char action[16];
  char path[HOST_VC_PATH_CAP];
  char mode[16];
  char scope[16];
  char commit[HOST_VC_COMMIT_CAP];
  char format[HOST_VC_FORMAT_CAP];
  char search[HOST_VC_SEARCH_CAP];
  char range[HOST_VC_RANGE_CAP];
  int untracked;
  int limit;

  if (!h || !h->svc || !host_vc_active(h) || !h->vc.have_result)
    return 0;
  if (host_vc_is_gh_action(h->vc.action) &&
      strcmp(h->vc.action, "review-info") != 0 &&
      strcmp(h->vc.action, "review-prepare") != 0 &&
      strcmp(h->vc.action, "hub-mark-read") != 0 &&
      strcmp(h->vc.action, "hub-mark-done") != 0 &&
      strcmp(h->vc.action, "pr-branch") != 0) {
    printf("info vc_refresh action=%s has_owner=%d has_number=%d source=%s\n",
           h->vc.action, h->vc.gh_owner[0] ? 1 : 0, h->vc.gh_number > 0,
           source ? source : "");
    fflush(stdout);
    return host_vc_start_gh_impl(h, h->vc.action, h->vc.path, h->vc.gh_owner,
                                 h->vc.gh_number, h->vc.gh_branch,
                                 h->vc.gh_tag, h->vc.gh_thread, h->vc.gh_all,
                                 "refresh");
  }
  snprintf(action, sizeof(action), "%s",
           h->vc.action[0] ? h->vc.action : "diff");
  snprintf(path, sizeof(path), "%s", h->vc.path);
  snprintf(mode, sizeof(mode), "%s", h->vc.mode);
  snprintf(scope, sizeof(scope), "%s", h->vc.scope);
  snprintf(commit, sizeof(commit), "%s", h->vc.commit);
  snprintf(format, sizeof(format), "%s",
           h->vc.format[0] ? h->vc.format : "full");
  snprintf(search, sizeof(search), "%s", h->vc.search);
  snprintf(range, sizeof(range), "%s", h->vc.range);
  untracked = h->vc.untracked;
  limit = h->vc.limit;
  if (strcmp(action, "log") == 0) {
    printf("info vc_refresh action=log has_path=%d mode=%s limit=%d "
           "format=%s has_search=%d has_range=%d scope=%s has_commit=%d "
           "source=%s\n",
           path[0] ? 1 : 0, mode, limit, format, search[0] ? 1 : 0,
           range[0] ? 1 : 0, scope, commit[0] ? 1 : 0, source ? source : "");
    fflush(stdout);
    return host_vc_start_impl(h, action, path, mode, scope, commit, untracked,
                              limit, format, search, range, "refresh");
  }
  printf("info vc_refresh action=%s has_path=%d mode=%s limit=%d scope=%s "
         "has_commit=%d source=%s\n",
         action, path[0] ? 1 : 0, mode, limit, scope, commit[0] ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  return host_vc_start_ex(h, action, path, mode, scope, commit, untracked,
                          limit, "refresh");
}

int host_vc_open_selected_commit(Host *h, int has_index, int index,
                                 const char *source) {
  const ServiceVcResult *r;
  int count;
  int sel;
  int i;
  const char *target;
  int ok;
  char ref[HOST_VC_COMMIT_CAP];

  if (!h || !h->svc || !host_vc_active(h))
    return 0;
  if (!h->vc.have_result || !h->vc.result.ok)
    return 0;
  r = &h->vc.result;
  if (strcmp(r->action, "log") != 0)
    return 0;
  count = r->n_commits;
  if (count <= 0) {
    printf("info vc_commit action=open ok=0 result=no_commits source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = has_index ? index : h->vc.log_index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  target = r->commits[sel].full_hash && r->commits[sel].full_hash[0]
               ? r->commits[sel].full_hash
               : (r->commits[sel].hash ? r->commits[sel].hash : "");
  if (!target || !target[0])
    return 0;
  snprintf(ref, sizeof(ref), "%s", target);
  h->vc.equal_log_count = 0;
  for (i = 0; i < count && i < HOST_VC_MAX_LOG_LIMIT; i++) {
    const char *hv = r->commits[i].full_hash && r->commits[i].full_hash[0]
                         ? r->commits[i].full_hash
                         : (r->commits[i].hash ? r->commits[i].hash : "");

    if (!hv || !hv[0])
      continue;
    snprintf(h->vc.equal_log[h->vc.equal_log_count],
             sizeof(h->vc.equal_log[0]), "%s", hv);
    h->vc.equal_log_count++;
  }
  ok = host_vc_start_ex(h, "show", h->vc.path, "", "commit", ref, -1, 0,
                        source);
  if (!ok) {
    printf("info vc_commit action=open ok=0 result=send_failed source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  h->vc.equal_mode = HOST_VC_EQUAL_LOG;
  h->vc.equal_num = -1;
  h->vc.equal_log_index = sel;
  snprintf(h->vc.equal_hash, sizeof(h->vc.equal_hash), "%.63s", ref);
  printf("info vc_commit action=open ok=1 index=%d count=%d source=%s\n",
         sel, h->vc.equal_log_count, source ? source : "");
  fflush(stdout);
  return 1;
}

int host_vc_commit_step(Host *h, int dir, const char *source) {
  int older = dir > 0;
  const char *act = older ? "previous" : "next";
  const char *src = source ? source : "key";
  int mode;
  int num;
  int target;
  char ref[HOST_VC_COMMIT_CAP];

  if (!h || !h->svc || !host_vc_active(h)) {
    printf("info vc_commit action=%s ok=0 result=no_view source=%s\n", act,
           src);
    fflush(stdout);
    return 0;
  }
  if (!h->vc.have_result || !h->vc.result.ok) {
    printf("info vc_commit action=%s ok=0 result=no_result source=%s\n", act,
           src);
    fflush(stdout);
    return 0;
  }
  mode = h->vc.equal_mode;
  if (mode == HOST_VC_EQUAL_NONE || mode == HOST_VC_EQUAL_BRANCH) {
    printf("info vc_commit action=%s ok=0 result=no_commit_number source=%s\n",
           act, src);
    fflush(stdout);
    host_yell(h, src, "No commit number for this buffer");
    return 0;
  }
  if (mode == HOST_VC_EQUAL_WORKTREE) {
    if (!older) {
      printf("info vc_commit action=%s ok=1 result=worktree source=%s\n", act,
             src);
      fflush(stdout);
      return host_vc_request_equal(h, 0, src);
    }
    snprintf(ref, sizeof(ref), "HEAD~0");
    if (!host_vc_start_ex(h, "show", h->vc.path, "", "commit", ref, -1, 0,
                          src)) {
      printf("info vc_commit action=%s ok=0 result=send_failed source=%s\n",
             act, src);
      fflush(stdout);
      return 0;
    }
    h->vc.equal_pending = 1;
    h->vc.equal_pending_mode = HOST_VC_EQUAL_HEADNUM;
    h->vc.equal_pending_num = 0;
    h->vc.equal_pending_index = -1;
    h->vc.equal_pending_hash[0] = '\0';
    h->vc.equal_pending_dir = 1;
    snprintf(h->vc.equal_pending_source, sizeof(h->vc.equal_pending_source),
             "%s", src);
    printf("info vc_commit action=%s ok=1 target=head_num num=0 source=%s\n",
           act, src);
    fflush(stdout);
    return 1;
  }
  if (mode == HOST_VC_EQUAL_HEADNUM) {
    num = h->vc.equal_num;
    target = num + dir;
    if (target < 0) {
      printf("info vc_commit action=%s ok=1 target=worktree source=%s\n", act,
             src);
      fflush(stdout);
      return host_vc_request_equal(h, 0, src);
    }
    snprintf(ref, sizeof(ref), "HEAD~%d", target);
    if (!host_vc_start_ex(h, "show", h->vc.path, "", "commit", ref, -1, 0,
                          src)) {
      printf("info vc_commit action=%s ok=0 result=send_failed source=%s\n",
             act, src);
      fflush(stdout);
      return 0;
    }
    h->vc.equal_pending = 1;
    h->vc.equal_pending_mode = HOST_VC_EQUAL_HEADNUM;
    h->vc.equal_pending_num = target;
    h->vc.equal_pending_index = -1;
    h->vc.equal_pending_hash[0] = '\0';
    h->vc.equal_pending_dir = dir;
    snprintf(h->vc.equal_pending_source, sizeof(h->vc.equal_pending_source),
             "%s", src);
    printf("info vc_commit action=%s ok=1 target=head_num num=%d source=%s\n",
           act, target, src);
    fflush(stdout);
    return 1;
  }
  if (mode == HOST_VC_EQUAL_LOG) {
    target = h->vc.equal_log_index + dir;
    if (target < 0) {
      printf("info vc_commit action=%s ok=0 result=start_of_log "
             "index=%d count=%d source=%s\n",
             act, h->vc.equal_log_index, h->vc.equal_log_count, src);
      fflush(stdout);
      host_yell(h, src, "Start of log");
      return 0;
    }
    if (target >= h->vc.equal_log_count) {
      printf("info vc_commit action=%s ok=0 result=end_of_log "
             "index=%d count=%d source=%s\n",
             act, h->vc.equal_log_index, h->vc.equal_log_count, src);
      fflush(stdout);
      host_yell(h, src, "End of log");
      return 0;
    }
    snprintf(ref, sizeof(ref), "%s", h->vc.equal_log[target]);
    if (!host_vc_start_ex(h, "show", h->vc.path, "", "commit", ref, -1, 0,
                          src)) {
      printf("info vc_commit action=%s ok=0 result=send_failed source=%s\n",
             act, src);
      fflush(stdout);
      return 0;
    }
    h->vc.equal_pending = 1;
    h->vc.equal_pending_mode = HOST_VC_EQUAL_LOG;
    h->vc.equal_pending_num = -1;
    h->vc.equal_pending_index = target;
    snprintf(h->vc.equal_pending_hash, sizeof(h->vc.equal_pending_hash),
             "%.63s", ref);
    h->vc.equal_pending_dir = dir;
    snprintf(h->vc.equal_pending_source, sizeof(h->vc.equal_pending_source),
             "%s", src);
    printf("info vc_commit action=%s ok=1 target=log index=%d count=%d "
           "source=%s\n",
           act, target, h->vc.equal_log_count, src);
    fflush(stdout);
    return 1;
  }
  printf("info vc_commit action=%s ok=0 result=no_commit_number source=%s\n",
         act, src);
  fflush(stdout);
  host_yell(h, src, "No commit number for this buffer");
  return 0;
}

int host_vc_page_rows(const Host *h) {
  const ServicePane *p = NULL;
  int total = 0;

  if (h && h->svc && h->vc.active)
    p = host_special_pane_at((Host *)h, h->pointer_x, h->pointer_y, NULL);
  if (p)
    total = host_pane_content_rows(h, p);
  else
    total = h ? host_local_content_rows(h) : 1;
  if (total < 1)
    total = 1;
  /* No in-content title/header row: content rows are body (+ footer when
   * total_rows >= 3); the pane modeline carries the VC status/title text. */
  if (total < 3)
    return total;
  return total - 1;
}

static int host_vc_pane_rows_for(const Host *h, const ServicePane *p) {
  int total = 0;

  if (p)
    total = host_pane_content_rows(h, p);
  else
    total = h ? host_local_content_rows(h) : 1;
  if (total < 1)
    total = 1;
  return total;
}

static int host_vc_page_rows_pane(const Host *h, const ServicePane *p) {
  int total = host_vc_pane_rows_for(h, p);

  if (total < 3)
    return total;
  return total - 1;
}

/* The pane modeline owns the VC status/title text; VC content has no
 * separate title row. Keep this the single source for both visible modeline
 * and scroll/hunk/result updates (owner rule, DECISIONS.md). */
void host_vc_modeline_label(const Host *h, const ServicePane *p, char *out,
                            size_t cap) {
  const ServiceView *v = NULL;
  const ServiceVcResult *r = h ? &h->vc.result : NULL;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  host_vc_status_clean(h, out, cap, 1);
  /* Non-active split panes show their own service scroll position; replace
   * the active-pane lines range with this pane's range when they differ. */
  if (p && h->svc) {
    v = service_client_view(h->svc);
    if (v && p->id && v->active_pane &&
        strcmp(p->id, v->active_pane) != 0 &&
        h->vc.have_result && r->ok && host_vc_is_patch_result(r) &&
        r->n_lines > 0) {
      char *mark;
      int scroll = p->first_line;
      int rows = host_vc_page_rows_pane(h, p);
      int first, last;
      size_t used;

      if (rows < 1)
        rows = 1;
      if (scroll < 0)
        scroll = 0;
      mark = strstr(out, "  lines ");
      if (mark)
        *mark = '\0';
      used = strlen(out);
      first = scroll + 1;
      last = scroll + rows;
      if (last > r->n_lines)
        last = r->n_lines;
      if (used + 32 < cap)
        (void)snprintf(out + used, cap - used, "  lines %d-%d of %d",
                       first, last, r->n_lines);
    }
  }
}

static int host_vc_hunk_for_cursor(const Host *h, int line);

static int host_vc_log_selectable_commit(const Host *h, int row) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  const ServiceVcLogLine *ll;

  if (!r || !r->ok || strcmp(r->action, "log") != 0 || row < 0)
    return -1;
  if (r->n_log_lines > 0) {
    if (row >= r->n_log_lines)
      return -1;
    ll = &r->log_lines[row];
    if (ll->commit < 0 || ll->commit >= r->n_commits)
      return -1;
    if (ll->kind[0] && strcmp(ll->kind, "commit-hash") != 0 &&
        strcmp(ll->kind, "oneline") != 0)
      return -1;
    return ll->commit;
  }
  if (row < r->n_commits)
    return row;
  return -1;
}

static int host_vc_log_row_commit(const Host *h, int row) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int c;

  c = host_vc_log_selectable_commit(h, row);
  if (c >= 0 || !r || !r->ok || strcmp(r->action, "log") != 0 || row < 0)
    return c;
  if (r->n_log_lines > 0) {
    if (row < r->n_log_lines) {
      c = r->log_lines[row].commit;
      if (c >= 0 && c < r->n_commits)
        return c;
    }
    return -1;
  }
  if (row < r->n_commits)
    return row;
  return -1;
}

static int host_vc_log_commit_visible(const Host *h, int commit, int top,
                                      int bottom) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;
  int start = -1;
  int end = -1;

  if (!r || !r->ok || strcmp(r->action, "log") != 0 || commit < 0)
    return 0;
  if (r->n_log_lines > 0) {
    for (i = 0; i < r->n_log_lines; i++) {
      if (r->log_lines[i].commit == commit) {
        if (start < 0)
          start = i;
        end = i;
      }
    }
  }
  else if (commit < r->n_commits) {
    start = commit;
    end = commit;
  }
  if (start < 0)
    return 0;
  return end >= top && start <= bottom;
}

/* Keep the selected line/commit inside the viewport after a scroll so the
 * next n/p/selection move continues from what is visible instead of jumping
 * back to an off-screen selection. Mirrors the shared list-view scroll rule
 * (selection clamps into the visible rows) for VC log/patch/list views. */
static void host_vc_scroll_selection_sync(Host *h) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int rows;
  int top;
  int bottom;
  int body;

  if (!h || !r || !r->ok || !h->vc.have_result)
    return;
  rows = host_vc_page_rows(h);
  if (rows < 1)
    rows = 1;
  top = h->vc.scroll_top;
  body = host_vc_body_lines(h);
  bottom = top + rows - 1;
  if (body > 0 && bottom >= body)
    bottom = body - 1;
  if (bottom < top)
    bottom = top;
  if (strcmp(r->action, "log") == 0) {
    int count = r->n_commits;
    int anchor;
    int found = -1;
    int i;

    if (count <= 0)
      return;
    if (host_vc_log_commit_visible(h, h->vc.log_index, top, bottom))
      return;
    anchor = host_vc_log_line_for_commit(h, h->vc.log_index);
    if (anchor < top) {
      for (i = top; i <= bottom; i++) {
        found = host_vc_log_selectable_commit(h, i);
        if (found >= 0)
          break;
      }
      if (found < 0) {
        for (i = top; i <= bottom; i++) {
          found = host_vc_log_row_commit(h, i);
          if (found >= 0)
            break;
        }
      }
    }
    else {
      for (i = bottom; i >= top; i--) {
        found = host_vc_log_selectable_commit(h, i);
        if (found >= 0)
          break;
      }
      if (found < 0) {
        for (i = bottom; i >= top; i--) {
          found = host_vc_log_row_commit(h, i);
          if (found >= 0)
            break;
        }
      }
    }
    if (found < 0)
      found = h->vc.log_index;
    if (found >= count)
      found = count - 1;
    if (found < 0)
      found = 0;
    h->vc.log_index = found;
    return;
  }
  if (r->n_lines > 0 && (host_vc_is_patch_result(r) ||
                          host_vc_is_lines_result(r))) {
    if (h->vc.cursor_line < top)
      h->vc.cursor_line = top;
    else if (h->vc.cursor_line > bottom)
      h->vc.cursor_line = bottom;
    if (h->vc.cursor_line < 0)
      h->vc.cursor_line = 0;
    if (h->vc.cursor_line >= r->n_lines)
      h->vc.cursor_line = r->n_lines - 1;
    if (host_vc_is_patch_result(r))
      h->vc.hunk_index = host_vc_hunk_for_cursor(h, h->vc.cursor_line);
  }
}

static void host_vc_scroll_sync(Host *h, const char *source) {
  if (!h || !h->svc || !host_vc_active(h))
    return;
  /* Keep the builtin VC record's per-pane service scroll in step with the
   * host scroll field; draw_service_panes calls host_special_sync_ui and would
   * otherwise reset scroll_top to the stale service first_line every frame. */
  host_builtin_scroll_sync_ui(h, h->vc.scroll_top, source);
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
  host_vc_scroll_selection_sync(h);
  host_vc_scroll_sync(h, source);
  printf("info vc_scroll action=%s delta=%d line_index=%d max_line=%d "
         "line_count=%d rows=%d log_index=%d cursor_line=%d hunk_index=%d "
         "source=%s\n",
         action ? action : "move", delta, h->vc.scroll_top, max_top, lines,
         rows, h->vc.log_index, h->vc.cursor_line, h->vc.hunk_index,
         source ? source : "");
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

static int host_vc_hunk_for_cursor(const Host *h, int line) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;
  int found = 0;

  if (!r || !r->ok || !host_vc_is_patch_result(r) || r->n_hunks <= 0)
    return -1;
  if (line <= r->hunks[0].line)
    return 0;
  for (i = 0; i < r->n_hunks; i++) {
    if (line >= r->hunks[i].line)
      found = i;
  }
  return found;
}

static int host_vc_cursor_move(Host *h, int delta, const char *source) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int line;
  int hunk;

  if (!h || !host_vc_active(h) || !r || !r->ok ||
      !host_vc_is_patch_result(r) || r->n_lines <= 0)
    return 0;
  line = h->vc.cursor_line + delta;
  if (line < 0)
    line = 0;
  if (line >= r->n_lines)
    line = r->n_lines - 1;
  if (line == h->vc.cursor_line)
    return 0;
  h->vc.cursor_line = line;
  hunk = host_vc_hunk_for_cursor(h, line);
  if (hunk >= 0)
    h->vc.hunk_index = hunk;
  host_vc_ensure_line_visible(h, line);
  host_vc_scroll_sync(h, source);
  printf("info vc_cursor action=%s line=%d line_count=%d hunk_index=%d "
         "source=%s\n",
         delta >= 0 ? "down" : "up", h->vc.cursor_line, r->n_lines,
         h->vc.hunk_index, source ? source : "key");
  fflush(stdout);
  host_vc_note_dirty(h);
  return 1;
}

int host_vc_hunk_move(Host *h, int delta, const char *source) {
  int count;
  int sel;
  int line = -1;
  int open_line = 1;

  if (!h || !host_vc_active(h))
    return 0;
  if (h->vc.have_result && h->vc.result.ok &&
      strcmp(h->vc.result.action, "log") == 0) {
    count = h->vc.result.n_commits;
    if (count <= 0) {
      h->vc.log_index = 0;
      printf("info vc_hunk action=%s index=-1 count=0 line=-1 source=%s\n",
             delta >= 0 ? "next" : "prev", source ? source : "");
      fflush(stdout);
      return 0;
    }
    sel = h->vc.log_index;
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
    h->vc.log_index = sel;
    {
      int row = host_vc_log_line_for_commit(h, sel);

      host_vc_ensure_line_visible(h, row);
      host_vc_scroll_sync(h, source);
      printf("info vc_hunk action=%s index=%d count=%d line=%d open_line=0 "
             "log_index=%d row=%d source=%s\n",
             delta >= 0 ? "next" : "prev", sel, count, h->vc.scroll_top, sel,
             row, source ? source : "");
    }
    fflush(stdout);
    host_vc_note_dirty(h);
    return 1;
  }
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
  else {
    int next = sel + delta;

    if (next < 0 || next >= count) {
      printf("info vc_hunk action=%s index=%d count=%d line=%d open_line=%d "
             "result=boundary source=%s\n",
             delta >= 0 ? "next" : "prev", sel, count, h->vc.scroll_top,
             h->vc.result.hunks[sel].open_line, source ? source : "");
      fflush(stdout);
      return 0;
    }
    sel = next;
  }
  h->vc.hunk_index = sel;
  line = h->vc.result.hunks[sel].line;
  open_line = h->vc.result.hunks[sel].open_line;
  h->vc.cursor_line = line;
  host_vc_ensure_line_visible(h, line);
  host_vc_scroll_sync(h, source);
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
  if (h->vc.have_result && h->vc.result.ok &&
      strcmp(h->vc.result.action, "log") == 0) {
    count = h->vc.result.n_commits;
    if (count <= 0) {
      h->vc.log_index = 0;
      printf("info vc_hunk action=select index=-1 count=0 line=-1 source=%s\n",
             source ? source : "");
      fflush(stdout);
      return 0;
    }
    if (index < 0)
      index = 0;
    if (index >= count)
      index = count - 1;
    h->vc.log_index = index;
    {
      int row = host_vc_log_line_for_commit(h, index);

      host_vc_ensure_line_visible(h, row);
      host_vc_scroll_sync(h, source);
      printf("info vc_hunk action=select index=%d count=%d line=%d "
             "open_line=0 log_index=%d row=%d source=%s\n",
             index, count, h->vc.scroll_top, index, row, source ? source : "");
    }
    fflush(stdout);
    host_vc_note_dirty(h);
    return 1;
  }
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
  h->vc.cursor_line = h->vc.result.hunks[index].line;
  host_vc_ensure_line_visible(h, h->vc.result.hunks[index].line);
  host_vc_scroll_sync(h, source);
  printf("info vc_hunk action=select index=%d count=%d line=%d open_line=%d "
         "source=%s\n",
         index, count, h->vc.scroll_top,
         h->vc.result.hunks[index].open_line, source ? source : "");
  fflush(stdout);
  host_vc_note_dirty(h);
  return 1;
}

static int host_vc_hunk_abs_path(const Host *h, const ServiceVcHunk *hk,
                                 char *out, size_t cap) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (hk && hk->path && hk->path[0]) {
    if (hk->path[0] == '/')
      snprintf(out, cap, "%s", hk->path);
    else if (r->root && r->root[0])
      snprintf(out, cap, "%s/%s", r->root, hk->path);
    else
      snprintf(out, cap, "%s", hk->path);
    return out[0] ? 1 : 0;
  }
  if (r && r->path && r->path[0]) {
    snprintf(out, cap, "%s", r->path);
    return out[0] ? 1 : 0;
  }
  return 0;
}

static int host_vc_source_line_for_cursor(const ServiceVcResult *r,
                                          int sel, int cursor) {
  const ServiceVcHunk *hk;
  int offset;
  int first;
  int i;
  int line;

  if (!r || !r->ok || sel < 0 || sel >= r->n_hunks)
    return 1;
  hk = &r->hunks[sel];
  if (cursor < 0 || cursor >= r->n_lines || cursor <= hk->line)
    return hk->open_line > 0 ? hk->open_line : 1;
  offset = -1;
  first = 1;
  for (i = cursor; i > hk->line; i--) {
    const char *text = r->lines && r->lines[i] ? r->lines[i] : "";

    if (text[0] == '-') {
      if (first)
        offset++;
    }
    else {
      offset++;
    }
    first = 0;
  }
  line = hk->new_start + offset;
  if (line < 1)
    line = 1;
  return line;
}

int host_vc_open_source(Host *h, int index, int has_index, int other,
                               const char *source) {
  const ServiceVcResult *r;
  char fields[4600];
  char esc[4300];
  char pathbuf[HOST_VC_PATH_CAP * 2 + 4];
  const char *path = NULL;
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
  if (strcmp(r->action, "log") == 0)
    return host_vc_open_selected_commit(h, has_index, index, source);
  if (strcmp(r->action, "annotate") == 0) {
    if (r->path && r->path[0]) {
      if (r->path[0] == '/')
        snprintf(pathbuf, sizeof(pathbuf), "%s", r->path);
      else if (r->root && r->root[0])
        snprintf(pathbuf, sizeof(pathbuf), "%s/%s", r->root, r->path);
      else
        snprintf(pathbuf, sizeof(pathbuf), "%s", r->path);
      path = pathbuf;
    }
    if (!path || !path[0]) {
      printf("info vc_open_source ok=0 reason=no_path action=annotate source=%s\n",
             source ? source : "");
      fflush(stdout);
      return 0;
    }
    line = h->vc.cursor_line >= 0 ? h->vc.cursor_line + 1 : 1;
    if (line < 1)
      line = 1;
    path_len = strlen(path);
    if (json_escape_string(path, esc, sizeof(esc)) != 0)
      return 0;
    if (other)
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":1,\"open_in\":\"split\"",
               esc, line);
    else
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":1", esc, line);
    send_ok = host_send_window_request(h, "open-file", fields);
    response_ok = send_ok ? service_client_last_ok(h->svc) : 0;
    printf("info vc_open_source ok=%d action=open-file kind=annotate path_len=%zu "
           "line=%d response_ok=%d source=%s\n",
           response_ok, path_len, line, response_ok, source ? source : "");
    fflush(stdout);
    h->redraw_needed = 1;
    return response_ok;
  }
  if (!host_vc_is_patch_result(r)) {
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
  if (host_vc_hunk_abs_path(h, &r->hunks[sel], pathbuf, sizeof(pathbuf)))
    path = pathbuf;
  if (!path || !path[0]) {
    printf("info vc_open_source ok=0 reason=no_path hunk_index=%d "
           "hunk_count=%d source=%s\n", sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (has_index)
    line = r->hunks[sel].open_line > 0 ? r->hunks[sel].open_line : 1;
  else
    line = host_vc_source_line_for_cursor(r, sel, h->vc.cursor_line);
  if (h->vc.cursor_line < 0)
    line = r->hunks[sel].open_line > 0 ? r->hunks[sel].open_line : 1;
  path_len = strlen(path);
  if (json_escape_string(path, esc, sizeof(esc)) != 0) {
    printf("info vc_open_source ok=0 reason=escape_failed hunk_index=%d "
           "hunk_count=%d source=%s\n", sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (other)
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":1,\"open_in\":\"split\","
             "", esc, line);
  else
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

static void host_vc_reload_target_buffer(Host *h, const char *path) {
  const ServiceView *v;
  int i;

  if (!h || !h->svc || !path || !path[0])
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (!host_entry_is_editable(e) || !e->id || !e->id[0] ||
        !e->buffer_name || strcmp(e->buffer_name, path) != 0)
      continue;
    {
      char fields[256];

      snprintf(fields, sizeof(fields), "\"view\":\"%s\"", e->id);
      (void)host_send_window_request(h, "revert-buffer", fields);
    }
    return;
  }
}

int host_vc_apply_hunk(Host *h, int reverse, const char *source) {
  const ServiceVcResult *r;
  const ServiceVcHunk *hk;
  const char *src = source ? source : "key";
  char pathbuf[HOST_VC_PATH_CAP * 2 + 4];
  char err[256];
  int sel;
  int count;
  int local;
  int i;
  int id = 0;

  if (!h || !h->svc || !host_vc_active(h))
    return 0;
  if (!h->vc.have_result || !h->vc.result.ok) {
    host_yell(h, src, "No hunk to apply");
    return 0;
  }
  r = &h->vc.result;
  if (!host_vc_is_patch_result(r) || r->n_hunks <= 0) {
    host_yell(h, src, "No hunk to apply");
    return 0;
  }
  count = r->n_hunks;
  sel = h->vc.hunk_index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  hk = &r->hunks[sel];
  if (!host_vc_hunk_abs_path(h, hk, pathbuf, sizeof(pathbuf)) ||
      !pathbuf[0]) {
    host_yell(h, src, "No hunk to apply");
    return 0;
  }
  local = 0;
  for (i = 0; i < sel; i++) {
    const char *hp = r->hunks[i].path ? r->hunks[i].path : "";
    const char *sp = hk->path ? hk->path : "";

    if (strcmp(hp, sp) == 0)
      local++;
  }
  if (reverse) {
    snprintf(h->vc.apply_source, sizeof(h->vc.apply_source), "%s", src);
  }
  else {
    snprintf(h->vc.apply_source, sizeof(h->vc.apply_source), "%s", src);
    snprintf(h->vc.apply_path, sizeof(h->vc.apply_path), "%s", pathbuf);
    h->vc.apply_hunk = local;
    h->vc.apply_old_start = hk->old_start;
    h->vc.apply_new_start = hk->new_start;
  }
  h->vc.apply_reverse = reverse ? 1 : 0;
  if (service_client_vc_apply(h->svc, &id, h->vc.apply_path, h->vc.mode,
                              h->vc.scope, h->vc.commit, h->vc.apply_hunk,
                              h->vc.apply_old_start, h->vc.apply_new_start,
                              reverse, h->vc.timeout_ms > 0
                                           ? h->vc.timeout_ms
                                           : HOST_VC_DEFAULT_TIMEOUT_MS,
                              err, sizeof(err)) != 0) {
    printf("info vc_apply_request id=- op=vc ok=0 action=apply hunk=%d "
           "reverse=%d reason=send_failed source=%s\n",
           h->vc.apply_hunk, reverse, src);
    fflush(stdout);
    host_yell(h, src, "Cannot apply hunk");
    return 0;
  }
  if (h->vc.in_flight)
    (void)host_vc_cancel_inflight(h, src);
  h->vc.in_flight = 1;
  h->vc.apply_pending = 1;
  h->vc.request_id = id;
  snprintf(h->vc.request_id_str, sizeof(h->vc.request_id_str), "v%d", id);
  printf("info vc_apply_request id=v%d op=vc ok=1 action=apply hunk=%d "
         "old_start=%d new_start=%d reverse=%d timeout_ms=%d source=%s\n",
         id, local, h->vc.apply_old_start, h->vc.apply_new_start, reverse,
         h->vc.timeout_ms > 0 ? h->vc.timeout_ms : HOST_VC_DEFAULT_TIMEOUT_MS,
         src);
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

/* ---------- Bred VC parity helpers: branch/stash/annotate/commit ---------- */

static void host_vc_shell_quote(const char *in, char *out, size_t cap) {
  size_t o = 0;
  const unsigned char *p = (const unsigned char *)(in ? in : "");

  if (!out || cap == 0)
    return;
  if (o + 1 < cap)
    out[o++] = '\'';
  while (*p && o + 6 < cap) {
    if (*p == '\'') {
      memcpy(out + o, "'\\''", 4);
      o += 4;
    }
    else if (*p == '\0') {
      break;
    }
    else {
      out[o++] = (char)*p;
    }
    p++;
  }
  if (o + 1 < cap)
    out[o++] = '\'';
  out[o] = '\0';
}

static int host_vc_shell_request(Host *h, const char *command,
                                 const char *action, const char *source) {
  char *fields;
  char *esc;
  size_t need;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !command || !command[0])
    return 0;
  need = strlen(command) * 2 + 256;
  fields = malloc(need + 128);
  esc = malloc(need);
  if (!fields || !esc) {
    free(fields);
    free(esc);
    return 0;
  }
  if (json_escape_string(command, esc, need) != 0) {
    free(fields);
    free(esc);
    return 0;
  }
  snprintf(fields, need + 128,
           "\"surface\":\"shell\",\"action\":\"run\",\"command\":\"%s\"", esc);
  ok = host_send_window_request(h, "shell-run", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info vc_shell action=%s ok=%d response_ok=%d code=%s source=%s\n",
         action ? action : "", ok, response_ok, code ? code : "",
         source ? source : "");
  fflush(stdout);
  free(fields);
  free(esc);
  h->redraw_needed = 1;
  return ok && response_ok;
}

int host_vc_status_shell(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git status", "vc_status",
                               source ? source : "command");
}

static void host_vc_commit_clear_pending(Host *h) {
  if (!h)
    return;
  h->host_vc_commit_check_pending = 0;
  h->host_vc_commit_check_id = 0;
  h->host_vc_commit_check_id_str[0] = '\0';
  h->host_vc_commit_check_source[0] = '\0';
  h->host_vc_commit_pending_message[0] = '\0';
  h->host_vc_commit_pending_source[0] = '\0';
  h->host_vc_commit_pending_files = 0;
}

static int host_vc_commit_run_shell(Host *h, const char *message,
                                    int add_untracked, const char *source) {
  char quoted[9000];
  char cmd[12000];
  const char *msg = message ? message : "";

  if (!h || !h->svc)
    return 0;
  host_vc_shell_quote(msg, quoted, sizeof(quoted));
  if (add_untracked) {
    snprintf(cmd, sizeof(cmd),
             "ROOT=$(git rev-parse --show-toplevel) || exit 1; "
             "cd \"$ROOT\" || exit 1; "
             "(git ls-files --exclude-standard --others --full-name -z | "
             "xargs -0 git add --) || exit 1; "
             "printf '%%s' %s | git commit --allow-empty-message -v -a "
             "--file=-",
             quoted);
  }
  else {
    snprintf(cmd, sizeof(cmd),
             "ROOT=$(git rev-parse --show-toplevel) || exit 1; "
             "cd \"$ROOT\" || exit 1; "
             "printf '%%s' %s | git commit --allow-empty-message -v -a "
             "--file=-",
             quoted);
  }
  return host_vc_shell_request(h, cmd, "vc_commit",
                               source && source[0] ? source : "prompt");
}

static void host_vc_commit_store_list(Host *h, const ServiceVcResult *res) {
  int total;
  int shown = 0;
  int i;
  int max_rows;

  if (!h || !res)
    return;
  host_quit_state_reset(h);
  total = res->untracked_count > 0 ? res->untracked_count : 0;
  max_rows = HOST_QUIT_LIST_MAX - 1;
  for (i = 0; i < res->n_files && shown < max_rows; i++) {
    const ServiceVcFile *f = &res->files[i];

    if (!f->untracked)
      continue;
    snprintf(h->host_quit_list[shown], sizeof(h->host_quit_list[shown]),
             "%s", f->path ? f->path : "");
    shown++;
  }
  if (total < shown)
    total = shown;
  h->host_quit_list_total = total;
  h->host_quit_list_shown = shown;
  h->host_quit_list_count = shown;
  if (total > shown && h->host_quit_list_count < HOST_QUIT_LIST_MAX) {
    snprintf(h->host_quit_list[h->host_quit_list_count],
             sizeof(h->host_quit_list[0]), "+%d more", total - shown);
    h->host_quit_list_count++;
  }
}

void host_vc_commit_add_confirm(Host *h, const char *source) {
  char msg[sizeof(h->host_vc_commit_pending_message)];
  char src[sizeof(h->host_vc_commit_pending_source)];
  int total;

  if (!h)
    return;
  snprintf(msg, sizeof(msg), "%s", h->host_vc_commit_pending_message);
  snprintf(src, sizeof(src), "%s", h->host_vc_commit_pending_source);
  total = h->host_vc_commit_pending_files;
  host_vc_commit_clear_pending(h);
  printf("info vc_commit_add action=submit choice=yes files=%d source=%s\n",
         total, source ? source : "prompt");
  fflush(stdout);
  (void)host_vc_commit_run_shell(h, msg, 1,
                                 src[0] ? src : (source ? source : "prompt"));
}

int host_vc_commit_add_cancel(Host *h, const char *source) {
  int total;

  if (!h)
    return 0;
  total = h->host_vc_commit_pending_files;
  host_vc_commit_clear_pending(h);
  printf("info vc_commit_add action=cancel choice=no files=%d source=%s "
         "no_mutation=1\n", total, source ? source : "prompt");
  fflush(stdout);
  return 1;
}

static void host_vc_commit_preflight_result(Host *h,
                                            const ServiceVcResult *res,
                                            const char *source) {
  char msg[sizeof(h->host_vc_commit_pending_message)];
  char src[sizeof(h->host_vc_commit_pending_source)];
  int untracked = 0;
  int i;

  if (!h || !res)
    return;
  snprintf(msg, sizeof(msg), "%s", h->host_vc_commit_pending_message);
  snprintf(src, sizeof(src), "%s", h->host_vc_commit_pending_source);
  if (!res->ok) {
    printf("info vc_commit_check ok=0 action=status code=%s source=%s\n",
           res->code[0] ? res->code : "error", source ? source : "poll");
    fflush(stdout);
    host_vc_commit_clear_pending(h);
    host_yell(h, src[0] ? src : "prompt", "VC: commit check failed");
    return;
  }
  for (i = 0; i < res->n_files; i++)
    if (res->files[i].untracked)
      untracked++;
  if (untracked <= 0) {
    printf("info vc_commit_check ok=1 action=status untracked=0 shown=0 "
           "truncated=%d source=%s\n", res->truncated ? 1 : 0,
           source ? source : "poll");
    fflush(stdout);
    host_vc_commit_clear_pending(h);
    (void)host_vc_commit_run_shell(h, msg, 0,
                                   src[0] ? src : "prompt");
    return;
  }
  /* Keep the pending message across the confirm prompt; list rows are stored
   * in the shared bounded confirm-list storage. */
  h->host_vc_commit_check_pending = 0;
  h->host_vc_commit_check_id = 0;
  h->host_vc_commit_check_id_str[0] = '\0';
  snprintf(h->host_vc_commit_pending_source,
           sizeof(h->host_vc_commit_pending_source), "%s",
           src[0] ? src : "prompt");
  h->host_vc_commit_pending_files = res->untracked_count > untracked
                                        ? res->untracked_count : untracked;
  host_prompt_open(h, "vc-commit-add-confirm", "", "", "", "");
  host_vc_commit_store_list(h, res);
  if (h->host_quit_list_total > h->host_vc_commit_pending_files)
    h->host_vc_commit_pending_files = h->host_quit_list_total;
  printf("info vc_commit_check ok=1 action=status untracked=%d shown=%d "
         "truncated=%d source=%s\n", h->host_vc_commit_pending_files,
         h->host_quit_list_shown,
         (h->host_vc_commit_pending_files > h->host_quit_list_shown ||
          res->truncated) ? 1 : 0,
         source ? source : "poll");
  fflush(stdout);
  h->redraw_needed = 1;
}

static int host_vc_list_move(Host *h, int delta, const char *source) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int line;

  if (!h || !host_vc_active(h) || !r || !r->ok ||
      !host_vc_is_lines_result(r) || r->n_lines <= 0)
    return 0;
  line = h->vc.cursor_line + delta;
  if (line < 0)
    line = 0;
  if (line >= r->n_lines)
    line = r->n_lines - 1;
  if (line == h->vc.cursor_line)
    return 0;
  h->vc.cursor_line = line;
  host_vc_ensure_line_visible(h, line);
  host_vc_scroll_sync(h, source && source[0] ? source : "key");
  printf("info vc_cursor action=%s line=%d line_count=%d source=%s\n",
         delta >= 0 ? "down" : "up", h->vc.cursor_line, r->n_lines,
         source ? source : "key");
  fflush(stdout);
  host_vc_note_dirty(h);
  return 1;
}

static const char *host_vc_selected_line(Host *h) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;

  if (!r || !r->ok || !r->lines || r->n_lines <= 0)
    return NULL;
  i = h->vc.cursor_line;
  if (i < 0)
    i = 0;
  if (i >= r->n_lines)
    i = r->n_lines - 1;
  return r->lines[i] ? r->lines[i] : "";
}

static int host_vc_stash_ref_selected(Host *h, char *out, size_t cap) {
  const char *line = host_vc_selected_line(h);
  const char *p;
  int n = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!line)
    return 0;
  while (*line == ' ' || *line == '\t')
    line++;
  if (strncmp(line, "stash@{", 7) != 0)
    return 0;
  p = line + 7;
  while (*p >= '0' && *p <= '9' && n < 4) {
    out[n++] = *p++;
  }
  if (n == 0 || *p != '}')
    return 0;
  out[n] = '\0';
  {
    char tmp[32];

    snprintf(tmp, sizeof(tmp), "stash@{%s}", out);
    if (strlen(tmp) >= cap)
      return 0;
    snprintf(out, cap, "%s", tmp);
  }
  return 1;
}

static int host_vc_branch_name_selected(Host *h, char *out, size_t cap,
                                        int *is_current) {
  const char *line = host_vc_selected_line(h);
  const char *p;
  size_t n = 0;
  int cur = 0;

  if (out && cap)
    out[0] = '\0';
  if (is_current)
    *is_current = 0;
  if (!line || !out || cap == 0)
    return 0;
  while (*line == ' ' || *line == '\t')
    line++;
  if (*line == '*') {
    cur = 1;
    line++;
  }
  while (*line == ' ' || *line == '\t')
    line++;
  p = line;
  if (strncmp(p, "remotes/", 8) == 0) {
    const char *slash;

    p += 8;
    slash = strchr(p, '/');
    if (slash)
      p = slash + 1;
  }
  while (*p && !(*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') &&
         n + 1 < cap) {
    unsigned char c = (unsigned char)*p;

    if (c < 0x20 || c == 0x7f)
      return 0;
    out[n++] = (char)c;
    p++;
  }
  out[n] = '\0';
  if (n == 0)
    return 0;
  if (is_current)
    *is_current = cur;
  return 1;
}

static int host_vc_annotate_show_selected(Host *h, const char *source) {
  const char *line = host_vc_selected_line(h);
  char hash[16];
  size_t n = 0;

  if (!line)
    return 0;
  while (*line == ' ' && n == 0)
    line++;
  while (n < 8 && ((line[n] >= '0' && line[n] <= '9') ||
                   (line[n] >= 'a' && line[n] <= 'f') ||
                   (line[n] >= 'A' && line[n] <= 'F')))
    n++;
  if (n < 7)
    return 0;
  memcpy(hash, line, n);
  hash[n] = '\0';
  return host_vc_start_ex(h, "show", h->vc.path, "", "commit", hash, -1, 0,
                          source && source[0] ? source : "key");
}

static int host_vc_select_line_matching(Host *h, const char *name,
                                        const char *source) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;

  if (!r || !r->ok || !host_vc_is_lines_result(r))
    return 0;
  for (i = 0; i < r->n_lines; i++) {
    const char *ln = r->lines && r->lines[i] ? r->lines[i] : "";
    const char *p = ln;
    size_t n;

    while (*p == ' ' || *p == '\t')
      p++;
    if (*p == '*') {
      p++;
      while (*p == ' ' || *p == '\t')
        p++;
    }
    n = strlen(name);
    if (strncmp(p, name, n) == 0 &&
        (p[n] == '\0' || p[n] == ' ' || p[n] == '\t')) {
      h->vc.cursor_line = i;
      host_vc_ensure_line_visible(h, i);
      host_vc_scroll_sync(h, source ? source : "key");
      printf("info vc_select_line action=match line=%d count=%d source=%s\n",
             i, r->n_lines, source ? source : "key");
      fflush(stdout);
      host_vc_note_dirty(h);
      return 1;
    }
  }
  return 0;
}

int host_vc_request_annotate(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_ex(h, "annotate", has_target ? target : "", "", "", "",
                          -1, 0, source && source[0] ? source : "command");
}

int host_vc_request_branch(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_ex(h, "branch", has_target ? target : "", "", "", "",
                          -1, 0, source && source[0] ? source : "command");
}

int host_vc_request_stash(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_ex(h, "stash", has_target ? target : "", "", "", "",
                          -1, 0, source && source[0] ? source : "command");
}

int host_vc_branch_add_prompt(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  host_prompt_open(h, "shell", "", "", "", "git checkout -b ");
  printf("info vc_branch action=add_prompt source=%s\n",
         source ? source : "command");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_vc_branch_select_main(Host *h, const char *source) {
  if (!host_vc_select_line_matching(h, "main", source))
    return host_vc_select_line_matching(h, "master", source);
  return 1;
}

int host_vc_branch_select_current(Host *h, const char *source) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;

  if (!r || !r->ok || !host_vc_is_lines_result(r))
    return 0;
  for (i = 0; i < r->n_lines; i++) {
    const char *ln = r->lines && r->lines[i] ? r->lines[i] : "";

    if (ln[0] == '*') {
      h->vc.cursor_line = i;
      host_vc_ensure_line_visible(h, i);
      host_vc_scroll_sync(h, source ? source : "key");
      host_vc_note_dirty(h);
      return 1;
    }
  }
  host_yell(h, source ? source : "key", "Missing");
  return 0;
}

int host_vc_branch_switch_selected(Host *h, const char *source) {
  char branch[512];
  char q[2048];
  char cmd[2300];
  int current = 0;

  if (!h || !h->svc || !host_vc_active(h) ||
      strcmp(h->vc.result.action, "branch") != 0) {
    host_yell(h, source ? source : "key", "VC: no branch view");
    return 0;
  }
  if (!host_vc_branch_name_selected(h, branch, sizeof(branch), &current)) {
    host_yell(h, source ? source : "key", "Empty line");
    return 0;
  }
  if (current) {
    (void)host_service_parent_action(h);
    return 1;
  }
  host_vc_shell_quote(branch, q, sizeof(q));
  snprintf(cmd, sizeof(cmd), "git switch %s", q);
  return host_vc_shell_request(h, cmd, "vc_branch_switch",
                               source ? source : "key");
}

int host_vc_branch_update(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git fetch --all --tags --prune",
                               "vc_branch_update",
                               source ? source : "command");
}

int host_vc_main(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(
      h,
      "if git branch --list main | grep -q .; then git switch main; "
      "else git switch master; fi",
      "vc_main", source ? source : "command");
}

int host_vc_pull(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git-pull-with-name", "vc_pull",
                               source ? source : "command");
}

int host_vc_stash_all(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git stash --include-untracked",
                               "vc_stash", source ? source : "command");
}

int host_vc_stash_pop(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git stash pop", "vc_stash_pop",
                               source ? source : "command");
}

int host_vc_stash_apply_top(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(
      h, "git stash apply; git reset HEAD; echo done.", "vc_stash_apply",
      source ? source : "command");
}

int host_vc_stash_drop_top(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git stash drop; echo done.",
                               "vc_stash_drop",
                               source ? source : "command");
}

int host_vc_stash_open_selected(Host *h, const char *source) {
  char ref[32];

  if (!h || !h->svc || !host_vc_active(h) ||
      strcmp(h->vc.result.action, "stash") != 0) {
    host_yell(h, source ? source : "key", "VC: no stash view");
    return 0;
  }
  if (!host_vc_stash_ref_selected(h, ref, sizeof(ref))) {
    host_yell(h, source ? source : "key", "Missing stash");
    return 0;
  }
  return host_vc_start_ex(h, "show", h->vc.path, "", "commit", ref, -1, 0,
                          source ? source : "key");
}

int host_vc_stash_apply_selected(Host *h, const char *source) {
  char ref[32];
  char cmd[128];

  if (!h || !h->svc || !host_vc_active(h) ||
      strcmp(h->vc.result.action, "stash") != 0) {
    host_yell(h, source ? source : "key", "VC: no stash view");
    return 0;
  }
  if (!host_vc_stash_ref_selected(h, ref, sizeof(ref))) {
    host_yell(h, source ? source : "key", "Missing stash");
    return 0;
  }
  snprintf(cmd, sizeof(cmd), "git stash apply %s; git reset HEAD; echo done.",
           ref);
  return host_vc_shell_request(h, cmd, "vc_stash_apply",
                               source ? source : "key");
}

int host_vc_stash_drop_selected(Host *h, const char *source) {
  char ref[32];
  char cmd[128];

  if (!h || !h->svc || !host_vc_active(h) ||
      strcmp(h->vc.result.action, "stash") != 0) {
    host_yell(h, source ? source : "key", "VC: no stash view");
    return 0;
  }
  if (!host_vc_stash_ref_selected(h, ref, sizeof(ref))) {
    host_yell(h, source ? source : "key", "Missing stash");
    return 0;
  }
  snprintf(cmd, sizeof(cmd), "git stash drop %s; echo done.", ref);
  return host_vc_shell_request(h, cmd, "vc_stash_drop",
                               source ? source : "key");
}

void host_vc_open_commit_prompt(Host *h, const char *source) {
  if (!h || !h->svc)
    return;
  host_prompt_open(h, "vc-commit", "", "", "", "");
  printf("info vc_commit_prompt active=1 source=%s\n",
         source ? source : "command");
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_vc_submit_commit(Host *h, const char *message, const char *source) {
  char path[HOST_VC_PATH_CAP];
  char err[256];
  int has_path;
  int id = 0;
  int timeout_ms;
  const char *src = source && source[0] ? source : "prompt";

  if (!h || !h->svc)
    return 0;
  snprintf(h->host_vc_commit_pending_message,
           sizeof(h->host_vc_commit_pending_message), "%s",
           message ? message : "");
  snprintf(h->host_vc_commit_pending_source,
           sizeof(h->host_vc_commit_pending_source), "%s", src);
  has_path = host_vc_active_target_path(h, path, sizeof(path));
  timeout_ms = h->vc.timeout_ms >= 1 ? h->vc.timeout_ms
                                     : HOST_VC_DEFAULT_TIMEOUT_MS;
  if (timeout_ms > HOST_VC_MAX_TIMEOUT_MS)
    timeout_ms = HOST_VC_MAX_TIMEOUT_MS;
  err[0] = '\0';
  if (service_client_vc_ext2(h->svc, &id, "status",
                             has_path ? path : "", "", NULL, NULL, -1, 0,
                             timeout_ms, NULL, NULL, NULL, err,
                             sizeof(err)) != 0) {
    printf("info vc_commit_check_request id=- op=vc ok=0 action=status "
           "reason=send_failed source=%s\n", src);
    fflush(stdout);
    host_vc_commit_clear_pending(h);
    return 0;
  }
  h->host_vc_commit_check_pending = 1;
  h->host_vc_commit_check_id = id;
  snprintf(h->host_vc_commit_check_id_str,
           sizeof(h->host_vc_commit_check_id_str), "v%d", id);
  snprintf(h->host_vc_commit_check_source,
           sizeof(h->host_vc_commit_check_source), "%s", src);
  printf("info vc_commit_check_request id=%s op=vc ok=1 action=status "
         "has_path=%d source=%s\n",
         h->host_vc_commit_check_id_str, has_path, src);
  fflush(stdout);
  return 1;
}

void host_vc_open_reset_prompt(Host *h, const char *source) {
  if (!h || !h->svc)
    return;
  host_prompt_open(h, "vc-reset-confirm", "", "", "", "");
  printf("info vc_reset_prompt active=1 source=%s\n",
         source ? source : "command");
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_vc_reset_confirm(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  return host_vc_shell_request(h, "git reset HEAD~1", "vc_reset",
                               source ? source : "prompt");
}

int host_vc_show_head(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;
  int ok;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  ok = host_vc_start_ex(h, "show", has_target ? target : "", "", "commit",
                        "HEAD", -1, 0, source ? source : "command");
  if (ok) {
    h->vc.equal_mode = HOST_VC_EQUAL_HEADNUM;
    h->vc.equal_num = 0;
    h->vc.equal_hash[0] = '\0';
    h->vc.equal_log_count = 0;
    h->vc.equal_log_index = -1;
  }
  return ok;
}

static const ServiceVcWebRow *host_vc_selected_web_row(Host *h) {
  const ServiceVcResult *r = h ? &h->vc.result : NULL;
  int i;

  if (!r || !r->ok || !r->web_rows || r->n_web_rows <= 0)
    return NULL;
  i = h->vc.cursor_line;
  if (i < 0)
    i = 0;
  if (i >= r->n_web_rows)
    i = r->n_web_rows - 1;
  return &r->web_rows[i];
}

static int host_vc_gh_all_arg(const Host *h) {
  if (!h)
    return -1;
  if (h->vc.hub_all_override == 1)
    return 1;
  if (h->vc.hub_all_override == 2)
    return 0;
  return -1;
}

static int host_vc_request_hub_ex(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_gh_impl(h, "hub", has_target ? target : "", "", 0,
                               "", "", "", host_vc_gh_all_arg(h),
                               source ? source : "command");
}

int host_vc_request_hub(Host *h, const char *source) {
  return host_vc_request_hub_ex(h, source);
}

int host_vc_request_hub_json(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_gh_impl(h, "hub-json", has_target ? target : "", "", 0,
                               "", "", "", host_vc_gh_all_arg(h),
                               source ? source : "command");
}

int host_vc_request_prs(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_gh_impl(h, "prs", has_target ? target : "", "", 0,
                               "", "", "", -1,
                               source ? source : "command");
}

int host_vc_request_prs_json(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_gh_impl(h, "prs-json", has_target ? target : "", "", 0,
                               "", "", "", -1,
                               source ? source : "command");
}

int host_vc_hub_selected_action(Host *h, const char *action,
                                const char *source) {
  const ServiceVcWebRow *row;
  const char *src = source ? source : "key";

  if (!h || !h->svc || !host_vc_active(h) || !action)
    return 0;
  if (strcmp(action, "toggle-hidden") == 0) {
    h->vc.hub_all_override = h->vc.hub_all_override == 2 ? 1 : 2;
    printf("info vc_hub action=toggle_hidden all=%d source=%s\n",
           h->vc.hub_all_override == 1 ? 1 : 0, src);
    fflush(stdout);
    return host_vc_request_hub_ex(h, src);
  }
  if (strcmp(action, "refresh") == 0 ||
      strcmp(action, "refresh-full") == 0)
    return host_vc_request_hub_ex(h, src);
  row = host_vc_selected_web_row(h);
  if (!row) {
    host_yell(h, src, "No row selected");
    return 0;
  }
  if (strcmp(action, "show") == 0) {
    if (!row->owner_repo || !row->owner_repo[0]) {
      host_yell(h, src, "Missing ownerRepo");
      return 0;
    }
    if (strcmp(row->type, "PullRequest") == 0 && row->pr_num > 0) {
      return host_vc_start_gh_impl(h, "pr-show", h->vc.path, row->owner_repo,
                                   row->pr_num, "", "", "", -1, src);
    }
    if (strcmp(row->type, "Release") == 0 && row->tag && row->tag[0]) {
      return host_vc_start_gh_impl(h, "release-show", h->vc.path,
                                   row->owner_repo, 0, "", row->tag, "", -1,
                                   src);
    }
    if ((strcmp(row->type, "Issue") == 0 ||
         strcmp(row->type, "Discussion") == 0) && row->issue_num > 0) {
      return host_vc_start_gh_impl(
          h, strcmp(row->type, "Issue") == 0 ? "issue-show"
                                             : "discussion-show",
          h->vc.path, row->owner_repo, row->issue_num, "", "", "", -1, src);
    }
    host_yell(h, src, "Missing handling for type");
    return 0;
  }
  if (strcmp(action, "equal") == 0) {
    if (strcmp(row->type, "PullRequest") != 0) {
      host_yell(h, src, "This is for PR notifications");
      return 0;
    }
    if (!row->owner_repo || !row->owner_repo[0] || row->pr_num <= 0) {
      host_yell(h, src, "Missing ownerRepo or prNum");
      return 0;
    }
    return host_vc_start_gh_impl(h, "pr-diff", h->vc.path, row->owner_repo,
                                 row->pr_num, "", "", "", -1, src);
  }
  if (strcmp(action, "branch") == 0) {
    if (strcmp(row->type, "PullRequest") != 0) {
      host_yell(h, src, "This command is for PR notifications");
      return 0;
    }
    if (!row->branch || !row->branch[0]) {
      host_yell(h, src, "Branch missing");
      return 0;
    }
    if (!row->owner_repo || !row->owner_repo[0]) {
      host_yell(h, src, "Missing ownerRepo");
      return 0;
    }
    return host_vc_start_gh_impl(h, "pr-branch", h->vc.path, row->owner_repo,
                                 0, row->branch, "", "", -1, src);
  }
  if (strcmp(action, "json") == 0) {
    if (!row->id || !row->id[0]) {
      host_yell(h, src, "Missing thread ID");
      return 0;
    }
    return host_vc_start_gh_impl(h, "hub-thread-json", h->vc.path, "", 0,
                                 "", "", row->id, -1, src);
  }
  if (strcmp(action, "json-pr") == 0) {
    if (strcmp(row->type, "PullRequest") != 0) {
      host_yell(h, src, "This is for PR notifications");
      return 0;
    }
    if (!row->owner_repo || !row->owner_repo[0] || row->pr_num <= 0) {
      host_yell(h, src, "Missing ownerRepo or prNum");
      return 0;
    }
    return host_vc_start_gh_impl(h, "hub-pr-json", h->vc.path,
                                 row->owner_repo, row->pr_num, "", "", "", -1,
                                 src);
  }
  if (strcmp(action, "mark-read") == 0) {
    if (!row->id || !row->id[0]) {
      host_yell(h, src, "Missing thread ID");
      return 0;
    }
    h->vc.mark_refresh_pending = 1;
    return host_vc_start_gh_impl(h, "hub-mark-read", h->vc.path, "", 0, "", "",
                                 row->id, -1, src);
  }
  if (strcmp(action, "open") == 0) {
    int ok;

    if (!row->url || !row->url[0]) {
      host_yell(h, src, "Missing URL");
      return 0;
    }
    ok = host_markdown_open_external_url(row->url) == 0;
    printf("info vc_hub action=open_external ok=%d source=%s\n", ok, src);
    fflush(stdout);
    if (!ok)
      host_yell(h, src, "Cannot open URL");
    return ok;
  }
  host_yell(h, src, "Unknown hub action");
  return 0;
}

int host_vc_prs_selected_action(Host *h, const char *action,
                                const char *source) {
  const ServiceVcWebRow *row;
  const char *src = source ? source : "key";

  if (!h || !h->svc || !host_vc_active(h) || !action)
    return 0;
  if (strcmp(action, "refresh") == 0)
    return host_vc_request_prs(h, src);
  if (strcmp(action, "json") == 0)
    return host_vc_request_prs_json(h, src);
  row = host_vc_selected_web_row(h);
  if (!row) {
    host_yell(h, src, "No row selected");
    return 0;
  }
  if (strcmp(action, "show") == 0) {
    if (!row->owner_repo || !row->owner_repo[0] || row->number <= 0) {
      host_yell(h, src, "Missing ownerRepo or num");
      return 0;
    }
    return host_vc_start_gh_impl(h, "pr-show", h->vc.path, row->owner_repo,
                                 row->number, "", "", "", -1, src);
  }
  if (strcmp(action, "equal") == 0) {
    if (!row->owner_repo || !row->owner_repo[0] || row->number <= 0) {
      host_yell(h, src, "Missing ownerRepo or num");
      return 0;
    }
    return host_vc_start_gh_impl(h, "pr-diff", h->vc.path, row->owner_repo,
                                 row->number, "", "", "", -1, src);
  }
  if (strcmp(action, "branch") == 0) {
    if (!row->owner_repo || !row->owner_repo[0]) {
      host_yell(h, src, "Missing ownerRepo");
      return 0;
    }
    if (!row->branch || !row->branch[0]) {
      host_yell(h, src, "Branch missing");
      return 0;
    }
    return host_vc_start_gh_impl(h, "pr-branch", h->vc.path, row->owner_repo,
                                 0, row->branch, "", "", -1, src);
  }
  if (strcmp(action, "open") == 0) {
    int ok;

    if (!row->url || !row->url[0]) {
      host_yell(h, src, "Missing URL");
      return 0;
    }
    ok = host_markdown_open_external_url(row->url) == 0;
    printf("info vc_prs action=open_external ok=%d source=%s\n", ok, src);
    fflush(stdout);
    if (!ok)
      host_yell(h, src, "Cannot open URL");
    return ok;
  }
  host_yell(h, src, "Unknown PR action");
  return 0;
}

int host_vc_hub_key(Host *h, const char *seq) {
  if (!h || !host_vc_active(h) || !seq || !h->vc.have_result ||
      !h->vc.result.ok || strcmp(h->vc.result.action, "hub") != 0)
    return 0;
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "n") == 0) {
    (void)host_vc_list_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "p") == 0) {
    (void)host_vc_list_move(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_vc_hub_selected_action(h, "show", "key");
    return 1;
  }
  if (strcmp(seq, "=") == 0) {
    (void)host_vc_hub_selected_action(h, "equal", "key");
    return 1;
  }
  if (strcmp(seq, "b") == 0) {
    (void)host_vc_hub_selected_action(h, "branch", "key");
    return 1;
  }
  if (strcmp(seq, "d") == 0) {
    const ServiceVcWebRow *row = host_vc_selected_web_row(h);

    if (!row || !row->id || !row->id[0]) {
      host_yell(h, "key", "Missing thread ID");
      return 1;
    }
    host_prompt_open(h, "vc-hub-done-confirm", row->id, "", "", "");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_vc_hub_selected_action(h, "refresh", "key");
    return 1;
  }
  if (strcmp(seq, "G") == 0) {
    (void)host_vc_hub_selected_action(h, "refresh-full", "key");
    return 1;
  }
  if (strcmp(seq, "h") == 0) {
    (void)host_vc_hub_selected_action(h, "toggle-hidden", "key");
    return 1;
  }
  if (strcmp(seq, "j") == 0) {
    (void)host_vc_hub_selected_action(h, "json", "key");
    return 1;
  }
  if (strcmp(seq, "J") == 0) {
    (void)host_vc_request_hub_json(h, "key");
    return 1;
  }
  if (strcmp(seq, "P") == 0) {
    (void)host_vc_hub_selected_action(h, "json-pr", "key");
    return 1;
  }
  if (strcmp(seq, "r") == 0) {
    (void)host_vc_hub_selected_action(h, "mark-read", "key");
    return 1;
  }
  if (strcmp(seq, "w") == 0) {
    (void)host_vc_hub_selected_action(h, "open", "key");
    return 1;
  }
  return 0;
}

int host_vc_prs_key(Host *h, const char *seq) {
  if (!h || !host_vc_active(h) || !seq || !h->vc.have_result ||
      !h->vc.result.ok || strcmp(h->vc.result.action, "prs") != 0)
    return 0;
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    (void)host_vc_list_move(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    (void)host_vc_list_move(h, -1, "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    (void)host_vc_prs_selected_action(h, "show", "key");
    return 1;
  }
  if (strcmp(seq, "=") == 0) {
    (void)host_vc_prs_selected_action(h, "equal", "key");
    return 1;
  }
  if (strcmp(seq, "b") == 0) {
    (void)host_vc_prs_selected_action(h, "branch", "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_vc_prs_selected_action(h, "refresh", "key");
    return 1;
  }
  if (strcmp(seq, "J") == 0) {
    (void)host_vc_prs_selected_action(h, "json", "key");
    return 1;
  }
  if (strcmp(seq, "w") == 0) {
    (void)host_vc_prs_selected_action(h, "open", "key");
    return 1;
  }
  return 0;
}

int host_vc_review_start(Host *h, const char *source) {
  char target[HOST_VC_PATH_CAP];
  int has_target;

  if (!h || !h->svc)
    return 0;
  h->vc.gh_owner[0] = '\0';
  h->vc.gh_branch[0] = '\0';
  h->vc.gh_number = 0;
  h->vc.review_stage = 1;
  has_target = host_vc_active_target_path(h, target, sizeof(target));
  return host_vc_start_gh_impl(h, "review-info", has_target ? target : "", "",
                               0, "", "", "", -1,
                               source ? source : "command");
}

int host_vc_review_submit_pr(Host *h, const char *pr_text, const char *source) {
  const char *p = pr_text ? pr_text : "";
  char *end = NULL;
  long n;
  const char *src = source ? source : "prompt";

  while (*p == ' ' || *p == '\t')
    p++;
  if (!*p) {
    host_yell(h, src, "Need a PR num");
    return 0;
  }
  n = strtol(p, &end, 10);
  while (end && (*end == ' ' || *end == '\t' || *end == '\r' ||
                 *end == '\n'))
    end++;
  if (!end || *end != '\0' || n < 1 || n > 1000000000L) {
    host_yell(h, src, "Need a PR num");
    return 0;
  }
  if (!h->vc.gh_owner[0] || !h->vc.gh_branch[0]) {
    host_yell(h, src, "Failed to parse owner/repo from remote");
    return 0;
  }
  h->vc.review_stage = 2;
  return host_vc_start_gh_impl(h, "review-prepare", h->vc.path,
                               h->vc.gh_owner, (int)n, h->vc.gh_branch, "",
                               "", -1, src);
}

int host_vc_hub_mark_done(Host *h, const char *thread_id, const char *source) {
  if (!h || !h->svc || !thread_id || !thread_id[0])
    return 0;
  h->vc.mark_refresh_pending = 1;
  return host_vc_start_gh_impl(h, "hub-mark-done", h->vc.path, "", 0, "", "",
                               thread_id, -1,
                               source ? source : "prompt");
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
         "timeout_ms=%d code=%s scope=%s commit_short=%s source=%s\n",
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
         h->vc.have_result && r->scope[0] ? r->scope : "",
         h->vc.have_result && r->commit_short ? r->commit_short : "",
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

static HostColor host_vc_log_color(const HostPalette *pal, const char *kind) {
  if (!pal)
    return (HostColor){ 0, 0, 0 };
  if (!kind || !kind[0])
    return pal->text_primary;
  if (strcmp(kind, "commit-hash") == 0 || strcmp(kind, "oneline") == 0)
    return pal->syntax[SYN_COMMENT];
  if (strcmp(kind, "refs") == 0)
    return pal->syntax[SYN_CONSTANT];
  if (strcmp(kind, "author") == 0)
    return pal->syntax[SYN_TYPE];
  if (strcmp(kind, "date") == 0)
    return pal->syntax[SYN_KEYWORD];
  if (strcmp(kind, "subject") == 0)
    return pal->text_emph;
  if (strcmp(kind, "body") == 0)
    return pal->text_primary;
  if (strcmp(kind, "truncated") == 0)
    return pal->text_dim;
  return pal->text_primary;
}

static void host_vc_draw_log_line(Host *h, ShmBuffer *b,
                                  const ServiceVcLogLine *ll, double x,
                                  double baseline, int x0, int y0, int x1,
                                  int y1, const HostPalette *pal, int row_y,
                                  int row_h, int selected) {
  char kindbuf[24];
  const char *kind;
  const char *text;

  if (!ll)
    return;
  snprintf(kindbuf, sizeof(kindbuf), "%s", ll->kind);
  kind = kindbuf;
  text = ll->text ? ll->text : "";
  if (selected)
    buf_fill_color(b, x0, row_y, x1, row_y + row_h,
                   pal->overlay_selected_bg);
  if (strcmp(kind, "blank") == 0 || strcmp(kind, "separator") == 0)
    return;
  if (strcmp(kind, "oneline") == 0) {
    const char *sp = strchr(text, ' ');
    double cell = h && h->cell_w > 0.0 ? h->cell_w : 0.0;

    if (sp && cell > 0.0) {
      size_t n = (size_t)(sp - text);

      draw_text_run(h, b, text, n, x, baseline, x0, y0, x1, y1,
                    pal->syntax[SYN_COMMENT], 0);
      draw_text_run(h, b, sp, strlen(sp), x + (double)n * cell, baseline, x0,
                    y0, x1, y1, pal->text_primary, 0);
    }
    else {
      draw_text_run(h, b, text, strlen(text), x, baseline, x0, y0, x1, y1,
                    host_vc_log_color(pal, kind), 0);
    }
    return;
  }
  if (strcmp(kind, "commit-hash") == 0 && strncmp(text, "commit ", 7) == 0) {
    double cell = h && h->cell_w > 0.0 ? h->cell_w : 0.0;

    if (cell > 0.0) {
      draw_text_run(h, b, "commit ", 7, x, baseline, x0, y0, x1, y1,
                    pal->text_dim, 0);
      draw_text_run(h, b, text + 7, strlen(text + 7), x + 7.0 * cell, baseline,
                    x0, y0, x1, y1, pal->syntax[SYN_COMMENT], 0);
      return;
    }
  }
  draw_text_run(h, b, text, strlen(text), x, baseline, x0, y0, x1, y1,
                host_vc_log_color(pal, kind), 0);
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

static void host_vc_draw_list_line(Host *h, ShmBuffer *b, const char *text,
                                   const char *kind, double x, double baseline,
                                   int x0, int y0, int x1, int y1,
                                   const HostPalette *pal, int row_y, int row_h,
                                   int selected) {
  char buf[4096];
  HostColor fg = pal->text_primary;
  const char *t = text ? text : "";

  if (selected)
    buf_fill_color(b, x0, row_y, x1, row_y + row_h, pal->overlay_selected_bg);
  if (kind && strcmp(kind, "annotate") == 0) {
    const char *sp = strchr(t, ' ');

    if (sp && sp > t) {
      double cell = h && h->cell_w > 0.0 ? h->cell_w : 0.0;

      draw_text_run(h, b, t, (size_t)(sp - t), x, baseline, x0, y0, x1, y1,
                    pal->syntax[SYN_COMMENT], 0);
      if (cell > 0.0)
        draw_text_run(h, b, sp, strlen(sp), x + (double)(sp - t) * cell,
                      baseline, x0, y0, x1, y1, pal->text_primary, 0);
      return;
    }
  }
  if (kind && strcmp(kind, "branch-current") == 0)
    fg = pal->syntax[SYN_TYPE];
  else if (kind && strcmp(kind, "branch-remote") == 0)
    fg = pal->text_dim;
  else if (kind && strcmp(kind, "stash") == 0)
    fg = pal->syntax[SYN_CONSTANT];
  else if (kind && strcmp(kind, "meta") == 0)
    fg = pal->text_dim;
  snprintf(buf, sizeof(buf), "%s", t);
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
  /* The status/title text lives only in the pane modeline; content has no
   * duplicate title row. Body starts at row 0 (+ footer when tall enough). */
  page_rows = total_rows >= 3 ? total_rows - 1 : total_rows;
  if (page_rows < 1)
    page_rows = 1;
  row = 0;
  if (h->vc.have_result && r->ok) {
    int i;

    for (i = h->vc.scroll_top; i < h->vc.scroll_top + page_rows; i++) {
      int row_y = content_y0 + row * row_h;
      double baseline = (double)row_y + (double)h->ascent_px;
      char text[2048];
      char extra[256];

      text[0] = '\0';
      extra[0] = '\0';
      if (host_vc_is_patch_result(r)) {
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
                          h->vc.cursor_line >= 0 &&
                              i == h->vc.cursor_line);
      }
      else if (host_vc_is_lines_result(r)) {
        if (r->n_lines <= 0) {
          if (i == 0) {
            const char *empty = strcmp(r->action, "branch") == 0
                                    ? "(no branches)"
                                    : (strcmp(r->action, "stash") == 0
                                           ? "(no stashes)"
                                           : "(empty)");
            host_vc_draw_line(h, b, empty, "meta", "",
                              (double)(x0 + 6 * s), baseline, x0, content_y0,
                              x1, content_bottom, pal, row_y, row_h, 0);
          }
        }
        else {
          const char *kind;

          if (i < 0 || i >= r->n_lines)
            break;
          snprintf(text, sizeof(text), "%s",
                   r->lines && r->lines[i] ? r->lines[i] : "");
          kind = r->line_kinds && r->line_kinds[i]
                     ? r->line_kinds[i] : "";
          host_vc_draw_list_line(h, b, text, kind, (double)(x0 + 6 * s),
                                 baseline, x0, content_y0, x1, content_bottom,
                                 pal, row_y, row_h,
                                 h->vc.cursor_line >= 0 &&
                                     i == h->vc.cursor_line);
        }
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
        if (r->n_log_lines > 0) {
          if (i >= 0 && i < r->n_log_lines) {
            const ServiceVcLogLine *ll = &r->log_lines[i];
            int selected = ll->commit >= 0 && ll->commit == h->vc.log_index;

            host_vc_draw_log_line(h, b, ll, (double)(x0 + 6 * s), baseline,
                                  x0, content_y0, x1, content_bottom, pal,
                                  row_y, row_h, selected);
          }
        }
        else if (r->n_commits <= 0) {
          if (i == 0)
            host_vc_draw_line(h, b, r->no_head ? "(no commits yet)"
                                               : "(no commits)",
                              "meta", "", (double)(x0 + 6 * s), baseline,
                              x0, content_y0, x1, content_bottom, pal, row_y,
                              row_h, 0);
        }
        else if (i >= 0 && i < r->n_commits) {
          const ServiceVcCommit *cm = &r->commits[i];
          ServiceVcLogLine ll;

          memset(&ll, 0, sizeof(ll));
          snprintf(ll.kind, sizeof(ll.kind), "%s",
                   host_vc_log_is_one_line(h, r) ? "oneline" : "commit-hash");
          snprintf(text, sizeof(text), "%s %s %s  %s",
                   host_vc_log_is_one_line(h, r) ? (cm->hash ? cm->hash : "")
                                                 : (cm->subject ? cm->subject : ""),
                   host_vc_log_is_one_line(h, r) ? (cm->subject ? cm->subject : "") : "",
                   host_vc_log_is_one_line(h, r) ? "" : (cm->date ? cm->date : ""),
                   host_vc_log_is_one_line(h, r) ? "" : (cm->author ? cm->author : ""));
          ll.text = text;
          ll.commit = i;
          host_vc_draw_log_line(h, b, &ll, (double)(x0 + 6 * s), baseline,
                                x0, content_y0, x1, content_bottom, pal,
                                row_y, row_h, i == h->vc.log_index);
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
  if (total_rows >= 3) {
    char foot1[1024];

    foot1[0] = '\0';
    if (h->vc.have_result && r->ok) {
      if (host_vc_is_patch_result(r)) {
        size_t used = 0;

        foot1[0] = '\0';
        if (strcmp(r->action, "show") == 0) {
          const char *id = (r->commit_short && r->commit_short[0])
                               ? r->commit_short
                               : (r->commit ? r->commit : "");

          if (id[0])
            used = (size_t)snprintf(foot1, sizeof(foot1), "Commit %.40s  ",
                                    id);
        }
        if (r->n_hunks > 0 && h->vc.hunk_index >= 0 &&
            h->vc.hunk_index < r->n_hunks) {
          const ServiceVcHunk *hk = &r->hunks[h->vc.hunk_index];

          snprintf(foot1 + used, sizeof(foot1) - used,
                   "Hunk %d/%d  -%d,%d +%d,%d  open line %d",
                   h->vc.hunk_index + 1, r->n_hunks, hk->old_start,
                   hk->old_lines, hk->new_start, hk->new_lines,
                   hk->open_line);
        }
        else {
          snprintf(foot1 + used, sizeof(foot1) - used, "No hunks%s",
                   r->truncated ? " (truncated)" : "");
        }
      }
      else if (host_vc_is_lines_result(r)) {
        const char *label = "Lines";

        if (strcmp(r->action, "branch") == 0)
          label = "Branches";
        else if (strcmp(r->action, "stash") == 0)
          label = "Stashes";
        else if (strcmp(r->action, "hub") == 0)
          label = "Items";
        else if (strcmp(r->action, "prs") == 0)
          label = "PRs";
        snprintf(foot1, sizeof(foot1), "%s %d%s", label,
                 r->line_count > 0 ? r->line_count : 0,
                 r->truncated ? " (truncated)" : "");
      }
      else if (strcmp(r->action, "status") == 0) {
        snprintf(foot1, sizeof(foot1),
                 "Staged %d  Unstaged %d  Untracked %d  Conflicted %d",
                 r->staged_count, r->unstaged_count, r->untracked_count,
                 r->conflicted_count);
      }
      else if (strcmp(r->action, "log") == 0) {
        if (r->limit > 0)
          snprintf(foot1, sizeof(foot1), "Commits %d (limit %d)",
                   r->commit_count, r->limit);
        else
          snprintf(foot1, sizeof(foot1), "Commits %d (all)",
                   r->commit_count);
        if (r->truncated) {
          size_t used = strlen(foot1);

          if (used + 14 < sizeof(foot1))
            snprintf(foot1 + used, sizeof(foot1) - used, "  (truncated)");
        }
      }
      else {
        snprintf(foot1, sizeof(foot1), "Repository info");
      }
      host_ui_text_log(h, "vc-footer", foot1);
    }
    {
      int f1_y = content_y0 + (total_rows - 1) * row_h;
      double f1_base = (double)f1_y + (double)h->ascent_px;

      if (h->vc.in_flight) {
        draw_text_run(h, b, "\xf0\x9f\x8c\x8a", 4, (double)(x0 + 6 * s),
                      f1_base, x0, content_y0, x1, content_bottom,
                      pal->text_emph, 0);
        draw_text_run(h, b, " BUSY", 5,
                      (double)(x0 + 6 * s) + 2.0 * h->cell_w, f1_base, x0,
                      content_y0, x1, content_bottom, pal->text_emph, 0);
      }
      else if (foot1[0])
        draw_text_run(h, b, foot1, strlen(foot1), (double)(x0 + 6 * s),
                      f1_base, x0, content_y0, x1, content_bottom,
                      pal->text_dim, 0);
    }
  }
  if (h->vc.have_result && r->ok && host_vc_body_lines(h) > 0) {
    HostScrollbarGeom gv;
    int body_y0 = content_y0;
    int body_y1 = total_rows >= 3 ? content_bottom - row_h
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
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > h->status_top)
    content_bottom = h->status_top;
  py = grid_row * row_h;
  if (py < content_y0 || py >= content_bottom)
    return 0;
  local = (py - content_y0) / row_h;
  r = &h->vc.result;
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
  if (r->ok && host_vc_is_patch_result(r)) {
    int li = h->vc.scroll_top + local;

    if (local >= 0 && li >= 0 && li < r->n_lines) {
      ph = host_vc_hash_str(ph, r->lines ? r->lines[li] : "");
      ph = host_vc_hash_str(ph, r->line_kinds ? r->line_kinds[li] : "");
    }
    if (local >= 0 && h->vc.hunk_index >= 0 &&
        h->vc.hunk_index < r->n_hunks)
      ph = host_vc_hash_u64(ph, r->hunks[h->vc.hunk_index].line);
  }
  else if (r->ok && host_vc_is_lines_result(r)) {
    int li = h->vc.scroll_top + local;

    if (local >= 0 && li >= 0 && li < r->n_lines) {
      ph = host_vc_hash_str(ph, r->lines ? r->lines[li] : "");
      ph = host_vc_hash_str(ph, r->line_kinds ? r->line_kinds[li] : "");
    }
    ph = host_vc_hash_u64(ph, h->vc.cursor_line);
  }
  else if (r->ok && strcmp(r->action, "status") == 0) {
    int li = h->vc.scroll_top + local;

    if (local >= 0 && li >= 0 && li < r->n_files) {
      ph = host_vc_hash_str(ph, r->files[li].path);
      ph = host_vc_hash_str(ph, r->files[li].state);
    }
  }
  else if (r->ok && strcmp(r->action, "log") == 0) {
    int li = h->vc.scroll_top + local;

    if (r->n_log_lines > 0) {
      ph = host_vc_hash_str(ph, host_vc_log_is_one_line(h, r) ? "one-line"
                                                              : "full");
      if (local >= 0 && li >= 0 && li < r->n_log_lines) {
        const ServiceVcLogLine *ll = &r->log_lines[li];

        ph = host_vc_hash_str(ph, ll->kind);
        ph = host_vc_hash_str(ph, ll->text);
        ph = host_vc_hash_u64(ph, ll->commit);
        ph = host_vc_hash_u64(ph, ll->commit >= 0 &&
                                  ll->commit == h->vc.log_index);
      }
    }
    else if (local >= 0 && li >= 0 && li < r->n_commits) {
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
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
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

  if (!h->vc.have_result || !r->ok || !host_vc_is_patch_result(r))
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
  if (row < 0 || row >= g.page_rows)
    return -1;
  line = h->vc.scroll_top + row;
  return host_vc_hunk_at_line(h, line);
}

int host_vc_log_hit_at(Host *h, double lx, double ly) {
  HostVcGeom g;
  const ServiceVcResult *r;
  int row;
  int line;

  if (!host_vc_active(h) || !host_vc_is_log_result(h) ||
      !host_vc_pane_geom(h, lx, ly, &g))
    return -1;
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.content_y0 ||
      g.by >= g.content_bottom)
    return -1;
  row = (g.by - g.content_y0) / g.row_h;
  if (row < 0 || row >= g.page_rows)
    return -1;
  line = h->vc.scroll_top + row;
  r = &h->vc.result;
  if (r->n_log_lines > 0) {
    if (line >= 0 && line < r->n_log_lines && r->log_lines[line].commit >= 0 &&
        r->log_lines[line].commit < r->n_commits)
      return r->log_lines[line].commit;
    return -1;
  }
  if (line >= 0 && line < r->n_commits)
    return line;
  return -1;
}

int host_vc_list_hit_at(Host *h, double lx, double ly) {
  HostVcGeom g;
  const ServiceVcResult *r;
  int row;
  int line;

  if (!host_vc_active(h) || !h->vc.have_result || !h->vc.result.ok ||
      !host_vc_is_lines_result(&h->vc.result) ||
      !host_vc_pane_geom(h, lx, ly, &g))
    return -1;
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.content_y0 ||
      g.by >= g.content_bottom)
    return -1;
  row = (g.by - g.content_y0) / g.row_h;
  if (row < 0 || row >= g.page_rows)
    return -1;
  line = h->vc.scroll_top + row;
  r = &h->vc.result;
  if (line >= 0 && line < r->n_lines)
    return line;
  return -1;
}

int host_vc_hover_command(const Host *h, double lx, double ly, char *out,
                          size_t cap) {
  HostVcGeom g;
  const ServiceVcResult *r;
  int row;
  int line;
  double col;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0 || !host_vc_active((Host *)h))
    return 0;
  if (!host_vc_pane_geom((Host *)h, lx, ly, &g))
    return 0;
  if (g.by < g.content_y0 || g.by >= g.content_bottom)
    return 0;
  if (g.total_rows >= 3 && g.page_rows > 0 &&
      g.by >= g.content_y0 + (g.total_rows - 1) * g.row_h)
    return 0;
  row = (g.by - g.content_y0) / g.row_h;
  if (row < 0 || row >= g.page_rows)
    return 0;
  line = h->vc.scroll_top + row;
  r = &h->vc.result;
  if (h->vc.have_result && r->ok && host_vc_is_lines_result(r)) {
    if (line < 0 || line >= r->n_lines)
      return 0;
    col = h->cell_w > 0.0
              ? ((double)g.bx - (double)g.text_x0) / h->cell_w
              : 999.0;
    if (strcmp(r->action, "annotate") == 0 && col >= 0.0 && col < 8.0) {
      snprintf(out, cap, "%s", "show");
      return 1;
    }
    snprintf(out, cap, "%s", "select");
    return 1;
  }
  if (h->vc.have_result && r->ok && strcmp(r->action, "log") == 0) {
    int commit = -1;
    int clickable = 0;

    if (r->n_log_lines > 0) {
      if (line >= 0 && line < r->n_log_lines &&
          r->log_lines[line].commit >= 0 &&
          r->log_lines[line].commit < r->n_commits) {
        commit = r->log_lines[line].commit;
        clickable = strcmp(r->log_lines[line].kind, "commit-hash") == 0 ||
                    strcmp(r->log_lines[line].kind, "oneline") == 0;
      }
    }
    else if (line >= 0 && line < r->n_commits) {
      commit = line;
      clickable = 1;
    }
    if (commit < 0)
      return 0;
    snprintf(out, cap, "%s", clickable ? "show" : "select");
    return 1;
  }
  if (host_vc_hunk_at_line((Host *)h, line) >= 0) {
    snprintf(out, cap, "%s", "select");
    return 1;
  }
  return 0;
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
  if (g.total_rows >= 3 && row >= g.total_rows - 1) {
    printf("info vc_pointer action=noop source=%s region=footer_info "
           "reason=footer hunk_index=-1 hunk_count=%d\n", src,
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  if (row >= 0 && row < g.page_rows) {
    line = h->vc.scroll_top + row;
    if (h->vc.have_result && h->vc.result.ok &&
        host_vc_is_lines_result(&h->vc.result)) {
      const ServiceVcResult *lr = &h->vc.result;

      if (line >= 0 && line < lr->n_lines) {
        int is_annot = strcmp(lr->action, "annotate") == 0;
        double col = h->cell_w > 0.0
                         ? ((double)g.bx - (double)g.text_x0) / h->cell_w
                         : 999.0;

        h->vc.cursor_line = line;
        host_vc_ensure_line_visible(h, line);
        host_vc_scroll_sync(h, src);
        printf("info vc_pointer action=select source=%s region=body "
               "action_kind=%s line=%d line_count=%d\n",
               src, lr->action, line, lr->n_lines);
        fflush(stdout);
        host_vc_note_dirty(h);
        if (is_annot && col >= 0.0 && col < 8.0)
          (void)host_vc_annotate_show_selected(h, src);
        return 1;
      }
      printf("info vc_pointer action=noop source=%s region=body "
             "reason=no_line line_count=%d\n",
             src, lr->n_lines);
      fflush(stdout);
      return 1;
    }
    if (h->vc.have_result && h->vc.result.ok &&
        strcmp(h->vc.result.action, "log") == 0) {
      const ServiceVcResult *lr = &h->vc.result;
      int commit = -1;
      int clickable = 0;
      const char *kind = "";

      if (lr->n_log_lines > 0) {
        if (line >= 0 && line < lr->n_log_lines) {
          if (lr->log_lines[line].commit >= 0 &&
              lr->log_lines[line].commit < lr->n_commits) {
            commit = lr->log_lines[line].commit;
            kind = lr->log_lines[line].kind;
            clickable = strcmp(kind, "commit-hash") == 0 ||
                        strcmp(kind, "oneline") == 0;
          }
        }
      }
      else if (line >= 0 && line < lr->n_commits) {
        commit = line;
        clickable = 1;
      }
      if (commit >= 0) {
        h->vc.log_index = commit;
        host_vc_ensure_line_visible(h,
                                    host_vc_log_line_for_commit(h, commit));
        host_vc_scroll_sync(h, src);
        printf("info vc_pointer action=select source=%s region=body "
               "log_index=%d commit_count=%d line=%d\n",
               src, commit, lr->n_commits, h->vc.scroll_top);
        fflush(stdout);
        host_vc_note_dirty(h);
        if (clickable)
          (void)host_vc_open_selected_commit(h, 1, commit, src);
        return 1;
      }
      printf("info vc_pointer action=noop source=%s region=body "
             "reason=no_commit log_index=%d commit_count=%d\n",
             src, h->vc.log_index, lr->n_commits);
      fflush(stdout);
      return 1;
    }
    hunk = host_vc_hunk_at_line(h, line);
    if (hunk >= 0) {
      h->vc.hunk_index = hunk;
      if (line >= 0 && line < h->vc.result.n_lines)
        h->vc.cursor_line = line;
      printf("info vc_pointer action=select source=%s region=body "
             "hunk_index=%d hunk_count=%d line=%d cursor_line=%d\n",
             src, hunk, h->vc.result.n_hunks, h->vc.scroll_top,
             h->vc.cursor_line);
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
  int dir;
  int page;

  if (!host_vc_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir != 0) {
    page = host_vc_page_rows(h);
    host_vc_scroll_to(h, h->vc.scroll_top + (dir > 0 ? page : -page),
                      dir > 0 ? "page-down" : "page-up",
                      dir > 0 ? page : -page, source ? source : "key");
    return 1;
  }
  return 0;
}

int host_vc_pane_edge(Host *h, int bottom, const char *source) {
  const ServiceVcResult *r;
  const char *src = source && source[0] ? source : "key";
  int top;
  int rows;
  int hi;
  int body;

  if (!h || !host_vc_active(h))
    return 0;
  if (!h->vc.have_result || !h->vc.result.ok || !h->vc.result.action[0])
    return 1;
  r = &h->vc.result;
  rows = host_vc_page_rows(h);
  if (rows < 1)
    rows = 1;
  top = h->vc.scroll_top;
  if (top < 0)
    top = 0;
  if (strcmp(r->action, "log") == 0) {
    int i;
    int found = -1;
    int count = r->n_commits;

    body = host_vc_log_body_lines(h);
    if (body <= 0 || count <= 0)
      return 1;
    hi = top + rows - 1;
    if (hi >= body)
      hi = body - 1;
    if (top > hi)
      top = hi;
    if (bottom) {
      for (i = hi; i >= top; i--) {
        found = host_vc_log_selectable_commit(h, i);
        if (found >= 0)
          break;
      }
    }
    else {
      for (i = top; i <= hi; i++) {
        found = host_vc_log_selectable_commit(h, i);
        if (found >= 0)
          break;
      }
    }
    if (found >= 0 && found < count) {
      int row = host_vc_log_line_for_commit(h, found);

      h->vc.log_index = found;
      host_vc_scroll_sync(h, src);
      printf("info vc_hunk action=select index=%d count=%d line=%d "
             "open_line=0 log_index=%d row=%d source=%s\n",
             found, count, h->vc.scroll_top, found, row, src);
      fflush(stdout);
      host_vc_note_dirty(h);
    }
    return 1;
  }
  if (host_vc_is_patch_result(r) && r->n_lines > 0) {
    int target;
    int hunk;

    hi = top + rows - 1;
    if (hi >= r->n_lines)
      hi = r->n_lines - 1;
    if (top > hi)
      top = hi;
    target = bottom ? hi : top;
    h->vc.cursor_line = target;
    hunk = host_vc_hunk_for_cursor(h, target);
    if (hunk >= 0)
      h->vc.hunk_index = hunk;
    host_vc_scroll_sync(h, src);
    printf("info vc_cursor action=%s line=%d line_count=%d hunk_index=%d "
           "source=%s\n",
           bottom ? "bottom-of-pane" : "top-of-pane", h->vc.cursor_line,
           r->n_lines, h->vc.hunk_index, src);
    fflush(stdout);
    host_vc_note_dirty(h);
    return 1;
  }
  if (host_vc_is_lines_result(r) && r->n_lines > 0) {
    int target;

    hi = top + rows - 1;
    if (hi >= r->n_lines)
      hi = r->n_lines - 1;
    if (top > hi)
      top = hi;
    target = bottom ? hi : top;
    h->vc.cursor_line = target;
    host_vc_scroll_sync(h, src);
    printf("info vc_cursor action=%s line=%d line_count=%d source=%s\n",
           bottom ? "bottom-of-pane" : "top-of-pane", h->vc.cursor_line,
           r->n_lines, src);
    fflush(stdout);
    host_vc_note_dirty(h);
    return 1;
  }
  return 1;
}

int host_vc_buffer_edge(Host *h, int end, const char *source) {
  const char *src = source && source[0] ? source : "key";

  if (!h || !host_vc_active(h))
    return 0;
  if (host_vc_is_log_result(h)) {
    int count = h->vc.result.n_commits;
    int sel = end ? (count > 0 ? count - 1 : 0) : 0;

    (void)host_vc_hunk_select(h, sel, src);
    host_vc_scroll_to(h, end ? 0x7fffffff : 0, end ? "bottom" : "top", 0,
                      src);
    return 1;
  }
  host_vc_scroll_to(h, end ? 0x7fffffff : 0, end ? "bottom" : "top", 0, src);
  return 1;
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
  if (host_vc_hub_key(h, seq) || host_vc_prs_key(h, seq))
    return 1;
  if (h->vc.have_result && h->vc.result.ok) {
    const char *act = h->vc.result.action;

    if (strcmp(act, "annotate") == 0) {
      if (strcmp(seq, "n") == 0 || strcmp(seq, "Tab") == 0 ||
          strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
          strcmp(seq, "j") == 0) {
        (void)host_vc_list_move(h, 1, "key");
        return 1;
      }
      if (strcmp(seq, "p") == 0 || strcmp(seq, "Shift-Tab") == 0 ||
          strcmp(seq, "Backtab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0 ||
          strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
          strcmp(seq, "k") == 0) {
        (void)host_vc_list_move(h, -1, "key");
        return 1;
      }
      if (strcmp(seq, "e") == 0 || strcmp(seq, "Enter") == 0 ||
          strcmp(seq, "Return") == 0) {
        (void)host_vc_open_source(h, 0, 0, 0, "key");
        return 1;
      }
      if (strcmp(seq, "o") == 0) {
        (void)host_vc_open_source(h, 0, 0, 1, "key");
        return 1;
      }
      if (strcmp(seq, "=") == 0) {
        (void)host_vc_annotate_show_selected(h, "key");
        return 1;
      }
    }
    else if (strcmp(act, "branch") == 0) {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
          strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
        (void)host_vc_list_move(h, 1, "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
          strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
        (void)host_vc_list_move(h, -1, "key");
        return 1;
      }
      if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
          strcmp(seq, "s") == 0) {
        (void)host_vc_branch_switch_selected(h, "key");
        return 1;
      }
      if (strcmp(seq, "+") == 0) {
        (void)host_vc_branch_add_prompt(h, "key");
        return 1;
      }
      if (strcmp(seq, "*") == 0) {
        (void)host_vc_branch_select_current(h, "key");
        return 1;
      }
      if (strcmp(seq, "m") == 0) {
        (void)host_vc_branch_select_main(h, "key");
        return 1;
      }
      if (strcmp(seq, "u") == 0) {
        (void)host_vc_branch_update(h, "key");
        return 1;
      }
      if (strcmp(seq, "g") == 0) {
        (void)host_vc_refresh(h, "key");
        return 1;
      }
    }
    else if (strcmp(act, "stash") == 0) {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
          strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
        (void)host_vc_list_move(h, 1, "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
          strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
        (void)host_vc_list_move(h, -1, "key");
        return 1;
      }
      if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
          strcmp(seq, "e") == 0 || strcmp(seq, "=") == 0) {
        (void)host_vc_stash_open_selected(h, "key");
        return 1;
      }
      if (strcmp(seq, "a") == 0) {
        (void)host_vc_stash_apply_selected(h, "key");
        return 1;
      }
      if (strcmp(seq, "d") == 0) {
        (void)host_vc_stash_drop_selected(h, "key");
        return 1;
      }
      if (strcmp(seq, "g") == 0) {
        (void)host_vc_refresh(h, "key");
        return 1;
      }
    }
  }
  if (strcmp(seq, "n") == 0 || strcmp(seq, "Tab") == 0 ||
      strcmp(seq, "C-i") == 0) {
    if (host_vc_is_log_result(h) || host_vc_have_diff(h))
      (void)host_vc_hunk_move(h, 1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top + host_vc_page_rows(h),
                        "page-down", host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "p") == 0 || strcmp(seq, "Shift-Tab") == 0 ||
      strcmp(seq, "Backtab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0 ||
      strcmp(seq, "C-Tab") == 0) {
    if (host_vc_is_log_result(h) || host_vc_have_diff(h))
      (void)host_vc_hunk_move(h, -1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top - host_vc_page_rows(h),
                        "page-up", -host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
      strcmp(seq, "e") == 0 || strcmp(seq, "=") == 0 ||
      strcmp(seq, "o") == 0) {
    int other = strcmp(seq, "o") == 0;

    if (host_vc_is_log_result(h)) {
      (void)host_vc_open_selected_commit(h, 0, 0, "key");
    }
    else if (strcmp(seq, "=") == 0) {
      host_key_empty(h, seq, "key");
    }
    else {
      (void)host_vc_open_source(h, 0, 0, other, "key");
    }
    return 1;
  }
  if (strcmp(seq, "a") == 0) {
    if (h->vc.have_result && h->vc.result.ok &&
        host_vc_is_patch_result(&h->vc.result))
      (void)host_vc_apply_hunk(h, 0, "key");
    else
      host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "<") == 0 || strcmp(seq, ">") == 0) {
    if (h->vc.have_result && h->vc.result.ok &&
        host_vc_is_patch_result(&h->vc.result)) {
      (void)host_vc_commit_step(h, strcmp(seq, "<") == 0 ? 1 : -1, "key");
      return 1;
    }
    host_key_empty(h, seq, "key");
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
    if (host_vc_is_log_result(h))
      (void)host_vc_hunk_move(h, 1, "key");
    else if (h->vc.have_result && h->vc.result.ok &&
             host_vc_is_patch_result(&h->vc.result) &&
             h->vc.result.n_lines > 0)
      (void)host_vc_cursor_move(h, 1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top + 1, "line-down", 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0) {
    if (host_vc_is_log_result(h))
      (void)host_vc_hunk_move(h, -1, "key");
    else if (h->vc.have_result && h->vc.result.ok &&
             host_vc_is_patch_result(&h->vc.result) &&
             h->vc.result.n_lines > 0)
      (void)host_vc_cursor_move(h, -1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top - 1, "line-up", -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    (void)host_vc_buffer_edge(h, 0, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    (void)host_vc_buffer_edge(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "L") == 0) {
    if (host_vc_is_log_result(h) && host_vc_log_is_one_line(h, &h->vc.result)) {
      (void)host_vc_request_log(h, "full", h->vc.search, h->vc.range,
                                h->vc.limit, "key");
      return 1;
    }
    if (host_vc_is_log_result(h)) {
      (void)host_vc_refresh(h, "key");
      return 1;
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "l") == 0) {
    if (host_vc_is_log_result(h)) {
      if (host_vc_log_is_one_line(h, &h->vc.result)) {
        (void)host_vc_refresh(h, "key");
      }
      else {
        (void)host_vc_request_log(h, "one-line", h->vc.search, h->vc.range,
                                  h->vc.limit, "key");
      }
      return 1;
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    if (h->vc.have_result && h->vc.result.ok &&
        host_vc_is_patch_result(&h->vc.result)) {
      printf("info vc_equal_key action=worktree source=key\n");
      fflush(stdout);
      (void)host_vc_request_equal(h, 0, "key");
      return 1;
    }
    (void)host_vc_refresh(h, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_vc_have_diff(const Host *h) {
  return h && h->vc.have_result && h->vc.result.ok &&
         host_vc_is_patch_result(&h->vc.result) &&
         h->vc.result.n_hunks > 0;
}
