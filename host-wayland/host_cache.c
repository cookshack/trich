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
  uint32_t k = (uint32_t)c->entries[idx].glyph_id * 2654435761u ^
               (uint32_t)c->entries[idx].px * 2246822519u;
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
  c->bytes -= c->entries[best].bytes;
  c->count--;
  memset(&c->entries[best], 0, sizeof(c->entries[best]));
  c->free_stack[c->n_free++] = best;
}


const HostGlyphEntry *host_glyph_get_face(Host *h, FT_Face face,
                                                FT_UInt glyph_id, int px) {
  HostGlyphCache *c;
  uint32_t k;
  uintptr_t fp;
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
  fp = (uintptr_t)face;
  k = (uint32_t)glyph_id * 2654435761u ^ (uint32_t)px * 2246822519u ^
      (uint32_t)((fp >> 4) ^ (fp << 12));
  b = (int)(k & (HOST_GLYPH_BUCKETS - 1));
  for (idx = c->head[b]; idx != -1; idx = c->entries[idx].next) {
    e = &c->entries[idx];

    if (e->face == face && e->glyph_id == glyph_id && e->px == px) {
      e->stamp = ++c->clock;
      return e;
    }
  }
  if (FT_Set_Pixel_Sizes(face, 0, (FT_UInt)px) != 0)
    return NULL;
  if (FT_Load_Glyph(face, glyph_id, FT_LOAD_RENDER) != 0)
    return NULL;
  slot = face->glyph;
  bm = &slot->bitmap;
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
  int row;
  int col;

  if (!ge || ge->width <= 0 || ge->height <= 0 || !ge->cover)
    return;
  for (row = 0; row < ge->height; row++) {
    int py = origin_y + row;
    const unsigned char *src = ge->cover + (size_t)row * (size_t)ge->width;

    if (py < clip_y0 || py >= clip_y1)
      continue;
    for (col = 0; col < ge->width; col++) {
      unsigned char cover = src[col];
      int px;

      if (cover == 0)
        continue;
      px = origin_x + col;
      if (px < clip_x0 || px >= clip_x1)
        continue;
      buf_blend(b, px, py, cover, color.b, color.g, color.r);
      host_note_ink(h, b, px, py, is_buffer);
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


