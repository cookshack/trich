/* Headless native vertical-slice core for trich (M1-T4).
 *
 * The API separates editor events/state from the CLI and from rendering.
 * A host feeds SliceEvent records into slice_apply(); each call returns the
 * resolved command, effects, and state diffs suitable for a canonical .trace
 * step. State accessors expose buffers, point/mark, prompt, echo, viewport,
 * and quit. No display or Wayland code lives here.
 */
#ifndef TRICH_SLICE_H
#define TRICH_SLICE_H

#include <stddef.h>

#define SLICE_MAX_ARGS 4
#define SLICE_MAX_EFFECTS 12
#define SLICE_MAX_DIFFS 32

typedef enum {
  SLICE_EVENT_OPEN,
  SLICE_EVENT_KEY,
  SLICE_EVENT_TYPE,
  SLICE_EVENT_SAVE,
  SLICE_EVENT_RESIZE,
  SLICE_EVENT_INJECT,
  SLICE_EVENT_COMMAND,
  SLICE_EVENT_QUIT
} SliceEventType;

typedef struct {
  SliceEventType type;
  const char *s1; /* path / seq / text / command name / inject kind */
  const char *s2; /* inject id */
  const char *s3; /* inject text or lsp method */
  const char *s4; /* inject lsp json */
  int i1;         /* resize cols */
  int i2;         /* resize rows */
  int u;          /* optional Bred universal argument for key events */
  int argc;
  const char *args[SLICE_MAX_ARGS];
} SliceEvent;

typedef enum {
  SLICE_VALUE_STRING,
  SLICE_VALUE_INT,
  SLICE_VALUE_ATOM
} SliceValueKind;

typedef struct {
  SliceValueKind kind;
  char *s;
  long i;
} SliceValue;

typedef struct {
  char name[48];
  SliceValue args[6];
  int nargs;
} SliceEffect;

typedef struct {
  char key[192];
  SliceValue oldv;
  SliceValue newv;
} SliceDiff;

typedef struct {
  int ok;
  char error[256];
  char command[64];
  SliceEffect effects[SLICE_MAX_EFFECTS];
  int neffects;
  SliceDiff diffs[SLICE_MAX_DIFFS];
  int ndiffs;
} SliceResult;

typedef struct SliceCore SliceCore;

/* Event constructors (optional convenience for embedded hosts). */
SliceEvent slice_event_open(const char *path);
SliceEvent slice_event_key(const char *seq);
SliceEvent slice_event_type(const char *text);
SliceEvent slice_event_save(const char *path);
SliceEvent slice_event_resize(int cols, int rows);
SliceEvent slice_event_command(const char *name, const char **args, int argc);
SliceEvent slice_event_quit(void);

/* Core lifecycle. work_root is the directory relative file paths resolve
 * against; NULL means the current working directory. */
SliceCore *slice_new(const char *work_root);
void slice_free(SliceCore *core);

/* Result lifecycle. slice_result_init() then slice_apply(); free after use. */
void slice_result_init(SliceResult *res);
void slice_result_free(SliceResult *res);

/* Feed one event; returns res->ok (0 on error). */
int slice_apply(SliceCore *core, const SliceEvent *event, SliceResult *res);

/* Returns 1 for a syntactic OS path attempt (non-empty, no NUL/control bytes,
 * no drive-like prefix); absolute paths and `..` are allowed. */
int slice_path_attempt_ok(const char *p);

/* Direct API wrappers over slice_apply (open/save/key/insert/command). */
int slice_open(SliceCore *core, const char *path, SliceResult *res);
int slice_open_text(SliceCore *core, const char *name, const char *text,
                    SliceResult *res);
int slice_save(SliceCore *core, const char *path, SliceResult *res);
int slice_key(SliceCore *core, const char *seq, SliceResult *res);
int slice_key_arg(SliceCore *core, const char *seq, int u, SliceResult *res);
int slice_insert(SliceCore *core, const char *text, SliceResult *res);
int slice_command(SliceCore *core, const char *name, const char **args,
                  int argc, SliceResult *res);

/* State accessors. Buffer pointers stay valid until the next slice_apply(). */
int slice_buffer_count(const SliceCore *core);
const char *slice_buffer_name(const SliceCore *core, int index);
const char *slice_buffer_mode(const SliceCore *core, int index);
const char *slice_buffer_text(const SliceCore *core, int index);
int slice_buffer_modified(const SliceCore *core, int index);
int slice_buffer_overwrite(const SliceCore *core, int index);
int slice_buffer_id(const SliceCore *core, int index);
int slice_buffer_point(const SliceCore *core, int index);
int slice_buffer_has_mark(const SliceCore *core, int index);
int slice_buffer_mark(const SliceCore *core, int index);
int slice_buffer_mark_active(const SliceCore *core, int index);

int slice_current_index(const SliceCore *core);
const char *slice_current_name(const SliceCore *core);
const char *slice_current_text(const SliceCore *core);
int slice_current_modified(const SliceCore *core);
int slice_current_overwrite(const SliceCore *core);
size_t slice_point(const SliceCore *core);
int slice_has_mark(const SliceCore *core);
size_t slice_mark(const SliceCore *core);
int slice_mark_active(const SliceCore *core);

const char *slice_echo(const SliceCore *core);
int slice_kill_ring_count(const SliceCore *core);
const char *slice_kill_ring_head(const SliceCore *core, size_t *len);
/* Newest-first kill-ring entry accessor (index 0 is the head). Returns NULL
 * and zero length when index is out of range; text is borrowed until the next
 * slice_apply(). */
const char *slice_kill_ring_entry(const SliceCore *core, int index,
                                  size_t *len);
int slice_prompt_active(const SliceCore *core);
const char *slice_prompt_kind(const SliceCore *core);
const char *slice_prompt_text(const SliceCore *core);
int slice_search_active(const SliceCore *core);
int slice_search_failed(const SliceCore *core);
int slice_search_has_match(const SliceCore *core);
size_t slice_search_match_start(const SliceCore *core);
size_t slice_search_match_end(const SliceCore *core);
int slice_cols(const SliceCore *core);
int slice_rows(const SliceCore *core);
int slice_quit_requested(const SliceCore *core);

#endif
