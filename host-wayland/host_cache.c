/* Renderer hot-path caches (todo 010): glyph alpha masks, expanded display
 * lines + cluster maps, shaped HarfBuzz runs, and shared ink accounting. */
#include "host_internal.h"

/* Expand tabs/controls exactly as before; optionally record for every expanded
 * byte the source byte it came from so glyph clusters can be mapped back to
 * source token spans without splitting HarfBuzz shaping. Tabs advance to
 * 8-column stops using display-cell widths. */
static char *expand_line_ex(const char *src, size_t len, int **out_map,
                            size_t *out_len) {
  char *out;
  int *map = NULL;
  size_t i = 0;
  size_t o = 0;
  int col = 0;

  if (len > (SIZE_MAX - 1) / TAB_WIDTH)
    return NULL;
  out = malloc(len * TAB_WIDTH + 1);
  if (!out)
    return NULL;
  if (out_map) {
    map = malloc((len * TAB_WIDTH + 1) * sizeof(int));
    if (!map) {
      free(out);
      return NULL;
    }
  }
  while (i < len) {
    unsigned char c = (unsigned char)src[i];

    if (c == '\t') {
      int spaces = TAB_WIDTH - (col % TAB_WIDTH);

      while (spaces-- > 0) {
        if (map)
          map[o] = (int)i;
        out[o++] = ' ';
        col++;
      }
      i++;
    }
    else if (c < 0x20 || c == 0x7f) {
      if (map)
        map[o] = (int)i;
      out[o++] = ' ';
      col++;
      i++;
    }
    else {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(src, len, i, &cp, &valid);
      int w = host_cp_display_width(cp, valid);
      size_t k;

      if (step < 1)
        step = 1;
      for (k = 0; k < step; k++) {
        if (map)
          map[o] = (int)(i + k);
        out[o++] = src[i + k];
      }
      col += w;
      i += step;
    }
  }
  out[o] = '\0';
  if (out_len)
    *out_len = o;
  if (out_map)
    *out_map = map;
  return out;
}



static char *expand_line_ex(const char *src, size_t len, int **out_map,
                            size_t *out_len);

/* ---------- renderer hot-path caches (todo 010) ---------- */

#define HOST_GLYPH_BUCKETS 1024
#define HOST_GLYPH_MAX 4096
#define HOST_GLYPH_MAX_BYTES ((size_t)16 * 1024 * 1024)
#define HOST_EXPAND_BUCKETS 512
#define HOST_EXPAND_MAX 2048
#define HOST_EXPAND_MAX_BYTES ((size_t)4 * 1024 * 1024)
#define HOST_SHAPE_BUCKETS 1024
#define HOST_SHAPE_MAX 4096
#define HOST_SHAPE_MAX_BYTES ((size_t)16 * 1024 * 1024)


static uint64_t host_cache_hash_bytes(const unsigned char *p, size_t len) {
  uint64_t h = 1469598103934665603ULL;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint32_t host_glyph_hash_key(FT_Face face, FT_UInt glyph_id, int px) {
  uintptr_t fp = (uintptr_t)face;

  return (uint32_t)glyph_id * 2654435761u ^ (uint32_t)px * 2246822519u ^
         (uint32_t)((fp >> 4) ^ (fp << 12));
}


static int host_glyph_cache_alloc(Host *h) {
  HostGlyphCache *c;
  int i;

  if (h->glyph_cache)
    return 1;
  c = calloc(1, sizeof(*c));
  if (!c)
    return 0;
  c->entries = calloc(HOST_GLYPH_MAX, sizeof(*c->entries));
  c->head = malloc(HOST_GLYPH_BUCKETS * sizeof(*c->head));
  c->free_stack = malloc(HOST_GLYPH_MAX * sizeof(*c->free_stack));
  if (!c->entries || !c->head || !c->free_stack) {
    free(c->entries);
    free(c->head);
    free(c->free_stack);
    free(c);
    return 0;
  }
  for (i = 0; i < HOST_GLYPH_BUCKETS; i++)
    c->head[i] = -1;
  for (i = 0; i < HOST_GLYPH_MAX; i++)
    c->free_stack[i] = HOST_GLYPH_MAX - 1 - i;
  c->n_free = HOST_GLYPH_MAX;
  h->glyph_cache = c;
  return 1;
}


void host_render_caches_clear(Host *h) {
  HostGlyphCache *gc;
  HostExpansionCache *ec;
  HostShapeCache *sc;
  int i;

  if (!h)
    return;
  gc = h->glyph_cache;
  if (gc) {
    for (i = 0; i < HOST_GLYPH_MAX; i++) {
      if (gc->entries[i].in_use) {
        free(gc->entries[i].cover);
        free(gc->entries[i].bgra);
        memset(&gc->entries[i], 0, sizeof(gc->entries[i]));
      }
    }
    for (i = 0; i < HOST_GLYPH_BUCKETS; i++)
      gc->head[i] = -1;
    for (i = 0; i < HOST_GLYPH_MAX; i++)
      gc->free_stack[i] = HOST_GLYPH_MAX - 1 - i;
    gc->n_free = HOST_GLYPH_MAX;
    gc->count = 0;
    gc->bytes = 0;
    gc->clock = 0;
  }
  ec = h->expand_cache;
  if (ec) {
    for (i = 0; i < HOST_EXPAND_MAX; i++) {
      if (ec->entries[i].in_use) {
        free(ec->entries[i].key);
        free(ec->entries[i].disp);
        free(ec->entries[i].map);
        memset(&ec->entries[i], 0, sizeof(ec->entries[i]));
      }
    }
    for (i = 0; i < HOST_EXPAND_BUCKETS; i++)
      ec->head[i] = -1;
    for (i = 0; i < HOST_EXPAND_MAX; i++)
      ec->free_stack[i] = HOST_EXPAND_MAX - 1 - i;
    ec->n_free = HOST_EXPAND_MAX;
    ec->count = 0;
    ec->bytes = 0;
    ec->clock = 0;
  }
  sc = h->shape_cache;
  if (sc) {
    for (i = 0; i < HOST_SHAPE_MAX; i++) {
      if (sc->entries[i].in_use) {
        free(sc->entries[i].key);
        free(sc->entries[i].infos);
        free(sc->entries[i].positions);
        memset(&sc->entries[i], 0, sizeof(sc->entries[i]));
      }
    }
    for (i = 0; i < HOST_SHAPE_BUCKETS; i++)
      sc->head[i] = -1;
    for (i = 0; i < HOST_SHAPE_MAX; i++)
      sc->free_stack[i] = HOST_SHAPE_MAX - 1 - i;
    sc->n_free = HOST_SHAPE_MAX;
    sc->count = 0;
    sc->bytes = 0;
    sc->clock = 0;
  }
}


void host_render_caches_free(Host *h) {
  if (!h)
    return;
  host_render_caches_clear(h);
  host_visual_cleanup(h);
  if (h->glyph_cache) {
    free(h->glyph_cache->entries);
    free(h->glyph_cache->head);
    free(h->glyph_cache->free_stack);
    free(h->glyph_cache);
    h->glyph_cache = NULL;
  }
  if (h->expand_cache) {
    free(h->expand_cache->entries);
    free(h->expand_cache->head);
    free(h->expand_cache->free_stack);
    free(h->expand_cache);
    h->expand_cache = NULL;
  }
  if (h->shape_cache) {
    free(h->shape_cache->entries);
    free(h->shape_cache->head);
    free(h->shape_cache->free_stack);
    free(h->shape_cache);
    h->shape_cache = NULL;
  }
}


static void host_glyph_unlink(HostGlyphCache *c, int idx) {
  uint32_t k = host_glyph_hash_key(c->entries[idx].face,
                                   c->entries[idx].glyph_id,
                                   c->entries[idx].px);
  int b = (int)(k & (HOST_GLYPH_BUCKETS - 1));
  int *p = &c->head[b];

  while (*p != -1) {
    if (*p == idx) {
      *p = c->entries[idx].next;
      return;
    }
    p = &c->entries[*p].next;
  }
}


static void host_glyph_evict_one(HostGlyphCache *c) {
  int best = -1;
  unsigned int oldest = ~0u;
  int i;

  for (i = 0; i < HOST_GLYPH_MAX; i++) {
    if (c->entries[i].in_use && c->entries[i].stamp <= oldest) {
      oldest = c->entries[i].stamp;
      best = i;
    }
  }
  if (best < 0)
    return;
  host_glyph_unlink(c, best);
  free(c->entries[best].cover);
  free(c->entries[best].bgra);
  c->bytes -= c->entries[best].bytes;
  c->count--;
  memset(&c->entries[best], 0, sizeof(c->entries[best]));
  c->free_stack[c->n_free++] = best;
}


static int host_face_prepare_px(FT_Face face, int px) {
  int best = 0;
  int i;
  double best_d = 1e30;

  if (!face || px < 1)
    return -1;
  if (FT_IS_SCALABLE(face)) {
    if (FT_Set_Pixel_Sizes(face, 0, (FT_UInt)px) != 0)
      return -1;
    return 0;
  }
  if (face->num_fixed_sizes <= 0)
    return FT_Set_Pixel_Sizes(face, 0, (FT_UInt)px) == 0 ? 0 : -1;
  for (i = 0; i < face->num_fixed_sizes; i++) {
    FT_Bitmap_Size *av = &face->available_sizes[i];
    double h = av->y_ppem > 0 ? (double)av->y_ppem / 64.0
                              : (double)av->height;
    double d = fabs(h - (double)px);

    if (d < best_d) {
      best_d = d;
      best = i;
    }
  }
  return FT_Select_Size(face, best) == 0 ? 0 : -1;
}


const HostGlyphEntry *host_glyph_get_face(Host *h, FT_Face face,
                                                FT_UInt glyph_id, int px) {
  HostGlyphCache *c;
  uint32_t k;
  int b;
  int idx;
  HostGlyphEntry *e;
  FT_GlyphSlot slot;
  FT_Bitmap *bm;
  size_t nbytes;
  size_t i;

  if (!h || !face || px < 1)
    return NULL;
  if (!host_glyph_cache_alloc(h))
    return NULL;
  c = h->glyph_cache;
  k = host_glyph_hash_key(face, glyph_id, px);
  b = (int)(k & (HOST_GLYPH_BUCKETS - 1));
  for (idx = c->head[b]; idx != -1; idx = c->entries[idx].next) {
    e = &c->entries[idx];

    if (e->face == face && e->glyph_id == glyph_id && e->px == px) {
      e->stamp = ++c->clock;
      return e;
    }
  }
  if (host_face_prepare_px(face, px) != 0)
    return NULL;
  if (FT_Load_Glyph(face, glyph_id, FT_LOAD_RENDER) != 0)
    return NULL;
  slot = face->glyph;
  bm = &slot->bitmap;
  if (bm->pixel_mode == FT_PIXEL_MODE_BGRA)
    return NULL;
  nbytes = sizeof(*e) + (size_t)bm->width * (size_t)bm->rows;
  while (c->n_free == 0 || (c->count > 0 &&
                            c->bytes + nbytes > HOST_GLYPH_MAX_BYTES))
    host_glyph_evict_one(c);
  if (c->n_free == 0)
    return NULL;
  idx = c->free_stack[--c->n_free];
  e = &c->entries[idx];
  memset(e, 0, sizeof(*e));
  e->face = face;
  e->glyph_id = glyph_id;
  e->px = px;
  e->width = (int)bm->width;
  e->height = (int)bm->rows;
  e->left = slot->bitmap_left;
  e->top = slot->bitmap_top;
  if (bm->width > 0 && bm->rows > 0) {
    e->cover = malloc((size_t)bm->width * (size_t)bm->rows);
    if (!e->cover) {
      c->free_stack[c->n_free++] = idx;
      return NULL;
    }
    for (i = 0; i < (size_t)bm->rows; i++) {
      const unsigned char *src;
      int src_row = bm->pitch < 0 ? (int)bm->rows - 1 - (int)i : (int)i;

      src = bm->buffer + (size_t)src_row * (size_t)llabs(bm->pitch);
      if (bm->pixel_mode == FT_PIXEL_MODE_MONO) {
        int col;

        for (col = 0; col < (int)bm->width; col++)
          e->cover[i * (size_t)bm->width + (size_t)col] =
              (src[col / 8] & (0x80 >> (col % 8))) ? 255 : 0;
      }
      else
        memcpy(e->cover + i * (size_t)bm->width, src, bm->width);
    }
  }
  e->bytes = nbytes;
  e->stamp = ++c->clock;
  e->in_use = 1;
  e->next = c->head[b];
  c->head[b] = idx;
  c->count++;
  c->bytes += nbytes;
  return e;
}


const HostGlyphEntry *host_glyph_get(Host *h, FT_UInt glyph_id,
                                            int px) {
  return host_glyph_get_face(h, h ? h->face : NULL, glyph_id, px);
}


/* Color bitmap glyphs (Noto Color Emoji CBDT/sbix etc): load the raw BGRA
 * strike, area-average it down into a square target box and cache it. The
 * stored pixels stay premultiplied BGRA as FreeType delivers them. */
const HostGlyphEntry *host_glyph_get_color(Host *h, FT_Face face,
                                           FT_UInt glyph_id, int target_px) {
  HostGlyphCache *c;
  uint32_t k;
  int b;
  int idx;
  HostGlyphEntry *e;
  FT_GlyphSlot slot;
  FT_Bitmap *bm;
  int bw;
  int bh;
  int out_w;
  int out_h;
  double scale;
  size_t nbytes;
  int oy;
  int ox;

  if (!h || !face || target_px < 1)
    return NULL;
  if (!host_glyph_cache_alloc(h))
    return NULL;
  c = h->glyph_cache;
  k = host_glyph_hash_key(face, glyph_id, target_px);
  b = (int)(k & (HOST_GLYPH_BUCKETS - 1));
  for (idx = c->head[b]; idx != -1; idx = c->entries[idx].next) {
    e = &c->entries[idx];

    if (e->face == face && e->glyph_id == glyph_id && e->px == target_px) {
      e->stamp = ++c->clock;
      return e;
    }
  }
  if (host_face_prepare_px(face, target_px) != 0)
    return NULL;
  if (FT_Load_Glyph(face, glyph_id, FT_LOAD_RENDER | FT_LOAD_COLOR) != 0)
    return NULL;
  slot = face->glyph;
  bm = &slot->bitmap;
  bw = (int)bm->width;
  bh = (int)bm->rows;
  if (bm->pixel_mode != FT_PIXEL_MODE_BGRA || bw <= 0 || bh <= 0 || !bm->buffer)
    return NULL;
  scale = (double)target_px / (double)bw;
  if ((double)target_px / (double)bh < scale)
    scale = (double)target_px / (double)bh;
  if (scale > 1.0)
    scale = 1.0;
  out_w = (int)llround((double)bw * scale);
  out_h = (int)llround((double)bh * scale);
  if (out_w < 1)
    out_w = 1;
  if (out_h < 1)
    out_h = 1;
  nbytes = sizeof(*e) + (size_t)out_w * (size_t)out_h * 4u;
  while (c->n_free == 0 || (c->count > 0 &&
                            c->bytes + nbytes > HOST_GLYPH_MAX_BYTES))
    host_glyph_evict_one(c);
  if (c->n_free == 0)
    return NULL;
  idx = c->free_stack[--c->n_free];
  e = &c->entries[idx];
  memset(e, 0, sizeof(*e));
  e->face = face;
  e->glyph_id = glyph_id;
  e->px = target_px;
  e->width = out_w;
  e->height = out_h;
  e->is_color = 1;
  e->bgra = malloc((size_t)out_w * (size_t)out_h * 4u);
  if (!e->bgra) {
    c->free_stack[c->n_free++] = idx;
    return NULL;
  }
  for (oy = 0; oy < out_h; oy++) {
    double sy0 = (double)oy * (double)bh / (double)out_h;
    double sy1 = (double)(oy + 1) * (double)bh / (double)out_h;
    int iy0 = (int)floor(sy0);
    int iy1 = (int)ceil(sy1);
    int sy;

    if (iy1 > bh)
      iy1 = bh;
    for (ox = 0; ox < out_w; ox++) {
      double sx0 = (double)ox * (double)bw / (double)out_w;
      double sx1 = (double)(ox + 1) * (double)bw / (double)out_w;
      int ix0 = (int)floor(sx0);
      int ix1 = (int)ceil(sx1);
      double sum[4] = { 0.0, 0.0, 0.0, 0.0 };
      double wsum = 0.0;
      int sx;
      unsigned char *dst = e->bgra +
                           ((size_t)oy * (size_t)out_w + (size_t)ox) * 4u;

      if (ix1 > bw)
        ix1 = bw;
      for (sy = iy0; sy < iy1; sy++) {
        double wy = fmin((double)(sy + 1), sy1) -
                    fmax((double)sy, sy0);
        int src_row = bm->pitch < 0 ? bh - 1 - sy : sy;
        const unsigned char *row =
            bm->buffer + (size_t)src_row * (size_t)llabs(bm->pitch);

        if (wy <= 0.0)
          continue;
        for (sx = ix0; sx < ix1; sx++) {
          double wx = fmin((double)(sx + 1), sx1) -
                      fmax((double)sx, sx0);
          const unsigned char *sp;
          double w;

          if (wx <= 0.0)
            continue;
          w = wx * wy;
          sp = row + (size_t)sx * 4u;
          sum[0] += (double)sp[0] * w;
          sum[1] += (double)sp[1] * w;
          sum[2] += (double)sp[2] * w;
          sum[3] += (double)sp[3] * w;
          wsum += w;
        }
      }
      if (wsum > 0.0) {
        int ch;

        for (ch = 0; ch < 4; ch++) {
          double v = sum[ch] / wsum;

          if (v < 0.0)
            v = 0.0;
          if (v > 255.0)
            v = 255.0;
          dst[ch] = (unsigned char)llround(v);
        }
      }
    }
  }
  e->bytes = nbytes;
  e->stamp = ++c->clock;
  e->in_use = 1;
  e->next = c->head[b];
  c->head[b] = idx;
  c->count++;
  c->bytes += nbytes;
  return e;
}


void host_blit_color_glyph(Host *h, ShmBuffer *b,
                           const HostGlyphEntry *ge, int origin_x,
                           int origin_y, int clip_x0, int clip_y0,
                           int clip_x1, int clip_y1, int is_buffer) {
  int row;
  int col;

  if (!b || !ge || !ge->is_color || !ge->bgra || ge->width <= 0 ||
      ge->height <= 0)
    return;
  for (row = 0; row < ge->height; row++) {
    int py = origin_y + row;
    const unsigned char *src =
        ge->bgra + (size_t)row * (size_t)ge->width * 4u;

    if (py < clip_y0 || py >= clip_y1 || py < 0 || py >= b->h)
      continue;
    if (b->clip_active && host_clip_y_ok(b, py) == 0)
      continue;
    for (col = 0; col < ge->width; col++) {
      const unsigned char *sp = src + (size_t)col * 4u;
      unsigned int a = sp[3];
      unsigned char *dp;
      int px = origin_x + col;

      if (a == 0 || px < clip_x0 || px >= clip_x1 || px < 0 || px >= b->w)
        continue;
      dp = b->data + (size_t)py * (size_t)b->stride + (size_t)px * 4u;
      {
        unsigned int v0 = (unsigned int)sp[0] +
                          ((unsigned int)dp[0] * (255u - a) + 127u) / 255u;
        unsigned int v1 = (unsigned int)sp[1] +
                          ((unsigned int)dp[1] * (255u - a) + 127u) / 255u;
        unsigned int v2 = (unsigned int)sp[2] +
                          ((unsigned int)dp[2] * (255u - a) + 127u) / 255u;

        dp[0] = (unsigned char)(v0 > 255u ? 255u : v0);
        dp[1] = (unsigned char)(v1 > 255u ? 255u : v1);
        dp[2] = (unsigned char)(v2 > 255u ? 255u : v2);
      }
      dp[3] = 0xff;
      host_note_ink(h, b, px, py, is_buffer);
    }
  }
}


void host_note_ink(Host *h, ShmBuffer *b, int px, int py,
                          int is_buffer) {
  HostInkRow *row;

  if (px < 0 || py < 0 || px >= b->w || py >= b->h)
    return;
  if (b->clip_active && host_clip_y_ok(b, py) == 0)
    return;
  if (h->ink_rows && py < h->ink_rows_n) {
    row = &h->ink_rows[py];
    row->ink++;
    if (px < row->ink_min_x)
      row->ink_min_x = px;
    if (px > row->ink_max_x)
      row->ink_max_x = px;
    if (is_buffer) {
      row->buffer_ink++;
      if (px < row->buffer_min_x)
        row->buffer_min_x = px;
      if (px > row->buffer_max_x)
        row->buffer_max_x = px;
    }
  }
  h->ink_pixels++;
  if (px < h->ink_min_x)
    h->ink_min_x = px;
  if (px > h->ink_max_x)
    h->ink_max_x = px;
  if (py < h->ink_min_y)
    h->ink_min_y = py;
  if (py > h->ink_max_y)
    h->ink_max_y = py;
  if (is_buffer) {
    h->buffer_ink_pixels++;
    if (px < h->buffer_ink_min_x)
      h->buffer_ink_min_x = px;
    if (px > h->buffer_ink_max_x)
      h->buffer_ink_max_x = px;
    if (py < h->buffer_ink_min_y)
      h->buffer_ink_min_y = py;
    if (py > h->buffer_ink_max_y)
      h->buffer_ink_max_y = py;
  }
}


void host_blit_glyph(Host *h, ShmBuffer *b,
                            const HostGlyphEntry *ge, int origin_x,
                            int origin_y, int clip_x0, int clip_y0,
                            int clip_x1, int clip_y1, HostColor color,
                            int is_buffer) {
  int x0;
  int x1;
  int y0;
  int y1;
  int py;
  unsigned int cb = color.b;
  unsigned int cg = color.g;
  unsigned int cr = color.r;

  if (!h || !b || !b->data || !ge || ge->width <= 0 || ge->height <= 0 ||
      !ge->cover)
    return;
  /* Clip the glyph rectangle once instead of checking bounds/clip bands and
   * calling buf_blend/host_note_ink for every covered pixel. Ink accounting
   * is aggregated per row with identical counts/min/max. */
  x0 = origin_x > clip_x0 ? origin_x : clip_x0;
  y0 = origin_y > clip_y0 ? origin_y : clip_y0;
  x1 = origin_x + ge->width;
  y1 = origin_y + ge->height;
  if (x1 > clip_x1)
    x1 = clip_x1;
  if (y1 > clip_y1)
    y1 = clip_y1;
  if (x0 < 0)
    x0 = 0;
  if (y0 < 0)
    y0 = 0;
  if (x1 > b->w)
    x1 = b->w;
  if (y1 > b->h)
    y1 = b->h;
  if (x0 >= x1 || y0 >= y1)
    return;
  for (py = y0; py < y1; py++) {
    const unsigned char *src = ge->cover +
        (size_t)(py - origin_y) * (size_t)ge->width + (size_t)(x0 - origin_x);
    unsigned char *dst = b->data + (size_t)py * (size_t)b->stride +
                         (size_t)x0 * 4u;
    int n = x1 - x0;
    int col;
    int row_ink = 0;
    int row_min = x1;
    int row_max = -1;

    if (b->clip_active && host_clip_y_ok(b, py) == 0)
      continue;
    for (col = 0; col < n; col++) {
      unsigned int a = src[col];
      unsigned char *p;

      if (a == 0)
        continue;
      p = dst + (size_t)col * 4u;
      {
        unsigned int inv = 255u - a;

        p[0] = (unsigned char)((p[0] * inv + cb * a) / 255u);
        p[1] = (unsigned char)((p[1] * inv + cg * a) / 255u);
        p[2] = (unsigned char)((p[2] * inv + cr * a) / 255u);
        p[3] = 0xff;
      }
      row_ink++;
      if (col < row_min)
        row_min = col;
      if (col > row_max)
        row_max = col;
    }
    if (row_ink <= 0)
      continue;
    {
      int px0 = x0 + row_min;
      int px1 = x0 + row_max;

      if (h->ink_rows && py < h->ink_rows_n) {
        HostInkRow *row = &h->ink_rows[py];

        row->ink += row_ink;
        if (px0 < row->ink_min_x)
          row->ink_min_x = px0;
        if (px1 > row->ink_max_x)
          row->ink_max_x = px1;
        if (is_buffer) {
          row->buffer_ink += row_ink;
          if (px0 < row->buffer_min_x)
            row->buffer_min_x = px0;
          if (px1 > row->buffer_max_x)
            row->buffer_max_x = px1;
        }
      }
      h->ink_pixels += row_ink;
      if (px0 < h->ink_min_x)
        h->ink_min_x = px0;
      if (px1 > h->ink_max_x)
        h->ink_max_x = px1;
      if (py < h->ink_min_y)
        h->ink_min_y = py;
      if (py > h->ink_max_y)
        h->ink_max_y = py;
      if (is_buffer) {
        h->buffer_ink_pixels += row_ink;
        if (px0 < h->buffer_ink_min_x)
          h->buffer_ink_min_x = px0;
        if (px1 > h->buffer_ink_max_x)
          h->buffer_ink_max_x = px1;
        if (py < h->buffer_ink_min_y)
          h->buffer_ink_min_y = py;
        if (py > h->buffer_ink_max_y)
          h->buffer_ink_max_y = py;
      }
    }
  }
}


static int host_expand_cache_alloc(Host *h) {
  HostExpansionCache *c;
  int i;

  if (h->expand_cache)
    return 1;
  c = calloc(1, sizeof(*c));
  if (!c)
    return 0;
  c->entries = calloc(HOST_EXPAND_MAX, sizeof(*c->entries));
  c->head = malloc(HOST_EXPAND_BUCKETS * sizeof(*c->head));
  c->free_stack = malloc(HOST_EXPAND_MAX * sizeof(*c->free_stack));
  if (!c->entries || !c->head || !c->free_stack) {
    free(c->entries);
    free(c->head);
    free(c->free_stack);
    free(c);
    return 0;
  }
  for (i = 0; i < HOST_EXPAND_BUCKETS; i++)
    c->head[i] = -1;
  for (i = 0; i < HOST_EXPAND_MAX; i++)
    c->free_stack[i] = HOST_EXPAND_MAX - 1 - i;
  c->n_free = HOST_EXPAND_MAX;
  h->expand_cache = c;
  return 1;
}


static void host_expand_unlink(HostExpansionCache *c, int idx) {
  int b = (int)(c->entries[idx].hash & (HOST_EXPAND_BUCKETS - 1));
  int *p = &c->head[b];

  while (*p != -1) {
    if (*p == idx) {
      *p = c->entries[idx].next;
      return;
    }
    p = &c->entries[*p].next;
  }
}


static void host_expand_evict_one(HostExpansionCache *c) {
  int best = -1;
  unsigned int oldest = ~0u;
  int i;

  for (i = 0; i < HOST_EXPAND_MAX; i++) {
    if (c->entries[i].in_use && c->entries[i].stamp <= oldest) {
      oldest = c->entries[i].stamp;
      best = i;
    }
  }
  if (best < 0)
    return;
  host_expand_unlink(c, best);
  free(c->entries[best].key);
  free(c->entries[best].disp);
  free(c->entries[best].map);
  c->bytes -= c->entries[best].bytes;
  c->count--;
  memset(&c->entries[best], 0, sizeof(c->entries[best]));
  c->free_stack[c->n_free++] = best;
}


const HostExpansionEntry *host_expand_get(Host *h, const char *src,
                                                 size_t len) {
  HostExpansionCache *c;
  uint64_t hash;
  int b;
  int idx;
  HostExpansionEntry *e;
  char *disp;
  int *map = NULL;
  size_t dlen = 0;
  size_t nbytes;

  if (!h)
    return NULL;
  if (!host_expand_cache_alloc(h))
    return NULL;
  c = h->expand_cache;
  hash = host_cache_hash_bytes((const unsigned char *)src, len);
  b = (int)(hash & (HOST_EXPAND_BUCKETS - 1));
  for (idx = c->head[b]; idx != -1; idx = c->entries[idx].next) {
    e = &c->entries[idx];

    if (e->hash == hash && e->key_len == len &&
        (len == 0 || memcmp(e->key, src, len) == 0)) {
      e->stamp = ++c->clock;
      return e;
    }
  }
  disp = expand_line_ex(src, len, &map, &dlen);
  if (!disp)
    return NULL;
  if (!map) {
    free(disp);
    return NULL;
  }
  nbytes = sizeof(*e) + len + dlen + 1 + (dlen + 1) * sizeof(int);
  while (c->n_free == 0 ||
         (c->count > 0 && c->bytes + nbytes > HOST_EXPAND_MAX_BYTES))
    host_expand_evict_one(c);
  if (c->n_free == 0) {
    free(disp);
    free(map);
    return NULL;
  }
  idx = c->free_stack[--c->n_free];
  e = &c->entries[idx];
  memset(e, 0, sizeof(*e));
  e->key = malloc(len + 1);
  if (!e->key) {
    free(disp);
    free(map);
    c->free_stack[c->n_free++] = idx;
    return NULL;
  }
  if (len)
    memcpy(e->key, src, len);
  e->key[len] = '\0';
  e->key_len = len;
  e->hash = hash;
  e->disp = disp;
  e->dlen = dlen;
  e->map = map;
  e->bytes = nbytes;
  e->stamp = ++c->clock;
  e->in_use = 1;
  e->next = c->head[b];
  c->head[b] = idx;
  c->count++;
  c->bytes += nbytes;
  return e;
}


static int host_shape_cache_alloc(Host *h) {
  HostShapeCache *c;
  int i;

  if (h->shape_cache)
    return 1;
  c = calloc(1, sizeof(*c));
  if (!c)
    return 0;
  c->entries = calloc(HOST_SHAPE_MAX, sizeof(*c->entries));
  c->head = malloc(HOST_SHAPE_BUCKETS * sizeof(*c->head));
  c->free_stack = malloc(HOST_SHAPE_MAX * sizeof(*c->free_stack));
  if (!c->entries || !c->head || !c->free_stack) {
    free(c->entries);
    free(c->head);
    free(c->free_stack);
    free(c);
    return 0;
  }
  for (i = 0; i < HOST_SHAPE_BUCKETS; i++)
    c->head[i] = -1;
  for (i = 0; i < HOST_SHAPE_MAX; i++)
    c->free_stack[i] = HOST_SHAPE_MAX - 1 - i;
  c->n_free = HOST_SHAPE_MAX;
  h->shape_cache = c;
  return 1;
}


static void host_shape_unlink(HostShapeCache *c, int idx) {
  int b = (int)(c->entries[idx].hash & (HOST_SHAPE_BUCKETS - 1));
  int *p = &c->head[b];

  while (*p != -1) {
    if (*p == idx) {
      *p = c->entries[idx].next;
      return;
    }
    p = &c->entries[*p].next;
  }
}


static void host_shape_evict_one(HostShapeCache *c) {
  int best = -1;
  unsigned int oldest = ~0u;
  int i;

  for (i = 0; i < HOST_SHAPE_MAX; i++) {
    if (c->entries[i].in_use && c->entries[i].stamp <= oldest) {
      oldest = c->entries[i].stamp;
      best = i;
    }
  }
  if (best < 0)
    return;
  host_shape_unlink(c, best);
  free(c->entries[best].key);
  free(c->entries[best].infos);
  free(c->entries[best].positions);
  c->bytes -= c->entries[best].bytes;
  c->count--;
  memset(&c->entries[best], 0, sizeof(c->entries[best]));
  c->free_stack[c->n_free++] = best;
}


int host_shape_get(Host *h, const char *text, size_t len,
                          const hb_glyph_info_t **out_infos,
                          const hb_glyph_position_t **out_positions,
                          unsigned int *out_count) {
  HostShapeCache *c;
  uint64_t hash;
  int b;
  int idx;
  HostShapeEntry *e;
  hb_glyph_info_t *infos;
  hb_glyph_position_t *positions;
  unsigned int count = 0;
  size_t nbytes;

  *out_infos = NULL;
  *out_positions = NULL;
  *out_count = 0;
  if (!h || !h->hb_font || !h->hb_buf)
    return 0;
  if (!host_shape_cache_alloc(h))
    return 0;
  c = h->shape_cache;
  hash = host_cache_hash_bytes((const unsigned char *)text, len);
  b = (int)(hash & (HOST_SHAPE_BUCKETS - 1));
  for (idx = c->head[b]; idx != -1; idx = c->entries[idx].next) {
    e = &c->entries[idx];

    if (e->hash == hash && e->key_len == len &&
        (len == 0 || memcmp(e->key, text, len) == 0)) {
      e->stamp = ++c->clock;
      *out_infos = e->infos;
      *out_positions = e->positions;
      *out_count = e->count;
      return 1;
    }
  }
  hb_buffer_clear_contents(h->hb_buf);
  hb_buffer_add_utf8(h->hb_buf, text, (int)len, 0, (int)len);
  hb_buffer_guess_segment_properties(h->hb_buf);
  hb_shape(h->hb_font, h->hb_buf, NULL, 0);
  infos = hb_buffer_get_glyph_infos(h->hb_buf, &count);
  positions = hb_buffer_get_glyph_positions(h->hb_buf, NULL);
  if (!positions)
    return 0;
  nbytes = sizeof(*e) + len +
           (size_t)count * (sizeof(*infos) + sizeof(*positions));
  while (c->n_free == 0 ||
         (c->count > 0 && c->bytes + nbytes > HOST_SHAPE_MAX_BYTES))
    host_shape_evict_one(c);
  if (c->n_free == 0)
    return 0;
  idx = c->free_stack[--c->n_free];
  e = &c->entries[idx];
  memset(e, 0, sizeof(*e));
  e->key = malloc(len + 1);
  if (!e->key) {
    c->free_stack[c->n_free++] = idx;
    return 0;
  }
  if (len)
    memcpy(e->key, text, len);
  e->key[len] = '\0';
  e->key_len = len;
  e->hash = hash;
  e->count = count;
  if (count > 0) {
    e->infos = malloc((size_t)count * sizeof(*infos));
    e->positions = malloc((size_t)count * sizeof(*positions));
    if (!e->infos || !e->positions) {
      free(e->key);
      free(e->infos);
      free(e->positions);
      memset(e, 0, sizeof(*e));
      c->free_stack[c->n_free++] = idx;
      return 0;
    }
    memcpy(e->infos, infos, (size_t)count * sizeof(*infos));
    memcpy(e->positions, positions, (size_t)count * sizeof(*positions));
  }
  e->bytes = nbytes;
  e->stamp = ++c->clock;
  e->in_use = 1;
  e->next = c->head[b];
  c->head[b] = idx;
  c->count++;
  c->bytes += nbytes;
  *out_infos = e->infos;
  *out_positions = e->positions;
  *out_count = e->count;
  return 1;
}


