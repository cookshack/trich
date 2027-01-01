/* Wayland platform: seat/registry/xdg-shell/shm/output/cursor, fonts/shaping, window/present, startup state.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* File-local forward declarations. */
static int create_window(Host *h);

/* Host font zoom scale: current font px relative to the 16px default.
 * Modeline icons size from line_h/cell_w; fixed-logical top-bar controls and
 * the shared close-x glyph scale slots, gaps, margins and strokes by this
 * ratio so they grow with zoom. Falls back to the legacy 1.5x row metric when
 * size_px is unset (unit fixtures), and to 1.0 with no metrics at all so
 * default geometry stays unchanged. */
double host_font_zoom_scale(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;
  double font_px;

  if (h && h->opt.size_px > 0)
    font_px = (double)h->opt.size_px;
  else if (h && h->line_h > 0)
    font_px = ((double)h->line_h / (double)s) / 1.5;
  else
    return 1.0;
  if (font_px < (double)HOST_FONT_MIN_PX)
    font_px = (double)HOST_FONT_MIN_PX;
  return font_px / WINDOW_CTRL_BASE_FONT_PX;
}

/* Shared close-x optical target: identical to the regular modeline mode/save
 * icon box (`line_h - modeline padding`) so close x stays the same optical
 * size as other modeline icons at every font zoom/display scale, capped to
 * the titlebar slot so the shared glyph fits both contexts. Unit fixtures
 * without metrics fall back to 14 logical px times font zoom/display scale. */
int host_close_x_box_px(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int box;

  if (h && h->line_h > 0) {
    box = h->line_h - (6 + 2 * HOST_MODELINE_PAD_Y) * s;
    if (box < 6)
      box = 6;
    if (box > h->line_h - 2 * s)
      box = h->line_h - 2 * s;
    if (box < 6)
      box = 6;
  }
  else {
    box = (int)llround(HOST_CLOSE_X_BASE_BOX_LOGICAL *
                       host_font_zoom_scale(h) * (double)s);
    if (box < 6)
      box = 6;
  }
  {
    int min_slot = WINDOW_CTRL_W_LOGICAL < WINDOW_CTRL_H_LOGICAL
                       ? WINDOW_CTRL_W_LOGICAL
                       : WINDOW_CTRL_H_LOGICAL;
    int slot_px = (int)llround((double)min_slot *
                               host_font_zoom_scale(h) * (double)s);
    int cap = slot_px - s;

    if (cap < 6)
      cap = slot_px;
    if (cap >= 6 && box > cap)
      box = cap;
  }
  return box;
}

double host_close_x_scale(const Host *h) {
  return (double)host_close_x_box_px(h) / HOST_CLOSE_X_BASE_BOX_LOGICAL;
}


/* Trich's right-side toolbar aligns the icons left of the drag spacer with the
 * main pane's right edge when the Assist sidebar is open, while minimize /
 * maximize / close stay at the window edge.
 *
 * A ready new build generation highlights the Restart control itself (accent
 * glyph colour, same hover colours as before), so no extra dot slot is
 * reserved and the Assist/Calendar/Options/Attention chain stays in place. */
static void host_toolbar_icon_x0(const Host *h, double *assist_x0,
                                 double *restart_x0) {
  double k = host_font_zoom_scale(h);
  double W = h ? (double)h->width : 0.0;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double total = WINDOW_CTRL_COUNT * slot +
                 (WINDOW_CTRL_COUNT - 1) * gap;
  double base = W - margin - total;
  double restart = base;
  double min_left = W - margin - (3.0 * slot + 2.0 * gap);
  double assist;
  int sidebar_open = h && h->assist.visible && h->assist.sep_x0 > 0;

  if (sidebar_open) {
    int s = h->scale > 0 ? h->scale : 1;
    double main_edge = (double)h->assist.sep_x0 / (double)s;
    double wanted = main_edge - slot;

    if (wanted + slot + gap > min_left)
      wanted = min_left - gap - slot;
    if (wanted < margin + slot + gap)
      wanted = margin + slot + gap;
    restart = wanted;
  }
  assist = restart - (slot + gap);
  if (assist_x0)
    *assist_x0 = assist;
  if (restart_x0)
    *restart_x0 = restart;
}


int host_assist_control_at(const Host *h, double lx, double ly) {
  double k = host_font_zoom_scale(h);
  double ax0, rx0;
  double top = (double)WINDOW_CTRL_TOP_LOGICAL * k;

  if (!h)
    return 0;
  host_toolbar_icon_x0(h, &ax0, &rx0);
  if (ly < top || ly >= top + (double)WINDOW_CTRL_H_LOGICAL * k)
    return 0;
  return lx >= ax0 && lx < ax0 + (double)WINDOW_CTRL_W_LOGICAL * k;
}


void host_assist_control_center(const Host *h, double *lx, double *ly) {
  double k = host_font_zoom_scale(h);
  double ax0, rx0;

  host_toolbar_icon_x0(h, &ax0, &rx0);
  if (lx)
    *lx = ax0 + (double)WINDOW_CTRL_W_LOGICAL * k / 2.0;
  if (ly)
    *ly = (double)WINDOW_CTRL_TOP_LOGICAL * k +
          (double)WINDOW_CTRL_H_LOGICAL * k / 2.0;
}


int host_assist_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";

  if (!h)
    return 0;
  printf("info assist_control action=toggle source=%s ok=1\n", src);
  fflush(stdout);
  return host_assist_set_enabled(h, !h->assist.enabled, src, "toggle");
}


/* Calendar titlebar icon (todo 220): top-bar mini-panel-style control left of
 * Assist/Restart. Geometry is logical (same coordinate space as
 * host_assist_control_at / host_window_control_at); hidden/clipped in windows
 * too narrow for the toolbar group. */
int host_calendar_control_geom(const Host *h, double *x0_out,
                               double *y0_out, double *w_out,
                               double *h_out) {
  double k = host_font_zoom_scale(h);
  double ax0, rx0;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double total = WINDOW_CTRL_COUNT * slot +
                 (WINDOW_CTRL_COUNT - 1) * gap;
  double cx;

  if (!h)
    return 0;
  if ((double)h->width < total + 2.0 * margin)
    return 0;
  if ((double)h->height <
      (double)(WINDOW_CTRL_TOP_LOGICAL + WINDOW_CTRL_H_LOGICAL) * k)
    return 0;
  host_toolbar_icon_x0(h, &ax0, &rx0);
  (void)rx0;
  cx = ax0 - (slot + gap);
  if (cx < margin)
    return 0;
  if (cx + slot > (double)h->width - margin)
    return 0;
  if (x0_out)
    *x0_out = cx;
  if (y0_out)
    *y0_out = (double)WINDOW_CTRL_TOP_LOGICAL * k;
  if (w_out)
    *w_out = slot;
  if (h_out)
    *h_out = (double)WINDOW_CTRL_H_LOGICAL * k;
  return 1;
}

int host_calendar_control_at(const Host *h, double lx, double ly) {
  double x0, y0, w, hh;

  if (!h || !host_calendar_control_geom(h, &x0, &y0, &w, &hh))
    return 0;
  return lx >= x0 && lx < x0 + w && ly >= y0 && ly < y0 + hh;
}

void host_calendar_control_center(const Host *h, double *lx, double *ly) {
  double x0, y0, w, hh;

  if (!host_calendar_control_geom(h, &x0, &y0, &w, &hh)) {
    if (lx)
      *lx = 0.0;
    if (ly)
      *ly = 0.0;
    return;
  }
  if (lx)
    *lx = x0 + w / 2.0;
  if (ly)
    *ly = y0 + hh / 2.0;
}

int host_calendar_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;
  int ok;

  if (!h)
    return 0;
  host_calendar_control_geom(h, &x0, &y0, &w, &hh);
  ok = host_execute_named(h, "calendar", src, "run") == HOST_CMD_OK;
  printf("info calendar_control action=open source=%s ok=%d x=%.2f y=%.2f "
         "w=%.2f h=%.2f\n", src, ok, x0, y0, w, hh);
  fflush(stdout);
  return ok;
}


/* Split titlebar control: Bred mini-panel Split icon immediately right of
 * Options and left of Calendar. Clicking runs `easy split` (split the pane, or
 * maximize it when already split). */
int host_split_control_geom(const Host *h, double *x0_out,
                            double *y0_out, double *w_out,
                            double *h_out) {
  double k = host_font_zoom_scale(h);
  double cx = 0.0, cy = 0.0, cw = 0.0, ch = 0.0;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double x;

  if (!h)
    return 0;
  if (!host_calendar_control_geom(h, &cx, &cy, &cw, &ch))
    return 0;
  x = cx - (slot + gap);
  if (x < margin)
    return 0;
  if (x0_out)
    *x0_out = x;
  if (y0_out)
    *y0_out = cy;
  if (w_out)
    *w_out = cw;
  if (h_out)
    *h_out = ch;
  return 1;
}

int host_split_control_at(const Host *h, double lx, double ly) {
  double x0, y0, w, hh;

  if (!h || !host_split_control_geom(h, &x0, &y0, &w, &hh))
    return 0;
  return lx >= x0 && lx < x0 + w && ly >= y0 && ly < y0 + hh;
}

void host_split_control_center(const Host *h, double *lx, double *ly) {
  double x0, y0, w, hh;

  if (!host_split_control_geom(h, &x0, &y0, &w, &hh)) {
    if (lx)
      *lx = 0.0;
    if (ly)
      *ly = 0.0;
    return;
  }
  if (lx)
    *lx = x0 + w / 2.0;
  if (ly)
    *ly = y0 + hh / 2.0;
}

int host_split_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const char *branch = !h || !h->svc ? "noop" :
                       (v && v->n_panes >= 2 ? "max" : "split");
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;
  int ok;

  if (!h)
    return 0;
  host_split_control_geom(h, &x0, &y0, &w, &hh);
  ok = host_execute_named(h, "easy split", src, "run") == HOST_CMD_OK;
  printf("info split_control action=easy-split branch=%s source=%s ok=%d "
         "x=%.2f y=%.2f w=%.2f h=%.2f\n", branch, src, ok, x0, y0, w, hh);
  fflush(stdout);
  return ok;
}


/* Options titlebar control: always visible, immediately left of Split (and
 * Calendar). Attention (the Code Overview indicator) sits immediately left of
 * Options (or left of the clock when shown) so it stays the leftmost top-bar
 * indicator. Clicking opens the Options overlay via the existing `options`
 * command. */
int host_options_control_geom(const Host *h, double *x0_out,
                              double *y0_out, double *w_out,
                              double *h_out) {
  double k = host_font_zoom_scale(h);
  double cx = 0.0, cy = 0.0, cw = 0.0, ch = 0.0;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double x;

  if (!h)
    return 0;
  if (!host_split_control_geom(h, &cx, &cy, &cw, &ch))
    return 0;
  x = cx - (slot + gap);
  if (x < margin)
    return 0;
  if (x0_out)
    *x0_out = x;
  if (y0_out)
    *y0_out = cy;
  if (w_out)
    *w_out = cw;
  if (h_out)
    *h_out = ch;
  return 1;
}

int host_options_control_at(const Host *h, double lx, double ly) {
  double x0, y0, w, hh;

  if (!h || !host_options_control_geom(h, &x0, &y0, &w, &hh))
    return 0;
  return lx >= x0 && lx < x0 + w && ly >= y0 && ly < y0 + hh;
}

void host_options_control_center(const Host *h, double *lx, double *ly) {
  double x0, y0, w, hh;

  if (!host_options_control_geom(h, &x0, &y0, &w, &hh)) {
    if (lx)
      *lx = 0.0;
    if (ly)
      *ly = 0.0;
    return;
  }
  if (lx)
    *lx = x0 + w / 2.0;
  if (ly)
    *ly = y0 + hh / 2.0;
}

int host_options_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;
  int ok;

  if (!h)
    return 0;
  host_options_control_geom(h, &x0, &y0, &w, &hh);
  ok = host_execute_named(h, "options", src, "run") == HOST_CMD_OK;
  printf("info options_control action=open source=%s ok=%d x=%.2f y=%.2f "
         "w=%.2f h=%.2f\n", src, ok, x0, y0, w, hh);
  fflush(stdout);
  return ok;
}


int host_topbar_clock_parse(const char *text, char out[8]) {
  int hh;
  int mm;

  if (!text || strlen(text) != 5 || text[2] != ':')
    return 0;
  if (text[0] < '0' || text[0] > '9' || text[1] < '0' || text[1] > '9' ||
      text[3] < '0' || text[3] > '9' || text[4] < '0' || text[4] > '9')
    return 0;
  hh = (text[0] - '0') * 10 + (text[1] - '0');
  mm = (text[3] - '0') * 10 + (text[4] - '0');
  if (hh > 23 || mm > 59)
    return 0;
  if (out)
    snprintf(out, 8, "%02d:%02d", hh, mm);
  return 1;
}

int host_topbar_clock_format(int hh, int mm, char out[8]) {
  if (hh < 0 || hh > 23 || mm < 0 || mm > 59)
    return 0;
  if (out)
    snprintf(out, 8, "%02d:%02d", hh, mm);
  return 1;
}

/* Milliseconds from wall-clock second/nanosecond to the next whole minute.
 * Clamped to [1, 60000] so the event loop always makes progress. */
int host_topbar_clock_remaining_ms(int sec, long nsec) {
  long long rem;

  if (sec < 0)
    sec = 0;
  if (sec > 59)
    sec = 59;
  if (nsec < 0)
    nsec = 0;
  if (nsec >= 1000000000L)
    nsec = 999999999L;
  rem = (long long)(60 - sec) * 1000LL - (long long)(nsec / 1000000L);
  if (rem < 1)
    rem = 1;
  if (rem > 60000)
    rem = 60000;
  return (int)rem;
}

/* Resolve the displayed clock text: a strict TRICH_TOPBAR_TIME=HH:MM test
 * hook wins (returns 1, source "env", env_state 1); empty/absent env reads the
 * real local wall clock (source "local", env_state 0); an invalid env value
 * falls back to the local clock with env_state 2 and is never logged raw. */
int host_topbar_clock_resolve(const Host *h, char out[8], char source[8],
                              int *env_state) {
  const char *env = getenv("TRICH_TOPBAR_TIME");
  int state = 0;

  (void)h;
  if (env && env[0]) {
    if (host_topbar_clock_parse(env, out)) {
      if (source)
        snprintf(source, 8, "%s", "env");
      if (env_state)
        *env_state = 1;
      return 1;
    }
    state = 2;
  }
  {
    time_t now = time(NULL);
    struct tm tmv;
    int hh = 0;
    int mm = 0;

    if (now != (time_t)-1 && localtime_r(&now, &tmv)) {
      hh = tmv.tm_hour;
      mm = tmv.tm_min;
    }
    host_topbar_clock_format(hh, mm, out);
  }
  if (source)
    snprintf(source, 8, "%s", "local");
  if (env_state)
    *env_state = state;
  return 0;
}

/* Deterministic capture/test modes hide the wall-clock string so PPM/log
 * comparisons stay reproducible across minute boundaries; the live
 * interactive event loop is the only default-showing mode. */
static int host_topbar_clock_deterministic(const Host *h) {
  const Options *o;

  if (!h)
    return 1;
  o = &h->opt;
  return o->script_path != NULL || o->scenario_path != NULL ||
         o->ppm_path != NULL || o->ppm_step_dir != NULL || o->ppm_final ||
         o->frame_path != NULL || o->trace_path != NULL ||
         o->state_path != NULL || o->exit_after_ready ||
         o->exit_after_seq > 0 || o->exit_after_ms > 0 ||
         o->exit_on_external_update || o->verify_frame_parity ||
         o->n_send_keys > 0 || o->send_text != NULL || o->has_send_point ||
         o->send_quit;
}

int host_topbar_clock_enabled(const Host *h) {
  const char *env;
  char tmp[8];

  if (!h)
    return 0;
  env = getenv("TRICH_TOPBAR_TIME");
  if (env && env[0] && host_topbar_clock_parse(env, tmp))
    return 1;
  if (!h->running)
    return 0;
  return !host_topbar_clock_deterministic(h);
}

static double host_topbar_clock_cell_logical(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;

  if (h && h->cell_w > 0.0)
    return h->cell_w / (double)s;
  return host_font_zoom_scale(h) * WINDOW_CTRL_BASE_FONT_PX * 0.6;
}

/* Logical-unit geometry of the fixed 5-cell clock slot: right-aligned with the
 * titlebar control gap immediately left of Options (or Split when Options is
 * hidden). Attention sits immediately left of the clock when it is shown,
 * so the top-bar order is Attention -> Clock -> Options -> Split -> Calendar
 * -> Assist and Attention stays the leftmost element. Hidden when it would
 * encroach on the left margin or the window is too narrow. */
int host_topbar_clock_geom(const Host *h, double *x0_out, double *y0_out,
                           double *w_out, double *h_out) {
  double k;
  double margin;
  double gap;
  double cw;
  double left = 0.0;
  double x0;
  double gx, gy, gw, gh;

  if (!h)
    return 0;
  k = host_font_zoom_scale(h);
  margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  cw = (double)HOST_TOPBAR_CLOCK_CHARS * host_topbar_clock_cell_logical(h);
  if (cw <= 0.0)
    return 0;
  if ((double)h->width < cw + 2.0 * margin)
    return 0;
  if ((double)h->height <
      (double)(WINDOW_CTRL_TOP_LOGICAL + WINDOW_CTRL_H_LOGICAL) * k)
    return 0;
  if (host_options_control_geom(h, &gx, &gy, &gw, &gh))
    left = gx;
  else if (host_split_control_geom(h, &gx, &gy, &gw, &gh))
    left = gx;
  else if (host_calendar_control_geom(h, &gx, &gy, &gw, &gh))
    left = gx;
  else
    return 0;
  x0 = left - gap - cw;
  if (x0 < margin)
    return 0;
  if (x0 + cw > (double)h->width - margin)
    return 0;
  if (x0_out)
    *x0_out = x0;
  if (y0_out)
    *y0_out = (double)WINDOW_CTRL_TOP_LOGICAL * k;
  if (w_out)
    *w_out = cw;
  if (h_out)
    *h_out = (double)WINDOW_CTRL_H_LOGICAL * k;
  return 1;
}

/* Refresh the cached clock text/visibility and log transitions (shown text,
 * source, geometry, env-state metadata; never the raw env value). Called from
 * the event loop (from_loop=1 schedules a redraw on minute change) and at
 * render time (from_loop=0, current frame already paints the new text). */
void host_topbar_clock_sync(Host *h, int from_loop) {
  int fits;
  int env_state = 0;
  char text[8] = "";
  char source[8] = "";
  double gx = 0.0, gy = 0.0, gw = 0.0, gh = 0.0;

  if (!h)
    return;
  fits = host_topbar_clock_enabled(h) &&
         host_topbar_clock_geom(h, &gx, &gy, &gw, &gh);
  if (fits)
    (void)host_topbar_clock_resolve(h, text, source, &env_state);
  if (strcmp(h->host_topbar_clock_text, text) == 0 &&
      strcmp(h->host_topbar_clock_source, source) == 0 &&
      h->host_topbar_clock_shown == fits &&
      h->host_topbar_clock_x0 == (fits ? gx : 0.0) &&
      h->host_topbar_clock_y0 == (fits ? gy : 0.0) &&
      h->host_topbar_clock_w == (fits ? gw : 0.0) &&
      h->host_topbar_clock_h == (fits ? gh : 0.0))
    return;
  snprintf(h->host_topbar_clock_text, sizeof(h->host_topbar_clock_text), "%s",
           text);
  snprintf(h->host_topbar_clock_source, sizeof(h->host_topbar_clock_source),
           "%s", source);
  h->host_topbar_clock_shown = fits;
  h->host_topbar_clock_x0 = fits ? gx : 0.0;
  h->host_topbar_clock_y0 = fits ? gy : 0.0;
  h->host_topbar_clock_w = fits ? gw : 0.0;
  h->host_topbar_clock_h = fits ? gh : 0.0;
  printf("info host_topbar_clock shown=%d text=\"%s\" source=%s env=%s "
         "x=%.2f y=%.2f w=%.2f h=%.2f\n",
         fits, fits ? text : "-", fits ? source : "none",
         env_state == 1 ? "valid" : (env_state == 2 ? "invalid" : "none"),
         h->host_topbar_clock_x0, h->host_topbar_clock_y0,
         h->host_topbar_clock_w, h->host_topbar_clock_h);
  if (from_loop)
    h->redraw_needed = 1;
}

int host_topbar_clock_wake_ms(void) {
  struct timespec ts;

  if (clock_gettime(CLOCK_REALTIME, &ts) != 0)
    return 60000;
  return host_topbar_clock_remaining_ms((int)(ts.tv_sec % 60),
                                       (long)ts.tv_nsec);
}


/* Attention titlebar control: always present while the top-bar controls fit,
 * and always the leftmost top-bar element (immediately left of the clock when
 * shown, else left of Options). Red while pending attention exists (clicking
 * advances like A-g n); plain otherwise (clicking opens Code Overview). */
int host_attention_control_geom(const Host *h, double *x0_out,
                                double *y0_out, double *w_out,
                                double *h_out) {
  double k = host_font_zoom_scale(h);
  double cx = 0.0, cy = 0.0, cw = 0.0, ch = 0.0;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double x;

  /* Attention is always the leftmost top-bar element: anchor it immediately
   * left of the clock when shown, else immediately left of Options. */
  if (host_topbar_clock_enabled(h) &&
      host_topbar_clock_geom(h, &cx, &cy, &cw, &ch)) {
    /* anchored to the clock slot */
  }
  else if (host_options_control_geom(h, &cx, &cy, &cw, &ch)) {
    /* clock hidden (deterministic capture/narrow): anchor to Options */
  }
  else {
    return 0;
  }
  x = cx - (slot + gap);
  if (x < margin)
    return 0;
  if (x0_out)
    *x0_out = x;
  if (y0_out)
    *y0_out = cy;
  if (w_out)
    *w_out = slot;
  if (h_out)
    *h_out = ch;
  return 1;
}

int host_attention_control_at(const Host *h, double lx, double ly) {
  double x0, y0, w, hh;

  if (!h || !host_attention_control_geom(h, &x0, &y0, &w, &hh))
    return 0;
  return lx >= x0 && lx < x0 + w && ly >= y0 && ly < y0 + hh;
}

void host_attention_control_center(const Host *h, double *lx, double *ly) {
  double x0, y0, w, hh;

  if (!host_attention_control_geom(h, &x0, &y0, &w, &hh)) {
    if (lx)
      *lx = 0.0;
    if (ly)
      *ly = 0.0;
    return;
  }
  if (lx)
    *lx = x0 + w / 2.0;
  if (ly)
    *ly = y0 + hh / 2.0;
}

int host_attention_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;
  int count = v ? v->n_attention : 0;
  const char *action = count > 0 ? "next" : "open";
  int ok;

  if (!h)
    return 0;
  host_attention_control_geom(h, &x0, &y0, &w, &hh);
  ok = host_execute_named(h, count > 0 ? "attention next" : "code overview",
                          src, "run") == HOST_CMD_OK;
  printf("info attention_control action=%s source=%s ok=%d count=%d "
         "x=%.2f y=%.2f w=%.2f h=%.2f\n", action, src, ok, count, x0, y0, w,
         hh);
  fflush(stdout);
  return ok;
}


/* ---------- published build generation readiness indicator ---------- */

static int host_build_generation_id_valid(const char *id) {
  size_t i;
  size_t n;

  if (!id || !id[0])
    return 0;
  n = strlen(id);
  if (n >= HOST_BUILD_GENERATION_ID_CAP || strcmp(id, ".") == 0 ||
      strcmp(id, "..") == 0)
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char c = (unsigned char)id[i];

    if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
          (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'))
      return 0;
  }
  return 1;
}

static int host_build_generation_exec_ok(const char *root, const char *id,
                                         const char *name) {
  char path[HOST_BUILD_GENERATION_ROOT_CAP + HOST_BUILD_GENERATION_ID_CAP + 64];
  struct stat st;

  if (!root || !root[0] || !host_build_generation_id_valid(id) || !name ||
      !name[0])
    return 0;
  if (snprintf(path, sizeof(path), "%s/%s/%s", root, id, name) >=
      (int)sizeof(path))
    return 0;
  if (stat(path, &st) != 0 || !S_ISREG(st.st_mode))
    return 0;
  return access(path, X_OK) == 0;
}

static int host_build_generation_candidate_complete(const char *root,
                                                    const char *id) {
  return host_build_generation_exec_ok(root, id, "trich") &&
         host_build_generation_exec_ok(root, id, "trich-service") &&
         host_build_generation_exec_ok(root, id, "trich-host");
}

static int host_build_generation_read_pointer(const char *root, char *out,
                                              size_t cap) {
  char path[HOST_BUILD_GENERATION_ROOT_CAP + 32];
  char buf[HOST_BUILD_GENERATION_ID_CAP + 16];
  FILE *f;
  size_t n;
  size_t start;
  size_t end;

  if (!root || !root[0] || !out || cap == 0)
    return 0;
  out[0] = '\0';
  if (snprintf(path, sizeof(path), "%s/active", root) >= (int)sizeof(path))
    return 0;
  f = fopen(path, "rb");
  if (!f)
    return 0;
  n = fread(buf, 1, sizeof(buf) - 1, f);
  fclose(f);
  buf[n] = '\0';
  start = 0;
  end = n;
  while (start < end &&
         (buf[start] == ' ' || buf[start] == '\t' ||
          buf[start] == '\r' || buf[start] == '\n'))
    start++;
  while (end > start &&
         (buf[end - 1] == ' ' || buf[end - 1] == '\t' ||
          buf[end - 1] == '\r' || buf[end - 1] == '\n'))
    end--;
  if (end <= start || end - start >= cap)
    return 0;
  memcpy(out, buf + start, end - start);
  out[end - start] = '\0';
  if (!host_build_generation_id_valid(out)) {
    out[0] = '\0';
    return 0;
  }
  return 1;
}

void host_build_generation_init(Host *h) {
  const char *root;
  const char *id;
  HostBuildGeneration *bg;
  size_t rl;
  size_t il;

  if (!h)
    return;
  free(h->build_generation);
  h->build_generation = NULL;
  root = getenv("TRICH_BUILD_GENERATION_ROOT");
  id = getenv("TRICH_BUILD_GENERATION_ID");
  if (!root || !root[0] || !id || !id[0])
    return;
  rl = strlen(root);
  il = strlen(id);
  if (rl >= HOST_BUILD_GENERATION_ROOT_CAP ||
      il >= HOST_BUILD_GENERATION_ID_CAP ||
      !host_build_generation_id_valid(id))
    return;
  bg = calloc(1, sizeof(*bg));
  if (!bg)
    return;
  memcpy(bg->root, root, rl + 1);
  memcpy(bg->current, id, il + 1);
  h->build_generation = bg;
  (void)host_build_generation_poll(h, 1, "init");
}

int host_build_generation_poll(Host *h, int force, const char *source) {
  HostBuildGeneration *bg;
  char active[HOST_BUILD_GENERATION_ID_CAP];
  char next[HOST_BUILD_GENERATION_ID_CAP];
  int was_ready;
  int now_ready;

  if (!h || !h->build_generation)
    return 0;
  bg = h->build_generation;
  if (!force && bg->next_ms > 0.0 && now_ms() < bg->next_ms)
    return 0;
  bg->next_ms = now_ms() + (double)HOST_BUILD_GENERATION_POLL_MS;
  was_ready = bg->ready_id[0] != '\0';
  next[0] = '\0';
  if (host_build_generation_read_pointer(bg->root, active, sizeof(active)) &&
      strcmp(active, bg->current) != 0 &&
      host_build_generation_candidate_complete(bg->root, active)) {
    snprintf(next, sizeof(next), "%s", active);
  }
  if (strcmp(next, bg->ready_id) == 0)
    return 0;
  snprintf(bg->ready_id, sizeof(bg->ready_id), "%s", next);
  now_ready = bg->ready_id[0] != '\0';
  printf("info build_generation ready=%d ready_id=%s current=%s source=%s\n",
         now_ready, now_ready ? bg->ready_id : "-",
         bg->current[0] ? bg->current : "-",
         source && source[0] ? source : "poll");
  fflush(stdout);
  h->redraw_needed = 1;
  return was_ready != now_ready ? 1 : 0;
}

void host_build_generation_tick(Host *h, double now_ms_value) {
  HostBuildGeneration *bg;

  if (!h || !h->build_generation)
    return;
  bg = h->build_generation;
  if (bg->next_ms > 0.0 && now_ms_value < bg->next_ms)
    return;
  (void)host_build_generation_poll(h, 1, "tick");
}

int host_generation_control_visible(const Host *h) {
  return h && h->build_generation && h->build_generation->ready_id[0] != '\0';
}

int host_generation_control_geom(const Host *h, double *x0_out,
                                 double *y0_out, double *w_out,
                                 double *h_out) {
  double k = host_font_zoom_scale(h);
  double W = h ? (double)h->width : 0.0;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double total = WINDOW_CTRL_COUNT * slot +
                 (WINDOW_CTRL_COUNT - 1) * gap;
  double ax0 = 0.0, rx0 = 0.0;

  if (!host_generation_control_visible(h))
    return 0;
  if (W < total + 2.0 * margin ||
      (double)h->height <
          (double)(WINDOW_CTRL_TOP_LOGICAL + WINDOW_CTRL_H_LOGICAL) * k)
    return 0;
  host_toolbar_icon_x0(h, &ax0, &rx0);
  (void)ax0;
  if (rx0 < margin || rx0 + slot > W - margin)
    return 0;
  if (x0_out)
    *x0_out = rx0;
  if (y0_out)
    *y0_out = (double)WINDOW_CTRL_TOP_LOGICAL * k;
  if (w_out)
    *w_out = slot;
  if (h_out)
    *h_out = (double)WINDOW_CTRL_H_LOGICAL * k;
  return 1;
}

int host_generation_control_at(const Host *h, double lx, double ly) {
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;

  if (!h || !host_generation_control_geom(h, &x0, &y0, &w, &hh))
    return 0;
  return lx >= x0 && lx < x0 + w && ly >= y0 && ly < y0 + hh;
}

void host_generation_control_center(const Host *h, double *lx, double *ly) {
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;

  if (!host_generation_control_geom(h, &x0, &y0, &w, &hh)) {
    if (lx)
      *lx = 0.0;
    if (ly)
      *ly = 0.0;
    return;
  }
  if (lx)
    *lx = x0 + w / 2.0;
  if (ly)
    *ly = y0 + hh / 2.0;
}

int host_generation_control_action(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "pointer";
  double x0 = 0.0, y0 = 0.0, w = 0.0, hh = 0.0;

  if (!host_generation_control_visible(h)) {
    printf("info build_generation_control action=restart source=%s ok=0 "
           "ready_id=- x=0.00 y=0.00 w=0.00 h=0.00\n", src);
    fflush(stdout);
    return 0;
  }
  (void)host_generation_control_geom(h, &x0, &y0, &w, &hh);
  printf("info build_generation_control action=restart source=%s ok=1 "
         "ready_id=%s x=%.2f y=%.2f w=%.2f h=%.2f\n",
         src, h->build_generation->ready_id, x0, y0, w, hh);
  fflush(stdout);
  (void)host_quit_request(h, 1, src);
  return 1;
}

void host_restart_request(Host *h, const char *source) {
  if (!h)
    return;
  h->restart_requested = 1;
  h->running = 0;
  h->redraw_needed = 0;
  printf("info host_restart source=%s ok=1\n",
         source && source[0] ? source : "command");
  fflush(stdout);
}


/* Logical rect of one right-side window control, sharing the same scaled
 * slot/gap/margin/restart-placement math as hit testing and drawing. */
static void host_window_control_slot_rect(const Host *h, int which,
                                          double *x_out, double *y_out,
                                          double *w_out, double *h_out) {
  double k = host_font_zoom_scale(h);
  double W = h ? (double)h->width : 0.0;
  double margin = (double)WINDOW_CTRL_MARGIN_LOGICAL * k;
  double slot = (double)WINDOW_CTRL_W_LOGICAL * k;
  double gap = (double)WINDOW_CTRL_GAP_LOGICAL * k;
  double total = WINDOW_CTRL_COUNT * slot +
                 (WINDOW_CTRL_COUNT - 1) * gap;
  double base = W - margin - total;
  double ax0 = 0.0, rx0 = 0.0;
  double x;

  host_toolbar_icon_x0(h, &ax0, &rx0);
  (void)ax0;
  x = which == 0 ? rx0 : base + (double)which * (slot + gap);
  if (x_out)
    *x_out = x;
  if (y_out)
    *y_out = (double)WINDOW_CTRL_TOP_LOGICAL * k;
  if (w_out)
    *w_out = slot;
  if (h_out)
    *h_out = (double)WINDOW_CTRL_H_LOGICAL * k;
}


uint32_t host_window_resize_edges_at(const Host *h, double lx, double ly) {
  uint32_t edges = 0;
  double band = (double)HOST_WINDOW_RESIZE_EDGE_LOGICAL;
  double W;
  double H;

  if (!h || h->width <= 0 || h->height <= 0)
    return 0;
  if (h->max_state || h->fullscreen_state)
    return 0;
  W = (double)h->width;
  H = (double)h->height;
  if (!(lx >= 0.0 && ly >= 0.0 && lx < W && ly < H))
    return 0;
  if (lx < band)
    edges |= XDG_TOPLEVEL_RESIZE_EDGE_LEFT;
  else if (lx >= W - band)
    edges |= XDG_TOPLEVEL_RESIZE_EDGE_RIGHT;
  if (ly < band)
    edges |= XDG_TOPLEVEL_RESIZE_EDGE_TOP;
  else if (ly >= H - band)
    edges |= XDG_TOPLEVEL_RESIZE_EDGE_BOTTOM;
  return edges;
}


int host_window_control_at(const Host *h, double lx, double ly) {
  double k = host_font_zoom_scale(h);
  double ax0, rx0;
  double top;
  int i;

  if (!h)
    return -1;
  host_toolbar_icon_x0(h, &ax0, &rx0);
  (void)ax0;
  (void)rx0;
  top = (double)WINDOW_CTRL_TOP_LOGICAL * k;
  if (ly < top || ly >= top + (double)WINDOW_CTRL_H_LOGICAL * k)
    return -1;
  for (i = 0; i < WINDOW_CTRL_COUNT; i++) {
    double bx, by, bw, bh;

    host_window_control_slot_rect(h, i, &bx, &by, &bw, &bh);
    (void)by;
    (void)bh;
    if (lx >= bx && lx < bx + bw)
      return i;
  }
  return -1;
}


void host_window_control_center(const Host *h, int which,
                                       double *lx, double *ly) {
  double bx, by, bw, bh;

  if (which < 0 || which >= WINDOW_CTRL_COUNT)
    return;
  host_window_control_slot_rect(h, which, &bx, &by, &bw, &bh);
  if (lx)
    *lx = bx + bw / 2.0;
  if (ly)
    *ly = by + bh / 2.0;
}


int host_window_control_action(Host *h, int which, const char *source) {
  const char *action;
  const char *src = source ? source : "pointer";
  int restart = 0;

  if (!h || which < 0 || which >= WINDOW_CTRL_COUNT)
    return 0;
  if (which == 0) {
    action = "restart";
    restart = 1;
  }
  else if (which == 1) {
    action = "minimize";
    if (h->xdg_toplevel)
      xdg_toplevel_set_minimized(h->xdg_toplevel);
  }
  else if (which == 2) {
    if (h->max_state) {
      action = "unmaximize";
      if (h->xdg_toplevel)
        xdg_toplevel_unset_maximized(h->xdg_toplevel);
    }
    else {
      action = "maximize";
      if (h->xdg_toplevel)
        xdg_toplevel_set_maximized(h->xdg_toplevel);
    }
  }
  else {
    action = "close";
  }
  printf("info window_control action=%s source=%s which=%d ok=%d\n", action,
         src, which, h->xdg_toplevel != NULL);
  fflush(stdout);
  if (restart)
    (void)host_quit_request(h, 1, src);
  else if (which == 3)
    (void)host_quit_request(h, 0, src);
  return 1;
}


void draw_window_controls(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  double k = host_font_zoom_scale(h);
  double sc = (double)s * k;
  int bw = (int)llround((double)WINDOW_CTRL_W_LOGICAL * sc);
  int bh = (int)llround((double)WINDOW_CTRL_H_LOGICAL * sc);
  double top_d = (double)WINDOW_CTRL_TOP_LOGICAL * sc;
  double total_d =
      ((double)WINDOW_CTRL_COUNT * (double)WINDOW_CTRL_W_LOGICAL +
       (double)(WINDOW_CTRL_COUNT - 1) * (double)WINDOW_CTRL_GAP_LOGICAL) *
      sc;
  double margin_d = (double)WINDOW_CTRL_MARGIN_LOGICAL * sc;
  int top = (int)llround(top_d);
  double ax0, rx0;
  int assist_x;
  int clip_y1;
  int i;

  if ((double)b->w < total_d + 2.0 * margin_d ||
      (double)b->h < top_d + (double)WINDOW_CTRL_H_LOGICAL * sc + margin_d)
    return;
  /* Titlebar chrome never paints below the topbar row into the first content
   * row (matters under the compact legacy line-height baseline). */
  clip_y1 = h->content_top > 0 && h->content_top < b->h ? h->content_top
                                                         : b->h;
  host_toolbar_icon_x0(h, &ax0, &rx0);
  assist_x = (int)llround(ax0 * (double)s);
  (void)rx0;
  host_topbar_clock_sync(h, 0);
  {
    double cxl, cyl, cwl, chl;

    if (h->host_topbar_clock_shown && h->host_topbar_clock_text[0] &&
        host_topbar_clock_geom(h, &cxl, &cyl, &cwl, &chl)) {
      int bx = (int)llround(cxl * (double)s);
      int by = (int)llround(cyl * (double)s);
      int bw2 = (int)llround(cwl * (double)s);
      int bh2 = (int)llround(chl * (double)s);
      HostColor cbg = pal->status_bg;
      HostColor cfg = pal->text_primary;
      int saved_visual = h->visual_collecting;

      buf_fill_color(b, bx, by, bx + bw2, by + bh2, cbg);
      /* Clock text is window chrome: never part of the selectable visual
       * document (topbar clicks stay click-to-execute, never text selection). */
      h->visual_collecting = 0;
      draw_text_run(h, b, h->host_topbar_clock_text,
                    strlen(h->host_topbar_clock_text), (double)bx,
                    (double)h->ascent_px, bx, by, bx + bw2, by + bh2, cfg,
                    0);
      h->visual_collecting = saved_visual;
    }
  }
  {
    double cxl, cyl, cwl, chl;

    if (host_calendar_control_geom(h, &cxl, &cyl, &cwl, &chl)) {
      int bx = (int)llround(cxl * (double)s);
      int by = (int)llround(cyl * (double)s);
      int bw2 = (int)llround(cwl * (double)s);
      int bh2 = (int)llround(chl * (double)s);
      int hovered = h && h->pointer_in &&
                    h->pointer_x >= cxl && h->pointer_x < cxl + cwl &&
                    h->pointer_y >= cyl && h->pointer_y < cyl + chl;
      HostColor cbg = hovered ? pal->background : pal->status_bg;
      HostColor cfg = pal->text_primary;

      buf_fill_color(b, bx, by, bx + bw2, by + bh2, cbg);
      host_draw_calendar_icon(b, bx, by, bw2, bh2, sc, cfg, 0, 0, b->w,
                              clip_y1);
    }
  }
  {
    double oxl, oyl, owl, ohl;

    if (host_options_control_geom(h, &oxl, &oyl, &owl, &ohl)) {
      int bx = (int)llround(oxl * (double)s);
      int by = (int)llround(oyl * (double)s);
      int bw2 = (int)llround(owl * (double)s);
      int bh2 = (int)llround(ohl * (double)s);
      int hovered = h && h->pointer_in &&
                    h->pointer_x >= oxl && h->pointer_x < oxl + owl &&
                    h->pointer_y >= oyl && h->pointer_y < oyl + ohl;
      HostColor cbg = hovered ? pal->background : pal->status_bg;
      HostColor cfg = pal->text_primary;

      buf_fill_color(b, bx, by, bx + bw2, by + bh2, cbg);
      host_draw_options_icon(b, bx, by, bw2, bh2, sc, cfg, 0, 0, b->w,
                             clip_y1);
    }
  }
  {
    double sxl, syl, swl, shl;

    if (host_split_control_geom(h, &sxl, &syl, &swl, &shl)) {
      int bx = (int)llround(sxl * (double)s);
      int by = (int)llround(syl * (double)s);
      int bw2 = (int)llround(swl * (double)s);
      int bh2 = (int)llround(shl * (double)s);
      int hovered = h && h->pointer_in &&
                    h->pointer_x >= sxl && h->pointer_x < sxl + swl &&
                    h->pointer_y >= syl && h->pointer_y < syl + shl;
      HostColor cbg = hovered ? pal->background : pal->status_bg;
      HostColor cfg = pal->text_primary;

      buf_fill_color(b, bx, by, bx + bw2, by + bh2, cbg);
      host_draw_split_icon(b, bx, by, bw2, bh2, sc, cfg, 0, 0, b->w,
                           clip_y1);
    }
  }
  {
    double axl, ayl, awl, ahl;

    if (host_attention_control_geom(h, &axl, &ayl, &awl, &ahl)) {
      int bx = (int)llround(axl * (double)s);
      int by = (int)llround(ayl * (double)s);
      int bw2 = (int)llround(awl * (double)s);
      int bh2 = (int)llround(ahl * (double)s);
      int hovered = h && h->pointer_in &&
                    h->pointer_x >= axl && h->pointer_x < axl + awl &&
                    h->pointer_y >= ayl && h->pointer_y < ayl + ahl;
      HostColor cbg = hovered ? pal->background : pal->status_bg;
      /* Red while pending attention has a next item; plain otherwise. */
      const ServiceView *av = h && h->svc ? service_client_view(h->svc) : NULL;
      HostColor cfg =
          (av && av->n_attention > 0) ? pal->syntax[SYN_ERROR] : pal->text_primary;

      buf_fill_color(b, bx, by, bx + bw2, by + bh2, cbg);
      host_draw_attention_icon(b, bx, by, bw2, bh2, sc, cfg, 0, 0, b->w,
                               clip_y1);
    }
  }
  {
    int bx = assist_x;
    int cx;
    int cy = top + bh / 2;
    int x;
    int y;
    int dx;
    int th = host_chrome_icon_stroke(sc);
    HostColor fg = (h->assist.visible || h->assist.enabled)
                       ? pal->text_emph
                       : pal->text_dim;
    int line_x = bx + (bw * 5) / 24;
    int tri_base_x = bx + (bw * 9) / 24;
    int tri_tip_x = bx + (bw * 16) / 24;
    int tri_half = (bh * 4) / 24;
    int dash_on = (int)llround(3.0 * sc);
    int dash_off = (int)llround(2.0 * sc);
    int pad_y = (int)llround(2.0 * sc);

    if (dash_on < 1)
      dash_on = 1;
    if (dash_off < 1)
      dash_off = 1;
    if (pad_y < 1)
      pad_y = 1;
    cx = bx + bw / 2;
    (void)cx;
    buf_fill_color(b, bx, top, bx + bw, top + bh, pal->status_bg);
    for (y = top + pad_y; y < top + bh - pad_y && y < clip_y1; y++) {
      int off = (y - top) % (dash_on + dash_off);

      if (off < dash_on)
        for (dx = 0; dx < th; dx++)
          buf_set_color(b, line_x + dx, y, fg);
    }
    for (y = cy - tri_half; y <= cy + tri_half && y < clip_y1; y++) {
      int dist = y < cy ? cy - y : y - cy;
      int span = tri_half > 0
                     ? ((tri_tip_x - tri_base_x) * (tri_half - dist)) /
                           tri_half
                     : 0;
      int x1 = tri_base_x + span;

      for (x = tri_base_x; x <= x1; x++)
        buf_set_color(b, x, y, fg);
    }
  }
  for (i = 0; i < WINDOW_CTRL_COUNT; i++) {
    double sxl, syl, swl, shl;
    int bx, by, bw2, bh2;
    int cx;
    int cy;
    int r;
    int th;
    int t;
    int d;
    /* Window titlebar controls use the regular titlebar text token
     * (text_primary), matching calendar/options/split/attention and Bred's
     * regular --clr-text icons; red SYN_ERROR stays reserved for
     * errors/attention. */
    HostColor fg = pal->text_primary;
    HostColor bg = pal->status_bg;
    int hovered;

    host_window_control_slot_rect(h, i, &sxl, &syl, &swl, &shl);
    bx = (int)llround(sxl * (double)s);
    by = (int)llround(syl * (double)s);
    bw2 = (int)llround(swl * (double)s);
    bh2 = (int)llround(shl * (double)s);
    hovered = h && h->pointer_in && h->pointer_x >= sxl &&
              h->pointer_x < sxl + swl && h->pointer_y >= syl &&
              h->pointer_y < syl + shl;
    if (i == 0 && host_generation_control_visible(h)) {
      /* New build ready: highlight the Restart control with the accent colour
       * and the same hover colours the old titlebar dot used. */
      fg = hovered ? pal->text_emph : pal->prompt_border;
      if (fg.r == 0 && fg.g == 0 && fg.b == 0)
        fg = pal->text_emph;
      if (hovered)
        bg = pal->background;
    }
    cx = bx + bw2 / 2;
    cy = by + bh2 / 2;
    r = (int)llround((double)(bw2 < bh2 ? bw2 : bh2) * 0.32);
    if (r < 1)
      r = 1;
    th = host_chrome_icon_stroke(sc);
    if (by < clip_y1) {
      int fy1 = by + bh2 < clip_y1 ? by + bh2 : clip_y1;

      buf_fill_color(b, bx, by, bx + bw2, fy1, bg);
    }
    if (i == 0) {
      /* Trich restart glyph (img/restart.svg): broken-ring power symbol open
       * at the top, vertical stroke from above the ring to the center. */
      double rr = (double)(bh2 / 3);
      int x;
      int y;

      if (rr < 4.0 * sc)
        rr = 4.0 * sc;
      for (y = by; y < by + bh2 && y < clip_y1; y++) {
        for (x = bx; x < bx + bw2; x++) {
          double dx = (double)(x - cx);
          double dy = (double)(y - cy);
          double dist = sqrt(dx * dx + dy * dy);
          double ang = atan2(dx, -dy);
          int draw = 0;

          if (dist >= rr - 0.9 * sc && dist <= rr + 0.9 * sc &&
              (dy >= 0.0 || fabs(ang) >= M_PI / 6.0))
            draw = 1;
          if (fabs(dx) < 1.0 * sc &&
              (double)y >= (double)cy - rr * 1.15 &&
              (double)y <= (double)cy && dy <= 0.0)
            draw = 1;
          if (draw)
            buf_set_color(b, x, y, fg);
        }
      }
    }
    else if (i == 1) {
      for (t = -r; t <= r; t++)
        for (d = 0; d < th; d++)
          buf_set_color(b, cx + t, cy - th / 2 + d, fg);
    }
    else if (i == 2) {
      for (t = -r; t <= r; t++)
        for (d = 0; d < th; d++) {
          buf_set_color(b, cx + t, cy - r + d, fg);
          buf_set_color(b, cx + t, cy + r - d, fg);
          buf_set_color(b, cx - r + d, cy + t, fg);
          buf_set_color(b, cx + r - d, cy + t, fg);
        }
    }
    else {
      /* Shared close-x glyph geometry/stroke/color source (todo 168): same
       * renderer and optical box as the per-pane modeline/Dir close slots and
       * regular modeline mode icons at every font zoom/display scale. */
      host_draw_close_x_glyph(b, cx, cy, host_close_x_scale(h), fg, 0, 0,
                              b->w, clip_y1);
    }
  }
}


const char *host_cursor_kind_name(int kind) {
  switch (kind) {
  case HOST_CURSOR_KIND_POINTER:
    return "pointer";
  case HOST_CURSOR_KIND_TEXT:
    return "text";
  case HOST_CURSOR_KIND_HELP:
    return "help";
  case HOST_CURSOR_KIND_RESIZE_H:
    return "resize-h";
  case HOST_CURSOR_KIND_RESIZE_V:
    return "resize-v";
  case HOST_CURSOR_KIND_RESIZE_NWSE:
    return "resize-nwse";
  case HOST_CURSOR_KIND_RESIZE_NESW:
    return "resize-nesw";
  default:
    return "default";
  }
}


static int host_cursor_trim_span(const char *s, const char **out,
                                 size_t *out_len) {
  const char *p = s ? s : "";
  const char *e;

  while (*p && isspace((unsigned char)*p))
    p++;
  e = p + strlen(p);
  while (e > p && isspace((unsigned char)e[-1]))
    e--;
  if (out)
    *out = p;
  if (out_len)
    *out_len = (size_t)(e - p);
  return (int)(e - p);
}


static int host_cursor_parse_size_text(const char *s, int *out) {
  char buf[64];
  const char *p;
  size_t n;
  char *end = NULL;
  long v;

  if (!out)
    return 0;
  host_cursor_trim_span(s, &p, &n);
  if (n == 0 || n >= sizeof(buf))
    return 0;
  memcpy(buf, p, n);
  buf[n] = '\0';
  p = buf;
  if (n >= 2 && ((p[0] == '"' && p[n - 1] == '"') ||
                 (p[0] == '\'' && p[n - 1] == '\''))) {
    p++;
    buf[n - 1] = '\0';
  }
  if (!p[0])
    return 0;
  errno = 0;
  v = strtol(p, &end, 10);
  if (errno || end == p)
    return 0;
  while (end && *end && isspace((unsigned char)*end))
    end++;
  if (end && *end)
    return 0;
  if (v < HOST_CURSOR_MIN_SIZE || v > HOST_CURSOR_MAX_SIZE)
    return 0;
  *out = (int)v;
  return 1;
}


static int host_cursor_clean_theme(const char *s, char *out, size_t cap) {
  const char *p;
  const char *e;
  size_t n;
  size_t i;

  if (!s || !out || cap < 2)
    return 0;
  n = (size_t)host_cursor_trim_span(s, &p, &n);
  e = p + n;
  if (n >= 2 && ((p[0] == '"' && e[-1] == '"') ||
                 (p[0] == '\'' && e[-1] == '\''))) {
    p++;
    e--;
    n -= 2;
  }
  if (n == 0 || n >= cap)
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char c = (unsigned char)p[i];

    if (c < 0x20 || c > 0x7e || c == '/' || c == '\\')
      return 0;
  }
  memcpy(out, p, n);
  out[n] = '\0';
  return 1;
}


static void host_cursor_cfg_set_size(HostCursorConfig *cfg, int size,
                                     const char *source) {
  if (!cfg || cfg->have_size || !source)
    return;
  if (size < HOST_CURSOR_MIN_SIZE || size > HOST_CURSOR_MAX_SIZE)
    return;
  cfg->have_size = 1;
  cfg->size = size;
  snprintf(cfg->size_source, sizeof(cfg->size_source), "%s", source);
}


static void host_cursor_cfg_set_theme(HostCursorConfig *cfg, const char *raw,
                                      const char *source) {
  char clean[128];

  if (!cfg || cfg->have_theme || !source)
    return;
  if (!host_cursor_clean_theme(raw, clean, sizeof(clean)))
    return;
  cfg->have_theme = 1;
  snprintf(cfg->theme, sizeof(cfg->theme), "%s", clean);
  snprintf(cfg->theme_source, sizeof(cfg->theme_source), "%s", source);
}


static int host_cursor_cfg_done(const HostCursorConfig *cfg) {
  return cfg && cfg->have_size && cfg->have_theme;
}


static int host_cursor_read_file(const char *path, char *buf, size_t cap) {
  int fd;
  struct stat st;
  size_t total = 0;
  ssize_t r;

  if (!path || !path[0] || !buf || cap < 2)
    return -1;
  fd = open(path, O_RDONLY | O_CLOEXEC);
  if (fd < 0)
    return -1;
  if (fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) {
    close(fd);
    return -1;
  }
  while (total + 1 < cap) {
    r = read(fd, buf + total, cap - 1 - total);
    if (r < 0) {
      if (errno == EINTR)
        continue;
      close(fd);
      return -1;
    }
    if (r == 0)
      break;
    total += (size_t)r;
  }
  close(fd);
  buf[total] = '\0';
  return (int)total;
}


static int host_cursor_join_path(char *out, size_t cap, const char *base,
                                 const char *rel) {
  int n;

  if (!out || !base || !base[0] || !rel)
    return 0;
  n = snprintf(out, cap, "%s/%s", base, rel);
  return n > 0 && (size_t)n < cap;
}


static void host_cursor_parse_ini_text(const char *text,
                                       const char *want_section,
                                       const char *size_key,
                                       const char *theme_key,
                                       const char *source,
                                       HostCursorConfig *cfg) {
  const char *p = text;
  char section[128] = "";

  if (!text || !cfg)
    return;
  while (*p && !host_cursor_cfg_done(cfg)) {
    const char *line = p;
    size_t len;
    char buf[1024];
    char *q;
    char *key;
    char *val;
    char *eq;

    while (*p && *p != '\n')
      p++;
    len = (size_t)(p - line);
    if (*p == '\n')
      p++;
    while (len > 0 && (line[len - 1] == '\r' || line[len - 1] == ' ' ||
                       line[len - 1] == '\t'))
      len--;
    while (len > 0 && (*line == ' ' || *line == '\t'))
      line++, len--;
    if (len == 0 || len >= sizeof(buf))
      continue;
    memcpy(buf, line, len);
    buf[len] = '\0';
    if (buf[0] == '#' || buf[0] == ';')
      continue;
    if (buf[0] == '[') {
      q = strchr(buf, ']');
      if (q) {
        *q = '\0';
        q = buf + 1;
        while (*q == ' ' || *q == '\t')
          q++;
        snprintf(section, sizeof(section), "%.*s",
                 (int)sizeof(section) - 1, q);
      }
      continue;
    }
    if (want_section && section[0] && strcasecmp(section, want_section) != 0)
      continue;
    eq = strchr(buf, '=');
    if (!eq)
      continue;
    *eq = '\0';
    key = buf;
    val = eq + 1;
    while (*key == ' ' || *key == '\t')
      key++;
    q = key + strlen(key);
    while (q > key && (q[-1] == ' ' || q[-1] == '\t'))
      *--q = '\0';
    while (*val == ' ' || *val == '\t')
      val++;
    if (size_key && strcasecmp(key, size_key) == 0) {
      int v;

      if (host_cursor_parse_size_text(val, &v))
        host_cursor_cfg_set_size(cfg, v, source);
    }
    else if (theme_key && strcasecmp(key, theme_key) == 0)
      host_cursor_cfg_set_theme(cfg, val, source);
  }
}


static void host_cursor_parse_xsettings_text(const char *text,
                                             const char *source,
                                             HostCursorConfig *cfg) {
  const char *p = text;

  if (!text || !cfg)
    return;
  while (*p && !host_cursor_cfg_done(cfg)) {
    const char *line = p;
    size_t len;
    char buf[1024];
    char *q;
    char *key;
    char *val;

    while (*p && *p != '\n')
      p++;
    len = (size_t)(p - line);
    if (*p == '\n')
      p++;
    while (len > 0 && (line[len - 1] == '\r' || line[len - 1] == ' ' ||
                       line[len - 1] == '\t'))
      len--;
    while (len > 0 && (*line == ' ' || *line == '\t'))
      line++, len--;
    if (len == 0 || len >= sizeof(buf))
      continue;
    memcpy(buf, line, len);
    buf[len] = '\0';
    if (buf[0] == '#' || buf[0] == ';')
      continue;
    key = buf;
    while (*key == ' ' || *key == '\t')
      key++;
    q = key;
    while (*q && *q != ' ' && *q != '\t')
      q++;
    if (!*q)
      continue;
    *q++ = '\0';
    val = q;
    while (*val == ' ' || *val == '\t')
      val++;
    if (strcasecmp(key, "Gtk/CursorThemeSize") == 0) {
      int v;

      if (host_cursor_parse_size_text(val, &v))
        host_cursor_cfg_set_size(cfg, v, source);
    }
    else if (strcasecmp(key, "Gtk/CursorThemeName") == 0)
      host_cursor_cfg_set_theme(cfg, val, source);
  }
}


static void host_cursor_parse_xresources_text(const char *text,
                                              const char *source,
                                              HostCursorConfig *cfg) {
  const char *p = text;

  if (!text || !cfg)
    return;
  while (*p && !host_cursor_cfg_done(cfg)) {
    const char *line = p;
    size_t len;
    char buf[1024];
    char *colon;
    char *key;
    char *val;
    char *q;

    while (*p && *p != '\n')
      p++;
    len = (size_t)(p - line);
    if (*p == '\n')
      p++;
    while (len > 0 && (line[len - 1] == '\r' || line[len - 1] == ' ' ||
                       line[len - 1] == '\t'))
      len--;
    while (len > 0 && (*line == ' ' || *line == '\t'))
      line++, len--;
    if (len == 0 || len >= sizeof(buf))
      continue;
    memcpy(buf, line, len);
    buf[len] = '\0';
    if (buf[0] == '!' || buf[0] == '#')
      continue;
    colon = strchr(buf, ':');
    if (!colon)
      continue;
    *colon = '\0';
    key = buf;
    val = colon + 1;
    while (*key == ' ' || *key == '\t')
      key++;
    q = key + strlen(key);
    while (q > key && (q[-1] == ' ' || q[-1] == '\t'))
      *--q = '\0';
    while (*key == '*' || *key == '.')
      key++;
    while (*val == ' ' || *val == '\t')
      val++;
    if (strcasecmp(key, "Xcursor.size") == 0) {
      int v;

      if (host_cursor_parse_size_text(val, &v))
        host_cursor_cfg_set_size(cfg, v, source);
    }
    else if (strcasecmp(key, "Xcursor.theme") == 0)
      host_cursor_cfg_set_theme(cfg, val, source);
  }
}


static int host_cursor_gsettings_allowed(void) {
  const char *bus = getenv("DBUS_SESSION_BUS_ADDRESS");
  const char *desk = getenv("XDG_CURRENT_DESKTOP");

  if (bus && bus[0])
    return 1;
  if (desk && (strstr(desk, "GNOME") || strstr(desk, "Unity") ||
               strstr(desk, "Cinnamon") || strstr(desk, "MATE") ||
               strstr(desk, "Pantheon")))
    return 1;
  return 0;
}


/* Start a bounded, shell-free gsettings query without waiting.  The caller
 * finishes all started jobs against one shared deadline so querying size and
 * theme in parallel costs one timeout, not two. */
static int host_cursor_gsettings_start(const char *key,
                                       HostGsettingsJob *job) {
  int pfd[2];
  pid_t pid;

  if (!key || !job)
    return 0;
  memset(job, 0, sizeof(*job));
  job->pid = -1;
  job->fd = -1;
  if (pipe(pfd) != 0)
    return 0;
  if (fcntl(pfd[0], F_SETFD, FD_CLOEXEC) != 0 ||
      fcntl(pfd[1], F_SETFD, FD_CLOEXEC) != 0) {
    close(pfd[0]);
    close(pfd[1]);
    return 0;
  }
  pid = fork();
  if (pid < 0) {
    close(pfd[0]);
    close(pfd[1]);
    return 0;
  }
  if (pid == 0) {
    int devnull = open("/dev/null", O_RDWR);

    if (devnull >= 0) {
      dup2(devnull, STDIN_FILENO);
      dup2(devnull, STDERR_FILENO);
      if (devnull > STDERR_FILENO)
        close(devnull);
    }
    close(pfd[0]);
    if (pfd[1] != STDOUT_FILENO) {
      dup2(pfd[1], STDOUT_FILENO);
      close(pfd[1]);
    }
    if (!getenv("DBUS_SESSION_BUS_ADDRESS") || !getenv("DBUS_SESSION_BUS_ADDRESS")[0]) {
      char bus[4096];
      const char *rd = getenv("XDG_RUNTIME_DIR");
      int have_bus = 0;

      if (rd && rd[0] == '/') {
        int bn = snprintf(bus, sizeof(bus), "%s/bus", rd);

        if (bn > 0 && (size_t)bn < sizeof(bus) && access(bus, F_OK) == 0)
          have_bus = 1;
      }
      if (!have_bus) {
        int bn = snprintf(bus, sizeof(bus), "/run/user/%u/bus",
                          (unsigned)getuid());

        if (bn > 0 && (size_t)bn < sizeof(bus) && access(bus, F_OK) == 0)
          have_bus = 1;
      }
      if (have_bus) {
        char addr[4096] = "unix:path=";
        size_t al = strlen(addr);

        snprintf(addr + al, sizeof(addr) - al, "%s", bus);
        setenv("DBUS_SESSION_BUS_ADDRESS", addr, 1);
      }
    }
    execlp("gsettings", "gsettings", "get", "org.gnome.desktop.interface",
           key, (char *)NULL);
    _exit(127);
  }
  close(pfd[1]);
  if (fcntl(pfd[0], F_SETFL, O_NONBLOCK) != 0) {
    int status = 0;

    kill(pid, SIGKILL);
    close(pfd[0]);
    while (waitpid(pid, &status, 0) < 0 && errno == EINTR)
      ;
    return 0;
  }
  job->pid = pid;
  job->fd = pfd[0];
  job->started = 1;
  return 1;
}


static void host_cursor_gsettings_finish(HostGsettingsJob *job,
                                         double deadline) {
  int status = 0;
  int reaped = 0;

  if (!job || !job->started || job->pid <= 0)
    return;
  while (!job->eof) {
    double rem = deadline - now_ms();
    struct pollfd p;
    char tmp[128];
    ssize_t n;
    int pr;

    if (rem <= 0)
      break;
    p.fd = job->fd;
    p.events = POLLIN;
    p.revents = 0;
    pr = poll(&p, 1, rem < 1.0 ? 1 : (int)ceil(rem));
    if (pr < 0) {
      if (errno == EINTR)
        continue;
      break;
    }
    if (pr == 0)
      break;
    if (p.revents & (POLLIN | POLLHUP | POLLERR)) {
      for (;;) {
        n = read(job->fd, tmp, sizeof(tmp));
        if (n > 0) {
          if (job->used + (size_t)n + 1 < sizeof(job->out)) {
            memcpy(job->out + job->used, tmp, (size_t)n);
            job->used += (size_t)n;
            job->out[job->used] = '\0';
          }
        }
        else if (n == 0) {
          job->eof = 1;
          break;
        }
        else {
          if (errno == EINTR)
            continue;
          if (errno == EAGAIN || errno == EWOULDBLOCK)
            break;
          job->eof = 1;
          break;
        }
      }
    }
  }
  close(job->fd);
  job->fd = -1;
  for (;;) {
    pid_t w = waitpid(job->pid, &status, WNOHANG);

    if (w == job->pid) {
      reaped = 1;
      break;
    }
    if (w < 0) {
      reaped = 1;
      status = -1;
      break;
    }
    if (!job->eof || now_ms() >= deadline + 100.0) {
      kill(job->pid, SIGKILL);
      break;
    }
    {
      struct pollfd nap;

      nap.fd = -1;
      nap.events = 0;
      nap.revents = 0;
      poll(&nap, 1, 5);
    }
  }
  if (!reaped) {
    while (waitpid(job->pid, &status, 0) < 0 && errno == EINTR)
      ;
  }
  job->ok = job->eof && status >= 0 && WIFEXITED(status) &&
            WEXITSTATUS(status) == 0 && job->used > 0;
  job->pid = -1;
  job->started = 0;
}


/* Last-known desktop cursor config cache (fallback when gsettings is slow or
 * unavailable). The path is derived from XDG_CACHE_HOME/HOME, values are
 * sanitized with the same parsers as user config files, and raw values are
 * never logged. */
static int host_cursor_cache_path(char *out, size_t cap, int create_dirs) {
  const char *xdg = getenv("XDG_CACHE_HOME");
  const char *home = getenv("HOME");
  char base[4096];
  char dir[4096];
  int n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (xdg && xdg[0] == '/')
    n = snprintf(base, sizeof(base), "%s", xdg);
  else if (home && home[0])
    n = snprintf(base, sizeof(base), "%s/.cache", home);
  else
    return 0;
  if (n <= 0 || (size_t)n >= sizeof(base))
    return 0;
  if (create_dirs) {
    (void)mkdir(base, 0700);
    if (snprintf(dir, sizeof(dir), "%s/trich", base) <= 0 ||
        strlen(dir) >= sizeof(dir))
      return 0;
    if (mkdir(dir, 0700) != 0 && errno != EEXIST)
      return 0;
    if (snprintf(out, cap, "%s/cursor-config", dir) <= 0 ||
        strlen(out) >= cap)
      return 0;
  }
  else if (snprintf(out, cap, "%s/trich/cursor-config", base) <= 0 ||
           strlen(out) >= cap)
    return 0;
  return 1;
}

static void host_cursor_cache_read(HostCursorConfig *cfg) {
  char path[4096];
  char text[HOST_CURSOR_CONFIG_MAX_BYTES];
  char *line;
  char *next;

  if (!cfg || !host_cursor_cache_path(path, sizeof(path), 0))
    return;
  if (host_cursor_read_file(path, text, sizeof(text)) <= 0)
    return;
  line = text;
  while (line && *line) {
    next = strchr(line, '\n');
    if (next)
      *next++ = '\0';
    if (strncmp(line, "size=", 5) == 0) {
      int v;

      if (host_cursor_parse_size_text(line + 5, &v))
        host_cursor_cfg_set_size(cfg, v, "cache");
    }
    else if (strncmp(line, "theme=", 6) == 0)
      host_cursor_cfg_set_theme(cfg, line + 6, "cache");
    line = next;
  }
}

static void host_cursor_cache_write(const HostCursorConfig *cfg,
                                    int save_size, int save_theme) {
  char path[4096];
  char buf[512];
  int fd;
  int n;

  if (!cfg || (!save_size && !save_theme))
    return;
  if (!host_cursor_cache_path(path, sizeof(path), 1))
    return;
  n = 0;
  if (save_size && cfg->have_size)
    n += snprintf(buf + n, sizeof(buf) - (size_t)n, "size=%d\n", cfg->size);
  if (save_theme && cfg->have_theme)
    n += snprintf(buf + n, sizeof(buf) - (size_t)n, "theme=%s\n",
                  cfg->theme);
  if (n <= 0 || (size_t)n >= sizeof(buf))
    return;
  fd = open(path, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0600);
  if (fd < 0)
    return;
  (void)fchmod(fd, 0600);
  {
    size_t off = 0;
    size_t len = (size_t)n;

    while (off < len) {
      ssize_t w = write(fd, buf + off, len - off);

      if (w <= 0)
        break;
      off += (size_t)w;
    }
  }
  close(fd);
}


void host_cursor_config_resolve(Host *h) {
  HostCursorConfig cfg;
  char cfgbase[4096] = "";
  char path[4096];
  char text[HOST_CURSOR_CONFIG_MAX_BYTES];
  const char *home = getenv("HOME");
  const char *xdg = getenv("XDG_CONFIG_HOME");
  const char *env;
  static const char *const gtk_files[][2] = {
    { "gtk-3.0/settings.ini", "gtk3" },
    { "gtk-4.0/settings.ini", "gtk4" },
  };
  static const char *const xres_files[][2] = {
    { ".Xresources", "home" },
    { ".Xdefaults", "home" },
    { "X11/Xresources", "config" },
  };
  size_t i;
  double t0_ms;
  int gsettings_queries = 0;

  if (!h)
    return;
  if (h->cursor_config_loaded)
    return;
  t0_ms = now_ms();
  memset(&cfg, 0, sizeof(cfg));
  env = getenv("XCURSOR_SIZE");
  if (env && env[0]) {
    int v;

    if (host_cursor_parse_size_text(env, &v))
      host_cursor_cfg_set_size(&cfg, v, "env");
  }
  env = getenv("XCURSOR_THEME");
  if (env && env[0])
    host_cursor_cfg_set_theme(&cfg, env, "env");
  if (!host_cursor_cfg_done(&cfg)) {
    if (xdg && xdg[0] == '/')
      snprintf(cfgbase, sizeof(cfgbase), "%s", xdg);
    else if (home && home[0]) {
      int n = snprintf(cfgbase, sizeof(cfgbase), "%s/.config", home);

      if (n <= 0 || (size_t)n >= sizeof(cfgbase))
        cfgbase[0] = '\0';
    }
  }
  for (i = 0; i < sizeof(gtk_files) / sizeof(gtk_files[0]) &&
              !host_cursor_cfg_done(&cfg); i++) {
    if (!cfgbase[0] ||
        !host_cursor_join_path(path, sizeof(path), cfgbase, gtk_files[i][0]))
      continue;
    if (host_cursor_read_file(path, text, sizeof(text)) > 0)
      host_cursor_parse_ini_text(text, "Settings", "gtk-cursor-theme-size",
                                 "gtk-cursor-theme-name", gtk_files[i][1],
                                 &cfg);
  }
  if (!host_cursor_cfg_done(&cfg) && cfgbase[0] &&
      host_cursor_join_path(path, sizeof(path), cfgbase,
                            "xsettingsd/xsettingsd.conf") &&
      host_cursor_read_file(path, text, sizeof(text)) > 0)
    host_cursor_parse_xsettings_text(text, "xsettingsd", &cfg);
  if (!host_cursor_cfg_done(&cfg) && cfgbase[0] &&
      host_cursor_join_path(path, sizeof(path), cfgbase, "kcminputrc") &&
      host_cursor_read_file(path, text, sizeof(text)) > 0)
    host_cursor_parse_ini_text(text, "Mouse", "CursorSize", "CursorTheme",
                               "kde", &cfg);
  if (!host_cursor_cfg_done(&cfg) && cfgbase[0] &&
      host_cursor_join_path(path, sizeof(path), cfgbase, "kdeglobals") &&
      host_cursor_read_file(path, text, sizeof(text)) > 0)
    host_cursor_parse_ini_text(text, "KDE", "CursorSize", "CursorTheme",
                               "kdeglobals", &cfg);
  for (i = 0; i < sizeof(xres_files) / sizeof(xres_files[0]) &&
              !host_cursor_cfg_done(&cfg); i++) {
    const char *base = strcmp(xres_files[i][1], "home") == 0 ? home : cfgbase;

    if (!base || !base[0] ||
        !host_cursor_join_path(path, sizeof(path), base, xres_files[i][0]))
      continue;
    if (host_cursor_read_file(path, text, sizeof(text)) > 0)
      host_cursor_parse_xresources_text(text, "xresources", &cfg);
  }
  {
    HostCursorConfig cachecfg;

    memset(&cachecfg, 0, sizeof(cachecfg));
    if (!host_cursor_cfg_done(&cfg))
      host_cursor_cache_read(&cachecfg);
    if (!host_cursor_cfg_done(&cfg) && host_cursor_gsettings_allowed()) {
      HostGsettingsJob size_job;
      HostGsettingsJob theme_job;
      int size_started = 0;
      int theme_started = 0;
      int gs_ok = 1;
      int gs_have_size = 0;
      int gs_have_theme = 0;
      double deadline = now_ms() + HOST_CURSOR_GSETTINGS_TIMEOUT_MS;

      if (!cfg.have_size) {
        size_started = host_cursor_gsettings_start("cursor-size", &size_job);
        if (size_started)
          gsettings_queries++;
      }
      if (!cfg.have_theme) {
        theme_started = host_cursor_gsettings_start("cursor-theme", &theme_job);
        if (theme_started)
          gsettings_queries++;
      }
      if (size_started) {
        host_cursor_gsettings_finish(&size_job, deadline);
        if (size_job.ok) {
          int v;

          if (host_cursor_parse_size_text(size_job.out, &v)) {
            host_cursor_cfg_set_size(&cfg, v, "gsettings");
            gs_have_size = cfg.have_size &&
                           strcmp(cfg.size_source, "gsettings") == 0;
          }
        }
        else
          gs_ok = 0;
      }
      else if (!cfg.have_size)
        gs_ok = 0;
      if (theme_started) {
        host_cursor_gsettings_finish(&theme_job, deadline);
        if (gs_ok && theme_job.ok) {
          host_cursor_cfg_set_theme(&cfg, theme_job.out, "gsettings");
          gs_have_theme = cfg.have_theme &&
                          strcmp(cfg.theme_source, "gsettings") == 0;
        }
      }
      if (gs_have_size || gs_have_theme) {
        HostCursorConfig cached = cfg;

        if (!cached.have_size && cachecfg.have_size) {
          cached.have_size = 1;
          cached.size = cachecfg.size;
        }
        if (!cached.have_theme && cachecfg.have_theme) {
          cached.have_theme = 1;
          snprintf(cached.theme, sizeof(cached.theme), "%s",
                   cachecfg.theme);
        }
        host_cursor_cache_write(&cached, gs_have_size || gs_have_theme,
                                gs_have_theme || cachecfg.have_theme);
      }
    }
    if (!cfg.have_size && cachecfg.have_size)
      host_cursor_cfg_set_size(&cfg, cachecfg.size, "cache");
    if (!cfg.have_theme && cachecfg.have_theme)
      host_cursor_cfg_set_theme(&cfg, cachecfg.theme, "cache");
  }
  if (!cfg.have_size)
    host_cursor_cfg_set_size(&cfg, HOST_CURSOR_DEFAULT_SIZE, "default");
  if (!cfg.have_theme)
    snprintf(cfg.theme_source, sizeof(cfg.theme_source), "%s", "default");
  h->cursor_size = cfg.size;
  snprintf(h->cursor_size_source, sizeof(h->cursor_size_source), "%s",
           cfg.size_source);
  snprintf(h->cursor_theme_name, sizeof(h->cursor_theme_name), "%s",
           cfg.theme);
  snprintf(h->cursor_theme_source, sizeof(h->cursor_theme_source), "%s",
           cfg.theme_source);
  h->cursor_config_loaded = 1;
  printf("info host_cursor_config ms=%.3f size_source=%s theme_source=%s "
         "gsettings_queries=%d\n",
         now_ms() - t0_ms, h->cursor_size_source, h->cursor_theme_source,
         gsettings_queries);
  fflush(stdout);
}


static int host_cursor_theme_size(Host *h) {
  host_cursor_config_resolve(h);
  return h && h->cursor_size > 0 ? h->cursor_size : HOST_CURSOR_DEFAULT_SIZE;
}


static struct wl_cursor *host_cursor_lookup_names(struct wl_cursor_theme *theme,
                                                  const char *const *names,
                                                  size_t count) {
  size_t i;

  if (!theme)
    return NULL;
  for (i = 0; i < count; i++) {
    struct wl_cursor *c = wl_cursor_theme_get_cursor(theme, names[i]);

    if (c && c->image_count > 0 && c->images && c->images[0])
      return c;
  }
  return NULL;
}


static struct wl_cursor *host_cursor_lookup(struct wl_cursor_theme *theme,
                                            int kind) {
  static const char *const defaults[] = { "left_ptr", "default", "arrow" };
  static const char *const pointers[] = {
    "pointer", "hand2", "hand1", "hand", "pointing_hand",
  };
  static const char *const texts[] = { "xterm", "ibeam", "text" };
  static const char *const helps[] = {
    "help", "question_arrow", "whats_this", "left_ptr_help",
  };
  static const char *const resize_h[] = {
    "col-resize", "sb_h_double_arrow", "ew-resize", "split_h",
  };
  static const char *const resize_v[] = {
    "row-resize", "sb_v_double_arrow", "ns-resize", "split_v",
  };
  static const char *const resize_nwse[] = {
    "nwse-resize", "size_fdiag", "se-resize", "nw-resize",
    "col-resize", "sb_h_double_arrow", "ew-resize", "split_h",
  };
  static const char *const resize_nesw[] = {
    "nesw-resize", "size_bdiag", "ne-resize", "sw-resize",
    "col-resize", "sb_h_double_arrow", "ew-resize", "split_h",
  };
  struct wl_cursor *cursor = NULL;

  if (!theme)
    return NULL;
  if (kind == HOST_CURSOR_KIND_DEFAULT)
    return host_cursor_lookup_names(theme, defaults,
                                    sizeof(defaults) / sizeof(defaults[0]));
  if (kind == HOST_CURSOR_KIND_POINTER)
    cursor = host_cursor_lookup_names(theme, pointers,
                                      sizeof(pointers) / sizeof(pointers[0]));
  else if (kind == HOST_CURSOR_KIND_TEXT)
    cursor = host_cursor_lookup_names(theme, texts,
                                      sizeof(texts) / sizeof(texts[0]));
  else if (kind == HOST_CURSOR_KIND_HELP)
    cursor = host_cursor_lookup_names(theme, helps,
                                      sizeof(helps) / sizeof(helps[0]));
  else if (kind == HOST_CURSOR_KIND_RESIZE_H)
    cursor = host_cursor_lookup_names(theme, resize_h,
                                      sizeof(resize_h) / sizeof(resize_h[0]));
  else if (kind == HOST_CURSOR_KIND_RESIZE_V)
    cursor = host_cursor_lookup_names(theme, resize_v,
                                      sizeof(resize_v) / sizeof(resize_v[0]));
  else if (kind == HOST_CURSOR_KIND_RESIZE_NWSE)
    cursor = host_cursor_lookup_names(theme, resize_nwse,
                                      sizeof(resize_nwse) /
                                          sizeof(resize_nwse[0]));
  else if (kind == HOST_CURSOR_KIND_RESIZE_NESW)
    cursor = host_cursor_lookup_names(theme, resize_nesw,
                                      sizeof(resize_nesw) /
                                          sizeof(resize_nesw[0]));
  /* Missing action cursors fall back to the default arrow, never to the
   * hand pointer (a missing text/resize cursor must not become a stuck hand). */
  if (!cursor)
    cursor = host_cursor_lookup_names(theme, defaults,
                                      sizeof(defaults) / sizeof(defaults[0]));
  return cursor;
}


static struct wl_cursor *host_cursor_get(Host *h, int kind) {
  if (!h || !h->cursor_theme || kind < 0 || kind >= HOST_CURSOR_KIND_COUNT)
    return NULL;
  if (!h->cursor_cache[kind])
    h->cursor_cache[kind] = host_cursor_lookup(h->cursor_theme, kind);
  return h->cursor_cache[kind];
}


void host_cursor_load(Host *h) {
  int scale;
  const char *theme_name;
  int size;
  int i;
  struct wl_cursor_theme *theme;
  struct wl_cursor *cursor;

  if (!h || !h->compositor || !h->shm)
    return;
  host_cursor_config_resolve(h);
  scale = h->scale > 0 ? h->scale : 1;
  if (h->cursor_attempted && h->cursor_scale == scale)
    return;
  h->cursor_attempted = 1;
  h->cursor_scale = scale;
  h->cursor_ready = 0;
  h->cursor_set = 0;
  h->cursor_desired_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_fallback = 0;
  for (i = 0; i < HOST_CURSOR_KIND_COUNT; i++)
    h->cursor_cache[i] = NULL;
  if (!h->cursor_surface)
    h->cursor_surface = wl_compositor_create_surface(h->compositor);
  if (!h->cursor_surface)
    return;
  if (!h->cursor_viewport && h->cursor_viewporter)
    h->cursor_viewport =
        wp_viewporter_get_viewport(h->cursor_viewporter, h->cursor_surface);
  wl_surface_set_buffer_scale(h->cursor_surface, (int32_t)scale);
  theme_name = h->cursor_theme_name[0] ? h->cursor_theme_name : NULL;
  size = host_cursor_theme_size(h);
  theme = wl_cursor_theme_load(theme_name, size * scale, h->shm);
  cursor = host_cursor_lookup(theme, HOST_CURSOR_KIND_DEFAULT);
  if (!cursor && theme_name) {
    if (theme)
      wl_cursor_theme_destroy(theme);
    theme = wl_cursor_theme_load(NULL, size * scale, h->shm);
    cursor = host_cursor_lookup(theme, HOST_CURSOR_KIND_DEFAULT);
  }
  if (!cursor) {
    if (theme)
      wl_cursor_theme_destroy(theme);
    return;
  }
  if (h->cursor_theme)
    wl_cursor_theme_destroy(h->cursor_theme);
  h->cursor_theme = theme;
  h->cursor_ready = 1;
}


/* Pick the theme image whose largest dimension is closest to the requested
 * physical cursor size (prefer larger on a tie so we stay crisp). */
static struct wl_cursor_image *host_cursor_pick_image(struct wl_cursor *cursor,
                                                      int logical_size,
                                                      int output_scale) {
  struct wl_cursor_image *best = NULL;
  long best_diff = LONG_MAX;
  long target;
  unsigned int i;

  if (!cursor || cursor->image_count == 0 || !cursor->images)
    return NULL;
  target = (long)logical_size * (output_scale > 0 ? output_scale : 1);
  for (i = 0; i < cursor->image_count; i++) {
    struct wl_cursor_image *img = cursor->images[i];
    long nominal;
    long diff;

    if (!img || img->width == 0 || img->height == 0)
      continue;
    nominal = (long)(img->width > img->height ? img->width : img->height);
    diff = labs(nominal - target);
    if (!best || diff < best_diff ||
        (diff == best_diff &&
         nominal > (long)(best->width > best->height ? best->width
                                                     : best->height))) {
      best = img;
      best_diff = diff;
    }
  }
  return best ? best : cursor->images[0];
}


static void host_cursor_logical_dims(uint32_t w, uint32_t h, int size,
                                     int *out_w, int *out_h) {
  int nominal = (int)(w > h ? w : h);
  long long lw;
  long long lh;

  if (nominal < 1)
    nominal = 1;
  lw = ((long long)w * size + nominal / 2) / nominal;
  lh = ((long long)h * size + nominal / 2) / nominal;
  if (lw < 1)
    lw = 1;
  if (lh < 1)
    lh = 1;
  if (out_w)
    *out_w = (int)lw;
  if (out_h)
    *out_h = (int)lh;
}


static int host_cursor_integer_scale(uint32_t w, uint32_t h, int lw, int lh) {
  unsigned int bw;
  unsigned int bh;

  if (lw < 1 || lh < 1)
    return 0;
  if (w % (uint32_t)lw != 0 || h % (uint32_t)lh != 0)
    return 0;
  bw = w / (uint32_t)lw;
  bh = h / (uint32_t)lh;
  if (bw < 1 || bw != bh || bw > 512)
    return 0;
  return (int)bw;
}


static int32_t host_cursor_scale_hotspot(uint32_t src, uint32_t dst,
                                         uint32_t val) {
  long long v;

  if (src < 1 || dst < 1)
    return 0;
  v = ((long long)val * (long long)dst + (long long)src / 2) / (long long)src;
  if (v < 0)
    v = 0;
  if (v >= (long long)dst)
    v = (long long)dst - 1;
  return (int32_t)v;
}


int host_cursor_metrics(Host *h, int kind, HostCursorMetrics *m) {
  int output_scale;
  int size;
  int lw;
  int lh;
  int bscale;
  int viewport = 0;
  struct wl_cursor *cursor;
  struct wl_cursor_image *image;

  if (!m)
    return 0;
  memset(m, 0, sizeof(*m));
  if (!h)
    return 0;
  size = host_cursor_theme_size(h);
  output_scale = h->scale > 0 ? h->scale : 1;
  m->size = size;
  m->scale = output_scale;
  if (!h->cursor_ready || !h->cursor_theme)
    return 0;
  cursor = host_cursor_get(h, kind);
  if (!cursor)
    return 0;
  if (kind != HOST_CURSOR_KIND_DEFAULT) {
    struct wl_cursor *def = host_cursor_get(h, HOST_CURSOR_KIND_DEFAULT);

    m->fallback = def && cursor == def;
  }
  image = host_cursor_pick_image(cursor, size, output_scale);
  if (!image)
    return 0;
  m->cursor = cursor;
  m->image = image;
  host_cursor_logical_dims(image->width, image->height, size, &lw, &lh);
  bscale = host_cursor_integer_scale(image->width, image->height, lw, lh);
  if (bscale > 0) {
    m->buffer_scale = bscale;
    m->lw = lw;
    m->lh = lh;
    m->hx = (int32_t)(image->hotspot_x / (uint32_t)bscale);
    m->hy = (int32_t)(image->hotspot_y / (uint32_t)bscale);
  }
  else if (h->cursor_viewport) {
    viewport = 1;
    m->buffer_scale = 1;
    m->lw = lw;
    m->lh = lh;
    m->hx = host_cursor_scale_hotspot(image->width, (uint32_t)lw,
                                      image->hotspot_x);
    m->hy = host_cursor_scale_hotspot(image->height, (uint32_t)lh,
                                      image->hotspot_y);
  }
  else {
    uint32_t nominal = image->width > image->height ? image->width
                                                    : image->height;

    bscale = (int)(nominal / (uint32_t)size);
    if (bscale < 1)
      bscale = 1;
    m->buffer_scale = bscale;
    m->lw = (int)((image->width + (uint32_t)bscale - 1) /
                  (uint32_t)bscale);
    m->lh = (int)((image->height + (uint32_t)bscale - 1) /
                  (uint32_t)bscale);
    if (m->lw < 1)
      m->lw = 1;
    if (m->lh < 1)
      m->lh = 1;
    m->hx = (int32_t)(image->hotspot_x / (uint32_t)bscale);
    m->hy = (int32_t)(image->hotspot_y / (uint32_t)bscale);
  }
  if (m->hx < 0)
    m->hx = 0;
  if (m->hy < 0)
    m->hy = 0;
  if (m->hx >= m->lw)
    m->hx = m->lw - 1;
  if (m->hy >= m->lh)
    m->hy = m->lh - 1;
  m->viewport = viewport;
  return 1;
}


static void host_cursor_unset_viewport(Host *h) {
  if (!h || !h->cursor_viewport)
    return;
  wp_viewport_set_source(h->cursor_viewport, wl_fixed_from_int(-1),
                         wl_fixed_from_int(-1), wl_fixed_from_int(-1),
                         wl_fixed_from_int(-1));
  wp_viewport_set_destination(h->cursor_viewport, -1, -1);
}


void host_cursor_apply(Host *h, int kind) {
  HostCursorMetrics m;
  struct wl_buffer *buffer = NULL;
  int32_t hx;
  int32_t hy;
  int requested = kind;
  int applied = kind;
  int attempt;
  int fallback = 0;

  if (!h || !h->pointer_in)
    return;
  if (!h->cursor_ready || !h->cursor_theme || !h->cursor_surface)
    return;
  /* The headless test hook allows raw pointer enter/move transitions to drive
   * the same apply/fallback/log path without a compositor wl_pointer seat. */
  if ((!h->pointer || !h->pointer_enter_serial) && !h->cursor_test_raw)
    return;
  for (attempt = 0; attempt < 2; attempt++) {
    int try_kind = attempt == 0 ? requested : HOST_CURSOR_KIND_DEFAULT;

    if (attempt == 1 && requested == HOST_CURSOR_KIND_DEFAULT)
      break;
    if (!host_cursor_metrics(h, try_kind, &m) || !m.image)
      continue;
    buffer = wl_cursor_image_get_buffer(m.image);
    if (!buffer)
      continue;
    /* A missing kind resolves to the default arrow image in lookup; report
     * the actually applied kind (default) so logs/state match the surface. */
    applied = m.fallback ? HOST_CURSOR_KIND_DEFAULT : try_kind;
    fallback = m.fallback || (try_kind != requested);
    break;
  }
  if (!buffer)
    return;
  if (m.viewport) {
    wp_viewport_set_source(h->cursor_viewport, wl_fixed_from_int(0),
                           wl_fixed_from_int(0),
                           wl_fixed_from_int((int)m.image->width),
                           wl_fixed_from_int((int)m.image->height));
    wp_viewport_set_destination(h->cursor_viewport, m.lw, m.lh);
  }
  else
    host_cursor_unset_viewport(h);
  hx = m.hx;
  hy = m.hy;
  wl_surface_set_buffer_scale(h->cursor_surface, (int32_t)m.buffer_scale);
  wl_surface_attach(h->cursor_surface, buffer, 0, 0);
  wl_surface_damage(h->cursor_surface, 0, 0, m.lw, m.lh);
  wl_surface_commit(h->cursor_surface);
  if (!h->cursor_test_raw && h->pointer && h->pointer_enter_serial)
    wl_pointer_set_cursor(h->pointer, h->pointer_enter_serial,
                          h->cursor_surface, hx, hy);
  h->cursor_set = 1;
  h->cursor_kind = applied;
  h->cursor_desired_kind = requested;
  h->cursor_fallback = fallback;
  printf("info host_cursor kind=%s size=%d scale=%d buffer_scale=%d "
         "image=%ux%u logical=%dx%d hotspot=%d,%d size_source=%s "
         "theme_source=%s viewport=%d source=apply reason=%s fallback=%d "
         "requested=%s\n",
         host_cursor_kind_name(applied), m.size, m.scale, m.buffer_scale,
         m.image->width, m.image->height, m.lw, m.lh, hx, hy,
         h->cursor_size_source, h->cursor_theme_source, m.viewport,
         h->cursor_reason[0] ? h->cursor_reason : "update", fallback,
         host_cursor_kind_name(requested));
  fflush(stdout);
}


void host_cursor_leave(Host *h, uint32_t serial) {
  int was_set;
  uint32_t enter_serial;

  if (!h)
    return;
  was_set = h->cursor_set;
  enter_serial = h->pointer_enter_serial;
  /* Compositor pointer focus has already left the surface. Hide explicitly
   * when the enter serial is still valid (never use the leave serial for
   * wl_pointer.set_cursor), and always reset logical state so re-enter
   * re-applies the correct kind instead of keeping a stale hand cursor. */
  if (!h->cursor_test_raw && h->pointer && enter_serial)
    wl_pointer_set_cursor(h->pointer, enter_serial, NULL, 0, 0);
  h->cursor_set = 0;
  h->cursor_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_desired_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_fallback = 0;
  if (was_set || h->cursor_test_raw) {
    printf("info host_cursor_reset reason=leave serial=%u surface=null "
           "was_set=%d source=apply\n", serial, was_set);
    fflush(stdout);
  }
}


static void host_cursor_on_scale_change(Host *h) {
  int scale;

  if (!h)
    return;
  scale = h->scale > 0 ? h->scale : 1;
  if (!h->cursor_attempted || h->cursor_scale == scale)
    return;
  host_cursor_load(h);
  if (h->pointer_in)
    host_cursor_refresh(h, "scale");
}


void host_cursor_cleanup(Host *h) {
  int i;

  if (!h)
    return;
  if (h->cursor_viewport) {
    wp_viewport_destroy(h->cursor_viewport);
    h->cursor_viewport = NULL;
  }
  if (h->cursor_surface) {
    wl_surface_destroy(h->cursor_surface);
    h->cursor_surface = NULL;
  }
  if (h->cursor_theme) {
    wl_cursor_theme_destroy(h->cursor_theme);
    h->cursor_theme = NULL;
  }
  if (h->cursor_viewporter) {
    wp_viewporter_destroy(h->cursor_viewporter);
    h->cursor_viewporter = NULL;
  }
  for (i = 0; i < HOST_CURSOR_KIND_COUNT; i++)
    h->cursor_cache[i] = NULL;
  h->cursor_ready = 0;
  h->cursor_attempted = 0;
  h->cursor_scale = 0;
  h->cursor_set = 0;
  h->cursor_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_desired_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_fallback = 0;
  h->cursor_test_raw = 0;
  h->cursor_test_serial = 0;
  h->cursor_reason[0] = '\0';
}


/* ---------- output / scale tracking ---------- */

static int compute_output_scale(Host *h) {
  Output *o;
  int best = 0;

  for (o = h->outputs; o; o = o->next)
    if (o->entered && o->scale > best)
      best = o->scale;
  if (best == 0)
    for (o = h->outputs; o; o = o->next)
      if (o->scale > best)
        best = o->scale;
  if (best < 1)
    best = 1;
  return best;
}


static void refresh_scale(Host *h) {
  int ns = compute_output_scale(h);
  int old = h->scale;

  if (ns == old || ns < 1)
    return;
  h->scale = ns;
  if (h->surface)
    wl_surface_set_buffer_scale(h->surface, (int32_t)ns);
  host_cursor_on_scale_change(h);
  if (h->face && shape_text(h) == 0)
    printf("info reshape scale=%d pixel_size=%d glyphs=%u advance_px=%.2f\n",
           ns, h->opt.size_px * ns, h->glyph_count, h->advance_px);
  h->pending_resize = 1;
  h->redraw_needed = 1;
  printf("info output_scale old=%d new=%d\n", old, ns);
  fflush(stdout);
}


static Output *find_output(Host *h, struct wl_output *wl_output) {
  Output *o;

  for (o = h->outputs; o; o = o->next)
    if (o->wl_output == wl_output)
      return o;
  return NULL;
}


static void surface_enter(void *data, struct wl_surface *surface,
                          struct wl_output *wl_output) {
  Host *h = data;
  Output *o = find_output(h, wl_output);

  (void)surface;
  if (!o)
    return;
  o->entered = 1;
  printf("info surface_enter output=%s scale=%d\n",
         o->name[0] ? o->name : "(unnamed)", o->scale);
  fflush(stdout);
  refresh_scale(h);
}


static void surface_leave(void *data, struct wl_surface *surface,
                          struct wl_output *wl_output) {
  Host *h = data;
  Output *o = find_output(h, wl_output);

  (void)surface;
  if (!o)
    return;
  o->entered = 0;
  refresh_scale(h);
}


static const struct wl_surface_listener surface_listener = {
  .enter = surface_enter,
  .leave = surface_leave,
};


static void output_geometry(void *data, struct wl_output *wl_output, int32_t x,
                            int32_t y, int32_t physical_width,
                            int32_t physical_height, int32_t subpixel,
                            const char *make, const char *model,
                            int32_t transform) {
  Output *o = data;

  (void)wl_output;
  (void)physical_width;
  (void)physical_height;
  (void)subpixel;
  (void)make;
  (void)model;
  (void)transform;
  o->x = x;
  o->y = y;
}


static void output_mode(void *data, struct wl_output *wl_output, uint32_t flags,
                        int32_t width, int32_t height, int32_t refresh) {
  Output *o = data;

  (void)wl_output;
  (void)refresh;
  if (flags & WL_OUTPUT_MODE_CURRENT) {
    o->width = width;
    o->height = height;
  }
}


static void output_done(void *data, struct wl_output *wl_output) {
  Output *o = data;

  (void)wl_output;
  printf("info output name=%s scale=%d mode=%dx%d\n",
         o->name[0] ? o->name : "(unnamed)", o->scale, o->width, o->height);
  fflush(stdout);
}


static void output_scale(void *data, struct wl_output *wl_output,
                         int32_t factor) {
  Output *o = data;

  (void)wl_output;
  o->scale = factor < 1 ? 1 : factor;
  refresh_scale(o->host);
}


static void output_name(void *data, struct wl_output *wl_output,
                        const char *name) {
  Output *o = data;

  (void)wl_output;
  snprintf(o->name, sizeof(o->name), "%s", name ? name : "");
}


static void output_description(void *data, struct wl_output *wl_output,
                               const char *description) {
  (void)data;
  (void)wl_output;
  (void)description;
}


static const struct wl_output_listener output_listener = {
  .geometry = output_geometry,
  .mode = output_mode,
  .done = output_done,
  .scale = output_scale,
  .name = output_name,
  .description = output_description,
};


/* ---------- shm buffers ---------- */

static void buffer_release(void *data, struct wl_buffer *wl_buffer) {
  ShmBuffer *b = data;

  (void)wl_buffer;
  if (!b)
    return;
  b->busy = 0;
  if (b->host)
    host_latency_buffer_release(b->host);
}


static const struct wl_buffer_listener buffer_listener = {
  .release = buffer_release,
};


static void shm_buffer_dispose(ShmBuffer *b) {
  if (!b)
    return;
  if (b->buffer)
    wl_buffer_destroy(b->buffer);
  if (b->data && b->data != MAP_FAILED)
    munmap(b->data, b->size);
  memset(b, 0, sizeof(*b));
}


static void surface_state_dispose(Host *h) {
  if (h->canvas.data)
    free(h->canvas.data);
  memset(&h->canvas, 0, sizeof(h->canvas));
  free(h->ink_rows);
  h->ink_rows = NULL;
  h->ink_rows_n = 0;
  free(h->scene_rows);
  h->scene_rows = NULL;
  free(h->scene_tmp);
  h->scene_tmp = NULL;
  h->scene_rows_n = 0;
  h->scene_rows_cap = 0;
  h->scene_valid = 0;
  h->canvas_valid = 0;
  h->frame_full = 1;
  h->frame_dirty_n = 0;
}


static int surface_state_alloc(Host *h) {
  int w = h->width * h->scale;
  int hh = h->height * h->scale;
  int stride = w * 4;
  size_t size = (size_t)stride * (size_t)hh;

  if (w <= 0 || hh <= 0)
    return -1;
  surface_state_dispose(h);
  h->canvas.host = h;
  h->canvas.data = malloc(size);
  if (!h->canvas.data) {
    fprintf(stderr, "host: canvas allocation failed\n");
    return -1;
  }
  h->canvas.size = size;
  h->canvas.w = w;
  h->canvas.h = hh;
  h->canvas.stride = stride;
  h->canvas.clip_active = 0;
  h->ink_rows = calloc((size_t)hh, sizeof(*h->ink_rows));
  if (!h->ink_rows) {
    fprintf(stderr, "host: ink row allocation failed\n");
    surface_state_dispose(h);
    return -1;
  }
  h->ink_rows_n = hh;
  h->frame_full = 1;
  h->frame_dirty_n = 0;
  h->scene_valid = 0;
  h->canvas_valid = 0;
  h->redraw_partial_ok = 0;
  return 0;
}


static int shm_buffer_alloc_one(Host *h, ShmBuffer *b, int w, int hh) {
  int stride = w * 4;
  size_t size = (size_t)stride * (size_t)hh;
  int fd;
  struct wl_shm_pool *pool;

  memset(b, 0, sizeof(*b));
  fd = memfd_create("trich-shm", MFD_CLOEXEC);
  if (fd < 0) {
    fprintf(stderr, "host: memfd_create failed: %s\n", strerror(errno));
    return -1;
  }
  if (ftruncate(fd, (off_t)size) != 0) {
    fprintf(stderr, "host: ftruncate failed: %s\n", strerror(errno));
    close(fd);
    return -1;
  }
  b->data = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
  if (b->data == MAP_FAILED) {
    fprintf(stderr, "host: shm mmap failed: %s\n", strerror(errno));
    b->data = NULL;
    close(fd);
    return -1;
  }
  b->size = size;
  b->host = h;
  b->w = w;
  b->h = hh;
  b->stride = stride;
  b->busy = 0;
  pool = wl_shm_create_pool(h->shm, fd, (int32_t)size);
  if (!pool) {
    fprintf(stderr, "host: wl_shm_create_pool failed\n");
    close(fd);
    shm_buffer_dispose(b);
    return -1;
  }
  b->buffer = wl_shm_pool_create_buffer(pool, 0, w, hh, stride,
                                        h->shm_format);
  wl_shm_pool_destroy(pool);
  close(fd);
  if (!b->buffer) {
    fprintf(stderr, "host: wl_shm_pool_create_buffer failed\n");
    shm_buffer_dispose(b);
    return -1;
  }
  wl_buffer_add_listener(b->buffer, &buffer_listener, b);
  return 0;
}


static int shm_buffer_resize_target(Host *h, ShmBuffer *b) {
  int w = h->width * h->scale;
  int hh = h->height * h->scale;

  if (!h || !b || w <= 0 || hh <= 0)
    return -1;
  if (b->buffer && !b->busy && b->w == w && b->h == hh)
    return 0;
  if (b->busy) {
    fprintf(stderr, "host: cannot resize a busy shm buffer\n");
    return -1;
  }
  shm_buffer_dispose(b);
  if (shm_buffer_alloc_one(h, b, w, hh) != 0)
    return -1;
  /* A freshly resized buffer has no pixels from the old frame: force the
   * next render/canvas sync to fill every row even if scene diffing is only
   * partially dirty. */
  b->pending_full = 1;
  return 0;
}


void buffers_destroy(Host *h) {
  int i;

  for (i = 0; i < 2; i++)
    shm_buffer_dispose(&h->buffers[i]);
  surface_state_dispose(h);
  h->buffers_allocated = 0;
}


int buffer_alloc_all(Host *h) {
  int w = h->width * h->scale;
  int hh = h->height * h->scale;
  int i;

  if (w <= 0 || hh <= 0)
    return -1;
  buffers_destroy(h);
  for (i = 0; i < 2; i++) {
    if (shm_buffer_alloc_one(h, &h->buffers[i], w, hh) != 0) {
      buffers_destroy(h);
      return -1;
    }
  }
  if (surface_state_alloc(h) != 0) {
    buffers_destroy(h);
    return -1;
  }
  h->buffers_allocated = 1;
  h->current_buffer = 0;
  return 0;
}


/* ---------- M8-T19 window state persistence ---------- */

volatile sig_atomic_t g_host_stop_signal = 0;


void host_signal_handler(int sig) {
  g_host_stop_signal = (sig_atomic_t)sig;
}


int host_stop_requested(void) {
  return g_host_stop_signal != 0;
}


void host_write_window_state(Host *h) {
  const char *path = h->opt.window_state_file;
  int width;
  int height;
  int maximized;
  int fullscreen;
  int size_px;
  int n;
  int has_options;
  char opts[32768];
  char buf[65536];
  struct stat st;
  int fd;
  size_t off;
  size_t len;

  if (!path || !path[0])
    return;
  if (lstat(path, &st) == 0) {
    if (!S_ISREG(st.st_mode) || st.st_uid != geteuid()) {
      fprintf(stderr, "host: window state write failed: path is not a safe "
                      "regular file\n");
      return;
    }
  }
  else if (errno != ENOENT) {
    fprintf(stderr, "host: window state write failed: %s\n", strerror(errno));
    return;
  }
  width = h->width > 0 ? h->width : h->opt.width;
  height = h->height > 0 ? h->height : h->opt.height;
  maximized = h->max_state ? 1 : 0;
  fullscreen = h->fullscreen_state ? 1 : 0;
  if (h->window_flags_applied && !h->window_state_configured) {
    if (h->opt.maximized)
      maximized = 1;
    if (h->opt.fullscreen)
      fullscreen = 1;
  }
  size_px = h->opt.size_px;
  opts[0] = '\0';
  has_options = host_options_bridge_json(h, opts, sizeof(opts));
  if (has_options < 0) {
    printf("info options_bridge ok=0 reason=too_large source=window_state\n");
    fflush(stdout);
    fprintf(stderr, "host: window state write failed: option changes too large\n");
    if (unlink(path) == 0)
      fprintf(stderr, "host: removed stale window state bridge after options overflow\n");
    return;
  }
  n = snprintf(buf, sizeof(buf),
               "{\"schema\":\"trich-window-state/v1\",\"width\":%d,"
               "\"height\":%d,\"maximized\":%s,\"fullscreen\":%s,"
               "\"size_px\":%d,\"theme\":\"%s\",\"theme_palette\":\"%s\","
               "\"assist\":%s,\"assist_width\":%d%s%s}\n",
               width, height, maximized ? "true" : "false",
               fullscreen ? "true" : "false", size_px,
               host_theme_mode_name(h), host_theme_family_name(h),
               h->assist.enabled ? "true" : "false",
               h->assist.width > 0 ? h->assist.width
                   : (h->assist.visible ? h->assist.sidebar_cols : 0),
               has_options ? ",\"option_changes\":" : "",
               has_options ? opts : "");
  if (n < 0 || (size_t)n >= sizeof(buf)) {
    fprintf(stderr, "host: window state encode failed\n");
    return;
  }
  fd = open(path, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC | O_NOFOLLOW, 0600);
  if (fd < 0) {
    fprintf(stderr, "host: window state write failed: %s\n", strerror(errno));
    return;
  }
  if (fchmod(fd, 0600) != 0) {
    fprintf(stderr, "host: window state mode failed: %s\n", strerror(errno));
    close(fd);
    return;
  }
  off = 0;
  len = (size_t)n;
  while (off < len) {
    ssize_t w = write(fd, buf + off, len - off);

    if (w < 0) {
      if (errno == EINTR)
        continue;
      fprintf(stderr, "host: window state write failed: %s\n",
              strerror(errno));
      close(fd);
      return;
    }
    off += (size_t)w;
  }
  if (close(fd) != 0)
    fprintf(stderr, "host: window state close failed: %s\n", strerror(errno));
}


/* ---------- Wayland dispatch helpers ---------- */

int host_dispatch(Host *h, int timeout_ms) {
  struct wl_display *dpy = h->display;
  struct pollfd pfds[2];
  int nfds = 1;
  int ret;
  int wl_ready;

  while (wl_display_prepare_read(dpy) != 0) {
    if (wl_display_dispatch_pending(dpy) < 0)
      return -1;
  }
  if (wl_display_flush(dpy) < 0 && errno != EAGAIN) {
    wl_display_cancel_read(dpy);
    return -1;
  }
  pfds[0].fd = wl_display_get_fd(dpy);
  pfds[0].events = POLLIN;
  pfds[0].revents = 0;
  if (h->svc) {
    pfds[1].fd = service_client_fd(h->svc);
    pfds[1].events = POLLIN;
    pfds[1].revents = 0;
    nfds = 2;
  }
  do {
    ret = poll(pfds, (nfds_t)nfds, timeout_ms);
  } while (ret < 0 && errno == EINTR && !host_stop_requested());
  if (ret < 0) {
    wl_display_cancel_read(dpy);
    return host_stop_requested() ? 1 : -1;
  }
  if (ret == 0) {
    wl_display_cancel_read(dpy);
    return 1;
  }
  if (nfds == 2 && pfds[1].revents)
    if (host_pump_service(h, 0, 0) != 0) {
      wl_display_cancel_read(dpy);
      return -1;
    }
  wl_ready = pfds[0].revents & POLLIN;
  if (wl_ready) {
    if (wl_display_read_events(dpy) < 0)
      return -1;
  }
  else {
    wl_display_cancel_read(dpy);
    if (pfds[0].revents & (POLLHUP | POLLERR | POLLNVAL))
      return -1;
    return 0;
  }
  if (wl_display_dispatch_pending(dpy) < 0)
    return -1;
  return 0;
}


/* Wait until either shm buffer is released.  The currently displayed buffer
 * stays busy until the compositor retires it, which can be after the next
 * commit; requiring both idle would deadlock pick_buffer in scenario mode. */
static int wait_any_buffer_idle(Host *h, int timeout_ms) {
  double deadline = now_ms() + (double)timeout_ms;

  while (h->buffers[0].busy && h->buffers[1].busy) {
    double rem = deadline - now_ms();
    int r;

    if (rem <= 0.0)
      return -1;
    r = host_dispatch(h, (int)rem);
    if (r < 0)
      return -1;
  }
  return 0;
}


/* ---------- xdg-shell / window ---------- */

static void wm_base_ping(void *data, struct xdg_wm_base *wm_base,
                         uint32_t serial) {
  (void)data;
  xdg_wm_base_pong(wm_base, serial);
}


static const struct xdg_wm_base_listener wm_base_listener = {
  .ping = wm_base_ping,
};


static void xdg_surface_configure(void *data, struct xdg_surface *xs,
                                  uint32_t serial) {
  Host *h = data;
  int first_ack = !h->configured_acked;

  xdg_surface_ack_configure(xs, serial);
  h->configured = 1;
  h->configured_acked = 1;
  if (first_ack) {
    printf("info configure_ack acked=1 mapped=%d\n", h->mapped);
    fflush(stdout);
  }
}


static const struct xdg_surface_listener xdg_surface_listener = {
  .configure = xdg_surface_configure,
};


void host_toplevel_configure_state(Host *h, int32_t width, int32_t height,
                                   int maximized, int fullscreen,
                                   int resizing) {
  int changed;
  int size_changed = 0;
  int was_resizing;

  if (!h)
    return;
  was_resizing = h->toplevel_resizing;
  h->toplevel_resizing = resizing ? 1 : 0;
  changed = (h->max_state != maximized) ||
            (h->fullscreen_state != fullscreen);
  h->max_state = maximized;
  h->fullscreen_state = fullscreen;
  if (h->window_flags_applied)
    h->window_state_configured = 1;
  if (width > 0 && width != h->width) {
    h->width = width;
    changed = 1;
    size_changed = 1;
  }
  if (height > 0 && height != h->height) {
    h->height = height;
    changed = 1;
    size_changed = 1;
  }
  if (size_changed)
    host_axis_abort_motion(h, "resize");
  if (h->mapped) {
    if (size_changed)
      h->pending_resize = 1;
    /* Persist the live width/height once an interactive xdg_toplevel.resize
     * grab settles instead of rewriting the profile bridge on every pointer
     * motion configure during the drag. */
    if ((changed && !resizing) || (was_resizing && !resizing))
      host_write_window_state(h);
    /* A post-map configure (including a same-size GNOME workspace re-expose
     * or maximize-state update) must schedule a deterministic full-damage
     * present. Reallocating on same-size configure still flashes, so only a
     * real size change sets pending_resize; the redraw path reuses buffers.
     * Any configure also fulfills/defer-clears the post-map first-expose
     * marker because this present is the guarantee itself. */
    h->redraw_needed = 1;
    h->present_force_damage = 1;
    h->first_expose_pending = 0;
  }
  printf("info toplevel_configure width=%d height=%d maximized=%d "
         "fullscreen=%d resizing=%d\n",
         h->width, h->height, maximized, fullscreen, resizing);
  fflush(stdout);
  h->configured = 1;
}


static void toplevel_configure(void *data, struct xdg_toplevel *toplevel,
                               int32_t width, int32_t height,
                               struct wl_array *states) {
  Host *h = data;
  uint32_t *s;
  int maximized = 0;
  int fullscreen = 0;
  int resizing = 0;

  (void)toplevel;
  wl_array_for_each(s, states) {
    if (*s == XDG_TOPLEVEL_STATE_MAXIMIZED)
      maximized = 1;
    else if (*s == XDG_TOPLEVEL_STATE_FULLSCREEN)
      fullscreen = 1;
    else if (*s == XDG_TOPLEVEL_STATE_RESIZING)
      resizing = 1;
  }
  host_toplevel_configure_state(h, width, height, maximized, fullscreen,
                                resizing);
}


void host_toplevel_close_request(Host *h) {
  printf("info toplevel_close\n");
  fflush(stdout);
  (void)host_quit_request(h, 0, "toplevel_close");
}


static void toplevel_close(void *data, struct xdg_toplevel *toplevel) {
  Host *h = data;

  (void)toplevel;
  host_toplevel_close_request(h);
}


static const struct xdg_toplevel_listener toplevel_listener = {
  .configure = toplevel_configure,
  .close = toplevel_close,
};


static void frame_done(void *data, struct wl_callback *callback,
                       uint32_t time) {
  HostFrameCb *fc = data;
  Host *h = fc ? fc->host : NULL;
  int frame_seq = fc ? fc->frame_seq : 0;
  int first_done = h ? !h->frame_ready : 0;

  (void)time;
  if (callback)
    wl_callback_destroy(callback);
  if (fc) {
    fc->cb = NULL;
    fc->host = NULL;
    fc->frame_seq = 0;
    fc->used = 0;
  }
  if (!h)
    return;
  if (h->frame_pending > 0)
    h->frame_pending--;
  h->frame_ready = 1;
  /* The test-only resize-arm callback has seq 0 and must not be attributed to
   * the latest committed frame. */
  if (frame_seq > 0)
    host_latency_frame_done(h, frame_seq);
  if (first_done) {
    printf("info frame_callback first=1 mapped=%d\n", h->mapped);
    fflush(stdout);
  }
}


static const struct wl_callback_listener frame_listener = {
  .done = frame_done,
};


/* Drop outstanding one-shot frame callbacks after a wait timeout so a single
 * missed/delayed presentation cannot leave frame_pending stuck and turn every
 * later present in this process into another 1s timeout. */
static void host_frame_cbs_cancel(Host *h, int notify) {
  int i;

  for (i = 0; i < HOST_FRAME_CB_MAX; i++) {
    HostFrameCb *fc = &h->frame_cbs[i];

    if (!fc->used)
      continue;
    if (fc->cb)
      wl_callback_destroy(fc->cb);
    if (notify && fc->frame_seq > 0)
      host_latency_frame_done(h, fc->frame_seq);
    memset(fc, 0, sizeof(*fc));
  }
  h->frame_pending = 0;
}


static HostFrameCb *host_frame_cb_alloc(Host *h) {
  int i;

  for (i = 0; i < HOST_FRAME_CB_MAX; i++) {
    HostFrameCb *fc = &h->frame_cbs[i];

    if (fc->used)
      continue;
    memset(fc, 0, sizeof(*fc));
    fc->host = h;
    fc->cb = wl_surface_frame(h->surface);
    if (!fc->cb) {
      fc->host = NULL;
      return NULL;
    }
    fc->used = 1;
    wl_callback_add_listener(fc->cb, &frame_listener, fc);
    h->frame_pending++;
    return fc;
  }
  return NULL;
}

/* Test-only deterministic resize hook: arm one real pending wl_surface.frame
 * callback just after a commit. It is not armed by a further commit, so a
 * resize configure arriving during the bench pause cancels it (or any other
 * still-pending callbacks) even if the compositor already delivered the
 * just-committed frame callback. */
void host_test_arm_pending_frame_cb(Host *h) {
  if (!h || !h->surface)
    return;
  (void)host_frame_cb_alloc(h);
}


/* Safe to present now: mapped buffers exist, at most two frames are in flight
 * (one per shm buffer), and a non-busy buffer is available immediately. */
int host_present_ready(Host *h) {
  int i;

  if (!h || !h->mapped || !h->buffers_allocated)
    return 0;
  if (h->frame_pending >= HOST_FRAME_INFLIGHT_MAX)
    return 0;
  for (i = 0; i < 2; i++)
    if (h->buffers[i].buffer && !h->buffers[i].busy)
      return 1;
  return 0;
}


int json_escape_string(const char *src, char *dst, size_t cap) {
  size_t n = 0;
  const unsigned char *p = (const unsigned char *)(src ? src : "");

  while (*p) {
    if (n + 8 >= cap)
      return -1;
    if (*p == '"' || *p == '\\') {
      dst[n++] = '\\';
      dst[n++] = (char)*p;
    }
    else if (*p == '\n') {
      dst[n++] = '\\';
      dst[n++] = 'n';
    }
    else if (*p == '\r') {
      dst[n++] = '\\';
      dst[n++] = 'r';
    }
    else if (*p == '\t') {
      dst[n++] = '\\';
      dst[n++] = 't';
    }
    else if (*p < 0x20)
      dst[n++] = ' ';
    else
      dst[n++] = (char)*p;
    p++;
  }
  if (n >= cap)
    return -1;
  dst[n] = '\0';
  return 0;
}


int host_send_apply_json(Host *h, const char *event_json) {
  if (!h->svc)
    return 0;
  host_input_echo_generation_bump(h);
  if (host_input_apply_async_eligible(h, event_json))
    return host_input_enqueue_apply(h, event_json);
  if (host_input_barrier(h) != 0)
    return 0;
  return host_input_sync_apply(h, event_json);
}


/* UI/navigation requests under live Code stream churn must not fail or spin
 * through retries just because unrelated adapter audit events advanced the
 * global service seq. view-scroll and Code prompt/control ops are targeted by
 * stable ids and safe to apply against the newest state, so omit base_seq;
 * other session/view ops keep the optimistic attempt first and immediately
 * fall back to a window-origin unconditional retry on conflict. File, Dir and
 * buffer-mutation ops keep the bounded retry loop plus a final fallback. */
int host_window_op_omit_base_seq(const char *op) {
  if (!op)
    return 0;
  return strcmp(op, "view-scroll") == 0 ||
         strcmp(op, "builtin") == 0 ||
         strcmp(op, "code-prompt") == 0 ||
         strcmp(op, "code-steer") == 0 ||
         strcmp(op, "code-config") == 0 ||
         strcmp(op, "code-session") == 0 ||
         strcmp(op, "code-permission") == 0 ||
         strcmp(op, "code-question") == 0 ||
         strcmp(op, "code-interrupt") == 0;
}


static int host_window_op_rebaseable(const char *op) {
  if (host_window_op_omit_base_seq(op))
    return 1;
  return op && (strcmp(op, "code-row") == 0 ||
                strcmp(op, "focus") == 0 ||
                strcmp(op, "attention") == 0 ||
                strcmp(op, "bury") == 0 ||
                strcmp(op, "pane") == 0 ||
                strcmp(op, "history") == 0 ||
                strcmp(op, "open-file") == 0 ||
                strcmp(op, "open-dir") == 0);
}


int host_send_window_request(Host *h, const char *op,
                                    const char *fields_json) {
  const ServiceView *v;
  char line[HOST_PROMPT_TEXT_CAP * 4];
  char opesc[128];
  char pre_panes[HOST_SPECIAL_MAX_PANES][HOST_SPECIAL_PANE_CAP];
  char pre_active_pane[HOST_SPECIAL_PANE_CAP];
  int pre_n_panes;
  int pre_active_special;
  int old_special_active;
  int old_special_kind;
  char old_special_pane[HOST_SPECIAL_PANE_CAP];
  int attempt;
  int fallback = 0;
  int omit_base;
  int rebaseable;
  int id;
  int i;
  int n;
  const char *code;
  const char *err;

  if (!h->svc)
    return 0;
  if (host_input_window_async_eligible(h, op, fields_json))
    return host_input_enqueue_window(h, op, fields_json);
  if (host_input_barrier(h) != 0)
    return 0;
  if (host_scroll_async_active(h) &&
      (h->scroll_inflight || h->scroll_async_pending_dy != 0 ||
       h->scroll_async_pending_dx != 0)) {
    if (host_scroll_async_drain(h) != 0)
      return 0;
  }
  if (json_escape_string(op, opesc, sizeof(opesc)) != 0)
    return 0;
  omit_base = host_window_op_omit_base_seq(op);
  rebaseable = host_window_op_rebaseable(op);
  for (attempt = 0; attempt < 9; attempt++) {
    int unconditional = omit_base || fallback;
    int sent_base;

    v = service_client_view(h->svc);
    pre_n_panes = 0;
    pre_active_pane[0] = '\0';
    pre_active_special = 0;
    old_special_active = h->special.active;
    old_special_kind = h->special.kind;
    snprintf(old_special_pane, sizeof(old_special_pane), "%s",
             h->special.pane);
    if (v) {
      const ServicePane *ap = service_active_pane(v);

      for (i = 0; i < v->n_panes && pre_n_panes < HOST_SPECIAL_MAX_PANES;
           i++) {
        if (v->panes[i].id && v->panes[i].id[0]) {
          snprintf(pre_panes[pre_n_panes],
                   sizeof(pre_panes[pre_n_panes]), "%s", v->panes[i].id);
          pre_n_panes++;
        }
      }
      if (ap && ap->id && ap->id[0]) {
        snprintf(pre_active_pane, sizeof(pre_active_pane), "%s", ap->id);
        if (h->special.active)
          pre_active_special = host_special_has_pane(h, ap->id);
      }
    }
    sent_base = unconditional ? -1 : (v ? v->seq : 0);
    id = service_client_next_id(h->svc);
    if (unconditional) {
      if (fields_json && fields_json[0] != '\0') {
        n = snprintf(line, sizeof(line),
                     "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",%s,"
                     "\"source\":\"window\",\"actor\":\"window\"}",
                     id, opesc, fields_json);
      }
      else {
        n = snprintf(line, sizeof(line),
                     "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\","
                     "\"source\":\"window\",\"actor\":\"window\"}",
                     id, opesc);
      }
    }
    else if (fields_json && fields_json[0] != '\0') {
      n = snprintf(line, sizeof(line),
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",%s,\"base_seq\":%d,"
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc, fields_json, sent_base);
    }
    else {
      n = snprintf(line, sizeof(line),
                   "{\"v\":1,\"id\":\"w%d\",\"op\":\"%s\",\"base_seq\":%d,"
                   "\"source\":\"window\",\"actor\":\"window\"}",
                   id, opesc, sent_base);
    }
    if (n < 0 || (size_t)n >= sizeof(line)) {
      fprintf(stderr, "host: service request too large\n");
      return 0;
    }
    host_latency_service_send(h, op);
    if (service_client_send_request(h->svc, line) != 0) {
      fprintf(stderr, "host: cannot send service request %s\n", op);
      return 0;
    }
    if (strcmp(op, "window-prompt") != 0) {
      if (strcmp(op, "samples-open") == 0 ||
          strcmp(op, "processes") == 0 ||
          strcmp(op, "apt") == 0 ||
          (strcmp(op, "builtin") == 0 && fields_json &&
           strstr(fields_json, "\"action\":\"select\"") != NULL) ||
          (strcmp(op, "shell-run") == 0 && fields_json &&
           strstr(fields_json, "git commit --allow-empty-message") != NULL) ||
          strcmp(op, "shell-input") == 0)
        printf("info window_request id=w%d op=%s base_seq=%d fields=<redacted>\n",
               id, op, sent_base);
      else
        printf("info window_request id=w%d op=%s base_seq=%d fields=%.220s\n",
               id, op, sent_base, fields_json ? fields_json : "");
    }
    fflush(stdout);
    if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0)
      return 0;
    if (service_client_last_ok(h->svc)) {
      int preserve = 0;
      int suppress_transition = host_special_suppress_close(h);

      host_reveal_after_op(h, op, fields_json);
      if (h->svc && old_special_active && !suppress_transition &&
          old_special_kind != HOST_SPECIAL_VIEW_NONE) {
        int new_kind;

        host_special_sync_ui(h);
        new_kind = h->special.active ? h->special.kind : HOST_SPECIAL_VIEW_NONE;
        if (new_kind != old_special_kind) {
          h->special.active = 1;
          h->special.kind = old_special_kind;
          snprintf(h->special.pane, sizeof(h->special.pane), "%s",
                   old_special_pane);
          h->special.n_panes = 0;
          memset(h->special.panes, 0, sizeof(h->special.panes));
          if (old_special_pane[0]) {
            snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s",
                     old_special_pane);
            h->special.n_panes = 1;
          }
          h->builtin_hard_close = 0;
          host_special_close_ui(h, "service", "close");
          host_special_sync_ui(h);
        }
      }
      if (strcmp(op, "pane") == 0) {
        host_special_after_pane_request(h, fields_json, pre_panes,
                                        pre_n_panes, pre_active_pane,
                                        pre_active_special);
        preserve = 1;
      }
      else if (strcmp(op, "focus") == 0 ||
               strcmp(op, "view-scroll") == 0)
        preserve = 1;
      if (!h->svc && !preserve && host_special_suppress_close(h) == 0)
        host_special_dismiss_active(h, "service", "close");
      if (h->svc && !suppress_transition)
        host_special_sync_ui(h);
      return 1;
    }
    code = service_client_last_code(h->svc);
    if (strcmp(code, "conflict") != 0) {
      if (strcmp(code, "file_changed_on_disk") != 0 &&
          strcmp(code, "save_all_failed") != 0) {
        err = service_client_last_error(h->svc);
        host_yell_service_error(h, "service", op, code, err);
      }
      return 1;
    }
    if (unconditional)
      return 1;
    if (rebaseable) {
      if (!fallback) {
        fallback = 1;
        printf("info host_window_conflict_fallback id=w%d op=%s attempt=%d "
               "new_seq=%d reason=rebaseable\n",
               id, op, attempt + 1, v ? v->seq : 0);
        fflush(stdout);
        continue;
      }
      return 1;
    }
    if (attempt < 7)
      continue;
    if (!fallback) {
      fallback = 1;
      printf("info host_window_conflict_fallback id=w%d op=%s attempt=%d "
             "new_seq=%d reason=retry_exhausted\n",
             id, op, attempt + 1, v ? v->seq : 0);
      fflush(stdout);
      continue;
    }
  }
  return 1;
}


int host_send_window_request_readonly(Host *h, const char *op,
                                             const char *fields_json) {
  char line[4096];
  char opesc[128];
  char idstr[32];
  char code[80];
  char err[256];
  const ServiceView *v;
  int id;
  int ok = 0;
  int seq = 0;
  int n;

  if (!h || !h->svc || !op)
    return 0;
  if (host_input_barrier(h) != 0)
    return 0;
  if (host_scroll_async_active(h) &&
      (h->scroll_inflight || h->scroll_async_pending_dy != 0 ||
       h->scroll_async_pending_dx != 0)) {
    if (host_scroll_async_drain(h) != 0)
      return 0;
  }
  if (json_escape_string(op, opesc, sizeof(opesc)) != 0)
    return 0;
  v = service_client_view(h->svc);
  id = service_client_next_id(h->svc);
  snprintf(idstr, sizeof(idstr), "w%d", id);
  if (fields_json && fields_json[0] != '\0') {
    n = snprintf(line, sizeof(line),
                 "{\"v\":1,\"id\":\"%s\",\"op\":\"%s\",%s,"
                 "\"base_seq\":%d,\"source\":\"window\",\"actor\":\"window\"}",
                 idstr, opesc, fields_json, v ? v->seq : 0);
  }
  else {
    n = snprintf(line, sizeof(line),
                 "{\"v\":1,\"id\":\"%s\",\"op\":\"%s\","
                 "\"base_seq\":%d,\"source\":\"window\",\"actor\":\"window\"}",
                 idstr, opesc, v ? v->seq : 0);
  }
  if (n < 0 || (size_t)n >= sizeof(line))
    return 0;
  if (service_client_track_id(h->svc, idstr) != 0)
    return 0;
  host_latency_service_send(h, op);
  if (service_client_send_request(h->svc, line) != 0) {
    service_client_untrack_id(h->svc, idstr);
    return 0;
  }
  printf("info window_request id=%s op=%s base_seq=%d fields=%.220s\n",
         idstr, op, v ? v->seq : 0, fields_json ? fields_json : "");
  fflush(stdout);
  if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0) {
    service_client_untrack_id(h->svc, idstr);
    return 0;
  }
  if (!service_client_take_tracked(h->svc, idstr, &ok, &seq, code,
                                   sizeof(code), err, sizeof(err))) {
    service_client_untrack_id(h->svc, idstr);
    return 0;
  }
  if (!ok) {
    host_yell_service_error(h, "service", op, code, err);
    return 0;
  }
  return 1;
}

int host_active_view_cols(Host *h) {
  if (h && h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = service_active_pane(v);

    if (p) {
      const ServiceViewEntry *ae = p->view
          ? service_view_find_entry(v, p->view) : NULL;

      return host_pane_content_cols_for(h, p, ae);
    }
    return host_service_local_content_cols(h, v);
  }
  if (h && h->core)
    return host_core_content_cols(h);
  return h && h->vis_cols > 0 ? h->vis_cols : 1;
}


/* ---------- seat / registry ---------- */

static void seat_capabilities(void *data, struct wl_seat *seat,
                              uint32_t caps) {
  Host *h = data;

  (void)seat;
  host_seat_capabilities_apply(h, caps);
}

void host_seat_caps_transition(uint32_t old_caps, uint32_t new_caps,
                               HostSeatCapsTransition *out) {
  uint32_t removed = old_caps & ~new_caps;
  uint32_t added = new_caps & ~old_caps;

  if (!out)
    return;
  out->release_pointer = (removed & WL_SEAT_CAPABILITY_POINTER) != 0;
  out->release_keyboard = (removed & WL_SEAT_CAPABILITY_KEYBOARD) != 0;
  out->release_touch = (removed & WL_SEAT_CAPABILITY_TOUCH) != 0;
  out->add_pointer = (added & WL_SEAT_CAPABILITY_POINTER) != 0;
  out->add_keyboard = (added & WL_SEAT_CAPABILITY_KEYBOARD) != 0;
  out->add_touch = (added & WL_SEAT_CAPABILITY_TOUCH) != 0;
}

void host_seat_capabilities_apply(Host *h, uint32_t caps) {
  HostSeatCapsTransition tr;

  if (!h)
    return;
  host_seat_caps_transition(h->seat_caps, caps, &tr);
  h->seat_caps = caps;
  printf("info seat_capabilities pointer=%d keyboard=%d touch=%d\n",
         (caps & WL_SEAT_CAPABILITY_POINTER) != 0,
         (caps & WL_SEAT_CAPABILITY_KEYBOARD) != 0,
         (caps & WL_SEAT_CAPABILITY_TOUCH) != 0);
  fflush(stdout);
  if (!h->seat_inputs_bound)
    return;
  /* wl_seat capability changes invalidate removed devices; release/destroy
   * them (wl_pointer/keyboard/touch release since v3) and re-bind anything
   * newly available so input keeps working after compositor seat transitions. */
  if (h->pointer && tr.release_pointer) {
    if (wl_proxy_get_version((struct wl_proxy *)h->pointer) >= 3)
      wl_pointer_release(h->pointer);
    else
      wl_pointer_destroy(h->pointer);
    h->pointer = NULL;
    h->pointer_in = 0;
    h->pointer_enter_serial = 0;
    h->cursor_set = 0;
  }
  if (h->keyboard && tr.release_keyboard) {
    if (wl_proxy_get_version((struct wl_proxy *)h->keyboard) >= 3)
      wl_keyboard_release(h->keyboard);
    else
      wl_keyboard_destroy(h->keyboard);
    h->keyboard = NULL;
    h->keyboard_focused = 0;
    h->repeat_key = 0;
  }
  if (h->touch && tr.release_touch) {
    if (wl_proxy_get_version((struct wl_proxy *)h->touch) >= 3)
      wl_touch_release(h->touch);
    else
      wl_touch_destroy(h->touch);
    h->touch = NULL;
  }
  bind_seat_inputs(h);
  printf("info seat_inputs pointer=%d keyboard=%d touch=%d\n",
         h->pointer != NULL, h->keyboard != NULL, h->touch != NULL);
  fflush(stdout);
}

/* Input/clipboard objects and the xkb keymap/compose table are only needed
 * after first paint.  Binding them lazily keeps the keyboard keymap transfer,
 * xkb keymap compile and compose table load off the startup critical path
 * (and keeps clipboard offers from being dispatched during first present). */
void bind_seat_inputs(Host *h) {
  if (!h->seat)
    return;
  if ((h->seat_caps & WL_SEAT_CAPABILITY_POINTER) && !h->pointer) {
    /* Cursor theme/config resolution is lazy: pointer_enter/motion (or an
     * explicit cursor-probe script step) loads it, keeping desktop cursor
     * config/gsettings work off the interactive startup path. */
    h->pointer = wl_seat_get_pointer(h->seat);
    wl_pointer_add_listener(h->pointer, &pointer_listener, h);
  }
  if ((h->seat_caps & WL_SEAT_CAPABILITY_KEYBOARD) && !h->keyboard) {
    h->keyboard = wl_seat_get_keyboard(h->seat);
    wl_keyboard_add_listener(h->keyboard, &keyboard_listener, h);
  }
  if ((h->seat_caps & WL_SEAT_CAPABILITY_TOUCH) && !h->touch) {
    h->touch = wl_seat_get_touch(h->seat);
    wl_touch_add_listener(h->touch, &touch_listener, h);
  }
  if (h->data_device_manager && !h->data_device) {
    h->data_device =
        wl_data_device_manager_get_data_device(h->data_device_manager, h->seat);
    wl_data_device_add_listener(h->data_device, &data_device_listener, h);
  }
  if (h->primary_sel_manager && !h->primary_sel_device) {
    h->primary_sel_device = zwp_primary_selection_device_manager_v1_get_device(
        h->primary_sel_manager, h->seat);
    if (h->primary_sel_device)
      zwp_primary_selection_device_v1_add_listener(h->primary_sel_device,
                                                    &primary_device_listener,
                                                    h);
  }
  h->seat_inputs_bound = 1;
}


static void seat_name(void *data, struct wl_seat *seat, const char *name) {
  Host *h = data;

  (void)seat;
  printf("info seat_name=%s\n", name ? name : "(unnamed)");
  fflush(stdout);
  (void)h;
}


static const struct wl_seat_listener seat_listener = {
  .capabilities = seat_capabilities,
  .name = seat_name,
};


static void shm_format(void *data, struct wl_shm *shm, uint32_t format) {
  Host *h = data;

  (void)shm;
  if (format == WL_SHM_FORMAT_XRGB8888)
    h->shm_xrgb = 1;
  else if (format == WL_SHM_FORMAT_ARGB8888)
    h->shm_argb = 1;
}


static const struct wl_shm_listener shm_listener = {
  .format = shm_format,
};


static void registry_global(void *data, struct wl_registry *registry,
                            uint32_t name, const char *interface,
                            uint32_t version) {
  Host *h = data;

  if (strcmp(interface, "wl_compositor") == 0) {
    h->compositor_version = version < 4 ? version : 4;
    h->compositor = wl_registry_bind(registry, name, &wl_compositor_interface,
                                     h->compositor_version);
  }
  else if (strcmp(interface, "wl_shm") == 0) {
    h->shm = wl_registry_bind(registry, name, &wl_shm_interface, 1);
    wl_shm_add_listener(h->shm, &shm_listener, h);
  }
  else if (strcmp(interface, "xdg_wm_base") == 0) {
    h->wm_base =
        wl_registry_bind(registry, name, &xdg_wm_base_interface, 1);
    xdg_wm_base_add_listener(h->wm_base, &wm_base_listener, h);
  }
  else if (strcmp(interface, "wl_seat") == 0) {
    h->seat_version = version < 5 ? version : 5;
    h->seat =
        wl_registry_bind(registry, name, &wl_seat_interface, h->seat_version);
    wl_seat_add_listener(h->seat, &seat_listener, h);
  }
  else if (strcmp(interface, "wl_output") == 0) {
    Output *o = calloc(1, sizeof(*o));

    if (!o)
      return;
    o->host = h;
    o->global_name = name;
    o->scale = 1;
    o->wl_output = wl_registry_bind(registry, name, &wl_output_interface,
                                    version < 4 ? version : 4);
    wl_output_add_listener(o->wl_output, &output_listener, o);
    o->next = h->outputs;
    h->outputs = o;
  }
  else if (strcmp(interface, "wl_data_device_manager") == 0) {
    h->data_device_manager = wl_registry_bind(
        registry, name, &wl_data_device_manager_interface, 1);
  }
  else if (strcmp(interface, "zwp_primary_selection_device_manager_v1") == 0) {
    h->primary_sel_manager = wl_registry_bind(
        registry, name, &zwp_primary_selection_device_manager_v1_interface, 1);
    printf("info primary_protocol=available interface=%s version=%u\n",
           interface, version);
    fflush(stdout);
  }
  else if (strcmp(interface, "wp_viewporter") == 0) {
    h->cursor_viewporter =
        wl_registry_bind(registry, name, &wp_viewporter_interface, 1);
  }
}


static void registry_global_remove(void *data, struct wl_registry *registry,
                                   uint32_t name) {
  Host *h = data;
  Output **pp = &h->outputs;

  (void)registry;
  while (*pp) {
    Output *o = *pp;

    if (o->global_name == name) {
      *pp = o->next;
      if (o->wl_output)
        wl_output_destroy(o->wl_output);
      free(o);
      refresh_scale(h);
      return;
    }
    pp = &o->next;
  }
}


static const struct wl_registry_listener registry_listener = {
  .global = registry_global,
  .global_remove = registry_global_remove,
};


int init_display(Host *h) {
  if (!h->display) {
    fprintf(stderr,
            "host: wl_display_connect failed (WAYLAND_DISPLAY=%s "
            "XDG_RUNTIME_DIR=%s)\n",
            getenv("WAYLAND_DISPLAY") ? getenv("WAYLAND_DISPLAY") : "(unset)",
            getenv("XDG_RUNTIME_DIR") ? getenv("XDG_RUNTIME_DIR") : "(unset)");
    return -1;
  }
  h->width = h->opt.width;
  h->height = h->opt.height;
  h->registry = wl_display_get_registry(h->display);
  if (!h->registry)
    return -1;
  wl_registry_add_listener(h->registry, &registry_listener, h);
  if (wl_display_roundtrip(h->display) < 0)
    return -1;
  mark(&h->tm, "registry_roundtrip");
  if (!h->compositor || !h->shm || !h->wm_base) {
    fprintf(stderr,
            "host: missing required Wayland globals (compositor=%d shm=%d "
            "wm_base=%d)\n",
            h->compositor != NULL, h->shm != NULL, h->wm_base != NULL);
    return -1;
  }
  /* Create the toplevel before the second roundtrip: its initial commit
   * travels with the roundtrip request, so the compositor's configure arrives
   * while the same roundtrip also delivers output scale, seat capabilities and
   * shm formats.  Window configure no longer waits behind font/shaping work. */
  if (create_window(h) != 0)
    return -1;
  if (wl_display_flush(h->display) < 0) {
    fprintf(stderr, "host: wl_display_flush failed after window create: %s\n",
            strerror(errno));
    return -1;
  }
  if (wl_display_roundtrip(h->display) < 0)
    return -1;
  mark(&h->tm, "configure_roundtrip");
  if (h->shm_xrgb)
    h->shm_format = WL_SHM_FORMAT_XRGB8888;
  else if (h->shm_argb)
    h->shm_format = WL_SHM_FORMAT_ARGB8888;
  else {
    fprintf(stderr, "host: wl_shm offers neither XRGB8888 nor ARGB8888\n");
    return -1;
  }
  /* Clipboard/primary and input objects are bound lazily after first paint
   * (bind_seat_inputs); no third startup roundtrip here. */
  h->scale = compute_output_scale(h);
  if (!h->seat)
    printf("info warning=no_wl_seat\n");
  if (!h->outputs)
    printf("info warning=no_wl_output\n");
  if (!h->data_device_manager)
    printf("info warning=no_wl_data_device_manager\n");
  if (!h->primary_sel_manager)
    printf("info warning=no_primary_selection_protocol fallback=none\n");
  printf("info display connected compositor_v=%u shm_format=%s scale=%d "
         "outputs=%s\n",
         h->compositor_version,
         h->shm_format == WL_SHM_FORMAT_XRGB8888 ? "XRGB8888" : "ARGB8888",
         h->scale, h->outputs ? "yes" : "no");
  fflush(stdout);
  return 0;
}


/* ---------- fonts / shaping ---------- */

int init_fontconfig(Host *h) {
  FcConfig *cfg;
  FcResult result = FcResultNoMatch;
  FcChar8 *font_file = NULL;
  static const char *known_dejavu =
      "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf";

  /* Fast path for the default monospace font: skip fontconfig's full
   * configuration/cache load (~47-102 ms on the real GNOME host) when the
   * canonical DejaVu file is present.  Other families still go through
   * fontconfig matching below. */
  if (strcmp(h->opt.font_family, "DejaVu Sans Mono") == 0 &&
      access(known_dejavu, R_OK) == 0) {
    h->font_path = known_dejavu;
    printf("info font_file=%s font_source=direct\n", h->font_path);
    fflush(stdout);
    return 0;
  }
  if (!FcInitLoadConfigAndFonts()) {
    fprintf(stderr, "host: fontconfig init failed\n");
    return -1;
  }
  cfg = FcConfigGetCurrent();
  h->fc_pat = FcPatternCreate();
  if (!h->fc_pat)
    return -1;
  FcPatternAddString(h->fc_pat, FC_FAMILY,
                     (const FcChar8 *)h->opt.font_family);
  FcConfigSubstitute(cfg, h->fc_pat, FcMatchPattern);
  FcDefaultSubstitute(h->fc_pat);
  h->fc_match = FcFontMatch(cfg, h->fc_pat, &result);
  if (!h->fc_match ||
      FcPatternGetString(h->fc_match, FC_FILE, 0, &font_file) !=
          FcResultMatch ||
      !font_file) {
    fprintf(stderr, "host: fontconfig could not resolve font '%s'\n",
            h->opt.font_family);
    return -1;
  }
  h->font_path = (const char *)font_file;
  printf("info font_file=%s font_source=fontconfig\n", h->font_path);
  fflush(stdout);
  return 0;
}


int init_freetype(Host *h) {
  const char *font_file = h->font_path;

  if (!font_file || font_file[0] == '\0')
    return -1;
  if (FT_Init_FreeType(&h->ft) != 0) {
    fprintf(stderr, "host: FT_Init_FreeType failed\n");
    return -1;
  }
  if (FT_New_Face(h->ft, font_file, 0, &h->face) != 0) {
    fprintf(stderr, "host: FT_New_Face failed for %s\n", font_file);
    return -1;
  }
  return 0;
}


static const char *host_icon_font_resolve_path(Host *h, char *out,
                                                     size_t cap) {
  const char *env = getenv("TRICH_ICON_FONT");
  char exe[2048];
  char *slash;
  ssize_t n;

  (void)h;
  if (env && env[0]) {
    snprintf(out, cap, "%s", env);
    return "env";
  }
  n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
  if (n > 0 && (size_t)n < sizeof(exe)) {
    exe[n] = '\0';
    slash = strrchr(exe, '/');
    if (slash) {
      *slash = '\0';
      snprintf(out, cap, "%s/assets/bootstrap-icons.woff", exe);
      return "assets";
    }
  }
  snprintf(out, cap, "assets/bootstrap-icons.woff");
  return "assets";
}


int host_icon_font_ensure(Host *h) {
  char path[PATH_MAX];
  const char *source;

  if (!h)
    return 0;
  if (h->icon_font_state > 0 && h->icon_face)
    return 1;
  if (h->icon_font_state < 0)
    return 0;
  h->icon_font_state = -1;
  if (!h->ft)
    return 0;
  source = host_icon_font_resolve_path(h, path, sizeof(path));
  if (access(path, R_OK) != 0) {
    printf("info icon_font=missing source=%s fallback=procedural\n", source);
    fflush(stdout);
    return 0;
  }
  if (FT_New_Face(h->ft, path, 0, &h->icon_face) != 0 || !h->icon_face) {
    h->icon_face = NULL;
    printf("info icon_font=error source=%s fallback=procedural\n", source);
    fflush(stdout);
    return 0;
  }
  h->icon_font_state = 1;
  printf("info icon_font=loaded source=%s\n", source);
  fflush(stdout);
  return 1;
}


void host_icon_font_free(Host *h) {
  if (h && h->icon_face) {
    FT_Done_Face(h->icon_face);
    h->icon_face = NULL;
  }
}


/* ---------- missing-glyph fallback faces (emoji/symbols) ---------- */

static int host_fallback_add_path(Host *h, const char *path, uint32_t cp,
                                  FT_UInt *out_gid, int *out_color) {
  int i;
  FT_Face face = NULL;
  FT_UInt gid;

  if (out_gid)
    *out_gid = 0;
  if (out_color)
    *out_color = 0;
  if (!h || !h->ft || !path || !path[0])
    return -1;
  for (i = 0; i < h->fallback_face_count; i++) {
    if (strcmp(h->fallback_paths[i], path) == 0) {
      gid = FT_Get_Char_Index(h->fallback_faces[i], cp);
      if (out_gid)
        *out_gid = gid;
      if (out_color)
        *out_color = h->fallback_color[i] ? 1 : 0;
      return gid ? i : -1;
    }
  }
  if (h->font_path && strcmp(h->font_path, path) == 0)
    return -1;
  if (h->fallback_face_count >= (int)(sizeof(h->fallback_faces) /
                                      sizeof(h->fallback_faces[0])))
    return -1;
  if (FT_New_Face(h->ft, path, 0, &face) != 0 || !face)
    return -1;
  i = h->fallback_face_count;
  h->fallback_faces[i] = face;
  h->fallback_color[i] = FT_HAS_COLOR(face) ? 1 : 0;
  snprintf(h->fallback_paths[i], sizeof(h->fallback_paths[i]), "%s", path);
  h->fallback_face_count++;
  gid = FT_Get_Char_Index(face, cp);
  if (out_gid)
    *out_gid = gid;
  if (out_color)
    *out_color = h->fallback_color[i] ? 1 : 0;
  printf("info font_fallback index=%d color=%d path=%s\n", i,
         h->fallback_color[i] ? 1 : 0, path);
  fflush(stdout);
  return gid ? i : -1;
}

static int host_fallback_try_family(Host *h, FcConfig *cfg,
                                    const char *family, uint32_t cp,
                                    FT_UInt *out_gid, int *out_color) {
  FcPattern *pat = FcPatternCreate();
  FcPattern *match;
  FcResult res = FcResultNoMatch;
  FcChar8 *file = NULL;
  int idx = -1;

  if (!pat)
    return -1;
  FcPatternAddString(pat, FC_FAMILY, (const FcChar8 *)family);
  FcConfigSubstitute(cfg, pat, FcMatchPattern);
  FcDefaultSubstitute(pat);
  match = FcFontMatch(cfg, pat, &res);
  if (match &&
      FcPatternGetString(match, FC_FILE, 0, &file) == FcResultMatch && file &&
      file[0]) {
    idx = host_fallback_add_path(h, (const char *)file, cp, out_gid,
                                 out_color);
  }
  if (match)
    FcPatternDestroy(match);
  FcPatternDestroy(pat);
  return idx;
}

static int host_fallback_find(Host *h, uint32_t cp, FT_UInt *out_gid,
                              int *out_color) {
  static const char *emoji_families[] = {
    "Noto Color Emoji", "Apple Color Emoji", "Segoe UI Emoji",
    "Twemoji Mozilla",  "EmojiOne Color",   "Noto Emoji",
  };
  FcConfig *cfg;
  FcCharSet *cs;
  FcPattern *pat;
  FcFontSet *fs;
  FcCharSet *sort_cs = NULL;
  FcResult res = FcResultNoMatch;
  unsigned int i;
  int idx = -1;

  if (!h || !h->ft || !cp)
    return -1;
  if (!h->fallback_fc_loaded && !h->fc_pat) {
    h->fallback_fc_loaded = 1;
    if (!FcInitLoadConfigAndFonts())
      return -1;
  }
  cfg = FcConfigGetCurrent();
  if (!cfg)
    return -1;
  if (!h->fallback_emoji_tried) {
    h->fallback_emoji_tried = 1;
    for (i = 0; i < sizeof(emoji_families) / sizeof(emoji_families[0]); i++) {
      idx = host_fallback_try_family(h, cfg, emoji_families[i], cp, out_gid,
                                     out_color);
      if (idx >= 0)
        return idx;
    }
  }
  cs = FcCharSetCreate();
  if (!cs)
    return -1;
  if (!FcCharSetAddChar(cs, cp)) {
    FcCharSetDestroy(cs);
    return -1;
  }
  pat = FcPatternCreate();
  if (!pat) {
    FcCharSetDestroy(cs);
    return -1;
  }
  FcPatternAddCharSet(pat, FC_CHARSET, cs);
  FcConfigSubstitute(cfg, pat, FcMatchPattern);
  FcDefaultSubstitute(pat);
  fs = FcFontSort(cfg, pat, FcTrue, &sort_cs, &res);
  if (sort_cs)
    FcCharSetDestroy(sort_cs);
  if (fs) {
    unsigned int limit = fs->nfont < 64 ? (unsigned int)fs->nfont : 64u;

    for (i = 0; i < limit; i++) {
      FcPattern *font = fs->fonts[i];
      FcCharSet *fcs = NULL;
      FcChar8 *file = NULL;

      if (FcPatternGetCharSet(font, FC_CHARSET, 0, &fcs) == FcResultMatch &&
          fcs && !FcCharSetHasChar(fcs, cp))
        continue;
      if (FcPatternGetString(font, FC_FILE, 0, &file) != FcResultMatch ||
          !file || !file[0])
        continue;
      idx = host_fallback_add_path(h, (const char *)file, cp, out_gid,
                                   out_color);
      if (idx >= 0)
        break;
    }
    FcFontSetDestroy(fs);
  }
  FcPatternDestroy(pat);
  FcCharSetDestroy(cs);
  return idx;
}

int host_fallback_resolve(Host *h, uint32_t cp, FT_Face *out_face,
                           FT_UInt *out_glyph, int *out_color) {
  int i;
  int slot;
  int face_idx = -1;
  FT_UInt gid = 0;
  int color = 0;

  if (out_face)
    *out_face = NULL;
  if (out_glyph)
    *out_glyph = 0;
  if (out_color)
    *out_color = 0;
  if (!h || !cp || !h->ft)
    return 0;
  for (i = 0; i < (int)(sizeof(h->fallback_cp_keys) /
                         sizeof(h->fallback_cp_keys[0]));
       i++) {
    if (h->fallback_cp_keys[i] == cp) {
      face_idx = (int)h->fallback_cp_face[i];
      if (face_idx >= 0 && face_idx < h->fallback_face_count) {
        if (out_face)
          *out_face = h->fallback_faces[face_idx];
        if (out_glyph)
          *out_glyph = h->fallback_cp_glyph[i];
        if (out_color)
          *out_color = h->fallback_color[face_idx] ? 1 : 0;
        return 1;
      }
      return 0;
    }
  }
  for (i = 0; i < h->fallback_face_count; i++) {
    gid = FT_Get_Char_Index(h->fallback_faces[i], cp);
    if (gid) {
      face_idx = i;
      color = h->fallback_color[i] ? 1 : 0;
      break;
    }
  }
  if (face_idx < 0)
    face_idx = host_fallback_find(h, cp, &gid, &color);
  slot = h->fallback_cp_next++ %
         (int)(sizeof(h->fallback_cp_keys) / sizeof(h->fallback_cp_keys[0]));
  h->fallback_cp_keys[slot] = cp;
  h->fallback_cp_face[slot] = (signed char)(face_idx >= 0 ? face_idx : -1);
  h->fallback_cp_glyph[slot] = face_idx >= 0 ? gid : 0;
  if (face_idx < 0 || face_idx >= h->fallback_face_count || !gid)
    return 0;
  if (out_face)
    *out_face = h->fallback_faces[face_idx];
  if (out_glyph)
    *out_glyph = gid;
  if (out_color)
    *out_color = h->fallback_color[face_idx] ? 1 : 0;
  return 1;
}

void host_fallback_free(Host *h) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->fallback_face_count; i++) {
    if (h->fallback_faces[i])
      FT_Done_Face(h->fallback_faces[i]);
    h->fallback_faces[i] = NULL;
    h->fallback_paths[i][0] = '\0';
  }
  h->fallback_face_count = 0;
}


int shape_text(Host *h) {
  int px = h->opt.size_px * (h->scale > 0 ? h->scale : 1);
  int xs = 0;
  int ys = 0;
  unsigned int i;

  if (!h->face)
    return -1;
  host_render_caches_clear(h);
  h->canvas_valid = 0;
  h->redraw_partial_ok = 0;
  if (h->hb_font) {
    hb_font_destroy(h->hb_font);
    h->hb_font = NULL;
  }
  if (FT_Set_Pixel_Sizes(h->face, 0, (FT_UInt)px) != 0) {
    fprintf(stderr, "host: FT_Set_Pixel_Sizes failed\n");
    return -1;
  }
  h->hb_font = hb_ft_font_create(h->face, NULL);
  if (!h->hb_font) {
    fprintf(stderr, "host: hb_ft_font_create failed\n");
    return -1;
  }
  if (!h->hb_buf) {
    h->hb_buf = hb_buffer_create();
    if (!h->hb_buf) {
      fprintf(stderr, "host: hb_buffer_create failed\n");
      return -1;
    }
  }
  else {
    hb_buffer_clear_contents(h->hb_buf);
  }
  hb_buffer_add_utf8(h->hb_buf, h->opt.text, -1, 0, -1);
  hb_buffer_guess_segment_properties(h->hb_buf);
  hb_shape(h->hb_font, h->hb_buf, NULL, 0);
  h->glyphs = hb_buffer_get_glyph_infos(h->hb_buf, &h->glyph_count);
  h->positions = hb_buffer_get_glyph_positions(h->hb_buf, NULL);
  hb_font_get_scale(h->hb_font, &xs, &ys);
  h->hb_xscale = xs;
  if (xs > 0)
    h->units_to_px = (double)px / (double)xs;
  else
    h->units_to_px = 1.0 / 64.0;
  h->advance_px = 0.0;
  for (i = 0; i < h->glyph_count; i++)
    h->advance_px += (double)h->positions[i].x_advance * h->units_to_px;

  /* Monospace cell metrics for buffer rows. */
  hb_buffer_clear_contents(h->hb_buf);
  hb_buffer_add_utf8(h->hb_buf, "M", 1, 0, 1);
  hb_buffer_guess_segment_properties(h->hb_buf);
  hb_shape(h->hb_font, h->hb_buf, NULL, 0);
  {
    hb_glyph_position_t *cpos = hb_buffer_get_glyph_positions(h->hb_buf, NULL);
    double adv = cpos != NULL ? (double)cpos[0].x_advance * h->units_to_px
                              : (double)px * 0.6;

    h->cell_w = adv > 1.0 ? adv : (double)px * 0.6;
  }
  {
    int natural_h = (int)llround((double)h->face->size->metrics.height / 64.0);
    double line_scale = h->opt.line_height >= 1.0 ? h->opt.line_height : 1.5;
    int leading_top;

    h->line_h = (int)llround((double)px * line_scale);
    if (h->line_h < natural_h)
      h->line_h = natural_h;
    if (h->line_h < px)
      h->line_h = px + 2;
    h->ascent_px =
        (int)llround((double)h->face->size->metrics.ascender / 64.0);
    if (h->ascent_px <= 0)
      h->ascent_px = px;
    leading_top = natural_h > 0 ? (h->line_h - natural_h) / 2 : 0;
    if (leading_top > 0)
      h->ascent_px += leading_top;
    if (h->ascent_px > h->line_h)
      h->ascent_px = h->line_h - 2;
  }
  return 0;
}


int host_zoom_by(Host *h, int delta) {
  int old_px;
  int new_px;
  int clamped = 0;

  if (!h || delta == 0)
    return 0;
  host_axis_abort_motion(h, "zoom");
  old_px = h->opt.size_px;
  new_px = old_px + delta;
  if (new_px < HOST_FONT_MIN_PX) {
    new_px = HOST_FONT_MIN_PX;
    clamped = 1;
  }
  if (new_px > HOST_FONT_MAX_PX) {
    new_px = HOST_FONT_MAX_PX;
    clamped = 1;
  }
  if (new_px != old_px) {
    h->opt.size_px = new_px;
    if (shape_text(h) != 0) {
      fprintf(stderr, "host: zoom re-shape failed at %dpx, restoring %dpx\n",
              new_px, old_px);
      h->opt.size_px = old_px;
      (void)shape_text(h);
      new_px = old_px;
    }
    else {
      layout_sync(h);
      if (h->svc)
        (void)host_pump_service(h, HOST_SERVICE_WAIT_MS, 1);
      update_scroll(h);
      h->redraw_needed = 1;
      host_write_window_state(h);
    }
  }
  printf("info host_zoom size_px=%d offset=%s delta=%d clamped=%d cell=%.2f "
         "line_h=%d ascent_px=%d cols=%d rows=%d status_top=%d\n",
         h->opt.size_px, delta > 0 ? "in" : "out", delta, clamped,
         h->cell_w, h->line_h, h->ascent_px, h->vis_cols, h->vis_rows,
         h->status_top);
  fflush(stdout);
  return 1;
}


int host_zoom_key(Host *h, const char *seq) {
  if (!h || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-=") == 0 || strcmp(seq, "C-+") == 0)
    return host_zoom_by(h, 1);
  if (strcmp(seq, "C--") == 0 || strcmp(seq, "C-_") == 0)
    return host_zoom_by(h, -1);
  return 0;
}


/* ---------- window create / present ---------- */

static int create_window(Host *h) {
  h->surface = wl_compositor_create_surface(h->compositor);
  if (!h->surface) {
    fprintf(stderr, "host: wl_compositor_create_surface failed\n");
    return -1;
  }
  wl_surface_add_listener(h->surface, &surface_listener, h);
  wl_surface_set_buffer_scale(h->surface, (int32_t)h->scale);
  h->xdg_surface = xdg_wm_base_get_xdg_surface(h->wm_base, h->surface);
  if (!h->xdg_surface) {
    fprintf(stderr, "host: xdg_wm_base_get_xdg_surface failed\n");
    return -1;
  }
  xdg_surface_add_listener(h->xdg_surface, &xdg_surface_listener, h);
  h->xdg_toplevel = xdg_surface_get_toplevel(h->xdg_surface);
  if (!h->xdg_toplevel) {
    fprintf(stderr, "host: xdg_surface_get_toplevel failed\n");
    return -1;
  }
  xdg_toplevel_add_listener(h->xdg_toplevel, &toplevel_listener, h);
  xdg_toplevel_set_title(h->xdg_toplevel, "trich");
  xdg_toplevel_set_app_id(h->xdg_toplevel, "trich");
  /* Request initial maximize/fullscreen before the first empty surface commit
   * so the compositor includes the requested state in the initial configure
   * and maps the window correctly from the start, instead of seeing a normal
   * mapped window followed by a post-map maximize request (some GNOME/S Mutter
   * setups keep that window hidden until a workspace re-expose). */
  if (h->opt.maximized) {
    xdg_toplevel_set_maximized(h->xdg_toplevel);
    h->initial_window_flags_sent = 1;
  }
  if (h->opt.fullscreen) {
    xdg_toplevel_set_fullscreen(h->xdg_toplevel, NULL);
    h->initial_window_flags_sent = 1;
  }
  wl_surface_commit(h->surface);
  return 0;
}


void host_apply_window_flags(Host *h) {
  if (!h->initial_window_flags_sent) {
    if (h->opt.maximized && h->xdg_toplevel)
      xdg_toplevel_set_maximized(h->xdg_toplevel);
    if (h->opt.fullscreen && h->xdg_toplevel)
      xdg_toplevel_set_fullscreen(h->xdg_toplevel, NULL);
  }
  h->window_flags_applied = 1;
  printf("info window_state width=%d height=%d maximized=%d fullscreen=%d "
         "requested_maximized=%d requested_fullscreen=%d\n",
         h->width, h->height, h->max_state ? 1 : 0,
         h->fullscreen_state ? 1 : 0, h->opt.maximized, h->opt.fullscreen);
  fflush(stdout);
  host_write_window_state(h);
  if (h->display && wl_display_flush(h->display) < 0 && errno != EAGAIN)
    fprintf(stderr, "host: wl_display_flush failed after window flags: %s\n",
            strerror(errno));
}


int host_startup_configure_ready(const Host *h) {
  return h && h->configured && h->configured_acked;
}


int host_first_expose_ready(Host *h) {
  if (!h || !h->first_expose_pending || !h->mapped || !h->buffers_allocated)
    return 0;
  if (h->pending_resize)
    return 0;
  /* Do not wait for a maximize/fullscreen state configure here: GNOME can
   * defer that configure until an external expose/workspace switch, which
   * left the post-map redraw gated forever and the window hidden. Present the
   * current configured-size frame immediately; any later state/size configure
   * still schedules its own full-damage redraw/resize. */
  return host_present_ready(h);
}


int wait_configure(Host *h) {
  double deadline = now_ms() + 3000.0;

  while (!host_startup_configure_ready(h) && !host_stop_requested()) {
    double rem = deadline - now_ms();
    int r;

    if (rem <= 0.0) {
      fprintf(stderr, "host: timed out waiting for xdg_surface configure\n");
      return -1;
    }
    r = host_dispatch(h, (int)rem);
    if (r < 0) {
      fprintf(stderr, "host: Wayland dispatch failed waiting configure\n");
      return -1;
    }
  }
  /* Flush the ack_configure queued by the configure listener before buffers
   * are allocated or the first buffer commit is prepared. */
  if (h->display && wl_display_flush(h->display) < 0 && errno != EAGAIN) {
    fprintf(stderr, "host: wl_display_flush failed after configure ack: %s\n",
            strerror(errno));
    return -1;
  }
  printf("info window=wayland app_id=trich title=trich "
         "logical=%dx%d scale=%d configure_serial_acked=%d\n",
         h->width, h->height, h->scale, h->configured_acked);
  fflush(stdout);
  return 0;
}


static ShmBuffer *pick_buffer(Host *h) {
  int tries = 0;

  while (tries < 2) {
    int idx = (h->current_buffer + tries) % 2;

    if (h->buffers[idx].buffer && !h->buffers[idx].busy) {
      h->current_buffer = (idx + 1) % 2;
      return &h->buffers[idx];
    }
    tries++;
  }
  if (wait_any_buffer_idle(h, 1000) != 0)
    return NULL;
  tries = 0;
  while (tries < 2) {
    int idx = (h->current_buffer + tries) % 2;

    if (h->buffers[idx].buffer && !h->buffers[idx].busy) {
      h->current_buffer = (idx + 1) % 2;
      return &h->buffers[idx];
    }
    tries++;
  }
  return NULL;
}


int host_apply_pending_resize(Host *h) {
  if (!h)
    return -1;
  if (h->pending_resize && h->mapped) {
    host_context_menu_cancel(h, "resize", "resize");
    /* Keep the currently displayed buffers attached: committing a NULL buffer
     * to release them unmaps the toplevel and makes Mutter cancel an active
     * xdg_toplevel.resize grab (the resize ended after the first configure).
     * Rebuild only the render/surface state here; each idle shm buffer is
     * reallocated at the new size lazily when pick_buffer selects it, so the
     * old front buffer stays mapped until the first new-size commit replaces
     * it and is released normally afterwards. */
    if (h->buffers_allocated && surface_state_alloc(h) != 0)
      return -1;
    h->pending_resize = 0;
    h->redraw_needed = 1;
    h->present_force_damage = 1;
    h->first_expose_pending = 0;
  }
  else if (h->pending_resize && !h->mapped) {
    h->pending_resize = 0;
  }
  return 0;
}


static void host_verify_buffer_parity(Host *h, const ShmBuffer *b,
                                      int *out_pixels, int *out_rows) {
  int pixels = 0;
  int rows = 0;
  int y;

  /* -1 marks an unverified/unavailable comparison; only >=0 frames count
   * toward parity_frames in the latency recorder. */
  *out_pixels = -1;
  *out_rows = -1;
  if (!h || !b || !h->opt.verify_frame_parity)
    return;
  if (!b->data || !h->canvas.data || b->w != h->canvas.w ||
      b->h != h->canvas.h || b->stride != h->canvas.stride)
    return;
  for (y = 0; y < b->h; y++) {
    const unsigned char *bp = b->data + (size_t)y * b->stride;
    const unsigned char *cp = h->canvas.data + (size_t)y * h->canvas.stride;

    if (memcmp(bp, cp, (size_t)b->w * 4) == 0)
      continue;
    rows++;
    {
      const uint32_t *bw = (const uint32_t *)bp;
      const uint32_t *cw = (const uint32_t *)cp;
      int x;

      for (x = 0; x < b->w; x++)
        if (bw[x] != cw[x])
          pixels++;
    }
  }
  *out_pixels = pixels;
  *out_rows = rows;
}

static int present_frame_impl(Host *h, int first, int dump_ppm, int commit) {
  ShmBuffer *b;
  HostFrameCb *fc;
  int force_damage;
  int damage_full;
  int damage_rows;
  int parity_pixels;
  int parity_rows;

  if (first && !h->configured_acked) {
    fprintf(stderr,
            "host: first present requires an acked xdg_surface configure\n");
    return -1;
  }
  /* Pick up queued configure events (for example a maximize request sent just
   * after the first frame) before committing another buffer at the old size,
   * which xdg-shell rejects when the toplevel is now maximized. */
  if (h->mapped && host_dispatch(h, 0) < 0)
    return -1;
  if (host_apply_pending_resize(h) != 0)
    return -1;
  force_damage = h->present_force_damage;
  layout_sync(h);
  host_prompt_sync_service_inset(h);
  host_cursor_refresh(h, "redraw");
  b = pick_buffer(h);
  if (!b) {
    fprintf(stderr, "host: no free shm buffer\n");
    return -1;
  }
  /* pick_buffer can dispatch while waiting for an idle buffer, which may
   * deliver another interactive-resize configure. Re-apply state and size the
   * picked idle buffer for the latest configured dimensions before rendering. */
  if (host_apply_pending_resize(h) != 0)
    return -1;
  if (shm_buffer_resize_target(h, b) != 0) {
    fprintf(stderr, "host: failed to resize shm buffer\n");
    return -1;
  }
  force_damage = h->present_force_damage;
  layout_sync(h);
  host_prompt_sync_service_inset(h);
  host_cursor_refresh(h, "redraw");
  host_latency_note_buffer(h, b);
  host_latency_render_begin(h);
  render_buffer(h, b);
  host_latency_render_end(h);
  if (!first && !force_damage && h->frame_full == 0 &&
      h->frame_damage_full == 0 && h->frame_dirty_n == 0) {
    /* No visible row changed: skip attach/commit entirely. */
    h->redraw_needed = 0;
    return 0;
  }
  damage_full = force_damage || h->frame_full || h->frame_damage_full;
  damage_rows = 0;
  if (damage_full)
    damage_rows = b->h;
  else {
    int bi;

    for (bi = 0; bi < h->frame_dirty_n; bi++)
      damage_rows += h->frame_band_y1[bi] - h->frame_band_y0[bi];
  }
  host_verify_buffer_parity(h, b, &parity_pixels, &parity_rows);
  if (h->opt.verify_frame_parity &&
      (parity_pixels < 0 || parity_rows < 0)) {
    printf("info warning=frame_parity_unverified buffer=%dx%d canvas=%dx%d\n",
           b->w, b->h, h->canvas.w, h->canvas.h);
    fflush(stdout);
  }
  else if (h->opt.verify_frame_parity &&
           (parity_pixels > 0 || parity_rows > 0)) {
    printf("info warning=frame_parity_mismatch pixels=%d rows=%d\n",
           parity_pixels, parity_rows);
    fflush(stdout);
  }
  if (first) {
    printf("info surface=%dx%d scale=%d buffer=%dx%d ink_pixels=%ld "
           "ink_bbox=%d,%d..%d,%d buffer_ink_pixels=%ld "
           "buffer_ink_bbox=%d,%d..%d,%d rows=%d cols=%d cursor_col=%d "
           "cursor_line=%d scroll=%d scroll_x=%d\n",
           h->width, h->height, h->scale, b->w, b->h, h->ink_pixels,
           h->ink_min_x, h->ink_min_y, h->ink_max_x, h->ink_max_y,
           h->buffer_ink_pixels, h->buffer_ink_min_x, h->buffer_ink_min_y,
           h->buffer_ink_max_x, h->buffer_ink_max_y, h->vis_rows,
           h->vis_cols, h->cursor_x, h->cursor_y, h->scroll_top,
           h->scroll_left);
    fflush(stdout);
  }
  else if (!h->opt.quiet_log) {
    printf("info redraw buffer=%dx%d ink_pixels=%ld buffer_ink_pixels=%ld "
           "rows=%d cols=%d cursor_col=%d cursor_line=%d scroll=%d "
           "scroll_x=%d full=%d bands=%d force=%d\n",
           b->w, b->h, h->ink_pixels, h->buffer_ink_pixels, h->vis_rows,
           h->vis_cols, h->cursor_x, h->cursor_y, h->scroll_top,
           h->scroll_left, h->frame_full, h->frame_dirty_n,
           force_damage ? 1 : 0);
  }
  if (!commit) {
    /* Test-only fast script step: canvas pixels were already rendered (and
     * copied to both idle shm buffers by render_buffer), logs are identical;
     * skip compositor attach/commit and frame-callback pacing. */
    h->redraw_needed = 0;
    h->present_force_damage = 0;
    return 0;
  }
  wl_surface_set_buffer_scale(h->surface, (int32_t)h->scale);
  wl_surface_attach(h->surface, b->buffer, 0, 0);
  if (h->compositor_version >= 4) {
    if (damage_full)
      wl_surface_damage_buffer(h->surface, 0, 0, b->w, b->h);
    else {
      int bi;

      for (bi = 0; bi < h->frame_dirty_n; bi++)
        wl_surface_damage_buffer(h->surface, 0, h->frame_band_y0[bi], b->w,
                                 h->frame_band_y1[bi] -
                                     h->frame_band_y0[bi]);
    }
  }
  else
    wl_surface_damage(h->surface, 0, 0, h->width, h->height);
  {
    int busy_buffers = (h->buffers[0].busy ? 1 : 0) +
                       (h->buffers[1].busy ? 1 : 0);

    fc = host_frame_cb_alloc(h);
    host_latency_note_pipeline(h, h->frame_pending, busy_buffers,
                               h->frame_catchup_full,
                               h->frame_catchup_bands,
                               h->frame_catchup_rows, damage_full,
                               damage_rows, parity_pixels, parity_rows);
  }
  wl_surface_commit(h->surface);
  {
    int frame_seq = host_latency_frame_commit(h);

    if (fc)
      fc->frame_seq = frame_seq;
  }
  b->busy = 1;
  /* Damage/rows changed since this buffer's previous attach are now attached;
   * start accumulating fresh pending bands for its next turn. */
  b->pending_full = 0;
  b->pending_n = 0;
  b->missed_full = 0;
  b->missed_n = 0;
  host_latency_after_present(h);
  if (h->scroll_async_mode) {
    if (h->scroll_async_requests > 0 || h->scroll_async_batches > 0)
      h->scroll_async_frames++;
    h->scroll_async_frame_sent = 0;
  }
  h->redraw_needed = 0;
  h->present_force_damage = 0;
  if (!first)
    h->first_expose_pending = 0;
  if (wl_display_flush(h->display) < 0) {
    fprintf(stderr, "host: wl_display_flush failed: %s\n", strerror(errno));
    return -1;
  }
  if (first) {
    h->mapped = 1;
    h->first_expose_pending = 1;
    printf("info present_commit first=1 mapped=1 buffer=%dx%d "
           "damage_full=%d frame_pending=%d flush=ok\n",
           b->w, b->h, damage_full ? 1 : 0, h->frame_pending);
    fflush(stdout);
  }
  host_latency_frame_present(h);
  if (first)
    mark(&h->tm, "present_submit");
  if (first) {
    if (wl_display_roundtrip(h->display) < 0) {
      fprintf(stderr, "host: wl_display_roundtrip failed on first present\n");
      return -1;
    }
    printf("info present_roundtrip first=1 mapped=1 roundtrip=ok\n");
    fflush(stdout);
    mark(&h->tm, "first_present");
  }
  if (dump_ppm && h->opt.ppm_path) {
    if (write_ppm(b, h->opt.ppm_path) != 0)
      return -1;
    printf("info ppm=%s\n", h->opt.ppm_path);
    fflush(stdout);
    if (first)
      mark(&h->tm, "ppm_dump");
  }
  return 0;
}


int present_frame(Host *h, int first, int dump_ppm) {
  return present_frame_impl(h, first, dump_ppm, 1);
}


int present_step_fast(Host *h) {
  return present_frame_impl(h, 0, 0, 0);
}


int present_sync(Host *h, int first, int dump_ppm) {
  double deadline;

  if (present_frame(h, first, dump_ppm) != 0)
    return -1;
  deadline = now_ms() + 1000.0;
  while (h->frame_pending) {
    int r;

    if (now_ms() >= deadline)
      break;
    r = host_dispatch(h, 20);
    if (r < 0)
      return -1;
    host_ts_poll_async(h);
  }
  if (host_ts_poll_async(h) && h->redraw_needed && h->mapped &&
      !h->frame_pending) {
    if (present_frame(h, 0, dump_ppm) != 0)
      return -1;
  }
  if (h->frame_pending) {
    printf("info warning=frame_wait_timeout\n");
    fflush(stdout);
    host_frame_cbs_cancel(h, 0);
  }
  return 0;
}


int handle_scenario_event(void *ctx, const SliceEvent *ev,
                                 const SxNode *node, int seq,
                                 SliceResult *res) {
  Host *h = ctx;
  int ok;

  (void)node;
  h->scenario_events++;
  ok = slice_apply(h->core, ev, res);
  if (!ok) {
    printf("info scenario event=%d ok=0 error=\"%s\"\n", seq, res->error);
    fflush(stdout);
    return 0;
  }
  update_scroll(h);
  printf("info scenario event=%d command=\"%s\" point=%zu echo=\"%s\" "
         "prompt_active=%d\n",
         seq, res->command, slice_point(h->core), slice_echo(h->core),
         slice_prompt_active(h->core));
  fflush(stdout);
  if (present_sync(h, 0, 0) != 0) {
    snprintf(res->error, sizeof(res->error),
             "host present failed for event %d", seq);
    res->ok = 0;
    return 0;
  }
  printf("info scenario_frame event=%d buffer_ink_pixels=%ld "
         "buffer_ink_bbox=%d,%d..%d,%d ink_pixels=%ld cursor_col=%d "
         "cursor_line=%d scroll=%d scroll_x=%d\n",
         seq, h->buffer_ink_pixels, h->buffer_ink_min_x, h->buffer_ink_min_y,
         h->buffer_ink_max_x, h->buffer_ink_max_y, h->ink_pixels, h->cursor_x,
         h->cursor_y, h->scroll_top, h->scroll_left);
  fflush(stdout);
  return 1;
}
