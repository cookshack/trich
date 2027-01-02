/* Todo 136 host-only Docker Containers / Docker Details buffers.
 *
 * Bred-style host-rendered read-only views over the bounded Go service
 * `docker` op contract (card 135): list/details/stop run only in the service;
 * this module owns presentation, selection/scroll, native y/n stop
 * confirmation, pointer hit-testing and bounded safe logging. Container data
 * is never persisted to restore/canonical state and is sanitized/redacted
 * before render or log. */
#ifndef TRICH_HOST_DOCKER_H
#define TRICH_HOST_DOCKER_H

#include <stddef.h>

#include "service-client.h"

struct Host;
struct ShmBuffer;

#define HOST_DOCKER_MAX_ROWS SERVICE_CLIENT_MAX_DOCKER_ROWS
#define HOST_DOCKER_ID_CAP SERVICE_DOCKER_ID_CAP
#define HOST_DOCKER_NAME_CAP SERVICE_DOCKER_NAME_CAP
#define HOST_DOCKER_IMAGE_CAP SERVICE_DOCKER_IMAGE_CAP
#define HOST_DOCKER_STATUS_CAP SERVICE_DOCKER_STATUS_CAP
#define HOST_DOCKER_PORTS_CAP SERVICE_DOCKER_PORTS_CAP
#define HOST_DOCKER_CREATED_CAP SERVICE_DOCKER_CREATED_CAP
#define HOST_DOCKER_COMMAND_CAP SERVICE_DOCKER_COMMAND_CAP
#define HOST_DOCKER_LINE_CAP SERVICE_DOCKER_LINE_CAP
#define HOST_DOCKER_SHORT_ID_CAP 16
#define HOST_DOCKER_LOG_ROWS 12
#define HOST_DOCKER_DEFAULT_TIMEOUT_MS 5000
#define HOST_DOCKER_MAX_TIMEOUT_MS 30000
#define HOST_DOCKER_DETAIL_LINES 9
#define HOST_DOCKER_CONTAINER_FIELD_CAP 256

typedef struct {
  char id[HOST_DOCKER_ID_CAP];
  char name[HOST_DOCKER_NAME_CAP];
  char image[HOST_DOCKER_IMAGE_CAP];
  char status[HOST_DOCKER_STATUS_CAP];
  char ports[HOST_DOCKER_PORTS_CAP];
  char created[HOST_DOCKER_CREATED_CAP];
  char command[HOST_DOCKER_COMMAND_CAP];
  int stopping;
} HostDockerRow;

typedef struct {
  int active;
  int have_view;
  /* containers list (surface "docker") */
  int list_in_flight;
  int list_request_id;
  char list_request_id_str[32];
  int list_generation;
  int list_state; /* 0 idle, 1 loading, 2 ready, 3 error */
  int list_seen;
  char list_code[80];
  int n_rows;
  int row_count;
  int list_truncated;
  HostDockerRow rows[HOST_DOCKER_MAX_ROWS];
  int selection;
  char selected_id[HOST_DOCKER_ID_CAP];
  int scroll;
  int last_lines;
  /* details (surface "docker-details") */
  int details_in_flight;
  int details_request_id;
  char details_request_id_str[32];
  int details_generation;
  int details_state;
  int details_seen;
  char details_code[80];
  char details_target_id[HOST_DOCKER_ID_CAP];
  char details_short_id[HOST_DOCKER_SHORT_ID_CAP];
  HostDockerRow detail;
  int details_have;
  int details_scroll;
  int details_last_lines;
  /* stop confirmation + in-flight action */
  int action_kind; /* 1 = stop container */
  char action_id[HOST_DOCKER_ID_CAP];
  char action_name[HOST_DOCKER_NAME_CAP];
  char action_image[HOST_DOCKER_IMAGE_CAP];
  char action_status[HOST_DOCKER_STATUS_CAP];
  char action_short_id[HOST_DOCKER_SHORT_ID_CAP];
  int action_generation;
  int stop_in_flight;
  int stop_request_id;
  char stop_request_id_str[32];
  char stop_id[HOST_DOCKER_ID_CAP];
  char stop_short_id[HOST_DOCKER_SHORT_ID_CAP];
  int stop_generation;
} HostDocker;

/* Pure helpers (also covered by host unit tests). */
void host_docker_sanitize(const char *raw, char *out, size_t cap);
void host_docker_short_id(const char *id, char *out, size_t cap);
void host_docker_format_image(const char *image, char *out, size_t cap);
void host_docker_layout_columns(const HostDocker *d, int avail_cols,
                                int *id_w, int *name_w, int *image_w,
                                int *prefix_w, int *icon_w);
void host_docker_format_row(const HostDockerRow *row, int id_w, int name_w,
                            int image_w, char *out, size_t cap);

/* Surface predicates / lifecycle. */
int host_docker_containers_active(const struct Host *h);
int host_docker_details_active(const struct Host *h);
int host_docker_active(const struct Host *h);
int host_docker_open(struct Host *h, const char *source);
int host_docker_show_details(struct Host *h, const char *source);
int host_docker_show_details_other(struct Host *h, const char *source);
int host_docker_refresh(struct Host *h, const char *source);
int host_docker_stop(struct Host *h, const char *source);
int host_docker_confirm_kind(const char *kind);
int host_docker_confirm_submit(struct Host *h, const char *kind,
                               const char *source);
void host_docker_confirm_cancel(struct Host *h, const char *kind, int choice,
                                const char *source);
void host_docker_cancel_ui(struct Host *h, const char *source);
void host_docker_sync_ui(struct Host *h);
void host_docker_poll(struct Host *h);
int host_docker_pending(const struct Host *h);

/* Pane render, pointer, keys, status/log/script hooks. */
void host_docker_draw_pane(struct Host *h, struct ShmBuffer *b,
                           const ServiceViewEntry *ae,
                           const ServicePane *p, int x0, int y0,
                           int x1, int y1, int content_y0, int content_rows,
                           int has_tabs, int focused);
int host_docker_pointer_click(struct Host *h, double lx, double ly,
                              const char *source);
int host_docker_page_key(struct Host *h, const char *seq, const char *source);
int host_docker_key(struct Host *h, const char *seq);
int host_docker_pane_edge(struct Host *h, int bottom, const char *source);
int host_docker_scroll_by(struct Host *h, int delta, const char *source);
void host_docker_status_text(struct Host *h, char *out, size_t cap,
                             int log_safe);
void host_docker_log_status(struct Host *h, const char *source);
void host_docker_log_lines(struct Host *h, const char *source);
int host_docker_script(struct Host *h, char *rest);
uint64_t host_docker_scene_row_hash(const struct Host *h, int grid_row,
                                    int row_h);
void host_docker_modeline_label(const struct Host *h,
                                const ServiceViewEntry *e, char *out,
                                size_t cap);

#endif
