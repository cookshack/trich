/* M0-T3 native host spike.
 *
 * Small disposable C host: X11 window (or a headless dummy surface), software
 * BGRA surface, fontconfig -> FreeType -> HarfBuzz shaped text, key handling,
 * staged startup timings. See FINDINGS.md.
 */
#define _POSIX_C_SOURCE 200809L

#include <errno.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <X11/keysym.h>
#include <fontconfig/fontconfig.h>
#include <ft2build.h>
#include FT_FREETYPE_H

#if defined(HAVE_HARFBUZZ) && HAVE_HARFBUZZ
#include <hb.h>
#include <hb-ft.h>
#else
/* The container has libharfbuzz.so.0 (runtime) but not libharfbuzz-dev.
 * These are the stable public ABI declarations for the few calls we use;
 * install libharfbuzz-dev and the Makefile switches to the real headers. */
typedef struct hb_buffer_t hb_buffer_t;
typedef struct hb_font_t hb_font_t;
typedef struct hb_glyph_info_t {
  uint32_t codepoint;
  uint32_t mask;
  uint32_t cluster;
  uint32_t var1;
  uint32_t var2;
} hb_glyph_info_t;
typedef struct hb_glyph_position_t {
  int32_t x_advance;
  int32_t y_advance;
  int32_t x_offset;
  int32_t y_offset;
  uint32_t var;
} hb_glyph_position_t;
hb_buffer_t *hb_buffer_create(void);
void hb_buffer_destroy(hb_buffer_t *buffer);
void hb_buffer_add_utf8(hb_buffer_t *buffer, const char *text, int text_length,
                        unsigned int item_offset, int item_length);
void hb_buffer_guess_segment_properties(hb_buffer_t *buffer);
hb_font_t *hb_ft_font_create(FT_Face face, void (*destroy)(void *));
void hb_font_destroy(hb_font_t *font);
void hb_font_get_scale(hb_font_t *font, int *x_scale, int *y_scale);
void hb_ft_font_set_load_flags(hb_font_t *font, int load_flags);
void hb_shape(hb_font_t *font, hb_buffer_t *buffer, const void *features,
              unsigned int num_features);
unsigned int hb_buffer_get_length(hb_buffer_t *buffer);
hb_glyph_info_t *hb_buffer_get_glyph_infos(hb_buffer_t *buffer,
                                           unsigned int *length);
hb_glyph_position_t *hb_buffer_get_glyph_positions(hb_buffer_t *buffer,
                                                   unsigned int *length);
#endif

typedef struct {
  int headless;
  int exit_after_ready;
  const char *text;
  const char *font_family;
  const char *ppm_path;
  int size_px;
  int width;
  int height;
} Options;

typedef struct {
  unsigned char *px;
  int w;
  int h;
  int stride;
} Surface;

typedef struct {
  double t0_ms; /* clock_gettime(CLOCK_MONOTONIC) at main() entry */
  double last_ms;
  int count;
} Timings;

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

static void timings_init(Timings *t) {
  t->t0_ms = now_ms();
  t->last_ms = 0.0;
  t->count = 0;
}

/* Record a stage mark as cumulative ms since main() entry and delta since the
 * previous mark. Dynamic-loader/lib loading happens before main; measure
 * exec->ready wall time externally (see FINDINGS.md). */
static void mark(Timings *t, const char *name) {
  double ms = now_ms() - t->t0_ms;
  double delta = t->count == 0 ? ms : ms - t->last_ms;

  t->last_ms = ms;
  t->count++;
  printf("stage %s ms=%.3f delta=%.3f\n", name, ms, delta);
  fflush(stdout);
}

static void usage(const char *argv0) {
  fprintf(stderr,
          "usage: %s [options]\n"
          "  --headless          use dummy surface instead of an X11 window\n"
          "  --exit-after-ready  present first frame and exit (benchmark mode)\n"
          "  --text STRING       line of text to shape (default: UTF-8 sample)\n"
          "  --font FAMILY       fontconfig family (default: \"DejaVu Sans Mono\")\n"
          "  --size PX           font pixel size (default: 16)\n"
          "  --width N --height N  surface size (default: 1200x800)\n"
          "  --ppm PATH          write the software surface as P6 PPM\n"
          "  --help              this message\n"
          "In interactive X11 mode any key press exits; the key is logged.\n",
          argv0);
}

static int parse_args(int argc, char **argv, Options *o) {
  int i;

  o->headless = 0;
  o->exit_after_ready = 0;
  o->text = "Trich native host \xe2\x80\x94 shaping ok 0123"; /* em dash UTF-8 */
  o->font_family = "DejaVu Sans Mono";
  o->ppm_path = NULL;
  o->size_px = 16;
  o->width = 1200;
  o->height = 800;

  for (i = 1; i < argc; i++) {
    if (strcmp(argv[i], "--headless") == 0)
      o->headless = 1;
    else if (strcmp(argv[i], "--exit-after-ready") == 0)
      o->exit_after_ready = 1;
    else if (strcmp(argv[i], "--help") == 0) {
      usage(argv[0]);
      exit(0);
    }
    else if (strcmp(argv[i], "--text") == 0 && i + 1 < argc)
      o->text = argv[++i];
    else if (strcmp(argv[i], "--font") == 0 && i + 1 < argc)
      o->font_family = argv[++i];
    else if (strcmp(argv[i], "--size") == 0 && i + 1 < argc)
      o->size_px = atoi(argv[++i]);
    else if (strcmp(argv[i], "--width") == 0 && i + 1 < argc)
      o->width = atoi(argv[++i]);
    else if (strcmp(argv[i], "--height") == 0 && i + 1 < argc)
      o->height = atoi(argv[++i]);
    else if (strcmp(argv[i], "--ppm") == 0 && i + 1 < argc)
      o->ppm_path = argv[++i];
    else {
      fprintf(stderr, "host: unknown or incomplete option: %s\n", argv[i]);
      usage(argv[0]);
      return -1;
    }
  }
  if (o->size_px < 6 || o->size_px > 128) {
    fprintf(stderr, "host: --size out of range (6..128)\n");
    return -1;
  }
  if (o->width < 64 || o->width > 4096 || o->height < 32 || o->height > 4096) {
    fprintf(stderr, "host: surface size out of range\n");
    return -1;
  }
  return 0;
}

static void surface_fill(Surface *s, unsigned char b, unsigned char g,
                         unsigned char r) {
  int y;
  int x;

  for (y = 0; y < s->h; y++) {
    unsigned char *row = s->px + (size_t)y * s->stride;
    for (x = 0; x < s->w; x++) {
      row[x * 4 + 0] = b;
      row[x * 4 + 1] = g;
      row[x * 4 + 2] = r;
      row[x * 4 + 3] = 0;
    }
  }
}

static void surface_blend(Surface *s, int x, int y, unsigned char cover,
                          unsigned char b, unsigned char g, unsigned char r) {
  unsigned char *p;
  int a;
  int ia;

  if (x < 0 || y < 0 || x >= s->w || y >= s->h || cover == 0)
    return;
  p = s->px + (size_t)y * s->stride + x * 4;
  a = cover;
  ia = 255 - a;
  p[0] = (unsigned char)((p[0] * ia + b * a) / 255);
  p[1] = (unsigned char)((p[1] * ia + g * a) / 255);
  p[2] = (unsigned char)((p[2] * ia + r * a) / 255);
}

static int write_ppm(const Surface *s, const char *path) {
  FILE *f;
  int y;
  int x;

  f = fopen(path, "wb");
  if (!f) {
    fprintf(stderr, "host: cannot write %s: %s\n", path, strerror(errno));
    return -1;
  }
  fprintf(f, "P6\n%d %d\n255\n", s->w, s->h);
  for (y = 0; y < s->h; y++) {
    const unsigned char *row = s->px + (size_t)y * s->stride;
    for (x = 0; x < s->w; x++) {
      unsigned char rgb[3];

      rgb[0] = row[x * 4 + 2];
      rgb[1] = row[x * 4 + 1];
      rgb[2] = row[x * 4 + 0];
      fwrite(rgb, 1, 3, f);
    }
  }
  fclose(f);
  return 0;
}

static void handle_key(const char *source, unsigned long keycode,
                       const char *name, const char *text) {
  printf("key source=%s keycode=%lu keysym_name=%s text=%s\n", source, keycode,
         name && name[0] ? name : "(none)",
         text && text[0] ? text : "(none)");
  fflush(stdout);
}

int main(int argc, char **argv) {
  Options opt;
  Timings tm;
  FcConfig *fc_cfg = NULL;
  FcPattern *fc_pat = NULL;
  FcPattern *fc_match = NULL;
  FcResult fc_result = FcResultNoMatch;
  FcChar8 *font_file = NULL;
  FT_Library ft = NULL;
  FT_Face face = NULL;
  hb_font_t *hb_font = NULL;
  hb_buffer_t *hb_buf = NULL;
  hb_glyph_info_t *glyphs = NULL;
  hb_glyph_position_t *positions = NULL;
  unsigned int glyph_count = 0;
  int hb_xscale = 0;
  int hb_yscale = 0;
  double units_to_px = 0.0;
  double advance_px = 0.0;
  Surface surface;
  Display *dpy = NULL;
  Window win = 0;
  GC gc = NULL;
  Atom wm_delete = None;
  XImage *image = NULL;
  unsigned char *ximage_owned = NULL;
  int mapped = 0;
  long ink_pixels = 0;
  int ink_min_x = 0;
  int ink_max_x = 0;
  int ink_min_y = 0;
  int ink_max_y = 0;
  int exit_code = 0;
  unsigned int i;
  int rc;

  memset(&surface, 0, sizeof(surface));
  timings_init(&tm);

  if (parse_args(argc, argv, &opt) != 0)
    return 2;

  /* Dynamic loader + shared library mapping already happened before main. */
  mark(&tm, "libs_loaded");

  /* fontconfig: load config/font DB and resolve the family to a file. */
  if (!FcInitLoadConfigAndFonts()) {
    fprintf(stderr, "host: fontconfig init failed\n");
    return 2;
  }
  fc_cfg = FcConfigGetCurrent();
  fc_pat = FcPatternCreate();
  if (!fc_pat)
    return 2;
  FcPatternAddString(fc_pat, FC_FAMILY, (const FcChar8 *)opt.font_family);
  FcConfigSubstitute(fc_cfg, fc_pat, FcMatchPattern);
  FcDefaultSubstitute(fc_pat);
  fc_match = FcFontMatch(fc_cfg, fc_pat, &fc_result);
  if (!fc_match ||
      FcPatternGetString(fc_match, FC_FILE, 0, &font_file) != FcResultMatch ||
      !font_file) {
    fprintf(stderr, "host: fontconfig could not resolve font '%s'\n",
            opt.font_family);
    return 2;
  }
  mark(&tm, "fontconfig");

  /* FreeType: init, open face, set pixel size. */
  if (FT_Init_FreeType(&ft) != 0) {
    fprintf(stderr, "host: FT_Init_FreeType failed\n");
    return 2;
  }
  if (FT_New_Face(ft, (const char *)font_file, 0, &face) != 0) {
    fprintf(stderr, "host: FT_New_Face failed for %s\n", font_file);
    return 2;
  }
  if (FT_Set_Pixel_Sizes(face, 0, (FT_UInt)opt.size_px) != 0) {
    fprintf(stderr, "host: FT_Set_Pixel_Sizes failed\n");
    return 2;
  }
  printf("info font_file=%s\n", font_file);
  mark(&tm, "freetype");

  /* HarfBuzz: shape one UTF-8 line against the FreeType face. */
  hb_font = hb_ft_font_create(face, NULL);
  if (!hb_font) {
    fprintf(stderr, "host: hb_ft_font_create failed\n");
    return 2;
  }
  hb_buf = hb_buffer_create();
  if (!hb_buf) {
    fprintf(stderr, "host: hb_buffer_create failed\n");
    return 2;
  }
  hb_buffer_add_utf8(hb_buf, opt.text, -1, 0, -1);
  hb_buffer_guess_segment_properties(hb_buf);
  hb_shape(hb_font, hb_buf, NULL, 0);
  glyphs = hb_buffer_get_glyph_infos(hb_buf, &glyph_count);
  positions = hb_buffer_get_glyph_positions(hb_buf, NULL);
  hb_font_get_scale(hb_font, &hb_xscale, &hb_yscale);
  if (hb_xscale > 0)
    units_to_px = (double)opt.size_px / (double)hb_xscale;
  else
    units_to_px = 1.0 / 64.0;
  for (i = 0; i < glyph_count; i++)
    advance_px += (double)positions[i].x_advance * units_to_px;
  printf("info text=\"%s\" size_px=%d glyphs=%u advance_px=%.2f hb_scale=%d\n",
         opt.text, opt.size_px, glyph_count, advance_px, hb_xscale);
  mark(&tm, "shape");

  /* Software surface. */
  surface.w = opt.width;
  surface.h = opt.height;
  surface.stride = opt.width * 4;
  surface.px = calloc((size_t)surface.h, (size_t)surface.stride);
  if (!surface.px) {
    fprintf(stderr, "host: surface allocation failed\n");
    return 2;
  }
  mark(&tm, "surface");

  /* Draw shaped glyphs into the software surface (dark BG, light text). */
  surface_fill(&surface, 0x1e, 0x1e, 0x1e);
  {
    double pen_x = 24.0;
    double baseline = (double)surface.h / 2.0 + (double)opt.size_px / 3.0;
    unsigned char text_b = 0xe6;
    unsigned char text_g = 0xe6;
    unsigned char text_r = 0xe6;

    ink_min_x = surface.w;
    ink_min_y = surface.h;
    ink_max_x = -1;
    ink_max_y = -1;

    for (i = 0; i < glyph_count; i++) {
      FT_UInt glyph_id = (FT_UInt)glyphs[i].codepoint;
      FT_GlyphSlot slot;
      FT_Bitmap *bm;
      double glyph_x = pen_x + (double)positions[i].x_offset * units_to_px;
      double glyph_y = baseline - (double)positions[i].y_offset * units_to_px;
      int origin_x;
      int origin_y;
      int row;

      pen_x += (double)positions[i].x_advance * units_to_px;

      if (FT_Load_Glyph(face, glyph_id, FT_LOAD_RENDER) != 0)
        continue;
      slot = face->glyph;
      bm = &slot->bitmap;
      origin_x = (int)llround(glyph_x) + slot->bitmap_left;
      origin_y = (int)llround(glyph_y) - slot->bitmap_top;

      for (row = 0; row < (int)bm->rows; row++) {
        int col;
        const unsigned char *src;
        int src_row = bm->pitch < 0 ? (int)bm->rows - 1 - row : row;

        src = bm->buffer + (size_t)src_row * (size_t)llabs(bm->pitch);

        for (col = 0; col < (int)bm->width; col++) {
          unsigned char cover;

          if (bm->pixel_mode == FT_PIXEL_MODE_MONO) {
            unsigned char byte = src[col / 8];
            cover = (byte & (0x80 >> (col % 8))) ? 255 : 0;
          }
          else
            cover = src[col];
          if (cover == 0)
            continue;
          {
            int px = origin_x + col;
            int py = origin_y + row;

            surface_blend(&surface, px, py, cover, text_b, text_g, text_r);
            if (px >= 0 && py >= 0 && px < surface.w && py < surface.h) {
              ink_pixels++;
              if (px < ink_min_x)
                ink_min_x = px;
              if (px > ink_max_x)
                ink_max_x = px;
              if (py < ink_min_y)
                ink_min_y = py;
              if (py > ink_max_y)
                ink_max_y = py;
            }
          }
        }
      }
    }
  }
  printf("info surface=%dx%d ink_pixels=%ld ink_bbox=%d,%d..%d,%d\n", surface.w,
         surface.h, ink_pixels, ink_min_x, ink_min_y, ink_max_x, ink_max_y);
  mark(&tm, "draw");
  if (opt.ppm_path) {
    if (write_ppm(&surface, opt.ppm_path) != 0)
      exit_code = 2;
    else
      printf("info ppm=%s\n", opt.ppm_path);
    mark(&tm, "ppm_dump");
  }

  if (!opt.headless) {
    /* X11 window: create, select input, map, wait for MapNotify. */
    dpy = XOpenDisplay(NULL);
    if (!dpy) {
      fprintf(stderr,
              "host: XOpenDisplay failed (DISPLAY=%s). Use --headless for the "
              "dummy surface path.\n",
              getenv("DISPLAY") ? getenv("DISPLAY") : "(unset)");
      return 2;
    }
    {
      int screen = DefaultScreen(dpy);
      Window root = RootWindow(dpy, screen);
      unsigned long black = BlackPixel(dpy, screen);
      XSetWindowAttributes attrs;

      gc = DefaultGC(dpy, screen);
      attrs.event_mask = KeyPressMask | ExposureMask | StructureNotifyMask;
      attrs.background_pixel = black;
      win = XCreateWindow(dpy, root, 0, 0, (unsigned)surface.w,
                          (unsigned)surface.h, 0, CopyFromParent, InputOutput,
                          CopyFromParent, CWEventMask | CWBackPixel, &attrs);
      if (!win) {
        fprintf(stderr, "host: XCreateWindow failed\n");
        return 2;
      }
      wm_delete = XInternAtom(dpy, "WM_DELETE_WINDOW", False);
      XSetWMProtocols(dpy, win, &wm_delete, 1);
      XStoreName(dpy, win, "trich-host-spike");
      XMapRaised(dpy, win);
      XFlush(dpy);
      while (!mapped) {
        XEvent ev;

        XNextEvent(dpy, &ev);
        if (ev.type == MapNotify)
          mapped = 1;
        else if (ev.type == ClientMessage && (Atom)ev.xclient.data.l[0] == wm_delete)
          break;
      }
    }
    printf("info display=%s window=%dx%d\n", getenv("DISPLAY") ? getenv("DISPLAY") : "(default)",
           surface.w, surface.h);
    mark(&tm, "window_open");

    /* Present the software surface through an XImage. */
    image = XCreateImage(dpy, DefaultVisual(dpy, DefaultScreen(dpy)),
                         (unsigned)DefaultDepth(dpy, DefaultScreen(dpy)), ZPixmap,
                         0, (char *)surface.px, (unsigned)surface.w,
                         (unsigned)surface.h, 32, surface.stride);
    if (!image) {
      fprintf(stderr, "host: XCreateImage failed\n");
      return 2;
    }
    if (image->bits_per_pixel == 32 && image->byte_order == LSBFirst &&
        DefaultVisual(dpy, DefaultScreen(dpy))->red_mask == 0xff0000 &&
        DefaultVisual(dpy, DefaultScreen(dpy))->green_mask == 0xff00 &&
        DefaultVisual(dpy, DefaultScreen(dpy))->blue_mask == 0xff) {
      /* surface.px is already BGRX/32-bit; XImage points at it directly. */
    }
    else {
      /* Slow generic fallback for non-BGRX visuals. */
      int y;
      int x;

      ximage_owned = calloc((size_t)image->bytes_per_line, (size_t)surface.h);
      if (!ximage_owned) {
        fprintf(stderr, "host: XImage buffer allocation failed\n");
        return 2;
      }
      image->data = (char *)ximage_owned;
      for (y = 0; y < surface.h; y++) {
        for (x = 0; x < surface.w; x++) {
          unsigned char *p = surface.px + (size_t)y * surface.stride + x * 4;
          unsigned long pixel = ((unsigned long)p[2] << 16) |
                                ((unsigned long)p[1] << 8) | (unsigned long)p[0];

          XPutPixel(image, x, y, pixel);
        }
      }
    }
    XPutImage(dpy, win, gc, image, 0, 0, 0, 0, (unsigned)surface.w,
              (unsigned)surface.h);
    XSync(dpy, False);
    mark(&tm, "first_present");
  }
  else {
    printf("info window=headless(dummy surface)\n");
    mark(&tm, "window_open");
    mark(&tm, "first_present");
  }
  mark(&tm, "ready");

  if (!opt.exit_after_ready) {
    if (opt.headless) {
      handle_key("headless", 0, "q", "q");
    }
    else {
      for (;;) {
        XEvent ev;

        XNextEvent(dpy, &ev);
        if (ev.type == KeyPress) {
          char buf[32];
          KeySym ks = NoSymbol;
          int len;

          memset(buf, 0, sizeof(buf));
          len = XLookupString(&ev.xkey, buf, (int)sizeof(buf) - 1, &ks, NULL);
          if (len < 0)
            len = 0;
          buf[len] = '\0';
          handle_key("x11", ev.xkey.keycode, XKeysymToString(ks), buf);
          break;
        }
        if (ev.type == Expose) {
          XPutImage(dpy, win, gc, image, 0, 0, 0, 0, (unsigned)surface.w,
                    (unsigned)surface.h);
          XFlush(dpy);
          continue;
        }
        if (ev.type == ClientMessage &&
            (Atom)ev.xclient.data.l[0] == wm_delete)
          break;
        if (ev.type == DestroyNotify)
          break;
      }
    }
    mark(&tm, "key");
  }

  rc = exit_code;

  /* Cleanup. */
  if (image) {
    if (image->data == (char *)surface.px || image->data == (char *)ximage_owned)
      image->data = NULL; /* owned here; do not let XDestroyImage free it */
    XDestroyImage(image);
  }
  free(ximage_owned);
  if (dpy) {
    if (win)
      XDestroyWindow(dpy, win);
    XCloseDisplay(dpy);
  }
  free(surface.px);
  if (hb_buf)
    hb_buffer_destroy(hb_buf);
  if (hb_font)
    hb_font_destroy(hb_font);
  if (face)
    FT_Done_Face(face);
  if (ft)
    FT_Done_FreeType(ft);
  if (fc_match)
    FcPatternDestroy(fc_match);
  if (fc_pat)
    FcPatternDestroy(fc_pat);
  (void)fc_cfg; /* FcInitLoadConfigAndFonts config is process-owned */
  mark(&tm, "exit");
  return rc;
}
