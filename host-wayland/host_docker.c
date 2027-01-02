/* Todo 136 host-only Docker Containers / Docker Details buffers.
 *
 * All container discovery/actions come from the bounded Go service `docker`
 * op (card 135). This file never spawns docker/shell and never persists
 * container data: rows/details are window-local, sanitized/redacted/bounded
 * before rendering or logging, and stale/cancelled async responses are
 * ignored by request-id/generation matching. */
#include "host_internal.h"
#include "host_docker.h"

#include <math.h>

static void docker_note_dirty(Host *h) {
  if (!h)
    return;
  h->redraw_needed = 1;
  if (h->canvas_valid && host_docker_active(h))
    h->redraw_partial_ok = 1;
}

/* ---------- pure sanitizer / formatter helpers ---------- */

static int docker_ci_prefix(const char *s, const char *lit) {
  while (*lit) {
    if (!*s)
      return 0;
    if (tolower((unsigned char)*s) != tolower((unsigned char)*lit))
      return 0;
    s++;
    lit++;
  }
  return 1;
}

static size_t docker_secret_marker_len(const char *s) {
  static const char *markers[] = {
    "token=", "token:", "password=", "password:", "secret=", "secret:",
    "authorization:", "bearer ", "api_key=", "apikey=", "access_token=",
    "private_key=", "passwd=", "pwd=", "--password=", "--token=",
    "--secret=", "docker_password=", "registry_password="
  };
  size_t i;

  if (!s || !s[0])
    return 0;
  for (i = 0; i < sizeof(markers) / sizeof(markers[0]); i++) {
    if (docker_ci_prefix(s, markers[i]))
      return strlen(markers[i]);
  }
  return 0;
}

/* Strip control bytes/ANSI escapes, collapse whitespace, redact common
 * credential markers, and bound UTF-8-safely. Defense in depth so a hostile
 * container name/image/command/port/status can never inject terminal control
 * or leak a credential into the host frame or log. */
void host_docker_sanitize(const char *raw, char *out, size_t cap) {
  char tmp[HOST_DOCKER_LINE_CAP];
  const unsigned char *p = (const unsigned char *)(raw ? raw : "");
  size_t t = 0;
  size_t n = 0;
  size_t i;
  int last_space = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  while (*p && t + 1 < sizeof(tmp)) {
    unsigned char c = *p++;

    if (c == 0x1b) {
      /* Drop CSI/OSC-ish escape body up to a final byte. */
      if (*p == '[') {
        p++;
        while (*p && (unsigned char)*p >= 0x20 && (unsigned char)*p <= 0x3f)
          p++;
        if (*p >= 0x40 && (unsigned char)*p <= 0x7e)
          p++;
      }
      else if (*p == ']') {
        p++;
        while (*p && *p != '\a' && *p != 0x1b)
          p++;
        if (*p == '\a')
          p++;
      }
      else if (*p)
        p++;
      continue;
    }
    if (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' ||
        c == '\v') {
      if (!last_space && t > 0)
        tmp[t++] = ' ';
      last_space = 1;
      continue;
    }
    if (c < 0x20 || c == 0x7f)
      continue;
    tmp[t++] = (char)c;
    last_space = 0;
  }
  tmp[t] = '\0';
  while (t > 0 && tmp[t - 1] == ' ')
    tmp[--t] = '\0';
  i = 0;
  while (i < t && tmp[i] == ' ')
    i++;
  while (i < t && n + 1 < cap) {
    size_t mlen = docker_secret_marker_len(tmp + i);

    if (mlen > 0) {
      size_t j = 0;

      while (j < mlen && n + 1 < cap)
        out[n++] = tmp[i + j++];
      if (n + 10 < cap) {
        memcpy(out + n, "<redacted>", 10);
        n += 10;
      }
      i += mlen;
      while (i < t && tmp[i] != ' ' && tmp[i] != ',' && tmp[i] != ';' &&
             tmp[i] != ')' && tmp[i] != ']')
        i++;
      continue;
    }
    if ((docker_ci_prefix(tmp + i, "http://") ||
         docker_ci_prefix(tmp + i, "https://")) &&
        n + 5 < cap) {
      memcpy(out + n, "[url]", 5);
      n += 5;
      while (i < t && tmp[i] != ' ' && tmp[i] != '"' && tmp[i] != '\'' &&
             tmp[i] != '<' && tmp[i] != '>')
        i++;
      continue;
    }
    if (tmp[i] == '/' &&
        (i == 0 || strchr(" \t\"'([{=:,", tmp[i - 1]) != NULL) &&
        n + 6 < cap) {
      memcpy(out + n, "[path]", 6);
      n += 6;
      i++;
      while (i < t) {
        unsigned char c = (unsigned char)tmp[i];

        if (!(isalnum(c) || c == '.' || c == '_' || c == '~' || c == '@' ||
              c == '%' || c == '+' || c == '-' || c == '/'))
          break;
        i++;
      }
      continue;
    }
    out[n++] = tmp[i++];
  }
  /* Trim a possibly cut trailing UTF-8 sequence so display stays valid. */
  if (n > 0 && (unsigned char)out[n - 1] >= 0x80) {
    size_t k = n;

    while (k > 0 && (((unsigned char)out[k - 1]) & 0xc0) == 0x80)
      k--;
    if (k > 0) {
      unsigned char c = (unsigned char)out[k - 1];
      int need = (c & 0xe0) == 0xc0 ? 2 : (c & 0xf0) == 0xe0 ? 3
                 : (c & 0xf8) == 0xf0 ? 4 : 1;

      if ((size_t)need > n - (k - 1))
        n = k - 1;
    }
  }
  out[n] = '\0';
}

void host_docker_short_id(const char *id, char *out, size_t cap) {
  char clean[HOST_DOCKER_ID_CAP];
  size_t len;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  host_docker_sanitize(id ? id : "", clean, sizeof(clean));
  len = strlen(clean);
  if (len > 12)
    len = 12;
  if (len >= cap)
    len = cap > 0 ? cap - 1 : 0;
  memcpy(out, clean, len);
  out[len] = '\0';
}

void host_docker_format_image(const char *image, char *out, size_t cap) {
  char clean[HOST_DOCKER_IMAGE_CAP];
  const char *src;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  host_docker_sanitize(image ? image : "", clean, sizeof(clean));
  src = clean;
  if (strncmp(clean, "sha256:", 7) == 0) {
    snprintf(out, cap, "%.12s", clean + 7);
    return;
  }
  snprintf(out, cap, "%s", src);
}

static void docker_clip_cells(const char *text, int width, char *out,
                              size_t cap) {
  size_t n = 0;
  size_t used = 0;
  size_t len;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!text || !text[0] || width <= 0)
    return;
  len = strlen(text);
  while (n < len && used < (size_t)width) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, len, n, &cp, &valid);
    int w = host_cp_display_width(cp, valid);

    if (step == 0)
      break;
    if (used + (size_t)w > (size_t)width)
      break;
    if (n + step + 1 > cap)
      break;
    memcpy(out + n, text + n, step);
    used += (size_t)w;
    n += step;
  }
  out[n] = '\0';
}

static void docker_append_padded(char *out, size_t cap, size_t *used,
                                 const char *text, int width) {
  char clipped[512];
  int cw;
  int pad;
  int i;

  if (!out || !used || *used + 1 >= cap)
    return;
  docker_clip_cells(text ? text : "", width, clipped, sizeof(clipped));
  cw = display_width_segment(clipped, strlen(clipped), NULL);
  for (i = 0; clipped[i] && *used + 1 < cap; i++)
    out[(*used)++] = clipped[i];
  pad = width - cw;
  for (i = 0; i < pad && *used + 1 < cap; i++)
    out[(*used)++] = ' ';
  out[*used] = '\0';
}

static int docker_icon_width(void) {
  int w = display_width_segment("\xE2\x8F\xB9", 3, NULL);

  return w > 0 ? w : 1;
}

void host_docker_layout_columns(const HostDocker *d, int avail_cols,
                                int *id_w, int *name_w, int *image_w,
                                int *prefix_w, int *icon_w) {
  int max_id = 2;
  int max_name = 4;
  int iw = docker_icon_width();
  int i;
  int idw;
  int namew;
  int base;
  int imgw;

  if (d) {
    for (i = 0; i < d->n_rows; i++) {
      char clean_id[16];
      int len;
      int nw;

      host_docker_sanitize(d->rows[i].id[0] ? d->rows[i].id : "",
                           clean_id, sizeof(clean_id));
      len = (int)strlen(clean_id);
      if (len > 12)
        len = 12;
      if (len > max_id)
        max_id = len;
      host_docker_sanitize(d->rows[i].name, clean_id, sizeof(clean_id));
      nw = display_width_segment(clean_id, strlen(clean_id), NULL);
      if (nw > 28)
        nw = 28;
      if (nw > max_name)
        max_name = nw;
    }
  }
  if (avail_cols < 1)
    avail_cols = 1;
  idw = max_id;
  if (idw < 2)
    idw = 2;
  if (idw > 12)
    idw = 12;
  namew = max_name;
  if (namew < 4)
    namew = 4;
  if (namew > 28)
    namew = 28;
  while (idw + 2 + namew + 2 + iw > avail_cols && namew > 1)
    namew--;
  while (idw + 2 + namew + 2 + iw > avail_cols && idw > 1)
    idw--;
  base = idw + 2 + namew + 2;
  imgw = avail_cols - base - 2 - iw;
  if (imgw < 1)
    imgw = 1;
  if (imgw > 128)
    imgw = 128;
  if (id_w)
    *id_w = idw;
  if (name_w)
    *name_w = namew;
  if (image_w)
    *image_w = imgw;
  if (prefix_w)
    *prefix_w = base;
  if (icon_w)
    *icon_w = iw;
}

void host_docker_format_row(const HostDockerRow *row, int id_w, int name_w,
                            int image_w, char *out, size_t cap) {
  char id[HOST_DOCKER_ID_CAP];
  char sid[16];
  char name[HOST_DOCKER_NAME_CAP];
  char imgshort[HOST_DOCKER_IMAGE_CAP];
  char clipped[HOST_DOCKER_LINE_CAP];
  size_t used = 0;
  int iconw = docker_icon_width();

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!row)
    return;
  host_docker_sanitize(row->id, id, sizeof(id));
  host_docker_short_id(id, sid, sizeof(sid));
  host_docker_sanitize(row->name, name, sizeof(name));
  docker_append_padded(out, cap, &used, sid, id_w);
  if (used + 3 < cap) {
    memcpy(out + used, "  ", 2);
    used += 2;
    out[used] = '\0';
  }
  docker_append_padded(out, cap, &used, name, name_w);
  if (used + 3 < cap) {
    memcpy(out + used, "  ", 2);
    used += 2;
    out[used] = '\0';
  }
  if (row->stopping) {
    docker_clip_cells("Stopping...", image_w, clipped, sizeof(clipped));
    snprintf(out + used, cap > used ? cap - used : 0, "%s", clipped);
    return;
  }
  host_docker_format_image(row->image, imgshort, sizeof(imgshort));
  docker_clip_cells(imgshort, image_w, clipped, sizeof(clipped));
  snprintf(out + used, cap > used ? cap - used : 0, "%s", clipped);
  used = strlen(out);
  if (used + 3 + (size_t)iconw < cap) {
    memcpy(out + used, "  \xE2\x8F\xB9", 5);
    used += 5;
    out[used] = '\0';
  }
}

/* ---------- async service request helpers ---------- */

static void docker_store_code(char *dst, size_t cap, const char *raw) {
  char tmp[96];

  if (!dst || cap == 0)
    return;
  host_docker_sanitize(raw ? raw : "", tmp, sizeof(tmp));
  snprintf(dst, cap, "%s", tmp);
}

static const char *docker_code_message(const char *code) {
  if (!code || !code[0])
    return "Docker request failed";
  if (strcmp(code, "runtime_unavailable") == 0)
    return "Container runtime unavailable";
  if (strcmp(code, "docker_unavailable") == 0)
    return "Docker unavailable";
  if (strcmp(code, "capability_denied") == 0)
    return "Permission denied";
  if (strcmp(code, "invalid_container") == 0)
    return "Invalid container";
  if (strcmp(code, "invalid_request") == 0)
    return "Invalid Docker request";
  if (strcmp(code, "not_found") == 0)
    return "Container not found";
  if (strcmp(code, "stop_failed") == 0)
    return "Failed to stop container";
  if (strcmp(code, "cancelled") == 0)
    return "Docker request cancelled";
  if (strcmp(code, "timed_out") == 0 || strcmp(code, "timeout") == 0)
    return "Docker request timed out";
  if (strcmp(code, "event_failed") == 0)
    return "Docker service is busy";
  return "Docker request failed";
}

static int docker_role_allows_stop(const Host *h) {
  const char *role = h && h->opt.role ? h->opt.role : "edit";

  if (!role[0])
    role = "edit";
  if (strcmp(role, "read-only") == 0 || strcmp(role, "agent") == 0 ||
      strcmp(role, "container") == 0)
    return 0;
  return 1;
}

static int docker_access_role_denied_reason(const Host *h, const char **out) {
  if (docker_role_allows_stop(h))
    return 0;
  if (out)
    *out = "read_only_role";
  return 1;
}

static int docker_capability_granted(const Host *h) {
  if (!h || !h->svc)
    return 0;
  if (docker_access_role_denied_reason(h, NULL))
    return 0;
  return service_client_docker_granted(h->svc);
}

static const char *docker_capability_denied_reason(const Host *h) {
  const char *reason = NULL;

  if (docker_access_role_denied_reason(h, &reason))
    return reason ? reason : "read_only_role";
  return "missing_action_capability";
}

static int docker_stop_policy_deferred(const Host *h) {
  const char *policy;
  const char *reason;

  if (!h || !h->svc || !service_client_docker_granted(h->svc))
    return 0;
  if (service_client_docker_stop_granted(h->svc))
    return 0;
  policy = service_client_docker_stop_policy(h->svc);
  reason = service_client_docker_stop_reason(h->svc);
  return (policy && strcmp(policy, "deferred") == 0) ||
         (reason && strcmp(reason, "owner_approval_required") == 0);
}

static int docker_stop_granted(const Host *h) {
  if (!docker_capability_granted(h))
    return 0;
  return service_client_docker_stop_granted(h->svc);
}

static const char *docker_stop_denied_reason(const Host *h) {
  const char *reason;

  if (!h || !h->svc || !docker_capability_granted(h))
    return "missing_action_capability";
  reason = service_client_docker_stop_reason(h->svc);
  if (reason && reason[0])
    return reason;
  return docker_stop_policy_deferred(h) ? "stop_deferred" : "stop_unavailable";
}

static const char *docker_stop_denied_message(const Host *h) {
  if (docker_stop_policy_deferred(h))
    return "Container stop is deferred pending owner approval";
  return "Container stop is unavailable for this window";
}

static void docker_log_stop_denied(const Host *h, const char *shortid,
                                   const char *source, int rows) {
  char polbuf[48];
  char rsbuf[80];
  const char *policy = h && h->svc ? service_client_docker_stop_policy(h->svc)
                                   : "";
  const char *reason = docker_stop_denied_reason(h);

  host_docker_sanitize(policy && policy[0] ? policy : "deferred", polbuf,
                       sizeof(polbuf));
  host_docker_sanitize(reason, rsbuf, sizeof(rsbuf));
  printf("info host_docker_stop action=stop ok=0 code=capability_denied "
         "capability=docker-stop policy=%s reason=%s stop_enabled=0 "
         "read_only=1 no_mutation=1 container=%s rows=%d denied=1 "
         "mode=host_policy source=%s\n",
         polbuf, rsbuf, shortid ? shortid : "", rows,
         source && source[0] ? source : "window");
  fflush(stdout);
}

static void docker_log_action(const Host *h, const char *action,
                              const char *result, int ok, int response_ok,
                              const char *code, const char *decision,
                              const char *reason, const char *source,
                              const char *short_id, int no_mutation) {
  char idbuf[32];
  char codebuf[96];
  char reasonbuf[96];
  char decisionbuf[64];

  host_docker_short_id(short_id ? short_id : "", idbuf, sizeof(idbuf));
  host_docker_sanitize(code ? code : "", codebuf, sizeof(codebuf));
  host_docker_sanitize(reason ? reason : "", reasonbuf, sizeof(reasonbuf));
  host_docker_sanitize(decision ? decision : "", decisionbuf,
                       sizeof(decisionbuf));
  printf("info host_docker_action action=%s result=%s ok=%d response_ok=%d "
         "code=%s decision=%s reason=%s source=%s container=%s actor=window "
         "no_mutation=%d\n",
         action ? action : "", result ? result : "", ok ? 1 : 0,
         response_ok ? 1 : 0, codebuf, decisionbuf, reasonbuf,
         source && source[0] ? source : "window", idbuf,
         no_mutation ? 1 : 0);
  fflush(stdout);
  (void)h;
}

static int docker_cancel_inflight(Host *h, const char *rid, const char *source) {
  char esc[128];
  char fields[256];
  char ridbuf[64];
  char codebuf[96];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !rid || !rid[0])
    return 0;
  if (json_escape_string(rid, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"cancel\",\"request_id\":\"%s\"", esc);
  ok = host_send_window_request(h, "docker", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_docker_sanitize(rid, ridbuf, sizeof(ridbuf));
  host_docker_sanitize(code ? code : "", codebuf, sizeof(codebuf));
  printf("info host_docker_cancel id=%s ok=%d response_ok=%d code=%s "
         "source=%s\n",
         ridbuf, ok, response_ok, codebuf,
         source && source[0] ? source : "window");
  fflush(stdout);
  return response_ok;
}

static int docker_request_list(Host *h, const char *source) {
  char err[160];
  char rid[32];
  char esc[256];
  int id = 0;

  if (!h || !h->svc)
    return 0;
  if (!docker_capability_granted(h)) {
    h->docker.list_in_flight = 0;
    h->docker.list_request_id = 0;
    h->docker.list_request_id_str[0] = '\0';
    h->docker.list_state = 3;
    h->docker.list_seen = 1;
    docker_store_code(h->docker.list_code, sizeof(h->docker.list_code),
                      "capability_denied");
    if (h->docker.n_rows == 0)
      h->docker.selection = -1;
    printf("info host_docker_list action=list ok=0 code=capability_denied "
           "rows=%d row_count=%d selection=%d denied=1 reason=%s source=%s\n",
           h->docker.n_rows, h->docker.row_count, h->docker.selection,
           docker_capability_denied_reason(h),
           source && source[0] ? source : "window");
    fflush(stdout);
    host_yell(h, "docker", "Permission denied");
    docker_note_dirty(h);
    return 0;
  }
  if (h->docker.list_in_flight && h->docker.list_request_id_str[0]) {
    char oldrid[32];

    snprintf(oldrid, sizeof(oldrid), "%s", h->docker.list_request_id_str);
    h->docker.list_in_flight = 0;
    h->docker.list_request_id = 0;
    h->docker.list_request_id_str[0] = '\0';
    docker_cancel_inflight(h, oldrid, source);
  }
  h->docker.list_generation++;
  h->docker.list_in_flight = 1;
  h->docker.list_request_id = 0;
  h->docker.list_request_id_str[0] = '\0';
  h->docker.list_state = 1;
  h->docker.list_code[0] = '\0';
  h->docker.list_seen = 0;
  if (h->docker.n_rows > 0 && h->docker.selection >= 0 &&
      h->docker.selection < h->docker.n_rows)
    snprintf(h->docker.selected_id, sizeof(h->docker.selected_id), "%s",
             h->docker.rows[h->docker.selection].id);
  err[0] = '\0';
  if (service_client_docker(h->svc, &id, "list", NULL,
                            HOST_DOCKER_DEFAULT_TIMEOUT_MS, err,
                            sizeof(err)) != 0) {
    h->docker.list_in_flight = 0;
    h->docker.list_state = 3;
    h->docker.list_seen = 1;
    docker_store_code(h->docker.list_code, sizeof(h->docker.list_code),
                      "send_failed");
    printf("info host_docker_request id=- action=list ok=0 code=send_failed "
           "source=%s\n", source && source[0] ? source : "window");
    fflush(stdout);
    host_yell(h, "docker", "Cannot request Docker containers");
    docker_note_dirty(h);
    return 0;
  }
  snprintf(rid, sizeof(rid), "d%d", id);
  h->docker.list_request_id = id;
  snprintf(h->docker.list_request_id_str,
           sizeof(h->docker.list_request_id_str), "%s", rid);
  host_docker_sanitize(err, esc, sizeof(esc));
  printf("info host_docker_request id=%s action=list ok=1 timeout_ms=%d "
         "source=%s\n", rid, HOST_DOCKER_DEFAULT_TIMEOUT_MS,
         source && source[0] ? source : "window");
  fflush(stdout);
  docker_note_dirty(h);
  return 1;
}

static int docker_request_details(Host *h, const char *container_id,
                                  const char *source) {
  char err[160];
  char rid[32];
  int id = 0;

  if (!h || !h->svc || !container_id || !container_id[0])
    return 0;
  if (!docker_capability_granted(h)) {
    h->docker.details_in_flight = 0;
    h->docker.details_request_id = 0;
    h->docker.details_request_id_str[0] = '\0';
    h->docker.details_state = 3;
    h->docker.details_seen = 1;
    h->docker.details_have = 0;
    docker_store_code(h->docker.details_code, sizeof(h->docker.details_code),
                      "capability_denied");
    printf("info host_docker_details action=details ok=0 "
           "code=capability_denied container=%s denied=1 reason=%s "
           "source=%s\n", h->docker.details_short_id,
           docker_capability_denied_reason(h),
           source && source[0] ? source : "window");
    fflush(stdout);
    host_yell(h, "docker", "Permission denied");
    docker_note_dirty(h);
    return 0;
  }
  if (h->docker.details_in_flight && h->docker.details_request_id_str[0]) {
    char oldrid[32];

    snprintf(oldrid, sizeof(oldrid), "%s", h->docker.details_request_id_str);
    h->docker.details_in_flight = 0;
    h->docker.details_request_id = 0;
    h->docker.details_request_id_str[0] = '\0';
    docker_cancel_inflight(h, oldrid, source);
  }
  h->docker.details_generation++;
  h->docker.details_in_flight = 1;
  h->docker.details_request_id = 0;
  h->docker.details_request_id_str[0] = '\0';
  h->docker.details_state = 1;
  h->docker.details_code[0] = '\0';
  h->docker.details_seen = 0;
  err[0] = '\0';
  if (service_client_docker(h->svc, &id, "details", container_id,
                            HOST_DOCKER_DEFAULT_TIMEOUT_MS, err,
                            sizeof(err)) != 0) {
    h->docker.details_in_flight = 0;
    h->docker.details_state = 3;
    h->docker.details_seen = 1;
    docker_store_code(h->docker.details_code,
                      sizeof(h->docker.details_code), "send_failed");
    printf("info host_docker_request id=- action=details ok=0 "
           "code=send_failed source=%s\n",
           source && source[0] ? source : "window");
    fflush(stdout);
    host_yell(h, "docker", "Cannot request container details");
    docker_note_dirty(h);
    return 0;
  }
  snprintf(rid, sizeof(rid), "d%d", id);
  h->docker.details_request_id = id;
  snprintf(h->docker.details_request_id_str,
           sizeof(h->docker.details_request_id_str), "%s", rid);
  printf("info host_docker_request id=%s action=details ok=1 timeout_ms=%d "
         "container=%s source=%s\n", rid, HOST_DOCKER_DEFAULT_TIMEOUT_MS,
         h->docker.details_short_id,
         source && source[0] ? source : "window");
  fflush(stdout);
  docker_note_dirty(h);
  return 1;
}

/* ---------- row/detail helpers ---------- */

static void docker_row_from_container(HostDockerRow *dst,
                                      const ServiceDockerContainer *src) {
  memset(dst, 0, sizeof(*dst));
  if (!src)
    return;
  host_docker_sanitize(src->id ? src->id : "", dst->id, sizeof(dst->id));
  host_docker_sanitize(src->name ? src->name : "", dst->name,
                       sizeof(dst->name));
  host_docker_sanitize(src->image ? src->image : "", dst->image,
                       sizeof(dst->image));
  host_docker_sanitize(src->status ? src->status : "", dst->status,
                       sizeof(dst->status));
  host_docker_sanitize(src->ports ? src->ports : "", dst->ports,
                       sizeof(dst->ports));
  host_docker_sanitize(src->created ? src->created : "", dst->created,
                       sizeof(dst->created));
  host_docker_sanitize(src->command ? src->command : "", dst->command,
                       sizeof(dst->command));
}

static void docker_sync_selection_ui(Host *h) {
  if (!h || !h->svc)
    return;
  if (!h->docker.active)
    return;
  if (host_special_builtin_live(h, HOST_SPECIAL_VIEW_DOCKER))
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DOCKER);
  if (host_special_builtin_live(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS))
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS);
}

static void docker_containers_clamp_scroll(Host *h) {
  int rows;
  int data_rows;
  int max_scroll;

  if (!h)
    return;
  rows = host_pane_content_rows(
      h, h->svc ? service_active_pane(service_client_view(h->svc)) : NULL);
  if (rows < 1)
    rows = h->vis_rows > 1 ? h->vis_rows - 1 : 1;
  data_rows = rows > 1 ? rows - 1 : 1;
  if (h->docker.n_rows > 0) {
    if (h->docker.selection < 0)
      h->docker.selection = 0;
    if (h->docker.selection >= h->docker.n_rows)
      h->docker.selection = h->docker.n_rows - 1;
  }
  else
    h->docker.selection = -1;
  if (h->docker.selection >= 0) {
    if (h->docker.selection < h->docker.scroll)
      h->docker.scroll = h->docker.selection;
    if (h->docker.selection >= h->docker.scroll + data_rows)
      h->docker.scroll = h->docker.selection - data_rows + 1;
  }
  max_scroll = h->docker.n_rows > data_rows
                   ? h->docker.n_rows - data_rows : 0;
  if (max_scroll < 0)
    max_scroll = 0;
  if (h->docker.scroll < 0)
    h->docker.scroll = 0;
  if (h->docker.scroll > max_scroll)
    h->docker.scroll = max_scroll;
}

static int docker_detail_lines(const HostDocker *d,
                               char lines[][HOST_DOCKER_LINE_CAP], int max) {
  static const char *labels[7] = {
    "ID", "Name", "Image", "Status", "Ports", "Created", "Command"
  };
  const char *vals[7];
  char clean_vals[7][HOST_DOCKER_LINE_CAP];
  char shortid[HOST_DOCKER_SHORT_ID_CAP];
  int n = 0;
  int i;

  if (!d || !lines || max < 1)
    return 0;
  host_docker_short_id(d->details_short_id[0] ? d->details_short_id
                                              : d->details_target_id,
                       shortid, sizeof(shortid));
  if (shortid[0])
    snprintf(lines[n], HOST_DOCKER_LINE_CAP, "Docker > %s", shortid);
  else
    snprintf(lines[n], HOST_DOCKER_LINE_CAP, "Docker");
  n++;
  if (d->details_state == 1 && !d->details_have) {
    if (n < max)
      snprintf(lines[n++], HOST_DOCKER_LINE_CAP,
               "Loading container details...");
    return n;
  }
  if (d->details_state == 3 && !d->details_have) {
    if (n < max)
      snprintf(lines[n++], HOST_DOCKER_LINE_CAP, "%s",
               docker_code_message(d->details_code));
    return n;
  }
  if (!d->details_have && !d->detail.id[0]) {
    if (n < max)
      snprintf(lines[n++], HOST_DOCKER_LINE_CAP, "No container selected");
    return n;
  }
  vals[0] = d->detail.id;
  vals[1] = d->detail.name;
  vals[2] = d->detail.image;
  vals[3] = d->detail.status;
  vals[4] = d->detail.ports[0] ? d->detail.ports : "-";
  vals[5] = d->detail.created;
  vals[6] = d->detail.command[0] ? d->detail.command : "-";
  for (i = 0; i < 7; i++) {
    if (n >= max)
      break;
    host_docker_sanitize(vals[i] ? vals[i] : "", clean_vals[i],
                         sizeof(clean_vals[i]));
    snprintf(lines[n], HOST_DOCKER_LINE_CAP, "%-7s  %s", labels[i],
             clean_vals[i]);
    n++;
  }
  return n;
}

static int docker_details_rows(const Host *h) {
  const ServicePane *p = NULL;

  if (h && h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    p = v ? service_active_pane(v) : NULL;
  }
  if (p)
    return host_pane_content_rows(h, p);
  return h && h->vis_rows > 1 ? h->vis_rows - 1 : 1;
}

int host_docker_scrollbar_metrics(const Host *h, int details,
                                  int content_rows, int *total,
                                  int *scroll, int *visible) {
  int n = 0;
  int rows;
  int max_scroll;
  int pos;

  if (!h)
    return 0;
  rows = content_rows > 0 ? content_rows : 1;
  if (details) {
    char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];

    n = docker_detail_lines(&h->docker, lines, HOST_DOCKER_DETAIL_LINES);
    pos = h->docker.details_scroll;
    if (visible)
      *visible = rows;
  }
  else {
    n = h->docker.n_rows;
    pos = h->docker.scroll;
    if (visible)
      *visible = rows > 1 ? rows - 1 : 1;
  }
  if (n < 0)
    n = 0;
  rows = visible ? *visible : rows;
  if (rows < 1)
    rows = 1;
  max_scroll = n > rows ? n - rows : 0;
  if (pos < 0)
    pos = 0;
  if (pos > max_scroll)
    pos = max_scroll;
  if (total)
    *total = n;
  if (scroll)
    *scroll = pos;
  return 1;
}

static void docker_details_clamp_scroll(Host *h) {
  char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];
  int n;
  int rows;
  int max_scroll;

  if (!h)
    return;
  n = docker_detail_lines(&h->docker, lines, HOST_DOCKER_DETAIL_LINES);
  rows = docker_details_rows(h);
  if (rows < 1)
    rows = 1;
  max_scroll = n > rows ? n - rows : 0;
  if (h->docker.details_scroll < 0)
    h->docker.details_scroll = 0;
  if (h->docker.details_scroll > max_scroll)
    h->docker.details_scroll = max_scroll;
  h->docker.details_last_lines = n;
}

static void docker_update_selection(Host *h, int sel, const char *source) {
  if (!h)
    return;
  if (h->docker.n_rows <= 0) {
    h->docker.selection = -1;
    h->docker.selected_id[0] = '\0';
    return;
  }
  if (sel < 0)
    sel = 0;
  if (sel >= h->docker.n_rows)
    sel = h->docker.n_rows - 1;
  h->docker.selection = sel;
  snprintf(h->docker.selected_id, sizeof(h->docker.selected_id), "%s",
           h->docker.rows[sel].id);
  docker_containers_clamp_scroll(h);
  if (h->docker.active)
    host_builtin_scroll_sync_ui(h, h->docker.scroll, source);
  docker_sync_selection_ui(h);
  docker_note_dirty(h);
}

static int docker_selected_row(Host *h, int *out_index,
                               HostDockerRow *out_copy) {
  HostDockerRow *row;
  int idx;

  if (!h)
    return 0;
  docker_containers_clamp_scroll(h);
  idx = h->docker.selection;
  if (idx < 0 || idx >= h->docker.n_rows)
    return 0;
  row = &h->docker.rows[idx];
  if (out_index)
    *out_index = idx;
  if (out_copy)
    *out_copy = *row;
  return 1;
}

/* ---------- public surface predicates / open / refresh ---------- */

int host_docker_containers_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_DOCKER;
}

int host_docker_details_active(const Host *h) {
  return h && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_DOCKER_DETAILS;
}

int host_docker_active(const Host *h) {
  return host_docker_containers_active(h) || host_docker_details_active(h);
}

int host_docker_open(Host *h, const char *source) {
  int existed;
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc)
    return 0;
  if (!docker_capability_granted(h)) {
    printf("info host_docker action=open result=denied ok=0 "
           "code=capability_denied reason=%s source=%s\n",
           docker_capability_denied_reason(h), src);
    fflush(stdout);
    host_yell(h, "docker", "Permission denied");
    return 0;
  }
  existed = host_special_builtin_live(h, HOST_SPECIAL_VIEW_DOCKER);
  if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_DOCKER, src, "open", 0)) {
    printf("info host_docker action=open result=failed ok=0 source=%s\n",
           src);
    fflush(stdout);
    host_yell(h, "docker", "Docker containers are unavailable");
    return 0;
  }
  h->docker.have_view = 1;
  h->docker.active = 1;
  printf("info host_docker action=open result=ok ok=1 reused=%d source=%s\n",
         existed ? 1 : 0, src);
  fflush(stdout);
  (void)docker_request_list(h, src);
  host_docker_log_lines(h, src);
  docker_note_dirty(h);
  return 1;
}

int host_docker_refresh(Host *h, const char *source) {
  const char *src = source && source[0] ? source : "key";
  int ok;

  if (!h || !h->svc || !host_docker_containers_active(h)) {
    printf("info host_docker_action action=refresh result=noop ok=1 "
           "reason=not_containers source=%s\n", src);
    fflush(stdout);
    return 0;
  }
  if (!docker_capability_granted(h)) {
    printf("info host_docker_action action=refresh result=denied ok=0 "
           "reason=capability_denied source=%s\n", src);
    fflush(stdout);
    docker_log_action(h, "refresh", "denied", 0, 0, "capability_denied",
                      "denied", docker_capability_denied_reason(h), src, "",
                      1);
    host_yell(h, "docker", docker_code_message("capability_denied"));
    docker_note_dirty(h);
    return 0;
  }
  ok = docker_request_list(h, src);
  printf("info host_docker_action action=refresh result=%s ok=%d source=%s\n",
         ok ? "requested" : "failed", ok, src);
  fflush(stdout);
  return ok;
}

static int docker_show_details_impl(Host *h, int split, int other,
                                    const char *source) {
  HostDockerRow row;
  char shortid[HOST_DOCKER_SHORT_ID_CAP];
  int replace = 0;
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc)
    return 0;
  if (!docker_capability_granted(h)) {
    printf("info host_docker_action action=details result=denied ok=0 "
           "reason=capability_denied source=%s\n", src);
    fflush(stdout);
    docker_log_action(h, "details", "denied", 0, 0, "capability_denied",
                      "denied", docker_capability_denied_reason(h), src, "",
                      1);
    host_yell(h, "docker", docker_code_message("capability_denied"));
    docker_note_dirty(h);
    return 0;
  }
  if (!host_docker_containers_active(h)) {
    host_yell(h, "docker", "Must be in a Docker buffer");
    printf("info host_docker_action action=details result=noop ok=0 "
           "reason=not_containers source=%s\n", src);
    fflush(stdout);
    return 0;
  }
  if (!docker_selected_row(h, NULL, &row)) {
    host_yell(h, "docker", "No container selected");
    printf("info host_docker_action action=details result=noop ok=0 "
           "reason=no_selection source=%s\n", src);
    fflush(stdout);
    return 0;
  }
  host_docker_short_id(row.id, shortid, sizeof(shortid));
  if (other) {
    int next = host_other_pane_prepare(h, src);

    if (next < 0) {
      printf("info host_docker_action action=details result=failed ok=0 "
             "container=%s reason=focus_failed source=%s\n", shortid, src);
      fflush(stdout);
      return 0;
    }
    if (next == 1) {
      split = 0;
      replace = 1;
    }
  }
  if (replace) {
    if (!host_builtin_open_ui_replace(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS, src,
                                      "open", 1)) {
      printf("info host_docker_action action=details result=failed ok=0 "
             "container=%s source=%s\n", shortid, src);
      fflush(stdout);
      host_yell(h, "docker", "Container details are unavailable");
      return 0;
    }
  }
  else if (!host_builtin_open_ui(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS, src,
                                 "open", split)) {
    printf("info host_docker_action action=details result=failed ok=0 "
           "container=%s source=%s\n", shortid, src);
    fflush(stdout);
    host_yell(h, "docker", "Container details are unavailable");
    return 0;
  }
  if (strcmp(h->docker.details_target_id, row.id) != 0) {
    memset(&h->docker.detail, 0, sizeof(h->docker.detail));
    h->docker.details_have = 0;
    h->docker.details_scroll = 0;
    snprintf(h->docker.details_target_id,
             sizeof(h->docker.details_target_id), "%s", row.id);
    snprintf(h->docker.details_short_id,
             sizeof(h->docker.details_short_id), "%s", shortid);
  }
  h->docker.have_view = 1;
  h->docker.active = 1;
  printf("info host_docker_action action=details result=open ok=1 split=%d "
         "container=%s source=%s\n", split ? 1 : 0, shortid, src);
  fflush(stdout);
  (void)docker_request_details(h, row.id, src);
  docker_note_dirty(h);
  return 1;
}

int host_docker_show_details(Host *h, const char *source) {
  return docker_show_details_impl(h, 0, 0, source);
}

int host_docker_show_details_other(Host *h, const char *source) {
  return docker_show_details_impl(h, 1, 1, source);
}

/* ---------- stop action + native y/n confirm ---------- */

int host_docker_stop(Host *h, const char *source) {
  HostDockerRow row;
  char shortid[HOST_DOCKER_SHORT_ID_CAP];
  char target[320];
  const char *src = source && source[0] ? source : "key";

  if (!h || !h->svc)
    return 0;
  if (!host_docker_containers_active(h)) {
    host_yell(h, "docker", "Must be in a Docker buffer");
    docker_log_action(h, "stop", "noop", 0, 0, "not_containers", "denied",
                      "not_docker_buffer", src, "", 1);
    return 0;
  }
  if (!docker_selected_row(h, NULL, &row)) {
    host_yell(h, "docker", "No container selected");
    docker_log_action(h, "stop", "noop", 0, 0, "no_selection", "denied",
                      "missing_container", src, "", 1);
    return 0;
  }
  host_docker_short_id(row.id, shortid, sizeof(shortid));
  if (!docker_role_allows_stop(h)) {
    host_yell(h, "docker", "Container stop is unavailable for this role");
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", "read_only_role", src, shortid, 1);
    return 0;
  }
  if (!docker_capability_granted(h)) {
    host_yell(h, "docker", "Container stop is unavailable for this window");
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", docker_capability_denied_reason(h), src,
                      shortid, 1);
    return 0;
  }
  if (!docker_stop_granted(h)) {
    host_yell(h, "docker", docker_stop_denied_message(h));
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", docker_stop_denied_reason(h), src, shortid,
                      1);
    docker_log_stop_denied(h, shortid, src, h->docker.n_rows);
    return 0;
  }
  if (h->docker.stop_in_flight) {
    host_yell(h, "docker", "A container stop is already in progress");
    docker_log_action(h, "stop", "noop", 0, 0, "stop_in_progress", "denied",
                      "action_busy", src, shortid, 1);
    return 0;
  }
  memset(&h->docker.action_id, 0, sizeof(h->docker.action_id));
  snprintf(h->docker.action_id, sizeof(h->docker.action_id), "%s", row.id);
  snprintf(h->docker.action_name, sizeof(h->docker.action_name), "%s",
           row.name);
  snprintf(h->docker.action_image, sizeof(h->docker.action_image), "%s",
           row.image);
  snprintf(h->docker.action_status, sizeof(h->docker.action_status), "%s",
           row.status);
  snprintf(h->docker.action_short_id, sizeof(h->docker.action_short_id),
           "%s", shortid);
  h->docker.action_kind = 1;
  h->docker.action_generation = h->docker.list_generation;
  snprintf(target, sizeof(target), "container %s %s", shortid,
           row.name[0] ? row.name : "");
  docker_log_action(h, "stop", "confirm", 1, 1, "", "confirm", "review", src,
                    shortid, 1);
  host_prompt_open(h, "docker-stop", target, "", "", "");
  docker_note_dirty(h);
  return 1;
}

int host_docker_confirm_kind(const char *kind) {
  return kind && strcmp(kind, "docker-stop") == 0;
}

void host_docker_confirm_cancel(Host *h, const char *kind, int choice,
                                const char *source) {
  const char *choicebuf = choice == 0 ? "yes" : (choice == 1 ? "no"
                                                             : "cancel");

  (void)kind;
  if (!h)
    return;
  docker_log_action(h, "stop", "noop", 1, 1, "", "noop", choicebuf,
                    source ? source : "prompt", h->docker.action_short_id, 1);
  h->docker.action_kind = 0;
  h->docker.action_id[0] = '\0';
  h->docker.action_name[0] = '\0';
  h->docker.action_image[0] = '\0';
  h->docker.action_status[0] = '\0';
  h->docker.action_short_id[0] = '\0';
  docker_note_dirty(h);
}

int host_docker_confirm_submit(Host *h, const char *kind, const char *source) {
  char id[HOST_DOCKER_ID_CAP];
  char name[HOST_DOCKER_NAME_CAP];
  char image[HOST_DOCKER_IMAGE_CAP];
  char status[HOST_DOCKER_STATUS_CAP];
  char shortid[HOST_DOCKER_SHORT_ID_CAP];
  char err[160];
  char rid[32];
  int gen;
  int found = -1;
  int i;
  int idnum = 0;
  const char *src = source && source[0] ? source : "prompt";

  if (!h || !h->svc || !host_docker_confirm_kind(kind))
    return 0;
  snprintf(id, sizeof(id), "%s", h->docker.action_id);
  snprintf(name, sizeof(name), "%s", h->docker.action_name);
  snprintf(image, sizeof(image), "%s", h->docker.action_image);
  snprintf(status, sizeof(status), "%s", h->docker.action_status);
  snprintf(shortid, sizeof(shortid), "%s", h->docker.action_short_id);
  gen = h->docker.action_generation;
  host_prompt_clear(h, "submit");
  h->docker.action_kind = 0;
  h->docker.action_id[0] = '\0';
  h->docker.action_name[0] = '\0';
  h->docker.action_image[0] = '\0';
  h->docker.action_status[0] = '\0';
  h->docker.action_short_id[0] = '\0';
  if (!docker_role_allows_stop(h)) {
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", "read_only_role", src, shortid, 1);
    host_yell(h, "docker", "Container stop is unavailable for this role");
    return 0;
  }
  if (!docker_capability_granted(h)) {
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", docker_capability_denied_reason(h), src,
                      shortid, 1);
    host_yell(h, "docker", "Container stop is unavailable for this window");
    return 0;
  }
  if (!docker_stop_granted(h)) {
    docker_log_action(h, "stop", "denied", 0, 0, "capability_denied",
                      "denied", docker_stop_denied_reason(h), src, shortid,
                      1);
    docker_log_stop_denied(h, shortid, src, h->docker.n_rows);
    host_yell(h, "docker", docker_stop_denied_message(h));
    return 0;
  }
  if (!host_docker_containers_active(h)) {
    docker_log_action(h, "stop", "noop", 0, 0, "not_containers", "denied",
                      "not_docker_buffer", src, shortid, 1);
    return 0;
  }
  if (gen != h->docker.list_generation) {
    docker_log_action(h, "stop", "stale", 0, 0, "stale_row", "noop",
                      "list_changed", src, shortid, 1);
    host_yell(h, "docker", "Container list changed; no action taken");
    docker_note_dirty(h);
    return 0;
  }
  for (i = 0; i < h->docker.n_rows; i++) {
    if (strcmp(h->docker.rows[i].id, id) == 0) {
      found = i;
      break;
    }
  }
  if (found < 0) {
    docker_log_action(h, "stop", "stale", 0, 0, "stale_row", "noop",
                      "container_missing", src, shortid, 1);
    host_yell(h, "docker", "Container changed; no action taken");
    docker_note_dirty(h);
    return 0;
  }
  if (strcmp(h->docker.rows[found].name, name) != 0 ||
      strcmp(h->docker.rows[found].image, image) != 0 ||
      strcmp(h->docker.rows[found].status, status) != 0) {
    docker_log_action(h, "stop", "stale", 0, 0, "stale_row", "noop",
                      "container_changed", src, shortid, 1);
    host_yell(h, "docker", "Container changed; no action taken");
    docker_note_dirty(h);
    return 0;
  }
  if (h->docker.stop_in_flight) {
    docker_log_action(h, "stop", "noop", 0, 0, "stop_in_progress", "denied",
                      "action_busy", src, shortid, 1);
    return 0;
  }
  err[0] = '\0';
  if (service_client_docker(h->svc, &idnum, "stop", id,
                            HOST_DOCKER_DEFAULT_TIMEOUT_MS, err,
                            sizeof(err)) != 0) {
    docker_log_action(h, "stop", "failed", 0, 0, "send_failed", "denied",
                      "send_failed", src, shortid, 1);
    host_yell(h, "docker", "Cannot stop container");
    docker_note_dirty(h);
    return 0;
  }
  h->docker.rows[found].stopping = 1;
  h->docker.stop_in_flight = 1;
  h->docker.stop_request_id = idnum;
  snprintf(rid, sizeof(rid), "d%d", idnum);
  snprintf(h->docker.stop_request_id_str,
           sizeof(h->docker.stop_request_id_str), "%s", rid);
  snprintf(h->docker.stop_id, sizeof(h->docker.stop_id), "%s", id);
  snprintf(h->docker.stop_short_id, sizeof(h->docker.stop_short_id), "%s",
           shortid);
  h->docker.stop_generation = h->docker.list_generation;
  printf("info host_docker_request id=%s action=stop ok=1 timeout_ms=%d "
         "container=%s source=%s\n", rid, HOST_DOCKER_DEFAULT_TIMEOUT_MS,
         shortid, src);
  fflush(stdout);
  docker_log_action(h, "stop", "sent", 1, 1, "", "allowed", "submitted", src,
                    shortid, 0);
  host_yell(h, "docker", "Stopping container...");
  docker_note_dirty(h);
  return 1;
}

/* ---------- async poll / apply ---------- */

static void docker_apply_list(Host *h, const ServiceDockerResult *r,
                              const char *source) {
  int i;
  int found = -1;
  int sel = h->docker.selection;
  char keep_id[HOST_DOCKER_ID_CAP];

  if (!h || !r)
    return;
  h->docker.list_in_flight = 0;
  h->docker.list_request_id = 0;
  h->docker.list_request_id_str[0] = '\0';
  h->docker.list_seen = 1;
  keep_id[0] = '\0';
  if (h->docker.selected_id[0])
    snprintf(keep_id, sizeof(keep_id), "%s", h->docker.selected_id);
  else if (sel >= 0 && sel < h->docker.n_rows)
    snprintf(keep_id, sizeof(keep_id), "%s", h->docker.rows[sel].id);
  if (!r->ok) {
    h->docker.list_state = 3;
    docker_store_code(h->docker.list_code, sizeof(h->docker.list_code),
                      r->code[0] ? r->code : "error");
    if (h->docker.n_rows == 0)
      h->docker.selection = -1;
    printf("info host_docker_list action=list ok=0 code=%s rows=%d "
           "row_count=%d selection=%d stale=0 source=%s\n",
           h->docker.list_code, h->docker.n_rows, h->docker.row_count,
           h->docker.selection,
           source && source[0] ? source : "poll");
    fflush(stdout);
    host_yell(h, "docker", docker_code_message(r->code));
    docker_note_dirty(h);
    return;
  }
  if (r->timed_out || strcmp(r->status, "timed_out") == 0) {
    h->docker.list_state = 3;
    docker_store_code(h->docker.list_code, sizeof(h->docker.list_code),
                      "timed_out");
    if (h->docker.n_rows == 0)
      h->docker.selection = -1;
    printf("info host_docker_list action=list ok=0 code=timed_out rows=%d "
           "row_count=%d selection=%d stale=0 timed_out=1 source=%s\n",
           h->docker.n_rows, h->docker.row_count, h->docker.selection,
           source && source[0] ? source : "poll");
    fflush(stdout);
    host_yell(h, "docker", docker_code_message("timed_out"));
    docker_note_dirty(h);
    return;
  }
  if (r->cancelled || strcmp(r->status, "cancelled") == 0) {
    h->docker.list_state = 3;
    docker_store_code(h->docker.list_code, sizeof(h->docker.list_code),
                      "cancelled");
    if (h->docker.n_rows == 0)
      h->docker.selection = -1;
    printf("info host_docker_list action=list ok=0 code=cancelled rows=%d "
           "row_count=%d selection=%d stale=0 cancelled=1 source=%s\n",
           h->docker.n_rows, h->docker.row_count, h->docker.selection,
           source && source[0] ? source : "poll");
    fflush(stdout);
    host_yell(h, "docker", docker_code_message("cancelled"));
    docker_note_dirty(h);
    return;
  }
  h->docker.list_state = 2;
  h->docker.list_code[0] = '\0';
  h->docker.n_rows = 0;
  for (i = 0; i < r->n_containers && h->docker.n_rows < HOST_DOCKER_MAX_ROWS;
       i++) {
    HostDockerRow *dst = &h->docker.rows[h->docker.n_rows];

    docker_row_from_container(dst, &r->containers[i]);
    if (h->docker.stop_in_flight && h->docker.stop_id[0] &&
        strcmp(dst->id, h->docker.stop_id) == 0)
      dst->stopping = 1;
    h->docker.n_rows++;
  }
  h->docker.row_count = r->count > 0 ? r->count : h->docker.n_rows;
  h->docker.list_truncated =
      r->truncated || h->docker.row_count > h->docker.n_rows;
  found = -1;
  if (keep_id[0]) {
    for (i = 0; i < h->docker.n_rows; i++) {
      if (strcmp(h->docker.rows[i].id, keep_id) == 0) {
        found = i;
        break;
      }
    }
  }
  if (found >= 0)
    h->docker.selection = found;
  else if (h->docker.n_rows > 0)
    h->docker.selection = sel < 0 ? 0 : (sel >= h->docker.n_rows
                                              ? h->docker.n_rows - 1
                                              : sel);
  else
    h->docker.selection = -1;
  if (h->docker.selection >= 0)
    snprintf(h->docker.selected_id, sizeof(h->docker.selected_id), "%s",
             h->docker.rows[h->docker.selection].id);
  else
    h->docker.selected_id[0] = '\0';
  docker_containers_clamp_scroll(h);
  {
    char runtimebuf[64];

    host_docker_sanitize(r->runtime, runtimebuf, sizeof(runtimebuf));
    printf("info host_docker_list action=list ok=1 rows=%d row_count=%d "
           "truncated=%d selection=%d scroll=%d runtime=%s source=%s\n",
           h->docker.n_rows, h->docker.row_count, h->docker.list_truncated,
           h->docker.selection, h->docker.scroll,
           runtimebuf[0] ? runtimebuf : "-",
           source && source[0] ? source : "poll");
  }
  fflush(stdout);
  if (h->docker.active) {
    host_builtin_scroll_sync_ui(h, h->docker.scroll, "docker-list");
    docker_sync_selection_ui(h);
  }
  host_docker_log_lines(h, source ? source : "poll");
  docker_note_dirty(h);
}

static void docker_apply_details(Host *h, const ServiceDockerResult *r,
                                 const char *source) {
  if (!h || !r)
    return;
  h->docker.details_in_flight = 0;
  h->docker.details_request_id = 0;
  h->docker.details_request_id_str[0] = '\0';
  h->docker.details_seen = 1;
  if (!r->ok) {
    h->docker.details_state = 3;
    h->docker.details_have = 0;
    docker_store_code(h->docker.details_code,
                      sizeof(h->docker.details_code),
                      r->code[0] ? r->code : "error");
    printf("info host_docker_details action=details ok=0 code=%s "
           "container=%s source=%s\n", h->docker.details_code,
           h->docker.details_short_id,
           source && source[0] ? source : "poll");
    fflush(stdout);
    host_yell(h, "docker", docker_code_message(r->code));
    docker_note_dirty(h);
    return;
  }
  if (r->timed_out || strcmp(r->status, "timed_out") == 0 ||
      r->cancelled || strcmp(r->status, "cancelled") == 0) {
    int is_timeout = r->timed_out || strcmp(r->status, "timed_out") == 0;
    const char *code = is_timeout ? "timed_out" : "cancelled";

    h->docker.details_state = 3;
    h->docker.details_have = 0;
    docker_store_code(h->docker.details_code, sizeof(h->docker.details_code),
                      code);
    printf("info host_docker_details action=details ok=0 code=%s "
           "container=%s timed_out=%d cancelled=%d source=%s\n", code,
           h->docker.details_short_id, is_timeout ? 1 : 0,
           is_timeout ? 0 : 1, source && source[0] ? source : "poll");
    fflush(stdout);
    host_yell(h, "docker", docker_code_message(code));
    docker_note_dirty(h);
    return;
  }
  h->docker.details_state = 2;
  h->docker.details_code[0] = '\0';
  h->docker.details_have = 1;
  if (r->n_containers > 0)
    docker_row_from_container(&h->docker.detail, &r->containers[0]);
  else {
    memset(&h->docker.detail, 0, sizeof(h->docker.detail));
    snprintf(h->docker.detail.id, sizeof(h->docker.detail.id), "%s",
             h->docker.details_target_id);
  }
  docker_details_clamp_scroll(h);
  printf("info host_docker_details action=details ok=1 container=%s "
         "lines=%d scroll=%d source=%s\n", h->docker.details_short_id,
         h->docker.details_last_lines, h->docker.details_scroll,
         source && source[0] ? source : "poll");
  fflush(stdout);
  if (h->docker.active)
    host_builtin_selection_sync_ui(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS);
  host_docker_log_lines(h, source ? source : "poll");
  docker_note_dirty(h);
}

static void docker_apply_stop(Host *h, const ServiceDockerResult *r,
                              const char *source) {
  int i;
  int found = -1;
  char shortid[HOST_DOCKER_SHORT_ID_CAP];

  if (!h || !r)
    return;
  h->docker.stop_in_flight = 0;
  h->docker.stop_request_id = 0;
  h->docker.stop_request_id_str[0] = '\0';
  host_docker_short_id(h->docker.stop_short_id[0] ? h->docker.stop_short_id
                                                  : h->docker.stop_id,
                       shortid, sizeof(shortid));
  for (i = 0; i < h->docker.n_rows; i++) {
    if (strcmp(h->docker.rows[i].id, h->docker.stop_id) == 0) {
      found = i;
      h->docker.rows[i].stopping = 0;
      break;
    }
  }
  if (!r->ok) {
    int stop_deferred = strcmp(r->code, "capability_denied") == 0 &&
                        (strcmp(r->capability, "docker-stop") == 0 ||
                         strcmp(r->policy, "deferred") == 0 ||
                         strcmp(r->reason, "owner_approval_required") == 0);
    const char *code = r->code[0] ? r->code : "stop_failed";
    const char *reason = r->reason[0]
                             ? r->reason
                             : (stop_deferred ? "owner_approval_required"
                                              : "service_error");
    char codebuf[96], capbuf[80], polbuf[48], rsbuf[80];
    const char *msg;

    host_docker_sanitize(code, codebuf, sizeof(codebuf));
    host_docker_sanitize(r->capability, capbuf, sizeof(capbuf));
    host_docker_sanitize(r->policy, polbuf, sizeof(polbuf));
    host_docker_sanitize(reason, rsbuf, sizeof(rsbuf));
    msg = stop_deferred ? "Container stop is deferred pending owner approval"
                        : docker_code_message(code);
    printf("info host_docker_stop action=stop ok=0 code=%s capability=%s "
           "policy=%s reason=%s stop_enabled=%d read_only=%d no_mutation=%d "
           "container=%s rows=%d source=%s\n", codebuf, capbuf, polbuf,
           rsbuf, r->stop_enabled, r->read_only, r->no_mutation, shortid,
           h->docker.n_rows, source && source[0] ? source : "poll");
    fflush(stdout);
    docker_log_action(h, "stop", stop_deferred ? "denied" : "failed", 0, 0,
                      code, "denied", reason, source ? source : "poll",
                      shortid, 1);
    host_yell(h, "docker", msg);
    h->docker.stop_id[0] = '\0';
    h->docker.stop_short_id[0] = '\0';
    docker_note_dirty(h);
    return;
  }
  if (found >= 0) {
    for (i = found; i + 1 < h->docker.n_rows; i++)
      h->docker.rows[i] = h->docker.rows[i + 1];
    memset(&h->docker.rows[h->docker.n_rows - 1], 0,
           sizeof(h->docker.rows[0]));
    h->docker.n_rows--;
    if (h->docker.row_count > 0)
      h->docker.row_count--;
  }
  if (h->docker.n_rows <= 0)
    h->docker.selection = -1;
  else if (h->docker.selection >= h->docker.n_rows)
    h->docker.selection = h->docker.n_rows - 1;
  if (h->docker.selection >= 0)
    snprintf(h->docker.selected_id, sizeof(h->docker.selected_id), "%s",
             h->docker.rows[h->docker.selection].id);
  else
    h->docker.selected_id[0] = '\0';
  h->docker.stop_id[0] = '\0';
  h->docker.stop_short_id[0] = '\0';
  docker_containers_clamp_scroll(h);
  printf("info host_docker_stop action=stop ok=1 container=%s rows=%d "
         "selection=%d source=%s\n", shortid, h->docker.n_rows,
         h->docker.selection,
         source && source[0] ? source : "poll");
  fflush(stdout);
  docker_log_action(h, "stop", "allowed", 1, 1, "", "allowed", "stopped",
                    source ? source : "poll", shortid, 0);
  if (h->docker.active) {
    host_builtin_scroll_sync_ui(h, h->docker.scroll, "docker-stop");
    docker_sync_selection_ui(h);
  }
  host_yell(h, "docker", "Stopped container");
  host_docker_log_lines(h, source ? source : "poll");
  docker_note_dirty(h);
}

void host_docker_poll(Host *h) {
  ServiceDockerResult res;

  if (!h || !h->svc)
    return;
  while (service_client_take_docker(h->svc, &res)) {
    const char *rid = res.request_id ? res.request_id : "";
    int matched = 0;

    if (rid[0] && h->docker.list_in_flight &&
        h->docker.list_request_id_str[0] &&
        strcmp(rid, h->docker.list_request_id_str) == 0) {
      matched = 1;
      docker_apply_list(h, &res, "poll");
    }
    else if (rid[0] && h->docker.details_in_flight &&
             h->docker.details_request_id_str[0] &&
             strcmp(rid, h->docker.details_request_id_str) == 0) {
      matched = 1;
      docker_apply_details(h, &res, "poll");
    }
    else if (rid[0] && h->docker.stop_in_flight &&
             h->docker.stop_request_id_str[0] &&
             strcmp(rid, h->docker.stop_request_id_str) == 0) {
      matched = 1;
      docker_apply_stop(h, &res, "poll");
    }
    if (!matched) {
      char ridbuf[64], actbuf[64], codebuf[128];

      host_docker_sanitize(rid, ridbuf, sizeof(ridbuf));
      host_docker_sanitize(res.action, actbuf, sizeof(actbuf));
      host_docker_sanitize(res.code, codebuf, sizeof(codebuf));
      printf("info host_docker_result id=%s action=%s ok=%d stale=1 "
             "cancelled=%d code=%s\n", ridbuf, actbuf, res.ok,
             res.cancelled, codebuf);
      fflush(stdout);
    }
    service_docker_result_free(&res);
  }
}

int host_docker_pending(const Host *h) {
  if (!h || !h->svc)
    return 0;
  return h->docker.list_in_flight || h->docker.details_in_flight ||
         h->docker.stop_in_flight || service_client_docker_pending(h->svc) > 0;
}

void host_docker_cancel_ui(Host *h, const char *source) {
  if (!h || !h->svc)
    return;
  if (h->docker.list_in_flight && h->docker.list_request_id_str[0]) {
    char oldrid[32];

    snprintf(oldrid, sizeof(oldrid), "%s", h->docker.list_request_id_str);
    h->docker.list_in_flight = 0;
    h->docker.list_request_id = 0;
    h->docker.list_request_id_str[0] = '\0';
    docker_cancel_inflight(h, oldrid, source);
  }
  if (h->docker.details_in_flight && h->docker.details_request_id_str[0]) {
    char oldrid[32];

    snprintf(oldrid, sizeof(oldrid), "%s", h->docker.details_request_id_str);
    h->docker.details_in_flight = 0;
    h->docker.details_request_id = 0;
    h->docker.details_request_id_str[0] = '\0';
    docker_cancel_inflight(h, oldrid, source);
  }
  if (h->docker.stop_in_flight && h->docker.stop_request_id_str[0]) {
    char oldrid[32];

    snprintf(oldrid, sizeof(oldrid), "%s", h->docker.stop_request_id_str);
    h->docker.stop_in_flight = 0;
    h->docker.stop_request_id = 0;
    h->docker.stop_request_id_str[0] = '\0';
    docker_cancel_inflight(h, oldrid, source);
    if (h->docker.stop_id[0]) {
      int i;

      for (i = 0; i < h->docker.n_rows; i++)
        if (strcmp(h->docker.rows[i].id, h->docker.stop_id) == 0)
          h->docker.rows[i].stopping = 0;
    }
  }
  h->docker.active = 0;
  h->docker.action_kind = 0;
  docker_note_dirty(h);
}

void host_docker_sync_ui(Host *h) {
  if (!h)
    return;
  if (h->svc) {
    int has_docker =
        host_special_builtin_live(h, HOST_SPECIAL_VIEW_DOCKER) ||
        host_special_builtin_live(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS);

    if (!has_docker && (h->docker.list_in_flight ||
                        h->docker.details_in_flight ||
                        h->docker.stop_in_flight))
      host_docker_cancel_ui(h, "close");
    if (!has_docker)
      h->docker.active = 0;
    else
      h->docker.active = 1;
  }
}

/* ---------- pane draw ---------- */

static void docker_draw_containers(Host *h, ShmBuffer *b, int x0, int y0,
                                   int x1, int y1, int content_y0,
                                   int content_rows, int focused) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int text_x0 = x0 + 4 * s;
  int avail_cols = h->cell_w > 0.0
                       ? (int)((double)(x1 - text_x0) / h->cell_w) : 0;
  int id_w;
  int name_w;
  int image_w;
  int prefix_w;
  int icon_w;
  int rows;
  char header[HOST_DOCKER_LINE_CAP];
  size_t used = 0;
  int row;

  (void)y0;
  (void)focused;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= text_x0)
    return;
  docker_containers_clamp_scroll(h);
  if (h->docker.n_rows <= 0) {
    const char *msg;

    if (h->docker.list_state == 3)
      msg = docker_code_message(h->docker.list_code);
    else if (h->docker.list_state == 1 && h->docker.list_in_flight)
      msg = "Loading docker containers...";
    else if (h->docker.list_truncated && h->docker.row_count > 0)
      msg = "No containers";
    else
      msg = "No containers";
    draw_text_run(h, b, msg, strlen(msg), (double)text_x0,
                  (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                  x1, content_bottom, pal->text_dim, 0);
    return;
  }
  host_docker_layout_columns(&h->docker, avail_cols, &id_w, &name_w,
                             &image_w, &prefix_w, &icon_w);
  docker_append_padded(header, sizeof(header), &used, "ID", id_w);
  if (used + 3 < sizeof(header)) {
    memcpy(header + used, "  ", 2);
    used += 2;
    header[used] = '\0';
  }
  docker_append_padded(header, sizeof(header), &used, "NAME", name_w);
  if (used + 3 < sizeof(header)) {
    memcpy(header + used, "  ", 2);
    used += 2;
    header[used] = '\0';
  }
  docker_clip_cells("IMAGE", image_w, header + used,
                    sizeof(header) - used);
  {
    int row_y = content_y0;
    int clip_bottom = row_y + h->line_h;

    if (clip_bottom > content_bottom)
      clip_bottom = content_bottom;
    draw_text_run(h, b, header, strlen(header), (double)text_x0,
                  (double)row_y + (double)h->ascent_px, x0, content_y0, x1,
                  content_bottom, pal->text_dim, 0);
    (void)prefix_w;
    (void)icon_w;
  }
  rows = content_rows > 1 ? content_rows - 1 : 0;
  for (row = 0; row < rows; row++) {
    int idx = h->docker.scroll + row;
    int row_y = content_y0 + (row + 1) * h->line_h;
    int clip_bottom = row_y + h->line_h;
    char line[HOST_DOCKER_LINE_CAP];
    HostColor fg = pal->text_primary;
    int selected;

    if (clip_bottom > content_bottom)
      clip_bottom = content_bottom;
    if (clip_bottom <= row_y || idx >= h->docker.n_rows)
      break;
    if (idx < 0)
      continue;
    selected = idx == h->docker.selection;
    if (selected) {
      int sx0 = text_x0 - s;
      int sx1 = x1;

      if (sx0 < x0)
        sx0 = x0;
      buf_fill_color(b, sx0, row_y, sx1, clip_bottom,
                     pal->dir_selected_bg);
      fg = pal->text_emph;
    }
    host_docker_format_row(&h->docker.rows[idx], id_w, name_w, image_w,
                           line, sizeof(line));
    draw_text_run(h, b, line, strlen(line), (double)text_x0,
                  (double)row_y + (double)h->ascent_px, x0, content_y0, x1,
                  content_bottom, fg, 0);
  }
}

static void docker_draw_details(Host *h, ShmBuffer *b, int x0, int y0,
                                int x1, int y1, int content_y0,
                                int content_rows, int focused) {
  const HostPalette *pal = host_palette(h);
  int s = h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int text_x0 = x0 + 4 * s;
  char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];
  int n;
  int row;

  (void)y0;
  (void)focused;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= text_x0)
    return;
  docker_details_clamp_scroll(h);
  n = docker_detail_lines(&h->docker, lines, HOST_DOCKER_DETAIL_LINES);
  for (row = 0; row < content_rows; row++) {
    int idx = h->docker.details_scroll + row;
    int row_y = content_y0 + row * h->line_h;
    int clip_bottom = row_y + h->line_h;

    if (clip_bottom > content_bottom)
      clip_bottom = content_bottom;
    if (clip_bottom <= row_y || idx < 0 || idx >= n)
      break;
    draw_text_run(h, b, lines[idx], strlen(lines[idx]), (double)text_x0,
                  (double)row_y + (double)h->ascent_px, x0, content_y0, x1,
                  content_bottom,
                  idx == 0 ? pal->text_emph : pal->text_primary, 0);
  }
}

void host_docker_draw_pane(Host *h, ShmBuffer *b,
                           const ServiceViewEntry *ae,
                           const ServicePane *p, int x0, int y0, int x1,
                           int y1, int content_y0, int content_rows,
                           int has_tabs, int focused) {
  (void)ae;
  (void)p;
  (void)has_tabs;
  if (!h || !b)
    return;
  if (host_docker_details_active(h))
    docker_draw_details(h, b, x0, y0, x1, y1, content_y0, content_rows,
                        focused);
  else if (host_docker_containers_active(h))
    docker_draw_containers(h, b, x0, y0, x1, y1, content_y0, content_rows,
                           focused);
}

/* ---------- pointer ---------- */

static int docker_pane_geom(Host *h, double lx, double ly, int *out_bx,
                            int *out_by) {
  int s = h && h->scale > 0 ? h->scale : 1;

  if (!h || !h->svc)
    return 0;
  if (out_bx)
    *out_bx = (int)floor(lx * (double)s);
  if (out_by)
    *out_by = (int)floor(ly * (double)s);
  return 1;
}

int host_docker_pointer_click(Host *h, double lx, double ly,
                              const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  const char *src = source && source[0] ? source : "pointer";
  int bx;
  int by;
  int s;
  int x0;
  int x1;
  int text_x0;
  int content_y0;
  int content_rows;
  int row_h;
  int cols;
  int cell_row;
  int cell_col;
  int row_index;

  if (!h || !h->svc || !host_docker_active(h))
    return 0;
  if (!docker_pane_geom(h, lx, ly, &bx, &by))
    return 0;
  v = service_client_view(h->svc);
  p = host_special_pane_at(h, lx, ly, &v);
  if (!v)
    v = service_client_view(h->svc);
  if (!p || !v)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  text_x0 = x0 + 4 * s;
  content_y0 = h->content_top + p->y * h->line_h +
               host_pane_modeline_rows(h, p) * h->line_h;
  content_rows = host_pane_content_rows(h, p);
  if (content_rows < 1)
    content_rows = 1;
  row_h = h->line_h > 0 ? h->line_h : 1;
  if (bx < text_x0 || bx >= x1 || by < content_y0)
    return 0;
  cols = h->cell_w > 0.0 ? (int)((double)(x1 - text_x0) / h->cell_w) : 0;
  cell_row = (by - content_y0) / row_h;
  cell_col = (int)floor(((double)bx - (double)text_x0) / h->cell_w);

  if (host_docker_details_active(h)) {
    if (cell_row == 0 && cell_col >= 0 && cell_col < 7) {
      printf("info host_docker_click kind=back hit=1 row=0 col=%d source=%s\n",
             cell_col, src);
      fflush(stdout);
      return host_docker_open(h, src);
    }
    printf("info host_docker_click kind=details hit=0 row=%d col=%d "
           "source=%s\n", cell_row, cell_col, src);
    fflush(stdout);
    return 0;
  }
  if (cell_row <= 0) {
    printf("info host_docker_click kind=header hit=%d row=%d col=%d "
           "source=%s\n", cell_row == 0 ? 1 : 0, cell_row, cell_col, src);
    fflush(stdout);
    return 0;
  }
  docker_containers_clamp_scroll(h);
  row_index = h->docker.scroll + (cell_row - 1);
  if (row_index < 0 || row_index >= h->docker.n_rows) {
    printf("info host_docker_click kind=row hit=0 row=%d col=%d source=%s\n",
           row_index, cell_col, src);
    fflush(stdout);
    return 0;
  }
  {
    int id_w;
    int name_w;
    int image_w;
    int prefix_w;
    int icon_w;
    char img[HOST_DOCKER_IMAGE_CAP];
    char img_short[HOST_DOCKER_IMAGE_CAP];
    char clipped[HOST_DOCKER_LINE_CAP];
    int stop_col;

    host_docker_layout_columns(&h->docker, cols, &id_w, &name_w, &image_w,
                               &prefix_w, &icon_w);
    host_docker_format_image(h->docker.rows[row_index].image, img,
                             sizeof(img));
    docker_clip_cells(img, image_w, img_short, sizeof(img_short));
    (void)clipped;
    stop_col = prefix_w + display_width_segment(img_short, strlen(img_short),
                                                NULL) + 2;
    if (!h->docker.rows[row_index].stopping &&
        cell_col >= stop_col && cell_col < stop_col + icon_w) {
      docker_update_selection(h, row_index, src);
      printf("info host_docker_click kind=stop hit=1 row=%d col=%d "
             "source=%s\n", row_index, cell_col, src);
      fflush(stdout);
      return host_docker_stop(h, src);
    }
  }
  docker_update_selection(h, row_index, src);
  printf("info host_docker_click kind=row hit=1 row=%d col=%d source=%s\n",
         row_index, cell_col, src);
  fflush(stdout);
  return host_docker_show_details(h, src);
}

/* ---------- keys / scroll ---------- */

int host_docker_pane_edge(Host *h, int bottom, const char *source) {
  int rows;
  int data_rows;
  int top;
  int target;

  if (!h || !host_docker_containers_active(h))
    return 0;
  if (h->docker.n_rows <= 0)
    return 1;
  rows = host_pane_content_rows(
      h, h->svc ? service_active_pane(service_client_view(h->svc)) : NULL);
  if (rows < 1)
    rows = h->vis_rows > 1 ? h->vis_rows - 1 : 1;
  data_rows = rows > 1 ? rows - 1 : 1;
  top = h->docker.scroll;
  if (top < 0)
    top = 0;
  if (top >= h->docker.n_rows)
    top = h->docker.n_rows - 1;
  target = top;
  if (bottom) {
    target = top + data_rows - 1;
    if (target >= h->docker.n_rows)
      target = h->docker.n_rows - 1;
  }
  docker_update_selection(h, target, source && source[0] ? source : "key");
  return 1;
}

int host_docker_scroll_by(Host *h, int delta, const char *source) {
  int before;
  int rows;
  int max_scroll;
  const char *src = source && source[0] ? source : "scroll";

  if (!h || !host_docker_active(h) || delta == 0)
    return 0;
  if (host_docker_details_active(h)) {
    char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];
    int n = docker_detail_lines(&h->docker, lines, HOST_DOCKER_DETAIL_LINES);

    rows = docker_details_rows(h);
    if (rows < 1)
      rows = 1;
    max_scroll = n > rows ? n - rows : 0;
    before = h->docker.details_scroll;
    h->docker.details_scroll += delta;
    if (h->docker.details_scroll < 0)
      h->docker.details_scroll = 0;
    if (h->docker.details_scroll > max_scroll)
      h->docker.details_scroll = max_scroll;
    if (h->svc)
      host_builtin_scroll_sync_ui(h, h->docker.details_scroll, src);
    printf("info host_docker_scroll action=scroll kind=details delta=%d "
           "scroll=%d old_scroll=%d lines=%d rows=%d max_scroll=%d moved=%d "
           "source=%s\n", delta, h->docker.details_scroll, before, n, rows,
           max_scroll, h->docker.details_scroll != before ? 1 : 0, src);
    fflush(stdout);
    if (h->docker.details_scroll != before)
      docker_note_dirty(h);
    return h->docker.details_scroll != before;
  }
  rows = host_pane_content_rows(
      h, h->svc ? service_active_pane(service_client_view(h->svc)) : NULL);
  if (rows < 1)
    rows = h->vis_rows > 1 ? h->vis_rows - 1 : 1;
  max_scroll = h->docker.n_rows > (rows - 1) ? h->docker.n_rows - (rows - 1)
                                             : 0;
  if (rows <= 1)
    max_scroll = h->docker.n_rows > 0 ? h->docker.n_rows - 1 : 0;
  before = h->docker.scroll;
  h->docker.scroll += delta;
  if (h->docker.scroll < 0)
    h->docker.scroll = 0;
  if (h->docker.scroll > max_scroll)
    h->docker.scroll = max_scroll;
  if (h->svc)
    host_builtin_scroll_sync_ui(h, h->docker.scroll, src);
  printf("info host_docker_scroll action=scroll kind=containers delta=%d "
         "scroll=%d old_scroll=%d rows=%d row_count=%d max_scroll=%d "
         "moved=%d source=%s\n", delta, h->docker.scroll, before,
         h->docker.n_rows, h->docker.row_count, max_scroll,
         h->docker.scroll != before ? 1 : 0, src);
  fflush(stdout);
  if (h->docker.scroll != before)
    docker_note_dirty(h);
  return h->docker.scroll != before;
}

static int docker_page_rows(const Host *h) {
  int rows = docker_details_rows(h);

  if (rows < 1)
    rows = 1;
  return rows > 2 ? rows - 1 : 1;
}

static void docker_page_containers(Host *h, int dir, const char *source) {
  int rows;
  int data_rows;
  int sel;
  int before;
  const char *src = source ? source : "key";

  if (dir == 0)
    return;
  before = h->docker.scroll;
  (void)host_docker_scroll_by(h, dir * docker_page_rows(h), src);
  if (h->docker.n_rows <= 0)
    return;
  if (h->docker.scroll == before) {
    sel = dir > 0 ? h->docker.n_rows - 1 : 0;
  }
  else {
    rows = host_pane_content_rows(
        h, h->svc ? service_active_pane(service_client_view(h->svc)) : NULL);
    if (rows < 1)
      rows = h->vis_rows > 1 ? h->vis_rows - 1 : 1;
    data_rows = rows > 1 ? rows - 1 : 1;
    sel = h->docker.selection;
    if (sel < h->docker.scroll)
      sel = h->docker.scroll;
    if (sel >= h->docker.scroll + data_rows)
      sel = h->docker.scroll + data_rows - 1;
    if (sel < 0)
      sel = 0;
    if (sel >= h->docker.n_rows)
      sel = h->docker.n_rows - 1;
  }
  docker_update_selection(h, sel, src);
}

int host_docker_page_key(Host *h, const char *seq, const char *source) {
  int dir;

  if (!h || !host_docker_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  if (host_docker_details_active(h))
    host_docker_scroll_by(h, dir > 0 ? docker_page_rows(h)
                                     : -docker_page_rows(h),
                          source ? source : "key");
  else
    docker_page_containers(h, dir, source ? source : "key");
  return 1;
}

int host_docker_key(Host *h, const char *seq) {
  if (!h || !host_docker_active(h) || h->host_prompt_active || !seq)
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_special_dismiss_active(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (host_docker_containers_active(h)) {
    if (strcmp(seq, "g") == 0) {
      (void)host_docker_refresh(h, "key");
      return 1;
    }
    if (strcmp(seq, "s") == 0) {
      (void)host_docker_stop(h, "key");
      return 1;
    }
    if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0) {
      (void)host_docker_show_details(h, "key");
      return 1;
    }
    if (strcmp(seq, "o") == 0) {
      (void)host_docker_show_details_other(h, "key");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
        strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
      if (h->docker.n_rows > 0)
        docker_update_selection(h, h->docker.selection + 1, "key");
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
        strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
      if (h->docker.n_rows > 0)
        docker_update_selection(h, h->docker.selection - 1, "key");
      return 1;
    }
    if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
      if (h->docker.n_rows > 0)
        docker_update_selection(h, 0, "key");
      return 1;
    }
    if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
      if (h->docker.n_rows > 0)
        docker_update_selection(h, h->docker.n_rows - 1, "key");
      return 1;
    }
  }
  else if (host_docker_details_active(h)) {
    if (strcmp(seq, "g") == 0 || strcmp(seq, "Enter") == 0 ||
        strcmp(seq, "Return") == 0) {
      if (h->docker.details_target_id[0])
        (void)docker_request_details(h, h->docker.details_target_id, "key");
      return 1;
    }
    if (strcmp(seq, "b") == 0 || strcmp(seq, "Backspace") == 0) {
      if (strcmp(seq, "b") == 0) {
        (void)host_docker_open(h, "key");
        return 1;
      }
      host_docker_scroll_by(h, -docker_page_rows(h), "key");
      return 1;
    }
    if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
        strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
      host_docker_scroll_by(h, 1, "key");
      return 1;
    }
    if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
        strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
      host_docker_scroll_by(h, -1, "key");
      return 1;
    }
    if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0 ||
        strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
        strcmp(seq, "C-v") == 0) {
      host_docker_scroll_by(h, docker_page_rows(h), "key");
      return 1;
    }
    if (strcmp(seq, "Page_Up") == 0 || strcmp(seq, "PageUp") == 0 ||
        strcmp(seq, "A-v") == 0) {
      host_docker_scroll_by(h, -docker_page_rows(h), "key");
      return 1;
    }
    if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
      h->docker.details_scroll = 0;
      if (h->svc)
        host_builtin_scroll_sync_ui(h, 0, "key");
      docker_note_dirty(h);
      return 1;
    }
    if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
      host_docker_scroll_by(h, 0x7fffffff, "key");
      return 1;
    }
  }
  host_key_empty(h, seq, "key");
  return 1;
}

/* ---------- status / logs / script hooks ---------- */

void host_docker_status_text(Host *h, char *out, size_t cap, int log_safe) {
  (void)log_safe;
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  if (host_docker_details_active(h)) {
    char shortid[HOST_DOCKER_SHORT_ID_CAP];

    host_docker_short_id(h->docker.details_short_id[0]
                             ? h->docker.details_short_id
                             : h->docker.details_target_id,
                         shortid, sizeof(shortid));
    if (h->docker.details_state == 1 && !h->docker.details_have &&
        h->docker.details_in_flight)
      snprintf(out, cap, "Docker > %s  loading...",
               shortid[0] ? shortid : "?");
    else if (h->docker.details_state == 3 && !h->docker.details_have)
      snprintf(out, cap, "Docker > %s  %s",
               shortid[0] ? shortid : "?",
               docker_code_message(h->docker.details_code));
    else if (h->docker.details_have)
      snprintf(out, cap, "Docker > %s  Docker Details",
               shortid[0] ? shortid : "?");
    else
      snprintf(out, cap, "Docker Details");
    return;
  }
  if (h->docker.list_state == 1 && h->docker.list_in_flight &&
      h->docker.n_rows == 0) {
    snprintf(out, cap, "Docker Containers  loading...");
    return;
  }
  if (h->docker.list_state == 3 && h->docker.n_rows == 0) {
    snprintf(out, cap, "Docker Containers  %s",
             docker_code_message(h->docker.list_code));
    return;
  }
  if (h->docker.n_rows > 0) {
    int sel = h->docker.selection + 1;

    snprintf(out, cap, "Docker Containers  %d containers  [%d/%d]%s%s",
             h->docker.row_count > 0 ? h->docker.row_count
                                     : h->docker.n_rows,
             sel > 0 ? sel : 0, h->docker.n_rows,
             h->docker.list_in_flight ? "  loading..." : "",
             h->docker.list_truncated ? "  truncated" : "");
    return;
  }
  if (h->docker.list_state == 3)
    snprintf(out, cap, "Docker Containers  %s",
             docker_code_message(h->docker.list_code));
  else
    snprintf(out, cap, "Docker Containers");
}

void host_docker_log_status(Host *h, const char *source) {
  const char *kind = "none";
  char statusbuf[256];
  char viewbuf[HOST_BUFFERS_VIEW_CAP * 2];
  char shortid[HOST_DOCKER_SHORT_ID_CAP * 2];

  if (!h)
    return;
  if (host_docker_containers_active(h))
    kind = "containers";
  else if (host_docker_details_active(h))
    kind = "details";
  host_docker_status_text(h, statusbuf, sizeof(statusbuf), 1);
  viewbuf[0] = '\0';
  {
    const ServiceViewEntry *e = NULL;

    if (host_docker_containers_active(h))
      e = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_DOCKER);
    else if (host_docker_details_active(h))
      e = host_special_builtin_entry(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS);
    if (e && e->id)
      log_escape_text(e->id, viewbuf, sizeof(viewbuf));
  }
  host_docker_short_id(h->docker.details_short_id[0]
                           ? h->docker.details_short_id
                           : h->docker.details_target_id,
                       shortid, sizeof(shortid));
  printf("info host_docker_status active=%d kind=%s view=\"%s\" "
         "list_in_flight=%d list_state=%d list_seen=%d list_code=%s rows=%d "
         "row_count=%d truncated=%d selection=%d scroll=%d "
         "details_in_flight=%d details_state=%d details_have=%d "
         "details_scroll=%d details_lines=%d detail_container=%s "
         "stop_in_flight=%d stop_container=%s pending=%d source=%s\n",
         host_docker_active(h) ? 1 : 0, kind, viewbuf,
         h->docker.list_in_flight, h->docker.list_state, h->docker.list_seen,
         h->docker.list_code, h->docker.n_rows, h->docker.row_count,
         h->docker.list_truncated, h->docker.selection, h->docker.scroll,
         h->docker.details_in_flight, h->docker.details_state,
         h->docker.details_have, h->docker.details_scroll,
         h->docker.details_last_lines, shortid, h->docker.stop_in_flight,
         h->docker.stop_short_id, host_docker_pending(h),
         source && source[0] ? source : "window");
  fflush(stdout);
  (void)statusbuf;
}

void host_docker_log_lines(Host *h, const char *source) {
  int i;
  int n;
  int start = 0;
  char line[HOST_DOCKER_LINE_CAP];
  char esc[HOST_DOCKER_LINE_CAP * 2];

  if (!h)
    return;
  if (host_docker_details_active(h)) {
    char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];

    n = docker_detail_lines(&h->docker, lines, HOST_DOCKER_DETAIL_LINES);
    start = h->docker.details_scroll;
    for (i = 0; i < HOST_DOCKER_LOG_ROWS && start + i < n; i++) {
      log_escape_text(lines[start + i], esc, sizeof(esc));
      printf("info host_docker_line kind=details index=%d text=\"%s\" "
             "source=%s\n", start + i, esc,
             source && source[0] ? source : "window");
    }
    fflush(stdout);
    return;
  }
  if (!host_docker_containers_active(h))
    return;
  if (h->docker.n_rows > 0) {
    int id_w;
    int name_w;
    int image_w;
    size_t used = 0;

    host_docker_layout_columns(&h->docker, 80, &id_w, &name_w, &image_w,
                               NULL, NULL);
    docker_append_padded(line, sizeof(line), &used, "ID", id_w);
    memcpy(line + used, "  ", 2);
    used += 2;
    docker_append_padded(line, sizeof(line), &used, "NAME", name_w);
    memcpy(line + used, "  ", 2);
    used += 2;
    snprintf(line + used, sizeof(line) - used, "IMAGE");
    log_escape_text(line, esc, sizeof(esc));
    printf("info host_docker_line kind=containers index=0 text=\"%s\" "
           "source=%s\n", esc, source && source[0] ? source : "window");
    start = h->docker.scroll;
    for (i = 0; i < HOST_DOCKER_LOG_ROWS && start + i < h->docker.n_rows;
         i++) {
      host_docker_format_row(&h->docker.rows[start + i], id_w, name_w,
                             image_w, line, sizeof(line));
      log_escape_text(line, esc, sizeof(esc));
      printf("info host_docker_line kind=containers index=%d text=\"%s\" "
             "source=%s\n", start + i + 1, esc,
             source && source[0] ? source : "window");
    }
    fflush(stdout);
    return;
  }
  if (h->docker.list_state == 3) {
    snprintf(line, sizeof(line), "%s",
             docker_code_message(h->docker.list_code));
    log_escape_text(line, esc, sizeof(esc));
    printf("info host_docker_line kind=containers index=0 text=\"%s\" "
           "source=%s\n", esc, source && source[0] ? source : "window");
  }
  else if (h->docker.list_state == 1) {
    printf("info host_docker_line kind=containers index=0 "
           "text=\"Loading docker containers...\" source=%s\n",
           source && source[0] ? source : "window");
  }
  else if (h->docker.list_state == 2) {
    printf("info host_docker_line kind=containers index=0 "
           "text=\"No containers\" source=%s\n",
           source && source[0] ? source : "window");
  }
  else {
    printf("info host_docker_line kind=containers index=0 "
           "text=\"No containers\" source=%s\n",
           source && source[0] ? source : "window");
  }
  fflush(stdout);
}

int host_docker_script(Host *h, char *rest) {
  char *c = rest;
  char action[40];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_docker_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0) {
    if (h->svc) {
      if (host_docker_containers_active(h))
        host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DOCKER, "script",
                              "close");
      else if (host_docker_details_active(h))
        host_builtin_close_ui(h, HOST_SPECIAL_VIEW_DOCKER_DETAILS, "script",
                              "close");
      host_docker_sync_ui(h);
    }
    else {
      host_docker_cancel_ui(h, "script");
    }
  }
  else if (strcmp(action, "bury") == 0) {
    HostCmdResult br = host_service_bury_action(h, "script");

    if (br == HOST_CMD_FAILED || br == HOST_CMD_CONTEXT)
      return -1;
  }
  else if (strcmp(action, "refresh") == 0 || strcmp(action, "reload") == 0) {
    if (!host_docker_active(h)) {
      if (!host_docker_open(h, "script"))
        return -1;
    }
    else if (host_docker_details_active(h)) {
      if (h->docker.details_target_id[0])
        (void)docker_request_details(h, h->docker.details_target_id,
                                     "script");
    }
    else
      (void)host_docker_refresh(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    host_docker_log_status(h, "script");
    host_docker_log_lines(h, "script");
  }
  else if (strcmp(action, "lines") == 0) {
    host_docker_log_lines(h, "script");
  }
  else if (strcmp(action, "details") == 0 || strcmp(action, "enter") == 0) {
    if (!host_docker_containers_active(h)) {
      if (!host_docker_open(h, "script"))
        return -1;
    }
    if (!host_docker_show_details(h, "script"))
      return -1;
  }
  else if (strcmp(action, "details-other") == 0 ||
           strcmp(action, "other") == 0) {
    if (!host_docker_containers_active(h)) {
      if (!host_docker_open(h, "script"))
        return -1;
    }
    if (!host_docker_show_details_other(h, "script"))
      return -1;
  }
  else if (strcmp(action, "back") == 0) {
    if (!host_docker_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "stop") == 0) {
    if (!host_docker_containers_active(h)) {
      if (!host_docker_open(h, "script"))
        return -1;
    }
    if (!host_docker_stop(h, "script"))
      return -1;
  }
  else if (strcmp(action, "stop-confirm") == 0 ||
           strcmp(action, "confirm") == 0) {
    if (!host_prompt_active(h) ||
        !host_docker_confirm_kind(h->host_prompt_kind))
      return -1;
    if (!host_docker_confirm_submit(h, h->host_prompt_kind, "script"))
      return -1;
  }
  else if (strcmp(action, "select") == 0 || strcmp(action, "row") == 0) {
    char *arg = c;
    char word[32];
    int idx;

    if (!host_docker_containers_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (!split_script_word(&arg, word, sizeof(word)))
      return -1;
    idx = atoi(word);
    docker_update_selection(h, idx, "script");
    printf("info host_docker_script action=select row=%d selection=%d "
           "source=script\n", idx, h->docker.selection);
    fflush(stdout);
  }
  else if (strcmp(action, "scroll") == 0 || strcmp(action, "down") == 0 ||
           strcmp(action, "up") == 0) {
    int delta = 1;

    if (strcmp(action, "up") == 0)
      delta = -1;
    else if (strcmp(action, "scroll") == 0) {
      char *arg = c;
      char word[32];

      if (split_script_word(&arg, word, sizeof(word)))
        delta = atoi(word);
    }
    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    host_docker_scroll_by(h, delta, "script");
  }
  else if (strcmp(action, "next") == 0) {
    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (host_docker_containers_active(h) && h->docker.n_rows > 0)
      docker_update_selection(h, h->docker.selection + 1, "script");
    else
      host_docker_scroll_by(h, 1, "script");
  }
  else if (strcmp(action, "prev") == 0 ||
           strcmp(action, "previous") == 0) {
    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (host_docker_containers_active(h) && h->docker.n_rows > 0)
      docker_update_selection(h, h->docker.selection - 1, "script");
    else
      host_docker_scroll_by(h, -1, "script");
  }
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int dir = strcmp(action, "page-down") == 0 ? 1 : -1;

    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (host_docker_containers_active(h))
      docker_page_containers(h, dir, "script");
    else
      host_docker_scroll_by(h, dir * docker_page_rows(h), "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (host_docker_containers_active(h))
      docker_update_selection(h, 0, "script");
    else {
      h->docker.details_scroll = 0;
      docker_note_dirty(h);
    }
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (!host_docker_active(h) && !host_docker_open(h, "script"))
      return -1;
    if (host_docker_containers_active(h))
      docker_update_selection(h, h->docker.n_rows - 1, "script");
    else
      host_docker_scroll_by(h, 0x7fffffff, "script");
  }
  else if (strcmp(action, "wait") == 0) {
    char *arg = c;
    char word[32];
    int ms = 2000;
    int waited = 0;

    if (split_script_word(&arg, word, sizeof(word)))
      ms = atoi(word);
    if (ms < 0)
      ms = 0;
    if (ms > 10000)
      ms = 10000;
    while (host_docker_pending(h) && waited < ms) {
      (void)host_pump_service(h, 20, 0);
      waited += 20;
    }
    host_docker_poll(h);
  }
  else
    return -1;
  docker_note_dirty(h);
  return 0;
}

static uint64_t docker_scene_hash_u64(uint64_t h, long long v) {
  const unsigned char *p = (const unsigned char *)&v;
  size_t i;

  for (i = 0; i < sizeof(v); i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t docker_scene_hash_str(uint64_t h, const char *s) {
  const unsigned char *p = (const unsigned char *)(s ? s : "");
  size_t len = s ? strlen(s) : 0;

  h = docker_scene_hash_u64(h, (long long)len);
  for (; *p; p++) {
    h ^= (uint64_t)*p;
    h *= 1099511628211ULL;
  }
  return h;
}

uint64_t host_docker_scene_row_hash(const Host *h, int grid_row, int row_h) {
  const ServiceView *v;
  const HostDocker *d;
  int i;
  int s;
  int py;
  uint64_t ph = 1469598103934665603ULL;
  int any = 0;

  if (!h || !h->svc || row_h < 1 || !host_docker_active(h))
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  d = &h->docker;
  s = h->scale > 0 ? h->scale : 1;
  py = grid_row * row_h;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    const ServiceViewEntry *e = p->view
        ? service_view_find_entry(v, p->view) : NULL;
    const char *surf = NULL;
    int kind;
    int x0;
    int x1;
    int y0;
    int y1;
    int content_y0;
    int content_rows;
    int content_bottom;
    int local;
    int text_x0;

    if (!e || !e->has_builtin)
      continue;
    surf = e->builtin_surface ? e->builtin_surface
                              : (e->surface ? e->surface : "");
    if (strcmp(surf, "docker") == 0)
      kind = 1;
    else if (strcmp(surf, "docker-details") == 0)
      kind = 2;
    else
      continue;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (x1 <= x0 || y1 <= y0)
      continue;
    content_rows = host_pane_content_rows(h, p);
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
    content_bottom = content_y0 + content_rows * h->line_h;
    if (content_bottom > h->status_top)
      content_bottom = h->status_top;
    if (content_bottom > y1)
      content_bottom = y1;
    if (py < content_y0 || py >= content_bottom)
      continue;
    local = (py - content_y0) / row_h;
    text_x0 = x0 + 4 * s;
    any = 1;
    ph = docker_scene_hash_u64(ph, kind);
    ph = docker_scene_hash_str(ph, p->id ? p->id : "");
    ph = docker_scene_hash_u64(ph, local);
    ph = docker_scene_hash_u64(ph, content_rows);
    if (kind == 1) {
      int avail_cols = h->cell_w > 0.0
          ? (int)((double)(x1 - text_x0) / h->cell_w) : 0;
      int id_w, name_w, image_w;

      host_docker_layout_columns(d, avail_cols, &id_w, &name_w, &image_w,
                                 NULL, NULL);
      ph = docker_scene_hash_u64(ph, d->list_state);
      ph = docker_scene_hash_u64(ph, d->list_in_flight);
      ph = docker_scene_hash_u64(ph, d->n_rows);
      ph = docker_scene_hash_u64(ph, d->scroll);
      ph = docker_scene_hash_u64(ph, d->selection);
      ph = docker_scene_hash_str(ph, d->list_code);
      if (d->n_rows <= 0) {
        const char *msg;

        if (d->list_state == 3)
          msg = docker_code_message(d->list_code);
        else if (d->list_state == 1 && d->list_in_flight)
          msg = "Loading docker containers...";
        else
          msg = "No containers";
        if (local == 0)
          ph = docker_scene_hash_str(ph, msg);
        continue;
      }
      if (local == 0) {
        char header[HOST_DOCKER_LINE_CAP];
        size_t used = 0;

        docker_append_padded(header, sizeof(header), &used, "ID", id_w);
        memcpy(header + used, "  ", 2);
        used += 2;
        header[used] = '\0';
        docker_append_padded(header, sizeof(header), &used, "NAME", name_w);
        if (used + 3 < sizeof(header)) {
          memcpy(header + used, "  ", 2);
          used += 2;
          header[used] = '\0';
        }
        docker_clip_cells("IMAGE", image_w, header + used,
                          sizeof(header) - used);
        ph = docker_scene_hash_str(ph, header);
      } else {
        int idx = d->scroll + local - 1;

        ph = docker_scene_hash_u64(ph, idx);
        if (idx >= 0 && idx < d->n_rows) {
          char row[HOST_DOCKER_LINE_CAP];

          host_docker_format_row(&d->rows[idx], id_w, name_w, image_w,
                                 row, sizeof(row));
          ph = docker_scene_hash_str(ph, row);
          ph = docker_scene_hash_u64(ph, idx == d->selection);
        }
      }
    } else {
      char lines[HOST_DOCKER_DETAIL_LINES][HOST_DOCKER_LINE_CAP];
      int n = docker_detail_lines(d, lines, HOST_DOCKER_DETAIL_LINES);
      int idx = d->details_scroll + local;

      ph = docker_scene_hash_u64(ph, d->details_state);
      ph = docker_scene_hash_u64(ph, d->details_have);
      ph = docker_scene_hash_u64(ph, d->details_scroll);
      ph = docker_scene_hash_str(ph, d->details_code);
      ph = docker_scene_hash_u64(ph, idx);
      ph = docker_scene_hash_u64(ph, n);
      if (idx >= 0 && idx < n) {
        ph = docker_scene_hash_str(ph, lines[idx]);
        ph = docker_scene_hash_u64(ph, idx == 0);
      }
    }
  }
  if (!any)
    return 0;
  return ph ? ph : 1;
}

void host_docker_modeline_label(const Host *h, const ServiceViewEntry *e,
                                char *out, size_t cap) {
  char shortid[HOST_DOCKER_SHORT_ID_CAP];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h || !e)
    return;
  if (e->has_builtin && e->builtin_surface &&
      strcmp(e->builtin_surface, "docker-details") == 0) {
    host_docker_short_id(h->docker.details_short_id[0]
                             ? h->docker.details_short_id
                             : h->docker.details_target_id,
                         shortid, sizeof(shortid));
    if (shortid[0])
      snprintf(out, cap, "Docker > %s", shortid);
    else
      snprintf(out, cap, "%s", "Docker Details");
    return;
  }
  snprintf(out, cap, "%s",
           e->title && e->title[0] ? e->title : "Docker Containers");
}
