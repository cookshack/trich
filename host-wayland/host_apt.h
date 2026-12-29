/* Native Apt browser host helpers (additive):
 * Bred-style apt search/info/contents/install/remove commands rendered into
 * service-owned editable transient output views. This module never spawns
 * processes: all package access goes through the Go service `apt` op using
 * fixed argv-only helpers; the host extracts package/path text from the
 * focused result view and routes keys/commands/prompts. */
#ifndef TRICH_HOST_APT_H
#define TRICH_HOST_APT_H

#include <stddef.h>

#include "service-client.h"

struct Host;

#define HOST_APT_SUBJECT_CAP 160
#define HOST_APT_LINE_CAP 4096

const char *host_apt_surface(const ServiceViewEntry *e);
int host_apt_is_search_surface(const ServiceViewEntry *e);
int host_apt_is_contents_surface(const ServiceViewEntry *e);
int host_apt_package_prefix_len(const char *line);
int host_apt_extract_package(const char *line, char *out, size_t cap);
int host_apt_extract_path(const char *line, char *out, size_t cap);

int host_apt_search_prompt(struct Host *h, const char *source);
int host_apt_search_submit(struct Host *h, const char *source);
int host_apt_move(struct Host *h, int delta, const char *source);
int host_apt_action(struct Host *h, const char *action, int other,
                    const char *source);
int host_apt_open_current(struct Host *h, int other, const char *source);
int host_apt_clickable_at(const ServiceViewEntry *e, int line, int col);
int host_apt_pointer_click(struct Host *h, const ServiceViewEntry *e, int line,
                           int col, int click_type, const char *source);
int host_apt_key(struct Host *h, const ServiceViewEntry *e, const char *tok);

#endif
