/* Built-in top/processes surface host rendering, pointer handling and action
 * helpers (PROCESSES.md Stage 2). Pure presentation/client state: process data
 * comes from the context service and is never persisted or logged. */
#ifndef TRICH_HOST_PROCESSES_H
#define TRICH_HOST_PROCESSES_H

#include <stdint.h>

#include "service-client.h"

struct Host;
struct ShmBuffer;

#define HOST_PROCESSES_HEADER_ROWS 2
/* Todo 063 bounded, ephemeral host-only detail/log overlays (never persisted
 * to restore/logs/traces/bench). */
#define HOST_PROCESS_DETAIL_MAX_LINES 96
#define HOST_PROCESS_DETAIL_LINE_CAP 256
#define HOST_PROCESS_LOG_MAX_LINES 128
#define HOST_PROCESS_LOG_LINE_CAP 240
#define HOST_PROCESS_LOG_READ_BYTES 32768
#define HOST_PROCESS_COPY_MAX_BYTES 4800
/* Bounded top filter prompt history (persisted per profile in hist.json). */
#define HOST_PROCESS_FILTER_HISTORY_MAX 16
#define HOST_PROCESS_FILTER_TEXT_CAP 160

int host_processes_header_rows(const ServiceProcesses *p);
/* Scrollable process-table viewport below the fixed summary/column header
 * rows (todo 120 follow-up): vertical scrollbar geometry and hit-testing span
 * only these rows, adapting to 1/m summary-line toggles. */
int host_processes_table_rows(const ServiceProcesses *p, int content_rows);
int host_processes_table_y0(const ServiceProcesses *p, int content_y0,
                            int line_h);
int host_processes_entry(const ServiceViewEntry *e);
/* Display-only COMMAND-cell shortening: HOME-prefixed path arguments become
 * "~/..." (raw service cmdline/redaction payload is unchanged). */
void host_processes_shorten_home_command(const char *raw, char *out,
                                         size_t cap);
/* Natural display width of the rendered top table (COMMAND sized to longest
 * visible command) for horizontal scroll clamping/scrollbar geometry. */
int host_processes_content_cols(const struct Host *h,
                                const ServiceViewEntry *e);
/* Apply an effective top.intervalMs option change to the attached service's
 * live sampler. Host-only options stay presentation state; this one mirrors
 * the configured profile value so changes take effect without a restart. */
int host_processes_set_interval(struct Host *h, int ms, const char *source);

/* Custom pane renderer: summary header + sortable column header + windowed
 * table rows with cursor highlight. Respects content rectangles/theme/font. */
void host_processes_draw_pane(struct Host *h, struct ShmBuffer *b,
                              const ServiceViewEntry *ae,
                              const ServicePane *p,
                              int x0, int y0, int x1, int y1,
                              int content_y0, int content_rows,
                              int text_x0, int text_x1, int scroll_x,
                              int focused);

/* Cursor hit predicate for a processes pane row or sortable header column. */
int host_processes_cursor_hit_at(struct Host *h, const ServiceViewEntry *ae,
                                 const ServicePane *p, int cell_row,
                                 int logical_col);

/* Pointer click inside a processes pane: header row 1 sorts by the clicked
 * column; table rows select the clicked row via the processes service op. */
int host_processes_click(struct Host *h, const ServiceViewEntry *ae,
                         const ServicePane *p, int cell_row,
                         int logical_col, int click_type, const char *source);

/* Service action helpers (source is window/command/prompt/script). */
int host_processes_move(struct Host *h, int delta, const char *source);
int host_processes_sort(struct Host *h, const char *key, const char *direction,
                        int toggle, int has_toggle, const char *source);
int host_processes_toggle_command(struct Host *h, const char *mode,
                                  const char *source);
int host_processes_toggle_cpu_lines(struct Host *h, int visible,
                                    int has_visible, const char *source);
int host_processes_toggle_mem_lines(struct Host *h, int visible,
                                    int has_visible, const char *source);
int host_processes_toggle_tree(struct Host *h, int visible,
                               int has_visible, const char *source);
/* Toggle process-table sampling pause/resume: paused 0/1 with has_paused=0
 * flips the current state; S key and `top toggle pause` command. */
int host_processes_toggle_pause(struct Host *h, int paused, int has_paused,
                                const char *source);
/* Window-only toggle for the four attribution columns (default hidden).
 * visible: 0=hide, 1=show; has_visible=0 flips current state. */
int host_processes_toggle_attribution(struct Host *h, int visible,
                                      int has_visible, const char *source);
/* Focused processes/top keymap: `/` opens an empty top-filter prompt (Enter
 * submits empty value and clears the filter; same as `top filter`); `c`
 * toggles full command line vs short comm; `T` toggles attribution columns;
 * uppercase `M`/`P`
 * sort directly by memory/CPU; `1`
 * toggles per-CPU
 * %Cpu lines (aggregate fallback); `m` toggles the two MiB Mem/MiB Swap lines;
 * `t` toggles process tree hierarchy ordering/indentation;
 * `S` pauses or resumes automatic process-table sampling;
 * `k` opens the signal prompt (default 15) for the selected row;
 * `n`/`p` select the next/previous process row (cursor/selection move);
 * `g` and `Space` refresh the process table now (same as `top refresh`);
 * `PageDown`/`C-v` page down and `Backspace`/`PageUp`/`A-v` page up (detail/log
 * overlays keep their local Space/Backspace scrolling);
 * Dir-style `s` pending prefix with `s m` (mem_pct) and `s p` (cpu_pct) sort
 * chords. Same-field repeats pass toggle:true so the service flips asc/desc;
 * switching fields uses the service default direction. Unbound `s <x>`
 * chords show the empty-key shrug like Dir. Returns 1 when tok is consumed on
 * the processes surface. */
int host_processes_key(struct Host *h, const ServiceViewEntry *e,
                       const char *tok, const char *source);
int host_processes_pane_edge(struct Host *h, const ServiceViewEntry *e,
                             int bottom, const char *source);
int host_processes_filter(struct Host *h, const char *value,
                          const char *view_id, const char *source);
void host_processes_filter_history_add(struct Host *h, const char *value);
void host_processes_filter_history_recall(struct Host *h, int dir);
/* Todo 064 effective top.* profile options (hidden columns / units) synced
 * from the window's Options buffer into host render state; never persisted. */
void host_processes_options_sync(struct Host *h);
int host_processes_clear_filter(struct Host *h, const char *source);
int host_processes_refresh(struct Host *h, const char *source);
int host_processes_tick(struct Host *h, const char *source);
int host_processes_select(struct Host *h, int row, int has_row,
                          const char *row_id, int has_row_id,
                          const char *source);
int host_processes_close(struct Host *h, const char *source);
int host_processes_open(struct Host *h, const char *open_in,
                        const char *orientation, const char *source);

/* Todo 063 read-only detail overlay and owner-approved safe actions. */
int host_processes_actions_granted(const struct Host *h);
int host_processes_copy(struct Host *h, const char *what, const char *source);
int host_processes_detail_toggle(struct Host *h, const char *source);
int host_processes_detail_close(struct Host *h, const char *source);
int host_processes_detail_scroll(struct Host *h, int delta, const char *source);
int host_processes_request_focus_session(struct Host *h, const char *source);
int host_processes_request_open_log(struct Host *h, const char *source);
/* Owner-requested `k` / top signal prompt: asks for signal 1..64 with
 * placeholder 15 (empty Enter uses the placeholder); signals the selected row
 * (pid+starttime revalidated locally and again in the service against real /proc). */
int host_processes_request_signal(struct Host *h, const char *initial_signal,
                                  const char *source);
int host_processes_signal_submit(struct Host *h, const char *text,
                                 const char *source);
int host_processes_log_close(struct Host *h, const char *source);
int host_processes_log_scroll(struct Host *h, int delta, const char *source);
int host_processes_confirm_kind(const char *kind);
int host_processes_confirm_submit(struct Host *h, const char *kind, const char *source);
void host_processes_confirm_cancel(struct Host *h, const char *kind, int choice,
                                   const char *source);
void host_processes_action_reset(struct Host *h);
int host_processes_overlay_active(const struct Host *h);

/* Compact visual fingerprint covering every rendered processes field/row so
 * the host redraws on samples without logging or persisting process data. */
uint64_t host_processes_visual_sig(const ServiceViewEntry *e);

#endif
