/* Trich built-in palette registry: single C source of truth for host UI,
 * lexical syntax, and the tree-sitter bridge token classes.
 *
 * Included by host-wayland/host_render.c (UI + lexical + host tree-sitter
 * tinting) and syntax/host_bridge.c (public trich_host_palette API).  JSON
 * mirrors under syntax/palette/ are checked against this table by
 * syntax/host_bridge_check.sh (token + UI/lexical metadata sync).
 *
 * Ordering is stable and also feeds the host visual/assist cache hash:
 *   0 solarized-dark   (legacy "dark", canonical "solarized-dark")
 *   1 solarized-light  (legacy "light", canonical "solarized-light")
 *   2 modern-dark      ("modern-dark")
 *   3 modern-light     ("modern-light")
 *
 * Solarized lexical classes preserve the M7-T12/M7-T25 host behavior and
 * Solarized tree-sitter classes preserve the M7-T18 bridge token palette;
 * modern uses the same accessible class colors for lexical UI and tree-sitter
 * spans so there is no theme/family divergence on a modern window.
 *
 * Active-line underline / cursor (Bred parity): active_line == cursor ==
 * gutter_active_fg in every palette (the focused current-line gutter number's
 * orange accent); active_line_dim is that orange blended 40% over background
 * for inactive editable panes.  gutter_active_dim_fg (inactive pane gutter
 * number) keeps its documented dim-blue value.  palette/check_palette.py
 * enforces the active_line/cursor/gutter_active_fg and 40% dim relations.
 */
#ifndef TRICH_PALETTE_DATA_H
#define TRICH_PALETTE_DATA_H

#include <stdint.h>

enum {
  TRICH_PALETTE_SOLARIZED_DARK = 0,
  TRICH_PALETTE_SOLARIZED_LIGHT = 1,
  TRICH_PALETTE_MODERN_DARK = 2,
  TRICH_PALETTE_MODERN_LIGHT = 3,
  TRICH_PALETTE_COUNT = 4
};

/* Host lexical enum order (host_internal.h SyntaxClass):
 * plain, comment, keyword, string, number, type, function, constant,
 * regexp, preprocessor, operator, error, diff_add, diff_del, diff_header,
 * diff_hunk, context. */
enum {
  TRICH_PAL_LEX_PLAIN = 0,
  TRICH_PAL_LEX_COMMENT,
  TRICH_PAL_LEX_KEYWORD,
  TRICH_PAL_LEX_STRING,
  TRICH_PAL_LEX_NUMBER,
  TRICH_PAL_LEX_TYPE,
  TRICH_PAL_LEX_FUNCTION,
  TRICH_PAL_LEX_CONSTANT,
  TRICH_PAL_LEX_REGEXP,
  TRICH_PAL_LEX_PREPROC,
  TRICH_PAL_LEX_OPERATOR,
  TRICH_PAL_LEX_ERROR,
  TRICH_PAL_LEX_DIFF_ADD,
  TRICH_PAL_LEX_DIFF_DEL,
  TRICH_PAL_LEX_DIFF_HEADER,
  TRICH_PAL_LEX_DIFF_HUNK,
  TRICH_PAL_LEX_CONTEXT,
  TRICH_PAL_LEX_COUNT
};

/* Tree-sitter bridge class order (trich_syntax_class):
 * plain, comment, keyword, string, number, type, function, variable,
 * constant, regexp, preprocessor, meta, operator, error. */
enum {
  TRICH_PAL_TS_PLAIN = 0,
  TRICH_PAL_TS_COMMENT,
  TRICH_PAL_TS_KEYWORD,
  TRICH_PAL_TS_STRING,
  TRICH_PAL_TS_NUMBER,
  TRICH_PAL_TS_TYPE,
  TRICH_PAL_TS_FUNCTION,
  TRICH_PAL_TS_VARIABLE,
  TRICH_PAL_TS_CONSTANT,
  TRICH_PAL_TS_REGEXP,
  TRICH_PAL_TS_PREPROCESSOR,
  TRICH_PAL_TS_META,
  TRICH_PAL_TS_OPERATOR,
  TRICH_PAL_TS_ERROR,
  TRICH_PAL_TS_COUNT
};

typedef struct {
  uint8_t r;
  uint8_t g;
  uint8_t b;
} TrichPaletteRGB;

#define TRICH_PAL_RGB(r, g, b) \
  { (uint8_t)(r), (uint8_t)(g), (uint8_t)(b) }

#define TRICH_PAL_SOLARIZED_DARK_UI(X) \
  X(background, 0x00, 0x2b, 0x36) \
  X(status_bg, 0x15, 0x41, 0x4b) \
  X(status_border, 0x58, 0x6e, 0x75) \
  X(prompt_bg, 0x08, 0x40, 0x48) \
  X(prompt_border, 0x26, 0x8b, 0xd2) \
  X(pane_divider, 0x58, 0x6e, 0x75) \
  X(tab_bg, 0x15, 0x41, 0x4b) \
  X(tab_bg_focused, 0x08, 0x3e, 0x55) \
  X(pane_focus_border, 0x26, 0x8b, 0xd2) \
  X(pane_focus_top, 0x26, 0x8b, 0xd2) \
  X(text_primary, 0x93, 0xa1, 0xa1) \
  X(text_dim, 0x83, 0x94, 0x96) \
  X(text_emph, 0xfd, 0xf6, 0xe3) \
  X(tab_text, 0x83, 0x94, 0x96) \
  X(cursor, 0xdc, 0x32, 0x2f) \
  X(dir_selected_bg, 0x08, 0x3e, 0x55) \
  X(code_selected_bg, 0x08, 0x3e, 0x55) \
  X(selection_bg, 0x08, 0x3e, 0x55) \
  X(diff_add_bg, 0x10, 0x58, 0x5b) \
  X(diff_del_bg, 0x84, 0x2f, 0x32) \
  X(diff_replace_bg, 0x24, 0x3e, 0x2b) \
  X(overlay_bg, 0x15, 0x41, 0x4b) \
  X(overlay_border, 0x26, 0x8b, 0xd2) \
  X(overlay_selected_bg, 0x08, 0x3e, 0x55) \
  X(active_line, 0xdc, 0x32, 0x2f) \
  X(active_line_dim, 0x58, 0x2e, 0x33) \
  X(gutter_bg, 0x15, 0x41, 0x4b) \
  X(gutter_fg, 0x83, 0x94, 0x96) \
  X(gutter_border, 0x24, 0x4d, 0x56) \
  X(gutter_active_bg, 0x00, 0x2b, 0x36) \
  X(gutter_active_fg, 0xdc, 0x32, 0x2f) \
  X(gutter_active_dim_fg, 0x26, 0x8b, 0xd2) \
  X(dir_dir, 0x2a, 0xa1, 0x98) \
  X(dir_file, 0x85, 0x99, 0x00) \
  X(dir_link, 0x6c, 0x71, 0xc4) \
  X(dir_link_broken, 0xdc, 0x32, 0x2f)

#define TRICH_PAL_SOLARIZED_LIGHT_UI(X) \
  X(background, 0xfd, 0xf6, 0xe3) \
  X(status_bg, 0xee, 0xe8, 0xd5) \
  X(status_border, 0x93, 0xa1, 0xa1) \
  X(prompt_bg, 0xe8, 0xea, 0xd8) \
  X(prompt_border, 0x26, 0x8b, 0xd2) \
  X(pane_divider, 0x93, 0xa1, 0xa1) \
  X(tab_bg, 0xee, 0xe8, 0xd5) \
  X(tab_bg_focused, 0xcb, 0xe1, 0xdf) \
  X(pane_focus_border, 0x26, 0x8b, 0xd2) \
  X(pane_focus_top, 0x26, 0x8b, 0xd2) \
  X(text_primary, 0x58, 0x6e, 0x75) \
  X(text_dim, 0x65, 0x7b, 0x83) \
  X(text_emph, 0x00, 0x2b, 0x36) \
  X(tab_text, 0x65, 0x7b, 0x83) \
  X(cursor, 0xdc, 0x32, 0x2f) \
  X(dir_selected_bg, 0xcb, 0xe1, 0xdf) \
  X(code_selected_bg, 0xcb, 0xe1, 0xdf) \
  X(selection_bg, 0xcb, 0xe1, 0xdf) \
  X(diff_add_bg, 0xce, 0xdb, 0xcb) \
  X(diff_del_bg, 0xf3, 0xbb, 0xad) \
  X(diff_replace_bg, 0xef, 0xe0, 0xb6) \
  X(overlay_bg, 0xee, 0xe8, 0xd5) \
  X(overlay_border, 0x26, 0x8b, 0xd2) \
  X(overlay_selected_bg, 0xcb, 0xe1, 0xdf) \
  X(active_line, 0xdc, 0x32, 0x2f) \
  X(active_line_dim, 0xf0, 0xa8, 0x9b) \
  X(gutter_bg, 0xee, 0xe8, 0xd5) \
  X(gutter_fg, 0x65, 0x7b, 0x83) \
  X(gutter_border, 0xef, 0xe9, 0xd8) \
  X(gutter_active_bg, 0xfd, 0xf6, 0xe3) \
  X(gutter_active_fg, 0xdc, 0x32, 0x2f) \
  X(gutter_active_dim_fg, 0x26, 0x8b, 0xd2) \
  X(dir_dir, 0x2a, 0xa1, 0x98) \
  X(dir_file, 0x85, 0x99, 0x00) \
  X(dir_link, 0x6c, 0x71, 0xc4) \
  X(dir_link_broken, 0xdc, 0x32, 0x2f)

#define TRICH_PAL_MODERN_DARK_UI(X) \
  X(background, 0x0d, 0x11, 0x17) \
  X(status_bg, 0x16, 0x1b, 0x22) \
  X(status_border, 0x30, 0x36, 0x3d) \
  X(prompt_bg, 0x1c, 0x21, 0x28) \
  X(prompt_border, 0x58, 0xa6, 0xff) \
  X(pane_divider, 0x30, 0x36, 0x3d) \
  X(tab_bg, 0x16, 0x1b, 0x22) \
  X(tab_bg_focused, 0x1f, 0x3a, 0x5f) \
  X(pane_focus_border, 0x58, 0xa6, 0xff) \
  X(pane_focus_top, 0x58, 0xa6, 0xff) \
  X(text_primary, 0xc9, 0xd1, 0xd9) \
  X(text_dim, 0x8b, 0x94, 0x9e) \
  X(text_emph, 0xf0, 0xf6, 0xfc) \
  X(tab_text, 0x8b, 0x94, 0x9e) \
  X(cursor, 0xff, 0xa6, 0x57) \
  X(dir_selected_bg, 0x1f, 0x3a, 0x5f) \
  X(code_selected_bg, 0x1f, 0x3a, 0x5f) \
  X(selection_bg, 0x1f, 0x3a, 0x5f) \
  X(diff_add_bg, 0x16, 0x3a, 0x2a) \
  X(diff_del_bg, 0x4a, 0x1d, 0x22) \
  X(diff_replace_bg, 0x3d, 0x2e, 0x0a) \
  X(overlay_bg, 0x16, 0x1b, 0x22) \
  X(overlay_border, 0x58, 0xa6, 0xff) \
  X(overlay_selected_bg, 0x1f, 0x3a, 0x5f) \
  X(active_line, 0xff, 0xa6, 0x57) \
  X(active_line_dim, 0x6e, 0x4d, 0x31) \
  X(gutter_bg, 0x16, 0x1b, 0x22) \
  X(gutter_fg, 0x8b, 0x94, 0x9e) \
  X(gutter_border, 0x30, 0x36, 0x3d) \
  X(gutter_active_bg, 0x0d, 0x11, 0x17) \
  X(gutter_active_fg, 0xff, 0xa6, 0x57) \
  X(gutter_active_dim_fg, 0x58, 0xa6, 0xff) \
  X(dir_dir, 0x79, 0xc0, 0xff) \
  X(dir_file, 0x7e, 0xe7, 0x87) \
  X(dir_link, 0xd2, 0xa8, 0xff) \
  X(dir_link_broken, 0xff, 0x7b, 0x72)

#define TRICH_PAL_MODERN_LIGHT_UI(X) \
  X(background, 0xff, 0xff, 0xff) \
  X(status_bg, 0xf6, 0xf8, 0xfa) \
  X(status_border, 0xd0, 0xd7, 0xde) \
  X(prompt_bg, 0xf6, 0xf8, 0xfa) \
  X(prompt_border, 0x09, 0x69, 0xda) \
  X(pane_divider, 0xd0, 0xd7, 0xde) \
  X(tab_bg, 0xf6, 0xf8, 0xfa) \
  X(tab_bg_focused, 0xdd, 0xf4, 0xff) \
  X(pane_focus_border, 0x09, 0x69, 0xda) \
  X(pane_focus_top, 0x09, 0x69, 0xda) \
  X(text_primary, 0x24, 0x29, 0x2f) \
  X(text_dim, 0x57, 0x60, 0x6a) \
  X(text_emph, 0x1f, 0x23, 0x28) \
  X(tab_text, 0x57, 0x60, 0x6a) \
  X(cursor, 0xbc, 0x4c, 0x00) \
  X(dir_selected_bg, 0xdd, 0xf4, 0xff) \
  X(code_selected_bg, 0xdd, 0xf4, 0xff) \
  X(selection_bg, 0xdd, 0xf4, 0xff) \
  X(diff_add_bg, 0xda, 0xfb, 0xe1) \
  X(diff_del_bg, 0xff, 0xeb, 0xe9) \
  X(diff_replace_bg, 0xff, 0xf8, 0xc5) \
  X(overlay_bg, 0xf6, 0xf8, 0xfa) \
  X(overlay_border, 0x09, 0x69, 0xda) \
  X(overlay_selected_bg, 0xdd, 0xf4, 0xff) \
  X(active_line, 0xbc, 0x4c, 0x00) \
  X(active_line_dim, 0xe4, 0xb7, 0x99) \
  X(gutter_bg, 0xf6, 0xf8, 0xfa) \
  X(gutter_fg, 0x57, 0x60, 0x6a) \
  X(gutter_border, 0xd0, 0xd7, 0xde) \
  X(gutter_active_bg, 0xff, 0xff, 0xff) \
  X(gutter_active_fg, 0xbc, 0x4c, 0x00) \
  X(gutter_active_dim_fg, 0x09, 0x69, 0xda) \
  X(dir_dir, 0x09, 0x69, 0xda) \
  X(dir_file, 0x1a, 0x7f, 0x37) \
  X(dir_link, 0x82, 0x50, 0xdf) \
  X(dir_link_broken, 0xcf, 0x22, 0x2e)

#define TRICH_PAL_UI_FIELD_LIST(X) \
  X(background) \
  X(status_bg) \
  X(status_border) \
  X(prompt_bg) \
  X(prompt_border) \
  X(pane_divider) \
  X(tab_bg) \
  X(tab_bg_focused) \
  X(pane_focus_border) \
  X(pane_focus_top) \
  X(text_primary) \
  X(text_dim) \
  X(text_emph) \
  X(tab_text) \
  X(cursor) \
  X(dir_selected_bg) \
  X(code_selected_bg) \
  X(selection_bg) \
  X(diff_add_bg) \
  X(diff_del_bg) \
  X(diff_replace_bg) \
  X(overlay_bg) \
  X(overlay_border) \
  X(overlay_selected_bg) \
  X(active_line) \
  X(active_line_dim) \
  X(gutter_bg) \
  X(gutter_fg) \
  X(gutter_border) \
  X(gutter_active_bg) \
  X(gutter_active_fg) \
  X(gutter_active_dim_fg) \
  X(dir_dir) \
  X(dir_file) \
  X(dir_link) \
  X(dir_link_broken)

#define TRICH_PAL_UI_FIELDS \
  TrichPaletteRGB background; \
  TrichPaletteRGB status_bg; \
  TrichPaletteRGB status_border; \
  TrichPaletteRGB prompt_bg; \
  TrichPaletteRGB prompt_border; \
  TrichPaletteRGB pane_divider; \
  TrichPaletteRGB tab_bg; \
  TrichPaletteRGB tab_bg_focused; \
  TrichPaletteRGB pane_focus_border; \
  TrichPaletteRGB pane_focus_top; \
  TrichPaletteRGB text_primary; \
  TrichPaletteRGB text_dim; \
  TrichPaletteRGB text_emph; \
  TrichPaletteRGB tab_text; \
  TrichPaletteRGB cursor; \
  TrichPaletteRGB dir_selected_bg; \
  TrichPaletteRGB code_selected_bg; \
  TrichPaletteRGB selection_bg; \
  TrichPaletteRGB diff_add_bg; \
  TrichPaletteRGB diff_del_bg; \
  TrichPaletteRGB diff_replace_bg; \
  TrichPaletteRGB overlay_bg; \
  TrichPaletteRGB overlay_border; \
  TrichPaletteRGB overlay_selected_bg; \
  TrichPaletteRGB active_line; \
  TrichPaletteRGB active_line_dim; \
  TrichPaletteRGB gutter_bg; \
  TrichPaletteRGB gutter_fg; \
  TrichPaletteRGB gutter_border; \
  TrichPaletteRGB gutter_active_bg; \
  TrichPaletteRGB gutter_active_fg; \
  TrichPaletteRGB gutter_active_dim_fg; \
  TrichPaletteRGB dir_dir; \
  TrichPaletteRGB dir_file; \
  TrichPaletteRGB dir_link; \
  TrichPaletteRGB dir_link_broken;

typedef struct {
  const char *canonical_id;
  const char *legacy_theme; /* "dark"/"light" for solarized, else NULL */
  const char *family;
  const char *mode;
  TRICH_PAL_UI_FIELDS
  TrichPaletteRGB lexical[TRICH_PAL_LEX_COUNT];
  TrichPaletteRGB ts[TRICH_PAL_TS_COUNT];
  TrichPaletteRGB background_primary;
  TrichPaletteRGB background_extra[2];
  uint32_t background_extra_count;
} TrichPaletteDef;

#define TRICH_PAL_UI_FIELD_INIT(name, r, g, b) \
  .name = TRICH_PAL_RGB(r, g, b),
#define TRICH_PAL_RGB_ENTRY(name, r, g, b) TRICH_PAL_RGB(r, g, b),

static const TrichPaletteDef trich_palette_defs[TRICH_PALETTE_COUNT] = {
  {
    .canonical_id = "solarized-dark",
    .legacy_theme = "dark",
    .family = "solarized",
    .mode = "dark",
    TRICH_PAL_SOLARIZED_DARK_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x93, 0xa1, 0xa1),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0xd3, 0x36, 0x82),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x2a, 0xa1, 0x98),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x85, 0x99, 0x00),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x6c, 0x71, 0xc4),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xcb, 0x4b, 0x16),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xb5, 0x89, 0x00),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x83, 0x94, 0x96),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x93, 0xa1, 0xa1),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xdc, 0x32, 0x2f),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x85, 0x99, 0x00),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xdc, 0x32, 0x2f),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xb5, 0x89, 0x00),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x93, 0xa1, 0xa1),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x93, 0xa1, 0xa1),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0xd8, 0x4d, 0x8e),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x2a, 0xa1, 0x98),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x85, 0x99, 0x00),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x7d, 0x81, 0xc8),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xd1, 0x60, 0x2f),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x83, 0x94, 0x96),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xb5, 0x89, 0x00),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x66, 0xab, 0xd7),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0xb0, 0x7b, 0xd0),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x98, 0x99, 0xcd),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xc0, 0xc0, 0xc0),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xe0, 0x4a, 0x45),
    },
    .background_primary = TRICH_PAL_RGB(0x00, 0x2b, 0x36),
    .background_extra = { TRICH_PAL_RGB(0, 0, 0), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 0,
  },
  {
    .canonical_id = "solarized-light",
    .legacy_theme = "light",
    .family = "solarized",
    .mode = "light",
    TRICH_PAL_SOLARIZED_LIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x58, 0x6e, 0x75),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0xd3, 0x36, 0x82),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x2a, 0xa1, 0x98),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x85, 0x99, 0x00),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x6c, 0x71, 0xc4),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xcb, 0x4b, 0x16),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xb5, 0x89, 0x00),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x65, 0x7b, 0x83),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x58, 0x6e, 0x75),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xdc, 0x32, 0x2f),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x85, 0x99, 0x00),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xdc, 0x32, 0x2f),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xb5, 0x89, 0x00),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x26, 0x8b, 0xd2),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x58, 0x6e, 0x75),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x58, 0x6e, 0x75),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x65, 0x7b, 0x83),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x1b, 0x6e, 0xa3),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x5d, 0x78, 0x10),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x7f, 0x6d, 0x10),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x1d, 0x7e, 0x7b),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xcb, 0x4b, 0x16),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x07, 0x36, 0x42),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xd3, 0x36, 0x82),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x6c, 0x71, 0xc4),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x89, 0x32, 0x67),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x46, 0x58, 0x92),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x42, 0x5f, 0x68),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xdc, 0x32, 0x2f),
    },
    .background_primary = TRICH_PAL_RGB(0xfd, 0xf6, 0xe3),
    .background_extra = { TRICH_PAL_RGB(0xee, 0xe8, 0xd5), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "modern-dark",
    .legacy_theme = NULL,
    .family = "modern",
    .mode = "dark",
    TRICH_PAL_MODERN_DARK_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xc9, 0xd1, 0xd9),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x8b, 0x94, 0x9e),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xff, 0x7b, 0x72),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x7e, 0xe7, 0x87),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x79, 0xc0, 0xff),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x56, 0xd4, 0xdd),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xd2, 0x99, 0x22),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xf2, 0xcc, 0x60),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xa5, 0xd6, 0xff),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0xd2, 0xa8, 0xff),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xff, 0xa6, 0x57),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xf8, 0x51, 0x49),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x7e, 0xe7, 0x87),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xf8, 0x51, 0x49),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xf2, 0xcc, 0x60),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x79, 0xc0, 0xff),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xc9, 0xd1, 0xd9),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xc9, 0xd1, 0xd9),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x8b, 0x94, 0x9e),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xff, 0x7b, 0x72),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x7e, 0xe7, 0x87),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x79, 0xc0, 0xff),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x56, 0xd4, 0xdd),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xd2, 0x99, 0x22),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xe6, 0xed, 0xf3),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xf2, 0xcc, 0x60),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xa5, 0xd6, 0xff),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0xd2, 0xa8, 0xff),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xbc, 0x8c, 0xff),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xff, 0xa6, 0x57),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xf8, 0x51, 0x49),
    },
    .background_primary = TRICH_PAL_RGB(0x0d, 0x11, 0x17),
    .background_extra = { TRICH_PAL_RGB(0x16, 0x1b, 0x22), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "modern-light",
    .legacy_theme = NULL,
    .family = "modern",
    .mode = "light",
    TRICH_PAL_MODERN_LIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x24, 0x29, 0x2f),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x57, 0x60, 0x6a),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xcf, 0x22, 0x2e),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x11, 0x63, 0x29),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x66, 0x39, 0xba),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x1b, 0x7c, 0x83),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x95, 0x38, 0x00),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0x7d, 0x4e, 0x00),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x05, 0x50, 0xae),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x82, 0x50, 0xdf),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x5a, 0x3e, 0x1b),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xb3, 0x1d, 0x28),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x11, 0x63, 0x29),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xb3, 0x1d, 0x28),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0x7d, 0x4e, 0x00),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x66, 0x39, 0xba),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x24, 0x29, 0x2f),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x24, 0x29, 0x2f),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x57, 0x60, 0x6a),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xcf, 0x22, 0x2e),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x11, 0x63, 0x29),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x66, 0x39, 0xba),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x1b, 0x7c, 0x83),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x95, 0x38, 0x00),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x0a, 0x30, 0x69),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x7d, 0x4e, 0x00),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x05, 0x50, 0xae),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x82, 0x50, 0xdf),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x9a, 0x1b, 0x8f),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x5a, 0x3e, 0x1b),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xb3, 0x1d, 0x28),
    },
    .background_primary = TRICH_PAL_RGB(0xff, 0xff, 0xff),
    .background_extra = { TRICH_PAL_RGB(0xf6, 0xf8, 0xfa), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
};

#undef TRICH_PAL_RGB_ENTRY

#endif /* TRICH_PALETTE_DATA_H */
