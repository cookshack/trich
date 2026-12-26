/* Host-level visual text selection for non-editable/UI text.
 *
 * The renderer records every text run and opaque background fill it draws for
 * the current frame. A lazily built virtual document (lines of visible chars,
 * with clipped/occluded chars removed) maps screen coordinates to selectable
 * text and copy offsets. Editable service/core text keeps its existing byte
 * selection model; this layer covers Code transcripts, Dir/Processes/Man/VC,
 * prompts, pickers, modelines, status bar and other host-rendered UI text. */

#include "host_internal.h"
#include <stdlib.h>
#include <string.h>
#include <math.h>

typedef struct {
  int run;
  int text_off;
  int text_len;
  int x0, x1, y0, y1;
} VisualRawChar;

typedef struct {
  int run;
  double baseline;
  int x0;
  int order;
} VisualRunInfo;

typedef struct {
  int run; /* -1 = synthetic gap space */
  int flat_pos;
  int flat_len;
  int x0, x1, y0, y1;
} VisualDocChar;

typedef struct {
  int char_start, char_end;
  int flat_start, flat_end;
  int y0, y1;
  int min_x, max_x;
} VisualDocLine;

typedef struct {
  char *flat;
  int flat_len;
  int flat_cap;
  VisualDocChar *chars;
  int n_chars;
  int char_cap;
  VisualDocLine *lines;
  int n_lines;
  int line_cap;
} VisualDoc;

static int visual_grow(void **ptr, int *cap, int need, size_t item) {
  int next;
  void *np;

  if (need <= *cap)
    return 1;
  next = *cap > 0 ? *cap : 64;
  while (next < need) {
    if (next > (1 << 29))
      return 0;
    next *= 2;
  }
  np = realloc(*ptr, (size_t)next * item);
  if (!np)
    return 0;
  *ptr = np;
  *cap = next;
  return 1;
}

static int visual_text_ensure(Host *h, int extra) {
  int need; 
  char *np;
  int next;

  if (!h)
    return 0;
  need = h->visual_text_len + extra;
  if (need < 0 || need > HOST_VISUAL_TEXT_CAP)
    return 0;
  if (need <= h->visual_text_cap)
    return 1;
  next = h->visual_text_cap > 0 ? h->visual_text_cap : 16384;
  while (next < need)
    next *= 2;
  if (next > HOST_VISUAL_TEXT_CAP)
    next = HOST_VISUAL_TEXT_CAP;
  np = realloc(h->visual_text, (size_t)next);
  if (!np)
    return 0;
  h->visual_text = np;
  h->visual_text_cap = next;
  return 1;
}

static int visual_runs_ensure(Host *h, int need) {
  return h && visual_grow((void **)&h->visual_runs, &h->visual_run_cap,
                          need, sizeof(VisualTextRun));
}

static int visual_fills_ensure(Host *h, int need) {
  return h && visual_grow((void **)&h->visual_fills, &h->visual_fill_cap,
                          need, sizeof(VisualOccRect));
}

static int visual_cp_cols(uint32_t cp, int valid) {
  if (!valid)
    return 1;
  /* Bred's U+26A1 agent glyph renders with a one-cell monospace advance in
   * DejaVu Sans Mono even though the generic wide table says two. */
  if (cp == 0x26a1u)
    return 1;
  if (cp == '\t')
    return 8;
  return host_cp_display_width(cp, valid);
}

static int visual_text_cols(const char *text, size_t len) {
  size_t pos = 0;
  int cols = 0;
  int tab = 0;

  while (text && pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, len, pos, &cp, &valid);

    if (step < 1)
      step = 1;
    if (cp == '\t' && valid) {
      cols += 8 - (tab % 8);
      tab = cols;
    }
    else {
      int w = visual_cp_cols(cp, valid);

      if (w < 0)
        w = 0;
      cols += w;
      tab = cols;
    }
    pos += step;
  }
  return cols;
}

void host_visual_frame_begin(Host *h, int w, int hgt) {
  if (!h)
    return;
  if (h->visual_frame_w > 0 &&
      (h->visual_frame_w != w || h->visual_frame_h != hgt))
    host_visual_clear(h, "resize");
  h->visual_frame_w = w;
  h->visual_frame_h = hgt;
  h->visual_run_count = 0;
  h->visual_text_len = 0;
  h->visual_fill_count = 0;
  h->visual_order = 1;
  h->visual_collecting = 1;
}

void host_visual_frame_end(Host *h) {
  if (h)
    h->visual_collecting = 0;
}

void host_visual_note_fill(Host *h, ShmBuffer *b, int x0, int y0, int x1,
                           int y1) {
  VisualOccRect *f;

  if (!h || !h->visual_collecting || !b)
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
  if (h->visual_fill_count >= HOST_VISUAL_MAX_FILLS)
    return;
  if (!visual_fills_ensure(h, h->visual_fill_count + 1))
    return;
  f = &h->visual_fills[h->visual_fill_count++];
  f->x0 = x0;
  f->y0 = y0;
  f->x1 = x1;
  f->y1 = y1;
  f->order = ++h->visual_order;
}

void host_visual_note_run(Host *h, const char *text, size_t len, double pen_x,
                          double baseline, double scale, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1) {
  VisualTextRun *r;
  double cell;
  double end_x;
  int cols;
  int x0, x1, y0, y1;
  int cx0, cy0, cx1, cy1;
  int fw, fh;

  if (!h || !h->visual_collecting || !text || len == 0)
    return;
  if (h->visual_run_count >= HOST_VISUAL_MAX_RUNS)
    return;
  if (h->line_h < 1 || h->cell_w <= 0.0)
    return;
  if (scale < 0.25)
    scale = 0.25;
  fw = h->visual_frame_w > 0 ? h->visual_frame_w : h->width;
  fh = h->visual_frame_h > 0 ? h->visual_frame_h : h->height;
  if (fw <= 0 || fh <= 0)
    return;
  if (len > (size_t)HOST_VISUAL_TEXT_CAP ||
      !visual_text_ensure(h, (int)len))
    return;
  cols = visual_text_cols(text, len);
  if (cols < 1)
    return;
  cell = h->cell_w * scale;
  end_x = pen_x + (double)cols * cell;
  x0 = (int)floor(pen_x);
  x1 = (int)ceil(end_x);
  y0 = (int)floor(baseline - (double)h->ascent_px);
  y1 = y0 + h->line_h;
  cx0 = clip_x0 > 0 ? clip_x0 : 0;
  cy0 = clip_y0 > 0 ? clip_y0 : 0;
  cx1 = clip_x1 < fw ? clip_x1 : fw;
  cy1 = clip_y1 < fh ? clip_y1 : fh;
  if (cx1 <= cx0 || cy1 <= cy0)
    return;
  if (x1 <= cx0 || x0 >= cx1 || y1 <= cy0 || y0 >= cy1)
    return;
  if (!visual_runs_ensure(h, h->visual_run_count + 1))
    return;
  r = &h->visual_runs[h->visual_run_count++];
  memset(r, 0, sizeof(*r));
  r->x0 = x0;
  r->x1 = x1;
  r->y0 = y0;
  r->y1 = y1;
  r->clip_x0 = cx0;
  r->clip_y0 = cy0;
  r->clip_x1 = cx1;
  r->clip_y1 = cy1;
  r->pen_x = pen_x;
  r->baseline = baseline;
  r->scale = scale;
  r->order = ++h->visual_order;
  r->text_off = h->visual_text_len;
  r->text_len = (int)len;
  memcpy(h->visual_text + h->visual_text_len, text, len);
  h->visual_text_len += (int)len;
}

static int visual_fill_occludes(const Host *h, int order, double cx,
                                double cy) {
  int i;

  if (!h)
    return 0;
  for (i = 0; i < h->visual_fill_count; i++) {
    const VisualOccRect *f = &h->visual_fills[i];

    if (f->order <= order)
      continue;
    if (cx >= (double)f->x0 && cx < (double)f->x1 &&
        cy >= (double)f->y0 && cy < (double)f->y1)
      return 1;
  }
  return 0;
}

static int visual_doc_char_append(VisualDoc *doc, int run, int flat_pos,
                                  int flat_len, int x0, int x1, int y0, int y1) {
  VisualDocChar *c;

  if (!visual_grow((void **)&doc->chars, &doc->char_cap, doc->n_chars + 1,
                   sizeof(VisualDocChar)))
    return 0;
  c = &doc->chars[doc->n_chars++];
  c->run = run;
  c->flat_pos = flat_pos;
  c->flat_len = flat_len;
  c->x0 = x0;
  c->x1 = x1;
  c->y0 = y0;
  c->y1 = y1;
  return 1;
}

static int visual_doc_flat_append(VisualDoc *doc, const char *bytes, int len) {
  int need;

  if (len <= 0)
    return 1;
  need = doc->flat_len + len;
  if (need < 0 || need > HOST_VISUAL_TEXT_CAP)
    return 0;
  if (!visual_grow((void **)&doc->flat, &doc->flat_cap, need, 1))
    return 0;
  memcpy(doc->flat + doc->flat_len, bytes, (size_t)len);
  doc->flat_len = need;
  return 1;
}

static int visual_runinfo_cmp_baseline(const void *a, const void *b) {
  const VisualRunInfo *ra = a;
  const VisualRunInfo *rb = b;

  if (ra->baseline < rb->baseline)
    return -1;
  if (ra->baseline > rb->baseline)
    return 1;
  if (ra->x0 < rb->x0)
    return -1;
  if (ra->x0 > rb->x0)
    return 1;
  return ra->order - rb->order;
}

static int visual_runinfo_cmp_x(const void *a, const void *b) {
  const VisualRunInfo *ra = a;
  const VisualRunInfo *rb = b;

  if (ra->x0 < rb->x0)
    return -1;
  if (ra->x0 > rb->x0)
    return 1;
  if (ra->baseline < rb->baseline)
    return -1;
  if (ra->baseline > rb->baseline)
    return 1;
  return ra->order - rb->order;
}

static void visual_doc_free(VisualDoc *doc) {
  if (!doc)
    return;
  free(doc->flat);
  free(doc->chars);
  free(doc->lines);
  memset(doc, 0, sizeof(*doc));
}

/* Append visible chars of one run to the current line. Returns 1 if at least
 * one char/space was visible. */
static int visual_doc_add_run(Host *h, VisualDoc *doc, const VisualTextRun *r,
                              int *prev_end_x) {
  const char *text = h->visual_text + r->text_off;
  int len = r->text_len;
  int pos = 0;
  int tab_cols = 0;
  double pen = r->pen_x;
  double cell = h->cell_w * r->scale;
  int added = 0;
  int first_x = 0;
  int last_x = 0;

  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, (size_t)len, (size_t)pos, &cp,
                                   &valid);
    int w;
    double adv;
    double cpen;
    int x0, x1, y0, y1;
    int cx0, cy0, cx1, cy1;
    double center_x, center_y;

    if (step < 1)
      step = 1;
    if (pos + (int)step > len)
      step = (size_t)(len - pos);
    if (cp == '\t' && valid) {
      w = 8 - (tab_cols % 8);
      tab_cols += w;
    }
    else {
      w = visual_cp_cols(cp, valid);
      if (w < 0)
        w = 0;
      tab_cols += w;
    }
    adv = (double)w * cell;
    cpen = pen;
    pen += adv;
    if (w <= 0)
      adv = (double)h->cell_w * r->scale;
    x0 = (int)floor(cpen);
    x1 = (int)ceil(cpen + (adv > 0.0 ? adv : cell));
    if (x1 <= x0)
      x1 = x0 + 1;
    y0 = r->y0;
    y1 = r->y1;
    cx0 = x0 > r->clip_x0 ? x0 : r->clip_x0;
    cy0 = y0 > r->clip_y0 ? y0 : r->clip_y0;
    cx1 = x1 < r->clip_x1 ? x1 : r->clip_x1;
    cy1 = y1 < r->clip_y1 ? y1 : r->clip_y1;
    if (cx1 <= cx0 || cy1 <= cy0) {
      pos += (int)step;
      continue;
    }
    center_x = (double)(cx0 + cx1) * 0.5;
    center_y = (double)(cy0 + cy1) * 0.5;
    if (visual_fill_occludes(h, r->order, center_x, center_y)) {
      pos += (int)step;
      continue;
    }
    if (!added) {
      first_x = cx0;
      if (*prev_end_x > 0 && cx0 > *prev_end_x) {
        double gap = (double)(cx0 - *prev_end_x);
        double base = h->cell_w > 0.0 ? h->cell_w : 1.0;
        int spaces = (int)floor(gap / base + 0.5);
        int k;

        if (gap > base * 0.35 && spaces < 1)
          spaces = 1;
        if (spaces > 64)
          spaces = 64;
        if (gap > base * 0.35) {
          for (k = 0; k < spaces; k++) {
            int sx0 = *prev_end_x + (int)floor(gap * (double)k /
                                               (double)spaces);
            int sx1 = *prev_end_x + (int)ceil(gap * (double)(k + 1) /
                                               (double)spaces);
            int fpos = doc->flat_len;

            if (sx1 <= sx0)
              sx1 = sx0 + 1;
            if (!visual_doc_flat_append(doc, " ", 1))
              break;
            if (!visual_doc_char_append(doc, -1, fpos, 1, sx0, sx1,
                                        r->y0, r->y1))
              break;
            added = 1;
            last_x = sx1;
          }
        }
      }
    }
    {
      int fpos = doc->flat_len;

      if (!visual_doc_flat_append(doc, text + pos, (int)step))
        break;
      if (!visual_doc_char_append(doc, (int)(r - h->visual_runs), fpos,
                                  (int)step, cx0, cx1, cy0, cy1))
        break;
    }
    added = 1;
    last_x = cx1;
    if (*prev_end_x < last_x)
      *prev_end_x = last_x;
    pos += (int)step;
  }
  (void)first_x;
  return added;
}

static int visual_doc_build(Host *h, VisualDoc *doc) {
  VisualRunInfo *runs;
  int n = 0;
  int i;
  int start;
  int line_no = 0;

  if (!h || !doc)
    return 0;
  memset(doc, 0, sizeof(*doc));
  if (h->visual_run_count <= 0 || !h->visual_runs)
    return 0;
  runs = calloc((size_t)h->visual_run_count, sizeof(*runs));
  if (!runs)
    return 0;
  for (i = 0; i < h->visual_run_count; i++) {
    const VisualTextRun *r = &h->visual_runs[i];

    if (r->text_len <= 0)
      continue;
    runs[n].run = i;
    runs[n].baseline = r->baseline;
    runs[n].x0 = r->x0;
    runs[n].order = r->order;
    n++;
  }
  if (n <= 0) {
    free(runs);
    return 0;
  }
  qsort(runs, (size_t)n, sizeof(*runs), visual_runinfo_cmp_baseline);
  start = 0;
  while (start < n) {
    int end = start + 1;
    double base = runs[start].baseline;
    int line_char_start = doc->n_chars;
    int line_flat_start;
    int line_flat_end;
    int line_y0 = 1 << 30;
    int line_y1 = -(1 << 30);
    int line_min_x = 1 << 30;
    int line_max_x = -(1 << 30);
    int prev_end_x = -1;
    int j;

    while (end < n &&
           fabs(runs[end].baseline - base) <= (double)h->line_h * 0.55)
      end++;
    qsort(runs + start, (size_t)(end - start), sizeof(*runs),
          visual_runinfo_cmp_x);
    if (doc->n_lines > 0) {
      if (!visual_doc_flat_append(doc, "\n", 1)) {
        free(runs);
        visual_doc_free(doc);
        return 0;
      }
    }
    line_flat_start = doc->flat_len;
    for (j = start; j < end; j++) {
      const VisualTextRun *r = &h->visual_runs[runs[j].run];
      int before = doc->n_chars;

      if (!visual_doc_add_run(h, doc, r, &prev_end_x))
        continue;
      if (doc->n_chars > before) {
        if (r->y0 < line_y0)
          line_y0 = r->y0;
        if (r->y1 > line_y1)
          line_y1 = r->y1;
        if (doc->chars[before].x0 < line_min_x)
          line_min_x = doc->chars[before].x0;
        if (doc->chars[doc->n_chars - 1].x1 > line_max_x)
          line_max_x = doc->chars[doc->n_chars - 1].x1;
        /* min/max over chars already added for this run too. */
        {
          int k;

          for (k = before; k < doc->n_chars; k++) {
            if (doc->chars[k].x0 < line_min_x)
              line_min_x = doc->chars[k].x0;
            if (doc->chars[k].x1 > line_max_x)
              line_max_x = doc->chars[k].x1;
            if (doc->chars[k].y0 < line_y0)
              line_y0 = doc->chars[k].y0;
            if (doc->chars[k].y1 > line_y1)
              line_y1 = doc->chars[k].y1;
          }
        }
      }
    }
    line_flat_end = doc->flat_len;
    if (doc->n_chars > line_char_start &&
        visual_grow((void **)&doc->lines, &doc->line_cap, doc->n_lines + 1,
                    sizeof(VisualDocLine))) {
      VisualDocLine *ln = &doc->lines[doc->n_lines++];

      ln->char_start = line_char_start;
      ln->char_end = doc->n_chars;
      ln->flat_start = line_flat_start;
      ln->flat_end = line_flat_end;
      ln->y0 = line_y0;
      ln->y1 = line_y1;
      ln->min_x = line_min_x;
      ln->max_x = line_max_x;
      line_no++;
    }
    else if (doc->n_lines > 0 && line_flat_start > 0) {
      /* No visible chars on this line: drop the separator we just appended. */
      doc->flat_len = line_flat_start - 1;
    }
    start = end;
  }
  free(runs);
  (void)line_no;
  if (doc->n_lines <= 0) {
    visual_doc_free(doc);
    return 0;
  }
  return 1;
}

static int visual_doc_locate(const Host *h, const VisualDoc *doc, int px,
                             int py, int *out_flat, int *out_line) {
  int best = -1;
  int best_dist = 1 << 30;
  int i;

  (void)h;
  if (out_flat)
    *out_flat = 0;
  if (out_line)
    *out_line = 0;
  if (!doc || doc->n_lines <= 0)
    return 0;
  for (i = 0; i < doc->n_lines; i++) {
    const VisualDocLine *ln = &doc->lines[i];
    int dist = 0;

    if (py < ln->y0)
      dist = ln->y0 - py;
    else if (py >= ln->y1)
      dist = py - ln->y1 + 1;
    if (dist < best_dist) {
      best_dist = dist;
      best = i;
    }
  }
  if (best < 0)
    return 0;
  {
    const VisualDocLine *ln = &doc->lines[best];
    int flat = ln->flat_start;
    int k;

    if (ln->flat_end > ln->flat_start) {
      const VisualDocChar *first = &doc->chars[ln->char_start];
      const VisualDocChar *last = &doc->chars[ln->char_end - 1];

      if (px <= first->x0)
        flat = ln->flat_start;
      else if (px >= last->x1)
        flat = ln->flat_end;
      else {
        flat = ln->flat_end;
        for (k = ln->char_start; k < ln->char_end; k++) {
          const VisualDocChar *ch = &doc->chars[k];

          if (px < ch->x0 + (ch->x1 - ch->x0) / 2) {
            flat = ch->flat_pos;
            break;
          }
        }
      }
    }
    if (out_flat)
      *out_flat = flat;
    if (out_line)
      *out_line = best;
  }
  return 1;
}

static int visual_doc_range(Host *h, const VisualDoc *doc, int *out_lo,
                            int *out_hi) {
  int a = 0, b = 0;
  int s;
  const HostVisualSelection *v = &h->visual_sel;

  if (!h || !doc || !v->has_anchor)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  (void)s;
  if (!visual_doc_locate(h, doc, v->anchor_x, v->anchor_y, &a, NULL))
    return 0;
  if (!visual_doc_locate(h, doc, v->point_x, v->point_y, &b, NULL))
    return 0;
  if (a > b) {
    int t = a;
    a = b;
    b = t;
  }
  if (b > doc->flat_len)
    b = doc->flat_len;
  if (a > doc->flat_len)
    a = doc->flat_len;
  if (out_lo)
    *out_lo = a;
  if (out_hi)
    *out_hi = b;
  return 1;
}

void host_visual_draw_selection(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  VisualDoc doc;
  int lo = 0, hi = 0;
  int i;

  if (!h || !b || !h->visual_sel.active || !h->visual_sel.has_anchor)
    return;
  if (!visual_doc_build(h, &doc))
    return;
  if (!visual_doc_range(h, &doc, &lo, &hi) || hi <= lo) {
    visual_doc_free(&doc);
    return;
  }
  pal = host_palette(h);
  for (i = 0; i < doc.n_chars; i++) {
    const VisualDocChar *c = &doc.chars[i];
    int x, y;

    if (c->flat_pos >= hi || c->flat_pos + c->flat_len <= lo)
      continue;
    for (y = c->y0; y < c->y1; y++)
      for (x = c->x0; x < c->x1; x++)
        buf_blend(b, x, y, 150, pal->selection_bg.b, pal->selection_bg.g,
                  pal->selection_bg.r);
  }
  visual_doc_free(&doc);
}

int host_visual_selection_text(Host *h, char **out, size_t *outlen,
                               int *truncated, int *out_lines) {
  VisualDoc doc;
  int lo = 0, hi = 0;
  int len;
  char *copy;
  int lines = 1;
  int i;

  if (out)
    *out = NULL;
  if (outlen)
    *outlen = 0;
  if (truncated)
    *truncated = 0;
  if (out_lines)
    *out_lines = 0;
  if (!h || !h->visual_sel.active || !h->visual_sel.has_anchor)
    return 0;
  if (!visual_doc_build(h, &doc))
    return 0;
  if (!visual_doc_range(h, &doc, &lo, &hi) || hi <= lo) {
    visual_doc_free(&doc);
    return 0;
  }
  len = hi - lo;
  for (i = lo; i < hi; i++)
    if (doc.flat[i] == '\n')
      lines++;
  if (len > (int)HOST_CLIPBOARD_MAX_BYTES) {
    len = (int)HOST_CLIPBOARD_MAX_BYTES;
    while (len > 0 && (((unsigned char)doc.flat[lo + len]) & 0xc0) == 0x80)
      len--;
    if (truncated)
      *truncated = 1;
  }
  if (len <= 0 || !host_text_utf8_valid(doc.flat + lo, (size_t)len)) {
    visual_doc_free(&doc);
    return 0;
  }
  copy = malloc((size_t)len + 1);
  if (!copy) {
    visual_doc_free(&doc);
    return 0;
  }
  memcpy(copy, doc.flat + lo, (size_t)len);
  copy[len] = '\0';
  visual_doc_free(&doc);
  if (out)
    *out = copy;
  else
    free(copy);
  if (outlen)
    *outlen = (size_t)len;
  if (out_lines)
    *out_lines = lines;
  return 1;
}

static void visual_log_text_summary(Host *h, const char *action,
                                    const char *source, const char *reason) {
  char *text = NULL;
  size_t len = 0;
  int trunc = 0, lines = 0;
  char esc[256];

  if (!h)
    return;
  if (!host_visual_selection_text(h, &text, &len, &trunc, &lines)) {
    printf("info visual_selection action=%s source=%s reason=%s bytes=0 "
           "lines=0 no_mutation=1\n",
           action ? action : "select", source ? source : "pointer",
           reason ? reason : "empty");
    fflush(stdout);
    return;
  }
  log_escape_text_limit(text ? text : "", esc, sizeof(esc), 160);
  printf("info visual_selection action=%s source=%s reason=%s bytes=%zu "
         "lines=%d truncated=%d text=\"%s\"\n",
         action ? action : "select", source ? source : "pointer",
         reason ? reason : "drag", len, lines, trunc, esc);
  fflush(stdout);
  free(text);
}

int host_visual_copy_clipboard(Host *h, const char *source, const char *key) {
  char *text = NULL;
  size_t len = 0;
  int trunc = 0, lines = 0;
  int ok;

  if (!h || !h->visual_sel.active || !h->visual_sel.has_anchor)
    return 0;
  if (!host_visual_selection_text(h, &text, &len, &trunc, &lines) ||
      len == 0) {
    printf("info visual_selection action=copy source=%s key=%s ok=0 "
           "reason=empty no_mutation=1\n",
           source ? source : "key", key ? key : "");
    fflush(stdout);
    return 0;
  }
  ok = host_clipboard_prompt_set(h, text, len, "copy",
                                 source ? source : "key");
  {
    char esc[256];

    log_escape_text_limit(text, esc, sizeof(esc), 160);
    printf("info visual_selection action=copy source=%s key=%s ok=%d "
           "bytes=%zu lines=%d truncated=%d text=\"%s\"\n",
           source ? source : "key", key ? key : "", ok ? 1 : 0, len, lines,
           trunc, esc);
    fflush(stdout);
  }
  free(text);
  h->redraw_needed = 1;
  return ok ? 1 : 0;
}

void host_visual_cleanup(Host *h) {
  if (!h)
    return;
  free(h->visual_runs);
  free(h->visual_text);
  free(h->visual_fills);
  h->visual_runs = NULL;
  h->visual_text = NULL;
  h->visual_fills = NULL;
  h->visual_run_cap = 0;
  h->visual_run_count = 0;
  h->visual_text_cap = 0;
  h->visual_text_len = 0;
  h->visual_fill_cap = 0;
  h->visual_fill_count = 0;
  memset(&h->visual_sel, 0, sizeof(h->visual_sel));
}

int host_visual_active(const Host *h) {
  return h && h->visual_sel.active && h->visual_sel.has_anchor;
}

void host_visual_clear(Host *h, const char *reason) {
  int was;

  if (!h)
    return;
  was = h->visual_sel.active || h->visual_sel.dragging ||
        h->visual_sel.press_pending || h->visual_sel.has_anchor;
  memset(&h->visual_sel, 0, sizeof(h->visual_sel));
  if (was) {
    printf("info visual_selection action=clear reason=%s\n",
           reason ? reason : "clear");
    fflush(stdout);
    h->redraw_needed = 1;
  }
}

int host_visual_pointer_press(Host *h, uint32_t serial, int click_type,
                              int shift, double lx, double ly) {
  VisualDoc doc;
  int s;
  int px, py;
  int line = -1;
  int hit = 0;

  if (!h || h->visual_press_bypass)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  px = (int)floor(lx * (double)s);
  py = (int)floor(ly * (double)s);
  if (!visual_doc_build(h, &doc))
    return 0;
  for (line = 0; line < doc.n_lines; line++) {
    VisualDocLine *ln = &doc.lines[line];

    if (py >= ln->y0 && py < ln->y1 &&
        px >= ln->min_x - 2 && px <= ln->max_x + 2) {
      hit = 1;
      break;
    }
  }
  visual_doc_free(&doc);
  if (!hit)
    return 0;
  host_visual_clear(h, "new_selection");
  h->visual_sel.press_pending = 1;
  h->visual_sel.press_click_type = click_type;
  h->visual_sel.press_shift = shift;
  h->visual_sel.press_serial = serial;
  h->visual_sel.press_lx = lx;
  h->visual_sel.press_ly = ly;
  return 1;
}

int host_visual_pending_click(const Host *h) {
  return h && h->visual_sel.press_pending && !h->visual_sel.dragging;
}

void host_visual_take_pending_click(Host *h, uint32_t *serial, int *click_type,
                                    int *shift, double *lx, double *ly) {
  if (!h || !h->visual_sel.press_pending)
    return;
  if (serial)
    *serial = h->visual_sel.press_serial;
  if (click_type)
    *click_type = h->visual_sel.press_click_type;
  if (shift)
    *shift = h->visual_sel.press_shift;
  if (lx)
    *lx = h->visual_sel.press_lx;
  if (ly)
    *ly = h->visual_sel.press_ly;
  h->visual_sel.press_pending = 0;
}

void host_visual_cancel_pending(Host *h, const char *reason) {
  if (!h)
    return;
  if (h->visual_sel.press_pending) {
    h->visual_sel.press_pending = 0;
    printf("info visual_selection action=cancel_pending reason=%s\n",
           reason ? reason : "cancel");
    fflush(stdout);
  }
}

int host_visual_pointer_motion(Host *h, double lx, double ly) {
  HostVisualSelection *v;
  int s;
  int px, py;

  if (!h)
    return 0;
  v = &h->visual_sel;
  if (!v->press_pending && !v->dragging)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  px = (int)floor(lx * (double)s);
  py = (int)floor(ly * (double)s);
  if (v->press_pending) {
    double dx = lx - v->press_lx;
    double dy = ly - v->press_ly;

    if (dx * dx + dy * dy < 16.0)
      return 0;
    v->press_pending = 0;
    v->dragging = 1;
    v->active = 1;
    v->has_anchor = 1;
    v->anchor_x = (int)floor(v->press_lx * (double)s);
    v->anchor_y = (int)floor(v->press_ly * (double)s);
    v->point_x = px;
    v->point_y = py;
    printf("info visual_selection action=start source=pointer anchor=%d,%d "
           "point=%d,%d\n",
           v->anchor_x, v->anchor_y, v->point_x, v->point_y);
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (v->dragging) {
    if (v->point_x == px && v->point_y == py)
      return 1;
    v->point_x = px;
    v->point_y = py;
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

int host_visual_pointer_drag_finish(Host *h, const char *reason) {
  const HostVisualSelection *v;
  int s;
  int px, py;

  if (!h || !h->visual_sel.dragging)
    return 0;
  v = &h->visual_sel;
  s = h->scale > 0 ? h->scale : 1;
  px = (int)floor(h->pointer_x * (double)s);
  py = (int)floor(h->pointer_y * (double)s);
  h->visual_sel.point_x = px;
  h->visual_sel.point_y = py;
  h->visual_sel.dragging = 0;
  visual_log_text_summary(h, "select", "pointer", reason ? reason : "drag");
  if (h->keyboard_focused && !h->primary_sel_sync_pending)
    (void)host_primary_sync(h, "visual_selection_release");
  h->redraw_needed = 1;
  return 1;
}
