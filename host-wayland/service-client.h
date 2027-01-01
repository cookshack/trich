/* M3-T3 narrow Unix-socket client for the Go context service protocol v1.
 * Parses the structured view from responses/events and sends JSONL requests;
 * the host never owns context/buffer state. Token is sent only in hello. */
#ifndef TRICH_SERVICE_CLIENT_H
#define TRICH_SERVICE_CLIENT_H

#include <stddef.h>
#include <stdint.h>

typedef struct {
  char *value;
  char *label;
  char *description;
} ServiceQuestionOption;

typedef struct {
  char *key;
  char *title;
  char *header;
  char *question;
  char *description;
  int custom;
  int multiple;
  ServiceQuestionOption *options;
  int n_options;
} ServiceQuestionField;

typedef struct {
  char *id;
  char *title;
  ServiceQuestionField *fields;
  int n_fields;
} ServiceQuestion;

typedef struct {
  char *text;
  char *kind;
  int x;
  int cols;
} ServiceRowCell;

typedef struct {
  char *name;
  char *path;
  char *kind;
  char *user;
  char *group;
  char *link_target;
  int64_t size;
  int64_t mtime;
  uint32_t mode;
  uint32_t uid;
  uint32_t gid;
  int hidden;
  int backup;
  int link_broken;
} ServiceListingEntry;

typedef struct {
  char *label;
  char *path;
  char *kind;
} ServiceListingHeaderSegment;

typedef struct {
  char *op;
  char *label;
  char *path;
  int line;
  int col;
  char *session;
  char *request_id;
  char *form_id;
  char *decision;
  int cancel;
} ServiceRowAction;

/* Additive processes/top view metadata (kind "processes"; PROCESSES.md).
 * Bounded wire payload parsed client-side; never logged or persisted. */
typedef struct {
  char *key;
  char *title;
  char *align;
  int sortable;
} ServiceProcessColumn;

typedef struct {
  int index;
  int ready;
  double user_pct;
  double nice_pct;
  double system_pct;
  double idle_pct;
  double iowait_pct;
  double irq_pct;
  double softirq_pct;
  double steal_pct;
  double busy_pct;
} ServiceProcessCpu;

typedef struct {
  char *id;
  int pid;
  int ppid;
  int depth;
  char *user;
  int uid;
  int pr;
  int ni;
  char *comm;
  char *state;
  double cpu_pct;
  int cpu_pct_ready;
  long long virt_bytes;
  long long rss_bytes;
  long long shr_bytes;
  double mem_pct;
  int threads;
  long long time_ticks;
  long long starttime;
  char *cmdline;
  int cmdline_truncated;
  /* Additive trich attribution (todo 062): safe identifiers only. */
  char *trich_kind;
  char *trich_profile;
  char *trich_context;
  char *trich_container;
  char *trich_session;
} ServiceProcessRow;

typedef struct {
  char *id;
  int pid;
  char *comm;
  char *state;
} ServiceProcessDetailChild;

typedef struct {
  int present;
  char *row_id;
  int pid;
  int ppid;
  char *comm;
  char *state;
  int threads;
  double cpu_pct;
  int cpu_pct_ready;
  long long rss_bytes;
  double mem_pct;
  long long starttime;
  double age_seconds;
  ServiceProcessDetailChild *children;
  int n_children;
  int children_truncated;
  char *trich_kind;
  char *trich_profile;
  char *trich_context;
  char *trich_container;
  char *trich_session;
} ServiceProcessDetail;

typedef struct {
  char *profile;
  char *context;
  int total;
  int service;
  int host;
  int container;
  int agent;
  int other;
} ServiceProcessAttributionProfile;

typedef struct {
  char *kind;
  int available;
  char *reason;
  /* summary */
  int has_summary;
  char *summary_state;
  int stale;
  char *error;
  long long sampled_at;
  int sample;
  int interval_ms;
  double uptime_seconds;
  char *clock_time;
  int users;
  double loadavg[3];
  int cpu_count;
  int cpu_ready;
  double cpu_user_pct;
  double cpu_nice_pct;
  double cpu_system_pct;
  double cpu_idle_pct;
  double cpu_iowait_pct;
  double cpu_irq_pct;
  double cpu_softirq_pct;
  double cpu_steal_pct;
  double cpu_busy_pct;
  ServiceProcessCpu *per_cpu;
  int n_per_cpu;
  long long mem_total_bytes;
  long long mem_free_bytes;
  long long mem_available_bytes;
  long long mem_used_bytes;
  long long mem_buffers_bytes;
  long long mem_cached_bytes;
  long long mem_buff_cache_bytes;
  long long swap_total_bytes;
  long long swap_free_bytes;
  long long swap_used_bytes;
  int tasks_total;
  int tasks_running;
  int tasks_sleeping;
  int tasks_stopped;
  int tasks_zombie;
  int scan_pids_seen;
  int scan_rows_kept;
  int scan_skipped_denied;
  int scan_skipped_missing;
  int scan_skipped_malformed;
  int scan_truncated;
  int user_hz;
  long long page_size_bytes;
  /* additive attribution summary (todo 062): counts/profiles only, no paths */
  int has_attribution;
  int attr_total;
  int attr_service;
  int attr_host;
  int attr_container;
  int attr_agent;
  int attr_other;
  int attr_meta_available;
  int attr_meta_roots;
  int attr_meta_runtimes;
  int attr_meta_containers;
  int attr_meta_unsafe_skipped;
  int attr_meta_missing_skipped;
  int attr_meta_truncated;
  ServiceProcessAttributionProfile *attr_profiles;
  int n_attr_profiles;
  /* table/view config */
  ServiceProcessColumn *columns;
  int n_columns;
  ServiceProcessRow *rows;
  int n_rows;
  int row_start;
  int row_count;
  int filtered_count;
  int revision;
  char *sort_key;
  char *sort_dir;
  char *filter;
  int cursor_row;
  char *cursor_row_id;
  int has_selection;
  int selection_row;
  char *selection_row_id;
  int selection_pid;
  int window_start_row;
  int window_row_count;
  int window_overscan;
  int window_max_rows;
  int window_max_bytes;
  int window_truncated;
  char *command_mode;
  int show_per_cpu;
  int show_mem_lines;
  int show_tree;
  int paused;
  ServiceProcessDetail detail;
} ServiceProcesses;

typedef struct {
  int start;
  int end;
  char *style;
} ServiceRowSpan;

typedef struct {
  int start;
  int end;
  char *href;
  char *kind;
  char *text;
} ServiceRowLink;

typedef struct {
  int row;
  char *id;
  char *kind;
  char *text;
  int64_t time;
  int pending;
  char *agent;
  char *model;
  char *variant;
  char *tool_details;
  char *code_lang;
  char *code_label;
  int code_block;
  int block_cols;
  int code_pad_cols;
  ServiceRowCell *cells;
  int n_cells;
  ServiceRowSpan *spans;
  int n_spans;
  ServiceRowLink *links;
  int n_links;
  int n_actions;
  ServiceRowAction *actions;
  /* Legacy first-action mirror kept for existing logs/key paths. */
  char *action_op;
  char *action_label;
  char *action_open_path;
  int action_open_line;
  int action_open_col;
  char *action_focus_session;
} ServiceRow;

/* Additive rendered Markdown view payload (todo 076, kind "markdown"). The
 * top-level view entry carries the rendered plain lines; the payload carries
 * bounded sparse style spans, link spans, heading anchors and code-block
 * ranges. Strings are retained for host rendering only and never logged. */
#define SERVICE_CLIENT_MAX_MARKDOWN_SPANS 4096
#define SERVICE_CLIENT_MAX_MARKDOWN_LINKS 512
#define SERVICE_CLIENT_MAX_MARKDOWN_ANCHORS 512
#define SERVICE_CLIENT_MAX_MARKDOWN_HEADINGS 512
#define SERVICE_CLIENT_MAX_MARKDOWN_CODE_BLOCKS 128
#define SERVICE_CLIENT_MAX_MARKDOWN_SCALES 4096
#define SERVICE_CLIENT_MARKDOWN_STYLE_CAP 48
#define SERVICE_CLIENT_MARKDOWN_KIND_CAP 24
#define SERVICE_CLIENT_MARKDOWN_STATUS_CAP 32
#define SERVICE_CLIENT_MARKDOWN_REASON_CAP 64
#define SERVICE_CLIENT_MARKDOWN_PATH_CAP 2048
#define SERVICE_CLIENT_MARKDOWN_NAME_CAP 256
#define SERVICE_CLIENT_MARKDOWN_TEXT_CAP 1024
#define SERVICE_CLIENT_MARKDOWN_HREF_CAP 1024
#define SERVICE_CLIENT_MARKDOWN_ANCHOR_CAP 256
#define SERVICE_CLIENT_MARKDOWN_LANG_CAP 40

typedef struct {
  int line;
  int start;
  int end;
  char style[SERVICE_CLIENT_MARKDOWN_STYLE_CAP];
} ServiceMarkdownSpan;

typedef struct {
  int line;
  int start;
  int end;
  char *text;
  char *href;
  char kind[SERVICE_CLIENT_MARKDOWN_KIND_CAP];
  char *anchor;
} ServiceMarkdownLink;

typedef struct {
  char *id;
  int line;
  int level;
  char *text;
} ServiceMarkdownAnchor;

typedef struct {
  int level;
  int line;
  char *text;
  char *anchor;
} ServiceMarkdownHeading;

typedef struct {
  int start_line;
  int end_line;
  char lang[SERVICE_CLIENT_MARKDOWN_LANG_CAP];
} ServiceMarkdownCodeBlock;

typedef struct {
  int present;
  char *source_path;
  char *source_name;
  char status[SERVICE_CLIENT_MARKDOWN_STATUS_CAP];
  char reason[SERVICE_CLIENT_MARKDOWN_REASON_CAP];
  int read_only;
  int revision;
  int line_count;
  double *line_scales;
  int n_line_scales;
  ServiceMarkdownSpan *spans;
  int n_spans;
  ServiceMarkdownLink *links;
  int n_links;
  ServiceMarkdownAnchor *anchors;
  int n_anchors;
  ServiceMarkdownHeading *headings;
  int n_headings;
  ServiceMarkdownCodeBlock *code_blocks;
  int n_code_blocks;
  int truncated;
  int truncated_lines;
  int spans_truncated;
  int links_truncated;
  int anchors_truncated;
} ServiceMarkdown;

typedef struct {
  char *id;
  char *kind;
  char *surface;
  char *title;
  int editable;
  char **lines;
  int n_lines;
  int line_count;
  int content_revision;
  /* M7-T16 negotiated view_schema 2 windowed metadata. Window lines are
   * stored bounded in lines/n_lines; legacy v1 leaves has_window=0. */
  int has_window;
  int window_start_line;
  int window_line_count;
  int window_content_revision;
  int window_has_dirty_from_line;
  int window_dirty_from_line;
  int window_truncated;
  int window_truncated_lines;
  int window_truncated_window;
  int window_limit_lines;
  int window_limit_line_bytes;
  int window_limit_bytes;
  int window_limit_overscan;
  char *text;
  int has_buffer_text;
  /* Additive todo 149 windowed first-line metadata (bounded/derived): lets
   * the host apply Bred first-line mode detection when full text is omitted. */
  char *first_line;
  char *buffer_name;
  int modified;
  int overwrite;
  int modified_on_disk;
  int has_mark;
  int mark;
  int mark_active;
  int point_line;
  int point_col;
  int point_offset;
  int has_point_offset;
  char *session_id;
  char *container_ref;
  char *buffer_id;
  char *thinking;
  char *subagents_filter;
  char *parent_session_id;
  char *lane;
  char *lane_kind;
  char *status;
  char *agent;
  char *model;
  char *provider;
  char *variant;
  long long last_tokens;
  long long context_limit;
  char *ext_title;
  char *reattach;
  char *error;
  int retry_attempt;
  char *retry_message;
  int net_stale;
  char *pending_permission;
  char *pending_question;
  char *pending_question_title;
  ServiceQuestion pending_question_data;
  ServiceQuestion *questions;
  int n_questions;
  int prompt_active;
  char *prompt_last;
  int prompt_queued;
  char *current_dir;
  char *listing_path;
  char *listing_parent;
  int listing_cursor;
  int listing_entries;
  char *listing_sort;
  char *listing_filter;
  int listing_revision;
  char *listing_invalidation_mode;
  int listing_invalidation_revision;
  char *listing_selection_id;
  char *listing_selection_path;
  char *listing_selection_kind;
  char *listing_selection_name;
  int listing_selection_row;
  int listing_show_hidden;
  int listing_show_backups;
  int listing_entries_start;
  int listing_has_entry_counts;
  int listing_dir_count;
  int listing_file_count;
  int listing_link_count;
  int listing_hidden_entries;
  int listing_backup_entries;
  char **listing_marks;
  int n_listing_marks;
  ServiceListingEntry *listing_entry_items;
  int n_listing_entry_items;
  char *listing_header_icon;
  char *listing_header_path;
  ServiceListingHeaderSegment *listing_header_segments;
  int n_listing_header_segments;
  /* Shell/compile output view metadata (kind "output"). */
  char *output_kind;
  char *output_command;
  char *output_cwd;
  char *output_status;
  char *output_error;
  int output_has_exit_code;
  int output_exit_code;
  int output_running;
  int output_truncated;
  int output_bytes;
  int output_limit;
  int output_timeout_ms;
  int output_restored;
  /* Additive persistent interactive Shell metadata (kind "output"). */
  int output_interactive;
  int output_busy;
  int output_has_command_exit_code;
  int output_command_exit_code;
  /* Compiler/tool diagnostic navigation metadata for output views. */
  int output_diagnostic_count;
  int output_diagnostic_index;
  int output_diagnostic_limit;
  int output_diagnostics_truncated;
  /* Additive persistent built-in surface payload (kind "builtin", todo 098). */
  int has_builtin;
  char *builtin_surface;
  char *builtin_mode;
  char *builtin_restore_policy;
  int builtin_cursor;
  char *builtin_selected;
  int builtin_line_count;
  /* Additive New Code Session draft state (surface code-new). */
  char *builtin_draft;
  int builtin_draft_cursor;
  char **builtin_mounts;
  int n_builtin_mounts;
  int builtin_mounts_set;
  char *builtin_focus;
  int builtin_mount_cursor;
  int builtin_mount_scroll;
  int builtin_initial_prompt;
  char *builtin_agent;
  char *builtin_thinking;
  char *builtin_provider;
  char *builtin_model;
  char *builtin_variant;
  /* Additive processes/top surface payload (kind "processes"). */
  int has_processes;
  ServiceProcesses processes;
  /* Additive rendered Markdown payload (kind "markdown", todo 076). */
  int has_markdown;
  ServiceMarkdown markdown;
  char *action_open_path;
  int action_open_line;
  int action_open_col;
  ServiceRow *rows;
  int n_rows;
  char *row_cursor_kind;
  int row_cursor_row;
  char *row_cursor_row_id;
  int row_cursor_col;
  int row_cursor_line;
  char *selection_kind;
  int selection_row;
  char *selection_row_id;
  char **selection_items;
  int n_selection_items;
} ServiceViewEntry;

typedef struct {
  char *kind;
  char *id;
  char *session;
  char *view;
  char *action;
  char *message;
  char *title;
  char *row_id;
  int index;
  int has_index;
} ServiceAttention;

typedef struct {
  char *id;
  char *parent_id;
  char *lane;
  char *lane_kind;
  char *agent;
  char *model;
  char *provider;
  char *variant;
  char *title;
  char *first_message;
  char *last_message;
  char *status;
  char *last_turn;
  char *subagents_filter;
  int prompt_active;
  char *view;
  char *adapter_id;
  char *buffer_id;
  char *work;
  int closed;
  int running;
  long long updated_at;
} ServiceSession;

/* Additive domain.files entry (bounded metadata only; no buffer text). */
typedef struct {
  char *path;
  char *view;
  int modified;
  int modified_on_disk;
  int editable;
} ServiceFile;

typedef struct {
  char *id;
  char *view;
  int x;
  int y;
  int cols;
  int rows;
  int scroll_x;
  int scroll_y;
  int first_line;
  int viewport_cols;
  int viewport_rows;
  /* Additive per-pane content geometry from layout pane viewport metadata
   * (todo 127): raw rows stay in rows/viewport_rows; modeline_rows is the
   * top modeline chrome and content_rows the rows below it. -1 means absent/
   * invalid and host derives the legacy one-row-modeline values. */
  int modeline_rows;
  int content_rows;
  /* Additive transient bottom inset rows for an active Code prompt/steer
   * panel (window-owned; subtracted from the usable transcript viewport). */
  int bottom_inset;
} ServicePane;

/* Deprecated compatibility parse of layout.tabs (todo 157 host removes all
 * tab UI/commands/geometry; todo 156 emits one implicit layout record). Kept
 * only to tolerate legacy/restored snapshots; the host never renders or acts
 * on these entries. Legacy visible-bar layouts are normalized to full-height
 * no-tab pane/scroll geometry by the service client. */
typedef struct {
  char *id;
  char *view;
  char *title;
  char *kind;
} ServiceAreaTab;

/* Additive split tree descriptor parsed from layout.root for divider
 * hit-testing/resize (default ratio 0.5 when the service omits it). */
typedef struct {
  char *path;
  char *orientation;
  int x;
  int y;
  int cols;
  int rows;
  /* First-child end cell: column boundary (vertical) or row boundary
   * (horizontal) matching the rendered pane border/divider position. */
  int divider;
  double ratio;
} ServiceSplit;

typedef struct {
  int seq;
  int cols;
  int rows;
  int has_buffer;
  char *buffer_name;
  int modified;
  int overwrite;
  int has_mark;
  int mark;
  int mark_active;
  int point;
  int has_point_offset;
  int point_line;
  int point_col;
  int cursor_x;
  int cursor_y;
  char *buffer_text;
  int has_buffer_text;
  char *first_line;
  char **visible_lines;
  int n_visible;
  int prompt_active;
  char *prompt_kind;
  char *prompt_text;
  /* Additive active-search view metadata (top-level "search" object, present
   * only while prompt.kind=="search"). */
  int search_active;
  int search_match_start;
  int search_match_end;
  int search_has_match;
  int search_failed;
  int search_backward;
  char *echo;
  char *status;
  int view_schema;
  char *active_view;
  char *active_pane;
  char *focus;
  ServiceViewEntry *entries;
  int n_entries;
  ServicePane *panes;
  int n_panes;
  /* Deprecated tab compatibility fields (parsed tolerantly, ignored for
   * host UI/geometry/commands; see ServiceAreaTab comment). */
  ServiceAreaTab *tabs;
  int n_tabs;
  char *active_tab;
  int active_tab_index;
  /* Additive hidden-bar/tabless live-area flag from layout.tab_bar_hidden. */
  int tab_bar_hidden;
  char *context_id;
  ServiceSplit *splits;
  int n_splits;
  ServiceAttention *attention;
  int n_attention;
  ServiceSession *sessions;
  int n_sessions;
  /* Additive closed-session history rows (domain.sessions closed:true). */
  ServiceSession *history_sessions;
  int n_history_sessions;
  ServiceFile *files;
  int n_files;
  /* Additive shared MRU ring of live view IDs (newest first). */
  char **ring;
  int n_ring;
} ServiceView;

/* M7-T22 bounded view-range response (view_schema 2 / view-range op). Lines
 * are sanitized/truncated with the same client caps as window lines. */
typedef struct {
  int valid;
  char *view_id;
  int start_line;
  char **lines;
  int n_lines;
  int line_count;
  int content_revision;
  int truncated;
  int truncated_lines;
  int truncated_window;
  int limit_lines;
  int limit_line_bytes;
  int limit_bytes;
  int limit_overscan;
  int requested_count;
} ServiceRange;

/* Last shell-error navigation response (bounded fixed-size fields; never
 * includes capability tokens). */
typedef struct {
  int valid;
  char status[64];
  char action[16];
  char path[512];
  char severity[32];
  char message[512];
  int count;
  int index;
  int line;
  int col;
  int output_line;
  int skipped;
  int truncated;
} ServiceErrorNav;

/* Additive save-all structured result (bounded metadata; never text/secrets).
 * Borrowed from the last response until the next response/reset. */
#define SERVICE_CLIENT_MAX_SAVE_ALL_ITEMS 64
#define SERVICE_CLIENT_SAVE_ALL_NAME_CAP 256
#define SERVICE_CLIENT_SAVE_ALL_CODE_CAP 64
#define SERVICE_CLIENT_SAVE_ALL_ERROR_CAP 192
typedef struct {
  char name[SERVICE_CLIENT_SAVE_ALL_NAME_CAP];
  char path[SERVICE_CLIENT_SAVE_ALL_NAME_CAP];
  char view[96];
  char code[SERVICE_CLIENT_SAVE_ALL_CODE_CAP];
  char error[SERVICE_CLIENT_SAVE_ALL_ERROR_CAP];
  int overwrite_required;
  int modified_on_disk;
} ServiceSaveAllItem;

typedef struct {
  int present;
  int ok;
  int total;
  int saved;
  int failed;
  char saved_names[SERVICE_CLIENT_MAX_SAVE_ALL_ITEMS][SERVICE_CLIENT_SAVE_ALL_NAME_CAP];
  int n_saved_names;
  ServiceSaveAllItem failures[SERVICE_CLIENT_MAX_SAVE_ALL_ITEMS];
  int n_failures;
} ServiceSaveAll;

typedef struct ServiceClient ServiceClient;

/* Additive async workspace-search result (read-only; bounded client caps).
 * Never carries query text (the service response does not echo it) and match
 * previews are kept only for host rendering, never logged. */
#define SERVICE_CLIENT_MAX_SEARCH_MATCHES 1000

typedef struct {
  char *path;
  int line;
  int col;
  char *text;
  int line_truncated;
  /* Additive buffer-search metadata (scope buffers/lines). */
  char *name;
  char *view_id;
  int buffer_id;
  int row;
  int offset;
} ServiceSearchMatch;

typedef struct {
  int valid;
  int ok;
  char *request_id;
  char *search_id;
  char *path;
  char *mode;
  char scope[16];
  int case_sensitive;
  int limit;
  ServiceSearchMatch *matches;
  int n_matches;
  int match_count;
  int truncated;
  int per_file_capped;
  int scan_truncated;
  int files_scanned;
  int files_skipped_binary;
  int files_skipped_large;
  int files_skipped_symlink;
  int files_skipped_other;
  long long bytes_scanned;
  int timed_out;
  int cancelled;
  char status[32];
  char code[64];
  int timeout_ms;
} ServiceSearchResult;

void service_search_result_free(ServiceSearchResult *r);

/* Send one asynchronous workspace-search request. Registers the request id so
 * its response never clobbers serialized sync response state and does not
 * block later sync requests; the host polls/takes the completed result by
 * request id. Returns 0 on send and fills *id_out; -1 on failure (errbuf never
 * contains the query). */
int service_client_workspace_search(ServiceClient *c, int *id_out,
                                    const char *query, const char *path,
                                    int regex, int case_sensitive,
                                    int max_results, int timeout_ms,
                                    const char *scope, const char *view,
                                    int recurse,
                                    char *errbuf, size_t errcap);
int service_client_workspace_search_pending(const ServiceClient *c);
/* Pop the oldest completed async search result (ownership moves to out; free
 * with service_search_result_free). Returns 1 if one was popped, else 0. */
int service_client_take_workspace_search(ServiceClient *c,
                                         ServiceSearchResult *out);

/* Additive async man page read result (read-only; bounded client caps).
 * Page text/title/path/links are kept only for host rendering and never
 * logged; the client logs counts/status/flags only. */
#define SERVICE_CLIENT_MAX_MAN_LINES 4000
#define SERVICE_CLIENT_MAX_MAN_SECTIONS 512
#define SERVICE_CLIENT_MAX_MAN_LINKS 256
#define SERVICE_CLIENT_MAX_MAN_AMBIG_SECTIONS 64
#define SERVICE_CLIENT_MAX_MAN_SPANS 4096
#define SERVICE_CLIENT_MAX_MAN_SPANS_PER_LINE 32
#define SERVICE_CLIENT_MAN_STYLE_CAP 32
#define SERVICE_CLIENT_MAN_COLOR_CAP 24
#define SERVICE_CLIENT_MAN_LINE_CAP 1024
#define SERVICE_CLIENT_MAN_TEXT_CAP (128 * 1024)
#define SERVICE_CLIENT_MAN_TITLE_CAP 512
#define SERVICE_CLIENT_MAN_PAGE_CAP 128
#define SERVICE_CLIENT_MAN_SECTION_CAP 32
#define SERVICE_CLIENT_MAN_PATH_CAP 4096
#define SERVICE_CLIENT_MAN_LINK_TEXT_CAP 512
#define SERVICE_CLIENT_MAN_HREF_CAP 512

typedef struct {
  char *title;
  int line;
  int level;
} ServiceManSection;

typedef struct {
  char *text;
  char *href;
  char *page;
  char *section;
  int line;
} ServiceManLink;

/* Sparse byte-offset style span over a plain man line (from additive service
 * "spans"); uncovered text is normal. style/color are bounded class tokens
 * (never page text) and are clamped by the client to the line byte length. */
typedef struct {
  int line;
  int start;
  int end;
  char style[SERVICE_CLIENT_MAN_STYLE_CAP];
  char color[SERVICE_CLIENT_MAN_COLOR_CAP];
} ServiceManSpan;

typedef struct {
  int valid;
  int ok;
  char *request_id;
  char *man_id;
  char *page;
  char *section;
  char *title;
  char *path;
  char status[32];
  char code[64];
  char *text;
  char **lines;
  int n_lines;
  int line_count;
  int output_bytes;
  ServiceManSection *sections;
  int n_sections;
  ServiceManLink *links;
  int n_links;
  ServiceManSpan *spans;
  int n_spans;
  char **ambiguous_sections;
  int n_ambiguous_sections;
  int truncated;
  int truncated_bytes;
  int truncated_lines;
  int truncated_width;
  int links_truncated;
  int sections_truncated;
  int spans_truncated;
  int timed_out;
  int cancelled;
  int timeout_ms;
} ServiceManResult;

void service_man_result_free(ServiceManResult *r);

/* Todo 039 bounded async VC/Git read result. All strings are bounded copies
 * owned by this struct; logs never print paths/branch/line text. */
#define SERVICE_CLIENT_MAX_VC_LINES 4000
#define SERVICE_CLIENT_MAX_VC_HUNKS 512
#define SERVICE_CLIENT_MAX_VC_FILES 512
#define SERVICE_CLIENT_MAX_VC_COMMITS 500
#define SERVICE_CLIENT_MAX_VC_LOG_LINES 4000
#define SERVICE_CLIENT_MAX_VC_WEB_ROWS 150
#define SERVICE_CLIENT_VC_LINE_CAP 1024
#define SERVICE_CLIENT_VC_PATH_CAP 1024
#define SERVICE_CLIENT_VC_REF_CAP 128
#define SERVICE_CLIENT_VC_HUNK_HEADER_CAP 512
#define SERVICE_CLIENT_VC_FILE_FIELD_CAP 1024
#define SERVICE_CLIENT_VC_COMMIT_FIELD_CAP 256
#define SERVICE_CLIENT_VC_SEARCH_CAP 128
#define SERVICE_CLIENT_VC_RANGE_CAP 128

typedef struct {
  char *path;
  char *orig_path;
  char index_status[8];
  char worktree_status[8];
  char state[32];
  int staged;
  int unstaged;
  int untracked;
  int conflicted;
  int deleted;
  int renamed;
  int hunks;
  int binary;
  int large;
} ServiceVcFile;

typedef struct {
  int index;
  int old_start;
  int old_lines;
  int new_start;
  int new_lines;
  int line;
  int open_line;
  int original_line;
  char *header;
  char *path;
} ServiceVcHunk;

typedef struct {
  char *hash;
  char *full_hash;
  char *author;
  char *date;
  char *subject;
  char *refs;
  char **body_lines;
  int n_body_lines;
  int body_truncated;
} ServiceVcCommit;

typedef struct {
  char kind[24];
  char *text;
  int commit;
} ServiceVcLogLine;

typedef struct {
  char *id;
  char type[24];
  char *owner_repo;
  char *repo;
  int number;
  int pr_num;
  int issue_num;
  char *tag;
  char state[8];
  char *pr_state;
  char *branch;
  char *author;
  char *approved_by;
  char *reason;
  char *subject;
  char *updated;
  char *url;
  int comments;
} ServiceVcWebRow;

typedef struct {
  int valid;
  int ok;
  char *request_id;
  char *vc_id;
  char action[24];
  char status[24];
  char code[64];
  char scope[16];
  char format[16];
  int search;
  char *range;
  char *commit;
  char *commit_short;
  char *base;
  int untracked_skipped;
  char *root;
  char *branch;
  char *head;
  char *upstream;
  char *remote;
  int detached;
  int no_head;
  int dirty;
  int binary;
  int large;
  int empty;
  int truncated;
  int timed_out;
  int cancelled;
  int timeout_ms;
  int applied;
  int reverse;
  char *path;
  char mode[16];
  char **lines;
  char **line_kinds;
  int n_lines;
  int line_count;
  int output_bytes;
  ServiceVcLogLine *log_lines;
  int n_log_lines;
  int log_line_count;
  ServiceVcHunk *hunks;
  int n_hunks;
  int hunk_count;
  ServiceVcFile *files;
  int n_files;
  int file_count;
  ServiceVcCommit *commits;
  int n_commits;
  int commit_count;
  ServiceVcWebRow *web_rows;
  int n_web_rows;
  int row_count;
  int staged_count;
  int unstaged_count;
  int untracked_count;
  int conflicted_count;
  int limit;
} ServiceVcResult;

void service_vc_result_free(ServiceVcResult *r);

/* Send one asynchronous bounded VC/Git read request. action is one of
 * info/status/log/diff; safe argv-only git execution happens in the service. */
int service_client_vc(ServiceClient *c, int *id_out, const char *action,
                       const char *path, const char *mode, int limit,
                       int timeout_ms, char *errbuf, size_t errcap);
int service_client_vc_ext(ServiceClient *c, int *id_out, const char *action,
                          const char *path, const char *mode,
                          const char *scope, const char *commit, int untracked,
                          int limit, int timeout_ms, char *errbuf,
                          size_t errcap);
int service_client_vc_ext2(ServiceClient *c, int *id_out, const char *action,
                           const char *path, const char *mode,
                           const char *scope, const char *commit,
                           int untracked, int limit, int timeout_ms,
                           const char *format, const char *search,
                           const char *range, char *errbuf, size_t errcap);
int service_client_vc_apply(ServiceClient *c, int *id_out, const char *path,
                            const char *mode, const char *scope,
                            const char *commit, int hunk, int old_start,
                            int new_start, int reverse, int timeout_ms,
                            char *errbuf, size_t errcap);
/* GitHub/VC extra bounded async request (owner_repo/number/branch/tag/thread/all). */
int service_client_vc_gh(ServiceClient *c, int *id_out, const char *action,
                         const char *path, const char *owner_repo, int number,
                         const char *branch, const char *tag,
                         const char *thread_id, int all, int timeout_ms,
                         char *errbuf, size_t errcap);
int service_client_vc_pending(const ServiceClient *c);
int service_client_take_vc(ServiceClient *c, ServiceVcResult *out);

/* Todo 136 bounded async Docker container service result (additive `docker`
 * op contract from 135). All fields are bounded copies; the host never runs
 * docker/shell and never persists container data. */
#define SERVICE_CLIENT_MAX_DOCKER_ROWS 128
#define SERVICE_DOCKER_ID_CAP 128
#define SERVICE_DOCKER_NAME_CAP 192
#define SERVICE_DOCKER_IMAGE_CAP 256
#define SERVICE_DOCKER_STATUS_CAP 96
#define SERVICE_DOCKER_PORTS_CAP 320
#define SERVICE_DOCKER_CREATED_CAP 160
#define SERVICE_DOCKER_COMMAND_CAP 640
#define SERVICE_DOCKER_LINE_CAP 1024
typedef struct {
  char *id;
  char *name;
  char *image;
  char *status;
  char *ports;
  char *created;
  char *command;
} ServiceDockerContainer;
typedef struct {
  int valid;
  char *request_id;
  char action[32];
  int ok;
  char status[32];
  char code[80];
  char error[256];
  char runtime[32];
  char docker_id[48];
  char capability[64];
  char policy[32];
  char reason[64];
  int stop_enabled;
  int read_only;
  int no_mutation;
  int output_truncated;
  int rows_truncated;
  int fields_truncated;
  int output_bytes;
  int output_limit;
  int rows_limit;
  char *container_id;
  int count;
  int n_containers;
  int row_count;
  int truncated;
  int timed_out;
  int cancelled;
  int timeout_ms;
  int stopped;
  ServiceDockerContainer *containers;
} ServiceDockerResult;
void service_docker_result_free(ServiceDockerResult *r);
/* Send one asynchronous bounded Docker service request. action is
 * list/details/stop; container is the safe validated target id/ref for
 * details/stop (NULL/empty for list). Returns 0 on send and fills *id_out;
 * -1 on failure without echoing container data in errbuf. */
int service_client_docker(ServiceClient *c, int *id_out, const char *action,
                          const char *container, int timeout_ms,
                          char *errbuf, size_t errcap);
int service_client_docker_pending(const ServiceClient *c);
int service_client_take_docker(ServiceClient *c, ServiceDockerResult *out);
/* Todo 135 additive hello docker_access contract: granted/actions plus the
 * separate stop policy (`{granted,policy,reason}`; currently deferred). */
int service_client_docker_access_present(const ServiceClient *c);
int service_client_docker_granted(const ServiceClient *c);
int service_client_docker_stop_granted(const ServiceClient *c);
const char *service_client_docker_stop_policy(const ServiceClient *c);
const char *service_client_docker_stop_reason(const ServiceClient *c);
/* Additive Apt browser host-window capability (hello apt_access). */
int service_client_apt_access_present(const ServiceClient *c);
int service_client_apt_granted(const ServiceClient *c);
/* Send one asynchronous man page read request. Registers the request id in
 * the shared async table by kind so its response never clobbers serialized
 * sync response state and never blocks other service requests. Returns 0 on
 * send and fills *id_out; -1 on failure (errbuf never contains the page). */
int service_client_man(ServiceClient *c, int *id_out, const char *page,
                       const char *section, int timeout_ms, char *errbuf,
                       size_t errcap);
int service_client_man_pending(const ServiceClient *c);
/* Pop the oldest completed async man result (ownership moves to out; free
 * with service_man_result_free). Returns 1 if one was popped, else 0. */
int service_client_take_man(ServiceClient *c, ServiceManResult *out);

ServiceClient *service_client_new(void);
void service_client_free(ServiceClient *c);
/* Cleanly close/reset a client connection and parsed view/negotiation state
 * (used for windowed->legacy fallback; never includes the token). */
void service_client_close(ServiceClient *c);
void service_range_free(ServiceRange *r);

/* Connect, authenticate with hello, read initial view, subscribe. Returns 0
 * on success, -1 on failure with a short message in errbuf (never includes
 * the token). service_client_attach keeps the legacy v1 path; the *_windowed
 * variant optionally negotiates view-window-v1 and view-only-events. It
 * returns 1 (with a short negotiation reason in errbuf, never the token) when
 * hello succeeded but the service lacks/does not negotiate the requested
 * capabilities or view_schema != 2, leaving the client connected cleanly so
 * the host can close/recreate and fall back to legacy v1. */
int service_client_attach(ServiceClient *c, const char *socket_path,
                          const char *token, const char *role,
                          char *errbuf, size_t errcap);
int service_client_attach_windowed(ServiceClient *c, const char *socket_path,
                                   const char *token, const char *role,
                                   int view_window, int view_only_events,
                                   char *errbuf, size_t errcap);
/* Extended attach: same as attach_windowed plus optional processes capability
 * request and host capability token (socket host mode; value sent only in
 * hello and never logged). */
int service_client_attach_ext(ServiceClient *c, const char *socket_path,
                              const char *token, const char *role,
                              int view_window, int view_only_events,
                              int request_processes,
                              int request_process_actions,
                              const char *host_token,
                              char *errbuf, size_t errcap);
/* Same as attach_ext but when initial_cols/initial_rows are positive, combine
 * the initial resize event with the first view request (one view snapshot at
 * the final window size); *initial_resize_applied reports whether the
 * combined resize succeeded (0 means the plain view path was used). */
int service_client_attach_ext_sized(ServiceClient *c,
                                    const char *socket_path,
                                    const char *token, const char *role,
                                    int view_window, int view_only_events,
                                    int request_processes,
                                    int request_process_actions,
                                    const char *host_token,
                                    int initial_cols, int initial_rows,
                                    int *initial_resize_applied,
                                    char *errbuf, size_t errcap);
/* Hello negotiation metadata accessors. */
int service_client_server_view_schema(const ServiceClient *c);
int service_client_negotiated_schema(const ServiceClient *c);
int service_client_has_negotiated(const ServiceClient *c, const char *cap);
int service_client_has_offered(const ServiceClient *c, const char *cap);
int service_client_processes_granted(const ServiceClient *c);
const char *service_client_processes_access_mode(const ServiceClient *c);

/* M7-T23 read-only view-point click mapping: maps 0-based global line/display
 * cell to byte offset. Returns 0 on success and fills *offset_out; -1 on
 * error with code/message in errbuf (never includes the token). */
int service_client_view_point(ServiceClient *c, const char *view_id, int line,
                              int col, int *offset_out, char *errbuf,
                              size_t errcap);

/* Read-only Bred ext/outline fold-service query (`outline` op): returns the
 * foldable heading range around a 0-based line (or the focused point line when
 * line < 0). Offsets are native service byte offsets; errors never include the
 * token. */
typedef struct {
  int line;
  int heading_level;
  int foldable;
  int line_count;
  int content_revision;
  int from_line;
  int from_offset;
  int to_line;
  int to_offset;
} ServiceOutlineFold;

int service_client_outline_foldable(ServiceClient *c, const char *view_id,
                                    int line, ServiceOutlineFold *out,
                                    char *errbuf, size_t errcap);

/* M7-T22 bounded view-range fetch, cached in the client by view_id /
 * start_line / content_revision (client caps: 512 lines, 16 KiB/line,
 * 256 KiB/range). Returns a borrowed pointer valid until the next fetch. */
int service_client_view_range_fetch(ServiceClient *c, const char *view_id,
                                    int start_line, int count,
                                    int expected_revision,
                                    const ServiceRange **out, char *errbuf,
                                    size_t errcap);
const ServiceRange *service_client_cached_view_range(
    const ServiceClient *c, const char *view_id, int start_line,
    int expected_revision);
const ServiceRange *service_client_range_for_line(const ServiceClient *c,
                                                  const char *view_id,
                                                  int global_line,
                                                  int expected_revision);

int service_client_fd(const ServiceClient *c);
int service_client_next_id(ServiceClient *c);
/* Send one JSON request line (without trailing newline). Nonblocking queue
 * accounting: responses decrement outstanding. */
int service_client_send_request(ServiceClient *c, const char *line);
/* Additive request-id tracking for the host input pipeline: register an id
 * before sending its v1 request, then take the correlated response once it
 * arrives (independent of global last-response flags and nested sync requests).
 * Returns 1 when a completed tracked response was taken, 0 if still pending;
 * the slot is removed in both cases (untrack_id clears an abandoned slot). */
int service_client_track_id(ServiceClient *c, const char *id);
void service_client_untrack_id(ServiceClient *c, const char *id);
int service_client_take_tracked(ServiceClient *c, const char *id, int *ok,
                                int *seq, char *code, size_t codecap,
                                char *err, size_t errcap);
int service_client_outstanding(const ServiceClient *c);
int service_client_outstanding_sync(const ServiceClient *c);
/* Poll/read and process lines from the socket. timeout_ms < 0 blocks; 0
 * drains available data. Returns processed line count, -1 on EOF/error. */
int service_client_poll(ServiceClient *c, int timeout_ms);
int service_client_wait_idle(ServiceClient *c, int timeout_ms);
int service_client_view_updated(ServiceClient *c);
int service_client_external_event(ServiceClient *c);
const ServiceView *service_client_view(const ServiceClient *c);
int service_client_closed(const ServiceClient *c);
int service_client_last_ok(const ServiceClient *c);
/* Borrowed id of the last regular response ("" before any); used to match
 * out-of-line async scroll completions without waiting. */
const char *service_client_last_response_id(const ServiceClient *c);
const char *service_client_last_code(const ServiceClient *c);
/* Borrowed error message from the last regular response ("" if none/ok). */
const char *service_client_last_error(const ServiceClient *c);
/* Additive clipboard payload from an apply response (copy/cut/cut-line/
 * delete-word). Returns 1 when the last response carried a clipboard object.
 * Text is borrowed until the next response/reset and must never be logged
 * verbatim. */
int service_client_last_clipboard(const ServiceClient *c, const char **text,
                                  size_t *len, const char **action);
const ServiceErrorNav *service_client_last_error_nav(const ServiceClient *c);
/* Additive top-level Dir response fields (action/path/target/mode/link_target
 * and show_hidden/show_backups when present). Borrowed until next response. */
typedef struct {
  int present;
  char *action;
  char *path;
  char *target;
  char *mode;
  char *link_target;
  int has_show_hidden;
  int show_hidden;
  int has_show_backups;
  int show_backups;
} ServiceDirResponse;
const ServiceDirResponse *service_client_last_dir_response(const ServiceClient *c);
/* Additive goto-definition response fields (word/path/line/col). Borrowed
 * until the next response/reset; host logs only bounded relative paths. */
typedef struct {
  int present;
  char *word;
  char *path;
  int line;
  int col;
} ServiceGotoResponse;
const ServiceGotoResponse *service_client_last_goto(const ServiceClient *c);

/* Additive cuts-list response (newest-first bounded kill-ring previews). Text
 * is borrowed until the next response/reset and must never be logged verbatim;
 * insert-cut addresses entries by index. */
#define SERVICE_CLIENT_MAX_CUTS 32
typedef struct {
  char *text;
  int bytes;
  int truncated;
} ServiceCutEntry;
typedef struct {
  int present;
  int count;
  int total_bytes;
  int max_entries;
  int max_entry_bytes;
  int max_bytes;
  int preview_bytes;
  int truncated;
  ServiceCutEntry entries[SERVICE_CLIENT_MAX_CUTS];
} ServiceCutsResponse;
const ServiceCutsResponse *service_client_last_cuts(const ServiceClient *c);

/* Additive 066 symbol candidate list (definition/goto-definition/symbol-at-point).
 * Bounded client-side; paths are safe service-emitted work-root-relative
 * paths (or attempted outside-root paths) and are never logged verbatim. */
#define SERVICE_CLIENT_MAX_CANDIDATES 200
typedef struct {
  char *id;
  char *name;
  char *kind;
  char *role;
  char *scope;
  char *scope_kind;
  char *root_id;
  char *root_path;
  char *path;
  char *root_rel_path;
  char *provider;
  char *provider_detail;
  int line;
  int col;
  double confidence;
  int rank;
} ServiceCandidate;
typedef struct {
  int present;
  int ok;
  char status[32];
  char *op;
  char *query_id;
  char *word;
  int opened;
  int ambiguous;
  int timed_out;
  int cancelled;
  int stale;
  char *provider;
  ServiceCandidate *items;
  int n_candidates;
  int candidate_count;
  char *selected_id;
  char *selected_name;
  char *selected_path;
  int selected_line;
  int selected_col;
  int truncated;
  long long index_revision;
  long long revision;
} ServiceCandidates;
const ServiceCandidates *service_client_last_candidates(const ServiceClient *c);

/* Additive async symbol-query result (todo 068; workspace-symbol / references).
 * Owned by the result queue and freed with service_symbol_result_free. The
 * service never echoes query text/symbol names in logs; candidates hold only
 * safe relative paths (or attempted paths) for host display. */
typedef struct {
  int valid;
  char *request_id;
  ServiceCandidates candidates;
} ServiceSymbolResult;
void service_symbol_result_free(ServiceSymbolResult *r);
int service_client_workspace_symbol(ServiceClient *c, int *id_out,
                                    const char *query, int limit,
                                    int timeout_ms, char *errbuf,
                                    size_t errcap);
int service_client_references(ServiceClient *c, int *id_out,
                              const char *symbol, const char *path,
                              int include_declaration, int limit,
                              int timeout_ms, char *errbuf, size_t errcap);
int service_client_symbol_cancel(ServiceClient *c, const char *request_id,
                                 char *errbuf, size_t errcap);
int service_client_symbols_pending(const ServiceClient *c);
int service_client_take_symbol(ServiceClient *c, ServiceSymbolResult *out);
/* Additive Code agent/model catalog/status response (bounded caps; borrowed
 * until the next response/reset). */
#define SERVICE_CLIENT_MAX_CODE_AGENTS 64
#define SERVICE_CLIENT_MAX_CODE_MODELS 512
#define SERVICE_CLIENT_MAX_CODE_PROVIDERS 64
#define SERVICE_CLIENT_MAX_CODE_VARIANTS 32
typedef struct {
  char *id;
  char *name;
  char *mode;
  char *description;
  int hidden;
} ServiceCodeAgent;
typedef struct {
  char *id;
  char *name;
} ServiceCodeProvider;
typedef struct {
  char *id;
  char *provider_id;
  char *name;
  char *status;
  int enabled;
  char **variants;
  int n_variants;
} ServiceCodeModel;
typedef struct {
  int present;
  int ok;
  char *action;
  char *adapter;
  char *adapter_id;
  char *session_id;
  char *agent;
  char *model;
  char *provider;
  char *variant;
  char *status;
  ServiceCodeAgent *agents;
  int n_agents;
  ServiceCodeProvider *providers;
  int n_providers;
  ServiceCodeModel *models;
  int n_models;
} ServiceCodeConfig;
const ServiceCodeConfig *service_client_last_code_config(const ServiceClient *c);
/* Additive code-mounts candidate/default selection metadata (bounded; no
 * candidate path/value logging). Candidate order is preserved. */
#define SERVICE_CLIENT_MAX_CODE_MOUNTS 128
typedef struct {
  char *path;
  char *label;
  int ro;
  int value;
} ServiceCodeMountCandidate;
typedef struct {
  int present;
  int ok;
  int container;
  char *create_mode;
  char *work;
  ServiceCodeMountCandidate *candidates;
  int n_candidates;
  char **defaults;
  int n_defaults;
} ServiceCodeMounts;
const ServiceCodeMounts *service_client_last_code_mounts(const ServiceClient *c);
/* Additive structured save-all response metadata (counts/saved names/failures
 * with safe short code/error; never file contents or secrets). */
const ServiceSaveAll *service_client_last_save_all(const ServiceClient *c);
/* Additive host-window prompt draft response (host-only; never logged). */
#define SERVICE_CLIENT_MAX_WINDOW_PROMPTS 64
typedef struct {
  char *view;
  char *kind;
  char *text;
  int cursor;
} ServiceWindowPrompt;
int service_client_last_window_prompt_count(const ServiceClient *c);
const ServiceWindowPrompt *service_client_last_window_prompt_at(
    const ServiceClient *c, int index);
/* Additive native buffer-compare response metadata (GAP-02). */
typedef struct {
  int present;
  int ok;
  int identical;
  int changed;
  int other;
  int line;
  int line_count;
  int hunk_count;
  int truncated;
  char action[16];
  char side[8];
  char code[64];
  char message[256];
  char target_view[128];
  char target_buffer[256];
  char view_id[128];
  char a_name[160];
  char b_name[160];
  char title[256];
} ServiceCompare;
const ServiceCompare *service_client_last_compare(const ServiceClient *c);
const ServiceViewEntry *service_view_find_entry(const ServiceView *v,
                                                 const char *id);

/* M7-T22 window-aware entry accessors: map a 0-based global line/row through
 * the negotiated window (window_start_line) or legacy full lines[]; return
 * NULL for lines/rows outside the available window (never a stale line). */
int service_entry_line_count(const ServiceViewEntry *e);
int service_entry_content_revision(const ServiceViewEntry *e);
const char *service_entry_line_at(const ServiceViewEntry *e,
                                  int global_line);
const ServiceRow *service_entry_row_at(const ServiceViewEntry *e,
                                       int global_row);
const ServiceRow *service_entry_row_by_id(const ServiceViewEntry *e,
                                          const char *row_id);

#endif
