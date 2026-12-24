/* Additive interactive latency instrumentation + deterministic bench input
 * scheduler. Off by default: all hooks are cheap no-ops unless the host was
 * started with --latency-samples PATH or --latency-bench FILE. The recorder
 * never stores typed text, paths, option values, tokens or secrets; samples
 * carry only event kinds/counts/sequence ids and monotonic timings. */
#ifndef HOST_LATENCY_H
#define HOST_LATENCY_H

struct Host;
struct ShmBuffer;

typedef struct HostLatency HostLatency;

int host_latency_init(struct Host *h);
void host_latency_finish(struct Host *h);
void host_latency_free(struct Host *h);

/* Input sources are fixed enums; no user strings are recorded. */
enum {
  HOST_LAT_SRC_WAYLAND = 0,
  HOST_LAT_SRC_BENCH,
  HOST_LAT_SRC_SCRIPT,
  HOST_LAT_SRC_REPEAT,
  HOST_LAT_SRC_HOST
};

/* Push/pop source around an injection wrapper; nesting is reference counted. */
void host_latency_source_push(struct Host *h, int source);
void host_latency_source_pop(struct Host *h);

/* Top-level input item begin/end. kind is a fixed enum/index string chosen by
 * the caller (e.g. "key", "text", "dir", "scroll", "window", "repeat"). Nested
 * calls are folded into the active item. */
void host_latency_input_begin(struct Host *h, const char *kind, int repeat);
void host_latency_input_end(struct Host *h);

/* Service request send/response timing hooks. */
void host_latency_service_send(struct Host *h, const char *op);
/* Additive async request correlation hooks for the ordered input pipeline.
 * A handle is captured while the input item is active; send/response hooks
 * update that same input record by request id independent of active_index. */
int host_latency_input_handle(const struct Host *h);
void host_latency_input_request_begin(struct Host *h, int handle,
                                      const char *op);
void host_latency_input_request_send(struct Host *h, int handle,
                                     const char *req_id);
void host_latency_input_request_response(struct Host *h, const char *req_id,
                                         double t_poll, double t_view);
void host_latency_pump_end(struct Host *h, double t0, double t_poll,
                           double t_view, int view_updated, int external);

/* Render/present/frame pacing hooks. */
void host_latency_note_buffer(struct Host *h, const struct ShmBuffer *b);
void host_latency_render_begin(struct Host *h);
void host_latency_render_end(struct Host *h);
/* Additive pipeline diagnostics: called once per present immediately before
 * host_latency_frame_commit. inflight counts frame callbacks pending including
 * the one just allocated; catchup_* describes missed dirty rows the picked
 * buffer just caught up from the canvas; damage_* describes the damage that
 * will be attached; parity_* is the optional per-attach pixel verification. */
void host_latency_note_pipeline(struct Host *h, int inflight, int busy_buffers,
                                int catchup_full, int catchup_bands,
                                int catchup_rows, int damage_full,
                                int damage_rows, int parity_pixels,
                                int parity_rows);
int host_latency_frame_commit(struct Host *h);
void host_latency_frame_present(struct Host *h);
void host_latency_frame_done(struct Host *h, int frame_seq);
void host_latency_buffer_release(struct Host *h);

/* Event-loop poll accounting (zero-timeout spin/stall diagnostics). */
void host_latency_note_dispatch(struct Host *h, int timeout_ms);

/* Frame-callback cancellation diagnostics (resize/teardown). */
void host_latency_note_frame_cancel(struct Host *h, int pending);
void host_latency_after_present(struct Host *h);

/* Deterministic bench action scheduler driven by the real event loop. */
void host_latency_bench_start(struct Host *h);
int host_latency_bench_tick(struct Host *h, double now);
int host_latency_bench_timeout_ms(struct Host *h);
int host_latency_bench_should_exit(struct Host *h, double now);

#endif /* HOST_LATENCY_H */
