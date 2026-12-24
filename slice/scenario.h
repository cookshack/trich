/* Scenario runner shared by the standalone trich-slice CLI and the Wayland
 * host's deterministic scenario mode. It parses v0 .scn files, writes fixture
 * files, feeds events into the slice core (optionally through a host callback),
 * evaluates expectations, and emits canonical .state/.frame/.trace files. */
#ifndef TRICH_SLICE_SCENARIO_H
#define TRICH_SLICE_SCENARIO_H

#include "trich_slice.h"
#include "sexpr.h"

typedef int (*SliceScenarioApplyFn)(void *ctx, const SliceEvent *ev,
                                    const SxNode *event_node, int seq,
                                    SliceResult *res);

typedef struct {
  const char *scenario_path;
  const char *work_arg;
  const char *state_arg;
  const char *frame_arg;
  const char *trace_arg;
  int emit_defaults; /* write <name>.{state,frame,trace} when paths are NULL */
  SliceScenarioApplyFn apply; /* NULL: slice_apply(core, ev, res) */
  void *ctx;
  SliceCore *core; /* optional externally owned core (not freed here) */
} SliceScenarioOptions;

/* Returns 0 on pass, 1 on failure. Prints PASS/FAIL summary lines. */
int slice_scenario_run(const SliceScenarioOptions *opt);

/* Shared helpers used by the scenario runner, the stdio protocol, and hosts.
 * Keeping these in one place means protocol mode and scenario mode apply the
 * same event parser, path validation, workspace root, and canonical
 * state/frame builders. */
int slice_safe_rel_path(const char *p);
int slice_work_init(const char *work_arg, char **out_work, int *out_temp);
void slice_work_cleanup(char *work, int temp);
SxNode *slice_build_state(const SliceCore *core);
SxNode *slice_build_frame(const SliceCore *core);
int slice_event_from_node(const SxNode *node, SliceEvent *ev, char *err,
                          size_t err_size);
/* Canonical text (same output as sx_print_canonical) for one AST root. The
 * returned buffer is malloc'd; caller frees. NULL on allocation failure. */
char *slice_ast_to_text(const SxNode *root, size_t *out_len);

#endif
