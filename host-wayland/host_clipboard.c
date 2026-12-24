/* Clipboard/primary selection and editable clipboard/kill-ring bridge.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"



/* ---------- clipboard / primary selection (non-blocking setup) ---------- */

void destroy_offer(DataOffer *o) {
  if (!o)
    return;
  if (o->offer)
    wl_data_offer_destroy(o->offer);
  free(o);
}


static void data_offer_offer(void *data, struct wl_data_offer *offer,
                             const char *mime_type) {
  DataOffer *o = data;
  const char *m = mime_type ? mime_type : "";

  (void)offer;
  if (o) {
    if (strcasecmp(m, "text/plain;charset=utf-8") == 0 ||
        strcasecmp(m, "text/plain;charset=UTF-8") == 0)
      o->has_text_plain_utf8 = 1;
    else if (strcmp(m, "UTF8_STRING") == 0)
      o->has_utf8_string = 1;
    else if (strcasecmp(m, "text/plain") == 0)
      o->has_text_plain = 1;
  }
  printf("info selection_mime=%s\n", mime_type ? mime_type : "(none)");
  fflush(stdout);
}


static const struct wl_data_offer_listener data_offer_listener = {
  .offer = data_offer_offer,
};


static void data_device_data_offer(void *data, struct wl_data_device *dd,
                                   struct wl_data_offer *id) {
  Host *h = data;
  DataOffer *o;

  (void)dd;
  if (h->pending_offer)
    destroy_offer(h->pending_offer);
  o = calloc(1, sizeof(*o));
  if (!o) {
    wl_data_offer_destroy(id);
    return;
  }
  o->host = h;
  o->offer = id;
  wl_data_offer_add_listener(id, &data_offer_listener, o);
  h->pending_offer = o;
}


static void data_device_enter(void *data, struct wl_data_device *dd,
                              uint32_t serial, struct wl_surface *surface,
                              wl_fixed_t x, wl_fixed_t y,
                              struct wl_data_offer *id) {
  Host *h = data;

  (void)dd;
  (void)surface;
  printf("info drag_enter serial=%u x=%.2f y=%.2f\n", serial,
         wl_fixed_to_double(x), wl_fixed_to_double(y));
  fflush(stdout);
  if (h->drag_offer)
    destroy_offer(h->drag_offer);
  h->drag_offer = NULL;
  if (h->pending_offer && h->pending_offer->offer == id) {
    h->drag_offer = h->pending_offer;
    h->pending_offer = NULL;
  }
}


static void data_device_leave(void *data, struct wl_data_device *dd) {
  Host *h = data;

  (void)dd;
  if (h->drag_offer) {
    destroy_offer(h->drag_offer);
    h->drag_offer = NULL;
  }
  printf("info drag_leave\n");
  fflush(stdout);
}


static void data_device_motion(void *data, struct wl_data_device *dd,
                               uint32_t time, wl_fixed_t x, wl_fixed_t y) {
  (void)data;
  (void)dd;
  (void)time;
  (void)x;
  (void)y;
}


static void data_device_drop(void *data, struct wl_data_device *dd) {
  (void)data;
  (void)dd;
  printf("info drag_drop\n");
  fflush(stdout);
}


static void data_device_selection(void *data, struct wl_data_device *dd,
                                  struct wl_data_offer *id) {
  Host *h = data;

  (void)dd;
  if (h->selection_offer) {
    destroy_offer(h->selection_offer);
    h->selection_offer = NULL;
  }
  if (!id) {
    h->selection_available = 0;
    printf("info selection=cleared\n");
    fflush(stdout);
    return;
  }
  if (h->pending_offer && h->pending_offer->offer == id) {
    h->selection_offer = h->pending_offer;
    h->pending_offer = NULL;
  }
  h->selection_available = h->selection_offer != NULL;
  if (h->selection_available && !h->clipboard_published)
    h->clipboard_owned = 0;
  printf("info selection=available\n");
  fflush(stdout);
}


const struct wl_data_device_listener data_device_listener = {
  .data_offer = data_device_data_offer,
  .enter = data_device_enter,
  .leave = data_device_leave,
  .motion = data_device_motion,
  .drop = data_device_drop,
  .selection = data_device_selection,
};


static void data_source_target(void *data, struct wl_data_source *source,
                               const char *mime_type) {
  (void)data;
  (void)source;
  printf("info primary_target=%s\n", mime_type ? mime_type : "(none)");
  fflush(stdout);
}


static void data_source_send(void *data, struct wl_data_source *source,
                             const char *mime_type, int32_t fd) {
  Host *h = data;
  const char *s = h->opt.primary_text ? h->opt.primary_text : h->opt.text;
  size_t len = strlen(s);
  size_t off = 0;

  (void)source;
  while (off < len) {
    ssize_t n = write(fd, s + off, len - off);

    if (n < 0) {
      if (errno == EINTR)
        continue;
      break;
    }
    off += (size_t)n;
  }
  close(fd);
  printf("info primary_send mime=%s bytes=%zu\n",
         mime_type ? mime_type : "(none)", off);
  fflush(stdout);
}


static void data_source_cancelled(void *data, struct wl_data_source *source) {
  Host *h = data;

  if (h->primary_source == source)
    h->primary_source = NULL;
  h->primary_published = 0;
  wl_data_source_destroy(source);
  printf("info primary_source_cancelled\n");
  fflush(stdout);
}


static const struct wl_data_source_listener data_source_listener = {
  .target = data_source_target,
  .send = data_source_send,
  .cancelled = data_source_cancelled,
};


void ensure_primary_source(Host *h) {
  if (h->primary_source || !h->data_device_manager)
    return;
  h->primary_source =
      wl_data_device_manager_create_data_source(h->data_device_manager);
  if (!h->primary_source)
    return;
  wl_data_source_add_listener(h->primary_source, &data_source_listener, h);
  wl_data_source_offer(h->primary_source, "text/plain;charset=utf-8");
  wl_data_source_offer(h->primary_source, "UTF8_STRING");
}


/* ---------- editable clipboard / kill-ring host bridge ---------- */

static void host_clipboard_free_text(Host *h) {
  if (!h)
    return;
  free(h->clipboard_text);
  h->clipboard_text = NULL;
  h->clipboard_len = 0;
}


static int host_clipboard_store(Host *h, const char *text, size_t len,
                                int owned) {
  char *copy;

  if (!h)
    return 0;
  if (len > HOST_CLIPBOARD_MAX_BYTES) {
    printf("info clipboard action=store ok=0 reason=too_large bytes=%zu "
           "limit=%u\n",
           len, HOST_CLIPBOARD_MAX_BYTES);
    fflush(stdout);
    return 0;
  }
  copy = malloc(len + 1);
  if (!copy)
    return 0;
  if (len > 0 && text)
    memcpy(copy, text, len);
  copy[len] = '\0';
  free(h->clipboard_text);
  h->clipboard_text = copy;
  h->clipboard_len = len;
  h->clipboard_owned = owned ? 1 : 0;
  return 1;
}


static void host_clipboard_destroy_source(Host *h) {
  if (!h)
    return;
  if (h->clipboard_source) {
    wl_data_source_destroy(h->clipboard_source);
    h->clipboard_source = NULL;
  }
  if (h->clipboard_source_state) {
    free(h->clipboard_source_state->text);
    h->clipboard_source_state->text = NULL;
    free(h->clipboard_source_state);
    h->clipboard_source_state = NULL;
  }
  h->clipboard_published = 0;
}


static void clipboard_source_target(void *data, struct wl_data_source *source,
                                    const char *mime_type) {
  (void)data;
  (void)source;
  printf("info clipboard_target mime=%s\n",
         mime_type ? mime_type : "(none)");
  fflush(stdout);
}


static void clipboard_source_send(void *data, struct wl_data_source *source,
                                  const char *mime_type, int32_t fd) {
  ClipboardSource *cs = data;
  size_t off = 0;

  (void)source;
  if (cs && cs->text) {
    while (off < cs->len) {
      ssize_t n = write(fd, cs->text + off, cs->len - off);

      if (n < 0) {
        if (errno == EINTR)
          continue;
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
          struct pollfd pfd;

          pfd.fd = fd;
          pfd.events = POLLOUT;
          pfd.revents = 0;
          if (poll(&pfd, 1, 100) > 0)
            continue;
        }
        break;
      }
      off += (size_t)n;
    }
  }
  close(fd);
  printf("info clipboard_send mime=%s bytes=%zu\n",
         mime_type ? mime_type : "(none)", off);
  fflush(stdout);
}


static void clipboard_source_cancelled(void *data,
                                       struct wl_data_source *source) {
  ClipboardSource *cs = data;
  Host *h = cs ? cs->host : NULL;

  if (h && h->clipboard_source == source) {
    h->clipboard_source = NULL;
    h->clipboard_source_state = NULL;
    h->clipboard_published = 0;
    h->clipboard_owned = 0;
  }
  if (cs) {
    free(cs->text);
    free(cs);
  }
  wl_data_source_destroy(source);
  printf("info clipboard_source_cancelled\n");
  fflush(stdout);
}


static const struct wl_data_source_listener clipboard_source_listener = {
  .target = clipboard_source_target,
  .send = clipboard_source_send,
  .cancelled = clipboard_source_cancelled,
};


static int host_clipboard_publish(Host *h, const char *text, size_t len) {
  struct wl_data_source *source;
  struct wl_data_source *old_source;
  ClipboardSource *state;
  ClipboardSource *old_state;
  uint32_t serial = 0;
  const char *reason = NULL;

  if (!h)
    return 0;
  if (h->data_device_manager && h->seat && !h->data_device) {
    bind_seat_inputs(h);
    if (h->display)
      wl_display_flush(h->display);
  }
  if (!h->data_device_manager || !h->seat)
    reason = "no_seat";
  else if (!h->data_device)
    reason = "no_data_device";
  else {
    if (h->keyboard_focused && h->keyboard_enter_serial)
      serial = h->keyboard_enter_serial;
    else if (h->last_input_serial)
      serial = h->last_input_serial;
    if (!serial)
      reason = "no_focus";
  }
  if (reason) {
    printf("info clipboard_wayland action=write ok=0 reason=%s "
           "fallback=internal bytes=%zu\n",
           reason, len);
    fflush(stdout);
    return 0;
  }
  source = wl_data_device_manager_create_data_source(h->data_device_manager);
  state = calloc(1, sizeof(*state));
  if (!source || !state) {
    if (source)
      wl_data_source_destroy(source);
    free(state);
    printf("info clipboard_wayland action=write ok=0 reason=alloc_failed "
           "fallback=internal bytes=%zu\n",
           len);
    fflush(stdout);
    return 0;
  }
  state->host = h;
  state->text = malloc(len + 1);
  if (!state->text) {
    free(state);
    wl_data_source_destroy(source);
    printf("info clipboard_wayland action=write ok=0 reason=alloc_failed "
           "fallback=internal bytes=%zu\n",
           len);
    fflush(stdout);
    return 0;
  }
  if (len > 0 && text)
    memcpy(state->text, text, len);
  state->text[len] = '\0';
  state->len = len;
  wl_data_source_add_listener(source, &clipboard_source_listener, state);
  wl_data_source_offer(source, "text/plain;charset=utf-8");
  wl_data_source_offer(source, "UTF8_STRING");
  wl_data_source_offer(source, "text/plain");
  old_source = h->clipboard_source;
  old_state = h->clipboard_source_state;
  h->clipboard_source = source;
  h->clipboard_source_state = state;
  wl_data_device_set_selection(h->data_device, source, serial);
  h->clipboard_published = 1;
  if (h->display)
    (void)wl_display_flush(h->display);
  if (old_source) {
    wl_data_source_destroy(old_source);
    if (old_state) {
      free(old_state->text);
      free(old_state);
    }
  }
  printf("info clipboard_wayland action=write ok=1 serial=%u bytes=%zu "
         "mime=text/plain;charset=utf-8\n",
         serial, len);
  fflush(stdout);
  return 1;
}


void host_clipboard_on_focus(Host *h, uint32_t serial) {
  if (!h)
    return;
  if (serial)
    h->last_input_serial = serial;
  if (h->clipboard_text && h->clipboard_len > 0 && !h->clipboard_published)
    host_clipboard_publish(h, h->clipboard_text, h->clipboard_len);
}


void host_clipboard_init_option(Host *h) {
  const char *text = h->opt.clipboard_text ? h->opt.clipboard_text : "";
  size_t len = strlen(text);

  if (!host_clipboard_store(h, text, len, 0)) {
    printf("info clipboard action=init source=flag ok=0 size=%zu\n", len);
    fflush(stdout);
    return;
  }
  printf("info clipboard action=init source=flag ok=1 bytes=%zu\n", len);
  fflush(stdout);
}


static const char *offer_text_mime(const DataOffer *o) {
  if (!o)
    return NULL;
  if (o->has_text_plain_utf8)
    return "text/plain;charset=utf-8";
  if (o->has_utf8_string)
    return "UTF8_STRING";
  if (o->has_text_plain)
    return "text/plain";
  return NULL;
}


/* Read one text/plain selection offer into a bounded heap buffer. The pipe
 * read is bounded and does not dispatch the display fd, so a selection owned
 * by this process can never block/deadlock the event loop. */
static int host_clipboard_read_selection(Host *h, char **out, size_t *outlen,
                                         const char **mime_out) {
  const char *mime;
  char *buf;
  size_t len = 0;
  int fds[2];
  int eof = 0;
  int too_large = 0;
  double deadline;

  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (mime_out)
    *mime_out = "";
  if (!h || !h->selection_offer || !h->selection_offer->offer) {
    printf("info clipboard action=read source=wayland ok=0 "
           "reason=no_selection\n");
    fflush(stdout);
    return 0;
  }
  mime = offer_text_mime(h->selection_offer);
  if (!mime) {
    printf("info clipboard action=read source=wayland ok=0 "
           "reason=no_text_mime\n");
    fflush(stdout);
    return 0;
  }
  if (pipe(fds) != 0) {
    printf("info clipboard action=read source=wayland ok=0 "
           "reason=pipe_failed\n");
    fflush(stdout);
    return 0;
  }
  wl_data_offer_receive(h->selection_offer->offer, mime, fds[1]);
  close(fds[1]);
  if (h->display)
    (void)wl_display_flush(h->display);
  buf = malloc(HOST_CLIPBOARD_MAX_BYTES + 1);
  if (!buf) {
    close(fds[0]);
    printf("info clipboard action=read source=wayland ok=0 "
           "reason=alloc_failed\n");
    fflush(stdout);
    return 0;
  }
  deadline = now_ms() + 500.0;
  while (!eof && !too_large) {
    struct pollfd pfd;
    double rem = deadline - now_ms();
    int timeout;
    int r;

    if (rem <= 0.0)
      break;
    timeout = (int)(rem + 0.999);
    if (timeout < 1)
      timeout = 1;
    pfd.fd = fds[0];
    pfd.events = POLLIN;
    pfd.revents = 0;
    r = poll(&pfd, 1, timeout);
    if (r < 0) {
      if (errno == EINTR)
        continue;
      break;
    }
    if (r == 0)
      break;
    if (pfd.revents & (POLLIN | POLLHUP | POLLERR | POLLNVAL)) {
      char tmp[4096];
      ssize_t n = read(fds[0], tmp, sizeof(tmp));

      if (n < 0) {
        if (errno == EINTR || errno == EAGAIN || errno == EWOULDBLOCK)
          continue;
        break;
      }
      if (n == 0) {
        eof = 1;
        break;
      }
      if ((size_t)n > HOST_CLIPBOARD_MAX_BYTES - len) {
        too_large = 1;
        break;
      }
      memcpy(buf + len, tmp, (size_t)n);
      len += (size_t)n;
    }
  }
  close(fds[0]);
  if (too_large || len == 0) {
    printf("info clipboard action=read source=wayland ok=0 reason=%s\n",
           too_large ? "too_large" : "empty");
    fflush(stdout);
    free(buf);
    return 0;
  }
  buf[len] = '\0';
  if (out)
    *out = buf;
  else
    free(buf);
  if (outlen)
    *outlen = len;
  if (mime_out)
    *mime_out = mime;
  printf("info clipboard action=read source=wayland ok=1 bytes=%zu mime=%s\n",
         len, mime);
  fflush(stdout);
  return 1;
}


static int host_send_apply_json_alloc(Host *h, const char *event_json) {
  if (!h->svc || !event_json)
    return 0;
  if (host_input_barrier(h) != 0)
    return 0;
  return host_input_sync_apply(h, event_json);
}

static int host_send_clipboard_yank_text(Host *h, const char *text,
                                         size_t len) {
  char *esc;
  char *ev;
  size_t cap;
  int ok;

  if (!h->svc || !text)
    return 0;
  cap = len * 6 + 64;
  esc = malloc(cap);
  ev = malloc(cap + 64);
  if (!esc || !ev) {
    free(esc);
    free(ev);
    return 0;
  }
  if (json_escape_string(text, esc, cap) != 0) {
    free(esc);
    free(ev);
    return 0;
  }
  snprintf(ev, cap + 64, "[\"command\",\"yank-text\",\"%s\"]", esc);
  ok = host_send_apply_json_alloc(h, ev);
  free(esc);
  free(ev);
  return ok;
}


static int host_clipboard_consume_response(Host *h, const char *action,
                                           const char *source, int sent) {
  const char *text = "";
  const char *clip_action = "";
  const char *code;
  size_t len = 0;
  int ok;

  if (!sent) {
    printf("info clipboard action=%s source=%s ok=0 reason=send_failed\n",
           action, source ? source : "");
    fflush(stdout);
    return -1;
  }
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  if (!ok) {
    printf("info clipboard action=%s source=%s ok=0 reason=%s\n", action,
           source ? source : "", code && code[0] ? code : "service_error");
    fflush(stdout);
    return -1;
  }
  if (!service_client_last_clipboard(h->svc, &text, &len, &clip_action)) {
    printf("info clipboard action=%s source=%s ok=0 reason=no_clipboard\n",
           action, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (len == 0) {
    printf("info clipboard action=%s source=%s ok=0 reason=empty\n", action,
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (!host_clipboard_store(h, text, len, 1)) {
    printf("info clipboard action=%s source=%s ok=0 reason=too_large "
           "bytes=%zu\n",
           action, source ? source : "", len);
    fflush(stdout);
    return -1;
  }
  (void)host_clipboard_publish(h, h->clipboard_text, h->clipboard_len);
  printf("info clipboard action=%s source=%s ok=1 bytes=%zu\n", action,
         source ? source : "", len);
  fflush(stdout);
  return 1;
}


static int host_clipboard_editor_command(Host *h, const char *cmd,
                                         const char *action,
                                         const char *source) {
  char ev[256];
  int sent;

  snprintf(ev, sizeof(ev), "[\"command\",\"%s\"]", cmd);
  sent = host_send_apply_json(h, ev);
  return host_clipboard_consume_response(h, action, source, sent);
}


static int host_clipboard_key_event(Host *h, const char *seq,
                                    const char *action,
                                    const char *source) {
  char esc[512];
  char ev[1200];
  int sent;

  if (!h || !h->svc || !seq || !seq[0])
    return -1;
  if (json_escape_string(seq, esc, sizeof(esc)) != 0) {
    printf("info clipboard action=%s source=%s ok=0 reason=send_failed\n",
           action, source ? source : "");
    fflush(stdout);
    return -1;
  }
  snprintf(ev, sizeof(ev), "[\"key\",\"%s\"]", esc);
  sent = host_send_apply_json(h, ev);
  return host_clipboard_consume_response(h, action, source, sent);
}


static int host_clipboard_key_command(Host *h, const char *cmd,
                                      const char *action,
                                      const char *source) {
  char ev[256];
  int sent;
  int ok;

  snprintf(ev, sizeof(ev), "[\"command\",\"%s\"]", cmd);
  sent = host_send_apply_json(h, ev);
  ok = sent && service_client_last_ok(h->svc);
  printf("info clipboard action=%s source=%s ok=%d\n", action,
         source ? source : "", ok ? 1 : 0);
  fflush(stdout);
  return ok ? 1 : -1;
}


static int host_clipboard_paste(Host *h, const char *source) {
  char *external = NULL;
  size_t extlen = 0;
  const char *mime = "";
  const char *tag = "kill-ring";
  int sent;
  int ok;

  if (h->selection_available && !h->clipboard_published &&
      h->selection_offer) {
    if (host_clipboard_read_selection(h, &external, &extlen, &mime)) {
      if (host_clipboard_store(h, external, extlen, 0)) {
        free(external);
        external = h->clipboard_text;
        extlen = h->clipboard_len;
        tag = "wayland";
      }
      else {
        free(external);
        external = NULL;
        extlen = 0;
      }
    }
  }
  if (!external && h->clipboard_text && h->clipboard_len &&
      !h->clipboard_owned) {
    external = h->clipboard_text;
    extlen = h->clipboard_len;
    tag = "internal";
  }
  if (external) {
    sent = host_send_clipboard_yank_text(h, external, extlen);
    ok = sent && service_client_last_ok(h->svc);
    printf("info clipboard action=paste source=%s/%s ok=%d bytes=%zu\n",
           source ? source : "", tag, ok ? 1 : 0, extlen);
    fflush(stdout);
    return ok ? 1 : -1;
  }
  sent = host_send_service_key(h, "C-y");
  ok = sent && service_client_last_ok(h->svc);
  printf("info clipboard action=paste source=%s/%s ok=%d\n",
         source ? source : "", tag, ok ? 1 : 0);
  fflush(stdout);
  return ok ? 1 : -1;
}


/* Host-owned prompt paste source: same precedence as service paste (incoming
 * Wayland selection offer first, then the internal clipboard/kill-ring mirror)
 * but never sends service set-point/key/apply events. */
int host_clipboard_prompt_read(Host *h, char **out, size_t *outlen,
                                      const char **origin) {
  char *external = NULL;
  size_t extlen = 0;
  const char *mime = "";

  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (origin)
    *origin = "none";
  if (!h)
    return 0;
  if (h->selection_available && !h->clipboard_published &&
      h->selection_offer) {
    if (host_clipboard_read_selection(h, &external, &extlen, &mime)) {
      if (host_clipboard_store(h, external, extlen, 0)) {
        free(external);
        if (out)
          *out = h->clipboard_text;
        if (outlen)
          *outlen = h->clipboard_len;
        if (origin)
          *origin = "wayland";
        return 1;
      }
      free(external);
    }
  }
  if (h->clipboard_text && h->clipboard_len) {
    if (out)
      *out = h->clipboard_text;
    if (outlen)
      *outlen = h->clipboard_len;
    if (origin)
      *origin = h->clipboard_owned ? "kill-ring" : "internal";
    return 1;
  }
  return 0;
}

/* Prompt-editor copy/cut/kill/delete-word keeps the host clipboard mirror in
 * sync with the transient prompt kill ring: bounded store, Wayland publish
 * (falling back to the internal mirror), metadata-only log. owned=0 lets the
 * existing service paste path yank the mirrored text via yank-text, without
 * mutating any service buffer while the prompt is active. */
int host_clipboard_prompt_set(Host *h, const char *text, size_t len,
                                     const char *action, const char *source) {
  if (!h || !text || len == 0) {
    host_clipboard_prompt_empty(action, source);
    return 0;
  }
  if (!host_clipboard_store(h, text, len, 0)) {
    printf("info clipboard action=%s source=%s ok=0 reason=too_large "
           "bytes=%zu\n", action ? action : "", source ? source : "", len);
    fflush(stdout);
    return 0;
  }
  (void)host_clipboard_publish(h, h->clipboard_text, h->clipboard_len);
  printf("info clipboard action=%s source=%s ok=1 bytes=%zu\n",
         action ? action : "", source ? source : "", len);
  fflush(stdout);
  return 1;
}

void host_clipboard_prompt_empty(const char *action, const char *source) {
  printf("info clipboard action=%s source=%s ok=0 reason=empty\n",
         action ? action : "", source ? source : "");
  fflush(stdout);
}


int host_clipboard_action(Host *h, const char *action,
                                 const char *source, const char *seq) {
  if (!h || !h->svc || !action || !action[0])
    return -1;
  (void)seq;
  if (strcmp(action, "copy") == 0)
    return host_clipboard_editor_command(h, "copy", "copy", source);
  if (strcmp(action, "cut") == 0)
    return host_clipboard_editor_command(h, "cut", "cut", source);
  if (strcmp(action, "cut-line") == 0)
    return host_clipboard_editor_command(h, "cut-line", "cut-line", source);
  if (strcmp(action, "delete-next-word") == 0)
    return host_clipboard_editor_command(h, "delete next word", "delete-word",
                                         source);
  if (strcmp(action, "delete-previous-word") == 0)
    return host_clipboard_editor_command(h, "delete previous word",
                                         "delete-word", source);
  if (strcmp(action, "paste") == 0)
    return host_clipboard_paste(h, source);
  if (strcmp(action, "paste-roll") == 0) {
    int sent = host_send_service_key(h, "A-y");
    int ok = sent && service_client_last_ok(h->svc);

    printf("info clipboard action=paste-roll source=%s ok=%d\n",
           source ? source : "", ok ? 1 : 0);
    fflush(stdout);
    return ok ? 1 : -1;
  }
  if (strcmp(action, "mark-toggle") == 0) {
    int sent = host_send_service_key(h, "C-space");
    int ok = sent && service_client_last_ok(h->svc);

    printf("info clipboard action=mark source=%s ok=%d toggle=1\n",
           source ? source : "", ok ? 1 : 0);
    fflush(stdout);
    return ok ? 1 : -1;
  }
  if (strcmp(action, "mark-set") == 0)
    return host_clipboard_key_command(h, "set-mark", "mark", source);
  if (strcmp(action, "mark-unset") == 0)
    return host_clipboard_key_command(h, "unset-mark", "mark", source);
  if (strcmp(action, "mark-exchange") == 0)
    return host_clipboard_key_command(h, "mark-exchange", "mark", source);
  printf("info clipboard action=%s source=%s ok=0 reason=unknown_action\n",
         action, source ? source : "");
  fflush(stdout);
  return -1;
}


int host_service_clipboard_key(Host *h, const char *seq) {
  const char *action = NULL;
  int delete_key = 0;
  const ServiceViewEntry *e;
  int r;

  if (!h || !h->svc || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-space") == 0 || strcmp(seq, "C-@") == 0 ||
      strcmp(seq, "M-@") == 0)
    action = "mark-toggle";
  else if (strcmp(seq, "A-w") == 0 || strcmp(seq, "M-w") == 0)
    action = "copy";
  else if (strcmp(seq, "C-w") == 0)
    action = "cut";
  else if (strcmp(seq, "C-y") == 0)
    action = "paste";
  else if (strcmp(seq, "A-y") == 0 || strcmp(seq, "M-y") == 0)
    action = "paste-roll";
  else if (strcmp(seq, "C-k") == 0)
    action = "cut-line";
  else if (strcmp(seq, "A-d") == 0 || strcmp(seq, "M-d") == 0 ||
           strcmp(seq, "A-Delete") == 0 || strcmp(seq, "M-Delete") == 0 ||
           strcmp(seq, "A-Backspace") == 0 ||
           strcmp(seq, "M-Backspace") == 0 || strcmp(seq, "A-BS") == 0 ||
           strcmp(seq, "M-BS") == 0) {
    action = "delete-word";
    delete_key = 1;
  }
  if (!action)
    return 0;
  e = host_focused_entry(h);
  if (!host_entry_is_editable(e)) {
    printf("info clipboard action=%s key=%s source=key ok=0 "
           "reason=not_editable no_mutation=1\n",
           action, seq);
    fflush(stdout);
    return 1;
  }
  if (delete_key)
    r = host_clipboard_key_event(h, seq, action, "key");
  else
    r = host_clipboard_action(h, action, "key", seq);
  (void)r;
  h->redraw_needed = 1;
  return 1;
}


static int host_edit_key_send(Host *h, const char *seq, const char *command,
                              const char *source) {
  const ServiceViewEntry *e;
  const char *code;
  int ok;
  int response_ok;

  if (!h || !h->svc || !seq || !command || !command[0])
    return -1;
  e = host_focused_entry(h);
  if (!host_entry_is_editable(e)) {
    printf("info edit_command command=\"%s\" source=%s key=%s ok=0 "
           "reason=not_editable no_mutation=1\n",
           command, source ? source : "", seq);
    fflush(stdout);
    return 0;
  }
  ok = host_send_service_key(h, seq);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = service_client_last_code(h->svc);
  printf("info edit_command command=\"%s\" source=%s key=%s ok=%d "
         "response_ok=%d code=%s\n",
         command, source ? source : "", seq, ok, response_ok,
         code ? code : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return ok ? 0 : -1;
}


int host_service_edit_key(Host *h, const char *seq) {
  const char *cmd = NULL;
  const char *key_command = NULL;

  if (!h || !h->svc || !seq || !seq[0])
    return 0;
  if (host_entry_is_markdown(host_focused_entry(h)))
    return 0;
  if (host_entry_is_editable(host_focused_entry(h))) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "RET") == 0 ||
        strcmp(seq, "Return") == 0 || strcmp(seq, "C-m") == 0) {
      (void)host_edit_key_send(h, seq, "new line and indent", "key");
      return 1;
    }
    if (strcmp(seq, "C-j") == 0 || strcmp(seq, "A-j") == 0 ||
        strcmp(seq, "M-j") == 0) {
      (void)host_edit_key_send(h, seq, "new line", "key");
      return 1;
    }
    if (strcmp(seq, "/") == 0) {
      (void)host_edit_key_send(h, seq, "insert /", "key");
      return 1;
    }
    if (strcmp(seq, "}") == 0) {
      (void)host_edit_key_send(h, seq, "self insert and indent", "key");
      return 1;
    }
  }
  if (strcmp(seq, "Tab") == 0)
    cmd = "indent region";
  else if (strcmp(seq, "C-x Tab") == 0)
    cmd = "indent rigidly";
  else if (strcmp(seq, "C-c ;") == 0)
    cmd = "comment region";
  else if (strcmp(seq, "A-z") == 0 || strcmp(seq, "M-z") == 0)
    cmd = "trim";
  if (cmd) {
    (void)host_edit_send(h, cmd, NULL, "key", seq);
    return 1;
  }
  if (strcmp(seq, "A-c") == 0 || strcmp(seq, "M-c") == 0)
    key_command = "capitalize word";
  else if (strcmp(seq, "A-l") == 0 || strcmp(seq, "M-l") == 0)
    key_command = "lowercase word";
  else if (strcmp(seq, "A-u") == 0 || strcmp(seq, "M-u") == 0)
    key_command = "uppercase word";
  else if (strcmp(seq, "A-t") == 0 || strcmp(seq, "M-t") == 0)
    key_command = "transpose words";
  else if (strcmp(seq, "C-x t") == 0)
    key_command = "transpose chars";
  else if (strcmp(seq, "C-x o") == 0)
    key_command = "open line";
  else if (strcmp(seq, "A-=") == 0 || strcmp(seq, "M-=") == 0)
    key_command = "count region";
  else if (strcmp(seq, "C-A-a") == 0)
    key_command = "top level start";
  else if (strcmp(seq, "C-A-e") == 0)
    key_command = "top level end";
  else if (strcmp(seq, "A-/") == 0)
    key_command = "complete";
  if (!key_command)
    return 0;
  (void)host_edit_key_send(h, seq, key_command, "key");
  return 1;
}


int host_clipboard_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!split_script_word(&c, action, sizeof(action)))
    return 0;
  c = trim_script_rest(c);
  if (strcmp(action, "set") == 0 || strcmp(action, "write") == 0) {
    char text[16000];
    size_t len;
    int wl;

    unescape_script_text(c, text, sizeof(text));
    len = strlen(text);
    if (!host_clipboard_store(h, text, len, 0)) {
      printf("info clipboard action=set source=script ok=0 reason=too_large "
             "bytes=%zu\n",
             len);
      fflush(stdout);
      return 0;
    }
    wl = host_clipboard_publish(h, h->clipboard_text, h->clipboard_len);
    printf("info clipboard action=set source=script ok=1 bytes=%zu "
           "wayland=%d\n",
           len, wl);
    fflush(stdout);
  }
  else if (strcmp(action, "clear") == 0) {
    host_clipboard_free_text(h);
    h->clipboard_owned = 1;
    h->selection_available = 0;
    if (h->selection_offer) {
      destroy_offer(h->selection_offer);
      h->selection_offer = NULL;
    }
    host_clipboard_destroy_source(h);
    printf("info clipboard action=clear source=script ok=1\n");
    fflush(stdout);
  }
  else if (strcmp(action, "read") == 0) {
    char *buf = NULL;
    size_t len = 0;
    const char *mime = "";

    if (h->selection_available && !h->clipboard_published &&
        h->selection_offer) {
      if (host_clipboard_read_selection(h, &buf, &len, &mime)) {
        if (host_clipboard_store(h, buf, len, 0)) {
          printf("info clipboard action=read source=script ok=1 "
                 "origin=wayland bytes=%zu\n",
                 len);
          fflush(stdout);
          free(buf);
          return 1;
        }
        free(buf);
      }
    }
    if (h->clipboard_text && h->clipboard_len) {
      printf("info clipboard action=read source=script ok=1 origin=internal "
             "bytes=%zu\n",
             h->clipboard_len);
      fflush(stdout);
      return 1;
    }
    printf("info clipboard action=read source=script ok=0 reason=empty\n");
    fflush(stdout);
  }
  else if (strcmp(action, "status") == 0) {
    printf("info clipboard action=status source=script bytes=%zu owned=%d "
           "selection=%d offer=%d published=%d data_device=%d seat=%d "
           "focused=%d\n",
           h->clipboard_len, h->clipboard_owned, h->selection_available,
           h->selection_offer != NULL, h->clipboard_published,
           h->data_device != NULL, h->seat != NULL, h->keyboard_focused);
    fflush(stdout);
  }
  else if (strcmp(action, "paste") == 0) {
    int r = host_clipboard_action(h, "paste", "script", NULL);

    if (r < 0)
      return 0;
  }
  else
    return 0;
  return 1;
}


void host_clipboard_cleanup(Host *h) {
  if (!h)
    return;
  host_clipboard_destroy_source(h);
  if (h->selection_offer) {
    destroy_offer(h->selection_offer);
    h->selection_offer = NULL;
  }
  host_clipboard_free_text(h);
}
