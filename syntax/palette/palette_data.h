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
 *   4 gruvbox-dark     ("gruvbox-dark")
 *   5 gruvbox-light    ("gruvbox-light")
 *   6 catppuccin-mocha ("catppuccin-mocha")
 *   7 catppuccin-latte ("catppuccin-latte")
 *   8 nord-dark        ("nord-dark")
 *   9 nord-light       ("nord-light")
 *  10 tokyo-night      ("tokyo-night")
 *  11 tokyo-day        ("tokyo-day")
 *  12 kanagawa-wave    ("kanagawa-wave")
 *  13 kanagawa-lotus   ("kanagawa-lotus")
 *  14 everforest-dark  ("everforest-dark")
 *  15 everforest-light ("everforest-light")
 *
 * Eight families (16 palettes): Solarized (legacy dark/light), modern,
 * gruvbox, catppuccin (Mocha/Latte), nord, tokyo (Night/Day), kanagawa
 * (Wave/Lotus), everforest. Solarized lexical classes preserve the
 * M7-T12/M7-T25 host behavior and Solarized tree-sitter classes preserve the
 * M7-T18 bridge token palette; modern and the extended theme packs use the
 * same class colors for lexical UI and tree-sitter spans so there is no
 * theme/family divergence on a window.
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
  TRICH_PALETTE_GRUVBOX_DARK = 4,
  TRICH_PALETTE_GRUVBOX_LIGHT = 5,
  TRICH_PALETTE_CATPPUCCIN_MOCHA = 6,
  TRICH_PALETTE_CATPPUCCIN_LATTE = 7,
  TRICH_PALETTE_NORD_DARK = 8,
  TRICH_PALETTE_NORD_LIGHT = 9,
  TRICH_PALETTE_TOKYO_NIGHT = 10,
  TRICH_PALETTE_TOKYO_DAY = 11,
  TRICH_PALETTE_KANAGAWA_WAVE = 12,
  TRICH_PALETTE_KANAGAWA_LOTUS = 13,
  TRICH_PALETTE_EVERFOREST_DARK = 14,
  TRICH_PALETTE_EVERFOREST_LIGHT = 15,
  TRICH_PALETTE_COUNT = 16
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
  X(pane_divider, 0x83, 0x94, 0x96) \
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
  X(pane_divider, 0x65, 0x7b, 0x83) \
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
  X(status_bg, 0x27, 0x29, 0x2d) \
  X(status_border, 0x30, 0x36, 0x3d) \
  X(prompt_bg, 0x13, 0x29, 0x42) \
  X(prompt_border, 0x58, 0xa6, 0xff) \
  X(pane_divider, 0x8b, 0x94, 0x9e) \
  X(tab_bg, 0x27, 0x29, 0x2d) \
  X(tab_bg_focused, 0x18, 0x39, 0x60) \
  X(pane_focus_border, 0x58, 0xa6, 0xff) \
  X(pane_focus_top, 0x58, 0xa6, 0xff) \
  X(text_primary, 0xc9, 0xd1, 0xd9) \
  X(text_dim, 0x8b, 0x94, 0x9e) \
  X(text_emph, 0xf0, 0xf6, 0xfc) \
  X(tab_text, 0x8b, 0x94, 0x9e) \
  X(cursor, 0xff, 0xa6, 0x57) \
  X(dir_selected_bg, 0x18, 0x39, 0x60) \
  X(code_selected_bg, 0x18, 0x39, 0x60) \
  X(selection_bg, 0x18, 0x39, 0x60) \
  X(diff_add_bg, 0x10, 0x37, 0x13) \
  X(diff_del_bg, 0x56, 0x1c, 0x19) \
  X(diff_replace_bg, 0x34, 0x2a, 0x0f) \
  X(overlay_bg, 0x27, 0x29, 0x2d) \
  X(overlay_border, 0x58, 0xa6, 0xff) \
  X(overlay_selected_bg, 0x18, 0x39, 0x60) \
  X(active_line, 0xff, 0xa6, 0x57) \
  X(active_line_dim, 0x6e, 0x4d, 0x31) \
  X(gutter_bg, 0x27, 0x29, 0x2d) \
  X(gutter_fg, 0x8b, 0x94, 0x9e) \
  X(gutter_border, 0x53, 0x59, 0x5f) \
  X(gutter_active_bg, 0x0d, 0x11, 0x17) \
  X(gutter_active_fg, 0xff, 0xa6, 0x57) \
  X(gutter_active_dim_fg, 0x58, 0xa6, 0xff) \
  X(dir_dir, 0x79, 0xc0, 0xff) \
  X(dir_file, 0x7e, 0xe7, 0x87) \
  X(dir_link, 0xd2, 0xa8, 0xff) \
  X(dir_link_broken, 0xff, 0x7b, 0x72)

#define TRICH_PAL_MODERN_LIGHT_UI(X) \
  X(background, 0xff, 0xff, 0xff) \
  X(status_bg, 0xea, 0xea, 0xea) \
  X(status_border, 0xd0, 0xd7, 0xde) \
  X(prompt_bg, 0xe9, 0xef, 0xf6) \
  X(prompt_border, 0x09, 0x69, 0xda) \
  X(pane_divider, 0x57, 0x60, 0x6a) \
  X(tab_bg, 0xea, 0xea, 0xea) \
  X(tab_bg_focused, 0xd1, 0xde, 0xee) \
  X(pane_focus_border, 0x09, 0x69, 0xda) \
  X(pane_focus_top, 0x09, 0x69, 0xda) \
  X(text_primary, 0x24, 0x29, 0x2f) \
  X(text_dim, 0x57, 0x60, 0x6a) \
  X(text_emph, 0x1f, 0x23, 0x28) \
  X(tab_text, 0x57, 0x60, 0x6a) \
  X(cursor, 0xbc, 0x4c, 0x00) \
  X(dir_selected_bg, 0xd1, 0xde, 0xee) \
  X(code_selected_bg, 0xd1, 0xde, 0xee) \
  X(selection_bg, 0xd1, 0xde, 0xee) \
  X(diff_add_bg, 0xd2, 0xf0, 0xdb) \
  X(diff_del_bg, 0xf6, 0xe4, 0xe6) \
  X(diff_replace_bg, 0xf2, 0xe7, 0xd7) \
  X(overlay_bg, 0xea, 0xea, 0xea) \
  X(overlay_border, 0x09, 0x69, 0xda) \
  X(overlay_selected_bg, 0xd1, 0xde, 0xee) \
  X(active_line, 0xbc, 0x4c, 0x00) \
  X(active_line_dim, 0xe4, 0xb7, 0x99) \
  X(gutter_bg, 0xea, 0xea, 0xea) \
  X(gutter_fg, 0x57, 0x60, 0x6a) \
  X(gutter_border, 0xce, 0xcf, 0xd1) \
  X(gutter_active_bg, 0xff, 0xff, 0xff) \
  X(gutter_active_fg, 0xbc, 0x4c, 0x00) \
  X(gutter_active_dim_fg, 0x09, 0x69, 0xda) \
  X(dir_dir, 0x09, 0x69, 0xda) \
  X(dir_file, 0x1a, 0x7f, 0x37) \
  X(dir_link, 0x82, 0x50, 0xdf) \
  X(dir_link_broken, 0xcf, 0x22, 0x2e)

#define TRICH_PAL_GRUVBOX_DARK_UI(X) \
  X(background, 0x28, 0x28, 0x28) \
  X(status_bg, 0x3c, 0x3a, 0x35) \
  X(status_border, 0x50, 0x49, 0x45) \
  X(prompt_bg, 0x1f, 0x3f, 0x33) \
  X(prompt_border, 0x83, 0xa5, 0x98) \
  X(pane_divider, 0xa8, 0x99, 0x84) \
  X(tab_bg, 0x3c, 0x3a, 0x35) \
  X(tab_bg_focused, 0x24, 0x50, 0x3f) \
  X(pane_focus_border, 0x83, 0xa5, 0x98) \
  X(pane_focus_top, 0x83, 0xa5, 0x98) \
  X(text_primary, 0xeb, 0xdb, 0xb2) \
  X(text_dim, 0xa8, 0x99, 0x84) \
  X(text_emph, 0xfb, 0xf1, 0xc7) \
  X(tab_text, 0xa8, 0x99, 0x84) \
  X(cursor, 0xd6, 0x5d, 0x0e) \
  X(dir_selected_bg, 0x24, 0x50, 0x3f) \
  X(code_selected_bg, 0x24, 0x50, 0x3f) \
  X(selection_bg, 0x24, 0x50, 0x3f) \
  X(diff_add_bg, 0x41, 0x42, 0x13) \
  X(diff_del_bg, 0x74, 0x25, 0x22) \
  X(diff_replace_bg, 0x4c, 0x39, 0x16) \
  X(overlay_bg, 0x3c, 0x3a, 0x35) \
  X(overlay_border, 0x83, 0xa5, 0x98) \
  X(overlay_selected_bg, 0x24, 0x50, 0x3f) \
  X(active_line, 0xd6, 0x5d, 0x0e) \
  X(active_line_dim, 0x6e, 0x3d, 0x1e) \
  X(gutter_bg, 0x3c, 0x3a, 0x35) \
  X(gutter_fg, 0xa8, 0x99, 0x84) \
  X(gutter_border, 0x69, 0x61, 0x55) \
  X(gutter_active_bg, 0x28, 0x28, 0x28) \
  X(gutter_active_fg, 0xd6, 0x5d, 0x0e) \
  X(gutter_active_dim_fg, 0x83, 0xa5, 0x98) \
  X(dir_dir, 0x83, 0xa5, 0x98) \
  X(dir_file, 0xb8, 0xbb, 0x26) \
  X(dir_link, 0xd3, 0x86, 0x9b) \
  X(dir_link_broken, 0xfb, 0x49, 0x34)

#define TRICH_PAL_GRUVBOX_LIGHT_UI(X) \
  X(background, 0xfb, 0xf1, 0xc7) \
  X(status_bg, 0xe6, 0xdd, 0xb7) \
  X(status_border, 0xbd, 0xae, 0x93) \
  X(prompt_bg, 0xcb, 0xe5, 0xea) \
  X(prompt_border, 0x07, 0x66, 0x78) \
  X(pane_divider, 0x6f, 0x62, 0x56) \
  X(tab_bg, 0xe6, 0xdd, 0xb7) \
  X(tab_bg_focused, 0xab, 0xd8, 0xe0) \
  X(pane_focus_border, 0x07, 0x66, 0x78) \
  X(pane_focus_top, 0x07, 0x66, 0x78) \
  X(text_primary, 0x3c, 0x38, 0x36) \
  X(text_dim, 0x6f, 0x62, 0x56) \
  X(text_emph, 0x28, 0x28, 0x28) \
  X(tab_text, 0x6f, 0x62, 0x56) \
  X(cursor, 0xaf, 0x3a, 0x03) \
  X(dir_selected_bg, 0xab, 0xd8, 0xe0) \
  X(code_selected_bg, 0xab, 0xd8, 0xe0) \
  X(selection_bg, 0xab, 0xd8, 0xe0) \
  X(diff_add_bg, 0xe1, 0xde, 0xa4) \
  X(diff_del_bg, 0xee, 0xd5, 0xd4) \
  X(diff_replace_bg, 0xeb, 0xd9, 0xc2) \
  X(overlay_bg, 0xe6, 0xdd, 0xb7) \
  X(overlay_border, 0x07, 0x66, 0x78) \
  X(overlay_selected_bg, 0xab, 0xd8, 0xe0) \
  X(active_line, 0xaf, 0x3a, 0x03) \
  X(active_line_dim, 0xdd, 0xa8, 0x79) \
  X(gutter_bg, 0xe6, 0xdd, 0xb7) \
  X(gutter_fg, 0x6f, 0x62, 0x56) \
  X(gutter_border, 0xce, 0xc5, 0xa3) \
  X(gutter_active_bg, 0xfb, 0xf1, 0xc7) \
  X(gutter_active_fg, 0xaf, 0x3a, 0x03) \
  X(gutter_active_dim_fg, 0x07, 0x66, 0x78) \
  X(dir_dir, 0x07, 0x66, 0x78) \
  X(dir_file, 0x79, 0x74, 0x0e) \
  X(dir_link, 0x8f, 0x3f, 0x71) \
  X(dir_link_broken, 0x9d, 0x00, 0x06)

#define TRICH_PAL_CATPPUCCIN_MOCHA_UI(X) \
  X(background, 0x1e, 0x1e, 0x2e) \
  X(status_bg, 0x35, 0x32, 0x3c) \
  X(status_border, 0x31, 0x32, 0x44) \
  X(prompt_bg, 0x1a, 0x32, 0x59) \
  X(prompt_border, 0x89, 0xb4, 0xfa) \
  X(pane_divider, 0xa6, 0xad, 0xc8) \
  X(tab_bg, 0x35, 0x32, 0x3c) \
  X(tab_bg_focused, 0x1e, 0x40, 0x79) \
  X(pane_focus_border, 0x89, 0xb4, 0xfa) \
  X(pane_focus_top, 0x89, 0xb4, 0xfa) \
  X(text_primary, 0xcd, 0xd6, 0xf4) \
  X(text_dim, 0xa6, 0xad, 0xc8) \
  X(text_emph, 0xf5, 0xe0, 0xdc) \
  X(tab_text, 0xa6, 0xad, 0xc8) \
  X(cursor, 0xfa, 0xb3, 0x87) \
  X(dir_selected_bg, 0x1e, 0x40, 0x79) \
  X(code_selected_bg, 0x1e, 0x40, 0x79) \
  X(selection_bg, 0x1e, 0x40, 0x79) \
  X(diff_add_bg, 0x17, 0x42, 0x13) \
  X(diff_del_bg, 0x68, 0x1e, 0x33) \
  X(diff_replace_bg, 0x42, 0x33, 0x13) \
  X(overlay_bg, 0x35, 0x32, 0x3c) \
  X(overlay_border, 0x89, 0xb4, 0xfa) \
  X(overlay_selected_bg, 0x1e, 0x40, 0x79) \
  X(active_line, 0xfa, 0xb3, 0x87) \
  X(active_line_dim, 0x76, 0x5a, 0x52) \
  X(gutter_bg, 0x35, 0x32, 0x3c) \
  X(gutter_fg, 0xa6, 0xad, 0xc8) \
  X(gutter_border, 0x66, 0x68, 0x7a) \
  X(gutter_active_bg, 0x1e, 0x1e, 0x2e) \
  X(gutter_active_fg, 0xfa, 0xb3, 0x87) \
  X(gutter_active_dim_fg, 0x89, 0xb4, 0xfa) \
  X(dir_dir, 0x89, 0xdc, 0xeb) \
  X(dir_file, 0xa6, 0xe3, 0xa1) \
  X(dir_link, 0xcb, 0xa6, 0xf7) \
  X(dir_link_broken, 0xf3, 0x8b, 0xa8)

#define TRICH_PAL_CATPPUCCIN_LATTE_UI(X) \
  X(background, 0xef, 0xf1, 0xf5) \
  X(status_bg, 0xdb, 0xdd, 0xe1) \
  X(status_border, 0xbc, 0xc0, 0xcc) \
  X(prompt_bg, 0xda, 0xe1, 0xf0) \
  X(prompt_border, 0x1e, 0x66, 0xf5) \
  X(pane_divider, 0x5c, 0x5f, 0x77) \
  X(tab_bg, 0xdb, 0xdd, 0xe1) \
  X(tab_bg_focused, 0xc5, 0xd1, 0xe9) \
  X(pane_focus_border, 0x1e, 0x66, 0xf5) \
  X(pane_focus_top, 0x1e, 0x66, 0xf5) \
  X(text_primary, 0x4c, 0x4f, 0x69) \
  X(text_dim, 0x5c, 0x5f, 0x77) \
  X(text_emph, 0x20, 0x23, 0x33) \
  X(tab_text, 0x5c, 0x5f, 0x77) \
  X(cursor, 0xc4, 0x5f, 0x00) \
  X(dir_selected_bg, 0xc5, 0xd1, 0xe9) \
  X(code_selected_bg, 0xc5, 0xd1, 0xe9) \
  X(selection_bg, 0xc5, 0xd1, 0xe9) \
  X(diff_add_bg, 0xbe, 0xe6, 0xb5) \
  X(diff_del_bg, 0xf1, 0xd5, 0xdb) \
  X(diff_replace_bg, 0xea, 0xd9, 0xc1) \
  X(overlay_bg, 0xdb, 0xdd, 0xe1) \
  X(overlay_border, 0x1e, 0x66, 0xf5) \
  X(overlay_selected_bg, 0xc5, 0xd1, 0xe9) \
  X(active_line, 0xc4, 0x5f, 0x00) \
  X(active_line_dim, 0xde, 0xb7, 0x93) \
  X(gutter_bg, 0xdb, 0xdd, 0xe1) \
  X(gutter_fg, 0x5c, 0x5f, 0x77) \
  X(gutter_border, 0xc2, 0xc4, 0xcb) \
  X(gutter_active_bg, 0xef, 0xf1, 0xf5) \
  X(gutter_active_fg, 0xc4, 0x5f, 0x00) \
  X(gutter_active_dim_fg, 0x1e, 0x66, 0xf5) \
  X(dir_dir, 0x17, 0x92, 0x99) \
  X(dir_file, 0x40, 0xa0, 0x2b) \
  X(dir_link, 0x88, 0x39, 0xef) \
  X(dir_link_broken, 0xd2, 0x0f, 0x39)

#define TRICH_PAL_NORD_DARK_UI(X) \
  X(background, 0x2e, 0x34, 0x40) \
  X(status_bg, 0x41, 0x45, 0x4f) \
  X(status_border, 0x43, 0x4c, 0x5e) \
  X(prompt_bg, 0x19, 0x4a, 0x57) \
  X(prompt_border, 0x88, 0xc0, 0xd0) \
  X(pane_divider, 0xa3, 0xab, 0xb8) \
  X(tab_bg, 0x41, 0x45, 0x4f) \
  X(tab_bg_focused, 0x1b, 0x5a, 0x6c) \
  X(pane_focus_border, 0x88, 0xc0, 0xd0) \
  X(pane_focus_top, 0x88, 0xc0, 0xd0) \
  X(text_primary, 0xd8, 0xde, 0xe9) \
  X(text_dim, 0xa3, 0xab, 0xb8) \
  X(text_emph, 0xec, 0xef, 0xf4) \
  X(tab_text, 0xa3, 0xab, 0xb8) \
  X(cursor, 0xd0, 0x87, 0x70) \
  X(dir_selected_bg, 0x1b, 0x5a, 0x6c) \
  X(code_selected_bg, 0x1b, 0x5a, 0x6c) \
  X(selection_bg, 0x1b, 0x5a, 0x6c) \
  X(diff_add_bg, 0x37, 0x52, 0x20) \
  X(diff_del_bg, 0x88, 0x27, 0x31) \
  X(diff_replace_bg, 0x59, 0x44, 0x1a) \
  X(overlay_bg, 0x41, 0x45, 0x4f) \
  X(overlay_border, 0x88, 0xc0, 0xd0) \
  X(overlay_selected_bg, 0x1b, 0x5a, 0x6c) \
  X(active_line, 0xd0, 0x87, 0x70) \
  X(active_line_dim, 0x6f, 0x55, 0x53) \
  X(gutter_bg, 0x41, 0x45, 0x4f) \
  X(gutter_fg, 0xa3, 0xab, 0xb8) \
  X(gutter_border, 0x69, 0x6e, 0x79) \
  X(gutter_active_bg, 0x2e, 0x34, 0x40) \
  X(gutter_active_fg, 0xd0, 0x87, 0x70) \
  X(gutter_active_dim_fg, 0x81, 0xa1, 0xc1) \
  X(dir_dir, 0x88, 0xc0, 0xd0) \
  X(dir_file, 0xa3, 0xbe, 0x8c) \
  X(dir_link, 0xb4, 0x8e, 0xad) \
  X(dir_link_broken, 0xbf, 0x61, 0x6a)

#define TRICH_PAL_NORD_LIGHT_UI(X) \
  X(background, 0xec, 0xef, 0xf4) \
  X(status_bg, 0xd8, 0xdb, 0xe0) \
  X(status_border, 0xc8, 0xd0, 0xda) \
  X(prompt_bg, 0xd5, 0xe0, 0xee) \
  X(prompt_border, 0x5e, 0x81, 0xac) \
  X(pane_divider, 0x4c, 0x56, 0x6a) \
  X(tab_bg, 0xd8, 0xdb, 0xe0) \
  X(tab_bg_focused, 0xbe, 0xd0, 0xe7) \
  X(pane_focus_border, 0x5e, 0x81, 0xac) \
  X(pane_focus_top, 0x5e, 0x81, 0xac) \
  X(text_primary, 0x2e, 0x34, 0x40) \
  X(text_dim, 0x4c, 0x56, 0x6a) \
  X(text_emph, 0x1f, 0x24, 0x30) \
  X(tab_text, 0x4c, 0x56, 0x6a) \
  X(cursor, 0xb3, 0x5c, 0x3a) \
  X(dir_selected_bg, 0xbe, 0xd0, 0xe7) \
  X(code_selected_bg, 0xbe, 0xd0, 0xe7) \
  X(selection_bg, 0xbe, 0xd0, 0xe7) \
  X(diff_add_bg, 0xc3, 0xe3, 0xac) \
  X(diff_del_bg, 0xf0, 0xd2, 0xd5) \
  X(diff_replace_bg, 0xe7, 0xd8, 0xb7) \
  X(overlay_bg, 0xd8, 0xdb, 0xe0) \
  X(overlay_border, 0x5e, 0x81, 0xac) \
  X(overlay_selected_bg, 0xbe, 0xd0, 0xe7) \
  X(active_line, 0xb3, 0x5c, 0x3a) \
  X(active_line_dim, 0xd5, 0xb4, 0xaa) \
  X(gutter_bg, 0xd8, 0xdb, 0xe0) \
  X(gutter_fg, 0x4c, 0x56, 0x6a) \
  X(gutter_border, 0xbe, 0xc2, 0xc8) \
  X(gutter_active_bg, 0xec, 0xef, 0xf4) \
  X(gutter_active_fg, 0xb3, 0x5c, 0x3a) \
  X(gutter_active_dim_fg, 0x5e, 0x81, 0xac) \
  X(dir_dir, 0x3b, 0x7f, 0x8f) \
  X(dir_file, 0x5c, 0x8a, 0x3c) \
  X(dir_link, 0x7a, 0x5a, 0x92) \
  X(dir_link_broken, 0xbf, 0x61, 0x6a)

#define TRICH_PAL_TOKYO_NIGHT_UI(X) \
  X(background, 0x1a, 0x1b, 0x26) \
  X(status_bg, 0x2f, 0x30, 0x37) \
  X(status_border, 0x29, 0x2e, 0x42) \
  X(prompt_bg, 0x1a, 0x2e, 0x58) \
  X(prompt_border, 0x7a, 0xa2, 0xf7) \
  X(pane_divider, 0x9a, 0xa5, 0xce) \
  X(tab_bg, 0x2f, 0x30, 0x37) \
  X(tab_bg_focused, 0x1e, 0x3c, 0x7b) \
  X(pane_focus_border, 0x7a, 0xa2, 0xf7) \
  X(pane_focus_top, 0x7a, 0xa2, 0xf7) \
  X(text_primary, 0xc0, 0xca, 0xf5) \
  X(text_dim, 0x9a, 0xa5, 0xce) \
  X(text_emph, 0xff, 0xff, 0xff) \
  X(tab_text, 0x9a, 0xa5, 0xce) \
  X(cursor, 0xff, 0x9e, 0x64) \
  X(dir_selected_bg, 0x1e, 0x3c, 0x7b) \
  X(code_selected_bg, 0x1e, 0x3c, 0x7b) \
  X(selection_bg, 0x1e, 0x3c, 0x7b) \
  X(diff_add_bg, 0x28, 0x3c, 0x11) \
  X(diff_del_bg, 0x64, 0x1d, 0x2a) \
  X(diff_replace_bg, 0x42, 0x2f, 0x13) \
  X(overlay_bg, 0x2f, 0x30, 0x37) \
  X(overlay_border, 0x7a, 0xa2, 0xf7) \
  X(overlay_selected_bg, 0x1e, 0x3c, 0x7b) \
  X(active_line, 0xff, 0x9e, 0x64) \
  X(active_line_dim, 0x76, 0x4f, 0x3f) \
  X(gutter_bg, 0x2f, 0x30, 0x37) \
  X(gutter_fg, 0x89, 0x93, 0xb8) \
  X(gutter_border, 0x5e, 0x64, 0x7c) \
  X(gutter_active_bg, 0x1a, 0x1b, 0x26) \
  X(gutter_active_fg, 0xff, 0x9e, 0x64) \
  X(gutter_active_dim_fg, 0x7a, 0xa2, 0xf7) \
  X(dir_dir, 0x7d, 0xcf, 0xff) \
  X(dir_file, 0x9e, 0xce, 0x6a) \
  X(dir_link, 0xbb, 0x9a, 0xf7) \
  X(dir_link_broken, 0xf7, 0x76, 0x8e)

#define TRICH_PAL_TOKYO_DAY_UI(X) \
  X(background, 0xe1, 0xe2, 0xe7) \
  X(status_bg, 0xce, 0xcf, 0xd4) \
  X(status_border, 0xb8, 0xbc, 0xc8) \
  X(prompt_bg, 0xc6, 0xd4, 0xe8) \
  X(prompt_border, 0x2e, 0x7d, 0xe9) \
  X(pane_divider, 0x4f, 0x5d, 0x86) \
  X(tab_bg, 0xce, 0xcf, 0xd4) \
  X(tab_bg_focused, 0xb0, 0xc5, 0xe2) \
  X(pane_focus_border, 0x2e, 0x7d, 0xe9) \
  X(pane_focus_top, 0x2e, 0x7d, 0xe9) \
  X(text_primary, 0x2d, 0x3f, 0x6e) \
  X(text_dim, 0x4f, 0x5d, 0x86) \
  X(text_emph, 0x1a, 0x1b, 0x26) \
  X(tab_text, 0x4f, 0x5d, 0x86) \
  X(cursor, 0xb1, 0x5c, 0x00) \
  X(dir_selected_bg, 0xb0, 0xc5, 0xe2) \
  X(code_selected_bg, 0xb0, 0xc5, 0xe2) \
  X(selection_bg, 0xb0, 0xc5, 0xe2) \
  X(diff_add_bg, 0xb4, 0xd9, 0x8e) \
  X(diff_del_bg, 0xeb, 0xc4, 0xcd) \
  X(diff_replace_bg, 0xe2, 0xca, 0xa9) \
  X(overlay_bg, 0xce, 0xcf, 0xd4) \
  X(overlay_border, 0x2e, 0x7d, 0xe9) \
  X(overlay_selected_bg, 0xb0, 0xc5, 0xe2) \
  X(active_line, 0xb1, 0x5c, 0x00) \
  X(active_line_dim, 0xce, 0xac, 0x8b) \
  X(gutter_bg, 0xce, 0xcf, 0xd4) \
  X(gutter_fg, 0x4f, 0x5d, 0x86) \
  X(gutter_border, 0xb6, 0xb8, 0xc2) \
  X(gutter_active_bg, 0xe1, 0xe2, 0xe7) \
  X(gutter_active_fg, 0xb1, 0x5c, 0x00) \
  X(gutter_active_dim_fg, 0x2e, 0x7d, 0xe9) \
  X(dir_dir, 0x2e, 0x7d, 0xe9) \
  X(dir_file, 0x58, 0x75, 0x39) \
  X(dir_link, 0x98, 0x54, 0xf1) \
  X(dir_link_broken, 0xf5, 0x2a, 0x65)

#define TRICH_PAL_KANAGAWA_WAVE_UI(X) \
  X(background, 0x1f, 0x1f, 0x28) \
  X(status_bg, 0x34, 0x33, 0x33) \
  X(status_border, 0x36, 0x36, 0x46) \
  X(prompt_bg, 0x1b, 0x31, 0x5d) \
  X(prompt_border, 0x7e, 0x9c, 0xd8) \
  X(pane_divider, 0xa6, 0xa3, 0x8c) \
  X(tab_bg, 0x34, 0x33, 0x33) \
  X(tab_bg_focused, 0x1f, 0x3f, 0x7f) \
  X(pane_focus_border, 0x7e, 0x9c, 0xd8) \
  X(pane_focus_top, 0x7e, 0x9c, 0xd8) \
  X(text_primary, 0xdc, 0xd7, 0xba) \
  X(text_dim, 0xa6, 0xa3, 0x8c) \
  X(text_emph, 0xf2, 0xec, 0xbc) \
  X(tab_text, 0xa6, 0xa3, 0x8c) \
  X(cursor, 0xff, 0xa0, 0x66) \
  X(dir_selected_bg, 0x1f, 0x3f, 0x7f) \
  X(code_selected_bg, 0x1f, 0x3f, 0x7f) \
  X(selection_bg, 0x1f, 0x3f, 0x7f) \
  X(diff_add_bg, 0x2b, 0x3f, 0x12) \
  X(diff_del_bg, 0x6a, 0x1f, 0x21) \
  X(diff_replace_bg, 0x44, 0x33, 0x14) \
  X(overlay_bg, 0x34, 0x33, 0x33) \
  X(overlay_border, 0x7e, 0x9c, 0xd8) \
  X(overlay_selected_bg, 0x1f, 0x3f, 0x7f) \
  X(active_line, 0xff, 0xa0, 0x66) \
  X(active_line_dim, 0x79, 0x53, 0x41) \
  X(gutter_bg, 0x34, 0x33, 0x33) \
  X(gutter_fg, 0xa6, 0xa3, 0x8c) \
  X(gutter_border, 0x66, 0x64, 0x58) \
  X(gutter_active_bg, 0x1f, 0x1f, 0x28) \
  X(gutter_active_fg, 0xff, 0xa0, 0x66) \
  X(gutter_active_dim_fg, 0x7e, 0x9c, 0xd8) \
  X(dir_dir, 0x7f, 0xb4, 0xca) \
  X(dir_file, 0x98, 0xbb, 0x6c) \
  X(dir_link, 0x95, 0x7f, 0xb8) \
  X(dir_link_broken, 0xc3, 0x40, 0x43)

#define TRICH_PAL_KANAGAWA_LOTUS_UI(X) \
  X(background, 0xf2, 0xec, 0xbc) \
  X(status_bg, 0xde, 0xd9, 0xad) \
  X(status_border, 0xc9, 0xbf, 0x97) \
  X(prompt_bg, 0xd0, 0xd5, 0xde) \
  X(prompt_border, 0x4d, 0x69, 0x9b) \
  X(pane_divider, 0x62, 0x5f, 0x52) \
  X(tab_bg, 0xde, 0xd9, 0xad) \
  X(tab_bg_focused, 0xbc, 0xcb, 0xe6) \
  X(pane_focus_border, 0x4d, 0x69, 0x9b) \
  X(pane_focus_top, 0x4d, 0x69, 0x9b) \
  X(text_primary, 0x54, 0x54, 0x64) \
  X(text_dim, 0x62, 0x5f, 0x52) \
  X(text_emph, 0x1f, 0x1f, 0x28) \
  X(tab_text, 0x62, 0x5f, 0x52) \
  X(cursor, 0xc4, 0x69, 0x00) \
  X(dir_selected_bg, 0xbc, 0xcb, 0xe6) \
  X(code_selected_bg, 0xbc, 0xcb, 0xe6) \
  X(selection_bg, 0xbc, 0xcb, 0xe6) \
  X(diff_add_bg, 0xc7, 0xdd, 0xa9) \
  X(diff_del_bg, 0xdc, 0xd2, 0xd4) \
  X(diff_replace_bg, 0xe4, 0xd4, 0xad) \
  X(overlay_bg, 0xde, 0xd9, 0xad) \
  X(overlay_border, 0x4d, 0x69, 0x9b) \
  X(overlay_selected_bg, 0xbc, 0xcb, 0xe6) \
  X(active_line, 0xc4, 0x69, 0x00) \
  X(active_line_dim, 0xe0, 0xb8, 0x71) \
  X(gutter_bg, 0xde, 0xd9, 0xad) \
  X(gutter_fg, 0x62, 0x5f, 0x52) \
  X(gutter_border, 0xc5, 0xc0, 0x9a) \
  X(gutter_active_bg, 0xf2, 0xec, 0xbc) \
  X(gutter_active_fg, 0xc4, 0x69, 0x00) \
  X(gutter_active_dim_fg, 0x4d, 0x69, 0x9b) \
  X(dir_dir, 0x4d, 0x69, 0x9b) \
  X(dir_file, 0x6f, 0x89, 0x4e) \
  X(dir_link, 0x62, 0x4c, 0x83) \
  X(dir_link_broken, 0xc8, 0x40, 0x53)

#define TRICH_PAL_EVERFOREST_DARK_UI(X) \
  X(background, 0x2d, 0x35, 0x3b) \
  X(status_bg, 0x41, 0x46, 0x47) \
  X(status_border, 0x4f, 0x58, 0x5e) \
  X(prompt_bg, 0x20, 0x4b, 0x45) \
  X(prompt_border, 0x7f, 0xbb, 0xb3) \
  X(pane_divider, 0x9d, 0xa9, 0xa0) \
  X(tab_bg, 0x41, 0x46, 0x47) \
  X(tab_bg_focused, 0x17, 0x5d, 0x54) \
  X(pane_focus_border, 0x7f, 0xbb, 0xb3) \
  X(pane_focus_top, 0x7f, 0xbb, 0xb3) \
  X(text_primary, 0xd3, 0xc6, 0xaa) \
  X(text_dim, 0x9d, 0xa9, 0xa0) \
  X(text_emph, 0xf4, 0xf0, 0xd9) \
  X(tab_text, 0x9d, 0xa9, 0xa0) \
  X(cursor, 0xe6, 0x98, 0x75) \
  X(dir_selected_bg, 0x17, 0x5d, 0x54) \
  X(code_selected_bg, 0x17, 0x5d, 0x54) \
  X(selection_bg, 0x17, 0x5d, 0x54) \
  X(diff_add_bg, 0x3b, 0x51, 0x18) \
  X(diff_del_bg, 0x89, 0x28, 0x29) \
  X(diff_replace_bg, 0x59, 0x44, 0x1a) \
  X(overlay_bg, 0x41, 0x46, 0x47) \
  X(overlay_border, 0x7f, 0xbb, 0xb3) \
  X(overlay_selected_bg, 0x17, 0x5d, 0x54) \
  X(active_line, 0xe6, 0x98, 0x75) \
  X(active_line_dim, 0x77, 0x5d, 0x52) \
  X(gutter_bg, 0x41, 0x46, 0x47) \
  X(gutter_fg, 0x9d, 0xa9, 0xa0) \
  X(gutter_border, 0x66, 0x6e, 0x6a) \
  X(gutter_active_bg, 0x2d, 0x35, 0x3b) \
  X(gutter_active_fg, 0xe6, 0x98, 0x75) \
  X(gutter_active_dim_fg, 0x7f, 0xbb, 0xb3) \
  X(dir_dir, 0x7f, 0xbb, 0xb3) \
  X(dir_file, 0xa7, 0xc0, 0x80) \
  X(dir_link, 0xd6, 0x99, 0xb6) \
  X(dir_link_broken, 0xe6, 0x7e, 0x80)

#define TRICH_PAL_EVERFOREST_LIGHT_UI(X) \
  X(background, 0xf3, 0xea, 0xd3) \
  X(status_bg, 0xe6, 0xde, 0xc8) \
  X(status_border, 0xcd, 0xc3, 0xaa) \
  X(prompt_bg, 0xc9, 0xde, 0xe9) \
  X(prompt_border, 0x3a, 0x94, 0xc5) \
  X(pane_divider, 0x68, 0x75, 0x6f) \
  X(tab_bg, 0xe6, 0xde, 0xc8) \
  X(tab_bg_focused, 0xbd, 0xd8, 0xe7) \
  X(pane_focus_border, 0x3a, 0x94, 0xc5) \
  X(pane_focus_top, 0x3a, 0x94, 0xc5) \
  X(text_primary, 0x5c, 0x6a, 0x72) \
  X(text_dim, 0x68, 0x75, 0x6f) \
  X(text_emph, 0x2d, 0x35, 0x3b) \
  X(tab_text, 0x68, 0x75, 0x6f) \
  X(cursor, 0xc8, 0x5e, 0x12) \
  X(dir_selected_bg, 0xbd, 0xd8, 0xe7) \
  X(code_selected_bg, 0xbd, 0xd8, 0xe7) \
  X(selection_bg, 0xbd, 0xd8, 0xe7) \
  X(diff_add_bg, 0xd3, 0xdb, 0x94) \
  X(diff_del_bg, 0xef, 0xce, 0xcf) \
  X(diff_replace_bg, 0xe6, 0xd3, 0xb4) \
  X(overlay_bg, 0xe6, 0xde, 0xc8) \
  X(overlay_border, 0x3a, 0x94, 0xc5) \
  X(overlay_selected_bg, 0xbd, 0xd8, 0xe7) \
  X(active_line, 0xc8, 0x5e, 0x12) \
  X(active_line_dim, 0xe2, 0xb2, 0x86) \
  X(gutter_bg, 0xe6, 0xde, 0xc8) \
  X(gutter_fg, 0x68, 0x75, 0x6f) \
  X(gutter_border, 0xcd, 0xc7, 0xb5) \
  X(gutter_active_bg, 0xf3, 0xea, 0xd3) \
  X(gutter_active_fg, 0xc8, 0x5e, 0x12) \
  X(gutter_active_dim_fg, 0x3a, 0x94, 0xc5) \
  X(dir_dir, 0x3a, 0x94, 0xc5) \
  X(dir_file, 0x89, 0x9c, 0x01) \
  X(dir_link, 0xa4, 0x4a, 0x9e) \
  X(dir_link_broken, 0xf8, 0x55, 0x52)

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
  {
    .canonical_id = "gruvbox-dark",
    .legacy_theme = NULL,
    .family = "gruvbox",
    .mode = "dark",
    TRICH_PAL_GRUVBOX_DARK_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xeb, 0xdb, 0xb2),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x92, 0x83, 0x74),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xfb, 0x49, 0x34),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0xb8, 0xbb, 0x26),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xd3, 0x86, 0x9b),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0xfa, 0xbd, 0x2f),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xfe, 0x80, 0x19),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xd7, 0x99, 0x21),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x83, 0xa5, 0x98),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x8e, 0xc0, 0x7c),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xbd, 0xae, 0x93),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xda, 0x5f, 0x5a),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0xb8, 0xbb, 0x26),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xda, 0x5f, 0x5a),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xd7, 0x99, 0x21),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0xfa, 0xbd, 0x2f),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xeb, 0xdb, 0xb2),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xeb, 0xdb, 0xb2),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x8c, 0x87, 0x74),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xfb, 0x49, 0x34),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0xb8, 0xbb, 0x26),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xd3, 0x86, 0x9b),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0xfa, 0xbd, 0x2f),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xfe, 0x80, 0x19),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xd5, 0xc4, 0xa1),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xd7, 0x99, 0x21),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x83, 0xa5, 0x98),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x8e, 0xc0, 0x7c),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xb4, 0x74, 0x83),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xbd, 0xae, 0x93),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xe4, 0x56, 0x49),
    },
    .background_primary = TRICH_PAL_RGB(0x28, 0x28, 0x28),
    .background_extra = { TRICH_PAL_RGB(0x32, 0x30, 0x2f), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "gruvbox-light",
    .legacy_theme = NULL,
    .family = "gruvbox",
    .mode = "light",
    TRICH_PAL_GRUVBOX_LIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x3c, 0x38, 0x36),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x6f, 0x62, 0x56),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x9d, 0x00, 0x06),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x78, 0x73, 0x0e),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x8f, 0x3f, 0x71),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x9c, 0x65, 0x11),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xaf, 0x3a, 0x03),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xa0, 0x5a, 0x00),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x07, 0x66, 0x78),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x8f, 0x3f, 0x71),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x50, 0x49, 0x45),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xcc, 0x24, 0x1d),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x78, 0x73, 0x0e),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xcc, 0x24, 0x1d),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xa0, 0x5a, 0x00),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x9c, 0x65, 0x11),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x3c, 0x38, 0x36),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x3c, 0x38, 0x36),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x6f, 0x62, 0x56),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x9d, 0x00, 0x06),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x7f, 0x70, 0x0e),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x8f, 0x3f, 0x71),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x07, 0x66, 0x78),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xaf, 0x3a, 0x03),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x50, 0x49, 0x45),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x99, 0x65, 0x1c),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x21, 0x5a, 0x6b),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x7a, 0x40, 0x6b),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x85, 0x5a, 0x7a),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x45, 0x4b, 0x33),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xcc, 0x24, 0x1d),
    },
    .background_primary = TRICH_PAL_RGB(0xfb, 0xf1, 0xc7),
    .background_extra = { TRICH_PAL_RGB(0xeb, 0xdb, 0xb2), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "catppuccin-mocha",
    .legacy_theme = NULL,
    .family = "catppuccin",
    .mode = "dark",
    TRICH_PAL_CATPPUCCIN_MOCHA_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xcd, 0xd6, 0xf4),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x93, 0x99, 0xb2),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xcb, 0xa6, 0xf7),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0xa6, 0xe3, 0xa1),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xfa, 0xb3, 0x87),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x89, 0xb4, 0xfa),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x89, 0xdc, 0xeb),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xf9, 0xe2, 0xaf),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xf5, 0xc2, 0xe7),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0xb4, 0xbe, 0xfe),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xba, 0xc2, 0xde),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xf3, 0x8b, 0xa8),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0xa6, 0xe3, 0xa1),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xf3, 0x8b, 0xa8),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xf9, 0xe2, 0xaf),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x89, 0xb4, 0xfa),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xcd, 0xd6, 0xf4),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xcd, 0xd6, 0xf4),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x93, 0x99, 0xb2),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xcb, 0xa6, 0xf7),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0xa6, 0xe3, 0xa1),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xfa, 0xb3, 0x87),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x89, 0xb4, 0xfa),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x89, 0xdc, 0xeb),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xba, 0xc2, 0xde),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xf9, 0xe2, 0xaf),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xf5, 0xc2, 0xe7),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0xb4, 0xbe, 0xfe),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xf2, 0xcd, 0xcd),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xa6, 0xad, 0xc8),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xf3, 0x8b, 0xa8),
    },
    .background_primary = TRICH_PAL_RGB(0x1e, 0x1e, 0x2e),
    .background_extra = { TRICH_PAL_RGB(0x18, 0x18, 0x25), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "catppuccin-latte",
    .legacy_theme = NULL,
    .family = "catppuccin",
    .mode = "light",
    TRICH_PAL_CATPPUCCIN_LATTE_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x4c, 0x4f, 0x69),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x6c, 0x6f, 0x85),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x88, 0x39, 0xef),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x37, 0x8a, 0x25),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xce, 0x51, 0x09),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x1e, 0x66, 0xf5),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x15, 0x86, 0x8d),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xa9, 0x6c, 0x16),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xb2, 0x5a, 0x9a),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x60, 0x71, 0xd5),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x5c, 0x5f, 0x77),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xd2, 0x0f, 0x39),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x37, 0x8a, 0x25),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xd2, 0x0f, 0x39),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xa9, 0x6c, 0x16),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x1e, 0x66, 0xf5),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x4c, 0x4f, 0x69),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x4c, 0x4f, 0x69),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x6c, 0x6f, 0x85),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x88, 0x39, 0xef),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x3e, 0x88, 0x30),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xc2, 0x5a, 0x00),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x1e, 0x66, 0xf5),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x20, 0x85, 0x8e),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x5c, 0x5f, 0x77),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x9a, 0x6b, 0x00),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xc1, 0x48, 0xb0),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x62, 0x6e, 0xde),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x9a, 0x4a, 0x9e),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x60, 0x56, 0x64),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xd2, 0x0f, 0x39),
    },
    .background_primary = TRICH_PAL_RGB(0xef, 0xf1, 0xf5),
    .background_extra = { TRICH_PAL_RGB(0xe6, 0xe9, 0xef), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "nord-dark",
    .legacy_theme = NULL,
    .family = "nord",
    .mode = "dark",
    TRICH_PAL_NORD_DARK_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xd8, 0xde, 0xe9),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0xa3, 0xab, 0xb8),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x81, 0xa1, 0xc1),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0xa3, 0xbe, 0x8c),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xb4, 0x8e, 0xad),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x8f, 0xbc, 0xbb),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x88, 0xc0, 0xd0),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xeb, 0xcb, 0x8b),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xd0, 0x88, 0x71),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0xb4, 0x8e, 0xad),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xd8, 0xde, 0xe9),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xce, 0x87, 0x8e),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0xa3, 0xbe, 0x8c),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xce, 0x87, 0x8e),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xeb, 0xcb, 0x8b),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x8f, 0xbc, 0xbb),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xd8, 0xde, 0xe9),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xd8, 0xde, 0xe9),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0xa3, 0xab, 0xb8),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x81, 0xa1, 0xc1),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0xa3, 0xbe, 0x8c),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xae, 0x92, 0xad),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x8f, 0xbc, 0xbb),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x88, 0xc0, 0xd0),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xeb, 0xe5, 0xf0),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xeb, 0xcb, 0x8b),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xd0, 0x8d, 0x6c),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0xc3, 0x93, 0xa8),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xcc, 0x8e, 0x81),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xea, 0xfa, 0xeb),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xcc, 0x8a, 0x97),
    },
    .background_primary = TRICH_PAL_RGB(0x2e, 0x34, 0x40),
    .background_extra = { TRICH_PAL_RGB(0x3b, 0x42, 0x52), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "nord-light",
    .legacy_theme = NULL,
    .family = "nord",
    .mode = "light",
    TRICH_PAL_NORD_LIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x2e, 0x34, 0x40),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x5c, 0x66, 0x78),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x59, 0x7b, 0xa3),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x58, 0x84, 0x3a),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0x8a, 0x5d, 0x99),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x3b, 0x7f, 0x8f),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x3f, 0x7f, 0x99),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0x8a, 0x6a, 0x1f),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xb3, 0x5c, 0x3a),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x7a, 0x5a, 0x92),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x3b, 0x42, 0x52),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xb7, 0x5d, 0x66),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x58, 0x84, 0x3a),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xb7, 0x5d, 0x66),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0x8a, 0x6a, 0x1f),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x3b, 0x7f, 0x8f),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x2e, 0x34, 0x40),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x2e, 0x34, 0x40),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x5c, 0x66, 0x78),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x5c, 0x78, 0xad),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x5b, 0x83, 0x3f),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0x8a, 0x5d, 0x99),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x3b, 0x7f, 0x8f),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x43, 0x6c, 0x87),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x3b, 0x42, 0x52),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x8a, 0x6a, 0x1f),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xb3, 0x5c, 0x3a),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x74, 0x5e, 0x92),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x9b, 0x4f, 0x8a),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x4c, 0x56, 0x6a),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xb5, 0x5c, 0x73),
    },
    .background_primary = TRICH_PAL_RGB(0xec, 0xef, 0xf4),
    .background_extra = { TRICH_PAL_RGB(0xe5, 0xe9, 0xf0), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "tokyo-night",
    .legacy_theme = NULL,
    .family = "tokyo",
    .mode = "dark",
    TRICH_PAL_TOKYO_NIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xc0, 0xca, 0xf5),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x69, 0x71, 0x96),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xbb, 0x9a, 0xf7),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x9e, 0xce, 0x6a),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xff, 0x9e, 0x64),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x7a, 0xa2, 0xf7),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x7d, 0xcf, 0xff),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xe0, 0xaf, 0x68),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xff, 0x9e, 0x64),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x89, 0xdd, 0xff),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xa9, 0xb1, 0xd6),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xf7, 0x76, 0x8e),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x9e, 0xce, 0x6a),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xf7, 0x76, 0x8e),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xe0, 0xaf, 0x68),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x7a, 0xa2, 0xf7),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xc0, 0xca, 0xf5),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xc0, 0xca, 0xf5),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x73, 0x7a, 0xa2),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xbb, 0x9a, 0xf7),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x9e, 0xce, 0x6a),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xff, 0x9e, 0x64),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x7a, 0xa2, 0xf7),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x7d, 0xcf, 0xff),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xa9, 0xb1, 0xd6),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xe0, 0xaf, 0x68),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xf5, 0xab, 0x72),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x89, 0xe3, 0xfb),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x9d, 0x7c, 0xd8),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xbd, 0xb8, 0xd2),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xf7, 0x76, 0x8e),
    },
    .background_primary = TRICH_PAL_RGB(0x1a, 0x1b, 0x26),
    .background_extra = { TRICH_PAL_RGB(0x16, 0x16, 0x1e), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "tokyo-day",
    .legacy_theme = NULL,
    .family = "tokyo",
    .mode = "light",
    TRICH_PAL_TOKYO_DAY_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x2d, 0x3f, 0x6e),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x5a, 0x64, 0x88),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x84, 0x49, 0xd2),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x56, 0x73, 0x38),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xa3, 0x55, 0x00),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x27, 0x69, 0xc4),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x00, 0x71, 0x97),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0x82, 0x64, 0x3a),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xcb, 0x23, 0x54),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x78, 0x47, 0xbd),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x4f, 0x5d, 0x86),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xcc, 0x1f, 0x49),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x56, 0x73, 0x38),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xcc, 0x1f, 0x49),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0x82, 0x64, 0x3a),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x27, 0x69, 0xc4),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x2d, 0x3f, 0x6e),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x2d, 0x3f, 0x6e),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x5a, 0x64, 0x88),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x7f, 0x47, 0xe0),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x58, 0x6f, 0x3d),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xa4, 0x55, 0x0a),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x28, 0x66, 0xcc),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x00, 0x71, 0x97),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x45, 0x63, 0x89),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x80, 0x65, 0x46),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xc1, 0x2c, 0x74),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x78, 0x47, 0xbd),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xa3, 0x43, 0x9c),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x4f, 0x58, 0x79),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xca, 0x24, 0x4a),
    },
    .background_primary = TRICH_PAL_RGB(0xe1, 0xe2, 0xe7),
    .background_extra = { TRICH_PAL_RGB(0xd0, 0xd2, 0xd9), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "kanagawa-wave",
    .legacy_theme = NULL,
    .family = "kanagawa",
    .mode = "dark",
    TRICH_PAL_KANAGAWA_WAVE_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xdc, 0xd7, 0xba),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x78, 0x77, 0x6f),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x95, 0x7f, 0xb8),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x98, 0xbb, 0x6c),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xff, 0xa0, 0x66),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x7e, 0x9c, 0xd8),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x7f, 0xb4, 0xca),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xe6, 0xc3, 0x84),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xff, 0xa0, 0x66),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x93, 0x7a, 0xa7),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xc8, 0xc0, 0x93),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xc7, 0x4d, 0x50),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x98, 0xbb, 0x6c),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xc7, 0x4d, 0x50),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xe6, 0xc3, 0x84),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x7e, 0x9c, 0xd8),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xdc, 0xd7, 0xba),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xdc, 0xd7, 0xba),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x72, 0x7d, 0x61),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x95, 0x7f, 0xb8),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x98, 0xbb, 0x6c),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xff, 0xa0, 0x66),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x7e, 0x9c, 0xd8),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x7f, 0xb4, 0xca),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xc8, 0xc0, 0x93),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xe6, 0xc3, 0x84),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xf7, 0xa2, 0x7a),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x93, 0x80, 0xa3),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xd2, 0x7e, 0x99),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xc6, 0xc2, 0xa8),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xd1, 0x46, 0x41),
    },
    .background_primary = TRICH_PAL_RGB(0x1f, 0x1f, 0x28),
    .background_extra = { TRICH_PAL_RGB(0x16, 0x16, 0x1d), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "kanagawa-lotus",
    .legacy_theme = NULL,
    .family = "kanagawa",
    .mode = "light",
    TRICH_PAL_KANAGAWA_LOTUS_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x54, 0x54, 0x64),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x6e, 0x6a, 0x5e),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0x62, 0x4c, 0x83),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x61, 0x77, 0x44),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xa9, 0x5a, 0x00),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x4d, 0x69, 0x9b),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x4c, 0x76, 0x77),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0x84, 0x6c, 0x2d),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xa6, 0x55, 0x71),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x7a, 0x5a, 0x92),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x4a, 0x4a, 0x52),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xc6, 0x3f, 0x52),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x61, 0x77, 0x44),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xc6, 0x3f, 0x52),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0x84, 0x6c, 0x2d),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x4d, 0x69, 0x9b),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x54, 0x54, 0x64),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x54, 0x54, 0x64),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x6e, 0x6a, 0x5e),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0x62, 0x4c, 0x83),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x64, 0x75, 0x4a),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xa9, 0x5b, 0x0a),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x4d, 0x69, 0x9b),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x4e, 0x74, 0x7f),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x4a, 0x4a, 0x52),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x82, 0x6d, 0x39),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xa6, 0x54, 0x7f),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x7a, 0x5a, 0x92),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0x91, 0x53, 0x77),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x39, 0x3d, 0x52),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xc8, 0x3a, 0x57),
    },
    .background_primary = TRICH_PAL_RGB(0xf2, 0xec, 0xbc),
    .background_extra = { TRICH_PAL_RGB(0xe7, 0xdb, 0xa0), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "everforest-dark",
    .legacy_theme = NULL,
    .family = "everforest",
    .mode = "dark",
    TRICH_PAL_EVERFOREST_DARK_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0xd3, 0xc6, 0xaa),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x8b, 0x97, 0x8f),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xe6, 0x7e, 0x80),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0xa7, 0xc0, 0x80),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xd6, 0x99, 0xb6),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x7f, 0xbb, 0xb3),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0xe6, 0x98, 0x75),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0xdb, 0xbc, 0x7f),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0x83, 0xc0, 0x92),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0xb4, 0xa7, 0xd1),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0xb8, 0xb5, 0xa1),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xe7, 0x70, 0x71),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0xa7, 0xc0, 0x80),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xe7, 0x70, 0x71),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0xdb, 0xbc, 0x7f),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x7f, 0xbb, 0xb3),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0xd3, 0xc6, 0xaa),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0xd3, 0xc6, 0xaa),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x85, 0x9e, 0x81),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xe6, 0x7e, 0x80),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0xa7, 0xc0, 0x80),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xd6, 0x99, 0xb6),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x7f, 0xbb, 0xb3),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0xe6, 0x98, 0x75),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0xb8, 0xb5, 0xa1),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0xdb, 0xbc, 0x7f),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0x83, 0xc0, 0x92),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0xb4, 0xa7, 0xd1),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xd0, 0xa0, 0xa3),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0xb9, 0xba, 0xb6),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xe6, 0x74, 0x62),
    },
    .background_primary = TRICH_PAL_RGB(0x2d, 0x35, 0x3b),
    .background_extra = { TRICH_PAL_RGB(0x34, 0x3f, 0x44), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
  {
    .canonical_id = "everforest-light",
    .legacy_theme = NULL,
    .family = "everforest",
    .mode = "light",
    TRICH_PAL_EVERFOREST_LIGHT_UI(TRICH_PAL_UI_FIELD_INIT)
    .lexical = {
      [TRICH_PAL_LEX_PLAIN] = TRICH_PAL_RGB(0x5c, 0x6a, 0x72),
      [TRICH_PAL_LEX_COMMENT] = TRICH_PAL_RGB(0x6c, 0x77, 0x72),
      [TRICH_PAL_LEX_KEYWORD] = TRICH_PAL_RGB(0xa4, 0x4a, 0x9e),
      [TRICH_PAL_LEX_STRING] = TRICH_PAL_RGB(0x6b, 0x7a, 0x01),
      [TRICH_PAL_LEX_NUMBER] = TRICH_PAL_RGB(0xba, 0x57, 0x11),
      [TRICH_PAL_LEX_TYPE] = TRICH_PAL_RGB(0x30, 0x7b, 0xa4),
      [TRICH_PAL_LEX_FUNCTION] = TRICH_PAL_RGB(0x46, 0x7e, 0x79),
      [TRICH_PAL_LEX_CONSTANT] = TRICH_PAL_RGB(0x99, 0x6a, 0x1b),
      [TRICH_PAL_LEX_REGEXP] = TRICH_PAL_RGB(0xbb, 0x51, 0x6e),
      [TRICH_PAL_LEX_PREPROC] = TRICH_PAL_RGB(0x8f, 0x5b, 0x9e),
      [TRICH_PAL_LEX_OPERATOR] = TRICH_PAL_RGB(0x4d, 0x56, 0x5c),
      [TRICH_PAL_LEX_ERROR] = TRICH_PAL_RGB(0xcc, 0x43, 0x47),
      [TRICH_PAL_LEX_DIFF_ADD] = TRICH_PAL_RGB(0x6b, 0x7a, 0x01),
      [TRICH_PAL_LEX_DIFF_DEL] = TRICH_PAL_RGB(0xcc, 0x43, 0x47),
      [TRICH_PAL_LEX_DIFF_HEADER] = TRICH_PAL_RGB(0x99, 0x6a, 0x1b),
      [TRICH_PAL_LEX_DIFF_HUNK] = TRICH_PAL_RGB(0x30, 0x7b, 0xa4),
      [TRICH_PAL_LEX_CONTEXT] = TRICH_PAL_RGB(0x5c, 0x6a, 0x72),
    },
    .ts = {
      [TRICH_PAL_TS_PLAIN] = TRICH_PAL_RGB(0x5c, 0x6a, 0x72),
      [TRICH_PAL_TS_COMMENT] = TRICH_PAL_RGB(0x6e, 0x74, 0x79),
      [TRICH_PAL_TS_KEYWORD] = TRICH_PAL_RGB(0xa4, 0x4a, 0x9e),
      [TRICH_PAL_TS_STRING] = TRICH_PAL_RGB(0x6f, 0x79, 0x05),
      [TRICH_PAL_TS_NUMBER] = TRICH_PAL_RGB(0xba, 0x57, 0x1b),
      [TRICH_PAL_TS_TYPE] = TRICH_PAL_RGB(0x32, 0x79, 0xad),
      [TRICH_PAL_TS_FUNCTION] = TRICH_PAL_RGB(0x48, 0x7c, 0x82),
      [TRICH_PAL_TS_VARIABLE] = TRICH_PAL_RGB(0x4d, 0x56, 0x5c),
      [TRICH_PAL_TS_CONSTANT] = TRICH_PAL_RGB(0x98, 0x6b, 0x26),
      [TRICH_PAL_TS_REGEXP] = TRICH_PAL_RGB(0xb7, 0x4f, 0x7a),
      [TRICH_PAL_TS_PREPROCESSOR] = TRICH_PAL_RGB(0x8f, 0x5b, 0x9e),
      [TRICH_PAL_TS_META] = TRICH_PAL_RGB(0xae, 0x55, 0x67),
      [TRICH_PAL_TS_OPERATOR] = TRICH_PAL_RGB(0x4e, 0x46, 0x4e),
      [TRICH_PAL_TS_ERROR] = TRICH_PAL_RGB(0xcb, 0x42, 0x54),
    },
    .background_primary = TRICH_PAL_RGB(0xf3, 0xea, 0xd3),
    .background_extra = { TRICH_PAL_RGB(0xea, 0xe1, 0xc7), TRICH_PAL_RGB(0, 0, 0) },
    .background_extra_count = 1,
  },
};

#undef TRICH_PAL_RGB_ENTRY

#endif /* TRICH_PALETTE_DATA_H */
