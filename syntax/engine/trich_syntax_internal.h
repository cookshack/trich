/*
 * Internal (archive-private) helpers shared by trich_syntax.c and
 * host_bridge.c.  Not part of the public host include path.
 */
#ifndef TRICH_SYNTAX_INTERNAL_H
#define TRICH_SYNTAX_INTERNAL_H

#include <stdatomic.h>

#include "trich_syntax.h"

#ifdef __cplusplus
extern "C" {
#endif

/* Attach an external atomic cancel flag checked by every in-flight engine
 * operation (in addition to trich_syntax_engine_cancel / the internal flag).
 * The caller owns the flag and must keep it alive until the engine is freed.
 * Passing NULL detaches it.  trich_syntax_set_text does not clear the external
 * flag, so a coordinator can safely cancel before/while an operation starts. */
void trich_syntax_engine_set_external_cancel(trich_syntax_engine *engine,
                                            atomic_int *flag);

#ifdef __cplusplus
}
#endif

#endif /* TRICH_SYNTAX_INTERNAL_H */
