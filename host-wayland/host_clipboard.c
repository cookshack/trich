/* Clipboard/primary selection and editable clipboard/kill-ring bridge.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"



/* ---------- clipboard / primary selection (non-blocking setup) ---------- */

/* Shared MIME note/selection helpers for wl_data_offer and
 * zwp_primary_selection_offer_v1 objects plus scripted test offers. */
static void host_offer_note_mime(int *plain, int *utf8, int *utf8str,
                                 const char *mime_type) {
  const char *m = mime_type ? mime_type : "";

  if (!m[0])
    return;
  if (strcasecmp(m, "text/plain;charset=utf-8") == 0 ||
      strcasecmp(m, "text/plain;charset=UTF-8") == 0) {
    if (utf8)
      *utf8 = 1;
  }
  else if (strcmp(m, "UTF8_STRING") == 0) {
    if (utf8str)
      *utf8str = 1;
  }
  else if (strcasecmp(m, "text/plain") == 0) {
    if (plain)
      *plain = 1;
  }
}

static const char *host_offer_text_mime_flags(int plain, int utf8,
                                              int utf8str) {
  if (utf8)
    return "text/plain;charset=utf-8";
  if (utf8str)
    return "UTF8_STRING";
  if (plain)
    return "text/plain";
  return NULL;
}

/* Shared bounded pipe writer for outgoing clipboard/PRIMARY sources. Polling
 * briefly on EAGAIN keeps a slow requester from spinning while never storing
 * or logging the transferred text. */
static size_t host_source_write_fd(int fd, const char *text, size_t len) {
  size_t off = 0;

  if (fd < 0 || !text)
    return 0;
  while (off < len) {
    ssize_t n = write(fd, text + off, len - off);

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
    if (n == 0)
      break;
    off += (size_t)n;
  }
  return off;
}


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
  if (o)
    host_offer_note_mime(&o->has_text_plain, &o->has_text_plain_utf8,
                         &o->has_utf8_string, m);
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
  size_t off;

  (void)source;
  off = host_source_write_fd(fd, s, len);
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


/* ---------- PRIMARY selection protocol source/offer lifecycle ---------- */

/* Strict bounded UTF-8 text check (no NUL, no overlong/surrogate/out-of-range
 * sequences). Shared by buffer middle-paste and source selection validation. */
int host_text_utf8_valid(const char *s, size_t len) {
  const unsigned char *p = (const unsigned char *)(s ? s : "");
  size_t i = 0;

  while (i < len) {
    unsigned char c = p[i];
    size_t need;
    uint32_t cp;

    if (c == 0)
      return 0;
    if (c < 0x80) {
      i++;
      continue;
    }
    if (c >= 0xc2 && c <= 0xdf) {
      need = 1;
      cp = (uint32_t)(c & 0x1f);
    }
    else if (c >= 0xe0 && c <= 0xef) {
      need = 2;
      cp = (uint32_t)(c & 0x0f);
    }
    else if (c >= 0xf0 && c <= 0xf4) {
      need = 3;
      cp = (uint32_t)(c & 0x07);
    }
    else
      return 0;
    if (i + need >= len)
      return 0;
    {
      size_t j;

      for (j = 1; j <= need; j++) {
        unsigned char cc = p[i + j];

        if ((cc & 0xc0) != 0x80)
          return 0;
        cp = (cp << 6) | (uint32_t)(cc & 0x3f);
      }
    }
    if ((need == 2 && (cp < 0x800 || (cp >= 0xd800 && cp <= 0xdfff))) ||
        (need == 3 && (cp < 0x10000 || cp > 0x10ffff)))
      return 0;
    i += need + 1;
  }
  return 1;
}

static void primary_own_clear(Host *h) {
  if (!h)
    return;
  free(h->primary_own_text);
  h->primary_own_text = NULL;
  h->primary_own_len = 0;
  h->primary_own_valid = 0;
}

static int primary_own_store(Host *h, const char *text, size_t len) {
  char *copy;

  if (!h)
    return 0;
  if (len == 0 || !text) {
    primary_own_clear(h);
    return 0;
  }
  if (len > HOST_CLIPBOARD_MAX_BYTES)
    len = HOST_CLIPBOARD_MAX_BYTES;
  copy = malloc(len + 1);
  if (!copy)
    return 0;
  memcpy(copy, text, len);
  copy[len] = '\0';
  free(h->primary_own_text);
  h->primary_own_text = copy;
  h->primary_own_len = len;
  h->primary_own_valid = 1;
  return 1;
}

static void primary_destroy_offer(PrimaryOffer *o) {
  if (!o)
    return;
  if (o->offer)
    zwp_primary_selection_offer_v1_destroy(o->offer);
  free(o);
}

static void primary_destroy_source(Host *h) {
  if (!h)
    return;
  if (h->primary_sel_source) {
    zwp_primary_selection_source_v1_destroy(h->primary_sel_source);
    h->primary_sel_source = NULL;
  }
  if (h->primary_sel_state) {
    free(h->primary_sel_state->text);
    h->primary_sel_state->text = NULL;
    free(h->primary_sel_state);
    h->primary_sel_state = NULL;
  }
  h->primary_sel_published = 0;
}

static void primary_offer_offer(void *data,
                                struct zwp_primary_selection_offer_v1 *offer,
                                const char *mime_type) {
  PrimaryOffer *o = data;
  const char *m = mime_type ? mime_type : "";

  (void)offer;
  if (o)
    host_offer_note_mime(&o->has_text_plain, &o->has_text_plain_utf8,
                         &o->has_utf8_string, m);
  printf("info primary_mime=%s\n", mime_type ? mime_type : "(none)");
  fflush(stdout);
}

static const struct zwp_primary_selection_offer_v1_listener
    primary_offer_listener = {
  .offer = primary_offer_offer,
};

static void primary_device_data_offer(
    void *data, struct zwp_primary_selection_device_v1 *device,
    struct zwp_primary_selection_offer_v1 *id) {
  Host *h = data;
  PrimaryOffer *o;

  (void)device;
  if (h->primary_sel_pending_offer)
    primary_destroy_offer(h->primary_sel_pending_offer);
  o = calloc(1, sizeof(*o));
  if (!o) {
    zwp_primary_selection_offer_v1_destroy(id);
    return;
  }
  o->host = h;
  o->offer = id;
  zwp_primary_selection_offer_v1_add_listener(id, &primary_offer_listener,
                                              o);
  h->primary_sel_pending_offer = o;
}

static void primary_device_selection(
    void *data, struct zwp_primary_selection_device_v1 *device,
    struct zwp_primary_selection_offer_v1 *id) {
  Host *h = data;

  (void)device;
  if (h->primary_sel_offer) {
    primary_destroy_offer(h->primary_sel_offer);
    h->primary_sel_offer = NULL;
  }
  if (!id) {
    printf("info primary_selection=cleared\n");
    fflush(stdout);
    return;
  }
  if (h->primary_sel_pending_offer &&
      h->primary_sel_pending_offer->offer == id) {
    h->primary_sel_offer = h->primary_sel_pending_offer;
    h->primary_sel_pending_offer = NULL;
  }
  printf("info primary_selection=available\n");
  fflush(stdout);
}

const struct zwp_primary_selection_device_v1_listener
    primary_device_listener = {
  .data_offer = primary_device_data_offer,
  .selection = primary_device_selection,
};

static void primary_source_send(void *data,
                                struct zwp_primary_selection_source_v1 *source,
                                const char *mime_type, int32_t fd) {
  PrimarySource *ps = data;
  size_t off = 0;

  (void)source;
  if (ps && ps->text)
    off = host_source_write_fd(fd, ps->text, ps->len);
  close(fd);
  printf("info primary_send mime=%s bytes=%zu\n",
         mime_type ? mime_type : "(none)", off);
  fflush(stdout);
}

static void primary_source_cancelled(
    void *data, struct zwp_primary_selection_source_v1 *source) {
  PrimarySource *ps = data;
  Host *h = ps ? ps->host : NULL;

  if (h && h->primary_sel_source == source) {
    h->primary_sel_source = NULL;
    h->primary_sel_state = NULL;
    h->primary_sel_published = 0;
    primary_own_clear(h);
  }
  if (ps) {
    free(ps->text);
    free(ps);
  }
  zwp_primary_selection_source_v1_destroy(source);
  printf("info primary_source_cancelled\n");
  fflush(stdout);
}

static const struct zwp_primary_selection_source_v1_listener
    primary_source_listener = {
  .send = primary_source_send,
  .cancelled = primary_source_cancelled,
};

/* Install/refresh the PRIMARY source. When the compositor lacks
 * zwp_primary_selection_device_manager_v1 this keeps the bounded own-selection
 * cache for same-process middle paste and (only for explicit --primary-text)
 * preserves the legacy wl_data_source fallback; wire publication is no-op. */
static int host_primary_publish_text(Host *h, const char *text, size_t len,
                                     const char *source) {
  uint32_t serial;

  if (!h || !text || len == 0)
    return 0;
  if (len > HOST_CLIPBOARD_MAX_BYTES)
    len = HOST_CLIPBOARD_MAX_BYTES;
  serial = h->last_input_serial ? h->last_input_serial
                                : h->keyboard_enter_serial;
  if (h->primary_sel_manager && h->primary_sel_device) {
    struct zwp_primary_selection_source_v1 *src;
    PrimarySource *state;
    char *copy;
    int ok = 0;

    src = zwp_primary_selection_device_manager_v1_create_source(
        h->primary_sel_manager);
    state = calloc(1, sizeof(*state));
    copy = malloc(len + 1);
    if (src && state && copy) {
      memcpy(copy, text, len);
      copy[len] = '\0';
      state->host = h;
      state->text = copy;
      state->len = len;
      zwp_primary_selection_source_v1_add_listener(src,
                                                   &primary_source_listener,
                                                   state);
      zwp_primary_selection_source_v1_offer(src,
                                            "text/plain;charset=utf-8");
      zwp_primary_selection_source_v1_offer(src, "UTF8_STRING");
      zwp_primary_selection_source_v1_offer(src, "text/plain");
      primary_destroy_source(h);
      h->primary_sel_source = src;
      h->primary_sel_state = state;
      h->primary_sel_serial = serial;
      zwp_primary_selection_device_v1_set_selection(h->primary_sel_device,
                                                     src, serial);
      h->primary_sel_published = 1;
      primary_own_store(h, text, len);
      if (h->display)
        (void)wl_display_flush(h->display);
      printf("info primary_published=1 focused=1\n");
      printf("info primary action=publish source=%s transport=wayland ok=1 "
             "bytes=%zu mime=text/plain;charset=utf-8 serial=%u\n",
             source ? source : "selection", len, serial);
      fflush(stdout);
      ok = 1;
    }
    else {
      if (src)
        zwp_primary_selection_source_v1_destroy(src);
      free(copy);
      free(state);
      printf("info primary action=publish source=%s transport=wayland ok=0 "
             "reason=alloc_failed bytes=%zu no_wire=1\n",
             source ? source : "selection", len);
      fflush(stdout);
    }
    return ok;
  }
  primary_own_store(h, text, len);
  if (strcmp(source ? source : "", "flag") == 0 && h->opt.primary_text &&
      h->data_device) {
    ensure_primary_source(h);
    if (h->primary_source) {
      wl_data_device_set_selection(h->data_device, h->primary_source, serial);
      h->primary_published = 1;
      printf("info primary_published=1 focused=1\n");
      printf("info primary action=publish source=flag "
             "transport=legacy-data-device-fallback ok=1 bytes=%zu serial=%u\n",
             len, serial);
      fflush(stdout);
      return 1;
    }
  }
  printf("info primary action=publish source=%s ok=0 reason=%s "
         "fallback=internal bytes=%zu no_wire=1\n",
         source ? source : "selection",
         h->primary_sel_manager ? "no_primary_device" : "no_primary_protocol",
         len);
  fflush(stdout);
  return 0;
}

/* Best-effort windowed view_schema 2 selection reconstruction: full
 * buffer.text is intentionally not shipped, so animate only when both
 * endpoints fall inside the active entry's untruncated window lines anchored
 * at the known point offset. */
static int host_primary_windowed_selection_text(
    Host *h, const ServiceViewEntry *e, int mark, int point, char **out,
    size_t *outlen, int *truncated) {
  long long *starts = NULL;
  char *joined = NULL;
  size_t joined_len = 0;
  size_t joined_cap = 1;
  int idx;
  int i;
  int byte_col = 0;
  long long point_start;
  long long win_start;
  long long win_end;
  size_t lo;
  size_t hi;
  size_t len;
  char *copy;

  (void)h;
  if (!e || !e->has_window || e->window_truncated || e->n_lines <= 0 ||
      !e->lines || e->window_line_count <= 0)
    return 0;
  idx = e->point_line - e->window_start_line;
  if (idx < 0 || idx >= e->n_lines || !e->lines[idx])
    return 0;
  {
    const unsigned char *p = (const unsigned char *)e->lines[idx];
    size_t plen = strlen(e->lines[idx]);
    int col = e->point_col > 0 ? e->point_col : 0;
    size_t pos = 0;

    while (col > 0 && pos < plen) {
      size_t step = 1;

      if ((p[pos] & 0xe0) == 0xc0)
        step = 2;
      else if ((p[pos] & 0xf0) == 0xe0)
        step = 3;
      else if ((p[pos] & 0xf8) == 0xf0)
        step = 4;
      if (pos + step > plen)
        step = 1;
      pos += step;
      col--;
    }
    if (col > 0 || pos > (size_t)e->point_offset)
      return 0;
    byte_col = (int)pos;
  }
  starts = calloc((size_t)e->n_lines, sizeof(*starts));
  if (!starts)
    return 0;
  point_start = (long long)e->point_offset - byte_col;
  if (point_start < 0) {
    free(starts);
    return 0;
  }
  starts[idx] = point_start;
  for (i = idx - 1; i >= 0; i--) {
    size_t len_i = e->lines[i] ? strlen(e->lines[i]) : 0;

    starts[i] = starts[i + 1] - (long long)len_i - 1;
    if (starts[i] < 0) {
      free(starts);
      return 0;
    }
  }
  for (i = idx + 1; i < e->n_lines; i++) {
    size_t len_prev = e->lines[i - 1] ? strlen(e->lines[i - 1]) : 0;
    int prev_line = e->window_start_line + i - 1;

    starts[i] = starts[i - 1] + (long long)len_prev +
                (prev_line < e->window_line_count - 1 ? 1 : 0);
  }
  win_start = starts[0];
  win_end = starts[e->n_lines - 1] +
            (long long)(e->lines[e->n_lines - 1]
                            ? strlen(e->lines[e->n_lines - 1]) : 0) +
            ((e->window_start_line + e->n_lines - 1 <
              e->window_line_count - 1) ? 1 : 0);
  if (mark < 0)
    mark = 0;
  if (point < 0)
    point = 0;
  lo = (size_t)(mark < point ? mark : point);
  hi = (size_t)(mark < point ? point : mark);
  if (hi <= lo || (long long)lo < win_start || (long long)hi > win_end) {
    free(starts);
    return 0;
  }
  for (i = 0; i < e->n_lines; i++) {
    size_t len_i = e->lines[i] ? strlen(e->lines[i]) : 0;
    int has_nl = (e->window_start_line + i < e->window_line_count - 1);

    joined_cap += len_i + (has_nl ? 1 : 0);
  }
  joined = malloc(joined_cap);
  if (!joined) {
    free(starts);
    return 0;
  }
  for (i = 0; i < e->n_lines; i++) {
    size_t len_i = e->lines[i] ? strlen(e->lines[i]) : 0;
    int has_nl = (e->window_start_line + i < e->window_line_count - 1);

    if (len_i > 0) {
      memcpy(joined + joined_len, e->lines[i], len_i);
      joined_len += len_i;
    }
    if (has_nl)
      joined[joined_len++] = '\n';
  }
  joined[joined_len] = '\0';
  free(starts);
  lo -= (size_t)win_start;
  hi -= (size_t)win_start;
  if (hi > joined_len || hi <= lo) {
    free(joined);
    return 0;
  }
  len = hi - lo;
  if (len > HOST_CLIPBOARD_MAX_BYTES) {
    len = HOST_CLIPBOARD_MAX_BYTES;
    while (len > 0 && (((unsigned char)joined[lo + len]) & 0xc0) == 0x80)
      len--;
    if (len == 0) {
      free(joined);
      return 0;
    }
    if (truncated)
      *truncated = 1;
  }
  if (!host_text_utf8_valid(joined + lo, len)) {
    free(joined);
    return 0;
  }
  copy = malloc(len + 1);
  if (!copy) {
    free(joined);
    return 0;
  }
  memcpy(copy, joined + lo, len);
  copy[len] = '\0';
  free(joined);
  if (out)
    *out = copy;
  else
    free(copy);
  if (outlen)
    *outlen = len;
  return 1;
}

/* Extract bounded selected text from the focused editable core/service view.
 * Active selections only (mark_active && mark != point); bounded to
 * HOST_CLIPBOARD_MAX_BYTES on a UTF-8 boundary. */
int host_primary_selection_text(Host *h, char **out, size_t *outlen,
                                int *truncated) {
  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (truncated)
    *truncated = 0;
  if (!h)
    return 0;
  if (host_visual_active(h)) {
    if (host_visual_selection_text(h, out, outlen, truncated, NULL))
      return 1;
    return 0;
  }
  if (h->core) {
    const char *text;
    size_t total;
    size_t mark;
    size_t point;
    size_t lo;
    size_t hi;
    size_t len;
    char *copy;

    if (!slice_has_mark(h->core) || !slice_mark_active(h->core))
      return 0;
    text = slice_current_text(h->core);
    if (!text)
      return 0;
    total = strlen(text);
    mark = slice_mark(h->core);
    point = slice_point(h->core);
    if (mark > total)
      mark = total;
    if (point > total)
      point = total;
    lo = mark < point ? mark : point;
    hi = mark < point ? point : mark;
    if (hi <= lo)
      return 0;
    len = hi - lo;
    if (len > HOST_CLIPBOARD_MAX_BYTES) {
      len = HOST_CLIPBOARD_MAX_BYTES;
      while (len > 0 && (((unsigned char)text[lo + len]) & 0xc0) == 0x80)
        len--;
      if (len == 0)
        return 0;
      if (truncated)
        *truncated = 1;
    }
    if (!host_text_utf8_valid(text + lo, len))
      return 0;
    copy = malloc(len + 1);
    if (!copy)
      return 0;
    memcpy(copy, text + lo, len);
    copy[len] = '\0';
    if (out)
      *out = copy;
    else
      free(copy);
    if (outlen)
      *outlen = len;
    return 1;
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *e = service_active_entry(v);
    const char *text = NULL;
    size_t total;
    int has_mark = 0;
    int mark_active = 0;
    int mark = 0;
    int point = 0;
    size_t lo;
    size_t hi;
    size_t len;
    char *copy;

    if (!v || !e || !host_entry_is_text_editable(e))
      return 0;
    if (e->has_mark) {
      has_mark = 1;
      mark_active = e->mark_active;
      mark = e->mark;
    }
    else {
      has_mark = v->has_mark;
      mark_active = v->mark_active;
      mark = v->mark;
    }
    point = e->has_point_offset ? e->point_offset
                                : (v->has_point_offset ? v->point : 0);
    if (!has_mark || !mark_active || mark == point)
      return 0;
    if (e->has_buffer_text && e->text)
      text = e->text;
    else if (v->has_buffer_text && v->buffer_text &&
             (!v->active_view || (e->id && strcmp(v->active_view, e->id) == 0)))
      text = v->buffer_text;
    if (!text)
      return host_primary_windowed_selection_text(h, e, mark, point, out,
                                                  outlen, truncated);
    total = strlen(text);
    if (mark < 0)
      mark = 0;
    if (point < 0)
      point = 0;
    if ((size_t)mark > total)
      mark = (int)total;
    if ((size_t)point > total)
      point = (int)total;
    lo = (size_t)(mark < point ? mark : point);
    hi = (size_t)(mark < point ? point : mark);
    if (hi <= lo)
      return 0;
    len = hi - lo;
    if (len > HOST_CLIPBOARD_MAX_BYTES) {
      len = HOST_CLIPBOARD_MAX_BYTES;
      while (len > 0 && (((unsigned char)text[lo + len]) & 0xc0) == 0x80)
        len--;
      if (len == 0)
        return 0;
      if (truncated)
        *truncated = 1;
    }
    if (!host_text_utf8_valid(text + lo, len))
      return 0;
    copy = malloc(len + 1);
    if (!copy)
      return 0;
    memcpy(copy, text + lo, len);
    copy[len] = '\0';
    if (out)
      *out = copy;
    else
      free(copy);
    if (outlen)
      *outlen = len;
    return 1;
  }
  return 0;
}

int host_primary_sync(Host *h, const char *source) {
  char *sel = NULL;
  size_t len = 0;
  const char *text = NULL;
  const char *text_source = "selection";
  int truncated = 0;
  int ok = 0;

  if (!h)
    return 0;
  if (h->sel_drag_active || h->visual_sel.dragging) {
    h->primary_sel_sync_pending = 1;
    return 0;
  }
  if (!h->keyboard_focused)
    return 0;
  if (h->opt.primary_text && h->opt.primary_text[0]) {
    text = h->opt.primary_text;
    len = strlen(text);
    text_source = "flag";
  }
  else {
    if (!host_primary_selection_text(h, &sel, &len, &truncated)) {
      h->primary_pub_sig_valid = 0;
      return 0;
    }
    text = sel;
  }
  if (!text || len == 0) {
    h->primary_pub_sig_valid = 0;
    free(sel);
    return 0;
  }
  if (len > HOST_CLIPBOARD_MAX_BYTES) {
    len = HOST_CLIPBOARD_MAX_BYTES;
    while (len > 0 && (((unsigned char)text[len]) & 0xc0) == 0x80)
      len--;
    truncated = 1;
  }
  if (!host_text_utf8_valid(text, len)) {
    printf("info primary action=publish source=%s ok=0 reason=invalid_utf8 "
           "no_wire=1 bytes=%zu\n",
           source ? source : "selection", len);
    fflush(stdout);
    free(sel);
    return 0;
  }
  {
    uint64_t sig = 1469598103934665603ULL;
    size_t i;

    for (i = 0; i < len; i++) {
      sig ^= (unsigned char)text[i];
      sig *= 1099511628211ULL;
    }
    sig ^= (uint64_t)(strcmp(text_source, "flag") == 0 ? 0x9e3779b9U : 0U);
    if (h->primary_pub_sig_valid && h->primary_pub_sig == sig) {
      free(sel);
      return 0;
    }
    h->primary_pub_sig = sig;
    h->primary_pub_sig_valid = 1;
  }
  ok = host_primary_publish_text(h, text, len, text_source);
  if (sel)
    free(sel);
  if (truncated && ok)
    printf("info primary action=publish truncated=1 bytes=%zu\n", len);
  return ok;
}

void host_primary_on_focus(Host *h, uint32_t serial, const char *source) {
  if (!h)
    return;
  if (serial) {
    h->keyboard_enter_serial = serial;
    h->last_input_serial = serial;
  }
  if (!h->keyboard_enter_serial)
    h->keyboard_enter_serial = h->last_input_serial;
  printf("info primary action=focus source=%s serial=%u\n",
         source ? source : "focus", h->keyboard_enter_serial);
  fflush(stdout);
  (void)host_primary_sync(h, source ? source : "focus");
}

static void host_primary_clear_selection(Host *h, uint32_t serial,
                                          const char *source) {
  if (h->primary_sel_published && h->primary_sel_device) {
    zwp_primary_selection_device_v1_set_selection(h->primary_sel_device, NULL,
                                                   serial);
    h->primary_sel_published = 0;
    if (h->display)
      (void)wl_display_flush(h->display);
    printf("info primary_published=0 focused=0\n");
    printf("info primary action=clear source=%s transport=wayland serial=%u\n",
           source ? source : "unfocus", serial);
    fflush(stdout);
  }
  if (h->primary_published && h->data_device) {
    wl_data_device_set_selection(h->data_device, NULL, serial);
    h->primary_published = 0;
    printf("info primary_published=0 focused=0\n");
    printf("info primary action=clear source=%s transport=legacy-fallback "
           "serial=%u\n", source ? source : "unfocus", serial);
    fflush(stdout);
  }
  primary_own_clear(h);
  h->primary_sel_sync_pending = 0;
  h->primary_pub_sig_valid = 0;
}

void host_primary_on_unfocus(Host *h, uint32_t serial, const char *source) {
  if (!h)
    return;
  /* PRIMARY remains owned while another window has keyboard focus: the
   * compositor asks the owner for text when the user middle-clicks in another
   * app, so clearing here would break cross-app middle-click paste. Only tear
   * the selection down during host cleanup; a compositor cancel or a new
   * selection replaces it while unfocused. */
  if (source && strcmp(source, "cleanup") == 0) {
    host_primary_clear_selection(h, serial, source);
    printf("info primary action=unfocus source=%s\n", source);
    fflush(stdout);
    return;
  }
  h->primary_sel_sync_pending = 0;
  printf("info primary action=unfocus source=%s focused=0 published=%d own=%d\n",
         source ? source : "unfocus",
         h->primary_sel_published || h->primary_published,
         h->primary_own_valid);
  fflush(stdout);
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
  if (cs && cs->text)
    off = host_source_write_fd(fd, cs->text, cs->len);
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


typedef void (*HostOfferReceiveFn)(void *ctx, const char *mime, int32_t fd);

/* Shared bounded non-blocking pipe read for wl_data_offer and PRIMARY offers.
 * Never dispatches the display fd; polls only the transfer pipe with a short
 * deadline and caps bytes at HOST_CLIPBOARD_MAX_BYTES. */
static int host_read_text_offer_pipe(Host *h, int plain, int utf8, int utf8str,
                                     HostOfferReceiveFn receive, void *ctx,
                                     char **out, size_t *outlen,
                                     const char **mime_out,
                                     const char **reason_out) {
  const char *mime;
  char *buf;
  size_t len = 0;
  int fds[2];
  int eof = 0;
  int too_large = 0;
  double deadline;
  const char *reason = "empty";

  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (mime_out)
    *mime_out = "";
  if (reason_out)
    *reason_out = "";
  mime = host_offer_text_mime_flags(plain, utf8, utf8str);
  if (!mime) {
    if (reason_out)
      *reason_out = "no_text_mime";
    return 0;
  }
  if (pipe(fds) != 0) {
    if (reason_out)
      *reason_out = "pipe_failed";
    return 0;
  }
  receive(ctx, mime, fds[1]);
  close(fds[1]);
  if (h && h->display)
    (void)wl_display_flush(h->display);
  buf = malloc(HOST_CLIPBOARD_MAX_BYTES + 1);
  if (!buf) {
    close(fds[0]);
    if (reason_out)
      *reason_out = "alloc_failed";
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
    free(buf);
    if (reason_out)
      *reason_out = too_large ? "too_large" : "empty";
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
  (void)reason;
  return 1;
}

static void host_data_offer_receive(void *ctx, const char *mime, int32_t fd) {
  DataOffer *o = ctx;

  if (o && o->offer)
    wl_data_offer_receive(o->offer, mime, fd);
}

static void host_primary_offer_receive(void *ctx, const char *mime,
                                       int32_t fd) {
  PrimaryOffer *o = ctx;

  if (o && o->offer)
    zwp_primary_selection_offer_v1_receive(o->offer, mime, fd);
}

/* Read one text/plain selection offer into a bounded heap buffer. The pipe
 * read is bounded and does not dispatch the display fd, so a selection owned
 * by this process can never block/deadlock the event loop. */
static int host_clipboard_read_selection(Host *h, char **out, size_t *outlen,
                                         const char **mime_out) {
  const char *reason = "";
  int ok;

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
  ok = host_read_text_offer_pipe(
      h, h->selection_offer->has_text_plain,
      h->selection_offer->has_text_plain_utf8,
      h->selection_offer->has_utf8_string, host_data_offer_receive,
      h->selection_offer, out, outlen, mime_out, &reason);
  if (!ok) {
    printf("info clipboard action=read source=wayland ok=0 reason=%s\n",
           reason ? reason : "read_failed");
    fflush(stdout);
    return 0;
  }
  printf("info clipboard action=read source=wayland ok=1 bytes=%zu mime=%s\n",
         outlen ? *outlen : 0, mime_out ? *mime_out : "");
  fflush(stdout);
  return 1;
}

/* Bounded PRIMARY selection read with precedence: scripted test offer (only
 * via host script hook), own focused selection cache, real Wayland offer.
 * Missing/empty/oversized returns 0; callers validate UTF-8 before mutation. */
int host_clipboard_primary_read(Host *h, char **out, size_t *outlen,
                                const char **origin, const char **mime) {
  const char *reason = "";
  const char *mime_sel = "";
  char *copy = NULL;
  size_t len = 0;
  int ok = 0;

  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (origin)
    *origin = "none";
  if (mime)
    *mime = "";
  if (!h)
    return 0;
  if (h->primary_fake_valid) {
    const char *fm = host_offer_text_mime_flags(
        h->primary_fake_has_text_plain,
        h->primary_fake_has_text_plain_utf8,
        h->primary_fake_has_utf8_string);

    if (!fm) {
      printf("info primary action=read source=script ok=0 "
             "reason=no_text_mime\n");
      fflush(stdout);
      return 0;
    }
    if (h->primary_fake_len == 0) {
      printf("info primary action=read source=script ok=0 reason=empty\n");
      fflush(stdout);
      return 0;
    }
    if (h->primary_fake_len > HOST_CLIPBOARD_MAX_BYTES) {
      printf("info primary action=read source=script ok=0 reason=too_large "
             "bytes=%zu limit=%u\n",
             h->primary_fake_len, HOST_CLIPBOARD_MAX_BYTES);
      fflush(stdout);
      return 0;
    }
    len = h->primary_fake_len;
    copy = malloc(len + 1);
    if (!copy) {
      printf("info primary action=read source=script ok=0 "
             "reason=alloc_failed\n");
      fflush(stdout);
      return 0;
    }
    memcpy(copy, h->primary_fake_text ? h->primary_fake_text : "", len);
    copy[len] = '\0';
    mime_sel = fm;
    printf("info primary action=read source=script ok=1 bytes=%zu mime=%s "
           "valid_utf8=%d\n",
           len, mime_sel, host_text_utf8_valid(copy, len));
    fflush(stdout);
    if (out)
      *out = copy;
    else
      free(copy);
    if (outlen)
      *outlen = len;
    if (origin)
      *origin = "script";
    if (mime)
      *mime = mime_sel;
    return 1;
  }
  if (h->primary_own_valid && h->primary_own_text && h->primary_own_len > 0) {
    len = h->primary_own_len;
    copy = malloc(len + 1);
    if (!copy)
      return 0;
    memcpy(copy, h->primary_own_text, len);
    copy[len] = '\0';
    printf("info primary action=read source=own ok=1 bytes=%zu "
           "mime=text/plain;charset=utf-8\n",
           len);
    fflush(stdout);
    if (out)
      *out = copy;
    else
      free(copy);
    if (outlen)
      *outlen = len;
    if (origin)
      *origin = "own";
    if (mime)
      *mime = "text/plain;charset=utf-8";
    return 1;
  }
  if (!h->primary_sel_manager) {
    printf("info primary action=read source=none ok=0 "
           "reason=no_primary_protocol fallback=none\n");
    fflush(stdout);
    return 0;
  }
  if (!h->primary_sel_device || !h->primary_sel_offer ||
      !h->primary_sel_offer->offer) {
    printf("info primary action=read source=wayland ok=0 "
           "reason=no_selection\n");
    fflush(stdout);
    return 0;
  }
  ok = host_read_text_offer_pipe(
      h, h->primary_sel_offer->has_text_plain,
      h->primary_sel_offer->has_text_plain_utf8,
      h->primary_sel_offer->has_utf8_string, host_primary_offer_receive,
      h->primary_sel_offer, &copy, &len, &mime_sel, &reason);
  if (!ok) {
    printf("info primary action=read source=wayland ok=0 reason=%s\n",
           reason ? reason : "read_failed");
    fflush(stdout);
    return 0;
  }
  printf("info primary action=read source=wayland ok=1 bytes=%zu mime=%s "
         "valid_utf8=%d\n",
         len, mime_sel ? mime_sel : "",
         host_text_utf8_valid(copy ? copy : "", len));
  fflush(stdout);
  if (out)
    *out = copy;
  else
    free(copy);
  if (outlen)
    *outlen = len;
  if (origin)
    *origin = "wayland";
  if (mime)
    *mime = mime_sel ? mime_sel : "";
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


/* Apply one bounded yank-text insert at the current point through the normal
 * service apply or core slice yank-text path: one edit/undo, normal mark
 * semantics (persistent mark at insert start, inactive), redraw/publish. Logs
 * only source/target/status counts, never the inserted text. */
int host_clipboard_insert_yank_text(Host *h, const char *text, size_t len,
                                    const char *source, const char *target) {
  int ok = 0;

  if (!h || !text || len == 0)
    return 0;
  if (!host_text_utf8_valid(text, len))
    return -1;
  if (len > HOST_CLIPBOARD_MAX_BYTES)
    return -1;
  if (h->svc) {
    int sent = host_send_clipboard_yank_text(h, text, len);

    ok = sent && service_client_last_ok(h->svc);
    printf("info clipboard action=insert source=%s target=%s ok=%d bytes=%zu\n",
           source ? source : "pointer", target ? target : "buffer",
           ok ? 1 : 0, len);
    fflush(stdout);
    if (ok)
      h->redraw_needed = 1;
    return ok ? 1 : -1;
  }
  if (h->core) {
    ok = host_apply_command(h, "yank-text", text);
    printf("info clipboard action=insert source=%s target=%s ok=%d bytes=%zu\n",
           source ? source : "pointer", target ? target : "buffer",
           ok ? 1 : 0, len);
    fflush(stdout);
    if (ok)
      h->redraw_needed = 1;
    return ok ? 1 : -1;
  }
  return -1;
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
                                    const char *source, int u) {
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
  if (u > 1)
    snprintf(ev, sizeof(ev), "[\"key\",\"%s\",%d]", esc, u);
  else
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

/* Publish the copied text as the PRIMARY selection too so a following
 * middle-click paste (in this process or another client) sees it. Keeps the
 * bounded own-selection cache even when the compositor has no PRIMARY
 * support, so in-process middle paste still works. */
void host_clipboard_prompt_publish_primary(Host *h, const char *text,
                                           size_t len, const char *source) {
  if (!h || !text || len == 0)
    return;
  (void)host_primary_publish_text(h, text, len,
                                  source ? source : "copy-message");
  fflush(stdout);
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
  if (strcmp(action, "delete-next-word") == 0) {
    int u = h->host_active_universal_arg > 1 ? h->host_active_universal_arg
                                             : h->host_key_universal_arg;

    if (u > 1)
      return host_clipboard_key_event(h, "A-d", "delete-word", source, u);
    return host_clipboard_editor_command(h, "delete next word", "delete-word",
                                         source);
  }
  if (strcmp(action, "delete-previous-word") == 0) {
    int u = h->host_active_universal_arg > 1 ? h->host_active_universal_arg
                                             : h->host_key_universal_arg;

    if (u > 1)
      return host_clipboard_key_event(h, "A-Backspace", "delete-word", source,
                                      u);
    return host_clipboard_editor_command(h, "delete previous word",
                                         "delete-word", source);
  }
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
  if (strcmp(action, "mark-set") == 0) {
    int u = h->host_active_universal_arg > 1 ? h->host_active_universal_arg
                                             : h->host_key_universal_arg;

    if (u == 4)
      return host_clipboard_key_event(h, "C-space", "mark", source, u);
    return host_clipboard_key_command(h, "set-mark", "mark", source);
  }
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
  if (host_visual_active(h) && strcmp(seq, "A-w") == 0) {
    (void)host_visual_copy_clipboard(h, "key", seq);
    return 1;
  }
  if (strcmp(seq, "C-space") == 0 || strcmp(seq, "C-@") == 0)
    action = "mark-toggle";
  else if (strcmp(seq, "A-w") == 0)
    action = "copy";
  else if (strcmp(seq, "C-w") == 0)
    action = "cut";
  else if (strcmp(seq, "C-y") == 0)
    action = "paste";
  else if (strcmp(seq, "A-y") == 0)
    action = "paste-roll";
  else if (strcmp(seq, "C-k") == 0)
    action = "cut-line";
  else if (strcmp(seq, "A-d") == 0 || strcmp(seq, "A-Delete") == 0 ||
           strcmp(seq, "A-Backspace") == 0 || strcmp(seq, "A-BS") == 0) {
    action = "delete-word";
    delete_key = 1;
  }
  if (!action)
    return 0;
  e = host_focused_entry(h);
  if (!host_entry_is_text_editable(e) ||
      (host_entry_is_readonly_output(e) && strcmp(action, "mark-toggle") != 0 &&
       strcmp(action, "copy") != 0)) {
    printf("info clipboard action=%s key=%s source=key ok=0 "
           "reason=not_editable no_mutation=1\n",
           action, seq);
    fflush(stdout);
    return 1;
  }
  if (delete_key)
    r = host_clipboard_key_event(h, seq, action, "key",
                                 h->host_key_universal_arg > 1
                                     ? h->host_key_universal_arg : 1);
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
  if (!host_entry_is_text_editable(e)) {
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
  const char *edit_arg = NULL;
  char ubuf[16];
  int key_u = h ? h->host_key_universal_arg : 1;

  if (!h || !h->svc || !seq || !seq[0])
    return 0;
  if (host_entry_is_markdown(host_focused_entry(h)))
    return 0;
  if (host_entry_is_compare(host_focused_entry(h)))
    return 0;
  if (host_entry_is_readonly_output(host_focused_entry(h)))
    return 0;
  if (host_entry_is_text_editable(host_focused_entry(h))) {
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "RET") == 0 ||
        strcmp(seq, "Return") == 0 || strcmp(seq, "C-m") == 0) {
      (void)host_edit_key_send(h, seq, "new line and indent", "key");
      return 1;
    }
    if (strcmp(seq, "C-j") == 0 || strcmp(seq, "A-j") == 0) {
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
  if (strcmp(seq, "C-x Tab") == 0) {
    int rem = key_u > 1 ? key_u : 1;

    while (rem > 0) {
      int step = rem > 16 ? 16 : rem;

      if (key_u > 1) {
        snprintf(ubuf, sizeof(ubuf), "%d", step);
        (void)host_edit_send(h, "indent rigidly", ubuf, "key", seq);
      }
      else {
        (void)host_edit_send(h, "indent rigidly", NULL, "key", seq);
      }
      rem -= step;
    }
    return 1;
  }
  if (strcmp(seq, "Tab") == 0)
    cmd = "indent region";
  else if (strcmp(seq, "C-c ;") == 0) {
    cmd = "comment region";
    if (key_u == 4)
      edit_arg = "uncomment";
  }
  else if (strcmp(seq, "A-z") == 0)
    cmd = "trim";
  if (cmd) {
    (void)host_edit_send(h, cmd, edit_arg, "key", seq);
    return 1;
  }
  if (strcmp(seq, "A-c") == 0)
    key_command = "capitalize word";
  else if (strcmp(seq, "A-l") == 0)
    key_command = "lowercase word";
  else if (strcmp(seq, "A-u") == 0)
    key_command = "uppercase word";
  else if (strcmp(seq, "A-t") == 0)
    key_command = "transpose words";
  else if (strcmp(seq, "C-x t") == 0)
    key_command = "transpose chars";
  else if (strcmp(seq, "C-x o") == 0)
    key_command = "open line";
  else if (strcmp(seq, "A-=") == 0)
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
  else if (strncmp(action, "primary-", 8) == 0) {
    const char *sub = action + 8;

    if (strcmp(sub, "set") == 0 || strcmp(sub, "empty") == 0) {
      char mimes[256];
      char *mp;
      char text[16000];
      size_t len = 0;
      int plain = 0;
      int utf8 = 0;
      int utf8str = 0;

      if (!split_script_word(&c, mimes, sizeof(mimes)))
        return 0;
      mp = mimes;
      while (mp && *mp) {
        char *comma = strchr(mp, ',');
        char token[64];

        if (comma)
          *comma = '\0';
        snprintf(token, sizeof(token), "%s", mp);
        host_offer_note_mime(&plain, &utf8, &utf8str, token);
        mp = comma ? comma + 1 : NULL;
      }
      if (strcmp(sub, "set") == 0) {
        c = trim_script_rest(c);
        unescape_script_text(c, text, sizeof(text));
        len = strlen(text);
      }
      free(h->primary_fake_text);
      h->primary_fake_text = NULL;
      h->primary_fake_valid = 0;
      if (len > 0) {
        h->primary_fake_text = malloc(len + 1);
        if (!h->primary_fake_text)
          return 0;
        memcpy(h->primary_fake_text, text, len);
        h->primary_fake_text[len] = '\0';
      }
      h->primary_fake_len = len;
      h->primary_fake_has_text_plain = plain;
      h->primary_fake_has_text_plain_utf8 = utf8;
      h->primary_fake_has_utf8_string = utf8str;
      h->primary_fake_valid = 1;
      printf("info primary action=offer source=script ok=1 bytes=%zu "
             "mimes=%.120s\n",
             len, mimes);
      fflush(stdout);
    }
    else if (strcmp(sub, "big") == 0) {
      char tok[32];
      long n;
      char *end = NULL;

      if (!split_script_word(&c, tok, sizeof(tok)))
        return 0;
      n = strtol(tok, &end, 10);
      if (end == tok || *end != '\0' || n < 0 || n > 1048576)
        return 0;
      free(h->primary_fake_text);
      h->primary_fake_text = malloc((size_t)n + 1);
      if (!h->primary_fake_text)
        return 0;
      if (n > 0)
        memset(h->primary_fake_text, 'A', (size_t)n);
      h->primary_fake_text[n] = '\0';
      h->primary_fake_len = (size_t)n;
      h->primary_fake_has_text_plain = 0;
      h->primary_fake_has_text_plain_utf8 = 1;
      h->primary_fake_has_utf8_string = 0;
      h->primary_fake_valid = 1;
      printf("info primary action=offer source=script ok=1 bytes=%ld "
             "mimes=text/plain;charset=utf-8 synthetic=1\n", n);
      fflush(stdout);
    }
    else if (strcmp(sub, "invalid") == 0) {
      static const unsigned char bad[3] = { 'A', 0xff, 'B' };

      free(h->primary_fake_text);
      h->primary_fake_text = malloc(sizeof(bad) + 1);
      if (!h->primary_fake_text)
        return 0;
      memcpy(h->primary_fake_text, bad, sizeof(bad));
      h->primary_fake_text[sizeof(bad)] = '\0';
      h->primary_fake_len = sizeof(bad);
      h->primary_fake_has_text_plain = 0;
      h->primary_fake_has_text_plain_utf8 = 1;
      h->primary_fake_has_utf8_string = 0;
      h->primary_fake_valid = 1;
      printf("info primary action=offer source=script ok=1 bytes=%zu "
             "mimes=text/plain;charset=utf-8 valid_utf8=0\n", sizeof(bad));
      fflush(stdout);
    }
    else if (strcmp(sub, "clear") == 0) {
      free(h->primary_fake_text);
      h->primary_fake_text = NULL;
      h->primary_fake_len = 0;
      h->primary_fake_valid = 0;
      h->primary_fake_has_text_plain = 0;
      h->primary_fake_has_text_plain_utf8 = 0;
      h->primary_fake_has_utf8_string = 0;
      printf("info primary action=offer-clear source=script ok=1\n");
      fflush(stdout);
    }
    else if (strcmp(sub, "status") == 0) {
      printf("info primary action=status source=script fake=%d fake_bytes=%zu "
             "own=%d own_bytes=%zu published=%d focused=%d offer=%d "
             "manager=%d device=%d data_device=%d legacy_published=%d\n",
             h->primary_fake_valid, h->primary_fake_len, h->primary_own_valid,
             h->primary_own_len, h->primary_sel_published,
             h->keyboard_focused, h->primary_sel_offer != NULL,
             h->primary_sel_manager != NULL, h->primary_sel_device != NULL,
             h->data_device != NULL, h->primary_published);
      fflush(stdout);
    }
    else if (strcmp(sub, "focus") == 0) {
      char tok[32];
      uint32_t serial = 0;

      if (split_script_word(&c, tok, sizeof(tok))) {
        char *end = NULL;
        unsigned long v = strtoul(tok, &end, 10);

        if (!end || *end != '\0' || v > 0xffffffffUL)
          return 0;
        serial = (uint32_t)v;
      }
      h->keyboard_focused = 1;
      if (!serial && !h->keyboard_enter_serial &&
          !h->last_input_serial)
        serial = 1;
      host_primary_on_focus(h, serial, "script");
    }
    else if (strcmp(sub, "unfocus") == 0) {
      char tok[32];
      uint32_t serial = 0;

      if (split_script_word(&c, tok, sizeof(tok))) {
        char *end = NULL;
        unsigned long v = strtoul(tok, &end, 10);

        if (!end || *end != '\0' || v > 0xffffffffUL)
          return 0;
        serial = (uint32_t)v;
      }
      h->keyboard_focused = 0;
      host_primary_on_unfocus(h, serial, "script");
    }
    else if (strcmp(sub, "read") == 0) {
      char *buf = NULL;
      size_t len = 0;
      const char *origin = "";
      const char *mime = "";

      if (host_clipboard_primary_read(h, &buf, &len, &origin, &mime))
        free(buf);
      printf("info primary action=read source=script origin=%s bytes=%zu\n",
             origin && origin[0] ? origin : "none", len);
      fflush(stdout);
    }
    else if (strcmp(sub, "send") == 0) {
      char mime[64];
      char path[1024];
      int fd;
      size_t wrote = 0;
      int supported;

      if (!split_script_word(&c, mime, sizeof(mime)))
        return 0;
      c = trim_script_rest(c);
      snprintf(path, sizeof(path), "%s", c);
      supported = strcasecmp(mime, "text/plain;charset=utf-8") == 0 ||
                  strcmp(mime, "UTF8_STRING") == 0 ||
                  strcasecmp(mime, "text/plain") == 0;
      if (!supported) {
        printf("info primary action=send source=script ok=0 "
               "reason=unsupported_mime\n");
        fflush(stdout);
      }
      else if (!h->primary_own_valid || !h->primary_own_text) {
        printf("info primary action=send source=script ok=0 reason=none\n");
        fflush(stdout);
      }
      else if (!path[0]) {
        printf("info primary action=send source=script ok=0 "
               "reason=missing_path\n");
        fflush(stdout);
      }
      else {
        fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0600);
        if (fd < 0) {
          printf("info primary action=send source=script ok=0 "
                 "reason=open_failed\n");
          fflush(stdout);
        }
        else {
          wrote = host_source_write_fd(fd, h->primary_own_text,
                                       h->primary_own_len);
          close(fd);
          printf("info primary action=send source=script ok=%d mime=%s "
                 "bytes=%zu transport=script\n",
                 wrote == h->primary_own_len ? 1 : 0, mime, wrote);
          fflush(stdout);
        }
      }
    }
    else if (strcmp(sub, "cancel") == 0) {
      if (h->primary_sel_source || h->primary_sel_state)
        primary_destroy_source(h);
      if (h->primary_source) {
        wl_data_source_destroy(h->primary_source);
        h->primary_source = NULL;
      }
      h->primary_published = 0;
      h->primary_sel_published = 0;
      primary_own_clear(h);
      printf("info primary_source_cancelled\n");
      printf("info primary action=cancel source=script ok=1 published=0 "
             "own=0\n");
      fflush(stdout);
    }
    else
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
  primary_destroy_source(h);
  if (h->primary_sel_pending_offer) {
    primary_destroy_offer(h->primary_sel_pending_offer);
    h->primary_sel_pending_offer = NULL;
  }
  if (h->primary_sel_offer) {
    primary_destroy_offer(h->primary_sel_offer);
    h->primary_sel_offer = NULL;
  }
  if (h->primary_sel_device) {
    zwp_primary_selection_device_v1_destroy(h->primary_sel_device);
    h->primary_sel_device = NULL;
  }
  primary_own_clear(h);
  free(h->primary_fake_text);
  h->primary_fake_text = NULL;
  h->primary_fake_len = 0;
  h->primary_fake_valid = 0;
  host_clipboard_free_text(h);
}
