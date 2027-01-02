/* In-process host logic harness (todo 089): links the production host modules
 * directly and exercises pure/parser/metrics/formatting helpers without Weston
 * or spawning trich-host per case.  Assertions mirror the equivalent E2E
 * checks in feature scripts (kept in the full tier as well). */
#include "host_internal.h"
#include "palette/palette_data.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static int failures = 0;
static int checks = 0;

#define CHECK(cond, msg) do { \
  checks++; \
  if (!(cond)) { \
    fprintf(stderr, "unit: FAIL %s:%d: %s\n", __FILE__, __LINE__, msg); \
    failures++; \
  } \
} while (0)

#define CHECK_STR(got, want, msg) do { \
  checks++; \
  if (strcmp((got), (want)) != 0) { \
    fprintf(stderr, "unit: FAIL %s:%d: %s (got \"%s\" want \"%s\")\n", \
            __FILE__, __LINE__, msg, (got), (want)); \
    failures++; \
  } \
} while (0)

#define CHECK_INT(got, want, msg) do { \
  checks++; \
  if ((got) != (want)) { \
    fprintf(stderr, "unit: FAIL %s:%d: %s (got %d want %d)\n", \
            __FILE__, __LINE__, msg, (int)(got), (int)(want)); \
    failures++; \
  } \
} while (0)

static void test_command_canon(void) {
  char out[64];

  host_command_canon("  Indent   Region\t", out, sizeof(out));
  CHECK_STR(out, "indent region", "command canon trims/collapses/lowercases");
  host_command_canon("C-x\tC-S", out, sizeof(out));
  CHECK_STR(out, "c-x c-s", "command canon tab separator");
  host_command_canon(NULL, out, sizeof(out));
  CHECK_STR(out, "", "command canon NULL");
  host_command_canon("abc", out, 2);
  CHECK_STR(out, "a", "command canon respects cap");
}

static void test_function_key_names(void) {
  CHECK_STR(host_function_key_name(XKB_KEY_F1), "F1", "function key F1");
  CHECK_STR(host_function_key_name(XKB_KEY_F8), "F8", "function key F8");
  CHECK_STR(host_function_key_name(XKB_KEY_F10), "F10", "function key F10");
  CHECK_STR(host_function_key_name(XKB_KEY_F12), "F12", "function key F12");
  CHECK_STR(host_function_key_name(XKB_KEY_F13), "F13", "function key F13");
  CHECK_STR(host_function_key_name(XKB_KEY_F24), "F24", "function key F24");
  CHECK_STR(host_function_key_name(XKB_KEY_KP_F1), "F1", "keypad PF1 maps F1");
  CHECK_STR(host_function_key_name(XKB_KEY_KP_F4), "F4", "keypad PF4 maps F4");
  CHECK(host_function_key_name(XKB_KEY_F25) == NULL, "F25 not tokenized");
  CHECK(host_function_key_name(XKB_KEY_a) == NULL, "letter not function key");
  CHECK(host_function_key_name(XKB_KEY_NoSymbol) == NULL,
        "NoSymbol not function key");
}

static void test_display_metrics(void) {
  int adjust = -1;
  const char *s = "a\xe4\xb8\xad" "e\xcc\x81x"; /* a 中 e combining-acute x */
  const char *t = "a\tb";

  CHECK_INT(host_cp_display_width('A', 1), 1, "ASCII cell width");
  CHECK_INT(host_cp_display_width(0x4e2d, 1), 2, "CJK wide cell width");
  CHECK_INT(host_cp_display_width(0x0301, 1), 0, "combining zero width");
  CHECK_INT(host_cp_display_width(0x1f600, 1), 2, "emoji wide width");
  CHECK_INT(host_cp_display_width(0x4e2d, 0), 1, "invalid byte one cell");
  CHECK_INT(host_cp_display_width(0x01, 1), 1, "control one cell");
  CHECK_INT(display_width_segment(s, strlen(s), &adjust), 5, "UTF8 segment width");
  CHECK_INT(adjust, 1, "UTF8 segment adjust flag");
  CHECK_INT(display_width_segment("abc", 3, &adjust), 3, "ASCII segment width");
  CHECK_INT(adjust, 0, "ASCII segment no adjust");
  CHECK_INT(display_width_segment(t, strlen(t), &adjust), 9, "tab stops width");
  CHECK_INT(adjust, 1, "tab segment adjust");

  /* tab/wide/combining cursor offset mapping */
  CHECK_INT(offset_for_line_text(s, strlen(s), 0), 0, "offset col0");
  CHECK_INT(offset_for_line_text(s, strlen(s), 1), 1, "offset after a");
  CHECK_INT(offset_for_line_text(s, strlen(s), 2), 1, "offset mid wide clamps before glyph");
  CHECK_INT(offset_for_line_text(s, strlen(s), 3), 4, "offset after wide");
  CHECK_INT(offset_for_line_text(s, strlen(s), 4), 7, "offset after e includes combining mark");
  CHECK_INT(offset_for_line_text(t, strlen(t), 8), 2, "offset to tab stop");
  CHECK_INT(offset_for_line_text(t, strlen(t), 10), 3, "offset after tab+b");

  CHECK_INT(count_lines("", 0), 1, "count_lines empty");
  CHECK_INT(count_lines("a\nb\n", 4), 3, "count_lines trailing newline");
  CHECK_INT(host_gutter_number_width(9), 2, "gutter min 2");
  CHECK_INT(host_gutter_number_width(99), 2, "gutter 2 digits");
  CHECK_INT(host_gutter_number_width(100), 3, "gutter 3 digits");
  CHECK_INT(host_gutter_number_width(10000), 5, "gutter 5 digits");
  CHECK_INT(host_gutter_content_rows(3, 0, 20), 3,
            "gutter rows stop at short content");
  CHECK_INT(host_gutter_content_rows(40, 7, 20), 20,
            "gutter rows fill viewport for long content");
  CHECK_INT(host_gutter_content_rows(40, 35, 20), 5,
            "gutter rows stop at scrolled content end");
  CHECK_INT(host_gutter_content_rows(3, 5, 20), 0,
            "gutter rows empty past content");
  CHECK_INT(host_gutter_content_rows(10, 0, 0), 0,
            "gutter rows empty without rows");
}

static void seed_stale_quit_state(Host *h) {
  memset(h, 0, sizeof(*h));
  h->host_prompt_active = 1;
  snprintf(h->host_prompt_kind, sizeof(h->host_prompt_kind), "%s",
           "quit-unsaved");
  h->host_quit_restart = 1;
  snprintf(h->host_quit_source, sizeof(h->host_quit_source), "%s", "key");
  snprintf(h->host_quit_keyseq, sizeof(h->host_quit_keyseq), "%s",
           "C-x C-c");
  snprintf(h->host_quit_kind, sizeof(h->host_quit_kind), "%s",
           "quit-unsaved");
  snprintf(h->host_quit_message, sizeof(h->host_quit_message), "%s",
           "Save these files before restarting?");
  h->host_quit_list_total = 2;
  h->host_quit_list_shown = 2;
  h->host_quit_list_count = 2;
  snprintf(h->host_quit_list[0], sizeof(h->host_quit_list[0]), "%s",
           "a.txt");
  snprintf(h->host_quit_list[1], sizeof(h->host_quit_list[1]), "%s",
           "b.txt");
  h->host_prompt_confirm_selection = 2;
}

static void check_quit_state_clean(const Host *h, const char *msg) {
  int i;

  CHECK_INT(h->host_quit_restart, 0, msg);
  CHECK_STR(h->host_quit_source, "", msg);
  CHECK_STR(h->host_quit_keyseq, "", msg);
  CHECK_STR(h->host_quit_kind, "", msg);
  CHECK_STR(h->host_quit_message, "", msg);
  CHECK_INT(h->host_quit_list_total, 0, msg);
  CHECK_INT(h->host_quit_list_shown, 0, msg);
  CHECK_INT(h->host_quit_list_count, 0, msg);
  for (i = 0; i < HOST_QUIT_LIST_MAX; i++)
    CHECK_STR(h->host_quit_list[i], "", msg);
}

static void test_process_signal_prompt_title(void) {
  Host h;
  char out[256];

  memset(&h, 0, sizeof(h));
  strcpy(h.host_prompt_kind, "process-signal");
  strcpy(h.host_prompt_target, "PID 1234 (sleep)");
  host_prompt_panel_title_build(&h, out, sizeof(out));
  CHECK_STR(out, "Send signal to PID 1234 (sleep)?",
            "signal prompt compact question with pid/comm only");
  CHECK(strstr(out, " comm ") == NULL && strstr(out, " kind ") == NULL &&
        strstr(out, " profile ") == NULL && strstr(out, " context ") == NULL,
        "signal prompt has no raw attribution words");
  CHECK(strstr(out, " ?") == NULL && strstr(out, "  ") == NULL,
        "signal prompt has no extra spaces before question mark");
  h.host_prompt_target[0] = '\0';
  host_prompt_panel_title_build(&h, out, sizeof(out));
  CHECK_STR(out, "Send signal to selected process?",
            "signal prompt compact fallback question");
  strcpy(h.host_prompt_target, "PID 99 (bad\x01name)");
  host_prompt_panel_title_build(&h, out, sizeof(out));
  CHECK_STR(out, "Send signal to PID 99 (bad name)?",
            "signal prompt title sanitizes control chars");
}

static void test_quit_prompt_state_isolation(void) {
  Host h;

  /* Explicit reset clears every quit-guard field and list entry. */
  seed_stale_quit_state(&h);
  host_quit_state_reset(&h);
  check_quit_state_clean(&h, "quit state reset clears all fields/items");

  /* Prompt clear resets quit metadata on non-cancel transitions too (for
   * example submit/close flows), not only on explicit cancel. */
  seed_stale_quit_state(&h);
  host_prompt_clear(&h, "submit");
  CHECK_INT(h.host_prompt_active, 0, "quit submit clears active prompt");
  CHECK_STR(h.host_prompt_kind, "", "quit submit clears prompt kind");
  CHECK_INT(h.host_prompt_confirm_selection, 0,
            "quit submit resets confirm selection");
  check_quit_state_clean(&h, "quit submit clears quit guard state");

  /* Any non-quit prompt clearing also discards stale quit guard fields. */
  seed_stale_quit_state(&h);
  snprintf(h.host_prompt_kind, sizeof(h.host_prompt_kind), "%s",
           "close-buffer");
  host_prompt_clear(&h, "submit");
  check_quit_state_clean(&h, "close-buffer submit clears stale quit state");

  /* Opening a non-quit prompt after stale quit state (no active prompt)
   * resets all quit metadata before populating close-buffer prompt fields. */
  seed_stale_quit_state(&h);
  h.host_prompt_active = 0;
  host_prompt_open(&h, "close-buffer", "a.txt", "view-1", "", "");
  CHECK_INT(h.host_prompt_active, 1, "close-buffer prompt active");
  CHECK_STR(h.host_prompt_kind, "close-buffer", "close-buffer kind");
  CHECK_STR(h.host_prompt_target, "a.txt", "close-buffer target");
  CHECK_STR(h.host_prompt_view, "view-1", "close-buffer view");
  CHECK_INT(h.host_prompt_confirm_selection, 0,
            "close-buffer confirm selection");
  check_quit_state_clean(&h, "close-buffer open clears stale quit state");
  host_prompt_clear(&h, "cancel");

  /* Replacing an active quit guard prompt with a non-quit prompt cancels the
   * old prompt and isolates the new close-buffer prompt completely. */
  seed_stale_quit_state(&h);
  host_prompt_open(&h, "close-buffer", "a.txt", "view-1", "", "");
  CHECK_INT(h.host_prompt_active, 1, "replace quit prompt active");
  CHECK_STR(h.host_prompt_kind, "close-buffer", "replace quit prompt kind");
  CHECK_STR(h.host_prompt_target, "a.txt", "replace quit prompt target");
  check_quit_state_clean(&h, "replace quit prompt clears quit state");

  /* The dirty close guard helper isolates close-buffer prompt state from any
   * stale quit fields as well. */
  seed_stale_quit_state(&h);
  h.host_prompt_active = 0;
  host_close_buffer_prompt_open(&h, "b.txt", "view-2");
  CHECK_INT(h.host_prompt_active, 1, "close guard prompt active");
  CHECK_STR(h.host_prompt_kind, "close-buffer",
            "close guard prompt helper sets close-buffer kind");
  CHECK_STR(h.host_prompt_target, "b.txt", "close guard target");
  CHECK_STR(h.host_prompt_view, "view-2", "close guard view");
  CHECK_INT(h.host_prompt_confirm_selection, 0,
            "close guard confirm selection reset");
  check_quit_state_clean(&h, "close guard helper clears stale quit state");
  host_prompt_clear(&h, "cancel");

  /* Quit prompt openers populate host_quit_* before host_prompt_open; opening
   * a quit kind must preserve that metadata for the dialog/logs. */
  seed_stale_quit_state(&h);
  host_prompt_open(&h, "quit-unsaved", "", "", "", "");
  CHECK_STR(h.host_prompt_kind, "quit-unsaved", "quit prompt kind open");
  CHECK_INT(h.host_quit_restart, 1, "quit open preserves restart flag");
  CHECK_STR(h.host_quit_source, "key", "quit open preserves source");
  CHECK_STR(h.host_quit_keyseq, "C-x C-c", "quit open preserves keyseq");
  CHECK_STR(h.host_quit_kind, "quit-unsaved", "quit open preserves kind");
  CHECK_STR(h.host_quit_message, "Save these files before restarting?",
            "quit open preserves message");
  CHECK_INT(h.host_quit_list_count, 2, "quit open preserves list");
  CHECK_STR(h.host_quit_list[1], "b.txt", "quit open preserves list item");
  host_prompt_clear(&h, "cancel");
  check_quit_state_clean(&h, "quit cancel clears quit state");
}

static void test_paths_man_actions(void) {
  char out[64], a[32], b[32];
  const char *reason = NULL;

  CHECK(host_file_path_has_control("safe/path.txt") == 0, "clean path accepted");
  CHECK(host_file_path_has_control("bad\npath") == 1, "newline path rejected");
  CHECK(host_file_path_has_control("bad\x7fpath") == 1, "DEL path rejected");
  CHECK_INT(host_path_join(out, sizeof(out), "/tmp/a", "b.txt"), 0, "path join");
  CHECK_STR(out, "/tmp/a/b.txt", "path join slash");
  CHECK_INT(host_path_join(out, sizeof(out), "/", "x"), 0, "root join");
  CHECK_STR(out, "/x", "root join slash");
  CHECK_INT(host_path_join(out, 4, "/tmp/a", "b.txt"), -1, "path join small cap");

  CHECK(host_man_parse_query("printf(1)", a, sizeof(a), b, sizeof(b), &reason) == 1,
        "man query page(section)");
  CHECK_STR(a, "printf", "man page");
  CHECK_STR(b, "1", "man section");
  CHECK(host_man_parse_query("  printf 3  ", a, sizeof(a), b, sizeof(b), &reason) == 1,
        "man query page section");
  CHECK_STR(a, "printf", "man page section page");
  CHECK_STR(b, "3", "man page section section");
  CHECK(host_man_parse_query("printf(3", a, sizeof(a), b, sizeof(b), &reason) == 0,
        "man query unclosed paren rejected");
  CHECK_STR(reason, "invalid_section", "man unclosed reason");
  CHECK(host_man_parse_query("   ", a, sizeof(a), b, sizeof(b), &reason) == 0,
        "man empty query rejected");
  CHECK_STR(reason, "empty_page", "man empty reason");
  CHECK(host_man_parse_query("bad/page", a, sizeof(a), b, sizeof(b), &reason) == 0,
        "man slash page rejected");
  CHECK(host_man_parse_query("printf(zz)", a, sizeof(a), b, sizeof(b), &reason) == 0,
        "man invalid section rejected");
  CHECK_STR(reason, "invalid_section", "man invalid section reason");

  CHECK(host_quit_kind("quit-busy") == 0, "quit busy kind removed");
  CHECK(host_quit_kind("quit-unsaved") == 1, "quit unsaved kind");
  CHECK(host_quit_kind("other") == 0, "quit other kind");
  CHECK(host_prompt_is_yesno("dir-delete-confirm") == 1, "yesno dir delete");
  CHECK(host_prompt_is_yesno("close-buffer") == 1, "close-buffer confirm is yesno");
  CHECK(host_prompt_is_yesno("code-overview-close-confirm") == 1,
        "code overview close confirm is yesno");
  CHECK(host_prompt_is_yesno("code-remove-confirm") == 1,
        "code remove confirm is yesno");
  CHECK(host_prompt_is_close_buffer("close-buffer") == 1, "close-buffer kind");
  CHECK(host_prompt_is_close_buffer("dir-delete-confirm") == 0, "dir delete not close-buffer");
  CHECK(host_prompt_is_close_buffer("code-overview-close-confirm") == 0,
        "code overview close confirm not dirty-save close-buffer");
  CHECK(host_prompt_is_close_buffer("code-remove-confirm") == 0,
        "code remove confirm not dirty-save close-buffer");
}

static void test_man_pick_helpers(void) {
  Host h;
  char *secs[3];

  memset(&h, 0, sizeof(h));
  secs[0] = (char *)"1";
  secs[1] = (char *)"3";
  secs[2] = (char *)"5";
  h.man.have_result = 1;
  h.man.result.ok = 0;
  h.man.result.ambiguous_sections = secs;
  h.man.result.n_ambiguous_sections = 3;
  h.man.pick_selection = 0;
  CHECK_INT(host_man_pick_count(&h), 3, "man pick count");
  CHECK_INT(host_man_pick_selected(&h), 0, "man pick default selection");
  CHECK_INT(host_man_pick_top(&h, 2), 0, "man pick top first");
  h.man.pick_selection = 2;
  CHECK_INT(host_man_pick_selected(&h), 2, "man pick selection");
  CHECK_INT(host_man_pick_top(&h, 2), 1, "man pick top scrolls selection");
  h.man.pick_selection = 99;
  CHECK_INT(host_man_pick_selected(&h), 2, "man pick clamps selection");
  h.man.result.n_ambiguous_sections = 0;
  CHECK_INT(host_man_pick_count(&h), 0, "man pick empty count");
  CHECK_INT(host_man_pick_selected(&h), -1, "man pick empty selection");
  CHECK_INT(host_man_pick_top(&h, 2), 0, "man pick empty top");
  h.man.result.n_ambiguous_sections = 3;
  h.man.result.ok = 1;
  CHECK_INT(host_man_pick_count(&h), 0, "man pick ignores non-ambiguous result");
}

static void test_escapes_axes(void) {
  char buf[64];
  uint32_t axis = 99;

  CHECK_INT(json_escape_string("a\"b\\c\nd\re\tf\x01g", buf, sizeof(buf)), 0,
            "json escape ok");
  CHECK_STR(buf, "a\\\"b\\\\c\\nd\\re\\tf g", "json escape output");
  CHECK_INT(json_escape_string("xxxxxxxx", buf, 4), -1, "json escape small cap");
  CHECK_INT(axis_parse_name("vertical", &axis), 0, "axis vertical name");
  CHECK_INT(axis, WL_POINTER_AXIS_VERTICAL_SCROLL, "axis vertical value");
  CHECK_INT(axis_parse_name("H", &axis), 0, "axis h alias");
  CHECK_INT(axis, WL_POINTER_AXIS_HORIZONTAL_SCROLL, "axis horizontal value");
  CHECK_INT(axis_parse_name("diagonal", &axis), -1, "axis invalid name");
  CHECK(axis_is_touchpad(WL_POINTER_AXIS_SOURCE_FINGER), "finger touchpad");
  CHECK(axis_is_touchpad(WL_POINTER_AXIS_SOURCE_CONTINUOUS), "continuous touchpad");
  CHECK(!axis_is_touchpad(WL_POINTER_AXIS_SOURCE_WHEEL), "wheel not touchpad");
  CHECK_INT(axis_wheel_notch_scale(WL_POINTER_AXIS_SOURCE_WHEEL), 3,
            "wheel notch scale");
  CHECK_INT(axis_wheel_notch_scale(WL_POINTER_AXIS_SOURCE_WHEEL_TILT), 3,
            "wheel tilt notch scale");
  CHECK_INT(axis_wheel_notch_scale(WL_POINTER_AXIS_SOURCE_FINGER), 1,
            "finger scale unchanged");
  CHECK_INT(axis_wheel_notch_scale(WL_POINTER_AXIS_SOURCE_CONTINUOUS), 1,
            "continuous scale unchanged");
}

static void test_modeline_label(void) {
  HostModeInfo mi;
  char out[64];

  memset(&mi, 0, sizeof(mi));
  mi.valid = 1;
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Dir");
  snprintf(mi.mode_key, sizeof(mi.mode_key), "%s", "dir");
  host_modeline_label(&mi, "alpha.txt", out, sizeof(out));
  CHECK_STR(out, "alpha.txt", "modeline label has no mode-name prefix");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Code");
  host_modeline_label(&mi, "Code: Fix parser", out, sizeof(out));
  CHECK_STR(out, "Fix parser", "modeline label strips Code: title prefix");
  host_modeline_label(&mi, "Directory.txt", out, sizeof(out));
  CHECK_STR(out, "Directory.txt", "modeline label keeps non-prefix names");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "JavaScript");
  host_modeline_label(&mi, "a\tb\n.c", out, sizeof(out));
  CHECK_STR(out, "ab.c", "modeline label strips controls");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Rich");
  host_modeline_label(&mi, "Rich: note.md", out, sizeof(out));
  CHECK_STR(out, "note.md", "modeline label strips Rich: title prefix");
  host_modeline_label(&mi, "\xe4\xb8\xad\xe6\x96\x87.txt", out, sizeof(out));
  CHECK_STR(out, "\xe4\xb8\xad\xe6\x96\x87.txt", "modeline label UTF-8 preserved");
  host_modeline_label(&mi, "alpha.txt", out, 4);
  CHECK_STR(out, "alp", "modeline label bounded/truncated");

  /* Todo 161: editable file-backed buffers show basename only on the left;
   * non-file views keep their existing path/title labels. */
  memset(&mi, 0, sizeof(mi));
  mi.valid = 1;
  snprintf(mi.surface, sizeof(mi.surface), "%s", "editable");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Go");
  host_modeline_label(&mi, "/home/matt/tmp/x/fruit.go", out, sizeof(out));
  CHECK_STR(out, "fruit.go", "editable absolute path label basename");
  host_modeline_label(&mi, "sub/dir/notes.txt", out, sizeof(out));
  CHECK_STR(out, "notes.txt", "editable relative nested path label basename");
  host_modeline_label(&mi, "~/tmp/0/fruit", out, sizeof(out));
  CHECK_STR(out, "fruit", "editable home-shortened path label basename");
  host_modeline_label(&mi, "Go: /home/matt/tmp/x/fruit.go", out, sizeof(out));
  CHECK_STR(out, "fruit.go", "editable mode prefix then basename");
  host_modeline_label(&mi, "sub/dir/", out, sizeof(out));
  CHECK_STR(out, "sub/dir/", "editable trailing slash falls back unchanged");
  host_modeline_label(&mi, "/", out, sizeof(out));
  CHECK_STR(out, "/", "editable root path falls back unchanged");
  host_modeline_label(&mi, "", out, sizeof(out));
  CHECK_STR(out, "", "editable empty label stays empty");
  host_modeline_label(&mi, "*scratch*", out, sizeof(out));
  CHECK_STR(out, "*scratch*", "editable scratch label unchanged");
  host_modeline_label(&mi, "(none)", out, sizeof(out));
  CHECK_STR(out, "(none)", "editable unnamed label unchanged");
  host_modeline_label(&mi, "/x/\xe4\xb8\xad\xe6\x96\x87.txt", out, sizeof(out));
  CHECK_STR(out, "\xe4\xb8\xad\xe6\x96\x87.txt",
            "editable basename UTF-8 preserved");
  host_modeline_label(&mi, "/x/a\tb\n.c", out, sizeof(out));
  CHECK_STR(out, "ab.c", "editable basename controls stripped");
  host_modeline_label(&mi, "/a/b/alpha.txt", out, 4);
  CHECK_STR(out, "alp", "editable basename bounded/truncated");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "core");
  host_modeline_label(&mi, "sub/dir/notes.txt", out, sizeof(out));
  CHECK_STR(out, "notes.txt", "core path label basename");
  host_modeline_label(&mi, "*scratch*", out, sizeof(out));
  CHECK_STR(out, "*scratch*", "core scratch label unchanged");
  host_modeline_label(&mi, "(none)", out, sizeof(out));
  CHECK_STR(out, "(none)", "core unnamed label unchanged");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "service");
  host_modeline_label(&mi, "/x/y/fruit", out, sizeof(out));
  CHECK_STR(out, "fruit", "legacy service buffer label basename");
  /* Preserve Code/Dir/Markdown/output/special/utility path/title labels. */
  snprintf(mi.surface, sizeof(mi.surface), "%s", "code");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Code");
  host_modeline_label(&mi, "Code: sub/dir/parser.go", out, sizeof(out));
  CHECK_STR(out, "sub/dir/parser.go", "Code label keeps path");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "dir");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Dir");
  host_modeline_label(&mi, "Dir: sub/dir", out, sizeof(out));
  CHECK_STR(out, "sub/dir", "Dir label keeps path");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "markdown");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Rich");
  host_modeline_label(&mi, "Rich: docs/note.md", out, sizeof(out));
  CHECK_STR(out, "docs/note.md", "Markdown label keeps path");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "output");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Shell");
  host_modeline_label(&mi, "Shell: /bin/ls -l", out, sizeof(out));
  CHECK_STR(out, "/bin/ls -l", "output label keeps command path");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "about");
  snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "View");
  host_modeline_label(&mi, "View: About/panel", out, sizeof(out));
  CHECK_STR(out, "About/panel", "special label keeps path");
  snprintf(mi.surface, sizeof(mi.surface), "%s", "utility");
  host_modeline_label(&mi, "Describe Key/ASCII", out, sizeof(out));
  CHECK_STR(out, "Describe Key/ASCII", "utility label keeps path");

  snprintf(mi.surface, sizeof(mi.surface), "%s", "editable");
  mi.valid = 0;
  host_modeline_label(&mi, "/home/matt/tmp/x/fruit.go", out,
                      sizeof(out));
  CHECK_STR(out, "", "invalid modeline metadata has empty label");
  host_modeline_label(NULL, "alpha.txt", out, sizeof(out));
  CHECK_STR(out, "", "null modeline metadata has empty label");
}

static void test_dir_header_geom(void) {
  ServiceViewEntry ae;
  ServiceViewEntry ae_marks;
  ServiceListingHeaderSegment segs[4] = {
    { "/", "/", "root" },
    { "home", "/home", "segment" },
    { "matt", "/home/matt", "segment" },
    { "sub", "/home/matt/sub", "segment" },
  };
  char *marks[1] = { (char *)"/home/matt" };
  HostDirHeaderGeom g;
  int seg = -1;
  char longp[HOST_DIR_HEADER_PATH_MAX + 2];

  memset(&ae, 0, sizeof(ae));
  ae.surface = "dir";
  ae.listing_header_segments = segs;
  ae.n_listing_header_segments = 4;
  CHECK_INT(host_dir_header_segment_count(&ae), 4, "header segment count");
  CHECK(host_dir_header_geom(&ae, 40, &g) == 1, "header geom ok");
  CHECK_INT(g.seg_start[0], 3, "root start col");
  CHECK_INT(g.seg_width[0], 1, "root width");
  CHECK_INT(g.seg_start[1], 4, "first component after root no separator");
  CHECK_INT(g.seg_sep[2], 8, "component separator col");
  CHECK_INT(g.seg_start[2], 9, "second component start");
  CHECK_INT(g.path_end, 17, "header path end");
  CHECK_INT(g.close_present, 1, "close slot present");
  CHECK_INT(g.close_start, 38, "close slot right aligned");
  CHECK_INT(g.close_w, HOST_DIR_HEADER_CLOSE_COLS, "close slot width");
  CHECK_INT(g.clear_present, 0, "clear icon absent without marks");
  CHECK_INT(g.clear_start, -1, "no clear start without marks");
  CHECK_INT(g.path_limit, 37, "path limit before close slot");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 3, &seg), 1, "hit root");
  CHECK_INT(seg, 0, "root index");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 4, &seg), 1, "hit home");
  CHECK_INT(seg, 1, "home index");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 8, &seg), 0, "separator not clickable");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 9, &seg), 1, "hit matt");
  CHECK_INT(seg, 2, "matt index");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 14, &seg), 1, "hit sub");
  CHECK_INT(seg, 3, "sub index");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 38, &seg), 3, "close control hit");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 39, &seg), 3, "close control end hit");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 29, &seg), 0, "no clear slot without marks");
  CHECK_INT(host_dir_header_hit(&ae, 40, 0, 0, &seg), 0, "icon region not path hit");
  CHECK_INT(host_dir_header_hit(&ae, 40, 10, 3, &seg), 0, "scrolled root off/separator no hit");
  CHECK_INT(host_dir_header_hit(&ae, 40, 10, 4, &seg), 1, "scrolled logical col maps segment");
  CHECK_INT(seg, 3, "scrolled sub index");
  CHECK_INT(host_dir_header_hit(&ae, 12, 0, 3, &seg), 1, "narrow pane root hit");
  CHECK_INT(host_dir_header_hit(&ae, 12, 0, 20, &seg), 0, "out-of-bounds col no hit");

  ae_marks = ae;
  ae_marks.n_listing_marks = 1;
  ae_marks.listing_marks = marks;
  CHECK(host_dir_header_geom(&ae_marks, 40, &g) == 1, "marked header geom ok");
  CHECK_INT(g.clear_present, 1, "clear icon present with marks");
  CHECK_INT(g.clear_start, 35, "clear icon before close slot");
  CHECK_INT(g.clear_w, HOST_DIR_HEADER_CLEAR_COLS, "clear icon width");
  CHECK_INT(g.close_start, 38, "close slot stays right aligned with marks");
  CHECK_INT(g.path_limit, 34, "path limit recomputed around clear+close");
  CHECK_INT(host_dir_header_hit(&ae_marks, 40, 0, 35, &seg), 2,
            "clear icon hit with marks");
  CHECK_INT(host_dir_header_hit(&ae_marks, 40, 0, 36, &seg), 2,
            "clear icon end hit with marks");
  CHECK_INT(host_dir_header_hit(&ae_marks, 40, 0, 38, &seg), 3,
            "close slot precedence over clear/path");
  CHECK_INT(host_dir_header_hit(&ae_marks, 40, 0, 34, &seg), 0,
            "path limit excludes cell before clear icon");
  CHECK(host_dir_header_geom(&ae, 12, &g) == 1, "tiny header geom ok");
  CHECK_INT(g.close_present, 0, "tiny pane hides close slot");
  CHECK_INT(g.close_start, -1, "tiny pane no close start");
  CHECK_INT(g.clear_present, 0, "tiny pane hides clear icon");
  CHECK_INT(g.path_limit, 12, "tiny pane full path limit");
  CHECK(host_dir_header_geom(&ae_marks, 14, &g) == 1, "narrow marked geom ok");
  CHECK_INT(g.close_present, 1, "narrow marked keeps close slot");
  CHECK_INT(g.clear_present, 0, "narrow marked hides clear icon");
  CHECK(host_dir_header_target_reason("/tmp/x") == NULL, "absolute target allowed");
  CHECK(host_dir_header_target_reason("~/sub") == NULL, "tilde target allowed");
  CHECK(host_dir_header_target_reason(".") == NULL, "relative target syntactically safe");
  CHECK_STR(host_dir_header_target_reason(""), "invalid_path", "empty target rejected");
  CHECK_STR(host_dir_header_target_reason(NULL), "invalid_path", "null target rejected");
  CHECK_STR(host_dir_header_target_reason("bad\npath"), "invalid_path",
            "control target rejected");
  CHECK_STR(host_dir_header_target_reason("C:/tmp"), "invalid_path",
            "drive target rejected");
  memset(longp, 'a', sizeof(longp));
  longp[0] = '/';
  longp[HOST_DIR_HEADER_PATH_MAX + 1] = '\0';
  CHECK_STR(host_dir_header_target_reason(longp), "path_too_long",
            "oversized target rejected");
  longp[HOST_DIR_HEADER_PATH_MAX] = '\0';
  CHECK(host_dir_header_target_reason(longp) == NULL, "max-size target allowed");
}

static void check_dir_size_segments(long long size, int want_n,
                                    const char *const *want_text,
                                    const int *want_hi, const char *desc) {
  HostDirSizeSegment segs[HOST_DIR_SIZE_MAX_SEGMENTS];
  int n;
  int i;
  char got[96] = "";
  char full[96] = "";

  n = host_dir_size_format(1, size, segs, HOST_DIR_SIZE_MAX_SEGMENTS);
  checks++;
  if (n != want_n) {
    fprintf(stderr, "unit: FAIL %s: %lld segments got %d want %d\n",
            desc, size, n, want_n);
    failures++;
    return;
  }
  for (i = 0; i < n; i++) {
    if (i > 0)
      strcat(got, "|");
    strncat(got, segs[i].text, sizeof(got) - strlen(got) - 1);
    strncat(full, segs[i].text, sizeof(full) - strlen(full) - 1);
    CHECK_INT(segs[i].len, (int)strlen(segs[i].text),
              "dir size segment len matches text");
    CHECK_STR(segs[i].text, want_text[i], desc);
    CHECK_INT(segs[i].highlight, want_hi[i], desc);
  }
  CHECK(strchr(full, ',') == NULL, "dir size has no comma separators");
  if (strstr(got, "|") == NULL)
    CHECK_STR(got, want_text[0], desc);
}

static void test_dir_size_format(void) {
  static const char *const s_0[] = { "0" };
  static const char *const s_1[] = { "1" };
  static const char *const s_2[] = { "2" };
  static const char *const s_9[] = { "9" };
  static const char *const s_99[] = { "99" };
  static const char *const s_999[] = { "999" };
  static const char *const s_1000[] = { "1", "000" };
  static const char *const s_1001[] = { "1", "001" };
  static const char *const s_1234[] = { "1", "234" };
  static const char *const s_9999[] = { "9", "999" };
  static const char *const s_12345[] = { "12", "345" };
  static const char *const s_99999[] = { "99", "999" };
  static const char *const s_999999[] = { "999", "999" };
  static const char *const s_1000000[] = { "1", "000", "000" };
  static const char *const s_1000001[] = { "1", "000", "001" };
  static const char *const s_1234567[] = { "1", "234", "567" };
  static const char *const s_999999999[] = { "999", "999", "999" };
  static const char *const s_1234567890[] = { "1234", "567", "890" };
  static const char *const s_i64max[] = { "9223372036854", "775", "807" };
  static const char *const s_neg1[] = { "-1" };
  static const char *const s_negbig[] = { "-1234567" };
  static const int hi_0[] = { 0 };
  static const int hi_hi_plain[] = { 1, 0 };
  static const int hi_plain_hi_plain[] = { 0, 1, 0 };
  HostDirSizeSegment segs[HOST_DIR_SIZE_MAX_SEGMENTS];
  Host h;
  int id;
  const HostPalette *pal;

  check_dir_size_segments(0, 1, s_0, hi_0, "size 0 plain");
  check_dir_size_segments(1, 1, s_1, hi_0, "size 1 plain");
  check_dir_size_segments(2, 1, s_2, hi_0, "size 2 plain");
  check_dir_size_segments(9, 1, s_9, hi_0, "size 9 plain");
  check_dir_size_segments(99, 1, s_99, hi_0, "size 99 plain");
  check_dir_size_segments(999, 1, s_999, hi_0, "size 999 plain");
  check_dir_size_segments(1000, 2, s_1000, hi_hi_plain,
                          "size 1000 highlighted 1 + plain 000");
  check_dir_size_segments(1001, 2, s_1001, hi_hi_plain,
                          "size 1001 highlighted 1 + plain 001");
  check_dir_size_segments(1234, 2, s_1234, hi_hi_plain,
                          "size 1234 highlighted 1 + plain 234");
  check_dir_size_segments(9999, 2, s_9999, hi_hi_plain,
                          "size 9999 highlighted 9 + plain 999");
  check_dir_size_segments(12345, 2, s_12345, hi_hi_plain,
                          "size 12345 highlighted 12 + plain 345");
  check_dir_size_segments(99999, 2, s_99999, hi_hi_plain,
                          "size 99999 highlighted 99 + plain 999");
  check_dir_size_segments(999999, 2, s_999999, hi_hi_plain,
                          "size 999999 highlighted 999 + plain 999");
  check_dir_size_segments(1000000, 3, s_1000000, hi_plain_hi_plain,
                          "size 1000000 plain 1 + highlighted padded 000 + plain 000");
  check_dir_size_segments(1000001, 3, s_1000001, hi_plain_hi_plain,
                          "size 1000001 plain 1 + highlighted padded 000 + plain 001");
  check_dir_size_segments(1234567, 3, s_1234567, hi_plain_hi_plain,
                          "size 1234567 plain 1 + highlighted 234 + plain 567");
  check_dir_size_segments(999999999, 3, s_999999999, hi_plain_hi_plain,
                          "size 999999999 plain 999 + highlighted 999 + plain 999");
  check_dir_size_segments(1234567890LL, 3, s_1234567890, hi_plain_hi_plain,
                          "size 1234567890 plain 1234 + highlighted 567 + plain 890");
  check_dir_size_segments(9223372036854775807LL, 3, s_i64max,
                          hi_plain_hi_plain, "size int64 max segments");
  check_dir_size_segments(-1, 1, s_neg1, hi_0, "negative size plain");
  check_dir_size_segments(-1234567, 1, s_negbig, hi_0,
                          "negative million size plain like Bred");

  CHECK_INT(host_dir_size_format(0, 1234567, segs,
                                 HOST_DIR_SIZE_MAX_SEGMENTS), 1,
            "unknown stat one segment");
  CHECK_STR(segs[0].text, "?", "unknown stat size is ?");
  CHECK_INT(segs[0].highlight, 0, "unknown stat ? plain");
  CHECK_INT(host_dir_size_format(1, 1000, NULL, 3), 0,
            "null segment output safe");
  CHECK_INT(host_dir_size_format(1, 1000, segs, 0), 0,
            "zero segment cap safe");

  /* Bred --clr-syntax1 maps to palette syntax keyword: exact Solarized cyan
   * #2aa198 in dark/light; modern keeps its existing keyword token. */
  memset(&h, 0, sizeof(h));
  for (id = 0; id < 4; id++) {
    h.palette_id = id;
    pal = host_palette(&h);
    switch (id) {
    case 0:
    case 1:
      CHECK_INT(pal->syntax[SYN_KEYWORD].r, 0x2a, "solarized syntax1 red");
      CHECK_INT(pal->syntax[SYN_KEYWORD].g, 0xa1, "solarized syntax1 green");
      CHECK_INT(pal->syntax[SYN_KEYWORD].b, 0x98, "solarized syntax1 blue");
      break;
    case 2:
      CHECK_INT(pal->syntax[SYN_KEYWORD].r, 0xff, "modern-dark keyword red");
      CHECK_INT(pal->syntax[SYN_KEYWORD].g, 0x7b, "modern-dark keyword green");
      CHECK_INT(pal->syntax[SYN_KEYWORD].b, 0x72, "modern-dark keyword blue");
      break;
    default:
      CHECK_INT(pal->syntax[SYN_KEYWORD].r, 0xcf, "modern-light keyword red");
      CHECK_INT(pal->syntax[SYN_KEYWORD].g, 0x22, "modern-light keyword green");
      CHECK_INT(pal->syntax[SYN_KEYWORD].b, 0x2e, "modern-light keyword blue");
      break;
    }
    CHECK(pal->syntax[SYN_KEYWORD].r != pal->text_primary.r ||
          pal->syntax[SYN_KEYWORD].g != pal->text_primary.g ||
          pal->syntax[SYN_KEYWORD].b != pal->text_primary.b,
          "dir size highlight distinct from plain text");
  }
}

static void test_active_line_palette(void) {
  static const int expected_dim[4][3] = {
    { 0x58, 0x2e, 0x33 }, /* solarized dark */
    { 0xf0, 0xa8, 0x9b }, /* solarized light */
    { 0x6e, 0x4d, 0x31 }, /* modern dark */
    { 0xe4, 0xb7, 0x99 }, /* modern light */
  };
  static const int expected_gutter_dim[4][3] = {
    { 0x26, 0x8b, 0xd2 }, /* solarized dark (inactive gutter number stays blue) */
    { 0x26, 0x8b, 0xd2 }, /* solarized light */
    { 0x58, 0xa6, 0xff }, /* modern dark */
    { 0x09, 0x69, 0xda }, /* modern light */
  };
  Host h;
  int id;

  memset(&h, 0, sizeof(h));
  for (id = 0; id < 4; id++) {
    const HostPalette *pal;
    HostColor focused;
    HostColor inactive;
    int ch;

    h.palette_id = id;
    pal = host_palette(&h);
    CHECK_INT(pal->active_line.r, pal->cursor.r,
              "active_line red equals cursor red");
    CHECK_INT(pal->active_line.g, pal->cursor.g,
              "active_line green equals cursor green");
    CHECK_INT(pal->active_line.b, pal->cursor.b,
              "active_line blue equals cursor blue");
    CHECK_INT(pal->cursor.r, pal->gutter_active_fg.r,
              "cursor red equals gutter_active_fg red");
    CHECK_INT(pal->cursor.g, pal->gutter_active_fg.g,
              "cursor green equals gutter_active_fg green");
    CHECK_INT(pal->cursor.b, pal->gutter_active_fg.b,
              "cursor blue equals gutter_active_fg blue");
    CHECK_INT(pal->active_line.r, pal->gutter_active_fg.r,
              "active_line red equals gutter_active_fg red");
    CHECK_INT(pal->active_line.g, pal->gutter_active_fg.g,
              "active_line green equals gutter_active_fg green");
    CHECK_INT(pal->active_line.b, pal->gutter_active_fg.b,
              "active_line blue equals gutter_active_fg blue");
    CHECK_INT(pal->active_line_dim.r, expected_dim[id][0],
              "active_line_dim red table");
    CHECK_INT(pal->active_line_dim.g, expected_dim[id][1],
              "active_line_dim green table");
    CHECK_INT(pal->active_line_dim.b, expected_dim[id][2],
              "active_line_dim blue table");
    CHECK_INT(pal->gutter_active_dim_fg.r, expected_gutter_dim[id][0],
              "gutter_active_dim_fg red stays documented dim blue");
    CHECK_INT(pal->gutter_active_dim_fg.g, expected_gutter_dim[id][1],
              "gutter_active_dim_fg green stays documented dim blue");
    CHECK_INT(pal->gutter_active_dim_fg.b, expected_gutter_dim[id][2],
              "gutter_active_dim_fg blue stays documented dim blue");
    focused = host_active_line_color(pal, 1);
    inactive = host_active_line_color(pal, 0);
    CHECK_INT(focused.r, pal->cursor.r, "focused underline red = cursor");
    CHECK_INT(focused.g, pal->cursor.g, "focused underline green = cursor");
    CHECK_INT(focused.b, pal->cursor.b, "focused underline blue = cursor");
    CHECK_INT(focused.r, pal->gutter_active_fg.r,
              "focused underline red = gutter_active_fg");
    CHECK_INT(focused.g, pal->gutter_active_fg.g,
              "focused underline green = gutter_active_fg");
    CHECK_INT(focused.b, pal->gutter_active_fg.b,
              "focused underline blue = gutter_active_fg");
    CHECK_INT(inactive.r, pal->active_line_dim.r,
              "inactive underline red = active_line_dim");
    CHECK_INT(inactive.g, pal->active_line_dim.g,
              "inactive underline green = active_line_dim");
    CHECK_INT(inactive.b, pal->active_line_dim.b,
              "inactive underline blue = active_line_dim");
    for (ch = 0; ch < 3; ch++) {
      int bgv = ch == 0 ? pal->background.r
                        : (ch == 1 ? pal->background.g : pal->background.b);
      int curv = ch == 0 ? pal->cursor.r
                         : (ch == 1 ? pal->cursor.g : pal->cursor.b);
      int dimv = ch == 0 ? pal->active_line_dim.r
                         : (ch == 1 ? pal->active_line_dim.g
                                    : pal->active_line_dim.b);

      CHECK_INT(dimv, (3 * bgv + 2 * curv + 2) / 5,
                "active_line_dim is 40% cursor over background");
    }
  }
}

static int px_is_color(const ShmBuffer *b, int x, int y, HostColor c) {
  const unsigned char *p;

  if (!b || x < 0 || y < 0 || x >= b->w || y >= b->h)
    return 0;
  p = b->data + (size_t)y * (size_t)b->stride + (size_t)x * 4;
  return p[0] == c.b && p[1] == c.g && p[2] == c.r;
}

static void test_close_x_glyph_geometry(void) {
  static const int dims[2] = { 1, 2 };
  unsigned char win_px[240 * 80 * 4];
  unsigned char ml_px[240 * 80 * 4];
  Host h;
  ShmBuffer wb;
  ShmBuffer mb;
  int id;
  int di;

  for (id = 0; id < 4; id++) {
    for (di = 0; di < 2; di++) {
      int s = dims[di];
      int logical_w = 120;
      int logical_h = 40;
      int bw = WINDOW_CTRL_W_LOGICAL * s;
      int bh = WINDOW_CTRL_H_LOGICAL * s;
      int gap = WINDOW_CTRL_GAP_LOGICAL * s;
      int margin = WINDOW_CTRL_MARGIN_LOGICAL * s;
      int top = WINDOW_CTRL_TOP_LOGICAL * s;
      int total = WINDOW_CTRL_COUNT * bw + (WINDOW_CTRL_COUNT - 1) * gap;
      int win_x0 = logical_w * s - margin - total;
      int bx = win_x0 + 3 * (bw + gap);
      int wcx = bx + bw / 2;
      int wcy = top + bh / 2;
      int mcx = logical_w / 2;
      int mcy = logical_h / 2;
      const HostPalette *pal;
      HostColor win_color;
      HostColor ml_color;
      HostColor err_color;
      int dx;
      int dy;
      int diff = 0;
      int win_count = 0;
      int ml_count = 0;
      int win_err = 0;
      int close_err = 0;

      memset(&h, 0, sizeof(h));
      h.palette_id = id;
      h.scale = s;
      h.width = logical_w;
      h.height = logical_h;
      memset(win_px, 0, sizeof(win_px));
      memset(ml_px, 0, sizeof(ml_px));
      memset(&wb, 0, sizeof(wb));
      memset(&mb, 0, sizeof(mb));
      wb.data = win_px;
      wb.w = logical_w * s;
      wb.h = logical_h * s;
      wb.stride = wb.w * 4;
      mb.data = ml_px;
      mb.w = logical_w * s;
      mb.h = logical_h * s;
      mb.stride = mb.w * 4;
      pal = host_palette(&h);
      /* Window titlebar controls use regular text_primary like the other
       * titlebar icons; modeline/Dir close uses regular text colours
       * (focused text_emph, unfocused text_primary), never the red
       * SYN_ERROR error token. */
      win_color = pal->text_primary;
      ml_color = pal->text_emph;
      err_color = pal->syntax[SYN_ERROR];
      draw_window_controls(&h, &wb);
      host_draw_modeline_close_icon(&mb, mcx - 10, mcy - 10, 20, 20, s,
                                    ml_color, 0, 0, mb.w, mb.h);
      CHECK(px_is_color(&wb, wcx, wcy, win_color) ||
                px_is_color(&wb, wcx, wcy + 1, win_color),
            "window close glyph draws regular text_primary ink at center");
      CHECK(px_is_color(&mb, mcx, mcy, ml_color) ||
                px_is_color(&mb, mcx, mcy + 1, ml_color),
            "modeline close glyph draws regular text ink at center");
      for (dy = 0; dy < wb.h; dy++) {
        for (dx = 0; dx < wb.w; dx++) {
          if (px_is_color(&wb, dx, dy, err_color))
            win_err++;
        }
      }
      CHECK_INT(win_err, 0,
                "window controls draw no SYN_ERROR/red pixels");
      for (dy = -16; dy <= 16; dy++) {
        for (dx = -16; dx <= 16; dx++) {
          int win_p = px_is_color(&wb, wcx + dx, wcy + dy, win_color);
          int ml_p = px_is_color(&mb, mcx + dx, mcy + dy, ml_color);

          if (px_is_color(&mb, mcx + dx, mcy + dy, err_color))
            close_err++;
          if (win_p)
            win_count++;
          if (ml_p)
            ml_count++;
          if (win_p != ml_p)
            diff++;
        }
      }
      CHECK(win_count > 0 && win_count == ml_count,
            "window/modeline close glyph pixel counts match");
      CHECK_INT(diff, 0, "window/modeline close glyph masks identical");
      CHECK_INT(close_err, 0,
                "modeline close glyph draws no SYN_ERROR/red pixels");
      CHECK_INT(win_count, s == 1 ? 50 : 176,
                "close glyph optical size/stroke per scale");
    }
  }
  {
    /* Font zoom regression: at a non-integer zoom (size_px=20), window close
     * x and modeline/Dir close x must both scale by the fractional 1.25
     * instead of the modeline path truncating to int scale 1 while the
     * titlebar path scales by 1.25. */
    int logical_w = 200;
    int logical_h = 40;
    int wcx, wcy;
    int mcx, mcy;
    int dx, dy;
    int win_count = 0, ml_count = 0, diff = 0;
    const HostPalette *pal;
    double cx = 0.0, cy = 0.0;

    memset(&h, 0, sizeof(h));
    h.palette_id = 0;
    h.scale = 1;
    h.opt.size_px = 20;
    h.line_h = 30;
    h.width = logical_w;
    h.height = logical_h;
    memset(win_px, 0, sizeof(win_px));
    memset(ml_px, 0, sizeof(ml_px));
    memset(&wb, 0, sizeof(wb));
    memset(&mb, 0, sizeof(mb));
    wb.data = win_px;
    wb.w = logical_w;
    wb.h = logical_h;
    wb.stride = wb.w * 4;
    mb.data = ml_px;
    mb.w = logical_w;
    mb.h = logical_h;
    mb.stride = mb.w * 4;
    pal = host_palette(&h);
    CHECK(fabs(host_close_x_scale(&h) - 1.25) < 0.001,
          "zoomed close-x scale keeps fractional font zoom");
    host_window_control_center(&h, 3, &cx, &cy);
    wcx = (int)llround(cx);
    wcy = (int)llround(cy);
    mcx = logical_w / 2;
    mcy = logical_h / 2;
    draw_window_controls(&h, &wb);
    host_draw_modeline_close_icon(&mb, mcx - 12, mcy - 12, 24, 24,
                                  host_close_x_scale(&h), pal->text_emph,
                                  0, 0, mb.w, mb.h);
    for (dy = -20; dy <= 20; dy++) {
      for (dx = -20; dx <= 20; dx++) {
        int win_p = px_is_color(&wb, wcx + dx, wcy + dy, pal->text_primary);
        int ml_p = px_is_color(&mb, mcx + dx, mcy + dy, pal->text_emph);

        if (win_p)
          win_count++;
        if (ml_p)
          ml_count++;
        if (win_p != ml_p)
          diff++;
      }
    }
    CHECK_INT(win_count, 85, "zoomed window close glyph pixel count");
    CHECK_INT(ml_count, 85, "zoomed modeline close glyph pixel count");
    CHECK_INT(diff, 0, "zoomed window/modeline close glyph masks identical");
  }
  {
    /* Slot clipping: drawing at the left edge with a narrow clip only paints
     * pixels inside the supplied clip rectangle. */
    HostColor white = { 255, 255, 255 };
    unsigned char clip_px[64 * 32 * 4];
    ShmBuffer cb;
    int x;
    int y;
    int outside = 0;
    int inside = 0;

    memset(clip_px, 0, sizeof(clip_px));
    memset(&cb, 0, sizeof(cb));
    cb.data = clip_px;
    cb.w = 64;
    cb.h = 32;
    cb.stride = 64 * 4;
    host_draw_close_x_glyph(&cb, 16, 16, 1, white, 12, 12, 17, 21);
    for (y = 0; y < cb.h; y++)
      for (x = 0; x < cb.w; x++) {
        if (!px_is_color(&cb, x, y, white))
          continue;
        if (x < 12 || x >= 17 || y < 12 || y >= 21)
          outside++;
        else
          inside++;
      }
    CHECK(inside > 0, "clipped close glyph keeps in-clip ink");
    CHECK_INT(outside, 0, "clipped close glyph draws no pixel outside clip");
  }
}

static void test_close_x_row_color(void) {
  static const int scales[2] = { 1, 2 };
  unsigned char pixels[240 * 80 * 4];
  Host h;
  HostModelineGeom g;
  ShmBuffer b;
  int id;
  int si;
  int focused;

  memset(&h, 0, sizeof(h));
  memset(&g, 0, sizeof(g));
  memset(pixels, 0, sizeof(pixels));
  memset(&b, 0, sizeof(b));
  b.data = pixels;
  b.w = 240;
  b.h = 80;
  b.stride = b.w * 4;
  for (id = 0; id < 4; id++) {
    for (si = 0; si < 2; si++) {
      int s = scales[si];

      h.palette_id = id;
      h.scale = s;
      h.line_h = 19 * s;
      h.ascent_px = 14 * s;
      h.cell_w = 9.0 * (double)s;
      h.pointer_in = 1;
      h.pointer_x = 10.0;
      h.pointer_y = 4.0;
      memset(&g, 0, sizeof(g));
      g.pane_x0 = 0;
      g.pane_y0 = 0;
      g.pane_x1 = 200 * s;
      g.pane_y1 = h.line_h;
      g.row_y0 = 0;
      g.row_y1 = h.line_h;
      g.close_present = 1;
      g.close_x = 100 * s;
      g.close_y = 0;
      g.close_w = 22 * s;
      g.close_h = h.line_h;
      for (focused = 0; focused <= 1; focused++) {
        const HostPalette *pal = host_palette(&h);
        HostColor want = focused ? pal->text_emph : pal->text_primary;
        HostColor other = focused ? pal->text_primary : pal->text_emph;
        HostColor err = pal->syntax[SYN_ERROR];
        int x;
        int y;
        int want_n = 0;
        int other_n = 0;
        int err_n = 0;

        memset(pixels, 0, sizeof(pixels));
        host_draw_modeline_row(&h, &b, NULL, &g, focused, NULL, NULL, NULL);
        for (y = g.close_y; y < g.close_y + g.close_h; y++) {
          for (x = g.close_x; x < g.close_x + g.close_w; x++) {
            if (px_is_color(&b, x, y, want))
              want_n++;
            if (px_is_color(&b, x, y, other))
              other_n++;
            if (px_is_color(&b, x, y, err))
              err_n++;
          }
        }
        CHECK(want_n > 0,
              "modeline close uses focused/unfocused regular text token");
        CHECK_INT(other_n, 0,
                  "modeline close uses the focus-mapped regular text token");
        CHECK_INT(err_n, 0,
                  "modeline close draws no SYN_ERROR/red pixels");
      }
    }
  }
}

static void test_modeline_row_fill(void) {
  static const int scales[2] = { 1, 2 };
  unsigned char pixels[320 * 80 * 4];
  Host h;
  HostModelineGeom g;
  ShmBuffer b;
  int id;
  int si;
  int focused;

  memset(&h, 0, sizeof(h));
  memset(&g, 0, sizeof(g));
  memset(pixels, 0, sizeof(pixels));
  memset(&b, 0, sizeof(b));
  b.data = pixels;
  b.w = 320;
  b.h = 80;
  b.stride = b.w * 4;
  for (id = 0; id < 4; id++) {
    for (si = 0; si < 2; si++) {
      int s = scales[si];

      h.palette_id = id;
      h.scale = s;
      h.line_h = 19 * s;
      h.ascent_px = 14 * s;
      memset(&g, 0, sizeof(g));
      g.pane_x0 = 8 * s;
      g.pane_x1 = 150 * s;
      g.row_y0 = 19 * s;
      g.row_y1 = g.row_y0 + h.line_h;
      for (focused = 0; focused <= 1; focused++) {
        const HostPalette *pal = host_palette(&h);
        int x;
        int y;
        int bad = 0;
        int border = 0;

        memset(pixels, 0, sizeof(pixels));
        host_draw_modeline_row(&h, &b, NULL, &g, focused, NULL, NULL, NULL);
        for (y = g.row_y0; y < g.row_y1; y++) {
          for (x = g.pane_x0; x < g.pane_x1; x++) {
            if (!px_is_color(&b, x, y, pal->status_bg))
              bad++;
            if (px_is_color(&b, x, y, pal->status_border) ||
                px_is_color(&b, x, y, pal->pane_focus_border))
              border++;
          }
        }
        CHECK_INT(bad, 0, "modeline row uniformly status_bg fill");
        CHECK_INT(border, 0,
                  "modeline row has no status/focus border strip");
        if (focused)
          CHECK(!px_is_color(&b, g.pane_x0, g.row_y1 - 1,
                             pal->pane_focus_border),
                "focused modeline bottom row is fill not focus border");
        else
          CHECK(!px_is_color(&b, g.pane_x0, g.row_y1 - 1,
                             pal->status_border),
                "unfocused modeline bottom row is fill not status border");
      }
    }
  }
}

static void test_modeline_dir_segment_hover(void) {
  static unsigned char pixels[320 * 80 * 4];
  Host h;
  HostModelineGeom g;
  ShmBuffer b;
  const HostPalette *pal;
  int x;
  int y;

  memset(&h, 0, sizeof(h));
  memset(&g, 0, sizeof(g));
  memset(pixels, 0, sizeof(pixels));
  memset(&b, 0, sizeof(b));
  h.palette_id = 0;
  h.scale = 1;
  h.line_h = 19;
  h.ascent_px = 14;
  h.cell_w = 9.0;
  h.width = 40;
  h.height = 10;
  h.pointer_in = 1;
  b.data = pixels;
  b.w = 320;
  b.h = 80;
  b.stride = b.w * 4;
  g.pane_x0 = 8;
  g.pane_x1 = 150;
  g.row_y0 = 19;
  g.row_y1 = 38;
  g.text_x = 40;
  g.text_x1 = 140;
  g.dir_x = 60;
  g.dir_y = 19;
  g.dir_w = 63;
  g.dir_h = 19;
  g.dir_cols = 7;
  g.dir_seg_count = 2;
  g.dir_seg_start[0] = 0;
  g.dir_seg_width[0] = 2;
  g.dir_seg_tok[0] = 1;
  g.dir_seg_start[1] = 3;
  g.dir_seg_width[1] = 3;
  g.dir_seg_tok[1] = 2;
  g.dir_seg_hover = -1;
  pal = host_palette(&h);

  /* Pointer over the second rendered component (columns 3..5 of
   * "ab/cdef"): its background highlights; separator/non-hover cells keep
   * the uniform status_bg row fill. */
  h.pointer_x = (double)g.dir_x + 4.5 * h.cell_w;
  h.pointer_y = (double)g.dir_y + 5.0;
  host_draw_modeline_row(&h, &b, NULL, &g, 1, NULL, "ab/cdef", NULL);
  for (y = g.row_y0; y < g.row_y1; y++) {
    for (x = g.dir_x + 3 * 9; x < g.dir_x + 6 * 9; x++)
      CHECK(px_is_color(&b, x, y, pal->background),
            "hovered modeline dir segment paints background highlight");
    for (x = g.dir_x; x < g.dir_x + 3 * 9; x++)
      CHECK(px_is_color(&b, x, y, pal->status_bg),
            "non-hover modeline dir prefix keeps status_bg fill");
  }

  /* Hovering the separator (column 2) leaves the row unhighlighted. */
  memset(pixels, 0, sizeof(pixels));
  h.pointer_x = (double)g.dir_x + 2.5 * h.cell_w;
  host_draw_modeline_row(&h, &b, NULL, &g, 1, NULL, "ab/cdef", NULL);
  for (y = g.row_y0; y < g.row_y1; y++)
    for (x = g.dir_x; x < g.dir_x + g.dir_w; x++)
      CHECK(px_is_color(&b, x, y, pal->status_bg),
            "separator hover keeps modeline row status_bg");
}

static void test_code_modeline_agent_spacing(void) {
  Host h;
  ServiceView v;
  ServiceViewEntry e;
  ServicePane p;
  HostModelineGeom g;
  int line_hs[2] = { 19, 31 };
  int si;

  memset(&h, 0, sizeof(h));
  memset(&v, 0, sizeof(v));
  memset(&e, 0, sizeof(e));
  memset(&p, 0, sizeof(p));
  h.scale = 1;
  h.cell_w = 9.0;
  h.opt.size_px = 16;
  h.width = 80;
  h.height = 20;
  h.content_top = 0;
  h.status_top = 200;
  p.id = (char *)"pane-1";
  p.view = (char *)"view-1";
  p.cols = 80;
  p.rows = 10;
  e.id = (char *)"view-1";
  e.kind = (char *)"external-stream";
  e.agent = (char *)"build";
  e.container_ref = (char *)"docker";
  v.entries = &e;
  v.n_entries = 1;
  v.panes = &p;
  v.n_panes = 1;
  v.active_pane = (char *)"pane-1";

  /* The ⚡ agent control reserves a one-cell glyph advance (not the vector
   * icon_size slot), so its width does not grow with line_h/icon size and its
   * label sits one cell after the bolt. */
  for (si = 0; si < 2; si++) {
    int pad = 2 * h.scale;
    int expected = 2 * pad + (int)llround(h.cell_w) +
                   (int)llround(5.0 * h.cell_w);

    h.line_h = line_hs[si];
    memset(&g, 0, sizeof(g));
    CHECK(host_pane_modeline_geom(&h, &v, &p, 0, 0, 800, 200, &g),
          "code modeline geometry computed");
    CHECK(g.code_controls == 1, "code modeline controls active");
    CHECK_INT(g.code_agent_w, expected,
              "code agent control width uses one-cell bolt advance");
    CHECK_INT(g.code_agent_x - (g.code_docker_x + g.code_docker_w), 1,
              "code docker/agent controls keep one-cell gap");
  }
}

static void test_ppm_writer(void) {
  char path[] = "/tmp/opencode/trich-unit-ppm-XXXXXX";
  unsigned char data[2 * 2 * 4] = {
    0x1e, 0x1e, 0x1e, 0xff, 0x01, 0x02, 0x03, 0xff,
    0x04, 0x05, 0x06, 0xff, 0x07, 0x08, 0x09, 0xff
  };
  const unsigned char want[] =
    "P6\n2 2\n255\n"
    "\x1e\x1e\x1e" "\x03\x02\x01" "\x06\x05\x04" "\x09\x08\x07";
  ShmBuffer b;
  FILE *f;
  unsigned char got[sizeof(want) + 8];
  size_t n;

  memset(&b, 0, sizeof(b));
  b.data = data;
  b.w = 2;
  b.h = 2;
  b.stride = 8;
  {
    int fd = mkstemp(path);
    CHECK(fd >= 0, "mkstemp");
    if (fd >= 0)
      close(fd);
  }
  CHECK_INT(write_ppm(&b, path), 0, "write_ppm ok");
  f = fopen(path, "rb");
  CHECK(f != NULL, "reopen ppm");
  n = f ? fread(got, 1, sizeof(got), f) : 0;
  if (f)
    fclose(f);
  CHECK_INT(n, sizeof(want) - 1, "ppm byte length");
  CHECK(n == sizeof(want) - 1 && memcmp(got, want, sizeof(want) - 1) == 0,
        "ppm exact P6 bytes");
  unlink(path);
}

static int count_framebuffer_ink(const ShmBuffer *b) {
  int x;
  int y;
  int n = 0;

  for (y = 0; y < b->h; y++)
    for (x = 0; x < b->w; x++) {
      const unsigned char *p =
          b->data + (size_t)y * (size_t)b->stride + (size_t)x * 4;

      if (p[0] || p[1] || p[2])
        n++;
    }
  return n;
}

static void test_css_syntax_meta(void) {
  HostModeInfo mi;
  char line[32];
  char block[32];

  CHECK_INT(syntax_detect_language("web/site.css", NULL), SYN_LANG_CSS, "detect .css");
  CHECK_INT(syntax_detect_language("web/SITE.CSS", NULL), SYN_LANG_CSS, "detect .CSS");
  CHECK_INT(syntax_detect_language("web/site.scss", NULL), SYN_LANG_PLAIN, "scss plain");
  CHECK_INT(syntax_detect_language("web/site.less", NULL), SYN_LANG_PLAIN, "less plain");
  CHECK_INT(syntax_detect_language("web/site.sass", NULL), SYN_LANG_PLAIN, "sass plain");
  host_mode_from_syntax(SYN_LANG_CSS, "editable", 0, &mi);
  CHECK_STR(mi.mode_key, "css", "css mode key");
  CHECK_STR(mi.mode_name, "CSS", "css mode name");
  CHECK_STR(mi.lang, "css", "css mode lang");
  CHECK_STR(mi.icon_name, "css", "css icon name");
  CHECK_INT(mi.icon_kind, HOST_MODE_ICON_BADGE, "css icon kind");
  host_mode_comment_tokens("css", line, sizeof(line), block, sizeof(block));
  CHECK_STR(line, "", "css has no line comment token");
  CHECK_STR(block, "/* ... */", "css block comment token");
  CHECK_INT(host_icon_font_codepoint("css"), 0xf742, "css icon codepoint");
}

static void test_icon_mode(ShmBuffer *b) {
  int a = count_framebuffer_ink(b);
  HostColor white = { 255, 255, 255 };

  host_draw_mode_icon(NULL, b, HOST_MODE_ICON_TEXT, "text", NULL, 4, 4, 16,
                      1, white, 0, 0, b->w, b->h);
  CHECK(count_framebuffer_ink(b) > a, "procedural fallback icon draws ink");
  a = count_framebuffer_ink(b);
  host_draw_modeline_close_icon(b, 4, 4, 14, 14, 1, white, 0, 0, b->w, b->h);
  CHECK(count_framebuffer_ink(b) > a, "modeline close x icon draws ink");
  a = count_framebuffer_ink(b);
  host_draw_dir_clear_icon(b, 4, 4, 14, 1, white, 0, 0, b->w, b->h);
  CHECK(count_framebuffer_ink(b) > a, "Dir clear-marks tick icon draws ink");
}

static void test_icon_font(void) {
  static Host h;
  ShmBuffer b;
  unsigned char pixels[32 * 32 * 4];
  unsigned char pixels2[32 * 32 * 4];
  HostColor white = { 255, 255, 255 };

  CHECK_INT(host_icon_font_codepoint("text"), 0xf38b, "text icon codepoint");
  CHECK_INT(host_icon_font_codepoint("dir"), 0xf3d1, "dir icon codepoint");
  CHECK_INT(host_icon_font_codepoint("letter-g"), 0xf362, "go icon codepoint");
  CHECK_INT(host_icon_font_codepoint("javascript"), 0xf74c, "js icon codepoint");
  CHECK_INT(host_icon_font_codepoint("unknown"), 0, "unknown icon codepoint");
  CHECK_INT(host_icon_font_codepoint(NULL), 0, "null icon codepoint");

  memset(&h, 0, sizeof(h));
  memset(&b, 0, sizeof(b));
  memset(pixels, 0, sizeof(pixels));
  memset(pixels2, 0, sizeof(pixels2));
  b.data = pixels;
  b.w = 32;
  b.h = 32;
  b.stride = 32 * 4;
  test_icon_mode(&b);

  {
    static Host hf;

    memset(&hf, 0, sizeof(hf));
    CHECK(FT_Init_FreeType(&hf.ft) == 0, "unit fallback freetype init");
    setenv("TRICH_ICON_FONT", "/nonexistent/trich-icon.woff", 1);
    CHECK_INT(host_icon_font_ensure(&hf), 0, "missing icon font falls back");
    memset(pixels2, 0, sizeof(pixels2));
    b.data = pixels2;
    host_draw_mode_icon(&hf, &b, HOST_MODE_ICON_TEXT, "text", NULL, 4, 4, 16,
                        1, (HostColor){ 255, 255, 255 }, 0, 0, b.w, b.h);
    CHECK(count_framebuffer_ink(&b) > 0, "missing icon font draws fallback ink");
    memset(pixels, 0, sizeof(pixels));
    b.data = pixels;
    host_draw_mode_icon(&hf, &b, HOST_MODE_ICON_OPTIONS, "options", NULL, 4,
                        4, 16, 1, (HostColor){ 255, 255, 255 }, 0, 0, b.w,
                        b.h);
    CHECK(count_framebuffer_ink(&b) > 0, "options mode icon draws ink");
    memset(pixels2, 0, sizeof(pixels2));
    b.data = pixels2;
    host_draw_options_icon(&b, 4, 4, 16, 16, 1.0,
                           (HostColor){ 255, 255, 255 }, 0, 0, b.w, b.h);
    CHECK(memcmp(pixels, pixels2, sizeof(pixels)) == 0,
          "options mode icon matches top-bar gear");
    b.data = pixels;
    host_render_caches_free(&hf);
    FT_Done_FreeType(hf.ft);
    b.data = pixels;
  }

  if (access("assets/bootstrap-icons.woff", R_OK) != 0) {
    printf("unit: icon font asset absent; procedural fallback check passed\n");
    return;
  }
  memset(pixels, 0, sizeof(pixels));
  setenv("TRICH_ICON_FONT", "assets/bootstrap-icons.woff", 1);
  CHECK(FT_Init_FreeType(&h.ft) == 0, "unit icon freetype init");
  CHECK_INT(host_icon_font_ensure(&h), 1, "unit icon font ensure loads");
  CHECK(h.icon_face != NULL, "unit icon face loaded");
  host_draw_mode_icon(&h, &b, HOST_MODE_ICON_BADGE, "json", NULL, 4, 4, 16,
                      1, white, 0, 0, b.w, b.h);
  CHECK(count_framebuffer_ink(&b) > 0, "icon font glyph draws ink");

  b.data = pixels2;
  host_draw_mode_icon(&h, &b, HOST_MODE_ICON_DIR, "dir", NULL, 4, 4, 16,
                      1, white, 0, 0, b.w, b.h);
  CHECK(memcmp(pixels, pixels2, sizeof(pixels)) != 0,
        "different mode glyphs differ");
  b.data = pixels;
  host_draw_mode_icon(&h, &b, HOST_MODE_ICON_BADGE, "unknown", "G", 4, 4, 16,
                      1, white, 0, 0, b.w, b.h);
  CHECK(count_framebuffer_ink(&b) > 0,
        "unknown icon name falls back to procedural badge");
  host_icon_font_free(&h);
  host_render_caches_free(&h);
  if (h.ft)
    FT_Done_FreeType(h.ft);
}

static void test_disk_popup_geometry(void) {
  Host h;
  HostDiskPopupGeom g;
  ServiceViewEntry ae;

  memset(&h, 0, sizeof(h));
  h.line_h = 19;
  h.ascent_px = 14;
  h.cell_w = 9.0;
  h.width = 800;
  h.height = 400;
  h.content_top = 19;
  h.status_top = 380;
  h.margin_px = 8;
  h.scale = 1;
  h.palette_id = 0;
  h.opt.size_px = 14;
  memset(&ae, 0, sizeof(ae));
  ae.id = "view-1";
  ae.kind = "editable";
  ae.editable = 1;
  ae.buffer_name = "note.txt";
  ae.modified_on_disk = 0;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            0, "popup absent when flag clear");
  ae.modified_on_disk = 1;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            1, "popup layout editable");
  CHECK_INT(g.visible, 1, "popup visible");
  CHECK_INT(g.kind, 0, "popup editable kind");
  CHECK_INT(g.rows, 1, "popup one row wide");
  CHECK_INT(g.box_y0, 38, "popup anchors below modeline/content top");
  CHECK_INT(g.box_x0, 9, "popup inset inside pane left");
  CHECK_INT(g.box_x1, 727, "popup inset inside pane right");
  CHECK_INT(g.accent_x1 - g.accent_x0,
            HOST_DISK_POPUP_ACCENT_LOGICAL, "popup thick left accent");
  CHECK_INT(g.border_y1 - g.border_y0, 1, "popup top border");
  CHECK_INT(g.btn_count, 2, "popup two buttons");
  CHECK_STR(g.btn_label[0], "Revert", "popup revert label");
  CHECK_STR(g.btn_label[1], "Overwrite", "popup overwrite label");
  CHECK_STR(g.btn_state[0], "revert", "popup revert action");
  CHECK_STR(g.btn_state[1], "overwrite", "popup overwrite action");
  CHECK(g.text_x >= g.marker_x1 && g.text_w > 0, "popup text after marker");
  CHECK(g.btn_x0[0] >= g.box_x0 && g.btn_x1[1] <= g.box_x1,
        "popup buttons clipped inside box");
  CHECK(g.btn_y0[0] >= g.box_y0 && g.btn_y1[1] <= g.box_y1,
        "popup buttons vertically inside box");
  CHECK(g.btn_x1[0] <= g.btn_x0[1], "popup buttons non-overlapping");
  {
    uint64_t a = host_disk_popup_scene_hash(1469598103934665603ULL, &g);
    uint64_t b = host_disk_popup_scene_hash(1469598103934665603ULL, &g);

    CHECK(a == b, "popup scene hash deterministic");
    g.btn_x0[0]++;
    CHECK(host_disk_popup_scene_hash(1469598103934665603ULL, &g) != a,
          "popup scene hash covers geometry");
  }

  /* Rendered Markdown uses Revert/Reload (never overwrite/save). */
  memset(&ae, 0, sizeof(ae));
  ae.id = "view-2";
  ae.kind = "markdown";
  ae.surface = "markdown";
  ae.title = "Rich: doc.md";
  ae.modified_on_disk = 1;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            1, "popup layout markdown");
  CHECK_INT(g.kind, 1, "popup markdown kind");
  CHECK_STR(g.btn_label[0], "Revert", "markdown popup revert label");
  CHECK_STR(g.btn_label[1], "Reload", "markdown popup reload label");
  CHECK_STR(g.btn_state[1], "reload", "markdown popup reload action");
  CHECK_STR(g.buffer, "Rich: doc.md", "markdown popup safe title");
  ae.modified_on_disk = 0;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            0, "no popup on clean/from-buffer markdown");

  /* Dir and output are never popup surfaces. */
  memset(&ae, 0, sizeof(ae));
  ae.kind = "dir";
  ae.surface = "dir";
  ae.modified_on_disk = 1;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            0, "no popup on dir");
  ae.kind = "output";
  ae.surface = "output";
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 8, 19, 728, 380, 38, 18,
                                   &g),
            0, "no popup on output");

  /* Narrow/tiny panes wrap buttons to a second row and remain clipped. */
  memset(&ae, 0, sizeof(ae));
  ae.kind = "editable";
  ae.editable = 1;
  ae.modified_on_disk = 1;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 0, 19, 198, 380, 38, 18,
                                   &g),
            1, "popup narrow layout");
  CHECK_INT(g.rows, 2, "narrow popup wraps to two rows");
  CHECK(g.box_x1 <= 198, "narrow popup clipped to pane");
  CHECK(g.text_x >= g.box_x0 && g.text_x + g.text_w <= g.box_x1,
        "narrow popup text clipped");
  CHECK(g.btn_x0[0] >= g.box_x0 && g.btn_x1[1] <= g.box_x1,
        "narrow popup buttons inside pane");
  CHECK(g.btn_y0[1] >= g.box_y0 + h.line_h, "narrow second button row ");
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 0, 19, 99, 380, 38, 2,
                                   &g),
            1, "popup tiny layout");
  CHECK(g.box_x1 <= 99 && g.box_y1 <= 38 + 2 * h.line_h,
        "tiny popup clipped to 2 rows");
  CHECK(g.btn_x1[1] > g.btn_x0[1] && g.btn_y1[1] > g.btn_y0[1],
        "tiny popup buttons still hit-testable");

  /* scale=2 scales accent/borders and keeps geometry deterministic. */
  h.scale = 2;
  h.line_h = 38;
  h.cell_w = 18.0;
  h.width = 800;
  h.status_top = 760;
  CHECK_INT(host_disk_popup_layout(&h, &ae, NULL, 16, 38, 1456, 760, 76, 18,
                                   &g),
            1, "popup scale2 layout");
  CHECK_INT(g.accent_x1 - g.accent_x0,
            2 * HOST_DISK_POPUP_ACCENT_LOGICAL, "scale2 popup accent");
  CHECK_INT(g.border_y1 - g.border_y0, 2, "scale2 popup top border");
  CHECK(g.marker_y1 > g.marker_y0 && g.text_h >= 38, "scale2 popup text");
}

static void context_menu_test_item(HostContextMenu *m, int kind,
                                   const char *name, const char *cmd,
                                   const char *key, int enabled) {
  HostContextMenuItem *it;

  if (!m || m->n_items >= HOST_CONTEXT_MENU_MAX_ITEMS)
    return;
  it = &m->items[m->n_items++];
  memset(it, 0, sizeof(*it));
  it->kind = kind;
  it->enabled = enabled;
  if (name)
    snprintf(it->name, sizeof(it->name), "%s", name);
  if (cmd)
    snprintf(it->cmd, sizeof(it->cmd), "%s", cmd);
  if (key)
    snprintf(it->key, sizeof(it->key), "%s", key);
}

static void context_menu_test_build(Host *h) {
  HostContextMenu *m = &h->context_menu;

  memset(m, 0, sizeof(*m));
  m->active = 1;
  m->selected = -1;
  m->hover = -1;
  snprintf(m->pane, sizeof(m->pane), "%s", "pane-1");
  snprintf(m->view, sizeof(m->view), "%s", "view-1");
  snprintf(m->surface, sizeof(m->surface), "%s", "editable");
  m->pane_known = 1;
  m->view_known = 1;
  m->editable = 1;
  m->focused = 1;
  m->has_selection = 1;
  m->clipboard_available = 1;
  m->click_px = 60;
  m->click_py = 60;
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ICON_PARENT, "\xe2\x8b\x80",
                         "parent", "", 1);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ICON_BURY, "\xe2\x9f\xb1",
                         "bury", "", 1);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_SEPARATOR, "", "", "", 0);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM, "Cut", "cut", "C-w", 1);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM, "Copy", "copy", "A-w", 1);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM, "Paste", "paste", "C-y", 0);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_SEPARATOR, "", "", "", 0);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM, "Spell Check Word",
                         "spell check word at click", "", 0);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_SEPARATOR, "", "", "", 0);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM,
                         "Run This Line In Shell", "run this line", "", 1);
  context_menu_test_item(m, HOST_CONTEXT_ITEM_ITEM,
                         "Run This Line In Other Pane",
                         "run this line in other pane", "", 1);
}

static void test_context_menu_layout_and_hash(void) {
  Host h;
  HostContextMenu *m;
  uint64_t base;
  int i;

  memset(&h, 0, sizeof(h));
  h.line_h = 19;
  h.ascent_px = 14;
  h.cell_w = 9.0;
  h.width = 800;
  h.height = 400;
  h.content_top = 19;
  h.status_top = 380;
  h.margin_px = 8;
  h.scale = 1;
  h.palette_id = 0;
  context_menu_test_build(&h);
  m = &h.context_menu;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu layout active");
  CHECK_INT(m->n_items, 11, "context menu item count");
  CHECK_INT(m->x0, 60, "context menu anchors at click x");
  CHECK_INT(m->y0, 60, "context menu anchors at click y");
  CHECK(m->x1 > m->x0 && m->y1 > m->y0, "context menu positive size");
  CHECK(m->x1 <= 800 && m->y1 <= 400, "context menu inside window");
  CHECK_INT(m->border, 1, "context menu scale1 border");
  CHECK_INT(m->row_h, 23, "context menu scale1 row height");
  CHECK_INT(m->max_scroll, 0, "context menu fits at 800x400");
  CHECK_INT(m->view_h, m->content_h, "context menu full content visible");
  CHECK_INT(m->items[0].kind, HOST_CONTEXT_ITEM_ICON_PARENT,
            "context menu parent icon kind");
  CHECK_INT(m->items[1].kind, HOST_CONTEXT_ITEM_ICON_BURY,
            "context menu bury icon kind");
  CHECK_INT(m->items[0].y0, m->items[1].y0,
            "context menu parent/bury share one icon row");
  CHECK_INT(m->items[1].x0, m->items[0].x1,
            "context menu icon row side by side");
  CHECK_INT(m->items[2].x1 - m->items[2].x0,
            m->items[3].x1 - m->items[3].x0,
            "context menu separator spans content width");
  CHECK(m->items[9].y0 >= m->items[4].y1, "context menu rows ordered");
  for (i = 0; i < m->n_items; i++)
    CHECK_INT(m->items[i].visible, 1, "context menu all rows visible");
  CHECK_INT(host_context_menu_cursor_hit(&h, 200, 126), 1,
            "context menu cursor hit enabled Copy row");
  CHECK_INT(host_context_menu_cursor_hit(&h, 200, 172), 0,
            "context menu cursor hit disabled Spell/Paste row");
  CHECK_INT(host_context_menu_cursor_hit(&h, 5, 5), 0,
            "context menu cursor hit outside");
  {
    int line = -1, col = -1;

    m->click_line = 7;
    m->click_col = 3;
    m->has_click = 1;
    CHECK_INT(host_context_menu_click_target(&h, &line, &col), 0,
              "context menu click target inactive without dispatch");
    m->click_dispatch = 1;
    CHECK_INT(host_context_menu_click_target(&h, &line, &col), 1,
              "context menu click target active during dispatch");
    CHECK_INT(line, 7, "context menu click target line");
    CHECK_INT(col, 3, "context menu click target col");
    m->has_click = 0;
    CHECK_INT(host_context_menu_click_target(&h, &line, &col), 0,
              "context menu click target requires mapped click");
    m->click_dispatch = 0;
    m->has_click = 1;
    CHECK_INT(host_context_menu_click_target(&h, &line, &col), 0,
              "context menu click target cleared after dispatch");
  }
  {
    int x0 = m->x0, y0 = m->y0, w = m->x1 - m->x0, hh = m->y1 - m->y0;
    int cut_y = m->items[3].y0;

    CHECK_INT(host_context_menu_layout(&h), 1, "context menu relayout");
    CHECK_INT(m->x0, x0, "context menu x deterministic");
    CHECK_INT(m->y0, y0, "context menu y deterministic");
    CHECK_INT(m->x1 - m->x0, w, "context menu w deterministic");
    CHECK_INT(m->y1 - m->y0, hh, "context menu h deterministic");
    CHECK_INT(m->items[3].y0, cut_y, "context menu row y deterministic");
  }

  /* Bottom-right clamping stays inside the window with margin. */
  m->click_px = 760;
  m->click_py = 380;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu bottom-right layout");
  CHECK(m->x0 >= 0 && m->y0 >= 0 && m->x1 <= 800 && m->y1 <= 400,
        "context menu clamped inside window");
  CHECK_INT(m->x0, 800 - (m->x1 - m->x0) - 10,
            "context menu right clamp margin");
  CHECK_INT(m->y0, 400 - (m->y1 - m->y0) - 10,
            "context menu bottom clamp margin");

  /* Narrow window clamps height, allows scroll, and hides clipped rows. */
  m->click_px = 60;
  m->click_py = 60;
  h.width = 400;
  h.height = 160;
  h.status_top = 160;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu narrow layout");
  CHECK(m->x1 <= 400 && m->y1 <= 160, "context menu narrow inside window");
  CHECK_INT(m->y0, 10, "context menu narrow bottom clamp");
  CHECK(m->max_scroll > 0, "context menu narrow scrollable");
  CHECK(m->view_h < m->content_h, "context menu narrow clips content");
  CHECK_INT(m->items[10].visible, 0, "context menu bottom row clipped");
  m->scroll_px = 99999;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu scroll clamp layout");
  CHECK_INT(m->scroll_px, m->max_scroll, "context menu scroll clamped to max");
  CHECK_INT(m->items[10].visible, 1, "context menu bottom row visible scrolled");
  CHECK_INT(m->items[0].visible, 0, "context menu top row hidden scrolled");
  CHECK_INT(m->items[10].y1, m->content_y1,
            "context menu bottom row aligned at scroll end");

  /* Tiny window: both width and height clamp, menu remains drawable. */
  h.width = 240;
  h.height = 100;
  h.status_top = 100;
  m->scroll_px = 0;
  m->click_px = 30;
  m->click_py = 30;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu tiny layout");
  CHECK(m->x0 >= 0 && m->y0 >= 0 && m->x1 <= 240 && m->y1 <= 100,
        "context menu tiny clipped to window");
  CHECK(m->x1 - m->x0 >= 4 && m->y1 - m->y0 >= 2,
        "context menu tiny still visible");
  CHECK(m->max_scroll > 0, "context menu tiny scrollable");

  /* scale=2 physical geometry and hits. */
  h.width = 800;
  h.height = 400;
  h.status_top = 760;
  h.scale = 2;
  h.line_h = 38;
  h.cell_w = 18.0;
  m->click_px = 120;
  m->click_py = 120;
  m->scroll_px = 0;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu scale2 layout");
  CHECK_INT(m->border, 2, "context menu scale2 border");
  CHECK_INT(m->row_h, 46, "context menu scale2 row height");
  CHECK_INT(m->x0, 120, "context menu scale2 physical anchor x");
  CHECK_INT(m->y0, 120, "context menu scale2 physical anchor y");
  CHECK(m->x1 <= 1600 && m->y1 <= 800, "context menu scale2 inside window");
  CHECK(m->x1 - m->x0 > 286, "context menu scale2 wider than scale1");
  CHECK_INT(host_context_menu_cursor_hit(&h, 200, 126), 1,
            "context menu scale2 logical cursor hit enabled row");
  CHECK_INT(host_context_menu_cursor_hit(&h, 5, 5), 0,
            "context menu scale2 cursor hit outside");

  /* Scene hash deterministic and covers geometry/state/names/items. */
  h.width = 800;
  h.height = 400;
  h.status_top = 380;
  h.scale = 1;
  h.line_h = 19;
  h.cell_w = 9.0;
  m->click_px = 60;
  m->click_py = 60;
  CHECK_INT(host_context_menu_layout(&h), 1, "context menu hash layout");
  base = host_context_menu_scene_hash(1469598103934665603ULL, &h);
  CHECK(base == host_context_menu_scene_hash(1469598103934665603ULL, &h),
        "context menu scene hash deterministic");
  m->selected = 4;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers selection");
  m->selected = -1;
  m->hover = 9;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers hover");
  m->hover = -1;
  m->scroll_px = 1;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers scroll");
  m->scroll_px = 0;
  m->x0++;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers geometry");
  m->x0--;
  snprintf(m->items[3].name, sizeof(m->items[3].name), "%s", "CutX");
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers item name");
  snprintf(m->items[3].name, sizeof(m->items[3].name), "%s", "Cut");
  snprintf(m->items[3].cmd, sizeof(m->items[3].cmd), "%s", "cutx");
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers item cmd");
  snprintf(m->items[3].cmd, sizeof(m->items[3].cmd), "%s", "cut");
  snprintf(m->items[3].key, sizeof(m->items[3].key), "%s", "C-x");
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers item key");
  snprintf(m->items[3].key, sizeof(m->items[3].key), "%s", "C-w");
  m->items[3].enabled = 0;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers item enabled");
  m->items[3].enabled = 1;
  m->active = 0;
  CHECK(host_context_menu_scene_hash(1469598103934665603ULL, &h) != base,
        "context menu scene hash covers active state");
}

static void test_context_menu_code_at_click(void) {
  Host h;
  ServiceViewEntry e;
  char *lines[] = {
    (char *)"printf LINE_OK",
    (char *)"alpha two",
    (char *)"`printf INLINE_OK` three",
    (char *)"```",
    (char *)"printf CODE_OK",
    (char *)"```",
    (char *)"plain tail"
  };
  char *window_lines[] = {
    (char *)"```",
    (char *)"printf CODE_OK",
    (char *)"```",
    (char *)"plain",
    (char *)"`inline`"
  };
  char *unclosed_lines[] = {
    (char *)"~~~",
    (char *)"still fenced",
    (char *)"tail"
  };

  memset(&h, 0, sizeof(h));
  memset(&e, 0, sizeof(e));
  e.id = (char *)"view-1";
  e.kind = (char *)"editable";
  e.surface = (char *)"document";
  e.editable = 1;
  e.lines = lines;
  e.n_lines = 7;
  e.line_count = 7;
  CHECK_INT(host_context_code_at_click(&h, &e, 0, 3), 0,
            "context code no code on plain line");
  CHECK_INT(host_context_code_at_click(&h, &e, 1, 0), 0,
            "context code alpha line no code");
  CHECK_INT(host_context_code_at_click(&h, &e, 2, 0), 1,
            "context code inline span opening backtick");
  CHECK_INT(host_context_code_at_click(&h, &e, 2, 8), 1,
            "context code inline span middle");
  CHECK_INT(host_context_code_at_click(&h, &e, 2, 17), 1,
            "context code inline span closing backtick");
  CHECK_INT(host_context_code_at_click(&h, &e, 2, 18), 0,
            "context code inline span ends after closing backtick");
  CHECK_INT(host_context_code_at_click(&h, &e, 3, 0), 1,
            "context code fenced opener line");
  CHECK_INT(host_context_code_at_click(&h, &e, 4, 4), 1,
            "context code fenced body line");
  CHECK_INT(host_context_code_at_click(&h, &e, 5, 2), 1,
            "context code fenced closer line");
  CHECK_INT(host_context_code_at_click(&h, &e, 6, 1), 0,
            "context code after fenced block");

  /* Windowed metadata: lines[] holds only the negotiated window while
   * global_line is offset by window_start_line. */
  memset(&e, 0, sizeof(e));
  e.id = (char *)"view-2";
  e.kind = (char *)"editable";
  e.surface = (char *)"document";
  e.editable = 1;
  e.lines = window_lines;
  e.n_lines = 5;
  e.line_count = 7;
  e.has_window = 1;
  e.window_start_line = 2;
  e.window_line_count = 7;
  CHECK_INT(host_context_code_at_click(&h, &e, 4, 3), 1,
            "context code windowed fenced body");
  CHECK_INT(host_context_code_at_click(&h, &e, 6, 1), 1,
            "context code windowed inline span");
  CHECK_INT(host_context_code_at_click(&h, &e, 6, 9), 0,
            "context code windowed inline span outside");

  /* Unclosed fences extend to end of buffer; non-editable surfaces return 0. */
  memset(&e, 0, sizeof(e));
  e.kind = (char *)"editable";
  e.surface = (char *)"document";
  e.editable = 1;
  e.lines = unclosed_lines;
  e.n_lines = 3;
  e.line_count = 3;
  CHECK_INT(host_context_code_at_click(&h, &e, 0, 0), 1,
            "context code unclosed fence opener");
  CHECK_INT(host_context_code_at_click(&h, &e, 2, 0), 1,
            "context code unclosed fence extends to end");
  e.kind = (char *)"dir";
  e.editable = 0;
  CHECK_INT(host_context_code_at_click(&h, &e, 1, 0), 0,
            "context code non-editable surface ignored");
  CHECK_INT(host_context_code_at_click(&h, NULL, 0, 0), 0,
            "context code NULL entry ignored");
}


static void test_primary_helpers(void) {
  Host h;
  SliceCore *core;
  SliceResult res;
  char *out = NULL;
  size_t len = 0;
  int trunc = 0;

  CHECK(host_text_utf8_valid("abc", 3), "utf8 ASCII valid");
  CHECK(host_text_utf8_valid("a\xc3\xa9z", 4), "utf8 2-byte valid");
  CHECK(host_text_utf8_valid("\xe4\xb8\xad", 3), "utf8 3-byte valid");
  CHECK(host_text_utf8_valid("\xf0\x9f\x98\x80", 4), "utf8 4-byte valid");
  CHECK(!host_text_utf8_valid("a\xc3", 2), "utf8 truncated rejected");
  CHECK(!host_text_utf8_valid("a\xffb", 3), "utf8 invalid byte rejected");
  CHECK(!host_text_utf8_valid("\xc0\xaf", 2), "utf8 overlong rejected");
  CHECK(!host_text_utf8_valid("\xed\xa0\x80", 3), "utf8 surrogate rejected");
  CHECK(!host_text_utf8_valid("a\0b", 3), "utf8 NUL rejected");

  memset(&h, 0, sizeof(h));
  core = slice_new(NULL);
  CHECK(core != NULL, "primary unit slice_new");
  if (!core)
    return;
  slice_result_init(&res);
  CHECK(slice_open_text(core, "*primary-unit*", "alpha beta\nsecond\n", &res),
        "primary unit open_text");
  slice_result_free(&res);
  h.core = core;
  slice_result_init(&res);
  (void)slice_key(core, "C-space", &res);
  slice_result_free(&res);
  {
    const char *args[1] = { "5" };
    slice_result_init(&res);
    (void)slice_command(core, "set-point", args, 1, &res);
    slice_result_free(&res);
  }
  CHECK_INT(host_primary_selection_text(&h, &out, &len, &trunc), 1,
            "primary unit selection extracted");
  CHECK_INT((int)len, 5, "primary unit selection length");
  CHECK(out && strcmp(out, "alpha") == 0, "primary unit selection text");
  CHECK_INT(trunc, 0, "primary unit selection not truncated");
  free(out);
  out = NULL;
  slice_result_init(&res);
  (void)slice_key(core, "C-g", &res);
  slice_result_free(&res);
  CHECK_INT(host_primary_selection_text(&h, &out, &len, &trunc), 0,
            "primary unit cleared selection none");
  free(out);
  out = NULL;
  slice_free(core);
  memset(&h, 0, sizeof(h));
  h.opt.primary_text = "FLAGTEXT";
  h.keyboard_focused = 1;
  h.last_input_serial = 1;
  host_primary_on_focus(&h, 1, "unit");
  CHECK_INT(h.primary_own_valid, 1, "primary unit flag own stored");
  host_primary_on_unfocus(&h, 2, "keyboard_leave");
  CHECK_INT(h.primary_own_valid, 1, "primary unit unfocus retains own");
  CHECK(h.primary_own_text && strcmp(h.primary_own_text, "FLAGTEXT") == 0,
        "primary unit unfocus retains text");
  host_primary_on_unfocus(&h, 0, "cleanup");
  CHECK_INT(h.primary_own_valid, 0, "primary unit cleanup clears own");
  CHECK(h.primary_own_text == NULL, "primary unit cleanup frees text");
}

static void test_prompt_panel_geom(void) {
  Host h;
  HostPromptPanelGeom g;
  char longtext[160];

  memset(&h, 0, sizeof(h));
  h.scale = 1;
  h.line_h = 19;
  h.cell_w = 9.0;
  h.width = 800;
  h.height = 400;
  h.margin_px = 8;
  h.content_top = 19;
  h.status_top = 381;
  h.vis_rows = 18;
  h.opt.size_px = 16;
  h.host_prompt_active = 1;
  strcpy(h.host_prompt_kind, "compile");
  strcpy(h.host_prompt_dir, "/work/sub");
  strcpy(h.host_prompt_text, "hello world");
  h.host_prompt_cursor = 5;
  CHECK_INT(host_prompt_panel_kind(&h), 1, "panel kind compile");
  CHECK_INT(host_prompt_panel_shift_rows(&h, NULL), 1,
            "compile panel shifts one content row");
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "compile panel geom valid");
  CHECK_INT(g.header_rows, 1, "panel header row partition");
  CHECK_INT(g.input_rows, 1, "panel input row partition");
  CHECK_INT(g.under_rows, 0, "compile panel no under rows");
  CHECK_INT(g.content_shift_rows, 1, "panel content shift rows");
  CHECK_INT(g.content_shift, 19, "panel content shift pixels");
  CHECK_INT(g.y1 - g.y0, 40, "panel height two rows plus header pad");
  CHECK_INT(g.x0, 8, "panel full content width x0");
  CHECK_INT(g.x1, 792, "panel full content width x1");
  CHECK_INT(g.content_y0, g.y1, "panel content below");
  CHECK_INT(g.content_rows, 17, "panel reduces content rows");
  CHECK_INT(g.cursor_col, 5, "panel cursor display col");
  CHECK_INT(g.scroll_col, 0, "panel initial no horizontal scroll");
  CHECK_INT(g.cursor_x, g.input_text_x0 + 45, "panel cursor pixel position");
  CHECK_STR(g.title, "Compile Command in /work/sub", "compile panel title");
  CHECK_STR(g.icon_name, "compile", "compile panel icon name");
  CHECK_INT(g.icon_kind, HOST_MODE_ICON_SHELL, "compile panel icon kind");
  CHECK_INT(g.input_x0, g.x0 + 8, "panel input padded x0");
  CHECK_INT(g.input_x1, g.x1 - 8, "panel input padded x1");
  CHECK_INT(g.input_x1 - g.input_x0, (g.x1 - g.x0) - 16,
            "panel input outer padding width");
  CHECK_INT(g.input_text_x0, g.input_x0 + 6, "panel input text padded x0");
  CHECK_INT(g.font_px, 16, "panel font px");

  memset(longtext, 'a', sizeof(longtext) - 1);
  longtext[sizeof(longtext) - 1] = '\0';
  strcpy(h.host_prompt_text, longtext);
  h.host_prompt_cursor = strlen(longtext);
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "long input panel geom valid");
  CHECK_INT(g.input_wrap_rows, 2, "long input soft-wraps to two rows");
  CHECK_INT(g.input_line, 1, "long input cursor wraps to second row");
  CHECK(g.cursor_col <= g.input_cols, "long input cursor stays within wrapped cols");
  CHECK_INT(g.cursor_col, (int)strlen(longtext) - g.input_cols,
            "long input cursor col on wrapped row");
  CHECK_INT(g.scroll_col, 0, "soft-wrapped input does not horizontally scroll");
  CHECK(g.cursor_x + 2 <= g.input_x1, "long input cursor remains inside field");

  /* Tiny pane clamps the panel to one row (input row, header skipped) while
   * still leaving one buffer row. */
  memset(&h, 0, sizeof(h));
  h.scale = 1;
  h.line_h = 19;
  h.cell_w = 9.0;
  h.width = 320;
  h.height = 110;
  h.margin_px = 8;
  h.content_top = 19;
  h.status_top = 95;
  h.vis_rows = 2;
  h.opt.size_px = 16;
  h.host_prompt_active = 1;
  strcpy(h.host_prompt_kind, "shell");
  strcpy(h.host_prompt_dir, "sub");
  strcpy(h.host_prompt_text, "ls");
  h.host_prompt_cursor = 2;
  CHECK_INT(host_prompt_panel_shift_rows(&h, NULL), 0,
            "tiny panel clamps to one row");
  CHECK_INT(host_prompt_panel_geom(&h, 320, 110, &g), 1, "tiny panel geom valid");
  CHECK_INT(g.header_rows, 0, "tiny panel skips header row");
  CHECK_INT(g.input_rows, 1, "tiny panel keeps input row");
  CHECK_INT(g.content_shift_rows, 0, "tiny panel shifts no content rows");
  CHECK_INT(g.content_rows, 2, "tiny top panel keeps content rows");
  CHECK_STR(g.title, "Shell Command in sub", "shell panel title");

  /* Code agent prompt/steer panels anchor to the bottom of the pane while
   * other panel prompts stay at the top. */
  memset(&h, 0, sizeof(h));
  h.scale = 1;
  h.line_h = 19;
  h.cell_w = 9.0;
  h.width = 800;
  h.height = 400;
  h.margin_px = 8;
  h.content_top = 19;
  h.status_top = 381;
  h.vis_rows = 18;
  h.opt.size_px = 16;
  h.host_prompt_active = 1;
  strcpy(h.host_prompt_kind, "code-prompt");
  strcpy(h.host_prompt_text, "hello");
  h.host_prompt_cursor = 5;
  CHECK_INT(host_prompt_panel_kind(&h), 1, "code prompt is a panel kind");
  CHECK_INT(host_prompt_panel_bottom_kind(&h), 1, "code prompt anchors bottom");
  CHECK_INT(host_prompt_panel_shift_rows(&h, NULL), 2, "code prompt reserves two rows");
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1, "code prompt geom valid");
  CHECK_INT(g.y1, 381, "code prompt panel bottom at pane bottom");
  CHECK_INT(g.y0, 343, "code prompt panel starts two rows up");
  CHECK_INT(g.input_y1, 381, "code prompt input row at bottom");
  CHECK_INT(g.content_shift_rows, 0, "code prompt does not shift content down");
  CHECK_INT(g.content_shift, 0, "code prompt content shift pixels zero");
  CHECK_INT(g.inset_rows, 2, "code prompt reports reserved inset rows");
  CHECK_INT(g.content_y0, 38, "code prompt content stays at top");
  CHECK_INT(g.content_rows, 16, "code prompt still reduces content rows");
  strcpy(h.host_prompt_text, "one\ntwo\nthree");
  h.host_prompt_cursor = strlen(h.host_prompt_text);
  CHECK_INT(host_prompt_panel_shift_rows(&h, NULL), 4,
            "multiline code prompt reserves header plus three input rows");
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "multiline code prompt geom valid");
  CHECK_INT(g.header_rows, 1, "multiline code prompt keeps header row");
  CHECK_INT(g.input_rows, 3, "multiline code prompt grows input rows");
  CHECK_INT(g.under_rows, 0, "multiline code prompt no under rows");
  CHECK_INT(g.y0, 381 - 4 * 19, "multiline code prompt panel grows upward");
  CHECK_INT(g.input_y1, 381, "multiline code prompt input ends at bottom");
  CHECK_INT(g.input_line, 2, "multiline code prompt cursor line");
  CHECK_INT(g.input_scroll_line, 0, "multiline code prompt no vertical scroll");
  CHECK_INT(g.cursor_col, 5, "multiline code prompt cursor column on last line");
  CHECK_INT(g.cursor_x, g.input_text_x0 + 45,
            "multiline code prompt cursor x from cursor line column");
  strcpy(h.host_prompt_text, "0\n1\n2\n3\n4\n5\n6\n7\n8\n9");
  h.host_prompt_cursor = strlen(h.host_prompt_text);
  CHECK_INT(host_prompt_panel_shift_rows(&h, NULL), 9,
            "multiline code prompt caps at eight input rows");
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "long multiline code prompt geom valid");
  CHECK_INT(g.input_rows, 8, "long multiline code prompt input rows capped");
  CHECK_INT(g.input_line, 9, "long multiline cursor line");
  CHECK_INT(g.input_scroll_line, 2, "long multiline scrolls to cursor line");
  strcpy(h.host_prompt_text, "hello");
  h.host_prompt_cursor = 5;
  strcpy(h.host_prompt_kind, "code-steer");
  CHECK_INT(host_prompt_panel_bottom_kind(&h), 1, "code steer anchors bottom");
  strcpy(h.host_prompt_kind, "compile");
  CHECK_INT(host_prompt_panel_bottom_kind(&h), 0, "compile prompt stays top");

  /* Open-file/dir prompt recent rows reserve/scroll when selected. */
  memset(&h, 0, sizeof(h));
  h.scale = 1;
  h.line_h = 19;
  h.cell_w = 9.0;
  h.width = 800;
  h.height = 400;
  h.margin_px = 8;
  h.content_top = 19;
  h.status_top = 381;
  h.vis_rows = 18;
  h.opt.size_px = 16;
  h.host_prompt_active = 1;
  strcpy(h.host_prompt_kind, "open-file");
  strcpy(h.host_prompt_dir, ".");
  h.host_prompt_suggest_count = 4;
  h.host_recent_file_count = 3;
  h.host_prompt_recent_cursor = -1;
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "open-file recents geom valid");
  CHECK_INT(g.under_kind, 1, "open-file under kind");
  CHECK_INT(g.under_rec_selected, -1, "open-file recents unselected");
  CHECK_INT(g.under_visible, 4, "open-file all suggestions visible");
  CHECK_INT(g.under_rec_shown, 3, "open-file three recents visible");
  CHECK_INT(g.under_rec_y, 4, "open-file recents after suggestions");
  h.host_prompt_recent_cursor = 1;
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "open-file selected recent geom valid");
  CHECK_INT(g.under_selected, -1, "selected recent clears suggestion highlight");
  CHECK_INT(g.under_rec_selected, 1, "selected recent index carried");
  CHECK_INT(g.under_rec_shown, 3, "selected recent block still shown");
  h.host_prompt_suggest_count = 20;
  h.host_recent_file_count = 5;
  h.host_prompt_recent_cursor = 4;
  CHECK_INT(host_prompt_panel_geom(&h, 800, 400, &g), 1,
            "open-file long selected recent geom valid");
  CHECK(g.under_rec_shown >= 1, "long recents shows selected rows");
  CHECK(g.under_rec_top >= 1, "long recents scrolls selected recent into window");
  CHECK(g.under_rec_top + g.under_rec_shown <= 5,
        "recent window stays in recent bounds");
  CHECK_INT(g.under_visible + g.under_rec_shown + 1, g.under_rows,
            "selected recent reflows suggestions to reserve recent block");

  strcpy(h.host_prompt_kind, "dir-delete-confirm");
  CHECK_INT(host_prompt_panel_kind(&h), 0, "y/n confirm not a panel kind");
  strcpy(h.host_prompt_kind, "goto-line");
  CHECK_INT(host_prompt_panel_kind(&h), 0, "goto-line not a panel kind");
  strcpy(h.host_prompt_kind, "execute");
  CHECK_INT(host_prompt_panel_kind(&h), 0, "execute overlay not a panel kind");
}

static void test_buffers_row_layout(void) {
  char out[64];
  int gap = -1;
  int mode = -1;
  int name = -1;
  int path = -1;

  memset(out, 0, sizeof(out));
  CHECK_INT(host_buffers_fit_text("short", 10, out, sizeof(out)), 5,
            "Buffers fit keeps short text");
  CHECK_STR(out, "short", "Buffers fit short text unchanged");
  CHECK_INT(host_buffers_fit_text("short", 5, out, sizeof(out)), 5,
            "Buffers fit exact width");
  CHECK_INT(host_buffers_fit_text("short", 4, out, sizeof(out)), 4,
            "Buffers fit truncates with ellipsis");
  CHECK_STR(out, "sho\xe2\x80\xa6", "Buffers fit ellipsis text");
  CHECK_INT(host_buffers_fit_text("caf\xc3\xa9\xe7\xac\x94\xe8\xae\xb0.txt", 6,
                                  out, sizeof(out)),
            5, "Buffers fit UTF-8 ellipsis width");
  CHECK_STR(out, "caf\xc3\xa9\xe2\x80\xa6",
            "Buffers fit UTF-8 ellipsis text");
  CHECK_INT(host_buffers_fit_text("", 4, out, sizeof(out)), 0,
            "Buffers fit empty text");
  CHECK_STR(out, "", "Buffers fit empty text unchanged");
  CHECK_INT(host_buffers_fit_text("short", 0, out, sizeof(out)), 0,
            "Buffers fit zero columns");

  host_buffers_layout_columns(80, 8, 40, 60, &gap, &mode, &name, &path);
  CHECK_INT(gap, 2, "Buffers layout wide pane gap");
  CHECK_INT(mode, 8, "Buffers layout mode uses content width");
  CHECK_INT(name, 34, "Buffers layout long name shrinks half");
  CHECK_INT(path, 34, "Buffers layout long path gets remainder");
  CHECK_INT(mode + name + path + 2 * gap, 80,
            "Buffers layout fills pane width");

  host_buffers_layout_columns(80, 8, 40, 10, &gap, &mode, &name, &path);
  CHECK_INT(mode, 8, "Buffers layout fit mode width");
  CHECK_INT(name, 40, "Buffers layout name expands past old 22 columns");
  CHECK_INT(path, 28, "Buffers layout path takes full remainder");
  CHECK_INT(mode + name + path + 2 * gap, 80,
            "Buffers layout content-sized columns fill width");

  host_buffers_layout_columns(40, 4, 5, 3, &gap, &mode, &name, &path);
  CHECK_INT(gap, 2, "Buffers layout medium gap");
  CHECK_INT(mode, 4, "Buffers layout medium mode width");
  CHECK_INT(name, 5, "Buffers layout medium name width");
  CHECK_INT(path, 27, "Buffers layout medium path fills remainder");
  CHECK_INT(mode + name + path + 2 * gap, 40,
            "Buffers layout medium fills width");

  host_buffers_layout_columns(12, 8, 5, 10, &gap, &mode, &name, &path);
  CHECK_INT(gap, 1, "Buffers layout narrow gap");
  CHECK_INT(mode, 4, "Buffers layout narrow caps mode");
  CHECK_INT(name, 3, "Buffers layout narrow splits name");
  CHECK_INT(path, 3, "Buffers layout narrow splits path");
  CHECK_INT(mode + name + path + 2 * gap, 12,
            "Buffers layout narrow fills width");

  host_buffers_layout_columns(6, 3, 4, 4, &gap, &mode, &name, &path);
  CHECK_INT(gap, 1, "Buffers layout tiny gap");
  CHECK_INT(mode + name + path + 2 * gap, 6,
            "Buffers layout tiny fills width");

  host_buffers_layout_columns(0, 4, 4, 4, &gap, &mode, &name, &path);
  CHECK_INT(gap, 0, "Buffers layout zero width gap");
  CHECK_INT(mode, 0, "Buffers layout zero width mode");
  CHECK_INT(name, 0, "Buffers layout zero width name");
  CHECK_INT(path, 0, "Buffers layout zero width path");
}

static void test_buffers_filter_key_status(void) {
  Host h;
  ServiceViewEntry e;
  char out[128];

  memset(&h, 0, sizeof(h));
  memset(&e, 0, sizeof(e));
  e.has_builtin = 1;
  e.kind = "builtin";
  e.builtin_surface = "buffers";
  h.special.active = 1;
  h.special.kind = HOST_SPECIAL_VIEW_BUFFERS;
  h.buflist.filter_edit = 1;
  h.buflist.prompt_mode = 1;
  CHECK_INT(host_buffers_page_key(&h, "Backspace", "key"), 0,
            "filter-edit Backspace is not a page key");
  CHECK_INT(host_buffers_page_key(&h, "BS", "key"), 0,
            "filter-edit BS alias is not a page key");
  host_buffers_status_text(&h, out, sizeof(out), 0);
  CHECK_STR(out, "Switch to Buffer", "empty prompt filter status");
  host_buffers_status_text(&h, out, sizeof(out), 1);
  CHECK_STR(out, "Switch to Buffer", "empty prompt log-safe status");
  snprintf(h.buflist.filter, sizeof(h.buflist.filter), "%s", "f0");
  host_buffers_status_text(&h, out, sizeof(out), 0);
  CHECK_STR(out, "Switch to Buffer: f0", "prompt filter visible status");
  host_buffers_status_text(&h, out, sizeof(out), 1);
  CHECK_STR(out, "Switch to Buffer: <redacted>",
            "prompt filter redacted status");
  h.buflist.prompt_mode = 0;
  h.buflist.filter_edit = 1;
  host_buffers_status_text(&h, out, sizeof(out), 0);
  CHECK_STR(out, "Buffers filter: f0", "Buffers filter edit visible status");
  host_buffers_status_text(&h, out, sizeof(out), 1);
  CHECK_STR(out, "Buffers filter: <redacted>",
            "Buffers filter edit redacted status");
  h.buflist.filter_edit = 0;
  host_buffers_status_text(&h, out, sizeof(out), 0);
  CHECK_STR(out, "Buffers: f0", "committed Buffers filter visible status");
  host_buffers_status_text(&h, out, sizeof(out), 1);
  CHECK_STR(out, "Buffers: <redacted>",
            "committed Buffers filter redacted status");
  h.buflist.filter[0] = '\0';
  host_buffers_status_text(&h, out, sizeof(out), 0);
  CHECK_STR(out, "Buffers", "unfiltered Buffers status");
  CHECK_INT(host_buffers_modeline_label(&h, &e, 0, out, sizeof(out)), 1,
            "Buffers modeline helper recognizes builtin");
  CHECK_STR(out, "Buffers", "unfiltered Buffers modeline label");
  snprintf(h.buflist.filter, sizeof(h.buflist.filter), "%s", "f0");
  CHECK_INT(host_buffers_modeline_label(&h, &e, 0, out, sizeof(out)), 1,
            "filtered Buffers modeline helper");
  CHECK_STR(out, "Buffers: f0", "visible Buffers filter modeline label");
  CHECK_INT(host_buffers_modeline_label(&h, &e, 1, out, sizeof(out)), 1,
            "log-safe Buffers modeline helper");
  CHECK_STR(out, "Buffers: <redacted>",
            "redacted Buffers filter modeline label");
  CHECK_INT(host_buffers_modeline_label(&h, NULL, 0, out, sizeof(out)), 1,
            "local Buffers modeline fallback");
  CHECK_STR(out, "Buffers: f0",
            "local Buffers filter modeline label");
  snprintf(h.buflist.filter, sizeof(h.buflist.filter), "%s", "a\tb\nc");
  host_buffers_modeline_label(&h, &e, 0, out, sizeof(out));
  CHECK_STR(out, "Buffers: a b c",
            "sanitized Buffers filter modeline label");
  snprintf(h.buflist.filter, sizeof(h.buflist.filter), "%s", "caf\xc3\xa9");
  host_buffers_modeline_label(&h, &e, 0, out, sizeof(out));
  CHECK_STR(out, "Buffers: caf\xc3\xa9",
            "UTF-8 Buffers filter modeline label");
  h.buflist.filter[0] = '\0';
  h.buflist.filter_edit = 1;
  h.buflist.prompt_mode = 0;
  CHECK_INT(host_buffers_modeline_label(&h, &e, 0, out, sizeof(out)), 1,
            "empty inline Buffers filter modeline helper");
  CHECK_STR(out, "Buffers: ",
            "empty inline Buffers filter modeline label");
  CHECK_INT(host_buffers_modeline_label(&h, &e, 1, out, sizeof(out)), 1,
            "log-safe empty inline Buffers filter helper");
  CHECK_STR(out, "Buffers:",
            "log-safe empty inline Buffers filter modeline label");
  h.buflist.prompt_mode = 1;
  host_buffers_modeline_label(&h, &e, 0, out, sizeof(out));
  CHECK_STR(out, "Buffers",
            "prompt-mode empty filter leaves modeline title unchanged");
  h.buflist.prompt_mode = 0;
  h.buflist.filter_edit = 0;
  e.builtin_surface = "about";
  CHECK_INT(host_buffers_modeline_label(&h, &e, 0, out, sizeof(out)), 0,
            "non-Buffers builtin has no Buffers modeline label");
  CHECK_STR(out, "", "non-Buffers modeline label stays empty");
}

static void test_describe_key_prompt_status(void) {
  Host h;
  char out[256];

  memset(&h, 0, sizeof(h));
  h.host_prompt_active = 1;
  snprintf(h.host_prompt_kind, sizeof(h.host_prompt_kind), "%s",
           "describe-key");
  host_build_status(&h, out, sizeof(out));
  CHECK_STR(out, "Describe key: press a key sequence...",
            "describe-key prompt visible status single label");
  snprintf(h.host_prompt_text, sizeof(h.host_prompt_text), "%s", "C-x");
  h.host_prompt_cursor = strlen(h.host_prompt_text);
  host_build_status(&h, out, sizeof(out));
  CHECK_STR(out, "Describe key: press a key sequence... C-x",
            "describe-key prompt captures prefix text");
}

static void test_message_echo_clear(void) {
  Host h;
  char old[8];
  unsigned long gen = 0;
  int outer;

  memset(&h, 0, sizeof(h));
  h.host_echo_kind = HOST_ECHO_YELL;
  snprintf(h.host_echo_text, sizeof(h.host_echo_text), "%s", "Hot yell");
  h.host_echo_hot_until_ms = 1234.0;
  h.redraw_needed = 0;
  host_message_echo_clear(&h);
  CHECK_INT(h.host_echo_kind, HOST_ECHO_NONE, "echo clear resets kind");
  CHECK_STR(h.host_echo_text, "", "echo clear resets text");
  CHECK(h.host_echo_hot_until_ms == 0.0, "echo clear resets hot timeout");
  CHECK_INT(h.redraw_needed, 1, "echo clear requests redraw");
  h.host_echo_kind = HOST_ECHO_SAY;
  snprintf(h.host_echo_text, sizeof(h.host_echo_text), "%s", "Say");
  host_message_echo_clear(&h);
  CHECK_INT(h.host_echo_kind, HOST_ECHO_NONE, "say clear resets kind");
  CHECK_STR(h.host_echo_text, "", "say clear resets text");
  h.host_shrug_active = 1;
  h.redraw_needed = 0;
  host_shrug_clear(&h);
  CHECK_INT(h.host_shrug_active, 0, "shrug clear resets active");
  CHECK_INT(h.redraw_needed, 1, "shrug clear requests redraw");

  snprintf(h.host_echo_suppress_text, sizeof(h.host_echo_suppress_text),
           "%s", "Saved");
  h.host_echo_suppress_active = 1;
  h.host_input_echo_gen = 0;
  host_input_echo_generation_bump(&h);
  CHECK_INT((int)h.host_input_echo_gen, 1, "echo generation bumps");
  CHECK_INT(h.host_echo_suppress_active, 0,
            "fresh echo generation clears stale suppression");
  CHECK_STR(h.host_echo_suppress_text, "",
            "fresh echo generation clears suppression text");

  outer = host_input_echo_guard_enter(&h, old, sizeof(old), &gen);
  CHECK_INT(outer, 1, "input guard outermost enter");
  CHECK_INT(h.host_input_dispatch_depth, 1, "input guard depth increments");
  CHECK_INT((int)gen, 1, "input guard snapshots generation");
  host_input_echo_guard_leave(&h, outer, old, gen);
  CHECK_INT(h.host_input_dispatch_depth, 0, "input guard depth decrements");
}

static void test_docker_helpers(void) {
  char out[512];
  char row[512];
  HostDocker d;
  int id_w, name_w, image_w, prefix_w, icon_w;
  HostDockerRow r;
  static const char long_id[] =
      "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

  host_docker_sanitize("  evil\x1b[31mname\nTOKEN=SECRET_1   x  ",
                       out, sizeof(out));
  CHECK_STR(out, "evilname TOKEN=<redacted> x", "docker sanitize ansi/newline/token");
  host_docker_sanitize("curl https://secret.example/private --password=HUNTER "
                       "/home/matt/secret/file", out, sizeof(out));
  CHECK_STR(out, "curl [url] --password=<redacted> [path]",
            "docker sanitize url/password/path");
  host_docker_sanitize("plain name  with   spaces", out, sizeof(out));
  CHECK_STR(out, "plain name with spaces", "docker sanitize collapses whitespace");
  host_docker_sanitize("secret=abc123", out, sizeof(out));
  CHECK_STR(out, "secret=<redacted>", "docker sanitize secret marker");
  host_docker_sanitize("abcdef\xc3\xa9", out, 5);
  CHECK(strlen(out) <= 4, "docker sanitize cap bounds utf8");
  CHECK(host_text_utf8_valid(out, strlen(out)), "docker sanitize utf8 valid tail");

  host_docker_short_id("0123456789abcdef0123456789abcdef", out, sizeof(out));
  CHECK_STR(out, "0123456789ab", "docker short id 12 chars");
  host_docker_short_id("\x1b[31mabcdef0123456789", out, sizeof(out));
  CHECK_STR(out, "abcdef012345", "docker short id strips escapes");

  host_docker_format_image("sha256:abcdef0123456789abcdef0123456789",
                           out, sizeof(out));
  CHECK_STR(out, "abcdef012345", "docker image short sha256");
  host_docker_format_image("ghcr.io/example/app:1", out, sizeof(out));
  CHECK_STR(out, "ghcr.io/example/app:1", "docker image non-sha unchanged");

  memset(&d, 0, sizeof(d));
  memset(&r, 0, sizeof(r));
  snprintf(r.id, sizeof(r.id), "%s", long_id);
  strcpy(r.name, "svc-01");
  strcpy(r.image, "sha256:0101010101010101010101010101010101010101010101010101010101010101");
  strcpy(r.status, "Up 1 minutes");
  d.rows[0] = r;
  d.n_rows = 1;
  host_docker_layout_columns(&d, 80, &id_w, &name_w, &image_w, &prefix_w,
                             &icon_w);
  CHECK_INT(id_w, 12, "docker columns id width");
  CHECK_INT(name_w, 6, "docker columns name width");
  CHECK_INT(prefix_w, 22, "docker columns prefix width");
  CHECK(image_w > 0 && icon_w > 0, "docker columns positive image/icon width");
  host_docker_format_row(&r, id_w, name_w, image_w, row, sizeof(row));
  CHECK_STR(row, "0123456789ab  svc-01  010101010101  \xe2\x8f\xb9",
            "docker format row champs and stop icon");
  r.stopping = 1;
  host_docker_format_row(&r, id_w, name_w, image_w, row, sizeof(row));
  CHECK(strstr(row, "Stopping...") != NULL, "docker stopping row text");
  CHECK(strstr(row, "\xe2\x8f\xb9") == NULL, "docker stopping row no icon");
  d.n_rows = 1;
  strcpy(d.rows[0].name, "very-long-container-name-over-28-cells-xyz");
  host_docker_layout_columns(&d, 24, &id_w, &name_w, &image_w, &prefix_w,
                             &icon_w);
  CHECK(id_w >= 1 && id_w <= 12, "docker narrow id width bounded");
  CHECK(name_w >= 1 && name_w <= 28, "docker narrow name width bounded");
  CHECK(image_w >= 1 && image_w <= 128, "docker narrow image width bounded");
  CHECK(prefix_w >= 4 && icon_w > 0, "docker narrow columns positive");
}

static void test_first_line_mode_detection(void) {
  char longline[9000];
  ServiceViewEntry e;
  ServiceView v;

  /* Bred modeFromFirstLine shebang prefixes + node/gjs regex. */
  CHECK_INT(syntax_detect_first_line("#!/bin/sh\necho hi\n", strlen("#!/bin/sh\necho hi\n")),
            SYN_LANG_SHELL, "first-line #!/bin/sh shell");
  CHECK_INT(syntax_detect_first_line("#!/bin/bash\necho hi\n", strlen("#!/bin/bash\necho hi\n")),
            SYN_LANG_SHELL, "first-line #!/bin/bash shell");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env bash\necho hi\n", strlen("#!/usr/bin/env bash\necho hi\n")),
            SYN_LANG_SHELL, "first-line env bash shell");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/make\nall:\n", strlen("#!/usr/bin/make\nall:\n")),
            SYN_LANG_MAKE, "first-line make shebang");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env python\nprint(1)\n", strlen("#!/usr/bin/env python\nprint(1)\n")),
            SYN_LANG_PYTHON, "first-line env python");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env python3\nprint(1)\n", strlen("#!/usr/bin/env python3\nprint(1)\n")),
            SYN_LANG_PYTHON, "first-line env python3 prefix");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env node\nconst x=1\n", strlen("#!/usr/bin/env node\nconst x=1\n")),
            SYN_LANG_JS, "first-line env node");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/node\nconst x=1\n", strlen("#!/usr/bin/node\nconst x=1\n")),
            SYN_LANG_JS, "first-line /usr/bin/node");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env -S node\n", strlen("#!/usr/bin/env -S node\n")),
            SYN_LANG_JS, "first-line env -S node");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env gjs\n", strlen("#!/usr/bin/env gjs\n")),
            SYN_LANG_JS, "first-line env gjs");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env nodejs\n", strlen("#!/usr/bin/env nodejs\n")),
            SYN_LANG_JS, "first-line nodejs matches oracle regex");
  CHECK_INT(syntax_detect_first_line("#!/usr/bin/env sh\necho hi\n", strlen("#!/usr/bin/env sh\necho hi\n")),
            SYN_LANG_PLAIN, "first-line env sh not recognized (Bred gap)");
  CHECK_INT(syntax_detect_first_line("#!/bin/dash\necho hi\n", strlen("#!/bin/dash\necho hi\n")),
            SYN_LANG_PLAIN, "first-line /bin/dash not recognized (Bred gap)");
  CHECK_INT(syntax_detect_first_line("#!/bin/zsh\necho hi\n", strlen("#!/bin/zsh\necho hi\n")),
            SYN_LANG_PLAIN, "first-line zsh not recognized (Bred gap)");
  CHECK_INT(syntax_detect_first_line("#!/bin/sh\r\necho hi\r\n", strlen("#!/bin/sh\r\necho hi\r\n")),
            SYN_LANG_SHELL, "first-line CRLF shebang");

  /* Emacs modeline regex + host mode registry mapping. */
  CHECK_INT(syntax_detect_first_line("# -*- mode: python -*-\nprint(1)\n", strlen("# -*- mode: python -*-\nprint(1)\n")),
            SYN_LANG_PYTHON, "first-line modeline mode python");
  CHECK_INT(syntax_detect_first_line("# -*- sh -*-\necho hi\n", strlen("# -*- sh -*-\necho hi\n")),
            SYN_LANG_SHELL, "first-line modeline sh alias");
  CHECK_INT(syntax_detect_first_line("# -*- JavaScript -*-\n", strlen("# -*- JavaScript -*-\n")),
            SYN_LANG_JS, "first-line modeline case-lowered JS");
  CHECK_INT(syntax_detect_first_line("# -*- mode:makefile -*-\n", strlen("# -*- mode:makefile -*-\n")),
            SYN_LANG_MAKE, "first-line modeline no-space makefile");
  CHECK_INT(syntax_detect_first_line("# -*-mode:python-*-\n", strlen("# -*-mode:python-*-\n")),
            SYN_LANG_PYTHON, "first-line modeline compact python");
  CHECK_INT(syntax_detect_first_line("# -*- mode: Python -*-\r\n", strlen("# -*- mode: Python -*-\r\n")),
            SYN_LANG_PYTHON, "first-line modeline CRLF");
  CHECK_INT(syntax_detect_first_line("# -*- unknownmode -*-\n", strlen("# -*- unknownmode -*-\n")),
            SYN_LANG_PLAIN, "first-line modeline unknown ignored");
  CHECK_INT(syntax_detect_first_line("# -*- nope -*- -*- python -*-\n", strlen("# -*- nope -*- -*- python -*-\n")),
            SYN_LANG_PLAIN, "first-line modeline first unknown decides");
  CHECK_INT(syntax_detect_first_line("plain\n# -*- python -*-\n", strlen("plain\n# -*- python -*-\n")),
            SYN_LANG_PLAIN, "first-line detection only reads first line");

  /* BOM / leading blank / empty / plain / binary safety. */
  CHECK_INT(syntax_detect_first_line("\xef\xbb\xbf#!/bin/sh\n", strlen("\xef\xbb\xbf#!/bin/sh\n")),
            SYN_LANG_PLAIN, "first-line BOM shebang not recognized");
  CHECK_INT(syntax_detect_first_line("\n#!/bin/sh\n", strlen("\n#!/bin/sh\n")),
            SYN_LANG_PLAIN, "first-line leading blank not recognized");
  CHECK_INT(syntax_detect_first_line("", strlen("")), SYN_LANG_PLAIN,
            "first-line empty");
  CHECK_INT(syntax_detect_first_line("   \n#!/bin/sh\n", strlen("   \n#!/bin/sh\n")),
            SYN_LANG_PLAIN, "first-line whitespace");
  CHECK_INT(syntax_detect_first_line("plain text\n", strlen("plain text\n")), SYN_LANG_PLAIN,
            "first-line plain text");
  CHECK_INT(syntax_detect_first_line("#!/bin/sh\0\n", 11),
            SYN_LANG_SHELL, "first-line NUL after prefix safe");
  CHECK_INT(syntax_detect_first_line("\xff\xfe#!/bin/sh\n", strlen("\xff\xfe#!/bin/sh\n")),
            SYN_LANG_PLAIN, "first-line invalid UTF-8 prefix safe");

  /* Bounded first line: >4KiB does not crash, marker past cap ignored. */
  memset(longline, 'a', sizeof(longline));
  memcpy(longline, "#!/bin/sh", 9);
  CHECK_INT(syntax_detect_first_line(longline, sizeof(longline)),
            SYN_LANG_SHELL, "first-line long shebang bounded");
  memset(longline, '#', sizeof(longline));
  memcpy(longline + sizeof(longline) - 19, " -*- python -*-\n", 16);
  CHECK_INT(syntax_detect_first_line(longline, sizeof(longline)),
            SYN_LANG_PLAIN, "first-line modeline past cap ignored");
  memset(longline, 'a', sizeof(longline));
  longline[4095] = (char)0xc3;
  longline[4096] = (char)0xa9;
  CHECK_INT(syntax_detect_first_line(longline, sizeof(longline)),
            SYN_LANG_PLAIN, "first-line truncation mid UTF-8 safe");

  /* Filename/extension wins; content detection is fallback-only. */
  CHECK_INT(syntax_detect_effective("a.sh", NULL, "#!/usr/bin/env python\n", 22),
            SYN_LANG_SHELL, "effective .sh wins over python shebang");
  CHECK_INT(syntax_detect_effective("a.py", NULL, "#!/bin/sh\n", 10),
            SYN_LANG_PYTHON, "effective .py wins over sh shebang");
  CHECK_INT(syntax_detect_effective("a.js", NULL, "#!/bin/sh\n", 10),
            SYN_LANG_JS, "effective .js wins over sh shebang");
  CHECK_INT(syntax_detect_effective("Makefile", NULL, "#!/bin/sh\n", 10),
            SYN_LANG_MAKE, "effective Makefile wins");
  CHECK_INT(syntax_detect_effective("a.md", NULL, "# -*- python -*-\n", 18),
            SYN_LANG_MARKDOWN, "effective .md wins over modeline");
  CHECK_INT(syntax_detect_effective("script", NULL, "#!/bin/sh\n", 10),
            SYN_LANG_SHELL, "effective no-extension script fallback");
  CHECK_INT(syntax_detect_effective("notes.txt", NULL,
                                   "#!/usr/bin/env bash\n", 20),
            SYN_LANG_SHELL, "effective .txt fallback shell");
  CHECK_INT(syntax_detect_effective("notes.txt", NULL, "plain\n", 6),
            SYN_LANG_PLAIN, "effective .txt plain stays text");

  /* Entry/view metadata projections (legacy text/lines + windowed first_line). */
  memset(&e, 0, sizeof(e));
  e.buffer_name = (char *)"notes.txt";
  e.title = (char *)"notes.txt";
  e.has_buffer_text = 1;
  e.text = (char *)"#!/usr/bin/env python\n";
  CHECK_INT(host_entry_syntax_language(&e), SYN_LANG_PYTHON,
            "entry legacy buffer text fallback");
  memset(&e, 0, sizeof(e));
  e.buffer_name = (char *)"notes.txt";
  e.has_window = 1;
  e.window_start_line = 5;
  e.first_line = (char *)"#!/usr/bin/env bash";
  e.lines = (char *[]){ (char *)"not the first line" };
  e.n_lines = 1;
  CHECK_INT(host_entry_syntax_language(&e), SYN_LANG_SHELL,
            "entry windowed first_line metadata wins over window lines");
  memset(&e, 0, sizeof(e));
  e.buffer_name = (char *)"notes.txt";
  e.has_window = 1;
  e.lines = (char *[]){ (char *)"#!/bin/sh" };
  e.n_lines = 1;
  CHECK_INT(host_entry_syntax_language(&e), SYN_LANG_PLAIN,
            "entry windowed window lines never treated as document first line");
  memset(&e, 0, sizeof(e));
  e.buffer_name = (char *)"notes.txt";
  e.lines = (char *[]){ (char *)"# -*- sh -*-" };
  e.n_lines = 1;
  CHECK_INT(host_entry_syntax_language(&e), SYN_LANG_SHELL,
            "entry legacy lines[0] fallback");
  memset(&v, 0, sizeof(v));
  v.buffer_name = (char *)"notes.txt";
  v.first_line = (char *)"#!/usr/bin/make";
  CHECK_INT(host_view_buffer_syntax_language(&v), SYN_LANG_MAKE,
            "view windowed first_line metadata");
  v.first_line = NULL;
  v.has_buffer_text = 1;
  v.buffer_text = (char *)"#!/usr/bin/env bash\n";
  CHECK_INT(host_view_buffer_syntax_language(&v), SYN_LANG_SHELL,
            "view legacy buffer_text fallback");
  v.buffer_name = (char *)"notes.sh";
  CHECK_INT(host_view_buffer_syntax_language(&v), SYN_LANG_SHELL,
            "view filename precedence");
  v.buffer_name = (char *)"notes.sh";
  v.buffer_text = (char *)"#!/usr/bin/env python\n";
  CHECK_INT(host_view_buffer_syntax_language(&v), SYN_LANG_SHELL,
            "view .sh filename wins over content");
}

static void test_outline_helpers(void) {
  Host h;
  HostModeInfo mi;
  ServiceViewEntry e;
  ServiceView v;
  HostColor c;

  /* Bred ext/outline decorators: exact star-level -> palette class mapping
   * (6+ orange, 4 yellow, 3 green, 2 cyan, 1 violet; no 5-star decorator). */
  CHECK_INT(host_outline_heading_class("* A", 3), SYN_NUMBER, "outline * -> syntax3");
  CHECK_INT(host_outline_heading_class("** A", 4), SYN_KEYWORD, "outline ** -> syntax1");
  CHECK_INT(host_outline_heading_class("*** A", 5), SYN_STRING, "outline *** -> syntax0");
  CHECK_INT(host_outline_heading_class("**** A", 6), SYN_CONSTANT, "outline **** -> syntax4");
  CHECK_INT(host_outline_heading_class("***** A", 7), -1,
            "outline ***** has no Bred decorator");
  CHECK_INT(host_outline_heading_class("****** A", 8), SYN_FUNCTION,
            "outline ****** -> syntax5");
  CHECK_INT(host_outline_heading_class("******", 6), SYN_FUNCTION,
            "outline bare 6-star run still decorated");
  CHECK_INT(host_outline_heading_class("*******", 7), SYN_FUNCTION,
            "outline 7+ stars decorated");
  CHECK_INT(host_outline_heading_class("*\tA", 3), SYN_NUMBER, "outline tab whitespace");
  CHECK_INT(host_outline_heading_class("*\xc2\xa0" "A", 4), SYN_NUMBER,
            "outline NBSP JS whitespace");
  CHECK_INT(host_outline_heading_class("*A", 2), -1, "outline no whitespace no decor");
  CHECK_INT(host_outline_heading_class(" * A", 4), -1, "outline leading space no decor");
  CHECK_INT(host_outline_heading_class("", 0), -1, "outline empty line no decor");
  memset(&h, 0, sizeof(h));
  CHECK_INT(host_outline_line_color(&h, "* A", 3, &c), 1,
            "outline line color matched");
  CHECK_INT(c.r, 0x6c, "outline level1 violet r");
  CHECK_INT(c.g, 0x71, "outline level1 violet g");
  CHECK_INT(c.b, 0xc4, "outline level1 violet b");
  CHECK_INT(host_outline_line_color(&h, "***** A", 7, &c), 0,
            "outline 5-star keeps default text color");
  CHECK_INT(host_outline_line_color(&h, "****** A", 8, &c), 1,
            "outline 6-star orange matched");
  CHECK_INT(c.r, 0xcb, "outline level6+ orange r");
  CHECK_INT(c.g, 0x4b, "outline level6+ orange g");
  CHECK_INT(c.b, 0x16, "outline level6+ orange b");

  /* Mode detection: .outline extension is a native mapping; Emacs modeline
   * -*- outline -*- matches Bred's modeFromFirstLine registry path. */
  CHECK_INT(syntax_detect_language("notes.outline", NULL), SYN_LANG_OUTLINE,
            "outline extension detects Outline");
  CHECK_INT(syntax_detect_language("NOTES.OUTLINE", NULL), SYN_LANG_OUTLINE,
            "outline extension case-insensitive");
  CHECK_INT(syntax_detect_first_line("# -*- outline -*-\n",
                                     strlen("# -*- outline -*-\n")),
            SYN_LANG_OUTLINE, "outline modeline");
  CHECK_INT(syntax_detect_first_line("# -*- mode: outline -*-\n",
                                     strlen("# -*- mode: outline -*-\n")),
            SYN_LANG_OUTLINE, "outline modeline mode prefix");
  CHECK_INT(syntax_detect_effective("notes.txt", NULL,
                                    "# -*- outline -*-\n", 19),
            SYN_LANG_OUTLINE, "effective .txt outline modeline");
  CHECK_INT(syntax_detect_effective("notes.md", NULL,
                                    "# -*- outline -*-\n", 19),
            SYN_LANG_MARKDOWN, "effective filename wins over outline modeline");

  memset(&mi, 0, sizeof(mi));
  host_mode_from_syntax(SYN_LANG_OUTLINE, "editable", 1, &mi);
  CHECK_STR(mi.mode_key, "outline", "outline mode key");
  CHECK_STR(mi.mode_name, "Outline", "outline mode name");
  CHECK_STR(mi.lang, "outline", "outline mode backend lang");
  CHECK_STR(mi.icon_name, "letter-o", "outline Bred letter icon");
  CHECK_STR(mi.badge, "O", "outline badge");
  CHECK_INT(mi.icon_kind, HOST_MODE_ICON_BADGE, "outline badge icon kind");
  CHECK_INT(mi.modified, 1, "outline mode modified flag");

  /* `outline mode` window-only per-buffer override toggles effective language
   * for editable service entries and view buffers; it never mutates base
   * detection. */
  memset(&e, 0, sizeof(e));
  e.id = (char *)"view-1";
  e.kind = (char *)"editable";
  e.buffer_name = (char *)"notes.txt";
  e.title = (char *)"notes.txt";
  CHECK_INT(host_entry_syntax_language(&e), SYN_LANG_PLAIN,
            "outline override base plain");
  h.outline_override_count = 1;
  snprintf(h.outline_overrides[0].key, sizeof(h.outline_overrides[0].key),
           "%s", "svc:view-1");
  h.outline_overrides[0].enabled = 1;
  CHECK_INT(host_entry_effective_language(&h, &e), SYN_LANG_OUTLINE,
            "outline override forces Outline on editable entry");
  memset(&v, 0, sizeof(v));
  v.buffer_name = (char *)"notes.txt";
  h.outline_override_count = 1;
  snprintf(h.outline_overrides[0].key, sizeof(h.outline_overrides[0].key),
           "%s", "svc:notes.txt");
  h.outline_overrides[0].enabled = 1;
  CHECK_INT(host_view_buffer_effective_language(&h, &v), SYN_LANG_OUTLINE,
            "outline override forces Outline on window buffer");
  memset(&e, 0, sizeof(e));
  e.id = (char *)"view-2";
  e.kind = (char *)"editable";
  e.buffer_name = (char *)"notes.outline";
  e.title = (char *)"notes.outline";
  h.outline_override_count = 1;
  snprintf(h.outline_overrides[0].key, sizeof(h.outline_overrides[0].key),
           "%s", "svc:view-2");
  h.outline_overrides[0].enabled = 0;
  CHECK_INT(host_entry_effective_language(&h, &e), SYN_LANG_PLAIN,
            "outline override can disable detected Outline per buffer");
  CHECK_INT(host_outline_override_get(&h, "svc:missing"), -1,
            "outline override absent returns -1");
}

static void test_scrollbar_geometry(void) {
  HostScrollbarGeom g;
  int ok;

  memset(&g, 0, sizeof(g));
  ok = host_sb_v_geom(1, 0, 0, 800, 400, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "vertical scrollbar present");
  CHECK_INT(g.x1 - g.x0, 18, "vertical gutter 18 logical px");
  CHECK_INT(g.btn, 18, "vertical button 18 logical px");
  CHECK_INT(g.track_y0, 36, "vertical track starts after two buttons");
  CHECK_INT(g.track_y1, 364, "vertical track ends before two buttons");
  CHECK_INT(g.track_len, 328, "vertical track length");
  ok = host_sb_v_geom(1, 0, 0, 800, 400, 100000, 1, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "vertical min-thumb geometry");
  CHECK_INT(g.thumb_len, 22, "vertical thumb min length 22");
  ok = host_sb_v_geom(2, 0, 0, 800, 400, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "scale2 vertical scrollbar present");
  CHECK_INT(g.x1 - g.x0, 36, "scale2 vertical gutter 36 px");
  CHECK_INT(g.btn, 36, "scale2 vertical button 36 px");
  CHECK_INT(g.track_y0, 72, "scale2 vertical track start");
  ok = host_sb_v_geom(2, 0, 0, 800, 400, 100000, 1, 0, 0, 0, &g);
  CHECK_INT(g.thumb_len, 44, "scale2 vertical thumb min length 44");
  ok = host_sb_v_geom(1, 0, 0, 35, 400, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 0, "vertical bar hidden narrower than two gutters");
  ok = host_sb_v_geom(1, 0, 0, 800, 52, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 0, "vertical bar hidden below four 13px arrow stacks");
  ok = host_sb_v_geom(1, 0, 0, 800, 53, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "vertical bar fits minimal 13px buttons at 53px");
  CHECK_INT(g.btn, 13, "minimal pane scrollbar uses 13px buttons");
  ok = host_sb_v_geom(1, 0, 0, 800, 62, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "tiny 62px pane keeps scrollbar");
  CHECK_INT(g.btn, 15, "tiny pane scrollbar clamps button height to 15px");
  ok = host_sb_v_geom(1, 0, 0, 800, 73, 100, 20, 0, 0, 0, &g);
  CHECK_INT(ok, 1, "vertical bar fits four 18px buttons at 73px");
  CHECK_INT(g.btn, 18, "normal pane scrollbar keeps 18px buttons");

  memset(&g, 0, sizeof(g));
  ok = host_sb_h_geom(1, 0, 0, 800, 400, 100000, 1, 0, &g);
  CHECK_INT(ok, 1, "horizontal scrollbar present");
  CHECK_INT(g.y1 - g.y0, 18, "horizontal bar 18 logical px");
  CHECK_INT(g.btn, 18, "horizontal button 18 logical px");
  CHECK_INT(g.track_x0, 36, "horizontal track start");
  CHECK_INT(g.track_x1, 764, "horizontal track end");
  CHECK_INT(g.thumb_len, 22, "horizontal thumb min length 22");
  ok = host_sb_h_geom(2, 0, 0, 800, 400, 100000, 1, 0, &g);
  CHECK_INT(ok, 1, "scale2 horizontal scrollbar present");
  CHECK_INT(g.y1 - g.y0, 36, "scale2 horizontal bar 36 px");
  CHECK_INT(g.thumb_len, 44, "scale2 horizontal thumb min length 44");
}

static void test_scrollbar_icon_ink(void) {
  static unsigned char pixels[128 * 320 * 4];
  static const int scales[2] = { 1, 2 };
  Host h;
  HostScrollbarGeom g;
  ShmBuffer b;
  int si;

  for (si = 0; si < 2; si++) {
    int s = scales[si];
    const HostPalette *pal;
    int cx;
    int minx, maxx, miny, maxy;
    int y0, y1;
    int ah = SCROLLBAR_ARROW_HALF_LOGICAL * s;
    int dh = SCROLLBAR_ARROW_DOUBLE_LOGICAL * s;
    int sh = SCROLLBAR_ARROW_SINGLE_LOGICAL * s;
    int gap = SCROLLBAR_ARROW_GAP_LOGICAL * s;
    int doff;
    int soff;
    int bot_hi;

    memset(&h, 0, sizeof(h));
    memset(&g, 0, sizeof(g));
    memset(&b, 0, sizeof(b));
    memset(pixels, 0, sizeof(pixels));
    h.palette_id = 0;
    h.scale = s;
    b.data = pixels;
    b.w = 64 * s;
    b.h = 160 * s;
    b.stride = b.w * 4;
    g.present = 1;
    g.x0 = b.w - 18 * s;
    g.x1 = b.w;
    g.y0 = 0;
    g.y1 = b.h;
    g.btn = 18 * s;
    g.track_x0 = g.x0;
    g.track_x1 = g.x1;
    g.track_y0 = 36 * s;
    g.track_y1 = g.y1 - 36 * s;
    g.track_len = g.track_y1 - g.track_y0;
    g.thumb_pos = g.track_y0;
    g.thumb_len = 22 * s;
    g.total = 100;
    g.visible = 20;
    g.max_scroll = 80;
    host_draw_scrollbar(&h, &b, &g, HOST_SB_TARGET_SERVICE_LOCAL, "");
    pal = host_palette(&h);
    cx = (g.x0 + g.x1) / 2;
    doff = (g.btn - (2 * dh + gap)) / 2;
    soff = (g.btn - sh) / 2;
    bot_hi = g.btn - doff - 2 * dh - gap;

    /* Single up icon in the second button: 13px wide, 8px tall at scale 1. */
    minx = b.w;
    maxx = -1;
    miny = b.h;
    maxy = -1;
    for (y0 = g.btn; y0 < 2 * g.btn; y0++) {
      for (int x = g.x0; x < g.x1; x++) {
        if (!px_is_color(&b, x, y0, pal->text_dim))
          continue;
        if (x < minx) minx = x;
        if (x > maxx) maxx = x;
        if (y0 < miny) miny = y0;
        if (y0 > maxy) maxy = y0;
      }
    }
    CHECK_INT(minx, cx - ah, "single-up icon left edge");
    CHECK_INT(maxx, cx + ah, "single-up icon right edge");
    CHECK_INT(maxx - minx + 1, 2 * ah + 1, "single-up icon half-width 6");
    CHECK_INT(miny, g.btn + soff, "single-up icon top offset");
    CHECK_INT(maxy - miny + 1, sh, "single-up icon height 8");
    /* Top double-up: two 6px triangles with a 1px gap. */
    miny = b.h;
    maxy = -1;
    maxx = -1;
    for (y0 = 0; y0 < g.btn; y0++) {
      for (int x = g.x0; x < g.x1; x++) {
        if (!px_is_color(&b, x, y0, pal->text_dim))
          continue;
        if (x > maxx) maxx = x;
        if (y0 < miny) miny = y0;
        if (y0 > maxy) maxy = y0;
      }
    }
    CHECK_INT(maxx - cx + 1, ah + 1, "double-up icon half-width 6");
    CHECK_INT(miny, doff, "double-up icon top offset");
    CHECK_INT(maxy - miny + 1, 2 * dh + gap, "double-up two 6px triangles");
    /* Bottom double-down mirrors the top double-up. */
    miny = b.h;
    maxy = -1;
    maxx = -1;
    y1 = g.y1 - g.btn;
    for (y0 = y1; y0 < g.y1; y0++) {
      for (int x = g.x0; x < g.x1; x++) {
        if (!px_is_color(&b, x, y0, pal->text_dim))
          continue;
        if (x > maxx) maxx = x;
        if (y0 < miny) miny = y0;
        if (y0 > maxy) maxy = y0;
      }
    }
    CHECK_INT(maxx - cx + 1, ah + 1, "double-down icon half-width 6");
    CHECK_INT(miny, y1 + bot_hi, "double-down icon top offset");
    CHECK_INT(maxy - miny + 1, 2 * dh + gap, "double-down two 6px triangles");
  }
}

static void test_ruler_geometry(void) {
  HostRulerOptions opt = { 1, 100 };
  HostRulerGeom g;

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 1, "ruler default col100 visible");
  CHECK_INT(g.x, 820, "ruler x = text_x0 + col * cell_w");
  CHECK_INT(g.cell, 100, "ruler cell col100");
  CHECK_INT(g.width, 1, "ruler width 1 logical px");
  CHECK_INT(g.y0, 10, "ruler top clipped to body");
  CHECK_INT(g.y1, 210, "ruler bottom clipped to body");

  opt.enabled = 0;
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 0, "ruler disabled hidden");
  CHECK_INT(g.visible, 0, "ruler disabled geom cleared");
  opt.enabled = 1;

  opt.col = 0;
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 0, "ruler col0 hidden");
  opt.col = -5;
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 0, "ruler negative col hidden");
  opt.col = 100;

  CHECK_INT(host_ruler_geometry(&opt, 0, 100, 20, 1040, 8.0, 1, 10, 210,
                                &g), 0, "ruler at pane width edge hidden");
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 820, 8.0, 1, 10, 210,
                                &g), 0, "ruler at text x1 hidden");

  CHECK_INT(host_ruler_geometry(&opt, 20, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 1, "ruler scrolled visible");
  CHECK_INT(g.cell, 80, "ruler cell shifts by scroll_x");
  CHECK_INT(g.x, 660, "ruler x shifts by scroll_x cells");
  CHECK_INT(host_ruler_geometry(&opt, 100, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 1, "ruler col == scroll_x at left edge");
  CHECK_INT(g.cell, 0, "ruler col == scroll_x cell 0");
  CHECK_INT(g.x, 20, "ruler col == scroll_x x at text origin");
  CHECK_INT(host_ruler_geometry(&opt, 120, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 0, "ruler scrolled past col hidden");

  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 2, 10, 210,
                                &g), 1, "ruler scale2 visible");
  CHECK_INT(g.width, 2, "ruler scale2 width 2 px");
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 821, 8.0, 2, 10, 210,
                                &g), 1, "ruler scale2 clipped at text x1");
  CHECK_INT(g.width, 1, "ruler scale2 partial width clipped");
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 210, 210,
                                &g), 0, "ruler empty height hidden");
  opt.col = 1;
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.5, 1, 10, 210,
                                &g), 1, "ruler fractional cell_w visible");
  CHECK_INT(g.x, 29, "ruler x rounds cell_w like cursor");
  opt.col = 100;
  opt.enabled = 0;
  host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210, &g);
  opt.enabled = 1;
  CHECK_INT(host_ruler_geometry(&opt, 0, 120, 20, 1040, 8.0, 1, 10, 210,
                                &g), 1, "ruler geometry re-enabled");
}

static void test_column_indicator_geometry(void) {
  HostColumnIndicatorGeom g;
  HostColumnIndicatorGeom h2;
  uint64_t seed = 1469598103934665603ULL;
  uint64_t h1;
  uint64_t hv;

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, 1,
                                       &g), 1, "indicator C1 visible");
  CHECK_INT(g.visible, 1, "indicator visible flag");
  CHECK_INT(g.col, 1, "indicator 1-based col");
  CHECK_STR(g.text, "C1", "indicator C1 text");
  CHECK_INT(g.text_cols, 2, "indicator C1 cols");
  CHECK_INT(g.border, 1, "indicator scale1 border");
  CHECK_INT(g.text_w, 20, "indicator C1 text width");
  CHECK_INT(g.box_x1, 500, "indicator right aligned to clip");
  CHECK_INT(g.box_x0, 476, "indicator C1 box x = x1 - 24");
  CHECK_INT(g.box_y0, 50, "indicator box top = clip top");
  CHECK_INT(g.box_y1, 69, "indicator box height = line_h");
  CHECK_INT(g.text_x, 478, "indicator text x padded 2");
  CHECK_INT(g.text_y, 50, "indicator text y = box y");
  CHECK_INT(g.text_h, 19, "indicator text h = line_h");
  CHECK_INT(g.content_x0, 100, "indicator content clip x0");
  CHECK_INT(g.content_x1, 500, "indicator content clip x1");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, 42,
                                       &g), 1, "indicator C42 visible");
  CHECK_STR(g.text, "C42", "indicator C42 text");
  CHECK_INT(g.text_cols, 3, "indicator C42 cols");
  CHECK_INT(g.box_x0, 466, "indicator C42 wider box");
  CHECK_INT(g.text_x, 468, "indicator C42 text x");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, 0,
                                       &g), 1, "indicator C0 visible");
  CHECK_INT(g.col, 0, "indicator 0-based col");
  CHECK_STR(g.text, "C0", "indicator C0 text");
  CHECK_INT(g.text_cols, 2, "indicator C0 cols");
  CHECK_INT(g.box_x0, 476, "indicator C0 box x = x1 - 24");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, -3,
                                       &g), 1, "indicator negative col clamps");
  CHECK_INT(g.col, 0, "indicator negative col clamps to 0");
  CHECK_STR(g.text, "C0", "indicator clamped text C0");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 250, 20.0, 38, 2, 10,
                                       &g), 1, "indicator scale2 visible");
  CHECK_INT(g.border, 2, "indicator scale2 border 2");
  CHECK_STR(g.text, "C10", "indicator scale2 C10 text");
  CHECK_INT(g.text_cols, 3, "indicator scale2 text cols");
  CHECK_INT(g.text_w, 60, "indicator scale2 text width");
  CHECK_INT(g.box_x0, 500 - (60 + 8), "indicator scale2 padded box x");
  CHECK_INT(g.box_y1, 88, "indicator scale2 box height 38");
  CHECK_INT(g.text_x, 436, "indicator scale2 text x pad4");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 120, 200, 10.0, 19, 1, 1,
                                       &g), 0, "indicator narrow clip hidden");
  CHECK_INT(g.visible, 0, "indicator narrow visible=0");
  CHECK_INT(g.col, 1, "indicator narrow still measures col");
  CHECK_STR(g.text, "C1", "indicator narrow still measures text");
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 60, 10.0, 19, 1, 1,
                                       &g), 0, "indicator short clip hidden");
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 0.0, 19, 1, 1,
                                       &g), 0, "indicator zero cell hidden");
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 0, 1, 1,
                                       &g), 0, "indicator zero line_h hidden");
  CHECK_INT(host_column_indicator_geom(500, 50, 100, 200, 10.0, 19, 1, 1,
                                       &g), 0, "indicator inverted clip hidden");

  memset(&g, 0, sizeof(g));
  CHECK_INT(host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, 1,
                                       &g), 1, "indicator hash baseline geom");
  memcpy(&h2, &g, sizeof(h2));
  h1 = host_column_indicator_scene_hash(seed, &g);
  hv = host_column_indicator_scene_hash(seed, &h2);
  CHECK(h1 == hv, "indicator scene hash deterministic");
  memset(&h2, 0, sizeof(h2));
  host_column_indicator_geom(100, 50, 500, 200, 10.0, 19, 1, 2, &h2);
  CHECK(h1 != host_column_indicator_scene_hash(seed, &h2),
        "indicator scene hash changes with col/text");
  memset(&h2, 0, sizeof(h2));
  CHECK(h1 != host_column_indicator_scene_hash(seed, &h2),
        "indicator scene hash changes visible vs hidden");
  h2.visible = 1;
  CHECK(host_column_indicator_scene_hash(seed, &h2) !=
        host_column_indicator_scene_hash(seed, &g),
        "indicator scene hash includes geometry");
  memset(&h2, 0, sizeof(h2));
  CHECK(host_column_indicator_scene_hash(seed, &h2) ==
        host_column_indicator_scene_hash(seed, NULL),
        "indicator hidden/null hash stable");
}

static void test_utility_ascii_helpers(void) {
  char out[512];
  char row[512];
  char file[128];
  char sym[128];
  int line = 99;
  const HostCommand *cmd;

  host_ascii_char_acro(0, out, sizeof(out));
  CHECK_STR(out, "NUL", "ascii acro NUL");
  host_ascii_char_acro(31, out, sizeof(out));
  CHECK_STR(out, "US", "ascii acro US");
  host_ascii_char_acro(32, out, sizeof(out));
  CHECK_STR(out, " ", "ascii acro space printable");
  host_ascii_char_acro(65, out, sizeof(out));
  CHECK_STR(out, "A", "ascii acro printable A");
  host_ascii_char_acro(127, out, sizeof(out));
  CHECK_STR(out, "DEL", "ascii acro DEL");
  host_ascii_char_ctrl(0, out, sizeof(out));
  CHECK_STR(out, "C-@", "ascii ctrl C-@");
  host_ascii_char_ctrl(1, out, sizeof(out));
  CHECK_STR(out, "C-a", "ascii ctrl C-a");
  host_ascii_char_ctrl(27, out, sizeof(out));
  CHECK_STR(out, "C-[", "ascii ctrl C-[");
  host_ascii_char_ctrl(31, out, sizeof(out));
  CHECK_STR(out, "C-_", "ascii ctrl C-_");
  host_ascii_char_ctrl(65, out, sizeof(out));
  CHECK_STR(out, "", "ascii ctrl printable empty");
  host_ascii_char_spec(0, out, sizeof(out));
  CHECK_STR(out, "\\0", "ascii spec NUL");
  host_ascii_char_spec(7, out, sizeof(out));
  CHECK_STR(out, "\\a", "ascii spec BEL");
  host_ascii_char_spec(9, out, sizeof(out));
  CHECK_STR(out, "\\t", "ascii spec HT");
  host_ascii_char_spec(10, out, sizeof(out));
  CHECK_STR(out, "\\n", "ascii spec LF");
  host_ascii_char_spec(13, out, sizeof(out));
  CHECK_STR(out, "\\r", "ascii spec CR");
  host_ascii_char_spec(27, out, sizeof(out));
  CHECK_STR(out, "\\e", "ascii spec ESC");
  host_ascii_char_spec(1, out, sizeof(out));
  CHECK_STR(out, "", "ascii spec SOH empty");
  host_ascii_char_long(0, out, sizeof(out));
  CHECK_STR(out, "Null", "ascii long Null");
  host_ascii_char_long(23, out, sizeof(out));
  CHECK_STR(out, "End of Transmission Block", "ascii long ETB");
  host_ascii_char_long(31, out, sizeof(out));
  CHECK_STR(out, "Unit Separator", "ascii long US");
  host_ascii_binary(0, out, sizeof(out));
  CHECK_STR(out, "0", "ascii binary 0");
  host_ascii_binary(8, out, sizeof(out));
  CHECK_STR(out, "1000", "ascii binary 8");
  host_ascii_binary(127, out, sizeof(out));
  CHECK_STR(out, "1111111", "ascii binary 127");
  CHECK_INT(host_ascii_groups_per_row(0, 78), 4, "ascii default 800 cols groups");
  CHECK_INT(host_ascii_groups_per_row(0, 40), 2, "ascii default narrow groups");
  CHECK_INT(host_ascii_groups_per_row(0, 20), 1, "ascii default tiny groups");
  CHECK_INT(host_ascii_groups_per_row(1, 78), 1, "ascii verbose 800 cols groups");
  CHECK_INT(host_ascii_groups_per_row(1, 240), 4, "ascii verbose wide groups");
  host_ascii_header_text(0, 4, 0, out, sizeof(out));
  CHECK(strstr(out, "D  H   O C") != NULL, "ascii default header");
  CHECK(strstr(out, "B") == NULL && strstr(out, "ctrl") == NULL,
        "ascii default header hides verbose columns");
  host_ascii_row_text(0, 0, 4, 0, row, sizeof(row));
  CHECK(strstr(row, "  0  0   0 NUL") != NULL, "ascii default row 0 group");
  host_ascii_row_text(0, 31, 4, 0, row, sizeof(row));
  CHECK(strstr(row, " 31 1f  37 US") != NULL, "ascii default row 31 group");
  CHECK(strstr(row, "127 7f 177 DEL") != NULL, "ascii default row 127");
  host_ascii_row_text(1, 1, 1, 0, row, sizeof(row));
  CHECK(strstr(row, "  1  1       1   1 SOH C-a") != NULL,
        "ascii verbose row B/ctrl");
  CHECK(strstr(row, "Start of Heading") != NULL, "ascii verbose long name");
  host_ascii_row_text(1, 7, 1, 0, row, sizeof(row));
  CHECK(strstr(row, "\\a") != NULL && strstr(row, "Bell") != NULL,
        "ascii verbose spec/long BEL");
  host_ascii_row_text(1, 27, 1, 0, row, sizeof(row));
  CHECK(strstr(row, "\\e") != NULL && strstr(row, "Escape") != NULL,
        "ascii verbose spec/long ESC");

  cmd = host_command_at(NULL, 0);
  host_command_source_info(NULL, cmd, file, sizeof(file), &line, sym,
                           sizeof(sym));
  CHECK_STR(file, "host-wayland/host_commands.c",
            "command source file builtin");
  CHECK_STR(sym, "host_commands[]", "command source symbol builtin");
  CHECK_INT(line, 0, "command source line intentionally unavailable");
  host_command_source_info(NULL, NULL, file, sizeof(file), &line, sym,
                           sizeof(sym));
  CHECK_STR(file, "", "command source NULL file empty");
  CHECK_STR(sym, "", "command source NULL symbol empty");
  CHECK_INT(line, 0, "command source NULL line 0");
}

static void test_cuts_helpers(void) {
  char out[64];
  int trunc = -1;
  char big[700];
  SliceCore *core;
  SliceResult res;
  size_t len = 0;
  const char *entry;

  host_cuts_format_display("a\nb\tc\r", 6, 0, out, sizeof(out), &trunc);
  CHECK_STR(out, "a\\nb\\tc\\r", "cuts display escapes newline/tab/cr");
  CHECK_INT(trunc, 0, "cuts display short not truncated");
  host_cuts_format_display("a\x01" "b", 3, 0, out, sizeof(out), &trunc);
  CHECK_STR(out, "a\\x01b", "cuts display escapes control bytes");
  host_cuts_format_display("ok", 2, 1, out, sizeof(out), &trunc);
  CHECK(strncmp(out, "ok", 2) == 0 && strstr(out, "\xe2\x80\xa6") != NULL,
        "cuts display marks source truncation with ellipsis");
  CHECK_INT(trunc, 1, "cuts display source trunc flag");
  memset(big, 'x', sizeof(big));
  big[sizeof(big) - 1] = '\0';
  host_cuts_format_display(big, sizeof(big) - 1, 0, out, 16, &trunc);
  CHECK_INT(trunc, 1, "cuts display cap trunc flag");
  CHECK(strlen(out) < 16 && strstr(out, "\xe2\x80\xa6") != NULL,
        "cuts display cap bounded with ellipsis");
  host_cuts_format_display("a\xffb", 3, 0, out, sizeof(out), &trunc);
  CHECK(strchr(out, '?') != NULL, "cuts display invalid utf8 replaced");

  /* Multi-line bounded formatter: preserve newlines/tabs/empty lines, escape
   * controls, and mark line-count/line-length/source truncation clearly. */
  {
    char lines[HOST_CUTS_MAX_LINES][HOST_CUTS_LINE_CAP];
    char many[512];
    char *mp = many;
    int n;
    int i;

    memset(lines, 0, sizeof(lines));
    n = host_cuts_format_lines("alpha\n\nbeta\tx", 13, 0, lines,
                               HOST_CUTS_MAX_LINES, &trunc);
    CHECK_INT(n, 3, "cuts lines preserves multiline count");
    CHECK_STR(lines[0], "alpha", "cuts lines first line");
    CHECK_STR(lines[1], "", "cuts lines preserves empty line");
    CHECK_STR(lines[2], "beta    x", "cuts lines expands tabs to stop");
    CHECK_INT(trunc, 0, "cuts lines multiline not truncated");

    n = host_cuts_format_lines("a\r\nb\n", 5, 0, lines,
                               HOST_CUTS_MAX_LINES, &trunc);
    CHECK_INT(n, 3, "cuts lines CRLF and trailing empty line");
    CHECK_STR(lines[0], "a", "cuts lines CRLF first");
    CHECK_STR(lines[1], "b", "cuts lines CRLF second");
    CHECK_STR(lines[2], "", "cuts lines trailing empty preserved");
    CHECK_INT(trunc, 0, "cuts lines CRLF not truncated");

    n = host_cuts_format_lines("a\x01" "b\xff", 4, 0, lines,
                               HOST_CUTS_MAX_LINES, &trunc);
    CHECK_INT(n, 1, "cuts lines control single line");
    CHECK_STR(lines[0], "a\\x01b?", "cuts lines escapes control/invalid");

    {
      char bigline[512];

      memset(bigline, 'x', sizeof(bigline));
      bigline[400] = '\0';
      n = host_cuts_format_lines(bigline, 400, 0, lines, HOST_CUTS_MAX_LINES,
                                 &trunc);
      CHECK_INT(n, 1, "cuts lines long line stays one bounded line");
      CHECK(strlen(lines[0]) < HOST_CUTS_LINE_CAP,
            "cuts lines caps long line bytes");
      CHECK(strstr(lines[0], "\xe2\x80\xa6") != NULL,
            "cuts lines long line has ellipsis marker");
      CHECK_INT(trunc, 1, "cuts lines long line trunc flag");
    }

    for (i = 0; i < 20; i++)
      mp += snprintf(mp, (size_t)(many + sizeof(many) - mp), "l%d\n", i);
    n = host_cuts_format_lines(many, (size_t)(mp - many), 0, lines,
                               HOST_CUTS_MAX_LINES, &trunc);
    CHECK_INT(n, HOST_CUTS_MAX_LINES, "cuts lines caps line count");
    CHECK_STR(lines[0], "l0", "cuts lines many first");
    CHECK_STR(lines[HOST_CUTS_MAX_LINES - 2], "l10", "cuts lines many last real");
    CHECK_STR(lines[HOST_CUTS_MAX_LINES - 1], "\xe2\x80\xa6",
              "cuts lines many ends with clear marker line");
    CHECK_INT(trunc, 1, "cuts lines many trunc flag");

    n = host_cuts_format_lines("abc", 3, 1, lines, HOST_CUTS_MAX_LINES,
                               &trunc);
    CHECK_INT(n, 1, "cuts lines source trunc one line");
    CHECK(strstr(lines[0], "\xe2\x80\xa6") != NULL,
          "cuts lines source trunc marked");
    CHECK_INT(trunc, 1, "cuts lines source trunc flag");
  }

  /* Shared C-slice ring accessor: newest-first, bounds-safe, borrowed text. */
  core = slice_new("");
  slice_result_init(&res);
  CHECK(slice_open_text(core, "cuts.txt", "alpha\nbeta\n", &res) != 0,
        "cuts helper open buffer");
  slice_result_free(&res);
  slice_result_init(&res);
  CHECK(slice_command(core, "cut-line", NULL, 0, &res) != 0,
        "cuts helper first cut-line");
  slice_result_free(&res);
  slice_result_init(&res);
  CHECK(slice_command(core, "set-point", (const char *[]){"0"}, 1, &res) != 0,
        "cuts helper set-point");
  slice_result_free(&res);
  CHECK_STR(slice_kill_ring_head(core, &len), "alpha", "cuts helper head");
  CHECK_INT((int)len, 5, "cuts helper head length");
  entry = slice_kill_ring_entry(core, 0, &len);
  CHECK(entry != NULL && strcmp(entry, "alpha") == 0 && len == 5,
        "cuts helper entry 0");
  entry = slice_kill_ring_entry(core, 1, &len);
  CHECK(entry == NULL && len == 0, "cuts helper out-of-range entry");
  slice_free(core);
}

static void test_calendar_helpers(void) {
  HostCalendarMonth months[12];
  HostCalendarMonth *m;
  char src[16];
  int y = 0;
  int mo = 0;
  int d = 0;
  int ov = -1;
  int n;
  int i;
  Host h;
  unsigned char px[800 * 64 * 4];
  ShmBuffer wb;
  double gx0 = 0.0, gy0 = 0.0, gw = 0.0, gh = 0.0;
  const HostPalette *pal;
  int ink = 0;
  int x;
  int yp;

  CHECK_INT(host_calendar_is_leap_year(2024), 1, "calendar leap 2024");
  CHECK_INT(host_calendar_is_leap_year(2026), 0, "calendar non-leap 2026");
  CHECK_INT(host_calendar_is_leap_year(2000), 1, "calendar leap 2000");
  CHECK_INT(host_calendar_is_leap_year(1900), 0, "calendar non-leap 1900");
  CHECK_INT(host_calendar_days_in_month(2024, 1), 29,
            "calendar Feb leap days");
  CHECK_INT(host_calendar_days_in_month(2026, 1), 28,
            "calendar Feb non-leap days");
  CHECK_INT(host_calendar_days_in_month(2026, 0), 31,
            "calendar Jan days");
  CHECK_INT(host_calendar_days_in_month(2026, 3), 30,
            "calendar Apr days");
  CHECK_INT(host_calendar_days_in_month(2026, 12), 0, "calendar bad month");
  CHECK_STR(host_calendar_month_name(0), "January",
            "calendar January name");
  CHECK_STR(host_calendar_month_name(11), "December",
            "calendar December name");

  /* Monday-first weekday: 2024-02-01 Thu -> 3; 2026-03-01 Sun -> 6. */
  CHECK_INT(host_calendar_first_weekday(2024, 1), 3,
            "calendar 2024-02 first Thursday index");
  CHECK_INT(host_calendar_first_weekday(2026, 0), 3,
            "calendar 2026-01 first Thursday index");
  CHECK_INT(host_calendar_first_weekday(2026, 2), 6,
            "calendar 2026-03 first Sunday index");
  CHECK_INT(host_calendar_weekday(2026, 11, 31), 3,
            "calendar 2026-12-31 Thursday index");
  CHECK_INT(host_calendar_weekday(1970, 0, 1), 3,
            "calendar epoch Thursday index");

  n = host_calendar_month_list(2026, 0, 0, months, 12);
  CHECK_INT(n, 3, "calendar three-month count");
  CHECK_INT(months[0].year, 2025, "calendar Jan prev year rollover");
  CHECK_INT(months[0].month, 11, "calendar Jan prev December");
  CHECK_INT(months[0].days, 31, "calendar prev December days");
  CHECK_INT(months[1].year, 2026, "calendar current Jan year");
  CHECK_INT(months[1].month, 0, "calendar current Jan month");
  CHECK_INT(months[1].first_weekday, 3, "calendar Jan first weekday");
  CHECK_INT(months[2].month, 1, "calendar next February");
  CHECK_INT(months[2].days, 28, "calendar next Feb non-leap days");

  n = host_calendar_month_list(2026, 11, 0, months, 12);
  CHECK_INT(n, 3, "calendar Dec three-month count");
  CHECK_INT(months[0].month, 10, "calendar Dec prev November");
  CHECK_INT(months[1].month, 11, "calendar Dec current December");
  CHECK_INT(months[2].year, 2027, "calendar Dec next year rollover");
  CHECK_INT(months[2].month, 0, "calendar Dec next January");

  n = host_calendar_month_list(2026, 6, 1, months, 12);
  CHECK_INT(n, 12, "calendar full year months");
  for (i = 0; i < 12; i++)
    CHECK_INT(months[i].month, i, "calendar full year month order");
  CHECK_INT(months[0].days, 31, "calendar full year Jan days");
  CHECK_INT(months[1].days, 28, "calendar full year Feb days");
  CHECK_INT(months[11].days, 31, "calendar full year Dec days");
  m = &months[7];
  CHECK_INT(m->rows, 6, "calendar August 2026 needs six rows");
  CHECK_INT(months[1].rows, 5, "calendar February 2026 five rows");
  {
    int leap_days = host_calendar_days_in_month(2024, 1);
    int leap_fw = host_calendar_first_weekday(2024, 1);

    CHECK_INT((leap_fw + leap_days + 6) / 7, 5,
              "calendar leap February rows");
  }

  CHECK_INT(host_calendar_parse_date("2026-03-28", &y, &mo, &d), 1,
            "calendar parse valid date");
  CHECK_INT(y, 2026, "calendar parse year");
  CHECK_INT(mo, 2, "calendar parse month zero-based");
  CHECK_INT(d, 28, "calendar parse day");
  CHECK_INT(host_calendar_parse_date("2024-02-29", &y, &mo, &d), 1,
            "calendar parse leap day");
  CHECK_INT(host_calendar_parse_date("2026-02-29", &y, &mo, &d), 0,
            "calendar parse invalid leap day");
  CHECK_INT(host_calendar_parse_date("2026-13-01", &y, &mo, &d), 0,
            "calendar parse invalid month");
  CHECK_INT(host_calendar_parse_date("2026-3-1", &y, &mo, &d), 0,
            "calendar parse needs zero padding");
  CHECK_INT(host_calendar_parse_date("2026-03-28x", &y, &mo, &d), 0,
            "calendar parse rejects trailing char");
  CHECK_INT(host_calendar_parse_date("0000-01-01", &y, &mo, &d), 0,
            "calendar parse rejects year zero");

  setenv("TRICH_CALENDAR_DATE", "2024-02-29", 1);
  CHECK_INT(host_calendar_resolve_date(&y, &mo, &d, src, sizeof(src), &ov),
            1, "calendar resolve env override");
  CHECK_STR(src, "env", "calendar resolve source env");
  CHECK_INT(ov, 1, "calendar resolve env valid flag");
  CHECK_INT(y, 2024, "calendar resolve env year");
  CHECK_INT(mo, 1, "calendar resolve env month");
  CHECK_INT(d, 29, "calendar resolve env day");
  setenv("TRICH_CALENDAR_DATE", "2026-02-30", 1);
  CHECK_INT(host_calendar_resolve_date(&y, &mo, &d, src, sizeof(src), &ov),
            0, "calendar resolve invalid env falls back local");
  CHECK_STR(src, "local", "calendar resolve invalid env source local");
  CHECK_INT(ov, 2, "calendar resolve invalid env flag");
  CHECK(d >= 1 && d <= 31, "calendar resolve local day sane");
  unsetenv("TRICH_CALENDAR_DATE");

  /* Top-bar Calendar control geometry, hit testing, palette color and hover. */
  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 400;
  h.scale = 1;
  h.palette_id = 0;
  CHECK_INT(host_calendar_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "calendar control visible at 800x400");
  CHECK_INT((int)gx0, 647, "calendar control x");
  CHECK_INT((int)gy0, 3, "calendar control y");
  CHECK_INT((int)gw, 22, "calendar control w");
  CHECK_INT((int)gh, 18, "calendar control h");
  CHECK_INT(host_calendar_control_at(&h, 658.0, 12.0), 1,
            "calendar control hit center");
  CHECK_INT(host_calendar_control_at(&h, 646.0, 12.0), 0,
            "calendar control miss left");
  CHECK_INT(host_calendar_control_at(&h, 658.0, 22.0), 0,
            "calendar control miss below");
  CHECK_INT(host_split_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "split control visible at 800x400");
  CHECK_INT((int)gx0, 622, "split control x");
  CHECK_INT((int)gy0, 3, "split control y");
  CHECK_INT((int)gw, 22, "split control w");
  CHECK_INT((int)gh, 18, "split control h");
  CHECK_INT(host_split_control_at(&h, 633.0, 12.0), 1,
            "split control hit center");
  CHECK_INT(host_split_control_at(&h, 621.0, 12.0), 0,
            "split control miss left");
  CHECK_INT(host_split_control_at(&h, 633.0, 22.0), 0,
            "split control miss below");
  CHECK_INT(host_options_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "options control visible at 800x400");
  CHECK_INT((int)gx0, 597, "options control x");
  CHECK_INT((int)gy0, 3, "options control y");
  CHECK_INT((int)gw, 22, "options control w");
  CHECK_INT((int)gh, 18, "options control h");
  CHECK_INT(host_options_control_at(&h, 608.0, 12.0), 1,
            "options control hit center");
  CHECK_INT(host_options_control_at(&h, 596.0, 12.0), 0,
            "options control miss left");
  CHECK_INT(host_options_control_at(&h, 608.0, 22.0), 0,
            "options control miss below");
  /* Font-zoom scaling: line_h=36 (24 logical * 1.5) grows slots/gaps/
     margins/strokes proportionally while staying centered in the top row. */
  h.line_h = 36;
  CHECK_INT(host_calendar_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "zoom calendar control visible");
  CHECK(fabs(gx0 - 570.5) < 0.01, "zoom calendar control x");
  CHECK(fabs(gy0 - 4.5) < 0.01, "zoom calendar control y");
  CHECK(fabs(gw - 33.0) < 0.01, "zoom calendar control w");
  CHECK(fabs(gh - 27.0) < 0.01, "zoom calendar control h");
  CHECK_INT(host_calendar_control_at(&h, 587.0, 18.0), 1,
            "zoom calendar control hit center");
  CHECK_INT(host_calendar_control_at(&h, 570.0, 18.0), 0,
            "zoom calendar control miss left");
  CHECK_INT(host_calendar_control_at(&h, 587.0, 4.0), 0,
            "zoom calendar control miss above");
  CHECK_INT(host_split_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "zoom split control visible");
  CHECK(fabs(gx0 - 533.0) < 0.01, "zoom split control x");
  CHECK(fabs(gy0 - 4.5) < 0.01, "zoom split control y");
  CHECK(fabs(gw - 33.0) < 0.01, "zoom split control w");
  CHECK(fabs(gh - 27.0) < 0.01, "zoom split control h");
  CHECK_INT(host_split_control_at(&h, 549.5, 18.0), 1,
            "zoom split control hit center");
  CHECK_INT(host_options_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "zoom options control visible");
  CHECK(fabs(gx0 - 495.5) < 0.01, "zoom options control x");
  CHECK(fabs(gy0 - 4.5) < 0.01, "zoom options control y");
  CHECK(fabs(gw - 33.0) < 0.01, "zoom options control w");
  CHECK(fabs(gh - 27.0) < 0.01, "zoom options control h");
  CHECK_INT(host_options_control_at(&h, 512.0, 18.0), 1,
            "zoom options control hit center");
  CHECK_INT(host_assist_control_at(&h, 624.5, 18.0), 1,
            "zoom assist control hit center");
  CHECK_INT(host_window_control_at(&h, 774.5, 18.0), 3,
            "zoom close control hit center");
  CHECK_INT(host_window_control_at(&h, 774.5, 4.0), -1,
            "zoom close control miss above");
  {
    double cx = 0.0, cy = 0.0;

    host_window_control_center(&h, 3, &cx, &cy);
    CHECK(fabs(cx - 774.5) < 0.01, "zoom close control center x");
    CHECK(fabs(cy - 18.0) < 0.01, "zoom close control center y");
  }
  h.line_h = 0;
  h.width = 120;
  CHECK_INT(host_calendar_control_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "calendar control hidden narrow");
  CHECK_INT(host_calendar_control_at(&h, 70.0, 12.0), 0,
            "calendar control no hit narrow");
  CHECK_INT(host_options_control_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "options control hidden narrow");
  CHECK_INT(host_options_control_at(&h, 70.0, 12.0), 0,
            "options control no hit narrow");
  CHECK_INT(host_split_control_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "split control hidden narrow");
  CHECK_INT(host_split_control_at(&h, 70.0, 12.0), 0,
            "split control no hit narrow");

  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 400;
  h.scale = 1;
  h.palette_id = 0;
  memset(px, 0, sizeof(px));
  memset(&wb, 0, sizeof(wb));
  wb.data = px;
  wb.w = 800;
  wb.h = 40;
  wb.stride = 800 * 4;
  pal = host_palette(&h);
  draw_window_controls(&h, &wb);
  for (yp = 3; yp < 21; yp++) {
    for (x = 647; x < 669; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 8, "calendar titlebar icon draws palette text ink");
  ink = 0;
  for (yp = 3; yp < 21; yp++) {
    for (x = 622; x < 644; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 8, "split titlebar icon draws palette text ink");
  ink = 0;
  for (yp = 3; yp < 21; yp++) {
    for (x = 597; x < 619; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 8, "options titlebar gear draws palette text ink");
  h.pointer_in = 1;
  h.pointer_x = 658.0;
  h.pointer_y = 12.0;
  memset(px, 0, sizeof(px));
  draw_window_controls(&h, &wb);
  CHECK(px_is_color(&wb, 648, 4, pal->background),
        "calendar titlebar hover fills palette background");
  h.pointer_x = 633.0;
  memset(px, 0, sizeof(px));
  draw_window_controls(&h, &wb);
  CHECK(px_is_color(&wb, 623, 4, pal->background),
        "split titlebar hover fills palette background");
  h.pointer_x = 608.0;
  memset(px, 0, sizeof(px));
  draw_window_controls(&h, &wb);
  CHECK(px_is_color(&wb, 598, 4, pal->background),
        "options titlebar gear hover fills palette background");
  /* Zoomed render: icon geometry/stroke grow with the font-scaled slot. */
  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 400;
  h.scale = 1;
  h.palette_id = 0;
  h.line_h = 36;
  memset(px, 0, sizeof(px));
  memset(&wb, 0, sizeof(wb));
  wb.data = px;
  wb.w = 800;
  wb.h = 64;
  wb.stride = 800 * 4;
  pal = host_palette(&h);
  draw_window_controls(&h, &wb);
  ink = 0;
  for (yp = 5; yp < 32; yp++) {
    for (x = 571; x < 604; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 16, "zoom calendar titlebar icon draws scaled ink");
  ink = 0;
  for (yp = 5; yp < 32; yp++) {
    for (x = 533; x < 566; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 16, "zoom split titlebar icon draws scaled ink");
  ink = 0;
  for (yp = 5; yp < 32; yp++) {
    for (x = 496; x < 529; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 16, "zoom options titlebar gear draws scaled ink");
  ink = 0;
  for (yp = 6; yp < 32; yp++) {
    for (x = 758; x < 791; x++) {
      if (px_is_color(&wb, x, yp, pal->text_primary))
        ink++;
    }
  }
  CHECK(ink > 8, "zoom close control draws scaled ink");
}

static void test_topbar_clock(void) {
  Host h;
  ShmBuffer wb;
  HostPalette *pal;
  unsigned char px[800 * 40 * 4];
  char out[8];
  char src[8];
  int state = -1;
  int forced;
  double gx0 = 0.0, gy0 = 0.0, gw = 0.0, gh = 0.0;
  int ms;

  CHECK_INT(host_topbar_clock_parse("09:05", out), 1,
            "clock parse 09:05");
  CHECK_STR(out, "09:05", "clock parse normalizes 09:05");
  CHECK_INT(host_topbar_clock_parse("23:59", out), 1, "clock parse 23:59");
  CHECK_INT(host_topbar_clock_parse("00:00", out), 1, "clock parse 00:00");
  CHECK_INT(host_topbar_clock_parse("24:00", out), 0,
            "clock parse rejects hour 24");
  CHECK_INT(host_topbar_clock_parse("12:60", out), 0,
            "clock parse rejects minute 60");
  CHECK_INT(host_topbar_clock_parse("9:05", out), 0,
            "clock parse rejects one-digit hour");
  CHECK_INT(host_topbar_clock_parse("09:5x", out), 0,
            "clock parse rejects non-digit");
  CHECK_INT(host_topbar_clock_parse("09-05", out), 0,
            "clock parse rejects wrong separator");
  CHECK_INT(host_topbar_clock_parse("09:05x", out), 0,
            "clock parse rejects trailing char");
  CHECK_INT(host_topbar_clock_parse("", out), 0, "clock parse rejects empty");
  CHECK_INT(host_topbar_clock_parse(NULL, out), 0,
            "clock parse rejects NULL");
  CHECK_INT(host_topbar_clock_format(9, 5, out), 1, "clock format 9:5");
  CHECK_STR(out, "09:05", "clock format pads 09:05");
  CHECK_INT(host_topbar_clock_format(23, 59, out), 1,
            "clock format 23:59");
  CHECK_STR(out, "23:59", "clock format 23:59 text");
  CHECK_INT(host_topbar_clock_format(24, 0, out), 0,
            "clock format rejects hour 24");
  CHECK_INT(host_topbar_clock_format(0, 60, out), 0,
            "clock format rejects minute 60");
  CHECK_INT(host_topbar_clock_format(-1, 0, out), 0,
            "clock format rejects negative hour");

  CHECK_INT(host_topbar_clock_remaining_ms(0, 0), 60000,
            "clock remaining at minute start");
  CHECK_INT(host_topbar_clock_remaining_ms(59, 0), 1000,
            "clock remaining at second 59");
  CHECK_INT(host_topbar_clock_remaining_ms(59, 500000000L), 500,
            "clock remaining half second before boundary");
  CHECK_INT(host_topbar_clock_remaining_ms(59, 999999999L), 1,
            "clock remaining clamps to 1 ms");
  CHECK_INT(host_topbar_clock_remaining_ms(30, 0), 30000,
            "clock remaining at half minute");
  CHECK_INT(host_topbar_clock_remaining_ms(75, 0), 1000,
            "clock remaining clamps second range");
  CHECK_INT(host_topbar_clock_remaining_ms(-5, 0), 60000,
            "clock remaining clamps negative second");
  ms = host_topbar_clock_wake_ms();
  CHECK(ms >= 1 && ms <= 60000, "clock wake delay bounded");

  unsetenv("TRICH_TOPBAR_TIME");
  forced = host_topbar_clock_resolve(&h, out, src, &state);
  CHECK_INT(forced, 0, "clock resolve local not forced");
  CHECK_STR(src, "local", "clock resolve local source");
  CHECK_INT(state, 0, "clock resolve local env state");
  CHECK_INT(host_topbar_clock_parse(out, NULL), 1,
            "clock resolve local text format");
  setenv("TRICH_TOPBAR_TIME", "09:05", 1);
  forced = host_topbar_clock_resolve(&h, out, src, &state);
  CHECK_INT(forced, 1, "clock resolve env forced");
  CHECK_STR(out, "09:05", "clock resolve env text");
  CHECK_STR(src, "env", "clock resolve env source");
  CHECK_INT(state, 1, "clock resolve env valid state");
  setenv("TRICH_TOPBAR_TIME", "25:99", 1);
  forced = host_topbar_clock_resolve(&h, out, src, &state);
  CHECK_INT(forced, 0, "clock resolve invalid env falls back local");
  CHECK_STR(src, "local", "clock resolve invalid env source local");
  CHECK_INT(state, 2, "clock resolve invalid env state");
  CHECK_INT(host_topbar_clock_parse(out, NULL), 1,
            "clock resolve invalid env output is valid clock");
  unsetenv("TRICH_TOPBAR_TIME");

  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 400;
  h.scale = 1;
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled in non-running fixture");
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "clock geometry solid at 800x400");
  CHECK(fabs(gx0 - 546.0) < 0.01, "clock default x");
  CHECK(fabs(gy0 - 3.0) < 0.01, "clock default y");
  CHECK(fabs(gw - 48.0) < 0.01, "clock default 5-cell width");
  CHECK(fabs(gh - 18.0) < 0.01, "clock default height");
  h.running = 1;
  CHECK_INT(host_topbar_clock_enabled(&h), 1, "clock enabled running");
  h.cell_w = 10.0;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "clock geometry uses cell_w");
  CHECK(fabs(gx0 - 544.0) < 0.01, "clock cell_w x");
  CHECK(fabs(gw - 50.0) < 0.01, "clock cell_w width");
  h.cell_w = 20.0;
  h.scale = 2;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "clock geometry scale2");
  CHECK(fabs(gx0 - 544.0) < 0.01, "clock scale2 logical x");
  CHECK(fabs(gw - 50.0) < 0.01, "clock scale2 logical width");
  h.cell_w = 0.0;
  h.scale = 1;
  h.line_h = 36;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "clock geometry zoomed");
  CHECK(fabs(gx0 - 419.0) < 0.01, "clock zoomed x");
  CHECK(fabs(gy0 - 4.5) < 0.01, "clock zoomed y");
  CHECK(fabs(gw - 72.0) < 0.01, "clock zoomed width");
  CHECK(fabs(gh - 27.0) < 0.01, "clock zoomed height");
  h.line_h = 0;
  h.width = 260;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "clock visible at min margin width");
  CHECK(fabs(gx0 - 6.0) < 0.01, "clock min margin x");
  h.width = 259;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "clock hidden just below min margin");
  h.width = 200;
  CHECK_INT(host_split_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "controls visible at 200 while clock hidden");
  CHECK_INT(host_options_control_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "options hidden at 200");
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "clock hidden while controls visible");
  h.width = 120;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "clock hidden narrow");
  h.width = 800;
  h.height = 10;
  CHECK_INT(host_topbar_clock_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "clock hidden short window");

  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 40;
  h.scale = 1;
  h.palette_id = 0;
  h.running = 1;
  unsetenv("TRICH_TOPBAR_TIME");
  host_topbar_clock_sync(&h, 0);
  CHECK_INT(h.host_topbar_clock_shown, 1, "clock sync shown local live");
  CHECK_STR(h.host_topbar_clock_source, "local",
            "clock sync source local live");
  CHECK_INT(host_topbar_clock_parse(h.host_topbar_clock_text, NULL), 1,
            "clock sync local text is valid HH:MM");
  setenv("TRICH_TOPBAR_TIME", "09:05", 1);
  host_topbar_clock_sync(&h, 0);
  CHECK_INT(h.host_topbar_clock_shown, 1, "clock sync shown env");
  CHECK_STR(h.host_topbar_clock_text, "09:05", "clock sync text env");
  CHECK_STR(h.host_topbar_clock_source, "env", "clock sync source env");
  CHECK_INT(h.redraw_needed, 0, "clock draw sync does not request redraw");
  setenv("TRICH_TOPBAR_TIME", "10:06", 1);
  host_topbar_clock_sync(&h, 1);
  CHECK_STR(h.host_topbar_clock_text, "10:06", "clock sync minute change");
  CHECK_INT(h.redraw_needed, 1, "clock loop sync requests redraw");
  h.redraw_needed = 0;
  host_topbar_clock_sync(&h, 1);
  CHECK_INT(h.redraw_needed, 0, "clock unchanged sync no redraw");
  unsetenv("TRICH_TOPBAR_TIME");
  h.opt.script_path = "unit-script";
  host_topbar_clock_sync(&h, 0);
  CHECK_INT(h.host_topbar_clock_shown, 0,
            "clock hidden in deterministic script mode");
  CHECK_STR(h.host_topbar_clock_text, "", "clock hidden text cleared");
  h.opt.script_path = NULL;
  CHECK_INT(host_topbar_clock_enabled(&h), 1,
            "clock enabled live once script cleared");
  setenv("TRICH_TOPBAR_TIME", "09:05", 1);
  h.running = 0;
  CHECK_INT(host_topbar_clock_enabled(&h), 1,
            "clock env override forces enabled non-running fixture");
  h.running = 1;
  h.opt.ppm_path = "unit.ppm";
  CHECK_INT(host_topbar_clock_enabled(&h), 1,
            "clock env override forces deterministic capture");
  unsetenv("TRICH_TOPBAR_TIME");
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled in deterministic ppm capture");
  h.opt.ppm_path = NULL;
  h.opt.scenario_path = "unit.scn";
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled in scenario mode");
  h.opt.scenario_path = NULL;
  h.opt.exit_after_ready = 1;
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled exit-after-ready");
  h.opt.exit_after_ready = 0;
  h.opt.ppm_final = 1;
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled ppm-final");
  h.opt.ppm_final = 0;
  h.opt.verify_frame_parity = 1;
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled frame parity");
  h.opt.verify_frame_parity = 0;
  h.opt.exit_after_ms = 10;
  CHECK_INT(host_topbar_clock_enabled(&h), 0,
            "clock disabled exit-after-ms");
  h.opt.exit_after_ms = 0;
  CHECK_INT(host_topbar_clock_enabled(&h), 1,
            "clock enabled live after deterministic flags cleared");

  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 40;
  h.scale = 1;
  h.palette_id = 0;
  h.running = 1;
  setenv("TRICH_TOPBAR_TIME", "09:05", 1);
  memset(&wb, 0, sizeof(wb));
  memset(px, 0, sizeof(px));
  wb.data = px;
  wb.w = 800;
  wb.h = 40;
  wb.stride = 800 * 4;
  pal = host_palette(&h);
  draw_window_controls(&h, &wb);
  CHECK(px_is_color(&wb, 580, 10, pal->status_bg),
        "clock draws status_bg slot fill");
  CHECK(!px_is_color(&wb, 515, 10, pal->status_bg),
        "clock does not paint left of its slot");
  unsetenv("TRICH_TOPBAR_TIME");
  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 40;
  h.scale = 1;
  h.palette_id = 0;
  h.running = 1;
  h.opt.script_path = "unit-script";
  memset(px, 0, sizeof(px));
  pal = host_palette(&h);
  draw_window_controls(&h, &wb);
  CHECK(!px_is_color(&wb, 580, 10, pal->status_bg),
        "clock slot not painted in deterministic capture");
}

static void test_build_generation_indicator(void) {
  Host h;
  ShmBuffer wb;
  HostPalette *pal;
  uint32_t *px;
  char tmpl[] = "/tmp/opencode/trich-gen-unit-XXXXXX";
  char *tmp;
  char root[512];
  char dir[600];
  char path[700];
  char *dirname_res;
  const char *names[] = { "trich", "trich-service", "trich-host" };
  size_t i;
  int x, y, ink = 0;
  int prc;
  double gx0 = 0.0, gy0 = 0.0, gw = 0.0, gh = 0.0;

  memset(&h, 0, sizeof(h));
  dirname_res = mkdtemp(tmpl);
  CHECK(dirname_res != NULL, "generation unit tempdir");
  if (!dirname_res)
    return;
  tmp = dirname_res;
  snprintf(root, sizeof(root), "%s/generations", tmp);
  CHECK_INT(mkdir(root, 0700), 0, "generation unit root mkdir");
  for (i = 0; i < sizeof(names) / sizeof(names[0]); i++) {
    if (i == 0) {
      snprintf(dir, sizeof(dir), "%s/gen-new", root);
      CHECK_INT(mkdir(dir, 0700), 0, "generation unit new dir");
    }
    snprintf(path, sizeof(path), "%s/%s", dir, names[i]);
    {
      FILE *f = fopen(path, "wb");

      CHECK(f != NULL, "generation unit binary create");
      if (f) {
        fputs("#!/bin/sh\nexit 0\n", f);
        fclose(f);
      }
    }
    CHECK_INT(chmod(path, 0755), 0, "generation unit binary chmod");
  }
  snprintf(path, sizeof(path), "%s/active", root);
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active create");
    if (f) {
      fputs("gen-new\n", f);
      fclose(f);
    }
  }
  setenv("TRICH_BUILD_GENERATION_ROOT", root, 1);
  setenv("TRICH_BUILD_GENERATION_ID", "gen-old", 1);
  host_build_generation_init(&h);
  CHECK_INT(host_generation_control_visible(&h), 1,
            "generation indicator visible for new complete active");
  CHECK_STR(h.build_generation->ready_id, "gen-new",
            "generation indicator remembers ready id");
  h.width = 800;
  h.height = 40;
  h.scale = 1;
  h.palette_id = 0;
  CHECK_INT(host_generation_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "generation restart geom visible");
  CHECK_INT((int)gx0, 697, "generation highlights restart control");
  CHECK_INT((int)gy0, 3, "generation restart y");
  CHECK_INT((int)gw, 22, "generation restart w");
  CHECK_INT((int)gh, 18, "generation restart h");
  CHECK_INT(host_generation_control_at(&h, 708.0, 12.0), 1,
            "generation restart hit center");
  CHECK_INT(host_generation_control_at(&h, 696.0, 12.0), 0,
            "generation restart miss left");
  h.height = 400;
  h.line_h = 36;
  CHECK_INT(host_generation_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "zoom generation restart geom visible");
  CHECK(fabs(gx0 - 645.5) < 0.01, "zoom generation restart x");
  CHECK(fabs(gy0 - 4.5) < 0.01, "zoom generation restart y");
  CHECK(fabs(gw - 33.0) < 0.01, "zoom generation restart w");
  CHECK(fabs(gh - 27.0) < 0.01, "zoom generation restart h");
  CHECK_INT(host_generation_control_at(&h, 662.0, 18.0), 1,
            "zoom generation restart hit center");
  h.line_h = 0;
  h.height = 40;
  /* Sidebar open: Restart moves left to the main-pane edge, so the
   * generation highlight follows the moved Restart control. */
  h.assist.visible = 1;
  h.assist.sep_x0 = 600;
  CHECK_INT(host_generation_control_geom(&h, &gx0, &gy0, &gw, &gh), 1,
            "generation restart geom visible with sidebar spacer");
  CHECK_INT((int)gx0, 578, "generation restart follows moved restart");
  CHECK_INT((int)gy0, 3, "generation restart sidebar y");
  h.assist.visible = 0;
  h.assist.sep_x0 = 0;
  h.width = 80;
  CHECK_INT(host_generation_control_geom(&h, &gx0, &gy0, &gw, &gh), 0,
            "generation restart hidden narrow");

  free(h.build_generation);
  snprintf(path, sizeof(path), "%s/active", root);
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active current create");
    if (f) {
      fputs("gen-old\n", f);
      fclose(f);
    }
  }
  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 40;
  h.scale = 1;
  h.palette_id = 0;
  host_build_generation_init(&h);
  CHECK_INT(host_generation_control_visible(&h), 0,
            "generation dot hidden when active equals current initially");
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active new create");
    if (f) {
      fputs("gen-new\n", f);
      fclose(f);
    }
  }
  prc = host_build_generation_poll(&h, 1, "unit");
  CHECK_INT(prc, 1, "generation dot poll sees new active");
  CHECK_INT(host_generation_control_visible(&h), 1,
            "generation dot visible after poll");
  px = calloc((size_t)(800 * 40 * 4), sizeof(uint32_t));
  CHECK(px != NULL, "generation unit pixel buffer");
  if (px) {
    memset(&wb, 0, sizeof(wb));
    wb.data = px;
    wb.w = 800;
    wb.h = 40;
    wb.stride = 800 * 4;
    pal = host_palette(&h);
    draw_window_controls(&h, &wb);
    for (y = 3; y < 21; y++)
      for (x = 697; x < 719; x++)
        if (px_is_color(&wb, x, y, pal->prompt_border))
          ink++;
    CHECK(ink >= 16, "generation restart glyph draws accent ink");
    ink = 0;
    for (y = 3; y < 21; y++)
      for (x = 672; x < 694; x++)
        if (px_is_color(&wb, x, y, pal->prompt_border))
          ink++;
    CHECK(ink == 0, "generation draws no separate dot left of restart");
    h.pointer_in = 1;
    h.pointer_x = 708.0;
    h.pointer_y = 12.0;
    memset(px, 0, (size_t)(800 * 40 * 4) * sizeof(uint32_t));
    draw_window_controls(&h, &wb);
    CHECK(px_is_color(&wb, 698, 4, pal->background),
          "generation restart hover fills palette background");
    h.pointer_in = 0;
    free(px);
  }
  /* Active pointer returning to the running generation clears the dot. */
  snprintf(path, sizeof(path), "%s/active", root);
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active clear create");
    if (f) {
      fputs("gen-old\n", f);
      fclose(f);
    }
  }
  prc = host_build_generation_poll(&h, 1, "unit");
  CHECK_INT(prc, 1, "generation dot poll clear current");
  CHECK_INT(host_generation_control_visible(&h), 0,
            "generation dot hidden when active equals current");
  /* Incomplete candidate never shows the dot. */
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active broken create");
    if (f) {
      fputs("gen-broken\n", f);
      fclose(f);
    }
  }
  prc = host_build_generation_poll(&h, 1, "unit");
  CHECK_INT(prc, 0, "generation dot ignores incomplete candidate");
  CHECK_INT(host_generation_control_visible(&h), 0,
            "generation dot hidden for incomplete candidate");
  /* New active again, then click requests Restart. */
  {
    FILE *f = fopen(path, "wb");
    CHECK(f != NULL, "generation unit active ready again create");
    if (f) {
      fputs("gen-new\n", f);
      fclose(f);
    }
  }
  prc = host_build_generation_poll(&h, 1, "unit");
  CHECK_INT(prc, 1, "generation dot poll ready again");
  CHECK_INT(host_generation_control_action(&h, "unit"), 1,
            "generation dot click handled");
  CHECK_INT(h.restart_requested, 1,
            "generation dot click requests restart");
  free(h.build_generation);
  unsetenv("TRICH_BUILD_GENERATION_ROOT");
  unsetenv("TRICH_BUILD_GENERATION_ID");
  for (i = 0; i < sizeof(names) / sizeof(names[0]); i++) {
    snprintf(path, sizeof(path), "%s/gen-new/%s", root, names[i]);
    unlink(path);
  }
  snprintf(path, sizeof(path), "%s/gen-new", root);
  rmdir(path);
  snprintf(path, sizeof(path), "%s/active", root);
  unlink(path);
  rmdir(root);
  rmdir(tmp);
}

static void write_spell_fixture(const char *path, const char *text) {
  FILE *f = fopen(path, "wb");

  CHECK(f != NULL, "spell fixture open");
  if (!f)
    return;
  fwrite(text, 1, strlen(text), f);
  fclose(f);
}

static void test_spell_helpers(void) {
  char out[HOST_SPELL_WORD_CAP];
  char path[256];
  char path2[256];
  HostSpellResult res;
  const char *dict =
      "the 100000\nhello 1000\nhelp 500\nhell 400\nhellos 10\nworld 900\n"
      "can't 300\n";
  const char *dict2 =
      "aaa 10\naaaaa 9\naaab 8\naaac 7\naaad 6\naaae 5\naaaf 4\n";

  CHECK_INT(host_spell_word_at_point("hello world", 11, 0, out,
                                     sizeof(out)), 1, "spell word col0");
  CHECK_STR(out, "hello", "spell word col0 token");
  CHECK_INT(host_spell_word_at_point("hello world", 11, 4, out,
                                     sizeof(out)), 1, "spell word inside");
  CHECK_STR(out, "hello", "spell word inside token");
  CHECK_INT(host_spell_word_at_point("hello world", 11, 5, out,
                                     sizeof(out)), 0, "spell word on space");
  CHECK_INT(host_spell_word_at_point("hello world", 11, 6, out,
                                     sizeof(out)), 1, "spell word second");
  CHECK_STR(out, "world", "spell word second token");
  CHECK_INT(host_spell_word_at_point("hello world", 11, 99, out,
                                     sizeof(out)), 1, "spell word past eol");
  CHECK_STR(out, "world", "spell word past eol walks back last token");
  CHECK_INT(host_spell_word_at_point("hello", 5, 5, out, sizeof(out)), 1,
            "spell word at eol");
  CHECK_STR(out, "hello", "spell word at eol token");
  CHECK_INT(host_spell_word_at_point("", 0, 0, out, sizeof(out)), 0,
            "spell word empty line");
  CHECK_INT(host_spell_word_at_point("hello  world", 12, 7, out,
                                     sizeof(out)), 1, "spell word double space");
  CHECK_STR(out, "world", "spell word double space token");
  CHECK_INT(host_spell_word_at_point("hello  world", 12, 5, out,
                                     sizeof(out)), 0,
            "spell word first of double space");
  CHECK_INT(host_spell_word_at_point(" foo", 4, 2, out, sizeof(out)), 0,
            "spell word single leading space Bred parity");
  CHECK_INT(host_spell_word_at_point("hello,", 6, 2, out, sizeof(out)), 1,
            "spell word punctuation");
  CHECK_STR(out, "hello,", "spell word punctuation kept");
  CHECK_INT(host_spell_word_at_point("can't", 5, 1, out, sizeof(out)), 1,
            "spell word apostrophe");
  CHECK_STR(out, "can't", "spell word apostrophe kept");
  CHECK_INT(host_spell_word_at_point("foo-bar", 7, 4, out, sizeof(out)), 1,
            "spell word hyphen");
  CHECK_STR(out, "foo-bar", "spell word hyphen kept");
  CHECK_INT(host_spell_word_at_point("a\tb", 3, 2, out, sizeof(out)), 1,
            "spell word tab is not a space delimiter");
  CHECK_STR(out, "a\tb", "spell word tab kept");
  CHECK_INT(host_spell_word_at_point("h\xc3\xa9llo world", 12, 1, out,
                                     sizeof(out)), 1, "spell word utf8");
  CHECK_STR(out, "h\xc3\xa9llo", "spell word utf8 token");
  CHECK_INT(host_spell_word_at_point("world h\xc3\xa9llo", 12, 8, out,
                                     sizeof(out)), 1,
            "spell word utf8 after ascii");
  CHECK_STR(out, "h\xc3\xa9llo", "spell word utf8 after ascii token");

  snprintf(path, sizeof(path), "/tmp/trich-spell-unit-%ld.txt",
           (long)getpid());
  snprintf(path2, sizeof(path2), "/tmp/trich-spell-unit2-%ld.txt",
           (long)getpid());
  write_spell_fixture(path, dict);
  write_spell_fixture(path2, dict2);
  unsetenv("TRICH_SPELL_LOADING");
  setenv("TRICH_SPELL_SYNC", "1", 1);
  setenv("TRICH_SPELL_DICTIONARY", path, 1);
  host_spell_reset_for_tests();
  host_spell_check("hello", &res);
  CHECK_INT(res.status, HOST_SPELL_OK, "spell known word status");
  CHECK_STR(res.message, "OK", "spell known word message");
  host_spell_check("HeLLo", &res);
  CHECK_INT(res.status, HOST_SPELL_OK, "spell case-insensitive");
  CHECK_STR(res.message, "OK", "spell case-insensitive message");
  host_spell_check("helo", &res);
  CHECK_INT(res.status, HOST_SPELL_SUGGESTIONS, "spell misspelling status");
  CHECK_INT(res.total_suggestions, 4, "spell misspelling count");
  CHECK_STR(res.message, "hello (OR  help hell hellos)",
            "spell misspelling format");
  host_spell_check("zzzzzz", &res);
  CHECK_INT(res.status, HOST_SPELL_UNKNOWN, "spell no suggestions status");
  CHECK_STR(res.message, "??", "spell no suggestions message");
  host_spell_check("", &res);
  CHECK_INT(res.status, HOST_SPELL_UNKNOWN, "spell empty status");
  CHECK_STR(res.message, "??", "spell empty message");
  host_spell_check("hello,", &res);
  CHECK_INT(res.status, HOST_SPELL_SUGGESTIONS,
            "spell punctuation suggestion status");
  CHECK(strstr(res.message, "hello") == res.message,
        "spell punctuation suggests hello");

  setenv("TRICH_SPELL_DICTIONARY", path2, 1);
  host_spell_reset_for_tests();
  host_spell_check("aaaa", &res);
  CHECK_INT(res.status, HOST_SPELL_SUGGESTIONS, "spell cap status");
  CHECK_INT(res.total_suggestions, 7, "spell cap count");
  CHECK_INT(res.truncated, 1, "spell cap truncated");
  CHECK_STR(res.message, "aaa (OR  aaaaa aaab aaac aaad...)",
            "spell cap/ellipsis format");

  unsetenv("TRICH_SPELL_SYNC");
  setenv("TRICH_SPELL_LOADING", "1", 1);
  host_spell_reset_for_tests();
  host_spell_init();
  host_spell_check("hello", &res);
  CHECK_INT(res.status, HOST_SPELL_LOADING, "spell loading status");
  CHECK_STR(res.message, "Spell checker still loading",
            "spell loading message");
  unsetenv("TRICH_SPELL_LOADING");
  setenv("TRICH_SPELL_SYNC", "1", 1);
  setenv("TRICH_SPELL_DICTIONARY", "/nonexistent/trich-spell-dict", 1);
  host_spell_reset_for_tests();
  host_spell_check("hello", &res);
  CHECK_INT(res.status, HOST_SPELL_UNAVAILABLE, "spell unavailable status");
  CHECK_STR(res.message, "Spell checker unavailable",
            "spell unavailable message");
  host_spell_reset_for_tests();
  unsetenv("TRICH_SPELL_DICTIONARY");
  unsetenv("TRICH_SPELL_SYNC");
  unlink(path);
  unlink(path2);
}

static void test_modeline_output_status(void) {
  ServiceViewEntry ae;
  HostModeInfo mi;

  memset(&ae, 0, sizeof(ae));
  memset(&mi, 0, sizeof(mi));
  ae.kind = "output";
  ae.surface = "shell";
  ae.output_kind = "shell";
  ae.output_status = "running";
  ae.output_running = 1;
  host_mode_info_for_entry(&ae, &mi);
  CHECK_INT(mi.output, 1, "output status metadata flagged");
  CHECK_STR(mi.output_state, "busy", "output busy state");
  CHECK_STR(mi.output_icon, "wave", "output busy icon");
  CHECK_STR(mi.output_status_text, "BUSY", "output busy footer text");
  CHECK_STR(mi.output_modeline, "busy", "output busy modeline text");
  CHECK_STR(mi.mode_key, "shell", "output shell mode key preserved");

  ae.output_running = 0;
  ae.output_status = "exited";
  ae.output_has_exit_code = 1;
  ae.output_exit_code = 0;
  memset(&mi, 0, sizeof(mi));
  host_mode_info_for_entry(&ae, &mi);
  CHECK_STR(mi.output_state, "exit", "output exit state");
  CHECK_STR(mi.output_icon, "check", "output exit0 icon");
  CHECK_STR(mi.output_status_text, "0", "output exit0 footer code");
  CHECK_STR(mi.output_modeline, "exit 0", "output exit0 modeline text");

  ae.output_exit_code = 7;
  memset(&mi, 0, sizeof(mi));
  host_mode_info_for_entry(&ae, &mi);
  CHECK_STR(mi.output_icon, "cross", "output exit7 icon");
  CHECK_STR(mi.output_status_text, "7", "output exit7 footer code");
  CHECK_STR(mi.output_modeline, "exit 7", "output exit7 modeline text");

  ae.surface = "compile";
  ae.output_kind = "compile";
  ae.output_has_exit_code = 0;
  ae.output_status = "error";
  ae.output_error = "spawn failed token=SEKRET123 password:hunter2\nnext";
  memset(&mi, 0, sizeof(mi));
  host_mode_info_for_entry(&ae, &mi);
  CHECK_STR(mi.output_state, "error", "output error state");
  CHECK_STR(mi.output_icon, "skull", "output error icon");
  CHECK(strstr(mi.output_status_text, "ERR ") == mi.output_status_text,
        "output error footer ERR prefix");
  CHECK(strstr(mi.output_status_text, "<redacted>") != NULL,
        "output error footer redacts markers");
  CHECK(strstr(mi.output_status_text, "SEKRET123") == NULL &&
        strstr(mi.output_status_text, "hunter2") == NULL,
        "output error footer omits secret values");
  CHECK(strchr(mi.output_status_text, '\n') == NULL,
        "output error footer strips controls");
  CHECK_STR(mi.output_modeline, "exit err", "output error modeline text");
  CHECK_STR(mi.mode_key, "compile", "output compile mode key preserved");

  memset(&ae, 0, sizeof(ae));
  ae.kind = "output";
  ae.surface = "shell";
  ae.output_kind = "shell";
  ae.output_status = "restored";
  ae.output_restored = 1;
  memset(&mi, 0, sizeof(mi));
  host_mode_info_for_entry(&ae, &mi);
  CHECK_STR(mi.output_state, "unknown", "output unknown state");
  CHECK_STR(mi.output_icon, "question", "output unknown icon");
  CHECK_STR(mi.output_status_text, "?", "output unknown footer text");
  CHECK_STR(mi.output_modeline, "exit ?", "output unknown modeline text");
}

static void test_builtin_modeline_titles(void) {
  static const struct {
    const char *surface;
    const char *title;
    const char *key;
    const char *name;
    const char *badge;
  } cases[] = {
    { "buffers", "Buffers", "buffers", "Buffers", "B" },
    { "options", "Options", "options", "Options", "" },
    { "about", "About", "about", "About", "A" },
    { "messages", "Messages", "messages", "Messages", "N" },
    { "man", "Man", "man", "Man", "M" },
    { "vc", "VC", "vc", "VC", "V" },
    { "describe", "Describe Buffer", "describe", "Describe Buffer", "D" },
    { "describe-command", "Describe Cmd", "describe-command",
      "Describe Cmd", "C" },
    { "describe-bindings", "Key Bindings", "describe-bindings",
      "Key Bindings", "K" },
    { "samples", "Samples", "samples", "Samples", "S" },
  };
  size_t i;

  for (i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
    ServiceViewEntry e;
    HostModeInfo mi;
    char out[64];

    memset(&e, 0, sizeof(e));
    memset(&mi, 0, sizeof(mi));
    e.kind = "builtin";
    e.surface = cases[i].surface;
    e.has_builtin = 1;
    e.builtin_surface = cases[i].surface;
    e.title = cases[i].title;
    e.buffer_name = cases[i].title;
    host_mode_info_for_entry(&e, &mi);
    CHECK_STR(mi.mode_key, cases[i].key, "builtin modeline mode key");
    CHECK_STR(mi.mode_name, cases[i].name, "builtin modeline mode name");
    if (strcmp(cases[i].surface, "options") == 0) {
      CHECK_INT(mi.icon_kind, HOST_MODE_ICON_OPTIONS,
                "options modeline icon kind");
      CHECK_STR(mi.icon_name, "options", "options modeline icon name");
      CHECK_STR(mi.badge, "", "options modeline no badge");
    }
    else {
      CHECK_INT(mi.icon_kind, HOST_MODE_ICON_BADGE,
                "builtin badge icon kind");
      CHECK_STR(mi.badge, cases[i].badge, "builtin badge glyph");
    }
    host_modeline_label(&mi, cases[i].title, out, sizeof(out));
    CHECK_STR(out, cases[i].title, "builtin modeline keeps title");
  }

  {
    HostModeInfo mi;
    char out[64];

    memset(&mi, 0, sizeof(mi));
    mi.valid = 1;
    snprintf(mi.surface, sizeof(mi.surface), "%s", "execute");
    snprintf(mi.mode_key, sizeof(mi.mode_key), "%s", "execute");
    snprintf(mi.mode_name, sizeof(mi.mode_name), "%s", "Execute");
    snprintf(mi.icon_name, sizeof(mi.icon_name), "%s", "text");
    snprintf(mi.badge, sizeof(mi.badge), "%s", "X");
    mi.icon_kind = HOST_MODE_ICON_BADGE;
    host_modeline_label(&mi, "Execute", out, sizeof(out));
    CHECK_STR(out, "Execute", "execute overlay modeline title");
  }
  {
    static const int kinds[] = {
      HOST_SPECIAL_VIEW_ABOUT, HOST_SPECIAL_VIEW_MESSAGES,
      HOST_SPECIAL_VIEW_DESCRIBE, HOST_SPECIAL_VIEW_DESCRIBE_COMMAND,
      HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS, HOST_SPECIAL_VIEW_TEST_BUF
    };
    Host h;
    char out[128];
    size_t i;

    memset(&h, 0, sizeof(h));
    h.special.active = 1;
    for (i = 0; i < sizeof(kinds) / sizeof(kinds[0]); i++) {
      h.special.kind = kinds[i];
      out[0] = 'x';
      host_build_status(&h, out, sizeof(out));
      CHECK_STR(out, "", "builtin title omitted from visible top bar");
    }
  }
}

static void test_output_editable_helpers(void) {
  ServiceViewEntry out;
  ServiceViewEntry ed;
  ServiceViewEntry dir;
  char dirbuf[256];
  int c0 = -1;
  int c1 = -1;

  memset(&out, 0, sizeof(out));
  memset(&ed, 0, sizeof(ed));
  memset(&dir, 0, sizeof(dir));
  out.kind = "output";
  out.surface = "shell";
  out.editable = 0;
  out.line_count = 12;
  out.buffer_name = "Shell: echo hi";
  out.text = "one two\nthree\n";
  out.has_buffer_text = 1;
  out.has_mark = 1;
  out.mark = 0;
  out.mark_active = 1;
  out.point_offset = 3;
  out.has_point_offset = 1;
  out.output_cwd = "/tmp/work/sub";
  ed.kind = "editable";
  ed.surface = "document";
  ed.editable = 1;
  ed.line_count = 2;
  dir.kind = "dir";
  dir.surface = "dir";
  dir.line_count = 5;

  CHECK_INT(host_entry_is_text_editable(&out), 1,
            "read-only output exposes point navigation");
  CHECK_INT(host_entry_is_readonly_output(&out), 1, "output is read-only");
  CHECK_INT(host_entry_is_readonly_output(&ed), 0, "editable not read-only");
  CHECK_INT(host_entry_is_text_editable(&ed), 1, "editable text-editable");
  CHECK_INT(host_entry_is_text_editable(&dir), 0, "dir not text-editable");
  CHECK_INT(host_entry_gutter_cols(NULL, &out) > 0, 1,
            "point output participates in gutter");
  CHECK_INT(host_entry_gutter_cols(NULL, &dir), 0, "dir has no gutter");
  CHECK_INT(host_entry_is_file_backed(&out), 0, "output is not file-backed");
  CHECK_INT(host_entry_is_file_backed(&ed), 0, "unnamed editable not file-backed");
  CHECK_STR(out.kind, "output", "output keeps output kind");
  CHECK_INT(host_service_selection_line(NULL, &out, NULL, 0, "one two", 7,
                                        &c0, &c1), 1,
            "read-only output selection line uses mark/point");
  CHECK_INT(c0, 0, "output selection col0");
  CHECK_INT(c1, 3, "output selection col1");
  dirbuf[0] = '\0';
  CHECK_INT(host_modeline_dir_text(NULL, &out, dirbuf, sizeof(dirbuf)), 1,
            "output modeline dir from output_cwd");
  CHECK(strstr(dirbuf, "sub") != NULL, "output modeline dir contains cwd leaf");
  {
    Host hh;

    memset(&hh, 0, sizeof(hh));
    snprintf(hh.host_file_root, sizeof(hh.host_file_root), "%s", "/tmp/work");
    out.output_cwd = "sub";
    dirbuf[0] = '\0';
    CHECK_INT(host_modeline_dir_text(&hh, &out, dirbuf, sizeof(dirbuf)), 1,
              "relative output modeline dir resolved");
    CHECK_STR(dirbuf, "/tmp/work/sub",
              "relative output modeline dir resolves against work root");
  }
}

static void test_startup_presentation_state(void) {
  Host *h = calloc(1, sizeof(*h));

  CHECK(h != NULL, "startup presentation host alloc");
  if (!h)
    return;
  h->width = 640;
  h->height = 240;

  /* wait_configure must not accept a toplevel configure that has not been
   * completed/acked by the matching xdg_surface.configure serial. */
  CHECK_INT(host_startup_configure_ready(h), 0,
            "configure not ready initially");
  host_toplevel_configure_state(h, 0, 0, 0, 0, 0);
  CHECK_INT(h->configured, 1, "toplevel configure marks configured");
  CHECK_INT(h->configured_acked, 0, "toplevel configure does not ack");
  CHECK_INT(host_startup_configure_ready(h), 0,
            "configure not ready before xdg_surface ack");
  h->configured_acked = 1;
  CHECK_INT(host_startup_configure_ready(h), 1,
            "configure ready after xdg_surface ack");

  /* A same-size post-map configure (GNOME workspace re-expose) must request
   * a forced full-damage present without reallocating shm buffers. */
  h->mapped = 1;
  h->redraw_needed = 0;
  h->present_force_damage = 0;
  h->pending_resize = 0;
  h->first_expose_pending = 1;
  host_toplevel_configure_state(h, 640, 240, 0, 0, 0);
  CHECK_INT(h->pending_resize, 0, "same-size configure keeps buffers");
  CHECK_INT(h->redraw_needed, 1, "same-size configure schedules redraw");
  CHECK_INT(h->present_force_damage, 1,
            "same-size configure forces full damage");
  CHECK_INT(h->first_expose_pending, 0,
            "configure fulfills deferred first-expose present");

  /* A real post-map size/state change still sets pending_resize and records
   * the configured window state once flags were applied. */
  h->window_flags_applied = 1;
  h->redraw_needed = 0;
  h->present_force_damage = 0;
  host_toplevel_configure_state(h, 1024, 640, 1, 0, 0);
  CHECK_INT(h->pending_resize, 1, "size configure sets pending_resize");
  CHECK_INT(h->width, 1024, "configure updates width");
  CHECK_INT(h->height, 640, "configure updates height");
  CHECK_INT(h->max_state, 1, "configure records maximized state");
  CHECK_INT(h->window_state_configured, 1,
            "configure marks window state configured");
  CHECK_INT(h->redraw_needed, 1, "resize configure schedules redraw");

  /* Post-map first-expose readiness obeys mapped/buffer/frame-pacing gates;
   * requested maximize/fullscreen must not gate it on a state configure that
   * GNOME may defer until an external expose/workspace switch. */
  memset(h, 0, sizeof(*h));
  h->mapped = 1;
  h->buffers_allocated = 1;
  h->buffers[0].buffer = (struct wl_buffer *)h;
  h->first_expose_pending = 1;
  CHECK_INT(host_first_expose_ready(h), 1, "first-expose ready on free buffer");
  h->frame_pending = HOST_FRAME_INFLIGHT_MAX;
  CHECK_INT(host_first_expose_ready(h), 0,
            "first-expose waits for frame pipeline slot");
  h->frame_pending = 0;
  h->buffers[0].busy = 1;
  h->buffers[1].busy = 1;
  CHECK_INT(host_first_expose_ready(h), 0,
            "first-expose waits for idle shm buffer");
  h->buffers[0].busy = 0;
  h->opt.maximized = 1;
  h->window_state_configured = 0;
  CHECK_INT(host_first_expose_ready(h), 1,
            "maximized first-expose does not wait for state configure");
  h->opt.fullscreen = 1;
  CHECK_INT(host_first_expose_ready(h), 1,
            "fullscreen first-expose does not wait for state configure");
  h->pending_resize = 1;
  CHECK_INT(host_first_expose_ready(h), 0,
            "first-expose defers to pending resize");
  free(h);
}

static const HostTestBufTarget *tb_find(const HostTestBufLayout *lay, int kind) {
  int i;

  for (i = 0; i < lay->n_targets; i++)
    if (lay->targets[i].kind == kind)
      return &lay->targets[i];
  return NULL;
}

static void test_test_buf_helpers(void) {
  HostTestBufLayout lay;
  HostTestBufLayout narrow;
  HostTestBufLayout moved;
  const HostTestBufTarget *t;
  const HostTestBufTarget *m0;
  const HostTestBufTarget *m1;
  Host h;
  int id;
  int colors[TRICH_PALETTE_COUNT];
  HostColor c;
  unsigned char pixels[64 * 64 * 4];
  ShmBuffer b;
  int kind;
  int ink;
  int x;
  int y;

  host_test_buf_layout_build(&lay, 80, 0, 0, 0);
  CHECK_INT(lay.content_cols, 80, "testbuf layout cols");
  CHECK_INT(lay.total_rows, 101, "testbuf layout total rows wide");
  CHECK_INT(lay.swatches_stacked, 0, "testbuf swatches side by side wide");
  CHECK_INT(lay.box_w, 50, "testbuf default box width");
  CHECK_INT(lay.box_h, 4, "testbuf default box height");
  CHECK(lay.n_targets >= 18, "testbuf layout target count");
  t = tb_find(&lay, HOST_TEST_BUF_TARGET_INTRO_SPLIT);
  CHECK(t != NULL, "testbuf intro split target");
  if (t) {
    CHECK_INT(host_test_buf_target_at(&lay, 0, t->row0, t->col0)->kind,
              HOST_TEST_BUF_TARGET_INTRO_SPLIT, "testbuf hit split target");
    CHECK_INT(host_test_buf_target_at(&lay, 1, t->row0 - 1, t->col0)->kind,
              HOST_TEST_BUF_TARGET_INTRO_SPLIT, "testbuf hit scrolled target");
    CHECK(host_test_buf_target_at(&lay, 0, t->row0, t->col1) == NULL,
          "testbuf hit target right edge exclusive");
    CHECK(host_test_buf_target_at(&lay, 0, t->row0 - 1, t->col0) == NULL,
          "testbuf hit above target miss");
  }
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_CIRCLE) != NULL,
        "testbuf circle target");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_RESIZE_HANDLE) != NULL,
        "testbuf resize handle target");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_MOVE_BOX) != NULL,
        "testbuf move target");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_YELL_WORDS_DARK) != NULL,
        "testbuf design yell words targets both panels");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK) != NULL,
        "testbuf design yell button targets");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK) != NULL,
        "testbuf design split control targets");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_ICON_DARK) != NULL,
        "testbuf design dir icon targets");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_NAV_DARK) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK) != NULL,
        "testbuf design dir nav targets");
  CHECK(tb_find(&lay, HOST_TEST_BUF_TARGET_EMBEDDED_PANEL) != NULL &&
            tb_find(&lay, HOST_TEST_BUF_TARGET_EMBEDDED_CODE) != NULL,
        "testbuf embedded targets");
  m0 = tb_find(&lay, HOST_TEST_BUF_TARGET_MOVE_BOX);
  host_test_buf_layout_build(&moved, 80, 0, 0, 1);
  CHECK_INT(moved.move_right, 1, "testbuf move layout right flag");
  m1 = tb_find(&moved, HOST_TEST_BUF_TARGET_MOVE_BOX);
  CHECK(m0 && m1 && m1->col0 > m0->col0,
        "testbuf move target toggles left/right");

  host_test_buf_layout_build(&narrow, 30, 0, 0, 0);
  CHECK_INT(narrow.swatches_stacked, 1, "testbuf narrow stacks swatches");
  CHECK(narrow.total_rows > lay.total_rows, "testbuf narrow taller");
  host_test_buf_layout_build(&narrow, 10, 0, 0, 0);
  CHECK(narrow.total_rows > 0 && narrow.n_targets > 0,
        "testbuf tiny layout builds");
  host_test_buf_box_default(80, &id, &kind);
  CHECK_INT(id, 50, "testbuf box default wide w");
  CHECK_INT(kind, 4, "testbuf box default wide h");
  host_test_buf_box_default(6, &id, &kind);
  CHECK(id >= 1 && kind == 4, "testbuf box default tiny clamps");

  CHECK_STR(host_test_buf_token_name(0), "background",
            "testbuf native palette role 0");
  CHECK_STR(host_test_buf_token_name(8), "text_dim",
            "testbuf native palette role 8");
  CHECK_STR(host_test_buf_token_name(24), "syntax.plain",
            "testbuf native palette role 24");
  CHECK_STR(host_test_buf_token_name(32), "syntax.error",
            "testbuf native palette role 32");
  CHECK_STR(host_test_buf_token_name(-1), "", "testbuf token negative");
  CHECK_STR(host_test_buf_token_name(33), "", "testbuf token out of range");
  memset(&h, 0, sizeof(h));
  {
    static const char *const names[TRICH_PALETTE_COUNT] = {
      "Solarized Dark", "Solarized Light", "Modern Dark", "Modern Light",
      "Gruvbox Dark", "Gruvbox Light", "Catppuccin Mocha",
      "Catppuccin Latte", "Nord Dark", "Nord Light", "Tokyo Night",
      "Tokyo Day", "Kanagawa Wave", "Kanagawa Lotus", "Everforest Dark",
      "Everforest Light"
    };

    for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
      h.palette_id = id;
      CHECK_STR(host_test_buf_theme_name(&h), names[id],
                "testbuf theme display name");
    }
  }

  memset(&h, 0, sizeof(h));
  for (id = 0; id < TRICH_PALETTE_COUNT; id++) {
    const HostPalette *pal;
    int uniq = 0;
    int j;

    h.palette_id = id;
    pal = host_palette(&h);
    CHECK(host_test_buf_token_color(pal, 0).r == pal->background.r &&
              host_test_buf_token_color(pal, 0).g == pal->background.g &&
              host_test_buf_token_color(pal, 0).b == pal->background.b,
          "testbuf role 0 maps background");
    CHECK(host_test_buf_token_color(pal, 9).r == pal->text_emph.r &&
              host_test_buf_token_color(pal, 9).g == pal->text_emph.g &&
              host_test_buf_token_color(pal, 9).b == pal->text_emph.b,
          "testbuf role 9 maps text_emph");
    CHECK(host_test_buf_token_color(pal, 26).r ==
                  pal->syntax[SYN_KEYWORD].r &&
              host_test_buf_token_color(pal, 27).r ==
                  pal->syntax[SYN_STRING].r &&
              host_test_buf_token_color(pal, 24).r ==
                  pal->syntax[SYN_PLAIN].r,
          "testbuf native palette roles map palette syntax");
    CHECK(host_test_buf_token_color(pal, 10).r == pal->cursor.r &&
              host_test_buf_token_color(pal, 5).r == pal->pane_divider.r,
          "testbuf native palette roles map cursor/divider");
    for (j = 0; j < HOST_TEST_BUF_SWATCH_ROWS; j++) {
      HostColor cj = host_test_buf_token_color(pal, j);
      int k;
      int seen = 0;

      for (k = 0; k < j; k++) {
        HostColor ck = host_test_buf_token_color(pal, k);

        if (ck.r == cj.r && ck.g == cj.g && ck.b == cj.b)
          seen = 1;
      }
      if (!seen)
        uniq++;
    }
    colors[id] = uniq;
    CHECK(uniq >= 8, "testbuf swatches distinct across palette");
  }
  for (id = 0; id < TRICH_PALETTE_COUNT; id++)
    CHECK(colors[id] > 0, "testbuf all palettes have swatches");

  CHECK_INT(host_test_buf_parse_picker("#red;", &c), 1,
            "testbuf picker named red");
  CHECK_INT(c.r, 255, "testbuf picker named red r");
  CHECK_INT(c.g, 0, "testbuf picker named red g");
  CHECK_INT(c.b, 0, "testbuf picker named red b");
  CHECK_INT(host_test_buf_parse_picker("#FF0000;", &c), 1,
            "testbuf picker upper hex");
  CHECK_INT(c.r, 255, "testbuf picker upper hex r");
  CHECK_INT(c.g, 0, "testbuf picker upper hex g");
  CHECK_INT(host_test_buf_parse_picker("#ff0000;", &c), 1,
            "testbuf picker lower hex");
  CHECK_INT(c.r, 255, "testbuf picker lower hex r");
  CHECK_INT(host_test_buf_parse_picker("#12345;", &c), 0,
            "testbuf picker rejects short hex");
  CHECK_INT(host_test_buf_parse_picker("#gg0000;", &c), 0,
            "testbuf picker rejects bad hex");

  memset(pixels, 0, sizeof(pixels));
  memset(&b, 0, sizeof(b));
  b.data = pixels;
  b.w = 64;
  b.h = 64;
  b.stride = 64 * 4;
  for (kind = HOST_TEST_BUF_ICON_THINKING_FULL;
       kind <= HOST_TEST_BUF_ICON_RESIZE; kind++) {
    HostColor white = { 255, 255, 255 };
    int outside = 0;

    memset(pixels, 0, sizeof(pixels));
    host_test_buf_draw_icon(&b, kind, 16, 16, 24, 1, white, 10, 10, 50, 50);
    ink = 0;
    for (y = 0; y < b.h; y++) {
      for (x = 0; x < b.w; x++) {
        const unsigned char *p = b.data + (size_t)y * b.stride + (size_t)x * 4;

        if (p[0] || p[1] || p[2]) {
          ink++;
          if (x < 10 || x >= 50 || y < 10 || y >= 50)
            outside++;
        }
      }
    }
    CHECK(ink > 0, "testbuf icon kind draws ink");
    CHECK_INT(outside, 0, "testbuf icon clip respected");
  }

  memset(&h, 0, sizeof(h));
  {
    ServiceViewEntry e;

    memset(&e, 0, sizeof(e));
    e.kind = "builtin";
    e.surface = "test-buf";
    e.has_builtin = 1;
    e.builtin_surface = "test-buf";
    e.title = "Test Buf";
    e.buffer_name = "Test Buf";
    {
      HostModeInfo mi;

      memset(&mi, 0, sizeof(mi));
      host_mode_info_for_entry(&e, &mi);
      CHECK_STR(mi.mode_key, "testbuf", "testbuf modeline mode key");
      CHECK_STR(mi.mode_name, "Test Buf", "testbuf modeline mode name");
      CHECK_INT(host_command_find_name(&h, "test buf") != NULL, 1,
                "test buf command registered");
      CHECK_INT(host_command_find_name(&h, "move") != NULL, 1,
                "move command registered");
      CHECK_STR(host_command_find_name(&h, "test buf")->key, "",
                "test buf command has no default key");
      CHECK_STR(host_command_find_name(&h, "move")->key, "",
                "move command has no default key");
      CHECK_STR(host_command_find_name(&h, "test buf")->description,
                "Open Test Buf rendering test buffer",
                "test buf command description");
    }
  }
}


static void test_hover_tooltip_layout_and_meta_font(void) {
  Host h;
  HostHoverTooltipGeom g;
  uint64_t hidden_hash;
  uint64_t shown_hash;

  memset(&h, 0, sizeof(h));
  h.scale = 1;
  h.opt.size_px = 16;
  CHECK(host_code_meta_font_scale() > 0.89 &&
        host_code_meta_font_scale() < 0.91,
        "Code meta date/model font scale is 0.9 like Bred");
  CHECK_INT(host_code_meta_font_px(&h), 14,
            "Code meta font px at 16px scale1");
  h.scale = 2;
  CHECK_INT(host_code_meta_font_px(&h), 29,
            "Code meta font px at 16px scale2");
  h.scale = 1;
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 800, 400, 0, &g),
            1, "tooltip layout succeeds");
  CHECK_INT(g.visible, 1, "tooltip visible");
  CHECK_STR(g.kind_name, "date", "tooltip kind date");
  CHECK_STR(g.text, "2026-12-26 09:12:34", "tooltip text");
  CHECK_INT(g.border, 1, "tooltip border scale1");
  CHECK_INT(g.pad, 8, "tooltip padding scale1");
  CHECK_INT(g.x0, 0, "tooltip left flush");
  CHECK_INT(g.y0, 363, "tooltip bottom anchored y0");
  CHECK_INT(g.y1, 400, "tooltip bottom anchored y1");
  CHECK_INT(g.x1, 189, "tooltip content width + padding/border");
  CHECK_INT(g.text_x, 9, "tooltip text x");
  CHECK_INT(g.text_y, 372, "tooltip text top y");
  CHECK_INT(g.text_w, 171, "tooltip natural text width");
  CHECK_INT(g.text_h, 19, "tooltip line height");
  CHECK_INT(g.font_px, 16, "tooltip full font px");
  hidden_hash = host_hover_tooltip_scene_hash(
      1469598103934665603ULL, NULL);
  shown_hash = host_hover_tooltip_scene_hash(
      1469598103934665603ULL, &g);
  CHECK(hidden_hash != shown_hash, "tooltip scene hash covers visibility");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      32, 38, 18.0, 2, 800, 400, 0, &g),
            1, "tooltip layout scale2 succeeds");
  CHECK_INT(g.border, 2, "tooltip border scale2");
  CHECK_INT(g.pad, 16, "tooltip padding scale2");
  CHECK_INT(g.x1, 378, "tooltip width scale2");
  CHECK_INT(g.y0, 326, "tooltip y0 scale2");
  CHECK_INT(g.text_x, 18, "tooltip text x scale2");
  CHECK_INT(g.text_y, 344, "tooltip text y scale2");
  CHECK_INT(g.text_w, 342, "tooltip text width scale2");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 100, 400, 0, &g),
            1, "narrow tooltip layout succeeds");
  CHECK_INT(g.x1, 100, "narrow tooltip clamped to window width");
  CHECK_INT(g.text_w, 90, "narrow tooltip text width clipped");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 800, 400, 800, &g),
            1, "right-anchored tooltip layout succeeds");
  CHECK_INT(g.x0, 611, "right-anchored tooltip flush right x0");
  CHECK_INT(g.x1, 800, "right-anchored tooltip flush right x1");
  CHECK_INT(g.y0, 363, "right-anchored tooltip bottom anchored y0");
  CHECK_INT(g.text_x, 620, "right-anchored tooltip text x");
  CHECK_INT(g.text_w, 171, "right-anchored tooltip text width");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 800, 400, 395, &g),
            1, "frame-right tooltip layout succeeds");
  CHECK_INT(g.x0, 206, "frame-right tooltip flush to frame right x0");
  CHECK_INT(g.x1, 395, "frame-right tooltip frame right x1");
  CHECK_INT(g.text_x, 215, "frame-right tooltip text x");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      32, 38, 18.0, 2, 800, 400, 800, &g),
            1, "right-anchored tooltip layout scale2 succeeds");
  CHECK_INT(g.x0, 422, "right-anchored tooltip scale2 x0");
  CHECK_INT(g.x1, 800, "right-anchored tooltip scale2 x1");
  CHECK_INT(g.text_x, 440, "right-anchored tooltip scale2 text x");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 100, 400, 100, &g),
            1, "narrow right-anchored tooltip layout succeeds");
  CHECK_INT(g.x0, 0, "narrow right tooltip clamped to window left");
  CHECK_INT(g.x1, 100, "narrow right tooltip clamped to window right");
  CHECK_INT(host_hover_tooltip_layout("date", "2026-12-26 09:12:34",
                                      16, 19, 9.0, 1, 800, 400, 80, &g),
            1, "frame narrower than tooltip layout succeeds");
  CHECK_INT(g.x0, 0, "narrow frame tooltip clamped left");
  CHECK_INT(g.x1, 80, "narrow frame tooltip kept at frame right");
  CHECK_INT(g.text_w, 70, "narrow frame tooltip text clipped");
  CHECK_INT(host_hover_tooltip_layout("date", "", 16, 19, 9.0, 1,
                                      800, 400, 0, &g),
            0, "empty tooltip text rejected");
}

static void test_code_meta_model_span(void) {
  Host h;
  ServiceViewEntry e;
  ServiceRow r;
  double x0 = 0.0, x1 = 0.0;
  double clipped_x0 = 0.0, clipped_x1 = 0.0;
  char agent[128];

  memset(&h, 0, sizeof(h));
  memset(&e, 0, sizeof(e));
  memset(&r, 0, sizeof(r));
  h.scale = 1;
  h.cell_w = 9.0;
  h.line_h = 19;
  h.opt.size_px = 16;
  e.kind = "external-stream";
  e.surface = "code";
  e.model = "claude-sonnet-4";
  e.variant = "high";
  r.kind = "text-meta";
  r.time = 1700000000000LL;
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            1, "Code metadata model span exists");
  CHECK(x1 - x0 > 160.0 && x1 - x0 < 165.0,
        "Code metadata model span is 0.9x full model+variant width");
  r.model = "gpt-5";
  r.variant = "low";
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            1, "per-message model span exists");
  CHECK(x1 - x0 > 70.0 && x1 - x0 < 75.0,
        "per-message model row overrides live session model label");
  r.model = NULL;
  r.variant = NULL;
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            1, "fallback model span exists");
  e.agent = "planner";
  r.agent = "build";
  CHECK_INT(host_code_meta_agent_text(&e, &r, agent, sizeof(agent)), 1,
            "per-message user-meta agent exists");
  CHECK(strcmp(agent, "build") == 0,
        "per-message user-meta agent overrides live session agent");
  r.agent = NULL;
  CHECK_INT(host_code_meta_agent_text(&e, &r, agent, sizeof(agent)), 1,
            "legacy user-meta agent fallback exists");
  CHECK(strcmp(agent, "planner") == 0,
        "legacy user-meta agent falls back to session agent");
  e.agent = NULL;
  r.agent = NULL;
  CHECK_INT(host_code_meta_agent_text(&e, &r, agent, sizeof(agent)), 0,
            "missing agents use legacy build fallback");
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80,
                                 (int)(x0 + 50.0), 80, 500, 1,
                                 &clipped_x0, &clipped_x1),
            1, "clipped Code metadata model span remains hit-testable");
  CHECK(clipped_x0 == x0 && clipped_x1 > x0 + 49.0 &&
            clipped_x1 <= x0 + 50.0,
        "clipped Code metadata model span stops at text clip edge");
  CHECK_INT(host_code_model_span(&h, &e, &r, "reasoning-meta", 80, 500,
                                 80, 500, 1, &x0, &x1),
            0, "reasoning metadata has no model span");
  CHECK_INT(host_code_model_span(&h, &e, &r, "text", 80, 500,
                                 80, 500, 1, &x0, &x1),
            0, "ordinary transcript row has no model span");
  /* Under-bar status row: centered model span, interactive while busy,
   * clipped to the Code text area, and absent on retry rows. */
  r.kind = "status";
  e.status = "busy";
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            1, "Code status model span exists");
  CHECK(x0 > 199.0 && x0 < 201.0 && x1 > 379.0 && x1 < 381.0,
        "Code status model span is centered in the pane");
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 250, 80, 500, 1,
                                 &clipped_x0, &clipped_x1),
            1, "clipped Code status model span remains hit-testable");
  CHECK(clipped_x0 == x0 && clipped_x1 == 250.0,
        "clipped Code status model span stops at text clip edge");
  e.retry_attempt = 1;
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            0, "retry status row has no model span");
  e.retry_attempt = 0;
  e.model = "";
  CHECK_INT(host_code_model_span(&h, &e, &r, r.kind, 80, 500, 80, 500, 1,
                                 &x0, &x1),
            0, "empty-model status row has no model span");
  e.model = "claude-sonnet-4";
  e.status = NULL;
  r.kind = "text-meta";
  CHECK_INT(host_code_entry_model_switchable(&e), 1,
            "main Code view model label is switchable");
  e.lane = "subagent";
  CHECK_INT(host_code_entry_model_switchable(&e), 0,
            "subagent lane model label stays blocked");
  e.lane = NULL;
  e.surface = "code-subagent";
  CHECK_INT(host_code_entry_model_switchable(&e), 0,
            "code-subagent surface model label stays blocked");
}

static void test_color_glyph_blit(void) {
  Host h;
  ShmBuffer b;
  HostGlyphEntry ge;
  unsigned char data[2 * 4];
  unsigned char bgra[2 * 4];

  memset(&h, 0, sizeof(h));
  memset(&b, 0, sizeof(b));
  memset(&ge, 0, sizeof(ge));
  b.w = 2;
  b.h = 1;
  b.stride = 8;
  b.data = data;
  for (int i = 0; i < 2; i++) {
    data[i * 4 + 0] = 10;
    data[i * 4 + 1] = 20;
    data[i * 4 + 2] = 30;
    data[i * 4 + 3] = 0xff;
  }
  /* Pixel 0: premultiplied BGRA half-transparent (a=128) over opaque bg. */
  bgra[0] = 20;
  bgra[1] = 50;
  bgra[2] = 100;
  bgra[3] = 128;
  /* Pixel 1: fully opaque exact BGRA (a=255). */
  bgra[4] = 7;
  bgra[5] = 8;
  bgra[6] = 9;
  bgra[7] = 255;
  ge.is_color = 1;
  ge.width = 2;
  ge.height = 1;
  ge.bgra = bgra;
  host_blit_color_glyph(&h, &b, &ge, 0, 0, 0, 0, 2, 1, 0);
  CHECK_INT(data[0], 25, "color glyph premul blue channel over bg");
  CHECK_INT(data[1], 60, "color glyph premul green channel over bg");
  CHECK_INT(data[2], 115, "color glyph premul red channel over bg");
  CHECK_INT(data[3], 255, "color glyph output alpha opaque");
  CHECK_INT(data[4], 7, "opaque color glyph blue exact");
  CHECK_INT(data[5], 8, "opaque color glyph green exact");
  CHECK_INT(data[6], 9, "opaque color glyph red exact");
  CHECK_INT(h.ink_pixels, 2, "color glyph ink accounting");
  /* Transparent pixel must leave the destination untouched and un-inked. */
  memset(bgra, 0, sizeof(bgra));
  host_blit_color_glyph(&h, &b, &ge, 0, 0, 0, 0, 2, 1, 0);
  CHECK_INT(data[0], 25, "transparent color glyph leaves bg blue");
  CHECK_INT(h.ink_pixels, 2, "transparent color glyph adds no ink");
}

static void test_seat_caps_transition(void) {
  HostSeatCapsTransition t;

  host_seat_caps_transition(WL_SEAT_CAPABILITY_POINTER |
                                WL_SEAT_CAPABILITY_KEYBOARD |
                                WL_SEAT_CAPABILITY_TOUCH,
                            0, &t);
  CHECK_INT(t.release_pointer, 1, "seat caps release pointer");
  CHECK_INT(t.release_keyboard, 1, "seat caps release keyboard");
  CHECK_INT(t.release_touch, 1, "seat caps release touch");
  CHECK_INT(t.add_pointer, 0, "seat caps no add pointer on remove");
  CHECK_INT(t.add_keyboard, 0, "seat caps no add keyboard on remove");
  CHECK_INT(t.add_touch, 0, "seat caps no add touch on remove");
  host_seat_caps_transition(0, WL_SEAT_CAPABILITY_POINTER |
                                  WL_SEAT_CAPABILITY_KEYBOARD, &t);
  CHECK_INT(t.release_pointer, 0, "seat caps no release pointer on add");
  CHECK_INT(t.add_pointer, 1, "seat caps add pointer");
  CHECK_INT(t.add_keyboard, 1, "seat caps add keyboard");
  CHECK_INT(t.add_touch, 0, "seat caps no add touch");
  host_seat_caps_transition(WL_SEAT_CAPABILITY_POINTER |
                                WL_SEAT_CAPABILITY_KEYBOARD,
                            WL_SEAT_CAPABILITY_KEYBOARD, &t);
  CHECK_INT(t.release_pointer, 1, "seat caps remove pointer only");
  CHECK_INT(t.release_keyboard, 0, "seat caps keep keyboard");
  CHECK_INT(t.add_keyboard, 0, "seat caps no re-add kept keyboard");
  host_seat_caps_transition(WL_SEAT_CAPABILITY_KEYBOARD,
                            WL_SEAT_CAPABILITY_POINTER |
                                WL_SEAT_CAPABILITY_KEYBOARD |
                                WL_SEAT_CAPABILITY_TOUCH, &t);
  CHECK_INT(t.release_keyboard, 0, "seat caps keep existing keyboard");
  CHECK_INT(t.add_pointer, 1, "seat caps add new pointer");
  CHECK_INT(t.add_touch, 1, "seat caps add new touch");
  host_seat_caps_transition(WL_SEAT_CAPABILITY_POINTER,
                            WL_SEAT_CAPABILITY_POINTER, &t);
  CHECK_INT(t.release_pointer || t.release_keyboard || t.release_touch ||
                t.add_pointer || t.add_keyboard || t.add_touch, 0,
            "seat caps unchanged transition empty");
}

static void test_path_short_home(void) {
  char *old = getenv("HOME") ? strdup(getenv("HOME")) : NULL;
  char out[64];

  setenv("HOME", "/home/alice", 1);
  host_path_short_home("/home/alice", out, sizeof(out));
  CHECK_STR(out, "~", "short home exact");
  host_path_short_home("/home/alice/src/app", out, sizeof(out));
  CHECK_STR(out, "~/src/app", "short home child");
  host_path_short_home("/home/alice2/src", out, sizeof(out));
  CHECK_STR(out, "/home/alice2/src", "short home prefix boundary");
  host_path_short_home("/tmp/work", out, sizeof(out));
  CHECK_STR(out, "/tmp/work", "short home outside unchanged");
  if (old) {
    setenv("HOME", old, 1);
    free(old);
  }
  else
    unsetenv("HOME");
}

static void test_processes_home_command(void) {
  char *old = getenv("HOME") ? strdup(getenv("HOME")) : NULL;
  char out[256];

  setenv("HOME", "/home/alice", 1);
  host_processes_shorten_home_command(
      "/home/alice/bin/tool --flag", out, sizeof(out));
  CHECK_STR(out, "~/bin/tool --flag", "top command leading home path");
  host_processes_shorten_home_command(
      "/usr/bin/tool --config=/home/alice/cfg /home/alice/data/x",
      out, sizeof(out));
  CHECK_STR(out, "/usr/bin/tool --config=~/cfg ~/data/x",
            "top command embedded home paths");
  host_processes_shorten_home_command(
      "PATH=/home/alice/bin:/usr/bin", out, sizeof(out));
  CHECK_STR(out, "PATH=~/bin:/usr/bin", "top command path list");
  host_processes_shorten_home_command("/home/alice2/bin/tool", out,
                                      sizeof(out));
  CHECK_STR(out, "/home/alice2/bin/tool",
            "top command home prefix boundary");
  host_processes_shorten_home_command("cat /tmp/home/alice/x", out,
                                      sizeof(out));
  CHECK_STR(out, "cat /tmp/home/alice/x",
            "top command non-leading home path unchanged");
  host_processes_shorten_home_command("/home/alice", out, sizeof(out));
  CHECK_STR(out, "~", "top command exact home path");
  if (old) {
    setenv("HOME", old, 1);
    free(old);
  }
  else
    unsetenv("HOME");
}

static void test_box_drawing_arms(void) {
  unsigned int a = 0;

  CHECK_INT(host_box_drawing_arms(0x2500, &a), 1, "box arms horizontal");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT,
            "box arms horizontal value");
  CHECK_INT(host_box_drawing_arms(0x2502, &a), 1, "box arms vertical");
  CHECK_INT(a, HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN,
            "box arms vertical value");
  CHECK_INT(host_box_drawing_arms(0x250c, &a), 1, "box arms top-left");
  CHECK_INT(a, HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_DOWN,
            "box arms top-left value");
  CHECK_INT(host_box_drawing_arms(0x2510, &a), 1, "box arms top-right");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_DOWN,
            "box arms top-right value");
  CHECK_INT(host_box_drawing_arms(0x2514, &a), 1, "box arms bottom-left");
  CHECK_INT(a, HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP,
            "box arms bottom-left value");
  CHECK_INT(host_box_drawing_arms(0x2518, &a), 1, "box arms bottom-right");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_UP,
            "box arms bottom-right value");
  CHECK_INT(host_box_drawing_arms(0x251c, &a), 1, "box arms tee right");
  CHECK_INT(a, HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN,
            "box arms tee right value");
  CHECK_INT(host_box_drawing_arms(0x2524, &a), 1, "box arms tee left");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_UP | HOST_BOX_ARM_DOWN,
            "box arms tee left value");
  CHECK_INT(host_box_drawing_arms(0x252c, &a), 1, "box arms tee down");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_DOWN,
            "box arms tee down value");
  CHECK_INT(host_box_drawing_arms(0x2534, &a), 1, "box arms tee up");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP,
            "box arms tee up value");
  CHECK_INT(host_box_drawing_arms(0x253c, &a), 1, "box arms cross");
  CHECK_INT(a, HOST_BOX_ARM_LEFT | HOST_BOX_ARM_RIGHT | HOST_BOX_ARM_UP |
                   HOST_BOX_ARM_DOWN,
            "box arms cross value");
  CHECK_INT(host_box_drawing_arms('A', &a), 0, "box arms non-box char");
  CHECK_INT(host_box_drawing_arms(0x2588, &a), 0,
            "box arms block char not mapped");
}

static void test_apt_helpers(void) {
  ServiceViewEntry e;
  char out[256];

  CHECK_INT(host_apt_package_prefix_len("bash - GNU Bourne-Again SHell"), 4,
            "apt package prefix highlighted");
  CHECK_INT(host_apt_package_prefix_len("pkg02 - demo"), 5, "apt package prefix");
  CHECK_INT(host_apt_package_prefix_len("no-dash-here"), 0,
            "apt package prefix requires - separator");
  CHECK_INT(host_apt_package_prefix_len(""), 0, "apt package prefix empty");
  CHECK_INT(host_apt_extract_package("bash - GNU", out, sizeof(out)), 1,
            "apt extract package ok");
  CHECK_STR(out, "bash", "apt extract package value");
  CHECK_INT(host_apt_extract_package("  pkg02 - demo", out, sizeof(out)), 1,
            "apt extract package leading spaces");
  CHECK_STR(out, "pkg02", "apt extract package leading spaces value");
  CHECK_INT(host_apt_extract_package("-oApt::Get=evil", out, sizeof(out)), 0,
            "apt extract package rejects option injection");
  CHECK_INT(host_apt_extract_package("foo;bar - x", out, sizeof(out)), 0,
            "apt extract package rejects shell metachar");
  CHECK_INT(host_apt_extract_package("foo/bar - x", out, sizeof(out)), 0,
            "apt extract package rejects slash");
  CHECK_INT(host_apt_extract_package("..", out, sizeof(out)), 0,
            "apt extract package rejects dotdot");
  CHECK_INT(host_apt_extract_path("  /usr/bin/foo  \r\n", out, sizeof(out)), 1,
            "apt extract path ok");
  CHECK_STR(out, "/usr/bin/foo", "apt extract path trims whitespace");
  CHECK_INT(host_apt_extract_path("bad\x01path", out, sizeof(out)), 0,
            "apt extract path rejects control byte");
  CHECK_INT(host_apt_extract_path("   ", out, sizeof(out)), 0,
            "apt extract path rejects empty");
  memset(&e, 0, sizeof(e));
  e.surface = "apt-search";
  CHECK_INT(host_apt_is_search_surface(&e), 1, "apt search surface predicate");
  CHECK_STR(host_apt_surface(&e), "apt-search", "apt search surface name");
  e.surface = "apt-contents";
  CHECK_INT(host_apt_is_contents_surface(&e), 1, "apt contents surface predicate");
  e.surface = "shell";
  CHECK_INT(host_apt_surface(&e) == NULL, 1, "non-apt surface rejected");
  memset(&e, 0, sizeof(e));
  e.output_kind = "apt-info";
  CHECK_STR(host_apt_surface(&e), "apt-info", "apt output_kind fallback surface");
}

static void test_window_resize_edges(void) {
  Host h;
  uint32_t left = XDG_TOPLEVEL_RESIZE_EDGE_LEFT;
  uint32_t right = XDG_TOPLEVEL_RESIZE_EDGE_RIGHT;
  uint32_t top = XDG_TOPLEVEL_RESIZE_EDGE_TOP;
  uint32_t bottom = XDG_TOPLEVEL_RESIZE_EDGE_BOTTOM;

  memset(&h, 0, sizeof(h));
  h.width = 800;
  h.height = 400;
  CHECK_STR(host_cursor_kind_name(HOST_CURSOR_KIND_RESIZE_NWSE),
            "resize-nwse", "nwse cursor kind name");
  CHECK_STR(host_cursor_kind_name(HOST_CURSOR_KIND_RESIZE_NESW),
            "resize-nesw", "nesw cursor kind name");
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 200.0), (int)left,
            "left edge band");
  CHECK_INT((int)host_window_resize_edges_at(&h, 5.99, 200.0), (int)left,
            "left edge inner boundary");
  CHECK_INT((int)host_window_resize_edges_at(&h, 6.0, 200.0), 0,
            "left edge band ends at 6 logical px");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 200.0), 0,
            "window center has no resize edge");
  CHECK_INT((int)host_window_resize_edges_at(&h, 794.0, 200.0), (int)right,
            "right edge band");
  CHECK_INT((int)host_window_resize_edges_at(&h, 799.0, 200.0), (int)right,
            "right edge outer boundary");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 0.0), (int)top,
            "top edge band");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 5.5), (int)top,
            "top edge inner boundary");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 6.0), 0,
            "top edge band does not steal topbar beyond 6 px");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 394.0), (int)bottom,
            "bottom edge band");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 399.0), (int)bottom,
            "bottom edge outer boundary");
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 0.0),
            (int)(left | top), "top-left corner edges");
  CHECK_INT((int)host_window_resize_edges_at(&h, 799.0, 0.0),
            (int)(right | top), "top-right corner edges");
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 399.0),
            (int)(left | bottom), "bottom-left corner edges");
  CHECK_INT((int)host_window_resize_edges_at(&h, 799.0, 399.0),
            (int)(right | bottom), "bottom-right corner edges");
  CHECK_INT((int)host_window_resize_edges_at(&h, -1.0, 200.0), 0,
            "outside negative x has no edge");
  CHECK_INT((int)host_window_resize_edges_at(&h, 800.0, 200.0), 0,
            "outside width has no edge");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, -0.5), 0,
            "outside negative y has no edge");
  CHECK_INT((int)host_window_resize_edges_at(&h, 400.0, 400.0), 0,
            "outside height has no edge");
  h.max_state = 1;
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 0.0), 0,
            "maximized window has no resize edges");
  h.max_state = 0;
  h.fullscreen_state = 1;
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 0.0), 0,
            "fullscreen window has no resize edges");
  h.fullscreen_state = 0;
  h.width = 0;
  CHECK_INT((int)host_window_resize_edges_at(&h, 0.0, 0.0), 0,
            "zero-size window has no resize edges");
  CHECK_INT((int)host_window_resize_edges_at(NULL, 0.0, 0.0), 0,
            "null host has no resize edges");
}

static void test_ui_tuning_options(void) {
  Host h;
  PJson vals[5];
  const char *names[5] = {
    "ui.chromeIconStroke", "ui.closeXRadius", "ui.scrollbarScale",
    "ui.confirmMessageScale", "ui.confirmButtonScale"
  };
  double want[5] = { 3.0, 7.25, 1.25, 1.5, 0.9 };
  int i;

  memset(&h, 0, sizeof(h));
  for (i = 0; i < 5; i++) {
    memset(&vals[i], 0, sizeof(vals[i]));
    vals[i].kind = PJ_NUM;
    vals[i].num = want[i];
    snprintf(h.options.items[i].name, sizeof(h.options.items[i].name), "%s",
             names[i]);
    h.options.items[i].value = &vals[i];
  }
  h.options.count = 5;
  host_tuning_apply_options(&h);
  CHECK(fabs(host_tuning_chrome_icon_stroke - 3.0) < 1e-9,
        "ui.chromeIconStroke applied");
  CHECK(fabs(host_tuning_close_x_radius - 7.25) < 1e-9,
        "ui.closeXRadius applied");
  CHECK(fabs(host_tuning_scrollbar_scale - 1.25) < 1e-9,
        "ui.scrollbarScale applied");
  CHECK(fabs(host_tuning_confirm_msg_scale - 1.5) < 1e-9,
        "ui.confirmMessageScale applied");
  CHECK(fabs(host_tuning_confirm_btn_scale - 0.9) < 1e-9,
        "ui.confirmButtonScale applied");
  vals[0].num = 999.0;
  vals[1].num = -5.0;
  host_tuning_apply_options(&h);
  CHECK(fabs(host_tuning_chrome_icon_stroke - 8.0) < 1e-9,
        "ui.chromeIconStroke clamps high");
  CHECK(fabs(host_tuning_close_x_radius - 1.0) < 1e-9,
        "ui.closeXRadius clamps low");
  host_tuning_apply_options(NULL);
  CHECK(fabs(host_tuning_chrome_icon_stroke - 2.0) < 1e-9 &&
        fabs(host_tuning_close_x_radius - 5.5) < 1e-9 &&
        fabs(host_tuning_scrollbar_scale - 1.0) < 1e-9 &&
        fabs(host_tuning_confirm_msg_scale - 1.2) < 1e-9 &&
        fabs(host_tuning_confirm_btn_scale - 1.2) < 1e-9,
        "ui tuning resets to defaults");
}

static void test_session_state_glyph(void) {
  ServiceView v;
  ServiceSession s;
  ServiceAttention att;

  memset(&v, 0, sizeof(v));
  memset(&s, 0, sizeof(s));
  s.id = "ses_1";
  s.status = "idle";
  CHECK_STR(host_code_sessions_display_state(&v, &s), "idle",
            "idle session state");
  CHECK_STR(host_code_sessions_state_glyph("idle"), "",
            "idle has no state glyph");
  s.status = "busy";
  CHECK_STR(host_code_sessions_display_state(&v, &s), "running",
            "busy session state maps to running");
  CHECK_STR(host_code_sessions_state_glyph("running"), "\xE2\x97\x8C",
            "running glyph");
  s.status = "done";
  CHECK_STR(host_code_sessions_display_state(&v, &s), "done",
            "done session state");
  CHECK_STR(host_code_sessions_state_glyph("done"), "\xE2\x9C\x94",
            "done glyph");
  s.status = "stopped";
  CHECK_STR(host_code_sessions_state_glyph(
                host_code_sessions_display_state(&v, &s)),
            "\xE2\x96\xAA", "stopped glyph");
  s.status = "error";
  CHECK_STR(host_code_sessions_state_glyph(
                host_code_sessions_display_state(&v, &s)),
            "!", "error glyph");
  s.status = "idle";
  memset(&att, 0, sizeof(att));
  att.kind = "tool-error";
  att.session = "ses_1";
  v.attention = &att;
  v.n_attention = 1;
  CHECK_STR(host_code_sessions_state_glyph(
                host_code_sessions_display_state(&v, &s)),
            "x", "tool-error glyph");
  att.kind = "question";
  CHECK_STR(host_code_sessions_state_glyph(
                host_code_sessions_display_state(&v, &s)),
            "?", "question glyph");
  att.kind = "permission";
  CHECK_STR(host_code_sessions_state_glyph(
                host_code_sessions_display_state(&v, &s)),
            "\xE2\x9A\x91", "permission glyph");
}

static void test_assist_dir_match(void) {
  static Host h;

  memset(&h, 0, sizeof(h));
  snprintf(h.host_file_root, sizeof(h.host_file_root), "%s",
           "/workspace/repo");
  CHECK(host_dir_matches_work(&h, "/workspace/repo/sub",
                              "/workspace/repo/sub"),
        "exact dir matches session work");
  CHECK(host_dir_matches_work(&h, "sub", "/workspace/repo/sub"),
        "relative dir resolves against workspace root");
  CHECK(!host_dir_matches_work(&h, ".", "/workspace/repo/sub"),
        "workspace root does not match sub session work");
  CHECK(host_dir_matches_work(&h, ".", "/workspace/repo"),
        "relative workspace root matches root session work");
  CHECK(host_dir_matches_work(&h, "./", "/workspace/repo/"),
        "trailing slash and ./ normalize before compare");
  CHECK(!host_dir_matches_work(&h, "/workspace/repo",
                               "/workspace/repo/sub"),
        "root does not match nested session work");
  CHECK(!host_dir_matches_work(&h, "/workspace/repo", ""),
        "missing session work never matches");
  CHECK(host_dir_matches_work(&h, "", "/workspace/repo/sub"),
        "missing buffer dir leaves list unfiltered");
}

static void test_display_buffer_bindings(void) {
  static Host h;
  static const char *surfaces[] = {
    "dir", "code", "processes", "markdown", "compare", "docker",
    "docker-details", "man", "describe-key", "ascii", "calendar", "cuts",
    "options", "buffers", "about", "describe", "describe-command",
    "describe-bindings", "messages", "samples", "test-buf", "vc", "service",
    "output", "editable", "core", "search", "attention", "code-sessions"
  };
  static const char *keys[] = { "Home", "A-<", "End", "A->",
                                "A-,", "A-." };
  static const char *cmds[] = { "buffer start", "buffer start",
                                "buffer end", "buffer end",
                                "top of pane", "bottom of pane" };
  size_t s;
  int k;

  memset(&h, 0, sizeof(h));
  for (s = 0; s < sizeof(surfaces) / sizeof(surfaces[0]); s++) {
    HostKeyBindingRow rows[HOST_DESCRIBE_MAX_LINES];
    int total = 0;
    int count = host_key_bindings_collect(&h, surfaces[s], rows,
                                          HOST_DESCRIBE_MAX_LINES, &total);

    CHECK(total > 0, surfaces[s]);
    for (k = 0; k < 6; k++) {
      int i;
      int found = 0;
      int stale = 0;
      const char *surface = surfaces[s];

      (void)surface;
      for (i = 0; i < count; i++) {
        if (strcmp(rows[i].key, keys[k]) != 0)
          continue;
        if (strcmp(rows[i].command, cmds[k]) == 0)
          found++;
        if (k < 4 &&
            (strcmp(rows[i].command, "top of pane") == 0 ||
             strcmp(rows[i].command, "bottom of pane") == 0 ||
             strcmp(rows[i].command, "show details") == 0))
          stale++;
      }
      CHECK_INT(found, 1, keys[k]);
      CHECK_INT(stale, 0, keys[k]);
    }
  }
}

int main(void) {
  test_command_canon();
  test_function_key_names();
  test_display_metrics();
  test_paths_man_actions();
  test_man_pick_helpers();
  test_css_syntax_meta();
  test_escapes_axes();
  test_modeline_label();
  test_modeline_output_status();
  test_builtin_modeline_titles();
  test_output_editable_helpers();
  test_dir_size_format();
  test_active_line_palette();
  test_close_x_glyph_geometry();
  test_close_x_row_color();
  test_modeline_row_fill();
  test_code_modeline_agent_spacing();
  test_modeline_dir_segment_hover();
  test_path_short_home();
  test_processes_home_command();
  test_seat_caps_transition();
  test_window_resize_edges();
  test_hover_tooltip_layout_and_meta_font();
  test_code_meta_model_span();
  test_dir_header_geom();
  test_ppm_writer();
  test_icon_font();
  test_disk_popup_geometry();
  test_context_menu_layout_and_hash();
  test_context_menu_code_at_click();
  test_primary_helpers();
  test_prompt_panel_geom();
  test_process_signal_prompt_title();
  test_quit_prompt_state_isolation();
  test_buffers_row_layout();
  test_buffers_filter_key_status();
  test_describe_key_prompt_status();
  test_message_echo_clear();
  test_docker_helpers();
  test_apt_helpers();
  test_box_drawing_arms();
  test_first_line_mode_detection();
  test_outline_helpers();
  test_scrollbar_geometry();
  test_scrollbar_icon_ink();
  test_ruler_geometry();
  test_column_indicator_geometry();
  test_startup_presentation_state();
  test_utility_ascii_helpers();
  test_calendar_helpers();
  test_topbar_clock();
  test_build_generation_indicator();
  test_cuts_helpers();
  test_spell_helpers();
  test_test_buf_helpers();
  test_color_glyph_blit();
  test_ui_tuning_options();
  test_session_state_glyph();
  test_assist_dir_match();
  test_display_buffer_bindings();
  printf("unit: host in-process checks=%d failures=%d\n", checks, failures);
  return failures == 0 ? 0 : 1;
}
