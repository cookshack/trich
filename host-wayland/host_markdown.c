/* Todo 076 rendered Markdown service view host surface: styled span drawing,
 * link hit-testing/activation, keys, A-x commands and deterministic script hooks.
 * Service owns parsing/layout; the host only maps span style tokens to the
 * active light/dark palette and draws the service-provided plain lines. */
#include "host_internal.h"

#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <signal.h>
#include <strings.h>
#include <sys/wait.h>
#include <unistd.h>

static int host_markdown_style_has(const char *style, const char *token) {
  const char *p = style ? style : "";
  size_t n = strlen(token);

  if (n == 0)
    return 0;
  while ((p = strstr(p, token)) != NULL) {
    int before_ok = (p == style) || (p[-1] == ' ');
    int after_ok = (p[n] == '\0') || (p[n] == ' ');

    if (before_ok && after_ok)
      return 1;
    p += n;
  }
  return 0;
}

static HostColor host_markdown_style_color(const Host *h, const char *style) {
  const HostPalette *pal = host_palette(h);

  if (!pal)
    return (HostColor){ 0, 0, 0 };
  if (!style || !style[0])
    return pal->text_primary;
  if (host_markdown_style_has(style, "code-block-marker") ||
      host_markdown_style_has(style, "quote-marker") ||
      host_markdown_style_has(style, "table-rule") ||
      host_markdown_style_has(style, "rule"))
    return pal->syntax[SYN_COMMENT];
  if (host_markdown_style_has(style, "code-block"))
    return pal->text_primary;
  if (host_markdown_style_has(style, "code-lang"))
    return pal->syntax[SYN_CONSTANT];
  if (host_markdown_style_has(style, "list-marker"))
    return pal->syntax[SYN_CONSTANT];
  if (host_markdown_style_has(style, "task-done"))
    return pal->syntax[SYN_STRING];
  if (host_markdown_style_has(style, "task-todo"))
    return pal->syntax[SYN_CONSTANT];
  if (host_markdown_style_has(style, "h1") ||
      host_markdown_style_has(style, "h2") ||
      host_markdown_style_has(style, "h3") ||
      host_markdown_style_has(style, "h4") ||
      host_markdown_style_has(style, "h5") ||
      host_markdown_style_has(style, "h6") ||
      host_markdown_style_has(style, "heading"))
    return pal->text_emph;
  if (host_markdown_style_has(style, "bold"))
    return pal->text_emph;
  if (host_markdown_style_has(style, "link"))
    return pal->dir_link;
  if (host_markdown_style_has(style, "code"))
    return pal->syntax[SYN_STRING];
  if (host_markdown_style_has(style, "quote"))
    return pal->syntax[SYN_PREPROC];
  if (host_markdown_style_has(style, "html"))
    return pal->syntax[SYN_PREPROC];
  if (host_markdown_style_has(style, "math"))
    return pal->syntax[SYN_TYPE];
  if (host_markdown_style_has(style, "image"))
    return pal->syntax[SYN_KEYWORD];
  if (host_markdown_style_has(style, "italic") ||
      host_markdown_style_has(style, "strike"))
    return pal->text_dim;
  if (host_markdown_style_has(style, "table-header"))
    return pal->text_emph;
  if (host_markdown_style_has(style, "table-cell"))
    return pal->text_primary;
  if (host_markdown_style_has(style, "fallback"))
    return pal->syntax[SYN_CONSTANT];
  return pal->text_primary;
}

static SyntaxLang host_markdown_code_lang(const char *lang) {
  char buf[40];
  size_t i;
  size_t n;

  if (!lang || !lang[0])
    return SYN_LANG_PLAIN;
  n = strlen(lang);
  if (n >= sizeof(buf))
    n = sizeof(buf) - 1;
  for (i = 0; i < n; i++)
    buf[i] = (char)tolower((unsigned char)lang[i]);
  buf[n] = '\0';
  if (strcmp(buf, "go") == 0 || strcmp(buf, "golang") == 0)
    return SYN_LANG_GO;
  if (strcmp(buf, "c") == 0 || strcmp(buf, "h") == 0 ||
      strcmp(buf, "cpp") == 0 || strcmp(buf, "c++") == 0 ||
      strcmp(buf, "cxx") == 0 || strcmp(buf, "cc") == 0)
    return SYN_LANG_C;
  if (strcmp(buf, "js") == 0 || strcmp(buf, "javascript") == 0 ||
      strcmp(buf, "ts") == 0 || strcmp(buf, "typescript") == 0 ||
      strcmp(buf, "jsx") == 0 || strcmp(buf, "tsx") == 0)
    return SYN_LANG_JS;
  if (strcmp(buf, "py") == 0 || strcmp(buf, "python") == 0)
    return SYN_LANG_PYTHON;
  if (strcmp(buf, "json") == 0 || strcmp(buf, "jsonc") == 0)
    return SYN_LANG_JSON;
  if (strcmp(buf, "sh") == 0 || strcmp(buf, "shell") == 0 ||
      strcmp(buf, "bash") == 0 || strcmp(buf, "zsh") == 0)
    return SYN_LANG_SHELL;
  if (strcmp(buf, "sql") == 0)
    return SYN_LANG_SQL;
  if (strcmp(buf, "html") == 0 || strcmp(buf, "htm") == 0)
    return SYN_LANG_HTML;
  if (strcmp(buf, "xml") == 0)
    return SYN_LANG_XML;
  if (strcmp(buf, "make") == 0 || strcmp(buf, "makefile") == 0)
    return SYN_LANG_MAKE;
  if (strcmp(buf, "cmake") == 0)
    return SYN_LANG_CMAKE;
  if (strcmp(buf, "css") == 0)
    return SYN_LANG_CSS;
  if (strcmp(buf, "diff") == 0 || strcmp(buf, "patch") == 0)
    return SYN_LANG_DIFF;
  return SYN_LANG_PLAIN;
}

static int host_markdown_code_block_at(const ServiceViewEntry *ae, int line,
                                       const char **lang_out) {
  int i;

  if (lang_out)
    *lang_out = "";
  if (!ae || !ae->has_markdown)
    return 0;
  for (i = 0; i < ae->markdown.n_code_blocks; i++) {
    const ServiceMarkdownCodeBlock *cb = &ae->markdown.code_blocks[i];

    if (line >= cb->start_line && line < cb->end_line) {
      if (lang_out)
        *lang_out = cb->lang;
      return 1;
    }
  }
  return 0;
}

static int host_markdown_focus_index(const Host *h,
                                     const ServiceViewEntry *ae) {
  if (!h || !ae || !ae->id || !ae->id[0])
    return -1;
  if (strcmp(h->host_markdown_view, ae->id) != 0)
    return -1;
  return h->host_markdown_link;
}

static void host_markdown_set_focus(Host *h, const ServiceViewEntry *ae,
                                    int index) {
  if (!h || !ae || !ae->id)
    return;
  snprintf(h->host_markdown_view, sizeof(h->host_markdown_view), "%s",
           ae->id);
  h->host_markdown_link = index;
}

static double host_markdown_line_scale(const ServiceViewEntry *ae, int line) {
  double s;

  if (!ae || !ae->has_markdown || line < 0 ||
      line >= ae->markdown.n_line_scales)
    return 1.0;
  s = ae->markdown.line_scales[line];
  if (s < 1.0 || s > 4.0)
    return 1.0;
  return s;
}

/* A scaled heading line occupies ceil(scale) grid rows; clicks on its
 * trailing spacer rows map back to the heading line for hit-testing. */
static int host_markdown_visual_line(const ServiceViewEntry *ae, int line) {
  int k;

  if (!ae || !ae->has_markdown || line < 0)
    return line;
  if (host_markdown_line_scale(ae, line) > 1.001)
    return line;
  for (k = line - 1; k >= 0 && line - k <= 3; k--) {
    double s = host_markdown_line_scale(ae, k);

    if (s > 1.001) {
      int rows = (int)ceil(s);

      if (line - k < rows)
        return k;
    }
  }
  return line;
}

static void host_markdown_draw_line(Host *h, ShmBuffer *b,
                                    const ServiceViewEntry *ae, int li,
                                    const char *line, int text_x0,
                                    double baseline, int clip_x0, int clip_y0,
                                    int clip_x1, int clip_y1, int scroll_x,
                                    double scale) {
  const HostPalette *pal = host_palette(h);
  size_t len = line ? strlen(line) : 0;
  HostColor colors[2048];
  int i;
  int pos = 0;
  const char *lang = NULL;
  int is_code = 0;

  if (!line || len == 0)
    return;
  if (len > sizeof(colors))
    len = sizeof(colors);
  if (scale < 1.0)
    scale = 1.0;
  colors[0] = pal->text_primary;
  for (i = 1; i < (int)len; i++)
    colors[i] = pal->text_primary;
  if (ae && ae->has_markdown) {
    for (i = 0; i < ae->markdown.n_spans; i++) {
      const ServiceMarkdownSpan *sp = &ae->markdown.spans[i];
      int start;
      int end;
      int k;
      HostColor c;

      if (sp->line != li)
        continue;
      start = sp->start;
      end = sp->end;
      if (start < 0)
        start = 0;
      if ((size_t)start > len)
        start = (int)len;
      if (end < 0)
        end = 0;
      if ((size_t)end > len)
        end = (int)len;
      if (end <= start)
        continue;
      c = host_markdown_style_color(h, sp->style);
      for (k = start; k < end; k++)
        colors[k] = c;
    }
  }
  is_code = host_markdown_code_block_at(ae, li, &lang);
  if (is_code) {
    SyntaxLang sl = host_markdown_code_lang(lang);
    if (sl != SYN_LANG_PLAIN) {
      char doc[128];
      const SyntaxSpan *spans = NULL;
      int n_spans = 0;

      snprintf(doc, sizeof(doc), "md:%s:%.24s",
               ae && ae->id ? ae->id : "", lang ? lang : "");
      spans = host_markdown_fetch_syntax(h, doc, sl, li, line, len,
                                         &n_spans);
      for (i = 0; i < n_spans; i++) {
        int start = spans[i].start;
        int end = spans[i].end;
        int k;

        if (spans[i].cls == SYN_PLAIN)
          continue;
        if (start < 0)
          start = 0;
        if ((size_t)start > len)
          start = (int)len;
        if (end < 0)
          end = 0;
        if ((size_t)end > len)
          end = (int)len;
        for (k = start; k < end; k++)
          colors[k] = host_markdown_syntax_color(h, spans[i].cls);
      }
    }
  }
  while ((size_t)pos < len) {
    int end = pos + 1;
    double px;
    int col;

    while ((size_t)end < len && memcmp(&colors[end], &colors[pos],
                                       sizeof(HostColor)) == 0)
      end++;
    col = display_width_segment(line, (size_t)pos, NULL);
    px = (double)text_x0 +
         (double)(col - scroll_x) * (h->cell_w > 0.0 ? h->cell_w : 1.0) *
             scale;
    if (scale > 1.001)
      draw_text_run_scaled(h, b, line + pos, (size_t)(end - pos), px,
                           baseline, scale, 0, clip_x0, clip_y0, clip_x1,
                           clip_y1, colors[pos]);
    else
      draw_text_run(h, b, line + pos, (size_t)(end - pos), px, baseline,
                    clip_x0, clip_y0, clip_x1, clip_y1, colors[pos], 0);
    pos = end;
  }
}

const SyntaxSpan *host_markdown_fetch_row_syntax(Host *h, const char *doc,
                                                 const char *lang, int line_no,
                                                 const char *text, size_t len,
                                                 int *n_spans) {
  SyntaxLang sl;

  if (n_spans)
    *n_spans = 0;
  if (!h || !text || !lang || !lang[0])
    return NULL;
  sl = host_markdown_code_lang(lang);
  if (sl == SYN_LANG_PLAIN)
    return NULL;
  return host_markdown_fetch_syntax(h, doc, sl, line_no, text, len,
                                    n_spans);
}

void host_markdown_draw_styled_row(Host *h, ShmBuffer *b,
                                   const ServiceRowSpan *spans, int n_spans,
                                   const SyntaxSpan *syntax, int n_syntax,
                                   const char *line, int text_x0,
                                   double baseline, int clip_x0, int clip_y0,
                                   int clip_x1, int clip_y1, int scroll_x,
                                   HostColor base_color, HostColor alt_bg) {
  const HostPalette *pal = host_palette(h);
  HostColor colors[4096];
  size_t len = line ? strlen(line) : 0;
  int i;
  size_t pos = 0;

  if (!h || !b || !pal || !line || len == 0 || len > sizeof(colors))
    return;
  colors[0] = base_color;
  for (i = 1; i < (int)len; i++)
    colors[i] = base_color;
  for (i = 0; i < n_spans; i++) {
    const ServiceRowSpan *sp = &spans[i];
    int start = sp->start < 0 ? 0 : sp->start;
    int end = sp->end < 0 ? 0 : sp->end;
    HostColor c;
    int k;

    if ((size_t)start > len)
      start = (int)len;
    if ((size_t)end > len)
      end = (int)len;
    if (end <= start || !sp->style || !sp->style[0])
      continue;
    c = host_markdown_style_color(h, sp->style);
    for (k = start; k < end; k++)
      colors[k] = c;
  }
  for (i = 0; i < n_syntax; i++) {
    int start = syntax[i].start < 0 ? 0 : syntax[i].start;
    int end = syntax[i].end < 0 ? 0 : syntax[i].end;
    HostColor c;
    int k;

    if ((size_t)start > len)
      start = (int)len;
    if ((size_t)end > len)
      end = (int)len;
    if (end <= start || syntax[i].cls == SYN_PLAIN)
      continue;
    c = host_markdown_syntax_color(h, syntax[i].cls);
    for (k = start; k < end; k++)
      colors[k] = c;
  }
  /* Inline code spans get Bred's alternate background so they stand out
   * inside the message box. Fenced-code rows get a row-wide fill in
   * host_render from the row's code_block/block_cols metadata. */
  for (i = 0; i < n_spans; i++) {
    const ServiceRowSpan *sp = &spans[i];
    int start = sp->start < 0 ? 0 : sp->start;
    int end = sp->end < 0 ? 0 : sp->end;
    int c0;
    int c1;
    int x0;
    int x1;
    int top;
    int bottom;

    if (!sp->style || !host_markdown_style_has(sp->style, "code"))
      continue;
    if ((size_t)start > len)
      start = (int)len;
    if ((size_t)end > len)
      end = (int)len;
    if (end <= start)
      continue;
    c0 = display_width_segment(line, (size_t)start, NULL);
    c1 = display_width_segment(line, (size_t)end, NULL);
    x0 = text_x0 + (int)llround((double)(c0 - scroll_x) * h->cell_w);
    x1 = text_x0 + (int)llround((double)(c1 - scroll_x) * h->cell_w);
    if (x0 < clip_x0)
      x0 = clip_x0;
    if (x1 > clip_x1)
      x1 = clip_x1;
    top = (int)floor(baseline) - (int)llround(h->ascent_px);
    bottom = top + (int)llround(h->line_h);
    if (top < clip_y0)
      top = clip_y0;
    if (bottom > clip_y1)
      bottom = clip_y1;
    if (x1 > x0 && bottom > top)
      buf_fill_color(b, x0, top, x1, bottom, alt_bg);
  }
  while (pos < len) {
    size_t end = pos + 1;
    int col;
    double px;

    while (end < len &&
           memcmp(&colors[end], &colors[pos], sizeof(HostColor)) == 0)
      end++;
    col = display_width_segment(line, pos, NULL);
    px = (double)text_x0 +
         (double)(col - scroll_x) * (h->cell_w > 0.0 ? h->cell_w : 1.0);
    draw_text_run(h, b, line + pos, end - pos, px, baseline, clip_x0,
                  clip_y0, clip_x1, clip_y1, colors[pos], 0);
    pos = end;
  }
}

void host_markdown_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                             const ServiceViewEntry *ae, int x0, int y0,
                             int x1, int y1, int content_y0, int content_rows,
                             int text_x0, int text_x1, int scroll_x,
                             int focused) {
  int row;
  int focus_idx;
  int content_bottom;

  (void)p;
  (void)y0;
  (void)focused;
  if (!h || !b || !ae || !host_entry_is_markdown(ae))
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0)
    return;
  focus_idx = host_markdown_focus_index(h, ae);
  if (focus_idx >= ae->markdown.n_links)
    focus_idx = -1;
  for (row = 0; row < content_rows; row++) {
    int li = (p ? p->first_line : 0) + row;
    const char *line = service_entry_line_at(ae, li);
    double scale = host_markdown_line_scale(ae, li);
    int rows = scale > 1.001 ? (int)ceil(scale) : 1;
    double baseline = (double)(content_y0 + row * h->line_h) +
                      (double)h->ascent_px * scale;

    if (rows < 1)
      rows = 1;
    if (!line)
      continue;
    if (focus_idx >= 0 && ae->markdown.n_links > 0) {
      const ServiceMarkdownLink *ln = &ae->markdown.links[focus_idx];
      if (ln->line == li) {
        size_t llen = strlen(line);
        int s = ln->start;
        int e = ln->end;
        int c0;
        int c1;
        int bx0;
        int bx1;

        if (s < 0)
          s = 0;
        if ((size_t)s > llen)
          s = (int)llen;
        if (e < 0)
          e = 0;
        if ((size_t)e > llen)
          e = (int)llen;
        c0 = display_width_segment(line, (size_t)s, NULL);
        c1 = display_width_segment(line, (size_t)e, NULL);
        bx0 = text_x0 +
              (int)llround((double)(c0 - scroll_x) *
                           (h->cell_w > 0.0 ? h->cell_w : 1.0) * scale);
        bx1 = text_x0 +
              (int)llround((double)(c1 - scroll_x) *
                           (h->cell_w > 0.0 ? h->cell_w : 1.0) * scale);
        if (bx1 <= bx0)
          bx1 = bx0 + (int)llround(h->cell_w * scale);
        if (bx0 < x0)
          bx0 = x0;
        if (bx1 > x1)
          bx1 = x1;
        if (bx1 > bx0) {
          int by1 = content_y0 + (row + rows) * h->line_h;

          if (by1 > content_bottom)
            by1 = content_bottom;
          if (by1 > content_y0 + row * h->line_h)
            buf_fill_color(b, bx0, content_y0 + row * h->line_h, bx1, by1,
                           host_palette(h)->selection_bg);
        }
      }
    }
    host_markdown_draw_line(h, b, ae, li, line, text_x0, baseline, x0,
                            content_y0, text_x1, content_bottom, scroll_x,
                            scale);
  }
}

/* ---------- link hit-testing / pointer ---------- */

typedef struct {
  const ServiceView *v;
  const ServicePane *p;
  const ServiceViewEntry *ae;
  int cell_row;
  int cell_col;
  int logical_col;
  int line;
  int content_row;
} HostMarkdownHit;

static int host_markdown_hit_pane(Host *h, const ServicePane *p,
                                  const ServiceViewEntry *ae, double lx,
                                  double ly, HostMarkdownHit *out) {
  const ServiceView *v;
  int s;
  int bx;
  int by;
  int x0;
  int y0;
  int x1;
  int content_y0;
  int content_rows;
  int text_x0;
  int scroll_x;
  int cell_col;
  int cell_row;
  int row;
  int li;

  if (!h || !h->svc || !out)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  if (!p)
    p = service_active_pane(v);
  if (!ae)
    ae = service_active_entry(v);
  if (!p || !ae || !host_entry_is_markdown(ae) || h->line_h <= 0 ||
      h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  y0 = h->content_top + p->y * h->line_h;
  x1 = h->margin_px + (int)llround((double)(p->x + p->cols) * h->cell_w);
  if (x0 < 0)
    x0 = 0;
  if (x1 > h->width * s)
    x1 = h->width * s;
  content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
    int shift = host_prompt_panel_shift_rows(h, p);

    if (!host_prompt_panel_bottom_kind(h))
      content_y0 += shift * h->line_h;
    content_rows -= shift;
    if (content_rows < 1)
      content_rows = 1;
  }
  if (by < content_y0 || by >= content_y0 + content_rows * h->line_h ||
      bx < x0 || bx >= x1)
    return 0;
  cell_col = (int)floor(((double)bx - (double)h->margin_px) / h->cell_w);
  cell_row = (by - h->content_top) / h->line_h;
  text_x0 = x0 + 4 * s;
  scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
  row = (by - content_y0) / h->line_h;
  li = p->first_line + row;
  out->v = v;
  out->p = p;
  out->ae = ae;
  out->cell_row = cell_row;
  out->cell_col = cell_col;
  out->content_row = row;
  {
    int visual = host_markdown_visual_line(ae, li);
    double scale = host_markdown_line_scale(ae, visual);

    out->line = visual;
    out->logical_col =
        (int)floor((((double)bx - (double)text_x0) /
                    (h->cell_w > 0.0 ? h->cell_w : 1.0) / scale)) +
        scroll_x;
  }
  return 1;
}

static int host_markdown_link_at(const ServiceViewEntry *ae, int line,
                                 int logical_col) {
  const char *text;
  size_t len;
  int i;

  if (!ae || !ae->has_markdown || line < 0 || logical_col < 0)
    return -1;
  text = service_entry_line_at(ae, line);
  if (!text)
    return -1;
  len = strlen(text);
  for (i = 0; i < ae->markdown.n_links; i++) {
    const ServiceMarkdownLink *ln = &ae->markdown.links[i];
    int s;
    int e;
    int c0;
    int c1;

    if (ln->line != line)
      continue;
    s = ln->start;
    e = ln->end;
    if (s < 0)
      s = 0;
    if ((size_t)s > len)
      s = (int)len;
    if (e < 0)
      e = 0;
    if ((size_t)e > len)
      e = (int)len;
    c0 = display_width_segment(text, (size_t)s, NULL);
    c1 = display_width_segment(text, (size_t)e, NULL);
    if (logical_col >= c0 && logical_col < c1)
      return i;
  }
  return -1;
}

int host_markdown_link_hit_at_pane(Host *h, const ServicePane *p,
                                   const ServiceViewEntry *ae, double lx,
                                   double ly) {
  HostMarkdownHit hit;

  if (!host_markdown_hit_pane(h, p, ae, lx, ly, &hit))
    return -1;
  return host_markdown_link_at(hit.ae, hit.line, hit.logical_col);
}


int host_markdown_link_hit_at(Host *h, double lx, double ly) {
  return host_markdown_link_hit_at_pane(h, NULL, NULL, lx, ly);
}

/* ---------- external URL handling (argv-only, no shell) ---------- */

static int host_markdown_url_scheme_ok(const char *url, const char **scheme_out,
                                       size_t *len_out) {
  const char *scheme = NULL;
  size_t n = 0;
  size_t i;

  if (!url || !url[0] || strlen(url) > 1024)
    return 0;
  for (i = 0; url[i]; i++) {
    unsigned char c = (unsigned char)url[i];
    if (c < 0x20 || c == 0x7f)
      return 0;
  }
  if (strncasecmp(url, "https://", 8) == 0) {
    scheme = "https";
    n = 5;
  }
  else if (strncasecmp(url, "http://", 7) == 0) {
    scheme = "http";
    n = 4;
  }
  else if (strncasecmp(url, "mailto:", 7) == 0) {
    scheme = "mailto";
    n = 6;
  }
  else {
    return 0;
  }
  if (scheme[0] == 'm') {
    if (!url[7])
      return 0;
  }
  else if (!url[8] || !url[9])
    return 0;
  if (scheme_out)
    *scheme_out = scheme;
  if (len_out)
    *len_out = n + 1;
  return 1;
}

static int host_markdown_launch_external(const char *url) {
  int fds[2];
  pid_t pid;
  pid_t mid;
  int status;
  int err = 0;
  ssize_t r;

  if (pipe(fds) != 0)
    return -1;
  fcntl(fds[1], F_SETFD, FD_CLOEXEC);
  pid = fork();
  if (pid < 0) {
    close(fds[0]);
    close(fds[1]);
    return -1;
  }
  if (pid == 0) {
    pid_t grand;
    int devnull;

    close(fds[0]);
    setsid();
    grand = fork();
    if (grand < 0) {
      int e = errno;
      (void)!write(fds[1], &e, sizeof(e));
      _exit(127);
    }
    if (grand > 0)
      _exit(0);
    devnull = open("/dev/null", O_RDWR);
    if (devnull >= 0) {
      dup2(devnull, STDIN_FILENO);
      dup2(devnull, STDOUT_FILENO);
      dup2(devnull, STDERR_FILENO);
      if (devnull > 2)
        close(devnull);
    }
    {
      char *argv[3];
      argv[0] = (char *)"xdg-open";
      argv[1] = (char *)url;
      argv[2] = NULL;
      execvp("xdg-open", argv);
    }
    err = errno;
    (void)!write(fds[1], &err, sizeof(err));
    close(fds[1]);
    _exit(127);
  }
  close(fds[1]);
  mid = waitpid(pid, &status, 0);
  (void)mid;
  {
    struct pollfd pfd;
    pfd.fd = fds[0];
    pfd.events = POLLIN;
    if (poll(&pfd, 1, 150) > 0 && (pfd.revents & POLLIN)) {
      r = read(fds[0], &err, sizeof(err));
      (void)r;
      close(fds[0]);
      return -1;
    }
  }
  close(fds[0]);
  return 0;
}

int host_markdown_open_external_url(const char *url) {
  if (!url || !url[0])
    return -1;
  if (strncmp(url, "https://", 8) != 0 && strncmp(url, "http://", 7) != 0)
    return -1;
  return host_markdown_launch_external(url);
}

/* Electron Bred fileUrl(): file:// plus each path segment
 * encodeURIComponent-encoded so names holding %, #, ?, spaces or non-ASCII
 * tokens are not decoded or split as URL syntax by xdg-open. */
int host_open_external_path(const char *path) {
  static const char hex[] = "0123456789ABCDEF";
  char url[8192];
  size_t used = 0;
  size_t i;

  if (!path || path[0] != '/' || strlen(path) > sizeof(url) / 2)
    return -1;
  memcpy(url, "file://", 7);
  used = 7;
  for (i = 0; path[i]; i++) {
    unsigned char c = (unsigned char)path[i];
    int keep = (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
               (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' ||
               c == '~' || c == '/' || c == '!' || c == '\'' || c == '(' ||
               c == ')' || c == '*';

    if (keep) {
      if (used + 1 >= sizeof(url))
        return -1;
      url[used++] = (char)c;
    }
    else {
      if (used + 3 >= sizeof(url))
        return -1;
      url[used++] = '%';
      url[used++] = hex[c >> 4];
      url[used++] = hex[c & 15];
    }
  }
  url[used] = '\0';
  return host_markdown_launch_external(url);
}

static void host_markdown_log_status(Host *h, const char *source) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;
  int active = ae && host_entry_is_markdown(ae);
  int lines = 0;
  int links = 0;
  int anchors = 0;
  int scaled_lines = 0;
  int focus = -1;
  const char *status = "";
  char path[512];

  path[0] = '\0';
  if (active) {
    int i;

    lines = service_entry_line_count(ae);
    links = ae->markdown.n_links;
    anchors = ae->markdown.n_anchors;
    for (i = 0; i < ae->markdown.n_line_scales; i++) {
      if (ae->markdown.line_scales[i] > 1.001)
        scaled_lines++;
    }
    status = ae->markdown.status;
    focus = host_markdown_focus_index(h, ae);
    log_escape_text_limit(ae->markdown.source_path ? ae->markdown.source_path : "",
                          path, sizeof(path), 180);
    printf("info host_markdown_status active=1 view=%s status=%s reason=%s "
           "lines=%d links=%d anchors=%d scaled_lines=%d code_blocks=%d "
           "link_index=%d truncated=%d path=\"%s\" source=%s\n",
           ae->id ? ae->id : "", status ? status : "",
           ae->markdown.reason, lines, links, anchors, scaled_lines,
           ae->markdown.n_code_blocks, focus, ae->markdown.truncated, path,
           source ? source : "");
  }
  else {
    printf("info host_markdown_status active=0 view=- status=- reason= lines=0 "
           "links=0 anchors=0 scaled_lines=0 code_blocks=0 link_index=-1 "
           "truncated=0 path=\"\" source=%s\n", source ? source : "");
  }
  fflush(stdout);
}

/* ---------- actions ---------- */

static int host_markdown_send(Host *h, const char *op, const char *fields,
                              const char *action, const char *view,
                              const char *source) {
  char view_copy[128];
  char action_copy[64];
  char source_copy[64];
  const char *code;
  int ok;
  int response_ok;

  snprintf(view_copy, sizeof(view_copy), "%s", view ? view : "");
  snprintf(action_copy, sizeof(action_copy), "%s", action ? action : "");
  snprintf(source_copy, sizeof(source_copy), "%s", source ? source : "");
  ok = host_send_window_request(h, op, fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info host_markdown_action action=%s view=%s source=%s ok=%d "
         "response_ok=%d code=%s\n",
         action_copy, view_copy, source_copy, ok,
         response_ok, code ? code : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return ok && response_ok;
}

int host_markdown_open_path(Host *h, const char *path, const char *open_in,
                            const char *orientation, int replace,
                            const char *source) {
  char esc_path[2048];
  char fields[4096];
  char path_disp[512];
  size_t used;
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;

  if (!h || !h->svc || !path || !path[0])
    return 0;
  if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"action\":\"open\",\"path\":\"%s\"%s",
           esc_path, replace ? ",\"replace\":true" : "");
  used = strlen(fields);
  if (open_in && open_in[0])
    used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                             ",\"open_in\":\"%s\"", open_in);
  if (orientation && orientation[0])
    used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                             ",\"orientation\":\"%s\"", orientation);
  log_escape_text_limit(path, path_disp, sizeof(path_disp), 180);
  printf("info host_markdown_open action=open path=\"%s\" open_in=%s "
         "replace=%d source=%s\n",
         path_disp, open_in && open_in[0] ? open_in : "current", replace ? 1 : 0,
         source ? source : "");
  fflush(stdout);
  return host_markdown_send(h, "markdown", fields, "open",
                            ae && ae->id ? ae->id : "", source);
}

int host_markdown_render_current(Host *h, const char *source) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;

  if (!h || !h->svc)
    return 0;
  if (!ae || !host_entry_is_editable(ae)) {
    printf("info host_markdown_action action=render source=%s ok=0 "
           "response_ok=0 code=context_mismatch\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  return host_markdown_send(h, "markdown", "\"action\":\"render\"", "render",
                            ae->id ? ae->id : "", source);
}

int host_markdown_edit_action(Host *h, const char *source) {
  char fields[512];
  char esc_id[256];
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;

  if (!h || !h->svc || !ae || !host_entry_is_markdown(ae))
    return 0;
  if (json_escape_string(ae->id ? ae->id : "", esc_id, sizeof(esc_id)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"edit\",\"view\":\"%s\"", esc_id);
  return host_markdown_send(h, "markdown", fields, "edit",
                            ae->id ? ae->id : "", source);
}

static int host_markdown_reload_action(Host *h, const char *action,
                                       const char *source) {
  char fields[512];
  char esc_id[256];
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;

  if (!h || !h->svc || !ae || !host_entry_is_markdown(ae))
    return 0;
  if (json_escape_string(ae->id ? ae->id : "", esc_id, sizeof(esc_id)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"%s\",\"view\":\"%s\"", action, esc_id);
  return host_markdown_send(h, "markdown", fields, action,
                            ae->id ? ae->id : "", source);
}

int host_markdown_reload(Host *h, const char *source) {
  return host_markdown_reload_action(h, "reload", source);
}

int host_markdown_revert(Host *h, const char *source) {
  return host_markdown_reload_action(h, "revert", source);
}

int host_markdown_link_move(Host *h, int delta, const char *source) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;
  char view_id[128];
  int count;
  int sel;
  int line;

  if (!h || !h->svc || !ae || !host_entry_is_markdown(ae))
    return 0;
  count = ae->markdown.n_links;
  if (count <= 0) {
    printf("info host_markdown_link action=%s index=-1 count=0 line=-1 "
           "view=%s source=%s\n", delta >= 0 ? "next" : "prev",
           ae->id ? ae->id : "", source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = host_markdown_focus_index(h, ae);
  if (sel < 0 || sel >= count)
    sel = delta >= 0 ? 0 : count - 1;
  else if (delta > 0)
    sel = (sel + 1) % count;
  else
    sel = (sel - 1 + count) % count;
  host_markdown_set_focus(h, ae, sel);
  line = ae->markdown.links[sel].line;
  /* host_send_window_request refreshes the view and frees ae; copy the id
   * before sending so the log line never reads freed view state. */
  snprintf(view_id, sizeof(view_id), "%s", ae->id ? ae->id : "");
  if (v && v->n_panes > 0) {
    const ServicePane *p = service_active_pane(v);
    if (p && p->id && p->id[0]) {
      char pesc[128];
      char fields[256];

      if (json_escape_string(p->id, pesc, sizeof(pesc)) == 0) {
        snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", pesc,
                 line > 1 ? line - 1 : 0);
        host_send_window_request(h, "view-scroll", fields);
      }
    }
  }
  printf("info host_markdown_link action=%s index=%d count=%d line=%d "
         "view=%s source=%s\n", delta >= 0 ? "next" : "prev", sel, count,
         line, view_id, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_markdown_open_link(Host *h, int index, int has_index,
                            const char *source) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *ae = h && h->svc ? service_active_entry(v) : NULL;
  char view_id[128];
  char href[1024];
  char kind[32];
  char esc_view[256];
  char esc_idx[32];
  char fields[512];
  int count;
  int sel;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !ae || !host_entry_is_markdown(ae))
    return 0;
  count = ae->markdown.n_links;
  view_id[0] = '\0';
  href[0] = '\0';
  kind[0] = '\0';
  if (count <= 0) {
    printf("info host_markdown_link action=open index=-1 count=0 line=-1 "
           "view=%s ok=0 response_ok=0 code=no_link source=%s\n",
           ae->id ? ae->id : "", source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (has_index) {
    sel = index;
  }
  else {
    sel = host_markdown_focus_index(h, ae);
    if (sel < 0)
      sel = 0;
  }
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  host_markdown_set_focus(h, ae, sel);
  /* host_send_window_request refreshes the view and frees ae; copy strings. */
  snprintf(view_id, sizeof(view_id), "%s", ae->id ? ae->id : "");
  snprintf(href, sizeof(href), "%s",
           ae->markdown.links[sel].href ? ae->markdown.links[sel].href : "");
  snprintf(kind, sizeof(kind), "%s",
           ae->markdown.links[sel].kind[0] ? ae->markdown.links[sel].kind
                                            : "other");
  if (json_escape_string(view_id, esc_view, sizeof(esc_view)) != 0)
    return 0;
  snprintf(esc_idx, sizeof(esc_idx), "%d", sel);
  snprintf(fields, sizeof(fields),
           "\"action\":\"activate\",\"view\":\"%s\",\"index\":%s", esc_view,
           esc_idx);
  ok = host_send_window_request(h, "markdown-link", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info host_markdown_link action=open index=%d count=%d kind=%s "
         "view=%s ok=%d response_ok=%d code=%s source=%s\n",
         sel, count, kind, view_id, ok, response_ok, code ? code : "",
         source ? source : "");
  fflush(stdout);
  if (ok && response_ok && strcmp(kind, "external") == 0) {
    const char *scheme = NULL;
    size_t slen = 0;
    int scheme_ok = host_markdown_url_scheme_ok(href, &scheme, &slen);
    int launched = scheme_ok ? host_markdown_launch_external(href) : -1;

    printf("info host_markdown_link action=external scheme=%s ok=%d "
           "reason=%s source=%s\n", scheme_ok ? scheme : "unsupported",
           scheme_ok && launched == 0, !scheme_ok ? "unsafe_url" :
           (launched == 0 ? "" : "launch_failed"),
           source ? source : "");
    fflush(stdout);
  }
  else if (!ok || !response_ok) {
    const char *why = code && code[0] ? code : "failed";

    host_yell(h, source ? source : "key", "Markdown link unavailable");
    printf("info host_markdown_link action=error reason=%s source=%s\n", why,
           source ? source : "");
    fflush(stdout);
  }
  h->redraw_needed = 1;
  return ok && response_ok;
}

int host_markdown_row_link_at(const ServiceRow *row, const char *line,
                              int logical_col) {
  size_t len;
  int i;

  if (!row || !line || logical_col < 0)
    return -1;
  len = strlen(line);
  for (i = 0; i < row->n_links; i++) {
    const ServiceRowLink *ln = &row->links[i];
    int s = ln->start < 0 ? 0 : ln->start;
    int e = ln->end < 0 ? 0 : ln->end;
    int c0;
    int c1;

    if ((size_t)s > len)
      s = (int)len;
    if ((size_t)e > len)
      e = (int)len;
    if (e <= s)
      continue;
    c0 = display_width_segment(line, (size_t)s, NULL);
    c1 = display_width_segment(line, (size_t)e, NULL);
    if (logical_col >= c0 && logical_col < c1)
      return i;
  }
  return -1;
}

int host_markdown_open_row_link(Host *h, const ServiceRow *row,
                                const char *line, int logical_col,
                                const char *source) {
  const char *src = source ? source : "pointer";
  const ServiceRowLink *ln;
  const char *href;
  const char *kind;
  int idx;

  if (!h || !row || !line)
    return 0;
  idx = host_markdown_row_link_at(row, line, logical_col);
  if (idx < 0)
    return 0;
  ln = &row->links[idx];
  href = ln->href ? ln->href : "";
  kind = ln->kind ? ln->kind : "";
  if (!href[0])
    return 0;
  if (strcmp(kind, "external") == 0 ||
      host_markdown_url_scheme_ok(href, NULL, NULL)) {
    const char *scheme = NULL;
    size_t slen = 0;
    int scheme_ok = host_markdown_url_scheme_ok(href, &scheme, &slen);
    int launched = scheme_ok ? host_markdown_launch_external(href) : -1;
    int ok = scheme_ok && launched == 0;

    printf("info code_markdown_link action=external link_index=%d kind=%s "
           "scheme=%s ok=%d reason=%s row_id=\"%s\" source=%s\n",
           idx, kind, scheme_ok ? scheme : "unsupported", ok,
           !scheme_ok ? "unsafe_url" : (launched == 0 ? "" : "launch_failed"),
           row->id ? row->id : "", src);
    fflush(stdout);
    if (!ok)
      host_yell(h, src, "Link unavailable");
    return 1;
  }
  if (strcmp(kind, "file") == 0) {
    char pathbuf[1024];
    char esc[1024];
    char fields[1400];
    size_t n = 0;
    const char *p = href;
    int ok;

    while (p[n] && p[n] != '#' && p[n] != '?' &&
           n + 1 < sizeof(pathbuf)) {
      unsigned char c = (unsigned char)p[n];

      if (c < 0x20 || c == 0x7f || c == '\\' || c == '%')
        break;
      pathbuf[n] = p[n];
      n++;
    }
    pathbuf[n] = '\0';
    if (!pathbuf[0] || pathbuf[0] == '/' ||
        (n >= 2 && pathbuf[1] == ':')) {
      printf("info code_markdown_link action=file link_index=%d kind=file "
             "ok=0 reason=unsafe_path row_id=\"%s\" source=%s\n",
             idx, row->id ? row->id : "", src);
      fflush(stdout);
      return 1;
    }
    if (json_escape_string(pathbuf, esc, sizeof(esc)) != 0)
      return 1;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"replace\":true", esc);
    ok = host_send_window_request(h, "open-file", fields);
    if (ok)
      ok = service_client_last_ok(h->svc);
    printf("info code_markdown_link action=file link_index=%d kind=file "
           "path=\"%s\" ok=%d row_id=\"%s\" source=%s\n",
           idx, pathbuf, ok, row->id ? row->id : "", src);
    fflush(stdout);
    if (!ok)
      host_yell(h, src, "Link target unavailable");
    return 1;
  }
  return 0;
}

int host_markdown_pointer_click(Host *h, const ServiceView *v,
                                const ServicePane *p, const ServiceViewEntry *ae,
                                int line, int logical_col,
                                const char *source) {
  int idx;
  int focus;

  (void)v;
  (void)p;
  if (!h || !ae || !host_entry_is_markdown(ae))
    return 0;
  idx = host_markdown_link_at(ae, line, logical_col);
  if (idx < 0) {
    printf("info host_markdown_pointer action=noop source=%s region=body "
           "reason=non_link line=%d col=%d link_index=-1 link_count=%d\n",
           source ? source : "pointer", line, logical_col,
           ae->markdown.n_links);
    fflush(stdout);
    return 0;
  }
  focus = host_markdown_focus_index(h, ae);
  host_markdown_set_focus(h, ae, idx);
  printf("info host_markdown_pointer action=select source=%s region=link "
         "line=%d col=%d link_index=%d link_count=%d prev_focus=%d\n",
         source ? source : "pointer", line, logical_col, idx,
         ae->markdown.n_links, focus);
  fflush(stdout);
  return host_markdown_open_link(h, idx, 1, source ? source : "pointer");
}

/* ---------- keys ---------- */

int host_markdown_key(Host *h, const ServiceViewEntry *e, const char *tok,
                      const char *source) {
  const char *src = source ? source : "key";

  if (!h || !e || !tok)
    return 0;
  if (strcmp(tok, "j") == 0 || strcmp(tok, "Down") == 0 ||
      strcmp(tok, "C-n") == 0 || strcmp(tok, "n") == 0) {
    host_scroll_by(h, 1);
    return 1;
  }
  if (strcmp(tok, "k") == 0 || strcmp(tok, "Up") == 0 ||
      strcmp(tok, "C-p") == 0 || strcmp(tok, "p") == 0) {
    host_scroll_by(h, -1);
    return 1;
  }
  {
    int pdir = host_display_page_key_dir(tok);

    if (pdir != 0) {
      host_scroll_page_dir(h, pdir, src, tok);
      return 1;
    }
  }
  if (strcmp(tok, "Home") == 0 || strcmp(tok, "A-<") == 0) {
    host_scroll_by(h, -1000000);
    return 1;
  }
  if (strcmp(tok, "End") == 0 || strcmp(tok, "A->") == 0) {
    host_scroll_by(h, 1000000);
    return 1;
  }
  if (strcmp(tok, "e") == 0) {
    (void)host_markdown_edit_action(h, src);
    return 1;
  }
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
      strcmp(tok, "o") == 0) {
    (void)host_markdown_open_link(h, -1, 0, src);
    return 1;
  }
  if (strcmp(tok, "Tab") == 0 || strcmp(tok, "C-i") == 0 ||
      strcmp(tok, "]") == 0) {
    (void)host_markdown_link_move(h, 1, src);
    return 1;
  }
  if (strcmp(tok, "Shift-Tab") == 0 || strcmp(tok, "Backtab") == 0 ||
      strcmp(tok, "ISO_Left_Tab") == 0 || strcmp(tok, "[") == 0) {
    (void)host_markdown_link_move(h, -1, src);
    return 1;
  }
  if (strcmp(tok, "r") == 0 || strcmp(tok, "g") == 0) {
    (void)host_markdown_reload(h, src);
    return 1;
  }
  if (strcmp(tok, "q") == 0) {
    (void)host_service_bury_action(h, src);
    return 1;
  }
  if (strcmp(tok, "Escape") == 0 || strcmp(tok, "Esc") == 0 ||
      strcmp(tok, "C-g") == 0)
    return 1;
  host_key_empty(h, tok, src);
  return 1;
}

/* ---------- script hooks ---------- */

static int host_markdown_script_link_index(Host *h, const char *tok,
                                           int *out_index) {
  const ServiceViewEntry *ae = host_focused_entry(h);
  long n;

  *out_index = -1;
  if (!ae || !host_entry_is_markdown(ae) || !tok || !tok[0])
    return 0;
  if (strcmp(tok, "next") == 0) {
    (void)host_markdown_link_move(h, 1, "script");
    *out_index = host_markdown_focus_index(h, ae);
    return 1;
  }
  if (strcmp(tok, "prev") == 0) {
    (void)host_markdown_link_move(h, -1, "script");
    *out_index = host_markdown_focus_index(h, ae);
    return 1;
  }
  {
    char *end = NULL;
    n = strtol(tok, &end, 10);
    if (!end || *end != '\0' || n < 0)
      return 0;
    *out_index = (int)n;
    return 1;
  }
}

int host_markdown_script(Host *h, char *rest) {
  char *c = rest;
  char action[64];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "status") == 0) {
    host_markdown_log_status(h, "script");
    return 0;
  }
  if (strcmp(action, "render") == 0 || strcmp(action, "rich") == 0) {
    if (!host_markdown_render_current(h, "script"))
      return -1;
    return 0;
  }
  if (strcmp(action, "edit") == 0) {
    if (!host_markdown_edit_action(h, "script"))
      return -1;
    return 0;
  }
  if (strcmp(action, "reload") == 0 || strcmp(action, "revert") == 0) {
    if (!host_markdown_reload(h, "script"))
      return -1;
    return 0;
  }
  if (strcmp(action, "open") == 0) {
    char path[1024];
    char open_in[32];
    char orient[32];
    char flag[32];
    int replace = 1;

    if (!split_script_word(&c, path, sizeof(path)))
      return -1;
    open_in[0] = '\0';
    orient[0] = '\0';
    while (split_script_word(&c, flag, sizeof(flag))) {
      if (strcmp(flag, "current") == 0 || strcmp(flag, "split") == 0)
        snprintf(open_in, sizeof(open_in), "%s", flag);
      else if (strcmp(flag, "vertical") == 0 || strcmp(flag, "horizontal") == 0)
        snprintf(orient, sizeof(orient), "%s", flag);
      else if (strcmp(flag, "replace") == 0)
        replace = 1;
      else if (strcmp(flag, "noreplace") == 0)
        replace = 0;
      else
        return -1;
    }
    if (!host_markdown_open_path(h, path, open_in, orient, replace, "script"))
      return -1;
    return 0;
  }
  if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0) {
    int idx;

    if (!host_markdown_script_link_index(h, action, &idx))
      return -1;
    return 0;
  }
  if (strcmp(action, "link") == 0 || strcmp(action, "activate") == 0) {
    char tok[64];
    char *end = NULL;
    long n;

    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "next") == 0) {
        (void)host_markdown_link_move(h, 1, "script");
        return 0;
      }
      if (strcmp(tok, "prev") == 0) {
        (void)host_markdown_link_move(h, -1, "script");
        return 0;
      }
      n = strtol(tok, &end, 10);
      if (!end || *end != '\0' || n < 0)
        return -1;
      if (!host_markdown_open_link(h, (int)n, 1, "script"))
        return -1;
      return 0;
    }
    if (!host_markdown_open_link(h, -1, 0, "script"))
      return -1;
    return 0;
  }
  if (strcmp(action, "link-next") == 0) {
    (void)host_markdown_link_move(h, 1, "script");
    return 0;
  }
  if (strcmp(action, "link-prev") == 0) {
    (void)host_markdown_link_move(h, -1, "script");
    return 0;
  }
  return -1;
}
