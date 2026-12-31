/* main, option parsing, service logging/pumping, event loop wiring, cleanup and init.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* File-local forward declarations. */
static int script_nonneg_int(const char *s);
static void host_prefetch_window_gaps(Host *h);
static const ServiceRange *host_service_view_range_fetch(
    Host *h, const char *view_id, int rev, int start_line, int count);
static void remove_tree_host(const char *path);



double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}


static void timings_init(Timings *t) {
  t->t0_ms = now_ms();
  t->last_ms = 0.0;
  t->count = 0;
}


void mark(Timings *t, const char *name) {
  double ms = now_ms() - t->t0_ms;
  double delta = t->count == 0 ? ms : ms - t->last_ms;

  t->last_ms = ms;
  t->count++;
  fprintf(stderr, "stage %s ms=%.3f delta=%.3f\n", name, ms, delta);
  fflush(stderr);
}


void log_escape_text_limit(const char *src, char *dst, size_t cap,
                                  size_t limit) {
  size_t n = 0;
  const unsigned char *p = (const unsigned char *)(src ? src : "");

  while (*p && n + 8 < cap) {
    if (n >= limit) {
      n += (size_t)snprintf(dst + n, cap - n, "...");
      break;
    }
    if (*p == '\n')
      n += (size_t)snprintf(dst + n, cap - n, "\\n");
    else if (*p == '\t')
      n += (size_t)snprintf(dst + n, cap - n, "\\t");
    else if (*p == '\r')
      n += (size_t)snprintf(dst + n, cap - n, "\\r");
    else if (*p == '"')
      n += (size_t)snprintf(dst + n, cap - n, "\\\"");
    else if (*p == '\\')
      n += (size_t)snprintf(dst + n, cap - n, "\\\\");
    else if (*p < 0x20)
      n += (size_t)snprintf(dst + n, cap - n, " ");
    else
      dst[n++] = (char)*p;
    p++;
  }
  dst[n] = '\0';
}


void log_escape_text(const char *src, char *dst, size_t cap) {
  log_escape_text_limit(src, dst, cap, 180);
}


const char *host_action_source(const Host *h, const char *fallback) {
  if (h && h->host_active_source[0])
    return h->host_active_source;
  return fallback ? fallback : "command";
}


void host_key_noop_log(Host *h, const char *key, const char *command,
                              const char *reason, const char *source) {
  char kbuf[256];
  char cbuf[256];

  if (!h)
    return;
  log_escape_text(key ? key : "", kbuf, sizeof(kbuf));
  log_escape_text(command ? command : "", cbuf, sizeof(cbuf));
  printf("info host_key_noop key=\"%s\" command=\"%s\" reason=%s context=%s "
         "mode=%s source=%s\n",
         kbuf, cbuf, reason ? reason : "no_context",
         h->svc || h->core ? (h->svc ? "service" : "core") : "host",
         host_command_mode_name(h), source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
}


/* Missing-command / shrug status evidence (Electron Em.mjs U.shrug). Logs are
 * bounded and escaped; key sequences never carry prompt text or secrets. */
void host_shrug_clear(Host *h) {
  if (h && h->host_shrug_active) {
    h->host_shrug_active = 0;
    h->redraw_needed = 1;
  }
}


void host_shrug_show(Host *h, const char *source, const char *seq) {
  char seqbuf[192];
  char statusbuf[128];
  const char *mode;
  const char *ctx;

  if (!h)
    return;
  mode = host_command_mode_name(h);
  ctx = h->svc ? "service" : "core";
  log_escape_text_limit(seq ? seq : "", seqbuf, sizeof(seqbuf), 120);
  log_escape_text(HOST_SHRUG_TEXT, statusbuf, sizeof(statusbuf));
  host_message_echo_clear(h);
  /* Shrug is a yell: same hot inverted bar for the first 2s, then quiet
   * nb3/syntax-error ink, and a yell entry in host messages. */
  host_yell(h, source ? source : "key", HOST_SHRUG_TEXT);
  h->host_shrug_active = 1;
  h->redraw_needed = 1;
  printf("info host_shrug source=%s seq=\"%s\" context=%s surface=%s mode=%s "
         "status=\"%s\"\n",
         source ? source : "key", seqbuf, ctx, mode, mode, statusbuf);
  fflush(stdout);
}


static void format_marks(const ServiceViewEntry *e, char *out, size_t cap) {
  size_t used = 0;
  int i;

  out[0] = '\0';
  if (!e)
    return;
  for (i = 0; i < e->n_listing_marks; i++) {
    const char *m = e->listing_marks[i] ? e->listing_marks[i] : "";
    int n = snprintf(out + used, cap - used, "%s%s", i ? "," : "", m);

    if (n < 0 || (size_t)n >= cap - used)
      break;
    used += (size_t)n;
  }
}


static void host_log_service_question(const ServiceViewEntry *e,
                                      const ServiceQuestion *q, int pending) {
  char title[256];
  int i;

  if (!e || !q)
    return;
  log_escape_text(q->title, title, sizeof(title));
  printf("info service_question view=%s session=%s id=%s pending=%d "
         "title=\"%s\" fields=%d\n",
         e->id ? e->id : "", e->session_id ? e->session_id : "",
         q->id ? q->id : "", pending, title, q->n_fields);
  for (i = 0; i < q->n_fields; i++) {
    const ServiceQuestionField *f = &q->fields[i];
    char key[160];
    char ftitle[200];
    char header[200];
    char question[240];
    char description[240];
    int j;

    log_escape_text(f->key, key, sizeof(key));
    log_escape_text(f->title, ftitle, sizeof(ftitle));
    log_escape_text(f->header, header, sizeof(header));
    log_escape_text(f->question, question, sizeof(question));
    log_escape_text(f->description, description, sizeof(description));
    printf("info service_question_field view=%s id=%s index=%d key=%s "
           "title=\"%s\" header=\"%s\" question=\"%s\" description=\"%s\" "
           "custom=%d multiple=%d options=%d\n",
           e->id ? e->id : "", q->id ? q->id : "", i, key, ftitle, header,
           question, description, f->custom, f->multiple, f->n_options);
    for (j = 0; j < f->n_options; j++) {
      const ServiceQuestionOption *o = &f->options[j];
      char value[200];
      char label[200];
      char odesc[200];

      log_escape_text(o->value, value, sizeof(value));
      log_escape_text(o->label, label, sizeof(label));
      log_escape_text(o->description, odesc, sizeof(odesc));
      printf("info service_question_option view=%s id=%s field=%s index=%d "
             "value=\"%s\" label=\"%s\" description=\"%s\"\n",
             e->id ? e->id : "", q->id ? q->id : "", key, j, value, label,
             odesc);
    }
  }
}


static void host_log_service_question_list(const ServiceViewEntry *e) {
  char ids[512];
  size_t used = 0;
  int i;

  if (!e || e->n_questions <= 0)
    return;
  ids[0] = '\0';
  for (i = 0; i < e->n_questions; i++) {
    const ServiceQuestion *q = &e->questions[i];
    int n = snprintf(ids + used, sizeof(ids) - used, "%s%s", i ? "," : "",
                     q->id ? q->id : "");

    if (n < 0 || (size_t)n >= sizeof(ids) - used)
      break;
    used += (size_t)n;
  }
  printf("info service_question_list view=%s session=%s count=%d ids=%s\n",
         e->id ? e->id : "", e->session_id ? e->session_id : "",
         e->n_questions, ids);
}


static uint64_t host_dev_hash_bytes(uint64_t h, const void *data, size_t len) {
  const unsigned char *p = (const unsigned char *)data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t host_dev_hash_i64(uint64_t h, long long v) {
  return host_dev_hash_bytes(h, &v, sizeof(v));
}

static uint64_t host_dev_hash_str(uint64_t h, const char *s) {
  if (!s)
    s = "";
  h = host_dev_hash_bytes(h, s, strlen(s));
  return host_dev_hash_i64(h, (long long)strlen(s));
}

/* Compact dev telemetry: one active-state line per view update plus
 * session/attention lines only when their state actually changes. Avoids the
 * verbose per-update full snapshot dump while keeping the evidence needed to
 * debug sessions, attention, prompt state and redraw behavior. */
static void host_log_service_dev(Host *h, const ServiceView *v) {
  const ServiceViewEntry *ae = service_active_entry(v);
  char title[240];
  char status[640];
  char buffer[240];
  int busy = 0;
  int i;
  uint64_t ssh = 1469598103934665603ULL;
  uint64_t ash = 1469598103934665603ULL;

  if (!v)
    return;
  for (i = 0; i < v->n_sessions; i++) {
    const ServiceSession *ss = &v->sessions[i];
    const char *st = ss->status ? ss->status : "";

    if (strcmp(st, "busy") == 0 || strcmp(st, "running") == 0)
      busy++;
    ssh = host_dev_hash_str(ssh, ss->id);
    ssh = host_dev_hash_str(ssh, ss->parent_id);
    ssh = host_dev_hash_str(ssh, ss->lane);
    ssh = host_dev_hash_str(ssh, ss->lane_kind);
    ssh = host_dev_hash_str(ssh, ss->status);
    ssh = host_dev_hash_str(ssh, ss->view);
    ssh = host_dev_hash_str(ssh, ss->title);
    ssh = host_dev_hash_i64(ssh, ss->prompt_active);
    ssh = host_dev_hash_str(ssh, ss->agent);
    ssh = host_dev_hash_str(ssh, ss->model);
    ssh = host_dev_hash_str(ssh, ss->provider);
    ssh = host_dev_hash_str(ssh, ss->variant);
    ssh = host_dev_hash_str(ssh, ss->adapter_id);
    ssh = host_dev_hash_str(ssh, ss->buffer_id);
  }
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (!e->kind || strcmp(e->kind, "external-stream") != 0 ||
        !e->session_id)
      continue;
    ssh = host_dev_hash_str(ssh, e->id);
    ssh = host_dev_hash_str(ssh, e->session_id);
    ssh = host_dev_hash_str(ssh, e->parent_session_id);
    ssh = host_dev_hash_str(ssh, e->status);
    ssh = host_dev_hash_i64(ssh, e->prompt_active);
    ssh = host_dev_hash_i64(ssh, e->prompt_queued);
    ssh = host_dev_hash_str(ssh, e->pending_permission);
    ssh = host_dev_hash_str(ssh, e->pending_question);
    ssh = host_dev_hash_i64(ssh, e->retry_attempt);
    ssh = host_dev_hash_i64(ssh, e->net_stale);
    ssh = host_dev_hash_str(ssh, e->reattach);
  }
  for (i = 0; i < v->n_attention; i++) {
    const ServiceAttention *a = &v->attention[i];

    ash = host_dev_hash_str(ash, a->kind);
    ash = host_dev_hash_str(ash, a->id);
    ash = host_dev_hash_str(ash, a->session);
    ash = host_dev_hash_str(ash, a->view);
    ash = host_dev_hash_str(ash, a->action);
    ash = host_dev_hash_str(ash, a->row_id);
    ash = host_dev_hash_str(ash, a->title);
    ash = host_dev_hash_str(ash, a->message);
    ash = host_dev_hash_i64(ash, a->has_index);
    ash = host_dev_hash_i64(ash, a->has_index ? a->index : -1);
  }
  log_escape_text_limit(ae && ae->title ? ae->title : "", title,
                        sizeof(title), 180);
  log_escape_text_limit(v->status ? v->status : "", status, sizeof(status),
                        560);
  log_escape_text_limit(v->has_buffer && v->buffer_name ? v->buffer_name : "",
                        buffer, sizeof(buffer), 180);
  printf("info service_dev seq=%d sessions=%d busy=%d attention=%d views=%d "
         "panes=%d focus=%s active_pane=%s active_view=%s active_kind=%s "
         "active_title=\"%s\" buffer=%s modified=%d lines=%d prompt_active=%d "
         "status=\"%s\"\n",
         v->seq, v->n_sessions, busy, v->n_attention, v->n_entries,
         v->n_panes, v->focus ? v->focus : "",
         v->active_pane ? v->active_pane : "",
         v->active_view ? v->active_view : "",
         ae && ae->kind ? ae->kind : "", title, buffer, v->modified,
         ae ? service_entry_line_count(ae) : 0, v->prompt_active, status);
  if (ssh != h->dev_session_sig || !h->dev_session_sig_valid) {
    h->dev_session_sig = ssh;
    h->dev_session_sig_valid = 1;
    for (i = 0; i < v->n_sessions; i++) {
      const ServiceSession *ss = &v->sessions[i];
      char stitle[200];

      log_escape_text_limit(ss->title ? ss->title : "", stitle,
                            sizeof(stitle), 160);
      printf("info service_dev_session index=%d id=%s parent=%s lane=%s "
             "lane_kind=%s status=%s view=%s prompt_active=%d agent=%s "
             "title=\"%s\"\n",
             i, ss->id ? ss->id : "", ss->parent_id ? ss->parent_id : "",
             ss->lane ? ss->lane : "", ss->lane_kind ? ss->lane_kind : "",
             ss->status ? ss->status : "", ss->view ? ss->view : "",
             ss->prompt_active, ss->agent ? ss->agent : "", stitle);
    }
    for (i = 0; i < v->n_entries; i++) {
      const ServiceViewEntry *e = &v->entries[i];

      if (!e->kind || strcmp(e->kind, "external-stream") != 0 ||
          !e->session_id)
        continue;
      printf("info service_dev_external view=%s session=%s status=%s "
             "prompt_active=%d prompt_queued=%d permission=%s question=%s "
             "retry_attempt=%d net_stale=%d reattach=%s\n",
             e->id ? e->id : "", e->session_id,
             e->status ? e->status : "", e->prompt_active,
             e->prompt_queued,
             e->pending_permission ? e->pending_permission : "",
             e->pending_question ? e->pending_question : "",
             e->retry_attempt, e->net_stale,
             e->reattach ? e->reattach : "");
    }
  }
  if (ash != h->dev_attention_sig || !h->dev_attention_sig_valid) {
    h->dev_attention_sig = ash;
    h->dev_attention_sig_valid = 1;
    for (i = 0; i < v->n_attention; i++) {
      const ServiceAttention *a = &v->attention[i];
      char atitle[200];
      char msg[200];

      log_escape_text_limit(a->title ? a->title : "", atitle,
                            sizeof(atitle), 160);
      log_escape_text_limit(a->message ? a->message : "", msg, sizeof(msg),
                            160);
      printf("info service_dev_attention index=%d kind=%s id=%s session=%s "
             "view=%s action=%s row_id=%s title=\"%s\" message=\"%s\"\n",
             i, a->kind ? a->kind : "", a->id ? a->id : "",
             a->session ? a->session : "", a->view ? a->view : "",
             a->action ? a->action : "", a->row_id ? a->row_id : "",
             atitle, msg);
    }
  }
}

static void host_log_service_view(Host *h) {
  const ServiceView *v;

  if (!h)
    return;
  v = service_client_view(h->svc);
  if (h->opt.quiet_log) {
    /* Opt-in quiet hot path: suppress the verbose per-update snapshot dump
     * (and its fflush), retaining one compact session identity line only when
     * the active session set changes (bench readiness / diagnostics). */
    char sig[512];
    size_t used = 0;
    int i;

    sig[0] = '\0';
    for (i = 0; v && i < v->n_sessions; i++) {
      const ServiceSession *ss = &v->sessions[i];
      int n = snprintf(sig + used, sizeof(sig) - used, "%s%s",
                       used ? "," : "", ss->id ? ss->id : "");

      if (n < 0 || (size_t)n >= sizeof(sig) - used)
        break;
      used += (size_t)n;
    }
    if (sig[0] == '\0') {
      for (i = 0; v && i < v->n_entries; i++) {
        const ServiceViewEntry *e = &v->entries[i];
        int n;

        if (!e->kind || strcmp(e->kind, "external-stream") != 0 ||
            !e->session_id)
          continue;
        n = snprintf(sig + used, sizeof(sig) - used, "%s%s",
                     used ? "," : "", e->session_id);
        if (n < 0 || (size_t)n >= sizeof(sig) - used)
          break;
        used += (size_t)n;
      }
    }
    if (sig[0] && strcmp(sig, h->quiet_session_sig) != 0) {
      snprintf(h->quiet_session_sig, sizeof(h->quiet_session_sig), "%s",
               sig);
      if (v->n_sessions > 0) {
        for (i = 0; i < v->n_sessions; i++) {
          const ServiceSession *ss = &v->sessions[i];

          printf("info service_quiet_session index=%d session=%s\n", i,
                 ss->id ? ss->id : "");
        }
      }
      else {
        for (i = 0; i < v->n_entries; i++) {
          const ServiceViewEntry *e = &v->entries[i];

          if (e->kind && strcmp(e->kind, "external-stream") == 0)
            printf("info service_quiet_session view=%s session=%s\n",
                   e->id ? e->id : "",
                   e->session_id ? e->session_id : "");
        }
      }
      fflush(stdout);
    }
    return;
  }
  if (h->opt.dev_log) {
    host_log_service_dev(h, v);
    return;
  }
  const ServiceViewEntry *ae = service_active_entry(v);
  const ServicePane *ap = service_active_pane(v);
  char escaped[320];
  char pl[200];
  const char *name = v->has_buffer && v->buffer_name && v->buffer_name[0]
                         ? v->buffer_name : "(none)";
  int i;

  log_escape_text(v->buffer_text, escaped, sizeof(escaped));
  printf("info service_view seq=%d size=%dx%d buffer=%s modified=%d point=%d "
         "cursor_col=%d cursor_line=%d lines=%d prompt_active=%d status=\"%s\" "
         "attention=%d modified_on_disk=%d overwrite=%d\n",
         v->seq, v->cols, v->rows, name, v->modified, v->point,
         v->cursor_x, v->cursor_y, v->n_visible, v->prompt_active,
         v->status ? v->status : "", v->n_attention,
         ae && host_entry_is_editable(ae) && ae->modified_on_disk ? 1 : 0,
         v->overwrite);
  if (strncmp(name, "@samples/", 9) == 0)
    printf("info service_text=\"<redacted>\"\n");
  else {
    int redact = 0;

    /* Never dump the native profile config's contents into diagnostic logs:
     * it can carry auth.secret values, and About's clickable Config/Init rows
     * open that file like any other buffer. */
    if (h->opt.profile_config_path && h->opt.profile_config_path[0]) {
      char cfg_resolved[4096];
      const char *cfg = h->opt.profile_config_path;

      if (realpath(cfg, cfg_resolved))
        cfg = cfg_resolved;
      if (strcmp(name, cfg) == 0 ||
          strcmp(name, h->opt.profile_config_path) == 0 ||
          (ae && ae->title &&
           (strcmp(ae->title, cfg) == 0 ||
            strcmp(ae->title, h->opt.profile_config_path) == 0)))
        redact = 1;
    }
    if (redact)
      printf("info service_text=\"<redacted>\"\n");
    else
      printf("info service_text=\"%s\"\n", escaped);
  }
  if (v->view_schema > 0 || v->n_entries > 0 || v->n_panes > 0) {
    printf("info service_layout schema=%d seq=%d focus=%s active_pane=%s "
           "views=%d panes=%d active_view=%s active_kind=%s active_title=\"%s\" "
           "scroll_x=%d scroll_y=%d viewport_cols=%d viewport_row_span=%d\n",
           v->view_schema, v->seq, v->focus ? v->focus : "",
           v->active_pane ? v->active_pane : "", v->n_entries, v->n_panes,
           v->active_view ? v->active_view : "",
           ae && ae->kind ? ae->kind : "",
           ae && ae->title ? ae->title : "",
           ap ? ap->scroll_x : 0, ap ? ap->first_line : 0,
           ap ? host_pane_content_cols_for(h, ap, ae) : 0,
           ap ? host_pane_content_rows(h, ap) : 0);
    if (v->n_ring > 0) {
      char ringbuf[1024];
      size_t used = 0;

      ringbuf[0] = '\0';
      for (i = 0; i < v->n_ring; i++) {
        int rn = snprintf(ringbuf + used, sizeof(ringbuf) - used, "%s%s",
                          i ? "," : "",
                          v->ring[i] ? v->ring[i] : "");

        if (rn < 0 || (size_t)rn >= sizeof(ringbuf) - used)
          break;
        used += (size_t)rn;
      }
      printf("info service_ring seq=%d count=%d focus=%s ring=%s\n",
             v->seq, v->n_ring, v->focus ? v->focus : "", ringbuf);
    }
    for (i = 0; i < v->n_splits; i++) {
      const ServiceSplit *sp = &v->splits[i];

      printf("info service_split seq=%d path=%s orientation=%s x=%d y=%d "
             "cols=%d rows=%d divider=%d ratio=%.4f\n",
             v->seq, sp->path ? sp->path : "",
             sp->orientation ? sp->orientation : "", sp->x, sp->y,
             sp->cols, sp->rows, sp->divider, sp->ratio);
    }
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];
      const ServiceViewEntry *pe = p->view
          ? service_view_find_entry(v, p->view) : NULL;

      printf("info service_pane seq=%d pane=%s first_line=%d scroll_x=%d "
             "scroll_y=%d x=%d y=%d cols=%d rows=%d viewport_cols=%d "
             "viewport_row_span=%d active=%d\n",
             v->seq, p->id ? p->id : "", p->first_line, p->scroll_x,
             p->scroll_y, p->x, p->y, p->cols, p->rows,
             host_pane_content_cols_for(h, p, pe),
             host_pane_content_rows(h, p),
             p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0);
      if (h->opt.windowed_view && h->windowed_on) {
        const ServiceViewEntry *pe = p->view
            ? service_view_find_entry(v, p->view) : NULL;
        char suffix[256];

        if (pe) {
          int pe_rev = service_entry_content_revision(pe);
          int pe_dirty = pe->window_has_dirty_from_line
                             ? pe->window_dirty_from_line : -1;
          size_t bytes = 0;
          int li;

          for (li = 0; li < pe->n_lines; li++)
            if (pe->lines && pe->lines[li])
              bytes += strlen(pe->lines[li]);
          snprintf(suffix, sizeof(suffix),
                   " view=%s start_line=%d lines=%d line_count=%d "
                   "content_revision=%d dirty_from_line=%d truncated=%d "
                   "truncated_lines=%d truncated_window=%d "
                   "limits=%d/%d/%d/%d has_window=%d payload=%zu",
                   pe->id ? pe->id : "",
                   pe->has_window ? pe->window_start_line : 0, pe->n_lines,
                   service_entry_line_count(pe), pe_rev, pe_dirty,
                   pe->window_truncated, pe->window_truncated_lines,
                   pe->window_truncated_window,
                   pe->window_limit_lines, pe->window_limit_line_bytes,
                   pe->window_limit_bytes, pe->window_limit_overscan,
                   pe->has_window, bytes);
          printf("info service_window pane=%s active=1%s\n",
                 p->id ? p->id : "", suffix);
        }
      }
    }
    for (i = 0; i < v->n_entries; i++) {
      const ServiceViewEntry *e = &v->entries[i];
      char wsuffix[256];

      wsuffix[0] = '\0';
      if (h->opt.windowed_view && h->windowed_on)
        snprintf(wsuffix, sizeof(wsuffix),
                 " line_count=%d content_revision=%d has_window=%d "
                 "window_start_line=%d window_lines=%d dirty_from_line=%d "
                 "truncated=%d truncated_lines=%d truncated_window=%d",
                 service_entry_line_count(e), service_entry_content_revision(e),
                 e->has_window,
                 e->has_window ? e->window_start_line : 0, e->n_lines,
                 e->window_has_dirty_from_line
                     ? e->window_dirty_from_line : -1,
                 e->window_truncated, e->window_truncated_lines,
                 e->window_truncated_window);
      if (host_entry_is_output(e)) {
        char cmdbuf[200];
        char cwdbuf[160];
        char statusbuf[80];
        char errbuf[160];
        char exitbuf[32];
        char cmdexitbuf[32];

        log_escape_text(e->output_command, cmdbuf, sizeof(cmdbuf));
        log_escape_text(e->output_cwd, cwdbuf, sizeof(cwdbuf));
        log_escape_text(e->output_status, statusbuf, sizeof(statusbuf));
        log_escape_text(e->output_error, errbuf, sizeof(errbuf));
        if (e->output_has_exit_code)
          snprintf(exitbuf, sizeof(exitbuf), "%d", e->output_exit_code);
        else
          snprintf(exitbuf, sizeof(exitbuf), "-");
        if (e->output_has_command_exit_code)
          snprintf(cmdexitbuf, sizeof(cmdexitbuf), "%d",
                   e->output_command_exit_code);
        else
          snprintf(cmdexitbuf, sizeof(cmdexitbuf), "-");
        printf("info service_output view=%s kind=%s surface=%s command=\"%s\" "
               "cwd=%s status=%s exit=%s running=%d truncated=%d bytes=%d "
               "limit=%d timeout_ms=%d restored=%d lines=%d error=\"%s\" "
               "diagnostic_count=%d diagnostic_index=%d diagnostic_limit=%d "
               "diagnostics_truncated=%d interactive=%d busy=%d "
               "command_exit_code=%s%s\n",
               e->id ? e->id : "", e->kind ? e->kind : "",
               e->surface ? e->surface : "", cmdbuf, cwdbuf, statusbuf,
               exitbuf, e->output_running, e->output_truncated,
               e->output_bytes, e->output_limit, e->output_timeout_ms,
               e->output_restored, e->n_lines, errbuf,
               e->output_diagnostic_count, e->output_diagnostic_index,
               e->output_diagnostic_limit,
               e->output_diagnostics_truncated, e->output_interactive,
               e->output_busy, cmdexitbuf, wsuffix);
      }
      else if (e->surface && strcmp(e->surface, "dir") == 0) {
        char marks[512];
        char sortbuf[64];
        char filterbuf[512];
        char lwsuffix[128];

        format_marks(e, marks, sizeof(marks));
        log_escape_text(e->listing_sort, sortbuf, sizeof(sortbuf));
        log_escape_text(e->listing_filter, filterbuf, sizeof(filterbuf));
        lwsuffix[0] = '\0';
        if (h->opt.windowed_view && h->windowed_on)
          snprintf(lwsuffix, sizeof(lwsuffix),
                   " entries_window=%d entries_start=%d",
                   e->n_listing_entry_items, e->listing_entries_start);
        printf("info service_listing view=%s path=%s cursor=%d entries=%d "
               "lines=%d revision=%d invalidation=%s marks=%s selection=%s "
               "show_hidden=%d show_backups=%d hidden=%d backup=%d "
               "sort=%s filter=%s%s%s\n",
               e->id ? e->id : "", e->listing_path ? e->listing_path : "",
               e->listing_cursor, e->listing_entries, e->n_lines,
               e->listing_revision,
               e->listing_invalidation_mode ? e->listing_invalidation_mode : "",
               marks,
               e->listing_selection_path ? e->listing_selection_path : "",
               e->listing_show_hidden, e->listing_show_backups,
               e->listing_hidden_entries, e->listing_backup_entries,
               sortbuf, filterbuf, lwsuffix, wsuffix);
      }
      else if (e->has_builtin) {
        char btitle[160];
        char bmode[64];
        char bpol[64];

        log_escape_text(e->title, btitle, sizeof(btitle));
        log_escape_text(e->builtin_mode, bmode, sizeof(bmode));
        log_escape_text(e->builtin_restore_policy, bpol, sizeof(bpol));
        printf("info service_builtin view=%s kind=builtin surface=%s title=\"%s\" "
               "mode=%s restore_policy=%s editable=0%s\n",
               e->id ? e->id : "",
               e->builtin_surface ? e->builtin_surface
                                  : (e->surface ? e->surface : ""),
               btitle, bmode, bpol, wsuffix);
      }
      else if (host_entry_is_processes(e)) {
        const ServiceProcesses *pp = &e->processes;

        printf("info service_processes view=%s available=%d reason=%s "
               "state=%s stale=%d revision=%d rows=%d row_start=%d "
               "row_count=%d filtered_count=%d cursor=%d sort_key=%s "
               "sort_dir=%s filter_set=%d window_truncated=%d tasks=%d "
               "cpu_busy=%.2f command_mode=%s users=%d cpus=%d show_tree=%d "
               "paused=%d%s\n",
               e->id ? e->id : "", pp->available,
               pp->reason ? pp->reason : "",
               pp->summary_state ? pp->summary_state : "", pp->stale,
               pp->revision, pp->n_rows, pp->row_start, pp->row_count,
               pp->filtered_count, pp->cursor_row,
               pp->sort_key ? pp->sort_key : "",
               pp->sort_dir ? pp->sort_dir : "",
               pp->filter && pp->filter[0] ? 1 : 0, pp->window_truncated,
               pp->tasks_total, pp->cpu_busy_pct,
               pp->command_mode && pp->command_mode[0] ? pp->command_mode : "full",
               pp->users, pp->n_per_cpu, pp->show_tree, pp->paused, wsuffix);
      }
      else if (e->kind && strcmp(e->kind, "external-stream") == 0) {
        char errbuf[200];
        char qtitle[200];
        char agentbuf[160];
        char modelbuf[160];
        char providerbuf[160];
        char variantbuf[80];
        int qoptions = 0;
        int qi;

        log_escape_text(e->prompt_last, pl, sizeof(pl));
        log_escape_text(e->error, errbuf, sizeof(errbuf));
        log_escape_text(e->pending_question_title, qtitle, sizeof(qtitle));
        log_escape_text(e->agent, agentbuf, sizeof(agentbuf));
        log_escape_text(e->model, modelbuf, sizeof(modelbuf));
        log_escape_text(e->provider, providerbuf, sizeof(providerbuf));
        log_escape_text(e->variant, variantbuf, sizeof(variantbuf));
        {
          char codecfg[512];
          size_t cused = 0;

          codecfg[0] = '\0';
          if (agentbuf[0])
            cused += (size_t)snprintf(codecfg + cused,
                                      sizeof(codecfg) - cused,
                                      " agent=%s", agentbuf);
          if (modelbuf[0])
            cused += (size_t)snprintf(codecfg + cused,
                                      sizeof(codecfg) - cused,
                                      " model=%s", modelbuf);
          if (providerbuf[0])
            cused += (size_t)snprintf(codecfg + cused,
                                      sizeof(codecfg) - cused,
                                      " provider=%s", providerbuf);
          if (variantbuf[0])
            (void)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                           " variant=%s", variantbuf);
          for (qi = 0; qi < e->pending_question_data.n_fields; qi++)
            qoptions += e->pending_question_data.fields[qi].n_options;
          printf("info service_external view=%s session=%s parent=%s lane=%s "
                 "lane_kind=%s status=%s permission=%s prompt_active=%d "
                 "prompt_queued=%d prompt_last=\"%s\" surface=%s lines=%d "
                 "reattach=%s error=\"%s\" retry_attempt=%d net_stale=%d "
                 "question=%s question_title=\"%s\" "
                 "question_fields=%d question_options=%d%s%s\n",
                 e->id ? e->id : "", e->session_id ? e->session_id : "",
                 e->parent_session_id ? e->parent_session_id : "",
                 e->lane ? e->lane : "", e->lane_kind ? e->lane_kind : "",
                 e->status ? e->status : "",
                 e->pending_permission ? e->pending_permission : "",
                 e->prompt_active, e->prompt_queued, pl,
                 e->surface ? e->surface : "", e->n_lines,
                 e->reattach ? e->reattach : "", errbuf,
                 e->retry_attempt, e->net_stale,
                 e->pending_question ? e->pending_question : "", qtitle,
                 e->pending_question_data.n_fields, qoptions, codecfg,
                 wsuffix);
        }
        if (e->pending_question_data.id &&
            e->pending_question_data.id[0])
          host_log_service_question(e, &e->pending_question_data, 1);
        for (qi = 0; qi < e->n_questions; qi++) {
          const ServiceQuestion *q = &e->questions[qi];

          if (q->id && e->pending_question &&
              strcmp(q->id, e->pending_question) == 0)
            continue;
          host_log_service_question(e, q, 0);
        }
        host_log_service_question_list(e);
        if (e->action_open_path && e->action_open_path[0])
          printf("info service_action view=%s op=open-file path=%s line=%d col=%d\n",
                 e->id ? e->id : "", e->action_open_path,
                 e->action_open_line, e->action_open_col);
        if (e->n_rows > 0) {
          int selidx = host_code_row_selected_index(e);
          const ServiceRow *sr = host_code_selected_row(e);
          char selitem[200];
          char rowlabel[240];
          char rowtext[240];

          log_escape_text(e->n_selection_items > 0
                              ? e->selection_items[0] : "",
                          selitem, sizeof(selitem));
          log_escape_text(sr ? sr->action_label : "", rowlabel,
                          sizeof(rowlabel));
          log_escape_text(sr ? sr->text : "", rowtext, sizeof(rowtext));
          printf("info service_row_cursor view=%s session=%s "
                 "cursor_kind=%s cursor_row=%d cursor_row_id=%s "
                 "selection_kind=%s selection_row=%d selection_row_id=%s "
                 "selection_items=%d selection_item=\"%s\" selected=%d "
                 "rows=%d\n",
                 e->id ? e->id : "", e->session_id ? e->session_id : "",
                 e->row_cursor_kind ? e->row_cursor_kind : "",
                 e->row_cursor_row,
                 e->row_cursor_row_id ? e->row_cursor_row_id : "",
                 e->selection_kind ? e->selection_kind : "",
                 e->selection_row,
                 e->selection_row_id ? e->selection_row_id : "",
                 e->n_selection_items, selitem, selidx, e->n_rows);
          if (sr)
            printf("info service_row view=%s session=%s row=%d row_id=%s "
                   "kind=%s cells=%d actions=%d selected=1 action_op=%s "
                   "label=\"%s\" text=\"%s\"\n",
                   e->id ? e->id : "", e->session_id ? e->session_id : "",
                   selidx, sr->id ? sr->id : "",
                   sr->kind ? sr->kind : "", sr->n_cells, sr->n_actions,
                   sr->action_op ? sr->action_op : "", rowlabel, rowtext);
        }
      }
      else if (e->kind && strcmp(e->kind, "editable") == 0) {
        int poff = e->has_point_offset ? e->point_offset : -1;
        int dcol = host_service_cursor_display_col(h, v, e, NULL, NULL, NULL);

        printf("info service_surface view=%s kind=editable surface=%s "
               "buffer=%s modified=%d point_line=%d point_col=%d lines=%d%s "
               "point_offset=%d display_col=%d modified_on_disk=%d "
               "overwrite=%d\n",
               e->id ? e->id : "", e->surface ? e->surface : "",
               e->buffer_name ? e->buffer_name : "", e->modified,
               e->point_line, e->point_col, e->n_lines, wsuffix, poff, dcol,
               e->modified_on_disk ? 1 : 0, e->overwrite);
      }
    }
    printf("info service_domain attention=%d sessions=%d permission=%d "
           "question=%d tool_error=%d error=%d ready=%d files=%d\n",
           v->n_attention, v->n_sessions,
           service_attention_count(v, "permission"),
           service_attention_count(v, "question"),
           service_attention_count(v, "tool-error"),
           service_attention_count(v, "error"),
           service_attention_count(v, "ready"), v->n_files);
    for (i = 0; i < v->n_attention; i++) {
      const ServiceAttention *a = &v->attention[i];
      char title[200];
      char message[200];
      char ekind[80];
      char eid[256];
      char esession[160];
      char eview[160];
      char eaction[128];
      char erow[160];

      log_escape_text(a->title, title, sizeof(title));
      log_escape_text(a->message, message, sizeof(message));
      printf("info service_attention index=%d kind=%s id=%s session=%s "
             "view=%s action=%s row_id=%s title=\"%s\" message=\"%s\"\n",
             i, a->kind ? a->kind : "", a->id ? a->id : "",
             a->session ? a->session : "", a->view ? a->view : "",
             a->action ? a->action : "", a->row_id ? a->row_id : "",
             title, message);
      log_escape_text(a->kind, ekind, sizeof(ekind));
      log_escape_text(a->id, eid, sizeof(eid));
      log_escape_text(a->session, esession, sizeof(esession));
      log_escape_text(a->view, eview, sizeof(eview));
      log_escape_text(a->action, eaction, sizeof(eaction));
      log_escape_text(a->row_id, erow, sizeof(erow));
      printf("info service_attention_entry index=%d parsed_index=%d kind=%s "
             "id=%s title=\"%s\" session=%s view=%s message=\"%s\" action=%s "
             "row_id=%s has_index=%d\n",
             i, a->has_index ? a->index : -1, ekind, eid, title, esession,
             eview, message, eaction, erow, a->has_index);
    }
    for (i = 0; i < v->n_sessions; i++) {
      const ServiceSession *s = &v->sessions[i];
      char title[200];
      char agent[160];
      char model[160];
      char provider[160];
      char variant[80];
      char codecfg[512];
      size_t cused = 0;

      log_escape_text(s->title, title, sizeof(title));
      log_escape_text(s->agent, agent, sizeof(agent));
      log_escape_text(s->model, model, sizeof(model));
      log_escape_text(s->provider, provider, sizeof(provider));
      log_escape_text(s->variant, variant, sizeof(variant));
      codecfg[0] = '\0';
      if (model[0])
        cused += (size_t)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                                  " model=%s", model);
      if (provider[0])
        cused += (size_t)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                                  " provider=%s", provider);
      if (variant[0])
        (void)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                       " variant=%s", variant);
      printf("info service_session index=%d id=%s parent=%s lane=%s "
             "lane_kind=%s status=%s view=%s title=\"%s\" agent=%s%s\n",
             i, s->id ? s->id : "", s->parent_id ? s->parent_id : "",
             s->lane ? s->lane : "", s->lane_kind ? s->lane_kind : "",
             s->status ? s->status : "", s->view ? s->view : "", title,
             agent, codecfg);
    }
    for (i = 0; i < v->n_files; i++) {
      const ServiceFile *f = &v->files[i];
      char fpath[300];
      char fview[128];

      log_escape_text(f->path, fpath, sizeof(fpath));
      log_escape_text(f->view, fview, sizeof(fview));
      printf("info service_file index=%d path=\"%s\" view=%s modified=%d "
             "modified_on_disk=%d editable=%d\n",
             i, fpath, fview, f->modified, f->modified_on_disk, f->editable);
    }
    {
      int active = host_active_session_index(v);

      printf("info service_switcher count=%d active_session=%s "
             "active_index=%d\n",
             v->n_sessions,
             active >= 0 && v->sessions[active].id
                 ? v->sessions[active].id : "",
             active);
      for (i = 0; i < v->n_sessions; i++) {
        const ServiceSession *s = &v->sessions[i];
        char title[200];
        char agent[160];
        char model[160];
        char provider[160];
        char variant[80];
        char codecfg[512];
        size_t cused = 0;

        log_escape_text(s->title, title, sizeof(title));
        log_escape_text(s->agent, agent, sizeof(agent));
        log_escape_text(s->model, model, sizeof(model));
        log_escape_text(s->provider, provider, sizeof(provider));
        log_escape_text(s->variant, variant, sizeof(variant));
        codecfg[0] = '\0';
        if (model[0])
          cused += (size_t)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                                    " model=%s", model);
        if (provider[0])
          cused += (size_t)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                                    " provider=%s", provider);
        if (variant[0])
          (void)snprintf(codecfg + cused, sizeof(codecfg) - cused,
                         " variant=%s", variant);
        printf("info service_switcher_item index=%d id=%s title=\"%s\" "
               "agent=%s%s lane=%s lane_kind=%s view=%s status=%s active=%d\n",
               i, s->id ? s->id : "", title, agent, codecfg,
               s->lane ? s->lane : "", s->lane_kind ? s->lane_kind : "",
               s->view ? s->view : "", s->status ? s->status : "",
               i == active ? 1 : 0);
      }
    }
  }
  /* Flushed once per event-loop iteration (or by explicit startup/script/
   * error paths); avoid a flush syscall for every verbose view snapshot. */
}


/* M7-T22 bounded view-range fetch (cached client-side by view_id /
 * start_line / content_revision). Used only for viewport gaps caused by
 * shared-window budget truncation or a window that does not cover the pane
 * viewport; never called per frame in the normal case. */
static const ServiceRange *host_service_view_range_fetch(
    Host *h, const char *view_id, int rev, int start_line, int count) {
  const ServiceRange *cached;
  const ServiceRange *r = NULL;
  char err[256];
  char es[256];
  char vid[192];
  size_t bytes = 0;
  double t0;
  double ms;
  int rc;
  int cache_hit = 0;
  int i;

  if (!h || !h->svc || !h->windowed_on || !view_id || !view_id[0])
    return NULL;
  snprintf(vid, sizeof(vid), "%s", view_id);
  if (start_line < 0)
    start_line = 0;
  if (count < 1)
    count = 1;
  if (count > 256)
    count = 256;
  cached = service_client_cached_view_range(h->svc, vid, start_line, rev);
  if (cached && cached->requested_count >= count) {
    cache_hit = 1;
    r = cached;
  }
  else {
    t0 = now_ms();
    rc = service_client_view_range_fetch(h->svc, vid, start_line, count,
                                         rev, &r, err, sizeof(err));
    ms = now_ms() - t0;
    if (rc != 0) {
      log_escape_text(err, es, sizeof(es));
      printf("info service_range view=%s start_line=%d count=%d ok=0 "
             "revision=%d cache=0 ms=%.3f error=\"%s\"\n",
             vid, start_line, count, rev, ms, es);
      fflush(stdout);
      return NULL;
    }
    for (i = 0; i < r->n_lines; i++)
      if (r->lines && r->lines[i])
        bytes += strlen(r->lines[i]);
    printf("info service_range view=%s start_line=%d count=%d ok=1 lines=%d "
           "bytes=%zu line_count=%d revision=%d truncated=%d truncated_lines=%d "
           "truncated_window=%d cache=0 ms=%.3f\n",
           vid, r->start_line, count, r->n_lines, bytes, r->line_count,
           r->content_revision, r->truncated, r->truncated_lines,
           r->truncated_window, ms);
    fflush(stdout);
    return r;
  }
  for (i = 0; i < r->n_lines; i++)
    if (r->lines && r->lines[i])
      bytes += strlen(r->lines[i]);
  printf("info service_range view=%s start_line=%d count=%d ok=1 lines=%d "
         "bytes=%zu line_count=%d revision=%d truncated=%d truncated_lines=%d "
         "truncated_window=%d cache=%d ms=0.000\n",
         vid, r->start_line, count, r->n_lines, bytes, r->line_count,
         r->content_revision, r->truncated, r->truncated_lines,
         r->truncated_window, cache_hit);
  fflush(stdout);
  return r;
}


static void host_prefetch_window_gaps(Host *h) {
  int n;
  int i;

  if (!h || !h->svc || !h->windowed_on)
    return;
  n = service_client_view(h->svc)->n_panes;
  for (i = 0; i < n; i++) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p;
    const ServiceViewEntry *ae;
    char view_id[192];
    int rev;
    int rows;
    int first;
    int count;
    int coverage_start;
    int coverage_end;

    if (i >= v->n_panes)
      break;
    p = &v->panes[i];
    if (!p->view)
      continue;
    ae = service_view_find_entry(v, p->view);
    if (!ae || !ae->has_window || !ae->id || !ae->id[0])
      continue;
    rows = p->viewport_rows > 0
               ? p->viewport_rows
               : p->rows;
    if (rows < 1)
      rows = 1;
    first = p->first_line;
    if (first < 0)
      first = 0;
    count = rows > 256 ? 256 : rows;
    {
      int total = service_entry_line_count(ae);
      int want_end = first + count;

      if (total > 0 && first >= total)
        continue;
      if (total > 0 && want_end > total)
        want_end = total;
      if (want_end > first && want_end - first < count)
        count = want_end - first;
      coverage_start = ae->window_start_line;
      coverage_end = coverage_start + ae->n_lines;
      if (first >= coverage_start && want_end <= coverage_end)
        continue;
    }
    rev = service_entry_content_revision(ae);
    snprintf(view_id, sizeof(view_id), "%s", ae->id);
    (void)host_service_view_range_fetch(h, view_id, rev, first, count);
  }
}


/* Return a display line for a global line from the negotiated window, or
 * from a cached view-range gap fill; NULL if genuinely missing/truncated. */
const char *host_entry_line_for_render(Host *h,
                                               const ServiceViewEntry *ae,
                                               int global_line) {
  const char *line;

  if (!ae || global_line < 0)
    return NULL;
  line = service_entry_line_at(ae, global_line);
  if (line)
    return line;
  if (h && h->svc && h->windowed_on && ae->id) {
    const ServiceRange *r = service_client_range_for_line(
        h->svc, ae->id, global_line, service_entry_content_revision(ae));

    if (r && global_line >= r->start_line &&
        global_line < r->start_line + r->n_lines)
      return r->lines[global_line - r->start_line];
  }
  return NULL;
}


int host_pump_service(Host *h, int timeout_ms, int wait_idle) {
  int r;
  int view_updated = 0;
  int external = 0;
  int scroll_completed = 0;
  double pump_t0;
  double poll_t;
  double view_t;

  if (!h->svc)
    return 0;
  pump_t0 = now_ms();
  if (wait_idle) {
    r = service_client_wait_idle(h->svc, timeout_ms);
    if (r == 1) {
      printf("info warning=service_wait_timeout timeout_ms=%d outstanding=%d "
             "closed=%d\n",
             timeout_ms, service_client_outstanding(h->svc),
             service_client_closed(h->svc));
      fflush(stdout);
      return 0;
    }
  }
  else
    r = service_client_poll(h->svc, timeout_ms);
  poll_t = now_ms();
  if (r < 0) {
    host_input_abort(h, "service_closed");
    fprintf(stderr, "host: service connection closed\n");
    return -1;
  }
  scroll_completed = host_scroll_async_complete(h);
  host_search_poll(h);
  host_symbols_poll(h);
  host_man_poll(h);
  host_vc_poll(h);
  host_docker_poll(h);
  if (h->vc.have_result && h->vc.result.ok && h->vc.result.path &&
      h->vc.result.path[0])
    snprintf(h->vc.path, sizeof(h->vc.path), "%s", h->vc.result.path);

  if (service_client_view_updated(h->svc)) {
    uint64_t vh;

    /* Keep an active visual selection across service view updates: live
     * Code/session updates (including unrelated views) arrive continuously
     * and must not drop an in-progress drag or completed selection. The
     * selection stays anchored to its rendered screen coordinates and is
     * remapped to the current text on the next frame. */
    if (host_context_menu_active(h))
      host_context_menu_validate(h);
    if (host_special_suppress_close(h) == 0)
      host_special_sync_ui(h);
    host_prompt_owner_sync(h);
    view_updated = 1;
    host_pending_check_context(h);
    host_log_service_view(h);
    update_scroll(h);
    host_prefetch_window_gaps(h);
    vh = host_view_visual_hash(h);
    if (vh != 0 && h->view_visual_valid && vh == h->view_visual_hash) {
      /* View metadata changed but nothing visible in the active window did
       * (for example an inactive Dir/Code watcher refresh); skip redraw. */
    }
    else {
      h->view_visual_hash = vh;
      h->view_visual_valid = vh != 0;
      h->redraw_needed = 1;
      h->redraw_partial_ok = vh != 0 ? 1 : 0;
    }
  }
  if (scroll_completed && h->scroll_async_frame_sent && !h->redraw_needed)
    host_scroll_async_frame_release(h, view_updated ? "no_visual_change"
                                                    : "no_view_update");
  if (service_client_external_event(h->svc)) {
    external = 1;
    h->external_update = 1;
  }
  view_t = now_ms();
  host_input_pump(h, poll_t, view_t);
  host_code_thinking_sync(h);
  host_code_agent_recent_observe(h);
  host_cursor_refresh(h, "service");
  host_latency_pump_end(h, pump_t0, poll_t, view_t, view_updated, external);
  return 0;
}


static void usage(const char *argv0) {
  fprintf(stderr,
          "usage: %s [options] [FILE]\n"
          "  --exit-after-ready   present first frame and exit (benchmark mode)\n"
          "  --text STRING        scratch buffer text when no FILE (default: UTF-8 sample)\n"
          "  --font FAMILY        fontconfig family (default: \"DejaVu Sans Mono\")\n"
          "  --theme NAME         host color palette (default: dark; dark|light=solarized\n"
          "                       aliases; families solarized|modern|gruvbox|catppuccin|nord|\n"
          "                       tokyo|kanagawa|everforest; named variants like\n"
          "                       catppuccin-mocha|catppuccin-latte|tokyo-night|tokyo-day)\n"
          "  --no-syntax          disable all syntax coloring (plain render)\n"
          "  --no-restore-save    launcher skipped restore auto-save: keep the\n"
          "                       dirty-file guard on Restart instead of assuming\n"
          "                       the restart restore-save will preserve edits\n"
          "  --lexical-syntax     force M7-T13 lexical fallback (no tree-sitter)\n"
          "  --syntax-timeout-ms N tree-sitter parse/query timeout ms (0=off, default 100)\n"
          "  Languages: tree-sitter go/c/js/ts/python/json/sql/html/xml/make/cmake/css;\n"
          "  lexical fallback also shell/markdown/diff; detection by extension, plus\n"
          "  Makefile/GNUmakefile/makefile/BSDmakefile, CMakeLists.txt and *.cmake.in.\n"
          "  --windowed-view      opt into negotiated view_schema 2 windows (requires --socket)\n"
          "  --size PX            logical font pixel size (default: 16)\n"
          "  --line-height N      row line-height scale (default: 1.5; env TRICH_LINE_HEIGHT)\n"
          "  --width N --height N  preferred logical surface size (default: 1200x800)\n"
          "  --maximized          request maximized toplevel after initial configure\n"
          "  --fullscreen         request fullscreen toplevel after initial configure\n"
          "  --window-state-file PATH  write window state JSON on configure/exit (0600)\n"
          "  --profile-config FILE  load trich-init/v1 profile config (places/commands/bindings/options)\n"
          "  --history-file PATH  persistent prompt histories JSON (default per profile: <profile-dir>/hist.json; env TRICH_HISTORY_FILE)\n"
          "  --code-history-file PATH  persistent Code prompt/steer history (default: $XDG_STATE_HOME/trich/code-history)\n"
          "  --code-initial-history-file PATH  persistent initial Code prompt history (default: $XDG_STATE_HOME/trich/code-initial-history)\n"
          "  --samples-dir DIR    bundled samples directory (default: samples; env TRICH_SAMPLES_DIR)\n"
          "  --ppm PATH           write presented surface as P6 PPM\n"
          "  --primary-text TEXT  offer TEXT as PRIMARY selection while focused\n"
          "  --clipboard-text TEXT preseed CLIPBOARD text (fallback/headless)\n"
          "  --scenario FILE      run v0 scenario through host+core, presenting frames\n"
          "  --state PATH         write canonical .state after a scenario\n"
          "  --frame PATH         write canonical .frame after a scenario\n"
          "  --trace PATH         write canonical .trace after a scenario\n"
          "  --socket PATH        attach to an existing context service socket\n"
          "  --token-file PATH    capability token file (0600) for --socket\n"
          "  --host-token-file PATH  host capability token file (0600) enabling the\n"
          "                       processes/top capability in host mode (never logged)\n"
          "  --token-env VAR      capability token environment variable name\n"
          "  --role ROLE          hello role: read-only | edit | command (default edit)\n"
          "  --exit-after-seq N   client mode: exit after rendering view seq >= N\n"
          "  --exit-after-ms N    client mode: detach after N ms\n"
          "  --exit-on-external-update  client mode: exit after non-window update\n"
          "  --ppm-final          client mode: overwrite --ppm on each presented frame\n"
          "  --send-key SEQ       core/client mode: send a key event before first frame (repeatable)\n"
          "  --send-text TEXT     client mode: send a text event before first frame\n"
          "  --send-point OFFSET  client mode: send a pointer set-point event\n"
          "  --send-quit          client mode: send a quit event (context stays alive)\n"
          "  --script FILE        client mode: execute semantic window actions line by line\n"
          "                       (search UI: search open|query|path|mode|case|limit|timeout|submit|run|wait|next|prev|select|open-result|cancel|status)\n"
          "                       (man UI: man open [page [section]]|query|submit|run|wait|timeout|next|prev|section-next|section-prev|section|link-next|link-prev|open-link|scroll|refresh|cancel|close|status)\n"
          "                       (vc UI: vc open <info|status|log|diff> [path] [mode]|wait [ms]|timeout <ms>|next|prev|hunk <n>|open [n]|scroll up|down|page-up|page-down|top|bottom [n]|refresh|bury|cancel|close|status)\n"
          "                       (calendar: calendar open|close|bury|refresh|year|three|toggle|status|next|down|prev|up|page-down|page-up|top|home|bottom|end)\n"
          "                       (samples: samples open|status; opens samples Dir in the current pane)\n"
          "                       (test-buf: test-buf open|close|bury|status|refresh|move|next|prev|scroll N|page-down|page-up|top|bottom)\n"
          "                       (options UI: options open|list|next|prev|select <n|name>|toggle [name]|detail [name]|expand|collapse|refresh|close|status)\n"
          "                       (dir UI: dir refresh|up|back|move <d>|select <i>|sort <v>|filter <v>|open|create|mkdir|rename|copy|delete|mark|clear-marks|reveal|show-hidden [bool]|show-backups [bool]|chmod <mode> [path]|touch [path]|link <dest>|<target> <dest>)\n"
          "                       (top UI: top [split [vertical|horizontal]]|top-sort <key> [asc|desc]|top-filter <text>|top-clear-filter|top-move <delta>|top-select <row|id:<row_id>>|top-refresh|top-tick|top-signal [signal]|top-close|top-toggle-attribution [show|hide]|top-toggle-command [full|comm]|top-toggle-tree [on|off]|top-toggle-pause [on|off]|top-detail [close|next|prev|scroll N]|top-copy [pid|detail]|top-focus-session|top-open-log|top-log [close|next|prev|scroll N])\n"
          "                       (focused Dir keys/chords: n/p/Enter/^/g/F/m/u/U/t/s n/s s/s t/s h show hidden/s b show backups, M chmod prompt, l link prompt, T touch; command create file)\n"
          "                       (context menu: open [x y]|click <x> <y>|hover <x> <y>|select <i>|activate [i]|key <k>|next|prev|down|up|enter|submit|cancel|close|scroll <delta>|status; also right-click-at|right-down-at|right-up-at <x> <y>)\n"
          "  --ppm-step-dir DIR   client mode: write DIR/step-NN.ppm after each script step\n"
          "  Global page scroll: A-v/Page_Up/PageUp up, C-v/Page_Down/PageDown down\n"
          "  (commands scroll up/down; editable text buffers move point with the\n"
          "  viewport and preserve the display-column goal like Trich/CodeMirror;\n"
          "  non-editor views scroll the viewport only; focused Dir moves its point).\n"
          "  Recenter: C-l or A-x recenter centers the point line vertically in\n"
          "  editable/core text buffers (clamped, point offset unchanged); no-op\n"
          "  in non-editor views. A-x samples opens the bundled samples Dir in the\n"
          "  current pane; options overlay with A-x options).\n"
          "  Edit keys: A-d/A-Delete delete next word, A-Backspace/A-BS delete previous word,\n"
          "  A-c/A-l/A-u case word, A-t transpose words, C-x t transpose chars,\n"
          "  A-= count region, C-A-a/C-A-e top level start/end; A-,/A-. top/bottom\n"
          "  of the visible pane without scrolling (editable service/core and Dir\n"
          "  listing visible rows, excluding the pinned path header).\n"
          "  Horizontal scroll: C-x ,/C-x . step 8 display cells, C-x {/C-x } page;\n"
          "  horizontal wheel/touchpad or Shift+vertical wheel; script scroll-x <dx>,\n"
          "  scroll-to-x <x>, axis horizontal|axis-shift vertical <val>;\n"
          "  Ctrl+vertical wheel/touchpad zooms in/out (axis-ctrl vertical <val>).\n"
          "  Display cells: CJK/fullwidth/emoji 2 columns, combining/format marks 0,\n"
          "  tabs to 8-column stops; cursor/hscroll/click use host display columns.\n"
          "  Windowed clicks map locally by display cells; service view-point keeps\n"
          "  legacy 1-cell UTF-8-step semantics and is only a fallback.\n"
          "  --async-scroll       force frame-paced async service scroll pipeline\n"
          "  --dev-log            compact dev telemetry: service_dev/redraw/\n"
          "                       service_render timings + session/attention changes\n"
          "                       (launcher default); no full per-update snapshots\n"
          "  --verbose-log        full per-update/per-frame host diagnostics\n"
          "  --quiet-log          suppress per-frame/update hot-path logs and flushes\n"
          "  --full-redraw        diagnostic: disable partial dirty-row rendering\n"
          "  --verify-frame-parity  diagnostic: compare each attached shm buffer to the\n"
          "                       canonical canvas and report parity counters in latency samples\n"
          "  --latency-samples PATH  write compact JSONL interactive latency samples at exit\n"
          "  --latency-bench FILE    deterministic timed input actions in the event loop\n"
          "  --help               this message\n"
          "FILE opens in the core buffer editor. Interactive mode logs events;\n"
          "C-x C-c, Escape, or Ctrl+q exits. --socket makes the host a client of\n"
          "the Go context service: buffers/state stay in the service, the host\n"
          "renders structured view and sends semantic window events.\n",
          argv0);
}


static int parse_args(int argc, char **argv, Options *o) {
  int i;

  memset(o, 0, sizeof(*o));
  o->text = "Trich native host \xe2\x80\x94 shaping ok 0123"; /* em dash UTF-8 */
  o->font_family = "DejaVu Sans Mono";
  o->size_px = 16;
  o->line_height = 1.5;
  {
    const char *lh = getenv("TRICH_LINE_HEIGHT");

    if (lh && lh[0]) {
      char *end = NULL;
      double v = strtod(lh, &end);

      if (end && end != lh && *end == '\0' && v >= 1.0 && v <= 3.0)
        o->line_height = v;
    }
  }
  o->width = 1200;
  o->height = 800;
  o->role = "edit";
  o->syntax_timeout_ms = -1;

  for (i = 1; i < argc; i++) {
    if (strcmp(argv[i], "--exit-after-ready") == 0)
      o->exit_after_ready = 1;
    else if (strcmp(argv[i], "--help") == 0) {
      usage(argv[0]);
      exit(0);
    }
    else if (strcmp(argv[i], "--text") == 0 && i + 1 < argc)
      o->text = argv[++i];
    else if (strcmp(argv[i], "--font") == 0 && i + 1 < argc)
      o->font_family = argv[++i];
    else if (strcmp(argv[i], "--theme") == 0 && i + 1 < argc)
      o->theme = argv[++i];
    else if (strcmp(argv[i], "--no-syntax") == 0)
      o->no_syntax = 1;
    else if (strcmp(argv[i], "--no-restore-save") == 0)
      o->no_restore_save = 1;
    else if (strcmp(argv[i], "--lexical-syntax") == 0)
      o->lexical_syntax = 1;
    else if (strncmp(argv[i], "--lexical-syntax=", 17) == 0) {
      fprintf(stderr, "host: invalid --lexical-syntax value: %s (flag takes no value)\n",
              argv[i]);
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--syntax-timeout-ms") == 0) {
      char *end = NULL;
      long v;

      if (i + 1 >= argc) {
        fprintf(stderr, "host: --syntax-timeout-ms requires a value\n");
        usage(argv[0]);
        return -1;
      }
      v = strtol(argv[++i], &end, 10);
      if (end == argv[i] || *end != '\0' || v < 0 || v > 600000) {
        fprintf(stderr, "host: invalid --syntax-timeout-ms: %s (want 0..600000)\n",
                argv[i]);
        return -1;
      }
      o->syntax_timeout_ms = (int)v;
    }
    else if (strcmp(argv[i], "--windowed-view") == 0)
      o->windowed_view = 1;
    else if (strncmp(argv[i], "--windowed-view=", 16) == 0) {
      fprintf(stderr, "host: invalid --windowed-view value: %s (flag takes no value)\n",
              argv[i]);
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--size") == 0 && i + 1 < argc) {
      o->size_px = atoi(argv[++i]);
      o->size_px_explicit = 1;
    }
    else if (strcmp(argv[i], "--line-height") == 0 && i + 1 < argc) {
      char *end = NULL;
      double v = strtod(argv[++i], &end);

      if (!end || end == argv[i] || *end != '\0' || v < 1.0 || v > 3.0) {
        fprintf(stderr, "host: --line-height out of range (1.0..3.0)\n");
        return -1;
      }
      o->line_height = v;
    }
    else if (strcmp(argv[i], "--width") == 0 && i + 1 < argc)
      o->width = atoi(argv[++i]);
    else if (strcmp(argv[i], "--height") == 0 && i + 1 < argc)
      o->height = atoi(argv[++i]);
    else if (strcmp(argv[i], "--maximized") == 0)
      o->maximized = 1;
    else if (strcmp(argv[i], "--fullscreen") == 0)
      o->fullscreen = 1;
    else if (strcmp(argv[i], "--window-state-file") == 0 && i + 1 < argc) {
      o->window_state_file = argv[++i];
      if (o->window_state_file[0] == '\0') {
        fprintf(stderr, "host: --window-state-file requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--profile-config") == 0 && i + 1 < argc) {
      o->profile_config_path = argv[++i];
      if (o->profile_config_path[0] == '\0') {
        fprintf(stderr, "host: --profile-config requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--history-file") == 0 && i + 1 < argc) {
      o->history_file = argv[++i];
      if (o->history_file[0] == '\0') {
        fprintf(stderr, "host: --history-file requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--history-file") == 0) {
      fprintf(stderr, "host: --history-file requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--code-history-file") == 0 && i + 1 < argc) {
      o->code_history_file = argv[++i];
      if (o->code_history_file[0] == '\0') {
        fprintf(stderr, "host: --code-history-file requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--code-initial-history-file") == 0 &&
             i + 1 < argc) {
      o->code_initial_history_file = argv[++i];
      if (o->code_initial_history_file[0] == '\0') {
        fprintf(stderr, "host: --code-initial-history-file requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--profile-config") == 0) {
      fprintf(stderr, "host: --profile-config requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--samples-dir") == 0 && i + 1 < argc) {
      const unsigned char *p;

      o->samples_dir = argv[++i];
      if (o->samples_dir[0] == '\0') {
        fprintf(stderr, "host: --samples-dir requires a non-empty path\n");
        return -1;
      }
      if (strlen(o->samples_dir) >= HOST_SAMPLES_DIR_CAP) {
        fprintf(stderr, "host: --samples-dir path too long\n");
        return -1;
      }
      for (p = (const unsigned char *)o->samples_dir; *p; p++) {
        if (*p < 0x20 || *p == 0x7f) {
          fprintf(stderr, "host: --samples-dir path contains control bytes\n");
          return -1;
        }
      }
    }
    else if (strcmp(argv[i], "--samples-dir") == 0) {
      fprintf(stderr, "host: --samples-dir requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--ppm") == 0 && i + 1 < argc)
      o->ppm_path = argv[++i];
    else if (strcmp(argv[i], "--primary-text") == 0 && i + 1 < argc)
      o->primary_text = argv[++i];
    else if (strcmp(argv[i], "--clipboard-text") == 0 && i + 1 < argc)
      o->clipboard_text = argv[++i];
    else if (strcmp(argv[i], "--scenario") == 0 && i + 1 < argc)
      o->scenario_path = argv[++i];
    else if (strcmp(argv[i], "--state") == 0 && i + 1 < argc)
      o->state_path = argv[++i];
    else if (strcmp(argv[i], "--frame") == 0 && i + 1 < argc)
      o->frame_path = argv[++i];
    else if (strcmp(argv[i], "--trace") == 0 && i + 1 < argc)
      o->trace_path = argv[++i];
    else if (strcmp(argv[i], "--socket") == 0 && i + 1 < argc)
      o->socket_path = argv[++i];
    else if (strcmp(argv[i], "--token-file") == 0 && i + 1 < argc)
      o->token_file = argv[++i];
    else if (strcmp(argv[i], "--host-token-file") == 0 && i + 1 < argc) {
      o->host_token_file = argv[++i];
      if (o->host_token_file[0] == '\0') {
        fprintf(stderr, "host: --host-token-file requires a non-empty path\n");
        return -1;
      }
    }
    else if (strcmp(argv[i], "--host-token-file") == 0) {
      fprintf(stderr, "host: --host-token-file requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--token-env") == 0 && i + 1 < argc)
      o->token_env = argv[++i];
    else if (strcmp(argv[i], "--role") == 0 && i + 1 < argc)
      o->role = argv[++i];
    else if (strcmp(argv[i], "--send-key") == 0 && i + 1 < argc) {
      if (o->n_send_keys >= 64) {
        fprintf(stderr, "host: too many --send-key options\n");
        return -1;
      }
      o->send_keys[o->n_send_keys++] = argv[++i];
    }
    else if (strcmp(argv[i], "--send-text") == 0 && i + 1 < argc)
      o->send_text = argv[++i];
    else if (strcmp(argv[i], "--send-point") == 0 && i + 1 < argc) {
      o->send_point = strtol(argv[++i], NULL, 10);
      o->has_send_point = 1;
    }
    else if (strcmp(argv[i], "--send-quit") == 0)
      o->send_quit = 1;
    else if (strcmp(argv[i], "--exit-after-seq") == 0 && i + 1 < argc)
      o->exit_after_seq = atoi(argv[++i]);
    else if (strcmp(argv[i], "--exit-after-ms") == 0 && i + 1 < argc)
      o->exit_after_ms = atoi(argv[++i]);
    else if (strcmp(argv[i], "--exit-on-external-update") == 0)
      o->exit_on_external_update = 1;
    else if (strcmp(argv[i], "--ppm-final") == 0)
      o->ppm_final = 1;
    else if (strcmp(argv[i], "--script") == 0 && i + 1 < argc)
      o->script_path = argv[++i];
    else if (strcmp(argv[i], "--async-scroll") == 0)
      o->async_scroll = 1;
    else if (strcmp(argv[i], "--quiet-log") == 0)
      o->quiet_log = 1;
    else if (strcmp(argv[i], "--dev-log") == 0)
      o->dev_log = 1;
    else if (strcmp(argv[i], "--verbose-log") == 0) {
      o->quiet_log = 0;
      o->dev_log = 0;
    }
    else if (strcmp(argv[i], "--full-redraw") == 0)
      o->full_redraw = 1;
    else if (strcmp(argv[i], "--verify-frame-parity") == 0)
      o->verify_frame_parity = 1;
    else if (strncmp(argv[i], "--quiet-log=", 12) == 0) {
      fprintf(stderr, "host: invalid --quiet-log value: %s (flag takes no value)\n",
              argv[i]);
      usage(argv[0]);
      return -1;
    }
    else if (strncmp(argv[i], "--dev-log=", 10) == 0) {
      fprintf(stderr, "host: invalid --dev-log value: %s (flag takes no value)\n",
              argv[i]);
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--latency-samples") == 0 && i + 1 < argc)
      o->latency_samples_path = argv[++i];
    else if (strcmp(argv[i], "--latency-samples") == 0) {
      fprintf(stderr, "host: --latency-samples requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--latency-bench") == 0 && i + 1 < argc)
      o->latency_bench_path = argv[++i];
    else if (strcmp(argv[i], "--latency-bench") == 0) {
      fprintf(stderr, "host: --latency-bench requires a path\n");
      usage(argv[0]);
      return -1;
    }
    else if (strcmp(argv[i], "--ppm-step-dir") == 0 && i + 1 < argc)
      o->ppm_step_dir = argv[++i];
    else if (argv[i][0] == '-' && argv[i][1] != '\0') {
      fprintf(stderr, "host: unknown or incomplete option: %s\n", argv[i]);
      usage(argv[0]);
      return -1;
    }
    else if (!o->file_arg)
      o->file_arg = argv[i];
    else {
      fprintf(stderr, "host: unexpected argument: %s\n", argv[i]);
      usage(argv[0]);
      return -1;
    }
  }
  if (o->scenario_path && o->file_arg) {
    fprintf(stderr, "host: FILE and --scenario are mutually exclusive\n");
    return -1;
  }
  if (o->socket_path && o->scenario_path) {
    fprintf(stderr, "host: --socket and --scenario are mutually exclusive\n");
    return -1;
  }
  if (o->socket_path && o->file_arg) {
    fprintf(stderr, "host: FILE is not used with --socket (context owns buffers)\n");
    return -1;
  }
  if (o->socket_path && !o->token_file && !o->token_env) {
    fprintf(stderr, "host: --socket needs --token-file or --token-env\n");
    return -1;
  }
  if (!o->socket_path &&
      (o->token_file || o->token_env || o->host_token_file || o->exit_after_seq ||
       o->exit_after_ms || o->exit_on_external_update || o->ppm_final ||
       o->send_text || o->has_send_point || o->send_quit ||
       o->windowed_view || o->async_scroll)) {
    fprintf(stderr, "host: client options require --socket\n");
    return -1;
  }
  if (o->socket_path && strcmp(o->role, "read-only") != 0 &&
      strcmp(o->role, "edit") != 0 && strcmp(o->role, "command") != 0) {
    fprintf(stderr, "host: unsupported role for --socket: %s\n", o->role);
    return -1;
  }
  if (o->exit_after_seq < 0 || o->exit_after_ms < 0) {
    fprintf(stderr, "host: --exit-after-seq/--exit-after-ms must be non-negative\n");
    return -1;
  }
  if (o->theme && !host_theme_name_valid(o->theme)) {
    fprintf(stderr, "host: unsupported --theme: %s "
            "(want dark|light, a family name, or a named palette variant)\n",
            o->theme);
    return -1;
  }
  if (o->size_px < HOST_FONT_MIN_PX || o->size_px > HOST_FONT_MAX_PX) {
    fprintf(stderr, "host: --size out of range (6..128)\n");
    return -1;
  }
  if (o->width < 64 || o->width > 4096 || o->height < 32 || o->height > 4096) {
    fprintf(stderr, "host: surface size out of range\n");
    return -1;
  }
  return 0;
}


int host_goto_picker_move(Host *h, int delta, int page, const char *source);
int host_goto_picker_select(Host *h, int one_based_index,
                            const char *candidate_id, const char *source);
int host_goto_picker_cancel(Host *h, const char *source);
int host_goto_picker_activate(Host *h, const char *source);
int host_goto_picker_activate_mode(Host *h, const char *source, int split);

char *trim_script_rest(char *s) {
  while (*s == ' ' || *s == '\t')
    s++;
  {
    size_t n = strlen(s);

    while (n > 0 && (s[n - 1] == ' ' || s[n - 1] == '\t' ||
                     s[n - 1] == '\r' || s[n - 1] == '\n'))
      s[--n] = '\0';
  }
  return s;
}


int split_script_word(char **cursor, char *out, size_t cap) {
  char *p = *cursor;
  size_t n = 0;

  while (*p == ' ' || *p == '\t')
    p++;
  if (*p == '\0')
    return 0;
  while (*p && *p != ' ' && *p != '\t' && *p != '\r' && *p != '\n') {
    if (n + 1 < cap)
      out[n++] = *p;
    p++;
  }
  out[n] = '\0';
  *cursor = p;
  return 1;
}


char *unescape_script_text(const char *src, char *dst, size_t cap) {
  size_t n = 0;

  while (*src && n + 2 < cap) {
    if (*src == '\\' && src[1]) {
      src++;
      if (*src == 'n')
        dst[n++] = '\n';
      else if (*src == 't')
        dst[n++] = '\t';
      else if (*src == '\\')
        dst[n++] = '\\';
      else
        dst[n++] = *src;
      src++;
      continue;
    }
    dst[n++] = *src++;
  }
  dst[n] = '\0';
  return dst;
}


static int script_nonneg_int(const char *s) {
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


static int script_code_row_target_fields(const char *action, const char *kind,
                                         const char *val, char *fields,
                                         size_t cap) {
  char esc[512];

  if (!action || !kind || !val || !val[0])
    return -1;
  if (strcmp(kind, "index") == 0 || strcmp(kind, "row") == 0) {
    if (!script_nonneg_int(val))
      return -1;
    snprintf(fields, cap, "\"action\":\"%s\",\"index\":%d",
             action, (int)strtol(val, NULL, 10));
    return 0;
  }
  if (strcmp(kind, "row_id") == 0) {
    if (json_escape_string(val, esc, sizeof(esc)) != 0)
      return -1;
    snprintf(fields, cap, "\"action\":\"%s\",\"row_id\":\"%s\"",
             action, esc);
    return 0;
  }
  return -1;
}


static const char *resolve_script_view(const ServiceView *v, const char *target,
                                       char *buf, size_t cap) {
  int i;

  if (!target || !target[0])
    return NULL;
  if (service_view_find_entry(v, target)) {
    snprintf(buf, cap, "%s", target);
    return buf;
  }
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (e->session_id && strcmp(e->session_id, target) == 0 && e->id) {
      snprintf(buf, cap, "%s", e->id);
      return buf;
    }
    if (e->editable && e->buffer_name && strcmp(e->buffer_name, target) == 0 &&
        e->id) {
      snprintf(buf, cap, "%s", e->id);
      return buf;
    }
    if (e->surface && strcmp(e->surface, "dir") == 0 && e->listing_path &&
        strcmp(e->listing_path, target) == 0 && e->id) {
      snprintf(buf, cap, "%s", e->id);
      return buf;
    }
  }
  return NULL;
}


static int script_parse_double(char **cur, double *out) {
  char tok[64];
  char *end = NULL;
  double v;

  if (!split_script_word(cur, tok, sizeof(tok)))
    return 0;
  v = strtod(tok, &end);
  if (end == tok || *end != '\0' || !isfinite(v))
    return 0;
  *out = v;
  return 1;
}

static int script_parse_pointer_mods(char **cur, uint32_t *out_time,
                                     int *out_has_time, int *out_shift) {
  char tok[64];

  *out_time = 0;
  *out_has_time = 0;
  *out_shift = 0;
  while (split_script_word(cur, tok, sizeof(tok))) {
    size_t i;
    int digits = tok[0] != '\0';

    if (strcmp(tok, "shift") == 0 || strcmp(tok, "shift=1") == 0) {
      *out_shift = 1;
      continue;
    }
    if (strcmp(tok, "shift=0") == 0) {
      *out_shift = 0;
      continue;
    }
    for (i = 0; tok[i]; i++)
      if (tok[i] < '0' || tok[i] > '9')
        digits = 0;
    if (!*out_has_time && digits) {
      char *end = NULL;
      unsigned long v = strtoul(tok, &end, 10);

      if (end && *end == '\0' && v <= 0xffffffffUL) {
        *out_time = (uint32_t)v;
        *out_has_time = 1;
        continue;
      }
    }
    return 0;
  }
  return 1;
}

static int script_pointer_xy(char **cur, double *lx, double *ly) {
  if (!script_parse_double(cur, lx) || !script_parse_double(cur, ly))
    return 0;
  return 1;
}


static int run_script_command(Host *h, const char *cmd, char *rest) {
  const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;

  if (strcmp(cmd, "clipboard") == 0) {
    if (!host_clipboard_script(h, rest))
      return -1;
  }
  else if (strcmp(cmd, "theme") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (!host_theme_name_valid(action) && strcmp(action, "toggle") != 0 &&
        strcmp(action, "next") != 0 && strcmp(action, "cycle") != 0 &&
        strcmp(action, "previous") != 0 && strcmp(action, "prev") != 0)
      return -1;
    if (!host_theme_apply(h, action, "script"))
      return -1;
  }
  else if (strcmp(cmd, "assist") == 0) {
    if (!host_assist_script(h, rest, "script"))
      return -1;
  }
  else if (strcmp(cmd, "current-dir") == 0) {
    if (host_current_dir_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "syntax-cancel") == 0) {
    if (host_ts_cancel(h) != 0)
      return -1;
  }
  else if (strcmp(cmd, "syntax-wait") == 0) {
    char *c = rest;
    char tok[32];
    int timeout = 1000;
    int w;
    int ok;
    HostTsSlot *slot = host_ts_active_slot(h);

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (!script_nonneg_int(tok))
        return -1;
      timeout = atoi(tok);
    }
    if (timeout < 1)
      timeout = 1;
    if (timeout > HOST_SERVICE_WAIT_MS)
      timeout = HOST_SERVICE_WAIT_MS;
    if (!slot || !slot->bridge) {
      printf("info host_syntax_wait ok=1 pending=0 timeout_ms=%d "
             "reason=engine_unavailable\n", timeout);
      fflush(stdout);
      host_ts_poll_async(h);
      h->redraw_needed = 1;
    }
    else {
      w = trich_host_wait(slot->bridge, (uint32_t)timeout);
      ok = w == 0 ||
           (slot->cache_valid &&
            host_ts_key_same(slot->cache_doc_key, slot->cache_revision,
                             slot->cache_start, slot->cache_end,
                             slot->want_doc_key, slot->want_revision,
                             slot->want_start, slot->want_end)) ||
           (slot->fallback_valid &&
            host_ts_key_same(slot->fallback_doc_key, slot->fallback_revision,
                             slot->fallback_start, slot->fallback_end,
                             slot->want_doc_key, slot->want_revision,
                             slot->want_start, slot->want_end));
      printf("info host_syntax_wait ok=%d pending=%d timeout_ms=%d doc=%.*s "
             "revision=%llu window=%u:%u\n", ok ? 1 : 0,
             slot->req_pending ? 1 : 0, timeout, TRICH_HOST_DOC_KEY_MAX - 1,
             slot->want_valid ? slot->want_doc_key : "",
             (unsigned long long)(slot->want_valid ? slot->want_revision : 0),
             slot->want_valid ? slot->want_start : 0,
             slot->want_valid ? slot->want_end : 0);
      fflush(stdout);
      host_ts_poll_async(h);
      h->redraw_needed = 1;
    }
  }
  else if (strcmp(cmd, "key") == 0) {
    if (!host_apply_key_seq(h, rest))
      return -1;
  }
  else if (strcmp(cmd, "keys") == 0) {
    char *c = rest;

    while (c && *c) {
      char tok[160];
      char *start;
      size_t n;

      while (*c == ' ' || *c == '\t')
        c++;
      if (!*c)
        break;
      start = c;
      while (*c && *c != ' ' && *c != '\t')
        c++;
      n = (size_t)(c - start);
      if (n == 0 || n >= sizeof(tok))
        return -1;
      memcpy(tok, start, n);
      tok[n] = '\0';
      if (!host_apply_key_seq(h, tok))
        return -1;
    }
  }
  else if (strcmp(cmd, "rawkey") == 0) {
    char *c = rest;
    char ktok[32];
    char st[32];
    char *end = NULL;
    long keycode;
    uint32_t state;

    if (!split_script_word(&c, ktok, sizeof(ktok)) ||
        !split_script_word(&c, st, sizeof(st)))
      return -1;
    keycode = strtol(ktok, &end, 10);
    if (end == ktok || *end != '\0' || keycode < 0 || keycode > 32767)
      return -1;
    if (strcmp(st, "down") == 0 || strcmp(st, "pressed") == 0)
      state = WL_KEYBOARD_KEY_STATE_PRESSED;
    else if (strcmp(st, "up") == 0 || strcmp(st, "released") == 0)
      state = WL_KEYBOARD_KEY_STATE_RELEASED;
    else
      return -1;
    if (!host_ensure_xkb_keymap(h))
      return -1;
    handle_key_event(h, (uint32_t)keycode, state, 0);
  }
  else if (strcmp(cmd, "repeat-status") == 0) {
    host_repeat_status(h);
  }
  else if (strcmp(cmd, "repeat-tick") == 0) {
    host_repeat_tick(h, 1, "script");
  }
  else if (strcmp(cmd, "text") == 0) {
    char text[8192];

    unescape_script_text(rest, text, sizeof(text));
    if (!host_apply_text_input(h, text))
      return -1;
  }
  else if (strcmp(cmd, "point") == 0) {
    if (!host_apply_command(h, "set-point", rest))
      return -1;
  }
  else if (strcmp(cmd, "cursor-probe") == 0) {
    char *c = trim_script_rest(rest);
    char *end = NULL;
    double lx;
    double ly;

    lx = strtod(c, &end);
    if (end == c)
      return -1;
    c = end;
    while (*c == ' ' || *c == '\t')
      c++;
    ly = strtod(c, &end);
    if (end == c)
      return -1;
    host_cursor_probe(h, lx, ly);
  }
  else if (strcmp(cmd, "click") == 0) {
    char *c = rest;
    char pane_tok[128];
    char row_tok[32];
    char col_tok[32];
    const ServicePane *p = NULL;
    int row;
    int col;
    int has_tabs;
    int s = h->scale > 0 ? h->scale : 1;
    int bx;
    int by;
    int i;

    if (!split_script_word(&c, pane_tok, sizeof(pane_tok)) ||
        !split_script_word(&c, row_tok, sizeof(row_tok)) ||
        !split_script_word(&c, col_tok, sizeof(col_tok)))
      return -1;
    if (strcmp(pane_tok, "-") == 0 || strcmp(pane_tok, "active") == 0)
      p = service_active_pane(v);
    else {
      for (i = 0; i < v->n_panes; i++) {
        if (v->panes[i].id && strcmp(v->panes[i].id, pane_tok) == 0) {
          p = &v->panes[i];
          break;
        }
      }
    }
    if (!p || h->cell_w <= 0.0 || h->line_h <= 0)
      return -1;
    row = atoi(row_tok);
    col = atoi(col_tok);
    if (row < 0)
      row = 0;
    if (col < 0)
      col = 0;
    has_tabs = 0;
    {
      const ServiceViewEntry *sae = p->view
          ? service_view_find_entry(v, p->view) : NULL;
      int base_x0 = h->margin_px + (int)llround((double)p->x * h->cell_w) +
                    (sae && host_entry_is_code(sae)
                         ? HOST_CODE_TEXT_OFFSET_PX : 4) * s;
      int gutter_cols = host_entry_gutter_cols(h, sae);

      bx = host_gutter_text_x0(h, base_x0, gutter_cols) +
           (int)llround(((double)col + 0.5) * h->cell_w);
    }
    by = h->content_top +
         (int)llround(((double)p->y + host_pane_modeline_rows(h, p) +
                       (has_tabs ? 1 : 0) + (double)row + 0.5) * h->line_h);
    h->pointer_in = 1;
    h->pointer_x = (double)bx / (double)s;
    h->pointer_y = (double)by / (double)s;
    pointer_click(h, 0);
  }
  else if (strcmp(cmd, "click-gutter") == 0) {
    char *c = rest;
    char pane_tok[128];
    char row_tok[32];
    const ServicePane *p = NULL;
    int row = 0;
    int has_tabs;
    int s = h->scale > 0 ? h->scale : 1;
    int bx;
    int by;
    int i;

    if (!split_script_word(&c, pane_tok, sizeof(pane_tok)))
      return -1;
    if (split_script_word(&c, row_tok, sizeof(row_tok)))
      row = atoi(row_tok);
    if (row < 0)
      row = 0;
    if (strcmp(pane_tok, "-") == 0 || strcmp(pane_tok, "active") == 0)
      p = service_active_pane(v);
    else {
      for (i = 0; i < v->n_panes; i++) {
        if (v->panes[i].id && strcmp(v->panes[i].id, pane_tok) == 0) {
          p = &v->panes[i];
          break;
        }
      }
    }
    if (!p || h->cell_w <= 0.0 || h->line_h <= 0)
      return -1;
    {
      const ServiceViewEntry *sae = p->view
          ? service_view_find_entry(v, p->view) : NULL;
      int base_x0 = h->margin_px + (int)llround((double)p->x * h->cell_w) +
                    4 * s;
      int gutter_cols = host_entry_gutter_cols(h, sae);
      int gutter_w = gutter_cols > 0
          ? (int)llround((double)gutter_cols * h->cell_w) : 0;

      has_tabs = 0;
      bx = base_x0 + (gutter_w > 1 ? gutter_w / 2 : 1);
    }
    by = h->content_top +
         (int)llround(((double)p->y + host_pane_modeline_rows(h, p) +
                       (has_tabs ? 1 : 0) + (double)row + 0.5) * h->line_h);
    h->pointer_in = 1;
    h->pointer_x = (double)bx / (double)s;
    h->pointer_y = (double)by / (double)s;
    pointer_click(h, 0);
  }
  else if (strcmp(cmd, "restart") == 0) {
    (void)host_quit_request(h, 1, "script");
  }
  else if (strcmp(cmd, "toplevel-close") == 0) {
    host_toplevel_close_request(h);
  }
  else if (strcmp(cmd, "middle-click-at") == 0 ||
           strcmp(cmd, "middle-down-at") == 0 ||
           strcmp(cmd, "middle-up-at") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    (void)shift;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    if (strcmp(cmd, "middle-down-at") == 0)
      host_pointer_script_middle_down(h, lx, ly, time);
    else if (strcmp(cmd, "middle-up-at") == 0)
      host_pointer_script_middle_up(h, lx, ly, time);
    else
      host_pointer_script_middle_click(h, lx, ly, time);
  }
  else if (strcmp(cmd, "right-click-at") == 0 ||
           strcmp(cmd, "right-down-at") == 0 ||
           strcmp(cmd, "right-up-at") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    (void)shift;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    if (strcmp(cmd, "right-down-at") == 0)
      host_pointer_script_right_down(h, lx, ly, time);
    else if (strcmp(cmd, "right-up-at") == 0)
      host_pointer_script_right_up(h, lx, ly, time);
    else
      host_pointer_script_right_click(h, lx, ly, time);
  }
  else if (strcmp(cmd, "click-at") == 0 ||
           strcmp(cmd, "shift-click-at") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    if (strcmp(cmd, "shift-click-at") == 0)
      shift = 1;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    host_pointer_script_down(h, lx, ly, time, shift);
    host_pointer_script_up(h, lx, ly, time);
  }
  else if (strcmp(cmd, "pointer-down") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    host_pointer_script_down(h, lx, ly, time, shift);
  }
  else if (strcmp(cmd, "pointer-enter") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    host_pointer_script_enter(h, lx, ly);
  }
  else if (strcmp(cmd, "pointer-leave") == 0) {
    host_pointer_script_leave(h);
  }
  else if (strcmp(cmd, "pointer-move") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    (void)shift;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    host_pointer_script_move(h, lx, ly, time);
  }
  else if (strcmp(cmd, "pointer-up") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    (void)shift;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    host_pointer_script_up(h, lx, ly, time);
  }
  else if (strcmp(cmd, "drag-at") == 0) {
    char *c = trim_script_rest(rest);
    double x1;
    double y1;
    double x2;
    double y2;
    uint32_t time;
    int has_time;
    int shift;

    if (!script_parse_double(&c, &x1) || !script_parse_double(&c, &y1) ||
        !script_parse_double(&c, &x2) || !script_parse_double(&c, &y2))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    host_pointer_script_down(h, x1, y1, time, shift);
    host_pointer_script_move(h, x2, y2, time + 1);
    host_pointer_script_up(h, x2, y2, time + 1);
  }
  else if (strcmp(cmd, "double-click-at") == 0 ||
           strcmp(cmd, "triple-click-at") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;
    int count = strcmp(cmd, "triple-click-at") == 0 ? 3 : 2;
    int i;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    for (i = 0; i < count; i++) {
      host_pointer_script_down(h, lx, ly, time + (uint32_t)i, shift);
      host_pointer_script_up(h, lx, ly, time + (uint32_t)i);
    }
  }
  else if (strcmp(cmd, "multi-click-at") == 0) {
    char *c = trim_script_rest(rest);
    double lx;
    double ly;
    uint32_t time;
    int has_time;
    int shift;
    char count_tok[32];
    int count;
    int i;
    size_t j;

    if (!script_pointer_xy(&c, &lx, &ly))
      return -1;
    if (!split_script_word(&c, count_tok, sizeof(count_tok)))
      return -1;
    for (j = 0; count_tok[j]; j++)
      if (count_tok[j] < '0' || count_tok[j] > '9')
        return -1;
    count = atoi(count_tok);
    if (count < 1 || count > 3)
      return -1;
    if (!script_parse_pointer_mods(&c, &time, &has_time, &shift))
      return -1;
    if (!has_time)
      time = host_pointer_script_next_time(h);
    for (i = 0; i < count; i++) {
      host_pointer_script_down(h, lx, ly, time + (uint32_t)i, shift);
      host_pointer_script_up(h, lx, ly, time + (uint32_t)i);
    }
  }
  else if (strcmp(cmd, "click-control") == 0) {
    char *c = rest;
    char tok[32];
    int which = -1;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    if (strcmp(tok, "restart") == 0)
      which = 0;
    else if (strcmp(tok, "minimize") == 0)
      which = 1;
    else if (strcmp(tok, "maximize") == 0)
      which = 2;
    else if (strcmp(tok, "close") == 0)
      which = 3;
    if (strcmp(tok, "generation") == 0) {
      h->pointer_in = 1;
      host_generation_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else if (strcmp(tok, "calendar") == 0) {
      h->pointer_in = 1;
      host_calendar_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else if (strcmp(tok, "options") == 0) {
      h->pointer_in = 1;
      host_options_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else if (strcmp(tok, "split") == 0) {
      h->pointer_in = 1;
      host_split_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else if (strcmp(tok, "attention") == 0) {
      h->pointer_in = 1;
      host_attention_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else if (strcmp(tok, "assist") == 0) {
      h->pointer_in = 1;
      host_assist_control_center(h, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
    else {
      if (which < 0)
        return -1;
      h->pointer_in = 1;
      host_window_control_center(h, which, &h->pointer_x, &h->pointer_y);
      pointer_click(h, 0);
    }
  }

  else if (strcmp(cmd, "vc") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "open") == 0 || strcmp(action, "run") == 0) {
      char *arg = trim_script_rest(c);
      char act2[32] = "";
      char *probe = arg;
      char path[HOST_VC_PATH_CAP];
      char mode[16];
      char tok[32];
      int limit = 0;

      path[0] = '\0';
      mode[0] = '\0';
      if (split_script_word(&probe, act2, sizeof(act2)) &&
          (strcmp(act2, "info") == 0 || strcmp(act2, "status") == 0 ||
           strcmp(act2, "log") == 0 || strcmp(act2, "diff") == 0)) {
        if (split_script_word(&probe, tok, sizeof(tok)))
          snprintf(path, sizeof(path), "%s", tok);
        if (strcmp(act2, "diff") == 0 &&
            split_script_word(&probe, tok, sizeof(tok)))
          snprintf(mode, sizeof(mode), "%.15s", tok);
        else if (strcmp(act2, "log") == 0 && tok[0] &&
                 script_nonneg_int(tok))
          limit = atoi(tok);
        (void)host_vc_start(h, act2, path, mode, limit, "script");
      }
      else if (strcmp(action, "open") == 0) {
        int has_idx = 0;
        int idx = 0;

        if (split_script_word(&probe, tok, sizeof(tok))) {
          if (!script_nonneg_int(tok))
            return -1;
          idx = atoi(tok);
          has_idx = 1;
        }
        (void)host_vc_open_source(h, idx, has_idx, 0, "script");
      }
      else
        return -1;
    }
    else if (strcmp(action, "wait") == 0) {
      char tok[32];
      int timeout = HOST_SERVICE_WAIT_MS;
      double deadline;
      int ok;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!script_nonneg_int(tok))
          return -1;
        timeout = atoi(tok);
        if (timeout < 1)
          timeout = 1;
        if (timeout > 60000)
          timeout = 60000;
      }
      deadline = now_ms() + (double)timeout;
      for (;;) {
        int pending = h->vc.in_flight ||
                      (h->svc && service_client_vc_pending(h->svc) > 0);

        if (!pending)
          break;
        if (now_ms() >= deadline)
          break;
        if (host_pump_service(h, 10, 0) != 0)
          return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      host_vc_commit_pending_ui(h);
      ok = !h->vc.in_flight &&
           (!h->svc || service_client_vc_pending(h->svc) == 0);
      printf("info vc_wait ok=%d pending=%d timeout_ms=%d source=script\n",
             ok, h->vc.in_flight, timeout);
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "timeout") == 0 ||
             strcmp(action, "timeout-ms") == 0) {
      char tok[32];
      int val;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      val = atoi(tok);
      if (val < 1 || val > HOST_VC_MAX_TIMEOUT_MS)
        return -1;
      h->vc.timeout_ms = val;
      printf("info vc_option timeout_ms=%d event=script\n", val);
      fflush(stdout);
    }
    else if (strcmp(action, "next") == 0) {
      (void)host_vc_hunk_move(h, 1, "script");
    }
    else if (strcmp(action, "prev") == 0) {
      (void)host_vc_hunk_move(h, -1, "script");
    }
    else if (strcmp(action, "hunk") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      (void)host_vc_hunk_select(h, atoi(tok), "script");
    }
    else if (strcmp(action, "scroll") == 0) {
      char tok[32];
      char cnt[32];
      int unit = 1;
      int rows = host_vc_page_rows(h);
      int delta = 0;
      const char *kind = NULL;

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (split_script_word(&c, cnt, sizeof(cnt))) {
        if (!script_nonneg_int(cnt))
          return -1;
        unit = atoi(cnt);
        if (unit < 1)
          unit = 1;
      }
      if (strcmp(tok, "down") == 0 || strcmp(tok, "line-down") == 0) {
        kind = "line-down";
        delta = unit;
      }
      else if (strcmp(tok, "up") == 0 || strcmp(tok, "line-up") == 0) {
        kind = "line-up";
        delta = -unit;
      }
      else if (strcmp(tok, "page-down") == 0) {
        kind = "page-down";
        delta = rows * unit;
      }
      else if (strcmp(tok, "page-up") == 0) {
        kind = "page-up";
        delta = -rows * unit;
      }
      else if (strcmp(tok, "top") == 0) {
        host_vc_scroll_to(h, 0, "top", 0, "script");
        goto vc_script_done;
      }
      else if (strcmp(tok, "bottom") == 0) {
        host_vc_scroll_to(h, 0x7fffffff, "bottom", 0, "script");
        goto vc_script_done;
      }
      else
        return -1;
      host_vc_scroll_to(h, h->vc.scroll_top + delta, kind, delta, "script");
    }
    else if (strcmp(action, "refresh") == 0) {
      (void)host_vc_refresh(h, "script");
    }
    else if (strcmp(action, "cancel") == 0 ||
             strcmp(action, "close") == 0) {
      if (h->svc)
        host_builtin_close_ui(h, HOST_SPECIAL_VIEW_VC, "script", "close");
      else
        host_vc_cancel_ui(h, "script");
    }
    else if (strcmp(action, "bury") == 0) {
      host_special_dismiss_active(h, "script", "bury");
    }
    else if (strcmp(action, "status") == 0 ||
             strcmp(action, "status-log") == 0) {
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      host_vc_commit_pending_ui(h);
      host_vc_log_status(h, "script");
    }
    else if (strcmp(action, "diff") == 0 ||
             strcmp(action, "log") == 0 ||
             strcmp(action, "info") == 0) {
      (void)host_vc_start(h, action, "", "", 0, "script");
    }
    else
      return -1;
vc_script_done:
    h->redraw_needed = 1;
  }
  else if (strcmp(cmd, "man") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "open") == 0) {
      char *arg = trim_script_rest(c);

      if (!arg[0]) {
        host_man_show_or_prompt(h, "script");
      }
      else {
        char page[HOST_MAN_PAGE_CAP + 1];
        char section[HOST_MAN_SECTION_CAP + 1];
        const char *reason = NULL;

        if (host_man_parse_query(arg, page, sizeof(page), section,
                                 sizeof(section), &reason)) {
          host_man_start(h, page, section, "script");
        }
        else {
          printf("info man_result id=- ok=0 status=error code=invalid_request "
                 "reason=%s source=script\n",
                 reason ? reason : "invalid_page");
          fflush(stdout);
        }
      }
    }
    else if (strcmp(action, "query") == 0) {
      char *q = trim_script_rest(c);

      if (!q[0])
        return -1;
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "man-query") != 0)
        (void)host_man_open_prompt(h, "script");
      host_man_prompt_set_text(h, q, "edit");
    }
    else if (strcmp(action, "submit") == 0) {
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "man-query") != 0)
        return -1;
      host_man_submit_prompt(h, "script");
    }
    else if (strcmp(action, "run") == 0) {
      char *arg = trim_script_rest(c);
      char page[HOST_MAN_PAGE_CAP + 1];
      char section[HOST_MAN_SECTION_CAP + 1];
      const char *reason = NULL;

      if (!arg[0])
        return -1;
      if (host_man_parse_query(arg, page, sizeof(page), section,
                               sizeof(section), &reason)) {
        host_man_start(h, page, section, "script");
      }
      else {
        printf("info man_result id=- ok=0 status=error code=invalid_request "
               "reason=%s source=script\n",
               reason ? reason : "invalid_page");
        fflush(stdout);
      }
    }
    else if (strcmp(action, "wait") == 0) {
      char tok[32];
      int timeout = HOST_SERVICE_WAIT_MS;
      double deadline;
      int ok;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!script_nonneg_int(tok))
          return -1;
        timeout = atoi(tok);
        if (timeout < 1)
          timeout = 1;
        if (timeout > 60000)
          timeout = 60000;
      }
      deadline = now_ms() + (double)timeout;
      for (;;) {
        int pending = h->man.in_flight ||
                      (h->svc && service_client_man_pending(h->svc) > 0);

        if (!pending)
          break;
        if (now_ms() >= deadline)
          break;
        if (host_pump_service(h, 10, 0) != 0)
          return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      ok = !h->man.in_flight &&
           (!h->svc || service_client_man_pending(h->svc) == 0);
      printf("info man_wait ok=%d pending=%d timeout_ms=%d source=script\n",
             ok, h->man.in_flight, timeout);
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "timeout") == 0 ||
             strcmp(action, "timeout-ms") == 0) {
      char tok[32];
      int v;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      v = atoi(tok);
      if (v < 1 || v > HOST_MAN_MAX_TIMEOUT_MS)
        return -1;
      h->man.timeout_ms = v;
      printf("info man_option timeout_ms=%d event=script\n", v);
      fflush(stdout);
    }
    else if (strcmp(action, "next") == 0 ||
             strcmp(action, "section-next") == 0) {
      host_man_section_move(h, 1, "script");
    }
    else if (strcmp(action, "prev") == 0 ||
             strcmp(action, "section-prev") == 0) {
      host_man_section_move(h, -1, "script");
    }
    else if (strcmp(action, "section") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      host_man_section_select(h, atoi(tok), "script");
    }
    else if (strcmp(action, "link-next") == 0) {
      host_man_link_move(h, 1, "script");
    }
    else if (strcmp(action, "link-prev") == 0) {
      host_man_link_move(h, -1, "script");
    }
    else if (strcmp(action, "open-link") == 0) {
      char tok[32];
      int has_idx = 0;
      int idx = 0;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!script_nonneg_int(tok))
          return -1;
        idx = atoi(tok);
        has_idx = 1;
      }
      (void)host_man_open_link(h, idx, has_idx, "script");
    }
    else if (strcmp(action, "scroll") == 0) {
      char tok[32];
      char cnt[32];
      int unit = 1;
      int rows = host_man_page_rows(h);
      int delta = 0;
      const char *kind = NULL;

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (split_script_word(&c, cnt, sizeof(cnt))) {
        if (!script_nonneg_int(cnt))
          return -1;
        unit = atoi(cnt);
        if (unit < 1)
          unit = 1;
      }
      if (strcmp(tok, "down") == 0 || strcmp(tok, "line-down") == 0) {
        kind = "line-down";
        delta = unit;
      }
      else if (strcmp(tok, "up") == 0 || strcmp(tok, "line-up") == 0) {
        kind = "line-up";
        delta = -unit;
      }
      else if (strcmp(tok, "page-down") == 0) {
        kind = "page-down";
        delta = rows * unit;
      }
      else if (strcmp(tok, "page-up") == 0) {
        kind = "page-up";
        delta = -rows * unit;
      }
      else if (strcmp(tok, "top") == 0) {
        host_man_scroll_to(h, 0, "top", 0, "script");
        h->redraw_needed = 1;
        goto man_script_done;
      }
      else if (strcmp(tok, "bottom") == 0) {
        host_man_scroll_to(h, 0x7fffffff, "bottom", 0, "script");
        h->redraw_needed = 1;
        goto man_script_done;
      }
      else if (tok[0] == '-' || (tok[0] >= '0' && tok[0] <= '9')) {
        kind = atoi(tok) >= 0 ? "line-down" : "line-up";
        delta = atoi(tok) * unit;
      }
      else
        return -1;
      host_man_scroll_to(h, h->man.scroll_top + delta, kind, delta, "script");
    }
    else if (strcmp(action, "refresh") == 0) {
      (void)host_man_refresh(h, "script");
    }
    else if (strcmp(action, "cancel") == 0 ||
             strcmp(action, "close") == 0) {
      if (h->svc && (host_man_active(h) || h->man.in_flight))
        host_builtin_close_ui(h, HOST_SPECIAL_VIEW_MAN, "script", "close");
      else
        host_man_cancel_ui(h, "script");
    }
    else if (strcmp(action, "bury") == 0) {
      host_special_dismiss_active(h, "script", "bury");
    }
    else if (strcmp(action, "status") == 0) {
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      host_man_log_status(h, "script");
    }
    else
      return -1;
man_script_done:
    h->redraw_needed = 1;
  }
  else if (strcmp(cmd, "samples") == 0) {
    if (host_samples_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "markdown") == 0 ||
           strcmp(cmd, "open-markdown") == 0) {
    char *c = rest;
    char action[64];
    char path[1024];
    char open_in[32];
    char orient[32];
    char flag[32];
    int replace = 1;

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(cmd, "open-markdown") == 0) {
      snprintf(path, sizeof(path), "%s", action);
      action[0] = 'o';
      action[1] = 'p';
      action[2] = 'e';
      action[3] = 'n';
      action[4] = '\0';
    }
    if (strcmp(action, "open") == 0) {
      if (strcmp(cmd, "open-markdown") != 0) {
        if (!split_script_word(&c, path, sizeof(path)))
          return -1;
      }
      open_in[0] = '\0';
      orient[0] = '\0';
      while (split_script_word(&c, flag, sizeof(flag))) {
        if (strcmp(flag, "current") == 0 || strcmp(flag, "split") == 0)
          snprintf(open_in, sizeof(open_in), "%s", flag);
        else if (strcmp(flag, "vertical") == 0 ||
                 strcmp(flag, "horizontal") == 0)
          snprintf(orient, sizeof(orient), "%s", flag);
        else if (strcmp(flag, "replace") == 0)
          replace = 1;
        else if (strcmp(flag, "noreplace") == 0)
          replace = 0;
        else
          return -1;
      }
      if (!host_markdown_open_path(h, path, open_in, orient, replace,
                                   "script"))
        return -1;
    }
    else if (strcmp(cmd, "markdown") == 0) {
      char *orig = rest;

      /* Re-run full action parser including status/render/edit/etc. */
      if (strcmp(action, "open") != 0) {
        if (host_markdown_script(h, orig) != 0)
          return -1;
      }
    }
  }
  else if (strcmp(cmd, "rich") == 0) {
    if (!host_markdown_render_current(h, "script"))
      return -1;
  }
  else if (strcmp(cmd, "markdown-edit") == 0) {
    if (!host_markdown_edit_action(h, "script"))
      return -1;
  }
  else if (strcmp(cmd, "markdown-reload") == 0) {
    if (!host_markdown_reload(h, "script"))
      return -1;
  }
  else if (strcmp(cmd, "markdown-link") == 0) {
    char tok[64];
    char *c = rest;
    char *end = NULL;
    long n;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    if (strcmp(tok, "next") == 0) {
      (void)host_markdown_link_move(h, 1, "script");
    }
    else if (strcmp(tok, "prev") == 0) {
      (void)host_markdown_link_move(h, -1, "script");
    }
    else {
      n = strtol(tok, &end, 10);
      if (!end || *end != '\0' || n < 0)
        return -1;
      /* Broken/escaping links are safe structured errors/no-ops; keep the
       * script sequence deterministic and report ok=0 in the step log. */
      (void)host_markdown_open_link(h, (int)n, 1, "script");
    }
  }
  else if (strcmp(cmd, "disk-popup") == 0) {
    if (host_disk_popup_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "context-menu") == 0) {
    if (host_context_menu_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "options") == 0) {
    if (host_options_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "buffers") == 0) {
    if (host_buffers_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "compare") == 0) {
    if (host_compare_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "code-sessions") == 0 ||
           strcmp(cmd, "code sessions") == 0) {
    if (host_code_sessions_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "attention-buffer") == 0) {
    if (host_attention_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "describe-buffer") == 0) {
    if (host_describe_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "about") == 0) {
    if (host_about_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "test-buf") == 0 || strcmp(cmd, "testbuf") == 0) {
    if (host_test_buf_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "describe-command") == 0) {
    if (host_describe_command_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "describe-bindings") == 0) {
    if (host_describe_bindings_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "messages") == 0) {
    if (host_messages_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "docker") == 0) {
    if (host_docker_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "ascii") == 0) {
    if (host_ascii_view_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "calendar") == 0) {
    if (host_calendar_view_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "cuts") == 0) {
    if (host_cuts_view_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "yell") == 0) {
    char *t = trim_script_rest(rest);
    char plain[1024];

    unescape_script_text(t, plain, sizeof(plain));
    host_yell(h, "script", plain[0] ? plain : "Test of Mess.yell");
  }
  else if (strcmp(cmd, "say") == 0) {
    char *t = trim_script_rest(rest);
    char plain[1024];

    unescape_script_text(t, plain, sizeof(plain));
    host_say(h, "script", plain[0] ? plain : "Test of Mess.say");
  }
  else if (strcmp(cmd, "symbols") == 0 ||
           strcmp(cmd, "workspace-symbol") == 0 ||
           strcmp(cmd, "workspace-symbols") == 0 ||
           strcmp(cmd, "references") == 0) {
    if (host_symbols_script(h, cmd, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "view-search") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "status") == 0) {
      host_view_search_log_status(h, "script");
    }
    else if (strcmp(action, "wait") == 0) {
      char tok[32];
      int timeout = HOST_SERVICE_WAIT_MS;
      double deadline;
      int ok;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!script_nonneg_int(tok))
          return -1;
        timeout = atoi(tok);
        if (timeout < 1)
          timeout = 1;
        if (timeout > 60000)
          timeout = 60000;
      }
      deadline = now_ms() + (double)timeout;
      for (;;) {
        int pending = h->view_search.in_flight ||
                      (h->svc &&
                       service_client_workspace_search_pending(h->svc) > 0);

        if (!pending)
          break;
        if (now_ms() >= deadline)
          break;
        if (host_pump_service(h, 10, 0) != 0)
          return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      ok = !h->view_search.in_flight &&
           (!h->svc ||
            service_client_workspace_search_pending(h->svc) == 0);
      printf("info view_search_wait ok=%d pending=%d timeout_ms=%d "
             "source=script\n",
             ok, h->view_search.in_flight, timeout);
      fflush(stdout);
      host_view_search_log_status(h, "script");
      h->redraw_needed = 1;
    }
    else
      return -1;
  }
  else if (strcmp(cmd, "search") == 0 ||
           strcmp(cmd, "workspace-search") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "open") == 0) {
      int regex = h->search.prompt_regex ? 1 : 0;
      int kind = HOST_SEARCH_KIND_FILES;
      int recurse = 1;
      char tok[32];

      while (split_script_word(&c, tok, sizeof(tok))) {
        if (strcmp(tok, "literal") == 0)
          regex = 0;
        else if (strcmp(tok, "regex") == 0)
          regex = 1;
        else if (strcmp(tok, "buffers") == 0)
          kind = HOST_SEARCH_KIND_BUFFERS;
        else if (strcmp(tok, "lines") == 0)
          kind = HOST_SEARCH_KIND_LINES;
        else if (strcmp(tok, "files") == 0)
          kind = HOST_SEARCH_KIND_FILES;
        else if (strcmp(tok, "recurse") == 0 ||
                 strcmp(tok, "recursive") == 0)
          recurse = 1;
        else if (strcmp(tok, "norecurse") == 0 ||
                 strcmp(tok, "nonrecursive") == 0)
          recurse = 0;
        else if (strcmp(tok, "case") == 0 || strcmp(tok, "sensitive") == 0)
          h->search.case_sensitive = 1;
        else if (strcmp(tok, "nocase") == 0 ||
                 strcmp(tok, "insensitive") == 0)
          h->search.case_sensitive = 0;
        else
          return -1;
      }
      host_search_open_prompt_kind(h, kind, regex, recurse, "script");
    }
    else if (strcmp(action, "scope") == 0 ||
             strcmp(action, "kind") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (strcmp(tok, "files") == 0)
        h->search.kind = HOST_SEARCH_KIND_FILES;
      else if (strcmp(tok, "buffers") == 0)
        h->search.kind = HOST_SEARCH_KIND_BUFFERS;
      else if (strcmp(tok, "lines") == 0)
        h->search.kind = HOST_SEARCH_KIND_LINES;
      else
        return -1;
    }
    else if (strcmp(action, "recurse") == 0 ||
             strcmp(action, "recursive") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (strcmp(tok, "on") == 0 || strcmp(tok, "true") == 0 ||
          strcmp(tok, "1") == 0)
        h->search.recurse = 1;
      else if (strcmp(tok, "off") == 0 || strcmp(tok, "false") == 0 ||
               strcmp(tok, "0") == 0)
        h->search.recurse = 0;
      else
        return -1;
    }
    else if (strcmp(action, "rerun") == 0) {
      if (!host_search_rerun(h, "script"))
        return -1;
    }
    else if (strcmp(action, "open-other") == 0) {
      if (!host_search_open_selected_other(h, "script"))
        return -1;
    }
    else if (strcmp(action, "history") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (strcmp(tok, "prev") == 0)
        host_search_history_recall(h, -1);
      else if (strcmp(tok, "next") == 0)
        host_search_history_recall(h, 1);
      else
        return -1;
    }
    else if (strcmp(action, "query") == 0) {
      char *q = trim_script_rest(c);

      if (!q[0])
        return -1;
      if (!h->host_prompt_active ||
          (strcmp(h->host_prompt_kind, "search-query") != 0 &&
           strcmp(h->host_prompt_kind, "search-path") != 0))
        host_search_open_prompt_kind(h, h->search.kind,
                                     h->search.prompt_regex,
                                     h->search.recurse, "script");
      if (strcmp(h->host_prompt_kind, "search-path") == 0) {
        snprintf(h->search.query, sizeof(h->search.query), "%s", q);
        host_prompt_open(h, "search-query", "", "", "", q);
      }
      else
        host_search_set_prompt_text(h, q, "edit");
    }
    else if (strcmp(action, "path") == 0 ||
             strcmp(action, "dir") == 0 ||
             strcmp(action, "subdir") == 0) {
      char *p = trim_script_rest(c);
      char esc[512];

      snprintf(h->search.path, sizeof(h->search.path), "%s",
               p[0] ? p : ".");
      if (h->host_prompt_active &&
          strcmp(h->host_prompt_kind, "search-path") == 0)
        host_search_set_prompt_text(h, h->search.path, "edit");
      log_escape_text(h->search.path, esc, sizeof(esc));
      printf("info search_option path=\"%s\" event=script\n", esc);
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "mode") == 0 ||
             strcmp(action, "regex") == 0 ||
             strcmp(action, "literal") == 0) {
      char tok[32];
      int regex;

      if (strcmp(action, "regex") == 0)
        regex = 1;
      else if (strcmp(action, "literal") == 0)
        regex = 0;
      else {
        if (!split_script_word(&c, tok, sizeof(tok)))
          return -1;
        if (strcmp(tok, "literal") == 0)
          regex = 0;
        else if (strcmp(tok, "regex") == 0)
          regex = 1;
        else
          return -1;
      }
      h->search.prompt_regex = regex;
      h->search.regex = regex;
      printf("info search_option mode=%s event=script\n",
             regex ? "regex" : "literal");
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "case") == 0 ||
             strcmp(action, "case-sensitive") == 0 ||
             strcmp(action, "ignore-case") == 0) {
      char tok[32];

      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (strcmp(tok, "sensitive") == 0 || strcmp(tok, "case") == 0 ||
          strcmp(tok, "on") == 0 || strcmp(tok, "yes") == 0 ||
          strcmp(tok, "1") == 0)
        h->search.case_sensitive = 1;
      else if (strcmp(tok, "insensitive") == 0 ||
               strcmp(tok, "nocase") == 0 || strcmp(tok, "off") == 0 ||
               strcmp(tok, "no") == 0 || strcmp(tok, "0") == 0)
        h->search.case_sensitive = 0;
      else
        return -1;
      printf("info search_option case_sensitive=%d event=script\n",
             h->search.case_sensitive);
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "limit") == 0 ||
             strcmp(action, "max") == 0) {
      char tok[32];
      int v;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      v = atoi(tok);
      if (v < 1 || v > 1000)
        return -1;
      h->search.max_results = v;
      printf("info search_option limit=%d event=script\n", v);
      fflush(stdout);
    }
    else if (strcmp(action, "timeout") == 0 ||
             strcmp(action, "timeout-ms") == 0) {
      char tok[32];
      int v;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      v = atoi(tok);
      if (v < 1 || v > 30000)
        return -1;
      h->search.timeout_ms = v;
      printf("info search_option timeout_ms=%d event=script\n", v);
      fflush(stdout);
    }
    else if (strcmp(action, "submit") == 0) {
      if (!h->host_prompt_active ||
          (strcmp(h->host_prompt_kind, "search-query") != 0 &&
           strcmp(h->host_prompt_kind, "search-path") != 0))
        return -1;
      host_prompt_submit(h);
    }
    else if (strcmp(action, "run") == 0) {
      char *q = trim_script_rest(c);

      if (!q[0] || strlen(q) > HOST_SEARCH_QUERY_CAP)
        return -1;
      snprintf(h->search.query, sizeof(h->search.query), "%s", q);
      if (h->host_prompt_active)
        host_prompt_clear(h, "cancel");
      (void)host_search_start(h, "script");
    }
    else if (strcmp(action, "wait") == 0) {
      char tok[32];
      int timeout = HOST_SERVICE_WAIT_MS;
      double deadline;
      int ok;

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (!script_nonneg_int(tok))
          return -1;
        timeout = atoi(tok);
        if (timeout < 1)
          timeout = 1;
        if (timeout > 60000)
          timeout = 60000;
      }
      deadline = now_ms() + (double)timeout;
      for (;;) {
        int pending = h->search.in_flight ||
                      (h->svc &&
                       service_client_workspace_search_pending(h->svc) > 0);

        if (!pending)
          break;
        if (now_ms() >= deadline)
          break;
        if (host_pump_service(h, 10, 0) != 0)
          return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      ok = !h->search.in_flight &&
           (!h->svc ||
            service_client_workspace_search_pending(h->svc) == 0);
      printf("info search_wait ok=%d pending=%d timeout_ms=%d source=script\n",
             ok, h->search.in_flight, timeout);
      fflush(stdout);
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "next") == 0 ||
             strcmp(action, "prev") == 0) {
      host_search_move(h, strcmp(action, "next") == 0 ? 1 : -1, "script");
    }
    else if (strcmp(action, "select") == 0) {
      char tok[32];
      int idx;

      if (!split_script_word(&c, tok, sizeof(tok)) ||
          !script_nonneg_int(tok))
        return -1;
      idx = atoi(tok);
      host_search_select_index(h, idx, "script");
    }
    else if (strcmp(action, "open-result") == 0 ||
             strcmp(action, "open") == 0) {
      char tok[32];
      int has_idx = 0;
      int idx = 0;

      if (strcmp(action, "open-result") == 0) {
        if (split_script_word(&c, tok, sizeof(tok))) {
          if (!script_nonneg_int(tok))
            return -1;
          idx = atoi(tok);
          has_idx = 1;
        }
        if (has_idx)
          host_search_select_index(h, idx, "script");
        if (!host_search_open_selected(h, "script"))
          return -1;
      }
      else
        return -1;
    }
    else if (strcmp(action, "cancel") == 0 ||
             strcmp(action, "close") == 0) {
      host_search_cancel_ui(h, "script");
    }
    else if (strcmp(action, "status") == 0) {
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
      host_search_log_status(h, "script");
    }
    else
      return -1;
    h->redraw_needed = 1;
  }
  else if (strcmp(cmd, "save") == 0) {
    char path[512];
    char tok[64];
    char *c = rest;
    int overwrite = 0;

    path[0] = '\0';
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "overwrite") == 0 || strcmp(tok, "true") == 0 ||
          strcmp(tok, "1") == 0)
        overwrite = 1;
      else {
        snprintf(path, sizeof(path), "%s", tok);
        if (split_script_word(&c, tok, sizeof(tok)) &&
            (strcmp(tok, "overwrite") == 0 || strcmp(tok, "true") == 0 ||
             strcmp(tok, "1") == 0))
          overwrite = 1;
      }
    }
    if (!host_send_save_request(h, "script", overwrite,
                                 path[0] ? path : NULL))
      return -1;
  }
  else if (strcmp(cmd, "save-as") == 0) {
    char *c = rest;
    char path[1024];
    char tok[32];
    char esc_path[2048];
    char esc_view[256];
    char fields[4096];
    int overwrite = 0;
    const ServiceViewEntry *e = host_focused_entry(h);

    if (!split_script_word(&c, path, sizeof(path)))
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "overwrite") == 0 || strcmp(tok, "true") == 0 ||
          strcmp(tok, "1") == 0)
        overwrite = 1;
      else
        return -1;
    }
    if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"overwrite\":%s", esc_path,
             overwrite ? "true" : "false");
    if (e && host_entry_is_editable(e) && e->id && e->id[0] &&
        json_escape_string(e->id, esc_view, sizeof(esc_view)) == 0) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
               esc_view);
    }
    if (!host_send_window_request(h, "save-as", fields))
      return -1;
  }
  else if (strcmp(cmd, "revert-buffer") == 0) {
    if (!host_service_revert_action(h, "script"))
      return -1;
  }
  else if (strcmp(cmd, "open-file") == 0 ||
           strcmp(cmd, "open-file-new") == 0) {
    char *c = rest;
    char path[512], openin[64], orient[64], esc[512], fields[2048];
    int line = 1, col = 1;
    int create = strcmp(cmd, "open-file-new") == 0;

    openin[0] = '\0';
    orient[0] = '\0';
    if (!split_script_word(&c, path, sizeof(path)))
      return -1;
    {
      char tok[64];

      if (split_script_word(&c, tok, sizeof(tok)))
        line = atoi(tok);
      if (split_script_word(&c, tok, sizeof(tok)))
        col = atoi(tok);
      if (split_script_word(&c, tok, sizeof(tok)))
        snprintf(openin, sizeof(openin), "%s", tok);
      if (split_script_word(&c, tok, sizeof(tok)))
        snprintf(orient, sizeof(orient), "%s", tok);
    }
    if (json_escape_string(path, esc, sizeof(esc)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d%s%s%s%s",
             esc, line, col,
             openin[0] ? ",\"open_in\":\"" : "", openin,
             openin[0] ? "\"" : "",
             orient[0] ? "" : "");
    if (orient[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"orientation\":\"%s\"",
               orient);
    }
    if (create) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"create\":true");
    }
    if (!host_send_window_request(h, "open-file", fields))
      return -1;
    if (service_client_last_ok(h->svc))
      (void)host_recent_add_path(h, 0, path, "script");
  }
  else if (strcmp(cmd, "open-dir") == 0) {
    char *c = rest;
    char path[512], openin[64], orient[64], esc[512], fields[2048];

    path[0] = '\0';
    openin[0] = '\0';
    orient[0] = '\0';
    split_script_word(&c, path, sizeof(path));
    split_script_word(&c, openin, sizeof(openin));
    split_script_word(&c, orient, sizeof(orient));
    if (!path[0])
      snprintf(path, sizeof(path), ".");
    if (json_escape_string(path, esc, sizeof(esc)) != 0)
      return -1;
    snprintf(fields, sizeof(fields), "\"path\":\"%s\"", esc);
    if (openin[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"open_in\":\"%s\"",
               openin);
    }
    if (orient[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"orientation\":\"%s\"",
               orient);
    }
    if (!host_send_window_request(h, "open-dir", fields))
      return -1;
    if (service_client_last_ok(h->svc))
      (void)host_recent_add_path(h, 1, path, "script");
  }
  else if (strcmp(cmd, "focus") == 0) {
    char *c = rest;
    char target[256], idbuf[128], fields[512];
    const char *id;
    char esc[256];

    if (!split_script_word(&c, target, sizeof(target)))
      return -1;
    id = resolve_script_view(v, target, idbuf, sizeof(idbuf));
    if (!id)
      id = target;
    if (json_escape_string(id, esc, sizeof(esc)) != 0)
      return -1;
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
    if (!host_send_window_request(h, "focus", fields))
      return -1;
  }
  else if (strcmp(cmd, "session") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "next") == 0) {
      host_session_cycle(h, 1, "next");
    }
    else if (strcmp(action, "prev") == 0) {
      host_session_cycle(h, -1, "prev");
    }
    else if (strcmp(action, "picker") == 0 || strcmp(action, "list") == 0) {
      host_open_session_picker(h);
    }
    else if (strcmp(action, "select") == 0 ||
             strcmp(action, "focus") == 0) {
      char *target = trim_script_rest(c);

      if (!target[0])
        return -1;
      host_session_select(h, target, "select");
    }
    else
      return -1;
  }
  else if (strcmp(cmd, "pane") == 0) {
    char *c = rest;
    char action[32], arg1[64], arg2[256], idbuf[128], esc[256], fields[1024];
    const char *id;

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "split") == 0) {
      arg1[0] = '\0';
      arg2[0] = '\0';
      split_script_word(&c, arg1, sizeof(arg1));
      if (!arg1[0])
        snprintf(arg1, sizeof(arg1), "vertical");
      if (split_script_word(&c, arg2, sizeof(arg2))) {
        id = resolve_script_view(v, arg2, idbuf, sizeof(idbuf));
        if (!id)
          id = arg2;
        if (json_escape_string(id, esc, sizeof(esc)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"split\",\"orientation\":\"%s\",\"view\":\"%s\"",
                 arg1, esc);
      }
      else
        snprintf(fields, sizeof(fields),
                 "\"action\":\"split\",\"orientation\":\"%s\"", arg1);
    }
    else if (strcmp(action, "focus") == 0) {
      if (!split_script_word(&c, arg1, sizeof(arg1)))
        return -1;
      snprintf(fields, sizeof(fields), "\"action\":\"focus\",\"pane\":\"%s\"",
               arg1);
    }
    else if (strcmp(action, "close") == 0 || strcmp(action, "max") == 0) {
      arg1[0] = '\0';
      split_script_word(&c, arg1, sizeof(arg1));
      if (strcmp(action, "max") == 0)
        (void)host_assist_close_for_pane_max(h, "script");
      if (arg1[0]) {
        if (json_escape_string(arg1, esc, sizeof(esc)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"%s\",\"pane\":\"%s\"", action, esc);
      }
      else
        snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
    }
    else if (strcmp(action, "resize") == 0) {
      char ratio_tok[64];
      char *end = NULL;
      double ratio;

      arg1[0] = '\0';
      ratio_tok[0] = '\0';
      if (!split_script_word(&c, arg1, sizeof(arg1)) ||
          !split_script_word(&c, ratio_tok, sizeof(ratio_tok)))
        return -1;
      ratio = strtod(ratio_tok, &end);
      if (!end || *end != '\0' || ratio <= 0.0 || ratio >= 1.0)
        return -1;
      if (json_escape_string(arg1, esc, sizeof(esc)) != 0)
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"resize\",\"split\":\"%s\",\"ratio\":%.6f",
               esc, ratio);
    }
    else if (strcmp(action, "resize-pane") == 0) {
      char ratio_tok[64];
      char *end = NULL;
      double ratio;

      arg1[0] = '\0';
      ratio_tok[0] = '\0';
      if (!split_script_word(&c, arg1, sizeof(arg1)) ||
          !split_script_word(&c, ratio_tok, sizeof(ratio_tok)))
        return -1;
      ratio = strtod(ratio_tok, &end);
      if (!end || *end != '\0' || ratio <= 0.0 || ratio >= 1.0)
        return -1;
      if (json_escape_string(arg1, esc, sizeof(esc)) != 0)
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"resize\",\"pane\":\"%s\",\"ratio\":%.6f",
               esc, ratio);
    }
    else
      return -1;
    if (!host_send_window_request(h, "pane", fields))
      return -1;
  }
  else if (strcmp(cmd, "history") == 0) {
    char *c = rest;
    char action[32], pane[64], fields[256];

    if (!split_script_word(&c, action, sizeof(action)))
      snprintf(action, sizeof(action), "back");
    if (split_script_word(&c, pane, sizeof(pane)))
      snprintf(fields, sizeof(fields), "\"action\":\"%s\",\"pane\":\"%s\"",
               action, pane);
    else
      snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
    if (!host_send_window_request(h, "history", fields))
      return -1;
  }
  else if (strcmp(cmd, "scroll") == 0) {
    char *c = rest;
    char tok[64], fields[256];
    const ServicePane *p = service_active_pane(v);
    int dy;

    if (host_options_active(h) || host_man_active(h))
      return 0;
    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    dy = atoi(tok);
    if (host_docker_active(h)) {
      host_docker_scroll_by(h, dy, "script");
      return 0;
    }
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"dy\":%d",
             p && p->id ? p->id : "", dy);
    if (!host_send_window_request(h, "view-scroll", fields))
      return -1;
  }
  else if (strcmp(cmd, "scroll-x") == 0) {
    char *c = rest;
    char tok[64];
    char *end = NULL;
    long dx;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    dx = strtol(tok, &end, 10);
    if (!end || *end != '\0' || dx > 1000000 || dx < -1000000)
      return -1;
    (void)host_hscroll_by(h, (int)dx, "script", "scroll-x");
  }
  else if (strcmp(cmd, "scroll-to-x") == 0) {
    char *c = rest;
    char tok[64];
    char *end = NULL;
    long x;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    x = strtol(tok, &end, 10);
    if (!end || *end != '\0' || x < 0 || x > 1000000)
      return -1;
    (void)host_hscroll_to(h, (int)x, "script", "scroll-to-x");
  }
  else if (strcmp(cmd, "axis") == 0 || strcmp(cmd, "axis-batch") == 0 ||
           strcmp(cmd, "axis-shift") == 0 || strcmp(cmd, "axis-ctrl") == 0) {
    char *c = rest;
    char axis_tok[32], val_tok[64], count_tok[32];
    uint32_t axis;
    double val;
    long count = 1;
    long n;

    if (!split_script_word(&c, axis_tok, sizeof(axis_tok)) ||
        !split_script_word(&c, val_tok, sizeof(val_tok)) ||
        axis_parse_name(axis_tok, &axis) != 0)
      return -1;
    val = strtod(val_tok, NULL);
    if (strcmp(cmd, "axis-batch") == 0) {
      if (!split_script_word(&c, count_tok, sizeof(count_tok)))
        return -1;
      count = strtol(count_tok, NULL, 10);
      if (count < 0)
        count = 0;
      if (count > 10000)
        count = 10000;
    }
    if (strcmp(cmd, "axis-shift") == 0) {
      h->axis_shift_override = 1;
      for (n = 0; n < count; n++)
        host_pointer_axis_event_script(h, h->axis_script_time_ms, 0, axis,
                                       wl_fixed_from_double(val));
      h->axis_shift_override = 0;
    }
    else if (strcmp(cmd, "axis-ctrl") == 0) {
      h->axis_ctrl_override = 1;
      for (n = 0; n < count; n++)
        host_pointer_axis_event_script(h, h->axis_script_time_ms, 0, axis,
                                       wl_fixed_from_double(val));
      h->axis_ctrl_override = 0;
    }
    else {
      for (n = 0; n < count; n++)
        host_pointer_axis_event_script(h, h->axis_script_time_ms, 0, axis,
                                       wl_fixed_from_double(val));
    }
    host_scroll_flush(h);
  }
  else if (strcmp(cmd, "axis-at") == 0) {
    char *c = rest;
    char axis_tok[32], val_tok[64], time_tok[64];
    uint32_t axis;
    double val;
    double tms;

    if (!split_script_word(&c, axis_tok, sizeof(axis_tok)) ||
        !split_script_word(&c, val_tok, sizeof(val_tok)) ||
        !split_script_word(&c, time_tok, sizeof(time_tok)) ||
        axis_parse_name(axis_tok, &axis) != 0)
      return -1;
    val = strtod(val_tok, NULL);
    tms = strtod(time_tok, NULL);
    if (!isfinite(val) || !isfinite(tms) || tms < 0.0)
      return -1;
    h->axis_script_time_ms = tms;
    host_pointer_axis_event_script(h, tms, (uint32_t)tms, axis,
                                   wl_fixed_from_double(val));
    host_scroll_flush(h);
  }
  else if (strcmp(cmd, "scroll-tick") == 0) {
    char *c = rest;
    char tok[64];
    double ms = AXIS_FLING_TICK_MS;

    if (split_script_word(&c, tok, sizeof(tok))) {
      ms = strtod(tok, NULL);
      if (!isfinite(ms) || ms <= 0.0)
        return -1;
    }
    host_axis_fling_advance_script(h, ms);
  }
  else if (strcmp(cmd, "pointer-button") == 0) {
    host_axis_abort_motion(h, "button");
    printf("pointer button script=1\n");
    fflush(stdout);
  }
  else if (strcmp(cmd, "axis-source") == 0) {
    char *c = rest;
    char tok[32];
    uint32_t source;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    if (strcasecmp(tok, "wheel") == 0)
      source = WL_POINTER_AXIS_SOURCE_WHEEL;
    else if (strcasecmp(tok, "finger") == 0)
      source = WL_POINTER_AXIS_SOURCE_FINGER;
    else if (strcasecmp(tok, "continuous") == 0)
      source = WL_POINTER_AXIS_SOURCE_CONTINUOUS;
    else if (strcasecmp(tok, "wheel_tilt") == 0 ||
             strcasecmp(tok, "tilt") == 0)
      source = WL_POINTER_AXIS_SOURCE_WHEEL_TILT;
    else
      source = (uint32_t)strtoul(tok, NULL, 10);
    host_axis_source(h, source);
  }
  else if (strcmp(cmd, "axis-stop") == 0) {
    char *c = rest;
    char tok[32], time_tok[64];
    uint32_t axis;
    int has_time = 0;
    double tms = 0.0;

    if (!split_script_word(&c, tok, sizeof(tok)) ||
        axis_parse_name(tok, &axis) != 0)
      return -1;
    if (split_script_word(&c, time_tok, sizeof(time_tok))) {
      tms = strtod(time_tok, NULL);
      if (!isfinite(tms))
        return -1;
      has_time = 1;
    }
    host_axis_stop_script(h, axis, has_time, tms);
  }
  else if (strcmp(cmd, "axis-discrete") == 0) {
    char *c = rest;
    char axis_tok[32], val_tok[32];
    uint32_t axis;

    if (!split_script_word(&c, axis_tok, sizeof(axis_tok)) ||
        !split_script_word(&c, val_tok, sizeof(val_tok)) ||
        axis_parse_name(axis_tok, &axis) != 0)
      return -1;
    host_axis_discrete(h, axis, (int32_t)strtol(val_tok, NULL, 10));
  }
  else if (strcmp(cmd, "axis-value120") == 0) {
    char *c = rest;
    char axis_tok[32], val_tok[32];
    uint32_t axis;

    if (!split_script_word(&c, axis_tok, sizeof(axis_tok)) ||
        !split_script_word(&c, val_tok, sizeof(val_tok)) ||
        axis_parse_name(axis_tok, &axis) != 0)
      return -1;
    host_axis_value120(h, axis, (int32_t)strtol(val_tok, NULL, 10));
  }
  else if (strcmp(cmd, "scroll-settle") == 0) {
    int r;

    if (!h->svc)
      return 0;
    host_scroll_flush(h);
    r = host_scroll_async_drain(h);
    if (r < 0)
      return -1;
    printf("info host_scroll_settle ok=%d batches=%d requests=%d "
           "completed=%d wait_ms=%.3f max_wait_ms=%.3f pending=%d "
           "inflight=%d\n",
           r == 0 ? 1 : 0, h->scroll_async_batches,
           h->scroll_async_requests, h->scroll_async_completed,
           h->scroll_async_wait_total_ms, h->scroll_async_wait_max_ms,
           h->scroll_async_pending_dy, h->scroll_inflight);
    fflush(stdout);
  }
  else if (strcmp(cmd, "top") == 0) {
    char *c = rest;
    char tok[64], orient[64];
    const char *open_in = NULL;
    const char *orientation = NULL;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "split") != 0 && strcmp(tok, "current") != 0)
        return -1;
      open_in = strcmp(tok, "split") == 0 ? "split" : "current";
      if (split_script_word(&c, orient, sizeof(orient))) {
        if (strcmp(orient, "vertical") != 0 &&
            strcmp(orient, "horizontal") != 0)
          return -1;
        orientation = orient;
      }
    }
    if (!h->svc)
      return -1;
    (void)host_processes_open(h, open_in, orientation, "script");
  }
  else if (strcmp(cmd, "top-sort") == 0) {
    char *c = rest;
    char key[64], dir[32];
    const char *k;
    const char *d = NULL;

    if (!split_script_word(&c, key, sizeof(key)))
      return -1;
    k = key;
    if (strcmp(key, "cpu") == 0)
      k = "cpu_pct";
    else if (strcmp(key, "mem") == 0)
      k = "mem_pct";
    else if (strcmp(key, "rss") == 0)
      k = "rss_bytes";
    if (split_script_word(&c, dir, sizeof(dir))) {
      if (strcmp(dir, "asc") != 0 && strcmp(dir, "desc") != 0)
        return -1;
      d = dir;
    }
    if (!h->svc)
      return -1;
    (void)host_processes_sort(h, k, d, 0, 0, "script");
  }
  else if (strcmp(cmd, "top-filter") == 0) {
    char *text = trim_script_rest(rest);

    if (!h->svc)
      return -1;
    (void)host_processes_filter(h, text, NULL, "script");
  }
  else if (strcmp(cmd, "top-clear-filter") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_clear_filter(h, "script");
  }
  else if (strcmp(cmd, "top-move") == 0) {
    char *c = rest;
    char tok[64];
    char *end = NULL;
    long delta;

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    delta = strtol(tok, &end, 10);
    if (end == tok || *end != '\0' || delta < -1000000 || delta > 1000000)
      return -1;
    if (!h->svc)
      return -1;
    (void)host_processes_move(h, (int)delta, "script");
  }
  else if (strcmp(cmd, "top-select") == 0) {
    char *target = trim_script_rest(rest);
    char *end = NULL;
    long row;

    if (!h->svc || !target[0])
      return -1;
    if (strncmp(target, "id:", 3) == 0) {
      if (!target[3])
        return -1;
      (void)host_processes_select(h, 0, 0, target + 3, 1, "script");
    }
    else {
      row = strtol(target, &end, 10);
      if (end == target || *end != '\0' || row < 0 || row > 1000000)
        return -1;
      (void)host_processes_select(h, (int)row, 1, NULL, 0, "script");
    }
  }
  else if (strcmp(cmd, "top-refresh") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_refresh(h, "script");
  }
  else if (strcmp(cmd, "top-signal") == 0) {
    char *c = rest;
    char tok[32];
    char *end = NULL;
    long sig;
    const char *initial = NULL;

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      sig = strtol(tok, &end, 10);
      if (end == tok || *end != '\0' || sig < 1 || sig > 64)
        return -1;
      initial = tok;
    }
    (void)host_processes_request_signal(h, initial, "script");
  }
  else if (strcmp(cmd, "top-tick") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_tick(h, "script");
  }
  else if (strcmp(cmd, "generation-poll") == 0) {
    (void)host_build_generation_poll(h, 1, "script");
  }
  else if (strcmp(cmd, "top-close") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_close(h, "script");
  }
  else if (strcmp(cmd, "top-toggle-attribution") == 0) {
    char *c = rest;
    char tok[32];
    int visible = 0;
    int has_visible = 0;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "show") == 0 || strcmp(tok, "on") == 0) {
        visible = 1;
        has_visible = 1;
      }
      else if (strcmp(tok, "hide") == 0 || strcmp(tok, "off") == 0) {
        visible = 0;
        has_visible = 1;
      }
      else
        return -1;
    }
    if (!host_processes_toggle_attribution(h, visible, has_visible, "script"))
      return -1;
  }
  else if (strcmp(cmd, "top-toggle-pause") == 0) {
    char *c = rest;
    char tok[32];
    int paused = 0;
    int has_paused = 0;

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "on") == 0 || strcmp(tok, "show") == 0 ||
          strcmp(tok, "pause") == 0 || strcmp(tok, "paused") == 0) {
        paused = 1;
        has_paused = 1;
      }
      else if (strcmp(tok, "off") == 0 || strcmp(tok, "hide") == 0 ||
               strcmp(tok, "resume") == 0 || strcmp(tok, "unpaused") == 0) {
        paused = 0;
        has_paused = 1;
      }
      else
        return -1;
    }
    if (!host_processes_toggle_pause(h, paused, has_paused, "script"))
      return -1;
  }
  else if (strcmp(cmd, "top-toggle-tree") == 0) {
    char *c = rest;
    char tok[32];
    int visible = 0;
    int has_visible = 0;

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "show") == 0 || strcmp(tok, "on") == 0 ||
          strcmp(tok, "tree") == 0) {
        visible = 1;
        has_visible = 1;
      }
      else if (strcmp(tok, "hide") == 0 || strcmp(tok, "off") == 0 ||
               strcmp(tok, "flat") == 0) {
        visible = 0;
        has_visible = 1;
      }
      else
        return -1;
    }
    if (!host_processes_toggle_tree(h, visible, has_visible, "script"))
      return -1;
  }
  else if (strcmp(cmd, "top-toggle-command") == 0 ||
           strcmp(cmd, "top-command") == 0) {
    char *c = rest;
    char tok[32];
    const char *mode = NULL;

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "full") != 0 && strcmp(tok, "comm") != 0)
        return -1;
      mode = tok;
    }
    (void)host_processes_toggle_command(h, mode, "script");
  }
  else if (strcmp(cmd, "top-detail") == 0) {
    char *c = rest;
    char tok[32];

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "close") == 0)
        (void)host_processes_detail_close(h, "script");
      else if (strcmp(tok, "open") == 0) {
        (void)host_processes_detail_toggle(h, "script");
      }
      else if (strcmp(tok, "next") == 0)
        (void)host_processes_detail_scroll(h, 1, "script");
      else if (strcmp(tok, "prev") == 0 || strcmp(tok, "previous") == 0)
        (void)host_processes_detail_scroll(h, -1, "script");
      else if (strcmp(tok, "scroll") == 0) {
        char num[32];
        char *end = NULL;
        long delta;

        if (!split_script_word(&c, num, sizeof(num)))
          return -1;
        delta = strtol(num, &end, 10);
        if (end == num || *end != '\0' || delta < -1000 || delta > 1000)
          return -1;
        (void)host_processes_detail_scroll(h, (int)delta, "script");
      }
      else
        return -1;
    }
    else
      (void)host_processes_detail_toggle(h, "script");
  }
  else if (strcmp(cmd, "top-copy") == 0) {
    char *c = rest;
    char what[32];
    const char *w = "pid";

    if (!h->svc)
      return -1;
    if (split_script_word(&c, what, sizeof(what))) {
      if (strcmp(what, "pid") != 0 && strcmp(what, "detail") != 0)
        return -1;
      w = what;
    }
    (void)host_processes_copy(h, w, "script");
  }
  else if (strcmp(cmd, "top-focus-session") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_request_focus_session(h, "script");
  }
  else if (strcmp(cmd, "top-open-log") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_request_open_log(h, "script");
  }
  else if (strcmp(cmd, "top-log-close") == 0) {
    if (!h->svc)
      return -1;
    (void)host_processes_log_close(h, "script");
  }
  else if (strcmp(cmd, "top-log") == 0) {
    char *c = rest;
    char tok[32];

    if (!h->svc)
      return -1;
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "close") == 0)
        (void)host_processes_log_close(h, "script");
      else if (strcmp(tok, "next") == 0)
        (void)host_processes_log_scroll(h, 1, "script");
      else if (strcmp(tok, "prev") == 0 || strcmp(tok, "previous") == 0)
        (void)host_processes_log_scroll(h, -1, "script");
      else if (strcmp(tok, "scroll") == 0) {
        char num[32];
        char *end = NULL;
        long delta;

        if (!split_script_word(&c, num, sizeof(num)))
          return -1;
        delta = strtol(num, &end, 10);
        if (end == num || *end != '\0' || delta < -1000 || delta > 1000)
          return -1;
        (void)host_processes_log_scroll(h, (int)delta, "script");
      }
      else
        return -1;
    }
    else
      return -1;
  }
  else if (strcmp(cmd, "dir") == 0) {
    char *c = rest;
    char action[32], tok[512], fields[8192];
    char log_action[64], log_target[512], log_mode[64], log_link[512];

    log_action[0] = '\0';
    log_target[0] = '\0';
    log_mode[0] = '\0';
    log_link[0] = '\0';
    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "refresh") == 0 || strcmp(action, "up") == 0 ||
        strcmp(action, "back") == 0 || strcmp(action, "enter") == 0) {
      if (strcmp(action, "up") == 0 || strcmp(action, "back") == 0 ||
          strcmp(action, "enter") == 0 || strcmp(action, "refresh") == 0)
        snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
    }
    else if (strcmp(action, "move") == 0) {
      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      snprintf(fields, sizeof(fields), "\"action\":\"move\",\"delta\":%d",
               atoi(tok));
    }
    else if (strcmp(action, "select") == 0) {
      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"select\",\"index\":%d", atoi(tok));
    }
    else if (strcmp(action, "sort") == 0) {
      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      snprintf(fields, sizeof(fields), "\"action\":\"sort\",\"value\":\"%s\"",
               tok);
    }
    else if (strcmp(action, "filter") == 0) {
      char esc[512];

      if (json_escape_string(trim_script_rest(c), esc, sizeof(esc)) != 0)
        return -1;
      snprintf(fields, sizeof(fields), "\"action\":\"filter\",\"value\":\"%s\"",
               esc);
    }
    else if (strcmp(action, "open") == 0) {
      char openin[64], orient[64];

      openin[0] = '\0';
      orient[0] = '\0';
      split_script_word(&c, openin, sizeof(openin));
      split_script_word(&c, orient, sizeof(orient));
      snprintf(fields, sizeof(fields), "\"action\":\"open\"");
      if (openin[0]) {
        size_t used = strlen(fields);

        snprintf(fields + used, sizeof(fields) - used, ",\"open_in\":\"%s\"",
                 openin);
      }
      if (orient[0]) {
        size_t used = strlen(fields);

        snprintf(fields + used, sizeof(fields) - used, ",\"orientation\":\"%s\"",
                 orient);
      }
    }
    else if (strcmp(action, "create") == 0 ||
             strcmp(action, "mkdir") == 0) {
      char name[512], content[2048], plain[4096];
      char esc_name[512], esc_content[4096];
      char *content_rest;

      if (!split_script_word(&c, name, sizeof(name)))
        return -1;
      content_rest = trim_script_rest(c);
      unescape_script_text(content_rest, plain, sizeof(plain));
      if (json_escape_string(name, esc_name, sizeof(esc_name)) != 0)
        return -1;
      if (strcmp(action, "create") == 0) {
        if (json_escape_string(plain, esc_content, sizeof(esc_content)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"create\",\"name\":\"%s\",\"content\":\"%s\"",
                 esc_name, esc_content);
      }
      else
        snprintf(fields, sizeof(fields),
                 "\"action\":\"mkdir\",\"name\":\"%s\"", esc_name);
      (void)content;
    }
    else if (strcmp(action, "rename") == 0 ||
             strcmp(action, "copy") == 0) {
      char from[512], to[512], esc_from[1024], esc_to[1024];
      char flag[64];
      int recursive = 0;

      if (!split_script_word(&c, from, sizeof(from)) ||
          !split_script_word(&c, to, sizeof(to)))
        return -1;
      if (split_script_word(&c, flag, sizeof(flag)) &&
          (strcmp(flag, "recursive") == 0 || strcmp(flag, "true") == 0 ||
           strcmp(flag, "1") == 0))
        recursive = 1;
      if (json_escape_string(from, esc_from, sizeof(esc_from)) != 0 ||
          json_escape_string(to, esc_to, sizeof(esc_to)) != 0)
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"%s\",\"from\":\"%s\",\"to\":\"%s\"%s",
               action, esc_from, esc_to,
               recursive ? ",\"recursive\":true" : "");
    }
    else if (strcmp(action, "delete") == 0) {
      char path[512], esc_path[1024], flag[64];
      int recursive = 0;

      if (!split_script_word(&c, path, sizeof(path)))
        return -1;
      if (split_script_word(&c, flag, sizeof(flag)) &&
          (strcmp(flag, "recursive") == 0 || strcmp(flag, "true") == 0 ||
           strcmp(flag, "1") == 0))
        recursive = 1;
      if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"delete\",\"path\":\"%s\"%s",
               esc_path, recursive ? ",\"recursive\":true" : "");
    }
    else if (strcmp(action, "mark") == 0) {
      char esc[1024];

      if (!split_script_word(&c, tok, sizeof(tok)))
        snprintf(fields, sizeof(fields), "\"action\":\"mark\"");
      else {
        if (json_escape_string(tok, esc, sizeof(esc)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"mark\",\"path\":\"%s\"", esc);
      }
    }
    else if (strcmp(action, "clear-marks") == 0) {
      snprintf(fields, sizeof(fields), "\"action\":\"clear-marks\"");
    }
    else if (strcmp(action, "reveal") == 0) {
      char esc[1024];

      if (!split_script_word(&c, tok, sizeof(tok)))
        snprintf(fields, sizeof(fields), "\"action\":\"reveal\"");
      else {
        if (json_escape_string(tok, esc, sizeof(esc)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"reveal\",\"path\":\"%s\"", esc);
      }
    }
    else if (strcmp(action, "show-hidden") == 0 ||
             strcmp(action, "show-backups") == 0) {
      char flag[32];
      int has_flag = 0, bval = 0;
      const char *key = strcmp(action, "show-hidden") == 0
                            ? "show_hidden" : "show_backups";

      if (split_script_word(&c, flag, sizeof(flag))) {
        if (!host_dir_parse_bool_word(flag, &bval))
          return -1;
        has_flag = 1;
      }
      snprintf(fields, sizeof(fields), "\"action\":\"%s\"%s%s", action,
               has_flag ? ",\"" : "", has_flag ? key : "");
      if (has_flag) {
        size_t used = strlen(fields);

        snprintf(fields + used, sizeof(fields) - used, "\":%s",
                 bval ? "true" : "false");
      }
      snprintf(log_action, sizeof(log_action), "%s", action);
    }
    else if (strcmp(action, "chmod") == 0) {
      char mode_arg[512], path_arg[512], esc_mode[1024], esc_path[1024];
      char valid_mode[64];
      int has_path;

      if (!split_script_word(&c, mode_arg, sizeof(mode_arg)))
        return -1;
      has_path = split_script_word(&c, path_arg, sizeof(path_arg));
      if (json_escape_string(mode_arg, esc_mode, sizeof(esc_mode)) != 0)
        return -1;
      if (has_path) {
        if (json_escape_string(path_arg, esc_path, sizeof(esc_path)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"chmod\",\"mode\":\"%s\",\"path\":\"%s\"",
                 esc_mode, esc_path);
        snprintf(log_target, sizeof(log_target), "%s", path_arg);
      }
      else
        snprintf(fields, sizeof(fields),
                 "\"action\":\"chmod\",\"mode\":\"%s\"", esc_mode);
      if (host_dir_mode_valid(mode_arg, valid_mode, sizeof(valid_mode)))
        snprintf(log_mode, sizeof(log_mode), "%s", valid_mode);
      snprintf(log_action, sizeof(log_action), "chmod");
    }
    else if (strcmp(action, "link") == 0) {
      char arg1[512], arg2[512], esc1[1024], esc2[1024];
      int has2;

      if (!split_script_word(&c, arg1, sizeof(arg1)))
        return -1;
      has2 = split_script_word(&c, arg2, sizeof(arg2));
      if (json_escape_string(arg1, esc1, sizeof(esc1)) != 0)
        return -1;
      if (has2) {
        if (json_escape_string(arg2, esc2, sizeof(esc2)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"link\",\"target\":\"%s\",\"to\":\"%s\"",
                 esc1, esc2);
        snprintf(log_target, sizeof(log_target), "%s", arg2);
        snprintf(log_link, sizeof(log_link), "%s", arg1);
      }
      else {
        snprintf(fields, sizeof(fields),
                 "\"action\":\"link\",\"to\":\"%s\"", esc1);
        snprintf(log_target, sizeof(log_target), "%s", arg1);
      }
      snprintf(log_action, sizeof(log_action), "link");
    }
    else if (strcmp(action, "touch") == 0) {
      char esc[1024];

      if (split_script_word(&c, tok, sizeof(tok))) {
        if (json_escape_string(tok, esc, sizeof(esc)) != 0)
          return -1;
        snprintf(fields, sizeof(fields),
                 "\"action\":\"touch\",\"path\":\"%s\"", esc);
        snprintf(log_target, sizeof(log_target), "%s", tok);
      }
      else
        snprintf(fields, sizeof(fields), "\"action\":\"touch\"");
      snprintf(log_action, sizeof(log_action), "touch");
    }
    else
      return -1;
    if (!host_send_window_request(h, "dir", fields))
      return -1;
    if (log_action[0]) {
      int response_ok = service_client_last_ok(h->svc);
      const char *code = service_client_last_code(h->svc);

      host_dir_op_log(h, log_action, "script", log_target, log_mode,
                      log_link, 1, response_ok, code,
                      response_ok ? "" : "response_error", 1);
    }
  }
  else if (strcmp(cmd, "attention") == 0) {
    char *c = rest;
    char action[32], arg[256], esc[256], fields[768];
    int i;

    if (!split_script_word(&c, action, sizeof(action)))
      snprintf(action, sizeof(action), "next");
    if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0 ||
        strcmp(action, "list") == 0) {
      snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
    }
    else if (strcmp(action, "focus") == 0) {
      if (split_script_word(&c, arg, sizeof(arg))) {
        char *end = NULL;
        long idx = strtol(arg, &end, 10);
        int is_num = end && *end == '\0' && end != arg;
        int match_id = 0;

        if (is_num && idx >= 0) {
          snprintf(fields, sizeof(fields),
                   "\"action\":\"focus\",\"index\":%ld", idx);
        }
        else {
          for (i = 0; i < v->n_attention; i++) {
            const ServiceAttention *a = &v->attention[i];

            if ((a->id && strcmp(a->id, arg) == 0) ||
                (a->row_id && strcmp(a->row_id, arg) == 0)) {
              match_id = 1;
              break;
            }
          }
          if (json_escape_string(arg, esc, sizeof(esc)) != 0)
            return -1;
          if (match_id)
            snprintf(fields, sizeof(fields),
                     "\"action\":\"focus\",\"attention_id\":\"%s\"", esc);
          else
            snprintf(fields, sizeof(fields),
                     "\"action\":\"focus\",\"kind\":\"%s\"", esc);
        }
      }
      else
        snprintf(fields, sizeof(fields), "\"action\":\"focus\"");
    }
    else
      return -1;
    if (!host_send_window_request(h, "attention", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-config") == 0) {
    if (host_code_config_script(h, rest, NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "code-mounts") == 0) {
    if (host_code_mounts_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "code-new-control") == 0) {
    char action[32];

    if (!split_script_word(&rest, action, sizeof(action)))
      return -1;
    if (!host_code_new_script_control(h, action))
      return -1;
  }
  else if (strcmp(cmd, "code-new") == 0) {
    char *title = trim_script_rest(rest);
    char plain[4096];
    char esc[4096];
    char esc_a[256];
    char extra[1024];
    char fields[6400];

    host_code_new_session_extra(h, extra, sizeof(extra));
    if (json_escape_string(host_code_new_session_agent(h), esc_a,
                           sizeof(esc_a)) != 0)
      return -1;
    if (title[0]) {
      unescape_script_text(title, plain, sizeof(plain));
      if (json_escape_string(plain, esc, sizeof(esc)) != 0)
        return -1;
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"title\":\"%s\",\"agent\":\"%s\"%s",
               esc, esc_a, extra);
    }
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"agent\":\"%s\"%s", esc_a, extra);
    if (!host_send_window_request(h, "code-session", fields))
      return -1;
    if (service_client_last_ok(h->svc)) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

      if (ae && host_entry_is_code(ae))
        (void)host_code_set_thinking_for_entry(h, ae,
                                               h->code_default_thinking_mode,
                                               "create");
      host_code_initial_prompt(h);
    }
  }
  else if (strcmp(cmd, "code-prompt") == 0 || strcmp(cmd, "code-steer") == 0) {
    char *c = rest;
    char session[128], esc_s[128], esc_t[4096], fields[4608];
    char *text;

    if (!split_script_word(&c, session, sizeof(session)))
      return -1;
    text = trim_script_rest(c);
    {
      char plain[8192];

      unescape_script_text(text, plain, sizeof(plain));
      if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
          json_escape_string(plain, esc_t, sizeof(esc_t)) != 0)
        return -1;
    }
    snprintf(fields, sizeof(fields), "\"session\":\"%s\",\"text\":\"%s\"",
             esc_s, esc_t);
    if (!host_send_window_request(h, cmd, fields))
      return -1;
  }
  else if (strcmp(cmd, "code-interrupt") == 0) {
    char *c = rest;
    char session[128], esc[128], fields[512];

    if (!split_script_word(&c, session, sizeof(session)))
      return -1;
    if (json_escape_string(session, esc, sizeof(esc)) != 0)
      return -1;
    snprintf(fields, sizeof(fields), "\"session\":\"%s\"", esc);
    if (!host_send_window_request(h, "code-interrupt", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-permission") == 0) {
    char *c = rest;
    char session[128], rid[128], decision[32], fields[768];

    if (!split_script_word(&c, session, sizeof(session)) ||
        !split_script_word(&c, rid, sizeof(rid)) ||
        !split_script_word(&c, decision, sizeof(decision)))
      return -1;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"request_id\":\"%s\",\"decision\":\"%s\"",
             session, rid, decision);
    if (!host_send_window_request(h, "code-permission", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-question") == 0) {
    char *c = rest;
    char session[128], fid[128], esc_s[128], esc_f[128], fields[4096];
    char tok[512];
    size_t used;
    int cancel = 0;
    int first = 1;

    if (!split_script_word(&c, session, sizeof(session)) ||
        !split_script_word(&c, fid, sizeof(fid)))
      return -1;
    if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
        json_escape_string(fid, esc_f, sizeof(esc_f)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"form_id\":\"%s\"",
             esc_s, esc_f);
    used = strlen(fields);
    while (split_script_word(&c, tok, sizeof(tok))) {
      char *eq;
      char key[512], val[512], ek[512], ev[512];
      const char *sep;

      if (strcmp(tok, "cancel") == 0) {
        cancel = 1;
        continue;
      }
      eq = strchr(tok, '=');
      if (!eq)
        return -1;
      *eq = '\0';
      snprintf(key, sizeof(key), "%s", tok);
      snprintf(val, sizeof(val), "%s", eq + 1);
      sep = first ? "" : ",";
      if (first) {
        used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                                 ",\"answer\":{");
        first = 0;
      }
      if (json_escape_string(key, ek, sizeof(ek)) != 0 ||
          json_escape_string(val, ev, sizeof(ev)) != 0)
        return -1;
      used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                               "%s\"%s\":\"%s\"", sep, ek, ev);
    }
    if (cancel) {
      if (!first)
        return -1;
      snprintf(fields + used, sizeof(fields) - used, ",\"cancel\":true");
    }
    else if (!first)
      snprintf(fields + used, sizeof(fields) - used, "}");
    if (!host_send_window_request(h, "code-question", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-question-answer") == 0) {
    char *c = rest;
    char session[128], fid[128], esc_s[128], esc_f[128], fields[4096];
    char tok[512];
    size_t used;
    int first = 1;

    if (!split_script_word(&c, session, sizeof(session)) ||
        !split_script_word(&c, fid, sizeof(fid)))
      return -1;
    if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
        json_escape_string(fid, esc_f, sizeof(esc_f)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"form_id\":\"%s\"",
             esc_s, esc_f);
    used = strlen(fields);
    while (split_script_word(&c, tok, sizeof(tok))) {
      char *eq;
      char key[512], val[512], ek[512], ev[512];

      if (strcmp(tok, "cancel") == 0)
        return -1;
      eq = strchr(tok, '=');
      if (!eq)
        return -1;
      *eq = '\0';
      snprintf(key, sizeof(key), "%s", tok);
      snprintf(val, sizeof(val), "%s", eq + 1);
      if (json_escape_string(key, ek, sizeof(ek)) != 0 ||
          json_escape_string(val, ev, sizeof(ev)) != 0)
        return -1;
      if (first) {
        used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                                 ",\"answer\":{");
        first = 0;
      }
      else {
        used += (size_t)snprintf(fields + used, sizeof(fields) - used, ",");
      }
      used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                               "\"%s\":\"%s\"", ek, ev);
    }
    if (first)
      return -1;
    snprintf(fields + used, sizeof(fields) - used, "}");
    if (!host_send_window_request(h, "code-question", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-question-cancel") == 0) {
    char *c = rest;
    char session[128], fid[128], esc_s[256], esc_f[256], fields[1024];

    if (!split_script_word(&c, session, sizeof(session)))
      return -1;
    fid[0] = '\0';
    split_script_word(&c, fid, sizeof(fid));
    if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
        json_escape_string(fid, esc_f, sizeof(esc_f)) != 0)
      return -1;
    if (fid[0])
      snprintf(fields, sizeof(fields),
               "\"session\":\"%s\",\"form_id\":\"%s\",\"cancel\":true",
               esc_s, esc_f);
    else
      snprintf(fields, sizeof(fields),
               "\"session\":\"%s\",\"cancel\":true", esc_s);
    if (!host_send_window_request(h, "code-question", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-answer") == 0) {
    char *c = rest;
    char session[128], decision[32], esc_s[256], fields[768];

    if (!split_script_word(&c, session, sizeof(session)) ||
        !split_script_word(&c, decision, sizeof(decision)))
      return -1;
    if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"decision\":\"%s\"", esc_s, decision);
    if (!host_send_window_request(h, "code-permission", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-cancel-question") == 0) {
    char *c = rest;
    char session[128], esc_s[256], fields[768];

    if (!split_script_word(&c, session, sizeof(session)))
      return -1;
    if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"cancel\":true", esc_s);
    if (!host_send_window_request(h, "code-question", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-row") == 0) {
    char *c = rest;
    char action[32], tok[512], val[512], fields[2048];
    const char *kind;

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "move") == 0) {
      if (!split_script_word(&c, tok, sizeof(tok)))
        return -1;
      if (strcmp(tok, "index") == 0 || strcmp(tok, "row") == 0 ||
          strcmp(tok, "delta") == 0) {
        if (!split_script_word(&c, val, sizeof(val)))
          return -1;
        if (strcmp(tok, "delta") == 0) {
          if (!val[0])
            return -1;
          snprintf(fields, sizeof(fields),
                   "\"action\":\"move\",\"delta\":%d",
                   (int)strtol(val, NULL, 10));
        }
        else if (script_code_row_target_fields("move", "index", val, fields,
                                               sizeof(fields)) != 0)
          return -1;
      }
      else {
        if (!tok[0])
          return -1;
        snprintf(fields, sizeof(fields), "\"action\":\"move\",\"delta\":%d",
                 (int)strtol(tok, NULL, 10));
      }
    }
    else if (strcmp(action, "select") == 0 ||
             strcmp(action, "activate") == 0) {
      if (!split_script_word(&c, tok, sizeof(tok))) {
        if (strcmp(action, "activate") != 0)
          return -1;
        snprintf(fields, sizeof(fields), "\"action\":\"activate\"");
      }
      else if (strcmp(tok, "row_id") == 0 || strcmp(tok, "index") == 0 ||
               strcmp(tok, "row") == 0) {
        if (!split_script_word(&c, val, sizeof(val)))
          return -1;
        kind = strcmp(tok, "row_id") == 0 ? "row_id" : "index";
        if (script_code_row_target_fields(action, kind, val, fields,
                                          sizeof(fields)) != 0)
          return -1;
      }
      else if (script_nonneg_int(tok)) {
        if (script_code_row_target_fields(action, "index", tok, fields,
                                          sizeof(fields)) != 0)
          return -1;
      }
      else {
        if (script_code_row_target_fields(action, "row_id", tok, fields,
                                          sizeof(fields)) != 0)
          return -1;
      }
    }
    else
      return -1;
    if (!host_send_window_request(h, "code-row", fields))
      return -1;
  }
  else if (strcmp(cmd, "code-open") == 0) {
    char *c = rest;
    char target[256], idbuf[128], openin[64], orient[64];
    char esc_path[512], fields[2048];
    const char *id;
    const ServiceViewEntry *e = NULL;
    size_t used;
    int i;
    int line, col;

    if (!split_script_word(&c, target, sizeof(target)))
      return -1;
    openin[0] = '\0';
    orient[0] = '\0';
    split_script_word(&c, openin, sizeof(openin));
    split_script_word(&c, orient, sizeof(orient));
    id = resolve_script_view(v, target, idbuf, sizeof(idbuf));
    if (!id)
      id = target;
    for (i = 0; i < v->n_entries; i++) {
      if (v->entries[i].id && strcmp(v->entries[i].id, id) == 0) {
        e = &v->entries[i];
        break;
      }
    }
    if (!e && v->n_entries == 1)
      e = &v->entries[0];
    if (!e || !e->action_open_path || !e->action_open_path[0])
      return -1;
    line = e->action_open_line > 0 ? e->action_open_line : 1;
    col = e->action_open_col > 0 ? e->action_open_col : 1;
    if (json_escape_string(e->action_open_path, esc_path, sizeof(esc_path)) != 0)
      return -1;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d",
             esc_path, line, col);
    if (openin[0] && strcmp(openin, "current") != 0) {
      used = strlen(fields);
      snprintf(fields + used, sizeof(fields) - used,
               ",\"open_in\":\"%s\"", openin);
      if (orient[0])
        snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
                 ",\"orientation\":\"%s\"", orient);
    }
    if (!host_send_window_request(h, "open-file", fields))
      return -1;
  }
  else if (strcmp(cmd, "bury") == 0) {
    HostCmdResult br = host_service_bury_action(h, "script");

    if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
      return -1;
  }
  else if (strcmp(cmd, "describe-key") == 0) {
    char *c = rest;
    char *whole = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "open") == 0) {
      if (!host_open_describe_key(h))
        return -1;
    }
    else if (strcmp(action, "key") == 0) {
      char *seq = trim_script_rest(c);

      if (!seq[0] || !h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "describe-key") != 0)
        return -1;
      if (!host_describe_key_input(h, seq))
        return -1;
    }
    else if (strcmp(action, "cancel") == 0) {
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "describe-key") != 0)
        return -1;
      host_prompt_clear(h, "cancel");
    }
    else if (host_describe_key_view_script(h, whole) != 0)
      return -1;
  }
  else if (strcmp(cmd, "output-error") == 0) {
    char *c = rest;
    char action[32], line_tok[32], target[256], idbuf[128];
    const ServiceViewEntry *e = NULL;
    const ServiceView *v = service_client_view(h->svc);
    int line = -1;

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "line") == 0) {
      if (!split_script_word(&c, line_tok, sizeof(line_tok)) ||
          !script_nonneg_int(line_tok))
        return -1;
      line = (int)strtol(line_tok, NULL, 10);
    }
    else if (strcmp(action, "next") != 0 && strcmp(action, "prev") != 0)
      return -1;
    if (split_script_word(&c, target, sizeof(target))) {
      const char *id = resolve_script_view(v, target, idbuf, sizeof(idbuf));

      if (!id)
        id = target;
      e = service_view_find_entry(v, id);
    }
    else
      e = host_focused_entry(h);
    if (!e || !host_entry_is_output(e)) {
      printf("info host_output action=%s view=- source=script ok=0 "
             "status=context_mismatch\n", action);
      fflush(stdout);
      return -1;
    }
    {
      HostCmdResult r = host_output_error_request(h, e, action, line, "script");

      if (r == HOST_CMD_FAILED)
        return -1;
    }
  }
  else if (strcmp(cmd, "shell") == 0) {
    if (host_shell_script(h, rest) != 0)
      return -1;
  }
  else if (strcmp(cmd, "shell-wait") == 0) {
    char *c = rest;
    char tok[32];
    int timeout = 5000;
    double deadline;

    if (split_script_word(&c, tok, sizeof(tok)))
      timeout = atoi(tok);
    if (timeout < 1)
      timeout = 1;
    if (timeout > 60000)
      timeout = 60000;
    deadline = now_ms() + (double)timeout;
    for (;;) {
      const ServiceView *cv = service_client_view(h->svc);
      const ServiceViewEntry *ce = service_active_entry(cv);

      /* Wait for the async shell-run response to focus an output entry, then
       * until that output is no longer running.  Pumping before sampling avoids
       * a race when a fast script submits and waits in consecutive steps. */
      if (ce && host_entry_is_output(ce) && !ce->output_running)
        break;
      if (now_ms() >= deadline)
        return -1;
      if (host_pump_service(h, 10, 0) != 0)
        return -1;
    }
    if (host_pump_service(h, 0, 0) != 0)
      return -1;
  }
  else if (strcmp(cmd, "command") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "list") == 0) {
      int total = host_command_total(h);
      const HostCommand *entries[512];
      const HostCommand *sorted[512];
      int order[512];
      int i, j;

      if (total > 512)
        total = 512;
      for (i = 0; i < total; i++) {
        entries[i] = host_command_at(h, i);
        order[i] = i;
      }
      for (i = 1; i < total; i++) {
        int key = order[i];

        j = i - 1;
        while (j >= 0 && strcmp(entries[order[j]]->name,
                                entries[key]->name) > 0) {
          order[j + 1] = order[j];
          j--;
        }
        order[j + 1] = key;
      }
      for (i = 0; i < total; i++)
        sorted[i] = entries[order[i]];
      printf("info host_command_list count=%d\n", total);
      for (i = 0; i < total; i++) {
        const HostCommand *cmd = sorted[i];
        char keybuf[128];
        char descbuf[256];
        const char *ctx = cmd->contexts == HOST_CTX_BOTH
                              ? "service,core"
                              : cmd->contexts & HOST_CTX_SERVICE ? "service"
                                                                 : "core";
        char modesbuf[64];

        host_command_modes_text(cmd, modesbuf, sizeof(modesbuf));
        log_escape_text(cmd->key ? cmd->key : "", keybuf, sizeof(keybuf));
        log_escape_text(cmd->description ? cmd->description : "", descbuf,
                        sizeof(descbuf));
        printf("info host_command_list index=%d name=\"%s\" key=\"%s\" "
               "contexts=%s description=\"%s\" modes=%s\n",
               i, cmd->name, keybuf, ctx, descbuf, modesbuf);
      }
      fflush(stdout);
    }
    else if (strcmp(action, "run") == 0) {
      char *name = trim_script_rest(c);

      if (!name[0])
        return -1;
      if (strncmp(name, "assist ", 7) == 0)
        return host_assist_script(h, name + 7, "script") ? 0 : -1;
      return host_execute_named(h, name, "direct", "run") == 0 ? 0 : -1;
    }
    else if (strcmp(action, "open") == 0) {
      char *needle = trim_script_rest(c);

      host_execute_open(h, needle);
    }
    else if (strcmp(action, "select") == 0) {
      char *target = trim_script_rest(c);
      const HostCommand *list[HOST_COMMAND_PICKER_MAX];
      int n;
      int sel = -1;
      int i;
      int digits = 1;
      char *end = NULL;
      long idx;

      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "execute") != 0)
        return -1;
      if (!target[0])
        return -1;
      n = host_command_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
      if (n <= 0)
        return -1;
      for (i = 0; target[i]; i++)
        if (target[i] < '0' || target[i] > '9') {
          digits = 0;
          break;
        }
      if (digits) {
        idx = strtol(target, &end, 10);
        (void)end;
        if (idx < 0)
          idx = 0;
        if (idx >= n)
          idx = n - 1;
        sel = (int)idx;
      }
      else {
        char want[256];

        host_command_canon(target, want, sizeof(want));
        for (i = 0; i < n; i++) {
          if (strcmp(list[i]->name, want) == 0) {
            sel = i;
            break;
          }
        }
      }
      if (sel < 0)
        return -1;
      h->host_execute_selection = sel;
      host_execute_overlay_log(h, "select");
      h->redraw_needed = 1;
    }
    else if (strcmp(action, "next") == 0) {
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "execute") != 0)
        return -1;
      host_execute_move(h, 1);
    }
    else if (strcmp(action, "prev") == 0) {
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "execute") != 0)
        return -1;
      host_execute_move(h, -1);
    }
    else if (strcmp(action, "submit") == 0) {
      if (!h->host_prompt_active ||
          strcmp(h->host_prompt_kind, "execute") != 0)
        return -1;
      host_prompt_submit(h);
    }
    else if (strcmp(action, "cancel") == 0) {
      if (h->host_prompt_active &&
          strcmp(h->host_prompt_kind, "execute") == 0)
        host_prompt_clear(h, "cancel");
    }
    else
      return -1;
  }
  else if (strcmp(cmd, "picker") == 0) {
    char *c = rest;
    char action[32];

    if (!split_script_word(&c, action, sizeof(action)))
      return -1;
    if (strcmp(action, "select") == 0) {
      char *arg = trim_script_rest(c);
      char *end = NULL;
      long idx = -1;

      if (!arg[0])
        return -1;
      idx = strtol(arg, &end, 10);
      if (end != arg && *end == '\0') {
        if (!host_goto_picker_select(h, (int)idx, NULL, "script"))
          return -1;
      }
      else {
        if (!host_goto_picker_select(h, 0, arg, "script"))
          return -1;
      }
    }
    else if (strcmp(action, "next") == 0 ||
             strcmp(action, "down") == 0) {
      if (!host_goto_picker_move(h, 1, 0, "script"))
        return -1;
    }
    else if (strcmp(action, "prev") == 0 ||
             strcmp(action, "up") == 0) {
      if (!host_goto_picker_move(h, -1, 0, "script"))
        return -1;
    }
    else if (strcmp(action, "page-down") == 0) {
      if (!host_goto_picker_move(h, 0, 2, "script"))
        return -1;
    }
    else if (strcmp(action, "page-up") == 0) {
      if (!host_goto_picker_move(h, 0, -2, "script"))
        return -1;
    }
    else if (strcmp(action, "home") == 0) {
      if (!host_goto_picker_move(h, 0, 1, "script"))
        return -1;
    }
    else if (strcmp(action, "end") == 0) {
      if (!host_goto_picker_move(h, 0, -1, "script"))
        return -1;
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
      if (!host_goto_picker_activate_mode(h, "script", split))
        return -1;
    }
    else if (strcmp(action, "cancel") == 0) {
      if (!host_goto_picker_cancel(h, "script"))
        return -1;
    }
    else
      return -1;
  }
  else if (strcmp(cmd, "indent-line") == 0 ||
           strcmp(cmd, "indent-region") == 0 ||
           strcmp(cmd, "indent-buffer") == 0 ||
           strcmp(cmd, "unindent-line") == 0 ||
           strcmp(cmd, "unindent-region") == 0 ||
           strcmp(cmd, "unindent-buffer") == 0 ||
           strcmp(cmd, "indent-rigidly") == 0 ||
           strcmp(cmd, "untabify") == 0) {
    char *c = rest;
    char tok[32];
    const char *command = "indent line";
    const char *arg = NULL;

    if (strcmp(cmd, "indent-line") == 0)
      command = "indent line";
    else if (strcmp(cmd, "indent-region") == 0)
      command = "indent region";
    else if (strcmp(cmd, "indent-buffer") == 0)
      command = "indent buffer";
    else if (strcmp(cmd, "unindent-line") == 0)
      command = "unindent line";
    else if (strcmp(cmd, "unindent-region") == 0)
      command = "unindent region";
    else if (strcmp(cmd, "unindent-buffer") == 0)
      command = "unindent buffer";
    else if (strcmp(cmd, "indent-rigidly") == 0)
      command = "indent rigidly";
    else if (strcmp(cmd, "untabify") == 0)
      command = "untabify";
    if (split_script_word(&c, tok, sizeof(tok)))
      arg = tok;
    if (arg && arg[0] && !(script_nonneg_int(arg) ||
                           strcmp(arg, "tab") == 0 ||
                           strcmp(arg, "tabs") == 0))
      return -1;
    if (host_edit_send(h, command, arg, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "open-line") == 0) {
    if (host_edit_send(h, "open line", NULL, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "new-line") == 0 ||
           strcmp(cmd, "new-line-and-indent") == 0 ||
           strcmp(cmd, "insert-slash") == 0 ||
           strcmp(cmd, "self-insert-and-indent") == 0) {
    char *c = rest;
    char tok[64];
    const char *command = "new line";
    const char *arg = NULL;

    if (strcmp(cmd, "new-line-and-indent") == 0)
      command = "new line and indent";
    else if (strcmp(cmd, "insert-slash") == 0)
      command = "insert /";
    else if (strcmp(cmd, "self-insert-and-indent") == 0)
      command = "self insert and indent";
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(cmd, "new-line-and-indent") == 0) {
        if (!(script_nonneg_int(tok) || strcmp(tok, "tab") == 0 ||
              strcmp(tok, "tabs") == 0))
          return -1;
      }
      else if (strcmp(cmd, "new-line") == 0)
        return -1;
      arg = tok;
    }
    if (host_edit_send(h, command, arg, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "comment-region") == 0 ||
           strcmp(cmd, "uncomment-region") == 0 ||
           strcmp(cmd, "toggle-comment-region") == 0) {
    char *c = rest;
    char tok[32];
    const char *command = "comment region";
    const char *arg = NULL;

    if (strcmp(cmd, "uncomment-region") == 0)
      command = "uncomment region";
    else if (strcmp(cmd, "toggle-comment-region") == 0)
      command = "toggle comment region";
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "uncomment") == 0 || strcmp(tok, "toggle") == 0 ||
          strcmp(tok, "comment") == 0)
        arg = tok;
      else
        return -1;
    }
    if (host_edit_send(h, command, arg, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "flush-trailing") == 0 ||
           strcmp(cmd, "flush-trailing-whitespace") == 0 ||
           strcmp(cmd, "delete-trailing-whitespace") == 0) {
    char *c = rest;
    char tok[32];
    const char *arg = NULL;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "buffer") == 0 || strcmp(tok, "all") == 0)
        arg = tok;
      else
        return -1;
    }
    if (host_edit_send(h, "flush trailing whitespace", arg, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "trim") == 0) {
    if (host_edit_send(h, "trim", NULL, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "sort-buffer-lines") == 0 ||
           strcmp(cmd, "sort-lines") == 0) {
    const char *command = strcmp(cmd, "sort-buffer-lines") == 0
                              ? "sort buffer lines" : "sort lines";
    if (host_edit_send(h, command, NULL, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "toggle-overwrite") == 0) {
    if (h->svc) {
      if (host_edit_send(h, "toggle overwrite", NULL, "script", NULL) != 0)
        return -1;
    }
    else if (!h->core || slice_current_index(h->core) < 0) {
      printf("info edit_command command=\"toggle overwrite\" source=script "
             "ok=0 reason=not_editable no_mutation=1\n");
      fflush(stdout);
    }
    else if (!host_apply_command(h, "toggle overwrite", NULL)) {
      return -1;
    }
  }
  else if (strcmp(cmd, "delete-next-word") == 0 ||
           strcmp(cmd, "delete-previous-word") == 0) {
    const ServiceViewEntry *se = host_focused_entry(h);
    const char *action = strcmp(cmd, "delete-next-word") == 0
                             ? "delete-next-word" : "delete-previous-word";

    if (!host_entry_is_text_editable(se)) {
      printf("info clipboard action=delete-word source=script ok=0 "
             "reason=not_editable no_mutation=1\n");
      fflush(stdout);
    }
    else {
      int cb = host_clipboard_action(h, action, "script", NULL);

      if (cb < 0)
        return -1;
    }
  }
  else if (strcmp(cmd, "top-of-pane") == 0 ||
           strcmp(cmd, "bottom-of-pane") == 0) {
    const char *name = strcmp(cmd, "bottom-of-pane") == 0
                           ? "bottom of pane" : "top of pane";

    if (host_execute_named(h, name, "script", "run") != 0)
      return -1;
  }
  else if (strcmp(cmd, "complete") == 0 ||
           strcmp(cmd, "capitalize-word") == 0 ||
           strcmp(cmd, "lowercase-word") == 0 ||
           strcmp(cmd, "uppercase-word") == 0 ||
           strcmp(cmd, "transpose-words") == 0 ||
           strcmp(cmd, "transpose-chars") == 0 ||
           strcmp(cmd, "count-region") == 0 ||
           strcmp(cmd, "top-level-start") == 0 ||
           strcmp(cmd, "top-level-end") == 0) {
    const char *command = "capitalize word";

    if (strcmp(cmd, "complete") == 0)
      command = "complete";
    else if (strcmp(cmd, "lowercase-word") == 0)
      command = "lowercase word";
    else if (strcmp(cmd, "uppercase-word") == 0)
      command = "uppercase word";
    else if (strcmp(cmd, "transpose-words") == 0)
      command = "transpose words";
    else if (strcmp(cmd, "transpose-chars") == 0)
      command = "transpose chars";
    else if (strcmp(cmd, "count-region") == 0)
      command = "count region";
    else if (strcmp(cmd, "top-level-start") == 0)
      command = "top level start";
    else if (strcmp(cmd, "top-level-end") == 0)
      command = "top level end";
    if (host_edit_send(h, command, NULL, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "flush-lines") == 0 ||
           strcmp(cmd, "flush-lines-regex") == 0 ||
           strcmp(cmd, "keep-lines") == 0 ||
           strcmp(cmd, "keep-lines-regex") == 0) {
    char *needle = trim_script_rest(rest);
    const char *command = "flush lines";

    if (!needle[0] || strlen(needle) > 200)
      return -1;
    if (strcmp(cmd, "flush-lines-regex") == 0)
      command = "flush lines regex";
    else if (strcmp(cmd, "keep-lines") == 0)
      command = "keep lines";
    else if (strcmp(cmd, "keep-lines-regex") == 0)
      command = "keep lines regex";
    if (host_edit_send(h, command, needle, "script", NULL) != 0)
      return -1;
  }
  else if (strcmp(cmd, "run-line") == 0 || strcmp(cmd, "runline") == 0) {
    char *c = rest;
    char tok[32];
    int line = 0;
    int has_line = 0;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (!script_nonneg_int(tok))
        return -1;
      line = atoi(tok);
      has_line = 1;
    }
    if (!host_run_source_send(h, "line", line, has_line, 0, 0, 0, 0, 0, 0))
      return -1;
  }
  else if (strcmp(cmd, "run-code") == 0 || strcmp(cmd, "runcode") == 0) {
    char *c = rest;
    char tok[32];
    int line = 0, col = 0;
    int has_line = 0, has_col = 0;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (!script_nonneg_int(tok))
        return -1;
      line = atoi(tok);
      has_line = 1;
    }
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (!script_nonneg_int(tok))
        return -1;
      col = atoi(tok);
      has_col = 1;
    }
    if (has_col && !has_line)
      return -1;
    if (!host_run_source_send(h, "code", line, has_line, col, has_col,
                              0, 0, 0, 0))
      return -1;
  }
  else if (strcmp(cmd, "run-region") == 0 || strcmp(cmd, "runregion") == 0) {
    char *c = rest;
    char tok[32];
    int start_line, end_line;

    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !script_nonneg_int(tok))
      return -1;
    start_line = atoi(tok);
    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !script_nonneg_int(tok))
      return -1;
    end_line = atoi(tok);
    if (!host_run_source_send(h, "region", 0, 0, 0, 0,
                              start_line, 1, end_line, 1))
      return -1;
  }
  else if (strcmp(cmd, "run-code-region") == 0 ||
           strcmp(cmd, "runcoderegion") == 0) {
    char *c = rest;
    char tok[32];
    int start_line, end_line;

    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !script_nonneg_int(tok))
      return -1;
    start_line = atoi(tok);
    if (!split_script_word(&c, tok, sizeof(tok)) ||
        !script_nonneg_int(tok))
      return -1;
    end_line = atoi(tok);
    if (!host_run_source_send(h, "code", 0, 0, 0, 0,
                              start_line, 1, end_line, 1))
      return -1;
  }
  else
    return -1;
  return 0;
}


static int run_host_script(Host *h) {
  FILE *f;
  char line[16384];
  int step = 0;
  const char *fast_env = getenv("TRICH_HOST_TEST_FAST_STEPS");
  int fast_steps = fast_env && fast_env[0] && fast_env[0] != '0';

  if (!h->opt.script_path)
    return 0;
  f = fopen(h->opt.script_path, "r");
  if (!f) {
    fprintf(stderr, "host: cannot open script %s: %s\n", h->opt.script_path,
            strerror(errno));
    return -1;
  }
  if (h->opt.ppm_step_dir)
    (void)mkdir(h->opt.ppm_step_dir, 0777);
  while (fgets(line, sizeof(line), f)) {
    char *p = line;
    char *sp;
    char cmd[64];
    char rest[16000];
    int rc;
    char cmd_copy[128];

    while (*p == ' ' || *p == '\t')
      p++;
    {
      size_t n = strlen(p);

      while (n > 0 && (p[n - 1] == '\n' || p[n - 1] == '\r'))
        p[--n] = '\0';
    }
    if (*p == '\0' || *p == '#')
      continue;
    sp = p;
    while (*sp && *sp != ' ' && *sp != '\t')
      sp++;
    {
      size_t n = (size_t)(sp - p);

      if (n >= sizeof(cmd))
        n = sizeof(cmd) - 1;
      memcpy(cmd, p, n);
      cmd[n] = '\0';
    }
    snprintf(rest, sizeof(rest), "%s", trim_script_rest(sp));
    snprintf(cmd_copy, sizeof(cmd_copy), "%s", cmd);
    host_latency_source_push(h, HOST_LAT_SRC_SCRIPT);
    if (strcmp(cmd_copy, "text") == 0)
      host_latency_input_begin(h, "text", 0);
    else if (strcmp(cmd_copy, "dir") == 0)
      host_latency_input_begin(h, "dir", 0);
    else if (strcmp(cmd_copy, "key") == 0 || strcmp(cmd_copy, "rawkey") == 0 ||
             strcmp(cmd_copy, "repeat-tick") == 0)
      host_latency_input_begin(h, "key", strcmp(cmd_copy, "repeat-tick") == 0);
    else
      host_latency_input_begin(h, "script", 0);
    rc = run_script_command(h, cmd, rest);
    host_latency_input_end(h);
    host_latency_source_pop(h);
    step++;
    if (rc != 0) {
      printf("info script_step index=%d command=%s ok=0\n", step, cmd_copy);
      fflush(stdout);
      fclose(f);
      return -1;
    }
    if (host_pump_service(h, 0, 0) != 0) {
      fclose(f);
      return -1;
    }
    (void)host_primary_sync(h, "script");
    if (fast_steps) {
      host_ts_poll_async(h);
      if (h->svc) {
        double sync_deadline = now_ms() + 500.0;

        /* Wait for synchronous service responses before rendering the step
         * frame so the step log/PPM deterministically reflects the reply
         * (matching the normal frame-callback settle window). */
        while (service_client_outstanding_sync(h->svc) > 0 &&
               now_ms() < sync_deadline) {
          if (host_pump_service(h, 5, 0) != 0) {
            fclose(f);
            return -1;
          }
        }
        host_ts_poll_async(h);
      }
      if (present_step_fast(h) != 0) {
        fclose(f);
        return -1;
      }
      /* The test-only fast step rendered its frame without commit; it still
       * satisfies the per-frame async scroll gate (keep deterministic
       * --async-scroll script sequences from wedging on frame_sent). */
      host_scroll_async_frame_release(h, "script_frame");
      /* Match the original frame-wait settle window just enough for service
       * replies/events triggered by this step to be logged on this step. */
      if (h->svc) {
        int settle;
        const char *settle_env = getenv("TRICH_HOST_TEST_STEP_SETTLE_MS");
        int settle_ms = settle_env && settle_env[0] ? atoi(settle_env) : 2;

        if (settle_ms < 0)
          settle_ms = 0;
        for (settle = 0; settle < 8; settle++) {
          const ServiceView *bv = service_client_view(h->svc);
          uint64_t bseq = bv ? bv->seq : 0;
          int running = 0;

          if (bv) {
            const ServiceViewEntry *ae = service_active_entry(bv);

            running = ae && host_entry_is_output(ae) && ae->output_running;
          }
          if (host_pump_service(h, settle_ms, 0) != 0) {
            fclose(f);
            return -1;
          }
          bv = service_client_view(h->svc);
          if (!running && (bv ? (uint64_t)bv->seq : 0) == bseq)
            break;
        }
      }
      host_ts_poll_async(h);
    }
    else if (present_sync(h, 0, 0) != 0) {
      fclose(f);
      return -1;
    }
    {
      const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
      const ServiceViewEntry *ae = service_active_entry(v);
      const ServicePane *sp = service_active_pane(v);
      const ServiceViewEntry *sae = sp && sp->view
          ? service_view_find_entry(v, sp->view) : NULL;
      int scroll_x = sp ? host_pane_scroll_x_clamped(h, v, sp, sae)
                        : h->scroll_left;
      int viewport_cols = sp
          ? host_pane_content_cols_for(h, sp, sae)
          : (h->svc && v && v->has_buffer
                 ? host_service_local_content_cols(h, v)
                 : (h->core ? host_core_content_cols(h)
                            : (h->vis_cols > 0 ? h->vis_cols : 0)));
      int max_line_cols = 0;
      int response_ok = h->svc ? service_client_last_ok(h->svc) : 1;
      const char *code = h->svc ? service_client_last_code(h->svc) : "";
      char stepcmd[256];

      if (strcmp(cmd_copy, "yell") == 0 || strcmp(cmd_copy, "say") == 0) {
        snprintf(stepcmd, sizeof(stepcmd), "%.80s <redacted>", cmd_copy);
      }
      else if (strcmp(cmd_copy, "search") == 0 ||
          strcmp(cmd_copy, "workspace-search") == 0 ||
          strcmp(cmd_copy, "symbols") == 0 ||
          strcmp(cmd_copy, "workspace-symbol") == 0 ||
          strcmp(cmd_copy, "workspace-symbols") == 0 ||
          strcmp(cmd_copy, "references") == 0 ||
          strcmp(cmd_copy, "man") == 0 ||
          strcmp(cmd_copy, "vc") == 0 ||
          strcmp(cmd_copy, "samples") == 0 ||
          strcmp(cmd_copy, "options") == 0 ||
          strcmp(cmd_copy, "buffers") == 0 ||
          strcmp(cmd_copy, "describe-buffer") == 0 ||
          strcmp(cmd_copy, "about") == 0 ||
          strcmp(cmd_copy, "test-buf") == 0 ||
          strcmp(cmd_copy, "testbuf") == 0 ||
          strcmp(cmd_copy, "describe-command") == 0 ||
          strcmp(cmd_copy, "describe-bindings") == 0) {
        char *cp = rest;
        char act[24];

        if (split_script_word(&cp, act, sizeof(act)))
          snprintf(stepcmd, sizeof(stepcmd), "%.80s %.23s <redacted>",
                   cmd_copy, act);
        else
          snprintf(stepcmd, sizeof(stepcmd), "%.80s <redacted>", cmd_copy);
      }
      else if (strcmp(cmd_copy, "top-filter") == 0 ||
               strcmp(cmd_copy, "top-select") == 0) {
        snprintf(stepcmd, sizeof(stepcmd), "%.80s <redacted>", cmd_copy);
      }
      else if (strcmp(cmd_copy, "text") == 0 &&
               ((h->host_prompt_active &&
                 (strcmp(h->host_prompt_kind, "search-query") == 0 ||
                  strcmp(h->host_prompt_kind, "search-path") == 0 ||
                  strcmp(h->host_prompt_kind, "search-results") == 0 ||
                  strcmp(h->host_prompt_kind, "workspace-symbol") == 0 ||
                  strcmp(h->host_prompt_kind, "references-list") == 0 ||
                  strcmp(h->host_prompt_kind, "man-query") == 0 ||
                  strcmp(h->host_prompt_kind, "vc-log-search") == 0 ||
                  strcmp(h->host_prompt_kind, "vc-commit") == 0 ||
                  strcmp(h->host_prompt_kind, "top-filter") == 0 ||
                  strcmp(h->host_prompt_kind, "dir-chmod") == 0 ||
                  strcmp(h->host_prompt_kind, "spell-check") == 0 ||
                  strcmp(h->host_prompt_kind, "describe-command") == 0)) ||
                h->options.active || host_options_active(h) ||
                host_buffers_active(h) || host_describe_active(h) ||
                host_about_active(h) || host_test_buf_active(h) ||
                host_describe_command_active(h) ||
                host_describe_bindings_active(h) ||
                host_messages_active(h))) {
        snprintf(stepcmd, sizeof(stepcmd), "%.80s <redacted>", cmd_copy);
      }
      else if (strcmp(cmd_copy, "clipboard") == 0 &&
          (strncmp(rest, "set ", 4) == 0 || strncmp(rest, "write ", 6) == 0 ||
           strncmp(rest, "primary-set ", 12) == 0)) {
        char *cp = rest;
        char act[24];

        if (split_script_word(&cp, act, sizeof(act)))
          snprintf(stepcmd, sizeof(stepcmd), "%.80s %.23s <redacted>",
                   cmd_copy, act);
        else
          snprintf(stepcmd, sizeof(stepcmd), "%.80s <redacted>", cmd_copy);
      }
      else
        snprintf(stepcmd, sizeof(stepcmd), "%.80s%s%.120s", cmd_copy,
                 rest[0] ? " " : "", rest);
      if (sp && sae)
        (void)host_pane_max_scroll_x_metrics(h, v, sp, sae, &max_line_cols);
      else if (h->svc && v && v->has_buffer)
        (void)host_service_local_max_scroll_x_metrics(h, v, &max_line_cols);
      else if (h->core)
        (void)host_core_max_scroll_x_metrics(h, &max_line_cols);
      printf("info script_step index=%d command=%.120s seq=%d focus=%s "
             "active_pane=%s panes=%d views=%d response_ok=%d response_code=%s "
             "active_kind=%s active_title=\"%s\" ink_pixels=%ld "
             "buffer_ink_pixels=%ld scroll_x=%d viewport_cols=%d "
             "max_line_cols=%d display_col=%d point_offset=%d "
             "cursor_col=%d cursor_line=%d\n",
             step, stepcmd, v ? v->seq : 0, v && v->focus ? v->focus : "",
             v && v->active_pane ? v->active_pane : "",
             v ? v->n_panes : 0, v ? v->n_entries : 0, response_ok,
             code ? code : "", ae && ae->kind ? ae->kind : "",
             ae && ae->title ? ae->title : "", h->ink_pixels,
             h->buffer_ink_pixels, scroll_x, viewport_cols, max_line_cols,
             h->cursor_display_col, h->cursor_point_offset, h->cursor_x,
             h->cursor_y);
      fflush(stdout);
    }
    if (h->restart_requested)
      break;
    if (h->opt.ppm_step_dir && h->mapped && h->buffers_allocated) {
      char ppath[1024];
      ShmBuffer *pb = &h->buffers[(h->current_buffer + 1) % 2];

      snprintf(ppath, sizeof(ppath), "%s/step-%02d.ppm",
               h->opt.ppm_step_dir, step);
      if (write_ppm(pb, ppath) != 0) {
        fclose(f);
        return -1;
      }
      printf("info script_ppm step=%d path=%s\n", step, ppath);
      fflush(stdout);
    }
  }
  fclose(f);
  if (h->opt.ppm_path) {
    if (present_sync(h, 0, 1) != 0)
      return -1;
  }
  return 0;
}


/* ---------- interactive loop ---------- */

static int redraw_if_needed(Host *h) {
  host_pane_drag_tick(h);
  host_assist_drag_tick(h);
  host_scroll_flush(h);
  if (host_apply_pending_resize(h) != 0)
    return -1;
  if (host_first_expose_ready(h)) {
    h->first_expose_pending = 0;
    h->redraw_needed = 1;
    h->present_force_damage = 1;
    printf("info first_expose trigger=post_map mapped=1 frame_pending=%d\n",
           h->frame_pending);
    fflush(stdout);
  }
  host_cursor_refresh(h, "redraw");
  if (h->redraw_needed && host_present_ready(h)) {
    int pr = present_frame(h, 0, h->svc != NULL && h->opt.ppm_final);

    if (pr != 0)
      return pr;
    if (!h->redraw_needed && h->scroll_async_frame_sent)
      host_scroll_async_frame_release(h, "no_dirty_rows");
    return 0;
  }
  return 0;
}


static int event_loop(Host *h) {
  host_latency_bench_start(h);
  while (h->running && !host_stop_requested()) {
    int timeout = -1;
    int r;
    double now;

    now = now_ms();
    host_build_generation_tick(h, now);
    host_topbar_clock_sync(h, 1);
    if (h->repeat_key && h->repeat_rate > 0) {
      double rem = h->repeat_next_ms - now;

      timeout = rem <= 0.0 ? 0 : (int)(rem + 0.999);
    }
    if (h->axis_fling_active) {
      double rem = h->axis_fling_next_ms - now;
      int ms = rem <= 0.0 ? 0 : (int)(rem + 0.999);

      if (timeout < 0 || ms < timeout)
        timeout = ms;
    }
    else if (h->axis_motion_pending) {
      double rem = h->axis_last_motion_ms + AXIS_FLING_IDLE_MS - now;
      int ms = rem <= 0.0 ? 0 : (int)(rem + 0.999);

      if (timeout < 0 || ms < timeout)
        timeout = ms;
    }
    if (h->svc && h->opt.exit_after_ms > 0) {
      double rem = h->exit_deadline_ms - now_ms();

      if (rem <= 0.0) {
        printf("info host_detach reason=exit_after_ms\n");
        fflush(stdout);
        h->running = 0;
        break;
      }
      {
        int ms = (int)(rem + 0.999);

        if (timeout < 0 || ms < timeout)
          timeout = ms;
      }
    }
    if (h->host_echo_kind == HOST_ECHO_YELL &&
        h->host_echo_hot_until_ms > 0.0) {
      double rem = h->host_echo_hot_until_ms - now;

      if (rem <= 0.0)
        timeout = 0;
      else {
        int ms = (int)(rem + 0.999);

        if (timeout < 0 || ms < timeout)
          timeout = ms;
      }
    }
    if (h->svc && h->opt.exit_on_external_update && h->external_update)
      timeout = 0;
    if (h->pdrag_active && h->pdrag_pending) {
      double rem = h->pdrag_next_send_ms - now;
      int ms = rem <= 0.0 ? 0 : (int)(rem + 0.999);

      if (timeout < 0 || ms < timeout)
        timeout = ms;
    }
    if (host_ts_is_pending(h) && (timeout < 0 || timeout > 4))
      timeout = 4;
    if (h->build_generation &&
        (timeout < 0 || timeout > HOST_BUILD_GENERATION_POLL_MS))
      timeout = HOST_BUILD_GENERATION_POLL_MS;
    if (host_topbar_clock_enabled(h) &&
        host_topbar_clock_geom(h, NULL, NULL, NULL, NULL)) {
      int ms = host_topbar_clock_wake_ms();

      if (timeout < 0 || ms < timeout)
        timeout = ms;
    }
    {
      int lat_timeout;
      int bench_ran = host_latency_bench_tick(h, now_ms());

      lat_timeout = host_latency_bench_timeout_ms(h);
      /* Only spin (timeout 0) when redraw_if_needed can actually present.
       * While frame pacing or buffer rotation blocks it, poll must sleep
       * until the compositor frame-done/release or service/input fd becomes
       * readable instead of burning CPU in a zero-timeout loop. */
      if (bench_ran || (h->redraw_needed && host_present_ready(h)) ||
          host_first_expose_ready(h))
        timeout = 0;
      else if (lat_timeout >= 0 && (timeout < 0 || lat_timeout < timeout))
        timeout = lat_timeout;
      if (h->repeat_key && h->repeat_rate > 0) {
        double rem = h->repeat_next_ms - now_ms();
        int ms = rem <= 0.0 ? 0 : (int)(rem + 0.999);

        if (timeout < 0 || ms < timeout)
          timeout = ms;
      }
    }
    if (host_scroll_async_wake_needed(h))
      timeout = 0;
    host_latency_note_dispatch(h, timeout);
    r = host_dispatch(h, timeout);
    if (r < 0) {
      fprintf(stderr, "host: Wayland connection error: %s\n",
              strerror(errno));
      return -1;
    }
    host_input_post_pump(h);
    host_ts_poll_async(h);
    (void)host_primary_sync(h, "event_loop");
    if (h->repeat_key && h->repeat_rate > 0 &&
        now_ms() >= h->repeat_next_ms)
      host_repeat_tick(h, 1, "loop");
    host_topbar_clock_sync(h, 1);
    now = now_ms();
    if (h->host_echo_kind == HOST_ECHO_YELL &&
        h->host_echo_hot_until_ms > 0.0 &&
        now >= h->host_echo_hot_until_ms) {
      h->host_echo_hot_until_ms = 0.0;
      h->redraw_needed = 1;
    }
    if (!h->axis_fling_active && h->axis_motion_pending &&
        now >= h->axis_last_motion_ms + AXIS_FLING_IDLE_MS) {
      if (h->axis_last_vertical_touchpad &&
          axis_is_touchpad(h->axis_source) &&
          fabs(h->axis_vel_y) >= AXIS_FLING_START_VELOCITY)
        host_axis_fling_start(h, h->axis_vel_y, "idle");
      h->axis_motion_pending = 0;
      axis_velocity_reset(h);
      h->axis_last_vertical_touchpad = 0;
    }
    if (h->axis_fling_active && now >= h->axis_fling_next_ms) {
      double dt = now - h->axis_fling_last_ms;
      double tick_ms = h->scroll_async_mode ? AXIS_FLING_INTERACTIVE_TICK_MS
                                            : AXIS_FLING_TICK_MS;

      if (!isfinite(dt) || dt < 1.0)
        dt = tick_ms;
      if (dt > 100.0)
        dt = 100.0;
      h->axis_fling_last_ms = now;
      h->axis_fling_next_ms = now + tick_ms;
      host_axis_fling_tick(h, dt);
    }
    if (h->svc && h->opt.exit_after_ms > 0 &&
        now_ms() >= h->exit_deadline_ms) {
      printf("info host_detach reason=exit_after_ms\n");
      fflush(stdout);
      h->running = 0;
      break;
    }
    host_scroll_flush(h);
    if (host_scroll_async_pump(h) < 0)
      return -1;
    if (redraw_if_needed(h) != 0)
      return -1;
    if (!h->opt.quiet_log)
      fflush(stdout);
    if (h->svc) {
      const ServiceView *v = service_client_view(h->svc);

      if (h->opt.exit_after_seq > 0 && v->seq >= h->opt.exit_after_seq) {
        if (h->redraw_needed)
          continue;
        printf("info host_detach reason=exit_after_seq seq=%d\n", v->seq);
        fflush(stdout);
        h->running = 0;
      }
      else if (h->opt.exit_on_external_update && h->external_update) {
        if (h->redraw_needed)
          continue;
        printf("info host_detach reason=external_update seq=%d\n", v->seq);
        fflush(stdout);
        h->running = 0;
      }
    }
    if (h->running && !host_input_has_work(h) &&
        host_latency_bench_should_exit(h, now_ms())) {
      printf("info host_detach reason=latency_bench_done\n");
      fflush(stdout);
      h->running = 0;
    }
  }
  if (h->svc && !host_stop_requested() && host_input_has_work(h))
    (void)host_input_barrier(h);
  if (host_stop_requested()) {
    printf("info host_exit reason=signal sig=%d\n", (int)g_host_stop_signal);
    fflush(stdout);
    h->running = 0;
  }
  return 0;
}


static void cleanup(Host *h) {
  int i;

  host_write_window_state(h);
  for (i = 0; i < HOST_FRAME_CB_MAX; i++) {
    HostFrameCb *fc = &h->frame_cbs[i];

    if (fc->used && fc->cb)
      wl_callback_destroy(fc->cb);
    memset(fc, 0, sizeof(*fc));
  }
  h->frame_pending = 0;
  if (h->xdg_toplevel)
    xdg_toplevel_destroy(h->xdg_toplevel);
  if (h->xdg_surface)
    xdg_surface_destroy(h->xdg_surface);
  buffers_destroy(h);
  if (h->surface)
    wl_surface_destroy(h->surface);

  host_primary_on_unfocus(h, 0, "cleanup");
  host_clipboard_cleanup(h);
  if (h->primary_source)
    wl_data_source_destroy(h->primary_source);
  if (h->primary_sel_manager) {
    zwp_primary_selection_device_manager_v1_destroy(h->primary_sel_manager);
    h->primary_sel_manager = NULL;
  }
  destroy_offer(h->pending_offer);
  destroy_offer(h->drag_offer);
  if (h->data_device)
    wl_data_device_destroy(h->data_device);
  if (h->data_device_manager)
    wl_data_device_manager_destroy(h->data_device_manager);

  if (h->touch) {
    if (wl_proxy_get_version((struct wl_proxy *)h->touch) >= 3)
      wl_touch_release(h->touch);
    else
      wl_touch_destroy(h->touch);
  }
  if (h->pointer) {
    if (wl_proxy_get_version((struct wl_proxy *)h->pointer) >= 3)
      wl_pointer_release(h->pointer);
    else
      wl_pointer_destroy(h->pointer);
  }
  host_cursor_cleanup(h);
  if (h->keyboard) {
    if (wl_proxy_get_version((struct wl_proxy *)h->keyboard) >= 3)
      wl_keyboard_release(h->keyboard);
    else
      wl_keyboard_destroy(h->keyboard);
  }
  if (h->seat) {
    if (h->seat_version >= 5)
      wl_seat_release(h->seat);
    else
      wl_seat_destroy(h->seat);
  }
  if (h->wm_base)
    xdg_wm_base_destroy(h->wm_base);
  if (h->shm)
    wl_shm_destroy(h->shm);
  if (h->compositor)
    wl_compositor_destroy(h->compositor);
  {
    Output *o = h->outputs;

    while (o) {
      Output *next = o->next;

      if (o->wl_output)
        wl_output_destroy(o->wl_output);
      free(o);
      o = next;
    }
  }
  if (h->registry)
    wl_registry_destroy(h->registry);
  if (h->display) {
    wl_display_flush(h->display);
    wl_display_disconnect(h->display);
  }

  if (h->compose_state)
    xkb_compose_state_unref(h->compose_state);
  if (h->compose_table)
    xkb_compose_table_unref(h->compose_table);
  if (h->xkb_state)
    xkb_state_unref(h->xkb_state);
  if (h->xkb_keymap)
    xkb_keymap_unref(h->xkb_keymap);
  if (h->xkb_context)
    xkb_context_unref(h->xkb_context);

  if (h->hb_buf)
    hb_buffer_destroy(h->hb_buf);
  if (h->hb_font)
    hb_font_destroy(h->hb_font);
  if (h->face)
    FT_Done_Face(h->face);
  host_icon_font_free(h);
  host_fallback_free(h);
  if (h->ft)
    FT_Done_FreeType(h->ft);
  if (h->fc_match)
    FcPatternDestroy(h->fc_match);
  if (h->fc_pat)
    FcPatternDestroy(h->fc_pat);

  host_ts_cleanup(h);
  host_render_caches_free(h);
  host_options_cleanup(h);
  service_search_result_free(&h->search.result);
  host_symbols_cleanup(h);
  service_man_result_free(&h->man.result);
  service_vc_result_free(&h->vc.result);
  host_scroll_log_summary(h);
  host_input_shutdown(h);
  if (h->svc)
    service_client_free(h->svc);
  if (h->core)
    slice_free(h->core);
  host_prompt_cleanup(h);
  host_prompt_parked_free(h);
  if (h->owned_work) {
    remove_tree_host(h->owned_work);
    free(h->owned_work);
  }
  if (h->profile_cmds) {
    free(h->profile_cmds);
    h->profile_cmds = NULL;
    h->n_profile_cmds = 0;
  }
  host_latency_finish(h);
  host_latency_free(h);
  free(h->build_generation);
  h->build_generation = NULL;
}


static void remove_tree_host(const char *path) {
  struct stat st;

  if (lstat(path, &st) != 0)
    return;
  if (S_ISDIR(st.st_mode)) {
    DIR *d = opendir(path);
    struct dirent *ent;

    if (d) {
      while ((ent = readdir(d)) != NULL) {
        char child[1024];

        if (strcmp(ent->d_name, ".") == 0 ||
            strcmp(ent->d_name, "..") == 0)
          continue;
        snprintf(child, sizeof(child), "%s/%s", path, ent->d_name);
        remove_tree_host(child);
      }
      closedir(d);
    }
    rmdir(path);
  }
  else
    unlink(path);
}


static int make_temp_work(Host *h) {
  char tmpl[] = "/tmp/opencode/trich-host-XXXXXX";

  mkdir("/tmp/opencode", 0777);
  if (mkdtemp(tmpl) == NULL) {
    fprintf(stderr, "host: cannot create temp work dir: %s\n",
            strerror(errno));
    return -1;
  }
  h->owned_work = strdup(tmpl);
  if (!h->owned_work) {
    remove_tree_host(tmpl);
    fprintf(stderr, "host: out of memory\n");
    return -1;
  }
  h->opt.work_dir = h->owned_work;
  return 0;
}


static int split_file_path(const char *arg, char **out_root,
                           char **out_name) {
  const char *slash = strrchr(arg, '/');
  char *root;
  char *name;

  if (!arg || arg[0] == '\0') {
    fprintf(stderr, "host: empty file argument\n");
    return -1;
  }
  if (!slash) {
    root = strdup(".");
    name = strdup(arg);
  }
  else {
    if (slash == arg)
      root = strdup("/");
    else {
      size_t n = (size_t)(slash - arg);

      root = malloc(n + 1);
      if (root) {
        memcpy(root, arg, n);
        root[n] = '\0';
      }
    }
    name = strdup(slash + 1);
  }
  if (!root || !name || name[0] == '\0') {
    fprintf(stderr, "host: invalid file argument: %s\n", arg);
    free(root);
    free(name);
    return -1;
  }
  *out_root = root;
  *out_name = name;
  return 0;
}


static char *trim_copy(const char *src) {
  const char *start = src;
  const char *end;
  size_t n;
  char *out;

  while (*start == ' ' || *start == '\t' || *start == '\n' || *start == '\r')
    start++;
  end = start + strlen(start);
  while (end > start && (end[-1] == ' ' || end[-1] == '\t' ||
                         end[-1] == '\n' || end[-1] == '\r'))
    end--;
  n = (size_t)(end - start);
  if (n == 0)
    return NULL;
  out = malloc(n + 1);
  if (!out)
    return NULL;
  memcpy(out, start, n);
  out[n] = '\0';
  return out;
}


static int read_secret_file_path(const char *path, const char *label, char **out,
                                 char *err, size_t errcap) {
  char buf[4096];
  FILE *f;
  size_t n;
  struct stat st;

  *out = NULL;
  if (stat(path, &st) != 0) {
    snprintf(err, errcap, "%s: %s", label, strerror(errno));
    return -1;
  }
  if (!S_ISREG(st.st_mode)) {
    snprintf(err, errcap, "%s is not a regular file: %s", label, path);
    return -1;
  }
  if ((st.st_mode & 077) != 0) {
    snprintf(err, errcap, "%s %s permissions must be 0600", label, path);
    return -1;
  }
  f = fopen(path, "rb");
  if (!f) {
    snprintf(err, errcap, "%s: %s", label, strerror(errno));
    return -1;
  }
  n = fread(buf, 1, sizeof(buf) - 1, f);
  fclose(f);
  buf[n] = '\0';
  *out = trim_copy(buf);
  if (!*out) {
    snprintf(err, errcap, "%s is empty: %s", label, path);
    return -1;
  }
  return 0;
}


static int read_host_token(const Options *o, char **out, char *err,
                           size_t errcap) {
  *out = NULL;
  if (o->token_file)
    return read_secret_file_path(o->token_file, "token file", out, err,
                                 errcap);
  if (o->token_env) {
    const char *v = getenv(o->token_env);

    if (!v || !v[0]) {
      snprintf(err, errcap, "token environment variable is unset or empty: %s",
               o->token_env);
      return -1;
    }
    *out = trim_copy(v);
    if (!*out) {
      snprintf(err, errcap, "token environment variable is empty: %s", o->token_env);
      return -1;
    }
    return 0;
  }
  snprintf(err, errcap, "socket mode needs --token-file or --token-env");
  return -1;
}


static int init_service_client(Host *h) {
  char err[512];
  char *token = NULL;
  char *host_token = NULL;
  int request_processes = h->opt.host_token_file != NULL;
  int rc;
  int fallback = 0;
  int fallback_schema = 0;
  int initial_resized = 0;
  int initial_cols;
  int initial_rows;
  char fallback_reason[128];

  fallback_reason[0] = '\0';
  /* Compute the host viewport (cols/rows from the configured window, scale
   * and shaped glyph metrics) before attaching so the initial service view
   * can be requested at the final size in one roundtrip instead of default
   * size + post-attach resize + second view serialization. */
  layout_sync_pre_service(h);
  initial_cols = h->vis_cols > 0 ? h->vis_cols : 0;
  initial_rows = h->vis_rows > 0 ? h->vis_rows + 1 : 0;
  host_file_root_init(h);
  if (read_host_token(&h->opt, &token, err, sizeof(err)) != 0) {
    fprintf(stderr, "host: %s\n", err);
    return -1;
  }
  if (h->opt.host_token_file &&
      read_secret_file_path(h->opt.host_token_file, "host token file",
                            &host_token, err, sizeof(err)) != 0) {
    if (token) {
      memset(token, 0, strlen(token));
      free(token);
    }
    fprintf(stderr, "host: %s\n", err);
    return -1;
  }
  h->svc = service_client_new();
  if (!h->svc) {
    if (token) {
      memset(token, 0, strlen(token));
      free(token);
    }
    if (host_token) {
      memset(host_token, 0, strlen(host_token));
      free(host_token);
    }
    fprintf(stderr, "host: out of memory\n");
    return -1;
  }
  if (h->opt.windowed_view) {
    rc = service_client_attach_ext_sized(h->svc, h->opt.socket_path, token,
                                         h->opt.role, 1, 1, request_processes,
                                         request_processes, host_token,
                                         initial_cols, initial_rows,
                                         &initial_resized, err, sizeof(err));
    if (rc == 1) {
      fallback = 1;
      fallback_schema = service_client_server_view_schema(h->svc);
      snprintf(fallback_reason, sizeof(fallback_reason), "%.120s", err);
      service_client_close(h->svc);
      rc = service_client_attach_ext_sized(h->svc, h->opt.socket_path,
                                           token, h->opt.role, 0, 0,
                                           request_processes,
                                           request_processes, host_token,
                                           initial_cols, initial_rows,
                                           &initial_resized, err,
                                           sizeof(err));
    }
  }
  else {
    rc = service_client_attach_ext_sized(h->svc, h->opt.socket_path, token,
                                         h->opt.role, 0, 0, request_processes,
                                         request_processes, host_token,
                                         initial_cols, initial_rows,
                                         &initial_resized, err, sizeof(err));
  }
  if (token) {
    memset(token, 0, strlen(token));
    free(token);
  }
  if (host_token) {
    memset(host_token, 0, strlen(host_token));
    free(host_token);
  }
  if (rc != 0) {
    fprintf(stderr, "host: service attach failed: %s\n", err);
    return -1;
  }
  h->windowed_on = h->opt.windowed_view && !fallback;
  mark(&h->tm, "service_attach");
  printf("info service_attach socket=%s role=%s seq=%d auth=token\n",
         h->opt.socket_path, h->opt.role,
         service_client_view(h->svc)->seq);
  if (initial_resized) {
    h->svc_req_cols = initial_cols;
    h->svc_req_rows = initial_rows;
    printf("info window_event type=resize cols=%d rows=%d seq=-1\n",
           initial_cols, initial_rows);
  }
  if (request_processes) {
    const char *pm = service_client_processes_access_mode(h->svc);

    printf("info service_processes mode=%s granted=%d\n",
           pm && pm[0] ? pm : "unknown",
           service_client_processes_granted(h->svc));
    printf("info service_process_actions granted=%d\n",
           service_client_has_negotiated(h->svc, "process-actions"));
    if (service_client_docker_access_present(h->svc) ||
        service_client_has_negotiated(h->svc, "docker") ||
        service_client_has_negotiated(h->svc, "docker-actions")) {
      char dpol[64], drsn[96];

      log_escape_text(service_client_docker_stop_policy(h->svc), dpol,
                      sizeof(dpol));
      log_escape_text(service_client_docker_stop_reason(h->svc), drsn,
                      sizeof(drsn));
      printf("info service_docker_access present=%d granted=%d "
             "negotiated=%d stop_granted=%d stop_policy=%s stop_reason=%s\n",
             service_client_docker_access_present(h->svc),
             service_client_docker_granted(h->svc),
             service_client_has_negotiated(h->svc, "docker"), 
             service_client_docker_stop_granted(h->svc), dpol, drsn);
    }
  }

  if (h->opt.windowed_view) {
    if (fallback) {
      char er[160];

      log_escape_text(fallback_reason, er, sizeof(er));
      printf("info service_window mode=legacy fallback=1 reason=%s schema=%d\n",
             er, fallback_schema);
    }
    else {
      h->service_view_only =
          service_client_has_negotiated(h->svc, "view-only-events");
      printf("info service_window mode=windowed schema=%d view_only=%d\n",
             service_client_negotiated_schema(h->svc), h->service_view_only);
    }
  }
  fflush(stdout);
  if (host_pump_service(h, 0, 0) != 0)
    return -1;
  host_prompt_drafts_restore(h);
  {
    int k;

    for (k = 0; k < h->opt.n_send_keys; k++)
      if (!host_apply_key_seq(h, h->opt.send_keys[k]))
        fprintf(stderr, "host: send-key failed\n");
  }
  if (h->opt.send_text && !host_apply_text_input(h, h->opt.send_text))
    fprintf(stderr, "host: send-text failed\n");
  if (h->opt.has_send_point) {
    char off[32];

    snprintf(off, sizeof(off), "%ld", h->opt.send_point);
    if (!host_apply_command(h, "set-point", off))
      fprintf(stderr, "host: send-point failed\n");
  }
  if (h->opt.send_quit && !host_apply_command(h, "quit", NULL))
    fprintf(stderr, "host: send-quit failed\n");
  return 0;
}


static int init_core(Host *h) {
  SliceResult res;
  int ok = 0;

  if (h->opt.socket_path)
    return init_service_client(h);
  slice_result_init(&res);
  if (h->opt.scenario_path) {
    h->core = slice_new(h->opt.work_dir);
    h->scenario_mode = 1;
    ok = h->core != NULL;
  }
  else if (h->opt.file_arg) {
    char *root = NULL;
    char *name = NULL;

    if (split_file_path(h->opt.file_arg, &root, &name) != 0)
      return -1;
    h->core = slice_new(root);
    ok = h->core && slice_open(h->core, name, &res);
    if (h->core && !ok) {
      slice_result_free(&res);
      slice_result_init(&res);
      ok = slice_open_text(h->core, name, "", &res);
      if (ok)
        printf("info core_new_file=%s\n", name);
    }
    free(root);
    free(name);
  }
  else {
    h->core = slice_new(NULL);
    ok = h->core &&
         slice_open_text(h->core, "*scratch*", h->opt.text, &res);
  }
  if (!ok) {
    fprintf(stderr, "host: core init failed: %s\n",
            res.error[0] ? res.error : "out of memory");
    slice_result_free(&res);
    return -1;
  }
  printf("info core buffer=%s point=%zu cols=%d rows=%d\n",
         slice_current_index(h->core) >= 0 ? slice_current_name(h->core)
                                           : "(none)",
         slice_current_index(h->core) >= 0 ? slice_point(h->core) : (size_t)0,
         slice_cols(h->core), slice_rows(h->core));
  fflush(stdout);
  slice_result_free(&res);
  return 0;
}


int main(int argc, char **argv) {
  Host *h;
  int exit_code = 0;
  static char logbuf[1 << 20];

  /* Hot verbose logging formats many small lines per render/update. Keep
   * stdout block-buffered in a large buffer and flush once per event-loop
   * iteration instead of flushing every log line. */
  setvbuf(stdout, logbuf, _IOFBF, sizeof(logbuf));
  signal(SIGPIPE, SIG_IGN);
  {
    struct sigaction sa;

    memset(&sa, 0, sizeof(sa));
    sa.sa_handler = host_signal_handler;
    sigemptyset(&sa.sa_mask);
    sigaction(SIGTERM, &sa, NULL);
    sigaction(SIGINT, &sa, NULL);
    sigaction(SIGHUP, &sa, NULL);
  }
  setlocale(LC_ALL, "");
  h = calloc(1, sizeof(*h));
  if (!h) {
    fprintf(stderr, "host: out of memory\n");
    return 2;
  }
  timings_init(&h->tm);
  h->ts.active_slot = -1;
  h->search.case_sensitive = 1;
  h->host_universal_arg = 1;
  h->search.recurse = 1;
  h->search.max_results = HOST_SEARCH_DEFAULT_LIMIT;
  h->search.timeout_ms = HOST_SEARCH_DEFAULT_TIMEOUT_MS;
  snprintf(h->search.path, sizeof(h->search.path), ".");
  h->man.timeout_ms = HOST_MAN_DEFAULT_TIMEOUT_MS;
  h->man.section_index = -1;
  h->man.link_index = -1;
  h->buflist.pseudo_hook = host_buffers_default_pseudo;
  if (parse_args(argc, argv, &h->opt) != 0) {
    free(h);
    return 2;
  }
  if (h->opt.work_dir == NULL || h->opt.work_dir[0] == '\0') {
    if (getcwd(h->launch_cwd, sizeof(h->launch_cwd)) != NULL)
      h->opt.work_dir = h->launch_cwd;
  }
  if (host_latency_init(h) != 0) {
    free(h);
    return 2;
  }
  h->running = 1;
  h->scale = 1;
  h->repeat_delay = 600;
  h->repeat_rate = 25;
  host_build_generation_init(h);
  if (h->opt.async_scroll) {
    h->scroll_async_mode = 1;
    printf("info host_scroll_async_mode mode=async source=flag\n");
    fflush(stdout);
  }
  (void)host_profile_config_load(h);
  host_prompt_history_load(h);
  host_code_history_load(h);
  host_profile_bridge_apply(h);
  host_assist_state_load(h);
  if (h->opt.theme) {
    (void)host_theme_apply(h, h->opt.theme, "flag");
  }
  else if (h->opt.profile_theme || h->opt.profile_palette_set) {
    const char *family = h->opt.profile_palette_set &&
                                 h->opt.profile_palette_name[0]
                             ? h->opt.profile_palette_name
                             : "solarized";
    const char *mode = h->opt.profile_theme_light ? "light" : "dark";
    (void)host_theme_apply_family_mode(h, family, mode, "profile");
  }
  else {
    printf("info host_theme theme=%s source=flag\n", host_theme_name(h));
  }
  host_options_sync_effective_values(h);
  fflush(stdout);

  mark(&h->tm, "libs_loaded");

  h->display = wl_display_connect(NULL);
  if (!h->display) {
    init_display(h); /* prints the failure reason */
    mark(&h->tm, "display_connect");
    free(h);
    return 2;
  }
  if (init_display(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  mark(&h->tm, "display_connect");
  if (h->opt.clipboard_text)
    host_clipboard_init_option(h);

  if (init_fontconfig(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  mark(&h->tm, "fontconfig");

  if (init_freetype(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  mark(&h->tm, "freetype");

  if (shape_text(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  printf("info text=\"%s\" size_px=%d scale=%d glyphs=%u advance_px=%.2f "
         "hb_scale=%d\n",
         h->opt.text, h->opt.size_px, h->scale, h->glyph_count, h->advance_px,
         h->hb_xscale);
  fflush(stdout);
  mark(&h->tm, "shape");

  if (init_core(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  mark(&h->tm, "core_ready");

  /* The window was created in init_display; configure likely arrived with the
   * second roundtrip, so this dispatch only drains it (and any keymap event
   * that came with it). */
  if (wait_configure(h) != 0) {
    if (host_stop_requested()) {
      printf("info host_exit reason=signal sig=%d\n", (int)g_host_stop_signal);
      fflush(stdout);
      cleanup(h);
      free(h);
      return 0;
    }
    cleanup(h);
    free(h);
    return 2;
  }
  /* A configure/scale event may have queued a resize before buffers exist. */
  h->pending_resize = 0;
  mark(&h->tm, "window_configure");

  if (buffer_alloc_all(h) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  mark(&h->tm, "buffer_surface");

  if (h->svc) {
    layout_sync(h);
    if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0) {
      cleanup(h);
      free(h);
      return 2;
    }
  }
  else if (h->opt.n_send_keys > 0) {
    int k;

    layout_sync(h);
    for (k = 0; k < h->opt.n_send_keys; k++)
      if (!host_apply_key_seq(h, h->opt.send_keys[k]))
        fprintf(stderr, "host: send-key failed\n");
  }

  if (present_frame(h, 1, h->opt.scenario_path == NULL) != 0) {
    cleanup(h);
    free(h);
    return 2;
  }
  host_apply_window_flags(h);
  host_spell_init();
  mark(&h->tm, "ready");

  if (h->opt.script_path) {
    if (run_host_script(h) != 0) {
      cleanup(h);
      free(h);
      return 2;
    }
  }
  if (h->opt.scenario_path) {
    SliceScenarioOptions so;
    int src;

    memset(&so, 0, sizeof(so));
    so.scenario_path = h->opt.scenario_path;
    so.work_arg = h->opt.work_dir;
    so.state_arg = h->opt.state_path;
    so.frame_arg = h->opt.frame_path;
    so.trace_arg = h->opt.trace_path;
    so.emit_defaults = 0;
    so.apply = handle_scenario_event;
    so.ctx = h;
    so.core = h->core;
    src = slice_scenario_run(&so);
    mark(&h->tm, "scenario");
    if (present_sync(h, 0, h->opt.ppm_path != NULL) != 0)
      exit_code = 2;
    if (src != 0 && exit_code == 0)
      exit_code = 1;
    printf("info scenario_done events=%d result=%s\n", h->scenario_events,
           src == 0 ? "PASS" : "FAIL");
    fflush(stdout);
  }
  else if (!h->opt.exit_after_ready) {
    if (h->svc && h->opt.exit_after_ms > 0)
      h->exit_deadline_ms = now_ms() + (double)h->opt.exit_after_ms;
    if (h->svc && !h->scroll_async_mode) {
      h->scroll_async_mode = 1;
      printf("info host_scroll_async_mode mode=async source=event_loop\n");
      fflush(stdout);
    }
    if (h->svc)
      (void)host_input_enable(h);
    bind_seat_inputs(h);
    if (wl_display_flush(h->display) < 0) {
      fprintf(stderr, "host: wl_display_flush failed after binding inputs: %s\n",
              strerror(errno));
      exit_code = 2;
    }
    else if (event_loop(h) != 0)
      exit_code = 2;
    mark(&h->tm, "event_loop");
  }

  if (h->restart_requested)
    exit_code = HOST_RESTART_EXIT_CODE;
  cleanup(h);
  mark(&h->tm, "exit");
  free(h);
  return exit_code;
}
