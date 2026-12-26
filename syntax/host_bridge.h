/*
 * M7-T27 host syntax bridge (async, bounded, revision/window-aware) for
 * syntax/build/libtrich_syntax.a.
 *
 * The bridge is the host-facing service M7-T18 links.  It wraps one
 * trich_syntax_engine plus one dedicated pthread, accepts full-document
 * (small) or active-window line snippets, coalesces rapid updates to the
 * latest request, drops stale revision results, enforces timeout/cancel and
 * window caps, and returns dense per-line spans mapped back to global
 * line numbers.  Spans are theme-independent (classes only); palette lookup
 * for the 14 M7-T25 Solarized classes is exposed separately.
 *
 * Ownership/lifetime:
 *   - One bridge serves one active doc/view at a time.  Create one bridge per
 *     buffer/view; separate bridges are independent and thread-safe.  A
 *     request for a different doc_key supersedes the previous doc (latest
 *     wins); results always carry doc_key/revision so a host can ignore old
 *     ones.  Use one bridge per buffer for multi-buffer hosts.
 *   - The bridge copies request bytes; callers may free inputs after
 *     trich_host_submit returns.
 *   - Result spans are allocated in the caller's trich_host_result; free with
 *     trich_host_result_free.  Poll/take fill the caller's result.
 *   - trich_host_free cancels any queued/running work, joins the worker and
 *     frees the engine/cache with no leaked thread or spans.
 *
 * Request invariants:
 *   - doc_key is required and must be 1..TRICH_HOST_DOC_KEY_MAX-1 bytes.
 *   - language overrides filename.  `go`/`golang`, `json`, `c`,
 *     `js`/`javascript`, `py`/`python`, `sql`, `html`, `xml`,
 *     `make`/`makefile`, `cmake`, `css`/`stylesheet` (plus filename detection
 *     for `.go`, `.json`, `.c`/`.h`, `.js`/`.jsx`/`.mjs`/`.cjs`/`.ts`, `.py`/`.pyw`,
 *     `.sql`, `.html`/`.htm`/`.xhtml`, `.xml`/`.xsl`/`.xslt`/`.xsd`/`.svg`/`.rss`/
 *     `.atom`/`.plist`/`.csproj`/`.vcxproj`/`.props`/`.targets`, Make
 *     basenames `Makefile`/`GNUmakefile`/`makefile`/`BSDmakefile` and
 *     `.mk`/`.mak`/`.make`, CMake basename `CMakeLists.txt` and
 *     `.cmake`/`*.cmake.in`, and `.css`) are resolved; the allowlist in
 *     trich_host_config can disable any of Go/JSON/C/JS/Py/SQL/HTML/XML/Make/
 *     CMake/CSS. Any unsupported/absent hint yields a FALLBACK result, never
 *     spans.
 *   - `lines` (count line_count) are line contents WITHOUT newline bytes.
 *     They are joined with single '\n' bytes into the snippet parsed by
 *     trich_syntax.  Embedded '\n' in a line is rejected (-1).
 *   - If `lines` is NULL, `text`/`text_len` is used verbatim as the snippet
 *     (full document bytes, or a window's already-joined text).  For text
 *     mode line boundaries are the '\n' bytes; empty text has 0 lines.
 *   - global_start_line is the 0-based global line number of the first line
 *     in the snippet (matching host-wayland/service global rows).  Result
 *     spans' `line` is `global_start_line + (snippet_line - 1)`, also
 *     0-based.  `snippet_line` is the 1-based line matching trich_syntax.
 *   - full_doc=1 limits the total snippet bytes to small_doc_max_bytes and
 *     maps to FALLBACK reason `full_doc_over_threshold` above that; a host must
 *     never submit a large file as full_doc.  full_doc=0 applies
 *     window_max_lines/window_max_bytes/window_max_line_bytes caps; exceeding
 *     any cap yields FALLBACK (no partial spans) with a deterministic reason.
 *     Window limits/mapping are relative to supplied bytes: if the host clips
 *     a long line before submitting, spans cover exactly the supplied bytes;
 *     over-cap lines are rejected as FALLBACK instead of truncated.
 *   - Sync/async threshold: snippets with total bytes <= sync_max_bytes are
 *     parsed synchronously inside trich_host_submit only when the worker is
 *     idle (bounded fast path; 0 disables).  Everything larger runs on the
 *     worker so first frame never blocks on a large parse.  A coherent
 *     single-entry cache keyed by doc_key/revision/window/language/content
 *     hash makes a repeated identical request a cache hit without a parse.
 *
 * Result invariants:
 *   - READY: syntax_status==OK && syntax_state==OK; spans are valid dense
 *     per-line ranges covering the supplied non-empty line content (plain
 *     gaps filled, adjacent same-class merged, no newline crossing, UTF-8
 *     boundaries respected, classes matching trich_syntax normalized output).
 *     Broken-but-recovered syntax is READY with root_has_error=1.
 *   - FALLBACK: no spans; host keeps M7-T13 lexical/plain rendering.  Reason
 *     is one of unsupported_language, language_disabled, no_language_hint,
 *     full_doc_over_threshold, window_lines_cap, window_bytes_cap,
 *     line_bytes_cap, or the engine reason name (parse_timeout,
 *     query_timeout, normalize_timeout, cancelled, parse_failed, query_error,
 *     capture_cap, span_cap, line_span_cap, max_source_bytes, max_line_bytes,
 *     ...).  No partial/corrupt spans are ever returned.
 *   - PENDING: latest matching request is queued/running; poll again after a
 *     frame timer or use trich_host_wait as a blocking test helper.
 *   - STALE: caller's doc_key/revision/global range does not match the latest
 *     accepted request (including dropped old revision results).
 *   - NONE: no request yet (or ready result already taken).
 *   - ERROR: invalid arguments/allocation failure.
 */
#ifndef TRICH_HOST_BRIDGE_H
#define TRICH_HOST_BRIDGE_H

#include <stddef.h>
#include <stdint.h>

#include "trich_syntax.h"

#ifdef __cplusplus
extern "C" {
#endif

#define TRICH_HOST_DOC_KEY_MAX 128
#define TRICH_HOST_ERROR_MAX TRICH_SYNTAX_ERROR_MAX
#define TRICH_HOST_REASON_MAX 64

/* ---- Palette (M7-T25 Solarized token palette, D22) ---------------------- */

typedef enum {
  TRICH_HOST_THEME_DARK = 0,
  TRICH_HOST_THEME_LIGHT = 1
} trich_host_theme;

/* Built-in palette IDs (stable order: solarized dark/light, modern dark/light,
 * then gruvbox, catppuccin, nord, tokyo, kanagawa, everforest pairs).
 * Legacy dark/light map to the Solarized family; named families keep
 * accessible dark/light variants. */
typedef enum {
  TRICH_HOST_PALETTE_SOLARIZED_DARK = 0,
  TRICH_HOST_PALETTE_SOLARIZED_LIGHT = 1,
  TRICH_HOST_PALETTE_MODERN_DARK = 2,
  TRICH_HOST_PALETTE_MODERN_LIGHT = 3,
  TRICH_HOST_PALETTE_GRUVBOX_DARK = 4,
  TRICH_HOST_PALETTE_GRUVBOX_LIGHT = 5,
  TRICH_HOST_PALETTE_CATPPUCCIN_MOCHA = 6,
  TRICH_HOST_PALETTE_CATPPUCCIN_LATTE = 7,
  TRICH_HOST_PALETTE_NORD_DARK = 8,
  TRICH_HOST_PALETTE_NORD_LIGHT = 9,
  TRICH_HOST_PALETTE_TOKYO_NIGHT = 10,
  TRICH_HOST_PALETTE_TOKYO_DAY = 11,
  TRICH_HOST_PALETTE_KANAGAWA_WAVE = 12,
  TRICH_HOST_PALETTE_KANAGAWA_LOTUS = 13,
  TRICH_HOST_PALETTE_EVERFOREST_DARK = 14,
  TRICH_HOST_PALETTE_EVERFOREST_LIGHT = 15,
  TRICH_HOST_PALETTE_COUNT = 16
} trich_host_palette_id;

typedef struct {
  uint8_t r;
  uint8_t g;
  uint8_t b;
  uint8_t italic; /* reserved (0: native drops italic styling) */
} trich_host_palette_entry;

typedef struct {
  uint8_t r;
  uint8_t g;
  uint8_t b;
} trich_host_rgb;

typedef struct {
  trich_host_palette_entry classes[ TRICH_SYNTAX_CLASS_COUNT ];
  trich_host_rgb background_primary;
  trich_host_rgb background_extra[ 2 ];
  uint32_t background_extra_count;
} trich_host_palette;

/* Returns the static palette table generated from the shared registry in
 * palette/palette_data.h (checked against palette JSON files by
 * host_bridge_check.sh), or NULL for an invalid id/theme.  Legacy
 * trich_host_palette_get(dark|light) returns Solarized dark/light unchanged.
 * Diff add/del/header/hunk colors stay host/M7-T13's classic treatment and
 * are intentionally not in this token palette. */
const trich_host_palette *trich_host_palette_get(trich_host_theme theme);
const trich_host_palette *trich_host_palette_get_id(trich_host_palette_id id);
const char *trich_host_theme_name(trich_host_theme theme);
const char *trich_host_palette_name(trich_host_palette_id id);

/* ---- Lifecycle/config --------------------------------------------------- */

typedef struct {
  int allow_go;                 /* default 1 */
  int allow_json;               /* default 1 */
  int allow_c;                  /* default 1 */
  int allow_js;                 /* default 1 */
  int allow_py;                 /* default 1 */
  int allow_sql;                /* default 1 */
  int allow_html;               /* default 1 */
  int allow_xml;                /* default 1 */
  int allow_make;               /* default 1 */
  int allow_cmake;              /* default 1 */
  int allow_css;                /* default 1 */
  uint32_t small_doc_max_bytes; /* default 256 KiB; 0 = unlimited full_doc */
  uint32_t sync_max_bytes;      /* default 16 KiB; 0 = always async */
  uint32_t window_max_lines;    /* default 1024; 0 = unlimited */
  uint32_t window_max_bytes;    /* default 512 KiB; 0 = unlimited */
  uint32_t window_max_line_bytes; /* default 64 KiB; 0 = unlimited */
  double timeout_ms;            /* default 100 ms per parse/query op; 0 off */
  int coalesce_latest;          /* default 1; 0 rejects a new request (-1)
                                   while older work is pending/running */
} trich_host_config;

void trich_host_config_init(trich_host_config *config);

typedef struct trich_host_bridge trich_host_bridge;

trich_host_bridge *trich_host_new(const trich_host_config *config);
void trich_host_free(trich_host_bridge *bridge);
int trich_host_set_config(trich_host_bridge *bridge,
                         const trich_host_config *config);

/* ---- Requests and results ----------------------------------------------- */

typedef struct {
  const char *data; /* may be NULL when len == 0 */
  size_t len;
} trich_host_line;

typedef struct {
  const char *doc_key;         /* required, 1..TRICH_HOST_DOC_KEY_MAX-1 bytes */
  const char *language;        /* optional hint: go/golang/json/c/js/javascript/py/python/sql/html/xml/make/makefile/cmake/css/stylesheet */
  const char *filename;        /* optional hint: extension and Makefile/CMakeLists.txt detection as trich_syntax_detect_language */
  uint64_t content_revision;   /* host content revision; stale results drop */
  uint32_t global_start_line;  /* 0-based global line of first snippet line */
  const trich_host_line *lines; /* snippet lines without newline bytes */
  size_t line_count;
  const char *text;            /* alternative raw snippet/full-doc bytes */
  size_t text_len;
  int full_doc;                /* 1 = small full document, 0 = window */
} trich_host_request;

typedef enum {
  TRICH_HOST_POLL_NONE = 0,
  TRICH_HOST_POLL_PENDING,
  TRICH_HOST_POLL_READY,
  TRICH_HOST_POLL_FALLBACK,
  TRICH_HOST_POLL_STALE,
  TRICH_HOST_POLL_ERROR
} trich_host_poll_status;

typedef struct {
  uint32_t line;         /* 0-based global line number */
  uint32_t snippet_line; /* 1-based line within the submitted snippet */
  uint32_t start_byte;   /* line-relative byte offset, inclusive */
  uint32_t end_byte;     /* line-relative byte offset, exclusive */
  uint8_t cls;           /* trich_syntax_class */
} trich_host_span;

typedef struct {
  trich_host_poll_status poll_status;
  int stale;      /* 1 for STALE results */
  int cache_hit;  /* 1 when served from the single-entry cache */
  char doc_key[ TRICH_HOST_DOC_KEY_MAX ];
  uint64_t request_seq;       /* bridge monotonic request sequence */
  uint64_t content_revision;  /* requested content revision */
  uint32_t global_start_line; /* echoed window start (0-based) */
  uint32_t global_end_line;   /* echoed exact end, exclusive */
  uint32_t snippet_lines;     /* submitted line count */
  size_t snippet_bytes;       /* submitted bytes */
  int full_doc;
  trich_syntax_lang language;
  const char *engine; /* "syntax" for READY, "fallback" for FALLBACK */
  trich_syntax_status syntax_status;
  trich_syntax_state syntax_state;
  trich_syntax_reason syntax_reason;
  char reason[ TRICH_HOST_REASON_MAX ];
  char error[ TRICH_HOST_ERROR_MAX ];
  int root_has_error; /* 1 for READY recovered broken syntax */
  double elapsed_ms;  /* job work wall time (parse+query+map) */
  double parse_ms;
  double query_ms;
  double normalize_ms;
  size_t span_count;
  trich_host_span *spans;
} trich_host_result;

void trich_host_result_init(trich_host_result *result);
void trich_host_result_free(trich_host_result *result);

/* Non-blocking.  Returns 0 if accepted (including an immediate sync/cache
 * READY or a precheck FALLBACK result, inspect via poll), -1 invalid argument
 * or busy when coalesce_latest=0. */
int trich_host_submit(trich_host_bridge *bridge,
                      const trich_host_request *request);

/* Non-blocking poll/take for an EXACT doc_key + content_revision +
 * global_start_line + global_end_line (exclusive) match with the latest
 * accepted request.  `out` must be initialized (zeroed or result_init);
 * poll overwrites it.  poll peeks (copies spans); take moves/consumes the
 * ready result so a later poll returns NONE. */
trich_host_poll_status trich_host_poll(trich_host_bridge *bridge,
                                     const char *doc_key,
                                     uint64_t content_revision,
                                     uint32_t global_start_line,
                                     uint32_t global_end_line,
                                     trich_host_result *out);
trich_host_poll_status trich_host_take(trich_host_bridge *bridge,
                                     const char *doc_key,
                                     uint64_t content_revision,
                                     uint32_t global_start_line,
                                     uint32_t global_end_line,
                                     trich_host_result *out);

/* Cancel queued/running work for the latest request.  A running parse stops
 * via the engine's external cancel flag; polling eventually returns FALLBACK
 * reason "cancelled" (a queued-not-started request becomes cancelled
 * immediately).  Safe from any host thread; returns 0. */
int trich_host_cancel(trich_host_bridge *bridge);

/* Blocking test/convenience helper: waits up to timeout_ms for the latest
 * request to have a ready (READY or FALLBACK) result.  Returns 0 when ready,
 * 1 on timeout, -1 when there is no latest request. */
int trich_host_wait(trich_host_bridge *bridge, uint32_t timeout_ms);

/* Introspection for host `host_syntax` logs.  Fills *status under the bridge
 * lock; thread-safe. */
typedef struct {
  char engine[16];      /* "syntax" | "fallback" | "none" */
  char state[24];       /* "none"|"pending"|"running"|"ready"|"fallback" */
  char parser_state[24]; /* trich_syntax_state_name or "pending"|"fallback" */
  trich_syntax_status syntax_status;
  trich_syntax_state syntax_state;
  trich_syntax_reason syntax_reason;
  char reason[ TRICH_HOST_REASON_MAX ];
  char error[ TRICH_HOST_ERROR_MAX ];
  char doc_key[ TRICH_HOST_DOC_KEY_MAX ];
  uint64_t request_seq;
  uint64_t completed_seq;
  uint64_t content_revision;
  uint32_t global_start_line;
  uint32_t global_end_line;
  uint32_t window_lines;
  size_t window_bytes;
  int full_doc;
  trich_syntax_lang language;
  size_t span_count;
  double elapsed_ms;      /* last ready result work time */
  double parse_ms;
  double query_ms;
  double normalize_ms;
  int cache_hit;
  int stale_dropped;
  int pending;
  int running;
  int ready;
  int has_result;
  int worker_busy;
  uint64_t requests;
  uint64_t completions;
  uint64_t coalesced;
  uint64_t stale_dropped_count;
  uint64_t cache_hits;
  uint64_t cancels;
} trich_host_status;

void trich_host_get_status(const trich_host_bridge *bridge,
                          trich_host_status *status);

const char *trich_host_poll_status_name(trich_host_poll_status status);

#ifdef __cplusplus
}
#endif

#endif /* TRICH_HOST_BRIDGE_H */
