/* Runtime visual tuning options (ui.* namespace).
 *
 * The owner tunes visual metrics frequently; keeping these in one table tied
 * to effective Options values lets a request be a value change (Options edit /
 * profile config) instead of a constant edit plus test rewrite. Defaults are
 * the exact historical pixel values so existing rendering is unchanged. */
#include "host_internal.h"

double host_tuning_chrome_icon_stroke = 2.0;
double host_tuning_close_x_radius = 5.5;
double host_tuning_scrollbar_scale = 1.0;
double host_tuning_confirm_msg_scale = 1.2;
double host_tuning_confirm_btn_scale = 1.2;

static int host_tuning_option_num(const HostOption *o, double *out) {
  if (!o || o->sensitive || !o->value || o->value->kind != PJ_NUM ||
      !isfinite(o->value->num))
    return 0;
  *out = o->value->num;
  return 1;
}

static double host_tuning_clamp(double v, double lo, double hi, double fallback) {
  if (!isfinite(v))
    return fallback;
  if (v < lo)
    return lo;
  if (v > hi)
    return hi;
  return v;
}

/* Reset to the built-in defaults, then apply any effective ui.* options.
 * Called from host_processes_options_sync on load and every option change. */
void host_tuning_apply_options(Host *h) {
  double v;
  int i;

  host_tuning_chrome_icon_stroke = 2.0;
  host_tuning_close_x_radius = 5.5;
  host_tuning_scrollbar_scale = 1.0;
  host_tuning_confirm_msg_scale = 1.2;
  host_tuning_confirm_btn_scale = 1.2;
  if (!h)
    return;
  for (i = 0; i < h->options.count; i++) {
    const HostOption *o = &h->options.items[i];

    if (!host_tuning_option_num(o, &v))
      continue;
    if (strcmp(o->name, "ui.chromeIconStroke") == 0)
      host_tuning_chrome_icon_stroke =
          host_tuning_clamp(v, 0.5, 8.0, 2.0);
    else if (strcmp(o->name, "ui.closeXRadius") == 0)
      host_tuning_close_x_radius = host_tuning_clamp(v, 1.0, 32.0, 5.5);
    else if (strcmp(o->name, "ui.scrollbarScale") == 0)
      host_tuning_scrollbar_scale = host_tuning_clamp(v, 0.5, 2.0, 1.0);
    else if (strcmp(o->name, "ui.confirmMessageScale") == 0)
      host_tuning_confirm_msg_scale = host_tuning_clamp(v, 0.5, 3.0, 1.2);
    else if (strcmp(o->name, "ui.confirmButtonScale") == 0)
      host_tuning_confirm_btn_scale = host_tuning_clamp(v, 0.5, 3.0, 1.2);
  }
}
