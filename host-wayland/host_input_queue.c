/* Ordered non-blocking host input pipeline (todo 012).
 *
 * Interactive key/text/point/Dir-move requests are queued in host order and
 * sent one at a time to the serialized context service, correlated by request
 * id. Wayland dispatch/frame presentation never blocks on an in-flight input
 * round trip. Control operations (save/quit/commands/prompts/resize/scroll
 * drain, mode/focus/navigation changes) call host_input_barrier() to apply all
 * earlier queued input first. Stale-base_seq conflicts are retried against the
 * fresh conflict view/seq with a bounded retry count, then a final
 * unconditional window-origin fallback so queued user input is never silently
 * dropped under sustained background seq churn. Script/send-key startup paths
 * keep the synchronous path (async mode is enabled only for the event loop).
 */
#include "host_internal.h"

#define HOST_INPUT_QUEUE_CAP 512
#define HOST_INPUT_CONFLICT_RETRIES 8
#define HOST_INPUT_BARRIER_GUARD 100000

typedef struct HostInputOp {
  int kind; /* 0 = apply event, 1 = window op */
  char *op;
  char *payload;
  int attempt;
  int fallback;
  int latency_handle;
  int id;
  char idstr[32];
  struct HostInputOp *next;
} HostInputOp;

struct HostInputQueue {
  HostInputOp *head;
  HostInputOp *tail;
  int count;
  int inflight;
  int requests;
  int completed;
  int retries;
  int conflicts;
  int fallbacks;
  int exhausted;
  int errors;
  int backpressure;
  int dropped;
  int queued_max;
  double inflight_start_ms;
  double wait_total_ms;
  double wait_max_ms;
};

/* Never echo pasted/yanked text payloads in host logs; keep only the
 * command name and a redacted marker (metadata/byte counts are logged by the
 * clipboard layer). */
static void host_input_event_log_text(char *out, size_t cap,
                                      const char *event_json) {
  const char *ev = event_json ? event_json : "";
  const char *cmd = NULL;

  if (strstr(ev, "\"yank-text\""))
    cmd = "yank-text";
  else if (strstr(ev, "\"paste-text\""))
    cmd = "paste-text";
  if (cmd) {
    snprintf(out, cap, "[\"command\",\"%s\",\"<redacted>\"]", cmd);
    return;
  }
  snprintf(out, cap, "%.*s", cap > 1 ? (int)cap - 1 : 0, ev);
}

static HostInputOp *host_input_op_new(int kind, const char *op,
                                      const char *payload) {
  HostInputOp *o = calloc(1, sizeof(*o));

  if (!o)
    return NULL;
  o->kind = kind;
  o->op = strdup(op ? op : (kind == 0 ? "apply" : ""));
  o->payload = strdup(payload ? payload : "");
  o->latency_handle = -1;
  if (!o->op || !o->payload) {
    free(o->op);
    free(o->payload);
    free(o);
    return NULL;
  }
  return o;
}

static void host_input_op_free(HostInputOp *o) {
  if (!o)
    return;
  free(o->op);
  free(o->payload);
  free(o);
}

static struct HostInputQueue *host_input_q_ensure(Host *h) {
  if (!h)
    return NULL;
  if (!h->input_q)
    h->input_q = calloc(1, sizeof(*h->input_q));
  return h->input_q;
}

static void host_input_drop_all(Host *h, const char *reason) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  int n;

  if (!q)
    return;
  n = q->count;
  if (n <= 0)
    return;
  if (q->head && q->head->idstr[0] && h->svc) {
    service_client_untrack_id(h->svc, q->head->idstr);
    host_latency_input_request_response(h, q->head->idstr, now_ms(),
                                        now_ms());
  }
  q->dropped += n;
  printf("info host_input_abort inflight=%d queued=%d reason=%s\n",
         q->inflight, n, reason ? reason : "abort");
  fflush(stdout);
  while (q->head) {
    HostInputOp *next = q->head->next;

    host_input_op_free(q->head);
    q->head = next;
  }
  q->tail = NULL;
  q->count = 0;
  q->inflight = 0;
  q->inflight_start_ms = 0.0;
}

static void host_input_pop_head(Host *h) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  HostInputOp *o;

  if (!q || !q->head)
    return;
  o = q->head;
  q->head = o->next;
  if (!q->head)
    q->tail = NULL;
  q->count--;
  if (q->inflight) {
    double wait_ms = now_ms() - q->inflight_start_ms;

    if (wait_ms < 0.0)
      wait_ms = 0.0;
    q->wait_total_ms += wait_ms;
    if (wait_ms > q->wait_max_ms)
      q->wait_max_ms = wait_ms;
  }
  q->inflight = 0;
  q->inflight_start_ms = 0.0;
  host_input_op_free(o);
}

static void host_input_log_retry(Host *h, HostInputOp *o, const char *kind,
                                 int new_seq, int unconditional) {
  char ev[120];

  ev[0] = '\0';
  if (o->kind == 0)
    host_input_event_log_text(ev, sizeof(ev),
                             o->payload ? o->payload : "");
  if (o->kind == 0) {
    printf("info host_input_retry kind=apply id=w%d attempt=%d new_seq=%d "
           "unconditional=%d event=%.80s\n",
           o->id, o->attempt, new_seq, unconditional, ev);
  }
  else {
    printf("info host_input_retry kind=window id=w%d op=%s attempt=%d "
           "new_seq=%d unconditional=%d fields=%.120s\n",
           o->id, o->op ? o->op : "", o->attempt, new_seq, unconditional,
           o->payload ? o->payload : "");
  }
  (void)kind;
  (void)h;
  fflush(stdout);
}

int host_input_enable(Host *h) {
  if (!h || !h->svc)
    return 0;
  if (h->input_async_mode)
    return 0;
  h->input_async_mode = 1;
  if (!host_input_q_ensure(h))
    return -1;
  printf("info host_input_mode mode=async source=event_loop\n");
  fflush(stdout);
  return 0;
}

int host_input_async_enabled(const Host *h) {
  return h && h->input_async_mode && h->svc;
}

int host_input_has_work(const Host *h) {
  return h && h->input_q && h->input_q->count > 0;
}

int host_input_inflight(const Host *h) {
  return h && h->input_q && h->input_q->inflight;
}

static int host_input_apply_eligible(const char *event_json) {
  if (!event_json)
    return 0;
  if (strncmp(event_json, "[\"key\"", 6) == 0)
    return 1;
  if (strncmp(event_json, "[\"type\"", 7) == 0)
    return 1;
  if (strncmp(event_json, "[\"command\",\"set-point\"", 22) == 0)
    return 1;
  if (strncmp(event_json, "[\"command\",\"set-selection\"", 26) == 0)
    return 1;
  return 0;
}

static int host_input_window_eligible(const char *op, const char *fields) {
  if (!op || !fields)
    return 0;
  if (strcmp(op, "dir") != 0)
    return 0;
  if (strstr(fields, "\"action\":\"move\"") != NULL)
    return 1;
  if (strstr(fields, "\"action\":\"select\"") != NULL)
    return 1;
  return 0;
}

int host_input_apply_async_eligible(Host *h, const char *event_json) {
  return host_input_async_enabled(h) && host_input_apply_eligible(event_json);
}

int host_input_window_async_eligible(Host *h, const char *op,
                                     const char *fields_json) {
  return host_input_async_enabled(h) &&
         host_input_window_eligible(op, fields_json);
}

static int host_input_format_apply(const ServiceView *v, int id,
                                   const char *event_json, int unconditional,
                                   char **line_out) {
  char *line;
  size_t cap = strlen(event_json ? event_json : "") + 512;
  int n;

  line = malloc(cap);
  if (!line)
    return -1;
  if (unconditional) {
    n = snprintf(line, cap,
                 "{\"v\":1,\"id\":\"w%d\",\"op\":\"apply\",\"event\":%s,"
                 "\"source\":\"window\",\"actor\":\"window\"}",
                 id, event_json);
  }
  else {
    n = snprintf(line, cap,
                 "{\"v\":1,\"id\":\"w%d\",\"op\":\"apply\",\"event\":%s,"
                 "\"base_seq\":%d,\"source\":\"window\",\"actor\":\"window\"}",
                 id, event_json, v ? v->seq : 0);
  }
  if (n < 0 || (size_t)n >= cap) {
    free(line);
    return -1;
  }
  *line_out = line;
  return 0;
}

static int host_input_format_window(const ServiceView *v, int id,
                                    const char *op, const char *fields_json,
                                    int unconditional, char *line,
                                    size_t cap) {
  char opesc[128];
  int n;

  if (json_escape_string(op, opesc, sizeof(opesc)) != 0)
    return -1;
  if (host_window_op_omit_base_seq(op))
    unconditional = 1;
  if (fields_json && fields_json[0] != '\0') {
    if (unconditional)
      n = snprintf(line, cap,
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",%s,"
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc, fields_json);
    else
      n = snprintf(line, cap,
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",%s,\"base_seq\":%d,"
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc, fields_json, v ? v->seq : 0);
  }
  else {
    if (unconditional)
      n = snprintf(line, cap,
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\","
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc);
    else
      n = snprintf(line, cap,
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",\"base_seq\":%d,"
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc, v ? v->seq : 0);
  }
  if (n < 0 || (size_t)n >= cap)
    return -1;
  return 0;
}

static int host_input_dispatch(Host *h) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  HostInputOp *o;
  const ServiceView *v;
  char linebuf[HOST_PROMPT_TEXT_CAP * 4];
  char *line_dyn = NULL;
  const char *line;
  int id;
  int seq;

  if (!q || q->inflight || !q->head)
    return 0;
  if (!h->svc || service_client_closed(h->svc)) {
    host_input_drop_all(h, "service_closed");
    return -1;
  }
  /* Preserve event order with the frame-paced scroll pipeline and any
   * outstanding non-input host request (for example a resize barrier). */
  if (host_scroll_async_active(h) &&
      (h->scroll_inflight || h->scroll_async_pending_dy != 0 ||
       h->scroll_async_pending_dx != 0))
    return 0;
  if (service_client_outstanding_sync(h->svc) > 0)
    return 0;
  o = q->head;
  v = service_client_view(h->svc);
  seq = v ? v->seq : 0;
  id = service_client_next_id(h->svc);
  snprintf(o->idstr, sizeof(o->idstr), "w%d", id);
  if (o->kind == 0) {
    if (host_input_format_apply(v, id, o->payload, o->fallback,
                                &line_dyn) != 0) {
      fprintf(stderr, "host: service event too large\n");
      q->errors++;
      host_input_pop_head(h);
      return 0;
    }
    line = line_dyn;
  }
  else {
    if (host_input_format_window(v, id, o->op, o->payload, o->fallback,
                                 linebuf, sizeof(linebuf)) != 0) {
      fprintf(stderr, "host: service request too large\n");
      q->errors++;
      host_input_pop_head(h);
      return 0;
    }
    line = linebuf;
  }
  if (service_client_track_id(h->svc, o->idstr) != 0) {
    free(line_dyn);
    q->errors++;
    host_input_pop_head(h);
    return 0;
  }
  if (service_client_send_request(h->svc, line) != 0) {
    service_client_untrack_id(h->svc, o->idstr);
    free(line_dyn);
    fprintf(stderr, "host: cannot send service request\n");
    q->errors++;
    host_input_drop_all(h, "send_failed");
    return -1;
  }
  o->id = id;
  if (o->latency_handle >= 0)
    host_latency_input_request_send(h, o->latency_handle, o->idstr);
  if (o->kind == 0) {
    char evev[160];

    host_input_event_log_text(evev, sizeof(evev),
                              o->payload ? o->payload : "");
    host_latency_service_send(h, "apply");
    if (o->payload && strncmp(o->payload, "[\"resize\",", 10) == 0) {
      int rcols = 0;
      int rrows = 0;

      if (sscanf(o->payload, "[\"resize\",%d,%d]", &rcols, &rrows) == 2)
        printf("info window_event type=resize cols=%d rows=%d seq=%d\n",
               rcols, rrows, o->fallback ? -1 : seq);
      else
        printf("info window_event type=apply id=w%d base_seq=%d event=%.140s\n",
               id, o->fallback ? -1 : seq, evev);
    }
    else
      printf("info window_event type=apply id=w%d base_seq=%d event=%.140s\n",
             id, o->fallback ? -1 : seq, evev);
    fflush(stdout);
  }
  else {
    int sent_base = o->fallback || host_window_op_omit_base_seq(o->op)
                        ? -1
                        : seq;

    if (strcmp(o->op, "shell-run") == 0 && o->payload &&
        strstr(o->payload, "git commit --allow-empty-message") != NULL)
      printf("info window_request id=w%d op=%s base_seq=%d fields=<redacted>\n",
             id, o->op, sent_base);
    else
      printf("info window_request id=w%d op=%s base_seq=%d fields=%.220s\n",
             id, o->op, sent_base, o->payload ? o->payload : "");
    fflush(stdout);
  }
  free(line_dyn);
  q->inflight = 1;
  q->inflight_start_ms = now_ms();
  q->requests++;
  return 1;
}

static void host_input_complete_success(Host *h, HostInputOp *o) {
  if (o->kind == 0) {
    if (o->payload && strncmp(o->payload, "[\"resize\",", 10) == 0) {
      /* Async resize response carries the reflowed service view; request a
       * redraw without forcing a synchronous barrier in layout_sync. */
      h->redraw_needed = 1;
    }
    h->input_reveal_cursor_pending = 1;
    if (h->opt.windowed_view && h->windowed_on)
      h->input_reveal_selection_pending = 1;
  }
  else {
    int preserve = 0;

    if (strcmp(o->op, "dir") == 0 || strcmp(o->op, "code-row") == 0) {
      h->input_reveal_cursor_pending = 1;
      if (h->opt.windowed_view && h->windowed_on)
        h->input_reveal_selection_pending = 1;
    }
    if (strcmp(o->op, "pane") == 0 || strcmp(o->op, "focus") == 0 ||
        strcmp(o->op, "view-scroll") == 0)
      preserve = 1;
    if (!preserve && host_special_suppress_close(h) == 0)
      host_special_dismiss_active(h, "service", "close");
  }
}

void host_input_post_pump(Host *h) {
  int cur;
  int sel;
  int center;

  if (!h || !h->svc || host_input_has_work(h))
    return;
  cur = h->input_reveal_cursor_pending;
  sel = h->input_reveal_selection_pending;
  center = h->goto_line_center_pending;
  h->input_reveal_cursor_pending = 0;
  h->input_reveal_selection_pending = 0;
  h->goto_line_center_pending = 0;
  if (center) {
    h->suppress_cursor_reveal = 0;
    if (cur)
      (void)host_recenter_action(h, "goto-line", "A-g l");
  }
  else if (cur)
    host_reveal_cursor(h);
  if (sel)
    host_reveal_selection(h);
}

void host_input_pump(Host *h, double t_poll, double t_view) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  HostInputOp *o;

  if (!q || !h->svc)
    return;
  if (q->count <= 0)
    return;
  if (service_client_closed(h->svc)) {
    host_input_drop_all(h, "service_closed");
    return;
  }
  if (q->inflight) {
    int ok = 0;
    int seq = 0;
    char code[80] = "";
    char err[256] = "";

    o = q->head;
    if (!o)
      return;
    if (!service_client_take_tracked(h->svc, o->idstr, &ok, &seq, code,
                                     sizeof(code), err, sizeof(err)))
      return;
    host_latency_input_request_response(h, o->idstr, t_poll, t_view);
    q->inflight = 0;
    if (ok) {
      q->completed++;
      host_input_complete_success(h, o);
      host_input_pop_head(h);
    }
    else if (strcmp(code, "conflict") == 0) {
      int new_seq = service_client_view(h->svc)->seq;

      q->conflicts++;
      if (o->attempt < HOST_INPUT_CONFLICT_RETRIES) {
        o->attempt++;
        q->retries++;
        host_input_log_retry(h, o, "window", new_seq, 0);
      }
      else if (!o->fallback) {
        o->fallback = 1;
        q->fallbacks++;
        printf("info host_input_conflict_fallback kind=%s id=w%d op=%s "
               "reason=retry_exhausted new_seq=%d\n",
               o->kind == 0 ? "apply" : "window", o->id,
               o->op ? o->op : "apply", new_seq);
        fflush(stdout);
      }
      else {
        q->exhausted++;
        printf("info host_input_conflict_exhausted kind=%s id=w%d op=%s "
               "new_seq=%d\n", o->kind == 0 ? "apply" : "window", o->id,
               o->op ? o->op : "apply", new_seq);
        fflush(stdout);
        q->errors++;
        host_input_pop_head(h);
      }
    }
    else {
      q->errors++;
      if (o->kind == 0) {
        if (strcmp(code, "conflict") != 0)
          host_yell_service_error(h, "service", "apply", code, err);
      }
      else if (strcmp(code, "file_changed_on_disk") != 0) {
        host_yell_service_error(h, "service", o->op, code, err);
      }
      host_input_pop_head(h);
    }
  }
  if (!q->inflight && q->head) {
    if (host_input_dispatch(h) < 0)
      host_input_drop_all(h, "send_failed");
  }
}

int host_input_barrier(Host *h) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  int guard = 0;

  if (!h || !h->svc || !q)
    return 0;
  while (q->count > 0 && guard++ < HOST_INPUT_BARRIER_GUARD) {
    int r;

    if (service_client_closed(h->svc)) {
      host_input_drop_all(h, "service_closed");
      return -1;
    }
    if (!q->inflight) {
      if (host_scroll_async_active(h) &&
          (h->scroll_inflight || h->scroll_async_pending_dy != 0 ||
           h->scroll_async_pending_dx != 0)) {
        r = host_scroll_async_drain(h);
        if (r != 0)
          return -1;
        continue;
      }
      r = host_input_dispatch(h);
      if (r < 0)
        return -1;
      if (r == 0) {
        if (service_client_outstanding_sync(h->svc) > 0) {
          r = service_client_wait_idle(h->svc, HOST_SERVICE_WAIT_MS);
          if (r < 0) {
            host_input_drop_all(h, "service_closed");
            return -1;
          }
          if (r == 1) {
            printf("info warning=service_wait_timeout timeout_ms=%d "
                   "outstanding=%d closed=%d\n", HOST_SERVICE_WAIT_MS,
                   service_client_outstanding(h->svc),
                   service_client_closed(h->svc));
            fflush(stdout);
            return -1;
          }
          if (host_pump_service(h, 0, 0) != 0)
            return -1;
        }
        continue;
      }
    }
    if (q->inflight) {
      r = service_client_wait_idle(h->svc, HOST_SERVICE_WAIT_MS);
      if (r < 0) {
        host_input_drop_all(h, "service_closed");
        return -1;
      }
      if (r == 1) {
        printf("info warning=service_wait_timeout timeout_ms=%d "
               "outstanding=%d closed=%d\n", HOST_SERVICE_WAIT_MS,
               service_client_outstanding(h->svc),
               service_client_closed(h->svc));
        fflush(stdout);
        return -1;
      }
      if (host_pump_service(h, 0, 0) != 0)
        return -1;
    }
  }
  if (q->count > 0) {
    printf("info warning=host_input_barrier_timeout queued=%d inflight=%d\n",
           q->count, q->inflight);
    fflush(stdout);
    return -1;
  }
  return 0;
}

static int host_input_enqueue(Host *h, int kind, const char *op,
                              const char *payload) {
  struct HostInputQueue *q = host_input_q_ensure(h);
  HostInputOp *o;
  int handle;

  if (!q || !h->svc)
    return 0;
  if (service_client_closed(h->svc)) {
    host_input_drop_all(h, "service_closed");
    return 0;
  }
  if (q->count >= HOST_INPUT_QUEUE_CAP) {
    q->backpressure++;
    printf("info host_input_backpressure queued=%d cap=%d\n", q->count,
           HOST_INPUT_QUEUE_CAP);
    fflush(stdout);
    if (host_input_barrier(h) != 0)
      return 0;
  }
  o = host_input_op_new(kind, op, payload);
  if (!o)
    return 0;
  handle = host_latency_input_handle(h);
  if (handle >= 0) {
    o->latency_handle = handle;
    host_latency_input_request_begin(h, handle,
                                     kind == 0 ? "apply"
                                               : (op ? op : "window"));
  }
  if (q->tail)
    q->tail->next = o;
  else
    q->head = o;
  q->tail = o;
  q->count++;
  if (q->count > q->queued_max)
    q->queued_max = q->count;
  if (host_input_dispatch(h) < 0)
    return 0;
  return 1;
}

int host_input_enqueue_apply(Host *h, const char *event_json) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  HostInputOp *found = NULL;
  HostInputOp *cur;

  if (q && event_json &&
      strncmp(event_json, "[\"resize\",", 10) == 0) {
    for (cur = q->head; cur; cur = cur->next) {
      if (cur->kind != 0 || !cur->payload ||
          strncmp(cur->payload, "[\"resize\",", 10) != 0)
        continue;
      if (q->inflight && cur == q->head)
        continue;
      found = cur;
    }
    if (found) {
      char *copy = strdup(event_json);

      if (!copy)
        return 0;
      free(found->payload);
      found->payload = copy;
      found->attempt = 0;
      found->fallback = 0;
      return 1;
    }
  }
  return host_input_enqueue(h, 0, "apply", event_json);
}

int host_input_enqueue_window(Host *h, const char *op,
                              const char *fields_json) {
  return host_input_enqueue(h, 1, op, fields_json ? fields_json : "");
}

/* Replace the newest queued (not yet sent) window op matching op/needle with
 * fields_json, coalescing rapid repeated toggles while the service is busy. */
int host_input_replace_window(Host *h, const char *op, const char *needle,
                              const char *fields_json) {
  struct HostInputQueue *q = h ? h->input_q : NULL;
  HostInputOp *found = NULL;
  HostInputOp *cur;

  if (!q || !op || !needle || !fields_json)
    return 0;
  for (cur = q->head; cur; cur = cur->next) {
    if (cur->kind != 1 || !cur->op || strcmp(cur->op, op) != 0 ||
        !cur->payload || !strstr(cur->payload, needle))
      continue;
    if (q->inflight && cur == q->head)
      continue;
    found = cur;
  }
  if (!found)
    return 0;
  {
    char *copy = strdup(fields_json);

    if (!copy)
      return 0;
    free(found->payload);
    found->payload = copy;
    found->attempt = 0;
    found->fallback = 0;
  }
  return 1;
}

int host_input_sync_apply(Host *h, const char *event_json) {
  struct HostInputQueue *q;
  int attempt = 0;
  int fallback = 0;

  if (!h || !h->svc || !event_json)
    return 0;
  q = host_input_q_ensure(h);
  for (;;) {
    const ServiceView *v = service_client_view(h->svc);
    char *line = NULL;
    int id;
    int ok = 0;
    int seq = 0;
    char code[80] = "";
    char err[256] = "";
    char idstr[32];
    int sent_base = v ? v->seq : 0;

    id = service_client_next_id(h->svc);
    snprintf(idstr, sizeof(idstr), "w%d", id);
    if (host_input_format_apply(v, id, event_json, fallback, &line) != 0) {
      fprintf(stderr, "host: service event too large\n");
      return 0;
    }
    if (service_client_track_id(h->svc, idstr) != 0) {
      free(line);
      return 0;
    }
    host_latency_service_send(h, "apply");
    if (service_client_send_request(h->svc, line) != 0) {
      service_client_untrack_id(h->svc, idstr);
      free(line);
      fprintf(stderr, "host: cannot send service event\n");
      return 0;
    }
    free(line);
    {
      char evev[160];

      host_input_event_log_text(evev, sizeof(evev), event_json);
      printf("info window_event type=apply id=w%d base_seq=%d event=%.140s\n",
             id, fallback ? -1 : sent_base, evev);
    }
    fflush(stdout);
    if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0) {
      service_client_untrack_id(h->svc, idstr);
      return 0;
    }
    if (!service_client_take_tracked(h->svc, idstr, &ok, &seq, code,
                                     sizeof(code), err, sizeof(err))) {
      service_client_untrack_id(h->svc, idstr);
      printf("info warning=service_wait_timeout timeout_ms=%d outstanding=%d "
             "closed=%d\n", HOST_SERVICE_WAIT_MS,
             service_client_outstanding(h->svc),
             service_client_closed(h->svc));
      fflush(stdout);
      return 0;
    }
    if (ok) {
      host_reveal_cursor(h);
      if (h->opt.windowed_view && h->windowed_on)
        host_reveal_selection(h);
      return 1;
    }
    if (strcmp(code, "conflict") == 0) {
      int new_seq = service_client_view(h->svc)->seq;

      if (q)
        q->conflicts++;
      if (attempt < HOST_INPUT_CONFLICT_RETRIES) {
        char evev[160];

        attempt++;
        if (q)
          q->retries++;
        host_input_event_log_text(evev, sizeof(evev), event_json);
        printf("info host_input_retry kind=apply id=w%d attempt=%d "
               "new_seq=%d unconditional=0 event=%.80s\n",
               id, attempt, new_seq, evev);
        fflush(stdout);
        continue;
      }
      if (!fallback) {
        fallback = 1;
        if (q)
          q->fallbacks++;
        printf("info host_input_conflict_fallback kind=apply id=w%d "
               "op=apply reason=retry_exhausted new_seq=%d\n", id, new_seq);
        fflush(stdout);
        continue;
      }
      if (q)
        q->exhausted++;
      printf("info host_input_conflict_exhausted kind=apply id=w%d op=apply "
             "new_seq=%d\n", id, new_seq);
      fflush(stdout);
      return 1;
    }
    host_yell_service_error(h, "service", "apply", code, err);
    return 1;
  }
}

void host_input_abort(Host *h, const char *reason) {
  if (!h)
    return;
  host_input_drop_all(h, reason);
}

void host_input_shutdown(Host *h) {
  struct HostInputQueue *q;

  if (!h)
    return;
  q = h->input_q;
  if (!q)
    return;
  if (q->count > 0)
    host_input_drop_all(h, "host_exit");
  if (q->requests > 0 || q->retries > 0 || q->conflicts > 0 ||
      q->dropped > 0 || q->backpressure > 0) {
    printf("info host_input_summary mode=%s queued_max=%d requests=%d "
           "completed=%d retries=%d conflicts=%d fallbacks=%d exhausted=%d "
           "errors=%d backpressure=%d dropped=%d wait_ms=%.3f "
           "max_wait_ms=%.3f\n",
           h->input_async_mode ? "async" : "sync", q->queued_max,
           q->requests, q->completed, q->retries, q->conflicts,
           q->fallbacks, q->exhausted, q->errors, q->backpressure,
           q->dropped, q->wait_total_ms, q->wait_max_ms);
    fflush(stdout);
  }
  free(q);
  h->input_q = NULL;
  h->input_async_mode = 0;
}
