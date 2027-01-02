/* Host messages/status, session/attention overlays, transient prompts, completion and y/n prompt.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* todo 066 goto-definition candidate picker hooks (host_commands.c). */
int host_goto_picker_count(const Host *h);
int host_goto_picker_selected(const Host *h);
int host_goto_picker_move(Host *h, int delta, int page, const char *source);
int host_goto_picker_select(Host *h, int one_based_index,
                            const char *candidate_id, const char *source);
int host_goto_picker_cancel(Host *h, const char *source);
int host_goto_picker_activate(Host *h, const char *source);

/* File-local forward declarations. */
static void host_file_prompt_refresh(Host *h, const char *event);
static void host_file_prompt_tab(Host *h);
static int host_file_prompt_cycle(Host *h, int delta, const char *event);
static int host_file_prompt_recent(Host *h, int delta, const char *event);
static void host_file_prompt_select_recent(Host *h, int index,
                                           const char *event);
static void host_file_prompt_leave_recent(Host *h, const char *event);
static void host_file_prompt_reset(Host *h);
static int host_file_path_normalize(const char *text, char *out, size_t cap);
static void host_file_prompt_log_suggest(Host *h, const char *event,
                                         const char *dir, const char *partial,
                                         int status);
static int host_prompt_is_confirm(const char *kind);
int host_quit_kind(const char *kind);
static void host_quit_log_event(Host *h, const char *action,
                                const char *choice, const char *state,
                                const char *source);
static void host_quit_complete_no_prompt(Host *h, int restart, const char *source,
                                         const char *keyseq);
static void host_quit_after_dirty_yes(Host *h);
static void host_code_new_push_state(Host *h, const char *action);
static void host_code_new_load_view(Host *h, const ServiceViewEntry *e,
                                    int fetch_mounts);
static int host_code_new_do_submit(Host *h);
static void host_code_new_close_after_submit(Host *h, const char *old_view);
static int host_code_new_open_buffer(Host *h, const char *source,
                                     const char *initial_title,
                                     const char *work_dir);



/* ---------- host message system (say/yell echo + bounded log) ---------- */

int host_messages_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_MESSAGES;
}


static void host_message_source_sanitize(const char *in, char *out,
                                         size_t cap) {
  size_t n = 0;
  const unsigned char *p = (const unsigned char *)(in ? in : "");

  if (!out || cap == 0)
    return;
  while (*p && n + 1 < cap) {
    unsigned char c = *p++;

    if (c >= 0x20 && c != 0x7f && c != ' ' && c != '"' && c != '\\')
      out[n++] = (char)c;
  }
  out[n] = '\0';
}


static int host_message_ci_prefix(const char *s, const char *lit) {
  while (*lit) {
    if (!*s)
      return 0;
    if (tolower((unsigned char)*s) != tolower((unsigned char)*lit))
      return 0;
    s++;
    lit++;
  }
  return 1;
}


static size_t host_message_secret_marker_len(const char *s) {
  static const char *markers[] = {
    "token=", "token:", "password=", "password:", "secret=", "secret:",
    "authorization:", "bearer "
  };
  size_t i;

  if (!s || !s[0])
    return 0;
  for (i = 0; i < sizeof(markers) / sizeof(markers[0]); i++) {
    if (host_message_ci_prefix(s, markers[i]))
      return strlen(markers[i]);
  }
  return 0;
}


/* Strip control characters, collapse whitespace, bound, and redact common
 * credential/token markers before a message enters the host log or status
 * line. Service error strings are already contract-bounded; this is defense
 * in depth so no token/secret is ever displayed/logged by the host. */
static void host_message_clean_ex(const char *raw, char *out, size_t cap,
                                  int preserve_spaces) {
  char tmp[HOST_MESSAGE_TEXT_CAP];
  size_t start;
  size_t end;
  size_t n = 0;
  size_t i = 0;
  size_t t = 0;
  int last_space = 0;
  const unsigned char *p = (const unsigned char *)(raw ? raw : "");

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  while (*p && t + 1 < sizeof(tmp)) {
    unsigned char c = *p++;

    if (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' ||
        c == '\v') {
      if (preserve_spaces && c == ' ') {
        /* Todo 151: Bred spell suggestions keep their exact "(OR  word ...)"
         * spacing; other host messages keep the historical collapse. */
        if (t > 0)
          tmp[t++] = ' ';
        last_space = 1;
        continue;
      }
      if (!last_space && t > 0)
        tmp[t++] = ' ';
      last_space = 1;
      continue;
    }
    if (c < 0x20 || c == 0x7f)
      continue;
    tmp[t++] = (char)c;
    last_space = 0;
  }
  tmp[t] = '\0';
  start = 0;
  while (tmp[start] == ' ')
    start++;
  end = t;
  while (end > start && tmp[end - 1] == ' ')
    end--;
  tmp[end] = '\0';
  i = start;
  while (tmp[i] && n + 1 < cap) {
    size_t mlen = host_message_secret_marker_len(tmp + i);

    if (mlen > 0) {
      if (n + mlen < cap) {
        memcpy(out + n, tmp + i, mlen);
        n += mlen;
      }
      if (n + 12 < cap) {
        memcpy(out + n, "<redacted>", 10);
        n += 10;
      }
      i += mlen;
      while (tmp[i] && tmp[i] != ' ' && tmp[i] != ',' && tmp[i] != ';' &&
             tmp[i] != ')' && tmp[i] != ']')
        i++;
      continue;
    }
    out[n++] = tmp[i++];
  }
  out[n] = '\0';
}


static void host_message_clean(const char *raw, char *out, size_t cap) {
  host_message_clean_ex(raw, out, cap, 0);
}


void host_message_echo_clear(Host *h) {
  if (!h)
    return;
  if (h->host_echo_kind != HOST_ECHO_NONE || h->host_echo_text[0] ||
      h->host_echo_hot_until_ms > 0.0) {
    h->host_echo_kind = HOST_ECHO_NONE;
    h->host_echo_text[0] = '\0';
    h->host_echo_hot_until_ms = 0.0;
    h->redraw_needed = 1;
  }
}


static void host_msglog_append(Host *h, int kind, const char *source,
                               const char *op, const char *text) {
  HostMessageEntry *e;
  char base[HOST_MESSAGE_SOURCE_CAP];
  char tag[HOST_MESSAGE_SOURCE_CAP];
  char opbuf[40];

  if (!h)
    return;
  host_message_source_sanitize(source ? source : "host", base, sizeof(base));
  if (!base[0])
    snprintf(base, sizeof(base), "%s", "host");
  if (op && op[0]) {
    host_message_source_sanitize(op, opbuf, sizeof(opbuf));
    if (opbuf[0])
      snprintf(tag, sizeof(tag), "%.31s:%.31s", base, opbuf);
    else
      snprintf(tag, sizeof(tag), "%s", base);
  }
  else
    snprintf(tag, sizeof(tag), "%s", base);
  if (h->msglog.count >= HOST_MESSAGES_MAX) {
    memmove(&h->msglog.items[0], &h->msglog.items[1],
            (size_t)(HOST_MESSAGES_MAX - 1) * sizeof(h->msglog.items[0]));
    h->msglog.count = HOST_MESSAGES_MAX - 1;
    if (h->messages.scroll > 0)
      h->messages.scroll--;
  }
  e = &h->msglog.items[h->msglog.count++];
  memset(e, 0, sizeof(*e));
  e->type = kind;
  snprintf(e->text, sizeof(e->text), "%s", text ? text : "");
  snprintf(e->source, sizeof(e->source), "%s", tag);
  e->time_sec = (long long)time(NULL);
  e->seq = ++h->msglog.next_seq;
  if (host_messages_active(h)) {
    h->messages.scroll = 0x7fffffff;
    h->redraw_needed = 1;
  }
}


static void host_message_show(Host *h, int kind, const char *source,
                              const char *op, const char *code,
                              const char *text) {
  char clean[HOST_MESSAGE_TEXT_CAP];
  char src[HOST_MESSAGE_SOURCE_CAP];
  char opbuf[40];
  char codebuf[64];
  char esc[HOST_MESSAGE_TEXT_CAP * 2];
  const char *ctx;
  const char *surface;
  const char *mode;

  if (!h)
    return;
  if (!text || !text[0]) {
    int was = h->host_echo_kind;

    host_message_echo_clear(h);
    if (was) {
      host_message_source_sanitize(source ? source : "host", src,
                                   sizeof(src));
      printf("info host_say source=%s context=%s surface=%s mode=%s "
             "cleared=1 entries=%d text=\"\"\n",
             src[0] ? src : "host", h->svc ? "service" : "core",
             host_command_surface_name(h), host_command_mode_name(h),
             h->msglog.count);
      fflush(stdout);
    }
    return;
  }
  host_message_clean_ex(text, clean, sizeof(clean),
                        source && strcmp(source, "spell") == 0);
  if (!clean[0])
    return;
  host_message_source_sanitize(source ? source : "host", src, sizeof(src));
  if (!src[0])
    snprintf(src, sizeof(src), "%s", "host");
  opbuf[0] = '\0';
  codebuf[0] = '\0';
  if (op && op[0])
    host_message_source_sanitize(op, opbuf, sizeof(opbuf));
  if (code && code[0])
    host_message_source_sanitize(code, codebuf, sizeof(codebuf));
  host_shrug_clear(h);
  h->host_echo_kind = kind;
  snprintf(h->host_echo_text, sizeof(h->host_echo_text), "%s", clean);
  if (kind == HOST_ECHO_YELL)
    h->host_echo_hot_until_ms = now_ms() + HOST_MESSAGE_YELL_HOT_MS;
  else
    h->host_echo_hot_until_ms = 0.0;
  host_msglog_append(h, kind, src, op, clean);
  ctx = h->svc ? "service" : "core";
  surface = host_command_surface_name(h);
  mode = host_command_mode_name(h);
  log_escape_text_limit(clean, esc, sizeof(esc), 300);
  if (kind == HOST_ECHO_YELL)
    printf("info host_yell source=%s op=%s code=%s context=%s surface=%s "
           "mode=%s hot_ms=%d entries=%d text=\"%s\"\n",
           src, opbuf, codebuf, ctx, surface, mode,
           (int)HOST_MESSAGE_YELL_HOT_MS, h->msglog.count, esc);
  else
    printf("info host_say source=%s context=%s surface=%s mode=%s "
           "entries=%d text=\"%s\"\n",
           src, ctx, surface, mode, h->msglog.count, esc);
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_say(Host *h, const char *source, const char *text) {
  host_message_show(h, HOST_ECHO_SAY, source, NULL, NULL, text);
}


void host_yell(Host *h, const char *source, const char *text) {
  if (!text || !text[0]) {
    host_say(h, source, "");
    return;
  }
  host_message_show(h, HOST_ECHO_YELL, source, NULL, NULL, text);
}


void host_yell_service_error(Host *h, const char *source,
                                    const char *op, const char *code,
                                    const char *err) {
  char msg[HOST_MESSAGE_TEXT_CAP];
  const char *c = code && code[0] ? code : "service_error";

  if (err && err[0])
    snprintf(msg, sizeof(msg), "%s: %s", c, err);
  else
    snprintf(msg, sizeof(msg), "%s", c);
  host_message_show(h, HOST_ECHO_YELL, source ? source : "service", op,
                    c, msg);
}


void host_key_empty(Host *h, const char *seq, const char *source) {
  char seqbuf[192];
  const char *mode;
  const char *ctx;

  if (!h)
    return;
  host_universal_reset(h);
  mode = host_command_mode_name(h);
  ctx = h->svc ? "service" : "core";
  log_escape_text_limit(seq ? seq : "", seqbuf, sizeof(seqbuf), 120);
  if (h->view_search_exit_noshrug) {
    /* A non-search key exits view search keeping the match; if that key is
     * unbound in the underlying view (e.g. C-f in a read-only list/Code
     * buffer), treat it as a quiet low-risk search exit rather than a shrug. */
    h->view_search_exit_noshrug = 0;
    printf("info host_key_empty seq=\"%s\" source=%s context=%s surface=%s "
           "mode=%s reason=search_exit_noop\n",
           seqbuf, source ? source : "key", ctx, mode, mode);
    fflush(stdout);
    h->redraw_needed = 1;
    return;
  }
  printf("info host_key_empty seq=\"%s\" source=%s context=%s surface=%s "
         "mode=%s reason=no_command\n",
         seqbuf, source ? source : "key", ctx, mode, mode);
  fflush(stdout);
  host_shrug_show(h, source, seq);
}


const ServiceViewEntry *service_active_entry(const ServiceView *v) {
  const ServicePane *p;
  int i;

  if (!v)
    return NULL;
  if (v->focus && v->focus[0])
    return service_view_find_entry(v, v->focus);
  for (i = 0; i < v->n_panes; i++) {
    p = &v->panes[i];
    if (v->active_pane && p->id && strcmp(p->id, v->active_pane) == 0 &&
        p->view)
      return service_view_find_entry(v, p->view);
  }
  return NULL;
}


const ServicePane *service_active_pane(const ServiceView *v) {
  int i;

  if (!v)
    return NULL;
  for (i = 0; i < v->n_panes; i++) {
    if (v->active_pane && v->panes[i].id &&
        strcmp(v->panes[i].id, v->active_pane) == 0)
      return &v->panes[i];
  }
  return v->n_panes > 0 ? &v->panes[0] : NULL;
}


/* ---------- M6-T20 session switcher helpers ---------- */

static int host_session_index_by_id(const ServiceView *v, const char *id) {
  int i;

  if (!v || !id || !id[0])
    return -1;
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, id) == 0)
      return i;
  }
  return -1;
}


int host_active_session_index(const ServiceView *v) {
  const ServiceViewEntry *ae = service_active_entry(v);
  int i;

  if (!v || v->n_sessions <= 0)
    return -1;
  if (ae && ae->session_id && ae->session_id[0]) {
    i = host_session_index_by_id(v, ae->session_id);
    if (i >= 0)
      return i;
  }
  if (v->focus && v->focus[0]) {
    for (i = 0; i < v->n_sessions; i++) {
      if (v->sessions[i].view &&
          strcmp(v->sessions[i].view, v->focus) == 0)
        return i;
    }
  }
  if (ae && ae->id) {
    for (i = 0; i < v->n_sessions; i++) {
      if (v->sessions[i].view &&
          strcmp(v->sessions[i].view, ae->id) == 0)
        return i;
    }
  }
  return -1;
}


/* Resolve a picker/script session target: 1-based numeric index, exact id,
 * exact title, then case-insensitive id/title fallback (deterministic order). */
static int host_session_index_by_target(const ServiceView *v,
                                        const char *target) {
  char buf[2048];
  char *s;
  char *end;
  size_t n;
  int i;
  int all_digits = 1;

  if (!v || !target || v->n_sessions <= 0)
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

    if (idx >= 1 && idx <= v->n_sessions)
      return (int)(idx - 1);
    return -1;
  }
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, s) == 0)
      return i;
  }
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].title && strcmp(v->sessions[i].title, s) == 0)
      return i;
  }
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcasecmp(v->sessions[i].id, s) == 0)
      return i;
  }
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].title && strcasecmp(v->sessions[i].title, s) == 0)
      return i;
  }
  return -1;
}


int host_session_picker_selection(Host *h) {
  const ServiceView *v;

  if (!h || !h->svc)
    return -1;
  v = service_client_view(h->svc);
  if (v->n_sessions <= 0)
    return -1;
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "session-picker") == 0 &&
      h->host_prompt_text[0]) {
    int idx = host_session_index_by_target(v, h->host_prompt_text);

    if (idx >= 0)
      return idx;
  }
  {
    int active = host_active_session_index(v);

    if (active >= 0)
      return active;
  }
  return 0;
}


int host_code_row_count(const ServiceViewEntry *e) {
  int n;

  if (!e)
    return 0;
  if (e->has_window) {
    n = e->window_line_count > 0 ? e->window_line_count : e->line_count;
    if (n <= 0)
      n = e->n_rows;
    return n;
  }
  n = e->line_count > 0 ? e->line_count : e->n_rows;
  return n;
}


/* Return the global row index for a row id found in the local (windowed or
 * full) row subset; -1 if that id is not in the current window. */
static int host_code_row_index_for_id(const ServiceViewEntry *e,
                                      const char *row_id) {
  const ServiceRow *r;

  if (!e || !row_id || !row_id[0])
    return -1;
  r = service_entry_row_by_id(e, row_id);
  return r ? r->row : -1;
}


static int host_code_row_clamp(const ServiceViewEntry *e, int idx) {
  int n = host_code_row_count(e);

  if (n <= 0)
    return -1;
  if (idx < 0)
    idx = 0;
  if (idx >= n)
    idx = n - 1;
  return idx;
}


int host_code_row_selected_index(const ServiceViewEntry *e) {
  int idx;

  if (!e || host_code_row_count(e) <= 0)
    return -1;
  if (e->selection_kind && strcmp(e->selection_kind, "row") == 0) {
    idx = host_code_row_index_for_id(e, e->selection_row_id);
    if (idx >= 0)
      return host_code_row_clamp(e, idx);
    return host_code_row_clamp(e, e->selection_row);
  }
  if (e->row_cursor_kind && strcmp(e->row_cursor_kind, "row") == 0) {
    idx = host_code_row_index_for_id(e, e->row_cursor_row_id);
    if (idx >= 0)
      return host_code_row_clamp(e, idx);
    return host_code_row_clamp(e, e->row_cursor_row);
  }
  return -1;
}


const char *host_code_selected_row_id(const ServiceViewEntry *e) {
  if (!e)
    return NULL;
  if (e->selection_kind && strcmp(e->selection_kind, "row") == 0 &&
      e->selection_row_id && e->selection_row_id[0])
    return e->selection_row_id;
  if (e->row_cursor_kind && strcmp(e->row_cursor_kind, "row") == 0 &&
      e->row_cursor_row_id && e->row_cursor_row_id[0])
    return e->row_cursor_row_id;
  return NULL;
}


const ServiceRow *host_code_selected_row(const ServiceViewEntry *e) {
  int idx = host_code_row_selected_index(e);

  if (idx < 0 || !e)
    return NULL;
  return service_entry_row_at(e, idx);
}


const char *host_code_line_kind(const ServiceViewEntry *e, int line) {
  const ServiceRow *r;

  if (!e || line < 0)
    return NULL;
  r = service_entry_row_at(e, line);
  return r ? r->kind : NULL;
}


/* Deterministic inline action chip text used by both rendering and pointer
 * hit-testing. Selected-row chips are bracketed labels; missing labels fall
 * back to the action op so stable hit regions still exist. */
void host_code_action_chip_text(const ServiceRow *r, int index, char *out,
                                       size_t cap) {
  const ServiceRowAction *a;
  const char *label;
  const unsigned char *p;
  size_t n = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!r || !r->actions || index < 0 || index >= r->n_actions)
    return;
  a = &r->actions[index];
  if (a->op && strcmp(a->op, "code-permission") == 0 &&
      a->decision && a->decision[0] &&
      (strcmp(a->decision, "once") == 0 ||
       strcmp(a->decision, "always") == 0)) {
    if (cap < 3)
      return;
    /* Bred-style compact key chip for the bound y/a decisions; reject has no
     * single-key binding after N became new code session, so it falls through
     * to the generic [Reject] label chip. */
    snprintf(out, cap, "%s",
             strcmp(a->decision, "once") == 0 ? "[y]es" : "[a]lways");
    return;
  }
  if (a->label && a->label[0])
    label = a->label;
  else if (a->op && a->op[0])
    label = a->op;
  else
    label = "action";
  if (cap < 3)
    return;
  out[n++] = '[';
  p = (const unsigned char *)label;
  while (*p && n + 2 < cap) {
    unsigned char c = *p++;

    if (c < 0x20 || c == 0x7f)
      c = ' ';
    out[n++] = (char)c;
  }
  out[n++] = ']';
  out[n] = '\0';
}


/* Return the action index whose inline chip covers logical column `col` on a
 * row of `line_width` display cells, or -1 when outside all chips. */
int host_code_action_chip_at(const ServiceRow *r, int line_width, int col) {
  int pos;
  int i;

  if (!r || !r->actions || r->n_actions <= 0 || col < 0)
    return -1;
  pos = line_width + HOST_CODE_ACTION_GAP;
  for (i = 0; i < r->n_actions; i++) {
    char chip[160];
    int w;

    host_code_action_chip_text(r, i, chip, sizeof(chip));
    w = display_width_segment(chip, strlen(chip), NULL);
    if (col >= pos && col < pos + w)
      return i;
    pos += w + 1;
  }
  return -1;
}


int service_attention_count(const ServiceView *v, const char *kind) {
  int i;
  int n = 0;

  if (!v)
    return 0;
  for (i = 0; i < v->n_attention; i++) {
    const ServiceAttention *a = &v->attention[i];

    if (a->kind && strcmp(a->kind, kind) == 0)
      n++;
  }
  return n;
}


const ServicePane *host_confirm_pane(const Host *h) {
  const ServiceView *v;

  if (!h || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return NULL;
  return service_active_pane(v);
}


static int host_confirm_has_list_kind(const char *kind) {
  return host_quit_kind(kind) ||
         (kind && strcmp(kind, "vc-commit-add-confirm") == 0);
}


int host_confirm_shift_rows(const Host *h, const ServicePane *p) {
  int avail;
  int rows;

  if (p)
    avail = host_pane_content_rows(h, p);
  else
    avail = h ? host_local_content_rows(h) : 1;
  rows = HOST_CONFIRM_INLINE_ROWS;
  if (h && h->host_prompt_active &&
      host_confirm_has_list_kind(h->host_prompt_kind) &&
      h->host_quit_list_count > 0)
    rows = 6 + h->host_quit_list_count;
  if (avail <= rows)
    rows = avail > 1 ? avail - 1 : 1;
  if (rows < 1)
    rows = 1;
  return rows;
}


static void host_confirm_display_target(const Host *h, char *out,
                                        size_t cap) {
  const char *t = h->host_prompt_target[0]
                      ? h->host_prompt_target
                      : (h->host_prompt_text[0] ? h->host_prompt_text : "");
  size_t j = 0;
  size_t i;

  for (i = 0; t[i] && j + 1 < cap; i++) {
    unsigned char c = (unsigned char)t[i];

    if (c < 0x20 || c == 0x7f)
      c = ' ';
    out[j++] = (char)c;
  }
  out[j] = '\0';
}


static void host_confirm_dialog_message(const Host *h, char *out, size_t cap) {
  char target[400];

  host_confirm_display_target(h, target, sizeof(target));
  if (host_quit_kind(h->host_prompt_kind))
    snprintf(out, cap, "%s", h->host_quit_message);
  else if (strcmp(h->host_prompt_kind, "dir-delete-confirm") == 0)
    snprintf(out, cap, "Delete \"%s\"?", target);
  else if (strcmp(h->host_prompt_kind, "code-sessions-delete") == 0)
    snprintf(out, cap, "Delete Code session \"%s\"?", target);
  else if (strcmp(h->host_prompt_kind, "code-remove-confirm") == 0)
    snprintf(out, cap,
             "Remove this prompt and everything after it? File changes are kept.");
  else if (strcmp(h->host_prompt_kind, "code-overview-close-confirm") == 0)
    snprintf(out, cap, "Close buffer?");
  else if (strcmp(h->host_prompt_kind, "save-as-overwrite") == 0)
    snprintf(out, cap, "Overwrite \"%s\"?", target);
  else if (strcmp(h->host_prompt_kind, "save-overwrite") == 0)
    snprintf(out, cap, "File has changed on disk. Overwrite?");
  else if (strcmp(h->host_prompt_kind, "revert-buffer") == 0)
    snprintf(out, cap, "Discard unsaved changes in \"%s\"?", target);
  else if (strcmp(h->host_prompt_kind, "close-buffer") == 0)
    snprintf(out, cap, "Save buffer before closing?");
  else if (strcmp(h->host_prompt_kind, "process-focus-session") == 0)
    snprintf(out, cap, "Focus Code session for %s?", target);
  else if (strcmp(h->host_prompt_kind, "process-open-log") == 0)
    snprintf(out, cap, "Open instance logs for %s?", target);
  else if (host_docker_confirm_kind(h->host_prompt_kind))
    snprintf(out, cap, "Stop %s?", target);
  else if (strcmp(h->host_prompt_kind, "vc-apply-reverse") == 0)
    snprintf(out, cap, "Looks like hunk is already applied. Reverse it?");
  else if (strcmp(h->host_prompt_kind, "vc-commit-add-confirm") == 0) {
    int n = h->host_vc_commit_pending_files;

    if (n < 1)
      n = h->host_quit_list_total;
    snprintf(out, cap, "Add %d untracked file%s and commit?", n,
             n == 1 ? "" : "s");
  }
  else if (strcmp(h->host_prompt_kind, "vc-reset-confirm") == 0)
    snprintf(out, cap, "Reset Git dir?");
  else if (strcmp(h->host_prompt_kind, "vc-hub-done-confirm") == 0)
    snprintf(out, cap, "You sure? Done and read look the same in the API");
  else
    snprintf(out, cap, "Confirm \"%s\"?", target);
}


static size_t host_confirm_trim_cols(const char *line, size_t len,
                                     int keep_cols) {
  size_t p = 0;
  size_t last = 0;
  int col = 0;

  if (keep_cols < 0)
    keep_cols = 0;
  while (p < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(line, len, p, &cp, &valid);
    int w;

    if (step < 1)
      step = 1;
    w = host_cp_display_width(cp, valid);
    if (w <= 0)
      w = 0;
    if (col + w > keep_cols)
      break;
    col += w;
    p += step;
    last = p;
  }
  return last;
}


static void host_confirm_wrap_text(const Host *h, const char *msg,
                                   int max_cols, int max_lines,
                                   HostConfirmText *out) {
  char all[32][256];
  int n = 0;
  size_t len = strlen(msg);
  size_t pos = 0;
  int i;

  (void)h;
  memset(out, 0, sizeof(*out));
  if (!msg)
    msg = "";
  len = strlen(msg);
  if (max_cols < 1)
    max_cols = 1;
  if (max_lines < 1)
    max_lines = 1;
  if (max_lines > HOST_CONFIRM_MAX_LINES)
    max_lines = HOST_CONFIRM_MAX_LINES;
  while (pos < len && n < 32) {
    size_t start = pos;
    size_t p = pos;
    size_t last_break = 0;
    int col = 0;
    size_t clen;

    while (p < len) {
      uint32_t cp = 0;
      int valid = 0;
      size_t step;
      int w;

      if (msg[p] == '\t') {
        cp = ' ';
        step = 1;
      }
      else {
        step = host_utf8_decode(msg, len, p, &cp, &valid);
      }
      if (step < 1)
        step = 1;
      w = host_cp_display_width(cp, valid);
      if (w < 0)
        w = 0;
      if (msg[p] == '\t')
        w = 1;
      if (col + (w > 0 ? w : 1) > max_cols && p > start)
        break;
      if (cp == ' ' && p > start)
        last_break = p;
      col += w > 0 ? w : 1;
      p += step;
    }
    if (p < len && last_break > start)
      p = last_break;
    if (p == start) {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(msg, len, p, &cp, &valid);

      if (step < 1)
        step = 1;
      p = start + step;
    }
    clen = p - start;
    while (clen > 0 && msg[start + clen - 1] == ' ')
      clen--;
    if (clen > 255)
      clen = 255;
    memcpy(all[n], msg + start, clen);
    all[n][clen] = '\0';
    n++;
    pos = p;
    while (pos < len && msg[pos] == ' ')
      pos++;
  }
  if (n == 0) {
    all[0][0] = '\0';
    n = 1;
  }
  out->truncated = n > max_lines ? 1 : 0;
  out->n_lines = n > max_lines ? max_lines : n;
  for (i = 0; i < out->n_lines; i++)
    snprintf(out->lines[i], sizeof(out->lines[i]), "%.255s", all[i]);
  if (out->truncated) {
    char *last = out->lines[out->n_lines - 1];
    size_t llen = strlen(last);
    int suffix_cols = max_cols >= 3 ? 3 : max_cols;
    const char *suffix = suffix_cols == 3 ? "..."
                         : (suffix_cols == 2 ? ".." : ".");
    size_t keep_len = host_confirm_trim_cols(last, llen,
                                             max_cols - suffix_cols);

    last[keep_len] = '\0';
    if (strlen(last) + (size_t)suffix_cols < sizeof(out->lines[0]))
      strcat(last, suffix);
  }
}


int host_confirm_dialog_geom(const Host *h, int W, int H,
                                    HostConfirmDialogGeom *g) {
  const ServicePane *p;
  int s;
  int margin;
  int line_h;
  int px0, py0, px1, py1;
  int shift_rows, band_h;
  int pad_x, pad_y;
  int btn_gap, msg_gap, btn_h;
  int yes_w, no_w, cancel_w;
  int scaled_btn_cell;
  int inner_x0, inner_x1, inner_w;
  int msg_avail_w;
  int max_cols;
  int border;
  char msg[1024];

  if (!h || !g || W <= 0 || H <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  margin = h->margin_px > 0 ? h->margin_px : 8 * s;
  line_h = h->line_h > 0 ? h->line_h : 16 * s;
  p = host_confirm_pane(h);
  if (p) {
    int x0 = margin + (int)llround((double)p->x * h->cell_w);
    int x1 = margin +
             (int)llround((double)(p->x + p->cols) * h->cell_w);
    int y0 = h->content_top + p->y * h->line_h;
    int y1 = h->content_top + (p->y + p->rows) * h->line_h;
    int has_tabs = 0;

    if (x0 < 0)
      x0 = 0;
    if (x1 > W)
      x1 = W;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    if (has_tabs)
      y0 += h->line_h;
    y0 += host_pane_modeline_rows(h, p) * h->line_h;
    if (y0 > y1)
      y0 = y1;
    px0 = x0;
    px1 = x1;
    py0 = y0;
    py1 = y1;
  }
  else {
    px0 = margin;
    px1 = W - margin;
    py0 = host_local_content_y0(h);
    if (py0 < 0)
      py0 = 0;
    py1 = (h->status_top > 0 && h->status_top < H) ? h->status_top : H;
    if (px1 - px0 < 20 * s) {
      px0 = 0;
      px1 = W;
    }
    if (py1 - py0 < 20 * s) {
      py0 = 0;
      py1 = H;
    }
  }
  if (px1 <= px0 || py1 <= py0)
    return 0;

  memset(g, 0, sizeof(*g));
  shift_rows = host_confirm_shift_rows(h, p);
  band_h = shift_rows * line_h;
  if (band_h > py1 - py0)
    band_h = py1 - py0;
  if (band_h < 1)
    return 0;
  pad_x = 16 * s;
  if (px1 - px0 < 280 * s)
    pad_x = 10 * s;
  pad_y = 10 * s;
  if (pad_x * 2 > (px1 - px0) / 2)
    pad_x = (px1 - px0) / 8;
  if (pad_y * 2 > band_h / 2)
    pad_y = band_h / 8;
  if (pad_x < 2 * s)
    pad_x = 2 * s;
  if (pad_y < 2 * s)
    pad_y = 2 * s;

  g->pane_x0 = px0;
  g->pane_y0 = py0;
  g->pane_x1 = px1;
  g->pane_y1 = py1;
  g->box_x0 = px0;
  g->box_y0 = py0;
  g->box_x1 = px1;
  g->box_y1 = py0 + band_h;
  g->pad_x = pad_x;
  g->pad_y = pad_y;
  g->content_shift = band_h;
  g->msg_font_px = (int)llround((double)(h->opt.size_px * s) *
                                HOST_CONFIRM_MSG_SCALE);
  g->btn_font_px = (int)llround((double)(h->opt.size_px * s) *
                                HOST_CONFIRM_BTN_SCALE);

  btn_gap = 10 * s;
  msg_gap = 12 * s;
  btn_h = g->btn_font_px + 10 * s;
  if (btn_h > band_h - 2 * pad_y)
    btn_h = band_h - 2 * pad_y;
  if (btn_h < line_h)
    btn_h = line_h;
  scaled_btn_cell = (int)llround((h->cell_w > 0.0 ? h->cell_w : 9.0) *
                                 HOST_CONFIRM_BTN_SCALE);
  yes_w = 3 * scaled_btn_cell + 18 * s;
  if (yes_w < 48 * s)
    yes_w = 48 * s;
  no_w = 2 * scaled_btn_cell + 18 * s;
  if (no_w < 48 * s)
    no_w = 48 * s;
  cancel_w = 6 * scaled_btn_cell + 18 * s;
  if (cancel_w < 68 * s)
    cancel_w = 68 * s;

  /* Trich-style left-aligned row: [message text][gap][yes][gap][no][gap]
   * [cancel]. Buttons sit immediately after the bounded message instead of
   * being pinned to the pane's right edge. On narrow panes reserve a small
   * message column, shrink button gaps/widths proportionally when needed,
   * then bound the single-line message with an ellipsis. */
  inner_x0 = px0 + pad_x;
  inner_x1 = px1 - pad_x;
  inner_w = inner_x1 - inner_x0;
  if (inner_w < 1)
    inner_w = 1;
  {
    double cell_w_eff = h->cell_w > 0.0 ? h->cell_w : 9.0;
    int min_msg_w = (int)llround(cell_w_eff * HOST_CONFIRM_MSG_SCALE * 4.0);
    int avail_btn;

    if (min_msg_w < 4 * s)
      min_msg_w = 4 * s;
    if (msg_gap > inner_w / 8)
      msg_gap = inner_w / 8;
    if (msg_gap < 0)
      msg_gap = 0;
    if (min_msg_w > inner_w / 3)
      min_msg_w = inner_w / 3;
    if (min_msg_w < 1)
      min_msg_w = 1;
    avail_btn = inner_w - msg_gap - min_msg_w;
    if (avail_btn < 1) {
      msg_gap = 0;
      min_msg_w = inner_w > 4 ? 1 : 0;
      avail_btn = inner_w - min_msg_w;
      if (avail_btn < 1)
        avail_btn = 1;
    }
    if (yes_w + no_w + cancel_w + 2 * btn_gap > avail_btn) {
      int widths_avail = avail_btn - 2 * btn_gap;
      int btn_sum = yes_w + no_w + cancel_w;

      if (widths_avail < 3 * s) {
        btn_gap = s;
        widths_avail = avail_btn - 2 * btn_gap;
      }
      if (widths_avail < 3)
        widths_avail = 3;
      if (btn_sum > widths_avail) {
        int n_yes = (int)((long long)yes_w * widths_avail / btn_sum);
        int n_no = (int)((long long)no_w * widths_avail / btn_sum);
        int n_cancel;

        if (n_yes < 1)
          n_yes = 1;
        if (n_no < 1)
          n_no = 1;
        if (n_yes + n_no >= widths_avail) {
          n_yes = widths_avail / 3;
          n_no = widths_avail / 3;
          if (n_yes < 1)
            n_yes = 1;
          if (n_no < 1)
            n_no = 1;
        }
        n_cancel = widths_avail - n_yes - n_no;
        if (n_cancel < 1) {
          n_cancel = 1;
          if (n_yes > 1)
            n_yes--;
          else if (n_no > 1)
            n_no--;
        }
        yes_w = n_yes;
        no_w = n_no;
        cancel_w = n_cancel;
      }
    }
  }

  g->msg_line_h = line_h;
  {
    int scaled_line_h = (int)llround((double)line_h *
                                     HOST_CONFIRM_MSG_SCALE);
    int font_line_h = g->msg_font_px + 4 * s;

    if (scaled_line_h > g->msg_line_h)
      g->msg_line_h = scaled_line_h;
    if (font_line_h > g->msg_line_h)
      g->msg_line_h = font_line_h;
  }

  msg_avail_w = inner_w - (yes_w + no_w + cancel_w + 2 * btn_gap) - msg_gap;
  if (msg_avail_w < 1)
    msg_avail_w = 1;
  max_cols = (int)((double)msg_avail_w /
                   ((h->cell_w > 0.0 ? h->cell_w : 9.0) *
                    HOST_CONFIRM_MSG_SCALE));
  if (max_cols < 1)
    max_cols = 1;
  host_confirm_dialog_message(h, msg, sizeof(msg));
  host_confirm_wrap_text(h, msg, max_cols, 1, &g->text);
  if (g->text.n_lines < 1)
    g->text.n_lines = 1;
  g->msg_h = g->text.n_lines * g->msg_line_h;
  g->msg_x = inner_x0;
  {
    int cols = display_width_segment(g->text.lines[0],
                                     strlen(g->text.lines[0]), NULL);
    double text_w = (double)cols *
                    (h->cell_w > 0.0 ? h->cell_w : 9.0) *
                    HOST_CONFIRM_MSG_SCALE;

    g->msg_w = (int)ceil(text_w);
    if (g->msg_w < 1)
      g->msg_w = 1;
    if (g->msg_w > msg_avail_w)
      g->msg_w = msg_avail_w;
  }
  g->btn_yes_x0 = g->msg_x + g->msg_w + msg_gap;
  g->btn_yes_x1 = g->btn_yes_x0 + yes_w;
  g->btn_no_x0 = g->btn_yes_x1 + btn_gap;
  g->btn_no_x1 = g->btn_no_x0 + no_w;
  g->btn_cancel_x0 = g->btn_no_x1 + btn_gap;
  g->btn_cancel_x1 = g->btn_cancel_x0 + cancel_w;
  {
    int by0 = py0 + (band_h - btn_h) / 2;

    if (by0 < py0)
      by0 = py0;
    g->btn_yes_y0 = by0;
    g->btn_yes_y1 = by0 + btn_h;
    g->btn_no_y0 = by0;
    g->btn_no_y1 = by0 + btn_h;
    g->btn_cancel_y0 = by0;
    g->btn_cancel_y1 = by0 + btn_h;
  }
  g->msg_y = py0 + (band_h - g->msg_h) / 2;
  if (g->msg_y < py0)
    g->msg_y = py0;
  if (host_confirm_has_list_kind(h->host_prompt_kind) &&
      h->host_quit_list_count > 0) {
    int gap_y = 4 * s;
    int row_top = py0 + pad_y;
    int row_h = btn_h > g->msg_h ? btn_h : g->msg_h;
    int avail;

    if (row_top + row_h > py0 + band_h - pad_y) {
      row_h = (py0 + band_h - pad_y) - row_top;
      if (row_h < 1) {
        row_top = py0;
        row_h = band_h;
      }
    }
    g->msg_y = row_top + (row_h - g->msg_h) / 2;
    if (g->msg_y < py0)
      g->msg_y = py0;
    {
      int btn_y0 = row_top + (row_h - btn_h) / 2;
      int btn_y1;

      if (btn_y0 < py0)
        btn_y0 = py0;
      btn_y1 = btn_y0 + btn_h;
      g->btn_yes_y0 = btn_y0;
      g->btn_no_y0 = btn_y0;
      g->btn_cancel_y0 = btn_y0;
      g->btn_yes_y1 = btn_y1;
      g->btn_no_y1 = btn_y1;
      g->btn_cancel_y1 = btn_y1;
    }
    g->list_x = g->msg_x;
    g->list_y = row_top + row_h + gap_y;
    g->list_line_h = line_h > 0 ? line_h : 1;
    g->list_w = inner_w;
    if (g->list_w < 1)
      g->list_w = 1;
    g->list_count = h->host_quit_list_count;
    avail = (py0 + band_h - pad_y) - g->list_y;
    if (avail < g->list_line_h)
      avail = g->list_line_h;
    if (g->list_count > avail / g->list_line_h)
      g->list_count = avail / g->list_line_h;
    if (g->list_count < 1)
      g->list_count = 1;
  }
  border = 2 * s;
  if (border < 1)
    border = 1;
  (void)border;
  return 1;
}


int host_confirm_dialog_hit(const Host *h, double lx, double ly) {
  HostConfirmDialogGeom g;
  int s = h && h->scale > 0 ? h->scale : 1;
  int W = h ? h->width * s : 0;
  int H = h ? h->height * s : 0;
  int bx, by;

  if (!h || !h->host_prompt_active || !host_prompt_is_yesno(h->host_prompt_kind))
    return -1;
  if (!host_confirm_dialog_geom(h, W, H, &g))
    return -1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  if (bx >= g.btn_yes_x0 && bx < g.btn_yes_x1 &&
      by >= g.btn_yes_y0 && by < g.btn_yes_y1)
    return 0;
  if (bx >= g.btn_no_x0 && bx < g.btn_no_x1 &&
      by >= g.btn_no_y0 && by < g.btn_no_y1)
    return 1;
  if (bx >= g.btn_cancel_x0 && bx < g.btn_cancel_x1 &&
      by >= g.btn_cancel_y0 && by < g.btn_cancel_y1)
    return 2;
  return -1;
}


void host_confirm_draw_button(Host *h, ShmBuffer *b,
                                     const HostPalette *pal,
                                     const HostConfirmDialogGeom *g,
                                     int choice, int selected, int hovered) {
  int s = h->scale > 0 ? h->scale : 1;
  int x0, y0, x1, y1;
  int bw = selected ? 2 * s : s;
  const char *label;

  if (choice == 0) {
    x0 = g->btn_yes_x0;
    y0 = g->btn_yes_y0;
    x1 = g->btn_yes_x1;
    y1 = g->btn_yes_y1;
    label = "yes";
  }
  else if (choice == 1) {
    x0 = g->btn_no_x0;
    y0 = g->btn_no_y0;
    x1 = g->btn_no_x1;
    y1 = g->btn_no_y1;
    label = "no";
  }
  else {
    x0 = g->btn_cancel_x0;
    y0 = g->btn_cancel_y0;
    x1 = g->btn_cancel_x1;
    y1 = g->btn_cancel_y1;
    label = "cancel";
  }
  int cols = display_width_segment(label, strlen(label), NULL);
  double lw = (double)cols * h->cell_w * HOST_CONFIRM_BTN_SCALE;
  double tx = (double)x0 + ((double)(x1 - x0) - lw) / 2.0;
  double baseline = (double)y0 + (double)(y1 - y0) * 0.72;
  double first_adv;
  HostColor border = selected ? pal->prompt_border : pal->pane_divider;

  if (bw < 1)
    bw = 1;
  if (tx < (double)(x0 + bw))
    tx = (double)(x0 + bw);
  buf_fill_color(b, x0, y0, x1, y1,
                 selected ? pal->overlay_selected_bg
                          : (hovered ? pal->prompt_bg : pal->status_bg));
  buf_fill_color(b, x0, y0, x1, y0 + bw, border);
  buf_fill_color(b, x0, y1 - bw, x1, y1, border);
  buf_fill_color(b, x0, y0, x0 + bw, y1, border);
  buf_fill_color(b, x1 - bw, y0, x1, y1, border);
  first_adv = (double)display_width_segment(label, 1, NULL) * h->cell_w *
              HOST_CONFIRM_BTN_SCALE;
  draw_text_run_scaled(h, b, label, 1, tx, baseline,
                       HOST_CONFIRM_BTN_SCALE, 0, x0 + bw, y0 + bw, x1 - bw,
                       y1 - bw, pal->text_emph);
  draw_text_run_scaled(h, b, label + 1, strlen(label) - 1, tx + first_adv,
                       baseline, HOST_CONFIRM_BTN_SCALE, 0, x0 + bw,
                       y0 + bw, x1 - bw, y1 - bw, pal->text_primary);
}


int host_prompt_is_file_kind(const Host *h) {
  if (!h || !h->host_prompt_active)
    return 0;
  return strcmp(h->host_prompt_kind, "open-file") == 0 ||
         strcmp(h->host_prompt_kind, "open-dir") == 0 ||
         strcmp(h->host_prompt_kind, "open-recent") == 0;
}


/* Shared legacy-overlay layout for open-file/open-dir suggestions + recents.
 * Mirrors the prominent panel geometry rules (recents scroll and reserve room
 * while a recent row is keyboard-selected). */
static void host_file_prompt_overlay_layout(const Host *h, int avail_rows,
                                            int *sel_out, int *top_out,
                                            int *shown_out, int *rec_shown_out,
                                            int *rec_y_out, int *rec_top_out,
                                            int *rec_sel_out) {
  int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
  int count = h->host_prompt_suggest_count;
  int rec = is_dir ? h->host_recent_dir_count : h->host_recent_file_count;
  int rec_sel = h->host_prompt_recent_cursor;
  int sel = -1;
  int top = 0;
  int shown = 0;
  int rec_shown = 0;
  int rec_y = 0;
  int rec_top = 0;

  if (count < 0)
    count = 0;
  if (rec > HOST_RECENT_CAP)
    rec = HOST_RECENT_CAP;
  if (rec < 0)
    rec = 0;
  if (avail_rows < 1)
    avail_rows = 1;
  if (rec <= 0 || rec_sel < 0)
    rec_sel = -1;
  else if (rec_sel >= rec)
    rec_sel = rec - 1;
  if (rec_sel >= 0) {
    int window = rec > 4 ? 4 : rec;
    int header = avail_rows >= 2 ? 1 : 0;
    int entry_rows = header ? avail_rows - 1 : 1;

    if (entry_rows > window)
      entry_rows = window;
    if (entry_rows > rec)
      entry_rows = rec;
    if (entry_rows < 1)
      entry_rows = 1;
    rec_top = rec_sel >= entry_rows ? rec_sel - entry_rows + 1 : 0;
    if (rec_top > rec - entry_rows)
      rec_top = rec - entry_rows;
    if (rec_top < 0)
      rec_top = 0;
    rec_shown = entry_rows;
    shown = avail_rows - rec_shown - header;
    if (shown < 0)
      shown = 0;
    if (shown > count)
      shown = count;
    top = count - shown;
    if (top < 0)
      top = 0;
    rec_y = shown;
  }
  else {
    if (h->host_prompt_cycle_active)
      sel = h->host_prompt_suggest_selected;
    if (sel >= 0 && sel < count) {
      if (avail_rows > 1 && sel >= avail_rows - 1)
        top = sel - (avail_rows - 1) + 1;
      else if (avail_rows == 1)
        top = sel;
      if (top < 0)
        top = 0;
      if (top >= count)
        top = count > 0 ? count - 1 : 0;
    }
    shown = count - top;
    if (shown < 0)
      shown = 0;
    if (shown > avail_rows)
      shown = avail_rows;
    rec_y = shown;
    if (rec > 0 && avail_rows - shown > 1) {
      rec_shown = rec > 4 ? 4 : rec;
      if (rec_shown > avail_rows - shown - 1)
        rec_shown = avail_rows - shown - 1;
    }
  }
  if (sel_out)
    *sel_out = sel;
  if (top_out)
    *top_out = top;
  if (shown_out)
    *shown_out = shown;
  if (rec_shown_out)
    *rec_shown_out = rec_shown;
  if (rec_y_out)
    *rec_y_out = rec_y;
  if (rec_top_out)
    *rec_top_out = rec_top;
  if (rec_sel_out)
    *rec_sel_out = rec_sel;
}


void draw_file_prompt_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int x1 = b->w - h->margin_px;
  int y0 = h->content_top;
  int y1 = h->status_top;
  int max_rows;
  int row = 0;

  if (!host_prompt_is_file_kind(h) || x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  max_rows = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 1;
  if (max_rows < 1)
    max_rows = 1;
  if (strcmp(h->host_prompt_kind, "open-recent") == 0) {
    char header[1200];
    int count = h->host_recent_file_count;
    int sel = h->host_prompt_recent_selection;
    int top = 0;
    int i;
    double baseline = (double)y0 + (double)h->ascent_px;

    if (sel < 0 && count > 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    if (h->host_prompt_dir[0] && strcmp(h->host_prompt_dir, ".") != 0)
      snprintf(header, sizeof(header), "Host prompt [open-recent] in %s",
               h->host_prompt_dir);
    else
      snprintf(header, sizeof(header), "Host prompt [open-recent]");
    draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                  baseline, x0, y0, x1, y1, pal->text_emph, 0);
    row++;
    if (sel >= max_rows)
      top = sel - max_rows + 1;
    for (i = top; i < count; i++) {
      int row_y = y0 + row * h->line_h;
      double row_base;

      if (row_y + h->line_h > y1)
        break;
      if (i == sel)
        buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                       pal->overlay_selected_bg);
      row_base = (double)row_y + (double)h->ascent_px;
      draw_text_run(h, b, h->host_recent_files[i],
                    strlen(h->host_recent_files[i]), (double)(x0 + 6 * s),
                    row_base, x0, y0, x1, y1, pal->text_emph, 0);
      row++;
    }
    return;
  }
  {
    int count = h->host_prompt_suggest_count;
    int sel = -1;
    int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
    int rec_count = is_dir ? h->host_recent_dir_count
                           : h->host_recent_file_count;
    char recs[HOST_RECENT_CAP][HOST_RECENT_PATH_CAP];
    int i;
    char header[1200];
    char needle[160];
    int top = 0;
    int shown = 0;
    int rec_shown = 0;
    int rec_y = 0;
    int rec_top = 0;
    int rec_sel = -1;
    double baseline = (double)y0 + (double)h->ascent_px;

    if (rec_count > HOST_RECENT_CAP)
      rec_count = HOST_RECENT_CAP;
    for (i = 0; i < rec_count; i++)
      snprintf(recs[i], sizeof(recs[i]), "%s",
               is_dir ? h->host_recent_dirs[i] : h->host_recent_files[i]);
    snprintf(needle, sizeof(needle), "%.159s",
             h->host_prompt_text[0] ? h->host_prompt_text : "");
    if (h->host_prompt_dir[0] && strcmp(h->host_prompt_dir, ".") != 0) {
      if (needle[0])
        snprintf(header, sizeof(header), "Host prompt [%s] in %s: %s",
                 h->host_prompt_kind, h->host_prompt_dir, needle);
      else
        snprintf(header, sizeof(header), "Host prompt [%s] in %s",
                 h->host_prompt_kind, h->host_prompt_dir);
    }
    else if (needle[0])
      snprintf(header, sizeof(header), "Host prompt [%s]: %s",
               h->host_prompt_kind, needle);
    else
      snprintf(header, sizeof(header), "Host prompt [%s]",
               h->host_prompt_kind);
    draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                  baseline, x0, y0, x1, y1, pal->text_emph, 0);
    row++;
    host_file_prompt_overlay_layout(h, max_rows, &sel, &top, &shown,
                                    &rec_shown, &rec_y, &rec_top, &rec_sel);
    for (i = 0; i < shown; i++) {
      int idx = top + i;
      int row_y = y0 + row * h->line_h;
      double row_base;

      if (row_y + h->line_h > y1 || idx < 0 || idx >= count)
        break;
      if (idx == sel)
        buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                       pal->overlay_selected_bg);
      row_base = (double)row_y + (double)h->ascent_px;
      draw_text_run(h, b, h->host_prompt_suggest[idx],
                    strlen(h->host_prompt_suggest[idx]),
                    (double)(x0 + 6 * s), row_base, x0, y0, x1, y1,
                    pal->text_emph, 0);
      row++;
    }
    if (rec_shown > 0 && row < max_rows + 1) {
      int rec_header = max_rows >= 2 ? 1 : 0;
      int rec_row = 0;

      (void)rec_y;
      (void)rec_sel;
      if (rec_header) {
        int row_y = y0 + row * h->line_h;

        if (row_y + h->line_h <= y1) {
          draw_text_run(h, b, "Recent:", 7, (double)(x0 + 6 * s),
                        (double)row_y + (double)h->ascent_px, x0, y0, x1, y1,
                        pal->text_dim, 0);
          row++;
        }
      }
      for (rec_row = 0; rec_row < rec_shown; rec_row++) {
        int idx = rec_top + rec_row;
        int row_y;
        char line[800];

        if (idx < 0 || idx >= rec_count)
          break;
        row_y = y0 + row * h->line_h;
        if (row_y + h->line_h > y1)
          break;
        if (idx == rec_sel)
          buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s,
                         row_y + h->line_h, pal->overlay_selected_bg);
        snprintf(line, sizeof(line), "  %s", recs[idx]);
        draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s),
                      (double)row_y + (double)h->ascent_px, x0, y0, x1, y1,
                      idx == rec_sel ? pal->text_emph : pal->text_dim, 0);
        row++;
      }
    }
  }
}


static void host_session_switch_log(Host *h, const char *action,
                                    const char *target, const char *view,
                                    int ok, const char *code,
                                    const char *reason, int base_seq,
                                    int no_mutation) {
  const ServiceView *v = service_client_view(h->svc);

  printf("info session_switch action=%s target=%s view=%s ok=%d code=%s "
         "reason=%s base_seq=%d seq=%d focus=%s no_mutation=%d "
         "source=window actor=window\n",
         action ? action : "", target ? target : "", view ? view : "", ok,
         code ? code : "", reason ? reason : "", base_seq, v->seq,
         v->focus ? v->focus : "", no_mutation);
  fflush(stdout);
}


static void host_service_focus_log(Host *h, const char *action,
                                   const char *session, const char *view,
                                   int ok, const char *code,
                                   const char *reason, int base_seq,
                                   int no_mutation) {
  const ServiceView *v = service_client_view(h->svc);

  printf("info service_focus action=%s session=%s view=%s ok=%d code=%s "
         "reason=%s base_seq=%d seq=%d focus=%s no_mutation=%d "
         "source=window actor=window\n",
         action ? action : "", session ? session : "", view ? view : "",
         ok, code ? code : "", reason ? reason : "", base_seq, v->seq,
         v->focus ? v->focus : "", no_mutation);
  fflush(stdout);
}


/* One-shot session focus: sends `focus` with `session`, current base_seq and
 * window audit. A stale base_seq conflict is a structured no-op (no retry),
 * leaving state unchanged while the conflict response refreshes the view. */
static int host_send_session_focus(Host *h, const char *action,
                                   const char *session_id,
                                   const char *view_id) {
  const ServiceView *v;
  char line[4096];
  char esc[1024];
  int id;
  int n;
  int sent_base;
  int ok;
  const char *code;
  const ServiceView *nv;
  const ServiceSession *target = NULL;
  char lane_parent[160];
  char lane_session[160];

  if (!h->svc || !session_id || !session_id[0])
    return 0;
  v = service_client_view(h->svc);
  lane_parent[0] = '\0';
  lane_session[0] = '\0';
  for (int i = 0; v && i < v->n_sessions; i++) {
    const ServiceSession *ss = &v->sessions[i];

    if (ss->id && strcmp(ss->id, session_id) == 0) {
      target = ss;
      break;
    }
  }
  if (target && target->parent_id && target->parent_id[0] &&
      target->lane && strcmp(target->lane, "subagent") == 0) {
    snprintf(lane_parent, sizeof(lane_parent), "%s", target->parent_id);
    snprintf(lane_session, sizeof(lane_session), "%s", target->id);
  }
  sent_base = v->seq;
  if (json_escape_string(session_id, esc, sizeof(esc)) != 0)
    return 0;
  id = service_client_next_id(h->svc);
  /* Most-recent-agent, code-main-tab, Assist session-row and Code Sessions
   * browser focus are idempotent switches computed from the current snapshot;
   * a busy Code session (including a streaming subagent lane that `m` toggles
   * away from or an Assist click selects) can publish stream events that bump
   * service seq before this request lands, and a stale base_seq would turn
   * those switches into a conflict no-op that leaves the same buffer focused.
   * Omit base_seq for these actions (all other focus paths keep conflict
   * checks). */
  if (action && (strcmp(action, "most-recent-agent") == 0 ||
                 strcmp(action, "code-main-tab") == 0 ||
                 strcmp(action, "assist") == 0 ||
                 strcmp(action, "code-sessions") == 0 ||
                 strcmp(action, "code-overview") == 0))
    n = snprintf(line, sizeof(line),
                 "{\"v\":1,\"id\":\"w%d\",\"op\":\"focus\",\"session\":\"%s\","
                 "\"source\":\"window\",\"actor\":\"window\"}",
                 id, esc);
  else
    n = snprintf(line, sizeof(line),
                 "{\"v\":1,\"id\":\"w%d\",\"op\":\"focus\",\"session\":\"%s\","
                 "\"base_seq\":%d,\"source\":\"window\",\"actor\":\"window\"}",
                 id, esc, sent_base);
  if (n < 0 || (size_t)n >= sizeof(line)) {
    fprintf(stderr, "host: service request too large\n");
    return 0;
  }
  if (service_client_send_request(h->svc, line) != 0) {
    fprintf(stderr, "host: cannot send service request focus\n");
    return 0;
  }
  printf("info window_request id=w%d op=focus base_seq=%d "
         "fields=\"session\":\"%s\"\n",
         id, sent_base, session_id);
  fflush(stdout);
  if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0)
    return 0;
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  nv = service_client_view(h->svc);
  host_service_focus_log(h, action, session_id, view_id, ok, ok ? "" : code,
                         ok ? "" : "service_error", sent_base,
                         ok ? 0 : 1);
  host_session_switch_log(h, action, session_id, view_id, ok,
                          ok ? "" : code, ok ? "" : "service_error",
                          sent_base, ok ? 0 : 1);
  if (ok) {
    if (lane_parent[0] && lane_session[0]) {
      snprintf(h->code_last_lane_parent, sizeof(h->code_last_lane_parent), "%s",
               lane_parent);
      snprintf(h->code_last_lane_session, sizeof(h->code_last_lane_session),
               "%s", lane_session);
    }
    h->redraw_needed = 1;
    (void)nv;
  }
  else if (code && strcmp(code, "conflict") != 0) {
    host_yell_service_error(h, "service", "focus", code,
                            service_client_last_error(h->svc));
  }
  return ok ? 1 : 0;
}


int host_session_cycle(Host *h, int dir, const char *action) {
  const ServiceView *v;
  char id[512];
  char view[256];
  int n;
  int active;
  int idx;

  if (!h->svc)
    return 0;
  v = service_client_view(h->svc);
  n = v->n_sessions;
  if (n <= 0) {
    host_service_focus_log(h, action, "", "", 0, "", "no_sessions", v->seq,
                           1);
    host_session_switch_log(h, action, "", "", 0, "", "no_sessions",
                            v->seq, 1);
    return 0;
  }
  active = host_active_session_index(v);
  if (active < 0)
    idx = dir > 0 ? 0 : n - 1;
  else
    idx = (active + dir + n) % n;
  snprintf(id, sizeof(id), "%s",
           v->sessions[idx].id ? v->sessions[idx].id : "");
  snprintf(view, sizeof(view), "%s",
           v->sessions[idx].view ? v->sessions[idx].view : "");
  return host_send_session_focus(h, action, id, view);
}


int host_session_select(Host *h, const char *target,
                               const char *action) {
  const ServiceView *v;
  char id[512];
  char view[256];
  int idx;

  if (!h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (v->n_sessions <= 0) {
    host_service_focus_log(h, action, "", "", 0, "", "no_sessions", v->seq,
                           1);
    host_session_switch_log(h, action, target ? target : "", "", 0, "",
                            "no_sessions", v->seq, 1);
    return 0;
  }
  idx = host_session_index_by_target(v, target);
  if (idx < 0) {
    host_service_focus_log(h, action, target ? target : "", "", 0, "",
                           "session_not_found", v->seq, 1);
    host_session_switch_log(h, action, target ? target : "", "", 0, "",
                            "session_not_found", v->seq, 1);
    return 0;
  }
  snprintf(id, sizeof(id), "%s",
           v->sessions[idx].id ? v->sessions[idx].id : "");
  snprintf(view, sizeof(view), "%s",
           v->sessions[idx].view ? v->sessions[idx].view : "");
  return host_send_session_focus(h, action, id, view);
}


static void host_attention_focus_log(Host *h, const char *action,
                                      const char *target, int selection,
                                      const char *field, const char *value,
                                      int ok, const char *code,
                                      const char *reason, int base_seq,
                                      int no_mutation) {
  const ServiceView *v = service_client_view(h->svc);
  char tbuf[256];
  char fbuf[96];
  char vbuf[512];

  log_escape_text(target, tbuf, sizeof(tbuf));
  log_escape_text(field, fbuf, sizeof(fbuf));
  log_escape_text(value, vbuf, sizeof(vbuf));
  printf("info attention_focus action=%s target=%s selection=%d field=%s "
         "value=%s ok=%d code=%s reason=%s base_seq=%d seq=%d focus=%s "
         "no_mutation=%d source=window actor=window\n",
         action ? action : "", tbuf, selection, fbuf, vbuf, ok,
         code ? code : "", reason ? reason : "", base_seq, v->seq,
         v->focus ? v->focus : "", no_mutation);
  fflush(stdout);
}


/* One-shot attention focus: sends `attention` `focus` with window audit,
 * targeting a stable attention_id but omitting base_seq. Live Code stream and
 * background updates bump service seq constantly; an optimistic base_seq made
 * valid row selection a conflict no-op. With no base_seq, a still-valid item
 * focuses against the newest state while a vanished item returns
 * attention_not_found and the live Code Overview refreshes from the current
 * view. */
static int host_send_attention_focus(Host *h, const char *target,
                                     int selection, const char *field,
                                     const char *value,
                                     const char *fields_json) {
  const ServiceView *v;
  char line[8192];
  int id;
  int n;
  int sent_base;
  int ok;
  const char *code;

  if (!h->svc || !fields_json)
    return 0;
  v = service_client_view(h->svc);
  sent_base = v->seq;
  id = service_client_next_id(h->svc);
  n = snprintf(line, sizeof(line),
               "{\"v\":1,\"id\":\"w%d\",\"op\":\"attention\",%s,"
               "\"source\":\"window\",\"actor\":\"window\"}",
               id, fields_json);
  if (n < 0 || (size_t)n >= sizeof(line)) {
    fprintf(stderr, "host: service request too large\n");
    host_attention_focus_log(h, "submit", target, selection, field, value, 0,
                             "request_too_large", "local_error", sent_base, 1);
    return 0;
  }
  if (service_client_send_request(h->svc, line) != 0) {
    fprintf(stderr, "host: cannot send service request attention\n");
    host_attention_focus_log(h, "submit", target, selection, field, value, 0,
                             "send_failed", "local_error", sent_base, 1);
    return 0;
  }
  printf("info window_request id=w%d op=attention base_seq=%d fields=%.220s\n",
         id, sent_base, fields_json);
  fflush(stdout);
  if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0)
    return 0;
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  host_attention_focus_log(h, "submit", target, selection, field, value, ok,
                           ok ? "" : code, ok ? "" : "service_error",
                           sent_base, ok ? 0 : 1);
  if (!ok) {
    if (code &&
        (strcmp(code, "conflict") == 0 ||
         strcmp(code, "attention_not_found") == 0 ||
         strcmp(code, "no_attention") == 0))
      host_yell(h, "service", "Attention changed; no action taken");
    else
      host_yell_service_error(h, "service", "attention", code,
                              service_client_last_error(h->svc));
  }
  h->redraw_needed = 1;
  return ok ? 1 : 0;
}


/* Stable view-qualified attention key matching service attentionItemKey:
 * "view|row_id" when present, else "view|id". Keeps a click pinned to the
 * exact item instead of a shifting list index. */
static int host_attention_item_key(const ServiceAttention *a, char *out,
                                   size_t cap) {
  const char *tail;

  if (!a || !out || cap == 0)
    return 0;
  out[0] = '\0';
  tail = (a->row_id && a->row_id[0]) ? a->row_id
                                      : (a->id && a->id[0] ? a->id : "");
  if (a->view && a->view[0] && tail && tail[0]) {
    snprintf(out, cap, "%s|%s", a->view, tail);
    return 1;
  }
  if (tail && tail[0]) {
    snprintf(out, cap, "%s", tail);
    return 1;
  }
  if (a->kind && a->kind[0]) {
    snprintf(out, cap, "%s", a->kind);
    return 1;
  }
  return 0;
}

/* Focus one attention entry by 0-based service list index (used by the
 * attention overview buffer). Sends a normal window-audited one-shot focus
 * with the current base_seq and logs the shared attention_focus line. The
 * request targets the stable view|row_id attention_id so a list change can
 * never silently focus a different item at the same index. */
int host_attention_focus_index(Host *h, int index, const char *source) {
  const ServiceView *v;
  const ServiceAttention *a;
  char target[512];
  char key[768];
  char esc[1600];
  char fields[2048];
  const char *src = source && source[0] ? source : "service";
  int ok;

  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_attention <= 0) {
    host_attention_focus_log(h, "submit", "", index, "index", "", 0,
                             "no_attention", "empty", v ? v->seq : 0, 1);
    host_yell(h, src, "No pending attention");
    return 0;
  }
  if (index < 0 || index >= v->n_attention) {
    host_attention_focus_log(h, "submit", "", index, "index", "", 0,
                             "attention_not_found", "out_of_range",
                             v->seq, 1);
    host_yell(h, src, "Attention changed; no action taken");
    return 0;
  }
  a = &v->attention[index];
  if (a->id && a->id[0])
    snprintf(target, sizeof(target), "%s", a->id);
  else if (a->row_id && a->row_id[0])
    snprintf(target, sizeof(target), "%s", a->row_id);
  else if (a->kind && a->kind[0])
    snprintf(target, sizeof(target), "%s", a->kind);
  else
    snprintf(target, sizeof(target), "%d", index);
  if (!host_attention_item_key(a, key, sizeof(key)) ||
      json_escape_string(key, esc, sizeof(esc)) != 0) {
    host_attention_focus_log(h, "submit", target, index, "attention_id", "", 0,
                             "invalid_request", "local_error", v->seq, 1);
    host_yell(h, src, "Attention changed; no action taken");
    return 0;
  }
  snprintf(fields, sizeof(fields),
           "\"action\":\"focus\",\"attention_id\":\"%s\"", esc);
  ok = host_send_attention_focus(h, target, index, "attention_id", key,
                                 fields);
  return ok;
}


/* Bred Util.shortTitle: first non-empty trimmed line, whitespace collapsed,
 * bounded. Also keeps code-session create titles valid (no control chars,
 * <= 256 UTF-8 bytes) when a prompt/title contains newlines or is long. */
static void host_code_new_short_title(const char *text, char *out,
                                      size_t cap) {
  const char *p = text ? text : "";
  const char *start = NULL;
  const char *end = NULL;
  size_t used = 0;
  int runes = 0;
  int pending_space = 0;
  int truncated = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  while (*p) {
    const char *ls = p;
    const char *le = p;

    while (*le && *le != '\n')
      le++;
    while (ls < le && (*ls == ' ' || *ls == '\t' || *ls == '\r'))
      ls++;
    while (le > ls && (le[-1] == ' ' || le[-1] == '\t' || le[-1] == '\r'))
      le--;
    if (le > ls) {
      start = ls;
      end = le;
      break;
    }
    p = *le ? le + 1 : le;
  }
  if (!start)
    return;
  {
    size_t max_bytes = cap > 4 ? cap - 4 : cap - 1;
    size_t max_runes = 80;
    const char *q = start;

    if (max_bytes > 200)
      max_bytes = 200;
    while (q < end) {
      unsigned char c = (unsigned char)*q;
      size_t clen = 1;
      size_t k;
      int is_space = c == ' ' || c == '\t' || c == '\r';

      if (c < 0x20 || c == 0x7f)
        is_space = 1;
      if (!is_space && c >= 0x80) {
        if ((c & 0xe0) == 0xc0)
          clen = 2;
        else if ((c & 0xf0) == 0xe0)
          clen = 3;
        else if ((c & 0xf8) == 0xf0)
          clen = 4;
        if (q + clen > end) {
          truncated = 1;
          break;
        }
      }
      if (is_space) {
        if (used > 0)
          pending_space = 1;
        q++;
        continue;
      }
      if (pending_space) {
        if (used + 1 > max_bytes || runes + 1 > max_runes) {
          truncated = 1;
          break;
        }
        out[used++] = ' ';
        runes++;
        pending_space = 0;
      }
      if (used + clen > max_bytes || runes + 1 > max_runes) {
        truncated = 1;
        break;
      }
      for (k = 0; k < clen; k++)
        out[used++] = q[k];
      runes++;
      q += clen;
    }
    if (truncated && used + 3 < cap) {
      out[used++] = (char)0xe2;
      out[used++] = (char)0x80;
      out[used++] = (char)0xa6;
    }
  }
  out[used] = '\0';
}

/* ---------- M5 host transient prompt + service-mode keymap ---------- */

static void host_question_clear(ServiceQuestion *q) {
  int i, j;

  if (!q)
    return;
  free(q->id);
  free(q->title);
  for (i = 0; i < q->n_fields; i++) {
    ServiceQuestionField *f = &q->fields[i];

    free(f->key);
    free(f->title);
    free(f->header);
    free(f->question);
    free(f->description);
    for (j = 0; j < f->n_options; j++) {
      free(f->options[j].value);
      free(f->options[j].label);
      free(f->options[j].description);
    }
    free(f->options);
  }
  free(q->fields);
  memset(q, 0, sizeof(*q));
}


static void host_question_copy(ServiceQuestion *dst, const ServiceQuestion *src) {
  int i, j;

  host_question_clear(dst);
  if (!src)
    return;
  dst->id = strdup(src->id ? src->id : "");
  dst->title = strdup(src->title ? src->title : "");
  if (src->n_fields <= 0)
    return;
  dst->fields = calloc((size_t)src->n_fields, sizeof(ServiceQuestionField));
  if (!dst->fields)
    return;
  dst->n_fields = src->n_fields;
  for (i = 0; i < src->n_fields; i++) {
    const ServiceQuestionField *sf = &src->fields[i];
    ServiceQuestionField *df = &dst->fields[i];

    df->key = strdup(sf->key ? sf->key : "");
    df->title = strdup(sf->title ? sf->title : "");
    df->header = strdup(sf->header ? sf->header : "");
    df->question = strdup(sf->question ? sf->question : "");
    df->description = strdup(sf->description ? sf->description : "");
    df->custom = sf->custom;
    df->multiple = sf->multiple;
    if (sf->n_options <= 0)
      continue;
    df->options = calloc((size_t)sf->n_options, sizeof(ServiceQuestionOption));
    if (!df->options)
      continue;
    df->n_options = sf->n_options;
    for (j = 0; j < sf->n_options; j++) {
      const ServiceQuestionOption *so = &sf->options[j];
      ServiceQuestionOption *dopt = &df->options[j];

      dopt->value = strdup(so->value ? so->value : "");
      dopt->label = strdup(so->label ? so->label : "");
      dopt->description = strdup(so->description ? so->description : "");
    }
  }
}


void host_prompt_log(Host *h, const char *event) {
  char target[256];
  char session[200];
  char text[256];
  size_t plen = strlen(h->host_prompt_text);
  int search_kind =
      strcmp(h->host_prompt_kind, "search-query") == 0 ||
      strcmp(h->host_prompt_kind, "search-path") == 0 ||
      strcmp(h->host_prompt_kind, "search-results") == 0 ||
      strcmp(h->host_prompt_kind, "workspace-symbol") == 0 ||
      strcmp(h->host_prompt_kind, "references-list") == 0 ||
      strcmp(h->host_prompt_kind, "man-query") == 0 ||
      strcmp(h->host_prompt_kind, "man-section") == 0 ||
      strcmp(h->host_prompt_kind, "apt-search") == 0 ||
      strcmp(h->host_prompt_kind, "top-filter") == 0 ||
      strcmp(h->host_prompt_kind, "code-sessions-search") == 0 ||
      strcmp(h->host_prompt_kind, "dir-chmod") == 0 ||
      strcmp(h->host_prompt_kind, "vc-log-search") == 0 ||
      strcmp(h->host_prompt_kind, "vc-commit") == 0 ||
      strcmp(h->host_prompt_kind, "spell-check") == 0;

  if (host_processes_confirm_kind(h->host_prompt_kind) ||
      strcmp(h->host_prompt_kind, "process-signal") == 0)
    snprintf(target, sizeof(target), "%s",
             h->host_prompt_target[0] ? "<redacted>" : "");
  else
    log_escape_text(h->host_prompt_target, target, sizeof(target));
  log_escape_text(h->host_prompt_session, session, sizeof(session));
  if (search_kind)
    snprintf(text, sizeof(text), "%s",
             h->host_prompt_text[0] ? "<redacted>" : "");
  else
    log_escape_text(h->host_prompt_text, text, sizeof(text));
  printf("info host_prompt active=%d kind=%s target=%s session=%s "
         "text=\"%s\" event=%s\n",
         (h->host_prompt_active || h->code_new_editing) ? 1 : 0,
         h->host_prompt_kind, target, session, text,
         event ? event : "");
  printf("info host_prompt_cursor active=%d kind=%s cursor=%zu len=%zu "
         "text=\"%s\" event=%s\n",
         (h->host_prompt_active || h->code_new_editing) ? 1 : 0,
         h->host_prompt_kind,
         h->host_prompt_cursor > plen ? plen : h->host_prompt_cursor, plen,
         text, event ? event : "");
  if (strcmp(h->host_prompt_kind, "goto-picker") == 0) {
    printf("info host_picker_selection kind=goto-picker selection=%d count=%d "
           "event=%s\n", host_goto_picker_selected(h),
           host_goto_picker_count(h), event ? event : "");
  }
  if (strcmp(h->host_prompt_kind, "session-picker") == 0) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    int sel = host_session_picker_selection(h);
    int active = host_active_session_index(v);

    printf("info session_picker active=%d selection=%d selection_id=%s "
           "count=%d active_session=%s text=\"%s\" event=%s\n",
           h->host_prompt_active, sel,
           sel >= 0 && v && v->sessions[sel].id ? v->sessions[sel].id : "",
           v ? v->n_sessions : 0,
           active >= 0 && v && v->sessions[active].id
               ? v->sessions[active].id : "",
           text, event ? event : "");
  }
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
      strcmp(h->host_prompt_kind, "code-model-picker") == 0)
    host_code_picker_log(h, event);
  if (strcmp(h->host_prompt_kind, "execute") == 0 ||
      strcmp(h->host_prompt_kind, "describe-command") == 0)
    host_execute_overlay_log(h, event);
  fflush(stdout);
}


void host_prompt_error_log(Host *h, const char *reason) {
  char target[256];

  if (host_processes_confirm_kind(h->host_prompt_kind) ||
      strcmp(h->host_prompt_kind, "process-signal") == 0)
    snprintf(target, sizeof(target), "%s",
             h->host_prompt_target[0] ? "<redacted>" : "");
  else
    log_escape_text(h->host_prompt_target, target, sizeof(target));
  printf("info host_prompt_error kind=%s target=%s reason=%s\n",
         h->host_prompt_kind, target, reason ? reason : "");
  fflush(stdout);
}


int host_file_path_has_control(const char *s) {
  for (; s && *s; s++) {
    unsigned char c = (unsigned char)*s;

    if (c < 0x20 || c == 0x7f)
      return 1;
  }
  return 0;
}


static void host_text_concat_n(char *out, size_t cap, const char *a,
                               const char *b, size_t blen) {
  size_t alen;
  size_t n = 0;

  if (!out || cap == 0)
    return;
  alen = a ? strlen(a) : 0;
  if (alen >= cap)
    alen = cap - 1;
  if (alen)
    memcpy(out, a, alen);
  n = alen;
  if (b && blen && n + 1 < cap) {
    size_t take = blen;

    if (n + take + 1 > cap)
      take = cap - 1 - n;
    memcpy(out + n, b, take);
    n += take;
  }
  out[n] = '\0';
}


static int host_path_join_n(char *out, size_t cap, const char *a,
                            const char *b, size_t blen) {
  size_t alen;
  size_t n;

  if (!out || cap == 0 || !a || !b)
    return -1;
  alen = strlen(a);
  if (alen == 1 && a[0] == '/') {
    if (1 + blen + 1 > cap)
      return -1;
    out[0] = '/';
    memcpy(out + 1, b, blen);
    out[1 + blen] = '\0';
    return 0;
  }
  if (alen + 1 + blen + 1 > cap)
    return -1;
  memcpy(out, a, alen);
  out[alen] = '/';
  memcpy(out + alen + 1, b, blen);
  n = alen + 1 + blen;
  out[n] = '\0';
  return 0;
}


int host_path_join(char *out, size_t cap, const char *a,
                          const char *b) {
  return host_path_join_n(out, cap, a, b, b ? strlen(b) : 0);
}


void host_file_root_init(Host *h) {
  char cwd[4096];
  char combined[4096];
  char resolved[4096];
  const char *base = NULL;
  size_t n;

  if (!h)
    return;
  if (h->opt.work_dir && h->opt.work_dir[0])
    base = h->opt.work_dir;
  else if (getcwd(cwd, sizeof(cwd)))
    base = cwd;
  if (!base || !base[0])
    base = ".";
  if (base[0] != '/') {
    if (!getcwd(cwd, sizeof(cwd)))
      snprintf(cwd, sizeof(cwd), ".");
    if (host_path_join(combined, sizeof(combined), cwd, base) != 0)
      snprintf(combined, sizeof(combined), ".");
    base = combined;
  }
  if (realpath(base, resolved))
    snprintf(h->host_file_root, sizeof(h->host_file_root), "%s", resolved);
  else
    snprintf(h->host_file_root, sizeof(h->host_file_root), "%s", base);
  n = strlen(h->host_file_root);
  while (n > 1 && h->host_file_root[n - 1] == '/')
    h->host_file_root[--n] = '\0';
}


/* ---------- per-buffer current directory helpers (todo 106) ---------- */

static void host_parent_dir_copy(const char *path, char *out, size_t cap) {
  const char *slash;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!path || !path[0]) {
    snprintf(out, cap, "%s", ".");
    return;
  }
  slash = strrchr(path, '/');
  if (!slash) {
    snprintf(out, cap, "%s", ".");
  }
  else if (slash == path) {
    snprintf(out, cap, "%s", "/");
  }
  else {
    size_t n = (size_t)(slash - path);

    if (n >= cap)
      n = cap - 1;
    memcpy(out, path, n);
    out[n] = '\0';
  }
}

static int host_dir_normalize_copy(const char *raw, char *out, size_t cap) {
  char norm[1024];

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!raw || !raw[0])
    raw = ".";
  if (host_file_path_normalize(raw, norm, sizeof(norm)) != HOST_PATH_OK) {
    snprintf(out, cap, "%s", ".");
    return 0;
  }
  snprintf(out, cap, "%s", norm[0] ? norm : ".");
  return 1;
}

static int host_current_dir_from_entry(const Host *h,
                                       const ServiceViewEntry *e, char *out,
                                       size_t cap) {
  char derived[1024];
  const char *src = NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!e) {
    snprintf(out, cap, "%s", ".");
    return 0;
  }
  if (e->current_dir && e->current_dir[0]) {
    (void)host_dir_normalize_copy(e->current_dir, out, cap);
    if (out[0])
      return 1;
  }
  derived[0] = '\0';
  if (host_entry_is_editable(e) && e->buffer_name && e->buffer_name[0] &&
      e->buffer_name[0] != '*') {
    host_parent_dir_copy(e->buffer_name, derived, sizeof(derived));
  }
  else if (host_entry_is_dir(e)) {
    src = e->listing_path && e->listing_path[0]
              ? e->listing_path
              : (e->title ? e->title : ".");
    snprintf(derived, sizeof(derived), "%s", src ? src : ".");
  }
  else if (host_entry_is_output(e) && e->output_cwd && e->output_cwd[0]) {
    snprintf(derived, sizeof(derived), "%s", e->output_cwd);
  }
  else if (host_entry_is_markdown(e) && e->markdown.present &&
           e->markdown.source_path && e->markdown.source_path[0]) {
    host_parent_dir_copy(e->markdown.source_path, derived, sizeof(derived));
  }
  else {
    snprintf(derived, sizeof(derived), "%s", ".");
  }
  (void)h;
  (void)host_dir_normalize_copy(derived, out, cap);
  return derived[0] && strcmp(derived, ".") != 0;
}

int host_entry_current_dir(const Host *h, const ServiceViewEntry *e,
                           char *out, size_t cap) {
  return host_current_dir_from_entry(h, e, out, cap);
}

/* Resolve the active pane's shown view entry first so host current-dir and
 * profile-go bases match service activeViewRec/finishOpenDir pane targets. */
static const ServiceViewEntry *host_active_view_entry(const ServiceView *v) {
  const ServicePane *p;

  if (!v)
    return NULL;
  p = service_active_pane(v);
  if (p && p->view && p->view[0]) {
    const ServiceViewEntry *e = service_view_find_entry(v, p->view);

    if (e)
      return e;
  }
  return service_active_entry(v);
}

int host_active_current_dir(const Host *h, char *out, size_t cap) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = v ? host_active_view_entry(v) : NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (e)
    return host_current_dir_from_entry(h, e, out, cap);
  if (v && v->has_buffer && v->buffer_name && v->buffer_name[0] &&
      v->buffer_name[0] != '*') {
    char derived[1024];

    host_parent_dir_copy(v->buffer_name, derived, sizeof(derived));
    (void)host_dir_normalize_copy(derived, out, cap);
    return 1;
  }
  snprintf(out, cap, "%s", ".");
  return 0;
}

int host_current_dir_abs(const Host *h, const char *cur, char *out,
                         size_t cap) {
  char norm[1024];

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!cur || !cur[0])
    cur = ".";
  (void)host_dir_normalize_copy(cur, norm, sizeof(norm));
  if (norm[0] == '/') {
    snprintf(out, cap, "%s", norm);
    return 0;
  }
  if (strcmp(norm, ".") == 0) {
    if (h && h->host_file_root[0])
      snprintf(out, cap, "%s", h->host_file_root);
    else
      snprintf(out, cap, "%s", ".");
    return 0;
  }
  if (!h || !h->host_file_root[0]) {
    snprintf(out, cap, "%s", norm);
    return 0;
  }
  if (host_path_join(out, cap, h->host_file_root, norm) != 0) {
    snprintf(out, cap, "%s", h->host_file_root);
    return -1;
  }
  return 0;
}

/* Compare a buffer directory and a Code session work directory after the
 * same lexical absolute-path resolution used by the per-directory Code
 * Sessions browser. A missing/unknown work dir never matches; a missing
 * buffer dir leaves the caller's list unfiltered (parity with that browser). */
int host_dir_matches_work(const Host *h, const char *dir, const char *work) {
  char dabs[4096];
  char wabs[4096];

  if (!dir || !dir[0])
    return 1;
  if (!work || !work[0])
    return 0;
  if (host_current_dir_abs(h, dir, dabs, sizeof(dabs)) == 0 &&
      host_current_dir_abs(h, work, wabs, sizeof(wabs)) == 0)
    return strcmp(dabs, wabs) == 0;
  return strcmp(dir, work) == 0;
}

void host_current_dir_log(const Host *h, const char *kind,
                          const char *source, const char *event) {
  char dir[256];
  char viewbuf[128];
  char panebuf[128];
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServicePane *p = v ? service_active_pane(v) : NULL;
  const ServiceViewEntry *e = v ? host_active_view_entry(v) : NULL;

  if (!h)
    return;
  if (h->host_prompt_active && h->host_prompt_dir[0])
    log_escape_text_limit(h->host_prompt_dir, dir, sizeof(dir), 180);
  else {
    char cur[1024];

    (void)host_active_current_dir(h, cur, sizeof(cur));
    log_escape_text_limit(cur, dir, sizeof(dir), 180);
  }
  log_escape_text_limit(h->host_prompt_view[0] ? h->host_prompt_view
                                               : (e && e->id ? e->id : ""),
                        viewbuf, sizeof(viewbuf), 120);
  log_escape_text_limit(h->host_prompt_pane[0] ? h->host_prompt_pane
                                               : (p && p->id ? p->id : ""),
                        panebuf, sizeof(panebuf), 120);
  printf("info host_current_dir kind=%s view=%s pane=%s current_dir=\"%s\" "
         "source=%s event=%s\n",
         kind ? kind : "", viewbuf, panebuf, dir[0] ? dir : ".",
         source ? source : "", event ? event : "");
  fflush(stdout);
}

int host_current_dir_script(Host *h, char *rest) {
  const ServiceView *v;
  int i;

  (void)rest;
  if (!h || !h->svc)
    return -1;
  v = service_client_view(h->svc);
  if (!v)
    return -1;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *e =
        p->view && p->view[0] ? service_view_find_entry(v, p->view) : NULL;
    char dir[1024];
    char dirbuf[256];
    char viewbuf[128];
    char panebuf[128];

    (void)host_current_dir_from_entry(h, e, dir, sizeof(dir));
    log_escape_text_limit(dir[0] ? dir : ".", dirbuf, sizeof(dirbuf), 180);
    log_escape_text_limit(e && e->id ? e->id : (p->view ? p->view : ""),
                          viewbuf, sizeof(viewbuf), 120);
    log_escape_text_limit(p->id ? p->id : "", panebuf, sizeof(panebuf), 120);
    printf("info host_current_dir kind=%s view=%s pane=%s current_dir=\"%s\" "
           "active=%d source=script event=script_pane\n",
           e && e->kind ? e->kind : "", viewbuf, panebuf, dirbuf,
           v->active_pane && p->id && strcmp(v->active_pane, p->id) == 0);
  }
  host_current_dir_log(h, "active", "script", "script");
  return 0;
}

/* Safe absolute HOME lookup for leading-`~` path attempts. Requires a
 * non-empty absolute control-free HOME so an invalid environment never falls
 * back to resolving `~` under the filesystem root or a relative cwd. */
static int host_file_home_prefix(char *out, size_t cap) {
  const char *home = getenv("HOME");
  size_t n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!home || home[0] != '/' || host_file_path_has_control(home))
    return 0;
  snprintf(out, cap, "%s", home);
  n = strlen(out);
  while (n > 1 && out[n - 1] == '/')
    out[--n] = '\0';
  return out[0] == '/';
}

/* Normalize a typed path attempt. Leading `~` / `~/...` expand to the user's
 * absolute HOME path (todo 166); `./`, `:` and `home:` name the workspace base;
 * absolute paths and `..` are preserved as path attempts and sent to the
 * service (OS permissions/mounts decide access). Control bytes, drive paths,
 * URL/file schemes and `~user` are rejected/invalid. */
static int host_file_path_normalize(const char *text, char *out, size_t cap) {
  const char *p;
  int absolute = 0;
  char segbuf[4096];
  char expanded[4096];

  if (!text || !text[0])
    return HOST_PATH_INVALID;
  if (host_file_path_has_control(text))
    return HOST_PATH_INVALID;
  p = text;
  if (*p == '~') {
    if (p[1] == '/' || p[1] == '\0') {
      char home[2048];
      size_t hlen;
      size_t rlen;

      if (!host_file_home_prefix(home, sizeof(home)))
        return HOST_PATH_INVALID;
      hlen = strlen(home);
      rlen = strlen(p + 1);
      if (hlen + rlen >= sizeof(expanded))
        return HOST_PATH_INVALID;
      memcpy(expanded, home, hlen);
      memcpy(expanded + hlen, p + 1, rlen + 1);
      p = expanded;
      absolute = 1;
    }
    else
      return HOST_PATH_ESCAPE;
  }
  else if (strncmp(p, "home:", 5) == 0) {
    p += 5;
    if (*p == '/')
      p++;
  }
  else if (*p == ':') {
    p++;
    if (*p == '/')
      p++;
  }
  else if (*p == '/') {
    absolute = 1;
  }
  else {
    const char *slash = strchr(p, '/');
    const char *colon = strchr(p, ':');

    if (colon && (!slash || colon < slash)) {
      size_t n = (size_t)(colon - p);

      if ((n == 1 && isalpha((unsigned char)p[0])) ||
          (n == 4 && strncmp(p, "file", 4) == 0))
        return HOST_PATH_ESCAPE;
      return HOST_PATH_INVALID;
    }
  }
  /* Lexically collapse segments while preserving leading `..` for relative
   * paths and clamping `..` at `/` for absolute paths. */
  {
    const char *segs[512];
    size_t lens[512];
    int count = 0;

    while (*p) {
      const char *seg = p;
      size_t len;

      while (*p && *p != '/')
        p++;
      len = (size_t)(p - seg);
      if (len == 0 || (len == 1 && seg[0] == '.')) {
        if (*p == '/')
          p++;
        continue;
      }
      if (len == 2 && seg[0] == '.' && seg[1] == '.') {
        if (count > 0 && !(lens[count - 1] == 2 &&
                           segs[count - 1][0] == '.' &&
                           segs[count - 1][1] == '.')) {
          count--;
        }
        else if (!absolute && count < 512) {
          segs[count] = seg;
          lens[count] = len;
          count++;
        }
      }
      else if (count < 512) {
        segs[count] = seg;
        lens[count] = len;
        count++;
      }
      if (*p == '/')
        p++;
    }
    if (absolute) {
      if (count == 0) {
        if (cap < 2)
          return HOST_PATH_INVALID;
        out[0] = '/';
        out[1] = '\0';
        return HOST_PATH_OK;
      }
      segbuf[0] = '\0';
      {
        size_t used = 0;
        int i;

        for (i = 0; i < count; i++) {
          if (used + 1 + lens[i] >= sizeof(segbuf))
            return HOST_PATH_INVALID;
          segbuf[used++] = '/';
          memcpy(segbuf + used, segs[i], lens[i]);
          used += lens[i];
        }
        segbuf[used] = '\0';
      }
      if (strlen(segbuf) + 1 > cap)
        return HOST_PATH_INVALID;
      snprintf(out, cap, "%s", segbuf);
      return HOST_PATH_OK;
    }
    if (count == 0) {
      if (cap < 2)
        return HOST_PATH_INVALID;
      out[0] = '.';
      out[1] = '\0';
      return HOST_PATH_OK;
    }
    {
      size_t used = 0;
      int i;

      for (i = 0; i < count; i++) {
        if (i > 0) {
          if (used + 1 >= cap)
            return HOST_PATH_INVALID;
          out[used++] = '/';
        }
        if (used + lens[i] >= cap)
          return HOST_PATH_INVALID;
        memcpy(out + used, segs[i], lens[i]);
        used += lens[i];
      }
      out[used] = '\0';
      return HOST_PATH_OK;
    }
  }
}


/* Split prompt text into the literal prefix to preserve (`~/`, `:`, `home:`,
 * `./`, `sub/`), normalized directory lookup path (absolute HOME for leading
 * `~`/`~/...`, workspace-relative otherwise), and current segment. */
static int host_file_split_input(const char *text, char *lead, size_t leadcap,
                                 char *dirrel, size_t dircap, char *partial,
                                 size_t pcap) {
  const char *rest;
  const char *last;
  const char *prefix;
  size_t prefix_len;
  char baseprefix[8];
  char dirpart[2048];
  int tilde_prefix = 0;
  int st;

  if (!text)
    text = "";
  if (lead && leadcap)
    lead[0] = '\0';
  if (dirrel && dircap)
    dirrel[0] = '\0';
  if (partial && pcap)
    partial[0] = '\0';
  if (host_file_path_has_control(text))
    return HOST_PATH_INVALID;
  if (strcmp(text, "~") == 0) {
    snprintf(lead, leadcap, "~/");
    st = host_file_path_normalize("~", dirrel, dircap);
    return st == HOST_PATH_OK ? HOST_PATH_OK : st;
  }
  if (strcmp(text, ":") == 0) {
    snprintf(lead, leadcap, ":");
    snprintf(dirrel, dircap, ".");
    return HOST_PATH_OK;
  }
  if (strcmp(text, "home:") == 0) {
    snprintf(lead, leadcap, "home:");
    snprintf(dirrel, dircap, ".");
    return HOST_PATH_OK;
  }
  if (text[0] == '~') {
    if (text[1] != '/')
      return HOST_PATH_ESCAPE;
    tilde_prefix = 1;
    baseprefix[0] = '~';
    baseprefix[1] = '/';
    baseprefix[2] = '\0';
    prefix = baseprefix;
    prefix_len = 2;
    rest = text + 2;
  }
  else if (strncmp(text, "home:", 5) == 0) {
    snprintf(baseprefix, sizeof(baseprefix), "home:");
    prefix = baseprefix;
    prefix_len = 5;
    rest = text + 5;
  }
  else if (text[0] == ':') {
    baseprefix[0] = ':';
    baseprefix[1] = '\0';
    prefix = baseprefix;
    prefix_len = 1;
    rest = text + 1;
  }
  else if (text[0] == '/') {
    baseprefix[0] = '\0';
    prefix = baseprefix;
    prefix_len = 0;
    rest = text;
  }
  else {
    const char *slash;
    const char *colon;

    slash = strchr(text, '/');
    colon = strchr(text, ':');
    if (colon && (!slash || colon < slash)) {
      size_t n = (size_t)(colon - text);

      if ((n == 1 && isalpha((unsigned char)text[0])) ||
          (n == 4 && strncmp(text, "file", 4) == 0))
        return HOST_PATH_ESCAPE;
      return HOST_PATH_INVALID;
    }
    baseprefix[0] = '\0';
    prefix = baseprefix;
    prefix_len = 0;
    rest = text;
  }
  last = strrchr(rest, '/');
  if (last) {
    size_t pre_len = (size_t)(last - rest) + 1;
    int rest_abs = prefix_len == 0 && rest[0] == '/';

    if (prefix_len)
      snprintf(lead, leadcap, "%s%.*s", prefix, (int)pre_len, rest);
    else
      snprintf(lead, leadcap, "%.*s", (int)pre_len, rest);
    {
      const char *dstart = rest;
      size_t n = pre_len - (rest_abs ? 0 : 1);

      if (rest_abs) {
        if (n == 0)
          n = 1;
      }
      else {
        while (n > 0 && *dstart == '/') {
          dstart++;
          n--;
        }
      }
      if (n >= sizeof(dirpart))
        n = sizeof(dirpart) - 1;
      memcpy(dirpart, dstart, n);
      dirpart[n] = '\0';
    }
    snprintf(partial, pcap, "%s", last + 1);
  }
  else {
    snprintf(lead, leadcap, "%s", prefix_len ? prefix : "");
    snprintf(partial, pcap, "%s", rest);
    dirpart[0] = '\0';
  }
  if (dirpart[0] == '\0') {
    if (tilde_prefix) {
      st = host_file_path_normalize("~", dirrel, dircap);
      if (st != HOST_PATH_OK)
        return st;
    }
    else
      snprintf(dirrel, dircap, ".");
  }
  else if (tilde_prefix) {
    char tildepart[2052];

    snprintf(tildepart, sizeof(tildepart), "~/%s", dirpart);
    st = host_file_path_normalize(tildepart, dirrel, dircap);
    if (st != HOST_PATH_OK)
      return st;
  }
  else {
    st = host_file_path_normalize(dirpart, dirrel, dircap);
    if (st != HOST_PATH_OK)
      return st;
  }
  return HOST_PATH_OK;
}


static int host_file_name_cmp(const void *a, const void *b) {
  const char *sa = (const char *)a;
  const char *sb = (const char *)b;

  return strcmp(sa, sb);
}


static void host_file_completion_log(Host *h, const char *action,
                                     const char *event) {
  char text[256];
  char cand[256];
  int count = h->host_prompt_suggest_count;
  int sel = h->host_prompt_suggest_selected;

  log_escape_text_limit(h->host_prompt_text, text, sizeof(text), 180);
  log_escape_text_limit(sel >= 0 && sel < count ? h->host_prompt_suggest[sel]
                                                : "",
                        cand, sizeof(cand), 180);
  printf("info host_prompt_completion kind=%s action=%s text=\"%s\" "
         "count=%d selection=%d candidate=\"%s\" event=%s\n",
         h->host_prompt_kind, action ? action : "", text, count, sel, cand,
         event ? event : "");
  fflush(stdout);
}


static void host_file_prompt_log_suggest(Host *h, const char *event,
                                         const char *dir, const char *partial,
                                         int status) {
  char text[256];
  char dirbuf[256];
  char partbuf[128];
  char cand[2048];
  char rec[1024];
  char recbuf[256];
  const char *reason = "";
  size_t used = 0;
  int i;
  int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
  int rec_count = is_dir ? h->host_recent_dir_count : h->host_recent_file_count;

  if (status == HOST_PATH_ESCAPE)
    reason = "escape";
  else if (status == HOST_PATH_INVALID)
    reason = "invalid";
  log_escape_text_limit(h->host_prompt_text, text, sizeof(text), 180);
  log_escape_text_limit(dir ? dir : "", dirbuf, sizeof(dirbuf), 180);
  log_escape_text_limit(partial ? partial : "", partbuf, sizeof(partbuf), 120);
  cand[0] = '\0';
  for (i = 0; i < h->host_prompt_suggest_count; i++) {
    int k = snprintf(cand + used, sizeof(cand) - used, "%s%s", i ? "|" : "",
                     h->host_prompt_suggest[i]);

    if (k < 0 || (size_t)k >= sizeof(cand) - used)
      break;
    used += (size_t)k;
  }
  used = 0;
  rec[0] = '\0';
  for (i = 0; i < rec_count; i++) {
    const char *path = is_dir ? h->host_recent_dirs[i] : h->host_recent_files[i];
    int k;

    log_escape_text_limit(path, recbuf, sizeof(recbuf), 120);
    k = snprintf(rec + used, sizeof(rec) - used, "%s%s", i ? "|" : "", recbuf);
    if (k < 0 || (size_t)k >= sizeof(rec) - used)
      break;
    used += (size_t)k;
  }
  printf("info host_prompt_suggest kind=%s text=\"%s\" dir=\"%s\" "
         "partial=\"%s\" count=%d selection=%d candidates=\"%s\" "
         "recents=\"%s\" reason=%s event=%s\n",
         h->host_prompt_kind, text, dirbuf, partbuf,
         h->host_prompt_suggest_count,
         h->host_prompt_cycle_active ? h->host_prompt_suggest_selected : -1,
         cand, rec, reason, event ? event : "");
  fflush(stdout);
}


static int host_file_prompt_build(Host *h, const char *text, int dirs_only,
                                  char out[][HOST_FILE_NAME_CAP], int max,
                                  int *out_count, char *lead, size_t leadcap,
                                  char *dirrel, size_t dircap, char *partial,
                                  size_t pcap) {
  char names[256][HOST_FILE_NAME_CAP];
  char full[4096];
  char base[4096];
  DIR *d;
  struct dirent *ent;
  int total = 0;
  int status;
  int i;
  size_t plen;
  int hide_hidden;

  *out_count = 0;
  status = host_file_split_input(text ? text : "", lead, leadcap, dirrel,
                                 dircap, partial, pcap);
  if (status != HOST_PATH_OK)
    return status;
  (void)host_current_dir_abs(h,
                             h->host_prompt_dir[0] ? h->host_prompt_dir : ".",
                             base, sizeof(base));
  if (!base[0])
    snprintf(base, sizeof(base), "%s", h->host_file_root);
  if (strcmp(dirrel, ".") == 0)
    snprintf(full, sizeof(full), "%s", base);
  else if (dirrel[0] == '/')
    snprintf(full, sizeof(full), "%s", dirrel);
  else if (host_path_join(full, sizeof(full), base, dirrel) != 0)
    return HOST_PATH_OK;
  d = opendir(full);
  if (!d)
    return HOST_PATH_OK;
  plen = strlen(partial);
  hide_hidden = (!text || text[0] == '\0');
  while ((ent = readdir(d)) != NULL) {
    const char *name = ent->d_name;
    char entryfull[4096];
    char resolved[4096];
    struct stat st;
    size_t nlen;
    int is_dir;

    if (strcmp(name, ".") == 0 || strcmp(name, "..") == 0)
      continue;
    nlen = strlen(name);
    if (nlen > 0 && name[nlen - 1] == '~')
      continue;
    if (hide_hidden && name[0] == '.')
      continue;
    if (plen > 0 && strncasecmp(name, partial, plen) != 0)
      continue;
    if (total >= 256)
      break;
    if (host_path_join(entryfull, sizeof(entryfull), full, name) != 0)
      continue;
    if (lstat(entryfull, &st) != 0)
      continue;
    (void)resolved;
    if (stat(entryfull, &st) != 0)
      continue;
    is_dir = S_ISDIR(st.st_mode) ? 1 : 0;
    if (dirs_only && is_dir == 0)
      continue;
    {
      size_t nl = strlen(name);
      size_t cap = sizeof(names[total]);

      if (nl + (is_dir ? 1u : 0u) >= cap)
        continue;
      memcpy(names[total], name, nl);
      if (is_dir)
        names[total][nl++] = '/';
      names[total][nl] = '\0';
    }
    total++;
  }
  closedir(d);
  if (total > 1)
    qsort(names, (size_t)total, sizeof(names[0]), host_file_name_cmp);
  for (i = 0; i < total && i < max; i++)
    snprintf(out[i], HOST_FILE_NAME_CAP, "%.*s", HOST_FILE_NAME_CAP - 1,
             names[i]);
  *out_count = total > max ? max : total;
  return HOST_PATH_OK;
}


static void host_append_prompt_target_fields(Host *h, char *fields,
                                             size_t cap,
                                             int workspace_base) {
  size_t used;

  if (!h || !fields || cap == 0)
    return;
  used = strlen(fields);
  if (h->host_prompt_view[0] && used + 200 < cap) {
    char esc[256];

    if (json_escape_string(h->host_prompt_view, esc, sizeof(esc)) == 0)
      used += (size_t)snprintf(fields + used, cap - used,
                               ",\"view\":\"%s\"", esc);
  }
  if (h->host_prompt_pane[0] && used + 200 < cap) {
    char esc[256];

    if (json_escape_string(h->host_prompt_pane, esc, sizeof(esc)) == 0)
      used += (size_t)snprintf(fields + used, cap - used,
                               ",\"pane\":\"%s\"", esc);
  }
  (void)workspace_base;
}

/* Convert a prompt-relative path attempt into the workspace-relative/absolute
 * key stored in bounded recents so opening it later from any buffer works. */
static void host_prompt_effective_recent(Host *h, const char *rel, char *out,
                                         size_t cap) {
  char norm[2048];
  char combined[4096];
  char base[2048];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!rel || !rel[0]) {
    snprintf(out, cap, "%s", ".");
    return;
  }
  if (host_file_path_normalize(rel, norm, sizeof(norm)) != HOST_PATH_OK) {
    snprintf(out, cap, "%s", rel);
    return;
  }
  base[0] = '\0';
  if (h && h->host_prompt_dir[0])
    snprintf(base, sizeof(base), "%s", h->host_prompt_dir);
  else
    snprintf(base, sizeof(base), "%s", ".");
  if (norm[0] == '/' || (isalpha((unsigned char)norm[0]) && norm[1] == ':')) {
    snprintf(out, cap, "%s", norm);
    return;
  }
  if (strcmp(base, ".") == 0 || !base[0]) {
    snprintf(out, cap, "%s", norm);
    return;
  }
  snprintf(combined, sizeof(combined), "%s/%s", base, norm);
  if (host_file_path_normalize(combined, norm, sizeof(norm)) == HOST_PATH_OK)
    snprintf(out, cap, "%s", norm);
  else
    snprintf(out, cap, "%s", combined);
}


static void host_file_prompt_refresh(Host *h, const char *event) {
  char lead[2048];
  char dirrel[2048];
  char partial[512];
  int status;
  int count = 0;

  if (!h || !h->host_prompt_active)
    return;
  if (strcmp(h->host_prompt_kind, "open-file") != 0 &&
      strcmp(h->host_prompt_kind, "open-dir") != 0)
    return;
  status = host_file_prompt_build(h, h->host_prompt_text,
                                  strcmp(h->host_prompt_kind, "open-dir") == 0,
                                  h->host_prompt_suggest,
                                  HOST_FILE_SUGGEST_CAP, &count, lead,
                                  sizeof(lead), dirrel, sizeof(dirrel),
                                  partial, sizeof(partial));
  if (status != HOST_PATH_OK)
    count = 0;
  h->host_prompt_suggest_count = count;
  h->host_prompt_suggest_selected = -1;
  h->host_prompt_cycle_active = 0;
  h->host_prompt_cycle_index = -1;
  h->host_prompt_cycle_lead[0] = '\0';
  h->host_prompt_suggest_lead[0] = '\0';
  h->host_prompt_suggest_dir[0] = '\0';
  h->host_prompt_suggest_partial[0] = '\0';
  h->host_prompt_recent_cursor = -1;
  if (status == HOST_PATH_OK) {
    snprintf(h->host_prompt_suggest_lead, sizeof(h->host_prompt_suggest_lead),
             "%s", lead);
    snprintf(h->host_prompt_suggest_dir, sizeof(h->host_prompt_suggest_dir),
             "%s", dirrel);
    snprintf(h->host_prompt_suggest_partial,
             sizeof(h->host_prompt_suggest_partial), "%s", partial);
  }
  host_file_prompt_log_suggest(h, event, dirrel, partial, status);
  host_current_dir_log(h, h->host_prompt_kind, "host", event);
}


/* The listing row Enter uses: the cycled row when a cycle is active, otherwise
 * the first row, like Trich's selected-or-first `.trich-open-under-f`. */
static int host_file_prompt_selected_index(const Host *h) {
  int count = h->host_prompt_suggest_count;

  if (count <= 0)
    return -1;
  if (h->host_prompt_cycle_active &&
      h->host_prompt_suggest_selected >= 0 &&
      h->host_prompt_suggest_selected < count)
    return h->host_prompt_suggest_selected;
  return 0;
}


/* Resolve a suggestion row to its normalized path. Control bytes and invalid
 * row names are still rejected; the service/OS decides access. */
static int host_file_prompt_selected_rel(Host *h, int index, char *out,
                                         size_t cap, int *is_dir) {
  const char *cand;
  char name[HOST_FILE_NAME_CAP];
  size_t len;

  if (!h || !out || cap == 0 || index < 0 ||
      index >= h->host_prompt_suggest_count)
    return 0;
  if (is_dir)
    *is_dir = 0;
  cand = h->host_prompt_suggest[index];
  len = strlen(cand);
  if (is_dir)
    *is_dir = len > 0 && cand[len - 1] == '/';
  if (len > 0 && cand[len - 1] == '/')
    len--;
  if (len == 0 || len >= sizeof(name))
    return 0;
  memcpy(name, cand, len);
  name[len] = '\0';
  if (strcmp(name, ".") == 0 || strcmp(name, "..") == 0 ||
      strchr(name, '/') || host_file_path_has_control(name))
    return 0;
  if (strcmp(h->host_prompt_suggest_dir, ".") == 0) {
    if (len + 1 > cap)
      return 0;
    memcpy(out, name, len + 1);
  }
  else if (host_path_join(out, cap, h->host_prompt_suggest_dir, name) != 0)
    return 0;
  if (host_file_path_has_control(out))
    return 0;
  return 1;
}


static void host_file_prompt_set_text(Host *h, const char *text) {
  host_prompt_set_text(h, text ? text : "",
                       strlen(text ? text : ""));
  h->host_prompt_recent_cursor = -1;
  host_prompt_log(h, "edit");
  h->redraw_needed = 1;
}


/* Enter on a directory row descends instead of opening or creating: the typed
 * prefix is kept and the directory name (with its trailing slash) is joined
 * onto it, matching Trich's descendText. */
static void host_file_prompt_descend_selected(Host *h, int index) {
  char buf[2048];

  host_text_concat_n(buf, sizeof(buf), h->host_prompt_suggest_lead,
                     h->host_prompt_suggest[index],
                     strlen(h->host_prompt_suggest[index]));
  h->host_prompt_suggest_selected = index;
  host_file_prompt_set_text(h, buf);
  host_file_completion_log(h, "descend", "submit");
  host_file_prompt_refresh(h, "descend");
}


static int host_file_prompt_apply_candidate(Host *h, int index, int wrap,
                                            int delta, const char *event) {
  char buf[2048];

  if (h->host_prompt_suggest_count <= 0)
    return 0;
  if (index < 0) {
    if (wrap) {
      index %= h->host_prompt_suggest_count;
      if (index < 0)
        index += h->host_prompt_suggest_count;
    }
    else
      index = 0;
  }
  if (index >= h->host_prompt_suggest_count)
    index = h->host_prompt_suggest_count - 1;
  host_text_concat_n(buf, sizeof(buf), h->host_prompt_cycle_lead,
                     h->host_prompt_suggest[index],
                     strlen(h->host_prompt_suggest[index]));
  h->host_prompt_cycle_active = 1;
  h->host_prompt_cycle_index = index;
  h->host_prompt_suggest_selected = index;
  host_file_prompt_set_text(h, buf);
  host_file_completion_log(h, delta < 0 ? "prev" : "cycle",
                           event ? event : "key");
  return 1;
}


static void host_file_prompt_tab(Host *h) {
  int count;
  char buf[2048];
  char common[HOST_FILE_NAME_CAP];
  size_t common_len;
  size_t partial_len;
  size_t i;
  int index;

  if (!h->host_prompt_active)
    return;
  if (h->host_prompt_cycle_active &&
      h->host_prompt_text[0] &&
      h->host_prompt_text[strlen(h->host_prompt_text) - 1] == '/') {
    host_file_prompt_refresh(h, "tab");
    h->host_prompt_cycle_active = 0;
    h->host_prompt_cycle_index = -1;
  }
  count = h->host_prompt_suggest_count;
  if (count <= 0) {
    host_file_completion_log(h, "tab", "tab");
    return;
  }
  if (h->host_prompt_cycle_active) {
    index = h->host_prompt_cycle_index + 1;
    if (index >= count)
      index = 0;
    host_text_concat_n(buf, sizeof(buf), h->host_prompt_cycle_lead,
                       h->host_prompt_suggest[index],
                       strlen(h->host_prompt_suggest[index]));
    h->host_prompt_cycle_index = index;
    h->host_prompt_suggest_selected = index;
    host_file_prompt_set_text(h, buf);
    host_file_completion_log(h, "cycle", "tab");
    return;
  }
  if (count == 1) {
    size_t cand_len = strlen(h->host_prompt_suggest[0]);

    partial_len = strlen(h->host_prompt_suggest_partial);
    if (cand_len == partial_len &&
        strcmp(h->host_prompt_suggest[0],
               h->host_prompt_suggest_partial) != 0) {
      h->host_prompt_suggest_selected = -1;
      host_file_completion_log(h, "tab", "tab");
      return;
    }
    host_text_concat_n(buf, sizeof(buf), h->host_prompt_suggest_lead,
                       h->host_prompt_suggest[0],
                       strlen(h->host_prompt_suggest[0]));
    h->host_prompt_suggest_selected = 0;
    host_file_prompt_set_text(h, buf);
    host_file_completion_log(h, "complete", "tab");
    host_file_prompt_refresh(h, "complete");
    return;
  }
  snprintf(common, sizeof(common), "%s", h->host_prompt_suggest[0]);
  common_len = strlen(common);
  for (i = 1; i < (size_t)count; i++) {
    size_t j = 0;

    while (j < common_len && common[j] == h->host_prompt_suggest[i][j])
      j++;
    common_len = j;
    common[j] = '\0';
  }
  partial_len = strlen(h->host_prompt_suggest_partial);
  if (common_len > partial_len) {
    host_text_concat_n(buf, sizeof(buf), h->host_prompt_suggest_lead, common,
                       common_len);
    snprintf(h->host_prompt_cycle_lead, sizeof(h->host_prompt_cycle_lead),
             "%s", h->host_prompt_suggest_lead);
    h->host_prompt_cycle_active = 1;
    h->host_prompt_cycle_index = -1;
    h->host_prompt_suggest_selected = -1;
    host_file_prompt_set_text(h, buf);
    host_file_completion_log(h, "common_prefix", "tab");
    return;
  }
  snprintf(h->host_prompt_cycle_lead, sizeof(h->host_prompt_cycle_lead), "%s",
           h->host_prompt_suggest_lead);
  h->host_prompt_cycle_active = 1;
  h->host_prompt_cycle_index = -1;
  (void)host_file_prompt_apply_candidate(h, 0, 0, 1, "tab");
}


static int host_file_prompt_cycle(Host *h, int delta, const char *event) {
  int count = h->host_prompt_suggest_count;
  int index;

  if (count <= 0)
    return 0;
  if (!h->host_prompt_cycle_active) {
    snprintf(h->host_prompt_cycle_lead, sizeof(h->host_prompt_cycle_lead),
             "%s", h->host_prompt_suggest_lead);
    h->host_prompt_cycle_active = 1;
    h->host_prompt_cycle_index = delta > 0 ? -1 : count;
  }
  index = h->host_prompt_cycle_index + delta;
  if (index < 0)
    index = count - 1;
  if (index >= count)
    index = 0;
  h->host_prompt_cycle_index = index;
  h->host_prompt_suggest_selected = index;
  {
    char buf[2048];

    host_text_concat_n(buf, sizeof(buf), h->host_prompt_cycle_lead,
                       h->host_prompt_suggest[index],
                       strlen(h->host_prompt_suggest[index]));
    host_file_prompt_set_text(h, buf);
    host_file_completion_log(h, delta > 0 ? "cycle" : "prev",
                             event ? event : "key");
  }
  return 1;
}


static int host_recent_list_count(Host *h, int is_dir) {
  return is_dir ? h->host_recent_dir_count : h->host_recent_file_count;
}


static const char *host_recent_list_at(Host *h, int is_dir, int index) {
  if (is_dir)
    return h->host_recent_dirs[index];
  return h->host_recent_files[index];
}


int host_recent_add_path(Host *h, int is_dir, const char *raw,
                                const char *source) {
  char norm[2048];
  char esc[512];
  char (*list)[HOST_RECENT_PATH_CAP] =
      is_dir ? h->host_recent_dirs : h->host_recent_files;
  int *count = is_dir ? &h->host_recent_dir_count : &h->host_recent_file_count;
  int found = -1;
  int top;
  int i;
  int st;

  if (!h || !raw || !raw[0])
    return 0;
  st = host_file_path_normalize(raw, norm, sizeof(norm));
  if (st != HOST_PATH_OK)
    return 0;
  if (!is_dir && strcmp(norm, ".") == 0)
    return 0;
  for (i = 0; i < *count; i++) {
    if (strcmp(list[i], norm) == 0) {
      found = i;
      break;
    }
  }
  if (found == 0)
    return 1;
  if (found > 0) {
    top = found;
  }
  else {
    if (*count < HOST_RECENT_CAP)
      (*count)++;
    top = *count - 1;
  }
  {
    size_t n = strlen(norm);

    if (n >= HOST_RECENT_PATH_CAP)
      return 0;
    for (i = top; i > 0; i--)
      memcpy(list[i], list[i - 1], HOST_RECENT_PATH_CAP);
    memcpy(list[0], norm, n + 1);
  }
  log_escape_text_limit(norm, esc, sizeof(esc), 180);
  printf("info host_recent kind=%s action=add path=\"%s\" count=%d "
         "source=%s\n",
         is_dir ? "dir" : "file", esc, *count, source ? source : "");
  fflush(stdout);
  return 1;
}


static int host_file_prompt_recent(Host *h, int delta, const char *event) {
  int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
  int count = host_recent_list_count(h, is_dir);
  int cursor = h->host_prompt_recent_cursor;
  int index;
  const char *path;
  char esc[512];

  if (count <= 0) {
    printf("info host_prompt_recent kind=%s action=empty index=-1 count=0 "
           "path=\"\" event=%s\n", h->host_prompt_kind, event ? event : "");
    fflush(stdout);
    return 0;
  }
  if (cursor < 0)
    index = delta >= 0 ? 0 : count - 1;
  else {
    index = cursor + delta;
    if (index < 0)
      index = count - 1;
    if (index >= count)
      index = 0;
  }
  path = host_recent_list_at(h, is_dir, index);
  host_prompt_set_text(h, path, strlen(path));
  host_prompt_log(h, "edit");
  host_file_prompt_refresh(h, "recent");
  h->host_prompt_recent_cursor = index;
  log_escape_text_limit(path, esc, sizeof(esc), 180);
  printf("info host_prompt_recent kind=%s action=%s index=%d count=%d "
         "path=\"%s\" event=%s\n", h->host_prompt_kind,
         delta >= 0 ? "next" : "prev", index, count, esc,
         event ? event : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


/* Arrow navigation selects a recent row without rewriting the typed text;
 * Enter submits the selected recent path directly. */
static void host_file_prompt_select_recent(Host *h, int index,
                                           const char *event) {
  int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
  int count = host_recent_list_count(h, is_dir);
  const char *path;
  char esc[512];

  if (count <= 0)
    return;
  if (index < 0)
    index = 0;
  if (index >= count)
    index = count - 1;
  h->host_prompt_recent_cursor = index;
  path = host_recent_list_at(h, is_dir, index);
  log_escape_text_limit(path, esc, sizeof(esc), 180);
  printf("info host_prompt_recent kind=%s action=select index=%d count=%d "
         "path=\"%s\" event=%s\n", h->host_prompt_kind, index, count, esc,
         event ? event : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


static void host_file_prompt_leave_recent(Host *h, const char *event) {
  int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
  int count = host_recent_list_count(h, is_dir);

  printf("info host_prompt_recent kind=%s action=leave index=-1 count=%d "
         "path=\"\" event=%s\n", h->host_prompt_kind, count,
         event ? event : "");
  fflush(stdout);
}



/* ---------- prompt overlay/picker pointer geometry + hit-testing ---------- */

static int host_code_picker_submit(Host *h);
static void host_code_picker_ensure_visible(Host *h);
static void host_code_picker_done(Host *h, const char *event);
static const ServiceViewEntry *host_prompt_model_entry(Host *h);
static int host_prompt_open_model_picker(Host *h, const char *source,
                                         int from_prompt);

typedef struct {
  const char *kind;
  int row;
  int index;
  int count;
  int clickable;
  int is_recent;
  const char *reason;
} HostPromptOverlayHit;

static int host_prompt_overlay_kind(const char *kind) {
  return kind && (strcmp(kind, "search-results") == 0 ||
                  strcmp(kind, "goto-picker") == 0 ||
                  strcmp(kind, "workspace-symbol") == 0 ||
                  strcmp(kind, "references-list") == 0 ||
                  strcmp(kind, "session-picker") == 0 ||
                  strcmp(kind, "code-agent-picker") == 0 ||
                  strcmp(kind, "code-model-picker") == 0 ||
                  strcmp(kind, "open-recent") == 0);
}

/* Mirrors the rendered full-window overlay geometry (margin/content_top/
 * status_top in physical pixels, header row 0, rows below one line_h high,
 * scroll offsets and recent/file suggestion top clipping). */
static int host_prompt_overlay_hit_at(Host *h, double lx, double ly,
                                      HostPromptOverlayHit *hit) {
  const char *kind;
  int s;
  int bx;
  int by;
  int x0;
  int x1;
  int y0;
  int y1;
  int win_w;
  int line_h;
  int row;
  int max_rows;

  if (!h || !hit || !h->host_prompt_active)
    return 0;
  kind = h->host_prompt_kind;
  if (!host_prompt_overlay_kind(kind))
    return 0;
  memset(hit, 0, sizeof(*hit));
  hit->kind = kind;
  hit->row = -1;
  hit->index = -1;
  hit->reason = "outside";
  s = h->scale > 0 ? h->scale : 1;
  if (h->line_h <= 0 || h->cell_w <= 0.0) {
    hit->reason = "no_geometry";
    return 1;
  }
  line_h = h->line_h;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px;
  win_w = h->width > 0 ? h->width * s : 0;
  x1 = win_w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0) {
    hit->reason = "no_geometry";
    return 1;
  }
  if (bx < x0 || bx >= x1 || by < y0 || by >= y1)
    return 1;
  row = (by - y0) / line_h;
  hit->row = row;
  if (row < 1) {
    hit->reason = "header";
    return 1;
  }
  max_rows = (y1 - y0) / line_h - 1;
  if (max_rows < 1)
    max_rows = 1;
  if (row > max_rows) {
    hit->reason = "blank";
    return 1;
  }
  if (strcmp(kind, "code-new") == 0) {
    int count = h->host_prompt_mounts_count;
    int top;

    if (!host_prompt_code_mounts_active(h))
      return 0;
    hit->count = count;
    if (count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    top = h->host_prompt_mounts_scroll;
    if (top < 0)
      top = 0;
    hit->index = top + row - 1;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "code-agent-picker") == 0 ||
      strcmp(kind, "code-model-picker") == 0) {
    int count = host_code_picker_count(h);
    int sel = h->code_picker_selection;
    int top = h->code_picker_scroll;
    int rows = max_rows;

    hit->count = count;
    if (count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    if (rows < 1)
      rows = 1;
    if (top < 0)
      top = 0;
    if (top > sel)
      top = sel;
    if (top + rows > count)
      top = count - rows;
    if (top < 0)
      top = 0;
    hit->index = top + row - 1;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "goto-picker") == 0) {
    int count = host_goto_picker_count(h);
    int sel;
    int top;
    int pick_rows = max_rows < 12 ? max_rows : 12;

    hit->count = count;
    if (count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    if (row > pick_rows) {
      hit->reason = "blank";
      return 1;
    }
    sel = host_goto_picker_selected(h);
    if (sel >= count)
      sel = count - 1;
    top = 0;
    if (sel >= pick_rows)
      top = sel - pick_rows + 1;
    if (top + pick_rows > count)
      top = count - pick_rows;
    if (top < 0)
      top = 0;
    hit->index = top + row - 1;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "search-results") == 0) {
    int count = h->search.have_result && h->search.result.ok
                    ? h->search.result.n_matches : 0;
    int sel;
    int top;

    hit->count = count;
    if (count <= 0) {
      if (h->search.in_flight && !h->search.have_result)
        hit->reason = "pending";
      else if (h->search.have_result)
        hit->reason = "no_match";
      else
        hit->reason = "empty";
      return 1;
    }
    sel = h->search.selection;
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    top = h->search.scroll_top;
    if (sel < top)
      top = sel;
    else if (sel >= top + max_rows)
      top = sel - max_rows + 1;
    if (top < 0)
      top = 0;
    if (top > count - 1)
      top = count - 1;
    hit->index = top + row - 1;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "workspace-symbol") == 0 ||
      strcmp(kind, "references-list") == 0) {
    int wsym = strncmp(kind, "workspace", 9) == 0;
    int count = wsym ? host_workspace_symbol_count(h)
                     : host_references_count(h);
    int sel = wsym ? h->wsym.selection : h->refs.selection;
    int top = wsym ? h->wsym.scroll_top : h->refs.scroll_top;
    int list_rows;
    int first_row = wsym ? 2 : 1;
    int avail = wsym ? max_rows - 1 : max_rows;
    int r;

    hit->count = count;
    if (wsym && row == 1) {
      hit->reason = "prompt";
      return 1;
    }
    if (count <= 0) {
      hit->reason = (wsym ? h->wsym.in_flight : h->refs.in_flight)
                        ? "pending" : "empty";
      return 1;
    }
    if (row < first_row) {
      hit->reason = "header";
      return 1;
    }
    if (avail < 1)
      avail = 1;
    list_rows = avail < 12 ? avail : 12;
    if (row - first_row + 1 > list_rows) {
      hit->reason = "blank";
      return 1;
    }
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    if (sel < top)
      top = sel;
    else if (sel >= top + list_rows)
      top = sel - list_rows + 1;
    if (top < 0)
      top = 0;
    if (top > count - 1)
      top = count - 1;
    r = row - first_row;
    hit->index = top + r;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "open-recent") == 0) {
    int count = h->host_recent_file_count;
    int sel;
    int top = 0;

    hit->count = count;
    if (count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    sel = h->host_prompt_recent_selection;
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    if (sel >= max_rows)
      top = sel - max_rows + 1;
    hit->index = top + row - 1;
    if (hit->index < 0 || hit->index >= count) {
      hit->index = -1;
      hit->reason = "blank";
      return 1;
    }
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  if (strcmp(kind, "session-picker") == 0) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    int count = 0;
    int index;

    if (v)
      count = v->n_sessions;
    hit->count = count;
    if (count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    index = row - 1;
    if (index < 0 || index >= count) {
      hit->reason = "blank";
      return 1;
    }
    hit->index = index;
    hit->clickable = 1;
    hit->reason = "row";
    return 1;
  }
  {
    int count = h->host_prompt_suggest_count;
    int is_dir = strcmp(kind, "open-dir") == 0;
    int rec_count = is_dir ? h->host_recent_dir_count
                           : h->host_recent_file_count;
    int sel = -1;
    int top = 0;
    int shown = 0;
    int rec_shown = 0;
    int rec_y = 0;
    int rec_top = 0;
    int rec_sel = -1;
    int urow = row - 1;
    int rec_header;
    int first_rec;

    host_file_prompt_overlay_layout(h, max_rows, &sel, &top, &shown,
                                    &rec_shown, &rec_y, &rec_top, &rec_sel);
    if (urow >= 0 && urow < shown) {
      hit->count = count;
      hit->index = top + urow;
      if (hit->index >= 0 && hit->index < count) {
        hit->clickable = 1;
        hit->reason = "row";
        return 1;
      }
    }
    rec_header = (rec_shown > 0 && max_rows >= 2) ? 1 : 0;
    first_rec = rec_y + rec_header;
    if (rec_shown > 0 && urow >= first_rec && urow < first_rec + rec_shown) {
      int ridx = rec_top + (urow - first_rec);

      if (ridx >= 0 && ridx < rec_count) {
        hit->count = rec_count;
        hit->index = ridx;
        hit->clickable = 1;
        hit->is_recent = 1;
        hit->reason = "row";
        return 1;
      }
    }
    if (rec_shown > 0 && urow >= rec_y && urow < first_rec) {
      hit->count = rec_count;
      hit->reason = "recent";
      return 1;
    }
    if (count <= 0 && rec_count <= 0) {
      hit->reason = "empty";
      return 1;
    }
    hit->index = -1;
    hit->reason = rec_count > 0 ? "recent" : "blank";
    return 1;
  }
}


int host_prompt_overlay_cursor_hit(Host *h, double lx, double ly) {
  HostPromptOverlayHit hit;

  if (!host_prompt_overlay_hit_at(h, lx, ly, &hit))
    return -1;
  return hit.clickable ? 1 : 0;
}


static void host_prompt_pointer_log(const char *kind, const char *action,
                                    int row, int index, int count,
                                    const char *reason) {
  printf("info prompt_pointer kind=%s action=%s source=pointer row=%d "
         "index=%d count=%d reason=%s\n", kind ? kind : "",
         action ? action : "noop", row, index, count,
         reason ? reason : "");
  fflush(stdout);
}


static void host_file_prompt_pointer_activate_recent(Host *h, int idx,
                                                    int row, int count,
                                                    const char *reason) {
  const char *kind = h->host_prompt_kind;

  if (idx < 0 || idx >= count) {
    host_prompt_pointer_log(kind, "noop", row, idx, count,
                            "invalid_selection");
    h->redraw_needed = 1;
    return;
  }
  host_file_prompt_select_recent(h, idx, "pointer");
  host_prompt_pointer_log(kind, "activate", row, idx, count, reason);
  (void)host_prompt_submit(h);
  h->redraw_needed = 1;
}


static int host_prompt_panel_recent_hit(const HostPromptPanelGeom *g, int urow,
                                        int *out_idx) {
  int header;
  int first;
  int off;
  int idx;

  if (out_idx)
    *out_idx = -1;
  if (!g || g->under_kind != 1 || g->under_rec_shown <= 0)
    return 0;
  header = g->under_rows >= 2 ? 1 : 0;
  first = g->under_rec_y + header;
  if (urow < first || urow >= first + g->under_rec_shown)
    return 0;
  off = urow - first;
  idx = g->under_rec_top + off;
  if (idx < 0 || idx >= g->under_rec_count)
    return 0;
  if (out_idx)
    *out_idx = idx;
  return 1;
}


static void host_file_prompt_pointer_activate(Host *h, int idx, int row,
                                              int count,
                                              const char *reason) {
  const char *kind = h->host_prompt_kind;
  char rel[2048];
  char buf[2048];
  int cand_is_dir = 0;

  if (!host_file_prompt_selected_rel(h, idx, rel, sizeof(rel),
                                     &cand_is_dir)) {
    host_prompt_pointer_log(kind, "noop", row, idx, count,
                            "invalid_selection");
    h->redraw_needed = 1;
    return;
  }
  host_prompt_pointer_log(kind, "activate", row, idx, count, reason);
  if (strcmp(kind, "open-file") == 0 && cand_is_dir) {
    host_file_prompt_descend_selected(h, idx);
    h->redraw_needed = 1;
    return;
  }
  if (!h->host_prompt_cycle_active)
    snprintf(h->host_prompt_cycle_lead, sizeof(h->host_prompt_cycle_lead),
             "%s", h->host_prompt_suggest_lead);
  h->host_prompt_cycle_active = 1;
  h->host_prompt_cycle_index = idx;
  h->host_prompt_suggest_selected = idx;
  host_text_concat_n(buf, sizeof(buf), h->host_prompt_cycle_lead,
                     h->host_prompt_suggest[idx],
                     strlen(h->host_prompt_suggest[idx]));
  host_file_prompt_set_text(h, buf);
  host_file_completion_log(h, "select", "pointer");
  (void)host_prompt_submit(h);
  h->redraw_needed = 1;
}


static size_t host_prompt_panel_click_offset(const char *text, size_t len,
                                             size_t start, size_t end,
                                             int target_col) {
  size_t pos = start;
  int col = 0;

  if (start > len)
    start = len;
  if (end > len)
    end = len;
  if (end < start)
    end = start;
  if (target_col <= 0)
    return start;
  while (pos < end) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, end, pos, &cp, &valid);
    int w;

    if (step < 1)
      step = 1;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (col + w > target_col)
      break;
    col += w;
    pos += step;
  }
  return pos > end ? end : pos;
}


static int host_prompt_panel_hit_pane(Host *h, double lx, double ly,
                                       HostPromptPanelGeom *g,
                                       int *out_urow,
                                       const ServicePane **out_pane) {
  int s;
  int bx, by;
  int line_h;
  int win_w;
  int win_h;

  if (out_pane)
    *out_pane = NULL;
  if (out_urow)
    *out_urow = -1;
  if (!h || !host_prompt_panel_kind(h))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  win_w = h->width * s;
  win_h = h->height * s;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    int i;

    if (!v || v->n_panes <= 0)
      return 0;
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];

      if (!host_prompt_on_pane(h, p))
        continue;
      if (!host_prompt_panel_geom_for_pane(h, p, win_w, win_h, g))
        continue;
      if (bx < g->pane_x0 || bx >= g->pane_x1 ||
          by < g->pane_y0 || by >= g->pane_y1)
        continue;
      if (bx < g->x0 || bx >= g->x1 || by < g->y0 || by >= g->y1)
        continue;
      line_h = g->line_h > 0 ? g->line_h : 1;
      if (by >= g->under_y0 && by < g->under_y1 && g->under_rows > 0 &&
          out_urow)
        *out_urow = (by - g->under_y0) / line_h;
      if (out_pane)
        *out_pane = p;
      return 1;
    }
    return 0;
  }
  if (!host_prompt_panel_geom_for_pane(h, NULL, win_w, win_h, g))
    return 0;
  if (bx < g->x0 || bx >= g->x1 || by < g->y0 || by >= g->y1)
    return 0;
  line_h = g->line_h > 0 ? g->line_h : 1;
  if (by >= g->under_y0 && by < g->under_y1 && g->under_rows > 0 &&
      out_urow)
    *out_urow = (by - g->under_y0) / line_h;
  return 1;
}


int host_prompt_panel_cursor_hit(Host *h, double lx, double ly) {
  HostPromptPanelGeom g;
  HostPromptMetaGeom mg;
  int urow = -1;

  if (!host_prompt_panel_kind(h))
    return -1;
  if (!host_prompt_panel_hit_pane(h, lx, ly, &g, &urow, NULL))
    return -1;
  if (host_code_prompt_enter_geom(h, &g, &mg) &&
      (host_prompt_meta_enter_hit(&mg, h, lx, ly) ||
       host_prompt_meta_model_hit(&mg, h, lx, ly)))
    return 1;
  if (g.input_rows > 0 && ly * (h->scale > 0 ? h->scale : 1) >= g.input_y0 &&
      ly * (h->scale > 0 ? h->scale : 1) < g.input_y1 &&
      lx * (h->scale > 0 ? h->scale : 1) >= g.input_x0 &&
      lx * (h->scale > 0 ? h->scale : 1) < g.input_x1)
    return 2;
  if (urow >= 0 && g.under_rows > 0) {
    if (g.under_kind == 3) {
      if (urow < g.under_visible &&
          g.under_top + urow >= 0 && g.under_top + urow < g.under_count)
        return 1;
      return 0;
    }
    if (g.under_kind == 2) {
      if (urow == 0)
        return 0;
      if (g.under_visible > 0 && urow - 1 < g.under_visible &&
          g.under_top + (urow - 1) >= 0 &&
          g.under_top + (urow - 1) < g.under_count)
        return 1;
      return 0;
    }
    if (g.under_kind == 1) {
      int ridx = -1;

      if (urow < g.under_visible &&
          g.under_top + urow >= 0 && g.under_top + urow < g.under_count)
        return 1;
      if (host_prompt_panel_recent_hit(&g, urow, &ridx))
        return 1;
    }
  }
  return 0;
}


int host_prompt_panel_pointer_click(Host *h, double lx, double ly) {
  HostPromptPanelGeom g;
  int s;
  int bx, by;
  int urow = -1;
  int line_h;
  int prow;
  const char *kind;
  const ServicePane *hit_pane = NULL;

  if (!host_prompt_panel_kind(h))
    return 0;
  kind = h->host_prompt_kind;
  s = h->scale > 0 ? h->scale : 1;
  if (!host_prompt_panel_hit_pane(h, lx, ly, &g, &urow, &hit_pane)) {
    if (h->svc) {
      const ServiceView *sv = service_client_view(h->svc);
      int bx = (int)floor(lx * (double)s);
      int by = (int)floor(ly * (double)s);
      int i;
      int in_owner = 0;
      int in_pane = 0;

      if (sv) {
        for (i = 0; i < sv->n_panes; i++) {
          const ServicePane *p = &sv->panes[i];
          int px0, px1, py0, py1;

          px0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          px1 = h->margin_px +
                (int)llround((double)(p->x + p->cols) * h->cell_w);
          py0 = h->content_top + p->y * h->line_h;
          py1 = h->content_top + (p->y + p->rows) * h->line_h;
          if (bx >= px0 && bx < px1 && by >= py0 && by < py1) {
            in_pane = 1;
            if (host_prompt_on_pane(h, p))
              in_owner = 1;
          }
        }
      }
      if (in_owner) {
        host_prompt_pointer_log(kind, "noop", -1, -1, 0, "outside");
        return 1;
      }
      if (!in_pane && host_prompt_focused(h)) {
        host_prompt_pointer_log(kind, "noop", -1, -1, 0, "outside");
        return 0;
      }
      return 0;
    }
    host_prompt_pointer_log(kind, "noop", -1, -1, 0, "outside");
    return 1;
  }
  if (h->svc && hit_pane && hit_pane->id && hit_pane->id[0]) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *ap = v ? service_active_pane(v) : NULL;

    if (ap != hit_pane) {
      char eid[128];
      char fields[256];

      if (json_escape_string(hit_pane->id, eid, sizeof(eid)) == 0) {
        snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", eid);
        (void)host_send_window_request(h, "focus", fields);
      }
    }
  }
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  line_h = g.line_h > 0 ? g.line_h : 1;
  prow = (by - g.y0) / line_h;
  {
    HostPromptMetaGeom mg;

    if (host_code_prompt_enter_geom(h, &g, &mg)) {
      if (host_prompt_meta_enter_hit(&mg, h, lx, ly)) {
        host_prompt_pointer_log(kind, "activate", prow, -1, 0, "enter");
        (void)host_prompt_submit(h);
        h->redraw_needed = 1;
        return 1;
      }
      if (host_prompt_meta_model_hit(&mg, h, lx, ly)) {
        host_prompt_pointer_log(kind, "activate", prow, -1, 0, "model");
        (void)host_prompt_open_model_picker(h, "prompt", 1);
        h->redraw_needed = 1;
        return 1;
      }
    }
  }
  if (g.input_rows > 0 && by >= g.input_y0 && by < g.input_y1 &&
      bx >= g.input_x0 && bx < g.input_x1) {
    char copy[sizeof(h->host_prompt_text)];
    double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
    int row = (by - g.input_y0) / line_h;
    int target_line = g.input_scroll_line + row;
    int raw = (int)floor(((double)bx - (double)g.input_text_x0) / cw);
    size_t len;
    size_t line_start;
    size_t line_end;
    size_t off;

    snprintf(copy, sizeof(copy), "%s", h->host_prompt_text);
    len = strlen(copy);
    if (raw < 0)
      raw = 0;
    if (target_line < 0)
      target_line = 0;
    host_prompt_visual_row_bounds(copy, len, g.input_cols, target_line,
                                  &line_start, &line_end);
    off = host_prompt_panel_click_offset(copy, len, line_start, line_end, raw);
    host_prompt_set_text(h, copy, off);
    host_prompt_log(h, "edit");
    printf("info prompt_pointer kind=%s action=cursor source=pointer "
           "row=%d index=%zu count=%d reason=input col=%d scroll_col=%d\n",
           kind, prow, off, (int)strlen(copy), raw, g.scroll_col);
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (urow >= 0 && g.under_rows > 0) {
    if (g.under_kind == 3) {
      if (urow < g.under_visible) {
        int idx = g.under_top + urow;

        if (idx >= 0 && idx < g.under_count) {
          host_prompt_pointer_log(kind, "activate", prow, idx,
                                  g.under_count, "row");
          (void)host_man_pick_activate(h, idx, "pointer");
          h->redraw_needed = 1;
          return 1;
        }
      }
      host_prompt_pointer_log(kind, "noop", prow, -1, g.under_count,
                              "blank");
      h->redraw_needed = 1;
      return 1;
    }
    if (g.under_kind == 2) {
      if (urow == 0) {
        host_prompt_pointer_log(kind, "noop", prow, -1, g.under_count,
                                "mounts_header");
        h->redraw_needed = 1;
        return 1;
      }
      if (g.under_visible > 0 && urow - 1 < g.under_visible) {
        int idx = g.under_top + (urow - 1);

        if (idx >= 0 && idx < g.under_count) {
          host_prompt_pointer_log(kind, "activate", prow, idx,
                                  g.under_count, "row");
          host_prompt_code_mounts_focus(h, 1, "pointer");
          host_prompt_code_mounts_toggle(h, idx, "pointer");
          h->redraw_needed = 1;
          return 1;
        }
      }
      host_prompt_pointer_log(kind, "noop", prow, -1, g.under_count,
                              "blank");
      h->redraw_needed = 1;
      return 1;
    }
    if (g.under_kind == 1) {
      int ridx = -1;

      if (urow < g.under_visible) {
        int idx = g.under_top + urow;

        if (idx >= 0 && idx < g.under_count) {
          host_file_prompt_pointer_activate(h, idx, prow, g.under_count,
                                            "row");
          return 1;
        }
      }
      if (host_prompt_panel_recent_hit(&g, urow, &ridx)) {
        host_file_prompt_pointer_activate_recent(h, ridx, prow,
                                                 g.under_rec_count, "row");
        return 1;
      }
      if (urow >= g.under_rec_y && g.under_rec_shown > 0) {
        host_prompt_pointer_log(kind, "noop", prow, -1, g.under_rec_count,
                                "recent");
        h->redraw_needed = 1;
        return 1;
      }
      if (g.under_count <= 0 && g.under_rec_count <= 0)
        host_prompt_pointer_log(kind, "noop", prow, -1, 0, "empty");
      else
        host_prompt_pointer_log(kind, "noop", prow, -1, g.under_count,
                                "blank");
      h->redraw_needed = 1;
      return 1;
    }
  }
  host_prompt_pointer_log(kind, "noop", prow, -1, 0,
                          g.header_rows > 0 && prow == 0 ? "header"
                                                         : "blank");
  h->redraw_needed = 1;
  return 1;
}


int host_prompt_panel_hover_command(const Host *h, double lx, double ly,
                                    char *out, size_t cap) {
  HostPromptPanelGeom g;
  HostPromptMetaGeom mg;
  int urow = -1;
  int ph;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0 || !host_prompt_panel_kind(h))
    return -1;
  ph = host_prompt_panel_cursor_hit((Host *)h, lx, ly);
  if (ph < 0)
    return -1;
  if (ph != 1)
    return 0;
  if (!host_prompt_panel_hit_pane((Host *)h, lx, ly, &g, &urow, NULL))
    return -1;
  if (host_code_prompt_enter_geom(h, &g, &mg)) {
    if (host_prompt_meta_enter_hit(&mg, h, lx, ly)) {
      snprintf(out, cap, "%s", "ok");
      return 1;
    }
    if (host_prompt_meta_model_hit(&mg, h, lx, ly)) {
      snprintf(out, cap, "%s", "set code model");
      return 1;
    }
  }
  if (urow >= 0 && g.under_rows > 0) {
    if (g.under_kind == 3 && urow < g.under_visible &&
        g.under_top + urow >= 0 &&
        g.under_top + urow < g.under_count) {
      snprintf(out, cap, "%s", "select");
      return 1;
    }
    else if (g.under_kind == 2 && urow > 0 && g.under_visible > 0 &&
        urow - 1 < g.under_visible) {
      int idx = g.under_top + (urow - 1);

      if (idx >= 0 && idx < g.under_count) {
        snprintf(out, cap, "%s", "toggle mount");
        return 1;
      }
    }
    else if (g.under_kind == 1) {
      int ridx = -1;

      if (urow < g.under_visible) {
        int idx = g.under_top + urow;

        if (idx >= 0 && idx < g.under_count) {
          snprintf(out, cap, "%s", "select");
          return 1;
        }
      }
      if (host_prompt_panel_recent_hit(&g, urow, &ridx)) {
        snprintf(out, cap, "%s", "select");
        return 1;
      }
    }
  }
  return 0;
}

int host_prompt_overlay_hover_command(const Host *h, double lx, double ly,
                                      char *out, size_t cap) {
  HostPromptOverlayHit hit;
  const char *kind;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0)
    return -1;
  if (!host_prompt_overlay_hit_at((Host *)h, lx, ly, &hit))
    return -1;
  if (!hit.clickable)
    return 0;
  kind = hit.kind ? hit.kind : "";
  if (strcmp(kind, "code-agent-picker") == 0)
    snprintf(out, cap, "%s", "set code agent");
  else if (strcmp(kind, "code-model-picker") == 0)
    snprintf(out, cap, "%s", "set code model");
  else if (strcmp(kind, "code-new") == 0)
    snprintf(out, cap, "%s", "toggle mount");
  else
    snprintf(out, cap, "%s", "select");
  return out[0] ? 1 : 0;
}

int host_prompt_overlay_pointer_click(Host *h, double lx, double ly) {
  HostPromptOverlayHit hit;
  const char *kind;
  int idx;

  if (!host_prompt_focused(h) ||
      !host_prompt_overlay_hit_at(h, lx, ly, &hit))
    return 0;
  kind = hit.kind;
  if (!hit.clickable) {
    host_prompt_pointer_log(kind, "noop", hit.row, hit.index, hit.count,
                            hit.reason);
    h->redraw_needed = 1;
    return 1;
  }
  idx = hit.index;
  if (strcmp(kind, "code-new") == 0) {
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    host_prompt_code_mounts_focus(h, 1, "pointer");
    host_prompt_code_mounts_toggle(h, idx, "pointer");
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "code-agent-picker") == 0 ||
      strcmp(kind, "code-model-picker") == 0) {
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    h->code_picker_selection = idx;
    host_code_picker_ensure_visible(h);
    (void)host_code_picker_submit(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "goto-picker") == 0) {
    int was = host_goto_picker_selected(h);

    if (idx == was) {
      host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                              hit.reason);
      host_goto_picker_activate(h, "pointer");
    }
    else {
      host_prompt_pointer_log(kind, "select", hit.row, idx, hit.count,
                              hit.reason);
      host_goto_picker_select(h, idx + 1, NULL, "pointer");
    }
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "search-results") == 0) {
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    host_search_select_index(h, idx, "pointer");
    (void)host_search_open_selected(h, "pointer");
    return 1;
  }
  if (strcmp(kind, "workspace-symbol") == 0) {
    int was = h->wsym.selection;

    if (idx == was) {
      host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                              hit.reason);
      (void)host_workspace_symbol_activate(h, "pointer", 0);
    }
    else {
      host_prompt_pointer_log(kind, "select", hit.row, idx, hit.count,
                              hit.reason);
      host_workspace_symbol_select_index(h, idx, NULL, "pointer");
    }
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "references-list") == 0) {
    int was = h->refs.selection;

    if (idx == was) {
      host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                              hit.reason);
      (void)host_references_activate(h, "pointer", 0);
    }
    else {
      host_prompt_pointer_log(kind, "select", hit.row, idx, hit.count,
                              hit.reason);
      host_references_select_index(h, idx, NULL, "pointer");
    }
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "session-picker") == 0) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    const char *target = "";

    if (v && idx >= 0 && idx < v->n_sessions) {
      const ServiceSession *sess = &v->sessions[idx];

      if (sess->id && sess->id[0])
        target = sess->id;
      else if (sess->title && sess->title[0])
        target = sess->title;
    }
    if (!target[0]) {
      host_prompt_pointer_log(kind, "noop", hit.row, idx, hit.count,
                              "no_target");
      return 1;
    }
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    host_prompt_set_text(h, target, strlen(target));
    (void)host_prompt_submit(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "open-recent") == 0) {
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    h->host_prompt_recent_selection = idx;
    (void)host_prompt_submit(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (hit.is_recent &&
      (strcmp(kind, "open-file") == 0 || strcmp(kind, "open-dir") == 0)) {
    host_file_prompt_pointer_activate_recent(h, idx, hit.row, hit.count,
                                             hit.reason);
    return 1;
  }
  {
    char rel[2048];
    char buf[2048];
    int cand_is_dir = 0;

    if (!host_file_prompt_selected_rel(h, idx, rel, sizeof(rel),
                                       &cand_is_dir)) {
      host_prompt_pointer_log(kind, "noop", hit.row, idx, hit.count,
                              "invalid_selection");
      h->redraw_needed = 1;
      return 1;
    }
    host_prompt_pointer_log(kind, "activate", hit.row, idx, hit.count,
                            hit.reason);
    if (strcmp(kind, "open-file") == 0 && cand_is_dir) {
      host_file_prompt_descend_selected(h, idx);
      h->redraw_needed = 1;
      return 1;
    }
    if (!h->host_prompt_cycle_active)
      snprintf(h->host_prompt_cycle_lead, sizeof(h->host_prompt_cycle_lead),
               "%s", h->host_prompt_suggest_lead);
    h->host_prompt_cycle_active = 1;
    h->host_prompt_cycle_index = idx;
    h->host_prompt_suggest_selected = idx;
    host_text_concat_n(buf, sizeof(buf), h->host_prompt_cycle_lead,
                       h->host_prompt_suggest[idx],
                       strlen(h->host_prompt_suggest[idx]));
    host_file_prompt_set_text(h, buf);
    host_file_completion_log(h, "select", "pointer");
    (void)host_prompt_submit(h);
    h->redraw_needed = 1;
    return 1;
  }
}


static void host_file_prompt_reset(Host *h) {
  h->host_prompt_suggest_count = 0;
  h->host_prompt_suggest_selected = -1;
  h->host_prompt_suggest_lead[0] = '\0';
  h->host_prompt_suggest_dir[0] = '\0';
  h->host_prompt_suggest_partial[0] = '\0';
  h->host_prompt_cycle_lead[0] = '\0';
  h->host_prompt_cycle_active = 0;
  h->host_prompt_cycle_index = -1;
  h->host_prompt_recent_cursor = -1;
  h->host_prompt_recent_selection = -1;
}


static void host_prompt_mounts_reset(Host *h) {
  if (!h)
    return;
  h->host_prompt_mounts_active = 0;
  h->host_prompt_mounts_initial_prompt = 0;
  h->host_prompt_mounts_focus = 0;
  h->host_prompt_mounts_count = 0;
  h->host_prompt_mounts_cursor = 0;
  h->host_prompt_mounts_scroll = 0;
  h->host_prompt_mounts_truncated = 0;
  h->host_prompt_mounts_render_key[0] = '\0';
}

void host_prompt_cleanup(Host *h) {
  if (!h)
    return;
  if (h->prompt_editor) {
    slice_free(h->prompt_editor);
    h->prompt_editor = NULL;
  }
  h->host_prompt_quote_pending = 0;
  h->host_prompt_quote_universal_arg = 0;
  h->host_prompt_scroll_line = 0;
  h->host_prompt_page_goal_col = 0;
  h->host_prompt_page_goal_valid = 0;
}


void host_prompt_parked_free(Host *h) {
  if (!h)
    return;
  free(h->host_prompt_parked);
  h->host_prompt_parked = NULL;
  h->host_prompt_parked_count = 0;
}

static void host_prompt_reset(Host *h) {
  host_prompt_cleanup(h);
  h->host_prompt_active = 0;
  h->host_prompt_kind[0] = '\0';
  h->code_prompt_meta_key[0] = '\0';
  h->host_prompt_target[0] = '\0';
  h->options_edit_scope[0] = '\0';
  h->host_prompt_view[0] = '\0';
  h->host_prompt_target_view[0] = '\0';
  h->host_prompt_pane[0] = '\0';
  h->host_prompt_owner[0] = '\0';
  h->host_prompt_owner_core = 0;
  h->host_code_remove_view[0] = '\0';
  h->host_code_remove_row_id[0] = '\0';
  h->host_code_remove_row = 0;
  h->host_prompt_session[0] = '\0';
  h->host_prompt_dir[0] = '\0';
  h->host_prompt_text[0] = '\0';
  h->host_prompt_placeholder[0] = '\0';
  h->host_prompt_cursor = 0;
  h->host_prompt_scroll_line = 0;
  h->host_prompt_page_goal_col = 0;
  h->host_prompt_page_goal_valid = 0;
  h->host_prompt_universal_arg = 0;
  h->host_prompt_history_index = -1;
  h->proc_filter_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  h->host_prompt_dir_marks = 0;
  h->host_prompt_confirm_selection = 0;
  h->host_prompt_confirm_hover = -1;
  h->host_prompt_confirm_log_key[0] = '\0';
  h->host_prompt_band_log_key[0] = '\0';
  h->host_prompt_panel_log_key[0] = '\0';
  h->host_save_as_path[0] = '\0';
  h->host_describe_capture[0] = '\0';
  h->code_agent_count = 0;
  h->code_model_count = 0;
  h->code_provider_count = 0;
  h->code_picker_stage = 0;
  h->code_picker_code_new = 0;
  snprintf(h->code_picker_save_scope, sizeof(h->code_picker_save_scope), "%s",
           "");
  h->code_picker_selection = 0;
  h->code_picker_scroll = 0;
  h->code_picker_model_index = -1;
  h->code_picker_provider[0] = '\0';
  h->code_picker_session[0] = '\0';
  h->code_picker_view[0] = '\0';
  h->code_picker_query_session[0] = '\0';
  h->code_picker_query_view[0] = '\0';
  h->code_picker_current_agent[0] = '\0';
  h->code_picker_current_model[0] = '\0';
  h->code_picker_current_provider[0] = '\0';
  h->code_picker_current_variant[0] = '\0';
  h->code_picker_return_prompt = 0;
  h->code_picker_return_kind[0] = '\0';
  h->code_picker_return_target[0] = '\0';
  h->code_picker_return_view[0] = '\0';
  h->code_picker_return_session[0] = '\0';
  h->code_picker_return_text[0] = '\0';
  h->code_picker_return_cursor = 0;
  host_prompt_mounts_reset(h);
  host_file_prompt_reset(h);
  host_execute_selection_reset(h);
  host_question_clear(&h->host_prompt_question);
  host_quit_state_reset(h);
}


static int host_prompt_is_command_prompt(const Host *h) {
  return h && (strcmp(h->host_prompt_kind, "shell") == 0 ||
               strcmp(h->host_prompt_kind, "compile") == 0 ||
               strcmp(h->host_prompt_kind, "vc-log-search") == 0 ||
               strcmp(h->host_prompt_kind, "apt-search") == 0 ||
               strcmp(h->host_prompt_kind, "man-query") == 0 ||
               strcmp(h->host_prompt_kind, "vc-commit") == 0);
}


static int host_prompt_is_code_kind(const Host *h) {
  return h && (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
               strcmp(h->host_prompt_kind, "code-steer") == 0 ||
               strcmp(h->host_prompt_kind, "code-new") == 0);
}


static int host_prompt_is_code_input_kind(const char *kind) {
  return kind && (strcmp(kind, "code-prompt") == 0 ||
                  strcmp(kind, "code-steer") == 0);
}


static int host_prompt_new_kind_parks_code(const char *kind) {
  if (!kind || !kind[0] || host_prompt_is_code_input_kind(kind))
    return 0;
  /* Pickers/new-session/code-session prompts manage their own return/draft
   * behavior; every other transient prompt or view overlay parks a Code
   * prompt underneath it and restores it when cancelled. */
  if (strcmp(kind, "code-new") == 0 ||
      strcmp(kind, "code-model-picker") == 0 ||
      strcmp(kind, "code-agent-picker") == 0)
    return 0;
  return 1;
}

static int host_code_prompt_draft_kind(const char *kind) {
  return kind && (strcmp(kind, "code-prompt") == 0 ||
                  strcmp(kind, "code-steer") == 0);
}

static void host_code_prompt_draft_key(const char *kind, const char *session,
                                       char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  snprintf(out, cap, "%s|%s", kind ? kind : "",
           session ? session : "");
}

static int host_code_prompt_draft_index(const Host *h, const char *kind,
                                        const char *session) {
  char key[HOST_CODE_PROMPT_DRAFT_KEY_CAP];
  int i;

  if (!h || !kind || !session || !session[0])
    return -1;
  host_code_prompt_draft_key(kind, session, key, sizeof(key));
  for (i = 0; i < h->host_code_prompt_draft_count; i++) {
    if (strcmp(h->host_code_prompt_draft_sessions[i], key) == 0)
      return i;
  }
  return -1;
}

static const char *host_code_prompt_draft_get(const Host *h,
                                              const char *kind,
                                              const char *session) {
  int idx = host_code_prompt_draft_index(h, kind, session);

  if (idx < 0)
    return NULL;
  return h->host_code_prompt_drafts[idx];
}

static void host_code_prompt_draft_remove(Host *h, const char *kind,
                                          const char *session) {
  int idx;
  int i;

  if (!h)
    return;
  idx = host_code_prompt_draft_index(h, kind, session);
  if (idx < 0)
    return;
  for (i = idx; i + 1 < h->host_code_prompt_draft_count; i++) {
    snprintf(h->host_code_prompt_draft_sessions[i],
             sizeof(h->host_code_prompt_draft_sessions[i]), "%s",
             h->host_code_prompt_draft_sessions[i + 1]);
    snprintf(h->host_code_prompt_drafts[i],
             sizeof(h->host_code_prompt_drafts[i]), "%s",
             h->host_code_prompt_drafts[i + 1]);
  }
  h->host_code_prompt_draft_count--;
  h->host_code_prompt_draft_sessions[h->host_code_prompt_draft_count][0] =
      '\0';
  h->host_code_prompt_drafts[h->host_code_prompt_draft_count][0] = '\0';
}

static void host_code_prompt_draft_store(Host *h, const char *kind,
                                         const char *session,
                                         const char *text) {
  char key[HOST_CODE_PROMPT_DRAFT_KEY_CAP];
  int i;

  if (!h || !kind || !session || !session[0])
    return;
  host_code_prompt_draft_remove(h, kind, session);
  if (!text || !text[0])
    return;
  if (h->host_code_prompt_draft_count >= HOST_CODE_PROMPT_DRAFT_MAX)
    h->host_code_prompt_draft_count = HOST_CODE_PROMPT_DRAFT_MAX - 1;
  for (i = h->host_code_prompt_draft_count; i > 0; i--) {
    snprintf(h->host_code_prompt_draft_sessions[i],
             sizeof(h->host_code_prompt_draft_sessions[i]), "%s",
             h->host_code_prompt_draft_sessions[i - 1]);
    snprintf(h->host_code_prompt_drafts[i],
             sizeof(h->host_code_prompt_drafts[i]), "%s",
             h->host_code_prompt_drafts[i - 1]);
  }
  host_code_prompt_draft_key(kind, session, key, sizeof(key));
  snprintf(h->host_code_prompt_draft_sessions[0],
           sizeof(h->host_code_prompt_draft_sessions[0]), "%s", key);
  snprintf(h->host_code_prompt_drafts[0],
           sizeof(h->host_code_prompt_drafts[0]), "%s", text);
  h->host_code_prompt_draft_count++;
}


static int host_prompt_is_dir_history_kind(const Host *h) {
  return h && (strcmp(h->host_prompt_kind, "dir-link") == 0 ||
               strcmp(h->host_prompt_kind, "dir-rename") == 0 ||
               strcmp(h->host_prompt_kind, "dir-copy") == 0);
}


static char (*host_prompt_history_table(Host *h, int *count))[2048] {
  if (strcmp(h->host_prompt_kind, "compile") == 0) {
    *count = h->host_compile_history_count;
    return h->host_compile_history;
  }
  if (strcmp(h->host_prompt_kind, "vc-log-search") == 0) {
    *count = h->host_vc_log_history_count;
    return h->host_vc_log_history;
  }
  if (strcmp(h->host_prompt_kind, "apt-search") == 0) {
    *count = h->host_apt_history_count;
    return h->host_apt_history;
  }
  if (strcmp(h->host_prompt_kind, "man-query") == 0) {
    *count = h->host_man_history_count;
    return h->host_man_history;
  }
  if (strcmp(h->host_prompt_kind, "vc-commit") == 0) {
    *count = h->host_vc_commit_history_count;
    return h->host_vc_commit_history;
  }
  if (host_prompt_is_dir_history_kind(h)) {
    *count = h->host_dir_history_count;
    return h->host_dir_history;
  }
  *count = h->host_shell_history_count;
  return h->host_shell_history;
}


void host_prompt_history_add(Host *h, const char *command) {
  char (*hist)[2048];
  int *count;
  int i;

  if (!command || !command[0])
    return;
  if (strcmp(h->host_prompt_kind, "compile") == 0) {
    hist = h->host_compile_history;
    count = &h->host_compile_history_count;
  }
  else if (strcmp(h->host_prompt_kind, "vc-log-search") == 0) {
    hist = h->host_vc_log_history;
    count = &h->host_vc_log_history_count;
  }
  else if (strcmp(h->host_prompt_kind, "apt-search") == 0) {
    hist = h->host_apt_history;
    count = &h->host_apt_history_count;
  }
  else if (strcmp(h->host_prompt_kind, "man-query") == 0) {
    hist = h->host_man_history;
    count = &h->host_man_history_count;
  }
  else if (strcmp(h->host_prompt_kind, "vc-commit") == 0) {
    hist = h->host_vc_commit_history;
    count = &h->host_vc_commit_history_count;
  }
  else if (host_prompt_is_dir_history_kind(h)) {
    hist = h->host_dir_history;
    count = &h->host_dir_history_count;
  }
  else {
    hist = h->host_shell_history;
    count = &h->host_shell_history_count;
  }
  if (*count > 0 && strcmp(hist[0], command) == 0)
    return;
  if (*count < 32)
    (*count)++;
  for (i = *count - 1; i > 0; i--)
    memcpy(hist[i], hist[i - 1], sizeof(hist[i]));
  snprintf(hist[0], sizeof(hist[0]), "%s", command);
  host_prompt_history_save(h);
}


static void host_prompt_history_recall(Host *h, int dir) {
  char (*hist)[2048];
  int count;

  if (!host_prompt_is_command_prompt(h) &&
      !host_prompt_is_dir_history_kind(h))
    return;
  hist = host_prompt_history_table(h, &count);
  if (count <= 0)
    return;
  if (dir < 0) {
    if (h->host_prompt_history_index < 0) {
      snprintf(h->host_prompt_draft, sizeof(h->host_prompt_draft), "%s",
               h->host_prompt_text);
      h->host_prompt_history_index = 0;
    }
    else if (h->host_prompt_history_index < count - 1) {
      h->host_prompt_history_index++;
    }
    else {
      return;
    }
    host_prompt_set_text(h, hist[h->host_prompt_history_index],
                         strlen(hist[h->host_prompt_history_index]));
  }
  else {
    if (h->host_prompt_history_index < 0)
      return;
    if (h->host_prompt_history_index > 0) {
      h->host_prompt_history_index--;
      host_prompt_set_text(h, hist[h->host_prompt_history_index],
                           strlen(hist[h->host_prompt_history_index]));
    }
    else {
      h->host_prompt_history_index = -1;
      host_prompt_set_text(h, h->host_prompt_draft,
                           strlen(h->host_prompt_draft));
    }
  }
  host_prompt_log(h, "history");
  h->redraw_needed = 1;
}


/* Bred Code prompt histories are separate: the regular Code prompt/steer
 * history (`code.chat`, hist=chat) used by every code-prompt/code-steer, and
 * the New Code Session prompt history (`code`, hist=initial) used only by
 * code-new. Both are bounded (32) newest-first global lists persisted
 * outside restore/service snapshots; prompt text is never logged raw, only
 * metadata/counts. */
static char (*host_code_history_table(Host *h, int initial, int *count))
    [HOST_CODE_HISTORY_TEXT_CAP] {
  if (initial) {
    *count = h->host_code_initial_history_count;
    return h->host_code_initial_history;
  }
  *count = h->host_code_history_count;
  return h->host_code_history;
}

static int *host_code_history_count_ptr(Host *h, int initial) {
  return initial ? &h->host_code_initial_history_count
                 : &h->host_code_history_count;
}

static int *host_code_history_loaded_ptr(Host *h, int initial) {
  return initial ? &h->host_code_initial_history_loaded
                 : &h->host_code_history_loaded;
}

static int host_code_history_path(const Host *h, int initial, char *out,
                                  size_t cap) {
  const char *env;
  const char *xdg;
  const char *home;
  const char *leaf;
  int n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!h)
    return 0;
  if (initial) {
    if (h->opt.code_initial_history_file &&
        h->opt.code_initial_history_file[0]) {
      snprintf(out, cap, "%s", h->opt.code_initial_history_file);
      return out[0] ? 1 : 0;
    }
    env = getenv("TRICH_CODE_INITIAL_HISTORY_FILE");
  }
  else {
    if (h->opt.code_history_file && h->opt.code_history_file[0]) {
      snprintf(out, cap, "%s", h->opt.code_history_file);
      return out[0] ? 1 : 0;
    }
    env = getenv("TRICH_CODE_HISTORY_FILE");
  }
  if (env && env[0]) {
    snprintf(out, cap, "%s", env);
    return out[0] ? 1 : 0;
  }
  /* Scripted/headless test hosts stay isolated unless they opt into a file
   * explicitly; interactive hosts persist by default. */
  if (h->opt.script_path && h->opt.script_path[0])
    return 0;
  xdg = getenv("XDG_STATE_HOME");
  home = getenv("HOME");
  leaf = initial ? "code-initial-history" : "code-history";
  if (xdg && xdg[0] == '/')
    n = snprintf(out, cap, "%s/trich/%s", xdg, leaf);
  else if (home && home[0])
    n = snprintf(out, cap, "%s/.local/state/trich/%s", home, leaf);
  else
    return 0;
  if (n <= 0 || (size_t)n >= cap) {
    out[0] = '\0';
    return 0;
  }
  return 1;
}

static void host_code_history_mkdir_parent(const char *path) {
  char tmp[4096];
  size_t len;
  char *p;

  if (!path || !path[0])
    return;
  snprintf(tmp, sizeof(tmp), "%s", path);
  len = strlen(tmp);
  while (len > 1 && tmp[len - 1] == '/')
    tmp[--len] = '\0';
  p = strrchr(tmp, '/');
  if (!p || p == tmp)
    return;
  *p = '\0';
  for (char *q = tmp + 1; *q; q++) {
    if (*q == '/') {
      *q = '\0';
      (void)mkdir(tmp, 0700);
      *q = '/';
    }
  }
  (void)mkdir(tmp, 0700);
}

static void host_code_history_load_list(Host *h, int initial) {
  char path[4096];
  char line[HOST_CODE_HISTORY_TEXT_CAP + 256];
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int *loaded = host_code_history_loaded_ptr(h, initial);
  int *countp = host_code_history_count_ptr(h, initial);
  const char *hname = initial ? "initial" : "chat";
  FILE *f;
  int count = 0;

  if (!h || *loaded)
    return;
  *loaded = 1;
  if (!host_code_history_path(h, initial, path, sizeof(path)))
    return;
  hist = host_code_history_table(h, initial, &count);
  f = fopen(path, "r");
  if (!f) {
    printf("info host_prompt_history_file hist=%s action=load count=0 ok=0\n",
           hname);
    fflush(stdout);
    return;
  }
  while (count < HOST_CODE_HISTORY_MAX && fgets(line, sizeof(line), f)) {
    size_t len = strlen(line);

    while (len > 0 && (line[len - 1] == '\n' || line[len - 1] == '\r'))
      line[--len] = '\0';
    if (len == 0)
      continue;
    if (len >= HOST_CODE_HISTORY_TEXT_CAP - 1) {
      int ch;

      while ((ch = fgetc(f)) != EOF && ch != '\n')
        ;
      continue;
    }
    snprintf(hist[count], HOST_CODE_HISTORY_TEXT_CAP, "%s", line);
    count++;
  }
  fclose(f);
  *countp = count;
  printf("info host_prompt_history_file hist=%s action=load count=%d ok=1\n",
         hname, count);
  fflush(stdout);
}

void host_code_history_load(Host *h) {
  if (!h)
    return;
  host_code_history_load_list(h, 0);
  host_code_history_load_list(h, 1);
}

static void host_code_history_save(Host *h, int initial) {
  char path[4096];
  char tmp[4200];
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int count;
  const char *hname = initial ? "initial" : "chat";
  FILE *f;
  int i;
  int ok = 0;

  if (!h)
    return;
  if (!host_code_history_path(h, initial, path, sizeof(path)))
    return;
  hist = host_code_history_table(h, initial, &count);
  host_code_history_mkdir_parent(path);
  snprintf(tmp, sizeof(tmp), "%s.tmp.%ld", path, (long)getpid());
  f = fopen(tmp, "w");
  if (f) {
    (void)chmod(tmp, 0600);
    ok = 1;
    for (i = 0; i < count; i++) {
      if (fputs(hist[i], f) == EOF || fputc('\n', f) == EOF) {
        ok = 0;
        break;
      }
    }
    if (fclose(f) != 0)
      ok = 0;
    if (ok) {
      if (rename(tmp, path) != 0)
        ok = 0;
    }
    if (!ok)
      (void)unlink(tmp);
  }
  printf("info host_prompt_history_file hist=%s action=save count=%d ok=%d\n",
         hname, count, ok);
  fflush(stdout);
}

/* ------------------------------------------------------------------------- */
/* Persisted prompt-history store (Bred-style per-profile hist.json)
 *
 * Bred keeps every prompt history per profile; Trich uses the dependency-free
 * JSON store decided for profile data (no SQLite/cgo dependency):
 *   {"version":1,"histories":{"<key>":["newest", ...], ...}}
 * Keys match Bred's canonical prompt names where they exist (cmd, compile,
 * dir, search files, search lines, shell, top, vc-log-search, commit). The file is
 * created 0600 atomically; text is never logged, only counts. Scripted test
 * hosts stay isolated unless --history-file / TRICH_HISTORY_FILE is explicit.
 * Legacy Code history files remain separate (see host_code_history_*). */
typedef struct {
  const char *key;
  char *data;
  int stride;
  int cap;
  int text_cap;
  int *count;
} HostHistorySlot;

typedef struct {
  char *buf;
  size_t len;
  size_t cap;
  int failed;
} HostHistoryOut;

static int host_prompt_history_store_path(const Host *h, char *out,
                                          size_t cap) {
  const char *env;
  const char *xdg;
  const char *home;
  int n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!h)
    return 0;
  if (h->opt.history_file && h->opt.history_file[0]) {
    snprintf(out, cap, "%s", h->opt.history_file);
    return out[0] ? 1 : 0;
  }
  env = getenv("TRICH_HISTORY_FILE");
  if (env && env[0]) {
    snprintf(out, cap, "%s", env);
    return out[0] ? 1 : 0;
  }
  if (h->opt.script_path && h->opt.script_path[0])
    return 0;
  xdg = getenv("XDG_STATE_HOME");
  home = getenv("HOME");
  if (xdg && xdg[0] == '/')
    n = snprintf(out, cap, "%s/trich/history.json", xdg);
  else if (home && home[0])
    n = snprintf(out, cap, "%s/.local/state/trich/history.json", home);
  else
    return 0;
  if (n <= 0 || (size_t)n >= cap) {
    out[0] = '\0';
    return 0;
  }
  return 1;
}

static int host_prompt_history_slots(Host *h, HostHistorySlot *slots,
                                     int max) {
  int n = 0;

  if (!h || !slots || max < 11)
    return 0;
  slots[n].key = "cmd";
  slots[n].data = &h->host_execute_history[0][0];
  slots[n].stride = (int)sizeof(h->host_execute_history[0]);
  slots[n].cap = 64;
  slots[n].text_cap = (int)sizeof(h->host_execute_history[0]);
  slots[n].count = &h->host_execute_history_count;
  n++;
  slots[n].key = "compile";
  slots[n].data = &h->host_compile_history[0][0];
  slots[n].stride = (int)sizeof(h->host_compile_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_compile_history[0]);
  slots[n].count = &h->host_compile_history_count;
  n++;
  slots[n].key = "dir";
  slots[n].data = &h->host_dir_history[0][0];
  slots[n].stride = (int)sizeof(h->host_dir_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_dir_history[0]);
  slots[n].count = &h->host_dir_history_count;
  n++;
  slots[n].key = "search files";
  slots[n].data = &h->search.hist_files[0][0];
  slots[n].stride = (int)sizeof(h->search.hist_files[0]);
  slots[n].cap = HOST_SEARCH_HISTORY_MAX;
  slots[n].text_cap = (int)sizeof(h->search.hist_files[0]);
  slots[n].count = &h->search.hist_files_count;
  n++;
  slots[n].key = "search lines";
  slots[n].data = &h->search.hist_lines[0][0];
  slots[n].stride = (int)sizeof(h->search.hist_lines[0]);
  slots[n].cap = HOST_SEARCH_HISTORY_MAX;
  slots[n].text_cap = (int)sizeof(h->search.hist_lines[0]);
  slots[n].count = &h->search.hist_lines_count;
  n++;
  slots[n].key = "shell";
  slots[n].data = &h->host_shell_history[0][0];
  slots[n].stride = (int)sizeof(h->host_shell_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_shell_history[0]);
  slots[n].count = &h->host_shell_history_count;
  n++;
  slots[n].key = "top";
  slots[n].data = &h->proc_filter_history[0][0];
  slots[n].stride = (int)sizeof(h->proc_filter_history[0]);
  slots[n].cap = HOST_PROCESS_FILTER_HISTORY_MAX;
  slots[n].text_cap = (int)sizeof(h->proc_filter_history[0]);
  slots[n].count = &h->proc_filter_history_count;
  n++;
  slots[n].key = "vc-log-search";
  slots[n].data = &h->host_vc_log_history[0][0];
  slots[n].stride = (int)sizeof(h->host_vc_log_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_vc_log_history[0]);
  slots[n].count = &h->host_vc_log_history_count;
  n++;
  slots[n].key = "apt search";
  slots[n].data = &h->host_apt_history[0][0];
  slots[n].stride = (int)sizeof(h->host_apt_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_apt_history[0]);
  slots[n].count = &h->host_apt_history_count;
  n++;
  slots[n].key = "man";
  slots[n].data = &h->host_man_history[0][0];
  slots[n].stride = (int)sizeof(h->host_man_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_man_history[0]);
  slots[n].count = &h->host_man_history_count;
  n++;
  slots[n].key = "commit";
  slots[n].data = &h->host_vc_commit_history[0][0];
  slots[n].stride = (int)sizeof(h->host_vc_commit_history[0]);
  slots[n].cap = 32;
  slots[n].text_cap = (int)sizeof(h->host_vc_commit_history[0]);
  slots[n].count = &h->host_vc_commit_history_count;
  n++;
  return n;
}

static int host_history_key_eq(const char *a, const char *b) {
  size_t alen;
  size_t blen;
  size_t i;

  if (!a || !b)
    return 0;
  while (*a && isspace((unsigned char)*a))
    a++;
  alen = strlen(a);
  while (alen > 0 && isspace((unsigned char)a[alen - 1]))
    alen--;
  blen = strlen(b);
  if (alen != blen)
    return 0;
  for (i = 0; i < alen; i++)
    if (tolower((unsigned char)a[i]) != tolower((unsigned char)b[i]))
      return 0;
  return 1;
}

static int host_history_load_array(HostHistorySlot *slot, const PJson *arr) {
  int i;
  int count = 0;

  if (!slot || !arr || arr->kind != PJ_ARR)
    return 0;
  for (i = 0; i < arr->n && count < slot->cap; i++) {
    const PJson *it = arr->items[i];
    size_t len;
    char *dst;

    if (!it || it->kind != PJ_STR || !it->str || !it->str[0])
      continue;
    len = strlen(it->str);
    if (len >= (size_t)slot->text_cap)
      continue;
    dst = slot->data + (size_t)count * (size_t)slot->stride;
    memcpy(dst, it->str, len + 1);
    count++;
  }
  *slot->count = count;
  return count;
}

static void host_prompt_history_log(const char *action, int count, int ok) {
  printf("info host_prompt_history_file hist=store action=%s count=%d ok=%d\n",
         action ? action : "", count, ok);
  fflush(stdout);
}

void host_prompt_history_load(Host *h) {
  char path[4096];
  char why[160];
  HostHistorySlot slots[16];
  int nslots;
  int total = 0;
  int i;
  PJson *root;
  PJson *histories;
  PJson *prompts;

  if (!h || !host_prompt_history_store_path(h, path, sizeof(path)))
    return;
  nslots = host_prompt_history_slots(h, slots, 16);
  if (nslots <= 0)
    return;
  for (i = 0; i < nslots; i++) {
    memset(slots[i].data, 0, (size_t)slots[i].cap * (size_t)slots[i].stride);
    *slots[i].count = 0;
  }
  root = host_profile_read_json(path, why, sizeof(why));
  if (!root) {
    host_prompt_history_log("load", 0, 0);
    return;
  }
  if (root->kind != PJ_OBJ) {
    pj_free(root);
    host_prompt_history_log("load", 0, 0);
    return;
  }
  histories = pj_get(root, "histories");
  if (histories && histories->kind == PJ_OBJ) {
    for (i = 0; i < nslots; i++)
      total += host_history_load_array(&slots[i],
                                       pj_get(histories, slots[i].key));
  } else if ((prompts = pj_get(root, "prompts")) &&
             prompts->kind == PJ_ARR) {
    /* Tolerate Bred's exported prompt rows shape: newest-first rows. */
    int r;
    int s;

    for (r = 0; r < prompts->n; r++) {
      const PJson *row = prompts->items[r];
      const PJson *name;
      const PJson *text;
      size_t len;

      if (!row || row->kind != PJ_OBJ)
        continue;
      name = pj_get(row, "name");
      text = pj_get(row, "text");
      if (!name || name->kind != PJ_STR || !name->str ||
          !text || text->kind != PJ_STR || !text->str || !text->str[0])
        continue;
      for (s = 0; s < nslots; s++) {
        char *dst;

        if (!host_history_key_eq(name->str, slots[s].key))
          continue;
        if (*slots[s].count >= slots[s].cap)
          break;
        len = strlen(text->str);
        if (len >= (size_t)slots[s].text_cap)
          break;
        dst = slots[s].data +
              (size_t)*slots[s].count * (size_t)slots[s].stride;
        memcpy(dst, text->str, len + 1);
        (*slots[s].count)++;
        total++;
        break;
      }
    }
  } else {
    for (i = 0; i < nslots; i++)
      total += host_history_load_array(&slots[i],
                                       pj_get(root, slots[i].key));
  }
  pj_free(root);
  host_prompt_history_log("load", total, 1);
}

static void host_history_out_append(HostHistoryOut *o, const char *s,
                                    size_t n) {
  size_t nc;
  char *nb;

  if (!o || o->failed || !s)
    return;
  if (o->len + n + 1 > o->cap) {
    nc = o->cap ? o->cap : 4096;
    while (nc < o->len + n + 1) {
      if (nc > 4 * 1024 * 1024) {
        o->failed = 1;
        return;
      }
      nc *= 2;
    }
    nb = realloc(o->buf, nc);
    if (!nb) {
      o->failed = 1;
      return;
    }
    o->buf = nb;
    o->cap = nc;
  }
  memcpy(o->buf + o->len, s, n);
  o->len += n;
  o->buf[o->len] = '\0';
}

static void host_history_out_str(HostHistoryOut *o, const char *s) {
  size_t n;
  char *esc;
  size_t cap;

  if (!o || o->failed)
    return;
  if (!s)
    s = "";
  n = strlen(s);
  cap = n * 2 + 64;
  esc = malloc(cap);
  if (!esc) {
    o->failed = 1;
    return;
  }
  if (json_escape_string(s, esc, cap) != 0) {
    free(esc);
    o->failed = 1;
    return;
  }
  host_history_out_append(o, "\"", 1);
  host_history_out_append(o, esc, strlen(esc));
  host_history_out_append(o, "\"", 1);
  free(esc);
}

static int host_history_write_atomic(const char *path, const char *data,
                                     size_t len) {
  char tmp[4200];
  int fd;
  int ok = 0;
  size_t off = 0;

  if (!path || !path[0] || !data)
    return 0;
  host_code_history_mkdir_parent(path);
  snprintf(tmp, sizeof(tmp), "%s.tmp.%ld", path, (long)getpid());
  (void)unlink(tmp);
  fd = open(tmp, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW, 0600);
  if (fd < 0)
    return 0;
  while (off < len) {
    ssize_t n = write(fd, data + off, len - off);

    if (n < 0) {
      if (errno == EINTR)
        continue;
      break;
    }
    if (n == 0)
      break;
    off += (size_t)n;
  }
  if (off == len) {
    ok = 1;
    if (fsync(fd) != 0)
      ok = 0;
  }
  if (close(fd) != 0)
    ok = 0;
  if (ok && rename(tmp, path) != 0)
    ok = 0;
  if (!ok)
    (void)unlink(tmp);
  return ok;
}

void host_prompt_history_save(Host *h) {
  char path[4096];
  HostHistorySlot slots[16];
  HostHistoryOut out;
  int nslots;
  int total = 0;
  int first = 1;
  int i;
  int j;
  int ok = 0;

  if (!h || !host_prompt_history_store_path(h, path, sizeof(path)))
    return;
  nslots = host_prompt_history_slots(h, slots, 16);
  if (nslots <= 0)
    return;
  memset(&out, 0, sizeof(out));
  host_history_out_append(&out, "{\"version\":1,\"histories\":{",
                          strlen("{\"version\":1,\"histories\":{"));
  for (i = 0; i < nslots; i++) {
    int count = *slots[i].count;

    if (count < 0)
      count = 0;
    if (count > slots[i].cap)
      count = slots[i].cap;
    total += count;
    if (!first)
      host_history_out_append(&out, ",", 1);
    first = 0;
    host_history_out_str(&out, slots[i].key);
    host_history_out_append(&out, ":[", 2);
    for (j = 0; j < count; j++) {
      const char *item = slots[i].data +
                         (size_t)j * (size_t)slots[i].stride;

      if (j > 0)
        host_history_out_append(&out, ",", 1);
      host_history_out_str(&out, item);
    }
    host_history_out_append(&out, "]", 1);
  }
  host_history_out_append(&out, "}}\n", 3);
  if (!out.failed && out.len > 0)
    ok = host_history_write_atomic(path, out.buf, out.len);
  free(out.buf);
  host_prompt_history_log("save", total, ok);
}

static void host_code_history_log(Host *h, const char *action,
                                  int index, int count, int initial) {
  char session[200];
  char kindbuf[64];

  log_escape_text(h->host_prompt_session, session, sizeof(session));
  log_escape_text(h->host_prompt_kind, kindbuf, sizeof(kindbuf));
  printf("info host_prompt_history kind=%s hist=%s action=%s session=%s "
         "index=%d count=%d\n", kindbuf, initial ? "initial" : "chat",
         action ? action : "", session, index, count);
  fflush(stdout);
}

static void host_code_history_add(Host *h, const char *text, int initial) {
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int *countp;
  int count;
  int i;

  if (!host_prompt_is_code_kind(h) || !text || !text[0])
    return;
  hist = host_code_history_table(h, initial, &count);
  countp = host_code_history_count_ptr(h, initial);
  if (count > 0 && strcmp(hist[0], text) == 0) {
    host_code_history_log(h, "duplicate", 0, count, initial);
    return;
  }
  if (count < HOST_CODE_HISTORY_MAX)
    count++;
  for (i = count - 1; i > 0; i--)
    memcpy(hist[i], hist[i - 1], sizeof(hist[i]));
  snprintf(hist[0], sizeof(hist[0]), "%s", text);
  *countp = count;
  host_code_history_log(h, "add", 0, count, initial);
  host_code_history_save(h, initial);
}

static void host_code_history_recall(Host *h, int dir) {
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int initial;
  int count;

  if (!host_prompt_is_code_kind(h))
    return;
  initial = strcmp(h->host_prompt_kind, "code-new") == 0;
  hist = host_code_history_table(h, initial, &count);
  if (count <= 0) {
    host_code_history_log(h, dir < 0 ? "prev_empty" : "next_empty", -1, 0,
                          initial);
    return;
  }
  if (dir < 0) {
    if (h->host_prompt_history_index < 0) {
      snprintf(h->host_prompt_draft, sizeof(h->host_prompt_draft), "%s",
               h->host_prompt_text);
      h->host_prompt_history_index = 0;
    }
    else if (h->host_prompt_history_index < count - 1) {
      h->host_prompt_history_index++;
    }
    else {
      return;
    }
    host_prompt_set_text(h, hist[h->host_prompt_history_index],
                         strlen(hist[h->host_prompt_history_index]));
  }
  else {
    if (h->host_prompt_history_index < 0)
      return;
    if (h->host_prompt_history_index > 0) {
      h->host_prompt_history_index--;
      host_prompt_set_text(h, hist[h->host_prompt_history_index],
                           strlen(hist[h->host_prompt_history_index]));
    }
    else {
      h->host_prompt_history_index = -1;
      host_prompt_set_text(h, h->host_prompt_draft,
                           strlen(h->host_prompt_draft));
    }
  }
  host_prompt_log(h, "history");
  host_code_history_log(h, dir < 0 ? "prev" : "next",
                        h->host_prompt_history_index, count, initial);
  h->redraw_needed = 1;
}


/* Todo 159: Bred U.urlAt/Prompt.file atPoint detection and file URL -> local
 * path conversion for C-u open-file (single C-u, universal arg == 4). */
typedef struct {
  int found;
  int placeholder;
  char protocol[32];
  char path[2048];
  char reason[32];
} HostOpenAtPoint;

static size_t host_open_cp_advance(const char *s, size_t len, size_t pos) {
  if (pos >= len)
    return len;
  pos++;
  while (pos < len && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos++;
  return pos;
}

static size_t host_open_pos_for_cp(const char *s, size_t len, int steps) {
  size_t pos = 0;
  int n = 0;

  while (pos < len && n < steps) {
    pos = host_open_cp_advance(s, len, pos);
    n++;
  }
  return pos;
}

/* Bred stripAnsi: /\x1B\[[0-?9;]*[mK]/g (SGR and erase-line sequences). */
static void host_open_strip_ansi(const char *in, size_t inlen, char *out,
                                 size_t cap) {
  size_t i = 0;
  size_t o = 0;

  if (!out || cap == 0)
    return;
  while (i < inlen && o + 1 < cap) {
    if ((unsigned char)in[i] == 0x1b && i + 1 < inlen && in[i + 1] == '[') {
      size_t j = i + 2;

      while (j < inlen) {
        unsigned char c = (unsigned char)in[j];

        if ((c >= '0' && c <= '?') || c == ';') {
          j++;
          continue;
        }
        break;
      }
      if (j < inlen && (in[j] == 'm' || in[j] == 'K')) {
        i = j + 1;
        continue;
      }
    }
    out[o++] = in[i++];
  }
  out[o] = '\0';
}

static void host_open_home_dir(char *out, size_t cap) {
  const char *home = getenv("HOME");
  size_t len;

  if (!out || cap == 0)
    return;
  if (!home || !home[0])
    home = "/";
  snprintf(out, cap, "%s", home);
  len = strlen(out);
  if (len == 0 || out[len - 1] != '/') {
    if (len + 1 < cap) {
      out[len] = '/';
      out[len + 1] = '\0';
    }
  }
}

/* Percent-decode a file URL/local path token into a safe absolute local path.
 * Rejects NUL/control bytes, invalid UTF-8, non-absolute paths and size over
 * the bounded placeholder cap; malformed % escapes stay literal like URL
 * pathname. */
static int host_open_decode_path(const char *src, char *out, size_t cap,
                                 const char **reason) {
  size_t i = 0;
  size_t o = 0;

  if (reason)
    *reason = "invalid_path";
  if (!out || cap == 0 || !src)
    return 0;
  out[0] = '\0';
  while (src[i]) {
    unsigned char b;

    if (src[i] == '%' && src[i + 1] && src[i + 2] &&
        isxdigit((unsigned char)src[i + 1]) &&
        isxdigit((unsigned char)src[i + 2])) {
      int hi = isdigit((unsigned char)src[i + 1])
                   ? src[i + 1] - '0'
                   : (tolower((unsigned char)src[i + 1]) - 'a' + 10);
      int lo = isdigit((unsigned char)src[i + 2])
                   ? src[i + 2] - '0'
                   : (tolower((unsigned char)src[i + 2]) - 'a' + 10);

      b = (unsigned char)((hi << 4) | lo);
      i += 3;
    }
    else {
      b = (unsigned char)src[i++];
    }
    if (b == 0 || b < 0x20 || b == 0x7f) {
      out[0] = '\0';
      if (reason)
        *reason = "invalid_path";
      return 0;
    }
    if (o + 1 >= cap) {
      out[0] = '\0';
      if (reason)
        *reason = "oversized";
      return 0;
    }
    out[o++] = (char)b;
  }
  out[o] = '\0';
  if (o == 0 || out[0] != '/') {
    out[0] = '\0';
    if (reason)
      *reason = "invalid_path";
    return 0;
  }
  if (!host_text_utf8_valid(out, o)) {
    out[0] = '\0';
    if (reason)
      *reason = "invalid_utf8";
    return 0;
  }
  if (reason)
    *reason = "ok";
  return 1;
}

static void host_open_cut_query(char *path) {
  char *q = strchr(path, '?');
  char *h = strchr(path, '#');

  if (q && (!h || q < h))
    *q = '\0';
  else if (h)
    *h = '\0';
}

static void host_open_at_point_detect(Host *h, HostOpenAtPoint *r) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const char *line = NULL;
  char linebuf[8192];
  char stripped[8192];
  char token[4096];
  char rawpath[4096];
  char home[2048];
  size_t copied = 0;
  size_t cursor = 0;
  size_t pos;
  size_t toklen;
  int truncated = 0;
  int line_no;

  memset(r, 0, sizeof(*r));
  snprintf(r->reason, sizeof(r->reason), "%s", "no_url");
  if (!h || !h->svc) {
    snprintf(r->reason, sizeof(r->reason), "%s", "no_service");
    return;
  }
  v = service_client_view(h->svc);
  e = v ? service_active_entry(v) : NULL;
  if (!e || !host_entry_is_text_editable(e)) {
    snprintf(r->reason, sizeof(r->reason), "%s", "non_editable");
    return;
  }
  line_no = e->point_line < 0 ? 0 : e->point_line;
  if (e->has_buffer_text && e->text) {
    size_t len = strlen(e->text);
    size_t start = 0;
    size_t end = 0;

    line_bounds(e->text, len, line_no, &start, &end);
    copied = end - start;
    if (copied > sizeof(linebuf) - 1) {
      copied = sizeof(linebuf) - 1;
      truncated = 1;
    }
    memcpy(linebuf, e->text + start, copied);
    linebuf[copied] = '\0';
    if (e->has_point_offset && e->point_offset >= (int)start &&
        e->point_offset <= (int)end) {
      cursor = (size_t)(e->point_offset - (int)start);
      if (cursor > copied)
        cursor = copied;
    }
    else {
      cursor = host_open_pos_for_cp(linebuf, copied, e->point_col);
    }
  }
  else {
    line = service_entry_line_at(e, line_no);
    if (!line) {
      snprintf(r->reason, sizeof(r->reason), "%s", "line_unavailable");
      return;
    }
    copied = strlen(line);
    if (copied > sizeof(linebuf) - 1) {
      copied = sizeof(linebuf) - 1;
      truncated = 1;
    }
    memcpy(linebuf, line, copied);
    linebuf[copied] = '\0';
    cursor = host_open_pos_for_cp(linebuf, copied, e->point_col);
  }
  if (copied == 0) {
    snprintf(r->reason, sizeof(r->reason), "%s", "empty_line");
    return;
  }
  if (cursor < copied && linebuf[cursor] == ' ') {
    snprintf(r->reason, sizeof(r->reason), "%s", "cursor_space");
    return;
  }
  pos = cursor;
  while (pos > 0) {
    if (pos < copied && linebuf[pos] == ' ') {
      pos++;
      break;
    }
    pos--;
  }
  host_open_strip_ansi(linebuf + pos, copied - pos, stripped,
                       sizeof(stripped));
  if (!stripped[0]) {
    snprintf(r->reason, sizeof(r->reason), "%s", "empty_line");
    return;
  }
  {
    char *sp = strchr(stripped, ' ');

    toklen = sp ? (size_t)(sp - stripped) : strlen(stripped);
    if (sp)
      *sp = '\0';
  }
  if (toklen == 0) {
    snprintf(r->reason, sizeof(r->reason), "%s", "no_url");
    return;
  }
  if (toklen >= sizeof(token) || toklen >= sizeof(rawpath)) {
    /* Token likely exceeds local bounds: only URL-looking tokens count as
     * found; reject oversized safely. */
    if (stripped[0] == '/' || strncmp(stripped, "~/", 2) == 0 ||
        strncasecmp(stripped, "file:", 5) == 0) {
      r->found = 1;
      snprintf(r->protocol, sizeof(r->protocol), "%s", "file");
      snprintf(r->reason, sizeof(r->reason), "%s", "oversized");
    }
    return;
  }
  memcpy(token, stripped, toklen + 1);

  if (token[0] == '~' && token[1] == '/') {
    size_t hlen;
    size_t rlen;

    host_open_home_dir(home, sizeof(home));
    hlen = strlen(home);
    rlen = strlen(token + 2);
    if (hlen + rlen >= sizeof(rawpath)) {
      r->found = 1;
      snprintf(r->protocol, sizeof(r->protocol), "%s", "file");
      snprintf(r->reason, sizeof(r->reason), "%s", "oversized");
      return;
    }
    memcpy(rawpath, home, hlen);
    memcpy(rawpath + hlen, token + 2, rlen + 1);
    r->found = 1;
    snprintf(r->protocol, sizeof(r->protocol), "%s", "file");
    host_open_cut_query(rawpath);
    {
      const char *reason = "invalid_path";

      if (host_open_decode_path(rawpath, r->path, sizeof(r->path), &reason)) {
        r->placeholder = 1;
        snprintf(r->reason, sizeof(r->reason), "%s", "ok");
      }
      else {
        snprintf(r->reason, sizeof(r->reason), "%s",
                 reason ? reason : "invalid_path");
      }
    }
    return;
  }
  if (token[0] == '/') {
    r->found = 1;
    snprintf(r->protocol, sizeof(r->protocol), "%s", "file");
    snprintf(rawpath, sizeof(rawpath), "%s", token);
    host_open_cut_query(rawpath);
    {
      const char *reason = "invalid_path";

      if (host_open_decode_path(rawpath, r->path, sizeof(r->path), &reason)) {
        r->placeholder = 1;
        snprintf(r->reason, sizeof(r->reason), "%s", "ok");
      }
      else {
        snprintf(r->reason, sizeof(r->reason), "%s",
                 reason ? reason : "invalid_path");
      }
    }
    return;
  }
  {
    const char *colon = strchr(token, ':');
    size_t slen;
    char scheme[32];

    if (!colon || colon == token) {
      snprintf(r->reason, sizeof(r->reason), "%s", "no_url");
      return;
    }
    slen = (size_t)(colon - token);
    if (slen >= sizeof(scheme))
      slen = sizeof(scheme) - 1;
    memcpy(scheme, token, slen);
    scheme[slen] = '\0';
    if (!isalpha((unsigned char)scheme[0]) ||
        strspn(scheme + 1, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+.-") != slen - 1) {
      snprintf(r->reason, sizeof(r->reason), "%s", "no_url");
      return;
    }
    {
      size_t k;

      for (k = 0; k < slen; k++)
        scheme[k] = (char)tolower((unsigned char)scheme[k]);
    }
    if (strcmp(scheme, "file") != 0) {
      const char *rest = colon + 1;
      int is_special = strcmp(scheme, "http") == 0 ||
                       strcmp(scheme, "https") == 0 ||
                       strcmp(scheme, "ftp") == 0 ||
                       strcmp(scheme, "ws") == 0 ||
                       strcmp(scheme, "wss") == 0;

      if (!rest[0] || (is_special && !(rest[0] == '/' && rest[1] == '/' &&
                                       rest[2] != '\0'))) {
        snprintf(r->reason, sizeof(r->reason), "%s", "no_url");
        return;
      }
      r->found = 1;
      snprintf(r->protocol, sizeof(r->protocol), "%s", scheme);
      snprintf(r->reason, sizeof(r->reason), "%s", "non_file_url");
      return;
    }
    r->found = 1;
    snprintf(r->protocol, sizeof(r->protocol), "%s", "file");
    {
      const char *rest = colon + 1;
      const char *p;

      if (rest[0] == '/' && rest[1] == '/') {
        const char *auth = rest + 2;

        p = strpbrk(auth, "/?#");
        if (!p || *p != '/')
          p = "/";
      }
      else if (rest[0] == '/') {
        p = rest;
      }
      else {
        /* Node URL file:foo pathname is /foo; file: resolves at root. */
        snprintf(rawpath, sizeof(rawpath), "/%s", rest);
        p = rawpath;
      }
      if (p != rawpath)
        snprintf(rawpath, sizeof(rawpath), "%s", p);
    }
    host_open_cut_query(rawpath);
    {
      const char *reason = "invalid_path";

      if (host_open_decode_path(rawpath, r->path, sizeof(r->path), &reason)) {
        r->placeholder = 1;
        snprintf(r->reason, sizeof(r->reason), "%s", "ok");
      }
      else {
        snprintf(r->reason, sizeof(r->reason), "%s",
                 reason ? reason : "invalid_path");
      }
    }
  }
  (void)truncated;
}

int host_prompt_focused(const Host *h) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h || !h->host_prompt_active)
    return 0;
  if (h->svc) {
    if (h->host_prompt_owner_core || !h->host_prompt_owner[0])
      return 0;
    v = service_client_view(h->svc);
    if (!v || v->n_panes <= 0)
      return 0;
    p = service_active_pane(v);
    return p && p->view && strcmp(p->view, h->host_prompt_owner) == 0;
  }
  return h->host_prompt_owner_core || !h->core;
}

int host_prompt_on_pane(const Host *h, const ServicePane *p) {
  if (!h || !h->host_prompt_active || !p)
    return 0;
  if (!h->svc)
    return h->host_prompt_owner_core || !h->host_prompt_owner[0];
  if (h->host_prompt_owner_core)
    return 0;
  if (h->host_prompt_owner[0])
    return p->view && strcmp(p->view, h->host_prompt_owner) == 0;
  {
    const ServiceView *v = service_client_view(h->svc);

    return v && p == service_active_pane(v);
  }
}

int host_prompt_owned_by_view(const Host *h, const char *view) {
  if (!h || !h->host_prompt_active)
    return 0;
  if (!h->svc)
    return h->host_prompt_owner_core || !h->host_prompt_owner[0];
  if (h->host_prompt_owner_core)
    return 0;
  if (h->host_prompt_owner[0])
    return view && strcmp(view, h->host_prompt_owner) == 0;
  {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = v ? service_active_pane(v) : NULL;

    return p && p->view && view && strcmp(p->view, view) == 0;
  }
}

static int host_prompt_parked_find_index(const Host *h, const char *owner) {
  int i;

  if (!h || !owner || !owner[0])
    return -1;
  for (i = 0; i < h->host_prompt_parked_count; i++) {
    if (strcmp(h->host_prompt_parked[i].owner, owner) == 0)
      return i;
  }
  return -1;
}


static void host_prompt_parked_remove_at(Host *h, int idx) {
  int i;

  if (!h || idx < 0 || idx >= h->host_prompt_parked_count)
    return;
  if (!h->host_prompt_parked)
    return;
  for (i = idx; i + 1 < h->host_prompt_parked_count; i++)
    h->host_prompt_parked[i] = h->host_prompt_parked[i + 1];
  h->host_prompt_parked_count--;
  memset(&h->host_prompt_parked[h->host_prompt_parked_count], 0,
         sizeof(h->host_prompt_parked[h->host_prompt_parked_count]));
}


static void host_prompt_parked_remove_owner(Host *h, const char *owner) {
  int idx = host_prompt_parked_find_index(h, owner);

  if (idx >= 0)
    host_prompt_parked_remove_at(h, idx);
}


static int host_prompt_park(Host *h, const char *reason) {
  HostParkedPrompt *p;
  int idx;
  size_t len;

  if (!h || !h->host_prompt_active || h->host_prompt_restoring)
    return 0;
  if (!host_prompt_is_code_input_kind(h->host_prompt_kind) ||
      h->host_prompt_owner_core || !h->host_prompt_owner[0])
    return 0;
  (void)host_prompt_draft_sync(h, 0);
  if (!h->host_prompt_parked) {
    h->host_prompt_parked = calloc(HOST_PROMPT_PARK_MAX,
                                   sizeof(h->host_prompt_parked[0]));
    if (!h->host_prompt_parked)
      return 0;
    h->host_prompt_parked_count = 0;
  }
  idx = host_prompt_parked_find_index(h, h->host_prompt_owner);
  if (idx < 0) {
    if (h->host_prompt_parked_count >= HOST_PROMPT_PARK_MAX) {
      host_prompt_parked_remove_at(h, 0);
    }
    idx = h->host_prompt_parked_count++;
  }
  p = &h->host_prompt_parked[idx];
  memset(p, 0, sizeof(*p));
  snprintf(p->owner, sizeof(p->owner), "%s", h->host_prompt_owner);
  snprintf(p->kind, sizeof(p->kind), "%s", h->host_prompt_kind);
  snprintf(p->target, sizeof(p->target), "%s", h->host_prompt_target);
  snprintf(p->view, sizeof(p->view), "%s", h->host_prompt_view);
  snprintf(p->pane, sizeof(p->pane), "%s", h->host_prompt_pane);
  snprintf(p->session, sizeof(p->session), "%s", h->host_prompt_session);
  snprintf(p->placeholder, sizeof(p->placeholder), "%s",
           h->host_prompt_placeholder);
  snprintf(p->text, sizeof(p->text), "%s", h->host_prompt_text);
  p->cursor = h->host_prompt_cursor < strlen(p->text)
                  ? h->host_prompt_cursor : strlen(p->text);
  len = strlen(p->text);
  printf("info host_prompt_park active=0 kind=%s owner=%s session=%s "
         "cursor=%zu len=%zu reason=%s parked=%d no_mutation=1\n",
         p->kind, p->owner, p->session, p->cursor, len,
         reason ? reason : "switch", h->host_prompt_parked_count);
  fflush(stdout);
  host_prompt_reset(h);
  h->redraw_needed = 1;
  return 1;
}


static int host_prompt_restore_parked_for(Host *h, const char *owner,
                                          const char *reason) {
  HostParkedPrompt saved;
  int idx;
  int prev_restoring;
  size_t len;

  if (!h || !h->svc || !owner || !owner[0] || h->host_prompt_active)
    return 0;
  idx = host_prompt_parked_find_index(h, owner);
  if (idx < 0)
    return 0;
  saved = h->host_prompt_parked[idx];
  host_prompt_parked_remove_at(h, idx);
  prev_restoring = h->host_prompt_restoring;
  h->host_prompt_restoring = 2;
  host_prompt_open(h, saved.kind, saved.target, saved.view, saved.session,
                   saved.text);
  if (!h->host_prompt_active) {
    h->host_prompt_restoring = prev_restoring;
    return 0;
  }
  snprintf(h->host_prompt_owner, sizeof(h->host_prompt_owner), "%s",
           saved.owner);
  snprintf(h->host_prompt_pane, sizeof(h->host_prompt_pane), "%s",
           saved.pane);
  snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
           "%s", saved.placeholder);
  len = strlen(saved.text);
  host_prompt_set_text(h, saved.text,
                       saved.cursor > len ? len : saved.cursor);
  h->host_prompt_restoring = prev_restoring;
  (void)host_prompt_draft_sync(h, 0);
  printf("info host_prompt_restore active=1 kind=%s owner=%s session=%s "
         "cursor=%zu len=%zu reason=%s source=parked\n",
         h->host_prompt_kind, h->host_prompt_owner, h->host_prompt_session,
         h->host_prompt_cursor, len, reason ? reason : "focus");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


static int host_prompt_restore_parked_if_owner_focused(Host *h,
                                                       const char *owner,
                                                       const char *reason) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h || !h->svc || !owner || !owner[0] || h->host_prompt_active)
    return 0;
  if (host_prompt_parked_find_index(h, owner) < 0)
    return 0;
  v = service_client_view(h->svc);
  p = v ? service_active_pane(v) : NULL;
  if (!p || !p->view || strcmp(p->view, owner) != 0)
    return 0;
  return host_prompt_restore_parked_for(h, owner, reason);
}


void host_prompt_suspend_for_switch(Host *h, const char *reason) {
  if (!h || !h->host_prompt_active)
    return;
  if (host_prompt_park(h, reason))
    return;
  host_prompt_clear(h, "cancel");
}


void host_prompt_owner_sync(Host *h) {
  const ServiceView *v;
  const ServicePane *ap;
  const ServiceViewEntry *fe;
  const char *focused = "";
  int focused_builtin = 0;
  int i;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  for (i = h->host_prompt_parked_count - 1; i >= 0; i--) {
    const HostParkedPrompt *p = &h->host_prompt_parked[i];

    if (!p->owner[0] || !service_view_find_entry(v, p->owner)) {
      printf("info host_prompt_park_drop kind=%s owner=%s reason=owner_closed "
             "no_mutation=1\n", p->kind, p->owner);
      fflush(stdout);
      host_prompt_parked_remove_at(h, i);
    }
  }
  if (h->host_prompt_active && !h->host_prompt_owner_core &&
      h->host_prompt_owner[0] &&
      !service_view_find_entry(v, h->host_prompt_owner)) {
    printf("info host_prompt action=owner_closed kind=%s owner_present=0 "
           "no_mutation=1\n", h->host_prompt_kind);
    fflush(stdout);
    host_prompt_clear(h, "owner_closed");
  }
  ap = service_active_pane(v);
  if (ap && ap->view)
    focused = ap->view;
  if (!focused[0])
    return;
  fe = service_view_find_entry(v, focused);
  if (fe && fe->has_builtin && fe->builtin_surface &&
      fe->builtin_surface[0])
    focused_builtin = 1;
  if (h->host_prompt_active && h->host_prompt_owner[0] &&
      strcmp(h->host_prompt_owner, focused) != 0) {
    int has_target = host_prompt_parked_find_index(h, focused) >= 0;

    /* A Code prompt/steer belongs to its owner view: focusing another pane
     * must not tear it down or hide it from a still-visible owner pane. Only
     * swap the single live prompt slot when the newly focused view already
     * owns a parked prompt that needs to become active. */
    if (has_target) {
      if (host_prompt_is_code_input_kind(h->host_prompt_kind))
        (void)host_prompt_park(h, focused_builtin ? "builtin_switch"
                                                  : "focus_switch");
      else
        host_prompt_clear(h, "cancel");
    }
  }
  if (!h->host_prompt_active &&
      host_prompt_parked_find_index(h, focused) >= 0) {
    (void)host_prompt_restore_parked_for(h, focused, "focus");
  }
}

static int host_prompt_draft_kind_ok(const char *kind) {
  if (!kind)
    return 0;
  return strcmp(kind, "compile") == 0 || strcmp(kind, "shell") == 0 ||
         strcmp(kind, "open-file") == 0 || strcmp(kind, "open-dir") == 0 ||
         strcmp(kind, "save-as") == 0 || strcmp(kind, "dir-create") == 0 ||
         strcmp(kind, "dir-mkdir") == 0 || strcmp(kind, "dir-rename") == 0 ||
         strcmp(kind, "dir-copy") == 0 || strcmp(kind, "dir-filter") == 0 ||
         strcmp(kind, "dir-chmod") == 0 || strcmp(kind, "dir-link") == 0 ||
         strcmp(kind, "code-prompt") == 0 || strcmp(kind, "code-steer") == 0 ||
         strcmp(kind, "code-new") == 0 || strcmp(kind, "top-filter") == 0 ||
         strcmp(kind, "code-sessions-search") == 0 ||
         strcmp(kind, "man-query") == 0 || strcmp(kind, "apt-search") == 0 ||
         strcmp(kind, "search-query") == 0 ||
         strcmp(kind, "search-path") == 0 ||
         strcmp(kind, "vc-log-search") == 0 ||
         strcmp(kind, "spell-check") == 0 ||
         strcmp(kind, "question-answer") == 0;
}

static int host_prompt_draft_send(Host *h, const char *action,
                                  const char *view, const char *kind,
                                  const char *text, size_t cursor) {
  char ev_view[256];
  char ev_kind[128];
  char ev_text[HOST_PROMPT_TEXT_CAP * 2];
  char fields[HOST_PROMPT_TEXT_CAP * 3];

  if (!h || !h->svc || !action || !view || !view[0])
    return 0;
  if (json_escape_string(view, ev_view, sizeof(ev_view)) != 0)
    return 0;
  if (strcmp(action, "clear") == 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"clear\",\"view\":\"%s\"",
             ev_view);
  }
  else {
    if (!kind || !kind[0] || !text)
      return 0;
    if (json_escape_string(kind, ev_kind, sizeof(ev_kind)) != 0 ||
        json_escape_string(text, ev_text, sizeof(ev_text)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"set\",\"view\":\"%s\",\"kind\":\"%s\","
             "\"text\":\"%s\",\"cursor\":%zu",
             ev_view, ev_kind, ev_text, cursor);
  }
  if (strcmp(action, "set") == 0 || strcmp(action, "clear") == 0) {
    char line[HOST_PROMPT_TEXT_CAP * 4];
    int id = service_client_next_id(h->svc);
    int n = snprintf(line, sizeof(line),
                     "{\"v\":1,\"id\":\"w%d\",\"op\":\"window-prompt\",%s,"
                     "\"source\":\"window\",\"actor\":\"window\"}",
                     id, fields);

    if (n < 0 || (size_t)n >= sizeof(line))
      return 0;
    return service_client_send_request(h->svc, line) == 0;
  }
  return host_send_window_request(h, "window-prompt", fields);
}

int host_prompt_draft_sync(Host *h, int clear) {
  if (!h || !h->svc || !h->host_prompt_active || h->host_prompt_restoring)
    return 0;
  if (h->host_prompt_owner_core || !h->host_prompt_owner[0])
    return 0;
  if (!host_prompt_draft_kind_ok(h->host_prompt_kind))
    return 0;
  if (clear)
    return host_prompt_draft_send(h, "clear", h->host_prompt_owner, NULL, NULL,
                                  0);
  return host_prompt_draft_send(h, "set", h->host_prompt_owner,
                                h->host_prompt_kind, h->host_prompt_text,
                                h->host_prompt_cursor);
}

static void host_prompt_draft_clear_owner(Host *h, const char *view) {
  if (!h || !h->svc || !view || !view[0])
    return;
  (void)host_prompt_draft_send(h, "clear", view, NULL, NULL, 0);
}

static void host_prompt_drafts_fetch(Host *h) {
  char line[256];
  char want[32];
  int id;
  double deadline;

  if (!h || !h->svc)
    return;
  if (h->opt.role && strcmp(h->opt.role, "read-only") == 0)
    return;
  id = service_client_next_id(h->svc);
  snprintf(want, sizeof(want), "w%d", id);
  snprintf(line, sizeof(line),
           "{\"v\":1,\"id\":\"w%d\",\"op\":\"window-prompt\","
           "\"action\":\"list\",\"source\":\"window\",\"actor\":\"window\"}",
           id);
  if (service_client_send_request(h->svc, line) != 0)
    return;
  deadline = now_ms() + 1000.0;
  while (now_ms() < deadline) {
    const char *rid;

    if (host_pump_service(h, 10, 0) != 0)
      break;
    rid = service_client_last_response_id(h->svc);
    if (rid && strcmp(rid, want) == 0)
      break;
  }
}


void host_prompt_drafts_restore(Host *h) {
  const ServiceView *v;
  int n;
  int i;
  int restored = 0;
  int skipped = 0;

  if (!h || !h->svc || h->host_prompt_active)
    return;
  if (service_client_last_window_prompt_count(h->svc) <= 0)
    host_prompt_drafts_fetch(h);
  v = service_client_view(h->svc);
  n = service_client_last_window_prompt_count(h->svc);
  if (n <= 0 || !v)
    return;
  for (i = 0; i < n; i++) {
    const ServiceWindowPrompt *wp =
        service_client_last_window_prompt_at(h->svc, i);
    const ServiceViewEntry *ae = NULL;
    const char *sess = "";
    size_t len;
    size_t cursor;
    char text[sizeof(h->host_prompt_text)];
    int saved_restoring;

    if (!wp || !wp->view || !wp->kind || !wp->text)
      continue;
    if (!host_prompt_draft_kind_ok(wp->kind)) {
      skipped++;
      continue;
    }
    ae = service_view_find_entry(v, wp->view);
    if (!ae) {
      skipped++;
      continue;
    }
    if (restored) {
      skipped++;
      continue;
    }
    snprintf(text, sizeof(text), "%s", wp->text);
    len = strlen(text);
    cursor = wp->cursor < 0 ? 0 : (size_t)wp->cursor;
    if (cursor > len)
      cursor = len;
    if (ae->session_id && ae->session_id[0])
      sess = ae->session_id;
    saved_restoring = h->host_prompt_restoring;
    h->host_prompt_restoring = 1;
    host_prompt_open(h, wp->kind,
                     (strcmp(wp->kind, "code-prompt") == 0 ||
                      strcmp(wp->kind, "code-steer") == 0) ? sess : "",
                     wp->view,
                     (strcmp(wp->kind, "code-prompt") == 0 ||
                      strcmp(wp->kind, "code-steer") == 0) ? sess : "",
                     text);
    if (h->host_prompt_active) {
      host_prompt_set_text(h, text, cursor);
      if (strcmp(wp->kind, "compile") == 0 ||
          strcmp(wp->kind, "shell") == 0 ||
          strcmp(wp->kind, "open-file") == 0 ||
          strcmp(wp->kind, "open-dir") == 0 ||
          strcmp(wp->kind, "save-as") == 0) {
        char dir[sizeof(h->host_prompt_dir)];

        dir[0] = '\0';
        if (host_entry_current_dir(h, ae, dir, sizeof(dir)) && dir[0])
          snprintf(h->host_prompt_dir, sizeof(h->host_prompt_dir), "%s", dir);
      }
      h->host_prompt_restoring = saved_restoring;
      printf("info host_prompt_restore count=%d restored=1 skipped=0 "
             "kind=%s view=%s cursor=%zu\n",
             n, h->host_prompt_kind, h->host_prompt_owner,
             h->host_prompt_cursor);
      fflush(stdout);
      restored = 1;
    }
    else
      h->host_prompt_restoring = saved_restoring;
  }
  if (!restored && skipped > 0) {
    printf("info host_prompt_restore count=%d restored=0 skipped=%d\n", n,
           skipped);
    fflush(stdout);
  }
  if (restored)
    h->redraw_needed = 1;
}

void host_prompt_clear(Host *h, const char *event) {
  int was_execute;
  int was_describe_command;
  int was_quit;
  int was_spell;
  int cleared_code_input;
  char cleared_owner[sizeof(h->host_prompt_owner)];

  if (!h->host_prompt_active)
    return;
  snprintf(cleared_owner, sizeof(cleared_owner), "%s",
           h->host_prompt_owner);
  cleared_code_input =
      host_prompt_is_code_input_kind(h->host_prompt_kind);
  if (event && strcmp(event, "cancel") == 0)
    host_universal_reset(h);
  host_pending_clear(h, "prompt_clear");
  host_shrug_clear(h);
  was_execute = strcmp(h->host_prompt_kind, "execute") == 0;
  was_describe_command =
      strcmp(h->host_prompt_kind, "describe-command") == 0;
  was_quit = host_quit_kind(h->host_prompt_kind);
  was_spell = strcmp(h->host_prompt_kind, "spell-check") == 0;
  if (host_processes_confirm_kind(h->host_prompt_kind))
    host_processes_action_reset(h);
  else if (strcmp(h->host_prompt_kind, "process-signal") == 0) {
    if (event && strcmp(event, "cancel") == 0)
      host_processes_confirm_cancel(h, h->host_prompt_kind, 2, "key");
    else
      host_processes_action_reset(h);
  }
  if (host_code_prompt_draft_kind(h->host_prompt_kind) && event) {
    if (strcmp(event, "cancel") == 0)
      host_code_prompt_draft_store(h, h->host_prompt_kind,
                                   h->host_prompt_session,
                                   h->host_prompt_text);
    else if (strcmp(event, "submit") == 0)
      host_code_prompt_draft_remove(h, h->host_prompt_kind,
                                    h->host_prompt_session);
  }
  host_prompt_log(h, event);
  if (was_execute && event && strcmp(event, "cancel") == 0) {
    printf("info host_prompt_result kind=execute action=cancel command=\"\" "
           "ok=1 source=prompt context=%s result=cancel\n",
           h->svc ? "service" : "core");
    fflush(stdout);
  }
  if (was_describe_command && event && strcmp(event, "cancel") == 0) {
    printf("info host_prompt_result kind=describe-command action=cancel "
           "command=\"\" ok=1 source=prompt context=%s result=cancel "
           "no_mutation=1\n", h->svc ? "service" : "core");
    fflush(stdout);
  }
  if (was_spell && event && strcmp(event, "cancel") == 0) {
    printf("info host_prompt_result kind=spell-check action=cancel ok=1 "
           "source=prompt context=%s result=cancel no_mutation=1 "
           "no_raw_word=1\n", h->svc ? "service" : "core");
    fflush(stdout);
  }
  if (event && strcmp(event, "cancel") == 0 &&
      (strcmp(h->host_prompt_kind, "save-as") == 0 ||
       strcmp(h->host_prompt_kind, "save-as-overwrite") == 0 ||
       strcmp(h->host_prompt_kind, "save-overwrite") == 0 ||
       strcmp(h->host_prompt_kind, "revert-buffer") == 0)) {
    char pathbuf[512];
    const char *path = strcmp(h->host_prompt_kind, "save-as") == 0
                           ? h->host_prompt_text
                           : h->host_prompt_target;

    log_escape_text(path, pathbuf, sizeof(pathbuf));
    printf("info host_prompt_result kind=%s action=cancel path=\"%s\" "
           "ok=1 result=cancel\n",
           h->host_prompt_kind, pathbuf);
    fflush(stdout);
  }
  if (event && strcmp(event, "cancel") == 0 &&
      host_prompt_is_close_buffer(h->host_prompt_kind)) {
    char view[128];
    char target[512];
    char pathbuf[512];
    char viewbuf[128];

    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    snprintf(target, sizeof(target), "%s", h->host_prompt_target);
    log_escape_text_limit(target, pathbuf, sizeof(pathbuf), 180);
    log_escape_text(view, viewbuf, sizeof(viewbuf));
    printf("info host_prompt_result kind=close-buffer action=cancel choice=no "
           "ok=1 result=cancel no_mutation=1 view=%s path=\"%s\"\n",
           viewbuf, pathbuf);
    fflush(stdout);
  }
  if (was_quit && event && strcmp(event, "cancel") == 0) {
    char msg[256];
    char listbuf[512];

    host_message_clean(h->host_quit_message, msg, sizeof(msg));
    listbuf[0] = '\0';
    if (h->host_quit_list_count > 0) {
      size_t used = 0;
      int i;

      for (i = 0; i < h->host_quit_list_count; i++) {
        int n = snprintf(listbuf + used, sizeof(listbuf) - used, "%s%s",
                         i ? " | " : "", h->host_quit_list[i]);

        if (n < 0 || (size_t)n >= sizeof(listbuf) - used)
          break;
        used += (size_t)n;
      }
    }
    printf("info host_quit action=cancel kind=%s choice=no restart=%d "
           "source=%s state=cancelled message=\"%s\" list=\"%s\" "
           "no_mutation=1\n",
           h->host_prompt_kind, h->host_quit_restart,
           h->host_quit_source, msg, listbuf);
    fflush(stdout);
  }
  if (strcmp(h->host_prompt_kind, "workspace-symbol") == 0)
    (void)host_workspace_symbol_closing(h, event);
  else if (strcmp(h->host_prompt_kind, "references-list") == 0)
    (void)host_references_closing(h, event);
  if (h->host_prompt_active && !h->host_prompt_restoring &&
      h->host_prompt_owner[0] && host_prompt_draft_kind_ok(h->host_prompt_kind))
    host_prompt_draft_clear_owner(h, h->host_prompt_owner);
  if (h->host_prompt_owner[0] && !h->host_prompt_owner_core &&
      host_prompt_is_code_input_kind(h->host_prompt_kind))
    host_prompt_parked_remove_owner(h, h->host_prompt_owner);
  host_prompt_reset(h);
  host_code_new_sync_ui(h);
  if (event && strcmp(event, "cancel") == 0 && !cleared_code_input)
    (void)host_prompt_restore_parked_if_owner_focused(h, cleared_owner,
                                                      "cancel");
  h->redraw_needed = 1;
}


static void host_prompt_man_word_at_point(Host *h, char *out, size_t cap) {
  const ServiceViewEntry *e;
  const char *line = NULL;
  char linebuf[4096];
  char word[HOST_SPELL_WORD_CAP];
  size_t llen = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h || !h->svc)
    return;
  e = host_focused_entry(h);
  if (!e || !host_entry_is_editable(e))
    return;
  {
    int line_no = e->point_line >= 0 ? e->point_line : 0;
    int col = e->point_col >= 0 ? e->point_col : 0;

    if (e->has_buffer_text && e->text) {
      size_t len = strlen(e->text);
      size_t start = 0;
      size_t end = 0;
      size_t copied;

      line_bounds(e->text, len, line_no, &start, &end);
      copied = end - start;
      if (copied > sizeof(linebuf) - 1)
        copied = sizeof(linebuf) - 1;
      memcpy(linebuf, e->text + start, copied);
      linebuf[copied] = '\0';
      line = linebuf;
      llen = copied;
    }
    else {
      line = service_entry_line_at(e, line_no);
      if (line)
        llen = strlen(line);
    }
    if (!line || llen == 0)
      return;
    if (host_spell_word_at_point(line, llen, col, word, sizeof(word)))
      snprintf(out, cap, "%s", word);
  }
}


void host_prompt_open(Host *h, const char *kind, const char *target,
                             const char *view, const char *session,
                             const char *text) {
  /* Quit guard state belongs only to an active quit-* prompt. Replacing an
   * active quit prompt with a non-quit prompt cancels it cleanly (normal
   * cancel logs/no mutation), and opening any non-quit prompt always discards
   * stale quit metadata so close-buffer and other prompts can never inherit a
   * quit message/list or restart/source/keyseq. Quit prompt openers populate
   * host_quit_* before calling here, so preserve those fields for quit kinds. */
  if (h->host_prompt_active && !h->host_prompt_restoring &&
      host_prompt_is_code_input_kind(h->host_prompt_kind) &&
      !h->host_prompt_owner_core && h->host_prompt_owner[0] && h->svc) {
    const ServiceView *osv = service_client_view(h->svc);
    const ServiceViewEntry *noe = NULL;
    char new_owner[96] = "";
    int nests = host_prompt_new_kind_parks_code(kind);

    if (osv && view && view[0] && service_view_find_entry(osv, view))
      noe = service_view_find_entry(osv, view);
    else if (osv)
      noe = service_active_entry(osv);
    if (noe && noe->id && noe->id[0])
      snprintf(new_owner, sizeof(new_owner), "%s", noe->id);
    if ((new_owner[0] &&
         strcmp(h->host_prompt_owner, new_owner) != 0) || nests) {
      (void)host_prompt_park(h, nests ? "open_prompt" : "open_other");
    }
  }
  if (h->host_prompt_active && h->host_prompt_owner[0] &&
      !h->host_prompt_restoring && host_prompt_draft_kind_ok(kind))
    host_prompt_draft_clear_owner(h, h->host_prompt_owner);
  if (h->host_prompt_active && host_quit_kind(h->host_prompt_kind) &&
      !host_quit_kind(kind))
    host_prompt_clear(h, "cancel");
  if (!host_quit_kind(kind))
    host_quit_state_reset(h);
  /* Todo 159: a prompt opening is not a universal-argument consumer except
   * the A-x execute/describe-command picker, which carries the argument to
   * the selected command (Bred execute u closure). Reset stale armed arg on
   * every other prompt open. */
  if (!kind || (strcmp(kind, "execute") != 0 &&
                strcmp(kind, "describe-command") != 0))
    host_universal_reset(h);
  host_shrug_clear(h);
  host_question_clear(&h->host_prompt_question);
  if (strcmp(kind ? kind : "", "code-new") != 0)
    h->code_new_editing = 0;
  host_prompt_mounts_reset(h);
  host_prompt_cleanup(h);
  h->host_prompt_placeholder[0] = '\0';
  snprintf(h->host_prompt_kind, sizeof(h->host_prompt_kind), "%s",
           kind ? kind : "");
  snprintf(h->host_prompt_target, sizeof(h->host_prompt_target), "%s",
           target ? target : "");
  h->options_edit_scope[0] = '\0';
  snprintf(h->host_prompt_view, sizeof(h->host_prompt_view), "%s",
           view ? view : "");
  h->host_prompt_target_view[0] = '\0';
  snprintf(h->host_prompt_pane, sizeof(h->host_prompt_pane), "%s", "");
  snprintf(h->host_prompt_session, sizeof(h->host_prompt_session), "%s",
           session ? session : "");
  h->host_prompt_dir[0] = '\0';
  h->host_prompt_active = 1;
  h->host_prompt_owner[0] = '\0';
  h->host_prompt_owner_core = 0;
  h->host_code_remove_view[0] = '\0';
  h->host_code_remove_row_id[0] = '\0';
  h->host_code_remove_row = 0;
  if (h->svc) {
    const ServiceView *sv = service_client_view(h->svc);
    const ServiceViewEntry *oe = NULL;

    if (sv && view && view[0] && service_view_find_entry(sv, view))
      oe = service_view_find_entry(sv, view);
    else if (sv)
      oe = service_active_entry(sv);
    if (oe && oe->id && oe->id[0])
      snprintf(h->host_prompt_owner, sizeof(h->host_prompt_owner), "%s",
               oe->id);
  }
  else
    h->host_prompt_owner_core = 1;
  if (host_prompt_is_code_kind(h)) {
    char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
    int initial = 0;
    int count = 0;

    host_code_history_load(h);
    /* Strict widget split: only code-new (New Code Session) uses the
     * initial history; every code-prompt/code-steer uses chat history. */
    if (strcmp(h->host_prompt_kind, "code-new") == 0)
      initial = 1;
    hist = host_code_history_table(h, initial, &count);
    if (count > 0 && hist[0][0])
      snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
               "%s", hist[0]);
  }
  else if (strcmp(h->host_prompt_kind, "dir-link") == 0 &&
           h->host_dir_history_count > 0 && h->host_dir_history[0][0]) {
    /* Bred Prompt.ask({hist}) shows the newest history entry as placeholder. */
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", h->host_dir_history[0]);
  }
  else if (strcmp(h->host_prompt_kind, "apt-search") == 0 &&
           h->host_apt_history_count > 0 && h->host_apt_history[0][0]) {
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", h->host_apt_history[0]);
  }
  else if (strcmp(h->host_prompt_kind, "man-query") == 0) {
    char word[256];

    host_prompt_man_word_at_point(h, word, sizeof(word));
    if (word[0])
      snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
               "%s", word);
    else if (h->host_man_history_count > 0 && h->host_man_history[0][0])
      snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
               "%s", h->host_man_history[0]);
    else
      snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
               "%s", "page [section]");
  }
  else if (strcmp(h->host_prompt_kind, "process-signal") == 0) {
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", text && text[0] ? text : "15");
  }
  if (h->svc && h->host_prompt_kind[0] &&
      (strcmp(h->host_prompt_kind, "compile") == 0 ||
       strcmp(h->host_prompt_kind, "shell") == 0)) {
    const ServiceView *sv = service_client_view(h->svc);
    const ServicePane *ap = sv ? service_active_pane(sv) : NULL;

    if (ap && ap->id && ap->id[0])
      snprintf(h->host_prompt_pane, sizeof(h->host_prompt_pane), "%s",
               ap->id);
    (void)host_active_current_dir(h, h->host_prompt_dir,
                                  sizeof(h->host_prompt_dir));
    if (!h->host_prompt_dir[0])
      snprintf(h->host_prompt_dir, sizeof(h->host_prompt_dir), "%s", ".");
  }
  if (h->svc && h->host_prompt_kind[0] &&
      (strcmp(h->host_prompt_kind, "open-file") == 0 ||
       strcmp(h->host_prompt_kind, "open-dir") == 0 ||
       strcmp(h->host_prompt_kind, "open-recent") == 0 ||
       strcmp(h->host_prompt_kind, "save-as") == 0 ||
       strcmp(h->host_prompt_kind, "save-as-overwrite") == 0 ||
       strcmp(h->host_prompt_kind, "save-overwrite") == 0)) {
    const ServiceView *sv = service_client_view(h->svc);
    const ServicePane *ap = sv ? service_active_pane(sv) : NULL;
    const ServiceViewEntry *te = NULL;

    if (h->host_prompt_view[0]) {
      te = service_view_find_entry(sv, h->host_prompt_view);
    }
    else if (sv) {
      te = service_active_entry(sv);
      if (te && te->id && te->id[0])
        snprintf(h->host_prompt_view, sizeof(h->host_prompt_view), "%s",
                 te->id);
    }
    if (ap && ap->id && ap->id[0])
      snprintf(h->host_prompt_pane, sizeof(h->host_prompt_pane), "%s",
               ap->id);
    (void)host_entry_current_dir(h, te, h->host_prompt_dir,
                                 sizeof(h->host_prompt_dir));
  }
  {
    const char *initial = text ? text : "";
    char restored[sizeof(h->host_prompt_text)];

    if (strcmp(h->host_prompt_kind, "process-signal") == 0)
      initial = "";
    restored[0] = '\0';
    if (host_code_prompt_draft_kind(h->host_prompt_kind) && !initial[0]) {
      const char *draft = host_code_prompt_draft_get(
          h, h->host_prompt_kind, h->host_prompt_session);

      if (draft && draft[0]) {
        snprintf(restored, sizeof(restored), "%s", draft);
        initial = restored;
      }
    }
    host_prompt_set_text(h, initial, strlen(initial));
  }
  h->host_prompt_history_index = -1;
  h->proc_filter_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  h->host_prompt_dir_marks = 0;
  h->host_prompt_confirm_selection = 0;
  h->host_prompt_confirm_hover = -1;
  h->host_prompt_confirm_log_key[0] = '\0';
  h->host_prompt_band_log_key[0] = '\0';
  h->host_prompt_panel_log_key[0] = '\0';
  h->host_describe_status[0] = '\0';
  host_execute_selection_reset(h);
  host_pending_clear(h, "prompt_open");
  if (h->host_prompt_restoring != 2)
    host_prompt_log(h, "open");
  if (h->host_prompt_restoring != 2 &&
      (host_prompt_is_code_kind(h) ||
       strcmp(h->host_prompt_kind, "dir-link") == 0 ||
       strcmp(h->host_prompt_kind, "apt-search") == 0 ||
       strcmp(h->host_prompt_kind, "man-query") == 0 ||
       strcmp(h->host_prompt_kind, "process-signal") == 0)) {
    printf("info host_prompt_placeholder active=1 kind=%s present=%d len=%zu\n",
           h->host_prompt_kind,
           h->host_prompt_placeholder[0] ? 1 : 0,
           strlen(h->host_prompt_placeholder));
    fflush(stdout);
  }
  if (strcmp(h->host_prompt_kind, "open-file") == 0 ||
      strcmp(h->host_prompt_kind, "open-dir") == 0)
    host_file_prompt_refresh(h, "open");
  else if (strcmp(h->host_prompt_kind, "open-recent") == 0) {
    h->host_prompt_recent_selection = h->host_recent_file_count > 0 ? 0 : -1;
    host_current_dir_log(h, h->host_prompt_kind, "host", "open");
  }
  else if (strcmp(h->host_prompt_kind, "save-as") == 0 ||
           strcmp(h->host_prompt_kind, "save-as-overwrite") == 0 ||
           strcmp(h->host_prompt_kind, "save-overwrite") == 0)
    host_current_dir_log(h, h->host_prompt_kind, "host", "open");
  if (!h->host_prompt_restoring)
    (void)host_prompt_draft_sync(h, 0);
  h->redraw_needed = 1;
}


int host_prompt_open_file(Host *h, int universal_arg, const char *source) {
  HostOpenAtPoint ap;
  const char *src = source && source[0] ? source : "command";
  const char *proto;
  int at_point = universal_arg == 4;

  if (!h)
    return 0;
  memset(&ap, 0, sizeof(ap));
  if (at_point)
    host_open_at_point_detect(h, &ap);
  host_prompt_open(h, "open-file", "", "", "", "");
  if (at_point && ap.placeholder && ap.path[0])
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", ap.path);
  proto = ap.protocol[0] ? ap.protocol : "none";
  printf("info host_prompt_open event=open kind=open-file source=%s arg=%d "
         "at_point=%d found=%d protocol=%s placeholder=%d placeholder_len=%zu "
         "no_mutation=1\n",
         src, universal_arg, at_point, at_point ? ap.found : 0, proto,
         h->host_prompt_placeholder[0] ? 1 : 0,
         strlen(h->host_prompt_placeholder));
  if (at_point) {
    printf("info host_open_at_point event=detect source=%s arg=%d found=%d "
           "protocol=%s placeholder=%d path_len=%zu reason=%s no_mutation=1\n",
           src, universal_arg, ap.found, proto, ap.placeholder ? 1 : 0,
           ap.placeholder ? strlen(ap.path) : (size_t)0,
           ap.reason[0] ? ap.reason : "no_url");
  }
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


/* ---------- code-new per-buffer container mount checklist ---------- */

int host_prompt_code_mounts_active(const Host *h) {
  return h && (h->host_prompt_active || h->code_new_editing) &&
         strcmp(h->host_prompt_kind, "code-new") == 0 &&
         h->host_prompt_mounts_active;
}

static int host_code_mounts_selected_count(const Host *h) {
  int i;
  int n = 0;

  if (!h)
    return 0;
  for (i = 0; i < h->host_prompt_mounts_count; i++)
    if (h->host_prompt_mounts_selected[i])
      n++;
  return n;
}

void host_prompt_code_mounts_log(Host *h, const char *action,
                                        const char *source) {
  int cursor;
  int scroll;

  if (!h)
    return;
  cursor = h->host_prompt_mounts_cursor;
  scroll = h->host_prompt_mounts_scroll;
  printf("info code_mounts action=%s source=%s active=%d kind=%s focus=%s "
         "count=%d selected=%d cursor=%d scroll=%d truncated=%d "
         "selected_cursor_ro=%d selected_cursor_value=%d "
         "selected_cursor_checked=%d no_mutation=%d\n",
         action ? action : "", source ? source : "",
         host_prompt_code_mounts_active(h), h->host_prompt_kind,
         h->host_prompt_mounts_focus ? "mounts" : "title",
         h->host_prompt_mounts_count, host_code_mounts_selected_count(h),
         cursor, scroll, h->host_prompt_mounts_truncated,
         (cursor >= 0 && cursor < h->host_prompt_mounts_count)
             ? h->host_prompt_mounts_ro[cursor] : 0,
         (cursor >= 0 && cursor < h->host_prompt_mounts_count)
             ? h->host_prompt_mounts_value[cursor] : 0,
         (cursor >= 0 && cursor < h->host_prompt_mounts_count)
             ? h->host_prompt_mounts_selected[cursor] : 0,
         strcmp(action ? action : "", "cancel") == 0 ||
             strcmp(action ? action : "", "open_fail") == 0);
  fflush(stdout);
}

void host_prompt_code_mounts_move(Host *h, int delta, int page,
                                         const char *source) {
  int count;
  int cursor;

  if (!host_prompt_code_mounts_active(h))
    return;
  count = h->host_prompt_mounts_count;
  if (count <= 0) {
    h->host_prompt_mounts_cursor = 0;
    host_prompt_code_mounts_log(h, "move_empty", source);
    return;
  }
  cursor = h->host_prompt_mounts_cursor;
  if (page == 1)
    cursor = 0;
  else if (page == -1)
    cursor = count - 1;
  else if (page == 2)
    cursor += 5;
  else if (page == -2)
    cursor -= 5;
  else
    cursor += delta;
  if (cursor < 0)
    cursor = 0;
  if (cursor >= count)
    cursor = count - 1;
  h->host_prompt_mounts_cursor = cursor;
  h->redraw_needed = 1;
  host_prompt_log(h, "edit");
  host_prompt_code_mounts_log(h, page ? "page" : "move", source);
  if (h->code_new_editing && !h->host_prompt_active)
    host_code_new_push_state(h, "mount_move");
}

void host_prompt_code_mounts_toggle(Host *h, int index, const char *source) {
  int count;
  int cursor;

  if (!host_prompt_code_mounts_active(h))
    return;
  count = h->host_prompt_mounts_count;
  if (count <= 0) {
    host_prompt_code_mounts_log(h, "toggle_empty", source);
    return;
  }
  cursor = h->host_prompt_mounts_cursor;
  if (index >= 0 && index < count)
    cursor = index;
  h->host_prompt_mounts_cursor = cursor;
  h->host_prompt_mounts_selected[cursor] =
      h->host_prompt_mounts_selected[cursor] ? 0 : 1;
  h->redraw_needed = 1;
  host_prompt_log(h, "edit");
  host_prompt_code_mounts_log(h, "toggle", source);
  if (h->code_new_editing && !h->host_prompt_active)
    host_code_new_push_state(h, "mount_toggle");
}

void host_prompt_code_mounts_focus(Host *h, int focus, const char *source) {
  if (!host_prompt_code_mounts_active(h))
    return;
  if (focus < 0)
    h->host_prompt_mounts_focus = h->host_prompt_mounts_focus ? 0 : 1;
  else
    h->host_prompt_mounts_focus = focus ? 1 : 0;
  h->redraw_needed = 1;
  host_prompt_log(h, "edit");
  host_prompt_code_mounts_log(h, "focus", source);
  if (h->code_new_editing && !h->host_prompt_active)
    host_code_new_push_state(h, "mount_focus");
}

static int host_code_mount_path_in_defaults(const ServiceCodeMounts *cm,
                                            const char *path) {
  int i;

  if (!cm || !path)
    return 0;
  for (i = 0; i < cm->n_defaults; i++) {
    if (cm->defaults[i] && strcmp(cm->defaults[i], path) == 0)
      return 1;
  }
  return 0;
}

int host_code_mounts_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];
  char arg[256];

  if (!h || !h->svc)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    char *title = trim_script_rest(c);
    char plain[2048];
    int ok;

    plain[0] = '\0';
    if (title[0])
      unescape_script_text(title, plain, sizeof(plain));
    ok = host_open_code_new_prompt(h, "script", plain);
    (void)ok;
    return 0;
  }
  if (strcmp(action, "list") == 0 || strcmp(action, "status") == 0) {
    host_prompt_code_mounts_log(h, "list", "script");
    return 0;
  }
  if (strcmp(action, "cancel") == 0) {
    if (host_prompt_code_mounts_active(h) ||
        (h->code_new_editing && !h->host_prompt_active)) {
      host_prompt_code_mounts_log(h, "cancel", "script");
      (void)host_code_new_script_cancel(h);
    }
    else
      host_prompt_code_mounts_log(h, "cancel_no_prompt", "script");
    return 0;
  }
  if (strcmp(action, "confirm") == 0 || strcmp(action, "submit") == 0) {
    if (host_prompt_code_mounts_active(h) ||
        (h->code_new_editing && !h->host_prompt_active))
      host_prompt_submit(h);
    else
      host_prompt_code_mounts_log(h, "confirm_no_prompt", "script");
    return 0;
  }
  if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    host_prompt_code_mounts_move(h, 1, 0, "script");
    return 0;
  }
  if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    host_prompt_code_mounts_move(h, -1, 0, "script");
    return 0;
  }
  if (strcmp(action, "home") == 0) {
    host_prompt_code_mounts_move(h, 0, 1, "script");
    return 0;
  }
  if (strcmp(action, "end") == 0) {
    host_prompt_code_mounts_move(h, 0, -1, "script");
    return 0;
  }
  if (strcmp(action, "pageup") == 0) {
    host_prompt_code_mounts_move(h, -1, -2, "script");
    return 0;
  }
  if (strcmp(action, "pagedown") == 0) {
    host_prompt_code_mounts_move(h, 1, 2, "script");
    return 0;
  }
  if (strcmp(action, "toggle") == 0) {
    int index = -1;

    if (split_script_word(&c, arg, sizeof(arg))) {
      char *end = NULL;
      long v = strtol(arg, &end, 10);

      if (!end || *end != '\0' || end == arg)
        return -1;
      index = (int)v;
    }
    host_prompt_code_mounts_toggle(h, index, "script");
    return 0;
  }
  if (strcmp(action, "focus") == 0) {
    if (!split_script_word(&c, arg, sizeof(arg)))
      return -1;
    if (strcmp(arg, "title") == 0 || strcmp(arg, "0") == 0)
      host_prompt_code_mounts_focus(h, 0, "script");
    else if (strcmp(arg, "mounts") == 0 || strcmp(arg, "list") == 0 ||
             strcmp(arg, "1") == 0)
      host_prompt_code_mounts_focus(h, 1, "script");
    else if (strcmp(arg, "toggle") == 0)
      host_prompt_code_mounts_focus(h, -1, "script");
    else
      return -1;
    return 0;
  }
  return -1;
}

void draw_code_mounts_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  int s;
  int x0;
  int x1;
  int y0;
  int y1;
  int max_rows;
  int row;
  int i;
  int scroll;
  int count;
  char header[256];
  char key[512];

  if (!h || !b || !host_prompt_code_mounts_active(h))
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  max_rows = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 1;
  if (max_rows < 1)
    max_rows = 1;
  count = h->host_prompt_mounts_count;
  scroll = h->host_prompt_mounts_scroll;
  if (h->host_prompt_mounts_cursor < scroll)
    scroll = h->host_prompt_mounts_cursor;
  if (h->host_prompt_mounts_cursor >= scroll + max_rows)
    scroll = h->host_prompt_mounts_cursor - max_rows + 1;
  if (scroll < 0)
    scroll = 0;
  if (count > 0 && scroll > count - 1)
    scroll = count - 1;
  if (scroll > max_rows && count == 0)
    scroll = 0;
  h->host_prompt_mounts_scroll = scroll;
  snprintf(header, sizeof(header),
           "Mounts (%d/%d)  %s%s",
           host_code_mounts_selected_count(h), count,
           h->host_prompt_mounts_focus ? "title" : "mounts",
           h->host_prompt_mounts_truncated ? "  [truncated]" : "");
  host_ui_text_log(h, "code-mounts", header);
  draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                (double)y0 + (double)h->ascent_px, x0, y0, x1, y1,
                pal->text_emph, 0);
  row = 1;
  if (count <= 0) {
    const char *msg = "(no mount candidates)";
    double baseline = (double)(y0 + h->line_h) + (double)h->ascent_px;

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s), baseline,
                  x0, y0, x1, y1, pal->text_dim, 0);
  }
  for (i = scroll; i < count; i++) {
    int row_y;
    double baseline;
    char line[HOST_CODE_MOUNT_LABEL_CAP + 64];
    int is_cursor = i == h->host_prompt_mounts_cursor;

    if (row > max_rows)
      break;
    row_y = y0 + row * h->line_h;
    if (row_y + h->line_h > y1)
      break;
    if (is_cursor && h->host_prompt_mounts_focus)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    snprintf(line, sizeof(line), "%s %.160s%s",
             h->host_prompt_mounts_selected[i] ? "\xE2\x9C\x93"
                                               : "\xC2\xB7",
             h->host_prompt_mounts_label[i],
             h->host_prompt_mounts_ro[i] ? "  read-only" : "");
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s), baseline,
                  x0, y0, x1, y1,
                  is_cursor && h->host_prompt_mounts_focus
                      ? pal->text_emph : pal->text_primary, 0);
    row++;
  }
  if (count > max_rows) {
    char more[64];
    int row_y = y0 + max_rows * h->line_h;

    snprintf(more, sizeof(more), "... %d-%d of %d", scroll + 1,
             scroll + max_rows > count ? count : scroll + max_rows, count);
    draw_text_run(h, b, more, strlen(more), (double)(x0 + 6 * s),
                  (double)row_y + (double)h->ascent_px, x0, y0, x1, y1,
                  pal->text_dim, 0);
  }
  snprintf(key, sizeof(key), "%s|%d|%d,%d,%d,%d|%d|%d|%d|%d|%d",
           host_theme_name(h), s, x0, y0, x1 - x0, y1 - y0, count,
           host_code_mounts_selected_count(h), h->host_prompt_mounts_cursor,
           scroll, h->host_prompt_mounts_focus);
  if (strcmp(key, h->host_prompt_mounts_render_key) != 0) {
    snprintf(h->host_prompt_mounts_render_key,
             sizeof(h->host_prompt_mounts_render_key), "%s", key);
    printf("info code_mounts_render active=1 kind=code-new theme=%s scale=%d "
           "x=%d y=%d w=%d h=%d rows=%d count=%d selected=%d cursor=%d "
           "scroll=%d focus=%s truncated=%d source=render\n",
           host_theme_name(h), s, x0, y0, x1 - x0, y1 - y0, max_rows, count,
           host_code_mounts_selected_count(h), h->host_prompt_mounts_cursor,
           scroll, h->host_prompt_mounts_focus ? "mounts" : "title",
           h->host_prompt_mounts_truncated);
    fflush(stdout);
  }
}

/* ---------- quit/restart guard (unsaved files only) ----------
 * Service mode quit/restart/close detaches the host (restart briefly
 * reconnects the service with a restore file) while opencode containers keep
 * running and are resumed/reattached, so there is no busy-agent prompt. */

int host_quit_kind(const char *kind) {
  return kind && strcmp(kind, "quit-unsaved") == 0;
}


void host_quit_state_reset(Host *h) {
  int i;

  if (!h)
    return;
  h->host_quit_restart = 0;
  h->host_quit_source[0] = '\0';
  h->host_quit_keyseq[0] = '\0';
  h->host_quit_kind[0] = '\0';
  h->host_quit_message[0] = '\0';
  h->host_quit_list_total = 0;
  h->host_quit_list_shown = 0;
  h->host_quit_list_count = 0;
  for (i = 0; i < HOST_QUIT_LIST_MAX; i++)
    h->host_quit_list[i][0] = '\0';
}


/* Collect unique dirty file-backed editable buffers (hidden/buried included)
 * from domain.files. Scratch/non-file buffers are ignored. */
static int host_quit_collect_dirty(const Host *h,
                                   char items[][HOST_QUIT_ITEM_CAP], int max,
                                   int *shown_out) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  int total = 0;
  int shown = 0;
  int i;

  if (shown_out)
    *shown_out = 0;
  if (!v)
    return 0;
  for (i = 0; i < v->n_files; i++) {
    const ServiceFile *f = &v->files[i];
    const char *path = f->path ? f->path : "";
    int dup = 0;
    int j;

    if (!f->modified || !f->editable)
      continue;
    if (!path[0] || path[0] == '*')
      continue;
    for (j = 0; j < i; j++) {
      const ServiceFile *prev = &v->files[j];
      const char *ppath = prev->path ? prev->path : "";

      if (prev->modified && prev->editable && ppath[0] &&
          ppath[0] != '*' && strcmp(ppath, path) == 0) {
        dup = 1;
        break;
      }
    }
    if (dup)
      continue;
    total++;
    if (shown < max) {
      host_message_clean(path, items[shown], HOST_QUIT_ITEM_CAP);
      if (!items[shown][0])
        snprintf(items[shown], HOST_QUIT_ITEM_CAP, "unsaved file");
      shown++;
    }
  }
  if (shown_out)
    *shown_out = shown;
  return total;
}


static void host_quit_log_event_fields(const char *action, const char *choice,
                                       const char *state, const char *source,
                                       const char *kind, int restart,
                                       const char *message,
                                       char list[][HOST_QUIT_ITEM_CAP],
                                       int count, int total, int shown) {
  char msg[256];
  char listbuf[512];
  size_t used = 0;
  int i;

  host_message_clean(message ? message : "", msg, sizeof(msg));
  listbuf[0] = '\0';
  for (i = 0; i < count; i++) {
    int n = snprintf(listbuf + used, sizeof(listbuf) - used, "%s%s",
                     i ? " | " : "", list[i]);

    if (n < 0 || (size_t)n >= sizeof(listbuf) - used)
      break;
    used += (size_t)n;
  }
  printf("info host_quit action=%s kind=%s choice=%s restart=%d source=%s "
         "state=%s items=%d shown=%d truncated=%d message=\"%s\" list=\"%s\"\n",
         action ? action : "", kind && kind[0] ? kind : "-",
         choice ? choice : "", restart, source ? source : "",
         state ? state : "", total, shown, total > shown ? 1 : 0, msg,
         listbuf);
  fflush(stdout);
}


static void host_quit_log_event(Host *h, const char *action,
                                const char *choice, const char *state,
                                const char *source) {
  if (!h)
    return;
  host_quit_log_event_fields(
      action, choice, state, source ? source : h->host_quit_source,
      h->host_quit_kind, h->host_quit_restart, h->host_quit_message,
      h->host_quit_list, h->host_quit_list_count, h->host_quit_list_total,
      h->host_quit_list_shown);
}


static void host_quit_store_list(Host *h,
                                 char items[][HOST_QUIT_ITEM_CAP], int shown,
                                 int total) {
  int i;

  h->host_quit_list_total = total;
  h->host_quit_list_shown = shown;
  h->host_quit_list_count = shown;
  for (i = 0; i < shown && i < HOST_QUIT_MAX_ITEMS; i++)
    snprintf(h->host_quit_list[i], HOST_QUIT_ITEM_CAP, "%s", items[i]);
  if (total > shown && h->host_quit_list_count < HOST_QUIT_LIST_MAX) {
    snprintf(h->host_quit_list[h->host_quit_list_count], HOST_QUIT_ITEM_CAP,
             "+%d more", total - shown);
    h->host_quit_list_count++;
  }
}


static void host_quit_log_list_open(Host *h) {
  char msg[256];
  char listbuf[512];
  size_t used = 0;
  int i;

  host_message_clean(h->host_quit_message, msg, sizeof(msg));
  listbuf[0] = '\0';
  for (i = 0; i < h->host_quit_list_count; i++) {
    int n = snprintf(listbuf + used, sizeof(listbuf) - used, "%s%s",
                     i ? " | " : "", h->host_quit_list[i]);

    if (n < 0 || (size_t)n >= sizeof(listbuf) - used)
      break;
    used += (size_t)n;
  }
  printf("info host_quit_prompt active=1 kind=%s restart=%d source=%s "
         "items=%d shown=%d truncated=%d message=\"%s\" list=\"%s\"\n",
         h->host_quit_kind, h->host_quit_restart, h->host_quit_source,
         h->host_quit_list_total, h->host_quit_list_shown,
         h->host_quit_list_total > h->host_quit_list_shown ? 1 : 0, msg,
         listbuf);
  fflush(stdout);
}


static void host_quit_apply_finish(Host *h, int restart, const char *source,
                                   const char *keyseq) {
  const char *src = source && source[0] ? source : "command";
  char srcbuf[80];
  char keybuf[160];

  if (!h)
    return;
  snprintf(srcbuf, sizeof(srcbuf), "%s", src);
  snprintf(keybuf, sizeof(keybuf), "%s", keyseq ? keyseq : "");
  src = srcbuf;
  keyseq = keybuf;
  if (restart) {
    host_quit_state_reset(h);
    host_restart_request(h, src);
    return;
  }
  if (strcmp(src, "toplevel_close") == 0)
    h->closed = 1;
  if (keyseq && keyseq[0]) {
    char esc[160];

    log_escape_text(keyseq, esc, sizeof(esc));
    printf("info host_exit reason=key seq=\"%s\"\n", esc);
  }
  else {
    char esc[80];

    log_escape_text(src, esc, sizeof(esc));
    printf("info host_exit reason=%s\n", esc);
  }
  fflush(stdout);
  host_quit_state_reset(h);
  h->running = 0;
}


static void host_quit_complete_no_prompt(Host *h, int restart,
                                         const char *source,
                                         const char *keyseq) {
  if (!h)
    return;
  host_quit_state_reset(h);
  snprintf(h->host_quit_source, sizeof(h->host_quit_source), "%s",
           source ? source : "command");
  snprintf(h->host_quit_keyseq, sizeof(h->host_quit_keyseq), "%s",
           keyseq ? keyseq : "");
  h->host_quit_restart = restart;
  host_quit_apply_finish(h, restart, h->host_quit_source,
                         h->host_quit_keyseq);
}


static int host_quit_open_dirty_prompt(Host *h, int restart,
                                       const char *source,
                                       const char *keyseq) {
  char items[HOST_QUIT_MAX_ITEMS][HOST_QUIT_ITEM_CAP];
  int shown = 0;
  int total = host_quit_collect_dirty(h, items, HOST_QUIT_MAX_ITEMS, &shown);

  if (total <= 0)
    return 0;
  host_quit_state_reset(h);
  h->host_quit_restart = restart;
  snprintf(h->host_quit_source, sizeof(h->host_quit_source), "%s",
           source ? source : "command");
  snprintf(h->host_quit_keyseq, sizeof(h->host_quit_keyseq), "%s",
           keyseq ? keyseq : "");
  snprintf(h->host_quit_kind, sizeof(h->host_quit_kind), "%s", "quit-unsaved");
  snprintf(h->host_quit_message, sizeof(h->host_quit_message), "%s",
           restart ? "Save these files before restarting?"
                   : "Save these files before quitting?");
  host_quit_store_list(h, items, shown, total);
  host_prompt_open(h, "quit-unsaved", "", "", "", "");
  host_quit_log_list_open(h);
  host_quit_log_event(h, "open", "", "prompting", h->host_quit_source);
  return 1;
}


int host_quit_request_event(Host *h, int restart, const char *source,
                            const char *keyseq) {
  const char *src = source && source[0] ? source : "command";

  if (!h)
    return 0;
  if (strcmp(src, "key") != 0)
    keyseq = "";
  if (h->host_prompt_active && host_quit_kind(h->host_prompt_kind)) {
    printf("info host_quit action=ignore kind=%s choice= restart=%d "
           "source=%s state=prompting reason=prompt_active\n",
           h->host_prompt_kind, restart, src);
    fflush(stdout);
    return 1;
  }
  if (h->host_prompt_active) {
    printf("info host_quit action=ignore kind=%s choice= restart=%d "
           "source=%s state=blocked reason=other_prompt\n",
           h->host_prompt_kind, restart, src);
    fflush(stdout);
    return 0;
  }
  if (!h->svc || service_client_closed(h->svc)) {
    host_quit_complete_no_prompt(h, restart, src, keyseq);
    return 1;
  }
  {
    const ServiceView *v = service_client_view(h->svc);

    if (!v) {
      host_quit_complete_no_prompt(h, restart, src, keyseq);
      return 1;
    }
  }
  /* Restart re-execs the launcher, which auto-saves the restore file
   * (including modified buffer text) before replacing the service, so
   * unsaved files are not lost and no dirty confirmation is needed.  Only
   * --no-restore-save skips that save, so keep the guard in that case. */
  if (restart && !h->opt.no_restore_save) {
    host_quit_complete_no_prompt(h, restart, src, keyseq);
    return 1;
  }
  if (host_quit_open_dirty_prompt(h, restart, src, keyseq))
    return 1;
  host_quit_complete_no_prompt(h, restart, src, keyseq);
  return 1;
}


int host_quit_request(Host *h, int restart, const char *source) {
  return host_quit_request_event(h, restart, source, "");
}


int host_service_save_all(Host *h, const char *source) {
  const ServiceSaveAll *sa;
  const char *lastcode;
  char msg[512];
  size_t used = 0;
  int i;

  (void)source;
  if (!h || !h->svc)
    return 0;
  if (service_client_closed(h->svc)) {
    host_yell(h, "quit", "1/1 saves failed: service unavailable");
    return 0;
  }
  if (!host_send_window_request(h, "save-all", "")) {
    host_yell(h, "quit", "saves failed: request failed");
    return 0;
  }
  sa = service_client_last_save_all(h->svc);
  if (!sa || !sa->present) {
    if (service_client_last_ok(h->svc))
      return 1;
    lastcode = service_client_last_code(h->svc);
    snprintf(msg, sizeof(msg), "saves failed: %s",
             lastcode && lastcode[0] ? lastcode : "save error");
    host_yell(h, "quit", msg);
    return 0;
  }
  if (sa->failed > 0 || !service_client_last_ok(h->svc)) {
    if (sa->failed > 0) {
      used = (size_t)snprintf(msg, sizeof(msg), "%d/%d saves failed",
                              sa->failed, sa->total);
      for (i = 0; i < sa->n_failures && i < 4; i++) {
        const char *name = sa->failures[i].name[0]
                               ? sa->failures[i].name
                               : (sa->failures[i].path[0]
                                      ? sa->failures[i].path
                                      : "file");
        int n = snprintf(msg + used, sizeof(msg) - used, "%s%s",
                         i == 0 ? ": " : ", ", name);

        if (n < 0 || (size_t)n >= sizeof(msg) - used)
          break;
        used += (size_t)n;
      }
      if (sa->failed > 4 && used + 8 < sizeof(msg))
        snprintf(msg + used, sizeof(msg) - used, " (+%d more)",
                 sa->failed - 4);
    }
    else {
      lastcode = service_client_last_code(h->svc);
      snprintf(msg, sizeof(msg), "saves failed: %s",
               lastcode && lastcode[0] ? lastcode : "save error");
    }
    host_yell(h, "quit", msg);
    return 0;
  }
  return 1;
}


static void host_quit_after_dirty_yes(Host *h) {
  int restart = h->host_quit_restart;
  char source[32];
  char keyseq[64];
  char kind[sizeof(h->host_quit_kind)];
  char message[sizeof(h->host_quit_message)];
  char list[HOST_QUIT_LIST_MAX][HOST_QUIT_ITEM_CAP];
  int total = h->host_quit_list_total;
  int shown = h->host_quit_list_shown;
  int count = h->host_quit_list_count;
  int i;

  snprintf(source, sizeof(source), "%s", h->host_quit_source);
  snprintf(keyseq, sizeof(keyseq), "%s", h->host_quit_keyseq);
  snprintf(kind, sizeof(kind), "%s", h->host_quit_kind);
  snprintf(message, sizeof(message), "%s", h->host_quit_message);
  memset(list, 0, sizeof(list));
  for (i = 0; i < count && i < HOST_QUIT_LIST_MAX; i++)
    snprintf(list[i], sizeof(list[i]), "%s", h->host_quit_list[i]);
  host_quit_log_event(h, "save", "yes", "saving", source);
  /* Clearing the prompt resets quit guard state; preserve the pre-clear
   * quit metadata for the save_failed/exit logs below. */
  host_prompt_clear(h, "submit");
  if (!host_service_save_all(h, "quit")) {
    host_quit_log_event_fields("save_failed", "yes", "failed", source, kind,
                               restart, message, list, count, total, shown);
    host_quit_state_reset(h);
    return;
  }
  host_quit_log_event_fields("exit", "yes", "saved", source, kind, restart,
                             message, list, count, total, shown);
  host_quit_apply_finish(h, restart, source, keyseq);
}


void host_quit_dirty_no(Host *h, const char *source) {
  int restart = h->host_quit_restart;
  char src[32];
  char keyseq[64];

  snprintf(src, sizeof(src), "%s", h->host_quit_source);
  snprintf(keyseq, sizeof(keyseq), "%s", h->host_quit_keyseq);
  host_quit_log_event(h, "discard", "no", "discarding", src);
  host_prompt_clear(h, "submit");
  host_quit_apply_finish(h, restart, src, keyseq);
  (void)source;
}


int host_quit_save_and_exit(Host *h, int restart, const char *source) {
  const char *src = source && source[0] ? source : "command";

  if (!h)
    return 0;
  if (h->host_prompt_active)
    return 0;
  if (h->svc && !service_client_closed(h->svc)) {
    if (!host_service_save_all(h, src))
      return 0;
  }
  host_quit_complete_no_prompt(h, restart, src, "");
  return 1;
}


/* ---------- save-as / revert-buffer host actions ---------- */

static int host_prompt_is_confirm(const char *kind) {
  return kind &&
         (strcmp(kind, "save-as-overwrite") == 0 ||
          strcmp(kind, "save-overwrite") == 0 ||
          strcmp(kind, "revert-buffer") == 0 ||
          strcmp(kind, "close-buffer") == 0 ||
          strcmp(kind, "vc-apply-reverse") == 0 ||
          strcmp(kind, "vc-commit-add-confirm") == 0 ||
          strcmp(kind, "vc-reset-confirm") == 0 ||
          strcmp(kind, "vc-hub-done-confirm") == 0 ||
          host_processes_confirm_kind(kind) ||
          host_docker_confirm_kind(kind) ||
          host_quit_kind(kind));
}


int host_prompt_is_yesno(const char *kind) {
  return kind && (strcmp(kind, "dir-delete-confirm") == 0 ||
                  strcmp(kind, "code-sessions-delete") == 0 ||
                  strcmp(kind, "code-overview-close-confirm") == 0 ||
                  strcmp(kind, "code-remove-confirm") == 0 ||
                  host_prompt_is_confirm(kind));
}


int host_prompt_is_close_buffer(const char *kind) {
  return kind && strcmp(kind, "close-buffer") == 0;
}


/* Open the single-buffer close confirm with isolated prompt state: reset any
 * quit-guard metadata first so the dialog always uses the close-buffer kind,
 * active-target view id and "Save buffer before closing?" wording. */
void host_close_buffer_prompt_open(Host *h, const char *safe_target,
                                   const char *view_id) {
  if (!h)
    return;
  host_quit_state_reset(h);
  host_prompt_open(h, "close-buffer", safe_target ? safe_target : "",
                   view_id ? view_id : "", "", "");
}


/* Bounded/redacted display+log target for close-buffer prompt/logs: control
 * characters stripped, common credential markers redacted, length capped. */
void host_close_buffer_safe_target(const char *raw, char *out,
                                          size_t cap) {
  char clean[HOST_MESSAGE_TEXT_CAP];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  host_message_clean(raw ? raw : "", clean, sizeof(clean));
  snprintf(out, cap, "%.*s", cap > 1 ? (int)(cap - 1) : 0, clean);
}


void host_close_buffer_result_log(Host *h, const char *phase,
                                         const char *source,
                                         const char *action,
                                         const char *choice,
                                         const char *view, const char *path,
                                         int ok, int response_ok,
                                         const char *code, int no_mutation) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServicePane *p = v ? service_active_pane(v) : NULL;
  char pathbuf[256];
  char viewbuf[128];
  char codebuf[80];
  char focusbuf[128];
  char panebuf[128];

  log_escape_text_limit(path ? path : "", pathbuf, sizeof(pathbuf), 180);
  log_escape_text(view ? view : "", viewbuf, sizeof(viewbuf));
  log_escape_text(code ? code : "", codebuf, sizeof(codebuf));
  log_escape_text(v && v->focus ? v->focus : "", focusbuf,
                  sizeof(focusbuf));
  log_escape_text(p && p->id ? p->id : "", panebuf, sizeof(panebuf));
  printf("info host_close_buffer phase=%s source=%s action=%s choice=%s "
         "view=%s path=\"%s\" ok=%d response_ok=%d code=%s focus=%s pane=%s "
         "seq=%d no_mutation=%d\n",
         phase ? phase : "", source ? source : "", action ? action : "",
         choice ? choice : "", viewbuf, pathbuf, ok, response_ok, codebuf,
         focusbuf, panebuf, v ? v->seq : 0, no_mutation);
  fflush(stdout);
}


int host_close_buffer_send(Host *h, const char *view_id,
                                  const char *safe_path, const char *source,
                                  const char *action, const char *choice) {
  char esc[256];
  char fields[512];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !view_id || !view_id[0]) {
    host_close_buffer_result_log(h, "close", source, action, choice, view_id,
                                 safe_path, 0, 0, "no_target", 1);
    return 0;
  }
  if (json_escape_string(view_id, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
  ok = host_send_window_request(h, "close-buffer", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_close_buffer_result_log(h, "close", source, action, choice, view_id,
                               safe_path, response_ok ? 1 : 0, response_ok,
                               code, response_ok ? 0 : 1);
  if (!ok)
    host_yell(h, "close-buffer", "Close buffer request failed");
  if (response_ok)
    h->redraw_needed = 1;
  return response_ok ? 1 : 0;
}


void host_close_buffer_prompt_discard(Host *h, const char *source) {
  char view[128];
  char target[512];

  if (!h)
    return;
  snprintf(view, sizeof(view), "%s", h->host_prompt_view);
  snprintf(target, sizeof(target), "%s", h->host_prompt_target);
  host_prompt_clear(h, "submit");
  printf("info host_prompt_result kind=close-buffer action=submit choice=no "
         "ok=1 result=discard no_mutation=0\n");
  fflush(stdout);
  (void)host_close_buffer_send(h, view, target, source ? source : "key",
                               "submit", "no");
}


int host_entry_is_file_backed(const ServiceViewEntry *e) {
  return host_entry_is_editable(e) && e->buffer_name && e->buffer_name[0] &&
         e->buffer_name[0] != '*';
}


static void host_save_as_result_log(Host *h, const char *kind,
                                    const char *action, const char *path,
                                    int ok, int response_ok, const char *code,
                                    int overwrite_required) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = v ? service_active_entry(v) : NULL;
  char pathbuf[512];
  char titlebuf[256];
  char echobuf[256];

  log_escape_text(path, pathbuf, sizeof(pathbuf));
  log_escape_text(ae && ae->title ? ae->title : "", titlebuf,
                  sizeof(titlebuf));
  log_escape_text(v && v->echo ? v->echo : "", echobuf, sizeof(echobuf));
  printf("info host_prompt_result kind=%s action=%s path=\"%s\" ok=%d "
         "response_ok=%d response_code=%s overwrite_required=%d "
         "active_title=\"%s\" modified=%d echo=\"%s\" seq=%d\n",
         kind ? kind : "", action ? action : "", pathbuf, ok, response_ok,
         code ? code : "", overwrite_required,
         titlebuf, ae ? ae->modified : 0, echobuf, v ? v->seq : 0);
  fflush(stdout);
}


static int host_send_save_as_request_impl(Host *h, const char *path,
                                          const char *view_id, int overwrite,
                                          const char *prompt_kind,
                                          const char *action) {
  char esc_path[2048];
  char esc_view[256];
  char fields[4096];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !path || !path[0])
    return 0;
  host_shrug_clear(h);
  host_message_echo_clear(h);
  if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"path\":\"%s\",\"overwrite\":%s", esc_path,
           overwrite ? "true" : "false");
  if (view_id && view_id[0] &&
      json_escape_string(view_id, esc_view, sizeof(esc_view)) == 0) {
    size_t used = strlen(fields);

    snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
             esc_view);
  }
  ok = host_send_window_request(h, "save-as", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  if (!overwrite && !response_ok && code && strcmp(code, "file_exists") == 0) {
    host_save_as_result_log(h, prompt_kind, action, path, ok, response_ok,
                            code, 1);
    snprintf(h->host_save_as_path, sizeof(h->host_save_as_path), "%s", path);
    host_prompt_open(h, "save-as-overwrite", path, view_id ? view_id : "",
                     "", "");
    return 1;
  }
  host_save_as_result_log(h, prompt_kind, action, path, ok, response_ok,
                          code, 0);
  if (response_ok) {
    host_input_echo_generation_bump(h);
    h->redraw_needed = 1;
  }
  return 1;
}


static int host_send_save_as_request(Host *h, const char *path,
                                     const char *view_id, int overwrite,
                                     const char *prompt_kind,
                                     const char *action) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int rc;

  if (!h || !h->svc || !path || !path[0])
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  rc = host_send_save_as_request_impl(h, path, view_id, overwrite,
                                      prompt_kind, action);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return rc;
}


static void host_save_result_log(Host *h, const char *source,
                                 const char *action, int overwrite,
                                 const char *path, int ok, int response_ok,
                                 const char *code) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = v ? service_active_entry(v) : NULL;
  char pathbuf[512];
  char titlebuf[256];
  char viewbuf[128];
  const char *shown = path && path[0] ? path
      : (ae && ae->buffer_name && ae->buffer_name[0] ? ae->buffer_name
          : (ae && ae->title ? ae->title : ""));

  log_escape_text(shown, pathbuf, sizeof(pathbuf));
  log_escape_text(ae && ae->title ? ae->title : "", titlebuf,
                  sizeof(titlebuf));
  log_escape_text(ae && ae->id ? ae->id : "", viewbuf, sizeof(viewbuf));
  printf("info host_save_action source=%s action=%s overwrite=%d "
         "path=\"%s\" view=%s ok=%d response_ok=%d response_code=%s "
         "active_title=\"%s\" modified=%d modified_on_disk=%d seq=%d\n",
         source ? source : "", action ? action : "", overwrite, pathbuf,
         viewbuf, ok, response_ok, code ? code : "", titlebuf,
         ae ? ae->modified : 0, ae ? ae->modified_on_disk : 0,
         v ? v->seq : 0);
  fflush(stdout);
}


static int host_send_save_request_impl(Host *h, const char *source,
                                       int overwrite, const char *path) {
  char esc_path[2048];
  char fields[4096];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  host_shrug_clear(h);
  host_message_echo_clear(h);
  fields[0] = '\0';
  if (path && path[0]) {
    if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
      return 0;
    snprintf(fields, sizeof(fields), "\"path\":\"%s\"%s", esc_path,
             overwrite ? ",\"overwrite\":true" : "");
  }
  else if (overwrite)
    snprintf(fields, sizeof(fields), "\"overwrite\":true");
  ok = host_send_window_request(h, "save", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_save_result_log(h, source, overwrite ? "overwrite" : "request",
                       overwrite, path, ok, response_ok, code);
  if (!overwrite && !response_ok && code &&
      strcmp(code, "file_changed_on_disk") == 0) {
    const ServiceViewEntry *cur = host_focused_entry(h);
    const char *target = path && path[0] ? path
        : (cur && cur->buffer_name && cur->buffer_name[0]
              ? cur->buffer_name : (cur && cur->title ? cur->title : ""));
    char targetbuf[512];
    char esc_target[512];
    char esc_view[128];
    const char *view = cur && cur->id ? cur->id : "";

    log_escape_text_limit(target, targetbuf, sizeof(targetbuf), 180);
    log_escape_text(target, esc_target, sizeof(esc_target));
    log_escape_text(view, esc_view, sizeof(esc_view));
    printf("info host_save_conflict action=prompt source=%s view=%s "
           "path=\"%s\" code=file_changed_on_disk overwrite_required=1\n",
           source ? source : "", esc_view, targetbuf);
    fflush(stdout);
    host_prompt_open(h, "save-overwrite", target, view, "", "");
    return 1;
  }
  if (response_ok) {
    host_input_echo_generation_bump(h);
    h->redraw_needed = 1;
  }
  return ok;
}


int host_send_save_request(Host *h, const char *source, int overwrite,
                           const char *path) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int rc;

  if (!h || !h->svc)
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  rc = host_send_save_request_impl(h, source, overwrite, path);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return rc;
}


static void host_revert_result_log(Host *h, const char *kind,
                                   const char *action, int old_modified,
                                   int ok, int response_ok, const char *code) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = v ? service_active_entry(v) : NULL;
  char titlebuf[256];
  char echobuf[256];

  log_escape_text(ae && ae->title ? ae->title : "", titlebuf,
                  sizeof(titlebuf));
  log_escape_text(v && v->echo ? v->echo : "", echobuf, sizeof(echobuf));
  printf("info host_prompt_result kind=%s action=%s ok=%d response_ok=%d "
         "response_code=%s old_modified=%d active_title=\"%s\" modified=%d "
         "point=%d echo=\"%s\" seq=%d\n",
         kind ? kind : "", action ? action : "", ok, response_ok,
         code ? code : "", old_modified, titlebuf,
         ae ? ae->modified : 0, v ? v->point : 0, echobuf, v ? v->seq : 0);
  fflush(stdout);
}


static int host_send_revert_request_impl(Host *h, const char *view_id,
                                         int old_modified,
                                         const char *prompt_kind,
                                         const char *action) {
  char esc_view[256];
  char fields[512];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  host_shrug_clear(h);
  host_message_echo_clear(h);
  fields[0] = '\0';
  if (view_id && view_id[0] &&
      json_escape_string(view_id, esc_view, sizeof(esc_view)) == 0)
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc_view);
  ok = host_send_window_request(h, "revert-buffer", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_revert_result_log(h, prompt_kind, action, old_modified, ok,
                         response_ok, code);
  if (response_ok) {
    host_input_echo_generation_bump(h);
    h->redraw_needed = 1;
  }
  return 1;
}


static int host_send_revert_request(Host *h, const char *view_id,
                                    int old_modified, const char *prompt_kind,
                                    const char *action) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int rc;

  if (!h || !h->svc)
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  rc = host_send_revert_request_impl(h, view_id, old_modified, prompt_kind,
                                     action);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return rc;
}


int host_open_save_as_prompt(Host *h) {
  const ServiceViewEntry *e;
  char default_path[1024];
  char default_dir[1024];
  char esc_path[256];
  char esc_dir[256];
  char esc_view[128];
  const char *slash;

  if (!h || !h->svc)
    return 0;
  e = host_focused_entry(h);
  if (!host_entry_is_editable(e) || !e->id || !e->id[0]) {
    if (host_entry_is_output(e) && e->id && e->id[0]) {
      char viewbuf[160];

      log_escape_text(e->id, viewbuf, sizeof(viewbuf));
      printf("info host_save_as_action action=open source=key ok=0 view=%s "
             "reason=not_file_buffer no_mutation=1\n", viewbuf);
      fflush(stdout);
      host_yell(h, "key", "Output buffer is not a file");
      return 0;
    }
    printf("info host_save_as_action action=open source=key ok=0 "
           "reason=not_editable\n");
    fflush(stdout);
    return 0;
  }
  default_path[0] = '\0';
  if (e->buffer_name && e->buffer_name[0] && e->buffer_name[0] != '*') {
    slash = strrchr(e->buffer_name, '/');
    snprintf(default_path, sizeof(default_path), "%s",
             slash ? slash + 1 : e->buffer_name);
  }
  else
    snprintf(default_path, sizeof(default_path), ".");
  (void)host_entry_current_dir(h, e, default_dir, sizeof(default_dir));
  if (!default_dir[0])
    snprintf(default_dir, sizeof(default_dir), ".");
  host_prompt_open(h, "save-as", "", e->id, "", default_path);
  log_escape_text(default_path, esc_path, sizeof(esc_path));
  log_escape_text(default_dir, esc_dir, sizeof(esc_dir));
  log_escape_text(e->id, esc_view, sizeof(esc_view));
  printf("info host_save_as_action action=open ok=1 view=%s default=\"%s\" "
         "default_dir=\"%s\"\n",
         esc_view, esc_path, esc_dir);
  fflush(stdout);
  return 1;
}


static int host_service_revert_action_impl(Host *h, const char *source) {
  const ServiceViewEntry *e;
  const char *path;
  char pathbuf[512];
  char viewbuf[128];

  e = host_focused_entry(h);
  if (host_entry_is_markdown(e))
    return host_markdown_reload(h, source ? source : "key");
  if (!host_entry_is_editable(e) || !e->id || !e->id[0]) {
    if (host_entry_is_output(e) && e->id && e->id[0]) {
      char viewbuf[160];

      log_escape_text(e->id, viewbuf, sizeof(viewbuf));
      printf("info host_revert_action action=open source=%s ok=0 view=%s "
             "reason=not_file_buffer no_mutation=1\n",
             source ? source : "", viewbuf);
      fflush(stdout);
      host_yell(h, source ? source : "key", "Output buffer is not a file");
      return 1;
    }
    printf("info host_revert_action action=open source=%s ok=0 "
           "reason=not_editable\n",
           source ? source : "");
    fflush(stdout);
    return 1;
  }
  path = e->buffer_name && e->buffer_name[0]
             ? e->buffer_name
             : (e->title ? e->title : "");
  log_escape_text(path, pathbuf, sizeof(pathbuf));
  log_escape_text(e->id, viewbuf, sizeof(viewbuf));
  if (e->modified) {
    host_prompt_open(h, "revert-buffer", path, e->id, "", "");
    printf("info host_revert_action action=confirm source=%s ok=1 view=%s "
           "path=\"%s\"\n",
           source ? source : "", viewbuf, pathbuf);
    fflush(stdout);
    return 1;
  }
  return host_send_revert_request(h, e->id, 0, "revert-buffer", "direct");
}


int host_service_revert_action(Host *h, const char *source) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int rc;

  if (!h || !h->svc)
    return 0;
  host_shrug_clear(h);
  host_message_echo_clear(h);
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  rc = host_service_revert_action_impl(h, source);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return rc;
}


int host_open_session_picker(Host *h) {
  const ServiceView *v;
  int active;
  const char *active_id = "";

  if (!h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (v->n_sessions <= 0) {
    host_service_focus_log(h, "picker", "", "", 0, "", "no_sessions",
                           v->seq, 1);
    host_session_switch_log(h, "picker", "", "", 0, "", "no_sessions",
                            v->seq, 1);
    return 0;
  }
  active = host_active_session_index(v);
  if (active >= 0 && v->sessions[active].id)
    active_id = v->sessions[active].id;
  host_prompt_open(h, "session-picker", "", "", active_id, "");
  return 1;
}


void host_prompt_open_question(Host *h, const ServiceViewEntry *e) {
  const ServiceQuestion *src = NULL;
  int i;

  if (!e || !e->pending_question || !e->pending_question[0] ||
      !e->session_id || !e->session_id[0])
    return;
  host_prompt_open(h, "question-answer", e->pending_question,
                   e->id ? e->id : "", e->session_id, "");
  if (e->pending_question_data.id && e->pending_question_data.id[0])
    src = &e->pending_question_data;
  else {
    for (i = 0; i < e->n_questions; i++) {
      if (e->questions[i].id &&
          strcmp(e->questions[i].id, e->pending_question) == 0) {
        src = &e->questions[i];
        break;
      }
    }
    if (!src && e->n_questions > 0)
      src = &e->questions[0];
  }
  if (src)
    host_question_copy(&h->host_prompt_question, src);
}


/* Prompts whose input is intentionally multi-line (Code Prompt/Steer and
 * the New Code Session title): paste keeps line breaks and the panel grows
 * like A-j/C-j newlines. Other editable prompts remain single-line. */
static int host_prompt_is_multiline_kind(const Host *h) {
  return h && (strcmp(h->host_prompt_kind, "code-new") == 0 ||
               strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
               strcmp(h->host_prompt_kind, "code-steer") == 0);
}


int host_prompt_is_editable_kind(const Host *h) {
  if (!h || (!h->host_prompt_active && !h->code_new_editing))
    return 0;
  if (host_prompt_is_yesno(h->host_prompt_kind))
    return 0;
  if (strcmp(h->host_prompt_kind, "describe-key") == 0 ||
      strcmp(h->host_prompt_kind, "goto-picker") == 0 ||
      strcmp(h->host_prompt_kind, "open-recent") == 0 ||
      strcmp(h->host_prompt_kind, "search-results") == 0 ||
      strcmp(h->host_prompt_kind, "references-list") == 0 ||
      strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
      strcmp(h->host_prompt_kind, "code-model-picker") == 0)
    return 0;
  return 1;
}


static int host_prompt_editor_init(Host *h, const char *text,
                                   size_t cursor) {
  SliceResult res;
  const char *args[1];
  char pbuf[32];
  size_t len;
  size_t point;

  if (!h)
    return 0;
  if (h->prompt_editor) {
    slice_free(h->prompt_editor);
    h->prompt_editor = NULL;
  }
  h->host_prompt_quote_pending = 0;
  h->host_prompt_quote_universal_arg = 0;
  h->prompt_editor = slice_new(NULL);
  if (!h->prompt_editor)
    return 0;
  slice_result_init(&res);
  if (!slice_open_text(h->prompt_editor, "*prompt*", text ? text : "",
                       &res)) {
    slice_result_free(&res);
    slice_free(h->prompt_editor);
    h->prompt_editor = NULL;
    return 0;
  }
  slice_result_free(&res);
  len = strlen(text ? text : "");
  point = cursor > len ? len : cursor;
  snprintf(pbuf, sizeof(pbuf), "%zu", point);
  args[0] = pbuf;
  slice_result_init(&res);
  (void)slice_command(h->prompt_editor, "set-point", args, 1, &res);
  slice_result_free(&res);
  return 1;
}


static void host_prompt_editor_apply_text(Host *h, const char *text,
                                          size_t cursor) {
  SliceResult res;
  const char *args[2];
  char pbuf[32];
  size_t len;
  size_t point;

  if (!h || !h->prompt_editor)
    return;
  len = strlen(text ? text : "");
  point = cursor > len ? len : cursor;
  snprintf(pbuf, sizeof(pbuf), "%zu", point);
  args[0] = text ? text : "";
  args[1] = pbuf;
  slice_result_init(&res);
  (void)slice_command(h->prompt_editor, "set-text", args, 2, &res);
  slice_result_free(&res);
}


static void host_prompt_note_partial(Host *h) {
  if (h && h->canvas_valid && host_partial_redraw_allowed(h))
    h->redraw_partial_ok = 1;
}

void host_prompt_set_text(Host *h, const char *text, size_t cursor) {
  size_t len;

  if (!h)
    return;
  snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
           text ? text : "");
  len = strlen(h->host_prompt_text);
  if (cursor > len)
    cursor = len;
  h->host_prompt_cursor = cursor;
  h->host_prompt_page_goal_col = 0;
  h->host_prompt_page_goal_valid = 0;
  host_prompt_note_partial(h);
  if (!host_prompt_is_editable_kind(h))
    return;
  if (!h->prompt_editor)
    (void)host_prompt_editor_init(h, h->host_prompt_text, cursor);
  else
    host_prompt_editor_apply_text(h, h->host_prompt_text, cursor);
  if (h->host_prompt_active && !h->host_prompt_restoring)
    (void)host_prompt_draft_sync(h, 0);
}


static int host_prompt_editor_ensure(Host *h) {
  if (!h || !host_prompt_is_editable_kind(h))
    return 0;
  if (!h->prompt_editor)
    return host_prompt_editor_init(h, h->host_prompt_text,
                                   h->host_prompt_cursor);
  if (strcmp(slice_current_text(h->prompt_editor), h->host_prompt_text) != 0)
    host_prompt_editor_apply_text(h, h->host_prompt_text,
                                  h->host_prompt_cursor);
  return 1;
}


/* Prompt text stays bounded at HOST_PROMPT_TEXT_CAP without splitting a UTF-8
 * sequence; Code Prompt/Steer paste/submit share the service's 64 KiB bound. */
static void host_prompt_editor_cap(Host *h) {
  SliceCore *ed;
  const char *t;
  const char *args[2];
  char buf[sizeof(h->host_prompt_text)];
  char pbuf[32];
  SliceResult res;
  size_t len;
  size_t keep;
  size_t point;
  const size_t max = sizeof(h->host_prompt_text) - 1;

  if (!h || !h->prompt_editor)
    return;
  ed = h->prompt_editor;
  t = slice_current_text(ed);
  if (!t)
    t = "";
  len = strlen(t);
  if (len <= max)
    return;
  keep = max;
  while (keep > 0 && (((unsigned char)t[keep]) & 0xc0) == 0x80)
    keep--;
  memcpy(buf, t, keep);
  buf[keep] = '\0';
  point = slice_point(ed);
  if (point > keep)
    point = keep;
  snprintf(pbuf, sizeof(pbuf), "%zu", point);
  args[0] = buf;
  args[1] = pbuf;
  slice_result_init(&res);
  (void)slice_command(ed, "set-text", args, 2, &res);
  slice_result_free(&res);
}


static void host_prompt_editor_pull(Host *h) {
  const char *t;
  size_t len;

  if (!h || !h->prompt_editor)
    return;
  t = slice_current_text(h->prompt_editor);
  if (!t)
    t = "";
  snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s", t);
  len = strlen(h->host_prompt_text);
  h->host_prompt_cursor = slice_point(h->prompt_editor);
  if (h->host_prompt_cursor > len)
    h->host_prompt_cursor = len;
}


typedef struct {
  char text[HOST_PROMPT_TEXT_CAP];
  size_t cursor;
  int has_mark;
  int mark_active;
  size_t mark;
} HostPromptEditorSnap;


static void host_prompt_editor_snapshot(Host *h, HostPromptEditorSnap *s) {
  snprintf(s->text, sizeof(s->text), "%s", h->host_prompt_text);
  s->cursor = h->host_prompt_cursor;
  s->has_mark = h->prompt_editor ? slice_has_mark(h->prompt_editor) : 0;
  s->mark_active =
      h->prompt_editor ? slice_mark_active(h->prompt_editor) : 0;
  s->mark = h->prompt_editor ? slice_mark(h->prompt_editor) : 0;
}


static void host_prompt_editor_after(Host *h, const HostPromptEditorSnap *old) {
  int text_changed;
  int cursor_changed;
  int mark_changed;
  int has_mark;
  int mark_active;
  size_t mark;

  host_prompt_editor_cap(h);
  host_prompt_editor_pull(h);
  text_changed = strcmp(old->text, h->host_prompt_text) != 0;
  cursor_changed = old->cursor != h->host_prompt_cursor;
  has_mark = h->prompt_editor ? slice_has_mark(h->prompt_editor) : 0;
  mark_active = h->prompt_editor ? slice_mark_active(h->prompt_editor) : 0;
  mark = h->prompt_editor ? slice_mark(h->prompt_editor) : 0;
  mark_changed = old->has_mark != has_mark ||
                 old->mark_active != mark_active ||
                 (has_mark && old->mark != mark);
  if (text_changed) {
    h->host_prompt_history_index = -1;
    h->host_prompt_page_goal_col = 0;
    h->host_prompt_page_goal_valid = 0;
    host_execute_selection_reset(h);
  }
  if (text_changed || cursor_changed || mark_changed) {
    host_prompt_log(h, "edit");
    if (text_changed) {
      host_symbols_note_prompt_edit(h);
      host_file_prompt_refresh(h, "edit");
    }
    if (h->code_new_editing && !h->host_prompt_active)
      host_code_new_push_state(h, "edit");
    h->redraw_needed = 1;
    if (host_prompt_draft_kind_ok(h->host_prompt_kind))
      (void)host_prompt_draft_sync(h, 0);
  }
}


static void host_prompt_editor_insert_text(Host *h, const char *text) {
  HostPromptEditorSnap snap;
  SliceResult res;
  char tmp[sizeof(h->host_prompt_text)];
  size_t len;
  size_t cap;
  size_t avail;
  size_t n;

  if (!h || !text || !text[0])
    return;
  h->host_prompt_page_goal_col = 0;
  h->host_prompt_page_goal_valid = 0;
  if (!host_prompt_editor_ensure(h))
    return;
  host_prompt_editor_snapshot(h, &snap);
  len = strlen(slice_current_text(h->prompt_editor));
  cap = sizeof(h->host_prompt_text) - 1;
  avail = len < cap ? cap - len : 0;
  if (avail == 0)
    return;
  n = strlen(text);
  if (n > avail) {
    n = avail;
    /* Never split a multi-byte UTF-8 sequence at the prompt text cap. */
    while (n > 0 && (((unsigned char)text[n] & 0xc0) == 0x80))
      n--;
  }
  if (n == 0)
    return;
  memcpy(tmp, text, n);
  tmp[n] = '\0';
  slice_result_init(&res);
  (void)slice_insert(h->prompt_editor, tmp, &res);
  slice_result_free(&res);
  host_prompt_editor_after(h, &snap);
}

/* Bred self-insert / quoted-insert with a universal argument repeats the
 * inserted key sequence: C-u x inserts xxxx in a single edit. */
static void host_prompt_editor_insert_repeat(Host *h, const char *text,
                                             int reps) {
  size_t len;
  size_t total;
  char *buf;
  size_t i;

  if (!h || !text || !text[0])
    return;
  if (reps < 1)
    reps = 1;
  if (reps > 4096)
    reps = 4096;
  len = strlen(text);
  if (len == 0)
    return;
  if ((size_t)reps > (sizeof(h->host_prompt_text) - 1) / len)
    reps = (int)((sizeof(h->host_prompt_text) - 1) / len);
  if (reps < 1)
    return;
  total = len * (size_t)reps;
  buf = malloc(total + 1);
  if (!buf)
    return;
  for (i = 0; i < (size_t)reps; i++)
    memcpy(buf + i * len, text, len);
  buf[total] = '\0';
  host_prompt_editor_insert_text(h, buf);
  free(buf);
}


static void host_prompt_ring_snapshot(Host *h, char *head, size_t cap,
                                      size_t *len, int *count) {
  const char *p = "";
  size_t l = 0;

  if (h && h->prompt_editor)
    p = slice_kill_ring_head(h->prompt_editor, &l);
  if (!p)
    p = "";
  if (count)
    *count = h && h->prompt_editor ? slice_kill_ring_count(h->prompt_editor)
                                   : 0;
  if (len)
    *len = l;
  if (cap > 0) {
    size_t copy = l < cap - 1 ? l : cap - 1;

    memcpy(head, p, copy);
    head[copy] = '\0';
  }
}


static void host_prompt_editor_sync_clipboard(Host *h, const char *action,
                                              int log_empty,
                                              const char *old_head,
                                              size_t old_len,
                                              int old_count) {
  const char *head = "";
  size_t new_len = 0;
  int new_count;
  int changed;

  if (!h || !h->prompt_editor || !action)
    return;
  head = slice_kill_ring_head(h->prompt_editor, &new_len);
  if (!head)
    head = "";
  new_count = slice_kill_ring_count(h->prompt_editor);
  changed = old_len != new_len || new_count != old_count ||
            (new_len > 0 &&
             strncmp(old_head ? old_head : "", head, new_len) != 0);
  if (changed && new_len > 0 &&
      host_clipboard_prompt_set(h, head, new_len, action, "key"))
    return;
  if (log_empty && !changed)
    host_clipboard_prompt_empty(action, "key");
}


static int host_prompt_clear_active_region(Host *h) {
  HostPromptEditorSnap snap;
  SliceResult res;

  if (!h || !h->prompt_editor || !host_prompt_is_editable_kind(h))
    return 0;
  if (!slice_mark_active(h->prompt_editor))
    return 0;
  host_prompt_editor_snapshot(h, &snap);
  slice_result_init(&res);
  (void)slice_command(h->prompt_editor, "unset-mark", NULL, 0, &res);
  slice_result_free(&res);
  host_prompt_editor_after(h, &snap);
  return 1;
}


static int host_prompt_quote_key(Host *h, const char *seq) {
  int reps = h->host_prompt_quote_universal_arg;

  h->host_prompt_quote_pending = 0;
  h->host_prompt_quote_universal_arg = 0;
  if (!seq || !seq[0])
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0)
    return 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, "SPC") == 0 ||
      strcmp(seq, " ") == 0) {
    host_prompt_editor_insert_repeat(h, " ", reps);
    return 1;
  }
  if (seq[0] && !seq[1] && (unsigned char)seq[0] >= 32 &&
      (unsigned char)seq[0] < 127) {
    host_prompt_editor_insert_repeat(h, seq, reps);
    return 1;
  }
  return 1;
}


/* Validate one UTF-8 sequence at s (rem bytes available); returns byte length
 * or 0 for invalid/truncated input. */
static size_t host_prompt_utf8_seq(const unsigned char *s, size_t rem) {
  unsigned char c;

  if (!rem)
    return 0;
  c = s[0];
  if (c < 0x80)
    return 1;
  if (c >= 0xc2 && c <= 0xdf) {
    if (rem < 2 || (s[1] & 0xc0) != 0x80)
      return 0;
    return 2;
  }
  if (c >= 0xe0 && c <= 0xef) {
    if (rem < 3 || (s[1] & 0xc0) != 0x80 || (s[2] & 0xc0) != 0x80)
      return 0;
    if (c == 0xe0 && s[1] < 0xa0)
      return 0;
    if (c == 0xed && s[1] >= 0xa0)
      return 0;
    return 3;
  }
  if (c >= 0xf0 && c <= 0xf4) {
    if (rem < 4 || (s[1] & 0xc0) != 0x80 || (s[2] & 0xc0) != 0x80 ||
        (s[3] & 0xc0) != 0x80)
      return 0;
    if (c == 0xf0 && s[1] < 0x90)
      return 0;
    if (c == 0xf4 && s[1] >= 0x90)
      return 0;
    return 4;
  }
  return 0;
}


static void host_prompt_normalize_paste(const char *in, size_t inlen,
                                        char *out, size_t cap,
                                        size_t *outlen, int *truncated,
                                        int preserve_newlines) {
  const unsigned char *p = (const unsigned char *)in;
  size_t i = 0;
  size_t o = 0;
  int prev_control = 0;

  if (outlen)
    *outlen = 0;
  if (truncated)
    *truncated = 0;
  if (!out || cap == 0) {
    if (truncated)
      *truncated = inlen > 0 ? 1 : 0;
    return;
  }
  while (i < inlen) {
    size_t seq = host_prompt_utf8_seq(p + i, inlen - i);
    int control = 0;

    if (seq == 0) {
      /* Invalid/truncated UTF-8 byte: replace with one '?' and continue. */
      if (o + 1 > cap) {
        if (truncated)
          *truncated = 1;
        break;
      }
      out[o++] = '?';
      prev_control = 0;
      i++;
      continue;
    }
    if (seq == 1 && preserve_newlines &&
        (p[i] == '\n' || p[i] == '\r')) {
      /* Multi-line prompts keep line breaks: CRLF/CR normalize to LF so
       * pasted text grows the prompt panel like A-j/C-j newlines. */
      if (o + 1 > cap) {
        if (truncated)
          *truncated = 1;
        break;
      }
      out[o++] = '\n';
      prev_control = 0;
      i += (p[i] == '\r' && i + 1 < inlen && p[i + 1] == '\n') ? 2 : 1;
      continue;
    }
    if (seq == 1) {
      unsigned char c = p[i];

      control = c < 0x20 || c == 0x7f;
    }
    else if (seq == 2 && p[i] == 0xc2 && p[i + 1] >= 0x80 &&
             p[i + 1] <= 0x9f) {
      /* C1 control range U+0080..U+009F. */
      control = 1;
    }
    if (control) {
      if (!prev_control) {
        if (o + 1 > cap) {
          if (truncated)
            *truncated = 1;
          break;
        }
        out[o++] = ' ';
      }
      prev_control = 1;
    }
    else {
      if (o + seq > cap) {
        if (truncated)
          *truncated = 1;
        break;
      }
      memcpy(out + o, p + i, seq);
      o += seq;
      prev_control = 0;
    }
    i += seq;
  }
  out[o] = '\0';
  if (outlen)
    *outlen = o;
}


static int host_prompt_paste_impl(Host *h, int primary, const char *source) {
  char *src = NULL;
  char *allocated = NULL;
  size_t srclen = 0;
  const char *origin = "none";
  const char *mime = "";
  const char *srcname = source ? source : (primary ? "pointer" : "key");
  char norm[HOST_PROMPT_TEXT_CAP];
  size_t normlen = 0;
  size_t len;
  size_t avail;
  int truncated = 0;
  int read_ok = 0;

  if (!host_prompt_editor_ensure(h)) {
    printf("info host_prompt_paste kind=%s source=%s origin=none "
           "action=paste ok=0 bytes=0 inserted=0 truncated=0 "
           "reason=no_editor\n",
           h->host_prompt_kind, srcname);
    fflush(stdout);
    return 0;
  }
  if (primary) {
    read_ok = host_clipboard_primary_read(h, &allocated, &srclen, &origin,
                                          &mime);
    if (read_ok) {
      src = allocated;
    }
  }
  else {
    read_ok = host_clipboard_prompt_read(h, &src, &srclen, &origin);
    if (!read_ok)
      src = NULL;
  }
  if (!read_ok || !src || srclen == 0) {
    if (!primary) {
      size_t head_len = 0;
      const char *head = slice_kill_ring_head(h->prompt_editor, &head_len);

      if (head && head_len > 0) {
        HostPromptEditorSnap snap;
        SliceResult res;
        size_t before = strlen(slice_current_text(h->prompt_editor));
        size_t after;

        host_prompt_editor_snapshot(h, &snap);
        slice_result_init(&res);
        (void)slice_key(h->prompt_editor, "C-y", &res);
        slice_result_free(&res);
        host_prompt_editor_after(h, &snap);
        after = strlen(h->host_prompt_text);
        printf("info host_prompt_paste kind=%s source=%s "
               "origin=prompt-kill-ring action=paste ok=1 bytes=%zu "
               "inserted=%zu truncated=0 cursor=%zu\n",
               h->host_prompt_kind, srcname, head_len,
               after >= before ? after - before : 0, h->host_prompt_cursor);
        fflush(stdout);
        return 1;
      }
    }
    printf("info host_prompt_paste kind=%s source=%s origin=%s action=paste "
           "ok=0 bytes=0 inserted=0 truncated=0 reason=%s\n",
           h->host_prompt_kind, srcname,
           origin && origin[0] && strcmp(origin, "none") != 0 ? origin
                                                               : "none",
           primary ? "no_primary" : "no_clipboard");
    fflush(stdout);
    return 0;
  }
  len = strlen(slice_current_text(h->prompt_editor));
  {
    size_t max = sizeof(h->host_prompt_text) - 1;
    avail = len < max ? max - len : 0;
  }
  host_prompt_normalize_paste(src, srclen, norm, avail, &normlen,
                              &truncated,
                              host_prompt_is_multiline_kind(h));
  if (normlen == 0) {
    printf("info host_prompt_paste kind=%s source=%s origin=%s action=paste "
           "ok=0 bytes=%zu inserted=0 truncated=%d reason=%s\n",
           h->host_prompt_kind, srcname,
           origin ? origin : "none", srclen,
           truncated ? 1 : 0, avail == 0 ? "prompt_full" : "empty");
    fflush(stdout);
    if (allocated)
      free(allocated);
    return 0;
  }
  {
    HostPromptEditorSnap snap;
    SliceResult res;
    size_t head_len = 0;
    const char *head = slice_kill_ring_head(h->prompt_editor, &head_len);
    int use_yank = head && head_len == normlen &&
                   memcmp(head, norm, normlen) == 0;
    const char *args[1];

    host_prompt_editor_snapshot(h, &snap);
    args[0] = norm;
    slice_result_init(&res);
    if (use_yank)
      (void)slice_command(h->prompt_editor, "yank", NULL, 0, &res);
    else
      (void)slice_command(h->prompt_editor, "yank-text", args, 1, &res);
    slice_result_free(&res);
    host_prompt_editor_after(h, &snap);
  }
  printf("info host_prompt_paste kind=%s source=%s origin=%s action=paste "
         "ok=1 bytes=%zu inserted=%zu truncated=%d cursor=%zu\n",
         h->host_prompt_kind, srcname, origin ? origin : "none", srclen,
         normlen, truncated ? 1 : 0, h->host_prompt_cursor);
  fflush(stdout);
  if (allocated)
    free(allocated);
  return 1;
}

static void host_prompt_paste(Host *h) {
  (void)host_prompt_paste_impl(h, 0, "key");
}

/* Middle-click PRIMARY paste into an editable prompt/overlay at its cursor:
 * bounded/normalized via the existing prompt editor paste path, never falls
 * back to the prompt kill ring, and no-ops on yes/no/non-editable pickers. */
int host_prompt_paste_primary(Host *h, const char *source) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int ok;
  int code_new;

  if (!h)
    return 0;
  code_new = !h->host_prompt_active && host_code_new_focused(h);
  if (!h->host_prompt_active && !code_new)
    return 0;
  if (!host_prompt_is_editable_kind(h))
    return 0;
  if (code_new) {
    /* The mount checklist keeps the title editor available while title focus
     * is active; middle-click on the focused checklist itself is a no-op. */
    if (h->host_prompt_mounts_focus && host_prompt_code_mounts_active(h))
      return 0;
  }
  else if (host_prompt_code_mounts_active(h)) {
    return 0;
  }
  host_shrug_clear(h);
  host_message_echo_clear(h);
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  ok = host_prompt_paste_impl(h, 1, source ? source : "pointer");
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return ok;
}

/* New Code Session draft/title input geometry: the text field sits 4*s inside
 * the pane edges (matching the prompt fill inset) and soft-wraps at the
 * resulting display width. */
static void host_code_new_text_x_bounds(const Host *h, int x0, int x1,
                                        int *out_x0, int *out_x1) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int tx0 = x0 + 4 * s;
  int tx1 = x1 - 4 * s;

  if (tx1 <= tx0) {
    tx0 = x0;
    tx1 = x1;
  }
  if (out_x0)
    *out_x0 = tx0;
  if (out_x1)
    *out_x1 = tx1;
}

static int host_code_new_input_cols(const Host *h, int x0, int x1) {
  int s = h && h->scale > 0 ? h->scale : 1;
  double cw = h && h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  int tx0 = 0;
  int tx1 = 0;
  int cols;

  host_code_new_text_x_bounds(h, x0, x1, &tx0, &tx1);
  cols = (int)floor((double)(tx1 - tx0) / cw);
  if (cols < 1)
    cols = 1;
  return cols;
}

static void host_code_new_pane_x_bounds(const Host *h,
                                        const ServicePane *p, int *out_x0,
                                        int *out_x1) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int win_w = h && h->width > 0 ? h->width * s : 0;
  int x0;
  int x1;

  if (!h) {
    if (out_x0)
      *out_x0 = 0;
    if (out_x1)
      *out_x1 = 1;
    return;
  }
  if (p) {
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
  }
  else {
    x0 = h->margin_px;
    x1 = win_w > 0 ? win_w - h->margin_px : x0 + 1;
  }
  if (x0 < 0)
    x0 = 0;
  if (win_w > 0 && x1 > win_w)
    x1 = win_w;
  if (x1 <= x0)
    x1 = x0 + 1;
  if (out_x0)
    *out_x0 = x0;
  if (out_x1)
    *out_x1 = x1;
}

typedef struct {
  int mounts_active;
  int base_row;
  int content_rows;
  int input_cols;
  int input_rows;
  int input_max_rows;
  int wrap_rows;
  int cursor_line;
  int cursor_col;
  int header_row;
  int first_row;
  int item_rows;
  int grid_rows;
  int cols;
  int cell_cols;
  int mount_x0;
  int mount_cell_w;
  int overflow;
  int scroll;
  int count;
} HostCodeNewLayout;

/* Display columns for one mount checklist item (marker + label + optional
 * read-only suffix). Labels are bounded/shortened the same way as drawing so
 * the chosen grid columns never overlap. */
static int host_code_new_mount_item_cols(const Host *h, int i) {
  char text[HOST_CODE_MOUNT_LABEL_CAP + 64];
  const char *label = "";
  int len;

  if (h && i >= 0 && i < HOST_CODE_MOUNTS_CAP)
    label = h->host_prompt_mounts_label[i];
  snprintf(text, sizeof(text), "%.160s", label);
  len = display_width_segment(text, strlen(text), NULL);
  return 2 + len + (h && h->host_prompt_mounts_ro[i] ? 2 + 9 : 0);
}

/* Mount checklist grid geometry: pack as many full-width item cells across
 * the pane as fit, so short mount lists stay on one row instead of one item
 * per row. */
static void host_code_new_mount_grid(const Host *h, int x0, int x1,
                                     int *out_cols, int *out_cell_cols,
                                     int *out_grid_rows) {
  int s = h && h->scale > 0 ? h->scale : 1;
  double cw = h && h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  int start_x = x0 + 4 * s;
  int usable = (int)floor((double)(x1 - start_x) / cw);
  int count = h ? h->host_prompt_mounts_count : 0;
  int max_item = 0;
  int cols;
  int cell_cols;
  int grid_rows;
  int i;

  if (usable < 1)
    usable = 1;
  if (count < 0)
    count = 0;
  for (i = 0; i < count && i < HOST_CODE_MOUNTS_CAP; i++) {
    int w = host_code_new_mount_item_cols(h, i);

    if (w > max_item)
      max_item = w;
  }
  if (count <= 0) {
    cols = 1;
    cell_cols = usable;
    grid_rows = 1;
  }
  else {
    int natural = max_item + 2; /* leave two display columns between cells */

    cols = usable / natural;
    if (cols < 1)
      cols = 1;
    if (cols > count)
      cols = count;
    cell_cols = cols > 1 ? usable / cols : usable;
    if (cols > 1 && cell_cols < max_item)
      cell_cols = max_item;
    grid_rows = (count + cols - 1) / cols;
  }
  if (out_cols)
    *out_cols = cols;
  if (out_cell_cols)
    *out_cell_cols = cell_cols;
  if (out_grid_rows)
    *out_grid_rows = grid_rows;
}

/* Shared New Code Session prompt/mount layout. The prompt grows to its full
 * wrapped height up to the pane's remaining rows; when mounts are active all
 * mount grid rows (header + every row needed for the column grid) are
 * preserved, so the prompt scrolls rather than clipping mount rows. */
static int host_code_new_layout(Host *h, int x0, int x1, int content_rows,
                                HostCodeNewLayout *out) {
  const char *text;
  size_t len;
  size_t cursor;
  int s;
  double cw;
  int rows_left;
  int input_max;

  if (!h || !out || content_rows < 1)
    return 0;
  memset(out, 0, sizeof(*out));
  s = h->scale > 0 ? h->scale : 1;
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  out->content_rows = content_rows;
  out->base_row = content_rows > 1 ? 1 : 0;
  out->input_cols = host_code_new_input_cols(h, x0, x1);
  out->mounts_active = host_prompt_code_mounts_active(h) ? 1 : 0;
  if (out->mounts_active) {
    out->count = h->host_prompt_mounts_count;
    if (out->count < 0)
      out->count = 0;
    host_code_new_mount_grid(h, x0, x1, &out->cols, &out->cell_cols,
                             &out->grid_rows);
    out->mount_x0 = x0 + 4 * s;
    out->mount_cell_w = (int)llround((double)out->cell_cols * cw);
    if (out->mount_cell_w < 1)
      out->mount_cell_w = 1;
  }
  else {
    out->cols = 1;
    out->cell_cols = 1;
    out->grid_rows = 0;
    out->count = 0;
  }
  rows_left = content_rows - out->base_row;
  if (rows_left < 1)
    rows_left = 1;
  input_max = rows_left;
  if (out->mounts_active) {
    /* Keep the separator row, the Mounts header, and every grid row of the
     * mount checklist visible when the prompt grows. */
    input_max = content_rows - out->base_row - 2 - out->grid_rows;
    if (input_max < 1)
      input_max = 1;
    if (input_max > rows_left)
      input_max = rows_left;
  }
  out->input_max_rows = input_max;
  text = h->host_prompt_text;
  len = strlen(text);
  out->wrap_rows = host_prompt_visual_row_count(text, len, out->input_cols);
  if (out->wrap_rows < 1)
    out->wrap_rows = 1;
  out->input_rows = out->wrap_rows;
  if (out->input_rows > input_max)
    out->input_rows = input_max;
  if (out->input_rows < 1)
    out->input_rows = 1;
  cursor = h->host_prompt_cursor <= len ? h->host_prompt_cursor : len;
  host_prompt_visual_cursor(text, len, out->input_cols, cursor,
                            &out->cursor_line, &out->cursor_col);
  if (out->mounts_active) {
    int available;
    int cur;
    int scroll;
    int scroll_row;

    out->header_row = out->base_row + out->input_rows + 1;
    out->first_row = out->header_row + 1;
    available = content_rows - out->first_row;
    if (available < 0)
      available = 0;
    out->item_rows = out->grid_rows;
    out->overflow = 0;
    if (out->item_rows > available) {
      if (available >= 2) {
        out->item_rows = available - 1;
        out->overflow = 1;
      }
      else {
        out->item_rows = available;
        out->overflow = out->grid_rows > available ? 1 : 0;
      }
    }
    if (out->item_rows < 0)
      out->item_rows = 0;
    if (out->cols < 1)
      out->cols = 1;
    cur = h->host_prompt_mounts_cursor;
    if (out->count > 0) {
      if (cur < 0 || cur >= out->count)
        cur = out->count - 1;
    }
    else
      cur = 0;
    scroll = h->host_prompt_mounts_scroll;
    if (scroll < 0)
      scroll = 0;
    scroll_row = out->mounts_active ? scroll / out->cols : 0;
    if (out->count <= 0)
      scroll_row = 0;
    else if (out->item_rows > 0) {
      int cursor_row = cur / out->cols;

      if (cursor_row < scroll_row)
        scroll_row = cursor_row;
      if (cursor_row >= scroll_row + out->item_rows)
        scroll_row = cursor_row - out->item_rows + 1;
      {
        int max_scroll = out->grid_rows - out->item_rows;

        if (max_scroll < 0)
          max_scroll = 0;
        if (scroll_row > max_scroll)
          scroll_row = max_scroll;
      }
    }
    else
      scroll_row = 0;
    if (scroll_row < 0)
      scroll_row = 0;
    out->scroll = scroll_row * out->cols;
  }
  else {
    out->header_row = content_rows;
    out->first_row = content_rows;
    out->item_rows = 0;
    out->scroll = 0;
    out->overflow = 0;
  }
  return 1;
}

typedef struct {
  int rows;
  int cols;
  int scroll;
  int total_rows;
  int cursor_row;
  int cursor_col;
  int max_scroll;
} HostPromptPageMetrics;

static int host_prompt_page_dir(const char *seq) {
  if (!seq)
    return 0;
  if (strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
      strcmp(seq, "C-v") == 0)
    return 1;
  if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
      strcmp(seq, "A-v") == 0)
    return -1;
  return 0;
}

static int host_prompt_page_metrics(Host *h, HostPromptPageMetrics *m) {
  const char *text;
  size_t len;
  size_t cursor;

  if (!h || !m)
    return 0;
  memset(m, 0, sizeof(*m));
  text = h->host_prompt_text;
  len = strlen(text);
  cursor = h->host_prompt_cursor <= len ? h->host_prompt_cursor : len;
  if (h->code_new_editing && !h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "code-new") == 0) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    const ServicePane *pane = v ? service_active_pane(v) : NULL;
    int content_rows = pane ? host_pane_content_rows(h, pane)
                            : host_local_content_rows(h);
    int x0 = 0;
    int x1 = 1;
    HostCodeNewLayout layout;

    host_code_new_pane_x_bounds(h, pane, &x0, &x1);
    if (!host_code_new_layout(h, x0, x1, content_rows, &layout))
      return 0;
    m->cols = layout.input_cols;
    m->rows = layout.input_rows;
    m->total_rows = layout.wrap_rows;
    if (m->rows > m->total_rows)
      m->rows = m->total_rows;
    if (m->rows < 1)
      m->rows = 1;
    host_prompt_visual_cursor(text, len, m->cols, cursor, &m->cursor_row,
                              &m->cursor_col);
    m->scroll = h->host_prompt_scroll_line;
    m->max_scroll = m->total_rows - m->rows;
  }
  else if (host_prompt_panel_kind(h)) {
    HostPromptPanelGeom g;
    int s = h->scale > 0 ? h->scale : 1;
    int win_w = h->width > 0 ? h->width * s : 0;
    int win_h = h->height > 0 ? h->height * s : 0;

    memset(&g, 0, sizeof(g));
    if (!host_prompt_panel_geom(h, win_w, win_h, &g) ||
        g.input_rows < 1 || g.input_cols < 1)
      return 0;
    m->rows = g.input_rows;
    m->cols = g.input_cols;
    m->total_rows = host_prompt_visual_row_count(text, len, m->cols);
    host_prompt_visual_cursor(text, len, m->cols, cursor, &m->cursor_row,
                              &m->cursor_col);
    m->scroll = g.input_scroll_line;
    m->max_scroll = m->total_rows - m->rows;
  }
  else
    return 0;
  if (m->max_scroll < 0)
    m->max_scroll = 0;
  if (m->scroll < 0)
    m->scroll = 0;
  if (m->scroll > m->max_scroll)
    m->scroll = m->max_scroll;
  if (m->cursor_row < m->scroll)
    m->scroll = m->cursor_row;
  if (m->cursor_row >= m->scroll + m->rows)
    m->scroll = m->cursor_row - m->rows + 1;
  if (m->scroll < 0)
    m->scroll = 0;
  if (m->scroll > m->max_scroll)
    m->scroll = m->max_scroll;
  return 1;
}

static void host_prompt_page_key(Host *h, int dir, const char *seq,
                                 HostPromptEditorSnap *snap, int reps) {
  HostPromptPageMetrics m;
  const char *text;
  size_t len;
  size_t off;
  int page;
  int goal;
  int target_row;
  int old_scroll;
  int new_scroll;
  int moved;
  SliceResult res;
  const char *args[1];
  char pbuf[32];

  if (!h || !snap || !h->prompt_editor)
    return;
  if (!host_prompt_page_metrics(h, &m)) {
    host_key_empty(h, seq ? seq : "", "key");
    return;
  }
  page = m.rows > 1 ? m.rows - 1 : 1;
  if (reps < 1)
    reps = 1;
  if (reps > 4096)
    reps = 4096;
  if (page > 4096 / reps)
    page = 4096;
  else
    page *= reps;
  goal = h->host_prompt_page_goal_valid ? h->host_prompt_page_goal_col
                                        : m.cursor_col;
  if (goal < 0)
    goal = 0;
  old_scroll = m.scroll;
  if (dir > 0) {
    target_row = m.cursor_row + page;
    if (target_row >= m.total_rows)
      target_row = m.total_rows - 1;
    new_scroll = m.scroll + page;
    if (new_scroll > m.max_scroll)
      new_scroll = m.max_scroll;
  }
  else {
    target_row = m.cursor_row - page;
    if (target_row < 0)
      target_row = 0;
    new_scroll = m.scroll - page;
    if (new_scroll < 0)
      new_scroll = 0;
  }
  if (target_row < 0)
    target_row = 0;
  if (target_row >= m.total_rows)
    target_row = m.total_rows - 1;
  if (target_row < new_scroll)
    new_scroll = target_row;
  if (target_row >= new_scroll + m.rows)
    new_scroll = target_row - m.rows + 1;
  if (new_scroll < 0)
    new_scroll = 0;
  if (new_scroll > m.max_scroll)
    new_scroll = m.max_scroll;

  text = h->host_prompt_text;
  len = strlen(text);
  {
    size_t start = 0;
    size_t end = 0;

    host_prompt_visual_row_bounds(text, len, m.cols, target_row, &start,
                                  &end);
    off = host_prompt_panel_click_offset(text, len, start, end, goal);
  }
  if (off > len)
    off = len;
  moved = off != snap->cursor || new_scroll != old_scroll;
  snprintf(pbuf, sizeof(pbuf), "%zu", off);
  args[0] = pbuf;
  slice_result_init(&res);
  (void)slice_command(h->prompt_editor, "set-point", args, 1, &res);
  slice_result_free(&res);
  h->host_prompt_scroll_line = new_scroll;
  h->host_prompt_page_goal_col = goal;
  h->host_prompt_page_goal_valid = 1;
  host_prompt_editor_after(h, snap);
  if (moved)
    h->redraw_needed = 1;
  printf("info host_prompt_page kind=%s action=%s source=key seq=%s "
         "from_line=%d to_line=%d cursor_col=%d goal_col=%d scroll=%d "
         "old_scroll=%d rows=%d page=%d wrap_rows=%d moved=%d "
         "no_mutation=1\n",
         h->host_prompt_kind, dir > 0 ? "page-down" : "page-up",
         seq ? seq : "", m.cursor_row, target_row, m.cursor_col, goal,
         new_scroll, old_scroll, m.rows, page, m.total_rows, moved);
  fflush(stdout);
}

static int host_prompt_editor_key(Host *h, const char *seq) {
  static const char *editor_keys[] = {
    "Left", "ArrowLeft", "Right", "ArrowRight", "Home", "End",
    "C-a", "C-e", "C-b", "C-f", "C-n", "C-p", "A-b", "A-f",
    "C-space", "C-@", "A-w", "C-w", "C-k", "A-y",
    "A-d", "A-Delete", "A-Backspace", "A-BS",
    "A-c", "A-l", "A-u", "A-t",
    "C-x t", "C-x C-x", "C-x u", "C-x C-r", "C-x r", "C-z", "C-/",
    "Backspace", "BS", "Delete", "C-d", "A-<", "A->"
  };
  const char *key = seq;
  const char *clip_action = NULL;
  int log_empty = 0;
  int i;
  int use_key = 0;
  int page_dir;
  int arg_u = h ? h->host_prompt_universal_arg : 0;
  HostPromptEditorSnap snap;
  char ring_old[HOST_PROMPT_TEXT_CAP];
  size_t ring_old_len = 0;
  int ring_old_count = 0;
  SliceResult res;

  if (!seq)
    return 1;
  if (!host_prompt_editor_ensure(h)) {
    host_key_empty(h, seq, "key");
    return 1;
  }
  host_prompt_editor_snapshot(h, &snap);
  page_dir = host_prompt_page_dir(seq);
  if (page_dir != 0) {
    host_prompt_page_key(h, page_dir, seq, &snap,
                         arg_u > 1 ? arg_u : 1);
    return 1;
  }
  h->host_prompt_page_goal_col = 0;
  h->host_prompt_page_goal_valid = 0;
  if (strcmp(seq, "C-q") == 0) {
    h->host_prompt_quote_pending = 1;
    h->host_prompt_quote_universal_arg = arg_u > 1 ? arg_u : 0;
    return 1;
  }
  if (strcmp(seq, "C-y") == 0) {
    host_prompt_paste(h);
    return 1;
  }
  if (strcmp(seq, "C-h") == 0)
    key = "Backspace";
  else if (strcmp(seq, "SPC") == 0 || strcmp(seq, "Space") == 0 ||
           strcmp(seq, " ") == 0) {
    host_prompt_editor_insert_repeat(h, " ", arg_u > 1 ? arg_u : 1);
    return 1;
  }
  if (seq[0] && !seq[1] && (unsigned char)seq[0] >= 32 &&
      (unsigned char)seq[0] < 127) {
    host_prompt_editor_insert_repeat(h, seq, arg_u > 1 ? arg_u : 1);
    return 1;
  }
  /* Bred prompts are editable buffers: A-j/C-j insert a plain newline in
   * every editor-backed prompt (including multi-line Code prompts). */
  if (strcmp(seq, "C-j") == 0 || strcmp(seq, "A-j") == 0) {
    slice_result_init(&res);
    (void)slice_command(h->prompt_editor, "new line", NULL, 0, &res);
    slice_result_free(&res);
    host_prompt_editor_after(h, &snap);
    return 1;
  }
  /* Editing commands that do not apply to a prompt buffer are structured
   * no-ops (no text insertion, no service/global leak). Tab completion for
   * open-file/open-dir and search prompts is handled before this dispatcher. */
  if (strcmp(seq, "Tab") == 0 ||
      strcmp(seq, "C-x Tab") == 0 || strcmp(seq, "C-c ;") == 0 ||
      strcmp(seq, "C-c C-r") == 0)
    return 1;
  if (strcmp(seq, "C-c C-c") == 0) {
    host_prompt_submit(h);
    return 1;
  }
  if (strcmp(seq, "A-w") == 0) {
    clip_action = "copy";
    log_empty = 1;
  }
  else if (strcmp(seq, "C-w") == 0) {
    clip_action = "cut";
    log_empty = 1;
  }
  else if (strcmp(seq, "C-k") == 0) {
    clip_action = "cut-line";
    log_empty = 1;
  }
  else if (strcmp(seq, "A-d") == 0 || strcmp(seq, "A-Delete") == 0 ||
           strcmp(seq, "A-Backspace") == 0 || strcmp(seq, "A-BS") == 0) {
    clip_action = "delete-word";
    log_empty = 1;
  }
  else if (strcmp(seq, "A-y") == 0) {
    clip_action = "paste-roll";
  }
  for (i = 0; i < (int)(sizeof(editor_keys) / sizeof(editor_keys[0])); i++) {
    if (strcmp(key, editor_keys[i]) == 0) {
      use_key = 1;
      break;
    }
  }
  if (!use_key) {
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (clip_action) {
    host_prompt_ring_snapshot(h, ring_old, sizeof(ring_old), &ring_old_len,
                              &ring_old_count);
  }
  else {
    ring_old[0] = '\0';
    ring_old_len = 0;
    ring_old_count = 0;
  }
  /* Bred Prompt2/Ed universal argument (C-u): pass the armed multiplier to
   * the shared slice keymap so motions, word deletion, line moves, mark pop,
   * and quoted/self insert repeat exactly as Ed commands do. Commands that
   * ignore u in Ed ignore it in slice_key_arg too. One-shot: host_input
   * restores host_prompt_universal_arg after this key. */
  slice_result_init(&res);
  (void)slice_key_arg(h->prompt_editor, key,
                      arg_u > 1 ? arg_u : 0, &res);
  slice_result_free(&res);
  host_prompt_editor_after(h, &snap);
  if (clip_action)
    host_prompt_editor_sync_clipboard(h, clip_action, log_empty, ring_old,
                                      ring_old_len, ring_old_count);
  return 1;
}


static void host_prompt_field_key(const ServiceQuestionField *f, int index,
                                  char *out, size_t cap) {
  if (f && f->key && f->key[0])
    snprintf(out, cap, "%s", f->key);
  else
    snprintf(out, cap, "%d", index);
}


static const ServiceQuestionField *host_question_find_field(
    const ServiceQuestion *q, const char *key, size_t klen) {
  int i;

  for (i = 0; i < q->n_fields; i++) {
    const ServiceQuestionField *f = &q->fields[i];
    char name[256];
    size_t nlen;

    host_prompt_field_key(f, i, name, sizeof(name));
    nlen = strlen(name);
    if (nlen == klen && strncmp(name, key, klen) == 0)
      return f;
    if (f->header && f->header[0]) {
      nlen = strlen(f->header);
      if (nlen == klen && strncmp(f->header, key, klen) == 0)
        return f;
    }
    if (f->title && f->title[0]) {
      nlen = strlen(f->title);
      if (nlen == klen && strncmp(f->title, key, klen) == 0)
        return f;
    }
  }
  return NULL;
}


static const char *host_question_option_value(
    const ServiceQuestionField *f, const char *tok) {
  int i;

  if (!f)
    return NULL;
  for (i = 0; i < f->n_options; i++) {
    const ServiceQuestionOption *o = &f->options[i];

    if (o->value && o->value[0] && strcmp(o->value, tok) == 0)
      return o->value;
  }
  for (i = 0; i < f->n_options; i++) {
    const ServiceQuestionOption *o = &f->options[i];

    if (o->label && o->label[0] && strcmp(o->label, tok) == 0)
      return o->value && o->value[0] ? o->value : o->label;
  }
  for (i = 0; i < f->n_options; i++) {
    const ServiceQuestionOption *o = &f->options[i];

    if (o->value && o->value[0] && strcasecmp(o->value, tok) == 0)
      return o->value;
    if (o->label && o->label[0] && strcasecmp(o->label, tok) == 0)
      return o->value && o->value[0] ? o->value : o->label;
  }
  return NULL;
}


static int host_prompt_append_raw(char *buf, size_t cap, size_t *used,
                                  const char *s) {
  size_t n = strlen(s);

  if (*used + n + 1 > cap)
    return -1;
  memcpy(buf + *used, s, n);
  *used += n;
  buf[*used] = '\0';
  return 0;
}


static int host_prompt_append_json_str(char *buf, size_t cap, size_t *used,
                                       const char *s) {
  char esc[4096];
  int n;

  if (json_escape_string(s ? s : "", esc, sizeof(esc)) != 0)
    return -1;
  n = snprintf(buf + *used, *used < cap ? cap - *used : 0, "\"%s\"", esc);
  if (n < 0 || (size_t)n >= cap - *used)
    return -1;
  *used += (size_t)n;
  return 0;
}


static int host_prompt_field_value_json(const ServiceQuestionField *f,
                                        const char *value, char *buf,
                                        size_t cap, size_t *used) {
  if (f && f->multiple) {
    const char *p = value ? value : "";
    int first = 1;

    if (host_prompt_append_raw(buf, cap, used, "[") != 0)
      return -1;
    while (*p) {
      const char *start = p;
      const char *end;
      char tok[2048];
      size_t n;
      const char *resolved;

      while (*start == ' ' || *start == '\t')
        start++;
      end = strchr(start, ',');
      if (!end)
        end = start + strlen(start);
      while (end > start && (end[-1] == ' ' || end[-1] == '\t'))
        end--;
      n = (size_t)(end - start);
      if (n >= sizeof(tok))
        n = sizeof(tok) - 1;
      memcpy(tok, start, n);
      tok[n] = '\0';
      if (n > 0 || !first) {
        resolved = host_question_option_value(f, tok);
        if (first) {
          first = 0;
        }
        else if (host_prompt_append_raw(buf, cap, used, ",") != 0)
          return -1;
        if (host_prompt_append_json_str(buf, cap, used,
                                       resolved ? resolved : tok) != 0)
          return -1;
      }
      if (!*end)
        break;
      p = end + 1;
    }
    return host_prompt_append_raw(buf, cap, used, "]");
  }
  else {
    const char *resolved = host_question_option_value(f, value ? value : "");

    return host_prompt_append_json_str(buf, cap, used,
                                       resolved ? resolved : (value ? value : ""));
  }
}


static int host_prompt_question_answer_json(Host *h, char *out, size_t cap) {
  const ServiceQuestion *q = &h->host_prompt_question;
  char *text = h->host_prompt_text;
  size_t used = 0;

  out[0] = '\0';
  if (host_prompt_append_raw(out, cap, &used, "{") != 0)
    return -1;
  if (q->n_fields <= 0)
    return host_prompt_append_raw(out, cap, &used, "}");
  if (q->n_fields == 1) {
    const ServiceQuestionField *f = &q->fields[0];
    char key[256];
    const char *value = text;
    size_t klen;

    host_prompt_field_key(f, 0, key, sizeof(key));
    klen = strlen(key);
    if (klen > 0 && strncmp(text, key, klen) == 0 && text[klen] == '=')
      value = text + klen + 1;
    if (host_prompt_append_json_str(out, cap, &used, key) != 0 ||
        host_prompt_append_raw(out, cap, &used, ":") != 0 ||
        host_prompt_field_value_json(f, value, out, cap, &used) != 0)
      return -1;
    return host_prompt_append_raw(out, cap, &used, "}");
  }
  if (strchr(text, '=') == NULL) {
    const ServiceQuestionField *f = &q->fields[0];
    char key[256];

    host_prompt_field_key(f, 0, key, sizeof(key));
    if (host_prompt_append_json_str(out, cap, &used, key) != 0 ||
        host_prompt_append_raw(out, cap, &used, ":") != 0 ||
        host_prompt_field_value_json(f, text, out, cap, &used) != 0)
      return -1;
    return host_prompt_append_raw(out, cap, &used, "}");
  }
  {
    char work[2048];
    char *seg;
    char *save = NULL;
    int first = 1;

    snprintf(work, sizeof(work), "%s", text);
    for (seg = strtok_r(work, ";", &save); seg; seg = strtok_r(NULL, ";", &save)) {
      char *eq;
      char *key;
      char *value;
      const ServiceQuestionField *f;
      size_t klen;
      size_t vlen;

      while (*seg == ' ' || *seg == '\t')
        seg++;
      if (!*seg)
        continue;
      eq = strchr(seg, '=');
      if (!eq) {
        host_prompt_error_log(h, "invalid_answer");
        return -1;
      }
      *eq = '\0';
      key = seg;
      value = eq + 1;
      while (*key == ' ' || *key == '\t')
        key++;
      klen = strlen(key);
      while (klen > 0 && (key[klen - 1] == ' ' || key[klen - 1] == '\t'))
        key[--klen] = '\0';
      while (*value == ' ' || *value == '\t')
        value++;
      vlen = strlen(value);
      while (vlen > 0 && (value[vlen - 1] == ' ' || value[vlen - 1] == '\t'))
        value[--vlen] = '\0';
      f = host_question_find_field(q, key, klen);
      if (!f) {
        host_prompt_error_log(h, "unknown_question_field");
        return -1;
      }
      {
        char fkey[256];

        host_prompt_field_key(f, (int)(f - q->fields), fkey, sizeof(fkey));
        if (!first && host_prompt_append_raw(out, cap, &used, ",") != 0)
          return -1;
        first = 0;
        if (host_prompt_append_json_str(out, cap, &used, fkey) != 0 ||
            host_prompt_append_raw(out, cap, &used, ":") != 0 ||
            host_prompt_field_value_json(f, value, out, cap, &used) != 0)
          return -1;
      }
    }
  }
  return host_prompt_append_raw(out, cap, &used, "}");
}


/* Log exact byte-preserved name/Dir op responses for dir-mkdir/dir-create and
 * dir-rename/dir-copy prompt submits without normalizing the entered name. */
static void host_prompt_dir_name_result_log(Host *h, const char *kind,
                                            const char *action,
                                            const char *name, int ok) {
  int response_ok = 0;
  const char *code = "send_failed";
  const ServiceDirResponse *dr = NULL;
  const char *target = name ? name : "";
  char esc_target[512];

  if (ok) {
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
    dr = service_client_last_dir_response(h->svc);
    if (dr && dr->target && dr->target[0])
      target = dr->target;
  }
  host_dir_op_log(h, action, "prompt", name ? name : "", "", "", ok,
                  response_ok, code,
                  ok ? (response_ok ? "" : "response_error") : "send_failed",
                  1);
  log_escape_text(target, esc_target, sizeof(esc_target));
  printf("info host_prompt_result kind=%s action=submit target=\"%s\" "
         "ok=%d response_ok=%d code=%s\n",
         kind ? kind : "", esc_target, ok, response_ok, code ? code : "");
  fflush(stdout);
}


int host_prompt_submit(Host *h) {
  char fields[HOST_PROMPT_TEXT_CAP * 3];
  char esc1[2048];
  char esc2[HOST_PROMPT_TEXT_CAP * 2];
  char esc3[512];
  char esc4[2048];
  char kindbuf[32];
  const char *kind;
  int ok = 1;

  snprintf(kindbuf, sizeof(kindbuf), "%s", h->host_prompt_kind);
  kind = kindbuf;
  if (!h->host_prompt_active && h->code_new_editing &&
      strcmp(kind, "code-new") == 0)
    return host_code_new_do_submit(h);

  if (strcmp(kind, "process-signal") == 0) {
    char text[sizeof(h->host_prompt_text)];
    const char *value = h->host_prompt_text[0]
                            ? h->host_prompt_text
                            : h->host_prompt_placeholder;

    snprintf(text, sizeof(text), "%s", value);
    (void)host_processes_signal_submit(h, text, "prompt");
    return 1;
  }
  if (host_processes_confirm_kind(kind)) {
    (void)host_processes_confirm_submit(h, kind, "prompt");
    return 1;
  }
  if (host_docker_confirm_kind(kind)) {
    (void)host_docker_confirm_submit(h, kind, "prompt");
    return 1;
  }
  if (strcmp(kind, "spell-check") == 0) {
    char text[sizeof(h->host_prompt_text)];

    snprintf(text, sizeof(text), "%s", h->host_prompt_text);
    host_prompt_clear(h, "submit");
    (void)host_spell_prompt_check(h, text);
    return 1;
  }
  if (strcmp(kind, "option-edit") == 0) {
    char name[sizeof(h->host_prompt_target)];
    char scope[HOST_OPTION_SCOPE_CAP];
    int ok;

    snprintf(name, sizeof(name), "%s", h->host_prompt_target);
    snprintf(scope, sizeof(scope), "%s",
             h->options_edit_scope[0] ? h->options_edit_scope : "profile");
    ok = host_options_set_string_by_name(h, name, h->host_prompt_text,
                                         scope, "options");
    if (!ok) {
      printf("info options_edit action=submit name=\"%s\" scope=%s ok=0 "
             "reason=option_value_invalid no_mutation=1\n", name, scope);
      fflush(stdout);
      host_prompt_error_log(h, "option_value_invalid");
      h->redraw_needed = 1;
      return 1;
    }
    printf("info options_edit action=submit name=\"%s\" scope=%s ok=1\n",
           name, scope);
    fflush(stdout);
    host_prompt_clear(h, "submit");
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "quit-unsaved") == 0) {
    host_quit_after_dirty_yes(h);
    return 1;
  }
  if (strcmp(kind, "man-query") == 0) {
    host_man_submit_prompt(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "man-section") == 0) {
    (void)host_man_pick_submit(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "apt-search") == 0) {
    (void)host_apt_search_submit(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-log-search") == 0) {
    host_vc_submit_search_prompt(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-apply-reverse") == 0) {
    host_prompt_clear(h, "submit");
    (void)host_vc_apply_hunk(h, 1, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-commit-add-confirm") == 0) {
    host_prompt_clear(h, "submit");
    host_vc_commit_add_confirm(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-reset-confirm") == 0) {
    host_prompt_clear(h, "submit");
    (void)host_vc_reset_confirm(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-hub-done-confirm") == 0) {
    char target[sizeof(h->host_prompt_target)];

    snprintf(target, sizeof(target), "%s", h->host_prompt_target);
    host_prompt_clear(h, "submit");
    (void)host_vc_hub_mark_done(h, target, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-review-pr") == 0) {
    char pr[sizeof(h->host_prompt_text)];

    snprintf(pr, sizeof(pr), "%s", h->host_prompt_text);
    host_prompt_clear(h, "submit");
    (void)host_vc_review_submit_pr(h, pr, "prompt");
    return 1;
  }
  if (strcmp(kind, "vc-commit") == 0) {
    char msg[sizeof(h->host_prompt_text)];

    snprintf(msg, sizeof(msg), "%s", h->host_prompt_text);
    host_prompt_history_add(h, msg);
    host_prompt_clear(h, "submit");
    (void)host_vc_submit_commit(h, msg, "prompt");
    return 1;
  }
  if (strcmp(kind, "search-query") == 0) {
    host_search_submit_query(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "search-path") == 0) {
    host_search_submit_path(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "search-results") == 0) {
    (void)host_search_open_selected(h, "prompt");
    return 1;
  }
  if (strcmp(kind, "workspace-symbol") == 0) {
    (void)host_workspace_symbol_activate(h, "prompt", 0);
    return 1;
  }
  if (strcmp(kind, "references-list") == 0) {
    (void)host_references_activate(h, "prompt", 0);
    return 1;
  }
  if (strcmp(kind, "goto-line") == 0)
    return host_goto_line_submit(h, "prompt");
  if (strcmp(kind, "execute") == 0)
    return host_execute_prompt_submit(h);
  if (strcmp(kind, "describe-command") == 0)
    return host_describe_command_prompt_submit(h);
  if (strcmp(kind, "shell") == 0 || strcmp(kind, "compile") == 0) {
    char command[2048];
    char esc_cmd[4096];
    char logcmd[256];
    const char *s0;
    size_t n;
    int response_ok;
    const char *code;
    const ServiceView *psv;

    s0 = h->host_prompt_text;
    while (*s0 == ' ' || *s0 == '\t' || *s0 == '\r' || *s0 == '\n')
      s0++;
    n = strlen(s0);
    while (n > 0 && (s0[n - 1] == ' ' || s0[n - 1] == '\t' ||
                     s0[n - 1] == '\r' || s0[n - 1] == '\n'))
      n--;
    if (n >= sizeof(command))
      n = sizeof(command) - 1;
    memcpy(command, s0, n);
    command[n] = '\0';
    if (!command[0]) {
      host_prompt_error_log(h, "empty_command");
      host_prompt_clear(h, "cancel");
      return 1;
    }
    host_prompt_history_add(h, command);
    if (json_escape_string(command, esc_cmd, sizeof(esc_cmd)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"surface\":\"%s\",\"command\":\"%s\",\"action\":\"run\"",
             kind, esc_cmd);
    log_escape_text(command, logcmd, sizeof(logcmd));
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "shell-run", fields);
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
    psv = service_client_view(h->svc);
    printf("info host_prompt_result kind=%s action=submit command=\"%s\" "
           "ok=%d response_ok=%d code=%s active_view=%s\n",
           kind, logcmd, ok, response_ok, code ? code : "",
           psv && psv->active_view ? psv->active_view : "");
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "session-picker") == 0) {
    const ServiceView *v = service_client_view(h->svc);
    char target[2048];
    char id[512];
    char view[256];
    int idx;
    int response_ok;

    if (!h->host_prompt_text[0]) {
      host_prompt_error_log(h, "empty_selection");
      return 1;
    }
    if (!v || v->n_sessions <= 0) {
      host_prompt_error_log(h, "no_sessions");
      return 1;
    }
    snprintf(target, sizeof(target), "%s", h->host_prompt_text);
    idx = host_session_index_by_target(v, target);
    if (idx < 0) {
      host_prompt_error_log(h, "session_not_found");
      return 1;
    }
    snprintf(id, sizeof(id), "%s",
             v->sessions[idx].id ? v->sessions[idx].id : "");
    snprintf(view, sizeof(view), "%s",
             v->sessions[idx].view ? v->sessions[idx].view : "");
    host_prompt_clear(h, "submit");
    ok = host_send_session_focus(h, "picker", id, view);
    response_ok = service_client_last_ok(h->svc);
    printf("info host_prompt_result kind=session-picker action=submit "
           "session=%s ok=%d response_ok=%d code=%s\n",
           id, ok, response_ok, service_client_last_code(h->svc));
    fflush(stdout);
    return 1;
  }
  if (strcmp(kind, "question-answer") == 0) {
    char answer[4096];
    char esc_s[512];
    char esc_f[512];

    if (host_prompt_question_answer_json(h, answer, sizeof(answer)) != 0)
      return 1;
    if (json_escape_string(h->host_prompt_session, esc_s, sizeof(esc_s)) != 0 ||
        json_escape_string(h->host_prompt_target, esc_f, sizeof(esc_f)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"session\":\"%s\",\"form_id\":\"%s\",\"answer\":%s",
             esc_s, esc_f, answer);
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "code-question", fields);
    printf("info host_prompt_result kind=question-answer action=submit ok=%d "
           "response_ok=%d code=%s\n",
           ok, service_client_last_ok(h->svc),
           service_client_last_code(h->svc));
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "flush lines") == 0 ||
      strcmp(kind, "flush lines regex") == 0 ||
      strcmp(kind, "keep lines") == 0 ||
      strcmp(kind, "keep lines regex") == 0) {
    char needle[16000];
    char esc[512];
    int response_ok;

    snprintf(needle, sizeof(needle), "%s", h->host_prompt_text);
    if (!needle[0]) {
      host_prompt_error_log(h, "empty_needle");
      return 1;
    }
    if (json_escape_string(needle, esc, sizeof(esc)) != 0) {
      host_prompt_error_log(h, "needle_too_long");
      return 1;
    }
    host_prompt_clear(h, "submit");
    ok = host_apply_command(h, kind, needle);
    response_ok = service_client_last_ok(h->svc);
    printf("info host_prompt_result kind=%s action=submit ok=%d "
           "response_ok=%d code=%s\n",
           kind, ok, response_ok, service_client_last_code(h->svc));
    fflush(stdout);
    return ok;
  }
  if (host_prompt_is_close_buffer(kind)) {
    char view[128];
    char target[512];
    const ServiceViewEntry *cur;
    int save_ok;
    int response_ok;
    const char *code;

    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    snprintf(target, sizeof(target), "%s", h->host_prompt_target);
    host_prompt_clear(h, "submit");
    cur = host_focused_entry(h);
    if (!view[0] || !cur || !cur->id || strcmp(cur->id, view) != 0) {
      host_close_buffer_result_log(h, "save", "prompt", "save", "yes", view,
                                   target, 0, 0, "target_not_focused", 1);
      printf("info host_prompt_result kind=close-buffer action=submit "
             "choice=yes ok=0 result=save_failed response_ok=0 "
             "code=target_not_focused no_mutation=1\n");
      fflush(stdout);
      host_yell(h, "close-buffer",
                "Cannot save buffer before closing: target is not active");
      return 1;
    }
    /* Save the same active target buffer via the existing save path; close
     * the buffer only after the save response succeeds. */
    save_ok = host_send_window_request(h, "save", "");
    response_ok = save_ok ? service_client_last_ok(h->svc) : 0;
    code = save_ok ? service_client_last_code(h->svc) : "send_failed";
    host_close_buffer_result_log(h, "save", "prompt", "save", "yes", view,
                                 target, response_ok ? 1 : 0, response_ok,
                                 code, response_ok ? 0 : 1);
    printf("info host_prompt_result kind=close-buffer action=submit "
           "choice=yes ok=%d result=%s response_ok=%d code=%s\n",
           response_ok, response_ok ? "save_close" : "save_failed",
           response_ok, code ? code : "");
    fflush(stdout);
    if (!response_ok) {
      if (save_ok && code && strcmp(code, "file_changed_on_disk") == 0)
        host_yell(h, "close-buffer", "File has changed on disk");
      else if (!save_ok)
        host_yell(h, "close-buffer",
                  "Cannot save buffer before closing: save failed");
      return 1;
    }
    (void)host_close_buffer_send(h, view, target, "prompt", "submit", "yes");
    return 1;
  }
  if (strcmp(kind, "save-as") == 0) {
    char path[2048];
    char view[96];
    char *p;
    char *end;

    snprintf(path, sizeof(path), "%s", h->host_prompt_text);
    p = path;
    while (*p == ' ' || *p == '\t')
      p++;
    end = p + strlen(p);
    while (end > p && (end[-1] == ' ' || end[-1] == '\t'))
      end--;
    *end = '\0';
    if (!*p) {
      host_prompt_error_log(h, "empty_path");
      host_prompt_clear(h, "cancel");
      return 1;
    }
    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    host_prompt_clear(h, "submit");
    return host_send_save_as_request(h, p, view[0] ? view : NULL, 0,
                                     "save-as", "submit");
  }
  if (strcmp(kind, "save-as-overwrite") == 0) {
    char path[2048];
    char view[96];

    if (h->host_save_as_path[0])
      snprintf(path, sizeof(path), "%s", h->host_save_as_path);
    else
      snprintf(path, sizeof(path), "%s", h->host_prompt_target);
    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    if (!path[0]) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    host_prompt_clear(h, "submit");
    return host_send_save_as_request(h, path, view[0] ? view : NULL, 1,
                                     "save-as-overwrite", "submit");
  }
  if (strcmp(kind, "save-overwrite") == 0) {
    char path[512];
    char pathbuf[512];
    int sent;
    int response_ok;
    const char *code;

    snprintf(path, sizeof(path), "%s", h->host_prompt_target);
    host_prompt_clear(h, "submit");
    sent = host_send_save_request(h, "prompt", 1,
                                  path[0] ? path : NULL);
    response_ok = sent ? service_client_last_ok(h->svc) : 0;
    code = sent ? service_client_last_code(h->svc) : "send_failed";
    log_escape_text(path, pathbuf, sizeof(pathbuf));
    printf("info host_prompt_result kind=save-overwrite action=submit "
           "path=\"%s\" overwrite=1 ok=%d response_ok=%d response_code=%s\n",
           pathbuf, sent, response_ok, code ? code : "");
    fflush(stdout);
    return sent;
  }
  if (strcmp(kind, "revert-buffer") == 0) {
    char view[96];

    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    host_prompt_clear(h, "submit");
    return host_send_revert_request(h, view[0] ? view : NULL, 1,
                                    "revert-buffer", "submit");
  }
  if (strcmp(kind, "open-recent") == 0) {
    int sel = h->host_prompt_recent_selection;
    const char *path;

    if (h->host_recent_file_count <= 0) {
      host_prompt_error_log(h, "no_recents");
      return 1;
    }
    if (sel < 0)
      sel = 0;
    if (sel >= h->host_recent_file_count)
      sel = h->host_recent_file_count - 1;
    path = h->host_recent_files[sel];
    if (json_escape_string(path, esc1, sizeof(esc1)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"create\":true,\"replace\":true", esc1);
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "open-file", fields);
    if (ok && service_client_last_ok(h->svc))
      (void)host_recent_add_path(h, 0, path, "open-recent");
    printf("info host_prompt_result kind=open-recent action=submit "
           "path=\"%s\" ok=%d response_ok=%d code=%s\n",
           esc1, ok, service_client_last_ok(h->svc),
           service_client_last_code(h->svc));
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "open-file") == 0) {
    char norm[2048];
    char full[4096];
    char base[4096];
    char recent_eff[2048];
    struct stat st;
    int stn;
    int exists = 0;
    int response_ok;
    int sel;
    int recent_sel = h->host_prompt_recent_cursor >= 0;
    const char *submit_text;
    int using_placeholder = 0;

    if (recent_sel && h->host_recent_file_count > 0) {
      int ridx = h->host_prompt_recent_cursor;
      const char *raw;
      int rnorm;
      int rexists = 0;
      struct stat rst;

      if (ridx >= h->host_recent_file_count)
        ridx = h->host_recent_file_count - 1;
      if (ridx < 0)
        ridx = 0;
      raw = h->host_recent_files[ridx];
      rnorm = host_file_path_normalize(raw, norm, sizeof(norm));
      if (rnorm != HOST_PATH_OK) {
        host_prompt_error_log(h, "invalid_path");
        return 1;
      }
      if (strcmp(norm, ".") == 0) {
        host_prompt_error_log(h, "path_is_directory");
        return 1;
      }
      (void)host_current_dir_abs(h, ".", base, sizeof(base));
      if (norm[0] == '/')
        snprintf(full, sizeof(full), "%s", norm);
      else if (host_path_join(full, sizeof(full), base, norm) != 0) {
        host_prompt_error_log(h, "invalid_path");
        return 1;
      }
      if (stat(full, &rst) == 0)
        rexists = 1;
      if (json_escape_string(norm, esc1, sizeof(esc1)) != 0)
        return 0;
      if (rexists)
        snprintf(fields, sizeof(fields),
                 "\"path\":\"%s\",\"replace\":true", esc1);
      else
        snprintf(fields, sizeof(fields),
                 "\"path\":\"%s\",\"create\":true,\"replace\":true", esc1);
      host_append_prompt_target_fields(h, fields, sizeof(fields), 1);
      host_prompt_clear(h, "submit");
      ok = host_send_window_request(h, "open-file", fields);
      response_ok = service_client_last_ok(h->svc);
      if (ok && response_ok)
        (void)host_recent_add_path(h, 0, norm, "prompt");
      printf("info host_prompt_result kind=open-file action=submit "
             "path=\"%s\" ok=%d response_ok=%d code=%s\n",
             esc1, ok, response_ok, service_client_last_code(h->svc));
      fflush(stdout);
      return ok;
    }
    if (!h->host_prompt_text[0]) {
      if (h->host_prompt_placeholder[0]) {
        submit_text = h->host_prompt_placeholder;
        using_placeholder = 1;
      }
      else {
        host_prompt_clear(h, "cancel");
        return 1;
      }
    }
    else {
      submit_text = h->host_prompt_text;
    }
    sel = using_placeholder ? -1 : host_file_prompt_selected_index(h);
    if (sel >= 0) {
      char rel[2048];
      int cand_is_dir = 0;

      if (!host_file_prompt_selected_rel(h, sel, rel, sizeof(rel),
                                         &cand_is_dir)) {
        host_prompt_error_log(h, "invalid_path");
        return 1;
      }
      if (cand_is_dir) {
        host_file_prompt_descend_selected(h, sel);
        return 1;
      }
      if (json_escape_string(rel, esc1, sizeof(esc1)) != 0)
        return 0;
      host_prompt_effective_recent(h, rel, recent_eff,
                                   sizeof(recent_eff));
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"replace\":true", esc1);
      host_append_prompt_target_fields(h, fields, sizeof(fields),
                                       recent_sel);
      host_prompt_clear(h, "submit");
      ok = host_send_window_request(h, "open-file", fields);
      response_ok = service_client_last_ok(h->svc);
      if (ok && response_ok)
        (void)host_recent_add_path(h, 0, recent_eff, "prompt");
      printf("info host_prompt_result kind=open-file action=submit "
             "path=\"%s\" ok=%d response_ok=%d code=%s\n",
             esc1, ok, response_ok, service_client_last_code(h->svc));
      fflush(stdout);
      return ok;
    }
    stn = host_file_path_normalize(submit_text, norm, sizeof(norm));
    if (stn != HOST_PATH_OK) {
      host_prompt_error_log(h, "invalid_path");
      return 1;
    }
    if (strcmp(norm, ".") == 0) {
      host_prompt_error_log(h, "path_is_directory");
      return 1;
    }
    (void)host_current_dir_abs(h,
                               recent_sel || using_placeholder
                                   ? "."
                                   : (h->host_prompt_dir[0]
                                          ? h->host_prompt_dir : "."),
                               base, sizeof(base));
    if (norm[0] == '/')
      snprintf(full, sizeof(full), "%s", norm);
    else if (host_path_join(full, sizeof(full), base, norm) != 0) {
      host_prompt_error_log(h, "invalid_path");
      return 1;
    }
    if (stat(full, &st) == 0)
      exists = 1;
    if (json_escape_string(norm, esc1, sizeof(esc1)) != 0)
      return 0;
    host_prompt_effective_recent(h, norm, recent_eff,
                                 sizeof(recent_eff));
    if (exists)
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"replace\":true", esc1);
    else
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"create\":true,\"replace\":true", esc1);
    host_append_prompt_target_fields(h, fields, sizeof(fields), recent_sel);
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "open-file", fields);
    response_ok = service_client_last_ok(h->svc);
    if (ok && response_ok)
      (void)host_recent_add_path(h, 0, recent_eff, "prompt");
    printf("info host_prompt_result kind=open-file action=submit "
           "path=\"%s\" ok=%d response_ok=%d code=%s\n",
           esc1, ok, response_ok, service_client_last_code(h->svc));
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "open-dir") == 0) {
    char norm[2048];
    char recent_eff[2048];
    int stn;
    int response_ok;
    int sel;
    int recent_sel = h->host_prompt_recent_cursor >= 0;

    if (recent_sel && h->host_recent_dir_count > 0) {
      int ridx = h->host_prompt_recent_cursor;
      const char *raw;

      if (ridx >= h->host_recent_dir_count)
        ridx = h->host_recent_dir_count - 1;
      if (ridx < 0)
        ridx = 0;
      raw = h->host_recent_dirs[ridx];
      if (host_file_path_normalize(raw, norm, sizeof(norm)) != HOST_PATH_OK) {
        host_prompt_error_log(h, "invalid_path");
        return 1;
      }
      if (json_escape_string(norm, esc1, sizeof(esc1)) != 0)
        return 0;
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"replace\":true", esc1);
      host_append_prompt_target_fields(h, fields, sizeof(fields), 1);
      host_prompt_clear(h, "submit");
      ok = host_send_window_request(h, "open-dir", fields);
      response_ok = service_client_last_ok(h->svc);
      if (ok && response_ok)
        (void)host_recent_add_path(h, 1, norm, "prompt");
      printf("info host_prompt_result kind=open-dir action=submit "
             "path=\"%s\" ok=%d response_ok=%d code=%s\n",
             esc1, ok, response_ok, service_client_last_code(h->svc));
      fflush(stdout);
      return ok;
    }
    if (!h->host_prompt_text[0]) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    stn = host_file_path_normalize(h->host_prompt_text, norm, sizeof(norm));
    /* Typing the filesystem root itself submits "/" rather than the first
     * child suggestion under "/" (Enter normally opens the selected/first
     * listing row, but "/" has no parent listing row to name itself). */
    if (stn == HOST_PATH_OK && strcmp(norm, "/") == 0)
      sel = -1;
    else
      sel = host_file_prompt_selected_index(h);
    if (sel >= 0) {
      char rel[2048];
      int cand_is_dir = 0;

      if (!host_file_prompt_selected_rel(h, sel, rel, sizeof(rel),
                                         &cand_is_dir) ||
          !cand_is_dir) {
        host_prompt_error_log(h, "not_a_directory");
        return 1;
      }
      if (json_escape_string(rel, esc1, sizeof(esc1)) != 0)
        return 0;
      host_prompt_effective_recent(h, rel, recent_eff,
                                   sizeof(recent_eff));
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"replace\":true", esc1);
      host_append_prompt_target_fields(h, fields, sizeof(fields),
                                       recent_sel);
      host_prompt_clear(h, "submit");
      ok = host_send_window_request(h, "open-dir", fields);
      response_ok = service_client_last_ok(h->svc);
      if (ok && response_ok)
        (void)host_recent_add_path(h, 1, recent_eff, "prompt");
      printf("info host_prompt_result kind=open-dir action=submit "
             "path=\"%s\" ok=%d response_ok=%d code=%s\n",
             esc1, ok, response_ok, service_client_last_code(h->svc));
      fflush(stdout);
      return ok;
    }
    if (stn != HOST_PATH_OK) {
      host_prompt_error_log(h, "invalid_path");
      return 1;
    }
    if (json_escape_string(norm, esc1, sizeof(esc1)) != 0)
      return 0;
    host_prompt_effective_recent(h, norm, recent_eff,
                                 sizeof(recent_eff));
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"replace\":true", esc1);
    host_append_prompt_target_fields(h, fields, sizeof(fields), recent_sel);
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "open-dir", fields);
    response_ok = service_client_last_ok(h->svc);
    if (ok && response_ok)
      (void)host_recent_add_path(h, 1, recent_eff, "prompt");
    printf("info host_prompt_result kind=open-dir action=submit "
           "path=\"%s\" ok=%d response_ok=%d code=%s\n",
           esc1, ok, response_ok, service_client_last_code(h->svc));
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "code-new") == 0)
    return host_code_new_do_submit(h);
  if (strcmp(kind, "code-prompt") == 0 ||
      strcmp(kind, "code-steer") == 0) {
    char command[HOST_PROMPT_TEXT_CAP];
    const char *s0 = h->host_prompt_text;
    size_t n;
    int response_ok;
    const char *code;

    /* Bred Prompt placeholder: empty prompt + visible newest-history ghost
     * submits that history entry on Enter; whitespace-only still trims to
     * empty_prompt, and no placeholder keeps empty_prompt. */
    if (!h->host_prompt_text[0] && h->host_prompt_placeholder[0]) {
      snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
               h->host_prompt_placeholder);
      h->host_prompt_cursor = strlen(h->host_prompt_text);
      s0 = h->host_prompt_text;
    }
    while (*s0 == ' ' || *s0 == '\t' || *s0 == '\r' || *s0 == '\n')
      s0++;
    n = strlen(s0);
    while (n > 0 && (s0[n - 1] == ' ' || s0[n - 1] == '\t' ||
                     s0[n - 1] == '\r' || s0[n - 1] == '\n'))
      n--;
    if (n >= sizeof(command))
      n = sizeof(command) - 1;
    memcpy(command, s0, n);
    command[n] = '\0';
    if (!command[0]) {
      host_prompt_error_log(h, "empty_prompt");
      return 1;
    }
    if (json_escape_string(h->host_prompt_session, esc1, sizeof(esc1)) != 0 ||
        json_escape_string(command, esc2, sizeof(esc2)) != 0) {
      host_prompt_error_log(h, "prompt_too_large");
      return 1;
    }
    host_code_history_add(h, command, 0);
    snprintf(fields, sizeof(fields), "\"session\":\"%s\",\"text\":\"%s\"",
             esc1, esc2);
    snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s", command);
    h->host_prompt_cursor = strlen(h->host_prompt_text);
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, kind, fields);
    response_ok = ok ? service_client_last_ok(h->svc) : 0;
    code = ok ? service_client_last_code(h->svc) : "send_failed";
    printf("info host_prompt_result kind=%s action=submit session=%s ok=%d "
           "response_ok=%d code=%s\n",
           kind, esc1, ok, response_ok, code ? code : "");
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "code-sessions-search") == 0) {
    char filter[HOST_CODE_SESSIONS_FILTER_CAP];

    snprintf(filter, sizeof(filter), "%s", h->host_prompt_text);
    host_prompt_clear(h, "submit");
    host_code_sessions_set_filter(h, filter, "prompt");
    printf("info host_prompt_result kind=code-sessions-search action=submit "
           "ok=1 response_ok=1 code=\n");
    fflush(stdout);
    return 1;
  }
  if (strcmp(kind, "code-sessions-delete") == 0) {
    char sid[HOST_CODE_SESSIONS_ID_CAP];
    char adapter[160];

    snprintf(sid, sizeof(sid), "%s", h->host_prompt_target);
    snprintf(adapter, sizeof(adapter), "%s", h->host_prompt_view);
    host_prompt_clear(h, "submit");
    host_code_sessions_delete_confirm(h, sid, adapter, "prompt");
    return 1;
  }
  if (strcmp(kind, "code-overview-close-confirm") == 0) {
    char view[160];
    char target[512];
    int closed;

    snprintf(view, sizeof(view), "%s", h->host_prompt_target_view);
    snprintf(target, sizeof(target), "%s", h->host_prompt_target);
    host_prompt_clear(h, "submit");
    closed = host_close_buffer_send(h, view, target, "prompt", "close",
                                    "yes");
    printf("info host_prompt_result kind=code-overview-close-confirm "
           "action=submit choice=yes ok=%d view=%s result=%s\n",
           closed, view, closed ? "closed" : "failed");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "code-remove-confirm") == 0) {
    char view[96];
    char row_id[256];
    int row;
    int ok;

    snprintf(view, sizeof(view), "%s", h->host_code_remove_view);
    snprintf(row_id, sizeof(row_id), "%s", h->host_code_remove_row_id);
    row = h->host_code_remove_row;
    host_prompt_clear(h, "submit");
    ok = host_code_message_remove_send(h, view, row_id, row, "prompt");
    (void)host_prompt_restore_parked_if_owner_focused(
        h, view, "remove_from_here");
    printf("info host_prompt_result kind=code-remove-confirm action=submit "
           "choice=yes ok=%d view=%s row=%d result=%s\n",
           ok, view[0] ? view : "-", row, ok ? "removed" : "failed");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(kind, "dir-filter") == 0) {
    if (json_escape_string(h->host_prompt_text, esc1, sizeof(esc1)) != 0 ||
        json_escape_string(h->host_prompt_view, esc2, sizeof(esc2)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"filter\",\"value\":\"%s\"", esc1);
    if (h->host_prompt_view[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
               esc2);
    }
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "dir", fields);
    return ok;
  }
  if (strcmp(kind, "top-filter") == 0) {
    char value[2048];
    char view[160];
    int response_ok;
    const char *code;

    snprintf(value, sizeof(value), "%s", h->host_prompt_text);
    snprintf(view, sizeof(view), "%s", h->host_prompt_view);
    host_prompt_clear(h, "submit");
    ok = host_processes_filter(h, value, view[0] ? view : NULL, "prompt");
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
    printf("info host_prompt_result kind=top-filter action=submit "
           "ok=%d response_ok=%d code=%s\n",
           ok, response_ok, code ? code : "");
    fflush(stdout);
    return ok;
  }
  if (strcmp(kind, "dir-chmod") == 0) {
    return host_dir_chmod_submit(h, "prompt", "submit");
  }
  if (strcmp(kind, "dir-link") == 0) {
    return host_dir_link_submit(h, "prompt", "submit");
  }
  if (strcmp(kind, "dir-create") == 0 ||
      strcmp(kind, "dir-mkdir") == 0) {
    const char *action = strcmp(kind, "dir-create") == 0 ? "create" : "mkdir";
    char namebuf[sizeof(h->host_prompt_text)];

    if (!h->host_prompt_text[0]) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (json_escape_string(h->host_prompt_text, esc1, sizeof(esc1)) != 0 ||
        json_escape_string(h->host_prompt_view, esc2, sizeof(esc2)) != 0)
      return 0;
    snprintf(namebuf, sizeof(namebuf), "%s", h->host_prompt_text);
    snprintf(fields, sizeof(fields), "\"action\":\"%s\",\"name\":\"%s\"",
             action, esc1);
    if (h->host_prompt_view[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
               esc2);
    }
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "dir", fields);
    host_prompt_dir_name_result_log(h, kind, action, namebuf, ok);
    return ok;
  }
  if (strcmp(kind, "dir-rename") == 0 ||
      strcmp(kind, "dir-copy") == 0) {
    const char *action = strcmp(kind, "dir-rename") == 0 ? "rename" : "copy";
    char namebuf[sizeof(h->host_prompt_text)];

    if (!h->host_prompt_text[0]) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (json_escape_string(h->host_prompt_target, esc1, sizeof(esc1)) != 0 ||
        json_escape_string(h->host_prompt_text, esc2, sizeof(esc2)) != 0 ||
        json_escape_string(h->host_prompt_view, esc3, sizeof(esc3)) != 0)
      return 0;
    snprintf(namebuf, sizeof(namebuf), "%s", h->host_prompt_text);
    host_prompt_history_add(h, h->host_prompt_text);
    snprintf(fields, sizeof(fields),
             "\"action\":\"%s\",\"from\":\"%s\",\"to\":\"%s\"%s%s",
             action, esc1, esc2,
             strcmp(kind, "dir-copy") == 0 ? ",\"recursive\":true" : "",
             h->host_prompt_view[0] ? "" : "");
    if (h->host_prompt_view[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
               esc3);
    }
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "dir", fields);
    host_prompt_dir_name_result_log(h, kind, action, namebuf, ok);
    return ok;
  }
  if (strcmp(kind, "dir-delete-confirm") == 0) {
    if (json_escape_string(h->host_prompt_target, esc1, sizeof(esc1)) != 0 ||
        json_escape_string(h->host_prompt_view, esc4, sizeof(esc4)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"delete\",\"path\":\"%s\",\"recursive\":true",
             esc1);
    if (h->host_prompt_view[0]) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used, ",\"view\":\"%s\"",
               esc4);
    }
    host_prompt_clear(h, "submit");
    ok = host_send_window_request(h, "dir", fields);
    return ok;
  }
  host_prompt_clear(h, "cancel");
  return 1;
}


static void host_prompt_recent_select_move(Host *h, int delta,
                                           const char *event) {
  int count = h->host_recent_file_count;
  int sel = h->host_prompt_recent_selection;
  char esc[512];

  if (count <= 0) {
    printf("info host_prompt_recent kind=open-recent action=empty index=-1 "
           "count=0 path=\"\" event=%s\n", event ? event : "");
    fflush(stdout);
    h->host_prompt_recent_selection = -1;
    return;
  }
  if (sel < 0)
    sel = delta >= 0 ? 0 : count - 1;
  else {
    sel += delta;
    if (sel < 0)
      sel = count - 1;
    if (sel >= count)
      sel = 0;
  }
  h->host_prompt_recent_selection = sel;
  log_escape_text_limit(h->host_recent_files[sel], esc, sizeof(esc), 180);
  printf("info host_prompt_recent kind=open-recent action=%s index=%d "
         "count=%d path=\"%s\" event=%s\n", delta >= 0 ? "next" : "prev",
         sel, count, esc, event ? event : "");
  fflush(stdout);
  h->redraw_needed = 1;
}


static const char *host_prompt_confirm_choice_name(int selection) {
  return selection == 0 ? "yes" : (selection == 1 ? "no" : "cancel");
}


static void host_prompt_confirm_select(Host *h, int selection,
                                        const char *source, const char *event) {
  if (selection < 0)
    selection = 0;
  if (selection > 2)
    selection = 2;
  h->host_prompt_confirm_selection = selection;
  printf("info host_prompt_dialog_select active=1 kind=%s selection=%s "
         "selected=%d source=%s event=%s\n",
         h->host_prompt_kind,
         host_prompt_confirm_choice_name(selection), selection,
         source ? source : "key", event ? event : "select");
  fflush(stdout);
  h->redraw_needed = 1;
}


void host_prompt_confirm_action_log(Host *h, const char *action,
                                           int choice, const char *source) {
  printf("info host_prompt_dialog_action active=1 kind=%s action=%s "
         "choice=%s selected=%d source=%s\n",
         h->host_prompt_kind, action,
         host_prompt_confirm_choice_name(choice),
         h->host_prompt_confirm_selection, source ? source : "key");
  fflush(stdout);
}


static int host_prompt_confirm_cancel(Host *h, const char *source) {
  host_prompt_confirm_action_log(h, "cancel", 2, source);
  if (host_processes_confirm_kind(h->host_prompt_kind))
    host_processes_confirm_cancel(h, h->host_prompt_kind, 2, source);
  if (host_docker_confirm_kind(h->host_prompt_kind))
    host_docker_confirm_cancel(h, h->host_prompt_kind, 2, source);
  if (strcmp(h->host_prompt_kind, "vc-commit-add-confirm") == 0)
    (void)host_vc_commit_add_cancel(h, source ? source : "key");
  host_prompt_clear(h, "cancel");
  return 1;
}


static int host_prompt_confirm_no(Host *h, const char *source) {
  if (host_processes_confirm_kind(h->host_prompt_kind)) {
    host_prompt_confirm_action_log(h, "cancel", 1, source);
    host_processes_confirm_cancel(h, h->host_prompt_kind, 1, source);
    host_prompt_clear(h, "cancel");
    return 1;
  }
  if (host_docker_confirm_kind(h->host_prompt_kind)) {
    host_prompt_confirm_action_log(h, "cancel", 1, source);
    host_docker_confirm_cancel(h, h->host_prompt_kind, 1, source);
    host_prompt_clear(h, "cancel");
    return 1;
  }
  if (host_prompt_is_close_buffer(h->host_prompt_kind)) {
    host_prompt_confirm_action_log(h, "submit", 1, source);
    host_close_buffer_prompt_discard(h, source);
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "quit-unsaved") == 0) {
    host_prompt_confirm_action_log(h, "submit", 1, source);
    host_quit_dirty_no(h, source);
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "vc-commit-add-confirm") == 0) {
    host_prompt_confirm_action_log(h, "cancel", 1, source);
    (void)host_vc_commit_add_cancel(h, source ? source : "key");
    host_prompt_clear(h, "cancel");
    return 1;
  }
  host_prompt_confirm_action_log(h, "cancel", 1, source);
  host_prompt_clear(h, "cancel");
  return 1;
}


static int host_prompt_confirm_key(Host *h, const char *seq) {
  if (strcmp(seq, "y") == 0 || strcmp(seq, "Y") == 0) {
    host_prompt_confirm_action_log(h, "submit", 0, "key");
    host_prompt_submit(h);
    return 1;
  }
  if (strcmp(seq, "n") == 0 || strcmp(seq, "N") == 0)
    return host_prompt_confirm_no(h, "key");
  if (strcmp(seq, "c") == 0 || strcmp(seq, "C") == 0)
    return host_prompt_confirm_cancel(h, "key");
  if (strcmp(seq, "Left") == 0 || strcmp(seq, "C-b") == 0) {
    host_prompt_confirm_select(
        h, (h->host_prompt_confirm_selection + 2) % 3, "key", "select");
    return 1;
  }
  if (strcmp(seq, "Right") == 0 || strcmp(seq, "C-f") == 0) {
    host_prompt_confirm_select(
        h, (h->host_prompt_confirm_selection + 1) % 3, "key", "select");
    return 1;
  }
  if (strcmp(seq, "Tab") == 0) {
    host_prompt_confirm_select(
        h, (h->host_prompt_confirm_selection + 1) % 3, "key", "select");
    return 1;
  }
  if (strcmp(seq, "Shift-Tab") == 0) {
    host_prompt_confirm_select(
        h, (h->host_prompt_confirm_selection + 2) % 3, "key", "select");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    if (h->host_prompt_confirm_selection == 0) {
      host_prompt_confirm_action_log(h, "submit", 0, "key");
      host_prompt_submit(h);
    }
    else if (h->host_prompt_confirm_selection == 1) {
      host_prompt_confirm_no(h, "key");
    }
    else {
      host_prompt_confirm_cancel(h, "key");
    }
    return 1;
  }
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_prompt_confirm_cancel(h, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}


static int host_code_picker_rows(const Host *h) {
  int rows = h && h->vis_rows > 3 ? h->vis_rows - 3 : 8;

  if (rows < 1)
    rows = 1;
  if (rows > 40)
    rows = 40;
  return rows;
}

static void host_code_picker_ensure_visible(Host *h) {
  int count = host_code_picker_count(h);
  int rows = host_code_picker_rows(h);

  if (!h || count <= 0) {
    if (h)
      h->code_picker_scroll = 0;
    return;
  }
  if (h->code_picker_selection < 0)
    h->code_picker_selection = 0;
  if (h->code_picker_selection >= count)
    h->code_picker_selection = count - 1;
  if (h->code_picker_scroll > h->code_picker_selection)
    h->code_picker_scroll = h->code_picker_selection;
  if (h->code_picker_scroll < 0)
    h->code_picker_scroll = 0;
  if (h->code_picker_selection >= h->code_picker_scroll + rows)
    h->code_picker_scroll = h->code_picker_selection - rows + 1;
  if (h->code_picker_scroll + rows > count)
    h->code_picker_scroll = count - rows;
  if (h->code_picker_scroll < 0)
    h->code_picker_scroll = 0;
}

static const ServiceViewEntry *host_prompt_model_entry(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *e = NULL;

  if (!h || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  if (h->host_prompt_view[0])
    e = service_view_find_entry(v, h->host_prompt_view);
  if (!e && h->host_prompt_session[0]) {
    int i;

    for (i = 0; i < v->n_entries; i++) {
      if (v->entries[i].session_id &&
          strcmp(v->entries[i].session_id, h->host_prompt_session) == 0) {
        e = &v->entries[i];
        break;
      }
    }
  }
  if (!e)
    e = service_active_entry(v);
  return e;
}

static int host_prompt_open_model_picker(Host *h, const char *source,
                                         int from_prompt) {
  const ServiceViewEntry *target;
  char kind[32] = "";
  char target_buf[512] = "";
  char view_buf[96] = "";
  char session_buf[160] = "";
  char text_buf[HOST_PROMPT_TEXT_CAP] = "";
  size_t cursor = 0;
  int saved = 0;

  if (!h || !h->svc)
    return 0;
  target = host_prompt_model_entry(h);
  if (!target) {
    printf("info host_code_config action=list kind=providers source=%s ok=0 "
           "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
           source ? source : "prompt");
    fflush(stdout);
    return 0;
  }
  if (from_prompt && h->host_prompt_active &&
      (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
       strcmp(h->host_prompt_kind, "code-steer") == 0)) {
    snprintf(kind, sizeof(kind), "%s", h->host_prompt_kind);
    snprintf(target_buf, sizeof(target_buf), "%s", h->host_prompt_target);
    snprintf(view_buf, sizeof(view_buf), "%s", h->host_prompt_view);
    snprintf(session_buf, sizeof(session_buf), "%s",
             h->host_prompt_session);
    snprintf(text_buf, sizeof(text_buf), "%s", h->host_prompt_text);
    cursor = h->host_prompt_cursor;
    saved = 1;
  }
  host_code_picker_open_model(h, target, source ? source : "prompt");
  if (saved && h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "code-model-picker") == 0) {
    h->code_picker_return_prompt = 1;
    snprintf(h->code_picker_return_kind,
             sizeof(h->code_picker_return_kind), "%s", kind);
    snprintf(h->code_picker_return_target,
             sizeof(h->code_picker_return_target), "%s", target_buf);
    snprintf(h->code_picker_return_view,
             sizeof(h->code_picker_return_view), "%s", view_buf);
    snprintf(h->code_picker_return_session,
             sizeof(h->code_picker_return_session), "%s", session_buf);
    snprintf(h->code_picker_return_text,
             sizeof(h->code_picker_return_text), "%s", text_buf);
    h->code_picker_return_cursor = cursor;
  }
  return h->host_prompt_active &&
         strcmp(h->host_prompt_kind, "code-model-picker") == 0;
}

static void host_code_picker_done(Host *h, const char *event) {
  int ret;
  char kind[32] = "";
  char target[512] = "";
  char view[96] = "";
  char session[160] = "";
  char text[HOST_PROMPT_TEXT_CAP] = "";
  size_t cursor = 0;

  if (!h)
    return;
  ret = h->code_picker_return_prompt;
  if (ret) {
    snprintf(kind, sizeof(kind), "%s", h->code_picker_return_kind);
    snprintf(target, sizeof(target), "%s", h->code_picker_return_target);
    snprintf(view, sizeof(view), "%s", h->code_picker_return_view);
    snprintf(session, sizeof(session), "%s", h->code_picker_return_session);
    snprintf(text, sizeof(text), "%s", h->code_picker_return_text);
    cursor = h->code_picker_return_cursor;
  }
  host_prompt_clear(h, event);
  if (ret && kind[0]) {
    size_t len;

    host_prompt_open(h, kind, target, view, session, text);
    len = strlen(h->host_prompt_text);
    h->host_prompt_cursor = cursor <= len ? cursor : len;
    if (h->prompt_editor)
      host_prompt_editor_apply_text(h, h->host_prompt_text,
                                    h->host_prompt_cursor);
    h->redraw_needed = 1;
  }
}

static int host_code_picker_submit_new_model(Host *h, const char *provider,
                                             const char *model,
                                             const char *variant) {
  const ServiceView *sv;
  const ServiceViewEntry *ce;
  const char *code;
  int ok;

  sv = h && h->svc ? service_client_view(h->svc) : NULL;
  ce = sv && h->code_picker_view[0]
           ? service_view_find_entry(sv, h->code_picker_view) : NULL;
  if (!ce || !host_entry_is_code_new(ce)) {
    printf("info host_prompt_result kind=code-model-picker action=submit "
           "provider=%s model=%s variant=%s ok=0 response_ok=0 "
           "code=model_missing no_mutation=1\n",
           provider ? provider : "", model ? model : "",
           variant ? variant : "");
    fflush(stdout);
    host_prompt_error_log(h, "model_missing");
    h->redraw_needed = 1;
    return 1;
  }
  ok = host_code_new_update_model(h, ce, provider, model, variant, "prompt");
  if (!ok) {
    code = service_client_last_code(h->svc);
    printf("info host_prompt_result kind=code-model-picker action=submit "
           "provider=%s model=%s variant=%s ok=0 response_ok=0 code=%s "
           "no_mutation=1\n",
           provider ? provider : "", model ? model : "",
           variant ? variant : "", code ? code : "error");
    fflush(stdout);
    host_prompt_error_log(h, code && code[0] ? code : "model_error");
    h->redraw_needed = 1;
    return 1;
  }
  printf("info host_prompt_result kind=code-model-picker action=submit "
         "provider=%s model=%s variant=%s ok=1 response_ok=1 code=\n",
         provider ? provider : "", model ? model : "",
         variant ? variant : "");
  fflush(stdout);
  host_code_picker_done(h, "submit");
  return 1;
}

static int host_code_picker_submit(Host *h) {
  char session[160];
  char provider[HOST_CODE_ID_CAP];
  char model[HOST_CODE_ID_CAP];
  char variant[64];
  int count;
  int sel;
  int ok;
  const char *code;

  if (!h || !h->host_prompt_active)
    return 0;
  count = host_code_picker_count(h);
  if (count <= 0) {
    host_prompt_error_log(h, "no_items");
    return 1;
  }
  if (h->code_picker_selection < 0)
    h->code_picker_selection = 0;
  if (h->code_picker_selection >= count)
    h->code_picker_selection = count - 1;
  sel = h->code_picker_selection;
  snprintf(session, sizeof(session), "%s",
           h->code_picker_session[0] ? h->code_picker_session
                                     : h->host_prompt_session);
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0) {
    const HostCodeAgentItem *a = &h->code_agents[sel];

    snprintf(model, sizeof(model), "%s", a->id);
    if (h->code_picker_save_scope[0]) {
      ok = host_code_save_default_agent(h, model, h->code_picker_save_scope,
                                        "prompt");
      printf("info host_prompt_result kind=code-agent-picker action=submit "
             "agent=%s scope=%s ok=%d response_ok=%d code=%s\n",
             model, h->code_picker_save_scope, ok, ok,
             ok ? "" : "default_save_failed");
      fflush(stdout);
      if (!ok) {
        host_prompt_error_log(h, "agent_error");
        h->redraw_needed = 1;
        return 1;
      }
      host_code_picker_done(h, "submit");
      return 1;
    }
    if (h->code_picker_code_new) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *ce = sv
          ? service_view_find_entry(sv, h->code_picker_view) : NULL;

      ok = ce && host_code_new_update_control(h, ce, "agent", model, "prompt");
      if (!ok) {
        printf("info host_prompt_result kind=code-agent-picker action=submit "
               "agent=%s ok=0 response_ok=0 code=agent_error no_mutation=1\n",
               model);
        fflush(stdout);
        host_prompt_error_log(h, "agent_error");
        h->redraw_needed = 1;
        return 1;
      }
      printf("info host_prompt_result kind=code-agent-picker action=submit "
             "agent=%s ok=1 response_ok=1 code=\n", model);
      fflush(stdout);
      host_prompt_clear(h, "submit");
      return 1;
    }
    ok = host_code_apply_agent(h, model, session, "prompt");
    if (!ok) {
      code = service_client_last_code(h->svc);
      printf("info host_prompt_result kind=code-agent-picker action=submit "
             "agent=%s ok=0 response_ok=0 code=%s no_mutation=1\n",
             model, code ? code : "error");
      fflush(stdout);
      host_prompt_error_log(h, code && code[0] ? code : "agent_error");
      h->redraw_needed = 1;
      return 1;
    }
    printf("info host_prompt_result kind=code-agent-picker action=submit "
           "agent=%s ok=1 response_ok=1 code=\n", model);
    fflush(stdout);
    host_code_picker_done(h, "submit");
    return 1;
  }
  if (h->code_picker_stage == 0) {
    const char *code;
    int i;
    int seen;

    if (sel < 0 || sel >= h->code_provider_count)
      return 1;
    snprintf(h->code_picker_provider, sizeof(h->code_picker_provider), "%s",
             h->code_providers[sel].id);
    h->code_model_count = 0;
    if (!host_code_picker_load_models(h, h->code_picker_query_session,
                                      h->code_picker_query_view, "prompt")) {
      code = service_client_last_code(h->svc);
      host_prompt_error_log(h, code && code[0] ? code : "model_error");
      h->redraw_needed = 1;
      return 1;
    }
    h->code_picker_stage = 1;
    h->code_picker_model_index = -1;
    h->code_picker_selection = 0;
    seen = 0;
    for (i = 0; i < h->code_model_count; i++) {
      if (strcmp(h->code_models[i].provider, h->code_picker_provider) != 0)
        continue;
      if (strcmp(h->code_models[i].id, h->code_picker_current_model) == 0 &&
          strcmp(h->code_models[i].provider,
                 h->code_picker_current_provider) == 0) {
        h->code_picker_selection = seen;
        break;
      }
      seen++;
    }
    h->code_picker_scroll = 0;
    host_code_picker_ensure_visible(h);
    host_prompt_log(h, "edit");
    h->redraw_needed = 1;
    return 1;
  }
  if (h->code_picker_stage == 1) {
    int idx = -1;
    int seen = 0;
    int i;

    for (i = 0; i < h->code_model_count; i++) {
      if (strcmp(h->code_models[i].provider, h->code_picker_provider) != 0)
        continue;
      if (seen == sel) {
        idx = i;
        break;
      }
      seen++;
    }
    if (idx < 0) {
      host_prompt_error_log(h, "model_missing");
      return 1;
    }
    h->code_picker_model_index = idx;
    snprintf(model, sizeof(model), "%s", h->code_models[idx].id);
    if (h->code_models[idx].n_variants > 0) {
      h->code_picker_stage = 2;
      h->code_picker_selection = 0;
      for (i = 0; i < h->code_models[idx].n_variants; i++) {
        if (strcmp(h->code_models[idx].variants[i],
                   h->code_picker_current_variant) == 0 &&
            strcmp(h->code_models[idx].id, h->code_picker_current_model) == 0) {
          h->code_picker_selection = i;
          break;
        }
      }
      h->code_picker_scroll = 0;
      host_code_picker_ensure_visible(h);
      host_prompt_log(h, "edit");
      h->redraw_needed = 1;
      return 1;
    }
    if (h->code_picker_save_scope[0]) {
      ok = host_code_save_default_model(h, h->code_picker_provider, model, "",
                                        h->code_picker_save_scope, "prompt");
      printf("info host_prompt_result kind=code-model-picker action=submit "
             "provider=%s model=%s variant= scope=%s ok=%d response_ok=%d "
             "code=%s\n",
             h->code_picker_provider, model, h->code_picker_save_scope,
             ok, ok, ok ? "" : "default_save_failed");
      fflush(stdout);
      if (!ok) {
        host_prompt_error_log(h, "model_error");
        h->redraw_needed = 1;
        return 1;
      }
      host_code_picker_done(h, "submit");
      return 1;
    }
    if (h->code_picker_code_new)
      return host_code_picker_submit_new_model(h, h->code_picker_provider,
                                               model, "");
    ok = host_code_apply_model(h, h->code_picker_provider, model, "", session,
                               "prompt");
    if (!ok) {
      code = service_client_last_code(h->svc);
      printf("info host_prompt_result kind=code-model-picker action=submit "
             "provider=%s model=%s variant= ok=0 response_ok=0 code=%s "
             "no_mutation=1\n",
             h->code_picker_provider, model, code ? code : "error");
      fflush(stdout);
      host_prompt_error_log(h, code && code[0] ? code : "model_error");
      h->redraw_needed = 1;
      return 1;
    }
    printf("info host_prompt_result kind=code-model-picker action=submit "
           "provider=%s model=%s variant= ok=1 response_ok=1 code=\n",
           h->code_picker_provider, model);
    fflush(stdout);
    host_code_picker_done(h, "submit");
    return 1;
  }
  if (h->code_picker_stage == 2) {
    if (h->code_picker_model_index < 0 ||
        h->code_picker_model_index >= h->code_model_count)
      return 1;
    snprintf(model, sizeof(model), "%s",
             h->code_models[h->code_picker_model_index].id);
    if (sel < 0 ||
        sel >= h->code_models[h->code_picker_model_index].n_variants)
      return 1;
    snprintf(variant, sizeof(variant), "%s",
             h->code_models[h->code_picker_model_index].variants[sel]);
    snprintf(provider, sizeof(provider), "%s", h->code_picker_provider);
    if (h->code_picker_save_scope[0]) {
      ok = host_code_save_default_model(h, provider, model, variant,
                                        h->code_picker_save_scope, "prompt");
      printf("info host_prompt_result kind=code-model-picker action=submit "
             "provider=%s model=%s variant=%s scope=%s ok=%d response_ok=%d "
             "code=%s\n",
             provider, model, variant, h->code_picker_save_scope,
             ok, ok, ok ? "" : "default_save_failed");
      fflush(stdout);
      if (!ok) {
        host_prompt_error_log(h, "model_error");
        h->redraw_needed = 1;
        return 1;
      }
      host_code_picker_done(h, "submit");
      return 1;
    }
    if (h->code_picker_code_new)
      return host_code_picker_submit_new_model(h, provider, model, variant);
    ok = host_code_apply_model(h, provider, model, variant, session, "prompt");
    if (!ok) {
      code = service_client_last_code(h->svc);
      printf("info host_prompt_result kind=code-model-picker action=submit "
             "provider=%s model=%s variant=%s ok=0 response_ok=0 code=%s "
             "no_mutation=1\n",
             provider, model, variant, code ? code : "error");
      fflush(stdout);
      host_prompt_error_log(h, code && code[0] ? code : "model_error");
      h->redraw_needed = 1;
      return 1;
    }
    printf("info host_prompt_result kind=code-model-picker action=submit "
           "provider=%s model=%s variant=%s ok=1 response_ok=1 code=\n",
           provider, model, variant);
    fflush(stdout);
    host_code_picker_done(h, "submit");
    return 1;
  }
  return 1;
}

static void host_code_picker_page(Host *h, int dir) {
  int count = host_code_picker_count(h);
  int rows = host_code_picker_rows(h);
  int step;
  int max_scroll;
  int old_scroll = h->code_picker_scroll;
  int before_scroll = old_scroll;
  int before_sel = h->code_picker_selection;
  int scroll;
  int sel;

  if (count <= 0 || dir == 0)
    return;
  if (rows < 1)
    rows = 1;
  step = rows > 1 ? rows - 1 : 1;
  max_scroll = count > rows ? count - rows : 0;
  if (before_scroll < 0)
    before_scroll = 0;
  if (before_scroll > max_scroll)
    before_scroll = max_scroll;
  scroll = before_scroll + dir * step;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  h->code_picker_scroll = scroll;
  if (scroll == before_scroll) {
    sel = dir > 0 ? count - 1 : 0;
  }
  else {
    sel = before_sel;
    if (sel < scroll)
      sel = scroll;
    if (sel >= scroll + rows)
      sel = scroll + rows - 1;
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
  }
  h->code_picker_selection = sel;
  host_code_picker_ensure_visible(h);
  if (h->code_picker_selection != before_sel ||
      h->code_picker_scroll != old_scroll)
    host_prompt_log(h, "edit");
  h->redraw_needed = 1;
}

static int host_code_picker_key(Host *h, const char *seq) {
  int count = host_code_picker_count(h);
  int sel = h->code_picker_selection;
  int delta = 0;
  int page_dir = 0;

  if (!seq)
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    printf("info host_prompt_result kind=%s action=cancel ok=1 "
           "result=cancel no_mutation=1\n",
           h->host_prompt_kind);
    fflush(stdout);
    host_code_picker_done(h, "cancel");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0)
    return host_code_picker_submit(h);
  if (count <= 0) {
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
      strcmp(seq, "C-n") == 0 || strcmp(seq, "n") == 0)
    delta = 1;
  else if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
           strcmp(seq, "C-p") == 0 || strcmp(seq, "p") == 0)
    delta = -1;
  else if (strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
           strcmp(seq, "C-v") == 0)
    page_dir = 1;
  else if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
           strcmp(seq, "A-v") == 0)
    page_dir = -1;
  else if (strcmp(seq, "Home") == 0)
    sel = 0;
  else if (strcmp(seq, "End") == 0)
    sel = count - 1;
  else {
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (page_dir != 0) {
    host_code_picker_page(h, page_dir);
    return 1;
  }
  if (delta != 0) {
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
    sel += delta;
  }
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  if (sel != h->code_picker_selection) {
    h->code_picker_selection = sel;
    host_code_picker_ensure_visible(h);
    host_prompt_log(h, "edit");
  }
  h->redraw_needed = 1;
  return 1;
}

static void host_code_picker_header(const Host *h, char *out, size_t cap) {
  const char *scope_tag = "";
  const char *kind_label = "Code model";

  if (!h || !out || cap == 0)
    return;
  if (h->code_picker_save_scope[0]) {
    if (strcmp(h->code_picker_save_scope, "global") == 0)
      scope_tag = " (global)";
    else if (strcmp(h->code_picker_save_scope, "profile") == 0)
      scope_tag = " (profile)";
  }
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0)
    kind_label = "Code agent";
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0) {
    snprintf(out, cap, HOST_CODE_AGENT_GLYPH " %s%s", kind_label, scope_tag);
    return;
  }
  if (h->code_picker_stage == 0)
    snprintf(out, cap, HOST_CODE_AGENT_GLYPH " %s%s: provider", kind_label,
             scope_tag);
  else if (h->code_picker_stage == 1)
    snprintf(out, cap, HOST_CODE_AGENT_GLYPH " %s%s: %s", kind_label,
             scope_tag, h->code_picker_provider);
  else if (h->code_picker_model_index >= 0 &&
           h->code_picker_model_index < h->code_model_count)
    snprintf(out, cap, HOST_CODE_AGENT_GLYPH " %s%s: %s/%s",
             kind_label, scope_tag, h->code_picker_provider,
             h->code_models[h->code_picker_model_index].id);
  else
    snprintf(out, cap, HOST_CODE_AGENT_GLYPH " %s%s", kind_label, scope_tag);
}

void host_code_picker_draw(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  int s;
  int x0;
  int x1;
  int y0;
  int y1;
  int count;
  int rows;
  int header_row = 1;
  int i;
  int sel;
  int scroll;
  char header[256];

  if (!h || !b || !h->host_prompt_active)
    return;
  if (strcmp(h->host_prompt_kind, "code-agent-picker") != 0 &&
      strcmp(h->host_prompt_kind, "code-model-picker") != 0)
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  count = host_code_picker_count(h);
  sel = h->code_picker_selection;
  if (count > 0) {
    if (sel < 0)
      sel = 0;
    if (sel >= count)
      sel = count - 1;
  }
  host_code_picker_header(h, header, sizeof(header));
  {
    char title[400];
    double baseline = (double)y0 + (double)h->ascent_px;
    double tx = (double)(x0 + 6 * s);
    const char *body = title;

    snprintf(title, sizeof(title), "%s  (%d items)", header, count);
    host_ui_text_log(h, "code-picker", title);
    /* ⚡ renders with a one-cell monospace advance (as in user-meta rows);
     * draw it separately so plain draw_text_run does not insert a wide-cell
     * gap before the title text. */
    if (strncmp(body, HOST_CODE_AGENT_GLYPH, 3) == 0) {
      draw_text_run(h, b, HOST_CODE_AGENT_GLYPH, 3, tx, baseline,
                    x0, y0, x1, y1, pal->text_emph, 0);
      tx += h->cell_w;
      body += 3;
    }
    if (body[0])
      draw_text_run(h, b, body, strlen(body), tx, baseline,
                    x0, y0, x1, y1, pal->text_emph, 0);
  }
  rows = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - header_row;
  if (rows < 1)
    rows = 1;
  scroll = h->code_picker_scroll;
  if (scroll < 0)
    scroll = 0;
  if (count > 0 && scroll > sel)
    scroll = sel;
  if (count > 0 && scroll + rows > count)
    scroll = count - rows;
  if (scroll < 0)
    scroll = 0;
  for (i = 0; i < rows; i++) {
    int idx = scroll + i;
    int row_y = y0 + (header_row + i) * h->line_h;
    char label[512];
    char line[768];
    int current = 0;
    size_t used = 0;
    double baseline;

    if (idx >= count)
      break;
    if (row_y + h->line_h > y1)
      break;
    if (idx == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    host_code_picker_row_label(h, idx, label, sizeof(label));
    if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0) {
      if (idx >= 0 && idx < h->code_agent_count)
        current = strcmp(h->code_agents[idx].id,
                         h->code_picker_current_agent) == 0;
    }
    else if (h->code_picker_stage == 0) {
      current = strcmp(h->code_providers[idx].id,
                       h->code_picker_current_provider) == 0;
    }
    else if (h->code_picker_stage == 1) {
      int mi = -1;
      int seen = 0;
      int k;

      for (k = 0; k < h->code_model_count; k++) {
        if (strcmp(h->code_models[k].provider, h->code_picker_provider) != 0)
          continue;
        if (seen == idx) {
          mi = k;
          break;
        }
        seen++;
      }
      if (mi >= 0)
        current = strcmp(h->code_models[mi].id,
                         h->code_picker_current_model) == 0 &&
                  strcmp(h->code_models[mi].provider,
                         h->code_picker_current_provider) == 0;
    }
    else if (h->code_picker_stage == 2 &&
             h->code_picker_model_index >= 0 &&
             h->code_picker_model_index < h->code_model_count) {
      current = idx < h->code_models[h->code_picker_model_index].n_variants &&
                strcmp(h->code_models[h->code_picker_model_index].variants[idx],
                       h->code_picker_current_variant) == 0 &&
                strcmp(h->code_models[h->code_picker_model_index].id,
                       h->code_picker_current_model) == 0;
    }
    /* Selection uses the row background + text_emph colour; no "> " marker. */
    snprintf(line, sizeof(line), "%s%s", label,
             current ? "  [current]" : "");
    used = strlen(line);
    (void)used;
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s), baseline,
                  x0, y0, x1, y1, idx == sel ? pal->text_emph : pal->text_dim,
                  0);
  }
}

static int host_prompt_key_impl(Host *h, const char *seq) {
  if (!h->host_prompt_active)
    return h->code_new_editing ? host_code_new_key(h, seq) : 0;
  if (!seq)
    return 1;
  if (h->host_prompt_quote_pending)
    return host_prompt_quote_key(h, seq);
  if (host_prompt_code_mounts_active(h)) {
    int focus = h->host_prompt_mounts_focus;

    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_prompt_code_mounts_log(h, "cancel", "key");
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (strcmp(seq, "Tab") == 0 || strcmp(seq, "C-i") == 0 ||
        strcmp(seq, "BackTab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0) {
      host_prompt_code_mounts_focus(h, -1, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_prompt_submit(h);
      return 1;
    }
    if (focus) {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
          strcmp(seq, "C-n") == 0) {
        host_prompt_code_mounts_move(h, 1, 0, "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
          strcmp(seq, "C-p") == 0) {
        host_prompt_code_mounts_move(h, -1, 0, "key");
        return 1;
      }
      if (strcmp(seq, "Home") == 0) {
        host_prompt_code_mounts_move(h, 0, 1, "key");
        return 1;
      }
      if (strcmp(seq, "End") == 0) {
        host_prompt_code_mounts_move(h, 0, -1, "key");
        return 1;
      }
      if (strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
          strcmp(seq, "C-v") == 0) {
        host_prompt_code_mounts_move(h, 1, 2, "key");
        return 1;
      }
      if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
          strcmp(seq, "A-v") == 0) {
        host_prompt_code_mounts_move(h, -1, -2, "key");
        return 1;
      }
      if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
        host_prompt_code_mounts_toggle(h, -1, "key");
        return 1;
      }
      host_key_empty(h, seq, "key");
      return 1;
    }
  }
  if (host_prompt_is_editable_kind(h) &&
      (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) &&
      host_prompt_clear_active_region(h))
    return 1;
  if (strcmp(h->host_prompt_kind, "describe-key") == 0)
    return host_describe_key_input(h, seq);
  if (host_prompt_is_yesno(h->host_prompt_kind))
    return host_prompt_confirm_key(h, seq);
  if (strcmp(h->host_prompt_kind, "workspace-symbol") == 0) {
    int delta = 0;
    int page = 0;

    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_workspace_symbol_cancel(h, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      (void)host_workspace_symbol_activate(h, "key", 0);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0)
      delta = 1;
    else if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0)
      delta = -1;
    else if (strcmp(seq, "Page_Down") == 0 ||
             strcmp(seq, "PageDown") == 0 || strcmp(seq, "C-v") == 0)
      page = 2;
    else if (strcmp(seq, "Page_Up") == 0 ||
             strcmp(seq, "PageUp") == 0 || strcmp(seq, "A-v") == 0)
      page = -2;
    if (delta != 0 || page != 0) {
      host_workspace_symbol_move(h, delta, page, "key");
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "references-list") == 0) {
    int delta = 0;
    int page = 0;

    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_references_cancel(h, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      (void)host_references_activate(h, "key", 0);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
        strcmp(seq, "C-n") == 0 || strcmp(seq, "n") == 0)
      delta = 1;
    else if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
             strcmp(seq, "C-p") == 0 || strcmp(seq, "p") == 0)
      delta = -1;
    else if (strcmp(seq, "Page_Down") == 0 ||
             strcmp(seq, "PageDown") == 0 || strcmp(seq, "C-v") == 0)
      page = 2;
    else if (strcmp(seq, "Page_Up") == 0 ||
             strcmp(seq, "PageUp") == 0 || strcmp(seq, "A-v") == 0)
      page = -2;
    else if (strcmp(seq, "Home") == 0)
      page = 1;
    else if (strcmp(seq, "End") == 0)
      page = -1;
    if (delta != 0 || page != 0) {
      host_references_move(h, delta, page, "key");
      return 1;
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "goto-picker") == 0) {
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_goto_picker_cancel(h, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_goto_picker_activate(h, "key");
      return 1;
    }
    {
      int delta = 0;
      int page = 0;

      if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
          strcmp(seq, "C-n") == 0 || strcmp(seq, "n") == 0)
        delta = 1;
      else if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
               strcmp(seq, "C-p") == 0 || strcmp(seq, "p") == 0)
        delta = -1;
      else if (strcmp(seq, "Page_Down") == 0 ||
               strcmp(seq, "PageDown") == 0 || strcmp(seq, "C-v") == 0)
        page = 2;
      else if (strcmp(seq, "Page_Up") == 0 ||
               strcmp(seq, "PageUp") == 0 || strcmp(seq, "A-v") == 0)
        page = -2;
      else if (strcmp(seq, "Home") == 0)
        page = 1;
      else if (strcmp(seq, "End") == 0)
        page = -1;
      if (delta != 0 || page != 0) {
        host_goto_picker_move(h, delta, page, "key");
        return 1;
      }
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
      strcmp(h->host_prompt_kind, "code-model-picker") == 0)
    return host_code_picker_key(h, seq);
  if (strcmp(h->host_prompt_kind, "man-query") == 0) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_man_submit_prompt(h, "key");
      return 1;
    }
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_man_cancel_ui(h, "key");
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "man-section") == 0) {
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      (void)host_man_pick_submit(h, "key");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
        (h->host_prompt_text[0] == '\0' &&
         (strcmp(seq, "n") == 0 || strcmp(seq, "j") == 0))) {
      host_man_pick_move(h, 1, "key");
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
        (h->host_prompt_text[0] == '\0' &&
         (strcmp(seq, "p") == 0 || strcmp(seq, "k") == 0))) {
      host_man_pick_move(h, -1, "key");
      return 1;
    }
    if (strcmp(seq, "Home") == 0) {
      h->man.pick_selection = 0;
      h->man.pick_error[0] = '\0';
      h->redraw_needed = 1;
      return 1;
    }
    if (strcmp(seq, "End") == 0) {
      int count = host_man_pick_count(h);

      if (count > 0)
        h->man.pick_selection = count - 1;
      h->man.pick_error[0] = '\0';
      h->redraw_needed = 1;
      return 1;
    }
    h->man.pick_error[0] = '\0';
    return host_prompt_editor_key(h, seq);
  }
  if (strcmp(h->host_prompt_kind, "search-query") == 0) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_search_submit_query(h, "key");
      return 1;
    }
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_search_cancel_ui(h, "key");
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_search_history_recall(h, -1);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_search_history_recall(h, 1);
      return 1;
    }
    if (h->search.kind == HOST_SEARCH_KIND_FILES && strcmp(seq, "Tab") == 0) {
      snprintf(h->search.query, sizeof(h->search.query), "%.1024s",
               h->host_prompt_text);
      host_prompt_open(h, "search-path", "", "", "",
                       h->search.path[0] ? h->search.path : ".");
      return 1;
    }
    if (h->search.kind == HOST_SEARCH_KIND_FILES &&
        (strcmp(seq, "A-c") == 0 || strcmp(seq, "C-c") == 0)) {
      h->search.case_sensitive = h->search.case_sensitive ? 0 : 1;
      printf("info search_option case_sensitive=%d event=key\n",
             h->search.case_sensitive);
      fflush(stdout);
      host_prompt_log(h, "edit");
      h->redraw_needed = 1;
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "search-path") == 0) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_search_submit_path(h, "key");
      return 1;
    }
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_search_cancel_ui(h, "key");
      return 1;
    }
    if (strcmp(seq, "Tab") == 0) {
      char pathbuf[HOST_SEARCH_PATH_CAP];

      snprintf(pathbuf, sizeof(pathbuf), "%s",
               h->host_prompt_text[0] ? h->host_prompt_text : ".");
      snprintf(h->search.path, sizeof(h->search.path), "%s", pathbuf);
      host_prompt_open(h, "search-query", "", "", "", h->search.query);
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "search-results") == 0) {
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
    if (strcmp(seq, "Home") == 0) {
      host_search_select_index(h, 0, "key");
      return 1;
    }
    if (strcmp(seq, "End") == 0) {
      host_search_select_index(h, 0x7fffffff, "key");
      return 1;
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "execute") == 0 ||
      strcmp(h->host_prompt_kind, "describe-command") == 0) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_prompt_submit(h);
      return 1;
    }
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0) {
      host_execute_move(h, 1);
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0) {
      host_execute_move(h, -1);
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "open-recent") == 0) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      host_prompt_submit(h);
      return 1;
    }
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
        strcmp(seq, "A-n") == 0 || strcmp(seq, "C-r") == 0 ||
        strcmp(seq, "n") == 0) {
      host_prompt_recent_select_move(h, 1, "key");
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
        strcmp(seq, "A-p") == 0 || strcmp(seq, "p") == 0) {
      host_prompt_recent_select_move(h, -1, "key");
      return 1;
    }
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "open-file") == 0 ||
      strcmp(h->host_prompt_kind, "open-dir") == 0) {
    int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
    int rec_count = host_recent_list_count(h, is_dir);
    int rec_sel = h->host_prompt_recent_cursor;

    if (strcmp(seq, "Tab") == 0) {
      if (rec_sel >= 0) {
        h->host_prompt_recent_cursor = -1;
        host_file_prompt_leave_recent(h, "key");
      }
      host_file_prompt_tab(h);
      return 1;
    }
    if (strcmp(seq, "C-r") == 0 || strcmp(seq, "A-n") == 0) {
      (void)host_file_prompt_recent(h, 1, "key");
      return 1;
    }
    if (strcmp(seq, "A-p") == 0) {
      (void)host_file_prompt_recent(h, -1, "key");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0) {
      if (rec_sel >= 0) {
        if (rec_sel + 1 < rec_count) {
          host_file_prompt_select_recent(h, rec_sel + 1, "key");
        }
        else if (h->host_prompt_suggest_count > 0) {
          h->host_prompt_recent_cursor = -1;
          host_file_prompt_leave_recent(h, "key");
          (void)host_file_prompt_cycle(h, 1, "key");
        }
        else if (rec_count > 0) {
          host_file_prompt_select_recent(h, 0, "key");
        }
      }
      else if (h->host_prompt_suggest_count > 0) {
        int count = h->host_prompt_suggest_count;

        if (h->host_prompt_cycle_active &&
            h->host_prompt_suggest_selected == count - 1 && rec_count > 0) {
          host_file_prompt_select_recent(h, 0, "key");
        }
        else {
          (void)host_file_prompt_cycle(h, 1, "key");
        }
      }
      else if (rec_count > 0) {
        host_file_prompt_select_recent(h, 0, "key");
      }
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0) {
      if (rec_sel >= 0) {
        if (rec_sel > 0) {
          host_file_prompt_select_recent(h, rec_sel - 1, "key");
        }
        else if (h->host_prompt_suggest_count > 0) {
          h->host_prompt_recent_cursor = -1;
          host_file_prompt_leave_recent(h, "key");
          if (!h->host_prompt_cycle_active)
            (void)host_file_prompt_cycle(h, -1, "key");
          else
            h->redraw_needed = 1;
        }
        else if (rec_count > 0) {
          host_file_prompt_select_recent(h, rec_count - 1, "key");
        }
      }
      else if (h->host_prompt_suggest_count > 0) {
        (void)host_file_prompt_cycle(h, -1, "key");
      }
      else if (rec_count > 0) {
        host_file_prompt_select_recent(h, rec_count - 1, "key");
      }
      return 1;
    }
  }
  if (strcmp(h->host_prompt_kind, "top-filter") == 0) {
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_processes_filter_history_recall(h, -1);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_processes_filter_history_recall(h, 1);
      return 1;
    }
  }
  if (host_prompt_is_command_prompt(h)) {
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_prompt_history_recall(h, -1);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_prompt_history_recall(h, 1);
      return 1;
    }
  }
  if (host_prompt_is_code_kind(h)) {
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_code_history_recall(h, -1);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_code_history_recall(h, 1);
      return 1;
    }
  }
  if (host_prompt_is_dir_history_kind(h)) {
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_prompt_history_recall(h, -1);
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_prompt_history_recall(h, 1);
      return 1;
    }
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
    host_prompt_submit(h);
    return 1;
  }
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_prompt_clear(h, "cancel");
    return 1;
  }
  return host_prompt_editor_key(h, seq);
}


int host_prompt_key(Host *h, const char *seq) {
  int r;

  if (!h)
    return 0;
  r = host_prompt_key_impl(h, seq);
  host_prompt_note_partial(h);
  return r;
}


int host_prompt_accepts_prefixed_key(const Host *h, const char *seq) {
  if (!h || !h->host_prompt_active || !seq)
    return 0;
  if (!host_prompt_is_editable_kind(h))
    return 0;
  return strcmp(seq, "C-x u") == 0 || strcmp(seq, "C-x C-r") == 0 ||
         strcmp(seq, "C-x r") == 0 || strcmp(seq, "C-x C-x") == 0 ||
         strcmp(seq, "C-x t") == 0 || strcmp(seq, "C-x Tab") == 0 ||
         strcmp(seq, "C-c ;") == 0 || strcmp(seq, "C-c C-c") == 0 ||
         strcmp(seq, "C-c C-r") == 0;
}


/* Non-editable list pickers route plain Wayland text keys through
 * host_apply_key_seq so n/p move like C-n/C-p; editable prompt kinds keep
 * inserting n/p into their text. */
int host_prompt_is_list_picker(const Host *h) {
  if (!h || !h->host_prompt_active)
    return 0;
  return strcmp(h->host_prompt_kind, "search-results") == 0 ||
         strcmp(h->host_prompt_kind, "references-list") == 0 ||
         strcmp(h->host_prompt_kind, "goto-picker") == 0 ||
         strcmp(h->host_prompt_kind, "open-recent") == 0 ||
         strcmp(h->host_prompt_kind, "man-section") == 0 ||
         strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
         strcmp(h->host_prompt_kind, "code-model-picker") == 0;
}


static int host_prompt_text_impl(Host *h, const char *text) {
  if (!h->host_prompt_active)
    return h->code_new_editing ? host_code_new_text(h, text) : 0;
  if (strcmp(h->host_prompt_kind, "man-section") == 0)
    h->man.pick_error[0] = '\0';
  if (strcmp(h->host_prompt_kind, "describe-key") == 0)
    return host_describe_key_input(h, text);
  if (strcmp(h->host_prompt_kind, "search-results") == 0) {
    host_key_empty(h, text && text[0] && !text[1] ? text : "<text>", "text");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "goto-picker") == 0) {
    if (text && text[0] && !text[1])
      return host_prompt_key(h, text);
    host_key_empty(h, "<text>", "text");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "references-list") == 0) {
    if (text && text[0] && !text[1])
      return host_prompt_key(h, text);
    host_key_empty(h, "<text>", "text");
    return 1;
  }
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
      strcmp(h->host_prompt_kind, "code-model-picker") == 0) {
    if (text && text[0] && !text[1])
      return host_code_picker_key(h, text);
    host_key_empty(h, "<text>", "text");
    return 1;
  }
  if (host_prompt_is_yesno(h->host_prompt_kind)) {
    if (strcmp(text, "y") == 0 || strcmp(text, "Y") == 0) {
      host_prompt_confirm_action_log(h, "submit", 0, "text");
      host_prompt_submit(h);
      return 1;
    }
    if (strcmp(text, "n") == 0 || strcmp(text, "N") == 0)
      return host_prompt_confirm_no(h, "text");
    if (strcmp(text, "c") == 0 || strcmp(text, "C") == 0)
      return host_prompt_confirm_cancel(h, "text");
    host_key_empty(h, text && text[0] && !text[1] ? text : "<text>", "text");
    return 1;
  }
  if (h->host_prompt_quote_pending) {
    int reps = h->host_prompt_quote_universal_arg;

    h->host_prompt_quote_pending = 0;
    h->host_prompt_quote_universal_arg = 0;
    if (text && text[0])
      host_prompt_editor_insert_repeat(h, text, reps);
    return 1;
  }
  host_prompt_editor_insert_text(h, text ? text : "");
  return 1;
}


int host_prompt_text(Host *h, const char *text) {
  int r;

  if (!h)
    return 0;
  r = host_prompt_text_impl(h, text);
  host_prompt_note_partial(h);
  return r;
}


/* ---------- persistent New Code Session builtin buffer ----------
 * Each draft is a service builtin view (surface code-new) in the shared ring/
 * layout/restore state. The host renders/edits the focused draft inside its
 * pane (no modal overlay); title/mount/focus state is pushed to the service
 * view so switching away or restarting restores the draft. */

int host_code_new_focused(const Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !h->svc || !h->code_new_editing || h->host_prompt_active)
    return 0;
  v = service_client_view(h->svc);
  e = v ? service_active_entry(v) : NULL;
  return e && e->has_builtin && e->builtin_surface &&
         strcmp(e->builtin_surface, "code-new") == 0;
}

/* Shared layout for the built-in code-new mount checklist lives in
 * HostCodeNewLayout above; the renderer and pointer hit-tester both use it so
 * row/column cell coordinates and the scroll window cannot drift apart. */
static int host_code_new_mount_hit(const HostCodeNewLayout *l, int row, int x,
                                   int *out_index) {
  int col;
  int r;
  int idx;

  if (out_index)
    *out_index = -1;
  if (!l || !l->mounts_active || row < 0)
    return 0;
  if (row == l->header_row)
    return 1;
  if (row < l->first_row || row >= l->first_row + l->item_rows)
    return 0;
  if (l->cols < 1 || l->mount_cell_w < 1)
    return 0;
  col = (x - l->mount_x0) / l->mount_cell_w;
  if (col < 0)
    col = 0;
  if (col >= l->cols)
    col = l->cols - 1;
  r = row - l->first_row;
  idx = l->scroll + r * l->cols + col;
  if (idx < 0 || idx >= l->count)
    return 0;
  if (out_index)
    *out_index = idx;
  return 2;
}

int host_code_new_prompt_pointer_click(Host *h, double lx, double ly,
                                       const char *source) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  const ServiceViewEntry *e;
  HostPromptMetaGeom mg;
  HostCodeNewLayout layout;
  char pane_id[96];
  char view_id[96];
  const char *src = source && source[0] ? source : "pointer";
  int s;
  int bx;
  int by;
  int i;
  int active;
  int content_y0;
  int content_rows;
  int row = 0;
  int mount_row = -1;
  int mount_kind = 0;
  int title_click = 0;
  int title_row = 0;
  int title_col = 0;
  size_t title_off = 0;
  size_t title_len = 0;

  if (!h || !h->svc || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *q = &v->panes[i];
    int px0;
    int px1;
    int py0;
    int py1;

    if (q->cols <= 0 || q->rows <= 0)
      continue;
    px0 = h->margin_px + (int)llround((double)q->x * h->cell_w);
    px1 = h->margin_px +
          (int)llround((double)(q->x + q->cols) * h->cell_w);
    py0 = h->content_top + q->y * h->line_h;
    py1 = h->content_top + (q->y + q->rows) * h->line_h;
    if (bx >= px0 && bx < px1 && by >= py0 && by < py1) {
      p = q;
      break;
    }
  }
  if (!p || !p->view)
    return 0;
  e = service_view_find_entry(v, p->view);
  if (!e || !host_entry_is_code_new(e))
    return 0;
  {
    int is_enter = 0;
    int is_model = 0;

    if (host_code_new_prompt_enter_geom(h, p, &mg)) {
      is_enter = host_prompt_meta_enter_hit(&mg, h, lx, ly);
      is_model = host_prompt_meta_model_hit(&mg, h, lx, ly);
    }
    if (!is_enter && !is_model) {
      int px0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      int px1 = h->margin_px +
                (int)llround((double)(p->x + p->cols) * h->cell_w);
      int py0 = h->content_top + p->y * h->line_h;
      int py1 = h->content_top + (p->y + p->rows) * h->line_h;

      if (px0 < 0)
        px0 = 0;
      if (px1 > h->width * s)
        px1 = h->width * s;
      if (py0 < h->content_top)
        py0 = h->content_top;
      if (py1 > h->status_top)
        py1 = h->status_top;
      content_y0 = py0 + host_pane_modeline_rows(h, p) * h->line_h;
      content_rows = host_pane_render_rows(h, p);
      if (content_y0 > py1)
        content_y0 = py1;
      row = (by - content_y0) / h->line_h;
      if (!host_code_new_layout(h, px0, px1, content_rows, &layout))
        return 0;
      {
        int input_y0 = content_y0 + layout.base_row * h->line_h;
        int input_clip_rows = content_rows - layout.base_row;
        int input_cols = layout.input_cols;
        int input_rows = layout.input_rows;
        int field_rows;

        if (input_clip_rows < 1)
          input_clip_rows = 1;
        field_rows = input_rows < input_clip_rows ? input_rows
                                                  : input_clip_rows;
        if (bx >= px0 && bx < px1 && by >= input_y0 &&
            by < input_y0 + field_rows * h->line_h) {
          char copy[sizeof(h->host_prompt_text)];
          char *text = h->host_prompt_text;
          int tx0 = 0;
          int tx1 = 0;
          double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
          int raw;
          int total_rows;
          int visible_lines;
          int first_line;
          int max_first;
          int target_line;
          size_t line_start = 0;
          size_t line_end = 0;

          host_code_new_text_x_bounds(h, px0, px1, &tx0, &tx1);
          raw = (int)floor(((double)bx - (double)tx0) / cw);
          if (raw < 0)
            raw = 0;
          title_len = strlen(text);
          snprintf(copy, sizeof(copy), "%s", text);
          total_rows = layout.wrap_rows;
          if (total_rows < 1)
            total_rows = 1;
          visible_lines = input_rows < total_rows ? input_rows : total_rows;
          first_line = h->host_prompt_scroll_line;
          if (first_line < 0)
            first_line = 0;
          max_first = total_rows - visible_lines;
          if (max_first < 0)
            max_first = 0;
          if (first_line > max_first)
            first_line = max_first;
          target_line =
              first_line + (int)((by - input_y0) / h->line_h);
          if (target_line < 0)
            target_line = 0;
          if (target_line >= total_rows)
            target_line = total_rows - 1;
          h->host_prompt_scroll_line = first_line;
          host_prompt_visual_row_bounds(copy, title_len, input_cols,
                                        target_line, &line_start, &line_end);
          title_off = host_prompt_panel_click_offset(copy, title_len,
                                                     line_start, line_end, raw);
          title_row = target_line;
          title_col = raw;
          title_click = 1;
        }
      }
      if (!title_click) {
        mount_kind = host_code_new_mount_hit(&layout, row, bx, &mount_row);
        if (mount_kind == 0)
          return 0;
      }
    }
    snprintf(pane_id, sizeof(pane_id), "%s", p->id ? p->id : "");
    snprintf(view_id, sizeof(view_id), "%s", e->id ? e->id : p->view);
    active = v->active_pane && pane_id[0] &&
             strcmp(v->active_pane, pane_id) == 0;
    if (!active && pane_id[0]) {
      char esc[256];
      char fields[384];

      if (json_escape_string(pane_id, esc, sizeof(esc)) == 0) {
        snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc);
        (void)host_send_window_request(h, "focus", fields);
      }
    }
    host_code_new_sync_ui(h);
    if (!host_code_new_focused(h) || strcmp(h->code_new_view, view_id) != 0) {
      h->redraw_needed = 1;
      return 1;
    }
    if (title_click) {
      char copy[sizeof(h->host_prompt_text)];
      int was_mounts = h->host_prompt_mounts_focus;

      snprintf(copy, sizeof(copy), "%s", h->host_prompt_text);
      host_prompt_set_text(h, copy, title_off);
      if (was_mounts && host_prompt_code_mounts_active(h))
        host_prompt_code_mounts_focus(h, 0, src);
      else {
        h->host_prompt_mounts_focus = 0;
        host_prompt_log(h, "edit");
        if (h->code_new_editing && !h->host_prompt_active)
          host_code_new_push_state(h, "title_click");
      }
      printf("info prompt_pointer kind=code-new action=cursor source=%s "
             "row=%d index=%zu count=%zu reason=input col=%d scroll_col=0\n",
             src, title_row, title_off, title_len, title_col);
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    if (mount_kind == 1) {
      printf("info prompt_pointer kind=code-new action=activate source=%s "
             "row=%d index=-1 count=%d reason=mounts_header\n", src, row,
             layout.count);
      host_prompt_code_mounts_focus(h, 1, src);
      h->redraw_needed = 1;
      return 1;
    }
    if (mount_kind == 2) {
      printf("info prompt_pointer kind=code-new action=activate source=%s "
             "row=%d index=%d count=%d reason=mount\n", src, row, mount_row,
             layout.count);
      host_prompt_code_mounts_focus(h, 1, src);
      host_prompt_code_mounts_toggle(h, mount_row, src);
      h->redraw_needed = 1;
      return 1;
    }
    if (is_model) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

      printf("info prompt_pointer kind=code-new action=activate source=%s "
             "row=0 index=-1 count=0 reason=model\n", src);
      printf("info code_new action=model-picker source=%s view=%s\n", src,
             view_id);
      fflush(stdout);
      if (ae && host_entry_is_code_new(ae))
        host_code_picker_open_model(h, ae, src);
      h->redraw_needed = 1;
      return 1;
    }
    printf("info prompt_pointer kind=code-new action=activate source=%s row=0 "
           "index=-1 count=0 reason=enter\n", src);
    printf("info code_new action=submit source=%s view=%s click=enter\n", src,
           view_id);
    fflush(stdout);
    (void)host_prompt_submit(h);
    h->redraw_needed = 1;
    return 1;
  }
}

static int host_code_new_mount_selected_saved(const ServiceViewEntry *e,
                                              const char *path) {
  int i;

  if (!e || !e->builtin_mounts || !path)
    return 0;
  for (i = 0; i < e->n_builtin_mounts; i++) {
    if (e->builtin_mounts[i] && strcmp(e->builtin_mounts[i], path) == 0)
      return 1;
  }
  return 0;
}

/* Fetch code-mounts candidates for the active draft directory and populate
 * the bounded host mount checklist. When saved is non-NULL, restore saved
 * selected paths (reconciled against live candidates); otherwise use the
 * service defaults/value rule. */
static int host_code_new_fetch_mounts(Host *h, const char *source,
                                      const char *log_action, int log_open,
                                      const ServiceViewEntry *saved,
                                      const char *work_dir) {
  const ServiceCodeMounts *cm = NULL;
  char work_fields[8300];
  char esc_work[8200];
  const char *work = work_dir && work_dir[0] ? work_dir : ".";
  int container_mode = 0;
  int i;
  int shown = 0;
  int cursor = 0;
  int scroll = 0;
  int ro_count = 0;
  int selected_count = 0;

  host_prompt_mounts_reset(h);
  if (!h || !h->svc)
    return 0;
  if (!service_client_has_offered(h->svc, "code-containers"))
    return 1;
  if (json_escape_string(work, esc_work, sizeof(esc_work)) != 0) {
    printf("info code_mounts action=open_fail ok=0 response_ok=0 source=%s "
           "code=invalid_work no_mutation=1\n",
           source ? source : "");
    fflush(stdout);
    snprintf(h->code_new_error, sizeof(h->code_new_error), "%.100s",
             "Code: cannot load mount candidates");
    return 0;
  }
  snprintf(work_fields, sizeof(work_fields), "\"work\":\"%s\"", esc_work);
  if (!host_send_window_request_readonly(h, "code-mounts", work_fields)) {
    const char *code = service_client_last_code(h->svc);

    printf("info code_mounts action=open_fail ok=0 response_ok=0 source=%s "
           "code=%s no_mutation=1\n",
           source ? source : "", code ? code : "send_failed");
    fflush(stdout);
    snprintf(h->code_new_error, sizeof(h->code_new_error), "%.100s",
             "Code: cannot load mount candidates");
    return 0;
  }
  cm = service_client_last_code_mounts(h->svc);
  if (!cm || !cm->present || !cm->ok) {
    printf("info code_mounts action=open_fail ok=0 response_ok=1 source=%s "
           "code=no_mounts_metadata no_mutation=1\n",
           source ? source : "");
    fflush(stdout);
    snprintf(h->code_new_error, sizeof(h->code_new_error), "%.100s",
             "Code: cannot load mount candidates");
    return 0;
  }
  container_mode = cm->container ||
      (cm->create_mode && strcmp(cm->create_mode, "container") == 0);
  if (!container_mode) {
    if (log_open)
      printf("info code_mounts action=%s ok=1 source=%s container=0 "
             "create_mode=%s prompt=code-new\n",
             log_action ? log_action : "open", source ? source : "",
             cm->create_mode ? cm->create_mode : "static");
    fflush(stdout);
    return 1;
  }
  for (i = 0; i < cm->n_candidates; i++) {
    const ServiceCodeMountCandidate *c = &cm->candidates[i];
    size_t plen = c->path ? strlen(c->path) : 0;
    int selected = 0;

    if (!c->path || plen == 0 || plen >= HOST_CODE_MOUNT_PATH_CAP ||
        shown >= HOST_CODE_MOUNTS_CAP) {
      h->host_prompt_mounts_truncated = 1;
      continue;
    }
    snprintf(h->host_prompt_mounts_path[shown],
             sizeof(h->host_prompt_mounts_path[shown]), "%s", c->path);
    snprintf(h->host_prompt_mounts_label[shown],
             sizeof(h->host_prompt_mounts_label[shown]), "%.*s",
             HOST_CODE_MOUNT_LABEL_CAP - 1,
             c->label && c->label[0] ? c->label : c->path);
    h->host_prompt_mounts_ro[shown] = c->ro ? 1 : 0;
    h->host_prompt_mounts_value[shown] = c->value ? 1 : 0;
    if (saved && saved->builtin_mounts_set)
      selected = host_code_new_mount_selected_saved(saved, c->path);
    else if (cm->n_defaults > 0)
      selected = host_code_mount_path_in_defaults(cm, c->path);
    else
      selected = c->value != 0 && cm->work &&
                 strcmp(c->path, cm->work) != 0;
    h->host_prompt_mounts_selected[shown] = selected;
    if (h->host_prompt_mounts_ro[shown])
      ro_count++;
    if (selected)
      selected_count++;
    shown++;
  }
  h->host_prompt_mounts_active = 1;
  h->host_prompt_mounts_count = shown;
  if (saved) {
    int mc = saved->builtin_mount_cursor;
    int ms = saved->builtin_mount_scroll;

    cursor = mc >= 0 && mc < shown ? mc : 0;
    scroll = ms >= 0 ? ms : 0;
  }
  h->host_prompt_mounts_cursor = cursor;
  h->host_prompt_mounts_scroll = scroll;
  h->host_prompt_mounts_focus = (saved && saved->builtin_focus &&
                                 strcmp(saved->builtin_focus, "mounts") == 0)
                                    ? 1 : 0;
  if (log_open) {
    printf("info code_mounts action=%s ok=1 source=%s container=1 "
           "create_mode=%s candidates=%d shown=%d defaults=%d selected=%d "
           "ro=%d truncated=%d prompt=code-new\n",
           log_action ? log_action : "open", source ? source : "",
           cm->create_mode ? cm->create_mode : "container",
           cm->n_candidates, shown, cm->n_defaults, selected_count,
           ro_count, h->host_prompt_mounts_truncated);
    fflush(stdout);
  }
  return 1;
}

static const char *host_code_new_thinking_name(int mode) {
  if (mode == 1)
    return "full";
  if (mode == 2)
    return "zen";
  return "mid";
}

static int host_code_new_thinking_from_name(const char *name) {
  if (name && strcmp(name, "full") == 0)
    return 1;
  if (name && strcmp(name, "zen") == 0)
    return 2;
  return 0;
}

static void host_code_new_push_state(Host *h, const char *action) {
  char esc_draft[HOST_PROMPT_TEXT_CAP * 2];
  char fields[HOST_PROMPT_TEXT_CAP * 3];
  char esc_view[256];
  char esc_agent[256];
  char esc_provider[256];
  char esc_model[256];
  char esc_variant[128];
  const char *agent;
  size_t used = 0;
  int i;
  int first = 1;
  int nsel = 0;
  int ok;

  if (!h || !h->svc || !h->code_new_editing || !h->code_new_view[0])
    return;
  if (h->code_new_loading)
    return;
  if (json_escape_string(h->code_new_view, esc_view, sizeof(esc_view)) != 0)
    return;
  if (json_escape_string(h->host_prompt_text, esc_draft, sizeof(esc_draft)) != 0)
    return;
  agent = h->code_new_agent[0] ? h->code_new_agent
                                : host_code_new_session_agent(h);
  if (json_escape_string(agent, esc_agent, sizeof(esc_agent)) != 0)
    return;
  if (json_escape_string(h->code_new_provider[0] ? h->code_new_provider
                                                  : h->code_default_provider,
                         esc_provider, sizeof(esc_provider)) != 0 ||
      json_escape_string(h->code_new_model[0] ? h->code_new_model
                                              : h->code_default_model,
                         esc_model, sizeof(esc_model)) != 0 ||
      json_escape_string(h->code_new_variant[0] ? h->code_new_variant
                                                : h->code_default_variant,
                         esc_variant, sizeof(esc_variant)) != 0)
    return;
  used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                           "\"action\":\"update\",\"surface\":\"code-new\","
                           "\"view\":\"%s\",\"draft\":\"%s\","
                           "\"draft_cursor\":%zu,\"focus\":\"%s\","
                           "\"mount_cursor\":%d,\"mount_scroll\":%d,"
                           "\"initial_prompt\":%s,\"mounts_set\":%s,"
                           "\"agent\":\"%s\",\"thinking\":\"%s\","
                           "\"provider\":\"%s\",\"model\":\"%s\","
                           "\"variant\":\"%s\",\"mounts\":[",
                           esc_view, esc_draft,
                           h->host_prompt_cursor > HOST_PROMPT_TEXT_CAP - 1
                               ? (size_t)HOST_PROMPT_TEXT_CAP - 1
                               : h->host_prompt_cursor,
                           h->host_prompt_mounts_focus ? "mounts" : "title",
                           h->host_prompt_mounts_cursor,
                           h->host_prompt_mounts_scroll,
                           h->host_prompt_mounts_initial_prompt ? "true"
                                                                : "false",
                           h->host_prompt_mounts_active ? "true" : "false",
                           esc_agent,
                           host_code_new_thinking_name(
                               h->code_new_thinking_mode),
                           esc_provider, esc_model, esc_variant);
  if (used >= sizeof(fields))
    return;
  if (h->host_prompt_mounts_active) {
    for (i = 0; i < h->host_prompt_mounts_count; i++) {
      char esc_path[1200];
      int n;

      if (!h->host_prompt_mounts_selected[i])
        continue;
      if (json_escape_string(h->host_prompt_mounts_path[i], esc_path,
                             sizeof(esc_path)) != 0)
        return;
      n = snprintf(fields + used, sizeof(fields) - used,
                   "%s\"%s\"", first ? "" : ",", esc_path);
      if (n < 0 || (size_t)n >= sizeof(fields) - used)
        return;
      used += (size_t)n;
      first = 0;
      nsel++;
    }
  }
  if (used + 16 >= sizeof(fields))
    return;
  used += (size_t)snprintf(fields + used, sizeof(fields) - used, "]");
  ok = host_send_window_request(h, "builtin", fields);
  if (!ok || !service_client_last_ok(h->svc)) {
    printf("info code_new action=state ok=0 view=%s source=%s code=%s\n",
           esc_view, action ? action : "edit", service_client_last_code(h->svc));
    fflush(stdout);
  }
  (void)nsel;
}

static void host_code_new_load_view(Host *h, const ServiceViewEntry *e,
                                    int fetch_mounts) {
  char view_id[96];
  char draft[HOST_PROMPT_TEXT_CAP];
  char current_dir[1024];
  char agent[64];
  char provider[HOST_CODE_ID_CAP];
  char model[HOST_CODE_ID_CAP];
  char variant[64];
  int thinking_mode;
  int default_thinking;
  char saved_paths[HOST_CODE_MOUNTS_CAP][HOST_CODE_MOUNT_PATH_CAP];
  char *saved_ptr_table[HOST_CODE_MOUNTS_CAP];
  ServiceViewEntry saved_view;
  size_t len;
  size_t cursor;
  int saved_count = 0;
  int initial_prompt;
  int focus_mounts;
  int mount_cursor;
  int mount_scroll;
  int mounts_set;
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int count = 0;
  int initial = 1;
  int i;

  if (!h || !e || !e->id)
    return;
  host_visual_clear(h, "code_new_open");
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  snprintf(draft, sizeof(draft), "%s",
           e->builtin_draft ? e->builtin_draft : "");
  snprintf(current_dir, sizeof(current_dir), "%s",
           e->current_dir ? e->current_dir : "");
  if (e->builtin_agent && e->builtin_agent[0])
    snprintf(agent, sizeof(agent), "%s", e->builtin_agent);
  else
    snprintf(agent, sizeof(agent), "%s", host_code_new_session_agent(h));
  host_code_new_entry_model(h, e, provider, sizeof(provider), model,
                            sizeof(model), variant, sizeof(variant));
  // Host thinking mode indices are 0=mid, 1=full, 2=zen; new drafts start
  // from the configured code.thinking default (Bred default mid).
  default_thinking = h->code_default_thinking_mode;
  thinking_mode = e->builtin_thinking && e->builtin_thinking[0]
                      ? host_code_new_thinking_from_name(e->builtin_thinking)
                      : default_thinking;
  cursor = (size_t)(e->builtin_draft_cursor > 0 ? e->builtin_draft_cursor : 0);
  initial_prompt = e->builtin_initial_prompt ? 1 : 0;
  focus_mounts = e->builtin_focus && strcmp(e->builtin_focus, "mounts") == 0;
  mount_cursor = e->builtin_mount_cursor;
  mount_scroll = e->builtin_mount_scroll;
  mounts_set = e->builtin_mounts_set ? 1 : 0;
  if (mounts_set && e->builtin_mounts) {
    for (i = 0; i < e->n_builtin_mounts && saved_count < HOST_CODE_MOUNTS_CAP;
         i++) {
      if (!e->builtin_mounts[i] ||
          strlen(e->builtin_mounts[i]) >= HOST_CODE_MOUNT_PATH_CAP)
        continue;
      snprintf(saved_paths[saved_count], sizeof(saved_paths[saved_count]),
               "%s", e->builtin_mounts[i]);
      saved_count++;
    }
  }
  if (fetch_mounts) {
    int offered = h->svc &&
                  service_client_has_offered(h->svc, "code-containers");

    h->code_new_loading = 1;
    if (offered) {
      memset(&saved_view, 0, sizeof(saved_view));
      for (i = 0; i < saved_count; i++)
        saved_ptr_table[i] = saved_paths[i];
      saved_view.builtin_mounts_set = mounts_set;
      saved_view.builtin_mounts = saved_ptr_table;
      saved_view.n_builtin_mounts = saved_count;
      saved_view.builtin_mount_cursor = mount_cursor;
      saved_view.builtin_mount_scroll = mount_scroll;
      saved_view.builtin_focus = focus_mounts ? "mounts" : "title";
      if (!host_code_new_fetch_mounts(h, "service", "load", 0, &saved_view,
                                       NULL)) {
        h->code_new_loading = 0;
        h->host_prompt_mounts_active = 0;
        h->host_prompt_mounts_count = 0;
      }
      else if (focus_mounts) {
        focus_mounts = h->host_prompt_mounts_focus;
      }
    }
    else {
      host_prompt_mounts_reset(h);
    }
    h->code_new_loading = 0;
    h->code_new_mounts_loaded = 1;
  }
  snprintf(h->code_new_view, sizeof(h->code_new_view), "%s", view_id);
  h->code_new_editing = 1;
  h->host_prompt_active = 0;
  snprintf(h->host_prompt_kind, sizeof(h->host_prompt_kind), "%s",
           "code-new");
  h->host_prompt_target[0] = '\0';
  snprintf(h->host_prompt_view, sizeof(h->host_prompt_view), "%s", view_id);
  snprintf(h->host_prompt_pane, sizeof(h->host_prompt_pane), "%s",
           h->special.pane);
  h->host_prompt_session[0] = '\0';
  if (current_dir[0])
    snprintf(h->host_prompt_dir, sizeof(h->host_prompt_dir), "%s",
             current_dir);
  else
    h->host_prompt_dir[0] = '\0';
  host_code_history_load(h);
  hist = host_code_history_table(h, initial, &count);
  h->host_prompt_placeholder[0] = '\0';
  if (count > 0 && hist[0][0])
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", hist[0]);
  h->host_prompt_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  len = strlen(draft);
  if (len >= sizeof(h->host_prompt_text))
    len = sizeof(h->host_prompt_text) - 1;
  memcpy(h->host_prompt_text, draft, len);
  h->host_prompt_text[len] = '\0';
  if (cursor > len)
    cursor = len;
  h->host_prompt_cursor = cursor;
  h->host_prompt_mounts_initial_prompt = initial_prompt ? 1 : 0;
  snprintf(h->code_new_agent, sizeof(h->code_new_agent), "%s", agent);
  h->code_new_thinking_mode = thinking_mode;
  snprintf(h->code_new_provider, sizeof(h->code_new_provider), "%s", provider);
  snprintf(h->code_new_model, sizeof(h->code_new_model), "%s", model);
  snprintf(h->code_new_variant, sizeof(h->code_new_variant), "%s", variant);
  h->host_prompt_mounts_focus = focus_mounts ? 1 : 0;
  if (h->host_prompt_mounts_active) {
    h->host_prompt_mounts_cursor =
        mount_cursor >= 0 && mount_cursor < h->host_prompt_mounts_count
            ? mount_cursor : 0;
    h->host_prompt_mounts_scroll = mount_scroll >= 0 ? mount_scroll : 0;
  }
  host_prompt_cleanup(h);
  (void)host_prompt_editor_init(h, h->host_prompt_text, h->host_prompt_cursor);
  h->code_new_render_key[0] = '\0';
  h->code_new_meta_key[0] = '\0';
  h->host_prompt_mounts_render_key[0] = '\0';
  {
    int sel_count = 0;
    int si;

    if (h->host_prompt_mounts_active) {
      for (si = 0; si < h->host_prompt_mounts_count; si++)
        if (h->host_prompt_mounts_selected[si])
          sel_count++;
    }
    printf("info code_new action=load view=%s draft_len=%zu mounts=%d "
           "selected=%d focus=%s initial=%d\n",
           view_id, len, h->host_prompt_mounts_active, sel_count,
           h->host_prompt_mounts_focus ? "mounts" : "title",
           h->host_prompt_mounts_initial_prompt);
  }
  host_prompt_log(h, "open");
  printf("info host_prompt_placeholder active=1 kind=code-new present=%d "
         "len=%zu\n",
         h->host_prompt_placeholder[0] ? 1 : 0,
         strlen(h->host_prompt_placeholder));
  fflush(stdout);
}

static void host_code_new_forget_view(Host *h) {
  if (!h || !h->code_new_editing)
    return;
  h->code_new_editing = 0;
  h->code_new_view[0] = '\0';
  h->code_new_mounts_loaded = 0;
  h->code_new_agent[0] = '\0';
  h->code_new_provider[0] = '\0';
  h->code_new_model[0] = '\0';
  h->code_new_variant[0] = '\0';
  h->code_new_thinking_mode = 0;
  h->host_prompt_kind[0] = '\0';
  h->host_prompt_text[0] = '\0';
  h->host_prompt_cursor = 0;
  h->host_prompt_placeholder[0] = '\0';
  h->host_prompt_history_index = -1;
  host_prompt_mounts_reset(h);
  host_prompt_cleanup(h);
}

void host_code_new_sync_ui(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *fe;
  const ServiceViewEntry *owner;
  int is_code_new = 0;

  if (!h || !h->svc)
    return;
  if (h->code_new_loading)
    return;
  v = service_client_view(h->svc);
  fe = v ? service_active_entry(v) : NULL;
  if (fe && fe->has_builtin && fe->builtin_surface &&
      strcmp(fe->builtin_surface, "code-new") == 0)
    is_code_new = 1;
  if (h->host_prompt_active) {
    if (h->code_new_editing)
      h->code_new_editing = 0;
    return;
  }
  if (h->code_new_editing && h->code_new_view[0]) {
    owner = v ? service_view_find_entry(v, h->code_new_view) : NULL;
    if (!owner || !host_entry_is_code_new(owner)) {
      host_code_new_forget_view(h);
    }
  }
  if (is_code_new) {
    const char *id = fe && fe->id ? fe->id : "";

    if (!h->code_new_editing || strcmp(h->code_new_view, id) != 0 ||
        strcmp(h->host_prompt_kind, "code-new") != 0) {
      host_code_new_load_view(h, fe, 1);
    }
    else {
      /* Refresh initial-prompt flag and saved mount selections from the
       * service view when idle (another client / restore may have updated). */
      if (h->code_new_mounts_loaded == 0)
        host_code_new_load_view(h, fe, 1);
    }
  }
  /* Focus moving to another pane or buffer does not unload a live code-new
   * draft: the pane showing its view keeps rendering the prompt in place,
   * and returning focus resumes the same text/cursor without a reload. The
   * state is forgotten only when its owner view closes (above). */
}

static void host_code_new_set_open_state(Host *h, const char *view_id,
                                         const char *initial_title,
                                         int initial_prompt) {
  char (*hist)[HOST_CODE_HISTORY_TEXT_CAP];
  int count = 0;
  size_t len;

  if (!h)
    return;
  host_visual_clear(h, "code_new_open");
  snprintf(h->code_new_view, sizeof(h->code_new_view), "%s",
           view_id ? view_id : "");
  h->code_new_editing = 1;
  h->code_new_mounts_loaded = 1;
  h->code_new_error[0] = '\0';
  h->host_prompt_active = 0;
  snprintf(h->host_prompt_kind, sizeof(h->host_prompt_kind), "%s",
           "code-new");
  h->host_prompt_target[0] = '\0';
  snprintf(h->host_prompt_view, sizeof(h->host_prompt_view), "%s",
           view_id ? view_id : "");
  h->host_prompt_session[0] = '\0';
  host_code_history_load(h);
  hist = host_code_history_table(h, 1, &count);
  h->host_prompt_history_index = -1;
  h->host_prompt_draft[0] = '\0';
  h->host_prompt_placeholder[0] = '\0';
  if (count > 0 && hist[0][0])
    snprintf(h->host_prompt_placeholder, sizeof(h->host_prompt_placeholder),
             "%s", hist[0]);
  snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
           initial_title ? initial_title : "");
  len = strlen(h->host_prompt_text);
  h->host_prompt_cursor = len;
  h->host_prompt_mounts_initial_prompt = initial_prompt ? 1 : 0;
  snprintf(h->code_new_agent, sizeof(h->code_new_agent), "%s",
           host_code_new_session_agent(h));
  h->code_new_thinking_mode = h->code_default_thinking_mode;
  snprintf(h->code_new_provider, sizeof(h->code_new_provider), "%s",
           h->code_default_provider);
  snprintf(h->code_new_model, sizeof(h->code_new_model), "%s",
           h->code_default_model);
  snprintf(h->code_new_variant, sizeof(h->code_new_variant), "%s",
           h->code_default_variant);
  h->host_prompt_mounts_focus = 0;
  h->host_prompt_mounts_cursor = 0;
  h->host_prompt_mounts_scroll = 0;
  host_prompt_cleanup(h);
  (void)host_prompt_editor_init(h, h->host_prompt_text, h->host_prompt_cursor);
  h->code_new_render_key[0] = '\0';
  h->host_prompt_mounts_render_key[0] = '\0';
}

static int host_code_new_open_buffer(Host *h, const char *source,
                                     const char *initial_title,
                                     const char *work_dir) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  char fields[8400];
  char esc_work[8200];
  char view_id[96] = "";
  int offered = 0;
  int initial_prompt;
  int ok;

  if (!h || !h->svc)
    return 0;
  offered = service_client_has_offered(h->svc, "code-containers");
  if (offered) {
    if (!host_code_new_fetch_mounts(h, source, "open", 1, NULL, work_dir))
      return 0;
  }
  else {
    host_prompt_mounts_reset(h);
  }
  if (work_dir && work_dir[0]) {
    if (json_escape_string(work_dir, esc_work, sizeof(esc_work)) != 0) {
      host_prompt_mounts_reset(h);
      return 0;
    }
    snprintf(fields, sizeof(fields),
             "\"action\":\"open\",\"surface\":\"code-new\",\"dir\":\"%s\"",
             esc_work);
  }
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"open\",\"surface\":\"code-new\"");
  h->code_new_loading = 1;
  ok = host_send_window_request(h, "builtin", fields);
  h->code_new_loading = 0;
  if (!ok || !service_client_last_ok(h->svc)) {
    host_prompt_mounts_reset(h);
    return 0;
  }
  v = service_client_view(h->svc);
  ae = v ? service_active_entry(v) : NULL;
  if (ae && ae->has_builtin && ae->builtin_surface &&
      strcmp(ae->builtin_surface, "code-new") == 0 && ae->id)
    snprintf(view_id, sizeof(view_id), "%s", ae->id);
  if (!view_id[0]) {
    host_prompt_mounts_reset(h);
    return 0;
  }
  initial_prompt = !(source && strcmp(source, "script") == 0);
  host_code_new_set_open_state(h, view_id, initial_title, initial_prompt);
  if (work_dir && work_dir[0])
    snprintf(h->host_prompt_dir, sizeof(h->host_prompt_dir), "%s", work_dir);
  /* Push initial draft/mounts/initial-prompt state so the buffer is
   * immediately restorable and switchable. */
  host_code_new_push_state(h, "open");
  host_prompt_log(h, "open");
  printf("info host_prompt_placeholder active=1 kind=code-new present=%d "
         "len=%zu\n",
         h->host_prompt_placeholder[0] ? 1 : 0,
         strlen(h->host_prompt_placeholder));
  {
    int sel_count = 0;
    int si;

    if (h->host_prompt_mounts_active) {
      for (si = 0; si < h->host_prompt_mounts_count; si++)
        if (h->host_prompt_mounts_selected[si])
          sel_count++;
    }
    printf("info code_new action=open source=%s view=%s reused=0 "
           "prompt=code-new mounts=%d selected=%d\n",
           source ? source : "", view_id, h->host_prompt_mounts_active,
           sel_count);
  }
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_open_code_new_prompt(Host *h, const char *source,
                              const char *initial_title) {
  return host_code_new_open_buffer(h, source, initial_title, NULL);
}

int host_open_code_new_prompt_in(Host *h, const char *source,
                                 const char *initial_title,
                                 const char *work_dir) {
  return host_code_new_open_buffer(h, source, initial_title, work_dir);
}

int host_code_new_text(Host *h, const char *text) {
  if (!h || !h->code_new_editing || h->host_prompt_active)
    return 0;
  host_prompt_note_partial(h);
  if (h->host_prompt_mounts_focus && host_prompt_code_mounts_active(h)) {
    host_key_empty(h, text && text[0] && !text[1] ? text : "<text>", "text");
    return 1;
  }
  if (h->host_prompt_quote_pending) {
    int reps = h->host_prompt_quote_universal_arg;

    h->host_prompt_quote_pending = 0;
    h->host_prompt_quote_universal_arg = 0;
    if (text && text[0])
      host_prompt_editor_insert_repeat(h, text, reps);
    return 1;
  }
  host_prompt_editor_insert_text(h, text ? text : "");
  return 1;
}

int host_code_new_key(Host *h, const char *seq) {
  int focus;

  if (!h || !h->code_new_editing || h->host_prompt_active || !seq)
    return 0;
  host_prompt_note_partial(h);
  if (h->host_prompt_quote_pending)
    return host_prompt_quote_key(h, seq);
  focus = h->host_prompt_mounts_focus;
  if (host_prompt_code_mounts_active(h)) {
    if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
      /* C-g/Escape never discard the draft or close the buffer; when the
       * mount list is focused they return to the title input (and an active
       * editor region is cleared by the title path below). */
      if (focus) {
        host_prompt_code_mounts_focus(h, 0, "key");
        printf("info code_new action=cancel_noop view=%s focus=title\n",
               h->code_new_view);
        fflush(stdout);
        return 1;
      }
      if (host_prompt_clear_active_region(h))
        return 1;
      printf("info code_new action=cancel_noop view=%s focus=title\n",
             h->code_new_view);
      fflush(stdout);
      return 1;
    }
    if (strcmp(seq, "Tab") == 0 || strcmp(seq, "C-i") == 0 ||
        strcmp(seq, "BackTab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0) {
      host_prompt_code_mounts_focus(h, -1, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0)
      return host_code_new_do_submit(h);
    if (focus) {
      if (strcmp(seq, "Down") == 0 || strcmp(seq, "j") == 0 ||
          strcmp(seq, "C-n") == 0) {
        host_prompt_code_mounts_move(h, 1, 0, "key");
        return 1;
      }
      if (strcmp(seq, "Up") == 0 || strcmp(seq, "k") == 0 ||
          strcmp(seq, "C-p") == 0) {
        host_prompt_code_mounts_move(h, -1, 0, "key");
        return 1;
      }
      if (strcmp(seq, "Home") == 0) {
        host_prompt_code_mounts_move(h, 0, 1, "key");
        return 1;
      }
      if (strcmp(seq, "End") == 0) {
        host_prompt_code_mounts_move(h, 0, -1, "key");
        return 1;
      }
      if (strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
          strcmp(seq, "C-v") == 0) {
        host_prompt_code_mounts_move(h, 1, 2, "key");
        return 1;
      }
      if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
          strcmp(seq, "A-v") == 0) {
        host_prompt_code_mounts_move(h, -1, -2, "key");
        return 1;
      }
      if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
        host_prompt_code_mounts_toggle(h, -1, "key");
        return 1;
      }
      host_key_empty(h, seq, "key");
      return 1;
    }
  }
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    if (host_prompt_clear_active_region(h))
      return 1;
    printf("info code_new action=cancel_noop view=%s focus=title\n",
           h->code_new_view);
    fflush(stdout);
    return 1;
  }
  if (strcmp(seq, "Tab") == 0 || strcmp(seq, "C-i") == 0 ||
      strcmp(seq, "BackTab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0) {
    if (host_prompt_code_mounts_active(h)) {
      host_prompt_code_mounts_focus(h, 1, "key");
      return 1;
    }
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0)
    return host_code_new_do_submit(h);
  if (host_prompt_is_code_kind(h)) {
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "A-p") == 0) {
      host_code_history_recall(h, -1);
      if (h->code_new_editing && !h->host_prompt_active)
        host_code_new_push_state(h, "history");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "A-n") == 0) {
      host_code_history_recall(h, 1);
      if (h->code_new_editing && !h->host_prompt_active)
        host_code_new_push_state(h, "history");
      return 1;
    }
  }
  return host_prompt_editor_key(h, seq);
}

static void host_code_new_close_after_submit(Host *h, const char *old_view) {
  char esc[256];
  char fields[384];
  char viewbuf[96];

  if (!h)
    return;
  snprintf(viewbuf, sizeof(viewbuf), "%s", old_view ? old_view : "");
  host_prompt_log(h, "submit");
  h->code_new_editing = 0;
  h->code_new_view[0] = '\0';
  h->code_new_mounts_loaded = 0;
  h->code_new_agent[0] = '\0';
  h->code_new_provider[0] = '\0';
  h->code_new_model[0] = '\0';
  h->code_new_variant[0] = '\0';
  h->code_new_thinking_mode = 0;
  h->host_prompt_kind[0] = '\0';
  h->host_prompt_text[0] = '\0';
  h->host_prompt_cursor = 0;
  h->host_prompt_placeholder[0] = '\0';
  h->host_prompt_history_index = -1;
  host_prompt_mounts_reset(h);
  host_prompt_cleanup(h);
  if (viewbuf[0] && json_escape_string(viewbuf, esc, sizeof(esc)) == 0) {
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
    (void)host_send_window_request(h, "close-buffer", fields);
  }
  host_special_sync_ui(h);
}

int host_code_new_script_cancel(Host *h) {
  char old_view[96];
  char esc[256];
  char fields[384];

  if (!h || !h->code_new_editing || !h->code_new_view[0])
    return 0;
  snprintf(old_view, sizeof(old_view), "%s", h->code_new_view);
  host_prompt_log(h, "cancel");
  if (json_escape_string(old_view, esc, sizeof(esc)) == 0) {
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
    (void)host_send_window_request(h, "close-buffer", fields);
  }
  h->code_new_editing = 0;
  h->code_new_view[0] = '\0';
  h->code_new_mounts_loaded = 0;
  h->code_new_agent[0] = '\0';
  h->code_new_provider[0] = '\0';
  h->code_new_model[0] = '\0';
  h->code_new_variant[0] = '\0';
  h->code_new_thinking_mode = 0;
  h->host_prompt_kind[0] = '\0';
  h->host_prompt_text[0] = '\0';
  h->host_prompt_cursor = 0;
  h->host_prompt_history_index = -1;
  host_prompt_mounts_reset(h);
  host_prompt_cleanup(h);
  h->redraw_needed = 1;
  host_special_sync_ui(h);
  return 1;
}

static int host_code_new_do_submit(Host *h) {
  char fields[32768];
  char esc1[2048];
  char esc_a[256];
  char extra[1024];
  char initial_text[sizeof(h->host_prompt_text)];
  char old_view[96];
  char agent_buf[64];
  int thinking_mode;
  int initial_prompt = h->host_prompt_mounts_initial_prompt;
  int mounts_active = host_prompt_code_mounts_active(h);
  int ok = 1;

  if (!h || !h->code_new_editing || !h->code_new_view[0])
    return 0;
  snprintf(old_view, sizeof(old_view), "%s", h->code_new_view);
  snprintf(agent_buf, sizeof(agent_buf), "%s",
           h->code_new_agent[0] ? h->code_new_agent
                                : host_code_new_session_agent(h));
  thinking_mode = h->code_new_thinking_mode;
  if (!h->host_prompt_text[0] && h->host_prompt_placeholder[0]) {
    snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
             h->host_prompt_placeholder);
    h->host_prompt_cursor = strlen(h->host_prompt_text);
    if (h->prompt_editor)
      host_prompt_editor_apply_text(h, h->host_prompt_text,
                                    h->host_prompt_cursor);
  }
  {
    const char *ip = h->host_prompt_text;
    size_t in;

    while (*ip == ' ' || *ip == '\t' || *ip == '\r' || *ip == '\n')
      ip++;
    in = strlen(ip);
    while (in > 0 && (ip[in - 1] == ' ' || ip[in - 1] == '\t' ||
                      ip[in - 1] == '\r' || ip[in - 1] == '\n'))
      in--;
    if (in >= sizeof(initial_text))
      in = sizeof(initial_text) - 1;
    memcpy(initial_text, ip, in);
    initial_text[in] = '\0';
  }
  if (json_escape_string(agent_buf, esc_a, sizeof(esc_a)) != 0)
    return 0;
  host_code_new_draft_extra(h, extra, sizeof(extra));
  if (initial_text[0])
    host_code_history_add(h, initial_text, 1);
  {
    char title[256];

    host_code_new_short_title(h->host_prompt_text, title, sizeof(title));
    if (title[0]) {
      if (json_escape_string(title, esc1, sizeof(esc1)) != 0)
        return 0;
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"title\":\"%s\",\"agent\":\"%s\"%s",
               esc1, esc_a, extra);
    }
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"agent\":\"%s\"%s", esc_a, extra);
  }
  if (mounts_active) {
    size_t used = strlen(fields);
    char mounts_json[16384];
    size_t mused = 0;
    int i;
    int nsel = 0;
    int first = 1;
    int complete = 1;

    mused += (size_t)snprintf(mounts_json + mused,
                              sizeof(mounts_json) - mused, "[");
    for (i = 0; i < h->host_prompt_mounts_count; i++) {
      char esc_path[1024];
      int n;

      if (!h->host_prompt_mounts_selected[i])
        continue;
      if (json_escape_string(h->host_prompt_mounts_path[i], esc_path,
                             sizeof(esc_path)) != 0)
        return 0;
      n = snprintf(mounts_json + mused, sizeof(mounts_json) - mused,
                   "%s\"%s\"", first ? "" : ",", esc_path);
      if (n < 0 || (size_t)n >= sizeof(mounts_json) - mused) {
        complete = 0;
        break;
      }
      mused += (size_t)n;
      first = 0;
      nsel++;
    }
    if (!complete || mused + 4 >= sizeof(mounts_json)) {
      host_prompt_error_log(h, "mounts_too_large");
      return 1;
    }
    snprintf(mounts_json + mused, sizeof(mounts_json) - mused, "]");
    if (used + strlen(mounts_json) + 32 >= sizeof(fields)) {
      host_prompt_error_log(h, "mounts_too_large");
      return 1;
    }
    snprintf(fields + used, sizeof(fields) - used,
             ",\"work\":\".\",\"mounts\":%s", mounts_json);
    host_prompt_code_mounts_log(h, "confirm", "prompt");
    h->code_new_loading = 1;
    ok = host_send_window_request(h, "code-session", fields);
    h->code_new_loading = 0;
    {
      int response_ok = service_client_last_ok(h->svc);
      const char *code = service_client_last_code(h->svc);

      printf("info host_prompt_result kind=code-new action=submit "
             "mounts=%d ok=%d response_ok=%d code=%s no_mutation=%d\n",
             nsel, ok, response_ok, code ? code : "",
             ok && response_ok ? 0 : 1);
      fflush(stdout);
      if (ok && response_ok) {
        host_code_new_close_after_submit(h, old_view);
        {
          const ServiceView *sv = service_client_view(h->svc);
          const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

          if (ae && host_entry_is_code(ae))
            (void)host_code_set_thinking_for_entry(h, ae, thinking_mode,
                                                   "code-new");
        }
        if (initial_prompt && initial_text[0]) {
          if (!host_code_send_initial_prompt(h, initial_text, "prompt"))
            host_yell(h, "prompt", "Code: initial prompt failed");
        }
        else
          host_code_initial_prompt(h);
      }
      else {
        host_prompt_error_log(h, "container_failed");
        h->redraw_needed = 1;
      }
    }
    return ok;
  }
  h->code_new_loading = 1;
  ok = host_send_window_request(h, "code-session", fields);
  h->code_new_loading = 0;
  {
    int response_ok = service_client_last_ok(h->svc);
    const char *code = service_client_last_code(h->svc);

    printf("info host_prompt_result kind=code-new action=submit "
           "mounts=0 ok=%d response_ok=%d code=%s no_mutation=%d\n",
           ok, response_ok, code ? code : "",
           ok && response_ok ? 0 : 1);
    fflush(stdout);
  }
  if (ok && service_client_last_ok(h->svc)) {
    host_code_new_close_after_submit(h, old_view);
    {
      const ServiceView *sv = service_client_view(h->svc);
      const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

      if (ae && host_entry_is_code(ae))
        (void)host_code_set_thinking_for_entry(h, ae, thinking_mode,
                                               "code-new");
    }
    if (initial_prompt && initial_text[0]) {
      if (!host_code_send_initial_prompt(h, initial_text, "prompt"))
        host_yell(h, "prompt", "Code: initial prompt failed");
    }
    else
      host_code_initial_prompt(h);
  }
  else {
    host_prompt_error_log(h, "create_failed");
    h->redraw_needed = 1;
  }
  return ok;
}

int host_code_new_submit(Host *h) {
  return host_code_new_do_submit(h);
}

static void host_code_new_draw_mount_cell(Host *h, ShmBuffer *b,
                                          const HostPalette *pal, int s,
                                          int cell_x0, int cell_x1, int y,
                                          int bottom, int selected, int ro,
                                          const char *label,
                                          int cursor_focus) {
  const char *marker = selected ? "\xE2\x9C\x93" : "\xC2\xB7";
  double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  double marker_x = (double)cell_x0;
  double label_x = marker_x + 2.0 * cw;
  double baseline = (double)y + (double)h->ascent_px;
  char text[HOST_CODE_MOUNT_LABEL_CAP + 64];
  int len;

  if (cell_x1 <= cell_x0)
    return;
  snprintf(text, sizeof(text), "%.160s", label ? label : "");
  len = (int)strlen(text);
  draw_text_run(h, b, marker, strlen(marker), marker_x, baseline, cell_x0, y,
                cell_x1, bottom, selected ? pal->text_emph : pal->text_dim,
                0);
  if (len > 0)
    draw_text_run(h, b, text, (size_t)len, label_x, baseline, cell_x0, y,
                  cell_x1, bottom,
                  cursor_focus ? pal->text_emph : pal->text_primary, 0);
  if (ro) {
    const char *ro_text = "read-only";
    double ro_x = label_x +
                   (double)display_width_segment(text, (size_t)len, NULL) * cw +
                   2.0 * cw;

    draw_text_run(h, b, ro_text, strlen(ro_text), ro_x, baseline, cell_x0, y,
                  cell_x1, bottom, pal->text_dim, 0);
  }
}

static void host_code_new_draw_prompt_meta(Host *h,
                                           const ServiceViewEntry *e,
                                           ShmBuffer *b, int x0, int x1,
                                           int y, const HostPalette *pal) {
  const char *enter = "\xe2\x86\xb5";
  HostPromptMetaGeom mg;
  double baseline;

  if (!h || !b || !pal || h->cell_w <= 0.0)
    return;
  if (!host_code_new_prompt_meta_layout(h, e, x0, x1, y, &mg))
    return;
  baseline = (double)y + (double)h->ascent_px;
  draw_text_run(h, b, mg.model, strlen(mg.model), mg.model_x, baseline,
                x0, y, x1, y + h->line_h, pal->text_dim, 0);
  draw_text_run(h, b, enter, strlen(enter), mg.enter_x, baseline,
                x0, y, x1, y + h->line_h, pal->text_emph, 0);
  if (strcmp(mg.model, h->code_new_meta_key) != 0) {
    snprintf(h->code_new_meta_key, sizeof(h->code_new_meta_key), "%s",
             mg.model);
    printf("info code_new_prompt_meta model=\"%s\" enter=1 source=render\n",
           mg.model);
    fflush(stdout);
  }
}

static void host_code_new_draw_peer(Host *h, ShmBuffer *b,
                                    const ServicePane *p, int x0, int x1,
                                    int content_y0, int content_rows) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const HostPalette *pal;
  const char *draft;
  char shortp[HOST_CODE_MOUNTS_CAP][HOST_CODE_MOUNT_LABEL_CAP];
  int nmounts = 0;
  int max_item = 0;
  int mount_cols = 1;
  int mount_cell_cols = 1;
  int mount_grid_rows = 0;
  int base_row = 0;
  int input_rows = 1;
  int draft_max_rows;
  int s;
  double cw;
  int tx0 = 0;
  int tx1 = 0;
  int cols;
  int row = 0;
  size_t len;
  size_t pos = 0;
  double bottom;

  if (!h || !b || !h->svc || !p || !p->view || h->line_h <= 0)
    return;
  v = service_client_view(h->svc);
  e = v ? service_view_find_entry(v, p->view) : NULL;
  if (!e || !e->has_builtin || !e->builtin_surface ||
      strcmp(e->builtin_surface, "code-new") != 0)
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  bottom = (double)content_y0 + (double)content_rows * (double)h->line_h;
  draft = e->builtin_draft ? e->builtin_draft : "";
  len = strlen(draft);
  host_code_new_text_x_bounds(h, x0, x1, &tx0, &tx1);
  cols = host_code_new_input_cols(h, x0, x1);
  base_row = content_rows > 1 ? 1 : 0;
  if (e->builtin_mounts_set && e->builtin_mounts) {
    int i;

    for (i = 0; i < e->n_builtin_mounts && nmounts < HOST_CODE_MOUNTS_CAP;
         i++) {
      int w;

      if (!e->builtin_mounts[i] || !e->builtin_mounts[i][0])
        continue;
      host_path_short_home(e->builtin_mounts[i], shortp[nmounts],
                           sizeof(shortp[nmounts]));
      w = 2 + display_width_segment(shortp[nmounts],
                                    strlen(shortp[nmounts]), NULL);
      if (w > max_item)
        max_item = w;
      nmounts++;
    }
    {
      int start_x = x0 + 4 * s;
      int usable = (int)floor((double)(x1 - start_x) / cw);

      if (usable < 1)
        usable = 1;
      if (max_item < 1)
        max_item = 1;
      if (nmounts <= 0) {
        mount_cols = 1;
        mount_cell_cols = usable;
        mount_grid_rows = 1;
      }
      else {
        int natural = max_item + 2;

        mount_cols = usable / natural;
        if (mount_cols < 1)
          mount_cols = 1;
        if (mount_cols > nmounts)
          mount_cols = nmounts;
        mount_cell_cols = mount_cols > 1 ? usable / mount_cols : usable;
        if (mount_cols > 1 && mount_cell_cols < max_item)
          mount_cell_cols = max_item;
        mount_grid_rows = (nmounts + mount_cols - 1) / mount_cols;
      }
    }
  }
  if (base_row)
    host_code_new_draw_prompt_meta(h, e, b, x0, x1, content_y0, pal);
  row = base_row;
  /* Preserve the full mount grid (header + every column row) while the
   * peer preview wraps the draft; extra draft rows scroll in the focused
   * editor rather than displacing mounts here. */
  draft_max_rows = content_rows - base_row;
  if (e->builtin_mounts_set)
    draft_max_rows -= 2 + mount_grid_rows;
  if (draft_max_rows < 1)
    draft_max_rows = 1;
  input_rows = host_prompt_visual_row_count(draft, len, cols);
  if (input_rows > draft_max_rows)
    input_rows = draft_max_rows;
  if (input_rows < 1)
    input_rows = 1;
  while (row < base_row + input_rows && row < content_rows) {
    size_t start = 0;
    size_t end = 0;
    size_t next = 0;
    int nl = 0;
    int more;
    char linebuf[2048];
    size_t dn = 0;
    size_t k;

    more = host_prompt_wrap_next(draft, len, pos, cols, &start, &end,
                                 &next, &nl);
    for (k = start; k < end && dn + 1 < sizeof(linebuf); k++) {
      unsigned char c = (unsigned char)draft[k];

      if (c < 0x20 || c == 0x7f)
        c = ' ';
      linebuf[dn++] = (char)c;
    }
    linebuf[dn] = '\0';
    if (dn > 0)
      draw_text_run(h, b, linebuf, dn, (double)tx0,
                    (double)(content_y0 + row * h->line_h) +
                        (double)h->ascent_px,
                    tx0, content_y0, tx1, (int)bottom, pal->text_primary, 0);
    row++;
    if (!more)
      break;
    pos = next;
  }
  if (e->builtin_mounts_set && row < content_rows) {
    char header[96];
    int grid_x0 = x0 + 4 * s;
    int cell_w_px = (int)llround((double)mount_cell_cols * cw);
    int r;
    int c;

    if (cell_w_px < 1)
      cell_w_px = 1;
    row += 1; /* separator row matching the focused editor layout */
    if (row >= content_rows)
      return;
    snprintf(header, sizeof(header), "Mounts (%d)", e->n_builtin_mounts);
    draw_text_run(h, b, header, strlen(header), (double)grid_x0,
                  (double)(content_y0 + row * h->line_h) +
                      (double)h->ascent_px,
                  x0, content_y0, x1, (int)bottom, pal->text_emph, 0);
    row++;
    for (r = 0; r < mount_grid_rows && row < content_rows; r++) {
      int ry = content_y0 + row * h->line_h;

      for (c = 0; c < mount_cols; c++) {
        int idx = r * mount_cols + c;
        int cell_x0;
        int cell_x1;

        if (idx >= nmounts)
          break;
        cell_x0 = grid_x0 + c * cell_w_px;
        cell_x1 = cell_x0 + cell_w_px;
        if (cell_x1 > x1)
          cell_x1 = x1;
        host_code_new_draw_mount_cell(h, b, pal, s, cell_x0, cell_x1, ry,
                                      (int)bottom, 1, 0, shortp[idx], 0);
      }
      row++;
    }
  }
}

void host_code_new_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                             int x0, int y0, int x1, int y1,
                             int content_y0, int content_rows, int focused) {
  const HostPalette *pal;
  int s;
  int input_rows;
  int base_row = 0;
  int input_y0;
  int input_clip_rows;
  int cursor_line = 0;
  int cursor_col = 0;
  int first_line = 0;
  int row = 0;
  HostCodeNewLayout layout;
  int tx0 = 0;
  int tx1 = 0;
  int input_cols = 1;
  int wrap_rows = 1;
  char header[256];
  char key[512];

  (void)y0;
  (void)y1;
  (void)focused;
  if (!h || !b)
    return;
  if (!h->code_new_editing ||
      (p && p->view && strcmp(p->view, h->code_new_view) != 0)) {
    host_code_new_draw_peer(h, b, p, x0, x1, content_y0, content_rows);
    return;
  }
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  if (x1 <= x0 || content_rows < 1)
    return;
  if (h->line_h <= 0)
    return;
  if (!host_code_new_layout(h, x0, x1, content_rows, &layout))
    return;
  base_row = layout.base_row;
  input_cols = layout.input_cols;
  input_rows = layout.input_rows;
  wrap_rows = layout.wrap_rows;
  cursor_line = layout.cursor_line;
  cursor_col = layout.cursor_col;
  if (base_row) {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    const ServiceViewEntry *e = v && p && p->view
        ? service_view_find_entry(v, p->view) : NULL;

    host_code_new_draw_prompt_meta(h, e, b, x0, x1, content_y0, pal);
  }
  input_y0 = content_y0 + base_row * h->line_h;
  input_clip_rows = content_rows - base_row;
  host_code_new_text_x_bounds(h, x0, x1, &tx0, &tx1);
  /* Draw multiline title/initial-prompt input inside the pane. The whole
   * input block uses the prompt input fill (same as other prompt panels and
   * the previous code-new prompt overlay), not just the cursor line. Long
   * logical lines soft-wrap at the field display width; stored draft text
   * and newline structure are unchanged. */
  {
    const char *text = h->host_prompt_text;
    size_t len = strlen(text);
    size_t cursor = h->host_prompt_cursor <= len ? h->host_prompt_cursor
                                                 : len;
    int visible_lines;
    int max_first;
    int field_rows = input_rows < input_clip_rows ? input_rows
                                                  : input_clip_rows;
    HostColor field_fill = host_prompt_panel_input_fill(pal);
    double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
    size_t pos = 0;
    int vrow = 0;

    wrap_rows = host_prompt_visual_row_count(text, len, input_cols);
    if (wrap_rows < 1)
      wrap_rows = 1;
    host_prompt_visual_cursor(text, len, input_cols, cursor, &cursor_line,
                              &cursor_col);
    if (field_rows > 0)
      buf_fill_color(b, x0 + 2 * s, input_y0, x1 - 2 * s,
                     input_y0 + field_rows * h->line_h, field_fill);
    visible_lines = wrap_rows > input_rows ? input_rows : wrap_rows;
    max_first = wrap_rows > visible_lines ? wrap_rows - visible_lines : 0;
    first_line = h->host_prompt_scroll_line;
    if (first_line < 0)
      first_line = 0;
    if (first_line > max_first)
      first_line = max_first;
    if (!h->host_prompt_mounts_focus) {
      if (cursor_line < first_line)
        first_line = cursor_line;
      if (cursor_line >= first_line + visible_lines)
        first_line = cursor_line - visible_lines + 1;
      if (first_line < 0)
        first_line = 0;
      if (first_line > max_first)
        first_line = max_first;
    }
    h->host_prompt_scroll_line = first_line;
    for (;;) {
      size_t start = 0;
      size_t end = 0;
      size_t next = 0;
      int nl = 0;
      int more;

      more = host_prompt_wrap_next(text, len, pos, input_cols, &start, &end,
                                   &next, &nl);
      if (vrow >= first_line) {
        int ridx = vrow - first_line;
        int ry = input_y0 + ridx * h->line_h;
        double baseline = (double)ry + (double)h->ascent_px;

        if (ry + h->line_h > input_y0 + input_clip_rows * h->line_h)
          break;
        if (end > start) {
          char linebuf[2048];
          size_t dn = 0;
          size_t k;

          for (k = start; k < end && dn + 1 < sizeof(linebuf); k++) {
            unsigned char c = (unsigned char)text[k];

            if (c < 0x20 || c == 0x7f)
              c = ' ';
            linebuf[dn++] = (char)c;
          }
          linebuf[dn] = '\0';
          if (dn > 0)
            draw_text_run(h, b, linebuf, dn, (double)tx0, baseline, tx0,
                          input_y0, tx1,
                          input_y0 + input_clip_rows * h->line_h,
                          h->host_prompt_mounts_focus ? pal->text_primary
                                                      : pal->text_emph, 0);
        }
        else if (vrow == 0 && len == 0 && h->host_prompt_placeholder[0]) {
          draw_text_run(h, b, h->host_prompt_placeholder,
                        strlen(h->host_prompt_placeholder), (double)tx0,
                        baseline, tx0, input_y0, tx1,
                        input_y0 + input_clip_rows * h->line_h,
                        pal->text_dim, 0);
        }
        if (!h->host_prompt_mounts_focus && vrow == cursor_line) {
          int cx = tx0 + (int)llround((double)cursor_col * cw);

          if (cx > tx1)
            cx = tx1;
          if (cx < tx0)
            cx = tx0;
          buf_fill_color(b, cx, ry + s, cx + 2 * s, ry + h->line_h - s,
                         pal->cursor);
        }
      }
      if (!more)
        break;
      vrow++;
      if (vrow >= first_line + visible_lines)
        break;
      pos = next;
    }
  }
  {
    char panel_key[512];

    snprintf(panel_key, sizeof(panel_key),
             "code-new|%.240s|%zu|%d|%d|%d|%d|%d|%d|%d|%d|f=%d",
             h->host_prompt_text, h->host_prompt_cursor, input_rows,
             content_rows, h->host_prompt_mounts_active, first_line,
             input_cols, wrap_rows, cursor_line,
             h->host_prompt_mounts_focus, host_code_new_focused(h));
    if (strcmp(panel_key, h->code_new_render_key) != 0) {
      snprintf(h->code_new_render_key, sizeof(h->code_new_render_key), "%s",
               panel_key);
      printf("info host_prompt_panel active=1 kind=code-new input_rows=%d "
             "under_rows=%d cursor=%zu input_line=%d input_scroll=%d "
             "wrap_rows=%d input_cols=%d input_max_rows=%d content_rows=%d "
             "source=render\n",
             input_rows, host_prompt_code_mounts_active(h)
                             ? h->host_prompt_mounts_count
                             : 0,
             h->host_prompt_cursor, cursor_line, first_line, wrap_rows,
             input_cols, layout.input_max_rows, content_rows);
      fflush(stdout);
    }
  }
  if (!host_prompt_code_mounts_active(h))
    return;
  if (!layout.mounts_active || layout.header_row >= content_rows)
    return;
  h->host_prompt_mounts_scroll = layout.scroll;
  {
    int selected = 0;
    int j;

    for (j = 0; j < layout.count; j++)
      if (h->host_prompt_mounts_selected[j])
        selected++;
    snprintf(header, sizeof(header), "Mounts (%d/%d)  %s%s", selected,
             layout.count, h->host_prompt_mounts_focus ? "mounts" : "title",
             h->host_prompt_mounts_truncated ? "  [truncated]" : "");
    host_ui_text_log(h, "code-mounts", header);
    row = layout.header_row;
    draw_text_run(h, b, header, strlen(header), (double)(x0 + 4 * s),
                  (double)(content_y0 + row * h->line_h) +
                      (double)h->ascent_px,
                  x0, content_y0, x1,
                  content_y0 + content_rows * h->line_h,
                  pal->text_emph, 0);
    row++;
    if (layout.count <= 0) {
      const char *msg = "(no mount candidates)";

      if (row < content_rows)
        draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                      (double)(content_y0 + row * h->line_h) +
                          (double)h->ascent_px,
                      x0, content_y0, x1,
                      content_y0 + content_rows * h->line_h,
                      pal->text_dim, 0);
    }
    {
      int cols = layout.cols > 0 ? layout.cols : 1;
      int cell_w_px = layout.mount_cell_w > 0 ? layout.mount_cell_w : 1;
      int grid_x0 = x0 + 4 * s;
      int r;
      int c;

      for (r = 0; r < layout.item_rows && row < content_rows; r++) {
        int ry = content_y0 + row * h->line_h;

        for (c = 0; c < cols; c++) {
          int idx = layout.scroll + r * cols + c;
          int cell_x0;
          int cell_x1;
          int is_cursor;

          if (idx >= layout.count)
            break;
          cell_x0 = grid_x0 + c * cell_w_px;
          if (cell_x0 >= x1)
            break;
          cell_x1 = cell_x0 + cell_w_px;
          if (cell_x1 > x1)
            cell_x1 = x1;
          is_cursor = idx == h->host_prompt_mounts_cursor;
          if (is_cursor && h->host_prompt_mounts_focus) {
            int hx0 = cell_x0 - 2 * s;
            int hx1 = cell_x1 - 2 * s;

            if (hx0 < x0 + 2 * s)
              hx0 = x0 + 2 * s;
            if (hx1 > x1 - 2 * s)
              hx1 = x1 - 2 * s;
            if (hx1 > hx0)
              buf_fill_color(b, hx0, ry, hx1, ry + h->line_h,
                             pal->overlay_selected_bg);
          }
          host_code_new_draw_mount_cell(
              h, b, pal, s, cell_x0, cell_x1, ry,
              content_y0 + content_rows * h->line_h,
              h->host_prompt_mounts_selected[idx],
              h->host_prompt_mounts_ro[idx], h->host_prompt_mounts_label[idx],
              is_cursor && h->host_prompt_mounts_focus);
        }
        row++;
      }
    }
    if (layout.overflow && row < content_rows) {
      char more[64];
      int last = layout.scroll + layout.item_rows * layout.cols;

      if (last > layout.count)
        last = layout.count;
      if (last >= layout.scroll + 1) {
        snprintf(more, sizeof(more), "... %d-%d of %d", layout.scroll + 1,
                 last, layout.count);
        draw_text_run(h, b, more, strlen(more), (double)(x0 + 4 * s),
                      (double)(content_y0 + row * h->line_h) +
                          (double)h->ascent_px,
                      x0, content_y0, x1,
                      content_y0 + content_rows * h->line_h, pal->text_dim,
                      0);
      }
    }
    snprintf(key, sizeof(key),
             "%s|%d|%d|%d,%d,%d,%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d",
             host_theme_name(h), s, content_rows, x0, content_y0, x1 - x0,
             content_rows * h->line_h, layout.count, selected,
             h->host_prompt_mounts_cursor, layout.scroll,
             h->host_prompt_mounts_focus, input_rows, layout.cols,
             layout.grid_rows, layout.item_rows, layout.overflow);
    if (strcmp(key, h->host_prompt_mounts_render_key) != 0) {
      snprintf(h->host_prompt_mounts_render_key,
               sizeof(h->host_prompt_mounts_render_key), "%s", key);
      printf("info code_mounts_render active=1 kind=code-new theme=%s "
             "scale=%d x=%d y=%d w=%d h=%d rows=%d count=%d selected=%d "
             "cursor=%d scroll=%d focus=%s truncated=%d cols=%d "
             "grid_rows=%d cell_cols=%d cell_px=%d source=render\n",
             host_theme_name(h), s, x0, content_y0, x1 - x0,
             content_rows * h->line_h, layout.item_rows, layout.count,
             selected, h->host_prompt_mounts_cursor, layout.scroll,
             h->host_prompt_mounts_focus ? "mounts" : "title",
             h->host_prompt_mounts_truncated, layout.cols,
             layout.grid_rows, layout.cell_cols, layout.mount_cell_w);
      fflush(stdout);
    }
  }
}

/* ---------- Code prompt bottom inset sync (service viewport geometry) ---------- */

static int host_view_has_pane(const ServiceView *v, const char *pane_id) {
  int i;

  if (!v || !pane_id || !pane_id[0])
    return 0;
  for (i = 0; i < v->n_panes; i++)
    if (v->panes[i].id && strcmp(v->panes[i].id, pane_id) == 0)
      return 1;
  return 0;
}

static int host_send_view_inset(Host *h, const char *pane_id, int rows) {
  char esc[256];
  char fields[384];

  if (!h || !h->svc || !pane_id || !pane_id[0])
    return 0;
  if (json_escape_string(pane_id, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"rows\":%d", esc, rows);
  return host_send_window_request(h, "view-inset", fields);
}

/* Keep the service's usable transcript viewport in sync with the
 * window-owned Code prompt/steer panel. The panel is not persisted; closing
 * it clears the inset back to zero. The inset follows the prompt's owner
 * pane even when another pane has focus, because the panel remains drawn in
 * its own pane across focus switches. */
void host_prompt_sync_service_inset(Host *h) {
  const ServiceView *v;
  const ServicePane *ap = NULL;
  const ServicePane *target = NULL;
  char target_id[128];
  int rows = 0;
  int i;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  ap = service_active_pane(v);
  if (host_prompt_panel_bottom_kind(h)) {
    if (ap && host_prompt_on_pane(h, ap)) {
      rows = host_prompt_panel_shift_rows(h, ap);
      if (rows > 0)
        target = ap;
    }
    else {
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];

        if (!host_prompt_on_pane(h, p))
          continue;
        rows = host_prompt_panel_shift_rows(h, p);
        if (rows > 0) {
          target = p;
          break;
        }
      }
    }
  }
  target_id[0] = '\0';
  if (target && target->id)
    snprintf(target_id, sizeof(target_id), "%s", target->id);
  if (h->host_code_inset_pane[0] &&
      (!target_id[0] || strcmp(target_id, h->host_code_inset_pane) != 0)) {
    char old_pane[128];
    int ok = 1;

    snprintf(old_pane, sizeof(old_pane), "%s", h->host_code_inset_pane);
    if (host_view_has_pane(v, old_pane))
      ok = host_send_view_inset(h, old_pane, 0);
    printf("info host_code_inset pane=%s rows=0 changed=1 ok=%d source=render\n",
           old_pane, ok);
    fflush(stdout);
    h->host_code_inset_pane[0] = '\0';
    h->host_code_inset_rows = 0;
  }
  if (target_id[0]) {
    if (strcmp(h->host_code_inset_pane, target_id) != 0 ||
        h->host_code_inset_rows != rows) {
      int ok = host_send_view_inset(h, target_id, rows);

      snprintf(h->host_code_inset_pane, sizeof(h->host_code_inset_pane),
               "%s", target_id);
      h->host_code_inset_rows = rows;
      printf("info host_code_inset pane=%s rows=%d changed=1 ok=%d source=render\n",
             target_id, rows, ok);
      fflush(stdout);
    }
  }
}
