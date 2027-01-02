/* Todo 131/220 + GAP-09 host-local utility buffers: Describe Key + ASCII
 * table + Calendar + Cuts.
 *
 * These are pane-local, read-only host overlays layered over the current
 * pane's view. They are intentionally host-only (no service builtin record,
 * no context/frame/restore mutation, no seq bump, no command execution and
 * no file/service mutation). Describe Key `s` maps to Bred's `source`
 * command: open the described command's truthful source file/line when source
 * metadata exists, otherwise a safe no-op/status. ASCII is Bred's static
 * 0..127 code chart with default/verbose columns and reusable singleton
 * buffer state. Calendar is Bred's static three-month / full-year (y/3)
 * read-only calendar with today highlighting and a reusable transient
 * overlay (like ASCII/Describe Key; not persisted/restored). Cuts renders the
 * shared kill ring as bounded Bred-like multi-line blocks (newlines/tabs/empty
 * lines preserved, ellipsis markers for bounded truncation) with pointer hit
 * regions for every visible line of each block. All rendered/logged text is
 * UTF-8-safe and control-free; cut contents are never logged. */
#ifndef TRICH_HOST_UTILITY_VIEWS_H
#define TRICH_HOST_UTILITY_VIEWS_H

#include <stddef.h>

struct Host;
struct HostCommand;
struct ShmBuffer;
#include "service-client.h"

#define HOST_UTILITY_MAX_LINES 160
#define HOST_UTILITY_LINE_CAP 640
#define HOST_UTILITY_PANE_CAP 96
#define HOST_UTILITY_VIEW_CAP 160
#define HOST_UTILITY_KEY_CAP 192
#define HOST_UTILITY_COMMAND_CAP 256
#define HOST_UTILITY_DESC_CAP 512
#define HOST_UTILITY_META_CAP 96
#define HOST_UTILITY_SOURCE_CAP 160
#define HOST_UTILITY_SYMBOL_CAP 96
#define HOST_UTILITY_STATUS_CAP 192

#define HOST_UTILITY_KIND_DESCRIBE_KEY 1
#define HOST_UTILITY_KIND_ASCII 2
#define HOST_UTILITY_KIND_CALENDAR 3
#define HOST_UTILITY_KIND_CUTS 4

#define HOST_CUTS_MAX_ENTRIES 32
#define HOST_CUTS_TEXT_CAP 512
/* Bounded per-cut multi-line rendering: each entry keeps at most
 * HOST_CUTS_MAX_LINES display lines of HOST_CUTS_LINE_CAP bytes, and at most
 * HOST_CUTS_PREVIEW_BYTES input bytes are scanned. Newlines split lines, tabs
 * expand to 8-column stops, empty lines are preserved, and any source/input/
 * line/line-count truncation is marked with a trailing ellipsis or a final
 * ellipsis-only line. */
#define HOST_CUTS_MAX_LINES 12
#define HOST_CUTS_LINE_CAP 192
#define HOST_CUTS_PREVIEW_BYTES 2048
#define HOST_CUTS_MAX_ROWS \
  (HOST_CUTS_MAX_ENTRIES * (HOST_CUTS_MAX_LINES + 1))

typedef struct {
  char lines[HOST_CUTS_MAX_LINES][HOST_CUTS_LINE_CAP];
  int n_lines;
  int bytes;
  int truncated;
} HostCutsEntry;

typedef struct {
  int active;
  int initialized;
  int scroll;
  int selection;
  int generation;
  int suppress_close;
  int count;
  int total_bytes;
  int truncated;
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane;
  HostCutsEntry entries[HOST_CUTS_MAX_ENTRIES];
} HostCutsView;

typedef struct {
  int active;
  int initialized;
  int scroll;
  int last_lines;
  int suppress_close;
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane;
  char key[HOST_UTILITY_KEY_CAP];
  char command[HOST_UTILITY_COMMAND_CAP];
  char description[HOST_UTILITY_DESC_CAP];
  char context[32];
  char mode[32];
  char surface[HOST_UTILITY_META_CAP];
  int found;
  char source_file[HOST_UTILITY_SOURCE_CAP];
  int source_line; /* 0 = truthful line unavailable */
  char source_symbol[HOST_UTILITY_SYMBOL_CAP];
  char action_status[HOST_UTILITY_STATUS_CAP];
} HostDescribeKeyView;

typedef struct {
  int active;
  int initialized;
  int verbose;
  int scroll;
  int last_lines;
  int suppress_close;
  int generation;
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane;
} HostAsciiView;

/* Pure Gregorian calendar month description (month 0..11; first_weekday is
 * Monday-first: 0=Mon .. 6=Sun). Shared by draw/log/metrics/unit tests. */
typedef struct {
  int year;
  int month;
  int days;
  int first_weekday;
  int rows;
} HostCalendarMonth;

typedef struct {
  int active;
  int initialized;
  int full; /* 0 = three months (prev/current/next), 1 = all 12 months */
  int scroll;
  int last_lines;
  int suppress_close;
  int generation;
  int year;
  int month; /* 0..11 */
  int day;   /* 1..31 */
  char date_source[16]; /* local | env */
  int env_override;     /* 0 none, 1 valid, 2 invalid */
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane;
} HostCalendarView;

/* Surface predicates / visibility. */
int host_describe_key_view_active(const struct Host *h);
int host_ascii_view_active(const struct Host *h);
int host_calendar_view_active(const struct Host *h);
int host_utility_active_kind(const struct Host *h);
const char *host_utility_kind_name(int kind);
int host_utility_on_active_pane(const struct Host *h);
int host_utility_modal_active(const struct Host *h);
int host_utility_view_visible_on_pane(const struct Host *h,
                                      const ServicePane *p);

/* Describe Key view lifecycle / actions. */
void host_describe_key_view_update(struct Host *h, const char *key,
                                   const struct HostCommand *cmd,
                                   const char *surface,
                                   const char *context,
                                   const char *source);
int host_describe_key_view_source(struct Host *h, const char *source);
int host_describe_key_view_key(struct Host *h, const char *seq);
int host_describe_key_view_page_key(struct Host *h, const char *seq,
                                    const char *source);
int host_describe_key_view_scroll_by(struct Host *h, int delta,
                                     const char *source);
int host_describe_key_view_refresh(struct Host *h, const char *source);
int host_describe_key_view_script(struct Host *h, char *rest);

/* ASCII view lifecycle / actions. */
int host_ascii_view_open(struct Host *h, const char *source);
int host_ascii_view_toggle_verbose(struct Host *h, const char *source);
int host_ascii_view_refresh(struct Host *h, const char *source);
int host_ascii_view_scroll_by(struct Host *h, int delta,
                              const char *source);
int host_ascii_view_page_key(struct Host *h, const char *seq,
                             const char *source);
int host_ascii_view_key(struct Host *h, const char *seq);
int host_ascii_view_script(struct Host *h, char *rest);

/* Calendar view lifecycle / actions. */
int host_calendar_view_open(struct Host *h, const char *source);
int host_calendar_view_year(struct Host *h, const char *source);
int host_calendar_view_three(struct Host *h, const char *source);
int host_calendar_view_refresh(struct Host *h, const char *source);
int host_calendar_view_scroll_by(struct Host *h, int delta,
                                 const char *source);
int host_calendar_view_page_key(struct Host *h, const char *seq,
                                const char *source);
int host_calendar_view_key(struct Host *h, const char *seq);
int host_calendar_view_script(struct Host *h, char *rest);

/* Cuts (kill-ring list) view lifecycle / actions. */
int host_cuts_view_open(struct Host *h, const char *source);
int host_cuts_view_refresh(struct Host *h, const char *source);
int host_cuts_view_insert(struct Host *h, const char *source, int index);
int host_cuts_view_select(struct Host *h, int index, const char *source);
int host_cuts_view_scroll_by(struct Host *h, int delta,
                             const char *source);
int host_cuts_view_page_key(struct Host *h, const char *seq,
                            const char *source);
int host_cuts_view_key(struct Host *h, const char *seq);
int host_cuts_view_pane_edge(struct Host *h, int bottom, const char *source);
int host_cuts_view_script(struct Host *h, char *rest);
int host_cuts_view_active(const struct Host *h);
int host_cuts_hit_at(const struct Host *h, double lx, double ly,
                     int *out_index);
int host_cuts_pointer_click(struct Host *h, double lx, double ly);
/* Pure safe multi-line formatter for a cut block (covered by host unit
 * tests). Returns the number of lines (>=1) and sets *out_truncated when the
 * source, input cap, a line cap, or the line count truncated the cut. */
int host_cuts_format_lines(const char *raw, size_t len, int source_trunc,
                           char lines[][HOST_CUTS_LINE_CAP], int max_lines,
                           int *out_truncated);
/* Legacy pure safe one-line formatter (kept for API/unit-test compatibility). */
void host_cuts_format_display(const char *raw, size_t len, int source_trunc,
                              char *out, size_t cap, int *out_truncated);

/* Shared close/bury helpers for local overlays. */
void host_utility_close_ui(struct Host *h, int kind, const char *source,
                           const char *action);
int host_utility_close_active(struct Host *h, const char *source,
                              const char *action);
int host_utility_close_for_pane(struct Host *h, const ServicePane *p,
                                const char *source, const char *action);
int host_utility_close_for_view(struct Host *h, const char *view_id,
                                const char *source, const char *action);
int host_utility_close_for_pane_id(struct Host *h, const char *pane_id,
                                   const char *source, const char *action);

/* Status/rendering/modeline hooks. */
int host_utility_status_text(struct Host *h, char *out, size_t cap,
                             int log_safe);
const char *host_utility_modeline_label(const struct Host *h,
                                        const ServicePane *p);
int host_utility_draw_pane(struct Host *h, struct ShmBuffer *b,
                           const ServicePane *p, int x0, int y0,
                           int x1, int y1, int content_y0, int content_rows);
void host_utility_draw_core(struct Host *h, struct ShmBuffer *b);
int host_utility_pane_metrics(const struct Host *h, const ServicePane *p,
                              int *total_out, int *scroll_out);
int host_utility_pane_scroll_to(struct Host *h, const ServicePane *p,
                                int y, const char *source);

/* Pure ASCII table helpers (covered by host unit tests). */
void host_ascii_char_acro(int code, char *out, size_t cap);
void host_ascii_char_ctrl(int code, char *out, size_t cap);
void host_ascii_char_spec(int code, char *out, size_t cap);
void host_ascii_char_long(int code, char *out, size_t cap);
void host_ascii_binary(int code, char *out, size_t cap);
int host_ascii_groups_per_row(int verbose, int avail_cols);
void host_ascii_row_text(int verbose, int row, int groups_per_row,
                         int block, char *out, size_t cap);
void host_ascii_header_text(int verbose, int groups_per_row, int block,
                            char *out, size_t cap);

/* Pure Calendar helpers (covered by host unit tests). */
int host_calendar_is_leap_year(int year);
int host_calendar_days_in_month(int year, int month);
int host_calendar_first_weekday(int year, int month);
const char *host_calendar_month_name(int month);
int host_calendar_month_list(int year, int month, int full,
                             HostCalendarMonth *out, int max);
int host_calendar_parse_date(const char *text, int *year, int *month,
                             int *day);
int host_calendar_resolve_date(int *year, int *month, int *day,
                               char *source, size_t source_cap,
                               int *env_override);
int host_calendar_weekday(int year, int month, int day);

#endif
