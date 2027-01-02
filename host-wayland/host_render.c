/* Software surface rendering, scrollbars, lexical + tree-sitter syntax, modeline and Dir columns.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"
#include "palette/palette_data.h"
#if defined(__SSE2__)
#include <emmintrin.h>
#endif

/* File-local forward declarations. */
static void host_man_draw_pane(Host *h, ShmBuffer *b,
                               const ServicePane *p, int x0, int y0,
                               int x1, int y1, int content_y0,
                               int content_rows, int has_tabs, int focused);
static void host_log_modeline(Host *h);
static int host_utility_mode_info(const Host *h, const ServicePane *p,
                                  HostModeInfo *mi);
static HostColor host_code_nb3_color(const HostPalette *pal);
static int host_code_time_hover_row(const Host *h);
static int host_digits_for_lines(int line_count);
int host_pane_focus_top_height(const Host *h);
static int host_gutter_cols_for_line_count(int line_count);



/* Built-in palette table generated from the single shared registry in
 * syntax/palette/palette_data.h (UI + lexical + tree-sitter bridge metadata).
 * Solarized dark/light entries preserve the exact legacy HostPalette values;
 * modern dark/light use neutral surfaces + accessible semantic colors. */
static HostPalette host_palettes[TRICH_PALETTE_COUNT];
static int host_palettes_ready;

static void host_palettes_init(void) {
  int id;

  if (host_palettes_ready)
    return;
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const TrichPaletteDef *def = &trich_palette_defs[id];
    HostPalette *pal = &host_palettes[id];
    int i;

    memset(pal, 0, sizeof(*pal));
#define COPY_UI(field) \
    pal->field.r = def->field.r; \
    pal->field.g = def->field.g; \
    pal->field.b = def->field.b;
    TRICH_PAL_UI_FIELD_LIST(COPY_UI)
#undef COPY_UI
    for (i = 0; i < SYN_CLASS_COUNT && i < TRICH_PAL_LEX_COUNT; i++) {
      pal->syntax[i].r = def->lexical[i].r;
      pal->syntax[i].g = def->lexical[i].g;
      pal->syntax[i].b = def->lexical[i].b;
    }
  }
  host_palettes_ready = 1;
}

int host_theme_palette_id(const Host *h) {
  int id = h ? h->palette_id : 0;

  if (id < 0 || id >= TRICH_PALETTE_COUNT)
    id = TRICH_PALETTE_SOLARIZED_DARK;
  return id;
}

int host_theme_cache_key(const Host *h) {
  return host_theme_palette_id(h);
}

int host_theme_is_light(const Host *h) {
  return strcmp(trich_palette_defs[host_theme_palette_id(h)].mode, "light") == 0;
}

const char *host_theme_family_name(const Host *h) {
  return trich_palette_defs[host_theme_palette_id(h)].family;
}

const char *host_theme_mode_name(const Host *h) {
  return trich_palette_defs[host_theme_palette_id(h)].mode;
}

const HostPalette *host_palette(const Host *h) {
  host_palettes_init();
  return &host_palettes[host_theme_palette_id(h)];
}

const char *host_theme_name(const Host *h) {
  const TrichPaletteDef *def = &trich_palette_defs[host_theme_palette_id(h)];

  return def->legacy_theme ? def->legacy_theme : def->canonical_id;
}

int host_theme_family_count(void) {
  int count = 0;
  int id;

  for (id = 0; id < TRICH_PALETTE_COUNT; id++)
    if (strcmp(trich_palette_defs[id].mode, "dark") == 0)
      count++;
  return count;
}

const char *host_theme_family_name_at(int index) {
  int id;

  if (index < 0)
    return "";
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    if (strcmp(trich_palette_defs[id].mode, "dark") != 0)
      continue;
    if (index-- == 0)
      return trich_palette_defs[id].family;
  }
  return "";
}

int host_theme_family_base_id(const char *family) {
  int id;

  if (!family)
    return -1;
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const TrichPaletteDef *def = &trich_palette_defs[id];

    if (strcmp(def->mode, "dark") == 0 && strcmp(def->family, family) == 0)
      return id;
  }
  return -1;
}

int host_theme_family_valid(const char *family) {
  return host_theme_family_base_id(family) >= 0;
}

static int host_theme_resolve_name(const char *name) {
  int id;

  if (!name || !name[0])
    return -1;
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const TrichPaletteDef *def = &trich_palette_defs[id];

    if (def->canonical_id && strcmp(name, def->canonical_id) == 0)
      return id;
  }
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const TrichPaletteDef *def = &trich_palette_defs[id];

    if (def->legacy_theme && strcmp(name, def->legacy_theme) == 0)
      return id;
  }
  /* Also accept generic <family>-<mode> aliases (e.g. catppuccin-dark,
   * tokyo-light, kanagawa-dark) alongside canonical flavor names. */
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const TrichPaletteDef *def = &trich_palette_defs[id];
    char alias[96];

    snprintf(alias, sizeof(alias), "%s-%s", def->family, def->mode);
    if (strcmp(name, alias) == 0)
      return id;
  }
  return -1;
}

int host_theme_name_valid(const char *name) {
  return host_theme_resolve_name(name) >= 0;
}

static int host_theme_set_id(Host *h, int id, const char *source) {
  const TrichPaletteDef *def;

  if (!h || id < 0 || id >= TRICH_PALETTE_COUNT)
    return 0;
  h->palette_id = id;
  def = &trich_palette_defs[id];
  if (def->legacy_theme)
    printf("info host_theme theme=%s source=%s\n", host_theme_name(h),
           source ? source : "");
  else
    printf("info host_theme theme=%s source=%s palette=%s mode=%s\n",
           host_theme_name(h), source ? source : "", def->family, def->mode);
  fflush(stdout);
  h->canvas_valid = 0;
  h->redraw_partial_ok = 0;
  h->redraw_needed = 1;
  if (h->mapped && h->opt.window_state_file)
    host_write_window_state(h);
  return 1;
}

int host_theme_apply(Host *h, const char *theme, const char *source) {
  int cur;
  int id;

  if (!h || !theme)
    return 0;
  cur = host_theme_palette_id(h);
  if (strcmp(theme, "toggle") == 0) {
    id = ((cur / 2) * 2) + ((cur % 2) ? 0 : 1);
  }
  else if (strcmp(theme, "next") == 0 || strcmp(theme, "cycle") == 0) {
    id = (cur + 1) % TRICH_PALETTE_COUNT;
  }
  else if (strcmp(theme, "previous") == 0 || strcmp(theme, "prev") == 0) {
    id = (cur + TRICH_PALETTE_COUNT - 1) % TRICH_PALETTE_COUNT;
  }
  else {
    int base = host_theme_family_base_id(theme);

    if (base >= 0)
      id = base + (cur % 2);
    else {
      id = host_theme_resolve_name(theme);
      if (id < 0)
        return 0;
    }
  }
  return host_theme_set_id(h, id, source);
}

int host_theme_apply_mode(Host *h, int light, const char *source) {
  int cur;

  if (!h)
    return 0;
  cur = host_theme_palette_id(h);
  return host_theme_set_id(h, (cur / 2) * 2 + (light ? 1 : 0), source);
}

int host_theme_apply_family_mode(Host *h, const char *family,
                                 const char *mode, const char *source) {
  int fav;
  int light;

  if (!h || !family || !mode)
    return 0;
  fav = host_theme_family_base_id(family);
  if (fav < 0)
    return 0;
  if (strcmp(mode, "dark") == 0)
    light = 0;
  else if (strcmp(mode, "light") == 0)
    light = 1;
  else
    return 0;
  return host_theme_set_id(h, fav + light, source);
}


static HostColor syntax_class_color(const Host *h, int cls) {
  const HostPalette *pal = host_palette(h);

  if (cls <= SYN_PLAIN || cls >= SYN_CLASS_COUNT)
    return pal->text_primary;
  return pal->syntax[cls];
}

HostColor host_markdown_syntax_color(const Host *h, int cls) {
  return syntax_class_color(h, cls);
}


/* Tree-sitter class palette consumes the selected host palette family/mode
 * through the bridge API (same shared registry as UI/lexical colors); class
 * spans stay theme-independent and recolor on switch without reparsing. */
static const trich_host_palette *host_ts_palette(const Host *h) {
  return trich_host_palette_get_id(
      (trich_host_palette_id)host_theme_palette_id(h));
}


static HostColor host_ts_class_color(const Host *h, int cls) {
  const trich_host_palette *pal = host_ts_palette(h);
  const HostPalette *hp = host_palette(h);

  if (!pal || cls < 0 || cls >= TRICH_SYNTAX_CLASS_COUNT)
    return hp->text_primary;
  return (HostColor){ pal->classes[cls].r, pal->classes[cls].g,
                      pal->classes[cls].b };
}


/* Fill one row span with a 32-bit pixel. The old scalar per-pixel loop took
 * ~6-17 ms for a full 3840x2110 frame at scale 2; full background fill
 * dominated the whole render budget. x86 `rep stosl` uses the CPU fast-string
 * path (~2x faster than a scalar/wide C loop here); other targets fall back
 * to the scalar loop. */
static void fill_row32(uint32_t *row, int x0, int x1, uint32_t px) {
  int x = x0;

  if (x >= x1)
    return;
#if defined(__i386__) || defined(__x86_64__)
  {
    uint32_t *d = row + x0;
    size_t n = (size_t)(x1 - x0);

    __asm__ volatile("rep stosl"
                     : "+D"(d), "+c"(n)
                     : "a"(px)
                     : "memory");
  }
#else
  for (; x < x1; x++)
    row[x] = px;
#endif
}


#if defined(__SSE2__)
/* Streaming fill for very large clears (full 3840x2110 frame = 32 MB): avoids
 * the read-for-ownership traffic of normal stores (~2x faster than C/rep
 * stores here). Small fills stay in cache with fill_row32. Caller must issue
 * one _mm_sfence() after all streaming rows complete. */
static void fill_row32_nt(uint32_t *row, int x0, int x1, uint32_t px) {
  __m128i v = _mm_set1_epi32((int)px);
  int x = x0;

  while (x < x1 && (((uintptr_t)(row + x)) & 15u) != 0)
    row[x++] = px;
  while (x + 16 <= x1) {
    _mm_stream_si128((__m128i *)(row + x), v);
    _mm_stream_si128((__m128i *)(row + x + 4), v);
    _mm_stream_si128((__m128i *)(row + x + 8), v);
    _mm_stream_si128((__m128i *)(row + x + 12), v);
    x += 16;
  }
  while (x + 4 <= x1) {
    _mm_stream_si128((__m128i *)(row + x), v);
    x += 4;
  }
  while (x < x1)
    row[x++] = px;
}
#endif


static void fill_pixels32(ShmBuffer *b, int x0, int y0, int x1, int y1,
                          unsigned char bb, unsigned char gg,
                          unsigned char rr) {
  uint32_t px;
  unsigned char *p = (unsigned char *)&px;
  int X0 = x0 < 0 ? 0 : x0;
  int Y0 = y0 < 0 ? 0 : y0;
  int X1 = x1 > b->w ? b->w : x1;
  int Y1 = y1 > b->h ? b->h : y1;
  int y;
  int bi;

  p[0] = bb;
  p[1] = gg;
  p[2] = rr;
  p[3] = 0xff;
  if (X1 <= X0 || Y1 <= Y0)
    return;
  {
    size_t bytes = (size_t)(X1 - X0) * (size_t)(Y1 - Y0) * sizeof(uint32_t);
    int use_nt = 0;

#if defined(__SSE2__)
    use_nt = bytes >= (4u << 20);
#endif
    if (b->clip_active) {
      for (bi = 0; bi < b->n_clip; bi++) {
        int a = Y0 > b->clip_y0[bi] ? Y0 : b->clip_y0[bi];
        int z = Y1 < b->clip_y1[bi] ? Y1 : b->clip_y1[bi];

        for (y = a; y < z; y++) {
          uint32_t *row = (uint32_t *)(b->data + (size_t)y * b->stride);

#if defined(__SSE2__)
          if (use_nt)
            fill_row32_nt(row, X0, X1, px);
          else
#endif
            fill_row32(row, X0, X1, px);
        }
      }
#if defined(__SSE2__)
      if (use_nt)
        _mm_sfence();
#endif
      return;
    }
    for (y = Y0; y < Y1; y++) {
      uint32_t *row = (uint32_t *)(b->data + (size_t)y * b->stride);

#if defined(__SSE2__)
      if (use_nt)
        fill_row32_nt(row, X0, X1, px);
      else
#endif
        fill_row32(row, X0, X1, px);
    }
#if defined(__SSE2__)
    if (use_nt)
      _mm_sfence();
#endif
  }
}


void buf_fill_color(ShmBuffer *b, int x0, int y0, int x1, int y1,
                           HostColor c) {
  if (b && b->host)
    host_visual_note_fill(b->host, b, x0, y0, x1, y1);
  fill_pixels32(b, x0, y0, x1, y1, c.b, c.g, c.r);
}


/* Todo 137 editor ruler guide: resolve effective ruler.enabled / ruler.col
 * from the window's Options items (loaded from the merged profile config),
 * with window-only per-buffer override for `buffer enable ruler`. Invalid or
 * missing values fall back to Bred defaults (enabled=true, col=100); a
 * non-positive column hides the guide. */
void host_ruler_options_resolve(const Host *h, const char *buffer_key,
                                HostRulerOptions *out) {
  int enabled = 1;
  int col = 100;
  int i;

  if (!out)
    return;
  if (h) {
    for (i = 0; i < h->options.count; i++) {
      const HostOption *o = &h->options.items[i];

      if (o->sensitive || !o->value)
        continue;
      if (strcmp(o->name, "ruler.enabled") == 0 &&
          o->value->kind == PJ_BOOL)
        enabled = o->value->boolean ? 1 : 0;
      else if (strcmp(o->name, "ruler.col") == 0 &&
               o->value->kind == PJ_NUM && isfinite(o->value->num) &&
               floor(o->value->num) == o->value->num) {
        double d = o->value->num;

        if (d <= 0.0)
          col = d < 0.0 ? -1 : 0;
        else if (d > 1000000.0)
          col = 1000000;
        else
          col = (int)d;
      }
    }
    if (buffer_key && buffer_key[0]) {
      for (i = 0; i < h->ruler_override_count &&
                  i < HOST_RULER_OVERRIDE_MAX; i++) {
        if (strcmp(h->ruler_overrides[i].key, buffer_key) == 0) {
          enabled = h->ruler_overrides[i].enabled ? 1 : 0;
          break;
        }
      }
    }
  }
  out->enabled = enabled;
  out->col = col;
}


/* Pure ruler geometry helper (unit-testable): the guide sits at document
 * cell ruler.col, shifted by horizontal scroll, measured from the pane text
 * origin in cell_w pixels, clipped to the pane text columns and vertical
 * body rect. Hidden when disabled, col <= 0, scrolled off-left, or beyond
 * the visible text width; line thickness is one logical pixel (scale aware). */
int host_ruler_geometry(const HostRulerOptions *opt, int scroll_x,
                        int pane_cols, int text_x0, int text_x1,
                        double cell_w, int scale, int y0, int y1,
                        HostRulerGeom *out) {
  int cell;
  int x;
  int width;

  if (out)
    memset(out, 0, sizeof(*out));
  if (!opt || !out || !opt->enabled || opt->col <= 0 || pane_cols <= 0 ||
      cell_w <= 0.0 || y1 <= y0 || text_x1 <= text_x0 || scroll_x < 0)
    return 0;
  if (opt->col < scroll_x)
    return 0;
  cell = opt->col - scroll_x;
  if (cell < 0 || cell >= pane_cols)
    return 0;
  x = text_x0 + (int)llround((double)cell * cell_w);
  width = scale > 0 ? scale : 1;
  if (x < text_x0 || x >= text_x1)
    return 0;
  if (x + width > text_x1)
    width = text_x1 - x;
  if (width < 1)
    return 0;
  out->visible = 1;
  out->enabled = opt->enabled;
  out->col = opt->col;
  out->scroll_x = scroll_x;
  out->cell = cell;
  out->x = x;
  out->width = width;
  out->y0 = y0;
  out->y1 = y1;
  return 1;
}


void host_draw_ruler(Host *h, ShmBuffer *b, const HostRulerGeom *g) {
  const HostPalette *pal;

  if (!h || !b || !g || !g->visible || g->width <= 0 || g->y1 <= g->y0)
    return;
  pal = host_palette(h);
  buf_fill_color(b, g->x, g->y0, g->x + g->width, g->y1, pal->gutter_border);
}


static int host_sb_clamp(int v, int lo, int hi) {
  if (v < lo)
    return lo;
  if (v > hi)
    return hi;
  return v;
}


int host_sb_v_geom(int s, int x0, int y0, int x1, int y1, int total,
                          int visible, int pos, int horizontal_allow,
                          int max_scroll, HostScrollbarGeom *g) {
  int bw;
  int btn;
  int min_btn;
  long long len;
  int min_thumb;

  (void)horizontal_allow;
  (void)max_scroll;
  memset(g, 0, sizeof(*g));
  if (s < 1)
    s = 1;
  if (!total || total <= visible || visible <= 0)
    return 0;
  bw = SCROLLBAR_W_LOGICAL * s;
  btn = SCROLLBAR_BTN_LOGICAL * s;
  min_btn = (2 * SCROLLBAR_ARROW_DOUBLE_LOGICAL +
             SCROLLBAR_ARROW_GAP_LOGICAL) * s;
  if (x1 - x0 < bw * 2 || y1 - y0 < 4 * min_btn + s)
    return 0;
  /* Short panes (e.g. tiny 120x100 windows) shrink the arrow buttons just
   * enough to keep a visible track instead of hiding the scrollbar. */
  if (4 * btn + s > y1 - y0)
    btn = (y1 - y0 - s) / 4;
  g->present = 1;
  g->is_h = 0;
  g->x0 = x1 - bw;
  g->x1 = x1;
  g->y0 = y0;
  g->y1 = y1;
  g->btn = btn;
  g->track_x0 = g->x0;
  g->track_x1 = g->x1;
  g->track_y0 = y0 + 2 * btn;
  g->track_y1 = y1 - 2 * btn;
  g->track_len = g->track_y1 - g->track_y0;
  if (g->track_len <= 0) {
    g->present = 0;
    return 0;
  }
  g->total = total;
  g->visible = visible;
  g->max_scroll = total - visible;
  g->pos = host_sb_clamp(pos, 0, g->max_scroll);
  len = (long long)g->track_len * visible / total;
  min_thumb = SCROLLBAR_MIN_THUMB_LOGICAL * s;
  if (len < min_thumb)
    len = min_thumb;
  if (len > g->track_len)
    len = g->track_len;
  g->thumb_len = (int)len;
  if (g->max_scroll > 0 && g->track_len > g->thumb_len)
    g->thumb_pos = g->track_y0 +
                   (int)(((long long)g->pos *
                          (g->track_len - g->thumb_len)) /
                         g->max_scroll);
  else
    g->thumb_pos = g->track_y0;
  return 1;
}


int host_sb_h_geom(int s, int x0, int y0, int x1, int y1,
                          int max_scroll, int visible, int pos,
                          HostScrollbarGeom *g) {
  int bh;
  int total;
  long long len;
  int min_thumb;

  memset(g, 0, sizeof(*g));
  if (s < 1)
    s = 1;
  if (max_scroll <= 0 || visible <= 0)
    return 0;
  bh = SCROLLBAR_H_LOGICAL * s;
  if (x1 - x0 < 4 * bh + s || y1 - y0 < bh)
    return 0;
  g->present = 1;
  g->is_h = 1;
  g->x0 = x0;
  g->x1 = x1;
  g->y0 = y1 - bh;
  g->y1 = y1;
  g->btn = bh;
  g->track_x0 = x0 + 2 * bh;
  g->track_x1 = x1 - 2 * bh;
  g->track_y0 = g->y0;
  g->track_y1 = g->y1;
  g->track_len = g->track_x1 - g->track_x0;
  if (g->track_len <= 0) {
    g->present = 0;
    return 0;
  }
  g->visible = visible;
  g->max_scroll = max_scroll;
  total = visible + max_scroll;
  g->total = total;
  g->pos = host_sb_clamp(pos, 0, max_scroll);
  len = (long long)g->track_len * visible / total;
  min_thumb = SCROLLBAR_MIN_THUMB_LOGICAL * s;
  if (len < min_thumb)
    len = min_thumb;
  if (len > g->track_len)
    len = g->track_len;
  g->thumb_len = (int)len;
  if (g->track_len > g->thumb_len)
    g->thumb_pos = g->track_x0 +
                   (int)(((long long)g->pos *
                          (g->track_len - g->thumb_len)) /
                         max_scroll);
  else
    g->thumb_pos = g->track_x0;
  return 1;
}


static void host_draw_round_rect(ShmBuffer *b, int x0, int y0, int x1,
                                 int y1, HostColor c) {
  int w = x1 - x0;
  int h = y1 - y0;
  int r;
  int x;
  int y;

  if (w <= 0 || h <= 0)
    return;
  r = (w < h ? w : h) / 2;
  if (r <= 0) {
    buf_fill_color(b, x0, y0, x1, y1, c);
    return;
  }
  for (y = y0; y < y1; y++) {
    for (x = x0; x < x1; x++) {
      double px = (double)x + 0.5;
      double py = (double)y + 0.5;
      double dx = 0.0;
      double dy = 0.0;

      if (x < x0 + r)
        dx = (double)(x0 + r) - px;
      else if (x >= x1 - r)
        dx = px - (double)(x1 - r);
      if (y < y0 + r)
        dy = (double)(y0 + r) - py;
      else if (y >= y1 - r)
        dy = py - (double)(y1 - r);
      if (dx * dx + dy * dy <= (double)r * (double)r)
        buf_set_color(b, x, y, c);
    }
  }
}


static void host_draw_tri_up(ShmBuffer *b, int cx, int top, int half,
                             int h, HostColor c) {
  int r;
  int x;

  if (h <= 0 || half <= 0)
    return;
  for (r = 0; r < h; r++) {
    int hw = (int)(((long long)(r + 1) * half) / h);

    for (x = cx - hw; x <= cx + hw; x++)
      buf_set_color(b, x, top + r, c);
  }
}


static void host_draw_tri_down(ShmBuffer *b, int cx, int top, int half,
                               int h, HostColor c) {
  int r;
  int x;

  if (h <= 0 || half <= 0)
    return;
  for (r = 0; r < h; r++) {
    int hw = (int)(((long long)(h - r) * half) / h);

    for (x = cx - hw; x <= cx + hw; x++)
      buf_set_color(b, x, top + r, c);
  }
}


static void host_draw_tri_left(ShmBuffer *b, int cy, int left, int half,
                               int len, HostColor c) {
  int r;
  int y;

  if (len <= 0 || half <= 0)
    return;
  for (r = 0; r < len; r++) {
    int hh = (int)(((long long)(r + 1) * half) / len);

    for (y = cy - hh; y <= cy + hh; y++)
      buf_set_color(b, left + r, y, c);
  }
}


static void host_draw_tri_right(ShmBuffer *b, int cy, int left, int half,
                                int len, HostColor c) {
  int r;
  int y;

  if (len <= 0 || half <= 0)
    return;
  for (r = 0; r < len; r++) {
    int hh = (int)(((long long)(len - r) * half) / len);

    for (y = cy - hh; y <= cy + hh; y++)
      buf_set_color(b, left + r, y, c);
  }
}


static int host_sb_drag_matches(const Host *h, int target,
                                const char *pane) {
  if (!h || h->sb_drag_axis == 0 || h->sb_drag_target != target)
    return 0;
  if (target == HOST_SB_TARGET_SERVICE_PANE ||
      target == HOST_SB_TARGET_BUILTIN)
    return strcmp(h->sb_drag_pane, pane ? pane : "") == 0;
  return 1;
}


int host_sb_h_visible(const Host *h, const HostScrollbarGeom *g,
                             int target, const char *pane) {
  int s;
  int bx;
  int by;

  if (!h || !g || !g->present)
    return 0;
  if (host_sb_drag_matches(h, target, pane))
    return 1;
  if (!h->pointer_in)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  return bx >= g->x0 && bx < g->x1 && by >= g->y0 && by < g->y1;
}


static int host_sb_pointer_in_rect(const Host *h, int x0, int y0, int x1,
                                   int y1) {
  int s;
  int bx;
  int by;

  if (!h || !h->pointer_in)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  return bx >= x0 && bx < x1 && by >= y0 && by < y1;
}


void host_draw_scrollbar(Host *h, ShmBuffer *b,
                                const HostScrollbarGeom *g, int target,
                                const char *pane) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int cx;
  int cy;

  if (!g || !g->present)
    return;
  if (g->is_h && !host_sb_h_visible(h, g, target, pane))
    return;
  if (!g->is_h) {
    int hovered = 0;
    int btn_y;

    buf_fill_color(b, g->x0, g->y0, g->x1, g->y1, pal->status_bg);
    cy = (g->y0 + g->y1) / 2;
    cx = (g->x0 + g->x1) / 2;
    /* Hover background for the four arrow buttons (Trich uses --clr-bg). */
    for (int i = 0; i < 4; i++) {
      int y0 = i < 2 ? g->y0 + i * g->btn : g->y1 - (4 - i) * g->btn;
      int y1 = y0 + g->btn;

      if (host_sb_pointer_in_rect(h, g->x0, y0, g->x1, y1))
        hovered = 1;
    }
    int ah = SCROLLBAR_ARROW_HALF_LOGICAL * s;
    int dh = SCROLLBAR_ARROW_DOUBLE_LOGICAL * s;
    int sh = SCROLLBAR_ARROW_SINGLE_LOGICAL * s;
    int gap = SCROLLBAR_ARROW_GAP_LOGICAL * s;
    int doff = (g->btn - (2 * dh + gap)) / 2;
    int soff = (g->btn - sh) / 2;
    int bot_lo = g->btn - doff - dh;
    int bot_hi = g->btn - doff - 2 * dh - gap;

    (void)hovered;
    /* top double-up */
    btn_y = g->y0;
    if (host_sb_pointer_in_rect(h, g->x0, btn_y, g->x1, btn_y + g->btn))
      buf_fill_color(b, g->x0, btn_y, g->x1, btn_y + g->btn,
                     pal->background);
    host_draw_tri_up(b, cx, btn_y + doff, ah, dh, pal->text_dim);
    host_draw_tri_up(b, cx, btn_y + doff + dh + gap, ah, dh, pal->text_dim);
    /* single up */
    btn_y = g->y0 + g->btn;
    if (host_sb_pointer_in_rect(h, g->x0, btn_y, g->x1, btn_y + g->btn))
      buf_fill_color(b, g->x0, btn_y, g->x1, btn_y + g->btn,
                     pal->background);
    host_draw_tri_up(b, cx, btn_y + soff, ah, sh, pal->text_dim);
    /* single down */
    btn_y = g->y1 - 2 * g->btn;
    if (host_sb_pointer_in_rect(h, g->x0, btn_y, g->x1, btn_y + g->btn))
      buf_fill_color(b, g->x0, btn_y, g->x1, btn_y + g->btn,
                     pal->background);
    host_draw_tri_down(b, cx, btn_y + soff, ah, sh, pal->text_dim);
    /* bottom double-down */
    btn_y = g->y1 - g->btn;
    if (host_sb_pointer_in_rect(h, g->x0, btn_y, g->x1, btn_y + g->btn))
      buf_fill_color(b, g->x0, btn_y, g->x1, btn_y + g->btn,
                     pal->background);
    host_draw_tri_down(b, cx, btn_y + bot_hi, ah, dh, pal->text_dim);
    host_draw_tri_down(b, cx, btn_y + bot_lo, ah, dh, pal->text_dim);
    /* thumb pill: 3px fill border around the scroll colour */
    host_draw_round_rect(b, g->x0 + 3 * s, g->thumb_pos + 3 * s,
                         g->x1 - 3 * s, g->thumb_pos + g->thumb_len - 3 * s,
                         pal->text_dim);
    return;
  }
  {
    int ah = SCROLLBAR_ARROW_HALF_LOGICAL * s;
    int dl = SCROLLBAR_ARROW_DOUBLE_LOGICAL * s;
    int sl = SCROLLBAR_ARROW_SINGLE_LOGICAL * s;
    int gap = SCROLLBAR_ARROW_GAP_LOGICAL * s;
    int doff = (g->btn - (2 * dl + gap)) / 2;
    int soff = (g->btn - sl) / 2;
    int right_lo = g->btn - doff - dl;
    int right_hi = g->btn - doff - 2 * dl - gap;

    /* Horizontal overlay bar: transparent strip, visible only on hover/drag. */
    cy = (g->y0 + g->y1) / 2;
    /* left double */
    cx = g->x0;
    host_draw_tri_left(b, cy, cx + doff, ah, dl, pal->text_dim);
    host_draw_tri_left(b, cy, cx + doff + dl + gap, ah, dl, pal->text_dim);
    /* single left */
    cx = g->x0 + g->btn;
    host_draw_tri_left(b, cy, cx + soff, ah, sl, pal->text_dim);
    /* single right */
    cx = g->x1 - 2 * g->btn;
    host_draw_tri_right(b, cy, cx + soff, ah, sl, pal->text_dim);
    /* right double */
    cx = g->x1 - g->btn;
    host_draw_tri_right(b, cy, cx + right_hi, ah, dl, pal->text_dim);
    host_draw_tri_right(b, cy, cx + right_lo, ah, dl, pal->text_dim);
  }
  /* thumb: 2px top/bottom inset, rounded pill */
  host_draw_round_rect(b, g->thumb_pos, g->y0 + 2 * s,
                       g->thumb_pos + g->thumb_len, g->y1 - 2 * s,
                       pal->text_dim);
}


static void reset_ink_stats(Host *h, ShmBuffer *b) {
  h->ink_pixels = 0;
  h->ink_min_x = b->w;
  h->ink_min_y = b->h;
  h->ink_max_x = -1;
  h->ink_max_y = -1;
  h->buffer_ink_pixels = 0;
  h->buffer_ink_min_x = b->w;
  h->buffer_ink_min_y = b->h;
  h->buffer_ink_max_x = -1;
  h->buffer_ink_max_y = -1;
}


/* Pure host display-cell width helper: deterministic Unicode cell widths
 * (tabs at 8-column stops, combining/format marks 0 cells, East Asian
 * Wide/Fullwidth and common emoji 2 cells, invalid bytes/lead steps 1 cell).
 * ASCII printable/control bytes keep the pre-existing one-cell behavior. */
static int host_cp_is_zero_width(uint32_t cp) {
  if (cp == 0x00ad || cp == 0x061c || cp == 0x180e || cp == 0x2060 ||
      cp == 0xfeff)
    return 1;
  if (cp >= 0x0300 && cp <= 0x036f)
    return 1;
  if (cp >= 0x0483 && cp <= 0x0489)
    return 1;
  if (cp >= 0x0591 && cp <= 0x05bd)
    return 1;
  if (cp == 0x05bf || cp == 0x05c1 || cp == 0x05c2 || cp == 0x05c4 ||
      cp == 0x05c5 || cp == 0x05c7)
    return 1;
  if (cp >= 0x0610 && cp <= 0x061a)
    return 1;
  if ((cp >= 0x064b && cp <= 0x065f) || cp == 0x0670)
    return 1;
  if (cp >= 0x06d6 && cp <= 0x06dc)
    return 1;
  if (cp >= 0x06df && cp <= 0x06e4)
    return 1;
  if (cp == 0x06e7 || cp == 0x06e8)
    return 1;
  if (cp >= 0x06ea && cp <= 0x06ed)
    return 1;
  if (cp == 0x0711)
    return 1;
  if (cp >= 0x0730 && cp <= 0x074a)
    return 1;
  if (cp >= 0x07a6 && cp <= 0x07b0)
    return 1;
  if (cp >= 0x07eb && cp <= 0x07f3)
    return 1;
  if (cp == 0x0903 || cp == 0x093b || cp == 0x093e || cp == 0x093f ||
      cp == 0x0940 || cp == 0x0949 || cp == 0x094a || cp == 0x094b ||
      cp == 0x094c || cp == 0x094e || cp == 0x094f || cp == 0x0982 ||
      cp == 0x0983)
    return 1;
  if (cp >= 0x1ab0 && cp <= 0x1aff)
    return 1;
  if (cp >= 0x1dc0 && cp <= 0x1dff)
    return 1;
  if (cp >= 0x200b && cp <= 0x200f)
    return 1;
  if (cp >= 0x202a && cp <= 0x202e)
    return 1;
  if (cp >= 0x2060 && cp <= 0x2064)
    return 1;
  if (cp >= 0x2066 && cp <= 0x206f)
    return 1;
  if (cp >= 0x20d0 && cp <= 0x20ff)
    return 1;
  if (cp >= 0x3099 && cp <= 0x309a)
    return 1;
  if (cp >= 0xfe00 && cp <= 0x0fe0f)
    return 1;
  if (cp >= 0xfe20 && cp <= 0xfe2f)
    return 1;
  if (cp >= 0xe0000 && cp <= 0xe007f)
    return 1;
  if (cp >= 0xe0100 && cp <= 0xe01ef)
    return 1;
  return 0;
}


static int host_cp_is_wide(uint32_t cp) {
  if (cp < 0x1100)
    return 0;
  if (cp <= 0x115f)
    return 1;
  if (cp == 0x2329 || cp == 0x232a)
    return 1;
  if (cp >= 0x2600 && cp <= 0x27bf)
    return 1;
  if (cp >= 0x2e80 && cp <= 0x303e)
    return 1;
  if (cp >= 0x3040 && cp <= 0x30ff)
    return 1;
  if (cp >= 0x3100 && cp <= 0x312f)
    return 1;
  if (cp >= 0x3130 && cp <= 0x318f)
    return 1;
  if (cp >= 0x3190 && cp <= 0x4dbf)
    return 1;
  if (cp >= 0x4e00 && cp <= 0xa4cf)
    return 1;
  if (cp >= 0xa960 && cp <= 0xa97c)
    return 1;
  if (cp >= 0xac00 && cp <= 0xd7a3)
    return 1;
  if (cp >= 0xf900 && cp <= 0xfaff)
    return 1;
  if (cp >= 0xfe10 && cp <= 0xfe19)
    return 1;
  if (cp >= 0xfe30 && cp <= 0xfe6f)
    return 1;
  if (cp >= 0xff01 && cp <= 0xff60)
    return 1;
  if (cp >= 0xffe0 && cp <= 0xffe6)
    return 1;
  if (cp >= 0x1b000 && cp <= 0x1b16f)
    return 1;
  if (cp >= 0x1f000 && cp <= 0x1faff)
    return 1;
  if (cp >= 0x1fc00 && cp <= 0x1fffd)
    return 1;
  if (cp >= 0x20000 && cp <= 0x3fffd)
    return 1;
  return 0;
}


int host_cp_display_width(uint32_t cp, int valid) {
  if (!valid)
    return 1;
  if (cp < 0x20 || cp == 0x7f)
    return 1;
  if (cp < 0x80)
    return 1;
  if (host_cp_is_zero_width(cp))
    return 0;
  if (host_cp_is_wide(cp))
    return 2;
  return 1;
}


/* Decode one strict UTF-8 scalar; invalid lead/continuation/truncated bytes
 * consume one byte and return valid=0 so every invalid byte is one cell. */
size_t host_utf8_decode(const char *s, size_t len, size_t pos,
                               uint32_t *cp_out, int *valid_out) {
  unsigned char c;
  int need;
  uint32_t cp;
  int k;

  if (cp_out)
    *cp_out = 0;
  if (valid_out)
    *valid_out = 0;
  if (!s || pos >= len)
    return 0;
  c = (unsigned char)s[pos];
  if (c < 0x80) {
    if (cp_out)
      *cp_out = c;
    if (valid_out)
      *valid_out = 1;
    return 1;
  }
  if (c >= 0xc2 && c <= 0xdf) {
    need = 1;
    cp = c & 0x1f;
  }
  else if (c >= 0xe0 && c <= 0xef) {
    need = 2;
    cp = c & 0x0f;
  }
  else if (c >= 0xf0 && c <= 0xf4) {
    need = 3;
    cp = c & 0x07;
  }
  else
    return 1;
  if (pos + (size_t)need >= len)
    return 1;
  for (k = 1; k <= need; k++) {
    unsigned char b = (unsigned char)s[pos + (size_t)k];

    if ((b & 0xc0) != 0x80)
      return 1;
    cp = (cp << 6) | (b & 0x3f);
  }
  if ((need == 2 && cp < 0x800) || (need == 3 && cp < 0x10000) ||
      cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff))
    return 1;
  if (cp_out)
    *cp_out = cp;
  if (valid_out)
    *valid_out = 1;
  return (size_t)need + 1;
}


int display_width_segment(const char *s, size_t len, int *out_adjust) {
  size_t pos = 0;
  int col = 0;
  int adjust = 0;

  while (pos < len) {
    unsigned char c = (unsigned char)s[pos];

    if (c == '\t') {
      col += TAB_WIDTH - (col % TAB_WIDTH);
      pos++;
      adjust = 1;
      continue;
    }
    if (c < 0x20 || c == 0x7f) {
      col++;
      pos++;
      continue;
    }
    {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(s, len, pos, &cp, &valid);
      int w = host_cp_display_width(cp, valid);

      if (valid && w != 1)
        adjust = 1;
      col += w;
      pos += step;
    }
  }
  if (out_adjust)
    *out_adjust = adjust;
  return col;
}


/* Blend one antialiased fallback-glyph pixel with the same clipping and ink
 * accounting as normal FreeType glyphs. */
int host_box_drawing_arms(uint32_t cp, unsigned int *arms) {
  unsigned int a;

  switch (cp) {
    case 0x2500: a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT; break;
    case 0x2502: a = HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN; break;
    case 0x250c: a = HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_DOWN; break;
    case 0x2510: a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_DOWN; break;
    case 0x2514: a = HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP; break;
    case 0x2518: a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_UP; break;
    case 0x251c:
      a = HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN;
      break;
    case 0x2524:
      a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN;
      break;
    case 0x252c:
      a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_DOWN;
      break;
    case 0x2534:
      a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP;
      break;
    case 0x253c:
      a = HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP |
          HOST_BOX_ARM_DOWN;
      break;
    default:
      return 0;
  }
  if (arms)
    *arms = a;
  return 1;
}

static void host_blend_glyph_pixel(Host *h, ShmBuffer *b, int px, int py,
                                   unsigned char cover, HostColor color,
                                   int clip_x0, int clip_y0, int clip_x1,
                                   int clip_y1, int is_buffer) {
  if (cover == 0 || px < clip_x0 || py < clip_y0 || px >= clip_x1 ||
      py >= clip_y1)
    return;
  buf_blend(b, px, py, cover, color.b, color.g, color.r);
  host_note_ink(h, b, px, py, is_buffer);
}

/* Draw a table/quote box-drawing character as crisp cell-aligned rectangles.
 * Font glyphs for box drawing have antialiased edge columns and a shorter ink
 * height than padded line-height rows, so adjacent glyphs leave faint seams
 * between cells and gaps between stacked rows. Synthetic strokes share exact
 * rounded cell boundaries and span the full row band (baseline-ascent to
 * +line_h), staying continuous at every scale/line height. */
static void host_draw_box_char(Host *h, ShmBuffer *b, uint32_t cp,
                               unsigned int arms, double pen_start,
                               double pen_end, double baseline, HostColor color,
                               int clip_x0, int clip_y0, int clip_x1,
                               int clip_y1, int is_buffer) {
  int x0 = (int)llround(pen_start);
  int x1 = (int)llround(pen_end);
  int row_top;
  int row_bot;
  int px;
  int thick;
  int cx;
  int cy;
  int hx0, hx1, vy0, vy1;
  int x, y;

  (void)cp;
  if (x1 <= x0)
    x1 = x0 + (int)llround(h->cell_w);
  if (x1 <= x0)
    x1 = x0 + 1;
  row_top = (int)floor(baseline) - (int)llround(h->ascent_px);
  row_bot = row_top + (int)llround(h->line_h);
  if (row_bot <= row_top)
    row_bot = row_top + 1;
  px = h->opt.size_px * (h->scale > 0 ? h->scale : 1);
  thick = (px + 8) / 16;
  if (thick < 1)
    thick = 1;
  if (thick > x1 - x0)
    thick = x1 - x0;
  if (thick > row_bot - row_top)
    thick = row_bot - row_top;
  cx = x0 + ((x1 - x0) - thick) / 2;
  cy = row_top + ((row_bot - row_top) - thick) / 2;

  hx0 = x0;
  hx1 = x1;
  if ((arms & (HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT)) ==
      HOST_BOX_ARM_LEFT)
    hx1 = cx + thick;
  else if ((arms & (HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT)) ==
           HOST_BOX_ARM_RIGHT)
    hx0 = cx;

  vy0 = row_top;
  vy1 = row_bot;
  if ((arms & (HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN)) ==
      HOST_BOX_ARM_UP)
    vy1 = cy + thick;
  else if ((arms & (HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN)) ==
           HOST_BOX_ARM_DOWN)
    vy0 = cy;

  if (arms & (HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT)) {
    for (y = cy; y < cy + thick; y++)
      for (x = hx0; x < hx1; x++)
        if (x >= 0 && y >= 0 && x < b->w && y < b->h)
          host_blend_glyph_pixel(h, b, x, y, 255, color, clip_x0, clip_y0,
                                 clip_x1, clip_y1, is_buffer);
  }
  if (arms & (HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN)) {
    for (y = vy0; y < vy1; y++)
      for (x = cx; x < cx + thick; x++)
        if (x >= 0 && y >= 0 && x < b->w && y < b->h)
          host_blend_glyph_pixel(h, b, x, y, 255, color, clip_x0, clip_y0,
                                 clip_x1, clip_y1, is_buffer);
  }
}


static double host_seg_dist2(double px, double py, double ax, double ay,
                             double bx, double by) {
  double vx = bx - ax;
  double vy = by - ay;
  double wx = px - ax;
  double wy = py - ay;
  double len2 = vx * vx + vy * vy;
  double t = len2 > 0.0 ? (wx * vx + wy * vy) / len2 : 0.0;
  double dx;
  double dy;

  if (t < 0.0)
    t = 0.0;
  else if (t > 1.0)
    t = 1.0;
  dx = px - (ax + t * vx);
  dy = py - (ay + t * vy);
  return dx * dx + dy * dy;
}


/* Minimal hosts (DejaVu Sans Mono only, no Katakana face) shape U+30C4 ツ to
 * .notdef. Draw a clean scalable ツ instead of the tofu box: two short
 * down-left strokes at the top plus a long curved down-left sweep, in the
 * wide (2-cell) glyph box with the foreground colour and normal clipping/ink
 * accounting. Coordinates below are normalised to that glyph box. */
static void host_draw_fallback_tsu(Host *h, ShmBuffer *b, double left_x,
                                   double baseline, double cell_w,
                                   double font_px, int dx, int clip_x0,
                                   int clip_y0, int clip_x1, int clip_y1,
                                   HostColor color, int is_buffer) {
  static const double segs[][4] = {
    { 0.29, 0.16, 0.17, 0.42 },
    { 0.61, 0.14, 0.48, 0.40 },
    { 0.83, 0.19, 0.80, 0.40 },
    { 0.80, 0.40, 0.72, 0.61 },
    { 0.72, 0.61, 0.57, 0.78 },
    { 0.57, 0.78, 0.35, 0.89 },
    { 0.35, 0.89, 0.24, 0.92 },
  };
  double x0;
  double x1;
  double y0;
  double y1;
  double bw;
  double bh;
  double radius;
  double cap;
  int ix0;
  int ix1;
  int iy0;
  int iy1;
  int x;
  int y;
  unsigned int si;

  if (!h || !b || cell_w <= 0.0 || font_px <= 0.0)
    return;
  x0 = left_x + 0.14 * cell_w + (double)dx;
  x1 = left_x + 1.86 * cell_w + (double)dx;
  y0 = baseline - 0.80 * font_px;
  y1 = baseline + 0.14 * font_px;
  bw = x1 - x0;
  bh = y1 - y0;
  radius = 0.060 * font_px;
  if (radius < 0.55)
    radius = 0.55;
  cap = radius + 0.5;
  ix0 = (int)floor(x0 - cap - 1.0);
  ix1 = (int)ceil(x1 + cap + 1.0);
  iy0 = (int)floor(y0 - cap - 1.0);
  iy1 = (int)ceil(y1 + cap + 1.0);
  if (ix0 < clip_x0)
    ix0 = clip_x0;
  if (iy0 < clip_y0)
    iy0 = clip_y0;
  if (ix1 > clip_x1)
    ix1 = clip_x1;
  if (iy1 > clip_y1)
    iy1 = clip_y1;
  for (y = iy0; y < iy1; y++) {
    for (x = ix0; x < ix1; x++) {
      double px = (double)x + 0.5;
      double py = (double)y + 0.5;
      double best = cap * cap;

      for (si = 0; si < sizeof(segs) / sizeof(segs[0]); si++) {
        double ax = x0 + segs[si][0] * bw;
        double ay = y0 + segs[si][1] * bh;
        double bx = x0 + segs[si][2] * bw;
        double by = y0 + segs[si][3] * bh;
        double d2 = host_seg_dist2(px, py, ax, ay, bx, by);

        if (d2 < best)
          best = d2;
      }
      {
        double dist = sqrt(best);
        double cover = cap - dist;
        unsigned char c;

        if (cover <= 0.0)
          continue;
        if (cover >= 1.0)
          c = 255;
        else
          c = (unsigned char)llround(cover * 255.0);
        host_blend_glyph_pixel(h, b, x, y, c, color, clip_x0, clip_y0,
                               clip_x1, clip_y1, is_buffer);
      }
    }
  }
}


/* Missing when HarfBuzz shaped .notdef or FreeType has no cmap entry for the
 * source codepoint at this cluster. Returns the decoded codepoint. */
static int host_glyph_missing(Host *h, FT_UInt glyph_id, const char *text,
                              size_t len, unsigned int cluster,
                              uint32_t *cp_out, int *valid_out) {
  uint32_t cp = 0;
  int valid = 0;

  if (cluster < len)
    host_utf8_decode(text, len, (size_t)cluster, &cp, &valid);
  if (cp_out)
    *cp_out = cp;
  if (valid_out)
    *valid_out = valid;
  if (glyph_id == 0)
    return 1;
  if (valid && h && h->face && FT_Get_Char_Index(h->face, cp) == 0)
    return 1;
  return 0;
}


static void host_note_tsu_fallback(Host *h) {
  if (h->glyph_fallback_logged)
    return;
  h->glyph_fallback_logged = 1;
  printf("info glyph_fallback cp=U+30C4 source=builtin_tsu\n");
  fflush(stdout);
}


/* Draw one missing codepoint from a lazily resolved fallback face: color
 * bitmap fonts (Noto Color Emoji) are fitted into the logical cell box and
 * blitted with their own premultiplied BGRA colors; monochrome symbol faces
 * (DejaVu Sans etc.) render as alpha masks tinted with the text color. */
static int host_draw_fallback_glyph(Host *h, ShmBuffer *b, uint32_t cp,
                                    double glyph_x, double baseline,
                                    double box_w, int px, int bold_dx,
                                    HostColor color, int clip_x0,
                                    int clip_y0, int clip_x1, int clip_y1,
                                    int is_buffer) {
  FT_Face face = NULL;
  FT_UInt gid = 0;
  int is_color = 0;
  int stamp;

  if (!host_fallback_resolve(h, cp, &face, &gid, &is_color))
    return 0;
  if (is_color) {
    int side = (int)llround(box_w);
    const HostGlyphEntry *ge;
    int x;
    int y;

    if (side < 1)
      side = 1;
    ge = host_glyph_get_color(h, face, gid, side);
    if (!ge)
      return 0;
    x = (int)llround(glyph_x + (box_w - (double)ge->width) * 0.5);
    y = (int)llround(baseline - (double)side * 0.875 +
                     ((double)side - (double)ge->height) * 0.5);
    host_blit_color_glyph(h, b, ge, x, y, clip_x0, clip_y0, clip_x1, clip_y1,
                          is_buffer);
    return 1;
  }
  {
    const HostGlyphEntry *ge = host_glyph_get_face(h, face, gid, px);

    if (!ge)
      return 0;
    for (stamp = 0; stamp <= (bold_dx ? 1 : 0); stamp++) {
      int x = (int)llround(glyph_x) + ge->left +
              (stamp && bold_dx ? bold_dx : 0);
      int y = (int)llround(baseline) - ge->top;

      host_blit_glyph(h, b, ge, x, y, clip_x0, clip_y0, clip_x1, clip_y1,
                      color, is_buffer);
    }
    return 1;
  }
}


/* Shape one expanded line once (same HB calls/order as the plain renderer),
 * then color each glyph/cluster by the span covering its mapped source byte.
 * cluster_map maps expanded byte offsets back to original source offsets. */
static void draw_text_run_ex(Host *h, ShmBuffer *b, const char *text,
                             size_t len, double pen_x, double baseline,
                             int clip_x0, int clip_y0, int clip_x1,
                             int clip_y1, HostColor text_color, int is_buffer,
                             const SyntaxSpan *spans, int n_spans,
                             const int *cluster_map, int ts_classes) {
  const hb_glyph_info_t *infos = NULL;
  const hb_glyph_position_t *positions = NULL;
  unsigned int count = 0;
  unsigned int i;
  int s = h->scale > 0 ? h->scale : 1;
  int base_px = h->opt.size_px * s;
  int spans_sorted = 1;
  int span_hint = 0;

  if (len == 0 || !h->hb_font || !h->hb_buf)
    return;
  if (spans && n_spans > 1 && cluster_map) {
    int k;

    for (k = 1; k < n_spans; k++) {
      if (spans[k].start < spans[k - 1].start ||
          spans[k].end < spans[k - 1].end) {
        spans_sorted = 0;
        break;
      }
    }
  }
  if (h->visual_collecting)
    host_visual_note_run(h, text, len, pen_x, baseline, 1.0, clip_x0,
                         clip_y0, clip_x1, clip_y1);
  if (b->clip_active &&
      host_clip_y_range_intersects(b, (int)floor(baseline) - base_px * 2,
                                  (int)ceil(baseline) + base_px * 2) == 0)
    return;
  if (!host_shape_get(h, text, len, &infos, &positions, &count))
    return;
  i = 0;
  while (i < count) {
    unsigned int cluster = infos[i].cluster;
    unsigned int j = i + 1;
    unsigned int cstart;
    unsigned int cend;
    double pen_before = pen_x;
    int logical_width;
    int adjust = 0;

    while (j < count && infos[j].cluster == cluster)
      j++;
    cstart = cluster;
    if (cstart >= len)
      cstart = len ? (unsigned int)(len - 1) : 0;
    cend = j < count ? infos[j].cluster : (unsigned int)len;
    if (cend <= cstart || cend > len)
      cend = (unsigned int)len;
    if (cend == cstart + 1 && (unsigned char)text[cstart] >= 0x20 &&
        (unsigned char)text[cstart] < 0x7f) {
      logical_width = 1;
      adjust = 0;
    }
    else
      logical_width =
          display_width_segment(text + cstart, (size_t)(cend - cstart),
                                &adjust);
    for (; i < j; i++) {
      FT_UInt glyph_id = (FT_UInt)infos[i].codepoint;
      HostColor glyph_color = text_color;
      double glyph_start_x = pen_x;
      double glyph_x = pen_x + (double)positions[i].x_offset * h->units_to_px;
      double glyph_y = baseline - (double)positions[i].y_offset * h->units_to_px;
      uint32_t cp = 0;
      int cp_valid = 0;
      int missing;
      int origin_x;
      int origin_y;

      pen_x += (double)positions[i].x_advance * h->units_to_px;
      if (infos[i].cluster < len &&
          (unsigned char)text[infos[i].cluster] < 0x80) {
        cp = (unsigned char)text[infos[i].cluster];
        cp_valid = 1;
        missing = glyph_id == 0;
      }
      else
        missing = host_glyph_missing(h, glyph_id, text, len, infos[i].cluster,
                                     &cp, &cp_valid);
      if (spans && n_spans > 0 && cluster_map) {
        unsigned int cl = infos[i].cluster;
        int src_off;

        if (cl >= len)
          cl = len ? (unsigned int)(len - 1) : 0;
        src_off = cluster_map[cl];
        if (spans_sorted) {
          while (span_hint < n_spans && spans[span_hint].end <= src_off)
            span_hint++;
          if (span_hint < n_spans && src_off >= spans[span_hint].start &&
              src_off < spans[span_hint].end)
            glyph_color = ts_classes
                              ? host_ts_class_color(h, spans[span_hint].cls)
                              : syntax_class_color(h, spans[span_hint].cls);
        }
        else {
          int k;

          for (k = 0; k < n_spans; k++) {
            if (src_off >= spans[k].start && src_off < spans[k].end) {
              glyph_color = ts_classes ? host_ts_class_color(h, spans[k].cls)
                                       : syntax_class_color(h, spans[k].cls);
              break;
            }
          }
        }
      }
      if (cp_valid) {
        unsigned int arms;

        if (host_box_drawing_arms(cp, &arms)) {
          host_draw_box_char(h, b, cp, arms, glyph_start_x, pen_x, baseline,
                             glyph_color, clip_x0, clip_y0, clip_x1, clip_y1,
                             is_buffer);
          continue;
        }
      }
      if (missing && cp_valid && cp == 0x30c4u) {
        host_note_tsu_fallback(h);
        host_draw_fallback_tsu(
            h, b, glyph_start_x + (double)positions[i].x_offset * h->units_to_px,
            baseline, h->cell_w,
            (double)(h->opt.size_px * (h->scale > 0 ? h->scale : 1)), 0, clip_x0,
            clip_y0, clip_x1, clip_y1, glyph_color, is_buffer);
        continue;
      }
      if (missing && cp_valid) {
        if (host_cp_display_width(cp, 1) == 0)
          continue;
        if (host_draw_fallback_glyph(
                h, b, cp, glyph_x, baseline,
                (double)(logical_width > 0 ? logical_width : 1) * h->cell_w,
                base_px, 0, glyph_color, clip_x0, clip_y0, clip_x1, clip_y1,
                is_buffer))
          continue;
      }
      {
        const HostGlyphEntry *ge = host_glyph_get(h, glyph_id, base_px);

        if (!ge)
          continue;
        origin_x = (int)llround(glyph_x) + ge->left;
        origin_y = (int)llround(glyph_y) - ge->top;
        host_blit_glyph(h, b, ge, origin_x, origin_y, clip_x0, clip_y0,
                        clip_x1, clip_y1, glyph_color, is_buffer);
      }
    }
    if (adjust)
      pen_x = pen_before + (double)logical_width * h->cell_w;
  }
}


void draw_text_run(Host *h, ShmBuffer *b, const char *text, size_t len,
                          double pen_x, double baseline, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1,
                          HostColor text_color, int is_buffer) {
  draw_text_run_ex(h, b, text, len, pen_x, baseline, clip_x0, clip_y0, clip_x1,
                   clip_y1, text_color, is_buffer, NULL, 0, NULL, 0);
}


/* Bred modeline text uses the regular cell text size (same rasterization and
 * advances as editable/prompt rows), keeping the vertical baseline centered
 * in the taller modeline strip while horizontal hit/truncation columns stay on
 * the normal cell grid. */
static void draw_text_run_modeline(Host *h, ShmBuffer *b, const char *text,
                                  size_t len, double pen_x, double baseline,
                                  int clip_x0, int clip_y0, int clip_x1,
                                  int clip_y1, HostColor text_color) {
  draw_text_run(h, b, text, len, pen_x, baseline, clip_x0, clip_y0, clip_x1,
                clip_y1, text_color, 0);
}


/* Draw text at a scale (larger overlays/prompts, or smaller Code message
 * metadata), optionally faux-bold by stamping each glyph with a small
 * horizontal offset. Shaping uses the normal face size/advances, then glyph
 * bitmaps are rasterized at the scaled size and the face is restored before
 * returning so normal rendering stays untouched. */
void draw_text_run_scaled(Host *h, ShmBuffer *b, const char *text,
                                 size_t len, double pen_x, double baseline,
                                 double scale, int bold, int clip_x0,
                                 int clip_y0, int clip_x1, int clip_y1,
                                 HostColor text_color) {
  const hb_glyph_info_t *infos = NULL;
  const hb_glyph_position_t *positions = NULL;
  unsigned int count = 0;
  unsigned int i;
  int s = h->scale > 0 ? h->scale : 1;
  int base_px = h->opt.size_px * s;
  int large_px;
  int bold_dx;

  if (len == 0 || !h->hb_font || !h->hb_buf || !h->face || base_px < 1)
    return;
  if (scale < 0.25)
    scale = 0.25;
  large_px = (int)llround((double)base_px * scale);
  if (large_px < 1)
    large_px = 1;
  bold_dx = bold ? (s > 0 ? s : 1) : 0;
  if (h->visual_collecting)
    host_visual_note_run(h, text, len, pen_x, baseline, scale, clip_x0,
                         clip_y0, clip_x1, clip_y1);
  if (b->clip_active &&
      host_clip_y_range_intersects(
          b, (int)floor(baseline) - large_px * 2,
          (int)ceil(baseline) + large_px * 2) == 0)
    return;
  if (!host_shape_get(h, text, len, &infos, &positions, &count))
    return;
  if (!infos && count > 0)
    return;
  if (FT_Set_Pixel_Sizes(h->face, 0, (FT_UInt)large_px) != 0)
    return;
  for (i = 0; i < count; i++) {
    FT_UInt glyph_id = (FT_UInt)infos[i].codepoint;
    const HostGlyphEntry *ge;
    double glyph_start_x = pen_x;
    double glyph_x = pen_x +
                     (double)positions[i].x_offset * h->units_to_px * scale;
    double glyph_y = baseline -
                     (double)positions[i].y_offset * h->units_to_px * scale;
    uint32_t cp = 0;
    int cp_valid = 0;
    int missing;
    int origin_x;
    int origin_y;
    int stamp;

    pen_x += (double)positions[i].x_advance * h->units_to_px * scale;
    missing = host_glyph_missing(h, glyph_id, text, len, infos[i].cluster,
                                 &cp, &cp_valid);
    if (missing && cp_valid && cp == 0x30c4u) {
      double scaled_cell = h->cell_w * scale;

      host_note_tsu_fallback(h);
      pen_x = glyph_start_x + 2.0 * scaled_cell;
      for (stamp = 0; stamp <= (bold_dx ? 1 : 0); stamp++)
        host_draw_fallback_tsu(
            h, b,
            glyph_start_x +
                (double)positions[i].x_offset * h->units_to_px * scale,
            baseline, scaled_cell, (double)large_px,
            stamp && bold_dx ? bold_dx : 0, clip_x0, clip_y0, clip_x1, clip_y1,
            text_color, 0);
      continue;
    }
    if (missing && cp_valid) {
      int cells = host_cp_display_width(cp, 1);

      if (cells == 0)
        continue;
      if (host_draw_fallback_glyph(
              h, b, cp, glyph_x, baseline, (double)cells * h->cell_w * scale,
              large_px, bold_dx, text_color, clip_x0, clip_y0, clip_x1,
              clip_y1, 0))
        continue;
    }
    ge = host_glyph_get(h, glyph_id, large_px);
    if (!ge)
      continue;
    for (stamp = 0; stamp <= (bold_dx ? 1 : 0); stamp++) {
      origin_x = (int)llround(glyph_x) + ge->left +
                 (stamp && bold_dx ? bold_dx : 0);
      origin_y = (int)llround(glyph_y) - ge->top;
      host_blit_glyph(h, b, ge, origin_x, origin_y, clip_x0, clip_y0,
                      clip_x1, clip_y1, text_color, 0);
    }
  }
  (void)FT_Set_Pixel_Sizes(h->face, 0, (FT_UInt)base_px);
}


static void host_icon_fill(ShmBuffer *b, int x0, int y0, int x1, int y1,
                           HostColor c, int clip_x0, int clip_y0,
                           int clip_x1, int clip_y1) {
  if (x0 < clip_x0)
    x0 = clip_x0;
  if (y0 < clip_y0)
    y0 = clip_y0;
  if (x1 > clip_x1)
    x1 = clip_x1;
  if (y1 > clip_y1)
    y1 = clip_y1;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, c);
}


/* Bred img/calendar.svg mini-panel icon (todo 220): outlined top bar plus a
 * 3x3 day-cell grid, drawn in the active palette text token. */
void host_draw_calendar_icon(ShmBuffer *b, int x, int y, int w, int h,
                             double scale, HostColor color, int clip_x0,
                             int clip_y0, int clip_x1, int clip_y1) {
  double sc = scale > 0.0 ? scale : 1.0;
  int size;
  int ix;
  int iy;
  int t;
  int left;
  int right;
  int top;
  int bottom;
  int row;
  int col;
  int cw;
  int ch;

  if (!b || w <= 2 || h <= 2)
    return;
  size = w < h ? w : h;
  ix = x + (w - size) / 2;
  iy = y + (h - size) / 2;
  t = host_chrome_icon_stroke(sc);
  if (t > size / 8)
    t = size / 8;
  if (t < 1)
    t = 1;
  left = ix + (size * 18) / 100;
  right = ix + (size * 82) / 100;
  top = iy + (size * 12) / 100;
  bottom = iy + (size * 27) / 100;
  host_icon_fill(b, left, top, right, top + t, color, clip_x0, clip_y0,
                 clip_x1, clip_y1);
  host_icon_fill(b, left, bottom - t, right, bottom, color, clip_x0,
                 clip_y0, clip_x1, clip_y1);
  host_icon_fill(b, left, top, left + t, bottom, color, clip_x0, clip_y0,
                 clip_x1, clip_y1);
  host_icon_fill(b, right - t, top, right, bottom, color, clip_x0, clip_y0,
                 clip_x1, clip_y1);
  cw = (size * 14) / 100;
  ch = (size * 13) / 100;
  if (cw < 1)
    cw = 1;
  if (ch < 1)
    ch = 1;
  for (row = 0; row < 3; row++) {
    for (col = 0; col < 3; col++) {
      int cx = ix + (size * (20 + col * 21)) / 100;
      int cy = iy + (size * (40 + row * 19)) / 100;

      host_icon_fill(b, cx, cy, cx + cw, cy + ch, color, clip_x0, clip_y0,
                     clip_x1, clip_y1);
    }
  }
}

/* Options titlebar icon: a small procedural cog (eight teeth and a hub hole)
 * drawn in the active palette text token, no icon-font dependency. */
void host_draw_options_icon(ShmBuffer *b, int x, int y, int w, int h,
                            double scale, HostColor color, int clip_x0,
                            int clip_y0, int clip_x1, int clip_y1) {
  double sc = scale > 0.0 ? scale : 1.0;
  int size = w < h ? w : h;
  int ix = x + (w - size) / 2;
  int iy = y + (h - size) / 2;
  double cx = (double)ix + (double)size / 2.0;
  double cy = (double)iy + (double)size / 2.0;
  double outer = (double)size * 0.45;
  double body = (double)size * 0.32;
  double hole = (double)size * 0.10;
  int px;
  int py;

  if (!b || w <= 2 || h <= 2)
    return;
  if (outer < 4.0 * sc)
    outer = 4.0 * sc;
  if (body < outer * 0.60)
    body = outer * 0.60;
  if (hole < 1.5 * sc)
    hole = 1.5 * sc;
  for (py = iy; py < iy + size; py++) {
    for (px = ix; px < ix + size; px++) {
      double dx = (double)px + 0.5 - cx;
      double dy = (double)py + 0.5 - cy;
      double r = sqrt(dx * dx + dy * dy);

      if (r < hole || r > outer)
        continue;
      if (r <= body) {
        host_icon_fill(b, px, py, px + 1, py + 1, color, clip_x0, clip_y0,
                       clip_x1, clip_y1);
      }
      else {
        double theta = atan2(dy, dx);

        if (cos(8.0 * theta) > 0.10)
          host_icon_fill(b, px, py, px + 1, py + 1, color, clip_x0,
                         clip_y0, clip_x1, clip_y1);
      }
    }
  }
}

/* Bred img/split.svg titlebar icon: rounded square outline with a horizontal
 * mid divider (top/bottom panes), drawn in the active palette text token. */
void host_draw_split_icon(ShmBuffer *b, int x, int y, int w, int h,
                          double scale, HostColor color, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1) {
  double sc = scale > 0.0 ? scale : 1.0;
  int size = w < h ? w : h;
  int ix = x + (w - size) / 2;
  int iy = y + (h - size) / 2;
  int left;
  int right;
  int top;
  int bottom;
  int t;
  int r;
  int mid;
  int my;

  if (!b || w <= 2 || h <= 2)
    return;
  left = ix + (size * 11) / 100;
  right = ix + (size * 89) / 100;
  top = iy + (size * 11) / 100;
  bottom = iy + (size * 89) / 100;
  t = host_chrome_icon_stroke(sc);
  if (t > size / 6)
    t = size / 6;
  if (t < 1)
    t = 1;
  if (right - left < 2 * t + 2 || bottom - top < 2 * t + 2)
    return;
  r = size / 14;
  if (r < 1)
    r = 1;
  if (r > (right - left) / 4)
    r = (right - left) / 4;
  /* Outline with slightly cut (rounded) corners. */
  host_icon_fill(b, left + r, top, right - r, top + t, color, clip_x0,
                 clip_y0, clip_x1, clip_y1);
  host_icon_fill(b, left + r, bottom - t, right - r, bottom, color, clip_x0,
                 clip_y0, clip_x1, clip_y1);
  host_icon_fill(b, left, top + r, left + t, bottom - r, color, clip_x0,
                 clip_y0, clip_x1, clip_y1);
  host_icon_fill(b, right - t, top + r, right, bottom - r, color, clip_x0,
                 clip_y0, clip_x1, clip_y1);
  /* Horizontal mid divider spans the full inner box. */
  mid = (top + bottom) / 2;
  my = mid - t / 2;
  host_icon_fill(b, left, my, right, my + t, color, clip_x0, clip_y0,
                 clip_x1, clip_y1);
}

/* Attention titlebar icon: a plain centered dot, drawn in the attention/yell
 * (`SYN_ERROR`) colour while service attention is pending. */
void host_draw_attention_icon(ShmBuffer *b, int x, int y, int w, int h,
                              double scale, HostColor color, int clip_x0,
                              int clip_y0, int clip_x1, int clip_y1) {
  double sc = scale > 0.0 ? scale : 1.0;
  int size = w < h ? w : h;
  int ix = x + (w - size) / 2;
  int iy = y + (h - size) / 2;
  double cx = (double)ix + (double)size / 2.0;
  double cy = (double)iy + (double)size / 2.0;
  double r = (double)size * 0.22;
  int px;
  int py;

  if (!b || w <= 2 || h <= 2)
    return;
  if (r < 2.0 * sc)
    r = 2.0 * sc;
  for (py = iy; py < iy + size; py++) {
    for (px = ix; px < ix + size; px++) {
      double dx = (double)px + 0.5 - cx;
      double dy = (double)py + 0.5 - cy;

      if (dx * dx + dy * dy <= r * r)
        host_icon_fill(b, px, py, px + 1, py + 1, color, clip_x0, clip_y0,
                       clip_x1, clip_y1);
    }
  }
}

/* Trich's .edMl-mod save icon (img/save.svg): a floppy outline with shutter and
 * label line, drawn with the emphasis colour its [data-run="save"] gets. */
void host_draw_save_icon(ShmBuffer *b, int x, int y, int size,
                                int scale, HostColor color, int clip_x0,
                                int clip_y0, int clip_x1, int clip_y1) {
  int t;
  int x0;
  int y0;
  int x1;
  int y1;
  int sx0;
  int sx1;
  int sy0;
  int sy1;
  int ly;

  if (!b || size < 6 || scale < 1)
    return;
  t = 2 * scale;
  if (t > size / 3)
    t = size / 3;
  if (t < 1)
    t = 1;
  x0 = x;
  y0 = y;
  x1 = x + size;
  y1 = y + size;
  /* Outer floppy body. */
  host_icon_fill(b, x0, y0, x1, y0 + t, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, x0, y1 - t, x1, y1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, x0, y0, x0 + t, y1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, x1 - t, y0, x1, y1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  /* Shutter outline near the top. */
  sx0 = x0 + (size * 32) / 100;
  sx1 = x0 + (size * 68) / 100;
  sy0 = y0 + (size * 16) / 100;
  sy1 = y0 + (size * 46) / 100;
  host_icon_fill(b, sx0, sy0, sx1, sy0 + t, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, sx0, sy1 - t, sx1, sy1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, sx0, sy0, sx0 + t, sy1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  host_icon_fill(b, sx1 - t, sy0, sx1, sy1, color, clip_x0, clip_y0, clip_x1,
                 clip_y1);
  /* Label line near the bottom. */
  ly = y0 + (size * 68) / 100;
  host_icon_fill(b, x0 + (size * 24) / 100, ly, x0 + (size * 78) / 100,
                 ly + t, color, clip_x0, clip_y0, clip_x1, clip_y1);
}


int host_modified_slot_px(const Host *h) {
  int px;

  if (!h || h->cell_w <= 0.0)
    return 0;
  px = (int)llround((double)HOST_ML_ICON_COLS * h->cell_w);
  return px;
}


static size_t utf8_cp_step(const char *s, size_t len, size_t pos) {
  if (pos >= len)
    return len;
  pos++;
  while (pos < len && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos++;
  return pos;
}


static int line_cp_step_count(const char *s, size_t len) {
  size_t pos = 0;
  int steps = 0;

  while (pos < len) {
    pos = utf8_cp_step(s, len, pos);
    steps++;
  }
  return steps;
}


static size_t line_pos_for_cp_steps(const char *s, size_t len, int steps) {
  size_t pos = 0;
  int n = 0;

  while (pos < len && n < steps) {
    pos = utf8_cp_step(s, len, pos);
    n++;
  }
  return pos;
}


void line_bounds(const char *text, size_t len, int line_index,
                        size_t *out_start, size_t *out_end) {
  size_t pos = 0;
  int line = 0;
  size_t start;

  while (pos < len && line < line_index) {
    if (text[pos] == '\n')
      line++;
    pos++;
  }
  if (line < line_index) {
    *out_start = len;
    *out_end = len;
    return;
  }
  start = pos;
  while (pos < len && text[pos] != '\n')
    pos++;
  *out_start = start;
  *out_end = pos;
}


/* Display-cell width of a source line using expand_line semantics: tabs advance
 * to the next 8-column stop, controls occupy one cell, combining/zero-width
 * marks occupy 0 cells, East Asian Wide/Fullwidth plus common emoji occupy 2
 * cells, and invalid bytes/lead steps occupy 1 cell. */
static int line_display_cols(const char *src, size_t len) {
  size_t i = 0;
  int col = 0;

  if (!src)
    return 0;
  while (i < len) {
    unsigned char c = (unsigned char)src[i];

    if (c == '\t') {
      col += TAB_WIDTH - (col % TAB_WIDTH);
      i++;
    }
    else if (c < 0x20 || c == 0x7f) {
      col++;
      i++;
    }
    else {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(src, len, i, &cp, &valid);

      if (step < 1)
        step = 1;
      col += host_cp_display_width(cp, valid);
      i += step;
    }
  }
  return col;
}


/* Map a display-cell column within one source line (no trailing newline) to a
 * byte offset using wide/combining rules. Tabs keep the existing rule (clicks
 * inside a tab stay at tab start; reaching tab end advances past it); clicks
 * inside a wide glyph map to the glyph start and clicks at/after its end
 * advance past it and its attached combining marks; past EOL clamps to end. */
size_t offset_for_line_text(const char *line, size_t len, int want_col) {
  size_t pos = 0;
  int col = 0;

  if (!line || len == 0 || want_col <= 0)
    return 0;
  while (pos < len && col < want_col) {
    unsigned char c = (unsigned char)line[pos];
    size_t start = pos;

    if (c == '\t') {
      int adv = TAB_WIDTH - (col % TAB_WIDTH);

      if (col + adv > want_col)
        break;
      col += adv;
      pos++;
      while (pos < len) {
        uint32_t cp2 = 0;
        int v2 = 0;
        size_t s2 = host_utf8_decode(line, len, pos, &cp2, &v2);

        if (host_cp_display_width(cp2, v2) != 0)
          break;
        pos += s2;
      }
    }
    else {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(line, len, pos, &cp, &valid);
      int w = host_cp_display_width(cp, valid);

      if (step < 1)
        step = 1;
      if (w == 0) {
        pos += step;
        while (pos < len) {
          uint32_t cp2 = 0;
          int v2 = 0;
          size_t s2 = host_utf8_decode(line, len, pos, &cp2, &v2);

          if (host_cp_display_width(cp2, v2) != 0)
            break;
          pos += s2;
        }
        continue;
      }
      if (col + w > want_col) {
        pos = start;
        break;
      }
      col += w;
      pos += step;
      while (pos < len) {
        uint32_t cp2 = 0;
        int v2 = 0;
        size_t s2 = host_utf8_decode(line, len, pos, &cp2, &v2);

        if (host_cp_display_width(cp2, v2) != 0)
          break;
        pos += s2;
      }
    }
  }
  return pos;
}


/* Resolve a global line start byte offset inside a host-windowed entry from
 * entry point.offset/point_line/point_col plus the available window lines.
 * Returns 0 when the point line is outside the window/truncated; callers then
 * fall back to service view-point or legacy line-local behavior. */
int host_window_line_start_offset(Host *h, const ServiceViewEntry *ae,
                                         int line, int *out_start) {
  const char *point_line;
  size_t point_len;
  size_t local;
  int steps;
  long long start;
  int k;

  if (!h || !ae || !ae->has_point_offset || !out_start)
    return 0;
  if (ae->point_line < 0 || line < 0)
    return 0;
  if (line != ae->point_line && ae->window_truncated_lines > 0)
    return 0;
  point_line = host_entry_line_for_render(h, ae, ae->point_line);
  if (!point_line)
    return 0;
  point_len = strlen(point_line);
  steps = line_cp_step_count(point_line, point_len);
  if (ae->point_col < 0 || ae->point_col > steps)
    return 0;
  local = line_pos_for_cp_steps(point_line, point_len, ae->point_col);
  start = (long long)ae->point_offset - (long long)local;
  if (start < 0)
    return 0;
  if (line == ae->point_line) {
    *out_start = (int)start;
    return 1;
  }
  if (line > ae->point_line) {
    long long total = start;

    for (k = ae->point_line; k < line; k++) {
      const char *lt = host_entry_line_for_render(h, ae, k);

      if (!lt)
        return 0;
      total += (long long)strlen(lt) + 1;
      if (total > 0x7fffffffLL)
        return 0;
    }
    *out_start = (int)total;
    return 1;
  }
  {
    long long total = start;

    for (k = line; k < ae->point_line; k++) {
      const char *lt = host_entry_line_for_render(h, ae, k);

      if (!lt)
        return 0;
      total -= (long long)strlen(lt) + 1;
      if (total < 0)
        return 0;
    }
    *out_start = (int)total;
    return 1;
  }
}


/* Deterministic display column for the active service cursor. Uses the full
 * legacy buffer text plus point.offset when available; otherwise maps the
 * window/entry line prefix through point.offset (via window line start) or
 * point_col UTF-8 steps; falls back to point_col when line text is missing. */
int host_service_cursor_display_col(Host *h, const ServiceView *v,
                                           const ServiceViewEntry *ae,
                                           int *out_line,
                                           int *out_point_offset,
                                           int *out_point_col) {
  const char *text = NULL;
  const char *lt = NULL;
  size_t llen = 0;
  int has_text = 0;
  int has_poff = 0;
  int line = 0;
  int pcol = 0;
  int poff = -1;
  int display_col = 0;

  if (v) {
    if (ae) {
      line = ae->point_line;
      pcol = ae->point_col;
      if (ae->has_point_offset) {
        poff = ae->point_offset;
        has_poff = 1;
      }
      if (ae->has_buffer_text) {
        text = ae->text;
        has_text = 1;
      }
    }
    else {
      line = v->point_line;
      pcol = v->point_col;
      if (v->has_point_offset) {
        poff = v->point;
        has_poff = 1;
      }
      if (v->has_buffer_text) {
        text = v->buffer_text;
        has_text = 1;
      }
    }
    if (ae && !has_poff && v->has_point_offset && v->point_line == line) {
      poff = v->point;
      has_poff = 1;
    }
    if (!has_text && v->has_buffer_text) {
      text = v->buffer_text;
      has_text = 1;
    }
  }
  if (line < 0)
    line = 0;
  if (out_line)
    *out_line = line;
  if (out_point_offset)
    *out_point_offset = has_poff ? poff : -1;
  if (out_point_col)
    *out_point_col = pcol;
  if (has_text && text) {
    size_t len = strlen(text);
    size_t start;
    size_t end;

    line_bounds(text, len, line, &start, &end);
    lt = text + start;
    llen = end - start;
    if (has_poff && poff >= (int)start && poff <= (int)end)
      display_col = line_display_cols(lt, (size_t)(poff - (int)start));
    else
      display_col = line_display_cols(lt, line_pos_for_cp_steps(lt, llen, pcol));
    return display_col;
  }
  if (ae) {
    int lstart = 0;

    lt = host_entry_line_for_render(h, ae, line);
    if (lt) {
      size_t local = (size_t)-1;

      llen = strlen(lt);
      if (has_poff && host_window_line_start_offset(h, ae, line, &lstart) &&
          poff >= lstart && poff <= lstart + (int)llen)
        local = (size_t)(poff - lstart);
      if (local == (size_t)-1)
        local = line_pos_for_cp_steps(lt, llen, pcol);
      display_col = line_display_cols(lt, local);
      return display_col;
    }
  }
  return pcol;
}


void host_draw_selection_span(Host *h, ShmBuffer *b, int text_x0,
                                     int row_y, int row_h, int scroll_x,
                                     int clip_x0, int clip_x1, int col0,
                                     int col1) {
  const HostPalette *pal = host_palette(h);
  int x0;
  int x1;

  if (!h || !b || col1 <= col0)
    return;
  x0 = text_x0 + (int)llround((double)(col0 - scroll_x) * h->cell_w);
  x1 = text_x0 + (int)llround((double)(col1 - scroll_x) * h->cell_w);
  if (x1 <= x0)
    x1 = x0 + (int)llround(h->cell_w);
  if (x0 < clip_x0)
    x0 = clip_x0;
  if (x1 > clip_x1)
    x1 = clip_x1;
  if (x1 > x0)
    buf_fill_color(b, x0, row_y, x1, row_y + row_h, pal->selection_bg);
}


/* Compute the selected display-column range [col0, col1) on one display line
 * from byte offsets mark..point. The newline that ends a selected line gets
 * one trailing cell, as Trich/CodeMirror draw it. */
static int host_selection_cols_for_line(int has_sel, int lo, int hi,
                                        int line_start, const char *line_text,
                                        size_t line_len, int has_newline,
                                        int *col0, int *col1) {
  int line_end;
  int a;
  int b;

  if (!has_sel || hi <= lo || !line_text)
    return 0;
  line_end = line_start + (int)line_len;
  if (line_start < 0 || line_end < line_start)
    return 0;
  if (hi <= line_start || lo > line_end)
    return 0;
  a = lo > line_start ? lo - line_start : 0;
  if (a > (int)line_len)
    a = (int)line_len;
  b = hi < line_end ? hi - line_start : (int)line_len;
  if (b < a)
    b = a;
  *col0 = line_display_cols(line_text, (size_t)a);
  *col1 = line_display_cols(line_text, (size_t)b);
  if (has_newline && hi > line_end)
    *col1 += 1;
  return *col1 > *col0;
}


int host_service_selection_line(Host *h, const ServiceViewEntry *ae,
                                       const ServiceView *v, int line,
                                       const char *line_text, size_t line_len,
                                       int *col0, int *col1) {
  int lo;
  int hi;
  int line_start = 0;
  int has_start = 0;
  int has_newline = 0;
  const char *text = NULL;
  size_t text_len = 0;

  if (!ae || !host_entry_is_text_editable(ae) || !ae->has_mark ||
      !ae->mark_active || !ae->has_point_offset)
    return 0;
  lo = ae->mark < ae->point_offset ? ae->mark : ae->point_offset;
  hi = ae->mark > ae->point_offset ? ae->mark : ae->point_offset;
  if (hi <= lo)
    return 0;
  if (ae->has_buffer_text && ae->text) {
    text = ae->text;
    text_len = strlen(text);
  }
  else if (v && v->has_buffer_text && v->buffer_text) {
    text = v->buffer_text;
    text_len = strlen(text);
  }
  if (text) {
    size_t start;
    size_t end;

    if (line < 0)
      return 0;
    line_bounds(text, text_len, line, &start, &end);
    /* line_bounds returns end at newline or EOF; if line beyond EOF start==len
     * and end==len, still harmless. */
    line_start = (int)start;
    has_start = 1;
    has_newline = end < text_len;
  }
  else if (host_window_line_start_offset(h, ae, line, &line_start)) {
    has_start = 1;
    has_newline = line + 1 < service_entry_line_count(ae);
  }
  if (!has_start)
    return 0;
  (void)text;
  return host_selection_cols_for_line(1, lo, hi, line_start, line_text,
                                      line_len, has_newline, col0, col1);
}


int host_core_selection_line(Host *h, int line, const char *line_text,
                                    size_t line_len, int *col0, int *col1) {
  const char *text;
  size_t len;
  size_t start;
  size_t end;
  int mark;
  int point;
  int lo;
  int hi;

  if (!h || !h->core || !slice_has_mark(h->core) ||
      !slice_mark_active(h->core))
    return 0;
  mark = slice_mark(h->core);
  point = (int)slice_point(h->core);
  lo = mark < point ? mark : point;
  hi = mark > point ? mark : point;
  if (hi <= lo)
    return 0;
  text = slice_current_text(h->core);
  if (!text)
    return 0;
  len = strlen(text);
  line_bounds(text, len, line, &start, &end);
  return host_selection_cols_for_line(1, lo, hi, (int)start, line_text,
                                      line_len, end < len, col0, col1);
}



/* ---------- Bred core.highlight.occurrences.* editable highlighting ---------- */

void host_occurrence_options_resolve(const Host *h, const char *buffer_key,
                                     HostOccurrenceOptions *out) {
  int enabled = 1;
  int whole_words = 0;
  int word_around_cursor = 1;
  int i;

  if (!out)
    return;
  if (h) {
    for (i = 0; i < h->options.count; i++) {
      const HostOption *o = &h->options.items[i];

      if (o->sensitive || !o->value || o->value->kind != PJ_BOOL)
        continue;
      if (strcmp(o->name, "core.highlight.occurrences.enabled") == 0)
        enabled = o->value->boolean ? 1 : 0;
      else if (strcmp(o->name, "core.highlight.occurrences.wholeWords") == 0)
        whole_words = o->value->boolean ? 1 : 0;
      else if (strcmp(o->name,
                      "core.highlight.occurrences.wordAroundCursor") == 0)
        word_around_cursor = o->value->boolean ? 1 : 0;
    }
    if (buffer_key && buffer_key[0]) {
      for (i = 0; i < h->occurrence_override_count &&
                  i < HOST_OCCURRENCE_OVERRIDE_MAX; i++) {
        if (strcmp(h->occurrence_overrides[i].key, buffer_key) == 0) {
          enabled = h->occurrence_overrides[i].enabled ? 1 : 0;
          break;
        }
      }
    }
  }
  out->enabled = enabled;
  out->whole_words = whole_words;
  out->word_around_cursor = word_around_cursor;
}

static size_t occ_prev_cp_start(const char *s, size_t len, size_t pos) {
  if (!s || pos == 0)
    return 0;
  if (pos > len)
    pos = len;
  pos--;
  while (pos > 0 && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos--;
  return pos;
}

static int occ_char_is_word(const char *s, size_t len, size_t pos,
                            size_t *out_step) {
  uint32_t cp = 0;
  int valid = 0;
  size_t step;

  if (out_step)
    *out_step = 1;
  if (!s || pos >= len)
    return 0;
  step = host_utf8_decode(s, len, pos, &cp, &valid);
  if (step < 1)
    step = 1;
  if (out_step)
    *out_step = step;
  if (!valid)
    return 0;
  if (cp < 128)
    return (cp >= 'a' && cp <= 'z') || (cp >= 'A' && cp <= 'Z') ||
           (cp >= '0' && cp <= '9') || cp == '_';
  /* Unicode \p{Alphabetic}/\p{Number} approximation: treat non-ASCII text as
   * word chars except common Unicode whitespace/punctuation ranges. */
  if (cp == 0x00a0 || cp == 0x3000 ||
      (cp >= 0x2000 && cp <= 0x206f) || (cp >= 0x3001 && cp <= 0x303f))
    return 0;
  return 1;
}

static int occ_word_boundaries_ok(const char *s, size_t len,
                                  size_t from, size_t to) {
  if (from > 0) {
    size_t prev = occ_prev_cp_start(s, len, from);
    size_t step = 0;

    if (occ_char_is_word(s, len, prev, &step))
      return 0;
  }
  if (to < len) {
    size_t step = 0;

    if (occ_char_is_word(s, len, to, &step))
      return 0;
  }
  return 1;
}

static int occ_inside_word_ok(const char *s, size_t len,
                              size_t from, size_t to) {
  size_t step = 0;
  size_t last;

  if (to <= from || to > len)
    return 0;
  if (!occ_char_is_word(s, len, from, &step))
    return 0;
  last = occ_prev_cp_start(s, len, to);
  if (!occ_char_is_word(s, len, last, &step))
    return 0;
  return 1;
}

static size_t occ_expand_word_left(const char *s, size_t len, size_t pos) {
  while (pos > 0) {
    size_t prev = occ_prev_cp_start(s, len, pos);
    size_t step = 0;

    if (!occ_char_is_word(s, len, prev, &step))
      break;
    pos = prev;
  }
  return pos;
}

static size_t occ_expand_word_right(const char *s, size_t len, size_t pos) {
  while (pos < len) {
    size_t step = 0;

    if (!occ_char_is_word(s, len, pos, &step))
      break;
    pos += step;
  }
  return pos;
}

static int occ_match_allowed(const HostOccurrenceState *st, int line_index,
                             const char *line, size_t len, size_t pos) {
  size_t to;

  if (!st || !line || st->qlen == 0 || pos + st->qlen > len)
    return 0;
  to = pos + st->qlen;
  if (st->whole_words && !occ_word_boundaries_ok(line, len, pos, to))
    return 0;
  if (st->has_selection && line_index == st->sel_line &&
      (int)pos < st->sel_hi && (int)to > st->sel_lo)
    return 0;
  return 1;
}

static int occ_count_line(const HostOccurrenceState *st, int line_index,
                          const char *line, size_t len) {
  size_t p = 0;
  int n = 0;

  if (!st || !line || st->qlen == 0 || len < st->qlen)
    return 0;
  while (p + st->qlen <= len) {
    if (memcmp(line + p, st->query, st->qlen) == 0) {
      if (occ_match_allowed(st, line_index, line, len, p))
        n++;
      p += st->qlen;
    }
    else {
      p++;
    }
  }
  return n;
}

static int occ_prepare_query(HostOccurrenceState *st,
                             const HostOccurrenceOptions *opt,
                             const char *line, size_t len,
                             size_t point_local,
                             int has_mark, int mark_local,
                             int point_off_valid, int mark_off,
                             int point_off, int line_start) {
  size_t lo;
  size_t hi;
  size_t w0;
  size_t w1;

  memset(st, 0, sizeof(*st));
  if (!opt || !opt->enabled || !line)
    return 0;
  st->whole_words = opt->whole_words;
  if (has_mark && point_off_valid && mark_off != point_off) {
    long long ml = (long long)mark_off - (long long)line_start;

    if (line_start < 0 || ml < 0 || ml > (long long)len)
      return 0; /* multi-line or offscreen selection: no highlight */
    lo = (size_t)ml < point_local ? (size_t)ml : point_local;
    hi = (size_t)ml > point_local ? (size_t)ml : point_local;
    if (hi <= lo || hi - lo > 200)
      return 0;
    if (st->whole_words) {
      if (!occ_inside_word_ok(line, len, lo, hi) ||
          !occ_word_boundaries_ok(line, len, lo, hi))
        return 0;
    }
    if (hi - lo >= sizeof(st->query))
      return 0;
    memcpy(st->query, line + lo, hi - lo);
    st->qlen = hi - lo;
    st->has_selection = 1;
    st->sel_lo = (int)lo;
    st->sel_hi = (int)hi;
    return 1;
  }
  if (!opt->word_around_cursor)
    return 0;
  w0 = occ_expand_word_left(line, len, point_local);
  w1 = occ_expand_word_right(line, len, point_local);
  if (w1 <= w0)
    return 0;
  if (w1 - w0 >= sizeof(st->query))
    return 0;
  memcpy(st->query, line + w0, w1 - w0);
  st->qlen = w1 - w0;
  return 1;
}

int host_occurrence_prepare_service(const Host *h,
                                    const ServiceViewEntry *ae,
                                    const ServiceView *v,
                                    int first_line, int rows,
                                    HostOccurrenceState *out) {
  HostOccurrenceOptions opt;
  char key[HOST_RULER_KEY_CAP];
  const char *line;
  const char *full = NULL;
  size_t len;
  size_t point_local;
  int point_line;
  int point_col;
  int point_off = -1;
  int line_start = -1;
  int have_line_start = 0;
  int has_mark = 0;
  int mark_local = 0;
  int li;
  int total = 0;

  if (!h || !ae || !out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (!host_entry_is_text_editable(ae))
    return 0;
  snprintf(key, sizeof(key), "svc:%s", ae->id && ae->id[0] ? ae->id : "");
  host_occurrence_options_resolve(h, key, &opt);
  if (!opt.enabled)
    return 0;
  point_line = ae->point_line;
  point_col = ae->point_col;
  if (ae->has_point_offset)
    point_off = ae->point_offset;
  else if (v && v->has_point_offset && v->point_line == point_line)
    point_off = v->point;
  if (point_line < 0)
    return 0;
  line = host_entry_line_for_render((Host *)h, ae, point_line);
  if (!line && v && v->visible_lines && point_line < v->n_visible)
    line = v->visible_lines[point_line];
  if (!line)
    return 0;
  len = strlen(line);
  point_local = line_pos_for_cp_steps(line, len, point_col);
  if (ae->has_buffer_text && ae->text)
    full = ae->text;
  else if (v && v->has_buffer_text && v->buffer_text)
    full = v->buffer_text;
  if (full) {
    size_t st = 0;
    size_t en = 0;

    line_bounds(full, strlen(full), point_line, &st, &en);
    line_start = (int)st;
    have_line_start = 1;
    if (point_off >= (int)st && point_off <= (int)en)
      point_local = (size_t)(point_off - (int)st);
  }
  else if (host_window_line_start_offset((Host *)h, ae, point_line,
                                         &line_start)) {
    have_line_start = 1;
    if (point_off >= line_start && point_off <= line_start + (int)len)
      point_local = (size_t)(point_off - line_start);
  }
  if (ae->has_mark && ae->mark_active && point_off >= 0 &&
      ae->mark != point_off) {
    if (!have_line_start)
      return 0;
    if (ae->mark < line_start || ae->mark > line_start + (int)len)
      return 0;
    has_mark = 1;
    mark_local = ae->mark - line_start;
  }
  if (!occ_prepare_query(out, &opt, line, len, point_local,
                         has_mark, mark_local, point_off >= 0,
                         ae->mark, point_off, line_start))
    return 0;
  for (li = first_line; li < first_line + rows; li++) {
    const char *lt = host_entry_line_for_render((Host *)h, ae, li);

    if (!lt) {
      if (v && v->visible_lines && li >= 0 && li < v->n_visible)
        lt = v->visible_lines[li];
      if (!lt)
        continue;
    }
    total += occ_count_line(out, li, lt, strlen(lt));
    if (total > 100)
      return 0;
  }
  if (total == 0)
    return 0;
  out->active = 1;
  return 1;
}

int host_occurrence_prepare_core(const Host *h, int first_line, int rows,
                                 HostOccurrenceState *out) {
  HostOccurrenceOptions opt;
  char key[HOST_RULER_KEY_CAP];
  const char *text;
  const char *name;
  size_t len;
  size_t pos;
  size_t line_start = 0;
  size_t line_end = 0;
  size_t point_local;
  int point_line = 0;
  int point;
  int mark;
  int has_mark;
  int has_point_off;
  int li;
  int total = 0;

  if (!h || !h->core || !out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (slice_current_index(h->core) < 0)
    return 0;
  name = slice_current_name(h->core);
  snprintf(key, sizeof(key), "core:%s", name ? name : "");
  host_occurrence_options_resolve(h, key, &opt);
  if (!opt.enabled)
    return 0;
  text = slice_current_text(h->core);
  if (!text)
    return 0;
  len = strlen(text);
  point = (int)slice_point(h->core);
  if (point < 0)
    point = 0;
  if (point > (int)len)
    point = (int)len;
  has_point_off = 1;
  if (point == 0) {
    point_line = 0;
    line_start = 0;
  }
  else {
    size_t i;

    point_line = 0;
    line_start = 0;
    for (i = 0; i < (size_t)point; i++) {
      if (text[i] == '\n') {
        point_line++;
        line_start = i + 1;
      }
    }
  }
  line_end = line_start;
  while (line_end < len && text[line_end] != '\n')
    line_end++;
  point_local = (size_t)point - line_start;
  has_mark = slice_has_mark(h->core) && slice_mark_active(h->core);
  mark = has_mark ? (int)slice_mark(h->core) : point;
  if (!occ_prepare_query(out, &opt, text + line_start, line_end - line_start,
                         point_local, has_mark, mark - (int)line_start,
                         has_point_off, mark, point, (int)line_start))
    return 0;
  for (li = first_line; li < first_line + rows; li++) {
    size_t st = 0;
    size_t en = 0;

    if (li < 0)
      continue;
    line_bounds(text, len, li, &st, &en);
    if (st >= len && li > 0)
      continue;
    total += occ_count_line(out, li, text + st, en - st);
    if (total > 100)
      return 0;
  }
  if (total == 0)
    return 0;
  out->active = 1;
  (void)pos;
  return 1;
}

void host_occurrence_draw_line(Host *h, ShmBuffer *b,
                               const HostOccurrenceState *st,
                               int line_index, const char *line_text,
                               size_t line_len, int text_x0, int row_y,
                               int scroll_x, int clip_x0, int clip_x1) {
  const HostPalette *pal;
  size_t p = 0;

  if (!h || !b || !st || !st->active || !line_text || st->qlen == 0)
    return;
  if (line_len < st->qlen)
    return;
  pal = host_palette(h);
  while (p + st->qlen <= line_len) {
    if (memcmp(line_text + p, st->query, st->qlen) == 0) {
      if (occ_match_allowed(st, line_index, line_text, line_len, p)) {
        int col0 = line_display_cols(line_text, p);
        int col1 = line_display_cols(line_text, p + st->qlen);
        int x0 = text_x0 +
                 (int)llround((double)(col0 - scroll_x) * h->cell_w);
        int x1 = text_x0 +
                 (int)llround((double)(col1 - scroll_x) * h->cell_w);

        if (x1 <= x0)
          x1 = x0 + (int)llround(h->cell_w);
        if (x0 < clip_x0)
          x0 = clip_x0;
        if (x1 > clip_x1)
          x1 = clip_x1;
        if (x1 > x0)
          buf_fill_color(b, x0, row_y, x1, row_y + h->line_h,
                         pal->diff_add_bg);
      }
      p += st->qlen;
    }
    else {
      p++;
    }
  }
}


/* ---------- Bred-style search_bar search bar + match highlighting ---------- */

/* General in-view search (C-s) uses the same literal, ASCII-case-folded
 * matching as the editable search bar. Return the next occurrence at or after
 * `from`, or SIZE_MAX when there is none; *end_out receives the byte end. */
static int host_vs_fold_eq(const char *a, const char *b, size_t n) {
  size_t i;

  for (i = 0; i < n; i++) {
    unsigned char ca = (unsigned char)a[i];
    unsigned char cb = (unsigned char)b[i];

    if (ca >= 'A' && ca <= 'Z')
      ca = (unsigned char)(ca + ('a' - 'A'));
    if (cb >= 'A' && cb <= 'Z')
      cb = (unsigned char)(cb + ('a' - 'A'));
    if (ca != cb)
      return 0;
  }
  return 1;
}


size_t host_view_search_find_ci(const char *query, size_t qlen,
                                const char *text, size_t len, size_t from,
                                size_t *end_out) {
  size_t p;

  if (end_out)
    *end_out = 0;
  if (!query || !text || qlen == 0 || len < qlen)
    return SIZE_MAX;
  if (from > len - qlen)
    return SIZE_MAX;
  for (p = from; p + qlen <= len; p++) {
    if (host_vs_fold_eq(query, text + p, qlen)) {
      if (end_out)
        *end_out = p + qlen;
      return p;
    }
  }
  return SIZE_MAX;
}


void host_view_search_draw_matches(Host *h, ShmBuffer *b, const char *text,
                                   size_t len, int row_key, int field,
                                   double x_base, int row_y, int scroll_x,
                                   int clip_x0, int clip_x1) {
  const HostViewSearch *vs;
  const HostPalette *pal;
  size_t p = 0;
  int y0;
  int y1;

  if (!h || !b || !text || len == 0)
    return;
  vs = &h->view_search;
  if (!vs->active || vs->qlen == 0 || vs->qlen > len)
    return;
  pal = host_palette(h);
  y0 = row_y;
  y1 = row_y + h->line_h;
  while (p + vs->qlen <= len) {
    size_t end = 0;
    size_t at = host_view_search_find_ci(vs->query, vs->qlen, text, len, p,
                                         &end);

    if (at == SIZE_MAX)
      break;
    {
      int cur = vs->match_valid && row_key == vs->match_row &&
                field == vs->match_field && (int)at == vs->match_col;
      int col0 = display_width_segment(text, at, NULL);
      int col1 = display_width_segment(text, end, NULL);
      int x0 = (int)llround(x_base +
                            (double)(col0 - scroll_x) * h->cell_w);
      int x1 = (int)llround(x_base +
                            (double)(col1 - scroll_x) * h->cell_w);

      if (x1 <= x0)
        x1 = x0 + (int)llround(h->cell_w);
      if (x0 < clip_x0)
        x0 = clip_x0;
      if (x1 > clip_x1)
        x1 = clip_x1;
      if (x1 > x0 && y1 > y0)
        buf_fill_color(b, x0, y0, x1, y1,
                       cur ? pal->prompt_border : pal->selection_bg);
    }
    p = end > at ? end : at + 1;
  }
}


int host_search_bar_state(const Host *h, HostSearchBarState *st) {
  const ServiceView *v;

  if (!st)
    return 0;
  memset(st, 0, sizeof(*st));
  st->pane_index = -1;
  if (!h || h->host_prompt_active)
    return 0;
  if (h->view_search.active && host_view_search_target_valid(h)) {
    const HostViewSearch *vs = &h->view_search;

    st->active = 1;
    snprintf(st->query, sizeof(st->query), "%s", vs->query);
    st->qlen = vs->qlen;
    st->failed = vs->failed ? 1 : 0;
    st->has_match = vs->have_match ? 1 : 0;
    st->match_start = vs->match_col;
    st->match_end = vs->match_col + (int)vs->qlen;
    st->backward = vs->backward ? 1 : 0;
    if (h->svc) {
      v = service_client_view(h->svc);
      if (v && v->n_panes > 0) {
        const ServicePane *ap = service_active_pane(v);
        int i;

        for (i = 0; ap && i < v->n_panes; i++) {
          if (&v->panes[i] == ap) {
            st->pane_index = i;
            break;
          }
        }
      }
    }
    return 1;
  }
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v || !v->prompt_active || !v->prompt_kind ||
        strcmp(v->prompt_kind, "search") != 0)
      return 0;
    st->active = 1;
    snprintf(st->query, sizeof(st->query), "%s",
             v->prompt_text ? v->prompt_text : "");
    st->qlen = strlen(st->query);
    st->failed = v->search_failed ? 1 : 0;
    st->has_match = v->search_active && v->search_has_match ? 1 : 0;
    st->match_start = v->search_match_start;
    st->match_end = v->search_match_end;
    st->backward = v->search_backward ? 1 : 0;
    if (v->n_panes > 0) {
      const ServicePane *ap = service_active_pane(v);
      int i;

      for (i = 0; ap && i < v->n_panes; i++) {
        if (&v->panes[i] == ap) {
          st->pane_index = i;
          break;
        }
      }
    }
    return 1;
  }
  if (h->core) {
    if (!slice_prompt_active(h->core))
      return 0;
    if (strcmp(slice_prompt_kind(h->core), "search") != 0)
      return 0;
    st->active = 1;
    snprintf(st->query, sizeof(st->query), "%s",
             slice_prompt_text(h->core) ? slice_prompt_text(h->core) : "");
    st->qlen = strlen(st->query);
    st->failed = slice_search_failed(h->core) ? 1 : 0;
    st->has_match = slice_search_has_match(h->core) ? 1 : 0;
    st->match_start = (int)slice_search_match_start(h->core);
    st->match_end = (int)slice_search_match_end(h->core);
    return 1;
  }
  return 0;
}


int host_search_bar_geom(const Host *h, int win_w, HostSearchBarGeom *g) {
  HostSearchBarState st;
  int s;
  int line_h;
  int icon_size;
  int slot;
  int start_x;
  int i;

  if (!h || !g || !host_search_bar_state(h, &st))
    return 0;
  memset(g, 0, sizeof(*g));
  g->pane_index = st.pane_index;
  s = h->scale > 0 ? h->scale : 1;
  line_h = h->line_h > 0 ? h->line_h : h->ascent_px;
  if (win_w <= 0)
    win_w = h->width * s;
  if (h->svc && st.pane_index >= 0) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = v && st.pane_index < v->n_panes
                               ? &v->panes[st.pane_index] : NULL;
    int x0, y0, x1, y1;
    HostModelineGeom ml;

    if (!p || p->cols <= 0 || p->rows <= 0 || h->cell_w <= 0.0)
      return 0;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x0 < 0)
      x0 = 0;
    if (x1 > win_w)
      x1 = win_w;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    if (x1 <= x0 || y1 <= y0)
      return 0;
    g->x0 = x0;
    g->x1 = x1;
    g->y0 = y0;
    g->y1 = y0 + host_modeline_row_height(h);
    if (g->y1 > y1)
      g->y1 = y1;
    if (host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &ml) &&
        ml.row_y1 > ml.row_y0) {
      g->y0 = ml.row_y0;
      g->y1 = ml.row_y1;
      g->x0 = ml.pane_x0;
      g->x1 = ml.pane_x1;
    }
  }
  else {
    HostModelineGeom ml;

    if (host_core_modeline_geom(h, &ml) && ml.row_y1 > ml.row_y0) {
      g->x0 = ml.pane_x0;
      g->x1 = ml.pane_x1;
      g->y0 = ml.row_y0;
      g->y1 = ml.row_y1;
    }
    else {
      g->x0 = h->margin_px;
      g->x1 = win_w - h->margin_px;
      g->y0 = h->content_top;
      g->y1 = g->y0 + (line_h > 0 ? line_h : 1);
    }
  }
  if (g->x1 > win_w)
    g->x1 = win_w;
  if (g->x1 <= g->x0)
    return 0;
  if (g->y1 <= g->y0)
    g->y1 = g->y0 + (line_h > 0 ? line_h : 1);
  icon_size = line_h - 8 * s;
  if (icon_size < 6 * s)
    icon_size = 6 * s;
  if (icon_size > g->y1 - g->y0 - 4 * s && g->y1 - g->y0 > 4 * s)
    icon_size = g->y1 - g->y0 - 4 * s;
  if (icon_size < 4 * s)
    icon_size = 4 * s;
  g->icon_size = icon_size;
  g->icon_w = icon_size;
  slot = icon_size + 4 * s;
  start_x = g->x0 + 4 * s;
  for (i = 0; i < HOST_SEARCH_BAR_ICON_COUNT; i++)
    g->icon_x[i] = start_x + i * slot + (slot - icon_size) / 2;
  g->text_x = start_x + HOST_SEARCH_BAR_ICON_COUNT * slot + 4 * s;
  if (g->text_x > g->x1)
    g->text_x = g->x1;
  g->text_x1 = g->x1 - 6 * s;
  if (g->text_x1 < g->text_x)
    g->text_x1 = g->text_x;
  g->active = 1;
  return 1;
}


static void search_bar_seg(ShmBuffer *b, int x0, int y0, int x1, int y1,
                        int t, HostColor c, int cx0, int cy0, int cx1,
                        int cy1) {
  int dx = x1 - x0;
  int dy = y1 - y0;
  int steps = abs(dx) > abs(dy) ? abs(dx) : abs(dy);
  int i;

  if (t < 1)
    t = 1;
  if (steps < 1)
    steps = 1;
  for (i = 0; i <= steps; i++) {
    int px = x0 + (dx * i) / steps;
    int py = y0 + (dy * i) / steps;

    host_icon_fill(b, px - t / 2, py - t / 2, px + (t + 1) / 2,
                   py + (t + 1) / 2, c, cx0, cy0, cx1, cy1);
  }
}


static void search_bar_draw_icon(ShmBuffer *b, int which, int x, int y,
                              int size, int s, HostColor color,
                              int cx0, int cy0, int cx1, int cy1) {
  int t = size / 8;
  int cx = x + size / 2;
  int cy = y + size / 2;

  (void)s;
  if (t < 1)
    t = 1;
  if (which == HOST_SEARCH_BAR_ICON_UP || which == HOST_SEARCH_BAR_ICON_DOWN) {
    int wing = size * 28 / 100;
    int top = y + size * 30 / 100;
    int bot = y + size * 68 / 100;

    if (which == HOST_SEARCH_BAR_ICON_DOWN) {
      int tmp = top;

      top = bot;
      bot = tmp;
    }
    search_bar_seg(b, cx - wing, top, cx, bot, t, color, cx0, cy0, cx1, cy1);
    search_bar_seg(b, cx + wing, top, cx, bot, t, color, cx0, cy0, cx1, cy1);
    return;
  }
  if (which == HOST_SEARCH_BAR_ICON_CANCEL) {
    int r = size * 26 / 100;

    search_bar_seg(b, cx - r, cy - r, cx + r, cy + r, t, color, cx0, cy0,
                cx1, cy1);
    search_bar_seg(b, cx + r, cy - r, cx - r, cy + r, t, color, cx0, cy0,
                cx1, cy1);
    return;
  }
  {
    int ccx = x + size * 43 / 100;
    int ccy = y + size * 43 / 100;
    int r = size * 24 / 100;
    int inner = r - t;
    int px, py;

    if (r < 2)
      r = 2;
    if (inner < 1)
      inner = 1;
    for (py = -r; py <= r; py++) {
      for (px = -r; px <= r; px++) {
        int d2 = px * px + py * py;

        if (d2 <= r * r && d2 >= inner * inner)
          host_icon_fill(b, ccx + px, ccy + py, ccx + px + 1, ccy + py + 1,
                         color, cx0, cy0, cx1, cy1);
      }
    }
    search_bar_seg(b, ccx + r * 70 / 100, ccy + r * 70 / 100,
                x + size * 84 / 100, y + size * 84 / 100, t, color, cx0,
                cy0, cx1, cy1);
  }
}


void host_search_bar_draw_bar(Host *h, ShmBuffer *b) {
  HostSearchBarState st;
  HostSearchBarGeom g;
  const HostPalette *pal;
  int s;
  int i;
  int icy;
  double baseline;
  char key[512];

  if (!h || !b)
    return;
  if (!host_search_bar_state(h, &st) || !host_search_bar_geom(h, b->w, &g)) {
    if (h->host_search_bar_log_key[0]) {
      printf("info host_search_bar active=0 theme=%s scale=%d\n",
             host_theme_name(h), h->scale > 0 ? h->scale : 1);
      fflush(stdout);
      h->host_search_bar_log_key[0] = '\0';
    }
    return;
  }
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  {
    int border = s > 0 ? s : 1;
    int avail_h = g.y1 - border - g.y0;
    HostColor ic = st.failed ? pal->syntax[SYN_ERROR] : pal->prompt_border;
    double base_asc;
    double base_desc;
    double glyph_h;
    double prompt_scale = HOST_SEARCH_BAR_PROMPT_SCALE;
    int font_px = h->opt.size_px > 0 ? h->opt.size_px : 0;

    if (avail_h < 1)
      avail_h = 1;
    if (h->face && h->face->size) {
      base_asc = (double)h->face->size->metrics.ascender / 64.0;
      base_desc = -(double)h->face->size->metrics.descender / 64.0;
    }
    else {
      base_asc = (double)(h->ascent_px > 0 ? h->ascent_px : 1);
      base_desc = 0.0;
    }
    if (base_asc < 1.0)
      base_asc = font_px > 0 ? (double)font_px * 0.78 : 8.0;
    if (base_desc < 0.0)
      base_desc = 0.0;
    glyph_h = base_asc + base_desc;
    if (glyph_h < 1.0)
      glyph_h = 1.0;
    /* Grow the search prompt modestly within the modeline row; keep a clear
     * 1-logical-px gap above the prompt-colored underline for every line
     * height/font size so scaled glyphs never clip. */
    if (prompt_scale * glyph_h > (double)(avail_h - s))
      prompt_scale = (double)(avail_h - s) / glyph_h;
    if (prompt_scale < 1.0)
      prompt_scale = 1.0;
    buf_fill_color(b, g.x0, g.y0, g.x1, g.y1, pal->status_bg);
    icy = g.y0 + (avail_h - g.icon_size) / 2;
    if (icy < g.y0)
      icy = g.y0;
    for (i = 0; i < HOST_SEARCH_BAR_ICON_COUNT; i++)
      search_bar_draw_icon(b, i, g.icon_x[i], icy, g.icon_size, s, ic, g.x0,
                        g.y0, g.x1, g.y1 - border);
    baseline = (double)g.y0 +
               ((double)avail_h - glyph_h * prompt_scale) / 2.0 +
               base_asc * prompt_scale;
    if (baseline > (double)(g.y1 - border))
      baseline = (double)(g.y1 - border);
    if (baseline < (double)g.y0)
      baseline = (double)g.y0;
    if (st.qlen > 0 && g.text_x1 > g.text_x) {
      if (prompt_scale > 1.001)
        draw_text_run_scaled(h, b, st.query, st.qlen, (double)g.text_x,
                             baseline, prompt_scale, 0, g.text_x, g.y0,
                             g.text_x1, g.y1 - border, ic);
      else
        draw_text_run(h, b, st.query, st.qlen, (double)g.text_x, baseline,
                      g.text_x, g.y0, g.text_x1, g.y1 - border, ic, 0);
    }
    /* Prompt-coloured underline border like the prompt panels/goto band;
     * matches the failed (orange) or normal prompt colour. */
    buf_fill_color(b, g.x0, g.y1 - border, g.x1, g.y1, ic);
    snprintf(key, sizeof(key),
             "%d|%d,%d,%d,%d|%d|%d,%d,%d,%d|%zu|%d|%d|%d|%d|%d|%d|%d,%d|"
             "%d|%.3f|%d",
             s, g.x0, g.y0, g.x1 - g.x0, g.y1 - g.y0, g.icon_size,
             g.icon_x[0], g.icon_x[1], g.icon_x[2], g.icon_x[3], st.qlen,
             st.failed, st.has_match, st.match_start, st.match_end,
             st.backward, display_width_segment(st.query, st.qlen, NULL),
             g.text_x, g.text_x1 - g.text_x, st.failed, prompt_scale, border);
    if (strcmp(key, h->host_search_bar_log_key) != 0) {
      snprintf(h->host_search_bar_log_key, sizeof(h->host_search_bar_log_key),
               "%s", key);
      printf("info host_search_bar active=1 theme=%s scale=%d "
             "prompt_scale=%.2f underline_h=%d pane=%d "
             "x=%d y=%d w=%d h=%d line_h=%d content_y=%d icon_size=%d "
             "icon_count=%d icon_x=%d,%d,%d,%d text_x=%d text_w=%d "
             "query_len=%zu query_cols=%d failed=%d has_match=%d "
             "match_start=%d match_end=%d backward=%d source=render\n",
             host_theme_name(h), s, prompt_scale, border, g.pane_index, g.x0,
             g.y0, g.x1 - g.x0, g.y1 - g.y0, h->line_h,
             g.y0 + h->line_h, g.icon_size, HOST_SEARCH_BAR_ICON_COUNT,
             g.icon_x[0], g.icon_x[1], g.icon_x[2], g.icon_x[3], g.text_x,
             g.text_x1 - g.text_x, st.qlen,
             display_width_segment(st.query, st.qlen, NULL), st.failed,
             st.has_match, st.match_start, st.match_end, st.backward);
      fflush(stdout);
    }
  }
}


int host_search_bar_service_line_start(const Host *h, const ServiceView *v,
                                    const ServiceViewEntry *ae, int line,
                                    int *out_start) {
  const char *text = NULL;
  size_t len;
  size_t pos = 0;
  int cur = 0;

  if (out_start)
    *out_start = 0;
  if (!h || !ae || line < 0 || !out_start)
    return 0;
  if (host_window_line_start_offset((Host *)h, ae, line, out_start))
    return 1;
  if (ae->has_buffer_text && ae->text)
    text = ae->text;
  else if (v && v->has_buffer_text && v->buffer_text)
    text = v->buffer_text;
  if (!text)
    return 0;
  len = strlen(text);
  while (pos < len && cur < line) {
    if (text[pos] == '\n')
      cur++;
    pos++;
  }
  if (cur != line)
    return 0;
  if (pos > 0x7fffffffUL)
    return 0;
  *out_start = (int)pos;
  return 1;
}


static unsigned char search_bar_fold_byte(unsigned char c) {
  if (c >= 'A' && c <= 'Z')
    return (unsigned char)(c + ('a' - 'A'));
  return c;
}

static int search_bar_bytes_equal_fold(const char *a, const char *b, size_t n) {
  size_t i;

  for (i = 0; i < n; i++) {
    if (search_bar_fold_byte((unsigned char)a[i]) !=
        search_bar_fold_byte((unsigned char)b[i]))
      return 0;
  }
  return 1;
}

int host_search_bar_line_prepare(const HostSearchBarState *st, int line_index,
                              const char *line, size_t len,
                              int line_start, int has_line_start,
                              HostSearchBarLine *out) {
  size_t local;
  size_t local_end;

  (void)line_index;
  if (!out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (!st || !st->active || st->failed || st->qlen == 0 || !line ||
      len < st->qlen)
    return 0;
  if (!has_line_start || !st->has_match || st->match_end <= st->match_start)
    return 1;
  if (st->match_start < line_start || st->match_end > line_start + (int)len)
    return 1;
  local = (size_t)(st->match_start - line_start);
  local_end = (size_t)(st->match_end - line_start);
  if (local_end <= local || local_end > len ||
      local_end - local != st->qlen)
    return 1;
  if (!search_bar_bytes_equal_fold(line + local, st->query, st->qlen))
    return 1;
  out->has_current = 1;
  out->cur_local = local;
  out->cur_len = local_end - local;
  out->cur_col0 = line_display_cols(line, local);
  out->cur_col1 = line_display_cols(line, local_end);
  return 1;
}


void host_search_bar_draw_line_bg(Host *h, ShmBuffer *b,
                               const HostSearchBarState *st,
                               const HostSearchBarLine *ln,
                               const char *line, size_t len,
                               int text_x0, int row_y, int scroll_x,
                               int clip_x0, int clip_x1) {
  const HostPalette *pal;
  size_t p = 0;

  if (!h || !b || !st || !st->active || st->failed || st->qlen == 0 ||
      !line || len < st->qlen)
    return;
  pal = host_palette(h);
  while (p + st->qlen <= len) {
    if (search_bar_bytes_equal_fold(line + p, st->query, st->qlen)) {
      int cur = ln && ln->has_current && p == ln->cur_local &&
                st->qlen == ln->cur_len;
      int col0 = line_display_cols(line, p);
      int col1 = line_display_cols(line, p + st->qlen);
      int x0 = text_x0 +
               (int)llround((double)(col0 - scroll_x) * h->cell_w);
      int x1 = text_x0 +
               (int)llround((double)(col1 - scroll_x) * h->cell_w);

      if (x1 <= x0)
        x1 = x0 + (int)llround(h->cell_w);
      if (x0 < clip_x0)
        x0 = clip_x0;
      if (x1 > clip_x1)
        x1 = clip_x1;
      if (x1 > x0)
        buf_fill_color(b, x0, row_y, x1, row_y + h->line_h,
                       cur ? pal->prompt_border : pal->selection_bg);
      p += st->qlen;
    }
    else {
      p++;
    }
  }
}


void host_search_bar_draw_line_current_text(Host *h, ShmBuffer *b,
                                         const HostSearchBarLine *ln,
                                         const char *line, size_t len,
                                         int text_x0, double baseline,
                                         int scroll_x, int clip_x0,
                                         int clip_x1, int row_y) {
  const HostPalette *pal;
  int x;

  if (!h || !b || !ln || !ln->has_current || !line || ln->cur_local >= len ||
      ln->cur_len == 0 || ln->cur_local + ln->cur_len > len)
    return;
  pal = host_palette(h);
  x = text_x0 +
      (int)llround((double)(ln->cur_col0 - scroll_x) * h->cell_w);
  draw_text_run(h, b, line + ln->cur_local, ln->cur_len, (double)x,
                baseline, clip_x0, row_y, clip_x1, row_y + h->line_h,
                pal->background, 1);
}


static const SyntaxSpec syntax_specs[] = {
  { SYN_LANG_PLAIN, "plain", NULL, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_GO, "go", "//", 0, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_C, "c", "//", 0, 1, 1, 1, 0, 0, 0, 0, 1, 0, 0, 0 },
  { SYN_LANG_JS, "js", "//", 0, 1, 1, 1, 0, 1, 0, 0, 0, 1, 0, 0 },
  { SYN_LANG_PYTHON, "python", NULL, 1, 0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0 },
  { SYN_LANG_JSON, "json", NULL, 0, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_SHELL, "shell", NULL, 1, 0, 1, 1, 0, 0, 0, 1, 0, 0, 0, 0 },
  { SYN_LANG_MARKDOWN, "markdown", NULL, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0 },
  { SYN_LANG_DIFF, "diff", NULL, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1 },
  { SYN_LANG_SQL, "sql", "--", 0, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_HTML, "html", NULL, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_XML, "xml", NULL, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_MAKE, "make", NULL, 1, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0 },
  { SYN_LANG_CMAKE, "cmake", NULL, 1, 0, 1, 1, 0, 0, 0, 1, 0, 0, 0, 0 },
  { SYN_LANG_CSS, "css", NULL, 0, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0 },
};


static const char *const syntax_go_kw[] = {
  "break", "case", "chan", "const", "continue", "default", "defer", "else",
  "fallthrough", "for", "func", "go", "goto", "if", "import", "interface",
  "map", "package", "range", "return", "select", "struct", "switch", "type",
  "var",
};

static const char *const syntax_go_type[] = {
  "any", "bool", "byte", "comparable", "complex64", "complex128", "error",
  "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune",
  "string", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
};

static const char *const syntax_go_const[] = {
  "false", "iota", "nil", "true",
};

static const char *const syntax_c_kw[] = {
  "auto", "break", "case", "class", "const", "constexpr", "continue",
  "decltype", "default", "delete", "do", "double", "else", "enum", "explicit",
  "export", "extern", "float", "for", "friend", "goto", "if", "inline", "int",
  "long", "mutable", "namespace", "new", "noexcept", "operator", "override",
  "private", "protected", "public", "register", "restrict", "return", "short",
  "signed", "sizeof", "static", "struct", "switch", "template", "this", "throw",
  "try", "typedef", "typename", "union", "unsigned", "using", "virtual",
  "void", "volatile", "while", "catch",
};

static const char *const syntax_c_type[] = {
  "char", "char16_t", "char32_t", "FILE", "int8_t", "int16_t", "int32_t",
  "int64_t", "intptr_t", "ptrdiff_t", "size_t", "ssize_t", "uint8_t",
  "uint16_t", "uint32_t", "uint64_t", "uintptr_t", "wchar_t",
};

static const char *const syntax_c_const[] = {
  "NULL", "false", "nullptr", "true",
};

static const char *const syntax_js_kw[] = {
  "abstract", "as", "asserts", "async", "await", "break", "case", "catch",
  "class", "const", "constructor", "continue", "debugger", "declare",
  "default", "delete", "do", "else", "enum", "export", "extends", "finally",
  "for", "from", "function", "get", "if", "implements", "import", "in",
  "infer", "instanceof", "interface", "is", "keyof", "let", "module",
  "namespace", "new", "of", "private", "protected", "public", "readonly",
  "require", "return", "set", "static", "super", "switch", "this", "throw",
  "try", "type", "typeof", "var", "void", "while", "with", "yield",
};

static const char *const syntax_js_type[] = {
  "any", "Array", "bigint", "boolean", "Date", "Error", "Map", "never",
  "number", "object", "Promise", "Record", "RegExp", "Set", "string", "symbol",
  "unknown", "void",
};

static const char *const syntax_js_const[] = {
  "false", "Infinity", "NaN", "null", "true", "undefined",
};

static const char *const syntax_py_kw[] = {
  "and", "as", "assert", "async", "await", "break", "case", "class",
  "continue", "def", "del", "elif", "else", "except", "finally", "for",
  "from", "global", "if", "import", "in", "is", "lambda", "match", "nonlocal",
  "not", "or", "pass", "raise", "return", "try", "while", "with", "yield",
};

static const char *const syntax_py_type[] = {
  "bool", "bytes", "complex", "dict", "float", "int", "list", "object", "set",
  "str", "tuple", "type",
};

static const char *const syntax_py_const[] = {
  "False", "None", "True",
};

static const char *const syntax_shell_kw[] = {
  "alias", "break", "case", "continue", "coproc", "declare", "do", "done",
  "elif", "else", "esac", "eval", "exec", "exit", "export", "fi", "for",
  "function", "if", "in", "local", "readonly", "return", "select", "set",
  "shift", "source", "then", "time", "trap", "typeset", "unset", "until",
  "while",
};

static const char *const syntax_shell_const[] = {
  "false", "true",
};

static const char *const syntax_sql_kw[] = {
  "add", "all", "alter", "and", "as", "asc", "begin", "between", "by",
  "case", "check", "column", "commit", "constraint", "create", "cross",
  "database", "declare", "default", "delete", "desc", "distinct", "drop",
  "else", "elsif", "elseif", "end", "exception", "exists", "filter",
  "foreign", "for", "from", "full", "function", "grant", "group", "having",
  "if", "ilike", "in", "index", "inner", "insert", "into", "is", "join",
  "key", "lateral", "left", "like", "limit", "loop", "natural", "not",
  "offset", "on", "or", "order", "outer", "over", "partition", "primary",
  "procedure", "raise", "recursive", "references", "replace", "returning",
  "returns", "revoke", "right", "rollback", "schema", "select", "set",
  "table", "temp", "temporary", "then", "transaction", "trigger", "union",
  "unique", "update", "using", "values", "view", "when", "where", "while",
  "window", "with",
};

static const char *const syntax_sql_type[] = {
  "bigint", "bigserial", "blob", "bool", "boolean", "bytea", "char",
  "date", "decimal", "double", "float", "int", "integer", "interval",
  "json", "jsonb", "numeric", "real", "serial", "smallint", "text",
  "time", "timestamp", "timestamptz", "uuid", "varchar", "xml",
};

static const char *const syntax_sql_const[] = {
  "current_date", "current_time", "current_timestamp", "current_user",
  "false", "null", "session_user", "true", "unknown",
};

static const char *const syntax_make_kw[] = {
  "define", "else", "endef", "endif", "export", "ifdef", "ifeq", "ifndef",
  "ifneq", "include", "override", "private", "sinclude", "undefine",
  "unexport", "vpath",
};

static const char *const syntax_make_const[] = {
  ".DEFAULT", ".DEFAULT_GOAL", ".DELETE_ON_ERROR", ".EXPORT_ALL_VARIABLES",
  ".IGNORE", ".INTERMEDIATE", ".LOW_RESOLUTION_TIME", ".NOTPARALLEL",
  ".ONESHELL", ".PHONY", ".POSIX", ".PRECIOUS", ".RECIPEPREFIX",
  ".SECONDARY", ".SECONDEXPANSION", ".SILENT", ".SUFFIXES", ".WAIT",
};

static const char *const syntax_cmake_kw[] = {
  "add_custom_command", "add_custom_target", "add_definitions",
  "add_executable", "add_library", "add_subdirectory", "block", "break",
  "cmake_minimum_required", "cmake_policy", "configure_file", "continue",
  "else", "elseif", "enable_language", "enable_testing", "endforeach",
  "endfunction", "endif", "endmacro", "endwhile", "execute_process",
  "find_library", "find_package", "find_path", "find_program",
  "foreach", "function", "get_filename_component", "get_target_property",
  "if", "include", "include_directories", "install", "list", "macro",
  "message", "option", "project", "return", "set", "set_property",
  "set_target_properties", "string", "target_compile_definitions",
  "target_compile_features", "target_compile_options",
  "target_include_directories", "target_link_libraries",
  "target_sources", "unset", "while",
};

static const char *const syntax_cmake_const[] = {
  "false", "ignore", "n", "no", "notfound", "off", "on", "true", "y",
  "yes",
};


static int syntax_word_eq(const char *s, size_t len, const char *w) {
  size_t wl = strlen(w);

  return wl == len && memcmp(s, w, len) == 0;
}


static int syntax_word_in(const char *s, size_t len, const char *const *list,
                          int n) {
  int i;

  for (i = 0; i < n; i++)
    if (syntax_word_eq(s, len, list[i]))
      return 1;
  return 0;
}


static int syntax_word_eq_ci(const char *s, size_t len, const char *w) {
  size_t wl = strlen(w);
  size_t i;

  if (wl != len)
    return 0;
  for (i = 0; i < len; i++) {
    if (tolower((unsigned char)s[i]) != tolower((unsigned char)w[i]))
      return 0;
  }
  return 1;
}


static int syntax_word_in_ci(const char *s, size_t len,
                             const char *const *list, int n) {
  int i;

  for (i = 0; i < n; i++)
    if (syntax_word_eq_ci(s, len, list[i]))
      return 1;
  return 0;
}


static int syntax_word_class(SyntaxLang lang, const char *w, size_t len,
                             int *next_expect) {
  *next_expect = EXPECT_NONE;
  if (lang == SYN_LANG_GO) {
    if (syntax_word_in(w, len, syntax_go_const, ARRAY_LEN(syntax_go_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_go_type, ARRAY_LEN(syntax_go_type)))
      return SYN_TYPE;
    if (syntax_word_in(w, len, syntax_go_kw, ARRAY_LEN(syntax_go_kw))) {
      if (syntax_word_eq(w, len, "func"))
        *next_expect = EXPECT_FUNC;
      else if (syntax_word_eq(w, len, "type") ||
               syntax_word_eq(w, len, "struct") ||
               syntax_word_eq(w, len, "interface"))
        *next_expect = EXPECT_TYPE;
      return SYN_KEYWORD;
    }
  }
  else if (lang == SYN_LANG_C) {
    if (syntax_word_in(w, len, syntax_c_const, ARRAY_LEN(syntax_c_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_c_type, ARRAY_LEN(syntax_c_type)))
      return SYN_TYPE;
    if (syntax_word_in(w, len, syntax_c_kw, ARRAY_LEN(syntax_c_kw))) {
      if (syntax_word_eq(w, len, "struct") ||
          syntax_word_eq(w, len, "enum") ||
          syntax_word_eq(w, len, "union") ||
          syntax_word_eq(w, len, "class") ||
          syntax_word_eq(w, len, "namespace") ||
          syntax_word_eq(w, len, "typename"))
        *next_expect = EXPECT_TYPE;
      return SYN_KEYWORD;
    }
  }
  else if (lang == SYN_LANG_JS) {
    if (syntax_word_in(w, len, syntax_js_const, ARRAY_LEN(syntax_js_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_js_type, ARRAY_LEN(syntax_js_type)))
      return SYN_TYPE;
    if (syntax_word_in(w, len, syntax_js_kw, ARRAY_LEN(syntax_js_kw))) {
      if (syntax_word_eq(w, len, "function"))
        *next_expect = EXPECT_FUNC;
      else if (syntax_word_eq(w, len, "class") ||
               syntax_word_eq(w, len, "interface") ||
               syntax_word_eq(w, len, "type") ||
               syntax_word_eq(w, len, "enum") ||
               syntax_word_eq(w, len, "namespace"))
        *next_expect = EXPECT_TYPE;
      return SYN_KEYWORD;
    }
  }
  else if (lang == SYN_LANG_PYTHON) {
    if (syntax_word_in(w, len, syntax_py_const, ARRAY_LEN(syntax_py_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_py_type, ARRAY_LEN(syntax_py_type)))
      return SYN_TYPE;
    if (syntax_word_in(w, len, syntax_py_kw, ARRAY_LEN(syntax_py_kw))) {
      if (syntax_word_eq(w, len, "def"))
        *next_expect = EXPECT_FUNC;
      else if (syntax_word_eq(w, len, "class"))
        *next_expect = EXPECT_TYPE;
      return SYN_KEYWORD;
    }
  }
  else if (lang == SYN_LANG_JSON) {
    if (syntax_word_in(w, len, syntax_js_const, ARRAY_LEN(syntax_js_const)))
      return SYN_CONSTANT;
  }
  else if (lang == SYN_LANG_SHELL) {
    if (syntax_word_in(w, len, syntax_shell_const,
                       ARRAY_LEN(syntax_shell_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_shell_kw,
                       ARRAY_LEN(syntax_shell_kw))) {
      if (syntax_word_eq(w, len, "function"))
        *next_expect = EXPECT_FUNC;
      return SYN_KEYWORD;
    }
  }
  else if (lang == SYN_LANG_SQL) {
    if (syntax_word_in_ci(w, len, syntax_sql_const,
                          ARRAY_LEN(syntax_sql_const)))
      return SYN_CONSTANT;
    if (syntax_word_in_ci(w, len, syntax_sql_type,
                          ARRAY_LEN(syntax_sql_type)))
      return SYN_TYPE;
    if (syntax_word_in_ci(w, len, syntax_sql_kw, ARRAY_LEN(syntax_sql_kw)))
      return SYN_KEYWORD;
  }
  else if (lang == SYN_LANG_MAKE) {
    if (syntax_word_in(w, len, syntax_make_const,
                       ARRAY_LEN(syntax_make_const)))
      return SYN_CONSTANT;
    if (syntax_word_in(w, len, syntax_make_kw, ARRAY_LEN(syntax_make_kw)))
      return SYN_KEYWORD;
  }
  else if (lang == SYN_LANG_CMAKE) {
    if (syntax_word_in_ci(w, len, syntax_cmake_const,
                          ARRAY_LEN(syntax_cmake_const)))
      return SYN_CONSTANT;
    if (syntax_word_in_ci(w, len, syntax_cmake_kw,
                          ARRAY_LEN(syntax_cmake_kw)))
      return SYN_KEYWORD;
  }
  return -1;
}


static int syntax_kw_opens_regex(const char *w, size_t len) {
  static const char *const words[] = {
    "await", "case", "delete", "do", "else", "in", "instanceof", "new",
    "of", "return", "throw", "typeof", "void", "yield",
  };

  return syntax_word_in(w, len, words, ARRAY_LEN(words));
}


static int syntax_name_ends_ci(const char *name, const char *suffix) {
  size_t nlen = strlen(name);
  size_t slen = strlen(suffix);

  if (nlen < slen)
    return 0;
  return strcasecmp(name + nlen - slen, suffix) == 0;
}


static SyntaxLang syntax_lang_from_name(const char *name) {
  const char *base;
  const char *p;
  const char *dot;
  char ext[24];
  size_t n;
  size_t i;

  if (!name || !name[0])
    return SYN_LANG_PLAIN;
  base = name;
  for (p = name; *p; p++)
    if (*p == '/' || *p == '\\')
      base = p + 1;
  if (strcmp(base, "bashrc") == 0 || strcmp(base, ".bashrc") == 0 ||
      strcmp(base, "zshrc") == 0 || strcmp(base, ".zshrc") == 0 ||
      strcmp(base, ".profile") == 0)
    return SYN_LANG_SHELL;
  if (strcasecmp(base, "CMakeLists.txt") == 0)
    return SYN_LANG_CMAKE;
  if (strcasecmp(base, "Makefile") == 0 ||
      strcasecmp(base, "GNUmakefile") == 0 ||
      strcasecmp(base, "makefile") == 0 ||
      strcasecmp(base, "BSDmakefile") == 0)
    return SYN_LANG_MAKE;
  if (syntax_name_ends_ci(name, ".cmake.in"))
    return SYN_LANG_CMAKE;
  dot = strrchr(base, '.');
  if (!dot || dot == base)
    return SYN_LANG_PLAIN;
  n = strlen(dot);
  if (n >= sizeof(ext))
    n = sizeof(ext) - 1;
  for (i = 0; i < n; i++)
    ext[i] = (char)tolower((unsigned char)dot[i]);
  ext[n] = '\0';
  if (strcmp(ext, ".go") == 0)
    return SYN_LANG_GO;
  if (strcmp(ext, ".c") == 0 || strcmp(ext, ".h") == 0 ||
      strcmp(ext, ".cc") == 0 || strcmp(ext, ".cpp") == 0 ||
      strcmp(ext, ".cxx") == 0 || strcmp(ext, ".hh") == 0 ||
      strcmp(ext, ".hpp") == 0 || strcmp(ext, ".hxx") == 0 ||
      strcmp(ext, ".inl") == 0 || strcmp(ext, ".m") == 0 ||
      strcmp(ext, ".mm") == 0)
    return SYN_LANG_C;
  if (strcmp(ext, ".js") == 0 || strcmp(ext, ".mjs") == 0 ||
      strcmp(ext, ".cjs") == 0 || strcmp(ext, ".jsx") == 0 ||
      strcmp(ext, ".ts") == 0 || strcmp(ext, ".tsx") == 0 ||
      strcmp(ext, ".mts") == 0 || strcmp(ext, ".cts") == 0)
    return SYN_LANG_JS;
  if (strcmp(ext, ".py") == 0 || strcmp(ext, ".pyw") == 0 ||
      strcmp(ext, ".pyi") == 0)
    return SYN_LANG_PYTHON;
  if (strcmp(ext, ".json") == 0 || strcmp(ext, ".jsonc") == 0 ||
      strcmp(ext, ".json5") == 0)
    return SYN_LANG_JSON;
  if (strcmp(ext, ".sh") == 0 || strcmp(ext, ".bash") == 0 ||
      strcmp(ext, ".zsh") == 0 || strcmp(ext, ".ksh") == 0 ||
      strcmp(ext, ".dash") == 0)
    return SYN_LANG_SHELL;
  if (strcmp(ext, ".md") == 0 || strcmp(ext, ".markdown") == 0 ||
      strcmp(ext, ".mdown") == 0 || strcmp(ext, ".mkd") == 0)
    return SYN_LANG_MARKDOWN;
  if (strcmp(ext, ".diff") == 0 || strcmp(ext, ".patch") == 0)
    return SYN_LANG_DIFF;
  if (strcmp(ext, ".sql") == 0)
    return SYN_LANG_SQL;
  if (strcmp(ext, ".html") == 0 || strcmp(ext, ".htm") == 0 ||
      strcmp(ext, ".xhtml") == 0)
    return SYN_LANG_HTML;
  if (strcmp(ext, ".xml") == 0 || strcmp(ext, ".xsl") == 0 ||
      strcmp(ext, ".xslt") == 0 || strcmp(ext, ".xsd") == 0 ||
      strcmp(ext, ".svg") == 0 || strcmp(ext, ".rss") == 0 ||
      strcmp(ext, ".atom") == 0 || strcmp(ext, ".plist") == 0 ||
      strcmp(ext, ".csproj") == 0 || strcmp(ext, ".vcxproj") == 0 ||
      strcmp(ext, ".props") == 0 || strcmp(ext, ".targets") == 0)
    return SYN_LANG_XML;
  if (strcmp(ext, ".mk") == 0 || strcmp(ext, ".mak") == 0 ||
      strcmp(ext, ".make") == 0)
    return SYN_LANG_MAKE;
  if (strcmp(ext, ".cmake") == 0)
    return SYN_LANG_CMAKE;
  if (strcmp(ext, ".css") == 0)
    return SYN_LANG_CSS;
  if (strcmp(ext, ".outline") == 0)
    return SYN_LANG_OUTLINE;
  return SYN_LANG_PLAIN;
}


SyntaxLang syntax_detect_language(const char *name, const char *alt) {
  SyntaxLang lang = syntax_lang_from_name(name);

  if (lang == SYN_LANG_PLAIN && alt)
    lang = syntax_lang_from_name(alt);
  return lang;
}


/* ---------- Bred-compatible first-line mode detection (todo 149) ----------
 * Mirrors Electron Bred `modeFromFirstLine` (js/wode-view.mjs): JavaScript
 * node/gjs shebang regex, exact shell/make/python shebang prefixes in order,
 * then an Emacs -*- ... -*- modeline whose key maps to a host mode. The scan
 * is bounded to the first line (4 KiB, UTF-8 boundary safe) and never copies
 * full file content. Filename/extension detection always wins; this is only a
 * fallback when syntax_detect_language() yields PLAIN/text. */
#define HOST_MODE_FIRST_LINE_CAP 4096

static int host_mode_ascii_word(unsigned char c) {
  return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
         (c >= '0' && c <= '9') || c == '_';
}

static int host_mode_ascii_space(unsigned char c) {
  return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' ||
         c == '\v';
}

static size_t host_mode_first_line_len(const char *text, size_t len) {
  size_t n = 0;

  if (!text || len == 0)
    return 0;
  while (n < len && n < HOST_MODE_FIRST_LINE_CAP && text[n] != '\n')
    n++;
  if (n >= HOST_MODE_FIRST_LINE_CAP && n < len && text[n] != '\n') {
    size_t cut = n;

    /* Drop a trailing partial UTF-8 sequence without scanning the file. */
    while (cut > 0 &&
           ((unsigned char)text[cut] & 0xc0) == 0x80)
      cut--;
    n = cut;
  }
  return n;
}

static int host_mode_has_prefix(const char *line, size_t len,
                                const char *prefix) {
  size_t plen = strlen(prefix);

  return len >= plen && memcmp(line, prefix, plen) == 0;
}

/* Bred JavaScript firstLine regex: ^#!.*\b(node|gjs) (dot stops at CR/LF
 * and JS line separators; no trailing word boundary in the oracle). */
static int host_mode_js_shebang(const char *line, size_t len) {
  size_t limit = len;
  size_t i;

  if (len < 2 || line[0] != '#' || line[1] != '!')
    return 0;
  for (i = 2; i < limit; i++) {
    unsigned char c = (unsigned char)line[i];

    if (c == '\r' ||
        (c == 0xe2 && i + 2 < limit &&
         (unsigned char)line[i + 1] == 0x80 &&
         ((unsigned char)line[i + 2] == 0xa8 ||
          (unsigned char)line[i + 2] == 0xa9))) {
      limit = i;
      break;
    }
  }
  for (i = 2; i < limit; i++) {
    unsigned char prev = (unsigned char)line[i - 1];

    if (host_mode_ascii_word(prev))
      continue;
    if (i + 4 <= limit && memcmp(line + i, "node", 4) == 0)
      return 1;
    if (i + 3 <= limit && memcmp(line + i, "gjs", 3) == 0)
      return 1;
  }
  return 0;
}

/* Host mode registry equivalent of Bred Mode.get() for modeline keys.
 * Aliases map to the existing HostModeInfo/SyntaxLang registry; unknown
 * keys are ignored (Bred returns 0). */
static SyntaxLang host_mode_from_registry_key(const char *key) {
  if (strcmp(key, "text") == 0 || strcmp(key, "plain") == 0)
    return SYN_LANG_PLAIN;
  if (strcmp(key, "go") == 0)
    return SYN_LANG_GO;
  if (strcmp(key, "c") == 0)
    return SYN_LANG_C;
  if (strcmp(key, "javascript") == 0 || strcmp(key, "js") == 0)
    return SYN_LANG_JS;
  if (strcmp(key, "python") == 0)
    return SYN_LANG_PYTHON;
  if (strcmp(key, "json") == 0)
    return SYN_LANG_JSON;
  if (strcmp(key, "shell") == 0 || strcmp(key, "sh") == 0 ||
      strcmp(key, "bash") == 0)
    return SYN_LANG_SHELL;
  if (strcmp(key, "markdown") == 0)
    return SYN_LANG_MARKDOWN;
  if (strcmp(key, "diff") == 0 || strcmp(key, "patch") == 0)
    return SYN_LANG_DIFF;
  if (strcmp(key, "sql") == 0)
    return SYN_LANG_SQL;
  if (strcmp(key, "html") == 0)
    return SYN_LANG_HTML;
  if (strcmp(key, "xml") == 0)
    return SYN_LANG_XML;
  if (strcmp(key, "makefile") == 0 || strcmp(key, "make") == 0)
    return SYN_LANG_MAKE;
  if (strcmp(key, "cmake") == 0)
    return SYN_LANG_CMAKE;
  if (strcmp(key, "css") == 0)
    return SYN_LANG_CSS;
  if (strcmp(key, "outline") == 0)
    return SYN_LANG_OUTLINE;
  return SYN_LANG_PLAIN;
}

/* Bred modeline regex: /-\*-\s*(?:mode:\s*)?(\S+).*-\*-/ (mode value
 * lowercased, accepted only when the mode exists). */
static SyntaxLang host_mode_from_modeline(const char *line, size_t len) {
  size_t i;

  for (i = 0; i + 2 < len; i++) {
    size_t p;
    size_t tok_start;
    size_t ws_end;
    size_t close = (size_t)-1;
    size_t token_end;
    size_t k;
    char key[64];

    if (!(line[i] == '-' && line[i + 1] == '*' && line[i + 2] == '-'))
      continue;
    p = i + 3;
    while (p < len && host_mode_ascii_space((unsigned char)line[p]))
      p++;
    if (p + 5 <= len && memcmp(line + p, "mode:", 5) == 0) {
      p += 5;
      while (p < len && host_mode_ascii_space((unsigned char)line[p]))
        p++;
    }
    tok_start = p;
    while (p < len && !host_mode_ascii_space((unsigned char)line[p]))
      p++;
    ws_end = p;
    if (ws_end == tok_start)
      continue;
    for (k = tok_start + 1; k + 3 <= len; k++) {
      if (line[k] == '-' && line[k + 1] == '*' && line[k + 2] == '-') {
        close = k;
        break;
      }
    }
    if (close == (size_t)-1)
      continue;
    token_end = close < ws_end ? close : ws_end;
    if (token_end <= tok_start || token_end - tok_start >= sizeof(key))
      return SYN_LANG_PLAIN;
    for (k = tok_start; k < token_end; k++) {
      unsigned char c = (unsigned char)line[k];

      key[k - tok_start] = (char)tolower(c);
    }
    key[token_end - tok_start] = '\0';
    /* First regex match decides (Bred does not continue after an unknown
     * mode key). */
    return host_mode_from_registry_key(key);
  }
  return SYN_LANG_PLAIN;
}

SyntaxLang syntax_detect_first_line(const char *text, size_t len) {
  size_t n = host_mode_first_line_len(text, len);

  if (!text || n == 0)
    return SYN_LANG_PLAIN;
  if (host_mode_js_shebang(text, n))
    return SYN_LANG_JS;
  if (host_mode_has_prefix(text, n, "#!/bin/sh"))
    return SYN_LANG_SHELL;
  if (host_mode_has_prefix(text, n, "#!/bin/bash"))
    return SYN_LANG_SHELL;
  if (host_mode_has_prefix(text, n, "#!/usr/bin/env bash"))
    return SYN_LANG_SHELL;
  if (host_mode_has_prefix(text, n, "#!/usr/bin/make"))
    return SYN_LANG_MAKE;
  if (host_mode_has_prefix(text, n, "#!/usr/bin/env python"))
    return SYN_LANG_PYTHON;
  return host_mode_from_modeline(text, n);
}

SyntaxLang syntax_detect_effective(const char *name, const char *alt,
                                   const char *text, size_t len) {
  SyntaxLang lang = syntax_detect_language(name, alt);

  if (lang == SYN_LANG_PLAIN)
    lang = syntax_detect_first_line(text, len);
  return lang;
}

static size_t host_mode_cstr_len(const char *s) {
  return s ? strnlen(s, HOST_MODE_FIRST_LINE_CAP + 1) : 0;
}

SyntaxLang host_entry_syntax_language(const ServiceViewEntry *e) {
  const char *path;
  const char *text = NULL;
  size_t len = 0;

  if (!e)
    return SYN_LANG_PLAIN;
  path = (e->buffer_name && e->buffer_name[0])
             ? e->buffer_name
             : (e->title ? e->title : "");
  if (e->first_line) {
    text = e->first_line;
    len = host_mode_cstr_len(text);
  }
  else if (!e->has_window) {
    if (e->has_buffer_text && e->text) {
      text = e->text;
      len = host_mode_cstr_len(text);
    }
    else if (e->lines && e->n_lines > 0 && e->lines[0]) {
      text = e->lines[0];
      len = host_mode_cstr_len(text);
    }
  }
  return syntax_detect_effective(path, e->title, text, len);
}

SyntaxLang host_view_buffer_syntax_language(const ServiceView *v) {
  const char *path;
  const char *text = NULL;
  size_t len = 0;

  if (!v)
    return SYN_LANG_PLAIN;
  path = v->buffer_name ? v->buffer_name : "";
  if (v->first_line) {
    text = v->first_line;
    len = host_mode_cstr_len(text);
  }
  else if (v->has_buffer_text && v->buffer_text) {
    text = v->buffer_text;
    len = host_mode_cstr_len(text);
  }
  return syntax_detect_effective(path, NULL, text, len);
}

SyntaxLang host_core_syntax_language(Host *h) {
  const char *name;
  const char *text;
  size_t len;

  if (!h || !h->core || slice_current_index(h->core) < 0)
    return SYN_LANG_PLAIN;
  name = slice_current_name(h->core);
  text = slice_current_text(h->core);
  len = host_mode_cstr_len(text);
  return syntax_detect_effective(name, NULL, text, len);
}

/* ---------- Bred ext/outline native Outline mode ----------
 * Heading decorators mirror ext/outline/outline.mjs (line colors by star
 * run length): 6+ -> syntax5/orange (SYN_FUNCTION), 4 -> syntax4/yellow
 * (SYN_CONSTANT), 3 -> syntax0/green (SYN_STRING), 2 -> syntax1/cyan
 * (SYN_KEYWORD), 1 -> syntax3/violet (SYN_NUMBER). Bred has no 5-star
 * decorator regex, so 5-star headings keep the default text color (exact
 * oracle parity, pinned by tests). */
int host_outline_override_get(const Host *h, const char *key) {
  int i;

  if (!h || !key || !key[0])
    return -1;
  for (i = 0; i < h->outline_override_count &&
              i < HOST_OUTLINE_OVERRIDE_MAX; i++) {
    if (strcmp(h->outline_overrides[i].key, key) == 0)
      return h->outline_overrides[i].enabled ? 1 : 0;
  }
  return -1;
}

static int host_outline_js_space(const char *line, size_t len, size_t pos) {
  unsigned char c;
  unsigned char a;
  unsigned char b;

  if (!line || pos >= len)
    return 0;
  c = (unsigned char)line[pos];
  if (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' ||
      c == '\v')
    return 1;
  if (c == 0xc2 && pos + 1 < len && (unsigned char)line[pos + 1] == 0xa0)
    return 1;
  if (c == 0xe1 && pos + 2 < len && (unsigned char)line[pos + 1] == 0x9a &&
      (unsigned char)line[pos + 2] == 0x80)
    return 1;
  if (c == 0xe2 && pos + 2 < len) {
    a = (unsigned char)line[pos + 1];
    b = (unsigned char)line[pos + 2];
    if (a == 0x80 && ((b >= 0x80 && b <= 0x8a) || b == 0xa8 || b == 0xa9 ||
                      b == 0xaf))
      return 1;
    if (a == 0x81 && b == 0x9f)
      return 1;
  }
  if (c == 0xe3 && pos + 2 < len && (unsigned char)line[pos + 1] == 0x80 &&
      (unsigned char)line[pos + 2] == 0x80)
    return 1;
  if (c == 0xef && pos + 2 < len && (unsigned char)line[pos + 1] == 0xbb &&
      (unsigned char)line[pos + 2] == 0xbf)
    return 1;
  return 0;
}

int host_outline_heading_class(const char *line, size_t len) {
  size_t stars = 0;

  if (!line)
    return -1;
  while (stars < len && line[stars] == '*')
    stars++;
  if (stars == 0)
    return -1;
  if (stars >= 6)
    return SYN_FUNCTION;
  if (stars == 5)
    return -1;
  if (!host_outline_js_space(line, len, stars))
    return -1;
  switch (stars) {
  case 4:
    return SYN_CONSTANT;
  case 3:
    return SYN_STRING;
  case 2:
    return SYN_KEYWORD;
  case 1:
    return SYN_NUMBER;
  default:
    return -1;
  }
}

int host_outline_line_color(const Host *h, const char *line, size_t len,
                            HostColor *out) {
  int cls = host_outline_heading_class(line, len);

  if (cls < 0 || cls >= SYN_CLASS_COUNT)
    return 0;
  if (out)
    *out = syntax_class_color(h, cls);
  return 1;
}

SyntaxLang host_entry_effective_language(const Host *h,
                                         const ServiceViewEntry *e) {
  SyntaxLang base = host_entry_syntax_language(e);
  char key[HOST_RULER_KEY_CAP];
  int ov;

  if (!h || !e || !host_entry_is_editable(e) || !e->id || !e->id[0])
    return base;
  snprintf(key, sizeof(key), "svc:%s", e->id);
  ov = host_outline_override_get(h, key);
  if (ov == 1)
    return SYN_LANG_OUTLINE;
  if (ov == 0 && base == SYN_LANG_OUTLINE)
    return SYN_LANG_PLAIN;
  return base;
}

SyntaxLang host_view_buffer_effective_language(const Host *h,
                                               const ServiceView *v) {
  SyntaxLang base = host_view_buffer_syntax_language(v);
  char key[HOST_RULER_KEY_CAP];
  int ov;

  if (!h || !v || !v->buffer_name || !v->buffer_name[0])
    return base;
  snprintf(key, sizeof(key), "svc:%s", v->buffer_name);
  ov = host_outline_override_get(h, key);
  if (ov == 1)
    return SYN_LANG_OUTLINE;
  if (ov == 0 && base == SYN_LANG_OUTLINE)
    return SYN_LANG_PLAIN;
  return base;
}

SyntaxLang host_core_effective_language(Host *h) {
  SyntaxLang base = host_core_syntax_language(h);
  const char *name;
  char key[HOST_RULER_KEY_CAP];
  int ov;

  if (!h || !h->core || slice_current_index(h->core) < 0)
    return base;
  name = slice_current_name(h->core);
  snprintf(key, sizeof(key), "core:%s", name ? name : "");
  ov = host_outline_override_get(h, key);
  if (ov == 1)
    return SYN_LANG_OUTLINE;
  if (ov == 0 && base == SYN_LANG_OUTLINE)
    return SYN_LANG_PLAIN;
  return base;
}


static const char *syntax_lang_name(int lang) {
  switch (lang) {
  case SYN_LANG_PLAIN:
    return "plain";
  case SYN_LANG_GO:
    return "go";
  case SYN_LANG_C:
    return "c";
  case SYN_LANG_JS:
    return "js";
  case SYN_LANG_PYTHON:
    return "python";
  case SYN_LANG_JSON:
    return "json";
  case SYN_LANG_SHELL:
    return "shell";
  case SYN_LANG_MARKDOWN:
    return "markdown";
  case SYN_LANG_DIFF:
    return "diff";
  case SYN_LANG_SQL:
    return "sql";
  case SYN_LANG_HTML:
    return "html";
  case SYN_LANG_XML:
    return "xml";
  case SYN_LANG_MAKE:
    return "make";
  case SYN_LANG_CMAKE:
    return "cmake";
  case SYN_LANG_CSS:
    return "css";
  case SYN_LANG_MIXED:
    return "mixed";
  case SYN_LANG_OUTLINE:
    return "outline";
  default:
    return "plain";
  }
}


/* ---------- Trich-like mode/language modeline + icons ---------- */

static void host_mode_set(HostModeInfo *mi, const char *surface,
                          const char *key, const char *name,
                          const char *lang, const char *icon,
                          int kind, const char *badge) {
  if (!mi)
    return;
  memset(mi, 0, sizeof(*mi));
  mi->valid = 1;
  snprintf(mi->surface, sizeof(mi->surface), "%s", surface ? surface : "");
  snprintf(mi->mode_key, sizeof(mi->mode_key), "%s", key ? key : "text");
  snprintf(mi->mode_name, sizeof(mi->mode_name), "%s", name ? name : "Text");
  snprintf(mi->lang, sizeof(mi->lang), "%s", lang ? lang : "");
  snprintf(mi->icon_name, sizeof(mi->icon_name), "%s",
           icon ? icon : "text");
  snprintf(mi->badge, sizeof(mi->badge), "%s", badge ? badge : "");
  mi->icon_kind = kind;
}


void host_mode_from_syntax(SyntaxLang lang, const char *surface,
                                  int modified, HostModeInfo *mi) {
  const char *langname = syntax_lang_name(lang);

  switch (lang) {
  case SYN_LANG_GO:
    host_mode_set(mi, surface, "go", "Go", langname, "letter-g",
                  HOST_MODE_ICON_BADGE, "G");
    break;
  case SYN_LANG_C:
    host_mode_set(mi, surface, "c", "C", langname, "letter-c",
                  HOST_MODE_ICON_BADGE, "C");
    break;
  case SYN_LANG_JS:
    host_mode_set(mi, surface, "javascript", "Javascript", langname,
                  "javascript", HOST_MODE_ICON_BADGE, "JS");
    break;
  case SYN_LANG_PYTHON:
    host_mode_set(mi, surface, "python", "Python", langname, "python",
                  HOST_MODE_ICON_BADGE, "PY");
    break;
  case SYN_LANG_JSON:
    host_mode_set(mi, surface, "json", "Json", langname, "json",
                  HOST_MODE_ICON_BADGE, "J");
    break;
  case SYN_LANG_SHELL:
    host_mode_set(mi, surface, "shell", "Shell", langname, "shell",
                  HOST_MODE_ICON_SHELL, "");
    break;
  case SYN_LANG_MARKDOWN:
    host_mode_set(mi, surface, "markdown", "Markdown", langname,
                  "markdown", HOST_MODE_ICON_BADGE, "M");
    break;
  case SYN_LANG_DIFF:
    host_mode_set(mi, surface, "diff", "Diff", langname, "letter-d",
                  HOST_MODE_ICON_BADGE, "D");
    break;
  case SYN_LANG_SQL:
    host_mode_set(mi, surface, "sql", "Sql", langname, "letter-s",
                  HOST_MODE_ICON_BADGE, "S");
    break;
  case SYN_LANG_HTML:
    host_mode_set(mi, surface, "html", "Html", langname, "html",
                  HOST_MODE_ICON_BADGE, "H");
    break;
  case SYN_LANG_XML:
    host_mode_set(mi, surface, "xml", "Xml", langname, "letter-x",
                  HOST_MODE_ICON_BADGE, "X");
    break;
  case SYN_LANG_MAKE:
    host_mode_set(mi, surface, "makefile", "Makefile", langname,
                  "letter-m", HOST_MODE_ICON_BADGE, "M");
    break;
  case SYN_LANG_CMAKE:
    host_mode_set(mi, surface, "cmake", "Cmake", langname, "letter-c",
                  HOST_MODE_ICON_BADGE, "C");
    break;
  case SYN_LANG_CSS:
    host_mode_set(mi, surface, "css", "CSS", langname, "css",
                  HOST_MODE_ICON_BADGE, "CS");
    break;
  case SYN_LANG_MIXED:
    host_mode_set(mi, surface, "mixed", "Mixed", langname, "text",
                  HOST_MODE_ICON_TEXT, "");
    break;
  case SYN_LANG_OUTLINE:
    host_mode_set(mi, surface, "outline", "Outline", langname, "letter-o",
                  HOST_MODE_ICON_BADGE, "O");
    break;
  case SYN_LANG_PLAIN:
  default:
    host_mode_set(mi, surface, "text", "Text", langname, "text",
                  HOST_MODE_ICON_TEXT, "");
    break;
  }
  if (mi)
    mi->modified = modified ? 1 : 0;
}


/* Derive additive output view busy/exit/error state from existing service
 * snapshot fields. Error text is bounded, control-free and credential-marker
 * redacted by host_close_buffer_safe_target (never raw tokens/secrets). */
static void host_output_fill_status(const ServiceViewEntry *e,
                                    HostModeInfo *mi) {
  int running;
  int error;
  int has_exit;
  int code;

  if (!mi)
    return;
  mi->output = 1;
  if (!e)
    return;
  running = e->output_running ||
            (e->output_status && strcmp(e->output_status, "running") == 0);
  has_exit = e->output_has_exit_code;
  code = e->output_exit_code;
  error = (e->output_error && e->output_error[0]) ||
          (e->output_status && strcmp(e->output_status, "error") == 0);
  mi->output_running = running ? 1 : 0;
  mi->output_has_exit = has_exit ? 1 : 0;
  mi->output_exit_code = code;
  mi->output_error = error ? 1 : 0;
  if (running) {
    snprintf(mi->output_state, sizeof(mi->output_state), "%s", "busy");
    snprintf(mi->output_icon, sizeof(mi->output_icon), "%s", "wave");
    snprintf(mi->output_status_text, sizeof(mi->output_status_text), "%s",
             "BUSY");
    snprintf(mi->output_modeline, sizeof(mi->output_modeline), "%s",
             "busy");
  }
  else if (error) {
    char msg[120];

    host_close_buffer_safe_target(
        e->output_error && e->output_error[0] ? e->output_error : "",
        msg, sizeof(msg));
    snprintf(mi->output_state, sizeof(mi->output_state), "%s", "error");
    snprintf(mi->output_icon, sizeof(mi->output_icon), "%s", "skull");
    if (msg[0])
      snprintf(mi->output_status_text, sizeof(mi->output_status_text),
               "ERR %s", msg);
    else
      snprintf(mi->output_status_text, sizeof(mi->output_status_text), "%s",
               "ERR");
    snprintf(mi->output_modeline, sizeof(mi->output_modeline), "%s",
             "exit err");
  }
  else if (has_exit) {
    snprintf(mi->output_state, sizeof(mi->output_state), "%s", "exit");
    snprintf(mi->output_icon, sizeof(mi->output_icon), "%s",
             code == 0 ? "check" : "cross");
    snprintf(mi->output_status_text, sizeof(mi->output_status_text), "%d",
             code);
    snprintf(mi->output_modeline, sizeof(mi->output_modeline), "exit %d",
             code);
  }
  else {
    snprintf(mi->output_state, sizeof(mi->output_state), "%s", "unknown");
    snprintf(mi->output_icon, sizeof(mi->output_icon), "%s", "question");
    snprintf(mi->output_status_text, sizeof(mi->output_status_text), "%s",
             "?");
    snprintf(mi->output_modeline, sizeof(mi->output_modeline), "%s",
             "exit ?");
  }
}


void host_mode_info_for_entry_ctx(const Host *h,
                                  const ServiceViewEntry *e,
                                  HostModeInfo *mi) {
  if (!mi)
    return;
  memset(mi, 0, sizeof(*mi));
  if (!e)
    return;
  if (host_entry_is_dir(e)) {
    host_mode_set(mi, "dir", "dir", "Dir", "", "dir",
                  HOST_MODE_ICON_DIR, "");
    return;
  }
  if (host_entry_is_code(e)) {
    host_mode_set(mi, "code", "code", "Code", "", "robot",
                  HOST_MODE_ICON_ROBOT, "");
    return;
  }
  {
    const char *as = host_apt_surface(e);

    if (as) {
      if (strcmp(as, "apt-search") == 0)
        host_mode_set(mi, as, "apt-search", "Apt Search Result", "", "shell",
                      HOST_MODE_ICON_SHELL, "");
      else if (strcmp(as, "apt-info") == 0)
        host_mode_set(mi, as, "apt-info", "Apt Info", "", "shell",
                      HOST_MODE_ICON_SHELL, "");
      else if (strcmp(as, "apt-contents") == 0)
        host_mode_set(mi, as, "apt-contents", "Apt Contents", "", "shell",
                      HOST_MODE_ICON_SHELL, "");
      else if (strcmp(as, "apt-install") == 0)
        host_mode_set(mi, as, "apt-install", "Apt Install", "", "shell",
                      HOST_MODE_ICON_SHELL, "");
      else
        host_mode_set(mi, as, "apt-remove", "Apt Remove", "", "shell",
                      HOST_MODE_ICON_SHELL, "");
      host_output_fill_status(e, mi);
      return;
    }
  }
  if (host_entry_is_output(e)) {
    int compile = (e->surface && strcmp(e->surface, "compile") == 0) ||
                  (e->output_kind && strcmp(e->output_kind, "compile") == 0);

    if (compile)
      host_mode_set(mi, "output", "compile", "Compile", "", "shell",
                    HOST_MODE_ICON_SHELL, "");
    else
      host_mode_set(mi, "output", "shell", "Shell", "shell", "shell",
                    HOST_MODE_ICON_SHELL, "");
    host_output_fill_status(e, mi);
    return;
  }
  if (host_entry_is_processes(e)) {
    host_mode_set(mi, "processes", "top", "Top", "", "text",
                  HOST_MODE_ICON_TEXT, "");
    return;
  }
  if (host_entry_is_markdown(e)) {
    host_mode_set(mi, "markdown", "rich", "Rich", "markdown", "markdown",
                  HOST_MODE_ICON_BADGE, "M");
    return;
  }
  if (host_entry_is_compare(e)) {
    host_mode_set(mi, "compare", "patch", "Patch", "diff", "text",
                  HOST_MODE_ICON_BADGE, "P");
    return;
  }
  if (e->has_builtin && e->builtin_surface) {
    int dk = host_special_kind_for_surface(e->builtin_surface);

    switch (dk) {
    case HOST_SPECIAL_VIEW_ABOUT:
      host_mode_set(mi, "about", "about", "About", "", "text",
                    HOST_MODE_ICON_BADGE, "A");
      return;
    case HOST_SPECIAL_VIEW_OPTIONS:
      /* Same procedural cog as the top-bar Options button. */
      host_mode_set(mi, "options", "options", "Options", "", "options",
                    HOST_MODE_ICON_OPTIONS, "");
      return;
    case HOST_SPECIAL_VIEW_SAMPLES:
      host_mode_set(mi, "samples", "samples", "Samples", "", "text",
                    HOST_MODE_ICON_BADGE, "S");
      return;
    case HOST_SPECIAL_VIEW_MAN:
      host_mode_set(mi, "man", "man", "Man", "", "text",
                    HOST_MODE_ICON_BADGE, "M");
      return;
    case HOST_SPECIAL_VIEW_BUFFERS:
      host_mode_set(mi, "buffers", "buffers", "Buffers", "", "text",
                    HOST_MODE_ICON_BADGE, "B");
      return;
    case HOST_SPECIAL_VIEW_DESCRIBE:
      host_mode_set(mi, "describe", "describe", "Describe Buffer", "", "text",
                    HOST_MODE_ICON_BADGE, "D");
      return;
    case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
      host_mode_set(mi, "describe-command", "describe-command",
                    "Describe Cmd", "", "text", HOST_MODE_ICON_BADGE, "C");
      return;
    case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
      host_mode_set(mi, "describe-bindings", "describe-bindings",
                    "Key Bindings", "", "text", HOST_MODE_ICON_BADGE, "K");
      return;
    case HOST_SPECIAL_VIEW_MESSAGES:
      host_mode_set(mi, "messages", "messages", "Messages", "", "text",
                    HOST_MODE_ICON_BADGE, "N");
      return;
    case HOST_SPECIAL_VIEW_VC:
      host_mode_set(mi, "vc", "vc", "VC", "", "text",
                    HOST_MODE_ICON_BADGE, "V");
      return;
    case HOST_SPECIAL_VIEW_SEARCH:
      host_mode_set(mi, "search", "search", "Search", "", "text",
                    HOST_MODE_ICON_BADGE, "S");
      return;
    case HOST_SPECIAL_VIEW_DOCKER:
      host_mode_set(mi, "docker", "docker", "Docker", "", "text",
                    HOST_MODE_ICON_BADGE, "D");
      return;
    case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
      host_mode_set(mi, "docker-details", "docker-details",
                    "Docker Details", "", "text", HOST_MODE_ICON_BADGE, "D");
      return;
    case HOST_SPECIAL_VIEW_TEST_BUF:
      host_mode_set(mi, "testbuf", "testbuf", "Test Buf", "", "text",
                    HOST_MODE_ICON_BADGE, "T");
      return;
    case HOST_SPECIAL_VIEW_CODE_SESSIONS:
      host_mode_set(mi, "code-sessions", "code-sessions", "Code Sessions",
                    "", "text", HOST_MODE_ICON_BADGE, "C");
      return;
    case HOST_SPECIAL_VIEW_CODE_NEW:
      host_mode_set(mi, "code-new", "code-new", "New Code Session", "",
                    "robot", HOST_MODE_ICON_ROBOT, "");
      return;
    case HOST_SPECIAL_VIEW_ATTENTION:
      host_mode_set(mi, "attention", "attention", "Code Overview", "",
                    "code-overview", HOST_MODE_ICON_CODE_OVERVIEW, "");
      return;
    default:
      break;
    }
  }
  if (host_entry_is_editable(e)) {
    host_mode_from_syntax(host_entry_effective_language(h, e),
                          "editable", e->modified ? 1 : 0, mi);
    return;
  }
  host_mode_set(mi, e->surface ? e->surface : "view", "view", "View", "",
                "text", HOST_MODE_ICON_TEXT, "");
}

void host_mode_info_for_entry(const ServiceViewEntry *e,
                                     HostModeInfo *mi) {
  host_mode_info_for_entry_ctx(NULL, e, mi);
}


int host_mode_info_current(Host *h, HostModeInfo *mi,
                                  const ServiceViewEntry **out_entry,
                                  const ServicePane **out_pane) {
  if (out_entry)
    *out_entry = NULL;
  if (out_pane)
    *out_pane = NULL;
  if (mi)
    memset(mi, 0, sizeof(*mi));
  if (!h)
    return 0;
  if (host_utility_mode_info(h, NULL, mi))
    return 1;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p;
    const ServiceViewEntry *e;

    if (!v)
      return 0;
    p = service_active_pane(v);
    e = service_active_entry(v);
    if (e) {
      host_mode_info_for_entry_ctx(h, e, mi);
    }
    else if (v->n_panes == 0 && v->has_buffer) {
      host_mode_from_syntax(host_view_buffer_effective_language(h, v),
                            "editable", v->modified ? 1 : 0, mi);
    }
    else
      return 0;
    if (out_entry)
      *out_entry = e;
    if (out_pane)
      *out_pane = p;
    return 1;
  }
  if (h->core && host_test_buf_active(h)) {
    host_mode_set(mi, "testbuf", "testbuf", "Test Buf", "", "text",
                  HOST_MODE_ICON_BADGE, "T");
    return 1;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    int modified = slice_current_modified(h->core) ? 1 : 0;

    host_mode_from_syntax(host_core_effective_language(h), "core",
                          modified, mi);
    return 1;
  }
  return 0;
}


int host_mode_info_for_service_pane_with_host(const Host *h,
                                              const ServiceView *v,
                                              const ServicePane *p,
                                              HostModeInfo *mi,
                                              int *out_focused) {
  const ServiceViewEntry *e;

  if (out_focused)
    *out_focused = 0;
  if (mi)
    memset(mi, 0, sizeof(*mi));
  if (!v || !p)
    return 0;
  if (out_focused)
    *out_focused = p->id && v->active_pane &&
                   strcmp(p->id, v->active_pane) == 0 ? 1 : 0;
  e = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (e) {
    host_mode_info_for_entry_ctx(h, e, mi);
    return mi && mi->valid ? 1 : 0;
  }
  if (v->n_panes == 0 && v->has_buffer) {
    host_mode_from_syntax(host_view_buffer_effective_language(h, v),
                          "editable", v->modified ? 1 : 0, mi);
    return mi && mi->valid ? 1 : 0;
  }
  return 0;
}

int host_mode_info_for_service_pane(const ServiceView *v,
                                    const ServicePane *p,
                                    HostModeInfo *mi, int *out_focused) {
  return host_mode_info_for_service_pane_with_host(NULL, v, p, mi,
                                                   out_focused);
}


/* Execute/Describe-command overlays are pane-local transient buffers with no
 * service entry of their own; while focused they own the pane modeline title
 * instead of writing it into the top echo bar. */
static int host_execute_modeline_override(const Host *h, int focused,
                                          HostModeInfo *mi, char *label,
                                          size_t label_cap) {
  int dcmd;

  if (!h || !focused || !host_prompt_is_execute_picker(h))
    return 0;
  dcmd = strcmp(h->host_prompt_kind, "describe-command") == 0;
  if (mi) {
    if (dcmd)
      host_mode_set(mi, "execute", "describe-command", "Describe Cmd", "",
                    "text", HOST_MODE_ICON_BADGE, "C");
    else
      host_mode_set(mi, "execute", "execute", "Execute", "", "text",
                    HOST_MODE_ICON_BADGE, "X");
  }
  if (label && label_cap > 0)
    snprintf(label, label_cap, "%s", dcmd ? "Describe Command" : "Execute");
  return 1;
}


/* Host-local utility overlays (Describe Key / ASCII / Calendar) own the pane
 * modeline completely: no underlying Code controls/save state/dir/busy. */
static int host_utility_mode_info(const Host *h, const ServicePane *p,
                                  HostModeInfo *mi) {
  const char *label = host_utility_modeline_label(h, p);

  if (!label)
    return 0;
  if (!mi)
    return 1;
  if (strcmp(label, "ASCII") == 0)
    host_mode_set(mi, "ascii", "ascii", "ASCII", "", "text",
                  HOST_MODE_ICON_BADGE, "A");
  else if (strcmp(label, "Calendar") == 0)
    host_mode_set(mi, "calendar", "calendar", "Calendar", "", "text",
                  HOST_MODE_ICON_BADGE, "C");
  else if (strcmp(label, "Cuts") == 0)
    host_mode_set(mi, "cuts", "cuts", "Cuts", "", "text",
                  HOST_MODE_ICON_BADGE, "C");
  else
    host_mode_set(mi, "describe-key", "describe key", "Describe Key", "",
                  "text", HOST_MODE_ICON_BADGE, "D");
  return 1;
}

/* Host-aware pane mode-info lookup used by render/log/hash paths so an active
 * Execute or utility overlay is reflected in the focused pane's modeline. */
static int host_mode_info_for_service_pane_ctx(const Host *h,
                                               const ServiceView *v,
                                               const ServicePane *p,
                                               HostModeInfo *mi,
                                               int *out_focused) {
  int ok = host_mode_info_for_service_pane_with_host(h, v, p, mi,
                                                     out_focused);
  int focused = 0;

  if (!h || !v || !p)
    return ok;
  focused = p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0;
  if (host_utility_mode_info(h, p, mi)) {
    if (out_focused)
      *out_focused = focused;
    return 1;
  }
  if (ok) {
    HostModeInfo omi;

    if (host_execute_modeline_override(h, focused, &omi, NULL, 0) && mi)
      *mi = omi;
  }
  if (out_focused)
    *out_focused = focused;
  return ok;
}


/* Bounded UTF-8-safe, control-free modeline text (mode name + buffer title/
 * name) so narrow panes truncate cleanly and logs/PPM never carry controls. */
static void host_modeline_append_text(char *out, size_t cap, size_t *used,
                                      const char *src, size_t max_bytes) {
  const unsigned char *p = (const unsigned char *)(src ? src : "");

  if (!out || !used || cap == 0)
    return;
  while (*p && *used + 1 < cap && *used < max_bytes) {
    unsigned char c = *p;
    size_t seq = 1;
    size_t i;

    if (c < 0x20 || c == 0x7f) {
      p++;
      continue;
    }
    if ((c & 0xe0) == 0xc0)
      seq = 2;
    else if ((c & 0xf0) == 0xe0)
      seq = 3;
    else if ((c & 0xf8) == 0xf0)
      seq = 4;
    if (*used + seq >= cap || *used + seq > max_bytes)
      break;
    for (i = 1; i < seq; i++) {
      if ((p[i] & 0xc0) != 0x80) {
        seq = 1;
        break;
      }
    }
    if (seq == 1 && c >= 0x80) {
      p++;
      continue;
    }
    if (seq > 1 && p[seq] == 0)
      break;
    memcpy(out + *used, p, seq);
    *used += seq;
    p += seq;
  }
  out[*used] = '\0';
}


static const char *host_dir_short_home(const char *raw, char *out,
                                       size_t cap);

/* File-backed editable modeline surfaces carry a buffer path in their entry
 * name/title. Service per-pane/legacy entries use "editable"/"service"; the
 * core/no-service path uses "core". Non-file views (Dir/Code/Markdown/output/
 * special/utility) keep their existing labels verbatim. */
static int host_modeline_file_backed_surface(const HostModeInfo *mi) {
  if (!mi || !mi->valid || !mi->surface[0])
    return 0;
  return strcmp(mi->surface, "editable") == 0 ||
         strcmp(mi->surface, "core") == 0 ||
         strcmp(mi->surface, "service") == 0;
}

/* Basename for file-backed editable labels only. Root ("/") and trailing
 * slash/empty segments fall back to the existing label unchanged. */
static const char *host_modeline_basename(const char *name) {
  const char *slash;

  if (!name || !name[0])
    return name ? name : "";
  slash = strrchr(name, '/');
  if (!slash || !slash[1])
    return name;
  return slash + 1;
}

/* Remove visible mode-name text from the modeline label: only the buffer
 * name/title remains (mode_key/mode_name/icon metadata stay in logs/icons).
 * For editable file-backed buffers only the basename is shown on the left;
 * the right-side modeline dir link still carries the directory. */
void host_modeline_label(const HostModeInfo *mi, const char *name, char *out,
                         size_t cap) {
  const char *orig = name ? name : "";
  const char *p = orig;
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!mi || !mi->valid)
    return;
  /* Strip a leading "<mode_name>:"/"<mode_name> " service title prefix so
   * visible modelines never start with Text/Dir/Code/Rich/... mode names. */
  if (mi->mode_name[0]) {
    size_t ml = strlen(mi->mode_name);

    if (ml > 0 && strncasecmp(p, mi->mode_name, ml) == 0) {
      const char *q = p + ml;

      if (*q == ':') {
        q++;
        while (*q == ' ')
          q++;
        p = q;
      }
      else if (*q == ' ' || *q == '\t') {
        while (*q == ' ' || *q == '\t')
          q++;
        p = q;
      }
    }
  }
  /* A built-in view whose title equals its mode name (Buffers/Options/...)
   * keeps the full title in the modeline instead of stripping to empty. */
  if (!p[0] && orig[0])
    p = orig;
  if (p[0] && host_modeline_file_backed_surface(mi))
    p = host_modeline_basename(p);
  if (p[0] && cap > 1)
    host_modeline_append_text(out, cap, &used, p, 200);
}

/* Bounded, control-free, home-shortened modeline directory text for
 * editable buffers, Code/Code-new views, and the Code Overview built-in. */
int host_modeline_dir_text(const Host *h, const ServiceViewEntry *e,
                           char *out, size_t cap) {
  char raw[4096];
  char abs[4096];
  char shortp[4096];
  size_t used = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!e || (!host_entry_is_text_editable(e) && !host_entry_is_output(e) &&
             !host_entry_is_code(e) && !host_entry_is_code_new(e) &&
             !host_entry_is_code_overview(e)))
    return 0;
  raw[0] = '\0';
  (void)host_entry_current_dir(h, e, raw, sizeof(raw));
  if (!raw[0])
    return 0;
  if (host_current_dir_abs(h, raw, abs, sizeof(abs)) == 0 && abs[0] == '/')
    snprintf(raw, sizeof(raw), "%s", abs);
  host_dir_short_home(raw, shortp, sizeof(shortp));
  host_modeline_append_text(out, cap, &used, shortp, cap > 1 ? cap - 1 : 0);
  return out[0] ? 1 : 0;
}

/* Core/no-service editable fallback directory follows existing cwd rules
 * (--work/launch cwd) and the same home shortening/bounded text. */
int host_modeline_core_dir_text(const Host *h, char *out, size_t cap) {
  char raw[4096];
  char shortp[4096];
  char cwd[4096];
  const char *src = NULL;
  size_t used = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!h)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (!v || v->n_panes != 0 || !v->has_buffer)
      return 0;
    if (!host_active_current_dir(h, raw, sizeof(raw)) || !raw[0]) {
      if (h->opt.work_dir && h->opt.work_dir[0] == '/')
        snprintf(raw, sizeof(raw), "%s", h->opt.work_dir);
      else if (h->launch_cwd[0])
        snprintf(raw, sizeof(raw), "%s", h->launch_cwd);
      else if (getcwd(cwd, sizeof(cwd)))
        snprintf(raw, sizeof(raw), "%s", cwd);
      else
        return 0;
    }
  }
  else {
    if (!h->core || slice_current_index(h->core) < 0 ||
        host_special_on_active_pane(h))
      return 0;
    if (h->opt.work_dir && h->opt.work_dir[0] == '/')
      src = h->opt.work_dir;
    else if (h->launch_cwd[0])
      src = h->launch_cwd;
    else if (getcwd(cwd, sizeof(cwd)))
      src = cwd;
    if (!src || !src[0])
      return 0;
    snprintf(raw, sizeof(raw), "%s", src);
  }
  host_dir_short_home(raw, shortp, sizeof(shortp));
  host_modeline_append_text(out, cap, &used, shortp, cap > 1 ? cap - 1 : 0);
  return out[0] ? 1 : 0;
}

/* Keep the rightmost path tail readable when the right-side directory region
 * is narrower than the full display text. UTF-8 codepoint-safe, adds a leading
 * ellipsis when truncated and at least two cells fit. */
static int host_modeline_fit_tail(const char *raw, int max_cols, char *out,
                                  size_t cap) {
  typedef struct {
    size_t off;
    int cols;
  } MlCp;
  MlCp cps[512];
  size_t len = raw ? strlen(raw) : 0;
  size_t pos = 0;
  int n = 0;
  int total = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!raw || !raw[0] || max_cols <= 0)
    return 0;
  while (pos < len && n < (int)(sizeof(cps) / sizeof(cps[0]))) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(raw, len, pos, &cp, &valid);
    int w;

    if (step == 0)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    cps[n].off = pos;
    cps[n].cols = w;
    n++;
    total += w;
    pos += step;
  }
  if (total <= max_cols) {
    snprintf(out, cap, "%s", raw);
    return total;
  }
  {
    int reserve = max_cols >= 2 ? 1 : 0;
    int avail = max_cols - reserve;
    int used = 0;
    int start = n;

    while (start > 0 && used + cps[start - 1].cols <= avail) {
      start--;
      used += cps[start].cols;
    }
    if (start >= n)
      return 0;
    if (reserve)
      snprintf(out, cap, "\xe2\x80\xa6" "%s", raw + cps[start].off);
    else
      snprintf(out, cap, "%s", raw + cps[start].off);
    return used + reserve;
  }
}

int host_path_dir_fit_tail(const char *raw, int max_cols, char *out,
                           size_t cap) {
  return host_modeline_fit_tail(raw, max_cols, out, cap);
}

/* Todo 170: editable/core modeline right-dir per-segment link helpers. The
 * display text keeps the existing home-shortened form; every non-empty path
 * component including the leading "~" (link to HOME) is a clickable span whose
 * absolute target is derived from the normalized absolute directory.
 * Separators and the tail-fit ellipsis stay non-link text. */
typedef HostPathDirTok HostMlDirTok;

static int host_ml_dir_fit_window(const char *disp, int max_cols,
                                  int *out_vis_start, int *out_ellipsis,
                                  int *out_vis_cols) {
  typedef struct {
    int cols;
  } HostMlCp;
  HostMlCp cps[512];
  size_t len = disp ? strlen(disp) : 0;
  size_t pos = 0;
  int n = 0;
  int total = 0;
  int reserve;
  int avail;
  int used = 0;
  int start;

  if (!disp || !disp[0] || max_cols <= 0)
    return 0;
  while (pos < len && n < (int)(sizeof(cps) / sizeof(cps[0]))) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(disp, len, pos, &cp, &valid);
    int w;

    if (step == 0)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    cps[n++].cols = w;
    total += w;
    pos += step;
  }
  if (total <= max_cols) {
    if (out_vis_start)
      *out_vis_start = 0;
    if (out_ellipsis)
      *out_ellipsis = 0;
    if (out_vis_cols)
      *out_vis_cols = total;
    return 1;
  }
  reserve = max_cols >= 2 ? 1 : 0;
  avail = max_cols - reserve;
  start = n;
  while (start > 0 && used + cps[start - 1].cols <= avail) {
    start--;
    used += cps[start].cols;
  }
  if (start >= n)
    return 0;
  if (out_vis_start)
    *out_vis_start = total - used;
  if (out_ellipsis)
    *out_ellipsis = reserve;
  if (out_vis_cols)
    *out_vis_cols = used;
  return 1;
}

int host_path_dir_fit_window(const char *disp, int max_cols,
                             int *out_vis_start, int *out_ellipsis,
                             int *out_vis_cols) {
  return host_ml_dir_fit_window(disp, max_cols, out_vis_start, out_ellipsis,
                                out_vis_cols);
}

static int host_ml_dir_tokens(const char *disp, HostMlDirTok *toks,
                              int max_toks, int *out_count) {
  size_t len;
  size_t pos = 0;
  int col = 0;
  int n = 0;

  if (out_count)
    *out_count = 0;
  if (!disp || !disp[0] || host_file_path_has_control(disp))
    return 0;
  if (disp[0] == '~' && disp[1] != '/' && disp[1] != '\0')
    return 0;
  len = strlen(disp);
  while (pos < len) {
    int tstart_col;
    size_t tstart;

    if (disp[pos] == '/') {
      pos++;
      col++;
      continue;
    }
    tstart = pos;
    tstart_col = col;
    while (pos < len && disp[pos] != '/') {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(disp, len, pos, &cp, &valid);
      int w;

      if (step == 0)
        break;
      w = host_cp_display_width(cp, valid);
      if (w < 0)
        w = 0;
      col += w;
      pos += step;
    }
    if (n >= max_toks)
      return 0;
    toks[n].start = tstart_col;
    toks[n].width = col - tstart_col;
    toks[n].is_home = (n == 0 && pos - tstart == 1 && disp[tstart] == '~');
    n++;
  }
  if (out_count)
    *out_count = n;
  return 1;
}

int host_path_dir_tokens(const char *disp, HostPathDirTok *toks,
                         int max_toks, int *out_count) {
  return host_ml_dir_tokens(disp, toks, max_toks, out_count);
}

int host_path_dir_segments(const char *disp, int max_cols,
                           int *out_fit_cols, int *out_start, int *out_width,
                           int *out_tok, int max_segs, int *out_count) {
  HostPathDirTok toks[HOST_MODELINE_DIR_MAX_SEGS];
  int ntoks = 0;
  int vis_start = 0;
  int ellipsis = 0;
  int vis_cols = 0;
  int nseg = 0;
  int i;

  if (out_fit_cols)
    *out_fit_cols = 0;
  if (out_count)
    *out_count = 0;
  if (!disp || !disp[0] || max_cols <= 0 || max_segs <= 0 || !out_start ||
      !out_width || !out_tok)
    return 0;
  if (!host_ml_dir_fit_window(disp, max_cols, &vis_start, &ellipsis,
                              &vis_cols))
    return 0;
  if (out_fit_cols)
    *out_fit_cols = vis_cols + ellipsis;
  if (!host_ml_dir_tokens(disp, toks, HOST_MODELINE_DIR_MAX_SEGS, &ntoks))
    return 0;
  for (i = 0; i < ntoks; i++) {
    int ts;
    int te;
    int rs;
    int re;

    if (toks[i].width <= 0)
      continue;
    ts = toks[i].start > vis_start ? toks[i].start : vis_start;
    te = toks[i].start + toks[i].width;
    if (te > vis_start + vis_cols)
      te = vis_start + vis_cols;
    if (te <= ts)
      continue;
    rs = ellipsis + (ts - vis_start);
    re = ellipsis + (te - vis_start);
    if (re <= rs || nseg >= max_segs)
      continue;
    out_start[nseg] = rs;
    out_width[nseg] = re - rs;
    out_tok[nseg] = i;
    nseg++;
  }
  if (out_count)
    *out_count = nseg;
  return 1;
}

static void host_modeline_dir_spans(const char *disp, int max_cols,
                                    HostModelineGeom *g,
                                    int *out_fit_cols) {
  if (out_fit_cols)
    *out_fit_cols = 0;
  if (!g)
    return;
  g->dir_seg_count = 0;
  g->dir_seg_hover = -1;
  if (!disp || !disp[0] || max_cols <= 0)
    return;
  (void)host_path_dir_segments(disp, max_cols, out_fit_cols,
                               g->dir_seg_start, g->dir_seg_width,
                               g->dir_seg_tok, HOST_MODELINE_DIR_MAX_SEGS,
                               &g->dir_seg_count);
}

static int host_modeline_dir_hover_seg(const Host *h,
                                       const HostModelineGeom *g) {
  int s;
  int bx;
  int by;
  int col;
  int i;

  if (!h || !g || g->dir_seg_count <= 0 || !h->pointer_in ||
      h->cell_w <= 0.0 || g->dir_w <= 0 || g->dir_h <= 0)
    return -1;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  if (by < g->dir_y || by >= g->dir_y + g->dir_h ||
      bx < g->dir_x || bx >= g->dir_x + g->dir_w)
    return -1;
  col = (int)floor(((double)bx - (double)g->dir_x) / h->cell_w);
  for (i = 0; i < g->dir_seg_count; i++) {
    if (col >= g->dir_seg_start[i] &&
        col < g->dir_seg_start[i] + g->dir_seg_width[i])
      return i;
  }
  return -1;
}

static int host_modeline_dir_abs_for(const Host *h,
                                     const ServiceViewEntry *e, int core,
                                     char *out, size_t cap) {
  char raw[4096];
  char abs[4096];
  char cwd[4096];

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!h)
    return 0;
  raw[0] = '\0';
  if (core || !e) {
    if (h->svc) {
      const ServiceView *v = service_client_view(h->svc);

      if (!v || v->n_panes != 0 || !v->has_buffer)
        return 0;
      if (!host_active_current_dir(h, raw, sizeof(raw)) || !raw[0]) {
        if (h->opt.work_dir && h->opt.work_dir[0] == '/')
          snprintf(raw, sizeof(raw), "%s", h->opt.work_dir);
        else if (h->launch_cwd[0])
          snprintf(raw, sizeof(raw), "%s", h->launch_cwd);
        else if (getcwd(cwd, sizeof(cwd)))
          snprintf(raw, sizeof(raw), "%s", cwd);
        else
          return 0;
      }
    }
    else {
      if (!h->core || slice_current_index(h->core) < 0 ||
          host_special_on_active_pane(h))
        return 0;
      if (h->opt.work_dir && h->opt.work_dir[0] == '/')
        snprintf(raw, sizeof(raw), "%s", h->opt.work_dir);
      else if (h->launch_cwd[0])
        snprintf(raw, sizeof(raw), "%s", h->launch_cwd);
      else if (getcwd(cwd, sizeof(cwd)))
        snprintf(raw, sizeof(raw), "%s", cwd);
      else
        return 0;
    }
  }
  else {
    if (!host_entry_is_text_editable(e) && !host_entry_is_code(e) &&
        !host_entry_is_code_new(e) && !host_entry_is_code_overview(e))
      return 0;
    (void)host_entry_current_dir(h, e, raw, sizeof(raw));
    if (!raw[0])
      return 0;
  }
  (void)host_current_dir_abs(h, raw, abs, sizeof(abs));
  if (abs[0] != '/' || host_file_path_has_control(abs))
    return 0;
  snprintf(out, cap, "%s", abs);
  return 1;
}

static int host_modeline_dir_token_path(const char *disp, const char *abs,
                                        int tok_index, char *out,
                                        size_t cap) {
  HostMlDirTok toks[HOST_MODELINE_DIR_MAX_SEGS];
  int ntoks = 0;
  int home_marker;
  int k;
  int offset;
  int ri;
  int nraw = 0;
  int comp = 0;
  const char *p;
  size_t used = 0;

  if (!out || cap < 2 || !disp || !abs || abs[0] != '/')
    return 0;
  if (host_file_path_has_control(abs) ||
      !host_ml_dir_tokens(disp, toks, HOST_MODELINE_DIR_MAX_SEGS, &ntoks))
    return 0;
  if (tok_index < 0 || tok_index >= ntoks)
    return 0;
  home_marker = ntoks > 0 && toks[0].is_home ? 1 : 0;
  k = ntoks - home_marker;
  for (p = abs; *p;) {
    if (*p == '/') {
      p++;
      continue;
    }
    nraw++;
    while (*p && *p != '/')
      p++;
  }
  offset = nraw - k;
  if (offset < 0)
    return 0;
  if (toks[tok_index].is_home) {
    if (!home_marker || tok_index != 0)
      return 0;
    if (nraw == 0) {
      if (abs[0] == '/' && abs[1] == '\0') {
        snprintf(out, cap, "/");
        return host_dir_header_target_reason(out) == NULL;
      }
      return 0;
    }
    ri = offset - 1;
  }
  else
    ri = offset + (tok_index - home_marker);
  if (ri < 0 || ri >= nraw)
    return 0;
  out[used++] = '/';
  p = abs;
  while (*p) {
    const char *seg;

    if (*p == '/') {
      p++;
      continue;
    }
    seg = p;
    while (*p && *p != '/')
      p++;
    if (comp > 0) {
      if (used + 1 >= cap)
        return 0;
      out[used++] = '/';
    }
    if (used + (size_t)(p - seg) >= cap)
      return 0;
    memcpy(out + used, seg, (size_t)(p - seg));
    used += (size_t)(p - seg);
    if (comp == ri)
      break;
    comp++;
  }
  out[used] = '\0';
  if (out[0] != '/' || host_dir_header_target_reason(out) != NULL)
    return 0;
  return 1;
}

int host_path_dir_token_path(const char *disp, const char *abs, int tok_index,
                             char *out, size_t cap) {
  return host_modeline_dir_token_path(disp, abs, tok_index, out, cap);
}

static uint64_t host_modeline_dir_fingerprint(const char *s) {
  uint64_t h = 1469598103934665603ULL;

  while (s && *s) {
    h ^= (unsigned char)*s++;
    h *= 1099511628211ULL;
  }
  return h;
}

uint64_t host_path_dir_fingerprint(const char *s) {
  return host_modeline_dir_fingerprint(s);
}

static size_t host_ml_dir_byte_at_col(const char *fit, int col) {
  size_t len = fit ? strlen(fit) : 0;
  size_t pos = 0;
  int c = 0;

  if (col <= 0)
    return 0;
  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(fit, len, pos, &cp, &valid);
    int w;

    if (step == 0)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (c + w > col)
      return pos;
    c += w;
    pos += step;
    if (c == col)
      return pos;
  }
  return len;
}

size_t host_path_dir_byte_at_col(const char *fit, int col) {
  return host_ml_dir_byte_at_col(fit, col);
}

void host_path_dir_clean_text(const char *src, char *out, size_t cap) {
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  host_modeline_append_text(out, cap, &used, src, cap > 1 ? cap - 1 : 0);
}

/* Prefix-fit a short modeline token (busy/exit state) with a trailing
 * ellipsis when narrow panes cannot show the full value. UTF-8 safe. */
static int host_modeline_fit_head(const char *raw, int max_cols, char *out,
                                  size_t cap) {
  typedef struct {
    size_t off;
    int cols;
  } MlCp;
  MlCp cps[64];
  size_t len = raw ? strlen(raw) : 0;
  size_t pos = 0;
  int n = 0;
  int total = 0;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!raw || !raw[0] || max_cols <= 0)
    return 0;
  while (pos < len && n < (int)(sizeof(cps) / sizeof(cps[0]))) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(raw, len, pos, &cp, &valid);
    int w;

    if (step == 0)
      break;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    cps[n].off = pos;
    cps[n].cols = w;
    n++;
    total += w;
    pos += step;
  }
  if (total <= max_cols) {
    snprintf(out, cap, "%s", raw);
    return total;
  }
  {
    int reserve = max_cols >= 2 ? 1 : 0;
    int avail = max_cols - reserve;
    int used = 0;
    int count = 0;
    size_t prefix_len;
    size_t used_bytes = 0;

    while (count < n && used + cps[count].cols <= avail) {
      used += cps[count].cols;
      count++;
    }
    if (count <= 0)
      return 0;
    prefix_len = count < n ? cps[count].off : len;
    if (prefix_len + (reserve ? 3 : 0) + 1 > cap)
      return 0;
    memcpy(out, raw, prefix_len);
    used_bytes = prefix_len;
    if (reserve) {
      memcpy(out + used_bytes, "\xe2\x80\xa6", 3);
      used_bytes += 3;
    }
    out[used_bytes] = '\0';
    return used + reserve;
  }
}

int host_path_dir_fit_head(const char *raw, int max_cols, char *out,
                           size_t cap) {
  return host_modeline_fit_head(raw, max_cols, out, cap);
}

/* Right-side modeline layout: output busy/exit segment and editable directory
 * region before the close-x slot; close slot clipped to pane and hidden when
 * too narrow to avoid overlapping the left icon/save/label region. */
static void host_modeline_layout_right(const Host *h, HostModelineGeom *g,
                                       int editable, const char *dir_raw,
                                       const char *busy_raw) {
  int s;
  int close_w;
  int right_limit;
  int avail_px;

  if (!h || !g)
    return;
  s = h->scale > 0 ? h->scale : 1;
  g->dir_x = g->dir_y = g->dir_w = g->dir_h = g->dir_cols = 0;
  g->dir_seg_count = 0;
  g->dir_seg_hover = -1;
  g->close_x = g->pane_x1;
  g->close_y = g->row_y0;
  g->close_w = 0;
  g->close_h = 0;
  g->close_present = 0;
  g->busy_x = g->busy_y = g->busy_w = g->busy_h = 0;
  g->busy_cols = 0;
  close_w = host_modified_slot_px(h);
  if (close_w < 2 * s)
    close_w = (int)llround((double)HOST_ML_ICON_COLS * h->cell_w);
  if (close_w < 2)
    close_w = 2;
  if (g->pane_x1 > g->pane_x0 && g->row_y1 > g->row_y0 &&
      g->pane_x1 - HOST_MODELINE_PAD_X * s - close_w >=
          g->text_x + 2 * s) {
    g->close_present = 1;
    g->close_x = g->pane_x1 - HOST_MODELINE_PAD_X * s - close_w;
    g->close_y = g->row_y0;
    g->close_w = close_w;
    g->close_h = g->row_y1 - g->row_y0;
    if (g->close_x < g->pane_x0) {
      g->close_w -= g->pane_x0 - g->close_x;
      g->close_x = g->pane_x0;
    }
  }
  right_limit = g->close_present
                    ? g->close_x - 2 * s
                    : g->pane_x1 - (2 + HOST_MODELINE_PAD_X) * s;
  if (right_limit < g->text_x)
    right_limit = g->text_x;
  g->text_x1 = right_limit;
  if (busy_raw && busy_raw[0] && h->cell_w > 0.0) {
    int max_busy_px = right_limit - g->text_x;
    if (max_busy_px > 0) {
      int max_cols = (int)floor((double)max_busy_px / h->cell_w);
      char fit[64];
      int cols;

      if (max_cols > 0) {
        cols = host_modeline_fit_head(busy_raw, max_cols, fit, sizeof(fit));
        if (cols > max_cols)
          cols = max_cols;
        if (cols > 0 && fit[0]) {
          int wpx = (int)llround((double)cols * h->cell_w);
          int bx;

          if (wpx > max_busy_px) {
            cols--;
            if (cols > 0) {
              (void)host_modeline_fit_head(busy_raw, cols, fit, sizeof(fit));
              wpx = (int)llround((double)cols * h->cell_w);
            }
            else
              wpx = 0;
          }
          if (cols > 0 && wpx > 0 && wpx <= max_busy_px) {
            bx = right_limit - wpx;
            if (bx < g->text_x)
              bx = g->text_x;
            g->busy_x = bx;
            g->busy_y = g->row_y0;
            g->busy_w = wpx;
            g->busy_h = g->row_y1 - g->row_y0;
            g->busy_cols = cols;
            /* Bred .edMl-dir/.ml-busy 0.5rem separation between the output
             * directory segment and the busy/exit status code. */
            right_limit = bx > g->text_x + 8 * s ? bx - 8 * s : g->text_x;
            g->text_x1 = right_limit;
          }
        }
      }
    }
  }
  if (editable && dir_raw && dir_raw[0] && h->cell_w > 0.0) {
    avail_px = right_limit - g->text_x;
    if (avail_px > 0) {
      int max_dir_px = avail_px / 2;
      int max_cols = (int)floor((double)max_dir_px / h->cell_w);
      char fit[1024];
      int cols;

      if (max_cols > 0) {
        cols = host_modeline_fit_tail(dir_raw, max_cols, fit, sizeof(fit));
        if (cols > max_cols)
          cols = max_cols;
        if (cols > 0 && fit[0]) {
          int wpx = (int)llround((double)cols * h->cell_w);
          int dx;

          if (wpx > max_dir_px) {
            cols--;
            if (cols > 0) {
              (void)host_modeline_fit_tail(dir_raw, cols, fit, sizeof(fit));
              wpx = (int)llround((double)cols * h->cell_w);
            }
            else
              wpx = 0;
          }
          if (cols > 0 && wpx > 0 && wpx <= avail_px) {
            dx = right_limit - wpx;
            if (dx < g->text_x)
              dx = g->text_x;
            g->dir_x = dx;
            g->dir_y = g->row_y0;
            g->dir_w = wpx;
            g->dir_h = g->row_y1 - g->row_y0;
            g->dir_cols = cols;
            host_modeline_dir_spans(dir_raw, g->dir_cols, g, NULL);
            if (dx > g->text_x + 2 * s)
              g->text_x1 = dx - 2 * s;
            else
              g->text_x1 = g->text_x;
          }
        }
      }
    }
  }
  if (g->text_x1 < g->text_x)
    g->text_x1 = g->text_x;
  if (g->text_x1 > g->pane_x1)
    g->text_x1 = g->pane_x1;
}

static void host_code_ml_rect_clear(int *x, int *y, int *w, int *h) {
  if (x) *x = 0;
  if (y) *y = 0;
  if (w) *w = 0;
  if (h) *h = 0;
}

static void host_code_ml_set(int *x, int *y, int *w, int *h,
                             int rx, int ry, int rw, int rh) {
  if (x) *x = rx;
  if (y) *y = ry;
  if (w) *w = rw;
  if (h) *h = rh;
}

static int host_code_ml_line_hit(int bx, int by, int x, int y, int w, int h) {
  return w > 0 && h > 0 && bx >= x && bx < x + w && by >= y && by < y + h;
}

static int host_code_modeline_hover(const Host *h, const HostModelineGeom *g) {
  int s, bx, by;

  if (!h || !g || !g->code_controls || !h->pointer_in)
    return HOST_CODE_ML_NONE;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  if (by < g->row_y0 || by >= g->row_y1)
    return HOST_CODE_ML_NONE;
  if (host_code_ml_line_hit(bx, by, g->code_docker_x, g->code_docker_y,
                            g->code_docker_w, g->code_docker_h))
    return HOST_CODE_ML_DOCKER;
  if (host_code_ml_line_hit(bx, by, g->code_agent_x, g->code_agent_y,
                            g->code_agent_w, g->code_agent_h))
    return HOST_CODE_ML_AGENT;
  if (host_code_ml_line_hit(bx, by, g->code_plus_x, g->code_plus_y,
                            g->code_plus_w, g->code_plus_h))
    return HOST_CODE_ML_PLUS;
  if (host_code_ml_line_hit(bx, by, g->code_think_x, g->code_think_y,
                            g->code_think_w, g->code_think_h))
    return HOST_CODE_ML_THINKING;
  if (host_code_ml_line_hit(bx, by, g->code_up_x, g->code_up_y,
                            g->code_up_w, g->code_up_h))
    return HOST_CODE_ML_UP;
  if (host_code_ml_line_hit(bx, by, g->code_down_x, g->code_down_y,
                            g->code_down_w, g->code_down_h))
    return HOST_CODE_ML_DOWN;
  return HOST_CODE_ML_NONE;
}

/* Code modeline agent control uses the same one-cell ⚡ glyph advance as Code
 * meta rows/picker headers. Unlike the vector docker icon it must not reserve
 * a full icon_size slot, or the agent label ends up far from its bolt. */
static int host_code_ml_agent_bolt_w(const Host *h) {
  int w = h && h->cell_w > 0 ? (int)llround(h->cell_w) : 0;

  return w > 0 ? w : 1;
}

/* Bred-style Code modeline right controls: docker link, agent, plus/new
 * prompt, thinking level and previous/next message arrows. Geometry is shared
 * by drawing and pointer hit-testing. */
static void host_modeline_layout_code(const Host *h, HostModelineGeom *g,
                                      const ServiceViewEntry *e) {
  const char *container, *agent;
  int s, right, icon_size, btn, gap, pad, avail;
  int dcols, acols;
  int dw, aw, total, bolt_w;
  int y0, y1;
  int is_new;

  if (!h || !g || !e || (!host_entry_is_code(e) && !host_entry_is_code_new(e)))
    return;
  is_new = host_entry_is_code_new(e);
  g->code_thinking_mode = is_new
                              ? host_code_new_thinking_mode_for_entry(h, e)
                              : host_code_thinking_mode_for_entry(h, e);
  s = h->scale > 0 ? h->scale : 1;
  y0 = g->row_y0;
  y1 = g->row_y1;
  g->code_controls = 1;
  g->code_hover = HOST_CODE_ML_NONE;
  host_code_ml_rect_clear(&g->code_docker_x, &g->code_docker_y,
                          &g->code_docker_w, &g->code_docker_h);
  host_code_ml_rect_clear(&g->code_agent_x, &g->code_agent_y,
                          &g->code_agent_w, &g->code_agent_h);
  host_code_ml_rect_clear(&g->code_plus_x, &g->code_plus_y,
                          &g->code_plus_w, &g->code_plus_h);
  host_code_ml_rect_clear(&g->code_think_x, &g->code_think_y,
                          &g->code_think_w, &g->code_think_h);
  host_code_ml_rect_clear(&g->code_up_x, &g->code_up_y,
                          &g->code_up_w, &g->code_up_h);
  host_code_ml_rect_clear(&g->code_down_x, &g->code_down_y,
                          &g->code_down_w, &g->code_down_h);
  right = g->close_present
              ? g->close_x - 2 * s
              : g->pane_x1 - (2 + HOST_MODELINE_PAD_X) * s;
  if (right > g->pane_x1)
    right = g->pane_x1;
  icon_size = g->icon_h;
  if (icon_size < 6)
    icon_size = h->line_h - 4 * s;
  if (icon_size < 6)
    icon_size = 6;
  btn = icon_size + 4 * s;
  pad = 2 * s;
  gap = s > 0 ? s : 1;
  if (is_new) {
    char agentbuf[64];

    if (right - btn >= g->text_x) {
      host_code_ml_set(&g->code_think_x, &g->code_think_y,
                       &g->code_think_w, &g->code_think_h,
                       right - btn, y0, btn, y1 - y0);
      right -= btn + gap;
    }
    host_code_new_entry_agent(h, e, agentbuf, sizeof(agentbuf));
    agent = agentbuf;
    acols = display_width_segment(agent, strlen(agent), NULL);
    if (acols < 1)
      acols = 1;
    aw = 2 * pad + icon_size + gap +
         (int)llround((double)acols * h->cell_w);
    if (right - aw >= g->text_x) {
      host_code_ml_set(&g->code_agent_x, &g->code_agent_y,
                       &g->code_agent_w, &g->code_agent_h,
                       right - aw, y0, aw, y1 - y0);
      right -= aw + gap;
    }
    g->text_x1 = right > g->text_x ? right : g->text_x;
    if (g->text_x1 > g->pane_x1)
      g->text_x1 = g->pane_x1;
    g->code_hover = host_code_modeline_hover(h, g);
    return;
  }
  if (right - btn >= g->text_x) {
    host_code_ml_set(&g->code_down_x, &g->code_down_y,
                     &g->code_down_w, &g->code_down_h,
                     right - btn, y0, btn, y1 - y0);
    right -= btn + gap;
  }
  if (right - btn >= g->text_x) {
    host_code_ml_set(&g->code_up_x, &g->code_up_y,
                     &g->code_up_w, &g->code_up_h,
                     right - btn, y0, btn, y1 - y0);
    right -= btn + gap;
  }
  if (right - btn >= g->text_x) {
    host_code_ml_set(&g->code_think_x, &g->code_think_y,
                     &g->code_think_w, &g->code_think_h,
                     right - btn, y0, btn, y1 - y0);
    right -= btn + gap;
  }
  if (right - btn >= g->text_x) {
    host_code_ml_set(&g->code_plus_x, &g->code_plus_y,
                     &g->code_plus_w, &g->code_plus_h,
                     right - btn, y0, btn, y1 - y0);
    right -= btn + gap;
  }
  if (right - 2 * s > g->text_x)
    right -= 2 * s;
  container = e->container_ref && e->container_ref[0]
                  ? e->container_ref : "docker";
  agent = e->agent && e->agent[0] ? e->agent : "build";
  dcols = display_width_segment(container, strlen(container), NULL);
  acols = display_width_segment(agent, strlen(agent), NULL);
  if (dcols < 1)
    dcols = 1;
  if (acols < 1)
    acols = 1;
  avail = right - g->text_x;
  if (avail < 0)
    avail = 0;
  dw = 2 * pad + icon_size + gap +
       (int)llround((double)dcols * h->cell_w);
  bolt_w = host_code_ml_agent_bolt_w(h);
  aw = 2 * pad + bolt_w +
       (int)llround((double)acols * h->cell_w);
  total = dw + aw + gap;
  /* Whole docker/agent words always: never ellipsize these labels. If a
   * very narrow pane cannot hold a label beside the left mode/title area,
   * omit that label rather than truncating it or swallowing the icon/title
   * focus target. */
  if (right - aw >= g->text_x) {
    host_code_ml_set(&g->code_agent_x, &g->code_agent_y,
                     &g->code_agent_w, &g->code_agent_h,
                     right - aw, y0, aw, y1 - y0);
    right -= aw + gap;
  }
  if (right - dw >= g->text_x) {
    host_code_ml_set(&g->code_docker_x, &g->code_docker_y,
                     &g->code_docker_w, &g->code_docker_h,
                     right - dw, y0, dw, y1 - y0);
    right -= dw + gap;
  }
  g->text_x1 = right > g->text_x ? right : g->text_x;
  if (g->text_x1 > g->pane_x1)
    g->text_x1 = g->pane_x1;
  g->code_hover = host_code_modeline_hover(h, g);
  (void)total;
  (void)avail;
  (void)acols;
  (void)dcols;
}

static int host_modeline_pointer_in_rect(const Host *h, int x0, int y0,
                                         int x1, int y1) {
  int s;
  int bx;
  int by;

  if (!h || !h->pointer_in)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  return bx >= x0 && bx < x1 && by >= y0 && by < y1;
}

static int host_modeline_close_visible(const Host *h,
                                       const HostModelineGeom *g,
                                       int focused) {
  if (!h || !g || !g->close_present || g->close_w <= 0 || g->close_h <= 0)
    return 0;
  if (focused)
    return 1;
  return host_modeline_pointer_in_rect(h, g->pane_x0, g->pane_y0,
                                       g->pane_x1, g->pane_y1);
}


int host_modeline_row_height(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;

  if (!h || h->line_h <= 0)
    return 0;
  return h->line_h + HOST_MODELINE_EXTRA_Y * s;
}


int host_pane_modeline_geom(const Host *h, const ServiceView *v,
                            const ServicePane *p, int pane_x0, int pane_y0,
                            int pane_x1, int pane_y1,
                            HostModelineGeom *g) {
  int s;
  int line_h;
  int slot;
  int left;
  int icon_size;
  int row_h;
  int sep;
  int i;
  int full_y1;
  const ServiceViewEntry *ae = NULL;
  char dir[1024];
  int editable = 0;
  int is_code = 0;
  int focus_top = 0;
  int util_vis = host_utility_view_visible_on_pane(h, p);

  if (!h || !p || !g || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  if (!util_vis && host_pane_modeline_hidden(h, p))
    return 0;
  if (!util_vis && host_pane_is_processes(h, p))
    return 0;
  if (pane_x0 > pane_x1)
    pane_x0 = pane_x1;
  if (pane_y0 > pane_y1)
    pane_y0 = pane_y1;
  if (pane_x0 < 0)
    pane_x0 = 0;
  if (pane_y0 < 0)
    pane_y0 = 0;
  full_y1 = pane_y1;
  row_h = pane_y1 - pane_y0;
  if (row_h < 1)
    return 0;
  line_h = h->line_h;
  {
    int modeline_h = host_modeline_row_height(h);

    if (pane_y0 + modeline_h < pane_y1)
      pane_y1 = pane_y0 + modeline_h;
    else
      line_h = pane_y1 - pane_y0;
  }
  if (pane_x1 <= pane_x0 || pane_y1 <= pane_y0 || line_h < 2 * 1)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  slot = host_modified_slot_px(h);
  if (slot < 2 * s)
    slot = (int)llround((double)HOST_ML_ICON_COLS * h->cell_w);
  if (slot < 1)
    slot = 1;
  memset(g, 0, sizeof(*g));
  g->pane_x0 = pane_x0;
  g->pane_y0 = pane_y0;
  g->pane_x1 = pane_x1;
  g->pane_y1 = full_y1;
  g->row_y0 = pane_y0;
  g->row_y1 = pane_y1;
  g->slot_px = slot;
  if (v) {
    for (i = 0; i < v->n_panes; i++) {
      if (&v->panes[i] == p) {
        g->pane_index = i;
        break;
      }
    }
  }
  left = pane_x0 + (4 + HOST_MODELINE_PAD_X) * s;
  sep = s > 0 ? s : 1;
  icon_size = h->line_h - (6 + 2 * HOST_MODELINE_PAD_Y) * s;
  if (icon_size < 6)
    icon_size = 6;
  if (icon_size > line_h - 2 * sep)
    icon_size = line_h - 2 * sep;
  if (icon_size < 1)
    icon_size = 1;
  g->icon_w = left + slot <= pane_x1 ? icon_size : 0;
  g->icon_h = g->icon_w > 0 && icon_size <= pane_y1 - pane_y0 ? icon_size : 0;
  if (g->icon_h <= 0)
    g->icon_w = 0;
  if (!v || (p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0))
    focus_top = host_pane_focus_top_height(h);
  if (g->icon_w > 0) {
    int content_y0 = pane_y0 + (focus_top < pane_y1 - pane_y0 ? focus_top : 0);
    int content_h = pane_y1 - content_y0;

    g->icon_x = left + (slot - icon_size) / 2;
    if (g->icon_x < pane_x0)
      g->icon_x = pane_x0;
    if (g->icon_x + g->icon_w > pane_x1)
      g->icon_w = pane_x1 - g->icon_x;
    g->icon_y = content_y0 + (content_h > icon_size ? (content_h - icon_size) / 2 : 0);
  }
  else {
    g->icon_x = pane_x1;
    g->icon_y = pane_y0;
  }
  g->save_x = left + slot;
  g->save_w = g->save_x + slot <= pane_x1 ? g->icon_w : 0;
  g->save_h = g->save_w > 0 ? g->icon_h : 0;
  if (g->save_w > 0) {
    g->save_x = left + slot + (slot - icon_size) / 2;
    g->save_y = g->icon_y;
  }
  else {
    g->save_x = pane_x1;
    g->save_y = pane_y0;
  }
  g->text_x = left + 2 * slot + 2 * s;
  if (g->text_x > pane_x1)
    g->text_x = pane_x1;
  g->text_x1 = pane_x1 - 2 * s;
  if (g->text_x1 < g->text_x)
    g->text_x1 = g->text_x;
  dir[0] = '\0';
  {
    char busy[64];
    int execute_overlay;
    int is_overview = 0;

    busy[0] = '\0';
    execute_overlay = v && p->id && v->active_pane &&
                      strcmp(p->id, v->active_pane) == 0 &&
                      host_prompt_is_execute_picker(h);
    if (!execute_overlay && !util_vis && v && p->view) {
      ae = service_view_find_entry(v, p->view);
      if (ae && (host_entry_is_text_editable(ae) ||
                 host_entry_is_output(ae))) {
        if (host_entry_is_text_editable(ae))
          editable = 1;
        (void)host_modeline_dir_text(h, ae, dir, sizeof(dir));
        if (host_entry_is_output(ae)) {
          HostModeInfo omi;

          memset(&omi, 0, sizeof(omi));
          host_mode_info_for_entry(ae, &omi);
          snprintf(busy, sizeof(busy), "%s", omi.output_modeline);
        }
      }
      else if (ae && (host_entry_is_code(ae) || host_entry_is_code_new(ae))) {
        is_code = 1;
        (void)host_modeline_dir_text(h, ae, dir, sizeof(dir));
      }
      else if (ae && host_entry_is_code_overview(ae)) {
        is_overview = 1;
        (void)host_modeline_dir_text(h, ae, dir, sizeof(dir));
      }
    }
    host_modeline_layout_right(h, g, editable || is_overview,
                               dir[0] ? dir : NULL,
                               busy[0] ? busy : NULL);
    if (!execute_overlay && !util_vis && is_code)
      host_modeline_layout_code(h, g, ae);
    if (!execute_overlay && !util_vis && is_code && dir[0] &&
        h->cell_w > 0.0 && g->text_x1 > g->text_x) {
      int max_cols = (int)floor((double)(g->text_x1 - g->text_x) /
                                h->cell_w);
      char fit[1024];
      int cols;

      if (ae && ae->modified_on_disk)
        max_cols -= 7;
      if (max_cols > 0) {
        cols = host_modeline_fit_tail(dir, max_cols, fit, sizeof(fit));
        if (cols > max_cols)
          cols = max_cols;
        if (cols > 0 && fit[0]) {
          g->label_path = 1;
          g->dir_x = g->text_x;
          g->dir_y = g->row_y0;
          g->dir_w = (int)llround((double)cols * h->cell_w);
          g->dir_h = g->row_y1 - g->row_y0;
          g->dir_cols = cols;
          host_modeline_dir_spans(dir, cols, g, NULL);
        }
      }
    }
  }
  g->dir_seg_hover = host_modeline_dir_hover_seg(h, g);
  g->clickable = p->id && p->id[0] ? 1 : 0;
  return 1;
}


int host_core_modeline_geom(const Host *h, HostModelineGeom *g) {
  int s;
  int W;
  int x0;
  int x1;
  ServicePane synth;
  char dir[1024];
  int editable;

  if (!h || !g || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  x0 = h->margin_px;
  x1 = W - h->margin_px;
  if (h->assist.visible && h->assist.sep_x0 > x0 &&
      h->assist.sep_x0 < x1)
    x1 = h->assist.sep_x0;
  if (x1 > W)
    x1 = W;
  memset(&synth, 0, sizeof(synth));
  synth.x = 0;
  synth.y = 0;
  synth.cols = h->vis_cols > 0 ? h->vis_cols : 80;
  synth.rows = 1;
  if (!host_pane_modeline_geom(h, NULL, &synth, x0, h->content_top, x1,
                               h->status_top, g))
    return 0;
  dir[0] = '\0';
  editable = (h->core && slice_current_index(h->core) >= 0 &&
              !host_special_on_active_pane(h));
  if (h->svc) {
    const ServiceView *lv = service_client_view(h->svc);

    editable = lv && lv->n_panes == 0 && lv->has_buffer;
  }
  if (host_utility_on_active_pane(h))
    editable = 0;
  if (editable)
    (void)host_modeline_core_dir_text(h, dir, sizeof(dir));
  host_modeline_layout_right(h, g, editable, dir[0] ? dir : NULL, NULL);
  g->dir_seg_hover = host_modeline_dir_hover_seg(h, g);
  g->clickable = 0;
  g->pane_index = -1;
  return 1;
}


int host_modeline_dir_hit_at(const Host *h, double lx, double ly,
                             int *out_pane_index, int *out_seg,
                             int *out_in_dir) {
  int s;
  int bx;
  int by;
  int W;

  if (out_pane_index)
    *out_pane_index = -1;
  if (out_seg)
    *out_seg = -1;
  if (out_in_dir)
    *out_in_dir = 0;
  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  W = h->width * s;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int i;

      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        HostModelineGeom g;
        int x0, y0, x1, y1;
        int col;
        int j;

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
        if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
          continue;
        if (g.dir_seg_count <= 0 || g.dir_w <= 0 || g.dir_h <= 0)
          continue;
        if (by < g.dir_y || by >= g.dir_y + g.dir_h ||
            bx < g.dir_x || bx >= g.dir_x + g.dir_w)
          continue;
        if (out_in_dir)
          *out_in_dir = 1;
        if (out_pane_index)
          *out_pane_index = i;
        col = (int)floor(((double)bx - (double)g.dir_x) / h->cell_w);
        for (j = 0; j < g.dir_seg_count; j++) {
          if (col >= g.dir_seg_start[j] &&
              col < g.dir_seg_start[j] + g.dir_seg_width[j]) {
            if (out_seg)
              *out_seg = j;
            return 1;
          }
        }
        return 0;
      }
      return 0;
    }
    if (!v || !v->has_buffer)
      return 0;
  }
  else if (!h->core || slice_current_index(h->core) < 0) {
    return 0;
  }
  {
    HostModelineGeom g;
    int col;
    int j;

    if (!host_core_modeline_geom(h, &g))
      return 0;
    if (g.dir_seg_count <= 0 || g.dir_w <= 0 || g.dir_h <= 0)
      return 0;
    if (by < g.dir_y || by >= g.dir_y + g.dir_h ||
        bx < g.dir_x || bx >= g.dir_x + g.dir_w)
      return 0;
    if (out_in_dir)
      *out_in_dir = 1;
    col = (int)floor(((double)bx - (double)g.dir_x) / h->cell_w);
    for (j = 0; j < g.dir_seg_count; j++) {
      if (col >= g.dir_seg_start[j] &&
          col < g.dir_seg_start[j] + g.dir_seg_width[j]) {
        if (out_seg)
          *out_seg = j;
        if (out_pane_index)
          *out_pane_index = -1;
        return 1;
      }
    }
  }
  return 0;
}

int host_modeline_dir_segment_path(const Host *h, int pane_index, int seg,
                                   char *out, size_t cap) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceViewEntry *e = NULL;
  HostModelineGeom g;
  char disp[1024];
  char abs[4096];
  int tok;
  int core = 0;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0)
    return 0;
  memset(&g, 0, sizeof(g));
  memset(disp, 0, sizeof(disp));
  memset(abs, 0, sizeof(abs));
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v && v->n_panes > 0) {
      int s = h->scale > 0 ? h->scale : 1;
      int x0, x1, y0, y1, W;

      if (pane_index < 0 || pane_index >= v->n_panes)
        return 0;
      p = &v->panes[pane_index];
      e = p->view ? service_view_find_entry(v, p->view) : NULL;
      if (!e || (!host_entry_is_text_editable(e) && !host_entry_is_code(e) &&
                 !host_entry_is_code_new(e) && !host_entry_is_code_overview(e)))
        return 0;
      (void)host_modeline_dir_text(h, e, disp, sizeof(disp));
      if (!disp[0] ||
          !host_modeline_dir_abs_for(h, e, 0, abs, sizeof(abs)))
        return 0;
      x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      x1 = h->margin_px +
           (int)llround((double)(p->x + p->cols) * h->cell_w);
      y0 = h->content_top + p->y * h->line_h;
      y1 = h->content_top + (p->y + p->rows) * h->line_h;
      W = h->width * s;
      if (x0 < 0)
        x0 = 0;
      if (x1 > W)
        x1 = W;
      if (y0 < h->content_top)
        y0 = h->content_top;
      if (y1 > h->status_top)
        y1 = h->status_top;
      if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
        return 0;
    }
    else if (v && v->n_panes == 0 && v->has_buffer && pane_index < 0) {
      core = 1;
      (void)host_modeline_core_dir_text(h, disp, sizeof(disp));
      if (!disp[0] ||
          !host_modeline_dir_abs_for(h, NULL, 1, abs, sizeof(abs)))
        return 0;
      if (!host_core_modeline_geom(h, &g))
        return 0;
    }
    else {
      return 0;
    }
  }
  else if (h->core && pane_index < 0) {
    core = 1;
    (void)host_modeline_core_dir_text(h, disp, sizeof(disp));
    if (!disp[0] ||
        !host_modeline_dir_abs_for(h, NULL, 1, abs, sizeof(abs)))
      return 0;
    if (!host_core_modeline_geom(h, &g))
      return 0;
  }
  else {
    return 0;
  }
  (void)core;
  if (seg < 0 || seg >= g.dir_seg_count)
    return 0;
  tok = g.dir_seg_tok[seg];
  return host_modeline_dir_token_path(disp, abs, tok, out, cap);
}

int host_modeline_dir_click_request(Host *h, int pane_index, int seg,
                                    const char *source) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceViewEntry *e = NULL;
  HostModelineGeom g;
  char disp[1024];
  char abs[4096];
  char path[4097];
  char esc[8200];
  char fields[8600];
  char pane_buf[160];
  char view_buf[192];
  char label_buf[160];
  const char *src = source && source[0] ? source : "pointer";
  const char *reason = NULL;
  const char *code = "";
  const char *base;
  int core = 0;
  int tok;
  int ok;
  int response_ok;
  uint64_t fp;

  if (!h)
    return 0;
  memset(&g, 0, sizeof(g));
  memset(disp, 0, sizeof(disp));
  memset(abs, 0, sizeof(abs));
  pane_buf[0] = '\0';
  view_buf[0] = '\0';
  label_buf[0] = '\0';
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v && v->n_panes > 0) {
      if (pane_index < 0 || pane_index >= v->n_panes) {
        reason = "no_pane";
        goto fail;
      }
      p = &v->panes[pane_index];
      e = p->view ? service_view_find_entry(v, p->view) : NULL;
      if (!e || (!host_entry_is_text_editable(e) && !host_entry_is_code(e) &&
                 !host_entry_is_code_new(e) && !host_entry_is_code_overview(e))) {
        reason = "no_target";
        goto fail;
      }
      if (p->id)
        log_escape_text_limit(p->id, pane_buf, sizeof(pane_buf), 100);
      if (e->id)
        log_escape_text_limit(e->id, view_buf, sizeof(view_buf), 140);
      else if (p->view)
        log_escape_text_limit(p->view, view_buf, sizeof(view_buf), 140);
      (void)host_modeline_dir_text(h, e, disp, sizeof(disp));
      if (!disp[0] ||
          !host_modeline_dir_abs_for(h, e, 0, abs, sizeof(abs))) {
        reason = "no_dir";
        goto fail;
      }
      {
        int s = h->scale > 0 ? h->scale : 1;
        int x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
        int x1 = h->margin_px +
                 (int)llround((double)(p->x + p->cols) * h->cell_w);
        int y0 = h->content_top + p->y * h->line_h;
        int y1 = h->content_top + (p->y + p->rows) * h->line_h;
        int W = h->width * s;

        if (x0 < 0)
          x0 = 0;
        if (x1 > W)
          x1 = W;
        if (y0 < h->content_top)
          y0 = h->content_top;
        if (y1 > h->status_top)
          y1 = h->status_top;
        if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g)) {
          reason = "no_geom";
          goto fail;
        }
      }
    }
    else if (v && v->n_panes == 0 && v->has_buffer && pane_index < 0) {
      core = 1;
      snprintf(pane_buf, sizeof(pane_buf), "-");
      snprintf(view_buf, sizeof(view_buf), "%s",
               v->buffer_name ? v->buffer_name : "-");
      (void)host_modeline_core_dir_text(h, disp, sizeof(disp));
      if (!disp[0] ||
          !host_modeline_dir_abs_for(h, NULL, 1, abs, sizeof(abs))) {
        reason = "no_dir";
        goto fail;
      }
      if (!host_core_modeline_geom(h, &g)) {
        reason = "no_geom";
        goto fail;
      }
    }
    else {
      reason = "no_pane";
      goto fail;
    }
  }
  else if (h->core && pane_index < 0) {
    const char *nm = slice_current_name(h->core);

    core = 1;
    snprintf(pane_buf, sizeof(pane_buf), "-");
    snprintf(view_buf, sizeof(view_buf), "%s", nm ? nm : "-");
    (void)host_modeline_core_dir_text(h, disp, sizeof(disp));
    if (!disp[0] ||
        !host_modeline_dir_abs_for(h, NULL, 1, abs, sizeof(abs))) {
      reason = "no_dir";
      goto fail;
    }
    if (!host_core_modeline_geom(h, &g)) {
      reason = "no_geom";
      goto fail;
    }
  }
  else {
    reason = "no_context";
    goto fail;
  }
  if (seg < 0 || seg >= g.dir_seg_count) {
    reason = "no_segment";
    goto fail;
  }
  tok = g.dir_seg_tok[seg];
  if (!host_modeline_dir_token_path(disp, abs, tok, path, sizeof(path))) {
    reason = "invalid_target";
    goto fail;
  }
  if (g.dir_seg_tok[seg] == 0 && disp[0] == '~' &&
      (disp[1] == '/' || disp[1] == '\0'))
    snprintf(label_buf, sizeof(label_buf), "~");
  else {
    base = strrchr(path, '/');
    base = base && base[1] ? base + 1 : path;
    log_escape_text_limit(base, label_buf, sizeof(label_buf), 80);
  }
  fp = host_modeline_dir_fingerprint(path);
  if (!h->svc) {
    printf("info host_modeline_dir_click action=none source=%s pane=%s "
           "view=\"%s\" segment=%d label=\"%s\" target_hash=%016llx "
           "reason=no_service\n",
           src, pane_buf[0] ? pane_buf : "-", view_buf[0] ? view_buf : "-",
           seg, label_buf, (unsigned long long)fp);
    fflush(stdout);
    return 1;
  }
  if (!core && p && p->id && p->id[0] && v && v->active_pane &&
      strcmp(p->id, v->active_pane) != 0) {
    char pesc[256];
    char focus_fields[320];

    if (json_escape_string(p->id, pesc, sizeof(pesc)) == 0) {
      snprintf(focus_fields, sizeof(focus_fields), "\"pane\":\"%s\"",
               pesc);
      (void)host_send_window_request(h, "focus", focus_fields);
    }
  }
  if (json_escape_string(path, esc, sizeof(esc)) != 0) {
    reason = "invalid_path";
    goto fail;
  }
  snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
           esc);
  ok = host_send_window_request(h, "open-dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info host_modeline_dir_click action=navigate source=%s pane=%s "
         "view=\"%s\" segment=%d label=\"%s\" target_hash=%016llx "
         "path_len=%zu ok=%d response_ok=%d code=%s reason=%s\n",
         src, pane_buf[0] ? pane_buf : "-", view_buf[0] ? view_buf : "-",
         seg, label_buf, (unsigned long long)fp, strlen(path), ok, response_ok,
         code ? code : "",
         ok && response_ok ? "" : (ok ? "response_error" : "send_failed"));
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
fail:
  printf("info host_modeline_dir_click action=none source=%s pane=%s "
         "view=\"%s\" segment=%d reason=%s\n",
         src, pane_buf[0] ? pane_buf : "-", view_buf[0] ? view_buf : "-",
         seg, reason ? reason : "failed");
  fflush(stdout);
  return 1;
}

int host_modeline_dir_pointer_redraw(const Host *h, double lx, double ly) {
  int in_dir = 0;

  if (host_code_modeline_hit_at(h, lx, ly, NULL, NULL))
    return 1;
  if (host_code_time_hover_row(h) >= 0)
    return 1;
  (void)host_modeline_dir_hit_at(h, lx, ly, NULL, NULL, &in_dir);
  return in_dir;
}

int host_code_modeline_hit_at(const Host *h, double lx, double ly,
                              int *out_pane_index, int *out_control) {
  const ServiceView *v;
  int s, bx, by, W, i;

  if (out_pane_index)
    *out_pane_index = -1;
  if (out_control)
    *out_control = HOST_CODE_ML_NONE;
  if (!h || !h->svc || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  W = h->width * s;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *e = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    HostModelineGeom g;
    int x0, y0, x1, y1, ctl;

    if (!e || (!host_entry_is_code(e) && !host_entry_is_code_new(e)) ||
        p->cols <= 0 || p->rows <= 0)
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
    if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
      continue;
    if (!g.code_controls || by < g.row_y0 || by >= g.row_y1)
      continue;
    if (host_code_ml_line_hit(bx, by, g.code_docker_x, g.code_docker_y,
                              g.code_docker_w, g.code_docker_h))
      ctl = HOST_CODE_ML_DOCKER;
    else if (host_code_ml_line_hit(bx, by, g.code_agent_x, g.code_agent_y,
                                   g.code_agent_w, g.code_agent_h))
      ctl = HOST_CODE_ML_AGENT;
    else if (host_code_ml_line_hit(bx, by, g.code_plus_x, g.code_plus_y,
                                   g.code_plus_w, g.code_plus_h))
      ctl = HOST_CODE_ML_PLUS;
    else if (host_code_ml_line_hit(bx, by, g.code_think_x, g.code_think_y,
                                   g.code_think_w, g.code_think_h))
      ctl = HOST_CODE_ML_THINKING;
    else if (host_code_ml_line_hit(bx, by, g.code_up_x, g.code_up_y,
                                   g.code_up_w, g.code_up_h))
      ctl = HOST_CODE_ML_UP;
    else if (host_code_ml_line_hit(bx, by, g.code_down_x, g.code_down_y,
                                   g.code_down_w, g.code_down_h))
      ctl = HOST_CODE_ML_DOWN;
    else
      ctl = HOST_CODE_ML_NONE;
    if (ctl != HOST_CODE_ML_NONE) {
      if (out_pane_index)
        *out_pane_index = i;
      if (out_control)
        *out_control = ctl;
      return 1;
    }
  }
  return 0;
}

/* Shared close-x glyph (todo 168): one geometry/stroke source for the
 * window titlebar close control and the per-pane modeline / Dir header close
 * slots. Optical size follows host_close_x_scale (display scale * font zoom,
 * fractional double): radius 5.5 + 2px stroke at baseline gives the ~14px
 * glyph matching Bred's x.svg window box and keeps the titlebar slot's
 * proportional padding at every font zoom while fitting the 2-cell close slot.
 * The caller owns the regular text/icon colour token (todo 172: never the red
 * SYN_ERROR error token), slot/pane clipping and visibility rules. */
void host_draw_close_x_glyph(ShmBuffer *b, int cx, int cy, double scale,
                             HostColor color, int clip_x0, int clip_y0,
                             int clip_x1, int clip_y1) {
  double sc = scale > 0.0 ? scale : 1.0;
  int r = (int)llround(HOST_CLOSE_X_RADIUS_LOGICAL * sc);
  int th = host_chrome_icon_stroke(sc);
  int t;
  int d;

  if (!b)
    return;
  if (r < 1)
    r = 1;
  for (t = -r; t <= r; t++)
    for (d = 0; d < th; d++) {
      int x = cx + t + d - th / 2;

      host_icon_fill(b, x, cy + t, x + 1, cy + t + 1, color, clip_x0,
                     clip_y0, clip_x1, clip_y1);
      host_icon_fill(b, x, cy - t, x + 1, cy - t + 1, color, clip_x0,
                     clip_y0, clip_x1, clip_y1);
    }
}

/* Per-pane modeline / Dir header close-slot icon: center the shared close-x
 * glyph in the visible intersection of the close slot rect and the clip rect
 * (so right-edge slots clipped by the pane still show the full glyph) and
 * clip to the slot/pane intersection. */
void host_draw_modeline_close_icon(ShmBuffer *b, int x, int y, int w, int h,
                                   double scale, HostColor color,
                                   int clip_x0, int clip_y0, int clip_x1,
                                   int clip_y1) {
  int lx0, ly0, lx1, ly1;

  if (!b || w <= 0 || h <= 0)
    return;
  lx0 = x > clip_x0 ? x : clip_x0;
  ly0 = y > clip_y0 ? y : clip_y0;
  lx1 = x + w < clip_x1 ? x + w : clip_x1;
  ly1 = y + h < clip_y1 ? y + h : clip_y1;
  if (lx1 <= lx0 || ly1 <= ly0)
    return;
  host_draw_close_x_glyph(b, lx0 + (lx1 - lx0) / 2, ly0 + (ly1 - ly0) / 2,
                          scale, color, clip_x0, clip_y0, clip_x1, clip_y1);
}

/* Compact Dir clear-marks tick icon (Bred dir-h-clear tick.svg), drawn only
 * when the Dir buffer has marks. */
void host_draw_dir_clear_icon(ShmBuffer *b, int x, int y, int size,
                              int scale, HostColor color, int clip_x0,
                              int clip_y0, int clip_x1, int clip_y1) {
  int t;
  int i;
  int mid_x;
  int mid_y;
  int end_x;
  int end_y;
  int steps;

  if (!b || size < 4)
    return;
  t = 2 * (scale > 0 ? scale : 1);
  if (t > size / 5)
    t = size / 5;
  if (t < 1)
    t = 1;
  mid_x = x + size / 4;
  mid_y = y + (size * 3) / 5;
  end_x = x + size - 1;
  end_y = y + size / 6;
  steps = size;
  for (i = 0; i <= steps; i++) {
    int px = x + ((mid_x - x) * i) / steps;
    int py = y + ((mid_y - y) * i) / steps;

    host_icon_fill(b, px - t / 2, py - t / 2, px + t - t / 2,
                   py + t - t / 2, color, clip_x0, clip_y0, clip_x1, clip_y1);
  }
  for (i = 0; i <= steps; i++) {
    int px = mid_x + ((end_x - mid_x) * i) / steps;
    int py = mid_y + ((end_y - mid_y) * i) / steps;

    host_icon_fill(b, px - t / 2, py - t / 2, px + t - t / 2,
                   py + t - t / 2, color, clip_x0, clip_y0, clip_x1, clip_y1);
  }
}


static void host_code_ml_seg(ShmBuffer *b, int x0, int y0, int x1, int y1,
                             int t, HostColor c, int cx0, int cy0, int cx1,
                             int cy1) {
  int dx = x1 - x0, dy = y1 - y0;
  int steps = abs(dx) > abs(dy) ? abs(dx) : abs(dy);
  int i;

  if (t < 1)
    t = 1;
  if (steps < 1)
    steps = 1;
  for (i = 0; i <= steps; i++) {
    int px = x0 + (dx * i) / steps;
    int py = y0 + (dy * i) / steps;

    host_icon_fill(b, px - t / 2, py - t / 2, px + (t + 1) / 2,
                   py + (t + 1) / 2, c, cx0, cy0, cx1, cy1);
  }
}

/* Small native icons for the Code header controls (matching Bred's
 * docker/plus/thinking/up/down SVGs without external image assets). */
static void host_draw_code_ml_icon(Host *h, ShmBuffer *b, int control,
                                   int thinking_mode,
                                   int x, int y, int size, int s,
                                   HostColor color, int cx0, int cy0,
                                   int cx1, int cy1) {
  int t = size / 8;
  int gap = size / 12;

  if (t < 1)
    t = 1;
  if (gap < 1)
    gap = 1;
  if (control == HOST_CODE_ML_AGENT) {
    host_draw_mode_icon(h, b, HOST_MODE_ICON_ROBOT, "robot", NULL, x, y, size,
                        s, color, cx0, cy0, cx1, cy1);
    return;
  }
  if (control == HOST_CODE_ML_DOCKER) {
    int bw = size / 4;
    int bh = size / 5;
    int gx = x + size * 22 / 100;
    int gy = y + size * 16 / 100;
    int i, j;

    if (bw < 2)
      bw = 2;
    if (bh < 2)
      bh = 2;
    for (j = 0; j < 3; j++)
      for (i = 0; i < 2; i++)
        host_icon_fill(b, gx + i * (bw + gap), gy + j * (bh + gap),
                       gx + i * (bw + gap) + bw, gy + j * (bh + gap) + bh,
                       color, cx0, cy0, cx1, cy1);
    host_code_ml_seg(b, x + size / 8, y + size * 78 / 100,
                     x + size * 86 / 100, y + size * 78 / 100, t, color,
                     cx0, cy0, cx1, cy1);
    host_code_ml_seg(b, x + size / 5, y + size * 88 / 100,
                     x + size * 72 / 100, y + size * 88 / 100, t, color,
                     cx0, cy0, cx1, cy1);
    return;
  }
  if (control == HOST_CODE_ML_PLUS) {
    int cx = x + size / 2;
    int cy = y + size / 2;
    int r = size * 34 / 100;

    host_icon_fill(b, cx - r, cy - t / 2, cx + r + 1, cy + (t + 1) / 2,
                   color, cx0, cy0, cx1, cy1);
    host_icon_fill(b, cx - t / 2, cy - r, cx + (t + 1) / 2, cy + r + 1,
                   color, cx0, cy0, cx1, cy1);
    return;
  }
  if (control == HOST_CODE_ML_THINKING) {
    int cx = x + size / 2;
    int cy = y + size / 2;
    int r = size * 36 / 100;
    int px, py;

    if (r < 3)
      r = 3;
    for (py = -r; py <= r; py++) {
      for (px = -r; px <= r; px++) {
        int d2 = px * px + py * py;
        int outer = d2 <= r * r;
        int inner_r = r - t;
        int inner = inner_r > 0 && d2 < inner_r * inner_r;

        if (!outer)
          continue;
        if (thinking_mode == 1 || (thinking_mode == 0 && px >= 0) || !inner)
          host_icon_fill(b, cx + px, cy + py, cx + px + 1, cy + py + 1,
                         color, cx0, cy0, cx1, cy1);
      }
    }
    return;
  }
  if (control == HOST_CODE_ML_UP || control == HOST_CODE_ML_DOWN) {
    int cx = x + size / 2;
    int top = y + size * 24 / 100;
    int bot = y + size * 76 / 100;
    int wing = size * 26 / 100;
    int mid = (top + bot) / 2;

    if (control == HOST_CODE_ML_UP) {
      host_code_ml_seg(b, cx, bot, cx, top, t > 1 ? t : s, color,
                       cx0, cy0, cx1, cy1);
      host_code_ml_seg(b, cx - wing, mid - wing / 2, cx, top,
                       t > 1 ? t : s, color, cx0, cy0, cx1, cy1);
      host_code_ml_seg(b, cx + wing, mid - wing / 2, cx, top,
                       t > 1 ? t : s, color, cx0, cy0, cx1, cy1);
    }
    else {
      host_code_ml_seg(b, cx, top, cx, bot, t > 1 ? t : s, color,
                       cx0, cy0, cx1, cy1);
      host_code_ml_seg(b, cx - wing, mid + wing / 2, cx, bot,
                       t > 1 ? t : s, color, cx0, cy0, cx1, cy1);
      host_code_ml_seg(b, cx + wing, mid + wing / 2, cx, bot,
                       t > 1 ? t : s, color, cx0, cy0, cx1, cy1);
    }
    return;
  }
}

static double host_modeline_baseline(const Host *h,
                                     const HostModelineGeom *g) {
  int s = h && h->scale > 0 ? h->scale : 1;

  /* Modeline glyphs use regular-size draw_text_run_modeline on the normal
   * cell advances; the strip extends HOST_MODELINE_EXTRA_Y logical px below
   * the content row, giving visible top/bottom padding below focus chrome. */
  return (double)g->row_y0 + (double)h->ascent_px + (double)s;
}

static void host_draw_code_modeline_controls(Host *h, ShmBuffer *b,
                                             const HostModelineGeom *g,
                                             const ServiceViewEntry *e,
                                             int focused, HostColor fg) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int icon_size = g->icon_h;
  int pad = 2 * s;
  int gap = s > 0 ? s : 1;
  int bolt_w = host_code_ml_agent_bolt_w(h);
  double baseline = host_modeline_baseline(h, g);
  const char *container;
  const char *agent;
  int icx, icy;

  if (!g->code_controls || !e)
    return;
  if (icon_size < 6)
    icon_size = h->line_h - 4 * s;
  if (icon_size < 6)
    icon_size = 6;

  if (g->code_docker_w > 0) {
    HostColor c = g->code_hover == HOST_CODE_ML_DOCKER
                      ? pal->text_emph : fg;
    if (g->code_hover == HOST_CODE_ML_DOCKER)
      buf_fill_color(b, g->code_docker_x, g->row_y0,
                     g->code_docker_x + g->code_docker_w, g->row_y1,
                     pal->background);
    icx = g->code_docker_x + pad;
    icy = g->icon_y;
    host_draw_code_ml_icon(h, b, HOST_CODE_ML_DOCKER, 0, icx, icy,
                           icon_size, s, c, g->pane_x0, g->row_y0,
                           g->pane_x1, g->row_y1);
    container = e->container_ref && e->container_ref[0]
                    ? e->container_ref : "docker";
    if (container[0])
      draw_text_run_modeline(h, b, container, strlen(container),
                             (double)(icx + icon_size + gap), baseline,
                             g->code_docker_x, g->row_y0,
                             g->code_docker_x + g->code_docker_w, g->row_y1,
                             c);
  }
  if (g->code_agent_w > 0) {
    /* Bred .code-h-right .code-agent keeps --clr-nb3 even on hover. */
    HostColor c = host_code_nb3_color(pal);

    if (g->code_hover == HOST_CODE_ML_AGENT)
      buf_fill_color(b, g->code_agent_x, g->row_y0,
                     g->code_agent_x + g->code_agent_w, g->row_y1,
                     pal->background);
    icx = g->code_agent_x + pad;
    icy = g->icon_y;
    if (host_entry_is_code_new(e)) {
      char agentbuf[64];

      host_draw_code_ml_icon(h, b, HOST_CODE_ML_AGENT, 0, icx, icy,
                             icon_size, s, c, g->pane_x0, g->row_y0,
                             g->pane_x1, g->row_y1);
      host_code_new_entry_agent(h, e, agentbuf, sizeof(agentbuf));
      draw_text_run_modeline(h, b, agentbuf, strlen(agentbuf),
                             (double)(icx + icon_size + gap), baseline,
                             g->code_agent_x, g->row_y0,
                             g->code_agent_x + g->code_agent_w, g->row_y1, c);
    }
    else {
      /* Bred agent icon: Unicode ⚡ (U+26A1) beside build/plan. */
      draw_text_run_modeline(h, b, HOST_CODE_AGENT_GLYPH, 3, (double)icx,
                             baseline, g->code_agent_x, g->row_y0,
                             g->code_agent_x + g->code_agent_w, g->row_y1, c);
      agent = e->agent && e->agent[0] ? e->agent : "build";
      if (agent[0])
        draw_text_run_modeline(h, b, agent, strlen(agent),
                               (double)(icx + bolt_w), baseline,
                               g->code_agent_x, g->row_y0,
                               g->code_agent_x + g->code_agent_w, g->row_y1,
                               c);
    }
  }
  if (g->code_plus_w > 0) {
    HostColor c = g->code_hover == HOST_CODE_ML_PLUS
                      ? pal->text_emph : fg;
    if (g->code_hover == HOST_CODE_ML_PLUS)
      buf_fill_color(b, g->code_plus_x, g->row_y0,
                     g->code_plus_x + g->code_plus_w, g->row_y1,
                     pal->background);
    icx = g->code_plus_x + (g->code_plus_w - icon_size) / 2;
    icy = g->icon_y;
    host_draw_code_ml_icon(h, b, HOST_CODE_ML_PLUS, 0, icx, icy,
                           icon_size, s, c, g->pane_x0, g->row_y0,
                           g->pane_x1, g->row_y1);
  }
  if (g->code_think_w > 0) {
    HostColor c = g->code_hover == HOST_CODE_ML_THINKING
                      ? pal->text_emph : fg;
    if (g->code_hover == HOST_CODE_ML_THINKING)
      buf_fill_color(b, g->code_think_x, g->row_y0,
                     g->code_think_x + g->code_think_w, g->row_y1,
                     pal->background);
    icx = g->code_think_x + (g->code_think_w - icon_size) / 2;
    icy = g->icon_y;
    host_draw_code_ml_icon(h, b, HOST_CODE_ML_THINKING,
                           g->code_thinking_mode, icx, icy, icon_size, s, c,
                           g->pane_x0, g->row_y0, g->pane_x1, g->row_y1);
  }
  if (g->code_up_w > 0) {
    HostColor c = g->code_hover == HOST_CODE_ML_UP
                      ? pal->text_emph : fg;
    if (g->code_hover == HOST_CODE_ML_UP)
      buf_fill_color(b, g->code_up_x, g->row_y0,
                     g->code_up_x + g->code_up_w, g->row_y1,
                     pal->background);
    icx = g->code_up_x + (g->code_up_w - icon_size) / 2;
    icy = g->icon_y;
    host_draw_code_ml_icon(h, b, HOST_CODE_ML_UP, 0, icx, icy, icon_size, s,
                           c, g->pane_x0, g->row_y0, g->pane_x1, g->row_y1);
  }
  if (g->code_down_w > 0) {
    HostColor c = g->code_hover == HOST_CODE_ML_DOWN
                      ? pal->text_emph : fg;
    if (g->code_hover == HOST_CODE_ML_DOWN)
      buf_fill_color(b, g->code_down_x, g->row_y0,
                     g->code_down_x + g->code_down_w, g->row_y1,
                     pal->background);
    icx = g->code_down_x + (g->code_down_w - icon_size) / 2;
    icy = g->icon_y;
    host_draw_code_ml_icon(h, b, HOST_CODE_ML_DOWN, 0, icx, icy, icon_size,
                           s, c, g->pane_x0, g->row_y0, g->pane_x1,
                           g->row_y1);
  }
  (void)focused;
}

void host_draw_modeline_row_accent(Host *h, ShmBuffer *b,
                                   const HostModeInfo *mi,
                                   const HostModelineGeom *g, int focused,
                                   const char *label, int accent_at,
                                   int input_fill, const char *dir,
                                   const ServiceViewEntry *code_entry) {
  const HostPalette *pal;
  int s;
  HostColor fg;
  HostColor icon_color;
  HostColor bg;
  int shadow;
  char label_path_buf[1024];
  const char *label_path_suffix = NULL;

  if (!h || !b || !g || g->row_y1 <= g->row_y0 || g->pane_x1 <= g->pane_x0)
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  bg = pal->status_bg;
  if (g->label_path && label) {
    size_t n = strlen(label);

    if (n > 7 && strcmp(label + n - 7, " [disk]") == 0) {
      label_path_suffix = label + n - 7;
      n -= 7;
    }
    if (n >= sizeof(label_path_buf))
      n = sizeof(label_path_buf) - 1;
    memcpy(label_path_buf, label, n);
    label_path_buf[n] = '\0';
    label = NULL;
    dir = label_path_buf;
  }
  /* Bred parity (todo 165): the modeline row is a uniform fill across the
   * pane width/height with no 1px bottom border strip; focus is conveyed by
   * the emphasis text/icon colour.  Inline Buffers filter editing paints only
   * the input field after "Buffers:" with the shared prompt input fill. */
  buf_fill_color(b, g->pane_x0, g->row_y0, g->pane_x1, g->row_y1, bg);
  if (input_fill && label && accent_at > 0 &&
      (size_t)accent_at <= strlen(label)) {
    double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
    int field_cols = display_width_segment(label, (size_t)accent_at, NULL);
    int field_x0;
    int field_x1 = g->text_x1;
    int field_y0 = g->row_y0 + 2 * s;
    int field_y1 = g->row_y1 - 2 * s;

    if (label[accent_at - 1] == ' ' && field_cols > 0)
      field_cols--;
    field_x0 = g->text_x + (int)llround((double)field_cols * cw);
    if (field_x0 < g->text_x)
      field_x0 = g->text_x;
    if (field_x1 > field_x0 && field_y1 > field_y0)
      buf_fill_color(b, field_x0, field_y0, field_x1, field_y1,
                     host_prompt_panel_input_fill(pal));
  }
  fg = focused ? pal->text_emph : pal->text_primary;
  icon_color = focused ? pal->text_emph : pal->text_primary;
  if (mi && mi->valid) {
    if (g->icon_w >= 6 && g->icon_h >= 6)
      host_draw_mode_icon(h, b, mi->icon_kind, mi->icon_name,
                          mi->badge[0] ? mi->badge : NULL, g->icon_x,
                          g->icon_y, g->icon_w, s, icon_color, g->pane_x0,
                          g->row_y0, g->pane_x1, g->row_y1);
    if (mi->modified && g->save_w >= 6 && g->save_h >= 6)
      host_draw_save_icon(b, g->save_x, g->save_y, g->save_w, s,
                          pal->text_emph, g->pane_x0, g->row_y0,
                          g->pane_x1, g->row_y1);
  }
  if (label && label[0] && g->text_x1 > g->text_x) {
    size_t label_len = strlen(label);
    double baseline = host_modeline_baseline(h, g);

    shadow = g->row_y0 + h->line_h;
    if (shadow > g->row_y1)
      shadow = g->row_y1;
    if (accent_at > 0 && (size_t)accent_at < label_len) {
      int prefix_cols = display_width_segment(label, (size_t)accent_at, NULL);
      double accent_x = (double)g->text_x +
                        (double)prefix_cols * h->cell_w;
      int prefix_clip_x1 = g->text_x1;
      int accent_clip_x0;

      if (accent_x < (double)prefix_clip_x1)
        prefix_clip_x1 = (int)ceil(accent_x);
      if (prefix_clip_x1 > g->text_x)
        draw_text_run_modeline(h, b, label, (size_t)accent_at,
                               (double)g->text_x, baseline, g->text_x,
                               g->row_y0, prefix_clip_x1, shadow, fg);
      if (accent_x < (double)g->text_x1) {
        if (accent_x < (double)g->text_x)
          accent_x = (double)g->text_x;
        accent_clip_x0 = (int)floor(accent_x);
        if (accent_clip_x0 < g->text_x)
          accent_clip_x0 = g->text_x;
        draw_text_run_modeline(h, b, label + accent_at,
                               label_len - (size_t)accent_at, accent_x,
                               baseline, accent_clip_x0, g->row_y0,
                               g->text_x1, shadow, pal->prompt_border);
      }
    }
    else
      draw_text_run_modeline(h, b, label, label_len, (double)g->text_x,
                             baseline, g->text_x, g->row_y0, g->text_x1,
                             shadow, fg);
  }
  if (code_entry && g->code_controls)
    host_draw_code_modeline_controls(h, b, g, code_entry, focused, fg);
  if (dir && dir[0] && g->dir_w > 0 && g->dir_cols > 0) {
    char fit[1024];

    if (host_modeline_fit_tail(dir, g->dir_cols, fit, sizeof(fit)) > 0 &&
        fit[0]) {
      double baseline = host_modeline_baseline(h, g);
      int hover = host_modeline_dir_hover_seg(h, g);
      int draw_col = 0;
      size_t fit_len = strlen(fit);
      int i;

      if (g->dir_seg_count <= 0) {
        draw_text_run_modeline(h, b, fit, fit_len, (double)g->dir_x,
                               baseline, g->dir_x, g->row_y0,
                               g->dir_x + g->dir_w, g->row_y1,
                               pal->text_primary);
      }
      else {
        for (i = 0; i < g->dir_seg_count; i++) {
          int sstart = g->dir_seg_start[i];
          int sw = g->dir_seg_width[i];
          size_t off0;
          size_t off1;
          size_t soff0;
          size_t soff1;

          if (sw <= 0 || sstart < draw_col)
            continue;
          off0 = host_ml_dir_byte_at_col(fit, draw_col);
          off1 = host_ml_dir_byte_at_col(fit, sstart);
          if (off1 > off0)
            draw_text_run_modeline(h, b, fit + off0, off1 - off0,
                                   (double)g->dir_x +
                                       (double)draw_col * h->cell_w,
                                   baseline, g->dir_x, g->row_y0,
                                   g->dir_x + g->dir_w, g->row_y1,
                                   pal->text_primary);
          soff0 = off1;
          soff1 = host_ml_dir_byte_at_col(fit, sstart + sw);
          if (i == hover) {
            int hx0 = (int)floor((double)g->dir_x +
                                 (double)sstart * h->cell_w);
            int hx1 = (int)ceil((double)g->dir_x +
                                (double)(sstart + sw) * h->cell_w);

            if (hx0 < g->dir_x)
              hx0 = g->dir_x;
            if (hx1 > g->dir_x + g->dir_w)
              hx1 = g->dir_x + g->dir_w;
            if (hx1 > hx0)
              buf_fill_color(b, hx0, g->row_y0, hx1, g->row_y1,
                             pal->background);
            if (soff1 > soff0)
              draw_text_run_modeline(h, b, fit + soff0, soff1 - soff0,
                                     (double)g->dir_x +
                                         (double)sstart * h->cell_w,
                                     baseline, g->dir_x, g->row_y0,
                                     g->dir_x + g->dir_w, g->row_y1,
                                     pal->text_emph);
          }
          else if (soff1 > soff0) {
            draw_text_run_modeline(h, b, fit + soff0, soff1 - soff0,
                                   (double)g->dir_x +
                                       (double)sstart * h->cell_w,
                                   baseline, g->dir_x, g->row_y0,
                                   g->dir_x + g->dir_w, g->row_y1,
                                   pal->text_primary);
          }
          draw_col = sstart + sw;
        }
        {
          size_t off0 = host_ml_dir_byte_at_col(fit, draw_col);
          size_t off1 = host_ml_dir_byte_at_col(fit, g->dir_cols);

          if (off1 > fit_len)
            off1 = fit_len;
          if (off0 < fit_len && off1 > off0)
            draw_text_run_modeline(h, b, fit + off0, off1 - off0,
                                   (double)g->dir_x +
                                       (double)draw_col * h->cell_w,
                                   baseline, g->dir_x, g->row_y0,
                                   g->dir_x + g->dir_w, g->row_y1,
                                   pal->text_primary);
        }
      }
    }
  }
  if (label_path_suffix && g->dir_w > 0 && g->dir_x + g->dir_w < g->text_x1) {
    double baseline = host_modeline_baseline(h, g);

    draw_text_run_modeline(h, b, label_path_suffix,
                           strlen(label_path_suffix),
                           (double)(g->dir_x + g->dir_w), baseline,
                           g->dir_x + g->dir_w, g->row_y0, g->text_x1,
                           g->row_y1, fg);
  }
  if (mi && mi->output && mi->output_modeline[0] && g->busy_w > 0 &&
      g->busy_cols > 0) {
    char fit[64];
    int cols;
    double baseline = host_modeline_baseline(h, g);

    cols = host_modeline_fit_head(mi->output_modeline, g->busy_cols, fit,
                                  sizeof(fit));
    if (cols > 0 && fit[0])
      draw_text_run_modeline(h, b, fit, strlen(fit), (double)g->busy_x,
                             baseline, g->busy_x, g->row_y0,
                             g->busy_x + g->busy_w, g->row_y1,
                             focused ? pal->text_emph : pal->text_primary);
  }
  if (g->close_present && g->close_w >= 6 && g->close_h >= 6 &&
      host_modeline_close_visible(h, g, focused)) {
    int clip_x0 = g->close_x > g->pane_x0 ? g->close_x : g->pane_x0;
    int clip_x1 = g->close_x + g->close_w < g->pane_x1
                      ? g->close_x + g->close_w
                      : g->pane_x1;

    /* Todo 172: Bred .bred-close uses regular --clr-text (filter-clr-text);
     * close x follows the modeline regular icon/text mapping (focused
     * text_emph, unfocused text_primary), never the red SYN_ERROR token. */
    if (clip_x1 > clip_x0)
      host_draw_modeline_close_icon(b, g->close_x, g->close_y, g->close_w,
                                    g->close_h, host_close_x_scale(h),
                                    icon_color, clip_x0,
                                    g->row_y0, clip_x1, g->row_y1);
  }
}


void host_draw_modeline_row(Host *h, ShmBuffer *b, const HostModeInfo *mi,
                            const HostModelineGeom *g, int focused,
                            const char *label, const char *dir,
                            const ServiceViewEntry *code_entry) {
  host_draw_modeline_row_accent(h, b, mi, g, focused, label, -1, 0, dir,
                                code_entry);
}


static int host_modeline_buffers_accent_at(const char *label) {
  static const char prefix[] = "Buffers: ";

  if (!label || strncmp(label, prefix, sizeof(prefix) - 1) != 0)
    return -1;
  return (int)(sizeof(prefix) - 1);
}


/* Inline Buffers filter input cursor: immediately after the modeline label
 * (after "Buffers: " when the filter is empty, after the term otherwise). */
static void host_draw_modeline_filter_cursor(Host *h, ShmBuffer *b,
                                             const HostModelineGeom *g,
                                             const char *label) {
  const HostPalette *pal;
  int s;
  int cols;
  double cw;
  int cx;
  int cx1;
  int cy0;
  int cy1;

  if (!h || !b || !g || !label || g->text_x1 <= g->text_x)
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  cols = display_width_segment(label, strlen(label), NULL);
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  cx = g->text_x + (int)llround((double)cols * cw);
  cx1 = cx + 2 * s;
  if (cx < g->text_x)
    cx = g->text_x;
  if (cx1 > g->text_x1)
    cx1 = g->text_x1;
  cy0 = g->row_y0 + 2 * s;
  cy1 = g->row_y1 - 2 * s;
  if (cx1 > cx && cy1 > cy0)
    buf_fill_color(b, cx, cy0, cx1, cy1, pal->cursor);
}


/* ---- Output view bottom busy/done footer (todo 152) -------------------- */
typedef struct {
  int visible;
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int x0, y0, x1, y1;
  int icon_x, icon_y, icon_w, icon_h;
  int text_x, text_y, text_w, text_h, text_cols;
  int text_clip_x1;
  int cwd_x, cwd_y, cwd_w, cwd_h, cwd_cols;
  int busy_bg;
  char state[16];
  char icon[16];
  char status_text[160];
  char modeline_text[32];
  char cwd_full[512];
  char cwd_fit[512];
} HostOutputFooterGeom;

static void host_output_icon_line(ShmBuffer *b, int x0, int y0, int x1,
                                  int y1, int t, HostColor color,
                                  int cx0, int cy0, int cx1, int cy1) {
  int dx = x1 - x0;
  int dy = y1 - y0;
  int steps = abs(dx) > abs(dy) ? abs(dx) : abs(dy);
  int i;

  if (t < 1)
    t = 1;
  if (steps < 1)
    steps = 1;
  for (i = 0; i <= steps; i++) {
    int px = x0 + (dx * i) / steps;
    int py = y0 + (dy * i) / steps;

    host_icon_fill(b, px - t / 2, py - t / 2, px + (t + 1) / 2,
                   py + (t + 1) / 2, color, cx0, cy0, cx1, cy1);
  }
}

static void host_output_icon_draw(Host *h, ShmBuffer *b, const char *icon,
                                  int x, int y, int size, int scale,
                                  HostColor fg, HostColor bg, int cx0, int cy0,
                                  int cx1, int cy1) {
  int t;

  if (!h || !b || !icon || size < 4)
    return;
  t = size / 7;
  if (t < scale)
    t = scale > 0 ? scale : 1;
  if (t > size / 3)
    t = size / 3;
  if (t < 1)
    t = 1;
  if (strcmp(icon, "wave") == 0) {
    /* Bred shell/compile busy footer renders the literal 🌊 emoji (U+1F30A,
     * 2 cells); draw it through the text renderer/fallback inside the icon
     * slot instead of the old procedural two-line wave. */
    draw_text_run(h, b, "\xf0\x9f\x8c\x8a", 4, (double)x,
                  (double)y + (double)size * 0.875, x, y, x + size,
                  y + size, fg, 0);
    return;
  }
  if (strcmp(icon, "check") == 0) {
    int midx = x + size * 42 / 100;
    int midy = y + size * 68 / 100;

    host_output_icon_line(b, x + size * 15 / 100, y + size * 52 / 100, midx,
                          midy, t + scale, fg, cx0, cy0, cx1, cy1);
    host_output_icon_line(b, midx, midy, x + size * 86 / 100,
                          y + size * 24 / 100, t + scale, fg, cx0, cy0, cx1,
                          cy1);
    return;
  }
  if (strcmp(icon, "cross") == 0) {
    int a0 = x + size * 24 / 100;
    int b0 = x + size * 76 / 100;

    host_output_icon_line(b, a0, y + size * 24 / 100, b0,
                          y + size * 76 / 100, t + scale, fg, cx0, cy0, cx1,
                          cy1);
    host_output_icon_line(b, b0, y + size * 24 / 100, a0,
                          y + size * 76 / 100, t + scale, fg, cx0, cy0, cx1,
                          cy1);
    return;
  }
  if (strcmp(icon, "skull") == 0) {
    int head_x0 = x + size * 18 / 100;
    int head_x1 = x + size * 82 / 100;
    int head_y0 = y + size * 12 / 100;
    int head_y1 = y + size * 62 / 100;
    int jaw_x0 = x + size * 30 / 100;
    int jaw_x1 = x + size * 70 / 100;
    int jaw_y0 = head_y1;
    int jaw_y1 = y + size * 86 / 100;
    int eye = size / 6;

    if (eye < 2)
      eye = 2;
    host_icon_fill(b, head_x0, head_y0, head_x1, head_y1, fg, cx0, cy0,
                   cx1, cy1);
    host_icon_fill(b, jaw_x0, jaw_y0, jaw_x1, jaw_y1, fg, cx0, cy0, cx1,
                   cy1);
    host_icon_fill(b, x + size * 30 / 100, y + size * 34 / 100,
                   x + size * 30 / 100 + eye, y + size * 34 / 100 + eye, bg,
                   cx0, cy0, cx1, cy1);
    host_icon_fill(b, x + size * 69 / 100 - eye, y + size * 34 / 100,
                   x + size * 69 / 100, y + size * 34 / 100 + eye, bg, cx0,
                   cy0, cx1, cy1);
    host_icon_fill(b, x + size * 46 / 100, y + size * 48 / 100,
                   x + size * 54 / 100, y + size * 54 / 100, bg, cx0, cy0,
                   cx1, cy1);
    host_icon_fill(b, x + size * 46 / 100, jaw_y0, x + size * 50 / 100,
                   jaw_y1, bg, cx0, cy0, cx1, cy1);
    host_icon_fill(b, x + size * 55 / 100, jaw_y0, x + size * 59 / 100,
                   jaw_y1, bg, cx0, cy0, cx1, cy1);
    return;
  }
  if (strcmp(icon, "question") == 0) {
    double baseline = (double)y + (double)h->ascent_px * (double)size /
                      (double)(h->line_h > 0 ? h->line_h : 1);
    double pen = (double)x + ((double)size - h->cell_w) / 2.0;

    draw_text_run(h, b, "?", 1, pen, baseline, x, y, x + size, y + size, fg,
                  0);
    return;
  }
  host_icon_fill(b, x + size / 3, y + size / 3, x + size * 2 / 3,
                 y + size * 2 / 3, fg, cx0, cy0, cx1, cy1);
}

static int host_output_footer_build(const Host *h, const ServiceViewEntry *ae,
                                    const ServicePane *p, int x0, int x1,
                                    int content_y0, int content_rows, int y1,
                                    HostOutputFooterGeom *g) {
  const HostPalette *pal = h ? host_palette(h) : NULL;
  HostModeInfo mi;
  int s;
  int line_h;
  int out_lines;
  int first_line;
  int footer_row;
  int row_top;
  int row_h;
  int left;
  int right;
  int icon_size;
  int status_px;
  int cwd_start;
  char raw[4096];
  char shortp[4096];

  if (!h || !ae || !p || !g || !pal || h->line_h <= 0 ||
      !host_entry_is_output(ae))
    return 0;
  if (host_pane_output_footer_rows(h, p) <= 0)
    return 0;
  line_h = h->line_h;
  if (y1 - content_y0 < line_h)
    return 0;
  /* Bred .shell-exit-w sits after the final output line and scrolls with the
   * content, rather than staying pinned to the pane bottom. */
  out_lines = service_entry_line_count(ae);
  if (out_lines < 0)
    out_lines = 0;
  first_line = p->first_line > 0 ? p->first_line : 0;
  footer_row = out_lines - first_line;
  if (footer_row < 0 || footer_row >= content_rows)
    return 0;
  row_top = content_y0 + footer_row * line_h;
  if (row_top < content_y0 || row_top >= y1)
    return 0;
  memset(g, 0, sizeof(*g));
  s = h->scale > 0 ? h->scale : 1;
  g->visible = 1;
  g->pane_x0 = x0;
  g->pane_x1 = x1;
  g->pane_y0 = content_y0;
  g->pane_y1 = y1;
  g->x0 = x0 + s;
  if (g->x0 > x1)
    g->x0 = x1;
  g->x1 = x1;
  g->y0 = row_top;
  g->y1 = row_top + line_h;
  if (g->y1 > y1)
    g->y1 = y1;
  row_h = g->y1 - g->y0;
  if (row_h < 1)
    return 0;
  memset(&mi, 0, sizeof(mi));
  host_mode_info_for_entry(ae, &mi);
  snprintf(g->state, sizeof(g->state), "%s", mi.output_state);
  snprintf(g->icon, sizeof(g->icon), "%s", mi.output_icon);
  snprintf(g->status_text, sizeof(g->status_text), "%s",
           mi.output_status_text);
  snprintf(g->modeline_text, sizeof(g->modeline_text), "%s",
           mi.output_modeline);
  g->busy_bg = mi.output_running ? 1 : 0;
  left = x0 + 4 * s;
  if (left < x0)
    left = x0;
  /* Keep the right-aligned cwd clear of a vertical scrollbar that now spans
   * the footer content row too. */
  right = x1 - 4 * s;
  if (out_lines + 1 > content_rows)
    right -= SCROLLBAR_W_LOGICAL * s;
  if (right < left)
    right = left;
  icon_size = row_h - 6 * s;
  if (icon_size < 6)
    icon_size = 6;
  if (icon_size > row_h - 2 * s)
    icon_size = row_h - 2 * s;
  if (icon_size < 1)
    icon_size = 1;
  if (icon_size > row_h)
    icon_size = row_h;
  if (strcmp(g->icon, "wave") == 0 && h->cell_w > 0.0) {
    int wave_size = (int)llround(2.0 * h->cell_w);

    if (wave_size < 6)
      wave_size = 6;
    if (wave_size > row_h)
      wave_size = row_h;
    if (wave_size < 1)
      wave_size = 1;
    icon_size = wave_size;
  }
  g->icon_x = left;
  g->icon_y = g->y0 + (row_h - icon_size) / 2;
  g->icon_w = icon_size;
  g->icon_h = icon_size;
  if (g->icon_x + g->icon_w > right)
    g->icon_w = right > g->icon_x ? right - g->icon_x : 0;
  if (g->icon_w > 0 && g->icon_x + g->icon_w > x1)
    g->icon_w = x1 > g->icon_x ? x1 - g->icon_x : 0;
  if (g->icon_h > row_h)
    g->icon_h = row_h;
  g->text_x = left + icon_size + 2 * s;
  if (g->text_x > right)
    g->text_x = right;
  g->text_y = g->y0;
  g->text_h = row_h;
  g->text_cols = display_width_segment(g->status_text,
                                       strlen(g->status_text), NULL);
  status_px = (int)llround((double)g->text_cols * h->cell_w);
  g->text_w = status_px;
  g->text_clip_x1 = right;
  raw[0] = '\0';
  if (ae->output_cwd && ae->output_cwd[0])
    snprintf(raw, sizeof(raw), "%s", ae->output_cwd);
  else if (ae->current_dir && ae->current_dir[0])
    snprintf(raw, sizeof(raw), "%s", ae->current_dir);
  if (raw[0]) {
    char abs[4096];

    if (host_current_dir_abs(h, raw, abs, sizeof(abs)) == 0 &&
        abs[0] == '/')
      snprintf(raw, sizeof(raw), "%s", abs);
    host_dir_short_home(raw, shortp, sizeof(shortp));
    host_close_buffer_safe_target(shortp, g->cwd_full, sizeof(g->cwd_full));
  }
  cwd_start = g->text_x + status_px + 3 * s;
  if (cwd_start < right && g->cwd_full[0] && h->cell_w > 0.0) {
    int avail_px = right - cwd_start;
    int max_cols = (int)floor((double)avail_px / h->cell_w);
    int cols;

    if (max_cols > 0) {
      cols = host_modeline_fit_tail(g->cwd_full, max_cols, g->cwd_fit,
                                    sizeof(g->cwd_fit));
      if (cols > max_cols)
        cols = max_cols;
      if (cols > 0 && g->cwd_fit[0]) {
        int wpx = (int)llround((double)cols * h->cell_w);
        int dx;

        if (wpx > avail_px) {
          cols--;
          if (cols > 0) {
            (void)host_modeline_fit_tail(g->cwd_full, cols, g->cwd_fit,
                                         sizeof(g->cwd_fit));
            wpx = (int)llround((double)cols * h->cell_w);
          }
          else
            wpx = 0;
        }
        if (cols > 0 && wpx > 0 && wpx <= avail_px) {
          dx = right - wpx;
          if (dx < cwd_start)
            dx = cwd_start;
          g->cwd_x = dx;
          g->cwd_y = g->y0;
          g->cwd_w = wpx;
          g->cwd_h = row_h;
          g->cwd_cols = cols;
          g->text_clip_x1 = dx > g->text_x + 2 * s ? dx - 2 * s : g->text_x;
        }
      }
    }
  }
  if (g->text_clip_x1 < g->text_x)
    g->text_clip_x1 = g->text_x;
  if (g->text_clip_x1 > right)
    g->text_clip_x1 = right;
  (void)content_rows;
  return 1;
}

static void host_output_footer_draw(Host *h, ShmBuffer *b,
                                    const HostOutputFooterGeom *g) {
  const HostPalette *pal;
  HostColor fg;
  HostColor bg;
  double baseline;

  if (!h || !b || !g || !g->visible || g->y1 <= g->y0 || g->x1 <= g->x0)
    return;
  pal = host_palette(h);
  /* Bred --clr-busy maps to --clr-fill-aux-light; the palette equivalent is
   * prompt_bg (solarized dark #084048 / light #e8ead8 match Bred exactly;
   * modern uses the accent-tinted prompt_bg #132942 / #e9eff6). */
  bg = g->busy_bg ? pal->prompt_bg : pal->background;
  fg = pal->text_emph;
  buf_fill_color(b, g->x0, g->y0, g->x1, g->y1, bg);
  if (g->icon_w > 0 && g->icon_h > 0)
    host_output_icon_draw(h, b, g->icon, g->icon_x, g->icon_y,
                          g->icon_w < g->icon_h ? g->icon_w : g->icon_h,
                          h->scale > 0 ? h->scale : 1, fg, bg, g->x0, g->y0,
                          g->x1, g->y1);
  baseline = (double)g->y0 + (double)h->ascent_px;
  if (g->text_x < g->text_clip_x1 && g->status_text[0]) {
    if (strcmp(g->state, "exit") == 0)
      draw_text_run_scaled(h, b, g->status_text, strlen(g->status_text),
                           (double)g->text_x, baseline, 1.0, 1, g->text_x,
                           g->y0, g->text_clip_x1, g->y1, fg);
    else
      draw_text_run(h, b, g->status_text, strlen(g->status_text),
                    (double)g->text_x, baseline, g->text_x, g->y0,
                    g->text_clip_x1, g->y1, fg, 0);
  }
  if (g->cwd_w > 0 && g->cwd_cols > 0 && g->cwd_fit[0]) {
    draw_text_run(h, b, g->cwd_fit, strlen(g->cwd_fit), (double)g->cwd_x,
                  baseline, g->cwd_x, g->y0, g->cwd_x + g->cwd_w, g->y1,
                  pal->text_primary, 0);
  }
}

/* Recompute output footer geometry for an arbitrary pane (logs/row hashes);
 * mirrors draw_service_panes prompt-panel/goto/confirm content shifts. */
static int host_output_footer_pane_geom(const Host *h, const ServiceView *v,
                                        const ServicePane *p, int x0, int y0,
                                        int x1, int y1,
                                        HostOutputFooterGeom *g) {
  const ServiceViewEntry *ae;
  int content_rows;
  int content_y0;
  int line_h;

  if (!h || !v || !p || !g || h->line_h <= 0 || p->cols <= 0 || p->rows <= 0)
    return 0;
  ae = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (!ae || !host_entry_is_output(ae) ||
      host_pane_output_footer_rows(h, p) <= 0)
    return 0;
  line_h = h->line_h;
  content_rows = host_pane_render_rows(h, p);
  content_y0 = y0 + host_pane_modeline_rows(h, p) * line_h;
  if (content_y0 > y1)
    content_y0 = y1;
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
    int shift = host_prompt_panel_shift_rows(h, p);

    if (!host_prompt_panel_bottom_kind(h))
      content_y0 += shift * line_h;
    content_rows -= shift;
    if (content_rows < 1)
      content_rows = 1;
  }
  else if (h->host_prompt_active &&
           host_prompt_is_yesno(h->host_prompt_kind) &&
           p == host_confirm_pane(h)) {
    int shift = host_confirm_shift_rows(h, p);

    content_y0 += shift * line_h;
    content_rows -= shift;
    if (content_rows < 1)
      content_rows = 1;
  }
  else if (host_prompt_inline_goto_line(h) &&
           p == service_active_pane(v)) {
    content_y0 += line_h;
    content_rows -= 1;
    if (content_rows < 1)
      content_rows = 1;
  }
  if (content_y0 > y1)
    content_y0 = y1;
  return host_output_footer_build(h, ae, p, x0, x1, content_y0,
                                  content_rows, y1, g);
}

static const char *host_mode_icon_kind_name(int kind) {
  switch (kind) {
  case HOST_MODE_ICON_TEXT:
    return "text";
  case HOST_MODE_ICON_DIR:
    return "dir";
  case HOST_MODE_ICON_ROBOT:
    return "robot";
  case HOST_MODE_ICON_CODE_OVERVIEW:
    return "code-overview";
  case HOST_MODE_ICON_SHELL:
    return "shell";
  case HOST_MODE_ICON_OPTIONS:
    return "options";
  case HOST_MODE_ICON_BADGE:
    return "badge";
  default:
    return "none";
  }
}


/* Comment tokens from the lexical language table for the describe-buffer
 * "Comment Token: Line/Block" rows. */
void host_mode_comment_tokens(const char *lang, char *line,
                                     size_t linecap, char *block,
                                     size_t blockcap) {
  int i;
  int found = 0;
  SyntaxLang id = SYN_LANG_PLAIN;

  if (line && linecap)
    line[0] = '\0';
  if (block && blockcap)
    block[0] = '\0';
  if (!lang || !lang[0])
    return;
  for (i = 0; i < (int)(sizeof(syntax_specs) / sizeof(syntax_specs[0])); i++) {
    if (strcmp(syntax_specs[i].name, lang) == 0) {
      id = syntax_specs[i].lang;
      found = 1;
      if (line && linecap) {
        if (syntax_specs[i].line_comment)
          snprintf(line, linecap, "%s", syntax_specs[i].line_comment);
        else if (syntax_specs[i].hash_comment)
          snprintf(line, linecap, "%s", "#");
      }
      if (block && blockcap && syntax_specs[i].block_comment)
        snprintf(block, blockcap, "%s", "/* ... */");
      break;
    }
  }
  if (!found)
    return;
  if (block && blockcap && (id == SYN_LANG_HTML || id == SYN_LANG_XML))
    snprintf(block, blockcap, "%s", "<!-- ... -->");
}


static unsigned short host_badge_font3x5(char ch) {
  static const unsigned short rows[26][5] = {
    { 2, 5, 7, 5, 5 }, { 6, 5, 6, 5, 6 }, { 7, 4, 4, 4, 7 },
    { 6, 5, 5, 5, 6 }, { 7, 4, 6, 4, 7 }, { 7, 4, 6, 4, 4 },
    { 7, 4, 5, 5, 7 }, { 5, 5, 7, 5, 5 }, { 7, 2, 2, 2, 7 },
    { 1, 1, 1, 5, 2 }, { 5, 5, 6, 5, 5 }, { 4, 4, 4, 4, 7 },
    { 5, 7, 5, 5, 5 }, { 5, 7, 7, 5, 5 }, { 7, 5, 5, 5, 7 },
    { 7, 5, 7, 4, 4 }, { 7, 5, 5, 7, 1 }, { 6, 5, 6, 5, 5 },
    { 7, 4, 7, 1, 7 }, { 7, 2, 2, 2, 2 }, { 5, 5, 5, 5, 7 },
    { 5, 5, 5, 5, 2 }, { 5, 5, 5, 7, 5 }, { 5, 5, 2, 5, 5 },
    { 5, 5, 2, 2, 2 }, { 7, 1, 2, 4, 7 }
  };
  int idx = -1;

  if (ch >= 'a' && ch <= 'z')
    ch = (char)(ch - 'a' + 'A');
  if (ch >= 'A' && ch <= 'Z')
    idx = ch - 'A';
  if (idx < 0)
    return 0;
  {
    int r;
    unsigned short bits = 0;

    for (r = 0; r < 5; r++)
      bits |= (unsigned short)((rows[idx][r] & 7) << (r * 3));
    return bits;
  }
}


static void host_draw_badge_char(ShmBuffer *b, char ch, int x, int y,
                                 int g, HostColor color, int clip_x0,
                                 int clip_y0, int clip_x1, int clip_y1) {
  unsigned short bits = host_badge_font3x5(ch);
  int row;
  int col;

  for (row = 0; row < 5; row++)
    for (col = 0; col < 3; col++) {
      if (bits & (1u << (row * 3 + (2 - col))))
        host_icon_fill(b, x + col * g, y + row * g, x + (col + 1) * g,
                       y + (row + 1) * g, color, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    }
}


/* Mode/language glyphs from the fetched Bootstrap Icons font (MIT). The font
 * file itself is not committed; codepoints are a stable lookup table. */
FT_ULong host_icon_font_codepoint(const char *icon_name) {
  static const struct {
    const char *name;
    FT_ULong codepoint;
  } glyphs[] = {
    { "text", 0xf38bUL },       /* file-earmark-text */
    { "dir", 0xf3d1UL },        /* folder-fill */
    { "robot", 0xf6b1UL },      /* robot */
    { "shell", 0xf5c3UL },      /* terminal */
    { "compile", 0xf3e2UL },    /* gear-fill */
    { "letter-g", 0xf362UL },   /* file-earmark-code */
    { "letter-c", 0xf2c8UL },   /* code */
    { "javascript", 0xf74cUL }, /* filetype-js */
    { "python", 0xf75cUL },     /* filetype-py */
    { "json", 0xf791UL },       /* filetype-json */
    { "markdown", 0xf750UL },   /* filetype-md */
    { "letter-d", 0xf364UL },   /* file-earmark-diff */
    { "letter-s", 0xf7f5UL },   /* filetype-sql */
    { "html", 0xf749UL },       /* filetype-html */
    { "letter-x", 0xf76bUL },   /* filetype-xml */
    { "letter-m", 0xf3ffUL },   /* hammer */
    { "css", 0xf742UL },        /* filetype-css */
  };
  size_t i;

  if (!icon_name || !icon_name[0])
    return 0;
  for (i = 0; i < sizeof(glyphs) / sizeof(glyphs[0]); i++) {
    if (strcmp(icon_name, glyphs[i].name) == 0)
      return glyphs[i].codepoint;
  }
  return 0;
}


/* Bounded 14px-class native vector mode icons. Prefers the fetched icon font
 * when present, then falls back to procedural geometry so a checkout without
 * assets still renders. Geometry is derived from the icon box and scale and
 * coloured by the caller from the active theme palette. */
void host_draw_mode_icon(Host *h, ShmBuffer *b, int kind,
                                const char *icon_name, const char *badge,
                                int x, int y, int size, int scale,
                                HostColor color, int clip_x0, int clip_y0,
                                int clip_x1, int clip_y1) {
  int t;
  int x0 = x;
  int y0 = y;
  int x1 = x + size;
  int y1 = y + size;

  if (!b || size < 6 || scale < 1 || kind == HOST_MODE_ICON_NONE)
    return;
  if (h && host_icon_font_ensure(h) && h->icon_face) {
    FT_ULong cp = host_icon_font_codepoint(icon_name);
    FT_UInt glyph_id = cp ? FT_Get_Char_Index(h->icon_face, cp) : 0;

    if (glyph_id) {
      const HostGlyphEntry *ge =
          host_glyph_get_face(h, h->icon_face, glyph_id, size);

      if (ge && ge->width > 0 && ge->height > 0) {
        int origin_x = x + (size - ge->width) / 2;
        int origin_y = y + (size - ge->height) / 2;

        host_blit_glyph(h, b, ge, origin_x, origin_y, clip_x0, clip_y0,
                        clip_x1, clip_y1, color, 0);
        return;
      }
    }
  }
  t = 2 * scale;
  if (t > size / 4)
    t = size / 4;
  if (t < 1)
    t = 1;
  if (kind == HOST_MODE_ICON_OPTIONS) {
    host_draw_options_icon(b, x, y, size, size, (double)scale, color,
                           clip_x0, clip_y0, clip_x1, clip_y1);
    return;
  }
  if (kind == HOST_MODE_ICON_TEXT) {
    int gap = size / 4;
    int ly;

    if (gap < t)
      gap = t;
    for (ly = 0; ly < 3; ly++) {
      int yy = y0 + (size - 3 * gap) / 2 + ly * gap;
      int ex = x1 - ((ly == 1) ? size / 4 : size / 8);

      host_icon_fill(b, x0 + size / 8, yy, ex, yy + t, color, clip_x0,
                     clip_y0, clip_x1, clip_y1);
    }
    return;
  }
  if (kind == HOST_MODE_ICON_DIR) {
    int tab_w = size * 45 / 100;
    int body_y = y0 + size / 4;

    /* Folder tab and body outline. */
    host_icon_fill(b, x0 + size / 12, y0 + size / 8,
                   x0 + size / 12 + tab_w, body_y, color, clip_x0, clip_y0,
                   clip_x1, clip_y1);
    host_icon_fill(b, x0 + size / 12, body_y, x1 - size / 12,
                   body_y + t, color, clip_x0, clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, x0 + size / 12, y1 - size / 8 - t,
                   x1 - size / 12, y1 - size / 8, color, clip_x0, clip_y0,
                   clip_x1, clip_y1);
    host_icon_fill(b, x0 + size / 12, body_y, x0 + size / 12 + t,
                   y1 - size / 8, color, clip_x0, clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, x1 - size / 12 - t, body_y, x1 - size / 12,
                   y1 - size / 8, color, clip_x0, clip_y0, clip_x1, clip_y1);
    return;
  }
  if (kind == HOST_MODE_ICON_ROBOT) {
    int head_y = y0 + size * 30 / 100;
    int head_bot = y1 - size * 12 / 100;
    int eye = t > scale ? t : scale;
    int eye_y = head_y + (head_bot - head_y) / 2 - eye / 2;
    int ex1 = x0 + size * 36 / 100;
    int ex2 = x0 + size * 64 / 100 - eye;
    int fx0 = x0 + size * 18 / 100;
    int fx1 = x1 - size * 18 / 100;

    /* Antenna, head outline, eyes. */
    host_icon_fill(b, x0 + size / 2 - scale / 2, y0 + size / 10,
                   x0 + size / 2 + (scale + 1) / 2, head_y, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, x0 + size / 2 - t, y0 + size / 10,
                   x0 + size / 2 + t, y0 + size / 10 + t, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_y, fx1, head_y + t, color, clip_x0, clip_y0,
                   clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_bot - t, fx1, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_y, fx0 + t, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx1 - t, head_y, fx1, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, ex1, eye_y, ex1 + eye, eye_y + eye, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, ex2, eye_y, ex2 + eye, eye_y + eye, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    return;
  }
  if (kind == HOST_MODE_ICON_CODE_OVERVIEW) {
    int u = scale > 0 ? scale : 1;
    int head_y = y0 + (size * 30) / 100;
    int head_bot = y1 - (size * 10) / 100;
    int fx0 = x0 + (size * 10) / 100;
    int fx1 = x1 - (size * 10) / 100;
    int ix0 = fx0 + u;
    int ix1 = fx1 - u;
    int iy0 = head_y + u;
    int iy1 = head_bot - u;
    int chev_w = 3 * u;
    int chev_h = 5 * u;
    int gap = 2 * u;
    int total = 2 * chev_w + gap;

    /* Code buffer robot head/antenna family; eyes are code brackets. */
    host_icon_fill(b, x0 + size / 2 - u / 2, y0 + size / 10,
                   x0 + size / 2 + (u + 1) / 2, head_y, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, x0 + size / 2 - u, y0 + size / 10,
                   x0 + size / 2 + u, y0 + size / 10 + u, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_y, fx1, head_y + u, color, clip_x0, clip_y0,
                   clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_bot - u, fx1, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx0, head_y, fx0 + u, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    host_icon_fill(b, fx1 - u, head_y, fx1, head_bot, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
    if (ix1 - ix0 >= total && iy1 - iy0 >= chev_h) {
      int left_x = ix0 + (ix1 - ix0 - total) / 2;
      int right_x = left_x + chev_w + gap;
      int eye_y = iy0 + (iy1 - iy0 - chev_h) / 2;
      int r;

      for (r = 0; r < 5; r++) {
        int off = (r < 2 ? 2 - r : (r > 2 ? r - 2 : 0)) * u;
        int y_r = eye_y + r * u;

        host_icon_fill(b, left_x + off, y_r, left_x + off + u, y_r + u,
                       color, clip_x0, clip_y0, clip_x1, clip_y1);
        host_icon_fill(b, right_x + (2 * u - off), y_r,
                       right_x + (2 * u - off) + u, y_r + u, color, clip_x0,
                       clip_y0, clip_x1, clip_y1);
      }
    } else {
      int eye = u;
      int ey = iy0 + (iy1 - iy0 - eye) / 2;
      int ex1 = ix0 + ((ix1 - ix0) * 20) / 100;
      int ex2 = ix1 - eye - ((ix1 - ix0) * 20) / 100;

      if (ey < iy0)
        ey = iy0;
      host_icon_fill(b, ex1, ey, ex1 + eye, ey + eye, color, clip_x0,
                     clip_y0, clip_x1, clip_y1);
      host_icon_fill(b, ex2, ey, ex2 + eye, ey + eye, color, clip_x0,
                     clip_y0, clip_x1, clip_y1);
    }
    return;
  }
  if (kind == HOST_MODE_ICON_SHELL) {
    int mid = y0 + size / 2;
    int step = t > 1 ? t : 1;
    int i;
    int base = y1 - size / 4;

    /* Prompt chevron ">" and underscore. */
    for (i = 0; i < size / 3; i++) {
      int yy = y0 + size / 4 + i;
      int xx = x0 + size / 6 + i / 2;

      host_icon_fill(b, xx, yy, xx + t, yy + t, color, clip_x0, clip_y0,
                     clip_x1, clip_y1);
      yy = mid - i;
      if (yy >= y0 && yy < y1) {
        host_icon_fill(b, xx, yy, xx + t, yy + t, color, clip_x0, clip_y0,
                       clip_x1, clip_y1);
      }
    }
    (void)step;
    host_icon_fill(b, x0 + size / 2, base, x1 - size / 8, base + t, color,
                   clip_x0, clip_y0, clip_x1, clip_y1);
    return;
  }
  /* Badge with 1-2 tiny glyph cells (language / fallback letter icon). */
  {
    char text[3];
    int n = 0;
    int cols;
    int g;
    int gw;
    int gh;
    int ox;
    int oy;
    int i;

    if (badge && badge[0]) {
      text[n++] = badge[0];
      if (badge[1])
        text[n++] = badge[1];
    }
    if (n == 0)
      text[n++] = '?';
    text[n] = '\0';
    cols = n * 3 + (n - 1);
    g = size / (cols + 2);
    if (g < 1)
      g = 1;
    gw = cols * g;
    gh = 5 * g;
    ox = x + (size - gw) / 2;
    oy = y + (size - gh) / 2;
    for (i = 0; i < n; i++) {
      host_draw_badge_char(b, text[i], ox + i * 4 * g, oy, g, color, clip_x0,
                           clip_y0, clip_x1, clip_y1);
    }
  }
}


static const char *syntax_pass_state_name(int state) {
  switch (state) {
  case SYN_PASS_DISABLED:
    return "disabled";
  case SYN_PASS_BUDGET:
    return "budget";
  case SYN_PASS_UNSUPPORTED:
    return "unsupported";
  case SYN_PASS_OVERFLOW:
    return "overflow";
  case SYN_PASS_INVALID:
    return "invalid";
  default:
    return "ok";
  }
}


static int syntax_pass_state_rank(int state) {
  switch (state) {
  case SYN_PASS_DISABLED:
    return 5;
  case SYN_PASS_BUDGET:
    return 4;
  case SYN_PASS_UNSUPPORTED:
    return 3;
  case SYN_PASS_OVERFLOW:
    return 2;
  case SYN_PASS_INVALID:
    return 1;
  default:
    return 0;
  }
}


static void syntax_pass_note_state(HostSyntax *st, int state) {
  if (syntax_pass_state_rank(state) >
      syntax_pass_state_rank(st->pass_state))
    st->pass_state = state;
}


static void syntax_pass_note_lang(HostSyntax *st, SyntaxLang lang) {
  if (st->pass_lang < 0)
    st->pass_lang = (int)lang;
  else if (st->pass_lang != (int)lang)
    st->pass_lang = SYN_LANG_MIXED;
}


static unsigned long long syntax_hash_bytes(const char *s, size_t len) {
  unsigned long long h = 1469598103934665603ULL;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (unsigned char)s[i];
    h *= 1099511628211ULL;
  }
  h ^= (unsigned long long)len * 0x9e3779b97f4a7c15ULL;
  return h;
}


static int syntax_is_ident_start(unsigned char c) {
  return isalpha(c) || c == '_' || c == '$';
}


static int syntax_is_ident_char(unsigned char c) {
  return isalnum(c) || c == '_' || c == '$';
}


static int syntax_check_line(const char *s, size_t len) {
  size_t i = 0;
  int col = 0;

  if (len > HOST_SYNTAX_MAX_LINE_BYTES)
    return SYN_LINE_BUDGET;
  while (i < len) {
    unsigned char c = (unsigned char)s[i];

    if (c == 0)
      return SYN_LINE_INVALID;
    if (c == '\t') {
      col += TAB_WIDTH - (col % TAB_WIDTH);
      i++;
    }
    else if (c == '\r') {
      col++;
      i++;
    }
    else if (c < 0x20 || c == 0x7f) {
      return SYN_LINE_INVALID;
    }
    else if (c < 0x80) {
      col++;
      i++;
    }
    else {
      int n;
      unsigned int cp;
      size_t k;

      if (c >= 0xc2 && c <= 0xdf) {
        n = 2;
        cp = c & 0x1f;
      }
      else if (c >= 0xe0 && c <= 0xef) {
        n = 3;
        cp = c & 0x0f;
      }
      else if (c >= 0xf0 && c <= 0xf4) {
        n = 4;
        cp = c & 0x07;
      }
      else
        return SYN_LINE_INVALID;
      if (i + (size_t)n > len)
        return SYN_LINE_INVALID;
      for (k = 1; k < (size_t)n; k++) {
        unsigned char cc = (unsigned char)s[i + k];

        if ((cc & 0xc0) != 0x80)
          return SYN_LINE_INVALID;
        cp = (cp << 6) | (cc & 0x3f);
      }
      if (n == 3 && (cp < 0x800 || (cp >= 0xd800 && cp <= 0xdfff)))
        return SYN_LINE_INVALID;
      if (n == 4 && (cp < 0x10000 || cp > 0x10ffff))
        return SYN_LINE_INVALID;
      col++;
      i += (size_t)n;
    }
    if (col > HOST_SYNTAX_MAX_DISPLAY_COLS)
      return SYN_LINE_BUDGET;
  }
  return SYN_LINE_OK;
}


static void syntax_span_add(SyntaxSpanOut *so, int start, int end, int cls) {
  if (end <= start || cls == SYN_PLAIN)
    return;
  if (so->n > 0 && so->out[so->n - 1].cls == cls &&
      so->out[so->n - 1].end == start) {
    so->out[so->n - 1].end = end;
    return;
  }
  if (so->n >= so->max || so->n >= HOST_SYNTAX_MAX_SPANS) {
    so->overflow = 1;
    return;
  }
  so->out[so->n].start = start;
  so->out[so->n].end = end;
  so->out[so->n].cls = (unsigned char)cls;
  so->n++;
}


static size_t syntax_scan_quoted(const char *s, size_t len, size_t start,
                                 char quote, int escapes, int *closed) {
  size_t i = start + 1;

  while (i < len) {
    if (escapes && s[i] == '\\') {
      i += i + 1 < len ? 2 : 1;
      continue;
    }
    if (s[i] == quote) {
      *closed = 1;
      return i + 1;
    }
    i++;
  }
  *closed = 0;
  return len;
}


static size_t syntax_scan_sql_quoted(const char *s, size_t len, size_t start,
                                    char quote) {
  size_t i = start + 1;

  while (i < len) {
    if (s[i] == '\\') {
      i += i + 1 < len ? 2 : 1;
      continue;
    }
    if (s[i] == quote) {
      if (i + 1 < len && s[i + 1] == quote) {
        i += 2;
        continue;
      }
      return i + 1;
    }
    i++;
  }
  return len;
}


static size_t syntax_scan_triple(const char *s, size_t len, size_t start,
                                 char quote, int *closed) {
  size_t i = start + 3;

  while (i + 2 < len) {
    if (s[i] == '\\') {
      i += 2;
      continue;
    }
    if (s[i] == quote && s[i + 1] == quote && s[i + 2] == quote) {
      *closed = 1;
      return i + 3;
    }
    i++;
  }
  *closed = 0;
  return len;
}


static size_t syntax_scan_raw_quote(const char *s, size_t len, size_t start,
                                    char quote, int *closed) {
  size_t i = start + 1;

  while (i < len) {
    if (s[i] == quote) {
      *closed = 1;
      return i + 1;
    }
    i++;
  }
  *closed = 0;
  return len;
}


static size_t syntax_scan_regex(const char *s, size_t len, size_t start,
                                int *ok) {
  size_t i = start + 1;
  int in_class = 0;

  while (i < len) {
    unsigned char c = (unsigned char)s[i];

    if (c == '\\') {
      i += i + 1 < len ? 2 : 1;
      continue;
    }
    if (c == '[') {
      in_class = 1;
      i++;
      continue;
    }
    if (c == ']') {
      in_class = 0;
      i++;
      continue;
    }
    if (c == '/' && !in_class) {
      i++;
      while (i < len && isalpha((unsigned char)s[i]))
        i++;
      *ok = 1;
      return i;
    }
    i++;
  }
  *ok = 0;
  return start + 1;
}


static size_t syntax_scan_number(const char *s, size_t len, size_t start) {
  size_t i = start;

  if (s[i] == '0' && i + 1 < len &&
      (s[i + 1] == 'x' || s[i + 1] == 'X' || s[i + 1] == 'b' ||
       s[i + 1] == 'B' || s[i + 1] == 'o' || s[i + 1] == 'O')) {
    i += 2;
    while (i < len &&
           (isalnum((unsigned char)s[i]) || s[i] == '_'))
      i++;
    return i;
  }
  while (i < len &&
         (isdigit((unsigned char)s[i]) || s[i] == '_' || s[i] == '.'))
    i++;
  if (i < len &&
      (s[i] == 'e' || s[i] == 'E' || s[i] == 'p' || s[i] == 'P')) {
    i++;
    if (i < len && (s[i] == '+' || s[i] == '-'))
      i++;
    while (i < len &&
           (isdigit((unsigned char)s[i]) || s[i] == '_'))
      i++;
  }
  while (i < len && isalpha((unsigned char)s[i]))
    i++;
  return i;
}


static int syntax_trim_start(const char *s, size_t len, int start) {
  int i = start;

  while (i < (int)len && (s[i] == ' ' || s[i] == '\t'))
    i++;
  return i;
}


static void syntax_scan_diff_line(const char *s, size_t len,
                                  SyntaxSpanOut *so) {
  int cls = 0;

  if (len >= 4 && memcmp(s, "diff", 4) == 0 &&
      (len == 4 || s[4] == ' '))
    cls = SYN_DIFF_HEADER;
  else if (len >= 6 && memcmp(s, "index ", 6) == 0)
    cls = SYN_DIFF_HEADER;
  else if (len >= 4 && (memcmp(s, "--- ", 4) == 0 ||
                        memcmp(s, "+++ ", 4) == 0))
    cls = SYN_DIFF_HEADER;
  else if (len >= 2 && memcmp(s, "@@", 2) == 0)
    cls = SYN_DIFF_HUNK;
  else if (len >= 1 && s[0] == '+')
    cls = SYN_DIFF_ADD;
  else if (len >= 1 && s[0] == '-')
    cls = SYN_DIFF_DEL;
  else if (len >= 1 && s[0] == ' ')
    cls = SYN_CONTEXT;
  if (cls)
    syntax_span_add(so, 0, (int)len, cls);
}


static void syntax_scan_markdown_line(const char *s, size_t len,
                                      unsigned int *state, SyntaxSpanOut *so) {
  int trim = syntax_trim_start(s, len, 0);

  if (trim + 2 < (int)len &&
      ((s[trim] == '`' && s[trim + 1] == '`' && s[trim + 2] == '`') ||
       (s[trim] == '~' && s[trim + 1] == '~' && s[trim + 2] == '~'))) {
    unsigned int fence_state =
        s[trim] == '`' ? SYN_ST_MD_FENCE_TICK : SYN_ST_MD_FENCE_TILDE;

    if (*state == SYN_ST_NORMAL)
      *state = fence_state;
    else if (*state == fence_state)
      *state = SYN_ST_NORMAL;
    syntax_span_add(so, 0, (int)len, SYN_PREPROC);
    return;
  }
  if (*state == SYN_ST_MD_FENCE_TICK || *state == SYN_ST_MD_FENCE_TILDE) {
    syntax_span_add(so, 0, (int)len, SYN_STRING);
    return;
  }
  if (trim < (int)len && s[trim] == '#') {
    syntax_span_add(so, trim, (int)len, SYN_KEYWORD);
    return;
  }
  if (trim < (int)len && s[trim] == '>') {
    syntax_span_add(so, trim, (int)len, SYN_COMMENT);
    return;
  }
  if (trim < (int)len &&
      (s[trim] == '-' || s[trim] == '*' || s[trim] == '+') &&
      trim + 1 < (int)len && (s[trim + 1] == ' ' || s[trim + 1] == '\t'))
    syntax_span_add(so, trim, trim + 1, SYN_OPERATOR);
  if (trim < (int)len && isdigit((unsigned char)s[trim])) {
    int p = trim;

    while (p < (int)len && isdigit((unsigned char)s[p]))
      p++;
    if (p < (int)len && s[p] == '.' &&
        p + 1 < (int)len && (s[p + 1] == ' ' || s[p + 1] == '\t'))
      syntax_span_add(so, trim, p + 1, SYN_OPERATOR);
  }
  {
    size_t i = 0;

    while (i < len) {
      if (s[i] == '`') {
        size_t j = i + 1;
        size_t end = len;

        while (j < len && s[j] != '`')
          j++;
        if (j < len)
          end = j + 1;
        syntax_span_add(so, (int)i, (int)end, SYN_STRING);
        i = end;
      }
      else
        i++;
    }
  }
}


static int syntax_markup_name_char(unsigned char c) {
  return isalnum(c) || c == '_' || c == ':' || c == '-' || c == '.';
}


static void syntax_scan_markup_line(const char *s, size_t len,
                                    unsigned int *state, SyntaxSpanOut *so) {
  size_t i = 0;

  while (i < len && !so->overflow) {
    if (*state == SYN_ST_MARKUP_COMMENT) {
      size_t j = i;
      int closed = 0;

      while (j + 2 < len) {
        if (s[j] == '-' && s[j + 1] == '-' && s[j + 2] == '>') {
          j += 3;
          closed = 1;
          break;
        }
        j++;
      }
      if (!closed) {
        syntax_span_add(so, (int)i, (int)len, SYN_COMMENT);
        break;
      }
      syntax_span_add(so, (int)i, (int)j, SYN_COMMENT);
      i = j;
      *state = SYN_ST_NORMAL;
      continue;
    }
    if (*state == SYN_ST_MARKUP_CDATA) {
      size_t j = i;
      int closed = 0;

      while (j + 2 < len) {
        if (s[j] == ']' && s[j + 1] == ']' && s[j + 2] == '>') {
          j += 3;
          closed = 1;
          break;
        }
        j++;
      }
      if (!closed) {
        syntax_span_add(so, (int)i, (int)len, SYN_STRING);
        break;
      }
      syntax_span_add(so, (int)i, (int)j, SYN_STRING);
      i = j;
      *state = SYN_ST_NORMAL;
      continue;
    }
    if (i + 3 < len && memcmp(s + i, "<!--", 4) == 0) {
      size_t j = i + 4;
      int closed = 0;

      while (j + 2 < len) {
        if (s[j] == '-' && s[j + 1] == '-' && s[j + 2] == '>') {
          j += 3;
          closed = 1;
          break;
        }
        j++;
      }
      if (!closed) {
        syntax_span_add(so, (int)i, (int)len, SYN_COMMENT);
        *state = SYN_ST_MARKUP_COMMENT;
        break;
      }
      syntax_span_add(so, (int)i, (int)j, SYN_COMMENT);
      i = j;
      continue;
    }
    if (i + 8 < len && memcmp(s + i, "<![CDATA[", 9) == 0) {
      size_t j = i + 9;
      int closed = 0;

      while (j + 2 < len) {
        if (s[j] == ']' && s[j + 1] == ']' && s[j + 2] == '>') {
          j += 3;
          closed = 1;
          break;
        }
        j++;
      }
      if (!closed) {
        syntax_span_add(so, (int)i, (int)len, SYN_STRING);
        *state = SYN_ST_MARKUP_CDATA;
        break;
      }
      syntax_span_add(so, (int)i, (int)j, SYN_STRING);
      i = j;
      continue;
    }
    if (i + 1 < len && s[i] == '<' && s[i + 1] == '!') {
      size_t j = i + 2;

      while (j < len && s[j] != '>')
        j++;
      if (j < len)
        j++;
      syntax_span_add(so, (int)i, (int)j, SYN_CONSTANT);
      i = j;
      continue;
    }
    if (i + 1 < len && s[i] == '<' && s[i + 1] == '?') {
      size_t j = i + 2;

      while (j < len && s[j] != '>')
        j++;
      if (j < len)
        j++;
      syntax_span_add(so, (int)i, (int)j, SYN_PREPROC);
      i = j;
      continue;
    }
    if (s[i] == '<' && i + 1 < len &&
        (isalpha((unsigned char)s[i + 1]) || s[i + 1] == '/' ||
         s[i + 1] == '_')) {
      size_t tag_start = i;
      size_t j = i + 1;
      int closing = 0;

      if (j < len && s[j] == '/') {
        closing = 1;
        j++;
      }
      syntax_span_add(so, (int)tag_start, (int)tag_start + (closing ? 2 : 1),
                      SYN_OPERATOR);
      while (j < len && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r'))
        j++;
      {
        size_t name_start = j;

        while (j < len && syntax_markup_name_char((unsigned char)s[j]))
          j++;
        if (j > name_start)
          syntax_span_add(so, (int)name_start, (int)j, SYN_TYPE);
      }
      while (j < len && !so->overflow) {
        if (s[j] == ' ' || s[j] == '\t' || s[j] == '\r') {
          j++;
          continue;
        }
        if (s[j] == '>') {
          syntax_span_add(so, (int)j, (int)j + 1, SYN_OPERATOR);
          j++;
          break;
        }
        if (s[j] == '/' && j + 1 < len && s[j + 1] == '>') {
          syntax_span_add(so, (int)j, (int)j + 2, SYN_OPERATOR);
          j += 2;
          break;
        }
        if (s[j] == '<')
          break;
        if (s[j] == '=') {
          syntax_span_add(so, (int)j, (int)j + 1, SYN_OPERATOR);
          j++;
          continue;
        }
        if (s[j] == '"' || s[j] == '\'') {
          char q = s[j];
          size_t qs = j;

          j++;
          while (j < len && s[j] != q)
            j++;
          if (j < len)
            j++;
          syntax_span_add(so, (int)qs, (int)j, SYN_STRING);
          continue;
        }
        if (syntax_markup_name_char((unsigned char)s[j])) {
          size_t as = j;

          while (j < len && syntax_markup_name_char((unsigned char)s[j]))
            j++;
          syntax_span_add(so, (int)as, (int)j, SYN_FUNCTION);
          continue;
        }
        if (strchr("/=?!", s[j]) != NULL)
          syntax_span_add(so, (int)j, (int)j + 1, SYN_OPERATOR);
        j++;
      }
      i = j;
      continue;
    }
    if (s[i] == '&') {
      size_t j = i + 1;

      while (j < len && j - i <= 16 &&
             (isalnum((unsigned char)s[j]) || s[j] == '#'))
        j++;
      if (j > i + 1 && j < len && s[j] == ';') {
        syntax_span_add(so, (int)i, (int)j + 1, SYN_CONSTANT);
        i = j + 1;
        continue;
      }
    }
    i++;
  }
}


static const char *const syntax_css_kw[] = {
  "absolute", "auto", "block", "bold", "bottom", "center", "column",
  "contents", "currentcolor", "dashed", "dotted", "double", "fixed", "flex",
  "from", "grid", "hidden", "inherit", "initial", "inline", "inline-block",
  "italic", "left", "none", "normal", "nowrap", "relative", "revert",
  "revert-layer", "right", "row", "scroll", "solid", "static", "sticky",
  "to", "top", "transparent", "unset", "visible", "wrap",
};

#define SYN_CSS_ST_COMMENT 1u
#define SYN_CSS_ST_DEPTH_SHIFT 8u


static int syntax_css_ident_start(unsigned char c) {
  return isalpha(c) || c == '_' || c == '-' || c >= 0x80;
}


static int syntax_css_ident_char(unsigned char c) {
  return isalnum(c) || c == '_' || c == '-' || c >= 0x80;
}


static int syntax_css_brace_before_semicolon(const char *s, size_t len,
                                             size_t from) {
  size_t p;

  for (p = from; p < len; p++) {
    if (s[p] == ';')
      return 0;
    if (s[p] == '{')
      return 1;
  }
  return 0;
}


static int syntax_css_number_start(const char *s, size_t len, size_t i) {
  unsigned char c = (unsigned char)s[i];

  if (isdigit(c))
    return 1;
  if ((c == '+' || c == '-') && i + 1 < len)
    return isdigit((unsigned char)s[i + 1]) ||
           (s[i + 1] == '.' && i + 2 < len &&
            isdigit((unsigned char)s[i + 2]));
  return c == '.' && i + 1 < len &&
         isdigit((unsigned char)s[i + 1]);
}


static size_t syntax_scan_css_number(const char *s, size_t len, size_t start) {
  size_t i = start;

  if (i < len && (s[i] == '+' || s[i] == '-'))
    i++;
  while (i < len && isdigit((unsigned char)s[i]))
    i++;
  if (i + 1 < len && s[i] == '.' && isdigit((unsigned char)s[i + 1])) {
    i++;
    while (i < len && isdigit((unsigned char)s[i]))
      i++;
  }
  if (i < len && (s[i] == 'e' || s[i] == 'E')) {
    size_t k = i + 1;

    if (k < len && (s[k] == '+' || s[k] == '-'))
      k++;
    if (k < len && isdigit((unsigned char)s[k])) {
      i = k + 1;
      while (i < len && isdigit((unsigned char)s[i]))
        i++;
    }
  }
  if (i < len && s[i] == '%')
    i++;
  else
    while (i < len && isalpha((unsigned char)s[i]))
      i++;
  return i;
}


/* CSS lexical fallback: block/line comments, strings, numbers with units,
 * hex colors, functional color/call names, at-rules, !important, property
 * names (custom properties --*), class/id selectors and keywords. Carries
 * block-comment state plus a bounded brace depth in the packed state word. */
static void syntax_scan_css_line(const char *s, size_t len,
                                 unsigned int *state, SyntaxSpanOut *so) {
  size_t i = 0;
  unsigned int depth = (*state >> SYN_CSS_ST_DEPTH_SHIFT) & 0xffu;
  int in_comment = (*state & SYN_CSS_ST_COMMENT) != 0;
  int decl_expect = depth > 0;

  while (i < len && !so->overflow) {
    unsigned char c = (unsigned char)s[i];

    if (in_comment) {
      size_t j = i;

      while (j + 1 < len && !(s[j] == '*' && s[j + 1] == '/'))
        j++;
      if (j + 1 < len) {
        syntax_span_add(so, (int)i, (int)j + 2, SYN_COMMENT);
        i = j + 2;
        in_comment = 0;
        continue;
      }
      syntax_span_add(so, (int)i, (int)len, SYN_COMMENT);
      i = len;
      break;
    }
    if (c == ' ' || c == '\t' || c == '\r') {
      i++;
      continue;
    }
    if (c == '/' && i + 1 < len && s[i + 1] == '*') {
      size_t j = i + 2;

      while (j + 1 < len && !(s[j] == '*' && s[j + 1] == '/'))
        j++;
      if (j + 1 < len) {
        syntax_span_add(so, (int)i, (int)j + 2, SYN_COMMENT);
        i = j + 2;
        continue;
      }
      syntax_span_add(so, (int)i, (int)len, SYN_COMMENT);
      in_comment = 1;
      i = len;
      break;
    }
    if (c == '/' && i + 1 < len && s[i + 1] == '/') {
      syntax_span_add(so, (int)i, (int)len, SYN_COMMENT);
      i = len;
      break;
    }
    if (c == '"' || c == '\'') {
      int closed = 0;
      size_t end = syntax_scan_quoted(s, len, i, (char)c, 1, &closed);

      syntax_span_add(so, (int)i, (int)end, SYN_STRING);
      i = end;
      decl_expect = 0;
      if (!closed)
        break;
      continue;
    }
    if (c == '!') {
      size_t j = i + 1;

      while (j < len && (s[j] == ' ' || s[j] == '\t'))
        j++;
      if (j + 9 <= len && syntax_word_eq_ci(s + j, 9, "important") &&
          (j + 9 == len ||
           !syntax_css_ident_char((unsigned char)s[j + 9]))) {
        syntax_span_add(so, (int)i, (int)j + 9, SYN_KEYWORD);
        i = j + 9;
        decl_expect = 0;
        continue;
      }
      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
      i++;
      decl_expect = 0;
      continue;
    }
    if (c == '@') {
      size_t j = i + 1;

      while (j < len && (isalnum((unsigned char)s[j]) ||
                         s[j] == '-' || s[j] == '_'))
        j++;
      if (j > i + 1) {
        syntax_span_add(so, (int)i, (int)j, SYN_KEYWORD);
        i = j;
      }
      else {
        syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
        i++;
      }
      decl_expect = 0;
      continue;
    }
    if (c == '#') {
      size_t j = i + 1;

      while (j < len &&
             (isalnum((unsigned char)s[j]) || s[j] == '-' || s[j] == '_'))
        j++;
      if (j > i + 1) {
        syntax_span_add(so, (int)i, (int)j, SYN_CONSTANT);
        i = j;
      }
      else {
        syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
        i++;
      }
      decl_expect = 0;
      continue;
    }
    if (c == '.' && i + 1 < len && syntax_css_ident_start(
            (unsigned char)s[i + 1])) {
      size_t j = i + 1;

      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
      while (j < len && syntax_css_ident_char((unsigned char)s[j]))
        j++;
      syntax_span_add(so, (int)i + 1, (int)j, SYN_CONSTANT);
      i = j;
      decl_expect = 0;
      continue;
    }
    if (syntax_css_number_start(s, len, i)) {
      size_t end = syntax_scan_css_number(s, len, i);

      syntax_span_add(so, (int)i, (int)end, SYN_NUMBER);
      i = end;
      decl_expect = 0;
      continue;
    }
    if (syntax_css_ident_start(c) &&
        !(c == '-' && (i + 1 >= len ||
                       (!syntax_css_ident_start((unsigned char)s[i + 1]) &&
                        s[i + 1] != '-')))) {
      size_t j = i + 1;
      size_t k;
      unsigned char next;
      char namebuf[ 32 ];
      size_t nlen = j - i;

      while (j < len && syntax_css_ident_char((unsigned char)s[j]))
        j++;
      k = j;
      while (k < len && (s[k] == ' ' || s[k] == '\t'))
        k++;
      next = k < len ? (unsigned char)s[k] : 0;
      nlen = j - i;
      if (nlen >= sizeof(namebuf))
        nlen = sizeof(namebuf) - 1;
      memcpy(namebuf, s + i, nlen);
      namebuf[ nlen ] = '\0';
      if (next == '(') {
        syntax_span_add(so, (int)i, (int)j, SYN_FUNCTION);
      }
      else if (nlen >= 2 && s[i] == '-' && s[i + 1] == '-') {
        syntax_span_add(so, (int)i, (int)j, SYN_PREPROC);
      }
      else if (next == ':' && decl_expect &&
               !syntax_css_brace_before_semicolon(s, len, k)) {
        syntax_span_add(so, (int)i, (int)j, SYN_PREPROC);
      }
      else if (syntax_word_in_ci(namebuf, nlen, syntax_css_kw,
                                 ARRAY_LEN(syntax_css_kw))) {
        syntax_span_add(so, (int)i, (int)j, SYN_KEYWORD);
      }
      else if (depth == 0 || next == '{' || next == ',' || next == '>' ||
               next == '+' || next == '~' || next == '[' || next == ':' ||
               next == '#' || next == '.') {
        syntax_span_add(so, (int)i, (int)j, SYN_TYPE);
      }
      i = j;
      decl_expect = 0;
      continue;
    }
    if (c == '{') {
      if (depth < 0xffu)
        depth++;
      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
      i++;
      decl_expect = 1;
      continue;
    }
    if (c == '}') {
      if (depth > 0)
        depth--;
      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
      i++;
      decl_expect = 0;
      continue;
    }
    if (c == ';') {
      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
      i++;
      decl_expect = 1;
      continue;
    }
    if (c >= 0x80) {
      i++;
      while (i < len && ((unsigned char)s[i] & 0xc0) == 0x80)
        i++;
      decl_expect = 0;
      continue;
    }
    if (strchr("()[]{}.,:+-*/%=<>~!|&^?\\", c) != NULL)
      syntax_span_add(so, (int)i, (int)i + 1, SYN_OPERATOR);
    i++;
    decl_expect = 0;
  }
  *state = (depth << SYN_CSS_ST_DEPTH_SHIFT) |
           (in_comment ? SYN_CSS_ST_COMMENT : 0u);
}


static void syntax_scan_line(SyntaxLang lang, const char *src, size_t len,
                             unsigned int state, SyntaxSpan *out, int max_spans,
                             int *out_n, unsigned int *out_state,
                             int *out_status) {
  const SyntaxSpec *spec = NULL;
  SyntaxSpanOut so;
  size_t i = 0;
  int expect = EXPECT_NONE;
  int regex_ok = state == SYN_ST_NORMAL ? 1 : 0;
  int seen_nonspace = state == SYN_ST_NORMAL ? 0 : 1;

  so.out = out;
  so.n = 0;
  so.max = max_spans;
  so.overflow = 0;
  *out_n = 0;
  *out_status = SYN_LINE_OK;
  if ((int)lang < 0 || (int)lang >= ARRAY_LEN(syntax_specs)) {
    *out_state = SYN_ST_NORMAL;
    return;
  }
  spec = &syntax_specs[lang];
  if (spec->diff) {
    syntax_scan_diff_line(src, len, &so);
    *out_n = so.n;
    *out_state = SYN_ST_NORMAL;
    if (so.overflow) {
      *out_n = 0;
      *out_status = SYN_LINE_OVERFLOW;
    }
    return;
  }
  if (spec->markdown) {
    syntax_scan_markdown_line(src, len, &state, &so);
    *out_n = so.n;
    *out_state = state;
    if (so.overflow) {
      *out_n = 0;
      *out_status = SYN_LINE_OVERFLOW;
    }
    return;
  }
  if (lang == SYN_LANG_HTML || lang == SYN_LANG_XML) {
    syntax_scan_markup_line(src, len, &state, &so);
    *out_n = so.n;
    *out_state = state;
    if (so.overflow) {
      *out_n = 0;
      *out_status = SYN_LINE_OVERFLOW;
    }
    return;
  }
  if (lang == SYN_LANG_CSS) {
    syntax_scan_css_line(src, len, &state, &so);
    *out_n = so.n;
    *out_state = state;
    if (so.overflow) {
      *out_n = 0;
      *out_status = SYN_LINE_OVERFLOW;
    }
    return;
  }
  while (i < len && !so.overflow) {
    if (state == SYN_ST_C_BLOCK) {
      size_t j = i;

      while (j + 1 < len && !(src[j] == '*' && src[j + 1] == '/'))
        j++;
      if (j + 1 < len) {
        syntax_span_add(&so, (int)i, (int)j + 2, SYN_COMMENT);
        i = j + 2;
        state = SYN_ST_NORMAL;
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      syntax_span_add(&so, (int)i, (int)len, SYN_COMMENT);
      i = len;
      break;
    }
    if (state == SYN_ST_PY_TRIPLE_SINGLE ||
        state == SYN_ST_PY_TRIPLE_DOUBLE) {
      char q = state == SYN_ST_PY_TRIPLE_SINGLE ? '\'' : '"';
      int closed = 0;
      size_t j = i;
      size_t end = len;

      while (j + 2 < len) {
        if (src[j] == '\\') {
          j += 2;
          continue;
        }
        if (src[j] == q && src[j + 1] == q && src[j + 2] == q) {
          end = j + 3;
          closed = 1;
          break;
        }
        j++;
      }
      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (closed) {
        state = SYN_ST_NORMAL;
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      break;
    }
    if (state == SYN_ST_GO_RAW) {
      size_t j = i;
      size_t end = len;

      while (j < len) {
        if (src[j] == '`') {
          end = j + 1;
          break;
        }
        j++;
      }
      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (end < len || (end == len && len > 0 && src[len - 1] == '`'))
        state = SYN_ST_NORMAL;
      if (state == SYN_ST_NORMAL) {
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      break;
    }
    if (state == SYN_ST_JS_TEMPLATE) {
      int closed = 0;
      size_t j = i;
      size_t end = len;

      while (j < len) {
        if (src[j] == '\\') {
          j += j + 1 < len ? 2 : 1;
          continue;
        }
        if (src[j] == '`') {
          end = j + 1;
          closed = 1;
          break;
        }
        j++;
      }
      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (closed) {
        state = SYN_ST_NORMAL;
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      break;
    }
    if (state == SYN_ST_SHELL_SINGLE || state == SYN_ST_SHELL_DOUBLE) {
      char q = state == SYN_ST_SHELL_SINGLE ? '\'' : '"';
      int closed = 0;
      int escapes = state == SYN_ST_SHELL_DOUBLE || lang == SYN_LANG_CMAKE;
      size_t j = i;
      size_t end = len;

      while (j < len) {
        if (escapes && src[j] == '\\') {
          j += j + 1 < len ? 2 : 1;
          continue;
        }
        if (src[j] == q) {
          end = j + 1;
          closed = 1;
          break;
        }
        j++;
      }
      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (closed) {
        state = SYN_ST_NORMAL;
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      break;
    }
    while (i < len && (src[i] == ' ' || src[i] == '\t' || src[i] == '\r'))
      i++;
    if (i >= len)
      break;
    if (spec->preproc_hash && !seen_nonspace && state == SYN_ST_NORMAL &&
        src[i] == '#') {
      syntax_span_add(&so, (int)i, (int)len, SYN_PREPROC);
      i = len;
      break;
    }
    if (spec->line_comment && src[i] == spec->line_comment[0] &&
        i + 1 < len && src[i + 1] == spec->line_comment[1]) {
      syntax_span_add(&so, (int)i, (int)len, SYN_COMMENT);
      i = len;
      break;
    }
    if ((lang == SYN_LANG_MAKE || lang == SYN_LANG_CMAKE) &&
        src[i] == '#' && (i == 0 || src[i - 1] != '\\')) {
      syntax_span_add(&so, (int)i, (int)len, SYN_COMMENT);
      i = len;
      break;
    }
    if (spec->hash_comment && src[i] == '#') {
      int ok = i == 0 || src[i - 1] == ' ' || src[i - 1] == '\t' ||
               src[i - 1] == ';' || src[i - 1] == '|' ||
               src[i - 1] == '&' || src[i - 1] == '(';

      if (ok) {
        if (i == 0 && i + 1 < len && src[i + 1] == '!')
          syntax_span_add(&so, (int)i, (int)len, SYN_PREPROC);
        else
          syntax_span_add(&so, (int)i, (int)len, SYN_COMMENT);
        i = len;
        break;
      }
    }
    if (spec->block_comment && src[i] == '/' && i + 1 < len &&
        src[i + 1] == '*') {
      size_t j = i + 2;

      while (j + 1 < len && !(src[j] == '*' && src[j + 1] == '/'))
        j++;
      if (j + 1 < len) {
        syntax_span_add(&so, (int)i, (int)j + 2, SYN_COMMENT);
        i = j + 2;
        regex_ok = 0;
        seen_nonspace = 1;
        continue;
      }
      syntax_span_add(&so, (int)i, (int)len, SYN_COMMENT);
      state = SYN_ST_C_BLOCK;
      i = len;
      break;
    }
    if (spec->regex_literals && src[i] == '/' && regex_ok) {
      int ok = 0;
      size_t end = syntax_scan_regex(src, len, i, &ok);

      if (ok) {
        syntax_span_add(&so, (int)i, (int)end, SYN_REGEXP);
        i = end;
        regex_ok = 0;
        seen_nonspace = 1;
        expect = EXPECT_NONE;
        continue;
      }
    }
    if (lang == SYN_LANG_PYTHON && isalpha((unsigned char)src[i])) {
      size_t p = i;
      int q = 0;

      while (p < len && p < i + 2 &&
             strchr("rRbBuUfF", src[p]) != NULL)
        p++;
      if (p > i && p < len && (src[p] == '\'' || src[p] == '"')) {
        int triple = p + 2 < len && src[p + 1] == src[p] &&
                     src[p + 2] == src[p];
        int closed = 0;
        size_t end;

        q = src[p];
        if (triple) {
          end = syntax_scan_triple(src, len, p, (char)q, &closed);
          syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
          i = end;
          if (!closed) {
            state = q == '\'' ? SYN_ST_PY_TRIPLE_SINGLE
                              : SYN_ST_PY_TRIPLE_DOUBLE;
            break;
          }
        }
        else {
          end = syntax_scan_quoted(src, len, p, (char)q, 1, &closed);
          syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
          i = end;
        }
        regex_ok = 0;
        seen_nonspace = 1;
        expect = EXPECT_NONE;
        continue;
      }
    }
    if (spec->triple_quotes && i + 2 < len &&
        (src[i] == '\'' || src[i] == '"') &&
        src[i + 1] == src[i] && src[i + 2] == src[i]) {
      char q = src[i];
      int closed = 0;
      size_t end = syntax_scan_triple(src, len, i, q, &closed);

      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (!closed) {
        state = q == '\'' ? SYN_ST_PY_TRIPLE_SINGLE
                          : SYN_ST_PY_TRIPLE_DOUBLE;
        break;
      }
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (spec->backtick_raw && src[i] == '`') {
      int closed = 0;
      size_t end = syntax_scan_raw_quote(src, len, i, '`', &closed);

      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (!closed) {
        state = SYN_ST_GO_RAW;
        break;
      }
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (spec->backtick_template && src[i] == '`') {
      int closed = 0;
      size_t end = syntax_scan_quoted(src, len, i, '`', 1, &closed);

      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (!closed) {
        state = SYN_ST_JS_TEMPLATE;
        break;
      }
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (lang == SYN_LANG_SQL &&
        (src[i] == '\'' || src[i] == '"')) {
      size_t end = syntax_scan_sql_quoted(src, len, i, src[i]);

      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if ((spec->str_double && src[i] == '"') ||
        (spec->str_single && src[i] == '\'')) {
      char q = src[i];
      int closed = 0;
      int escapes = !(q == '\'' && lang == SYN_LANG_SHELL);
      size_t end = syntax_scan_quoted(src, len, i, q, escapes, &closed);

      syntax_span_add(&so, (int)i, (int)end, SYN_STRING);
      i = end;
      if (!closed && spec->shell_multiline) {
        state = q == '\'' ? SYN_ST_SHELL_SINGLE : SYN_ST_SHELL_DOUBLE;
        break;
      }
      if (!closed)
        break;
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (isdigit((unsigned char)src[i]) ||
        (src[i] == '.' && i + 1 < len &&
         isdigit((unsigned char)src[i + 1]))) {
      size_t end = syntax_scan_number(src, len, i);

      syntax_span_add(&so, (int)i, (int)end, SYN_NUMBER);
      i = end;
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (lang == SYN_LANG_MAKE && src[i] == '.') {
      size_t start = i;
      size_t j = i + 1;

      while (j < len && syntax_is_ident_char((unsigned char)src[j]))
        j++;
      if (j > i + 1 &&
          syntax_word_in(src + start, j - start, syntax_make_const,
                         ARRAY_LEN(syntax_make_const))) {
        syntax_span_add(&so, (int)start, (int)j, SYN_CONSTANT);
        i = j;
        regex_ok = 0;
        seen_nonspace = 1;
        expect = EXPECT_NONE;
        continue;
      }
    }
    if (lang == SYN_LANG_MAKE && src[i] == '$') {
      size_t start = i;

      i++;
      if (i < len && (src[i] == '(' || src[i] == '{')) {
        char open = src[i];
        char close = open == '(' ? ')' : '}';
        int depth = 1;

        i++;
        while (i < len && depth > 0) {
          if (src[i] == open)
            depth++;
          else if (src[i] == close)
            depth--;
          i++;
        }
      }
      else if (i < len && (isalnum((unsigned char)src[i]) ||
                           strchr("_?@#$*!-", src[i]) != NULL)) {
        while (i < len && (isalnum((unsigned char)src[i]) ||
                           strchr("_?@#$*!-", src[i]) != NULL))
          i++;
      }
      syntax_span_add(&so, (int)start, (int)i, SYN_FUNCTION);
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (lang == SYN_LANG_SHELL && src[i] == '$') {
      size_t start = i;

      i++;
      if (i < len && src[i] == '{') {
        i++;
        while (i < len && src[i] != '}')
          i++;
        if (i < len)
          i++;
      }
      else if (i < len && (isalnum((unsigned char)src[i]) ||
                           strchr("_?@#$*!-", src[i]) != NULL)) {
        while (i < len && (isalnum((unsigned char)src[i]) ||
                           strchr("_?@#$*!-", src[i]) != NULL))
          i++;
      }
      syntax_span_add(&so, (int)start, (int)i, SYN_FUNCTION);
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    if (syntax_is_ident_start((unsigned char)src[i])) {
      size_t start = i;
      size_t j;
      int next_expect = EXPECT_NONE;
      int cls;
      int prev_dot = 0;
      int next_call = 0;
      size_t k;

      i++;
      while (i < len && syntax_is_ident_char((unsigned char)src[i]))
        i++;
      j = i;
      cls = syntax_word_class(lang, src + start, i - start, &next_expect);
      k = start;
      while (k > 0) {
        k--;
        if (src[k] == ' ' || src[k] == '\t')
          continue;
        if (src[k] == '.')
          prev_dot = 1;
        break;
      }
      k = i;
      while (k < len && (src[k] == ' ' || src[k] == '\t'))
        k++;
      if (k < len && src[k] == '(')
        next_call = 1;
      if (cls < 0) {
        if (expect == EXPECT_FUNC)
          cls = SYN_FUNCTION;
        else if (expect == EXPECT_TYPE)
          cls = SYN_TYPE;
        else if (prev_dot || next_call)
          cls = SYN_FUNCTION;
        else if (isupper((unsigned char)src[start]) &&
                 lang != SYN_LANG_SHELL && lang != SYN_LANG_JSON &&
                 lang != SYN_LANG_SQL && lang != SYN_LANG_HTML &&
                 lang != SYN_LANG_XML && lang != SYN_LANG_MAKE &&
                 lang != SYN_LANG_CMAKE)
          cls = SYN_TYPE;
        else
          cls = SYN_PLAIN;
      }
      if (cls != SYN_PLAIN)
        syntax_span_add(&so, (int)start, (int)j, cls);
      if (cls == SYN_KEYWORD)
        regex_ok = syntax_kw_opens_regex(src + start, j - start) ? 1 : 0;
      else
        regex_ok = 0;
      if (next_expect != EXPECT_NONE)
        expect = next_expect;
      else
        expect = EXPECT_NONE;
      seen_nonspace = 1;
      continue;
    }
    if ((unsigned char)src[i] >= 0x80) {
      size_t k = i + 1;

      while (k < len && ((unsigned char)src[k] & 0xc0) == 0x80)
        k++;
      i = k;
      regex_ok = 0;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
      continue;
    }
    {
      unsigned char c = (unsigned char)src[i];

      if (strchr("()[]{}.,;:+-*/%=!<>&|^~?@#\\", c) != NULL) {
        int closes = c == ')' || c == ']' || c == '}';

        syntax_span_add(&so, (int)i, (int)i + 1, SYN_OPERATOR);
        regex_ok = closes ? 0 : 1;
      }
      else {
        regex_ok = 0;
      }
      i++;
      seen_nonspace = 1;
      expect = EXPECT_NONE;
    }
  }
  if (so.overflow) {
    *out_n = 0;
    *out_status = SYN_LINE_OVERFLOW;
    *out_state = SYN_ST_NORMAL;
    return;
  }
  *out_n = so.n;
  *out_state = state;
}


static void syntax_doc_copy(char *dst, const char *src) {
  snprintf(dst, HOST_SYNTAX_DOC_MAX, "%s", src ? src : "");
}


static SyntaxCacheEntry *syntax_cache_find(HostSyntax *st, const char *doc,
                                           int lang, int line_no) {
  int i;

  for (i = 0; i < HOST_SYNTAX_CACHE_CAP; i++) {
    SyntaxCacheEntry *e = &st->entries[i];

    if (e->used && e->lang == (unsigned char)lang &&
        e->line_no == line_no && strcmp(e->doc, doc) == 0)
      return e;
  }
  return NULL;
}


static void syntax_cache_invalidate_from(HostSyntax *st, const char *doc,
                                         int lang, int line_no) {
  int i;

  for (i = 0; i < HOST_SYNTAX_CACHE_CAP; i++) {
    SyntaxCacheEntry *e = &st->entries[i];

    if (e->used && e->lang == (unsigned char)lang &&
        e->line_no >= line_no && strcmp(e->doc, doc) == 0)
      e->used = 0;
  }
  for (i = 0; i < HOST_SYNTAX_CHECKPOINT_CAP; i++) {
    SyntaxCheckpoint *cp = &st->checkpoints[i];

    if (cp->used && cp->lang == (unsigned char)lang &&
        cp->line_no >= line_no && strcmp(cp->doc, doc) == 0)
      cp->used = 0;
  }
}


static SyntaxCacheEntry *syntax_cache_alloc(HostSyntax *st) {
  int i;
  int best = -1;
  unsigned long long best_used = ~0ULL;

  for (i = 0; i < HOST_SYNTAX_CACHE_CAP; i++) {
    if (!st->entries[i].used)
      return &st->entries[i];
    if (st->entries[i].last_used < best_used) {
      best_used = st->entries[i].last_used;
      best = i;
    }
  }
  if (best < 0)
    best = 0;
  memset(&st->entries[best], 0, sizeof(st->entries[best]));
  return &st->entries[best];
}


static void syntax_checkpoint_put(HostSyntax *st, const char *doc, int lang,
                                  int line_no, unsigned int end_state) {
  int i;
  int free_idx = -1;

  for (i = 0; i < HOST_SYNTAX_CHECKPOINT_CAP; i++) {
    SyntaxCheckpoint *cp = &st->checkpoints[i];

    if (cp->used && cp->lang == (unsigned char)lang &&
        cp->line_no == line_no && strcmp(cp->doc, doc) == 0) {
      cp->end_state = end_state;
      return;
    }
    if (!cp->used && free_idx < 0)
      free_idx = i;
  }
  if (free_idx < 0)
    free_idx = (int)(st->clock % HOST_SYNTAX_CHECKPOINT_CAP);
  {
    SyntaxCheckpoint *cp = &st->checkpoints[free_idx];

    cp->used = 1;
    syntax_doc_copy(cp->doc, doc);
    cp->lang = (unsigned char)lang;
    cp->line_no = line_no;
    cp->end_state = end_state;
  }
}


static int syntax_checkpoint_get(HostSyntax *st, const char *doc, int lang,
                                 int line_no, unsigned int *out_state) {
  int i;

  for (i = 0; i < HOST_SYNTAX_CHECKPOINT_CAP; i++) {
    SyntaxCheckpoint *cp = &st->checkpoints[i];

    if (cp->used && cp->lang == (unsigned char)lang &&
        cp->line_no == line_no && strcmp(cp->doc, doc) == 0) {
      *out_state = cp->end_state;
      return 1;
    }
  }
  return 0;
}


static int syntax_precheck_line(Host *h, SyntaxLang lang, const char *src,
                                size_t len) {
  HostSyntax *st = &h->syntax;
  int status;

  st->pass_lines++;
  if (st->pass_scan_ms > HOST_SYNTAX_SCAN_TIME_MS) {
    syntax_pass_note_state(st, SYN_PASS_BUDGET);
    return -1;
  }
  status = syntax_check_line(src, len);
  if (status == SYN_LINE_BUDGET) {
    syntax_pass_note_state(st, SYN_PASS_BUDGET);
    return -1;
  }
  if (status == SYN_LINE_INVALID) {
    syntax_pass_note_state(st, SYN_PASS_INVALID);
    return -1;
  }
  st->pass_bytes += (long)len;
  if (st->pass_bytes > HOST_SYNTAX_SCAN_BYTES_BUDGET) {
    syntax_pass_note_state(st, SYN_PASS_BUDGET);
    return -1;
  }
  (void)lang;
  return 0;
}


void syntax_fetch_line(Host *h, const char *doc, SyntaxLang lang,
                              int line_no, const char *src, size_t len,
                              const SyntaxSpan **out_spans, int *out_n) {
  HostSyntax *st = &h->syntax;
  SyntaxCacheEntry *e;
  unsigned int start_state = 0;
  unsigned long long hash;

  *out_spans = NULL;
  *out_n = 0;
  syntax_pass_note_lang(st, lang);
  if (h->opt.no_syntax) {
    st->pass_lines++;
    syntax_pass_note_state(st, SYN_PASS_DISABLED);
    return;
  }
  if (lang == SYN_LANG_PLAIN || lang < SYN_LANG_GO ||
      lang > SYN_LANG_CSS) {
    st->pass_lines++;
    syntax_pass_note_state(st, SYN_PASS_UNSUPPORTED);
    return;
  }
  if (syntax_precheck_line(h, lang, src, len) != 0)
    return;
  if (line_no > 0) {
    SyntaxCacheEntry *prev = syntax_cache_find(st, doc, lang, line_no - 1);

    if (prev)
      start_state = prev->end_state;
    else if (!syntax_checkpoint_get(st, doc, lang, line_no - 1,
                                    &start_state))
      start_state = SYN_ST_NORMAL;
  }
  hash = syntax_hash_bytes(src, len);
  e = syntax_cache_find(st, doc, lang, line_no);
  if (e) {
    int dirty = e->content_hash != hash || e->content_len != len;

    if (dirty) {
      st->pass_dirty++;
      st->total_dirty++;
    }
    if (dirty || e->start_state != start_state || e->extra_key != 0) {
      syntax_cache_invalidate_from(st, doc, lang, line_no);
      e = NULL;
    }
    else {
      e->last_used = ++st->clock;
      st->pass_hits++;
      st->pass_spans += e->n_spans;
      if (e->line_status == SYN_LINE_INVALID)
        syntax_pass_note_state(st, SYN_PASS_INVALID);
      else if (e->line_status == SYN_LINE_OVERFLOW)
        syntax_pass_note_state(st, SYN_PASS_OVERFLOW);
      *out_spans = e->spans;
      *out_n = e->n_spans;
      return;
    }
  }
  st->pass_misses++;
  st->pass_scanned++;
  st->total_scans++;
  {
    SyntaxSpan spans[HOST_SYNTAX_MAX_SPANS];
    int nspans = 0;
    unsigned int end_state = 0;
    int scan_status = SYN_LINE_OK;
    double scan_t0 = now_ms();

    syntax_scan_line(lang, src, len, start_state, spans,
                     HOST_SYNTAX_MAX_SPANS, &nspans, &end_state,
                     &scan_status);
    st->pass_scan_ms += now_ms() - scan_t0;
    if (scan_status != SYN_LINE_OK) {
      syntax_pass_note_state(st, scan_status == SYN_LINE_OVERFLOW
                                     ? SYN_PASS_OVERFLOW : SYN_PASS_INVALID);
      nspans = 0;
      end_state = SYN_ST_NORMAL;
    }
    e = syntax_cache_alloc(st);
    syntax_doc_copy(e->doc, doc);
    e->lang = (unsigned char)lang;
    e->line_no = line_no;
    e->start_state = start_state;
    e->end_state = end_state;
    e->content_hash = hash;
    e->content_len = len;
    e->extra_key = 0;
    e->n_spans = nspans;
    e->line_status = scan_status;
    if (nspans > 0)
      memcpy(e->spans, spans, (size_t)nspans * sizeof(SyntaxSpan));
    e->last_used = ++st->clock;
    e->used = 1;
    if ((line_no + 1) % HOST_SYNTAX_CHECKPOINT_INTERVAL == 0)
      syntax_checkpoint_put(st, doc, lang, line_no, end_state);
    st->pass_spans += nspans;
    *out_spans = e->spans;
    *out_n = nspans;
  }
}


const SyntaxSpan *host_markdown_fetch_syntax(Host *h, const char *doc,
                                             SyntaxLang lang, int line_no,
                                             const char *text, size_t len,
                                             int *n_spans) {
  const SyntaxSpan *spans = NULL;
  int n = 0;

  if (n_spans)
    *n_spans = 0;
  if (!h || !text)
    return NULL;
  syntax_fetch_line(h, doc, lang, line_no, text, len, &spans, &n);
  if (n_spans)
    *n_spans = n;
  return spans;
}

static void syntax_fetch_code_line(Host *h, const char *doc, int line_no,
                                   const char *src, size_t len,
                                   const char *kind,
                                   const SyntaxSpan **out_spans,
                                   int *out_n) {
  HostSyntax *st = &h->syntax;
  SyntaxCacheEntry *e;
  unsigned long long hash;
  unsigned long long extra;
  int cls = 0;
  SyntaxSpan span;

  *out_spans = NULL;
  *out_n = 0;
  if (h->opt.no_syntax) {
    syntax_pass_note_lang(st, SYN_LANG_DIFF);
    st->pass_lines++;
    syntax_pass_note_state(st, SYN_PASS_DISABLED);
    return;
  }
  {
    int diff_kind = kind && strncmp(kind, "diff-", 5) == 0;

    if (diff_kind || !kind) {
      if (len >= 2 && src[0] == '@' && src[1] == '@')
        cls = SYN_DIFF_HUNK;
      else if (len >= 4 && memcmp(src, "diff", 4) == 0 &&
               (len == 4 || src[4] == ' '))
        cls = SYN_DIFF_HEADER;
      else if (len >= 6 && memcmp(src, "index ", 6) == 0)
        cls = SYN_DIFF_HEADER;
      else if (len >= 4 && (memcmp(src, "--- ", 4) == 0 ||
                            memcmp(src, "+++ ", 4) == 0))
        cls = SYN_DIFF_HEADER;
    }
  }
  if (cls == 0 && kind) {
    if (strcmp(kind, "diff-add") == 0)
      cls = SYN_DIFF_ADD;
    else if (strcmp(kind, "diff-del") == 0 ||
             strcmp(kind, "diff-delete") == 0 ||
             strcmp(kind, "diff-replace") == 0 ||
             strcmp(kind, "diff-repl") == 0)
      cls = SYN_DIFF_DEL;
    else if (strcmp(kind, "diff-header") == 0)
      cls = SYN_DIFF_HEADER;
    else if (strcmp(kind, "diff-hunk") == 0)
      cls = SYN_DIFF_HUNK;
    else if (strcmp(kind, "diff-context") == 0)
      cls = SYN_CONTEXT;
  }
  if (cls == 0 && (!kind || strncmp(kind, "diff-", 5) == 0)) {
    if (len >= 1 && src[0] == '+' &&
        !(len >= 3 && memcmp(src, "+++", 3) == 0))
      cls = SYN_DIFF_ADD;
    else if (len >= 1 && src[0] == '-' &&
             !(len >= 3 && memcmp(src, "---", 3) == 0))
      cls = SYN_DIFF_DEL;
    else if (len >= 1 && src[0] == ' ')
      cls = SYN_CONTEXT;
  }
  if (cls == 0)
    return;
  syntax_pass_note_lang(st, SYN_LANG_DIFF);
  if (syntax_precheck_line(h, SYN_LANG_DIFF, src, len) != 0)
    return;
  hash = syntax_hash_bytes(src, len);
  extra = syntax_hash_bytes(kind ? kind : "", kind ? strlen(kind) : 0);
  e = syntax_cache_find(st, doc, SYN_LANG_DIFF, line_no);
  if (e && e->content_hash == hash && e->content_len == len &&
      e->extra_key == extra && e->start_state == SYN_ST_NORMAL) {
    e->last_used = ++st->clock;
    st->pass_hits++;
    st->pass_spans += e->n_spans;
    if (e->line_status == SYN_LINE_INVALID)
      syntax_pass_note_state(st, SYN_PASS_INVALID);
    *out_spans = e->spans;
    *out_n = e->n_spans;
    return;
  }
  if (e) {
    if (e->content_hash != hash || e->content_len != len) {
      st->pass_dirty++;
      st->total_dirty++;
    }
    syntax_cache_invalidate_from(st, doc, SYN_LANG_DIFF, line_no);
  }
  st->pass_misses++;
  st->pass_scanned++;
  st->total_scans++;
  span.start = 0;
  span.end = (int)len;
  span.cls = (unsigned char)cls;
  e = syntax_cache_alloc(st);
  syntax_doc_copy(e->doc, doc);
  e->lang = (unsigned char)SYN_LANG_DIFF;
  e->line_no = line_no;
  e->start_state = SYN_ST_NORMAL;
  e->end_state = SYN_ST_NORMAL;
  e->content_hash = hash;
  e->content_len = len;
  e->extra_key = extra;
  e->n_spans = 1;
  e->line_status = SYN_LINE_OK;
  e->spans[0] = span;
  e->last_used = ++st->clock;
  e->used = 1;
  st->pass_spans += 1;
  *out_spans = e->spans;
  *out_n = 1;
}


static int syntax_spans_have_color(const Host *h, const SyntaxSpan *spans,
                                   int n_spans, int ts_classes) {
  const HostPalette *pal = host_palette(h);
  int i;

  for (i = 0; i < n_spans; i++) {
    int cls = spans[i].cls;
    HostColor c;

    if (ts_classes) {
      if (cls <= TRICH_SYNTAX_CLASS_PLAIN || cls >= TRICH_SYNTAX_CLASS_COUNT)
        continue;
      c = host_ts_class_color(h, cls);
    }
    else {
      if (cls <= SYN_PLAIN || cls >= SYN_CLASS_COUNT)
        continue;
      c = pal->syntax[cls];
    }
    if (c.r != pal->text_primary.r || c.g != pal->text_primary.g ||
        c.b != pal->text_primary.b)
      return 1;
  }
  return 0;
}


/* Deterministic display-cell slice of an expanded line (tabs/controls already
 * spaces). Clusters are one nonzero-width base plus attached zero-width
 * combining/format marks; a scroll start inside a wide glyph includes that
 * glyph with a sub-cell pen offset instead of dropping or splitting it, and a
 * combining mark is never left as an isolated slice start when its base is
 * skipped. */
static void expanded_cell_slice(const char *s, size_t len, int start_cells,
                                int view_cells, size_t *out_skip,
                                size_t *out_end, int *out_offset_cells) {
  size_t pos = 0;
  size_t skip = len;
  size_t end = 0;
  int col = 0;
  int start_found = 0;
  int offset = 0;
  long limit;

  if (start_cells < 0)
    start_cells = 0;
  if (view_cells < 1)
    view_cells = 1;
  limit = (long)start_cells + (long)view_cells;
  while (pos < len) {
    size_t cluster_start = pos;
    int cluster_col = col;
    int cluster_width = 0;
    size_t cluster_end;

    while (pos < len) {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(s, len, pos, &cp, &valid);
      int w = host_cp_display_width(cp, valid);

      if (step < 1)
        step = 1;
      if (w == 0) {
        pos += step;
        continue;
      }
      cluster_width = w;
      pos += step;
      while (pos < len) {
        uint32_t cp2 = 0;
        int v2 = 0;
        size_t s2 = host_utf8_decode(s, len, pos, &cp2, &v2);

        if (host_cp_display_width(cp2, v2) != 0)
          break;
        if (s2 < 1)
          s2 = 1;
        pos += s2;
      }
      break;
    }
    cluster_end = pos;
    if (cluster_width == 0) {
      if (cluster_col >= start_cells && cluster_col < limit) {
        if (!start_found) {
          skip = cluster_start;
          offset = 0;
          start_found = 1;
        }
        end = cluster_end;
      }
      continue;
    }
    if (cluster_col + cluster_width <= start_cells) {
      col += cluster_width;
      continue;
    }
    if (cluster_col >= limit)
      break;
    if (!start_found) {
      skip = cluster_start;
      offset = start_cells - cluster_col;
      if (offset < 0)
        offset = 0;
      if (offset > cluster_width - 1)
        offset = cluster_width - 1;
      start_found = 1;
    }
    end = cluster_end;
    col += cluster_width;
  }
  if (!start_found) {
    skip = len;
    end = len;
    offset = 0;
  }
  else if (end < skip)
    end = skip;
  if (out_skip)
    *out_skip = skip;
  if (out_end)
    *out_end = end;
  if (out_offset_cells)
    *out_offset_cells = offset;
}


void draw_expanded_line_colored(Host *h, ShmBuffer *b,
                                       const char *src, size_t len,
                                       double pen_x, double baseline,
                                       int clip_x0, int clip_y0, int clip_x1,
                                       int clip_y1, int is_buffer,
                                       const SyntaxSpan *spans, int n_spans,
                                       int ts_classes, int scroll_cells,
                                       HostColor base_color) {
  const HostPalette *pal = host_palette(h);
  const HostExpansionEntry *entry;
  const char *disp;
  const int *map;
  size_t dlen;
  size_t skip;
  size_t end;
  int start_cells;
  int view_cells;
  int sub_cells = 0;
  double draw_pen;

  if (clip_x1 <= pen_x || h->cell_w <= 0.0)
    return;
  if (scroll_cells < 0)
    scroll_cells = 0;
  start_cells = scroll_cells;
  view_cells = (int)ceil(((double)clip_x1 - pen_x) / h->cell_w) + 4;
  if (view_cells < 1)
    view_cells = 1;
  entry = host_expand_get(h, src, len);
  if (!entry)
    return;
  disp = entry->disp;
  dlen = entry->dlen;
  map = entry->map;
  if (!spans || n_spans <= 0 ||
      !syntax_spans_have_color(h, spans, n_spans, ts_classes)) {
    expanded_cell_slice(disp, dlen, start_cells, view_cells, &skip, &end,
                        &sub_cells);
    draw_pen = pen_x - (double)sub_cells * h->cell_w;
    if (end > skip)
      draw_text_run(h, b, disp + skip, end - skip, draw_pen, baseline,
                    clip_x0, clip_y0, clip_x1, clip_y1, base_color,
                    is_buffer);
    return;
  }
  if (!map)
    return;
  expanded_cell_slice(disp, dlen, start_cells, view_cells, &skip, &end,
                      &sub_cells);
  draw_pen = pen_x - (double)sub_cells * h->cell_w;
  if (end > skip)
    draw_text_run_ex(h, b, disp + skip, end - skip, draw_pen, baseline,
                     clip_x0, clip_y0, clip_x1, clip_y1, base_color,
                     is_buffer, spans, n_spans, map + skip, ts_classes);
  (void)pal;
}

void draw_expanded_line(Host *h, ShmBuffer *b, const char *src,
                               size_t len, double pen_x, double baseline,
                               int clip_x0, int clip_y0, int clip_x1,
                               int clip_y1, int is_buffer,
                               const SyntaxSpan *spans, int n_spans,
                               int ts_classes, int scroll_cells) {
  const HostPalette *pal = host_palette(h);

  draw_expanded_line_colored(h, b, src, len, pen_x, baseline, clip_x0,
                             clip_y0, clip_x1, clip_y1, is_buffer, spans,
                             n_spans, ts_classes, scroll_cells,
                             pal->text_primary);
}


/* ---------- M7-T18 async tree-sitter host integration ---------- */

static int host_ts_lang_allowed(int lex_lang) {
  return lex_lang == SYN_LANG_GO || lex_lang == SYN_LANG_JSON ||
         lex_lang == SYN_LANG_C || lex_lang == SYN_LANG_JS ||
         lex_lang == SYN_LANG_PYTHON || lex_lang == SYN_LANG_SQL ||
         lex_lang == SYN_LANG_HTML || lex_lang == SYN_LANG_XML ||
         lex_lang == SYN_LANG_MAKE || lex_lang == SYN_LANG_CMAKE ||
         lex_lang == SYN_LANG_CSS;
}


static int host_ts_bridge_lang(int lex_lang) {
  if (lex_lang == SYN_LANG_GO)
    return TRICH_SYNTAX_LANG_GO;
  if (lex_lang == SYN_LANG_JSON)
    return TRICH_SYNTAX_LANG_JSON;
  if (lex_lang == SYN_LANG_C)
    return TRICH_SYNTAX_LANG_C;
  if (lex_lang == SYN_LANG_JS)
    return TRICH_SYNTAX_LANG_JS;
  if (lex_lang == SYN_LANG_PYTHON)
    return TRICH_SYNTAX_LANG_PY;
  if (lex_lang == SYN_LANG_SQL)
    return TRICH_SYNTAX_LANG_SQL;
  if (lex_lang == SYN_LANG_HTML)
    return TRICH_SYNTAX_LANG_HTML;
  if (lex_lang == SYN_LANG_XML)
    return TRICH_SYNTAX_LANG_XML;
  if (lex_lang == SYN_LANG_MAKE)
    return TRICH_SYNTAX_LANG_MAKE;
  if (lex_lang == SYN_LANG_CMAKE)
    return TRICH_SYNTAX_LANG_CMAKE;
  if (lex_lang == SYN_LANG_CSS)
    return TRICH_SYNTAX_LANG_CSS;
  return TRICH_SYNTAX_LANG_PLAIN;
}


static const char *host_ts_lang_hint(int bridge_lang) {
  if (bridge_lang == TRICH_SYNTAX_LANG_GO)
    return "go";
  if (bridge_lang == TRICH_SYNTAX_LANG_JSON)
    return "json";
  if (bridge_lang == TRICH_SYNTAX_LANG_C)
    return "c";
  if (bridge_lang == TRICH_SYNTAX_LANG_JS)
    return "js";
  if (bridge_lang == TRICH_SYNTAX_LANG_PY)
    return "python";
  if (bridge_lang == TRICH_SYNTAX_LANG_SQL)
    return "sql";
  if (bridge_lang == TRICH_SYNTAX_LANG_HTML)
    return "html";
  if (bridge_lang == TRICH_SYNTAX_LANG_XML)
    return "xml";
  if (bridge_lang == TRICH_SYNTAX_LANG_MAKE)
    return "make";
  if (bridge_lang == TRICH_SYNTAX_LANG_CMAKE)
    return "cmake";
  if (bridge_lang == TRICH_SYNTAX_LANG_CSS)
    return "css";
  return NULL;
}


HostTsSlot *host_ts_active_slot(Host *h) {
  HostTs *ts = &h->ts;

  if (ts->active_slot < 0 || ts->active_slot >= HOST_TS_SLOTS)
    return NULL;
  return &ts->slots[ts->active_slot];
}


static void host_ts_init(Host *h) {
  HostTs *ts = &h->ts;

  if (ts->enabled || ts->bridge_failed || h->opt.no_syntax ||
      h->opt.lexical_syntax)
    return;
  trich_host_config_init(&ts->cfg);
  ts->cfg.allow_go = 1;
  ts->cfg.allow_json = 1;
  ts->cfg.allow_c = 1;
  ts->cfg.allow_js = 1;
  ts->cfg.allow_py = 1;
  ts->cfg.allow_sql = 1;
  ts->cfg.allow_html = 1;
  ts->cfg.allow_xml = 1;
  ts->cfg.allow_make = 1;
  ts->cfg.allow_cmake = 1;
  ts->cfg.allow_css = 1;
  if (h->opt.syntax_timeout_ms >= 0)
    ts->cfg.timeout_ms = (double)h->opt.syntax_timeout_ms;
  ts->enabled = 1;
  if (ts->active_slot < 0)
    ts->active_slot = -1;
}


static void host_ts_slot_cache_clear(HostTsSlot *slot) {
  free(slot->cache_spans);
  free(slot->cache_line_off);
  slot->cache_spans = NULL;
  slot->cache_line_off = NULL;
  slot->cache_valid = 0;
  slot->cache_span_count = 0;
  slot->cache_doc_key[0] = '\0';
  slot->cache_revision = 0;
  slot->cache_start = 0;
  slot->cache_end = 0;
  slot->cache_full_doc = 0;
  slot->cache_lang = 0;
  slot->cache_root_has_error = 0;
  slot->cache_cache_hit = 0;
  slot->cache_async_installed = 0;
  slot->cache_request_seq = 0;
  slot->cache_reason[0] = '\0';
  slot->cache_error[0] = '\0';
  slot->cache_elapsed_ms = 0.0;
  slot->cache_parse_ms = 0.0;
  slot->cache_query_ms = 0.0;
  slot->cache_normalize_ms = 0.0;
}


static void host_ts_slot_fallback_clear(HostTsSlot *slot) {
  slot->fallback_valid = 0;
  slot->fallback_doc_key[0] = '\0';
  slot->fallback_revision = 0;
  slot->fallback_start = 0;
  slot->fallback_end = 0;
  slot->fallback_full_doc = 0;
  slot->fallback_lang = 0;
  slot->fallback_reason[0] = '\0';
  slot->fallback_error[0] = '\0';
  slot->fallback_elapsed_ms = 0.0;
}


static void host_ts_slot_release(HostTsSlot *slot) {
  if (!slot)
    return;
  if (slot->bridge)
    trich_host_free(slot->bridge);
  host_ts_slot_cache_clear(slot);
  host_ts_slot_fallback_clear(slot);
  memset(slot, 0, sizeof(*slot));
}


void host_ts_cleanup(Host *h) {
  HostTs *ts = &h->ts;
  int i;

  for (i = 0; i < HOST_TS_SLOTS; i++)
    host_ts_slot_release(&ts->slots[i]);
  ts->enabled = 0;
  ts->active_slot = -1;
}


static HostTsSlot *host_ts_slot_get(Host *h, const char *doc_key) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot = NULL;
  char esc[160];
  int i;
  int idx = -1;
  int old_active = ts->active_slot;

  for (i = 0; i < HOST_TS_SLOTS; i++) {
    if (ts->slots[i].used && strcmp(ts->slots[i].doc_key, doc_key) == 0) {
      idx = i;
      slot = &ts->slots[i];
      break;
    }
  }
  if (!slot) {
    for (i = 0; i < HOST_TS_SLOTS; i++) {
      if (!ts->slots[i].used) {
        idx = i;
        slot = &ts->slots[i];
        break;
      }
    }
  }
  if (!slot) {
    int victim = 0;

    for (i = 1; i < HOST_TS_SLOTS; i++) {
      if (ts->slots[i].last_used < ts->slots[victim].last_used)
        victim = i;
    }
    idx = victim;
    slot = &ts->slots[victim];
    log_escape_text(slot->doc_key, esc, sizeof(esc));
    printf("info host_syntax_slot event=evict slot=%d doc=%s slots=%d\n",
           idx, esc, HOST_TS_SLOTS);
    fflush(stdout);
    ts->slot_evictions++;
    host_ts_slot_release(slot);
  }
  if (!slot->used) {
    slot->used = 1;
    snprintf(slot->doc_key, sizeof(slot->doc_key), "%s", doc_key);
    slot->cfg = ts->cfg;
    slot->bridge = trich_host_new(&slot->cfg);
    ts->slot_creates++;
    if (!slot->bridge) {
      slot->bridge_failed = 1;
      ts->bridge_failed = 1;
      printf("info host_syntax_engine engine=lexical parser=lexical "
             "legacy_engine=fallback reason=bridge_init_failed\n");
      fflush(stdout);
    }
    log_escape_text(doc_key, esc, sizeof(esc));
    printf("info host_syntax_slot event=create slot=%d doc=%s slots=%d "
           "bridge=%d\n", idx, esc, HOST_TS_SLOTS,
           slot->bridge ? 1 : 0);
    fflush(stdout);
  }
  ts->active_slot = idx;
  slot->last_used = ++ts->slot_clock;
  if (old_active != idx) {
    log_escape_text(doc_key, esc, sizeof(esc));
    printf("info host_syntax_slot event=active slot=%d doc=%s slots=%d\n",
           idx, esc, HOST_TS_SLOTS);
    fflush(stdout);
  }
  return slot;
}


int host_ts_key_same(const char *doc_key, uint64_t revision,
                            uint32_t start, uint32_t end,
                            const char *key2, uint64_t revision2,
                            uint32_t start2, uint32_t end2) {
  return doc_key && key2 && strcmp(doc_key, key2) == 0 &&
         revision == revision2 && start == start2 && end == end2;
}


static int host_ts_store_fallback(HostTsSlot *slot,
                                  const trich_host_result *r) {
  host_ts_slot_fallback_clear(slot);
  slot->fallback_valid = 1;
  snprintf(slot->fallback_doc_key, sizeof(slot->fallback_doc_key), "%.*s",
           TRICH_HOST_DOC_KEY_MAX - 1, r->doc_key);
  slot->fallback_revision = r->content_revision;
  slot->fallback_start = r->global_start_line;
  slot->fallback_end = r->global_end_line;
  slot->fallback_full_doc = r->full_doc;
  slot->fallback_lang = r->language;
  snprintf(slot->fallback_reason, sizeof(slot->fallback_reason), "%s",
           r->reason[0] ? r->reason : "fallback");
  snprintf(slot->fallback_error, sizeof(slot->fallback_error), "%s",
           r->error);
  slot->fallback_syntax_status = r->syntax_status;
  slot->fallback_syntax_state = r->syntax_state;
  slot->fallback_elapsed_ms = r->elapsed_ms;
  return 0;
}


static int host_ts_install_ready(Host *h, HostTsSlot *slot,
                                 const trich_host_result *r) {
  uint32_t nlines;
  uint32_t l;
  size_t idx = 0;
  size_t out_idx = 0;

  (void)h;
  host_ts_slot_cache_clear(slot);
  nlines = r->global_end_line >= r->global_start_line
               ? r->global_end_line - r->global_start_line : 0;
  if (nlines > 0) {
    slot->cache_line_off = calloc((size_t)nlines + 1, sizeof(uint32_t));
    if (!slot->cache_line_off)
      return -1;
    if (r->span_count > 0) {
      slot->cache_spans = calloc(r->span_count, sizeof(SyntaxSpan));
      if (!slot->cache_spans) {
        free(slot->cache_line_off);
        slot->cache_line_off = NULL;
        return -1;
      }
    }
    for (l = 0; l < nlines; l++) {
      uint32_t gline = r->global_start_line + l;

      slot->cache_line_off[l] = (uint32_t)out_idx;
      while (idx < r->span_count && r->spans[idx].line < gline)
        idx++;
      while (idx < r->span_count && r->spans[idx].line == gline) {
        const trich_host_span *s = &r->spans[idx];

        if (s->end_byte > s->start_byte) {
          slot->cache_spans[out_idx].start = (int)s->start_byte;
          slot->cache_spans[out_idx].end = (int)s->end_byte;
          slot->cache_spans[out_idx].cls = s->cls;
          out_idx++;
        }
        idx++;
      }
    }
    slot->cache_span_count = out_idx;
    slot->cache_line_off[nlines] = (uint32_t)out_idx;
  }
  else {
    slot->cache_span_count = 0;
  }
  slot->cache_valid = 1;
  snprintf(slot->cache_doc_key, sizeof(slot->cache_doc_key), "%.*s",
           TRICH_HOST_DOC_KEY_MAX - 1, r->doc_key);
  slot->cache_revision = r->content_revision;
  slot->cache_start = r->global_start_line;
  slot->cache_end = r->global_end_line;
  slot->cache_full_doc = r->full_doc;
  slot->cache_lang = r->language;
  slot->cache_root_has_error = r->root_has_error;
  slot->cache_cache_hit = r->cache_hit;
  slot->cache_async_installed = 0;
  slot->cache_request_seq = r->request_seq;
  snprintf(slot->cache_reason, sizeof(slot->cache_reason), "%s",
           r->reason[0] ? r->reason : "ok");
  snprintf(slot->cache_error, sizeof(slot->cache_error), "%s", r->error);
  slot->cache_elapsed_ms = r->elapsed_ms;
  slot->cache_parse_ms = r->parse_ms;
  slot->cache_query_ms = r->query_ms;
  slot->cache_normalize_ms = r->normalize_ms;
  return 0;
}


static void host_ts_log_request(Host *h, const char *doc_key, int lang,
                                uint64_t revision, uint32_t start,
                                uint32_t end, size_t lines, size_t bytes,
                                int full_doc) {
  char key[256];

  snprintf(key, sizeof(key), "%s|%d|%llu|%u:%u|%zu|%zu|%d", doc_key, lang,
           (unsigned long long)revision, start, end, lines, bytes, full_doc);
  if (h->ts.have_last_req_key && strcmp(h->ts.last_req_key, key) == 0)
    return;
  snprintf(h->ts.last_req_key, sizeof(h->ts.last_req_key), "%s", key);
  h->ts.have_last_req_key = 1;
  {
    char es[160];

    log_escape_text(doc_key, es, sizeof(es));
    printf("info host_syntax_req doc=%s engine=tree-sitter parser=tree-sitter "
           "lang=%s revision=%llu window=%u:%u lines=%zu bytes=%zu "
           "full_doc=%d\n",
           es, host_ts_lang_hint(lang) ? host_ts_lang_hint(lang) : "plain",
           (unsigned long long)revision, start, end, lines, bytes, full_doc);
    fflush(stdout);
  }
}


static void host_ts_set_want_from_result(Host *h, HostTsSlot *slot,
                                         const char *doc_key, int lang,
                                         int lex_lang, uint64_t revision,
                                         uint32_t start, uint32_t end,
                                         int full_doc) {
  HostTs *ts = &h->ts;

  (void)h;
  snprintf(slot->want_doc_key, sizeof(slot->want_doc_key), "%.*s",
           TRICH_HOST_DOC_KEY_MAX - 1, doc_key);
  slot->want_revision = revision;
  slot->want_start = start;
  slot->want_end = end;
  slot->want_full_doc = full_doc;
  slot->want_lang = lang;
  slot->want_lex_lang = lex_lang;
  slot->want_valid = 1;
  ts->pass_want_valid = 1;
}


static void host_ts_pass_ready_meta(Host *h) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot = host_ts_active_slot(h);

  ts->pass_ready = 1;
  ts->pass_pending = 0;
  ts->pass_fallback = 0;
  ts->pass_engine = "tree-sitter";
  ts->pass_status = "ready";
  if (!slot)
    return;
  snprintf(ts->pass_reason, sizeof(ts->pass_reason), "%s",
           slot->cache_reason[0] ? slot->cache_reason : "ok");
  ts->pass_revision = slot->cache_revision;
  ts->pass_start = slot->cache_start;
  ts->pass_end = slot->cache_end;
  ts->pass_full_doc = slot->cache_full_doc;
  ts->pass_lang = slot->cache_lang;
  ts->pass_ms = slot->cache_elapsed_ms;
  ts->pass_parse_ms = slot->cache_parse_ms;
}


static void host_ts_pass_fallback_meta(Host *h, const char *reason) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot = host_ts_active_slot(h);

  ts->pass_ready = 0;
  ts->pass_pending = 0;
  ts->pass_fallback = 1;
  ts->pass_engine = "lexical";
  ts->pass_status = "fallback";
  snprintf(ts->pass_reason, sizeof(ts->pass_reason), "%s",
           reason && reason[0] ? reason : "fallback");
  if (!slot)
    return;
  ts->pass_revision = slot->want_revision;
  ts->pass_start = slot->want_start;
  ts->pass_end = slot->want_end;
  ts->pass_full_doc = slot->want_full_doc;
  ts->pass_lang = slot->want_lang;
  ts->pass_ms = 0.0;
  ts->pass_parse_ms = 0.0;
}


static void host_ts_pass_pending_meta(Host *h) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot = host_ts_active_slot(h);

  ts->pass_ready = 0;
  ts->pass_pending = 1;
  ts->pass_fallback = 0;
  ts->pass_engine = "tree-sitter";
  ts->pass_status = "pending";
  snprintf(ts->pass_reason, sizeof(ts->pass_reason), "pending");
  if (!slot)
    return;
  ts->pass_revision = slot->want_revision;
  ts->pass_start = slot->want_start;
  ts->pass_end = slot->want_end;
  ts->pass_full_doc = slot->want_full_doc;
  ts->pass_lang = slot->want_lang;
  ts->pass_ms = 0.0;
  ts->pass_parse_ms = 0.0;
}


static void host_ts_cancel_fake_result(const HostTsSlot *slot,
                                       trich_host_result *fake,
                                       const char *doc_key,
                                       uint64_t revision, uint32_t start,
                                       uint32_t end, int full_doc, int lang) {
  trich_host_result_init(fake);
  snprintf(fake->doc_key, sizeof(fake->doc_key), "%s", doc_key);
  fake->content_revision = revision;
  fake->global_start_line = start;
  fake->global_end_line = end;
  fake->full_doc = full_doc;
  fake->language = lang;
  fake->syntax_status = TRICH_SYNTAX_STATUS_CANCELLED;
  fake->syntax_state = TRICH_SYNTAX_STATE_DEGRADED;
  fake->syntax_reason = TRICH_SYNTAX_REASON_CANCELLED;
  snprintf(fake->reason, sizeof(fake->reason), "cancelled");
  snprintf(fake->error, sizeof(fake->error), "cancelled");
  (void)slot;
}


static void host_ts_handle_take(Host *h, HostTsSlot *slot,
                                trich_host_poll_status st,
                                trich_host_result *r, int from_async) {
  HostTs *ts = &h->ts;

  if (st == TRICH_HOST_POLL_READY) {
    if (slot->req_cancelled) {
      trich_host_result fake;

      host_ts_cancel_fake_result(slot, &fake, r->doc_key,
                                 r->content_revision, r->global_start_line,
                                 r->global_end_line, r->full_doc,
                                 r->language);
      host_ts_store_fallback(slot, &fake);
      slot->req_pending = 0;
      host_ts_pass_fallback_meta(h, "cancelled");
    }
    else if (host_ts_install_ready(h, slot, r) == 0) {
      slot->req_pending = 0;
      host_ts_slot_fallback_clear(slot);
      if (from_async) {
        slot->cache_async_installed = 1;
      }
      else {
        ts->pass_cache_miss = 1;
        host_ts_pass_ready_meta(h);
        ts->pass_dirty = ts->pass_replaced_dirty ? 1 : 0;
      }
    }
    else {
      host_ts_store_fallback(slot, r);
      slot->req_pending = 0;
      host_ts_pass_fallback_meta(h, "install_failed");
    }
  }
  else if (st == TRICH_HOST_POLL_FALLBACK) {
    if (slot->req_cancelled) {
      snprintf(r->reason, sizeof(r->reason), "%s", "cancelled");
      snprintf(r->error, sizeof(r->error), "%s", "cancelled");
      r->syntax_status = TRICH_SYNTAX_STATUS_CANCELLED;
      r->syntax_state = TRICH_SYNTAX_STATE_DEGRADED;
      r->syntax_reason = TRICH_SYNTAX_REASON_CANCELLED;
    }
    host_ts_store_fallback(slot, r);
    slot->req_pending = 0;
    host_ts_pass_fallback_meta(h, slot->fallback_reason);
    ts->pass_ms = r->elapsed_ms;
    ts->pass_parse_ms = r->parse_ms;
  }
  else if (st == TRICH_HOST_POLL_PENDING) {
    slot->req_pending = 1;
    host_ts_pass_pending_meta(h);
  }
  else if (st == TRICH_HOST_POLL_STALE) {
    slot->req_pending = 0;
    host_ts_pass_fallback_meta(h, "stale");
  }
  else if (st == TRICH_HOST_POLL_ERROR) {
    slot->req_pending = 0;
    host_ts_pass_fallback_meta(h, r->reason[0] ? r->reason : "error");
  }
  else {
    slot->req_pending = 0;
    host_ts_pass_fallback_meta(h, "none");
  }
}


static const ServicePane *host_ts_pane_for_entry(const ServiceView *v,
                                                 const ServiceViewEntry *ae) {
  int i;

  if (!v || !ae)
    return NULL;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (p->view && ae->id && strcmp(p->view, ae->id) == 0)
      return p;
  }
  return service_active_pane(v);
}


/* Make partial windows can start/end inside a target recipe, a continued
 * logical line, or a conditional block.  Parsing just the visible fragment
 * then makes tree-sitter emit broad ERROR nodes over ordinary lines (the
 * owner's Makefile scrolling red-block bug).  Wrap window fragments in a
 * bounded synthetic Make frame: balance enclosing conditionals with synthetic
 * ifeq/endif lines (only when the fragment continues an enclosing document),
 * add a synthetic target or assignment continuation when the first line needs
 * one, close a trailing backslash continuation, and terminate the final line
 * with a synthetic comment when the window is not at EOF.  Synthetic lines are
 * mapped outside the visible range (global_start_line shifts left by the
 * prelude) so every real line keeps its exact global index and spans on
 * synthetic lines are never rendered. */
static int host_ts_make_kw(const char *s, size_t len, char *kw, size_t kwsz) {
  size_t i = 0;
  size_t j = 0;

  while (i < len && (s[i] == ' ' || s[i] == '\t'))
    i++;
  if (i >= len || s[i] == '\t')
    return 0;
  while (i < len && s[i] != ' ' && s[i] != '\t' && s[i] != '(' &&
         s[i] != ':' && s[i] != '=' && s[i] != '\\' && s[i] != '\r') {
    if (j + 1 < kwsz)
      kw[j++] = s[i];
    i++;
  }
  kw[j] = '\0';
  return (int)j;
}

static int host_ts_make_open_kw(const char *kw) {
  return strcmp(kw, "ifeq") == 0 || strcmp(kw, "ifneq") == 0 ||
         strcmp(kw, "ifdef") == 0 || strcmp(kw, "ifndef") == 0;
}

static int host_ts_make_else_kw(const char *kw) {
  return strcmp(kw, "else") == 0;
}

static int host_ts_make_endif_kw(const char *kw) {
  return strcmp(kw, "endif") == 0;
}

static int host_ts_make_directive_kw(const char *kw) {
  static const char *const kws[] = {
    "ifeq", "ifneq", "ifdef", "ifndef", "else", "endif", "include",
    "sinclude", "-include", "define", "endef", "export", "unexport",
    "override", "vpath", "undefine", "private", NULL
  };
  int i;

  for (i = 0; kws[i]; i++)
    if (strcmp(kw, kws[i]) == 0)
      return 1;
  return 0;
}

static int host_ts_make_trailing_backslash(const trich_host_line *l) {
  size_t n = l ? l->len : 0;
  int count = 0;

  while (n > 0 && l->data[n - 1] == '\r')
    n--;
  while (n > 0 && l->data[n - 1] == '\\') {
    count++;
    n--;
  }
  return (count & 1) != 0;
}

static int host_ts_make_scan(const trich_host_line *lines, size_t count,
                            int *out_need_opens, int *out_balance) {
  int need_opens = 0;
  int balance = 0;
  int def_depth = 0;
  size_t i;

  for (i = 0; i < count; i++) {
    const trich_host_line *l = &lines[i];
    char kw[64];

    if (!l->data || l->len == 0 || l->data[0] == '\t')
      continue;
    if (!host_ts_make_kw(l->data, l->len, kw, sizeof(kw)))
      continue;
    if (strcmp(kw, "define") == 0) {
      def_depth++;
      continue;
    }
    if (strcmp(kw, "endef") == 0) {
      if (def_depth > 0)
        def_depth--;
      continue;
    }
    if (def_depth > 0)
      continue;
    if (host_ts_make_open_kw(kw))
      balance++;
    else if (host_ts_make_endif_kw(kw)) {
      if (balance <= 0)
        need_opens++;
      else
        balance--;
    }
    else if (host_ts_make_else_kw(kw) && balance <= 0) {
      need_opens++;
      balance = 1;
    }
  }
  *out_need_opens = need_opens;
  *out_balance = balance;
  return 0;
}

static int host_ts_make_frame(trich_host_line **io_lines, size_t *io_count,
                              uint32_t *io_start, uint32_t *io_end,
                              int total_doc_lines, int have_total) {
  static const char k_open[] = "ifeq (1,1)";
  static const char k_target[] = "__trich_window_context__:";
  static const char k_assign[] = "__trich_window_context__ = \\";
  static const char k_cont[] = "\t__trich_window_context__";
  static const char k_endif[] = "endif";
  static const char k_sentinel[] = "# __trich_window_context__";
  trich_host_line *old_lines = *io_lines;
  size_t old_count = *io_count;
  uint32_t start = *io_start;
  uint32_t end = *io_end;
  int at_doc_end = have_total && total_doc_lines > 0 &&
                   end >= (uint32_t)total_doc_lines;
  int need_opens = 0;
  int balance = 0;
  int opens = 0;
  int leading_kind = 0; /* 1 = target for tab recipe, 2 = '=' continuation */
  int post_cont = 0;
  int post_endifs = 0;
  int post_sentinel = 0;
  size_t pre_count;
  size_t post_count;
  size_t total;
  size_t out = 0;
  trich_host_line *framed;
  size_t i;

  if (start == 0 && at_doc_end)
    return 0;
  host_ts_make_scan(old_lines, old_count, &need_opens, &balance);
  if (start > 0 && old_count > 0 && old_lines[0].data &&
      old_lines[0].len > 0) {
    const trich_host_line *first = &old_lines[0];
    char kw[64];

    if (first->data[0] == '\t')
      leading_kind = 1;
    else if (first->data[0] == ' ') {
      size_t p = 0;

      while (p < first->len && first->data[p] == ' ')
        p++;
      if (p < first->len && first->data[p] != '#') {
        if (host_ts_make_kw(first->data, first->len, kw, sizeof(kw)) &&
            !host_ts_make_directive_kw(kw))
          leading_kind = 2;
      }
    }
  }
  opens = need_opens;
  {
    uint32_t avail = start;

    if (leading_kind) {
      if (avail > 0)
        avail--;
      else
        leading_kind = 0;
    }
    if ((uint32_t)opens > avail)
      opens = (int)avail;
  }
  /* Recompute remaining open conditionals with the clamped synthetic opens. */
  {
    int b = opens;
    int def_depth = 0;

    for (i = 0; i < old_count; i++) {
      const trich_host_line *l = &old_lines[i];
      char kw[64];

      if (!l->data || l->len == 0 || l->data[0] == '\t')
        continue;
      if (!host_ts_make_kw(l->data, l->len, kw, sizeof(kw)))
        continue;
      if (strcmp(kw, "define") == 0) {
        def_depth++;
        continue;
      }
      if (strcmp(kw, "endef") == 0) {
        if (def_depth > 0)
          def_depth--;
        continue;
      }
      if (def_depth > 0)
        continue;
      if (host_ts_make_open_kw(kw))
        b++;
      else if (host_ts_make_endif_kw(kw)) {
        if (b > 0)
          b--;
      }
    }
    balance = b;
  }
  if (!at_doc_end) {
    if (old_count > 0 && old_lines[old_count - 1].data &&
        host_ts_make_trailing_backslash(&old_lines[old_count - 1]))
      post_cont = 1;
    if (balance > 0)
      post_endifs = balance;
    if (!post_cont && post_endifs == 0)
      post_sentinel = 1;
  }
  pre_count = (size_t)opens + (leading_kind ? 1u : 0u);
  post_count = (size_t)post_cont + (size_t)post_endifs +
               (size_t)post_sentinel;
  if (pre_count == 0 && post_count == 0)
    return 0;
  if (pre_count > (size_t)start)
    return 0;
  total = pre_count + old_count + post_count;
  framed = calloc(total, sizeof(trich_host_line));
  if (!framed)
    return -1;
  for (i = 0; i < (size_t)opens; i++) {
    framed[out].data = k_open;
    framed[out].len = sizeof(k_open) - 1;
    out++;
  }
  if (leading_kind == 1) {
    framed[out].data = k_target;
    framed[out].len = sizeof(k_target) - 1;
    out++;
  }
  else if (leading_kind == 2) {
    framed[out].data = k_assign;
    framed[out].len = sizeof(k_assign) - 1;
    out++;
  }
  for (i = 0; i < old_count; i++)
    framed[out++] = old_lines[i];
  if (post_cont) {
    framed[out].data = k_cont;
    framed[out].len = sizeof(k_cont) - 1;
    out++;
  }
  for (i = 0; i < (size_t)post_endifs; i++) {
    framed[out].data = k_endif;
    framed[out].len = sizeof(k_endif) - 1;
    out++;
  }
  if (post_sentinel) {
    framed[out].data = k_sentinel;
    framed[out].len = sizeof(k_sentinel) - 1;
    out++;
  }
  free(old_lines);
  *io_lines = framed;
  *io_count = out;
  *io_start = start - (uint32_t)pre_count;
  *io_end = *io_start + (uint32_t)out;
  return 0;
}


static void host_ts_prepare(Host *h) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot = NULL;
  char doc_key[TRICH_HOST_DOC_KEY_MAX];
  const char *name = NULL;
  const char *title = NULL;
  int lex_lang = SYN_LANG_PLAIN;
  int lang = TRICH_SYNTAX_LANG_PLAIN;
  uint64_t revision = 0;
  uint32_t start = 0;
  uint32_t end = 0;
  int full_doc = 0;
  const trich_host_line *req_lines = NULL;
  size_t req_line_count = 0;
  const char *req_text = NULL;
  size_t req_text_len = 0;
  trich_host_line *owned_lines = NULL;
  size_t bytes = 0;
  int total_doc_lines = 0;
  int have_total_doc = 0;
  int cache_match;
  int req_match;

  ts->pass_ready = 0;
  ts->pass_pending = 0;
  ts->pass_fallback = 0;
  ts->pass_rejected = 0;
  ts->pass_used = 0;
  ts->pass_rendered_spans = 0;
  ts->pass_lines = 0;
  ts->pass_replaced_dirty = 0;
  ts->pass_cache_hit = 0;
  ts->pass_cache_miss = 0;
  ts->pass_dirty = 0;
  ts->pass_engine = "none";
  ts->pass_status = "none";
  ts->pass_reason[0] = '\0';
  ts->pass_doc_key[0] = '\0';
  ts->pass_revision = 0;
  ts->pass_start = 0;
  ts->pass_end = 0;
  ts->pass_full_doc = 0;
  ts->pass_lang = TRICH_SYNTAX_LANG_PLAIN;
  ts->pass_lex_lang = SYN_LANG_PLAIN;
  ts->pass_ms = 0.0;
  ts->pass_parse_ms = 0.0;
  ts->pass_want_valid = 0;
  doc_key[0] = '\0';

  if (h->opt.no_syntax || h->opt.lexical_syntax)
    return;
  if (!ts->enabled && !ts->bridge_failed)
    host_ts_init(h);
  if (!ts->enabled)
    return;

  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    size_t total = 0;
    size_t i;

    if (!ae)
      return;
    if (ae->surface && strcmp(ae->surface, "dir") == 0)
      return;
    if (ae->kind && strcmp(ae->kind, "external-stream") == 0)
      return;
    name = (ae->buffer_name && ae->buffer_name[0]) ? ae->buffer_name
                                                    : "";
    title = ae->title ? ae->title : "";
    lex_lang = host_entry_effective_language(h, ae);
    lang = host_ts_bridge_lang(lex_lang);
    if (!host_ts_lang_allowed(lex_lang))
      return;
    if (ae->id && ae->id[0])
      snprintf(doc_key, sizeof(doc_key), "view:%.*s", 110, ae->id);
    else
      snprintf(doc_key, sizeof(doc_key), "src:%.*s", 110,
               name[0] ? name : title);
    if (h->windowed_on && ae->has_window) {
      int count = ae->n_lines;

      if (count <= 0 || !ae->lines)
        return;
      start = ae->window_start_line > 0 ? (uint32_t)ae->window_start_line : 0;
      total_doc_lines = service_entry_line_count(ae);
      have_total_doc = 1;
      owned_lines = calloc((size_t)count, sizeof(trich_host_line));
      if (!owned_lines)
        return;
      for (i = 0; i < (size_t)count; i++) {
        const char *line = ae->lines[i] ? ae->lines[i] : "";

        owned_lines[i].data = line;
        owned_lines[i].len = strlen(line);
      }
      req_lines = owned_lines;
      req_line_count = (size_t)count;
      end = start + (uint32_t)count;
      full_doc = 0;
    }
    else if (ae->lines && ae->n_lines > 0) {
      int n = ae->n_lines;

      for (i = 0; i < (size_t)n; i++)
        total += strlen(ae->lines[i] ? ae->lines[i] : "") +
                 (i + 1 < (size_t)n ? 1 : 0);
      if (total <= (size_t)ts->cfg.small_doc_max_bytes) {
        owned_lines = calloc((size_t)n, sizeof(trich_host_line));
        if (!owned_lines)
          return;
        for (i = 0; i < (size_t)n; i++) {
          const char *line = ae->lines[i] ? ae->lines[i] : "";

          owned_lines[i].data = line;
          owned_lines[i].len = strlen(line);
        }
        req_lines = owned_lines;
        req_line_count = (size_t)n;
        start = 0;
        end = (uint32_t)n;
        full_doc = 1;
      }
      else {
        const ServicePane *p = host_ts_pane_for_entry(v, ae);
        int rows = 1;
        int first = 0;
        int count;
        int total_lines = service_entry_line_count(ae);

        total_doc_lines = total_lines;
        have_total_doc = 1;
        if (p) {
          int has_tabs = 0;

          rows = p->viewport_rows > 0 ? p->viewport_rows
                                      : p->rows - (has_tabs ? 1 : 0);
          first = p->first_line;
        }
        if (rows < 1)
          rows = 1;
        if (first < 0)
          first = 0;
        if (total_lines > 0 && first >= total_lines)
          first = total_lines > 0 ? total_lines - 1 : 0;
        count = rows;
        if (total_lines > 0 && first + count > total_lines)
          count = total_lines - first;
        if (count < 1)
          return;
        owned_lines = calloc((size_t)count, sizeof(trich_host_line));
        if (!owned_lines)
          return;
        for (i = 0; i < (size_t)count; i++) {
          const char *line = service_entry_line_at(ae, first + (int)i);

          if (!line)
            line = "";
          owned_lines[i].data = line;
          owned_lines[i].len = strlen(line);
        }
        req_lines = owned_lines;
        req_line_count = (size_t)count;
        start = (uint32_t)first;
        end = start + (uint32_t)count;
        full_doc = 0;
      }
    }
    else
      return;
    if (doc_key[0])
      snprintf(ts->pass_doc_key, sizeof(ts->pass_doc_key), "%s", doc_key);
    slot = doc_key[0] ? host_ts_slot_get(h, doc_key) : NULL;
    if (!slot) {
      free(owned_lines);
      return;
    }
    if (req_lines && req_line_count > 0) {
      unsigned long long hash = 1469598103934665603ULL;
      uint64_t svc_rev = (uint64_t)service_entry_content_revision(ae);
      size_t k;
      int doc_changed = strcmp(slot->core_doc, doc_key) != 0;

      for (i = 0; i < req_line_count; i++) {
        for (k = 0; k < req_lines[i].len; k++) {
          hash ^= (unsigned char)req_lines[i].data[k];
          hash *= 1099511628211ULL;
        }
        if (i + 1 < req_line_count) {
          hash ^= (unsigned char)'\n';
          hash *= 1099511628211ULL;
        }
      }
      if (!slot->core_hash_valid || doc_changed || slot->core_hash != hash ||
          slot->local_source_rev != svc_rev) {
        if (doc_changed || !slot->core_hash_valid) {
          slot->core_rev = svc_rev > 0 ? svc_rev : 1;
        }
        else if (svc_rev > slot->core_rev)
          slot->core_rev = svc_rev;
        else
          slot->core_rev++;
        if (slot->core_rev == 0)
          slot->core_rev = 1;
        snprintf(slot->core_doc, sizeof(slot->core_doc), "%s", doc_key);
        slot->core_hash = hash;
        slot->local_source_rev = svc_rev;
        slot->core_hash_valid = 1;
      }
      revision = slot->core_rev;
    }
    else {
      free(owned_lines);
      return;
    }
  }
  else {
    const char *text;
    size_t len;
    unsigned long long hash;

    if (!h->core || slice_current_index(h->core) < 0)
      return;
    name = slice_current_name(h->core);
    lex_lang = host_core_effective_language(h);
    lang = host_ts_bridge_lang(lex_lang);
    if (!host_ts_lang_allowed(lex_lang))
      return;
    snprintf(doc_key, sizeof(doc_key), "core:%.*s", 110,
             name ? name : "");
    snprintf(ts->pass_doc_key, sizeof(ts->pass_doc_key), "%s", doc_key);
    slot = host_ts_slot_get(h, doc_key);
    if (!slot)
      return;
    text = slice_current_text(h->core);
    len = text ? strlen(text) : 0;
    hash = syntax_hash_bytes(text ? text : "", len);
    if (!slot->core_hash_valid || strcmp(slot->core_doc, doc_key) != 0 ||
        slot->core_hash != hash) {
      snprintf(slot->core_doc, sizeof(slot->core_doc), "%s", doc_key);
      slot->core_hash = hash;
      slot->core_hash_valid = 1;
      slot->core_rev++;
      if (slot->core_rev == 0)
        slot->core_rev = 1;
    }
    revision = slot->core_rev;
    if (len <= (size_t)ts->cfg.small_doc_max_bytes) {
      uint32_t nlines = 0;
      size_t p;

      for (p = 0; p < len; p++)
        if (text[p] == '\n')
          nlines++;
      if (len > 0)
        nlines++;
      req_text = text;
      req_text_len = len;
      start = 0;
      end = nlines;
      full_doc = 1;
    }
    else {
      int total_lines = 0;
      size_t p;
      int count;
      int first = h->scroll_top < 0 ? 0 : h->scroll_top;
      size_t i;
      size_t pos = 0;
      int line_no = 0;

      for (p = 0; p < len; p++)
        if (text[p] == '\n')
          total_lines++;
      total_lines++;
      total_doc_lines = total_lines;
      have_total_doc = 1;
      if (first >= total_lines)
        first = total_lines > 0 ? total_lines - 1 : 0;
      count = h->vis_rows > 0 ? h->vis_rows : 1;
      if (first + count > total_lines)
        count = total_lines - first;
      if (count < 1)
        return;
      owned_lines = calloc((size_t)count, sizeof(trich_host_line));
      if (!owned_lines)
        return;
      pos = 0;
      line_no = 0;
      while (line_no < first && pos < len) {
        if (text[pos] == '\n')
          line_no++;
        pos++;
      }
      for (i = 0; i < (size_t)count; i++) {
        size_t line_start = pos;
        size_t line_end;

        while (pos < len && text[pos] != '\n')
          pos++;
        line_end = pos;
        owned_lines[i].data = text + line_start;
        owned_lines[i].len = line_end - line_start;
        if (pos < len && text[pos] == '\n')
          pos++;
      }
      req_lines = owned_lines;
      req_line_count = (size_t)count;
      start = (uint32_t)first;
      end = start + (uint32_t)count;
      full_doc = 0;
    }
  }

  if (!doc_key[0] || !slot) {
    free(owned_lines);
    return;
  }
  if (lex_lang == SYN_LANG_MAKE && full_doc == 0 && req_lines &&
      req_line_count > 0) {
    if (host_ts_make_frame(&owned_lines, &req_line_count, &start, &end,
                           total_doc_lines, have_total_doc) != 0) {
      free(owned_lines);
      return;
    }
    req_lines = owned_lines;
  }
  host_ts_set_want_from_result(h, slot, doc_key, lang, lex_lang, revision,
                               start, end, full_doc);
  if (!slot->bridge) {
    host_ts_pass_fallback_meta(h, "bridge_init_failed");
    ts->pass_lex_lang = lex_lang;
    free(owned_lines);
    return;
  }

  cache_match = slot->cache_valid &&
                host_ts_key_same(slot->cache_doc_key, slot->cache_revision,
                                 slot->cache_start, slot->cache_end, doc_key,
                                 revision, start, end) &&
                slot->cache_full_doc == full_doc &&
                slot->cache_lang == lang;
  if (cache_match) {
    host_ts_pass_ready_meta(h);
    ts->pass_lex_lang = lex_lang;
    if (slot->cache_async_installed) {
      ts->pass_cache_miss = 1;
      slot->cache_async_installed = 0;
    }
    else
      ts->pass_cache_hit = 1;
    free(owned_lines);
    return;
  }
  if (slot->cache_valid) {
    if (strcmp(slot->cache_doc_key, doc_key) == 0 &&
        (slot->cache_revision != revision || slot->cache_start != start ||
         slot->cache_end != end || slot->cache_full_doc != full_doc ||
         slot->cache_lang != lang))
      ts->pass_replaced_dirty = 1;
    /* Keep the previous same-document result while the replacement parse is
     * pending: dropping it here made every edit flash the visible text from
     * tree-sitter colours to lexical fallback and back on the async result. */
    if (strcmp(slot->cache_doc_key, doc_key) != 0 ||
        slot->cache_lang != lang)
      host_ts_slot_cache_clear(slot);
  }
  if (slot->fallback_valid &&
      host_ts_key_same(slot->fallback_doc_key, slot->fallback_revision,
                       slot->fallback_start, slot->fallback_end, doc_key,
                       revision, start, end) &&
      slot->fallback_full_doc == full_doc && slot->fallback_lang == lang) {
    host_ts_pass_fallback_meta(h, slot->fallback_reason);
    ts->pass_lex_lang = lex_lang;
    ts->pass_ms = slot->fallback_elapsed_ms;
    free(owned_lines);
    return;
  }
  if (req_lines) {
    size_t i;

    for (i = 0; i < req_line_count; i++)
      bytes += req_lines[i].len + (i + 1 < req_line_count ? 1 : 0);
  }
  else
    bytes = req_text_len;

  req_match = slot->have_req &&
              host_ts_key_same(slot->req_doc_key, slot->req_revision,
                               slot->req_start, slot->req_end, doc_key,
                               revision, start, end) &&
              slot->req_full_doc == full_doc && slot->req_lang == lang;
  if (!req_match) {
    int old_pending = slot->have_req && slot->req_pending;
    int old_diff = slot->have_req &&
                   !host_ts_key_same(slot->req_doc_key, slot->req_revision,
                                     slot->req_start, slot->req_end, doc_key,
                                     revision, start, end);
    char old_doc[TRICH_HOST_DOC_KEY_MAX];
    uint64_t old_rev = slot->req_revision;
    uint32_t old_start = slot->req_start;
    uint32_t old_end = slot->req_end;
    trich_host_request rq;
    int rc;

    old_doc[0] = '\0';
    if (old_pending || old_diff)
      snprintf(old_doc, sizeof(old_doc), "%s", slot->req_doc_key);
    memset(&rq, 0, sizeof(rq));
    rq.doc_key = slot->want_doc_key;
    rq.language = host_ts_lang_hint(lang);
    rq.content_revision = revision;
    rq.global_start_line = start;
    rq.full_doc = full_doc;
    if (req_lines) {
      rq.lines = req_lines;
      rq.line_count = req_line_count;
    }
    else {
      rq.text = req_text;
      rq.text_len = req_text_len;
    }
    rc = trich_host_submit(slot->bridge, &rq);
    host_ts_log_request(h, slot->want_doc_key, lang, revision, start, end,
                        req_line_count ? req_line_count
                                       : (size_t)(end - start),
                        bytes, full_doc);
    snprintf(slot->req_doc_key, sizeof(slot->req_doc_key), "%s",
             slot->want_doc_key);
    slot->req_revision = revision;
    slot->req_start = start;
    slot->req_end = end;
    slot->req_full_doc = full_doc;
    slot->req_lang = lang;
    slot->have_req = 1;
    slot->req_pending = 0;
    slot->req_cancelled = 0;
    host_ts_slot_fallback_clear(slot);
    if (rc != 0) {
      host_ts_pass_fallback_meta(h, "submit_failed");
      ts->pass_lex_lang = lex_lang;
      free(owned_lines);
      return;
    }
    if (old_doc[0]) {
      trich_host_result old_res;
      trich_host_poll_status old_st;

      trich_host_result_init(&old_res);
      old_st = trich_host_poll(slot->bridge, old_doc, old_rev, old_start,
                              old_end, &old_res);
      if (old_st == TRICH_HOST_POLL_STALE) {
        printf("info host_syntax_stale doc=%.*s old_revision=%llu "
               "new_revision=%llu old_window=%u:%u new_window=%u:%u "
               "old_pending=%d\n",
               TRICH_HOST_DOC_KEY_MAX - 1, old_doc,
               (unsigned long long)old_rev,
               (unsigned long long)revision, old_start, old_end, start, end,
               old_pending);
        fflush(stdout);
      }
      trich_host_result_free(&old_res);
    }
  }
  {
    trich_host_result res;
    trich_host_poll_status st;

    trich_host_result_init(&res);
    st = trich_host_take(slot->bridge, slot->req_doc_key, slot->req_revision,
                        slot->req_start, slot->req_end, &res);
    host_ts_handle_take(h, slot, st, &res, 0);
    ts->pass_lex_lang = lex_lang;
    ts->pass_dirty = ts->pass_replaced_dirty ? 1 : 0;
    if (ts->pass_ready)
      ts->pass_cache_miss = 1;
    trich_host_result_free(&res);
  }
  if (ts->pass_reason[0] == '\0')
    host_ts_pass_fallback_meta(h, "none");
  free(owned_lines);
}


int host_ts_poll_async(Host *h) {
  HostTs *ts = &h->ts;
  int i;
  int rc = 0;

  if (!ts->enabled)
    return 0;
  for (i = 0; i < HOST_TS_SLOTS; i++) {
    HostTsSlot *slot = &ts->slots[i];
    trich_host_result res;
    trich_host_poll_status st;

    if (!slot->used || !slot->bridge || !slot->have_req ||
        !slot->req_pending)
      continue;
    if (slot->want_valid &&
        !host_ts_key_same(slot->req_doc_key, slot->req_revision,
                          slot->req_start, slot->req_end, slot->want_doc_key,
                          slot->want_revision, slot->want_start,
                          slot->want_end))
      continue;
    trich_host_result_init(&res);
    st = trich_host_take(slot->bridge, slot->req_doc_key, slot->req_revision,
                        slot->req_start, slot->req_end, &res);
    if (st == TRICH_HOST_POLL_PENDING) {
      rc = 1;
    }
    else if (st == TRICH_HOST_POLL_READY) {
      slot->req_pending = 0;
      if (slot->req_cancelled) {
        trich_host_result fake;

        host_ts_cancel_fake_result(slot, &fake, res.doc_key,
                                   res.content_revision,
                                   res.global_start_line, res.global_end_line,
                                   res.full_doc, res.language);
        host_ts_store_fallback(slot, &fake);
        if (i == ts->active_slot) {
          h->redraw_needed = 1;
          h->redraw_partial_ok = 0;
        }
      }
      else if (host_ts_install_ready(h, slot, &res) == 0) {
        host_ts_slot_fallback_clear(slot);
        slot->cache_async_installed = 1;
        if (i == ts->active_slot) {
          h->redraw_needed = 1;
          h->redraw_partial_ok = 0;
        }
      }
      rc = 1;
    }
    else if (st == TRICH_HOST_POLL_FALLBACK) {
      slot->req_pending = 0;
      if (slot->req_cancelled) {
        snprintf(res.reason, sizeof(res.reason), "%s", "cancelled");
        snprintf(res.error, sizeof(res.error), "%s", "cancelled");
        res.syntax_status = TRICH_SYNTAX_STATUS_CANCELLED;
        res.syntax_state = TRICH_SYNTAX_STATE_DEGRADED;
        res.syntax_reason = TRICH_SYNTAX_REASON_CANCELLED;
      }
      host_ts_store_fallback(slot, &res);
      if (i == ts->active_slot) {
        h->redraw_needed = 1;
        h->redraw_partial_ok = 0;
      }
      rc = 1;
    }
    else {
      slot->req_pending = 0;
    }
    trich_host_result_free(&res);
  }
  return rc;
}


int host_ts_is_pending(const Host *h) {
  const HostTs *ts = &h->ts;
  int i;

  if (!ts->enabled)
    return 0;
  for (i = 0; i < HOST_TS_SLOTS; i++) {
    const HostTsSlot *slot = &ts->slots[i];

    if (slot->used && slot->bridge && slot->have_req && slot->req_pending)
      return 1;
  }
  return 0;
}


int host_ts_cancel(Host *h) {
  HostTsSlot *slot = host_ts_active_slot(h);
  int rc;
  int was_pending;

  if (!slot || !slot->bridge) {
    printf("info host_syntax_cancel ok=0 engine=tree-sitter "
           "reason=engine_unavailable\n");
    fflush(stdout);
    return 0;
  }
  was_pending = slot->req_pending ? 1 : 0;
  rc = trich_host_cancel(slot->bridge);
  if (slot->have_req)
    slot->req_cancelled = 1;
  printf("info host_syntax_cancel ok=%d doc=%.*s revision=%llu "
         "window=%u:%u pending=%d\n",
         rc == 0 ? 1 : 0, TRICH_HOST_DOC_KEY_MAX - 1,
         slot->have_req ? slot->req_doc_key : "",
         (unsigned long long)(slot->have_req ? slot->req_revision : 0),
         slot->have_req ? slot->req_start : 0,
         slot->have_req ? slot->req_end : 0, was_pending);
  fflush(stdout);
  if (was_pending) {
    host_ts_poll_async(h);
  }
  else if (slot->have_req) {
    trich_host_result fake;

    if (slot->cache_valid)
      host_ts_slot_cache_clear(slot);
    host_ts_slot_fallback_clear(slot);
    host_ts_cancel_fake_result(slot, &fake, slot->req_doc_key,
                               slot->req_revision, slot->req_start,
                               slot->req_end, slot->req_full_doc,
                               slot->req_lang);
    host_ts_store_fallback(slot, &fake);
  }
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 0;
}


int host_ts_take_line(Host *h, int line_index, const char *line,
                             size_t len, const SyntaxSpan **out_spans,
                             int *out_n) {
  HostTs *ts = &h->ts;
  HostTsSlot *slot;
  HostSyntax *st = &h->syntax;
  int status;
  int n;
  uint32_t rel;
  uint32_t a;
  uint32_t b;

  *out_spans = NULL;
  *out_n = 0;
  slot = host_ts_active_slot(h);
  {
    int stale_ok = ts->pass_pending && slot && slot->cache_valid &&
                   ts->pass_doc_key[0] &&
                   strcmp(slot->cache_doc_key, ts->pass_doc_key) == 0 &&
                   slot->cache_lang ==
                       host_ts_bridge_lang(ts->pass_lex_lang);

    if ((!ts->pass_ready && !stale_ok) || !ts->pass_want_valid || !slot ||
        !slot->cache_valid || !slot->cache_line_off)
      return 0;
  }
  if (line_index < (int)slot->cache_start ||
      line_index >= (int)slot->cache_end)
    return 0;
  status = syntax_check_line(line, len);
  if (status != SYN_LINE_OK) {
    syntax_pass_note_lang(st, ts->pass_lex_lang);
    st->pass_lines++;
    syntax_pass_note_state(st, status == SYN_LINE_BUDGET ? SYN_PASS_BUDGET
                                                         : SYN_PASS_INVALID);
    ts->pass_rejected = 1;
    return 0;
  }
  rel = (uint32_t)(line_index - (int)slot->cache_start);
  a = slot->cache_line_off[rel];
  b = slot->cache_line_off[rel + 1];
  n = (int)(b - a);
  if (n > HOST_SYNTAX_MAX_SPANS) {
    syntax_pass_note_lang(st, ts->pass_lex_lang);
    st->pass_lines++;
    syntax_pass_note_state(st, SYN_PASS_OVERFLOW);
    ts->pass_rejected = 1;
    return 0;
  }
  syntax_pass_note_lang(st, ts->pass_lex_lang);
  st->pass_lines++;
  ts->pass_lines++;
  ts->pass_used = 1;
  ts->pass_rendered_spans += n;
  if (n > 0) {
    *out_spans = &slot->cache_spans[a];
    *out_n = n;
  }
  return 1;
}


static void host_syntax_pass_begin(Host *h) {
  HostSyntax *st = &h->syntax;

  st->pass_active = 1;
  st->pass_scan_ms = 0.0;
  st->pass_lines = 0;
  st->pass_scanned = 0;
  st->pass_hits = 0;
  st->pass_misses = 0;
  st->pass_dirty = 0;
  st->pass_spans = 0;
  st->pass_bytes = 0;
  st->pass_state = SYN_PASS_OK;
  st->pass_lang = -1;
}


static const char *syntax_cache_label(HostSyntax *st) {
  if (st->pass_state == SYN_PASS_DISABLED)
    return "none";
  if (st->pass_hits == 0 && st->pass_misses == 0)
    return "none";
  if (st->pass_hits > 0 && st->pass_misses == 0)
    return "hit";
  if (st->pass_hits == 0 && st->pass_misses > 0)
    return "miss";
  return "partial";
}


static int host_syntax_lexical_lang(int lex_lang) {
  return lex_lang >= SYN_LANG_GO && lex_lang <= SYN_LANG_CSS;
}


static void host_syntax_view(const Host *h, HostSyntaxView *v) {
  const HostSyntax *st = &h->syntax;
  const HostTs *ts = &h->ts;
  const HostTsSlot *slot = ts->active_slot >= 0 &&
                           ts->active_slot < HOST_TS_SLOTS
                               ? &ts->slots[ts->active_slot] : NULL;
  int lex_degraded = st->pass_state != SYN_PASS_OK;
  int ts_used = ts->pass_want_valid && slot && ts->pass_ready &&
                slot->cache_valid && ts->pass_used && !lex_degraded;
  int cur_lang = st->pass_lang < 0 ? SYN_LANG_PLAIN : st->pass_lang;

  memset(v, 0, sizeof(*v));
  v->lang = syntax_lang_name(cur_lang);
  v->cache = syntax_cache_label((HostSyntax *)st);
  v->state = syntax_pass_state_name(st->pass_state);
  v->spans = st->pass_spans;
  v->ms = st->pass_scan_ms;
  v->lines = st->pass_lines;
  v->scanned = st->pass_scanned;
  v->hits = st->pass_hits;
  v->misses = st->pass_misses;
  v->dirty = st->pass_dirty;
  v->engine = "lexical";
  v->parser = "lexical";
  v->legacy_engine = "fallback";
  v->status = "fallback";
  if (h->opt.no_syntax) {
    v->engine = "plain";
    v->parser = "plain";
    snprintf(v->reason, sizeof(v->reason), "disabled");
  }
  else if (h->opt.lexical_syntax) {
    if (host_syntax_lexical_lang(cur_lang)) {
      v->engine = "lexical";
      v->parser = "lexical";
      snprintf(v->reason, sizeof(v->reason), "lexical_baseline");
    }
    else {
      v->engine = "plain";
      v->parser = "plain";
      snprintf(v->reason, sizeof(v->reason), "%s",
               cur_lang == SYN_LANG_PLAIN ? "unsupported_language"
                                          : "lexical_baseline");
    }
  }
  else if (cur_lang == SYN_LANG_PLAIN) {
    v->engine = "plain";
    v->parser = "plain";
    snprintf(v->reason, sizeof(v->reason), "unsupported_language");
  }
  else {
    v->engine = "lexical";
    v->parser = "lexical";
    snprintf(v->reason, sizeof(v->reason), "lexical_fallback");
  }
  v->fallback = 1;
  if (ts->pass_want_valid) {
    v->revision = ts->pass_revision;
    v->start = ts->pass_start;
    v->end = ts->pass_end;
    v->full_doc = ts->pass_full_doc;
  }
  if (ts_used) {
    v->lang = syntax_lang_name(ts->pass_lex_lang < 0 ? SYN_LANG_PLAIN
                                                     : ts->pass_lex_lang);
    if (ts->pass_dirty)
      v->cache = "partial";
    else if (ts->pass_cache_hit)
      v->cache = "hit";
    else
      v->cache = "miss";
    if (strcmp(v->cache, "hit") == 0) {
      v->hits = 1;
      v->misses = 0;
      v->scanned = 0;
      v->dirty = 0;
    }
    else if (strcmp(v->cache, "miss") == 0) {
      v->hits = 0;
      v->misses = 1;
      v->scanned = v->lines;
      v->dirty = 0;
    }
    else {
      v->hits = 1;
      v->misses = 1;
      v->scanned = v->lines;
      v->dirty = ts->pass_dirty ? 1 : 0;
    }
    v->state = "ok";
    v->spans = ts->pass_rendered_spans;
    v->ms = ts->pass_ms;
    v->lines = ts->pass_lines;
    v->engine = "tree-sitter";
    v->parser = "tree-sitter";
    v->legacy_engine = "syntax";
    v->status = "ready";
    snprintf(v->reason, sizeof(v->reason), "%s",
             ts->pass_reason[0] ? ts->pass_reason : "ok");
    v->fallback = 0;
    v->root_error = slot->cache_root_has_error;
    v->cache_hit = slot->cache_cache_hit;
  }
  else if (ts->pass_pending) {
    const char *ll = ts->pass_lex_lang >= 0
                         ? syntax_lang_name(ts->pass_lex_lang) : NULL;

    if (ll && strcmp(v->lang, "plain") == 0)
      v->lang = ll;
    v->engine = "tree-sitter";
    v->parser = "tree-sitter";
    v->legacy_engine = "syntax";
    v->status = "pending";
    snprintf(v->reason, sizeof(v->reason), "pending");
    v->fallback = 1;
  }
  else if (ts->pass_want_valid && (ts->pass_fallback || ts->pass_rejected)) {
    int lex_lang = ts->pass_lex_lang >= 0 ? ts->pass_lex_lang : cur_lang;

    v->lang = syntax_lang_name(lex_lang);
    if (host_syntax_lexical_lang(lex_lang)) {
      v->engine = "lexical";
      v->parser = "lexical";
    }
    else {
      v->engine = "plain";
      v->parser = "plain";
    }
    v->legacy_engine = "fallback";
    v->status = "fallback";
    snprintf(v->reason, sizeof(v->reason), "%s",
             ts->pass_rejected ? "line_precheck"
                               : (ts->pass_reason[0] ? ts->pass_reason
                                                     : "fallback"));
    v->fallback = 1;
    v->ms = ts->pass_ms > 0.0 ? ts->pass_ms : v->ms;
  }
  else if (h->opt.lexical_syntax || ts->bridge_failed) {
    if (host_syntax_lexical_lang(cur_lang)) {
      v->engine = "lexical";
      v->parser = "lexical";
      snprintf(v->reason, sizeof(v->reason), "%s",
               ts->bridge_failed ? "bridge_init_failed" : "lexical_baseline");
    }
    else {
      v->engine = "plain";
      v->parser = "plain";
      snprintf(v->reason, sizeof(v->reason), "%s",
               cur_lang == SYN_LANG_PLAIN ? "unsupported_language"
                                          : "lexical_baseline");
    }
    v->legacy_engine = "fallback";
    v->status = "fallback";
    v->fallback = 1;
  }
  if (h->opt.no_syntax) {
    v->engine = "plain";
    v->parser = "plain";
    v->legacy_engine = "fallback";
    v->status = "fallback";
    snprintf(v->reason, sizeof(v->reason), "disabled");
    v->fallback = 1;
  }
}


static void host_syntax_pass_end(Host *h) {
  HostSyntax *st = &h->syntax;
  HostTs *ts = &h->ts;
  HostSyntaxView v;
  HostTsSlot *slot = host_ts_active_slot(h);
  trich_host_status bs;
  char key[768];
  unsigned long long stale_dropped = 0;
  unsigned long long coalesced = 0;
  unsigned long long cancels = 0;

  if (!st->pass_active)
    return;
  st->pass_active = 0;
  host_syntax_view(h, &v);
  memset(&bs, 0, sizeof(bs));
  if (slot && slot->bridge)
    trich_host_get_status(slot->bridge, &bs);
  stale_dropped = (unsigned long long)bs.stale_dropped_count;
  coalesced = (unsigned long long)bs.coalesced;
  cancels = (unsigned long long)bs.cancels;
  snprintf(key, sizeof(key),
           "%s|%s|%s|%s|%s|%s|%d|%d|%d|%d|%d|%d|%s|%d|%llu|%u:%u|%d|%d|%d|%d",
           v.lang, v.cache, v.state, v.engine, v.status, v.reason, v.lines,
           v.spans, v.hits, v.misses, v.scanned, v.dirty, host_theme_name(h),
           h->opt.no_syntax, (unsigned long long)v.revision, v.start, v.end,
           v.full_doc, v.fallback, v.root_error, v.cache_hit);
  if (st->have_last_log && strcmp(st->last_log_key, key) == 0)
    return;
  snprintf(st->last_log_key, sizeof(st->last_log_key), "%s", key);
  st->have_last_log = 1;
  printf("info host_syntax lang=%s cache=%s spans=%d ms=%.3f state=%s "
         "lines=%d scanned=%d hits=%d misses=%d dirty=%d theme=%s "
         "engine=%s parser=%s legacy_engine=%s status=%s reason=%s "
         "revision=%llu window=%u:%u full_doc=%d fallback=%d ts_ms=%.3f "
         "parse_ms=%.3f root_error=%d cache_hit=%d pending=%d "
         "stale_dropped=%llu coalesced=%llu cancels=%llu slot=%d slots=%d\n",
         v.lang, v.cache, v.spans, v.ms, v.state, v.lines, v.scanned,
         v.hits, v.misses, v.dirty, host_theme_name(h), v.engine, v.parser,
         v.legacy_engine, v.status, v.reason, (unsigned long long)v.revision,
         v.start, v.end, v.full_doc, v.fallback, v.ms, v.ms, v.root_error,
         v.cache_hit, slot && slot->req_pending ? 1 : 0, stale_dropped,
         coalesced, cancels, ts->active_slot, HOST_TS_SLOTS);
  fflush(stdout);
}


void host_syntax_status_log(Host *h) {
  HostSyntax *st = &h->syntax;
  HostTs *ts = &h->ts;
  HostSyntaxView v;
  HostTsSlot *slot = host_ts_active_slot(h);
  trich_host_status bs;
  int active_docs = 0;
  int i;

  host_syntax_view(h, &v);
  memset(&bs, 0, sizeof(bs));
  if (slot && slot->bridge)
    trich_host_get_status(slot->bridge, &bs);
  for (i = 0; i < HOST_TS_SLOTS; i++)
    if (ts->slots[i].used)
      active_docs++;
  printf("info host_syntax_status enabled=%d flag=%s lang=%s state=%s "
         "cache=%s spans=%d lines=%d scanned=%d hits=%d misses=%d dirty=%d "
         "scans=%llu dirty_total=%llu theme=%s engine=%s parser=%s "
         "legacy_engine=%s status=%s reason=%s revision=%llu window=%u:%u "
         "full_doc=%d fallback=%d ts_spans=%d ts_ms=%.3f parse_ms=%.3f "
         "cache_hit=%d root_error=%d bridge_state=%s bridge_parser_state=%s "
         "requests=%llu completions=%llu stale_dropped=%llu coalesced=%llu "
         "cache_hits=%llu cancels=%llu pending=%d doc=%.*s slots=%d "
         "active_docs=%d slot_creates=%llu slot_evictions=%llu active_slot=%d\n",
         h->opt.no_syntax ? 0 : 1,
         h->opt.no_syntax ? "no-syntax"
                          : (h->opt.lexical_syntax ? "lexical-syntax"
                                                   : "default"),
         v.lang, v.state, v.cache, v.spans, v.lines, v.scanned, v.hits,
         v.misses, v.dirty, st->total_scans, st->total_dirty,
         host_theme_name(h), v.engine, v.parser, v.legacy_engine, v.status,
         v.reason, (unsigned long long)v.revision, v.start, v.end,
         v.full_doc, v.fallback, v.spans, v.ms, v.ms, v.cache_hit,
         v.root_error, bs.state[0] ? bs.state : "none",
         bs.parser_state[0] ? bs.parser_state : "none",
         (unsigned long long)bs.requests,
         (unsigned long long)bs.completions,
         (unsigned long long)bs.stale_dropped_count,
         (unsigned long long)bs.coalesced,
         (unsigned long long)bs.cache_hits,
         (unsigned long long)bs.cancels,
         slot && slot->req_pending ? 1 : 0, TRICH_HOST_DOC_KEY_MAX - 1,
         slot ? slot->req_doc_key : "", HOST_TS_SLOTS, active_docs,
         ts->slot_creates, ts->slot_evictions, ts->active_slot);
  fflush(stdout);
}


int count_lines(const char *text, size_t len) {
  size_t i;
  int lines = 1;

  for (i = 0; i < len; i++)
    if (text[i] == '\n')
      lines++;
  return lines;
}


/* Return absolute line index and display column for the core point. */
void core_cursor_line_col(const Host *h, int *out_line, int *out_col) {
  const char *text;
  size_t len;
  size_t point;
  size_t p;
  size_t line_start = 0;
  int line = 0;

  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    *out_col = host_service_cursor_display_col(
        (Host *)h, v, service_active_entry(v), out_line, NULL, NULL);
    return;
  }
  text = slice_current_text(h->core);
  len = strlen(text);
  point = slice_point(h->core);
  if (slice_current_index(h->core) < 0) {
    *out_line = 0;
    *out_col = 0;
    return;
  }
  if (point > len)
    point = len;
  for (p = 0; p < point; p++) {
    if (text[p] == '\n') {
      line++;
      line_start = p + 1;
    }
  }
  *out_line = line;
  *out_col = line_display_cols(text + line_start, point - line_start);
}


int host_pane_content_cols(const ServicePane *p) {
  int cols = p ? (p->viewport_cols > 0 ? p->viewport_cols : p->cols) : 0;

  return cols > 0 ? cols : 1;
}


/* Trich/CodeMirror line-number gutter: the number slot is right-aligned to the
 * file line count's digit width (with the CSS 20px min-width giving at least
 * two digit slots), followed by one column of padding before the text content.
 * Blank source lines render an empty number cell (formatLineNumber). */
static int host_digits_for_lines(int line_count) {
  int digits = 1;

  if (line_count < 1)
    line_count = 1;
  while (line_count >= 10) {
    line_count /= 10;
    digits++;
  }
  return digits;
}


int host_gutter_number_width(int line_count) {
  int width = host_digits_for_lines(line_count);

  return width < 2 ? 2 : width;
}


static int host_gutter_cols_for_line_count(int line_count) {
  return host_gutter_number_width(line_count) + 1;
}


int host_entry_line_count_for_gutter(Host *h,
                                            const ServiceViewEntry *ae) {
  int lines = 0;

  if (!ae)
    return 1;
  lines = service_entry_line_count(ae);
  if (lines <= 0 && ae->has_buffer_text && ae->text)
    lines = count_lines(ae->text, strlen(ae->text));
  if (lines <= 0 && ae->lines && ae->n_lines > 0)
    lines = ae->n_lines;
  if (lines <= 0 && h && h->svc && h->windowed_on && ae->has_window)
    lines = ae->n_lines;
  return lines > 0 ? lines : 1;
}


int host_entry_gutter_cols(const Host *h,
                                  const ServiceViewEntry *ae) {
  if (!ae || !host_entry_is_text_editable(ae))
    return 0;
  return host_gutter_cols_for_line_count(
      host_entry_line_count_for_gutter((Host *)h, ae));
}


int host_pane_content_cols_for(const Host *h, const ServicePane *p,
                                      const ServiceViewEntry *ae) {
  int cols = host_pane_content_cols(p);
  int gutter_cols = host_entry_gutter_cols(h, ae);

  if (gutter_cols > 0)
    cols -= gutter_cols;
  return cols > 0 ? cols : 1;
}


int host_service_local_gutter_cols(const Host *h,
                                          const ServiceView *v) {
  const ServiceViewEntry *ae;

  if (!v || !v->has_buffer)
    return 0;
  ae = service_active_entry(v);
  if (ae)
    return host_entry_gutter_cols(h, ae);
  if (v->has_buffer_text && v->buffer_text)
    return host_gutter_cols_for_line_count(
        count_lines(v->buffer_text, strlen(v->buffer_text)));
  if (v->visible_lines && v->n_visible > 0)
    return host_gutter_cols_for_line_count(v->n_visible);
  return host_gutter_cols_for_line_count(1);
}


int host_service_local_content_cols(const Host *h,
                                           const ServiceView *v) {
  int cols = h && h->vis_cols > 0 ? h->vis_cols : 1;
  int gutter_cols = host_service_local_gutter_cols(h, v);

  if (gutter_cols > 0)
    cols -= gutter_cols;
  return cols > 0 ? cols : 1;
}


int host_core_line_count(const Host *h) {
  const char *text;

  if (!h || !h->core || slice_current_index(h->core) < 0)
    return 1;
  text = slice_current_text(h->core);
  return count_lines(text ? text : "", text ? strlen(text) : 0);
}


int host_core_gutter_cols(const Host *h) {
  if (!h || !h->core || slice_current_index(h->core) < 0)
    return 0;
  return host_gutter_cols_for_line_count(host_core_line_count(h));
}


int host_core_content_cols(const Host *h) {
  int cols = h && h->vis_cols > 0 ? h->vis_cols : 1;
  int gutter_cols = host_core_gutter_cols(h);

  if (gutter_cols > 0)
    cols -= gutter_cols;
  return cols > 0 ? cols : 1;
}


int host_gutter_text_x0(const Host *h, int x0, int gutter_cols) {
  int s = h && h->scale > 0 ? h->scale : 1;

  if (gutter_cols <= 0 || !h || h->cell_w <= 0.0)
    return x0;
  return x0 + (int)llround((double)gutter_cols * h->cell_w) + 2 * s;
}


static void host_gutter_hex(HostColor c, char *out, size_t cap) {
  snprintf(out, cap, "#%02x%02x%02x", c.r, c.g, c.b);
}


void host_log_gutter(const Host *h, const char *surface,
                            const char *pane, const char *view, int lines,
                            int number_width, int gutter_cols, int x0,
                            int gutter_right, int text_x0, int top,
                            int first_line, int scroll_x, int active_line,
                            int focused) {
  const HostPalette *pal = host_palette(h);
  char bg[16], fg[16], border[16], abg[16], afg[16];

  if (h && (h->opt.quiet_log || h->opt.dev_log))
    return;
  host_gutter_hex(pal->gutter_bg, bg, sizeof(bg));
  host_gutter_hex(pal->gutter_fg, fg, sizeof(fg));
  host_gutter_hex(pal->gutter_border, border, sizeof(border));
  host_gutter_hex(pal->gutter_active_bg, abg, sizeof(abg));
  host_gutter_hex(pal->gutter_active_fg, afg, sizeof(afg));
  printf("info gutter surface=%s pane=%s view=%s lines=%d number_width=%d "
         "gutter_cols=%d x0=%d gutter_right=%d text_x0=%d top=%d "
         "first_line=%d scroll_x=%d active_line=%d focused=%d "
         "blank_lines=empty bg=%s fg=%s border=%s active_bg=%s active_fg=%s\n",
         surface ? surface : "", pane && pane[0] ? pane : "-",
         view ? view : "", lines, number_width, gutter_cols, x0,
         gutter_right, text_x0, top, first_line, scroll_x, active_line,
         focused, bg, fg, border, abg, afg);
}


int host_gutter_line_blank(const char *line, size_t len) {
  if (!line || len == 0)
    return 1;
  if (len == 1 && line[0] == '\r')
    return 1;
  return 0;
}


/* Bred gutter box ends with the last rendered content line instead of filling
 * the remaining viewport height. */
int host_gutter_content_rows(int total_lines, int first_line,
                             int content_rows) {
  int rows;

  if (content_rows <= 0 || total_lines <= 0)
    return 0;
  if (first_line < 0)
    first_line = 0;
  rows = total_lines - first_line;
  if (rows <= 0)
    return 0;
  if (rows > content_rows)
    rows = content_rows;
  return rows;
}


void host_draw_gutter_number(Host *h, ShmBuffer *b, int x0,
                                    int gutter_right, int number_width,
                                    int line_no, int row_y, int clip_y0,
                                    int clip_y1, HostColor color) {
  char num[32];
  int ndig;
  double pen_x;
  int s = h->scale > 0 ? h->scale : 1;

  if (line_no <= 0 || h->cell_w <= 0.0)
    return;
  snprintf(num, sizeof(num), "%d", line_no);
  ndig = (int)strlen(num);
  if (ndig > number_width)
    ndig = number_width;
  pen_x = (double)x0 + (double)(number_width - ndig) * h->cell_w;
  draw_text_run(h, b, num, (size_t)ndig, pen_x,
                (double)row_y + (double)h->ascent_px, x0, clip_y0,
                gutter_right > x0 + s ? gutter_right - s : gutter_right,
                clip_y1, color, 1);
}


/* Deterministic horizontal clamp: allow viewing through the last display cell
 * of the longest visible line (or the cursor line), plus one cell when the
 * cursor may sit at end-of-line. */
int host_pane_max_scroll_x_metrics(Host *h, const ServiceView *v,
                                          const ServicePane *p,
                                          const ServiceViewEntry *ae,
                                          int *out_maxw) {
  int rows;
  int cols;
  int maxw = 0;
  int r;

  if (!h || !p || !ae)
    return 0;
  rows = host_pane_content_rows(h, p);
  cols = host_pane_content_cols_for(h, p, ae);
  if (host_entry_is_processes(ae)) {
    maxw = host_processes_content_cols(h, ae);
  }
  else {
    for (r = 0; r < rows; r++) {
      int li = p->first_line + r;
      const char *line = host_entry_line_for_render(h, ae, li);
      int w;

      if (!line)
        continue;
      w = line_display_cols(line, strlen(line));
      if (w > maxw)
        maxw = w;
    }
    if (host_entry_is_text_editable(ae) && ae->point_line >= 0) {
      const char *pl = host_entry_line_for_render(h, ae, ae->point_line);
      int w = pl ? line_display_cols(pl, strlen(pl)) : 0;
      int disp_col = host_service_cursor_display_col(h, v, ae, NULL, NULL,
                                                     NULL);

      if (disp_col > w)
        w = disp_col;
      if (w > maxw)
        maxw = w;
    }
  }
  if (out_maxw)
    *out_maxw = maxw;
  {
    int max_x = maxw < cols ? 0 : maxw - cols + 1;

    if (ae->surface && strcmp(ae->surface, "dir") == 0) {
      HostDirHeaderGeom hg;

      if (host_dir_header_geom(ae, cols, &hg) &&
          hg.path_end - hg.path_limit > max_x)
        max_x = hg.path_end - hg.path_limit;
    }
    return max_x;
  }
}


int host_pane_max_scroll_x(Host *h, const ServiceView *v,
                                  const ServicePane *p,
                                  const ServiceViewEntry *ae) {
  return host_pane_max_scroll_x_metrics(h, v, p, ae, NULL);
}


int host_pane_scroll_x_clamped(Host *h, const ServiceView *v,
                                      const ServicePane *p,
                                      const ServiceViewEntry *ae) {
  int sx = p && p->scroll_x > 0 ? p->scroll_x : 0;
  int max_x = host_pane_max_scroll_x(h, v, p, ae);

  if (sx > max_x)
    sx = max_x;
  return sx;
}


int host_service_local_max_scroll_x_metrics(Host *h,
                                                   const ServiceView *v,
                                                   int *out_maxw) {
  int cols = host_service_local_content_cols(h, v);
  int maxw = 0;
  int r;

  if (!v)
    return 0;
  if (v->has_buffer && v->visible_lines) {
    for (r = 0; r < v->n_visible; r++) {
      const char *line = v->visible_lines[r] ? v->visible_lines[r] : "";
      int w = line_display_cols(line, strlen(line));

      if (w > maxw)
        maxw = w;
    }
  }
  if (v->has_buffer) {
    int disp_col = host_service_cursor_display_col(
        h, v, service_active_entry(v), NULL, NULL, NULL);

    if (disp_col > maxw)
      maxw = disp_col;
  }
  if (out_maxw)
    *out_maxw = maxw;
  if (maxw < cols)
    return 0;
  return maxw - cols + 1;
}


int host_service_local_max_scroll_x(Host *h, const ServiceView *v) {
  return host_service_local_max_scroll_x_metrics(h, v, NULL);
}


int host_core_max_scroll_x_metrics(Host *h, int *out_maxw) {
  const char *text;
  size_t len;
  int lines;
  int maxw = 0;
  int cols;
  int r;
  int line;
  int pcol;
  size_t start;
  size_t end;

  if (!h || !h->core || slice_current_index(h->core) < 0)
    return 0;
  text = slice_current_text(h->core);
  len = text ? strlen(text) : 0;
  lines = count_lines(text ? text : "", len);
  for (r = 0; r < h->vis_rows; r++) {
    int li = h->scroll_top + r;
    int w;

    if (li < 0 || li >= lines)
      continue;
    line_bounds(text ? text : "", len, li, &start, &end);
    w = line_display_cols((text ? text : "") + start, end - start);
    if (w > maxw)
      maxw = w;
  }
  core_cursor_line_col(h, &line, &pcol);
  if (line >= 0 && line < lines) {
    int w;

    line_bounds(text ? text : "", len, line, &start, &end);
    w = line_display_cols((text ? text : "") + start, end - start);
    if (pcol > w)
      w = pcol;
    if (w > maxw)
      maxw = w;
  }
  if (out_maxw)
    *out_maxw = maxw;
  cols = host_core_content_cols(h);
  if (maxw < cols)
    return 0;
  return maxw - cols + 1;
}


int host_core_max_scroll_x(Host *h) {
  return host_core_max_scroll_x_metrics(h, NULL);
}


void update_scroll(Host *h) {
  int line;
  int col;
  int lines;
  int max_scroll;
  int max_x;
  int cols;

  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = service_active_pane(v);

    if (p) {
      const ServiceViewEntry *ae = p->view
          ? service_view_find_entry(v, p->view) : NULL;

      h->scroll_top = p->first_line;
      h->scroll_left = host_pane_scroll_x_clamped(h, v, p, ae);
      return;
    }
    line = v->point_line;
    {
      int local_rows = host_local_content_rows(h);

      if (line < h->scroll_top)
        h->scroll_top = line;
      if (local_rows > 0 && line >= h->scroll_top + local_rows)
        h->scroll_top = line - local_rows + 1;
      if (h->scroll_top < 0)
        h->scroll_top = 0;
      if (h->windowed_on) {
        const ServiceViewEntry *ae = service_active_entry(v);

        lines = ae ? service_entry_line_count(ae) : 1;
      }
      else
        lines = v->has_buffer && v->buffer_text
                    ? count_lines(v->buffer_text, strlen(v->buffer_text)) : 1;
      max_scroll = lines > local_rows ? lines - local_rows : 0;
    }
    if (h->scroll_top > max_scroll)
      h->scroll_top = max_scroll;
    max_x = host_service_local_max_scroll_x(h, v);
    cols = host_service_local_content_cols(h, v);
    col = host_service_cursor_display_col(h, v, service_active_entry(v), NULL,
                                          NULL, NULL);
    if (h->scroll_left < 0)
      h->scroll_left = 0;
    if (v->has_buffer) {
      if (col < h->scroll_left)
        h->scroll_left = col;
      else if (col >= h->scroll_left + cols)
        h->scroll_left = col - cols + 1;
    }
    if (h->scroll_left < 0)
      h->scroll_left = 0;
    if (h->scroll_left > max_x)
      h->scroll_left = max_x;
    return;
  }
  if (!h->core)
    return;
  core_cursor_line_col(h, &line, &col);
  if (line < h->scroll_top)
    h->scroll_top = line;
  if (h->vis_rows > 0 && line >= h->scroll_top + h->vis_rows)
    h->scroll_top = line - h->vis_rows + 1;
  if (h->scroll_top < 0)
    h->scroll_top = 0;
  if (slice_current_index(h->core) >= 0)
    lines = count_lines(slice_current_text(h->core),
                        strlen(slice_current_text(h->core)));
  else
    lines = 1;
  max_scroll = lines > h->vis_rows ? lines - h->vis_rows : 0;
  if (h->scroll_top > max_scroll)
    h->scroll_top = max_scroll;
  max_x = host_core_max_scroll_x(h);
  cols = host_core_content_cols(h);
  if (h->scroll_left < 0)
    h->scroll_left = 0;
  if (col < h->scroll_left)
    h->scroll_left = col;
  else if (col >= h->scroll_left + cols)
    h->scroll_left = col - cols + 1;
  if (h->scroll_left < 0)
    h->scroll_left = 0;
  if (h->scroll_left > max_x)
    h->scroll_left = max_x;
}


int host_scroll_service_pane(Host *h, const ServicePane *p, int delta) {
  const ServiceView *v;
  const ServiceViewEntry *sae;
  char fields[256];

  if (!h || !delta)
    return 0;
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (!v || v->n_panes <= 0)
    return 0;
  if (!p || !p->id || !p->id[0])
    return 0;
  sae = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (sae && host_entry_is_output(sae) &&
      host_pane_output_footer_rows(h, p) > 0) {
    /* The trailing footer is one extra content line after the output; the
     * service reserves that same row in its clamp. Send an absolute base y
     * alongside dy so the final output line/footer can scroll into view. */
    int lines = service_entry_line_count(sae) + 1;
    int rows = host_pane_content_rows(h, p);
    int max_scroll = lines > rows ? lines - rows : 0;
    int target = p->first_line + delta;
    int base;
    int dy;

    if (max_scroll < 0)
      max_scroll = 0;
    if (target < 0)
      target = 0;
    if (target > max_scroll)
      target = max_scroll;
    base = target - delta;
    if (base < 0)
      base = 0;
    dy = target - base;
    snprintf(fields, sizeof(fields),
             "\"pane\":\"%s\",\"y\":%d,\"dy\":%d", p->id, base, dy);
  }
  else {
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"dy\":%d",
             p->id, delta);
  }
  host_send_window_request(h, "view-scroll", fields);
  return 1;
}


static int host_scroll_by_impl(Host *h, int delta, int allow_async) {
  int lines;
  int max_scroll;
  int before;

  if (!h || delta == 0)
    return 0;
  if (h->host_prompt_active &&
      (strcmp(h->host_prompt_kind, "execute") == 0 ||
       strcmp(h->host_prompt_kind, "describe-command") == 0))
    return host_execute_scroll_by(h, delta, "scroll");
  if (host_special_on_active_pane(h)) {
    if (host_describe_active(h))
      return host_describe_scroll_by(h, delta, "scroll");
    if (host_about_active(h))
      return host_about_scroll_by(h, delta, "scroll");
    if (host_test_buf_active(h))
      return host_test_buf_scroll_by(h, delta, "scroll");
    if (host_describe_command_active(h))
      return host_describe_command_scroll_by(h, delta, "scroll");
    if (host_describe_bindings_active(h))
      return host_describe_bindings_scroll_by(h, delta, "scroll");
    if (host_buffers_active(h))
      return host_buffers_scroll_by(h, delta, "scroll");
    if (host_messages_active(h))
      return host_messages_scroll_by(h, delta, "scroll");
    if (host_attention_active(h))
      return host_attention_scroll_by(h, delta, "scroll");
    if (host_man_active(h)) {
      int before = h->man.scroll_top;

      host_man_scroll_to(h, h->man.scroll_top + delta,
                         delta >= 0 ? "line-down" : "line-up", delta,
                         "scroll");
      return h->man.scroll_top != before;
    }
    if (host_vc_active(h)) {
      int before = h->vc.scroll_top;

      host_vc_scroll_to(h, h->vc.scroll_top + delta,
                        delta >= 0 ? "line-down" : "line-up", delta,
                        "scroll");
      return h->vc.scroll_top != before;
    }
    if (host_docker_active(h))
      return host_docker_scroll_by(h, delta, "scroll");
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p;

    if (!v)
      return 0;
    p = service_active_pane(v);
    if (v->n_panes > 0) {
      const ServiceViewEntry *sae = p && p->view
          ? service_view_find_entry(v, p->view) : NULL;

      if (!p || !p->id || !p->id[0])
        return 0;
      if (allow_async && host_scroll_async_active(h) &&
          !(sae && host_entry_is_output(sae) &&
            host_pane_output_footer_rows(h, p) > 0)) {
        if (host_scroll_async_enqueue(h, p->id, delta, 0))
          return 1;
      }
      return host_scroll_service_pane(h, p, delta);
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
    before = h->scroll_top;
    h->scroll_top += delta;
    if (h->scroll_top < 0)
      h->scroll_top = 0;
    if (h->scroll_top > max_scroll)
      h->scroll_top = max_scroll;
    h->redraw_needed = 1;
    return h->scroll_top != before;
  }
  if (!h->core)
    return 0;
  if (slice_current_index(h->core) >= 0)
    lines = count_lines(slice_current_text(h->core),
                        strlen(slice_current_text(h->core)));
  else
    lines = 1;
  max_scroll = lines > h->vis_rows ? lines - h->vis_rows : 0;
  before = h->scroll_top;
  h->scroll_top += delta;
  if (h->scroll_top < 0)
    h->scroll_top = 0;
  if (h->scroll_top > max_scroll)
    h->scroll_top = max_scroll;
  h->redraw_needed = 1;
  return h->scroll_top != before;
}


int host_scroll_by(Host *h, int delta) {
  return host_scroll_by_impl(h, delta, 1);
}


int host_scroll_page_key_dir(const char *seq) {
  if (!seq)
    return 0;
  if (strcmp(seq, "A-v") == 0 || strcmp(seq, "Page_Up") == 0 ||
      strcmp(seq, "PageUp") == 0)
    return -1;
  if (strcmp(seq, "C-v") == 0 || strcmp(seq, "Page_Down") == 0 ||
      strcmp(seq, "PageDown") == 0)
    return 1;
  return 0;
}

/* Display/view ("div") buffer loose standard (todo 125): all non-editable
 * display buffers provide q safe bury and the usual line/page/Home/End scroll
 * keys; this helper recognizes the Space/Backspace page aliases alongside
 * C-v/A-v and Page_Down/Page_Up. Editable buffers and prompts keep
 * Space/Backspace as editing keys, so this helper is used only by display
 * surfaces (never by host_scroll_page_key_dir before editable dispatch). */
int host_display_page_key_dir(const char *seq) {
  int dir = host_scroll_page_key_dir(seq);

  if (dir)
    return dir;
  if (!seq)
    return 0;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0)
    return 1;
  if (strcmp(seq, "Backspace") == 0)
    return -1;
  return 0;
}


/* Resolve the focused service editable buffer state used by page navigation
 * and recenter. Returns 0 for non-editor views so they keep viewport-only
 * page scroll. The legacy no-pane fallback uses view.buffer_text/point fields
 * when an older service omits layout entries. */
int host_service_edit_point_state(Host *h, const ServiceView *v,
                                         const ServiceViewEntry **out_ae,
                                         int *out_line, int *out_goal_col,
                                         int *out_offset,
                                         int *out_has_offset, int *out_rows,
                                         int *out_lines,
                                         const char **out_text) {
  const ServiceViewEntry *ae = v ? service_active_entry(v) : NULL;
  const ServicePane *p = v ? service_active_pane(v) : NULL;
  const char *text = NULL;
  int line = 0;
  int col = 0;
  int poff = -1;
  int rows;
  int lines = 0;

  if (!h || !h->svc || !v)
    return 0;
  if (ae) {
    if (!host_entry_is_text_editable(ae))
      return 0;
    rows = (v->n_panes > 0 && p) ? host_pane_content_rows(h, p)
                                 : host_local_content_rows(h);
    lines = service_entry_line_count(ae);
    if (ae->has_buffer_text && ae->text)
      text = ae->text;
  }
  else if (v->n_panes == 0 && v->has_buffer) {
    rows = host_local_content_rows(h);
    if (v->has_buffer_text && v->buffer_text)
      text = v->buffer_text;
  }
  else
    return 0;
  col = host_service_cursor_display_col(h, v, ae, &line, &poff, NULL);
  if (!text && v->has_buffer_text && v->buffer_text &&
      (!ae || v->point_line == ae->point_line))
    text = v->buffer_text;
  if (text) {
    int tlines = count_lines(text, strlen(text));

    if (tlines > 0)
      lines = tlines;
  }
  if (lines < 1)
    lines = 1;
  if (rows < 1)
    rows = 1;
  if (line < 0)
    line = 0;
  if (line >= lines)
    line = lines - 1;
  if (out_ae)
    *out_ae = ae;
  if (out_line)
    *out_line = line;
  if (out_goal_col)
    *out_goal_col = col;
  if (out_offset)
    *out_offset = poff;
  if (out_has_offset)
    *out_has_offset = poff >= 0;
  if (out_rows)
    *out_rows = rows;
  if (out_lines)
    *out_lines = lines;
  if (out_text)
    *out_text = text;
  return 1;
}


static HostPageTarget host_page_target_build(Host *h, int dir) {
  HostPageTarget pt;
  int rows;

  memset(&pt, 0, sizeof(pt));
  rows = h ? host_local_content_rows(h) : 1;
  pt.rows = rows;
  pt.page = rows > 1 ? rows - 1 : 1;
  pt.has_offset = 0;
  pt.target_offset = -1;
  pt.from_offset = -1;
  if (!h)
    return pt;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = NULL;
    const ServicePane *p;
    const char *text = NULL;
    int line = 0;
    int goal = 0;
    int poff = -1;
    int has_poff = 0;
    int erows = 1;
    int lines = 1;
    int target;
    size_t len;
    size_t start;
    size_t end;

    if (!host_service_edit_point_state(h, v, &ae, &line, &goal, &poff,
                                       &has_poff, &erows, &lines, &text))
      return pt;
    if (h->page_goal_valid)
      goal = h->page_goal_col;
    pt.editable = 1;
    pt.is_core = 0;
    pt.rows = erows;
    pt.lines = lines;
    pt.page = erows > 1 ? erows - 1 : 1;
    pt.from_line = line;
    pt.goal_col = goal;
    pt.from_offset = has_poff ? poff : -1;
    pt.target_offset = -1;
    pt.has_offset = 0;
    target = line + (dir > 0 ? pt.page : -pt.page);
    if (target < 0)
      target = 0;
    if (target >= lines)
      target = lines - 1;
    pt.to_line = target;
    if (text) {
      len = strlen(text);
      line_bounds(text, len, target, &start, &end);
      {
        long long off = (long long)start +
                        (long long)offset_for_line_text(text + start,
                                                        end - start, goal);

        if (off >= 0 && off <= 0x7fffffffLL) {
          pt.target_offset = (int)off;
          pt.has_offset = 1;
        }
      }
    }
    else if (target == line && has_poff) {
      pt.target_offset = poff;
      pt.has_offset = 1;
    }
    else {
      const char *lt = ae ? host_entry_line_for_render(h, ae, target) : NULL;
      int lstart = 0;

      if (lt && ae && ae->has_point_offset &&
          host_window_line_start_offset(h, ae, target, &lstart)) {
        long long off = (long long)lstart +
                        (long long)offset_for_line_text(lt, strlen(lt), goal);

        if (off >= 0 && off <= 0x7fffffffLL) {
          pt.target_offset = (int)off;
          pt.has_offset = 1;
        }
      }
      if (!pt.has_offset && ae && ae->id && ae->id[0] &&
          service_client_has_offered(h->svc, "view-point")) {
        int off = -1;
        char err[128];

        if (service_client_view_point(h->svc, ae->id, target, goal, &off,
                                      err, sizeof(err)) == 0 &&
            off >= 0) {
          pt.target_offset = off;
          pt.has_offset = 1;
        }
      }
    }
    p = service_active_pane(v);
    pt.old_first = (v->n_panes > 0 && p) ? p->first_line : h->scroll_top;
    return pt;
  }
  if (!h->core || slice_current_index(h->core) < 0)
    return pt;
  {
    const char *text = slice_current_text(h->core);
    size_t len = text ? strlen(text) : 0;
    int lines = count_lines(text ? text : "", len);
    int line = 0;
    int col = 0;
    int target;
    size_t start;
    size_t end;
    long long off;

    if (lines < 1)
      lines = 1;
    core_cursor_line_col(h, &line, &col);
    if (h->page_goal_valid)
      col = h->page_goal_col;
    pt.editable = 1;
    pt.is_core = 1;
    pt.rows = rows;
    pt.lines = lines;
    pt.page = rows > 1 ? rows - 1 : 1;
    pt.from_line = line;
    pt.goal_col = col;
    pt.from_offset = (int)slice_point(h->core);
    pt.target_offset = pt.from_offset;
    pt.has_offset = 0;
    target = line + (dir > 0 ? pt.page : -pt.page);
    if (target < 0)
      target = 0;
    if (target >= lines)
      target = lines - 1;
    pt.to_line = target;
    line_bounds(text ? text : "", len, target, &start, &end);
    off = (long long)start +
          (long long)offset_for_line_text((text ? text : "") + start,
                                          end - start, col);
    if (off >= 0 && off <= 0x7fffffffLL) {
      pt.target_offset = (int)off;
      pt.has_offset = 1;
    }
    pt.old_first = h->scroll_top;
  }
  return pt;
}


int host_scroll_page_dir(Host *h, int dir, const char *source,
                                const char *seq) {
  HostPageTarget pt;
  int page;
  int moved;
  char kbuf[128];

  if (!h || dir == 0)
    return 0;
  pt = host_page_target_build(h, dir);
  page = pt.editable ? pt.page
                     : (host_local_content_rows(h) > 1
                            ? host_local_content_rows(h) - 1 : 1);
  if (page < 1)
    page = 1;
  h->axis_pending_dy = 0;
  h->axis_accum_y = 0.0;
  moved = host_scroll_by_impl(h, dir > 0 ? page : -page, !pt.editable);
  log_escape_text(seq ? seq : "", kbuf, sizeof(kbuf));
  printf("info host_scroll action=%s source=%s seq=%s page=%d\n",
         dir > 0 ? "down" : "up", source ? source : "key",
         kbuf[0] ? kbuf : "-", page);
  fflush(stdout);
  (void)moved;
  if (pt.editable) {
    int apply_ok = 1;
    int response_ok = 1;
    int point_moved = 0;
    int new_first;
    const char *code = "";

    if (pt.has_offset) {
      char offsetbuf[32];

      h->page_goal_col = pt.goal_col;
      h->page_goal_valid = 1;
      snprintf(offsetbuf, sizeof(offsetbuf), "%d", pt.target_offset);
      h->in_page_set_point = 1;
      apply_ok = host_apply_command(h, "set-point", offsetbuf);
      h->in_page_set_point = 0;
      if (h->svc) {
        response_ok = service_client_last_ok(h->svc);
        code = service_client_last_code(h->svc);
      }
      else
        response_ok = apply_ok;
      point_moved = pt.target_offset != pt.from_offset;
    }
    if (h->svc) {
      const ServiceView *nv = service_client_view(h->svc);
      const ServicePane *np = service_active_pane(nv);

      new_first = (nv->n_panes > 0 && np) ? np->first_line : h->scroll_top;
    }
    else
      new_first = h->scroll_top;
    printf("info host_page action=%s source=%s seq=%s page=%d surface=%s "
           "from_line=%d to_line=%d goal_col=%d point_offset=%d moved=%d "
           "old_first=%d first=%d response_ok=%d%s%s%s\n",
           dir > 0 ? "down" : "up", source ? source : "key",
           kbuf[0] ? kbuf : "-", page, pt.is_core ? "core" : "editable",
           pt.from_line, pt.to_line, pt.goal_col,
           pt.has_offset ? pt.target_offset : -1, point_moved,
           pt.old_first, new_first, response_ok,
           pt.has_offset ? "" : " reason=point_unavailable",
           response_ok ? "" : " code=", response_ok ? "" : (code ? code : ""));
    fflush(stdout);
  }
  return 1;
}


HostCmdResult host_recenter_action(Host *h, const char *source,
                                          const char *seq) {
  char kbuf[128];

  log_escape_text(seq ? seq : "", kbuf, sizeof(kbuf));
  if (!h)
    return HOST_CMD_NOOP;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = service_active_pane(v);
    const ServiceViewEntry *ae = NULL;
    const char *text = NULL;
    int line = 0;
    int goal = 0;
    int poff = -1;
    int has_poff = 0;
    int rows = 1;
    int lines = 1;
    int old_first;
    int max_scroll;
    int target;
    int moved;
    int new_first;
    int response_ok = 1;
    HostCmdResult result = HOST_CMD_OK;

    if (!host_service_edit_point_state(h, v, &ae, &line, &goal, &poff,
                                       &has_poff, &rows, &lines, &text)) {
      const char *mode = host_command_mode_name(h);
      int pane_first = (v->n_panes > 0 && p) ? p->first_line : h->scroll_top;
      int pane_rows = (v->n_panes > 0 && p)
                          ? host_pane_content_rows(h, p)
                          : host_local_content_rows(h);

      printf("info host_recenter source=%s seq=%s mode=%s editable=0 line=-1 "
             "rows=%d old_first=%d first=%d moved=0 result=noop "
             "reason=not_editable\n",
             source ? source : "key", kbuf[0] ? kbuf : "-", mode, pane_rows,
             pane_first, pane_first);
      fflush(stdout);
      return HOST_CMD_NOOP;
    }
    (void)text;
    (void)goal;
    old_first = (v->n_panes > 0 && p) ? p->first_line : h->scroll_top;
    max_scroll = lines > rows ? lines - rows : 0;
    target = line - rows / 2;
    if (target < 0)
      target = 0;
    if (target > max_scroll)
      target = max_scroll;
    moved = target != old_first;
    if (moved) {
      if (v->n_panes > 0 && p && p->id && p->id[0]) {
        char pane_esc[128];
        char fields[256];

        if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) == 0) {
          snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d",
                   pane_esc, target);
          if (!host_send_window_request(h, "view-scroll", fields)) {
            response_ok = 0;
            result = HOST_CMD_FAILED;
          }
          else
            response_ok = service_client_last_ok(h->svc);
        }
        else {
          response_ok = 0;
          result = HOST_CMD_FAILED;
        }
      }
      else {
        h->scroll_top = target;
        h->redraw_needed = 1;
      }
    }
    v = service_client_view(h->svc);
    p = service_active_pane(v);
    new_first = (v->n_panes > 0 && p) ? p->first_line : h->scroll_top;
    if (moved && response_ok == 0)
      result = HOST_CMD_FAILED;
    printf("info host_recenter source=%s seq=%s mode=editable editable=1 "
           "line=%d rows=%d old_first=%d first=%d moved=%d point_offset=%d "
           "result=%s\n",
           source ? source : "key", kbuf[0] ? kbuf : "-", line, rows,
           old_first, new_first, moved, has_poff ? poff : -1,
           host_cmd_result_name(result));
    fflush(stdout);
    return result;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    const char *text = slice_current_text(h->core);
    int lines = count_lines(text ? text : "",
                            text ? strlen(text) : 0);
    int rows = h->vis_rows > 0 ? h->vis_rows : 1;
    int line = 0;
    int col = 0;
    int max_scroll;
    int target;
    int old_first = h->scroll_top;
    int moved;

    if (lines < 1)
      lines = 1;
    core_cursor_line_col(h, &line, &col);
    max_scroll = lines > rows ? lines - rows : 0;
    target = line - rows / 2;
    if (target < 0)
      target = 0;
    if (target > max_scroll)
      target = max_scroll;
    moved = target != old_first;
    h->scroll_top = target;
    if (moved)
      h->redraw_needed = 1;
    printf("info host_recenter source=%s seq=%s mode=core editable=1 line=%d "
           "rows=%d old_first=%d first=%d moved=%d point_offset=%zu "
           "result=ok\n",
           source ? source : "key", kbuf[0] ? kbuf : "-", line, rows,
           old_first, h->scroll_top, moved, slice_point(h->core));
    fflush(stdout);
    return HOST_CMD_OK;
  }
  {
    const char *mode = host_command_mode_name(h);
    int pane_first = h->scroll_top;
    int pane_rows = h->vis_rows > 0 ? h->vis_rows : 0;

    printf("info host_recenter source=%s seq=%s mode=%s editable=0 line=-1 "
           "rows=%d old_first=%d first=%d moved=0 result=noop "
           "reason=not_editable\n",
           source ? source : "key", kbuf[0] ? kbuf : "-", mode, pane_rows,
           pane_first, pane_first);
    fflush(stdout);
  }
  return HOST_CMD_NOOP;
}


static int host_pane_visible_rows(Host *h, const ServiceView *v,
                                  const ServicePane *p, int rows) {
  int shift = 0;

  if (rows < 1)
    rows = 1;
  if (!h || !p)
    return rows;
  if (host_prompt_panel_kind(h) && (!v || host_prompt_on_pane(h, p)))
    shift = host_prompt_panel_shift_rows(h, p);
  else if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
      p == host_confirm_pane(h))
    shift = host_confirm_shift_rows(h, p);
  else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v))
    shift = 1;
  rows -= shift;
  if (rows < 1)
    rows = 1;
  if (h->line_h > 0 && p->cols > 0 && p->rows > 0) {
    int y0 = h->content_top + p->y * h->line_h;
    int y1 = h->content_top + (p->y + p->rows) * h->line_h;
    int has_tabs = 0;
    int y_start;
    int avail;

    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    (void)has_tabs;
    y_start = y0 + host_pane_modeline_rows(h, p) * h->line_h +
              (host_prompt_panel_bottom_kind(h) ? 0 : shift) * h->line_h;
    avail = (y1 - y_start) / h->line_h;
    if (host_prompt_panel_bottom_kind(h))
      avail -= shift;
    if (avail < 1)
      avail = 1;
    if (rows > avail)
      rows = avail;
  }
  return rows;
}


/* Visible Dir listing body rows for pane-edge targeting. Renderer geometry:
 * host_pane_render_rows() already excludes the pinned Dir path header (and
 * clips to the pane body); after that subtract inline prompt/confirm shift and
 * clip to the pane/status rectangle. Tiny panes with no body row return 0 so
 * pane edges stay deterministic no-ops. */
static int host_dir_pane_visible_rows(Host *h, const ServiceView *v,
                                      const ServicePane *p) {
  int rows;
  int shift = 0;

  if (!h || !p)
    return 0;
  rows = host_pane_render_rows(h, p);
  if (h->line_h <= 0) {
    int mr = host_pane_modeline_rows(h, p);
    int avail;

    /* Pre-first-frame script/key: renderer geometry is not initialized yet,
     * so derive the same clipped Dir body row count from pane metadata. */
    rows = host_pane_base_rows(p) - mr - 1;
    avail = p->rows - mr - 1;
    if (avail < 0)
      avail = 0;
    if (rows > avail)
      rows = avail;
  }
  if (rows <= 0)
    return 0;
  if (host_prompt_panel_kind(h) && (!v || host_prompt_on_pane(h, p)))
    shift = host_prompt_panel_shift_rows(h, p);
  else if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
           p == host_confirm_pane(h))
    shift = host_confirm_shift_rows(h, p);
  else if (host_prompt_inline_goto_line(h) && p == service_active_pane(v))
    shift = 1;
  rows -= shift;
  if (rows <= 0)
    return 0;
  if (h->line_h > 0 && p->cols > 0 && p->rows > 0) {
    int y0 = h->content_top + p->y * h->line_h;
    int y1 = h->content_top + (p->y + p->rows) * h->line_h;
    int extra = host_pane_modeline_rows(h, p) + 1;
    int y_start;
    int avail;

    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    y_start = y0 + (extra + (host_prompt_panel_bottom_kind(h) ? 0 : shift)) * h->line_h;
    avail = (y1 - y_start) / h->line_h;
    if (host_prompt_panel_bottom_kind(h))
      avail -= shift;
    if (avail <= 0)
      return 0;
    if (rows > avail)
      rows = avail;
  }
  return rows > 0 ? rows : 0;
}


static const ServicePane *host_dir_edge_pane(const ServiceView *v,
                                             const ServiceViewEntry *ae) {
  const ServicePane *ap;
  int i;

  if (!v || !ae || !ae->id)
    return NULL;
  ap = service_active_pane(v);
  if (ap && ap->view && strcmp(ap->view, ae->id) == 0)
    return ap;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (p->view && strcmp(p->view, ae->id) == 0)
      return p;
  }
  return NULL;
}


/* Dir pane edges (Bred topLine/lastVisibleLine): select the first/last
 * visible real listing row through the existing service dir select action.
 * The pinned path header is chrome, not a row; service row indices/select are
 * global, so listing_entries_start only describes the windowed row buffer.
 * Targets are inside [first_line, first_line+visible_rows-1], keeping scroll
 * unchanged (service reveal and windowed host reveal both see them visible).
 * Empty listings and panes with no visible body row are logged no-ops. */
HostCmdResult host_dir_pane_edge_action(Host *h, int bottom,
                                               const char *source,
                                               const char *seq) {
  const char *action = bottom ? "bottom" : "top";
  const char *key = bottom ? "A-." : "A-,";
  const char *src = source ? source : "command";
  const char *mode = "dir";
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServicePane *p;
  char kbuf[128];
  char view[160];
  char fields[512];
  int entries;
  int index;
  int entries_start;
  int window_rows;
  int first = 0;
  int scroll_x = 0;
  int rows = 0;
  int visible_start = 0;
  int visible_end = -1;
  int target;
  int first_after;
  int scroll_x_after;
  int index_after;
  int moved = 0;
  int send_ok;
  int response_ok = 1;
  const char *code = "";
  HostCmdResult result;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  log_escape_text(seq && seq[0] ? seq : key, kbuf, sizeof(kbuf));
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!host_entry_is_dir(ae)) {
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s editable=0 result=noop reason=not_editable "
           "no_mutation=1\n", action, kbuf, src, mode);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  p = host_dir_edge_pane(v, ae);
  entries = ae->listing_entries;
  index = ae->listing_cursor;
  entries_start = ae->listing_entries_start;
  window_rows = ae->n_listing_entry_items;
  if (p) {
    first = p->first_line < 0 ? 0 : p->first_line;
    scroll_x = p->scroll_x < 0 ? 0 : p->scroll_x;
    rows = host_dir_pane_visible_rows(h, v, p);
  }
  if (entries <= 0) {
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s editable=0 index=%d target_index=-1 entries=0 empty=1 "
           "rows=0 visible_start=0 visible_end=-1 window_start=%d "
           "window_rows=%d first_line=%d first_line_after=%d scroll_x=%d "
           "scroll_x_after=%d moved=0 response_ok=1 result=noop reason=empty "
           "no_mutation=1\n",
           action, kbuf, src, mode, index, entries_start, window_rows, first,
           first, scroll_x, scroll_x);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (!p || rows <= 0) {
    if (first >= entries)
      first = entries - 1;
    visible_start = first;
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s editable=0 index=%d target_index=-1 entries=%d empty=0 "
           "rows=%d visible_start=%d visible_end=-1 window_start=%d "
           "window_rows=%d first_line=%d first_line_after=%d scroll_x=%d "
           "scroll_x_after=%d moved=0 response_ok=1 result=noop "
           "reason=%s no_mutation=1\n",
           action, kbuf, src, mode, index, entries, rows, visible_start,
           entries_start, window_rows, first, first, scroll_x, scroll_x,
           p ? "no_visible_rows" : "no_pane");
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (first >= entries)
    first = entries - 1;
  visible_start = first;
  visible_end = first + rows - 1;
  if (visible_end >= entries)
    visible_end = entries - 1;
  target = bottom ? visible_end : visible_start;
  if (target < 0)
    target = 0;
  if (target >= entries)
    target = entries - 1;
  if (json_escape_string(ae->id ? ae->id : "", view, sizeof(view)) != 0) {
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s editable=0 index=%d target_index=%d entries=%d empty=0 "
           "rows=%d visible_start=%d visible_end=%d window_start=%d "
           "window_rows=%d first_line=%d first_line_after=%d scroll_x=%d "
           "scroll_x_after=%d moved=0 response_ok=0 result=error "
           "reason=encode_failed no_mutation=1\n",
           action, kbuf, src, mode, index, target, entries, rows,
           visible_start, visible_end, entries_start, window_rows, first,
           first, scroll_x, scroll_x);
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  snprintf(fields, sizeof(fields),
           "\"action\":\"select\",\"index\":%d,\"view\":\"%s\"", target, view);
  send_ok = host_send_window_request(h, "dir", fields);
  response_ok = send_ok ? service_client_last_ok(h->svc) : 0;
  code = send_ok ? service_client_last_code(h->svc) : "send_failed";
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  p = host_dir_edge_pane(v, ae);
  first_after = (p && p->first_line >= 0) ? p->first_line : first;
  scroll_x_after = (p && p->scroll_x >= 0) ? p->scroll_x : scroll_x;
  index_after = (ae && host_entry_is_dir(ae)) ? ae->listing_cursor : index;
  moved = index_after != index;
  result = response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
  printf("info host_pane_edge action=%s key=%s source=%s context=service "
         "mode=%s editable=0 index=%d target_index=%d entries=%d empty=0 "
         "line=%d target_line=%d rows=%d visible_start=%d visible_end=%d "
         "window_start=%d window_rows=%d first_line=%d first_line_after=%d "
         "scroll_x=%d scroll_x_after=%d moved=%d response_ok=%d code=%s "
         "result=%s\n",
         action, kbuf, src, mode, index, target, entries, index, target,
         rows, visible_start, visible_end, entries_start, window_rows, first,
         first_after, scroll_x, scroll_x_after, moved, response_ok,
         code ? code : "", host_cmd_result_name(result));
  fflush(stdout);
  h->redraw_needed = 1;
  return result;
}


HostCmdResult host_pane_edge_action(Host *h, int bottom, const char *source,
                                           const char *seq) {
  const char *action = bottom ? "bottom" : "top";
  const char *key = bottom ? "A-." : "A-,";
  const char *src = source ? source : "command";
  const char *mode;
  char kbuf[128];

  if (!h)
    return HOST_CMD_CONTEXT;
  mode = host_command_mode_name(h);
  log_escape_text(seq && seq[0] ? seq : key, kbuf, sizeof(kbuf));
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = NULL;
    const ServicePane *p;
    const char *text = NULL;
    char view_id[160];
    char err[128];
    char offbuf[32];
    int editable = 0;
    int line = 0;
    int goal = 0;
    int poff = -1;
    int has_poff = 0;
    int rows = 1;
    int lines = 1;
    int first;
    int target;
    int off = -1;
    int lstart = 0;
    int from_offset = -1;
    int moved = 0;
    int ok;
    int response_ok = 1;
    int first_after;
    int scroll_x = 0;
    int scroll_x_after = 0;
    HostCmdResult result;

    view_id[0] = '\0';
    editable = host_service_edit_point_state(h, v, &ae, &line, &goal, &poff,
                                             &has_poff, &rows, &lines, &text);
    if (!editable) {
      printf("info host_pane_edge action=%s key=%s source=%s context=service "
             "mode=%s editable=0 result=noop reason=not_editable "
             "no_mutation=1\n", action, kbuf, src, mode);
      fflush(stdout);
      return HOST_CMD_NOOP;
    }
    p = service_active_pane(v);
    if (v && v->n_panes > 0 && p) {
      first = p->first_line;
      scroll_x = p->scroll_x;
    }
    else {
      first = h->scroll_top;
      scroll_x = h->scroll_left;
    }
    rows = host_pane_visible_rows(h, v, p, rows);
    if (lines < 1)
      lines = 1;
    if (first < 0)
      first = 0;
    if (first >= lines)
      first = lines - 1;
    target = bottom ? first + rows - 1 : first;
    if (target < 0)
      target = 0;
    if (target >= lines)
      target = lines - 1;
    if (ae) {
      snprintf(view_id, sizeof(view_id), "%s", ae->id ? ae->id : "");
      if (ae->has_point_offset)
        from_offset = ae->point_offset;
    }
    else if (has_poff)
      from_offset = poff;
    if (text) {
      size_t len = strlen(text);
      size_t lstart_byte = 0;
      size_t lend_byte = 0;

      line_bounds(text, len, target, &lstart_byte, &lend_byte);
      if (lstart_byte <= 0x7fffffffUL)
        off = (int)lstart_byte;
    }
    if (off < 0 && ae) {
      const char *lt = host_entry_line_for_render(h, ae, target);

      if (lt && ae->has_point_offset &&
          host_window_line_start_offset(h, ae, target, &lstart) &&
          lstart >= 0)
        off = lstart;
      if (off < 0 && view_id[0] &&
          service_client_has_offered(h->svc, "view-point")) {
        int voff = -1;

        err[0] = '\0';
        if (service_client_view_point(h->svc, view_id, target, 0, &voff,
                                      err, sizeof(err)) == 0 && voff >= 0)
          off = voff;
      }
    }
    if (off < 0) {
      printf("info host_pane_edge action=%s key=%s source=%s context=service "
             "mode=%s editable=1 line=%d target_line=%d rows=%d lines=%d "
             "first_line=%d result=noop reason=point_unavailable "
             "no_mutation=1\n",
             action, kbuf, src, mode, line, target, rows, lines, first);
      fflush(stdout);
      return HOST_CMD_NOOP;
    }
    snprintf(offbuf, sizeof(offbuf), "%d", off);
    h->suppress_cursor_reveal = 1;
    ok = host_apply_command(h, "set-point", offbuf);
    h->suppress_cursor_reveal = 0;
    response_ok = ok && service_client_last_ok(h->svc);
    moved = from_offset >= 0 ? off != from_offset : 1;
    v = service_client_view(h->svc);
    p = service_active_pane(v);
    if (v && v->n_panes > 0 && p) {
      first_after = p->first_line;
      scroll_x_after = p->scroll_x;
    }
    else {
      first_after = h->scroll_top;
      scroll_x_after = h->scroll_left;
    }
    result = response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s editable=1 line=%d target_line=%d rows=%d lines=%d "
           "first_line=%d first_line_after=%d scroll_x=%d scroll_x_after=%d "
           "point_offset=%d target_offset=%d moved=%d response_ok=%d "
           "result=%s\n",
           action, kbuf, src, mode, line, target, rows, lines, first,
           first_after, scroll_x, scroll_x_after, from_offset, off, moved,
           response_ok, host_cmd_result_name(result));
    fflush(stdout);
    h->redraw_needed = 1;
    return result;
  }
  if (!h->core || slice_current_index(h->core) < 0) {
    printf("info host_pane_edge action=%s key=%s source=%s context=core "
           "mode=%s editable=0 result=noop reason=not_editable "
           "no_mutation=1\n", action, kbuf, src, mode);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  {
    const char *text = slice_current_text(h->core);
    size_t len = text ? strlen(text) : 0;
    int lines = count_lines(text ? text : "", len);
    int rows = h->vis_rows > 0 ? h->vis_rows : 1;
    int line = 0;
    int col = 0;
    int first;
    int target;
    size_t start = 0;
    size_t end = 0;
    int old_offset = (int)slice_point(h->core);
    int old_scroll_top = h->scroll_top;
    int old_scroll_left = h->scroll_left;
    int new_offset;
    char offbuf[32];
    int ok;
    HostCmdResult result;

    if (lines < 1)
      lines = 1;
    core_cursor_line_col(h, &line, &col);
    first = h->scroll_top;
    if (first < 0)
      first = 0;
    if (first >= lines)
      first = lines - 1;
    target = bottom ? first + rows - 1 : first;
    if (target < 0)
      target = 0;
    if (target >= lines)
      target = lines - 1;
    line_bounds(text ? text : "", len, target, &start, &end);
    if (start > 0x7fffffffUL) {
      printf("info host_pane_edge action=%s key=%s source=%s context=core "
             "mode=%s editable=1 line=%d target_line=%d rows=%d lines=%d "
             "first_line=%d result=noop reason=point_unavailable "
             "no_mutation=1\n",
             action, kbuf, src, mode, line, target, rows, lines, first);
      fflush(stdout);
      return HOST_CMD_NOOP;
    }
    snprintf(offbuf, sizeof(offbuf), "%zu", start);
    h->suppress_cursor_reveal = 1;
    ok = host_apply_command(h, "set-point", offbuf);
    h->suppress_cursor_reveal = 0;
    if (ok) {
      h->scroll_top = old_scroll_top;
      h->scroll_left = old_scroll_left;
    }
    new_offset = ok ? (int)slice_point(h->core) : old_offset;
    result = ok ? HOST_CMD_OK : HOST_CMD_FAILED;
    printf("info host_pane_edge action=%s key=%s source=%s context=core "
           "mode=%s editable=1 line=%d target_line=%d rows=%d lines=%d "
           "first_line=%d first_line_after=%d scroll_x=%d scroll_x_after=%d "
           "point_offset=%d target_offset=%zu moved=%d response_ok=%d "
           "result=%s\n",
           action, kbuf, src, mode, line, target, rows, lines, first,
           h->scroll_top, old_scroll_left, h->scroll_left, old_offset, start,
           new_offset != old_offset, ok ? 1 : 0,
           host_cmd_result_name(result));
    fflush(stdout);
    h->redraw_needed = 1;
    return result;
  }
}


int host_scroll_page_key(Host *h, const char *seq, const char *source) {
  int dir = host_scroll_page_key_dir(seq);

  if (!dir)
    return 0;
  if (!h || (!h->svc && !h->core))
    return 0;
  if (h->pending_prefix[0] != '\0')
    host_pending_clear(h, "scroll_page");
  if (host_utility_on_active_pane(h)) {
    if (host_describe_key_view_active(h) &&
        host_describe_key_view_page_key(h, seq, source ? source : "key"))
      return 1;
    if (host_ascii_view_active(h) &&
        host_ascii_view_page_key(h, seq, source ? source : "key"))
      return 1;
    if (host_calendar_view_active(h) &&
        host_calendar_view_page_key(h, seq, source ? source : "key"))
      return 1;
    if (host_cuts_view_active(h) &&
        host_cuts_view_page_key(h, seq, source ? source : "key"))
      return 1;
  }
  if (host_special_on_active_pane(h) && host_docker_active(h))
    return host_docker_page_key(h, seq, source ? source : "key");
  if (h->svc) {
    const ServiceViewEntry *fe = host_focused_entry(h);

    if (fe && host_entry_is_dir(fe))
      return host_dir_key(h, fe, seq);
    if (fe && host_entry_is_processes(fe) &&
        host_display_page_key_dir(seq) != 0)
      return host_processes_key(h, fe, seq, source ? source : "key");
  }
  return host_scroll_page_dir(h, dir, source ? source : "key", seq);
}


const ServiceListingEntry *host_dir_find_entry(
    const ServiceViewEntry *ae, const ServiceRow *r) {
  const char *name = NULL;
  int i;

  if (!ae || !r)
    return NULL;
  if (r->n_cells > 0 && r->cells[0].text && r->cells[0].text[0])
    name = r->cells[0].text;
  else if (r->id && strncmp(r->id, "dir:", 4) == 0)
    name = r->id + 4;
  if (!name || !name[0])
    return NULL;
  for (i = 0; i < ae->n_listing_entry_items; i++) {
    const ServiceListingEntry *le = &ae->listing_entry_items[i];

    if (le->name && strcmp(le->name, name) == 0)
      return le;
  }
  return NULL;
}


static int host_dir_row_marked(const ServiceViewEntry *e, const char *path) {
  int i;

  if (!e || !path || !path[0])
    return 0;
  for (i = 0; i < e->n_listing_marks; i++) {
    if (e->listing_marks[i] && strcmp(e->listing_marks[i], path) == 0)
      return 1;
  }
  return 0;
}


static void host_dir_format_mode(uint32_t mode, char out[11]) {
  uint32_t type = mode & 0170000u;
  char t = '?';
  int i = 0;

  if (mode == 0) {
    snprintf(out, 11, "?????????");
    return;
  }
  switch (type) {
  case 0040000u:
    t = 'd';
    break;
  case 0120000u:
    t = 'l';
    break;
  case 0100000u:
    t = '-';
    break;
  case 0010000u:
    t = 'p';
    break;
  case 0140000u:
    t = 's';
    break;
  case 0060000u:
    t = 'b';
    break;
  case 0020000u:
    t = 'c';
    break;
  default:
    t = '?';
    break;
  }
  out[i++] = t;
  {
    static const unsigned int bits[9] = {
      0400u, 0200u, 0100u, 0040u, 0020u, 0010u, 0004u, 0002u, 0001u,
    };
    static const char chars[9] = { 'r', 'w', 'x', 'r', 'w', 'x', 'r', 'w', 'x' };

    for (int k = 0; k < 9; k++)
      out[i++] = (mode & bits[k]) ? chars[k] : '-';
  }
  if ((mode & 04000u) != 0)
    out[3] = (mode & 0100u) ? 's' : 'S';
  if ((mode & 02000u) != 0)
    out[6] = (mode & 0010u) ? 's' : 'S';
  if ((mode & 01000u) != 0)
    out[9] = (mode & 0001u) ? 't' : 'T';
  out[10] = '\0';
}


static int host_dir_size_add(HostDirSizeSegment *out, int cap, int *n,
                             const char *text, int highlight) {
  size_t len;

  if (!out || !n || *n >= cap)
    return 0;
  len = strlen(text);
  if (len >= sizeof(out[*n].text))
    len = sizeof(out[*n].text) - 1;
  memcpy(out[*n].text, text, len);
  out[*n].text[len] = '\0';
  out[*n].len = (int)len;
  out[*n].highlight = highlight;
  (*n)++;
  return 1;
}


int host_dir_size_format(int known, long long size,
                         HostDirSizeSegment *out, int cap) {
  char buf[32];
  int n = 0;

  if (!out || cap <= 0)
    return 0;
  if (!known) {
    host_dir_size_add(out, cap, &n, "?", 0);
    return n;
  }
  /* Mirror Bred js/dir.mjs makeF/size(): <1000 one plain span;
   * 1000..999999 highlighted thousands group then 3-digit remainder;
   * >=1000000 plain millions, padded 3-digit highlighted thousands group,
   * then plain 3-digit remainder. No comma separators. Negative sizes are
   * plain like Bred String(size), never a highlighted group. */
  if (size < 1000) {
    snprintf(buf, sizeof(buf), "%lld", size);
    host_dir_size_add(out, cap, &n, buf, 0);
    return n;
  }
  if (size < 1000000) {
    snprintf(buf, sizeof(buf), "%lld", size / 1000);
    host_dir_size_add(out, cap, &n, buf, 1);
    snprintf(buf, sizeof(buf), "%03lld", size % 1000);
    host_dir_size_add(out, cap, &n, buf, 0);
    return n;
  }
  snprintf(buf, sizeof(buf), "%lld", size / 1000000);
  host_dir_size_add(out, cap, &n, buf, 0);
  snprintf(buf, sizeof(buf), "%03lld", (size % 1000000) / 1000);
  host_dir_size_add(out, cap, &n, buf, 1);
  snprintf(buf, sizeof(buf), "%03lld", size % 1000);
  host_dir_size_add(out, cap, &n, buf, 0);
  return n;
}


static void host_dir_draw_size(Host *h, ShmBuffer *b, int known,
                               long long size, int scroll_x, int text_x0,
                               int baseline, int clip_y0, int clip_y1,
                               int clip_x1, HostColor plain) {
  HostDirSizeSegment segs[HOST_DIR_SIZE_MAX_SEGMENTS];
  char full[64];
  size_t full_len = 0;
  int nsegs;
  int cw;
  int used;
  int col;
  size_t draw_len;
  double pen_x;
  SyntaxSpan span;
  int has_span = 0;
  int cluster_map[64];
  int i;

  nsegs = host_dir_size_format(known, size, segs,
                               HOST_DIR_SIZE_MAX_SEGMENTS);
  if (nsegs <= 0)
    return;
  memset(&span, 0, sizeof(span));
  span.cls = SYN_KEYWORD;
  for (i = 0; i < nsegs; i++) {
    size_t sl = (size_t)segs[i].len;

    if (full_len + sl >= sizeof(full))
      sl = sizeof(full) - 1 - full_len;
    if (sl == 0)
      continue;
    memcpy(full + full_len, segs[i].text, sl);
    if (segs[i].highlight) {
      span.start = (int)full_len;
      span.end = (int)(full_len + sl);
      has_span = 1;
    }
    full_len += sl;
  }
  full[full_len] = '\0';
  if (full_len == 0)
    return;
  cw = display_width_segment(full, full_len, NULL);
  draw_len = full_len;
  used = cw;
  if (HOST_DIR_SIZE_W > 0 && cw > HOST_DIR_SIZE_W) {
    size_t n = 0;
    int u = 0;

    while (n < full_len && u < HOST_DIR_SIZE_W) {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(full, full_len, n, &cp, &valid);
      int w = host_cp_display_width(cp, valid);

      if (u + w > HOST_DIR_SIZE_W)
        break;
      u += w;
      n += step;
    }
    draw_len = n;
    used = u;
    if (draw_len == 0)
      return;
  }
  col = HOST_DIR_SIZE_COL + HOST_DIR_SIZE_W - used;
  pen_x = (double)text_x0 + (double)(col - scroll_x) * h->cell_w;
  if (has_span) {
    if (span.start >= (int)draw_len)
      has_span = 0;
    else if (span.end > (int)draw_len)
      span.end = (int)draw_len;
  }
  for (i = 0; i < (int)draw_len; i++)
    cluster_map[i] = i;
  /* Shape the full contiguous size string once, coloring only the
   * highlighted span through the existing syntax keyword palette class
   * (Bred --clr-syntax1 equivalence); plain digits inherit row color. */
  draw_text_run_ex(h, b, full, draw_len, pen_x, (double)baseline, text_x0,
                   clip_y0, clip_x1, clip_y1, plain, 0,
                   has_span ? &span : NULL, has_span ? 1 : 0, cluster_map, 0);
}


static void host_dir_format_date(int64_t mtime, char *out, size_t cap) {
  static const char *months[12] = {
    "Jan", "Feb", "Mar", "Apr", "May", "Jun",
    "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
  };
  time_t sec;
  struct tm tm;

  if (mtime <= 0) {
    snprintf(out, cap, "?");
    return;
  }
  sec = (time_t)(mtime / 1000000000LL);
  if (!gmtime_r(&sec, &tm)) {
    snprintf(out, cap, "?");
    return;
  }
  snprintf(out, cap, "%s %02d, %2dh%02d",
           months[tm.tm_mon >= 0 && tm.tm_mon < 12 ? tm.tm_mon : 0],
           tm.tm_mday, tm.tm_hour, tm.tm_min);
}


static const char *host_dir_short_home(const char *raw, char *out,
                                       size_t cap) {
  const char *home = getenv("HOME");
  size_t hl;

  if (!raw) {
    snprintf(out, cap, "?");
    return out;
  }
  if (home && home[0] == '/') {
    hl = strlen(home);
    while (hl > 1 && home[hl - 1] == '/')
      hl--;
    if (strlen(raw) == hl && strncmp(raw, home, hl) == 0) {
      snprintf(out, cap, "~");
      return out;
    }
    if (strncmp(raw, home, hl) == 0 && raw[hl] == '/') {
      snprintf(out, cap, "~%s", raw + hl);
      return out;
    }
  }
  snprintf(out, cap, "%s", raw);
  return out;
}


void host_path_short_home(const char *raw, char *out, size_t cap) {
  (void)host_dir_short_home(raw, out, cap);
}


static void host_dir_draw_cell(Host *h, ShmBuffer *b, const char *text,
                               int col, int width, int right_align,
                               int scroll_x, int text_x0, int baseline,
                               int clip_y0, int clip_y1, int clip_x1,
                               HostColor color) {
  double pen_x;
  int cw;

  if (!text || !text[0])
    return;
  cw = display_width_segment(text, strlen(text), NULL);
  if (width > 0 && cw > width) {
    /* Clip fixed-width metadata cells at their column boundary. */
    int avail = width;

    if (avail <= 0)
      return;
    {
      size_t n = 0;
      size_t used = 0;

      while (text[n] && used < (size_t)avail) {
        uint32_t cp = 0;
        int valid = 0;
        size_t step = host_utf8_decode(text, strlen(text), n, &cp, &valid);
        int w = host_cp_display_width(cp, valid);

        if (used + (size_t)w > (size_t)avail)
          break;
        used += (size_t)w;
        n += step;
      }
      if (right_align)
        col += avail - (int)used;
      pen_x = (double)text_x0 + (double)(col - scroll_x) * h->cell_w;
      if (n > 0)
        draw_text_run(h, b, text, n, pen_x, (double)baseline, text_x0,
                      clip_y0, clip_x1, clip_y1, color, 0);
      return;
    }
  }
  if (right_align)
    col += width - cw;
  pen_x = (double)text_x0 + (double)(col - scroll_x) * h->cell_w;
  draw_text_run(h, b, text, strlen(text), pen_x, (double)baseline, text_x0,
                clip_y0, clip_x1, clip_y1, color, 0);
}


static void host_draw_dir_header(Host *h, ShmBuffer *b,
                                 const ServiceViewEntry *ae,
                                 int content_cols, int text_x0, int text_x1,
                                 int scroll_x, int y0, int focused,
                                 int close_visible) {
  const HostPalette *pal = host_palette(h);
  HostDirHeaderGeom g;
  int s = h->scale > 0 ? h->scale : 1;
  int row_h = host_modeline_row_height(h);
  int focus_top = focused ? host_pane_focus_top_height(h) : 0;
  int content_y0;
  int content_h;
  int baseline;
  int icon_size = h->line_h - 6 * s;
  int icon_x;
  int icon_y;
  int path_clip_x0;
  int path_clip_x1;
  int i;

  if (!h || !b || !ae || text_x1 <= text_x0)
    return;
  if (row_h < 1)
    row_h = h->line_h > 0 ? h->line_h : 1;
  if (focus_top > row_h)
    focus_top = row_h;
  content_y0 = y0 + focus_top;
  content_h = row_h - focus_top;
  baseline = y0 + h->ascent_px + s;
  buf_fill_color(b, text_x0, y0, text_x1, y0 + row_h, pal->status_bg);
  if (icon_size < 6)
    icon_size = 6 > row_h ? row_h : 6;
  icon_x = text_x0 + (int)llround(
      ((double)HOST_ML_ICON_COLS * h->cell_w - (double)icon_size) / 2.0);
  icon_y = content_y0 + (content_h > icon_size ? (content_h - icon_size) / 2 : 0);
  host_draw_mode_icon(h, b, HOST_MODE_ICON_DIR, "dir", NULL, icon_x,
                      icon_y, icon_size, s, pal->dir_dir, text_x0, y0,
                      text_x1, y0 + row_h);
  host_dir_header_geom(ae, content_cols, &g);
  if (scroll_x < 0)
    scroll_x = 0;
  path_clip_x0 = text_x0 + (int)llround((double)g.path_col * h->cell_w);
  path_clip_x1 = text_x0 + (int)llround((double)g.path_limit * h->cell_w);
  if (path_clip_x1 > text_x1)
    path_clip_x1 = text_x1;
  if (path_clip_x1 < path_clip_x0)
    path_clip_x1 = path_clip_x0;
  for (i = 0; i < g.n_segments; i++) {
    const char *label = host_dir_header_segment_label(ae, i);
    int start_w = g.seg_start[i] - scroll_x;
    int width = g.seg_width[i];

    if (start_w >= g.path_limit || start_w + width <= g.path_col ||
        width <= 0 || !label || !label[0])
      continue;
    if (g.seg_sep[i] >= 0) {
      int sep_w = g.seg_sep[i] - scroll_x;

      if (sep_w >= g.path_col && sep_w < g.path_limit) {
        double pen = (double)text_x0 + (double)sep_w * h->cell_w;

        draw_text_run_modeline(h, b, "/", 1, pen, (double)baseline,
                                path_clip_x0, y0, path_clip_x1,
                                y0 + row_h, pal->text_dim);
      }
    }
    {
      double pen = (double)text_x0 + (double)start_w * h->cell_w;

      draw_text_run_modeline(h, b, label, strlen(label), pen,
                              (double)baseline, path_clip_x0, y0,
                              path_clip_x1, y0 + row_h, pal->dir_link);
    }
  }
  if (g.clear_present && g.clear_start >= 0) {
    int cx0 = text_x0 + (int)llround((double)g.clear_start * h->cell_w);
    int cw = (int)llround((double)g.clear_w * h->cell_w);
    int csz = h->line_h - 6 * s;

    if (csz < 6)
      csz = 6;
    if (csz > cw - 2 * s)
      csz = cw - 2 * s;
    if (csz >= 4) {
      int cx = cx0 + (cw - csz) / 2;
      int cy = content_y0 + (content_h > csz ? (content_h - csz) / 2 : 0);

      host_draw_dir_clear_icon(b, cx, cy, csz, s, pal->dir_link, text_x0, y0,
                               text_x1, y0 + row_h);
    }
  }
  if (g.close_present && close_visible && g.close_start >= 0) {
    int x0 = text_x0 + (int)llround((double)g.close_start * h->cell_w);
    int cw = (int)llround((double)g.close_w * h->cell_w);
    int csz = h->line_h - 6 * s;
    int clip_x0 = x0 > text_x0 ? x0 : text_x0;
    int clip_x1 = x0 + cw < text_x1 ? x0 + cw : text_x1;
    /* Todo 172: Dir header close x follows the regular modeline text/icon
     * mapping (focused text_emph, unfocused text_primary), matching Bred
     * filter-clr-text; red SYN_ERROR stays reserved for errors/attention. */
    HostColor close_color = focused ? pal->text_emph : pal->text_primary;

    if (csz < 6)
      csz = 6;
    if (csz > cw - 2 * s)
      csz = cw - 2 * s;
    if (csz >= 4 && clip_x1 > clip_x0)
      host_draw_modeline_close_icon(b, x0, y0, cw, row_h,
                                    host_close_x_scale(h),
                                    close_color, clip_x0, y0, clip_x1,
                                    y0 + row_h);
  }
}


static void host_draw_dir_row(Host *h, ShmBuffer *b,
                              const ServiceViewEntry *ae,
                              const ServiceRow *r,
                              const ServiceListingEntry *le, int scroll_x,
                              int text_x0, int baseline, int clip_y0,
                              int clip_y1, int clip_x1) {
  const HostPalette *pal = host_palette(h);
  HostColor meta = pal->text_primary;

  if (!r || !le)
    return;
  {
    int marked = host_dir_row_marked(ae, le->path);
    char modebuf[16];
    char userbuf[64];
    char groupbuf[64];
    char datebuf[64];
    uint32_t type = le->mode & 0170000u;
    HostColor name_color = pal->text_primary;
    int name_col = HOST_DIR_NAME_COL;
    int name_cells;

    if (marked)
      host_dir_draw_cell(h, b, "\xe2\x9c\x93", 0, 2, 0, scroll_x, text_x0,
                         baseline, clip_y0, clip_y1, clip_x1,
                         pal->text_primary);
    host_dir_format_mode(le->mode, modebuf);
    host_dir_draw_cell(h, b, modebuf, HOST_DIR_MODE_COL, 10, 0, scroll_x,
                       text_x0, baseline, clip_y0, clip_y1, clip_x1, meta);
    if (le->mode == 0) {
      snprintf(userbuf, sizeof(userbuf), "?");
      snprintf(groupbuf, sizeof(groupbuf), "?");
      snprintf(datebuf, sizeof(datebuf), "?");
    }
    else {
      if (le->user && le->user[0])
        snprintf(userbuf, sizeof(userbuf), "%s", le->user);
      else
        snprintf(userbuf, sizeof(userbuf), "%u", le->uid);
      if (le->group && le->group[0])
        snprintf(groupbuf, sizeof(groupbuf), "%s", le->group);
      else
        snprintf(groupbuf, sizeof(groupbuf), "%u", le->gid);
      host_dir_format_date(le->mtime, datebuf, sizeof(datebuf));
    }
    host_dir_draw_cell(h, b, userbuf, HOST_DIR_USER_COL, 8, 0, scroll_x,
                       text_x0, baseline, clip_y0, clip_y1, clip_x1, meta);
    host_dir_draw_cell(h, b, groupbuf, HOST_DIR_GROUP_COL, 8, 0, scroll_x,
                       text_x0, baseline, clip_y0, clip_y1, clip_x1, meta);
    host_dir_draw_size(h, b, le->mode != 0, (long long)le->size, scroll_x,
                       text_x0, baseline, clip_y0, clip_y1, clip_x1, meta);
    host_dir_draw_cell(h, b, datebuf, HOST_DIR_DATE_COL, 13, 0, scroll_x,
                       text_x0, baseline, clip_y0, clip_y1, clip_x1, meta);
    if (type == 0040000u)
      name_color = pal->dir_dir;
    else if (type == 0120000u)
      name_color = pal->dir_link;
    else if (type == 0100000u)
      name_color = pal->dir_file;
    {
      char namebuf[1024];
      const char *raw = le->name ? le->name : "";
      int is_dir = type == 0040000u;
      size_t need = strlen(raw) + (is_dir ? 2 : 1);

      if (need > sizeof(namebuf))
        need = sizeof(namebuf);
      snprintf(namebuf, sizeof(namebuf), "%s%s", raw, is_dir ? "/" : "");
      host_dir_draw_cell(h, b, namebuf, name_col, 0, 0, scroll_x, text_x0,
                         baseline, clip_y0, clip_y1, clip_x1, name_color);
      name_cells = display_width_segment(namebuf, strlen(namebuf), NULL);
    }
    if (le->link_target && le->link_target[0]) {
      char dest[4096];
      char arrow[8];
      int arrow_col = name_col + name_cells + 2;

      snprintf(arrow, sizeof(arrow), "\xe2\x86\x92");
      host_dir_draw_cell(h, b, arrow, arrow_col, 1, 0, scroll_x, text_x0,
                         baseline, clip_y0, clip_y1, clip_x1,
                         le->link_broken ? pal->dir_link_broken
                                         : pal->text_primary);
      host_dir_short_home(le->link_target, dest, sizeof(dest));
      host_dir_draw_cell(h, b, dest, arrow_col + 2, 0, 0, scroll_x, text_x0,
                         baseline, clip_y0, clip_y1, clip_x1, meta);
    }
  }
}


/* Trich's active pane draws an inset nb0 top bar (Electron Bred
 * `.frame.current > .paneWW.current { box-shadow: inset 0 0.2rem var(--clr-nb0) }`).
 * Approximate 0.2rem from the scaled host font size, minimum 1px. */
int host_pane_focus_top_height(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int font_px = h && h->opt.size_px > 0 ? h->opt.size_px : 16;
  int top = (int)llround((double)font_px * 0.2 * (double)s);

  return top > 0 ? top : 1;
}


/* Draw pane chrome after pane-local overlays/prompts: shared pane separator
 * lines (Bred `.paneWW` / `--clr-text-light` = text_dim) are drawn on interior
 * pane boundaries whenever a pane has a neighboring pane to its right/below,
 * so they separate panes without drawing stray outer lines above the bottom
 * window row or over the Assist sidebar. The focused pane adds only its top
 * focus bar; the left edge stays clear so separator lines appear only between
 * panes. Pane rects are clipped like draw_service_panes: inside
 * the content area, below the top echo row and above the bottom row. */
static void draw_focused_pane_focus_chrome(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const ServiceView *v;
  int s;
  int top_h;
  int i;
  int j;

  if (!h || !b || !pal)
    return;
  s = h->scale > 0 ? h->scale : 1;
  top_h = host_pane_focus_top_height(h);
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v && v->n_panes > 0) {
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];
      int x0, y0, x1, y1;
      int right_neighbor = 0;
      int bottom_neighbor = 0;

      if (p->cols <= 0 || p->rows <= 0)
        continue;
      for (j = 0; j < v->n_panes; j++) {
        const ServicePane *q = &v->panes[j];

        if (j == i || q->cols <= 0 || q->rows <= 0)
          continue;
        if (q->x == p->x + p->cols &&
            q->y < p->y + p->rows && p->y < q->y + q->rows)
          right_neighbor = 1;
        if (q->y == p->y + p->rows &&
            q->x < p->x + p->cols && p->x < q->x + q->cols)
          bottom_neighbor = 1;
      }
      if (!right_neighbor && !bottom_neighbor)
        continue;
      x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      y0 = h->content_top + p->y * h->line_h;
      x1 = h->margin_px +
           (int)llround((double)(p->x + p->cols) * h->cell_w);
      y1 = h->content_top + (p->y + p->rows) * h->line_h;
      if (x0 < 0)
        x0 = 0;
      if (x1 > b->w)
        x1 = b->w;
      if (h->assist.visible && h->assist.sep_x0 > 0 &&
          x1 > h->assist.sep_x0)
        x1 = h->assist.sep_x0;
      if (y0 < h->content_top)
        y0 = h->content_top;
      if (y1 > h->status_top)
        y1 = h->status_top;
      if (y1 > b->h)
        y1 = b->h;
      if (x1 <= x0 || y1 <= y0)
        continue;
      if (right_neighbor) {
        if (x1 - s < x0)
          buf_fill_color(b, x0, y0, x1, y1, pal->pane_divider);
        else
          buf_fill_color(b, x1 - s, y0, x1, y1, pal->pane_divider);
      }
      if (bottom_neighbor) {
        if (y1 - s < y0)
          buf_fill_color(b, x0, y0, x1, y1, pal->pane_divider);
        else
          buf_fill_color(b, x0, y1 - s, x1, y1, pal->pane_divider);
      }
    }
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];
      int x0, y0, x1, y1;
      int th;

      if (p->cols <= 0 || p->rows <= 0)
        continue;
      if (!(p->id && v->active_pane &&
            strcmp(p->id, v->active_pane) == 0))
        continue;
      x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      y0 = h->content_top + p->y * h->line_h;
      x1 = h->margin_px +
           (int)llround((double)(p->x + p->cols) * h->cell_w);
      y1 = h->content_top + (p->y + p->rows) * h->line_h;
      if (x0 < 0)
        x0 = 0;
      if (x1 > b->w)
        x1 = b->w;
      if (y0 < h->content_top)
        y0 = h->content_top;
      if (y1 > h->status_top)
        y1 = h->status_top;
      if (y1 > b->h)
        y1 = b->h;
      if (x1 <= x0 || y1 <= y0)
        continue;
      th = top_h;
      if (th > y1 - y0)
        th = y1 - y0;
      if (th > 0)
        buf_fill_color(b, x0, y0, x1, y0 + th, pal->pane_focus_top);
    }
    return;
  }
  if (h->svc) {
    if (!v || !v->has_buffer)
      return;
  }
  else if (!h->core)
    return;
  {
    int x0 = h->margin_px;
    int x1 = b->w - h->margin_px;
    int y0 = h->content_top;
    int y1 = h->status_top;
    int th;

    if (x0 < 0)
      x0 = 0;
    if (x1 > b->w)
      x1 = b->w;
    if (y1 > b->h)
      y1 = b->h;
    if (x1 <= x0 || y1 <= y0)
      return;
    th = top_h;
    if (th > y1 - y0)
      th = y1 - y0;
    if (th > 0)
      buf_fill_color(b, x0, y0, x1, y0 + th, pal->pane_focus_top);
  }
}


static int host_builtin_scroll_field_get(const Host *h, int kind) {
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    return h->about.scroll;
  case HOST_SPECIAL_VIEW_OPTIONS:
    return h->options.scroll;
  case HOST_SPECIAL_VIEW_MAN:
    return h->man.scroll_top;
  case HOST_SPECIAL_VIEW_BUFFERS:
    return h->buflist.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    return h->describe.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    return h->dcmd.scroll;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    return h->dbind.scroll;
  case HOST_SPECIAL_VIEW_MESSAGES:
    return h->messages.scroll;
  case HOST_SPECIAL_VIEW_VC:
    return h->vc.scroll_top;
  case HOST_SPECIAL_VIEW_SEARCH:
    return h->search.scroll_top;
  case HOST_SPECIAL_VIEW_DOCKER:
    return h->docker.scroll;
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    return h->docker.details_scroll;
  case HOST_SPECIAL_VIEW_TEST_BUF:
    return h->testbuf.scroll;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    return h->code_sessions.scroll;
  case HOST_SPECIAL_VIEW_ATTENTION:
    return h->attention.scroll;
  default:
    return 0;
  }
}

static void host_builtin_scroll_field_set(Host *h, int kind, int v) {
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    h->about.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_OPTIONS:
    h->options.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_MAN:
    h->man.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_BUFFERS:
    h->buflist.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    h->describe.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    h->dcmd.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    h->dbind.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_MESSAGES:
    h->messages.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_VC:
    h->vc.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_SEARCH:
    h->search.scroll_top = v;
    break;
  case HOST_SPECIAL_VIEW_DOCKER:
    h->docker.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    h->docker.details_scroll = v;
    break;
  case HOST_SPECIAL_VIEW_TEST_BUF:
    h->testbuf.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    h->code_sessions.scroll = v;
    break;
  case HOST_SPECIAL_VIEW_ATTENTION:
    h->attention.scroll = v;
    break;
  default:
    break;
  }
}

static void host_draw_builtin_pane_for(Host *h, ShmBuffer *b,
                                       const ServicePane *p, int kind,
                                       int x0, int y0, int x1, int y1,
                                       int content_y0, int content_rows,
                                       int has_tabs, int focused) {
  HostSpecialView saved = h->special;
  int saved_scroll;
  int pane_scroll = p && p->first_line > 0 ? p->first_line : 0;
  int full_x1 = x1;
  int has_sb = 0;
  int sb_scale = h && h->scale > 0 ? h->scale : 1;
  HostScrollbarGeom bgv;
  char pane_key[96];

  if (!h || !b || !p || kind == HOST_SPECIAL_VIEW_NONE)
    return;
  saved_scroll = host_builtin_scroll_field_get(h, kind);
  if (h->svc) {
    h->special.active = 1;
    h->special.kind = kind;
    snprintf(h->special.pane, sizeof(h->special.pane), "%s",
             p->id ? p->id : "");
    h->special.n_panes = 1;
    memset(h->special.panes, 0, sizeof(h->special.panes));
    if (p->id)
      snprintf(h->special.panes[0], sizeof(h->special.panes[0]), "%s", p->id);
    host_builtin_scroll_field_set(h, kind, pane_scroll);
  }
  memset(&bgv, 0, sizeof(bgv));
  if (kind != HOST_SPECIAL_VIEW_MAN && kind != HOST_SPECIAL_VIEW_VC) {
    has_sb = host_builtin_scrollbar_geom(h, kind, p, x0, y0, full_x1, y1,
                                         content_y0, content_rows, &bgv);
    if (has_sb && kind != HOST_SPECIAL_VIEW_TEST_BUF) {
      int nx1 = full_x1 - SCROLLBAR_W_LOGICAL * sb_scale;

      if (nx1 > x0 + 2 * sb_scale)
        x1 = nx1;
    }
  }
  switch (kind) {
  case HOST_SPECIAL_VIEW_ABOUT:
    host_about_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                         has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE:
    host_describe_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                            content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    host_describe_command_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                    content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    host_describe_bindings_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                     content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_BUFFERS:
    host_buffers_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                           has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_OPTIONS:
    host_options_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                           has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_MAN:
    host_man_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                       has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_VC:
    host_vc_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                      has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_SEARCH:
    host_search_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows,
                          has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_MESSAGES:
    host_messages_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                            content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_SAMPLES:
    host_samples_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                           content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_DOCKER:
  case HOST_SPECIAL_VIEW_DOCKER_DETAILS:
    host_docker_draw_pane(h, b, NULL, p, x0, y0, x1, y1, content_y0,
                          content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_TEST_BUF:
    host_test_buf_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                            content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_CODE_SESSIONS:
    host_code_sessions_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                 content_rows, has_tabs, focused);
    break;
  case HOST_SPECIAL_VIEW_CODE_NEW:
    host_code_new_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                            content_rows, focused);
    break;
  case HOST_SPECIAL_VIEW_ATTENTION:
    host_attention_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                             content_rows, has_tabs, focused);
    break;    break;
  default:
    break;
  }
  if (has_sb) {
    snprintf(pane_key, sizeof(pane_key), "%s", p->id ? p->id : "");
    host_draw_scrollbar(h, b, &bgv, HOST_SB_TARGET_BUILTIN, pane_key);
  }
  if (h->svc) {
    host_builtin_scroll_field_set(h, kind, saved_scroll);
    h->special = saved;
  }
}

/* ---------- todo 133: modified-on-disk popup overlay geometry/draw ---------- */

int host_disk_popup_eligible(const ServiceViewEntry *ae) {
  return ae && ae->modified_on_disk &&
         (host_entry_is_editable(ae) || host_entry_is_markdown(ae));
}

static int host_disk_popup_max_int(int a, int b) {
  return a > b ? a : b;
}

int host_disk_popup_layout(const Host *h, const ServiceViewEntry *ae,
                           const ServicePane *p, int pane_x0, int pane_y0,
                           int pane_x1, int pane_y1, int content_y0,
                           int content_rows, HostDiskPopupGeom *g) {
  int s;
  int line_h;
  int border;
  int accent;
  int pad_x;
  int cell;
  int box_x0;
  int box_x1;
  int content_y1;
  int inner_x0;
  int inner_x1;
  int avail_w;
  int marker_sz;
  int gap;
  int text_cols;
  int btn_cols[2];
  int btn_w[2];
  int btn_gap;
  int btn_pad;
  int rows;
  int total_btn;
  int kind;
  int text_row_h;
  int btn_row_y;
  int btn_h;
  int ascent;
  int i;
  const char *label0;
  const char *label1;

  if (!h || !g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (!host_disk_popup_eligible(ae))
    return 0;
  if (h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  line_h = h->line_h;
  border = s > 0 ? s : 1;
  accent = HOST_DISK_POPUP_ACCENT_LOGICAL * s;
  if (accent < s)
    accent = s;
  pad_x = 4 * s;
  if (pad_x < 2)
    pad_x = 2;
  cell = (int)llround(h->cell_w);
  if (cell < 1)
    cell = 1;
  {
    int W = h->width > 0 ? h->width * s : pane_x1;

    if (W > 0 && pane_x1 > W)
      pane_x1 = W;
  }
  if (pane_x0 < 0)
    pane_x0 = 0;
  if (pane_y1 > h->status_top && h->status_top > pane_y0)
    pane_y1 = h->status_top;
  if (content_rows < 1 || pane_x1 <= pane_x0 || pane_y1 <= pane_y0)
    return 0;
  content_y1 = content_y0 + content_rows * line_h;
  if (content_y1 > pane_y1)
    content_y1 = pane_y1;
  if (content_y1 <= content_y0)
    return 0;
  box_x0 = pane_x0 + s;
  box_x1 = pane_x1 - s;
  if (p && ae) {
    int total = service_entry_line_count(ae);
    HostScrollbarGeom sb;

    memset(&sb, 0, sizeof(sb));
    if (total > content_rows &&
        host_sb_v_geom(s, pane_x0, content_y0, pane_x1, pane_y1, total,
                       content_rows, p->first_line, 0, 0, &sb))
      box_x1 = sb.x0;
  }
  if (box_x1 <= box_x0 + accent + 2)
    return 0;
  inner_x0 = box_x0 + accent + pad_x;
  inner_x1 = box_x1 - pad_x;
  avail_w = inner_x1 - inner_x0;
  if (avail_w < 1)
    return 0;

  kind = host_entry_is_markdown(ae) ? 1 : 0;
  label0 = "Revert";
  label1 = kind ? "Reload" : "Overwrite";
  btn_cols[0] = display_width_segment(label0, strlen(label0), NULL);
  btn_cols[1] = display_width_segment(label1, strlen(label1), NULL);
  btn_pad = 2 * s;
  if (btn_pad < 1)
    btn_pad = 1;
  btn_gap = 2 * s;
  if (btn_gap < s)
    btn_gap = s;
  btn_w[0] = btn_cols[0] * cell + 2 * btn_pad;
  btn_w[1] = btn_cols[1] * cell + 2 * btn_pad;
  if (btn_w[0] < 2 * s)
    btn_w[0] = 2 * s;
  if (btn_w[1] < 2 * s)
    btn_w[1] = 2 * s;
  marker_sz = line_h - border - 4 * s;
  if (marker_sz < 2 * s)
    marker_sz = line_h - border - 2 * s;
  if (marker_sz < 2)
    marker_sz = 2;
  if (marker_sz > line_h - border)
    marker_sz = line_h - border;
  if (marker_sz < 1)
    marker_sz = 1;
  gap = 3 * s;
  if (gap < 2)
    gap = 2;
  text_cols = display_width_segment(HOST_DISK_POPUP_TEXT,
                                    strlen(HOST_DISK_POPUP_TEXT), NULL);
  rows = 1;
  total_btn = btn_w[0] + btn_gap + btn_w[1];
  if (marker_sz + gap + text_cols * cell + gap + total_btn > avail_w &&
      content_rows >= 2)
    rows = 2;
  if (rows == 2) {
    int row2_avail = avail_w;

    if (total_btn > row2_avail && total_btn > 0) {
      int gap_total = btn_gap;
      int width_avail = row2_avail - gap_total;
      int sum = btn_w[0] + btn_w[1];

      if (width_avail < 2) {
        btn_gap = 0;
        width_avail = row2_avail;
      }
      if (width_avail < 2)
        width_avail = 2;
      if (sum > width_avail && sum > 0) {
        int n0 = (int)((long long)btn_w[0] * width_avail / sum);

        if (n0 < 1)
          n0 = 1;
        if (n0 >= width_avail)
          n0 = width_avail - 1;
        if (n0 < 1)
          n0 = 1;
        btn_w[0] = n0;
        btn_w[1] = width_avail - n0;
        if (btn_w[1] < 1) {
          btn_w[1] = 1;
          btn_w[0] = width_avail - 1;
          if (btn_w[0] < 1)
            btn_w[0] = 1;
        }
      }
    }
    g->text_x = inner_x0 + marker_sz + gap;
    g->text_w = inner_x1 - g->text_x;
    if (g->text_w < 0)
      g->text_w = 0;
    g->btn_x0[0] = inner_x0;
    g->btn_x1[0] = inner_x0 + btn_w[0];
    g->btn_x0[1] = g->btn_x1[0] + btn_gap;
    g->btn_x1[1] = g->btn_x0[1] + btn_w[1];
    if (g->btn_x1[1] > inner_x1) {
      g->btn_x1[1] = inner_x1;
      g->btn_x0[1] = g->btn_x1[1] - btn_w[1];
      if (g->btn_x0[1] < g->btn_x1[0])
        g->btn_x0[1] = g->btn_x1[0];
    }
  }
  else {
    int reserve = marker_sz + gap + gap;
    int max_btns = avail_w - reserve;
    int min_text = 2 * cell;

    if (max_btns < 2)
      max_btns = 2;
    if (avail_w - reserve - max_btns > min_text)
      min_text = avail_w - reserve - max_btns;
    if (max_btns > avail_w - reserve - min_text)
      max_btns = avail_w - reserve - min_text;
    if (max_btns < 2)
      max_btns = 2;
    if (total_btn > max_btns) {
      int width_avail = max_btns - btn_gap;
      int sum = btn_w[0] + btn_w[1];

      if (width_avail < 2) {
        btn_gap = 0;
        width_avail = max_btns;
      }
      if (width_avail < 2)
        width_avail = 2;
      if (sum > width_avail && sum > 0) {
        int n0 = (int)((long long)btn_w[0] * width_avail / sum);

        if (n0 < 1)
          n0 = 1;
        if (n0 >= width_avail)
          n0 = width_avail - 1;
        if (n0 < 1)
          n0 = 1;
        btn_w[0] = n0;
        btn_w[1] = width_avail - n0;
        if (btn_w[1] < 1) {
          btn_w[1] = 1;
          btn_w[0] = width_avail - 1;
          if (btn_w[0] < 1)
            btn_w[0] = 1;
        }
      }
    }
    g->btn_x1[1] = inner_x1;
    g->btn_x0[1] = g->btn_x1[1] - btn_w[1];
    g->btn_x1[0] = g->btn_x0[1] - btn_gap;
    g->btn_x0[0] = g->btn_x1[0] - btn_w[0];
    if (g->btn_x0[0] < inner_x0) {
      g->btn_x0[0] = inner_x0;
      g->btn_x1[0] = inner_x0 + btn_w[0];
      g->btn_x0[1] = g->btn_x1[0] + btn_gap;
      g->btn_x1[1] = g->btn_x0[1] + btn_w[1];
      if (g->btn_x1[1] > inner_x1)
        g->btn_x1[1] = inner_x1;
    }
    g->text_x = inner_x0 + marker_sz + gap;
    g->text_w = g->btn_x0[0] - gap - g->text_x;
    if (g->text_w < 0)
      g->text_w = 0;
  }

  if (rows > content_rows)
    rows = content_rows;
  if (rows < 1)
    rows = 1;
  g->visible = 1;
  g->kind = kind;
  g->rows = rows;
  g->pane_index = 0;
  g->pane_x0 = pane_x0;
  g->pane_y0 = pane_y0;
  g->pane_x1 = pane_x1;
  g->pane_y1 = pane_y1;
  g->content_y0 = content_y0;
  g->content_y1 = content_y1;
  g->box_x0 = box_x0;
  g->box_x1 = box_x1;
  g->box_y0 = content_y0;
  g->box_y1 = content_y0 + rows * line_h;
  if (g->box_y1 > content_y1)
    g->box_y1 = content_y1;
  if (g->box_y1 <= g->box_y0)
    return 0;
  g->accent_x0 = box_x0;
  g->accent_x1 = box_x0 + accent;
  if (g->accent_x1 > box_x1)
    g->accent_x1 = box_x1;
  g->border_y0 = g->box_y0;
  g->border_y1 = g->box_y0 + border;
  if (g->border_y1 > g->box_y1)
    g->border_y1 = g->box_y1;
  g->marker_x0 = inner_x0;
  g->marker_x1 = inner_x0 + marker_sz;
  if (g->marker_x1 > inner_x1)
    g->marker_x1 = inner_x1;
  text_row_h = line_h;
  if (rows == 1 && g->box_y1 - g->box_y0 < text_row_h)
    text_row_h = g->box_y1 - g->box_y0;
  g->marker_y0 = g->box_y0 + border +
                 host_disk_popup_max_int(0, (text_row_h - border - marker_sz) / 2);
  g->marker_y1 = g->marker_y0 + marker_sz;
  if (g->marker_y1 > g->box_y0 + text_row_h)
    g->marker_y1 = g->box_y0 + text_row_h;
  if (g->marker_y1 <= g->marker_y0) {
    g->marker_y0 = g->box_y0 + border;
    g->marker_y1 = g->marker_y0 + 1;
    if (g->marker_y1 > g->box_y1)
      g->marker_y1 = g->box_y1;
  }
  g->text_y = g->box_y0;
  g->text_h = text_row_h;
  g->text_rows = rows > 1 ? 2 : 1;
  ascent = h->ascent_px > 0 ? h->ascent_px : line_h * 3 / 4;
  btn_row_y = rows > 1 ? g->box_y0 + line_h : g->box_y0 + border;
  {
    int row_avail_h = (rows > 1 ? (g->box_y1 - btn_row_y)
                                : (g->box_y1 - btn_row_y));

    if (row_avail_h < 1)
      row_avail_h = 1;
    btn_h = line_h - border - 2 * s;
    if (btn_h < row_avail_h - 2)
      btn_h = row_avail_h - 2;
    if (btn_h > row_avail_h)
      btn_h = row_avail_h;
    if (btn_h < 1)
      btn_h = 1;
    {
      int by0 = btn_row_y + (row_avail_h - btn_h) / 2;

      if (by0 < btn_row_y)
        by0 = btn_row_y;
      g->btn_y0[0] = by0;
      g->btn_y0[1] = by0;
      g->btn_y1[0] = by0 + btn_h;
      g->btn_y1[1] = by0 + btn_h;
      if (g->btn_y1[0] > g->box_y1)
        g->btn_y1[0] = g->box_y1;
      if (g->btn_y1[1] > g->box_y1)
        g->btn_y1[1] = g->box_y1;
    }
  }
  (void)ascent;
  g->btn_count = 2;
  g->btn_action[0] = 0;
  g->btn_action[1] = 1;
  snprintf(g->btn_label[0], sizeof(g->btn_label[0]), "%s", label0);
  snprintf(g->btn_label[1], sizeof(g->btn_label[1]), "%s", label1);
  snprintf(g->btn_state[0], sizeof(g->btn_state[0]), "%s", "revert");
  snprintf(g->btn_state[1], sizeof(g->btn_state[1]), "%s",
           kind ? "reload" : "overwrite");
  for (i = 0; i < 2; i++) {
    if (g->btn_x1[i] < g->btn_x0[i])
      g->btn_x1[i] = g->btn_x0[i];
    if (g->btn_x0[i] < box_x0)
      g->btn_x0[i] = box_x0;
    if (g->btn_x1[i] > box_x1)
      g->btn_x1[i] = box_x1;
    if (g->btn_x1[i] <= g->btn_x0[i])
      g->btn_x1[i] = g->btn_x0[i] + 1;
    if (g->btn_y1[i] <= g->btn_y0[i])
      g->btn_y1[i] = g->btn_y0[i] + 1;
  }
  if (p) {
    if (p->id)
      snprintf(g->pane, sizeof(g->pane), "%s", p->id);
    if (p->view)
      snprintf(g->view, sizeof(g->view), "%s", p->view);
  }
  if (ae->id && !g->view[0])
    snprintf(g->view, sizeof(g->view), "%s", ae->id);
  if (ae->buffer_name && ae->buffer_name[0])
    snprintf(g->buffer, sizeof(g->buffer), "%.255s", ae->buffer_name);
  else if (ae->title)
    snprintf(g->buffer, sizeof(g->buffer), "%.255s", ae->title);
  return 1;
}

int host_disk_popup_pane_geom(const Host *h, const ServiceView *v,
                              const ServicePane *p, HostDiskPopupGeom *g) {
  const ServiceViewEntry *ae;
  int s;
  int W;
  int x0;
  int y0;
  int x1;
  int y1;
  int content_y0;
  int content_rows;
  int i;
  int ok;

  if (!h || !v || !p || !g)
    return 0;
  if (p->cols <= 0 || p->rows <= 0)
    return 0;
  ae = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (!host_disk_popup_eligible(ae))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width > 0 ? h->width * s : p->x + p->cols;
  if (W <= 0)
    return 0;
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
  if (y1 > h->status_top && h->status_top > y0)
    y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return 0;
  content_rows = host_pane_render_rows(h, p);
  content_y0 = y0 + host_modeline_row_height(h);
  if (content_y0 > y1)
    content_y0 = y1;
  if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind) &&
      p == host_confirm_pane(h)) {
    int shift = host_confirm_shift_rows(h, p);

    content_y0 += shift * h->line_h;
    content_rows -= shift;
    if (content_rows < 1)
      content_rows = 1;
  }
  else if (host_prompt_inline_goto_line(h) &&
           p == service_active_pane(v)) {
    content_y0 += h->line_h;
    content_rows -= 1;
    if (content_rows < 1)
      content_rows = 1;
  }
  if (content_rows < 1)
    return 0;
  ok = host_disk_popup_layout(h, ae, p, x0, y0, x1, y1, content_y0,
                              content_rows, g);
  if (!ok)
    return 0;
  g->pane_index = 0;
  for (i = 0; i < v->n_panes; i++) {
    if (&v->panes[i] == p) {
      g->pane_index = i;
      break;
    }
  }
  g->focused = p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0;
  return 1;
}

int host_disk_popup_local_geom(const Host *h, HostDiskPopupGeom *g) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  int s;
  int W;
  int x0;
  int x1;
  int y0;
  int y1;
  int content_y0;
  int content_rows;
  int shift_rows = 0;
  int ok;

  if (!h || !g || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes > 0)
    return 0;
  ae = service_active_entry(v);
  if (!host_disk_popup_eligible(ae))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width > 0 ? h->width * s : 0;
  if (W <= 0 || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  x0 = h->margin_px;
  x1 = W - h->margin_px;
  if (h->assist.visible && h->assist.sep_x0 > x0 &&
      h->assist.sep_x0 < x1)
    x1 = h->assist.sep_x0;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return 0;
  content_y0 = y0 + host_modeline_row_height(h);
  content_rows = host_local_content_rows(h);
  if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind))
    shift_rows = host_confirm_shift_rows(h, NULL);
  else if (host_prompt_inline_goto_line(h))
    shift_rows = 1;
  if (shift_rows > 0) {
    content_y0 += shift_rows * h->line_h;
    content_rows -= shift_rows;
    if (content_rows < 1)
      content_rows = 1;
  }
  ok = host_disk_popup_layout(h, ae, NULL, x0, y0, x1, y1, content_y0,
                              content_rows, g);
  if (!ok)
    return 0;
  g->focused = 1;
  g->pane[0] = '\0';
  if (ae->id)
    snprintf(g->view, sizeof(g->view), "%s", ae->id);
  return 1;
}

void host_disk_popup_draw_geom(Host *h, ShmBuffer *b,
                               const HostDiskPopupGeom *g) {
  const HostPalette *pal;
  HostColor bg;
  HostColor accent;
  HostColor fg;
  HostColor btn_bg;
  HostColor btn_hover_bg;
  int s;
  int line_h;
  int ascent;
  int cell;
  int bx;
  int by;
  int i;

  if (!h || !b || !g || !g->visible)
    return;
  pal = host_palette(h);
  if (!pal)
    return;
  s = h->scale > 0 ? h->scale : 1;
  line_h = h->line_h > 0 ? h->line_h : 1;
  ascent = h->ascent_px > 0 ? h->ascent_px : line_h * 3 / 4;
  cell = (int)llround(h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s);
  if (cell < 1)
    cell = 1;
  bg = pal->diff_del_bg;
  accent = pal->dir_link_broken;
  if (accent.r == 0 && accent.g == 0 && accent.b == 0)
    accent = pal->syntax[SYN_ERROR];
  fg = pal->text_emph;
  btn_bg = pal->status_bg;
  btn_hover_bg = pal->overlay_selected_bg;
  bx = (int)floor(h->pointer_x * (double)s);
  by = (int)floor(h->pointer_y * (double)s);
  if (g->box_x1 <= g->box_x0 || g->box_y1 <= g->box_y0)
    return;
  buf_fill_color(b, g->box_x0, g->box_y0, g->box_x1, g->box_y1, bg);
  if (g->border_y1 > g->border_y0)
    buf_fill_color(b, g->box_x0, g->border_y0, g->box_x1, g->border_y1,
                   accent);
  if (g->accent_x1 > g->accent_x0)
    buf_fill_color(b, g->accent_x0, g->box_y0, g->accent_x1, g->box_y1,
                   accent);
  if (g->marker_x1 > g->marker_x0 && g->marker_y1 > g->marker_y0) {
    int mw = g->marker_x1 - g->marker_x0;
    int mh = g->marker_y1 - g->marker_y0;
    double pen_x = (double)g->marker_x0 + ((double)mw - (double)cell) / 2.0;
    double baseline = (double)g->marker_y0 +
                      ((double)mh + (double)ascent) / 2.0;

    buf_fill_color(b, g->marker_x0, g->marker_y0, g->marker_x1,
                   g->marker_y1, accent);
    if (pen_x < (double)g->marker_x0)
      pen_x = (double)g->marker_x0;
    draw_text_run_scaled(h, b, "!", 1, pen_x, baseline, 1.0, 1,
                         g->marker_x0, g->marker_y0, g->marker_x1,
                         g->marker_y1, bg);
  }
  if (g->text_w > 0 && g->text_h > 0 &&
      g->text_y + g->text_h > g->content_y0) {
    int ty0 = g->text_y + g->border_y1 - g->border_y0;
    int ty1 = g->text_y + g->text_h;

    if (ty0 < g->box_y0)
      ty0 = g->box_y0;
    if (ty1 > g->box_y1)
      ty1 = g->box_y1;
    if (ty1 > ty0)
      draw_text_run(h, b, HOST_DISK_POPUP_TEXT, strlen(HOST_DISK_POPUP_TEXT),
                    (double)g->text_x, (double)g->text_y + (double)ascent,
                    g->text_x, ty0, g->text_x + g->text_w, ty1, fg, 0);
  }
  for (i = 0; i < g->btn_count && i < 2; i++) {
    int x0 = g->btn_x0[i];
    int y0 = g->btn_y0[i];
    int x1 = g->btn_x1[i];
    int y1 = g->btn_y1[i];
    int hovered;
    int bw;
    int cols;
    int lw;
    double tx;
    double baseline;
    const char *label = g->btn_label[i];

    if (x1 <= x0 || y1 <= y0)
      continue;
    hovered = h->pointer_in && bx >= x0 && bx < x1 && by >= y0 && by < y1;
    bw = s > 0 ? s : 1;
    buf_fill_color(b, x0, y0, x1, y1,
                   hovered ? btn_hover_bg : btn_bg);
    buf_fill_color(b, x0, y0, x1, y0 + bw, accent);
    if (y1 - bw > y0)
      buf_fill_color(b, x0, y1 - bw, x1, y1, accent);
    buf_fill_color(b, x0, y0, x0 + bw, y1, accent);
    if (x1 - bw > x0)
      buf_fill_color(b, x1 - bw, y0, x1, y1, accent);
    cols = display_width_segment(label, strlen(label), NULL);
    lw = cols * cell;
    tx = (double)x0 + ((double)(x1 - x0) - (double)lw) / 2.0;
    if (tx < (double)(x0 + bw))
      tx = (double)(x0 + bw);
    baseline = (double)y0 + ((double)(y1 - y0) + (double)ascent) / 2.0;
    draw_text_run(h, b, label, strlen(label), tx, baseline, x0 + bw,
                  y0 + bw, x1 - bw > x0 + bw ? x1 - bw : x1,
                  y1 - bw > y0 + bw ? y1 - bw : y1, fg, 0);
  }
}

/* ---------- todo 167: Bred-style column indicator overlay (`C<col>`) ----- */
int host_column_indicator_geom(int clip_x0, int clip_y0, int clip_x1,
                               int clip_y1, double cell_w, int line_h,
                               int scale, int display_col,
                               HostColumnIndicatorGeom *g) {
  int s = scale > 0 ? scale : 1;
  int col;
  int cell_px;
  int pad;
  int box_w;
  int box_h;

  if (!g)
    return 0;
  memset(g, 0, sizeof(*g));
  col = display_col < 0 ? 0 : display_col;
  g->col = col;
  snprintf(g->text, sizeof(g->text), "C%d", col);
  g->text_cols = display_width_segment(g->text, strlen(g->text), NULL);
  if (g->text_cols < 1)
    g->text_cols = 1;
  g->border = s;
  if (cell_w <= 0.0 || line_h < 1 || clip_x1 <= clip_x0 || clip_y1 <= clip_y0)
    return 0;
  cell_px = (int)llround(cell_w);
  if (cell_px < 1)
    cell_px = 1;
  pad = 2 * s;
  box_w = g->text_cols * cell_px + 2 * pad;
  box_h = line_h;
  /* Hide rather than clip/overlap on narrow or tiny content rects. */
  if (box_w <= 0 || box_w > clip_x1 - clip_x0 || box_h > clip_y1 - clip_y0)
    return 0;
  g->content_x0 = clip_x0;
  g->content_y0 = clip_y0;
  g->content_x1 = clip_x1;
  g->content_y1 = clip_y1;
  g->box_x0 = clip_x1 - box_w;
  g->box_y0 = clip_y0;
  g->box_x1 = clip_x1;
  g->box_y1 = clip_y0 + box_h;
  g->text_x = g->box_x0 + pad;
  g->text_y = g->box_y0;
  g->text_w = g->text_cols * cell_px;
  g->text_h = box_h;
  g->visible = 1;
  return 1;
}


/* Code buffers keep their own horizontal pad inside the full-width pane,
 * including before the vertical scrollbar, so wrapped content and role boxes
 * have matching left/right breathing room. Other panes only reserve the
 * scrollbar gutter. */
int host_code_right_padded_text_x1(const Host *h,
                                   const ServiceViewEntry *ae,
                                   int text_x0, int x1, int has_v) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int text_x1 = x1;

  if (has_v)
    text_x1 -= SCROLLBAR_W_LOGICAL * s;
  if (text_x1 < text_x0 + s)
    return x1;
  if (ae && ae->kind && strcmp(ae->kind, "external-stream") == 0) {
    int right_pad = HOST_CODE_PANE_PAD_PX * s;

    if (text_x1 - right_pad > text_x0 + s)
      text_x1 -= right_pad;
  }
  return text_x1;
}

/* Outer right edge of a Code message box: mirror the left box inset inside
 * the pane pad, and stay left of the scrollbar gutter when one is present. */
static int host_code_box_right_x1(const Host *h, int text_x0, int text_x1,
                                  int x1) {
  int s = h && h->scale > 0 ? h->scale : 1;

  if (text_x1 > text_x0)
    return text_x1 - (HOST_CODE_BOX_INSET_PX - HOST_CODE_PANE_PAD_PX) * s;
  return x1 - HOST_CODE_BOX_INSET_PX * s;
}

static void host_fill_color_clipped(ShmBuffer *b, int x0, int y0, int x1,
                                    int y1, int clip_x0, int clip_x1,
                                    HostColor color) {
  if (x0 < clip_x0)
    x0 = clip_x0;
  if (x1 > clip_x1)
    x1 = clip_x1;
  if (x1 > x0 && y1 > y0)
    buf_fill_color(b, x0, y0, x1, y1, color);
}

int host_column_indicator_service_pane_geom(const Host *h,
                                            const ServiceView *v,
                                            const ServicePane *p,
                                            int width_px,
                                            HostColumnIndicatorGeom *g) {
  const ServiceViewEntry *ae;
  HostScrollbarGeom gv;
  int s;
  int x0, y0, x1, y1;
  int focused;
  int content_rows;
  int content_y0;
  int content_bottom;
  int gutter_left;
  int gutter_right;
  int gutter_cols;
  int gutter_lines;
  int text_x0;
  int text_x1;
  int has_v = 0;
  int pane_total;
  int col0;

  if (!g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (!h || !v || !p)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  focused = p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0;
  g->focused = focused;
  if (p->cols <= 0 || p->rows <= 0)
    return 0;
  if (width_px <= 0)
    width_px = h->width * s;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  x1 = h->margin_px + (int)llround((double)(p->x + p->cols) * h->cell_w);
  y1 = h->content_top + (p->y + p->rows) * h->line_h;
  if (x0 < 0)
    x0 = 0;
  if (x1 > width_px)
    x1 = width_px;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return 0;
  ae = p->view ? service_view_find_entry(v, p->view) : NULL;
  /* Hidden for non-editable surfaces, output views, special/utility panes,
   * and unfocused panes. */
  if (!focused || !ae || !host_entry_is_editable(ae) ||
      host_entry_is_output(ae) || host_entry_is_dir(ae) ||
      host_entry_is_code(ae) || host_entry_is_markdown(ae) ||
      host_entry_is_processes(ae) ||
      host_utility_view_visible_on_pane(h, p) ||
      host_special_pane_builtin_kind(h, p) != HOST_SPECIAL_VIEW_NONE ||
      host_special_on_active_pane(h) || host_utility_on_active_pane(h))
    return 0;
  content_rows = host_pane_render_rows(h, p);
  if (content_rows < 1)
    return 0;
  content_y0 = y0 + host_modeline_row_height(h);
  if (content_y0 > y1)
    content_y0 = y1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0)
    return 0;
  gutter_left = x0 + 4 * s;
  gutter_right = gutter_left;
  if (ae && host_entry_is_text_editable(ae)) {
    gutter_lines = host_entry_line_count_for_gutter((Host *)h, ae);
    gutter_cols = host_gutter_cols_for_line_count(gutter_lines);
    gutter_right = gutter_left +
        (int)llround((double)gutter_cols * h->cell_w);
    if (gutter_right > x1)
      gutter_right = x1;
    text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
    if (text_x0 > x1)
      text_x0 = x1;
    if (text_x0 <= gutter_right && gutter_right < x1)
      text_x0 = gutter_right;
  }
  else
    text_x0 = x0 + 4 * s;
  memset(&gv, 0, sizeof(gv));
  pane_total = service_entry_line_count(ae);
  if (pane_total > 0 && content_y0 < y1)
    has_v = host_sb_v_geom(s, x0, content_y0, x1, y1, pane_total,
                           content_rows, p->first_line, 0, 0, &gv);
  text_x1 = host_code_right_padded_text_x1(h, ae, text_x0, x1, has_v);
  col0 = host_service_cursor_display_col((Host *)h, v, ae, NULL, NULL, NULL);
  if (col0 < 0)
    col0 = 0;
  host_column_indicator_geom(text_x0, content_y0, text_x1, content_bottom,
                             h->cell_w, h->line_h, s, col0, g);
  g->focused = focused;
  return g->visible;
}


int host_column_indicator_local_geom(const Host *h, int width_px,
                                     HostColumnIndicatorGeom *g) {
  const ServiceView *v = NULL;
  const ServiceViewEntry *ae = NULL;
  const char *text = NULL;
  int s;
  int line = 0;
  int col0 = 0;
  int gutter_cols;
  int gutter_left;
  int text_x0;
  int text_x1;
  int x0;
  int x1;
  int content_y0;
  int content_bottom;
  int local_rows;
  int total = 0;
  int has_v = 0;
  HostScrollbarGeom gv;

  if (!g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (!h)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  if (width_px <= 0)
    width_px = h->width * s;
  g->focused = 1;
  if (h->special.active || h->man.active || host_options_active(h) ||
      host_utility_on_active_pane(h) || host_special_on_active_pane(h))
    return 0;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v || v->n_panes != 0 || !v->has_buffer)
      return 0;
    ae = service_active_entry(v);
    if (ae && !host_entry_is_editable(ae))
      return 0;
    col0 = host_service_cursor_display_col((Host *)h, v, ae, NULL, NULL,
                                           NULL);
    gutter_cols = host_service_local_gutter_cols(h, v);
    if (h->windowed_on && ae)
      total = service_entry_line_count(ae);
    else if (v->has_buffer_text && v->buffer_text)
      total = count_lines(v->buffer_text, strlen(v->buffer_text));
    else
      total = v->n_visible;
  }
  else {
    if (!h->core || slice_current_index(h->core) < 0)
      return 0;
    core_cursor_line_col(h, &line, &col0);
    gutter_cols = host_core_gutter_cols(h);
    text = slice_current_text(h->core);
    total = count_lines(text ? text : "", text ? strlen(text) : 0);
  }
  if (col0 < 0)
    col0 = 0;
  content_y0 = host_local_content_y0(h) + HOST_MODELINE_EXTRA_Y * s;
  local_rows = host_local_content_rows(h);
  content_bottom = content_y0 + local_rows * h->line_h;
  if (content_bottom > h->status_top)
    content_bottom = h->status_top;
  if (content_bottom <= content_y0)
    return 0;
  x0 = h->margin_px;
  x1 = width_px - h->margin_px;
  if (x1 <= x0)
    return 0;
  gutter_left = h->margin_px;
  text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
  memset(&gv, 0, sizeof(gv));
  if (total > 0 && content_y0 < h->status_top)
    has_v = host_sb_v_geom(s, x0, content_y0, x1, h->status_top, total,
                           local_rows, h->scroll_top, 0, 0, &gv);
  text_x1 = host_code_right_padded_text_x1(h, NULL, text_x0, x1, has_v);
  host_column_indicator_geom(text_x0, content_y0, text_x1, content_bottom,
                             h->cell_w, h->line_h, s, col0, g);
  g->focused = 1;
  return g->visible;
}


void host_draw_column_indicator(Host *h, ShmBuffer *b,
                                const HostColumnIndicatorGeom *g) {
  const HostPalette *pal;
  int bw;
  int cx0, cy0, cx1, cy1;
  int lx1;
  int by0;
  int tx0, tx1, ty0, ty1;
  double baseline;

  if (!h || !b || !g || !g->visible)
    return;
  if (g->box_x1 <= g->box_x0 || g->box_y1 <= g->box_y0)
    return;
  pal = host_palette(h);
  if (!pal)
    return;
  /* Bred `.bred-head-end` parity: fill (overlay_bg/status_bg), accent border
   * on left+bottom only (top/right omitted), emphasis foreground text. */
  buf_fill_color(b, g->box_x0, g->box_y0, g->box_x1, g->box_y1,
                 pal->overlay_bg);
  bw = g->border > 0 ? g->border : 1;
  cx0 = g->box_x0 > g->content_x0 ? g->box_x0 : g->content_x0;
  cy0 = g->box_y0 > g->content_y0 ? g->box_y0 : g->content_y0;
  cx1 = g->box_x1 < g->content_x1 ? g->box_x1 : g->content_x1;
  cy1 = g->box_y1 < g->content_y1 ? g->box_y1 : g->content_y1;
  if (cx1 <= cx0 || cy1 <= cy0)
    return;
  lx1 = cx0 + bw;
  if (lx1 > cx1)
    lx1 = cx1;
  buf_fill_color(b, cx0, cy0, lx1, cy1, pal->overlay_border);
  by0 = cy1 - bw;
  if (by0 < cy0)
    by0 = cy0;
  buf_fill_color(b, cx0, by0, cx1, cy1, pal->overlay_border);
  tx0 = g->text_x;
  if (tx0 < cx0 + bw)
    tx0 = cx0 + bw;
  tx1 = tx0 + g->text_w;
  if (tx1 > cx1)
    tx1 = cx1;
  ty0 = cy0;
  ty1 = by0;
  if (ty1 > cy1)
    ty1 = cy1;
  if (tx1 > tx0 && ty1 > ty0 && g->text[0]) {
    baseline = (double)g->box_y0 +
               (double)(h->ascent_px > 0 ? h->ascent_px : h->line_h * 3 / 4);
    draw_text_run(h, b, g->text, strlen(g->text), (double)tx0, baseline,
                  tx0, ty0, tx1, ty1, pal->text_emph, 0);
  }
}


static int host_code_kind_is_meta(const char *kind) {
  size_t n;

  if (!kind)
    return 0;
  n = strlen(kind);
  return n > 5 && strcmp(kind + n - 5, "-meta") == 0;
}

/* Bred --clr-nb3 (palette red/error accent) colours Code agent and model
 * identifiers so the active build/plan and model stand out in the header,
 * under-bar and assistant metadata. */
static HostColor host_code_nb3_color(const HostPalette *pal) {
  return pal->syntax[SYN_ERROR];
}

static void host_code_model_text(const ServiceViewEntry *e, char *out,
                                 size_t cap) {
  const char *model;
  const char *variant;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!e)
    return;
  model = e->model && e->model[0] ? e->model : "";
  if (!model[0])
    return;
  variant = e->variant && e->variant[0] &&
            strcmp(e->variant, "default") != 0
                ? e->variant : "";
  if (variant[0])
    snprintf(out, cap, "%s:%s", model, variant);
  else
    snprintf(out, cap, "%s", model);
}

/* Contiguous run of Code rows with `kind` around `li`, and the widest rendered
 * line in that run. Bred message boxes wrap their text, so short user/
 * assistant/reasoning messages get compact content-sized highlights instead
 * of full-width bars. Callers cache the block bounds/width while drawing a
 * pane so an N-line block is scanned once per frame rather than N times. */
static void host_code_block_bounds(const ServiceViewEntry *ae, int li,
                                  const char *kind, int *lo_out,
                                  int *hi_out) {
  int lo = li;
  int hi = li;
  int total = host_code_row_count(ae);

  if (kind && kind[0]) {
    while (lo > 0) {
      const char *k = host_code_line_kind(ae, lo - 1);

      if (!k || strcmp(k, kind) != 0)
        break;
      lo--;
    }
    while (hi + 1 < total) {
      const char *k = host_code_line_kind(ae, hi + 1);

      if (!k || strcmp(k, kind) != 0)
        break;
      hi++;
    }
  }
  *lo_out = lo;
  *hi_out = hi;
}

static int host_code_block_max_cols(Host *h, const ServiceViewEntry *ae,
                                    int lo, int hi) {
  int maxc = 0;
  int i;

  for (i = lo; i <= hi; i++) {
    const char *ln = host_entry_line_for_render(h, ae, i);
    int c;

    if (!ln)
      continue;
    c = display_width_segment(ln, strlen(ln), NULL);
    if (c > maxc)
      maxc = c;
  }
  return maxc;
}

static void host_code_format_ts(int64_t ms, int full, char *out,
                                size_t cap) {
  time_t tt = ms > 0 ? (time_t)(ms / 1000) : time(NULL);
  struct tm tmv;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!localtime_r(&tt, &tmv))
    return;
  if (full)
    snprintf(out, cap, "%04d-%02d-%02d %02d:%02d:%02d",
             tmv.tm_year + 1900, tmv.tm_mon + 1, tmv.tm_mday,
             tmv.tm_hour, tmv.tm_min, tmv.tm_sec);
  else
    snprintf(out, cap, "%02dh%02d:%02d",
             tmv.tm_hour, tmv.tm_min, tmv.tm_sec);
}

/* Bred Code message metadata footer/date line is 0.9rem (90% of the buffer
 * font); keep the shared geometry/hit math in one helper so tests can assert
 * it directly. */
double host_code_meta_font_scale(void) {
  return 0.9;
}

int host_code_meta_font_px(const Host *h) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int base = h && h->opt.size_px > 0 ? h->opt.size_px : 16;

  return (int)llround((double)base * (double)s *
                      host_code_meta_font_scale());
}

/* Display columns for Code labels containing Bred's ⚡ (U+26A1). The host
 * wide-glyph table counts 2600..27bf as 2 cells, but DejaVu Sans Mono draws
 * U+26A1 with one monospace advance, so account for that when aligning. */
static int host_code_text_cols(const char *s) {
  int cols = display_width_segment(s, strlen(s), NULL);
  const char *p = s ? s : "";

  while ((p = strstr(p, HOST_CODE_AGENT_GLYPH)) != NULL) {
    if (cols > 0)
      cols--;
    p += 3;
  }
  return cols;
}

/* Shared layout for a Code metadata/date row (`user-meta`, `text-meta`,
 * `reasoning-meta`) used by drawing and timestamp-only hover hit-testing. */
typedef struct {
  int is_user;
  int is_reason;
  int is_sub;
  int pending;
  double scale;
  char tbuf[80];
  char line[512];
  char model[256];
  int line_cols;
  double line_x;
  double date_x0;
  double date_x1;
  double model_x;
  int has_model;
} HostCodeMetaLayout;

/* Resolve the historical agent label shown on a Code user-meta row. The
 * per-message row value wins over the live session agent; legacy rows/entries
 * without a stored value keep the old entry-agent fallback (else "build"). */
int host_code_meta_agent_text(const ServiceViewEntry *ae,
                              const ServiceRow *row, char *out, size_t cap) {
  const char *agent = NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (row && row->agent && row->agent[0])
    agent = row->agent;
  else if (ae && ae->agent && ae->agent[0])
    agent = ae->agent;
  if (!agent)
    return 0;
  snprintf(out, cap, "%s", agent);
  return 1;
}

static void host_code_meta_layout(const Host *h, const ServiceViewEntry *ae,
                                  const ServiceRow *row, const char *kind,
                                  int text_x0, int text_x1, int x0, int x1,
                                  int s, HostCodeMetaLayout *l) {
  memset(l, 0, sizeof(*l));
  (void)x0;
  l->is_user = kind && strcmp(kind, "user-meta") == 0;
  l->is_reason = kind && strcmp(kind, "reasoning-meta") == 0;
  l->is_sub = ae && ae->surface &&
              strcmp(ae->surface, "code-subagent") == 0;
  l->pending = row && row->pending;
  l->scale = host_code_meta_font_scale();
  host_code_format_ts(row ? row->time : 0, 0, l->tbuf, sizeof(l->tbuf));
  if (l->is_user) {
    char agent[128];
    char prefix[256];
    int tw, right, pcols;

    if (!host_code_meta_agent_text(ae, row, agent, sizeof(agent)))
      snprintf(agent, sizeof(agent), "%s", "build");
    if (l->pending)
      snprintf(prefix, sizeof(prefix), HOST_CODE_PENDING_GLYPH " "
               HOST_CODE_AGENT_GLYPH "%s  ", agent);
    else
      snprintf(prefix, sizeof(prefix), HOST_CODE_AGENT_GLYPH "%s  ", agent);
    snprintf(l->line, sizeof(l->line), "%s%s", prefix, l->tbuf);
    tw = host_code_text_cols(l->line);
    l->line_cols = tw;
    right = host_code_box_right_x1(h, text_x0, text_x1, x1);
    right -= (HOST_CODE_ROLE_BORDER_PX + HOST_CODE_INNER_PAD_PX) * s;
    l->line_x = (double)right -
                (double)tw * h->cell_w * l->scale;
    if (l->line_x < (double)text_x0)
      l->line_x = (double)text_x0;
    pcols = host_code_text_cols(prefix);
    l->date_x0 = l->line_x + (double)pcols * h->cell_w * l->scale;
    l->date_x1 = l->line_x + (double)tw * h->cell_w * l->scale;
  } else {
    int tw = display_width_segment(l->tbuf, strlen(l->tbuf), NULL);

    snprintf(l->line, sizeof(l->line), "%s", l->tbuf);
    l->line_cols = tw;
    l->line_x = (double)text_x0;
    l->date_x0 = l->line_x;
    l->date_x1 = l->line_x + (double)tw * h->cell_w * l->scale;
    if (!l->is_reason) {
      if (row && row->model && row->model[0]) {
        const char *variant = row->variant && row->variant[0] &&
                              strcmp(row->variant, "default") != 0
                                  ? row->variant : "";
        if (variant[0])
          snprintf(l->model, sizeof(l->model), "%s:%s", row->model, variant);
        else
          snprintf(l->model, sizeof(l->model), "%s", row->model);
      } else {
        host_code_model_text(ae, l->model, sizeof(l->model));
      }
      if (l->model[0]) {
        l->model_x = l->date_x1 + 2.0 * h->cell_w;
        l->has_model = 1;
      }
    }
  }
  if (l->date_x0 < (double)text_x0)
    l->date_x0 = (double)text_x0;
  if (l->date_x1 > (double)text_x1)
    l->date_x1 = (double)text_x1;
  if (l->date_x1 < l->date_x0)
    l->date_x1 = l->date_x0;
}

static int host_code_meta_model_span(const Host *h,
                                     const HostCodeMetaLayout *l,
                                     int text_x0, int text_x1,
                                     double *out_x0, double *out_x1) {
  double x0, x1;
  int cols;

  if (out_x0)
    *out_x0 = 0.0;
  if (out_x1)
    *out_x1 = 0.0;
  if (!h || !l || !l->has_model || !l->model[0])
    return 0;
  cols = display_width_segment(l->model, strlen(l->model), NULL);
  if (cols <= 0)
    return 0;
  x0 = l->model_x;
  x1 = x0 + (double)cols * h->cell_w * l->scale;
  if (x0 < (double)text_x0)
    x0 = (double)text_x0;
  if (x1 > (double)text_x1)
    x1 = (double)text_x1;
  if (x1 <= x0)
    return 0;
  if (out_x0)
    *out_x0 = x0;
  if (out_x1)
    *out_x1 = x1;
  return 1;
}

/* Centered model label on the Code under-bar status row. Shared by drawing
 * and hover/click hit-testing; retry rows render retry text instead of the
 * model, so they expose no model span. */
typedef struct {
  int has_model;
  char model[256];
  int cols;
  double x0;
  double width;
} HostCodeStatusModelLayout;

static void host_code_status_model_layout(const Host *h,
                                          const ServiceViewEntry *ae,
                                          int x0, int x1, int text_x0,
                                          HostCodeStatusModelLayout *l) {
  memset(l, 0, sizeof(*l));
  if (!h || !ae || h->cell_w <= 0.0)
    return;
  if (ae->retry_attempt > 0)
    return;
  host_code_model_text(ae, l->model, sizeof(l->model));
  if (!l->model[0])
    return;
  l->cols = display_width_segment(l->model, strlen(l->model), NULL);
  if (l->cols <= 0)
    return;
  l->x0 = (double)x0 + (double)(x1 - x0) * 0.5 -
          (double)l->cols * h->cell_w * 0.5;
  if (l->x0 < (double)text_x0)
    l->x0 = (double)text_x0;
  l->width = (double)l->cols * h->cell_w;
  l->has_model = 1;
}

static int host_code_status_model_span(const Host *h,
                                       const ServiceViewEntry *ae,
                                       int text_x0, int text_x1, int x0,
                                       int x1, double *out_x0,
                                       double *out_x1) {
  HostCodeStatusModelLayout l;
  double sx0, sx1;

  if (out_x0)
    *out_x0 = 0.0;
  if (out_x1)
    *out_x1 = 0.0;
  host_code_status_model_layout(h, ae, x0, x1, text_x0, &l);
  if (!l.has_model)
    return 0;
  sx0 = l.x0;
  sx1 = l.x0 + l.width;
  if (sx0 < (double)text_x0)
    sx0 = (double)text_x0;
  if (sx1 > (double)text_x1)
    sx1 = (double)text_x1;
  if (sx1 <= sx0)
    return 0;
  if (out_x0)
    *out_x0 = sx0;
  if (out_x1)
    *out_x1 = sx1;
  return 1;
}

int host_code_model_span(const Host *h, const ServiceViewEntry *ae,
                         const ServiceRow *row, const char *kind,
                         int text_x0, int text_x1, int x0, int x1, int s,
                         double *out_x0, double *out_x1) {
  HostCodeMetaLayout l;

  if (kind && strcmp(kind, "status") == 0)
    return host_code_status_model_span(h, ae, text_x0, text_x1, x0, x1,
                                       out_x0, out_x1);
  if (!host_code_kind_is_meta(kind)) {
    if (out_x0)
      *out_x0 = 0.0;
    if (out_x1)
      *out_x1 = 0.0;
    return 0;
  }
  host_code_meta_layout(h, ae, row, kind, text_x0, text_x1, x0, x1, s, &l);
  return host_code_meta_model_span(h, &l, text_x0, text_x1, out_x0,
                                   out_x1);
}

enum {
  HOST_CODE_META_HOVER_NONE = 0,
  HOST_CODE_META_HOVER_DATE = 1,
  HOST_CODE_META_HOVER_MODEL = 2
};

/* Resolve a Code transcript hover to the timestamp or model span. Metadata
 * rows expose date + model spans; under-bar status rows expose only the
 * centered model span. The date/model spans are disjoint, date wins only on
 * its own text, and the model label is interactive only for main Code views
 * (subagent lanes stay blocked). */
static int host_code_meta_hover_hit(const Host *h, int *out_li,
                                    int64_t *out_time) {
  const ServiceView *v;
  int s, bx, by, W, i;

  if (out_li)
    *out_li = -1;
  if (out_time)
    *out_time = 0;
  if (!h || !h->svc || !h->pointer_in || h->line_h <= 0 ||
      h->cell_w <= 0.0)
    return HOST_CODE_META_HOVER_NONE;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return HOST_CODE_META_HOVER_NONE;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  W = h->width * s;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *e = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    int x0, x1, y0, y1, cy0, r, li, text_x0, text_x1, content_rows;
    int pane_total, has_v = 0;
    int is_meta, is_status;
    HostScrollbarGeom gv;
    const ServiceRow *row;
    HostCodeMetaLayout ml;
    double px, mx0, mx1;

    if (!e || !host_entry_is_code(e) || p->cols <= 0 || p->rows <= 0)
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
    if (bx < x0 || bx >= x1 || by < y0 || by >= y1)
      continue;
    cy0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    if (by < cy0 || by >= y1)
      return HOST_CODE_META_HOVER_NONE;
    r = (by - cy0) / h->line_h;
    content_rows = host_pane_content_rows(h, p);
    if (r < 0 || r >= content_rows || content_rows < 1)
      return HOST_CODE_META_HOVER_NONE;
    li = p->first_line + r;
    row = service_entry_row_at(e, li);
    if (!row || !row->kind)
      return HOST_CODE_META_HOVER_NONE;
    is_meta = host_code_kind_is_meta(row->kind);
    is_status = strcmp(row->kind, "status") == 0;
    if (!is_meta && !is_status)
      return HOST_CODE_META_HOVER_NONE;
    text_x0 = x0 + HOST_CODE_TEXT_OFFSET_PX * s;
    text_x1 = x1;
    pane_total = service_entry_line_count(e);
    memset(&gv, 0, sizeof(gv));
    if (pane_total > 0 && cy0 < y1)
      has_v = host_sb_v_geom(s, x0, cy0, x1, y1, pane_total, content_rows,
                             p->first_line, 0, 0, &gv);
    text_x1 = host_code_right_padded_text_x1(h, e, text_x0, x1, has_v);
    px = h->pointer_x * (double)s;
    if (is_status) {
      if (host_code_entry_model_switchable(e) &&
          host_code_status_model_span(h, e, text_x0, text_x1, x0, x1, &mx0,
                                      &mx1) &&
          px >= mx0 && px < mx1)
        return HOST_CODE_META_HOVER_MODEL;
      return HOST_CODE_META_HOVER_NONE;
    }
    host_code_meta_layout(h, e, row, row->kind, text_x0, text_x1, x0, x1,
                          s, &ml);
    if (px >= ml.date_x0 && px < ml.date_x1) {
      if (out_li)
        *out_li = li;
      if (out_time)
        *out_time = row->time;
      return HOST_CODE_META_HOVER_DATE;
    }
    if (host_code_entry_model_switchable(e) &&
        host_code_meta_model_span(h, &ml, text_x0, text_x1, &mx0, &mx1) &&
        px >= mx0 && px < mx1)
      return HOST_CODE_META_HOVER_MODEL;
    return HOST_CODE_META_HOVER_NONE;
  }
  return HOST_CODE_META_HOVER_NONE;
}

/* Only the timestamp text span gets the hover tooltip. */
static int host_code_time_hover_info(const Host *h, int *out_li,
                                     int64_t *out_time) {
  return host_code_meta_hover_hit(h, out_li, out_time) ==
         HOST_CODE_META_HOVER_DATE;
}

static int host_code_time_hover_row(const Host *h) {
  int li = -1;

  (void)host_code_time_hover_info(h, &li, NULL);
  return li;
}

int host_code_time_hover_at(const Host *h) {
  return host_code_time_hover_info(h, NULL, NULL);
}

int host_code_model_hover_at(const Host *h) {
  return host_code_meta_hover_hit(h, NULL, NULL) ==
         HOST_CODE_META_HOVER_MODEL;
}

static void host_code_draw_meta_row(Host *h, ShmBuffer *b,
                                    const ServiceViewEntry *ae,
                                    const ServiceRow *row, int li,
                                    const char *kind, double baseline,
                                    int text_x0, int text_x1, int x0, int x1,
                                    int row_y, int s) {
  const HostPalette *pal = host_palette(h);
  HostCodeMetaLayout l;
  HostColor accent;

  (void)li;
  host_code_meta_layout(h, ae, row, kind, text_x0, text_x1, x0, x1, s, &l);
  if (l.is_user)
    accent = l.is_sub ? pal->syntax[SYN_FUNCTION]
                      : pal->syntax[SYN_STRING];
  else
    accent = l.is_sub ? pal->syntax[SYN_KEYWORD]
                      : pal->syntax[SYN_FUNCTION];
  draw_text_run_scaled(h, b, l.line, strlen(l.line), l.line_x, baseline,
                       l.scale, 0, text_x0, row_y, text_x1,
                       row_y + h->line_h, accent);
  if (!l.is_user && l.has_model && l.model_x < (double)text_x1)
    draw_text_run_scaled(h, b, l.model, strlen(l.model), l.model_x, baseline,
                         l.scale, 0, text_x0, row_y, text_x1,
                         row_y + h->line_h, host_code_nb3_color(pal));
}

/* Pure Bred-style hover tooltip layout shared by drawing, geometry logs and
 * unit checks. Coordinates are physical pixels. Default anchors to the window
 * bottom-left; a positive right_edge anchors the same bottom-anchored box
 * flush to that edge (the hovered frame/pane right edge) so the bottom-left UI
 * stays unobscured without spilling past the frame into another pane. */
int host_hover_tooltip_layout(const char *kind, const char *text,
                              int font_px, int line_h, double cell_w,
                              int scale, int width, int height,
                              int right_edge, HostHoverTooltipGeom *g) {
  int s = scale > 0 ? scale : 1;
  int border = s;
  int pad = 8 * s;
  int cols, text_w, box_w, box_h;

  if (!g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (!text || !text[0] || line_h < 1 || cell_w <= 0.0 || width < 1 ||
      height < 1)
    return 0;
  cols = display_width_segment(text, strlen(text), NULL);
  if (cols < 1)
    cols = 1;
  text_w = (int)llround((double)cols * cell_w);
  box_w = text_w + 2 * (pad + border);
  if (box_w > width)
    box_w = width;
  box_h = line_h + 2 * (pad + border);
  if (box_h > height)
    box_h = height;
  g->visible = 1;
  g->kind = kind && strcmp(kind, "date") == 0 ? 1 : 0;
  snprintf(g->kind_name, sizeof(g->kind_name), "%s",
           kind && kind[0] ? kind : "tooltip");
  snprintf(g->text, sizeof(g->text), "%s", text);
  snprintf(g->log_text, sizeof(g->log_text), "%s", text);
  if (right_edge > 0) {
    if (right_edge > width)
      right_edge = width;
    g->x0 = right_edge - box_w;
    if (g->x0 < 0)
      g->x0 = 0;
    g->x1 = right_edge;
  }
  else {
    g->x0 = 0;
    g->x1 = box_w;
  }
  g->y0 = height - box_h;
  g->y1 = height;
  g->border = border;
  g->pad = pad;
  g->font_px = font_px;
  g->text_x = g->x0 + border + pad;
  g->text_y = g->y0 + border + pad;
  g->text_h = line_h;
  g->text_w = text_w;
  if (g->text_x + g->text_w > g->x1 - border)
    g->text_w = g->x1 - border - g->text_x;
  if (g->text_w < 0)
    g->text_w = 0;
  return 1;
}

/* Whether the pointer is within `margin` logical px of the bottom-left
 * anchored tooltip rect; if so the tooltip flips to the right edge so it does
 * not cover the bottom-left modeline/status area the pointer is near. */
static int host_hover_tooltip_near_left(const Host *h,
                                        const HostHoverTooltipGeom *g,
                                        int scale) {
  double margin, px, py;

  if (!h || !g || !g->visible)
    return 0;
  margin = 16.0 * (scale > 0 ? scale : 1);
  px = h->pointer_x * (scale > 0 ? scale : 1);
  py = h->pointer_y * (scale > 0 ? scale : 1);
  return px >= (double)g->x0 - margin && px <= (double)g->x1 + margin &&
         py >= (double)g->y0 - margin && py <= (double)g->y1 + margin;
}

/* Right edge (physical px) of the service pane/frame under the pointer; falls
 * back to the window edge for top-bar/status controls outside any pane. */
static int host_hover_tooltip_frame_right(const Host *h, int width) {
  const ServiceView *v;
  int s, bx, by, i;

  if (!h || !h->svc || h->line_h <= 0 || h->cell_w <= 0.0 || width < 1)
    return width;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return width;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)s);
  by = (int)(h->pointer_y * (double)s);
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    int x0, y0, x1, y1;

    if (p->cols <= 0 || p->rows <= 0)
      continue;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x0 < 0)
      x0 = 0;
    if (x1 > width)
      x1 = width;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    if (x1 <= x0 || y1 <= y0)
      continue;
    if (bx >= x0 && bx < x1 && by >= y0 && by < y1)
      return x1;
  }
  return width;
}

int host_hover_tooltip_geom(const Host *h, int width, int height,
                            HostHoverTooltipGeom *g) {
  int s, li;
  int64_t time_ms;
  char text[48];
  char cmd[384];
  char log_text[96];
  int overlay_blocked;
  int frame_right;

  if (g)
    memset(g, 0, sizeof(*g));
  if (!h || !g || !h->pointer_in || width < 1 || height < 1)
    return 0;
  if (h->adrag_active || h->pdrag_active || h->sel_drag_active ||
      h->testbuf.drag_active)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  frame_right = host_hover_tooltip_frame_right(h, width);
  overlay_blocked = h->host_prompt_active || host_context_menu_active(h) ||
                    host_special_on_active_pane(h) ||
                    host_utility_on_active_pane(h) || h->man.active ||
                    host_options_active(h) || host_test_buf_active(h);
  if (!overlay_blocked && h->svc &&
      host_code_time_hover_info(h, &li, &time_ms)) {
    host_code_format_ts(time_ms, 1, text, sizeof(text));
    if (host_hover_tooltip_layout(
            "date", text, h->opt.size_px > 0 ? h->opt.size_px * s : 16 * s,
            h->line_h, h->cell_w, s, width, height, 0, g)) {
      if (host_hover_tooltip_near_left(h, g, s))
        (void)host_hover_tooltip_layout(
            "date", text, h->opt.size_px > 0 ? h->opt.size_px * s : 16 * s,
            h->line_h, h->cell_w, s, width, height, frame_right, g);
      (void)li;
      return 1;
    }
  }
  if (host_hover_command_text(h, cmd, sizeof(cmd), log_text,
                              sizeof(log_text)) &&
      host_hover_tooltip_layout(
          "command", cmd,
          h->opt.size_px > 0 ? h->opt.size_px * s : 16 * s, h->line_h,
          h->cell_w, s, width, height, 0, g)) {
    if (host_hover_tooltip_near_left(h, g, s))
      (void)host_hover_tooltip_layout(
          "command", cmd,
          h->opt.size_px > 0 ? h->opt.size_px * s : 16 * s, h->line_h,
          h->cell_w, s, width, height, frame_right, g);
    snprintf(g->log_text, sizeof(g->log_text), "%s", log_text);
    return 1;
  }
  return 0;
}

void host_draw_hover_tooltip(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  HostHoverTooltipGeom g;
  int inner_y0, inner_y1, text_x1;
  double baseline;

  if (!h || !b || !b->data)
    return;
  if (!host_hover_tooltip_geom(h, b->w, b->h, &g) || !g.visible)
    return;
  pal = host_palette(h);
  if (!pal || g.x1 <= g.x0 || g.y1 <= g.y0)
    return;
  /* Bred .bred-hoverW/.bred-hover: fill surface, 1px text-colour border on
   * all four sides, 0.5rem padding, anchored at the bottom-left over UI. */
  buf_fill_color(b, g.x0, g.y0, g.x1, g.y1, pal->status_bg);
  if (g.border > 0) {
    int bx1 = g.x0 + g.border > g.x1 ? g.x1 : g.x0 + g.border;
    int by1 = g.y0 + g.border > g.y1 ? g.y1 : g.y0 + g.border;
    int by0 = g.y1 - g.border < g.y0 ? g.y0 : g.y1 - g.border;
    int bx0 = g.x1 - g.border < g.x0 ? g.x0 : g.x1 - g.border;

    buf_fill_color(b, g.x0, g.y0, g.x1, by1, pal->text_primary);
    buf_fill_color(b, g.x0, by0, g.x1, g.y1, pal->text_primary);
    buf_fill_color(b, g.x0, g.y0, bx1, g.y1, pal->text_primary);
    buf_fill_color(b, bx0, g.y0, g.x1, g.y1, pal->text_primary);
  }
  inner_y0 = g.y0 + g.border;
  inner_y1 = g.y1 - g.border;
  if (inner_y1 <= inner_y0 || g.x1 <= g.border)
    return;
  text_x1 = g.x1 - g.border;
  if (text_x1 <= g.text_x || !g.text[0])
    return;
  baseline = (double)g.text_y + (double)h->ascent_px;
  if (baseline > (double)inner_y1)
    baseline = (double)inner_y1;
  draw_text_run(h, b, g.text, strlen(g.text), (double)g.text_x, baseline,
                g.text_x, inner_y0, text_x1, inner_y1,
                pal->text_primary, 0);
}

/* Under-bar token/context text: `T:<tokens> <pct>%` when both usage and the
 * model limit are known, `T:<tokens>` when the limit is unknown, or empty.
 * Do not guess `0%` when no step usage has been restored/reported yet. */
static void host_code_tokens_text(const ServiceViewEntry *ae, char *out,
                                  size_t cap) {
  long long last_tokens = ae ? ae->last_tokens : 0;
  long long context_limit = ae ? ae->context_limit : 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (last_tokens < 0)
    last_tokens = 0;
  if (context_limit < 0)
    context_limit = 0;
  if (last_tokens > 0 && context_limit > 0) {
    long long pct = (long long)floor(
        ((double)last_tokens / (double)context_limit) * 100.0 + 0.5);

    snprintf(out, cap, "T:%lld %lld%%", last_tokens, pct);
  }
  else if (last_tokens > 0)
    snprintf(out, cap, "T:%lld", last_tokens);
}

static int host_code_tool_word_char(unsigned char c) {
  return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') ||
         (c >= 'a' && c <= 'z') || c == '_' || c == '-';
}

/* Bred leadingWord(label): a phrase ending at a colon when the label states
 * one ("shell: ...", "Web search: ...", "Tool call: ..."), else the first
 * whitespace-delimited word. Used for the clickable/emphasised tool handle. */
int host_code_tool_word_bytes(const char *s, size_t len) {
  size_t i = 0;
  size_t j;
  size_t k;

  if (!s || len == 0)
    return 0;
  while (i < len && host_code_tool_word_char((unsigned char)s[i]))
    i++;
  if (i > 0) {
    if (i < len && s[i] == ':')
      return (int)(i + 1);
    if (i + 1 < len && s[i] == ' ') {
      k = i + 1;
      j = k;
      while (j < len && host_code_tool_word_char((unsigned char)s[j]))
        j++;
      if (j > k && j < len && s[j] == ':')
        return (int)(j + 1);
    }
  }
  i = 0;
  while (i < len && (s[i] == ' ' || s[i] == '\t'))
    i++;
  j = i;
  while (j < len && s[j] != ' ' && s[j] != '\t')
    j++;
  return (int)j;
}

/* Emphasised clickable handle for a disclosure row: Bred tools use their
 * leading word/phrase, while folded instructions notes use the note label
 * before the changed-file list. */
int host_code_row_handle_bytes(const char *kind, const char *s, size_t len) {
  static const char instructions_prefix[] =
      "\xf0\x9f\x93\x9c instructions updated";
  static const char compaction_prefix[] =
      "\xf0\x9f\x97\x9c\xef\xb8\x8f";
  size_t plen = sizeof(instructions_prefix) - 1;
  size_t clen = sizeof(compaction_prefix) - 1;

  if (kind && strcmp(kind, "instructions") == 0 && s && len >= plen &&
      memcmp(s, instructions_prefix, plen) == 0)
    return (int)plen;
  if (kind && strcmp(kind, "compaction") == 0 && s && len >= clen &&
      memcmp(s, compaction_prefix, clen) == 0) {
    const char *paren = memchr(s, '(', len);
    size_t end = paren ? (size_t)(paren - s) : len;

    while (end > clen && (s[end - 1] == ' ' || s[end - 1] == '\t'))
      end--;
    return (int)end;
  }
  return host_code_tool_word_bytes(s, len);
}

static void host_code_draw_disclosure_row(Host *h, ShmBuffer *b,
                                          const char *kind,
                                          const char *line_text,
                                          size_t line_len, double baseline,
                                          int text_x0, int clip_x0,
                                          int clip_y0, int text_x1,
                                          int clip_y1, int scroll_x,
                                          const ServiceRow *row) {
  const HostPalette *pal = host_palette(h);
  const char *details = row && row->tool_details ? row->tool_details : "";
  int has_details = details[0] != '\0';
  int open = has_details && strcmp(details, "open") == 0;
  const char *arrow = has_details
                          ? (open ? "\xe2\x96\xbe" : "\xe2\x96\xb8")
                          : "\xe2\x9e\x94";
  int arrow_cols = display_width_segment(arrow, strlen(arrow), NULL);
  HostColor arrow_color = has_details ? pal->text_emph : pal->text_primary;
  double shift_px = (double)(scroll_x > 0 ? scroll_x : 0) * h->cell_w;
  double pen;
  int word_len;

  if (arrow_cols < 1)
    arrow_cols = 1;
  pen = (double)text_x0 - shift_px;
  draw_text_run(h, b, arrow, strlen(arrow), pen, baseline, clip_x0, clip_y0,
                text_x1, clip_y1, arrow_color, 0);
  pen = (double)text_x0 + (double)(arrow_cols + 1) * h->cell_w - shift_px;
  word_len = host_code_row_handle_bytes(kind, line_text, line_len);
  if (word_len > 0 && (size_t)word_len <= line_len) {
    int wcols = display_width_segment(line_text, (size_t)word_len, NULL);

    draw_expanded_line_colored(h, b, line_text, (size_t)word_len, pen,
                               baseline, clip_x0, clip_y0, text_x1, clip_y1,
                               1, NULL, 0, 0, 0, pal->text_emph);
    pen += (double)wcols * h->cell_w;
    if ((size_t)word_len < line_len)
      draw_expanded_line_colored(h, b, line_text + word_len,
                                 line_len - (size_t)word_len, pen, baseline,
                                 clip_x0, clip_y0, text_x1, clip_y1, 1,
                                 NULL, 0, 0, 0, pal->text_primary);
  }
  else {
    draw_expanded_line_colored(h, b, line_text, line_len, pen, baseline,
                               clip_x0, clip_y0, text_x1, clip_y1, 1, NULL,
                               0, 0, 0, pal->text_primary);
  }
}

static void host_code_draw_status_row(Host *h, ShmBuffer *b,
                                      const ServiceViewEntry *ae,
                                      double baseline, int text_x0,
                                      int text_x1, int x0, int x1, int row_y,
                                      int s) {
  const HostPalette *pal = host_palette(h);
  int busy = ae && ((ae->status &&
                     (strcmp(ae->status, "busy") == 0 ||
                      strcmp(ae->status, "running") == 0)) ||
                    ae->prompt_active);
  HostCodeStatusModelLayout ml;

  if (ae && ae->retry_attempt > 0) {
    char retry[1024];

    if (ae->retry_message && ae->retry_message[0])
      snprintf(retry, sizeof(retry), "\xf0\x9f\x94\x81 retry %d: %s",
               ae->retry_attempt, ae->retry_message);
    else
      snprintf(retry, sizeof(retry), "\xf0\x9f\x94\x81 retry %d",
               ae->retry_attempt);
    draw_text_run(h, b, retry, strlen(retry), (double)text_x0, baseline,
                  text_x0, row_y, text_x1, row_y + h->line_h,
                  pal->syntax[SYN_TYPE], 0);
    return;
  }
  if (busy) {
    /* Bred `.code-under-busy`: the real 🌊 emoji (U+1F30A, 2 cells) at the
     * left of the busy status strip instead of the old procedural wave lines.
     * Color emoji fonts render in color; monochrome symbol fallbacks use the
     * theme blue syntax/type accent. */
    draw_text_run(h, b, "\xf0\x9f\x8c\x8a", 4, (double)text_x0, baseline,
                  text_x0, row_y, text_x1, row_y + h->line_h,
                  pal->syntax[SYN_TYPE], 0);
  }
  else {
    draw_text_run(h, b, "OK", 2, (double)text_x0, baseline, text_x0, row_y,
                  text_x1, row_y + h->line_h, pal->syntax[SYN_KEYWORD], 0);
  }
  host_code_status_model_layout(h, ae, x0, x1, text_x0, &ml);
  {
    char tokens[80];

    if (ml.has_model)
      draw_text_run(h, b, ml.model, strlen(ml.model), ml.x0, baseline,
                    text_x0, row_y, text_x1, row_y + h->line_h,
                    host_code_nb3_color(pal), 0);
    host_code_tokens_text(ae, tokens, sizeof(tokens));
    {
      double min_x = (double)text_x0;
      double right = (double)text_x1 - (double)s;
      int tokens_drawn = 0;

      if (ml.has_model) {
        double me = ml.x0 + ml.width + 2.0 * h->cell_w;

        if (me > min_x)
          min_x = me;
      }
      if (tokens[0]) {
        int tw = display_width_segment(tokens, strlen(tokens), NULL);
        double tx = right - (double)tw * h->cell_w;

        if (tx >= min_x && tx < (double)text_x1) {
          draw_text_run(h, b, tokens, strlen(tokens), tx, baseline, text_x0,
                        row_y, text_x1, row_y + h->line_h,
                        pal->syntax[SYN_KEYWORD], 0);
          right = tx;
          tokens_drawn = 1;
        }
      }
      /* Bred .code-under-version sits just left of the token strip, plain
       * text colour with a 0.5rem (8 logical px) right gap, before tokens. */
      {
        const char *version = HOST_OPENCODE_VERSION;
        int vw = display_width_segment(version, strlen(version), NULL);
        double vx = right - (tokens_drawn ? 8.0 * (double)s : 0.0) -
                    (double)vw * h->cell_w;

        if (vx >= min_x && vx < (double)text_x1)
          draw_text_run(h, b, version, strlen(version), vx, baseline,
                        text_x0, row_y, text_x1, row_y + h->line_h,
                        pal->text_primary, 0);
      }
    }
  }
}

/* Bred-style inline Code question block: ▣ Questions, each field's header /
 * question / radio- or checkbox-style options / custom input, and
 * [a]nswer/[s]kip actions. The block is window-local (selection/custom text
 * never persisted) and pinned above the bottom of the focused Code pane. */
static void host_question_ui_draw(Host *h, ShmBuffer *b,
                                  const ServiceViewEntry *ae,
                                  int x0, int x1, int content_y0,
                                  int content_rows, int content_bottom,
                                  int pane_bottom, int text_x0, int text_x1,
                                  int s) {
  const HostPalette *pal = host_palette(h);
  const ServiceQuestion *q;
  int total;
  int rows;
  int max_rows;
  int gap;
  int block_y0;
  int block_bottom;
  int row;
  int fill_x0;
  int fill_x1;
  int border;
  int is_record = 0;
  int active;

  (void)content_y0;
  (void)content_rows;
  if (!h || !b || !ae || !host_entry_is_code(ae) || h->host_prompt_active ||
      host_special_on_active_pane(h) || host_utility_on_active_pane(h))
    return;
  active = host_question_ui_sync(h, ae);
  if (active)
    q = host_question_ui_question(h, ae);
  else if (h->host_question_ui_record.id &&
           strcmp(h->host_question_ui_record_view,
                  ae->id ? ae->id : "") == 0) {
    q = &h->host_question_ui_record;
    is_record = 1;
  }
  else
    q = NULL;
  if (!q)
    return;
  total = host_question_ui_row_count(h, q);
  if (total <= 0 || pane_bottom <= content_bottom || h->line_h <= 0)
    return;
  gap = h->line_h;
  if (pane_bottom - content_bottom - gap < h->line_h)
    gap = 0;
  max_rows = (pane_bottom - content_bottom - gap) / h->line_h;
  if (max_rows <= 0) {
    gap = 0;
    max_rows = (pane_bottom - content_bottom) / h->line_h;
  }
  if (max_rows <= 0)
    return;
  rows = total > max_rows ? max_rows : total;
  block_y0 = content_bottom + gap;
  block_bottom = block_y0 + rows * h->line_h;
  if (block_bottom > pane_bottom)
    block_bottom = pane_bottom;
  fill_x0 = x0 + HOST_CODE_BOX_INSET_PX * s;
  fill_x1 = x1 - s;
  border = HOST_CODE_ROLE_BORDER_PX * s;
  if (fill_x1 > fill_x0) {
    buf_fill_color(b, fill_x0, block_y0, fill_x1, block_bottom,
                   pal->status_bg);
    if (border > 0)
      buf_fill_color(b, fill_x0, block_y0,
                     fill_x0 + border > fill_x1 ? fill_x1 : fill_x0 + border,
                     block_bottom,
                     is_record ? pal->text_dim : pal->syntax[SYN_ERROR]);
  }
  for (row = 0; row < rows; row++) {
    int kind = -1, fi = -1, oi = -1;
    int ry = block_y0 + row * h->line_h;
    double baseline = (double)ry + (double)h->ascent_px;
    int clip_y1 = ry + h->line_h > block_bottom ? block_bottom
                                                : ry + h->line_h;
    char text[1400];
    HostColor color = pal->text_primary;
    int start_x = text_x0;

    if (!host_question_ui_row_map(h, q, row, &kind, &fi, &oi))
      continue;
    text[0] = '\0';
    if (kind == HOST_QROW_TITLE) {
      if (is_record && h->host_question_ui_record_status[0])
        snprintf(text, sizeof(text), "\xe2\x96\xa3 Questions (%s)",
                 h->host_question_ui_record_status);
      else
        snprintf(text, sizeof(text), "%s", "\xe2\x96\xa3 Questions");
      color = is_record ? pal->text_dim : pal->syntax[SYN_ERROR];
      host_ui_text_log(h, "code-question", text);
    }
    else if (kind == HOST_QROW_HEADER && fi >= 0 && fi < q->n_fields) {
      snprintf(text, sizeof(text), "%s",
               q->fields[fi].header ? q->fields[fi].header : "");
      color = is_record ? pal->text_dim : pal->syntax[SYN_ERROR];
    }
    else if (kind == HOST_QROW_TEXT && fi >= 0 && fi < q->n_fields) {
      const ServiceQuestionField *f = &q->fields[fi];
      const char *txt = f->question && f->question[0] ? f->question
                        : (f->description ? f->description : "");
      snprintf(text, sizeof(text), "%s", txt ? txt : "");
    }
    else if (kind == HOST_QROW_OPTION && fi >= 0 && fi < q->n_fields &&
             oi >= 0 && oi < q->fields[fi].n_options) {
      const ServiceQuestionField *f = &q->fields[fi];
      const ServiceQuestionOption *o = &f->options[oi];
      const char *label = o->label && o->label[0] ? o->label
                          : (o->value ? o->value : "");
      const char *desc = o->description ? o->description : "";
      int sel = fi < HOST_QUESTION_UI_MAX_FIELDS &&
                oi < HOST_QUESTION_UI_MAX_OPTIONS &&
                (is_record ? h->host_question_ui_record_selected[fi][oi]
                           : h->host_question_ui_selected[fi][oi]);
      if (is_record &&
          (strcmp(h->host_question_ui_record_status, "cancelled") == 0 ||
           strcmp(h->host_question_ui_record_status, "skipped") == 0))
        sel = 0;
      if (desc[0])
        snprintf(text, sizeof(text), "%s %s: %s",
                 sel ? "\xe2\x97\x8f" : "\xe2\x97\x8b", label, desc);
      else
        snprintf(text, sizeof(text), "%s %s",
                 sel ? "\xe2\x97\x8f" : "\xe2\x97\x8b", label);
      color = is_record ? pal->text_dim
                        : (sel ? pal->text_emph : pal->text_primary);
    }
    else if (kind == HOST_QROW_CUSTOM && fi >= 0 && fi < q->n_fields) {
      const char *val = fi < HOST_QUESTION_UI_MAX_FIELDS
                            ? (is_record
                                   ? h->host_question_ui_record_custom[fi]
                                   : h->host_question_ui_custom[fi])
                            : "";
      int focused = !is_record && h->host_question_ui_custom_focus == fi;

      if (val[0]) {
        snprintf(text, sizeof(text), "> %s", val);
        color = is_record ? pal->text_dim : pal->text_primary;
      }
      else {
        snprintf(text, sizeof(text), "> Your answer...");
        color = pal->text_dim;
      }
      if (focused && ry >= block_y0 && clip_y1 > ry)
        buf_fill_color(b, fill_x0 + border, ry, fill_x1, clip_y1,
                       pal->overlay_selected_bg);
      if (focused) {
        int pref = 2;
        size_t cursor = h->host_question_ui_custom_cursor;
        size_t len = strlen(val);
        char before[512];
        int cols;

        if (cursor > len)
          cursor = len;
        if (cursor >= sizeof(before))
          cursor = sizeof(before) - 1;
        memcpy(before, val, cursor);
        before[cursor] = '\0';
        cols = pref + display_width_segment(before, strlen(before), NULL);
        start_x = text_x0;
        {
          int cx = text_x0 + (int)llround((double)cols * h->cell_w);

          if (cx >= text_x0 && cx < text_x1 && clip_y1 > ry)
            buf_fill_color(b, cx, ry + s, cx + s > text_x1 ? text_x1 : cx + s,
                           clip_y1, pal->cursor);
        }
        color = pal->text_primary;
      }
    }
    else if (kind == HOST_QROW_ACTIONS) {
      snprintf(text, sizeof(text), "%s", "[a]nswer  [s]kip");
      color = is_record ? pal->text_dim : pal->text_primary;
    }
    if (text[0])
      draw_text_run(h, b, text, strlen(text), (double)start_x, baseline,
                    text_x0, ry, text_x1, clip_y1, color, 0);
  }
}

static int host_question_row_is_record(const ServiceRow *row) {
  return row && row->id && strncmp(row->id, "question-record:", 16) == 0;
}

static int host_question_row_form(const ServiceRow *row, char *out,
                                  size_t cap) {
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

static int host_question_row_index(const char *id, const char *tag,
                                   int *fi, int *oi) {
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

static int host_question_row_format(const Host *h, const ServiceRow *row,
                                    char *out, size_t cap,
                                    HostColor *color) {
  const HostPalette *pal = host_palette(h);
  const char *kind;
  int record;
  char form[160];
  int active_match;
  int record_match;

  if (!h || !row || !row->kind || !out || cap == 0)
    return 0;
  kind = row->kind;
  if (strncmp(kind, "question", 8) != 0)
    return 0;
  record = host_question_row_is_record(row);
  form[0] = '\0';
  (void)host_question_row_form(row, form, sizeof(form));
  active_match = !record && h->host_question_ui_active && form[0] &&
                 strcmp(form, h->host_question_ui_form) == 0;
  record_match = record && form[0] &&
                 strcmp(form, h->host_question_ui_record_form) == 0;
  if (strcmp(kind, "question") == 0) {
    snprintf(out, cap, "%s", "\xe2\x96\xa3 Questions");
    *color = pal->syntax[SYN_ERROR];
    return 1;
  }
  if (strcmp(kind, "question-record") == 0) {
    const char *status = "cancelled";
    if (record_match && h->host_question_ui_record_status[0])
      status = h->host_question_ui_record_status;
    else if (row->text) {
      const char *lp = strchr(row->text, '(');
      static char sbuf[32];
      size_t n = 0;

      if (lp) {
        lp++;
        while (lp[n] && lp[n] != ')' && n + 1 < sizeof(sbuf)) {
          sbuf[n] = lp[n];
          n++;
        }
        sbuf[n] = '\0';
        if (n > 0)
          status = sbuf;
      }
    }
    snprintf(out, cap, "\xe2\x96\xa3 Questions (%s)", status);
    *color = pal->text_dim;
    return 1;
  }
  if (strcmp(kind, "question-header") == 0 ||
      strcmp(kind, "question-text") == 0 ||
      strcmp(kind, "question-actions") == 0 ||
      strcmp(kind, "question-custom") == 0 ||
      strcmp(kind, "question-option") == 0) {
    if (strcmp(kind, "question-option") == 0) {
      int fi = -1, oi = -1;
      int sel = 0;

      (void)host_question_row_index(row->id, ":o:", &fi, &oi);
      if (active_match && fi >= 0 && fi < HOST_QUESTION_UI_MAX_FIELDS &&
          oi >= 0 && oi < HOST_QUESTION_UI_MAX_OPTIONS)
        sel = h->host_question_ui_selected[fi][oi];
      else if (record_match && fi >= 0 && fi < HOST_QUESTION_UI_MAX_FIELDS &&
               oi >= 0 && oi < HOST_QUESTION_UI_MAX_OPTIONS) {
        sel = h->host_question_ui_record_selected[fi][oi];
        if (strcmp(h->host_question_ui_record_status, "cancelled") == 0 ||
            strcmp(h->host_question_ui_record_status, "skipped") == 0)
          sel = 0;
      }
      snprintf(out, cap, "%s %s", sel ? "\xe2\x97\x8f" : "\xe2\x97\x8b",
               row->text ? row->text : "");
      *color = record ? pal->text_dim
                      : (sel ? pal->text_emph : pal->text_primary);
      return 1;
    }
    if (strcmp(kind, "question-custom") == 0) {
      int fi = -1;
      const char *val = "";

      (void)host_question_row_index(row->id, ":c:", &fi, NULL);
      if (active_match && fi >= 0 && fi < HOST_QUESTION_UI_MAX_FIELDS)
        val = h->host_question_ui_custom[fi];
      else if (record_match && fi >= 0 && fi < HOST_QUESTION_UI_MAX_FIELDS)
        val = h->host_question_ui_record_custom[fi];
      if (val[0])
        snprintf(out, cap, "> %s", val);
      else
        snprintf(out, cap, "> %s",
                 row->text ? row->text : "Your answer...");
      *color = (record || !val[0]) ? pal->text_dim : pal->text_primary;
      return 1;
    }
    if (strcmp(kind, "question-header") == 0) {
      snprintf(out, cap, "%s", row->text ? row->text : "");
      *color = record ? pal->text_dim : pal->syntax[SYN_ERROR];
      return 1;
    }
    if (strcmp(kind, "question-actions") == 0) {
      snprintf(out, cap, "%s", row->text ? row->text : "");
      *color = record ? pal->text_dim : pal->text_primary;
      return 1;
    }
    snprintf(out, cap, "%s", row->text ? row->text : "");
    *color = record ? pal->text_dim : pal->text_primary;
    return 1;
  }
  return 0;
}

static void draw_service_panes(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);

  (void)host_question_ui_sync(h, host_focused_entry(h));
  const ServiceView *v;
  int i;
  int s = h->scale > 0 ? h->scale : 1;

  host_special_sync_ui(h);
  v = service_client_view(h->svc);

  h->cursor_x = 0;
  h->cursor_y = 0;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *ae;
    int x0, y0, x1, y1;
    int has_tabs;
    int content_rows;
    int content_y0;
    int text_x0;
    int content_cols;
    int gutter_cols = 0;
    int gutter_lines = 0;
    int number_width = 0;
    int gutter_left;
    int gutter_right;
    int gutter_bottom;
    int editable_gutter = 0;
    int content_bottom;
    int scroll_x = 0;
    int r;
    int focused;
    HostScrollbarGeom gv;
    HostScrollbarGeom gh;
    int has_v = 0;
    int has_h = 0;
    int text_x1;
    int pane_total = 0;
    int p_max_x = 0;
    int is_dir = 0;
    int body_y0;
    char pane_key[96];
    HostModeInfo ml_mi;
    HostModelineGeom ml_g;
    char ml_label[256];
    char ml_dir[1024];
    int ml_ok;
    int ml_label_ok;
    int ml_accent_at = -1;
    int ml_buffers_edit = 0;
    HostDiskPopupGeom disk_pg;
    int disk_pg_ok = 0;
    HostOutputFooterGeom out_fg;
    int out_footer = 0;
    int out_footer_present = 0;
    int sb_y1;

    if (p->cols <= 0 || p->rows <= 0)
      continue;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    x1 = h->margin_px + (int)llround((double)(p->x + p->cols) * h->cell_w);
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x0 < 0)
      x0 = 0;
    if (x1 > b->w)
      x1 = b->w;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    if (x1 <= x0 || y1 <= y0)
      continue;
    ae = p->view ? service_view_find_entry(v, p->view) : NULL;
    is_dir = ae && ae->surface && strcmp(ae->surface, "dir") == 0;
    focused = p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0;
    has_tabs = 0;
    ml_ok = host_mode_info_for_service_pane_ctx(h, v, p, &ml_mi, NULL);
    {
      int util_vis = host_utility_view_visible_on_pane(h, p);
      int exec_override;
      int is_proc = host_pane_is_processes(h, p);

      ml_label_ok = (!(is_dir || is_proc) || util_vis) && ml_ok &&
          host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &ml_g);
      if (ml_label_ok) {
        const char *nm = ae && ae->buffer_name && ae->buffer_name[0]
                             ? ae->buffer_name
                             : (ae && ae->title && ae->title[0]
                                    ? ae->title
                                    : (v->buffer_name ? v->buffer_name : ""));

        exec_override = host_execute_modeline_override(
            h, focused, &ml_mi, ml_label, sizeof(ml_label));
        if (exec_override) {
          /* Execute overlay owns the pane modeline title; no dir/busy. */
        }
        else if (util_vis) {
          const char *ul = host_utility_modeline_label(h, p);

          snprintf(ml_label, sizeof(ml_label), "%s", ul ? ul : "");
        }
        else if (ae && host_buffers_modeline_label(h, ae, 0, ml_label,
                                                  sizeof(ml_label))) {
          /* Buffers modeline carries the live/committed filter term. */
          ml_accent_at = host_modeline_buffers_accent_at(ml_label);
          ml_buffers_edit = h->buflist.filter_edit &&
                            !h->buflist.prompt_mode &&
                            host_buffers_active(h);
        }
        else if (ae && ae->has_builtin && ae->builtin_surface &&
            strcmp(ae->builtin_surface, "vc") == 0)
          host_vc_modeline_label(h, p, ml_label, sizeof(ml_label));
        else if (ae && ae->has_builtin && ae->builtin_surface &&
            (strcmp(ae->builtin_surface, "docker") == 0 ||
             strcmp(ae->builtin_surface, "docker-details") == 0))
          host_docker_modeline_label(h, ae, ml_label, sizeof(ml_label));
        else if (ae && (host_entry_is_code(ae) ||
                        (ae->has_builtin && ae->builtin_surface &&
                         strcmp(ae->builtin_surface, "code-new") == 0))) {
          char cdir[1024];

          cdir[0] = '\0';
          if (host_modeline_dir_text(h, ae, cdir, sizeof(cdir)) && cdir[0])
            snprintf(ml_label, sizeof(ml_label), "%s", cdir);
          else
            host_modeline_label(&ml_mi, nm, ml_label, sizeof(ml_label));
        }
        else
          host_modeline_label(&ml_mi, nm, ml_label, sizeof(ml_label));
        if (!exec_override && !util_vis && ae && ae->modified_on_disk) {
          size_t lu = strlen(ml_label);

          if (lu + 8 < sizeof(ml_label))
            strcat(ml_label, " [disk]");
        }
        ml_dir[0] = '\0';
        if (!exec_override && !util_vis && ae)
          (void)host_modeline_dir_text(h, ae, ml_dir, sizeof(ml_dir));
        host_draw_modeline_row_accent(h, b, &ml_mi, &ml_g, focused,
                                      ml_label, ml_accent_at,
                                      ml_buffers_edit ? 1 : 0,
                                      ml_dir[0] ? ml_dir : NULL,
                                      (exec_override || util_vis) ? NULL : ae);
        if (ml_buffers_edit && focused && !exec_override && !util_vis)
          host_draw_modeline_filter_cursor(h, b, &ml_g, ml_label);
      }
    }
    if (host_utility_view_visible_on_pane(h, p))
      is_dir = 0;
    else
      is_dir = ae && ae->surface && strcmp(ae->surface, "dir") == 0;
    // Dir buffers reserve the first content row for the pinned path header;
    // service viewport rows already exclude it, so listing rows start below.
    content_rows = host_pane_content_viewport(h, v, p, y0, y1, is_dir,
                                              &content_y0, &body_y0,
                                              &content_bottom);
    if (content_rows < 1)
      continue;
    memset(&disk_pg, 0, sizeof(disk_pg));
    disk_pg_ok = host_disk_popup_pane_geom(h, v, p, &disk_pg);
    memset(&out_fg, 0, sizeof(out_fg));
    out_footer_present = ae && host_entry_is_output(ae) &&
                         host_pane_output_footer_rows(h, p) > 0;
    out_footer = host_output_footer_build(h, ae, p, x0, x1, content_y0,
                                          content_rows, y1, &out_fg);
    scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
    content_cols = host_pane_content_cols_for(h, p, ae);
    gutter_left = x0 + 4 * s;
    gutter_right = gutter_left;
    if (ae && host_entry_is_text_editable(ae)) {
      editable_gutter = 1;
      gutter_lines = host_entry_line_count_for_gutter(h, ae);
      number_width = host_gutter_number_width(gutter_lines);
      gutter_cols = host_gutter_cols_for_line_count(gutter_lines);
      gutter_right = gutter_left +
          (int)llround((double)gutter_cols * h->cell_w);
      if (gutter_right > x1)
        gutter_right = x1;
      text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
      if (text_x0 > x1)
        text_x0 = x1;
      if (text_x0 <= gutter_right && gutter_right < x1)
        text_x0 = gutter_right;
    }
    else {
      int code_surface = ae && ae->kind &&
                         strcmp(ae->kind, "external-stream") == 0;

      text_x0 = x0 + (code_surface ? HOST_CODE_TEXT_OFFSET_PX : 4) * s;
    }
    if (editable_gutter)
      host_log_gutter(h, "editable", p->id ? p->id : "",
                      ae && ae->id ? ae->id : "", gutter_lines, number_width,
                      gutter_cols, gutter_left, gutter_right, text_x0,
                      content_y0, p->first_line, scroll_x,
                      ae ? ae->point_line : -1, focused);
    memset(&gv, 0, sizeof(gv));
    memset(&gh, 0, sizeof(gh));
    pane_key[0] = '\0';
    snprintf(pane_key, sizeof(pane_key), "%s", p->id ? p->id : "");
    pane_total = ae ? service_entry_line_count(ae) : 0;
    if (out_footer_present)
      pane_total++;
    sb_y1 = content_bottom;
    {
      int sb_y0 = body_y0;
      int sb_visible = content_rows;

      if (ae && host_entry_is_processes(ae)) {
        sb_y0 = host_processes_table_y0(&ae->processes, content_y0,
                                       h->line_h);
        sb_visible = host_processes_table_rows(&ae->processes, content_rows);
      }
      if (pane_total > 0 && sb_y0 < sb_y1)
        has_v = host_sb_v_geom(s, x0, sb_y0, x1, sb_y1, pane_total,
                               sb_visible, p->first_line, 0, 0, &gv);
    }
    text_x1 = host_code_right_padded_text_x1(h, ae, text_x0, x1, has_v);
    if (ae) {
      p_max_x = host_pane_max_scroll_x(h, v, p, ae);
      if (p_max_x > 0 && body_y0 < content_bottom)
        has_h = host_sb_h_geom(s, x0, body_y0, text_x1, sb_y1, p_max_x,
                               content_cols, scroll_x, &gh);
    }
    if (host_utility_view_visible_on_pane(h, p)) {
      int total = 0;
      int uscroll = 0;
      HostScrollbarGeom ugv;

      host_utility_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                             content_rows);
      memset(&ugv, 0, sizeof(ugv));
      if (host_utility_pane_metrics(h, p, &total, &uscroll) &&
          total > content_rows &&
          host_sb_v_geom(s, x0, content_y0, x1, y1, total, content_rows,
                         uscroll, 0, 0, &ugv))
        host_draw_scrollbar(h, b, &ugv, HOST_SB_TARGET_SERVICE_PANE,
                            pane_key);
      continue;
    }
    if (h->svc) {
      int bkind = host_special_pane_builtin_kind(h, p);

      if (bkind != HOST_SPECIAL_VIEW_NONE) {
        host_draw_builtin_pane_for(h, b, p, bkind, x0, y0, x1, y1,
                                   content_y0, content_rows, has_tabs,
                                   focused);
        continue;
      }
    }
    else if (h->special.active && p->id &&
             host_special_has_pane(h, p->id)) {
      if (host_describe_active(h)) {
        host_describe_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                content_rows, has_tabs, focused);
        continue;
      }
      if (host_about_active(h)) {
        host_about_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                             content_rows, has_tabs, focused);
        continue;
      }
      if (host_describe_command_active(h)) {
        host_describe_command_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                        content_rows, has_tabs, focused);
        continue;
      }
      if (host_describe_bindings_active(h)) {
        host_describe_bindings_draw_pane(h, b, p, x0, y0, x1, y1,
                                         content_y0, content_rows, has_tabs,
                                         focused);
        continue;
      }
      if (host_buffers_active(h))
        host_buffers_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                               content_rows, has_tabs, focused);
      else if (host_options_active(h))
        host_options_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                               content_rows, has_tabs, focused);
      else if (host_man_active(h))
        host_man_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                           content_rows, has_tabs, focused);
      else if (host_vc_active(h))
        host_vc_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                          content_rows, has_tabs, focused);
      else if (host_search_active(h))
        host_search_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                              content_rows, has_tabs, focused);
      else if (host_messages_active(h))
        host_messages_draw_pane(h, b, p, x0, y0, x1, y1, content_y0,
                                content_rows, has_tabs, focused);
      if (host_describe_active(h) || host_about_active(h) ||
          host_describe_command_active(h) ||
          host_describe_bindings_active(h) || host_buffers_active(h) ||
          host_options_active(h) || host_man_active(h) ||
          host_vc_active(h) || host_search_active(h) ||
          host_messages_active(h))
        continue;
    }
    if (ae && host_entry_is_markdown(ae)) {
      host_markdown_draw_pane(h, b, p, ae, x0, y0, x1, y1, content_y0,
                              content_rows, text_x0, text_x1, scroll_x,
                              focused);
    }
    else if (ae && host_entry_is_processes(ae)) {
      host_processes_draw_pane(h, b, ae, p, x0, y0, x1, y1, content_y0,
                               content_rows, text_x0, text_x1, scroll_x,
                               focused);
    }
    else if (ae && (is_dir || ae->n_lines > 0 ||
                    (h->windowed_on && ae->has_window))) {
      int is_code = ae->kind && strcmp(ae->kind, "external-stream") == 0;
      int is_output = host_entry_is_output(ae);
      int is_compare = ae && host_entry_is_compare(ae);
      int compare_sel = is_compare ? host_compare_cursor_for(h, ae) : -1;
      int code_sel = is_code ? host_code_row_selected_index(ae) : -1;
      int ts_entry = !is_dir && !is_code && !is_output && service_active_entry(v) == ae;
      char doc[HOST_SYNTAX_DOC_MAX];
      SyntaxLang src_lang = SYN_LANG_PLAIN;
      HostOccurrenceState occ;
      HostSearchBarState search_bar;
      int search_bar_target = 0;

      const char *code_block_kind = NULL;
      int code_block_lo = -1;
      int code_block_hi = -1;
      int code_block_max_cols = 0;

      memset(&occ, 0, sizeof(occ));
      memset(&search_bar, 0, sizeof(search_bar));
      (void)host_search_bar_state(h, &search_bar);
      search_bar_target = search_bar.active && p == service_active_pane(v) &&
                       ae && host_entry_is_text_editable(ae) && !is_dir &&
                       !is_code;
      /* Bred search_bar disables occurrence highlighting while searching. */
      if (ae && !is_dir && !is_code && !is_compare && !search_bar_target)
        (void)host_occurrence_prepare_service(h, ae, v, p->first_line,
                                              content_rows, &occ);

      doc[0] = '\0';
      if (is_code) {
        const char *key = ae->id ? ae->id : (ae->title ? ae->title : "");

        snprintf(doc, sizeof(doc), "code:%s", key);
        src_lang = SYN_LANG_DIFF;
      }
      else if (!is_dir && !is_output) {
        const char *nm = (ae->buffer_name && ae->buffer_name[0])
                             ? ae->buffer_name
                             : (ae->title ? ae->title
                                          : (v->buffer_name ? v->buffer_name
                                                            : ""));
        const char *key = ae->id ? ae->id
                                 : (ae->buffer_name ? ae->buffer_name
                                                    : (ae->title ? ae->title
                                                                 : ""));

        snprintf(doc, sizeof(doc), "src:%s", key);
        (void)nm;
        src_lang = host_entry_effective_language(h, ae);
      }
      if (h->windowed_on && ae) {
        size_t used = strlen(doc);

        snprintf(doc + used, sizeof(doc) - used, "|rev=%d",
                 service_entry_content_revision(ae));
      }
      gutter_bottom = body_y0 +
          host_gutter_content_rows(gutter_lines, p->first_line,
                                   content_rows) * h->line_h;
      if (gutter_bottom > content_bottom)
        gutter_bottom = content_bottom;
      if (editable_gutter && gutter_bottom > body_y0)
        buf_fill_color(b, gutter_left, body_y0, gutter_right,
                       gutter_bottom, pal->gutter_bg);
      if (editable_gutter && content_bottom > body_y0) {
        char rkey[HOST_RULER_KEY_CAP];
        const char *rid = ae && ae->id ? ae->id
                                       : (p->view ? p->view : "");
        HostRulerOptions ro;
        HostRulerGeom rg;

        snprintf(rkey, sizeof(rkey), "svc:%s", rid);
        host_ruler_options_resolve(h, rkey, &ro);
        if (host_ruler_geometry(&ro, scroll_x, content_cols, text_x0,
                                text_x1, h->cell_w, s, body_y0,
                                content_bottom, &rg))
          host_draw_ruler(h, b, &rg);
      }
      if (is_dir)
        host_draw_dir_header(h, b, ae, content_cols, text_x0, x1,
                             scroll_x, content_y0, focused,
                             focused || host_modeline_pointer_in_rect(
                                            h, x0, y0, x1, y1));
      for (r = 0; r < content_rows; r++) {
        int li = p->first_line + r;
        const char *line_kind = NULL;
        const char *line_text = host_entry_line_for_render(h, ae, li);
        size_t line_len;
        const SyntaxSpan *spans = NULL;
        int n_spans = 0;
        SyntaxSpan apt_span;
        double baseline;
        HostColor outline_fg = pal->text_primary;
        int outline_colored = 0;
        const ServiceRow *dir_row = NULL;
        const ServiceListingEntry *dir_entry = NULL;
        const ServiceRow *code_row = NULL;
        char qrow_buf[1400];
        HostColor code_fg = pal->text_primary;
        HostColor code_accent = pal->text_dim;
        int code_fg_reason = 0;
        int code_meta = 0;
        int code_status = 0;
        int code_user = 0;
        int code_tool = 0;
        int code_instructions = 0;
        int code_compaction = 0;
        int code_scroll_x = scroll_x;
        int code_text_x = text_x0;
        int clip_x0 = is_code ? x0 + HOST_CODE_PANE_PAD_PX * s : text_x0;
        HostSearchBarLine is_line;
        int is_has_start = 0;
        int is_start = 0;

        memset(&is_line, 0, sizeof(is_line));

        if (is_dir) {
          dir_row = service_entry_row_at(ae, li);
          dir_entry = host_dir_find_entry(ae, dir_row);
        }
        else if (is_code)
          code_row = service_entry_row_at(ae, li);
        if (!line_text) {
          int total = service_entry_line_count(ae);

          /* Past EOF is blank in both legacy and windowed (preserves the
           * small-windowed PPM == legacy contract). A missing row inside the
           * document is a genuine window gap/truncation: deterministic marker. */
          if (li < 0 || li >= total || !h->windowed_on)
            continue;
          baseline =
              (double)(body_y0 + r * h->line_h) + (double)h->ascent_px;
          h->window_missing_rows++;
          h->window_render_payload += 3;
          draw_text_run(h, b, "\xe2\x80\xa6", 3, (double)text_x0,
                        baseline, text_x0, body_y0, text_x1,
                        content_bottom, pal->text_dim, 0);
          continue;
        }
        if (editable_gutter) {
          int row_y = body_y0 + r * h->line_h;
          int row_bottom = row_y + h->line_h;
          int active = ae && host_entry_is_text_editable(ae) &&
                       li == ae->point_line;
          size_t gutter_len = strlen(line_text);
          HostColor num_color;

          if (row_bottom > content_bottom)
            row_bottom = content_bottom;
          if (active && focused && row_bottom > row_y)
            buf_fill_color(b, gutter_left, row_y, gutter_right, row_bottom,
                           pal->gutter_active_bg);
          num_color = active ? (focused ? pal->gutter_active_fg
                                        : pal->gutter_active_dim_fg)
                             : pal->gutter_fg;
          if (!host_gutter_line_blank(line_text, gutter_len))
            host_draw_gutter_number(h, b, gutter_left, gutter_right,
                                    number_width, li + 1, row_y, body_y0,
                                    content_bottom, num_color);
        }
        if (is_code) {
          line_kind = host_code_line_kind(ae, li);
          if (code_row) {
            HostColor qcolor = pal->text_primary;

            if (host_question_row_format(h, code_row, qrow_buf,
                                         sizeof(qrow_buf), &qcolor)) {
              line_text = qrow_buf;
              code_fg = qcolor;
              code_fg_reason = 1;
              if (line_kind &&
                  (strcmp(line_kind, "question") == 0 ||
                   strcmp(line_kind, "question-record") == 0))
                host_ui_text_log(h, "code-question", line_text);
            }
          }
          if (line_kind && host_code_kind_is_meta(line_kind)) {
            code_meta = 1;
          }
          else if (line_kind && strcmp(line_kind, "status") == 0) {
            code_status = 1;
          }
          else if (line_kind && strcmp(line_kind, "tool") == 0) {
            code_tool = 1;
          }
          else if (line_kind && strcmp(line_kind, "instructions") == 0) {
            code_instructions = 1;
          }
          else if (line_kind && strcmp(line_kind, "compaction") == 0) {
            code_compaction = 1;
          }
          else if (line_kind && strcmp(line_kind, "diff-add") == 0)
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h,
                           x1 - s, body_y0 + (r + 1) * h->line_h,
                           pal->diff_add_bg);
          else if (line_kind &&
                   (strcmp(line_kind, "diff-del") == 0 ||
                    strcmp(line_kind, "diff-delete") == 0))
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h,
                           x1 - s, body_y0 + (r + 1) * h->line_h,
                           pal->diff_del_bg);
          else if (line_kind &&
                   (strcmp(line_kind, "diff-replace") == 0 ||
                    strcmp(line_kind, "diff-repl") == 0))
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h,
                           x1 - s, body_y0 + (r + 1) * h->line_h,
                           pal->diff_replace_bg);
          else if (line_kind && (strcmp(line_kind, "user") == 0 ||
                   strcmp(line_kind, "text") == 0 ||
                   strcmp(line_kind, "reasoning") == 0)) {
            int is_user = strcmp(line_kind, "user") == 0;
            int shift_px =
                (int)llround((double)(scroll_x > 0 ? scroll_x : 0) * h->cell_w);
            int is_reason = strcmp(line_kind, "reasoning") == 0;
            int is_sub = ae->surface &&
                strcmp(ae->surface, "code-subagent") == 0;
            int ry = body_y0 + r * h->line_h, ry1 = ry + h->line_h;
            HostColor accent;

            /* Bred: main user cyan, main assistant/reasoning violet; in a
             * subagent lane assistant/reasoning green and lane-user violet. */
            if (is_user)
              accent = is_sub ? pal->syntax[SYN_FUNCTION]
                              : pal->syntax[SYN_STRING];
            else
              accent = is_sub ? pal->syntax[SYN_KEYWORD]
                              : pal->syntax[SYN_FUNCTION];
            code_accent = accent;
            if (is_reason) {
              code_fg = accent;
              code_fg_reason = 1;
            }
            {
              int max_cols;

              if (code_block_kind && line_kind &&
                  strcmp(code_block_kind, line_kind) == 0 &&
                  li >= code_block_lo && li <= code_block_hi) {
                max_cols = code_block_max_cols;
              }
              else {
                host_code_block_bounds(ae, li, line_kind, &code_block_lo,
                                       &code_block_hi);
                code_block_max_cols = host_code_block_max_cols(
                    h, ae, code_block_lo, code_block_hi);
                code_block_kind = line_kind;
                max_cols = code_block_max_cols;
              }
              if (is_user) {
                int right = host_code_box_right_x1(h, text_x0, text_x1, x1);
                int border = HOST_CODE_ROLE_BORDER_PX * s;
                int pad = HOST_CODE_INNER_PAD_PX * s;
                int text_right = right - border - pad;
                int block_left = text_right -
                                 (int)llround((double)max_cols * h->cell_w);

                if (block_left < text_x0)
                  block_left = text_x0;
                code_user = 1;
                code_text_x = block_left;
                if (block_left - pad < right)
                  host_fill_color_clipped(
                      b, block_left - pad - shift_px, ry, right - shift_px,
                      ry1, clip_x0, text_x1, pal->status_bg);
                if (right - border < right)
                  host_fill_color_clipped(b, right - border - shift_px, ry,
                                          right - shift_px, ry1, clip_x0,
                                          text_x1, accent);
              }
              else {
                int border = HOST_CODE_ROLE_BORDER_PX * s;
                int pad = HOST_CODE_INNER_PAD_PX * s;
                int bx0 = x0 + HOST_CODE_BOX_INSET_PX * s;
                int box_right =
                    host_code_box_right_x1(h, text_x0, text_x1, x1);
                int bx1 = text_x0 +
                          (int)llround((double)max_cols * h->cell_w) + pad;

                if (bx1 > box_right)
                  bx1 = box_right;
                if (bx1 < bx0 + border)
                  bx1 = bx0 + border;
                host_fill_color_clipped(b, bx0 - shift_px, ry,
                                        bx1 - shift_px, ry1, clip_x0, text_x1,
                                        pal->status_bg);
                host_fill_color_clipped(b, bx0 - shift_px, ry,
                                        bx0 + border - shift_px, ry1, clip_x0,
                                        text_x1, accent);
              }
            }
          }
        }
        if (is_compare) {
          line_kind = host_compare_line_kind(line_text);
          if (strcmp(line_kind, "add") == 0) {
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h, x1 - s,
                           body_y0 + (r + 1) * h->line_h, pal->diff_add_bg);
          } else if (strcmp(line_kind, "del") == 0) {
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h, x1 - s,
                           body_y0 + (r + 1) * h->line_h, pal->diff_del_bg);
          } else if (focused && li == compare_sel) {
            buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h, x1 - s,
                           body_y0 + (r + 1) * h->line_h,
                           pal->overlay_selected_bg);
          }
        }
        if (is_dir && dir_entry && host_dir_row_marked(ae, dir_entry->path))
          buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h, x1 - s,
                         body_y0 + (r + 1) * h->line_h, pal->status_bg);
        if (is_dir && li == ae->listing_cursor)
          buf_fill_color(b, x0 + 2 * s, body_y0 + r * h->line_h, x1 - s,
                         body_y0 + (r + 1) * h->line_h,
                         pal->dir_selected_bg);
        line_len = strlen(line_text);
        if (h->windowed_on)
          h->window_render_payload += line_len;
        if (occ.active)
          host_occurrence_draw_line(h, b, &occ, li, line_text, line_len,
                                    text_x0, body_y0 + r * h->line_h,
                                    scroll_x, text_x0, text_x1);
        if (ae && host_entry_is_text_editable(ae) &&
            !is_dir && !is_code) {
          int sel0 = 0;
          int sel1 = 0;

          if (host_service_selection_line(h, ae, v, li, line_text, line_len,
                                          &sel0, &sel1))
            host_draw_selection_span(h, b, text_x0,
                                     body_y0 + r * h->line_h, h->line_h,
                                     scroll_x, text_x0, text_x1, sel0, sel1);
        }
        if (search_bar_target && search_bar.qlen > 0) {
          is_has_start = host_search_bar_service_line_start(h, v, ae, li,
                                                         &is_start);
          (void)host_search_bar_line_prepare(&search_bar, li, line_text, line_len,
                                          is_start, is_has_start, &is_line);
          host_search_bar_draw_line_bg(h, b, &search_bar, &is_line, line_text,
                                    line_len, text_x0,
                                    body_y0 + r * h->line_h, scroll_x,
                                    text_x0, text_x1);
        }
        {
          int ts_line = 0;

          if (is_code)
            syntax_fetch_code_line(h, doc, li, line_text, line_len, line_kind,
                                   &spans, &n_spans);
          else if (!is_dir && !is_output && !is_compare) {
            if (ts_entry)
              ts_line = host_ts_take_line(h, li, line_text, line_len, &spans,
                                          &n_spans);
            if (!ts_line)
              syntax_fetch_line(h, doc, src_lang, li, line_text, line_len,
                                &spans, &n_spans);
          }
          if (is_output && ae && host_apt_is_search_surface(ae)) {
            int pkg_end = host_apt_package_prefix_len(line_text);

            if (pkg_end > 0) {
              apt_span.start = 0;
              apt_span.end = pkg_end;
              apt_span.cls = SYN_COMMENT;
              spans = &apt_span;
              n_spans = 1;
            }
          }
          if (!is_dir && !is_output && !is_code &&
              src_lang == SYN_LANG_OUTLINE)
            outline_colored = host_outline_line_color(h, line_text, line_len,
                                                      &outline_fg);
          baseline =
              (double)(body_y0 + r * h->line_h) + (double)h->ascent_px;
          if (is_code && line_kind && code_row &&
              !code_meta && !code_status &&
              h->view_search.active &&
              h->view_search.kind == HOST_VIEW_SEARCH_CODE &&
              h->view_search.qlen > 0 && ae && ae->id &&
              strcmp(ae->id, h->view_search.view_id) == 0) {
            double vs_x = (double)text_x0;
            int vs_scroll = code_scroll_x;

            if (code_user)
              vs_x = (double)code_text_x;
            else if (code_tool || code_instructions || code_compaction)
              vs_x += (double)(1 + 1) * h->cell_w;
            host_view_search_draw_matches(h, b, line_text, line_len, li, 0,
                                          vs_x, body_y0 + r * h->line_h,
                                          vs_scroll, clip_x0, text_x1);
          }
          if (is_dir && dir_row)
            host_draw_dir_row(h, b, ae, dir_row, dir_entry, scroll_x,
                              text_x0, (int)llround(baseline), body_y0,
                              content_bottom, text_x1);
          else if (is_dir && ae->listing_entries == 0 && line_len == 0 &&
                   li == 0)
            host_dir_draw_cell(h, b, "Empty directory", HOST_DIR_NAME_COL, 0,
                               0, scroll_x, text_x0, (int)llround(baseline),
                               body_y0, content_bottom, text_x1,
                               pal->text_dim);
          else if (code_fg_reason) {
            double pen_x = (double)text_x0;
            int pen_scroll = code_scroll_x;

            if (is_code) {
              pen_x -= (double)(code_scroll_x > 0 ? code_scroll_x : 0) *
                       h->cell_w;
              pen_scroll = 0;
            }
            draw_expanded_line_colored(h, b, line_text, line_len,
                                       pen_x, baseline, clip_x0,
                                       body_y0, text_x1, content_bottom, 1,
                                       spans, n_spans, ts_line, pen_scroll,
                                       code_fg);
          }
          else if (is_code && code_status)
            host_code_draw_status_row(h, b, ae, baseline, text_x0, text_x1,
                                      x0, x1, body_y0 + r * h->line_h, s);
          else if (is_code && code_meta)
            host_code_draw_meta_row(h, b, ae, code_row, li, line_kind,
                                    baseline, text_x0, text_x1, x0, x1,
                                    body_y0 + r * h->line_h, s);
          else if (is_code && code_instructions)
            host_code_draw_disclosure_row(h, b, "instructions", line_text,
                                          line_len, baseline, text_x0,
                                          clip_x0, body_y0, text_x1,
                                          content_bottom, code_scroll_x,
                                          code_row);
          else if (is_code && code_compaction)
            host_code_draw_disclosure_row(h, b, "compaction", line_text,
                                          line_len, baseline, text_x0,
                                          clip_x0, body_y0, text_x1,
                                          content_bottom, code_scroll_x,
                                          code_row);
          else if (is_code && code_tool)
            host_code_draw_disclosure_row(h, b, "tool", line_text, line_len,
                                          baseline, text_x0, clip_x0, body_y0,
                                          text_x1, content_bottom, code_scroll_x,
                                          code_row);
          else if (is_code && code_user) {
            double pen_x = (double)code_text_x -
                           (double)(code_scroll_x > 0 ? code_scroll_x : 0) *
                               h->cell_w;

            draw_expanded_line_colored(h, b, line_text, line_len, pen_x,
                                       baseline, clip_x0, body_y0, text_x1,
                                       content_bottom, 1, spans, n_spans,
                                       ts_line, 0, pal->text_primary);
          }
          else if (is_code && code_row &&
                   (code_row->n_spans > 0 || code_row->code_block)) {
            const SyntaxSpan *md_syntax = NULL;
            int md_nsyntax = 0;
            HostColor alt_bg = (line_kind &&
                                (strcmp(line_kind, "tool-output") == 0 ||
                                 strcmp(line_kind, "tool") == 0))
                                   ? pal->status_bg
                                   : pal->background;
            int right_limit = text_x1;

            if (!(line_kind &&
                  (strcmp(line_kind, "tool-output") == 0 ||
                   strcmp(line_kind, "tool") == 0))) {
              int box_right =
                  host_code_box_right_x1(h, text_x0, text_x1, x1);
              int pad = HOST_CODE_INNER_PAD_PX * s;
              int box_content = box_right - pad;
              int box_w =
                  text_x0 +
                  (int)llround((double)code_block_max_cols * h->cell_w);

              /* Keep the message box's right inner pad outside the code fill
               * and label, including when the box is clamped to the pane. */
              if (code_block_max_cols <= 0 || box_w > box_content)
                box_w = box_content;
              right_limit = box_w;
              if (right_limit < text_x0)
                right_limit = text_x1;
            }

            if (code_row->code_block && code_row->block_cols > 0) {
              int shift_px = (int)llround(
                  (double)(scroll_x > 0 ? scroll_x : 0) * h->cell_w);
              int bx0 = text_x0;
              int bx1 = text_x0 + (int)llround((double)code_row->block_cols *
                                               h->cell_w);
              int by0 = body_y0 + r * h->line_h;
              int by1 = by0 + h->line_h;

              /* Leave the Markdown code-prefix pad on the message background
               * so the code fill begins at the first code character; the
               * language label is the first line of the same block and shares
               * that left edge. */
              if (code_row->code_pad_cols > 0) {
                bx0 += (int)llround((double)code_row->code_pad_cols *
                                    h->cell_w);
              }
              if (bx0 > right_limit)
                bx0 = right_limit;
              if (bx1 > right_limit)
                bx1 = right_limit;
              if (by1 > content_bottom)
                by1 = content_bottom;
              host_fill_color_clipped(b, bx0 - shift_px, by0, bx1 - shift_px,
                                      by1, clip_x0, text_x1, alt_bg);
            }
            if (code_row->code_lang && code_row->code_lang[0]) {
              char mddoc[HOST_SYNTAX_DOC_MAX];

              snprintf(mddoc, sizeof(mddoc), "mdrow:%s",
                       ae && ae->id ? ae->id : "");
              md_syntax = host_markdown_fetch_row_syntax(
                  h, mddoc, code_row->code_lang, li, line_text, line_len,
                  &md_nsyntax);
            }
            host_markdown_draw_styled_row(
                h, b, code_row->spans, code_row->n_spans, md_syntax,
                md_nsyntax, line_text, text_x0, baseline, clip_x0, body_y0,
                text_x1, content_bottom, code_scroll_x, pal->text_primary,
                alt_bg);
            if (code_row->code_label && code_row->code_label[0] &&
                code_row->code_block && code_row->block_cols > 0) {
              const char *label = code_row->code_label;
              int lcols = display_width_segment(label, strlen(label), NULL);
              int shift_px = (int)llround(
                  (double)(scroll_x > 0 ? scroll_x : 0) * h->cell_w);
              int bx1 = text_x0 + (int)llround((double)code_row->block_cols *
                                               h->cell_w);
              double lx;

              if (bx1 > right_limit)
                bx1 = right_limit;
              lx = (double)bx1 - (double)lcols * h->cell_w - (double)shift_px;
              if (lx < (double)text_x0 - (double)shift_px)
                lx = (double)text_x0 - (double)shift_px;
              draw_text_run(h, b, label, strlen(label), lx, baseline, clip_x0,
                            body_y0, text_x1, content_bottom,
                            pal->syntax[SYN_CONSTANT], 0);
            }
          }
          else if (outline_colored)
            draw_expanded_line_colored(h, b, line_text, line_len,
                                       (double)text_x0, baseline, clip_x0,
                                       body_y0, text_x1, content_bottom, 1,
                                       spans, n_spans, ts_line, code_scroll_x,
                                       outline_fg);
          else if (is_compare) {
            HostColor cfg = pal->text_primary;

            if (line_kind && (strcmp(line_kind, "file") == 0 ||
                              strcmp(line_kind, "meta") == 0 ||
                              strcmp(line_kind, "truncated") == 0))
              cfg = pal->text_dim;
            else if (line_kind && strcmp(line_kind, "hunk") == 0)
              cfg = pal->text_emph;
            draw_expanded_line_colored(h, b, line_text, line_len,
                                       (double)text_x0, baseline, clip_x0,
                                       body_y0, text_x1, content_bottom, 1,
                                       spans, n_spans, ts_line, code_scroll_x,
                                       cfg);
          }
          else {
            double pen_x = (double)text_x0;
            int pen_scroll = code_scroll_x;

            if (is_code) {
              pen_x -= (double)(code_scroll_x > 0 ? code_scroll_x : 0) *
                       h->cell_w;
              pen_scroll = 0;
            }
            draw_expanded_line(h, b, line_text, line_len, pen_x, baseline,
                               clip_x0, body_y0, text_x1, content_bottom, 1,
                               spans, n_spans, ts_line, pen_scroll);
          }

        }
        if (search_bar_target && is_line.has_current)
          host_search_bar_draw_line_current_text(
              h, b, &is_line, line_text, line_len, text_x0, baseline,
              scroll_x, text_x0, text_x1, body_y0 + r * h->line_h);
        if (is_code && code_row && code_row->n_actions > 0 &&
            (li == code_sel ||
             (line_kind && strcmp(line_kind, "permission") == 0))) {
          int chip_col =
              display_width_segment(line_text, line_len, NULL) +
              (code_tool ? HOST_CODE_TOOL_PREFIX_COLS : 0) +
              HOST_CODE_ACTION_GAP;
          int ai;

          for (ai = 0; ai < code_row->n_actions; ai++) {
            char chip[160];
            int cw;

            host_code_action_chip_text(code_row, ai, chip, sizeof(chip));
            cw = display_width_segment(chip, strlen(chip), NULL);
            if (chip[0]) {
              double cpen = (double)text_x0 +
                            (double)(chip_col - scroll_x) * h->cell_w;

              draw_text_run(h, b, chip, strlen(chip), cpen, baseline,
                            clip_x0, body_y0, text_x1, content_bottom,
                            li == code_sel ? pal->text_emph
                                           : pal->text_primary,
                            0);
            }
            chip_col += cw + 1;
          }
        }
        if (ae && host_entry_is_text_editable(ae) &&
            li == ae->point_line) {
          int uy = body_y0 + (r + 1) * h->line_h - s;
          int ux0 = editable_gutter ? gutter_right : x0 + 2 * s;

          if (uy < body_y0 + r * h->line_h)
            uy = body_y0 + r * h->line_h;
          /* Focused: same orange as the current-line gutter number; inactive:
           * 40% orange active_line_dim (todo 164). */
          buf_fill_color(b, ux0, uy, x1 - s, uy + s,
                         host_active_line_color(pal, focused));
        }
      }
      if (editable_gutter && gutter_bottom > body_y0 &&
          gutter_right > gutter_left) {
        int bx0 = gutter_right - s;

        if (bx0 < gutter_left)
          bx0 = gutter_left;
        buf_fill_color(b, bx0, body_y0, gutter_right, gutter_bottom,
                       pal->gutter_border);
      }
    }
    if (out_footer)
      host_output_footer_draw(h, b, &out_fg);
    if (focused && ae && host_entry_is_text_editable(ae)) {
      int line = ae->point_line;
      int poff = -1;
      int pcol = 0;
      int col = host_service_cursor_display_col(h, v, ae, &line, &poff,
                                                &pcol);

      if (line >= p->first_line && line < p->first_line + content_rows) {
        int row = line - p->first_line;
        int vcol = col - scroll_x;
        int cy = content_y0 + row * h->line_h;
        int cw = 2 * s;

        h->cursor_x = col;
        h->cursor_y = line;
        h->cursor_display_col = col;
        h->cursor_point_offset = poff;
        h->cursor_point_col = pcol;
        if (vcol >= 0 && vcol < content_cols) {
          int cx = text_x0 + (int)llround((double)vcol * h->cell_w);

          if (cx >= text_x0 && cx < text_x1) {
            if (cw < 2)
              cw = 2;
            /* Cursor block shares the active-line/gutter-active orange. */
            buf_fill_color(b, cx, cy + s, cx + cw, cy + h->line_h - s,
                           pal->cursor);
          }
        }
      }
    }
    {
      HostColumnIndicatorGeom col_g;

      /* Todo 167: overlay after pane content/cursor, below disk popup,
       * scrollbars and later prompt/menu overlays. */
      memset(&col_g, 0, sizeof(col_g));
      if (host_column_indicator_service_pane_geom(h, v, p, b->w, &col_g) &&
          col_g.visible)
        host_draw_column_indicator(h, b, &col_g);
    }
    if (ml_label_ok || (is_dir && !host_utility_view_visible_on_pane(h, p))) {
      int ext_y0 = y0 + h->line_h;
      int ext_y1 = y0 + host_modeline_row_height(h);
      int ext_x0 = is_dir && !host_utility_view_visible_on_pane(h, p)
                       ? text_x0 : x0;

      if (ext_y1 > ext_y0 && ext_y1 > y0)
        buf_fill_color(b, ext_x0, ext_y0, x1, ext_y1, pal->status_bg);
    }
    if (disk_pg_ok)
      host_disk_popup_draw_geom(h, b, &disk_pg);
    if (has_v)
      host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_SERVICE_PANE, pane_key);
    if (has_h)
      host_draw_scrollbar(h, b, &gh, HOST_SB_TARGET_SERVICE_PANE, pane_key);
  }
}


HostColor host_prompt_panel_input_fill(const HostPalette *pal) {
  HostColor c = pal->prompt_bg;

  if (c.r == pal->background.r && c.g == pal->background.g &&
      c.b == pal->background.b)
    c = pal->status_bg;
  if (c.r == pal->status_bg.r && c.g == pal->status_bg.g &&
      c.b == pal->status_bg.b) {
    c.r = (unsigned char)(((int)c.r * 8 + (int)pal->text_dim.r * 2) / 10);
    c.g = (unsigned char)(((int)c.g * 8 + (int)pal->text_dim.g * 2) / 10);
    c.b = (unsigned char)(((int)c.b * 8 + (int)pal->text_dim.b * 2) / 10);
  }
  if (c.r == pal->background.r && c.g == pal->background.g &&
      c.b == pal->background.b)
    c = pal->prompt_bg;
  return c;
}


static void draw_prompt_panel_for_pane(Host *h, ShmBuffer *b,
                                       const ServicePane *pane) {
  const HostPalette *pal;
  HostPromptPanelGeom g;
  int s;
  int pad;
  int line_h;
  size_t tlen;
  size_t cursor;
  char pbuf[2048];
  char pane_esc[160];
  char title_esc[640];
  char key[768];

  if (!h || !b || !host_prompt_panel_kind(h))
    return;
  if (!host_prompt_panel_geom_for_pane(h, pane, b->w, b->h, &g))
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  pad = 2 * s;
  if (pad < 1)
    pad = 1;
  line_h = g.line_h > 0 ? g.line_h : 1;
  tlen = strlen(h->host_prompt_text);
  cursor = h->host_prompt_cursor <= tlen ? h->host_prompt_cursor : tlen;

  /* Panel body fill uses the active buffer background; header, input field
   * fill and under-list rows use palette tokens so the panel/input stand out
   * while shifted content remains readable. The panel has one border: a
   * single prompt_border line on the edge separating it from buffer content —
   * bottom for top-anchored panels, top for bottom-anchored Code prompt/steer
   * panels (Bred `.code-prompt-w` border-top). */
  buf_fill_color(b, g.x0, g.y0, g.x1, g.y1, pal->background);
  if (g.title[0]) {
    const char *log_title = g.title;

    if (strcmp(h->host_prompt_kind, "process-signal") == 0)
      log_title = "Send signal to <redacted>?";
    host_ui_text_log(h, "prompt-panel", log_title);
  }
  if (g.header_rows > 0) {
    buf_fill_color(b, g.x0, g.header_y0, g.x1, g.header_y1,
                   pal->status_bg);
    if (g.icon_w >= 6 && g.icon_h >= 6)
      host_draw_mode_icon(h, b, g.icon_kind, g.icon_name,
                          NULL, g.icon_x, g.icon_y, g.icon_w, s,
                          pal->text_emph, g.x0, g.header_y0, g.x1,
                          g.header_y1);
    if (g.title[0] && g.text_x1 > g.text_x) {
      int top_panel = !host_prompt_panel_bottom_kind(h);
      double baseline = (double)g.header_y0 + (double)h->ascent_px;

      if (top_panel)
        baseline += (double)((s + 1) / 2);
      if (baseline > (double)g.header_y1)
        baseline = (double)g.header_y1;
      if (top_panel)
        draw_text_run_modeline(h, b, g.title, strlen(g.title),
                               (double)g.text_x, baseline, g.text_x,
                               g.header_y0, g.text_x1, g.header_y1,
                               pal->text_emph);
      else
        draw_text_run(h, b, g.title, strlen(g.title), (double)g.text_x,
                      baseline, g.text_x, g.header_y0, g.text_x1, g.header_y1,
                      pal->text_emph, 0);
    }
    if (g.header_rows > 0) {
      HostPromptMetaGeom mg;
      const char *enter = "\xe2\x86\xb5";
      double meta_baseline = (double)g.header_y0 + (double)h->ascent_px;

      if (!host_prompt_panel_bottom_kind(h))
        meta_baseline += (double)((s + 1) / 2);
      if (meta_baseline > (double)g.header_y1)
        meta_baseline = (double)g.header_y1;
      if (host_code_prompt_enter_geom(h, &g, &mg)) {
        if (mg.model[0])
          draw_text_run(h, b, mg.model, strlen(mg.model), mg.model_x,
                        meta_baseline, g.x0, g.header_y0, g.x1, g.header_y1,
                        pal->text_dim, 0);
        draw_text_run(h, b, enter, strlen(enter), mg.enter_x, meta_baseline,
                      g.x0, g.header_y0, g.x1, g.header_y1, pal->text_emph,
                      0);
        if (strcmp(mg.model, h->code_prompt_meta_key) != 0) {
          snprintf(h->code_prompt_meta_key, sizeof(h->code_prompt_meta_key),
                   "%s", mg.model);
          printf("info code_prompt_meta kind=%s model=\"%s\" enter=1 "
                 "source=render\n", g.kind, mg.model);
          fflush(stdout);
        }
      }
    }
  }
  if (g.input_rows > 0) {
    HostColor fill = host_prompt_panel_input_fill(pal);
    int clip_x0 = g.input_text_x0;
    int clip_x1 = g.input_text_x1;
    int clip_y0 = g.input_y0 + pad;
    int clip_y1 = g.input_y1 - pad;
    double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
    const char *text = h->host_prompt_text;
    size_t len = strlen(text);
    int cols = g.input_cols > 0 ? g.input_cols : 1;
    int last_vis = g.input_scroll_line + g.input_rows;
    int vis_row = 0;
    int have_mark = 0;
    size_t sel_lo = 0;
    size_t sel_hi = 0;
    size_t pos = 0;

    if (clip_y1 <= clip_y0) {
      clip_y0 = g.input_y0;
      clip_y1 = g.input_y1;
    }
    if (clip_x1 <= clip_x0) {
      clip_x0 = g.input_x0;
      clip_x1 = g.input_x1;
    }
    buf_fill_color(b, g.input_x0, clip_y0, g.input_x1, clip_y1, fill);
    if (h->prompt_editor && slice_has_mark(h->prompt_editor) &&
        slice_mark_active(h->prompt_editor)) {
      size_t mark = slice_mark(h->prompt_editor);

      if (mark > len)
        mark = len;
      if (mark != cursor) {
        have_mark = 1;
        if (mark < cursor) {
          sel_lo = mark;
          sel_hi = cursor;
        }
        else {
          sel_lo = cursor;
          sel_hi = mark;
        }
      }
    }
    for (;;) {
      size_t row_start = 0;
      size_t row_end = 0;
      size_t row_next = 0;
      int row_nl = 0;
      int more;

      more = host_prompt_wrap_next(text, len, pos, cols, &row_start, &row_end,
                                   &row_next, &row_nl);
      if (vis_row >= g.input_scroll_line && vis_row < last_vis) {
        int out_row = vis_row - g.input_scroll_line;
        int row_y = g.input_y0 + out_row * line_h;

        if (have_mark) {
          size_t is = row_start > sel_lo ? row_start : sel_lo;
          size_t ie = row_end < sel_hi ? row_end : sel_hi;
          int has_sel = 0;
          int c0 = 0;
          int c1 = 0;

          if (is < ie) {
            has_sel = 1;
            c0 = display_width_segment(text + row_start, is - row_start, NULL);
            c1 = display_width_segment(text + row_start, ie - row_start, NULL);
          }
          else if (row_start == row_end && sel_lo <= row_start &&
                   sel_hi > row_start) {
            has_sel = 1;
            c0 = 0;
            c1 = 0;
          }
          if (has_sel) {
            int x0 = g.input_text_x0 + (int)llround((double)c0 * cw);
            int x1 = g.input_text_x0 + (int)llround((double)c1 * cw);
            int y0 = row_y;
            int y1 = row_y + line_h;

            if (row_nl && sel_hi > row_end)
              x1 += (int)llround(cw);
            if (x1 <= x0)
              x1 = x0 + (int)llround(cw);
            if (x0 < clip_x0)
              x0 = clip_x0;
            if (x1 > clip_x1)
              x1 = clip_x1;
            if (y0 < clip_y0)
              y0 = clip_y0;
            if (y1 > clip_y1)
              y1 = clip_y1;
            if (x1 > x0 && y1 > y0)
              buf_fill_color(b, x0, y0, x1, y1, pal->selection_bg);
          }
        }
        if (row_end > row_start) {
          size_t dn = 0;
          size_t k;
          double baseline = (double)row_y + (double)h->ascent_px;

          for (k = row_start; k < row_end && dn + 1 < sizeof(pbuf); k++) {
            unsigned char c = (unsigned char)text[k];

            if (c < 0x20 || c == 0x7f)
              c = ' ';
            pbuf[dn++] = (char)c;
          }
          pbuf[dn] = '\0';
          if (baseline > (double)row_y + (double)line_h)
            baseline = (double)row_y + (double)line_h;
          if (dn > 0)
            draw_text_run(h, b, pbuf, dn, (double)g.input_text_x0, baseline,
                          clip_x0, row_y, clip_x1, row_y + line_h,
                          pal->text_emph, 0);
        }
      }
      if (!more)
        break;
      pos = row_next;
      vis_row++;
      if (vis_row >= last_vis)
        break;
    }
    if (len == 0 && h->host_prompt_placeholder[0]) {
      /* Ghost at-point path hint when the prompt text is empty (todo 159):
       * drawn dim from the input left edge, sanitized/clipped to input cols;
       * never part of prompt text/logs. */
      const char *ph = h->host_prompt_placeholder;
      size_t phlen = strlen(ph);
      size_t ppos = 0;
      size_t gdn = 0;
      int gcol = 0;
      double baseline = (double)g.input_y0 + (double)h->ascent_px;

      if (baseline > (double)g.input_y1)
        baseline = (double)g.input_y1;
      while (ppos < phlen && gdn + 1 < sizeof(pbuf) && gcol < cols) {
        uint32_t cp2 = 0;
        int v2 = 0;
        size_t st2 = host_utf8_decode(ph, phlen, ppos, &cp2, &v2);
        int w2;
        size_t kk;

        if (st2 < 1)
          st2 = 1;
        w2 = host_cp_display_width(cp2, v2);
        if (w2 < 0)
          w2 = 0;
        for (kk = 0; kk < st2 && gdn + 1 < sizeof(pbuf); kk++) {
          unsigned char c2 = (unsigned char)ph[ppos + kk];

          if (c2 < 0x20 || c2 == 0x7f)
            c2 = ' ';
          pbuf[gdn++] = (char)c2;
        }
        gcol += w2;
        ppos += st2;
      }
      pbuf[gdn] = '\0';
      if (gdn > 0)
        draw_text_run(h, b, pbuf, gdn, (double)g.input_text_x0, baseline,
                      clip_x0, clip_y0, clip_x1, clip_y1, pal->text_dim, 0);
    }
    if (g.cursor_visible) {
      int bw = 2 * s;
      int cx = g.cursor_x;
      int c_row = g.input_line - g.input_scroll_line;
      int row_y = g.input_y0 + c_row * line_h;
      int cy0 = row_y + pad;
      int cy1 = row_y + line_h - pad;

      if (cy0 < g.input_y0)
        cy0 = g.input_y0;
      if (cy1 > g.input_y1)
        cy1 = g.input_y1;
      if (cy1 <= cy0) {
        cy0 = row_y < g.input_y0 ? g.input_y0 : row_y;
        cy1 = cy0 + line_h;
        if (cy1 > g.input_y1)
          cy1 = g.input_y1;
      }
      if (bw < 2)
        bw = 2;
      if (cx < g.input_x0 + pad)
        cx = g.input_x0 + pad;
      if (cx + bw > g.input_x1 - pad)
        cx = g.input_x1 - pad - bw;
      if (cx < g.input_x0)
        cx = g.input_x0;
      if (cx + bw <= g.input_x1)
        buf_fill_color(b, cx, cy0, cx + bw, cy1, pal->cursor);
    }
  }
  if (g.under_rows > 0) {
    if (g.under_kind == 1) {
      int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
      int rec_count = is_dir ? h->host_recent_dir_count
                             : h->host_recent_file_count;
      int i;

      for (i = 0; i < g.under_visible; i++) {
        int idx = g.under_top + i;
        int ry = g.under_y0 + i * line_h;
        double baseline;

        if (idx < 0 || idx >= g.under_count)
          break;
        if (ry + line_h > g.under_y1)
          break;
        if (idx == g.under_selected)
          buf_fill_color(b, g.x0 + 2 * s, ry, g.x1 - 2 * s, ry + line_h,
                         pal->overlay_selected_bg);
        baseline = (double)ry + (double)h->ascent_px;
        draw_text_run(h, b, h->host_prompt_suggest[idx],
                      strlen(h->host_prompt_suggest[idx]),
                      (double)(g.x0 + 6 * s), baseline, g.x0, ry, g.x1,
                      ry + line_h,
                      idx == g.under_selected ? pal->text_emph
                                              : pal->text_primary, 0);
      }
      {
        int rec_header =
            (g.under_rows >= 2 && g.under_rec_shown > 0) ? 1 : 0;
        int rec_row = g.under_rec_y;

        if (rec_header && rec_row < g.under_rows) {
          int ry = g.under_y0 + rec_row * line_h;
          double baseline;

          if (ry + line_h <= g.under_y1) {
            baseline = (double)ry + (double)h->ascent_px;
            draw_text_run(h, b, "Recent:", 7, (double)(g.x0 + 6 * s),
                          baseline, g.x0, ry, g.x1, ry + line_h,
                          pal->text_dim, 0);
            rec_row++;
          }
          else
            rec_row = g.under_rows;
        }
        for (i = 0; i < g.under_rec_shown && rec_row < g.under_rows; i++) {
          int ridx = g.under_rec_top + i;
          int ry = g.under_y0 + rec_row * line_h;
          double baseline;
          char line[640];
          const char *rec;

          if (ridx < 0 || ridx >= rec_count)
            break;
          if (ry + line_h > g.under_y1)
            break;
          if (ridx == g.under_rec_selected)
            buf_fill_color(b, g.x0 + 2 * s, ry, g.x1 - 2 * s, ry + line_h,
                           pal->overlay_selected_bg);
          rec = is_dir ? h->host_recent_dirs[ridx]
                       : h->host_recent_files[ridx];
          snprintf(line, sizeof(line), "  %.512s", rec ? rec : "");
          baseline = (double)ry + (double)h->ascent_px;
          draw_text_run(h, b, line, strlen(line), (double)(g.x0 + 6 * s),
                        baseline, g.x0, ry, g.x1, ry + line_h,
                        ridx == g.under_rec_selected ? pal->text_emph
                                                     : pal->text_dim, 0);
          rec_row++;
        }
      }
    }
    else if (g.under_kind == 2) {
      int count = h->host_prompt_mounts_count;
      int list_rows = g.under_visible;
      int selected = 0;
      int i;
      char header[256];
      char mkey[512];

      for (i = 0; i < count; i++)
        if (h->host_prompt_mounts_selected[i])
          selected++;
      snprintf(header, sizeof(header), "Mounts (%d/%d)  %s%s", selected,
               count, h->host_prompt_mounts_focus ? "title" : "mounts",
               h->host_prompt_mounts_truncated ? "  [truncated]" : "");
      host_ui_text_log(h, "code-mounts", header);
      {
        double baseline = (double)g.under_y0 + (double)h->ascent_px;

        draw_text_run(h, b, header, strlen(header),
                      (double)(g.x0 + 6 * s), baseline, g.x0, g.under_y0,
                      g.x1, g.under_y0 + line_h <= g.under_y1
                                ? g.under_y0 + line_h : g.under_y1,
                      pal->text_emph, 0);
      }
      if (count <= 0 && g.under_rows > 1) {
        int ry = g.under_y0 + line_h;
        double baseline = (double)ry + (double)h->ascent_px;
        const char *msg = "(no mount candidates)";

        draw_text_run(h, b, msg, strlen(msg), (double)(g.x0 + 6 * s),
                      baseline, g.x0, ry, g.x1,
                      ry + line_h <= g.under_y1 ? ry + line_h : g.under_y1,
                      pal->text_dim, 0);
      }
      for (i = 0; i < list_rows; i++) {
        int idx = g.under_top + i;
        int ry = g.under_y0 + (i + 1) * line_h;
        int is_cursor = idx == h->host_prompt_mounts_cursor;
        char line[HOST_CODE_MOUNT_LABEL_CAP + 64];
        double baseline;

        if (idx < 0 || idx >= count)
          break;
        if (ry + line_h > g.under_y1)
          break;
        if (is_cursor && h->host_prompt_mounts_focus)
          buf_fill_color(b, g.x0 + 2 * s, ry, g.x1 - 2 * s, ry + line_h,
                         pal->overlay_selected_bg);
        snprintf(line, sizeof(line), "%s %.160s%s",
                 h->host_prompt_mounts_selected[idx] ? "\xE2\x9C\x93"
                                                     : "\xC2\xB7",
                 h->host_prompt_mounts_label[idx],
                 h->host_prompt_mounts_ro[idx] ? "  read-only" : "");
        baseline = (double)ry + (double)h->ascent_px;
        draw_text_run(h, b, line, strlen(line),
                      (double)(g.x0 + 6 * s), baseline, g.x0, ry, g.x1,
                      ry + line_h,
                      is_cursor && h->host_prompt_mounts_focus
                          ? pal->text_emph : pal->text_primary, 0);
      }
      snprintf(mkey, sizeof(mkey), "%s|%d|%d,%d,%d,%d|%d|%d|%d|%d|%d",
               host_theme_name(h), s, g.x0, g.under_y0, g.x1 - g.x0,
               g.under_y1 - g.under_y0, count, selected,
               h->host_prompt_mounts_cursor, g.under_top,
               h->host_prompt_mounts_focus);
      if (strcmp(mkey, h->host_prompt_mounts_render_key) != 0) {
        snprintf(h->host_prompt_mounts_render_key,
                 sizeof(h->host_prompt_mounts_render_key), "%s", mkey);
        printf("info code_mounts_render active=1 kind=code-new theme=%s "
               "scale=%d x=%d y=%d w=%d h=%d rows=%d count=%d selected=%d "
               "cursor=%d scroll=%d focus=%s truncated=%d source=render\n",
               host_theme_name(h), s, g.x0, g.under_y0, g.x1 - g.x0,
               g.under_y1 - g.under_y0, list_rows, count, selected,
               h->host_prompt_mounts_cursor, g.under_top,
               h->host_prompt_mounts_focus ? "mounts" : "title",
               h->host_prompt_mounts_truncated);
      }
    }
  }
  if (host_prompt_panel_bottom_kind(h)) {
    if (g.y0 + s <= g.y1)
      buf_fill_color(b, g.x0, g.y0, g.x1, g.y0 + s, pal->prompt_border);
  }
  else if (g.y1 - s >= g.y0)
    buf_fill_color(b, g.x0, g.y1 - s, g.x1, g.y1, pal->prompt_border);
  snprintf(key, sizeof(key),
           "%s|%s|%s|%d,%d,%d,%d|h=%d|i=%d|u=%d|shift=%d|inset=%d|cur=%zu|col=%d|"
           "scroll=%d|line=%d|iscroll=%d|wrap=%d|uc=%d,%d,%d,%d,%d|"
           "ur=%d,%d,%d,%d,%d|%s|%s|f=%d",
           g.kind, host_theme_name(h), g.pane, g.x0, g.y0, g.x1 - g.x0,
           g.y1 - g.y0, g.header_rows, g.input_rows, g.under_rows,
           g.content_shift, g.inset_rows, cursor, g.cursor_col, g.scroll_col,
           g.input_line, g.input_scroll_line, g.input_wrap_rows,
           g.under_kind, g.under_count, g.under_top, g.under_selected,
           g.under_visible, g.under_rec_top, g.under_rec_shown,
           g.under_rec_y, g.under_rec_selected, g.under_rec_count, g.title,
           g.icon_name, host_prompt_focused(h));
  if (strcmp(key, h->host_prompt_panel_log_key) != 0) {
    snprintf(h->host_prompt_panel_log_key,
             sizeof(h->host_prompt_panel_log_key), "%s", key);
    const char *log_title =
        strcmp(h->host_prompt_kind, "process-signal") == 0
            ? "Send signal to <redacted>?"
            : g.title;

    log_escape_text_limit(g.pane, pane_esc, sizeof(pane_esc), 120);
    log_escape_text_limit(log_title, title_esc, sizeof(title_esc), 240);
    printf("info host_prompt_panel active=1 kind=%s theme=%s scale=%d "
           "pane=%s x=%d y=%d w=%d h=%d header_row=%d input_row=%d "
           "header_rows=%d input_rows=%d under_rows=%d header_y=%d "
           "input_y=%d under_y=%d content_y=%d content_shift=%d "
           "inset=%d content_rows=%d font_px=%d cursor=%zu cursor_col=%d "
           "scroll_col=%d input_line=%d input_scroll=%d wrap_rows=%d "
           "input_cols=%d cursor_x=%d input_x=%d input_w=%d "
           "under_kind=%d under_count=%d under_visible=%d "
           "under_selected=%d under_top=%d under_rec_count=%d "
           "under_rec_shown=%d under_rec_y=%d under_rec_top=%d "
           "under_rec_selected=%d anchor=%s anchor_rows=%d "
           "icon=%s title=\"%s\" source=render\n",
           g.kind, host_theme_name(h), s, pane_esc[0] ? pane_esc : "-",
           g.x0, g.y0, g.x1 - g.x0, g.y1 - g.y0, 0,
           (g.input_y0 - g.y0) / line_h, g.header_rows, g.input_rows,
           g.under_rows, g.header_y0, g.input_y0, g.under_y0,
           g.content_y0, g.content_shift, g.inset_rows, g.content_rows,
           g.font_px, cursor,
           g.cursor_col, g.scroll_col, g.input_line, g.input_scroll_line,
           g.input_wrap_rows, g.input_cols, g.cursor_x, g.input_x0,
           g.input_x1 - g.input_x0, g.under_kind, g.under_count,
           g.under_visible, g.under_selected, g.under_top,
           g.under_rec_count, g.under_rec_shown, g.under_rec_y,
           g.under_rec_top, g.under_rec_selected,
           g.bottom_anchor == 2 ? "content" :
           (g.bottom_anchor == 1 ? "pane" : "top"), g.anchor_rows,
           g.icon_name[0] ? g.icon_name : "-",
           title_esc);
  }
}


static void draw_prompt_panel(Host *h, ShmBuffer *b) {
  if (!h || !b || !host_prompt_panel_kind(h))
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int i;

      for (i = 0; i < v->n_panes; i++) {
        if (host_prompt_on_pane(h, &v->panes[i]))
          draw_prompt_panel_for_pane(h, b, &v->panes[i]);
      }
      return;
    }
  }
  draw_prompt_panel_for_pane(h, b, NULL);
}


static void draw_goto_line_band(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  HostPromptBandGeom g;
  int s = h && h->scale > 0 ? h->scale : 1;
  int border;
  int text_x;
  double baseline;
  char text[2200];
  size_t cursor, plen, tlen;
  int cols;
  double cx;
  int bx;
  char key[512];

  if (!h || !host_prompt_band_geom(h, b->w, &g))
    return;
  border = s;
  if (border < 1)
    border = 1;
  buf_fill_color(b, g.x0, g.y0, g.x1, g.y1, pal->prompt_bg);
  if (g.y1 - border >= g.y0)
    buf_fill_color(b, g.x0, g.y1 - border, g.x1, g.y1, pal->prompt_border);
  snprintf(text, sizeof(text), "goto line: %s",
           h->host_prompt_text[0] ? h->host_prompt_text : "");
  text_x = g.x0 + 4 * s;
  baseline = (double)g.y0 +
             (double)(h->ascent_px > 0 ? h->ascent_px : (g.y1 - g.y0) * 3 / 4);
  draw_text_run(h, b, text, strlen(text), (double)text_x, baseline,
                g.x0 + border, g.y0 + border, g.x1 - border,
                g.y1 - border, pal->text_primary, 0);
  tlen = strlen(h->host_prompt_text);
  cursor = h->host_prompt_cursor <= tlen ? h->host_prompt_cursor : tlen;
  plen = strlen("goto line: ");
  cols = display_width_segment("goto line: ", plen, NULL) +
         display_width_segment(h->host_prompt_text, cursor, NULL);
  cx = (double)text_x + (double)cols * (h->cell_w > 0.0 ? h->cell_w : 9.0);
  bx = (int)llround(cx);
  if (bx + 2 * s > g.x1 - border)
    bx = g.x1 - border - 2 * s;
  if (bx < g.x0 + border)
    bx = g.x0 + border;
  if (bx + 2 * s <= g.x1 - border)
    buf_fill_color(b, bx, g.y0 + border, bx + 2 * s, g.y1 - border,
                   pal->cursor);
  snprintf(key, sizeof(key), "%s|%s|%d,%d,%d,%d|%s",
           h->host_prompt_kind, host_theme_name(h), g.x0, g.y0,
           g.x1 - g.x0, g.y1 - g.y0, g.pane);
  if (strcmp(key, h->host_prompt_band_log_key) != 0) {
    snprintf(h->host_prompt_band_log_key, sizeof(h->host_prompt_band_log_key),
             "%s", key);
    printf("info host_prompt_band active=1 kind=goto-line inline=1 pane=%s "
           "x=%d y=%d w=%d h=%d content_shift=%d source=render\n",
           g.pane[0] ? g.pane : "-", g.x0, g.y0, g.x1 - g.x0, g.y1 - g.y0,
           h->line_h > 0 ? h->line_h : 1);
  }
}


static void draw_confirm_dialog_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  HostConfirmDialogGeom g;
  int s = h->scale > 0 ? h->scale : 1;
  int border, clip_x0, clip_y0, clip_x1, clip_y1;
  int sel, hov;
  int i;
  char key[1024];
  const char *selname;
  const char *hovname;

  if (!h->host_prompt_active || !host_prompt_is_yesno(h->host_prompt_kind))
    return;
  if (!host_confirm_dialog_geom(h, b->w, b->h, &g))
    return;
  border = 2 * s;
  if (border < 1)
    border = 1;
  buf_fill_color(b, g.box_x0, g.box_y0, g.box_x1, g.box_y1, pal->background);
  buf_fill_color(b, g.box_x0, g.box_y1 - border, g.box_x1, g.box_y1,
                 pal->prompt_border);
  clip_x0 = g.box_x0;
  clip_y0 = g.box_y0;
  clip_x1 = g.box_x1;
  clip_y1 = g.box_y1 - border;
  for (i = 0; i < g.text.n_lines; i++) {
    const char *line = g.text.lines[i];
    double baseline = (double)g.msg_y + (double)i * g.msg_line_h +
                      (double)g.msg_line_h * 0.78;

    draw_text_run_scaled(h, b, line, strlen(line), (double)g.msg_x,
                         baseline, HOST_CONFIRM_MSG_SCALE, 1, clip_x0,
                         clip_y0, clip_x1, clip_y1, pal->text_emph);
  }
  if (g.list_count > 0) {
    int n = g.list_count;

    if (n > h->host_quit_list_count)
      n = h->host_quit_list_count;
    for (i = 0; i < n; i++) {
      const char *line = h->host_quit_list[i];
      double baseline = (double)g.list_y + (double)i * g.list_line_h +
                        (double)(h->ascent_px > 0 ? h->ascent_px
                                                  : g.list_line_h * 3 / 4);

      draw_text_run(h, b, line, strlen(line), (double)g.list_x, baseline,
                    clip_x0, clip_y0, clip_x1, clip_y1, pal->text_primary, 0);
    }
  }
  sel = h->host_prompt_confirm_selection;
  if (sel < 0)
    sel = 0;
  if (sel > 2)
    sel = 2;
  hov = h->host_prompt_confirm_hover;
  host_confirm_draw_button(h, b, pal, &g, 0, sel == 0, hov == 0);
  host_confirm_draw_button(h, b, pal, &g, 1, sel == 1, hov == 1);
  host_confirm_draw_button(h, b, pal, &g, 2, sel == 2, hov == 2);
  snprintf(key, sizeof(key),
           "%s|%s|inline=1|%d,%d,%d,%d|pane=%d,%d,%d,%d|shift=%d|"
           "%d,%d,%d,%d|%d,%d,%d,%d|%d,%d,%d,%d|sel=%d|hov=%d|lines=%d|"
           "trunc=%d",
           h->host_prompt_kind, host_theme_name(h), g.box_x0, g.box_y0,
           g.box_x1 - g.box_x0, g.box_y1 - g.box_y0, g.pane_x0, g.pane_y0,
           g.pane_x1 - g.pane_x0, g.pane_y1 - g.pane_y0, g.content_shift,
           g.btn_yes_x0, g.btn_yes_y0, g.btn_yes_x1 - g.btn_yes_x0,
           g.btn_yes_y1 - g.btn_yes_y0, g.btn_no_x0, g.btn_no_y0,
           g.btn_no_x1 - g.btn_no_x0, g.btn_no_y1 - g.btn_no_y0,
           g.btn_cancel_x0, g.btn_cancel_y0,
           g.btn_cancel_x1 - g.btn_cancel_x0,
           g.btn_cancel_y1 - g.btn_cancel_y0, sel, hov, g.text.n_lines,
           g.text.truncated);
  if (strcmp(key, h->host_prompt_confirm_log_key) != 0) {
    selname = sel == 0 ? "yes" : (sel == 1 ? "no" : "cancel");
    hovname = hov == 0 ? "yes" : (hov == 1 ? "no" : (hov == 2 ? "cancel" : "none"));
    snprintf(h->host_prompt_confirm_log_key,
             sizeof(h->host_prompt_confirm_log_key), "%s", key);
    printf("info host_prompt_dialog active=1 kind=%s theme=%s inline=1 "
           "pane_x=%d pane_y=%d pane_w=%d pane_h=%d "
           "prompt_x=%d prompt_y=%d prompt_w=%d prompt_h=%d content_y=%d "
           "content_shift=%d box_x=%d box_y=%d box_w=%d box_h=%d pad_x=%d "
           "pad_y=%d message_x=%d message_y=%d message_w=%d message_h=%d "
           "message_lines=%d message_line_h=%d message_font_px=%d "
           "message_scale=%.1f bold=1 truncated=%d selected=%s selection=%d "
           "hover=%s yes_x=%d yes_y=%d yes_w=%d yes_h=%d no_x=%d no_y=%d "
           "no_w=%d no_h=%d cancel_x=%d cancel_y=%d cancel_w=%d "
           "cancel_h=%d btn_font_px=%d key_hints=y/n/c source=render\n",
           h->host_prompt_kind, host_theme_name(h), g.pane_x0, g.pane_y0,
           g.pane_x1 - g.pane_x0, g.pane_y1 - g.pane_y0, g.box_x0,
           g.box_y0, g.box_x1 - g.box_x0, g.box_y1 - g.box_y0, g.box_y1,
           g.content_shift, g.box_x0, g.box_y0, g.box_x1 - g.box_x0,
           g.box_y1 - g.box_y0, g.pad_x, g.pad_y, g.msg_x, g.msg_y,
           g.msg_w, g.msg_h, g.text.n_lines, g.msg_line_h, g.msg_font_px,
           HOST_CONFIRM_MSG_SCALE, g.text.truncated, selname, sel, hovname,
           g.btn_yes_x0,
           g.btn_yes_y0, g.btn_yes_x1 - g.btn_yes_x0,
           g.btn_yes_y1 - g.btn_yes_y0, g.btn_no_x0, g.btn_no_y0,
           g.btn_no_x1 - g.btn_no_x0, g.btn_no_y1 - g.btn_no_y0,
           g.btn_cancel_x0, g.btn_cancel_y0,
           g.btn_cancel_x1 - g.btn_cancel_x0,
           g.btn_cancel_y1 - g.btn_cancel_y0, g.btn_font_px);
    if (host_quit_kind(h->host_prompt_kind) ||
        strcmp(h->host_prompt_kind, "vc-commit-add-confirm") == 0)
      printf("info host_prompt_dialog_list active=1 kind=%s items=%d shown=%d "
             "list_lines=%d truncated=%d selected=%s selection=%d\n",
             h->host_prompt_kind, h->host_quit_list_total,
             h->host_quit_list_shown, g.list_count,
             h->host_quit_list_total > h->host_quit_list_shown ? 1 : 0,
             selname, sel);
  }
}


void host_ui_text_log(Host *h, const char *kind, const char *text) {
  char kbuf[64];
  char esc[800];
  char key[1200];

  if (!h || !kind || !kind[0] || !text || !text[0])
    return;
  log_escape_text_limit(kind, kbuf, sizeof(kbuf), 48);
  log_escape_text_limit(text, esc, sizeof(esc), 600);
  snprintf(key, sizeof(key), "%s|%s", kbuf, esc);
  if (strcmp(key, h->host_ui_text_log_key) == 0)
    return;
  snprintf(h->host_ui_text_log_key, sizeof(h->host_ui_text_log_key), "%s",
           key);
  printf("info host_ui_text kind=%s text=\"%s\" source=render\n", kbuf, esc);
}


static void host_text_append(char *out, size_t cap, size_t *used,
                             const char *fmt, ...) {
  va_list ap;
  int n;

  if (!out || !used || !fmt || cap == 0 || *used >= cap)
    return;
  va_start(ap, fmt);
  n = vsnprintf(out + *used, cap - *used, fmt, ap);
  va_end(ap);
  if (n > 0) {
    *used += (size_t)n;
    if (*used >= cap)
      *used = cap - 1;
  }
}


static int host_symbol_overlay_cols(const Host *h, int x0, int x1, int s) {
  double cw = h && h->cell_w > 0.01 ? h->cell_w : 9.0 * (double)(s > 0 ? s : 1);
  int cols = (int)((double)(x1 - x0 - 12 * s) / cw);

  if (cols < 8)
    cols = 8;
  return cols;
}

/* Truncate one symbol-overlay line at a UTF-8 rune boundary with the host's
 * existing "..." ellipsis convention so long names/paths never bleed outside
 * the overlay or split a multibyte sequence. Returns 1 when truncated. */
static int host_symbol_fit_cols(const char *src, char *dst, size_t cap,
                                int max_cols) {
  size_t len;
  size_t pos = 0;
  size_t used = 0;
  int cols = 0;
  int budget;
  int suffix_cols;
  const char *suffix;

  if (!dst || cap == 0)
    return 0;
  dst[0] = '\0';
  if (!src)
    return 0;
  len = strlen(src);
  if (max_cols < 1)
    max_cols = 1;
  if (display_width_segment(src, len, NULL) <= max_cols) {
    if (len >= cap) {
      len = cap - 1;
      while (len > 0 && (((unsigned char)src[len]) & 0xc0) == 0x80)
        len--;
    }
    memcpy(dst, src, len);
    dst[len] = '\0';
    return 0;
  }
  suffix_cols = max_cols >= 3 ? 3 : max_cols;
  suffix = suffix_cols == 3 ? "..." : (suffix_cols == 2 ? ".." : ".");
  budget = max_cols - suffix_cols;
  if (budget < 0)
    budget = 0;
  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(src, len, pos, &cp, &valid);
    int w;

    if (step < 1)
      step = 1;
    w = host_cp_display_width(cp, valid);
    if (cols + w > budget)
      break;
    if (used + step + (size_t)suffix_cols + 1 > cap)
      break;
    memcpy(dst + used, src + pos, step);
    used += step;
    cols += w;
    pos += step;
  }
  if (used + (size_t)suffix_cols + 1 <= cap) {
    memcpy(dst + used, suffix, (size_t)suffix_cols);
    used += (size_t)suffix_cols;
  }
  dst[used] = '\0';
  return 1;
}

static void draw_goto_picker_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  const ServiceCandidates *c;
  int s;
  int x0;
  int x1;
  int y0;
  int y1;
  int count;
  int sel;
  int rows;
  int available;
  int scroll;
  int i;
  char title[1024];
  char draw_title[1024];
  int max_cols;

  if (!h || !b || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-picker") != 0 || !h->svc)
    return;
  c = service_client_last_candidates(h->svc);
  if (!c || !c->present)
    return;
  pal = host_palette(h);
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  max_cols = host_symbol_overlay_cols(h, x0, x1, s);
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  count = c->n_candidates;
  sel = (int)h->host_prompt_cursor;
  if (sel < 0)
    sel = 0;
  if (count > 0 && sel >= count)
    sel = count - 1;
  snprintf(title, sizeof(title), "Goto definition  (%d candidates)", count);
  host_ui_text_log(h, "goto-picker", title);
  if (count > 0 && c->items && sel < c->n_candidates) {
    const ServiceCandidate *ps = &c->items[sel];
    char pbuf[256];
    char rbuf[128];

    log_escape_text_limit(ps->path ? ps->path : "", pbuf, sizeof(pbuf), 80);
    log_escape_text_limit(ps->root_path ? ps->root_path : "", rbuf,
                          sizeof(rbuf), 40);
    snprintf(title + strlen(title), sizeof(title) - strlen(title),
             "  %s [%s/%s] %s:%d %s root=%s",
             ps->name ? ps->name : "",
             ps->kind ? ps->kind : "unknown",
             ps->role ? ps->role : "", pbuf, ps->line,
             ps->provider ? ps->provider : "index", rbuf);
  }
  host_symbol_fit_cols(title, draw_title, sizeof(draw_title), max_cols);
  {
    double baseline = (double)y0 + (double)h->ascent_px;

    draw_text_run(h, b, draw_title, strlen(draw_title),
                  (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                  pal->text_emph, 0);
  }
  available = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 1;
  if (available < 1)
    available = 1;
  rows = available < 12 ? available : 12;
  scroll = 0;
  if (count > 0 && sel >= rows)
    scroll = sel - rows + 1;
  if (count > 0 && scroll + rows > count)
    scroll = count - rows;
  if (scroll < 0)
    scroll = 0;
  for (i = 0; i < rows; i++) {
    int idx = scroll + i;
    int row_y = y0 + (1 + i) * h->line_h;
    char label[1600];
    char line[1664];
    char draw_line[1664];
    const ServiceCandidate *it;
    const char *role = "";
    double baseline;

    if (idx >= count)
      break;
    if (row_y + h->line_h > y1)
      break;
    if (idx == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    it = &c->items[idx];
    if (it->role && strcmp(it->role, "definition") == 0)
      role = "def";
    else if (it->role && strcmp(it->role, "declaration") == 0)
      role = "decl";
    else if (it->role && strcmp(it->role, "reference") == 0)
      role = "ref";
    else if (it->role)
      role = it->role;
    if (it->scope && it->scope[0]) {
      snprintf(label, sizeof(label), "%s  [%s/%s] %s  %s:%d  %s",
               it->name ? it->name : "",
               it->kind ? it->kind : "unknown", role,
               it->scope, it->path ? it->path : "", it->line,
               it->provider ? it->provider : "tags");
    }
    else {
      snprintf(label, sizeof(label), "%s  [%s/%s]  %s:%d  %s",
               it->name ? it->name : "",
               it->kind ? it->kind : "unknown", role,
               it->path ? it->path : "", it->line,
               it->provider ? it->provider : "tags");
    }
    snprintf(line, sizeof(line), "%s %s", idx == sel ? ">" : " ", label);
    host_symbol_fit_cols(line, draw_line, sizeof(draw_line), max_cols);
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, draw_line, strlen(draw_line),
                  (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                  idx == sel ? pal->text_emph : pal->text_dim, 0);
  }
}

static void host_symbol_row_label(const ServiceCandidate *it,
                                  char *label, size_t cap) {
  const char *role = "";

  if (!it)
    return;
  if (it->role && strcmp(it->role, "definition") == 0)
    role = "def";
  else if (it->role && strcmp(it->role, "declaration") == 0)
    role = "decl";
  else if (it->role && strcmp(it->role, "reference") == 0)
    role = "ref";
  else if (it->role)
    role = it->role;
  if (it->scope && it->scope[0]) {
    if (it->root_path && it->root_path[0] && strcmp(it->root_path, ".") != 0)
      snprintf(label, cap, "%s  [%s/%s] %s  %s:%d  %s  root=%s",
               it->name ? it->name : "", it->kind ? it->kind : "unknown",
               role, it->scope, it->path ? it->path : "", it->line,
               it->provider ? it->provider : "index", it->root_path);
    else
      snprintf(label, cap, "%s  [%s/%s] %s  %s:%d  %s",
               it->name ? it->name : "", it->kind ? it->kind : "unknown",
               role, it->scope, it->path ? it->path : "", it->line,
               it->provider ? it->provider : "index");
  }
  else {
    if (it->root_path && it->root_path[0] && strcmp(it->root_path, ".") != 0)
      snprintf(label, cap, "%s  [%s/%s]  %s:%d  %s  root=%s",
               it->name ? it->name : "", it->kind ? it->kind : "unknown",
               role, it->path ? it->path : "", it->line,
               it->provider ? it->provider : "index", it->root_path);
    else
      snprintf(label, cap, "%s  [%s/%s]  %s:%d  %s",
               it->name ? it->name : "", it->kind ? it->kind : "unknown",
               role, it->path ? it->path : "", it->line,
               it->provider ? it->provider : "index");
  }
}

static void draw_workspace_symbol_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const ServiceCandidates *c = &h->wsym.result.candidates;
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int x1 = b->w - h->margin_px;
  int y0 = h->content_top;
  int y1 = h->status_top;
  int available;
  int rows;
  int count = host_workspace_symbol_count(h);
  int sel = h->wsym.selection;
  int scroll = h->wsym.scroll_top;
  int i;
  char title[512];
  char draw_title[512];
  int max_cols;
  const char *state = "";

  if (!h || !b || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "workspace-symbol") != 0 || !h->svc)
    return;
  if (x1 <= x0 || y1 <= y0)
    return;
  max_cols = host_symbol_overlay_cols(h, x0, x1, s);
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  available = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 2;
  if (available < 1)
    available = 1;
  rows = available < 12 ? available : 12;
  if (h->wsym.in_flight)
    state = "(searching...)";
  else if (h->wsym.message[0])
    state = h->wsym.message;
  else if (h->wsym.have_result && c->present) {
    if (!c->ok)
      state = "(failed)";
    else if (count <= 0)
      state = "(no symbols)";
    else if (c->truncated)
      state = "(truncated)";
  }
  snprintf(title, sizeof(title),
           "Workspace symbols  (%d symbols)%s%s",
           count, state[0] ? "  " : "", state);
  host_ui_text_log(h, "workspace-symbol", title);
  host_symbol_fit_cols(title, draw_title, sizeof(draw_title), max_cols);
  draw_text_run(h, b, draw_title, strlen(draw_title), (double)(x0 + 6 * s),
                (double)y0 + (double)h->ascent_px, x0, y0, x1, y1,
                pal->text_emph, 0);
  {
    int iy = y0 + h->line_h;
    char input[2200];
    char draw_input[2200];
    double baseline = (double)iy + (double)h->ascent_px;

    if (iy + h->line_h <= y1) {
      snprintf(input, sizeof(input), "> %.1024s", h->host_prompt_text);
      host_symbol_fit_cols(input, draw_input, sizeof(draw_input), max_cols);
      draw_text_run(h, b, draw_input, strlen(draw_input),
                    (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                    pal->text_emph, 0);
    }
  }
  if (count <= 0)
    return;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  if (sel < scroll)
    scroll = sel;
  else if (sel >= scroll + rows)
    scroll = sel - rows + 1;
  if (scroll < 0)
    scroll = 0;
  if (scroll > count - 1)
    scroll = count - 1;
  h->wsym.scroll_top = scroll;
  for (i = 0; i < rows; i++) {
    int idx = scroll + i;
    int row_y = y0 + (2 + i) * h->line_h;
    char label[1600];
    char line[1664];
    char draw_line[1664];
    const ServiceCandidate *it;
    double baseline;

    if (idx >= count || row_y + h->line_h > y1)
      break;
    if (idx == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    it = &c->items[idx];
    label[0] = '\0';
    host_symbol_row_label(it, label, sizeof(label));
    snprintf(line, sizeof(line), "%s %s", idx == sel ? ">" : " ", label);
    host_symbol_fit_cols(line, draw_line, sizeof(draw_line), max_cols);
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, draw_line, strlen(draw_line),
                  (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                  idx == sel ? pal->text_emph : pal->text_dim, 0);
  }
}

static void draw_references_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const ServiceCandidates *c = &h->refs.result.candidates;
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int x1 = b->w - h->margin_px;
  int y0 = h->content_top;
  int y1 = h->status_top;
  int available;
  int rows;
  int count = host_references_count(h);
  int sel = h->refs.selection;
  int scroll = h->refs.scroll_top;
  int i;
  char title[512];
  char draw_title[512];
  int max_cols;
  const char *state = "";

  if (!h || !b || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "references-list") != 0 || !h->svc)
    return;
  if (x1 <= x0 || y1 <= y0)
    return;
  max_cols = host_symbol_overlay_cols(h, x0, x1, s);
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  available = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 1;
  if (available < 1)
    available = 1;
  rows = available < 12 ? available : 12;
  if (h->refs.in_flight)
    state = "(searching...)";
  else if (h->refs.message[0])
    state = h->refs.message;
  else if (h->refs.have_result && c->present) {
    if (!c->ok)
      state = "(failed)";
    else if (count <= 0)
      state = "(no references)";
    else if (c->truncated)
      state = "(truncated)";
  }
  snprintf(title, sizeof(title),
           "References  (%d results)%s%s",
           count, state[0] ? "  " : "", state);
  host_ui_text_log(h, "references", title);
  host_symbol_fit_cols(title, draw_title, sizeof(draw_title), max_cols);
  draw_text_run(h, b, draw_title, strlen(draw_title), (double)(x0 + 6 * s),
                (double)y0 + (double)h->ascent_px, x0, y0, x1, y1,
                pal->text_emph, 0);
  if (count <= 0)
    return;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  if (sel < scroll)
    scroll = sel;
  else if (sel >= scroll + rows)
    scroll = sel - rows + 1;
  if (scroll < 0)
    scroll = 0;
  if (scroll > count - 1)
    scroll = count - 1;
  h->refs.scroll_top = scroll;
  for (i = 0; i < rows; i++) {
    int idx = scroll + i;
    int row_y = y0 + (1 + i) * h->line_h;
    char label[1600];
    char line[1664];
    char draw_line[1664];
    const ServiceCandidate *it;
    double baseline;

    if (idx >= count || row_y + h->line_h > y1)
      break;
    if (idx == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    it = &c->items[idx];
    label[0] = '\0';
    host_symbol_row_label(it, label, sizeof(label));
    snprintf(line, sizeof(line), "%s %s", idx == sel ? ">" : " ", label);
    host_symbol_fit_cols(line, draw_line, sizeof(draw_line), max_cols);
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, draw_line, strlen(draw_line),
                  (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                  idx == sel ? pal->text_emph : pal->text_dim, 0);
  }
}

static void draw_man_section_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int x1 = b->w - h->margin_px;
  int y0 = h->content_top;
  int y1 = h->status_top;
  int rows;
  int count;
  int sel;
  int top;
  int i;
  char header[640];
  char typed[64];
  size_t tn = 0;
  size_t k;
  double baseline;

  if (!h || !b || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "man-section") != 0)
    return;
  if (x1 <= x0 || y1 <= y0)
    return;
  count = host_man_pick_count(h);
  if (count <= 0)
    return;
  sel = host_man_pick_selected(h);
  rows = (y1 - y0) / (h->line_h > 0 ? h->line_h : 1) - 1;
  if (rows < 1)
    rows = 1;
  top = host_man_pick_top(h, rows);
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  header[0] = '\0';
  host_ui_text_log(h, "man-section", "Choose man section");
  snprintf(header, sizeof(header), "Choose man section for %s",
           h->man.page[0] ? h->man.page : "?");
  if (h->host_prompt_text[0]) {
    for (k = 0; h->host_prompt_text[k] && tn + 1 < sizeof(typed); k++) {
      unsigned char c = (unsigned char)h->host_prompt_text[k];

      if (c < 0x20 || c == 0x7f)
        c = ' ';
      typed[tn++] = (char)c;
    }
    typed[tn] = '\0';
    if (tn) {
      size_t used = strlen(header);

      snprintf(header + used, sizeof(header) - used, "  typed: %s", typed);
    }
  }
  if (h->man.pick_error[0]) {
    size_t used = strlen(header);

    snprintf(header + used, sizeof(header) - used, "  (invalid section)");
  }
  baseline = (double)y0 + (double)h->ascent_px;
  draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                baseline, x0, y0, x1, y1, pal->text_emph, 0);
  for (i = 0; i < rows; i++) {
    int idx = top + i;
    int row_y = y0 + (1 + i) * h->line_h;
    const char *sec;
    char line[256];

    if (idx >= count || row_y + h->line_h > y1)
      break;
    if (idx == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    sec = h->man.result.ambiguous_sections &&
                  h->man.result.ambiguous_sections[idx]
              ? h->man.result.ambiguous_sections[idx] : "";
    snprintf(line, sizeof(line), "%s %s", idx == sel ? ">" : " ", sec);
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s), baseline,
                  x0, y0, x1, y1,
                  idx == sel ? pal->text_emph : pal->text_dim, 0);
  }
}


static void draw_session_picker_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const ServiceView *v = service_client_view(h->svc);
  int s = h->scale > 0 ? h->scale : 1;
  int x0 = h->margin_px;
  int x1 = b->w - h->margin_px;
  int y0 = h->content_top;
  int y1 = h->status_top;
  int sel = host_session_picker_selection(h);
  int active = host_active_session_index(v);
  int row = 0;
  int i;

  if (!v || x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  {
    char header[512];
    double baseline = (double)y0 + (double)h->ascent_px;

    snprintf(header, sizeof(header), "Sessions");
    host_ui_text_log(h, "session-picker", header);
    draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                  baseline, x0, y0, x1, y1, pal->text_emph, 0);
    row++;
  }
  for (i = 0; i < v->n_sessions; i++) {
    const ServiceSession *sess = &v->sessions[i];
    int row_y = y0 + row * h->line_h;
    char line[1600];
    size_t used = 0;
    double baseline;
    const char *title = sess->title ? sess->title : "";
    const char *id = sess->id ? sess->id : "";
    const char *agent = sess->agent ? sess->agent : "";

    if (row_y + h->line_h > y1)
      break;
    if (i == sel)
      buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + h->line_h,
                     pal->overlay_selected_bg);
    line[0] = '\0';
    if (title[0])
      host_text_append(line, sizeof(line), &used, "%s", title);
    if (id[0])
      host_text_append(line, sizeof(line), &used, "%s%s%s",
                       used ? "  (" : "(", id, ")");
    if (agent[0])
      host_text_append(line, sizeof(line), &used, "  %s", agent);
    if (i == active)
      host_text_append(line, sizeof(line), &used, "  [active]");
    baseline = (double)row_y + (double)h->ascent_px;
    draw_text_run(h, b, line, strlen(line), (double)(x0 + 6 * s), baseline,
                  x0, y0, x1, y1, pal->text_emph, 0);
    row++;
  }
}


static void draw_execute_overlay(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  HostExecuteGeom g;
  int is_dcmd = h->host_prompt_active &&
                strcmp(h->host_prompt_kind, "describe-command") == 0;
  int n = is_dcmd
              ? host_describe_command_filter(h, h->host_prompt_text, list,
                                             HOST_COMMAND_PICKER_MAX)
              : host_command_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  int sel = host_execute_selection_clamp(h, n);
  int s = h->scale > 0 ? h->scale : 1;
  int x0;
  int x1;
  int y0;
  int y1;
  int row_h = h->line_h > 0 ? h->line_h : 1;
  int max_rows;
  int top = 0;
  int row = 0;
  int i;

  if (!host_execute_geom(h, b->w, &g))
    return;
  x0 = g.x0;
  y0 = g.y0;
  x1 = g.x1;
  y1 = g.y1;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->overlay_bg);
  buf_fill_color(b, x0, y0, x1, y0 + s, pal->overlay_border);
  buf_fill_color(b, x0, y0, x0 + s, y1, pal->overlay_border);
  buf_fill_color(b, x1 - s, y0, x1, y1, pal->overlay_border);
  buf_fill_color(b, x0, y1 - s, x1, y1, pal->overlay_border);
  max_rows = (y1 - y0) / row_h;
  if (max_rows < 1)
    max_rows = 1;
  if (sel >= max_rows)
    top = sel - max_rows + 1;
  if (top < 0)
    top = 0;
  /* Electron Bred execute buffer parity: there is no separate input field.
   * Results start at row 0; the typed needle words are drawn over the first
   * visible result's command words in the theme's nb0 blue (same overlay text
   * as Bred js/exec.mjs overlay()). When nothing matches, row 0 shows the
   * typed needle in that accent colour. */
  if (n == 0) {
    const char *msg = h->host_prompt_text[0]
                          ? h->host_prompt_text
                          : (is_dcmd ? "Command to Describe" : "");

    if (msg[0])
      draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                    (double)y0 + (double)h->ascent_px, x0, y0, x1, y1,
                    h->host_prompt_text[0] ? pal->syntax[SYN_TYPE]
                                           : pal->text_emph,
                    0);
  }
  else {
    for (i = top; i < n; i++) {
      int row_y = y0 + row * row_h;
      double baseline;

      if (row_y + row_h > y1)
        break;
      if (i == sel)
        buf_fill_color(b, x0 + 2 * s, row_y, x1 - 2 * s, row_y + row_h,
                       pal->overlay_selected_bg);
      baseline = (double)row_y + (double)h->ascent_px;
      {
        char display[256];

        host_command_display_name(list[i]->name, display, sizeof(display));
        draw_text_run(h, b, display, strlen(display),
                      (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                      pal->text_primary, 0);
      }
      if (i == top && h->host_prompt_text[0]) {
        char overlay[1200];

        overlay[0] = '\0';
        host_command_overlay_text(list[i]->name, h->host_prompt_text, overlay,
                                  sizeof(overlay));
        if (overlay[0])
          draw_text_run(h, b, overlay, strlen(overlay),
                        (double)(x0 + 6 * s), baseline, x0, y0, x1, y1,
                        pal->syntax[SYN_TYPE], 0);
        else
          draw_text_run(h, b, h->host_prompt_text,
                        strlen(h->host_prompt_text), (double)(x0 + 6 * s),
                        baseline, x0, y0, x1, y1, pal->syntax[SYN_TYPE], 0);
      }
      row++;
    }
  }
}


/* Man style spans: normal body text uses the normal foreground, headings and
 * bold/emphasis use the theme emphasis color, links use the existing link
 * (violet) palette color, and italic/underline use the secondary/dim color.
 * Optional SGR colors map to the existing Solarized palette classes. No span
 * applies faux-bold/width changes, so plain line text and link hit-test
 * geometry (display_width_segment on the plain line) stay identical. */
static int host_man_style_has(const char *style, const char *token) {
  const char *p = style ? style : "";
  size_t n = strlen(token);

  if (n == 0)
    return 0;
  while ((p = strstr(p, token)) != NULL) {
    int before_ok = (p == style) || (p[-1] == '-');
    int after_ok = (p[n] == '\0') || (p[n] == '-');

    if (before_ok && after_ok)
      return 1;
    p += n;
  }
  return 0;
}


static HostColor host_man_sgr_color(const HostPalette *pal,
                                    const char *color) {
  const char *c = color;

  if (!pal || !c || !c[0])
    return pal ? pal->text_primary : (HostColor){ 0, 0, 0 };
  if (strncmp(c, "bright-", 7) == 0)
    c += 7;
  if (strcmp(c, "red") == 0)
    return pal->syntax[SYN_ERROR];
  if (strcmp(c, "green") == 0)
    return pal->syntax[SYN_STRING];
  if (strcmp(c, "yellow") == 0)
    return pal->syntax[SYN_CONSTANT];
  if (strcmp(c, "blue") == 0)
    return pal->syntax[SYN_TYPE];
  if (strcmp(c, "magenta") == 0)
    return pal->syntax[SYN_COMMENT];
  if (strcmp(c, "cyan") == 0)
    return pal->syntax[SYN_KEYWORD];
  if (strcmp(c, "white") == 0)
    return pal->text_emph;
  if (strcmp(c, "black") == 0)
    return pal->text_dim;
  return pal->text_primary;
}


static HostColor host_man_span_color(const Host *h,
                                     const ServiceManSpan *sp) {
  const HostPalette *pal = host_palette(h);

  if (!sp)
    return pal->text_primary;
  /* Trich Man headings use --clr-nb0, the same Solarized blue as
   * --clr-syntax2 (SYN_TYPE); bold/emphasis keeps text_emph. Heading wins
   * over any SGR color, matching the service's heading-style span. */
  if (strcmp(sp->style, "heading") == 0)
    return pal->syntax[SYN_TYPE];
  if (strcmp(sp->style, "link") == 0)
    return pal->dir_link;
  if (sp->color[0] && strcmp(sp->color, "default") != 0)
    return host_man_sgr_color(pal, sp->color);
  if (host_man_style_has(sp->style, "bold"))
    return pal->text_emph;
  if (host_man_style_has(sp->style, "italic") ||
      host_man_style_has(sp->style, "underline"))
    return pal->text_dim;
  return pal->text_primary;
}


static void host_man_draw_styled_line(Host *h, ShmBuffer *b,
                                      const ServiceManResult *r, int li,
                                      const char *line, double x_start,
                                      double baseline, int x0, int y0,
                                      int x1, int y1) {
  const HostPalette *pal = host_palette(h);
  size_t len = line ? strlen(line) : 0;
  int pos = 0;
  int any = 0;
  int i;

  if (!line || len == 0)
    return;
  for (i = 0; i < r->n_spans; i++) {
    const ServiceManSpan *sp = &r->spans[i];
    int start;
    int end;
    double px;

    if (sp->line != li)
      continue;
    start = sp->start;
    end = sp->end;
    if (start < 0)
      start = 0;
    if (end < 0)
      end = 0;
    if ((size_t)start > len)
      start = (int)len;
    if ((size_t)end > len)
      end = (int)len;
    if (start < pos)
      start = pos;
    if (end <= start)
      continue;
    any = 1;
    if (start > pos) {
      px = x_start +
           (double)display_width_segment(line, (size_t)pos, NULL) * h->cell_w;
      draw_text_run(h, b, line + pos, (size_t)(start - pos), px, baseline,
                    x0, y0, x1, y1, pal->text_primary, 0);
    }
    px = x_start +
         (double)display_width_segment(line, (size_t)start, NULL) * h->cell_w;
    draw_text_run(h, b, line + start, (size_t)(end - start), px, baseline,
                  x0, y0, x1, y1, host_man_span_color(h, sp), 0);
    pos = end;
    if ((size_t)pos >= len)
      break;
  }
  if (!any) {
    draw_text_run(h, b, line, len, x_start, baseline, x0, y0, x1, y1,
                  pal->text_primary, 0);
    return;
  }
  if ((size_t)pos < len) {
    double px = x_start +
                (double)display_width_segment(line, (size_t)pos, NULL) *
                    h->cell_w;
    draw_text_run(h, b, line + pos, len - (size_t)pos, px, baseline, x0, y0,
                  x1, y1, pal->text_primary, 0);
  }
}


static void host_man_draw_pane(Host *h, ShmBuffer *b,
                               const ServicePane *p, int x0, int y0,
                               int x1, int y1, int content_y0,
                               int content_rows, int has_tabs, int focused) {
  const HostPalette *pal = host_palette(h);
  const ServiceManResult *r = &h->man.result;
  int s = h && h->scale > 0 ? h->scale : 1;
  int row_h = h && h->line_h > 0 ? h->line_h : 1;
  int content_bottom;
  int total_rows = content_rows;
  int page_rows;
  int row;
  char header[2048];

  (void)p;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  if (!host_man_active(h) || !b)
    return;
  content_bottom = content_y0 + content_rows * row_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0 || total_rows < 1)
    return;
  page_rows = total_rows >= 4 ? total_rows - 3
                              : (total_rows > 1 ? total_rows - 1 : 1);
  if (page_rows < 1)
    page_rows = 1;
  if ((h->man.in_flight && !h->man.have_result) || !h->man.have_result ||
      !r->ok) {
    host_man_status_clean(h, header, sizeof(header), 1);
  }
  else {
    int n = r->n_lines;
    int first = h->man.scroll_top + 1;
    int last = h->man.scroll_top + page_rows;
    size_t used;

    if (last > n)
      last = n;
    if (n <= 0)
      first = 0;
    snprintf(header, sizeof(header), "Man: %s(%s)",
             r->title && r->title[0] ? r->title : "?",
             r->section && r->section[0] ? r->section : "?");
    used = strlen(header);
    if (n > 0 && used + 32 < sizeof(header))
      used += (size_t)snprintf(header + used, sizeof(header) - used,
                               "  lines %d-%d of %d", first, last, n);
    if (r->truncated && used + 16 < sizeof(header))
      used += (size_t)snprintf(header + used, sizeof(header) - used,
                               "  (truncated)");
    if (r->timed_out && used + 16 < sizeof(header))
      used += (size_t)snprintf(header + used, sizeof(header) - used,
                               "  (timed out)");
    if (r->cancelled && used + 16 < sizeof(header))
      snprintf(header + used, sizeof(header) - used, "  (cancelled)");
  }
  draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                x1, content_bottom, pal->text_emph, 0);
  row = 1;
  if (h->man.have_result && r->ok) {
    int i;

    for (i = h->man.scroll_top;
         i < r->n_lines && row < 1 + page_rows; i++) {
      const char *line = r->lines[i] ? r->lines[i] : "";
      int row_y = content_y0 + row * row_h;
      double baseline = (double)row_y + (double)h->ascent_px;

      host_man_draw_styled_line(h, b, r, i, line,
                                (double)(x0 + 6 * s), baseline, x0,
                                content_y0, x1, content_bottom);
      row++;
    }
  }
  else if (h->man.in_flight && !h->man.have_result) {
    int row_y = content_y0 + row * row_h;
    const char *msg = "(reading man page...)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                  (double)row_y + (double)h->ascent_px, x0, content_y0,
                  x1, content_bottom, pal->text_dim, 0);
  }
  else if (h->man.have_result && !r->ok) {
    int row_y = content_y0 + row * row_h;
    const char *msg = "(man page unavailable)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                  (double)row_y + (double)h->ascent_px, x0, content_y0,
                  x1, content_bottom, pal->text_dim, 0);
  }
  if (total_rows >= 4) {
    char sections[2048];
    char links[2048];
    size_t used;
    int i;

    snprintf(sections, sizeof(sections), "Sections:");
    used = strlen(sections);
    if (h->man.have_result && r->ok) {
      for (i = 0; i < r->n_sections && used + 16 < sizeof(sections); i++) {
        used += (size_t)snprintf(
            sections + used, sizeof(sections) - used, "%s%s%s%s",
            i ? " | " : " ", i == h->man.section_index ? ">" : "",
            r->sections[i].title ? r->sections[i].title : "",
            i == h->man.section_index ? "<" : "");
      }
    }
    snprintf(links, sizeof(links), "Links:");
    used = strlen(links);
    if (h->man.have_result && r->ok) {
      for (i = 0; i < r->n_links && used + 24 < sizeof(links); i++) {
        used += (size_t)snprintf(
            links + used, sizeof(links) - used, "%s%s%s(%s)%s",
            i ? " | " : " ", i == h->man.link_index ? ">" : "",
            r->links[i].text ? r->links[i].text : "",
            r->links[i].href ? r->links[i].href : "",
            i == h->man.link_index ? "<" : "");
      }
    }
    {
      int sec_y = content_y0 + (total_rows - 2) * row_h;
      int link_y = content_y0 + (total_rows - 1) * row_h;

      draw_text_run(h, b, sections, strlen(sections),
                    (double)(x0 + 6 * s),
                    (double)sec_y + (double)h->ascent_px, x0, content_y0,
                    x1, content_bottom, pal->text_dim, 0);
      draw_text_run(h, b, links, strlen(links), (double)(x0 + 6 * s),
                    (double)link_y + (double)h->ascent_px, x0, content_y0,
                    x1, content_bottom, pal->text_dim, 0);
    }
  }
  if (h->man.have_result && r->ok && r->n_lines > 0) {
    HostScrollbarGeom gv;
    int body_y0 = content_y0 + row_h;
    int body_y1 = total_rows >= 4 ? content_bottom - 2 * row_h
                                  : content_bottom;

    if (body_y1 > body_y0 &&
        host_sb_v_geom(s, x0, body_y0, x1, body_y1, r->n_lines, page_rows,
                       h->man.scroll_top, 0, 0, &gv))
      host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_MAN, "");
  }
}


int host_modeline_icon_hit(Host *h, double lx, double ly) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int W;
  int i;

  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  W = h->width * s;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    if (v->n_panes > 0) {
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        HostModelineGeom g;
        int x0, y0, x1, y1;
        int util_vis = host_utility_view_visible_on_pane(h, p);

        if (!p->id || !p->id[0] || p->cols <= 0 || p->rows <= 0)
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
        if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
          continue;
        if (by < g.row_y0 || by >= g.row_y1)
          continue;
        if (host_pane_is_dir(h, p) && !util_vis) {
          int focused = p->id && v->active_pane &&
                        strcmp(p->id, v->active_pane) == 0;
          int row_h = host_modeline_row_height(h);
          int focus_top = focused ? host_pane_focus_top_height(h) : 0;
          int content_y0;
          int content_h;
          int icon_size = h->line_h - 6 * s;
          int icon_x;
          int icon_y;

          if (row_h < 1)
            row_h = h->line_h > 0 ? h->line_h : 1;
          if (focus_top > row_h)
            focus_top = row_h;
          content_y0 = y0 + focus_top;
          content_h = row_h - focus_top;
          if (icon_size < 6)
            icon_size = 6 > row_h ? row_h : 6;
          icon_x = x0 + 4 * s +
                   (int)llround(((double)HOST_ML_ICON_COLS * h->cell_w -
                                 (double)icon_size) / 2.0);
          icon_y = content_y0 +
                   (content_h > icon_size ? (content_h - icon_size) / 2 : 0);
          if (bx >= icon_x && bx < icon_x + icon_size &&
              by >= icon_y && by < icon_y + icon_size)
            return 1;
          continue;
        }
        if (g.icon_w > 0 && g.icon_h > 0 && bx >= g.icon_x &&
            bx < g.icon_x + g.icon_w && by >= g.icon_y &&
            by < g.icon_y + g.icon_h)
          return 1;
      }
      return 0;
    }
    if (!v->has_buffer)
      return 0;
  }
  else if (!h->core || slice_current_index(h->core) < 0) {
    return 0;
  }
  {
    HostModelineGeom g;

    if (!host_core_modeline_geom(h, &g))
      return 0;
    return g.icon_w > 0 && g.icon_h > 0 && bx >= g.icon_x &&
           bx < g.icon_x + g.icon_w && by >= g.icon_y &&
           by < g.icon_y + g.icon_h;
  }
}


/* Find the pane whose per-buffer modeline row contains the pointer; returns
 * pane index in *out_index (or -1). Used by click targeting/focus. */
int host_modeline_pane_at(const Host *h, double lx, double ly,
                          int *out_index) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int W;
  int i;

  if (out_index)
    *out_index = -1;
  if (!h || !h->svc || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  W = h->width * s;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    HostModelineGeom g;
    int x0, y0, x1, y1;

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
    if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
      continue;
    if (bx >= x0 && bx < x1 && by >= g.row_y0 && by < g.row_y1) {
      if (out_index)
        *out_index = i;
      return 1;
    }
  }
  return 0;
}


/* Find the pane whose top-line close-x slot contains the pointer. Works for
 * non-Dir modeline close slots, Dir header close slot, and core modeline close
 * geometry; *out_index is the service pane index or -1 for core/local. */
int host_modeline_close_pane_at(const Host *h, double lx, double ly,
                                int *out_index) {
  int s;
  int bx;
  int by;
  int W;

  if (out_index)
    *out_index = -1;
  if (!h || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  W = h->width * s;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int i;

      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        const ServiceViewEntry *ae = p->view
            ? service_view_find_entry(v, p->view) : NULL;
        HostModelineGeom g;
        int x0, y0, x1, y1;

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
        if (!host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &g))
          continue;
        if (by < g.row_y0 || by >= g.row_y1)
          continue;
        if (host_pane_is_dir(h, p) &&
            !host_utility_view_visible_on_pane(h, p)) {
          HostDirHeaderGeom hg;
          int cols = host_pane_content_cols_for(h, p, ae);
          int text_x0 = x0 + 4 * s;
          int col = (int)floor(((double)bx - (double)text_x0) / h->cell_w);

          if (ae && host_dir_header_geom(ae, cols, &hg) &&
              hg.close_present && col >= hg.close_start &&
              col < hg.close_start + hg.close_w) {
            if (out_index)
              *out_index = i;
            return 1;
          }
          continue;
        }
        if (g.close_present && bx >= g.close_x &&
            bx < g.close_x + g.close_w && by >= g.close_y &&
            by < g.close_y + g.close_h) {
          if (out_index)
            *out_index = i;
          return 1;
        }
      }
      return 0;
    }
  }
  if (h->svc || h->core) {
    HostModelineGeom g;
    const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;

    if (h->svc && (!v || !v->has_buffer))
      return 0;
    if (!host_core_modeline_geom(h, &g))
      return 0;
    if (g.close_present && bx >= g.close_x && bx < g.close_x + g.close_w &&
        by >= g.close_y && by < g.close_y + g.close_h) {
      if (out_index)
        *out_index = -1;
      return 1;
    }
  }
  return 0;
}


static int host_pane_meta_content_rows(const Host *h, const ServicePane *p) {
  int base = host_pane_base_rows(p);
  int mr = host_pane_modeline_rows(h, p);
  int rows = base - mr;

  if (p && p->content_rows >= 0 && p->content_rows <= base &&
      p->content_rows == base - mr)
    rows = p->content_rows;
  return rows;
}


static void host_log_modeline_line(const char *surface,
                                   const char *pane, const char *view_esc,
                                   const HostModeInfo *mi, int modified,
                                   int disk, const HostModelineGeom *g,
                                   int focused, int clickable,
                                   const char *dir_text, int modeline_rows,
                                   int content_rows, int body_rows,
                                   int clear_icon, int close_visible,
                                   const char *label_text) {
  char safe_dir[256];
  char dirbuf[512];
  char safe_label[256];
  char labelbuf[512];

  safe_dir[0] = '\0';
  dirbuf[0] = '\0';
  safe_label[0] = '\0';
  labelbuf[0] = '\0';
  if (dir_text && dir_text[0]) {
    host_close_buffer_safe_target(dir_text, safe_dir, sizeof(safe_dir));
    log_escape_text_limit(safe_dir, dirbuf, sizeof(dirbuf), 180);
  }
  if (label_text && label_text[0]) {
    host_close_buffer_safe_target(label_text, safe_label, sizeof(safe_label));
    log_escape_text_limit(safe_label, labelbuf, sizeof(labelbuf), 200);
  }
  if (!mi || !mi->valid) {
    printf("info host_modeline surface=%s pane=%s view=- mode_key=- "
           "mode_name=- lang=- icon=blank icon_kind=none modified=0 disk=0 "
           "clickable=0 icon_x=0 icon_y=0 icon_w=0 icon_h=0 slot=0 "
           "save_x=0 save_y=0 save_w=0 save_h=0 pane_x=0 pane_y=0 pane_w=0 "
           "pane_h=0 row_y=0 row_h=0 label=\"\" dir=\"\" dir_x=0 dir_y=0 "
           "dir_w=0 dir_h=0 close_present=0 close_x=0 close_y=0 close_w=0 "
           "close_h=0 close_visible=0 modeline_rows=0 content_rows=0 body_rows=0 "
           "clear_icon=0 focused=%d source=modeline\n",
           surface ? surface : "", pane && pane[0] ? pane : "-", focused);
    return;
  }
  printf("info host_modeline surface=%s pane=%s view=\"%s\" mode_key=%s "
         "mode_name=%s lang=%s icon=%s icon_kind=%s modified=%d disk=%d "
         "clickable=%d "
         "icon_x=%d icon_y=%d icon_w=%d icon_h=%d slot=%d save_x=%d "
         "save_y=%d save_w=%d save_h=%d pane_x=%d pane_y=%d pane_w=%d "
         "pane_h=%d row_y=%d row_h=%d label=\"%s\" dir=\"%s\" dir_x=%d "
         "dir_y=%d dir_w=%d dir_h=%d close_present=%d close_x=%d "
         "close_y=%d close_w=%d close_h=%d "
         "close_visible=%d modeline_rows=%d content_rows=%d body_rows=%d "
         "clear_icon=%d focused=%d source=modeline\n",
         mi->surface, pane && pane[0] ? pane : "-", view_esc ? view_esc : "-",
         mi->mode_key, mi->mode_name, mi->lang[0] ? mi->lang : "-",
         mi->icon_name, host_mode_icon_kind_name(mi->icon_kind), modified,
         disk, clickable, g ? g->icon_x : 0, g ? g->icon_y : 0,
         g ? g->icon_w : 0, g ? g->icon_h : 0, g ? g->slot_px : 0,
         g ? g->save_x : 0, g ? g->save_y : 0, g ? g->save_w : 0,
         g ? g->save_h : 0, g ? g->pane_x0 : 0, g ? g->pane_y0 : 0,
         g ? g->pane_x1 - g->pane_x0 : 0, g ? g->pane_y1 - g->pane_y0 : 0,
         g ? g->row_y0 : 0, g ? g->row_y1 - g->row_y0 : 0, labelbuf, dirbuf,
         g ? g->dir_x : 0, g ? g->dir_y : 0, g ? g->dir_w : 0,
         g ? g->dir_h : 0, g ? g->close_present : 0, g ? g->close_x : 0,
         g ? g->close_y : 0, g ? g->close_w : 0, g ? g->close_h : 0,
         close_visible,
         modeline_rows, content_rows, body_rows, clear_icon, focused);
}


static void host_log_modeline(Host *h) {
  HostModeInfo mi;
  const ServiceViewEntry *e = NULL;
  const ServicePane *p = NULL;
  char vbuf[160];
  char pane[96];

  if (!h || h->opt.quiet_log || h->opt.dev_log)
    return;
  int s;
  int W;

  if (!h)
    return;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      int i;

      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];
        const ServiceViewEntry *qe = q->view
            ? service_view_find_entry(v, q->view) : NULL;
        HostModelineGeom g;
        int x0, y0, x1, y1;
        int focused = 0;
        int ok;
        int is_dir = host_pane_is_dir(h, q);
        int util_vis = host_utility_view_visible_on_pane(h, q);
        int mr = host_pane_modeline_rows(h, q);

        if (host_pane_is_processes(h, q) && !util_vis)
          continue;
        int content_rows = host_pane_meta_content_rows(h, q);
        int body_rows = host_pane_content_rows(h, q);
        int clear_icon = 0;
        int close_visible = 0;
        char dirtext[1024];
        char labeltext[256];

        dirtext[0] = '\0';
        labeltext[0] = '\0';
        vbuf[0] = '\0';
        pane[0] = '\0';
        if (qe && qe->id)
          log_escape_text(qe->id, vbuf, sizeof(vbuf));
        else if (q->view)
          log_escape_text(q->view, vbuf, sizeof(vbuf));
        if (q->id)
          log_escape_text(q->id, pane, sizeof(pane));
        x0 = h->margin_px + (int)llround((double)q->x * h->cell_w);
        x1 = h->margin_px +
             (int)llround((double)(q->x + q->cols) * h->cell_w);
        y0 = h->content_top + q->y * h->line_h;
        y1 = h->content_top + (q->y + q->rows) * h->line_h;
        if (x0 < 0)
          x0 = 0;
        if (x1 > W)
          x1 = W;
        if (y0 < h->content_top)
          y0 = h->content_top;
        if (y1 > h->status_top)
          y1 = h->status_top;
        memset(&g, 0, sizeof(g));
        ok = (q->cols > 0 && q->rows > 0 && x1 > x0 && y1 > y0) &&
             host_pane_modeline_geom(h, v, q, x0, y0, x1, y1, &g);
        ok = ok && host_mode_info_for_service_pane_ctx(h, v, q, &mi,
                                                        &focused);
        if (!ok) {
          memset(&mi, 0, sizeof(mi));
          memset(&g, 0, sizeof(g));
          focused = q->id && v->active_pane &&
                    strcmp(q->id, v->active_pane) == 0;
        }
        if (ok && !is_dir && !util_vis && qe &&
            (qe->editable || host_entry_is_code_overview(qe)) &&
            !host_execute_modeline_override(h, focused, NULL, NULL, 0))
          (void)host_modeline_dir_text(h, qe, dirtext, sizeof(dirtext));
        if (ok && !is_dir && mi.valid) {
          if (host_execute_modeline_override(h, focused, &mi, labeltext,
                                             sizeof(labeltext))) {
            /* overlay title owns the focused pane modeline */
          }
          else if (util_vis) {
            const char *ul = host_utility_modeline_label(h, q);

            snprintf(labeltext, sizeof(labeltext), "%s", ul ? ul : "");
          }
          else {
            const char *nm = qe && qe->buffer_name && qe->buffer_name[0]
                                 ? qe->buffer_name
                                 : (qe && qe->title && qe->title[0]
                                        ? qe->title
                                        : (v->buffer_name ? v->buffer_name
                                                          : ""));
            size_t lu;

            if (qe && host_buffers_modeline_label(h, qe, 1, labeltext,
                                                  sizeof(labeltext))) {
              /* telemetry keeps the filter term redacted */
            }
            else if (qe && qe->has_builtin && qe->builtin_surface &&
                strcmp(qe->builtin_surface, "vc") == 0)
              host_vc_modeline_label(h, q, labeltext, sizeof(labeltext));
            else if (qe && qe->has_builtin && qe->builtin_surface &&
                (strcmp(qe->builtin_surface, "docker") == 0 ||
                 strcmp(qe->builtin_surface, "docker-details") == 0))
              host_docker_modeline_label(h, qe, labeltext, sizeof(labeltext));
            else if (qe && host_entry_is_code_new(qe)) {
              char cdir[1024], cshort[1024];

              cdir[0] = cshort[0] = '\0';
              (void)host_entry_current_dir(h, qe, cdir, sizeof(cdir));
              if (cdir[0])
                (void)host_dir_short_home(cdir, cshort, sizeof(cshort));
              if (cshort[0])
                snprintf(labeltext, sizeof(labeltext), "%s", cshort);
              else
                host_modeline_label(&mi, nm, labeltext, sizeof(labeltext));
            }
            else
              host_modeline_label(&mi, nm, labeltext, sizeof(labeltext));
            lu = strlen(labeltext);
            if (qe && qe->modified_on_disk && lu + 8 < sizeof(labeltext))
              strcat(labeltext, " [disk]");
          }
        }
        if (ok && is_dir && qe) {
          HostDirHeaderGeom hg;
          int cols = host_pane_content_cols_for(h, q, qe);

          if (host_dir_header_geom(qe, cols, &hg))
            clear_icon = hg.clear_present;
        }
        if (ok && g.close_present &&
            (focused || host_modeline_pointer_in_rect(h, x0, y0, x1, y1)))
          close_visible = 1;
        host_log_modeline_line("service", pane, vbuf[0] ? vbuf : "-",
                               &mi, ok && !util_vis ? mi.modified : 0,
                               ok && !util_vis && qe && qe->modified_on_disk
                                   ? 1 : 0,
                               ok ? &g : NULL, focused,
                               ok ? g.clickable : 0, dirtext, mr,
                               content_rows, body_rows, clear_icon,
                               close_visible, labeltext);
      }
      return;
    }
    if (v && v->n_panes == 0 && v->has_buffer) {
      HostModelineGeom g;
      int have_g;
      char dirtext[1024];
      int local_rows = host_local_content_rows(h);

      dirtext[0] = '\0';
      memset(&mi, 0, sizeof(mi));
      if (!host_utility_mode_info(h, NULL, &mi))
        host_mode_from_syntax(host_view_buffer_effective_language(h, v),
                              "service", v->modified ? 1 : 0, &mi);
      vbuf[0] = '\0';
      if (v->buffer_name)
        log_escape_text(v->buffer_name, vbuf, sizeof(vbuf));
      memset(&g, 0, sizeof(g));
      have_g = host_core_modeline_geom(h, &g);
      if (!host_utility_on_active_pane(h))
        (void)host_modeline_core_dir_text(h, dirtext, sizeof(dirtext));
      {
        char labeltext[256];
        const char *nm = v->buffer_name ? v->buffer_name : "";
        const char *ul = host_utility_on_active_pane(h)
                             ? host_utility_modeline_label(h, NULL)
                             : NULL;

        if (ul)
          snprintf(labeltext, sizeof(labeltext), "%s", ul);
        else if (host_buffers_modeline_label(h, NULL, 1, labeltext,
                                             sizeof(labeltext))) {
          /* local Buffers fallback keeps filter term redacted */
        }
        else
          host_modeline_label(&mi, nm, labeltext, sizeof(labeltext));
        host_log_modeline_line("service", "-", vbuf[0] ? vbuf : "-", &mi,
                               ul ? 0 : mi.modified, 0,
                               have_g ? &g : NULL, 1,
                               have_g ? g.clickable : 0, dirtext, 1,
                               local_rows + 1, local_rows, 0,
                               have_g && g.close_present ? 1 : 0, labeltext);
      }
      return;
    }
    host_log_modeline_line("service", "-", "-", NULL, 0, 0, NULL, 0, 0,
                           "", 0, 0, 0, 0, 0, "");
    return;
  }
  if (h->core && host_mode_info_current(h, &mi, &e, &p)) {
    HostModelineGeom g;
    int have_g;
    char dirtext[1024];
    int local_rows = host_local_content_rows(h);

    dirtext[0] = '\0';
    vbuf[0] = '\0';
    {
      const char *name = slice_current_name(h->core);

      log_escape_text(name ? name : "", vbuf, sizeof(vbuf));
    }
    memset(&g, 0, sizeof(g));
    have_g = host_core_modeline_geom(h, &g);
    if (!host_utility_on_active_pane(h))
      (void)host_modeline_core_dir_text(h, dirtext, sizeof(dirtext));
    {
      char labeltext[256];
      const char *nm = slice_current_name(h->core);
      const char *ul = host_utility_on_active_pane(h)
                           ? host_utility_modeline_label(h, NULL)
                           : NULL;

      if (ul)
        snprintf(labeltext, sizeof(labeltext), "%s", ul);
      else if (host_buffers_modeline_label(h, NULL, 1, labeltext,
                                           sizeof(labeltext))) {
        /* legacy local Buffers keeps filter term redacted */
      }
      else
        host_modeline_label(&mi, nm ? nm : "", labeltext, sizeof(labeltext));
      host_log_modeline_line(host_test_buf_active(h) ? "testbuf" : "core",
                             "-", vbuf[0] ? vbuf : "-", &mi,
                             ul ? 0 : mi.modified, 0,
                             have_g ? &g : NULL, 1,
                             have_g ? g.clickable : 0, dirtext, 1,
                             local_rows, local_rows, 0,
                             have_g && g.close_present ? 1 : 0, labeltext);
    }
    return;
  }
  if (!h->core)
    return;
  host_log_modeline_line("core", "-", "-", NULL, 0, 0, NULL, 0, 0, "",
                         0, 0, 0, 0, 0, "");
}


/* Todo 167: bounded, content-free column indicator geometry/color evidence. */
static void host_log_column_indicator_line(const Host *h, const char *surface,
                                           const char *pane, const char *view,
                                           const HostColumnIndicatorGeom *g) {
  const HostPalette *pal = host_palette(h);
  char pb[128];
  char vb[192];
  char bg[16], bc[16], fg[16];
  int focused = g ? g->focused : 0;
  int visible = g ? g->visible : 0;
  int col = g ? g->col : 0;
  int text_cols = g ? g->text_cols : 0;

  if (!h || h->opt.quiet_log || h->opt.dev_log)
    return;
  log_escape_text_limit(pane ? pane : "", pb, sizeof(pb), 80);
  log_escape_text_limit(view ? view : "", vb, sizeof(vb), 120);
  host_gutter_hex(pal->overlay_bg, bg, sizeof(bg));
  host_gutter_hex(pal->overlay_border, bc, sizeof(bc));
  host_gutter_hex(pal->text_emph, fg, sizeof(fg));
  printf("info host_column_indicator surface=%s pane=%s view=\"%s\" "
         "focused=%d visible=%d col=%d text=\"%s\" text_cols=%d "
         "x=%d y=%d w=%d h=%d text_x=%d text_y=%d text_w=%d text_h=%d "
         "clip_x=%d clip_y=%d clip_w=%d clip_h=%d border=%d "
         "bg=%s border_color=%s fg=%s theme=%s scale=%d "
         "source=column_indicator\n",
         surface ? surface : "", pb[0] ? pb : "-", vb, focused, visible, col,
         g && visible ? g->text : "", text_cols, g ? g->box_x0 : 0,
         g ? g->box_y0 : 0,
         g && visible ? g->box_x1 - g->box_x0 : 0,
         g && visible ? g->box_y1 - g->box_y0 : 0, g ? g->text_x : 0,
         g ? g->text_y : 0, g && visible ? g->text_w : 0,
         g && visible ? g->text_h : 0, g ? g->content_x0 : 0,
         g ? g->content_y0 : 0,
         g && g->content_x1 > g->content_x0
             ? g->content_x1 - g->content_x0 : 0,
         g && g->content_y1 > g->content_y0
             ? g->content_y1 - g->content_y0 : 0,
         g ? g->border : 0, bg, bc, fg, host_theme_name(h),
         h->scale > 0 ? h->scale : 1);
}


static void host_log_column_indicators(Host *h) {
  const ServiceView *v;
  const HostPalette *pal;
  int s;
  int W;
  int i;

  if (!h || h->opt.quiet_log || h->opt.dev_log)
    return;
  pal = host_palette(h);
  if (!pal)
    return;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  if (h->svc) {
    v = service_client_view(h->svc);

    if (v && v->n_panes > 0) {
      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *p = &v->panes[i];
        const ServiceViewEntry *ae = p->view
            ? service_view_find_entry(v, p->view) : NULL;
        HostColumnIndicatorGeom g;
        const char *view = ae && ae->id ? ae->id
                           : (p->view ? p->view : "");

        memset(&g, 0, sizeof(g));
        (void)host_column_indicator_service_pane_geom(h, v, p, W, &g);
        host_log_column_indicator_line(h, "service", p->id ? p->id : "",
                                       view, &g);
      }
      return;
    }
    if (v && v->n_panes == 0 && v->has_buffer) {
      HostColumnIndicatorGeom g;

      memset(&g, 0, sizeof(g));
      (void)host_column_indicator_local_geom(h, W, &g);
      host_log_column_indicator_line(h, "service", "",
                                     v->buffer_name ? v->buffer_name : "", &g);
      return;
    }
    host_log_column_indicator_line(h, "service", "", "", NULL);
    return;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    HostColumnIndicatorGeom g;
    const char *name = slice_current_name(h->core);

    memset(&g, 0, sizeof(g));
    (void)host_column_indicator_local_geom(h, W, &g);
    host_log_column_indicator_line(h, "core", "", name ? name : "", &g);
  }
}


/* Additive output footer/modeline busy/exit evidence (todo 152): safe,
 * bounded, control-free log fields per shell/compile output pane. */
static void host_log_output_footers(Host *h) {
  const ServiceView *v;
  int s;
  int W;
  int i;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *ae = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    HostModeInfo mi;
    HostOutputFooterGeom fg;
    HostModelineGeom ml;
    char vbuf[160];
    char pbuf[96];
    char kindbuf[48];
    char statusbuf[120];
    char errbuf[240];
    char sfbuf[80];
    char iconbuf[32];
    char textbuf[256];
    char cwdbuf[512];
    char cwdfit[512];
    char busybuf[80];
    char exitbuf[32];
    int x0, y0, x1, y1;
    int have_fg = 0;
    int have_ml = 0;

    if (!ae || !host_entry_is_output(ae))
      continue;
    memset(&mi, 0, sizeof(mi));
    host_mode_info_for_entry(ae, &mi);
    memset(&fg, 0, sizeof(fg));
    memset(&ml, 0, sizeof(ml));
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
    if (p->cols > 0 && p->rows > 0 && x1 > x0 && y1 > y0) {
      have_fg = host_output_footer_pane_geom(h, v, p, x0, y0, x1, y1, &fg);
      have_ml = host_pane_modeline_geom(h, v, p, x0, y0, x1, y1, &ml);
    }
    log_escape_text_limit(ae->id ? ae->id : "", vbuf, sizeof(vbuf), 120);
    log_escape_text_limit(p->id ? p->id : "", pbuf, sizeof(pbuf), 80);
    log_escape_text_limit(
        ae->output_kind && ae->output_kind[0] ? ae->output_kind
        : (ae->surface ? ae->surface : ""),
        kindbuf, sizeof(kindbuf), 32);
    host_close_buffer_safe_target(ae->output_status ? ae->output_status : "",
                                  sfbuf, sizeof(sfbuf));
    log_escape_text_limit(sfbuf, statusbuf, sizeof(statusbuf), 64);
    host_close_buffer_safe_target(ae->output_error ? ae->output_error : "",
                                  sfbuf, sizeof(sfbuf));
    log_escape_text_limit(sfbuf, errbuf, sizeof(errbuf), 200);
    log_escape_text_limit(mi.output_icon, iconbuf, sizeof(iconbuf), 24);
    log_escape_text_limit(mi.output_status_text, textbuf, sizeof(textbuf),
                          200);
    host_close_buffer_safe_target(fg.cwd_full, cwdbuf, sizeof(cwdbuf));
    host_close_buffer_safe_target(fg.cwd_fit, cwdfit, sizeof(cwdfit));
    log_escape_text_limit(mi.output_modeline, busybuf, sizeof(busybuf), 48);
    if (ae->output_has_exit_code)
      snprintf(exitbuf, sizeof(exitbuf), "%d", ae->output_exit_code);
    else
      snprintf(exitbuf, sizeof(exitbuf), "-");
    printf("info host_output_footer pane=%s view=%s kind=%s state=%s "
           "running=%d exit_code=%s status=%s error=\"%s\" "
           "footer_visible=%d footer_y=%d footer_h=%d footer_bg=%d "
           "footer_icon=%s footer_text=\"%s\" status_cols=%d "
           "cwd=\"%s\" cwd_visible=\"%s\" cwd_x=%d cwd_w=%d cwd_cols=%d "
           "text_x=%d text_w=%d icon_x=%d icon_w=%d "
           "modeline_busy=\"%s\" busy_x=%d busy_y=%d busy_w=%d busy_h=%d "
           "busy_cols=%d interactive=%d busy=%d\n",
           pbuf, vbuf, kindbuf, mi.output_state, mi.output_running,
           exitbuf, statusbuf, errbuf,
           have_fg ? 1 : 0,
           have_fg ? fg.y0 : 0,
           have_fg ? fg.y1 - fg.y0 : 0,
           have_fg ? fg.busy_bg : 0,
           iconbuf[0] ? iconbuf : "-",
           textbuf, have_fg ? fg.text_cols : 0,
           cwdbuf, cwdfit,
           have_fg ? fg.cwd_x : 0,
           have_fg ? fg.cwd_w : 0,
           have_fg ? fg.cwd_cols : 0,
           have_fg ? fg.text_x : 0,
           have_fg ? fg.text_w : 0,
           have_fg ? fg.icon_x : 0,
           have_fg ? fg.icon_w : 0,
           busybuf,
           have_ml ? ml.busy_x : 0,
           have_ml ? ml.busy_y : 0,
           have_ml ? ml.busy_w : 0,
           have_ml ? ml.busy_h : 0,
           have_ml ? ml.busy_cols : 0,
           ae->output_interactive, ae->output_busy);
  }
}


static uint64_t host_visual_hash_bytes(uint64_t h, const void *data,
                                        size_t len) {
  const unsigned char *p = data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}


static uint64_t host_visual_hash_str(uint64_t h, const char *s) {
  size_t len;

  if (!s)
    return host_visual_hash_bytes(h, "\x00", 1);
  len = strlen(s);
  h = host_visual_hash_bytes(h, &len, sizeof(len));
  return host_visual_hash_bytes(h, s, len);
}


static uint64_t host_visual_hash_i64(uint64_t h, long long v) {
  return host_visual_hash_bytes(h, &v, sizeof(v));
}

static uint64_t host_occurrence_row_hash(uint64_t rh,
                                         const HostOccurrenceState *st,
                                         int line_index, const char *line,
                                         size_t len) {
  size_t p = 0;
  int n = 0;

  if (!st || !st->active || !line || st->qlen == 0 || len < st->qlen)
    return host_visual_hash_i64(rh, 0);
  while (p + st->qlen <= len) {
    if (memcmp(line + p, st->query, st->qlen) == 0) {
      if (occ_match_allowed(st, line_index, line, len, p)) {
        rh = host_visual_hash_i64(rh, (long long)p);
        rh = host_visual_hash_i64(rh, (long long)(p + st->qlen));
        n++;
      }
      p += st->qlen;
    }
    else {
      p++;
    }
  }
  if (n == 0)
    return host_visual_hash_i64(rh, 0);
  return host_visual_hash_i64(rh, n + 1);
}


uint64_t host_hover_tooltip_scene_hash(uint64_t ph,
                                       const HostHoverTooltipGeom *g) {
  if (!g || !g->visible)
    return host_visual_hash_i64(ph, 0);
  ph = host_visual_hash_i64(ph, 1);
  ph = host_visual_hash_str(ph, g->kind_name);
  ph = host_visual_hash_str(ph, g->text);
  ph = host_visual_hash_i64(ph, g->x0);
  ph = host_visual_hash_i64(ph, g->y0);
  ph = host_visual_hash_i64(ph, g->x1);
  ph = host_visual_hash_i64(ph, g->y1);
  ph = host_visual_hash_i64(ph, g->text_x);
  ph = host_visual_hash_i64(ph, g->text_y);
  ph = host_visual_hash_i64(ph, g->text_w);
  ph = host_visual_hash_i64(ph, g->text_h);
  ph = host_visual_hash_i64(ph, g->border);
  ph = host_visual_hash_i64(ph, g->pad);
  ph = host_visual_hash_i64(ph, g->font_px);
  return ph;
}


/* Todo 167 column indicator visibility/text/geometry fingerprint included in
 * view/scene hashes so column text or focus/narrow/scroll/theme/scale/
 * resize/split geometry changes dirty the owning row for partial/full parity. */
uint64_t host_column_indicator_scene_hash(uint64_t ph,
                                          const HostColumnIndicatorGeom *g) {
  if (!g || !g->visible)
    return host_visual_hash_i64(ph, 0);
  ph = host_visual_hash_i64(ph, 1);
  ph = host_visual_hash_i64(ph, g->focused);
  ph = host_visual_hash_i64(ph, g->col);
  ph = host_visual_hash_str(ph, g->text);
  ph = host_visual_hash_i64(ph, g->text_cols);
  ph = host_visual_hash_i64(ph, g->box_x0);
  ph = host_visual_hash_i64(ph, g->box_y0);
  ph = host_visual_hash_i64(ph, g->box_x1);
  ph = host_visual_hash_i64(ph, g->box_y1);
  ph = host_visual_hash_i64(ph, g->text_x);
  ph = host_visual_hash_i64(ph, g->text_y);
  ph = host_visual_hash_i64(ph, g->text_w);
  ph = host_visual_hash_i64(ph, g->text_h);
  ph = host_visual_hash_i64(ph, g->border);
  return ph;
}


/* Todo 133 modified-on-disk popup visibility/geometry fingerprint included in
 * view/scene hashes so show/hide/theme/scale/geometry changes dirty the owning
 * pane rows for partial/full redraw parity. */
int host_disk_popup_scene_hash(uint64_t ph,
                               const HostDiskPopupGeom *g) {
  int i;

  if (!g || !g->visible)
    return host_visual_hash_i64(ph, 0);
  ph = host_visual_hash_i64(ph, 1);
  ph = host_visual_hash_i64(ph, g->kind);
  ph = host_visual_hash_i64(ph, g->rows);
  ph = host_visual_hash_i64(ph, g->focused);
  ph = host_visual_hash_i64(ph, g->box_x0);
  ph = host_visual_hash_i64(ph, g->box_y0);
  ph = host_visual_hash_i64(ph, g->box_x1);
  ph = host_visual_hash_i64(ph, g->box_y1);
  ph = host_visual_hash_i64(ph, g->accent_x1 - g->accent_x0);
  ph = host_visual_hash_i64(ph, g->border_y1 - g->border_y0);
  ph = host_visual_hash_i64(ph, g->marker_x0);
  ph = host_visual_hash_i64(ph, g->marker_y0);
  ph = host_visual_hash_i64(ph, g->marker_x1);
  ph = host_visual_hash_i64(ph, g->marker_y1);
  ph = host_visual_hash_i64(ph, g->text_x);
  ph = host_visual_hash_i64(ph, g->text_y);
  ph = host_visual_hash_i64(ph, g->text_w);
  ph = host_visual_hash_i64(ph, g->text_h);
  ph = host_visual_hash_i64(ph, g->btn_count);
  ph = host_visual_hash_str(ph, g->pane);
  ph = host_visual_hash_str(ph, g->view);
  ph = host_visual_hash_str(ph, g->buffer);
  for (i = 0; i < g->btn_count && i < 2; i++) {
    ph = host_visual_hash_i64(ph, g->btn_action[i]);
    ph = host_visual_hash_str(ph, g->btn_label[i]);
    ph = host_visual_hash_str(ph, g->btn_state[i]);
    ph = host_visual_hash_i64(ph, g->btn_x0[i]);
    ph = host_visual_hash_i64(ph, g->btn_y0[i]);
    ph = host_visual_hash_i64(ph, g->btn_x1[i]);
    ph = host_visual_hash_i64(ph, g->btn_y1[i]);
  }
  return ph;
}


/* Assist sidebar geometry fingerprint. Scene-level keys must not include
 * sidebar content: hidden sidebar state or a changed summary line must only
 * dirty the affected rows, never force a whole-frame redraw. */
static uint64_t host_assist_geometry_hash(uint64_t ph, const Host *h) {
  const HostAssist *a = &h->assist;

  ph = host_visual_hash_i64(ph, a->enabled);
  ph = host_visual_hash_i64(ph, a->visible);
  ph = host_visual_hash_i64(ph, a->narrow);
  ph = host_visual_hash_i64(ph, a->width);
  ph = host_visual_hash_i64(ph, a->frame_cols);
  ph = host_visual_hash_i64(ph, a->main_cols);
  ph = host_visual_hash_i64(ph, a->sidebar_cols);
  ph = host_visual_hash_i64(ph, a->sep_x0);
  ph = host_visual_hash_i64(ph, a->sep_x1);
  ph = host_visual_hash_i64(ph, a->body_x0);
  ph = host_visual_hash_i64(ph, a->body_x1);
  ph = host_visual_hash_i64(ph, a->y0);
  ph = host_visual_hash_i64(ph, a->y1);
  ph = host_visual_hash_i64(ph, a->content_rows);
  if (a->visible) {
    ph = host_visual_hash_i64(ph, a->inner_x0);
    ph = host_visual_hash_i64(ph, a->inner_x1);
    ph = host_visual_hash_i64(ph, a->text_x0);
    ph = host_visual_hash_i64(ph, a->text_x1);
    ph = host_visual_hash_i64(ph, a->text_cols);
    ph = host_visual_hash_i64(ph, a->outer_pad_px);
    ph = host_visual_hash_i64(ph, a->box_pad_x_px);
    ph = host_visual_hash_i64(ph, a->box_pad_y_px);
    ph = host_visual_hash_i64(ph, a->section_gap_px);
    ph = host_visual_hash_i64(ph, a->end_spacer_px);
    ph = host_visual_hash_i64(ph, a->content_height_px);
    ph = host_visual_hash_i64(ph, a->content_lines);
    ph = host_visual_hash_i64(ph, a->footer_lines);
    ph = host_visual_hash_i64(ph, a->footer_rows);
    ph = host_visual_hash_i64(ph, a->content_view_rows);
    ph = host_visual_hash_i64(ph, a->footer_first_row);
    ph = host_visual_hash_i64(ph, a->footer_y);
  }
  return ph;
}


/* Assist content fingerprint for view-update redraw decisions. Hidden sidebar
 * content is ignored so invisible metadata churn does not force frames. */
static uint64_t host_assist_visual_hash(uint64_t ph, const Host *h) {
  const HostAssist *a = &h->assist;

  ph = host_assist_geometry_hash(ph, h);
  if (a->visible) {
    ph = host_visual_hash_i64(ph, a->scroll_top);
    ph = host_visual_hash_i64(ph, a->n_lines);
    ph = host_visual_hash_i64(ph, a->n_sections);
    ph = host_visual_hash_i64(ph, (long long)a->content_hash);
  }
  return ph;
}


/* Todo 137 ruler override/options fingerprint for view/scene hashes so
 * option or buffer-toggle changes dirty the owning pane rows. */
static uint64_t host_ruler_overrides_hash(uint64_t ph, const Host *h) {
  int i;

  if (!h)
    return host_visual_hash_i64(ph, 0);
  ph = host_visual_hash_i64(ph, h->ruler_override_count);
  for (i = 0; i < h->ruler_override_count && i < HOST_RULER_OVERRIDE_MAX; i++) {
    ph = host_visual_hash_str(ph, h->ruler_overrides[i].key);
    ph = host_visual_hash_i64(ph, h->ruler_overrides[i].enabled);
  }
  ph = host_visual_hash_i64(ph, h->outline_override_count);
  for (i = 0; i < h->outline_override_count &&
              i < HOST_OUTLINE_OVERRIDE_MAX; i++) {
    ph = host_visual_hash_str(ph, h->outline_overrides[i].key);
    ph = host_visual_hash_i64(ph, h->outline_overrides[i].enabled);
  }
  return ph;
}

static uint64_t host_ruler_pane_hash(uint64_t ph, const Host *h,
                                     const ServiceViewEntry *ae,
                                     const ServicePane *p) {
  char rkey[HOST_RULER_KEY_CAP];
  const char *rid;
  HostRulerOptions ro;

  if (!ae || !host_entry_is_text_editable(ae))
    return host_visual_hash_i64(ph, 0);
  rid = ae->id ? ae->id : (p && p->view ? p->view : "");
  snprintf(rkey, sizeof(rkey), "svc:%s", rid);
  host_ruler_options_resolve(h, rkey, &ro);
  ph = host_visual_hash_i64(ph, 1);
  ph = host_visual_hash_i64(ph, ro.enabled);
  ph = host_visual_hash_i64(ph, ro.col);
  return ph;
}


int host_visual_modal_active(const Host *h) {
  if (!h)
    return 1;
  if (h->host_prompt_active ||
      (h->special.active && !host_vc_active(h) &&
       !host_docker_active(h)) || h->man.active ||
      host_messages_active(h) || host_options_active(h) || h->host_shrug_active ||
      host_utility_on_active_pane(h) ||
      h->host_echo_kind != HOST_ECHO_NONE)
    return 1;
  return 0;
}


static int host_other_modal_active(const Host *h) {
  if (!h)
    return 1;
  return (h->special.active && !host_vc_active(h) &&
          !host_docker_active(h) &&
          h->special.kind != HOST_SPECIAL_VIEW_CODE_NEW) ||
         h->man.active ||
         host_messages_active(h) || host_options_active(h) ||
         h->host_shrug_active || host_utility_on_active_pane(h) ||
         h->host_echo_kind != HOST_ECHO_NONE;
}

/* Prompts that only paint a bounded panel/band/dialog can use the same
 * dirty-row partial redraw path as the pane content. Other modal surfaces
 * remain full-redraw (their full-window row hashing is not modelled here). */
static int host_prompt_partial_supported(const Host *h) {
  if (!h || !h->host_prompt_active)
    return 0;
  return host_prompt_panel_kind(h) || host_prompt_inline_goto_line(h) ||
         host_prompt_is_yesno(h->host_prompt_kind);
}

int host_partial_redraw_allowed(const Host *h) {
  if (!h || host_other_modal_active(h))
    return 0;
  if (!h->host_prompt_active)
    return 1;
  return host_prompt_partial_supported(h);
}

/* Host-owned modal/overlay views that fully replace the active pane content
 * and depend only on host state (never on the service view). A service view
 * update arriving while one of these is open cannot change what is visible,
 * so skip the redraw instead of repainting the whole 4K frame for every
 * background agent update. Service-derived builtins (buffers/code-sessions/
 * search/samples), prompts, messages/shrug/echo and other overlays stay
 * conservative (redraw on view updates). */
static int host_modal_skip_safe(const Host *h) {
  int safe = 0;

  if (!h || h->host_prompt_active)
    return 0;
  if (h->host_shrug_active || h->host_echo_kind != HOST_ECHO_NONE)
    return 0;
  if (host_messages_active(h))
    return 0;
  if (host_options_active(h))
    safe = 1;
  if (host_utility_on_active_pane(h)) {
    if (!host_utility_modal_active(h))
      return 0;
    safe = 1;
  }
  if (h->man.active) {
    if (!host_man_active(h))
      return 0;
    safe = 1;
  }
  if (h->special.active && !host_vc_active(h) && !host_docker_active(h)) {
    switch (h->special.kind) {
    case HOST_SPECIAL_VIEW_DESCRIBE:
    case HOST_SPECIAL_VIEW_ABOUT:
    case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    case HOST_SPECIAL_VIEW_OPTIONS:
    case HOST_SPECIAL_VIEW_MAN:
    case HOST_SPECIAL_VIEW_TEST_BUF:
      safe = 1;
      break;
    default:
      return 0;
    }
  }
  return safe;
}

/* Conservative fingerprint of the prompt overlay state. Mixed only into the
 * grid rows covered by the prompt's bounded panel/band/dialog: unchanged
 * prompt rows stay clean while prompt typing/cursor changes dirty just those
 * rows; closing or moving the prompt naturally invalidates the old row range
 * because those rows no longer carry the prompt hash. */
static int host_prompt_scene_bounds(const Host *h, int W, int H, int *y0,
                                   int *y1) {
  if (!host_prompt_partial_supported(h))
    return 0;
  if (host_prompt_panel_kind(h)) {
    HostPromptPanelGeom g;

    if (h->svc) {
      const ServiceView *v = service_client_view(h->svc);
      int visible = 0;
      int i;

      if (v) {
        for (i = 0; i < v->n_panes; i++)
          if (host_prompt_on_pane(h, &v->panes[i]))
            visible++;
      }
      if (visible > 1)
        return 0; /* multiple pane panels: mix the prompt hash into all rows */
    }
    if (host_prompt_panel_geom((Host *)h, W, H, &g)) {
      *y0 = g.y0;
      *y1 = g.y1;
      return 1;
    }
    return 0;
  }
  if (host_prompt_inline_goto_line(h)) {
    HostPromptBandGeom g;

    if (host_prompt_band_geom((Host *)h, W, &g)) {
      *y0 = g.y0;
      *y1 = g.y1;
      return 1;
    }
    return 0;
  }
  if (host_prompt_is_yesno(h->host_prompt_kind)) {
    HostConfirmDialogGeom g;

    if (host_confirm_dialog_geom(h, W, H, &g)) {
      *y0 = g.box_y0;
      *y1 = g.box_y1;
      return 1;
    }
    return 0;
  }
  return 0;
}

static uint64_t host_prompt_scene_hash(const Host *h) {
  uint64_t ph = 1469598103934665603ULL;
  int s;
  int W;
  int H;
  int i;

  if (!host_prompt_partial_supported(h))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width > 0 ? h->width * s : 0;
  H = h->height > 0 ? h->height * s
                    : (h->status_top > 0 ? h->status_top : 0);
  ph = host_visual_hash_str(ph, h->host_prompt_kind);
  ph = host_visual_hash_str(ph, h->host_prompt_target);
  ph = host_visual_hash_str(ph, h->host_prompt_view);
  ph = host_visual_hash_str(ph, h->host_prompt_owner);
  ph = host_visual_hash_str(ph, h->host_prompt_pane);
  ph = host_visual_hash_str(ph, h->host_prompt_session);
  ph = host_visual_hash_str(ph, h->host_prompt_dir);
  ph = host_visual_hash_str(ph, h->host_prompt_text);
  ph = host_visual_hash_str(ph, h->host_prompt_placeholder);
  ph = host_visual_hash_i64(ph, (long long)h->host_prompt_cursor);
  ph = host_visual_hash_i64(ph, h->host_prompt_quote_pending);
  ph = host_visual_hash_str(ph, host_theme_name(h));
  ph = host_visual_hash_i64(ph, s);
  ph = host_visual_hash_i64(ph, h->opt.size_px);
  ph = host_visual_hash_i64(ph, h->line_h);
  ph = host_visual_hash_i64(ph, W);
  ph = host_visual_hash_i64(ph, H);
  ph = host_visual_hash_i64(ph, h->status_top);
  ph = host_visual_hash_i64(ph, h->content_top);
  if (host_prompt_panel_kind(h)) {
    HostPromptPanelGeom g;
    int ok = host_prompt_panel_geom((Host *)h, W, H, &g);

    ph = host_visual_hash_i64(ph, ok);
    if (ok) {
      ph = host_visual_hash_i64(ph, g.valid);
      ph = host_visual_hash_i64(ph, g.x0);
      ph = host_visual_hash_i64(ph, g.y0);
      ph = host_visual_hash_i64(ph, g.x1);
      ph = host_visual_hash_i64(ph, g.y1);
      ph = host_visual_hash_i64(ph, g.header_rows);
      ph = host_visual_hash_i64(ph, g.input_rows);
      ph = host_visual_hash_i64(ph, g.under_rows);
      ph = host_visual_hash_i64(ph, g.content_y0);
      ph = host_visual_hash_i64(ph, g.content_rows);
      ph = host_visual_hash_i64(ph, g.content_shift_rows);
      ph = host_visual_hash_i64(ph, g.content_shift);
      ph = host_visual_hash_i64(ph, g.bottom_anchor);
      ph = host_visual_hash_i64(ph, g.anchor_rows);
      ph = host_visual_hash_i64(ph, g.input_text_x0);
      ph = host_visual_hash_i64(ph, g.input_text_x1);
      ph = host_visual_hash_i64(ph, g.input_cols);
      ph = host_visual_hash_i64(ph, g.cursor_col);
      ph = host_visual_hash_i64(ph, g.scroll_col);
      ph = host_visual_hash_i64(ph, g.input_line);
      ph = host_visual_hash_i64(ph, g.input_scroll_line);
      ph = host_visual_hash_i64(ph, g.input_wrap_rows);
      ph = host_visual_hash_i64(ph, g.cursor_visible);
      ph = host_visual_hash_str(ph, g.icon_name);
      ph = host_visual_hash_i64(ph, g.icon_kind);
      ph = host_visual_hash_str(ph, g.pane);
      ph = host_visual_hash_str(ph, g.kind);
      ph = host_visual_hash_str(ph, g.title);
      ph = host_visual_hash_i64(ph, g.under_kind);
      ph = host_visual_hash_i64(ph, g.under_count);
      ph = host_visual_hash_i64(ph, g.under_top);
      ph = host_visual_hash_i64(ph, g.under_selected);
      ph = host_visual_hash_i64(ph, g.under_visible);
      ph = host_visual_hash_i64(ph, g.under_rec_count);
      ph = host_visual_hash_i64(ph, g.under_rec_shown);
      ph = host_visual_hash_i64(ph, g.under_rec_y);
      ph = host_visual_hash_i64(ph, g.under_rec_top);
      ph = host_visual_hash_i64(ph, g.under_rec_selected);
      ph = host_visual_hash_i64(ph, g.under_all_count);
      ph = host_visual_hash_str(ph, g.under_key);
    }
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_active);
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_focus);
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_count);
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_cursor);
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_scroll);
    ph = host_visual_hash_i64(ph, h->host_prompt_mounts_truncated);
    for (i = 0; i < h->host_prompt_mounts_count && i < HOST_CODE_MOUNTS_CAP;
         i++) {
      ph = host_visual_hash_str(ph, h->host_prompt_mounts_path[i]);
      ph = host_visual_hash_str(ph, h->host_prompt_mounts_label[i]);
      ph = host_visual_hash_i64(ph, h->host_prompt_mounts_ro[i]);
      ph = host_visual_hash_i64(ph, h->host_prompt_mounts_value[i]);
      ph = host_visual_hash_i64(ph, h->host_prompt_mounts_selected[i]);
    }
    ph = host_visual_hash_str(ph, h->host_file_root);
    ph = host_visual_hash_i64(ph, h->host_prompt_suggest_count);
    ph = host_visual_hash_i64(ph, h->host_prompt_suggest_selected);
    ph = host_visual_hash_str(ph, h->host_prompt_suggest_lead);
    ph = host_visual_hash_str(ph, h->host_prompt_suggest_dir);
    ph = host_visual_hash_str(ph, h->host_prompt_suggest_partial);
    for (i = 0; i < h->host_prompt_suggest_count && i < HOST_FILE_SUGGEST_CAP;
         i++)
      ph = host_visual_hash_str(ph, h->host_prompt_suggest[i]);
    ph = host_visual_hash_i64(ph, h->host_prompt_cycle_active);
    ph = host_visual_hash_i64(ph, h->host_prompt_cycle_index);
    ph = host_visual_hash_str(ph, h->host_prompt_cycle_lead);
    ph = host_visual_hash_i64(ph, h->host_prompt_recent_cursor);
    ph = host_visual_hash_i64(ph, h->host_prompt_recent_selection);
    ph = host_visual_hash_i64(ph, h->host_recent_file_count);
    for (i = 0; i < h->host_recent_file_count && i < HOST_RECENT_CAP; i++)
      ph = host_visual_hash_str(ph, h->host_recent_files[i]);
    ph = host_visual_hash_i64(ph, h->host_recent_dir_count);
    for (i = 0; i < h->host_recent_dir_count && i < HOST_RECENT_CAP; i++)
      ph = host_visual_hash_str(ph, h->host_recent_dirs[i]);
  }
  if (host_prompt_inline_goto_line(h)) {
    HostPromptBandGeom g;

    if (host_prompt_band_geom((Host *)h, W, &g)) {
      ph = host_visual_hash_i64(ph, 1);
      ph = host_visual_hash_i64(ph, g.x0);
      ph = host_visual_hash_i64(ph, g.y0);
      ph = host_visual_hash_i64(ph, g.x1);
      ph = host_visual_hash_i64(ph, g.y1);
      ph = host_visual_hash_str(ph, g.pane);
    }
    else
      ph = host_visual_hash_i64(ph, 0);
  }
  if (host_prompt_is_yesno(h->host_prompt_kind)) {
    HostConfirmDialogGeom g;

    ph = host_visual_hash_i64(ph, h->host_prompt_confirm_selection);
    ph = host_visual_hash_i64(ph, h->host_prompt_confirm_hover);
    ph = host_visual_hash_i64(ph, h->host_quit_restart);
    ph = host_visual_hash_str(ph, h->host_quit_source);
    ph = host_visual_hash_str(ph, h->host_quit_keyseq);
    ph = host_visual_hash_str(ph, h->host_quit_kind);
    ph = host_visual_hash_str(ph, h->host_quit_message);
    ph = host_visual_hash_i64(ph, h->host_quit_list_total);
    ph = host_visual_hash_i64(ph, h->host_quit_list_shown);
    ph = host_visual_hash_i64(ph, h->host_quit_list_count);
    for (i = 0; i < h->host_quit_list_count && i < HOST_QUIT_LIST_MAX; i++)
      ph = host_visual_hash_str(ph, h->host_quit_list[i]);
    if (host_confirm_dialog_geom(h, W, H, &g)) {
      ph = host_visual_hash_i64(ph, 1);
      ph = host_visual_hash_i64(ph, g.box_x0);
      ph = host_visual_hash_i64(ph, g.box_y0);
      ph = host_visual_hash_i64(ph, g.box_x1);
      ph = host_visual_hash_i64(ph, g.box_y1);
      ph = host_visual_hash_i64(ph, g.list_count);
      ph = host_visual_hash_i64(ph, g.text.n_lines);
    }
    else
      ph = host_visual_hash_i64(ph, 0);
  }
  return ph ? ph : 1;
}


/* Conservative visible-output fingerprint for a service view update: hashes
 * the active pane rows/chrome and status text; inactive views, watcher
 * revisions and invisible metadata do not change it. Returns 0 when a modal
 * or host-owned surface is active (caller falls back to a full redraw). */
uint64_t host_view_visual_hash(const Host *h) {
  const ServiceView *v;
  char status[1200];
  HostSearchBarState ist;
  uint64_t ph = 1469598103934665603ULL;
  int i;
  int r;
  int s = h && h->scale > 0 ? h->scale : 1;
  int W = h && h->width > 0 ? h->width * s : 0;

  if (!h || !h->svc)
    return 0;
  if (!host_partial_redraw_allowed(h)) {
    /* Host-owned modal views: a stable nonzero fingerprint lets the caller
     * skip service-update redraws; changed modal state is redrawn by the host
     * event path, and non-safe modal kinds keep returning 0 (full redraw). */
    if (host_modal_skip_safe(h))
      return 0x484f53544d4f4441ULL;
    return 0;
  }
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  host_assist_prepare((Host *)h);
  host_build_status((Host *)h, status, sizeof(status));
  ph = host_visual_hash_str(ph, status);
  ph = host_visual_hash_i64(ph, h->host_topbar_clock_shown);
  if (h->host_topbar_clock_shown)
    ph = host_visual_hash_str(ph, h->host_topbar_clock_text);
  memset(&ist, 0, sizeof(ist));
  if (host_search_bar_state(h, &ist)) {
    ph = host_visual_hash_i64(ph, 1);
    ph = host_visual_hash_str(ph, ist.query);
    ph = host_visual_hash_i64(ph, ist.failed);
    ph = host_visual_hash_i64(ph, ist.has_match);
    ph = host_visual_hash_i64(ph, ist.match_start);
    ph = host_visual_hash_i64(ph, ist.match_end);
    ph = host_visual_hash_i64(ph, ist.backward);
    ph = host_visual_hash_i64(ph, ist.pane_index);
  }
  else
    ph = host_visual_hash_i64(ph, 0);
  ph = host_visual_hash_i64(ph, h->width);
  ph = host_visual_hash_i64(ph, h->height);
  ph = host_visual_hash_i64(ph, h->scale);
  ph = host_visual_hash_i64(ph, h->opt.size_px);
  ph = host_visual_hash_i64(ph, host_theme_cache_key(h));
  ph = host_assist_visual_hash(ph, h);
  ph = host_ruler_overrides_hash(ph, h);
  {
    HostOccurrenceOptions oo;

    host_occurrence_options_resolve(h, NULL, &oo);
    ph = host_visual_hash_i64(ph, oo.enabled);
    ph = host_visual_hash_i64(ph, oo.whole_words);
    ph = host_visual_hash_i64(ph, oo.word_around_cursor);
  }
  ph = host_visual_hash_i64(ph, h->vis_cols);
  ph = host_visual_hash_i64(ph, h->vis_rows);
  ph = host_visual_hash_i64(ph, v->n_panes);
  ph = host_visual_hash_i64(ph, v->n_splits);
  for (i = 0; i < v->n_splits; i++) {
    const ServiceSplit *sp = &v->splits[i];

    ph = host_visual_hash_str(ph, sp->path);
    ph = host_visual_hash_str(ph, sp->orientation);
    ph = host_visual_hash_i64(ph, sp->divider);
    ph = host_visual_hash_i64(ph, (long long)(sp->ratio * 1000000.0));
  }
  ph = host_visual_hash_str(ph, v->active_pane);
  ph = host_visual_hash_str(ph, v->focus);
  ph = host_visual_hash_str(ph, v->status);
  ph = host_visual_hash_str(ph, v->buffer_name);
  ph = host_visual_hash_i64(ph, v->has_buffer);
  ph = host_visual_hash_i64(ph, v->modified);
  ph = host_visual_hash_i64(ph, v->point);
  ph = host_visual_hash_i64(ph, v->cursor_x);
  ph = host_visual_hash_i64(ph, v->cursor_y);
  ph = host_visual_hash_i64(ph, v->n_attention);
  ph = host_visual_hash_i64(ph, v->n_sessions);
  ph = host_visual_hash_i64(ph, v->n_visible);
  if (v->n_panes == 0) {
    HostDiskPopupGeom lpg;
    HostRulerOptions rlo;
    HostColumnIndicatorGeom lcig;

    host_ruler_options_resolve(h, NULL, &rlo);
    ph = host_visual_hash_i64(ph, rlo.enabled);
    ph = host_visual_hash_i64(ph, rlo.col);
    ph = host_visual_hash_str(ph, v->buffer_text);
    for (i = 0; i < v->n_visible; i++)
      ph = host_visual_hash_str(ph, v->visible_lines ? v->visible_lines[i]
                                                     : NULL);
    memset(&lpg, 0, sizeof(lpg));
    ph = host_disk_popup_scene_hash(ph, host_disk_popup_local_geom(h, &lpg) ?
                                         &lpg : NULL);
    memset(&lcig, 0, sizeof(lcig));
    (void)host_column_indicator_local_geom(h, W, &lcig);
    ph = host_column_indicator_scene_hash(ph, &lcig);
  }
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *ae = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    HostModeInfo pmi;
    int pfocused = 0;
    int pml_ok = host_mode_info_for_service_pane_ctx(h, v, p, &pmi, &pfocused);
    int content_rows = host_pane_content_rows(h, p);
    int t;

    if (content_rows < 1)
      content_rows = 1;
    ph = host_visual_hash_i64(ph, pml_ok);
    if (pml_ok) {
      ph = host_visual_hash_str(ph, pmi.surface);
      ph = host_visual_hash_str(ph, pmi.mode_key);
      ph = host_visual_hash_str(ph, pmi.mode_name);
      ph = host_visual_hash_str(ph, pmi.lang);
      ph = host_visual_hash_str(ph, pmi.icon_name);
      ph = host_visual_hash_i64(ph, pmi.icon_kind);
      ph = host_visual_hash_i64(ph, pmi.modified);
      ph = host_visual_hash_i64(ph, pmi.output);
      if (pmi.output) {
        ph = host_visual_hash_i64(ph, pmi.output_running);
        ph = host_visual_hash_i64(ph, pmi.output_has_exit);
        ph = host_visual_hash_i64(ph, pmi.output_exit_code);
        ph = host_visual_hash_i64(ph, pmi.output_error);
        ph = host_visual_hash_str(ph, pmi.output_state);
        ph = host_visual_hash_str(ph, pmi.output_icon);
        ph = host_visual_hash_str(ph, pmi.output_status_text);
        ph = host_visual_hash_str(ph, pmi.output_modeline);
      }
    }
    {
      char bmlabel[256];

      if (ae && host_buffers_modeline_label(h, ae, 0, bmlabel,
                                            sizeof(bmlabel))) {
        ph = host_visual_hash_i64(ph, 1);
        ph = host_visual_hash_str(ph, bmlabel);
        ph = host_visual_hash_str(ph, h->buflist.filter);
        ph = host_visual_hash_i64(ph, h->buflist.filter_edit);
        ph = host_visual_hash_i64(ph, h->buflist.prompt_mode);
        ph = host_visual_hash_i64(ph, h->buflist.selection);
        ph = host_visual_hash_i64(ph, h->buflist.scroll);
      }
      else
        ph = host_visual_hash_i64(ph, 0);
    }
    ph = host_visual_hash_i64(ph, pfocused);
    ph = host_visual_hash_i64(ph, host_pane_modeline_rows(h, p));
    ph = host_visual_hash_i64(ph, host_pane_meta_content_rows(h, p));
    ph = host_visual_hash_str(ph, p->id);
    ph = host_visual_hash_i64(ph, p->x);
    ph = host_visual_hash_i64(ph, p->y);
    ph = host_visual_hash_i64(ph, p->cols);
    ph = host_visual_hash_i64(ph, p->rows);
    ph = host_visual_hash_i64(ph, p->first_line);
    ph = host_visual_hash_i64(ph, p->scroll_x);
    ph = host_visual_hash_i64(ph, p->scroll_y);
    ph = host_visual_hash_i64(ph, p->viewport_cols);
    ph = host_visual_hash_i64(ph, p->viewport_rows);
    ph = host_visual_hash_str(ph, p->view);
    ph = host_ruler_pane_hash(ph, h, ae, p);
    {
      HostColumnIndicatorGeom pcig;

      memset(&pcig, 0, sizeof(pcig));
      (void)host_column_indicator_service_pane_geom(h, v, p, W, &pcig);
      ph = host_column_indicator_scene_hash(ph, &pcig);
    }
    if (!ae)
      continue;
    ph = host_visual_hash_str(ph, ae->id);
    ph = host_visual_hash_str(ph, ae->kind);
    ph = host_visual_hash_str(ph, ae->surface);
    ph = host_visual_hash_str(ph, ae->title);
    ph = host_visual_hash_str(ph, ae->buffer_name);
    ph = host_visual_hash_str(ph, ae->current_dir);
    ph = host_visual_hash_str(ph, ae->agent);
    ph = host_visual_hash_str(ph, ae->container_ref);
    ph = host_visual_hash_str(ph, ae->model);
    ph = host_visual_hash_str(ph, ae->variant);
    ph = host_visual_hash_i64(ph, ae->last_tokens);
    ph = host_visual_hash_i64(ph, ae->context_limit);
    ph = host_visual_hash_str(ph, ae->status);
    ph = host_visual_hash_i64(ph, ae->prompt_active);
    ph = host_visual_hash_i64(
        ph, host_code_thinking_mode_for_entry(h, ae));
    ph = host_visual_hash_i64(ph, host_code_time_hover_row(h));
    ph = host_visual_hash_str(ph, ae->listing_path);
    ph = host_visual_hash_str(ph, ae->listing_header_icon);
    ph = host_visual_hash_str(ph, ae->listing_header_path);
    for (t = 0; t < ae->n_listing_header_segments; t++) {
      ph = host_visual_hash_str(ph,
          ae->listing_header_segments[t].label);
      ph = host_visual_hash_str(ph,
          ae->listing_header_segments[t].path);
      ph = host_visual_hash_str(ph,
          ae->listing_header_segments[t].kind);
    }
    if (ae->has_processes)
      ph = host_visual_hash_i64(ph,
                                (long long)host_processes_visual_sig(ae));
    ph = host_visual_hash_i64(ph, ae->editable);
    ph = host_visual_hash_i64(ph, ae->modified);
    ph = host_visual_hash_i64(ph, ae->modified_on_disk);
    if (host_entry_is_output(ae)) {
      HostOutputFooterGeom ofg;
      int ofg_ok;
      int rr_x0, rr_y0, rr_x1, rr_y1;
      int rr_s = h->scale > 0 ? h->scale : 1;

      ph = host_visual_hash_str(ph, ae->output_kind);
      ph = host_visual_hash_str(ph, ae->output_cwd);
      ph = host_visual_hash_str(ph, ae->output_status);
      ph = host_visual_hash_str(ph, ae->output_error);
      ph = host_visual_hash_i64(ph, ae->output_has_exit_code);
      ph = host_visual_hash_i64(ph, ae->output_exit_code);
      ph = host_visual_hash_i64(ph, ae->output_running);
      ph = host_visual_hash_i64(ph, ae->output_restored);
      rr_x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      rr_x1 = h->margin_px +
              (int)llround((double)(p->x + p->cols) * h->cell_w);
      rr_y0 = h->content_top + p->y * h->line_h;
      rr_y1 = h->content_top + (p->y + p->rows) * h->line_h;
      if (rr_x0 < 0)
        rr_x0 = 0;
      if (rr_x1 > h->width * rr_s)
        rr_x1 = h->width * rr_s;
      if (rr_y0 < h->content_top)
        rr_y0 = h->content_top;
      if (rr_y1 > h->status_top)
        rr_y1 = h->status_top;
      memset(&ofg, 0, sizeof(ofg));
      ofg_ok = rr_x1 > rr_x0 && rr_y1 > rr_y0 &&
               host_output_footer_pane_geom(h, v, p, rr_x0, rr_y0, rr_x1,
                                            rr_y1, &ofg);
      ph = host_visual_hash_i64(ph, ofg_ok);
      if (ofg_ok) {
        ph = host_visual_hash_i64(ph, ofg.y0);
        ph = host_visual_hash_i64(ph, ofg.y1);
        ph = host_visual_hash_i64(ph, ofg.busy_bg);
        ph = host_visual_hash_str(ph, ofg.state);
        ph = host_visual_hash_str(ph, ofg.icon);
        ph = host_visual_hash_str(ph, ofg.status_text);
        ph = host_visual_hash_str(ph, ofg.modeline_text);
        ph = host_visual_hash_str(ph, ofg.cwd_full);
        ph = host_visual_hash_str(ph, ofg.cwd_fit);
        ph = host_visual_hash_i64(ph, ofg.cwd_x);
        ph = host_visual_hash_i64(ph, ofg.cwd_w);
        ph = host_visual_hash_i64(ph, ofg.cwd_cols);
      }
    }
    {
      HostDiskPopupGeom pg;

      memset(&pg, 0, sizeof(pg));
      ph = host_disk_popup_scene_hash(
          ph, host_disk_popup_pane_geom(h, v, p, &pg) ? &pg : NULL);
    }
    ph = host_visual_hash_i64(ph, ae->point_line);
    ph = host_visual_hash_i64(ph, ae->point_col);
    ph = host_visual_hash_i64(ph, ae->has_point_offset);
    ph = host_visual_hash_i64(ph, ae->point_offset);
    ph = host_visual_hash_i64(ph, ae->listing_cursor);
    ph = host_visual_hash_i64(ph, ae->listing_entries);
    ph = host_visual_hash_i64(ph, ae->listing_entries_start);
    ph = host_visual_hash_i64(ph, ae->n_listing_entry_items);
    ph = host_visual_hash_i64(ph, ae->listing_revision);
    ph = host_visual_hash_str(ph, ae->listing_selection_path);
    ph = host_visual_hash_i64(ph, ae->listing_selection_row);
    ph = host_visual_hash_str(ph, ae->listing_selection_kind);
    ph = host_visual_hash_str(ph, ae->row_cursor_kind);
    ph = host_visual_hash_i64(ph, ae->row_cursor_row);
    ph = host_visual_hash_str(ph, ae->row_cursor_row_id);
    ph = host_visual_hash_i64(ph, ae->row_cursor_col);
    ph = host_visual_hash_i64(ph, ae->row_cursor_line);
    ph = host_visual_hash_str(ph, ae->selection_kind);
    ph = host_visual_hash_i64(ph, ae->selection_row);
    ph = host_visual_hash_str(ph, ae->selection_row_id);
    ph = host_visual_hash_i64(ph, ae->n_rows);
    ph = host_visual_hash_i64(ph, ae->n_listing_marks);
    for (t = 0; t < ae->n_listing_marks; t++)
      ph = host_visual_hash_str(ph, ae->listing_marks
          ? ae->listing_marks[t] : NULL);
    ph = host_visual_hash_i64(ph, ae->has_window);
    ph = host_visual_hash_i64(ph, ae->window_start_line);
    ph = host_visual_hash_i64(ph, ae->n_lines);
    ph = host_visual_hash_i64(ph, service_entry_line_count(ae));
    ph = host_visual_hash_i64(ph, service_entry_content_revision(ae));
    ph = host_visual_hash_i64(ph, ae->listing_show_hidden);
    ph = host_visual_hash_i64(ph, ae->listing_show_backups);
    ph = host_visual_hash_i64(ph, ae->has_markdown ? ae->markdown.revision : -1);
    ph = host_visual_hash_i64(ph, ae->has_markdown ? ae->markdown.n_links : 0);
    if (ae->has_markdown && h->host_markdown_view[0] &&
        ae->id && strcmp(h->host_markdown_view, ae->id) == 0)
      ph = host_visual_hash_i64(ph, (long long)h->host_markdown_link);
    ph = host_visual_hash_i64(ph, ae->listing_hidden_entries);
    ph = host_visual_hash_i64(ph, ae->listing_backup_entries);
    for (r = 0; r < content_rows; r++) {
      int li = p->first_line + r;
      const char *line = host_entry_line_for_render((Host *)h, ae, li);
      int is_dir = ae->surface && strcmp(ae->surface, "dir") == 0;
      int is_code = ae->kind && strcmp(ae->kind, "external-stream") == 0;

      ph = host_visual_hash_str(ph, line);
      if (is_code) {
        const ServiceRow *sr = service_entry_row_at(ae, li);
        int si;

        ph = host_visual_hash_str(ph, host_code_line_kind(ae, li));
        ph = host_visual_hash_str(ph, sr ? sr->code_lang : NULL);
        ph = host_visual_hash_str(ph, sr ? sr->code_label : NULL);
        ph = host_visual_hash_i64(ph, sr ? sr->code_block : 0);
        ph = host_visual_hash_i64(ph, sr ? sr->block_cols : 0);
        ph = host_visual_hash_i64(ph, sr ? sr->code_pad_cols : 0);
        ph = host_visual_hash_i64(ph, sr ? sr->n_spans : 0);
        if (sr) {
          for (si = 0; si < sr->n_spans; si++) {
            ph = host_visual_hash_i64(ph, sr->spans[si].start);
            ph = host_visual_hash_i64(ph, sr->spans[si].end);
            ph = host_visual_hash_str(ph, sr->spans[si].style);
          }
          ph = host_visual_hash_i64(ph, sr->n_links);
          for (si = 0; si < sr->n_links; si++) {
            ph = host_visual_hash_i64(ph, sr->links[si].start);
            ph = host_visual_hash_i64(ph, sr->links[si].end);
            ph = host_visual_hash_str(ph, sr->links[si].href);
          }
        }
      }
      if (host_entry_is_compare(ae))
        ph = host_visual_hash_i64(ph, host_compare_cursor_for((Host *)h, ae));
      if (is_dir) {
        const ServiceRow *dr = service_entry_row_at(ae, li);
        const ServiceListingEntry *le = host_dir_find_entry(ae, dr);

        ph = host_visual_hash_i64(ph, dr ? dr->row : -1);
        ph = host_visual_hash_str(ph, dr ? dr->kind : NULL);
        ph = host_visual_hash_str(ph, dr ? dr->text : NULL);
        if (le) {
          ph = host_visual_hash_str(ph, le->name);
          ph = host_visual_hash_str(ph, le->path);
          ph = host_visual_hash_str(ph, le->user);
          ph = host_visual_hash_str(ph, le->group);
          ph = host_visual_hash_str(ph, le->link_target);
          ph = host_visual_hash_i64(ph, le->size);
          ph = host_visual_hash_i64(ph, le->mtime);
          ph = host_visual_hash_i64(ph, le->mode);
          ph = host_visual_hash_i64(ph, le->uid);
          ph = host_visual_hash_i64(ph, le->gid);
          ph = host_visual_hash_i64(ph, le->link_broken);
        }
      }
      if (host_entry_is_text_editable(ae) && line) {
        int sel0 = 0;
        int sel1 = 0;

        if (host_service_selection_line((Host *)h, ae, v, li, line,
                                        strlen(line), &sel0, &sel1)) {
          ph = host_visual_hash_i64(ph, sel0);
          ph = host_visual_hash_i64(ph, sel1);
        }
        else
          ph = host_visual_hash_i64(ph, -1);
      }
    }
  }
  ph = host_context_menu_scene_hash(ph, h);
  {
    uint64_t prh = host_prompt_scene_hash(h);

    if (prh)
      ph = host_visual_hash_i64(ph, (long long)prh);
  }
  return ph ? ph : 1;
}


static void host_disk_popup_key(const Host *h, const HostDiskPopupGeom *g,
                                char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h || !g || !g->visible)
    return;
  snprintf(out, cap,
           "%s|%s|%d|%s|%d|%d|%d,%d,%d,%d|%d,%d,%d,%d|%d,%d,%d,%d|%d,%d,%d,%d",
           g->pane, g->view, g->kind, host_theme_name(h),
           h->scale > 0 ? h->scale : 1, g->focused, g->box_x0, g->box_y0,
           g->box_x1 - g->box_x0, g->box_y1 - g->box_y0, g->rows, g->text_x,
           g->text_w, g->text_h, g->btn_x0[0], g->btn_y0[0],
           g->btn_x1[0] - g->btn_x0[0], g->btn_y1[0] - g->btn_y0[0],
           g->btn_x0[1], g->btn_y0[1], g->btn_x1[1] - g->btn_x0[1],
           g->btn_y1[1] - g->btn_y0[1]);
}

static void host_disk_popup_log_event(const Host *h, const char *event,
                                      const HostDiskPopupGeom *g,
                                      const char *pane, const char *view,
                                      int kind, const char *buffer,
                                      int focused, const char *reason) {
  char buf[512];
  char pb[128];
  char vb[160];
  char kb[16];

  if (!h || !event || !event[0])
    return;
  log_escape_text_limit(pane ? pane : "", pb, sizeof(pb), 80);
  log_escape_text_limit(view ? view : "", vb, sizeof(vb), 120);
  log_escape_text_limit(buffer ? buffer : "", buf, sizeof(buf), 180);
  snprintf(kb, sizeof(kb), "%s", kind == 1 ? "markdown" : "editable");
  printf("info host_disk_popup event=%s pane=%s view=%s kind=%s buffer=\"%s\" "
         "theme=%s scale=%d focused=%d",
         event, pb[0] ? pb : "-", vb[0] ? vb : "-", kb, buf,
         host_theme_name(h), h->scale > 0 ? h->scale : 1, focused);
  if (g && g->visible) {
    int i;

    printf(" x=%d y=%d w=%d h=%d content_y=%d content_h=%d rows=%d "
           "accent=%d border=%d text=\"%s\" text_x=%d text_y=%d "
           "text_w=%d text_h=%d buttons=%d",
           g->box_x0, g->box_y0, g->box_x1 - g->box_x0,
           g->box_y1 - g->box_y0, g->content_y0,
           g->content_y1 - g->content_y0, g->rows,
           g->accent_x1 - g->accent_x0, g->border_y1 - g->border_y0,
           HOST_DISK_POPUP_TEXT, g->text_x, g->text_y, g->text_w, g->text_h,
           g->btn_count);
    for (i = 0; i < g->btn_count && i < 2; i++)
      printf(" btn%d=%s label%d=\"%s\" btn%d_x=%d btn%d_y=%d btn%d_w=%d "
             "btn%d_h=%d",
             i, g->btn_state[i], i, g->btn_label[i], i, g->btn_x0[i], i,
             g->btn_y0[i], i, g->btn_x1[i] - g->btn_x0[i], i,
             g->btn_y1[i] - g->btn_y0[i]);
  }
  if (reason)
    printf(" reason=%s", reason);
  printf(" source=render\n");
}

void host_disk_popup_log_sync(Host *h) {
  const ServiceView *v;
  HostDiskPopupGeom cur[HOST_DISK_POPUP_MAX_PANES];
  int cur_n = 0;
  int i;
  int j;

  if (!h)
    return;
  v = h->svc ? service_client_view(h->svc) : NULL;
  memset(cur, 0, sizeof(cur));
  if (h->svc) {
    if (v && v->n_panes > 0) {
      for (i = 0; i < v->n_panes && cur_n < HOST_DISK_POPUP_MAX_PANES; i++) {
        HostDiskPopupGeom pg;

        memset(&pg, 0, sizeof(pg));
        if (host_disk_popup_pane_geom(h, v, &v->panes[i], &pg))
          cur[cur_n++] = pg;
      }
    }
    else if (v && cur_n < HOST_DISK_POPUP_MAX_PANES) {
      HostDiskPopupGeom pg;

      memset(&pg, 0, sizeof(pg));
      if (host_disk_popup_local_geom(h, &pg))
        cur[cur_n++] = pg;
    }
  }
  for (i = 0; i < HOST_DISK_POPUP_MAX_PANES; i++) {
    HostDiskPopupTracker *t = &h->disk_popups[i];

    if (!t->used)
      continue;
    for (j = 0; j < cur_n; j++) {
      if (strcmp(t->pane, cur[j].pane) == 0 &&
          strcmp(t->view, cur[j].view) == 0)
        break;
    }
    if (j < cur_n) {
      char key[HOST_DISK_POPUP_KEY_CAP];

      host_disk_popup_key(h, &cur[j], key, sizeof(key));
      if (strcmp(key, t->key) != 0) {
        snprintf(t->key, sizeof(t->key), "%s", key);
        snprintf(t->buffer, sizeof(t->buffer), "%s", cur[j].buffer);
        host_disk_popup_log_event(h, "update", &cur[j], t->pane, t->view,
                                  t->kind, t->buffer, cur[j].focused, NULL);
      }
      continue;
    }
    {
      const ServiceViewEntry *e = NULL;
      const char *reason = "cleared";

      if (!h->svc || !v)
        reason = "detach";
      else if (t->view[0])
        e = service_view_find_entry(v, t->view);
      if (!h->svc || !v)
        reason = "detach";
      else if (!e)
        reason = "closed";
      else if (!e->modified_on_disk)
        reason = "cleared";
      else
        reason = "hidden";
      host_disk_popup_log_event(h, "hide", NULL, t->pane, t->view, t->kind,
                                t->buffer, 0, reason);
      t->used = 0;
    }
  }
  for (j = 0; j < cur_n; j++) {
    char key[HOST_DISK_POPUP_KEY_CAP];

    for (i = 0; i < HOST_DISK_POPUP_MAX_PANES; i++) {
      if (h->disk_popups[i].used &&
          strcmp(h->disk_popups[i].pane, cur[j].pane) == 0 &&
          strcmp(h->disk_popups[i].view, cur[j].view) == 0)
        break;
    }
    if (i < HOST_DISK_POPUP_MAX_PANES)
      continue;
    for (i = 0; i < HOST_DISK_POPUP_MAX_PANES; i++) {
      if (!h->disk_popups[i].used)
        break;
    }
    if (i >= HOST_DISK_POPUP_MAX_PANES)
      continue;
    host_disk_popup_key(h, &cur[j], key, sizeof(key));
    h->disk_popups[i].used = 1;
    snprintf(h->disk_popups[i].pane, sizeof(h->disk_popups[i].pane), "%s",
             cur[j].pane);
    snprintf(h->disk_popups[i].view, sizeof(h->disk_popups[i].view), "%s",
             cur[j].view);
    h->disk_popups[i].kind = cur[j].kind;
    snprintf(h->disk_popups[i].buffer, sizeof(h->disk_popups[i].buffer),
             "%s", cur[j].buffer);
    snprintf(h->disk_popups[i].key, sizeof(h->disk_popups[i].key), "%s", key);
    host_disk_popup_log_event(h, "show", &cur[j], cur[j].pane, cur[j].view,
                              cur[j].kind, cur[j].buffer, cur[j].focused,
                              NULL);
  }
}



/* ---------- todo 160: native Bred-style context menu draw ---------- */
static uint64_t host_scene_mix(uint64_t h, uint64_t v);

static void host_context_draw_icon(Host *h, ShmBuffer *b, int kind, int x0,
                                   int y0, int x1, int y1, HostColor color,
                                   int clip_x0, int clip_y0, int clip_x1,
                                   int clip_y1) {
  int w = x1 - x0;
  int hh = y1 - y0;
  int size;
  int t;
  int cx;
  int cy;
  int k;

  if (w <= 2 || hh <= 2)
    return;
  size = w < hh ? w : hh;
  if (size > 20 * (h->scale > 0 ? h->scale : 1))
    size = 20 * (h->scale > 0 ? h->scale : 1);
  if (size < 6)
    size = 6;
  t = h->scale > 0 ? h->scale : 1;
  if (t < 1)
    t = 1;
  cx = x0 + w / 2;
  cy = y0 + hh / 2;
  for (k = 0; k < size / 2; k++) {
    int half = (size / 2) - k;
    int yy;
    int xx;

    if (kind == HOST_CONTEXT_ITEM_ICON_PARENT)
      yy = cy - size / 4 + k;
    else
      yy = cy - size / 4 + k;
    xx = cx - half / 2;
    host_icon_fill(b, xx + (kind == HOST_CONTEXT_ITEM_ICON_PARENT ? k : 0),
                   yy, xx + (kind == HOST_CONTEXT_ITEM_ICON_PARENT ? k : 0) + t,
                   yy + t, color, clip_x0, clip_y0, clip_x1, clip_y1);
    xx = cx + half / 2;
    host_icon_fill(b, xx - (kind == HOST_CONTEXT_ITEM_ICON_PARENT ? k : 0) - t,
                   yy, xx - (kind == HOST_CONTEXT_ITEM_ICON_PARENT ? k : 0),
                   yy + t, color, clip_x0, clip_y0, clip_x1, clip_y1);
  }
  if (kind == HOST_CONTEXT_ITEM_ICON_BURY) {
    int by = cy + size / 4;

    host_icon_fill(b, cx - t * 2, by, cx + t * 2, by + t, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
  }
  else {
    int by = cy + size / 10;

    host_icon_fill(b, cx - t * 2, by, cx + t * 2, by + t, color, clip_x0,
                   clip_y0, clip_x1, clip_y1);
  }
}

void host_context_menu_draw(Host *h, ShmBuffer *b) {
  HostContextMenu *m;
  const HostPalette *pal;
  int s;
  int i;
  int content_x0;
  int content_x1;
  int row_h;
  int ascent;
  int cell;
  char rkey[512];

  if (!h || !b || !h->context_menu.active)
    return;
  host_context_menu_validate(h);
  if (!h->context_menu.active)
    return;
  if (!host_context_menu_layout(h))
    return;
  m = &h->context_menu;
  pal = host_palette(h);
  if (!pal)
    return;
  s = h->scale > 0 ? h->scale : 1;
  row_h = m->row_h > 0 ? m->row_h : 1;
  ascent = h->ascent_px > 0 ? h->ascent_px : row_h * 3 / 4;
  cell = (int)llround(h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s);
  if (cell < 1)
    cell = 1;
  content_x0 = m->x0 + m->border;
  content_x1 = m->x1 - m->border;
  /* Bred 2px 2px 5px elevation shadow (bounded, clipped to window). */
  if (m->x1 > m->x0 && m->y1 > m->y0)
    buf_fill_color(b, m->x0 + 2 * s, m->y0 + 2 * s, m->x1 + 2 * s,
                   m->y1 + 2 * s, pal->pane_divider);
  buf_fill_color(b, m->x0, m->y0, m->x1, m->y1, pal->overlay_bg);
  if (m->border > 0) {
    buf_fill_color(b, m->x0, m->y0, m->x1, m->y0 + m->border,
                   pal->overlay_border);
    buf_fill_color(b, m->x0, m->y1 - m->border, m->x1, m->y1,
                   pal->overlay_border);
    buf_fill_color(b, m->x0, m->y0, m->x0 + m->border, m->y1,
                   pal->overlay_border);
    buf_fill_color(b, m->x1 - m->border, m->y0, m->x1, m->y1,
                   pal->overlay_border);
  }
  for (i = 0; i < m->n_items; i++) {
    HostContextMenuItem *it = &m->items[i];
    int iy0;
    int iy1;
    int highlight;
    HostColor fg;

    if (!it->visible)
      continue;
    iy0 = it->y0 < m->content_y0 ? m->content_y0 : it->y0;
    iy1 = it->y1 > m->content_y1 ? m->content_y1 : it->y1;
    if (iy1 <= iy0)
      continue;
    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR) {
      int ly = it->y0 + (it->y1 - it->y0) / 2;

      if (ly < iy0)
        ly = iy0;
      if (ly + s > iy1)
        ly = iy1 - s;
      if (ly >= iy0)
        buf_fill_color(b, content_x0 + m->pad_left / 2, ly,
                       content_x1 - m->pad_left / 2, ly + s,
                       pal->background);
      continue;
    }
    highlight = (m->hover >= 0 && i == m->hover) ||
                (m->hover < 0 && m->selected == i);
    if (highlight && it->enabled)
      buf_fill_color(b, it->x0, iy0, it->x1, iy1, pal->overlay_selected_bg);
    if (it->kind == HOST_CONTEXT_ITEM_ICON_PARENT ||
        it->kind == HOST_CONTEXT_ITEM_ICON_BURY) {
      fg = it->enabled ? (highlight ? pal->text_emph : pal->text_primary)
                       : pal->text_dim;

      if (it->kind == HOST_CONTEXT_ITEM_ICON_BURY && it->x0 > content_x0 + 2 * s)
        buf_fill_color(b, it->x0 - s, iy0, it->x0, iy1, pal->overlay_border);
      host_context_draw_icon(h, b, it->kind, it->x0, iy0, it->x1, iy1, fg,
                             content_x0, m->content_y0, content_x1,
                             m->content_y1);
    }
    else {
      int name_cols = display_width_segment(it->name, strlen(it->name), NULL);
      int key_cols = it->key[0]
                         ? display_width_segment(it->key, strlen(it->key), NULL)
                         : 0;
      int tx = content_x0 + m->pad_left;
      int key_x = content_x1 - m->pad_right - key_cols * cell;
      int name_x1 = key_cols > 0 ? key_x - m->gap : content_x1 - m->pad_right;
      double baseline = (double)it->y0 + ((double)row_h + (double)ascent) / 2.0;
      int clip_y0 = iy0;
      int clip_y1 = iy1;

      (void)name_cols;
      fg = it->enabled ? (highlight ? pal->text_emph : pal->text_primary)
                       : pal->text_dim;
      if (name_x1 <= tx)
        name_x1 = content_x1 - m->pad_right;
      if (name_x1 > tx && it->name[0])
        draw_text_run(h, b, it->name, strlen(it->name), (double)tx, baseline,
                      tx, clip_y0, name_x1, clip_y1, fg, 0);
      if (it->key[0] && key_x >= content_x0 + m->pad_left) {
        HostColor kfg = it->enabled ? pal->text_dim : pal->text_dim;

        draw_text_run(h, b, it->key, strlen(it->key), (double)key_x,
                      baseline, key_x, clip_y0, content_x1 - m->pad_right,
                      clip_y1, kfg, 0);
      }
    }
  }
  snprintf(rkey, sizeof(rkey),
           "%s|%d|%d,%d,%d,%d|%d|%d|%d|%d|%d|%d|%d|%d",
           host_theme_name(h), s, m->x0, m->y0, m->x1 - m->x0,
           m->y1 - m->y0, m->n_items, m->selected, m->hover, m->scroll_px,
           m->max_scroll, m->content_h, m->view_h, b->clip_active ? 1 : 0);
  if (strcmp(rkey, m->render_key) != 0) {
    snprintf(m->render_key, sizeof(m->render_key), "%s", rkey);
    printf("info host_context_menu event=render theme=%s scale=%d x=%d y=%d "
           "w=%d h=%d rows=%d visible_rows=%d items=%d selected=%d hover=%d "
           "scroll=%d max_scroll=%d clip=%s bg_rgb=%d,%d,%d border_rgb=%d,%d,%d "
           "selected_rgb=%d,%d,%d source=render\n",
           host_theme_name(h), s, m->x0, m->y0, m->x1 - m->x0,
           m->y1 - m->y0, m->n_items, m->view_h / row_h, m->n_items,
           m->selected, m->hover, m->scroll_px, m->max_scroll,
           b->clip_active ? "partial" : "full", pal->overlay_bg.r,
           pal->overlay_bg.g, pal->overlay_bg.b, pal->overlay_border.r,
           pal->overlay_border.g, pal->overlay_border.b,
           pal->overlay_selected_bg.r, pal->overlay_selected_bg.g,
           pal->overlay_selected_bg.b);
  }
}

static void host_context_menu_mix_rows(const Host *h, uint64_t *out, int n) {
  const HostContextMenu *m;
  int row_h;
  int g0;
  int g1;
  int g;
  uint64_t mh;

  if (!h || !out || !h->context_menu.active)
    return;
  m = &h->context_menu;
  row_h = h->line_h > 0 ? h->line_h : 1;
  mh = host_context_menu_scene_hash(1469598103934665603ULL, h);
  g0 = m->y0 / row_h;
  {
    int s = h->scale > 0 ? h->scale : 1;
    int shadow_end = m->y1 + 2 * s;

    g1 = (shadow_end + row_h - 1) / row_h;
  }
  if (g0 < 0)
    g0 = 0;
  if (g1 > n)
    g1 = n;
  for (g = g0; g < g1; g++)
    out[g] = host_scene_mix(out[g], mh);
}


static void host_log_modified_indicators(Host *h) {
  if (!h)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    int i;

    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];
      const ServiceViewEntry *ae = p->view
          ? service_view_find_entry(v, p->view) : NULL;
      int editable = host_entry_is_editable(ae);
      int modified = editable && ae && ae->modified;
      int focused = p->id && v->active_pane &&
                    strcmp(p->id, v->active_pane) == 0;
      char namebuf[256];

      log_escape_text(ae && ae->buffer_name ? ae->buffer_name
                                            : (ae && ae->title
                                                   ? ae->title : ""),
                      namebuf, sizeof(namebuf));
      printf("info host_modified_indicator surface=service pane=%s view=%s "
             "buffer=\"%s\" editable=%d modified=%d indicator=%s "
             "status_icon=0 focused=%d\n",
             p->id ? p->id : "", ae && ae->id ? ae->id : "", namebuf,
             editable, modified, modified ? "save" : "blank", focused);
      if (ae && ae->modified_on_disk)
        printf("info host_disk_indicator surface=service pane=%s view=%s "
               "buffer=\"%s\" focused=%d modified_on_disk=1 "
               "indicator=disk\n",
               p->id ? p->id : "", ae->id ? ae->id : "", namebuf, focused);
    }
    if (v->n_panes == 0 && v->has_buffer) {
      char namebuf[256];
      int modified = v->modified ? 1 : 0;

      log_escape_text(v->buffer_name ? v->buffer_name : "", namebuf,
                      sizeof(namebuf));
      printf("info host_modified_indicator surface=service pane= view= "
             "buffer=\"%s\" editable=1 modified=%d indicator=%s "
             "status_icon=0 focused=1\n",
             namebuf, modified, modified ? "save" : "blank");
    }
  }
  else if (h->core) {
    int have = slice_current_index(h->core) >= 0;
    int modified = have && slice_current_modified(h->core);
    const char *name = have && slice_current_name(h->core)
                           ? slice_current_name(h->core) : "";
    char namebuf[256];

    log_escape_text(name, namebuf, sizeof(namebuf));
    printf("info host_modified_indicator surface=core pane= view= "
           "buffer=\"%s\" editable=%d modified=%d indicator=%s "
           "status_icon=0 focused=1\n",
           namebuf, have, modified, modified ? "save" : "blank");
  }
}


static uint64_t host_scene_mix(uint64_t h, uint64_t v) {
  return host_visual_hash_bytes(h, &v, sizeof(v));
}


static uint64_t host_scene_head_hash(Host *h, int w, int hgt) {
  const ServiceView *v;
  uint64_t ph = 1469598103934665603ULL;
  int row_h;
  int i;

  if (!h || !h->svc || !host_partial_redraw_allowed(h))
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  row_h = h->line_h > 0 ? h->line_h : 1;
  if (h->content_top != row_h)
    return 0;
  ph = host_visual_hash_i64(ph, w);
  ph = host_visual_hash_i64(ph, hgt);
  ph = host_visual_hash_i64(ph, row_h);
  ph = host_visual_hash_i64(ph, h->content_top);
  ph = host_visual_hash_i64(ph, h->status_top);
  ph = host_visual_hash_i64(ph, h->margin_px);
  ph = host_visual_hash_i64(ph, h->scale);
  ph = host_visual_hash_i64(ph, h->opt.size_px);
  ph = host_visual_hash_i64(ph, host_theme_cache_key(h));
  ph = host_visual_hash_i64(ph, h->vis_cols);
  ph = host_visual_hash_i64(ph, h->vis_rows);
  ph = host_visual_hash_i64(ph, h->width);
  ph = host_visual_hash_i64(ph, h->height);
  ph = host_assist_geometry_hash(ph, h);
  /* Ruler guide state/geometry is row content (hashed per row in
   * host_scene_build_rows), not structural head state: option/toggle or
   * editable-view switches must stay eligible for partial row redraws. */
  /* Pointer position is tracked per-row (hover/modeline/tooltip/context-menu
   * row effects); keeping it out of the structural head lets a view update
   * after mouse movement stay row-partial instead of forcing a full redraw. */
  ph = host_visual_hash_i64(ph, h->sb_drag_axis);
  ph = host_visual_hash_i64(ph, h->sb_drag_target);
  ph = host_visual_hash_str(ph, h->sb_drag_pane);
  ph = host_visual_hash_i64(ph, h->sel_drag_active);
  ph = host_visual_hash_i64(ph, h->visual_sel.active);
  ph = host_visual_hash_i64(ph, h->visual_sel.dragging);
  ph = host_visual_hash_i64(ph, h->visual_sel.has_anchor);
  ph = host_visual_hash_i64(ph, h->visual_sel.anchor_x);
  ph = host_visual_hash_i64(ph, h->visual_sel.anchor_y);
  ph = host_visual_hash_i64(ph, h->visual_sel.point_x);
  ph = host_visual_hash_i64(ph, h->visual_sel.point_y);
  ph = host_visual_hash_i64(ph, h->pdrag_active);
  ph = host_visual_hash_i64(ph, v->n_panes);
  ph = host_visual_hash_i64(ph, v->n_splits);
  for (i = 0; i < v->n_splits; i++) {
    const ServiceSplit *sp = &v->splits[i];

    ph = host_visual_hash_i64(ph, sp->divider);
    ph = host_visual_hash_i64(ph, (long long)(sp->ratio * 1000000.0));
  }
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    ph = host_visual_hash_i64(ph, p->x);
    ph = host_visual_hash_i64(ph, p->y);
    ph = host_visual_hash_i64(ph, p->cols);
    ph = host_visual_hash_i64(ph, p->rows);
  }
  return ph ? ph : 1;
}


static uint64_t host_scene_hash_geom(uint64_t ph,
                                     const HostScrollbarGeom *g) {
  ph = host_visual_hash_i64(ph, g->present);
  ph = host_visual_hash_i64(ph, g->is_h);
  ph = host_visual_hash_i64(ph, g->x0);
  ph = host_visual_hash_i64(ph, g->x1);
  ph = host_visual_hash_i64(ph, g->y0);
  ph = host_visual_hash_i64(ph, g->y1);
  ph = host_visual_hash_i64(ph, g->btn);
  ph = host_visual_hash_i64(ph, g->track_x0);
  ph = host_visual_hash_i64(ph, g->track_x1);
  ph = host_visual_hash_i64(ph, g->track_y0);
  ph = host_visual_hash_i64(ph, g->track_y1);
  ph = host_visual_hash_i64(ph, g->track_len);
  ph = host_visual_hash_i64(ph, g->total);
  ph = host_visual_hash_i64(ph, g->visible);
  ph = host_visual_hash_i64(ph, g->max_scroll);
  ph = host_visual_hash_i64(ph, g->pos);
  ph = host_visual_hash_i64(ph, g->thumb_pos);
  ph = host_visual_hash_i64(ph, g->thumb_len);
  return ph;
}


/* Build per-grid-row visual keys used for dirty-row diffing. Rows align to
 * line_h (content_top == line_h); the top status/control bar is row 0. */
static void host_scene_build_rows(Host *h, int w, int hgt, uint64_t *out,
                                  int n) {
  const ServiceView *v;
  int row_h = h->line_h > 0 ? h->line_h : 1;
  int i;
  uint64_t base = 1469598103934665603ULL;
  char status[1200];

  base = host_visual_hash_i64(base, host_theme_cache_key(h));
  base = host_visual_hash_i64(base, w);
  base = host_visual_hash_i64(base, hgt);
  for (i = 0; i < n; i++)
    out[i] = base;
  host_build_status(h, status, sizeof(status));
  {
    uint64_t sh = base;

    sh = host_visual_hash_str(sh, status);
    sh = host_visual_hash_i64(sh, h->scale);
    sh = host_visual_hash_i64(sh, h->width);
    sh = host_visual_hash_i64(sh, h->line_h);
    /* Prompt-active status-bar style (prompt_bg/border vs status_bg/divider)
     * changes row 0 even when the panel prompt keeps the same status string. */
    sh = host_visual_hash_i64(sh, host_prompt_focused(h));
    sh = host_visual_hash_i64(
        sh, host_prompt_focused(h) && !host_prompt_is_execute_picker(h));
    sh = host_visual_hash_i64(sh, host_generation_control_visible(h));
    if (host_generation_control_visible(h)) {
      sh = host_visual_hash_str(sh, h->build_generation->ready_id);
      sh = host_visual_hash_i64(
          sh, h->pointer_in &&
              host_generation_control_at(h, h->pointer_x, h->pointer_y));
    }
    sh = host_visual_hash_i64(sh, h->host_topbar_clock_shown);
    if (h->host_topbar_clock_shown) {
      double gx0 = 0.0, gy0 = 0.0, gw = 0.0, gh = 0.0;

      sh = host_visual_hash_str(sh, h->host_topbar_clock_text);
      sh = host_visual_hash_str(sh, h->host_topbar_clock_source);
      if (host_topbar_clock_geom(h, &gx0, &gy0, &gw, &gh)) {
        sh = host_visual_hash_i64(sh, (long long)llround(gx0 * 100.0));
        sh = host_visual_hash_i64(sh, (long long)llround(gy0 * 100.0));
        sh = host_visual_hash_i64(sh, (long long)llround(gw * 100.0));
        sh = host_visual_hash_i64(sh, (long long)llround(gh * 100.0));
      }
    }
    if (n > 0)
      out[0] = sh;
  }
  {
    uint64_t prompt_h = host_prompt_scene_hash(h);

    if (prompt_h) {
      int py0 = 0;
      int py1 = hgt;
      int pbounded = host_prompt_scene_bounds(h, w, hgt, &py0, &py1);

      for (i = 0; i < n; i++) {
        int row_y0 = i * row_h;
        int row_y1 = row_y0 + row_h;

        if (!pbounded || (row_y1 > py0 && row_y0 < py1))
          out[i] = host_scene_mix(out[i], prompt_h);
      }
    }
  }
  if (h->code_new_editing) {
    uint64_t ch = base;
    int mi;

    ch = host_visual_hash_str(ch, h->host_prompt_text);
    ch = host_visual_hash_i64(ch, (long long)h->host_prompt_cursor);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_active);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_focus);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_count);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_cursor);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_scroll);
    ch = host_visual_hash_i64(ch, h->host_prompt_mounts_truncated);
    ch = host_visual_hash_str(ch, h->code_new_agent);
    ch = host_visual_hash_i64(ch, h->code_new_thinking_mode);
    for (mi = 0; mi < h->host_prompt_mounts_count; mi++) {
      ch = host_visual_hash_i64(ch, h->host_prompt_mounts_selected[mi]);
      ch = host_visual_hash_i64(ch, h->host_prompt_mounts_ro[mi]);
      ch = host_visual_hash_str(ch, h->host_prompt_mounts_label[mi]);
    }
    for (i = 0; i < n; i++)
      out[i] = host_scene_mix(out[i], ch);
  }
  if (!h->svc) {
    host_context_menu_mix_rows(h, out, n);
    return;
  }
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0) {
    if (v && h->svc) {
      HostDiskPopupGeom lg;
      uint64_t lh = host_disk_popup_scene_hash(
          base, host_disk_popup_local_geom(h, &lg) ? &lg : NULL);

      for (i = 0; i < n; i++)
        out[i] = host_scene_mix(out[i], lh);
    }
    host_context_menu_mix_rows(h, out, n);
    return;
  }
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *ae;
    int x0, y0, x1, y1;
    int has_tabs;
    int content_rows;
    int content_y0;
    int text_x0;
    int content_cols;
    int gutter_cols = 0;
    int gutter_lines = 0;
    int number_width = 0;
    int gutter_left;
    int gutter_right;
    int editable_gutter = 0;
    int scroll_x = 0;
    int focused;
    int content_cols_text;
    HostScrollbarGeom gv;
    HostScrollbarGeom gh;
    int has_v = 0;
    int has_h = 0;
    int text_x1;
    int pane_total = 0;
    int p_max_x = 0;
    int is_dir = 0;
    int body_y0;
    char dirtext[1024];
    HostOutputFooterGeom out_fg;
    int out_fg_ok = 0;
    uint64_t pbase;
    HostColumnIndicatorGeom cig;
    uint64_t cih;
    HostOccurrenceState occ;
    HostSearchBarState search_bar;
    int search_bar_target = 0;
    int view_search_bar_target = 0;
    int g0;
    int g1;
    int g;
    int s = h->scale > 0 ? h->scale : 1;

    if (p->cols <= 0 || p->rows <= 0)
      continue;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    x1 = h->margin_px + (int)llround((double)(p->x + p->cols) * h->cell_w);
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x0 < 0)
      x0 = 0;
    if (x1 > w)
      x1 = w;
    if (y0 < h->content_top)
      y0 = h->content_top;
    if (y1 > h->status_top)
      y1 = h->status_top;
    if (x1 <= x0 || y1 <= y0)
      continue;
    ae = p->view ? service_view_find_entry(v, p->view) : NULL;
    has_tabs = 0;
    content_rows = host_pane_render_rows(h, p);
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
    else if (h->host_prompt_active &&
             host_prompt_is_yesno(h->host_prompt_kind) &&
             p == host_confirm_pane(h)) {
      int shift = host_confirm_shift_rows(h, p);

      content_y0 += shift * h->line_h;
      content_rows -= shift;
      if (content_rows < 1)
        content_rows = 1;
    }
    else if (host_prompt_inline_goto_line(h) &&
             p == service_active_pane(v)) {
      content_y0 += h->line_h;
      content_rows -= 1;
      if (content_rows < 1)
        content_rows = 1;
    }
    is_dir = ae && ae->surface && strcmp(ae->surface, "dir") == 0;
    body_y0 = content_y0 + (is_dir ? row_h : 0);
    focused = p->id && v->active_pane && strcmp(p->id, v->active_pane) == 0;
    memset(&cig, 0, sizeof(cig));
    (void)host_column_indicator_service_pane_geom(h, v, p, w, &cig);
    cih = host_column_indicator_scene_hash(1469598103934665603ULL, &cig);
    scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
    content_cols = host_pane_content_cols_for(h, p, ae);
    gutter_left = x0 + 4 * s;
    gutter_right = gutter_left;
    if (ae && host_entry_is_text_editable(ae)) {
      editable_gutter = 1;
      gutter_lines = host_entry_line_count_for_gutter(h, ae);
      number_width = host_gutter_number_width(gutter_lines);
      gutter_cols = host_gutter_cols_for_line_count(gutter_lines);
      gutter_right = gutter_left +
          (int)llround((double)gutter_cols * h->cell_w);
      if (gutter_right > x1)
        gutter_right = x1;
      text_x0 = host_gutter_text_x0(h, gutter_left, gutter_cols);
      if (text_x0 > x1)
        text_x0 = x1;
      if (text_x0 <= gutter_right && gutter_right < x1)
        text_x0 = gutter_right;
    }
    else {
      int code_surface = ae && ae->kind &&
                         strcmp(ae->kind, "external-stream") == 0;

      text_x0 = x0 + (code_surface ? HOST_CODE_TEXT_OFFSET_PX : 4) * s;
    }
    memset(&gv, 0, sizeof(gv));
    memset(&gh, 0, sizeof(gh));
    pane_total = ae ? service_entry_line_count(ae) : 0;
    if (ae && host_entry_is_output(ae) &&
        host_pane_output_footer_rows(h, p) > 0)
      pane_total++;
    {
      int sb_y0 = body_y0;
      int sb_visible = content_rows;

      if (ae && host_entry_is_processes(ae)) {
        sb_y0 = host_processes_table_y0(&ae->processes, content_y0,
                                       h->line_h);
        sb_visible = host_processes_table_rows(&ae->processes, content_rows);
      }
      if (pane_total > 0 && sb_y0 < y1)
        has_v = host_sb_v_geom(s, x0, sb_y0, x1, y1, pane_total, sb_visible,
                               p->first_line, 0, 0, &gv);
    }
    text_x1 = host_code_right_padded_text_x1(h, ae, text_x0, x1, has_v);
    if (ae) {
      p_max_x = host_pane_max_scroll_x(h, v, p, ae);
      if (p_max_x > 0 && body_y0 < y1)
        has_h = host_sb_h_geom(s, x0, body_y0, text_x1, y1, p_max_x,
                               content_cols, scroll_x, &gh);
    }
    content_cols_text = content_cols;
    pbase = 1469598103934665603ULL;
    pbase = host_visual_hash_i64(pbase, host_theme_cache_key(h));
    pbase = host_visual_hash_i64(pbase, h->scale);
    pbase = host_visual_hash_i64(pbase, v->n_panes);
    pbase = host_visual_hash_i64(pbase, focused);
    pbase = host_visual_hash_i64(pbase, x0);
    pbase = host_visual_hash_i64(pbase, y0);
    pbase = host_visual_hash_i64(pbase, x1);
    pbase = host_visual_hash_i64(pbase, y1);
    pbase = host_visual_hash_i64(pbase, content_y0);
    pbase = host_visual_hash_i64(pbase, content_rows);
    pbase = host_visual_hash_i64(pbase, host_pane_meta_content_rows(h, p));
    pbase = host_visual_hash_i64(pbase, has_tabs);
    pbase = host_visual_hash_i64(pbase, host_pane_modeline_rows(h, p));
    {
      HostModeInfo pmi;
      int pml_ok = host_mode_info_for_service_pane_ctx(h, v, p, &pmi, NULL);
      HostModelineGeom pml_g;
      int pml_geom = host_pane_modeline_geom(h, v, p, x0, y0, x1, y1,
                                            &pml_g);

      dirtext[0] = '\0';
      if (ae && (host_entry_is_text_editable(ae) ||
                 host_entry_is_code_overview(ae)))
        (void)host_modeline_dir_text(h, ae, dirtext, sizeof(dirtext));

      pbase = host_visual_hash_i64(pbase, pml_ok);
      pbase = host_visual_hash_i64(pbase, pml_geom);
      if (pml_ok) {
        pbase = host_visual_hash_str(pbase, pmi.surface);
        pbase = host_visual_hash_str(pbase, pmi.mode_key);
        pbase = host_visual_hash_str(pbase, pmi.mode_name);
        pbase = host_visual_hash_str(pbase, pmi.lang);
        pbase = host_visual_hash_str(pbase, pmi.icon_name);
        pbase = host_visual_hash_str(pbase, pmi.badge);
        pbase = host_visual_hash_i64(pbase, pmi.icon_kind);
        pbase = host_visual_hash_i64(pbase, pmi.modified);
        pbase = host_visual_hash_i64(pbase, pmi.output);
        if (pmi.output) {
          pbase = host_visual_hash_i64(pbase, pmi.output_running);
          pbase = host_visual_hash_i64(pbase, pmi.output_has_exit);
          pbase = host_visual_hash_i64(pbase, pmi.output_exit_code);
          pbase = host_visual_hash_i64(pbase, pmi.output_error);
          pbase = host_visual_hash_str(pbase, pmi.output_state);
          pbase = host_visual_hash_str(pbase, pmi.output_icon);
          pbase = host_visual_hash_str(pbase, pmi.output_status_text);
          pbase = host_visual_hash_str(pbase, pmi.output_modeline);
        }
      }
      if (pml_geom) {
        pbase = host_visual_hash_i64(pbase, pml_g.row_y0);
        pbase = host_visual_hash_i64(pbase, pml_g.row_y1);
        pbase = host_visual_hash_i64(pbase, pml_g.icon_x);
        pbase = host_visual_hash_i64(pbase, pml_g.icon_y);
        pbase = host_visual_hash_i64(pbase, pml_g.icon_w);
        pbase = host_visual_hash_i64(pbase, pml_g.icon_h);
        pbase = host_visual_hash_i64(pbase, pml_g.save_x);
        pbase = host_visual_hash_i64(pbase, pml_g.save_y);
        pbase = host_visual_hash_i64(pbase, pml_g.save_w);
        pbase = host_visual_hash_i64(pbase, pml_g.save_h);
        pbase = host_visual_hash_i64(pbase, pml_g.clickable);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_x);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_y);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_w);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_h);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_cols);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_seg_count);
        pbase = host_visual_hash_i64(pbase, pml_g.dir_seg_hover);
        pbase = host_visual_hash_i64(pbase, pml_g.code_controls);
        pbase = host_visual_hash_i64(pbase, pml_g.code_hover);
        pbase = host_visual_hash_i64(pbase, pml_g.code_thinking_mode);
        pbase = host_visual_hash_i64(pbase,
                                     host_code_modeline_hit_at(h,
                                         h->pointer_x, h->pointer_y,
                                         NULL, NULL));
        {
          int ds_i;

          for (ds_i = 0; ds_i < pml_g.dir_seg_count &&
                          ds_i < HOST_MODELINE_DIR_MAX_SEGS; ds_i++) {
            pbase = host_visual_hash_i64(pbase,
                                         pml_g.dir_seg_start[ds_i]);
            pbase = host_visual_hash_i64(pbase,
                                         pml_g.dir_seg_width[ds_i]);
            pbase = host_visual_hash_i64(pbase, pml_g.dir_seg_tok[ds_i]);
          }
        }
        pbase = host_visual_hash_i64(pbase, pml_g.close_x);
        pbase = host_visual_hash_i64(pbase, pml_g.close_y);
        pbase = host_visual_hash_i64(pbase, pml_g.close_w);
        pbase = host_visual_hash_i64(pbase, pml_g.close_h);
        pbase = host_visual_hash_i64(pbase, pml_g.close_present);
        pbase = host_visual_hash_i64(pbase, pml_g.busy_x);
        pbase = host_visual_hash_i64(pbase, pml_g.busy_y);
        pbase = host_visual_hash_i64(pbase, pml_g.busy_w);
        pbase = host_visual_hash_i64(pbase, pml_g.busy_h);
        pbase = host_visual_hash_i64(pbase, pml_g.busy_cols);
        pbase = host_visual_hash_i64(pbase,
            host_modeline_close_visible(h, &pml_g, focused));
      }
      pbase = host_visual_hash_str(pbase, dirtext);
    }
    {
      char bmlabel[256];

      if (ae && host_buffers_modeline_label(h, ae, 0, bmlabel,
                                            sizeof(bmlabel))) {
        pbase = host_visual_hash_i64(pbase, 1);
        pbase = host_visual_hash_str(pbase, bmlabel);
        pbase = host_visual_hash_str(pbase, h->buflist.filter);
        pbase = host_visual_hash_i64(pbase, h->buflist.filter_edit);
        pbase = host_visual_hash_i64(pbase, h->buflist.prompt_mode);
        pbase = host_visual_hash_i64(pbase, h->buflist.selection);
        pbase = host_visual_hash_i64(pbase, h->buflist.scroll);
      }
      else
        pbase = host_visual_hash_i64(pbase, 0);
    }
    memset(&out_fg, 0, sizeof(out_fg));
    out_fg_ok = host_output_footer_pane_geom(h, v, p, x0, y0, x1, y1,
                                             &out_fg);
    pbase = host_visual_hash_i64(pbase, out_fg_ok);
    if (out_fg_ok) {
      pbase = host_visual_hash_i64(pbase, out_fg.y0);
      pbase = host_visual_hash_i64(pbase, out_fg.y1);
      pbase = host_visual_hash_i64(pbase, out_fg.x0);
      pbase = host_visual_hash_i64(pbase, out_fg.x1);
      pbase = host_visual_hash_i64(pbase, out_fg.busy_bg);
      pbase = host_visual_hash_i64(pbase, out_fg.icon_x);
      pbase = host_visual_hash_i64(pbase, out_fg.icon_y);
      pbase = host_visual_hash_i64(pbase, out_fg.icon_w);
      pbase = host_visual_hash_i64(pbase, out_fg.icon_h);
      pbase = host_visual_hash_i64(pbase, out_fg.text_x);
      pbase = host_visual_hash_i64(pbase, out_fg.text_w);
      pbase = host_visual_hash_i64(pbase, out_fg.text_cols);
      pbase = host_visual_hash_i64(pbase, out_fg.cwd_x);
      pbase = host_visual_hash_i64(pbase, out_fg.cwd_w);
      pbase = host_visual_hash_i64(pbase, out_fg.cwd_cols);
      pbase = host_visual_hash_str(pbase, out_fg.state);
      pbase = host_visual_hash_str(pbase, out_fg.icon);
      pbase = host_visual_hash_str(pbase, out_fg.status_text);
      pbase = host_visual_hash_str(pbase, out_fg.modeline_text);
      pbase = host_visual_hash_str(pbase, out_fg.cwd_full);
      pbase = host_visual_hash_str(pbase, out_fg.cwd_fit);
    }
    pbase = host_visual_hash_i64(pbase, editable_gutter);
    pbase = host_visual_hash_i64(pbase, gutter_left);
    pbase = host_visual_hash_i64(pbase, gutter_right);
    pbase = host_visual_hash_i64(pbase, gutter_cols);
    pbase = host_visual_hash_i64(pbase, gutter_lines);
    pbase = host_visual_hash_i64(pbase, number_width);
    pbase = host_visual_hash_i64(pbase, text_x0);
    pbase = host_visual_hash_i64(pbase, text_x1);
    pbase = host_visual_hash_i64(pbase, scroll_x);
    pbase = host_visual_hash_i64(pbase, content_cols_text);
    memset(&occ, 0, sizeof(occ));
    memset(&search_bar, 0, sizeof(search_bar));
    (void)host_search_bar_state(h, &search_bar);
    search_bar_target = search_bar.active && p == service_active_pane(v) &&
                     ae && host_entry_is_text_editable(ae) && !is_dir &&
                     !(ae->kind && strcmp(ae->kind, "external-stream") == 0);
    pbase = host_visual_hash_i64(pbase, search_bar_target);
    if (search_bar_target) {
      pbase = host_visual_hash_str(pbase, search_bar.query);
      pbase = host_visual_hash_i64(pbase, search_bar.failed);
      pbase = host_visual_hash_i64(pbase, search_bar.has_match);
      pbase = host_visual_hash_i64(pbase, search_bar.match_start);
      pbase = host_visual_hash_i64(pbase, search_bar.match_end);
      pbase = host_visual_hash_i64(pbase, search_bar.backward);
    }
    /* Non-editable view search (Buffers/Code Overview/Key Bindings/Options/
     * Code) draws its bar on the active pane modeline and highlights matched
     * rows, so its active/query/failed/current-match state must dirty that
     * pane's rows even when selection/scroll/content did not otherwise change
     * (for example C-g cancelling a failed search on the same origin row). */
    view_search_bar_target = h->view_search.active &&
                             host_view_search_target_valid(h) &&
                             p == service_active_pane(v);
    pbase = host_visual_hash_i64(pbase, view_search_bar_target);
    if (view_search_bar_target) {
      const HostViewSearch *vs = &h->view_search;

      pbase = host_visual_hash_str(pbase, vs->query);
      pbase = host_visual_hash_i64(pbase, (long long)vs->qlen);
      pbase = host_visual_hash_i64(pbase, vs->failed);
      pbase = host_visual_hash_i64(pbase, vs->have_match);
      pbase = host_visual_hash_i64(pbase, vs->match_valid);
      pbase = host_visual_hash_i64(pbase, vs->match_row);
      pbase = host_visual_hash_i64(pbase, vs->match_field);
      pbase = host_visual_hash_i64(pbase, vs->match_col);
      pbase = host_visual_hash_i64(pbase, vs->match_count);
      pbase = host_visual_hash_i64(pbase, vs->backward);
    }
    if (ae && host_entry_is_text_editable(ae)) {
      HostOccurrenceOptions oo;

      if (!search_bar_target)
        (void)host_occurrence_prepare_service(h, ae, v, p->first_line,
                                              content_rows, &occ);
      host_occurrence_options_resolve(h, NULL, &oo);
      pbase = host_visual_hash_i64(pbase, oo.enabled);
      pbase = host_visual_hash_i64(pbase, oo.whole_words);
      pbase = host_visual_hash_i64(pbase, oo.word_around_cursor);
    }
    if (ae && host_entry_is_text_editable(ae)) {
      char rkey[HOST_RULER_KEY_CAP];
      const char *rid = ae->id ? ae->id : (p->view ? p->view : "");
      HostRulerOptions ro;
      HostRulerGeom rg;
      int rb = body_y0 + content_rows * row_h;

      if (rb > y1)
        rb = y1;
      snprintf(rkey, sizeof(rkey), "svc:%s", rid);
      host_ruler_options_resolve(h, rkey, &ro);
      pbase = host_visual_hash_i64(pbase, ro.enabled);
      pbase = host_visual_hash_i64(pbase, ro.col);
      if (host_ruler_geometry(&ro, scroll_x, content_cols_text, text_x0,
                              text_x1, h->cell_w, s, body_y0, rb, &rg)) {
        pbase = host_visual_hash_i64(pbase, 1);
        pbase = host_visual_hash_i64(pbase, rg.x);
        pbase = host_visual_hash_i64(pbase, rg.width);
        pbase = host_visual_hash_i64(pbase, rg.y0);
        pbase = host_visual_hash_i64(pbase, rg.y1);
      }
      else
        pbase = host_visual_hash_i64(pbase, 0);
    }
    else {
      pbase = host_visual_hash_i64(pbase, 0);
      pbase = host_visual_hash_i64(pbase, 0);
      pbase = host_visual_hash_i64(pbase, 0);
    }
    pbase = host_visual_hash_str(pbase, p->id);
    pbase = host_visual_hash_str(pbase, p->view);
    pbase = host_visual_hash_i64(pbase, has_v);
    pbase = host_visual_hash_i64(pbase, has_h);
    pbase = host_scene_hash_geom(pbase, &gv);
    pbase = host_scene_hash_geom(pbase, &gh);
    if (ae) {
      pbase = host_visual_hash_str(pbase, ae->id);
      pbase = host_visual_hash_str(pbase, ae->kind);
      pbase = host_visual_hash_str(pbase, ae->surface);
      pbase = host_visual_hash_str(pbase, ae->title);
      pbase = host_visual_hash_str(pbase, ae->buffer_name);
      pbase = host_visual_hash_str(pbase, ae->agent);
      pbase = host_visual_hash_str(pbase, ae->container_ref);
      pbase = host_visual_hash_str(pbase, ae->model);
      pbase = host_visual_hash_str(pbase, ae->variant);
      pbase = host_visual_hash_i64(pbase, ae->last_tokens);
      pbase = host_visual_hash_i64(pbase, ae->context_limit);
      pbase = host_visual_hash_str(pbase, ae->status);
      pbase = host_visual_hash_i64(pbase, ae->prompt_active);
      pbase = host_visual_hash_i64(
          pbase, host_code_thinking_mode_for_entry(h, ae));
      pbase = host_visual_hash_i64(pbase, host_code_time_hover_row(h));
      if (ae->has_processes)
        pbase = host_visual_hash_i64(pbase,
                                     (long long)host_processes_visual_sig(ae));
      pbase = host_visual_hash_i64(pbase, ae->editable);
      pbase = host_visual_hash_i64(pbase, ae->modified);
      pbase = host_visual_hash_i64(pbase, ae->modified_on_disk);
      pbase = host_visual_hash_i64(pbase, ae->listing_entries);
      pbase = host_visual_hash_i64(pbase, ae->listing_entries_start);
      pbase = host_visual_hash_i64(pbase, ae->n_listing_entry_items);
      pbase = host_visual_hash_i64(pbase, ae->listing_revision);
      pbase = host_visual_hash_str(pbase, ae->listing_selection_path);
      pbase = host_visual_hash_i64(pbase, ae->listing_selection_row);
      pbase = host_visual_hash_i64(pbase, ae->listing_show_hidden);
      pbase = host_visual_hash_i64(pbase, ae->listing_show_backups);
      pbase = host_visual_hash_i64(pbase,
                                   ae->has_markdown ? ae->markdown.revision : -1);
      pbase = host_visual_hash_i64(pbase,
                                   ae->has_markdown ? ae->markdown.n_links : 0);
      if (ae->has_markdown && h->host_markdown_view[0] &&
          ae->id && strcmp(h->host_markdown_view, ae->id) == 0)
        pbase = host_visual_hash_i64(pbase, (long long)h->host_markdown_link);
      pbase = host_visual_hash_i64(pbase, ae->n_listing_marks);
      for (g = 0; g < ae->n_listing_marks; g++)
        pbase = host_visual_hash_str(pbase, ae->listing_marks
            ? ae->listing_marks[g] : NULL);
      pbase = host_visual_hash_i64(pbase, ae->has_window);
      pbase = host_visual_hash_i64(pbase, ae->window_start_line);
      pbase = host_visual_hash_i64(pbase, ae->n_lines);
      pbase = host_visual_hash_i64(pbase, service_entry_line_count(ae));
      pbase = host_visual_hash_i64(pbase, host_entry_is_output(ae));
    }
    {
      HostDiskPopupGeom dpg;

      memset(&dpg, 0, sizeof(dpg));
      pbase = host_disk_popup_scene_hash(
          pbase, host_disk_popup_pane_geom(h, v, p, &dpg) ? &dpg : NULL);
    }
    g0 = y0 / row_h;
    g1 = (y1 + row_h - 1) / row_h;
    if (g0 < 0)
      g0 = 0;
    if (g1 > n)
      g1 = n;
    for (g = g0; g < g1; g++) {
      int py = g * row_h;
      uint64_t rh = pbase;

      if (is_dir && py == content_y0) {
        HostDirHeaderGeom hg;
        int hi;

        rh = host_visual_hash_i64(rh, 3);
        host_dir_header_geom(ae, content_cols_text, &hg);
        rh = host_visual_hash_i64(rh, hg.path_limit);
        rh = host_visual_hash_i64(rh, hg.clear_present);
        rh = host_visual_hash_i64(rh, hg.clear_start);
        rh = host_visual_hash_i64(rh, hg.clear_w);
        rh = host_visual_hash_i64(rh, hg.close_present);
        rh = host_visual_hash_i64(rh, hg.close_start);
        rh = host_visual_hash_i64(rh, hg.close_w);
        rh = host_visual_hash_i64(rh, hg.n_segments);
        rh = host_visual_hash_i64(rh, ae->n_listing_marks);
        rh = host_visual_hash_i64(rh, focused);
        rh = host_visual_hash_i64(rh, focused ||
            host_modeline_pointer_in_rect(h, x0, y0, x1, y1));
        rh = host_visual_hash_str(rh, ae->listing_path);
        rh = host_visual_hash_str(rh, ae->listing_header_icon);
        rh = host_visual_hash_str(rh, ae->listing_header_path);
        for (hi = 0; hi < hg.n_segments; hi++) {
          rh = host_visual_hash_str(rh,
                                    host_dir_header_segment_label(ae, hi));
          rh = host_visual_hash_str(rh,
                                    host_dir_header_segment_path(ae, hi));
          rh = host_visual_hash_str(rh,
                                    host_dir_header_segment_kind(ae, hi));
        }
      }
      else if (py == y0) {
        HostModeInfo pmi;
        int pml_ok = host_mode_info_for_service_pane_ctx(h, v, p, &pmi, NULL);

        rh = host_visual_hash_i64(rh, 4);
        rh = host_visual_hash_i64(rh, pml_ok);
        if (pml_ok) {
          rh = host_visual_hash_str(rh, pmi.mode_key);
          rh = host_visual_hash_str(rh, pmi.mode_name);
          rh = host_visual_hash_str(rh, pmi.lang);
          rh = host_visual_hash_str(rh, pmi.icon_name);
          rh = host_visual_hash_str(rh, pmi.badge);
          rh = host_visual_hash_i64(rh, pmi.icon_kind);
          rh = host_visual_hash_i64(rh, pmi.modified);
        }
        if (ae && ae->has_builtin && ae->builtin_surface &&
            strcmp(ae->builtin_surface, "vc") == 0) {
          char vclabel[256];

          host_vc_modeline_label(h, p, vclabel, sizeof(vclabel));
          rh = host_visual_hash_str(rh, vclabel);
        }
        rh = host_visual_hash_i64(rh, focused);
      }
      else if (py >= body_y0 && py < y1 &&
               py < body_y0 + content_rows * row_h) {
        int rr = (py - body_y0) / row_h;
        int li = p->first_line + rr;
        const char *line = ae ? host_entry_line_for_render(h, ae, li) : NULL;
        int is_dir = ae && ae->surface && strcmp(ae->surface, "dir") == 0;
        int is_code = ae && ae->kind &&
                      strcmp(ae->kind, "external-stream") == 0;
        int is_output = ae && host_entry_is_output(ae);

        rh = host_visual_hash_i64(rh, 2);
        rh = host_visual_hash_i64(rh, rr);
        rh = host_visual_hash_i64(rh, li);
        rh = host_visual_hash_str(rh, line);
        rh = host_visual_hash_i64(rh, line ? 1 : 0);
        rh = host_visual_hash_i64(rh, h->windowed_on);
        if (is_dir) {
          const ServiceRow *dr = service_entry_row_at(ae, li);
          const ServiceListingEntry *le = host_dir_find_entry(ae, dr);

          rh = host_visual_hash_i64(rh, dr ? dr->row : -1);
          rh = host_visual_hash_str(rh, dr ? dr->kind : NULL);
          rh = host_visual_hash_str(rh, dr ? dr->text : NULL);
          if (le) {
            rh = host_visual_hash_str(rh, le->name);
            rh = host_visual_hash_str(rh, le->path);
            rh = host_visual_hash_str(rh, le->user);
            rh = host_visual_hash_str(rh, le->group);
            rh = host_visual_hash_str(rh, le->link_target);
            rh = host_visual_hash_i64(rh, le->size);
            rh = host_visual_hash_i64(rh, le->mtime);
            rh = host_visual_hash_i64(rh, le->mode);
            rh = host_visual_hash_i64(rh, le->uid);
            rh = host_visual_hash_i64(rh, le->gid);
            rh = host_visual_hash_i64(rh, le->link_broken);
            rh = host_visual_hash_i64(
                rh, host_dir_row_marked(ae, le->path));
          }
          rh = host_visual_hash_i64(rh, dr && le ? 0 : 1);
          rh = host_visual_hash_i64(rh, li == ae->listing_cursor);
          rh = host_visual_hash_i64(
              rh, ae->listing_entries == 0 && line && line[0] == '\0' &&
                      li == 0);
        }
        if (is_code) {
          int code_sel = host_code_row_selected_index(ae);
          const ServiceRow *cr = service_entry_row_at(ae, li);

          int si;

          rh = host_visual_hash_str(rh, host_code_line_kind(ae, li));
          rh = host_visual_hash_str(rh, cr ? cr->tool_details : NULL);
          rh = host_visual_hash_str(rh, cr ? cr->code_lang : NULL);
          rh = host_visual_hash_str(rh, cr ? cr->code_label : NULL);
          rh = host_visual_hash_i64(rh, cr ? cr->code_block : 0);
          rh = host_visual_hash_i64(rh, cr ? cr->block_cols : 0);
          rh = host_visual_hash_i64(rh, cr ? cr->code_pad_cols : 0);
          rh = host_visual_hash_i64(rh, cr ? cr->time : 0);
          rh = host_visual_hash_i64(rh, cr ? cr->n_spans : 0);
          if (cr) {
            for (si = 0; si < cr->n_spans; si++) {
              rh = host_visual_hash_i64(rh, cr->spans[si].start);
              rh = host_visual_hash_i64(rh, cr->spans[si].end);
              rh = host_visual_hash_str(rh, cr->spans[si].style);
            }
            rh = host_visual_hash_i64(rh, cr->n_links);
            for (si = 0; si < cr->n_links; si++) {
              rh = host_visual_hash_i64(rh, cr->links[si].start);
              rh = host_visual_hash_i64(rh, cr->links[si].end);
              rh = host_visual_hash_str(rh, cr->links[si].href);
            }
          }
          rh = host_visual_hash_i64(rh, li == code_sel);
        }
        if (ae && host_entry_is_compare(ae))
          rh = host_visual_hash_i64(rh, li == host_compare_cursor_for(h, ae));
        if (ae && (ae->editable || is_output) && line) {
          int sel0 = 0;
          int sel1 = 0;

          if (host_service_selection_line(h, ae, v, li, line,
                                          strlen(line), &sel0, &sel1)) {
            rh = host_visual_hash_i64(rh, 1);
            rh = host_visual_hash_i64(rh, sel0);
            rh = host_visual_hash_i64(rh, sel1);
          }
          else
            rh = host_visual_hash_i64(rh, 0);
        }
        if (ae && host_entry_is_text_editable(ae) &&
            li == ae->point_line) {
          rh = host_visual_hash_i64(rh, 1);
          rh = host_visual_hash_i64(rh, ae->point_col);
          rh = host_visual_hash_i64(rh, ae->has_point_offset);
          rh = host_visual_hash_i64(rh, ae->point_offset);
        }
        else
          rh = host_visual_hash_i64(rh, 0);
        if (occ.active && ae && host_entry_is_text_editable(ae) && line)
          rh = host_occurrence_row_hash(rh, &occ, li, line, strlen(line));
        rh = host_visual_hash_i64(rh, is_output);
      }
      if (cig.visible && py < cig.box_y1 && py + row_h > cig.box_y0)
        rh = host_scene_mix(rh, cih);
      out[g] = host_scene_mix(out[g], rh);
    }
  }
  if (host_vc_active(h)) {
    for (i = 0; i < n; i++) {
      uint64_t vh = host_vc_scene_row_hash(h, i, row_h);

      if (vh)
        out[i] = host_scene_mix(out[i], vh);
    }
  }
  if (host_docker_active(h)) {
    for (i = 0; i < n; i++) {
      uint64_t dh = host_docker_scene_row_hash(h, i, row_h);

      if (dh)
        out[i] = host_scene_mix(out[i], dh);
    }
  }
  {
    const HostAssist *a = &h->assist;

    if (a->visible && a->body_x1 > a->body_x0 && a->y1 > a->y0) {
      int ay0 = a->y0 < 0 ? 0 : a->y0;
      int ay1 = a->y1 > hgt ? hgt : a->y1;
      int ag0 = ay0 / row_h;
      int ag1 = (ay1 + row_h - 1) / row_h;
      int ag;

      if (ag0 < 0)
        ag0 = 0;
      if (ag1 > n)
        ag1 = n;
      for (ag = ag0; ag < ag1; ag++) {
        int py = ag * row_h;
        int bh = py + row_h <= hgt ? row_h : hgt - py;
        uint64_t arh;

        if (bh < 1)
          bh = 1;
        arh = host_assist_band_hash(h, py, bh);
        if (arh)
          out[ag] = host_scene_mix(out[ag], arh);
      }
    }
  }
  {
    HostHoverTooltipGeom tg;
    uint64_t th;
    int tg0, tg1, t;

    memset(&tg, 0, sizeof(tg));
    th = host_hover_tooltip_scene_hash(1469598103934665603ULL,
        host_hover_tooltip_geom(h, w, hgt, &tg) ? &tg : NULL);
    if (tg.visible && tg.y1 > tg.y0 && tg.x1 > tg.x0) {
      int ty0 = tg.y0 < 0 ? 0 : tg.y0;
      int ty1 = tg.y1 > hgt ? hgt : tg.y1;

      tg0 = ty0 / row_h;
      tg1 = (ty1 + row_h - 1) / row_h;
      if (tg0 < 0)
        tg0 = 0;
      if (tg1 > n)
        tg1 = n;
      for (t = tg0; t < tg1; t++)
        out[t] = host_scene_mix(out[t], th);
    }
  }
  host_context_menu_mix_rows(h, out, n);
}


static void host_ink_row_reset(HostInkRow *row, int w) {
  row->ink = 0;
  row->buffer_ink = 0;
  row->ink_min_x = w;
  row->ink_max_x = -1;
  row->buffer_min_x = w;
  row->buffer_max_x = -1;
}


static void host_ink_prepare_rows(Host *h, int w, int hgt, int full,
                                  int nbands, const int *y0,
                                  const int *y1) {
  int y;
  int i;

  if (!h->ink_rows || h->ink_rows_n < hgt)
    return;
  if (full) {
    for (y = 0; y < hgt; y++)
      host_ink_row_reset(&h->ink_rows[y], w);
    return;
  }
  for (i = 0; i < nbands; i++) {
    int a = y0[i] < 0 ? 0 : y0[i];
    int z = y1[i] > hgt ? hgt : y1[i];

    for (y = a; y < z; y++)
      host_ink_row_reset(&h->ink_rows[y], w);
  }
}


static void host_ink_recompute(Host *h, const ShmBuffer *b) {
  long ink = 0;
  long bink = 0;
  int minx = b->w;
  int miny = b->h;
  int maxx = -1;
  int maxy = -1;
  int bminx = b->w;
  int bminy = b->h;
  int bmaxx = -1;
  int bmaxy = -1;
  int y;

  if (!h->ink_rows)
    return;
  for (y = 0; y < h->ink_rows_n && y < b->h; y++) {
    HostInkRow *row = &h->ink_rows[y];

    if (row->ink > 0) {
      ink += row->ink;
      if (row->ink_min_x < minx)
        minx = row->ink_min_x;
      if (row->ink_max_x > maxx)
        maxx = row->ink_max_x;
      if (y < miny)
        miny = y;
      if (y > maxy)
        maxy = y;
    }
    if (row->buffer_ink > 0) {
      bink += row->buffer_ink;
      if (row->buffer_min_x < bminx)
        bminx = row->buffer_min_x;
      if (row->buffer_max_x > bmaxx)
        bmaxx = row->buffer_max_x;
      if (y < bminy)
        bminy = y;
      if (y > bmaxy)
        bmaxy = y;
    }
  }
  h->ink_pixels = ink;
  h->ink_min_x = minx;
  h->ink_min_y = miny;
  h->ink_max_x = maxx;
  h->ink_max_y = maxy;
  h->buffer_ink_pixels = bink;
  h->buffer_ink_min_x = bminx;
  h->buffer_ink_min_y = bminy;
  h->buffer_ink_max_x = bmaxx;
  h->buffer_ink_max_y = bmaxy;
}


static void host_buf_pending_clear(ShmBuffer *b) {
  b->pending_full = 0;
  b->pending_n = 0;
}


static int host_buf_band_rows(int y0, int y1) {
  return y1 > y0 ? y1 - y0 : 0;
}

static void host_buf_band_list_add(int full, int *n, int *y0s, int *y1s,
                                   int h, int y0, int y1, int *out_full,
                                   int *out_n) {
  int i;
  int j;
  int ny0;
  int ny1;
  int removed;
  int count = *n;

  *out_full = full;
  if (full) {
    *out_n = 0;
    return;
  }
  if (y0 < 0)
    y0 = 0;
  if (y1 > h)
    y1 = h;
  if (y1 <= y0) {
    *out_n = count;
    return;
  }
  if (y0 <= 0 && y1 >= h) {
    *out_full = 1;
    *out_n = 0;
    return;
  }
  i = 0;
  while (i < count && y1s[i] < y0)
    i++;
  ny0 = y0;
  ny1 = y1;
  j = i;
  while (j < count && y0s[j] <= ny1) {
    if (y0s[j] < ny0)
      ny0 = y0s[j];
    if (y1s[j] > ny1)
      ny1 = y1s[j];
    j++;
  }
  removed = j - i;
  if (removed == 0) {
    if (count >= HOST_CLIP_BANDS_MAX) {
      *out_full = 1;
      *out_n = 0;
      return;
    }
    if (i < count) {
      memmove(&y0s[i + 1], &y0s[i], (size_t)(count - i) * sizeof(int));
      memmove(&y1s[i + 1], &y1s[i], (size_t)(count - i) * sizeof(int));
    }
    y0s[i] = ny0;
    y1s[i] = ny1;
    count++;
  }
  else {
    y0s[i] = ny0;
    y1s[i] = ny1;
    if (j > i + 1) {
      memmove(&y0s[i + 1], &y0s[j], (size_t)(count - j) * sizeof(int));
      memmove(&y1s[i + 1], &y1s[j], (size_t)(count - j) * sizeof(int));
    }
    count -= removed - 1;
  }
  if (ny0 <= 0 && ny1 >= h) {
    *out_full = 1;
    *out_n = 0;
    return;
  }
  *out_n = count;
}

/* Merge one damaged band into the buffer's pending copy list; bands stay
 * sorted and non-overlapping so a busy buffer can catch up with just the rows
 * it missed when it is next presented. */
static void host_buf_pending_add(ShmBuffer *b, int y0, int y1) {
  host_buf_band_list_add(b->pending_full, &b->pending_n, b->pending_y0,
                         b->pending_y1, b->h, y0, y1, &b->pending_full,
                         &b->pending_n);
}

static int host_buf_missed_rows(const ShmBuffer *b) {
  int rows = 0;
  int i;

  if (b->missed_full)
    return b->h;
  for (i = 0; i < b->missed_n; i++)
    rows += host_buf_band_rows(b->missed_y0[i], b->missed_y1[i]);
  return rows;
}

static void host_buf_missed_add(ShmBuffer *b, int y0, int y1) {
  host_buf_band_list_add(b->missed_full, &b->missed_n, b->missed_y0,
                         b->missed_y1, b->h, y0, y1, &b->missed_full,
                         &b->missed_n);
  if (b->missed_full)
    b->missed_n = 0;
}


static void host_buf_copy_canvas_rows(Host *h, ShmBuffer *dst, int y0, int y1) {
  size_t row_bytes = (size_t)h->canvas.w * 4;
  int y;

  if (y0 < 0)
    y0 = 0;
  if (y1 > h->canvas.h)
    y1 = h->canvas.h;
#if defined(__SSE2__)
  if ((size_t)(y1 - y0) * row_bytes >= (4u << 20)) {
    for (y = y0; y < y1; y++) {
      const unsigned char *src =
          h->canvas.data + (size_t)y * h->canvas.stride;
      unsigned char *drow = dst->data + (size_t)y * dst->stride;
      size_t x = 0;

      while (x < row_bytes && (((uintptr_t)(drow + x)) & 15u) != 0)
        drow[x] = src[x], x++;
      while (x + 64 <= row_bytes) {
        __m128i a = _mm_loadu_si128((const __m128i *)(src + x));
        __m128i b = _mm_loadu_si128((const __m128i *)(src + x + 16));
        __m128i c = _mm_loadu_si128((const __m128i *)(src + x + 32));
        __m128i d = _mm_loadu_si128((const __m128i *)(src + x + 48));

        _mm_stream_si128((__m128i *)(drow + x), a);
        _mm_stream_si128((__m128i *)(drow + x + 16), b);
        _mm_stream_si128((__m128i *)(drow + x + 32), c);
        _mm_stream_si128((__m128i *)(drow + x + 48), d);
        x += 64;
      }
      while (x + 16 <= row_bytes) {
        __m128i a = _mm_loadu_si128((const __m128i *)(src + x));

        _mm_stream_si128((__m128i *)(drow + x), a);
        x += 16;
      }
      if (x < row_bytes)
        memcpy(drow + x, src + x, row_bytes - x);
    }
    _mm_sfence();
    return;
  }
#endif
  for (y = y0; y < y1; y++)
    memcpy(dst->data + (size_t)y * dst->stride,
           h->canvas.data + (size_t)y * h->canvas.stride, row_bytes);
}


static void host_copy_canvas_to_buffers(Host *h, ShmBuffer *target, int full,
                                        int nbands, const int *y0,
                                        const int *y1) {
  int i;
  int bi;

  if (!h->buffers_allocated || !h->canvas.data)
    return;
  for (i = 0; i < 2; i++) {
    ShmBuffer *dst = &h->buffers[i];

    if (!dst->data || !dst->buffer || dst->w != h->canvas.w ||
        dst->h != h->canvas.h)
      continue;
    if (full) {
      dst->pending_full = 1;
      dst->pending_n = 0;
    }
    else {
      for (bi = 0; bi < nbands; bi++)
        host_buf_pending_add(dst, y0[bi], y1[bi]);
    }
    if (dst->busy) {
      /* Wayland forbids touching a buffer until the compositor releases it;
       * remember the dirty rows so it is synced and its damage covers them
       * before its next commit. */
      if (full)
        host_buf_missed_add(dst, 0, h->canvas.h);
      else
        for (bi = 0; bi < nbands; bi++)
          host_buf_missed_add(dst, y0[bi], y1[bi]);
      continue;
    }
    /* Only the buffer selected for this present needs the canvas copy now.
     * An idle non-target buffer keeps its accumulated pending rows and catches
     * up lazily when it is next picked; syncing both idle double buffers each
     * frame doubled full-frame shm copy cost. */
    if (dst != target)
      continue;
    if (dst->pending_full) {
      host_buf_copy_canvas_rows(h, dst, 0, h->canvas.h);
    }
    else {
      for (bi = 0; bi < dst->pending_n; bi++)
        host_buf_copy_canvas_rows(h, dst, dst->pending_y0[bi],
                                  dst->pending_y1[bi]);
    }
    dst->missed_full = 0;
    dst->missed_n = 0;
  }
}


static int host_scene_rows_alloc(Host *h, int n) {
  if (n <= h->scene_rows_cap && h->scene_rows && h->scene_tmp)
    return 1;
  {
    int cap = n < 64 ? 64 : n;
    uint64_t *a = realloc(h->scene_rows, (size_t)cap * sizeof(*a));
    uint64_t *b;

    if (!a)
      return 0;
    h->scene_rows = a;
    b = realloc(h->scene_tmp, (size_t)cap * sizeof(*b));
    if (!b)
      return 0;
    h->scene_tmp = b;
    h->scene_rows_cap = cap;
  }
  return 1;
}


static void host_log_code_tokens(Host *h) {
  const ServiceView *v;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return;
  for (int i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *e = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    char text[80];

    if (!e || !host_entry_is_code(e))
      continue;
    host_code_tokens_text(e, text, sizeof(text));
    if (!text[0] && e->last_tokens <= 0 && e->context_limit <= 0)
      continue;
    printf("info host_code_tokens view=%s session=%s tokens=%lld "
           "context_limit=%lld text=\"%s\"\n",
           e->id ? e->id : "", e->session_id ? e->session_id : "",
           (long long)e->last_tokens, (long long)e->context_limit, text);
  }
}

static void host_log_hover_tooltip(Host *h, int width, int height) {
  HostHoverTooltipGeom g;
  char esc[256];
  int visible;

  if (!h)
    return;
  memset(&g, 0, sizeof(g));
  visible = host_hover_tooltip_geom(h, width, height, &g);
  if (visible) {
    if (strcmp(h->host_tooltip_log_text, g.text) != 0 ||
        strcmp(h->host_tooltip_log_kind, g.kind_name) != 0 ||
        h->host_tooltip_log_x0 != g.x0 || h->host_tooltip_log_x1 != g.x1) {
      log_escape_text_limit(g.log_text[0] ? g.log_text : g.text, esc,
                            sizeof(esc), 160);
      printf("info host_tooltip visible=1 kind=%s text=\"%s\" "
             "x=%d y=%d w=%d h=%d text_x=%d text_y=%d text_w=%d text_h=%d "
             "border=%d pad=%d font_px=%d scale=%d source=hover\n",
             g.kind_name, esc, g.x0, g.y0, g.x1 - g.x0, g.y1 - g.y0,
             g.text_x, g.text_y, g.text_w, g.text_h, g.border, g.pad,
             g.font_px, h->scale > 0 ? h->scale : 1);
      snprintf(h->host_tooltip_log_text, sizeof(h->host_tooltip_log_text),
               "%s", g.text);
      snprintf(h->host_tooltip_log_kind, sizeof(h->host_tooltip_log_kind),
               "%s", g.kind_name);
      h->host_tooltip_log_x0 = g.x0;
      h->host_tooltip_log_x1 = g.x1;
    }
  }
  else if (h->host_tooltip_log_text[0]) {
    printf("info host_tooltip visible=0 kind=%s text=\"\" "
           "x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 "
           "border=0 pad=0 font_px=0 scale=%d source=hover\n",
           h->host_tooltip_log_kind[0] ? h->host_tooltip_log_kind : "date",
           h->scale > 0 ? h->scale : 1);
    h->host_tooltip_log_text[0] = '\0';
    h->host_tooltip_log_kind[0] = '\0';
    h->host_tooltip_log_x0 = 0;
    h->host_tooltip_log_x1 = 0;
  }
}


void render_buffer(Host *h, ShmBuffer *b) {
  const HostPalette *pal = host_palette(h);
  const ServiceView *sv = h->svc ? service_client_view(h->svc) : NULL;
  double render_t0 = h->windowed_on ? now_ms() : 0.0;
  double scene_t0 = 0.0;
  double draw_t0 = 0.0;
  double log_t0 = 0.0;
  double scene_ms = 0.0;
  double draw_ms = 0.0;
  double prep_ms = 0.0;
  double fill_ms = 0.0;
  double pane_ms = 0.0;
  double ui_ms = 0.0;
  double log_ms = 0.0;
  double sync_ms = 0.0;
  double sub_t0 = 0.0;
  int direct = !h->opt.verify_frame_parity;
  ShmBuffer *cb = direct ? b : &h->canvas;
  int row_h = h->line_h > 0 ? h->line_h : 1;
  int grid_rows = 0;
  int partial = 0;
  int nbands = 0;
  int band_y0[HOST_CLIP_BANDS_MAX];
  int band_y1[HOST_CLIP_BANDS_MAX];
  uint64_t head = 0;
  int i;
  int r;

  h->frame_damage_full = 0;
  h->frame_catchup_full = 0;
  h->frame_catchup_bands = 0;
  h->frame_catchup_rows = 0;
  h->window_missing_rows = 0;
  h->window_render_payload = 0;
  host_assist_prepare(h);
  host_topbar_clock_sync(h, 0);
  if (!cb->data || cb->w != b->w || cb->h != b->h || row_h < 1 ||
      !h->ink_rows || h->ink_rows_n < cb->h) {
    /* Defensive fallback: full render straight into the shm buffer. */
    h->frame_full = 1;
    h->frame_dirty_n = 1;
    h->frame_band_y0[0] = 0;
    h->frame_band_y1[0] = b->h;
    h->redraw_partial_ok = 0;
    cb = b;
    nbands = 1;
    band_y0[0] = 0;
    band_y1[0] = b->h;
    cb->clip_active = 0;
    cb->n_clip = 0;
    host_buf_pending_clear(b);
    partial = 0;
    grid_rows = 0;
  }
  else {
    grid_rows = (cb->h + row_h - 1) / row_h;
    if (grid_rows < 1)
      grid_rows = 1;
    scene_t0 = now_ms();
    if (direct) {
      int scene_partial = 0;
      int dirty_n = 0;
      int dirty_y0[HOST_CLIP_BANDS_MAX];
      int dirty_y1[HOST_CLIP_BANDS_MAX];
      int rp;

      /* Direct double-buffer rendering: each shm buffer accumulates the rows
       * changed since it was last rendered (its pending bands) and dirty rows
       * are rendered straight into the picked buffer, so no full-frame canvas
       * fill/copy is needed. The optional --verify-frame-parity test path
       * keeps the canonical canvas below. */
      head = host_scene_head_hash(h, cb->w, cb->h);
      if (head != 0 && host_scene_rows_alloc(h, grid_rows)) {
        int can_partial = h->canvas_valid && h->redraw_partial_ok &&
                          !h->opt.full_redraw && h->scene_valid &&
                          h->scene_head == head &&
                          h->scene_rows_n == grid_rows;

        host_scene_build_rows(h, cb->w, cb->h, h->scene_tmp, grid_rows);
        if (can_partial) {
          scene_partial = 1;
          for (rp = 0; rp < grid_rows; rp++) {
            if (h->scene_tmp[rp] != h->scene_rows[rp]) {
              int y0 = rp * row_h;
              int y1 = y0 + row_h;

              if (y1 > cb->h)
                y1 = cb->h;
              if (dirty_n > 0 && y0 <= dirty_y1[dirty_n - 1]) {
                if (y1 > dirty_y1[dirty_n - 1])
                  dirty_y1[dirty_n - 1] = y1;
              }
              else if (dirty_n < HOST_CLIP_BANDS_MAX) {
                dirty_y0[dirty_n] = y0;
                dirty_y1[dirty_n] = y1;
                dirty_n++;
              }
              else if (y1 > dirty_y1[dirty_n - 1]) {
                dirty_y1[dirty_n - 1] = y1;
              }
            }
          }
        }
      }
      else {
        head = 0;
      }
      if (scene_partial && dirty_n > 0) {
        int bi;
        int di;

        for (bi = 0; bi < 2; bi++) {
          ShmBuffer *dst = &h->buffers[bi];

          if (!dst->data || !dst->buffer || dst->w != cb->w ||
              dst->h != cb->h)
            continue;
          for (di = 0; di < dirty_n; di++)
            host_buf_pending_add(dst, dirty_y0[di], dirty_y1[di]);
          if (dst->busy)
            for (di = 0; di < dirty_n; di++)
              host_buf_missed_add(dst, dirty_y0[di], dirty_y1[di]);
        }
      }
      if (!scene_partial) {
        int bi;

        for (bi = 0; bi < 2; bi++) {
          ShmBuffer *dst = &h->buffers[bi];

          if (!dst->data || !dst->buffer || dst->w != cb->w ||
              dst->h != cb->h)
            continue;
          host_buf_pending_add(dst, 0, cb->h);
          if (dst->busy)
            host_buf_missed_add(dst, 0, cb->h);
        }
        partial = 0;
        h->frame_full = 1;
        nbands = 1;
        band_y0[0] = 0;
        band_y1[0] = cb->h;
        cb->clip_active = 0;
        cb->n_clip = 0;
        h->frame_dirty_n = 1;
        h->frame_band_y0[0] = 0;
        h->frame_band_y1[0] = cb->h;
      }
      else if (!b->pending_full && b->pending_n == 0 && dirty_n == 0) {
        h->redraw_partial_ok = 0;
        h->frame_full = 0;
        h->frame_dirty_n = 0;
        scene_ms = now_ms() - scene_t0;
        return;
      }
      else if (b->pending_full) {
        partial = 0;
        h->frame_full = 1;
        nbands = 1;
        band_y0[0] = 0;
        band_y1[0] = cb->h;
        cb->clip_active = 0;
        cb->n_clip = 0;
        h->frame_dirty_n = 1;
        h->frame_band_y0[0] = 0;
        h->frame_band_y1[0] = cb->h;
      }
      else {
        int bi;

        partial = 1;
        nbands = b->pending_n;
        for (bi = 0; bi < nbands; bi++) {
          band_y0[bi] = b->pending_y0[bi];
          band_y1[bi] = b->pending_y1[bi];
          h->frame_band_y0[bi] = band_y0[bi];
          h->frame_band_y1[bi] = band_y1[bi];
        }
        h->frame_full = 0;
        h->frame_dirty_n = nbands;
        cb->clip_active = 1;
        cb->n_clip = nbands;
        for (bi = 0; bi < nbands; bi++) {
          cb->clip_y0[bi] = band_y0[bi];
          cb->clip_y1[bi] = band_y1[bi];
        }
      }
    }
    else {
      head = host_scene_head_hash(h, cb->w, cb->h);
      if (host_scene_rows_alloc(h, grid_rows)) {
        host_scene_build_rows(h, cb->w, cb->h, h->scene_tmp, grid_rows);
        if (h->canvas_valid && h->redraw_partial_ok && head != 0 &&
            !h->opt.full_redraw && h->scene_valid && h->scene_head == head &&
            h->scene_rows_n == grid_rows) {
          int rows_dirty = 0;

          partial = 1;
          for (r = 0; r < grid_rows; r++) {
            if (h->scene_tmp[r] != h->scene_rows[r]) {
              int y0 = r * row_h;
              int y1 = y0 + row_h;

              if (y1 > cb->h)
                y1 = cb->h;
              rows_dirty++;
              if (nbands > 0 && y0 <= band_y1[nbands - 1]) {
                if (y1 > band_y1[nbands - 1])
                  band_y1[nbands - 1] = y1;
              }
              else if (nbands < HOST_CLIP_BANDS_MAX) {
                band_y0[nbands] = y0;
                band_y1[nbands] = y1;
                nbands++;
              }
              else if (y1 > band_y1[nbands - 1]) {
                band_y1[nbands - 1] = y1;
              }
            }
          }
          if (rows_dirty == 0) {
            memcpy(h->scene_rows, h->scene_tmp,
                   (size_t)grid_rows * sizeof(*h->scene_rows));
            h->redraw_partial_ok = 0;
            h->frame_full = 0;
            h->frame_dirty_n = 0;
            return;
          }
        }
        else
          partial = 0;
      }
      else {
        head = 0;
        partial = 0;
      }
      if (!partial) {
        h->frame_full = 1;
        nbands = 1;
        band_y0[0] = 0;
        band_y1[0] = cb->h;
        cb->clip_active = 0;
        cb->n_clip = 0;
        h->frame_dirty_n = 1;
        h->frame_band_y0[0] = 0;
        h->frame_band_y1[0] = cb->h;
      }
      else {
        h->frame_full = 0;
        cb->clip_active = 1;
        cb->n_clip = nbands;
        for (i = 0; i < nbands; i++) {
          cb->clip_y0[i] = band_y0[i];
          cb->clip_y1[i] = band_y1[i];
          h->frame_band_y0[i] = band_y0[i];
          h->frame_band_y1[i] = band_y1[i];
        }
        h->frame_dirty_n = nbands;
      }
    }
    scene_ms = now_ms() - scene_t0;
  }
  if (direct || cb == &h->canvas)
    host_ink_prepare_rows(h, cb->w, cb->h, partial == 0, nbands, band_y0,
                          band_y1);
  reset_ink_stats(h, cb);
  draw_t0 = now_ms();
  host_syntax_pass_begin(h);
  host_ts_prepare(h);
  host_visual_frame_begin(h, cb->w, cb->h);
  prep_ms = now_ms() - draw_t0;
  sub_t0 = now_ms();
  fill_pixels32(cb, 0, 0, cb->w, cb->h, pal->background.b,
                pal->background.g, pal->background.r);
  fill_ms = now_ms() - sub_t0;
  sub_t0 = now_ms();
  if (sv && sv->n_panes > 0) {
    draw_service_panes(h, cb);
  }
  else {
    int saved_content_top = h->content_top;
    int saved_vis_rows = h->vis_rows;
    int shift_rows = 0;
    HostModeInfo ml_mi;
    HostModelineGeom ml_g;
    HostDiskPopupGeom local_disk_pg;
    int local_disk_ok;
    int local_ml_ok = 0;
    HostColumnIndicatorGeom local_col_g;
    int local_col_ok;
    char ml_label[256];
    const char *ml_name = "";
    int ml_accent_at = -1;
    int ml_buffers_edit = 0;

    memset(&local_disk_pg, 0, sizeof(local_disk_pg));
    local_disk_ok = host_disk_popup_local_geom(h, &local_disk_pg);
    memset(&local_col_g, 0, sizeof(local_col_g));
    local_col_ok = host_column_indicator_local_geom(h, cb->w, &local_col_g);
    if (host_mode_info_current(h, &ml_mi, NULL, NULL) &&
        host_core_modeline_geom(h, &ml_g)) {
      if (h->svc) {
        const ServiceView *lv = service_client_view(h->svc);

        ml_name = lv && lv->buffer_name ? lv->buffer_name : "";
      }
      else if (h->core)
        ml_name = slice_current_name(h->core);
      if (host_utility_on_active_pane(h)) {
        const char *ul = host_utility_modeline_label(h, NULL);

        snprintf(ml_label, sizeof(ml_label), "%s", ul ? ul : "");
      }
      else if (host_buffers_modeline_label(h, NULL, 0, ml_label,
                                           sizeof(ml_label))) {
        /* local Buffers modeline carries the live/committed filter term */
        ml_accent_at = host_modeline_buffers_accent_at(ml_label);
        ml_buffers_edit = h->buflist.filter_edit &&
                          !h->buflist.prompt_mode &&
                          host_buffers_active(h);
      }
      else if (host_vc_active(h))
        host_vc_modeline_label(h, NULL, ml_label, sizeof(ml_label));
      else
        host_modeline_label(&ml_mi, ml_name, ml_label, sizeof(ml_label));
      {
        char ml_dir[1024];

        ml_dir[0] = '\0';
        if (!host_utility_on_active_pane(h))
          (void)host_modeline_core_dir_text(h, ml_dir, sizeof(ml_dir));
        host_draw_modeline_row_accent(h, cb, &ml_mi, &ml_g, 1, ml_label,
                                      ml_accent_at,
                                      ml_buffers_edit ? 1 : 0,
                                      ml_dir[0] ? ml_dir : NULL, NULL);
        if (ml_buffers_edit)
          host_draw_modeline_filter_cursor(h, cb, &ml_g, ml_label);
        local_ml_ok = 1;
      }
    }
    h->content_top += HOST_PANE_MODELINE_ROWS * h->line_h;
    if (h->content_top > h->status_top)
      h->content_top = h->status_top;
    if (h->svc && h->vis_rows > 1)
      h->vis_rows -= 1;
    if (host_prompt_panel_kind(h))
      shift_rows = host_prompt_panel_shift_rows(h, NULL);
    else if (h->host_prompt_active && host_prompt_is_yesno(h->host_prompt_kind))
      shift_rows = host_confirm_shift_rows(h, NULL);
    else if (host_prompt_inline_goto_line(h))
      shift_rows = 1;
    if (shift_rows > 0) {
      if (!host_prompt_panel_bottom_kind(h)) {
        h->content_top += shift_rows * h->line_h;
        if (h->content_top > h->status_top)
          h->content_top = h->status_top;
      }
      if (h->vis_rows > shift_rows)
        h->vis_rows -= shift_rows;
      else
        h->vis_rows = 1;
    }
    draw_buffer_rows(h, cb);
    draw_cursor(h, cb);
    if (local_col_ok && local_col_g.visible)
      host_draw_column_indicator(h, cb, &local_col_g);
    if (local_ml_ok) {
      int ext_y0 = ml_g.row_y0 + h->line_h;
      int ext_y1 = ml_g.row_y0 + host_modeline_row_height(h);

      if (ext_y1 > ext_y0)
        buf_fill_color(cb, ml_g.pane_x0, ext_y0, ml_g.pane_x1, ext_y1,
                       pal->status_bg);
    }
    if (local_disk_ok)
      host_disk_popup_draw_geom(h, cb, &local_disk_pg);
    if (host_utility_on_active_pane(h)) {
      int total = 0;
      int uscroll = 0;
      HostScrollbarGeom ugv;

      host_utility_draw_core(h, cb);
      memset(&ugv, 0, sizeof(ugv));
      if (host_utility_pane_metrics(h, NULL, &total, &uscroll) &&
          total > h->vis_rows &&
          host_sb_v_geom(h->scale > 0 ? h->scale : 1, h->margin_px,
                         h->content_top, cb->w - h->margin_px,
                         h->status_top, total, h->vis_rows, uscroll, 0, 0,
                         &ugv))
        host_draw_scrollbar(h, cb, &ugv, HOST_SB_TARGET_CORE, "");
    }
    if (host_describe_active(h))
      host_describe_draw_core(h, cb);
    if (host_about_active(h))
      host_about_draw_core(h, cb);
    if (host_test_buf_active(h))
      host_test_buf_draw_core(h, cb);
    if (host_describe_command_active(h))
      host_describe_command_draw_core(h, cb);
    if (host_describe_bindings_active(h))
      host_describe_bindings_draw_core(h, cb);
    if (host_messages_active(h)) {
      int sx0 = h->margin_px;
      int sx1 = cb->w - h->margin_px;
      int sy0 = h->content_top;
      int sy1 = h->status_top;
      int srows = (sy1 - sy0) / (h->line_h > 0 ? h->line_h : 1);

      if (srows < 1)
        srows = 1;
      host_messages_draw_pane(h, cb, NULL, sx0, sy0, sx1, sy1, sy0, srows,
                              0, 1);
    }
    if (host_options_active(h)) {
      int sx0 = h->margin_px;
      int sx1 = cb->w - h->margin_px;
      int sy0 = h->content_top;
      int sy1 = h->status_top;
      int srows = (sy1 - sy0) / (h->line_h > 0 ? h->line_h : 1);

      if (srows < 1)
        srows = 1;
      host_options_draw_pane(h, cb, NULL, sx0, sy0, sx1, sy1, sy0, srows, 0,
                             1);
    }
    if (host_man_active(h) && h->svc) {
      int sx0 = h->margin_px;
      int sx1 = cb->w - h->margin_px;
      int sy0 = h->content_top;
      int sy1 = h->status_top;
      int srows = (sy1 - sy0) / (h->line_h > 0 ? h->line_h : 1);

      if (srows < 1)
        srows = 1;
      host_man_draw_pane(h, cb, NULL, sx0, sy0, sx1, sy1, sy0, srows, 0,
                         1);
    }
    if (host_vc_active(h) && h->svc) {
      int sx0 = h->margin_px;
      int sx1 = cb->w - h->margin_px;
      int sy0 = h->content_top;
      int sy1 = h->status_top;
      int srows = (sy1 - sy0) / (h->line_h > 0 ? h->line_h : 1);

      if (srows < 1)
        srows = 1;
      host_vc_draw_pane(h, cb, NULL, sx0, sy0, sx1, sy1, sy0, srows, 0,
                        1);
    }
    {
      int skind = HOST_SPECIAL_VIEW_NONE;

      if (host_describe_active(h))
        skind = HOST_SPECIAL_VIEW_DESCRIBE;
      else if (host_about_active(h))
        skind = HOST_SPECIAL_VIEW_ABOUT;
      else if (host_test_buf_active(h))
        skind = HOST_SPECIAL_VIEW_TEST_BUF;
      else if (host_describe_command_active(h))
        skind = HOST_SPECIAL_VIEW_DESCRIBE_COMMAND;
      else if (host_describe_bindings_active(h))
        skind = HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS;
      else if (host_messages_active(h))
        skind = HOST_SPECIAL_VIEW_MESSAGES;
      else if (host_options_active(h))
        skind = HOST_SPECIAL_VIEW_OPTIONS;
      else if (host_samples_active(h))
        skind = HOST_SPECIAL_VIEW_SAMPLES;
      if (skind != HOST_SPECIAL_VIEW_NONE) {
        int sx0 = h->margin_px;
        int sx1 = cb->w - h->margin_px;
        int sy0 = h->content_top;
        int sy1 = h->status_top;
        int srows = (sy1 - sy0) / (h->line_h > 0 ? h->line_h : 1);
        HostScrollbarGeom sgv;

        if (srows < 1)
          srows = 1;
        if (host_builtin_scrollbar_geom(h, skind, NULL, sx0, sy0, sx1, sy1,
                                        sy0, srows, &sgv))
          host_draw_scrollbar(h, cb, &sgv, HOST_SB_TARGET_BUILTIN, "");
      }
    }
    h->content_top = saved_content_top;
    h->vis_rows = saved_vis_rows;
  }
  pane_ms = now_ms() - sub_t0;
  sub_t0 = now_ms();
  host_assist_draw(h, cb);
  host_search_bar_draw_bar(h, cb);
  if (host_prompt_panel_kind(h))
    draw_prompt_panel(h, cb);
  if (host_prompt_inline_goto_line(h) && host_prompt_focused(h))
    draw_goto_line_band(h, cb);
  else if (host_prompt_focused(h) &&
      (strcmp(h->host_prompt_kind, "execute") == 0 ||
       strcmp(h->host_prompt_kind, "describe-command") == 0))
    draw_execute_overlay(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           strcmp(h->host_prompt_kind, "goto-picker") == 0)
    draw_goto_picker_overlay(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           strcmp(h->host_prompt_kind, "workspace-symbol") == 0)
    draw_workspace_symbol_overlay(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           strcmp(h->host_prompt_kind, "references-list") == 0)
    draw_references_overlay(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           (strcmp(h->host_prompt_kind, "code-agent-picker") == 0 ||
            strcmp(h->host_prompt_kind, "code-model-picker") == 0))
    host_code_picker_draw(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           strcmp(h->host_prompt_kind, "session-picker") == 0)
    draw_session_picker_overlay(h, cb);
  else if (h->svc && host_prompt_focused(h) &&
           strcmp(h->host_prompt_kind, "man-section") == 0)
    draw_man_section_overlay(h, cb);
  else if (host_prompt_code_mounts_active(h) &&
           !host_prompt_panel_kind(h) && host_prompt_focused(h))
    draw_code_mounts_overlay(h, cb);
  else if (host_prompt_focused(h) && host_prompt_is_yesno(h->host_prompt_kind))
    draw_confirm_dialog_overlay(h, cb);
  else if (host_prompt_focused(h) && host_prompt_is_file_kind(h) &&
           !host_prompt_panel_kind(h))
    draw_file_prompt_overlay(h, cb);
  draw_status(h, cb);
  draw_window_controls(h, cb);
  /* Keep the focused pane's top focus bar above top-row chrome/overlays so
   * window-control/toolbar buttons extending onto the pane's first pixels do
   * not punch holes in the highlight. */
  draw_focused_pane_focus_chrome(h, cb);
  host_draw_hover_tooltip(h, cb);
  host_context_menu_draw(h, cb);
  host_visual_draw_selection(h, cb);
  host_visual_frame_end(h);
  ui_ms = now_ms() - sub_t0;
  draw_ms = now_ms() - draw_t0;
  log_t0 = now_ms();
  if (h->opt.quiet_log == 0 && h->opt.dev_log == 0) {
    host_log_modified_indicators(h);
    host_disk_popup_log_sync(h);
    host_log_modeline(h);
    host_log_output_footers(h);
    host_log_column_indicators(h);
    host_log_code_tokens(h);
    host_log_hover_tooltip(h, cb->w, cb->h);
  }
  log_ms = now_ms() - log_t0;
  sub_t0 = now_ms();
  host_syntax_pass_end(h);
  if (direct) {
    host_ink_recompute(h, cb);
    /* Capture the chosen buffer's busy-catch-up diagnostics before clearing
     * the accumulated bands the direct render just painted. */
    h->frame_catchup_full = b->missed_full;
    h->frame_catchup_bands = b->missed_n;
    h->frame_catchup_rows = host_buf_missed_rows(b);
    b->pending_full = 0;
    b->pending_n = 0;
    b->missed_full = 0;
    b->missed_n = 0;
    b->clip_active = 0;
    b->n_clip = 0;
    h->canvas_valid = 1;
    h->scene_head = head;
    h->scene_rows_n = grid_rows;
    if (head != 0 && h->scene_rows && h->scene_tmp)
      memcpy(h->scene_rows, h->scene_tmp,
             (size_t)grid_rows * sizeof(*h->scene_rows));
    h->scene_valid = head != 0 && h->scene_tmp != NULL;
  }
  else if (cb == &h->canvas) {
    host_ink_recompute(h, cb);
    /* Capture the chosen buffer's busy-catch-up diagnostics before the idle
     * sync below consumes and clears the missed counters. */
    h->frame_catchup_full = b->missed_full;
    h->frame_catchup_bands = b->missed_n;
    h->frame_catchup_rows = host_buf_missed_rows(b);
    host_copy_canvas_to_buffers(h, b, partial == 0, nbands, band_y0,
                                band_y1);
    if (!h->frame_full) {
      /* Damage must cover every row changed since this buffer was last
       * attached, not only the rows changed by this render: the other buffer
       * may have presented those missed rows in between. */
      if (b->pending_full) {
        h->frame_damage_full = 1;
      }
      else {
        h->frame_dirty_n = b->pending_n;
        for (i = 0; i < b->pending_n; i++) {
          h->frame_band_y0[i] = b->pending_y0[i];
          h->frame_band_y1[i] = b->pending_y1[i];
        }
      }
    }
    h->canvas_valid = 1;
    h->scene_head = head;
    h->scene_rows_n = grid_rows;
    if (head != 0 && h->scene_rows && h->scene_tmp)
      memcpy(h->scene_rows, h->scene_tmp,
             (size_t)grid_rows * sizeof(*h->scene_rows));
    h->scene_valid = head != 0 && h->scene_tmp != NULL;
  }
  sync_ms = now_ms() - sub_t0;
  if (h->windowed_on && h->opt.quiet_log == 0) {
    printf("info service_render missing=%d payload=%zu ms=%.3f "
           "scene_ms=%.3f draw_ms=%.3f prep_ms=%.3f fill_ms=%.3f "
           "pane_ms=%.3f ui_ms=%.3f log_ms=%.3f sync_ms=%.3f\n",
           h->window_missing_rows, h->window_render_payload,
           now_ms() - render_t0, scene_ms, draw_ms, prep_ms, fill_ms, pane_ms,
           ui_ms, log_ms, sync_ms);
  }
  h->redraw_partial_ok = 0;
}

int write_ppm(const ShmBuffer *b, const char *path) {
  FILE *f;
  unsigned char *row;
  int y;
  int x;

  f = fopen(path, "wb");
  if (!f) {
    fprintf(stderr, "host: cannot write %s: %s\n", path, strerror(errno));
    return -1;
  }
  fprintf(f, "P6\n%d %d\n255\n", b->w, b->h);
  row = malloc((size_t)b->w * 3);
  if (!row) {
    fclose(f);
    return -1;
  }
  for (y = 0; y < b->h; y++) {
    const unsigned char *src = b->data + (size_t)y * b->stride;

    for (x = 0; x < b->w; x++) {
      row[x * 3 + 0] = src[x * 4 + 2];
      row[x * 3 + 1] = src[x * 4 + 1];
      row[x * 3 + 2] = src[x * 4 + 0];
    }
    fwrite(row, 1, (size_t)b->w * 3, f);
  }
  free(row);
  fclose(f);
  return 0;
}


/* ---------- Todo 173 native Test Buf rich-section helpers ---------- */

static int tb_strw(const char *s) {
  return s && s[0] ? display_width_segment(s, strlen(s), NULL) : 0;
}

static int tb_box_x_for(int content_cols) {
  return content_cols >= 10 ? 2 : 0;
}

void host_test_buf_box_default(int content_cols, int *w, int *h) {
  int maxw;

  if (content_cols < 1)
    content_cols = 1;
  maxw = content_cols - 4;
  if (maxw > HOST_TEST_BUF_RESIZE_DEFAULT_W)
    maxw = HOST_TEST_BUF_RESIZE_DEFAULT_W;
  if (maxw < HOST_TEST_BUF_RESIZE_MIN_W) {
    maxw = content_cols - 2;
    if (maxw < 4)
      maxw = content_cols;
  }
  if (w)
    *w = maxw > 0 ? maxw : 1;
  if (h)
    *h = HOST_TEST_BUF_RESIZE_DEFAULT_H;
}

const char *host_test_buf_target_name(int kind) {
  switch (kind) {
  case HOST_TEST_BUF_TARGET_INTRO_SPLIT: return "intro-split";
  case HOST_TEST_BUF_TARGET_INTRO_TEST_BUF: return "intro-test-buf";
  case HOST_TEST_BUF_TARGET_INTRO_BUFFERS: return "intro-buffers";
  case HOST_TEST_BUF_TARGET_CIRCLE: return "circle";
  case HOST_TEST_BUF_TARGET_EMBEDDED_PANEL: return "embedded-panel";
  case HOST_TEST_BUF_TARGET_EMBEDDED_CODE: return "embedded-code";
  case HOST_TEST_BUF_TARGET_RESIZE_HANDLE: return "resize-handle";
  case HOST_TEST_BUF_TARGET_MOVE_BOX: return "move";
  case HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT: return "yell-words-light";
  case HOST_TEST_BUF_TARGET_YELL_WORDS_DARK: return "yell-words-dark";
  case HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT: return "yell-button-light";
  case HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK: return "yell-button-dark";
  case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT:
    return "split-control-light";
  case HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK:
    return "split-control-dark";
  case HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT: return "dir-icon-light";
  case HOST_TEST_BUF_TARGET_DIR_ICON_DARK: return "dir-icon-dark";
  case HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT: return "dir-nav-light";
  case HOST_TEST_BUF_TARGET_DIR_NAV_DARK: return "dir-nav-dark";
  case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT:
    return "dir-nav-root-light";
  case HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK: return "dir-nav-root-dark";
  default: return "none";
  }
}

/* Native Trich palette roles (the shared HostPalette registry), not legacy
 * Electron CSS custom-property names: a compact semantic summary of the
 * current theme surfaced by Test Buf's Palette card. */
static const char *const tb_native_palette_roles[HOST_TEST_BUF_SWATCH_ROWS] = {
  "background",       "status_bg",       "status_border",
  "prompt_bg",        "prompt_border",   "pane_divider",
  "pane_focus_border", "text_primary",   "text_dim",
  "text_emph",        "cursor",          "active_line",
  "active_line_dim",  "gutter_bg",       "gutter_fg",
  "gutter_active_fg", "dir_selected_bg", "selection_bg",
  "diff_add_bg",      "diff_del_bg",     "diff_replace_bg",
  "dir_dir",          "dir_file",        "dir_link",
  "syntax.plain",     "syntax.comment",  "syntax.keyword",
  "syntax.string",    "syntax.number",   "syntax.type",
  "syntax.function",  "syntax.constant", "syntax.error",
};

const char *host_test_buf_theme_name(const Host *h) {
  switch (host_theme_palette_id(h)) {
  case TRICH_PALETTE_SOLARIZED_DARK: return "Solarized Dark";
  case TRICH_PALETTE_SOLARIZED_LIGHT: return "Solarized Light";
  case TRICH_PALETTE_MODERN_DARK: return "Modern Dark";
  case TRICH_PALETTE_MODERN_LIGHT: return "Modern Light";
  case TRICH_PALETTE_GRUVBOX_DARK: return "Gruvbox Dark";
  case TRICH_PALETTE_GRUVBOX_LIGHT: return "Gruvbox Light";
  case TRICH_PALETTE_CATPPUCCIN_MOCHA: return "Catppuccin Mocha";
  case TRICH_PALETTE_CATPPUCCIN_LATTE: return "Catppuccin Latte";
  case TRICH_PALETTE_NORD_DARK: return "Nord Dark";
  case TRICH_PALETTE_NORD_LIGHT: return "Nord Light";
  case TRICH_PALETTE_TOKYO_NIGHT: return "Tokyo Night";
  case TRICH_PALETTE_TOKYO_DAY: return "Tokyo Day";
  case TRICH_PALETTE_KANAGAWA_WAVE: return "Kanagawa Wave";
  case TRICH_PALETTE_KANAGAWA_LOTUS: return "Kanagawa Lotus";
  case TRICH_PALETTE_EVERFOREST_DARK: return "Everforest Dark";
  case TRICH_PALETTE_EVERFOREST_LIGHT: return "Everforest Light";
  default: return "Solarized Dark";
  }
}

const char *host_test_buf_token_name(int index) {
  if (index >= 0 && index < HOST_TEST_BUF_SWATCH_ROWS)
    return tb_native_palette_roles[index];
  return "";
}

HostColor host_test_buf_token_color(const HostPalette *pal, int index) {
  HostColor fallback = { 0, 0, 0 };

  if (!pal)
    return fallback;
  switch (index) {
  case 0: return pal->background;
  case 1: return pal->status_bg;
  case 2: return pal->status_border;
  case 3: return pal->prompt_bg;
  case 4: return pal->prompt_border;
  case 5: return pal->pane_divider;
  case 6: return pal->pane_focus_border;
  case 7: return pal->text_primary;
  case 8: return pal->text_dim;
  case 9: return pal->text_emph;
  case 10: return pal->cursor;
  case 11: return pal->active_line;
  case 12: return pal->active_line_dim;
  case 13: return pal->gutter_bg;
  case 14: return pal->gutter_fg;
  case 15: return pal->gutter_active_fg;
  case 16: return pal->dir_selected_bg;
  case 17: return pal->selection_bg;
  case 18: return pal->diff_add_bg;
  case 19: return pal->diff_del_bg;
  case 20: return pal->diff_replace_bg;
  case 21: return pal->dir_dir;
  case 22: return pal->dir_file;
  case 23: return pal->dir_link;
  case 24: return pal->syntax[SYN_PLAIN];
  case 25: return pal->syntax[SYN_COMMENT];
  case 26: return pal->syntax[SYN_KEYWORD];
  case 27: return pal->syntax[SYN_STRING];
  case 28: return pal->syntax[SYN_NUMBER];
  case 29: return pal->syntax[SYN_TYPE];
  case 30: return pal->syntax[SYN_FUNCTION];
  case 31: return pal->syntax[SYN_CONSTANT];
  case 32: return pal->syntax[SYN_ERROR];
  default: return pal->text_primary;
  }
}

int host_test_buf_parse_picker(const char *text, HostColor *out) {
  const char *p;
  size_t n;
  int i;

  if (!out)
    return 0;
  out->r = 0;
  out->g = 0;
  out->b = 0;
  if (!text)
    return 0;
  while (*text == ' ' || *text == '\t')
    text++;
  if (*text != '#')
    return 0;
  p = text + 1;
  n = strlen(p);
  if (n > 0 && p[n - 1] == ';')
    n--;
  if (n == 3 && (p[0] == 'r' || p[0] == 'R') &&
      (p[1] == 'e' || p[1] == 'E') && (p[2] == 'd' || p[2] == 'D')) {
    out->r = 255;
    return 1;
  }
  if (n != 6)
    return 0;
  {
    unsigned int v = 0;

    for (i = 0; i < 6; i++) {
      char c = p[i];
      unsigned int d;

      if (c >= '0' && c <= '9')
        d = (unsigned int)(c - '0');
      else if (c >= 'a' && c <= 'f')
        d = (unsigned int)(c - 'a' + 10);
      else if (c >= 'A' && c <= 'F')
        d = (unsigned int)(c - 'A' + 10);
      else
        return 0;
      v = (v << 4) | d;
    }
    out->r = (unsigned char)((v >> 16) & 0xff);
    out->g = (unsigned char)((v >> 8) & 0xff);
    out->b = (unsigned char)(v & 0xff);
  }
  return 1;
}

static void tb_add_target(HostTestBufLayout *l, int kind, int section,
                          int row0, int row1, int col0, int col1) {
  HostTestBufTarget *t;

  if (!l || l->n_targets >= HOST_TEST_BUF_TARGET_MAX)
    return;
  if (col0 < 0)
    col0 = 0;
  if (col1 > l->content_cols)
    col1 = l->content_cols;
  if (col1 <= col0)
    return;
  t = &l->targets[l->n_targets++];
  memset(t, 0, sizeof(*t));
  t->kind = kind;
  t->section = section;
  t->row0 = row0;
  t->row1 = row1;
  t->col0 = col0;
  t->col1 = col1;
  snprintf(t->name, sizeof(t->name), "%s", host_test_buf_target_name(kind));
}

static void tb_add_design_targets(HostTestBufLayout *l, int panel_row,
                                  int text_x, int dark) {
  int r = panel_row;
  int prefix;
  int link_off;

  /* Line 0: "Text containing some words that you can click." */
  prefix = tb_strw("Text containing ");
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_YELL_WORDS_DARK
                     : HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT,
                8, r, r + 1, text_x + prefix, text_x + prefix + 10);
  /* Line 1: "A button: [yell]" */
  link_off = text_x + tb_strw("A button: ");
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK
                     : HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT,
                8, r + 1, r + 2, link_off, link_off + 6);
  /* Line 2: "A control: [split mini-panel]" */
  link_off = text_x + tb_strw("A control: ");
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK
                     : HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT,
                8, r + 2, r + 3, link_off, link_off + 12);
  /* Line 3: "An icon: [dir mini-panel]" */
  link_off = text_x + tb_strw("An icon: ");
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_DIR_ICON_DARK
                     : HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT,
                8, r + 3, r + 4, link_off, link_off + 8);
  /* Line 4: "Dir nav: Home / root" */
  link_off = text_x + tb_strw("Dir nav: ");
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_DIR_NAV_DARK
                     : HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT,
                8, r + 4, r + 5, link_off, link_off + 4);
  tb_add_target(l,
                dark ? HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK
                     : HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT,
                8, r + 4, r + 5, link_off + 7, link_off + 11);
}

void host_test_buf_layout_build(HostTestBufLayout *out, int content_cols,
                                int box_w, int box_h, int move_right) {
  HostTestBufLayout l;
  int row;
  int text_x;
  int panel_x;
  int panel_w;
  int alpha_cols;
  int grid_rows;
  int def_w = 0;
  int def_h = 0;

  if (!out)
    return;
  memset(&l, 0, sizeof(l));
  if (content_cols < 1)
    content_cols = 1;
  l.content_cols = content_cols;
  l.move_right = move_right ? 1 : 0;
  host_test_buf_box_default(content_cols, &def_w, &def_h);
  if (box_w <= 0)
    box_w = def_w;
  if (box_h <= 0)
    box_h = def_h;
  if (box_w < 4)
    box_w = 4;
  if (box_w > content_cols - 2 && content_cols > 6)
    box_w = content_cols - 2;
  if (box_w > content_cols)
    box_w = content_cols;
  if (box_h < 2)
    box_h = 2;
  if (box_h > HOST_TEST_BUF_RESIZE_MAX_H)
    box_h = HOST_TEST_BUF_RESIZE_MAX_H;
  l.box_w = box_w;
  l.box_h = box_h;

  row = 1;

  /* 1. Bordered intro/list. */
  l.intro_row = row;
  l.intro_h = 7;
  text_x = content_cols >= 8 ? 3 : 1;
  tb_add_target(&l, HOST_TEST_BUF_TARGET_INTRO_SPLIT, 1, row + 2,
                row + 3, text_x + 3, text_x + 3 + 17);
  tb_add_target(&l, HOST_TEST_BUF_TARGET_INTRO_TEST_BUF, 1, row + 4,
                row + 5, text_x + 11, text_x + 11 + 8);
  tb_add_target(&l, HOST_TEST_BUF_TARGET_INTRO_BUFFERS, 1, row + 5,
                row + 6, text_x + tb_strw("   You can look in the "),
                text_x + tb_strw("   You can look in the ") + 11);
  row += l.intro_h + 1;

  /* 2. Hover circle demo. */
  l.circle_row = row;
  l.circle_h = 3;
  tb_add_target(&l, HOST_TEST_BUF_TARGET_CIRCLE, 2, row, row + 3,
                content_cols > 5 ? content_cols - 5 : 0, content_cols);
  row += l.circle_h + 1;

  /* 3. Embedded native panels. */
  l.embedded_panel_row = row;
  l.embedded_panel_h = 3;
  tb_add_target(&l, HOST_TEST_BUF_TARGET_EMBEDDED_PANEL, 3, row, row + 3, 0,
                content_cols);
  row += l.embedded_panel_h;
  l.embedded_code_row = row;
  l.embedded_code_h = 5;
  tb_add_target(&l, HOST_TEST_BUF_TARGET_EMBEDDED_CODE, 4, row, row + 5, 0,
                content_cols);
  row += l.embedded_code_h + 1;

  /* 4. Resizable view-state box. */
  l.resize_row = row;
  l.resize_h = box_h;
  {
    int bx = tb_box_x_for(content_cols);
    int handle_w = box_w >= 4 ? 2 : 1;

    if (bx + box_w > content_cols)
      box_w = content_cols - bx;
    if (box_w < 1)
      box_w = 1;
    l.box_w = box_w;
    tb_add_target(&l, HOST_TEST_BUF_TARGET_RESIZE_HANDLE, 5,
                  row + box_h - 1, row + box_h,
                  bx + box_w - handle_w, bx + box_w);
  }
  row += l.resize_h + 1;

  /* 5. Click-to-change move box. */
  l.move_row = row;
  l.move_h = 3;
  {
    int outer_w = content_cols - 4;
    int outer_x;
    int inner_w;

    if (outer_w > 44)
      outer_w = 44;
    if (outer_w < 8)
      outer_w = content_cols - 2 > 2 ? content_cols - 2 : content_cols;
    if (outer_w < 1)
      outer_w = 1;
    outer_x = (content_cols - outer_w) / 2;
    inner_w = outer_w - 4;
    if (inner_w > 20)
      inner_w = 20;
    if (inner_w < 8)
      inner_w = outer_w - 2 > 2 ? outer_w - 2 : outer_w;
    if (inner_w < 1)
      inner_w = 1;
    {
      int inner_x = outer_x +
                    (l.move_right ? outer_w - 2 - inner_w : 2);

      if (inner_x < 0)
        inner_x = 0;
      if (inner_x + inner_w > content_cols)
        inner_w = content_cols - inner_x;
      if (inner_w < 1)
        inner_w = 1;
      tb_add_target(&l, HOST_TEST_BUF_TARGET_MOVE_BOX, 6, row + 1,
                    row + 2, inner_x, inner_x + inner_w);
    }
  }
  row += l.move_h + 1;

  /* 6. Thinking icons. */
  l.icons_row = row;
  l.icons_h = 4;
  row += l.icons_h + 1;

  /* 7. Design section: heading/rule, light + dark panels, swatches. */
  l.design_row = row;
  panel_x = content_cols >= 8 ? 2 : 0;
  panel_w = content_cols - panel_x * 2;
  if (panel_w < 4)
    panel_w = content_cols;
  text_x = panel_x + (panel_w >= 12 ? 2 : 0);
  tb_add_design_targets(&l, l.design_row + 2, text_x, 0);
  tb_add_design_targets(&l, l.design_row + 8, text_x, 1);
  l.swatches_stacked = content_cols < 72;
  if (l.swatches_stacked)
    l.design_h = 14 + 1 + (1 + HOST_TEST_BUF_SWATCH_ROWS) * 3;
  else
    l.design_h = 14 + 2 + HOST_TEST_BUF_SWATCH_ROWS;
  row += l.design_h + 1;

  /* 8. Color Picker test lines. */
  l.picker_row = row;
  l.picker_h = 4;
  row += l.picker_h + 1;

  /* 9. Alphabet A-Z large cells with horizontal rules. */
  l.alpha_row = row;
  alpha_cols = content_cols / 4;
  if (alpha_cols < 1)
    alpha_cols = 1;
  if (alpha_cols > 13)
    alpha_cols = 13;
  grid_rows = ((26 + alpha_cols - 1) / alpha_cols) * 2;
  l.alpha_h = 3 + grid_rows;
  row += l.alpha_h + 1;

  /* 10. Centered The End. */
  l.end_row = row;
  l.end_h = 2;
  row += l.end_h;
  l.total_rows = row;

  *out = l;
}

const HostTestBufTarget *host_test_buf_target_at(
    const HostTestBufLayout *layout, int scroll, int row, int col) {
  int abs_row;
  int i;

  if (!layout || row < 0 || col < 0)
    return NULL;
  abs_row = scroll + row;
  for (i = 0; i < layout->n_targets; i++) {
    const HostTestBufTarget *t = &layout->targets[i];

    if (abs_row >= t->row0 && abs_row < t->row1 &&
        col >= t->col0 && col < t->col1)
      return t;
  }
  return NULL;
}

static const HostTestBufTarget *tb_find_target(
    const HostTestBufLayout *layout, int kind) {
  int i;

  if (!layout)
    return NULL;
  for (i = 0; i < layout->n_targets; i++)
    if (layout->targets[i].kind == kind)
      return &layout->targets[i];
  return NULL;
}

static void tb_fill(ShmBuffer *b, int x0, int y0, int x1, int y1,
                    HostColor c, int cx0, int cy0, int cx1, int cy1) {
  if (x0 < cx0)
    x0 = cx0;
  if (y0 < cy0)
    y0 = cy0;
  if (x1 > cx1)
    x1 = cx1;
  if (y1 > cy1)
    y1 = cy1;
  if (x1 <= x0 || y1 <= y0)
    return;
  if (x0 < 0)
    x0 = 0;
  if (y0 < 0)
    y0 = 0;
  if (x1 > b->w)
    x1 = b->w;
  if (y1 > b->h)
    y1 = b->h;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, c);
}

static void tb_box(ShmBuffer *b, int x0, int y0, int x1, int y1, int bw,
                   HostColor fill, HostColor border, int cx0, int cy0,
                   int cx1, int cy1) {
  if (x1 <= x0 || y1 <= y0)
    return;
  if (bw < 1)
    bw = 1;
  tb_fill(b, x0, y0, x1, y1, fill, cx0, cy0, cx1, cy1);
  tb_fill(b, x0, y0, x1, y0 + bw, border, cx0, cy0, cx1, cy1);
  tb_fill(b, x0, y1 - bw, x1, y1, border, cx0, cy0, cx1, cy1);
  tb_fill(b, x0, y0, x0 + bw, y1, border, cx0, cy0, cx1, cy1);
  tb_fill(b, x1 - bw, y0, x1, y1, border, cx0, cy0, cx1, cy1);
}

typedef struct {
  Host *h;
  ShmBuffer *b;
  const HostPalette *pal;
  const HostTestBufLayout *lay;
  const char *pane;
  int x0;
  int x1;
  int content_y0;
  int content_bottom;
  int content_rows;
  int scroll;
  int s;
  int focused;
} TB;

static int tb_col_x(const TB *c, int col) {
  return c->x0 + (int)llround((double)col * c->h->cell_w);
}

static int tb_row_y(const TB *c, int abs_row) {
  return c->content_y0 + (abs_row - c->scroll) * c->h->line_h;
}

static int tb_row_visible(const TB *c, int abs_row) {
  int y = tb_row_y(c, abs_row);

  return y + c->h->line_h > c->content_y0 && y < c->content_bottom;
}

static void tb_text_at(const TB *c, int col, int abs_row, const char *text,
                       HostColor color) {
  double pen_x;
  double baseline;
  int y;

  if (!text || !text[0] || !tb_row_visible(c, abs_row))
    return;
  y = tb_row_y(c, abs_row);
  pen_x = (double)tb_col_x(c, col);
  baseline = (double)y + (double)c->h->ascent_px;
  draw_text_run(c->h, c->b, text, strlen(text), pen_x, baseline, c->x0,
                c->content_y0, c->x1, c->content_bottom, color, 0);
}

static void tb_text_centered(const TB *c, int abs_row, const char *text,
                             HostColor color) {
  double w;
  double pen_x;
  double baseline;
  int y;

  if (!text || !text[0] || !tb_row_visible(c, abs_row))
    return;
  y = tb_row_y(c, abs_row);
  w = (double)tb_strw(text) * c->h->cell_w;
  pen_x = (double)c->x0 +
          ((double)(c->x1 - c->x0) - w) / 2.0;
  if (pen_x < (double)c->x0)
    pen_x = (double)c->x0;
  baseline = (double)y + (double)c->h->ascent_px;
  draw_text_run(c->h, c->b, text, strlen(text), pen_x, baseline, c->x0,
                c->content_y0, c->x1, c->content_bottom, color, 0);
}

static void tb_rule(const TB *c, int abs_row, int col0, int col1) {
  int y;

  if (!tb_row_visible(c, abs_row))
    return;
  y = tb_row_y(c, abs_row) + c->h->line_h / 2;
  tb_fill(c->b, tb_col_x(c, col0), y, tb_col_x(c, col1), y + c->s,
          c->pal->status_border, c->x0, c->content_y0, c->x1,
          c->content_bottom);
}

static int tb_hover_is(const Host *h, int kind, const char *pane) {
  if (!h || h->testbuf.hover_kind != kind)
    return 0;
  if (!pane)
    pane = "";
  return strcmp(h->testbuf.hover_pane, pane) == 0;
}

static void tb_circle_draw(ShmBuffer *b, int cx, int cy, int r,
                           HostColor color, int cx0, int cy0, int cx1,
                           int cy1) {
  int dy;

  if (r < 1)
    return;
  for (dy = -r; dy <= r; dy++) {
    double half = sqrt((double)(r * r - dy * dy));
    int x0 = cx - (int)half;
    int x1 = cx + (int)half + 1;

    tb_fill(b, x0, cy + dy, x1, cy + dy + 1, color, cx0, cy0, cx1, cy1);
  }
}

void host_test_buf_draw_icon(ShmBuffer *b, int kind, int x, int y, int size,
                             int scale, HostColor color, int clip_x0,
                             int clip_y0, int clip_x1, int clip_y1) {
  int t;
  int cx;
  int cy;
  int r;

  if (!b || size < 4 || scale < 1)
    return;
  t = 2 * scale;
  if (t > size / 5)
    t = size / 5;
  if (t < 1)
    t = 1;
  cx = x + size / 2;
  cy = y + size / 2;
  r = size / 2 - 1;
  if (r < 2)
    r = 2;
  switch (kind) {
  case HOST_TEST_BUF_ICON_THINKING_FULL: {
    int rr = r;
    int dot = t > 2 ? t : 2;

    if (rr > size / 2 - 1)
      rr = size / 2 - 1;
    tb_circle_draw(b, cx, cy, rr, color, clip_x0, clip_y0, clip_x1, clip_y1);
    tb_circle_draw(b, cx, cy, rr - t, color, clip_x0, clip_y0, clip_x1,
                   clip_y1);
    /* hollow ring: repaint interior with? we cannot erase; draw dots instead
     * with clipped ring segments by using two rings is not enough. Draw
     * three filled dots + outer ring segments as small blocks. */
    tb_fill(b, cx - rr - 1, cy - t, cx - rr + t - 1, cy + t, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx + rr - t + 1, cy - t, cx + rr + 1, cy + t, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx - t, cy - rr - 1, cx + t, cy - rr + t - 1, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx - t, cy + rr - t + 1, cx + t, cy + rr + 1, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    /* inner dots (keep away from ring) */
    if (size >= 12) {
      tb_fill(b, cx - dot, cy - dot, cx + dot, cy + dot, color, clip_x0,
              clip_y0, clip_x1, clip_y1);
      tb_fill(b, cx - size / 4 - dot / 2, cy - dot / 2,
              cx - size / 4 + dot / 2, cy + dot / 2, color, clip_x0,
              clip_y0, clip_x1, clip_y1);
      tb_fill(b, cx + size / 4 - dot / 2, cy - dot / 2,
              cx + size / 4 + dot / 2, cy + dot / 2, color, clip_x0,
              clip_y0, clip_x1, clip_y1);
    }
    break;
  }
  case HOST_TEST_BUF_ICON_THINKING_MID: {
    int rr = r;

    tb_fill(b, cx - rr, cy - rr, cx - rr + t, cy + rr, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx - rr, cy - rr, cx + rr, cy - rr + t, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx + rr - t, cy - rr, cx + rr, cy + rr / 2, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, cx - rr / 2, cy + rr - t, cx + rr, cy + rr, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    if (size >= 10)
      tb_fill(b, cx - size / 6, cy - size / 6, cx + size / 6, cy + size / 6,
              color, clip_x0, clip_y0, clip_x1, clip_y1);
    break;
  }
  case HOST_TEST_BUF_ICON_THINKING_ZEN: {
    int rr = r;

    /* concentric circle / zen mark */
    for (int dy = -rr; dy <= rr; dy++) {
      int yy = cy + dy;

      if (dy == -rr || dy == rr || dy == 0 ||
          (dy > -rr && dy < rr && (dy == -rr / 2 || dy == rr / 2))) {
        int x0 = cx - rr;
        int x1 = cx + rr + 1;

        if (dy == 0 || dy == -rr / 2 || dy == rr / 2) {
          x0 = cx - rr / 2;
          x1 = cx + rr / 2 + 1;
        }
        tb_fill(b, x0, yy, x1, yy + 1, color, clip_x0, clip_y0, clip_x1,
                clip_y1);
      }
    }
    tb_fill(b, cx - t, cy - rr, cx + t, cy + rr + 1, color, clip_x0, clip_y0,
            clip_x1, clip_y1);
    break;
  }
  case HOST_TEST_BUF_ICON_SPLIT:
    tb_fill(b, x, y, x + size, y + t, color, clip_x0, clip_y0, clip_x1,
            clip_y1);
    tb_fill(b, x, y + size - t, x + size, y + size, color, clip_x0, clip_y0,
            clip_x1, clip_y1);
    tb_fill(b, x, y, x + t, y + size, color, clip_x0, clip_y0, clip_x1,
            clip_y1);
    tb_fill(b, x + size - t, y, x + size, y + size, color, clip_x0, clip_y0,
            clip_x1, clip_y1);
    tb_fill(b, cx - t / 2, y, cx + (t + 1) / 2, y + size, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    break;
  case HOST_TEST_BUF_ICON_DIR: {
    int body_y = y + size / 4;
    int tab_w = size * 45 / 100;

    tb_fill(b, x + size / 12, y + size / 8, x + size / 12 + tab_w, body_y,
            color, clip_x0, clip_y0, clip_x1, clip_y1);
    tb_fill(b, x + size / 12, body_y, x + size - size / 12, body_y + t,
            color, clip_x0, clip_y0, clip_x1, clip_y1);
    tb_fill(b, x + size / 12, y + size - size / 8 - t,
            x + size - size / 12, y + size - size / 8, color, clip_x0,
            clip_y0, clip_x1, clip_y1);
    tb_fill(b, x + size / 12, body_y, x + size / 12 + t,
            y + size - size / 8, color, clip_x0, clip_y0, clip_x1, clip_y1);
    tb_fill(b, x + size - size / 12 - t, body_y, x + size - size / 12,
            y + size - size / 8, color, clip_x0, clip_y0, clip_x1, clip_y1);
    break;
  }
  case HOST_TEST_BUF_ICON_RESIZE: {
    int i;
    int step = size / 4;

    if (step < 1)
      step = 1;
    for (i = 0; i < 4; i++) {
      int off = i * step;

      tb_fill(b, x + size - off - t, y + size - t, x + size - off,
              y + size, color, clip_x0, clip_y0, clip_x1, clip_y1);
      tb_fill(b, x + size - t, y + size - off - t, x + size,
              y + size - off, color, clip_x0, clip_y0, clip_x1, clip_y1);
    }
    break;
  }
  default:
    break;
  }
}

static void tb_draw_intro(const TB *c) {
  int r = c->lay->intro_row;
  int bx = 1;
  int bx1 = c->lay->content_cols - 1;
  int text_x = c->lay->content_cols >= 8 ? 3 : 1;
  int bw = 2 * c->s;
  int top;
  int bot;

  if (bx1 <= bx)
    bx1 = bx + 1;
  top = tb_row_y(c, r);
  bot = tb_row_y(c, r + c->lay->intro_h);
  tb_box(c->b, tb_col_x(c, bx), top, tb_col_x(c, bx1), bot, bw,
         c->pal->background, c->pal->status_bg, c->x0, c->content_y0, c->x1,
         c->content_bottom);
  tb_text_at(c, text_x, r, "This is a Test Buf.", c->pal->text_emph);
  tb_text_at(c, text_x, r + 2, "1. ", c->pal->text_primary);
  {
    const HostTestBufTarget *t =
        tb_find_target(c->lay, HOST_TEST_BUF_TARGET_INTRO_SPLIT);

    if (t) {
      tb_text_at(c, t->col0, r + 2, "Splitting the pane", c->pal->dir_link);
      tb_text_at(c, t->col1, r + 2,
                 " shows the same buffer in both panes.",
                 c->pal->text_primary);
    }
    else
      tb_text_at(c, text_x + 3, r + 2,
                 "Splitting the pane shows the same buffer.",
                 c->pal->text_primary);
  }
  tb_text_at(c, text_x, r + 3,
             "2. Any change to the buffer in one pane should show in the "
             "other pane.",
             c->pal->text_primary);
  tb_text_at(c, text_x, r + 4, "3. Running ", c->pal->text_primary);
  {
    const HostTestBufTarget *t =
        tb_find_target(c->lay, HOST_TEST_BUF_TARGET_INTRO_TEST_BUF);

    if (t) {
      tb_text_at(c, t->col0, r + 4, "Test Buf", c->pal->dir_link);
      tb_text_at(c, t->col1, r + 4,
                 " again focuses this same host buffer.",
                 c->pal->text_primary);
    }
    else
      tb_text_at(c, text_x + 11, r + 4, "Test Buf again.",
                 c->pal->text_primary);
  }
  tb_text_at(c, text_x, r + 5, "   You can look in the ",
             c->pal->text_primary);
  {
    const HostTestBufTarget *t =
        tb_find_target(c->lay, HOST_TEST_BUF_TARGET_INTRO_BUFFERS);

    if (t) {
      tb_text_at(c, t->col0, r + 5, "buffer list", c->pal->dir_link);
      tb_text_at(c, t->col1, r + 5, " to confirm.", c->pal->text_primary);
    }
    else
      tb_text_at(c, text_x + 22, r + 5, "buffer list to confirm.",
                 c->pal->text_primary);
  }
}

static void tb_draw_circle(const TB *c) {
  int r = c->lay->circle_row;
  int cols = c->lay->content_cols;
  int text_x = cols >= 8 ? 3 : 1;
  int row_y;
  int diam;
  int cx;
  int cy;
  HostColor fill;
  HostColor border;

  tb_text_at(c, text_x, r + 1, "This is also a Test Buf.",
             c->pal->text_primary);
  row_y = tb_row_y(c, r);
  diam = (int)llround((double)c->h->line_h * 2.0);
  if ((double)diam > (double)4.0 * c->h->cell_w)
    diam = (int)llround(4.0 * c->h->cell_w);
  if (diam < 6)
    diam = 6;
  if (diam > c->h->line_h * 3)
    diam = c->h->line_h * 3;
  cx = tb_col_x(c, cols) - 2 * c->s - diam / 2;
  cy = row_y + (c->h->line_h * 3) / 2;
  if (tb_hover_is(c->h, HOST_TEST_BUF_TARGET_CIRCLE, c->pane))
    fill = c->pal->syntax[SYN_KEYWORD]; /* syntax2 hover */
  else
    fill = c->pal->syntax[SYN_STRING]; /* syntax3 fill */
  border = c->pal->text_primary;
  tb_circle_draw(c->b, cx, cy, diam / 2, border, c->x0, c->content_y0,
                 c->x1, c->content_bottom);
  tb_circle_draw(c->b, cx, cy, diam / 2 - (2 * c->s > 0 ? 2 * c->s : 1),
                 fill, c->x0, c->content_y0, c->x1, c->content_bottom);
}

static void tb_nested_panel_geom(const TB *c, int hrows, int *px, int *pw,
                                 int *py, int *ph) {
  int cols = c->lay->content_cols;
  int w = cols - 6;
  int x;

  if (w > 46)
    w = 46;
  if (w < 10)
    w = cols - 2;
  if (w < 1)
    w = 1;
  x = cols - 2 - w;
  if (x < 0)
    x = 0;
  if (x + w > cols)
    w = cols - x;
  *px = x;
  *pw = w;
  *py = 0;
  *ph = hrows;
}

static void tb_draw_nested(const TB *c) {
  const HostPalette *pal = c->pal;
  int r;
  int px, pw, dummy0, dummy1;
  int bw = 1 * c->s;

  /* Embedded panel (static native rich-content sample). */
  r = c->lay->embedded_panel_row;
  tb_nested_panel_geom(c, c->lay->embedded_panel_h, &px, &pw, &dummy0,
                       &dummy1);
  tb_box(c->b, tb_col_x(c, px), tb_row_y(c, r), tb_col_x(c, px + pw),
         tb_row_y(c, r + c->lay->embedded_panel_h), bw, pal->status_bg,
         pal->status_border, c->x0, c->content_y0, c->x1, c->content_bottom);
  tb_text_at(c, px + 1, r, "Embedded panel", pal->text_emph);
  tb_text_at(c, px + 1, r + 1, "Hello from an embedded panel",
             pal->text_primary);

  /* Embedded code (small syntax-highlighted sample). */
  r = c->lay->embedded_code_row;
  tb_nested_panel_geom(c, c->lay->embedded_code_h, &px, &pw, &dummy0,
                       &dummy1);
  tb_box(c->b, tb_col_x(c, px), tb_row_y(c, r), tb_col_x(c, px + pw),
         tb_row_y(c, r + c->lay->embedded_code_h), bw, pal->status_bg,
         pal->status_border, c->x0, c->content_y0, c->x1, c->content_bottom);
  tb_text_at(c, px + 1, r, "Embedded code", pal->text_emph);
  tb_text_at(c, px + 1, r + 1, "function", pal->syntax[SYN_KEYWORD]);
  tb_text_at(c, px + 1 + 9, r + 1, "hello() {", pal->text_primary);
  tb_text_at(c, px + 1, r + 2, "  console.log(", pal->text_primary);
  tb_text_at(c, px + 1 + 14, r + 2, "'hi'", pal->syntax[SYN_STRING]);
  tb_text_at(c, px + 1 + 18, r + 2, ")", pal->text_primary);
  tb_text_at(c, px + 1, r + 3, "}", pal->text_primary);
}

static void tb_draw_resize(const TB *c) {
  const HostPalette *pal = c->pal;
  int r = c->lay->resize_row;
  int bx = tb_box_x_for(c->lay->content_cols);
  int bw_cols = c->lay->box_w;
  int bh_rows = c->lay->box_h;
  int text_x = bx + (bw_cols >= 12 ? 2 : 1);
  int handle_cols = bw_cols >= 4 ? 2 : 1;
  int hx;
  int hy;
  int hs;

  if (bx + bw_cols > c->lay->content_cols)
    bw_cols = c->lay->content_cols - bx;
  if (bw_cols < 1)
    bw_cols = 1;
  tb_box(c->b, tb_col_x(c, bx), tb_row_y(c, r),
         tb_col_x(c, bx + bw_cols), tb_row_y(c, r + bh_rows), 1 * c->s,
         pal->status_bg, pal->status_border, c->x0, c->content_y0, c->x1,
         c->content_bottom);
  tb_text_at(c, text_x, r, "This can be resized.", pal->text_emph);
  if (bh_rows >= 2)
    tb_text_at(c, text_x, r + 1,
               "The size is view state (per pane), not buffer state.",
               pal->text_primary);
  if (bh_rows >= 3)
    tb_text_at(c, text_x, r + 2,
               "Each pane resizes independently; split clones pane size.",
               pal->text_primary);
  if (bh_rows >= 4)
    tb_text_at(c, text_x, r + 3, "Drag the bottom-right handle.",
               pal->text_dim);
  hx = tb_col_x(c, bx + bw_cols - handle_cols);
  hy = tb_row_y(c, r + bh_rows - 1);
  hs = c->h->line_h;
  if (hs < 6)
    hs = 6;
  if (hs > (int)llround((double)handle_cols * c->h->cell_w))
    hs = (int)llround((double)handle_cols * c->h->cell_w);
  if (hs >= 6)
    host_test_buf_draw_icon(c->b, HOST_TEST_BUF_ICON_RESIZE,
                            hx + (int)llround((double)handle_cols * c->h->cell_w) - hs,
                            hy + (c->h->line_h - hs) / 2, hs, c->s,
                            pal->text_primary, c->x0, c->content_y0, c->x1,
                            c->content_bottom);
}

static void tb_draw_move(const TB *c) {
  const HostPalette *pal = c->pal;
  int r = c->lay->move_row;
  int cols = c->lay->content_cols;
  int outer_w = cols - 4;
  int outer_x;
  int inner_w;
  int inner_x;
  int t;

  if (outer_w > 44)
    outer_w = 44;
  if (outer_w < 8)
    outer_w = cols - 2 > 2 ? cols - 2 : cols;
  if (outer_w < 1)
    outer_w = 1;
  outer_x = (cols - outer_w) / 2;
  inner_w = outer_w - 4;
  if (inner_w > 20)
    inner_w = 20;
  if (inner_w < 8)
    inner_w = outer_w - 2 > 2 ? outer_w - 2 : outer_w;
  if (inner_w < 1)
    inner_w = 1;
  inner_x = outer_x + (c->lay->move_right ? outer_w - 2 - inner_w : 2);
  if (inner_x < 0)
    inner_x = 0;
  if (inner_x + inner_w > cols)
    inner_w = cols - inner_x;
  if (inner_w < 1)
    inner_w = 1;

  tb_box(c->b, tb_col_x(c, outer_x), tb_row_y(c, r),
         tb_col_x(c, outer_x + outer_w), tb_row_y(c, r + 3), 1 * c->s,
         pal->status_bg, pal->status_border, c->x0, c->content_y0, c->x1,
         c->content_bottom);
  tb_box(c->b, tb_col_x(c, inner_x), tb_row_y(c, r + 1),
         tb_col_x(c, inner_x + inner_w), tb_row_y(c, r + 2), 1 * c->s,
         pal->background, pal->text_primary, c->x0, c->content_y0, c->x1,
         c->content_bottom);
  t = tb_strw("Click to change.");
  if (inner_w > t + 2) {
    tb_text_at(c, inner_x + 2, r + 1, "Click to change.", pal->text_primary);
  }
  else {
    tb_text_at(c, inner_x + 1, r + 1, "Click to change.",
               pal->text_primary);
  }
}

static void tb_draw_icons(const TB *c) {
  const HostPalette *pal = c->pal;
  int r = c->lay->icons_row;
  int cols = c->lay->content_cols;
  int y = tb_row_y(c, r + 1);
  int isz = c->h->line_h * 2 - 6 * c->s;
  int i;
  const char *labels = "Thinking full  \xc2\xb7  Thinking mid  \xc2\xb7  Zen";

  if (isz < 6)
    isz = 6;
  if (isz > 32 * c->s)
    isz = 32 * c->s;
  tb_text_centered(c, r, "Icons", pal->text_emph);
  for (i = 0; i < 3; i++) {
    int cx = tb_col_x(c, cols) - (int)llround((double)cols * c->h->cell_w);
    int x;

    /* Evenly spaced across content width using thirds. */
    {
      int third = (int)llround((double)cols * c->h->cell_w / 3.0);

      x = c->x0 + i * third + (third - isz) / 2;
    }
    if (x < c->x0)
      x = c->x0;
    (void)cx;
    host_test_buf_draw_icon(c->b,
                            i == 0 ? HOST_TEST_BUF_ICON_THINKING_FULL
                                   : (i == 1
                                          ? HOST_TEST_BUF_ICON_THINKING_MID
                                          : HOST_TEST_BUF_ICON_THINKING_ZEN),
                            x, y + (c->h->line_h * 2 - isz) / 2, isz, c->s,
                            i == 0 ? pal->syntax[SYN_KEYWORD]
                                   : (i == 1 ? pal->syntax[SYN_STRING]
                                             : pal->syntax[SYN_TYPE]),
                            c->x0, c->content_y0, c->x1, c->content_bottom);
  }
  if (c->h->line_h > 0)
    tb_text_centered(c, r + 3, labels, pal->text_dim);
}

static void tb_draw_design_panel(const TB *c, int panel_row, int dark) {
  const HostPalette *pal = c->pal;
  int cols = c->lay->content_cols;
  int panel_x = cols >= 8 ? 2 : 0;
  int panel_w = cols - panel_x * 2;
  int text_x;
  int bw = 1 * c->s;
  HostColor bg = dark ? pal->status_bg : pal->background;
  HostColor fg = pal->text_primary;
  HostColor panel_border = pal->status_border;
  HostColor link = pal->dir_link;
  const HostTestBufTarget *tw, *tb, *ts, *td, *tn, *tr;
  int r = panel_row;

  if (panel_w < 4)
    panel_w = cols;
  text_x = panel_x + (panel_w >= 12 ? 2 : 0);
  tb_fill(c->b, tb_col_x(c, panel_x), tb_row_y(c, r),
          tb_col_x(c, panel_x + panel_w), tb_row_y(c, r + 6), bg, c->x0,
          c->content_y0, c->x1, c->content_bottom);
  tb_box(c->b, tb_col_x(c, panel_x), tb_row_y(c, r),
         tb_col_x(c, panel_x + panel_w), tb_row_y(c, r + 6), bw, bg,
         panel_border, c->x0, c->content_y0, c->x1, c->content_bottom);

  tw = tb_find_target(c->lay, dark ? HOST_TEST_BUF_TARGET_YELL_WORDS_DARK
                                   : HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT);
  tb = tb_find_target(c->lay, dark ? HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK
                                   : HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT);
  ts = tb_find_target(c->lay, dark ? HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK
                                   : HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT);
  td = tb_find_target(c->lay, dark ? HOST_TEST_BUF_TARGET_DIR_ICON_DARK
                                   : HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT);
  tn = tb_find_target(c->lay, dark ? HOST_TEST_BUF_TARGET_DIR_NAV_DARK
                                   : HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT);
  tr = tb_find_target(c->lay,
                      dark ? HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK
                           : HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT);

  /* Line 0 */
  if (tw) {
    tb_text_at(c, text_x, r, "Text containing ", fg);
    tb_text_at(c, tw->col0, r, "some words", link);
    tb_text_at(c, tw->col1, r, " that you can click.", fg);
  }
  else
    tb_text_at(c, text_x, r, "Text containing some words that you can click.",
               fg);

  /* Line 1: button */
  tb_text_at(c, text_x, r + 1, "A button: ", fg);
  if (tb) {
    HostColor bfill = dark ? pal->background : pal->status_bg;
    HostColor bborder = dark ? pal->text_primary : pal->status_border;

    tb_box(c->b, tb_col_x(c, tb->col0), tb_row_y(c, r + 1),
           tb_col_x(c, tb->col1), tb_row_y(c, r + 2), bw, bfill, bborder,
           c->x0, c->content_y0, c->x1, c->content_bottom);
    tb_text_at(c, tb->col0 + 1, r + 1, "yell", fg);
  }
  else
    tb_text_at(c, text_x + 10, r + 1, "yell", link);

  /* Line 2: control mini-panel with split icon */
  tb_text_at(c, text_x, r + 2, "A control: ", fg);
  if (ts) {
    HostColor mfill = dark ? pal->background : pal->status_bg;
    int ix = tb_col_x(c, ts->col0) + 1 * c->s;
    int isz = c->h->line_h - 4 * c->s;
    int iy;

    tb_box(c->b, tb_col_x(c, ts->col0), tb_row_y(c, r + 2),
           tb_col_x(c, ts->col1), tb_row_y(c, r + 3), bw, mfill,
           pal->status_border, c->x0, c->content_y0, c->x1,
           c->content_bottom);
    if (isz < 4)
      isz = 4;
    iy = tb_row_y(c, r + 2) + (c->h->line_h - isz) / 2;
    host_test_buf_draw_icon(c->b, HOST_TEST_BUF_ICON_SPLIT, ix, iy, isz,
                            c->s, fg, c->x0, c->content_y0, c->x1,
                            c->content_bottom);
    tb_text_at(c, ts->col0 + 3, r + 2, "split", fg);
  }

  /* Line 3: dir icon mini-panel */
  tb_text_at(c, text_x, r + 3, "An icon: ", fg);
  if (td) {
    HostColor mfill = dark ? pal->background : pal->status_bg;
    int ix = tb_col_x(c, td->col0) + 1 * c->s;
    int isz = c->h->line_h - 4 * c->s;
    int iy;

    tb_box(c->b, tb_col_x(c, td->col0), tb_row_y(c, r + 3),
           tb_col_x(c, td->col1), tb_row_y(c, r + 4), bw, mfill,
           pal->status_border, c->x0, c->content_y0, c->x1,
           c->content_bottom);
    if (isz < 4)
      isz = 4;
    iy = tb_row_y(c, r + 3) + (c->h->line_h - isz) / 2;
    host_test_buf_draw_icon(c->b, HOST_TEST_BUF_ICON_DIR, ix, iy, isz, c->s,
                            dark ? link : pal->dir_dir, c->x0,
                            c->content_y0, c->x1, c->content_bottom);
    tb_text_at(c, td->col0 + 3, r + 3, "Dir", fg);
  }

  /* Line 4: Dir nav (clickable dir segments) */
  tb_text_at(c, text_x, r + 4, "Dir nav: ", fg);
  if (tn && tr) {
    tb_text_at(c, tn->col0, r + 4, "Home", link);
    tb_text_at(c, tn->col1, r + 4, " /", pal->text_dim);
    tb_text_at(c, tr->col0, r + 4, "root", link);
  }

  /* Line 5: native emphasis text sample (Bred .bold equivalent = text_emph
   * colour; native keeps normal font weight so geometry stays stable). */
  tb_text_at(c, text_x, r + 5, "Emphasis: ", fg);
  tb_text_at(c, text_x + tb_strw("Emphasis: "), r + 5,
             "This is emph text.", pal->text_emph);
}

static void tb_swatch_hex(HostColor c, char out[8]) {
  snprintf(out, 8, "#%02x%02x%02x", (unsigned)c.r, (unsigned)c.g,
           (unsigned)c.b);
}

static void tb_draw_swatches(const TB *c) {
  const HostPalette *pal = c->pal;
  int cols = c->lay->content_cols;
  int sw_start = c->lay->design_row + 14;
  int i;
  int stacked = c->lay->swatches_stacked;
  char theme[96];

  snprintf(theme, sizeof(theme), "Palette: %s", host_test_buf_theme_name(c->h));
  tb_text_centered(c, sw_start, theme, pal->text_emph);

  if (stacked) {
    int g;
    const char *titles[3] = { "Role", "On background", "On fill" };

    for (g = 0; g < 3; g++) {
      int gh_row = sw_start + 1 + g * (1 + HOST_TEST_BUF_SWATCH_ROWS);
      HostColor bg = g == 2 ? pal->status_bg : pal->background;
      HostColor label = g == 2 ? pal->text_emph : pal->text_primary;

      if (g > 0) {
        tb_fill(c->b, tb_col_x(c, 0), tb_row_y(c, gh_row),
                tb_col_x(c, cols), tb_row_y(c, gh_row + 1 +
                                            HOST_TEST_BUF_SWATCH_ROWS),
                bg, c->x0, c->content_y0, c->x1, c->content_bottom);
      }
      tb_text_at(c, 1, gh_row, titles[g], pal->text_emph);
      for (i = 0; i < HOST_TEST_BUF_SWATCH_ROWS; i++) {
        int tr = gh_row + 1 + i;
        const char *name = host_test_buf_token_name(i);

        if (g == 0) {
          tb_text_at(c, 1, tr, name, label);
        }
        else {
          HostColor sc = host_test_buf_token_color(pal, i);
          char hex[8];
          int s_x = tb_col_x(c, 1);
          int s_y = tb_row_y(c, tr) + 2 * c->s;
          int s_w = (int)llround(3.0 * c->h->cell_w);
          int s_h = c->h->line_h - 4 * c->s;

          if (s_h < 2)
            s_h = 2;
          tb_swatch_hex(sc, hex);
          tb_fill(c->b, s_x, s_y, s_x + s_w, s_y + s_h, sc, c->x0,
                  c->content_y0, c->x1, c->content_bottom);
          tb_box(c->b, s_x, s_y, s_x + s_w, s_y + s_h, 1 * c->s, sc,
                 g == 2 ? pal->text_dim : pal->status_border, c->x0,
                 c->content_y0, c->x1, c->content_bottom);
          tb_text_at(c, 5, tr, hex, label);
        }
      }
    }
    return;
  }

  /* Three side-by-side columns: role name, swatch on background, swatch on
   * the status/fill surface, with exact #rrggbb values beside each swatch. */
  {
    int col_w = cols / 3;
    int col_x[3];
    int col_w_use[3];
    int sw_cols;
    const char *titles[3] = { "Role", "On background", "On fill" };

    if (col_w < 1)
      col_w = 1;
    col_x[0] = 0;
    col_x[1] = col_w;
    col_x[2] = col_w * 2;
    col_w_use[0] = col_w;
    col_w_use[1] = col_w;
    col_w_use[2] = cols - col_w * 2;
    if (col_w_use[2] < 1)
      col_w_use[2] = 1;
    sw_cols = col_w >= 12 ? 2 : 1;
    if (sw_cols > col_w_use[1] - 1)
      sw_cols = 1;
    for (i = 0; i < 3; i++)
      tb_text_at(c, col_x[i] + 1, sw_start + 1, titles[i],
                 i == 2 ? pal->text_emph : pal->text_dim);
    tb_fill(c->b, tb_col_x(c, col_x[2]), tb_row_y(c, sw_start + 1),
            tb_col_x(c, col_x[2] + col_w_use[2]),
            tb_row_y(c, sw_start + 2 + HOST_TEST_BUF_SWATCH_ROWS),
            pal->status_bg, c->x0, c->content_y0, c->x1, c->content_bottom);
    for (i = 0; i < HOST_TEST_BUF_SWATCH_ROWS; i++) {
      int tr = sw_start + 2 + i;
      const char *name = host_test_buf_token_name(i);
      HostColor sc = host_test_buf_token_color(pal, i);
      char hex[8];
      int j;

      tb_swatch_hex(sc, hex);
      tb_text_at(c, col_x[0] + 1, tr, name, pal->text_primary);
      for (j = 1; j < 3; j++) {
        int s_x = tb_col_x(c, col_x[j] + 1);
        int s_y = tb_row_y(c, tr) + 2 * c->s;
        int s_w = (int)llround((double)sw_cols * c->h->cell_w);
        int s_h = c->h->line_h - 4 * c->s;
        int label_col = col_x[j] + 1 + sw_cols + 1;
        HostColor label = j == 2 ? pal->text_emph : pal->text_primary;
        int lx0 = tb_col_x(c, col_x[j] + 1);
        int lx1 = tb_col_x(c, col_x[j] + col_w_use[j]);

        if (s_h < 2)
          s_h = 2;
        tb_fill(c->b, s_x, s_y, s_x + s_w, s_y + s_h, sc, c->x0,
                c->content_y0, c->x1, c->content_bottom);
        tb_box(c->b, s_x, s_y, s_x + s_w, s_y + s_h, 1 * c->s, sc,
               j == 2 ? pal->text_dim : pal->status_border, c->x0,
               c->content_y0, c->x1, c->content_bottom);
        if (label_col < col_x[j] + col_w_use[j] && tb_row_visible(c, tr)) {
          int yy = tb_row_y(c, tr);
          double baseline = (double)yy + (double)c->h->ascent_px;

          draw_text_run(c->h, c->b, hex, strlen(hex),
                        (double)tb_col_x(c, label_col), baseline, lx0,
                        c->content_y0, lx1, c->content_bottom, label, 0);
        }
      }
    }
  }
}

static void tb_draw_picker(const TB *c) {
  const HostPalette *pal = c->pal;
  int r = c->lay->picker_row;
  const char *lines[3] = { "#red;", "#FF0000;", "#ff0000;" };
  int i;

  tb_text_centered(c, r, "Color Picker", pal->text_emph);
  for (i = 0; i < 3; i++) {
    HostColor parsed = { 0, 0, 0 };
    int ok = host_test_buf_parse_picker(lines[i], &parsed);
    int row = r + 1 + i;
    int s_x = tb_col_x(c, 3);
    int s_y = tb_row_y(c, row) + 2 * c->s;
    int s_w = (int)llround(2.0 * c->h->cell_w);
    int s_h = c->h->line_h - 4 * c->s;

    if (s_h < 2)
      s_h = 2;
    if (ok && tb_row_visible(c, row)) {
      tb_fill(c->b, s_x, s_y, s_x + s_w, s_y + s_h, parsed, c->x0,
              c->content_y0, c->x1, c->content_bottom);
      tb_box(c->b, s_x, s_y, s_x + s_w, s_y + s_h, 1 * c->s, parsed,
             pal->status_border, c->x0, c->content_y0, c->x1,
             c->content_bottom);
    }
    tb_text_at(c, 6, row, lines[i], ok ? parsed : pal->text_primary);
  }
}

static void tb_draw_alpha(const TB *c) {
  const HostPalette *pal = c->pal;
  int r = c->lay->alpha_row;
  int cols = c->lay->content_cols;
  int alpha_cols = cols / 4;
  int i;

  if (alpha_cols < 1)
    alpha_cols = 1;
  if (alpha_cols > 13)
    alpha_cols = 13;
  tb_text_at(c, cols >= 8 ? 3 : 1, r,
             "Here's the alphabet to fill some space:", pal->text_primary);
  tb_rule(c, r + 1, 2, cols > 2 ? cols - 2 : cols);
  for (i = 0; i < 26; i++) {
    int cc = (i % alpha_cols) * 4;
    int rr = r + 2 + (i / alpha_cols) * 2;
    int cell_x0 = tb_col_x(c, cc);
    int cell_x1 = tb_col_x(c, cc + 4);
    int cell_y0 = tb_row_y(c, rr);
    int cell_y1 = cell_y0 + c->h->line_h * 2;
    char ch[2];

    ch[0] = (char)('A' + i);
    ch[1] = '\0';
    if (cell_y1 <= c->content_y0 || cell_y0 >= c->content_bottom)
      continue;
    tb_box(c->b, cell_x0 + c->s, cell_y0 + c->s, cell_x1 - c->s,
           cell_y1 - c->s, 1 * c->s,
           (i % 2) ? pal->status_bg : pal->background, pal->status_border,
           c->x0, c->content_y0, c->x1, c->content_bottom);
    {
      double scale = 1.7;
      double glyph_w = (double)c->h->cell_w * scale;
      double pen_x = (double)cell_x0 +
                     ((double)(cell_x1 - cell_x0) - glyph_w) / 2.0;
      double baseline = (double)cell_y0 + (double)c->h->line_h * 1.65;

      if (pen_x < (double)cell_x0)
        pen_x = (double)cell_x0;
      draw_text_run_scaled(c->h, c->b, ch, 1, pen_x, baseline, scale, 1,
                           c->x0, c->content_y0, c->x1, c->content_bottom,
                           pal->text_emph);
    }
  }
  {
    int grid_rows = ((26 + alpha_cols - 1) / alpha_cols) * 2;

    tb_rule(c, r + 2 + grid_rows, 2, cols > 2 ? cols - 2 : cols);
  }
}

static void tb_draw_end(const TB *c) {
  tb_text_centered(c, c->lay->end_row + 1, "The End.",
                   c->pal->text_emph);
}

void host_test_buf_draw_rich(Host *h, ShmBuffer *b,
                             const HostTestBufLayout *layout,
                             const char *pane_id, int x0, int y0, int x1,
                             int y1, int content_y0, int content_rows,
                             int scroll, int focused) {
  const HostPalette *pal;
  TB c;
  int content_bottom;

  if (!h || !b || !layout)
    return;
  pal = host_palette(h);
  if (!pal)
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0)
    return;
  memset(&c, 0, sizeof(c));
  c.h = h;
  c.b = b;
  c.pal = pal;
  c.lay = layout;
  c.pane = pane_id ? pane_id : "";
  c.x0 = x0;
  c.x1 = x1;
  c.content_y0 = content_y0;
  c.content_bottom = content_bottom;
  c.content_rows = content_rows;
  c.scroll = scroll;
  c.s = h->scale > 0 ? h->scale : 1;
  c.focused = focused;
  (void)y0;
  tb_draw_intro(&c);
  tb_draw_circle(&c);
  tb_draw_nested(&c);
  tb_draw_resize(&c);
  tb_draw_move(&c);
  tb_draw_icons(&c);
  /* Design heading/rule */
  tb_text_centered(&c, layout->design_row, "Design", pal->text_emph);
  tb_rule(&c, layout->design_row + 1, 2,
          layout->content_cols > 2 ? layout->content_cols - 2
                                   : layout->content_cols);
  tb_draw_design_panel(&c, layout->design_row + 2, 0);
  tb_draw_design_panel(&c, layout->design_row + 8, 1);
  tb_draw_swatches(&c);
  tb_draw_picker(&c);
  tb_draw_alpha(&c);
  tb_draw_end(&c);
}
