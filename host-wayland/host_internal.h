/* Shared host declarations for the split trich-host modules.
 * Mechanically extracted from wayland-host.c; types, constants,
 * globals and cross-module prototypes live here. */
#ifndef HOST_INTERNAL_H
#define HOST_INTERNAL_H

/* M1-T2 direct Wayland native host backend.
 *
 * Small C host: wl_shm software surface, frameless xdg_toplevel with custom
 * xkbcommon keyboard (keymap/modifiers/compose/repeat),
 * pointer/wheel/touch events, wl_output buffer-scale tracking, fontconfig ->
 * FreeType -> HarfBuzz shaped text, staged startup timings on stderr, optional
 * PPM surface dump. See README.md.
 */
#define _GNU_SOURCE

#include <ctype.h>

#include <dirent.h>

#include <errno.h>

#include <fcntl.h>

#include <linux/input-event-codes.h>

#include <limits.h>

#include <locale.h>

#include <math.h>

#include <poll.h>

#include <signal.h>

#include <stdarg.h>

#include <stdint.h>

#include <stdio.h>

#include <stdlib.h>

#include <string.h>

#include <strings.h>

#include <sys/mman.h>

#include <sys/stat.h>

#include <sys/wait.h>

#include <time.h>

#include <unistd.h>


#include <wayland-client.h>

#include <wayland-cursor.h>

#include <xkbcommon/xkbcommon.h>

#include <xkbcommon/xkbcommon-compose.h>

#include <xkbcommon/xkbcommon-keysyms.h>

#include <fontconfig/fontconfig.h>

#include <ft2build.h>

#include FT_FREETYPE_H

#include <hb.h>

#include <hb-ft.h>


#include "xdg-shell-client-protocol.h"

#include "viewporter-client-protocol.h"

#include "primary-selection-client-protocol.h"

#include "trich_slice.h"

#include "scenario.h"

#include "service-client.h"

#include "host_processes.h"

#include "host_docker.h"
#include "host_apt.h"
#include "host_utility_views.h"
#include "host_spell.h"

#include "trich_version.h"

#include "host_bridge.h"


#define TAB_WIDTH 8

#define HOST_FONT_MIN_PX 6

#define HOST_FONT_MAX_PX 128

#define HOST_FILE_SUGGEST_CAP 64

#define HOST_FILE_NAME_CAP 256

#define HOST_RECENT_CAP 16

#define HOST_RECENT_PATH_CAP 512

#define HOST_CODE_MOUNTS_CAP 16
#define HOST_CODE_MOUNT_PATH_CAP 512
#define HOST_CODE_MOUNT_LABEL_CAP 256
#define HOST_CODE_AGENT_CAP 64
#define HOST_CODE_THINKING_CAP 64
#define HOST_CODE_THINKING_VIEW_CAP 128

#define HOST_CODE_AGENT_CYCLE_CAP 64

#define HOST_CODE_AGENT_VIEW_CAP 160

#define HOST_CODE_MODEL_CAP 512

#define HOST_CODE_VARIANT_CAP 32

#define HOST_CODE_PROVIDER_CAP 64

#define HOST_CODE_ID_CAP 128

#define HOST_CODE_NAME_CAP 160

typedef struct {
  char id[HOST_CODE_ID_CAP];
  char name[HOST_CODE_NAME_CAP];
  char mode[32];
} HostCodeAgentItem;

typedef struct {
  char view[HOST_CODE_THINKING_VIEW_CAP];
  int mode;
} HostCodeThinkingItem;

typedef struct {
  char id[HOST_CODE_ID_CAP];
  char provider[HOST_CODE_ID_CAP];
  char name[HOST_CODE_NAME_CAP];
  char variants[HOST_CODE_VARIANT_CAP][64];
  int n_variants;
} HostCodeModelItem;

typedef struct {
  char id[HOST_CODE_ID_CAP];
  char name[HOST_CODE_NAME_CAP];
} HostCodeProviderItem;

#define WINDOW_CTRL_W_LOGICAL 22

#define WINDOW_CTRL_H_LOGICAL 18

#define WINDOW_CTRL_GAP_LOGICAL 3

#define WINDOW_CTRL_MARGIN_LOGICAL 6

#define WINDOW_CTRL_TOP_LOGICAL 3

/* Default host font px used as the baseline for scaling titlebar controls
 * with the current host font size. */
#define WINDOW_CTRL_BASE_FONT_PX 16.0

/* Shared titlebar/window-chrome icon weight: 2 logical px stroke at the 16px
 * baseline, scaled with display scale and font zoom to match the rendered
 * weight of regular modeline/mode icons (2*scale) instead of a 1px hairline.
 * Shared close-x optical size: radius 5.5 logical px + 2px stroke at the
 * 16px baseline gives the ~14px glyph matching Bred's x.svg window box, with
 * the same proportional top/bottom/side padding as the titlebar slot at every
 * font zoom/display scale (shared by window close, modeline close and Dir
 * header close via host_close_x_scale). */
/* Runtime-tunable visual metrics (Options ui.* entries; defaults preserve the
 * historical pixel values). See host_tuning.c / host_tuning_apply_options. */
extern double host_tuning_chrome_icon_stroke;
extern double host_tuning_close_x_radius;
extern double host_tuning_scrollbar_scale;
extern double host_tuning_confirm_msg_scale;
extern double host_tuning_confirm_btn_scale;

#define HOST_CHROME_ICON_STROKE_LOGICAL host_tuning_chrome_icon_stroke

#define HOST_CLOSE_X_RADIUS_LOGICAL host_tuning_close_x_radius

static inline int host_chrome_icon_stroke(double sc) {
  int t;

  if (sc <= 0.0)
    sc = 1.0;
  t = (int)llround(HOST_CHROME_ICON_STROKE_LOGICAL * sc);
  return t < 1 ? 1 : t;
}

/* Top-bar local clock ("HH:MM", 5 cells): fixed-width slot right-aligned just
 * left of Options (Attention always stays leftmost, immediately left of the
 * clock when shown; toolbar order Attention -> Clock -> Options -> Calendar ->
 * Assist -> window controls); scales with font zoom. */
#define HOST_TOPBAR_CLOCK_CHARS 5

/* Invisible frameless-window resize grip band (logical pixels from each edge).
 * Keep this independent of the topbar click-to-execute region: window edges
 * have resize precedence over topbar/scrollbar/content handlers. Six logical
 * px leaves the 14px window-edge scrollbar center clickable while the outer
 * strip still resizes the window. */
#define HOST_WINDOW_RESIZE_EDGE_LOGICAL 6

/* Movement (logical px) required before a topbar press becomes an
 * xdg_toplevel_move drag; below the threshold release stays a topbar click. */
#define HOST_WINDOW_MOVE_DRAG_THRESHOLD_LOGICAL 4.0

/* Trich's custom scrollbars (js/scrollbar.mjs, css/bred.css). */
#define SCROLLBAR_W_LOGICAL (18.0 * host_tuning_scrollbar_scale)

#define SCROLLBAR_H_LOGICAL (18.0 * host_tuning_scrollbar_scale)

#define SCROLLBAR_BTN_LOGICAL (18.0 * host_tuning_scrollbar_scale)

#define SCROLLBAR_MIN_THUMB_LOGICAL (22.0 * host_tuning_scrollbar_scale)

/* Arrow triangle metrics (logical px); double arrows stack two triangles
 * separated by the gap. */
#define SCROLLBAR_ARROW_HALF_LOGICAL (6.0 * host_tuning_scrollbar_scale)
#define SCROLLBAR_ARROW_DOUBLE_LOGICAL (6.0 * host_tuning_scrollbar_scale)
#define SCROLLBAR_ARROW_SINGLE_LOGICAL (8.0 * host_tuning_scrollbar_scale)
#define SCROLLBAR_ARROW_GAP_LOGICAL (1.0 * host_tuning_scrollbar_scale)

#define WINDOW_CTRL_COUNT 4

#define HOST_RESTART_EXIT_CODE 7

#define HOST_BUILD_GENERATION_POLL_MS 250
#define HOST_BUILD_GENERATION_ID_CAP 128
#define HOST_BUILD_GENERATION_ROOT_CAP 1024

#define HOST_CLIPBOARD_MAX_BYTES (256u * 1024u)

/* Global persistent Code prompt/steer history: bounded newest-first list shared
 * across Code sessions/buffers and persisted to a host state file (never
 * logged verbatim or written into restore/profile/service snapshots). */
#define HOST_PROMPT_TEXT_CAP 65536
#define HOST_CODE_HISTORY_MAX 32
#define HOST_CODE_HISTORY_TEXT_CAP 2048
#define HOST_CODE_PROMPT_DRAFT_MAX 16
#define HOST_CODE_PROMPT_DRAFT_TEXT_CAP HOST_PROMPT_TEXT_CAP
#define HOST_CODE_PROMPT_DRAFT_KEY_CAP (HOST_PROMPT_SESSION_CAP + 32)
#define HOST_PROMPT_SESSION_CAP 160

/* Fixed modeline-style icon slot (cells) at the start of each pane tab strip
 * and the status line, mirroring Electron Bred's blank/save .edMl-mod icon. */
#define HOST_ML_ICON_COLS 2
/* Logical padding inside every per-pane modeline row (all four edges). */
#define HOST_MODELINE_PAD_X 4
#define HOST_MODELINE_PAD_Y 2
/* Extra logical pixels the modeline strip extends below its content row so
 * text/icons keep real top/bottom padding; it covers only the blank top pad
 * of the first content row and does not change the content row grid. */
#define HOST_MODELINE_EXTRA_Y 2

/* Every pane renders one per-buffer modeline row at its top, above that
 * pane's content rows (both service split panes and core/legacy fallback). */
#define HOST_PANE_MODELINE_ROWS 1

/* Electron Bred U.shrug (js/common-util.mjs): shown in the top status line
 * when a complete key sequence has no command in the active mode. */
#define HOST_SHRUG_TEXT "\xC2\xAF\\_(\xE3\x83\x84)_/\xC2\xAF"


#define HOST_PROFILE_MAX_COMMANDS 64

#define HOST_PROFILE_MAX_BINDINGS 128

#define HOST_PROFILE_MAX_BINDING_SURFACES 16

#define HOST_PROFILE_MAX_PLACES 64

#define HOST_PROFILE_MAX_ROOTS 64

#define HOST_PROFILE_MAX_WARNINGS 64


#define HOST_SYNTAX_MAX_LINE_BYTES 4096

#define HOST_SYNTAX_MAX_DISPLAY_COLS 1024

#define HOST_SYNTAX_MAX_SPANS 128

#define HOST_SYNTAX_SCAN_BYTES_BUDGET 65536

#define HOST_SYNTAX_SCAN_TIME_MS 4.0

#define HOST_SYNTAX_CACHE_CAP 128

#define HOST_SYNTAX_CHECKPOINT_CAP 128

#define HOST_SYNTAX_CHECKPOINT_INTERVAL 128

#define HOST_SYNTAX_DOC_MAX 112


/* M7-T18/M7-T28 tree-sitter host integration (host_bridge.h /
 * libtrich_syntax.a).  The bridge owns parsing on its worker; this host-side
 * state holds theme-independent class spans (per window/revision) and the
 * render pass metadata for additive host_syntax logs.  Bounded per-document
 * slots keep up to HOST_TS_SLOTS active document bridges/caches alive so
 * multi-pane/tab switching retains cache state without cross-doc stale bleed;
 * the least-recently-used slot is evicted deterministically when a fifth
 * active document appears. */
#define HOST_TS_SLOTS 4

#define HOST_SERVICE_WAIT_MS 10000


#define HOST_SEARCH_QUERY_CAP 1024
#define HOST_SEARCH_HISTORY_MAX 32
#define HOST_SEARCH_HISTORY_TEXT_CAP (HOST_SEARCH_QUERY_CAP + 1)
#define HOST_SEARCH_KIND_FILES 0
#define HOST_SEARCH_KIND_BUFFERS 1
#define HOST_SEARCH_KIND_LINES 2

#define HOST_SEARCH_PATH_CAP 2048

#define HOST_SEARCH_DEFAULT_LIMIT 200

#define HOST_SEARCH_DEFAULT_TIMEOUT_MS 5000


#define HOST_MAN_DEFAULT_TIMEOUT_MS 5000

#define HOST_MAN_MAX_TIMEOUT_MS 30000

#define HOST_MAN_PAGE_CAP 64

#define HOST_MAN_SECTION_CAP 8

#define HOST_VC_DEFAULT_TIMEOUT_MS 5000

#define HOST_VC_MAX_TIMEOUT_MS 30000

#define HOST_VC_PATH_CAP 1024

#define HOST_VC_DEFAULT_LOG_LIMIT 0

#define HOST_VC_MAX_LOG_LIMIT 500

#define HOST_VC_COMMIT_CAP 128

#define HOST_VC_FORMAT_CAP 16

#define HOST_VC_SEARCH_CAP 128

#define HOST_VC_RANGE_CAP 128


#define HOST_SAMPLES_DIR_CAP 4096


#define HOST_OPTIONS_MAX 128

#define HOST_OPTION_NAME_CAP 128

#define HOST_OPTION_TYPE_CAP 16
#define HOST_OPTION_SCOPE_CAP 16

#define HOST_OPTION_DISPLAY_CAP 256

#define HOST_OPTION_DETAIL_CAP 2048

#define HOST_OPTION_DETAIL_MAX_LINES 24


/* Pane-local normal host special buffer/view. The service owns the pane
 * layout; a host special is a normal buffer layered into pane content areas
 * (not a whole-window modal overlay), keeping pane chrome, tabs, focus
 * border, global key routing and C-x/C-h prefixes intact. Options, Buffers,
 * Help: Buffer, and the Man page viewer register as normal-buffer views here.
 * The view may be a member of multiple panes (split duplicates the buffer view
 * into both panes, like the same Buf in two Electron panes); each pane renders
 * the shared buffer state clipped to its own content rect. */
#define HOST_SPECIAL_PANE_CAP 96

#define HOST_SPECIAL_MAX_PANES 32


#define HOST_BUFFERS_MAX_ROWS 128

#define HOST_BUFFERS_MAX_SCAN 1024

#define HOST_BUFFERS_MAX_PSEUDO 8

#define HOST_BUFFERS_VIEW_CAP 96

#define HOST_BUFFERS_KIND_CAP 32

#define HOST_BUFFERS_MODE_CAP 24

#define HOST_BUFFERS_NAME_CAP 192

#define HOST_BUFFERS_PATH_CAP 384

#define HOST_BUFFERS_FILTER_CAP 128


#define HOST_DESCRIBE_MAX_LINES 256

#define HOST_DESCRIBE_LINE_CAP 640


/* Window-owned host message system (say/yell echo + bounded in-memory log).
 * Independent of service context/restore state; message text/source are
 * sanitized/redacted/bounded on push and never carry tokens or credentials.
 * Log entries use logical source tags (e.g. command, service:<op>, key) rather
 * than JS-style file:line callsites. */
#define HOST_MESSAGES_MAX 256

#define HOST_MESSAGE_TEXT_CAP 512

#define HOST_MESSAGE_SOURCE_CAP 64

#define HOST_MESSAGE_YELL_HOT_MS 2000.0

#define HOST_ECHO_NONE 0

#define HOST_ECHO_SAY 1

#define HOST_ECHO_YELL 2


#define HOST_RGB(r, g, b) \
  { (unsigned char)(r), (unsigned char)(g), (unsigned char)(b) }


/* M7-T14 host command registry. Commands are table-driven so later theme/
 * syntax work can append entries and handlers; the execute overlay and script
 * `command` actions all dispatch through the same table/handlers. */
#define HOST_CTX_SERVICE 1

#define HOST_CTX_CORE 2

#define HOST_CTX_BOTH (HOST_CTX_SERVICE | HOST_CTX_CORE)


/* M8-T18 focused-surface applicability: Trich-style mode commands are listed
 * and executed only on surfaces where they make sense. GLOBAL marks commands
 * offered when no entry is focused (empty pane). */
#define HOST_SURF_EDITABLE 1

#define HOST_SURF_DIR 2

#define HOST_SURF_CODE 4

#define HOST_SURF_CORE 8

#define HOST_SURF_GLOBAL 16

#define HOST_SURF_OUTPUT 32

#define HOST_SURF_PROCESSES 64

#define HOST_SURF_MARKDOWN 128

#define HOST_SURF_DOCKER 256

#define HOST_SURF_DOCKER_DETAILS 512

#define HOST_SURF_TEST_BUF 1024

#define HOST_SURF_APT_SEARCH 2048
#define HOST_SURF_APT_CONTENTS 4096
#define HOST_SURF_APT_VIEW 8192
#define HOST_SURF_APT (HOST_SURF_APT_SEARCH | HOST_SURF_APT_CONTENTS | \
                       HOST_SURF_APT_VIEW)
#define HOST_SURF_COMPARE 16384
#define HOST_SURF_CUTS 32768

#define HOST_SURF_ALL (HOST_SURF_EDITABLE | HOST_SURF_DIR | HOST_SURF_CODE | \
                       HOST_SURF_CORE | HOST_SURF_GLOBAL | HOST_SURF_OUTPUT | \
                       HOST_SURF_PROCESSES | HOST_SURF_MARKDOWN | \
                       HOST_SURF_DOCKER | HOST_SURF_DOCKER_DETAILS | \
                       HOST_SURF_TEST_BUF | HOST_SURF_APT | HOST_SURF_COMPARE | \
                       HOST_SURF_CUTS)


/* ---------- software surface drawing ---------- */

#define FORCE_INLINE static inline __attribute__((always_inline))


/* ---------- M7-T13 bounded lexical syntax fallback ---------- */

#define SYN_ST_NORMAL 0

#define SYN_ST_C_BLOCK 1

#define SYN_ST_PY_TRIPLE_SINGLE 2

#define SYN_ST_PY_TRIPLE_DOUBLE 3

#define SYN_ST_GO_RAW 4

#define SYN_ST_JS_TEMPLATE 5

#define SYN_ST_SHELL_SINGLE 6

#define SYN_ST_SHELL_DOUBLE 7

#define SYN_ST_MD_FENCE_TICK 8

#define SYN_ST_MD_FENCE_TILDE 9

#define SYN_ST_MARKUP_COMMENT 10

#define SYN_ST_MARKUP_CDATA 11


#define SYN_LINE_OK 0

#define SYN_LINE_BUDGET 1

#define SYN_LINE_INVALID 2

#define SYN_LINE_OVERFLOW 3


#define ARRAY_LEN(a) ((int)(sizeof(a) / sizeof((a)[0])))


/* ---------- pointer axis accumulation / coalescing (M7-T1) ---------- */

#define AXIS_STEP_UNITS 15.0

#define AXIS_MAX_EVENT_STEPS 10

#define AXIS_MAX_BURST_STEPS 1024

#define AXIS_TOUCHPAD_UNITS_PER_LINE 8.0

#define AXIS_TOUCHPAD_MAX_EVENT_UNITS 2048.0

#define AXIS_TOUCHPAD_MAX_EVENT_STEPS 256

/* Physical wheel notches are larger than touchpad axis increments. Electron/
 * Chromium default wheel scrolling moves 3 lines per notch; keep touchpad
 * continuous/finger scrolling 1:1 and scale wheel/wheel_tilt only. */
#define AXIS_WHEEL_LINES_PER_NOTCH 3

#define AXIS_FLING_TAU_MS 300.0

#define AXIS_FLING_TICK_MS 16.0

/* Interactive fling integration cadence (up to 120 Hz; visual frames still
 * coalesce ticks to one service scroll request per presented frame). Script
 * tests keep deterministic AXIS_FLING_TICK_MS / explicit scroll-tick ms. */
#define AXIS_FLING_INTERACTIVE_TICK_MS 8.0

#define AXIS_FLING_START_VELOCITY 30.0

#define AXIS_FLING_MIN_VELOCITY 2.0

#define AXIS_FLING_MAX_VELOCITY 600.0

#define AXIS_FLING_MAX_DISTANCE 120.0

#define AXIS_FLING_MAX_TIME_MS 1600.0

#define AXIS_FLING_RECENT_MS 120.0

#define AXIS_FLING_IDLE_MS 90.0

#define AXIS_GESTURE_GAP_MS 200.0

#define AXIS_FLING_MAX_TICK_STEPS 256



/* ---------- rich Dir listing columns (Trich-like) ---------- */

#define HOST_DIR_MODE_COL 2

#define HOST_DIR_USER_COL 13

#define HOST_DIR_GROUP_COL 22

#define HOST_DIR_SIZE_COL 31

#define HOST_DIR_SIZE_W 9

#define HOST_DIR_DATE_COL 41

#define HOST_DIR_NAME_COL 55

/* Trich-style Dir path header chrome above scrolling listing rows. The path
 * row is the Dir pane's top modeline-equivalent line (no separate modeline
 * row): right-aligned close x slot plus a conditional clear-marks icon shown
 * only while the Dir buffer has marks. */
#define HOST_DIR_HEADER_PATH_COL 3
#define HOST_DIR_HEADER_CLEAR_COLS 2
#define HOST_DIR_HEADER_CLOSE_COLS 2
#define HOST_DIR_HEADER_MAX_SEGS 64
#define HOST_DIR_HEADER_PATH_MAX 4096

typedef struct {
  int cols;
  int path_col;
  int path_limit;
  int clear_present;
  int clear_start;
  int clear_w;
  int close_present;
  int close_start;
  int close_w;
  int path_end;
  int n_segments;
  int seg_start[HOST_DIR_HEADER_MAX_SEGS];
  int seg_width[HOST_DIR_HEADER_MAX_SEGS];
  int seg_sep[HOST_DIR_HEADER_MAX_SEGS];
} HostDirHeaderGeom;


/* ---------- Host y/n inline confirmation prompt ---------- */

#define HOST_CONFIRM_MAX_LINES 6

#define HOST_CONFIRM_INLINE_ROWS 2

/* Message and buttons at 1.2x base by default (runtime-tunable via
 * ui.confirmMessageScale / ui.confirmButtonScale), staying above body size
 * while matching each other in the same inline row. */
#define HOST_CONFIRM_MSG_SCALE host_tuning_confirm_msg_scale

#define HOST_CONFIRM_BTN_SCALE host_tuning_confirm_btn_scale

/* Quit/restart guard prompt list: up to 4 readable items plus a "+N more"
 * marker, each sanitized/bounded; never buffer contents or secrets. */
#define HOST_QUIT_LIST_MAX 9
#define HOST_QUIT_MAX_ITEMS 4
#define HOST_QUIT_ITEM_CAP 256


/* ---------- pointer cursor theme (wayland-cursor) ---------- */

#define HOST_CURSOR_DEFAULT_SIZE 24

#define HOST_CURSOR_MIN_SIZE 1

#define HOST_CURSOR_MAX_SIZE 512

#define HOST_CURSOR_CONFIG_MAX_BYTES 65536

#define HOST_CURSOR_GSETTINGS_TIMEOUT_MS 1000.0


#define HOST_CURSOR_GSETTINGS_OUT_MAX 256


#define HOST_HSCROLL_STEP 8


/* ---------- host file/dir prompt completion, suggestions and recents ---------- */

#define HOST_PATH_OK 0

#define HOST_PATH_ESCAPE 1

#define HOST_PATH_INVALID 2


#define HOST_BUFFER_EDGE_DELTA 1073741824



typedef enum {
  HOST_CURSOR_KIND_DEFAULT = 0,
  HOST_CURSOR_KIND_POINTER,
  HOST_CURSOR_KIND_TEXT,
  HOST_CURSOR_KIND_HELP,
  HOST_CURSOR_KIND_RESIZE_H,
  HOST_CURSOR_KIND_RESIZE_V,
  HOST_CURSOR_KIND_RESIZE_NWSE,
  HOST_CURSOR_KIND_RESIZE_NESW,
  HOST_CURSOR_KIND_COUNT
} HostCursorKind;


typedef struct Host Host;

#include "host_latency.h"

#define HOST_FRAME_CB_MAX 4
#define HOST_FRAME_INFLIGHT_MAX 2

typedef struct HostFrameCb {
  struct wl_callback *cb;
  Host *host;
  int frame_seq;
  int used;
} HostFrameCb;

typedef struct HostCommand HostCommand;

typedef struct Output Output;

typedef struct DataOffer DataOffer;

typedef struct ShmBuffer ShmBuffer;

typedef struct ClipboardSource ClipboardSource;

typedef struct PrimaryOffer PrimaryOffer;

typedef struct PrimarySource PrimarySource;

struct HostInputQueue;

typedef struct PJson PJson;


typedef struct {
  char name[128];
  char key[128];
  char description[256];
  char path[4096];
  char resolved_path[4096];
  int place;
} HostProfileCommand;


typedef struct {
  char key[128];
  char command[128];
  int n_surfaces;
  char surfaces[HOST_PROFILE_MAX_BINDING_SURFACES][32];
} HostProfileBinding;


typedef struct {
  char name[128];
  char path[4096];
  char resolved_path[4096];
} HostProfilePlace;


typedef struct {
  int loaded;
  int warnings;
  int font_size_applied;
  int scope_count;
  char profile[128];
  int n_commands;
  HostProfileCommand commands[HOST_PROFILE_MAX_COMMANDS];
  int n_bindings;
  HostProfileBinding bindings[HOST_PROFILE_MAX_BINDINGS];
  int n_places;
  HostProfilePlace places[HOST_PROFILE_MAX_PLACES];
  int n_roots;
  char roots[HOST_PROFILE_MAX_ROOTS][4096];
} HostProfile;


typedef struct {
  unsigned char r;
  unsigned char g;
  unsigned char b;
} HostColor;


/* M7-T13 token span model (engine-independent) + bounded lexical fallback. */
typedef enum {
  SYN_PLAIN = 0,
  SYN_COMMENT,
  SYN_KEYWORD,
  SYN_STRING,
  SYN_NUMBER,
  SYN_TYPE,
  SYN_FUNCTION,
  SYN_CONSTANT,
  SYN_REGEXP,
  SYN_PREPROC,
  SYN_OPERATOR,
  SYN_ERROR,
  SYN_DIFF_ADD,
  SYN_DIFF_DEL,
  SYN_DIFF_HEADER,
  SYN_DIFF_HUNK,
  SYN_CONTEXT,
  SYN_CLASS_COUNT
} SyntaxClass;


typedef struct {
  int start;
  int end;
  unsigned char cls;
} SyntaxSpan;


typedef enum {
  SYN_LANG_PLAIN = 0,
  SYN_LANG_GO,
  SYN_LANG_C,
  SYN_LANG_JS,
  SYN_LANG_PYTHON,
  SYN_LANG_JSON,
  SYN_LANG_SHELL,
  SYN_LANG_MARKDOWN,
  SYN_LANG_DIFF,
  SYN_LANG_SQL,
  SYN_LANG_HTML,
  SYN_LANG_XML,
  SYN_LANG_MAKE,
  SYN_LANG_CMAKE,
  SYN_LANG_CSS,
  SYN_LANG_MIXED,
  SYN_LANG_OUTLINE
} SyntaxLang;


typedef enum {
  SYN_PASS_OK = 0,
  SYN_PASS_INVALID,
  SYN_PASS_OVERFLOW,
  SYN_PASS_UNSUPPORTED,
  SYN_PASS_BUDGET,
  SYN_PASS_DISABLED
} SyntaxPassState;


typedef struct {
  int used;
  char doc[HOST_SYNTAX_DOC_MAX];
  unsigned char lang;
  int line_no;
  unsigned int start_state;
  unsigned int end_state;
  unsigned long long content_hash;
  size_t content_len;
  unsigned long long extra_key;
  int n_spans;
  int line_status;
  SyntaxSpan spans[HOST_SYNTAX_MAX_SPANS];
  unsigned long long last_used;
} SyntaxCacheEntry;


typedef struct {
  int used;
  char doc[HOST_SYNTAX_DOC_MAX];
  unsigned char lang;
  int line_no;
  unsigned int end_state;
} SyntaxCheckpoint;


typedef struct {
  SyntaxCacheEntry entries[HOST_SYNTAX_CACHE_CAP];
  SyntaxCheckpoint checkpoints[HOST_SYNTAX_CHECKPOINT_CAP];
  unsigned long long clock;
  double pass_scan_ms;
  int pass_active;
  int pass_lines;
  int pass_scanned;
  int pass_hits;
  int pass_misses;
  int pass_dirty;
  int pass_spans;
  long pass_bytes;
  int pass_state;
  int pass_lang;
  char last_log_key[768];
  int have_last_log;
  unsigned long long total_scans;
  unsigned long long total_dirty;
} HostSyntax;


typedef struct {
  int used;
  char doc_key[TRICH_HOST_DOC_KEY_MAX];
  unsigned long long last_used;
  trich_host_config cfg;
  trich_host_bridge *bridge;
  int bridge_failed;
  int have_req;
  char req_doc_key[TRICH_HOST_DOC_KEY_MAX];
  uint64_t req_revision;
  uint32_t req_start;
  uint32_t req_end;
  int req_full_doc;
  int req_lang;
  int req_pending;
  int req_cancelled;
  /* Desired document/window from the most recent render prepare. */
  char want_doc_key[TRICH_HOST_DOC_KEY_MAX];
  uint64_t want_revision;
  uint32_t want_start;
  uint32_t want_end;
  int want_full_doc;
  int want_lang;
  int want_lex_lang;
  int want_valid;
  /* Ready tree-sitter result cache (classes only; palette applied at draw). */
  int cache_valid;
  char cache_doc_key[TRICH_HOST_DOC_KEY_MAX];
  uint64_t cache_revision;
  uint32_t cache_start;
  uint32_t cache_end;
  int cache_full_doc;
  int cache_lang;
  int cache_root_has_error;
  int cache_cache_hit;
  int cache_async_installed;
  uint64_t cache_request_seq;
  char cache_reason[TRICH_HOST_REASON_MAX];
  char cache_error[TRICH_HOST_ERROR_MAX];
  double cache_elapsed_ms;
  double cache_parse_ms;
  double cache_query_ms;
  double cache_normalize_ms;
  size_t cache_span_count;
  SyntaxSpan *cache_spans;
  uint32_t *cache_line_off; /* (cache_end - cache_start + 1) offsets */
  /* Last bridge FALLBACK result for the request key (avoid resubmitting). */
  int fallback_valid;
  char fallback_doc_key[TRICH_HOST_DOC_KEY_MAX];
  uint64_t fallback_revision;
  uint32_t fallback_start;
  uint32_t fallback_end;
  int fallback_full_doc;
  int fallback_lang;
  char fallback_reason[TRICH_HOST_REASON_MAX];
  char fallback_error[TRICH_HOST_ERROR_MAX];
  trich_syntax_status fallback_syntax_status;
  trich_syntax_state fallback_syntax_state;
  double fallback_elapsed_ms;
  /* Local revision (content hash + service revision when present). */
  char core_doc[TRICH_HOST_DOC_KEY_MAX];
  uint64_t core_rev;
  unsigned long long core_hash;
  uint64_t local_source_rev;
  int core_hash_valid;
} HostTsSlot;


typedef struct {
  trich_host_config cfg;
  int enabled;
  int bridge_failed;
  HostTsSlot slots[HOST_TS_SLOTS];
  unsigned long long slot_clock;
  unsigned long long slot_creates;
  unsigned long long slot_evictions;
  int active_slot;
  int pass_want_valid;
  /* Current render pass decision (host_syntax log additive fields). */
  int pass_ready;
  int pass_pending;
  int pass_fallback;
  int pass_rejected;
  int pass_used;
  int pass_rendered_spans;
  int pass_lines;
  int pass_replaced_dirty;
  int pass_cache_hit;
  int pass_cache_miss;
  int pass_dirty;
  const char *pass_engine;
  const char *pass_status;
  char pass_reason[TRICH_HOST_REASON_MAX];
  char pass_doc_key[TRICH_HOST_DOC_KEY_MAX];
  uint64_t pass_revision;
  uint32_t pass_start;
  uint32_t pass_end;
  int pass_full_doc;
  int pass_lang;
  int pass_lex_lang;
  double pass_ms;
  double pass_parse_ms;
  char last_log_key[768];
  int have_last_log_key;
  char last_req_key[256];
  int have_last_req_key;
} HostTs;


typedef struct {
  HostColor background;
  HostColor status_bg;
  HostColor status_border;
  HostColor prompt_bg;
  HostColor prompt_border;
  HostColor pane_divider;
  /* Retained for shared palette table compatibility (todo 124 baseline);
   * todo 157 no longer draws any area tab bar/colors. */
  HostColor tab_bg;
  HostColor tab_bg_focused;
  HostColor pane_focus_border;
  HostColor pane_focus_top;
  HostColor text_primary;
  HostColor text_dim;
  HostColor text_emph;
  HostColor tab_text;
  HostColor cursor;
  HostColor dir_selected_bg;
  HostColor code_selected_bg;
  HostColor selection_bg;
  HostColor diff_add_bg;
  HostColor diff_del_bg;
  HostColor diff_replace_bg;
  HostColor overlay_bg;
  HostColor overlay_border;
  HostColor overlay_selected_bg;
  HostColor active_line;
  HostColor active_line_dim;
  HostColor gutter_bg;
  HostColor gutter_fg;
  HostColor gutter_border;
  HostColor gutter_active_bg;
  HostColor gutter_active_fg;
  HostColor gutter_active_dim_fg;
  HostColor dir_dir;
  HostColor dir_file;
  HostColor dir_link;
  HostColor dir_link_broken;
  HostColor syntax[SYN_CLASS_COUNT];
} HostPalette;

/* Active-line underline / cursor fill (Bred parity, todo 164): focused
 * editable panes use the exact palette cursor color, which is the same warm
 * orange as the focused current-line gutter number (active_line == cursor ==
 * gutter_active_fg in every palette); inactive panes use active_line_dim, that
 * orange blended 40% over the background.  The shared palette registry keeps
 * those relations (checked by syntax/palette/check_palette.py). */
static inline HostColor host_active_line_color(const HostPalette *pal,
                                               int focused) {
  return focused ? pal->cursor : pal->active_line_dim;
}


typedef struct {
  int exit_after_ready;
  const char *text;
  const char *font_family;
  const char *ppm_path;
  const char *primary_text;
  const char *clipboard_text;
  const char *file_arg;
  const char *scenario_path;
  const char *work_dir;
  const char *state_path;
  const char *frame_path;
  const char *trace_path;
  int size_px;
  int size_px_explicit;
  double line_height;
  int width;
  int height;
  const char *socket_path;
  const char *token_file;
  const char *host_token_file;
  const char *token_env;
  const char *role;
  const char *send_keys[64];
  int n_send_keys;
  const char *send_text;
  long send_point;
  int has_send_point;
  int send_quit;
  int exit_after_seq;
  int exit_after_ms;
  int exit_on_external_update;
  int ppm_final;
  const char *script_path;
  const char *ppm_step_dir;
  const char *theme;
  int profile_theme;
  int profile_theme_light;
  char profile_palette_name[32];
  int profile_palette_set;
  int no_syntax;
  int no_restore_save;
  int lexical_syntax;
  int syntax_timeout_ms;
  int windowed_view;
  int async_scroll;
  int quiet_log;
  int dev_log;
  int full_redraw;
  int verify_frame_parity;
  int maximized;
  int fullscreen;
  const char *window_state_file;
  const char *profile_config_path;
  const char *history_file;
  const char *code_history_file;
  const char *code_initial_history_file;
  const char *samples_dir;
  const char *latency_samples_path;
  const char *latency_bench_path;
} Options;


typedef struct {
  double t0_ms;
  double last_ms;
  int count;
} Timings;


struct Output {
  Host *host;
  uint32_t global_name;
  struct wl_output *wl_output;
  int scale;
  int width;
  int height;
  int x;
  int y;
  int entered;
  char name[64];
  Output *next;
};


struct DataOffer {
  Host *host;
  struct wl_data_offer *offer;
  int has_text_plain;
  int has_text_plain_utf8;
  int has_utf8_string;
};


struct PrimaryOffer {
  Host *host;
  struct zwp_primary_selection_offer_v1 *offer;
  int has_text_plain;
  int has_text_plain_utf8;
  int has_utf8_string;
};


struct ClipboardSource {
  Host *host;
  char *text;
  size_t len;
};


struct PrimarySource {
  Host *host;
  char *text;
  size_t len;
};


#define HOST_CLIP_BANDS_MAX 64

struct ShmBuffer {
  Host *host;
  struct wl_buffer *buffer;
  unsigned char *data;
  size_t size;
  int w;
  int h;
  int stride;
  int busy;
  /* Optional row-band clip (dirty redraw); bands are sorted full-width
   * [y0,y1) pixel ranges. clip_active=0 means full surface. */
  int clip_active;
  int n_clip;
  int clip_y0[HOST_CLIP_BANDS_MAX];
  int clip_y1[HOST_CLIP_BANDS_MAX];
  /* Dirty bands this buffer has missed since it was last attached. They are
   * copied from the canonical canvas when the buffer is idle (busy buffers are
   * never written in place), kept until the next attach so compositor damage
   * covers rows this buffer missed while another buffer was presented, and
   * cleared after that commit. */
  int pending_full;
  int pending_n;
  int pending_y0[HOST_CLIP_BANDS_MAX];
  int pending_y1[HOST_CLIP_BANDS_MAX];
  /* Additive diagnostics: union of dirty rows that arrived while this buffer
   * was busy and have not yet been copied into it. Tracked as merged bands so
   * repeated renders over the same rows do not inflate the row count. Reset
   * once an idle sync copies them. */
  int missed_full;
  int missed_n;
  int missed_y0[HOST_CLIP_BANDS_MAX];
  int missed_y1[HOST_CLIP_BANDS_MAX];
};


/* Window-owned general in-view search (C-s) for host-rendered lists and
 * Go-backed Code transcripts. One incremental jump-search session at a time;
 * query text, row text and match previews are window-only and never logged. */
#define HOST_VIEW_SEARCH_QUERY_CAP 1024
#define HOST_VIEW_SEARCH_MAX_ROWS 1000
#define HOST_VIEW_SEARCH_TRACKED_REQUESTS 16
enum {
  HOST_VIEW_SEARCH_NONE = 0,
  HOST_VIEW_SEARCH_BUFFERS,
  HOST_VIEW_SEARCH_ATTENTION,
  HOST_VIEW_SEARCH_DESCRIBE_BINDINGS,
  HOST_VIEW_SEARCH_OPTIONS,
  HOST_VIEW_SEARCH_CODE
};
typedef struct {
  int active;
  int kind;
  char query[HOST_VIEW_SEARCH_QUERY_CAP + 1];
  size_t qlen;
  int backward;
  int recall_skip;
  int have_match;
  int failed;
  int match_valid;
  int match_row;
  int match_field;
  int match_col;
  int match_count;
  int origin_selection;
  int origin_scroll;
  int origin_valid;
  char view_id[96];
  int in_flight;
  int request_id;
  char request_id_str[32];
  char tracked_ids[HOST_VIEW_SEARCH_TRACKED_REQUESTS][32];
  int n_tracked;
  int rows[HOST_VIEW_SEARCH_MAX_ROWS];
  int cols[HOST_VIEW_SEARCH_MAX_ROWS];
  int n_rows;
  int truncated;
  int pending_from_row;
  int pending_forward;
} HostViewSearch;

/* Window-owned workspace-search UI state (read-only against service context:
 * no seq bump, no restore pollution; query/result text is never logged). */
typedef struct {
  int kind; /* HOST_SEARCH_KIND_FILES/BUFFERS/LINES */
  int prompt_regex;
  int regex;
  int recurse;
  int case_sensitive;
  int max_results;
  int timeout_ms;
  char path[HOST_SEARCH_PATH_CAP];
  /* Absolute directory resolved at submit time (before the Search view
   * replaces the active pane) for header display/path links. */
  char resolved_dir[4096];
  char query[HOST_SEARCH_QUERY_CAP + 1];
  char source_view[96];
  char source_title[256];
  int in_flight;
  int request_id;
  char request_id_str[32];
  int have_result;
  ServiceSearchResult result;
  int selection;
  int scroll_top;
  /* Separate Bred-style prompt histories: files vs shared lines/buffers. */
  int hist_files_count;
  char hist_files[HOST_SEARCH_HISTORY_MAX][HOST_SEARCH_HISTORY_TEXT_CAP];
  int hist_lines_count;
  char hist_lines[HOST_SEARCH_HISTORY_MAX][HOST_SEARCH_HISTORY_TEXT_CAP];
} HostSearch;

/* Todo 068 async workspace-symbol / references host UI state (window-only
 * read-only against the service; query text/symbol names are never logged). */
typedef struct {
  int in_flight;
  int request_id;
  char request_id_str[32];
  int have_result;
  ServiceSymbolResult result;
  int selection;
  int scroll_top;
  int limit;
  int timeout_ms;
  char last_query[129];
  int have_last_query;
  char message[64];
} HostWorkspaceSymbol;

typedef struct {
  int in_flight;
  int request_id;
  char request_id_str[32];
  int have_result;
  ServiceSymbolResult result;
  int selection;
  int scroll_top;
  int limit;
  int timeout_ms;
  int include_declaration;
  char message[64];
} HostReferences;


/* Window-owned read-only man page buffer state (singleton pane-local host
 * special buffer; never context/restore state; page/title/path/topic/link
 * text are rendered only and never logged). active mirrors visibility of the
 * special view; have_view retains a buried buffer so man/C-h u can bring it
 * back. */
typedef struct {
  int active;
  int have_view;
  int suppress_close;
  int in_flight;
  int request_id;
  char request_id_str[32];
  int have_result;
  ServiceManResult result;
  char page[HOST_MAN_PAGE_CAP + 1];
  char section[HOST_MAN_SECTION_CAP + 1];
  int timeout_ms;
  int scroll_top;
  int section_index;
  int link_index;
  int pick_selection;
  char pick_error[32];
} HostMan;

/* Todo 039 host-owned bounded VC/Git read view (pane-local special buffer;
 * filesystem/git truth comes from the Go service; paths/branch/line text are
 * rendered only and never logged). */
typedef struct {
  int active;
  int have_view;
  int suppress_close;
  int in_flight;
  int request_id;
  char request_id_str[32];
  int have_result;
  ServiceVcResult result;
  char action[16];
  char path[HOST_VC_PATH_CAP];
  char mode[16];
  char scope[16];
  char commit[HOST_VC_COMMIT_CAP];
  int untracked;
  int limit;
  char format[HOST_VC_FORMAT_CAP];
  char search[HOST_VC_SEARCH_CAP];
  char range[HOST_VC_RANGE_CAP];
  int timeout_ms;
  int scroll_top;
  int hunk_index;
  int cursor_line;
  int apply_pending;
  int apply_reverse;
  char apply_source[16];
  char apply_path[HOST_VC_PATH_CAP];
  int apply_hunk;
  int apply_old_start;
  int apply_new_start;
  /* Equal-mode commit navigation state: worktree (num -1), HEAD~n, or a
   * commit picked from the originating log list walked with < and >. */
  int equal_mode;
  int equal_num;
  char equal_hash[64];
  char equal_log[HOST_VC_MAX_LOG_LIMIT][64];
  int equal_log_count;
  int equal_log_index;
  int equal_pending;
  int equal_pending_mode;
  int equal_pending_num;
  char equal_pending_hash[64];
  int equal_pending_index;
  int equal_pending_dir;
  char equal_pending_source[16];
  int log_index;
  /* GitHub hub/PRs/review request parameters (window-only; never logged). */
  char gh_owner[128];
  int gh_number;
  char gh_branch[128];
  char gh_tag[128];
  char gh_thread[64];
  int gh_all;
  int hub_all_override; /* 0 unset, 1 on, 2 off */
  int mark_refresh_pending;
  int review_stage;
} HostVc;


typedef struct {
  char name[HOST_OPTION_NAME_CAP];
  char type[HOST_OPTION_TYPE_CAP];
  char source[HOST_OPTION_SCOPE_CAP];
  int expanded;
  int sensitive;
  int shadowed;
  int dynamic;
  PJson *value;
  PJson *initial;
  int has_default;
  PJson *default_value;
  PJson *enum_values;
  int has_min;
  int has_max;
  int struct_str_values;
  double min_num;
  double max_num;
  int layer_present[3];
  PJson *layer_value[3];
  int orig_present[3];
  PJson *orig_value[3];
} HostOption;


typedef struct {
  char name[HOST_OPTION_NAME_CAP];
  char scope[HOST_OPTION_SCOPE_CAP];
  int deleted;
  int has_initial;
  PJson *initial;
  PJson *value;
} HostOptionPending;


/* Window-owned Options buffer state (singleton host special buffer; never
 * context/restore state; option values are rendered/redacted in the host and
 * never logged). */
typedef struct {
  int active;
  int count;
  int selection;
  int scroll;
  int truncated;
  char target_scope[HOST_OPTION_SCOPE_CAP];
  HostOption items[HOST_OPTIONS_MAX];
  int n_pending;
  HostOptionPending pending[HOST_OPTIONS_MAX];
  int suppress_close;
} HostOptions;

/* Todo 137 editor ruler guide geometry/options and window-only per-buffer
 * `buffer enable ruler` overrides (bounded; never persisted or restored). */
#define HOST_RULER_OVERRIDE_MAX 32
#define HOST_RULER_KEY_CAP 96
typedef struct {
  char key[HOST_RULER_KEY_CAP];
  int enabled;
} HostRulerOverride;

typedef struct {
  int enabled;
  int col;
} HostRulerOptions;

/* Bred core.highlight.occurrences.* editable-buffer options and window-only
 * per-buffer `buffer highlight occurrences` override. */
#define HOST_OCCURRENCE_OVERRIDE_MAX 32
#define HOST_OCCURRENCE_QUERY_CAP 256
typedef struct {
  char key[HOST_RULER_KEY_CAP];
  int enabled;
} HostOccurrenceOverride;

typedef struct {
  int enabled;
  int whole_words;
  int word_around_cursor;
} HostOccurrenceOptions;

/* Bred ext/outline native Outline mode: window-only per-buffer override for
 * `outline mode` (bounded; never persisted or restored). */
#define HOST_OUTLINE_OVERRIDE_MAX 32
typedef struct {
  char key[HOST_RULER_KEY_CAP];
  int enabled;
} HostOutlineOverride;

typedef struct {
  int active;
  int has_selection;
  int whole_words;
  char query[HOST_OCCURRENCE_QUERY_CAP];
  size_t qlen;
  int sel_line;
  int sel_lo;
  int sel_hi;
} HostOccurrenceState;

/* Bred-style search_bar search bar + match highlighting state. The active view
 * "search" payload supplies the current match byte range; all visible
 * occurrences are matched literally from the prompt query (Bred nb0-light for
 * every match, nb0/inverse for the current match). */
#define HOST_SEARCH_BAR_QUERY_CAP 1024
#define HOST_SEARCH_BAR_PROMPT_SCALE 1.25
#define HOST_SEARCH_BAR_ICON_COUNT 4
enum {
  HOST_SEARCH_BAR_ICON_UP = 0,
  HOST_SEARCH_BAR_ICON_DOWN,
  HOST_SEARCH_BAR_ICON_CANCEL,
  HOST_SEARCH_BAR_ICON_DONE
};

typedef struct {
  int active;
  int failed;
  int has_match;
  int backward;
  int match_start;
  int match_end;
  char query[HOST_SEARCH_BAR_QUERY_CAP];
  size_t qlen;
  int pane_index;
} HostSearchBarState;

typedef struct {
  int active;
  int x0, y0, x1, y1;
  int icon_x[HOST_SEARCH_BAR_ICON_COUNT];
  int icon_w;
  int icon_size;
  int text_x;
  int text_x1;
  int pane_index;
} HostSearchBarGeom;

typedef struct {
  int has_current;
  size_t cur_local;
  size_t cur_len;
  int cur_col0;
  int cur_col1;
} HostSearchBarLine;

typedef struct {
  int visible;
  int enabled;
  int col;
  int scroll_x;
  int cell;
  int x;
  int width;
  int y0;
  int y1;
} HostRulerGeom;

typedef enum {
  HOST_SPECIAL_VIEW_NONE = 0,
  HOST_SPECIAL_VIEW_BUFFERS,
  HOST_SPECIAL_VIEW_DESCRIBE,
  HOST_SPECIAL_VIEW_ABOUT,
  HOST_SPECIAL_VIEW_DESCRIBE_COMMAND,
  HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS,
  HOST_SPECIAL_VIEW_OPTIONS,
  HOST_SPECIAL_VIEW_MAN,
  HOST_SPECIAL_VIEW_MESSAGES,
  HOST_SPECIAL_VIEW_VC,
  HOST_SPECIAL_VIEW_SEARCH,
  HOST_SPECIAL_VIEW_SAMPLES,
  HOST_SPECIAL_VIEW_DOCKER,
  HOST_SPECIAL_VIEW_DOCKER_DETAILS,
  HOST_SPECIAL_VIEW_TEST_BUF,
  HOST_SPECIAL_VIEW_CODE_SESSIONS,
  HOST_SPECIAL_VIEW_CODE_NEW,
  HOST_SPECIAL_VIEW_ATTENTION
} HostSpecialViewKind;

#define HOST_CODE_SESSIONS_MAX_ROWS 256
#define HOST_CODE_SESSIONS_ID_CAP 256
#define HOST_CODE_SESSIONS_TITLE_CAP 256
#define HOST_CODE_SESSIONS_FILTER_CAP 160

typedef struct {
  char id[HOST_CODE_SESSIONS_ID_CAP];
  char view[128];
  char parent_id[HOST_CODE_SESSIONS_ID_CAP];
  char adapter_id[128];
  char title[HOST_CODE_SESSIONS_TITLE_CAP];
  char first_message[HOST_CODE_SESSIONS_TITLE_CAP];
  char last_message[HOST_CODE_SESSIONS_TITLE_CAP];
  char agent[64];
  char status[64];
  /** Derived display state (permission/question/error/tool-error/running/done/stopped/idle). */
  char state[24];
  int depth;
  int current;
  int closed;
  int running;
  long long updated_at;
} HostCodeSessionRow;

typedef struct {
  int scroll;
  int selection;
  int show_subagents;
  int show_closed;
  int closed_initialized;
  char filter[HOST_CODE_SESSIONS_FILTER_CAP];
  char filter_before[HOST_CODE_SESSIONS_FILTER_CAP];
  char selected_id[HOST_CODE_SESSIONS_ID_CAP];
  char view_id[128];
  int suppress_close;
} HostCodeSessions;

/* Window-only attention overview buffer state (builtin surface `attention`).
 * Content is rebuilt each frame from service domain.attention; only scroll and
 * the selected entry key are retained locally. */
#define HOST_ATTENTION_SELECTED_CAP 320
typedef struct {
  int scroll;
  int selection;
  char selected_key[HOST_ATTENTION_SELECTED_CAP];
} HostAttention;


typedef struct {
  int kind;
  char pane[HOST_SPECIAL_PANE_CAP];
  int y;
} HostSpecialScrollCache;

typedef struct {
  int active;
  int kind;
  char pane[HOST_SPECIAL_PANE_CAP];
  int n_panes;
  char panes[HOST_SPECIAL_MAX_PANES][HOST_SPECIAL_PANE_CAP];
  /* Window-only per-pane builtin scroll memory so a host-side bottom scroll
   * (host content rows exclude the pane modeline row) survives pane focus
   * round-trips even though the service clamps to its pane row count. */
  HostSpecialScrollCache scroll_cache[HOST_SPECIAL_MAX_PANES];
  int n_scroll_cache;
} HostSpecialView;


/* Todo 173 native Test Buf (Bred Test Buffer equivalent): host-rendered rich
 * rendering/interaction smoke surface. Window-only state; move_right is shared
 * by every pane/view showing the Test Buf builtin record, while resize box
 * dimensions are stored per pane (view state, not buffer state). */
#define HOST_TEST_BUF_MAX_PANES 32
#define HOST_TEST_BUF_PANE_CAP 96
#define HOST_TEST_BUF_TARGET_MAX 128
#define HOST_TEST_BUF_SWATCH_ROWS 33
#define HOST_TEST_BUF_RESIZE_DEFAULT_W 50
#define HOST_TEST_BUF_RESIZE_DEFAULT_H 4
#define HOST_TEST_BUF_RESIZE_MAX_W 96
#define HOST_TEST_BUF_RESIZE_MAX_H 12
#define HOST_TEST_BUF_RESIZE_MIN_W 8
#define HOST_TEST_BUF_RESIZE_MIN_H 2

typedef enum {
  HOST_TEST_BUF_TARGET_NONE = 0,
  HOST_TEST_BUF_TARGET_INTRO_SPLIT,
  HOST_TEST_BUF_TARGET_INTRO_TEST_BUF,
  HOST_TEST_BUF_TARGET_INTRO_BUFFERS,
  HOST_TEST_BUF_TARGET_CIRCLE,
  HOST_TEST_BUF_TARGET_EMBEDDED_PANEL,
  HOST_TEST_BUF_TARGET_EMBEDDED_CODE,
  HOST_TEST_BUF_TARGET_RESIZE_HANDLE,
  HOST_TEST_BUF_TARGET_MOVE_BOX,
  HOST_TEST_BUF_TARGET_YELL_WORDS_LIGHT,
  HOST_TEST_BUF_TARGET_YELL_WORDS_DARK,
  HOST_TEST_BUF_TARGET_YELL_BUTTON_LIGHT,
  HOST_TEST_BUF_TARGET_YELL_BUTTON_DARK,
  HOST_TEST_BUF_TARGET_SPLIT_CONTROL_LIGHT,
  HOST_TEST_BUF_TARGET_SPLIT_CONTROL_DARK,
  HOST_TEST_BUF_TARGET_DIR_ICON_LIGHT,
  HOST_TEST_BUF_TARGET_DIR_ICON_DARK,
  HOST_TEST_BUF_TARGET_DIR_NAV_LIGHT,
  HOST_TEST_BUF_TARGET_DIR_NAV_DARK,
  HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_LIGHT,
  HOST_TEST_BUF_TARGET_DIR_NAV_ROOT_DARK
} HostTestBufTargetKind;

typedef struct {
  int kind;
  int section;
  int row0;
  int row1;
  int col0;
  int col1;
  char name[32];
} HostTestBufTarget;

typedef struct {
  int content_cols;
  int total_rows;
  int box_w;
  int box_h;
  int move_right;
  int swatches_stacked;
  int intro_row, intro_h;
  int circle_row, circle_h;
  int embedded_panel_row, embedded_panel_h;
  int embedded_code_row, embedded_code_h;
  int resize_row, resize_h;
  int move_row, move_h;
  int icons_row, icons_h;
  int design_row, design_h;
  int picker_row, picker_h;
  int alpha_row, alpha_h;
  int end_row, end_h;
  int n_targets;
  HostTestBufTarget targets[HOST_TEST_BUF_TARGET_MAX];
} HostTestBufLayout;

typedef struct {
  int valid;
  char pane[HOST_TEST_BUF_PANE_CAP];
  int w;
  int h;
} HostTestBufResize;

typedef struct {
  int scroll;
  int suppress_close;
  int last_lines;
  int move_right;
  int move_count;
  int hover_kind;
  char hover_pane[HOST_TEST_BUF_PANE_CAP];
  int drag_active;
  int drag_moved;
  char drag_pane[HOST_TEST_BUF_PANE_CAP];
  int drag_start_col;
  int drag_start_abs_row;
  int drag_start_w;
  int drag_start_h;
  int resizes_n;
  HostTestBufResize resizes[HOST_TEST_BUF_MAX_PANES];
} HostTestBuf;


typedef struct {
  char id[64];
  char mode[HOST_BUFFERS_MODE_CAP];
  char name[HOST_BUFFERS_NAME_CAP];
  char path[HOST_BUFFERS_PATH_CAP];
  int (*is_live)(const Host *h);
  void (*activate)(Host *h);
} HostPseudoBuffer;


typedef int (*HostPseudoBufferHook)(Host *h, HostPseudoBuffer *out, int max);


/* Parked buffer-owned Code prompt snapshots: when the single live host prompt
 * slot belongs to another owner (or focus switches to a built-in view), a
 * Code prompt/steer is stored by owner view ID and restored on return. */
#define HOST_PROMPT_PARK_MAX 8
typedef struct HostParkedPrompt {
  char owner[96];
  char kind[32];
  char target[512];
  char view[96];
  char pane[96];
  char session[160];
  char placeholder[2048];
  char text[HOST_PROMPT_TEXT_CAP];
  size_t cursor;
} HostParkedPrompt;


typedef struct HostBuffersRow {
  char view[HOST_BUFFERS_VIEW_CAP];
  char kind[HOST_BUFFERS_KIND_CAP];
  char mode[HOST_BUFFERS_MODE_CAP];
  char name[HOST_BUFFERS_NAME_CAP];
  char path[HOST_BUFFERS_PATH_CAP];
  char marker;
  char mode_icon;
  char mode_key[32];
  char lang[32];
  char icon_name[40];
  char icon_badge[4];
  int icon_kind;
  int modified;
  int running;
  int ring_index;
  int pseudo;
  void (*pseudo_activate)(Host *);
} HostBuffersRow;


/* Window-owned Buffers list state (pane-local normal special buffer; never
 * service context/restore state; filter text and buffer paths are rendered
 * only and never logged). The pseudo-buffer hook is the extensible seam for
 * host Options/Samples normal-buffer entries. */
typedef struct {
  int selection;
  int scroll;
  char filter[HOST_BUFFERS_FILTER_CAP];
  char filter_before[HOST_BUFFERS_FILTER_CAP];
  size_t filter_cursor;
  int filter_edit;
  int prompt_mode;
  int compare_mode;
  char compare_a_view[HOST_BUFFERS_VIEW_CAP];
  char compare_a_name[HOST_BUFFERS_NAME_CAP];
  int suppress_close;
  HostPseudoBufferHook pseudo_hook;
} HostBuffers;

/* Window-only native buffer compare cursor state (per live compare view id;
 * never service context/restore state). */
typedef struct {
  char view[HOST_BUFFERS_VIEW_CAP];
  int cursor_line;
} HostCompare;


/* Window-owned Help: Buffer (describe buffer) special view state: a
 * pane-local normal host special buffer layered into the current pane. It
 * captures the target focused view id so g refresh keeps describing it; only
 * safe metadata and redacted option values are rendered/logged. */
typedef struct {
  char target_view[HOST_BUFFERS_VIEW_CAP];
  int scroll;
  int suppress_close;
  int last_lines;
  char surface[16];
  char mode_key[32];
  char lang[32];
  char icon_name[40];
} HostDescribe;


/* Window-owned About help special view (pane-local normal host special
 * buffer). Shows only public native build/profile/workspace/licence info;
 * never tokens, secret values, or environment contents. */
typedef struct {
  int scroll;
  int suppress_close;
  int last_lines;
} HostAbout;


/* Window-owned Describe Cmd help special view (pane-local normal host special
 * buffer). Captures the canonical command name and renders registry metadata;
 * read-only, never mutates service context or bumps seq. */
typedef struct {
  int scroll;
  int suppress_close;
  int last_lines;
  char command[256];
} HostDescribeCommand;


/* Describe Bindings groups: mode-specific/global. The numeric order is
 * display order. */
#define HOST_BINDING_GROUP_MODE 0
#define HOST_BINDING_GROUP_GLOBAL 1

/* One active key binding row for Describe Bindings (C-h B): key sequence,
 * resolved command name, description and binding kind. Bounded plain text
 * only. */
typedef struct {
  char key[128];
  char command[128];
  char description[256];
  int group;
} HostKeyBindingRow;


/* Window-owned Describe Bindings help special view (pane-local normal host
 * special buffer). Captures the target buffer's surface/context before
 * opening so refresh continues to describe that buffer's active bindings;
 * read-only, never mutates service context or bumps seq. */
typedef struct {
  int scroll;
  int suppress_close;
  int last_lines;
  int last_bindings;
  int key_cols;
  char target_view[HOST_BUFFERS_VIEW_CAP];
  char surface[32];
  char context[16];
  char buffer_name[256];
} HostDescribeBindings;


typedef struct {
  int type;
  char text[HOST_MESSAGE_TEXT_CAP];
  char source[HOST_MESSAGE_SOURCE_CAP];
  long long time_sec;
  int seq;
} HostMessageEntry;


typedef struct {
  HostMessageEntry items[HOST_MESSAGES_MAX];
  int count;
  int next_seq;
} HostMsgLog;


/* Pane-local Messages special view state (normal host special buffer). */
typedef struct {
  int scroll;
  int suppress_close;
} HostMessages;


/* Window-owned Assist sidebar shell + cached contextual summary model (todo
 * 026). The sidebar is a host-only right column beside the focused pane; it
 * never owns service/context state, never runs subprocesses on the redraw
 * path, and keeps a bounded text/section model rebuilt only when the focused
 * view/state signature changes. Lines are rendered text only and never logged
 * verbatim; host_assist logs structural metadata and a bounded safe summary. */
#define HOST_ASSIST_MAX_LINES 96
#define HOST_ASSIST_LINE_CAP 192
#define HOST_ASSIST_SAFE_CAP 192
#define HOST_ASSIST_MIN_COLS 18
#define HOST_ASSIST_MIN_MAIN_COLS 24
#define HOST_ASSIST_MAX_COLS 1000
#define HOST_ASSIST_VIEW_CAP 128
#define HOST_ASSIST_PANE_CAP 96
#define HOST_ASSIST_MAX_SECTIONS 16
#define HOST_ASSIST_SECTION_KEY_CAP 32
#define HOST_ASSIST_SECTION_HEADING_CAP 64
#define HOST_ASSIST_SECTION_ROW_CAP HOST_ASSIST_MAX_LINES
#define HOST_ASSIST_SECTION_WINDOW_ROWS 6
#define HOST_ASSIST_SECTION_FILL_ROWS (-1)
#define HOST_ASSIST_ACTION_TARGET_CAP 96
#define HOST_ASSIST_ACTION_REF_CAP 64
#define HOST_ASSIST_MAX_SCROLLS 24
#define HOST_ASSIST_CURRENT_CAP 160
#define HOST_ASSIST_VC_BRANCH_CAP 128
#define HOST_ASSIST_VC_HEAD_CAP 32
#define HOST_ASSIST_VC_STATE_CAP 32
#define HOST_ASSIST_VC_TARGET_CAP HOST_VC_PATH_CAP
#define HOST_ASSIST_VC_FOCUS_CAP 256
#define HOST_ASSIST_VC_DEFAULT_TIMEOUT_MS 5000
#define HOST_ASSIST_FOOTER_MAX_LINES 4
#define HOST_ASSIST_MAX_CELLS 32
#define HOST_ASSIST_CELL_TARGET_CAP 1024

enum {
  HOST_ASSIST_LINE_TEXT = 0,
  HOST_ASSIST_LINE_HEADER,
  HOST_ASSIST_LINE_SECTION,
  HOST_ASSIST_LINE_DIM
};

enum {
  HOST_ASSIST_ACTION_NONE = 0,
  HOST_ASSIST_ACTION_SESSION,
  HOST_ASSIST_ACTION_MAN_SECTION,
  HOST_ASSIST_ACTION_PAGE,
  HOST_ASSIST_ACTION_VC_STATUS,
  HOST_ASSIST_ACTION_VC_LOG,
  HOST_ASSIST_ACTION_VC_BRANCH,
  HOST_ASSIST_ACTION_OPEN_DIR,
  HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER
};

enum {
  HOST_ASSIST_CELL_PLAIN = 0,
  HOST_ASSIST_CELL_LINK,
  HOST_ASSIST_CELL_ICON_BRANCH,
  HOST_ASSIST_CELL_CODE_FILTER_OFF,
  HOST_ASSIST_CELL_CODE_FILTER_ON,
  HOST_ASSIST_CELL_LANE_STATE
};

typedef struct {
  char text[HOST_ASSIST_LINE_CAP];
  int kind;
  int current;
  /* For an active Code lane row (Bred .assist-subagent-current), only the
   * leading name token is emphasized and the description stays text colour.
   * On a mode header row it is the byte length of the mode name drawn in the
   * Bred syntax0 highlight, with the trailing " Mode" kept as plain text. */
  int name_len;
  int action_kind;
  int action_index;
  int section;
  int row;
  int primary_cell;
  char action_target[HOST_ASSIST_ACTION_TARGET_CAP];
  char action_ref[HOST_ASSIST_ACTION_REF_CAP];
} HostAssistLine;

/* One clickable footer link cell (VC icon/name/hash or Dir path segment).
 * Target paths are internal-only and never logged verbatim. */
typedef struct {
  int line;
  int col;
  int cols;
  int style;
  int action_kind;
  int target_len;
  unsigned long long target_fp;
  char scope[16];
  char target[HOST_ASSIST_CELL_TARGET_CAP];
} HostAssistCell;

/* Keyed sidebar extra/section model (todo 027). Each section has one heading
 * (possibly empty for headingless extras), bounded rows, a current-row marker
 * and a preserved internal scroll offset for windowed lists. */
typedef struct {
  char key[HOST_ASSIST_SECTION_KEY_CAP];
  char heading[HOST_ASSIST_SECTION_HEADING_CAP];
  int n_rows;
  int current;
  int scroll;
  int window_rows;
  int shown;
  int heading_line;
  int first_row_line;
} HostAssistSection;

typedef struct {
  char key[HOST_ASSIST_SECTION_KEY_CAP];
  int scroll;
} HostAssistScroll;

/* Two-pass sizing plan for fill-to-available list sections (Code Assist
 * Subagents/Subsessions/Code Sessions). The measurement pass records each
 * list's full row count and adds its rows only in the render pass; only the
 * visible slice is buffered. */
typedef struct {
  char key[HOST_ASSIST_SECTION_KEY_CAP];
  int total;
  int window;
} HostAssistFillPlan;

/* Bred Assist parity layout geometry (todo 148). One entry per flat content
 * line; band_y/band_h/text_x are shared by draw, pointer hit-testing, wheel
 * section routing, scroll reveal and partial-redraw row hashing. */
typedef struct {
  int band_y;
  int band_h;
  int text_x;
  int text_dy;
  int border_y;
  int border_h;
  int top_border_y;
  int top_border_h;
  int fill;
} HostAssistRowGeom;

typedef struct {
  int enabled;
  int width;
  int visible;
  int narrow;
  int frame_cols;
  int main_cols;
  int sidebar_cols;
  int sep_x0;
  int sep_x1;
  int body_x0;
  int body_x1;
  int y0;
  int y1;
  int content_rows;
  int scroll_top;
  unsigned long long content_hash;
  unsigned long long built_sig;
  int built_valid;
  int log_valid;
  unsigned long long log_sig;
  HostAssistLine lines[HOST_ASSIST_MAX_LINES];
  int n_lines;
  int n_sections;
  HostAssistSection sections[HOST_ASSIST_MAX_SECTIONS];
  int n_key_sections;
  HostAssistScroll scrolls[HOST_ASSIST_MAX_SCROLLS];
  int n_scrolls;
  HostAssistFillPlan fill_plans[HOST_ASSIST_MAX_SECTIONS];
  int n_fill_plans;
  int fill_measure;
  /* Root Code session key and service-backed filter state for the focused
   * Code view's Main-row filter cell. */
  char code_filter_key[HOST_ASSIST_VIEW_CAP];
  int code_filter_active;
  int n_actions;
  int dir_counts_valid;
  int dir_files;
  int dir_dirs;
  int dir_links;
  /* Line budget reserved while building the bottom VC/Dir footer so long
   * mode sections can never truncate the trailing footer rows. */
  int footer_reserve;
  int dir_footer_valid;
  int dir_footer_line;
  int dir_footer_path_len;
  int dir_footer_len;
  char dir_footer_scope[16];
  unsigned long long dir_footer_fp;
  /* Bred parity inner content/footer geometry + per-line layout (todo 148).
   * CSS rem maps to the host font pixel size (size_px * scale): 0.5rem =
   * px/2, 0.25rem = px/4, 2rem = 2*px, 1 CSS px border = scale px. */
  int inner_x0;
  int inner_x1;
  int text_x0;
  int text_x1;
  int text_cols;
  int outer_pad_px;
  int box_pad_x_px;
  int box_pad_y_px;
  int section_gap_px;
  int end_spacer_px;
  int border_px;
  int content_height_px;
  int n_geom;
  HostAssistRowGeom geom[HOST_ASSIST_MAX_LINES];
  /* Pinned bottom footer geometry/model (todo 110): content lines scroll in
   * the upper pane area; footer lines stay at the pane bottom as clickable
   * link cells. */
  int content_lines;
  int footer_lines;
  int footer_rows;
  int footer_y;
  int content_view_rows;
  int footer_first_row;
  int scroll_max;
  int full_rows;
  int footer_display[HOST_ASSIST_FOOTER_MAX_LINES];
  int footer_display_n;
  int dir_segments;
  int dir_link_cells;
  HostAssistCell cells[HOST_ASSIST_MAX_CELLS];
  int n_cells;
  /* Cached async VC/Git info snapshot (todo 040): branch/head/dirty/state
   * come from the bounded 039 service vc read; never a synchronous git
   * subprocess and never logged verbatim (branch/paths stay rendered-only). */
  int vc_loaded;
  int vc_ok;
  int vc_dirty;
  int vc_detached;
  int vc_no_head;
  int vc_attempted;
  int vc_in_flight;
  int vc_request_id;
  int vc_refresh_pending;
  char vc_request_id_str[32];
  char vc_state[HOST_ASSIST_VC_STATE_CAP];
  char vc_branch[HOST_ASSIST_VC_BRANCH_CAP + 1];
  char vc_head[HOST_ASSIST_VC_HEAD_CAP + 1];
  char vc_root[HOST_VC_PATH_CAP];
  char vc_target[HOST_ASSIST_VC_TARGET_CAP];
  char vc_focus[HOST_ASSIST_VC_FOCUS_CAP];
  char current_text[HOST_ASSIST_CURRENT_CAP];
  char surface[24];
  char mode_key[32];
  char mode_name[32];
  char pane[HOST_ASSIST_PANE_CAP];
  char view[HOST_ASSIST_VIEW_CAP];
  char safe_text[HOST_ASSIST_SAFE_CAP];
} HostAssist;


typedef struct {
  long ink;
  long buffer_ink;
  int ink_min_x;
  int ink_max_x;
  int buffer_min_x;
  int buffer_max_x;
} HostInkRow;


/* Bounded renderer caches (todo 010): rasterized glyph alpha masks, expanded
 * display lines + source cluster maps, and HarfBuzz shaped runs. Keyed by
 * content/font size and invalidated on zoom/font/scale changes. */
typedef struct {
  FT_Face face;
  FT_UInt glyph_id;
  int px;
  int width;
  int height;
  int left;
  int top;
  unsigned char *cover;
  unsigned char *bgra;
  int is_color;
  size_t bytes;
  unsigned int stamp;
  int next;
  int in_use;
} HostGlyphEntry;

typedef struct {
  HostGlyphEntry *entries;
  int *head;
  int *free_stack;
  int n_free;
  int count;
  size_t bytes;
  unsigned int clock;
} HostGlyphCache;

typedef struct {
  uint64_t hash;
  char *key;
  size_t key_len;
  char *disp;
  size_t dlen;
  int *map;
  size_t bytes;
  unsigned int stamp;
  int next;
  int in_use;
} HostExpansionEntry;

typedef struct {
  HostExpansionEntry *entries;
  int *head;
  int *free_stack;
  int n_free;
  int count;
  size_t bytes;
  unsigned int clock;
} HostExpansionCache;

typedef struct {
  uint64_t hash;
  char *key;
  size_t key_len;
  hb_glyph_info_t *infos;
  hb_glyph_position_t *positions;
  unsigned int count;
  size_t bytes;
  unsigned int stamp;
  int next;
  int in_use;
} HostShapeEntry;

typedef struct {
  HostShapeEntry *entries;
  int *head;
  int *free_stack;
  int n_free;
  int count;
  size_t bytes;
  unsigned int clock;
} HostShapeCache;


typedef struct {
  int visible;
  int kind; /* 0 editable buffer, 1 rendered Markdown */
  int rows;
  int pane_index;
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int content_y0, content_y1;
  int box_x0, box_y0, box_x1, box_y1;
  int accent_x0, accent_x1;
  int border_y0, border_y1;
  int marker_x0, marker_y0, marker_x1, marker_y1;
  int text_x, text_y, text_w, text_h;
  int text_rows;
  int btn_count;
  int btn_action[2];
  char btn_label[2][16];
  char btn_state[2][16];
  int btn_x0[2], btn_y0[2], btn_x1[2], btn_y1[2];
  int focused;
  char pane[96];
  char view[128];
  char buffer[256];
} HostDiskPopupGeom;

/* Per-pane last-logged popup state (window UI only; todo 133). Keeps
 * host_disk_popup show/hide/update transitions bounded/one-shot per pane. */
#define HOST_DISK_POPUP_MAX_PANES 32
#define HOST_DISK_POPUP_KEY_CAP 512
typedef struct {
  int used;
  char pane[96];
  char view[128];
  int kind;
  char buffer[256];
  char key[HOST_DISK_POPUP_KEY_CAP];
} HostDiskPopupTracker;

/* Todo 160 native Bred-style right-click context menu (window UI overlay only;
 * never service/context/restore state). Items are built at open for the clicked
 * pane/view target and dispatch through the existing command/service helpers. */
#define HOST_CONTEXT_MENU_MAX_ITEMS 32
#define HOST_CONTEXT_MENU_NAME_CAP 96
#define HOST_CONTEXT_MENU_CMD_CAP 64
#define HOST_CONTEXT_MENU_KEY_CAP 32
#define HOST_CONTEXT_MENU_RENDER_KEY_CAP 512

typedef enum {
  HOST_CONTEXT_ITEM_ITEM = 0,
  HOST_CONTEXT_ITEM_SEPARATOR,
  HOST_CONTEXT_ITEM_ICON_PARENT,
  HOST_CONTEXT_ITEM_ICON_BURY
} HostContextItemKind;

typedef struct {
  int kind;
  char name[HOST_CONTEXT_MENU_NAME_CAP];
  char cmd[HOST_CONTEXT_MENU_CMD_CAP];
  char key[HOST_CONTEXT_MENU_KEY_CAP];
  int enabled;
  /* Physical row/cell rectangle computed by host_context_menu_layout. */
  int x0, y0, x1, y1;
  int visible;
} HostContextMenuItem;

typedef struct {
  int active;
  char pane[96];
  char view[128];
  char surface[32];
  int pane_known;
  int view_known;
  int editable;
  int focused;
  int click_px, click_py; /* physical click point */
  int has_click;          /* click mapped inside the target view */
  int x0, y0, x1, y1;     /* physical menu box */
  int border, row_h, sep_h, icon_h, icon_w, pad_left, pad_right, pad_top, gap;
  int content_y0, content_y1, content_h, view_h, scroll_px, max_scroll;
  int n_items;
  HostContextMenuItem items[HOST_CONTEXT_MENU_MAX_ITEMS];
  int selected; /* item index (never separator), -1 when none */
  int hover;    /* item index, -1 when none */
  int click_line;
  int click_col;
  /* Code-buffer context-menu targets (Bred .cm-editor semantics): the click
   * may resolve to a transcript row or to the Code prompt input text. */
  int code_target;
  int prompt_target;
  int click_offset;
  int click_message;
  int click_user_message;
  char click_row_id[256];
  /* Set only while a menu action invokes the 151 spell-at-click command so
   * the command checks the clicked word without moving point/selection. */
  int click_dispatch;
  int code_at_click;
  int has_selection;
  int clipboard_available;
  int role_readonly;
  int ring_count;
  char render_key[HOST_CONTEXT_MENU_RENDER_KEY_CAP];
} HostContextMenu;


/* Host-level visual text selection layer for non-editable/UI text. Renderer
 * records visible text runs (and opaque fills for occlusion) each frame; the
 * selection maps screen drag points through a lazily built virtual document.
 * Editable core/service text keeps its existing byte-selection path. */
#define HOST_VISUAL_MAX_RUNS 8192
#define HOST_VISUAL_MAX_FILLS 8192
#define HOST_VISUAL_TEXT_CAP (1024 * 1024)

typedef struct {
  int x0, x1, y0, y1;
  int clip_x0, clip_y0, clip_x1, clip_y1;
  double pen_x;
  double baseline;
  double scale;
  int order;
  int text_off;
  int text_len;
} VisualTextRun;

typedef struct {
  int x0, y0, x1, y1;
  int order;
} VisualOccRect;

typedef struct {
  int active;
  int dragging;
  int press_pending;
  int press_click_type;
  int press_shift;
  uint32_t press_serial;
  double press_lx, press_ly;
  int anchor_x, anchor_y;
  int point_x, point_y;
  int has_anchor;
} HostVisualSelection;

#define HOST_QUESTION_UI_MAX_FIELDS 8
#define HOST_QUESTION_UI_MAX_OPTIONS 16
#define HOST_QUESTION_UI_CUSTOM_CAP 512
#define HOST_QROW_TITLE 0
#define HOST_QROW_HEADER 1
#define HOST_QROW_TEXT 2
#define HOST_QROW_OPTION 3
#define HOST_QROW_CUSTOM 4
#define HOST_QROW_ACTIONS 5

typedef struct HostBuildGeneration {
  char root[HOST_BUILD_GENERATION_ROOT_CAP];
  char current[HOST_BUILD_GENERATION_ID_CAP];
  char ready_id[HOST_BUILD_GENERATION_ID_CAP];
  double next_ms;
} HostBuildGeneration;

struct Host {
  Options opt;
  char launch_cwd[4096];
  Timings tm;
  HostLatency *latency;
  HostProfile profile;
  HostCommand *profile_cmds;
  int n_profile_cmds;

  struct wl_display *display;
  struct wl_registry *registry;
  struct wl_compositor *compositor;
  uint32_t compositor_version;
  struct wl_shm *shm;
  int shm_xrgb;
  int shm_argb;
  uint32_t shm_format;
  struct xdg_wm_base *wm_base;
  struct wl_seat *seat;
  uint32_t seat_version;
  struct wl_keyboard *keyboard;
  struct wl_pointer *pointer;
  struct wl_touch *touch;
  /* Pointer cursor theme/surface (wayland-cursor, loaded lazily on seat bind). */
  struct wl_cursor_theme *cursor_theme;
  struct wl_cursor *cursor_cache[HOST_CURSOR_KIND_COUNT];
  struct wl_surface *cursor_surface;
  struct wp_viewporter *cursor_viewporter;
  struct wp_viewport *cursor_viewport;
  int cursor_scale;
  int cursor_attempted;
  int cursor_ready;
  int cursor_set;
  int cursor_kind;
  int cursor_desired_kind;
  int cursor_fallback;
  int cursor_test_raw;
  uint32_t cursor_test_serial;
  char cursor_reason[32];
  int cursor_config_loaded;
  int cursor_size;
  char cursor_size_source[24];
  char cursor_theme_name[128];
  char cursor_theme_source[24];
  uint32_t pointer_enter_serial;
  struct wl_data_device_manager *data_device_manager;
  struct wl_data_device *data_device;
  uint32_t seat_caps;
  /* Set once bind_seat_inputs runs after first paint; later seat capability
   * changes release removed devices and bind newly available ones. */
  int seat_inputs_bound;
  DataOffer *pending_offer;
  DataOffer *selection_offer;
  DataOffer *drag_offer;
  struct wl_data_source *primary_source;
  int primary_published;
  /* Real PRIMARY selection protocol (zwp_primary_selection_unstable_v1). */
  struct zwp_primary_selection_device_manager_v1 *primary_sel_manager;
  struct zwp_primary_selection_device_v1 *primary_sel_device;
  PrimaryOffer *primary_sel_pending_offer;
  PrimaryOffer *primary_sel_offer;
  struct zwp_primary_selection_source_v1 *primary_sel_source;
  PrimarySource *primary_sel_state;
  int primary_sel_published;
  /* Last selection offered/owned by this host while focused (also the
   * documented no-primary-protocol self-paste fallback), bounded metadata. */
  char *primary_own_text;
  size_t primary_own_len;
  int primary_own_valid;
  uint32_t primary_sel_serial;
  int primary_sel_sync_pending;
  uint64_t primary_pub_sig;
  int primary_pub_sig_valid;
  /* Test/script-only fake incoming PRIMARY offer (never used by real
   * compositor paths; deterministic when headless has no primary protocol). */
  int primary_fake_valid;
  char *primary_fake_text;
  size_t primary_fake_len;
  int primary_fake_has_text_plain;
  int primary_fake_has_text_plain_utf8;
  int primary_fake_has_utf8_string;
  /* CLIPBOARD selection (text/plain) + bounded internal fallback. */
  struct wl_data_source *clipboard_source;
  ClipboardSource *clipboard_source_state;
  int clipboard_published;
  char *clipboard_text;
  size_t clipboard_len;
  int clipboard_owned;
  int selection_available;
  uint32_t last_input_serial;
  Output *outputs;

  struct wl_surface *surface;
  struct xdg_surface *xdg_surface;
  struct xdg_toplevel *xdg_toplevel;
  HostFrameCb frame_cbs[HOST_FRAME_CB_MAX];
  int frame_pending;
  int frame_ready;

  int scale;
  int width;
  int height;
  int configured;
  int configured_acked;
  int closed;
  int running;
  int restart_requested;
  /* Published build generations (launcher-set env): heap-allocated so the
   * large Host struct (tests allocate several on stack) does not grow. When
   * active points at a newer complete trio, the titlebar shows a readiness
   * dot left of the toolbar controls; clicking it invokes Restart. */
  struct HostBuildGeneration *build_generation;
  int mapped;
  int max_state;
  int fullscreen_state;
  int window_flags_applied;
  int initial_window_flags_sent;
  int window_state_configured;
  /* Post-map first-expose guarantee (todo 171): after the initial mapped
   * commit, schedule one full-damage re-present from the event loop so a
   * compositor that ignored/deferred the initial commit still paints without
   * waiting for an external expose/workspace switch. */
  int first_expose_pending;
  /* Force the next mapped present to attach/damage full even if no scene row
   * changed (configure/re-expose/post-map presentation guarantee). */
  int present_force_damage;

  ShmBuffer buffers[2];
  int buffers_allocated;
  int current_buffer;
  int pending_resize;
  int toplevel_resizing;
  int redraw_needed;
  /* Top-bar local-time clock cache (host-only window chrome; never service
   * state). Shown only in the live interactive loop unless overridden by
   * TRICH_TOPBAR_TIME; hidden in deterministic script/PPM/scenario captures. */
  char host_topbar_clock_text[8];
  char host_topbar_clock_source[8];
  int host_topbar_clock_shown;
  double host_topbar_clock_x0;
  double host_topbar_clock_y0;
  double host_topbar_clock_w;
  double host_topbar_clock_h;
  int redraw_partial_ok;
  int canvas_valid;
  ShmBuffer canvas;
  HostInkRow *ink_rows;
  int ink_rows_n;
  int frame_full;
  int frame_damage_full;
  int frame_catchup_full;
  int frame_catchup_bands;
  int frame_catchup_rows;
  int frame_dirty_n;
  int frame_band_y0[HOST_CLIP_BANDS_MAX];
  int frame_band_y1[HOST_CLIP_BANDS_MAX];
  uint64_t scene_head;
  uint64_t *scene_rows;
  uint64_t *scene_tmp;
  int scene_rows_n;
  int scene_rows_cap;
  int scene_valid;
  uint64_t view_visual_hash;
  int view_visual_valid;
  char quiet_session_sig[512];
  uint64_t dev_session_sig;
  int dev_session_sig_valid;
  uint64_t dev_attention_sig;
  int dev_attention_sig_valid;

  /* Text state. */
  const char *font_path;
  FcPattern *fc_pat;
  FcPattern *fc_match;
  FT_Library ft;
  FT_Face face;
  FT_Face icon_face;
  int icon_font_state;
  /* Lazy fontconfig/FreeType fallback faces for codepoints the primary font
   * lacks (color emoji fonts such as Noto Color Emoji first, then symbol/
   * monochrome fallback faces). */
  FT_Face fallback_faces[8];
  unsigned char fallback_color[8];
  char fallback_paths[8][PATH_MAX];
  int fallback_face_count;
  int fallback_fc_loaded;
  int fallback_emoji_tried;
  uint32_t fallback_cp_keys[256];
  signed char fallback_cp_face[256];
  unsigned int fallback_cp_glyph[256];
  int fallback_cp_next;
  hb_font_t *hb_font;
  hb_buffer_t *hb_buf;
  hb_glyph_info_t *glyphs;
  hb_glyph_position_t *positions;
  unsigned int glyph_count;
  int hb_xscale;
  double units_to_px;
  double advance_px;
  int glyph_fallback_logged;
  long ink_pixels;
  int ink_min_x;
  int ink_min_y;
  int ink_max_x;
  int ink_max_y;

  /* Buffer view metrics and slice core. */
  double cell_w;
  int line_h;
  int ascent_px;
  int margin_px;
  int content_top;
  int status_top;
  int vis_cols;
  int vis_rows;
  int scroll_top;
  int scroll_left;
  int cursor_x;
  int cursor_y;
  int cursor_display_col;
  int cursor_point_offset;
  int cursor_point_col;
  long buffer_ink_pixels;
  int buffer_ink_min_x;
  int buffer_ink_min_y;
  int buffer_ink_max_x;
  int buffer_ink_max_y;
  SliceCore *core;
  int scenario_mode;
  int scenario_events;
  char pending_prefix[32];
  /* Todo 159 Bred-compatible universal argument state (window UI only):
   * C-u multiplies arg by 4 (1 -> 4 -> 16 ...), the next non-universal
   * command consumes it and resets; chain counts consecutive Universal
   * Argument executions. */
  int host_universal_arg;
  int host_universal_chain;
  int host_active_universal_arg;
  /* One-shot multiplier for the key event currently being dispatched (set by
   * C-u prefix resolution or the direct armed state at dispatch boundary;
   * restored by the dispatcher after the key). */
  int host_key_universal_arg;
  /* Focus/prompt/overlay snapshot captured when pending_prefix was set; a
   * change clears the displayed pending sequence so it never sticks across
   * focus/tab/overlay transitions. Window-only, never service state. */
  char pending_context[384];
  /* Window-only missing-command status: cleared on the next key/text/command
   * input, set by host_key_empty()/the shrug command; never service state. */
  int host_shrug_active;
  /* Source of the currently executing registry command (key/command/prompt). */
  char host_active_source[16];
  /* Key sequence that invoked the current registry command (for self-insert
   * commands bound through profile bindings), and the previous command name
   * for Bred page-or-self-insert chaining. Window-only. */
  char host_command_key_seq[64];
  char host_last_command[64];
  int host_last_page_or_self_paged;
  /* Window-only host say/yell echo + bounded message log (Trich Mess parity;
   * never service/restore state). Cleared/replaced on next key/text/command/
   * say/echo like Mess.echoMore. */
  HostMsgLog msglog;
  HostMessages messages;
  int host_echo_kind;
  char host_echo_text[HOST_MESSAGE_TEXT_CAP];
  double host_echo_hot_until_ms;
  /* Last logged bottom hover-tooltip text (empty when hidden); window UI
   * only, safe date/command text, for additive host_tooltip change logging. */
  char host_tooltip_log_text[384];
  char host_tooltip_log_kind[16];
  int host_tooltip_log_x0;
  int host_tooltip_log_x1;
  /* Todo 134 user-input echo clearing: nested key/text/command/execute
   * dispatch guard + generation counter bumped when input forwards an apply
   * or a command produces fresh echo feedback. Host-handled input that left
   * stale service/core echo text clears it after dispatch. */
  int host_input_dispatch_depth;
  unsigned long host_input_echo_gen;
  /* Host-side acknowledgment for stale service view echo left by a
   * host-handled input (prompts/overlays/Dir/special/prefix): hide this
   * exact echo value until new service feedback arrives. */
  char host_echo_suppress_text[HOST_MESSAGE_TEXT_CAP];
  int host_echo_suppress_active;
  /* Display-column goal shared by consecutive editable page moves (dropped
   * by any other point movement/edit, like CodeMirror goalColumn memory). */
  int page_goal_col;
  int page_goal_valid;
  int in_page_set_point;
  /* Pane-edge motion (A-,/A-.) matches Trich reveal=0: never auto-reveal the
   * cursor/scroll after the command's set-point. */
  int suppress_cursor_reveal;
  char *owned_work;

  /* M3-T3 service client mode (context/buffers live in the Go service). */
  ServiceClient *svc;
  int svc_req_cols;
  int svc_req_rows;
  int external_update;
  double exit_deadline_ms;
  /* M7-T22 negotiated windowed view mode (opt-in flag; legacy fallback). */
  int windowed_on;
  int service_view_only;
  int window_missing_rows;
  size_t window_render_payload;

  /* M5 host transient prompt (window UI only; never context state). */
  int host_prompt_active;
  char host_prompt_kind[32];
  char host_prompt_target[512];
  /* Target option layer while editing a string option from the Options
   * overlay (empty for all other prompt kinds). */
  char options_edit_scope[HOST_OPTION_SCOPE_CAP];
  /* One-shot universal argument consumed by the next prompt editor key
   * (Bred Prompt2/Ed C-u prefix parity; never persisted). */
  int host_prompt_universal_arg;
  char host_prompt_view[96];
  /* Target view for row-scoped confirm prompts (Code Overview d): kept
   * separate from host_prompt_view so prompt ownership stays on the active
   * overview buffer rather than the selected row buffer. */
  char host_prompt_target_view[96];
  char host_prompt_pane[96];
  /* Last window-owned Code prompt bottom inset sent to the service. */
  char host_code_inset_pane[128];
  int host_code_inset_rows;
  /* Owner buffer/view identity for the buffer-owned prompt model. Service
   * mode keys this to the view entry id shared by every pane showing the
   * buffer; core/no-service prompts use the single core buffer. */
  char host_prompt_owner[96];
  int host_prompt_owner_core;
  /* Code context-menu Remove From Here confirm target: clicked Code view and
   * stable row id captured before the prompt opens (never persisted/logged). */
  char host_code_remove_view[96];
  char host_code_remove_row_id[256];
  int host_code_remove_row;
  int host_prompt_restoring;
  HostParkedPrompt *host_prompt_parked;
  int host_prompt_parked_count;
  char host_prompt_session[160];
  /* Current directory snapshot for file prompts (active/target view
   * current_dir path attempt; window-only, never persisted). */
  char host_prompt_dir[1024];
  char host_prompt_text[HOST_PROMPT_TEXT_CAP];
  /* Window-only ghost placeholder for prompts such as C-u open-file at point;
   * never persisted/logged raw, cleared with the prompt. */
  char host_prompt_placeholder[2048];
  size_t host_prompt_cursor;
  /* Transient prompt-panel viewport scroll (visual row) plus display-column
   * goal retained across consecutive PageUp/PageDown moves. Window-only,
   * never persisted. */
  int host_prompt_scroll_line;
  int host_prompt_page_goal_col;
  int host_prompt_page_goal_valid;
  /* Window-owned transient prompt editor buffer (separate from the focused
   * service/core buffer): a single-line/transient core editor whose keys go
   * through the shared slice editor keymap. Never persisted, listed, or
   * restored; freed on prompt close/host cleanup. */
  SliceCore *prompt_editor;
  int host_prompt_quote_pending;
  int host_prompt_quote_universal_arg;
  /* Pending save-as target held across the overwrite confirm prompt. */
  char host_save_as_path[2048];
  ServiceQuestion host_prompt_question;
  /* Bred-style inline Code question form state (host/window-local; answers
   * still go through service `code-question`). Keyed by view/form id; custom
   * text/selections are never persisted or logged verbatim. */
  int host_question_ui_active;
  char host_question_ui_view[96];
  char host_question_ui_form[160];
  char host_question_ui_session[160];
  int host_question_ui_n_fields;
  int host_question_ui_n_options[HOST_QUESTION_UI_MAX_FIELDS];
  int host_question_ui_selected[HOST_QUESTION_UI_MAX_FIELDS]
                               [HOST_QUESTION_UI_MAX_OPTIONS];
  char host_question_ui_custom[HOST_QUESTION_UI_MAX_FIELDS]
                              [HOST_QUESTION_UI_CUSTOM_CAP];
  int host_question_ui_custom_focus;
  size_t host_question_ui_custom_cursor;
  SliceCore *question_editor;
  ServiceQuestion host_question_ui_data;
  ServiceQuestion host_question_ui_record;
  char host_question_ui_record_status[16];
  char host_question_ui_record_view[96];
  char host_question_ui_record_form[160];
  char host_question_ui_record_session[160];
  int host_question_ui_record_selected[HOST_QUESTION_UI_MAX_FIELDS]
                                      [HOST_QUESTION_UI_MAX_OPTIONS];
  char host_question_ui_record_custom[HOST_QUESTION_UI_MAX_FIELDS]
                                     [HOST_QUESTION_UI_CUSTOM_CAP];
  char host_question_ui_finish_status[16];
  /* Host file/dir prompt workspace suggestions, completion cycle and bounded
   * in-memory session recents (window UI only; never persisted or context
   * state). */
  char host_file_root[4096];
  char host_prompt_suggest[HOST_FILE_SUGGEST_CAP][HOST_FILE_NAME_CAP];
  int host_prompt_suggest_count;
  int host_prompt_suggest_selected;
  char host_prompt_suggest_lead[2048];
  char host_prompt_suggest_dir[2048];
  char host_prompt_suggest_partial[512];
  char host_prompt_cycle_lead[2048];
  int host_prompt_cycle_active;
  int host_prompt_cycle_index;
  int host_prompt_recent_cursor;
  int host_prompt_recent_selection;
  char host_recent_files[HOST_RECENT_CAP][HOST_RECENT_PATH_CAP];
  int host_recent_file_count;
  char host_recent_dirs[HOST_RECENT_CAP][HOST_RECENT_PATH_CAP];
  int host_recent_dir_count;
  /* M7-T14 execute overlay selection + recent command history (newest first;
   * persisted per profile as hist.json "cmd"; never service context state). */
  int host_execute_selection;
  char host_execute_history[64][128];
  int host_execute_history_count;
  /* Shell/compile prompt command history (per prompt kind; persisted per
   * profile as hist.json "shell"/"compile"). */
  char host_shell_history[32][2048];
  int host_shell_history_count;
  char host_compile_history[32][2048];
  int host_compile_history_count;
  /* Bred Dir history: one shared history for dir link/copy/rename prompts
   * (newest first; persisted per profile as hist.json "dir"; history-store
   * logs carry counts only). */
  char host_dir_history[32][2048];
  int host_dir_history_count;
  /* VC log pickaxe search prompt history (bounded; persisted per profile as
   * hist.json "vc-log-search"; term redacted in prompt/status logs). */
  char host_vc_log_history[32][2048];
  int host_vc_log_history_count;
  /* Apt search prompt history (bounded; persisted per profile as hist.json
   * "apt search"; search term redacted in prompt/status logs). */
  char host_apt_history[32][2048];
  int host_apt_history_count;
  /* Man query prompt history (Bred Hist.ensure('man'); bounded, persisted as
   * hist.json "man"; page/topic text is redacted in prompt/status logs). */
  char host_man_history[32][2048];
  int host_man_history_count;
  /* VC commit message prompt history (Bred Hist.ensure('commit'); bounded,
   * persisted as hist.json "commit"; message text is redacted in logs). */
  char host_vc_commit_history[32][2048];
  int host_vc_commit_history_count;
  /* Pending VC commit message/source across the untracked-add preflight and
   * confirm prompt (window-only; copied from the prompt, never logged raw). */
  int host_vc_commit_check_pending;
  int host_vc_commit_check_id;
  char host_vc_commit_check_id_str[32];
  char host_vc_commit_check_source[32];
  char host_vc_commit_pending_message[9000];
  char host_vc_commit_pending_source[32];
  int host_vc_commit_pending_files;
  /* Todo 064 top filter prompt history (bounded; persisted per profile as
   * hist.json "top"; filter text is redacted in prompt logs and history-store
   * logs carry counts only). */
  char proc_filter_history[HOST_PROCESS_FILTER_HISTORY_MAX]
                          [HOST_PROCESS_FILTER_TEXT_CAP];
  int proc_filter_history_count;
  int proc_filter_history_index;
  /* Two Bred-style Code prompt histories: regular Code prompt/steer history
   * (`code.chat`, hist=chat) for every code-prompt/code-steer, and the
   * New Code Session prompt history (`code`, hist=initial) for code-new only.
   * Both are global, bounded, persistent and never logged verbatim or written
   * into restore/service snapshots. */
  char host_code_history[HOST_CODE_HISTORY_MAX][HOST_CODE_HISTORY_TEXT_CAP];
  int host_code_history_count;
  int host_code_history_loaded;
  char host_code_initial_history[HOST_CODE_HISTORY_MAX][HOST_CODE_HISTORY_TEXT_CAP];
  int host_code_initial_history_count;
  int host_code_initial_history_loaded;
  /* Bred Code Prompt nested-buffer draft: per-Code-session prompt/steer text
   * survives cancel (C-g/Escape/global prompt cancel) and reopens on the next
   * prompt; clears on successful submit. Window-only and bounded; never
   * persisted or restored. */
  char host_code_prompt_draft_sessions[HOST_CODE_PROMPT_DRAFT_MAX]
                                      [HOST_CODE_PROMPT_DRAFT_KEY_CAP];
  char host_code_prompt_drafts[HOST_CODE_PROMPT_DRAFT_MAX]
                              [HOST_CODE_PROMPT_DRAFT_TEXT_CAP];
  int host_code_prompt_draft_count;
  /* Window-only last clicked output line (Enter on a diagnostic line). */
  int host_output_line;
  char host_output_line_view[128];
  /* Window-only running shell/compile stdin: Emacs-style C-q quoted insert. */
  int host_output_quote_pending;
  char host_output_quote_view[128];
  int host_prompt_history_index;
  char host_prompt_draft[HOST_PROMPT_TEXT_CAP];
  /* Dir chmod prompt acts on listed marks rather than one selected entry. */
  int host_prompt_dir_marks;
  /* Host y/n inline confirm prompt: 0=yes, 1=no, 2=cancel; hover -1 none
   * else choice. */
  int host_prompt_confirm_selection;
  int host_prompt_confirm_hover;
  char host_prompt_confirm_log_key[1024];
  /* Todo 063 top detail/log overlays and pending y/n action target (window UI
   * only; ephemeral, never persisted/logged; bounded target info). */
  int proc_detail_open;
  int proc_detail_scroll;
  int proc_log_open;
  int proc_log_scroll;
  /* Todo 064 top render defaults read from effective profile options
   * (top.hiddenColumns / top.units; window UI only, never persisted). */
  char top_hidden_cols[16][24];
  int top_hidden_count;
  int top_units_bytes;
  /* Effective top.intervalMs last mirrored to the attached context service
   * via the live processes interval action. */
  int top_interval_ms;
  /* Window-only attribution column visibility (profile/context/kind/ref).
   * Defaults hidden to keep COMMAND visible on narrow screens; `T` /
   * `top toggle attribution` flips it without profile edits or service state. */
  int top_attrib_show;
  int proc_action_kind;
  char proc_action_row_id[128];
  int proc_action_pid;
  long long proc_action_starttime;
  char proc_action_target_kind[32];
  char proc_action_target_profile[72];
  char proc_action_target_context[72];
  int proc_log_n_lines;
  char proc_log_lines[HOST_PROCESS_LOG_MAX_LINES][HOST_PROCESS_LOG_LINE_CAP];
  /* Window-only quit/restart guard state (pending action, source key, bounded
   * readable list and prompt message; never service/canonical state). */
  int host_quit_restart;
  char host_quit_source[32];
  char host_quit_keyseq[64];
  char host_quit_kind[32];
  char host_quit_message[192];
  int host_quit_list_total;
  int host_quit_list_shown;
  int host_quit_list_count;
  char host_quit_list[HOST_QUIT_LIST_MAX][HOST_QUIT_ITEM_CAP];
  /* Additive render log key for the inline goto-line prompt band. */
  char host_prompt_band_log_key[512];
  /* Additive render log key for the prominent pane-top editable prompt panel
   * (geometry, content shift, input fill/cursor and under-list state). */
  char host_prompt_panel_log_key[768];
  /* Additive render log key for the Bred-style search_bar bar/match highlight
   * summary (safe geometry/counts only, never query text). */
  char host_search_bar_log_key[512];
  /* Additive render log key for clean visible overlay/header/footer/Assist
   * text evidence (bounded sanitized text, kind|text key). */
  char host_ui_text_log_key[1200];
  /* Window-only Code agent/model chooser state + remembered new-session
   * selections (bounded locally; never persisted or workspace state). */
  HostCodeAgentItem code_agents[HOST_CODE_AGENT_CAP];
  int code_agent_count;
  HostCodeModelItem code_models[HOST_CODE_MODEL_CAP];
  int code_model_count;
  HostCodeProviderItem code_providers[HOST_CODE_PROVIDER_CAP];
  int code_provider_count;
  int code_picker_stage;
  int code_picker_selection;
  int code_picker_scroll;
  int code_picker_model_index;
  char code_picker_provider[HOST_CODE_ID_CAP];
  char code_picker_session[160];
  char code_picker_view[96];
  char code_picker_query_session[160];
  char code_picker_query_view[96];
  int code_picker_code_new;
  /* Empty for per-buffer/session picker; "global"/"profile" while choosing
   * a persisted default option target. */
  char code_picker_save_scope[HOST_OPTION_SCOPE_CAP];
  char code_picker_current_agent[HOST_CODE_ID_CAP];
  char code_picker_current_model[HOST_CODE_ID_CAP];
  char code_picker_current_provider[HOST_CODE_ID_CAP];
  char code_picker_current_variant[64];
  /* Return-to-prompt state when a model picker is opened from a regular Code
   * prompt/steer header; restored after picker submit/cancel. */
  int code_picker_return_prompt;
  char code_picker_return_kind[32];
  char code_picker_return_target[512];
  char code_picker_return_view[96];
  char code_picker_return_session[160];
  char code_picker_return_text[HOST_PROMPT_TEXT_CAP];
  size_t code_picker_return_cursor;
  char code_default_agent[HOST_CODE_ID_CAP];
  int code_default_thinking_mode;
  /* Per-Code-buffer thinking mode (keyed by external view id). Bred keeps
   * thinkingMode in buffer vars, so separate Code buffers keep independent
   * modes; splits of the same Code view share its entry. */
  HostCodeThinkingItem code_thinking[HOST_CODE_THINKING_CAP];
  int code_thinking_count;
  char code_thinking_sync_view[128];
  int code_thinking_sync_mode;
  /* Window-only last subagent/subsession lane visited for its main Code
   * session, so `m` on Main can return to it like Bred's code main tab.
   * Bounded ids only; never persisted or logged with paths/secrets. */
  char code_last_lane_parent[160];
  char code_last_lane_session[160];
  /* Window-only Bred `most recent agent` cycle snapshot: Code view ids in
   * cycle order, next index, and last focused view to detect manual buffer
   * changes. Bounded ids only; never persisted or logged with secrets. */
  char code_agent_cycle[HOST_CODE_AGENT_CYCLE_CAP][HOST_CODE_AGENT_VIEW_CAP];
  int code_agent_cycle_count;
  int code_agent_cycle_index;
  char code_agent_cycle_last[HOST_CODE_AGENT_VIEW_CAP];
  /* Bred mostRecentAgents equivalent: main Code buffer views in order last
   * looked at (active view changes), never-shown open buffers seeded after. */
  char code_agent_recent[HOST_CODE_AGENT_CYCLE_CAP][HOST_CODE_AGENT_VIEW_CAP];
  int code_agent_recent_count;
  /* Window-only two-press `s` stop confirmation (Bred skipQuestionOrStop):
   * first press arms the focused Code session for 5s; the second interrupts
   * that exact session. Never persisted or logged with paths/secrets. */
  char code_stop_pending_session[160];
  double code_stop_pending_until_ms;
  char code_default_model[HOST_CODE_ID_CAP];
  char code_default_provider[HOST_CODE_ID_CAP];
  char code_default_variant[64];
  /* Window-only Code-new per-buffer container mount checklist state (bounded
   * candidate metadata, selection, cursor/scroll/focus; never persisted or
   * logged with paths/values). */
  int host_prompt_mounts_active;
  int host_prompt_mounts_initial_prompt;
  int host_prompt_mounts_focus; /* 0=title input, 1=mount list */
  int host_prompt_mounts_count;
  int host_prompt_mounts_cursor;
  int host_prompt_mounts_scroll;
  int host_prompt_mounts_truncated;
  char host_prompt_mounts_path[HOST_CODE_MOUNTS_CAP][HOST_CODE_MOUNT_PATH_CAP];
  char host_prompt_mounts_label[HOST_CODE_MOUNTS_CAP][HOST_CODE_MOUNT_LABEL_CAP];
  int host_prompt_mounts_ro[HOST_CODE_MOUNTS_CAP];
  int host_prompt_mounts_value[HOST_CODE_MOUNTS_CAP];
  int host_prompt_mounts_selected[HOST_CODE_MOUNTS_CAP];
  char host_prompt_mounts_render_key[512];
  /* Persistent New Code Session builtin buffer editing state (per focused
   * service view; draft/mounts are synced to the service view state so
   * switching away/restart restores them). */
  int code_new_editing;
  char code_new_view[96];
  char code_new_agent[64];
  int code_new_thinking_mode;
  char code_new_provider[HOST_CODE_ID_CAP];
  char code_new_model[HOST_CODE_ID_CAP];
  char code_new_variant[64];
  int code_new_mounts_loaded;
  int code_new_loading;
  char code_new_render_key[512];
  char code_new_meta_key[256];
  char code_prompt_meta_key[256];
  char code_new_error[160];
  /* M8-T20 window-only describe-key capture/status (never context state). */
  char host_describe_capture[128];
  char host_describe_status[384];
  /* Native workspace search UI (window-only; read-only service ops). */
  HostSearch search;
  /* General in-view C-s jump search (window-only; see host_view_search_*). */
  HostViewSearch view_search;
  /* Last accepted non-empty view-search term for double-C-s recall, plus a
   * one-dispatch flag suppressing the no-command shrug when a non-search key
   * exits view search and is unbound in the underlying view. */
  char view_search_last_query[HOST_VIEW_SEARCH_QUERY_CAP + 1];
  int view_search_exit_noshrug;
  /* Todo 068 symbol query overlays (window-only; read-only service ops). */
  HostWorkspaceSymbol wsym;
  HostReferences refs;
  /* Host-owned singleton Man page buffer (pane-local special; read-only). */
  HostMan man;
  /* Todo 076 rendered markdown keyboard link focus (window-only, per live
   * view id; never service/context/restore state). */
  char host_markdown_view[96];
  int host_markdown_link;
  HostCompare compare;
  /* Todo 133 per-pane modified-on-disk popup render/log state (window-only;
   * never service/context/restore state). */
  HostDiskPopupTracker disk_popups[HOST_DISK_POPUP_MAX_PANES];
  /* Todo 160 window-only right-click context menu overlay. */
  HostContextMenu context_menu;
  /* Host-owned singleton VC/Git read buffer (pane-local special; read-only). */
  HostVc vc;
  /* Todo 136 host-only Docker Containers/Details view state (window-only;
   * content comes from the bounded service `docker` op; never persisted). */
  HostDocker docker;
  /* Host-owned singleton Options buffer (window-only; edits profile options). */
  HostOptions options;
  /* Todo 137 window-only per-buffer ruler.enabled overrides (bounded,
   * never persisted/restored; Bred buffer enable ruler parity). */
  HostRulerOverride ruler_overrides[HOST_RULER_OVERRIDE_MAX];
  int ruler_override_count;
  /* Window-only per-buffer core.highlight.occurrences.enabled overrides. */
  HostOccurrenceOverride occurrence_overrides[HOST_OCCURRENCE_OVERRIDE_MAX];
  int occurrence_override_count;
  /* Window-only per-buffer Outline mode overrides (`outline mode`). */
  HostOutlineOverride outline_overrides[HOST_OUTLINE_OVERRIDE_MAX];
  int outline_override_count;
  /* Window-owned Assist sidebar visibility/width/geometry + cached summary. */
  HostAssist assist;
  /* Pane-local normal host special view + Buffers list/describe state
   * (window-only). In service mode this projects the focused service
   * kind:"builtin" record (surface/panes) while per-surface content state
   * below stays host-side; builtin_hard_close selects reset vs log-only
   * transition behavior in the surface close helpers. */
  HostSpecialView special;
  /* Todo 131/220 host-local read-only utility overlays (Describe Key /
   * ASCII / Calendar). */
  HostDescribeKeyView describe_key_view;
  HostAsciiView ascii_view;
  HostCalendarView calendar_view;
  HostCutsView cuts_view;
  int builtin_hard_close;
  char builtin_return_focus[HOST_BUFFERS_VIEW_CAP];
  int vc_builtin_pending;
  char vc_return_focus[HOST_BUFFERS_VIEW_CAP];
  HostBuffers buflist;
  HostCodeSessions code_sessions;
  HostAttention attention;
  HostDescribe describe;
  HostAbout about;
  HostDescribeCommand dcmd;
  HostDescribeBindings dbind;
  HostTestBuf testbuf;

  /* Input state. */
  struct xkb_context *xkb_context;
  struct xkb_keymap *xkb_keymap;
  struct xkb_state *xkb_state;
  struct xkb_compose_table *compose_table;
  struct xkb_compose_state *compose_state;
  int keyboard_focused;
  uint32_t keyboard_enter_serial;
  uint32_t repeat_key;
  int repeat_rate;
  int repeat_delay;
  double repeat_next_ms;
  double pointer_x;
  double pointer_y;
  int pointer_in;
  /* Host scrollbar hover/drag state (window UI only; no service state). */
  int sb_hover_near;
  int sb_drag_axis;
  int sb_drag_target;
  char sb_drag_pane[96];
  int sb_drag_last_pos;
  double sb_drag_start_px;
  int sb_drag_start_pos;
  int sb_drag_max_scroll;
  int sb_drag_room;
  /* Split divider drag state (window UI only; ratio lives in service). */
  int pdrag_active;
  char pdrag_split[512];
  int pdrag_orientation; /* 0 = vertical split / col resize, 1 = horizontal */
  int pdrag_split_x;
  int pdrag_split_y;
  int pdrag_split_cols;
  int pdrag_split_rows;
  double pdrag_ratio;
  double pdrag_last_ratio;
  double pdrag_pending_ratio;
  int pdrag_pending;
  double pdrag_last_send_ms;
  double pdrag_next_send_ms;
  int pdrag_requests;
  double pdrag_down_x;
  double pdrag_down_y;
  int pdrag_moved;
  /* Assist sidebar divider drag state (window UI only; width persisted in
   * the existing window-state bridge on commit). */
  int adrag_active;
  double adrag_grab_dx;
  double adrag_down_x;
  double adrag_down_y;
  int adrag_moved;
  int adrag_changed;
  int adrag_last_cols;
  int adrag_pending_cols;
  int adrag_pending;
  double adrag_next_ms;
  int adrag_requests;
  /* Pointer text selection gesture state (window UI only; selection itself
   * lives in the core/service mark+point state). */
  int sel_drag_active;
  int sel_drag_source;
  char sel_drag_pane[96];
  char sel_drag_view[96];
  int sel_drag_anchor;
  int sel_drag_granularity;
  int sel_drag_start_lo;
  int sel_drag_start_hi;
  int sel_drag_last_anchor;
  int sel_drag_last_point;
  int sel_drag_have_last;
  int sel_drag_skip_logged;
  /* Visual text selection (host-rendered non-editable/UI text). Arrays are
   * lazily allocated and retained per Host; freed on cleanup. */
  VisualTextRun *visual_runs;
  int visual_run_count;
  int visual_run_cap;
  char *visual_text;
  int visual_text_len;
  int visual_text_cap;
  VisualOccRect *visual_fills;
  int visual_fill_count;
  int visual_fill_cap;
  int visual_order;
  int visual_collecting;
  int visual_frame_w;
  int visual_frame_h;
  int visual_press_bypass;
  HostVisualSelection visual_sel;
  uint32_t click_last_time;
  double click_last_x;
  double click_last_y;
  int click_last_count;
  int click_last_valid;
  /* Code row pointer click sequence: true when the previous click selected a
   * row, so the second press of a double-click activates once (never twice). */
  int code_click_select_armed;
  char code_click_view[96];
  char code_click_row_id[256];
  int code_click_row;
  int code_click_has_row_id;
  uint32_t script_pointer_time;
  int touch_active;
  /* Topbar left-press window move gesture (window UI only). A press in the
   * plain topbar is held pending: movement past the drag threshold calls
   * xdg_toplevel_move with the saved press serial, while release below the
   * threshold keeps the existing topbar click-to-execute action. */
  int wmove_pending;
  int wmove_moved;
  uint32_t wmove_serial;
  double wmove_down_x;
  double wmove_down_y;
  /* Pointer axis/touchpad smooth-scroll accumulation + kinetic fling
   * (M7-T1/M8-T17). Accumulators are fractional lines. */
  double axis_accum_x;
  double axis_accum_y;
  int axis_pending_dx;
  int axis_pending_dy;
  /* Pointer axis: Ctrl+vertical wheel/touchpad zooms via host_zoom_by instead
   * of scrolling. axis_ctrl_override keeps scripted tests deterministic. */
  int axis_pending_zoom;
  int axis_shift_override;
  int axis_ctrl_override;
  int axis_discrete_x;
  int axis_discrete_y;
  int axis_value120_pending_x;
  int axis_value120_pending_y;
  uint32_t axis_source;
  int axis_live_touchpad;
  double axis_script_time_ms;
  double axis_vel_y;
  double axis_last_event_ms;
  int axis_have_event_time;
  double axis_last_motion_ms;
  int axis_motion_pending;
  int axis_last_vertical_touchpad;
  int axis_fling_active;
  double axis_fling_velocity;
  double axis_fling_accum;
  double axis_fling_total;
  double axis_fling_time_ms;
  double axis_fling_next_ms;
  double axis_fling_last_ms;
  int axis_fling_ticks;
  /* Interactive frame-paced scroll coalescing + nonblocking service scroll
   * pipeline (script mode keeps synchronous per-step contracts). */
  int scroll_async_mode;
  int scroll_inflight;
  int scroll_inflight_id;
  int scroll_inflight_dy;
  int scroll_inflight_dx;
  int scroll_inflight_batches;
  double scroll_inflight_start_ms;
  int scroll_async_pending_dy;
  int scroll_async_pending_dx;
  char scroll_async_pending_pane[HOST_SPECIAL_PANE_CAP];
  char scroll_inflight_pane[HOST_SPECIAL_PANE_CAP];
  /* Pointer-axis scroll targeting (todo buffer scroll-under-pointer): latch
   * the pane for an active touchpad fling; temporary override used while a
   * non-active host special pane is scrolled through its existing handler. */
  char axis_fling_pane[HOST_SPECIAL_PANE_CAP];
  char scroll_target_pane[HOST_SPECIAL_PANE_CAP];
  int scroll_target_kind;
  int scroll_async_batches;
  int scroll_async_batches_sent;
  int scroll_async_requests;
  int scroll_async_completed;
  int scroll_async_conflicts;
  int scroll_async_frames;
  int scroll_async_frame_sent;
  double scroll_async_wait_total_ms;
  double scroll_async_wait_max_ms;
  /* Ordered non-blocking interactive input pipeline (todo 012; async only
   * after the script/startup path enters the event loop). */
  int input_async_mode;
  struct HostInputQueue *input_q;
  int input_reveal_cursor_pending;
  int input_reveal_selection_pending;
  int goto_line_center_pending;

  /* M7-T12/T124 host palette identity (per-window only; no service/context
   * state): stable built-in palette id (family + dark/light polarity). */
  int palette_id;

  /* Renderer hot-path caches (todo 010). */
  HostGlyphCache *glyph_cache;
  HostExpansionCache *expand_cache;
  HostShapeCache *shape_cache;
  /* M7-T13 bounded lexical syntax fallback + per-window line/span cache. */
  HostSyntax syntax;
  /* M7-T18 async tree-sitter host bridge + cached class spans. */
  HostTs ts;
};


typedef enum {
  HOST_MODE_ICON_NONE = 0,
  HOST_MODE_ICON_TEXT,
  HOST_MODE_ICON_DIR,
  HOST_MODE_ICON_ROBOT,
  HOST_MODE_ICON_CODE_OVERVIEW,
  HOST_MODE_ICON_SHELL,
  HOST_MODE_ICON_OPTIONS,
  HOST_MODE_ICON_BADGE
} HostModeIconKind;


/* Trich-like mode/language modeline metadata derived from safe existing view
 * data (focused entry kind/path or core buffer name). */
typedef struct {
  int valid;
  char surface[16];
  char mode_key[32];
  char mode_name[32];
  char lang[32];
  char icon_name[40];
  char badge[4];
  int icon_kind;
  int modified;
  /* Additive shell/compile output view status (todo 152): footer/modeline
   * busy/exit/error state derived from existing ServiceViewEntry fields. */
  int output;
  int output_running;
  int output_has_exit;
  int output_exit_code;
  int output_error;
  char output_state[16];
  char output_icon[16];
  char output_status_text[160];
  char output_modeline[32];
} HostModeInfo;

#define HOST_MODELINE_DIR_MAX_SEGS 64
#define HOST_PATH_DIR_MAX_SEGS HOST_MODELINE_DIR_MAX_SEGS

typedef struct {
  int start;
  int width;
  int is_home;
} HostPathDirTok;

/* Code transcript spacing (logical pixels): role-coloured message boxes start
 * at pane inset, their accent border is 3px, and text sits 8px inside the
 * border so left-aligned agent text has comfortable padding. User text/meta
 * aligns to the same right padding inside the role border. */
#define HOST_CODE_PANE_PAD_PX 8
#define HOST_CODE_BOX_INSET_PX (HOST_CODE_PANE_PAD_PX + 2)
#define HOST_CODE_ROLE_BORDER_PX 3
#define HOST_CODE_INNER_PAD_PX 8
#define HOST_CODE_TEXT_OFFSET_PX \
  (HOST_CODE_BOX_INSET_PX + HOST_CODE_ROLE_BORDER_PX + HOST_CODE_INNER_PAD_PX)
/* Bred Util.iconAgent() Unicode symbol (U+26A1) shown beside agent names. */
#define HOST_CODE_AGENT_GLYPH "\xE2\x9A\xA1"
#define HOST_CODE_PENDING_GLYPH "\xE2\x8F\xB3"
#define HOST_CODE_TOOL_PREFIX_COLS 2
/* OpenCode package version shown at the right of the Code under-bar
 * (docker/opencode/opencode-version.json). */
#define HOST_OPENCODE_VERSION "2.4.4"

/* Per-pane modeline row geometry (physical pixels) shared by drawing, logs
 * and pointer hit-testing. All coordinates are clipped to the owning pane.
 * Right-side editable directory text sits before the close-x slot; both are
 * part of the modeline/equivalent top-line geometry. Todo 170: per-segment
 * dir link spans in rendered (tail-fitted) text columns, with the full
 * display token index and pointer hover span. */
typedef struct {
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int row_y0, row_y1;
  int icon_x, icon_y, icon_w, icon_h;
  int save_x, save_y, save_w, save_h;
  int text_x, text_x1;
  int slot_px;
  int clickable;
  int pane_index;
  int dir_x, dir_y, dir_w, dir_h, dir_cols;
  int dir_seg_count;
  int dir_seg_start[HOST_MODELINE_DIR_MAX_SEGS];
  int dir_seg_width[HOST_MODELINE_DIR_MAX_SEGS];
  int dir_seg_tok[HOST_MODELINE_DIR_MAX_SEGS];
  int dir_seg_hover;
  int close_x, close_y, close_w, close_h;
  int close_present;
  /* Additive right-aligned output busy/exit segment before the close slot
   * (Bred .ml-busy; todo 152). Zero for non-output modelines. */
  int busy_x, busy_y, busy_w, busy_h, busy_cols;
  /* Bred-style Code header controls: docker link, agent control, plus/new
   * prompt icon, thinking icon and previous/next message arrows. */
  int code_controls;
  int code_hover;
  int code_thinking_mode;
  int code_docker_x, code_docker_y, code_docker_w, code_docker_h;
  int code_agent_x, code_agent_y, code_agent_w, code_agent_h;
  int code_plus_x, code_plus_y, code_plus_w, code_plus_h;
  int code_think_x, code_think_y, code_think_w, code_think_h;
  int code_up_x, code_up_y, code_up_w, code_up_h;
  int code_down_x, code_down_y, code_down_w, code_down_h;
  /* Code/Code-new modeline directory label rendered as clickable dir path
   * tokens (left label area reuses dir_* spans; no right-side dir). */
  int label_path;
} HostModelineGeom;

/* Bred-style bottom hover tooltip (`[data-hover]` overlay). Anchored to the
 * window bottom-left, but flips to the bottom-right of the hovered frame/
 * pane when the pointer is near the bottom-left tooltip rect so it does not
 * obscure the bottom-left modeline/status area (fill background, text border
 * and padding). Shown
 * while the pointer hovers a hoverable element (Code meta dates, clickable
 * command targets) instead of changing text inline. Geometry is in physical
 * pixels and shared by drawing, scene hashing/partial redraw and logs. */
typedef struct {
  int visible;
  int kind;
  char kind_name[16];
  char text[384];
  char log_text[96];
  int x0, y0, x1, y1;
  int text_x, text_y, text_w, text_h;
  int border, pad;
  int font_px;
} HostHoverTooltipGeom;

typedef enum {
  HOST_CODE_ML_NONE = 0,
  HOST_CODE_ML_DOCKER,
  HOST_CODE_ML_AGENT,
  HOST_CODE_ML_PLUS,
  HOST_CODE_ML_THINKING,
  HOST_CODE_ML_UP,
  HOST_CODE_ML_DOWN
} HostCodeModelineControl;

/* Bred-style `C<col>` column indicator overlay geometry (todo 167). Anchored
 * at the top-right of the focused editable pane's content rect, in physical
 * pixels, clipped to that rect. `col` is the 1-based display/visual column of
 * the cursor (tabs expanded to 8-cell stops, wide chars 2 cells, combining 0,
 * horizontal scroll does not change the document column). Visibility is 0
 * for non-editable/unfocused/tiny/narrow panes. */
typedef struct {
  int visible;
  int focused;
  int col;
  char text[24];
  int text_cols;
  int content_x0, content_y0, content_x1, content_y1;
  int box_x0, box_y0, box_x1, box_y1;
  int text_x, text_y, text_w, text_h;
  int border;
} HostColumnIndicatorGeom;


typedef enum {
  HOST_CMD_OK = 0,
  HOST_CMD_NOOP,
  HOST_CMD_CONTEXT,
  HOST_CMD_UNSUPPORTED,
  HOST_CMD_FAILED
} HostCmdResult;


struct HostCommand {
  const char *name;
  const char *description;
  const char *key;
  int contexts;
  HostCmdResult (*handler)(Host *h, const char *arg);
  const char *arg;
  int surfaces;
};


/* Pane-local execute UI geometry: the active service pane's content rectangle
 * (below its tab strip, inside its left divider/focus border), or the window
 * content area when there is no service pane (core mode / legacy local). */
typedef struct {
  int x0, y0, x1, y1;
  char pane[96];
} HostExecuteGeom;


/* Inline pane-top prompt band for goto line (Trich Prompt.ask style): uses the
 * active service pane's content rectangle (or the core content area), shifts
 * buffer rows down by one line and draws `goto line: <text>` with a cursor,
 * without key legends. */
typedef struct {
  int x0, y0, x1, y1;
  char pane[96];
} HostPromptBandGeom;


/* Prominent Bred-style editable prompt panel docked at the top of the active
 * pane above buffer content (below the per-pane modeline): a header row with
 * icon/title, a full-width input row with its own palette fill and editor
 * cursor, and an optional bounded under-list for suggestions/mounts. The
 * owning pane's buffer content is shifted down by the panel height in rows.
 * Shared by drawing, content-row geometry, logs and pointer hit-testing. */
typedef struct {
  int valid;
  int pane_index;
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int x0, y0, x1, y1;
  int header_rows, header_y0, header_y1;
  int input_rows, input_y0, input_y1;
  int under_rows, under_y0, under_y1;
  int content_y0, content_rows;
  int content_shift_rows;
  int content_shift;
  int inset_rows;          /* bottom Code prompt rows reserved from transcript */
  int bottom_anchor;       /* 0 top, 1 pane bottom, 2 Code content bottom */
  int anchor_rows;         /* Code content rows above a content-bottom panel */
  int line_h;
  int icon_x, icon_y, icon_w, icon_h;
  int icon_kind;
  char icon_name[40];
  int text_x, text_x1;
  int input_x0, input_x1;
  int input_text_x0, input_text_x1;
  int input_cols;
  int cursor_x;
  int cursor_col;
  int scroll_col;
  int input_line;
  int input_scroll_line;
  int input_wrap_rows;
  int cursor_visible;
  int font_px;
  int header_font_px;
  char pane[96];
  char kind[32];
  char title[512];
  int under_kind;        /* 0 none, 1 file suggestions/recents, 2 mounts, 3 man sections */
  int under_count;
  int under_top;
  int under_selected;
  int under_visible;
  int under_rec_count;
  int under_rec_shown;
  int under_rec_y;
  int under_rec_top;
  int under_rec_selected;
  int under_all_count;
  char under_key[768];
} HostPromptPanelGeom;


/* ---------- Trich-style custom scrollbars ---------- */
/* Mirrors js/scrollbar.mjs + css/bred.css: vertical bars have double/single
 * arrow buttons and a pill thumb on a fill-coloured gutter; horizontal bars
 * are a bare overlay on the bottom edge, shown while hovered/dragged. */

typedef enum {
  HOST_SB_TARGET_NONE = 0,
  HOST_SB_TARGET_SERVICE_PANE,
  HOST_SB_TARGET_SERVICE_LOCAL,
  HOST_SB_TARGET_CORE,
  HOST_SB_TARGET_MAN,
  HOST_SB_TARGET_VC,
  HOST_SB_TARGET_BUILTIN,
  HOST_SB_TARGET_ASSIST,
  HOST_SB_TARGET_ASSIST_SECTION
} HostSbTarget;


typedef struct {
  int present;
  int is_h;
  int x0, y0, x1, y1;
  int btn;
  int track_x0, track_y0, track_x1, track_y1;
  int track_len;
  int thumb_pos;
  int thumb_len;
  int pos;
  int max_scroll;
  int visible;
  int total;
} HostScrollbarGeom;


typedef enum {
  EXPECT_NONE = 0,
  EXPECT_FUNC,
  EXPECT_TYPE
} SyntaxExpect;


typedef struct {
  SyntaxLang lang;
  const char *name;
  const char *line_comment;
  int hash_comment;
  int block_comment;
  int str_double;
  int str_single;
  int backtick_raw;
  int backtick_template;
  int triple_quotes;
  int shell_multiline;
  int preproc_hash;
  int regex_literals;
  int markdown;
  int diff;
} SyntaxSpec;


typedef struct {
  SyntaxSpan *out;
  int n;
  int max;
  int overflow;
} SyntaxSpanOut;


typedef struct {
  const char *lang;
  const char *cache;
  const char *state;
  const char *engine;
  const char *parser;
  const char *legacy_engine;
  const char *status;
  char reason[TRICH_HOST_REASON_MAX];
  int spans;
  int lines;
  int scanned;
  int hits;
  int misses;
  int dirty;
  int fallback;
  int root_error;
  int cache_hit;
  int full_doc;
  uint64_t revision;
  uint32_t start;
  uint32_t end;
  double ms;
} HostSyntaxView;


typedef struct {
  int editable;
  int is_core;
  int from_line;
  int to_line;
  int rows;
  int lines;
  int page;
  int goal_col;
  int from_offset;
  int target_offset;
  int has_offset;
  int old_first;
} HostPageTarget;


typedef struct {
  char lines[HOST_CONFIRM_MAX_LINES][256];
  int n_lines;
  int truncated;
} HostConfirmText;


typedef struct {
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int box_x0, box_y0, box_x1, box_y1;
  int pad_x, pad_y;
  int msg_x, msg_y, msg_w, msg_h, msg_line_h, msg_font_px;
  int btn_yes_x0, btn_yes_y0, btn_yes_x1, btn_yes_y1;
  int btn_no_x0, btn_no_y0, btn_no_x1, btn_no_y1;
  int btn_cancel_x0, btn_cancel_y0, btn_cancel_x1, btn_cancel_y1;
  int btn_font_px;
  int content_shift;
  int list_x, list_y, list_w, list_line_h, list_count;
  HostConfirmText text;
} HostConfirmDialogGeom;


typedef struct {
  int have_size;
  int size;
  char size_source[24];
  int have_theme;
  char theme[128];
  char theme_source[24];
} HostCursorConfig;


typedef struct {
  pid_t pid;
  int fd;
  int started;
  int eof;
  int ok;
  char out[HOST_CURSOR_GSETTINGS_OUT_MAX];
  size_t used;
} HostGsettingsJob;


typedef struct {
  struct wl_cursor *cursor;
  struct wl_cursor_image *image;
  int size;
  int scale;
  int buffer_scale;
  int lw;
  int lh;
  int32_t hx;
  int32_t hy;
  int viewport;
  int fallback;
} HostCursorMetrics;


typedef enum {
  HOST_DIR_CLICK_NONE = 0,
  HOST_DIR_CLICK_NO_ROW,
  HOST_DIR_CLICK_NO_ENTRY,
  HOST_DIR_CLICK_MARK,
  HOST_DIR_CLICK_CHMOD,
  HOST_DIR_CLICK_OPEN
} HostDirClick;


/* ---------- bounded JSON reader for profile config ---------- */

typedef enum {
  PJ_NULL = 0,
  PJ_BOOL,
  PJ_NUM,
  PJ_STR,
  PJ_ARR,
  PJ_OBJ
} PjKind;


struct PJson {
  int kind;
  int boolean;
  double num;
  char *str;
  PJson **items;
  char **keys;
  int n;
};


typedef struct {
  const char *p;
  const char *end;
  int depth;
  int nodes;
} PjParser;


typedef struct {
  char *buf;
  size_t cap;
  size_t len;
  int truncated;
} PjOut;


/* ---------- pane-local Help: Buffer (describe buffer) special view ---------- */

typedef struct {
  HostModeInfo mi;
  char name[HOST_BUFFERS_NAME_CAP];
  char file[HOST_BUFFERS_PATH_CAP];
  char file_type[32];
  char dir[HOST_BUFFERS_PATH_CAP];
  char path[HOST_BUFFERS_PATH_CAP];
  char comment_line[24];
  char comment_block[48];
  char var_surface[32];
  char var_kind[48];
  char var_view[HOST_BUFFERS_VIEW_CAP];
  int var_modified;
  int var_has_point;
  int var_point_line;
  int var_point_col;
} HostDescribeTarget;


FORCE_INLINE int host_clip_y_ok(const ShmBuffer *b, int y) {
  int i;

  if (!b || b->clip_active == 0)
    return 1;
  for (i = 0; i < b->n_clip; i++) {
    if (y >= b->clip_y0[i] && y < b->clip_y1[i])
      return 1;
  }
  return 0;
}


FORCE_INLINE int host_clip_y_range_intersects(const ShmBuffer *b, int y0,
                                              int y1) {
  int i;

  if (!b || b->clip_active == 0)
    return 1;
  for (i = 0; i < b->n_clip; i++) {
    if (y0 < b->clip_y1[i] && y1 > b->clip_y0[i])
      return 1;
  }
  return 0;
}


FORCE_INLINE void buf_set(ShmBuffer *b, int x, int y, unsigned char bb,
                          unsigned char gg, unsigned char rr) {
  unsigned char *p;

  if (x < 0 || y < 0 || x >= b->w || y >= b->h)
    return;
  if (b->clip_active && host_clip_y_ok(b, y) == 0)
    return;
  p = b->data + (size_t)y * b->stride + (size_t)x * 4;
  p[0] = bb;
  p[1] = gg;
  p[2] = rr;
  p[3] = 0xff;
}


FORCE_INLINE void buf_blend(ShmBuffer *b, int x, int y, unsigned char cover,
                            unsigned char bb, unsigned char gg,
                            unsigned char rr) {
  unsigned char *p;
  int a;

  if (x < 0 || y < 0 || x >= b->w || y >= b->h || cover == 0)
    return;
  if (b->clip_active && host_clip_y_ok(b, y) == 0)
    return;
  p = b->data + (size_t)y * b->stride + (size_t)x * 4;
  a = cover;
  p[0] = (unsigned char)((p[0] * (255 - a) + bb * a) / 255);
  p[1] = (unsigned char)((p[1] * (255 - a) + gg * a) / 255);
  p[2] = (unsigned char)((p[2] * (255 - a) + rr * a) / 255);
  p[3] = 0xff;
}


FORCE_INLINE void buf_set_color(ShmBuffer *b, int x, int y,
                                HostColor c) {
  buf_set(b, x, y, c.b, c.g, c.r);
}

/* Cross-module prototypes and globals. */
const HostPalette *host_palette(const Host *h);
const char *host_theme_name(const Host *h);
const char *host_theme_family_name(const Host *h);
const char *host_theme_mode_name(const Host *h);
int host_theme_family_count(void);
const char *host_theme_family_name_at(int index);
int host_theme_family_valid(const char *family);
int host_theme_family_base_id(const char *family);
int host_theme_palette_id(const Host *h);
int host_theme_cache_key(const Host *h);
int host_theme_is_light(const Host *h);
int host_theme_name_valid(const char *name);
int host_theme_apply(Host *h, const char *theme, const char *source);
int host_theme_apply_mode(Host *h, int light, const char *source);
int host_theme_apply_family_mode(Host *h, const char *family,
                                 const char *mode, const char *source);
double now_ms(void);
void mark(Timings *t, const char *name);
void log_escape_text_limit(const char *src, char *dst, size_t cap,
                                  size_t limit);
void log_escape_text(const char *src, char *dst, size_t cap);
/* Additive render-time evidence for clean visible UI labels/headers/footers.
 * Logs a bounded sanitized text once per distinct kind/text pair so tests can
 * assert removed key legends do not reappear without spamming frames. */
void host_ui_text_log(Host *h, const char *kind, const char *text);
const char *host_action_source(const Host *h, const char *fallback);
void host_key_noop_log(Host *h, const char *key, const char *command,
                              const char *reason, const char *source);
void host_shrug_clear(Host *h);
void host_shrug_show(Host *h, const char *source, const char *seq);
int host_messages_active(const Host *h);
void host_message_echo_clear(Host *h);
int host_input_echo_guard_enter(Host *h, char *old_echo, size_t cap,
                                unsigned long *gen);
void host_input_echo_guard_leave(Host *h, int outer, const char *old_echo,
                                 unsigned long gen);
void host_input_echo_generation_bump(Host *h);
void host_say(Host *h, const char *source, const char *text);
void host_yell(Host *h, const char *source, const char *text);
void host_yell_service_error(Host *h, const char *source,
                                    const char *op, const char *code,
                                    const char *err);
void host_key_empty(Host *h, const char *seq, const char *source);
/* Window-only pending key-prefix display state (for example C-x / A-g / Dir
 * s while the sequence is unresolved); never service/context state. */
void host_pending_set(Host *h, const char *seq, const char *reason);
void host_pending_clear(Host *h, const char *reason);
void host_pending_check_context(Host *h);
const ServiceViewEntry *service_active_entry(const ServiceView *v);
const ServicePane *service_active_pane(const ServiceView *v);
int host_active_session_index(const ServiceView *v);
int host_session_picker_selection(Host *h);
#define HOST_CODE_ACTION_GAP 2
int host_code_row_count(const ServiceViewEntry *e);
int host_code_tool_word_bytes(const char *s, size_t len);
int host_code_row_handle_bytes(const char *kind, const char *s, size_t len);
int host_code_row_selected_index(const ServiceViewEntry *e);
const char *host_code_selected_row_id(const ServiceViewEntry *e);
const ServiceRow *host_code_selected_row(const ServiceViewEntry *e);
const char *host_code_line_kind(const ServiceViewEntry *e, int line);
void host_code_action_chip_text(const ServiceRow *r, int index, char *out,
                                       size_t cap);
int host_code_action_chip_at(const ServiceRow *r, int line_width, int col);
int service_attention_count(const ServiceView *v, const char *kind);
#define HOST_COMMAND_PICKER_MAX 512
void host_command_canon(const char *in, char *out, size_t cap);
void host_command_display_name(const char *name, char *out, size_t cap);
void host_command_overlay_text(const char *name, const char *needle,
                                      char *out, size_t cap);
const char *host_command_surface_name(Host *h);
const char *host_command_mode_name(Host *h);
void host_command_modes_text(const HostCommand *cmd, char *out,
                                    size_t cap);
void host_command_source_info(const Host *h, const HostCommand *cmd,
                              char *file, size_t file_cap, int *line,
                              char *symbol, size_t symbol_cap);
int host_command_filter(Host *h, const char *needle,
                               const HostCommand **out, int max);
int host_execute_selection_clamp(Host *h, int count);
void host_execute_selection_reset(Host *h);
void host_execute_move(Host *h, int delta);
int host_execute_geom(Host *h, int win_w, HostExecuteGeom *g);
int host_prompt_inline_goto_line(const Host *h);
int host_prompt_band_geom(Host *h, int win_w, HostPromptBandGeom *g);
HostColor host_prompt_panel_input_fill(const HostPalette *pal);
int host_prompt_panel_kind(const Host *h);
int host_prompt_panel_bottom_kind(const Host *h);
void host_prompt_panel_title_build(const Host *h, char *out, size_t cap);
int host_prompt_is_execute_picker(const Host *h);
int host_prompt_panel_shift_rows(const Host *h, const ServicePane *p);
void host_prompt_sync_service_inset(Host *h);
int host_prompt_panel_geom(Host *h, int win_w, int win_h,
                           HostPromptPanelGeom *g);
int host_prompt_wrap_next(const char *text, size_t len, size_t pos, int cols,
                          size_t *out_start, size_t *out_end, size_t *out_next,
                          int *out_newline);
int host_prompt_visual_row_count(const char *text, size_t len, int cols);
void host_prompt_visual_cursor(const char *text, size_t len, int cols,
                               size_t cursor, int *out_row, int *out_col);
void host_prompt_visual_row_bounds(const char *text, size_t len, int cols,
                                   int target_row, size_t *out_start,
                                   size_t *out_end);
int host_prompt_panel_geom_for_pane(Host *h, const ServicePane *p,
                                    int win_w, int win_h,
                                    HostPromptPanelGeom *g);
int host_prompt_focused(const Host *h);
int host_prompt_on_pane(const Host *h, const ServicePane *p);
int host_prompt_owned_by_view(const Host *h, const char *view);
void host_prompt_owner_sync(Host *h);
int host_prompt_draft_sync(Host *h, int clear);
void host_prompt_drafts_restore(Host *h);
int host_execute_scroll_by(Host *h, int delta, const char *source);
int host_execute_hit_at(Host *h, double lx, double ly,
                               int *out_index);
const char *host_entry_line_for_render(Host *h,
                                               const ServiceViewEntry *ae,
                                               int global_line);
int host_pump_service(Host *h, int timeout_ms, int wait_idle);
void buf_fill_color(ShmBuffer *b, int x0, int y0, int x1, int y1,
                           HostColor c);
int host_sb_v_geom(int s, int x0, int y0, int x1, int y1, int total,
                          int visible, int pos, int horizontal_allow,
                          int max_scroll, HostScrollbarGeom *g);
int host_sb_h_geom(int s, int x0, int y0, int x1, int y1,
                          int max_scroll, int visible, int pos,
                          HostScrollbarGeom *g);
int host_sb_h_visible(const Host *h, const HostScrollbarGeom *g,
                             int target, const char *pane);
void host_draw_scrollbar(Host *h, ShmBuffer *b,
                                const HostScrollbarGeom *g, int target,
                                const char *pane);
int host_cp_display_width(uint32_t cp, int valid);
size_t host_utf8_decode(const char *s, size_t len, size_t pos,
                               uint32_t *cp_out, int *valid_out);
int display_width_segment(const char *s, size_t len, int *out_adjust);
/* Box-drawing arm bits for synthetic crisp cell-aligned table/quote lines. */
#define HOST_BOX_ARM_LEFT 1u
#define HOST_BOX_ARM_RIGHT 2u
#define HOST_BOX_ARM_UP 4u
#define HOST_BOX_ARM_DOWN 8u
int host_box_drawing_arms(uint32_t cp, unsigned int *arms);

void draw_text_run(Host *h, ShmBuffer *b, const char *text, size_t len,
                          double pen_x, double baseline, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1,
                          HostColor text_color, int is_buffer);
void draw_text_run_scaled(Host *h, ShmBuffer *b, const char *text,
                                 size_t len, double pen_x, double baseline,
                                 double scale, int bold, int clip_x0,
                                 int clip_y0, int clip_x1, int clip_y1,
                                 HostColor text_color);
void host_draw_save_icon(ShmBuffer *b, int x, int y, int size,
                                int scale, HostColor color, int clip_x0,
                                int clip_y0, int clip_x1, int clip_y1);
void host_draw_calendar_icon(ShmBuffer *b, int x, int y, int w, int h,
                             double scale, HostColor color, int clip_x0,
                             int clip_y0, int clip_x1, int clip_y1);
void host_draw_options_icon(ShmBuffer *b, int x, int y, int w, int h,
                            double scale, HostColor color, int clip_x0,
                            int clip_y0, int clip_x1, int clip_y1);
void host_draw_split_icon(ShmBuffer *b, int x, int y, int w, int h,
                          double scale, HostColor color, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1);
void host_draw_attention_icon(ShmBuffer *b, int x, int y, int w, int h,
                              double scale, HostColor color, int clip_x0,
                              int clip_y0, int clip_x1, int clip_y1);
int host_modified_slot_px(const Host *h);
void line_bounds(const char *text, size_t len, int line_index,
                        size_t *out_start, size_t *out_end);
size_t offset_for_line_text(const char *line, size_t len, int want_col);
int host_window_line_start_offset(Host *h, const ServiceViewEntry *ae,
                                         int line, int *out_start);
void host_occurrence_options_resolve(const Host *h, const char *buffer_key,
                                     HostOccurrenceOptions *out);
int host_occurrence_prepare_service(const Host *h,
                                    const ServiceViewEntry *ae,
                                    const ServiceView *v,
                                    int first_line, int rows,
                                    HostOccurrenceState *out);
int host_occurrence_prepare_core(const Host *h, int first_line, int rows,
                                 HostOccurrenceState *out);
void host_occurrence_draw_line(Host *h, ShmBuffer *b,
                               const HostOccurrenceState *st,
                               int line_index, const char *line_text,
                               size_t line_len, int text_x0, int row_y,
                               int scroll_x, int clip_x0, int clip_x1);
int host_search_bar_state(const Host *h, HostSearchBarState *st);
int host_search_bar_geom(const Host *h, int win_w, HostSearchBarGeom *g);
void host_search_bar_draw_bar(Host *h, ShmBuffer *b);
int host_search_bar_pointer_click(Host *h, double lx, double ly);
int host_search_bar_service_line_start(const Host *h, const ServiceView *v,
                                    const ServiceViewEntry *ae, int line,
                                    int *out_start);
int host_search_bar_line_prepare(const HostSearchBarState *st, int line_index,
                              const char *line, size_t len,
                              int line_start, int has_line_start,
                              HostSearchBarLine *out);
void host_search_bar_draw_line_bg(Host *h, ShmBuffer *b,
                               const HostSearchBarState *st,
                               const HostSearchBarLine *ln,
                               const char *line, size_t len,
                               int text_x0, int row_y, int scroll_x,
                               int clip_x0, int clip_x1);
void host_search_bar_draw_line_current_text(Host *h, ShmBuffer *b,
                                         const HostSearchBarLine *ln,
                                         const char *line, size_t len,
                                         int text_x0, double baseline,
                                         int scroll_x, int clip_x0,
                                         int clip_x1, int row_y);
int host_service_cursor_display_col(Host *h, const ServiceView *v,
                                           const ServiceViewEntry *ae,
                                           int *out_line,
                                           int *out_point_offset,
                                           int *out_point_col);
void host_draw_selection_span(Host *h, ShmBuffer *b, int text_x0,
                                     int row_y, int row_h, int scroll_x,
                                     int clip_x0, int clip_x1, int col0,
                                     int col1);
int host_core_selection_line(Host *h, int line, const char *line_text,
                                    size_t line_len, int *col0, int *col1);
SyntaxLang syntax_detect_language(const char *name, const char *alt);
SyntaxLang syntax_detect_first_line(const char *text, size_t len);
SyntaxLang syntax_detect_effective(const char *name, const char *alt,
                                   const char *text, size_t len);
SyntaxLang host_entry_syntax_language(const ServiceViewEntry *e);
SyntaxLang host_view_buffer_syntax_language(const ServiceView *v);
SyntaxLang host_core_syntax_language(Host *h);
SyntaxLang host_entry_effective_language(const Host *h,
                                         const ServiceViewEntry *e);
SyntaxLang host_view_buffer_effective_language(const Host *h,
                                               const ServiceView *v);
SyntaxLang host_core_effective_language(Host *h);
int host_outline_override_get(const Host *h, const char *key);
int host_outline_heading_class(const char *line, size_t len);
int host_outline_line_color(const Host *h, const char *line, size_t len,
                            HostColor *out);
void host_mode_from_syntax(SyntaxLang lang, const char *surface,
                                  int modified, HostModeInfo *mi);
void host_mode_info_for_entry(const ServiceViewEntry *e,
                                     HostModeInfo *mi);
void host_mode_info_for_entry_ctx(const Host *h,
                                  const ServiceViewEntry *e,
                                  HostModeInfo *mi);
int host_mode_info_current(Host *h, HostModeInfo *mi,
                                  const ServiceViewEntry **out_entry,
                                  const ServicePane **out_pane);
int host_mode_info_for_service_pane(const ServiceView *v,
                                    const ServicePane *p,
                                    HostModeInfo *mi, int *out_focused);
int host_mode_info_for_service_pane_with_host(const Host *h,
                                              const ServiceView *v,
                                              const ServicePane *p,
                                              HostModeInfo *mi,
                                              int *out_focused);
int host_pane_base_rows(const ServicePane *p);
int host_pane_is_dir(const Host *h, const ServicePane *p);
int host_pane_is_processes(const Host *h, const ServicePane *p);
int host_pane_render_rows(const Host *h, const ServicePane *p);
int host_pane_modeline_rows(const Host *h, const ServicePane *p);
int host_pane_modeline_hidden(const Host *h, const ServicePane *p);
int host_pane_output_footer_rows(const Host *h, const ServicePane *p);
int host_pane_modeline_y0(const Host *h, const ServicePane *p);
int host_local_content_rows(const Host *h);
int host_local_content_y0(const Host *h);
int host_modeline_row_height(const Host *h);
int host_pane_focus_top_height(const Host *h);
double host_font_zoom_scale(const Host *h);
double host_close_x_scale(const Host *h);
int host_pane_modeline_geom(const Host *h, const ServiceView *v,
                            const ServicePane *p, int pane_x0, int pane_y0,
                            int pane_x1, int pane_y1,
                            HostModelineGeom *g);
int host_core_modeline_geom(const Host *h, HostModelineGeom *g);
void host_draw_modeline_row(Host *h, ShmBuffer *b, const HostModeInfo *mi,
                            const HostModelineGeom *g, int focused,
                            const char *label, const char *dir,
                            const ServiceViewEntry *code_entry);
/* Same modeline row, with label bytes from accent_at onward drawn in the
 * palette accent (prompt_border); accent_at < 0 draws the whole label fg.
 * input_fill uses the shared prompt input fill for an inline modeline input. */
void host_draw_modeline_row_accent(Host *h, ShmBuffer *b,
                                   const HostModeInfo *mi,
                                   const HostModelineGeom *g, int focused,
                                   const char *label, int accent_at,
                                   int input_fill, const char *dir,
                                   const ServiceViewEntry *code_entry);
/* Todo 167/169 column indicator overlay helpers (host_render.c); display_col
 * is 0-based (flush-left display column 0 shows C0). */
int host_column_indicator_geom(int clip_x0, int clip_y0, int clip_x1,
                               int clip_y1, double cell_w, int line_h,
                               int scale, int display_col,
                               HostColumnIndicatorGeom *g);
int host_column_indicator_service_pane_geom(const Host *h,
                                            const ServiceView *v,
                                            const ServicePane *p,
                                            int width_px,
                                            HostColumnIndicatorGeom *g);
int host_column_indicator_local_geom(const Host *h, int width_px,
                                     HostColumnIndicatorGeom *g);
void host_draw_column_indicator(Host *h, ShmBuffer *b,
                                const HostColumnIndicatorGeom *g);
uint64_t host_column_indicator_scene_hash(uint64_t ph,
                                          const HostColumnIndicatorGeom *g);
void host_draw_close_x_glyph(ShmBuffer *b, int cx, int cy, double scale,
                             HostColor color, int clip_x0, int clip_y0,
                             int clip_x1, int clip_y1);
void host_draw_modeline_close_icon(ShmBuffer *b, int x, int y, int w, int h,
                                   double scale, HostColor color, int clip_x0,
                                   int clip_y0, int clip_x1, int clip_y1);
void host_draw_dir_clear_icon(ShmBuffer *b, int x, int y, int size,
                              int scale, HostColor color, int clip_x0,
                              int clip_y0, int clip_x1, int clip_y1);
int host_modeline_dir_text(const Host *h, const ServiceViewEntry *e, char *out,
                           size_t cap);
int host_modeline_core_dir_text(const Host *h, char *out, size_t cap);
int host_modeline_dir_hit_at(const Host *h, double lx, double ly,
                             int *out_pane_index, int *out_seg,
                             int *out_in_dir);
int host_modeline_dir_click_request(Host *h, int pane_index, int seg,
                                    const char *source);
int host_modeline_dir_segment_path(const Host *h, int pane_index, int seg,
                                   char *out, size_t cap);
int host_modeline_dir_pointer_redraw(const Host *h, double lx, double ly);
/* Shared dir-link helpers for modeline and Code Overview session dirs. */
int host_path_dir_fit_tail(const char *raw, int max_cols, char *out,
                           size_t cap);
int host_path_dir_fit_head(const char *raw, int max_cols, char *out,
                           size_t cap);
int host_path_dir_fit_window(const char *disp, int max_cols,
                             int *out_vis_start, int *out_ellipsis,
                             int *out_vis_cols);
int host_path_dir_tokens(const char *disp, HostPathDirTok *toks,
                         int max_toks, int *out_count);
int host_path_dir_segments(const char *disp, int max_cols,
                           int *out_fit_cols, int *out_start, int *out_width,
                           int *out_tok, int max_segs, int *out_count);
int host_path_dir_token_path(const char *disp, const char *abs, int tok_index,
                             char *out, size_t cap);
uint64_t host_path_dir_fingerprint(const char *s);
size_t host_path_dir_byte_at_col(const char *fit, int col);
void host_path_dir_clean_text(const char *src, char *out, size_t cap);
int host_attention_dir_hit_at(Host *h, double lx, double ly,
                              int *out_session_index, int *out_seg,
                              int *out_in_dir, char *out_target,
                              size_t out_cap);
int host_attention_dir_pointer_redraw(const Host *h, double lx, double ly);
double host_code_meta_font_scale(void);
int host_code_meta_font_px(const Host *h);
int host_hover_tooltip_layout(const char *kind, const char *text,
                              int font_px, int line_h, double cell_w,
                              int scale, int width, int height,
                              int right_edge, HostHoverTooltipGeom *g);
int host_hover_tooltip_geom(const Host *h, int width, int height,
                            HostHoverTooltipGeom *g);
int host_hover_command_text(const Host *h, char *text, size_t text_cap,
                            char *log_text, size_t log_cap);
int host_context_menu_hover_command(const Host *h, double lx, double ly,
                                    char *out, size_t cap);
int host_execute_hover_command(Host *h, double lx, double ly, char *out,
                               size_t cap);
int host_prompt_panel_hover_command(const Host *h, double lx, double ly,
                                    char *out, size_t cap);
int host_prompt_overlay_hover_command(const Host *h, double lx, double ly,
                                      char *out, size_t cap);
int host_assist_hover_command(const Host *h, double lx, double ly, char *out,
                              size_t cap);
int host_processes_hover_command(const Host *h,
                                 const ServiceViewEntry *ae,
                                 const ServicePane *p, int cell_row,
                                 int logical_col, char *out, size_t cap);
int host_vc_hover_command(const Host *h, double lx, double ly, char *out,
                          size_t cap);
int host_code_time_hover_at(const Host *h);
int host_code_model_hover_at(const Host *h);
int host_code_right_padded_text_x1(const Host *h,
                                   const ServiceViewEntry *ae,
                                   int text_x0, int x1, int has_v);
int host_code_model_span(const Host *h, const ServiceViewEntry *ae,
                         const ServiceRow *row, const char *kind,
                         int text_x0, int text_x1, int x0, int x1, int s,
                         double *out_x0, double *out_x1);
int host_code_meta_agent_text(const ServiceViewEntry *ae,
                              const ServiceRow *row, char *out, size_t cap);
void host_draw_hover_tooltip(Host *h, ShmBuffer *b);
uint64_t host_hover_tooltip_scene_hash(uint64_t ph,
                                       const HostHoverTooltipGeom *g);
int host_code_modeline_hit_at(const Host *h, double lx, double ly,
                              int *out_pane_index, int *out_control);
int host_code_modeline_click(Host *h, double lx, double ly,
                             const char *source);
void host_mode_comment_tokens(const char *lang, char *line,
                                     size_t linecap, char *block,
                                     size_t blockcap);
void host_draw_mode_icon(Host *h, ShmBuffer *b, int kind,
                                const char *icon_name, const char *badge,
                                int x, int y, int size, int scale,
                                HostColor color, int clip_x0, int clip_y0,
                                int clip_x1, int clip_y1);
FT_ULong host_icon_font_codepoint(const char *icon_name);
int host_icon_font_ensure(Host *h);
void host_icon_font_free(Host *h);
void syntax_fetch_line(Host *h, const char *doc, SyntaxLang lang,
                              int line_no, const char *src, size_t len,
                              const SyntaxSpan **out_spans, int *out_n);
void draw_expanded_line_colored(Host *h, ShmBuffer *b, const char *src,
                                size_t len, double pen_x, double baseline,
                                int clip_x0, int clip_y0, int clip_x1,
                                int clip_y1, int is_buffer,
                                const SyntaxSpan *spans, int n_spans,
                                int ts_classes, int scroll_cells,
                                HostColor base_color);
void draw_expanded_line(Host *h, ShmBuffer *b, const char *src,
                               size_t len, double pen_x, double baseline,
                               int clip_x0, int clip_y0, int clip_x1,
                               int clip_y1, int is_buffer,
                               const SyntaxSpan *spans, int n_spans,
                               int ts_classes, int scroll_cells);
HostTsSlot *host_ts_active_slot(Host *h);
void host_ts_cleanup(Host *h);
int host_ts_key_same(const char *doc_key, uint64_t revision,
                            uint32_t start, uint32_t end,
                            const char *key2, uint64_t revision2,
                            uint32_t start2, uint32_t end2);
int host_ts_poll_async(Host *h);
int host_ts_is_pending(const Host *h);
int host_ts_cancel(Host *h);
int host_ts_take_line(Host *h, int line_index, const char *line,
                             size_t len, const SyntaxSpan **out_spans,
                             int *out_n);
void host_syntax_status_log(Host *h);
int count_lines(const char *text, size_t len);
void core_cursor_line_col(const Host *h, int *out_line, int *out_col);
int host_pane_content_cols(const ServicePane *p);
int host_gutter_number_width(int line_count);
int host_entry_line_count_for_gutter(Host *h,
                                            const ServiceViewEntry *ae);
int host_entry_gutter_cols(const Host *h,
                                  const ServiceViewEntry *ae);
int host_pane_content_cols_for(const Host *h, const ServicePane *p,
                                      const ServiceViewEntry *ae);
int host_service_local_gutter_cols(const Host *h,
                                          const ServiceView *v);
int host_service_local_content_cols(const Host *h,
                                           const ServiceView *v);
int host_core_line_count(const Host *h);
int host_core_gutter_cols(const Host *h);
int host_core_content_cols(const Host *h);
/* Assist sidebar shell + contextual summary (host_assist.c). */
int host_assist_layout(Host *h, int frame_cols, int W, int s);
void host_assist_prepare(Host *h);
void host_assist_draw(Host *h, ShmBuffer *b);
void host_assist_state_load(Host *h);
int host_assist_script(Host *h, const char *arg, const char *source);
int host_assist_code_subagents_filter_toggle(Host *h, const char *source);
int host_assist_close_for_pane_max(Host *h, const char *source);
int host_assist_set_enabled(Host *h, int enabled, const char *source,
                            const char *event);
int host_assist_contains(const Host *h, double lx, double ly);
int host_assist_scroll_by(Host *h, int delta, const char *source);
int host_assist_scroll_to(Host *h, int pos, const char *source);
int host_assist_scroll_section_to(Host *h, const char *key, int pos,
                                  const char *source);
int host_assist_scrollbar_hit(const Host *h, int bx, int by,
                              HostScrollbarGeom *g, int *target,
                              char *pane, size_t cap);
int host_assist_scroll_at(Host *h, double lx, double ly, int delta,
                          const char *source);
int host_assist_hit_action(const Host *h, double lx, double ly);
void host_assist_pointer_click(Host *h, double lx, double ly);
int host_assist_separator_at(const Host *h, double lx, double ly);
int host_assist_drag_start(Host *h);
void host_assist_drag_motion(Host *h, double lx, double ly, const char *source);
void host_assist_drag_tick(Host *h);
void host_assist_drag_release(Host *h);
void host_assist_drag_cancel(Host *h, const char *reason);
void host_assist_log(Host *h, const char *source, const char *event, int force);
uint64_t host_assist_band_hash(const Host *h, int band_y, int band_h);
/* Async VC result hook called by host_vc_poll before stale-result handling:
 * consumes Assist's own vc info snapshot result (returns 1) and mirrors
 * viewer info/status/log/diff branch/head/dirty into the cached snapshot. */
int host_assist_vc_result(Host *h, const ServiceVcResult *res,
                          const char *source);
int host_gutter_text_x0(const Host *h, int x0, int gutter_cols);
void host_build_status(Host *h, char *out, size_t cap);
int host_visual_modal_active(const Host *h);
int host_partial_redraw_allowed(const Host *h);
void host_render_caches_clear(Host *h);
void host_render_caches_free(Host *h);
const HostGlyphEntry *host_glyph_get(Host *h, FT_UInt glyph_id, int px);
const HostGlyphEntry *host_glyph_get_face(Host *h, FT_Face face,
                                                 FT_UInt glyph_id, int px);
const HostGlyphEntry *host_glyph_get_color(Host *h, FT_Face face,
                                           FT_UInt glyph_id, int target_px);
void host_note_ink(Host *h, ShmBuffer *b, int px, int py, int is_buffer);
void host_blit_glyph(Host *h, ShmBuffer *b, const HostGlyphEntry *ge,
                     int origin_x, int origin_y, int clip_x0, int clip_y0,
                     int clip_x1, int clip_y1, HostColor color,
                     int is_buffer);
void host_blit_color_glyph(Host *h, ShmBuffer *b,
                           const HostGlyphEntry *ge, int origin_x,
                           int origin_y, int clip_x0, int clip_y0,
                           int clip_x1, int clip_y1, int is_buffer);
int host_fallback_resolve(Host *h, uint32_t cp, FT_Face *out_face,
                          FT_UInt *out_glyph, int *out_color);
void host_fallback_free(Host *h);
const HostExpansionEntry *host_expand_get(Host *h, const char *src,
                                          size_t len);
int host_shape_get(Host *h, const char *text, size_t len,
                   const hb_glyph_info_t **out_infos,
                   const hb_glyph_position_t **out_positions,
                   unsigned int *out_count);
uint64_t host_view_visual_hash(const Host *h);
void host_log_gutter(const Host *h, const char *surface,
                            const char *pane, const char *view, int lines,
                            int number_width, int gutter_cols, int x0,
                            int gutter_right, int text_x0, int top,
                            int first_line, int scroll_x, int active_line,
                            int focused);
int host_gutter_line_blank(const char *line, size_t len);
int host_gutter_content_rows(int total_lines, int first_line,
                             int content_rows);
void host_draw_gutter_number(Host *h, ShmBuffer *b, int x0,
                                    int gutter_right, int number_width,
                                    int line_no, int row_y, int clip_y0,
                                    int clip_y1, HostColor color);
int host_pane_max_scroll_x_metrics(Host *h, const ServiceView *v,
                                          const ServicePane *p,
                                          const ServiceViewEntry *ae,
                                          int *out_maxw);
int host_pane_max_scroll_x(Host *h, const ServiceView *v,
                                  const ServicePane *p,
                                  const ServiceViewEntry *ae);
int host_pane_scroll_x_clamped(Host *h, const ServiceView *v,
                                      const ServicePane *p,
                                      const ServiceViewEntry *ae);
int host_service_local_max_scroll_x_metrics(Host *h,
                                                   const ServiceView *v,
                                                   int *out_maxw);
int host_service_local_max_scroll_x(Host *h, const ServiceView *v);
int host_core_max_scroll_x_metrics(Host *h, int *out_maxw);
int host_core_max_scroll_x(Host *h);
void update_scroll(Host *h);
int host_scroll_by(Host *h, int delta);
int host_scroll_service_pane(Host *h, const ServicePane *p, int delta);
int host_scroll_page_key_dir(const char *seq);
/* Display/view ("div") buffer loose standard (todo 125): every non-editable
 * display buffer gets q safe bury plus usual line/page/Home/End scroll keys
 * (Space/Backspace page aliases here; C-v/A-v/Page_Down/Page_Up); never used
 * for editable buffers/prompts. New display buffers must follow this rule. */
int host_display_page_key_dir(const char *seq);
/* Host visual (non-editable/UI) text selection. */
void host_visual_frame_begin(Host *h, int w, int hgt);
void host_visual_frame_end(Host *h);
void host_visual_note_run(Host *h, const char *text, size_t len, double pen_x,
                          double baseline, double scale, int clip_x0,
                          int clip_y0, int clip_x1, int clip_y1);
void host_visual_note_fill(Host *h, ShmBuffer *b, int x0, int y0, int x1,
                           int y1);
void host_visual_draw_selection(Host *h, ShmBuffer *b);
void host_visual_cleanup(Host *h);
int host_visual_active(const Host *h);
int host_visual_pointer_press(Host *h, uint32_t serial, int click_type,
                              int shift, double lx, double ly);
int host_visual_pointer_motion(Host *h, double lx, double ly);
int host_visual_pointer_drag_finish(Host *h, const char *reason);
int host_visual_pending_click(const Host *h);
void host_visual_take_pending_click(Host *h, uint32_t *serial, int *click_type,
                                    int *shift, double *lx, double *ly);
void host_visual_cancel_pending(Host *h, const char *reason);
void host_visual_clear(Host *h, const char *reason);
int host_visual_selection_text(Host *h, char **out, size_t *outlen,
                               int *truncated, int *out_lines);
int host_visual_copy_clipboard(Host *h, const char *source, const char *key);
int host_service_selection_line(Host *h, const ServiceViewEntry *ae,
                                  const ServiceView *v, int line,
                                  const char *line_text, size_t line_len,
                                  int *col0, int *col1);
int host_service_edit_point_state(Host *h, const ServiceView *v,
                                         const ServiceViewEntry **out_ae,
                                         int *out_line, int *out_goal_col,
                                         int *out_offset,
                                         int *out_has_offset, int *out_rows,
                                         int *out_lines,
                                         const char **out_text);
int host_scroll_page_dir(Host *h, int dir, const char *source,
                                const char *seq);
HostCmdResult host_recenter_action(Host *h, const char *source,
                                          const char *seq);
HostCmdResult host_dir_pane_edge_action(Host *h, int bottom,
                                               const char *source,
                                               const char *seq);
HostCmdResult host_pane_edge_action(Host *h, int bottom, const char *source,
                                           const char *seq);
int host_scroll_page_key(Host *h, const char *seq, const char *source);
int axis_parse_name(const char *name, uint32_t *out);
int axis_is_touchpad(uint32_t source);
void axis_velocity_reset(Host *h);
void host_axis_abort_motion(Host *h, const char *reason);
void host_axis_fling_start(Host *h, double velocity,
                                  const char *trigger);
void host_axis_source(Host *h, uint32_t source);
void host_axis_stop_script(Host *h, uint32_t axis, int has_time,
                                  double time_ms);
void host_axis_discrete(Host *h, uint32_t axis, int32_t discrete);
void host_axis_value120(Host *h, uint32_t axis, int32_t value120);
int axis_wheel_notch_scale(uint32_t source);
void host_pointer_axis_event_script(Host *h, double vtime,
                                           uint32_t time_raw, uint32_t axis,
                                           wl_fixed_t value);
int host_scroll_async_active(const Host *h);
int host_scroll_async_enqueue(Host *h, const char *pane_id, int dy, int dx);
int host_scroll_async_pump(Host *h);
int host_scroll_async_wake_needed(const Host *h);
int host_scroll_async_complete(Host *h);
int host_scroll_async_drain(Host *h);
void host_scroll_async_frame_release(Host *h, const char *reason);
void host_scroll_log_summary(Host *h);
int host_scroll_flush(Host *h);
/* Ordered non-blocking interactive input queue (host_input_queue.c). */
int host_input_enable(Host *h);
int host_input_async_enabled(const Host *h);
int host_input_has_work(const Host *h);
int host_input_inflight(const Host *h);
int host_input_barrier(Host *h);
void host_input_pump(Host *h, double t_poll, double t_view);
void host_input_post_pump(Host *h);
void host_input_abort(Host *h, const char *reason);
void host_input_shutdown(Host *h);
int host_input_apply_async_eligible(Host *h, const char *event_json);
int host_input_window_async_eligible(Host *h, const char *op,
                                     const char *fields_json);
int host_input_enqueue_apply(Host *h, const char *event_json);
int host_input_enqueue_window(Host *h, const char *op,
                              const char *fields_json);
int host_input_replace_window(Host *h, const char *op, const char *needle,
                              const char *fields_json);
int host_input_sync_apply(Host *h, const char *event_json);
void host_axis_fling_tick(Host *h, double dt_ms);
void host_axis_fling_advance_script(Host *h, double ms);
void layout_sync(Host *h);
void layout_sync_pre_service(Host *h);
void host_man_status_clean(const Host *h, char *out, size_t cap,
                                  int include_page);
void draw_buffer_rows(Host *h, ShmBuffer *b);
void draw_cursor(Host *h, ShmBuffer *b);
void draw_status(Host *h, ShmBuffer *b);
const ServiceListingEntry *host_dir_find_entry(
    const ServiceViewEntry *ae, const ServiceRow *r);
const ServicePane *host_confirm_pane(const Host *h);
int host_confirm_shift_rows(const Host *h, const ServicePane *p);
int host_confirm_dialog_geom(const Host *h, int W, int H,
                                    HostConfirmDialogGeom *g);
int host_confirm_dialog_hit(const Host *h, double lx, double ly);
void host_confirm_draw_button(Host *h, ShmBuffer *b,
                                     const HostPalette *pal,
                                     const HostConfirmDialogGeom *g,
                                     int choice, int selected, int hovered);
int host_prompt_is_file_kind(const Host *h);
void draw_file_prompt_overlay(Host *h, ShmBuffer *b);
void host_restart_request(Host *h, const char *source);
void host_toplevel_close_request(Host *h);
int host_window_control_at(const Host *h, double lx, double ly);
uint32_t host_window_resize_edges_at(const Host *h, double lx, double ly);
void host_window_control_center(const Host *h, int which,
                                       double *lx, double *ly);
int host_window_control_action(Host *h, int which, const char *source);
int host_assist_control_at(const Host *h, double lx, double ly);
void host_assist_control_center(const Host *h, double *lx, double *ly);
int host_assist_control_action(Host *h, const char *source);
int host_calendar_control_at(const Host *h, double lx, double ly);
void host_calendar_control_center(const Host *h, double *lx, double *ly);
int host_calendar_control_action(Host *h, const char *source);
int host_calendar_control_geom(const Host *h, double *x0, double *y0,
                               double *w, double *h_out);
int host_split_control_geom(const Host *h, double *x0, double *y0,
                            double *w, double *h_out);
int host_split_control_at(const Host *h, double lx, double ly);
void host_split_control_center(const Host *h, double *lx, double *ly);
int host_split_control_action(Host *h, const char *source);
int host_options_control_geom(const Host *h, double *x0, double *y0,
                              double *w, double *h_out);
int host_options_control_at(const Host *h, double lx, double ly);
void host_options_control_center(const Host *h, double *lx, double *ly);
int host_options_control_action(Host *h, const char *source);
/* Host-only top-bar local-time clock helpers (host_platform.c). */
int host_topbar_clock_parse(const char *text, char out[8]);
int host_topbar_clock_format(int hh, int mm, char out[8]);
int host_topbar_clock_remaining_ms(int sec, long nsec);
int host_topbar_clock_resolve(const Host *h, char out[8], char source[8],
                              int *env_state);
int host_topbar_clock_enabled(const Host *h);
int host_topbar_clock_geom(const Host *h, double *x0, double *y0,
                           double *w, double *h_out);
void host_topbar_clock_sync(Host *h, int from_loop);
int host_topbar_clock_wake_ms(void);
int host_attention_control_geom(const Host *h, double *x0, double *y0,
                                double *w, double *h_out);
int host_attention_control_at(const Host *h, double lx, double ly);
void host_attention_control_center(const Host *h, double *lx, double *ly);
int host_attention_control_action(Host *h, const char *source);
void host_build_generation_init(Host *h);
int host_build_generation_poll(Host *h, int force, const char *source);
void host_build_generation_tick(Host *h, double now_ms);
int host_generation_control_visible(const Host *h);
int host_generation_control_geom(const Host *h, double *x0, double *y0,
                                 double *w, double *h_out);
int host_generation_control_at(const Host *h, double lx, double ly);
void host_generation_control_center(const Host *h, double *lx, double *ly);
int host_generation_control_action(Host *h, const char *source);
void draw_window_controls(Host *h, ShmBuffer *b);
int host_modeline_icon_hit(Host *h, double lx, double ly);
int host_modeline_pane_at(const Host *h, double lx, double ly,
                          int *out_index);
/* Todo 133 prominent "Buffer modified on disk" popup geometry/draw/hit/actions. */
#define HOST_DISK_POPUP_TEXT "Buffer modified on disk"
#define HOST_DISK_POPUP_ACCENT_LOGICAL 6
int host_disk_popup_eligible(const ServiceViewEntry *ae);
int host_disk_popup_layout(const Host *h, const ServiceViewEntry *ae,
                           const ServicePane *p, int pane_x0, int pane_y0,
                           int pane_x1, int pane_y1, int content_y0,
                           int content_rows, HostDiskPopupGeom *g);
int host_disk_popup_pane_geom(const Host *h, const ServiceView *v,
                              const ServicePane *p, HostDiskPopupGeom *g);
int host_disk_popup_local_geom(const Host *h, HostDiskPopupGeom *g);
void host_disk_popup_draw_geom(Host *h, ShmBuffer *b,
                               const HostDiskPopupGeom *g);
int host_disk_popup_pane_hit(const Host *h, const ServiceView *v,
                             const ServicePane *p, double lx, double ly,
                             HostDiskPopupGeom *g, int *out_region);
int host_disk_popup_hit_at(const Host *h, double lx, double ly,
                           HostDiskPopupGeom *g, int *out_region);
int host_disk_popup_pointer_press(Host *h, double lx, double ly,
                                  const char *source);
int host_disk_popup_pointer_hover(const Host *h, double lx, double ly);
int host_disk_popup_action(Host *h, const HostDiskPopupGeom *g, int btn,
                           const char *source);
int host_disk_popup_script(Host *h, char *rest);
void host_disk_popup_log_sync(Host *h);
int host_disk_popup_scene_hash(uint64_t ph,
                               const HostDiskPopupGeom *g);
/* Todo 160 Bred-style right-click context menu: geometry/draw/hit/keys/actions. */
int host_context_menu_open(Host *h, double lx, double ly, const char *source);
void host_context_menu_cancel(Host *h, const char *reason, const char *source);
int host_context_menu_active(const Host *h);
int host_context_menu_layout(Host *h);
int host_context_menu_pointer_press(Host *h, double lx, double ly,
                                    const char *source);
int host_context_menu_pointer_hover(Host *h, double lx, double ly,
                                    const char *source);
int host_context_menu_pointer_axis(Host *h, double dx, double dy,
                                   const char *source);
int host_context_menu_cursor_hit(const Host *h, double lx, double ly);
int host_context_menu_click_target(const Host *h, int *line, int *col);
int host_context_menu_key(Host *h, const char *key, const char *source);
int host_context_menu_right_press(Host *h, double lx, double ly,
                                  const char *source);
void host_context_menu_right_release(Host *h, const char *source);
void host_context_menu_validate(Host *h);
void host_context_menu_draw(Host *h, ShmBuffer *b);
uint64_t host_context_menu_scene_hash(uint64_t ph, const Host *h);
int host_context_menu_script(Host *h, char *rest);
int host_context_code_at_click(const Host *h, const ServiceViewEntry *ae,
                               int line, int col);
int host_modeline_close_pane_at(const Host *h, double lx, double ly,
                                int *out_index);
int host_modeline_close_request(Host *h, int pane_index,
                                const char *source);
void host_modeline_label(const HostModeInfo *mi, const char *name, char *out,
                         size_t cap);
void host_path_short_home(const char *raw, char *out, size_t cap);
void render_buffer(Host *h, ShmBuffer *b);
int write_ppm(const ShmBuffer *b, const char *path);
const char *host_cursor_kind_name(int kind);
void host_cursor_config_resolve(Host *h);
void host_cursor_load(Host *h);
int host_cursor_metrics(Host *h, int kind, HostCursorMetrics *m);
void host_cursor_apply(Host *h, int kind);
void host_cursor_leave(Host *h, uint32_t serial);
void host_cursor_cleanup(Host *h);
void buffers_destroy(Host *h);
int buffer_alloc_all(Host *h);
extern volatile sig_atomic_t g_host_stop_signal;
void host_signal_handler(int sig);
int host_stop_requested(void);
void host_write_window_state(Host *h);
int host_dispatch(Host *h, int timeout_ms);
int host_present_ready(Host *h);
int host_ensure_xkb_keymap(Host *h);
extern const struct wl_keyboard_listener keyboard_listener;
int json_escape_string(const char *src, char *dst, size_t cap);
int host_send_apply_json(Host *h, const char *event_json);
int host_window_op_omit_base_seq(const char *op);
int host_send_window_request(Host *h, const char *op,
                                    const char *fields_json);
int host_send_window_request_readonly(Host *h, const char *op,
                                             const char *fields_json);
int host_active_view_cols(Host *h);
int host_hscroll_to(Host *h, int x, const char *source,
                           const char *action);
int host_hscroll_by(Host *h, int delta, const char *source,
                           const char *action);
int host_session_cycle(Host *h, int dir, const char *action);
int host_session_select(Host *h, const char *target,
                               const char *action);
void host_prompt_log(Host *h, const char *event);
void host_prompt_history_load(Host *h);
void host_prompt_history_save(Host *h);
void host_code_history_load(Host *h);
void host_prompt_error_log(Host *h, const char *reason);
int host_file_path_has_control(const char *s);
int host_path_join(char *out, size_t cap, const char *a,
                          const char *b);
void host_file_root_init(Host *h);
int host_entry_current_dir(const Host *h, const ServiceViewEntry *e,
                           char *out, size_t cap);
int host_active_current_dir(const Host *h, char *out, size_t cap);
int host_current_dir_abs(const Host *h, const char *cur, char *out,
                         size_t cap);
int host_dir_matches_work(const Host *h, const char *dir, const char *work);
void host_current_dir_log(const Host *h, const char *kind, const char *source,
                          const char *event);
int host_current_dir_script(Host *h, char *rest);
int host_recent_add_path(Host *h, int is_dir, const char *raw,
                                const char *source);
void host_prompt_clear(Host *h, const char *event);
/* Park a buffer-owned Code prompt when switching views/buffers; other prompt
 * kinds keep the existing cancel behavior. */
void host_prompt_suspend_for_switch(Host *h, const char *reason);
void host_prompt_open(Host *h, const char *kind, const char *target,
                             const char *view, const char *session,
                             const char *text);
/* Todo 159: open the open-file prompt with Bred universal-argument at-point
 * detection (arg == 4 enables path/URL at cursor; source key|command). */
int host_prompt_open_file(Host *h, int universal_arg, const char *source);
void host_universal_reset(Host *h);
int host_universal_take(Host *h, const char *command);
int host_universal_current(const Host *h);
void host_universal_press(Host *h, const char *source);
void host_prompt_set_text(Host *h, const char *text, size_t cursor);
void host_prompt_cleanup(Host *h);
void host_prompt_parked_free(Host *h);
void host_search_poll(Host *h);
void host_search_log_status(Host *h, const char *source);
/* Todo 068 workspace-symbol and references query overlays. */
void host_symbols_poll(Host *h);
void host_symbols_cleanup(Host *h);
int host_symbols_script(Host *h, const char *cmd, char *rest);
void host_symbols_note_prompt_edit(Host *h);
int host_workspace_symbol_open(Host *h, const char *source);
void host_workspace_symbol_text_changed(Host *h, const char *event);
int host_workspace_symbol_start(Host *h, const char *query, const char *source);
void host_workspace_symbol_move(Host *h, int delta, int page, const char *source);
void host_workspace_symbol_select_index(Host *h, int index,
                                       const char *candidate_id,
                                       const char *source);
int host_workspace_symbol_activate(Host *h, const char *source, int split);
void host_workspace_symbol_cancel(Host *h, const char *source);
void host_workspace_symbol_log_status(Host *h, const char *source);
int host_workspace_symbol_closing(Host *h, const char *event);
int host_find_references(Host *h, const char *symbol, const char *path,
                         int include_declaration, int limit, int timeout_ms,
                         const char *source);
void host_references_move(Host *h, int delta, int page, const char *source);
void host_references_select_index(Host *h, int index,
                                  const char *candidate_id,
                                  const char *source);
int host_references_activate(Host *h, const char *source, int split);
void host_references_cancel(Host *h, const char *source);
void host_references_log_status(Host *h, const char *source);
int host_references_closing(Host *h, const char *event);
int host_workspace_symbol_count(const Host *h);
int host_references_count(const Host *h);
void host_search_set_prompt_text(Host *h, const char *text,
                                        const char *event);
int host_search_start(Host *h, const char *source);
void host_search_open_prompt(Host *h, int regex, const char *source);
void host_search_open_prompt_kind(Host *h, int kind, int regex, int recurse,
                                  const char *source);
void host_search_history_recall(Host *h, int dir);
int host_search_files_recurse_default(const Host *h);
int host_search_rerun(Host *h, const char *source);
int host_search_open_selected_other(Host *h, const char *source);
void host_search_submit_query(Host *h, const char *source);
void host_search_submit_path(Host *h, const char *source);
void host_search_cancel_ui(Host *h, const char *source);
void host_search_move(Host *h, int delta, const char *event);
void host_search_select_index(Host *h, int index, const char *event);
int host_search_open_selected(Host *h, const char *source);
int host_search_active(const Host *h);
int host_view_search_active(const Host *h);
int host_view_search_target_valid(const Host *h);
int host_view_search_key_local(const char *seq);
int host_view_search_begin(Host *h, const char *source, int backward);
int host_view_search_key(Host *h, const char *seq);
int host_view_search_text(Host *h, const char *text);
void host_view_search_exit_keep(Host *h, const char *source);
void host_view_search_reset(Host *h, const char *source);
int host_view_search_poll_result(Host *h, ServiceSearchResult *res);
void host_view_search_log_status(Host *h, const char *source);
size_t host_view_search_find_ci(const char *query, size_t qlen,
                                const char *text, size_t len, size_t from,
                                size_t *end_out);
void host_view_search_draw_matches(Host *h, ShmBuffer *b, const char *text,
                                   size_t len, int row_key, int field,
                                   double x_base, int row_y, int scroll_x,
                                   int clip_x0, int clip_x1);
int host_search_key(Host *h, const char *seq);
int host_search_text(Host *h, const char *text);
int host_search_page_key(Host *h, const char *seq, const char *source);
int host_search_scroll_by(Host *h, int delta, const char *source);
int host_search_hit_at(Host *h, double lx, double ly, int *out_index);
int host_search_path_hit_at(Host *h, double lx, double ly,
                            char *out_target, size_t out_cap);
int host_search_pointer_click(Host *h, double lx, double ly);
void host_search_title_text(const Host *h, char *out, size_t cap);
void host_search_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                           int x0, int y0, int x1, int y1, int content_y0,
                           int content_rows, int has_tabs, int focused);
void host_search_status_text(Host *h, char *out, size_t cap, int log_safe);
int host_man_parse_query(const char *text, char *page, size_t pagecap,
                                char *section, size_t seccap,
                                const char **reason);
int host_man_active(const Host *h);
void host_man_poll(Host *h);
int host_man_start(Host *h, const char *page, const char *section,
                          const char *source);
int host_man_open_prompt(Host *h, const char *source);
int host_man_show_or_prompt(Host *h, const char *source);
void host_man_prompt_set_text(Host *h, const char *text,
                                     const char *event);
void host_man_submit_prompt(Host *h, const char *source);
void host_prompt_history_add(Host *h, const char *command);
int host_man_page_rows(const Host *h);
void host_man_scroll_to(Host *h, int top, const char *action,
                               int delta, const char *source);
void host_man_section_move(Host *h, int delta, const char *source);
void host_man_section_select(Host *h, int index, const char *source);
void host_man_link_move(Host *h, int delta, const char *source);
int host_man_open_link(Host *h, int index, int has_index,
                              const char *source);
int host_man_refresh(Host *h, const char *source);
void host_man_log_status(Host *h, const char *source);
int host_man_pointer_click(Host *h, double lx, double ly,
                                  const char *source);
int host_man_link_hit_at(Host *h, double lx, double ly);
void host_man_cancel_ui(Host *h, const char *source);
int host_man_page_key(Host *h, const char *seq, const char *source);
int host_man_key(Host *h, const char *seq);
int host_man_pick_count(const Host *h);
int host_man_pick_selected(const Host *h);
int host_man_pick_top(const Host *h, int rows);
void host_man_pick_move(Host *h, int delta, const char *source);
int host_man_pick_activate(Host *h, int index, const char *source);
int host_man_pick_submit(Host *h, const char *source);
void host_man_pick_open(Host *h, const char *source);
/* Todo 039 VC/Git read viewer. */
int host_vc_active(const Host *h);
void host_vc_poll(Host *h);
void host_vc_cleanup(Host *h);
void host_vc_status_clean(const Host *h, char *out, size_t cap,
                                 int include_target);
void host_vc_modeline_label(const Host *h, const ServicePane *p, char *out,
                            size_t cap);
int host_vc_start(Host *h, const char *action, const char *path,
                         const char *mode, int limit, const char *source);
int host_vc_start_ex_public(Host *h, const char *action, const char *path,
                            const char *mode, const char *scope,
                            const char *commit, int untracked, int limit,
                            const char *source);
int host_vc_request_action(Host *h, const char *action,
                                  const char *source);
int host_vc_request_log(Host *h, const char *format, const char *search,
                        const char *range, int limit, const char *source);
int host_vc_open_log_search_prompt(Host *h, const char *format,
                                   const char *source);
void host_vc_submit_search_prompt(Host *h, const char *source);
int host_vc_refresh(Host *h, const char *source);
int host_vc_active_target_path(Host *h, char *out, size_t cap);
int host_vc_request_equal(Host *h, int branch, const char *source);
int host_vc_open_selected_commit(Host *h, int has_index, int index,
                                 const char *source);
int host_vc_commit_step(Host *h, int dir, const char *source);
int host_vc_hunk_move(Host *h, int delta, const char *source);
int host_vc_hunk_select(Host *h, int index, const char *source);
int host_vc_pane_edge(Host *h, int bottom, const char *source);
int host_vc_buffer_edge(Host *h, int end, const char *source);
int host_vc_open_source(Host *h, int index, int has_index, int other,
                               const char *source);
int host_vc_apply_hunk(Host *h, int reverse, const char *source);
int host_vc_page_rows(const Host *h);
void host_vc_scroll_to(Host *h, int top, const char *action,
                              int delta, const char *source);
int host_vc_body_lines(const Host *h);
void host_vc_log_status(Host *h, const char *source);
void host_vc_cancel_ui(Host *h, const char *source);
void host_vc_bury_ui(Host *h, const char *source);
int host_vc_pointer_click(Host *h, double lx, double ly,
                                 const char *source);
int host_vc_hunk_hit_at(Host *h, double lx, double ly);
int host_vc_log_hit_at(Host *h, double lx, double ly);
int host_vc_list_hit_at(Host *h, double lx, double ly);
int host_vc_page_key(Host *h, const char *seq, const char *source);
int host_vc_key(Host *h, const char *seq);
int host_vc_have_diff(const Host *h);
/* Bred VC parity commands (annotate/branch/stash/commit/reset/show/pull/main) */
int host_vc_request_annotate(Host *h, const char *source);
int host_vc_request_branch(Host *h, const char *source);
int host_vc_request_stash(Host *h, const char *source);
int host_vc_branch_add_prompt(Host *h, const char *source);
int host_vc_branch_select_main(Host *h, const char *source);
int host_vc_branch_select_current(Host *h, const char *source);
int host_vc_branch_switch_selected(Host *h, const char *source);
int host_vc_branch_update(Host *h, const char *source);
int host_vc_main(Host *h, const char *source);
int host_vc_pull(Host *h, const char *source);
int host_vc_stash_all(Host *h, const char *source);
int host_vc_stash_pop(Host *h, const char *source);
int host_vc_stash_apply_top(Host *h, const char *source);
int host_vc_stash_drop_top(Host *h, const char *source);
int host_vc_stash_open_selected(Host *h, const char *source);
int host_vc_stash_apply_selected(Host *h, const char *source);
int host_vc_stash_drop_selected(Host *h, const char *source);
void host_vc_open_commit_prompt(Host *h, const char *source);
int host_vc_status_shell(Host *h, const char *source);
int host_vc_submit_commit(Host *h, const char *message, const char *source);
void host_vc_commit_add_confirm(Host *h, const char *source);
int host_vc_commit_add_cancel(Host *h, const char *source);
void host_vc_open_reset_prompt(Host *h, const char *source);
int host_vc_reset_confirm(Host *h, const char *source);
int host_vc_show_head(Host *h, const char *source);
int host_vc_request_hub(Host *h, const char *source);
int host_vc_request_hub_json(Host *h, const char *source);
int host_vc_request_prs(Host *h, const char *source);
int host_vc_request_prs_json(Host *h, const char *source);
int host_vc_review_start(Host *h, const char *source);
int host_vc_review_submit_pr(Host *h, const char *pr_text, const char *source);
int host_vc_hub_mark_done(Host *h, const char *thread_id, const char *source);
int host_vc_hub_key(Host *h, const char *seq);
int host_vc_prs_key(Host *h, const char *seq);
int host_vc_hub_selected_action(Host *h, const char *action, const char *source);
int host_vc_prs_selected_action(Host *h, const char *action, const char *source);
int host_markdown_open_external_url(const char *url);
int host_open_external_path(const char *path);
uint64_t host_vc_scene_row_hash(const Host *h, int grid_row, int row_h);
void host_vc_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                              int x0, int y0, int x1, int y1, int content_y0,
                              int content_rows, int has_tabs, int focused);
/* Pane-local special view kind helpers (host_special_views.c). */
int host_special_kind_for_surface(const char *surface);
const char *host_special_surface_for_kind(int kind);
int host_special_focused_builtin_kind(const Host *h);
int host_special_pane_builtin_kind(const Host *h, const ServicePane *p);
int host_special_can_draw_pane(const Host *h, const ServicePane *p, int kind);
int host_special_builtin_live(const Host *h, int kind);
int host_special_builtin_surface_has_view(const Host *h, int kind);
const ServiceViewEntry *host_special_builtin_entry(const Host *h, int kind);
const char *host_special_builtin_view_id(const Host *h, int kind);
void host_special_sync_ui(Host *h);
void host_vc_commit_pending_ui(Host *h);
void host_special_begin_ui(Host *h, int kind, const char *pane_id);
void host_special_attach_ui(Host *h, int kind);
void host_special_reset_ui(Host *h);
int host_samples_command(Host *h, const char *source);
int host_samples_script(Host *h, char *rest);
int host_samples_active(const Host *h);
int host_samples_page_key(Host *h, const char *seq, const char *source);
int host_samples_key(Host *h, const char *seq);
int host_open_recent_prompt(Host *h);
int host_prompt_is_yesno(const char *kind);
int host_prompt_is_editable_kind(const Host *h);
int host_prompt_is_close_buffer(const char *kind);
int host_prompt_overlay_pointer_click(Host *h, double lx, double ly);
int host_prompt_overlay_cursor_hit(Host *h, double lx, double ly);
int host_prompt_panel_pointer_click(Host *h, double lx, double ly);
int host_prompt_panel_cursor_hit(Host *h, double lx, double ly);
void host_close_buffer_safe_target(const char *raw, char *out,
                                          size_t cap);
void host_close_buffer_result_log(Host *h, const char *phase,
                                         const char *source,
                                         const char *action,
                                         const char *choice,
                                         const char *view, const char *path,
                                         int ok, int response_ok,
                                         const char *code, int no_mutation);
int host_close_buffer_send(Host *h, const char *view_id,
                                  const char *safe_path, const char *source,
                                  const char *action, const char *choice);
int host_code_message_remove_send(Host *h, const char *view,
                                         const char *row_id, int row,
                                         const char *source);
int host_close_buffer_ui_target(Host *h, const char *source,
                                       const char *action);
void host_close_buffer_prompt_discard(Host *h, const char *source);
void host_close_buffer_prompt_open(Host *h, const char *safe_target,
                                   const char *view_id);
int host_entry_is_file_backed(const ServiceViewEntry *e);
int host_open_save_as_prompt(Host *h);
int host_send_save_request(Host *h, const char *source, int overwrite,
                           const char *path);
int host_service_revert_action(Host *h, const char *source);
int host_open_session_picker(Host *h);
void host_prompt_open_question(Host *h, const ServiceViewEntry *e);
void host_question_ui_reset(Host *h);
int host_question_ui_sync(Host *h, const ServiceViewEntry *e);
const ServiceQuestion *host_question_ui_question(const Host *h,
                                                 const ServiceViewEntry *e);
int host_question_ui_row_count(const Host *h, const ServiceQuestion *q);
int host_question_ui_panel_rows(const Host *h, const ServicePane *p);
int host_question_ui_row_map(const Host *h, const ServiceQuestion *q, int row,
                             int *kind, int *fi, int *oi);
int host_question_ui_toggle_option(Host *h, const ServiceViewEntry *e,
                                   const char *source, int fi, int oi);
void host_question_ui_focus_custom(Host *h, const ServiceViewEntry *e,
                                   const char *source, int fi, int cursor_end);
int host_question_ui_text(Host *h, const ServiceViewEntry *e,
                          const char *source, const char *text);
int host_question_ui_key_edit(Host *h, const ServiceViewEntry *e,
                              const char *tok, const char *source);
int host_question_ui_submit(Host *h, const ServiceViewEntry *e,
                            const char *source);
int host_question_ui_skip(Host *h, const ServiceViewEntry *e,
                          const char *source, const char *status);
int host_question_ui_custom_key(Host *h, const char *seq);
int host_prompt_submit(Host *h);
int host_spell_prompt_check(Host *h, const char *text);
void host_prompt_confirm_action_log(Host *h, const char *action,
                                           int choice, const char *source);
int host_quit_kind(const char *kind);
int host_quit_request(Host *h, int restart, const char *source);
int host_quit_request_event(Host *h, int restart, const char *source,
                            const char *keyseq);
int host_service_save_all(Host *h, const char *source);
int host_quit_save_and_exit(Host *h, int restart, const char *source);
void host_quit_dirty_no(Host *h, const char *source);
void host_quit_state_reset(Host *h);
int host_prompt_key(Host *h, const char *seq);
int host_prompt_accepts_prefixed_key(const Host *h, const char *seq);
int host_prompt_is_list_picker(const Host *h);
int host_prompt_text(Host *h, const char *text);
/* Window-only code-new container mount checklist helpers. */
int host_open_code_new_prompt(Host *h, const char *source,
                                     const char *initial_title);
int host_open_code_new_prompt_in(Host *h, const char *source,
                                 const char *initial_title,
                                 const char *work_dir);
int host_code_new_focused(const Host *h);
void host_code_new_sync_ui(Host *h);
int host_code_new_key(Host *h, const char *seq);
int host_code_new_text(Host *h, const char *text);
int host_code_new_submit(Host *h);
int host_code_new_script_cancel(Host *h);
void host_code_new_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                             int x0, int y0, int x1, int y1,
                             int content_y0, int content_rows, int focused);
int host_code_send_initial_prompt(Host *h, const char *text,
                                  const char *source);
int host_prompt_code_mounts_active(const Host *h);
void host_prompt_code_mounts_move(Host *h, int delta, int page,
                                         const char *source);
void host_prompt_code_mounts_toggle(Host *h, int index, const char *source);
void host_prompt_code_mounts_focus(Host *h, int focus, const char *source);
void host_prompt_code_mounts_log(Host *h, const char *action,
                                        const char *source);
int host_code_mounts_script(Host *h, char *rest);
void draw_code_mounts_overlay(Host *h, ShmBuffer *b);
void host_code_picker_draw(Host *h, ShmBuffer *b);
void host_code_picker_log(Host *h, const char *event);
const char *host_code_picker_selected_id(const Host *h);
int host_code_picker_count(const Host *h);
const char *host_code_picker_row_label(const Host *h, int index,
                                       char *out, size_t cap);
int host_code_apply_agent(Host *h, const char *agent, const char *session,
                          const char *source);
int host_code_apply_model(Host *h, const char *provider, const char *model,
                          const char *variant, const char *session,
                          const char *source);
void host_code_picker_open_agent(Host *h, const ServiceViewEntry *e,
                                 const char *source);
int host_code_picker_load_models(Host *h, const char *session, const char *view,
                                 const char *source);
void host_code_picker_open_model(Host *h, const ServiceViewEntry *e,
                                 const char *source);
void host_code_picker_open_default_model(Host *h, const char *scope,
                                         const char *source);
void host_code_picker_open_default_agent(Host *h, const char *scope,
                                         const char *source);
int host_code_save_default_model(Host *h, const char *provider,
                                 const char *model, const char *variant,
                                 const char *scope, const char *source);
int host_code_save_default_agent(Host *h, const char *agent,
                                 const char *scope, const char *source);
int host_code_save_default_thinking(Host *h, const char *mode,
                                    const char *scope, const char *source);
const char *host_code_new_session_agent(const Host *h);
void host_code_new_session_extra(const Host *h, char *out, size_t cap);
void host_code_defaults_apply_option(Host *h, const HostOption *o);
void host_tuning_apply_options(Host *h);
void host_code_defaults_load_options(Host *h);
void host_code_initial_prompt(Host *h);
void host_code_agent_recent_observe(Host *h);
void host_code_thinking_sync(Host *h);
int host_code_thinking_mode_for_entry(const Host *h,
                                      const ServiceViewEntry *e);
int host_code_config_script(Host *h, char *rest, const char *session_forced);
int host_entry_is_dir(const ServiceViewEntry *e);
int host_entry_is_code(const ServiceViewEntry *e);
int host_code_entry_model_switchable(const ServiceViewEntry *e);
int host_entry_is_code_new(const ServiceViewEntry *e);
int host_entry_is_code_overview(const ServiceViewEntry *e);
void host_code_new_entry_agent(const Host *h, const ServiceViewEntry *e,
                               char *out, size_t cap);
int host_code_new_thinking_mode_for_entry(const Host *h,
                                          const ServiceViewEntry *e);
int host_code_new_update_control(Host *h, const ServiceViewEntry *e,
                                 const char *field, const char *value,
                                 const char *source);
int host_code_set_thinking_for_entry(Host *h, const ServiceViewEntry *e,
                                     int mode, const char *source);
void host_code_model_label_for_prompt(const Host *h, char *out, size_t cap);
void host_code_model_label_for_entry(const Host *h,
                                     const ServiceViewEntry *e, char *out,
                                     size_t cap);
void host_code_new_entry_model(const Host *h, const ServiceViewEntry *e,
                               char *provider, size_t pcap, char *model,
                               size_t mcap, char *variant, size_t vcap);
int host_code_new_update_model(Host *h, const ServiceViewEntry *e,
                               const char *provider, const char *model,
                               const char *variant, const char *source);
void host_code_new_draft_extra(const Host *h, char *out, size_t cap);
typedef struct {
  int present;
  double model_x;
  double model_w;
  double enter_x;
  double enter_w;
  int row_y0;
  int row_y1;
  char model[256];
} HostPromptMetaGeom;
int host_code_prompt_enter_geom(const Host *h, const HostPromptPanelGeom *g,
                                HostPromptMetaGeom *out);
int host_code_new_prompt_meta_layout(const Host *h, const ServiceViewEntry *e,
                                     int x0, int x1, int y,
                                     HostPromptMetaGeom *out);
int host_code_new_prompt_enter_geom(const Host *h, const ServicePane *p,
                                    HostPromptMetaGeom *out);
int host_prompt_meta_enter_hit(const HostPromptMetaGeom *mg, const Host *h,
                               double lx, double ly);
int host_prompt_meta_model_hit(const HostPromptMetaGeom *mg, const Host *h,
                               double lx, double ly);
int host_code_new_prompt_pointer_click(Host *h, double lx, double ly,
                                       const char *source);
int host_code_new_script_control(Host *h, const char *action);
int host_entry_is_editable(const ServiceViewEntry *e);
int host_entry_is_readonly_output(const ServiceViewEntry *e);
int host_entry_is_output(const ServiceViewEntry *e);
/* Editable-kind buffers and editable transient shell/compile output views
 * share host text-editing/selection/pointer/render behavior (todo 154/155).
 * File-backed semantics still use host_entry_is_editable/file_backed. */
int host_entry_is_text_editable(const ServiceViewEntry *e);
int host_entry_is_processes(const ServiceViewEntry *e);
const ServiceViewEntry *host_focused_entry(Host *h);
int host_describe_key_input(Host *h, const char *seq);
int host_open_describe_key(Host *h);
int host_pane_content_rows(const Host *h, const ServicePane *p);
int host_pane_content_viewport(const Host *h, const ServiceView *v,
                               const ServicePane *p, int y0, int y1,
                               int is_dir, int *out_content_y0,
                               int *out_body_y0, int *out_content_bottom);
void host_reveal_cursor(Host *h);
void host_reveal_selection(Host *h);
void host_reveal_after_op(Host *h, const char *op,
                                 const char *fields_json);
int host_dir_mode_valid(const char *raw, char *out, size_t cap);
int host_dir_parse_bool_word(const char *s, int *out);
/* Bred dir-size-thou size cell segmentation (plain digits + highlighted
 * thousands group). Returns contiguous segments; highlight marks the
 * Bred syntax1-equivalent span (palette syntax keyword). */
#define HOST_DIR_SIZE_MAX_SEGMENTS 3
#define HOST_DIR_SIZE_SEG_TEXT 24
typedef struct {
  char text[HOST_DIR_SIZE_SEG_TEXT];
  int len;
  int highlight;
} HostDirSizeSegment;
int host_dir_size_format(int known, long long size,
                         HostDirSizeSegment *out, int cap);
void host_dir_op_log(Host *h, const char *action, const char *source,
                            const char *target, const char *mode,
                            const char *link_target, int ok, int response_ok,
                            const char *code, const char *reason,
                            int have_response);
int host_dir_click_target(const ServiceViewEntry *ae, int line,
                                 int logical_col, const ServiceRow **out_dr,
                                 const ServiceListingEntry **out_le);
int host_dir_click_request(Host *h, const ServiceViewEntry *ae,
                                  const ServicePane *p, int line, int logical_col,
                                  const char *source);
int host_dir_header_segment_count(const ServiceViewEntry *ae);
const char *host_dir_header_segment_label(const ServiceViewEntry *ae, int i);
const char *host_dir_header_segment_path(const ServiceViewEntry *ae, int i);
const char *host_dir_header_segment_kind(const ServiceViewEntry *ae, int i);
int host_dir_header_geom(const ServiceViewEntry *ae, int cols,
                                HostDirHeaderGeom *g);
int host_dir_header_hit(const ServiceViewEntry *ae, int cols, int scroll_x,
                        int col, int *seg_index);
const char *host_dir_header_target_reason(const char *raw_path);
int host_dir_header_click_request(Host *h, const ServiceViewEntry *ae,
                                  const ServicePane *p, int scroll_x, int col,
                                  const char *source);
int host_dir_chmod_submit(Host *h, const char *source,
                                 const char *action);
int host_dir_link_submit(Host *h, const char *source,
                                const char *action);
int host_dir_key(Host *h, const ServiceViewEntry *e, const char *tok);
/* Other-pane commands: Bred Pane.nextOrSplit(). Returns 1 when an adjacent
 * (next, wrapping) pane exists and was focused, 0 when only one pane is open
 * (caller requests a split), or -1 if the focus request failed. */
int host_other_pane_prepare(Host *h, const char *source);
HostCmdResult host_output_error_request(Host *h, const ServiceViewEntry *e,
                                               const char *action, int line,
                                               const char *source);
int host_output_running_key(Host *h, const char *seq);
int host_output_stdin_text(Host *h, const char *text, size_t len);
int host_service_focused_key(Host *h, const char *tok);
int host_service_editable_key_bound(const Host *h, const char *seq);
int host_service_parent_action(Host *h);
int host_goto_line_submit(Host *h, const char *source);
HostCmdResult host_service_bury_action(Host *h, const char *source);
int host_service_shortcut(Host *h, const char *seq);
int host_service_shortcut_handles(const char *seq);
int host_send_service_key(Host *h, const char *seq);
int host_send_service_key_arg(Host *h, const char *seq, int u);
int host_run_source_send(Host *h, const char *source, int line,
                                int has_line, int col, int has_col,
                                int start_line, int has_start,
                                int end_line, int has_end);
int host_edit_send(Host *h, const char *command, const char *arg,
                          const char *source, const char *key);
int host_command_total(const Host *h);
const HostCommand *host_command_at(Host *h, int index);
const HostCommand *host_command_find_name(Host *h, const char *name);
const char *host_command_contexts_text(const HostCommand *cmd,
                                              char *out, size_t cap);
const char *host_profile_binding_command(const Host *h,
                                                 const char *seq);
int host_profile_binding_prefix(const Host *h, const char *seq);
int host_profile_binding_apply(Host *h, const char *seq,
                                      const char *source);
void pj_free(PJson *v);
PJson *pj_get(const PJson *obj, const char *key);
PJson *host_profile_read_json(const char *path, char *why,
                                     size_t whycap);
PJson *host_json_parse(const char *data, size_t len);
int host_profile_config_load(Host *h);
void host_profile_bridge_apply(Host *h);
int host_options_active(const Host *h);
void host_options_cleanup(Host *h);
void host_options_sync_effective_values(Host *h);
void host_options_load_from_root(Host *h, const PJson *root);
int host_options_bridge_json(Host *h, char *out, size_t cap);
int host_options_open(Host *h, const char *source);
int host_options_set_scope(Host *h, const char *scope, const char *source);
int host_options_page_key(Host *h, const char *seq,
                                 const char *source);
int host_options_key(Host *h, const char *seq);
int host_options_pane_edge(Host *h, int bottom, const char *source);
int host_buffers_pane_edge(Host *h, int bottom, const char *source);
int host_search_pane_edge(Host *h, int bottom, const char *source);
int host_attention_pane_edge(Host *h, int bottom, const char *source);
int host_code_sessions_pane_edge(Host *h, int bottom, const char *source);
int host_options_hit_at(Host *h, double lx, double ly,
                               int *out_index, int *out_detail);
int host_options_pointer_click(Host *h, double lx, double ly);
int host_options_scroll_by(Host *h, int delta, const char *source);
void host_options_draw_pane(Host *h, ShmBuffer *b,
                                   const ServicePane *p, int x0, int y0,
                                   int x1, int y1, int content_y0,
                                   int content_rows, int has_tabs,
                                   int focused);
int host_options_script(Host *h, char *rest);
int host_options_toggle_bool_named(Host *h, const char *name, int default_val,
                                   const char *source);
int host_options_set_bool_named(Host *h, const char *name, int default_val,
                                int value, const char *source);
int host_options_set_string_by_name(Host *h, const char *name,
                                    const char *value, const char *scope,
                                    const char *source);

/* Todo 137 editor ruler guide (Bred ext/ruler parity). */
void host_ruler_options_resolve(const Host *h, const char *buffer_key,
                                HostRulerOptions *out);
int host_ruler_geometry(const HostRulerOptions *opt, int scroll_x,
                        int pane_cols, int text_x0, int text_x1,
                        double cell_w, int scale, int y0, int y1,
                        HostRulerGeom *out);
void host_draw_ruler(Host *h, ShmBuffer *b, const HostRulerGeom *g);
void host_messages_status_text(Host *h, char *out, size_t cap,
                                      int log_safe);
int host_messages_open(Host *h, const char *source);
int host_messages_scroll_by(Host *h, int delta, const char *source);
int host_messages_page_key(Host *h, const char *seq,
                                  const char *source);
int host_messages_key(Host *h, const char *seq);
void host_messages_draw_pane(Host *h, ShmBuffer *b,
                                    const ServicePane *p, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows, int has_tabs,
                                    int focused);
int host_messages_script(Host *h, char *rest);
int host_buffers_default_pseudo(Host *h, HostPseudoBuffer *out,
                                       int max);
int host_buffers_active(const Host *h);
int host_special_has_pane(const Host *h, const char *pane_id);
int host_special_on_active_pane(const Host *h);
const ServicePane *host_special_pane_at(Host *h, double lx,
                                               double ly,
                                               const ServiceView **out_v);
void host_buffers_status_text(Host *h, char *out, size_t cap,
                                     int log_safe);
int host_buffers_modeline_label(const Host *h, const ServiceViewEntry *e,
                                int log_safe, char *out, size_t cap);
void host_special_close_ui(Host *h, const char *source,
                                  const char *action);
void host_special_dismiss_active(Host *h, const char *source,
                                        const char *action);
void host_special_after_pane_request(
    Host *h, const char *fields_json,
    char pre_panes[][HOST_SPECIAL_PANE_CAP], int pre_n_panes,
    const char *pre_active_pane, int pre_active_special);
int host_special_suppress_close(const Host *h);
int host_builtin_open_ui(Host *h, int kind, const char *source,
                         const char *action, int split);
int host_builtin_open_ui_replace(Host *h, int kind, const char *source,
                                 const char *action, int replace);
void host_builtin_close_ui(Host *h, int kind, const char *source,
                           const char *action);
void host_builtin_transition_ui(Host *h, int kind, const char *source,
                                const char *action);
void host_builtin_scroll_sync_ui(Host *h, int y, const char *source);
int host_special_scroll_by_pane(Host *h, const ServicePane *p, int kind,
                                int delta, const char *source);
void host_builtin_restore_host_scroll(Host *h, const char *source);
void host_builtin_selection_sync_ui(Host *h, int kind);
int host_builtin_open_kind_from_view(const ServiceView *v,
                                     const ServiceViewEntry *e);
int host_builtin_pane_scroll_y(Host *h, const ServicePane *p);
void host_samples_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                            int x0, int y0, int x1, int y1,
                            int content_y0, int content_rows,
                            int has_tabs, int focused);
int host_buffers_open(Host *h, const char *source);
int host_buffers_open_switch(Host *h, const char *source);
int host_buffers_open_compare(Host *h, const char *source);
const char *host_code_sessions_display_state(const ServiceView *v,
                                             const ServiceSession *s);
const char *host_code_sessions_state_glyph(const char *state);
int host_code_sessions_active(const Host *h);
int host_code_sessions_open(Host *h, const char *source);
int host_code_sessions_refresh(Host *h, const char *source);
int host_code_sessions_key(Host *h, const char *seq);
int host_code_sessions_text(Host *h, const char *text);
int host_code_sessions_page_key(Host *h, const char *seq, const char *source);
int host_code_sessions_pointer_click(Host *h, double lx, double ly);
int host_code_sessions_hit_at(Host *h, double lx, double ly, int *out_index);
int host_code_sessions_scroll_by(Host *h, int delta, const char *source);
int host_code_sessions_script(Host *h, char *rest);
void host_code_sessions_draw_pane(Host *h, ShmBuffer *b,
                                  const ServicePane *p, int x0, int y0,
                                  int x1, int y1, int content_y0,
                                  int content_rows, int has_tabs, int focused);
void host_code_sessions_log_status(Host *h, const char *source);
void host_code_sessions_search_prompt(Host *h);
void host_code_sessions_set_filter(Host *h, const char *text,
                                   const char *source);
void host_code_sessions_delete_prompt(Host *h, const char *source);
void host_code_sessions_delete_confirm(Host *h, const char *session_id,
                                       const char *adapter_id,
                                       const char *source);
int host_attention_active(const Host *h);
int host_attention_open(Host *h, const char *source);
int host_attention_refresh(Host *h, const char *source);
int host_attention_key(Host *h, const char *seq);
int host_attention_page_key(Host *h, const char *seq, const char *source);
int host_attention_scroll_by(Host *h, int delta, const char *source);
int host_attention_pointer_click(Host *h, double lx, double ly);
int host_attention_hit_at(Host *h, double lx, double ly, int *out_index);
int host_attention_script(Host *h, char *rest);
void host_attention_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                              int x0, int y0, int x1, int y1,
                              int content_y0, int content_rows,
                              int has_tabs, int focused);
void host_attention_log_status(Host *h, const char *source);
void host_attention_status_text(Host *h, char *out, size_t cap,
                                int log_safe);
int host_attention_focus_index(Host *h, int index, const char *source);
void host_buffers_move(Host *h, int delta, const char *action,
                              const char *source);
int host_buffers_activate_index(Host *h, int index,
                                       const char *action,
                                       const char *source);
int host_buffers_page_key(Host *h, const char *seq,
                                 const char *source);
int host_buffers_key(Host *h, const char *seq);
int host_buffers_text(Host *h, const char *text);
int host_buffers_fit_text(const char *src, int cols, char *out, size_t cap);
void host_buffers_layout_columns(int avail_cols, int mode_max, int name_max,
                                 int path_max, int *gap_out, int *mode_out,
                                 int *name_out, int *path_out);
int host_buffers_hit_at(Host *h, double lx, double ly,
                               int *out_index);
int host_buffers_pointer_click(Host *h, double lx, double ly);
int host_buffers_scroll_by(Host *h, int delta, const char *source);
void host_buffers_draw_pane(Host *h, ShmBuffer *b,
                                   const ServicePane *p, int x0, int y0,
                                   int x1, int y1, int content_y0,
                                   int content_rows, int has_tabs,
                                   int focused);
int host_buffers_script(Host *h, char *rest);
int host_describe_active(const Host *h);
int host_describe_buffer_open(Host *h, const char *source);
int host_describe_scroll_by(Host *h, int delta, const char *source);
int host_describe_page_key(Host *h, const char *seq,
                                  const char *source);
int host_describe_key(Host *h, const char *seq);
int host_describe_script(Host *h, char *rest);
void host_describe_draw_pane(Host *h, ShmBuffer *b,
                                    const ServicePane *p, int x0, int y0,
                                    int x1, int y1, int content_y0,
                                    int content_rows, int has_tabs,
                                    int focused);
void host_describe_draw_core(Host *h, ShmBuffer *b);
void host_describe_status_text(Host *h, char *out, size_t cap,
                                      int log_safe);
int host_about_active(const Host *h);
int host_about_open(Host *h, const char *source);
int host_about_scroll_by(Host *h, int delta, const char *source);
int host_about_page_key(Host *h, const char *seq, const char *source);
int host_about_key(Host *h, const char *seq);
int host_about_script(Host *h, char *rest);
void host_about_draw_pane(Host *h, ShmBuffer *b,
                                const ServicePane *p, int x0, int y0,
                                int x1, int y1, int content_y0,
                                int content_rows, int has_tabs, int focused);
void host_about_draw_core(Host *h, ShmBuffer *b);
void host_about_status_text(Host *h, char *out, size_t cap, int log_safe);
int host_about_link_hit_at(Host *h, double lx, double ly);
int host_about_pointer_click(Host *h, double lx, double ly,
                                    const char *source);
/* Todo 173 native Test Buf callbacks (host_special_views.c) and rich-section
 * geometry/draw/hit/swatch helpers (host_render.c). */
int host_test_buf_active(const Host *h);
int host_test_buf_open(Host *h, const char *source);
int host_test_buf_scroll_by(Host *h, int delta, const char *source);
int host_test_buf_page_key(Host *h, const char *seq, const char *source);
int host_test_buf_key(Host *h, const char *seq);
int host_test_buf_script(Host *h, char *rest);
int host_test_buf_move_toggle(Host *h, const char *source);
int host_test_buf_pointer_press(Host *h, double lx, double ly,
                                const char *source);
int host_test_buf_pointer_click(Host *h, double lx, double ly,
                                const char *source);
int host_test_buf_pointer_hover(Host *h, double lx, double ly,
                                const char *source);
int host_test_buf_pointer_cursor_at(Host *h, double lx, double ly);
void host_test_buf_pointer_leave(Host *h);
void host_test_buf_drag_motion(Host *h, double lx, double ly,
                               const char *source);
void host_test_buf_drag_end(Host *h, double lx, double ly,
                            const char *source);
void host_test_buf_draw_pane(Host *h, ShmBuffer *b,
                             const ServicePane *p, int x0, int y0,
                             int x1, int y1, int content_y0,
                             int content_rows, int has_tabs, int focused);
void host_test_buf_draw_core(Host *h, ShmBuffer *b);
void host_test_buf_status_text(Host *h, char *out, size_t cap,
                               int log_safe);
void host_test_buf_layout_build(HostTestBufLayout *out, int content_cols,
                                int box_w, int box_h, int move_right);
const HostTestBufTarget *host_test_buf_target_at(
    const HostTestBufLayout *layout, int scroll, int row, int col);
const char *host_test_buf_target_name(int kind);
const char *host_test_buf_theme_name(const Host *h);
const char *host_test_buf_token_name(int index);
HostColor host_test_buf_token_color(const HostPalette *pal, int index);
void host_test_buf_box_default(int content_cols, int *w, int *h);
int host_test_buf_parse_picker(const char *text, HostColor *out);
#define HOST_TEST_BUF_ICON_THINKING_FULL 1
#define HOST_TEST_BUF_ICON_THINKING_MID 2
#define HOST_TEST_BUF_ICON_THINKING_ZEN 3
#define HOST_TEST_BUF_ICON_SPLIT 4
#define HOST_TEST_BUF_ICON_DIR 5
#define HOST_TEST_BUF_ICON_RESIZE 6
void host_test_buf_draw_icon(ShmBuffer *b, int kind, int x, int y, int size,
                             int scale, HostColor color, int clip_x0,
                             int clip_y0, int clip_x1, int clip_y1);
void host_test_buf_draw_rich(Host *h, ShmBuffer *b,
                             const HostTestBufLayout *layout,
                             const char *pane_id, int x0, int y0, int x1,
                             int y1, int content_y0, int content_rows,
                             int scroll, int focused);
int host_test_buf_clone_pane(Host *h, const char *from_pane,
                             const char *to_pane);
/* Shared host-rendered builtin/special vertical scrollbar geometry/draw/apply.
 * Covers About/Options/Buffers/Describe/DescribeCommand/Messages/Samples/
 * Docker/Test Buf (Man/VC keep their specialized bars) in service panes and
 * core/no-service local panes. */
int host_builtin_scrollbar_geom(Host *h, int kind, const ServicePane *p,
                                int x0, int y0, int x1, int y1,
                                int content_y0, int content_rows,
                                HostScrollbarGeom *g);
int host_builtin_scrollbar_apply(Host *h, int kind, const char *pane,
                                 int value, int old, int max_scroll,
                                 const char *source, const char *action);
int host_docker_scrollbar_metrics(const Host *h, int details,
                                  int content_rows, int *total,
                                  int *scroll, int *visible);
int host_describe_command_active(const Host *h);
int host_describe_command_prompt_open(Host *h, const char *source);
int host_describe_command_open(Host *h, const char *name,
                                      const char *source);
int host_describe_command_scroll_by(Host *h, int delta,
                                           const char *source);
int host_describe_command_page_key(Host *h, const char *seq,
                                          const char *source);
int host_describe_command_key(Host *h, const char *seq);
int host_describe_command_script(Host *h, char *rest);
void host_describe_command_draw_pane(Host *h, ShmBuffer *b,
                                            const ServicePane *p,
                                            int x0, int y0, int x1, int y1,
                                            int content_y0, int content_rows,
                                            int has_tabs, int focused);
void host_describe_command_draw_core(Host *h, ShmBuffer *b);
void host_describe_command_status_text(Host *h, char *out, size_t cap,
                                              int log_safe);
int host_describe_command_filter(Host *h, const char *needle,
                                        const HostCommand **out, int max);
int host_describe_command_prompt_submit(Host *h);
int host_describe_command_prompt_submit_index(Host *h, int index);
const char *host_bindings_surface_name(Host *h);
int host_key_bindings_collect(Host *h, const char *surface,
                              HostKeyBindingRow *out, int max,
                              int *total_out);
int host_describe_bindings_active(const Host *h);
int host_describe_bindings_open(Host *h, const char *source);
int host_describe_bindings_scroll_by(Host *h, int delta,
                                     const char *source);
int host_describe_bindings_page_key(Host *h, const char *seq,
                                    const char *source);
int host_describe_bindings_key(Host *h, const char *seq);
int host_describe_bindings_script(Host *h, char *rest);
void host_describe_bindings_draw_pane(Host *h, ShmBuffer *b,
                                      const ServicePane *p,
                                      int x0, int y0, int x1, int y1,
                                      int content_y0, int content_rows,
                                      int has_tabs, int focused);
void host_describe_bindings_draw_core(Host *h, ShmBuffer *b);
void host_describe_bindings_status_text(Host *h, char *out, size_t cap,
                                        int log_safe);
int host_modeline_icon_click(Host *h, const char *source);
const char *host_cmd_result_name(HostCmdResult r);
void host_execute_overlay_log(Host *h, const char *event);
int host_execute_open(Host *h, const char *needle);
int host_execute_named(Host *h, const char *input, const char *source,
                              const char *action);
int host_execute_prompt_submit(Host *h);
int host_execute_pointer_click(Host *h, double lx, double ly);
char *trim_script_rest(char *s);
int split_script_word(char **cursor, char *out, size_t cap);
char *unescape_script_text(const char *src, char *dst, size_t cap);
int host_prompt_active(Host *h);
int host_apply_key_seq(Host *h, const char *seq);
int host_apply_text_input(Host *h, const char *text);
int host_apply_command(Host *h, const char *name, const char *arg);
int handle_key_event(Host *h, uint32_t key, uint32_t state,
                           int is_repeat);
const char *host_function_key_name(xkb_keysym_t sym);
int host_repeat_tick(Host *h, int force, const char *source);
void host_repeat_status(Host *h);
void pointer_click(Host *h, uint32_t serial);
uint32_t host_pointer_script_next_time(Host *h);
void host_pointer_script_down(Host *h, double lx, double ly, uint32_t time,
                              int shift);
void host_pointer_script_move(Host *h, double lx, double ly, uint32_t time);
void host_pointer_script_up(Host *h, double lx, double ly, uint32_t time);
void host_pointer_script_middle_down(Host *h, double lx, double ly,
                                     uint32_t time);
void host_pointer_script_middle_up(Host *h, double lx, double ly,
                                   uint32_t time);
void host_pointer_script_middle_click(Host *h, double lx, double ly,
                                      uint32_t time);
void host_pointer_right_press(Host *h, uint32_t serial, uint32_t time,
                              const char *source);
void host_pointer_right_release(Host *h, uint32_t time, const char *source);
void host_pointer_script_right_down(Host *h, double lx, double ly,
                                    uint32_t time);
void host_pointer_script_right_up(Host *h, double lx, double ly,
                                  uint32_t time);
void host_pointer_script_right_click(Host *h, double lx, double ly,
                                     uint32_t time);
void host_pointer_middle_press(Host *h, uint32_t serial, uint32_t time,
                               const char *source);
void host_pointer_middle_release(Host *h, uint32_t time, const char *source);
void host_cursor_update(Host *h);
void host_cursor_refresh(Host *h, const char *reason);
void host_cursor_probe(Host *h, double lx, double ly);
void host_pointer_script_enter(Host *h, double lx, double ly);
void host_pointer_script_leave(Host *h);
int host_pane_split_hit(Host *h, double lx, double ly, int *out_index);
void host_pane_drag_tick(Host *h);
void host_pane_drag_cancel(Host *h, const char *reason);
extern const struct wl_pointer_listener pointer_listener;
extern const struct wl_touch_listener touch_listener;
void destroy_offer(DataOffer *o);
extern const struct wl_data_device_listener data_device_listener;
void ensure_primary_source(Host *h);
extern const struct zwp_primary_selection_device_v1_listener
    primary_device_listener;
void host_clipboard_on_focus(Host *h, uint32_t serial);
/* PRIMARY selection (zwp_primary_selection_unstable_v1): bounded MIME/read
 * helpers, selection publication sync, and focus/unfocus lifecycle. */
void host_primary_on_focus(Host *h, uint32_t serial, const char *source);
void host_primary_on_unfocus(Host *h, uint32_t serial, const char *source);
int host_primary_sync(Host *h, const char *source);
int host_clipboard_primary_read(Host *h, char **out, size_t *outlen,
                                const char **origin, const char **mime);
int host_text_utf8_valid(const char *s, size_t len);
int host_primary_selection_text(Host *h, char **out, size_t *outlen,
                                int *truncated);
int host_prompt_paste_primary(Host *h, const char *source);
int host_clipboard_insert_yank_text(Host *h, const char *text, size_t len,
                                    const char *source, const char *target);
void host_clipboard_init_option(Host *h);
int host_clipboard_action(Host *h, const char *action,
                                 const char *source, const char *seq);
/* Read clipboard/selection for an active host prompt without sending any
 * service key/apply events. Returns 1 with *out pointing at Host-owned memory
 * (valid until the next clipboard mutation) and a short origin tag. */
int host_clipboard_prompt_read(Host *h, char **out, size_t *outlen,
                                      const char **origin);
int host_clipboard_prompt_set(Host *h, const char *text, size_t len,
                                     const char *action, const char *source);
void host_clipboard_prompt_publish_primary(Host *h, const char *text,
                                           size_t len, const char *source);
void host_clipboard_prompt_empty(const char *action, const char *source);
int host_service_clipboard_key(Host *h, const char *seq);
int host_service_edit_key(Host *h, const char *seq);
int host_clipboard_script(Host *h, char *rest);
void host_clipboard_cleanup(Host *h);
void bind_seat_inputs(Host *h);
typedef struct {
  int release_pointer;
  int release_keyboard;
  int release_touch;
  int add_pointer;
  int add_keyboard;
  int add_touch;
} HostSeatCapsTransition;
void host_seat_caps_transition(uint32_t old_caps, uint32_t new_caps,
                               HostSeatCapsTransition *out);
void host_seat_capabilities_apply(Host *h, uint32_t caps);
int init_display(Host *h);
int init_fontconfig(Host *h);
int init_freetype(Host *h);
int shape_text(Host *h);
int host_zoom_by(Host *h, int delta);
int host_zoom_key(Host *h, const char *seq);
void host_apply_window_flags(Host *h);
int host_startup_configure_ready(const Host *h);
void host_toplevel_configure_state(Host *h, int32_t width, int32_t height,
                                   int maximized, int fullscreen,
                                   int resizing);
int host_first_expose_ready(Host *h);
int wait_configure(Host *h);
int host_apply_pending_resize(Host *h);
void host_test_arm_pending_frame_cb(Host *h);
int present_frame(Host *h, int first, int dump_ppm);
/* Test-only script-step fast path (TRICH_HOST_TEST_FAST_STEPS=1): render and
 * log the step frame without attaching/committing or waiting for a compositor
 * frame callback.  Pixel output, redraw/script_step logs and service pumping
 * are identical; only per-step Wayland presentation pacing is skipped. */
int present_step_fast(Host *h);
int present_sync(Host *h, int first, int dump_ppm);
int handle_scenario_event(void *ctx, const SliceEvent *ev,
                                 const SxNode *node, int seq,
                                 SliceResult *res);


/* ---------- todo 076 rendered Markdown service view helpers ---------- */

int host_entry_is_markdown(const ServiceViewEntry *e);
int host_markdown_key(Host *h, const ServiceViewEntry *e, const char *tok,
                      const char *source);
void host_markdown_draw_styled_row(Host *h, ShmBuffer *b,
                                   const ServiceRowSpan *spans, int n_spans,
                                   const SyntaxSpan *syntax, int n_syntax,
                                   const char *line, int text_x0,
                                   double baseline, int clip_x0, int clip_y0,
                                   int clip_x1, int clip_y1, int scroll_x,
                                   HostColor base_color, HostColor alt_bg);
int host_markdown_row_link_at(const ServiceRow *row, const char *line,
                              int logical_col);
int host_markdown_open_row_link(Host *h, const ServiceRow *row,
                                const char *line, int logical_col,
                                const char *source);
const SyntaxSpan *host_markdown_fetch_row_syntax(Host *h, const char *doc,
                                                 const char *lang, int line_no,
                                                 const char *text, size_t len,
                                                 int *n_spans);
void host_markdown_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                             const ServiceViewEntry *ae, int x0, int y0,
                             int x1, int y1, int content_y0, int content_rows,
                             int text_x0, int text_x1, int scroll_x,
                             int focused);
int host_markdown_pointer_click(Host *h, const ServiceView *v,
                                const ServicePane *p, const ServiceViewEntry *ae,
                                int content_row, int logical_col,
                                const char *source);
int host_markdown_link_hit_at(Host *h, double lx, double ly);
int host_markdown_link_hit_at_pane(Host *h, const ServicePane *p,
                                   const ServiceViewEntry *ae, double lx,
                                   double ly);
int host_markdown_script(Host *h, char *rest);

/* Native buffer compare (GAP-02, Bred js/compare.mjs native equivalent). */
int host_entry_is_compare(const ServiceViewEntry *e);
int host_compare_send_open(Host *h, const char *a_view, const char *b_view,
                           int from_picker, const char *source);
int host_compare_goto(Host *h, int line, int other, const char *source);
int host_compare_key(Host *h, const ServiceViewEntry *e, const char *tok,
                     const char *source);
int host_compare_pointer_click(Host *h, const ServiceViewEntry *e, int line,
                               const char *source);
int host_compare_pane_edge(Host *h, const ServiceViewEntry *e, int bottom,
                           const char *source);
const char *host_compare_line_kind(const char *line);
int host_compare_cursor_for(const Host *h, const ServiceViewEntry *e);
int host_compare_script(Host *h, char *rest);
int host_entry_is_interactive_shell(const ServiceViewEntry *e);
int host_shell_open(Host *h, const char *source);
int host_shell_script(Host *h, char *rest);
int host_shell_key(Host *h, const ServiceViewEntry *e, const char *tok);
HostCmdResult host_cmd_shell(Host *h, const char *arg);
HostCmdResult host_cmd_shell_run(Host *h, const char *arg);
HostCmdResult host_cmd_shell_previous(Host *h, const char *arg);
HostCmdResult host_cmd_shell_next(Host *h, const char *arg);
HostCmdResult host_cmd_shell_clear(Host *h, const char *arg);
int host_markdown_render_current(Host *h, const char *source);
int host_markdown_edit_action(Host *h, const char *source);
int host_markdown_reload(Host *h, const char *source);
int host_markdown_revert(Host *h, const char *source);
int host_markdown_link_move(Host *h, int delta, const char *source);
int host_markdown_open_link(Host *h, int index, int has_index,
                            const char *source);
int host_markdown_open_path(Host *h, const char *path, const char *open_in,
                            const char *orientation, int replace,
                            const char *source);
const SyntaxSpan *host_markdown_fetch_syntax(Host *h, const char *doc,
                                             SyntaxLang lang, int line_no,
                                             const char *text, size_t len,
                                             int *n_spans);
HostColor host_markdown_syntax_color(const Host *h, int cls);

#endif /* HOST_INTERNAL_H */
