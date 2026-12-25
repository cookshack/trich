/* Interactive latency recorder + deterministic event-loop bench scheduler.
 * Additive and off by default (see host_latency.h). */
#include "host_internal.h"

#define HOST_LAT_MAX_INPUTS 2048
#define HOST_LAT_MAX_FRAMES 1024
#define HOST_LAT_SOURCE_STACK 16

enum {
  HOST_LAT_SURF_OTHER = 0,
  HOST_LAT_SURF_EDITABLE,
  HOST_LAT_SURF_DIR,
  HOST_LAT_SURF_CODE
};

enum {
  HOST_LAT_SIZE_UNKNOWN = 0,
  HOST_LAT_SIZE_SMALL,
  HOST_LAT_SIZE_LARGE
};

typedef struct {
  int used;
  int seq;
  int active;
  char kind_name[16];
  int source;
  int surface;
  int size_class;
  int repeat;
  int mode_windowed;
  int req_kind;
  int has_request;
  int has_response;
  char req_id[32];
  int has_commit;
  int has_frame;
  int commit_frame;
  double t_in;
  double t_end;
  double t_send;
  double t_resp;
  double t_view;
  int frame_blocked;
  int blocked_frame;
  int blocked_buffer;
  double t_blocked;
  double commit_t;
  double frame_t;
} HostLatInput;

typedef struct {
  int used;
  int seq;
  int mode_windowed;
  int surface;
  double t_render_start;
  double t_render_end;
  double t_commit;
  double t_present;
  double t_frame_done;
  int has_present;
  int has_frame_done;
  int input_count;
  int external;
  double ext_view_to_commit_ms;
  int inflight;
  int busy_buffers;
  int catchup_full;
  int catchup_bands;
  int catchup_rows;
  int damage_full;
  int damage_rows;
  int parity_pixels;
  int parity_rows;
} HostLatFrame;

enum {
  HOST_BENCH_TEXT = 0,
  HOST_BENCH_KEYSEQ,
  HOST_BENCH_RAWKEY,
  HOST_BENCH_DIR,
  HOST_BENCH_CONTROL,
  HOST_BENCH_CONTROL_FRAME,
  HOST_BENCH_FINISH
};

typedef struct {
  double delay_ms;
  double due_ms;
  int kind;
  int keycode;
  int state;
  char *arg;
} HostBenchAction;

struct HostLatency {
  FILE *out;
  double t0_ms;
  int watcher;
  int load;
  int source;
  int source_stack[HOST_LAT_SOURCE_STACK];
  int source_sp;
  int depth;
  int active_index;

  HostLatInput inputs[HOST_LAT_MAX_INPUTS];
  int n_inputs;
  int dropped_inputs;
  int next_input_seq;

  HostLatFrame frames[HOST_LAT_MAX_FRAMES];
  double releases[HOST_LAT_MAX_FRAMES * 2];
  int n_releases;
  int n_frames;
  int dropped_frames;
  int next_frame_seq;
  int last_frame_index;

  int render_state; /* 0 idle, 1 rendering, 2 rendered */
  double render_start;
  double render_end;
  int buffer_w;
  int buffer_h;

  /* Pending per-present pipeline diagnostics consumed by frame_commit. */
  int pipe_inflight;
  int pipe_busy_buffers;
  int pipe_catchup_full;
  int pipe_catchup_bands;
  int pipe_catchup_rows;
  int pipe_damage_full;
  int pipe_damage_rows;
  int pipe_parity_pixels;
  int pipe_parity_rows;
  int frame_inflight_max;
  int frames_inflight2;
  int catchup_frames;
  int catchup_bands_total;
  int catchup_rows_total;
  int parity_frames;
  int parity_mismatch_pixels;
  int parity_mismatch_rows;
  int dispatch_polls;
  int dispatch_zero_polls;
  int resize_cancels;
  int resize_cancel_callbacks;
  int resize_cancel_max;
  int after_present_control;
  double host_cpu_start_ms;

  double pending_ext_t;
  int external_events;

  HostBenchAction *bench;
  int n_bench;
  int cap_bench;
  int bench_index;
  int bench_started;
  int bench_finished;
  double bench_start_ms;
  double bench_next_due_ms;
  double bench_finish_ms;
};

static const char *lat_kind_name(int kind) {
  switch (kind) {
  case HOST_LAT_SRC_WAYLAND: return "wayland";
  case HOST_LAT_SRC_BENCH: return "bench";
  case HOST_LAT_SRC_SCRIPT: return "script";
  case HOST_LAT_SRC_REPEAT: return "repeat";
  case HOST_LAT_SRC_HOST: return "host";
  default: return "unknown";
  }
}

static const char *lat_surface_name(int surface) {
  switch (surface) {
  case HOST_LAT_SURF_EDITABLE: return "editable";
  case HOST_LAT_SURF_DIR: return "dir";
  case HOST_LAT_SURF_CODE: return "code";
  default: return "other";
  }
}

static const char *lat_size_name(int size_class) {
  switch (size_class) {
  case HOST_LAT_SIZE_SMALL: return "small";
  case HOST_LAT_SIZE_LARGE: return "large";
  default: return "unknown";
  }
}

static const char *lat_req_name(int req_kind) {
  switch (req_kind) {
  case 1: return "apply";
  case 2: return "dir";
  case 3: return "scroll";
  case 4: return "window";
  default: return "";
  }
}

static int lat_input_has_kind(const HostLatInput *it) {
  return it && it->used;
}

static int lat_surface_for(struct Host *h) {
  if (!h)
    return HOST_LAT_SURF_OTHER;
  if (h->svc) {
    const ServiceViewEntry *e = host_focused_entry(h);
    const ServiceView *v = service_client_view(h->svc);

    if (e) {
      if (host_entry_is_dir(e))
        return HOST_LAT_SURF_DIR;
      if (host_entry_is_code(e))
        return HOST_LAT_SURF_CODE;
      if (host_entry_is_text_editable(e))
        return HOST_LAT_SURF_EDITABLE;
    }
    if (v && v->has_buffer)
      return HOST_LAT_SURF_EDITABLE;
    return HOST_LAT_SURF_OTHER;
  }
  if (h->core)
    return HOST_LAT_SURF_EDITABLE;
  return HOST_LAT_SURF_OTHER;
}

static int lat_size_for(struct Host *h, int surface) {
  if (!h)
    return HOST_LAT_SIZE_UNKNOWN;
  if (h->svc) {
    const ServiceViewEntry *e = host_focused_entry(h);
    int count = 0;

    if (!e && surface == HOST_LAT_SURF_EDITABLE) {
      const ServiceView *v = service_client_view(h->svc);

      if (v && v->has_buffer)
        return HOST_LAT_SIZE_SMALL;
    }
    if (!e)
      return HOST_LAT_SIZE_UNKNOWN;
    if (surface == HOST_LAT_SURF_DIR) {
      count = e->listing_entries;
      return count >= 1000 ? HOST_LAT_SIZE_LARGE : HOST_LAT_SIZE_SMALL;
    }
    if (surface == HOST_LAT_SURF_CODE) {
      count = e->n_rows > e->line_count ? e->n_rows : e->line_count;
      return count >= 1000 ? HOST_LAT_SIZE_LARGE : HOST_LAT_SIZE_SMALL;
    }
    if (surface == HOST_LAT_SURF_EDITABLE) {
      count = e->line_count > e->n_lines ? e->line_count : e->n_lines;
      if (e->has_buffer_text && e->text && strlen(e->text) >= 256 * 1024)
        return HOST_LAT_SIZE_LARGE;
      return count >= 1000 ? HOST_LAT_SIZE_LARGE : HOST_LAT_SIZE_SMALL;
    }
  }
  if (h->core && surface == HOST_LAT_SURF_EDITABLE)
    return HOST_LAT_SIZE_SMALL;
  return HOST_LAT_SIZE_UNKNOWN;
}

static double lat_rel(const HostLatency *lat, double t) {
  if (!lat)
    return 0.0;
  return t - lat->t0_ms;
}

static long lat_proc_cpu_ticks(void) {
  FILE *f = fopen("/proc/self/stat", "r");
  char buf[1024];
  const char *p;
  unsigned long long u = 0;
  unsigned long long s = 0;
  size_t n;
  int i;

  if (!f)
    return 0;
  n = fread(buf, 1, sizeof(buf) - 1, f);
  fclose(f);
  buf[n] = '\0';
  p = strrchr(buf, ')');
  if (!p)
    return 1;
  p++;
  /* Skip fields 3..13 (state..exit_code) to reach utime/stime (14/15). */
  for (i = 3; i <= 13; i++) {
    while (*p == ' ')
      p++;
    while (*p && *p != ' ')
      p++;
  }
  if (sscanf(p, " %llu %llu", &u, &s) != 2)
    return 1;
  return (long)(u + s);
}

static double lat_proc_cpu_ms(void) {
  long ticks = sysconf(_SC_CLK_TCK);
  long t;

  if (ticks <= 0)
    ticks = 100;
  t = lat_proc_cpu_ticks();
  if (t <= 0)
    return 0.0;
  return (double)t * 1000.0 / (double)ticks;
}

static int lat_env_flag(const char *name) {
  const char *v = getenv(name);

  return v && strcmp(v, "1") == 0;
}

static void lat_copy_kind(const char *src, char *dst, size_t cap) {
  size_t n = 0;

  if (!dst || cap == 0)
    return;
  if (!src)
    src = "input";
  while (*src && n + 1 < cap) {
    unsigned char c = (unsigned char)*src;

    if ((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
        c == '_' || c == '-')
      dst[n++] = (char)c;
    else if (c >= 'A' && c <= 'Z')
      dst[n++] = (char)(c - 'A' + 'a');
    else
      dst[n++] = '_';
    src++;
  }
  dst[n] = '\0';
}

static int lat_add_bench(HostLatency *lat, double delay_ms, int kind,
                         int keycode, int state, const char *arg) {
  HostBenchAction *a;

  if (lat->n_bench >= lat->cap_bench) {
    int cap = lat->cap_bench ? lat->cap_bench * 2 : 64;
    HostBenchAction *next = realloc(lat->bench, sizeof(*next) * (size_t)cap);

    if (!next)
      return -1;
    lat->bench = next;
    lat->cap_bench = cap;
  }
  a = &lat->bench[lat->n_bench++];
  memset(a, 0, sizeof(*a));
  a->delay_ms = delay_ms;
  a->due_ms = delay_ms;
  a->kind = kind;
  a->keycode = keycode;
  a->state = state;
  a->arg = arg ? strdup(arg) : NULL;
  if (arg && !a->arg)
    return -1;
  return 0;
}

static int lat_parse_bench_file(HostLatency *lat, const char *path) {
  FILE *f = fopen(path, "r");
  char line[16384];
  int line_no = 0;

  if (!f) {
    fprintf(stderr, "host: cannot open latency bench %s: %s\n", path,
            strerror(errno));
    return -1;
  }
  while (fgets(line, sizeof(line), f)) {
    char *p = line;
    char *cmd;
    char *rest;
    char cmd_buf[32];
    char *end = NULL;
    double delay;

    line_no++;
    while (*p == ' ' || *p == '\t')
      p++;
    {
      size_t n = strlen(p);

      while (n > 0 && (p[n - 1] == '\n' || p[n - 1] == '\r'))
        p[--n] = '\0';
    }
    if (*p == '\0' || *p == '#')
      continue;
    delay = strtod(p, &end);
    if (end == p || !isfinite(delay) || delay < 0.0) {
      fprintf(stderr, "host: latency bench %s:%d: bad delay\n", path,
              line_no);
      fclose(f);
      return -1;
    }
    p = end;
    while (*p == ' ' || *p == '\t')
      p++;
    cmd = p;
    while (*p && *p != ' ' && *p != '\t')
      p++;
    {
      size_t n = (size_t)(p - cmd);

      if (n >= sizeof(cmd_buf))
        n = sizeof(cmd_buf) - 1;
      memcpy(cmd_buf, cmd, n);
      cmd_buf[n] = '\0';
    }
    while (*p == ' ' || *p == '\t')
      p++;
    rest = p;
    if (strcmp(cmd_buf, "text") == 0) {
      if (lat_add_bench(lat, delay, HOST_BENCH_TEXT, 0, 0, rest) != 0)
        goto oom;
    }
    else if (strcmp(cmd_buf, "keyseq") == 0) {
      if (!rest[0]) {
        fprintf(stderr, "host: latency bench %s:%d: keyseq needs token\n",
                path, line_no);
        fclose(f);
        return -1;
      }
      if (lat_add_bench(lat, delay, HOST_BENCH_KEYSEQ, 0, 0, rest) != 0)
        goto oom;
    }
    else if (strcmp(cmd_buf, "rawkey") == 0) {
      char st[32];
      int kc;
      int state;

      if (sscanf(rest, "%d %31s", &kc, st) != 2 || kc < 0 || kc > 32767) {
        fprintf(stderr, "host: latency bench %s:%d: bad rawkey\n", path,
                line_no);
        fclose(f);
        return -1;
      }
      if (strcmp(st, "down") == 0 || strcmp(st, "pressed") == 0)
        state = WL_KEYBOARD_KEY_STATE_PRESSED;
      else if (strcmp(st, "up") == 0 || strcmp(st, "released") == 0)
        state = WL_KEYBOARD_KEY_STATE_RELEASED;
      else {
        fprintf(stderr, "host: latency bench %s:%d: bad rawkey state\n",
                path, line_no);
        fclose(f);
        return -1;
      }
      if (lat_add_bench(lat, delay, HOST_BENCH_RAWKEY, kc, state, NULL) != 0)
        goto oom;
    }
    else if (strcmp(cmd_buf, "dir") == 0) {
      if (!rest[0]) {
        fprintf(stderr, "host: latency bench %s:%d: dir needs action\n",
                path, line_no);
        fclose(f);
        return -1;
      }
      if (lat_add_bench(lat, delay, HOST_BENCH_DIR, 0, 0, rest) != 0)
        goto oom;
    }
    else if (strcmp(cmd_buf, "control") == 0 ||
             strcmp(cmd_buf, "control-frame") == 0) {
      int which = -1;
      int kind = strcmp(cmd_buf, "control") == 0
                     ? HOST_BENCH_CONTROL : HOST_BENCH_CONTROL_FRAME;

      if (sscanf(rest, "%d", &which) != 1 || which < 0 || which > 3) {
        fprintf(stderr, "host: latency bench %s:%d: %s needs 0..3\n",
                path, line_no, cmd_buf);
        fclose(f);
        return -1;
      }
      if (lat_add_bench(lat, delay, kind, which, 0, NULL) != 0)
        goto oom;
    }
    else if (strcmp(cmd_buf, "finish") == 0) {
      if (lat_add_bench(lat, delay, HOST_BENCH_FINISH, 0, 0, NULL) != 0)
        goto oom;
    }
    else {
      fprintf(stderr, "host: latency bench %s:%d: unknown action\n", path,
              line_no);
      fclose(f);
      return -1;
    }
  }
  fclose(f);
  return 0;

oom:
  fprintf(stderr, "host: out of memory reading latency bench\n");
  fclose(f);
  return -1;
}

int host_latency_init(struct Host *h) {
  HostLatency *lat;

  if (!h || (!h->opt.latency_samples_path && !h->opt.latency_bench_path))
    return 0;
  lat = calloc(1, sizeof(*lat));
  if (!lat) {
    fprintf(stderr, "host: out of memory\n");
    return -1;
  }
  lat->t0_ms = now_ms();
  lat->host_cpu_start_ms = lat_proc_cpu_ms();
  lat->watcher = lat_env_flag("TRICH_LATENCY_WATCHER");
  lat->load = lat_env_flag("TRICH_LATENCY_LOAD");
  lat->source = HOST_LAT_SRC_HOST;
  lat->active_index = -1;
  lat->last_frame_index = -1;
  lat->after_present_control = -1;
  h->latency = lat;
  if (h->opt.latency_samples_path) {
    lat->out = fopen(h->opt.latency_samples_path, "w");
    if (!lat->out) {
      fprintf(stderr, "host: cannot write latency samples %s: %s\n",
              h->opt.latency_samples_path, strerror(errno));
      free(lat);
      h->latency = NULL;
      return -1;
    }
  }
  if (h->opt.latency_bench_path &&
      lat_parse_bench_file(lat, h->opt.latency_bench_path) != 0) {
    if (lat->out)
      fclose(lat->out);
    free(lat->bench);
    free(lat);
    h->latency = NULL;
    return -1;
  }
  return 0;
}

void host_latency_source_push(struct Host *h, int source) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  if (lat->source_sp < HOST_LAT_SOURCE_STACK)
    lat->source_stack[lat->source_sp++] = lat->source;
  lat->source = source;
}

void host_latency_source_pop(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  if (lat->source_sp > 0)
    lat->source = lat->source_stack[--lat->source_sp];
  else
    lat->source = HOST_LAT_SRC_HOST;
}

void host_latency_input_begin(struct Host *h, const char *kind, int repeat) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatInput *it;
  int surface;

  if (!lat)
    return;
  if (lat->depth > 0) {
    lat->depth++;
    return;
  }
  lat->depth = 1;
  if (lat->n_inputs >= HOST_LAT_MAX_INPUTS) {
    lat->dropped_inputs++;
    lat->active_index = -1;
    return;
  }
  it = &lat->inputs[lat->n_inputs++];
  memset(it, 0, sizeof(*it));
  it->used = 1;
  it->seq = ++lat->next_input_seq;
  it->active = 1;
  lat_copy_kind(kind, it->kind_name, sizeof(it->kind_name));
  it->source = lat->source;
  surface = lat_surface_for(h);
  it->surface = surface;
  it->size_class = lat_size_for(h, surface);
  it->repeat = repeat ? 1 : 0;
  it->mode_windowed = h->windowed_on ? 1 : 0;
  it->t_in = now_ms();
  lat->active_index = lat->n_inputs - 1;
}

void host_latency_input_end(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatInput *it;

  if (!lat || lat->depth <= 0)
    return;
  lat->depth--;
  if (lat->depth > 0)
    return;
  if (lat->active_index >= 0 && lat->active_index < lat->n_inputs) {
    it = &lat->inputs[lat->active_index];
    it->active = 0;
    it->t_end = now_ms();
  }
  lat->active_index = -1;
}

static int lat_req_kind_for(const char *op) {
  if (!op)
    return 0;
  if (strcmp(op, "apply") == 0)
    return 1;
  if (strcmp(op, "dir") == 0 || strcmp(op, "open-dir") == 0)
    return 2;
  if (strcmp(op, "view-scroll") == 0)
    return 3;
  return 4;
}

void host_latency_service_send(struct Host *h, const char *op) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat || lat->active_index < 0)
    return;
  {
    HostLatInput *it = &lat->inputs[lat->active_index];

    if (!it->has_request) {
      it->has_request = 1;
      it->req_kind = lat_req_kind_for(op);
      it->t_send = now_ms();
    }
  }
}

int host_latency_input_handle(const Host *h) {
  const HostLatency *lat = h ? h->latency : NULL;

  if (!lat || lat->active_index < 0 || lat->active_index >= lat->n_inputs)
    return -1;
  return lat->active_index;
}

void host_latency_input_request_begin(Host *h, int handle, const char *op) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatInput *it;

  if (!lat || handle < 0 || handle >= lat->n_inputs)
    return;
  it = &lat->inputs[handle];
  if (!it->used || it->has_request)
    return;
  it->has_request = 1;
  it->req_kind = lat_req_kind_for(op);
}

static void lat_note_frame_blocked(Host *h, HostLatInput *it, double t) {
  int buf_wait;
  int frame_wait;
  int i;

  if (!h || !it || !h->mapped || !h->buffers_allocated)
    return;
  frame_wait = h->frame_pending >= HOST_FRAME_INFLIGHT_MAX;
  buf_wait = 1;
  for (i = 0; i < 2; i++) {
    if (h->buffers[i].buffer && h->buffers[i].busy == 0) {
      buf_wait = 0;
      break;
    }
  }
  if (!frame_wait && !buf_wait)
    return;
  it->frame_blocked = 1;
  it->blocked_frame = frame_wait;
  it->blocked_buffer = buf_wait;
  it->t_blocked = t;
}

void host_latency_input_request_send(Host *h, int handle, const char *req_id) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatInput *it;

  if (!lat || handle < 0 || handle >= lat->n_inputs)
    return;
  it = &lat->inputs[handle];
  if (!it->used || !it->has_request)
    return;
  if (it->t_send == 0.0)
    it->t_send = now_ms();
  if (req_id && req_id[0]) {
    snprintf(it->req_id, sizeof(it->req_id), "%s", req_id);
    it->t_resp = 0.0;
    it->t_view = 0.0;
    it->has_response = 0;
    it->frame_blocked = 0;
    it->blocked_frame = 0;
    it->blocked_buffer = 0;
    it->t_blocked = 0.0;
  }
}

void host_latency_input_request_response(Host *h, const char *req_id,
                                         double t_poll, double t_view) {
  HostLatency *lat = h ? h->latency : NULL;
  int i;

  if (!lat || !req_id || !req_id[0])
    return;
  for (i = lat->n_inputs - 1; i >= 0; i--) {
    HostLatInput *it = &lat->inputs[i];

    if (it->used && it->has_request && it->req_id[0] &&
        strcmp(it->req_id, req_id) == 0) {
      it->has_response = 1;
      it->t_resp = t_poll;
      it->t_view = t_view;
      lat_note_frame_blocked(h, it, t_view);
      return;
    }
  }
}

void host_latency_pump_end(struct Host *h, double t0, double t_poll,
                           double t_view, int view_updated, int external) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatInput *it = NULL;

  (void)t0;
  if (!lat)
    return;
  if (external) {
    lat->external_events++;
    if (view_updated && lat->pending_ext_t == 0.0)
      lat->pending_ext_t = t_view;
  }
  if (lat->active_index >= 0 && lat->active_index < lat->n_inputs) {
    it = &lat->inputs[lat->active_index];
    if (it->has_request && !it->has_response) {
      it->has_response = 1;
      it->t_resp = t_poll;
      it->t_view = t_view;
      lat_note_frame_blocked(h, it, t_view);
    }
  }
}

void host_latency_note_buffer(struct Host *h, const struct ShmBuffer *b) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat || !b)
    return;
  lat->buffer_w = b->w;
  lat->buffer_h = b->h;
}

void host_latency_render_begin(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  lat->render_state = 1;
  lat->render_start = now_ms();
  lat->render_end = lat->render_start;
}

void host_latency_render_end(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat || lat->render_state != 1)
    return;
  lat->render_end = now_ms();
  lat->render_state = 2;
}

void host_latency_note_pipeline(struct Host *h, int inflight,
                                int busy_buffers, int catchup_full,
                                int catchup_bands, int catchup_rows,
                                int damage_full, int damage_rows,
                                int parity_pixels, int parity_rows) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  lat->pipe_inflight = inflight;
  lat->pipe_busy_buffers = busy_buffers;
  lat->pipe_catchup_full = catchup_full;
  lat->pipe_catchup_bands = catchup_bands;
  lat->pipe_catchup_rows = catchup_rows;
  lat->pipe_damage_full = damage_full;
  lat->pipe_damage_rows = damage_rows;
  lat->pipe_parity_pixels = parity_pixels;
  lat->pipe_parity_rows = parity_rows;
}

void host_latency_note_dispatch(struct Host *h, int timeout_ms) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  lat->dispatch_polls++;
  if (timeout_ms == 0)
    lat->dispatch_zero_polls++;
}

void host_latency_note_frame_cancel(struct Host *h, int pending) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  lat->resize_cancels++;
  if (pending > 0)
    lat->resize_cancel_callbacks += pending;
  if (pending > lat->resize_cancel_max)
    lat->resize_cancel_max = pending;
}

/* Test-only deterministic resize timing: queue a window control action right
 * after a committed frame while its frame callback is still pending, so the
 * configure-driven resize teardown exercises pending-callback cancellation. */
void host_latency_after_present(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  int which;

  if (!lat || lat->after_present_control < 0)
    return;
  which = lat->after_present_control;
  lat->after_present_control = -1;
  (void)host_window_control_action(h, which, "bench-frame");
  host_test_arm_pending_frame_cb(h);
}

int host_latency_frame_commit(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatFrame *f;
  double t;
  int i;
  int surface;
  int idx;

  if (!lat)
    return 0;
  t = now_ms();
  if (lat->n_frames >= HOST_LAT_MAX_FRAMES) {
    lat->dropped_frames++;
    lat->render_state = 0;
    return 0;
  }
  idx = lat->n_frames++;
  f = &lat->frames[idx];
  memset(f, 0, sizeof(*f));
  f->used = 1;
  f->seq = ++lat->next_frame_seq;
  f->mode_windowed = h->windowed_on ? 1 : 0;
  surface = lat_surface_for(h);
  f->surface = surface;
  f->t_render_start = lat->render_state ? lat->render_start : t;
  f->t_render_end = lat->render_state ? lat->render_end : t;
  f->t_commit = t;
  f->inflight = lat->pipe_inflight;
  f->busy_buffers = lat->pipe_busy_buffers;
  f->catchup_full = lat->pipe_catchup_full;
  f->catchup_bands = lat->pipe_catchup_bands;
  f->catchup_rows = lat->pipe_catchup_rows;
  f->damage_full = lat->pipe_damage_full;
  f->damage_rows = lat->pipe_damage_rows;
  f->parity_pixels = lat->pipe_parity_pixels;
  f->parity_rows = lat->pipe_parity_rows;
  if (f->inflight > lat->frame_inflight_max)
    lat->frame_inflight_max = f->inflight;
  if (f->inflight >= 2)
    lat->frames_inflight2++;
  if (f->catchup_rows > 0) {
    lat->catchup_frames++;
    lat->catchup_bands_total += f->catchup_bands;
    lat->catchup_rows_total += f->catchup_rows;
  }
  if (f->parity_pixels > 0 || f->parity_rows > 0) {
    lat->parity_mismatch_pixels += f->parity_pixels;
    lat->parity_mismatch_rows += f->parity_rows;
  }
  if (f->parity_pixels >= 0 && f->parity_rows >= 0)
    lat->parity_frames++;
  if (lat->pending_ext_t > 0.0) {
    f->external = 1;
    f->ext_view_to_commit_ms = t - lat->pending_ext_t;
    lat->pending_ext_t = 0.0;
  }
  for (i = 0; i < lat->n_inputs; i++) {
    HostLatInput *it = &lat->inputs[i];

    if (!it->used || it->active || it->has_commit)
      continue;
    if (it->t_in > t + 0.0005)
      continue;
    /* Only attribute a frame commit to inputs whose service response (or
     * local apply) has already completed: queued inputs must wait for their
     * own response instead of being credited to an unrelated frame. */
    if (it->has_request && !it->has_response)
      continue;
    if (it->has_response && it->t_view > t + 0.0005)
      continue;
    it->has_commit = 1;
    it->commit_frame = f->seq;
    it->commit_t = t;
    f->input_count++;
  }
  lat->last_frame_index = idx;
  lat->render_state = 0;
  return f->seq;
}

void host_latency_frame_present(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatFrame *f;

  if (!lat || lat->last_frame_index < 0)
    return;
  f = &lat->frames[lat->last_frame_index];
  f->t_present = now_ms();
  f->has_present = 1;
}

void host_latency_frame_done(struct Host *h, int frame_seq) {
  HostLatency *lat = h ? h->latency : NULL;
  HostLatFrame *f = NULL;
  double t;
  int i;

  if (!lat)
    return;
  t = now_ms();
  if (frame_seq > 0) {
    for (i = 0; i < lat->n_frames; i++) {
      if (lat->frames[i].used && lat->frames[i].seq == frame_seq &&
          !lat->frames[i].has_frame_done) {
        f = &lat->frames[i];
        break;
      }
    }
  }
  if (!f) {
    for (i = lat->n_frames - 1; i >= 0; i--) {
      if (lat->frames[i].used && !lat->frames[i].has_frame_done) {
        f = &lat->frames[i];
        break;
      }
    }
  }
  if (!f)
    return;
  f->has_frame_done = 1;
  f->t_frame_done = t;
  for (i = 0; i < lat->n_inputs; i++) {
    HostLatInput *it = &lat->inputs[i];

    if (!it->used || !it->has_commit || it->has_frame)
      continue;
    if (it->commit_frame != f->seq)
      continue;
    it->has_frame = 1;
    it->frame_t = t;
  }
}

void host_latency_buffer_release(Host *h) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat)
    return;
  if (lat->n_releases >= HOST_LAT_MAX_FRAMES * 2)
    return;
  lat->releases[lat->n_releases++] = now_ms();
}

static HostLatFrame *lat_find_frame(HostLatency *lat, int seq) {
  int i;

  if (!lat || seq <= 0)
    return NULL;
  for (i = 0; i < lat->n_frames; i++) {
    if (lat->frames[i].used && lat->frames[i].seq == seq)
      return &lat->frames[i];
  }
  return NULL;
}

static int lat_emit_input(FILE *out, HostLatency *lat, HostLatInput *it) {
  HostLatFrame *f;
  const char *mode = it->mode_windowed ? "windowed" : "legacy";

  if (fprintf(out,
              "{\"kind\":\"input\",\"seq\":%d,\"event\":\"%s\","
              "\"source\":\"%s\",\"surface\":\"%s\",\"size\":\"%s\","
              "\"repeat\":%d,\"mode\":\"%s\",\"watcher\":%d,\"load\":%d,"
              "\"t_ms\":%.3f",
              it->seq, it->kind_name, lat_kind_name(it->source),
              lat_surface_name(it->surface),
              lat_size_name(it->size_class), it->repeat, mode, lat->watcher,
              lat->load, lat_rel(lat, it->t_in)) < 0)
    return -1;
  if (it->has_request) {
    if (fprintf(out, ",\"req\":\"%s\",\"queue_ms\":%.3f",
                lat_req_name(it->req_kind), it->t_send - it->t_in) < 0)
      return -1;
  }
  if (it->has_response) {
    if (fprintf(out, ",\"svc_rtt_ms\":%.3f,\"svc_view_ms\":%.3f,"
                    "\"svc_total_ms\":%.3f",
                it->t_resp - it->t_send, it->t_view - it->t_resp,
                it->t_view - it->t_send) < 0)
      return -1;
  }
  if (it->has_commit) {
    f = lat_find_frame(lat, it->commit_frame);
    if (fprintf(out, ",\"input_to_commit_ms\":%.3f", it->commit_t - it->t_in) < 0)
      return -1;
    if (f) {
      double wait = it->has_response ? f->t_render_start - it->t_view : 0.0;
      double commit_ms = f->t_commit - f->t_render_end;

      if (wait < 0.0)
        wait = 0.0;
      if (commit_ms < 0.0)
        commit_ms = 0.0;
      if (it->has_response &&
          fprintf(out, ",\"redraw_wait_ms\":%.3f", wait) < 0)
        return -1;
      if (it->has_response && it->frame_blocked) {
        double fw = 0.0;
        double unblock = 0.0;
        int have_unblock = 0;
        int j;

        if (it->blocked_frame) {
          for (j = 0; j < lat->n_frames; j++) {
            HostLatFrame *pf = &lat->frames[j];

            if (!pf->used || !pf->has_frame_done)
              continue;
            if (pf->t_frame_done + 0.0005 < it->t_blocked)
              continue;
            unblock = pf->t_frame_done;
            have_unblock = 1;
            break;
          }
        }
        if (it->blocked_buffer) {
          for (j = 0; j < lat->n_releases; j++) {
            if (lat->releases[j] + 0.0005 < it->t_blocked)
              continue;
            if (have_unblock == 0 || lat->releases[j] > unblock)
              unblock = lat->releases[j];
            have_unblock = 1;
            break;
          }
        }
        if (have_unblock && unblock > it->t_blocked)
          fw = unblock - it->t_blocked;
        else if (have_unblock == 0)
          fw = wait;
        if (fw < 0.0)
          fw = 0.0;
        if (fw > wait)
          fw = wait;
        if (fprintf(out, ",\"frame_wait_ms\":%.3f", fw) < 0)
          return -1;
      }
      if (fprintf(out, ",\"render_ms\":%.3f,\"commit_ms\":%.3f",
                  f->t_render_end - f->t_render_start, commit_ms) < 0)
        return -1;
    }
    if (it->has_frame) {
      if (fprintf(out, ",\"input_to_frame_ms\":%.3f,"
                      "\"commit_to_frame_ms\":%.3f",
                  it->frame_t - it->t_in, it->frame_t - it->commit_t) < 0)
        return -1;
    }
  }
  return fprintf(out, "}\n") < 0 ? -1 : 0;
}

static int lat_emit_frame(FILE *out, HostLatency *lat, HostLatFrame *f) {
  const char *mode = f->mode_windowed ? "windowed" : "legacy";

  if (fprintf(out,
              "{\"kind\":\"frame\",\"seq\":%d,\"mode\":\"%s\","
              "\"surface\":\"%s\",\"watcher\":%d,\"load\":%d,"
              "\"t_ms\":%.3f,\"render_ms\":%.3f,\"flush_ms\":%.3f,"
              "\"frame_done_ms\":%.3f,\"inputs\":%d,\"external\":%d,"
              "\"inflight\":%d,\"busy_buffers\":%d,"
              "\"catchup_full\":%d,\"catchup_bands\":%d,"
              "\"catchup_rows\":%d,\"damage_full\":%d,"
              "\"damage_rows\":%d,\"parity_pixels\":%d,"
              "\"parity_rows\":%d",
              f->seq, mode, lat_surface_name(f->surface), lat->watcher,
              lat->load, lat_rel(lat, f->t_commit),
              f->t_render_end - f->t_render_start,
              f->has_present ? f->t_present - f->t_commit : 0.0,
              f->has_frame_done ? f->t_frame_done - f->t_commit : 0.0,
              f->input_count, f->external, f->inflight, f->busy_buffers,
              f->catchup_full, f->catchup_bands, f->catchup_rows,
              f->damage_full, f->damage_rows, f->parity_pixels,
              f->parity_rows) < 0)
    return -1;
  if (f->external &&
      fprintf(out, ",\"ext_view_to_commit_ms\":%.3f",
              f->ext_view_to_commit_ms) < 0)
    return -1;
  return fprintf(out, "}\n") < 0 ? -1 : 0;
}

void host_latency_finish(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  const char *syntax = "normal";
  const char *mode;
  int i;

  if (!lat || !lat->out)
    return;
  if (h->opt.no_syntax)
    syntax = "none";
  else if (h->opt.lexical_syntax)
    syntax = "lexical";
  mode = h->windowed_on ? "windowed" : "legacy";
  fprintf(lat->out,
          "{\"kind\":\"latency_meta\",\"schema\":\"trich-latency/v1\","
          "\"mode\":\"%s\",\"windowed\":%d,\"width\":%d,\"height\":%d,"
          "\"scale\":%d,\"buffer_width\":%d,\"buffer_height\":%d,"
          "\"watcher\":%d,\"load\":%d,\"syntax\":\"%s\","
          "\"inputs\":%d,\"frames\":%d,\"dropped_inputs\":%d,"
          "\"dropped_frames\":%d,\"external_events\":%d,"
          "\"frame_inflight_max\":%d,\"frames_inflight2\":%d,"
          "\"catchup_frames\":%d,\"catchup_bands\":%d,"
          "\"catchup_rows\":%d,\"parity_frames\":%d,"
          "\"parity_mismatch_pixels\":%d,\"parity_mismatch_rows\":%d,"
          "\"dispatch_polls\":%d,\"dispatch_zero_polls\":%d,"
          "\"resize_cancels\":%d,\"resize_cancel_callbacks\":%d,"
          "\"resize_cancel_max\":%d,"
          "\"host_cpu_ms\":%.1f,\"bench_started\":%d,\"bench_start_ms\":%.3f,"
          "\"bench_finish_ms\":%.3f,\"t_end_ms\":%.3f}\n",
          mode, h->windowed_on ? 1 : 0, h->width, h->height,
          h->scale > 0 ? h->scale : 1, lat->buffer_w, lat->buffer_h,
          lat->watcher, lat->load, syntax, lat->n_inputs, lat->n_frames,
          lat->dropped_inputs, lat->dropped_frames, lat->external_events,
          lat->frame_inflight_max, lat->frames_inflight2,
          lat->catchup_frames, lat->catchup_bands_total,
          lat->catchup_rows_total, lat->parity_frames,
          lat->parity_mismatch_pixels, lat->parity_mismatch_rows,
          lat->dispatch_polls, lat->dispatch_zero_polls,
          lat->resize_cancels, lat->resize_cancel_callbacks,
          lat->resize_cancel_max,
          lat_proc_cpu_ms() - lat->host_cpu_start_ms,
          lat->bench_started ? 1 : 0,
          lat->bench_started ? lat_rel(lat, lat->bench_start_ms) : 0.0,
          lat->bench_finish_ms > 0.0 ? lat_rel(lat, lat->bench_finish_ms) : 0.0,
          lat_rel(lat, now_ms()));
  for (i = 0; i < lat->n_frames; i++)
    if (lat->frames[i].used)
      (void)lat_emit_frame(lat->out, lat, &lat->frames[i]);
  for (i = 0; i < lat->n_inputs; i++)
    if (lat->inputs[i].used && lat_input_has_kind(&lat->inputs[i]))
      (void)lat_emit_input(lat->out, lat, &lat->inputs[i]);
  fflush(lat->out);
  fclose(lat->out);
  lat->out = NULL;
}

void host_latency_free(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  int i;

  if (!lat)
    return;
  if (lat->out)
    fclose(lat->out);
  for (i = 0; i < lat->n_bench; i++)
    free(lat->bench[i].arg);
  free(lat->bench);
  free(lat);
  h->latency = NULL;
}

/* ---------- deterministic event-loop bench scheduler ---------- */

void host_latency_bench_start(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat || lat->bench_started)
    return;
  lat->bench_started = 1;
  lat->bench_start_ms = now_ms();
  lat->bench_next_due_ms = lat->bench_start_ms +
      (lat->n_bench > 0 ? lat->bench[0].delay_ms : 0.0);
  printf("info latency_bench_start actions=%d\n", lat->n_bench);
  fflush(stdout);
}

int host_latency_bench_timeout_ms(struct Host *h) {
  HostLatency *lat = h ? h->latency : NULL;
  double now;
  double rem;

  if (!lat || !lat->bench_started)
    return -1;
  if (lat->bench_finished)
    return 20;
  if (lat->bench_index >= lat->n_bench)
    return -1;
  now = now_ms();
  rem = lat->bench_next_due_ms - now;
  if (rem <= 0.0)
    return 0;
  if (rem > 1000000.0)
    return 1000000;
  return (int)(rem + 0.999);
}

static int lat_exec_dir(struct Host *h, const char *arg) {
  char action[32];
  char rest[512];
  char fields[1024];
  const char *p = arg;

  while (*p == ' ' || *p == '\t')
    p++;
  {
    size_t n = 0;

    while (*p && *p != ' ' && *p != '\t' && n + 1 < sizeof(action))
      action[n++] = *p++;
    action[n] = '\0';
  }
  while (*p == ' ' || *p == '\t')
    p++;
  snprintf(rest, sizeof(rest), "%s", p);
  if (strcmp(action, "up") == 0 || strcmp(action, "back") == 0 ||
      strcmp(action, "refresh") == 0 || strcmp(action, "enter") == 0)
    snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
  else if (strcmp(action, "move") == 0)
    snprintf(fields, sizeof(fields), "\"action\":\"move\",\"delta\":%d",
             atoi(rest));
  else if (strcmp(action, "select") == 0)
    snprintf(fields, sizeof(fields), "\"action\":\"select\",\"index\":%d",
             atoi(rest));
  else if (strcmp(action, "open") == 0)
    snprintf(fields, sizeof(fields), "\"action\":\"open\"");
  else
    return 0;
  return host_send_window_request(h, "dir", fields);
}

int host_latency_bench_tick(struct Host *h, double now) {
  HostLatency *lat = h ? h->latency : NULL;
  int ran = 0;

  if (!lat || !lat->bench_started || lat->bench_finished)
    return 0;
  while (lat->bench_index < lat->n_bench) {
    HostBenchAction *a = &lat->bench[lat->bench_index];

    if (now < lat->bench_next_due_ms)
      break;
    lat->bench_index++;
    if (a->kind == HOST_BENCH_FINISH) {
      lat->bench_finished = 1;
      lat->bench_finish_ms = now;
      ran = 1;
      break;
    }
    ran = 1;
    host_latency_source_push(h, HOST_LAT_SRC_BENCH);
    if (a->kind == HOST_BENCH_TEXT) {
      char text[8192];

      if (a->arg)
        unescape_script_text(a->arg, text, sizeof(text));
      else
        text[0] = '\0';
      host_latency_input_begin(h, "text", 0);
      (void)host_apply_text_input(h, text);
      host_latency_input_end(h);
    }
    else if (a->kind == HOST_BENCH_KEYSEQ) {
      host_latency_input_begin(h, "key", 0);
      (void)host_apply_key_seq(h, a->arg ? a->arg : "");
      host_latency_input_end(h);
    }
    else if (a->kind == HOST_BENCH_RAWKEY) {
      if (host_ensure_xkb_keymap(h)) {
        host_latency_input_begin(h, "key", 0);
        (void)handle_key_event(h, (uint32_t)a->keycode, (uint32_t)a->state,
                               0);
        host_latency_input_end(h);
      }
    }
    else if (a->kind == HOST_BENCH_DIR) {
      host_latency_input_begin(h, "dir", 0);
      (void)lat_exec_dir(h, a->arg ? a->arg : "");
      host_latency_input_end(h);
    }
    else if (a->kind == HOST_BENCH_CONTROL) {
      host_latency_input_begin(h, "control", 0);
      (void)host_window_control_action(h, a->keycode, "bench");
      host_latency_input_end(h);
    }
    else if (a->kind == HOST_BENCH_CONTROL_FRAME) {
      host_latency_input_begin(h, "control", 0);
      if (lat->after_present_control < 0)
        lat->after_present_control = a->keycode;
      host_latency_input_end(h);
    }
    host_latency_source_pop(h);
    now = now_ms();
    if (lat->bench_index < lat->n_bench)
      lat->bench_next_due_ms = now + lat->bench[lat->bench_index].delay_ms;
  }
  return ran;
}

int host_latency_bench_should_exit(struct Host *h, double now) {
  HostLatency *lat = h ? h->latency : NULL;

  if (!lat || !lat->bench_finished)
    return 0;
  if (now >= lat->bench_finish_ms + 1500.0)
    return 1;
  if (h->frame_pending || h->redraw_needed)
    return 0;
  return 1;
}
