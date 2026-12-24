/*
 * M7-T26 production tree-sitter syntax engine library (D22).
 *
 * Public C API for syntax/build/libtrich_syntax.a. Wraps the pinned
 * vendored tree-sitter runtime v0.27.3 plus Go v0.25.0, JSON v0.24.8, C
 * v0.24.2, JavaScript v0.25.0, Python v0.25.0, SQL v0.3.9, HTML v0.23.2,
 * XML v0.7.0, Make v1.1.1, CMake v0.7.6 and CSS v0.25.0 grammars. M7-T25 query
 * supplements are baked into the embedded
 * queries deterministically (pinned vendor highlights.scm followed by
 * queries/<lang>.scm via gen_queries.py), so spans match the syntax-pilot
 * engine/harness byte-for-byte for the same input, window and config.
 *
 * Spans are UTF-8 byte/class ranges only; the engine never emits colours or
 * touches fonts/rendering. The host maps classes to theme colours (the M7-T25
 * Solarized palette JSON is copied under palette/) and maps byte offsets
 * through its own line/glyph-cluster path.
 *
 * Threading model:
 *   - Separate trich_syntax_engine instances are independent and may be used
 *     concurrently from different threads. There is no global mutable state.
 *   - A single engine instance is not reentrant: one thread at a time may call
 *     set_text/apply_edit/query_range. engine_cancel() only sets an atomic
 *     cancellation flag and is safe to call from another thread while an
 *     operation is in flight.
 *   - trich_syntax_worker owns an engine and runs operations on one dedicated
 *     pthread; callers submit at most one job, may wait with a timeout, may
 *     cancel, and must free the worker (which cancels/joins) when done.
 */
#ifndef TRICH_SYNTAX_H
#define TRICH_SYNTAX_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define TRICH_SYNTAX_ERROR_MAX 192u

typedef enum {
  TRICH_SYNTAX_LANG_PLAIN = 0,
  TRICH_SYNTAX_LANG_GO,
  TRICH_SYNTAX_LANG_JSON,
  TRICH_SYNTAX_LANG_C,
  TRICH_SYNTAX_LANG_JS,
  TRICH_SYNTAX_LANG_PY,
  TRICH_SYNTAX_LANG_SQL,
  TRICH_SYNTAX_LANG_HTML,
  TRICH_SYNTAX_LANG_XML,
  TRICH_SYNTAX_LANG_MAKE,
  TRICH_SYNTAX_LANG_CMAKE,
  TRICH_SYNTAX_LANG_CSS,
  TRICH_SYNTAX_LANG_COUNT
} trich_syntax_lang;

typedef enum {
  TRICH_SYNTAX_CLASS_PLAIN = 0,
  TRICH_SYNTAX_CLASS_COMMENT,
  TRICH_SYNTAX_CLASS_KEYWORD,
  TRICH_SYNTAX_CLASS_STRING,
  TRICH_SYNTAX_CLASS_NUMBER,
  TRICH_SYNTAX_CLASS_TYPE,
  TRICH_SYNTAX_CLASS_FUNCTION,
  TRICH_SYNTAX_CLASS_VARIABLE,
  TRICH_SYNTAX_CLASS_CONSTANT,
  TRICH_SYNTAX_CLASS_REGEXP,
  TRICH_SYNTAX_CLASS_PREPROCESSOR,
  TRICH_SYNTAX_CLASS_META,
  TRICH_SYNTAX_CLASS_OPERATOR,
  TRICH_SYNTAX_CLASS_ERROR,
  TRICH_SYNTAX_CLASS_COUNT
} trich_syntax_class;

typedef enum {
  TRICH_SYNTAX_STATUS_OK = 0,
  TRICH_SYNTAX_STATUS_DEGRADED,
  TRICH_SYNTAX_STATUS_TIMEOUT,
  TRICH_SYNTAX_STATUS_CANCELLED,
  TRICH_SYNTAX_STATUS_INVALID_ARG,
  TRICH_SYNTAX_STATUS_NO_TEXT,
  TRICH_SYNTAX_STATUS_STALE_REVISION,
  TRICH_SYNTAX_STATUS_NO_MEMORY,
  TRICH_SYNTAX_STATUS_INTERNAL,
  TRICH_SYNTAX_STATUS_IO_ERROR
} trich_syntax_status;

typedef enum {
  TRICH_SYNTAX_STATE_OK = 0,
  TRICH_SYNTAX_STATE_DEGRADED,
  TRICH_SYNTAX_STATE_TRUNCATED,
  TRICH_SYNTAX_STATE_ERROR
} trich_syntax_state;

typedef enum {
  TRICH_SYNTAX_REASON_NONE = 0,
  TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE,
  TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES,
  TRICH_SYNTAX_REASON_MAX_LINE_BYTES,
  TRICH_SYNTAX_REASON_PARSE_FAILED,
  TRICH_SYNTAX_REASON_PARSE_TIMEOUT,
  TRICH_SYNTAX_REASON_QUERY_ERROR,
  TRICH_SYNTAX_REASON_QUERY_TIMEOUT,
  TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT,
  TRICH_SYNTAX_REASON_CAPTURE_CAP,
  TRICH_SYNTAX_REASON_SPAN_CAP,
  TRICH_SYNTAX_REASON_LINE_SPAN_CAP,
  TRICH_SYNTAX_REASON_NO_QUERY,
  TRICH_SYNTAX_REASON_MAX_WINDOWS,
  TRICH_SYNTAX_REASON_CANCELLED,
  TRICH_SYNTAX_REASON_REVISION_MISMATCH
} trich_syntax_reason;

typedef struct {
  uint32_t max_source_bytes; /* 0 = unlimited */
  uint32_t max_line_bytes;   /* 0 = unlimited */
  uint32_t max_captures;     /* 0 = cap all captures (plain fallback) */
  uint32_t max_spans;        /* 0 = truncated empty output */
  uint32_t max_spans_per_line; /* 0 = every non-empty line degraded plain */
  double timeout_ms;         /* 0 = disabled */
  uint32_t max_windows;      /* per revision; 0 = unlimited */
} trich_syntax_config;

void trich_syntax_config_init(trich_syntax_config *config);

typedef struct {
  uint32_t start_byte;
  uint32_t end_byte;
  uint32_t line; /* 1-based line number in the source */
  uint8_t cls;   /* trich_syntax_class */
} trich_syntax_span;

typedef struct {
  uint32_t captures_seen;
  uint32_t captures_accepted;
  uint32_t captures_filtered;
  uint32_t matches_filtered;
  uint32_t predicates_evaluated;
  uint32_t predicates_total;
  uint32_t predicates_unsupported;
  uint32_t zero_length_captures;
  uint32_t captures_capped;
  uint32_t unknown_capture_names;
  uint32_t overlapping_captures;
  uint32_t nested_captures;
  uint32_t equal_span_captures;
  uint32_t overlap_segments;
  uint32_t lines_degraded;
  uint32_t spans_truncated;
  uint32_t token_spans;
  uint32_t lines_with_spans;
  uint64_t overlap_bytes;
  uint64_t covered_bytes;
  uint64_t line_bytes;
  uint64_t non_plain_bytes;
  uint64_t plain_bytes;
  double span_coverage_pct;
  double token_coverage_pct;
  uint32_t span_class_counts[ TRICH_SYNTAX_CLASS_COUNT ];
  uint64_t span_class_bytes[ TRICH_SYNTAX_CLASS_COUNT ];
} trich_syntax_stats;

typedef struct {
  trich_syntax_span *items;
  size_t count;
  uint64_t revision;
  uint32_t window_start;
  uint32_t window_end;
  trich_syntax_status status;
  trich_syntax_state state;
  trich_syntax_reason reason;
  char error[ TRICH_SYNTAX_ERROR_MAX ];
  double elapsed_ms;
  double parse_ms;
  double query_ms;
  double normalize_ms;
  trich_syntax_stats stats;
} trich_syntax_spans;

void trich_syntax_spans_init(trich_syntax_spans *spans);
void trich_syntax_spans_free(trich_syntax_spans *spans);

typedef struct {
  uint32_t start_byte;
  uint32_t old_end_byte;
  uint32_t new_end_byte;
  uint32_t start_row;
  uint32_t start_col;
  uint32_t old_end_row;
  uint32_t old_end_col;
  uint32_t new_end_row;
  uint32_t new_end_col;
  const void *replacement;
  size_t replacement_len;
} trich_syntax_edit;

typedef struct {
  uint32_t start_byte;
  uint32_t end_byte;
  uint32_t start_row;
  uint32_t start_col;
  uint32_t end_row;
  uint32_t end_col;
} trich_syntax_range;

typedef struct {
  trich_syntax_range *ranges;
  size_t count;
  uint64_t revision;
} trich_syntax_changes;

void trich_syntax_changes_init(trich_syntax_changes *changes);
void trich_syntax_changes_free(trich_syntax_changes *changes);

/* Fill a trich_syntax_edit using the old text and replacement bytes, computing
 * new_end_byte and all TSPoint coordinates (0-based row/byte column). Returns
 * 0 on success, -1 on invalid arguments/overflow. */
int trich_syntax_edit_init(trich_syntax_edit *edit,
                          const void *old_data, size_t old_len,
                          uint32_t start_byte, uint32_t old_end_byte,
                          const void *replacement, size_t replacement_len);
void trich_syntax_point_for_offset(const void *data, size_t len, uint32_t offset,
                                  uint32_t *row, uint32_t *col);

/* Language registry / detection. Unknown names/extensions map to PLAIN. */
const char *trich_syntax_language_name(trich_syntax_lang lang);
trich_syntax_lang trich_syntax_language_from_name(const char *name);
trich_syntax_lang trich_syntax_detect_language(const char *path);
int trich_syntax_language_supported(trich_syntax_lang lang);

const char *trich_syntax_class_name(trich_syntax_class cls);
const char *trich_syntax_status_name(trich_syntax_status status);
const char *trich_syntax_state_name(trich_syntax_state state);
const char *trich_syntax_reason_name(trich_syntax_reason reason);

typedef struct trich_syntax_engine trich_syntax_engine;

trich_syntax_engine *trich_syntax_engine_new(const trich_syntax_config *config);
void trich_syntax_engine_free(trich_syntax_engine *engine);

/* Copies config into the instance. Safe to call between operations; size caps
 * apply to the next set_text/edit, query caps apply immediately. */
int trich_syntax_engine_set_config(trich_syntax_engine *engine,
                                  const trich_syntax_config *config);
const trich_syntax_config *trich_syntax_engine_get_config(const trich_syntax_engine *engine);

/* Thread-safe cancellation flag for the current in-flight operation. */
void trich_syntax_engine_cancel(trich_syntax_engine *engine);

/* Replace the buffer (revision increments, windows reset) and parse it with
 * the configured deadline. Parsing recovers broken syntax (root_has_error is
 * exposed via trich_syntax_engine_root_has_error). Returns OK, DEGRADED
 * (plain/caps/unsupported), TIMEOUT or CANCELLED. */
trich_syntax_status trich_syntax_set_text(trich_syntax_engine *engine,
                                        const void *data, size_t len,
                                        trich_syntax_lang lang);

/* Apply an incremental replacement [start_byte, old_end_byte) -> replacement,
 * edit the old tree with TSInputEdit, reparse with the old tree and return
 * changed ranges relative to the new text. Revision increments. */
trich_syntax_status trich_syntax_apply_edit(trich_syntax_engine *engine,
                                          const trich_syntax_edit *edit,
                                          trich_syntax_changes *out_changes);

/* Query a clipped/snapped byte window [start_byte, end_byte). expected_revision
 * 0 means current revision. Output is always dense non-overlapping per-line
 * spans clipped to out->window_start/window_end, or deterministic plain
 * fallback + status/state/reason/error when degraded/truncated/timed out.
 * `out` must be initialized (trich_syntax_spans_init or zeroed). */
trich_syntax_status trich_syntax_query_range(trich_syntax_engine *engine,
                                           uint32_t start_byte, uint32_t end_byte,
                                           uint64_t expected_revision,
                                           trich_syntax_spans *out);

uint64_t trich_syntax_engine_revision(const trich_syntax_engine *engine);
size_t trich_syntax_engine_length(const trich_syntax_engine *engine);
trich_syntax_lang trich_syntax_engine_language(const trich_syntax_engine *engine);
int trich_syntax_engine_root_has_error(const trich_syntax_engine *engine);
uint32_t trich_syntax_engine_window_count(const trich_syntax_engine *engine);
trich_syntax_status trich_syntax_engine_last_status(const trich_syntax_engine *engine);
trich_syntax_state trich_syntax_engine_last_state(const trich_syntax_engine *engine);
trich_syntax_reason trich_syntax_engine_last_reason(const trich_syntax_engine *engine);
const char *trich_syntax_engine_last_error(const trich_syntax_engine *engine);

/* Optional pthread worker helper: one engine, one in-flight job, bounded
 * lifecycle (submit rejects while busy; free cancels and joins). */
typedef struct trich_syntax_worker trich_syntax_worker;

typedef struct {
  trich_syntax_spans spans;
  size_t changed_range_count;
  uint64_t changed_bytes;
} trich_syntax_worker_result;

void trich_syntax_worker_result_init(trich_syntax_worker_result *result);
void trich_syntax_worker_result_free(trich_syntax_worker_result *result);

trich_syntax_worker *trich_syntax_worker_new(const trich_syntax_config *config);
void trich_syntax_worker_free(trich_syntax_worker *worker);

/* Submit copies the input bytes; returns 0 on success, -1 if busy/invalid. */
int trich_syntax_worker_set_text(trich_syntax_worker *worker,
                                const void *data, size_t len,
                                trich_syntax_lang lang,
                                uint32_t range_start, uint32_t range_end);
int trich_syntax_worker_apply_edit(trich_syntax_worker *worker,
                                  const trich_syntax_edit *edit,
                                  uint32_t range_start, uint32_t range_end);

/* Wait up to timeout_ms for the in-flight job. Returns 0 if result copied out
 * (caller frees with trich_syntax_worker_result_free), 1 if still running and
 * timeout expired, -1 if no job/invalid. */
int trich_syntax_worker_wait(trich_syntax_worker *worker, uint32_t timeout_ms,
                            trich_syntax_worker_result *out);
int trich_syntax_worker_cancel(trich_syntax_worker *worker);
int trich_syntax_worker_busy(trich_syntax_worker *worker);

#ifdef __cplusplus
}
#endif

#endif /* TRICH_SYNTAX_H */
