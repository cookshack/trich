/* Native Apt browser host helpers. All execution lives in the Go service
 * `apt` op; this file only maps Bred apt keys/commands to window requests and
 * extracts the selected package/path from the focused output view. */
#include "host_internal.h"
#include "host_apt.h"

static const char *host_apt_surface_of(const ServiceViewEntry *e) {
  const char *s;

  if (!e)
    return NULL;
  s = e->surface && e->surface[0] ? e->surface : e->output_kind;
  if (!s)
    return NULL;
  if (strcmp(s, "apt-search") == 0 || strcmp(s, "apt-info") == 0 ||
      strcmp(s, "apt-contents") == 0 || strcmp(s, "apt-install") == 0 ||
      strcmp(s, "apt-remove") == 0)
    return s;
  return NULL;
}

const char *host_apt_surface(const ServiceViewEntry *e) {
  return host_apt_surface_of(e);
}

int host_apt_is_search_surface(const ServiceViewEntry *e) {
  const char *s = host_apt_surface_of(e);
  return s && strcmp(s, "apt-search") == 0;
}

int host_apt_is_contents_surface(const ServiceViewEntry *e) {
  const char *s = host_apt_surface_of(e);
  return s && strcmp(s, "apt-contents") == 0;
}

/* Package prefix length for Bred's `^([^ ]+) - .*$` Apt Search Result decor. */
int host_apt_package_prefix_len(const char *line) {
  size_t i = 0;

  if (!line)
    return 0;
  while (line[i] && line[i] != ' ' && line[i] != '\t')
    i++;
  if (i == 0)
    return 0;
  if (line[i] == ' ' && line[i + 1] == '-' && line[i + 2] == ' ')
    return (int)i;
  return 0;
}

int host_apt_extract_package(const char *line, char *out, size_t cap) {
  const char *p;
  const char *end;
  size_t n;
  size_t i;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!line)
    return 0;
  p = line;
  while (*p == ' ' || *p == '\t')
    p++;
  end = p;
  while (*end && *end != ' ' && *end != '\t' && *end != '\r' && *end != '\n')
    end++;
  n = (size_t)(end - p);
  if (n == 0 || n >= cap || n > 128)
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char c = (unsigned char)p[i];
    int alnum = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
                (c >= '0' && c <= '9');

    if (i == 0) {
      if (!alnum)
        return 0;
      continue;
    }
    if (!alnum && c != '+' && c != '.' && c != '_' && c != ':' && c != '-')
      return 0;
  }
  if (n >= 2 && memchr(p, '.', n) && n >= 2) {
    for (i = 0; i + 1 < n; i++) {
      if (p[i] == '.' && p[i + 1] == '.')
        return 0;
    }
  }
  memcpy(out, p, n);
  out[n] = '\0';
  return 1;
}

int host_apt_extract_path(const char *line, char *out, size_t cap) {
  const char *p;
  const char *end;
  size_t n;
  size_t i;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!line)
    return 0;
  p = line;
  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n')
    p++;
  end = p + strlen(p);
  while (end > p &&
         (end[-1] == ' ' || end[-1] == '\t' || end[-1] == '\r' ||
          end[-1] == '\n'))
    end--;
  n = (size_t)(end - p);
  if (n == 0 || n >= cap)
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char c = (unsigned char)p[i];

    if (c < 0x20 || c == 0x7f)
      return 0;
  }
  memcpy(out, p, n);
  out[n] = '\0';
  return 1;
}

static const char *host_apt_current_line(const ServiceViewEntry *e) {
  int line = 0;

  if (!e)
    return NULL;
  if (e->point_line >= 0)
    line = e->point_line;
  return service_entry_line_at(e, line);
}

static int host_apt_term_valid(const char *s) {
  size_t n;
  size_t i;

  if (!s || !s[0])
    return 0;
  n = strlen(s);
  if (n > 128 || s[0] == '-')
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char c = (unsigned char)s[i];

    if (c < 0x20 || c == 0x7f)
      return 0;
  }
  return 1;
}

static void host_apt_log_action(const char *action, int ok, int response_ok,
                                const char *code, const char *view,
                                const char *surface, int other,
                                const char *reason, const char *source) {
  char codebuf[96];
  char viewbuf[128];
  char surfbuf[48];
  char reasonbuf[96];
  char srcbuf[64];

  log_escape_text_limit(code ? code : "", codebuf, sizeof(codebuf), 80);
  log_escape_text_limit(view ? view : "", viewbuf, sizeof(viewbuf), 120);
  log_escape_text_limit(surface ? surface : "", surfbuf, sizeof(surfbuf), 32);
  log_escape_text_limit(reason ? reason : "", reasonbuf, sizeof(reasonbuf), 80);
  log_escape_text_limit(source ? source : "", srcbuf, sizeof(srcbuf), 48);
  printf("info host_apt action=%s ok=%d response_ok=%d code=%s view=%s "
         "surface=%s other=%d reason=%s source=%s no_mutation=%d\n",
         action ? action : "", ok, response_ok, codebuf,
         viewbuf[0] ? viewbuf : "-", surfbuf[0] ? surfbuf : "-", other,
         reasonbuf[0] ? reasonbuf : "-", srcbuf[0] ? srcbuf : "-",
         ok ? 0 : 1);
  fflush(stdout);
}

static int host_apt_request_action(struct Host *h, const char *action,
                                   const char *subject, int other,
                                   const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  char fields[2048];
  char esc_action[48];
  char esc_subject[1024];
  int ok;
  int response_ok = 0;
  const char *code = NULL;
  const char *view = "";
  const char *surface = "";
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc || !action || !action[0] || !subject || !subject[0])
    return 0;
  if (!service_client_apt_granted(h->svc)) {
    host_apt_log_action(action, 0, 0, "capability_denied", "-", "-", other,
                        "host_window_required", src);
    host_yell_service_error(h, src, "apt", "capability_denied",
                            "Permission denied");
    return 0;
  }
  if (json_escape_string(action, esc_action, sizeof(esc_action)) != 0 ||
      json_escape_string(subject, esc_subject, sizeof(esc_subject)) != 0)
    return 0;
  if (strcmp(action, "search") == 0) {
    if (snprintf(fields, sizeof(fields), "\"action\":\"%s\",\"term\":\"%s\"",
                 esc_action, esc_subject) >= (int)sizeof(fields))
      return 0;
  }
  else {
    int n = snprintf(fields, sizeof(fields),
                     "\"action\":\"%s\",\"package\":\"%s\"",
                     esc_action, esc_subject);
    int next = 0;

    if (n < 0 || (size_t)n >= sizeof(fields))
      return 0;
    if (other) {
      next = host_other_pane_prepare(h, src);
      if (next < 0) {
        host_apt_log_action(action, 0, 0, "focus_failed", "-", "-", other,
                            "focus_failed", src);
        return 0;
      }
      if (next == 0) {
        if ((size_t)n + 48 >= sizeof(fields))
          return 0;
        snprintf(fields + n, sizeof(fields) - (size_t)n,
                 ",\"open_in\":\"split\",\"orientation\":\"vertical\"");
      }
    }
  }
  ok = host_send_window_request(h, "apt", fields);
  if (ok) {
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  else {
    response_ok = 0;
    code = "send_failed";
  }
  v = service_client_view(h->svc);
  ae = v ? service_active_entry(v) : NULL;
  if (ae) {
    if (ae->id)
      view = ae->id;
    if (ae->surface)
      surface = ae->surface;
  }
  host_apt_log_action(action, response_ok ? 1 : 0, response_ok,
                      code && code[0] ? code : "",
                      view, surface, other,
                      response_ok ? "" : (code && code[0] ? code : "failed"),
                      src);
  h->redraw_needed = 1;
  return response_ok;
}

int host_apt_search_prompt(struct Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active)
    host_prompt_suspend_for_switch(h, "switch");
  host_prompt_open(h, "apt-search", "", "", "", "");
  printf("info apt_open action=prompt source=%s\n",
         source && source[0] ? source : "command");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_apt_search_submit(struct Host *h, const char *source) {
  char term[HOST_APT_SUBJECT_CAP + 1];
  const char *p;
  const char *end;
  size_t n;
  int ok;

  if (!h || !h->svc || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "apt-search") != 0)
    return 0;
  p = h->host_prompt_text[0] ? h->host_prompt_text
                             : h->host_prompt_placeholder;
  if (!p[0])
    p = h->host_prompt_text;
  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n')
    p++;
  end = p + strlen(p);
  while (end > p &&
         (end[-1] == ' ' || end[-1] == '\t' || end[-1] == '\r' ||
          end[-1] == '\n'))
    end--;
  n = (size_t)(end - p);
  if (n == 0) {
    host_prompt_error_log(h, "empty_search_term");
    host_apt_log_action("search", 0, 0, "invalid_request", "-", "-", 0,
                        "empty_search_term", source ? source : "prompt");
    host_yell(h, "apt", "Empty search term");
    h->redraw_needed = 1;
    return 0;
  }
  if (n > HOST_APT_SUBJECT_CAP)
    n = HOST_APT_SUBJECT_CAP;
  memcpy(term, p, n);
  term[n] = '\0';
  if (!host_apt_term_valid(term)) {
    host_prompt_error_log(h, "invalid_search_term");
    host_apt_log_action("search", 0, 0, "invalid_request", "-", "-", 0,
                        "invalid_search_term", source ? source : "prompt");
    host_yell(h, "apt", "Invalid search term");
    h->redraw_needed = 1;
    return 0;
  }
  host_prompt_history_add(h, term);
  host_prompt_clear(h, "submit");
  ok = host_apt_request_action(h, "search", term, 0,
                               source ? source : "prompt");
  printf("info host_prompt_result kind=apt-search action=submit ok=%d "
         "response_ok=%d no_mutation=%d source=%s\n",
         ok, ok, ok ? 0 : 1, source ? source : "prompt");
  fflush(stdout);
  return ok;
}

int host_apt_move(struct Host *h, int delta, const char *source) {
  const ServiceViewEntry *e;
  char surface[48];

  if (!h || !h->svc)
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_apt_surface(e))
    return 0;
  snprintf(surface, sizeof(surface), "%s", host_apt_surface(e));
  (void)host_send_service_key(h, delta >= 0 ? "C-n" : "C-p");
  printf("info host_apt action=%s ok=1 surface=%s source=%s\n",
         delta >= 0 ? "next-line" : "previous-line", surface,
         source ? source : "");
  fflush(stdout);
  return 1;
}

static int host_apt_request_package(struct Host *h, const char *action,
                                    int other, const char *source) {
  const ServiceViewEntry *e;
  const char *line;
  char pkg[HOST_APT_SUBJECT_CAP + 1];
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc)
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_apt_is_search_surface(e)) {
    host_apt_log_action(action, 0, 0, "context_mismatch", "-", "-", other,
                        "not_apt_search", src);
    return 0;
  }
  if (e->output_restored) {
    host_apt_log_action(action, 0, 0, "context_mismatch", e->id ? e->id : "-",
                        "apt-search", other, "restored", src);
    return 0;
  }
  line = host_apt_current_line(e);
  if (!line || !host_apt_extract_package(line, pkg, sizeof(pkg))) {
    host_apt_log_action(action, 0, 0, "no_selection", e->id ? e->id : "-",
                        "apt-search", other, "no_package", src);
    return 0;
  }
  return host_apt_request_action(h, action, pkg, other, src);
}

int host_apt_action(struct Host *h, const char *action, int other,
                    const char *source) {
  if (!action || !action[0])
    return 0;
  if (strcmp(action, "search") == 0)
    return host_apt_search_prompt(h, source);
  return host_apt_request_package(h, action, other, source);
}

static int host_apt_open_path(struct Host *h, const char *path, int other,
                              const char *source) {
  char fields[6144];
  char esc[4096];
  int ok;
  int response_ok = 0;
  const char *code = NULL;
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc || !path || !path[0])
    return 0;
  if (json_escape_string(path, esc, sizeof(esc)) != 0)
    return 0;
  if (other) {
    int next = host_other_pane_prepare(h, src);

    if (next < 0) {
      host_apt_log_action("open", 0, 0, "focus_failed", "-", "-", other,
                          "focus_failed", src);
      return 0;
    }
    if (next == 1)
      snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
               esc);
    else
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"open_in\":\"split\",\"orientation\":\"vertical\"",
               esc);
  }
  else
    snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true", esc);
  ok = host_send_window_request(h, "open-file", fields);
  if (ok) {
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  else {
    response_ok = 0;
    code = "send_failed";
  }
  v = service_client_view(h->svc);
  ae = v ? service_active_entry(v) : NULL;
  host_apt_log_action("open", response_ok ? 1 : 0, response_ok,
                      code && code[0] ? code : "",
                      ae && ae->id ? ae->id : "-",
                      ae && ae->surface ? ae->surface : "-", other,
                      response_ok ? "" : (code && code[0] ? code : "failed"),
                      src);
  h->redraw_needed = 1;
  return response_ok;
}

int host_apt_open_current(struct Host *h, int other, const char *source) {
  const ServiceViewEntry *e;
  const char *line;
  char path[HOST_APT_LINE_CAP];
  const char *src = source && source[0] ? source : "command";

  if (!h || !h->svc)
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_apt_is_contents_surface(e)) {
    host_apt_log_action("open", 0, 0, "context_mismatch", "-", "-", other,
                        "not_apt_contents", src);
    return 0;
  }
  if (e->output_restored) {
    host_apt_log_action("open", 0, 0, "context_mismatch", e->id ? e->id : "-",
                        "apt-contents", other, "restored", src);
    return 0;
  }
  line = host_apt_current_line(e);
  if (!line || !host_apt_extract_path(line, path, sizeof(path))) {
    host_apt_log_action("open", 0, 0, "no_selection", e->id ? e->id : "-",
                        "apt-contents", other, "no_path", src);
    return 0;
  }
  return host_apt_open_path(h, path, other, src);
}

int host_apt_clickable_at(const ServiceViewEntry *e, int line, int col) {
  const char *surface;
  const char *text;

  if (!e || col < 0 || e->output_restored)
    return 0;
  surface = host_apt_surface_of(e);
  if (!surface)
    return 0;
  text = service_entry_line_at(e, line);
  if (!text)
    return 0;
  if (strcmp(surface, "apt-search") == 0) {
    char pkg[HOST_APT_SUBJECT_CAP + 1];
    int prefix = host_apt_package_prefix_len(text);

    return prefix > 0 && col < prefix &&
           host_apt_extract_package(text, pkg, sizeof(pkg));
  }
  if (strcmp(surface, "apt-contents") == 0) {
    char path[HOST_APT_LINE_CAP];

    return host_apt_extract_path(text, path, sizeof(path));
  }
  return 0;
}

int host_apt_pointer_click(Host *h, const ServiceViewEntry *e, int line,
                           int col, int click_type, const char *source) {
  const char *surface;
  const char *text;
  const char *src = source && source[0] ? source : "pointer";

  if (!h || !e || click_type != 1 || e->output_restored)
    return 0;
  surface = host_apt_surface_of(e);
  if (!surface)
    return 0;
  text = service_entry_line_at(e, line);
  if (!text)
    return 0;
  if (strcmp(surface, "apt-search") == 0) {
    char pkg[HOST_APT_SUBJECT_CAP + 1];
    int prefix = host_apt_package_prefix_len(text);

    if (prefix <= 0 || col < 0 || col >= prefix ||
        !host_apt_extract_package(text, pkg, sizeof(pkg)))
      return 0;
    printf("info host_apt_click surface=apt-search action=info line=%d col=%d "
           "source=%s\n", line, col, src);
    fflush(stdout);
    (void)host_apt_request_action(h, "info", pkg, 0, src);
    return 1;
  }
  if (strcmp(surface, "apt-contents") == 0) {
    char path[HOST_APT_LINE_CAP];

    if (!host_apt_extract_path(text, path, sizeof(path)))
      return 0;
    printf("info host_apt_click surface=apt-contents action=open line=%d col=%d "
           "source=%s\n", line, col, src);
    fflush(stdout);
    (void)host_apt_open_path(h, path, 0, src);
    return 1;
  }
  return 0;
}

int host_apt_key(struct Host *h, const ServiceViewEntry *e, const char *tok) {
  const char *surface;
  int page;

  if (!h || !e || !tok || !tok[0])
    return 0;
  surface = host_apt_surface(e);
  if (!surface)
    return 0;
  if (strcmp(surface, "apt-search") == 0) {
    if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
        strcmp(tok, "RET") == 0 || strcmp(tok, "C-m") == 0 ||
        strcmp(tok, "e") == 0) {
      (void)host_apt_request_package(h, "info", 0, "key");
      return 1;
    }
    if (strcmp(tok, "c") == 0 || strcmp(tok, "l") == 0) {
      (void)host_apt_request_package(h, "contents", 0, "key");
      return 1;
    }
    if (strcmp(tok, "i") == 0) {
      (void)host_apt_request_package(h, "install", 0, "key");
      return 1;
    }
    if (strcmp(tok, "o") == 0) {
      (void)host_apt_request_package(h, "info", 1, "key");
      return 1;
    }
    if (strcmp(tok, "r") == 0) {
      (void)host_apt_request_package(h, "remove", 0, "key");
      return 1;
    }
    if (strcmp(tok, "n") == 0 || strcmp(tok, "p") == 0) {
      (void)host_apt_move(h, strcmp(tok, "n") == 0 ? 1 : -1, "key");
      return 1;
    }
    if (strcmp(tok, "Space") == 0 || strcmp(tok, " ") == 0 ||
        strcmp(tok, "Backspace") == 0) {
      page = h && h->vis_rows > 1 ? h->vis_rows - 1 : 1;
      host_scroll_by(h, strcmp(tok, "Backspace") == 0 ? -page : page);
      return 1;
    }
    return 0;
  }
  if (strcmp(surface, "apt-contents") == 0) {
    if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
        strcmp(tok, "RET") == 0 || strcmp(tok, "C-m") == 0) {
      (void)host_apt_open_current(h, 0, "key");
      return 1;
    }
    if (strcmp(tok, "o") == 0) {
      (void)host_apt_open_current(h, 1, "key");
      return 1;
    }
    if (strcmp(tok, "n") == 0 || strcmp(tok, "p") == 0) {
      (void)host_apt_move(h, strcmp(tok, "n") == 0 ? 1 : -1, "key");
      return 1;
    }
    if (strcmp(tok, "Space") == 0 || strcmp(tok, " ") == 0 ||
        strcmp(tok, "Backspace") == 0) {
      page = h && h->vis_rows > 1 ? h->vis_rows - 1 : 1;
      host_scroll_by(h, strcmp(tok, "Backspace") == 0 ? -page : page);
      return 1;
    }
    return 0;
  }
  return 0;
}
