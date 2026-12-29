/* GAP-03 native persistent interactive Shell buffer (Bred js/shell.mjs
 * `shell`, Shell mode keys: Enter, Up/Down/A-p/A-n history, g rerun after
 * exit, clear/interrupt/close). Service owns the persistent /bin/sh process,
 * transcript buffer, cwd/busy/exit state, and live history; host emits bounded
 * metadata logs only (never command input, output text, or history entries). */
#include "host_internal.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int host_entry_is_interactive_shell(const ServiceViewEntry *e) {
  return e && host_entry_is_output(e) && e->output_interactive;
}

static const ServiceViewEntry *host_shell_find_view(Host *h,
                                                    const char *view_id) {
  const ServiceView *v;

  if (!h || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  if (view_id && view_id[0])
    return service_view_find_entry(v, view_id);
  return host_focused_entry(h);
}

static void host_shell_log_state(Host *h, const char *action,
                                 const char *source, int ok,
                                 const char *view_id,
                                 const char *direction) {
  const ServiceViewEntry *e = host_shell_find_view(h, view_id);
  char cwdbuf[256];
  char vbuf[160];
  char exitbuf[32];
  char cmd_exitbuf[32];
  char statusbuf[80];
  const char *code = service_client_last_code(h ? h->svc : NULL);
  int response_ok = service_client_last_ok(h ? h->svc : NULL);

  cwdbuf[0] = '\0';
  if (e && e->output_cwd)
    log_escape_text(e->output_cwd, cwdbuf, sizeof(cwdbuf));
  log_escape_text(e && e->id ? e->id : "", vbuf, sizeof(vbuf));
  if (e && e->output_has_exit_code)
    snprintf(exitbuf, sizeof(exitbuf), "%d", e->output_exit_code);
  else
    snprintf(exitbuf, sizeof(exitbuf), "%s", "-");
  if (e && e->output_has_command_exit_code)
    snprintf(cmd_exitbuf, sizeof(cmd_exitbuf), "%d",
             e->output_command_exit_code);
  else
    snprintf(cmd_exitbuf, sizeof(cmd_exitbuf), "%s", "-");
  statusbuf[0] = '\0';
  if (e)
    log_escape_text(e->output_status ? e->output_status : "", statusbuf,
                    sizeof(statusbuf));
  printf("info host_shell action=%s view=%s ok=%d response_ok=%d code=%s "
         "interactive=%d running=%d busy=%d status=%s exit_code=%s "
         "command_exit_code=%s cwd=\"%s\" lines=%d direction=%s source=%s "
         "no_mutation=%d\n",
         action ? action : "status", vbuf, ok, response_ok,
         code ? code : "", host_entry_is_interactive_shell(e),
         e ? e->output_running : 0, e ? e->output_busy : 0, statusbuf,
         exitbuf, cmd_exitbuf, cwdbuf,
         e ? service_entry_line_count(e) : 0,
         direction && direction[0] ? direction : "-",
         source ? source : "key",
         ok && response_ok ? 0 : 1);
  fflush(stdout);
}

int host_shell_open(Host *h, const char *source) {
  const ServiceViewEntry *e;
  int ok;
  char view_id[160];

  if (!h || !h->svc)
    return 0;
  view_id[0] = '\0';
  ok = host_send_window_request(h, "shell-open", "");
  e = host_focused_entry(h);
  if (e && e->id)
    snprintf(view_id, sizeof(view_id), "%s", e->id);
  host_shell_log_state(h, "open", source, ok, view_id, NULL);
  if (ok)
    h->redraw_needed = 1;
  return ok && service_client_last_ok(h->svc);
}

static int host_shell_input(Host *h, const char *action, const char *direction,
                            const char *input, const char *source) {
  const ServiceViewEntry *fe;
  char fields[12288];
  char view_esc[160];
  char input_esc[8192];
  int used = 0;
  int ok;
  char view_id[160];

  if (!h || !h->svc)
    return 0;
  fe = host_focused_entry(h);
  if (!host_entry_is_interactive_shell(fe) || !fe->id || !fe->id[0]) {
    host_shell_log_state(h, action ? action : "input", source, 0, "", NULL);
    return 0;
  }
  snprintf(view_id, sizeof(view_id), "%s", fe->id);
  if (json_escape_string(fe->id, view_esc, sizeof(view_esc)) != 0)
    return 0;
  used = snprintf(fields, sizeof(fields),
                  "\"view\":\"%s\",\"action\":\"%s\"", view_esc,
                  action ? action : "enter");
  if (used < 0 || (size_t)used >= sizeof(fields))
    return 0;
  if (direction && direction[0]) {
    char dir_esc[32];

    if (json_escape_string(direction, dir_esc, sizeof(dir_esc)) != 0)
      return 0;
    used += snprintf(fields + used, sizeof(fields) - (size_t)used,
                     ",\"direction\":\"%s\"", dir_esc);
    if (used < 0 || (size_t)used >= sizeof(fields))
      return 0;
  }
  if (input && input[0]) {
    if (strlen(input) > 1024)
      return 0;
    if (json_escape_string(input, input_esc, sizeof(input_esc)) != 0)
      return 0;
    used += snprintf(fields + used, sizeof(fields) - (size_t)used,
                     ",\"input\":\"%s\"", input_esc);
    if (used < 0 || (size_t)used >= sizeof(fields))
      return 0;
  }
  ok = host_send_window_request(h, "shell-input", fields);
  host_shell_log_state(h, action ? action : "enter", source, ok, view_id, direction);
  if (ok)
    h->redraw_needed = 1;
  return ok && service_client_last_ok(h->svc);
}

static int host_shell_rerun(Host *h, const ServiceViewEntry *e,
                            const char *source) {
  char view_esc[160];
  char fields[512];
  int ok;
  char view_id[160];

  if (!h || !h->svc || !e || !e->id || !e->id[0])
    return 0;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(e->id, view_esc, sizeof(view_esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"action\":\"rerun\",\"view\":\"%s\"",
           view_esc);
  ok = host_send_window_request(h, "shell-run", fields);
  host_shell_log_state(h, "rerun", source, ok, view_id, NULL);
  if (ok)
    h->redraw_needed = 1;
  return ok && service_client_last_ok(h->svc);
}

static int host_shell_interrupt(Host *h, const ServiceViewEntry *e,
                                const char *source) {
  char view_esc[160];
  char fields[256];
  int ok;
  char view_id[160];

  if (!h || !h->svc || !e || !e->id || !e->id[0])
    return 0;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(e->id, view_esc, sizeof(view_esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"view\":\"%s\"", view_esc);
  ok = host_send_window_request(h, "shell-interrupt", fields);
  host_shell_log_state(h, "interrupt", source, ok, view_id, NULL);
  if (ok)
    h->redraw_needed = 1;
  return ok && service_client_last_ok(h->svc);
}

int host_shell_key(Host *h, const ServiceViewEntry *e, const char *tok) {
  const char *source = "key";

  if (!h || !e || !tok || !host_entry_is_interactive_shell(e))
    return 0;
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
      strcmp(tok, "RET") == 0 || strcmp(tok, "C-m") == 0) {
    (void)host_shell_input(h, "enter", NULL, NULL, source);
    return 1;
  }
  if (strcmp(tok, "Up") == 0 || strcmp(tok, "ArrowUp") == 0 ||
      strcmp(tok, "A-p") == 0 || strcmp(tok, "M-p") == 0) {
    (void)host_shell_input(h, "history", "previous", NULL, source);
    return 1;
  }
  if (strcmp(tok, "Down") == 0 || strcmp(tok, "ArrowDown") == 0 ||
      strcmp(tok, "A-n") == 0 || strcmp(tok, "M-n") == 0) {
    (void)host_shell_input(h, "history", "next", NULL, source);
    return 1;
  }
  if (strcmp(tok, "g") == 0) {
    /* Bred Shell: g self-inserts while the process runs; after exit it is
     * the rerun command. */
    if (e->output_running)
      return 0;
    (void)host_shell_rerun(h, e, source);
    return 1;
  }
  return 0;
}

HostCmdResult host_cmd_shell(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_shell_open(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

HostCmdResult host_cmd_shell_run(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const ServiceViewEntry *e;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_interactive_shell(e))
    return HOST_CMD_CONTEXT;
  return host_shell_input(h, "enter", NULL, NULL, src) ? HOST_CMD_OK
                                                       : HOST_CMD_FAILED;
}

HostCmdResult host_cmd_shell_previous(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const ServiceViewEntry *e;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_interactive_shell(e))
    return HOST_CMD_CONTEXT;
  return host_shell_input(h, "history", "previous", NULL, src) ? HOST_CMD_OK
                                                              : HOST_CMD_NOOP;
}

HostCmdResult host_cmd_shell_next(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const ServiceViewEntry *e;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_interactive_shell(e))
    return HOST_CMD_CONTEXT;
  return host_shell_input(h, "history", "next", NULL, src) ? HOST_CMD_OK
                                                          : HOST_CMD_NOOP;
}

HostCmdResult host_cmd_shell_clear(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const ServiceViewEntry *e;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_interactive_shell(e))
    return HOST_CMD_CONTEXT;
  return host_shell_input(h, "clear", NULL, NULL, src) ? HOST_CMD_OK
                                                       : HOST_CMD_NOOP;
}

int host_shell_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !h->svc)
    return -1;
  if (!split_script_word(&c, action, sizeof(action))) {
    action[0] = '\0';
  }
  if (action[0] == '\0' || strcmp(action, "open") == 0) {
    return host_shell_open(h, "script") ? 0 : -1;
  }
  if (strcmp(action, "status") == 0) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = host_focused_entry(h);

    host_shell_log_state(h, "status", "script", 1,
                         ae && ae->id ? ae->id : "", NULL);
    printf("info host_shell_status active=%d kind=%s view=%s focus=%s "
           "panes=%d source=script\n",
           host_entry_is_interactive_shell(ae),
           ae && ae->kind ? ae->kind : "-",
           ae && ae->id ? ae->id : "",
           v && v->focus ? v->focus : "", v ? v->n_panes : 0);
    fflush(stdout);
    return 0;
  }
  if (strcmp(action, "input") == 0 || strcmp(action, "enter") == 0) {
    char text[2048];
    char *p = c;
    size_t n = 0;

    while (*p == ' ' || *p == '\t')
      p++;
    while (*p && n + 1 < sizeof(text))
      text[n++] = *p++;
    while (n > 0 && (text[n - 1] == ' ' || text[n - 1] == '\t'))
      n--;
    text[n] = '\0';
    return host_shell_input(h, "enter", NULL, n > 0 ? text : NULL, "script") ? 0
                                                                            : -1;
  }
  if (strcmp(action, "history") == 0 ||
      strcmp(action, "previous") == 0 || strcmp(action, "prev") == 0 ||
      strcmp(action, "next") == 0) {
    char dir[32];
    const char *d = "previous";

    dir[0] = '\0';
    if (strcmp(action, "history") == 0) {
      if (split_script_word(&c, dir, sizeof(dir)))
        d = dir;
    } else if (strcmp(action, "next") == 0) {
      d = "next";
    } else if (strcmp(action, "previous") == 0 || strcmp(action, "prev") == 0) {
      d = "previous";
    }
    return host_shell_input(h, "history", d, NULL, "script") ? 0 : -1;
  }
  if (strcmp(action, "clear") == 0) {
    return host_shell_input(h, "clear", NULL, NULL, "script") ? 0 : -1;
  }
  if (strcmp(action, "interrupt") == 0) {
    const ServiceViewEntry *e = host_focused_entry(h);

    if (!host_entry_is_interactive_shell(e))
      return -1;
    return host_shell_interrupt(h, e, "script") ? 0 : -1;
  }
  if (strcmp(action, "rerun") == 0 || strcmp(action, "restart") == 0) {
    const ServiceViewEntry *e = host_focused_entry(h);

    if (!host_entry_is_interactive_shell(e))
      return -1;
    return host_shell_rerun(h, e, "script") ? 0 : -1;
  }
  if (strcmp(action, "wait-idle") == 0 || strcmp(action, "idle") == 0) {
    char tok[32];
    int timeout = 5000;
    double deadline;

    if (split_script_word(&c, tok, sizeof(tok)))
      timeout = atoi(tok);
    if (timeout < 1)
      timeout = 1;
    if (timeout > 60000)
      timeout = 60000;
    deadline = now_ms() + (double)timeout;
    for (;;) {
      const ServiceViewEntry *e = host_focused_entry(h);

      if (host_entry_is_interactive_shell(e) && !e->output_busy)
        break;
      if (now_ms() >= deadline)
        return -1;
      if (host_pump_service(h, 10, 0) != 0)
        return -1;
    }
    if (host_pump_service(h, 0, 0) != 0)
      return -1;
    return 0;
  }
  return -1;
}
