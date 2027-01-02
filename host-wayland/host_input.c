/* Keyboard/xkb tokens, key event repeat, pointer/touch/axis and interactive scroll coalescing.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* File-local forward declarations. */
static void host_scroll_async_queue(Host *h, const char *pane_id,
                                    int dy, int dx);
static int host_scroll_async_dispatch(Host *h);
static int host_cursor_desired_kind(Host *h);
static int host_scrollbar_hit_at(Host *h, int bx, int by);
static int host_hscroll_key(Host *h, const char *seq);
static int host_hscroll_to_pane(Host *h, const ServicePane *p, int x,
                                const char *source, const char *action);
static int host_hscroll_by_pane(Host *h, const ServicePane *p, int delta,
                                const char *source, const char *action);
static void build_status(Host *h, char *out, size_t cap, int log_safe);
static void host_pointer_press_impl(Host *h, uint32_t serial, int click_type,
                                    int shift);
static void host_pointer_drag_move(Host *h, uint32_t serial,
                                   const char *source);
static void host_window_move_cancel(Host *h, const char *reason);
static void host_window_move_reset(Host *h);



static const char *axis_source_name(uint32_t source) {
  switch (source) {
  case WL_POINTER_AXIS_SOURCE_WHEEL:
    return "wheel";
  case WL_POINTER_AXIS_SOURCE_FINGER:
    return "finger";
  case WL_POINTER_AXIS_SOURCE_CONTINUOUS:
    return "continuous";
  case WL_POINTER_AXIS_SOURCE_WHEEL_TILT:
    return "wheel_tilt";
  default:
    return "unknown";
  }
}


static const char *axis_name(uint32_t axis) {
  if (axis == WL_POINTER_AXIS_VERTICAL_SCROLL)
    return "vertical";
  if (axis == WL_POINTER_AXIS_HORIZONTAL_SCROLL)
    return "horizontal";
  return "other";
}


int axis_parse_name(const char *name, uint32_t *out) {
  if (!name || !out)
    return -1;
  if (strcasecmp(name, "vertical") == 0 || strcmp(name, "0") == 0 ||
      strcasecmp(name, "v") == 0) {
    *out = WL_POINTER_AXIS_VERTICAL_SCROLL;
    return 0;
  }
  if (strcasecmp(name, "horizontal") == 0 || strcmp(name, "1") == 0 ||
      strcasecmp(name, "h") == 0) {
    *out = WL_POINTER_AXIS_HORIZONTAL_SCROLL;
    return 0;
  }
  return -1;
}


static int axis_clamp_steps(int steps) {
  if (steps > AXIS_MAX_EVENT_STEPS)
    return AXIS_MAX_EVENT_STEPS;
  if (steps < -AXIS_MAX_EVENT_STEPS)
    return -AXIS_MAX_EVENT_STEPS;
  return steps;
}


int axis_is_touchpad(uint32_t source) {
  return source == WL_POINTER_AXIS_SOURCE_FINGER ||
         source == WL_POINTER_AXIS_SOURCE_CONTINUOUS;
}


int axis_wheel_notch_scale(uint32_t source) {
  if (source == WL_POINTER_AXIS_SOURCE_WHEEL ||
      source == WL_POINTER_AXIS_SOURCE_WHEEL_TILT)
    return AXIS_WHEEL_LINES_PER_NOTCH;
  return 1;
}


static int host_axis_ctrl_active(Host *h) {
  if (!h)
    return 0;
  if (h->axis_ctrl_override)
    return 1;
  if (!h->xkb_state)
    return 0;
  return xkb_state_mod_name_is_active(h->xkb_state, XKB_MOD_NAME_CTRL,
                                      XKB_STATE_MODS_EFFECTIVE) > 0 ||
         xkb_state_mod_name_is_active(h->xkb_state, "Ctrl",
                                      XKB_STATE_MODS_EFFECTIVE) > 0;
}


/* Horizontal scrolling also accepts Shift+vertical wheel/touchpad movement.
 * Scripts can force the same path deterministically via axis_shift_override. */
static uint32_t host_axis_effective(Host *h, uint32_t axis) {
  int shift = 0;

  if (!h)
    return axis;
  if (axis != WL_POINTER_AXIS_VERTICAL_SCROLL)
    return axis;
  shift = h->axis_shift_override ? 1 : 0;
  if (!shift && h->xkb_state)
    shift = xkb_state_mod_name_is_active(h->xkb_state, XKB_MOD_NAME_SHIFT,
                                         XKB_STATE_MODS_EFFECTIVE) > 0;
  return shift ? WL_POINTER_AXIS_HORIZONTAL_SCROLL : axis;
}


static const ServicePane *host_service_pane_by_id(const ServiceView *v,
                                                  const char *pane_id) {
  int i;

  if (!v || !pane_id || !pane_id[0])
    return NULL;
  for (i = 0; i < v->n_panes; i++) {
    if (v->panes[i].id && strcmp(v->panes[i].id, pane_id) == 0)
      return &v->panes[i];
  }
  return NULL;
}


/* Pane cell-rectangle hit test shared by scroll targeting and middle paste. */
static const ServicePane *host_pane_at_xy(Host *h, double lx, double ly) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int cell_col;
  int cell_row;
  int i;

  if (!h || !h->svc || !h->line_h || h->cell_w <= 0.0)
    return NULL;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return NULL;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (by < h->content_top || by >= h->status_top)
    return NULL;
  cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
  cell_row = (by - h->content_top) / h->line_h;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *q = &v->panes[i];

    if (cell_col >= q->x && cell_col < q->x + q->cols &&
        cell_row >= q->y && cell_row < q->y + q->rows)
      return q;
  }
  return NULL;
}


/* Resolve the pane a pointer-driven scroll should move. A latched fling keeps
 * its starting pane; a live pointer uses the pane under the pointer (and
 * blocks scrolling when the pointer is over chrome); script/headless input
 * with no pointer keeps the legacy active-pane fallback. */
static const ServicePane *host_scroll_pane_target(Host *h, int *explicit_out,
                                                  int *blocked_out) {
  const ServiceView *v;
  const ServicePane *p = NULL;

  if (explicit_out)
    *explicit_out = 0;
  if (blocked_out)
    *blocked_out = 0;
  if (!h || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return NULL;
  if (h->axis_fling_active && h->axis_fling_pane[0]) {
    p = host_service_pane_by_id(v, h->axis_fling_pane);
    if (p && explicit_out)
      *explicit_out = 1;
  }
  if (!p && h->pointer_in) {
    p = host_pane_at_xy(h, h->pointer_x, h->pointer_y);
    if (p) {
      if (explicit_out)
        *explicit_out = 1;
    }
    else {
      if (blocked_out)
        *blocked_out = 1;
      return NULL;
    }
  }
  if (!p)
    p = service_active_pane(v);
  return p;
}


static void axis_fling_stop(Host *h, const char *reason) {
  if (!h || !h->axis_fling_active)
    return;
  printf("info pointer axis_fling start=0 velocity=0.000 reason=%s "
         "total=%.3f ticks=%d\n",
         reason ? reason : "stop", h->axis_fling_total, h->axis_fling_ticks);
  fflush(stdout);
  h->axis_fling_active = 0;
  h->axis_fling_velocity = 0.0;
  h->axis_fling_accum = 0.0;
  h->axis_fling_time_ms = 0.0;
  h->axis_motion_pending = 0;
  h->axis_fling_pane[0] = '\0';
}


void axis_velocity_reset(Host *h) {
  h->axis_vel_y = 0.0;
  h->axis_have_event_time = 0;
  h->axis_last_event_ms = 0.0;
}


void host_axis_abort_motion(Host *h, const char *reason) {
  if (!h)
    return;
  if (h->axis_fling_active)
    axis_fling_stop(h, reason);
  h->axis_motion_pending = 0;
  h->axis_fling_pane[0] = '\0';
  axis_velocity_reset(h);
  h->axis_last_vertical_touchpad = 0;
}


static void axis_velocity_update(Host *h, double event_ms, double delta_lines) {
  double dt;
  double inst;

  if (!h || !isfinite(event_ms) || !isfinite(delta_lines))
    return;
  if (!h->axis_have_event_time) {
    h->axis_have_event_time = 1;
    h->axis_last_event_ms = event_ms;
    return;
  }
  dt = event_ms - h->axis_last_event_ms;
  if (!isfinite(dt) || dt < 0.0 || dt > AXIS_GESTURE_GAP_MS) {
    h->axis_last_event_ms = event_ms;
    h->axis_vel_y = 0.0;
    return;
  }
  if (dt <= 0.0)
    return;
  inst = delta_lines * 1000.0 / dt;
  if (inst > AXIS_FLING_MAX_VELOCITY)
    inst = AXIS_FLING_MAX_VELOCITY;
  if (inst < -AXIS_FLING_MAX_VELOCITY)
    inst = -AXIS_FLING_MAX_VELOCITY;
  if (h->axis_vel_y == 0.0 || (h->axis_vel_y > 0.0) != (inst > 0.0))
    h->axis_vel_y = inst;
  else
    h->axis_vel_y = 0.5 * h->axis_vel_y + 0.5 * inst;
  h->axis_last_event_ms = event_ms;
}


void host_axis_fling_start(Host *h, double velocity,
                                  const char *trigger) {
  double now;

  if (!h || h->axis_fling_active || !isfinite(velocity))
    return;
  if (fabs(velocity) < AXIS_FLING_START_VELOCITY)
    return;
  {
    double max_v = h->axis_live_touchpad ? AXIS_FLING_MAX_VELOCITY * 3.0
                                         : AXIS_FLING_MAX_VELOCITY;

    if (velocity > max_v)
      velocity = max_v;
    if (velocity < -max_v)
      velocity = -max_v;
  }
  now = now_ms();
  h->axis_fling_active = 1;
  h->axis_fling_velocity = velocity;
  h->axis_fling_accum = 0.0;
  h->axis_fling_total = 0.0;
  h->axis_fling_time_ms = 0.0;
  h->axis_fling_ticks = 0;
  h->axis_fling_next_ms =
      now + (h->scroll_async_mode ? AXIS_FLING_INTERACTIVE_TICK_MS
                                  : AXIS_FLING_TICK_MS);
  h->axis_fling_last_ms = now;
  h->axis_motion_pending = 0;
  h->axis_fling_pane[0] = '\0';
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = NULL;

    if (v && v->n_panes > 0) {
      if (h->pointer_in)
        p = host_pane_at_xy(h, h->pointer_x, h->pointer_y);
      if (!p)
        p = service_active_pane(v);
      if (p && p->id)
        snprintf(h->axis_fling_pane, sizeof(h->axis_fling_pane), "%s",
                 p->id);
    }
  }
  printf("info pointer axis_fling start=1 velocity=%.3f trigger=%s "
         "axis=vertical\n",
         velocity, trigger ? trigger : "stop");
  fflush(stdout);
}


static int axis_scroll_at_bound(Host *h, int direction) {
  int lines = 0;
  int rows;
  int max_scroll;

  if (!h || direction == 0)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p;

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      if (h->axis_fling_active && h->axis_fling_pane[0])
        p = host_service_pane_by_id(v, h->axis_fling_pane);
      else if (h->pointer_in)
        p = host_pane_at_xy(h, h->pointer_x, h->pointer_y);
      else
        p = service_active_pane(v);
      if (!p && h->pointer_in)
        return 1;
    }
    else
      p = service_active_pane(v);
    if (v->n_panes > 0) {
      const ServiceViewEntry *e;

      if (!p)
        return 0;
      e = p->view ? service_view_find_entry(v, p->view) : NULL;
      lines = host_code_row_count(e);
      rows = host_pane_content_rows(h, p);
      if (e && host_entry_is_processes(e))
        rows = host_processes_table_rows(&e->processes, rows);
      if (lines <= 0 || rows <= 0)
        return 0;
      max_scroll = lines > rows ? lines - rows : 0;
      if (direction > 0 && p->first_line >= max_scroll)
        return 1;
      if (direction < 0 && p->first_line <= 0)
        return 1;
      return 0;
    }
    if (h->windowed_on) {
      const ServiceViewEntry *ae = service_active_entry(v);

      lines = ae ? service_entry_line_count(ae) : 1;
    }
    else
      lines = v->has_buffer && v->buffer_text
                  ? count_lines(v->buffer_text, strlen(v->buffer_text)) : 1;
    {
      int local_rows = host_local_content_rows(h);

      max_scroll = lines > local_rows ? lines - local_rows : 0;
    }
    if (direction > 0 && h->scroll_top >= max_scroll)
      return 1;
    if (direction < 0 && h->scroll_top <= 0)
      return 1;
    return 0;
  }
  if (!h->core)
    return 0;
  if (slice_current_index(h->core) >= 0)
    lines = count_lines(slice_current_text(h->core),
                        strlen(slice_current_text(h->core)));
  else
    lines = 1;
  max_scroll = lines > h->vis_rows ? lines - h->vis_rows : 0;
  if (direction > 0 && h->scroll_top >= max_scroll)
    return 1;
  if (direction < 0 && h->scroll_top <= 0)
    return 1;
  return 0;
}


void host_axis_source(Host *h, uint32_t source) {
  if (!h)
    return;
  if (h->axis_fling_active) {
    axis_fling_stop(h, "new_input");
    axis_velocity_reset(h);
    h->axis_last_vertical_touchpad = 0;
  }
  if (!axis_is_touchpad(source)) {
    h->axis_motion_pending = 0;
    h->axis_live_touchpad = 0;
    axis_velocity_reset(h);
    h->axis_last_vertical_touchpad = 0;
  }
  h->axis_source = source;
  printf("pointer axis_source source=%u name=%s\n", source,
         axis_source_name(source));
  fflush(stdout);
}


static void host_axis_stop_impl(Host *h, uint32_t time, double stop_host_ms,
                                uint32_t axis) {
  uint32_t eff;

  if (!h)
    return;
  eff = host_axis_effective(h, axis);
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL)
    h->axis_discrete_y = 0;
  else if (eff == WL_POINTER_AXIS_HORIZONTAL_SCROLL)
    h->axis_discrete_x = 0;
  printf("pointer axis_stop time=%u axis=%u name=%s\n", time, axis,
         axis_name(eff));
  fflush(stdout);
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL) {
    double age = stop_host_ms - h->axis_last_motion_ms;

    if (!h->axis_fling_active && h->axis_last_vertical_touchpad &&
        axis_is_touchpad(h->axis_source) && isfinite(age) && age >= 0.0 &&
        age <= AXIS_FLING_RECENT_MS &&
        fabs(h->axis_vel_y) >= AXIS_FLING_START_VELOCITY)
      host_axis_fling_start(h, h->axis_vel_y, "stop");
    h->axis_motion_pending = 0;
    axis_velocity_reset(h);
    h->axis_last_vertical_touchpad = 0;
  }
}


static void host_axis_stop(Host *h, uint32_t time, uint32_t axis) {
  host_axis_stop_impl(h, time, now_ms(), axis);
}


void host_axis_stop_script(Host *h, uint32_t axis, int has_time,
                                  double time_ms) {
  uint32_t raw = 0;

  if (!h)
    return;
  if (has_time && isfinite(time_ms)) {
    if (time_ms < 0.0)
      time_ms = 0.0;
    h->axis_script_time_ms = time_ms;
    raw = (uint32_t)time_ms;
  }
  host_axis_stop_impl(h, raw, h->axis_script_time_ms, axis);
}


void host_axis_discrete(Host *h, uint32_t axis, int32_t discrete) {
  int v;
  uint32_t eff;

  if (!h)
    return;
  host_axis_abort_motion(h, "new_axis");
  eff = host_axis_effective(h, axis);
  v = axis_clamp_steps((int)discrete);
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL)
    h->axis_discrete_y = v;
  else if (eff == WL_POINTER_AXIS_HORIZONTAL_SCROLL)
    h->axis_discrete_x = v;
  printf("pointer axis_discrete axis=%u name=%s discrete=%d clamped=%d\n",
         axis, axis_name(eff), discrete, v);
  fflush(stdout);
}


void host_axis_value120(Host *h, uint32_t axis, int32_t value120) {
  double lines;
  uint32_t eff;

  if (!h || value120 == 0)
    return;
  host_axis_abort_motion(h, "new_axis");
  eff = host_axis_effective(h, axis);
  if (value120 > 1200)
    value120 = 1200;
  if (value120 < -1200)
    value120 = -1200;
  lines = (double)value120 / 120.0;
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL) {
    h->axis_accum_y += lines;
    h->axis_value120_pending_y = 1;
  }
  else if (eff == WL_POINTER_AXIS_HORIZONTAL_SCROLL) {
    h->axis_accum_x += lines;
    h->axis_value120_pending_x = 1;
  }
  printf("pointer axis_value120 axis=%u name=%s value120=%d accum=%.2f\n",
         axis, axis_name(eff), value120,
         eff == WL_POINTER_AXIS_VERTICAL_SCROLL ? h->axis_accum_y
                                                : h->axis_accum_x);
  fflush(stdout);
}


static void host_pointer_axis_event_impl(Host *h, uint32_t time_raw,
                                         double event_ms, double host_ms,
                                         uint32_t axis, wl_fixed_t value,
                                         int live_input) {
  double v = wl_fixed_to_double(value);
  double *accum;
  int *discrete;
  int *value120_pending;
  int steps = 0;
  int touchpad;
  int used_axis_value = 0;
  double delta_lines = 0.0;
  uint32_t eff;
  int ctrl_zoom;

  if (!h)
    return;
  if (axis != WL_POINTER_AXIS_VERTICAL_SCROLL &&
      axis != WL_POINTER_AXIS_HORIZONTAL_SCROLL) {
    printf("pointer axis time=%u axis=%u name=%s value=%.2f ignored=1\n",
           time_raw, axis, axis_name(axis), v);
    fflush(stdout);
    return;
  }
  if (!isfinite(v))
    return;
  if (live_input && axis_is_touchpad(h->axis_source) &&
      axis == WL_POINTER_AXIS_VERTICAL_SCROLL) {
    double speed = fabs(h->axis_vel_y);
    double gain = 1.0 + speed / 150.0;

    if (gain > 2.5)
      gain = 2.5;
    if (gain > 1.0)
      v *= gain;
  }
  h->axis_live_touchpad = live_input && axis_is_touchpad(h->axis_source);
  if (host_context_menu_active(h)) {
    double lines = v / AXIS_STEP_UNITS;

    if (lines == 0.0 && v != 0.0)
      lines = v > 0.0 ? 1.0 : -1.0;
    (void)host_context_menu_pointer_axis(
        h, axis == WL_POINTER_AXIS_HORIZONTAL_SCROLL ? lines : 0.0,
        axis == WL_POINTER_AXIS_VERTICAL_SCROLL ? lines : 0.0, "pointer");
    fflush(stdout);
    return;
  }
  if (host_visual_active(h))
    host_visual_clear(h, "scroll");
  ctrl_zoom = axis == WL_POINTER_AXIS_VERTICAL_SCROLL &&
              host_axis_ctrl_active(h);
  eff = ctrl_zoom ? axis : host_axis_effective(h, axis);
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL) {
    accum = &h->axis_accum_y;
    discrete = &h->axis_discrete_y;
    value120_pending = &h->axis_value120_pending_y;
  }
  else {
    accum = &h->axis_accum_x;
    discrete = &h->axis_discrete_x;
    value120_pending = &h->axis_value120_pending_x;
  }
  if (eff != axis)
    printf("pointer axis time=%u axis=%u name=%s value=%.2f source=%s "
           "effective=%s\n",
           time_raw, axis, axis_name(axis), v,
           axis_source_name(h->axis_source), axis_name(eff));
  else
    printf("pointer axis time=%u axis=%u name=%s value=%.2f source=%s\n",
           time_raw, axis, axis_name(axis), v,
           axis_source_name(h->axis_source));
  fflush(stdout);
  touchpad = axis_is_touchpad(h->axis_source);
  if (h->axis_fling_active) {
    axis_fling_stop(h, "new_axis");
    axis_velocity_reset(h);
    h->axis_last_vertical_touchpad = 0;
  }
  if (!touchpad) {
    h->axis_motion_pending = 0;
    axis_velocity_reset(h);
    h->axis_last_vertical_touchpad = 0;
  }
  if (*value120_pending) {
    *value120_pending = 0;
    steps = (int)(*accum);
    *accum -= (double)steps;
    if (steps > AXIS_MAX_EVENT_STEPS || steps < -AXIS_MAX_EVENT_STEPS) {
      steps = axis_clamp_steps(steps);
      *accum = 0.0;
    }
  }
  else if (*discrete != 0) {
    steps = axis_clamp_steps(*discrete);
    *discrete = 0;
  }
  else if (touchpad) {
    if (v > AXIS_TOUCHPAD_MAX_EVENT_UNITS)
      v = AXIS_TOUCHPAD_MAX_EVENT_UNITS;
    if (v < -AXIS_TOUCHPAD_MAX_EVENT_UNITS)
      v = -AXIS_TOUCHPAD_MAX_EVENT_UNITS;
    delta_lines = v / AXIS_TOUCHPAD_UNITS_PER_LINE;
    *accum += delta_lines;
    steps = (int)(*accum);
    *accum -= (double)steps;
    if (steps > AXIS_TOUCHPAD_MAX_EVENT_STEPS ||
        steps < -AXIS_TOUCHPAD_MAX_EVENT_STEPS) {
      if (steps > 0)
        steps = AXIS_TOUCHPAD_MAX_EVENT_STEPS;
      else
        steps = -AXIS_TOUCHPAD_MAX_EVENT_STEPS;
      *accum = 0.0;
    }
    used_axis_value = 1;
  }
  else {
    if (v > AXIS_STEP_UNITS * (double)AXIS_MAX_EVENT_STEPS)
      v = AXIS_STEP_UNITS * (double)AXIS_MAX_EVENT_STEPS;
    if (v < -AXIS_STEP_UNITS * (double)AXIS_MAX_EVENT_STEPS)
      v = -AXIS_STEP_UNITS * (double)AXIS_MAX_EVENT_STEPS;
    delta_lines = v / AXIS_STEP_UNITS;
    *accum += delta_lines;
    steps = (int)(*accum);
    *accum -= (double)steps;
    if (steps > AXIS_MAX_EVENT_STEPS || steps < -AXIS_MAX_EVENT_STEPS) {
      steps = axis_clamp_steps(steps);
      *accum = 0.0;
    }
    if (steps == 0 && (h->axis_source == WL_POINTER_AXIS_SOURCE_WHEEL ||
                       h->axis_source == WL_POINTER_AXIS_SOURCE_WHEEL_TILT) &&
        fabs(v) >= 1.0) {
      steps = v > 0.0 ? 1 : -1;
      *accum = 0.0;
    }
    used_axis_value = 1;
  }
  if (ctrl_zoom) {
    h->axis_motion_pending = 0;
    h->axis_last_vertical_touchpad = 0;
    axis_velocity_reset(h);
    if (steps != 0) {
      int next = h->axis_pending_zoom + steps;

      if (next > AXIS_MAX_BURST_STEPS)
        next = AXIS_MAX_BURST_STEPS;
      if (next < -AXIS_MAX_BURST_STEPS)
        next = -AXIS_MAX_BURST_STEPS;
      h->axis_pending_zoom = next;
    }
    return;
  }
  /* Wheel/wheel_tilt notches move several lines each; touchpad, fling and
   * Ctrl+wheel zoom keep their existing one-step mapping. */
  if (steps != 0) {
    int scale = axis_wheel_notch_scale(h->axis_source);

    if (scale > 1) {
      if (steps > 0)
        steps = steps * scale > AXIS_MAX_BURST_STEPS
                    ? AXIS_MAX_BURST_STEPS
                    : steps * scale;
      else
        steps = steps * scale < -AXIS_MAX_BURST_STEPS
                    ? -AXIS_MAX_BURST_STEPS
                    : steps * scale;
    }
  }
  if (eff == WL_POINTER_AXIS_VERTICAL_SCROLL) {
    if (steps != 0) {
      h->axis_pending_dy += steps;
      if (h->axis_pending_dy > AXIS_MAX_BURST_STEPS)
        h->axis_pending_dy = AXIS_MAX_BURST_STEPS;
      if (h->axis_pending_dy < -AXIS_MAX_BURST_STEPS)
        h->axis_pending_dy = -AXIS_MAX_BURST_STEPS;
    }
    if (touchpad && used_axis_value && delta_lines != 0.0) {
      axis_velocity_update(h, event_ms, delta_lines);
      h->axis_last_motion_ms = host_ms;
      h->axis_last_vertical_touchpad = 1;
      if (fabs(h->axis_vel_y) >= AXIS_FLING_START_VELOCITY)
        h->axis_motion_pending = 1;
      else
        h->axis_motion_pending = 0;
    }
    else if (!touchpad) {
      h->axis_last_vertical_touchpad = 0;
      h->axis_motion_pending = 0;
    }
  }
  else {
    if (steps != 0) {
      h->axis_pending_dx += steps;
      if (h->axis_pending_dx > AXIS_MAX_BURST_STEPS)
        h->axis_pending_dx = AXIS_MAX_BURST_STEPS;
      if (h->axis_pending_dx < -AXIS_MAX_BURST_STEPS)
        h->axis_pending_dx = -AXIS_MAX_BURST_STEPS;
    }
  }
}


static void host_pointer_axis_event(Host *h, uint32_t time, uint32_t axis,
                                    wl_fixed_t value) {
  double now = now_ms();
  double ems = time != 0 ? (double)time : now;

  host_pointer_axis_event_impl(h, time, ems, now, axis, value, 1);
}


void host_pointer_axis_event_script(Host *h, double vtime,
                                           uint32_t time_raw, uint32_t axis,
                                           wl_fixed_t value) {
  host_pointer_axis_event_impl(h, time_raw, vtime, vtime, axis, value, 0);
}


/* ---------- interactive scroll coalescing / async pipeline ---------- */

int host_scroll_async_active(const Host *h) {
  return h && h->scroll_async_mode && h->svc;
}


static int axis_add_clamp(int base, int delta) {
  int v = base + delta;

  if (v > AXIS_MAX_BURST_STEPS)
    return AXIS_MAX_BURST_STEPS;
  if (v < -AXIS_MAX_BURST_STEPS)
    return -AXIS_MAX_BURST_STEPS;
  return v;
}


static void host_scroll_async_queue(Host *h, const char *pane_id, int dy,
                                    int dx) {
  if (!h || (dy == 0 && dx == 0))
    return;
  if ((h->scroll_async_pending_dy != 0 ||
       h->scroll_async_pending_dx != 0) &&
      h->scroll_async_pending_pane[0] && pane_id && pane_id[0] &&
      strcmp(h->scroll_async_pending_pane, pane_id) != 0) {
    (void)host_scroll_async_drain(h);
  }
  if (h->scroll_async_pending_dy == 0 &&
      h->scroll_async_pending_dx == 0) {
    if (pane_id && pane_id[0])
      snprintf(h->scroll_async_pending_pane,
               sizeof(h->scroll_async_pending_pane), "%s", pane_id);
    else
      h->scroll_async_pending_pane[0] = '\0';
  }
  else if (!h->scroll_async_pending_pane[0] && pane_id && pane_id[0]) {
    snprintf(h->scroll_async_pending_pane,
             sizeof(h->scroll_async_pending_pane), "%s", pane_id);
  }
  h->scroll_async_pending_dy =
      axis_add_clamp(h->scroll_async_pending_dy, dy);
  h->scroll_async_pending_dx =
      axis_add_clamp(h->scroll_async_pending_dx, dx);
  h->scroll_async_batches++;
}


int host_scroll_async_enqueue(Host *h, const char *pane_id, int dy, int dx) {
  if (!host_scroll_async_active(h))
    return 0;
  if (dy == 0 && dx == 0)
    return 0;
  host_scroll_async_queue(h, pane_id, dy, dx);
  return 1;
}


static int host_scroll_async_dispatch(Host *h) {
  const ServiceView *v;
  const ServicePane *p;
  char pane_esc[128];
  char fields[256];
  char line[16384];
  int dy;
  int dx;
  int id;
  int n;
  int batches;

  if (!host_scroll_async_active(h) || h->scroll_inflight)
    return 0;
  if (host_input_inflight(h))
    return 0;
  if (h->scroll_async_pending_dy == 0 && h->scroll_async_pending_dx == 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  p = h->scroll_async_pending_pane[0]
          ? host_service_pane_by_id(v, h->scroll_async_pending_pane)
          : NULL;
  if (!p)
    p = service_active_pane(v);
  if (!p || !p->id || !p->id[0])
    return 0;
  dy = h->scroll_async_pending_dy;
  dx = h->scroll_async_pending_dx;
  h->scroll_async_pending_dy = 0;
  h->scroll_async_pending_dx = 0;
  h->scroll_async_pending_pane[0] = '\0';
  if (dy == 0 && dx == 0)
    return 0;
  if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0) {
    host_scroll_async_queue(h, p->id, dy, dx);
    return 0;
  }
  if (dx != 0 && dy != 0)
    snprintf(fields, sizeof(fields),
             "\"pane\":\"%s\",\"dx\":%d,\"dy\":%d", pane_esc, dx, dy);
  else if (dx != 0)
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"dx\":%d",
             pane_esc, dx);
  else
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"dy\":%d",
             pane_esc, dy);
  id = service_client_next_id(h->svc);
  n = snprintf(line, sizeof(line),
               "{\"v\":1,\"id\":\"w%d\",\"op\":\"view-scroll\",%s,"
               "\"source\":\"window\",\"actor\":\"window\"}",
               id, fields);
  if (n < 0 || (size_t)n >= sizeof(line)) {
    host_scroll_async_queue(h, p->id, dy, dx);
    return -1;
  }
  if (service_client_send_request(h->svc, line) != 0) {
    fprintf(stderr, "host: cannot send service request view-scroll\n");
    host_scroll_async_queue(h, p->id, dy, dx);
    return -1;
  }
  printf("info window_request id=w%d op=view-scroll base_seq=-1 fields=%.220s\n",
         id, fields);
  batches = h->scroll_async_batches - h->scroll_async_batches_sent;
  if (batches < 1)
    batches = 1;
  h->scroll_async_batches_sent = h->scroll_async_batches;
  h->scroll_inflight = 1;
  h->scroll_inflight_id = id;
  snprintf(h->scroll_inflight_pane, sizeof(h->scroll_inflight_pane), "%s",
           p->id);
  h->scroll_inflight_dy = dy;
  h->scroll_inflight_dx = dx;
  h->scroll_inflight_batches = batches;
  h->scroll_inflight_start_ms = now_ms();
  h->scroll_async_frame_sent = 1;
  h->scroll_async_requests++;
  printf("info host_scroll_async action=send id=w%d dy=%d dx=%d "
         "coalesced=%d inflight=1\n",
         id, dy, dx, batches > 1 ? batches - 1 : 0);
  fflush(stdout);
  return 1;
}


/* One nonblocking scroll request per presented frame, dispatched early
 * (even while the compositor still holds the previous frame) so the service
 * response is ready for the next frame callback. Further touchpad/wheel/fling
 * flushes coalesce into the pending delta until the next frame is presented. */
int host_scroll_async_pump(Host *h) {
  if (!host_scroll_async_active(h) || h->scroll_inflight)
    return 0;
  if (h->scroll_async_frame_sent)
    return 0;
  if (h->scroll_async_pending_dy == 0 && h->scroll_async_pending_dx == 0)
    return 0;
  return host_scroll_async_dispatch(h);
}


/* True when queued scroll work can dispatch without waiting for an unrelated
 * event-loop wakeup. Keeps the exit/event-loop timeout from sleeping through
 * ready pending deltas while still returning 0 when the frame gate or
 * in-flight request (or input pipeline) must wait for a reply/frame. */
int host_scroll_async_wake_needed(const Host *h) {
  const ServiceView *v;
  const ServicePane *p;

  if (!host_scroll_async_active(h) || h->scroll_inflight ||
      h->scroll_async_frame_sent || host_input_inflight(h))
    return 0;
  if (h->scroll_async_pending_dy == 0 && h->scroll_async_pending_dx == 0 &&
      h->axis_pending_dy == 0 && h->axis_pending_dx == 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  p = service_active_pane(v);
  return p && p->id && p->id[0] ? 1 : 0;
}


int host_scroll_async_complete(Host *h) {
  const char *rid;
  char expect[32];
  int ok;
  const char *code;
  double wait_ms;
  int dy;
  int dx;

  if (!h || !h->scroll_inflight)
    return 0;
  if (!h->svc) {
    h->scroll_inflight = 0;
    return 0;
  }
  if (service_client_outstanding_sync(h->svc) > 0)
    return 0;
  snprintf(expect, sizeof(expect), "w%d", h->scroll_inflight_id);
  rid = service_client_last_response_id(h->svc);
  if (rid && strcmp(rid, expect) != 0)
    return 0;
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  wait_ms = now_ms() - h->scroll_inflight_start_ms;
  if (!isfinite(wait_ms) || wait_ms < 0.0)
    wait_ms = 0.0;
  dy = h->scroll_inflight_dy;
  dx = h->scroll_inflight_dx;
  h->scroll_async_completed++;
  h->scroll_async_wait_total_ms += wait_ms;
  if (wait_ms > h->scroll_async_wait_max_ms)
    h->scroll_async_wait_max_ms = wait_ms;
  if (ok == 0 && code && strcmp(code, "conflict") == 0) {
    h->scroll_async_conflicts++;
    if (!h->scroll_async_pending_pane[0] ||
        (h->scroll_inflight_pane[0] &&
         strcmp(h->scroll_async_pending_pane,
                h->scroll_inflight_pane) == 0)) {
      if (!h->scroll_async_pending_pane[0] &&
          h->scroll_inflight_pane[0])
        snprintf(h->scroll_async_pending_pane,
                 sizeof(h->scroll_async_pending_pane), "%s",
                 h->scroll_inflight_pane);
      h->scroll_async_pending_dy =
          axis_add_clamp(h->scroll_async_pending_dy, dy);
      h->scroll_async_pending_dx =
          axis_add_clamp(h->scroll_async_pending_dx, dx);
    }
  }
  printf("info host_scroll_async action=complete id=w%d ok=%d wait_ms=%.3f "
         "coalesced=%d dy=%d dx=%d inflight=0\n",
         h->scroll_inflight_id, ok, wait_ms,
         h->scroll_inflight_batches > 1 ? h->scroll_inflight_batches - 1 : 0,
         dy, dx);
  fflush(stdout);
  h->scroll_inflight = 0;
  h->scroll_inflight_id = 0;
  h->scroll_inflight_pane[0] = '\0';
  h->scroll_inflight_dy = 0;
  h->scroll_inflight_dx = 0;
  h->scroll_inflight_batches = 0;
  return 1;
}


/* Release the per-frame dispatch gate when a scroll reply needs no presented
 * frame (for example a boundary-clamped view-scroll whose visible hash is
 * unchanged). Without this, scroll_async_frame_sent would stay set until an
 * unrelated redraw and queued reverse/continuing deltas could never dispatch. */
void host_scroll_async_frame_release(Host *h, const char *reason) {
  if (!h || !h->scroll_async_frame_sent)
    return;
  h->scroll_async_frame_sent = 0;
  printf("info host_scroll_async action=frame_release reason=%s pending_dy=%d "
         "pending_dx=%d\n",
         reason ? reason : "unspecified", h->scroll_async_pending_dy,
         h->scroll_async_pending_dx);
  fflush(stdout);
}


/* A synchronous control operation (key/click/command/script) must serialize
 * against queued/in-flight async scroll work so its base_seq is current and
 * pending deltas are not lost or applied to the wrong pane. Rare during an
 * interactive fling; nonblocking on the normal path when nothing is queued. */
int host_scroll_async_drain(Host *h) {
  int guard = 0;

  if (!h || !h->svc)
    return 0;
  while (guard++ < 64) {
    int r;

    if (!h->scroll_inflight) {
      if (h->scroll_async_pending_dy == 0 &&
          h->scroll_async_pending_dx == 0)
        return 0;
      r = host_scroll_async_dispatch(h);
      if (r <= 0)
        return r < 0 ? -1 : 0;
    }
    r = service_client_wait_idle(h->svc, HOST_SERVICE_WAIT_MS);
    if (r == 1) {
      printf("info warning=service_wait_timeout timeout_ms=%d outstanding=%d "
             "closed=%d\n",
             HOST_SERVICE_WAIT_MS, service_client_outstanding(h->svc),
             service_client_closed(h->svc));
      fflush(stdout);
      return 1;
    }
    if (r < 0)
      return -1;
    if (host_pump_service(h, 0, 0) != 0)
      return -1;
    if (h->scroll_inflight) {
      if (service_client_outstanding_sync(h->svc) > 0)
        continue;
      return -1;
    }
  }
  return h->scroll_inflight ? 1 : 0;
}


void host_scroll_log_summary(Host *h) {
  int coalesced;

  if (!h || !h->scroll_async_mode)
    return;
  if (h->scroll_async_requests == 0 && h->scroll_async_batches == 0)
    return;
  coalesced = h->scroll_async_batches - h->scroll_async_requests;
  if (coalesced < 0)
    coalesced = 0;
  printf("info host_scroll_summary mode=async batches=%d requests=%d "
         "coalesced=%d completed=%d wait_ms=%.3f max_wait_ms=%.3f "
         "pending=%d inflight=%d conflicts=%d frames=%d\n",
         h->scroll_async_batches, h->scroll_async_requests, coalesced,
         h->scroll_async_completed, h->scroll_async_wait_total_ms,
         h->scroll_async_wait_max_ms, h->scroll_async_pending_dy,
         h->scroll_inflight, h->scroll_async_conflicts,
         h->scroll_async_frames);
  fflush(stdout);
}


int host_scroll_flush(Host *h) {
  const ServiceView *v = NULL;
  const ServicePane *active = NULL;
  const ServicePane *target = NULL;
  int explicit_target = 0;
  int blocked = 0;
  int active_is_target;
  int dy;
  int dx;
  int zoom;
  int moved = 1;

  if (!h)
    return 1;
  zoom = h->axis_pending_zoom;
  h->axis_pending_zoom = 0;
  if (zoom != 0) {
    /* Ctrl+vertical axis: positive (down) zooms out, negative (up) zooms in.
     * Zoom takes precedence over any scroll queued in the same flush so Ctrl
     * wheel never scrolls a pane as a side effect. */
    h->axis_pending_dy = 0;
    h->axis_pending_dx = 0;
    h->axis_motion_pending = 0;
    h->axis_last_vertical_touchpad = 0;
    axis_velocity_reset(h);
    printf("info pointer axis_zoom steps=%d delta=%d\n", zoom, -zoom);
    fflush(stdout);
    (void)host_zoom_by(h, -zoom);
    return 1;
  }
  if (h->axis_pending_dy == 0 && h->axis_pending_dx == 0)
    return 1;
  dy = h->axis_pending_dy;
  dx = h->axis_pending_dx;
  h->axis_pending_dy = 0;
  h->axis_pending_dx = 0;
  if (dy > AXIS_MAX_BURST_STEPS)
    dy = AXIS_MAX_BURST_STEPS;
  if (dy < -AXIS_MAX_BURST_STEPS)
    dy = -AXIS_MAX_BURST_STEPS;
  if (dx > AXIS_MAX_BURST_STEPS)
    dx = AXIS_MAX_BURST_STEPS;
  if (dx < -AXIS_MAX_BURST_STEPS)
    dx = -AXIS_MAX_BURST_STEPS;
  printf("info pointer axis_flush dy=%d dx=%d\n", dy, dx);
  fflush(stdout);
  if (host_prompt_focused(h) &&
      (strcmp(h->host_prompt_kind, "execute") == 0 ||
       strcmp(h->host_prompt_kind, "describe-command") == 0)) {
    if (dy != 0)
      (void)host_execute_scroll_by(h, dy, "axis");
    return 1;
  }
  if (dy != 0 && host_assist_contains(h, h->pointer_x, h->pointer_y)) {
    (void)host_assist_scroll_at(h, h->pointer_x, h->pointer_y, dy, "axis");
    return 1;
  }
  if (h->svc) {
    v = service_client_view(h->svc);
    active = v ? service_active_pane(v) : NULL;
    if (v && v->n_panes > 0)
      target = host_scroll_pane_target(h, &explicit_target, &blocked);
  }
  if (blocked)
    return 1;
  active_is_target = !explicit_target ||
                     (target && active && target->id && active->id &&
                      strcmp(target->id, active->id) == 0);
  if ((h->svc && target &&
       host_utility_view_visible_on_pane(h, target)) ||
      (!h->svc && host_utility_on_active_pane(h))) {
    if (!host_prompt_focused(h)) {
      if (dy != 0) {
        if (host_describe_key_view_active(h))
          (void)host_describe_key_view_scroll_by(h, dy, "axis");
        else if (host_ascii_view_active(h))
          (void)host_ascii_view_scroll_by(h, dy, "axis");
        else if (host_calendar_view_active(h))
          (void)host_calendar_view_scroll_by(h, dy, "axis");
        else if (host_cuts_view_active(h))
          (void)host_cuts_view_scroll_by(h, dy, "axis");
      }
      return 1;
    }
  }
  if (host_special_on_active_pane(h) && active_is_target) {
    if (host_code_new_focused(h))
      return 1;
    if (host_describe_active(h)) {
      if (dy != 0)
        (void)host_describe_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_about_active(h)) {
      if (dy != 0)
        (void)host_about_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_test_buf_active(h)) {
      if (dy != 0)
        (void)host_test_buf_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_describe_command_active(h)) {
      if (dy != 0)
        (void)host_describe_command_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_describe_bindings_active(h)) {
      if (dy != 0)
        (void)host_describe_bindings_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_buffers_active(h)) {
      int moved_buffers = 1;

      if (dy != 0)
        moved_buffers = host_buffers_scroll_by(h, dy, "axis");
      return moved_buffers;
    }
    if (host_code_sessions_active(h)) {
      if (dy != 0)
        (void)host_code_sessions_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_attention_active(h)) {
      if (dy != 0)
        (void)host_attention_scroll_by(h, dy, "axis");
      return 1;
    }
    if (host_search_active(h)) {
      int moved_search = 1;

      if (dy != 0)
        moved_search = host_search_scroll_by(h, dy, "axis");
      return moved_search;
    }
    if (host_messages_active(h)) {
      int moved_messages = 1;

      if (dy != 0)
        moved_messages = host_messages_scroll_by(h, dy, "axis");
      return moved_messages;
    }
    if (host_options_active(h)) {
      int moved_options = 1;

      if (dy != 0)
        moved_options = host_options_scroll_by(h, dy, "axis");
      return moved_options;
    }
    if (host_man_active(h)) {
      if (dy != 0)
        host_man_scroll_to(h, h->man.scroll_top + dy,
                           dy >= 0 ? "axis-down" : "axis-up", dy, "axis");
      return 1;
    }
    if (host_vc_active(h)) {
      if (dy != 0)
        host_vc_scroll_to(h, h->vc.scroll_top + dy,
                          dy >= 0 ? "axis-down" : "axis-up", dy, "axis");
      return 1;
    }
    if (host_docker_active(h)) {
      if (dy != 0)
        (void)host_docker_scroll_by(h, dy, "axis");
      return 1;
    }
  }
  if (h->svc && target && target->id && target->id[0]) {
    int kind = host_special_pane_builtin_kind(h, target);

    if (!active_is_target && kind != HOST_SPECIAL_VIEW_NONE) {
      if (dy != 0)
        (void)host_special_scroll_by_pane(h, target, kind, dy, "axis");
      return 1;
    }
    if (host_scroll_async_active(h)) {
      host_scroll_async_queue(h, target->id, dy, dx);
      return 1;
    }
    if (explicit_target) {
      if (dx != 0 && !host_hscroll_by_pane(h, target, dx, "axis", "scroll"))
        moved = 0;
      if (dy != 0 && !host_scroll_service_pane(h, target, dy))
        moved = 0;
      return moved;
    }
  }
  if (dx != 0 && !host_hscroll_by(h, dx, "axis", "scroll"))
    moved = 0;
  if (dy != 0 && !host_scroll_by(h, dy))
    moved = 0;
  return moved;
}

void host_axis_fling_tick(Host *h, double dt_ms) {
  double tau_ms = AXIS_FLING_TAU_MS * (h && h->axis_live_touchpad ? 1.35 : 1.0);
  double max_dist = h && h->axis_live_touchpad
                        ? AXIS_FLING_MAX_DISTANCE * 4.0
                        : AXIS_FLING_MAX_DISTANCE;
  double max_time = h && h->axis_live_touchpad
                        ? AXIS_FLING_MAX_TIME_MS * 1.75
                        : AXIS_FLING_MAX_TIME_MS;
  double decay;
  double dist;
  double remaining;
  int steps;
  int at_bounds = 0;
  int moved = 1;
  const char *stop_reason = NULL;

  if (!h || !h->axis_fling_active)
    return;
  if (!isfinite(dt_ms) || dt_ms <= 0.0)
    dt_ms = AXIS_FLING_TICK_MS;
  if (dt_ms > max_time)
    dt_ms = max_time;
  decay = exp(-dt_ms / tau_ms);
  dist = h->axis_fling_velocity * (tau_ms / 1000.0) * (1.0 - decay);
  h->axis_fling_velocity *= decay;
  h->axis_fling_time_ms += dt_ms;
  remaining = max_dist - h->axis_fling_total;
  if (remaining < 0.0)
    remaining = 0.0;
  if (fabs(dist) > remaining)
    dist = dist >= 0.0 ? remaining : -remaining;
  h->axis_fling_total += fabs(dist);
  h->axis_fling_accum += dist;
  steps = (int)h->axis_fling_accum;
  h->axis_fling_accum -= (double)steps;
  if (steps > AXIS_FLING_MAX_TICK_STEPS) {
    steps = AXIS_FLING_MAX_TICK_STEPS;
    h->axis_fling_accum = 0.0;
  }
  else if (steps < -AXIS_FLING_MAX_TICK_STEPS) {
    steps = -AXIS_FLING_MAX_TICK_STEPS;
    h->axis_fling_accum = 0.0;
  }
  h->axis_fling_ticks++;
  if (steps != 0) {
    if (axis_scroll_at_bound(h, steps > 0 ? 1 : -1)) {
      at_bounds = 1;
    }
    else {
      h->axis_pending_dy += steps;
      if (h->axis_pending_dy > AXIS_MAX_BURST_STEPS)
        h->axis_pending_dy = AXIS_MAX_BURST_STEPS;
      if (h->axis_pending_dy < -AXIS_MAX_BURST_STEPS)
        h->axis_pending_dy = -AXIS_MAX_BURST_STEPS;
      moved = host_scroll_flush(h);
      if (!moved)
        at_bounds = 1;
    }
  }
  printf("info pointer scroll_tick tick=%d dt=%.2f steps=%d velocity=%.3f "
         "accum=%.3f total=%.3f\n",
         h->axis_fling_ticks, dt_ms, at_bounds ? 0 : steps,
         h->axis_fling_velocity, h->axis_fling_accum, h->axis_fling_total);
  fflush(stdout);
  if (at_bounds) {
    axis_fling_stop(h, "bounds");
    return;
  }
  if (h->axis_fling_total >= max_dist - 1e-9)
    stop_reason = "distance";
  else if (h->axis_fling_time_ms >= max_time - 1e-9)
    stop_reason = "time";
  else if (fabs(h->axis_fling_velocity) < AXIS_FLING_MIN_VELOCITY)
    stop_reason = "velocity";
  if (stop_reason)
    axis_fling_stop(h, stop_reason);
}


void host_axis_fling_advance_script(Host *h, double ms) {
  double target;
  int guard = 0;

  if (!h)
    return;
  if (!isfinite(ms) || ms <= 0.0)
    ms = AXIS_FLING_TICK_MS;
  if (ms > 10000.0)
    ms = 10000.0;
  target = h->axis_script_time_ms + ms;
  while (h->axis_script_time_ms < target - 1e-9 && guard < 20000) {
    double now_v = h->axis_script_time_ms;
    double next_stop = target;
    double slice;

    if (!h->axis_fling_active && h->axis_motion_pending) {
      double due = h->axis_last_motion_ms + AXIS_FLING_IDLE_MS;

      if (now_v >= due - 1e-9) {
        if (h->axis_last_vertical_touchpad &&
            axis_is_touchpad(h->axis_source) &&
            fabs(h->axis_vel_y) >= AXIS_FLING_START_VELOCITY)
          host_axis_fling_start(h, h->axis_vel_y, "idle");
        h->axis_motion_pending = 0;
        axis_velocity_reset(h);
        h->axis_last_vertical_touchpad = 0;
      }
      else if (due < next_stop) {
        next_stop = due;
      }
    }
    if (h->axis_fling_active) {
      double tick_due = now_v + AXIS_FLING_TICK_MS;

      if (tick_due < next_stop)
        next_stop = tick_due;
    }
    if (next_stop <= now_v + 1e-9)
      next_stop = target > now_v ? target : now_v + 1e-9;
    slice = next_stop - now_v;
    h->axis_script_time_ms = next_stop;
    if (h->axis_fling_active)
      host_axis_fling_tick(h, slice);
    guard++;
  }
}


static void layout_sync_impl(Host *h, int service_pre) {
  int s = h->scale > 0 ? h->scale : 1;
  int W = h->width * s;
  int H = h->height * s;
  int content_h;
  int rows;
  int cols;
  int frame_cols;
  int changed = 0;
  int service_mode = h->svc != NULL || service_pre;

  if (!h->face || h->cell_w <= 0.0 || h->line_h <= 0)
    return;
  h->margin_px = 0;
  /* Trich puts the minibuffer/echo line at the top; pane content starts below
   * it and runs to the bottom of the window. */
  h->content_top = h->line_h;
  h->status_top = H;
  if (h->content_top > h->status_top)
    h->content_top = h->status_top;
  content_h = h->status_top - h->content_top;
  rows = content_h / h->line_h;
  /* Core/legacy single pane reserves its top row for the per-buffer
   * modeline; service pane layouts carry per-pane modeline rows inside each
   * pane rect and keep the full content-area row span. */
  if (!service_mode && rows > HOST_PANE_MODELINE_ROWS)
    rows -= HOST_PANE_MODELINE_ROWS;
  if (rows < 1)
    rows = 1;
  frame_cols = (int)((double)(W - 2 * h->margin_px) / h->cell_w);
  if (frame_cols < 1)
    frame_cols = 1;
  if (frame_cols > 1000)
    frame_cols = 1000;
  cols = host_assist_layout(h, frame_cols, W, s);
  if (cols < 1)
    cols = 1;
  if (cols > 1000)
    cols = 1000;
  if (cols != h->vis_cols || rows != h->vis_rows) {
    changed = 1;
    h->vis_cols = cols;
    h->vis_rows = rows;
    printf("info viewport cols=%d rows=%d scale=%d cell=%.2f line_h=%d "
           "content_top=%d status_top=%d\n",
           cols, rows, s, h->cell_w, h->line_h, h->content_top,
           h->status_top);
    fflush(stdout);
  }
  if (h->svc) {
    /* Service layout rects follow the legacy content-rows = size-rows - 1
     * contract (the last context row is its status row). The host renders the
     * global status/echo bar at the top and no bottom status row, so request
     * one extra service row to let panes and their content reach the actual
     * bottom of the host content area. */
    int svc_rows = rows + 1;
    int queued_async = 0;

    if (h->svc_req_cols != cols || h->svc_req_rows != svc_rows) {
      if (host_input_async_enabled(h)) {
        char ev[128];

        snprintf(ev, sizeof(ev), "[\"resize\",%d,%d]", cols, svc_rows);
        if (host_input_enqueue_apply(h, ev)) {
          h->svc_req_cols = cols;
          h->svc_req_rows = svc_rows;
          queued_async = 1;
        }
      }
      if (!queued_async) {
        char ev[128];
        char line[512];
        int attempt;

        h->svc_req_cols = cols;
        h->svc_req_rows = svc_rows;
        snprintf(ev, sizeof(ev), "[\"resize\",%d,%d]", cols, svc_rows);
        for (attempt = 0; attempt <= 8; attempt++) {
          const ServiceView *v;
          const char *code;
          int id;
          int fallback = attempt == 8;
          int sent_base;

          if (host_input_barrier(h) != 0)
            break;
          v = service_client_view(h->svc);
          id = service_client_next_id(h->svc);
          sent_base = fallback ? -1 : v->seq;
          if (fallback)
            snprintf(line, sizeof(line),
                     "{\"v\":1,\"id\":\"w%d\",\"op\":\"apply\","
                     "\"event\":%s,\"source\":\"window\",\"actor\":\"window\"}",
                     id, ev);
          else
            snprintf(line, sizeof(line),
                     "{\"v\":1,\"id\":\"w%d\",\"op\":\"apply\","
                     "\"event\":%s,\"base_seq\":%d,\"source\":\"window\","
                     "\"actor\":\"window\"}", id, ev, v->seq);
          if (service_client_send_request(h->svc, line) != 0) {
            fprintf(stderr, "host: cannot send resize event\n");
            break;
          }
          printf("info window_event type=resize cols=%d rows=%d seq=%d\n",
                 cols, svc_rows, sent_base);
          fflush(stdout);
          if (host_pump_service(h, HOST_SERVICE_WAIT_MS, 1) != 0)
            break;
          if (service_client_last_ok(h->svc))
            break;
          code = service_client_last_code(h->svc);
          if (strcmp(code, "conflict") != 0)
            break;
          if (attempt < 7) {
            printf("info host_input_retry kind=resize id=w%d attempt=%d "
                   "new_seq=%d unconditional=0 event=%s\n", id, attempt + 1,
                   service_client_view(h->svc)->seq, ev);
            fflush(stdout);
          }
          else if (attempt == 7) {
            printf("info host_input_conflict_fallback kind=resize id=w%d "
                   "op=resize reason=retry_exhausted new_seq=%d\n", id,
                   service_client_view(h->svc)->seq);
            fflush(stdout);
          }
          else {
            printf("info host_input_conflict_exhausted kind=resize id=w%d "
                   "op=resize new_seq=%d\n", id,
                   service_client_view(h->svc)->seq);
            fflush(stdout);
          }
        }
      }
    }
  }
  else if (h->core && (slice_cols(h->core) != cols || slice_rows(h->core) != rows)) {
    SliceEvent ev = slice_event_resize(cols, rows);
    SliceResult res;

    slice_result_init(&res);
    slice_apply(h->core, &ev, &res);
    slice_result_free(&res);
  }
  if (changed)
    update_scroll(h);
}

void layout_sync(Host *h) {
  layout_sync_impl(h, 0);
}

void layout_sync_pre_service(Host *h) {
  layout_sync_impl(h, 1);
}


static void host_status_append_window_degraded(Host *h,
                                               const ServiceViewEntry *ae,
                                               char *out, size_t cap) {
  size_t used;

  if (!h || !h->windowed_on || !ae || !ae->has_window)
    return;
  if (!(ae->window_truncated || ae->window_truncated_lines ||
        ae->window_truncated_window || h->window_missing_rows > 0))
    return;
  used = strlen(out);
  if (used + 24 >= cap)
    return;
  snprintf(out + used, cap - used, " [window incomplete]");
}


static const char *host_man_error_text(const char *code) {
  if (!code || !code[0])
    return "unavailable";
  if (strcmp(code, "not_found") == 0)
    return "page not found";
  if (strcmp(code, "man_ambiguous") == 0)
    return "ambiguous page";
  if (strcmp(code, "man_failed") == 0)
    return "page unavailable";
  if (strcmp(code, "invalid_request") == 0)
    return "invalid page name";
  return "unavailable";
}


/* Clean human-readable man status/header text. Title and section come from
 * the man page and are rendered only; log_safe omits them so page/topic text
 * never enters host_status logs. */
void host_man_status_clean(const Host *h, char *out, size_t cap,
                                  int include_page) {
  const HostMan *m = h ? &h->man : NULL;
  const ServiceManResult *r = m ? &m->result : NULL;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!m) {
    snprintf(out, cap, "Man: no page");
    return;
  }
  if (m->in_flight && !m->have_result) {
    snprintf(out, cap, "Man: loading...");
    return;
  }
  if (!m->have_result) {
    snprintf(out, cap, "Man: no page");
    return;
  }
  if (!r->ok) {
    if (r->timed_out) {
      snprintf(out, cap, "Man: timed out");
      return;
    }
    if (r->cancelled) {
      snprintf(out, cap, "Man: cancelled");
      return;
    }
    snprintf(out, cap, "Man: %s",
             host_man_error_text(r->code[0] ? r->code : ""));
    if (include_page && strcmp(r->code, "man_ambiguous") == 0 &&
        r->n_ambiguous_sections > 0) {
      size_t used = strlen(out);
      int i;

      if (used + 16 < cap)
        used += (size_t)snprintf(out + used, cap - used, " - sections ");
      for (i = 0; i < r->n_ambiguous_sections && used + 16 < cap; i++)
        used += (size_t)snprintf(
            out + used, cap - used, "%s%s", i ? ", " : "",
            r->ambiguous_sections[i] ? r->ambiguous_sections[i] : "");
    }
    return;
  }
  if (!include_page) {
    snprintf(out, cap, "Man: page");
    return;
  }
  {
    const char *title = r->title && r->title[0] ? r->title : "?";
    const char *section = r->section && r->section[0] ? r->section : "?";

    snprintf(out, cap, "Man: %s(%s)", title, section);
  }
}


/* Visible top-bar prompts use human labels instead of the diagnostic
 * "Host prompt [kind]:" prefix; the log-safe path keeps the kind for logs. */
static void host_prompt_display_cleanup(const Host *h, char *s, size_t cap) {
  char kind[96];
  char label[128];
  char tmp[1400];
  char *open;
  char *close;
  char *rest;
  size_t klen;
  size_t i;
  size_t j;

  if (!h || !s || cap == 0 || !host_prompt_focused(h))
    return;
  open = strstr(s, "Host prompt [");
  if (!open)
    return;
  close = strchr(open, ']');
  if (!close)
    return;
  klen = (size_t)(close - (open + 13));
  if (klen >= sizeof(kind))
    klen = sizeof(kind) - 1;
  memcpy(kind, open + 13, klen);
  kind[klen] = '\0';
  rest = close + 1;
  if (*rest == ':')
    rest++;
  while (*rest == ' ')
    rest++;
  if (strcmp(kind, "open-dir") == 0)
    snprintf(label, sizeof(label), "%s", "Open directory");
  else if (strcmp(kind, "open-file") == 0)
    snprintf(label, sizeof(label), "%s", "Open file");
  else if (strcmp(kind, "open-recent") == 0)
    snprintf(label, sizeof(label), "%s", "Open recent");
  else if (strcmp(kind, "save-as") == 0)
    snprintf(label, sizeof(label), "%s", "Save as");
  else if (strcmp(kind, "dir-delete-confirm") == 0)
    snprintf(label, sizeof(label), "%s", "Delete file");
  else if (strcmp(kind, "dir-chmod") == 0)
    snprintf(label, sizeof(label), "%s", "Chmod");
  else if (strcmp(kind, "dir-link") == 0)
    snprintf(label, sizeof(label), "%s", "Link");
  else if (strcmp(kind, "code-prompt") == 0 ||
           strcmp(kind, "code-steer") == 0)
    snprintf(label, sizeof(label), "%s", "Code");
  else if (strcmp(kind, "code-sessions-search") == 0)
    snprintf(label, sizeof(label), "%s", "Search sessions");
  else if (strcmp(kind, "code-sessions-delete") == 0)
    snprintf(label, sizeof(label), "%s", "Delete Code session");
  else if (strcmp(kind, "code-new") == 0)
    snprintf(label, sizeof(label), "%s", "New Code session");
  else if (strcmp(kind, "spell-check") == 0)
    snprintf(label, sizeof(label), "%s", "Check spelling of");
  else {
    snprintf(label, sizeof(label), "%s", kind);
    for (i = 0, j = 0; label[i] && j + 1 < sizeof(label); i++) {
      if (label[i] == '-')
        label[j++] = ' ';
      else
        label[j++] = label[i];
    }
    label[j] = '\0';
    if (label[0] >= 'a' && label[0] <= 'z')
      label[0] = (char)(label[0] - ('a' - 'A'));
  }
  if (rest[0])
    snprintf(tmp, sizeof(tmp), "%s: %s", label, rest);
  else
    snprintf(tmp, sizeof(tmp), "%s", label);
  snprintf(s, cap, "%s", tmp);
}


static void host_pending_context_snapshot(const Host *h, char *out,
                                          size_t cap) {
  const ServiceView *v = NULL;
  const ServiceViewEntry *ae = NULL;
  const ServicePane *p = NULL;
  const char *focus = "";
  const char *pane = "";
  const char *entry = "";
  const char *kind = "";
  const char *surface = "";
  const char *sprompt_kind = "";
  const char *core_name = "";
  int sprompt = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v) {
      ae = service_active_entry(v);
      p = service_active_pane(v);
      focus = v->focus ? v->focus : "";
      pane = p && p->id ? p->id : "";
      entry = ae && ae->id ? ae->id : "";
      kind = ae && ae->kind ? ae->kind : "";
      surface = ae && ae->surface ? ae->surface : "";
      sprompt = v->prompt_active ? 1 : 0;
      sprompt_kind = v->prompt_kind ? v->prompt_kind : "";
    }
  }
  else if (h->core)
    core_name = slice_current_name(h->core);
  snprintf(out, cap,
           "svc=%d focus=%s pane=%s entry=%s kind=%s surface=%s "
           "sprompt=%d:%s hprompt=%d:%s special=%d:%d echo=%d shrug=%d "
           "core=%s",
           h->svc ? 1 : 0, focus, pane, entry, kind, surface, sprompt,
           sprompt_kind, host_prompt_focused(h) ? 1 : 0,
           h->host_prompt_kind, h->special.active ? 1 : 0, h->special.kind,
           h->host_echo_kind, h->host_shrug_active, core_name);
}

/* Emit a small additive line for the window-only pending key display; the
 * sequence is key tokens only, never user text/credentials. Existing
 * `info core pending=<seq>` stays unchanged for prior test consumers. */
static void host_pending_log_show(const Host *h, const char *seq,
                                  const char *reason) {
  printf("info pending_sequence action=show seq=\"%s\" context=%s "
         "reason=%s\n",
         seq ? seq : "", h && h->svc ? "service" : "core",
         reason && reason[0] ? reason : "prefix");
  fflush(stdout);
}

void host_pending_set(Host *h, const char *seq, const char *reason) {
  if (!h || !seq || !seq[0])
    return;
  snprintf(h->pending_prefix, sizeof(h->pending_prefix), "%s", seq);
  host_pending_context_snapshot(h, h->pending_context,
                                sizeof(h->pending_context));
  printf("info core pending=%s\n", h->pending_prefix);
  host_pending_log_show(h, h->pending_prefix, reason);
  h->redraw_needed = 1;
}

void host_pending_clear(Host *h, const char *reason) {
  char old[sizeof(h->pending_prefix)];

  if (!h || h->pending_prefix[0] == '\0')
    return;
  snprintf(old, sizeof(old), "%s", h->pending_prefix);
  h->pending_prefix[0] = '\0';
  h->pending_context[0] = '\0';
  printf("info pending_sequence action=clear seq=\"%s\" context=%s "
         "reason=%s\n",
         old, h->svc ? "service" : "core",
         reason && reason[0] ? reason : "cleared");
  fflush(stdout);
  h->redraw_needed = 1;
}

/* A pending prefix display belongs to the focus/prompt/overlay context that
 * was active when it was typed. If that context changes underneath the
 * prefix (tab/focus switch, external prompt or overlay, pointer/script focus)
 * drop the pending display instead of leaving stale tokens in the top bar. */
void host_pending_check_context(Host *h) {
  char now[sizeof(h->pending_context)];

  if (!h || h->pending_prefix[0] == '\0')
    return;
  host_pending_context_snapshot(h, now, sizeof(now));
  if (h->pending_context[0] == '\0') {
    /* Pending set by a legacy write that did not snapshot: adopt current. */
    snprintf(h->pending_context, sizeof(h->pending_context), "%s", now);
    return;
  }
  if (strcmp(now, h->pending_context) != 0) {
    if (strcmp(h->pending_prefix, "C-u") == 0 ||
        strncmp(h->pending_prefix, "C-u ", 4) == 0)
      host_universal_reset(h);
    host_pending_clear(h, "context_changed");
  }
}

static int host_service_echo_suppressed(const Host *h,
                                        const ServiceView *v);

/* Pending prefix precedence: echo/shrug, explicit prompts, inline/nested
 * confirm bands and special-view overlays own the top bar; the pending
 * sequence only appends to ordinary status when none of them is active. */
static int host_pending_status_visible(const Host *h) {
  if (!h || h->pending_prefix[0] == '\0')
    return 0;
  if (h->host_echo_kind != HOST_ECHO_NONE && h->host_echo_text[0])
    return 0;
  if (h->host_shrug_active)
    return 0;
  if (host_prompt_focused(h))
    return 0;
  if (host_special_on_active_pane(h))
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v)
      return 0;
    if (v->prompt_active)
      return 0;
    if (v->echo && v->echo[0] && !host_service_echo_suppressed(h, v))
      return 0;
  }
  else if (h->core) {
    if (slice_prompt_active(h->core))
      return 0;
    if (slice_echo(h->core)[0] != '\0')
      return 0;
  }
  return 1;
}

static void host_status_append_pending(Host *h, char *out, size_t cap) {
  size_t used;
  size_t plen;

  if (!out || cap == 0 || !host_pending_status_visible(h))
    return;
  used = strlen(out);
  plen = strlen(h->pending_prefix);
  if (used + plen + 5 > cap)
    return;
  snprintf(out + used, cap - used, "  %s", h->pending_prefix);
}

static void build_status_raw(Host *h, char *out, size_t cap, int log_safe) {
  int inline_prompt;
  int panel_prompt;
  int execute_prompt;
  int svc_echo_suppressed = 0;
  int search_prompt = 0;

  if (out && cap > 0)
    out[0] = '\0';
  if (h && h->host_echo_kind != HOST_ECHO_NONE && h->host_echo_text[0]) {
    snprintf(out, cap, "%s", h->host_echo_text);
    return;
  }
  if (h && h->host_shrug_active) {
    snprintf(out, cap, "%s", HOST_SHRUG_TEXT);
    return;
  }
  /* Nested/inline prompts render inside the active pane (goto-line band and
   * y/n confirmation dialog); the top bar must not echo the same prompt. */
  inline_prompt = h && host_prompt_focused(h) &&
                  (host_prompt_inline_goto_line(h) ||
                   host_prompt_is_yesno(h->host_prompt_kind));
  /* Prominent editable prompts live in the pane-top panel, not the top-bar;
   * the visible status falls back to normal status/echo while the log-safe
   * status retains the diagnostic prompt line existing tests/telemetry use. */
  panel_prompt = h && host_prompt_focused(h) && host_prompt_panel_kind(h);
  /* Execute/Describe-command overlays render their title/needle inside the
   * pane (modeline + overlay). The visible top bar keeps normal status/echo;
   * the log-safe diagnostic line is retained for existing telemetry. */
  execute_prompt = h && host_prompt_focused(h) &&
                   host_prompt_is_execute_picker(h);
  if (host_prompt_focused(h) && !(panel_prompt && log_safe == 0) &&
      strcmp(h->host_prompt_kind, "man-query") == 0) {
    char qbuf[1100];
    size_t used;

    if (log_safe)
      snprintf(qbuf, sizeof(qbuf), "%s",
               h->host_prompt_text[0] ? "<redacted>" : "");
    else
      snprintf(qbuf, sizeof(qbuf), "%.1099s", h->host_prompt_text);
    snprintf(out, cap,
             "Host prompt [man-query]: %s  page [section]", qbuf);
    if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
      used = strlen(out);
      if (used + 32 < cap)
        snprintf(out + used, cap - used, " [cursor=%zu]",
                 h->host_prompt_cursor);
    }
    return;
  }
  if (host_prompt_focused(h) && !(panel_prompt && log_safe == 0) &&
      strcmp(h->host_prompt_kind, "man-section") == 0) {
    char qbuf[1100];

    if (log_safe)
      snprintf(qbuf, sizeof(qbuf), "%s",
               h->host_prompt_text[0] ? "<redacted>" : "choose section");
    else if (h->host_prompt_text[0])
      snprintf(qbuf, sizeof(qbuf), "%.1099s", h->host_prompt_text);
    else
      snprintf(qbuf, sizeof(qbuf), "%s", "choose section");
    snprintf(out, cap, "Host prompt [man-section]: %s", qbuf);
    return;
  }
  if (host_prompt_focused(h) && !(panel_prompt && log_safe == 0) &&
      strcmp(h->host_prompt_kind, "vc-log-search") == 0) {
    char qbuf[1100];
    size_t used;

    if (log_safe)
      snprintf(qbuf, sizeof(qbuf), "%s",
               h->host_prompt_text[0] ? "<redacted>" : "");
    else
      snprintf(qbuf, sizeof(qbuf), "%.1099s", h->host_prompt_text);
    snprintf(out, cap, "Host prompt [vc-log-search]: %s  pickaxe -S (%s)",
             qbuf, strcmp(h->host_prompt_target, "one-line") == 0
                       ? "one-line" : "full");
    if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
      used = strlen(out);
      if (used + 32 < cap)
        snprintf(out + used, cap - used, " [cursor=%zu]",
                 h->host_prompt_cursor);
    }
    return;
  }
  if (host_prompt_focused(h) && !(panel_prompt && log_safe == 0) &&
      strcmp(h->host_prompt_kind, "search-query") == 0) {
    char qbuf[1100];
    size_t used;

    if (log_safe)
      snprintf(qbuf, sizeof(qbuf), "%s",
               h->host_prompt_text[0] ? "<redacted>" : "");
    else
      snprintf(qbuf, sizeof(qbuf), "%.1099s", h->host_prompt_text);
    if (h->search.kind == HOST_SEARCH_KIND_BUFFERS)
      snprintf(out, cap, "Host prompt [search-query]: %s  Search Buffers%s",
               qbuf, h->search.prompt_regex ? "  regex" : "");
    else if (h->search.kind == HOST_SEARCH_KIND_LINES)
      snprintf(out, cap, "Host prompt [search-query]: %s  Search Lines%s",
               qbuf, h->search.prompt_regex ? "  regex" : "");
    else
      snprintf(out, cap,
               "Host prompt [search-query]: %s  in %s%s%s",
               qbuf, h->search.path[0] ? h->search.path : ".",
               h->search.prompt_regex ? "  regex" : "",
               h->search.case_sensitive ? "" : "  case-insensitive");
    if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
      used = strlen(out);
      if (used + 32 < cap)
        snprintf(out + used, cap - used, " [cursor=%zu]",
                 h->host_prompt_cursor);
    }
    return;
  }
  if (host_prompt_focused(h) && !(panel_prompt && log_safe == 0) &&
      strcmp(h->host_prompt_kind, "search-path") == 0) {
    size_t used;

    snprintf(out, cap,
             "Host prompt [search-path]: %s%s%s",
             h->host_prompt_text[0] ? h->host_prompt_text : ".",
             h->search.prompt_regex ? "  regex" : "",
             h->search.case_sensitive ? "" : "  case-insensitive");
    if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
      used = strlen(out);
      if (used + 32 < cap)
        snprintf(out + used, cap - used, " [cursor=%zu]",
                 h->host_prompt_cursor);
    }
    return;
  }
  if (host_prompt_focused(h) &&
      strcmp(h->host_prompt_kind, "search-results") == 0) {
    const ServiceSearchResult *r = &h->search.result;
    const char *path = h->search.path[0] ? h->search.path : ".";
    const char *state = "";
    char qbuf[1100];

    if (log_safe)
      snprintf(qbuf, sizeof(qbuf), "%s",
               h->search.query[0] ? "<redacted>" : "");
    else
      snprintf(qbuf, sizeof(qbuf), "%.1099s", h->search.query);
    if (h->search.in_flight && !h->search.have_result)
      state = "  (searching...)";
    else if (h->search.have_result) {
      if (!r->ok)
        state = (r->code[0] && strcmp(r->code, "invalid_request") == 0)
                    ? "  (invalid pattern)" : "  (search failed)";
      else if (r->timed_out)
        state = "  (timed out)";
      else if (r->cancelled)
        state = "  (cancelled)";
      else if (r->n_matches <= 0)
        state = "  (no matches)";
      else if (r->truncated || r->per_file_capped || r->scan_truncated)
        state = "  (truncated)";
    }
    if (h->search.kind == HOST_SEARCH_KIND_BUFFERS) {
      if (qbuf[0])
        snprintf(out, cap, "Host prompt [search-results]: %s  Search Buffers%s",
                 qbuf, state);
      else
        snprintf(out, cap, "Host prompt [search-results]: Search Buffers%s",
                 state);
    } else if (h->search.kind == HOST_SEARCH_KIND_LINES) {
      if (qbuf[0])
        snprintf(out, cap, "Host prompt [search-results]: %s  Search Lines%s",
                 qbuf, state);
      else
        snprintf(out, cap, "Host prompt [search-results]: Search Lines%s",
                 state);
    } else if (qbuf[0])
      snprintf(out, cap, "Host prompt [search-results]: %s  in %s%s", qbuf,
               path, state);
    else
      snprintf(out, cap, "Host prompt [search-results]: in %s%s", path,
               state);
    return;
  }
  if (execute_prompt && log_safe) {
    size_t used;
    const char *title = strcmp(h->host_prompt_kind, "describe-command") == 0
                            ? "Command to Describe" : "Execute";

    if (h->host_prompt_text[0])
      snprintf(out, cap, "%s: %s", title, h->host_prompt_text);
    else
      snprintf(out, cap, "%s", title);
    if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
      used = strlen(out);
      if (used + 32 < cap)
        snprintf(out + used, cap - used, " [cursor=%zu]",
                 h->host_prompt_cursor);
    }
    return;
  }
  if (host_prompt_focused(h) &&
      strcmp(h->host_prompt_kind, "describe-key") == 0) {
    if (h->host_prompt_text[0])
      snprintf(out, cap,
               "Host prompt [describe-key]: press a key sequence... %s",
               h->host_prompt_text);
    else
      snprintf(out, cap,
               "Host prompt [describe-key]: press a key sequence...");
    return;
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);

    if (host_utility_on_active_pane(h) && !host_prompt_focused(h)) {
      if (log_safe && host_utility_status_text(h, out, cap, log_safe))
        return;
    }
    if (host_special_on_active_pane(h) && host_man_active(h) &&
        !host_prompt_focused(h)) {
      if (log_safe) {
        host_man_status_clean(h, out, cap, 0);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_vc_active(h) &&
        !host_prompt_focused(h)) {
      /* The VC pane modeline carries the status/title text; keep the
       * visible top echo bar free of duplicate status. Keep the log-safe
       * host_status diagnostic. */
      if (log_safe) {
        host_vc_status_clean(h, out, cap, 0);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_docker_active(h) &&
        !host_prompt_focused(h)) {
      if (log_safe) {
        host_docker_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_prompt_focused(h) && inline_prompt == 0 &&
        !(panel_prompt && log_safe == 0) &&
        !(execute_prompt && log_safe == 0)) {
      size_t used;

      if (strcmp(h->host_prompt_kind, "dir-delete-confirm") == 0)
        snprintf(out, cap,
                 "Host prompt [dir-delete-confirm]: Delete file? %s",
                 h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "save-as") == 0)
        snprintf(out, cap, "Host prompt [save-as]: Save as: %s",
                 h->host_prompt_text[0] ? h->host_prompt_text : ".");
      else if (strcmp(h->host_prompt_kind, "save-as-overwrite") == 0)
        snprintf(out, cap,
                 "Host prompt [save-as-overwrite]: Overwrite %s?",
                 h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "save-overwrite") == 0)
        snprintf(out, cap,
                 "Host prompt [save-overwrite]: File has changed on disk. "
                 "Overwrite?");
      else if (strcmp(h->host_prompt_kind, "revert-buffer") == 0)
        snprintf(out, cap,
                 "Host prompt [revert-buffer]: Buffer is modified. Discard "
                 "changes? %s",
                 h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "close-buffer") == 0)
        snprintf(out, cap,
                 "Host prompt [close-buffer]: Save buffer before closing? %s",
                 h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "quit-unsaved") == 0)
        snprintf(out, cap, "Host prompt [quit-unsaved]: %s",
                 h->host_quit_message);
      else if (strcmp(h->host_prompt_kind, "docker-stop") == 0)
        snprintf(out, cap, "Host prompt [docker-stop]: Stop container? %s",
                 h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "code-sessions-search") == 0)
        snprintf(out, cap, "Host prompt [code-sessions-search]: Search: %s",
                 h->host_prompt_text);
      else if (strcmp(h->host_prompt_kind, "code-sessions-delete") == 0)
        snprintf(out, cap,
                 "Host prompt [code-sessions-delete]: Delete session? %s",
                 h->host_prompt_text[0] ? h->host_prompt_text
                                        : h->host_prompt_target);
      else if (strcmp(h->host_prompt_kind, "code-new") == 0) {
        if (host_prompt_code_mounts_active(h)) {
          int selected = 0;
          int i;

          for (i = 0; i < h->host_prompt_mounts_count; i++)
            if (h->host_prompt_mounts_selected[i])
              selected++;
          snprintf(out, cap,
                   "Host prompt [code-new]: %s  [mounts %d/%d focus=%s]",
                   h->host_prompt_text[0] ? h->host_prompt_text
                                          : "New session",
                   selected, h->host_prompt_mounts_count,
                   h->host_prompt_mounts_focus ? "mounts" : "title");
        }
        else
          snprintf(out, cap, "Host prompt [code-new]: %s",
                   h->host_prompt_text[0] ? h->host_prompt_text
                                          : "New session");
      }
      else if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0) {
        int count = host_code_picker_count(h);
        int sel = h->code_picker_selection;
        const char *id = host_code_picker_selected_id(h);

        if (sel < 0)
          sel = 0;
        if (sel >= count && count > 0)
          sel = count - 1;
        snprintf(out, cap, "Host prompt [code-agent-picker]: %s (%d/%d)",
                 id && id[0] ? id : "-", count > 0 ? sel + 1 : 0, count);
      }
      else if (strcmp(h->host_prompt_kind, "code-model-picker") == 0) {
        int count = host_code_picker_count(h);
        int sel = h->code_picker_selection;
        const char *id = host_code_picker_selected_id(h);
        const char *stage = h->code_picker_stage == 0
                                ? "provider"
                                : h->code_picker_stage == 1 ? "model"
                                                            : "variant";

        if (sel < 0)
          sel = 0;
        if (sel >= count && count > 0)
          sel = count - 1;
        snprintf(out, cap, "Host prompt [code-model-picker]: %s %s (%d/%d)",
                 stage, id && id[0] ? id : "-", count > 0 ? sel + 1 : 0,
                 count);
      }
      else if (strcmp(h->host_prompt_kind, "session-picker") == 0) {
        if (h->host_prompt_text[0])
          snprintf(out, cap, "Host prompt [session-picker]: %s",
                   h->host_prompt_text);
        else
          snprintf(out, cap, "Host prompt [session-picker]:");
      }
      else if (strcmp(h->host_prompt_kind, "open-recent") == 0) {
        int sel = h->host_prompt_recent_selection;
        int count = h->host_recent_file_count;

        if (sel >= count)
          sel = count > 0 ? count - 1 : -1;
        if (sel >= 0 && sel < count)
          snprintf(out, cap, "Host prompt [open-recent]: %s",
                   h->host_recent_files[sel]);
        else
          snprintf(out, cap, "Host prompt [open-recent]:");
      }
      else if (strcmp(h->host_prompt_kind, "dir-link") == 0) {
        snprintf(out, cap, "Host prompt [dir-link]: Link from: %s%s%s",
                 h->host_prompt_text,
                 h->host_prompt_target[0] ? " -> " : "",
                 h->host_prompt_target[0] ? h->host_prompt_target : "");
      }
      else if (strcmp(h->host_prompt_kind, "process-signal") == 0) {
        const char *target = h->host_prompt_target;
        const char *ptext = h->host_prompt_text[0]
                                ? h->host_prompt_text
                                : h->host_prompt_placeholder;

        if (log_safe)
          target = h->host_prompt_target[0] ? "<redacted>" : "";
        snprintf(out, cap, "Host prompt [process-signal]: Send signal to %s%s%s",
                 target[0] ? target : "selected process",
                 ptext[0] ? ": " : "", ptext);
      }
      else {
        const char *ptext = h->host_prompt_text;

        if (log_safe &&
            (strcmp(h->host_prompt_kind, "dir-chmod") == 0 ||
             strcmp(h->host_prompt_kind, "top-filter") == 0 ||
             strcmp(h->host_prompt_kind, "workspace-symbol") == 0 ||
             strcmp(h->host_prompt_kind, "references-list") == 0 ||
             strcmp(h->host_prompt_kind, "spell-check") == 0))
          ptext = h->host_prompt_text[0] ? "<redacted>" : "";
        snprintf(out, cap, "Host prompt [%s]: %s%s", h->host_prompt_kind,
                 h->host_prompt_target[0] ? h->host_prompt_target : "",
                 h->host_prompt_target[0] ? " -> " : "");
        if (ptext[0]) {
          used = strlen(out);
          snprintf(out + used, cap - used, "%s", ptext);
        }
      }
      if (h->host_prompt_cursor != strlen(h->host_prompt_text)) {
        used = strlen(out);
        if (used + 32 < cap)
          snprintf(out + used, cap - used, " [cursor=%zu]",
                   h->host_prompt_cursor);
      }
      return;
    }
    if (host_special_on_active_pane(h) && host_messages_active(h)) {
      if (log_safe) {
        host_messages_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_attention_active(h)) {
      /* Attention title/count live in the pane buffer/modeline; keep the
       * visible top bar/echo area clear. */
      if (log_safe)
        host_attention_status_text(h, out, cap, log_safe);
      return;
    }
    if (host_special_on_active_pane(h) && host_describe_active(h)) {
      if (log_safe) {
        host_describe_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_about_active(h)) {
      if (log_safe) {
        host_about_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_test_buf_active(h)) {
      if (log_safe) {
        host_test_buf_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_describe_command_active(h)) {
      if (log_safe) {
        host_describe_command_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_describe_bindings_active(h)) {
      if (log_safe) {
        host_describe_bindings_status_text(h, out, cap, log_safe);
        return;
      }
    }
    if (host_special_on_active_pane(h) && host_buffers_active(h)) {
      /* Buffer titles and the Switch-to-Buffer filter live in the pane buffer
       * itself; the visible top bar stays clear. */
      if (log_safe) {
        host_buffers_status_text(h, out, cap, log_safe);
        return;
      }
      return;
    }
    if (host_special_on_active_pane(h) && host_search_active(h)) {
      /* Search query/results render inside the Search builtin buffer. */
      if (log_safe)
        host_search_status_text(h, out, cap, log_safe);
      return;
    }
    if (host_special_on_active_pane(h) && host_options_active(h)) {
      if (log_safe) {
        snprintf(out, cap, "Options");
        return;
      }
    }
    if (ae && ae->kind && ae->kind[0] && strcmp(ae->kind, "editable") != 0) {
      if (log_safe == 0)
        return;
      if (host_entry_is_output(ae)) {
        char errbuf[120];
        size_t used;

        log_escape_text(ae->output_error, errbuf, sizeof(errbuf));
        snprintf(out, cap, "status: %s", ae->title ? ae->title : "");
        used = strlen(out);
        if (ae->output_running && used + 12 < cap) {
          snprintf(out + used, cap - used, "  running");
          used = strlen(out);
        }
        else if (ae->output_has_exit_code && ae->output_exit_code != 0 &&
                 used + 32 < cap) {
          snprintf(out + used, cap - used, "  exit %d",
                   ae->output_exit_code);
          used = strlen(out);
        }
        if (errbuf[0] && used + 12 < cap)
          snprintf(out + used, cap - used, "  error: %s", errbuf);
        host_status_append_window_degraded(h, ae, out, cap);
      }
      else if (ae->surface && strcmp(ae->surface, "dir") == 0) {
        char filterbuf[320];
        size_t used;

        log_escape_text(ae->listing_filter, filterbuf, sizeof(filterbuf));
        snprintf(out, cap, "status: %s", ae->title ? ae->title : "");
        used = strlen(out);
        if (filterbuf[0] && used + 12 < cap)
          snprintf(out + used, cap - used, "  Filter: %s", filterbuf);
        host_status_append_window_degraded(h, ae, out, cap);
      }
      else {
        const char *sess = ae->session_id ? ae->session_id : "";
        const char *status = ae->status ? ae->status : "";
        const char *agent = ae->agent && ae->agent[0] ? ae->agent : "-";
        char modelbuf[320];
        size_t used;

        if (ae->model && ae->model[0]) {
          if (ae->provider && ae->provider[0])
            snprintf(modelbuf, sizeof(modelbuf), "%s/%s", ae->provider,
                     ae->model);
          else
            snprintf(modelbuf, sizeof(modelbuf), "%s", ae->model);
        }
        else
          snprintf(modelbuf, sizeof(modelbuf), "-");
        snprintf(out, cap, "status: %s", ae->title ? ae->title : "");
        used = strlen(out);
        if (sess[0] && used + 4 + strlen(sess) < cap) {
          snprintf(out + used, cap - used, "  %s", sess);
          used = strlen(out);
        }
        if (status[0] && used + 4 + strlen(status) < cap) {
          snprintf(out + used, cap - used, "  %s", status);
          used = strlen(out);
        }
        if (used + 10 + strlen(agent) < cap) {
          snprintf(out + used, cap - used, "  agent=%s", agent);
          used = strlen(out);
        }
        if (used + 10 + strlen(modelbuf) < cap) {
          snprintf(out + used, cap - used, "  model=%s", modelbuf);
          used = strlen(out);
        }
        if (ae->variant && ae->variant[0] &&
            used + 12 + strlen(ae->variant) < cap) {
          snprintf(out + used, cap - used, "  variant=%s", ae->variant);
          used = strlen(out);
        }
        host_status_append_window_degraded(h, ae, out, cap);
      }
      return;
    }
    svc_echo_suppressed = host_service_echo_suppressed(h, v);
    if (h->host_echo_suppress_active && !svc_echo_suppressed) {
      h->host_echo_suppress_active = 0;
      h->host_echo_suppress_text[0] = '\0';
    }
    search_prompt = v->prompt_active && v->prompt_kind &&
                    strcmp(v->prompt_kind, "search") == 0;
    if (v->prompt_active && (!search_prompt || log_safe)) {
      const char *kind = v->prompt_kind ? v->prompt_kind : "prompt";
      const char *text = v->prompt_text ? v->prompt_text : "";

      if (strcmp(kind, "search") == 0)
        snprintf(out, cap, "%s: %s",
                 v->search_backward ? "search backward" : "search forward",
                 text);
      else
        snprintf(out, cap, "%s: %s", kind, text);
    }
    else if (!svc_echo_suppressed && v->echo && v->echo[0] != '\0')
      snprintf(out, cap, "%s", v->echo);
    else if (v->status && v->status[0] != '\0' &&
             !(svc_echo_suppressed &&
               strncmp(v->status, "echo: ", 6) == 0)) {
      if (log_safe)
        snprintf(out, cap, "%s", v->status);
      else if (strncmp(v->status, "status: ", 8) != 0)
        snprintf(out, cap, "%s", v->status);
    }
    else if (svc_echo_suppressed && log_safe)
      snprintf(out, cap, "status: %s",
               ae && ae->buffer_name && ae->buffer_name[0]
                   ? ae->buffer_name
                   : (ae && ae->title ? ae->title : ""));
    else if (log_safe)
      snprintf(out, cap, "status: (no buffer)");
    if (ae && host_entry_is_editable(ae) && ae->modified_on_disk) {
      size_t used;

      if (!out[0]) {
        const char *nm = ae->buffer_name && ae->buffer_name[0]
                             ? ae->buffer_name
                             : (ae->title ? ae->title : "");

        snprintf(out, cap, "status: %s", nm);
      }
      used = strlen(out);
      if (used + 24 < cap)
        snprintf(out + used, cap - used, "  [modified on disk]");
    }
    host_status_append_window_degraded(h, ae, out, cap);
    return;
  }
  if (host_utility_on_active_pane(h) && !host_prompt_focused(h)) {
    if (log_safe && host_utility_status_text(h, out, cap, log_safe))
      return;
    if (!log_safe)
      return;
  }
  if (host_messages_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_messages_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_attention_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_attention_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_describe_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_describe_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_about_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_about_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_test_buf_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_test_buf_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_describe_command_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_describe_command_status_text(h, out, cap, log_safe);
    return;
  }
  if (host_describe_bindings_active(h) && !host_prompt_focused(h)) {
    if (log_safe)
      host_describe_bindings_status_text(h, out, cap, log_safe);
    return;
  }
  if (slice_prompt_active(h->core) &&
      !(strcmp(slice_prompt_kind(h->core), "search") == 0 && !log_safe)) {
    const char *kind = slice_prompt_kind(h->core);
    const char *text = slice_prompt_text(h->core);

    if (strcmp(kind, "search") == 0)
      snprintf(out, cap, "search forward: %s", text ? text : "");
    else
      snprintf(out, cap, "%s: %s", kind ? kind : "prompt", text ? text : "");
  }
  else if (slice_echo(h->core)[0] != '\0')
    snprintf(out, cap, "%s", slice_echo(h->core));
  else if (slice_current_index(h->core) >= 0) {
    int line;
    int col;

    core_cursor_line_col(h, &line, &col);
    snprintf(out, cap, "status: %s  L%d:%d",
             slice_current_name(h->core), line + 1, col + 1);
  }
  else
    snprintf(out, cap, "status: (no buffer)");
}


static void build_status(Host *h, char *out, size_t cap, int log_safe) {
  build_status_raw(h, out, cap, log_safe);
  host_status_append_pending(h, out, cap);
}


void draw_buffer_rows(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  char doc[HOST_SYNTAX_DOC_MAX];
  int r;
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int y0 = h->content_top;
  int x1 = b->w - h->margin_px;
  int y1 = h->status_top;
  HostScrollbarGeom gv;
  HostScrollbarGeom gh;
  int has_v;
  int has_h;
  int text_x1;
  int total;
  int max_x;

  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const char *name;
    SyntaxLang lang;
    const ServiceViewEntry *ae = service_active_entry(v);
    int gutter_cols;
    int gutter_lines;
    int number_width;
    int gutter_left;
    int gutter_right;
    int gutter_bottom;
    int text_x0;
    int content_bottom;
    int active_line = -1;
    HostOccurrenceState occ;
    HostSearchBarState search_bar;
    int search_bar_target = 0;

    if (!v->has_buffer)
      return;
    name = v->buffer_name ? v->buffer_name : "";
    lang = ae ? host_entry_effective_language(h, ae)
              : host_view_buffer_effective_language(h, v);
    if (h->windowed_on && ae)
      snprintf(doc, sizeof(doc), "buf:%s|rev=%d", name,
               service_entry_content_revision(ae));
    else
      snprintf(doc, sizeof(doc), "buf:%s", name);
    gutter_cols = host_service_local_gutter_cols(h, v);
    if (ae)
      gutter_lines = host_entry_line_count_for_gutter(h, ae);
    else if (v->has_buffer_text && v->buffer_text)
      gutter_lines = count_lines(v->buffer_text, strlen(v->buffer_text));
    else
      gutter_lines = v->n_visible > 0 ? v->n_visible : 1;
    number_width = host_gutter_number_width(gutter_lines);
    gutter_left = h->margin_px;
    gutter_right = gutter_cols > 0
        ? gutter_left + (int)llround((double)gutter_cols * h->cell_w)
        : gutter_left;
    text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
    content_bottom = h->content_top + h->vis_rows * h->line_h;
    if (content_bottom > h->status_top)
      content_bottom = h->status_top;
    gutter_bottom = h->content_top +
        host_gutter_content_rows(gutter_lines, h->scroll_top,
                                 h->vis_rows) * h->line_h;
    if (gutter_bottom > content_bottom)
      gutter_bottom = content_bottom;
    if (gutter_cols > 0) {
      (void)host_service_cursor_display_col(h, v, ae, &active_line, NULL,
                                            NULL);
      host_log_gutter(h, "service", "", name, gutter_lines, number_width,
                      gutter_cols, gutter_left, gutter_right, text_x0,
                      h->content_top, h->scroll_top,
                      h->scroll_left > 0 ? h->scroll_left : 0, active_line, 1);
      if (gutter_bottom > h->content_top)
        buf_fill_color(b, gutter_left, h->content_top, gutter_right,
                       gutter_bottom, pal->gutter_bg);
    }
    memset(&gv, 0, sizeof(gv));
    memset(&gh, 0, sizeof(gh));
    if (h->windowed_on && ae)
      total = service_entry_line_count(ae);
    else if (v->has_buffer_text && v->buffer_text)
      total = count_lines(v->buffer_text, strlen(v->buffer_text));
    else
      total = v->n_visible;
    has_v = host_sb_v_geom(s, x0, y0, x1, y1, total, h->vis_rows,
                           h->scroll_top, 0, 0, &gv);
    text_x1 = x1;
    if (has_v) {
      text_x1 = x1 - SCROLLBAR_W_LOGICAL * s;
      if (text_x1 < text_x0 + s)
        text_x1 = x1;
    }
    max_x = host_service_local_max_scroll_x(h, v);
    has_h = host_sb_h_geom(s, x0, y0, text_x1, y1, max_x, h->vis_cols,
                           h->scroll_left, &gh);
    memset(&occ, 0, sizeof(occ));
    memset(&search_bar, 0, sizeof(search_bar));
    (void)host_search_bar_state(h, &search_bar);
    search_bar_target = search_bar.active && ae && host_entry_is_text_editable(ae);
    if (ae && host_entry_is_text_editable(ae) && !search_bar_target)
      (void)host_occurrence_prepare_service(h, ae, v, h->scroll_top,
                                            h->vis_rows, &occ);
    if (!ae || host_entry_is_text_editable(ae)) {
      char rkey[HOST_RULER_KEY_CAP];
      const char *rid = ae && ae->id ? ae->id : (name ? name : "");
      HostRulerOptions ro;
      HostRulerGeom rg;

      snprintf(rkey, sizeof(rkey), "svc:%s", rid);
      host_ruler_options_resolve(h, rkey, &ro);
      if (host_ruler_geometry(&ro,
                              h->scroll_left > 0 ? h->scroll_left : 0,
                              host_service_local_content_cols(h, v),
                              text_x0, text_x1, h->cell_w, s,
                              h->content_top, content_bottom, &rg))
        host_draw_ruler(h, b, &rg);
    }
    if (h->windowed_on && ae && ae->has_window) {
      for (r = 0; r < h->vis_rows; r++) {
        int line_index = h->scroll_top + r;
        const char *line = host_entry_line_for_render(h, ae, line_index);
        size_t line_len;
        const SyntaxSpan *spans = NULL;
        int n_spans = 0;
        int row_y = h->content_top + r * h->line_h;
        double baseline = (double)row_y + (double)h->ascent_px;
        HostSearchBarLine is_line;
        int is_start = 0;
        int is_has_start = 0;
        HostColor outline_fg = pal->text_primary;
        int outline_colored = 0;

        memset(&is_line, 0, sizeof(is_line));
        if (!line) {
          if (line_index < 0 || line_index >= total)
            continue;
          h->window_missing_rows++;
          h->window_render_payload += 3;
          draw_text_run(h, b, "\xe2\x80\xa6", 3, (double)text_x0,
                        baseline, text_x0, h->content_top, text_x1,
                        h->status_top, pal->text_dim, 0);
          continue;
        }
        line_len = strlen(line);
        if (gutter_cols > 0) {
          int row_bottom = row_y + h->line_h;

          if (row_bottom > content_bottom)
            row_bottom = content_bottom;
          if (line_index == active_line && row_bottom > row_y)
            buf_fill_color(b, gutter_left, row_y, gutter_right, row_bottom,
                           pal->gutter_active_bg);
          if (!host_gutter_line_blank(line, line_len))
            host_draw_gutter_number(h, b, gutter_left, gutter_right,
                                    number_width, line_index + 1, row_y,
                                    h->content_top, content_bottom,
                                    line_index == active_line
                                        ? pal->gutter_active_fg
                                        : pal->gutter_fg);
        }
        h->window_render_payload += line_len;
        if (occ.active)
          host_occurrence_draw_line(h, b, &occ, line_index, line, line_len,
                                    text_x0, row_y,
                                    h->scroll_left > 0 ? h->scroll_left : 0,
                                    text_x0, text_x1);
        if (ae && host_entry_is_output(ae)) {
          int sel0 = 0;
          int sel1 = 0;

          if (host_service_selection_line(h, ae, v, line_index, line,
                                          line_len, &sel0, &sel1))
            host_draw_selection_span(h, b, text_x0, row_y, h->line_h,
                                     h->scroll_left > 0 ? h->scroll_left : 0,
                                     text_x0, text_x1, sel0, sel1);
        }
        if (search_bar_target && search_bar.qlen > 0) {
          is_has_start = host_search_bar_service_line_start(h, v, ae,
                                                         line_index, &is_start);
          (void)host_search_bar_line_prepare(&search_bar, line_index, line,
                                          line_len, is_start, is_has_start,
                                          &is_line);
          host_search_bar_draw_line_bg(
              h, b, &search_bar, &is_line, line, line_len, text_x0, row_y,
              h->scroll_left > 0 ? h->scroll_left : 0, text_x0, text_x1);
        }
        {
          int ts_line = host_ts_take_line(h, line_index, line, line_len,
                                          &spans, &n_spans);

          if (!ts_line)
            syntax_fetch_line(h, doc, lang, line_index, line, line_len, &spans,
                              &n_spans);
          if (lang == SYN_LANG_OUTLINE)
            outline_colored = host_outline_line_color(h, line, line_len,
                                                      &outline_fg);
          if (outline_colored)
            draw_expanded_line_colored(h, b, line, line_len, (double)text_x0,
                                       baseline, text_x0, h->content_top,
                                       text_x1, h->status_top, 1, spans,
                                       n_spans, ts_line,
                                       h->scroll_left > 0 ? h->scroll_left : 0,
                                       outline_fg);
          else
            draw_expanded_line(h, b, line, line_len, (double)text_x0,
                               baseline, text_x0, h->content_top, text_x1,
                               h->status_top, 1, spans, n_spans, ts_line,
                               h->scroll_left > 0 ? h->scroll_left : 0);
        }
        if (search_bar_target && is_line.has_current)
          host_search_bar_draw_line_current_text(
              h, b, &is_line, line, line_len, text_x0, baseline,
              h->scroll_left > 0 ? h->scroll_left : 0, text_x0, text_x1,
              row_y);
      }
      if (gutter_cols > 0 && gutter_bottom > h->content_top &&
          gutter_right > gutter_left) {
        int bx0 = gutter_right - s;

        if (bx0 < gutter_left)
          bx0 = gutter_left;
        buf_fill_color(b, bx0, h->content_top, gutter_right, gutter_bottom,
                       pal->gutter_border);
      }
      if (has_v)
        host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_SERVICE_LOCAL, "");
      if (has_h)
        host_draw_scrollbar(h, b, &gh, HOST_SB_TARGET_SERVICE_LOCAL, "");
      return;
    }
    for (r = 0; r < h->vis_rows; r++) {
      int line_index = h->scroll_top + r;
      const char *line;
      size_t line_len;
      const SyntaxSpan *spans = NULL;
      int n_spans = 0;
      int row_y = h->content_top + r * h->line_h;
      double baseline = (double)row_y + (double)h->ascent_px;
      HostSearchBarLine is_line;
      int is_start = 0;
      int is_has_start = 0;
      HostColor outline_fg = pal->text_primary;
      int outline_colored = 0;

      memset(&is_line, 0, sizeof(is_line));
      if (line_index < 0 || line_index >= v->n_visible)
        continue;
      line = v->visible_lines[line_index] ? v->visible_lines[line_index] : "";
      line_len = strlen(line);
      if (gutter_cols > 0) {
        int row_bottom = row_y + h->line_h;

        if (row_bottom > content_bottom)
          row_bottom = content_bottom;
        if (line_index == active_line && row_bottom > row_y)
          buf_fill_color(b, gutter_left, row_y, gutter_right, row_bottom,
                         pal->gutter_active_bg);
        if (!host_gutter_line_blank(line, line_len))
          host_draw_gutter_number(h, b, gutter_left, gutter_right,
                                  number_width, line_index + 1, row_y,
                                  h->content_top, content_bottom,
                                  line_index == active_line
                                      ? pal->gutter_active_fg
                                      : pal->gutter_fg);
      }
      if (occ.active)
        host_occurrence_draw_line(h, b, &occ, line_index, line, line_len,
                                  text_x0, row_y,
                                  h->scroll_left > 0 ? h->scroll_left : 0,
                                  text_x0, text_x1);
      if (ae && host_entry_is_output(ae)) {
        int sel0 = 0;
        int sel1 = 0;

        if (host_service_selection_line(h, ae, v, line_index, line,
                                        line_len, &sel0, &sel1))
          host_draw_selection_span(h, b, text_x0, row_y, h->line_h,
                                   h->scroll_left > 0 ? h->scroll_left : 0,
                                   text_x0, text_x1, sel0, sel1);
      }
      if (search_bar_target && search_bar.qlen > 0) {
        is_has_start = host_search_bar_service_line_start(h, v, ae, line_index,
                                                       &is_start);
        (void)host_search_bar_line_prepare(&search_bar, line_index, line, line_len,
                                        is_start, is_has_start, &is_line);
        host_search_bar_draw_line_bg(
            h, b, &search_bar, &is_line, line, line_len, text_x0, row_y,
            h->scroll_left > 0 ? h->scroll_left : 0, text_x0, text_x1);
      }
      {
        int ts_line = host_ts_take_line(h, line_index, line, line_len, &spans,
                                        &n_spans);

        if (!ts_line)
          syntax_fetch_line(h, doc, lang, line_index, line, line_len, &spans,
                            &n_spans);
        if (lang == SYN_LANG_OUTLINE)
          outline_colored = host_outline_line_color(h, line, line_len,
                                                    &outline_fg);
        if (outline_colored)
          draw_expanded_line_colored(h, b, line, line_len, (double)text_x0,
                                     baseline, text_x0, h->content_top,
                                     text_x1, h->status_top, 1, spans,
                                     n_spans, ts_line,
                                     h->scroll_left > 0 ? h->scroll_left : 0,
                                     outline_fg);
        else
          draw_expanded_line(h, b, line, line_len, (double)text_x0,
                             baseline, text_x0, h->content_top, text_x1,
                             h->status_top, 1, spans, n_spans, ts_line,
                             h->scroll_left > 0 ? h->scroll_left : 0);
      }
      if (search_bar_target && is_line.has_current)
        host_search_bar_draw_line_current_text(
            h, b, &is_line, line, line_len, text_x0, baseline,
            h->scroll_left > 0 ? h->scroll_left : 0, text_x0, text_x1,
            row_y);
    }
    if (gutter_cols > 0 && gutter_bottom > h->content_top &&
        gutter_right > gutter_left) {
      int bx0 = gutter_right - s;

      if (bx0 < gutter_left)
        bx0 = gutter_left;
      buf_fill_color(b, bx0, h->content_top, gutter_right, gutter_bottom,
                     pal->gutter_border);
    }
    if (has_v)
      host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_SERVICE_LOCAL, "");
    if (has_h)
      host_draw_scrollbar(h, b, &gh, HOST_SB_TARGET_SERVICE_LOCAL, "");
    return;
  }
  if (slice_current_index(h->core) < 0)
    return;
  {
    const char *name = slice_current_name(h->core);
    SyntaxLang lang = host_core_effective_language(h);
    const char *text = slice_current_text(h->core);
    size_t len = strlen(text);
    int gutter_cols = host_core_gutter_cols(h);
    int gutter_lines = host_core_line_count(h);
    int number_width = host_gutter_number_width(gutter_lines);
    int gutter_left = h->margin_px;
    int gutter_right = gutter_cols > 0
        ? gutter_left + (int)llround((double)gutter_cols * h->cell_w)
        : gutter_left;
    int gutter_bottom;
    int text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
    int content_bottom = h->content_top + h->vis_rows * h->line_h;
    int active_line = 0;
    int active_col = 0;
    HostOccurrenceState occ;
    HostSearchBarState search_bar;
    int search_bar_target = 0;

    memset(&occ, 0, sizeof(occ));
    memset(&search_bar, 0, sizeof(search_bar));
    (void)host_search_bar_state(h, &search_bar);
    search_bar_target = search_bar.active;
    if (content_bottom > h->status_top)
      content_bottom = h->status_top;
    gutter_bottom = h->content_top +
        host_gutter_content_rows(gutter_lines, h->scroll_top,
                                 h->vis_rows) * h->line_h;
    if (gutter_bottom > content_bottom)
      gutter_bottom = content_bottom;
    core_cursor_line_col(h, &active_line, &active_col);
    if (gutter_cols > 0) {
      host_log_gutter(h, "core", "", name ? name : "", gutter_lines,
                      number_width, gutter_cols, gutter_left, gutter_right,
                      text_x0, h->content_top, h->scroll_top,
                      h->scroll_left > 0 ? h->scroll_left : 0, active_line, 1);
      if (gutter_bottom > h->content_top)
        buf_fill_color(b, gutter_left, h->content_top, gutter_right,
                       gutter_bottom, pal->gutter_bg);
    }
    snprintf(doc, sizeof(doc), "core:%s", name ? name : "");
    memset(&gv, 0, sizeof(gv));
    memset(&gh, 0, sizeof(gh));
    total = count_lines(text, len);
    has_v = host_sb_v_geom(s, x0, y0, x1, y1, total, h->vis_rows,
                           h->scroll_top, 0, 0, &gv);
    text_x1 = x1;
    if (has_v) {
      text_x1 = x1 - SCROLLBAR_W_LOGICAL * s;
      if (text_x1 < x0 + s)
        text_x1 = x1;
    }
    max_x = host_core_max_scroll_x(h);
    has_h = host_sb_h_geom(s, x0, y0, text_x1, y1, max_x, h->vis_cols,
                           h->scroll_left, &gh);
    if (!search_bar_target)
      (void)host_occurrence_prepare_core(h, h->scroll_top, h->vis_rows, &occ);
    {
      char rkey[HOST_RULER_KEY_CAP];
      HostRulerOptions ro;
      HostRulerGeom rg;

      snprintf(rkey, sizeof(rkey), "core:%s", name ? name : "");
      host_ruler_options_resolve(h, rkey, &ro);
      if (host_ruler_geometry(&ro,
                              h->scroll_left > 0 ? h->scroll_left : 0,
                              host_core_content_cols(h), text_x0, text_x1,
                              h->cell_w, s, h->content_top, content_bottom,
                              &rg))
        host_draw_ruler(h, b, &rg);
    }
    for (r = 0; r < h->vis_rows; r++) {
      int line_index = h->scroll_top + r;
      size_t start;
      size_t end;
      const SyntaxSpan *spans = NULL;
      int n_spans = 0;
      int row_y = h->content_top + r * h->line_h;
      double baseline = (double)row_y + (double)h->ascent_px;
      size_t line_len;
      HostSearchBarLine is_line;
      HostColor outline_fg = pal->text_primary;
      int outline_colored = 0;

      memset(&is_line, 0, sizeof(is_line));
      line_bounds(text, len, line_index, &start, &end);
      if (start >= len && line_index > 0)
        continue;
      line_len = end - start;
      if (gutter_cols > 0) {
        int row_bottom = row_y + h->line_h;

        if (row_bottom > content_bottom)
          row_bottom = content_bottom;
        if (line_index == active_line && row_bottom > row_y)
          buf_fill_color(b, gutter_left, row_y, gutter_right, row_bottom,
                         pal->gutter_active_bg);
        if (!host_gutter_line_blank(text + start, line_len))
          host_draw_gutter_number(h, b, gutter_left, gutter_right,
                                  number_width, line_index + 1, row_y,
                                  h->content_top, content_bottom,
                                  line_index == active_line
                                      ? pal->gutter_active_fg
                                      : pal->gutter_fg);
      }
      if (occ.active)
        host_occurrence_draw_line(h, b, &occ, line_index, text + start,
                                  line_len, text_x0, row_y,
                                  h->scroll_left > 0 ? h->scroll_left : 0,
                                  text_x0, text_x1);
      {
        int sel0 = 0;
        int sel1 = 0;

        if (host_core_selection_line(h, line_index, text + start,
                                     end - start, &sel0, &sel1))
          host_draw_selection_span(h, b, text_x0, row_y, h->line_h,
                                   h->scroll_left > 0 ? h->scroll_left : 0,
                                   text_x0, text_x1, sel0, sel1);
      }
      if (search_bar_target && search_bar.qlen > 0) {
        (void)host_search_bar_line_prepare(&search_bar, line_index, text + start,
                                        line_len, (int)start, 1, &is_line);
        host_search_bar_draw_line_bg(
            h, b, &search_bar, &is_line, text + start, line_len, text_x0,
            row_y, h->scroll_left > 0 ? h->scroll_left : 0, text_x0,
            text_x1);
      }
      {
        int ts_line = host_ts_take_line(h, line_index, text + start,
                                        end - start, &spans, &n_spans);

        if (!ts_line)
          syntax_fetch_line(h, doc, lang, line_index, text + start,
                            end - start, &spans, &n_spans);
        if (lang == SYN_LANG_OUTLINE)
          outline_colored = host_outline_line_color(h, text + start, end - start,
                                                    &outline_fg);
        if (outline_colored)
          draw_expanded_line_colored(h, b, text + start, end - start,
                                     (double)text_x0, baseline, text_x0,
                                     h->content_top, text_x1, h->status_top,
                                     1, spans, n_spans, ts_line,
                                     h->scroll_left > 0 ? h->scroll_left : 0,
                                     outline_fg);
        else
          draw_expanded_line(h, b, text + start, end - start,
                             (double)text_x0, baseline, text_x0,
                             h->content_top, text_x1, h->status_top,
                             1, spans, n_spans, ts_line,
                             h->scroll_left > 0 ? h->scroll_left : 0);
      }
      if (search_bar_target && is_line.has_current)
        host_search_bar_draw_line_current_text(
            h, b, &is_line, text + start, line_len, text_x0, baseline,
            h->scroll_left > 0 ? h->scroll_left : 0, text_x0, text_x1,
            row_y);
    }
    if (gutter_cols > 0 && gutter_bottom > h->content_top &&
        gutter_right > gutter_left) {
      int bx0 = gutter_right - s;

      if (bx0 < gutter_left)
        bx0 = gutter_left;
      buf_fill_color(b, bx0, h->content_top, gutter_right, gutter_bottom,
                     pal->gutter_border);
    }
    if (has_v)
      host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_CORE, "");
    if (has_h)
      host_draw_scrollbar(h, b, &gh, HOST_SB_TARGET_CORE, "");
  }
}


void draw_cursor(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  int line;
  int col;
  int s = h->scale > 0 ? h->scale : 1;
  int y;
  int x;
  int cw;

  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    int poff = -1;
    int pcol = 0;

    if (!v->has_buffer) {
      h->cursor_x = 0;
      h->cursor_y = 0;
      h->cursor_display_col = 0;
      h->cursor_point_offset = -1;
      h->cursor_point_col = 0;
      return;
    }
    col = host_service_cursor_display_col(h, v, service_active_entry(v),
                                          &line, &poff, &pcol);
    h->cursor_x = col;
    h->cursor_y = line;
    h->cursor_display_col = col;
    h->cursor_point_offset = poff;
    h->cursor_point_col = pcol;
  }
  else {
    if (!h->core || slice_current_index(h->core) < 0) {
      h->cursor_x = 0;
      h->cursor_y = 0;
      h->cursor_display_col = 0;
      h->cursor_point_offset = -1;
      h->cursor_point_col = 0;
      return;
    }
    core_cursor_line_col(h, &line, &col);
    h->cursor_x = col;
    h->cursor_y = line;
    h->cursor_display_col = col;
    h->cursor_point_offset = (int)slice_point(h->core);
    h->cursor_point_col = col;
  }
  {
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
    int scroll_x = h->scroll_left > 0 ? h->scroll_left : 0;
    int gutter_cols = h->svc ? host_service_local_gutter_cols(h, v)
                             : host_core_gutter_cols(h);
    int cols = h->svc ? host_service_local_content_cols(h, v)
                      : host_core_content_cols(h);
    int text_x0 = host_gutter_text_x0(h, h->margin_px, gutter_cols);
    int ux0 = gutter_cols > 0
        ? h->margin_px + (int)llround((double)gutter_cols * h->cell_w)
        : h->margin_px;

    if (line < h->scroll_top || line >= h->scroll_top + h->vis_rows)
      return;
    {
      int uy = h->content_top + (line - h->scroll_top + 1) * h->line_h - s;

      if (uy < h->content_top + (line - h->scroll_top) * h->line_h)
        uy = h->content_top + (line - h->scroll_top) * h->line_h;
      /* Core-local active-line underline uses the cursor/gutter-active orange. */
      buf_fill_color(b, ux0, uy, b->w - h->margin_px, uy + s,
                     host_active_line_color(pal, 1));
    }
    if (col < scroll_x || col >= scroll_x + cols)
      return;
    x = text_x0 + (int)llround((double)(col - scroll_x) * h->cell_w);
    y = h->content_top + (line - h->scroll_top) * h->line_h;
    cw = 2 * s;
    if (cw < 2)
      cw = 2;
    /* Core-local cursor block matches the active-line/gutter-active orange. */
    buf_fill_color(b, x, y + s, x + cw, y + h->line_h - s, pal->cursor);
  }
}


void host_build_status(Host *h, char *out, size_t cap) {
  build_status(h, out, cap, 0);
  host_prompt_display_cleanup(h, out, cap);
}


void draw_status(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  char status[1200];
  char log_status[1200];
  int bar_h = h->line_h > 0 ? h->line_h : h->ascent_px;
  int bar_y = 0;
  int bar_bottom = bar_h;
  int text_x1;
  double baseline = (double)h->ascent_px;
  int echo_kind = h->host_echo_kind;
  int echo_hot = echo_kind == HOST_ECHO_YELL &&
                 h->host_echo_hot_until_ms > 0.0 &&
                 now_ms() < h->host_echo_hot_until_ms;
  /* Bred `--clr-text` (primary), distinct from the text_dim echo-area rule
   * so underscores/descenders at the bottom of glyphs stay legible. */
  HostColor status_fg = pal->text_primary;
  HostColor yell_error = pal->syntax[SYN_ERROR];

  if (bar_bottom > b->h)
    bar_bottom = b->h;
  if (host_prompt_focused(h) && !host_prompt_is_execute_picker(h)) {
    buf_fill_color(b, 0, bar_y, b->w, bar_bottom, pal->prompt_bg);
    if (bar_bottom - h->scale >= bar_y)
      buf_fill_color(b, 0, bar_bottom - h->scale, b->w, bar_bottom,
                     pal->prompt_border);
  }
  else {
    buf_fill_color(b, 0, bar_y, b->w, bar_bottom, pal->status_bg);
    if (bar_bottom - h->scale >= bar_y)
      buf_fill_color(b, 0, bar_bottom - h->scale, b->w, bar_bottom,
                     pal->pane_divider);
  }
  /* Trich-like say/yell status overlay: a yell is red text until the next
   * key/text/command/say, and its first 2s put an inverted red highlight
   * just behind the yell text (fixed native status height, bold emphasis, no
   * layout shift; the rest of the status bar keeps its normal fill). */
  if (echo_kind == HOST_ECHO_YELL && echo_hot) {
    status_fg = pal->text_emph;
  }
  else if (echo_kind == HOST_ECHO_YELL) {
    status_fg = yell_error;
  }
  else if (echo_kind == HOST_ECHO_SAY) {
    status_fg = pal->text_emph;
  }
  build_status(h, status, sizeof(status), 0);
  host_prompt_display_cleanup(h, status, sizeof(status));
  build_status(h, log_status, sizeof(log_status), 1);
  if (h->host_describe_status[0] && !host_prompt_focused(h) &&
      !host_describe_key_view_active(h)) {
    size_t used = strlen(status);
    size_t log_used = strlen(log_status);
    char dbuf[256];

    log_escape_text(h->host_describe_status, dbuf, sizeof(dbuf));
    if (used + strlen(dbuf) + 24 < sizeof(status))
      snprintf(status + used, sizeof(status) - used,
               "  [describe_key: %s]", dbuf);
    if (log_used + strlen(dbuf) + 24 < sizeof(log_status))
      snprintf(log_status + log_used, sizeof(log_status) - log_used,
               "  [describe_key: %s]", dbuf);
  }
  text_x1 = b->w - h->margin_px;
  if (h->host_topbar_clock_shown) {
    double cxl, cyl, cwl, chl;

    if (host_topbar_clock_geom(h, &cxl, &cyl, &cwl, &chl)) {
      int cs = h->scale > 0 ? h->scale : 1;
      int gap_px = (int)ceil((double)WINDOW_CTRL_GAP_LOGICAL *
                             host_font_zoom_scale(h) * (double)cs);
      int limit = (int)floor(cxl * (double)cs) - gap_px;

      if (limit < h->margin_px)
        limit = h->margin_px;
      if (limit < text_x1)
        text_x1 = limit;
    }
  }
  if (echo_hot) {
    int scale = h->scale > 0 ? h->scale : 1;
    int cols = display_width_segment(status, strlen(status), NULL);
    int pad = 2 * scale;
    int hx0 = h->margin_px - pad;
    int hx1 = h->margin_px +
              (int)llround((double)cols * h->cell_w) + pad;
    int glyph_h = bar_bottom - bar_y;
    int vpad;

    if (h->face && h->face->size &&
        h->face->size->metrics.height > 0)
      glyph_h = (int)llround((double)h->face->size->metrics.height / 64.0);
    if (glyph_h < scale)
      glyph_h = scale;
    if (glyph_h > bar_bottom - bar_y)
      glyph_h = bar_bottom - bar_y;
    vpad = (bar_bottom - bar_y - glyph_h) / 2;
    if (hx0 < 0)
      hx0 = 0;
    if (hx1 > text_x1)
      hx1 = text_x1;
    if (hx1 > hx0 && bar_bottom - vpad > bar_y + vpad)
      buf_fill_color(b, hx0, bar_y + vpad, hx1, bar_bottom - vpad,
                     yell_error);
  }
  if (h->svc ||
      (h->core && (host_describe_active(h) || host_about_active(h) ||
                   host_test_buf_active(h) ||
                   host_describe_command_active(h) ||
                   host_describe_bindings_active(h) ||
                   host_utility_on_active_pane(h) ||
                   h->host_shrug_active ||
                   h->pending_prefix[0] != '\0' ||
                   h->host_echo_kind != HOST_ECHO_NONE))) {
    char esc[2048];

    if (h->opt.quiet_log == 0 && h->opt.dev_log == 0) {
      log_escape_text_limit(log_status, esc, sizeof(esc), 1000);
      if (strcmp(host_theme_family_name(h), "modern") == 0)
        printf("info host_status text=\"%s\" theme=%s palette=%s mode=%s\n",
               esc, host_theme_name(h), host_theme_family_name(h),
               host_theme_mode_name(h));
      else
        printf("info host_status text=\"%s\" theme=%s\n", esc,
               host_theme_name(h));
      fflush(stdout);
    }
  }
  if (echo_hot)
    draw_text_run_scaled(h, b, status, strlen(status),
                         (double)h->margin_px, baseline, 1.0, 1,
                         h->margin_px, bar_y, text_x1, bar_bottom,
                         status_fg);
  else
    draw_text_run(h, b, status, strlen(status), (double)h->margin_px,
                  baseline, h->margin_px, bar_y, text_x1, bar_bottom,
                  status_fg, 0);
}


/* ---------- keyboard / xkbcommon ---------- */

static void load_compose_table(Host *h) {
  const char *locale;
  const char *candidates[4];
  int n = 0;
  int i;
  struct xkb_compose_table *table = NULL;

  if (h->compose_table)
    xkb_compose_table_unref(h->compose_table);
  h->compose_table = NULL;
  if (h->compose_state) {
    xkb_compose_state_unref(h->compose_state);
    h->compose_state = NULL;
  }
  if (!h->xkb_context)
    return;
  locale = setlocale(LC_ALL, NULL);
  if (locale && *locale && strcmp(locale, "C") != 0)
    candidates[n++] = locale;
  candidates[n++] = "C.UTF-8";
  candidates[n++] = "en_US.UTF-8";
  candidates[n++] = "C";
  for (i = 0; i < n; i++) {
    table = xkb_compose_table_new_from_locale(
        h->xkb_context, candidates[i], XKB_COMPOSE_COMPILE_NO_FLAGS);
    if (table) {
      h->compose_table = table;
      h->compose_state = xkb_compose_state_new(table, XKB_COMPOSE_STATE_NO_FLAGS);
      printf("info compose_locale=%s compose=%s\n", candidates[i],
             h->compose_state ? "ok" : "unavailable");
      fflush(stdout);
      return;
    }
  }
  printf("info compose_locale=none compose=unavailable\n");
  fflush(stdout);
}


int host_ensure_xkb_keymap(Host *h) {
  if (!h)
    return 0;
  if (h->xkb_state && h->xkb_keymap)
    return 1;
  if (!h->xkb_context)
    h->xkb_context = xkb_context_new(XKB_CONTEXT_NO_FLAGS);
  if (!h->xkb_context)
    return 0;
  if (!h->xkb_keymap) {
    h->xkb_keymap = xkb_keymap_new_from_names(
        h->xkb_context, NULL, XKB_KEYMAP_COMPILE_NO_FLAGS);
  }
  if (!h->xkb_keymap) {
    fprintf(stderr, "host: default xkb keymap compile failed\n");
    return 0;
  }
  if (!h->xkb_state)
    h->xkb_state = xkb_state_new(h->xkb_keymap);
  if (!h->xkb_state) {
    fprintf(stderr, "host: xkb_state_new failed\n");
    return 0;
  }
  load_compose_table(h);
  printf("info keyboard_keymap source=script_default\n");
  fflush(stdout);
  return 1;
}


static void keyboard_keymap(void *data, struct wl_keyboard *keyboard,
                            uint32_t format, int32_t fd, uint32_t size) {
  Host *h = data;
  char *map;
  char *text;

  (void)keyboard;
  if (format != WL_KEYBOARD_KEYMAP_FORMAT_XKB_V1) {
    close(fd);
    return;
  }
  map = mmap(NULL, size, PROT_READ, MAP_PRIVATE, fd, 0);
  close(fd);
  if (map == MAP_FAILED) {
    fprintf(stderr, "host: keymap mmap failed: %s\n", strerror(errno));
    return;
  }
  text = malloc((size_t)size + 1);
  if (!text) {
    munmap(map, size);
    return;
  }
  memcpy(text, map, size);
  text[size] = '\0';
  munmap(map, size);

  if (!h->xkb_context)
    h->xkb_context = xkb_context_new(XKB_CONTEXT_NO_FLAGS);
  if (h->xkb_keymap) {
    xkb_keymap_unref(h->xkb_keymap);
    h->xkb_keymap = NULL;
  }
  if (h->xkb_state) {
    xkb_state_unref(h->xkb_state);
    h->xkb_state = NULL;
  }
  if (h->xkb_context)
    h->xkb_keymap = xkb_keymap_new_from_string(
        h->xkb_context, text, XKB_KEYMAP_FORMAT_TEXT_V1,
        XKB_KEYMAP_COMPILE_NO_FLAGS);
  free(text);
  if (!h->xkb_keymap) {
    fprintf(stderr, "host: xkb_keymap_new_from_string failed\n");
    return;
  }
  h->xkb_state = xkb_state_new(h->xkb_keymap);
  if (!h->xkb_state) {
    fprintf(stderr, "host: xkb_state_new failed\n");
    return;
  }
  if (!h->xkb_context)
    h->xkb_context = xkb_context_new(XKB_CONTEXT_NO_FLAGS);
  load_compose_table(h);
  printf("info keyboard_keymap size=%u\n", size);
  fflush(stdout);
}


static void keyboard_enter(void *data, struct wl_keyboard *keyboard,
                           uint32_t serial, struct wl_surface *surface,
                           struct wl_array *keys) {
  Host *h = data;

  (void)keyboard;
  (void)surface;
  (void)keys;
  h->keyboard_focused = 1;
  h->keyboard_enter_serial = serial;
  h->last_input_serial = serial;
  printf("info keyboard_enter serial=%u\n", serial);
  /* Publish selected text (or explicit --primary-text test override) as
   * PRIMARY while focused, publishing only when a selection/mark exists. */
  host_primary_on_focus(h, serial, "keyboard_enter");
  host_clipboard_on_focus(h, serial);
  fflush(stdout);
}


static void keyboard_leave(void *data, struct wl_keyboard *keyboard,
                           uint32_t serial, struct wl_surface *surface) {
  Host *h = data;

  (void)keyboard;
  (void)surface;
  h->keyboard_focused = 0;
  h->repeat_key = 0;
  host_pending_clear(h, "focus_loss");
  host_context_menu_cancel(h, "focus_lost", "keyboard_leave");
  host_pane_drag_cancel(h, "focus_loss");
  host_assist_drag_cancel(h, "focus_loss");
  host_window_move_cancel(h, "focus_loss");
  if (h->xkb_state)
    xkb_state_update_mask(h->xkb_state, 0, 0, 0, 0, 0, 0);
  host_axis_abort_motion(h, "leave");
  host_primary_on_unfocus(h, serial, "keyboard_leave");
  printf("info keyboard_leave serial=%u\n", serial);
  fflush(stdout);
}


static void keyboard_key(void *data, struct wl_keyboard *keyboard,
                         uint32_t serial, uint32_t time, uint32_t key,
                         uint32_t state) {
  Host *h = data;

  (void)keyboard;
  if (serial)
    h->last_input_serial = serial;
  (void)time;
  host_latency_source_push(h, HOST_LAT_SRC_WAYLAND);
  host_latency_input_begin(h, "key", 0);
  handle_key_event(h, key, state, 0);
  host_latency_input_end(h);
  host_latency_source_pop(h);
}


static void keyboard_modifiers(void *data, struct wl_keyboard *keyboard,
                               uint32_t serial, uint32_t mods_depressed,
                               uint32_t mods_latched, uint32_t mods_locked,
                               uint32_t group) {
  Host *h = data;

  (void)keyboard;
  (void)serial;
  if (h->xkb_state)
    xkb_state_update_mask(h->xkb_state, mods_depressed, mods_latched,
                          mods_locked, 0, 0, group);
  printf("info modifiers depressed=%u latched=%u locked=%u group=%u\n",
         mods_depressed, mods_latched, mods_locked, group);
  fflush(stdout);
}


static void keyboard_repeat_info(void *data, struct wl_keyboard *keyboard,
                                 int32_t rate, int32_t delay) {
  Host *h = data;

  (void)keyboard;
  h->repeat_rate = rate < 0 ? 0 : rate;
  h->repeat_delay = delay < 0 ? 0 : delay;
  printf("info keyboard_repeat rate=%d delay=%d\n", h->repeat_rate,
         h->repeat_delay);
  fflush(stdout);
}


const struct wl_keyboard_listener keyboard_listener = {
  .keymap = keyboard_keymap,
  .enter = keyboard_enter,
  .leave = keyboard_leave,
  .key = keyboard_key,
  .modifiers = keyboard_modifiers,
  .repeat_info = keyboard_repeat_info,
};


static int host_hscroll_to_pane(Host *h, const ServicePane *p, int x,
                                const char *source, const char *action) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  char pane_esc[128];
  char fields[256];
  int cols;
  int max_x;
  int old_x;
  int moved;
  int max_line_cols = 0;

  if (!h || !h->svc || !p || !p->id || !p->id[0])
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  ae = p->view ? service_view_find_entry(v, p->view) : NULL;
  cols = host_pane_content_cols_for(h, p, ae);
  max_x = host_pane_max_scroll_x_metrics(h, v, p, ae, &max_line_cols);
  old_x = host_pane_scroll_x_clamped(h, v, p, ae);
  if (x < 0)
    x = 0;
  if (x > max_x)
    x = max_x;
  moved = x != old_x;
  printf("info host_hscroll action=%s source=%s pane=%s x=%d old_x=%d "
         "max_x=%d viewport_cols=%d moved=%d max_line_cols=%d\n",
         action ? action : "scroll", source ? source : "", p->id, x,
         old_x, max_x, cols, moved, max_line_cols);
  fflush(stdout);
  if (!moved)
    return 0;
  if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"x\":%d",
           pane_esc, x);
  return host_send_window_request(h, "view-scroll", fields);
}


static int host_hscroll_by_pane(Host *h, const ServicePane *p, int delta,
                                const char *source, const char *action) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  int old_x;
  int target;

  if (!h || !h->svc || !p || !p->id || !p->id[0] || delta == 0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  ae = p->view ? service_view_find_entry(v, p->view) : NULL;
  old_x = host_pane_scroll_x_clamped(h, v, p, ae);
  target = old_x + delta;
  if (delta > 0 && target < old_x)
    target = 0x7fffffff;
  if (delta < 0 && target > old_x)
    target = -0x7fffffff;
  return host_hscroll_to_pane(h, p, target, source, action);
}


int host_hscroll_to(Host *h, int x, const char *source,
                           const char *action) {
  if (!h)
    return 0;
  if (host_special_on_active_pane(h) &&
      (host_options_active(h) || host_buffers_active(h) ||
       host_describe_active(h) || host_about_active(h) ||
       host_test_buf_active(h) ||
       host_describe_command_active(h) ||
       host_describe_bindings_active(h) || host_man_active(h) ||
       host_vc_active(h) || host_messages_active(h) ||
       host_attention_active(h) || host_docker_active(h)))
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v)
      return 0;
    if (v->n_panes > 0)
      return host_hscroll_to_pane(h, service_active_pane(v), x, source,
                                  action);
    {
      int maxw = 0;
      int max_x = host_service_local_max_scroll_x_metrics(h, v, &maxw);
      int old_x = h->scroll_left < 0 ? 0 : h->scroll_left;
      int cols = host_service_local_content_cols(h, v);
      int moved;

      if (old_x > max_x)
        old_x = max_x;
      if (x < 0)
        x = 0;
      if (x > max_x)
        x = max_x;
      moved = x != old_x;
      printf("info host_hscroll action=%s source=%s pane= x=%d old_x=%d "
             "max_x=%d viewport_cols=%d moved=%d max_line_cols=%d\n",
             action ? action : "scroll", source ? source : "", x, old_x,
             max_x, cols, moved, maxw);
      fflush(stdout);
      if (moved) {
        h->scroll_left = x;
        h->redraw_needed = 1;
      }
      return moved;
    }
  }
  if (!h->core)
    return 0;
  {
    int maxw = 0;
    int max_x = host_core_max_scroll_x_metrics(h, &maxw);
    int old_x = h->scroll_left < 0 ? 0 : h->scroll_left;
    int cols = host_core_content_cols(h);
    int moved;

    if (old_x > max_x)
      old_x = max_x;
    if (x < 0)
      x = 0;
    if (x > max_x)
      x = max_x;
    moved = x != old_x;
    printf("info host_hscroll action=%s source=%s pane=core x=%d old_x=%d "
           "max_x=%d viewport_cols=%d moved=%d max_line_cols=%d\n",
           action ? action : "scroll", source ? source : "", x, old_x, max_x,
           cols, moved, maxw);
    fflush(stdout);
    if (moved) {
      h->scroll_left = x;
      h->redraw_needed = 1;
    }
    return moved;
  }
}


int host_hscroll_by(Host *h, int delta, const char *source,
                           const char *action) {
  int old_x = 0;
  int target;

  if (!h || delta == 0)
    return 0;
  if (host_special_on_active_pane(h) &&
      (host_options_active(h) || host_buffers_active(h) ||
       host_describe_active(h) || host_about_active(h) ||
       host_test_buf_active(h) ||
       host_describe_command_active(h) ||
       host_describe_bindings_active(h) || host_man_active(h) ||
       host_vc_active(h) || host_messages_active(h) ||
       host_attention_active(h) || host_docker_active(h)))
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      const ServicePane *p = service_active_pane(v);
      const ServiceViewEntry *ae;

      if (!p || !p->id || !p->id[0])
        return 0;
      ae = p->view ? service_view_find_entry(v, p->view) : NULL;
      old_x = host_pane_scroll_x_clamped(h, v, p, ae);
    }
    else
      old_x = h->scroll_left < 0 ? 0 : h->scroll_left;
  }
  else if (h->core)
    old_x = h->scroll_left < 0 ? 0 : h->scroll_left;
  else
    return 0;
  target = old_x + delta;
  if (delta > 0 && target < old_x)
    target = 0x7fffffff;
  if (delta < 0 && target > old_x)
    target = -0x7fffffff;
  return host_hscroll_to(h, target, source, action);
}


static int host_hscroll_key(Host *h, const char *seq) {
  int page;

  if (!h || !seq)
    return 0;
  page = host_active_view_cols(h);
  if (page > 1)
    page--;
  if (strcmp(seq, "C-x ,") == 0) {
    (void)host_hscroll_by(h, -HOST_HSCROLL_STEP, "key", "scroll left");
    return 1;
  }
  if (strcmp(seq, "C-x .") == 0) {
    (void)host_hscroll_by(h, HOST_HSCROLL_STEP, "key", "scroll right");
    return 1;
  }
  if (strcmp(seq, "C-x {") == 0) {
    (void)host_hscroll_by(h, -page, "key", "scroll left page");
    return 1;
  }
  if (strcmp(seq, "C-x }") == 0) {
    (void)host_hscroll_by(h, page, "key", "scroll right page");
    return 1;
  }
  return 0;
}


int host_prompt_active(Host *h) {
  if (h->svc)
    return service_client_view(h->svc)->prompt_active;
  return h->core && slice_prompt_active(h->core);
}


static int host_slice_has_unbound_key(const SliceResult *res) {
  int i;

  if (!res)
    return 0;
  for (i = 0; i < res->neffects; i++)
    if (strcmp(res->effects[i].name, "unbound-key") == 0)
      return 1;
  return strcmp(res->command, "none") == 0;
}


static void host_core_log_apply(Host *h, const char *what, SliceResult *res) {
  printf("info core input=%s command=\"%s\" ok=%d point=%zu echo=\"%s\" "
         "prompt_active=%d\n",
         what, res->command, res->ok, slice_point(h->core), slice_echo(h->core),
         slice_prompt_active(h->core));
  if (!res->ok)
    printf("info core_error=%s\n", res->error);
  if (strcmp(res->command, "toggle overwrite") == 0)
    printf("info core_overwrite overwrite=%d source=%s\n",
           slice_current_overwrite(h->core), what);
  fflush(stdout);
  update_scroll(h);
  if (res->ok && slice_quit_requested(h->core)) {
    if (h->host_prompt_active && host_quit_kind(h->host_prompt_kind))
      (void)host_prompt_key(h, "C-g");
    else
      (void)host_quit_request_event(h, 0,
                                    h->scenario_mode ? "scenario" : "core",
                                    "");
  }
  h->redraw_needed = 1;
}


static int host_ctrl_pending_prefix(const char *prefix) {
  return prefix &&
         (strcmp(prefix, "C-x") == 0 || strcmp(prefix, "C-h") == 0 ||
          strcmp(prefix, "C-c") == 0);
}


static void host_combine_pending_seq(const char *prefix, const char *seq,
                                     char *out, size_t cap) {
  const char *tok = seq ? seq : "";

  /* A live keyboard sends the Ctrl press event for the next chord even when
   * Ctrl is still down from the prefix chord. Normalize C-A-<letter> after a
   * Ctrl prefix into the A-<letter> token users mean by C-x A-b / C-c A-r. */
  if (host_ctrl_pending_prefix(prefix) && strncmp(tok, "C-A-", 4) == 0 &&
      tok[4] != '\0') {
    printf("info key_normalize from=\"%s %s\" to=\"%s %s\" "
           "reason=ctrl_leftover\n",
           prefix, tok, prefix, tok + 2);
    fflush(stdout);
    snprintf(out, cap, "%s %s", prefix, tok + 2);
    return;
  }
  snprintf(out, cap, "%s %s", prefix, tok);
}


static int host_key_global_prefix_token(const Host *h, const char *seq) {
  if (!seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-x") == 0 || strcmp(seq, "C-h") == 0 ||
      strcmp(seq, "C-c") == 0 || strcmp(seq, "A-g") == 0)
    return 1;
  /* Todo 173 integration: after freeing C-x v from Code steer, keep C-x v
   * as the VC prefix token for all service contexts (C-x v L/l/S/s/=/v/o...). */
  if (strcmp(seq, "C-x v") == 0 && h && h->svc)
    return 1;
  if (h && h->svc &&
      (strcmp(seq, "C-u") == 0 || strcmp(seq, "C-u C-x") == 0 ||
       strcmp(seq, "C-u C-x v") == 0))
    return 1;
  return host_profile_binding_prefix(h, seq) &&
         host_profile_binding_command(h, seq) == NULL;
}


static int host_key_seq_prefixed(const Host *h, const char *seq) {
  char first[64];
  size_t n = 0;
  const char *p = seq;

  if (!seq || !strchr(seq, ' '))
    return 0;
  while (*p && *p != ' ' && n + 1 < sizeof(first))
    first[n++] = *p++;
  first[n] = '\0';
  if (strcmp(first, "C-x") == 0 || strcmp(first, "C-h") == 0 ||
      strcmp(first, "C-c") == 0 || strcmp(first, "A-g") == 0)
    return 1;
  if (strcmp(first, "C-u") == 0 && h && h->svc)
    return 1;
  return host_profile_binding_prefix(h, first) ? 1 : 0;
}


static int host_key_core_known(const char *seq) {
  if (!seq)
    return 0;
  return strcmp(seq, "C-x C-f") == 0 || strcmp(seq, "C-x C-s") == 0 ||
         strcmp(seq, "C-x u") == 0 || strcmp(seq, "C-x C-r") == 0 ||
         strcmp(seq, "C-x r") == 0 || strcmp(seq, "C-x C-x") == 0 ||
         strcmp(seq, "C-x o") == 0 || strcmp(seq, "C-x C-c") == 0;
}


static int host_global_parent(Host *h, const char *key, const char *source) {
  if (!h->svc) {
    host_key_noop_log(h, key, "parent", "no_parent_context", source);
    return 1;
  }
  if (!host_service_parent_action(h)) {
    host_key_noop_log(h, key, "parent", "parent_failed", source);
    return 1;
  }
  return 1;
}


static int host_global_bury(Host *h, const char *key, const char *source) {
  if (host_utility_on_active_pane(h)) {
    int kind = host_utility_active_kind(h);

    host_utility_close_ui(h, kind, source ? source : "key", "bury");
    return 1;
  }
  if (h->svc) {
    (void)host_service_bury_action(h, source ? source : "key");
    return 1;
  }
  if (h->core && host_special_on_active_pane(h)) {
    host_special_dismiss_active(h, source ? source : "key", "bury");
    return 1;
  }
  host_key_noop_log(h, key, "bury", "no_buffer_context", source);
  return 1;
}


static int host_seq_has_cu_prefix(const char *seq) {
  return seq && (strcmp(seq, "C-u") == 0 || strncmp(seq, "C-u ", 4) == 0);
}

/* Parse leading C-u key tokens from a combined pending sequence. */
static int host_cu_parse(const char *seq, int *count, char *rest,
                         size_t restcap) {
  const char *p = seq;
  int n = 0;

  if (rest && restcap)
    rest[0] = '\0';
  if (!p)
    return 0;
  while (strncmp(p, "C-u", 3) == 0 && (p[3] == '\0' || p[3] == ' ')) {
    n++;
    p += 3;
    while (*p == ' ')
      p++;
  }
  if (n == 0)
    return 0;
  if (count)
    *count = n;
  if (rest && restcap)
    snprintf(rest, restcap, "%s", p);
  return 1;
}

static int host_search_prompt_active(Host *h);
static void host_search_exit_keep(Host *h);

/* Todo 162: one global key/chord routing table shared by every surface.
 * Global bindings (quit/restart alias, save/open/close/bury/buffers/parent,
 * pane next, help/describe/messages/man, spell, execute, profile bindings and
 * prefix tokens) are dispatched before prompts, overlays and local special/
 * utility key handlers. Surfaces retain only keys they explicitly own:
 * describe-key verbatim capture, editable prompt text/editor bindings,
 * yes/no answers, context-menu navigation, and special-buffer navigation/
 * scrolling. Unbound prefixed keys still fall through to key_empty/shrug. */
static void host_global_prompt_cancel(Host *h);

enum {
  HOST_GKEY_NONE = 0,
  HOST_GKEY_CANCEL_PROMPT = 1 << 0,
  HOST_GKEY_SPECIAL = 1 << 1,
  HOST_GKEY_LATE = 1 << 2
};

typedef struct {
  const char *key;
  const char *command;
  int flags;
} HostGlobalKeyBinding;

/* Global key classification/table. Pure command bindings dispatch through the
 * registry without per-key branches; context-sensitive handlers remain
 * explicit and are classified HOST_GKEY_SPECIAL. A-g is also a prefix. */
static const HostGlobalKeyBinding host_global_keys[] = {
  { "C-x k", "close buffer", HOST_GKEY_SPECIAL },
  { "C-x C-c", "quit", HOST_GKEY_SPECIAL },
  { "C-x C-z", "quit", HOST_GKEY_SPECIAL },
  { "C-x C-s", "save", HOST_GKEY_SPECIAL },
  { "C-x C-f", "open file", HOST_GKEY_SPECIAL },
  { "C-x C-j", "parent", HOST_GKEY_SPECIAL },
  { "C-x C-b", "bury", HOST_GKEY_SPECIAL },
  { "C-x A-b", "buffers", HOST_GKEY_SPECIAL },
  { "C-x h", "select all", HOST_GKEY_NONE },
  { "C-x [", "page backward", HOST_GKEY_NONE },
  { "C-x ]", "page forward", HOST_GKEY_NONE },
  { "C-o", "pane next or split", HOST_GKEY_LATE },
  { "C-h k", "describe key", HOST_GKEY_SPECIAL },
  { "C-h a", "about", HOST_GKEY_SPECIAL },
  { "C-h C-a", "about", HOST_GKEY_SPECIAL },
  { "C-h c", "describe command", HOST_GKEY_SPECIAL },
  { "C-h b", "describe buffer", HOST_GKEY_SPECIAL },
  { "C-h B", "describe bindings", HOST_GKEY_SPECIAL },
  { "C-h s", "messages", HOST_GKEY_SPECIAL },
  { "C-h u", "man", HOST_GKEY_SPECIAL },
  { "A-x", "execute command", HOST_GKEY_SPECIAL },
  { "A-$", "spell check word at point", HOST_GKEY_LATE },
  { "A-g e", "goto trich", HOST_GKEY_LATE },
  { "A-g h", "goto home", HOST_GKEY_LATE },
  { "A-g d", "goto definition", HOST_GKEY_LATE },
  { "A-g l", "goto line", HOST_GKEY_SPECIAL },
  { "A-g n", "attention next", HOST_GKEY_LATE },
  { "A-g o", "code overview", HOST_GKEY_LATE }
};

static const HostGlobalKeyBinding *host_global_key_binding(const char *seq) {
  size_t i;

  if (!seq || !seq[0])
    return NULL;
  for (i = 0; i < sizeof(host_global_keys) / sizeof(host_global_keys[0]);
       i++)
    if (strcmp(host_global_keys[i].key, seq) == 0)
      return &host_global_keys[i];
  return NULL;
}

static int host_global_key_is_direct(const Host *h, const char *seq) {
  (void)h;
  if (!seq || !seq[0])
    return 0;
  if (host_global_key_binding(seq))
    return 1;
  if (strncmp(seq, "A-g", 3) == 0 && (seq[3] == '\0' || seq[3] == ' '))
    return 1;
  return 0;
}

static int host_global_table_keeps_code_prompt(const Host *h,
                                               const char *seq) {
  (void)seq;
  if (!h || !h->host_prompt_active || !seq)
    return 0;
  /* Buffer-owned Code prompts and the man section chooser survive pane
   * navigation/split bindings; prompt/view switches park Code prompts and
   * keep the chooser attached to its owner view. */
  if (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
      strcmp(h->host_prompt_kind, "code-steer") == 0)
    return 1;
  if (strcmp(h->host_prompt_kind, "man-section") == 0 && seq &&
      strcmp(seq, "C-o") == 0)
    return 1;
  return 0;
}


static int host_global_key_table_apply(Host *h, const char *seq,
                                       int late) {
  const HostGlobalKeyBinding *b = host_global_key_binding(seq);

  if (!b || (b->flags & HOST_GKEY_SPECIAL) != 0 ||
      ((b->flags & HOST_GKEY_LATE) != 0) != (late != 0))
    return 0;
  /* Global table bindings act from prompts too: cancel a non-describe-key
   * prompt before dispatching the command (describe-key capture is handled
   * before this route). Buffer-owned Code prompts keep their open state for
   * pane/history/overview navigation instead. */
  if (b->flags & HOST_GKEY_CANCEL_PROMPT ||
      (h->host_prompt_active &&
       !host_global_table_keeps_code_prompt(h, seq)))
    host_global_prompt_cancel(h);
  (void)host_execute_named(h, b->command, "key", "run");
  return 1;
}

static void host_global_prompt_cancel(Host *h) {
  if (h && h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "describe-key") != 0)
    host_prompt_clear(h, "cancel");
}

/* Unscoped profile bindings are global root bindings like Bred's
 * Em.on(..., root): they run from prompts too. Scoped profile bindings
 * (surfaces[] non-empty) are resolved by the live surface and do not fire in
 * prompts/overlays; host_profile_binding_command() applies that scope check.
 * Prompt-local prefixed editor keys (C-x u, C-c ;, C-c C-c, ...) keep
 * precedence, and executing a global binding cancels a non-describe-key
 * prompt first, matching the other global keys. */
static int host_profile_binding_apply_global(Host *h, const char *seq) {
  if (!h || !seq || host_profile_binding_command(h, seq) == NULL)
    return 0;
  if (h->host_prompt_active) {
    if (host_prompt_accepts_prefixed_key(h, seq))
      return 0;
    host_global_prompt_cancel(h);
  }
  return host_profile_binding_apply(h, seq, "key");
}

static int host_global_key_apply(Host *h, const char *seq) {
  if (!h || !seq || !seq[0])
    return 0;
  /* C-x k / close buffer treats host prompts and pane-local special views
   * as buffers too: close the prompt overlay (A-x execute, pickers, file
   * prompts, y/n confirms) or special view instead of leaving it stuck or
   * closing an unrelated underlying service buffer. Normal service buffers
   * still route through the close buffer command handler below; core/no-
   * service routes the global command for a structured result/no-op. */
  if (strcmp(seq, "C-x k") == 0) {
    if (host_close_buffer_ui_target(h, "key", "close"))
      return 1;
    if (!h->svc) {
      (void)host_execute_named(h, "close buffer", "key", "run");
      return 1;
    }
    return 0;
  }
  if (host_global_key_table_apply(h, seq, 0))
    return 1;
  {
    int cu_count = 0;
    char cu_rest[160];

    if (host_cu_parse(seq, &cu_count, cu_rest, sizeof(cu_rest))) {
      int guard = 0;

      /* Todo 159 Bred universal argument: C-u = 4, repeated C-u multiplies
       * (4 -> 16 ...), the next command consumes/resets it. Consecutive key
       * tokens reuse host_universal_chain so only new C-u tokens press. */
      while (h->host_universal_chain < cu_count && guard < 64) {
        (void)host_execute_named(h, "universal argument", "key", "run");
        guard++;
      }
      if (!cu_rest[0]) {
        host_pending_set(h, seq, "prefix");
        return 1;
      }
      if (strcmp(cu_rest, "C-x v =") == 0) {
        if (h->svc) {
          (void)host_execute_named(h, "vc equal branch", "key", "run");
          return 1;
        }
        host_universal_reset(h);
        host_key_empty(h, seq, "key");
        return 1;
      }
      if (strcmp(cu_rest, "C-x v L") == 0 ||
          strcmp(cu_rest, "C-x v l") == 0) {
        int u = host_universal_current(h);

        if (h->svc) {
          const char *fmt = strcmp(cu_rest, "C-x v l") == 0 ? "one-line"
                                                            : "full";
          const char *range = u == 4 ? "main..HEAD" : "";

          (void)host_vc_request_log(h, fmt, "", range, 0, "key");
          host_universal_reset(h);
          return 1;
        }
        host_universal_reset(h);
        host_key_empty(h, seq, "key");
        return 1;
      }
      if (host_key_global_prefix_token(h, cu_rest) ||
          (host_profile_binding_prefix(h, cu_rest) &&
           host_profile_binding_command(h, cu_rest) == NULL)) {
        host_pending_set(h, seq, "prefix");
        return 1;
      }
      if (strcmp(cu_rest, "C-x C-f") == 0) {
        int u = host_universal_take(h, "open file");

        if (h->svc) {
          (void)host_prompt_open_file(h, u, "key");
          return 1;
        }
        host_key_empty(h, seq, "key");
        return 1;
      }
      if (strcmp(cu_rest, "A-x") == 0) {
        /* Bred A-x execute receives the universal arg and passes it to the
         * selected command (open file at-point); cancellation resets it. */
        (void)host_execute_open(h, "");
        return 1;
      }
      if (host_profile_binding_command(h, cu_rest) != NULL)
        return host_profile_binding_apply(h, cu_rest, "key");
      if (host_profile_binding_prefix(h, cu_rest)) {
        host_pending_set(h, seq, "prefix");
        return 1;
      }
      /* Every Bred Ed/mode command receives the armed universal argument:
       * pass it as the one-shot key multiplier to the remainder dispatch
       * (service/core editable key events, prompt editor, page/comment/
       * indent/mark commands). Ignored by commands that do not take u. */
      {
        int prev_key_u = h->host_key_universal_arg;
        int u = host_universal_current(h);
        int r;

        host_universal_reset(h);
        host_pending_clear(h, "resolved");
        h->host_key_universal_arg = u;
        r = host_apply_key_seq(h, cu_rest);
        h->host_key_universal_arg = prev_key_u;
        return r;
      }
    }
  }
  if (strcmp(seq, "C-h k") == 0) {
    (void)host_open_describe_key(h);
    return 1;
  }
  if (host_profile_binding_apply_global(h, seq))
    return 1;
  /* C-x C-c quit and C-x C-z quit alias are global keys from every surface:
   * like C-x C-f/C-x C-s/A-x they cancel any active prompt (describe-key
   * verbatim capture is handled earlier) and then run the one safe host quit
   * path with source=key and the resolved key sequence. */
  if (strcmp(seq, "C-x C-c") == 0 || strcmp(seq, "C-x C-z") == 0) {
    host_universal_reset(h);
    host_global_prompt_cancel(h);
    (void)host_quit_request_event(h, 0, "key", seq);
    return 1;
  }
  if (strcmp(seq, "C-x C-s") == 0) {
    host_global_prompt_cancel(h);
    if (h->svc) {
      (void)host_execute_named(h, "save", "key", "run");
      return 1;
    }
    if (h->core) {
      if (host_special_on_active_pane(h) || host_utility_on_active_pane(h)) {
        (void)host_execute_named(h, "save", "key", "run");
        return 1;
      }
      /* Preserve the legacy core/slice C-x C-s pass-through when no
       * special/utility overlay owns the pane. */
      return 0;
    }
    return 0;
  }
  if (strcmp(seq, "C-x C-f") == 0) {
    if (h->svc) {
      int u;

      if (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
          strcmp(h->host_prompt_kind, "code-steer") != 0)
        host_global_prompt_cancel(h);
      if (h->host_key_universal_arg > 1) {
        u = h->host_key_universal_arg;
        h->host_key_universal_arg = 0;
      }
      else
        u = host_universal_take(h, "open file");
      (void)host_prompt_open_file(h, u, "key");
      return 1;
    }
    if (h->core) {
      host_global_prompt_cancel(h);
      if (host_utility_on_active_pane(h))
        (void)host_utility_close_active(h, "key", "close");
      if (host_special_on_active_pane(h))
        host_special_dismiss_active(h, "key", "close");
      /* Core/no-service keeps its slice minibuffer prompt-open handling. */
      return 0;
    }
    return 0;
  }
  if (strcmp(seq, "A-x") == 0) {
    if (h->host_key_universal_arg > 1) {
      h->host_universal_arg = h->host_key_universal_arg;
      h->host_universal_chain = 1;
      h->host_key_universal_arg = 0;
    }
    if (host_search_prompt_active(h))
      host_search_exit_keep(h);
    if (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
        strcmp(h->host_prompt_kind, "code-steer") != 0)
      host_global_prompt_cancel(h);
    return host_execute_open(h, "");
  }
  if (strcmp(seq, "C-h a") == 0 || strcmp(seq, "C-h C-a") == 0) {
    (void)host_about_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h c") == 0) {
    (void)host_describe_command_prompt_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h b") == 0) {
    (void)host_describe_buffer_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h B") == 0) {
    (void)host_describe_bindings_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h s") == 0) {
    (void)host_messages_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h u") == 0) {
    if (!h->svc) {
      host_key_noop_log(h, seq, "man", "no_service", "key");
      return 1;
    }
    (void)host_man_show_or_prompt(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-x C-j") == 0) {
    host_global_parent(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "C-x C-b") == 0) {
    host_global_bury(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "C-x A-b") == 0) {
    if (h->svc)
      (void)host_buffers_open(h, "key");
    else
      host_key_noop_log(h, seq, "buffers", "no_service", "key");
    return 1;
  }
  if (host_global_key_table_apply(h, seq, 1))
    return 1;
  if (strcmp(seq, "A-g l") == 0) {
    if (h->host_prompt_active &&
        strcmp(h->host_prompt_kind, "describe-key") != 0 &&
        strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
        strcmp(h->host_prompt_kind, "code-steer") != 0)
      host_prompt_clear(h, "cancel");
    if (host_special_on_active_pane(h) &&
        (host_options_active(h) || host_buffers_active(h) ||
         host_describe_active(h) || host_about_active(h) ||
         host_test_buf_active(h) ||
       host_describe_command_active(h) ||
         host_describe_bindings_active(h) || host_man_active(h) ||
         host_vc_active(h) || host_messages_active(h) ||
         host_attention_active(h) || host_docker_active(h))) {
      if (h->svc && h->special.kind != HOST_SPECIAL_VIEW_NONE) {
        host_builtin_transition_ui(h, h->special.kind, "key", "close");
        (void)host_send_window_request(h, "bury", "");
      }
      else
        host_special_dismiss_active(h, "key", "close");
    }
    (void)host_execute_named(h, "goto line", "key", "run");
    return 1;
  }
  if (strncmp(seq, "A-g ", 4) == 0) {
    host_key_empty(h, seq, "key");
    return 1;
  }
  if (strcmp(seq, "C-c") == 0 && host_prompt_focused(h) &&
      strcmp(h->host_prompt_kind, "search-query") == 0)
    return 0;
  if (host_key_global_prefix_token(h, seq)) {
    host_pending_set(h, seq, "prefix");
    return 1;
  }
  /* Root service shortcuts (open directory, save-as, pane ops, attention,
   * buffer/session switching, VC, revert) are global keys on every surface
   * too; code interrupt is an unbound command/context-menu action (and `s s`). host_service_shortcut cancels an active prompt after
   * confirming the sequence is one it handles, so prompt-local prefixed keys
   * (C-x u/C-c C-c/...) still fall through to the prompt editor. */
  if (h->svc && host_service_shortcut_handles(seq)) {
    if (host_search_prompt_active(h))
      host_search_exit_keep(h);
    (void)host_service_shortcut(h, seq);
    return 1;
  }
  return 0;
}


/* Todo 107: search_bar (core/service prompt kind "search") ends like Trich
 * searchCancel(1) on non-search keys: keep the current match point, clear
 * the prompt, then run the normal key/command. Host-side actions that do not
 * forward the key to the editor core (prefixes, A-x/execute, host prompts,
 * save/quit/tab/window actions, page scroll/recenter) exit search_bar first via
 * the additive "search-exit" command; forwarded keys let core/service exit
 * and execute in one coherent apply. */
static int host_search_prompt_active(Host *h) {
  if (!h)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    return v && v->prompt_active && v->prompt_kind &&
           strcmp(v->prompt_kind, "search") == 0;
  }
  if (h->core)
    return slice_prompt_active(h->core) &&
           strcmp(slice_prompt_kind(h->core), "search") == 0;
  return 0;
}

static int host_search_key_local(const char *seq) {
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

static void host_search_exit_keep(Host *h) {
  if (!h || !host_search_prompt_active(h))
    return;
  if (h->svc) {
    (void)host_apply_command(h, "search-exit", NULL);
  }
  else if (h->core) {
    /* The legacy C slice baseline has no additive search-exit command;
     * Enter accepts search at the current match point (Trich
     * searchCancel(1) keep-position semantics) and clears the prompt. */
    SliceResult res;

    slice_result_init(&res);
    (void)slice_key(h->core, "Enter", &res);
    host_core_log_apply(h, "key", &res);
    slice_result_free(&res);
  }
  printf("info host_search action=exit_keep prompt=search source=key\n");
  fflush(stdout);
  h->redraw_needed = 1;
}

/* host_global_key_apply handles these sequences itself (or arms a pending
 * C-x/C-h/C-c/A-g/profile prefix); exit search_bar before letting it act. */
static int host_key_global_candidate(Host *h, const char *seq) {
  if (!h || !seq || !seq[0])
    return 0;
  if (host_global_key_is_direct(h, seq))
    return 1;
  if (host_key_global_prefix_token(h, seq))
    return 1;
  if (host_profile_binding_command(h, seq) != NULL)
    return 1;
  if (h->svc && host_service_shortcut_handles(seq))
    return 1;
  return 0;
}

/* Service-mode host shortcuts/pending that do not forward the key to the
 * core. Core-passthrough C-x bindings (u/C-r/r/C-x/t/Tab/o) are excluded so
 * they still exit+execute in one service apply. */
static int host_search_service_shortcut_exit(const char *seq) {
  if (!seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-c A-r") == 0 ||
      strcmp(seq, "C-x") == 0 || strcmp(seq, "C-h") == 0 ||
      strcmp(seq, "C-c") == 0)
    return 1;
  if (strncmp(seq, "C-h ", 3) == 0)
    return 1;
  if (strncmp(seq, "C-x ", 4) == 0) {
    if (strcmp(seq, "C-x u") == 0 || strcmp(seq, "C-x C-r") == 0 ||
        strcmp(seq, "C-x r") == 0 || strcmp(seq, "C-x C-x") == 0 ||
        strcmp(seq, "C-x t") == 0 || strcmp(seq, "C-x Tab") == 0 ||
        strcmp(seq, "C-x o") == 0)
      return 0;
    return 1;
  }
  return 0;
}

static int host_resend_key_json(Host *h, const char *key) {
  char esc[512];
  char ev[1200];
  int u = h && h->host_key_universal_arg > 1 ? h->host_key_universal_arg : 1;

  if (!h || !h->svc)
    return 0;
  if (json_escape_string(key, esc, sizeof(esc)) != 0)
    return 0;
  if (u > 1)
    snprintf(ev, sizeof(ev), "[\"key\",\"%s\",%d]", esc, u);
  else
    snprintf(ev, sizeof(ev), "[\"key\",\"%s\"]", esc);
  return host_send_apply_json(h, ev);
}

/* Todo 134: user input clears say/yell/echo/shrug like Bred Mess.echoMore.
 * Host echo/shrug clear immediately at dispatch entry; service/core echo is
 * cleared by the core apply when input is forwarded, while host-handled input
 * (prompts/overlays/special views/prefixes/local commands) clears a stale
 * service/core echo after the outermost input dispatch returned. */
void host_input_echo_generation_bump(Host *h) {
  if (!h)
    return;
  h->host_input_echo_gen++;
  h->host_echo_suppress_active = 0;
  h->host_echo_suppress_text[0] = '\0';
}

static const char *host_input_current_state_echo(const Host *h) {
  if (!h)
    return "";
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    return v && v->echo ? v->echo : "";
  }
  if (h->core)
    return slice_echo(h->core);
  return "";
}

int host_input_echo_guard_enter(Host *h, char *old_echo, size_t cap,
                                unsigned long *gen) {
  int outer;

  if (old_echo && cap > 0)
    old_echo[0] = '\0';
  if (gen)
    *gen = 0;
  if (!h)
    return 0;
  outer = h->host_input_dispatch_depth == 0;
  h->host_input_dispatch_depth++;
  if (gen)
    *gen = h->host_input_echo_gen;
  if (outer && old_echo && cap > 0) {
    const char *cur = host_input_current_state_echo(h);

    if (cur && cur[0])
      snprintf(old_echo, cap, "%s", cur);
  }
  return outer;
}

void host_input_echo_guard_leave(Host *h, int outer, const char *old_echo,
                                 unsigned long gen) {
  const char *cur;

  if (!h)
    return;
  if (h->host_input_dispatch_depth > 0)
    h->host_input_dispatch_depth--;
  if (!outer || h->host_input_dispatch_depth != 0)
    return;
  if (h->host_input_echo_gen != gen) {
    h->host_echo_suppress_active = 0;
    h->host_echo_suppress_text[0] = '\0';
    return;
  }
  if (!old_echo || !old_echo[0])
    return;
  cur = host_input_current_state_echo(h);
  if (!cur || strcmp(cur, old_echo) != 0)
    return;
  if (h->svc) {
    printf("info host_echo_clear context=service source=input "
           "reason=stale cleared=1\n");
    fflush(stdout);
    snprintf(h->host_echo_suppress_text,
             sizeof(h->host_echo_suppress_text), "%s", old_echo);
    h->host_echo_suppress_active = 1;
    h->redraw_needed = 1;
  }
  else if (h->core) {
    SliceResult res;

    printf("info host_echo_clear context=core source=input "
           "reason=stale cleared=1\n");
    fflush(stdout);
    slice_result_init(&res);
    (void)slice_command(h->core, "echo", NULL, 0, &res);
    slice_result_free(&res);
    h->redraw_needed = 1;
  }
}

static int host_service_echo_suppressed(const Host *h,
                                        const ServiceView *v) {
  if (!h || !v || !v->echo || !v->echo[0])
    return 0;
  return h->host_echo_suppress_active &&
         strcmp(v->echo, h->host_echo_suppress_text) == 0;
}

static int host_apply_key_seq_impl(Host *h, const char *seq);

int host_apply_key_seq(Host *h, const char *seq) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int ok;

  if (!h)
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  ok = host_apply_key_seq_impl(h, seq);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return ok;
}


/* Read-only output point navigation keys accepted through service apply;
 * text mutations and other editor commands stay non-editable no-ops. */
static int host_output_nav_key(const char *key) {
  static const char *keys[] = {
    "Left", "ArrowLeft", "C-b", "Right", "ArrowRight", "C-f",
    "Up", "ArrowUp", "C-p", "Down", "ArrowDown", "C-n",
    "A-f", "A-b", "C-a", "C-e", "Home", "End", "A-<", "A->",
    "C-space", "C-@", "A-w", "C-x C-x", "C-v", "A-v",
    "Page_Down", "PageDown", "Page_Up", "PageUp"
  };
  size_t i;

  if (!key)
    return 0;
  for (i = 0; i < sizeof(keys) / sizeof(keys[0]); i++)
    if (strcmp(key, keys[i]) == 0)
      return 1;
  return 0;
}

static int host_apply_key_seq_impl_raw(Host *h, const char *seq);
static int host_apply_key_seq_impl(Host *h, const char *seq) {
  int prev_u;
  int own_u = 0;
  int ok;

  if (!h)
    return 0;
  prev_u = h->host_key_universal_arg;
  if (prev_u <= 1 && seq && !host_seq_has_cu_prefix(seq) &&
      !host_key_global_prefix_token(h, seq) &&
      !(h->pending_prefix[0] &&
        host_seq_has_cu_prefix(h->pending_prefix)) &&
      h->host_universal_arg > 1) {
    own_u = host_universal_take(h, "key");
    h->host_key_universal_arg = own_u;
  }
  ok = host_apply_key_seq_impl_raw(h, seq);
  if (own_u)
    h->host_key_universal_arg = prev_u;
  return ok;
}

static int host_apply_key_seq_impl_raw(Host *h, const char *seq) {
  SliceResult res;
  int ok;
  int overlay_active;
  const char *key = seq ? seq : "";

  if (!h)
    return 0;
  h->view_search_exit_noshrug = 0;
  host_vc_commit_pending_ui(h);
  host_special_sync_ui(h);
  host_shrug_clear(h);
  host_message_echo_clear(h);
  host_axis_abort_motion(h, "key");
  /* View search is modal and owns C-g/Escape and printable keys before the
   * context menu, visual selection, pending prefixes and view keymaps so C-g
   * always ends search even if a Code/other view has a visual selection or an
   * open menu. */
  if (host_view_search_active(h)) {
    if (!host_view_search_target_valid(h))
      host_view_search_reset(h, "key");
    else if (host_view_search_key_local(key))
      return host_view_search_key(h, key);
    else {
      host_view_search_exit_keep(h, "key");
      h->view_search_exit_noshrug = 1;
    }
  }
  if (host_context_menu_active(h)) {
    /* Context-menu navigation owns Escape/C-g/Down/Up/Home/End/Enter/Space;
     * a global chord/prefix/prefix binding cancels the menu first and then
     * dispatches globally instead of being consumed by the menu. */
    if (host_key_global_candidate(h, key))
      host_context_menu_cancel(h, "key_global", "key");
    else
      return host_context_menu_key(h, key, "key");
  }

  /* The describe-key prompt captures every key sequence verbatim. */
  if (host_prompt_focused(h) &&
      strcmp(h->host_prompt_kind, "describe-key") == 0)
    return host_describe_key_input(h, key);
  if (h->visual_sel.press_pending)
    host_visual_cancel_pending(h, "key");
  if (host_visual_active(h)) {
    if (strcmp(key, "A-w") == 0) {
      (void)host_visual_copy_clipboard(h, "key", key);
      return 1;
    }
    if (strcmp(key, "C-g") == 0 || strcmp(key, "Escape") == 0) {
      host_visual_clear(h, "key");
      return 1;
    }
    host_visual_clear(h, "key");
  }

  overlay_active = host_prompt_focused(h) || host_options_active(h) ||
                   host_buffers_active(h) ||
                   host_search_active(h) || host_attention_active(h) ||
                   host_describe_active(h) || host_about_active(h) ||
                   host_test_buf_active(h) ||
                   host_describe_command_active(h) ||
                   host_describe_bindings_active(h) || host_man_active(h) ||
                   host_vc_active(h) || host_docker_active(h) ||
                   host_utility_on_active_pane(h);
  if (h->pending_prefix[0] != '\0' &&
      host_prompt_focused(h) &&
      strcmp(h->host_prompt_kind, "describe-key") != 0 &&
      !host_prompt_is_yesno(h->host_prompt_kind) &&
      strcmp(h->pending_prefix, "C-h") == 0) {
    char combined[160];

    host_combine_pending_seq(h->pending_prefix, key, combined,
                             sizeof(combined));
    /* In editable prompts C-h remains backspace unless the combined chord
     * resolves to a global/profile binding (including C-h s messages and any
     * profile C-h binding). Resolve through the shared global-key table
     * instead of keeping a second hand-maintained chord list. */
    if (host_key_global_candidate(h, combined)) {
      host_pending_clear(h, "resolved");
      return host_apply_key_seq(h, combined);
    }
    host_pending_clear(h, "prompt_backspace");
    (void)host_prompt_key(h, "C-h");
    if (!key[0])
      return 1;
  }
  else if (h->pending_prefix[0] != '\0') {
    if (strcmp(key, "Escape") == 0 || strcmp(key, "C-g") == 0) {
      if (host_seq_has_cu_prefix(h->pending_prefix))
        host_universal_reset(h);
      host_pending_clear(h, "cancel");
      return 1;
    }
    if (!overlay_active &&
        (host_scroll_page_key_dir(key) != 0 || strcmp(key, "C-l") == 0)) {
      if (host_seq_has_cu_prefix(h->pending_prefix))
        host_universal_reset(h);
      host_pending_clear(h, "superseded");
    }
    else if (key[0]) {
      char combined[160];

      host_combine_pending_seq(h->pending_prefix, key, combined,
                               sizeof(combined));
      host_pending_clear(h, "resolved");
      return host_apply_key_seq(h, combined);
    }
    else {
      if (host_seq_has_cu_prefix(h->pending_prefix))
        host_universal_reset(h);
      host_pending_clear(h, "empty_key");
      return 1;
    }
  }
  /* Search-local keys bypass host clipboard/edit/shortcut interception and
   * go straight to the core/service search map (for example live C-w must
   * add a word, not trigger the host cut binding). */
  if (!host_prompt_focused(h) && !host_special_on_active_pane(h) &&
      host_search_prompt_active(h) && host_search_key_local(key)) {
    if (h->svc)
      return host_resend_key_json(h, key);
  }
  if (host_search_prompt_active(h) &&
      (strcmp(key, "C-=") == 0 || strcmp(key, "C-+") == 0 ||
       strcmp(key, "C--") == 0 || strcmp(key, "C-_") == 0))
    host_search_exit_keep(h);
  if (host_zoom_key(h, key))
    return 1;
  if (host_search_prompt_active(h) && !host_search_key_local(key) &&
      host_key_global_candidate(h, key))
    host_search_exit_keep(h);
  if (host_global_key_apply(h, key))
    return 1;
  if (host_question_ui_custom_key(h, key))
    return 1;
  if (host_prompt_focused(h)) {
    int prev_pu = h->host_prompt_universal_arg;
    int r;

    if (host_key_seq_prefixed(h, key) &&
        !host_prompt_accepts_prefixed_key(h, key)) {
      host_key_empty(h, key, "key");
      return 1;
    }
    if (h->host_key_universal_arg > 1)
      h->host_prompt_universal_arg = h->host_key_universal_arg;
    r = host_prompt_key(h, key);
    h->host_prompt_universal_arg = prev_pu;
    return r;
  }
  if (h->svc && host_output_running_key(h, key))
    return 1;
  if (h->svc && host_search_prompt_active(h) &&
      host_search_service_shortcut_exit(key))
    host_search_exit_keep(h);
  if (strcmp(key, "C-c C-r") == 0) {
    (void)host_execute_named(h, "cuts", "key", "run");
    return 1;
  }
  if (h->svc && host_service_shortcut(h, key))
    return 1;
  if (strcmp(key, "A-,") == 0 || strcmp(key, "A-.") == 0) {
    if (host_search_prompt_active(h))
      host_search_exit_keep(h);
    (void)host_execute_named(h,
                             strcmp(key, "A-,") == 0 ? "top of pane"
                                                     : "bottom of pane",
                             "key", "run");
    return 1;
  }
  if (host_utility_on_active_pane(h)) {
    if (host_key_seq_prefixed(h, key)) {
      host_key_empty(h, key, "key");
      return 1;
    }
    if (host_describe_key_view_active(h)) {
      if (host_describe_key_view_page_key(h, key, "key"))
        return 1;
      return host_describe_key_view_key(h, key);
    }
    if (host_ascii_view_active(h)) {
      if (host_ascii_view_page_key(h, key, "key"))
        return 1;
      return host_ascii_view_key(h, key);
    }
    if (host_calendar_view_active(h)) {
      if (host_calendar_view_page_key(h, key, "key"))
        return 1;
      return host_calendar_view_key(h, key);
    }
    if (host_cuts_view_active(h)) {
      if (host_cuts_view_page_key(h, key, "key"))
        return 1;
      return host_cuts_view_key(h, key);
    }
  }
  if ((strcmp(key, "C-s") == 0 || strcmp(key, "C-r") == 0) &&
      host_view_search_begin(h, "key", strcmp(key, "C-r") == 0))
    return 1;
  if (host_special_on_active_pane(h)) {
    if (host_code_new_focused(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      return host_code_new_key(h, key);
    }
    if (host_search_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_search_page_key(h, key, "key"))
        return 1;
      return host_search_key(h, key);
    }
    if (host_options_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_options_page_key(h, key, "key"))
        return 1;
      return host_options_key(h, key);
    }
    if (host_buffers_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_buffers_page_key(h, key, "key"))
        return 1;
      return host_buffers_key(h, key);
    }
    if (host_code_sessions_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      return host_code_sessions_key(h, key);
    }
    if (host_describe_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_describe_page_key(h, key, "key"))
        return 1;
      return host_describe_key(h, key);
    }
    if (host_about_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_about_page_key(h, key, "key"))
        return 1;
      return host_about_key(h, key);
    }
    if (host_test_buf_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_test_buf_page_key(h, key, "key"))
        return 1;
      return host_test_buf_key(h, key);
    }
    if (host_describe_command_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_describe_command_page_key(h, key, "key"))
        return 1;
      return host_describe_command_key(h, key);
    }
    if (host_describe_bindings_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_describe_bindings_page_key(h, key, "key"))
        return 1;
      return host_describe_bindings_key(h, key);
    }
    if (host_man_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_man_page_key(h, key, "key"))
        return 1;
      return host_man_key(h, key);
    }
    if (host_vc_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_vc_page_key(h, key, "key"))
        return 1;
      return host_vc_key(h, key);
    }
    if (host_docker_active(h)) {
      if (host_docker_page_key(h, key, "key"))
        return 1;
      return host_docker_key(h, key);
    }
    if (host_messages_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_messages_page_key(h, key, "key"))
        return 1;
      return host_messages_key(h, key);
    }
    if (host_attention_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_attention_page_key(h, key, "key"))
        return 1;
      return host_attention_key(h, key);
    }
    if (host_samples_active(h)) {
      if (host_key_seq_prefixed(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (host_samples_page_key(h, key, "key"))
        return 1;
      return host_samples_key(h, key);
    }
  }
  if ((h->svc || h->core) && strcmp(key, "C-l") == 0) {
    if (host_search_prompt_active(h))
      host_search_exit_keep(h);
    (void)host_recenter_action(h, "key", "C-l");
    return 1;
  }
  if (host_search_prompt_active(h) && host_scroll_page_key_dir(key) != 0)
    host_search_exit_keep(h);
  if (host_scroll_page_key(h, key, "key"))
    return 1;
  if (key[0])
    h->page_goal_valid = 0;
  if (h->svc) {
    char esc[512];
    char ev[1200];

    if (host_hscroll_key(h, key)) {
      if (host_search_prompt_active(h))
        host_search_exit_keep(h);
      return 1;
    }
    if (host_key_seq_prefixed(h, key)) {
      int passthrough = host_entry_is_text_editable(host_focused_entry(h)) &&
                        host_key_core_known(key) &&
                        !host_special_on_active_pane(h);

      if (!passthrough) {
        if (host_service_edit_key(h, key))
          return 1;
        host_key_empty(h, key, "key");
        return 1;
      }
    }
    {
      const ServiceViewEntry *fe = host_focused_entry(h);

      /* Output mode-specific overrides (Compile n/p/e/o/Enter/Space/Backspace
       * and q; Shell exited g rerun and q) take precedence over generic Ed
       * edit shortcuts and keys; everything else routes through editable. */
      if (fe && host_entry_is_output(fe) &&
          host_service_focused_key(h, key))
        return 1;
    }
    if (host_service_edit_key(h, key))
      return 1;
    if (host_service_clipboard_key(h, key))
      return 1;
    if (host_service_focused_key(h, key))
      return 1;
    {
      const ServiceViewEntry *e = host_focused_entry(h);

      if (e && host_entry_is_readonly_output(e) && !host_output_nav_key(key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
      if (e && !host_entry_is_text_editable(e)) {
        if (strcmp(key, "C-g") != 0 && strcmp(key, "Escape") != 0)
          host_key_empty(h, key, "key");
        return 1;
      }
      if (e && host_entry_is_text_editable(e) &&
          !host_service_editable_key_bound(h, key)) {
        host_key_empty(h, key, "key");
        return 1;
      }
    }
    if (json_escape_string(key, esc, sizeof(esc)) != 0)
      return 0;
    if (h->host_key_universal_arg > 1)
      snprintf(ev, sizeof(ev), "[\"key\",\"%s\",%d]", esc,
               h->host_key_universal_arg);
    else
      snprintf(ev, sizeof(ev), "[\"key\",\"%s\"]", esc);
    return host_send_apply_json(h, ev);
  }
  if (host_hscroll_key(h, key)) {
    if (host_search_prompt_active(h))
      host_search_exit_keep(h);
    return 1;
  }
  if (host_key_seq_prefixed(h, key)) {
    if (!host_key_core_known(key)) {
      host_key_empty(h, key, "key");
      return 1;
    }
  }
  if (!h->core)
    return 0;
  slice_result_init(&res);
  host_input_echo_generation_bump(h);
  ok = slice_key_arg(h->core, key,
                     h->host_key_universal_arg > 1
                         ? h->host_key_universal_arg : 0,
                     &res);
  host_core_log_apply(h, "key", &res);
  if (ok && host_slice_has_unbound_key(&res))
    host_key_empty(h, key, "key");
  slice_result_free(&res);
  return ok;
}


static int host_apply_text_input_impl(Host *h, const char *text);

int host_apply_text_input(Host *h, const char *text) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int ok;

  if (!h)
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  ok = host_apply_text_input_impl(h, text);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return ok;
}

static int host_apply_text_input_impl(Host *h, const char *text) {
  SliceResult res;
  int ok;

  if (h) {
    h->view_search_exit_noshrug = 0;
    host_shrug_clear(h);
    host_message_echo_clear(h);
    h->page_goal_valid = 0;
  }
  host_axis_abort_motion(h, "text");
  if (h && host_context_menu_active(h))
    return host_context_menu_key(h, text ? text : "", "text");
  if (h && h->visual_sel.press_pending)
    host_visual_cancel_pending(h, "text_input");
  if (h && host_visual_active(h))
    host_visual_clear(h, "text_input");
  if (h && h->pending_prefix[0] != '\0' && text && text[0] && !text[1]) {
    if (text[0] == ' ')
      return host_apply_key_seq(h, "Space");
    {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      return host_apply_key_seq(h, tok);
    }
  }
  if (h && h->pending_prefix[0] != '\0')
    host_pending_clear(h, "text_input");
  if (h && host_view_search_active(h))
    return host_view_search_text(h, text);
  if (h->svc) {
    char esc[8192];
    char ev[8300];

    if (host_prompt_focused(h)) {
      if (host_prompt_is_list_picker(h) && text && text[0] && !text[1]) {
        char tok[2];

        if (text[0] == ' ')
          return host_apply_key_seq(h, "Space");
        tok[0] = text[0];
        tok[1] = '\0';
        return host_apply_key_seq(h, tok);
      }
      return host_prompt_text(h, text);
    }
    if (host_utility_on_active_pane(h)) {
      if (text && text[0] && !text[1]) {
        char tok[2];

        tok[0] = text[0];
        tok[1] = '\0';
        if (text[0] == ' ')
          return host_apply_key_seq(h, "Space");
        return host_apply_key_seq(h, tok);
      }
      return 1;
    }
    if (host_special_on_active_pane(h)) {
      if (host_code_new_focused(h))
        return host_code_new_text(h, text);
      if (host_man_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_vc_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_docker_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_describe_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_about_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_test_buf_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_describe_command_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_describe_bindings_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_messages_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_attention_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_samples_active(h)) {
        if (text && text[0] && !text[1]) {
          char tok[2];

          tok[0] = text[0];
          tok[1] = '\0';
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          return host_apply_key_seq(h, tok);
        }
        return 1;
      }
      if (host_code_sessions_active(h))
        return host_code_sessions_text(h, text);
      if (host_search_active(h))
        return host_search_text(h, text);
      if (host_buffers_active(h))
        return host_buffers_text(h, text);
      if (host_options_active(h)) {
        if (text && text[0] && !text[1]) {
          if (text[0] == ' ')
            return host_apply_key_seq(h, "Space");
          {
            char tok[2];

            tok[0] = text[0];
            tok[1] = '\0';
            return host_apply_key_seq(h, tok);
          }
        }
        return 1;
      }
    }
    /* Running shell/compile PTY input accepts pasted/multi-character text. */
    if (!host_search_prompt_active(h) && text && text[0] &&
        host_output_stdin_text(h, text, strlen(text)))
      return 1;
    /* Bred-style inline Code question custom input owns typed text while its
     * field is focused. */
    if (!host_search_prompt_active(h) && text && text[0]) {
      const ServiceViewEntry *qe = host_focused_entry(h);

      if (qe && host_entry_is_code(qe) && host_question_ui_sync(h, qe) &&
          h->host_question_ui_custom_focus >= 0) {
        if (host_question_ui_text(h, qe, "text", text))
          return 1;
      }
    }
    /* Todo 107: active incremental search consumes printable text before
     * profile/focused key bindings, matching mapSearch precedence. */
    if (!host_search_prompt_active(h) && text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (host_profile_binding_apply(h, tok, "key"))
        return 1;
      if (host_service_focused_key(h, tok))
        return 1;
    }
    {
      const ServiceViewEntry *e = host_focused_entry(h);
      const char *label = text && text[0] && !text[1] ? text : "<text>";

      if ((!host_entry_is_text_editable(e) || host_entry_is_readonly_output(e)) &&
          !host_search_prompt_active(h)) {
        host_key_empty(h, label, "text");
        return 1;
      }
    }
    if (json_escape_string(text, esc, sizeof(esc)) != 0)
      return 0;
    snprintf(ev, sizeof(ev), "[\"type\",\"%s\"]", esc);
    return host_send_apply_json(h, ev);
  }
  if (!h->core)
    return 0;
  if (host_prompt_focused(h)) {
    if (host_prompt_is_list_picker(h) && text && text[0] && !text[1]) {
      char tok[2];

      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      tok[0] = text[0];
      tok[1] = '\0';
      return host_apply_key_seq(h, tok);
    }
    return host_prompt_text(h, text);
  }
  if (host_utility_on_active_pane(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_messages_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_describe_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_about_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_test_buf_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_describe_command_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_describe_bindings_active(h)) {
    if (text && text[0] && !text[1]) {
      char tok[2];

      tok[0] = text[0];
      tok[1] = '\0';
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      return host_apply_key_seq(h, tok);
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_options_active(h)) {
    if (text && text[0] && !text[1]) {
      if (text[0] == ' ')
        return host_apply_key_seq(h, "Space");
      {
        char tok[2];

        tok[0] = text[0];
        tok[1] = '\0';
        return host_apply_key_seq(h, tok);
      }
    }
    return 1;
  }
  if (host_special_on_active_pane(h) && host_code_sessions_active(h))
    return host_code_sessions_text(h, text);
  if (!host_search_prompt_active(h) && text && text[0] && !text[1]) {
    char tok[2];

    tok[0] = text[0];
    tok[1] = '\0';
    if (host_profile_binding_apply(h, tok, "key"))
      return 1;
  }
  slice_result_init(&res);
  host_input_echo_generation_bump(h);
  ok = slice_insert(h->core, text, &res);
  host_core_log_apply(h, "type", &res);
  slice_result_free(&res);
  return ok;
}


static int host_apply_command_impl(Host *h, const char *name, const char *arg);

int host_apply_command(Host *h, const char *name, const char *arg) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int ok;

  if (!h)
    return 0;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  ok = host_apply_command_impl(h, name, arg);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return ok;
}

static int host_apply_command_impl(Host *h, const char *name, const char *arg) {
  SliceResult res;
  const char *args[1];
  int argc = 0;
  int ok;

  if (h) {
    host_pending_clear(h, "command");
    host_shrug_clear(h);
    host_message_echo_clear(h);
    if (!h->in_page_set_point)
      h->page_goal_valid = 0;
  }
  host_axis_abort_motion(h, "command");
  if (h->svc) {
    char en[256];
    char ea[256];
    char ev[700];

    if (json_escape_string(name, en, sizeof(en)) != 0)
      return 0;
    if (arg) {
      if (json_escape_string(arg, ea, sizeof(ea)) != 0)
        return 0;
      snprintf(ev, sizeof(ev), "[\"command\",\"%s\",\"%s\"]", en, ea);
    }
    else
      snprintf(ev, sizeof(ev), "[\"command\",\"%s\"]", en);
    return host_send_apply_json(h, ev);
  }
  if (!h->core)
    return 0;
  if (arg) {
    args[0] = arg;
    argc = 1;
  }
  slice_result_init(&res);
  host_input_echo_generation_bump(h);
  ok = slice_command(h->core, name, args, argc, &res);
  host_core_log_apply(h, "command", &res);
  slice_result_free(&res);
  return ok;
}


/* Canonical function-key token ("F1".."F24") for XKB function keysyms,
 * including keypad PF1..PF4 mapped onto F1..F4 when a layout supplies them.
 * Returns NULL for non-function keysyms. */
const char *host_function_key_name(xkb_keysym_t sym) {
  static const char *const names[25] = {
    NULL,
    "F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", "F9", "F10", "F11",
    "F12", "F13", "F14", "F15", "F16", "F17", "F18", "F19", "F20", "F21",
    "F22", "F23", "F24"
  };

  if (sym >= XKB_KEY_F1 && sym <= XKB_KEY_F24)
    return names[(int)(sym - XKB_KEY_F1) + 1];
  if (sym >= XKB_KEY_KP_F1 && sym <= XKB_KEY_KP_F4)
    return names[(int)(sym - XKB_KEY_KP_F1) + 1];
  return NULL;
}


static const char *special_key_token(xkb_keysym_t sym) {
  const char *fkey = host_function_key_name(sym);

  if (fkey)
    return fkey;
  switch (sym) {
  case XKB_KEY_Return:
  case XKB_KEY_KP_Enter:
    return "Enter";
  case XKB_KEY_Tab:
  case XKB_KEY_KP_Tab:
    return "Tab";
  case XKB_KEY_ISO_Left_Tab:
    return "Shift-Tab";
  case XKB_KEY_BackSpace:
    return "Backspace";
  case XKB_KEY_Delete:
  case XKB_KEY_KP_Delete:
    return "Delete";
  case XKB_KEY_Insert:
  case XKB_KEY_KP_Insert:
    return "Insert";
  case XKB_KEY_Escape:
    return "Escape";
  case XKB_KEY_Home:
  case XKB_KEY_KP_Home:
    return "Home";
  case XKB_KEY_End:
  case XKB_KEY_KP_End:
    return "End";
  case XKB_KEY_Left:
  case XKB_KEY_KP_Left:
    return "C-b";
  case XKB_KEY_Right:
  case XKB_KEY_KP_Right:
    return "C-f";
  case XKB_KEY_Up:
  case XKB_KEY_KP_Up:
    return "C-p";
  case XKB_KEY_Down:
  case XKB_KEY_KP_Down:
    return "C-n";
  case XKB_KEY_Page_Up:
    return "Page_Up";
  case XKB_KEY_Page_Down:
    return "Page_Down";
  default:
    return NULL;
  }
}


static void format_ctrl_token(xkb_keysym_t sym, char *out, size_t cap) {
  xkb_keysym_t low = xkb_keysym_to_lower(sym);
  const char *fkey = host_function_key_name(sym);

  out[0] = '\0';
  if (fkey)
    snprintf(out, cap, "C-%s", fkey);
  else if (sym == XKB_KEY_slash)
    snprintf(out, cap, "C-/");
  else if (sym == XKB_KEY_space)
    snprintf(out, cap, "C-space");
  else if (sym == XKB_KEY_at)
    snprintf(out, cap, "C-@");
  else if (sym == XKB_KEY_equal)
    snprintf(out, cap, "C-=");
  else if (sym == XKB_KEY_plus || sym == XKB_KEY_KP_Add)
    snprintf(out, cap, "C-+");
  else if (sym == XKB_KEY_minus || sym == XKB_KEY_underscore ||
           sym == XKB_KEY_KP_Subtract)
    snprintf(out, cap, "C--");
  else if (low >= 'a' && low <= 'z')
    snprintf(out, cap, "C-%c", (char)low);
}


static void format_ctrl_alt_token(xkb_keysym_t sym, char *out, size_t cap) {
  xkb_keysym_t low = xkb_keysym_to_lower(sym);
  const char *fkey = host_function_key_name(sym);

  out[0] = '\0';
  if (fkey)
    snprintf(out, cap, "C-A-%s", fkey);
  else if (low >= 'a' && low <= 'z')
    snprintf(out, cap, "C-A-%c", (char)low);
}


static void format_alt_token(xkb_keysym_t sym, char *out, size_t cap) {
  xkb_keysym_t low = xkb_keysym_to_lower(sym);
  const char *fkey = host_function_key_name(sym);

  out[0] = '\0';
  if (fkey)
    snprintf(out, cap, "A-%s", fkey);
  else if (sym == XKB_KEY_Delete || sym == XKB_KEY_KP_Delete)
    snprintf(out, cap, "A-Delete");
  else if (sym == XKB_KEY_BackSpace)
    snprintf(out, cap, "A-Backspace");
  else if (sym == XKB_KEY_equal || sym == XKB_KEY_KP_Equal)
    snprintf(out, cap, "A-=");
  else if (sym == XKB_KEY_greater)
    snprintf(out, cap, "A->");
  else if (sym == XKB_KEY_less)
    snprintf(out, cap, "A-<");
  else if (sym == XKB_KEY_comma || sym == XKB_KEY_KP_Separator)
    snprintf(out, cap, "A-,");
  else if (sym == XKB_KEY_period || sym == XKB_KEY_KP_Decimal)
    snprintf(out, cap, "A-.");
  else if (low == '/')
    snprintf(out, cap, "A-/");
  else if (sym == XKB_KEY_dollar || low == '$')
    snprintf(out, cap, "A-$");
  else if (sym == XKB_KEY_percent || low == '%')
    snprintf(out, cap, "A-%%");
  else if (sym >= XKB_KEY_1 && sym <= XKB_KEY_9)
    snprintf(out, cap, "A-%c", (char)('1' + (sym - XKB_KEY_1)));
  else if (sym >= XKB_KEY_KP_1 && sym <= XKB_KEY_KP_9)
    snprintf(out, cap, "A-%c", (char)('1' + (sym - XKB_KEY_KP_1)));
  else if (low >= 'a' && low <= 'z')
    snprintf(out, cap, "A-%c", (char)low);
}


static int host_modifier_keysym(xkb_keysym_t sym) {
  switch (sym) {
  case XKB_KEY_Shift_L:
  case XKB_KEY_Shift_R:
  case XKB_KEY_Control_L:
  case XKB_KEY_Control_R:
  case XKB_KEY_Alt_L:
  case XKB_KEY_Alt_R:
  case XKB_KEY_Meta_L:
  case XKB_KEY_Meta_R:
  case XKB_KEY_Super_L:
  case XKB_KEY_Super_R:
  case XKB_KEY_Hyper_L:
  case XKB_KEY_Hyper_R:
  case XKB_KEY_Caps_Lock:
  case XKB_KEY_Shift_Lock:
  case XKB_KEY_Num_Lock:
  case XKB_KEY_Scroll_Lock:
  case XKB_KEY_ISO_Level3_Shift:
  case XKB_KEY_ISO_Level5_Shift:
  case XKB_KEY_Mode_switch:
  case XKB_KEY_ISO_Next_Group:
  case XKB_KEY_ISO_Prev_Group:
  case XKB_KEY_ISO_First_Group:
  case XKB_KEY_ISO_Last_Group:
    return 1;
  default:
    return 0;
  }
}


/* Keys that edit or navigate repeat while held even if a layout gives them a
 * non-printable or dead symbol. All of these normally reach special_key_token
 * as well; listing them keeps the repeat rule explicit and layout-tolerant. */
static int host_nav_edit_keysym(xkb_keysym_t sym) {
  switch (sym) {
  case XKB_KEY_Left:
  case XKB_KEY_KP_Left:
  case XKB_KEY_Right:
  case XKB_KEY_KP_Right:
  case XKB_KEY_Up:
  case XKB_KEY_KP_Up:
  case XKB_KEY_Down:
  case XKB_KEY_KP_Down:
  case XKB_KEY_Home:
  case XKB_KEY_KP_Home:
  case XKB_KEY_End:
  case XKB_KEY_KP_End:
  case XKB_KEY_Page_Up:
  case XKB_KEY_Page_Down:
  case XKB_KEY_BackSpace:
  case XKB_KEY_Delete:
  case XKB_KEY_KP_Delete:
  case XKB_KEY_Return:
  case XKB_KEY_KP_Enter:
  case XKB_KEY_Tab:
  case XKB_KEY_KP_Tab:
  case XKB_KEY_ISO_Left_Tab:
    return 1;
  default:
    return 0;
  }
}


/* Synthetic key repeat eligibility: bare modifiers and function keys never
 * repeat, and a press that produces neither token nor text only repeats when
 * it is a navigation/editing key. Modifier transitions and releases cancel any
 * held repeat, so repeat ticks only ever fire for printable or navigation/
 * editing keys (function keys fire once per physical press). */
static int host_key_repeat_eligible(xkb_keysym_t sym, int modifier_key,
                                    int has_token, int has_text) {
  if (modifier_key)
    return 0;
  if (host_function_key_name(sym))
    return 0;
  return has_token || has_text || host_nav_edit_keysym(sym);
}


static int host_xkb_mod_active(struct xkb_state *st, const char *name) {
  if (!st || !name)
    return 0;
  return xkb_state_mod_name_is_active(st, name, XKB_STATE_MODS_EFFECTIVE) > 0;
}


static int host_xkb_alt_active(struct xkb_state *st) {
  /* XKB_MOD_NAME_ALT is Mod1 on standard keymaps; Meta/Super often live on
   * Mod4 (XKB_MOD_NAME_LOGO) or a layout-specific Meta/Alt modifier. Accept
   * either as the host's A- modifier so live Alt/Meta chords agree. */
  return host_xkb_mod_active(st, XKB_MOD_NAME_ALT) ||
         host_xkb_mod_active(st, XKB_MOD_NAME_LOGO) ||
         host_xkb_mod_active(st, "Meta") ||
         host_xkb_mod_active(st, "Alt");
}


int handle_key_event(Host *h, uint32_t key, uint32_t state,
                            int is_repeat) {
  xkb_keycode_t kc = (xkb_keycode_t)(key + 8);
  xkb_keysym_t sym = XKB_KEY_NoSymbol;
  char name[64];
  char text[64];
  char token[32];
  char pending_before[32];
  int pressed = state == WL_KEYBOARD_KEY_STATE_PRESSED;
  int composing = 0;
  int text_len = 0;
  int ctrl = 0;
  int alt = 0;
  int shift = 0;
  int plain_text = 0;
  int modifier_key = 0;
  int function_key = 0;
  int suppress_plus_repeat = 0;

  if (pressed)
    host_axis_abort_motion(h, "key");
  text[0] = '\0';
  name[0] = '\0';
  token[0] = '\0';
  pending_before[0] = '\0';
  if (h->xkb_state && !is_repeat)
    xkb_state_update_key(h->xkb_state, kc,
                         pressed ? XKB_KEY_DOWN : XKB_KEY_UP);
  if (h->xkb_state) {
    sym = xkb_state_key_get_one_sym(h->xkb_state, kc);
    ctrl = host_xkb_mod_active(h->xkb_state, XKB_MOD_NAME_CTRL) ||
           host_xkb_mod_active(h->xkb_state, "Ctrl");
    alt = host_xkb_alt_active(h->xkb_state);
    shift = host_xkb_mod_active(h->xkb_state, XKB_MOD_NAME_SHIFT);
  }
  xkb_keysym_get_name(sym, name, sizeof(name));
  if (pressed && h->xkb_state && !ctrl && !alt) {
    if (h->compose_state) {
      enum xkb_compose_feed_result fres =
          xkb_compose_state_feed(h->compose_state, sym);
      if (fres == XKB_COMPOSE_FEED_ACCEPTED) {
        enum xkb_compose_status status =
            xkb_compose_state_get_status(h->compose_state);
        if (status == XKB_COMPOSE_COMPOSED) {
          text_len = xkb_compose_state_get_utf8(h->compose_state, text,
                                                sizeof(text));
          xkb_compose_state_reset(h->compose_state);
        }
        else if (status == XKB_COMPOSE_COMPOSING) {
          composing = 1;
          text_len = 0;
        }
        else {
          text_len = xkb_state_key_get_utf8(h->xkb_state, kc, text,
                                            sizeof(text));
        }
      }
      else {
        text_len = xkb_state_key_get_utf8(h->xkb_state, kc, text,
                                          sizeof(text));
      }
    }
    else {
      text_len = xkb_state_key_get_utf8(h->xkb_state, kc, text, sizeof(text));
    }
  }
  if (text_len < 0)
    text_len = 0;
  text[text_len] = '\0';

  modifier_key = host_modifier_keysym(sym);
  function_key = host_function_key_name(sym) != NULL;
  if (pressed) {
    const char *special = NULL;

    if (ctrl && alt)
      format_ctrl_alt_token(sym, token, sizeof(token));
    else if (ctrl)
      format_ctrl_token(sym, token, sizeof(token));
    else if (alt)
      format_alt_token(sym, token, sizeof(token));
    else {
      special = special_key_token(sym);
      if (special)
        snprintf(token, sizeof(token), "%s", special);
      if (shift && (sym == XKB_KEY_Tab || sym == XKB_KEY_KP_Tab))
        snprintf(token, sizeof(token), "%s", "Shift-Tab");
      else if (!special && text_len > 0 && !composing) {
        plain_text = 1;
        if (text_len == 1 && (unsigned char)text[0] >= 32 &&
            (unsigned char)text[0] < 127) {
          token[0] = text[0];
          token[1] = '\0';
        }
      }
      if (!ctrl && !alt && token[0] == '\0' &&
          (sym == XKB_KEY_asciicircum ||
           (sym == XKB_KEY_dead_circumflex && h->svc &&
            host_entry_is_dir(host_focused_entry(h))))) {
        token[0] = '^';
        token[1] = '\0';
        plain_text = 0;
        if (sym == XKB_KEY_dead_circumflex && h->compose_state)
          xkb_compose_state_reset(h->compose_state);
      }
    }
    /* Some layouts make Alt+<letter> resolve to a dead/level key symbol;
     * fall back to the key's base-level letter so A-b still tokenizes. */
    if (alt && token[0] == '\0' && !modifier_key && h->xkb_state &&
        h->xkb_keymap) {
      const xkb_keysym_t *syms = NULL;
      int nsyms;
      xkb_layout_index_t layout =
          xkb_state_key_get_layout(h->xkb_state, kc);

      nsyms = xkb_keymap_key_get_syms_by_level(h->xkb_keymap, kc, layout, 0,
                                               &syms);
      if (nsyms > 0 && syms) {
        if (ctrl)
          format_ctrl_alt_token(syms[0], token, sizeof(token));
        else
          format_alt_token(syms[0], token, sizeof(token));
      }
    }
  }
  if (is_repeat &&
      (modifier_key || function_key || (token[0] == '\0' && text_len == 0))) {
    /* A repeat tick must never emit a modifier event, spam/stick a function
     * key, or dispatch an empty token; cancel the stale repeat key and stay
     * quiet. */
    if (h->repeat_key == key)
      h->repeat_key = 0;
    return 0;
  }
  snprintf(pending_before, sizeof(pending_before), "%s", h->pending_prefix);
  printf("key source=wayland keycode=%u keysym_name=%s text=%s state=%s "
         "repeat=%d composing=%d ctrl=%d alt=%d shift=%d token=%s modifier=%d "
         "pending=%s\n",
         key, name[0] ? name : "(none)", text[0] ? text : "(none)",
         pressed ? "pressed" : "released", is_repeat, composing, ctrl, alt,
         shift, token[0] ? token : "(none)", modifier_key,
         pending_before[0] ? pending_before : "(none)");
  fflush(stdout);

  /* In a focused Code view, + opens a fresh Code prompt like Enter; do not
   * let the held key then repeat '+' into the prompt it just opened. */
  if (pressed && token[0] == '+' && token[1] == '\0' && h->svc &&
      !host_prompt_focused(h) && !host_prompt_active(h)) {
    const ServiceViewEntry *pe = host_focused_entry(h);

    suppress_plus_repeat = pe && host_entry_is_code(pe);
  }

  if (pressed && host_context_menu_active(h) && !modifier_key) {
    char ctok[96];
    const char *src = token[0] ? token : (text[0] ? text : "");

    snprintf(ctok, sizeof(ctok), "%s", src ? src : "");
    if (is_repeat && h->repeat_key == key)
      h->repeat_key = 0;
    if (host_key_global_candidate(h, ctok))
      host_context_menu_cancel(h, "key_global", "key");
    else {
      (void)host_context_menu_key(h, ctok, "key");
      return 1;
    }
  }
  if (pressed) {
    if (ctrl && sym == XKB_KEY_q) {
      if (host_prompt_focused(h))
        (void)host_prompt_key(h, "C-q");
      else
        (void)host_quit_request_event(h, 0, "key", "C-q");
    }
    else if (modifier_key) {
      /* A bare modifier press/release (Shift/Control/Alt/Meta/...) is not a
       * key chord of its own: keep any pending C-x/C-h/C-c/A-g prefix alive
       * while the user transitions to the second key. */
      if (pending_before[0] != '\0') {
        printf("info key_modifier keysym_name=%s state=pressed pending=%s "
               "preserved=1\n",
               name[0] ? name : "(none)", pending_before);
        fflush(stdout);
      }
    }
    else if (h->pending_prefix[0] == '\0' && token[0] != '\0' &&
             strcmp(token, "Escape") == 0 && !host_prompt_focused(h) &&
             !host_prompt_active(h) && !host_view_search_active(h) &&
             !host_visual_active(h) && !host_buffers_active(h) &&
             !host_describe_active(h) && !host_about_active(h) &&
             !host_test_buf_active(h) &&
             !host_describe_command_active(h) &&
             !host_describe_bindings_active(h) && !host_options_active(h) &&
             !host_man_active(h) && !host_vc_active(h) &&
             !host_docker_active(h) &&
             !host_messages_active(h) && !host_attention_active(h) &&
             !host_utility_on_active_pane(h) &&
             !(h->svc && host_focused_entry(h) &&
               host_entry_is_code(host_focused_entry(h)) &&
               host_focused_entry(h)->pending_question &&
               host_focused_entry(h)->pending_question[0])) {
      (void)host_quit_request_event(h, 0, "key", "Escape");
    }
    else if (token[0] != '\0') {
      /* Single printable characters self-insert through the text path unless
       * they complete a pending prefix sequence. Everything else (chords,
       * modifiers, special keys) goes through the global/pending router in
       * host_apply_key_seq, matching script `key` actions. */
      if (plain_text && h->pending_prefix[0] == '\0') {
        /* Todo 107: active search_bar consumes printable chars before profile
         * key bindings (mapSearch lookup precedes regular Em.look). */
        if (!(token[0] && !token[1] && !host_prompt_focused(h) &&
              !host_search_prompt_active(h) &&
              host_profile_binding_apply(h, token, "key")))
          host_apply_text_input(h, text);
      }
      else
        host_apply_key_seq(h, token);
    }
    else if (plain_text && text[0]) {
      if (h->pending_prefix[0] != '\0') {
        if (strcmp(h->pending_prefix, "C-u") == 0 ||
            strncmp(h->pending_prefix, "C-u ", 4) == 0)
          host_universal_reset(h);
        host_pending_clear(h, "text_input");
      }
      else
        host_apply_text_input(h, text);
    }
    else if (h->pending_prefix[0] != '\0') {
      host_pending_clear(h, "empty_key");
    }
  }
  if (!pressed) {
    /* Releasing the repeating key or any modifier cancels repeat. A modifier
     * press cancels via the ineligible branch below so the previous key
     * cannot keep ticking while the modifier is held. */
    if (key == h->repeat_key || modifier_key)
      h->repeat_key = 0;
  }
  else if (!is_repeat) {
    if (suppress_plus_repeat)
      h->repeat_key = 0;
    else if (!host_key_repeat_eligible(sym, modifier_key, token[0] != '\0',
                                  text_len > 0) ||
        h->repeat_rate <= 0)
      h->repeat_key = 0;
    else {
      h->repeat_key = key;
      h->repeat_next_ms = now_ms() + (double)h->repeat_delay;
    }
  }
  return 1;
}


/* Fire one synthetic key repeat tick when due (or immediately for the
 * deterministic script hook). Modifier or empty-token repeats are suppressed
 * before dispatch so a held modifier can never spam key/repeat logs. */
int host_repeat_tick(Host *h, int force, const char *source) {
  xkb_keysym_t sym = XKB_KEY_NoSymbol;
  char name[64];
  uint32_t key;
  double now;
  int fired;

  if (!h)
    return 0;
  if (!h->repeat_key) {
    if (source && strcmp(source, "script") == 0) {
      printf("info key_repeat_tick source=script fired=0 key=0 "
             "keysym_name=(none) reason=no_key\n");
      fflush(stdout);
    }
    return 0;
  }
  key = h->repeat_key;
  if (h->repeat_rate <= 0) {
    if (source && strcmp(source, "script") == 0) {
      printf("info key_repeat_tick source=script fired=0 key=%u "
             "keysym_name=(none) reason=rate_zero\n", key);
      fflush(stdout);
    }
    return 0;
  }
  now = now_ms();
  if (!force && now < h->repeat_next_ms) {
    if (source && strcmp(source, "script") == 0) {
      printf("info key_repeat_tick source=script fired=0 key=%u "
             "keysym_name=(none) reason=delay\n", key);
      fflush(stdout);
    }
    return 0;
  }
  name[0] = '\0';
  if (h->xkb_state) {
    sym = xkb_state_key_get_one_sym(h->xkb_state,
                                    (xkb_keycode_t)(key + 8));
    xkb_keysym_get_name(sym, name, sizeof(name));
  }
  if (host_modifier_keysym(sym)) {
    printf("info key_repeat_tick source=%s fired=0 key=%u "
           "keysym_name=%s reason=modifier\n",
           source ? source : "script", key,
           name[0] ? name : "(none)");
    fflush(stdout);
    h->repeat_key = 0;
    return 0;
  }
  h->repeat_next_ms = now + 1000.0 / (double)h->repeat_rate;
  host_latency_source_push(h, HOST_LAT_SRC_REPEAT);
  host_latency_input_begin(h, "key", 1);
  fired = handle_key_event(h, key, WL_KEYBOARD_KEY_STATE_PRESSED, 1);
  host_latency_input_end(h);
  host_latency_source_pop(h);
  if (source && strcmp(source, "script") == 0) {
    printf("info key_repeat_tick source=script fired=%d key=%u "
           "keysym_name=%s reason=%s\n",
           fired ? 1 : 0, key, name[0] ? name : "(none)",
           fired ? "tick" : "empty");
    fflush(stdout);
  }
  return fired;
}


void host_repeat_status(Host *h) {
  xkb_keysym_t sym = XKB_KEY_NoSymbol;
  char name[64];
  int armed;

  if (!h)
    return;
  armed = h->repeat_key ? 1 : 0;
  name[0] = '\0';
  if (armed && h->xkb_state) {
    sym = xkb_state_key_get_one_sym(h->xkb_state,
                                    (xkb_keycode_t)(h->repeat_key + 8));
    xkb_keysym_get_name(sym, name, sizeof(name));
  }
  printf("info key_repeat_state armed=%d key=%u keysym_name=%s rate=%d "
         "delay=%d\n",
         armed, h->repeat_key,
         armed && name[0] ? name : "(none)", h->repeat_rate,
         h->repeat_delay);
  fflush(stdout);
}


/* ---------- pointer ---------- */

/* Resolved editable-text pointer target: geometry plus the exact byte offset
 * and line context needed by drag/shift/double/triple gestures. line_text is
 * borrowed from the current view/core snapshot only for the duration of the
 * call (never stored in selection drag state or logged). */
typedef struct PointerTarget {
  int ok;
  int source; /* 0 core, 1 service local, 2 service pane */
  char pane[96];
  char view[96];
  int line;
  int col;
  int offset;
  const char *line_text;
  int line_len;
  int line_start;
  int line_start_known;
  int has_newline;
  int missing_cap;
  char reason[160];
} PointerTarget;

static void host_pointer_target_init(PointerTarget *t) {
  if (!t)
    return;
  memset(t, 0, sizeof(*t));
  t->reason[0] = '\0';
}

/* Map one editable service entry line/column to a byte offset. Windowed mode
 * keeps the M7-T22 contract: local wide/combining/tab cell mapping from the
 * entry/window line text using point.offset/window line starts or the
 * read-only view-point(line,0) line origin; whole-column view-point is only a
 * fallback when line text is unavailable, and services without view-point
 * preserve the unsupported no-op path. */
static int host_windowed_target_offset(Host *h, const ServiceViewEntry *ae,
                                       int line, int col, PointerTarget *t) {
  char view_buf[160];
  const char *lt;
  char err[160];
  int missing_cap = 0;
  int have_offset = 0;
  int offset = -1;
  int line_start = 0;

  err[0] = '\0';
  snprintf(view_buf, sizeof(view_buf), "%s", ae && ae->id ? ae->id : "");
  if (line < 0)
    line = 0;
  if (col < 0)
    col = 0;
  t->view[0] = '\0';
  snprintf(t->view, sizeof(t->view), "%.95s", view_buf);
  t->line = line;
  t->col = col;
  lt = host_entry_line_for_render(h, ae, line);
  if (lt) {
    size_t llen = strlen(lt);

    t->line_text = lt;
    t->line_len = (int)llen;
    if (ae->has_point_offset &&
        host_window_line_start_offset(h, ae, line, &line_start)) {
      long long off = (long long)line_start +
                      (long long)offset_for_line_text(lt, llen, col);

      if (off >= 0 && off <= 0x7fffffffLL) {
        offset = (int)off;
        have_offset = 1;
        t->line_start = line_start;
        t->line_start_known = 1;
      }
      else
        snprintf(err, sizeof(err), "offset overflow");
    }
    if (!have_offset) {
      if (!service_client_has_offered(h->svc, "view-point"))
        missing_cap = 1;
      else if (service_client_view_point(h->svc, view_buf, line, 0,
                                         &line_start, err, sizeof(err)) == 0 &&
               line_start >= 0) {
        long long off = (long long)line_start +
                        (long long)offset_for_line_text(lt, llen, col);

        if (off >= 0 && off <= 0x7fffffffLL) {
          offset = (int)off;
          have_offset = 1;
          t->line_start = line_start;
          t->line_start_known = 1;
        }
        else
          snprintf(err, sizeof(err), "offset overflow");
      }
    }
  }
  else {
    if (!service_client_has_offered(h->svc, "view-point"))
      missing_cap = 1;
    else if (service_client_view_point(h->svc, view_buf, line, col,
                                       &offset, err, sizeof(err)) == 0 &&
             offset >= 0) {
      have_offset = 1;
      t->line_text = NULL;
      t->line_len = 0;
      t->line_start = 0;
      t->line_start_known = 0;
    }
  }
  if (have_offset) {
    t->offset = offset;
    t->has_newline = line + 1 < service_entry_line_count(ae);
    t->ok = 1;
    return 1;
  }
  t->missing_cap = missing_cap;
  if (missing_cap)
    snprintf(t->reason, sizeof(t->reason), "missing_capability_view_point");
  else
    snprintf(t->reason, sizeof(t->reason), "%s",
             err[0] ? err : "line_unavailable");
  return 0;
}

/* Legacy service entry offset mapping: full buffer text when present, else
 * the entry/window line text + known global line start. */
static int host_legacy_target_offset(Host *h, const ServiceViewEntry *ae,
                                     const ServiceView *v, int line, int col,
                                     PointerTarget *t) {
  const char *full = NULL;

  if (line < 0)
    line = 0;
  if (col < 0)
    col = 0;
  t->view[0] = '\0';
  if (ae && ae->id)
    snprintf(t->view, sizeof(t->view), "%s", ae->id);
  t->line = line;
  t->col = col;
  if (ae && ae->has_buffer_text && ae->text)
    full = ae->text;
  else if (v && v->has_buffer_text && v->buffer_text)
    full = v->buffer_text;
  if (full) {
    size_t total = strlen(full);
    size_t start = 0;
    size_t end = 0;

    line_bounds(full, total, line, &start, &end);
    t->offset = (int)(start + offset_for_line_text(full + start, end - start,
                                                   col));
    t->line_text = full + start;
    t->line_len = (int)(end - start);
    t->line_start = (int)start;
    t->line_start_known = 1;
    t->has_newline = end < total;
    t->ok = 1;
    return 1;
  }
  if (ae) {
    const char *lt = host_entry_line_for_render(h, ae, line);

    if (lt) {
      size_t llen = strlen(lt);
      size_t local = offset_for_line_text(lt, llen, col);
      int line_start = 0;
      int known = 0;

      if (ae->has_point_offset &&
          host_window_line_start_offset(h, ae, line, &line_start))
        known = 1;
      else if (line == 0) {
        line_start = 0;
        known = 1;
      }
      if (known) {
        t->offset = line_start + (int)local;
        t->line_text = lt;
        t->line_len = (int)llen;
        t->line_start = line_start;
        t->line_start_known = 1;
        t->has_newline = line + 1 < service_entry_line_count(ae);
        t->ok = 1;
        return 1;
      }
    }
  }
  snprintf(t->reason, sizeof(t->reason), "line_unavailable");
  return 0;
}

static int host_service_entry_target(Host *h, int source, const char *pane,
                                     const ServiceViewEntry *ae,
                                     const ServiceView *v, int line, int col,
                                     PointerTarget *t) {
  host_pointer_target_init(t);
  t->source = source;
  if (pane && pane[0])
    snprintf(t->pane, sizeof(t->pane), "%s", pane);
  if (h->windowed_on)
    return host_windowed_target_offset(h, ae, line, col, t);
  return host_legacy_target_offset(h, ae, v, line, col, t);
}

/* Resolve the editable text target under logical window coordinates. Used by
 * press gestures and drag motion (drag additionally requires the same pane
 * and view so dragging outside the originating pane is a no-op). */
static int host_pointer_target_at(Host *h, double lx, double ly, int drag,
                                  const char *want_pane,
                                  const char *want_view, PointerTarget *t) {
  int s;
  int bx;
  int by;

  host_pointer_target_init(t);
  snprintf(t->reason, sizeof(t->reason), "outside");
  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (by < h->content_top || by >= h->status_top)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      int cell_col = (int)floor(((double)bx - (double)h->margin_px) /
                                h->cell_w);
      int cell_row = (by - h->content_top) / h->line_h;
      const ServicePane *p = NULL;
      const ServiceViewEntry *ae;
      char pane_id[96];
      int has_tabs;
      int content_start;
      int line;
      int x0;
      int base_x0;
      int gutter_cols;
      int gutter_right;
      int text_x0;
      int raw;
      int col;
      int scroll_x;
      int i;

      pane_id[0] = '\0';
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];

        if (cell_col >= q->x && cell_col < q->x + q->cols &&
            cell_row >= q->y && cell_row < q->y + q->rows) {
          p = q;
          snprintf(pane_id, sizeof(pane_id), "%s", q->id ? q->id : "");
          break;
        }
      }
      if (!p)
        return 0;
      if (drag && want_pane && want_pane[0] &&
          strcmp(want_pane, pane_id) != 0)
        return 0;
      has_tabs = 0;
      (void)has_tabs;
      content_start = p->y + host_pane_modeline_rows(h, p);
      if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p) &&
          !host_prompt_panel_bottom_kind(h))
        content_start += host_prompt_panel_shift_rows(h, p);
      if (cell_row < content_start || cell_row >= p->y + p->rows)
        return 0;
      ae = p->view ? service_view_find_entry(v, p->view) : NULL;
      if (!ae || !host_entry_is_text_editable(ae))
        return 0;
      if (drag && want_view && want_view[0] && ae->id &&
          strcmp(want_view, ae->id) != 0)
        return 0;
      line = p->first_line + (cell_row - content_start);
      if (line < 0)
        line = 0;
      x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      base_x0 = x0 + 4 * s;
      gutter_cols = host_entry_gutter_cols(h, ae);
      gutter_right = gutter_cols > 0
          ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
          : base_x0;
      text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
      if (gutter_cols > 0 && bx < gutter_right)
        return 0;
      scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
      raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
      if (raw < 0)
        raw = 0;
      col = raw + scroll_x;
      t->source = 2;
      snprintf(t->pane, sizeof(t->pane), "%s", pane_id);
      return host_service_entry_target(h, 2, pane_id, ae, v, line, col, t);
    }
    {
      const ServiceViewEntry *ae = service_active_entry(v);
      int W = h->width * s;
      int row;
      int gutter_cols;
      int base_x0;
      int gutter_right;
      int text_x0;
      int raw;
      int col;
      char view_id[96];

      view_id[0] = '\0';
      if (bx < h->margin_px || bx >= W - h->margin_px)
        return 0;
      if (h->windowed_on) {
        if (!ae || !host_entry_is_text_editable(ae))
          return 0;
      }
      else {
        if (ae && !host_entry_is_text_editable(ae))
          return 0;
        if (!ae && !v->has_buffer)
          return 0;
      }
      if (ae && ae->id)
        snprintf(view_id, sizeof(view_id), "%s", ae->id);
      if (drag && (want_pane && want_pane[0]))
        return 0;
      if (drag && want_view && want_view[0] && view_id[0] &&
          strcmp(want_view, view_id) != 0)
        return 0;
      row = h->scroll_top + (by - host_local_content_y0(h)) / h->line_h;
      if (row < 0)
        row = 0;
      gutter_cols = host_service_local_gutter_cols(h, v);
      base_x0 = h->margin_px;
      gutter_right = gutter_cols > 0
          ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
          : base_x0;
      text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
      if (gutter_cols > 0 && bx < gutter_right)
        return 0;
      raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
      if (raw < 0)
        raw = 0;
      col = raw + (h->scroll_left > 0 ? h->scroll_left : 0);
      t->source = 1;
      snprintf(t->view, sizeof(t->view), "%s", view_id);
      return host_service_entry_target(h, 1, "", ae, v, row, col, t);
    }
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    const char *full = slice_current_text(h->core);
    size_t total;
    size_t start = 0;
    size_t end = 0;
    int W = h->width * s;
    int row;
    int gutter_cols;
    int base_x0;
    int gutter_right;
    int text_x0;
    int raw;
    int col;

    if (!full)
      return 0;
    if (bx < h->margin_px || bx >= W - h->margin_px)
      return 0;
    if (drag && want_pane && want_pane[0])
      return 0;
    if (drag && want_view && want_view[0])
      return 0;
    row = h->scroll_top + (by - host_local_content_y0(h)) / h->line_h;
    if (row < 0)
      row = 0;
    gutter_cols = host_core_gutter_cols(h);
    base_x0 = h->margin_px;
    gutter_right = gutter_cols > 0
        ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
        : base_x0;
    text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
    if (gutter_cols > 0 && bx < gutter_right)
      return 0;
    raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
    if (raw < 0)
      raw = 0;
    col = raw + (h->scroll_left > 0 ? h->scroll_left : 0);
    total = strlen(full);
    line_bounds(full, total, row, &start, &end);
    t->source = 0;
    t->line = row;
    t->col = col;
    t->offset = (int)(start + offset_for_line_text(full + start, end - start,
                                                   col));
    t->line_text = full + start;
    t->line_len = (int)(end - start);
    t->line_start = (int)start;
    t->line_start_known = 1;
    t->has_newline = end < total;
    t->ok = 1;
    return 1;
  }
  return 0;
}

static int host_pointer_overlay_blocks(Host *h) {
  if (!h)
    return 1;
  if (host_prompt_focused(h) || host_prompt_active(h))
    return 1;
  if (host_options_active(h) ||
      host_buffers_active(h) || host_man_active(h) ||
      host_vc_active(h) || host_docker_active(h) ||
      host_describe_active(h) || host_about_active(h) ||
      host_test_buf_active(h) ||
      host_describe_command_active(h) ||
      host_describe_bindings_active(h) || host_messages_active(h) ||
      host_attention_active(h))
    return 1;
  return 0;
}

static void host_pointer_log_windowed_unsupported(Host *h,
                                                  const PointerTarget *t) {
  char reason[200];

  if (!h || !t)
    return;
  if (t->missing_cap)
    snprintf(reason, sizeof(reason), "missing_capability_view_point");
  else
    snprintf(reason, sizeof(reason), "%s",
             t->reason[0] ? t->reason : "unsupported");
  if (t->missing_cap)
    printf("info windowed_click unsupported view=%s line=%d col=%d ok=0 "
           "code=\"%s\"\n", t->view, t->line, t->col, reason);
  else {
    char esc[200];

    log_escape_text(reason, esc, sizeof(esc));
    printf("info windowed_click unsupported view=%s line=%d col=%d ok=0 "
           "code=\"%s\"\n", t->view, t->line, t->col, esc);
  }
  fflush(stdout);
}

static void host_pointer_selection_state(Host *h, const PointerTarget *t,
                                         int *has_mark, int *mark_active,
                                         int *anchor, int *point) {
  *has_mark = 0;
  *mark_active = 0;
  *anchor = 0;
  *point = 0;
  if (!h)
    return;
  if (!h->svc) {
    if (!h->core)
      return;
    *has_mark = slice_has_mark(h->core) ? 1 : 0;
    *mark_active = slice_mark_active(h->core) ? 1 : 0;
    *point = (int)slice_point(h->core);
    *anchor = (*has_mark && *mark_active) ? (int)slice_mark(h->core) : *point;
    return;
  }
  {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *e = NULL;

    if (!v)
      return;
    if (t->source == 2 && t->view[0])
      e = service_view_find_entry(v, t->view);
    if (!e)
      e = service_active_entry(v);
    if (e && e->has_point_offset) {
      *has_mark = e->has_mark ? 1 : 0;
      *mark_active = e->mark_active ? 1 : 0;
      *point = e->point_offset;
      *anchor = (*has_mark && *mark_active) ? e->mark : *point;
      return;
    }
    *has_mark = v->has_mark ? 1 : 0;
    *mark_active = v->mark_active ? 1 : 0;
    *point = v->has_point_offset ? v->point : 0;
    *anchor = (*has_mark && *mark_active) ? v->mark : *point;
  }
}

static int host_pointer_char_class(const char *s, size_t len, size_t pos) {
  uint32_t cp = 0;
  int valid = 0;
  size_t step = host_utf8_decode(s, len, pos, &cp, &valid);

  if (step < 1)
    return 2;
  if (!valid)
    return 2;
  if (cp == ' ' || cp == '\t' || cp == '\r' || cp == '\n' || cp == 0xa0 ||
      cp == 0x1680 || (cp >= 0x2000 && cp <= 0x200a) || cp == 0x2028 ||
      cp == 0x2029 || cp == 0x202f || cp == 0x205f || cp == 0x3000)
    return 0;
  if ((cp >= '0' && cp <= '9') || (cp >= 'A' && cp <= 'Z') ||
      (cp >= 'a' && cp <= 'z') || cp == '_' || cp >= 0x80)
    return 1;
  return 2;
}

static size_t host_pointer_prev_cluster(const char *s, size_t len,
                                        size_t pos) {
  if (!s || pos == 0)
    return 0;
  if (pos > len)
    pos = len;
  pos--;
  while (pos > 0 && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos--;
  return pos;
}

static size_t host_pointer_next_cluster(const char *s, size_t len,
                                        size_t pos) {
  uint32_t cp = 0;
  int valid = 0;
  size_t step;

  if (!s || pos >= len)
    return len;
  step = host_utf8_decode(s, len, pos, &cp, &valid);
  if (step < 1)
    step = 1;
  if (pos + step > len)
    step = len - pos;
  return pos + step;
}

static int host_pointer_word_range(const PointerTarget *t, int offset,
                                   int *out_lo, int *out_hi) {
  const char *line;
  size_t len;
  size_t local;
  size_t from;
  size_t to;
  int cat;
  int bias;

  if (!t || !t->line_text || !t->line_start_known)
    return 0;
  line = t->line_text;
  len = (size_t)t->line_len;
  if (len == 0)
    return 0;
  local = offset >= t->line_start ? (size_t)(offset - t->line_start) : 0;
  if (local > len)
    local = len;
  bias = 1;
  if (local == 0)
    bias = 1;
  else if (local >= len)
    bias = -1;
  if (bias < 0) {
    to = len;
    from = host_pointer_prev_cluster(line, len, len);
  }
  else {
    from = local;
    to = host_pointer_next_cluster(line, len, local);
  }
  if (from >= len)
    from = host_pointer_prev_cluster(line, len, len);
  cat = host_pointer_char_class(line, len, from);
  while (from > 0) {
    size_t prev = host_pointer_prev_cluster(line, len, from);

    if (host_pointer_char_class(line, len, prev) != cat)
      break;
    from = prev;
  }
  while (to < len) {
    if (host_pointer_char_class(line, len, to) != cat)
      break;
    to = host_pointer_next_cluster(line, len, to);
  }
  if (to <= from)
    return 0;
  *out_lo = t->line_start + (int)from;
  *out_hi = t->line_start + (int)to;
  return 1;
}

static int host_pointer_line_range(const PointerTarget *t, int *out_lo,
                                   int *out_hi) {
  int lo;
  int hi;

  if (!t || !t->line_text || !t->line_start_known)
    return 0;
  lo = t->line_start;
  hi = t->line_start + t->line_len + (t->has_newline ? 1 : 0);
  if (hi <= lo)
    return 0;
  *out_lo = lo;
  *out_hi = hi;
  return 1;
}

static int host_apply_selection(Host *h, const PointerTarget *t, int anchor,
                                int point, const char *action) {
  char abuf[32];
  char pbuf[32];
  char view_esc[192];
  char pane_esc[192];
  int ok = 0;

  snprintf(abuf, sizeof(abuf), "%d", anchor);
  snprintf(pbuf, sizeof(pbuf), "%d", point);
  if (h) {
    host_pending_clear(h, "selection");
    host_shrug_clear(h);
    host_message_echo_clear(h);
  }
  if (h && h->svc) {
    char ev[160];

    snprintf(ev, sizeof(ev), "[\"command\",\"set-selection\",\"%s\",\"%s\"]",
             abuf, pbuf);
    if (host_send_apply_json(h, ev))
      ok = service_client_last_ok(h->svc) ? 1 : 0;
  }
  else if (h && h->core) {
    SliceResult res;
    const char *args[2];

    host_shrug_clear(h);
    host_message_echo_clear(h);
    h->page_goal_valid = 0;
    args[0] = abuf;
    args[1] = pbuf;
    slice_result_init(&res);
    ok = slice_command(h->core, "set-selection", args, 2, &res) ? 1 : 0;
    host_core_log_apply(h, "command", &res);
    slice_result_free(&res);
    h->redraw_needed = 1;
  }
  log_escape_text(t ? t->view : "", view_esc, sizeof(view_esc));
  log_escape_text(t ? t->pane : "", pane_esc, sizeof(pane_esc));
  printf("info selection action=%s source=pointer view=\"%s\" pane=\"%s\" "
         "line=%d col=%d anchor=%d point=%d ok=%d\n",
         action ? action : "select", view_esc, pane_esc, t ? t->line : 0,
         t ? t->col : 0, anchor, point, ok);
  fflush(stdout);
  return ok;
}

static void host_pointer_drag_start(Host *h, const PointerTarget *t,
                                    int granularity, int start_lo,
                                    int start_hi) {
  h->sel_drag_active = 1;
  h->sel_drag_source = t ? t->source : 0;
  snprintf(h->sel_drag_pane, sizeof(h->sel_drag_pane), "%s",
           t ? t->pane : "");
  snprintf(h->sel_drag_view, sizeof(h->sel_drag_view), "%s",
           t ? t->view : "");
  h->sel_drag_anchor = start_lo;
  h->sel_drag_granularity = granularity;
  h->sel_drag_start_lo = start_lo;
  h->sel_drag_start_hi = start_hi;
  h->sel_drag_last_anchor = 0;
  h->sel_drag_last_point = 0;
  h->sel_drag_have_last = 0;
  h->sel_drag_skip_logged = 0;
}

static void host_pointer_selection_press(Host *h, PointerTarget *t,
                                         int click_type, int shift) {
  int has_mark;
  int mark_active;
  int cur_anchor;
  int cur_point;
  int lo = 0;
  int hi = 0;
  int ok;

  if (!h || !t || !t->ok)
    return;
  if (host_pointer_overlay_blocks(h))
    return;
  host_pointer_selection_state(h, t, &has_mark, &mark_active, &cur_anchor,
                               &cur_point);
  if (click_type == 2 && host_pointer_word_range(t, t->offset, &lo, &hi)) {
    host_pointer_drag_start(h, t, 2, lo, hi);
    host_apply_selection(h, t, lo, hi, "double-click");
    h->sel_drag_last_anchor = lo;
    h->sel_drag_last_point = hi;
    h->sel_drag_have_last = 1;
    return;
  }
  if (click_type == 3 && host_pointer_line_range(t, &lo, &hi)) {
    host_pointer_drag_start(h, t, 3, lo, hi);
    host_apply_selection(h, t, lo, hi, "triple-click");
    h->sel_drag_last_anchor = lo;
    h->sel_drag_last_point = hi;
    h->sel_drag_have_last = 1;
    return;
  }
  if (click_type == 1 && shift) {
    int anchor = mark_active ? cur_anchor : cur_point;

    host_pointer_drag_start(h, t, 1, anchor, anchor);
    h->sel_drag_anchor = anchor;
    host_apply_selection(h, t, anchor, t->offset, "shift-click");
    h->sel_drag_last_anchor = anchor;
    h->sel_drag_last_point = t->offset;
    h->sel_drag_have_last = 1;
    return;
  }
  {
    char offbuf[32];

    snprintf(offbuf, sizeof(offbuf), "%d", t->offset);
    ok = 1;
    if (has_mark && !host_apply_command(h, "mark-unset", NULL))
      ok = 0;
    if (!host_apply_command(h, "set-point", offbuf))
      ok = 0;
    if (h->svc && h->windowed_on) {
      printf("info windowed_click view=%s line=%d col=%d offset=%d ok=1\n",
             t->view, t->line, t->col, t->offset);
      fflush(stdout);
    }
    printf("info selection action=click source=pointer view=\"%s\" "
           "pane=\"%s\" line=%d col=%d anchor=%d point=%d ok=%d\n",
           t->view, t->pane, t->line, t->col, t->offset, t->offset, ok);
    fflush(stdout);
    host_pointer_drag_start(h, t, 1, t->offset, t->offset);
  }
}

static void host_pointer_selection_motion(Host *h) {
  PointerTarget t;
  int anchor;
  int point;
  int lo = 0;
  int hi = 0;
  int have_range = 0;

  if (!h || !h->sel_drag_active)
    return;
  if (host_pointer_overlay_blocks(h)) {
    h->sel_drag_active = 0;
    return;
  }
  if (!host_pointer_target_at(h, h->pointer_x, h->pointer_y, 1,
                              h->sel_drag_pane, h->sel_drag_view, &t)) {
    if (!h->sel_drag_skip_logged) {
      char esc[200];

      log_escape_text(t.reason, esc, sizeof(esc));
      printf("info selection_drag skip=1 reason=%s view=\"%s\" pane=\"%s\"\n",
             esc, t.view, t.pane);
      fflush(stdout);
      h->sel_drag_skip_logged = 1;
    }
    return;
  }
  h->sel_drag_skip_logged = 0;
  if (h->sel_drag_granularity == 1) {
    anchor = h->sel_drag_anchor;
    point = t.offset;
  }
  else if (h->sel_drag_granularity == 2) {
    if (!host_pointer_word_range(&t, t.offset, &lo, &hi))
      return;
    have_range = 1;
  }
  else {
    if (!host_pointer_line_range(&t, &lo, &hi))
      return;
    have_range = 1;
  }
  if (have_range) {
    int ulo = lo < h->sel_drag_start_lo ? lo : h->sel_drag_start_lo;
    int uhi = hi > h->sel_drag_start_hi ? hi : h->sel_drag_start_hi;

    if (lo < h->sel_drag_start_lo) {
      anchor = uhi;
      point = ulo;
    }
    else {
      anchor = ulo;
      point = uhi;
    }
  }
  if (h->sel_drag_have_last && anchor == h->sel_drag_last_anchor &&
      point == h->sel_drag_last_point)
    return;
  if (!h->sel_drag_have_last && h->sel_drag_granularity == 1 &&
      anchor == point)
    return;
  host_apply_selection(h, &t, anchor, point, "drag");
  h->sel_drag_last_anchor = anchor;
  h->sel_drag_last_point = point;
  h->sel_drag_have_last = 1;
}

static void host_pointer_selection_release(Host *h, uint32_t time) {
  (void)time;
  if (!h || !h->sel_drag_active)
    return;
  printf("info selection_drag stop=1 active=1 anchor=%d point=%d\n",
         h->sel_drag_have_last ? h->sel_drag_last_anchor
                               : h->sel_drag_anchor,
         h->sel_drag_have_last ? h->sel_drag_last_point
                               : h->sel_drag_anchor);
  fflush(stdout);
  h->sel_drag_active = 0;
  h->sel_drag_source = 0;
  h->sel_drag_pane[0] = '\0';
  h->sel_drag_view[0] = '\0';
  h->sel_drag_have_last = 0;
  h->sel_drag_skip_logged = 0;
  if (h->primary_sel_sync_pending) {
    h->primary_sel_sync_pending = 0;
    (void)host_primary_sync(h, "selection_release");
  }
}

static int host_pointer_shift_active(Host *h) {
  if (!h || !h->xkb_state)
    return 0;
  return xkb_state_mod_name_is_active(h->xkb_state, XKB_MOD_NAME_SHIFT,
                                      XKB_STATE_MODS_EFFECTIVE) > 0;
}

static int host_pointer_click_type(Host *h, uint32_t time) {
  const uint32_t interval = 400;
  const double tolerance = 4.0;
  int count = 1;

  if (!h)
    return 1;
  if (h->click_last_valid && time >= h->click_last_time &&
      time - h->click_last_time <= interval &&
      fabs(h->pointer_x - h->click_last_x) <= tolerance &&
      fabs(h->pointer_y - h->click_last_y) <= tolerance)
    count = (h->click_last_count % 3) + 1;
  h->click_last_valid = 1;
  h->click_last_time = time;
  h->click_last_x = h->pointer_x;
  h->click_last_y = h->pointer_y;
  h->click_last_count = count;
  return count;
}

uint32_t host_pointer_script_next_time(Host *h) {
  if (!h)
    return 0;
  h->script_pointer_time += 1000;
  return h->script_pointer_time;
}

static const char *host_sb_target_name(int target) {
  switch (target) {
  case HOST_SB_TARGET_SERVICE_PANE:
    return "pane";
  case HOST_SB_TARGET_SERVICE_LOCAL:
    return "service";
  case HOST_SB_TARGET_CORE:
    return "core";
  case HOST_SB_TARGET_MAN:
    return "man";
  case HOST_SB_TARGET_VC:
    return "vc";
  case HOST_SB_TARGET_BUILTIN:
    return "builtin";
  case HOST_SB_TARGET_ASSIST:
    return "assist";
  case HOST_SB_TARGET_ASSIST_SECTION:
    return "assist-section";
  default:
    return "none";
  }
}


static int host_sb_apply(Host *h, int target, const char *pane, int is_h,
                         int value, int old, int max_scroll,
                         const char *source, const char *action) {
  int clamped = value;

  if (!h)
    return 0;
  if (clamped < 0)
    clamped = 0;
  if (clamped > max_scroll)
    clamped = max_scroll;
  if (target == HOST_SB_TARGET_SERVICE_PANE) {
    char esc[128];
    char fields[256];
    int moved = clamped != old;
    int ok;

    if (!pane || !pane[0])
      return 0;
    if (h->svc) {
      const ServiceView *sv = service_client_view(h->svc);
      const ServicePane *tp = NULL;
      int pi;

      if (sv) {
        for (pi = 0; pi < sv->n_panes; pi++) {
          if (sv->panes[pi].id && strcmp(sv->panes[pi].id, pane) == 0) {
            tp = &sv->panes[pi];
            break;
          }
        }
      }
      if (tp && host_utility_view_visible_on_pane(h, tp)) {
        printf("info host_scrollbar action=%s source=%s axis=%s target=pane "
               "pane=%s pos=%d old=%d max=%d moved=%d\n",
               action ? action : "scroll", source ? source : "",
               is_h ? "x" : "y", pane, clamped, old, max_scroll, moved);
        fflush(stdout);
        if (moved && !is_h)
          (void)host_utility_pane_scroll_to(
              h, tp, clamped, source ? source : "scrollbar");
        h->redraw_needed = 1;
        return 1;
      }
    }
    printf("info host_scrollbar action=%s source=%s axis=%s target=pane "
           "pane=%s pos=%d old=%d max=%d moved=%d\n",
           action ? action : "scroll", source ? source : "",
           is_h ? "x" : "y", pane, clamped, old, max_scroll, moved);
    fflush(stdout);
    if (!moved)
      return 1;
    if (json_escape_string(pane, esc, sizeof(esc)) != 0)
      return 0;
    if (is_h)
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"x\":%d", esc,
               clamped);
    else
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", esc,
               clamped);
    ok = host_send_window_request(h, "view-scroll", fields);
    h->redraw_needed = 1;
    return ok;
  }
  if (target == HOST_SB_TARGET_BUILTIN) {
    int kind = HOST_SPECIAL_VIEW_NONE;
    int moved = clamped != old;

    if (is_h)
      return 0;
    if (h->svc) {
      const ServiceView *sv = service_client_view(h->svc);

      if (sv && pane && pane[0]) {
        int pi;

        for (pi = 0; pi < sv->n_panes; pi++) {
          if (sv->panes[pi].id &&
              strcmp(sv->panes[pi].id, pane) == 0) {
            kind = host_special_pane_builtin_kind(h, &sv->panes[pi]);
            break;
          }
        }
      }
    }
    if (kind == HOST_SPECIAL_VIEW_NONE)
      kind = host_special_focused_builtin_kind(h);
    printf("info host_scrollbar action=%s source=%s axis=y target=builtin "
           "pane=%s pos=%d old=%d max=%d moved=%d\n",
           action ? action : "scroll", source ? source : "",
           pane ? pane : "", clamped, old, max_scroll, moved);
    fflush(stdout);
    if (!moved)
      return 1;
    if (host_builtin_scrollbar_apply(h, kind, pane, clamped, old, max_scroll,
                                     source, action))
      return 1;
    return 0;
  }
  if (target == HOST_SB_TARGET_ASSIST_SECTION) {
    int moved = clamped != old;

    printf("info host_scrollbar action=%s source=%s axis=%s "
           "target=assist-section pane=%s pos=%d old=%d max=%d moved=%d\n",
           action ? action : "scroll", source ? source : "",
           is_h ? "x" : "y", pane ? pane : "", clamped, old, max_scroll,
           moved);
    fflush(stdout);
    if (moved && !is_h)
      (void)host_assist_scroll_section_to(
          h, pane ? pane : "", clamped, source ? source : "scrollbar");
    return 1;
  }
  printf("info host_scrollbar action=%s source=%s axis=%s target=%s "
         "pos=%d old=%d max=%d moved=%d\n",
         action ? action : "scroll", source ? source : "",
         is_h ? "x" : "y", host_sb_target_name(target), clamped, old,
         max_scroll, clamped != old);
  fflush(stdout);
  if (clamped == old)
    return 1;
  if (target == HOST_SB_TARGET_SERVICE_LOCAL) {
    if (host_utility_on_active_pane(h) && !is_h) {
      (void)host_utility_pane_scroll_to(h, NULL, clamped,
                                        source ? source : "scrollbar");
      return 1;
    }
    if (is_h)
      h->scroll_left = clamped;
    else
      h->scroll_top = clamped;
    h->redraw_needed = 1;
    return 1;
  }
  if (target == HOST_SB_TARGET_CORE) {
    if (host_utility_on_active_pane(h) && !is_h) {
      (void)host_utility_pane_scroll_to(h, NULL, clamped,
                                        source ? source : "scrollbar");
      return 1;
    }
    if (is_h)
      h->scroll_left = clamped;
    else
      h->scroll_top = clamped;
    h->redraw_needed = 1;
    return 1;
  }
  if (target == HOST_SB_TARGET_MAN) {
    if (!is_h) {
      host_man_scroll_to(h, clamped, action ? action : "scrollbar",
                         clamped - old, source ? source : "pointer");
      return 1;
    }
    return 0;
  }
  if (target == HOST_SB_TARGET_VC) {
    if (!is_h) {
      host_vc_scroll_to(h, clamped, action ? action : "scrollbar",
                        clamped - old, source ? source : "pointer");
      return 1;
    }
    return 0;
  }
  if (target == HOST_SB_TARGET_ASSIST) {
    if (!is_h)
      (void)host_assist_scroll_to(h, clamped,
                                  source ? source : "scrollbar");
    return 1;
  }
  return 0;
}


static int host_sb_point_in(const Host *h, const HostScrollbarGeom *g,
                            int target, const char *pane, int bx, int by) {
  if (!h || !g || !g->present)
    return 0;
  if (bx < g->x0 || bx >= g->x1 || by < g->y0 || by >= g->y1)
    return 0;
  if (g->is_h && !host_sb_h_visible(h, g, target, pane))
    return 0;
  return 1;
}


static int host_sb_click_geom(Host *h, const HostScrollbarGeom *g, int target,
                              const char *pane, int bx, int by,
                              const char *source) {
  int coord;
  int step;
  int value;
  const char *action;

  if (!host_sb_point_in(h, g, target, pane, bx, by))
    return 0;
  coord = g->is_h ? bx : by;
  step = g->is_h ? 2 : 1;
  if (g->is_h) {
    if (coord < g->x0 + g->btn) {
      value = 0;
      action = "top";
    }
    else if (coord < g->x0 + 2 * g->btn) {
      value = g->pos - step;
      action = "line-up";
    }
    else if (coord >= g->x1 - g->btn) {
      value = g->max_scroll;
      action = "bottom";
    }
    else if (coord >= g->x1 - 2 * g->btn) {
      value = g->pos + step;
      action = "line-down";
    }
    else if (coord >= g->thumb_pos &&
             coord < g->thumb_pos + g->thumb_len) {
      int room = g->track_len - g->thumb_len;

      h->sb_drag_axis = 2;
      h->sb_drag_target = target;
      snprintf(h->sb_drag_pane, sizeof(h->sb_drag_pane), "%s",
               pane ? pane : "");
      h->sb_drag_start_px = (double)coord;
      h->sb_drag_start_pos = g->pos;
      h->sb_drag_last_pos = g->pos;
      h->sb_drag_max_scroll = g->max_scroll;
      h->sb_drag_room = room > 0 ? room : 0;
      printf("info scrollbar_drag action=start axis=x target=%s pane=%s "
             "pos=%d max=%d source=%s\n",
             host_sb_target_name(target), pane ? pane : "", g->pos,
             g->max_scroll, source ? source : "pointer");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    else {
      int room = g->track_len - g->thumb_len;
      int at = coord - g->track_x0 - g->thumb_len / 2;

      if (room > 0) {
        if (at < 0)
          at = 0;
        if (at > room)
          at = room;
        value = (int)llround((double)at * (double)g->max_scroll /
                             (double)room);
      }
      else
        value = g->pos;
      action = "track";
    }
  }
  else {
    if (coord < g->y0 + g->btn) {
      value = 0;
      action = "top";
    }
    else if (coord < g->y0 + 2 * g->btn) {
      value = g->pos - step;
      action = "line-up";
    }
    else if (coord >= g->y1 - g->btn) {
      value = g->max_scroll;
      action = "bottom";
    }
    else if (coord >= g->y1 - 2 * g->btn) {
      value = g->pos + step;
      action = "line-down";
    }
    else if (coord >= g->thumb_pos &&
             coord < g->thumb_pos + g->thumb_len) {
      int room = g->track_len - g->thumb_len;

      h->sb_drag_axis = 1;
      h->sb_drag_target = target;
      snprintf(h->sb_drag_pane, sizeof(h->sb_drag_pane), "%s",
               pane ? pane : "");
      h->sb_drag_start_px = (double)coord;
      h->sb_drag_start_pos = g->pos;
      h->sb_drag_last_pos = g->pos;
      h->sb_drag_max_scroll = g->max_scroll;
      h->sb_drag_room = room > 0 ? room : 0;
      printf("info scrollbar_drag action=start axis=y target=%s pane=%s "
             "pos=%d max=%d source=%s\n",
             host_sb_target_name(target), pane ? pane : "", g->pos,
             g->max_scroll, source ? source : "pointer");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    else {
      int room = g->track_len - g->thumb_len;
      int at = coord - g->track_y0 - g->thumb_len / 2;

      if (room > 0) {
        if (at < 0)
          at = 0;
        if (at > room)
          at = room;
        value = (int)llround((double)at * (double)g->max_scroll /
                             (double)room);
      }
      else
        value = g->pos;
      action = "track";
    }
  }
  return host_sb_apply(h, target, pane, g->is_h, value, g->pos,
                       g->max_scroll, source, action);
}


static int host_sb_geom_event(Host *h, const HostScrollbarGeom *g, int target,
                              const char *pane, int bx, int by, int click,
                              const char *source) {
  if (!host_sb_point_in(h, g, target, pane, bx, by))
    return 0;
  if (!click)
    return 1;
  return host_sb_click_geom(h, g, target, pane, bx, by, source);
}


static int host_builtin_scrollbar_pointer_at(Host *h, int bx, int by,
                                             int click, const char *source) {
  int s;
  int W;
  HostScrollbarGeom gv;

  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    int i;

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        int bkind = host_special_pane_builtin_kind(h, p);
        int x0, y0, x1, y1;
        int content_y0, content_rows;
        HostSpecialView saved;
        int ok;

        if (bkind == HOST_SPECIAL_VIEW_NONE ||
            bkind == HOST_SPECIAL_VIEW_MAN ||
            bkind == HOST_SPECIAL_VIEW_VC)
          continue;
        if (p->cols <= 0 || p->rows <= 0)
          continue;
        x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
        x1 = h->margin_px +
             (int)llround((double)(p->x + p->cols) * h->cell_w);
        y0 = h->content_top + p->y * h->line_h;
        y1 = h->content_top + (p->y + p->rows) * h->line_h;
        if (x0 < 0)
          x0 = 0;
        if (x1 > W)
          x1 = W;
        if (y0 < h->content_top)
          y0 = h->content_top;
        if (y1 > h->status_top)
          y1 = h->status_top;
        if (x1 <= x0 || y1 <= y0)
          continue;
        content_rows = host_pane_content_rows(h, p);
        if (content_rows < 1)
          content_rows = 1;
        content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
        if (content_y0 > y1)
          content_y0 = y1;
        if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
          int shift = host_prompt_panel_shift_rows(h, p);

          if (!host_prompt_panel_bottom_kind(h))
            content_y0 += shift * h->line_h;
          content_rows -= shift;
          if (content_rows < 1)
            content_rows = 1;
        }
        if (host_prompt_inline_goto_line(h) &&
            p == service_active_pane(v)) {
          content_y0 += h->line_h;
          content_rows -= 1;
          if (content_rows < 1)
            content_rows = 1;
        }
        saved = h->special;
        h->special.active = 1;
        h->special.kind = bkind;
        snprintf(h->special.pane, sizeof(h->special.pane), "%s",
                 p->id ? p->id : "");
        h->special.n_panes = 1;
        memset(h->special.panes, 0, sizeof(h->special.panes));
        if (p->id)
          snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s",
                   p->id);
        ok = host_builtin_scrollbar_geom(h, bkind, p, x0, y0, x1, y1,
                                         content_y0, content_rows, &gv);
        h->special = saved;
        if (ok &&
            host_sb_geom_event(h, &gv, HOST_SB_TARGET_BUILTIN,
                               p->id ? p->id : "", bx, by, click, source))
          return 1;
      }
      return 0;
    }
  }
  if (!h->svc && h->special.active &&
      h->special.kind != HOST_SPECIAL_VIEW_NONE &&
      h->special.kind != HOST_SPECIAL_VIEW_MAN &&
      h->special.kind != HOST_SPECIAL_VIEW_VC) {
    int x0 = h->margin_px;
    int x1 = W - h->margin_px;
    int y0 = h->content_top;
    int y1 = h->status_top;
    int content_y0;
    int content_rows;

    if (x1 <= x0 || y1 <= y0)
      return 0;
    content_y0 = host_local_content_y0(h);
    content_rows = host_local_content_rows(h);
    if (content_rows < 1)
      content_rows = 1;
    if (host_builtin_scrollbar_geom(h, h->special.kind, NULL, x0, y0, x1, y1,
                                    content_y0, content_rows, &gv) &&
        host_sb_geom_event(h, &gv, HOST_SB_TARGET_BUILTIN, "", bx, by,
                           click, source))
      return 1;
  }
  return 0;
}

static int host_scrollbar_pointer_common(Host *h, int bx, int by, int click,
                                         const char *source) {
  int s;
  int W;

  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  if (host_builtin_scrollbar_pointer_at(h, bx, by, click, source))
    return 1;
  {
    HostScrollbarGeom agv;
    int atarget = HOST_SB_TARGET_NONE;
    char apane[HOST_ASSIST_SECTION_KEY_CAP];

    apane[0] = '\0';
    if (host_assist_scrollbar_hit(h, bx, by, &agv, &atarget, apane,
                                  sizeof(apane)) &&
        host_sb_geom_event(h, &agv, atarget, apane, bx, by, click, source))
      return 1;
  }
  if ((host_buffers_active(h) || host_messages_active(h)) &&
      (!h->svc ||
       host_special_pane_at(h, h->pointer_x, h->pointer_y, NULL) != NULL))
    return 0;
  if (host_man_active(h)) {
    if (h->man.have_result && h->man.result.ok &&
        h->man.result.n_lines > 0) {
      const ServiceManResult *r = &h->man.result;
      const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
      int row_h = h->line_h > 0 ? h->line_h : 1;
      int pi;
      int handled_pane = 0;

      if (v && v->n_panes > 0) {
        for (pi = 0; pi < v->n_panes; pi++) {
          const ServicePane *p = &v->panes[pi];
          int x0;
          int x1;
          int content_y0;
          int content_rows;
          int content_bottom;
          int page_rows;
          int body_y0;
          int body_y1;
          HostScrollbarGeom gv;

          if (!p->id || !host_special_has_pane(h, p->id))
            continue;
          handled_pane = 1;
          x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          x1 = h->margin_px +
               (int)llround((double)(p->x + p->cols) * h->cell_w);
          content_y0 = h->content_top + p->y * h->line_h +
                       host_pane_modeline_rows(h, p) * h->line_h;
          content_rows = host_pane_content_rows(h, p);
          if (x0 < 0)
            x0 = 0;
          if (x1 > W)
            x1 = W;
          if (content_y0 < h->content_top)
            content_y0 = h->content_top;
          content_bottom = content_y0 + content_rows * row_h;
          if (content_bottom > h->status_top)
            content_bottom = h->status_top;
          if (content_rows < 1)
            content_rows = 1;
          page_rows = content_rows >= 4
                          ? content_rows - 3
                          : (content_rows > 1 ? content_rows - 1 : 1);
          if (page_rows < 1)
            page_rows = 1;
          body_y0 = content_y0 + row_h;
          body_y1 = content_rows >= 4 ? content_bottom - 2 * row_h
                                      : content_bottom;
          if (body_y1 > body_y0 &&
              host_sb_v_geom(s, x0, body_y0, x1, body_y1, r->n_lines,
                             page_rows, h->man.scroll_top, 0, 0, &gv) &&
              host_sb_geom_event(h, &gv, HOST_SB_TARGET_MAN, p->id, bx, by,
                                 click, source))
            return 1;
        }
      }
      if (!handled_pane) {
        int x0 = h->margin_px;
        int x1 = W - h->margin_px;
        int content_y0 = host_local_content_y0(h);
        int content_bottom = h->status_top;
        int content_rows = (content_bottom - content_y0) / row_h;
        int page_rows;
        int body_y0;
        int body_y1;
        HostScrollbarGeom gv;

        if (content_rows < 1)
          content_rows = 1;
        page_rows = content_rows >= 4
                        ? content_rows - 3
                        : (content_rows > 1 ? content_rows - 1 : 1);
        if (page_rows < 1)
          page_rows = 1;
        body_y0 = content_y0 + row_h;
        body_y1 = content_rows >= 4 ? content_bottom - 2 * row_h
                                    : content_bottom;
        if (body_y1 > body_y0 &&
            host_sb_v_geom(s, x0, body_y0, x1, body_y1, r->n_lines,
                           page_rows, h->man.scroll_top, 0, 0, &gv) &&
            host_sb_geom_event(h, &gv, HOST_SB_TARGET_MAN, "", bx, by,
                               click, source))
          return 1;
      }
    }
  }
  if (host_vc_active(h)) {
    int lines = host_vc_body_lines(h);

    if (h->vc.have_result && h->vc.result.ok && lines > 0) {
      const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
      int row_h = h->line_h > 0 ? h->line_h : 1;
      int pi;
      int handled_pane = 0;

      if (v && v->n_panes > 0) {
        for (pi = 0; pi < v->n_panes; pi++) {
          const ServicePane *p = &v->panes[pi];
          int x0, x1, content_y0, content_rows, content_bottom;
          int page_rows, body_y0, body_y1;
          HostScrollbarGeom gv;

          if (!p->id || !host_special_has_pane(h, p->id))
            continue;
          handled_pane = 1;
          x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          x1 = h->margin_px +
               (int)llround((double)(p->x + p->cols) * h->cell_w);
          content_y0 = h->content_top + p->y * h->line_h +
                       host_pane_modeline_rows(h, p) * h->line_h;
          content_rows = host_pane_content_rows(h, p);
          if (x0 < 0)
            x0 = 0;
          if (x1 > W)
            x1 = W;
          if (content_y0 < h->content_top)
            content_y0 = h->content_top;
          content_bottom = content_y0 + content_rows * row_h;
          if (content_bottom > h->status_top)
            content_bottom = h->status_top;
          if (content_rows < 1)
            content_rows = 1;
          page_rows = content_rows >= 4
                          ? content_rows - 3
                          : (content_rows > 1 ? content_rows - 1 : 1);
          if (page_rows < 1)
            page_rows = 1;
          body_y0 = content_y0 + row_h;
          body_y1 = content_rows >= 4 ? content_bottom - 2 * row_h
                                      : content_bottom;
          if (body_y1 > body_y0 &&
              host_sb_v_geom(s, x0, body_y0, x1, body_y1, lines,
                             page_rows, h->vc.scroll_top, 0, 0, &gv) &&
              host_sb_geom_event(h, &gv, HOST_SB_TARGET_VC, p->id, bx, by,
                                 click, source))
            return 1;
        }
      }
      if (!handled_pane) {
        int x0 = h->margin_px;
        int x1 = W - h->margin_px;
        int content_y0 = host_local_content_y0(h);
        int content_bottom = h->status_top;
        int content_rows = (content_bottom - content_y0) / row_h;
        int page_rows, body_y0, body_y1;
        HostScrollbarGeom gv;

        if (content_rows < 1)
          content_rows = 1;
        page_rows = content_rows >= 4
                        ? content_rows - 3
                        : (content_rows > 1 ? content_rows - 1 : 1);
        if (page_rows < 1)
          page_rows = 1;
        body_y0 = content_y0 + row_h;
        body_y1 = content_rows >= 4 ? content_bottom - 2 * row_h
                                    : content_bottom;
        if (body_y1 > body_y0 &&
            host_sb_v_geom(s, x0, body_y0, x1, body_y1, lines,
                           page_rows, h->vc.scroll_top, 0, 0, &gv) &&
            host_sb_geom_event(h, &gv, HOST_SB_TARGET_VC, "", bx, by,
                               click, source))
          return 1;
      }
    }
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      int i;

      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        const ServiceViewEntry *ae;
        int x0, y0, x1, y1;
        int has_tabs;
        int content_rows;
        int content_y0;
        int content_cols;
        int scroll_x;
        int pane_total;
        int p_max_x;
        int has_v;
        int has_h;
        int text_x1;
        char pane_key[96];
        HostScrollbarGeom gv;
        HostScrollbarGeom gh;

        if (p->cols <= 0 || p->rows <= 0)
          continue;
        if (h->special.active && p->id &&
            host_special_has_pane(h, p->id))
          continue;
        x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
        y0 = h->content_top + p->y * h->line_h;
        x1 = h->margin_px + (int)llround((double)(p->x + p->cols) * h->cell_w);
        y1 = h->content_top + (p->y + p->rows) * h->line_h;
        if (x0 < 0)
          x0 = 0;
        if (x1 > W)
          x1 = W;
        if (y0 < h->content_top)
          y0 = h->content_top;
        if (y1 > h->status_top)
          y1 = h->status_top;
        if (x1 <= x0 || y1 <= y0)
          continue;
        ae = p->view ? service_view_find_entry(v, p->view) : NULL;
        has_tabs = 0;
        (void)has_tabs;
        content_rows = host_pane_content_rows(h, p);
        if (content_rows < 1)
          content_rows = 1;
        content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
        if (host_utility_view_visible_on_pane(h, p)) {
          int total = 0;
          int scroll = 0;

          memset(&gv, 0, sizeof(gv));
          pane_key[0] = '\0';
          snprintf(pane_key, sizeof(pane_key), "%s", p->id ? p->id : "");
          if (host_utility_pane_metrics(h, p, &total, &scroll) &&
              total > content_rows &&
              host_sb_v_geom(s, x0, content_y0, x1, y1, total, content_rows,
                             scroll, 0, 0, &gv) &&
              host_sb_geom_event(h, &gv, HOST_SB_TARGET_SERVICE_PANE, pane_key,
                                 bx, by, click, source))
            return 1;
          continue;
        }
        {
          int is_dir = ae && ae->surface && strcmp(ae->surface, "dir") == 0;
          int body_y0 = content_y0;
          int content_bottom = y1;
          int sb_y1 = y1;

          if (host_utility_view_visible_on_pane(h, p))
            is_dir = 0;
          content_rows = host_pane_content_viewport(h, v, p, y0, y1, is_dir,
                                                    &content_y0, &body_y0,
                                                    &content_bottom);
          if (content_rows < 1)
            continue;
          sb_y1 = content_bottom;
          content_cols = host_pane_content_cols(p);
          scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
          pane_total = ae ? service_entry_line_count(ae) : 0;
          if (ae && host_entry_is_output(ae) &&
              host_pane_output_footer_rows(h, p) > 0)
            pane_total++;
          memset(&gv, 0, sizeof(gv));
          memset(&gh, 0, sizeof(gh));
          pane_key[0] = '\0';
          snprintf(pane_key, sizeof(pane_key), "%s", p->id ? p->id : "");
          {
            int sb_y0 = body_y0;
            int sb_visible = content_rows;

            if (ae && host_entry_is_processes(ae)) {
              sb_y0 = host_processes_table_y0(&ae->processes, content_y0,
                                             h->line_h);
              sb_visible = host_processes_table_rows(&ae->processes,
                                                     content_rows);
            }
            has_v = host_sb_v_geom(s, x0, sb_y0, x1, sb_y1, pane_total,
                                   sb_visible, p->first_line, 0, 0, &gv);
          }
          text_x1 = x1;
          if (has_v) {
            text_x1 = x1 - SCROLLBAR_W_LOGICAL * s;
            if (text_x1 < x0 + 4 * s)
              text_x1 = x1;
          }
          if (has_v &&
              host_sb_geom_event(h, &gv, HOST_SB_TARGET_SERVICE_PANE, pane_key,
                                 bx, by, click, source))
            return 1;
          p_max_x = ae ? host_pane_max_scroll_x(h, v, p, ae) : 0;
          has_h = host_sb_h_geom(s, x0, body_y0, text_x1, sb_y1, p_max_x,
                                 content_cols, scroll_x, &gh);
          if (has_h &&
              host_sb_geom_event(h, &gh, HOST_SB_TARGET_SERVICE_PANE, pane_key,
                                 bx, by, click, source))
            return 1;
        }
      }
      return 0;
    }
    {
      int x0 = h->margin_px;
      int x1 = W - h->margin_px;
      int y0 = host_local_content_y0(h);
      int y1 = h->status_top;
      int total;
      int max_x;
      int has_v;
      int text_x1;
      HostScrollbarGeom gv;
      HostScrollbarGeom gh;

      if (host_utility_on_active_pane(h) && !host_prompt_focused(h)) {
        int scroll = 0;

        memset(&gv, 0, sizeof(gv));
        if (host_utility_pane_metrics(h, NULL, &total, &scroll) &&
            total > host_local_content_rows(h) &&
            host_sb_v_geom(s, x0, y0, x1, y1, total,
                           host_local_content_rows(h), scroll, 0, 0, &gv) &&
            host_sb_geom_event(h, &gv, HOST_SB_TARGET_CORE, "", bx, by,
                               click, source))
          return 1;
        return 0;
      }
      if (h->windowed_on) {
        const ServiceViewEntry *ae = service_active_entry(v);

        total = ae ? service_entry_line_count(ae) : 1;
      }
      else
        total = v->has_buffer && v->buffer_text
                    ? count_lines(v->buffer_text, strlen(v->buffer_text)) : 1;
      memset(&gv, 0, sizeof(gv));
      memset(&gh, 0, sizeof(gh));
      has_v = host_sb_v_geom(s, x0, y0, x1, y1, total,
                             host_local_content_rows(h),
                             h->scroll_top, 0, 0, &gv);
      text_x1 = has_v ? x1 - SCROLLBAR_W_LOGICAL * s : x1;
      if (has_v &&
          host_sb_geom_event(h, &gv, HOST_SB_TARGET_SERVICE_LOCAL, "", bx, by,
                             click, source))
        return 1;
      max_x = host_service_local_max_scroll_x(h, v);
      if (host_sb_h_geom(s, x0, y0, text_x1, y1, max_x, h->vis_cols,
                         h->scroll_left, &gh) &&
          host_sb_geom_event(h, &gh, HOST_SB_TARGET_SERVICE_LOCAL, "", bx, by,
                             click, source))
        return 1;
      return 0;
    }
  }
  if (h->core && host_utility_on_active_pane(h) && !host_prompt_focused(h)) {
    int x0 = h->margin_px;
    int x1 = W - h->margin_px;
    int y0 = host_local_content_y0(h);
    int y1 = h->status_top;
    int total = 0;
    int scroll = 0;
    HostScrollbarGeom gv;

    memset(&gv, 0, sizeof(gv));
    if (host_utility_pane_metrics(h, NULL, &total, &scroll) &&
        total > h->vis_rows &&
        host_sb_v_geom(s, x0, y0, x1, y1, total, h->vis_rows, scroll, 0, 0,
                       &gv) &&
        host_sb_geom_event(h, &gv, HOST_SB_TARGET_CORE, "", bx, by, click,
                           source))
      return 1;
    return 0;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    int x0 = h->margin_px;
    int x1 = W - h->margin_px;
    int y0 = host_local_content_y0(h);
    int y1 = h->status_top;
    int total = count_lines(slice_current_text(h->core),
                            strlen(slice_current_text(h->core)));
    int max_x = host_core_max_scroll_x(h);
    int has_v;
    int text_x1;
    HostScrollbarGeom gv;
    HostScrollbarGeom gh;

    memset(&gv, 0, sizeof(gv));
    memset(&gh, 0, sizeof(gh));
    has_v = host_sb_v_geom(s, x0, y0, x1, y1, total, h->vis_rows,
                           h->scroll_top, 0, 0, &gv);
    text_x1 = has_v ? x1 - SCROLLBAR_W_LOGICAL * s : x1;
    if (has_v &&
        host_sb_geom_event(h, &gv, HOST_SB_TARGET_CORE, "", bx, by, click,
                           source))
      return 1;
    if (host_sb_h_geom(s, x0, y0, text_x1, y1, max_x, h->vis_cols,
                       h->scroll_left, &gh) &&
        host_sb_geom_event(h, &gh, HOST_SB_TARGET_CORE, "", bx, by, click,
                           source))
      return 1;
  }
  return 0;
}


static int host_scrollbar_pointer_click(Host *h, const char *source) {
  int s;
  int bx;
  int by;

  if (!h || !h->pointer_in)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  return host_scrollbar_pointer_common(h, bx, by, 1, source);
}


static int host_scrollbar_hit_at(Host *h, int bx, int by) {
  return host_scrollbar_pointer_common(h, bx, by, 0, NULL);
}


static void host_sb_update_hover(Host *h) {
  int s;
  int bx;
  int by;
  int W;
  int near = 0;

  if (!h)
    return;
  s = h->scale > 0 ? h->scale : 1;
  if (h->pointer_in && h->line_h > 0 && h->cell_w > 0.0) {
    bx = (int)(h->pointer_x * (double)s);
    by = (int)(h->pointer_y * (double)s);
    W = h->width * s;
    if (host_assist_contains(h, h->pointer_x, h->pointer_y))
      near = 0;
    else if (host_man_active(h))
      near = 0;
    else if (host_vc_active(h))
      near = 0;
    else if (host_docker_active(h))
      near = 0;
    else if (h->svc) {
      const ServiceView *v = service_client_view(h->svc);

      if (v && v->n_panes > 0) {
        int i;

        for (i = 0; i < v->n_panes; i++) {
          const ServicePane *p = &v->panes[i];
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int x1 = h->margin_px +
                   (int)llround((double)(p->x + p->cols) * h->cell_w);
          int y1 = h->content_top + (p->y + p->rows) * h->line_h;
          int bh = SCROLLBAR_H_LOGICAL * s;

          if (x0 < 0)
            x0 = 0;
          if (x1 > W)
            x1 = W;
          if (y1 > h->status_top)
            y1 = h->status_top;
          if (bx >= x0 && bx < x1 && by >= y1 - bh && by < y1)
            near = 1;
        }
      }
      else {
        int bh = SCROLLBAR_H_LOGICAL * s;
        int x0 = h->margin_px;
        int x1 = W - h->margin_px;
        int y1 = h->status_top;

        near = bx >= x0 && bx < x1 && by >= y1 - bh && by < y1;
      }
    }
    else if (h->core) {
      int bh = SCROLLBAR_H_LOGICAL * s;
      int x0 = h->margin_px;
      int x1 = W - h->margin_px;
      int y1 = h->status_top;

      near = bx >= x0 && bx < x1 && by >= y1 - bh && by < y1;
    }
  }
  if (near != h->sb_hover_near) {
    h->sb_hover_near = near;
    h->redraw_needed = 1;
  }
}


static void host_sb_drag_motion(Host *h) {
  int s;
  double coord;
  long long value;
  int max_scroll;

  if (!h || h->sb_drag_axis == 0)
    return;
  s = h->scale > 0 ? h->scale : 1;
  coord = (h->sb_drag_axis == 1 ? h->pointer_y : h->pointer_x) * (double)s;
  value = h->sb_drag_start_pos;
  if (h->sb_drag_room > 0)
    value = h->sb_drag_start_pos +
            (long long)llround((coord - h->sb_drag_start_px) *
                               (double)h->sb_drag_max_scroll /
                               (double)h->sb_drag_room);
  max_scroll = h->sb_drag_max_scroll;
  if (value < 0)
    value = 0;
  if (value > max_scroll)
    value = max_scroll;
  if ((int)value != h->sb_drag_last_pos) {
    int old = h->sb_drag_last_pos;

    h->sb_drag_last_pos = (int)value;
    host_sb_apply(h, h->sb_drag_target, h->sb_drag_pane,
                  h->sb_drag_axis == 2, (int)value, old, max_scroll,
                  "pointer", "drag");
  }
}


static void host_confirm_update_hover(Host *h, const char *source) {
  int hit = -1;

  if (!h)
    return;
  if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind))
    hit = host_confirm_dialog_hit(h, h->pointer_x, h->pointer_y);
  if (hit != h->host_prompt_confirm_hover) {
    h->host_prompt_confirm_hover = hit;
    if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind)) {
      printf("info host_prompt_dialog_hover active=1 kind=%s hover=%s "
             "selected=%d source=%s event=hover\n",
             h->host_prompt_kind,
             hit == 0 ? "yes" : (hit == 1 ? "no" : (hit == 2 ? "cancel" : "none")),
             h->host_prompt_confirm_selection, source ? source : "pointer");
      fflush(stdout);
      h->redraw_needed = 1;
    }
  }
}



int host_pane_split_hit(Host *h, double lx, double ly, int *out_index) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int band;
  int best_idx = -1;
  int best_dist = 0;
  int i;

  if (out_index)
    *out_index = -1;
  if (!h || !h->svc || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_splits <= 0 || v->n_panes <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (by < h->content_top || by >= h->status_top)
    return 0;
  band = 3 * s;
  if (band < 3)
    band = 3;
  for (i = 0; i < v->n_splits; i++) {
    const ServiceSplit *sp = &v->splits[i];
    int dist;

    if (!sp->orientation || sp->cols <= 0 || sp->rows <= 0)
      continue;
    if (strcmp(sp->orientation, "vertical") == 0) {
      int divider_px = h->margin_px +
          (int)llround((double)sp->divider * h->cell_w);
      int y0 = h->content_top + sp->y * h->line_h;
      int y1 = h->content_top + (sp->y + sp->rows) * h->line_h;

      if (y1 > h->status_top)
        y1 = h->status_top;
      if (by < y0 || by >= y1)
        continue;
      dist = abs(bx - divider_px);
      if (dist <= band && (best_idx < 0 || dist < best_dist)) {
        best_idx = i;
        best_dist = dist;
      }
    }
    else if (strcmp(sp->orientation, "horizontal") == 0) {
      int divider_py = h->content_top + sp->divider * h->line_h;
      int x0 = h->margin_px +
          (int)llround((double)sp->x * h->cell_w);
      int x1 = h->margin_px +
          (int)llround((double)(sp->x + sp->cols) * h->cell_w);

      if (x1 > h->width)
        x1 = h->width;
      if (bx < x0 || bx >= x1)
        continue;
      dist = abs(by - divider_py);
      if (dist <= band && (best_idx < 0 || dist < best_dist)) {
        best_idx = i;
        best_dist = dist;
      }
    }
  }
  if (best_idx >= 0 && out_index)
    *out_index = best_idx;
  return best_idx >= 0;
}


static const ServiceSplit *host_pane_drag_find_split(Host *h) {
  const ServiceView *v;
  int i;

  if (!h || !h->svc || !h->pdrag_split[0])
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  for (i = 0; i < v->n_splits; i++) {
    if (v->splits[i].path &&
        strcmp(v->splits[i].path, h->pdrag_split) == 0)
      return &v->splits[i];
  }
  return NULL;
}


static void host_pane_drag_reset(Host *h) {
  if (!h)
    return;
  h->pdrag_active = 0;
  h->pdrag_split[0] = '\0';
  h->pdrag_orientation = 0;
  h->pdrag_split_x = 0;
  h->pdrag_split_y = 0;
  h->pdrag_split_cols = 0;
  h->pdrag_split_rows = 0;
  h->pdrag_ratio = 0.0;
  h->pdrag_last_ratio = 0.0;
  h->pdrag_pending_ratio = 0.0;
  h->pdrag_pending = 0;
  h->pdrag_last_send_ms = 0.0;
  h->pdrag_next_send_ms = 0.0;
  h->pdrag_requests = 0;
  h->pdrag_down_x = 0.0;
  h->pdrag_down_y = 0.0;
  h->pdrag_moved = 0;
}


void host_pane_drag_cancel(Host *h, const char *reason) {
  if (!h || !h->pdrag_active)
    return;
  printf("info pane_resize action=cancel split=%s orientation=%s ratio=%.4f "
         "pending=%d requests=%d reason=%s source=pointer\n",
         h->pdrag_split,
         h->pdrag_orientation ? "horizontal" : "vertical",
         h->pdrag_ratio, h->pdrag_pending, h->pdrag_requests,
         reason ? reason : "cancel");
  fflush(stdout);
  host_pane_drag_reset(h);
  h->redraw_needed = 1;
}


static int host_pane_drag_start(Host *h, int idx) {
  const ServiceView *v;
  const ServiceSplit *sp;
  double now;

  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (!v || idx < 0 || idx >= v->n_splits)
    return 0;
  sp = &v->splits[idx];
  if (!sp->path || !sp->orientation)
    return 0;
  snprintf(h->pdrag_split, sizeof(h->pdrag_split), "%s", sp->path);
  h->pdrag_orientation = strcmp(sp->orientation, "horizontal") == 0 ? 1 : 0;
  h->pdrag_split_x = sp->x;
  h->pdrag_split_y = sp->y;
  h->pdrag_split_cols = sp->cols;
  h->pdrag_split_rows = sp->rows;
  h->pdrag_ratio = sp->ratio > 0.0 ? sp->ratio : 0.5;
  h->pdrag_last_ratio = h->pdrag_ratio;
  h->pdrag_pending_ratio = h->pdrag_ratio;
  h->pdrag_pending = 0;
  now = now_ms();
  h->pdrag_last_send_ms = now - 1000.0;
  h->pdrag_next_send_ms = now;
  h->pdrag_requests = 0;
  h->pdrag_down_x = h->pointer_x;
  h->pdrag_down_y = h->pointer_y;
  h->pdrag_moved = 0;
  h->pdrag_active = 1;
  printf("info pane_resize action=start split=%s orientation=%s ratio=%.4f "
         "divider=%d source=pointer\n",
         h->pdrag_split, sp->orientation, h->pdrag_ratio, sp->divider);
  fflush(stdout);
  return 1;
}


static double host_pane_drag_ratio_at(Host *h, double lx, double ly) {
  const ServiceSplit *sp = host_pane_drag_find_split(h);
  int s = h->scale > 0 ? h->scale : 1;
  double px = lx * (double)s;
  double py = ly * (double)s;
  double ratio;
  double top;
  double height;
  double left;
  double width;

  if (!sp)
    return -1.0;
  if (h->pdrag_orientation) {
    top = (double)h->content_top + (double)sp->y * (double)h->line_h;
    height = (double)sp->rows * (double)h->line_h;

    if (height <= 0.0)
      return -1.0;
    ratio = (py - top) / height;
  }
  else {
    left = (double)h->margin_px + (double)sp->x * h->cell_w;
    width = (double)sp->cols * h->cell_w;

    if (width <= 0.0)
      return -1.0;
    ratio = (px - left) / width;
  }
  if (ratio < 0.1)
    ratio = 0.1;
  if (ratio > 0.9)
    ratio = 0.9;
  return ratio;
}


static int host_pane_drag_send(Host *h, double ratio, const char *source) {
  char fields[768];
  char esc[512];
  int ok;

  if (!h || !h->pdrag_active)
    return 0;
  if (fabs(ratio - h->pdrag_last_ratio) < 1e-6) {
    h->pdrag_pending = 0;
    return 0;
  }
  if (json_escape_string(h->pdrag_split, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"resize\",\"split\":\"%s\",\"ratio\":%.6f",
           esc, ratio);
  printf("info pane_resize action=request split=%s orientation=%s ratio=%.4f "
         "previous=%.4f source=%s\n", h->pdrag_split,
         h->pdrag_orientation ? "horizontal" : "vertical", ratio,
         h->pdrag_last_ratio, source ? source : "pointer");
  fflush(stdout);
  ok = host_send_window_request(h, "pane", fields);
  if (!ok || !service_client_last_ok(h->svc)) {
    const char *code = service_client_last_code(h->svc);
    char why[96];

    snprintf(why, sizeof(why), "response_%s",
             code && code[0] ? code : "error");
    host_pane_drag_cancel(h, why);
    return 0;
  }
  h->pdrag_last_ratio = ratio;
  h->pdrag_ratio = ratio;
  h->pdrag_pending = 0;
  h->pdrag_requests++;
  h->pdrag_last_send_ms = now_ms();
  h->pdrag_next_send_ms = h->pdrag_last_send_ms + 24.0;
  h->redraw_needed = 1;
  return 1;
}


static void host_pane_drag_motion(Host *h, double lx, double ly,
                                  const char *source) {
  double ratio;

  if (!h || !h->pdrag_active)
    return;
  if (lx != h->pdrag_down_x || ly != h->pdrag_down_y)
    h->pdrag_moved = 1;
  ratio = host_pane_drag_ratio_at(h, lx, ly);
  if (ratio < 0.0) {
    host_pane_drag_cancel(h, "missing_split");
    return;
  }
  if (fabs(ratio - h->pdrag_last_ratio) < 1e-6) {
    h->pdrag_pending = 0;
    h->pdrag_pending_ratio = ratio;
    return;
  }
  h->pdrag_pending_ratio = ratio;
  if (!host_input_async_enabled(h)) {
    (void)host_pane_drag_send(h, ratio, source);
    return;
  }
  if (now_ms() >= h->pdrag_next_send_ms) {
    (void)host_pane_drag_send(h, ratio, source);
    return;
  }
  h->pdrag_pending = 1;
}


void host_pane_drag_tick(Host *h) {
  if (!h || !h->pdrag_active || !h->pdrag_pending)
    return;
  if (now_ms() < h->pdrag_next_send_ms)
    return;
  (void)host_pane_drag_send(h, h->pdrag_pending_ratio, "pointer");
}


static void host_pane_drag_release(Host *h) {
  double ratio = -1.0;

  if (!h || !h->pdrag_active)
    return;
  ratio = host_pane_drag_ratio_at(h, h->pointer_x, h->pointer_y);
  if (ratio < 0.0) {
    host_pane_drag_cancel(h, "missing_split");
    return;
  }
  if (h->pdrag_moved &&
      (fabs(ratio - h->pdrag_last_ratio) >= 1e-6 || h->pdrag_pending))
    (void)host_pane_drag_send(h, ratio, "pointer");
  if (!h->pdrag_active)
    return;
  printf("info pane_resize action=stop split=%s orientation=%s ratio=%.4f "
         "requests=%d source=pointer\n",
         h->pdrag_split,
         h->pdrag_orientation ? "horizontal" : "vertical",
         h->pdrag_ratio, h->pdrag_requests);
  fflush(stdout);
  host_pane_drag_reset(h);
  h->redraw_needed = 1;
}


typedef struct {
  int visible;
  char kind[16];
  char text[384];
  int x0, y0, x1, y1;
} HostHoverSnapshot;

static void host_hover_snapshot(Host *h, HostHoverSnapshot *snap) {
  HostHoverTooltipGeom g;
  int s;
  int w;
  int hgt;

  if (snap) {
    snap->visible = 0;
    snap->kind[0] = '\0';
    snap->text[0] = '\0';
    snap->x0 = snap->y0 = snap->x1 = snap->y1 = 0;
  }
  if (!h || !snap)
    return;
  s = h->scale > 0 ? h->scale : 1;
  w = h->width * s;
  hgt = h->height * s;
  memset(&g, 0, sizeof(g));
  if (host_hover_tooltip_geom(h, w, hgt, &g) && g.visible) {
    snap->visible = 1;
    snprintf(snap->kind, sizeof(snap->kind), "%s", g.kind_name);
    snprintf(snap->text, sizeof(snap->text), "%s", g.text);
    snap->x0 = g.x0;
    snap->y0 = g.y0;
    snap->x1 = g.x1;
    snap->y1 = g.y1;
  }
}

static void host_hover_redraw_compare(Host *h, const HostHoverSnapshot *old) {
  HostHoverSnapshot cur;
  int changed;

  if (!h)
    return;
  host_hover_snapshot(h, &cur);
  if (!old)
    changed = cur.visible;
  else
    changed = old->visible != cur.visible ||
              (cur.visible &&
               (strcmp(old->kind, cur.kind) != 0 ||
                strcmp(old->text, cur.text) != 0 ||
                old->x0 != cur.x0 || old->y0 != cur.y0 ||
                old->x1 != cur.x1 || old->y1 != cur.y1));
  if (changed)
    h->redraw_needed = 1;
}

static void host_pointer_enter_state(Host *h, uint32_t serial, double lx,
                                     double ly) {
  h->pointer_in = 1;
  h->pointer_enter_serial = serial;
  h->cursor_set = 0;
  h->cursor_desired_kind = HOST_CURSOR_KIND_DEFAULT;
  h->cursor_fallback = 0;
  h->pointer_x = lx;
  h->pointer_y = ly;
  if (host_modeline_dir_pointer_redraw(h, lx, ly) ||
      host_attention_dir_pointer_redraw(h, lx, ly))
    h->redraw_needed = 1;
  if (host_generation_control_at(h, lx, ly) ||
      host_calendar_control_at(h, lx, ly) ||
      host_split_control_at(h, lx, ly) ||
      host_options_control_at(h, lx, ly) ||
      host_attention_control_at(h, lx, ly))
    h->redraw_needed = 1;
  host_confirm_update_hover(h, "enter");
  (void)host_test_buf_pointer_hover(h, lx, ly, "enter");
  host_sb_update_hover(h);
  host_cursor_refresh(h, "enter");
  host_hover_redraw_compare(h, NULL);
}


static void host_pointer_leave_state(Host *h, uint32_t serial) {
  int was_dir = h && h->pointer_in
      ? host_modeline_dir_pointer_redraw(h, h->pointer_x, h->pointer_y) : 0;
  int was_adir = h && h->pointer_in
      ? host_attention_dir_pointer_redraw(h, h->pointer_x, h->pointer_y) : 0;
  int was_cal = h && h->pointer_in &&
                (host_generation_control_at(h, h->pointer_x, h->pointer_y) ||
                 host_calendar_control_at(h, h->pointer_x, h->pointer_y) ||
                 host_split_control_at(h, h->pointer_x, h->pointer_y) ||
                 host_options_control_at(h, h->pointer_x, h->pointer_y) ||
                 host_attention_control_at(h, h->pointer_x, h->pointer_y));
  HostHoverSnapshot old_hover;

  host_hover_snapshot(h, &old_hover);
  host_cursor_leave(h, serial);
  h->pointer_in = 0;
  h->pointer_enter_serial = 0;
  if (was_dir || was_adir || was_cal || old_hover.visible)
    h->redraw_needed = 1;
  if (host_context_menu_active(h) && h->context_menu.hover >= 0) {
    h->context_menu.hover = -1;
    h->redraw_needed = 1;
  }
  if (host_visual_pending_click(h))
    host_visual_cancel_pending(h, "leave");
  if (h->visual_sel.dragging)
    host_visual_pointer_drag_finish(h, "leave");
  host_pane_drag_cancel(h, "leave");
  host_assist_drag_cancel(h, "leave");
  host_window_move_cancel(h, "leave");
  host_axis_abort_motion(h, "leave");
  host_confirm_update_hover(h, "leave");
  host_test_buf_pointer_leave(h);
  host_sb_update_hover(h);
}


static void pointer_enter(void *data, struct wl_pointer *pointer,
                          uint32_t serial, struct wl_surface *surface,
                          wl_fixed_t surface_x, wl_fixed_t surface_y) {
  Host *h = data;
  double lx = wl_fixed_to_double(surface_x);
  double ly = wl_fixed_to_double(surface_y);

  (void)pointer;
  (void)surface;
  h->cursor_test_raw = 0;
  printf("pointer enter serial=%u x=%.2f y=%.2f\n", serial, lx, ly);
  fflush(stdout);
  host_pointer_enter_state(h, serial, lx, ly);
}


static void pointer_leave(void *data, struct wl_pointer *pointer,
                          uint32_t serial, struct wl_surface *surface) {
  Host *h = data;

  (void)pointer;
  (void)surface;
  printf("pointer leave serial=%u\n", serial);
  fflush(stdout);
  host_pointer_leave_state(h, serial);
}


void host_pointer_script_enter(Host *h, double lx, double ly) {
  if (!h)
    return;
  h->cursor_test_raw = 1;
  h->cursor_test_serial++;
  if (h->cursor_test_serial == 0)
    h->cursor_test_serial = 1;
  printf("pointer enter serial=%u x=%.2f y=%.2f source=script\n",
         h->cursor_test_serial, lx, ly);
  fflush(stdout);
  host_pointer_enter_state(h, h->cursor_test_serial, lx, ly);
}


void host_pointer_script_leave(Host *h) {
  uint32_t serial;

  if (!h)
    return;
  serial = h->pointer_enter_serial;
  printf("pointer leave serial=%u source=script\n", serial);
  fflush(stdout);
  host_pointer_leave_state(h, serial);
}


static void host_pointer_motion_event(Host *h, uint32_t time, double lx,
                                      double ly) {
  int was_dir;
  int is_dir;
  int was_cal;
  int is_cal;
  HostHoverSnapshot old_hover;

  (void)time;
  host_hover_snapshot(h, &old_hover);
  was_dir = h->pointer_in
      ? (host_modeline_dir_pointer_redraw(h, h->pointer_x, h->pointer_y) ||
         host_attention_dir_pointer_redraw(h, h->pointer_x, h->pointer_y))
      : 0;
  was_cal = h->pointer_in &&
            (host_generation_control_at(h, h->pointer_x, h->pointer_y) ||
             host_calendar_control_at(h, h->pointer_x, h->pointer_y) ||
             host_split_control_at(h, h->pointer_x, h->pointer_y) ||
             host_options_control_at(h, h->pointer_x, h->pointer_y) ||
             host_attention_control_at(h, h->pointer_x, h->pointer_y));
  h->pointer_x = lx;
  h->pointer_y = ly;
  if (h->adrag_active)
    host_assist_drag_motion(h, lx, ly, "pointer");
  is_dir = host_modeline_dir_pointer_redraw(h, lx, ly) ||
           host_attention_dir_pointer_redraw(h, lx, ly);
  is_cal = host_generation_control_at(h, lx, ly) ||
           host_calendar_control_at(h, lx, ly) ||
           host_split_control_at(h, lx, ly) ||
           host_options_control_at(h, lx, ly) ||
           host_attention_control_at(h, lx, ly);
  if (was_dir || is_dir || was_cal || is_cal)
    h->redraw_needed = 1;
  if (host_context_menu_active(h)) {
    host_cursor_update(h);
    printf("pointer motion x=%.2f y=%.2f\n", h->pointer_x, h->pointer_y);
    fflush(stdout);
    (void)host_context_menu_pointer_hover(h, lx, ly, "pointer");
    host_hover_redraw_compare(h, &old_hover);
    return;
  }
  printf("pointer motion x=%.2f y=%.2f\n", h->pointer_x, h->pointer_y);
  fflush(stdout);
  if (h->wmove_pending) {
    double dx = lx - h->wmove_down_x;
    double dy = ly - h->wmove_down_y;

    if (!h->wmove_moved &&
        (fabs(dx) >= HOST_WINDOW_MOVE_DRAG_THRESHOLD_LOGICAL ||
         fabs(dy) >= HOST_WINDOW_MOVE_DRAG_THRESHOLD_LOGICAL)) {
      h->wmove_moved = 1;
      host_pointer_drag_move(h, h->wmove_serial, "pointer");
    }
    host_cursor_refresh(h, "motion");
    return;
  }
  if (host_visual_pointer_motion(h, lx, ly)) {
    host_cursor_refresh(h, "motion");
    host_hover_redraw_compare(h, &old_hover);
    return;
  }
  host_confirm_update_hover(h, "motion");
  if (h->testbuf.drag_active)
    host_test_buf_drag_motion(h, lx, ly, "pointer");
  else if (!h->pdrag_active)
    (void)host_test_buf_pointer_hover(h, lx, ly, "pointer");
  if (h->pdrag_active)
    host_pane_drag_motion(h, lx, ly, "pointer");
  host_pane_drag_tick(h);
  host_assist_drag_tick(h);
  host_sb_drag_motion(h);
  if (!h->pdrag_active && !h->adrag_active)
    host_pointer_selection_motion(h);
  host_sb_update_hover(h);
  host_cursor_refresh(h, "motion");
  host_hover_redraw_compare(h, &old_hover);
}


static void pointer_motion(void *data, struct wl_pointer *pointer,
                           uint32_t time, wl_fixed_t surface_x,
                           wl_fixed_t surface_y) {
  Host *h = data;

  (void)pointer;
  host_pointer_motion_event(h, time, wl_fixed_to_double(surface_x),
                            wl_fixed_to_double(surface_y));
}


/* ---------- middle-click PRIMARY paste ---------- */

static const ServicePane *host_middle_pane_at(Host *h, double lx, double ly,
                                              int *found) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int cell_col;
  int cell_row;
  int i;

  if (found)
    *found = 0;
  if (!h || !h->svc || !h->line_h || h->cell_w <= 0.0)
    return NULL;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return NULL;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (by < h->content_top || by >= h->status_top)
    return NULL;
  cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
  cell_row = (by - h->content_top) / h->line_h;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *q = &v->panes[i];

    if (cell_col >= q->x && cell_col < q->x + q->cols &&
        cell_row >= q->y && cell_row < q->y + q->rows) {
      if (found)
        *found = 1;
      return q;
    }
  }
  return NULL;
}

static void host_middle_focus_pane(Host *h, double lx, double ly) {
  const ServiceView *v;
  const ServicePane *p;
  int found = 0;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  p = host_middle_pane_at(h, lx, ly, &found);
  if (!p || !found || !p->id || !p->id[0])
    return;
  if (v && v->active_pane && strcmp(v->active_pane, p->id) == 0)
    return;
  {
    char esc[192];
    char fields[256];

    if (json_escape_string(p->id, esc, sizeof(esc)) != 0)
      return;
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc);
    (void)host_send_window_request(h, "focus", fields);
  }
}

static void host_middle_result_log(Host *h, const char *action,
                                   const char *target, const char *view,
                                   const char *pane, int line, int col,
                                   int offset, int ok, size_t bytes,
                                   const char *origin, const char *reason,
                                   int no_mutation, const char *source) {
  printf("info pointer_middle action=%s target=%s source=%s view=\"%s\" "
         "pane=\"%s\" line=%d col=%d offset=%d ok=%d bytes=%zu origin=%s "
         "reason=%s no_mutation=%d x=%.2f y=%.2f\n",
         action ? action : "noop", target ? target : "none",
         source ? source : "pointer", view ? view : "", pane ? pane : "",
         line, col, offset, ok, bytes, origin ? origin : "none",
         reason ? reason : "", no_mutation, h ? h->pointer_x : 0.0,
         h ? h->pointer_y : 0.0);
  fflush(stdout);
}

void host_pointer_middle_press(Host *h, uint32_t serial, uint32_t time,
                               const char *source) {
  const char *src = source ? source : "pointer";
  PointerTarget pt;
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int have_target = 0;
  int have_pane = 0;
  char *text = NULL;
  size_t len = 0;
  const char *origin = "none";
  const char *mime = "";
  char offbuf[32];
  int point_ok = 0;
  int inserted = 0;

  if (!h)
    return;
  (void)time;
  if (serial)
    h->last_input_serial = serial;
  host_visual_clear(h, "middle_click");
  host_pending_clear(h, "pointer");
  host_axis_abort_motion(h, "middle");
  printf("info pointer_middle phase=press button=%u source=%s x=%.2f y=%.2f\n",
         (unsigned)BTN_MIDDLE, src, h->pointer_x, h->pointer_y);
  fflush(stdout);
  if (host_context_menu_active(h)) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "context_menu", 1, src);
    return;
  }
  if (!h->pointer_in) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "pointer_outside", 1, src);
    return;
  }
  if (!host_prompt_focused(h) && host_code_new_focused(h)) {
    const ServicePane *mp;
    int found = 0;

    mp = host_middle_pane_at(h, h->pointer_x, h->pointer_y, &found);
    if (mp && found && mp->view && strcmp(mp->view, h->code_new_view) == 0) {
      char pane_id[96];

      snprintf(pane_id, sizeof(pane_id), "%s", mp->id ? mp->id : "");
      if (host_prompt_paste_primary(h, src)) {
        host_middle_result_log(h, "paste", "prompt", h->code_new_view,
                               pane_id, 0, 0, 0, 1, 0, "primary", "", 0, src);
        h->redraw_needed = 1;
      }
      else {
        host_middle_result_log(h, "noop", "prompt", h->code_new_view,
                               pane_id, 0, 0, 0, 0, 0, "none", "prompt_noop",
                               1, src);
      }
      return;
    }
  }
  /* Chrome/controls/dialogs never trigger their left-click actions. */
  if (host_window_control_at(h, h->pointer_x, h->pointer_y) >= 0 ||
      host_assist_control_at(h, h->pointer_x, h->pointer_y) ||
      host_generation_control_at(h, h->pointer_x, h->pointer_y) ||
      host_calendar_control_at(h, h->pointer_x, h->pointer_y) ||
      host_split_control_at(h, h->pointer_x, h->pointer_y) ||
      host_options_control_at(h, h->pointer_x, h->pointer_y) ||
      host_attention_control_at(h, h->pointer_x, h->pointer_y)) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "chrome_control", 1, src);
    return;
  }
  if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind)) {
    host_middle_result_log(h, "noop", "prompt", "", "", 0, 0, 0, 0, 0,
                           "none", "prompt_yesno", 1, src);
    return;
  }
  if (host_prompt_focused(h)) {
    if (host_prompt_paste_primary(h, src)) {
      host_middle_result_log(h, "paste", "prompt", "", "", 0, 0, 0, 1, 0,
                             "primary", "", 0, src);
      h->redraw_needed = 1;
    }
    else {
      host_middle_result_log(h, "noop", "prompt", "", "", 0, 0, 0, 0, 0,
                             "none", "prompt_noop", 1, src);
    }
    return;
  }
  if (host_special_on_active_pane(h) || host_options_active(h) ||
      host_buffers_active(h) || host_man_active(h) || host_vc_active(h) ||
      host_docker_active(h) ||
      host_about_active(h) || host_test_buf_active(h) ||
      host_describe_active(h) ||
      host_describe_command_active(h) ||
      host_describe_bindings_active(h) || host_messages_active(h) ||
      host_attention_active(h)) {
    host_middle_result_log(h, "noop", "special", "", "", 0, 0, 0, 0, 0,
                           "none", "non_editable_overlay", 1, src);
    return;
  }
  if (host_assist_contains(h, h->pointer_x, h->pointer_y)) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "assist_sidebar", 1, src);
    return;
  }
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  if (by < h->content_top || by >= h->status_top) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "chrome", 1, src);
    return;
  }
  if (h->line_h > 0 && h->cell_w > 0.0 &&
      host_scrollbar_hit_at(h, bx, by)) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           "scrollbar", 1, src);
    return;
  }
  if (h->svc) {
    int split_idx = -1;

    v = service_client_view(h->svc);
    if (host_pane_split_hit(h, h->pointer_x, h->pointer_y, &split_idx)) {
      host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0,
                             "none", "pane_split", 1, src);
      return;
    }
  }
  /* Focus the pane under the pointer first (focus-only for read-only
   * surfaces); no left-click activation/open-row actions run. */
  if (h->svc) {
    const ServicePane *p = host_middle_pane_at(h, h->pointer_x, h->pointer_y,
                                               &have_pane);

    if (p && p->id && p->id[0])
      host_middle_focus_pane(h, h->pointer_x, h->pointer_y);
  }
  if (h->line_h > 0 && h->cell_w > 0.0 &&
      host_pointer_target_at(h, h->pointer_x, h->pointer_y, 0, NULL, NULL,
                             &pt))
    have_target = pt.ok;
  if (!have_target) {
    host_middle_result_log(h, "noop", "none", "", "", 0, 0, 0, 0, 0, "none",
                           have_pane ? "not_editable" : "outside", 1, src);
    return;
  }
  if (h->svc && h->opt.role && strcmp(h->opt.role, "read-only") == 0) {
    host_middle_result_log(h, "noop", "buffer", pt.view, pt.pane, pt.line,
                           pt.col, pt.offset, 0, 0, "none", "read_only_role",
                           1, src);
    return;
  }
  /* Missing/empty/oversized PRIMARY is a safe no-op with no point change. */
  if (!host_clipboard_primary_read(h, &text, &len, &origin, &mime)) {
    host_middle_result_log(h, "paste", "buffer", pt.view, pt.pane, pt.line,
                           pt.col, pt.offset, 0, 0, origin, "no_primary", 1,
                           src);
    return;
  }
  if (!host_text_utf8_valid(text, len)) {
    printf("info primary action=paste source=%s ok=0 reason=invalid_utf8 "
           "bytes=%zu no_mutation=1\n",
           src, len);
    fflush(stdout);
    free(text);
    host_middle_result_log(h, "paste", "buffer", pt.view, pt.pane, pt.line,
                           pt.col, pt.offset, 0, len, origin, "invalid_utf8",
                           1, src);
    return;
  }
  snprintf(offbuf, sizeof(offbuf), "%d", pt.offset);
  host_shrug_clear(h);
  host_message_echo_clear(h);
  if (h->svc) {
    point_ok = host_apply_command(h, "set-point", offbuf);
    if (!service_client_last_ok(h->svc))
      point_ok = 0;
  }
  else {
    point_ok = host_apply_command(h, "set-point", offbuf);
  }
  if (!point_ok) {
    const char *code = h->svc ? service_client_last_code(h->svc) : "";

    host_middle_result_log(h, "paste", "buffer", pt.view, pt.pane, pt.line,
                           pt.col, pt.offset, 0, len, origin,
                           code && code[0] ? code : "set_point_failed", 1,
                           src);
    free(text);
    return;
  }
  inserted = host_clipboard_insert_yank_text(h, text, len, src, "buffer");
  host_middle_result_log(h, "paste", "buffer", pt.view, pt.pane, pt.line,
                         pt.col, pt.offset, inserted > 0 ? 1 : 0, len, origin,
                         inserted > 0 ? "" : "insert_failed", inserted > 0 ? 0 : 1,
                         src);
  free(text);
  if (inserted > 0)
    h->redraw_needed = 1;
}

void host_pointer_middle_release(Host *h, uint32_t time, const char *source) {
  (void)time;
  if (!h)
    return;
  printf("info pointer_middle phase=release button=%u source=%s x=%.2f y=%.2f\n",
         (unsigned)BTN_MIDDLE, source ? source : "pointer", h->pointer_x,
         h->pointer_y);
  fflush(stdout);
}

void host_pointer_script_middle_down(Host *h, double lx, double ly,
                                     uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  printf("pointer button serial=0 button=%u state=pressed x=%.2f y=%.2f "
         "source=script\n",
         (unsigned)BTN_MIDDLE, lx, ly);
  fflush(stdout);
  host_pointer_middle_press(h, 0, time, "script");
  host_cursor_refresh(h, "button");
}

void host_pointer_script_middle_up(Host *h, double lx, double ly,
                                   uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  printf("pointer button serial=0 button=%u state=released x=%.2f y=%.2f "
         "source=script\n",
         (unsigned)BTN_MIDDLE, lx, ly);
  fflush(stdout);
  host_pointer_middle_release(h, time, "script");
  host_cursor_refresh(h, "button");
}

void host_pointer_script_middle_click(Host *h, double lx, double ly,
                                      uint32_t time) {
  host_pointer_script_middle_down(h, lx, ly, time);
  host_pointer_script_middle_up(h, lx, ly, time);
}


void host_pointer_right_press(Host *h, uint32_t serial, uint32_t time,
                              const char *source) {
  const char *src = source ? source : "pointer";

  if (!h)
    return;
  (void)time;
  if (serial)
    h->last_input_serial = serial;
  host_visual_clear(h, "right_click");
  host_pending_clear(h, "pointer");
  host_axis_abort_motion(h, "right");
  printf("info pointer_right phase=press button=%u source=%s x=%.2f y=%.2f\n",
         (unsigned)BTN_RIGHT, src, h->pointer_x, h->pointer_y);
  fflush(stdout);
  if (!h->pointer_in) {
    printf("info host_context_menu event=noop reason=pointer_outside "
           "source=%s\n", src);
    fflush(stdout);
    return;
  }
  (void)host_context_menu_right_press(h, h->pointer_x, h->pointer_y, src);
  host_cursor_update(h);
}

void host_pointer_right_release(Host *h, uint32_t time, const char *source) {
  (void)time;
  if (!h)
    return;
  printf("info pointer_right phase=release button=%u source=%s x=%.2f "
         "y=%.2f\n",
         (unsigned)BTN_RIGHT, source ? source : "pointer", h->pointer_x,
         h->pointer_y);
  fflush(stdout);
  host_context_menu_right_release(h, source ? source : "pointer");
}

void host_pointer_script_right_down(Host *h, double lx, double ly,
                                    uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  printf("pointer button serial=0 button=%u state=pressed x=%.2f y=%.2f "
         "source=script\n",
         (unsigned)BTN_RIGHT, lx, ly);
  fflush(stdout);
  host_pointer_right_press(h, 0, time, "script");
}

void host_pointer_script_right_up(Host *h, double lx, double ly,
                                  uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  printf("pointer button serial=0 button=%u state=released x=%.2f y=%.2f "
         "source=script\n",
         (unsigned)BTN_RIGHT, lx, ly);
  fflush(stdout);
  host_pointer_right_release(h, time, "script");
}

void host_pointer_script_right_click(Host *h, double lx, double ly,
                                     uint32_t time) {
  host_pointer_script_right_down(h, lx, ly, time);
  host_pointer_script_right_up(h, lx, ly, time);
}


static void host_pointer_press_event(Host *h, uint32_t serial, uint32_t time,
                                     int shift) {
  int click_type;

  if (!h)
    return;
  click_type = host_pointer_click_type(h, time);
  host_pointer_press_impl(h, serial, click_type, shift);
}


static void host_window_move_reset(Host *h) {
  if (!h)
    return;
  h->wmove_pending = 0;
  h->wmove_moved = 0;
  h->wmove_serial = 0;
  h->wmove_down_x = 0.0;
  h->wmove_down_y = 0.0;
}


static void host_window_move_cancel(Host *h, const char *reason) {
  if (!h || !h->wmove_pending)
    return;
  if (h->wmove_moved)
    printf("info control=move_cancel source=pointer serial=%u reason=%s\n",
           h->wmove_serial, reason ? reason : "cancel");
  else
    printf("info topbar_press action=cancel source=pointer reason=%s\n",
           reason ? reason : "cancel");
  fflush(stdout);
  host_window_move_reset(h);
}


static void host_pointer_release_event(Host *h, uint32_t time) {
  if (!h)
    return;
  if (h->wmove_pending) {
    int moved = h->wmove_moved;
    uint32_t serial = h->wmove_serial;
    double lx = h->wmove_down_x;
    double ly = h->wmove_down_y;

    host_window_move_reset(h);
    if (moved) {
      printf("info control=move_end source=pointer serial=%u\n", serial);
      fflush(stdout);
      return;
    }
    printf("info topbar_click action=execute source=pointer x=%d y=%d\n",
           (int)lx, (int)ly);
    fflush(stdout);
    (void)host_execute_open(h, "");
    return;
  }
  if (host_visual_pending_click(h)) {
    uint32_t serial = 0;
    int click_type = 1;
    int shift = 0;
    double lx = h->pointer_x;
    double ly = h->pointer_y;
    double cur_x = h->pointer_x;
    double cur_y = h->pointer_y;

    host_visual_take_pending_click(h, &serial, &click_type, &shift, &lx, &ly);
    h->pointer_x = lx;
    h->pointer_y = ly;
    h->visual_press_bypass = 1;
    host_pointer_press_impl(h, serial, click_type, shift);
    h->visual_press_bypass = 0;
    h->pointer_x = cur_x;
    h->pointer_y = cur_y;
    host_cursor_refresh(h, "button");
    return;
  }
  if (h->visual_sel.dragging) {
    host_visual_pointer_drag_finish(h, "drag");
    host_cursor_refresh(h, "button");
    return;
  }
  if (h->testbuf.drag_active) {
    host_test_buf_drag_end(h, h->pointer_x, h->pointer_y, "pointer");
    return;
  }
  if (h->adrag_active) {
    host_assist_drag_release(h);
    return;
  }
  if (h->pdrag_active) {
    host_pane_drag_release(h);
    return;
  }
  if (h->sb_drag_axis) {
    printf("info scrollbar_drag action=stop axis=%s target=%s pane=%s pos=%d\n",
           h->sb_drag_axis == 2 ? "x" : "y",
           host_sb_target_name(h->sb_drag_target), h->sb_drag_pane,
           h->sb_drag_last_pos);
    fflush(stdout);
    h->sb_drag_axis = 0;
    h->sb_drag_target = HOST_SB_TARGET_NONE;
    h->sb_drag_pane[0] = '\0';
    h->redraw_needed = 1;
  }
  host_pointer_selection_release(h, time);
}


void pointer_click(Host *h, uint32_t serial) {
  uint32_t time;

  if (!h)
    return;
  time = host_pointer_script_next_time(h);
  host_pointer_press_event(h, serial, time, host_pointer_shift_active(h));
  host_pointer_release_event(h, time);
  host_cursor_refresh(h, "click");
}


void host_pointer_script_down(Host *h, double lx, double ly, uint32_t time,
                              int shift) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  host_pointer_press_event(h, 0, time, shift);
  host_cursor_refresh(h, "button");
}


void host_pointer_script_move(Host *h, double lx, double ly, uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  host_pointer_motion_event(h, time, lx, ly);
}


void host_pointer_script_up(Host *h, double lx, double ly, uint32_t time) {
  if (!h)
    return;
  h->pointer_in = 1;
  h->pointer_x = lx;
  h->pointer_y = ly;
  host_pointer_release_event(h, time);
  host_cursor_refresh(h, "button");
}


static void host_pointer_drag_move(Host *h, uint32_t serial,
                                   const char *source) {
  if (h->xdg_toplevel && h->seat) {
    printf("info control=move source=%s serial=%u\n",
           source ? source : "window", serial);
    fflush(stdout);
    xdg_toplevel_move(h->xdg_toplevel, h->seat, serial);
  }
  else {
    printf("info control=move source=%s ok=0 reason=no_seat\n",
           source ? source : "window");
    fflush(stdout);
  }
}


typedef struct {
  int x0;
  int text_x0;
  int y0;
  int content_y0;
  int content_bottom;
  int content_rows;
  int pane_bottom;
  int scroll_x;
  int has_tabs;
} HostCodePaneGeom;

/* Same pane geometry as draw_service_panes for Code transcripts (margin/scale,
 * tabs/title offset, prompt band shift, viewport rows, horizontal scroll). */
static int host_code_pane_geom(Host *h, const ServiceView *v,
                               const ServicePane *p,
                               const ServiceViewEntry *ae,
                               HostCodePaneGeom *g) {
  int s;
  int has_tabs;
  int content_rows;
  int x0;
  int y0;
  int y1;
  int content_y0;

  if (!h || !v || !p || !ae || !g)
    return 0;
  if (h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (y1 > h->status_top)
    y1 = h->status_top;
  has_tabs = 0;
  (void)has_tabs;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  if (content_y0 > y1)
    content_y0 = y1;
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
    int shift = host_prompt_panel_shift_rows(h, p);

    if (!host_prompt_panel_bottom_kind(h))
      content_y0 += shift * h->line_h;
    content_rows -= shift;
    if (content_rows < 1)
      content_rows = 1;
  }
  else if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind) &&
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
  g->x0 = x0;
  g->text_x0 = x0 + HOST_CODE_TEXT_OFFSET_PX * s;
  g->y0 = y0;
  g->content_y0 = content_y0;
  g->content_rows = content_rows;
  g->content_bottom = content_y0 + content_rows * h->line_h;
  if (g->content_bottom > y1)
    g->content_bottom = y1;
  g->pane_bottom = y1;
  g->scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
  g->has_tabs = has_tabs;
  return 1;
}


static void host_code_pointer_log(const char *action, const char *view,
                                  const char *pane, int row,
                                  const char *row_id, int click_type,
                                  int action_index, const char *op,
                                  const char *reason, int no_mutation) {
  char vbuf[120];
  char pbuf[120];
  char rbuf[280];
  char obuf[100];
  char reasonbuf[120];

  log_escape_text(view ? view : "", vbuf, sizeof(vbuf));
  log_escape_text(pane ? pane : "", pbuf, sizeof(pbuf));
  log_escape_text(row_id ? row_id : "", rbuf, sizeof(rbuf));
  log_escape_text_limit(op ? op : "", obuf, sizeof(obuf), 48);
  log_escape_text(reason ? reason : "", reasonbuf, sizeof(reasonbuf));
  printf("info code_pointer action=%s source=pointer view=%s pane=%s "
         "row=%d row_id=\"%s\" click=%d action_index=%d op=\"%s\" "
         "reason=%s no_mutation=%d\n",
         action ? action : "", vbuf, pbuf, row, rbuf, click_type,
         action_index, obuf, reasonbuf, no_mutation);
  fflush(stdout);
}


static int host_code_pointer_row_selected(const ServiceViewEntry *ae, int li,
                                          const ServiceRow *row) {
  int sel = host_code_row_selected_index(ae);
  const char *selid = host_code_selected_row_id(ae);

  if (sel == li)
    return 1;
  if (selid && selid[0] && row && row->id && row->id[0] &&
      strcmp(selid, row->id) == 0)
    return 1;
  return 0;
}


static int host_code_pointer_row_matches(const Host *h, const char *view_id,
                                         const ServiceRow *row) {
  if (!h || !h->code_click_select_armed)
    return 0;
  if (strcmp(h->code_click_view, view_id) != 0)
    return 0;
  if (h->code_click_has_row_id && row && row->id && row->id[0])
    return strcmp(h->code_click_row_id, row->id) == 0;
  return row && h->code_click_row == row->row;
}


static void host_code_pointer_activate_row(Host *h, const ServiceViewEntry *ae,
                                           const ServicePane *p,
                                           const ServiceRow *row,
                                           int click_type) {
  char view_id[96];
  char pane_id[96];
  char row_id[256];
  char op[80];
  int row_num;
  int action_index = 0;

  snprintf(view_id, sizeof(view_id), "%s",
           ae && ae->id ? ae->id : "");
  snprintf(pane_id, sizeof(pane_id), "%s",
           p && p->id ? p->id : "");
  snprintf(row_id, sizeof(row_id), "%s",
           row && row->id ? row->id : "");
  row_num = row ? row->row : -1;
  if (row && row->n_actions > 0 && row->actions) {
    snprintf(op, sizeof(op), "%s",
             row->actions[0].op ? row->actions[0].op : "");
  }
  else {
    op[0] = '\0';
  }
  if (row && row->n_actions > 0) {
    host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                          click_type, action_index, op, "", 0);
    host_send_window_request(h, "code-row",
                             "\"action\":\"activate\"");
    return;
  }
  if (ae && ae->action_open_path && ae->action_open_path[0]) {
    char recent_path[512];
    char esc[512];
    char fields[1024];
    int line = ae->action_open_line > 0 ? ae->action_open_line : 1;
    int col = ae->action_open_col > 0 ? ae->action_open_col : 1;

    snprintf(recent_path, sizeof(recent_path), "%s", ae->action_open_path);
    snprintf(op, sizeof(op), "open-file");
    host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                          click_type, -1, op, "surface_fallback", 0);
    if (json_escape_string(recent_path, esc, sizeof(esc)) != 0)
      return;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true",
             esc, line, col);
    if (host_send_window_request(h, "open-file", fields) &&
        service_client_last_ok(h->svc))
      (void)host_recent_add_path(h, 0, recent_path, "code-pointer");
    return;
  }
  host_code_pointer_log("noop", view_id, pane_id, row_num, row_id, click_type,
                        -1, op, "no_row_action", 1);
}


static void host_code_pointer_activate_action(Host *h,
                                              const ServiceViewEntry *ae,
                                              const ServicePane *p,
                                              const ServiceRow *row,
                                              int index, int click_type) {
  char view_id[96];
  char pane_id[96];
  char row_id[256];
  char op[80];
  char session[256];
  char request_id[256];
  char form_id[256];
  char decision[64];
  char fields[2048];
  const ServiceRowAction *a;
  int row_num;
  int cancel;

  if (!row || !row->actions || index < 0 || index >= row->n_actions)
    return;
  a = &row->actions[index];
  snprintf(view_id, sizeof(view_id), "%s",
           ae && ae->id ? ae->id : "");
  snprintf(pane_id, sizeof(pane_id), "%s",
           p && p->id ? p->id : "");
  snprintf(row_id, sizeof(row_id), "%s", row->id ? row->id : "");
  snprintf(op, sizeof(op), "%s", a->op ? a->op : "");
  snprintf(session, sizeof(session), "%s",
           a->session && a->session[0]
               ? a->session
               : (ae && ae->session_id ? ae->session_id : ""));
  snprintf(request_id, sizeof(request_id), "%s",
           a->request_id && a->request_id[0]
               ? a->request_id
               : (ae && ae->pending_permission ? ae->pending_permission : ""));
  snprintf(form_id, sizeof(form_id), "%s",
           a->form_id && a->form_id[0]
               ? a->form_id
               : (ae && ae->pending_question ? ae->pending_question : ""));
  snprintf(decision, sizeof(decision), "%s",
           a->decision ? a->decision : "");
  row_num = row->row;
  cancel = a->cancel;
  if (strcmp(op, "open-file") == 0 || strcmp(op, "focus") == 0) {
    host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                          click_type, index, op, "", 0);
    if (row_id[0]) {
      char esc_id[512];

      if (json_escape_string(row_id, esc_id, sizeof(esc_id)) != 0)
        return;
      snprintf(fields, sizeof(fields),
               "\"action\":\"activate\",\"row_id\":\"%s\","
               "\"action_index\":%d",
               esc_id, index);
    }
    else {
      snprintf(fields, sizeof(fields),
               "\"action\":\"activate\",\"index\":%d,\"action_index\":%d",
               row_num, index);
    }
    host_send_window_request(h, "code-row", fields);
    return;
  }
  if (strcmp(op, "code-permission") == 0) {
    if (strcmp(decision, "once") != 0 &&
        strcmp(decision, "always") != 0 &&
        strcmp(decision, "reject") != 0) {
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, index, op, "invalid_decision", 1);
      return;
    }
    if (!session[0] || !request_id[0]) {
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, index, op,
                            "missing_permission_target", 1);
      return;
    }
    host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                          click_type, index, op, decision, 0);
    {
      char esc_s[512];
      char esc_r[512];
      char esc_d[64];

      if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
          json_escape_string(request_id, esc_r, sizeof(esc_r)) != 0 ||
          json_escape_string(decision, esc_d, sizeof(esc_d)) != 0)
        return;
      snprintf(fields, sizeof(fields),
               "\"session\":\"%s\",\"request_id\":\"%s\",\"decision\":\"%s\"",
               esc_s, esc_r, esc_d);
    }
    host_send_window_request(h, "code-permission", fields);
    return;
  }
  if (strcmp(op, "code-question") == 0) {
    if (cancel) {
      if (!session[0] || !form_id[0]) {
        host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                              click_type, index, op,
                              "missing_question_target", 1);
        return;
      }
      host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                            click_type, index, op, "cancel", 0);
      {
        char esc_s[512];
        char esc_f[512];

        if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
            json_escape_string(form_id, esc_f, sizeof(esc_f)) != 0)
          return;
        snprintf(fields, sizeof(fields),
                 "\"session\":\"%s\",\"form_id\":\"%s\",\"cancel\":true",
                 esc_s, esc_f);
      }
      host_send_window_request(h, "code-question", fields);
      return;
    }
    if (session[0] && form_id[0] && ae &&
        ae->pending_question && ae->pending_question[0] &&
        strcmp(ae->pending_question, form_id) == 0) {
      host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                            click_type, index, op, "prompt", 0);
      host_prompt_open_question(h, ae);
      return;
    }
    host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                          click_type, index, op, "question_not_pending", 1);
    return;
  }
  host_code_pointer_log("noop", view_id, pane_id, row_num, row_id, click_type,
                        index, op, "unknown_action", 1);
}


static int host_q_row_record(const ServiceRow *row) {
  return row && row->id && strncmp(row->id, "question-record:", 16) == 0;
}

static int host_q_row_form(const ServiceRow *row, char *out, size_t cap) {
  const char *p;
  const char *end;
  size_t n;

  if (!row || !row->id || !out || cap == 0)
    return 0;
  if (strncmp(row->id, "question-record:", 16) == 0)
    p = row->id + 16;
  else if (strncmp(row->id, "question:", 9) == 0)
    p = row->id + 9;
  else
    return 0;
  end = strchr(p, ':');
  n = end ? (size_t)(end - p) : strlen(p);
  if (n >= cap)
    n = cap - 1;
  memcpy(out, p, n);
  out[n] = '\0';
  return 1;
}

static int host_q_row_index(const char *id, const char *tag, int *fi,
                            int *oi) {
  const char *p;

  if (!id || !tag)
    return 0;
  p = strstr(id, tag);
  if (!p)
    return 0;
  p += strlen(tag);
  if (oi)
    return sscanf(p, "%d:%d", fi, oi) == 2;
  return sscanf(p, "%d", fi) == 1;
}

static int host_code_pointer_model_hit(const Host *h, const ServicePane *p,
                                       const ServiceViewEntry *ae,
                                       const HostCodePaneGeom *g,
                                       const ServiceRow *row, int bx) {
  int s, W, x1, text_x1, pane_total, has_v = 0;
  HostScrollbarGeom gv;
  double mx0, mx1;

  if (!h || !p || !ae || !g || !row || !row->kind ||
      !host_code_entry_model_switchable(ae))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  if (x1 > W)
    x1 = W;
  pane_total = service_entry_line_count(ae);
  memset(&gv, 0, sizeof(gv));
  if (pane_total > 0 && g->content_y0 < g->pane_bottom)
    has_v = host_sb_v_geom(s, g->x0, g->content_y0, x1, g->pane_bottom,
                           pane_total, g->content_rows, p->first_line, 0, 0,
                           &gv);
  text_x1 = host_code_right_padded_text_x1(h, ae, g->text_x0, x1, has_v);
  if (!host_code_model_span(h, ae, row, row->kind, g->text_x0, text_x1,
                            g->x0, x1, s, &mx0, &mx1))
    return 0;
  return (double)bx >= mx0 && (double)bx < mx1;
}

static void host_code_pointer_click(Host *h, const ServiceView *v,
                                    const ServicePane *p,
                                    const ServiceViewEntry *ae, int click_type,
                                    int bx, int by) {
  HostCodePaneGeom g;
  const ServiceRow *row;
  const char *line_text;
  const char *code_kind = NULL;
  char view_id[96];
  char pane_id[96];
  char row_id[256];
  int li;
  int r;
  int col;
  int row_scroll_x;
  int line_width;
  int chip = -1;
  int row_selected;
  int row_num;
  int tool_row;
  int instructions_row;
  int compaction_row;

  if (!host_code_pane_geom(h, v, p, ae, &g)) {
    host_code_pointer_log("noop", ae && ae->id ? ae->id : "",
                          p && p->id ? p->id : "", -1, "", click_type, -1, "",
                          "no_geometry", 1);
    return;
  }
  snprintf(view_id, sizeof(view_id), "%s", ae->id ? ae->id : "");
  snprintf(pane_id, sizeof(pane_id), "%s", p->id ? p->id : "");
  if (by < g.content_y0 || by >= g.content_bottom) {
    host_code_pointer_log("noop", view_id, pane_id, -1, "", click_type, -1,
                          "", g.has_tabs ? "header" : "blank", 1);
    return;
  }
  r = (by - g.content_y0) / h->line_h;
  if (r < 0 || r >= g.content_rows) {
    host_code_pointer_log("noop", view_id, pane_id, -1, "", click_type, -1,
                          "", "blank", 1);
    return;
  }
  li = p->first_line + r;
  row = service_entry_row_at(ae, li);
  if (!row) {
    host_code_pointer_log("noop", view_id, pane_id, li, "", click_type, -1, "",
                          "no_row", 1);
    return;
  }
  snprintf(row_id, sizeof(row_id), "%s", row->id ? row->id : "");
  row_num = row->row;
  row_selected = host_code_pointer_row_selected(ae, li, row);
  line_text = host_entry_line_for_render(h, ae, li);
  if (!line_text)
    line_text = row->text ? row->text : "";
  if (ae && ae->kind && strcmp(ae->kind, "external-stream") == 0)
    code_kind = host_code_line_kind(ae, li);
  if (click_type == 1 &&
      host_code_pointer_model_hit(h, p, ae, &g, row, bx)) {
    h->code_click_select_armed = 0;
    host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                          click_type, -1, "model", "", 0);
    host_code_picker_open_model(h, ae, "transcript");
    h->redraw_needed = 1;
    return;
  }
  if (row && row->kind && strncmp(row->kind, "question", 8) == 0 &&
      strcmp(row->kind, "question") != 0) {
    int record = host_q_row_record(row);
    char qform[160];

    qform[0] = '\0';
    (void)host_q_row_form(row, qform, sizeof(qform));
    if (record) {
      h->code_click_select_armed = 0;
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, -1, "", "question_record", 1);
      return;
    }
    if (!host_question_ui_sync(h, ae) ||
        strcmp(qform, h->host_question_ui_form) != 0) {
      h->code_click_select_armed = 0;
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, -1, "", "question_not_pending", 1);
      return;
    }
    if (strcmp(row->kind, "question-option") == 0) {
      int fi = -1, oi = -1;

      if (host_q_row_index(row->id, ":o:", &fi, &oi) &&
          host_question_ui_toggle_option(h, ae, "pointer", fi, oi)) {
        h->code_click_select_armed = 0;
        host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                              click_type, -1, "question-option", "", 0);
        return;
      }
    }
    else if (strcmp(row->kind, "question-custom") == 0) {
      int fi = -1;

      if (host_q_row_index(row->id, ":c:", &fi, NULL)) {
        host_question_ui_focus_custom(h, ae, "pointer", fi, 1);
        h->code_click_select_armed = 0;
        host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                              click_type, -1, "question-custom", "", 0);
        return;
      }
    }
    else if (strcmp(row->kind, "question-actions") == 0) {
      int col = (int)floor(((double)bx - (double)g.text_x0) / h->cell_w) +
                g.scroll_x;

      h->code_click_select_armed = 0;
      host_code_pointer_log("activate", view_id, pane_id, row_num, row_id,
                            click_type, -1,
                            col < 10 ? "question-answer" : "question-skip",
                            "", 0);
      if (col < 10)
        (void)host_question_ui_submit(h, ae, "pointer");
      else
        (void)host_question_ui_skip(h, ae, "pointer", "skipped");
      return;
    }
    else if (strcmp(row->kind, "question-header") == 0 ||
             strcmp(row->kind, "question-text") == 0) {
      h->code_click_select_armed = 0;
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, -1, "", "question_block", 1);
      return;
    }
  }
  tool_row = code_kind && strcmp(code_kind, "tool") == 0;
  instructions_row =
      code_kind && strcmp(code_kind, "instructions") == 0;
  compaction_row =
      code_kind && strcmp(code_kind, "compaction") == 0;
  row_scroll_x = g.scroll_x;
  line_width = display_width_segment(line_text, strlen(line_text), NULL) +
               ((tool_row || instructions_row || compaction_row)
                    ? HOST_CODE_TOOL_PREFIX_COLS : 0);
  col = (int)floor(((double)bx - (double)g.text_x0) / h->cell_w) +
        row_scroll_x;
  if (click_type == 1 && row->n_links > 0 &&
      host_markdown_row_link_at(row, line_text, col) >= 0) {
    h->code_click_select_armed = 0;
    if (host_markdown_open_row_link(h, row, line_text, col, "pointer"))
      return;
  }
  if (click_type == 1 &&
      (tool_row || instructions_row || compaction_row) &&
      row->tool_details && row->tool_details[0]) {
    size_t llen = strlen(line_text);
    int wlen = host_code_row_handle_bytes(code_kind, line_text, llen);
    int wcols = (wlen > 0 && (size_t)wlen <= llen)
                    ? display_width_segment(line_text, (size_t)wlen, NULL)
                    : 0;

    if (col >= 0 && col < HOST_CODE_TOOL_PREFIX_COLS + wcols) {
      char esc[512];
      char fields[1024];

      h->code_click_select_armed = 0;
      host_code_pointer_log("toggle", view_id, pane_id, row_num, row_id,
                            click_type, -1, "toggle-details", "", 0);
      if (!row_id[0] ||
          json_escape_string(row_id, esc, sizeof(esc)) != 0)
        return;
      snprintf(fields, sizeof(fields),
               "\"action\":\"toggle-details\",\"row_id\":\"%s\"", esc);
      host_send_window_request(h, "code-row", fields);
      return;
    }
  }
  if (row_selected && row->n_actions > 0)
    chip = host_code_action_chip_at(row, line_width, col);
  if (click_type >= 2) {
    int armed = host_code_pointer_row_matches(h, view_id, row);

    h->code_click_select_armed = 0;
    if (click_type == 2 && armed)
      host_code_pointer_activate_row(h, ae, p, row, click_type);
    else
      host_code_pointer_log("noop", view_id, pane_id, row_num, row_id,
                            click_type, -1, "", "double_click_consumed", 1);
    return;
  }
  if (row_selected && chip >= 0) {
    h->code_click_select_armed = 0;
    host_code_pointer_activate_action(h, ae, p, row, chip, click_type);
    return;
  }
  if (row_selected) {
    h->code_click_select_armed = 0;
    host_code_pointer_activate_row(h, ae, p, row, click_type);
    return;
  }
  {
    char esc[512];
    char fields[1024];

    if (row_id[0]) {
      if (json_escape_string(row_id, esc, sizeof(esc)) != 0)
        return;
      snprintf(fields, sizeof(fields),
               "\"action\":\"select\",\"row_id\":\"%s\"", esc);
    }
    else {
      snprintf(fields, sizeof(fields), "\"action\":\"select\",\"index\":%d",
               row_num);
    }
    host_code_pointer_log("select", view_id, pane_id, row_num, row_id,
                          click_type, -1, "", "", 0);
    h->code_click_select_armed = 1;
    snprintf(h->code_click_view, sizeof(h->code_click_view), "%s", view_id);
    snprintf(h->code_click_row_id, sizeof(h->code_click_row_id), "%s",
             row_id);
    h->code_click_has_row_id = row_id[0] != '\0';
    h->code_click_row = row_num;
    host_send_window_request(h, "code-row", fields);
    return;
  }
}


/* ---------- todo 133: modified-on-disk popup pointer hit/actions ---------- */

static int host_disk_popup_box_hit(const Host *h, const HostDiskPopupGeom *g,
                                   double lx, double ly, int *out_region) {
  int s;
  int bx;
  int by;
  int i;

  if (out_region)
    *out_region = 0;
  if (!h || !g || !g->visible)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  if (bx < g->box_x0 || bx >= g->box_x1 || by < g->box_y0 ||
      by >= g->box_y1)
    return 0;
  for (i = 0; i < g->btn_count && i < 2; i++) {
    if (bx >= g->btn_x0[i] && bx < g->btn_x1[i] && by >= g->btn_y0[i] &&
        by < g->btn_y1[i]) {
      if (out_region)
        *out_region = 2 + i;
      return 1;
    }
  }
  if (out_region)
    *out_region = 1;
  return 1;
}

int host_disk_popup_pane_hit(const Host *h, const ServiceView *v,
                             const ServicePane *p, double lx, double ly,
                             HostDiskPopupGeom *g, int *out_region) {
  HostDiskPopupGeom pg;

  if (out_region)
    *out_region = 0;
  if (!h || !v || !p)
    return 0;
  memset(&pg, 0, sizeof(pg));
  if (!host_disk_popup_pane_geom(h, v, p, &pg))
    return 0;
  if (!host_disk_popup_box_hit(h, &pg, lx, ly, out_region))
    return 0;
  if (g)
    *g = pg;
  return 1;
}

int host_disk_popup_hit_at(const Host *h, double lx, double ly,
                           HostDiskPopupGeom *g, int *out_region) {
  const ServiceView *v;

  if (out_region)
    *out_region = 0;
  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  if (v->n_panes > 0) {
    int i;

    for (i = 0; i < v->n_panes; i++) {
      if (host_disk_popup_pane_hit(h, v, &v->panes[i], lx, ly, g,
                                   out_region))
        return 1;
    }
    return 0;
  }
  {
    HostDiskPopupGeom pg;

    memset(&pg, 0, sizeof(pg));
    if (host_disk_popup_local_geom(h, &pg) &&
        host_disk_popup_box_hit(h, &pg, lx, ly, out_region)) {
      if (g)
        *g = pg;
      return 1;
    }
  }
  return 0;
}

int host_disk_popup_pointer_hover(const Host *h, double lx, double ly) {
  HostDiskPopupGeom g;
  int region = 0;

  if (!host_disk_popup_hit_at(h, lx, ly, &g, &region))
    return 0;
  return region >= 2 && region <= 3;
}

int host_disk_popup_pointer_press(Host *h, double lx, double ly,
                                  const char *source) {
  HostDiskPopupGeom g;
  int region = 0;
  const char *src = source ? source : "pointer";

  if (!h || !h->svc)
    return 0;
  memset(&g, 0, sizeof(g));
  if (!host_disk_popup_hit_at(h, lx, ly, &g, &region))
    return 0;
  if (!g.focused && g.pane[0]) {
    char esc[256];
    char fields[320];

    if (json_escape_string(g.pane, esc, sizeof(esc)) == 0) {
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc);
      (void)host_send_window_request(h, "focus", fields);
      memset(&g, 0, sizeof(g));
      region = 0;
      if (!host_disk_popup_hit_at(h, lx, ly, &g, &region)) {
        printf("info host_disk_popup event=pointer action=noop "
               "region=vanished source=%s\n", src);
        fflush(stdout);
        h->redraw_needed = 1;
        return 1;
      }
    }
    else {
      printf("info host_disk_popup event=pointer action=noop "
             "region=invalid_pane source=%s\n", src);
      fflush(stdout);
      return 1;
    }
  }
  if (region >= 2 && region <= 3) {
    (void)host_disk_popup_action(h, &g, region - 2, src);
  }
  else {
    char pb[128];
    char vb[160];

    log_escape_text_limit(g.pane, pb, sizeof(pb), 80);
    log_escape_text_limit(g.view, vb, sizeof(vb), 120);
    printf("info host_disk_popup event=pointer action=noop region=body "
           "pane=%s view=%s kind=%s source=%s\n",
           pb[0] ? pb : "-", vb[0] ? vb : "-",
           g.kind == 1 ? "markdown" : "editable", src);
    fflush(stdout);
  }
  h->redraw_needed = 1;
  return 1;
}

int host_search_bar_pointer_click(Host *h, double lx, double ly) {
  HostSearchBarState st;
  HostSearchBarGeom g;
  int s;
  int bx;
  int by;
  int i;
  int hit = -1;
  const char *action = "none";
  const char *key = NULL;

  if (!h || !host_search_bar_state(h, &st))
    return 0;
  if (!host_search_bar_geom(h, 0, &g) || !g.active)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  if (bx < g.x0 || bx >= g.x1 || by < g.y0 || by >= g.y1)
    return 0;
  for (i = 0; i < HOST_SEARCH_BAR_ICON_COUNT; i++) {
    if (bx >= g.icon_x[i] && bx < g.icon_x[i] + g.icon_w) {
      hit = i;
      break;
    }
  }
  if (hit == HOST_SEARCH_BAR_ICON_UP) {
    action = "previous";
    key = "C-r";
  }
  else if (hit == HOST_SEARCH_BAR_ICON_DOWN) {
    action = "next";
    key = "C-s";
  }
  else if (hit == HOST_SEARCH_BAR_ICON_CANCEL) {
    action = "cancel";
    key = "C-g";
  }
  else if (hit == HOST_SEARCH_BAR_ICON_DONE) {
    action = "done";
    key = "Enter";
  }
  printf("info host_search_bar_pointer action=%s hit=%s source=pointer x=%d "
         "y=%d pane=%d\n",
         action,
         hit == HOST_SEARCH_BAR_ICON_UP ? "up" :
         (hit == HOST_SEARCH_BAR_ICON_DOWN ? "down" :
          (hit == HOST_SEARCH_BAR_ICON_CANCEL ? "cancel" :
           (hit == HOST_SEARCH_BAR_ICON_DONE ? "done" : "none"))),
         bx, by, g.pane_index);
  fflush(stdout);
  if (key) {
    int ok = host_apply_key_seq(h, key);

    printf("info host_search_bar_pointer action=%s key=%s ok=%d source=pointer\n",
           action, key, ok);
    fflush(stdout);
  }
  return 1;
}


static void host_pointer_press_impl(Host *h, uint32_t serial, int click_type,
                                    int shift) {
  if (serial)
    h->last_input_serial = serial;
  int W = h->width;
  int H = h->height;
  int lx = (int)h->pointer_x;
  int ly = (int)h->pointer_y;

  host_pending_clear(h, "pointer");
  host_axis_abort_motion(h, "click");
  if (host_context_menu_active(h)) {
    (void)host_context_menu_pointer_press(h, h->pointer_x, h->pointer_y,
                                          "pointer");
    return;
  }
  {
    int ctl = host_window_control_at(h, h->pointer_x, h->pointer_y);

    if (host_generation_control_at(h, h->pointer_x, h->pointer_y)) {
      host_generation_control_action(h, "pointer");
      return;
    }
    if (host_attention_control_at(h, h->pointer_x, h->pointer_y)) {
      host_attention_control_action(h, "pointer");
      return;
    }
    if (host_options_control_at(h, h->pointer_x, h->pointer_y)) {
      host_options_control_action(h, "pointer");
      return;
    }
    if (host_split_control_at(h, h->pointer_x, h->pointer_y)) {
      host_split_control_action(h, "pointer");
      return;
    }
    if (host_calendar_control_at(h, h->pointer_x, h->pointer_y)) {
      host_calendar_control_action(h, "pointer");
      return;
    }
    if (host_assist_control_at(h, h->pointer_x, h->pointer_y)) {
      host_assist_control_action(h, "pointer");
      return;
    }
    if (ctl >= 0) {
      host_window_control_action(h, ctl, "pointer");
      return;
    }
  }
  if (h->line_h > 0 && h->cell_w > 0.0) {
    int ss = h->scale > 0 ? h->scale : 1;
    int abx = (int)floor(h->pointer_x * (double)ss);
    int aby = (int)floor(h->pointer_y * (double)ss);
    HostScrollbarGeom agv;
    int atarget = HOST_SB_TARGET_NONE;
    char apane[HOST_ASSIST_SECTION_KEY_CAP];

    apane[0] = '\0';
    /* The whole-Assist mini scrollbar sits inside the window resize edge;
     * claim clicks on it before the edge starts a compositor resize. */
    if (host_assist_scrollbar_hit(h, abx, aby, &agv, &atarget, apane,
                                  sizeof(apane)) &&
        atarget == HOST_SB_TARGET_ASSIST &&
        host_sb_geom_event(h, &agv, atarget, apane, abx, aby, 1, "pointer"))
      return;
  }
  {
    uint32_t edges = host_window_resize_edges_at(h, h->pointer_x,
                                                 h->pointer_y);

    if (edges) {
      if (h->xdg_toplevel && h->seat) {
        printf("info resize edges=%u serial=%u\n", edges, serial);
        fflush(stdout);
        xdg_toplevel_resize(h->xdg_toplevel, h->seat, serial, edges);
      }
      else {
        printf("info resize edges=%u serial=%u ok=0 reason=no_seat\n", edges,
               serial);
        fflush(stdout);
      }
      return;
    }
  }
  printf("info click x=%d y=%d\n", lx, ly);
  fflush(stdout);
  if (host_search_bar_pointer_click(h, h->pointer_x, h->pointer_y))
    return;
  if (!h->visual_press_bypass)
    host_visual_clear(h, "pointer");
  if (!h->visual_press_bypass && h->line_h > 0 && h->cell_w > 0.0) {
    int s = h->scale > 0 ? h->scale : 1;
    int bx = (int)floor(h->pointer_x * (double)s);
    int by = (int)floor(h->pointer_y * (double)s);
    int skip = 0;
    int editable = 0;
    int overlay;

    if (host_scrollbar_hit_at(h, bx, by))
      skip = 1;
    if (host_pane_split_hit(h, h->pointer_x, h->pointer_y, NULL))
      skip = 1;
    if (host_assist_separator_at(h, h->pointer_x, h->pointer_y))
      skip = 1;
    if (lx <= 6 || lx >= W - 6 || ly <= 6 || ly >= H - 6)
      skip = 1;
    overlay = host_prompt_focused(h) || host_special_on_active_pane(h) ||
              host_utility_on_active_pane(h) ||
              host_options_active(h) || host_buffers_active(h) ||
              host_man_active(h) || host_vc_active(h) ||
              host_docker_active(h) || host_describe_active(h) ||
              host_about_active(h) || host_test_buf_active(h) ||
              host_describe_command_active(h) ||
              host_describe_bindings_active(h) ||
              host_messages_active(h) ||
              host_attention_active(h) ||
              (h->core && slice_prompt_active(h->core));
    if (!skip && !overlay && by >= host_local_content_y0(h)) {
      PointerTarget pt;

      if (host_pointer_target_at(h, h->pointer_x, h->pointer_y, 0, NULL,
                                 NULL, &pt))
        editable = 1;
    }
    if (!skip && !editable &&
        host_visual_pointer_press(h, serial, click_type, shift,
                                  h->pointer_x, h->pointer_y))
      return;
  }
  if (host_disk_popup_pointer_press(h, h->pointer_x, h->pointer_y, "pointer"))
    return;
  if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind)) {
    int hit = host_confirm_dialog_hit(h, h->pointer_x, h->pointer_y);

    printf("info host_prompt_dialog_click active=1 kind=%s hit=%s choice=%s "
           "selected=%d source=pointer x=%d y=%d\n",
           h->host_prompt_kind,
           hit < 0 ? "none" : (hit == 0 ? "yes" : (hit == 1 ? "no" : "cancel")),
           hit < 0 ? "none" : (hit == 0 ? "yes" : (hit == 1 ? "no" : "cancel")),
           h->host_prompt_confirm_selection, lx, ly);
    fflush(stdout);
    if (hit == 0) {
      host_prompt_confirm_action_log(h, "submit", 0, "pointer");
      host_prompt_submit(h);
    }
    else if (hit == 1) {
      if (host_prompt_is_close_buffer(h->host_prompt_kind)) {
        host_prompt_confirm_action_log(h, "submit", 1, "pointer");
        host_close_buffer_prompt_discard(h, "pointer");
      }
      else if (strcmp(h->host_prompt_kind, "quit-unsaved") == 0) {
        host_prompt_confirm_action_log(h, "submit", 1, "pointer");
        host_quit_dirty_no(h, "pointer");
      }
      else {
        host_prompt_confirm_action_log(h, "cancel", 1, "pointer");
        if (host_processes_confirm_kind(h->host_prompt_kind))
          host_processes_confirm_cancel(h, h->host_prompt_kind, 1, "pointer");
        if (host_docker_confirm_kind(h->host_prompt_kind))
          host_docker_confirm_cancel(h, h->host_prompt_kind, 1, "pointer");
        host_prompt_clear(h, "cancel");
      }
    }
    else if (hit == 2) {
      host_prompt_confirm_action_log(h, "cancel", 2, "pointer");
      if (host_processes_confirm_kind(h->host_prompt_kind))
        host_processes_confirm_cancel(h, h->host_prompt_kind, 2, "pointer");
      if (host_docker_confirm_kind(h->host_prompt_kind))
        host_docker_confirm_cancel(h, h->host_prompt_kind, 2, "pointer");
      host_prompt_clear(h, "cancel");
    }
    else
      h->redraw_needed = 1;
    return;
  }
  /* Scrollbar chrome sits above the pane content and outside any prompt
   * panel's reserved rows, so let it claim pointer clicks before a panel's
   * outside-click absorption. */
  if (host_scrollbar_pointer_click(h, "pointer"))
    return;
  if (host_prompt_panel_pointer_click(h, h->pointer_x, h->pointer_y))
    return;
  if (host_execute_pointer_click(h, h->pointer_x, h->pointer_y))
    return;
  if (host_prompt_overlay_pointer_click(h, h->pointer_x, h->pointer_y))
    return;
  if (h->line_h > 0 && h->content_top > 0 && ly >= 0 &&
      ly < h->content_top / (h->scale > 0 ? h->scale : 1) &&
      !host_prompt_focused(h)) {
    /* Defer the click until release so a topbar drag can become a window
     * move; movement past the threshold calls xdg_toplevel_move in motion. */
    h->wmove_pending = 1;
    h->wmove_moved = 0;
    h->wmove_serial = serial;
    h->wmove_down_x = h->pointer_x;
    h->wmove_down_y = h->pointer_y;
    return;
  }
  if ((h->svc || h->core)) {
    int close_idx = -1;

    if (host_modeline_close_pane_at(h, h->pointer_x, h->pointer_y,
                                    &close_idx)) {
      host_modeline_close_request(h, close_idx, "pointer");
      return;
    }
    if (host_modeline_icon_hit(h, h->pointer_x, h->pointer_y) &&
        host_modeline_icon_click(h, "pointer"))
      return;
  }
  if (host_assist_separator_at(h, h->pointer_x, h->pointer_y) &&
      host_assist_drag_start(h)) {
    h->redraw_needed = 1;
    return;
  }
  if (h->svc) {
    int split_idx = -1;

    if (host_pane_split_hit(h, h->pointer_x, h->pointer_y, &split_idx) &&
        host_pane_drag_start(h, split_idx)) {
      h->redraw_needed = 1;
      return;
    }
  }
  if (host_assist_contains(h, h->pointer_x, h->pointer_y)) {
    host_assist_pointer_click(h, h->pointer_x, h->pointer_y);
    return;
  }
  if (h->svc && h->special.active) {
    const ServiceView *pv = NULL;
    const ServicePane *sp = host_special_pane_at(h, h->pointer_x,
                                                 h->pointer_y, &pv);
    int ml_index = -1;

    if (sp) {
      int close_idx = -1;
      int dir_pane = -1;
      int dir_seg = -1;
      int dir_in = 0;

      if (host_modeline_close_pane_at(h, h->pointer_x, h->pointer_y,
                                      &close_idx) &&
          close_idx >= 0) {
        host_modeline_close_request(h, close_idx, "pointer");
        return;
      }
      if (host_code_modeline_click(h, h->pointer_x, h->pointer_y, "pointer"))
        return;
      if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y,
                                   &dir_pane, &dir_seg, &dir_in) &&
          dir_seg >= 0) {
        host_modeline_dir_click_request(h, dir_pane, dir_seg, "pointer");
        return;
      }
      if (dir_in) {
        host_modeline_dir_click_request(h, dir_pane, -1, "pointer");
        return;
      }
    }
    if (sp && host_modeline_pane_at(h, h->pointer_x, h->pointer_y,
                                    &ml_index)) {
      HostModeInfo ml_mi;
      char ml_view[160] = "-";
      char ml_pane[96] = "-";
      int focused = 0;
      int ok = host_mode_info_for_service_pane_with_host(h, pv, sp, &ml_mi,
                                                         &focused);

      if (sp->id)
        snprintf(ml_pane, sizeof(ml_pane), "%s", sp->id);
      if (sp->view) {
        const ServiceViewEntry *ml_e = service_view_find_entry(pv, sp->view);

        log_escape_text(ml_e && ml_e->id ? ml_e->id : sp->view, ml_view,
                        sizeof(ml_view));
      }
      if (!focused && sp->id && sp->id[0]) {
        char fields[256];

        snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", ml_pane);
        host_send_window_request(h, "focus", fields);
      }
      printf("info host_modeline_pointer action=%s pane=%s view=\"%s\" "
             "mode_key=%s source=pointer\n",
             focused ? "noop" : "focus", ml_pane, ml_view,
             ok && ml_mi.mode_key[0] ? ml_mi.mode_key : "-");
      fflush(stdout);
      return;
    }
    if (sp) {
      if (host_code_new_prompt_pointer_click(h, h->pointer_x, h->pointer_y,
                                             "pointer"))
        return;
      if (sp->id && pv && pv->active_pane &&
          strcmp(sp->id, pv->active_pane) != 0) {
        char fields[256];

        snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", sp->id);
        host_send_window_request(h, "focus", fields);
      }
      if (host_buffers_active(h))
        (void)host_buffers_pointer_click(h, h->pointer_x, h->pointer_y);
      else if (host_code_sessions_active(h))
        (void)host_code_sessions_pointer_click(h, h->pointer_x,
                                               h->pointer_y);
      else if (host_attention_active(h))
        (void)host_attention_pointer_click(h, h->pointer_x, h->pointer_y);
      else if (host_search_active(h))
        (void)host_search_pointer_click(h, h->pointer_x, h->pointer_y);
      else if (host_options_active(h))
        (void)host_options_pointer_click(h, h->pointer_x, h->pointer_y);
      else if (host_docker_active(h))
        (void)host_docker_pointer_click(h, h->pointer_x, h->pointer_y,
                                        "pointer");
      else if (host_man_active(h))
        (void)host_man_pointer_click(h, h->pointer_x, h->pointer_y,
                                     "pointer");
      else if (host_vc_active(h))
        (void)host_vc_pointer_click(h, h->pointer_x, h->pointer_y,
                                    "pointer");
      else if (host_about_active(h))
        (void)host_about_pointer_click(h, h->pointer_x, h->pointer_y,
                                       "pointer");
      else if (host_test_buf_active(h))
        (void)host_test_buf_pointer_press(h, h->pointer_x, h->pointer_y,
                                          "pointer");
      else if (host_messages_active(h))
        (void)host_messages_scroll_by(h, 1, "pointer");
      return;
    }
  }
  else if (!h->svc) {
    if (host_buffers_active(h) &&
        host_buffers_pointer_click(h, h->pointer_x, h->pointer_y))
      return;
    if (host_docker_active(h)) {
      (void)host_docker_pointer_click(h, h->pointer_x, h->pointer_y,
                                      "pointer");
      return;
    }
    if (host_man_active(h)) {
      (void)host_man_pointer_click(h, h->pointer_x, h->pointer_y, "pointer");
      return;
    }
    if (host_vc_active(h)) {
      (void)host_vc_pointer_click(h, h->pointer_x, h->pointer_y, "pointer");
      return;
    }
    if (host_describe_active(h))
      return;
    if (host_about_active(h)) {
      (void)host_about_pointer_click(h, h->pointer_x, h->pointer_y,
                                     "pointer");
      return;
    }
    if (host_test_buf_active(h)) {
      (void)host_test_buf_pointer_press(h, h->pointer_x, h->pointer_y,
                                        "pointer");
      return;
    }
    if (host_describe_command_active(h))
      return;
    if (host_describe_bindings_active(h))
      return;
    if (host_messages_active(h))
      return;
    if (host_attention_active(h))
      return;
    if (host_options_active(h) &&
        host_options_pointer_click(h, h->pointer_x, h->pointer_y))
      return;
  }
  if ((h->core || h->svc) && h->line_h > 0 && h->cell_w > 0.0) {
    int s = h->scale > 0 ? h->scale : 1;
    int bx = (int)(h->pointer_x * s);
    int by = (int)(h->pointer_y * s);

    if (host_man_active(h) && h->svc &&
        service_client_view(h->svc)->n_panes <= 0) {
      (void)host_man_pointer_click(h, h->pointer_x, h->pointer_y,
                                   "pointer");
      return;
    }
    if (host_vc_active(h) && h->svc &&
        service_client_view(h->svc)->n_panes <= 0) {
      (void)host_vc_pointer_click(h, h->pointer_x, h->pointer_y,
                                  "pointer");
      return;
    }
    if (host_about_active(h) && h->svc &&
        service_client_view(h->svc)->n_panes <= 0) {
      (void)host_about_pointer_click(h, h->pointer_x, h->pointer_y,
                                     "pointer");
      return;
    }
    if (host_test_buf_active(h) && h->svc &&
        service_client_view(h->svc)->n_panes <= 0) {
      (void)host_test_buf_pointer_press(h, h->pointer_x, h->pointer_y,
                                        "pointer");
      return;
    }
    if (h->svc && service_client_view(h->svc)->n_panes > 0) {
      const ServiceView *v = service_client_view(h->svc);
      int cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
      int cell_row = (by - h->content_top) / h->line_h;
      const ServicePane *p = NULL;
      char pane_id[96];
      int i;

      pane_id[0] = '\0';
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];

        if (cell_col >= q->x && cell_col < q->x + q->cols &&
            cell_row >= q->y && cell_row < q->y + q->rows) {
          p = q;
          snprintf(pane_id, sizeof(pane_id), "%s", q->id ? q->id : "");
          break;
        }
      }
      if (p && by >= h->content_top && by < h->status_top) {
        int has_tabs = 0;
        int content_start = p->y + host_pane_modeline_rows(h, p);
        int close_idx = -1;

        (void)has_tabs;
        if (host_modeline_close_pane_at(h, h->pointer_x, h->pointer_y,
                                        &close_idx) &&
            close_idx >= 0) {
          host_modeline_close_request(h, close_idx, "pointer");
          return;
        }
        if (host_code_modeline_click(h, h->pointer_x, h->pointer_y, "pointer"))
          return;
        if (cell_row < content_start) {
          int dir_pane = -1;
          int dir_seg = -1;
          int dir_in = 0;

          if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y,
                                       &dir_pane, &dir_seg, &dir_in) &&
              dir_seg >= 0) {
            host_modeline_dir_click_request(h, dir_pane, dir_seg, "pointer");
            return;
          }
          if (dir_in) {
            host_modeline_dir_click_request(h, dir_pane, -1, "pointer");
            return;
          }
        }
        if (cell_row < content_start) {
          HostModeInfo ml_mi;
          const ServiceViewEntry *ml_ae =
              p->view ? service_view_find_entry(v, p->view) : NULL;
          char ml_view[160] = "-";
          int focused = p->id && v->active_pane &&
                        strcmp(p->id, v->active_pane) == 0;

          if (ml_ae) {
            host_mode_info_for_entry_ctx(h, ml_ae, &ml_mi);
            if (ml_ae->id)
              log_escape_text(ml_ae->id, ml_view, sizeof(ml_view));
          }
          else if (p->view)
            log_escape_text(p->view, ml_view, sizeof(ml_view));
          else
            memset(&ml_mi, 0, sizeof(ml_mi));
          if (!focused && p->id && p->id[0]) {
            char fields[256];
            char ml_pane[96];

            snprintf(ml_pane, sizeof(ml_pane), "%s", pane_id);
            snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", ml_pane);
            host_send_window_request(h, "focus", fields);
            printf("info host_modeline_pointer action=focus pane=%s view=\"%s\" "
                   "mode_key=%s source=pointer\n",
                   ml_pane, ml_view,
                   ml_mi.valid ? ml_mi.mode_key : "-");
            fflush(stdout);
          }
          else {
            printf("info host_modeline_pointer action=noop pane=%s view=\"%s\" "
                   "mode_key=%s source=pointer\n",
                   pane_id[0] ? pane_id : "-", ml_view,
                   ml_mi.valid ? ml_mi.mode_key : "-");
            fflush(stdout);
          }
          return;
        }
        {
          const ServiceViewEntry *dae =
              p->view ? service_view_find_entry(v, p->view) : NULL;

          if (dae && dae->surface && strcmp(dae->surface, "dir") == 0 &&
              cell_row == p->y + host_pane_modeline_rows(h, p)) {
            int x0 = h->margin_px +
                     (int)llround((double)p->x * h->cell_w);
            int text_x0 = x0 + 4 * s;
            int header_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w);
            int scroll_x = host_pane_scroll_x_clamped(h, v, p, dae);
            int hit = host_dir_header_hit(
                dae, host_pane_content_cols_for(h, p, dae), scroll_x,
                header_col, NULL);

            if (hit == 0) {
              HostModeInfo ml_mi;
              char ml_view[160] = "-";
              int focused = p->id && v->active_pane &&
                            strcmp(p->id, v->active_pane) == 0;

              /* Blank/icon Dir top-line clicks keep the existing safe no-op
               * dir_header_click evidence and act as the modeline equivalent
               * for pane focus/no-op. */
              host_dir_header_click_request(h, dae, p, scroll_x, header_col,
                                            "pointer");
              host_mode_info_for_entry_ctx(h, dae, &ml_mi);
              if (dae->id)
                log_escape_text(dae->id, ml_view, sizeof(ml_view));
              if (!focused && p->id && p->id[0]) {
                char fields[256];

                snprintf(fields, sizeof(fields), "\"pane\":\"%s\"",
                         pane_id[0] ? pane_id : p->id);
                host_send_window_request(h, "focus", fields);
              }
              printf("info host_modeline_pointer action=%s pane=%s view=\"%s\" "
                     "mode_key=%s source=pointer\n",
                     focused ? "noop" : "focus",
                     pane_id[0] ? pane_id : "-", ml_view,
                     ml_mi.valid ? ml_mi.mode_key : "-");
              fflush(stdout);
              return;
            }
          }
        }
        if (p->id && v->active_pane && strcmp(p->id, v->active_pane) != 0) {
          char fields[256];

          snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", p->id);
          host_send_window_request(h, "focus", fields);
        }
        /* host_send_window_request replaces the view snapshot. */
        v = service_client_view(h->svc);
        p = NULL;
        for (i = 0; i < v->n_panes; i++) {
          if (v->panes[i].id && strcmp(v->panes[i].id, pane_id) == 0) {
            p = &v->panes[i];
            break;
          }
        }
        if (p) {
          const ServiceViewEntry *ae = p->view
              ? service_view_find_entry(v, p->view) : NULL;

          if (host_utility_view_visible_on_pane(h, p)) {
            if (host_cuts_view_active(h))
              (void)host_cuts_pointer_click(h, h->pointer_x, h->pointer_y);
            return;
          }
          content_start = p->y + host_pane_modeline_rows(h, p);

          if (ae && ae->surface && strcmp(ae->surface, "dir") == 0) {
            int row_offset = cell_row - content_start;
            int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
            int text_x0 = x0 + 4 * s;
            int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);

            if (cell_row < content_start || cell_row >= p->y + p->rows)
              return;
            if (row_offset == 0) {
              int header_col =
                  (int)floor(((double)bx - (double)text_x0) / h->cell_w);

              host_dir_header_click_request(h, ae, p, scroll_x, header_col,
                                            "pointer");
              return;
            }
            {
              int line = p->first_line + (row_offset - 1);
              int logical_col =
                  (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                  scroll_x;

              host_dir_click_request(h, ae, p, line, logical_col, "pointer");
            }
            return;
          }
          if (ae && host_entry_is_markdown(ae)) {
            int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
            int text_x0 = x0 + 4 * s;
            int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
            int line = p->first_line + (cell_row - content_start);
            int logical_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                scroll_x;

            if (cell_row < content_start || cell_row >= p->y + p->rows)
              return;
            host_markdown_pointer_click(h, v, p, ae, line, logical_col,
                                        "pointer");
            return;
          }
          if (ae && host_entry_is_compare(ae)) {
            int line = p->first_line + (cell_row - content_start);

            if (cell_row < content_start || cell_row >= p->y + p->rows)
              return;
            host_compare_pointer_click(h, ae, line, "pointer");
            return;
          }
          if (ae && host_entry_is_processes(ae)) {
            int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
            int text_x0 = x0 + 4 * s;
            int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
            int logical_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                scroll_x;

            if (scroll_x < 0)
              logical_col -= scroll_x;
            host_processes_click(h, ae, p, cell_row, logical_col, click_type,
                                 "pointer");
            return;
          }
          if (ae && host_entry_is_output(ae)) {
            int footer_rows = host_pane_output_footer_rows(h, p);
            int line;
            int line_count;

            line = p->first_line + (cell_row - content_start);
            line_count = service_entry_line_count(ae);
            /* Trailing footer content line is display-only (Bred
             * .shell-exit-w): clicks there never change the output point or
             * diagnostic line. */
            if (footer_rows > 0 && line == line_count) {
              printf("info host_output_footer_pointer action=noop pane=%s "
                     "view=%s source=pointer\n",
                     p->id ? p->id : "", ae->id ? ae->id : "");
              fflush(stdout);
              return;
            }
            if (line >= 0 && (line < line_count || line_count <= 0)) {
              h->host_output_line = line;
              snprintf(h->host_output_line_view,
                       sizeof(h->host_output_line_view), "%s",
                       ae->id ? ae->id : "");
              printf("info host_output action=cursor view=%s line=%d\n",
                     ae->id ? ae->id : "", line);
              fflush(stdout);
            }
            if (ae && host_apt_surface(ae) && line >= 0 &&
                line < line_count && click_type == 1) {
              int x0 = h->margin_px +
                       (int)llround((double)p->x * h->cell_w);
              int gutter_cols = host_entry_gutter_cols(h, ae);
              int text_x0 = host_gutter_text_x0(h, x0 + 4 * s, gutter_cols);
              int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
              int logical_col =
                  (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                  scroll_x;

              if (host_apt_pointer_click(h, ae, line, logical_col,
                                         click_type, "pointer"))
                return;
            }
            /* Fall through to normal editable-buffer pointer selection /
             * set-point handling (todo 155). */
          }
          if (cell_row < content_start || cell_row >= p->y + p->rows)
            return;
          if (ae && host_entry_is_code(ae)) {
            host_code_pointer_click(h, v, p, ae, click_type, bx, by);
            return;
          }
          if (ae && host_entry_is_text_editable(ae)) {
            int line = p->first_line + (cell_row - content_start);
            int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
            int base_x0 = x0 + 4 * s;
            int gutter_cols = host_entry_gutter_cols(h, ae);
            int gutter_right = gutter_cols > 0
                ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
                : base_x0;
            int text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
            int raw;
            int col;
            PointerTarget pt;

            if (line < 0)
              line = 0;
            if (gutter_cols > 0 && bx < gutter_right) {
              printf("info gutter_click surface=editable pane=%s line=%d "
                     "col=none action=none set_point=0\n",
                     p->id ? p->id : "", line);
              fflush(stdout);
              return;
            }
            raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
            if (raw < 0)
              raw = 0;
            col = raw + host_pane_scroll_x_clamped(h, v, p, ae);
            if (host_service_entry_target(h, 2, pane_id, ae, v, line, col,
                                          &pt))
              host_pointer_selection_press(h, &pt, click_type, shift);
            else if (h->windowed_on)
              host_pointer_log_windowed_unsupported(h, &pt);
          }
        }
      }
      return;
    }
    if (by >= h->content_top && by < h->status_top) {
      int local_y0 = host_local_content_y0(h);
      int row;

      if (host_utility_on_active_pane(h)) {
        if (host_cuts_view_active(h))
          (void)host_cuts_pointer_click(h, h->pointer_x, h->pointer_y);
        return;
      }
      const ServiceView *sv = h->svc ? service_client_view(h->svc) : NULL;
      int gutter_cols = h->svc ? host_service_local_gutter_cols(h, sv)
                               : host_core_gutter_cols(h);
      int base_x0 = h->margin_px;
      int gutter_right = gutter_cols > 0
          ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
          : base_x0;
      int text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
      int raw;
      int col;

      if (bx < h->margin_px || bx >= h->width * s - h->margin_px)
        return;
      if (by < local_y0) {
        int dir_pane = -1;
        int dir_seg = -1;
        int dir_in = 0;

        if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y,
                                     &dir_pane, &dir_seg, &dir_in) &&
            dir_seg >= 0) {
          host_modeline_dir_click_request(h, dir_pane, dir_seg, "pointer");
          return;
        }
        if (dir_in) {
          host_modeline_dir_click_request(h, dir_pane, -1, "pointer");
          return;
        }
        printf("info host_modeline_pointer action=noop pane=- view=- "
               "mode_key=- source=pointer\n");
        fflush(stdout);
        return;
      }
      row = h->scroll_top + (by - local_y0) / h->line_h;
      if (gutter_cols > 0 && bx < gutter_right) {
        printf("info gutter_click surface=%s pane=- line=%d col=none "
               "action=none set_point=0\n",
               h->svc ? "service" : "core", row);
        fflush(stdout);
        return;
      }
      raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
      if (raw < 0)
        raw = 0;
      col = raw + (h->scroll_left > 0 ? h->scroll_left : 0);
      if (h->svc) {
        const ServiceView *v = service_client_view(h->svc);
        const ServiceViewEntry *ae = service_active_entry(v);
        PointerTarget pt;

        if (h->windowed_on) {
          if (!ae || !host_entry_is_text_editable(ae))
            return;
        }
        else if (ae && !host_entry_is_text_editable(ae))
          return;
        if (host_service_entry_target(h, 1, "", ae, v, row, col, &pt))
          host_pointer_selection_press(h, &pt, click_type, shift);
        else if (h->windowed_on)
          host_pointer_log_windowed_unsupported(h, &pt);
      }
      else {
        PointerTarget pt;

        if (host_pointer_target_at(h, h->pointer_x, h->pointer_y, 0, NULL,
                                   NULL, &pt))
          host_pointer_selection_press(h, &pt, click_type, shift);
      }
    }
  }
}


static int host_cursor_has_service_panes(const Host *h) {
  const ServiceView *v;

  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  return v && v->n_panes > 0;
}


static int host_cursor_desired_kind(Host *h) {
  int s;
  int bx;
  int by;
  int has_panes;

  if (!h)
    return HOST_CURSOR_KIND_DEFAULT;
  if (host_context_menu_active(h)) {
    host_context_menu_validate(h);
    if (host_context_menu_active(h))
      return host_context_menu_cursor_hit(h, h->pointer_x, h->pointer_y)
                 ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
  }
  if (host_window_control_at(h, h->pointer_x, h->pointer_y) >= 0 ||
      host_assist_control_at(h, h->pointer_x, h->pointer_y) ||
      host_generation_control_at(h, h->pointer_x, h->pointer_y) ||
      host_calendar_control_at(h, h->pointer_x, h->pointer_y) ||
      host_split_control_at(h, h->pointer_x, h->pointer_y) ||
      host_options_control_at(h, h->pointer_x, h->pointer_y) ||
      host_attention_control_at(h, h->pointer_x, h->pointer_y))
    return HOST_CURSOR_KIND_POINTER;
  if (h->line_h > 0 && h->cell_w > 0.0) {
    int ss = h->scale > 0 ? h->scale : 1;
    int abx = (int)floor(h->pointer_x * (double)ss);
    int aby = (int)floor(h->pointer_y * (double)ss);
    HostScrollbarGeom agv;
    int atarget = HOST_SB_TARGET_NONE;
    char apane[HOST_ASSIST_SECTION_KEY_CAP];

    apane[0] = '\0';
    if (host_assist_scrollbar_hit(h, abx, aby, &agv, &atarget, apane,
                                  sizeof(apane)) &&
        atarget == HOST_SB_TARGET_ASSIST)
      return HOST_CURSOR_KIND_POINTER;
  }
  {
    uint32_t edges = host_window_resize_edges_at(h, h->pointer_x,
                                                 h->pointer_y);
    int horiz = (edges & (XDG_TOPLEVEL_RESIZE_EDGE_LEFT |
                          XDG_TOPLEVEL_RESIZE_EDGE_RIGHT)) != 0;
    int vert = (edges & (XDG_TOPLEVEL_RESIZE_EDGE_TOP |
                         XDG_TOPLEVEL_RESIZE_EDGE_BOTTOM)) != 0;

    if (horiz && vert) {
      int nwse =
          (edges & XDG_TOPLEVEL_RESIZE_EDGE_LEFT &&
           edges & XDG_TOPLEVEL_RESIZE_EDGE_TOP) ||
          (edges & XDG_TOPLEVEL_RESIZE_EDGE_RIGHT &&
           edges & XDG_TOPLEVEL_RESIZE_EDGE_BOTTOM);

      return nwse ? HOST_CURSOR_KIND_RESIZE_NWSE
                  : HOST_CURSOR_KIND_RESIZE_NESW;
    }
    if (horiz)
      return HOST_CURSOR_KIND_RESIZE_H;
    if (vert)
      return HOST_CURSOR_KIND_RESIZE_V;
  }
  if (host_disk_popup_pointer_hover(h, h->pointer_x, h->pointer_y))
    return HOST_CURSOR_KIND_POINTER;
  if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind))
    return host_confirm_dialog_hit(h, h->pointer_x, h->pointer_y) >= 0
               ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
  if (host_prompt_panel_kind(h)) {
    int ph = host_prompt_panel_cursor_hit(h, h->pointer_x, h->pointer_y);

    if (ph == 2)
      return HOST_CURSOR_KIND_TEXT;
    if (ph == 1)
      return HOST_CURSOR_KIND_POINTER;
    if (ph < 0)
      ; /* outside the prompt panel: normal pane/tab hit testing */
    else
      return HOST_CURSOR_KIND_DEFAULT;
  }
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  if (h->adrag_active)
    return HOST_CURSOR_KIND_RESIZE_H;
  if (h->pdrag_active)
    return h->pdrag_orientation ? HOST_CURSOR_KIND_RESIZE_V
                                : HOST_CURSOR_KIND_RESIZE_H;
  {
    int ph = host_prompt_overlay_cursor_hit(h, h->pointer_x, h->pointer_y);

    if (ph >= 0)
      return ph ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
  }
  if (host_assist_separator_at(h, h->pointer_x, h->pointer_y))
    return HOST_CURSOR_KIND_RESIZE_H;
  if (h->line_h > 0 && h->cell_w > 0.0 &&
      host_scrollbar_hit_at(h, bx, by))
    return HOST_CURSOR_KIND_POINTER;
  if (h->svc && !host_prompt_focused(h)) {
    int split_idx = -1;

    if (host_pane_split_hit(h, h->pointer_x, h->pointer_y, &split_idx)) {
      const ServiceView *v = service_client_view(h->svc);

      if (v && split_idx >= 0 && split_idx < v->n_splits &&
          v->splits[split_idx].orientation &&
          strcmp(v->splits[split_idx].orientation, "horizontal") == 0)
        return HOST_CURSOR_KIND_RESIZE_V;
      return HOST_CURSOR_KIND_RESIZE_H;
    }
  }
  if (host_assist_contains(h, h->pointer_x, h->pointer_y)) {
    host_assist_prepare(h);
    return host_assist_hit_action(h, h->pointer_x, h->pointer_y)
               ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
  }
  if (!host_prompt_focused(h) && (h->svc || h->core) &&
      host_modeline_close_pane_at(h, h->pointer_x, h->pointer_y, NULL))
    return HOST_CURSOR_KIND_POINTER;
  if (!host_prompt_focused(h) && (h->svc || h->core) &&
      host_modeline_icon_hit(h, h->pointer_x, h->pointer_y))
    return HOST_CURSOR_KIND_POINTER;
  if (!host_prompt_focused(h) &&
      host_code_modeline_hit_at(h, h->pointer_x, h->pointer_y, NULL, NULL))
    return HOST_CURSOR_KIND_POINTER;
  has_panes = host_cursor_has_service_panes(h);
  if (!has_panes && host_utility_on_active_pane(h) && !host_prompt_focused(h))
    return HOST_CURSOR_KIND_DEFAULT;
  /* Builtin utility surfaces (Man/VC/About) can occupy one pane while other
   * panes stay interactive: only return default when not in a multi-pane
   * layout, otherwise fall through to per-pane hit testing off the utility. */
  if (host_man_active(h)) {
    if (host_man_link_hit_at(h, h->pointer_x, h->pointer_y) >= 0)
      return HOST_CURSOR_KIND_POINTER;
    if (!has_panes)
      return HOST_CURSOR_KIND_DEFAULT;
  }
  if (host_vc_active(h)) {
    if (host_vc_hunk_hit_at(h, h->pointer_x, h->pointer_y) >= 0 ||
        host_vc_log_hit_at(h, h->pointer_x, h->pointer_y) >= 0 ||
        host_vc_list_hit_at(h, h->pointer_x, h->pointer_y) >= 0)
      return HOST_CURSOR_KIND_POINTER;
    if (!has_panes)
      return HOST_CURSOR_KIND_DEFAULT;
  }
  if (host_about_active(h) && !host_prompt_focused(h)) {
    if (host_about_link_hit_at(h, h->pointer_x, h->pointer_y) >= 0)
      return HOST_CURSOR_KIND_POINTER;
    if (!has_panes)
      return HOST_CURSOR_KIND_DEFAULT;
  }
  if (host_test_buf_active(h) && !host_prompt_focused(h)) {
    if (host_test_buf_pointer_cursor_at(h, h->pointer_x, h->pointer_y))
      return HOST_CURSOR_KIND_POINTER;
    if (!has_panes)
      return HOST_CURSOR_KIND_DEFAULT;
  }
  if (h->svc && h->special.active &&
      host_special_pane_at(h, h->pointer_x, h->pointer_y, NULL) != NULL) {
    {
      int in_dir = 0;
      int dir_seg = -1;

      (void)host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y, NULL,
                                     &dir_seg, &in_dir);
      if (dir_seg >= 0)
        return HOST_CURSOR_KIND_POINTER;
      if (in_dir)
        return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_modeline_pane_at(h, h->pointer_x, h->pointer_y, NULL))
      return HOST_CURSOR_KIND_POINTER;
    if (host_man_active(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_vc_active(h))
      return (host_vc_hunk_hit_at(h, h->pointer_x, h->pointer_y) >= 0 ||
              host_vc_log_hit_at(h, h->pointer_x, h->pointer_y) >= 0 ||
              host_vc_list_hit_at(h, h->pointer_x, h->pointer_y) >= 0)
                 ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
    if (host_about_active(h) && !host_prompt_focused(h))
      return host_about_link_hit_at(h, h->pointer_x, h->pointer_y) >= 0
                 ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
    if (host_test_buf_active(h) && !host_prompt_focused(h))
      return host_test_buf_pointer_cursor_at(h, h->pointer_x, h->pointer_y)
                 ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
    if (host_docker_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_describe_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_describe_command_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_describe_bindings_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_messages_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_attention_active(h) && !host_prompt_focused(h)) {
      int dir_si = -1;
      int dir_seg = -1;
      int dir_in = 0;
      int idx = -1;

      if (host_attention_dir_hit_at(h, h->pointer_x, h->pointer_y, &dir_si,
                                    &dir_seg, &dir_in, NULL, 0))
        return dir_seg >= 0 ? HOST_CURSOR_KIND_POINTER
                            : HOST_CURSOR_KIND_DEFAULT;
      if (host_attention_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_buffers_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_buffers_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_code_sessions_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_code_sessions_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_search_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_search_path_hit_at(h, h->pointer_x, h->pointer_y, NULL, 0) ||
          (host_search_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
           idx >= 0))
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_options_active(h) && !host_prompt_focused(h)) {
      if (host_options_hit_at(h, h->pointer_x, h->pointer_y, NULL, NULL))
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
  }
  else if (!h->svc) {
    if (host_man_active(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_vc_active(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_describe_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_about_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_test_buf_active(h) && !host_prompt_focused(h)) {
      if (host_test_buf_pointer_cursor_at(h, h->pointer_x, h->pointer_y))
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_describe_command_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_describe_bindings_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_messages_active(h) && !host_prompt_focused(h))
      return HOST_CURSOR_KIND_DEFAULT;
    if (host_attention_active(h) && !host_prompt_focused(h)) {
      int dir_si = -1;
      int dir_seg = -1;
      int dir_in = 0;
      int idx = -1;

      if (host_attention_dir_hit_at(h, h->pointer_x, h->pointer_y, &dir_si,
                                    &dir_seg, &dir_in, NULL, 0))
        return dir_seg >= 0 ? HOST_CURSOR_KIND_POINTER
                            : HOST_CURSOR_KIND_DEFAULT;
      if (host_attention_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_buffers_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_buffers_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_code_sessions_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_code_sessions_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_search_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_search_path_hit_at(h, h->pointer_x, h->pointer_y, NULL, 0) ||
          (host_search_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
           idx >= 0))
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (host_options_active(h) && !host_prompt_focused(h)) {
      if (host_options_hit_at(h, h->pointer_x, h->pointer_y, NULL, NULL))
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
  }
  if (host_prompt_focused(h)) {
    const char *pk = h->host_prompt_kind;

    if (strcmp(pk, "execute") == 0 ||
        strcmp(pk, "describe-command") == 0) {
      int idx = -1;

      if (host_execute_hit_at(h, h->pointer_x, h->pointer_y, &idx) &&
          idx >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (strcmp(pk, "search-results") == 0 ||
        strcmp(pk, "session-picker") == 0 || host_prompt_is_file_kind(h))
      return HOST_CURSOR_KIND_DEFAULT;
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int cell_col;
      int cell_row;
      const ServicePane *p = NULL;
      int i;

      if (h->line_h <= 0 || h->cell_w <= 0.0)
        return HOST_CURSOR_KIND_DEFAULT;
      cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
      cell_row = (by - h->content_top) / h->line_h;
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];

        if (cell_col >= q->x && cell_col < q->x + q->cols &&
            cell_row >= q->y && cell_row < q->y + q->rows) {
          p = q;
          break;
        }
      }
      if (!p || by < h->content_top || by >= h->status_top)
        return HOST_CURSOR_KIND_DEFAULT;
      if (cell_row < p->y + host_pane_modeline_rows(h, p)) {
        int in_dir = 0;
        int dir_seg = -1;

        if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y, NULL,
                                     &dir_seg, &in_dir) &&
            dir_seg >= 0)
          return HOST_CURSOR_KIND_POINTER;
        if (in_dir)
          return HOST_CURSOR_KIND_DEFAULT;
        return p->id && p->id[0] ? HOST_CURSOR_KIND_POINTER
                                  : HOST_CURSOR_KIND_DEFAULT;
      }
      if (host_utility_view_visible_on_pane(h, p)) {
        int idx = -1;

        if (host_cuts_view_active(h) &&
            host_cuts_hit_at(h, h->pointer_x, h->pointer_y, &idx) && idx >= 0)
          return HOST_CURSOR_KIND_POINTER;
        return HOST_CURSOR_KIND_DEFAULT;
      }
      {
        int has_tabs = 0;
        const ServiceViewEntry *ae;

        (void)has_tabs;
        ae = p->view ? service_view_find_entry(v, p->view) : NULL;
        if (ae && ae->surface && strcmp(ae->surface, "dir") == 0) {
          int content_start = p->y + host_pane_modeline_rows(h, p);
          int row_offset = cell_row - content_start;
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int text_x0 = x0 + 4 * s;
          int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);

          if (row_offset == 0) {
            int header_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w);
            int hit = host_dir_header_hit(
                ae, host_pane_content_cols_for(h, p, ae), scroll_x,
                header_col, NULL);

            return (hit > 0 && p->id && p->id[0])
                       ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
          }
          if (row_offset > 0) {
            int line = p->first_line + (row_offset - 1);
            int logical_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                scroll_x;
            int target = host_dir_click_target(ae, line, logical_col, NULL,
                                               NULL);

            if (target == HOST_DIR_CLICK_MARK ||
                target == HOST_DIR_CLICK_CHMOD ||
                target == HOST_DIR_CLICK_OPEN)
              return HOST_CURSOR_KIND_POINTER;
          }
          return HOST_CURSOR_KIND_DEFAULT;
        }
        if (ae && host_entry_is_code(ae)) {
          HostCodePaneGeom g;

          /* Bred [data-hover] date tooltip uses cursor: help (arrow with a
           * question mark rather than the hand pointer). */
          if (host_code_time_hover_at(h))
            return HOST_CURSOR_KIND_HELP;
          if (host_code_model_hover_at(h))
            return HOST_CURSOR_KIND_POINTER;
          if (!host_code_pane_geom(h, v, p, ae, &g))
            return HOST_CURSOR_KIND_DEFAULT;
          if (by >= g.content_y0 && by < g.content_bottom) {
            int r = (by - g.content_y0) / h->line_h;
            int li = p->first_line + r;
            const ServiceRow *row = r >= 0 && r < g.content_rows
                ? service_entry_row_at(ae, li) : NULL;

            if (row && row->n_links > 0) {
              const char *line = row->text ? row->text : "";
              int col = (int)floor(
                            ((double)bx - (double)g.text_x0) /
                            (h->cell_w > 0.0 ? h->cell_w : 1.0)) +
                        g.scroll_x;

              if (host_markdown_row_link_at(row, line, col) >= 0)
                return HOST_CURSOR_KIND_POINTER;
            }

            /* Hand cursor on rows with clickable actions/chips and on a
             * tool/instructions/compaction row's disclosure arrow/leading
             * handle; normal transcript text and metadata/status labels
             * stay default except clickable model labels. */
            if (row && row->kind && strncmp(row->kind, "question", 8) == 0) {
              char qform[160];

              if (host_q_row_record(row))
                return HOST_CURSOR_KIND_DEFAULT;
              qform[0] = '\0';
              (void)host_q_row_form(row, qform, sizeof(qform));
              if (host_question_ui_sync(h, ae) &&
                  strcmp(qform, h->host_question_ui_form) == 0 &&
                  (strcmp(row->kind, "question-option") == 0 ||
                   strcmp(row->kind, "question-custom") == 0 ||
                   strcmp(row->kind, "question-actions") == 0))
                return HOST_CURSOR_KIND_POINTER;
              if (strcmp(row->kind, "question") != 0)
                return HOST_CURSOR_KIND_DEFAULT;
            }
            if (row && row->n_actions > 0)
              return HOST_CURSOR_KIND_POINTER;
            if (row && row->kind &&
                (strcmp(row->kind, "tool") == 0 ||
                 strcmp(row->kind, "instructions") == 0 ||
                 strcmp(row->kind, "compaction") == 0) &&
                row->tool_details && row->tool_details[0]) {
              const char *line = host_entry_line_for_render(h, ae, li);
              size_t llen = line ? strlen(line) : 0;
              int wlen = host_code_row_handle_bytes(row->kind, line, llen);
              int wcols = (wlen > 0 && (size_t)wlen <= llen)
                              ? display_width_segment(line, (size_t)wlen, NULL)
                              : 0;
              int col = (int)floor(((double)bx - (double)g.text_x0) /
                                   h->cell_w);

              if (col >= 0 && col < HOST_CODE_TOOL_PREFIX_COLS + wcols)
                return HOST_CURSOR_KIND_POINTER;
            }
          }
          return HOST_CURSOR_KIND_DEFAULT;
        }
        if (ae && host_entry_is_markdown(ae)) {
          return host_markdown_link_hit_at_pane(h, p, ae, h->pointer_x,
                                               h->pointer_y) >= 0
                     ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
        }
        if (ae && host_entry_is_processes(ae)) {
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int text_x0 = x0 + 4 * s;
          int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
          int logical_col =
              (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
              scroll_x;

          return host_processes_cursor_hit_at(h, ae, p, cell_row, logical_col)
                     ? HOST_CURSOR_KIND_POINTER : HOST_CURSOR_KIND_DEFAULT;
        }
        if (ae && host_apt_surface(ae)) {
          int content_start = p->y + host_pane_modeline_rows(h, p);
          int line = p->first_line + (cell_row - content_start);
          int line_count = service_entry_line_count(ae);
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int base_x0 = x0 + 4 * s;
          int gutter_cols = host_entry_gutter_cols(h, ae);
          int gutter_right = gutter_cols > 0
              ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
              : base_x0;
          int text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
          int scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
          int logical_col =
              (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
              scroll_x;

          if (cell_row >= content_start && line >= 0 &&
              line < line_count && !(gutter_cols > 0 && bx < gutter_right) &&
              host_apt_clickable_at(ae, line, logical_col))
            return HOST_CURSOR_KIND_POINTER;
        }
        if (ae && host_entry_is_code_new(ae)) {
          HostPromptMetaGeom mg;

          if (host_code_new_prompt_enter_geom(h, p, &mg) &&
              (host_prompt_meta_enter_hit(&mg, h, h->pointer_x,
                                          h->pointer_y) ||
               host_prompt_meta_model_hit(&mg, h, h->pointer_x,
                                          h->pointer_y)))
            return HOST_CURSOR_KIND_POINTER;
          return HOST_CURSOR_KIND_DEFAULT;
        }
        if (ae && host_entry_is_text_editable(ae)) {
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int base_x0 = x0 + 4 * s;
          int gutter_cols = host_entry_gutter_cols(h, ae);
          int gutter_right = gutter_cols > 0
              ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
              : base_x0;

          if (host_entry_is_output(ae) &&
              host_pane_output_footer_rows(h, p) > 0 &&
              p->first_line +
                      (cell_row - (p->y + host_pane_modeline_rows(h, p))) ==
                  service_entry_line_count(ae))
            return HOST_CURSOR_KIND_DEFAULT;
          if (gutter_cols > 0 && bx < gutter_right)
            return HOST_CURSOR_KIND_DEFAULT;
          return HOST_CURSOR_KIND_TEXT;
        }
      }
      return HOST_CURSOR_KIND_DEFAULT;
    }
    if (by >= h->content_top && by < h->status_top) {
      int gutter_cols;
      int gutter_right = h->margin_px;

      if (by < host_local_content_y0(h)) {
        int dir_pane = -1;
        int dir_seg = -1;

        if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y,
                                     &dir_pane, &dir_seg, NULL) &&
            dir_seg >= 0)
          return HOST_CURSOR_KIND_POINTER;
        return HOST_CURSOR_KIND_DEFAULT;
      }
      gutter_cols = host_service_local_gutter_cols(h, v);

      if (gutter_cols > 0)
        gutter_right += (int)llround((double)gutter_cols * h->cell_w);
      if (gutter_cols > 0 && bx < gutter_right)
        return HOST_CURSOR_KIND_DEFAULT;
      if (v && (v->has_buffer ||
                host_entry_is_text_editable(service_active_entry(v))))
        return HOST_CURSOR_KIND_TEXT;
    }
    return HOST_CURSOR_KIND_DEFAULT;
  }
  if (h->core && slice_current_index(h->core) >= 0 &&
      by >= h->content_top && by < h->status_top && h->line_h > 0 &&
      h->cell_w > 0.0) {
    int gutter_cols;
    int gutter_right = h->margin_px;

    if (by < host_local_content_y0(h)) {
      int dir_pane = -1;
      int dir_seg = -1;

      if (host_modeline_dir_hit_at(h, h->pointer_x, h->pointer_y,
                                   &dir_pane, &dir_seg, NULL) &&
          dir_seg >= 0)
        return HOST_CURSOR_KIND_POINTER;
      return HOST_CURSOR_KIND_DEFAULT;
    }
    gutter_cols = host_core_gutter_cols(h);

    if (gutter_cols > 0)
      gutter_right += (int)llround((double)gutter_cols * h->cell_w);
    if (gutter_cols > 0 && bx < gutter_right)
      return HOST_CURSOR_KIND_DEFAULT;
    return HOST_CURSOR_KIND_TEXT;
  }
  return HOST_CURSOR_KIND_DEFAULT;
}

static int host_hover_set(char *text, size_t text_cap, char *log_text,
                          size_t log_cap, const char *cmd, const char *arg) {
  char clean[300];
  size_t j = 0;
  size_t i;

  if (!text || text_cap == 0 || !log_text || log_cap == 0 || !cmd ||
      !cmd[0])
    return 0;
  snprintf(log_text, log_cap, "%s", cmd);
  if (arg && arg[0]) {
    for (i = 0; arg[i] && j + 1 < sizeof(clean); i++) {
      unsigned char c = (unsigned char)arg[i];

      if (c == '\n' || c == '\r' || c == '\t')
        c = ' ';
      if (c < 0x20 || c == 0x7f)
        continue;
      clean[j++] = (char)c;
    }
    clean[j] = '\0';
    while (j > 0 && clean[j - 1] == ' ')
      clean[--j] = '\0';
    if (clean[0]) {
      snprintf(text, text_cap, "%s: %s", cmd, clean);
      return 1;
    }
  }
  snprintf(text, text_cap, "%s", cmd);
  return 1;
}

static const char *host_hover_code_ml_command(int control) {
  switch (control) {
  case HOST_CODE_ML_DOCKER:
    return "docker";
  case HOST_CODE_ML_AGENT:
    return "set code agent";
  case HOST_CODE_ML_PLUS:
    return "code prompt";
  case HOST_CODE_ML_THINKING:
    return "toggle thinking";
  case HOST_CODE_ML_UP:
    return "previous message";
  case HOST_CODE_ML_DOWN:
    return "next message";
  default:
    return NULL;
  }
}

static const char *host_hover_action_command(const ServiceRowAction *a,
                                             char *buf, size_t cap) {
  const char *op;

  if (!a || !buf || cap == 0)
    return NULL;
  op = a->op ? a->op : "";
  if (strcmp(op, "open-file") == 0)
    return "open link";
  if (strcmp(op, "focus") == 0)
    return "focus";
  if (strcmp(op, "code-question") == 0)
    return a->cancel ? "skip question" : "answer question";
  if (strcmp(op, "code-permission") == 0) {
    if (a->decision && strcmp(a->decision, "once") == 0)
      return "allow once";
    if (a->decision && strcmp(a->decision, "always") == 0)
      return "allow always";
    if (a->decision && strcmp(a->decision, "reject") == 0)
      return "reject";
    return "code-permission";
  }
  if (a->label && a->label[0])
    return a->label;
  if (op[0]) {
    snprintf(buf, cap, "%s", op);
    return buf;
  }
  return NULL;
}

int host_hover_command_text(const Host *h, char *text, size_t text_cap,
                            char *log_text, size_t log_cap) {
  int s;
  int bx;
  int by;
  int has_panes;
  double x;
  double y;
  char buf[160];

  if (text && text_cap > 0)
    text[0] = '\0';
  if (log_text && log_cap > 0)
    log_text[0] = '\0';
  if (!h || !text || text_cap == 0 || !log_text || log_cap == 0 ||
      !h->pointer_in)
    return 0;
  if (h->adrag_active || h->pdrag_active || h->sel_drag_active ||
      h->testbuf.drag_active)
    return 0;
  x = h->pointer_x;
  y = h->pointer_y;
  if (host_context_menu_active(h)) {
    if (host_context_menu_hover_command(h, x, y, text, text_cap)) {
      snprintf(log_text, log_cap, "%s", text);
      return 1;
    }
    return 0;
  }
  {
    int ctl = host_window_control_at(h, x, y);

    if (host_generation_control_at(h, x, y))
      return host_hover_set(text, text_cap, log_text, log_cap,
                            "restart for new build", NULL);
    if (host_attention_control_at(h, x, y)) {
      const ServiceView *av = h && h->svc ? service_client_view(h->svc) : NULL;

      return host_hover_set(text, text_cap, log_text, log_cap,
                            (av && av->n_attention > 0) ? "attention next"
                                                        : "code overview",
                            NULL);
    }
    if (host_calendar_control_at(h, x, y))
      return host_hover_set(text, text_cap, log_text, log_cap, "calendar",
                            NULL);
    if (host_split_control_at(h, x, y))
      return host_hover_set(text, text_cap, log_text, log_cap, "split",
                            NULL);
    if (host_options_control_at(h, x, y))
      return host_hover_set(text, text_cap, log_text, log_cap, "options",
                            NULL);
    if (host_assist_control_at(h, x, y))
      return host_hover_set(text, text_cap, log_text, log_cap, "assist", NULL);
    if (ctl >= 0) {
      const char *cmd = "close window";

      if (ctl == 0)
        cmd = "restart";
      else if (ctl == 1)
        cmd = "minimize";
      else if (ctl == 2)
        cmd = h->max_state ? "unmaximize" : "maximize";
      return host_hover_set(text, text_cap, log_text, log_cap, cmd, NULL);
    }
  }
  {
    HostDiskPopupGeom dg;
    int region = 0;

    if (host_disk_popup_hit_at(h, x, y, &dg, &region)) {
      if (region >= 2 && region <= 3) {
        int btn = region - 2;
        const char *cmd;

        if (dg.kind == 1)
          cmd = btn == 0 ? "revert buffer" : "markdown reload";
        else
          cmd = btn == 0 ? "revert buffer" : "save";
        return host_hover_set(text, text_cap, log_text, log_cap, cmd, NULL);
      }
      return 0;
    }
  }
  if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind)) {
    int hit = host_confirm_dialog_hit(h, x, y);

    if (hit < 0)
      return 0;
    if (hit == 0)
      return host_hover_set(text, text_cap, log_text, log_cap, "yes", NULL);
    if (hit == 1)
      return host_hover_set(text, text_cap, log_text, log_cap, "no", NULL);
    return host_hover_set(text, text_cap, log_text, log_cap, "close demand",
                          NULL);
  }
  if (host_prompt_panel_kind(h)) {
    int ph = host_prompt_panel_hover_command(h, x, y, text, text_cap);

    if (ph >= 0) {
      if (ph > 0) {
        snprintf(log_text, log_cap, "%s", text);
        return 1;
      }
      return 0;
    }
  }
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(x * (double)s);
  by = (int)(y * (double)s);
  {
    int ph = host_prompt_overlay_hover_command(h, x, y, text, text_cap);

    if (ph >= 0) {
      if (ph > 0) {
        snprintf(log_text, log_cap, "%s", text);
        return 1;
      }
      return 0;
    }
  }
  if (host_assist_separator_at(h, x, y))
    return 0;
  if (h->line_h > 0 && h->cell_w > 0.0 &&
      host_scrollbar_hit_at((Host *)h, bx, by))
    return 0;
  if (h->svc && !host_prompt_focused(h)) {
    int split_idx = -1;

    if (host_pane_split_hit((Host *)h, x, y, &split_idx))
      return 0;
  }
  if (host_assist_contains(h, x, y)) {
    if (host_assist_hover_command(h, x, y, text, text_cap)) {
      snprintf(log_text, log_cap, "%s", text);
      return 1;
    }
    return 0;
  }
  if (!host_prompt_focused(h) && (h->svc || h->core) &&
      host_modeline_close_pane_at(h, x, y, NULL))
    return host_hover_set(text, text_cap, log_text, log_cap, "close buffer",
                          NULL);
  if (!host_prompt_focused(h) && (h->svc || h->core) &&
      host_modeline_icon_hit((Host *)h, x, y))
    return host_hover_set(text, text_cap, log_text, log_cap,
                          "describe buffer", NULL);
  if (!host_prompt_focused(h)) {
    int control = HOST_CODE_ML_NONE;
    const char *cmd;

    if (host_code_modeline_hit_at(h, x, y, NULL, &control)) {
      cmd = host_hover_code_ml_command(control);
      if (cmd)
        return host_hover_set(text, text_cap, log_text, log_cap, cmd, NULL);
      return 0;
    }
  }
  has_panes = host_cursor_has_service_panes(h);
  if (!has_panes && host_utility_on_active_pane(h) && !host_prompt_focused(h))
    return 0;
  if (host_man_active(h)) {
    if (host_man_link_hit_at((Host *)h, x, y) >= 0)
      return host_hover_set(text, text_cap, log_text, log_cap,
                            "man open link", NULL);
    if (!has_panes)
      return 0;
  }
  if (host_vc_active(h)) {
    if (host_vc_hover_command(h, x, y, text, text_cap)) {
      snprintf(log_text, log_cap, "%s", text);
      return 1;
    }
    if (!has_panes)
      return 0;
  }
  if (host_about_active(h) && !host_prompt_focused(h)) {
    if (host_about_link_hit_at((Host *)h, x, y) >= 0)
      return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                            NULL);
    if (!has_panes)
      return 0;
  }
  if (host_test_buf_active(h) && !host_prompt_focused(h)) {
    if (host_test_buf_pointer_cursor_at((Host *)h, x, y)) {
      const char *cmd = NULL;

      switch (h->testbuf.hover_kind) {
      case HOST_TEST_BUF_TARGET_INTRO_SPLIT:
      case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT:
      case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK:
        cmd = "split";
        break;
      case HOST_TEST_BUF_TARGET_INTRO_TEST_BUF:
        cmd = "test buf";
        break;
      case HOST_TEST_BUF_TARGET_INTRO_BUFFERS:
        cmd = "buffers";
        break;
      case HOST_TEST_BUF_TARGET_MOVE_BOX:
        cmd = "move";
        break;
      case HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT:
      case HOST_TEST_BUF_TARGET_YELL_WORDS_DARK:
      case HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT:
      case HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK:
        cmd = "yell";
        break;
      case HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT:
      case HOST_TEST_BUF_TARGET_DIR_ICON_DARK:
      case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT:
      case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK:
        cmd = "open dir";
        break;
      case HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT:
      case HOST_TEST_BUF_TARGET_DIR_NAV_DARK:
        cmd = "goto home";
        break;
      case HOST_TEST_BUF_TARGET_CIRCLE:
        cmd = "test buf circle";
        break;
      case HOST_TEST_BUF_TARGET_EMBEDDED_PANEL:
        cmd = "embedded panel";
        break;
      case HOST_TEST_BUF_TARGET_EMBEDDED_CODE:
        cmd = "embedded code";
        break;
      case HOST_TEST_BUF_TARGET_RESIZE_HANDLE:
        cmd = "resize";
        break;
      default:
        break;
      }
      if (cmd)
        return host_hover_set(text, text_cap, log_text, log_cap, cmd, NULL);
      return 0;
    }
    if (!has_panes)
      return 0;
  }
  if (h->svc && h->special.active &&
      host_special_pane_at((Host *)h, x, y, NULL) != NULL) {
    {
      int in_dir = 0;
      int dir_pane = -1;
      int dir_seg = -1;

      (void)host_modeline_dir_hit_at((Host *)h, x, y, &dir_pane, &dir_seg,
                                     &in_dir);
      if (dir_seg >= 0) {
        char pathbuf[1024];

        if (host_modeline_dir_segment_path(h, dir_pane, dir_seg, pathbuf,
                                           sizeof(pathbuf)))
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "open link", pathbuf);
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "open link", NULL);
      }
      if (in_dir)
        return 0;
    }
    if (host_modeline_pane_at(h, x, y, NULL))
      return host_hover_set(text, text_cap, log_text, log_cap, "focus pane",
                            NULL);
    if (host_man_active(h) || host_vc_active(h) || host_about_active(h) ||
        host_test_buf_active(h) || host_docker_active(h) ||
        host_describe_active(h) || host_describe_command_active(h) ||
        host_describe_bindings_active(h) || host_messages_active(h))
      return 0;
    if (host_attention_active(h) && !host_prompt_focused(h)) {
      int dir_si = -1;
      int dir_seg = -1;
      int dir_in = 0;
      int idx = -1;
      char target[1024];

      if (host_attention_dir_hit_at((Host *)h, x, y, &dir_si, &dir_seg,
                                    &dir_in, target, sizeof(target))) {
        if (dir_seg >= 0)
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "open link",
                                target[0] ? target : NULL);
        return 0;
      }
      if (host_attention_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "attention focus", NULL);
      return 0;
    }
    if (host_buffers_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_buffers_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "open buffer", NULL);
      return 0;
    }
    if (host_code_sessions_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_code_sessions_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "switch-to-buf", NULL);
      return 0;
    }
    if (host_search_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_search_path_hit_at((Host *)h, x, y, NULL, 0))
        return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                              NULL);
      if (host_search_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                              NULL);
      return 0;
    }
    if (host_options_active(h) && !host_prompt_focused(h)) {
      int idx = -1;
      int detail = 0;

      if (host_options_hit_at((Host *)h, x, y, &idx, &detail) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              detail ? "toggle option detail" : "toggle option",
                              NULL);
      return 0;
    }
  }
  else if (!h->svc) {
    if (host_man_active(h) || host_vc_active(h))
      return 0;
    if (host_describe_active(h) && !host_prompt_focused(h))
      return 0;
    if (host_about_active(h) && !host_prompt_focused(h))
      return 0;
    if (host_test_buf_active(h) && !host_prompt_focused(h)) {
      if (host_test_buf_pointer_cursor_at((Host *)h, x, y)) {
        const char *cmd = NULL;

        switch (h->testbuf.hover_kind) {
        case HOST_TEST_BUF_TARGET_INTRO_SPLIT:
        case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT:
        case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK:
          cmd = "split";
          break;
        case HOST_TEST_BUF_TARGET_INTRO_TEST_BUF:
          cmd = "test buf";
          break;
        case HOST_TEST_BUF_TARGET_INTRO_BUFFERS:
          cmd = "buffers";
          break;
        case HOST_TEST_BUF_TARGET_MOVE_BOX:
          cmd = "move";
          break;
        case HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT:
        case HOST_TEST_BUF_TARGET_YELL_WORDS_DARK:
        case HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT:
        case HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK:
          cmd = "yell";
          break;
        case HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT:
        case HOST_TEST_BUF_TARGET_DIR_ICON_DARK:
        case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT:
        case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK:
          cmd = "open dir";
          break;
        case HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT:
        case HOST_TEST_BUF_TARGET_DIR_NAV_DARK:
          cmd = "goto home";
          break;
        default:
          break;
        }
        if (cmd)
          return host_hover_set(text, text_cap, log_text, log_cap, cmd, NULL);
        return 0;
      }
      return 0;
    }
    if (host_describe_command_active(h) && !host_prompt_focused(h))
      return 0;
    if (host_describe_bindings_active(h) && !host_prompt_focused(h))
      return 0;
    if (host_messages_active(h) && !host_prompt_focused(h))
      return 0;
    if (host_attention_active(h) && !host_prompt_focused(h)) {
      int dir_si = -1;
      int dir_seg = -1;
      int dir_in = 0;
      int idx = -1;
      char target[1024];

      if (host_attention_dir_hit_at((Host *)h, x, y, &dir_si, &dir_seg,
                                    &dir_in, target, sizeof(target))) {
        if (dir_seg >= 0)
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "open link",
                                target[0] ? target : NULL);
        return 0;
      }
      if (host_attention_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "attention focus", NULL);
      return 0;
    }
    if (host_buffers_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_buffers_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "open buffer", NULL);
      return 0;
    }
    if (host_code_sessions_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_code_sessions_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              "switch-to-buf", NULL);
      return 0;
    }
    if (host_search_active(h) && !host_prompt_focused(h)) {
      int idx = -1;

      if (host_search_path_hit_at((Host *)h, x, y, NULL, 0))
        return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                              NULL);
      if (host_search_hit_at((Host *)h, x, y, &idx) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                              NULL);
      return 0;
    }
    if (host_options_active(h) && !host_prompt_focused(h)) {
      int idx = -1;
      int detail = 0;

      if (host_options_hit_at((Host *)h, x, y, &idx, &detail) && idx >= 0)
        return host_hover_set(text, text_cap, log_text, log_cap,
                              detail ? "toggle option detail" : "toggle option",
                              NULL);
      return 0;
    }
  }
  if (host_prompt_focused(h)) {
    const char *pk = h->host_prompt_kind;

    if (strcmp(pk, "execute") == 0 ||
        strcmp(pk, "describe-command") == 0) {
      if (host_execute_hover_command((Host *)h, x, y, text, text_cap)) {
        snprintf(log_text, log_cap, "%s", text);
        return 1;
      }
      return 0;
    }
    if (strcmp(pk, "search-results") == 0 ||
        strcmp(pk, "session-picker") == 0 || host_prompt_is_file_kind(h))
      return 0;
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int cell_col;
      int cell_row;
      const ServicePane *p = NULL;
      int i;

      if (h->line_h <= 0 || h->cell_w <= 0.0)
        return 0;
      cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
      cell_row = (by - h->content_top) / h->line_h;
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];

        if (cell_col >= q->x && cell_col < q->x + q->cols &&
            cell_row >= q->y && cell_row < q->y + q->rows) {
          p = q;
          break;
        }
      }
      if (!p || by < h->content_top || by >= h->status_top)
        return 0;
      if (cell_row < p->y + host_pane_modeline_rows(h, p)) {
        int in_dir = 0;
        int dir_pane = -1;
        int dir_seg = -1;

        if (host_modeline_dir_hit_at(h, x, y, &dir_pane, &dir_seg,
                                     &in_dir) &&
            dir_seg >= 0) {
          char pathbuf[1024];

          if (host_modeline_dir_segment_path(h, dir_pane, dir_seg, pathbuf,
                                             sizeof(pathbuf)))
            return host_hover_set(text, text_cap, log_text, log_cap,
                                  "open link", pathbuf);
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "open link", NULL);
        }
        if (in_dir)
          return 0;
        if (p->id && p->id[0])
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "focus pane", NULL);
        return 0;
      }
      if (host_utility_view_visible_on_pane(h, p)) {
        int idx = -1;

        if (host_cuts_view_active(h) &&
            host_cuts_hit_at(h, x, y, &idx) && idx >= 0)
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "insert cut", NULL);
        return 0;
      }
      {
        const ServiceViewEntry *ae = p->view
            ? service_view_find_entry(v, p->view) : NULL;

        if (ae && ae->surface && strcmp(ae->surface, "dir") == 0) {
          int content_start = p->y + host_pane_modeline_rows(h, p);
          int row_offset = cell_row - content_start;
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int text_x0 = x0 + 4 * s;
          int scroll_x =
              host_pane_scroll_x_clamped((Host *)h, v, p, ae);

          if (row_offset == 0) {
            int header_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w);
            int seg = -1;
            int hit = host_dir_header_hit(
                ae, host_pane_content_cols_for(h, p, ae), scroll_x,
                header_col, &seg);

            if (hit == 3)
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "close buffer", NULL);
            if (hit == 2)
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "clear marks", NULL);
            if (hit == 1 && seg >= 0) {
              const char *path = host_dir_header_segment_path(ae, seg);

              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "open link", path);
            }
            return 0;
          }
          if (row_offset > 0) {
            int line = p->first_line + (row_offset - 1);
            int logical_col =
                (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
                scroll_x;
            int target = host_dir_click_target(ae, line, logical_col, NULL,
                                               NULL);

            if (target == HOST_DIR_CLICK_MARK)
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "mark", NULL);
            if (target == HOST_DIR_CLICK_CHMOD)
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "chmod", NULL);
            if (target == HOST_DIR_CLICK_OPEN)
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "open link", NULL);
          }
          return 0;
        }
        if (ae && host_entry_is_code(ae)) {
          HostCodePaneGeom g;

          if (host_code_model_hover_at(h))
            return host_hover_set(text, text_cap, log_text, log_cap,
                                  "set code model", NULL);
          if (!host_code_pane_geom((Host *)h, v, p, ae, &g))
            return 0;
          if (by >= g.content_y0 && by < g.content_bottom) {
            int r = (by - g.content_y0) / h->line_h;
            int li = p->first_line + r;
            const ServiceRow *row = r >= 0 && r < g.content_rows
                ? service_entry_row_at(ae, li) : NULL;
            const char *line_text =
                host_entry_line_for_render((Host *)h, ae, li);
            const char *code_kind = ae->kind &&
                                    strcmp(ae->kind, "external-stream") == 0
                                        ? host_code_line_kind(ae, li) : NULL;
            int tool_row;
            int instructions_row;
            int compaction_row;
            int col;
            int row_scroll_x;
            int line_width;

            if (!line_text)
              line_text = row && row->text ? row->text : "";
            if (!row)
              return 0;
            if (ae && ae->kind &&
                strcmp(ae->kind, "external-stream") == 0)
              code_kind = host_code_line_kind(ae, li);
            col = (int)floor(((double)bx - (double)g.text_x0) /
                             (h->cell_w > 0.0 ? h->cell_w : 1.0)) +
                  g.scroll_x;
            if (row->n_links > 0) {
              int lk = host_markdown_row_link_at(row, line_text, col);

              if (lk >= 0 && lk < row->n_links) {
                const char *href = row->links[lk].href;
                const char *kind = row->links[lk].kind;
                int external = kind && strcmp(kind, "external") == 0;

                if (!external && href &&
                    (strncmp(href, "http://", 7) == 0 ||
                     strncmp(href, "https://", 8) == 0 ||
                     strncmp(href, "mailto:", 7) == 0))
                  external = 1;
                return host_hover_set(text, text_cap, log_text, log_cap,
                                      external ? "open externally" : "open link",
                                      href);
              }
            }
            if (row->kind && strncmp(row->kind, "question", 8) == 0) {
              char qform[160];

              if (host_q_row_record(row))
                return 0;
              qform[0] = '\0';
              (void)host_q_row_form(row, qform, sizeof(qform));
              if (h->host_question_ui_active &&
                  strcmp(qform, h->host_question_ui_form) == 0) {
                if (strcmp(row->kind, "question-option") == 0)
                  return host_hover_set(text, text_cap, log_text, log_cap,
                                        "toggle option", NULL);
                if (strcmp(row->kind, "question-custom") == 0)
                  return host_hover_set(text, text_cap, log_text, log_cap,
                                        "edit answer", NULL);
                if (strcmp(row->kind, "question-actions") == 0) {
                  int qcol = (int)floor(
                      ((double)bx - (double)g.text_x0) / h->cell_w) +
                      g.scroll_x;

                  return host_hover_set(
                      text, text_cap, log_text, log_cap,
                      qcol < 10 ? "answer question" : "skip question", NULL);
                }
              }
              if (strcmp(row->kind, "question") != 0)
                return 0;
            }
            tool_row = code_kind && strcmp(code_kind, "tool") == 0;
            instructions_row =
                code_kind && strcmp(code_kind, "instructions") == 0;
            compaction_row =
                code_kind && strcmp(code_kind, "compaction") == 0;
            row_scroll_x = g.scroll_x;
            col = (int)floor(((double)bx - (double)g.text_x0) / h->cell_w) +
                  row_scroll_x;
            line_width = display_width_segment(line_text, strlen(line_text),
                                               NULL) +
                         ((tool_row || instructions_row || compaction_row)
                              ? HOST_CODE_TOOL_PREFIX_COLS : 0);
            if ((tool_row || instructions_row || compaction_row) &&
                row->tool_details && row->tool_details[0]) {
              size_t llen = strlen(line_text);
              int wlen = host_code_row_handle_bytes(code_kind, line_text,
                                                    llen);
              int wcols = (wlen > 0 && (size_t)wlen <= llen)
                              ? display_width_segment(line_text, (size_t)wlen,
                                                      NULL)
                              : 0;

              if (col >= 0 && col < HOST_CODE_TOOL_PREFIX_COLS + wcols)
                return host_hover_set(text, text_cap, log_text, log_cap,
                                      "toggle details", NULL);
            }
            if (row->n_actions > 0) {
              int sel = host_code_row_selected_index(ae);
              const char *selid = host_code_selected_row_id(ae);
              int row_selected = sel == li ||
                  (selid && selid[0] && row->id && row->id[0] &&
                   strcmp(selid, row->id) == 0);
              int chip = -1;
              const ServiceRowAction *act = NULL;
              const char *cmd;

              if (row_selected)
                chip = host_code_action_chip_at(row, line_width, col);
              if (row_selected && chip >= 0 && chip < row->n_actions)
                act = &row->actions[chip];
              else if (row_selected && row->n_actions > 0)
                act = &row->actions[0];
              if (!act)
                return host_hover_set(text, text_cap, log_text, log_cap,
                                      "select", NULL);
              cmd = host_hover_action_command(act, buf, sizeof(buf));
              if (cmd)
                return host_hover_set(text, text_cap, log_text, log_cap, cmd,
                                      NULL);
              return 0;
            }
          }
          return 0;
        }
        if (ae && host_entry_is_markdown(ae)) {
          int lk = host_markdown_link_hit_at_pane((Host *)h, p, ae, x, y);

          if (lk >= 0 && lk < ae->markdown.n_links) {
            const ServiceMarkdownLink *ln = &ae->markdown.links[lk];
            const char *href = ln->href ? ln->href : "";
            int external = strcmp(ln->kind, "external") == 0 ||
                           strncmp(href, "http://", 7) == 0 ||
                           strncmp(href, "https://", 8) == 0 ||
                           strncmp(href, "mailto:", 7) == 0;

            return host_hover_set(text, text_cap, log_text, log_cap,
                                  external ? "open externally" : "open link",
                                  href);
          }
          return 0;
        }
        if (ae && host_entry_is_processes(ae)) {
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int text_x0 = x0 + 4 * s;
          int scroll_x =
              host_pane_scroll_x_clamped((Host *)h, v, p, ae);
          int logical_col =
              (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
              scroll_x;

          if (host_processes_cursor_hit_at((Host *)h, ae, p, cell_row,
                                           logical_col) &&
              host_processes_hover_command(h, ae, p, cell_row, logical_col,
                                           text, text_cap)) {
            snprintf(log_text, log_cap, "%s", text);
            return 1;
          }
          return 0;
        }
        if (ae && host_apt_surface(ae)) {
          int content_start = p->y + host_pane_modeline_rows(h, p);
          int line = p->first_line + (cell_row - content_start);
          int line_count = service_entry_line_count(ae);
          int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
          int base_x0 = x0 + 4 * s;
          int gutter_cols = host_entry_gutter_cols(h, ae);
          int gutter_right = gutter_cols > 0
              ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
              : base_x0;
          int text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
          int scroll_x =
              host_pane_scroll_x_clamped((Host *)h, v, p, ae);
          int logical_col =
              (int)floor(((double)bx - (double)text_x0) / h->cell_w) +
              scroll_x;

          if (cell_row >= content_start && line >= 0 &&
              line < line_count && !(gutter_cols > 0 && bx < gutter_right) &&
              host_apt_clickable_at(ae, line, logical_col)) {
            const char *surface = host_apt_surface(ae);

            return host_hover_set(
                text, text_cap, log_text, log_cap,
                surface && strcmp(surface, "apt-search") == 0 ? "info"
                                                               : "open",
                NULL);
          }
          return 0;
        }
        if (ae && host_entry_is_code_new(ae)) {
          HostPromptMetaGeom mg;
          const ServiceView *cv;

          if (host_code_new_prompt_enter_geom(h, p, &mg) &&
              (host_prompt_meta_enter_hit(&mg, h, x, y) ||
               host_prompt_meta_model_hit(&mg, h, x, y))) {
            if (host_prompt_meta_model_hit(&mg, h, x, y))
              return host_hover_set(text, text_cap, log_text, log_cap,
                                    "set code model", NULL);
            (void)cv;
            return host_hover_set(text, text_cap, log_text, log_cap,
                                  "new code session", NULL);
          }
          return 0;
        }
      }
      return 0;
    }
    if (by >= h->content_top && by < h->status_top) {
      if (by < host_local_content_y0(h)) {
        int dir_pane = -1;
        int dir_seg = -1;

        if (host_modeline_dir_hit_at(h, x, y, &dir_pane, &dir_seg, NULL) &&
            dir_seg >= 0) {
          char pathbuf[1024];

          if (host_modeline_dir_segment_path(h, dir_pane, dir_seg, pathbuf,
                                             sizeof(pathbuf)))
            return host_hover_set(text, text_cap, log_text, log_cap,
                                  "open link", pathbuf);
          return host_hover_set(text, text_cap, log_text, log_cap,
                                "open link", NULL);
        }
      }
    }
    return 0;
  }
  if (h->core && slice_current_index(h->core) >= 0 &&
      by >= h->content_top && by < h->status_top) {
    if (by < host_local_content_y0(h)) {
      int dir_pane = -1;
      int dir_seg = -1;

      if (host_modeline_dir_hit_at(h, x, y, &dir_pane, &dir_seg, NULL) &&
          dir_seg >= 0) {
        char pathbuf[1024];

        if (host_modeline_dir_segment_path(h, dir_pane, dir_seg, pathbuf,
                                           sizeof(pathbuf)))
          return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                                pathbuf);
        return host_hover_set(text, text_cap, log_text, log_cap, "open link",
                              NULL);
      }
    }
  }
  return 0;
}

void host_cursor_update(Host *h) {
  int kind;

  if (!h || !h->pointer_in)
    return;
  host_cursor_load(h);
  kind = host_cursor_desired_kind(h);
  if (h->cursor_set) {
    if (h->cursor_kind == kind)
      return;
    /* A missing action image already fell back to the default arrow for this
     * desired kind; do not re-apply/log it on every redraw. */
    if (h->cursor_fallback && h->cursor_desired_kind == kind)
      return;
  }
  host_cursor_apply(h, kind);
}


void host_cursor_refresh(Host *h, const char *reason) {
  if (!h)
    return;
  if (reason && reason[0])
    snprintf(h->cursor_reason, sizeof(h->cursor_reason), "%.24s", reason);
  else
    h->cursor_reason[0] = '\0';
  host_cursor_update(h);
}


void host_cursor_probe(Host *h, double lx, double ly) {
  int kind;
  HostCursorMetrics m;
  unsigned int iw = 0;
  unsigned int ih = 0;

  if (!h)
    return;
  h->pointer_x = lx;
  h->pointer_y = ly;
  h->pointer_in = 1;
  host_confirm_update_hover(h, "probe");
  kind = host_cursor_desired_kind(h);
  host_cursor_load(h);
  host_cursor_config_resolve(h);
  host_cursor_metrics(h, kind, &m);
  if (m.image) {
    iw = m.image->width;
    ih = m.image->height;
  }
  printf("info host_cursor kind=%s size=%d scale=%d buffer_scale=%d "
         "image=%ux%u logical=%dx%d hotspot=%d,%d size_source=%s "
         "theme_source=%s viewport=%d source=probe x=%.2f y=%.2f\n",
         host_cursor_kind_name(kind), m.size, m.scale, m.buffer_scale, iw, ih,
         m.lw, m.lh, m.hx, m.hy, h->cursor_size_source,
         h->cursor_theme_source, m.viewport, lx, ly);
  fflush(stdout);
}


static void pointer_button(void *data, struct wl_pointer *pointer,
                           uint32_t serial, uint32_t time, uint32_t button,
                           uint32_t state) {
  Host *h = data;

  (void)pointer;
  (void)time;
  host_axis_abort_motion(h, "button");
  printf("pointer button serial=%u button=%u state=%s x=%.2f y=%.2f\n", serial,
         button, state == WL_POINTER_BUTTON_STATE_PRESSED ? "pressed" : "released",
         h->pointer_x, h->pointer_y);
  fflush(stdout);
  if (state == WL_POINTER_BUTTON_STATE_RELEASED && button == BTN_LEFT)
    host_pointer_release_event(h, time);
  if (state == WL_POINTER_BUTTON_STATE_PRESSED && button == BTN_LEFT &&
      h->pointer_in)
    host_pointer_press_event(h, serial, time, host_pointer_shift_active(h));
  else if (button == BTN_MIDDLE) {
    if (state == WL_POINTER_BUTTON_STATE_PRESSED && h->pointer_in)
      host_pointer_middle_press(h, serial, time, "pointer");
    else if (state == WL_POINTER_BUTTON_STATE_RELEASED)
      host_pointer_middle_release(h, time, "pointer");
  }
  else if (button == BTN_RIGHT) {
    if (state == WL_POINTER_BUTTON_STATE_PRESSED && h->pointer_in)
      host_pointer_right_press(h, serial, time, "pointer");
    else if (state == WL_POINTER_BUTTON_STATE_RELEASED)
      host_pointer_right_release(h, time, "pointer");
  }
  host_cursor_refresh(h, "button");
}


static void pointer_axis(void *data, struct wl_pointer *pointer, uint32_t time,
                         uint32_t axis, wl_fixed_t value) {
  (void)pointer;
  host_pointer_axis_event(data, time, axis, value);
}


static void pointer_frame(void *data, struct wl_pointer *pointer) {
  (void)data;
  (void)pointer;
}


static void pointer_axis_source(void *data, struct wl_pointer *pointer,
                                uint32_t axis_source) {
  (void)pointer;
  host_axis_source(data, axis_source);
}


static void pointer_axis_stop(void *data, struct wl_pointer *pointer,
                              uint32_t time, uint32_t axis) {
  (void)pointer;
  host_axis_stop(data, time, axis);
}


static void pointer_axis_discrete(void *data, struct wl_pointer *pointer,
                                  uint32_t axis, int32_t discrete) {
  (void)pointer;
  host_axis_discrete(data, axis, discrete);
}


static void pointer_axis_value120(void *data, struct wl_pointer *pointer,
                                  uint32_t axis, int32_t value120) {
  (void)pointer;
  host_axis_value120(data, axis, value120);
}


const struct wl_pointer_listener pointer_listener = {
  .enter = pointer_enter,
  .leave = pointer_leave,
  .motion = pointer_motion,
  .button = pointer_button,
  .axis = pointer_axis,
  .frame = pointer_frame,
  .axis_source = pointer_axis_source,
  .axis_stop = pointer_axis_stop,
  .axis_discrete = pointer_axis_discrete,
  .axis_value120 = pointer_axis_value120,
};


/* ---------- touch ---------- */

static void touch_down(void *data, struct wl_touch *touch, uint32_t serial,
                       uint32_t time, struct wl_surface *surface, int32_t id,
                       wl_fixed_t x, wl_fixed_t y) {
  Host *h = data;

  (void)touch;
  (void)surface;
  h->touch_active = 1;
  printf("touch down serial=%u time=%u id=%d x=%.2f y=%.2f\n", serial, time, id,
         wl_fixed_to_double(x), wl_fixed_to_double(y));
  fflush(stdout);
}


static void touch_up(void *data, struct wl_touch *touch, uint32_t serial,
                     uint32_t time, int32_t id) {
  Host *h = data;

  (void)touch;
  h->touch_active = 0;
  printf("touch up serial=%u time=%u id=%d\n", serial, time, id);
  fflush(stdout);
}


static void touch_motion(void *data, struct wl_touch *touch, uint32_t time,
                         int32_t id, wl_fixed_t x, wl_fixed_t y) {
  (void)data;
  (void)touch;
  printf("touch motion time=%u id=%d x=%.2f y=%.2f\n", time, id,
         wl_fixed_to_double(x), wl_fixed_to_double(y));
  fflush(stdout);
}


static void touch_frame(void *data, struct wl_touch *touch) {
  (void)data;
  (void)touch;
}


static void touch_cancel(void *data, struct wl_touch *touch) {
  Host *h = data;

  (void)touch;
  h->touch_active = 0;
  printf("touch cancel\n");
  fflush(stdout);
}


const struct wl_touch_listener touch_listener = {
  .down = touch_down,
  .up = touch_up,
  .motion = touch_motion,
  .frame = touch_frame,
  .cancel = touch_cancel,
};
