/* Command registry/table/dispatch, describe-key, host actions, profile JSON and command matching.
 * Split mechanically from wayland-host.c; behavior preserved. */
#include "host_internal.h"

/* File-local forward declarations. */
static const HostCommand *host_command_table(int *n_out);
static int host_service_code_prompt_action(Host *h, int steer);
static int host_code_entry_subagent_lane(const ServiceViewEntry *e);
static const HostCommand *host_command_find_any(Host *h, const char *name);
static int host_profile_abs_norm(const char *raw, char *out, size_t cap);
static int host_profile_dir_abs_base(const ServiceViewEntry *e, char *out,
                                     size_t cap);
static const HostCommand *host_editable_binding_command(
    const Host *h, const char *key, const char *surface);
static int host_profile_command_find(const Host *h, const char *canon);
static int host_command_surface(Host *h);
static int host_command_find(const char *name);
static int host_service_pane_next_action(Host *h);
static PJson *pj_parse_value(PjParser *ps);
static int host_profile_safe_str(const char *s, size_t max, int allow_empty);
static const char *host_profile_binding_command_for_surface(const Host *h,
                                                            const char *seq,
                                                            const char *surface);
static int host_profile_binding_prefix_for_surface(const Host *h,
                                                   const char *seq,
                                                   const char *surface);
static int host_profile_binding_matches_surface(
    const HostProfileBinding *binding, const char *surface);
static int host_editable_buffer_key(Host *h, char *out, size_t cap);
static const char *host_code_thinking_mode_name(int mode);
static void host_code_thinking_set(Host *h, const char *view, int mode);



/* ---------- M7-T14 command matching/order (Electron js/exec.mjs) ---------- */

/* Lowercase/trim/collapse-space canonical form used for command lookup/select. */
void host_command_canon(const char *in, char *out, size_t cap) {
  size_t n = 0;
  int pending_space = 0;
  const unsigned char *p = (const unsigned char *)(in ? in : "");

  while (*p == ' ' || *p == '\t')
    p++;
  for (; *p; p++) {
    if (*p == ' ' || *p == '\t') {
      pending_space = 1;
      continue;
    }
    if (pending_space && n > 0 && n + 1 < cap)
      out[n++] = ' ';
    pending_space = 0;
    if (n + 1 < cap)
      out[n++] = (char)tolower(*p);
  }
  out[n] = '\0';
}


/* Bred cmd.mjs canon() display form: each space-separated word is capitalized
 * (first letter upper, rest lower). Matching and logs keep the lowercase
 * canonical command name; only the Execute overlay list displays this. */
void host_command_display_name(const char *name, char *out, size_t cap) {
  const unsigned char *p = (const unsigned char *)(name ? name : "");
  size_t n = 0;
  int word_start = 1;

  if (!out || cap == 0)
    return;
  while (*p && n + 1 < cap) {
    unsigned char c = *p++;

    if (c == ' ' || c == '\t') {
      out[n++] = (char)c;
      word_start = 1;
    }
    else {
      out[n++] = (char)(word_start ? toupper(c) : tolower(c));
      word_start = 0;
    }
  }
  out[n] = '\0';
}


/* Split a lowercase name/needle into words (space-separated, empties dropped). */
static int host_command_words(const char *s, char words[][64], int max_words) {
  int n = 0;
  const char *p = s ? s : "";

  while (*p && n < max_words) {
    size_t k = 0;

    while (*p == ' ' || *p == '\t')
      p++;
    if (!*p)
      break;
    while (*p && *p != ' ' && *p != '\t') {
      if (k + 1 < 64)
        words[n][k++] = (char)tolower((unsigned char)*p);
      p++;
    }
    words[n][k] = '\0';
    if (k > 0)
      n++;
  }
  return n;
}


/* In-order word-prefix match: each needle word consumes the next command word
 * that starts with it. Returns 1 on match (hits optional). */
static int host_command_align(const char *name, const char *needle, int *hits,
                              int max_hits) {
  char cw[16][64];
  char nw[16][64];
  int nc;
  int nn;
  int at = 0;
  int i;

  nc = host_command_words(name, cw, 16);
  nn = host_command_words(needle, nw, 16);
  if (nn == 0)
    return 1;
  for (i = 0; i < nn; i++) {
    int found = -1;

    while (at < nc) {
      if (strncmp(cw[at], nw[i], strlen(nw[i])) == 0) {
        found = at;
        at++;
        break;
      }
      at++;
    }
    if (found < 0)
      return 0;
    if (hits && i < max_hits)
      hits[i] = found;
  }
  return 1;
}


/* Lay the typed needle words over the command words they matched, mirroring
 * Electron Bred's js/exec.mjs overlay(): each matched needle word is
 * capitalized over its command word, unmatched words become blanks of the
 * same width. Returns an empty string when there is nothing to draw. */
void host_command_overlay_text(const char *name, const char *needle,
                                      char *out, size_t cap) {
  const char *wstart[16];
  int wlen[16];
  char nw[16][64];
  int hits[16];
  int nc = 0;
  int nn;
  int i;
  const char *p;
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!name || !needle)
    return;
  nn = host_command_words(needle, nw, 16);
  if (nn == 0)
    return;
  memset(hits, 0, sizeof(hits));
  if (!host_command_align(name, needle, hits, 16))
    return;
  p = name;
  while (*p && nc < 16) {
    while (*p == ' ' || *p == '\t')
      p++;
    if (!*p)
      break;
    wstart[nc] = p;
    while (*p && *p != ' ' && *p != '\t')
      p++;
    wlen[nc] = (int)(p - wstart[nc]);
    nc++;
  }
  for (i = 0; i < nc && used + 1 < cap; i++) {
    int at = -1;
    int j;

    for (j = 0; j < nn; j++) {
      if (hits[j] == i) {
        at = j;
        break;
      }
    }
    if (at < 0) {
      for (j = 0; j < wlen[i] + 1 && used + 1 < cap; j++)
        out[used++] = ' ';
    }
    else {
      char want[64];
      int wl = (int)strlen(nw[at]);
      int pad;

      if (wl > (int)sizeof(want) - 1)
        wl = (int)sizeof(want) - 1;
      want[0] = wl > 0 ? (char)toupper((unsigned char)nw[at][0]) : '\0';
      if (wl > 1)
        memcpy(want + 1, nw[at] + 1, (size_t)(wl - 1));
      want[wl] = '\0';
      for (j = 0; j < wl && used + 1 < cap; j++)
        out[used++] = want[j];
      pad = wlen[i] - wl + 1;
      if (pad < 1)
        pad = 1;
      for (j = 0; j < pad && used + 1 < cap; j++)
        out[used++] = ' ';
    }
  }
  while (used > 0 && out[used - 1] == ' ')
    used--;
  out[used] = '\0';
  (void)wstart;
}


/* Rank 0 when every needle word prefixes the command word at the same leading
 * position; rank 1 when the in-order match is found further into the name. */
static int host_command_rank(const char *name, const char *needle) {
  char cw[16][64];
  char nw[16][64];
  int nc;
  int nn;
  int i;

  nc = host_command_words(name, cw, 16);
  nn = host_command_words(needle, nw, 16);
  if (nn == 0)
    return 0;
  for (i = 0; i < nn; i++) {
    if (i >= nc || strncmp(cw[i], nw[i], strlen(nw[i])) != 0)
      return 1;
  }
  return 0;
}


static int host_command_surface(Host *h) {
  const ServiceViewEntry *e;

  if (!h)
    return HOST_SURF_CORE;
  if (host_cuts_view_active(h))
    return HOST_SURF_CUTS;
  if (!h->svc)
    return host_test_buf_active(h) ? HOST_SURF_TEST_BUF : HOST_SURF_CORE;
  e = host_focused_entry(h);
  if (!e)
    return 0;
  if (e->has_builtin && e->builtin_surface) {
    int dk = host_special_kind_for_surface(e->builtin_surface);

    if (dk == HOST_SPECIAL_VIEW_DOCKER)
      return HOST_SURF_DOCKER;
    if (dk == HOST_SPECIAL_VIEW_DOCKER_DETAILS)
      return HOST_SURF_DOCKER_DETAILS;
    if (dk == HOST_SPECIAL_VIEW_TEST_BUF)
      return HOST_SURF_TEST_BUF;
  }
  if (host_entry_is_dir(e))
    return HOST_SURF_DIR;
  if (host_entry_is_code(e))
    return HOST_SURF_CODE;
  if (host_entry_is_editable(e))
    return HOST_SURF_EDITABLE;
  {
    const char *as = host_apt_surface(e);

    if (as) {
      if (strcmp(as, "apt-search") == 0)
        return HOST_SURF_APT_SEARCH;
      if (strcmp(as, "apt-contents") == 0)
        return HOST_SURF_APT_CONTENTS;
      return HOST_SURF_APT_VIEW;
    }
  }
  if (host_entry_is_output(e))
    return HOST_SURF_OUTPUT;
  if (host_entry_is_processes(e))
    return HOST_SURF_PROCESSES;
  if (host_entry_is_markdown(e))
    return HOST_SURF_MARKDOWN;
  if (host_entry_is_compare(e))
    return HOST_SURF_COMPARE;
  return 0;
}


const char *host_command_surface_name(Host *h) {
  int surface = host_command_surface(h);
  const ServiceViewEntry *focused_apt = h ? host_focused_entry(h) : NULL;
  const char *apt_surface = host_apt_surface(focused_apt);

  if (apt_surface)
    return apt_surface;
  if (surface == HOST_SURF_EDITABLE)
    return "editable";
  if (surface == HOST_SURF_DIR)
    return "dir";
  if (surface == HOST_SURF_CODE)
    return "code";
  if (surface == HOST_SURF_CORE)
    return "core";
  if (surface == HOST_SURF_OUTPUT)
    return "output";
  if (surface == HOST_SURF_PROCESSES)
    return "processes";
  if (surface == HOST_SURF_MARKDOWN)
    return "markdown";
  if (surface == HOST_SURF_COMPARE)
    return "compare";
  if (surface == HOST_SURF_DOCKER)
    return "docker";
  if (surface == HOST_SURF_DOCKER_DETAILS)
    return "docker-details";
  if (surface == HOST_SURF_TEST_BUF)
    return "test-buf";
  if (surface == HOST_SURF_CUTS)
    return "cuts";
  return "global";
}


const char *host_command_mode_name(Host *h) {
  return host_command_surface_name(h);
}


static int host_command_surface_match(const HostCommand *cmd, int surface) {
  if (!cmd)
    return 0;
  if (surface == 0)
    return (cmd->surfaces & HOST_SURF_GLOBAL) != 0;
  /* The core host is an editable text surface for registry dispatch: an
   * editable-only command is valid there even though its mode metadata stays
   * "editable" (service/core editable surfaces share the command surface). */
  if (surface == HOST_SURF_CORE &&
      (cmd->surfaces & HOST_SURF_EDITABLE) != 0)
    return 1;
  if (cmd->surfaces == HOST_SURF_CUTS)
    return surface == HOST_SURF_CUTS;
  if ((surface == HOST_SURF_OUTPUT || (surface & HOST_SURF_APT) != 0) &&
      (cmd->surfaces & HOST_SURF_EDITABLE) != 0) {
    /* Output views inherit Ed editing/clipboard/undo commands (todo 155),
     * excluding commands that require a real document buffer/source. */
    if (strcmp(cmd->name, "run this line") == 0 ||
        strcmp(cmd->name, "run this code in shell") == 0 ||
        strcmp(cmd->name, "run this region in shell") == 0 ||
        strcmp(cmd->name, "query replace") == 0 ||
        strcmp(cmd->name, "search forward") == 0 ||
        strcmp(cmd->name, "search backward") == 0 ||
        strcmp(cmd->name, "rich") == 0 ||
        strcmp(cmd->name, "view") == 0)
      return 0;
    return 1;
  }
  return (cmd->surfaces & surface) != 0;
}


void host_command_modes_text(const HostCommand *cmd, char *out,
                                    size_t cap) {
  size_t used = 0;
  int bits[15];
  const char *names[15] = { "editable", "dir", "code", "core", "output",
                            "processes", "markdown", "docker",
                            "docker-details", "test-buf", "apt-search",
                            "apt-contents", "apt-view", "compare", "cuts" };
  int i;

  out[0] = '\0';
  if (!cmd || cap < 2)
    return;
  /* Preserve historical mode metadata for existing commands while their
   * surface bit still accepts rendered markdown (todo 076). */
  if (strcmp(cmd->name, "revert buffer") == 0) {
    snprintf(out, cap, "editable");
    return;
  }
  bits[0] = HOST_SURF_EDITABLE;
  bits[1] = HOST_SURF_DIR;
  bits[2] = HOST_SURF_CODE;
  bits[3] = HOST_SURF_CORE;
  bits[4] = HOST_SURF_OUTPUT;
  bits[5] = HOST_SURF_PROCESSES;
  bits[6] = HOST_SURF_MARKDOWN;
  bits[7] = HOST_SURF_DOCKER;
  bits[8] = HOST_SURF_DOCKER_DETAILS;
  bits[9] = HOST_SURF_TEST_BUF;
  bits[10] = HOST_SURF_APT_SEARCH;
  bits[11] = HOST_SURF_APT_CONTENTS;
  bits[12] = HOST_SURF_APT_VIEW;
  bits[13] = HOST_SURF_COMPARE;
  bits[14] = HOST_SURF_CUTS;
  if ((cmd->surfaces & (bits[0] | bits[1] | bits[2] | bits[3] | bits[4] |
                        bits[5] | bits[6] | bits[7] | bits[8] | bits[9] |
                        bits[10] | bits[11] | bits[12] | bits[13] |
                        bits[14])) ==
      (bits[0] | bits[1] | bits[2] | bits[3] | bits[4] | bits[5] |
       bits[6] | bits[7] | bits[8] | bits[9] | bits[10] | bits[11] |
       bits[12] | bits[13] | bits[14])) {
    snprintf(out, cap, "global");
    return;
  }
  for (i = 0; i < 15; i++) {
    int k;

    if ((cmd->surfaces & bits[i]) == 0)
      continue;
    k = snprintf(out + used, cap - used, "%s%s", used ? "," : "", names[i]);
    if (k < 0 || (size_t)k >= cap - used)
      break;
    used += (size_t)k;
  }
}


/* Filtered/ordered command list: filter by focused surface/mode (unless
 * all_commands is set, used by describe-command over the whole registry),
 * match words in order, rank leading matches before later ones, alphabetical
 * inside a rank, recent history promoted only within its own rank group
 * (newest wins). */
static int host_command_filter_impl(Host *h, const char *needle,
                                    const HostCommand **out, int max,
                                    int all_commands) {
  int total = host_command_total(h);
  const HostCommand *all[512];
  char canon[256];
  int idx[512];
  int n = 0;
  int i;
  int j;
  int surface = host_command_surface(h);

  if (total > 512)
    total = 512;
  for (i = 0; i < total; i++)
    all[i] = host_command_at(h, i);
  host_command_canon(needle, canon, sizeof(canon));
  for (i = 0; i < total && n < 512; i++) {
    if (!all[i])
      continue;
    if (!all_commands && !host_command_surface_match(all[i], surface))
      continue;
    if (canon[0] && !host_command_align(all[i]->name, canon, NULL, 0))
      continue;
    idx[n++] = i;
  }
  /* Stable insertion sort by (rank, name). */
  for (i = 1; i < n; i++) {
    int key = idx[i];
    int kr = host_command_rank(all[key]->name, canon);

    j = i - 1;
    while (j >= 0) {
      int jr = host_command_rank(all[idx[j]]->name, canon);
      int cmp = jr != kr ? jr - kr
                         : strcmp(all[idx[j]]->name, all[key]->name);

      if (cmp <= 0)
        break;
      idx[j + 1] = idx[j];
      j--;
    }
    idx[j + 1] = key;
  }
  /* Promote recent commands within their rank group, oldest to newest, so the
   * most recent ends up first inside that group. */
  if (h) {
    int hi;

    for (hi = h->host_execute_history_count - 1; hi >= 0; hi--) {
      int at = -1;
      int r;
      const char *hname = h->host_execute_history[hi];

      if (!hname[0])
        continue;
      for (i = 0; i < n; i++) {
        if (strcmp(all[idx[i]]->name, hname) == 0) {
          at = i;
          break;
        }
      }
      if (at < 0)
        continue;
      r = host_command_rank(all[idx[at]]->name, canon);
      {
        int dest = at;

        while (dest > 0 &&
               host_command_rank(all[idx[dest - 1]]->name, canon) == r)
          dest--;
        if (dest != at) {
          int moved = idx[at];

          for (i = at; i > dest; i--)
            idx[i] = idx[i - 1];
          idx[dest] = moved;
        }
      }
    }
  }
  for (i = 0; i < n && i < max; i++)
    out[i] = all[idx[i]];
  return n > max ? max : n;
}


int host_command_filter(Host *h, const char *needle,
                               const HostCommand **out, int max) {
  return host_command_filter_impl(h, needle, out, max, 0);
}


int host_describe_command_filter(Host *h, const char *needle,
                                        const HostCommand **out, int max) {
  return host_command_filter_impl(h, needle, out, max, 1);
}


int host_prompt_is_execute_picker(const Host *h) {
  if (!h || !h->host_prompt_active)
    return 0;
  return strcmp(h->host_prompt_kind, "execute") == 0 ||
         strcmp(h->host_prompt_kind, "describe-command") == 0;
}


static int host_picker_filter(Host *h, const char *needle,
                              const HostCommand **out, int max) {
  if (h && h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "describe-command") == 0)
    return host_describe_command_filter(h, needle, out, max);
  return host_command_filter(h, needle, out, max);
}


int host_execute_selection_clamp(Host *h, int count) {
  if (count <= 0) {
    h->host_execute_selection = 0;
    return -1;
  }
  if (h->host_execute_selection < 0)
    h->host_execute_selection = 0;
  if (h->host_execute_selection >= count)
    h->host_execute_selection = count - 1;
  return h->host_execute_selection;
}


void host_execute_selection_reset(Host *h) {
  h->host_execute_selection = 0;
}


void host_execute_move(Host *h, int delta) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int n = host_picker_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  int sel;
  int next;

  if (n <= 0)
    return;
  sel = host_execute_selection_clamp(h, n);
  next = sel + delta;
  if (next < 0)
    next = 0;
  if (next >= n)
    next = n - 1;
  h->host_execute_selection = next;
  host_execute_overlay_log(h, "select");
  h->redraw_needed = 1;
}


int host_execute_geom(Host *h, int win_w, HostExecuteGeom *g) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  int s = h && h->scale > 0 ? h->scale : 1;

  if (!h || !g)
    return 0;
  memset(g, 0, sizeof(*g));
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v && v->n_panes > 0)
      p = service_active_pane(v);
  }
  if (p && p->cols > 0 && p->rows > 0 && h->cell_w > 0.0 &&
      h->line_h > 0) {
    int px0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    int px1 = h->margin_px +
              (int)llround((double)(p->x + p->cols) * h->cell_w);
    int py0 = h->content_top + p->y * h->line_h;
    int py1 = h->content_top + (p->y + p->rows) * h->line_h;
    int has_tabs = 0;
    int content_rows = host_pane_content_rows(h, p);
    int content_y0;
    int content_bottom;

    (void)has_tabs;
    if (px0 < 0)
      px0 = 0;
    if (px1 > win_w)
      px1 = win_w;
    if (py0 < h->content_top)
      py0 = h->content_top;
    if (py1 > h->status_top)
      py1 = h->status_top;
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = py0 + host_pane_modeline_rows(h, p) * h->line_h;
    content_bottom = content_y0 + content_rows * h->line_h;
    if (content_bottom > py1)
      content_bottom = py1;
    g->x0 = px0 + s;
    g->x1 = px1;
    g->y0 = content_y0;
    if (v && v->n_panes > 1 && !has_tabs)
      g->y0 += s;
    g->y1 = content_bottom;
    snprintf(g->pane, sizeof(g->pane), "%s", p->id ? p->id : "");
    if (g->x1 <= g->x0 || g->y1 <= g->y0)
      return 0;
    return 1;
  }
  g->x0 = h->margin_px;
  g->x1 = win_w - h->margin_px;
  g->y0 = host_local_content_y0(h);
  g->y1 = h->status_top;
  if (g->x0 < 0)
    g->x0 = 0;
  if (g->x1 > win_w)
    g->x1 = win_w;
  if (g->y1 > h->status_top)
    g->y1 = h->status_top;
  if (g->x1 <= g->x0 || g->y1 <= g->y0)
    return 0;
  return 1;
}


int host_prompt_inline_goto_line(const Host *h) {
  return h && h->host_prompt_active &&
         strcmp(h->host_prompt_kind, "goto-line") == 0;
}


/* Editable window prompts rendered as the prominent multi-line pane-top panel
 * (todo 138). Picker-only overlays, y/n confirms, goto-line inline band,
 * execute/describe-command overlays and open-recent keep their dedicated
 * presentation paths. */
int host_prompt_panel_kind(const Host *h) {
  const char *k;

  if (!h || !h->host_prompt_active)
    return 0;
  k = h->host_prompt_kind;
  return strcmp(k, "compile") == 0 ||
         strcmp(k, "shell") == 0 ||
         strcmp(k, "open-file") == 0 ||
         strcmp(k, "open-dir") == 0 ||
         strcmp(k, "save-as") == 0 ||
         strcmp(k, "dir-create") == 0 ||
         strcmp(k, "dir-mkdir") == 0 ||
         strcmp(k, "dir-filter") == 0 ||
         strcmp(k, "dir-chmod") == 0 ||
         strcmp(k, "dir-link") == 0 ||
         strcmp(k, "code-prompt") == 0 ||
         strcmp(k, "code-steer") == 0 ||
         strcmp(k, "code-new") == 0 ||
         strcmp(k, "top-filter") == 0 ||
         strcmp(k, "process-signal") == 0 ||
         strcmp(k, "code-sessions-search") == 0 ||
         strcmp(k, "man-query") == 0 ||
         strcmp(k, "man-section") == 0 ||
         strcmp(k, "apt-search") == 0 ||
         strcmp(k, "search-query") == 0 ||
         strcmp(k, "search-path") == 0 ||
         strcmp(k, "vc-log-search") == 0 ||
         strcmp(k, "spell-check") == 0 ||
         strcmp(k, "option-edit") == 0;
}


/* Code agent prompt/steer panel follows the Code content bottom like Bred
 * (or pins to the pane bottom when the transcript scrolls); every other panel
 * prompt keeps the existing top-of-pane placement. */
int host_prompt_panel_bottom_kind(const Host *h) {
  const char *k;

  if (!h || !h->host_prompt_active)
    return 0;
  k = h->host_prompt_kind;
  return strcmp(k, "code-prompt") == 0 || strcmp(k, "code-steer") == 0;
}


static int host_prompt_panel_under_desired(const Host *h) {
  const char *k;

  if (!h)
    return 0;
  k = h->host_prompt_kind;
  if (strcmp(k, "open-file") == 0 || strcmp(k, "open-dir") == 0) {
    int is_dir = strcmp(k, "open-dir") == 0;
    int count = h->host_prompt_suggest_count;
    int rec = is_dir ? h->host_recent_dir_count : h->host_recent_file_count;

    if (count < 0)
      count = 0;
    if (rec > HOST_RECENT_CAP)
      rec = HOST_RECENT_CAP;
    if (rec < 0)
      rec = 0;
    return count + (rec > 0 ? 1 + (rec > 4 ? 4 : rec) : 0);
  }
  if (strcmp(k, "code-new") == 0 && h->host_prompt_mounts_active) {
    int count = h->host_prompt_mounts_count;

    if (count < 0)
      count = 0;
    return 1 + (count > 0 ? count : 1);
  }
  if (strcmp(k, "man-section") == 0) {
    int count = host_man_pick_count(h);

    if (count < 0)
      count = 0;
    if (count > 8)
      count = 8;
    return count;
  }
  return 0;
}


/* Multi-line editable prompts (Code Prompt/Steer and code-new mounts title
 * A-j/C-j newlines) grow the panel input area up to a bounded number of
 * rows; long logical lines soft-wrap at the input display width so prompt
 * text behaves like buffer text (display-only wrapping; stored text stays
 * unchanged). Single-row prompts still use the same layout for overlong text. */
#define HOST_PROMPT_INPUT_MAX_LINES 8

/* Return the next visual row of prompt text starting at byte pos. A visual
 * row ends at a newline or when the next glyph would exceed cols display
 * cells. *out_newline is 1 when the row ended at a newline (out_next points
 * past it); otherwise out_next is the start of the next wrapped row. Returns
 * 1 when another visual row follows, 0 when this was the last row. */
int host_prompt_wrap_next(const char *text, size_t len, size_t pos, int cols,
                          size_t *out_start, size_t *out_end, size_t *out_next,
                          int *out_newline) {
  size_t p;
  int col = 0;
  int nl = 0;

  if (!text)
    text = "";
  if (pos > len)
    pos = len;
  if (cols < 1)
    cols = 1;
  p = pos;
  while (p < len && text[p] != '\n') {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, len, p, &cp, &valid);
    int w;

    if (step < 1)
      step = 1;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (col > 0 && col + w > cols)
      break;
    if (col == 0 && w > cols) {
      p += step;
      break;
    }
    col += w;
    p += step;
  }
  if (out_start)
    *out_start = pos;
  if (out_end)
    *out_end = p;
  if (p < len && text[p] == '\n') {
    nl = 1;
    if (out_next)
      *out_next = p + 1;
  }
  else {
    if (out_next)
      *out_next = p;
  }
  if (out_newline)
    *out_newline = nl;
  return (nl || p < len) ? 1 : 0;
}

int host_prompt_visual_row_count(const char *text, size_t len, int cols) {
  size_t pos = 0;
  int rows = 0;

  if (!text)
    text = "";
  for (;;) {
    size_t start = 0;
    size_t end = 0;
    size_t next = 0;
    int nl = 0;
    int more;

    more = host_prompt_wrap_next(text, len, pos, cols, &start, &end, &next,
                                 &nl);
    rows++;
    if (!more)
      break;
    pos = next;
    if (rows > 100000)
      break;
  }
  if (rows < 1)
    rows = 1;
  return rows;
}

void host_prompt_visual_cursor(const char *text, size_t len, int cols,
                               size_t cursor, int *out_row, int *out_col) {
  size_t pos = 0;
  int row = 0;

  if (!text)
    text = "";
  if (cursor > len)
    cursor = len;
  if (cols < 1)
    cols = 1;
  for (;;) {
    size_t start = 0;
    size_t end = 0;
    size_t next = 0;
    int nl = 0;
    int more;

    more = host_prompt_wrap_next(text, len, pos, cols, &start, &end, &next,
                                 &nl);
    if (cursor < end || (cursor == end && (!more || nl))) {
      if (out_row)
        *out_row = row;
      if (out_col)
        *out_col = display_width_segment(text + start, cursor - start, NULL);
      return;
    }
    if (!more) {
      if (out_row)
        *out_row = row;
      if (out_col)
        *out_col = display_width_segment(text + start, end - start, NULL);
      return;
    }
    pos = next;
    row++;
  }
}

void host_prompt_visual_row_bounds(const char *text, size_t len, int cols,
                                   int target_row, size_t *out_start,
                                   size_t *out_end) {
  size_t pos = 0;
  int row = 0;

  if (!text)
    text = "";
  if (target_row < 0)
    target_row = 0;
  for (;;) {
    size_t start = 0;
    size_t end = 0;
    size_t next = 0;
    int nl = 0;
    int more;

    more = host_prompt_wrap_next(text, len, pos, cols, &start, &end, &next,
                                 &nl);
    if (row == target_row) {
      if (out_start)
        *out_start = start;
      if (out_end)
        *out_end = end;
      return;
    }
    if (!more) {
      if (out_start)
        *out_start = len;
      if (out_end)
        *out_end = len;
      return;
    }
    pos = next;
    row++;
  }
}

/* Compute the display columns available to the prompt text field for pane p
 * (or the local pane when p is NULL), matching the input geometry below. */
static int host_prompt_panel_cols_for(const Host *h, const ServicePane *p,
                                      int win_w) {
  int s;
  int margin;
  int pane_x0, pane_x1;
  int x0, x1;
  int input_x0, input_x1;
  int text_x0, text_x1;
  double cw;
  int cols;

  if (!h)
    return 1;
  s = h->scale > 0 ? h->scale : 1;
  margin = h->margin_px > 0 ? h->margin_px : 8 * s;
  if (win_w <= 0)
    win_w = h->width * s;
  if (win_w <= 0)
    return 1;
  if (p) {
    if (p->cols <= 0 || p->rows <= 0 || h->cell_w <= 0.0)
      return 1;
    pane_x0 = margin + (int)llround((double)p->x * h->cell_w);
    pane_x1 = margin +
              (int)llround((double)(p->x + p->cols) * h->cell_w);
    if (pane_x0 < 0)
      pane_x0 = 0;
    if (pane_x1 > win_w)
      pane_x1 = win_w;
    x0 = pane_x0 + s;
    x1 = pane_x1 - s;
    if (x1 <= x0) {
      x0 = pane_x0;
      x1 = pane_x1;
    }
  }
  else {
    pane_x0 = margin;
    if (pane_x0 < 0)
      pane_x0 = 0;
    pane_x1 = win_w - margin;
    if (pane_x1 <= pane_x0) {
      pane_x0 = 0;
      pane_x1 = win_w;
    }
    if (pane_x1 > win_w)
      pane_x1 = win_w;
    x0 = pane_x0;
    x1 = pane_x1;
  }
  if (x1 <= x0)
    return 1;
  input_x0 = x0 + 8 * s;
  input_x1 = x1 - 8 * s;
  if (input_x1 - input_x0 < 12 * s) {
    input_x0 = x0;
    input_x1 = x1;
  }
  text_x0 = input_x0 + 6 * s;
  text_x1 = input_x1 - 6 * s;
  if (text_x1 <= text_x0) {
    text_x0 = input_x0;
    text_x1 = input_x1;
  }
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  cols = (int)floor((double)(text_x1 - text_x0) / cw);
  if (cols < 1)
    cols = 1;
  return cols;
}

static int host_prompt_input_desired_rows(const Host *h, int cols) {
  int n;

  if (!h || !h->host_prompt_active || !h->host_prompt_text)
    return 1;
  n = host_prompt_visual_row_count(h->host_prompt_text,
                                   strlen(h->host_prompt_text), cols);
  if (n > HOST_PROMPT_INPUT_MAX_LINES)
    n = HOST_PROMPT_INPUT_MAX_LINES;
  if (n < 1)
    n = 1;
  return n;
}

/* Number of pane-local rows the prompt panel reserves above buffer content,
 * bounded so at least one buffer row stays visible (or one row on a one-row
 * pane). Returns 0 when no panel prompt owns the pane (or p is not the active
 * pane). */
int host_prompt_panel_shift_rows(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServicePane *ap = NULL;
  int avail;
  int max_panel;
  int max_under;
  int max_input;
  int input_lines;
  int under;
  int rows;
  int s;
  int cols;
  int win_w;

  if (!host_prompt_panel_kind(h))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v && v->n_panes > 0) {
      ap = service_active_pane(v);
      if (!p)
        p = ap;
      if (!p || !host_prompt_on_pane(h, p))
        return 0;
    }
    else if (p)
      return 0;
  }
  else if (p)
    return 0;
  avail = p ? host_pane_content_rows(h, p) : host_local_content_rows(h);
  if (avail < 1)
    avail = 1;
  max_panel = avail > 1 ? avail - 1 : 1;
  win_w = h->width > 0 ? h->width * s : 0;
  cols = host_prompt_panel_cols_for(h, p, win_w);
  input_lines = host_prompt_input_desired_rows(h, cols);
  max_input = max_panel > 1 ? max_panel - 1 : 1;
  if (input_lines > max_input)
    input_lines = max_input;
  if (input_lines < 1)
    input_lines = 1;
  max_under = max_panel > 1 + input_lines
                  ? max_panel - 1 - input_lines : 0;
  under = host_prompt_panel_under_desired(h);
  if (under > max_under)
    under = max_under;
  rows = 1 + input_lines + under;
  if (rows > max_panel)
    rows = max_panel;
  if (rows < 1)
    rows = 1;
  /* Top prompt panels replace the pane modeline row, so they consume one
   * fewer content-grid row than their total panel row count. Bottom Code
   * prompts overlay content rows directly and keep the full count. */
  if (!host_prompt_panel_bottom_kind(h) && rows > 0)
    rows -= 1;
  return rows;
}


static void host_prompt_panel_clean(const char *src, char *out, size_t cap) {
  size_t j = 0;

  if (!out || cap == 0)
    return;
  if (!src)
    src = "";
  while (*src && j + 1 < cap) {
    unsigned char c = (unsigned char)*src++;

    if (c < 0x20 || c == 0x7f)
      c = ' ';
    out[j++] = (char)c;
  }
  out[j] = '\0';
}


void host_prompt_panel_title_build(const Host *h, char *out,
                                   size_t cap) {
  char dir[240];
  const char *k;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  host_prompt_panel_clean(h->host_prompt_dir[0] ? h->host_prompt_dir : ".",
                          dir, sizeof(dir));
  if (!dir[0])
    snprintf(dir, sizeof(dir), "%s", ".");
  k = h->host_prompt_kind;
  if (strcmp(k, "compile") == 0)
    snprintf(out, cap, "Compile Command in %s", dir);
  else if (strcmp(k, "shell") == 0)
    snprintf(out, cap, "Shell Command in %s", dir);
  else if (strcmp(k, "open-file") == 0)
    snprintf(out, cap, "%s", "Open file");
  else if (strcmp(k, "open-dir") == 0)
    snprintf(out, cap, "%s", "Open directory");
  else if (strcmp(k, "save-as") == 0)
    snprintf(out, cap, "Save as");
  else if (strcmp(k, "dir-create") == 0)
    snprintf(out, cap, "Create file");
  else if (strcmp(k, "dir-mkdir") == 0)
    snprintf(out, cap, "Create directory");
  else if (strcmp(k, "dir-filter") == 0)
    snprintf(out, cap, "Filter directory");
  else if (strcmp(k, "dir-chmod") == 0)
    snprintf(out, cap, "Chmod");
  else if (strcmp(k, "dir-link") == 0)
    snprintf(out, cap, "Link");
  else if (strcmp(k, "code-prompt") == 0)
    snprintf(out, cap, "Code Prompt");
  else if (strcmp(k, "code-steer") == 0)
    snprintf(out, cap, "Code Steer");
  else if (strcmp(k, "code-new") == 0)
    snprintf(out, cap, "New Code Session");
  else if (strcmp(k, "top-filter") == 0)
    snprintf(out, cap, "Filter processes");
  else if (strcmp(k, "process-signal") == 0) {
    char target[256];

    host_prompt_panel_clean(h->host_prompt_target[0]
                                ? h->host_prompt_target : "selected process",
                            target, sizeof(target));
    snprintf(out, cap, "Send signal to %s?", target);
  }
  else if (strcmp(k, "code-sessions-search") == 0)
    snprintf(out, cap, "Search sessions");
  else if (strcmp(k, "man-query") == 0)
    snprintf(out, cap, "Man page");
  else if (strcmp(k, "man-section") == 0)
    snprintf(out, cap, "%s", h->man.pick_error[0]
                                 ? "Man section (invalid section)"
                                 : "Man section");
  else if (strcmp(k, "apt-search") == 0)
    snprintf(out, cap, "Search Apt");
  else if (strcmp(k, "search-query") == 0)
    host_search_title_text(h, out, cap);
  else if (strcmp(k, "search-path") == 0)
    snprintf(out, cap, "Search files in");
  else if (strcmp(k, "vc-log-search") == 0)
    snprintf(out, cap, "VC log search");
  else if (strcmp(k, "spell-check") == 0)
    snprintf(out, cap, "Check spelling of");
  else if (strcmp(k, "option-edit") == 0) {
    char target[256];
    const char *scope = h->options_edit_scope[0]
                            ? h->options_edit_scope : "profile";

    host_prompt_panel_clean(h->host_prompt_target[0]
                                ? h->host_prompt_target : "option",
                            target, sizeof(target));
    snprintf(out, cap, "Edit option: %s (%s)", target, scope);
  }
  else
    host_prompt_panel_clean(k, out, cap);
}


static void host_prompt_panel_icon_build(const Host *h, int *kind,
                                         char *name, size_t cap) {
  const char *k = h ? h->host_prompt_kind : "";
  const char *ic = "text";
  int ik = HOST_MODE_ICON_TEXT;

  if (strcmp(k, "compile") == 0) {
    ik = HOST_MODE_ICON_SHELL;
    ic = "compile";
  }
  else if (strcmp(k, "shell") == 0) {
    ik = HOST_MODE_ICON_SHELL;
    ic = "shell";
  }
  else if (strcmp(k, "open-dir") == 0 || strcmp(k, "dir-filter") == 0 ||
           strcmp(k, "dir-create") == 0 || strcmp(k, "dir-mkdir") == 0 ||
           strcmp(k, "dir-chmod") == 0 || strcmp(k, "dir-link") == 0) {
    ik = HOST_MODE_ICON_DIR;
    ic = "dir";
  }
  else if (strcmp(k, "code-prompt") == 0 || strcmp(k, "code-steer") == 0 ||
           strcmp(k, "code-new") == 0) {
    ik = HOST_MODE_ICON_ROBOT;
    ic = "robot";
  }
  if (kind)
    *kind = ik;
  if (name && cap > 0)
    snprintf(name, cap, "%s", ic);
}


int host_prompt_panel_geom_for_pane(Host *h, const ServicePane *p,
                                    int win_w, int win_h,
                                    HostPromptPanelGeom *g) {
  const ServiceView *v = NULL;
  int s;
  int line_h;
  int margin;
  int pane_x0, pane_y0, pane_x1, pane_y1;
  int x0, x1, y_start, y_limit;
  int rows;
  int panel_h;
  int header_h;
  int top_extra;
  int header_rows, input_rows, under_rows;
  int shift_rows;
  int avail;
  int i;
  int wrap_cols = 0;

  if (!h || !g || !host_prompt_panel_kind(h))
    return 0;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v && v->n_panes > 0) {
      if (!p || !host_prompt_on_pane(h, p))
        return 0;
    }
    else if (p)
      return 0;
  }
  else if (p)
    return 0;
  if (win_w <= 0)
    win_w = h->width * (h->scale > 0 ? h->scale : 1);
  if (win_h <= 0)
    win_h = h->status_top > 0 ? h->status_top : h->height;
  if (win_w <= 0 || win_h <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  line_h = h->line_h > 0 ? h->line_h : 1;
  margin = h->margin_px > 0 ? h->margin_px : 8 * s;
  memset(g, 0, sizeof(*g));
  g->pane_index = -1;
  g->under_rec_selected = -1;
  if (h->svc) {
    v = service_client_view(h->svc);
  }
  if (p) {
    if (p->cols <= 0 || p->rows <= 0 || h->cell_w <= 0.0)
      return 0;
    pane_x0 = margin + (int)llround((double)p->x * h->cell_w);
    pane_x1 = margin +
              (int)llround((double)(p->x + p->cols) * h->cell_w);
    pane_y0 = h->content_top + p->y * line_h;
    pane_y1 = h->content_top + (p->y + p->rows) * line_h;
    if (pane_x0 < 0)
      pane_x0 = 0;
    if (pane_x1 > win_w)
      pane_x1 = win_w;
    if (pane_y0 < h->content_top)
      pane_y0 = h->content_top;
    if (pane_y1 > h->status_top)
      pane_y1 = h->status_top;
    if (pane_y1 > win_h)
      pane_y1 = win_h;
    x0 = pane_x0 + s;
    x1 = pane_x1 - s;
    if (x1 <= x0) {
      x0 = pane_x0;
      x1 = pane_x1;
    }
    y_start = pane_y0;
    if (y_start > pane_y1)
      y_start = pane_y1;
    y_limit = pane_y1;
    if (v) {
      for (i = 0; i < v->n_panes; i++) {
        if (&v->panes[i] == p) {
          g->pane_index = i;
          break;
        }
      }
    }
  }
  else {
    if (h->svc) {
      v = service_client_view(h->svc);
      if (v && v->n_panes > 0)
        return 0;
    }
    pane_x0 = margin;
    pane_y0 = h->content_top;
    if (pane_x0 < 0)
      pane_x0 = 0;
    pane_x1 = win_w - margin;
    if (pane_x1 <= pane_x0) {
      pane_x0 = 0;
      pane_x1 = win_w;
    }
    if (pane_x1 > win_w)
      pane_x1 = win_w;
    pane_y1 = (h->status_top > 0 && h->status_top < win_h) ? h->status_top
                                                           : win_h;
    if (pane_y0 < 0)
      pane_y0 = 0;
    x0 = pane_x0;
    x1 = pane_x1;
    y_start = pane_y0;
    if (y_start < pane_y0)
      y_start = pane_y0;
    if (y_start > pane_y1)
      y_start = pane_y1;
    y_limit = pane_y1;
  }
  if (x1 <= x0 || y_limit <= y_start)
    return 0;
  shift_rows = host_prompt_panel_shift_rows(h, p);
  rows = shift_rows + (host_prompt_panel_bottom_kind(h) ? 0 : 1);
  if (rows < 1)
    return 0;
  top_extra = (!host_prompt_panel_bottom_kind(h) && rows >= 2)
                  ? HOST_MODELINE_EXTRA_Y * s : 0;
  panel_h = rows * line_h + top_extra;
  header_h = line_h + (!host_prompt_panel_bottom_kind(h) ? top_extra : 0);
  g->pane_x0 = pane_x0;
  g->pane_y0 = pane_y0;
  g->pane_x1 = pane_x1;
  g->pane_y1 = pane_y1;
  g->x0 = x0;
  g->x1 = x1;
  avail = p ? host_pane_content_rows(h, p) : host_local_content_rows(h);
  if (avail < 1)
    avail = 1;
  g->content_rows = avail - shift_rows;
  if (g->content_rows < 1)
    g->content_rows = 1;
  if (host_prompt_panel_bottom_kind(h)) {
    int anchor_y0 = y_limit - panel_h;
    const ServiceViewEntry *code_ae = NULL;

    if (p && p->view && v)
      code_ae = service_view_find_entry(v, p->view);
    g->bottom_anchor = 1;
    g->anchor_rows = 0;
    /* Bred .code-prompt-w follows .code-w in the flex column: when the Code
     * transcript fits, the prompt sits directly under the last content row
     * (including the under-bar status row), not pinned to the pane bottom.
     * Once the transcript fills the available content rows the prompt stays
     * pinned at the pane bottom while the transcript scrolls above it. */
    if (code_ae && host_entry_is_code(code_ae)) {
      int total = service_entry_line_count(code_ae);

      if (total > 0 && total <= g->content_rows) {
        int content_top = pane_y0 + line_h;

        if (content_top > y_limit)
          content_top = y_limit;
        anchor_y0 = content_top + total * line_h;
        if (anchor_y0 + panel_h > y_limit)
          anchor_y0 = y_limit - panel_h;
        if (anchor_y0 < y_start)
          anchor_y0 = y_start;
        g->bottom_anchor = 2;
        g->anchor_rows = total;
      }
    }
    g->y0 = anchor_y0;
    g->y1 = g->y0 + panel_h;
    if (g->y1 > y_limit)
      g->y1 = y_limit;
  }
  else {
    g->y0 = y_start;
    g->y1 = y_start + panel_h;
    if (g->y1 > y_limit)
      g->y1 = y_limit;
  }
  g->line_h = line_h;
  if (host_prompt_panel_bottom_kind(h)) {
    g->content_shift_rows = 0;
    g->content_shift = 0;
    g->inset_rows = shift_rows;
    g->content_y0 = pane_y0 + line_h;
    if (g->content_y0 > y_limit)
      g->content_y0 = y_limit;
  }
  else {
    g->content_shift_rows = shift_rows;
    g->content_shift = shift_rows * line_h;
    g->content_y0 = g->y1;
    if (g->content_y0 > y_limit)
      g->content_y0 = y_limit;
  }
  header_rows = rows >= 2 ? 1 : 0;
  wrap_cols = host_prompt_panel_cols_for(h, p, win_w);
  input_rows = host_prompt_input_desired_rows(h, wrap_cols);
  if (header_rows + input_rows > rows)
    input_rows = rows - header_rows;
  if (input_rows < 0)
    input_rows = 0;
  if (header_rows == 0 && input_rows == 0 && rows > 0)
    input_rows = rows;
  under_rows = rows - header_rows - input_rows;
  if (under_rows < 0)
    under_rows = 0;
  g->header_rows = header_rows;
  g->input_rows = input_rows;
  g->under_rows = under_rows;
  g->header_y0 = g->y0;
  g->header_y1 = g->y0 + (header_rows ? header_h : 0);
  if (g->header_y1 > g->y1)
    g->header_y1 = g->y1;
  g->input_y0 = g->header_y1;
  g->input_y1 = g->input_y0 + input_rows * line_h;
  if (g->input_y1 > g->y1)
    g->input_y1 = g->y1;
  g->under_y0 = g->input_y1;
  g->under_y1 = g->y1;
  /* Inset the input field inside the pane-width panel (Bred-style outer
   * padding around the text field). Narrow/tiny panes collapse the padding
   * instead of crushing the editable area. */
  {
    int input_pad = 8 * s;

    g->input_x0 = g->x0 + input_pad;
    g->input_x1 = g->x1 - input_pad;
    if (g->input_x1 - g->input_x0 < 12 * s) {
      g->input_x0 = g->x0;
      g->input_x1 = g->x1;
    }
  }
  g->input_text_x0 = g->input_x0 + 6 * s;
  g->input_text_x1 = g->input_x1 - 6 * s;
  if (g->input_text_x1 <= g->input_text_x0) {
    g->input_text_x0 = g->input_x0;
    g->input_text_x1 = g->input_x1;
  }
  g->font_px = (h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  g->header_font_px = g->font_px;
  snprintf(g->pane, sizeof(g->pane), "%s",
           p && p->id ? p->id : (p ? "" : ""));
  snprintf(g->kind, sizeof(g->kind), "%s", h->host_prompt_kind);
  host_prompt_panel_title_build(h, g->title, sizeof(g->title));
  host_prompt_panel_icon_build(h, &g->icon_kind, g->icon_name,
                               sizeof(g->icon_name));
  if (header_rows) {
    int icon_h = g->header_y1 - g->header_y0;
    int top_panel = !host_prompt_panel_bottom_kind(h);
    int focus_top = top_panel ? host_pane_focus_top_height(h) : 0;
    int content_y0;
    int content_h;

    if (focus_top > icon_h)
      focus_top = icon_h;
    content_y0 = g->header_y0 + focus_top;
    content_h = icon_h - focus_top;
    if (top_panel) {
      g->icon_w = h->line_h - 6 * s;
      if (g->icon_w < 6)
        g->icon_w = 6 > icon_h ? icon_h : 6;
    }
    else {
      g->icon_w = icon_h - 4 * s;
      if (g->icon_w < 6)
        g->icon_w = icon_h > 6 ? icon_h : 6;
    }
    if (g->icon_w > content_h)
      g->icon_w = content_h > 0 ? content_h : 1;
    if (g->icon_w > icon_h)
      g->icon_w = icon_h;
    g->icon_h = g->icon_w;
    g->icon_x = g->x0 + 6 * s;
    g->icon_y = content_y0 +
                (content_h > g->icon_h ? (content_h - g->icon_h) / 2 : 0);
    if (g->icon_x + g->icon_w > g->x1)
      g->icon_w = g->x1 > g->icon_x ? g->x1 - g->icon_x : 0;
    g->text_x = g->icon_x + g->icon_w + 5 * s;
    if (g->text_x < g->icon_x)
      g->text_x = g->icon_x;
    g->text_x1 = g->x1 - 6 * s;
    if (g->text_x1 <= g->text_x)
      g->text_x1 = g->x1;
  }
  if (input_rows) {
    const char *text = h->host_prompt_text;
    double cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
    size_t tlen = strlen(text);
    size_t cursor = h->host_prompt_cursor <= tlen ? h->host_prompt_cursor
                                                  : tlen;
    int cursor_row = 0;
    int cursor_col = 0;
    int total_rows = host_prompt_visual_row_count(text, tlen, wrap_cols);
    int max_scroll = total_rows - input_rows;
    int input_scroll_line = h->host_prompt_scroll_line;
    int cx;

    host_prompt_visual_cursor(text, tlen, wrap_cols, cursor, &cursor_row,
                              &cursor_col);
    if (max_scroll < 0)
      max_scroll = 0;
    if (input_scroll_line < 0)
      input_scroll_line = 0;
    if (input_scroll_line > max_scroll)
      input_scroll_line = max_scroll;
    if (input_rows > 0) {
      if (cursor_row < input_scroll_line)
        input_scroll_line = cursor_row;
      if (cursor_row >= input_scroll_line + input_rows)
        input_scroll_line = cursor_row - input_rows + 1;
    }
    if (input_scroll_line < 0)
      input_scroll_line = 0;
    if (input_scroll_line > max_scroll)
      input_scroll_line = max_scroll;
    h->host_prompt_scroll_line = input_scroll_line;
    g->input_cols = wrap_cols;
    g->cursor_col = cursor_col;
    g->scroll_col = 0;
    g->input_line = cursor_row;
    g->input_scroll_line = input_scroll_line;
    g->input_wrap_rows = total_rows;
    cx = g->input_text_x0 + (int)llround((double)cursor_col * cw);
    if (cx < g->input_text_x0)
      cx = g->input_text_x0;
    if (cx + 2 * s > g->input_x1 - 2 * s)
      cx = g->input_x1 - 2 * s - 2 * s;
    if (cx < g->input_x0 + 2 * s)
      cx = g->input_x0 + 2 * s;
    if (cx > g->input_x1 - 2 * s)
      cx = g->input_x1 > 2 * s ? g->input_x1 - 2 * s : g->input_x0;
    g->cursor_x = cx;
    g->cursor_visible = (cursor_row >= input_scroll_line &&
                         cursor_row < input_scroll_line + input_rows) ? 1 : 0;
  }
  if (under_rows > 0) {
    if (strcmp(h->host_prompt_kind, "open-file") == 0 ||
        strcmp(h->host_prompt_kind, "open-dir") == 0) {
      int is_dir = strcmp(h->host_prompt_kind, "open-dir") == 0;
      int count = h->host_prompt_suggest_count;
      int rec = is_dir ? h->host_recent_dir_count
                       : h->host_recent_file_count;
      int rec_sel = h->host_prompt_recent_cursor;
      int sel = -1;
      int top = 0;
      int shown = 0;
      int rec_shown = 0;
      int rec_top = 0;
      int rec_y = 0;

      if (count < 0)
        count = 0;
      if (rec > HOST_RECENT_CAP)
        rec = HOST_RECENT_CAP;
      if (rec < 0)
        rec = 0;
      if (rec <= 0 || rec_sel < 0)
        rec_sel = -1;
      else if (rec_sel >= rec)
        rec_sel = rec - 1;
      if (rec_sel >= 0) {
        /* Recent row selected: reserve the Recent block (header + up to four
         * rows, or just the selected row in a one-row strip) and show the tail
         * of the suggestion list above it. Recent rows scroll to keep the
         * selected entry visible. */
        int window = rec > 4 ? 4 : rec;
        int header = under_rows >= 2 ? 1 : 0;
        int entry_rows = header ? under_rows - 1 : 1;

        if (entry_rows > window)
          entry_rows = window;
        if (entry_rows > rec)
          entry_rows = rec;
        if (entry_rows < 1)
          entry_rows = 1;
        rec_top = rec_sel >= entry_rows ? rec_sel - entry_rows + 1 : 0;
        if (rec_top > rec - entry_rows)
          rec_top = rec - entry_rows;
        if (rec_top < 0)
          rec_top = 0;
        rec_shown = entry_rows;
        shown = under_rows - rec_shown - header;
        if (shown < 0)
          shown = 0;
        if (shown > count)
          shown = count;
        top = count - shown;
        if (top < 0)
          top = 0;
        rec_y = shown;
      }
      else {
        if (h->host_prompt_cycle_active)
          sel = h->host_prompt_suggest_selected;
        if (sel >= 0 && sel < count) {
          if (under_rows > 1 && sel >= under_rows - 1)
            top = sel - (under_rows - 1) + 1;
          else if (under_rows == 1)
            top = sel;
          if (top < 0)
            top = 0;
          if (top >= count)
            top = count > 0 ? count - 1 : 0;
        }
        shown = count - top;
        if (shown < 0)
          shown = 0;
        if (shown > under_rows)
          shown = under_rows;
        rec_y = shown;
        if (rec > 0 && under_rows - shown > 1) {
          rec_shown = rec > 4 ? 4 : rec;
          if (rec_shown > under_rows - shown - 1)
            rec_shown = under_rows - shown - 1;
        }
      }
      g->under_kind = 1;
      g->under_count = count;
      g->under_selected = sel;
      g->under_top = top;
      g->under_visible = shown;
      g->under_rec_count = rec;
      g->under_rec_shown = rec_shown;
      g->under_rec_y = rec_y;
      g->under_rec_top = rec_top;
      g->under_rec_selected = rec_sel;
    }
    else if (strcmp(h->host_prompt_kind, "code-new") == 0 &&
             h->host_prompt_mounts_active) {
      int count = h->host_prompt_mounts_count;
      int list_rows = under_rows > 0 ? under_rows - 1 : 0;
      int scroll = h->host_prompt_mounts_scroll;
      int cursor = h->host_prompt_mounts_cursor;

      if (count < 0)
        count = 0;
      if (list_rows > 0 && count > 0) {
        if (cursor < scroll)
          scroll = cursor;
        if (cursor >= scroll + list_rows)
          scroll = cursor - list_rows + 1;
        if (scroll < 0)
          scroll = 0;
        if (scroll > count - 1)
          scroll = count - 1;
      }
      else if (count <= 0)
        scroll = 0;
      h->host_prompt_mounts_scroll = scroll;
      g->under_kind = 2;
      g->under_count = count;
      g->under_top = scroll;
      g->under_visible = count > 0 ? list_rows : 1;
      g->under_all_count = count;
    }
    else if (strcmp(h->host_prompt_kind, "man-section") == 0) {
      int count = host_man_pick_count(h);
      int sel = host_man_pick_selected(h);
      int top;
      int visible;

      if (count < 0)
        count = 0;
      top = host_man_pick_top(h, under_rows);
      visible = count - top;
      if (visible < 0)
        visible = 0;
      if (visible > under_rows)
        visible = under_rows;
      g->under_kind = 3;
      g->under_count = count;
      g->under_top = top;
      g->under_selected = sel;
      g->under_visible = visible;
      g->under_all_count = count;
    }
  }
  g->valid = 1;
  return 1;
}


int host_prompt_panel_geom(Host *h, int win_w, int win_h,
                           HostPromptPanelGeom *g) {
  const ServicePane *p = NULL;

  if (h && h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      p = service_active_pane(v);
  }
  return host_prompt_panel_geom_for_pane(h, p, win_w, win_h, g);
}


int host_prompt_band_geom(Host *h, int win_w, HostPromptBandGeom *g) {
  HostExecuteGeom eg;
  int line_h;

  if (!host_prompt_inline_goto_line(h) || !g)
    return 0;
  if (!host_execute_geom(h, win_w, &eg))
    return 0;
  line_h = h->line_h > 0 ? h->line_h : 1;
  memset(g, 0, sizeof(*g));
  g->x0 = eg.x0;
  g->x1 = eg.x1;
  g->y0 = eg.y0;
  g->y1 = eg.y0 + line_h;
  if (g->y1 > eg.y1)
    g->y1 = eg.y1;
  snprintf(g->pane, sizeof(g->pane), "%s", eg.pane);
  if (g->x1 <= g->x0 || g->y1 <= g->y0)
    return 0;
  return 1;
}


int host_execute_scroll_by(Host *h, int delta, const char *source) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int n;
  int before;
  int next;

  (void)source;
  if (!h || !host_prompt_is_execute_picker(h) || delta == 0)
    return 0;
  n = host_picker_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  if (n <= 0)
    return 0;
  before = host_execute_selection_clamp(h, n);
  next = before + delta;
  if (next < 0)
    next = 0;
  if (next >= n)
    next = n - 1;
  if (next == before)
    return 0;
  h->host_execute_selection = next;
  host_execute_overlay_log(h, "select");
  h->redraw_needed = 1;
  return 1;
}


/* Hit-test the pane-local execute overlay. Returns 1 when the point is inside
 * its clipped content rectangle and sets *out_index to the clicked result row,
 * or -1 for the blank area. Results start at row 0 (no reserved needle row).
 * Returns 0 outside the rectangle. */
int host_execute_hit_at(Host *h, double lx, double ly,
                               int *out_index) {
  HostExecuteGeom g;
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int s;
  int bx;
  int by;
  int row_h;
  int n;
  int sel;
  int max_rows;
  int top;
  int line;
  int index;

  if (out_index)
    *out_index = -1;
  if (!h || !host_prompt_is_execute_picker(h))
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  if (!host_execute_geom(h, h->width * s, &g))
    return 0;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (bx < g.x0 || bx >= g.x1 || by < g.y0 || by >= g.y1)
    return 0;
  row_h = h->line_h > 0 ? h->line_h : 1;
  line = (by - g.y0) / row_h;
  n = host_picker_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  sel = host_execute_selection_clamp(h, n);
  max_rows = (g.y1 - g.y0) / row_h;
  if (max_rows < 1)
    max_rows = 1;
  top = sel >= max_rows ? sel - max_rows + 1 : 0;
  if (top < 0)
    top = 0;
  if (line < 0 || line >= max_rows)
    return 1;
  index = top + line;
  if (out_index && index >= 0 && index < n)
    *out_index = index;
  return 1;
}


int host_execute_hover_command(Host *h, double lx, double ly, char *out,
                               size_t cap) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int idx = -1;
  int n;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0 || !host_prompt_is_execute_picker(h))
    return 0;
  if (!host_execute_hit_at(h, lx, ly, &idx) || idx < 0)
    return 0;
  n = host_picker_filter(h, h->host_prompt_text, list,
                         HOST_COMMAND_PICKER_MAX);
  if (idx < 0 || idx >= n || !list[idx] || !list[idx]->name)
    return 0;
  snprintf(out, cap, "%s", list[idx]->name);
  return out[0] ? 1 : 0;
}

int host_entry_is_dir(const ServiceViewEntry *e) {
  return e && e->surface && strcmp(e->surface, "dir") == 0;
}


int host_entry_is_code(const ServiceViewEntry *e) {
  return e && e->kind && strcmp(e->kind, "external-stream") == 0;
}

int host_code_entry_model_switchable(const ServiceViewEntry *e) {
  if (!host_entry_is_code(e))
    return 0;
  if (e->lane && strcmp(e->lane, "subagent") == 0)
    return 0;
  if (e->surface && strcmp(e->surface, "code-subagent") == 0)
    return 0;
  return 1;
}

int host_entry_is_code_new(const ServiceViewEntry *e) {
  return e && e->has_builtin && e->builtin_surface &&
         strcmp(e->builtin_surface, "code-new") == 0;
}

int host_entry_is_code_overview(const ServiceViewEntry *e) {
  return e && e->has_builtin && e->builtin_surface &&
         strcmp(e->builtin_surface, "attention") == 0;
}

int host_code_thinking_mode_from_name_public(const char *name) {
  if (name && strcmp(name, "full") == 0)
    return 1;
  if (name && strcmp(name, "zen") == 0)
    return 2;
  return 0;
}

int host_code_new_thinking_mode_for_entry(const Host *h,
                                          const ServiceViewEntry *e) {
  if (e && e->builtin_thinking && e->builtin_thinking[0])
    return host_code_thinking_mode_from_name_public(e->builtin_thinking);
  if (h && e && e->id && h->code_new_view[0] &&
      strcmp(h->code_new_view, e->id) == 0 && h->code_new_editing)
    return h->code_new_thinking_mode;
  return 0;
}

void host_code_new_entry_agent(const Host *h, const ServiceViewEntry *e,
                               char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  if (e && e->builtin_agent && e->builtin_agent[0]) {
    snprintf(out, cap, "%s", e->builtin_agent);
    return;
  }
  if (h && e && e->id && h->code_new_view[0] &&
      strcmp(h->code_new_view, e->id) == 0 && h->code_new_agent[0]) {
    snprintf(out, cap, "%s", h->code_new_agent);
    return;
  }
  snprintf(out, cap, "%s", host_code_new_session_agent(h));
}

int host_code_new_update_control(Host *h, const ServiceViewEntry *e,
                                 const char *field, const char *value,
                                 const char *source) {
  char esc_v[256];
  char esc_id[256];
  char view_id[96];
  char fields[1024];
  int ok;

  if (!h || !h->svc || !e || !e->id || !field || !value)
    return 0;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(view_id, esc_id, sizeof(esc_id)) != 0 ||
      json_escape_string(value, esc_v, sizeof(esc_v)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"update\",\"surface\":\"code-new\","
           "\"view\":\"%s\",\"%s\":\"%s\"",
           esc_id, field, esc_v);
  ok = host_send_window_request(h, "builtin", fields);
  if (!ok || !service_client_last_ok(h->svc)) {
    printf("info code_new action=control ok=0 view=%s field=%s source=%s "
           "code=%s\n", esc_id, field, source ? source : "",
           service_client_last_code(h->svc));
    fflush(stdout);
    return 0;
  }
  if (h->code_new_editing && h->code_new_view[0] &&
      strcmp(h->code_new_view, view_id) == 0) {
    if (strcmp(field, "agent") == 0)
      snprintf(h->code_new_agent, sizeof(h->code_new_agent), "%s", value);
    else if (strcmp(field, "thinking") == 0)
      h->code_new_thinking_mode =
          host_code_thinking_mode_from_name_public(value);
  }
  h->redraw_needed = 1;
  return 1;
}

void host_code_new_entry_model(const Host *h, const ServiceViewEntry *e,
                               char *provider, size_t pcap, char *model,
                               size_t mcap, char *variant, size_t vcap) {
  const char *p = "";
  const char *m = "";
  const char *v = "";

  if (provider && pcap)
    provider[0] = '\0';
  if (model && mcap)
    model[0] = '\0';
  if (variant && vcap)
    variant[0] = '\0';
  if (h && e && e->id && h->code_new_editing && h->code_new_model[0] &&
      h->code_new_view[0] && strcmp(h->code_new_view, e->id) == 0) {
    p = h->code_new_provider;
    m = h->code_new_model;
    v = h->code_new_variant;
  }
  else if (e && e->builtin_model && e->builtin_model[0]) {
    p = e->builtin_provider ? e->builtin_provider : "";
    m = e->builtin_model;
    v = e->builtin_variant ? e->builtin_variant : "";
  }
  if (!m[0]) {
    p = h ? h->code_default_provider : "";
    m = h ? h->code_default_model : "";
    v = h ? h->code_default_variant : "";
  }
  if (provider && pcap)
    snprintf(provider, pcap, "%s", p ? p : "");
  if (model && mcap)
    snprintf(model, mcap, "%s", m ? m : "");
  if (variant && vcap)
    snprintf(variant, vcap, "%s", v ? v : "");
}

int host_code_new_update_model(Host *h, const ServiceViewEntry *e,
                               const char *provider, const char *model,
                               const char *variant, const char *source) {
  char esc_id[256];
  char esc_p[256];
  char esc_m[256];
  char esc_v[128];
  char view_id[96];
  char fields[2048];
  int ok;

  if (!h || !h->svc || !e || !e->id || !model)
    return 0;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(view_id, esc_id, sizeof(esc_id)) != 0 ||
      json_escape_string(provider ? provider : "", esc_p, sizeof(esc_p)) != 0 ||
      json_escape_string(model, esc_m, sizeof(esc_m)) != 0 ||
      json_escape_string(variant ? variant : "", esc_v, sizeof(esc_v)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"update\",\"surface\":\"code-new\","
           "\"view\":\"%s\",\"provider\":\"%s\",\"model\":\"%s\","
           "\"variant\":\"%s\"",
           esc_id, esc_p, esc_m, esc_v);
  ok = host_send_window_request(h, "builtin", fields);
  if (!ok || !service_client_last_ok(h->svc)) {
    printf("info code_new action=model ok=0 view=%s provider=%s model=%s "
           "variant=%s source=%s code=%s\n",
           esc_id, esc_p, esc_m, esc_v, source ? source : "",
           service_client_last_code(h->svc));
    fflush(stdout);
    return 0;
  }
  if (h->code_new_editing && h->code_new_view[0] &&
      strcmp(h->code_new_view, view_id) == 0) {
    snprintf(h->code_new_provider, sizeof(h->code_new_provider), "%s",
             provider ? provider : "");
    snprintf(h->code_new_model, sizeof(h->code_new_model), "%s", model);
    snprintf(h->code_new_variant, sizeof(h->code_new_variant), "%s",
             variant ? variant : "");
  }
  printf("info code_new action=model ok=1 view=%s provider=%s model=%s "
         "variant=%s source=%s\n",
         esc_id, esc_p, esc_m, esc_v, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_code_set_thinking_for_entry(Host *h, const ServiceViewEntry *e,
                                     int mode, const char *source) {
  const char *name;
  char session[160];
  char view_id[96];
  int i;

  if (!h || !h->svc || !e || !host_entry_is_code(e) || !e->session_id ||
      !e->session_id[0])
    return 0;
  snprintf(session, sizeof(session), "%s", e->session_id);
  snprintf(view_id, sizeof(view_id), "%s", e->id ? e->id : "");
  name = host_code_thinking_mode_name(mode);
  host_code_thinking_set(h, view_id, mode);
  for (i = 0; i < 2; i++) {
    char fields[1024];
    const char *use = i == 0 ? session : view_id;
    char esc[320];

    if (json_escape_string(use ? use : "", esc, sizeof(esc)) != 0)
      continue;
    if (i == 0)
      snprintf(fields, sizeof(fields),
               "\"action\":\"thinking\",\"session\":\"%s\","
               "\"mode\":\"%s\"", esc, name);
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"thinking\",\"view\":\"%s\","
               "\"mode\":\"%s\"", esc, name);
    if (host_send_window_request(h, "code-config", fields) &&
        service_client_last_ok(h->svc)) {
      printf("info host_code_thinking action=set mode=%s source=%s "
             "session=%s view=%s code_new=1\n", name,
             source ? source : "code-new", session, view_id);
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
  }
  printf("info host_code_thinking action=set mode=%s source=%s session=%s "
         "view=%s code_new=1 ok=0\n", name, source ? source : "code-new",
         session, view_id);
  fflush(stdout);
  return 0;
}

void host_code_model_label_for_entry(const Host *h,
                                     const ServiceViewEntry *e, char *out,
                                     size_t cap) {
  char provider[HOST_CODE_ID_CAP];
  char model[HOST_CODE_ID_CAP];
  char variant[64];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  provider[0] = model[0] = variant[0] = '\0';
  if (e && host_entry_is_code(e)) {
    snprintf(provider, sizeof(provider), "%s",
             e->provider ? e->provider : "");
    snprintf(model, sizeof(model), "%s", e->model ? e->model : "");
    snprintf(variant, sizeof(variant), "%s",
             e->variant ? e->variant : "");
  }
  else if (e && host_entry_is_code_new(e)) {
    host_code_new_entry_model(h, e, provider, sizeof(provider), model,
                              sizeof(model), variant, sizeof(variant));
  }
  if (!model[0]) {
    snprintf(provider, sizeof(provider), "%s",
             h ? h->code_default_provider : "");
    snprintf(model, sizeof(model), "%s", h ? h->code_default_model : "");
    snprintf(variant, sizeof(variant), "%s",
             h ? h->code_default_variant : "");
  }
  if (!model[0]) {
    snprintf(out, cap, "%s", "No model selected");
    return;
  }
  if (provider[0] && strcmp(provider, "default") != 0)
    snprintf(out, cap, "%s/%s", provider, model);
  else
    snprintf(out, cap, "%s", model);
  if (variant[0] && strcmp(variant, "default") != 0) {
    size_t used = strlen(out);

    if (used + 2 < cap)
      snprintf(out + used, cap - used, ":%s", variant);
  }
}

void host_code_model_label_for_prompt(const Host *h, char *out, size_t cap) {
  const ServiceView *v;
  const ServiceViewEntry *e = NULL;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v) {
      if (h->host_prompt_kind[0] &&
          (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
           strcmp(h->host_prompt_kind, "code-steer") == 0)) {
        if (h->host_prompt_view[0])
          e = service_view_find_entry(v, h->host_prompt_view);
        if (!e && h->host_prompt_session[0]) {
          int i;

          for (i = 0; i < v->n_entries; i++) {
            if (v->entries[i].session_id &&
                strcmp(v->entries[i].session_id,
                       h->host_prompt_session) == 0) {
              e = &v->entries[i];
              break;
            }
          }
        }
      }
      if (!e)
        e = service_active_entry(v);
    }
  }
  host_code_model_label_for_entry(h, e, out, cap);
}


int host_code_prompt_enter_geom(const Host *h, const HostPromptPanelGeom *g,
                                HostPromptMetaGeom *out) {
  char model[256];
  const char *enter = "\xe2\x86\xb5";
  int s;
  int meta_cols;
  int enter_cols;
  int need_cols;
  int title_cols;
  int right_x;
  double cw;

  if (!out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (!h || !g || !g->header_rows || !g->kind[0])
    return 0;
  if (strcmp(g->kind, "code-prompt") != 0 &&
      strcmp(g->kind, "code-steer") != 0)
    return 0;
  if (h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  cw = h->cell_w;
  host_code_model_label_for_prompt(h, model, sizeof(model));
  meta_cols = model[0] ? display_width_segment(model, strlen(model), NULL) : 0;
  enter_cols = display_width_segment(enter, strlen(enter), NULL);
  need_cols = meta_cols + (meta_cols > 0 ? 2 : 0) + enter_cols;
  title_cols = g->title[0]
                   ? display_width_segment(g->title, strlen(g->title), NULL)
                   : 0;
  right_x = g->x1 - 6 * s;
  if (need_cols <= 0)
    return 0;
  if (!(right_x - (int)llround((double)need_cols * cw) >
        g->text_x + (int)llround((double)title_cols * cw) + 4 * s))
    return 0;
  snprintf(out->model, sizeof(out->model), "%s", model);
  out->model_x = (double)right_x - (double)need_cols * cw;
  out->model_w = (double)meta_cols * cw;
  out->enter_x = (double)right_x - (double)enter_cols * cw;
  out->enter_w = (double)enter_cols * cw;
  out->row_y0 = g->header_y0;
  out->row_y1 = g->header_y1;
  out->present = 1;
  return 1;
}


int host_code_new_prompt_meta_layout(const Host *h, const ServiceViewEntry *e,
                                     int x0, int x1, int y,
                                     HostPromptMetaGeom *out) {
  char model[256];
  const char *enter = "\xe2\x86\xb5";
  int s;
  int meta_cols;
  int enter_cols;
  int total_cols;
  int right;
  double cw;

  if (!out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (!h || h->cell_w <= 0.0 || h->line_h <= 0)
    return 0;
  host_code_model_label_for_entry(h, e, model, sizeof(model));
  if (!model[0])
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  cw = h->cell_w;
  meta_cols = display_width_segment(model, strlen(model), NULL);
  enter_cols = display_width_segment(enter, strlen(enter), NULL);
  total_cols = meta_cols + 2 + enter_cols;
  right = x1 - 4 * s;
  if (right - (int)llround((double)total_cols * cw) < x0 + 4 * s)
    return 0;
  snprintf(out->model, sizeof(out->model), "%s", model);
  out->model_x = (double)right - (double)total_cols * cw;
  out->model_w = (double)meta_cols * cw;
  out->enter_x = (double)right - (double)enter_cols * cw;
  out->enter_w = (double)enter_cols * cw;
  out->row_y0 = y;
  out->row_y1 = y + h->line_h;
  out->present = 1;
  return 1;
}


int host_code_new_prompt_enter_geom(const Host *h, const ServicePane *p,
                                    HostPromptMetaGeom *out) {
  const ServiceView *v;
  int s;
  int win_w;
  int line_h;
  int x0;
  int x1;
  int y0;
  int y1;
  int content_y0;
  int content_rows;

  if (!out)
    return 0;
  memset(out, 0, sizeof(*out));
  if (!h || !p || h->cell_w <= 0.0 || h->line_h <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  line_h = h->line_h;
  win_w = h->width * s;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  y0 = h->content_top + p->y * line_h;
  y1 = h->content_top + (p->y + p->rows) * line_h;
  if (x0 < 0)
    x0 = 0;
  if (win_w > 0 && x1 > win_w)
    x1 = win_w;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return 0;
  content_rows = host_pane_render_rows(h, p);
  content_y0 = y0 + host_pane_modeline_rows(h, p) * line_h;
  if (content_y0 > y1)
    content_y0 = y1;
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
    int shift = host_prompt_panel_shift_rows(h, p);

    if (!host_prompt_panel_bottom_kind(h))
      content_y0 += shift * line_h;
    content_rows -= shift;
  }
  else if (h->host_prompt_active &&
           host_prompt_is_yesno(h->host_prompt_kind) &&
           p == host_confirm_pane(h)) {
    int shift = host_confirm_shift_rows(h, p);

    content_y0 += shift * line_h;
    content_rows -= shift;
  }
  else if (host_prompt_inline_goto_line(h)) {
    v = h->svc ? service_client_view(h->svc) : NULL;
    if (v && p == service_active_pane(v)) {
      content_y0 += line_h;
      content_rows -= 1;
    }
  }
  if (content_rows <= 1 || content_y0 + line_h > y1)
    return 0;
  {
    const ServiceView *sv = h->svc ? service_client_view(h->svc) : NULL;
    const ServiceViewEntry *e = sv && p->view
        ? service_view_find_entry(sv, p->view) : NULL;

    return host_code_new_prompt_meta_layout(h, e, x0, x1, content_y0, out);
  }
}


int host_prompt_meta_enter_hit(const HostPromptMetaGeom *mg, const Host *h,
                               double lx, double ly) {
  int s;
  int bx;
  int by;
  int pad;
  int rx0;
  int rx1;

  if (!mg || !mg->present || !h)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  pad = 2 * s;
  rx0 = (int)floor(mg->enter_x) - pad;
  rx1 = (int)ceil(mg->enter_x + mg->enter_w) + pad;
  if (rx1 <= rx0)
    return 0;
  return bx >= rx0 && bx < rx1 && by >= mg->row_y0 && by < mg->row_y1;
}

int host_prompt_meta_model_hit(const HostPromptMetaGeom *mg, const Host *h,
                               double lx, double ly) {
  int s;
  int bx;
  int by;
  int pad;
  int rx0;
  int rx1;
  int enter_x0;

  if (!mg || !mg->present || !h || !mg->model[0] || mg->model_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  pad = 2 * s;
  rx0 = (int)floor(mg->model_x) - pad;
  rx1 = (int)ceil(mg->model_x + mg->model_w) + pad;
  enter_x0 = (int)floor(mg->enter_x);
  if (rx1 > enter_x0)
    rx1 = enter_x0;
  if (rx1 <= rx0)
    return 0;
  return bx >= rx0 && bx < rx1 && by >= mg->row_y0 && by < mg->row_y1;
}


int host_entry_is_editable(const ServiceViewEntry *e) {
  return e && e->kind && strcmp(e->kind, "editable") == 0;
}


int host_entry_is_output(const ServiceViewEntry *e) {
  return e && e->kind && strcmp(e->kind, "output") == 0;
}


int host_entry_is_readonly_output(const ServiceViewEntry *e) {
  return host_entry_is_output(e) && e && !e->editable;
}


int host_entry_is_text_editable(const ServiceViewEntry *e) {
  if (!e)
    return 0;
  if (host_entry_is_editable(e))
    return 1;
  /* Shell/compile output views expose a read-only point/mark navigation
   * surface (editable=false in the wire view; service rejects mutations). */
  return host_entry_is_output(e);
}


int host_entry_is_processes(const ServiceViewEntry *e) {
  return e && ((e->kind && strcmp(e->kind, "processes") == 0) ||
               (e->surface && strcmp(e->surface, "top") == 0));
}


int host_entry_is_markdown(const ServiceViewEntry *e) {
  return e && ((e->kind && strcmp(e->kind, "markdown") == 0) ||
               (e->surface && strcmp(e->surface, "markdown") == 0));
}


const ServiceViewEntry *host_focused_entry(Host *h) {
  if (!h->svc)
    return NULL;
  return service_active_entry(service_client_view(h->svc));
}


/* ---------- M8-T20 describe-key (C-h k / command "describe key") ---------- */

static const char *host_describe_surface(const Host *h) {
  const ServiceViewEntry *e;

  if (!h || !h->svc)
    return "core";
  e = host_focused_entry((Host *)h);
  {
    const char *as = host_apt_surface(e);

    if (as)
      return as;
  }
  if (e && e->has_builtin && e->builtin_surface) {
    int dk = host_special_kind_for_surface(e->builtin_surface);

    if (dk == HOST_SPECIAL_VIEW_DOCKER)
      return "docker";
    if (dk == HOST_SPECIAL_VIEW_DOCKER_DETAILS)
      return "docker-details";
    if (dk == HOST_SPECIAL_VIEW_TEST_BUF)
      return "test-buf";
  }
  if (host_entry_is_dir(e))
    return "dir";
  if (host_entry_is_code(e))
    return "code";
  if (host_entry_is_editable(e))
    return "editable";
  if (host_entry_is_output(e))
    return "output";
  if (host_entry_is_processes(e))
    return "processes";
  if (host_entry_is_markdown(e))
    return "markdown";
  if (host_entry_is_compare(e))
    return "compare";
  return "service";
}


static int host_cmd_name_is_top_surface(const char *name) {
  if (!name)
    return 0;
  if (strcmp(name, "top next") == 0 || strcmp(name, "top previous") == 0 ||
      strcmp(name, "top filter") == 0 ||
      strcmp(name, "top clear filter") == 0 ||
      strcmp(name, "top refresh") == 0 || strcmp(name, "top close") == 0 ||
      strcmp(name, "top toggle command") == 0 ||
      strcmp(name, "top toggle attribution") == 0 ||
      strcmp(name, "top toggle cpu lines") == 0 ||
      strcmp(name, "top toggle mem lines") == 0 ||
      strcmp(name, "top toggle pause") == 0 ||
      strcmp(name, "top toggle tree") == 0 ||
      strcmp(name, "top detail") == 0 ||
      strcmp(name, "top detail close") == 0 ||
      strcmp(name, "top copy pid") == 0 ||
      strcmp(name, "top copy detail") == 0 ||
      strcmp(name, "top focus session") == 0 ||
      strcmp(name, "top open log") == 0 ||
      strcmp(name, "top close log") == 0 ||
      strcmp(name, "top signal") == 0)
    return 1;
  if (strncmp(name, "top sort ", 9) == 0 ||
      strncmp(name, "top detail ", 11) == 0)
    return 1;
  return 0;
}


static int host_cmd_name_is_docker_surface(const char *name) {
  if (!name)
    return 0;
  return strcmp(name, "refresh docker") == 0 ||
         strcmp(name, "stop container") == 0 ||
         strcmp(name, "show details") == 0 ||
         strcmp(name, "show details other pane") == 0 ||
         strcmp(name, "docker details") == 0;
}


static int host_command_matches_surface(const HostCommand *cmd,
                                        const Host *h, const char *surface) {
  if (!cmd)
    return 0;
  if (!h->svc)
    return (cmd->contexts & HOST_CTX_CORE) != 0;
  if ((cmd->contexts & HOST_CTX_SERVICE) == 0)
    return 0;
  if ((cmd->surfaces & HOST_SURF_COMPARE) != 0 &&
      (cmd->surfaces & ~(HOST_SURF_COMPARE | HOST_SURF_GLOBAL)) == 0)
    return strcmp(surface, "compare") == 0;
  if (strcmp(surface, "output") == 0 &&
      strcmp(cmd->name, "revert buffer") == 0)
    return 1;
  if ((cmd->surfaces & HOST_SURF_MARKDOWN) != 0 && cmd->surfaces != HOST_SURF_ALL) {
    int bit = 0;

    if (strcmp(surface, "apt-search") == 0)
      bit = HOST_SURF_APT_SEARCH;
    else if (strcmp(surface, "apt-contents") == 0)
      bit = HOST_SURF_APT_CONTENTS;
    else if (strcmp(surface, "apt-info") == 0 ||
             strcmp(surface, "apt-install") == 0 ||
             strcmp(surface, "apt-remove") == 0)
      bit = HOST_SURF_APT_VIEW;
    else if (strcmp(surface, "editable") == 0)
      bit = HOST_SURF_EDITABLE;
    else if (strcmp(surface, "dir") == 0)
      bit = HOST_SURF_DIR;
    else if (strcmp(surface, "code") == 0)
      bit = HOST_SURF_CODE;
    else if (strcmp(surface, "core") == 0)
      bit = HOST_SURF_CORE;
    else if (strcmp(surface, "output") == 0)
      bit = HOST_SURF_OUTPUT;
    else if (strcmp(surface, "processes") == 0)
      bit = HOST_SURF_PROCESSES;
    else if (strcmp(surface, "markdown") == 0)
      bit = HOST_SURF_MARKDOWN;
    else if (strcmp(surface, "docker") == 0)
      bit = HOST_SURF_DOCKER;
    else if (strcmp(surface, "docker-details") == 0)
      bit = HOST_SURF_DOCKER_DETAILS;
    else if (strcmp(surface, "global") == 0)
      bit = HOST_SURF_GLOBAL;
    return bit != 0 && (cmd->surfaces & bit) != 0;
  }
  if (host_cmd_name_is_top_surface(cmd->name))
    return strcmp(surface, "processes") == 0;
  if (strncmp(cmd->name, "dir ", 4) == 0 ||
      strcmp(cmd->name, "show hidden") == 0 ||
      strcmp(cmd->name, "show backups") == 0 ||
      strcmp(cmd->name, "chmod") == 0 || strcmp(cmd->name, "link") == 0 ||
      strcmp(cmd->name, "touch") == 0 ||
      strcmp(cmd->name, "create file") == 0)
    return strcmp(surface, "dir") == 0;
  if ((strncmp(cmd->name, "code ", 5) == 0 &&
       strcmp(cmd->name, "code prompt") != 0 &&
       strcmp(cmd->name, "code steer") != 0 &&
       strcmp(cmd->name, "code interrupt") != 0) ||
      strncmp(cmd->name, "permission ", 11) == 0 ||
      strcmp(cmd->name, "answer question") == 0 ||
      strcmp(cmd->name, "skip question or stop") == 0 ||
      strcmp(cmd->name, "set agent") == 0 ||
      strcmp(cmd->name, "set agent build") == 0 ||
      strcmp(cmd->name, "set agent planner") == 0 ||
      strcmp(cmd->name, "toggle code agent") == 0 ||
      strcmp(cmd->name, "toggle thinking") == 0 ||
      strcmp(cmd->name, "set code model") == 0)
    return strcmp(surface, "code") == 0;
  if (strcmp(cmd->name, "new code session") == 0)
    return strcmp(surface, "code") == 0 || strcmp(surface, "dir") == 0;
  if (strcmp(cmd->name, "query replace") == 0 ||
      strcmp(cmd->name, "search forward") == 0 ||
      strcmp(cmd->name, "search backward") == 0)
    return strcmp(surface, "editable") == 0;
  if (strcmp(cmd->name, "save") == 0 || strcmp(cmd->name, "undo") == 0 ||
      strcmp(cmd->name, "redo") == 0 || strcmp(cmd->name, "save as") == 0)
    return strcmp(surface, "editable") == 0 ||
           strcmp(surface, "output") == 0;
  if (strcmp(surface, "output") == 0 &&
      (strcmp(cmd->name, "run this line") == 0 ||
       strcmp(cmd->name, "run this code in shell") == 0 ||
       strcmp(cmd->name, "run this region in shell") == 0 ||
       strcmp(cmd->name, "rich") == 0 || strcmp(cmd->name, "view") == 0))
    return 0;
  if (strcmp(cmd->name, "rerun command") == 0 ||
      strcmp(cmd->name, "shell interrupt") == 0 ||
      strcmp(cmd->name, "next error") == 0 ||
      strcmp(cmd->name, "previous error") == 0 ||
      strncmp(cmd->name, "output ", 7) == 0)
    return strcmp(surface, "output") == 0;
  if (host_cmd_name_is_docker_surface(cmd->name))
    return strcmp(surface, "docker") == 0;
  if (strcmp(surface, "test-buf") == 0)
    return (cmd->surfaces & HOST_SURF_TEST_BUF) != 0;
  if (cmd->surfaces == HOST_SURF_TEST_BUF)
    return 0;
  if (cmd->surfaces == HOST_SURF_CUTS)
    return strcmp(surface, "cuts") == 0;
  if ((cmd->surfaces & HOST_SURF_APT) != 0 &&
      (cmd->surfaces & (HOST_SURF_EDITABLE | HOST_SURF_DIR | HOST_SURF_CODE |
                        HOST_SURF_CORE | HOST_SURF_GLOBAL | HOST_SURF_OUTPUT |
                        HOST_SURF_PROCESSES | HOST_SURF_MARKDOWN |
                        HOST_SURF_DOCKER | HOST_SURF_DOCKER_DETAILS |
                        HOST_SURF_TEST_BUF)) == 0) {
    if (strcmp(surface, "apt-search") == 0)
      return (cmd->surfaces & HOST_SURF_APT_SEARCH) != 0;
    if (strcmp(surface, "apt-contents") == 0)
      return (cmd->surfaces & HOST_SURF_APT_CONTENTS) != 0;
    if (strcmp(surface, "apt-info") == 0 ||
        strcmp(surface, "apt-install") == 0 ||
        strcmp(surface, "apt-remove") == 0)
      return (cmd->surfaces & HOST_SURF_APT_VIEW) != 0;
    return 0;
  }
  if ((cmd->surfaces & HOST_SURF_EDITABLE) != 0 &&
      (cmd->surfaces & (HOST_SURF_DIR | HOST_SURF_CODE | HOST_SURF_GLOBAL |
                        HOST_SURF_CORE | HOST_SURF_OUTPUT |
                        HOST_SURF_PROCESSES | HOST_SURF_MARKDOWN |
                        HOST_SURF_DOCKER | HOST_SURF_DOCKER_DETAILS |
                        HOST_SURF_APT)) == 0)
    return strcmp(surface, "editable") == 0 ||
           strcmp(surface, "output") == 0 ||
           strcmp(surface, "apt-search") == 0 ||
           strcmp(surface, "apt-contents") == 0 ||
           strcmp(surface, "apt-info") == 0 ||
           strcmp(surface, "apt-install") == 0 ||
           strcmp(surface, "apt-remove") == 0;
  return 1;
}


static const HostCommand *host_describe_find_command(const Host *h,
                                                     const char *surface,
                                                     const char *key) {
  int total = host_command_total(h);
  const char *bound;
  int i;

  if (!key || !key[0])
    return NULL;
  bound = host_profile_binding_command_for_surface(h, key, surface);
  if (bound) {
    const HostCommand *bc = host_command_find_any((Host *)h, bound);

    if (bc && host_command_matches_surface(bc, h, surface))
      return bc;
  }
  {
    const HostCommand *ec = host_editable_binding_command(h, key, surface);

    if (ec)
      return ec;
  }
  for (i = 0; i < total; i++) {
    const HostCommand *cmd = host_command_at((Host *)h, i);

    if (!cmd || !cmd->key || strcmp(cmd->key, key) != 0)
      continue;
    if (host_command_matches_surface(cmd, h, surface))
      return cmd;
  }
  /* Electron-Bred edit-key aliases resolve to their primary command (the
   * registry stores the primary key only, matching js/ed.mjs). */
  {
    const char *alias = NULL;

    if ((strcmp(surface, "apt-search") == 0 ||
         strcmp(surface, "apt-contents") == 0) && strcmp(key, "n") == 0)
      alias = "next line";
    else if ((strcmp(surface, "apt-search") == 0 ||
              strcmp(surface, "apt-contents") == 0) && strcmp(key, "p") == 0)
      alias = "previous line";
    else if (strcmp(key, "Down") == 0 || strcmp(key, "ArrowDown") == 0)
      alias = "next line";
    else if (strcmp(key, "Up") == 0 || strcmp(key, "ArrowUp") == 0)
      alias = "previous line";
    else if (strcmp(key, "Right") == 0 || strcmp(key, "ArrowRight") == 0)
      alias = "forward";
    else if (strcmp(key, "Left") == 0 || strcmp(key, "ArrowLeft") == 0)
      alias = "backward";
    else if (strcmp(key, "C-d") == 0)
      alias = "delete next char";
    else if (strcmp(key, "BS") == 0)
      alias = "delete previous char";
    else if (strcmp(key, "A-d") == 0 || strcmp(key, "A-Delete") == 0)
      alias = "delete next word";
    else if (strcmp(key, "A-Backspace") == 0 || strcmp(key, "A-BS") == 0)
      alias = "delete previous word";
    else if (strcmp(key, "A-c") == 0)
      alias = "capitalize word";
    else if (strcmp(key, "A-l") == 0)
      alias = "lowercase word";
    else if (strcmp(key, "A-u") == 0)
      alias = "uppercase word";
    else if (strcmp(key, "A-t") == 0)
      alias = "transpose words";
    else if (strcmp(key, "A-=") == 0)
      alias = "count region";
    else if (strcmp(key, "A-j") == 0)
      alias = "new line";
    else if (strcmp(surface, "code") == 0 &&
             (strcmp(key, "Enter") == 0 || strcmp(key, "Return") == 0 ||
              strcmp(key, "RET") == 0 || strcmp(key, "C-m") == 0))
      alias = "code prompt";
    else if (strcmp(surface, "compare") == 0 &&
             (strcmp(key, "Enter") == 0 || strcmp(key, "Return") == 0 ||
              strcmp(key, "RET") == 0 || strcmp(key, "C-m") == 0))
      alias = "compare goto";
    else if (strcmp(key, "C-m") == 0)
      alias = "new line and indent";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "M") == 0)
      alias = "top sort mem";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "P") == 0)
      alias = "top sort cpu";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "Space") == 0)
      alias = "top refresh";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "n") == 0)
      alias = "top next";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "p") == 0)
      alias = "top previous";
    else if (strcmp(surface, "processes") == 0 && strcmp(key, "k") == 0)
      alias = "top signal";
    else if (strcmp(key, "C-x C-d") == 0)
      alias = "open directory";
    else if (strcmp(key, "A-w") == 0)
      alias = "copy";
    else if (strcmp(key, "A-y") == 0)
      alias = "paste roll";
    else if (strcmp(key, "A-%") == 0)
      alias = "query replace";
    else if (strcmp(key, "A-<") == 0 || strcmp(key, "Home") == 0)
      alias = "buffer start";
    else if (strcmp(key, "A->") == 0 || strcmp(key, "End") == 0)
      alias = "buffer end";
    else if (strcmp(key, "A-f") == 0)
      alias = "word forward";
    else if (strcmp(key, "A-b") == 0)
      alias = "word backward";
    else if (strcmp(key, "C-i") == 0)
      alias = "indent region";
    else if (strcmp(key, "Page_Up") == 0 || strcmp(key, "PageUp") == 0)
      alias = "scroll up";
    else if (strcmp(key, "Page_Down") == 0 || strcmp(key, "PageDown") == 0)
      alias = "scroll down";
    else if (strcmp(key, "Space") == 0 &&
             (strcmp(surface, "code") == 0 ||
              strcmp(surface, "markdown") == 0 ||
              strcmp(surface, "compare") == 0 ||
              strcmp(surface, "docker") == 0 ||
              strcmp(surface, "docker-details") == 0 ||
              strcmp(surface, "test-buf") == 0 ||
              strcmp(surface, "apt-search") == 0 ||
              strcmp(surface, "apt-contents") == 0 ||
              strcmp(surface, "service") == 0))
      alias = "scroll down";
    else if (strcmp(key, "Backspace") == 0 &&
             (strcmp(surface, "code") == 0 ||
              strcmp(surface, "processes") == 0 ||
              strcmp(surface, "markdown") == 0 ||
              strcmp(surface, "compare") == 0 ||
              strcmp(surface, "docker") == 0 ||
              strcmp(surface, "docker-details") == 0 ||
              strcmp(surface, "test-buf") == 0 ||
              strcmp(surface, "apt-search") == 0 ||
              strcmp(surface, "apt-contents") == 0 ||
              strcmp(surface, "service") == 0))
      alias = "scroll up";
    if (alias) {
      const HostCommand *ac = host_command_find_any((Host *)h, alias);

      if (ac && host_command_matches_surface(ac, h, surface))
        return ac;
    }
  }
  /* Display/view buffer loose standard (todo 125): q buries across Dir,
   * top/processes, rendered Markdown, output and host-rendered special views
   * even though the registry primary key for bury is the global C-x C-b. */
  if (h->svc && strcmp(key, "q") == 0 &&
      (strcmp(surface, "dir") == 0 ||
       strcmp(surface, "code") == 0 ||
       strcmp(surface, "processes") == 0 ||
       strcmp(surface, "markdown") == 0 ||
       strcmp(surface, "compare") == 0 ||
       strcmp(surface, "docker") == 0 ||
       strcmp(surface, "docker-details") == 0 ||
       strcmp(surface, "test-buf") == 0 ||
       strcmp(surface, "apt-search") == 0 ||
       strcmp(surface, "apt-contents") == 0 ||
       strcmp(surface, "apt-info") == 0 ||
       strcmp(surface, "apt-install") == 0 ||
       strcmp(surface, "apt-remove") == 0 ||
       strcmp(surface, "output") == 0 ||
       strcmp(surface, "service") == 0)) {
    const HostCommand *bury = host_command_find_any((Host *)h, "bury");

    if (bury)
      return bury;
  }
  /* C-h C-a is the alternate Electron binding of about (registry stores the
   * primary C-h a key). */
  if (strcmp(key, "C-h C-a") == 0) {
    const HostCommand *about = host_command_find_any((Host *)h, "about");

    if (about && host_command_matches_surface(about, h, surface))
      return about;
  }
  return NULL;
}


/* ---------- Describe Bindings (C-h B / "describe bindings") ---------- */

typedef struct {
  const char *key;
  const char *command;
  const char *description;
} HostBindingSpec;

static void host_binding_key_display(const char *raw, char *out,
                                     size_t cap) {
  if (!out || cap == 0)
    return;
  if (!raw || strcmp(raw, " ") == 0 || strcmp(raw, "SPC") == 0) {
    snprintf(out, cap, "%s", "Space");
    return;
  }
  snprintf(out, cap, "%s", raw);
}

static int host_binding_row_seen(const HostKeyBindingRow *rows, int count,
                                 const char *key) {
  int i;

  for (i = 0; i < count; i++)
    if (strcmp(rows[i].key, key) == 0)
      return 1;
  return 0;
}

static void host_binding_row_add(HostKeyBindingRow *rows, int max,
                                 int *count, int *total, const char *key,
                                 const char *command,
                                 const char *description, int group) {
  char disp[128];

  if (!rows || !count || !total || !key || !key[0])
    return;
  host_binding_key_display(key, disp, sizeof(disp));
  if (host_binding_row_seen(rows, *count < max ? *count : max, disp))
    return;
  if (*total < 1000000)
    (*total)++;
  if (*count >= max)
    return;
  snprintf(rows[*count].key, sizeof(rows[*count].key), "%s", disp);
  snprintf(rows[*count].command, sizeof(rows[*count].command), "%s",
           command ? command : "");
  snprintf(rows[*count].description, sizeof(rows[*count].description), "%s",
           description ? description : "");
  rows[*count].group = group;
  (*count)++;
}

static int host_key_bindings_compare(const void *a, const void *b) {
  const HostKeyBindingRow *ra = a;
  const HostKeyBindingRow *rb = b;
  int c = ra->group - rb->group;

  if (c != 0)
    return c;
  c = strcmp(ra->key, rb->key);
  if (c != 0)
    return c;
  return strcmp(ra->command, rb->command);
}

const char *host_bindings_surface_name(Host *h) {
  const ServiceViewEntry *e;
  const char *s;

  if (!h)
    return "core";
  if (host_utility_on_active_pane(h)) {
    const char *uk = host_utility_kind_name(host_utility_active_kind(h));

    if (uk && uk[0])
      return uk;
  }
  if (h->svc) {
    if (host_special_on_active_pane(h) || h->special.active) {
      s = host_special_surface_for_kind(h->special.kind);
      if (s && s[0])
        return s;
    }
    e = host_focused_entry(h);
    if (e && e->has_builtin && e->builtin_surface) {
      int k = host_special_kind_for_surface(e->builtin_surface);

      s = host_special_surface_for_kind(k);
      if (s && s[0])
        return s;
    }
    return host_command_surface_name(h);
  }
  if (host_test_buf_active(h))
    return "test-buf";
  return "core";
}

static int host_binding_surface_bits(const char *surface) {
  if (!surface)
    return 0;
  if (strcmp(surface, "editable") == 0)
    return HOST_SURF_EDITABLE;
  if (strcmp(surface, "dir") == 0)
    return HOST_SURF_DIR;
  if (strcmp(surface, "code") == 0)
    return HOST_SURF_CODE;
  if (strcmp(surface, "core") == 0)
    return HOST_SURF_CORE;
  if (strcmp(surface, "output") == 0)
    return HOST_SURF_OUTPUT;
  if (strcmp(surface, "processes") == 0)
    return HOST_SURF_PROCESSES;
  if (strcmp(surface, "markdown") == 0)
    return HOST_SURF_MARKDOWN;
  if (strcmp(surface, "compare") == 0)
    return HOST_SURF_COMPARE;
  if (strcmp(surface, "docker") == 0)
    return HOST_SURF_DOCKER;
  if (strcmp(surface, "docker-details") == 0)
    return HOST_SURF_DOCKER_DETAILS;
  if (strcmp(surface, "test-buf") == 0)
    return HOST_SURF_TEST_BUF;
  if (strcmp(surface, "cuts") == 0)
    return HOST_SURF_CUTS;
  if (strcmp(surface, "apt-search") == 0)
    return HOST_SURF_APT_SEARCH;
  if (strcmp(surface, "apt-contents") == 0)
    return HOST_SURF_APT_CONTENTS;
  if (strcmp(surface, "apt-info") == 0 || strcmp(surface, "apt-install") == 0 ||
      strcmp(surface, "apt-remove") == 0)
    return HOST_SURF_APT_VIEW;
  return 0;
}

/* VC commands are registered HOST_SURF_ALL so A-x/command/profile/command
 * list can dispatch them from any service surface, but these registry keys are
 * VC-mode key bindings (handled only by the VC view key path): they must not
 * appear as global keys in describe bindings or on other surfaces. */
static int host_binding_vc_mode_key_command(const HostCommand *cmd) {
  if (!cmd || !cmd->name)
    return 0;
  return strcmp(cmd->name, "vc apply hunk") == 0 ||
         strcmp(cmd->name, "vc next commit") == 0 ||
         strcmp(cmd->name, "vc previous commit") == 0;
}

static int host_binding_command_active(const Host *h, const char *surface,
                                       const HostCommand *cmd) {
  int ctx;
  int bits;

  if (!h || !surface || !cmd)
    return 0;
  ctx = h->svc ? HOST_CTX_SERVICE : HOST_CTX_CORE;
  if ((cmd->contexts & ctx) == 0)
    return 0;
  bits = host_binding_surface_bits(surface);
  return host_command_surface_match(cmd, bits);
}

static void host_bindings_add_specs(HostKeyBindingRow *rows, int max,
                                    int *count, int *total,
                                    const HostBindingSpec *specs, int n) {
  int i;

  if (!specs)
    return;
  for (i = 0; i < n; i++)
    host_binding_row_add(rows, max, count, total, specs[i].key,
                         specs[i].command, specs[i].description,
                         HOST_BINDING_GROUP_MODE);
}

static const HostBindingSpec host_editable_bindings[] = {
  { "C-f", "forward", "Move point forward one character" },
  { "Right", "forward", "Move point forward one character" },
  { "ArrowRight", "forward", "Move point forward one character" },
  { "C-b", "backward", "Move point backward one character" },
  { "Left", "backward", "Move point backward one character" },
  { "ArrowLeft", "backward", "Move point backward one character" },
  { "C-n", "next line", "Move point to next line" },
  { "Down", "next line", "Move point to next line" },
  { "ArrowDown", "next line", "Move point to next line" },
  { "C-p", "previous line", "Move point to previous line" },
  { "Up", "previous line", "Move point to previous line" },
  { "ArrowUp", "previous line", "Move point to previous line" },
  { "C-a", "line start", "Move point to start of line" },
  { "C-e", "line end", "Move point to end of line" },
  { "A-f", "word forward", "Move point forward one word" },
  { "A-b", "word backward", "Move point backward one word" },
  { "C-d", "delete next char", "Delete character after point" },
  { "Delete", "delete next char", "Delete character after point" },
  { "Insert", "toggle overwrite", "Toggle overwrite editing mode" },
  { "Backspace", "delete previous char", "Delete character before point" },
  { "BS", "delete previous char", "Delete character before point" },
  { "Enter", "new line and indent", "Insert newline and indent" },
  { "RET", "new line and indent", "Insert newline and indent" },
  { "Return", "new line and indent", "Insert newline and indent" },
  { "C-m", "new line and indent", "Insert newline and indent" },
  { "C-j", "new line", "Insert a plain newline" },
  { "A-j", "new line", "Insert a plain newline" },
  { "Tab", "indent region", "Indent current line or selected lines" },
  { "C-i", "indent region", "Indent current line or selected lines" },
  { "C-space", "mark set", "Toggle region mark at point" },
  { "C-@", "mark set", "Toggle region mark at point" },
  { "C-x u", "undo", "Undo edit" },
  { "C-/", "undo", "Undo edit" },
  { "C-z", "undo", "Undo edit" },
  { "C-x C-r", "redo", "Redo edit" },
  { "C-x r", "redo", "Redo edit" },
  { "C-x o", "open line", "Open a new line at point" },
  { "C-x t", "transpose chars", "Transpose characters around point" },
  { "C-c ;", "comment region", "Comment selected lines" },
  { "A-<", "buffer start", "Move to start of buffer" },
  { "Home", "buffer start", "Move to start of buffer" },
  { "A->", "buffer end", "Move to end of buffer" },
  { "End", "buffer end", "Move to end of buffer" },
  { "A-,", "top of pane", "Move to first visible line of focused pane" },
  { "A-.", "bottom of pane", "Move to last visible line of focused pane" },
  { "C-l", "recenter", "Center point line in viewport" },
  { "C-v", "scroll down", "Scroll view down by one page" },
  { "Page_Down", "scroll down", "Scroll view down by one page" },
  { "PageDown", "scroll down", "Scroll view down by one page" },
  { "A-v", "scroll up", "Scroll view up by one page" },
  { "Page_Up", "scroll up", "Scroll view up by one page" },
  { "PageUp", "scroll up", "Scroll view up by one page" },
  { "C-s", "search forward", "Start forward search" },
  { "C-r", "search backward", "Start backward search" },
  { "A-%", "query replace", "Query replace in editable buffer" },
  { "A-c", "capitalize word", "Capitalize next word or group" },
  { "A-l", "lowercase word", "Lowercase next word or group" },
  { "A-u", "uppercase word", "Uppercase next word or group" },
  { "A-t", "transpose words", "Transpose words around point" },
  { "A-=", "count region", "Count lines, words, and characters in region" },
  { "A-z", "trim", "Delete whitespace around point on line" },
  { "A-/", "complete", "Complete word before point from buffer text" },
  { "C-A-a", "top level start", "Move to start of top-level block" },
  { "C-A-e", "top level end", "Move to end of top-level block" },
  { "C-x Tab", "indent rigidly", "Rigidly indent selected lines by spaces" },
  { "/", "insert /", "Insert slash or close a JsDoc comment line" },
  { "}", "self insert and indent", "Insert character and reindent current line" },
  { "A-w", "copy", "Copy region to kill ring and clipboard" },
  { "C-w", "cut", "Cut region to kill ring and clipboard" },
  { "C-y", "paste", "Paste kill-ring/clipboard text at point" },
  { "A-y", "yank roll", "Rotate kill ring and replace last yank" },
  { "C-k", "cut line", "Kill from point to end of line into kill ring" },
  { "A-d", "delete next word", "Delete next word into kill ring" },
  { "A-Delete", "delete next word", "Delete next word into kill ring" },
  { "A-Backspace", "delete previous word", "Delete previous word into kill ring" },
  { "A-BS", "delete previous word", "Delete previous word into kill ring" },
  { "C-g", "keyboard quit", "Cancel current action / clear mark" },
  { "Escape", "keyboard quit", "Cancel current action / clear mark" },
  { "Esc", "keyboard quit", "Cancel current action / clear mark" }
  };

static const HostBindingSpec *host_editable_binding_find(const char *key) {
  size_t i;

  if (!key || !key[0])
    return NULL;
  for (i = 0; i < sizeof(host_editable_bindings) /
                      sizeof(host_editable_bindings[0]); i++)
    if (strcmp(host_editable_bindings[i].key, key) == 0)
      return &host_editable_bindings[i];
  return NULL;
}

static int host_editable_surface(const char *surface) {
  return surface &&
         (strcmp(surface, "editable") == 0 ||
          strcmp(surface, "output") == 0 ||
          strcmp(surface, "core") == 0 ||
          strcmp(surface, "apt-search") == 0 ||
          strcmp(surface, "apt-contents") == 0 ||
          strcmp(surface, "apt-info") == 0 ||
          strcmp(surface, "apt-install") == 0 ||
          strcmp(surface, "apt-remove") == 0);
}

static const HostCommand *host_editable_binding_command(
    const Host *h, const char *key, const char *surface) {
  const HostBindingSpec *spec;
  const HostCommand *cmd;

  if (!host_editable_surface(surface))
    return NULL;
  spec = host_editable_binding_find(key);
  if (!spec)
    return NULL;
  cmd = host_command_find_any((Host *)h, spec->command);
  if (!cmd || !host_command_matches_surface(cmd, h, surface))
    return NULL;
  return cmd;
}

static void host_bindings_add_editing(HostKeyBindingRow *rows, int max,
                                      int *count, int *total) {
  host_bindings_add_specs(rows, max, count, total, host_editable_bindings,
                          (int)(sizeof(host_editable_bindings) /
                                sizeof(host_editable_bindings[0])));
}

static void host_bindings_add_display_nav(HostKeyBindingRow *rows, int max,
                                          int *count, int *total,
                                          int allow_n) {
  static const HostBindingSpec base[] = {
    { "Down", "scroll down", "Move or scroll down one line" },
    { "C-n", "scroll down", "Move or scroll down one line" },
    { "Up", "scroll up", "Move or scroll up one line" },
    { "C-p", "scroll up", "Move or scroll up one line" },
    { "Space", "scroll down", "Scroll view down by one page" },
    { "Page_Down", "scroll down", "Scroll view down by one page" },
    { "PageDown", "scroll down", "Scroll view down by one page" },
    { "C-v", "scroll down", "Scroll view down by one page" },
    { "Backspace", "scroll up", "Scroll view up by one page" },
    { "Page_Up", "scroll up", "Scroll view up by one page" },
    { "PageUp", "scroll up", "Scroll view up by one page" },
    { "A-v", "scroll up", "Scroll view up by one page" },
    { "Home", "buffer start", "Move to start of buffer" },
    { "A-<", "buffer start", "Move to start of buffer" },
    { "End", "buffer end", "Move to end of buffer" },
    { "A->", "buffer end", "Move to end of buffer" },
    { "q", "bury", "Bury current buffer and switch to next" },
    { "Escape", "close", "Close or cancel current view" },
    { "C-g", "close", "Close or cancel current view" }
  };
  static const HostBindingSpec line_n[] = {
    { "j", "scroll down", "Move or scroll down one line" },
    { "n", "scroll down", "Move or scroll down one line" },
    { "k", "scroll up", "Move or scroll up one line" },
    { "p", "scroll up", "Move or scroll up one line" }
  };

  host_bindings_add_specs(rows, max, count, total, base,
                          (int)(sizeof(base) / sizeof(base[0])));
  if (allow_n)
    host_bindings_add_specs(rows, max, count, total, line_n,
                            (int)(sizeof(line_n) / sizeof(line_n[0])));
}

static void host_bindings_add_buffer_edges(HostKeyBindingRow *rows, int max,
                                           int *count, int *total) {
  static const HostBindingSpec edges[] = {
    { "Home", "buffer start", "Move to start of buffer" },
    { "A-<", "buffer start", "Move to start of buffer" },
    { "End", "buffer end", "Move to end of buffer" },
    { "A->", "buffer end", "Move to end of buffer" }
  };

  host_bindings_add_specs(rows, max, count, total, edges,
                          (int)(sizeof(edges) / sizeof(edges[0])));
}

static void host_bindings_add_local(Host *h, const char *surface,
                                    HostKeyBindingRow *rows, int max,
                                    int *count, int *total) {
  static const char *alias_keys[] = {
    "C-h C-a", "C-x C-d", "A-Delete", "A-BS",
    "Page_Up", "PageUp", "Page_Down", "PageDown", "Space", "Backspace",
    "Enter", "Return", "RET", "C-m", "q", "M", "P", "C-i", "Tab", "C-x C-d"
  };
  size_t i;

  (void)h;
  for (i = 0; i < sizeof(alias_keys) / sizeof(alias_keys[0]); i++) {
    const HostCommand *cmd;
    int group;

    cmd = host_describe_find_command(h, surface, alias_keys[i]);
    group = (strcmp(alias_keys[i], "C-h C-a") == 0 ||
             strcmp(alias_keys[i], "C-x C-d") == 0)
                ? HOST_BINDING_GROUP_GLOBAL
                : HOST_BINDING_GROUP_MODE;
    if (cmd && host_binding_command_active(h, surface, cmd))
      host_binding_row_add(rows, max, count, total, alias_keys[i],
                           cmd->name, cmd->description, group);
  }

  if (strcmp(surface, "apt-search") == 0) {
    static const HostBindingSpec apts[] = {
      { "Enter", "info", "Show package info" },
      { "Return", "info", "Show package info" },
      { "RET", "info", "Show package info" },
      { "C-m", "info", "Show package info" },
      { "l", "contents", "List package files" }
    };

    host_bindings_add_editing(rows, max, count, total);
    host_bindings_add_specs(rows, max, count, total, apts,
                            (int)(sizeof(apts) / sizeof(apts[0])));
    return;
  }
  if (strcmp(surface, "apt-contents") == 0) {
    static const HostBindingSpec aptc[] = {
      { "Return", "open", "Open selected package file" },
      { "RET", "open", "Open selected package file" },
      { "C-m", "open", "Open selected package file" }
    };

    host_bindings_add_editing(rows, max, count, total);
    host_bindings_add_specs(rows, max, count, total, aptc,
                            (int)(sizeof(aptc) / sizeof(aptc[0])));
    return;
  }
  if (strcmp(surface, "apt-info") == 0 ||
      strcmp(surface, "apt-install") == 0 ||
      strcmp(surface, "apt-remove") == 0) {
    host_bindings_add_editing(rows, max, count, total);
    return;
  }
  if (strcmp(surface, "editable") == 0 || strcmp(surface, "output") == 0 ||
      strcmp(surface, "core") == 0) {
    host_bindings_add_editing(rows, max, count, total);
    if (strcmp(surface, "output") == 0) {
      static const HostBindingSpec out[] = {
        { "q", "bury", "Bury current buffer and switch to next" },
        { "n", "next error", "Jump to next error in output" },
        { "p", "previous error", "Jump to previous error in output" },
        { "g", "rerun command", "Rerun focused shell/compile command" },
        { "e", "code row activate", "Open selected diagnostic line" },
        { "Enter", "code row activate", "Open selected diagnostic line" },
        { "Return", "code row activate", "Open selected diagnostic line" },
        { "C-m", "code row activate", "Open selected diagnostic line" },
        { "o", "code row activate", "Open selected diagnostic in other pane" }
      };
      static const HostBindingSpec sh[] = {
        { "Enter", "shell run", "Run the interactive Shell command at the prompt" },
        { "Return", "shell run", "Run the interactive Shell command at the prompt" },
        { "C-m", "shell run", "Run the interactive Shell command at the prompt" },
        { "Up", "shell previous", "Recall previous Shell command from history" },
        { "A-p", "shell previous", "Recall previous Shell command from history" },
        { "Down", "shell next", "Recall next Shell command from history" },
        { "A-n", "shell next", "Recall next Shell command from history" },
        { "g", "rerun command", "Rerun focused shell/compile command" },
        { "q", "bury", "Bury current buffer and switch to next" }
      };

      if (host_entry_is_interactive_shell(host_focused_entry((Host *)h))) {
        host_bindings_add_specs(rows, max, count, total, sh,
                                (int)(sizeof(sh) / sizeof(sh[0])));
      }
      else {
        host_bindings_add_specs(rows, max, count, total, out,
                                (int)(sizeof(out) / sizeof(out[0])));
      }
    }
    return;
  }
  if (strcmp(surface, "code") == 0) {
    static const HostBindingSpec code[] = {
      { "Down", "code scroll down", "Scroll focused Code view down one line" },
      { "C-n", "code scroll down", "Scroll focused Code view down one line" },
      { "j", "code scroll down", "Scroll focused Code view down one line" },
      { "Up", "code scroll up", "Scroll focused Code view up one line" },
      { "C-p", "code scroll up", "Scroll focused Code view up one line" },
      { "k", "code scroll up", "Scroll focused Code view up one line" },
      { "Space", "scroll down", "Scroll focused Code view down one page" },
      { "Page_Down", "scroll down", "Scroll focused Code view down one page" },
      { "PageDown", "scroll down", "Scroll focused Code view down one page" },
      { "C-v", "scroll down", "Scroll focused Code view down one page" },
      { "Backspace", "scroll up", "Scroll focused Code view up one page" },
      { "Page_Up", "scroll up", "Scroll focused Code view up one page" },
      { "PageUp", "scroll up", "Scroll focused Code view up one page" },
      { "A-v", "scroll up", "Scroll focused Code view up one page" },
      { "Home", "buffer start", "Move to start of Code view" },
      { "A-<", "buffer start", "Move to start of Code view" },
      { "End", "buffer end", "Move to end of Code view" },
      { "A->", "buffer end", "Move to end of Code view" },
      { "q", "bury", "Bury current buffer and switch to next" },
      { "a", "answer question", "Answer pending Code question or allow permission always" },
      { "Escape", "close", "Cancel pending Code question" },
      { "C-g", "close", "Cancel pending Code question" }
    };

    host_bindings_add_specs(rows, max, count, total, code,
                            (int)(sizeof(code) / sizeof(code[0])));
    return;
  }
  if (strcmp(surface, "dir") == 0) {
    static const HostBindingSpec dir[] = {
      { "s", "dir sort", "Prefix for s n, s s, s t, s h, s b" },
      { "Down", "dir next", "Move Dir cursor down" },
      { "C-n", "dir next", "Move Dir cursor down" },
      { "Up", "dir previous", "Move Dir cursor up" },
      { "C-p", "dir previous", "Move Dir cursor up" },
      { "Return", "dir enter", "Enter selected Dir entry" },
      { "Page_Down", "dir scroll down", "Scroll Dir view down one page" },
      { "PageDown", "dir scroll down", "Scroll Dir view down one page" },
      { "C-v", "dir scroll down", "Scroll Dir view down one page" },
      { "Page_Up", "dir scroll up", "Scroll Dir view up one page" },
      { "PageUp", "dir scroll up", "Scroll Dir view up one page" },
      { "A-v", "dir scroll up", "Scroll Dir view up one page" },
      { "Home", "buffer start", "Move to start of Dir view" },
      { "A-<", "buffer start", "Move to start of Dir view" },
      { "End", "buffer end", "Move to end of Dir view" },
      { "A->", "buffer end", "Move to end of Dir view" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, dir,
                            (int)(sizeof(dir) / sizeof(dir[0])));
    return;
  }
  if (strcmp(surface, "processes") == 0) {
    static const HostBindingSpec proc[] = {
      { "s", "top sort", "Prefix for s m / s p sort" },
      { "Down", "top next", "Move process table cursor down" },
      { "C-n", "top next", "Move process table cursor down" },
      { "j", "top next", "Move process table cursor down" },
      { "n", "top next", "Move process table cursor down" },
      { "Up", "top previous", "Move process table cursor up" },
      { "C-p", "top previous", "Move process table cursor up" },
      { "p", "top previous", "Move process table cursor up" },
      { "g", "top refresh", "Refresh the process table now" },
      { "Space", "top refresh", "Refresh the process table now" },
      { "S", "top toggle pause", "Pause or resume process table sampling" },
      { "k", "top signal", "Send signal to selected process" },
      { "Page_Down", "scroll down", "Scroll process table down one page" },
      { "PageDown", "scroll down", "Scroll process table down one page" },
      { "C-v", "scroll down", "Scroll process table down one page" },
      { "Backspace", "scroll up", "Scroll process table up one page" },
      { "Page_Up", "scroll up", "Scroll process table up one page" },
      { "PageUp", "scroll up", "Scroll process table up one page" },
      { "A-v", "scroll up", "Scroll process table up one page" },
      { "Home", "buffer start", "Move to first row of process table" },
      { "A-<", "buffer start", "Move to first row of process table" },
      { "End", "buffer end", "Move to last row of process table" },
      { "A->", "buffer end", "Move to last row of process table" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, proc,
                            (int)(sizeof(proc) / sizeof(proc[0])));
    return;
  }
  if (strcmp(surface, "markdown") == 0) {
    static const HostBindingSpec md[] = {
      { "Down", "scroll down", "Scroll rendered Markdown down one line" },
      { "C-n", "scroll down", "Scroll rendered Markdown down one line" },
      { "j", "scroll down", "Scroll rendered Markdown down one line" },
      { "n", "scroll down", "Scroll rendered Markdown down one line" },
      { "Up", "scroll up", "Scroll rendered Markdown up one line" },
      { "C-p", "scroll up", "Scroll rendered Markdown up one line" },
      { "k", "scroll up", "Scroll rendered Markdown up one line" },
      { "p", "scroll up", "Scroll rendered Markdown up one line" },
      { "Space", "scroll down", "Scroll rendered Markdown down one page" },
      { "Page_Down", "scroll down", "Scroll rendered Markdown down one page" },
      { "PageDown", "scroll down", "Scroll rendered Markdown down one page" },
      { "C-v", "scroll down", "Scroll rendered Markdown down one page" },
      { "Backspace", "scroll up", "Scroll rendered Markdown up one page" },
      { "Page_Up", "scroll up", "Scroll rendered Markdown up one page" },
      { "PageUp", "scroll up", "Scroll rendered Markdown up one page" },
      { "A-v", "scroll up", "Scroll rendered Markdown up one page" },
      { "Home", "buffer start", "Move to start of rendered Markdown" },
      { "A-<", "buffer start", "Move to start of rendered Markdown" },
      { "End", "buffer end", "Move to end of rendered Markdown" },
      { "A->", "buffer end", "Move to end of rendered Markdown" },
      { "o", "markdown link open", "Open selected Markdown link" },
      { "]", "markdown link next", "Select next Markdown link" },
      { "C-i", "markdown link next", "Select next Markdown link" },
      { "[", "markdown link prev", "Select previous Markdown link" },
      { "q", "bury", "Bury current buffer and switch to next" },
      { "Escape", "close", "Close or cancel current view" },
      { "Esc", "close", "Close or cancel current view" },
      { "C-g", "close", "Close or cancel current view" }
    };

    host_bindings_add_specs(rows, max, count, total, md,
                            (int)(sizeof(md) / sizeof(md[0])));
    return;
  }
  if (strcmp(surface, "docker") == 0) {
    static const HostBindingSpec dock[] = {
      { "Down", "show details", "Move Docker container selection down" },
      { "C-n", "show details", "Move Docker container selection down" },
      { "j", "show details", "Move Docker container selection down" },
      { "n", "show details", "Move Docker container selection down" },
      { "Up", "show details", "Move Docker container selection up" },
      { "C-p", "show details", "Move Docker container selection up" },
      { "k", "show details", "Move Docker container selection up" },
      { "p", "show details", "Move Docker container selection up" },
      { "Home", "buffer start", "Select first Docker container" },
      { "A-<", "buffer start", "Select first Docker container" },
      { "End", "buffer end", "Select last Docker container" },
      { "A->", "buffer end", "Select last Docker container" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, dock,
                            (int)(sizeof(dock) / sizeof(dock[0])));
    return;
  }
  if (strcmp(surface, "docker-details") == 0) {
    static const HostBindingSpec dockd[] = {
      { "b", "docker", "Back to Docker containers" },
      { "Down", "scroll down", "Scroll Docker details down one line" },
      { "C-n", "scroll down", "Scroll Docker details down one line" },
      { "j", "scroll down", "Scroll Docker details down one line" },
      { "n", "scroll down", "Scroll Docker details down one line" },
      { "Up", "scroll up", "Scroll Docker details up one line" },
      { "C-p", "scroll up", "Scroll Docker details up one line" },
      { "k", "scroll up", "Scroll Docker details up one line" },
      { "p", "scroll up", "Scroll Docker details up one line" },
      { "Space", "scroll down", "Scroll Docker details down one page" },
      { "Page_Down", "scroll down", "Scroll Docker details down one page" },
      { "PageDown", "scroll down", "Scroll Docker details down one page" },
      { "C-v", "scroll down", "Scroll Docker details down one page" },
      { "Backspace", "scroll up", "Scroll Docker details up one page" },
      { "Page_Up", "scroll up", "Scroll Docker details up one page" },
      { "PageUp", "scroll up", "Scroll Docker details up one page" },
      { "A-v", "scroll up", "Scroll Docker details up one page" },
      { "Home", "buffer start", "Scroll Docker details to start" },
      { "A-<", "buffer start", "Scroll Docker details to start" },
      { "End", "buffer end", "Scroll Docker details to end" },
      { "A->", "buffer end", "Scroll Docker details to end" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, dockd,
                            (int)(sizeof(dockd) / sizeof(dockd[0])));
    return;
  }
  if (strcmp(surface, "describe-key") == 0) {
    static const HostBindingSpec dk[] = {
      { "s", "source", "Open described command source location" },
      { "g", "refresh", "Refresh described key view" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, dk,
                            (int)(sizeof(dk) / sizeof(dk[0])));
    return;
  }
  if (strcmp(surface, "ascii") == 0) {
    static const HostBindingSpec asc[] = {
      { "v", "toggle verbose", "Toggle verbose ASCII table columns" },
      { "g", "refresh", "Refresh ASCII table" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, asc,
                            (int)(sizeof(asc) / sizeof(asc[0])));
    return;
  }
  if (strcmp(surface, "calendar") == 0) {
    static const HostBindingSpec cal[] = {
      { "y", "year", "Show all 12 months in Calendar" },
      { "3", "three", "Show three months in Calendar" },
      { "g", "refresh", "Refresh Calendar" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, cal,
                            (int)(sizeof(cal) / sizeof(cal[0])));
    return;
  }
  if (strcmp(surface, "cuts") == 0) {
    static const HostBindingSpec cuts[] = {
      { "Enter", "insert cut", "Insert selected cut at point" },
      { "Return", "insert cut", "Insert selected cut at point" },
      { "RET", "insert cut", "Insert selected cut at point" },
      { "C-m", "insert cut", "Insert selected cut at point" },
      { "g", "refresh", "Refresh Cuts list" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, cuts,
                            (int)(sizeof(cuts) / sizeof(cuts[0])));
    return;
  }
  if (strcmp(surface, "options") == 0) {
    static const HostBindingSpec opt[] = {
      { "g", "refresh", "Refresh Options" },
      { "Enter", "options", "Activate selected option" },
      { "Return", "options", "Activate selected option" },
      { "t", "options", "Toggle Options target scope" },
      { "d", "options", "Delete selected option override" },
      { "Delete", "options", "Delete selected option override" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, opt,
                            (int)(sizeof(opt) / sizeof(opt[0])));
    return;
  }
  if (strcmp(surface, "buffers") == 0) {
    static const HostBindingSpec buf[] = {
      { "Enter", "switch to selected buffer", "Switch to selected buffer" },
      { "Return", "switch to selected buffer", "Switch to selected buffer" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    host_bindings_add_specs(rows, max, count, total, buf,
                            (int)(sizeof(buf) / sizeof(buf[0])));
    return;
  }
  if (strcmp(surface, "about") == 0 || strcmp(surface, "describe") == 0 ||
      strcmp(surface, "describe-command") == 0 ||
      strcmp(surface, "describe-bindings") == 0 ||
      strcmp(surface, "messages") == 0 ||
      strcmp(surface, "samples") == 0 ||
      strcmp(surface, "test-buf") == 0) {
    static const HostBindingSpec refresh[] = {
      { "g", "refresh", "Refresh this help view" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_display_nav(rows, max, count, total, 1);
    if (strcmp(surface, "samples") != 0)
      host_bindings_add_specs(rows, max, count, total, refresh,
                              (int)(sizeof(refresh) / sizeof(refresh[0])));
    return;
  }
  if (strcmp(surface, "man") == 0) {
    static const HostBindingSpec man[] = {
      { "n", "man next section", "Next manual section" },
      { "p", "man previous section", "Previous manual section" },
      { "Tab", "man next link", "Next manual link" },
      { "C-i", "man next link", "Next manual link" },
      { "Shift-Tab", "man previous link", "Previous manual link" },
      { "Enter", "man open link", "Open selected manual link" },
      { "Return", "man open link", "Open selected manual link" },
      { "o", "man open link", "Open selected manual link" },
      { "g", "man refresh", "Refresh manual page" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, man,
                            (int)(sizeof(man) / sizeof(man[0])));
    host_bindings_add_display_nav(rows, max, count, total, 1);
    return;
  }
  if (strcmp(surface, "compare") == 0) {
    static const HostBindingSpec cmp[] = {
      { "Down", "next line", "Move compare cursor down one line" },
      { "C-n", "next line", "Move compare cursor down one line" },
      { "j", "next line", "Move compare cursor down one line" },
      { "n", "next line", "Move compare cursor down one line" },
      { "Up", "previous line", "Move compare cursor up one line" },
      { "C-p", "previous line", "Move compare cursor up one line" },
      { "k", "previous line", "Move compare cursor up one line" },
      { "p", "previous line", "Move compare cursor up one line" },
      { "Space", "scroll down", "Scroll compare view down one page" },
      { "Page_Down", "scroll down", "Scroll compare view down one page" },
      { "PageDown", "scroll down", "Scroll compare view down one page" },
      { "C-v", "scroll down", "Scroll compare view down one page" },
      { "Backspace", "scroll up", "Scroll compare view up one page" },
      { "Page_Up", "scroll up", "Scroll compare view up one page" },
      { "PageUp", "scroll up", "Scroll compare view up one page" },
      { "A-v", "scroll up", "Scroll compare view up one page" },
      { "Home", "buffer start", "Move compare cursor to first line" },
      { "A-<", "buffer start", "Move compare cursor to first line" },
      { "End", "buffer end", "Move compare cursor to last line" },
      { "A->", "buffer end", "Move compare cursor to last line" },
      { "Enter", "compare goto", "Jump to source line in current pane" },
      { "Return", "compare goto", "Jump to source line in current pane" },
      { "RET", "compare goto", "Jump to source line in current pane" },
      { "C-m", "compare goto", "Jump to source line in current pane" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, cmp,
                            (int)(sizeof(cmp) / sizeof(cmp[0])));
    return;
  }
  if (strcmp(surface, "vc") == 0) {
    static const HostBindingSpec vc[] = {
      { "n", "vc next hunk", "Next diff hunk or log entry" },
      { "p", "vc prev hunk", "Previous diff hunk or log entry" },
      { "Tab", "vc next hunk", "Next diff hunk or log entry" },
      { "C-i", "vc next hunk", "Next diff hunk or log entry" },
      { "Shift-Tab", "vc prev hunk", "Previous diff hunk or log entry" },
      { "a", "vc apply hunk", "Apply selected diff hunk" },
      { "Enter", "vc open", "Open source at selected diff hunk" },
      { "Return", "vc open", "Open source at selected diff hunk" },
      { "e", "vc open", "Open source at selected diff hunk" },
      { "o", "vc open", "Open source in other pane" },
      { "q", "bury", "Bury current buffer and switch to next" }
    };

    host_bindings_add_specs(rows, max, count, total, vc,
                            (int)(sizeof(vc) / sizeof(vc[0])));
    host_bindings_add_display_nav(rows, max, count, total, 1);
    return;
  }
  if (strcmp(surface, "search") == 0) {
    host_bindings_add_buffer_edges(rows, max, count, total);
    return;
  }
  if (strcmp(surface, "attention") == 0 ||
      strcmp(surface, "code-sessions") == 0) {
    host_bindings_add_display_nav(rows, max, count, total, 0);
    return;
  }
  if (strcmp(surface, "service") == 0) {
    host_bindings_add_display_nav(rows, max, count, total, 1);
  }
}

int host_key_bindings_collect(Host *h, const char *surface,
                              HostKeyBindingRow *out, int max,
                              int *total_out) {
  int count = 0;
  int total = 0;
  int total_cmds;
  int i;

  if (total_out)
    *total_out = 0;
  if (!h || !surface || !out || max <= 0)
    return 0;
  if (h->profile.loaded) {
    for (i = 0; i < h->profile.n_bindings; i++) {
      const HostProfileBinding *pb = &h->profile.bindings[i];
      const HostCommand *cmd = host_command_find_any(h, pb->command);

      if (cmd && host_profile_binding_matches_surface(pb, surface))
        host_binding_row_add(out, max, &count, &total, pb->key, cmd->name,
                             cmd->description,
                             pb->n_surfaces > 0 ? HOST_BINDING_GROUP_MODE
                                                : HOST_BINDING_GROUP_GLOBAL);
    }
  }
  total_cmds = host_command_total(h);
  for (i = 0; i < total_cmds; i++) {
    const HostCommand *cmd = host_command_at(h, i);
    int group;

    if (!cmd || !cmd->key || !cmd->key[0])
      continue;
    if (!host_binding_command_active(h, surface, cmd))
      continue;
    group = cmd->surfaces == HOST_SURF_ALL ? HOST_BINDING_GROUP_GLOBAL
                                           : HOST_BINDING_GROUP_MODE;
    if (host_binding_vc_mode_key_command(cmd)) {
      if (strcmp(surface, "vc") != 0)
        continue;
      group = HOST_BINDING_GROUP_MODE;
    }
    host_binding_row_add(out, max, &count, &total, cmd->key, cmd->name,
                         cmd->description, group);
  }
  host_bindings_add_local(h, surface, out, max, &count, &total);
  if (count > 1)
    qsort(out, (size_t)count, sizeof(out[0]), host_key_bindings_compare);
  if (total_out)
    *total_out = total;
  return count;
}

static int host_describe_is_prefix(const Host *h, const char *surface,
                                   const char *seq) {
  int total = host_command_total(h);
  size_t n;
  int i;

  if (!seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-x") == 0 || strcmp(seq, "C-h") == 0 ||
      strcmp(seq, "C-c") == 0 || strcmp(seq, "A-g") == 0)
    return 1;
  if (host_profile_binding_prefix_for_surface(h, seq, surface))
    return 1;
  if (h->svc && strcmp(surface, "dir") == 0 && strcmp(seq, "s") == 0)
    return 1;
  n = strlen(seq);
  for (i = 0; i < total; i++) {
    const HostCommand *cmd = host_command_at((Host *)h, i);
    const char *key = cmd ? cmd->key : NULL;

    if (!key || strncmp(key, seq, n) != 0 || key[n] != ' ')
      continue;
    if (host_command_matches_surface(cmd, h, surface))
      return 1;
  }
  return 0;
}


static void host_describe_report(Host *h, const char *key,
                                 const HostCommand *cmd) {
  const char *surface = host_describe_surface(h);
  const char *context = h->svc ? "service" : "core";
  char kbuf[256];
  char cbuf[256];
  char dbuf[512];
  char keycopy[256];
  int found = cmd != NULL;

  snprintf(keycopy, sizeof(keycopy), "%s", key ? key : "");
  log_escape_text(key ? key : "", kbuf, sizeof(kbuf));
  log_escape_text(found ? cmd->name : "", cbuf, sizeof(cbuf));
  log_escape_text(found ? cmd->description : "", dbuf, sizeof(dbuf));
  snprintf(h->host_describe_status, sizeof(h->host_describe_status),
           "%.160s -> %.160s", kbuf[0] ? kbuf : "?",
           found ? cbuf : "unbound");
  printf("info describe_key key=\"%s\" command=\"%s\" desc=\"%s\" "
         "context=\"%s\" mode=%s found=%d\n",
         kbuf, cbuf, dbuf, context, surface, found);
  fflush(stdout);
  snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
           key ? key : "");
  h->host_prompt_cursor = strlen(h->host_prompt_text);
  host_prompt_clear(h, "submit");
  host_describe_key_view_update(h, keycopy, cmd, surface, context, "key");
  h->redraw_needed = 1;
}


int host_describe_key_input(Host *h, const char *seq) {
  char work[256];
  char *p;
  const char *surface;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "describe-key") != 0)
    return 0;
  if (!seq || !seq[0])
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_prompt_clear(h, "cancel");
    return 1;
  }
  surface = host_describe_surface(h);
  if (strcmp(seq, " ") == 0)
    snprintf(work, sizeof(work), "Space");
  else
    snprintf(work, sizeof(work), "%s", seq);
  p = work;
  while (*p) {
    char tok[64];
    size_t n = 0;

    while (*p == ' ' || *p == '\t')
      p++;
    if (!*p)
      break;
    while (*p && *p != ' ' && *p != '\t') {
      if (n + 1 < sizeof(tok))
        tok[n++] = *p;
      p++;
    }
    tok[n] = '\0';
    if (!tok[0])
      continue;
    if (strcmp(tok, " ") == 0)
      snprintf(tok, sizeof(tok), "Space");
    else if (strcmp(tok, "Return") == 0)
      snprintf(tok, sizeof(tok), "Enter");
    if (strcmp(tok, "Escape") == 0 || strcmp(tok, "C-g") == 0) {
      host_prompt_clear(h, "cancel");
      return 1;
    }
    {
      size_t cur = strlen(h->host_describe_capture);
      size_t add = strlen(tok);
      size_t need = cur + (cur > 0 ? 1 : 0) + add;

      if (need >= sizeof(h->host_describe_capture))
        return 1;
      if (cur > 0)
        h->host_describe_capture[cur++] = ' ';
      memcpy(h->host_describe_capture + cur, tok, add + 1);
    }
    snprintf(h->host_prompt_text, sizeof(h->host_prompt_text), "%s",
             h->host_describe_capture);
    h->host_prompt_cursor = strlen(h->host_prompt_text);
    if (host_describe_is_prefix(h, surface, h->host_describe_capture)) {
      char *q = p;

      while (*q == ' ' || *q == '\t')
        q++;
      if (*q)
        continue;
      host_prompt_log(h, "key");
      h->redraw_needed = 1;
      return 1;
    }
    {
      const HostCommand *cmd =
          host_describe_find_command(h, surface, h->host_describe_capture);

      if (cmd) {
        host_describe_report(h, h->host_describe_capture, cmd);
        return 1;
      }
    }
    host_describe_report(h, h->host_describe_capture, NULL);
    return 1;
  }
  return 1;
}


int host_open_describe_key(Host *h) {
  if (!h)
    return 0;
  if (h->host_prompt_active) {
    if (strcmp(h->host_prompt_kind, "describe-key") == 0)
      return 0;
    if (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
        strcmp(h->host_prompt_kind, "code-steer") != 0)
      host_prompt_clear(h, "cancel");
  }
  h->host_describe_capture[0] = '\0';
  host_prompt_open(h, "describe-key", "", "", "", "");
  printf("info describe_key_prompt active=1 mode=%s context=%s event=open\n",
         host_describe_surface(h), h->svc ? "service" : "core");
  fflush(stdout);
  return 1;
}


int host_pane_base_rows(const ServicePane *p) {
  int rows;

  if (!p)
    return 1;
  rows = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
  if (rows < 1)
    rows = 1;
  return rows;
}


/* A pane whose bound service entry is a Dir listing uses its pinned full
 * path header row as the modeline equivalent (no separate modeline row). */
int host_pane_is_dir(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !p || !h->svc || !p->view)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  e = service_view_find_entry(v, p->view);
  return e && e->surface && strcmp(e->surface, "dir") == 0;
}


/* Top renders its procps summary as the top content line, which already
 * starts with "top - ..."; like Dir's path header, it needs no separate pane
 * modeline row. */
int host_pane_is_processes(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !p || !h->svc || !p->view)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  e = service_view_find_entry(v, p->view);
  return host_entry_is_processes(e);
}


/* A pane whose bound service entry is a shell/compile output view. */
static int host_pane_is_output(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !p || !h->svc || !p->view)
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  e = service_view_find_entry(v, p->view);
  return host_entry_is_output(e);
}


/* Trailing busy/done footer content row for a shell/compile output pane (todo
 * 152; Bred .shell-exit-w sits at the end of the content). The row is rendered
 * after the final output line and scrolls with it; it is omitted only when the
 * clipped pane has no room for modeline+body. */
int host_pane_output_footer_rows(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  int base;
  int eff;
  int mr;

  if (!h || !p || !host_pane_is_output(h, p))
    return 0;
  if (host_utility_view_visible_on_pane(h, p))
    return 0;
  v = h->svc ? service_client_view(h->svc) : NULL;
  e = v && p->view ? service_view_find_entry(v, p->view) : NULL;
  if (host_entry_is_interactive_shell(e))
    return 0;
  base = host_pane_base_rows(p);
  eff = base;
  if (p->rows > 0 && p->rows < eff)
    eff = p->rows;
  mr = host_pane_modeline_rows(h, p);
  return eff - mr >= 2 ? 1 : 0;
}


/* Validated per-pane modeline row count from additive layout viewport
 * metadata, falling back to deterministic host values when absent/invalid.
 * Dir panes have modeline_rows=0 (their path header is the top line); all
 * other panes draw exactly HOST_PANE_MODELINE_ROWS top modeline row. */
int host_pane_modeline_hidden(const Host *h, const ServicePane *p) {
  int kind;

  if (!h || !p)
    return 0;
  kind = host_special_pane_builtin_kind(h, p);
  if (kind == HOST_SPECIAL_VIEW_SEARCH)
    return 1;
  if (kind == HOST_SPECIAL_VIEW_BUFFERS && h->buflist.prompt_mode)
    return 1;
  return 0;
}


int host_pane_modeline_rows(const Host *h, const ServicePane *p) {
  int base = host_pane_base_rows(p);
  int is_dir = host_pane_is_dir(h, p);
  int is_proc = host_pane_is_processes(h, p);

  if (h && p && host_utility_view_visible_on_pane(h, p))
    return base >= HOST_PANE_MODELINE_ROWS ? HOST_PANE_MODELINE_ROWS : base;
  if (host_pane_modeline_hidden(h, p))
    return 0;
  if (is_dir || is_proc) {
    (void)p;
    return 0;
  }
  if (p && p->modeline_rows == HOST_PANE_MODELINE_ROWS &&
      base >= HOST_PANE_MODELINE_ROWS)
    return p->modeline_rows;
  return base >= HOST_PANE_MODELINE_ROWS ? HOST_PANE_MODELINE_ROWS : base;
}


/* Body content rows below the pane's top line (host geometry; service pane
 * rect rows/viewport_rows keep their wire meaning). Consumes validated
 * additive content_rows metadata when it partitions base rows consistently,
 * else derives the fallback value. Dir panes accept modeline_rows=0/
 * content_rows=rows and subtract their fixed path header row for the visible
 * listing body rows; non-Dir keeps rows-minus-modeline. */
int host_question_ui_panel_rows(const Host *h, const ServicePane *p) {
  (void)h;
  (void)p;
  return 0; /* questions are transcript rows now, not a pinned panel */
}

#if 0
int host_question_ui_panel_rows_old(const Host *h, const ServicePane *p) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const ServiceQuestion *q;
  int total;

  if (!h || !p || !h->svc || h->host_prompt_active)
    return 0;
  v = service_client_view(h->svc);
  if (!v || p != service_active_pane(v))
    return 0;
  e = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (!e || !host_entry_is_code(e))
    return 0;
  if (host_question_ui_sync((Host *)h, e)) {
    q = host_question_ui_question(h, e);
    if (!q)
      return 0;
    total = host_question_ui_row_count(h, q);
    return total > 0 ? total + 1 : 0; /* + one blank separator row above */
  }
  if (h->host_question_ui_record.id && e->id &&
      strcmp(h->host_question_ui_record_view, e->id) == 0) {
    total = host_question_ui_row_count(h, &h->host_question_ui_record);
    return total > 0 ? total + 1 : 0;
  }
  return 0;
}
#endif

int host_pane_content_rows(const Host *h, const ServicePane *p) {
  int base = host_pane_base_rows(p);
  int mr = host_pane_modeline_rows(h, p);
  int rows = base - mr;
  int is_dir = host_pane_is_dir(h, p);

  if (p && p->content_rows >= 0 && p->content_rows <= base &&
      p->content_rows == base - mr)
    rows = p->content_rows;
  if (is_dir && !(h && p && host_utility_view_visible_on_pane(h, p)))
    rows -= 1;
  return rows > 0 ? rows : 1;
}


/* Rows actually available to render below the top chrome inside the clipped
 * pane rect; zero for tiny one-row panes so the modeline is still visible
 * without overlapping content. */
int host_pane_render_rows(const Host *h, const ServicePane *p) {
  int mr;
  int extra;
  int rows;
  int avail;

  if (!p || (h && h->line_h <= 0))
    return 0;
  mr = host_pane_modeline_rows(h, p);
  extra = host_pane_is_dir(h, p) &&
                  !(h && p && host_utility_view_visible_on_pane(h, p))
              ? 1
              : 0;
  rows = host_pane_base_rows(p) - mr - extra;
  avail = p->rows - mr - extra;
  if (avail < 0)
    avail = 0;
  if (rows > avail)
    rows = avail;
  return rows > 0 ? rows : 0;
}


/* Effective visible content viewport for a service pane after host-side row
 * reservations: the bottom-anchored Code Prompt/Steer panel, inline y/n
 * confirm rows, the goto-line band, and the pinned Dir path header. Shares
 * the exact reservation math between pane drawing (host_render.c) and
 * scrollbar geometry/hit-testing (host_render.c + host_input.c), so a
 * reserved row is never drawn over by a scrollbar or click-through.
 * Returns the visible content row count (0 when the pane has no content
 * rows to render). */
int host_pane_content_viewport(const Host *h, const ServiceView *v,
                               const ServicePane *p, int y0, int y1,
                               int is_dir, int *out_content_y0,
                               int *out_body_y0, int *out_content_bottom) {
  int line_h = h && h->line_h > 0 ? h->line_h : 1;
  int rows = host_pane_render_rows(h, p);
  int content_y0 = y0 + host_pane_modeline_rows(h, p) * line_h;
  int body_y0;
  int content_bottom;

  if (content_y0 > y1)
    content_y0 = y1;
  if (rows < 1) {
    if (out_content_y0)
      *out_content_y0 = content_y0;
    if (out_body_y0)
      *out_body_y0 = content_y0;
    if (out_content_bottom)
      *out_content_bottom = content_y0;
    return 0;
  }
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p)) {
    int shift = host_prompt_panel_shift_rows(h, p);

    if (!host_prompt_panel_bottom_kind(h))
      content_y0 += shift * line_h;
    rows -= shift;
    if (rows < 1)
      rows = 1;
  }
  if (h && h->host_prompt_active &&
      host_prompt_is_yesno(h->host_prompt_kind) &&
      p == host_confirm_pane(h)) {
    int shift = host_confirm_shift_rows(h, p);

    content_y0 += shift * line_h;
    rows -= shift;
    if (rows < 1)
      rows = 1;
  }
  else if (host_prompt_inline_goto_line(h) && v &&
           p == service_active_pane(v)) {
    content_y0 += line_h;
    rows -= 1;
    if (rows < 1)
      rows = 1;
  }
  body_y0 = content_y0 + (is_dir ? line_h : 0);
  content_bottom = body_y0 + rows * line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (out_content_y0)
    *out_content_y0 = content_y0;
  if (out_body_y0)
    *out_body_y0 = body_y0;
  if (out_content_bottom)
    *out_content_bottom = content_bottom;
  return rows;
}


int host_local_content_rows(const Host *h) {
  int rows = h && h->vis_rows > 0 ? h->vis_rows : 1;

  if (h && h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes == 0 && rows > HOST_PANE_MODELINE_ROWS)
      rows -= HOST_PANE_MODELINE_ROWS;
  }
  return rows > 0 ? rows : 1;
}


int host_local_content_y0(const Host *h) {
  if (!h)
    return 0;
  return h->content_top + HOST_PANE_MODELINE_ROWS * h->line_h;
}


int host_pane_modeline_y0(const Host *h, const ServicePane *p) {
  int y;

  if (!h)
    return 0;
  if (!p)
    return h->content_top;
  y = h->content_top + p->y * h->line_h;
  if (y < h->content_top)
    y = h->content_top;
  return y;
}


static const ServicePane *host_pane_for_entry(const ServiceView *v,
                                              const ServiceViewEntry *e) {
  int i;

  if (!v || !e || !e->id)
    return NULL;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (p->view && strcmp(p->view, e->id) == 0 &&
        v->active_pane && p->id && strcmp(p->id, v->active_pane) == 0)
      return p;
  }
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];

    if (p->view && strcmp(p->view, e->id) == 0)
      return p;
  }
  return NULL;
}


static int host_reveal_send_xy(Host *h, const char *kind, const ServicePane *p,
                               const char *view, int target, int point_col,
                               int first, int rows, int old_x, int max_x,
                               int viewport_cols, int scroll_x, int has_x,
                               int scroll_y, int has_y) {
  char pane_esc[128];
  char view_esc[160];
  char fields[512];
  size_t used;

  if (!h || !h->svc || !p || !p->id || !p->id[0])
    return 0;
  if (!has_x && (!has_y || scroll_y == first))
    return 0;
  if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0)
    return 0;
  if (json_escape_string(view ? view : "", view_esc, sizeof(view_esc)) != 0)
    return 0;
  if (has_y) {
    printf("info service_reveal kind=%s pane=%s view=%s target=%d "
           "first_line=%d rows=%d y=%d\n",
           kind ? kind : "", p->id, view ? view : "", target, first, rows,
           scroll_y);
    fflush(stdout);
  }
  if (has_x) {
    printf("info service_hscroll kind=%s pane=%s view=%s target_col=%d "
           "old_x=%d x=%d max_x=%d viewport_cols=%d\n",
           kind ? kind : "", p->id, view ? view : "", point_col, old_x,
           scroll_x, max_x, viewport_cols);
    fflush(stdout);
  }
  /* Absolute x/y keeps host-clamped coordinates authoritative across tab
   * switches and stale pane scroll values. */
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", pane_esc);
  used = strlen(fields);
  if (has_x)
    used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                             ",\"x\":%d", scroll_x);
  if (has_y && scroll_y != first)
    (void)snprintf(fields + used, sizeof(fields) - used, ",\"y\":%d",
                   scroll_y);
  return host_send_window_request(h, "view-scroll", fields);
}


static int host_reveal_send(Host *h, const char *kind, const ServicePane *p,
                            const char *view, int target, int first,
                            int rows, int scroll_y) {
  return host_reveal_send_xy(h, kind, p, view, target, 0, first, rows, 0, 0,
                             0, 0, 0, scroll_y, scroll_y != first);
}


void host_reveal_cursor(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServicePane *p;
  int line;
  int first;
  int rows;
  int target_y;
  int has_y = 0;
  int cols;
  int max_x;
  int old_x;
  int target_x;
  int has_x;
  int col;

  if (!h || !h->svc || h->suppress_cursor_reveal)
    return;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_text_editable(ae))
    return;
  p = host_pane_for_entry(v, ae);
  if (!p)
    return;
  line = ae->point_line;
  if (line < 0)
    line = 0;
  first = p->first_line;
  rows = host_pane_content_rows(h, p);
  if (host_entry_is_output(ae) && host_pane_output_footer_rows(h, p) > 0 &&
      rows > 1)
    rows--; /* keep the trailing footer content line visible at end */
  target_y = first;
  if (h->opt.windowed_view && h->windowed_on &&
      (line < first || line >= first + rows)) {
    target_y = line < first ? line : line - rows + 1;
    if (target_y < 0)
      target_y = 0;
    has_y = target_y != first;
  }
  cols = host_pane_content_cols_for(h, p, ae);
  max_x = host_pane_max_scroll_x(h, v, p, ae);
  old_x = host_pane_scroll_x_clamped(h, v, p, ae);
  col = host_service_cursor_display_col(h, v, ae, &line, NULL, NULL);
  target_x = old_x;
  if (col < old_x)
    target_x = col;
  else if (col >= old_x + cols)
    target_x = col - cols + 1;
  if (target_x < 0)
    target_x = 0;
  if (target_x > max_x)
    target_x = max_x;
  has_x = target_x != old_x;
  if (!has_x && !has_y)
    return;
  (void)host_reveal_send_xy(h, "cursor", p, ae->id ? ae->id : "", line, col,
                            first, rows, old_x, max_x, cols, target_x, has_x,
                            target_y, has_y);
}


void host_reveal_selection(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServicePane *p;
  const char *kind = NULL;
  int target;
  int first;
  int rows;
  int line;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae)
    return;
  if (host_entry_is_processes(ae)) {
    kind = "processes";
    target = ae->processes.cursor_row;
  }
  else if (!h->opt.windowed_view || !h->windowed_on)
    return;
  else if (host_entry_is_dir(ae)) {
    kind = "dir";
    target = ae->listing_cursor;
  }
  else if (host_entry_is_code(ae)) {
    kind = "code";
    target = host_code_row_selected_index(ae);
  }
  else
    return;
  if (target < 0)
    return;
  p = host_pane_for_entry(v, ae);
  if (!p)
    return;
  first = p->first_line;
  rows = host_pane_content_rows(h, p);
  if (kind && strcmp(kind, "processes") == 0) {
    rows -= host_processes_header_rows(&ae->processes);
    if (rows < 1)
      rows = 1;
  }
  if (target >= first && target < first + rows)
    return;
  line = target < first ? target : target - rows + 1;
  if (line < 0)
    line = 0;
  (void)host_reveal_send(h, kind, p, ae->id ? ae->id : "", target, first,
                         rows, line);
}


void host_reveal_after_op(Host *h, const char *op,
                                 const char *fields_json) {
  if (!h || !h->svc || !op)
    return;
  if (strcmp(op, "view-scroll") == 0)
    return;
  if (strcmp(op, "code-row") == 0) {
    if (!service_client_last_ok(h->svc))
      return;
    host_reveal_cursor(h);
    // Only row navigation changes selection; toggle-details and other
    // actions must leave the viewport where it is instead of revealing a
    // stale selected row elsewhere in the transcript.
    if (h->opt.windowed_view && h->windowed_on && fields_json &&
        (strstr(fields_json, "\"action\":\"move\"") ||
         strstr(fields_json, "\"action\":\"select\"")))
      host_reveal_selection(h);
    return;
  }
  if (strcmp(op, "open-file") == 0 || strcmp(op, "dir") == 0) {
    if (!service_client_last_ok(h->svc))
      return;
    host_reveal_cursor(h);
    if (h->opt.windowed_view && h->windowed_on)
      host_reveal_selection(h);
  }
  if (strcmp(op, "processes") == 0) {
    if (!service_client_last_ok(h->svc))
      return;
    if (fields_json && (strstr(fields_json, "\"action\":\"move\"") ||
                        strstr(fields_json, "\"action\":\"select\"")))
      host_reveal_selection(h);
  }
  (void)fields_json;
}


/* Resolve the active buffer's working directory to a canonical absolute path
 * for per-directory Code targeting. */
static int host_code_active_work_abs(const Host *h, char *out, size_t cap) {
  char cur[1024];
  char resolved[4096];

  if (!h || !out || cap == 0)
    return 0;
  out[0] = '\0';
  (void)host_active_current_dir(h, cur, sizeof(cur));
  if (!cur[0])
    snprintf(cur, sizeof(cur), "%s", ".");
  (void)host_current_dir_abs(h, cur, out, cap);
  if (out[0] && realpath(out, resolved))
    snprintf(out, cap, "%s", resolved);
  return out[0] ? 1 : 0;
}

static int host_code_entry_matches_work(const Host *h, const ServiceViewEntry *e,
                                        const char *work_abs) {
  char abs[4096];
  char resolved[4096];
  char target[4096];

  if (!e || !work_abs || !work_abs[0] || !e->current_dir ||
      !e->current_dir[0])
    return 0;
  (void)host_current_dir_abs(h, e->current_dir, abs, sizeof(abs));
  if (realpath(abs, resolved) && realpath(work_abs, target))
    return strcmp(resolved, target) == 0;
  return strcmp(abs, work_abs) == 0;
}

/* Find a Code entry: focused Code first, then (when want is empty) the Code
 * entry whose workspace matches the active buffer's directory. Explicit want
 * lookup stays exact by session id. */
static const ServiceViewEntry *host_find_code_entry(Host *h, const char *want,
                                                    char *session_out,
                                                    size_t scap,
                                                    char *view_out,
                                                    size_t vcap) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  char work_abs[4096];
  int have_work = 0;
  int i;

  if (!h->svc)
    return NULL;
  v = service_client_view(h->svc);
  e = service_active_entry(v);
  if (host_entry_is_code(e) && e->session_id && e->session_id[0] &&
      (!want || !want[0] || strcmp(e->session_id, want) == 0)) {
    if (session_out)
      snprintf(session_out, scap, "%s", e->session_id);
    if (view_out)
      snprintf(view_out, vcap, "%s", e->id ? e->id : "");
    return e;
  }
  if (!want || !want[0])
    have_work = host_code_active_work_abs(h, work_abs, sizeof(work_abs));
  for (i = 0; i < v->n_entries; i++) {
    e = &v->entries[i];
    if (!host_entry_is_code(e) || !e->session_id || !e->session_id[0])
      continue;
    if (want && want[0]) {
      if (strcmp(e->session_id, want) != 0)
        continue;
    }
    else if (!have_work || !host_code_entry_matches_work(h, e, work_abs)) {
      continue;
    }
    if (session_out)
      snprintf(session_out, scap, "%s", e->session_id);
    if (view_out)
      snprintf(view_out, vcap, "%s", e->id ? e->id : "");
    return e;
  }
  return NULL;
}


static const char *host_dir_selection(const ServiceViewEntry *e, char *buf,
                                      size_t cap) {
  buf[0] = '\0';
  if (!e)
    return buf;
  if (e->listing_selection_path && e->listing_selection_path[0]) {
    snprintf(buf, cap, "%s", e->listing_selection_path);
    if (strcmp(buf, ".") == 0)
      buf[0] = '\0';
    return buf;
  }
  {
    const char *line = service_entry_line_at(e, e->listing_cursor);

    if (!line && e->listing_selection_row >= 0)
      line = service_entry_line_at(e, e->listing_selection_row);
    if (line) {
      size_t n = 0;

      while (line[n] && line[n] != ' ' && line[n] != '\t' && n + 1 < cap) {
        buf[n] = line[n];
        n++;
      }
      buf[n] = '\0';
      if (strcmp(buf, "..") == 0)
        buf[0] = '\0';
    }
    else if (e->listing_selection_name && e->listing_selection_name[0]) {
      snprintf(buf, cap, "%s", e->listing_selection_name);
    }
  }
  return buf;
}


/* Dir actions take child-relative paths (the service joins them onto the
 * listing path), while listing marks/selection use workspace-relative paths.
 * Strip the current listing prefix here for prompt targets. */
static const char *host_dir_child_selection(const ServiceViewEntry *e,
                                            char *buf, size_t cap) {
  const char *sel;
  const char *lp;
  size_t n;

  sel = host_dir_selection(e, buf, cap);
  if (!sel[0])
    return sel;
  lp = e && e->listing_path && e->listing_path[0] ? e->listing_path : ".";
  if (strcmp(lp, ".") == 0)
    return sel;
  if (strcmp(lp, "/") == 0) {
    if (sel[0] == '/' && sel[1] != '\0')
      return sel + 1;
    return sel;
  }
  n = strlen(lp);
  if (strncmp(sel, lp, n) == 0 && sel[n] == '/' && sel[n + 1] != '\0')
    return sel + n + 1;
  return sel;
}


static int host_dir_is_marked(const ServiceViewEntry *e, const char *path) {
  int i;

  if (!e || !path || !path[0])
    return 0;
  for (i = 0; i < e->n_listing_marks; i++) {
    if (e->listing_marks[i] && strcmp(e->listing_marks[i], path) == 0)
      return 1;
  }
  return 0;
}


/* Electron's Dir `t` toggles marks for every visible listing row. The service
 * `dir mark` action toggles one explicit child path, so send one request per
 * visible non-parent row (this also preserves marks outside the current
 * filter/listing). Windowed listings only carry the window row subset: filter
 * to the pane viewport and snapshot names before sending (each response
 * replaces the parsed view/entry pointers). */
static void host_dir_toggle_marks(Host *h, const ServiceViewEntry *e,
                                  const char *view) {
  char fields[1024];
  char name[512];
  char esc[512];
  const ServicePane *p = NULL;
  char **names = NULL;
  int n_names = 0;
  int vp_first = 0;
  int vp_rows = 0;
  int filter_vp = 0;
  int i;

  if (!e)
    return;
  if (h && h->windowed_on && e->has_window && h->svc) {
    p = host_pane_for_entry(service_client_view(h->svc), e);
    if (p) {
      vp_first = p->first_line;
      vp_rows = host_pane_content_rows(h, p);
      filter_vp = 1;
    }
  }
  if (e->n_rows > 0)
    names = calloc((size_t)e->n_rows, sizeof(char *));
  if (names) {
    for (i = 0; i < e->n_rows; i++) {
      const ServiceRow *r = &e->rows[i];
      const char *n = NULL;

      if (filter_vp && (r->row < vp_first || r->row >= vp_first + vp_rows))
        continue;
      if (r->n_cells > 0 && r->cells[0].text && r->cells[0].text[0]) {
        n = r->cells[0].text;
      }
      else if (r->text && r->text[0]) {
        size_t k = 0;

        while (r->text[k] && r->text[k] != ' ' && r->text[k] != '\t' &&
               k + 1 < sizeof(name)) {
          name[k] = r->text[k];
          k++;
        }
        name[k] = '\0';
        n = name;
      }
      if (!n || !n[0])
        continue;
      names[n_names] = strdup(n);
      if (names[n_names])
        n_names++;
    }
  }
  for (i = 0; i < n_names; i++) {
    if (json_escape_string(names[i], esc, sizeof(esc)) == 0) {
      snprintf(fields, sizeof(fields),
               "\"action\":\"mark\",\"path\":\"%s\",\"view\":\"%s\"", esc,
               view);
      host_send_window_request(h, "dir", fields);
    }
    free(names[i]);
  }
  free(names);
}


/* Buffer start/end tokens are shared by Dir/Code buffer edges and editable
 * core apply keys. Return 1 for end, 0 for start, -1 when not an edge token. */
static int host_buffer_edge_token(const char *tok) {
  if (!tok)
    return -1;
  if (strcmp(tok, "A->") == 0 || strcmp(tok, "End") == 0)
    return 1;
  if (strcmp(tok, "A-<") == 0 || strcmp(tok, "Home") == 0)
    return 0;
  return -1;
}


static int host_dir_buffer_edge(Host *h, const ServiceViewEntry *e, int end) {
  char fields[1024];
  char view[128];

  if (!h || !e)
    return 0;
  if (json_escape_string(e->id ? e->id : "", view, sizeof(view)) != 0)
    return 0;
  h->axis_pending_dy = 0;
  h->axis_accum_y = 0.0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"move\",\"delta\":%d,\"view\":\"%s\"",
           end ? HOST_BUFFER_EDGE_DELTA : -HOST_BUFFER_EDGE_DELTA, view);
  return host_send_window_request(h, "dir", fields);
}


static int host_scroll_to_edge(Host *h, int end) {
  const ServiceViewEntry *ae = NULL;
  const ServiceView *v;
  int lines;
  int max_scroll;

  if (!h)
    return 0;
  h->axis_pending_dy = 0;
  h->axis_accum_y = 0.0;
  if (h->svc) {
    const ServicePane *p;

    v = service_client_view(h->svc);
    if (!v)
      return 0;
    ae = service_active_entry(v);
    p = service_active_pane(v);
    if (v->n_panes > 0) {
      char pane_esc[128];
      char fields[256];

      if (!p || !p->id || !p->id[0])
        return 0;
      if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0)
        return 0;
      lines = ae ? service_entry_line_count(ae) : 1;
      if (ae && host_entry_is_output(ae) &&
          host_pane_output_footer_rows(h, p) > 0)
        lines++; /* trailing footer content line */
      {
        int pane_rows = host_pane_content_rows(h, p);

        if (ae && host_entry_is_processes(ae))
          pane_rows = host_processes_table_rows(&ae->processes, pane_rows);
        max_scroll = lines - pane_rows;
      }
      if (max_scroll < 0)
        max_scroll = 0;
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", pane_esc,
               end ? max_scroll : 0);
      return host_send_window_request(h, "view-scroll", fields);
    }
    if (h->windowed_on)
      lines = ae ? service_entry_line_count(ae) : 1;
    else
      lines = v->has_buffer && v->buffer_text
                  ? count_lines(v->buffer_text, strlen(v->buffer_text)) : 1;
    {
      int local_rows = host_local_content_rows(h);

      max_scroll = lines > local_rows ? lines - local_rows : 0;
    }
    h->scroll_top = end ? max_scroll : 0;
    h->redraw_needed = 1;
    return 1;
  }
  if (!h->core)
    return 0;
  if (slice_current_index(h->core) >= 0)
    lines = count_lines(slice_current_text(h->core),
                        strlen(slice_current_text(h->core)));
  else
    lines = 1;
  max_scroll = lines > h->vis_rows ? lines - h->vis_rows : 0;
  h->scroll_top = end ? max_scroll : 0;
  h->redraw_needed = 1;
  return 1;
}


/* M7-T10: Electron sortBy toggles direction when the same field is pressed
 * again and defaults when switching fields. The service M7-T6 sort op takes
 * toggle:true for that; time always carries toggle:true (default time-desc,
 * repeated presses flip), while name/size send bare legacy values on a field
 * switch (preserving existing M6/M7-T5 requests/listings) and toggle:true on
 * a repeated press. */
static int host_dir_sort_same_field(const char *sort, const char *value) {
  size_t n;

  if (!sort || !sort[0] || !value || !value[0])
    return 0;
  n = strcspn(sort, "-");
  return strlen(value) == n && strncmp(sort, value, n) == 0;
}


static int host_dir_sort_request(Host *h, const ServiceViewEntry *e,
                                 const char *value) {
  char fields[1024];
  char view[128];
  int toggle;

  if (!h || !e || !value || !value[0])
    return 0;
  if (json_escape_string(e->id ? e->id : "", view, sizeof(view)) != 0)
    return 0;
  toggle = host_dir_sort_same_field(e->listing_sort, value) ||
           strcmp(value, "time") == 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"sort\",\"value\":\"%s\",\"view\":\"%s\"%s",
           value, view, toggle ? ",\"toggle\":true" : "");
  return host_send_window_request(h, "dir", fields);
}


static void host_dir_trim_copy(const char *src, char *out, size_t cap) {
  const char *p = src ? src : "";
  size_t n;

  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n')
    p++;
  n = strlen(p);
  while (n > 0 && (p[n - 1] == ' ' || p[n - 1] == '\t' ||
                   p[n - 1] == '\r' || p[n - 1] == '\n'))
    n--;
  if (cap == 0)
    return;
  if (n >= cap)
    n = cap - 1;
  memcpy(out, p, n);
  out[n] = '\0';
}


/* Validate a chmod mode prompt before sending it. The service remains the
 * authoritative parser; this gives immediate feedback and keeps invalid mode
 * text out of logs and requests. Returns 1 and the trimmed validated mode. */
int host_dir_mode_valid(const char *raw, char *out, size_t cap) {
  char trimmed[256];
  size_t len, i;
  int all_digits = 1;
  int all_octal = 1;
  int has_op = 0;

  if (!raw || !out || cap == 0)
    return 0;
  host_dir_trim_copy(raw, trimmed, sizeof(trimmed));
  len = strlen(trimmed);
  if (len == 0 || len > 256)
    return 0;
  for (i = 0; i < len; i++) {
    unsigned char c = (unsigned char)trimmed[i];

    if (c < 0x20 || c == 0x7f)
      return 0;
    if (c < '0' || c > '9')
      all_digits = 0;
    if (c < '0' || c > '7')
      all_octal = 0;
  }
  if (all_digits) {
    if (!all_octal || len > 4)
      return 0;
  }
  else {
    static const char allowed[] = "ugoa+-=,rwxXst";

    if (trimmed[0] == ',' || trimmed[len - 1] == ',')
      return 0;
    for (i = 0; i < len; i++) {
      if (!strchr(allowed, trimmed[i]))
        return 0;
      if (trimmed[i] == '+' || trimmed[i] == '-' || trimmed[i] == '=')
        has_op = 1;
      if (trimmed[i] == ',' && i > 0 && trimmed[i - 1] == ',')
        return 0;
    }
    if (!has_op)
      return 0;
  }
  if (len + 1 > cap)
    return 0;
  memcpy(out, trimmed, len + 1);
  return 1;
}


int host_dir_parse_bool_word(const char *s, int *out) {
  if (!s || !out || !s[0])
    return 0;
  if (strcmp(s, "1") == 0 || strcmp(s, "true") == 0 ||
      strcmp(s, "on") == 0 || strcmp(s, "yes") == 0) {
    *out = 1;
    return 1;
  }
  if (strcmp(s, "0") == 0 || strcmp(s, "false") == 0 ||
      strcmp(s, "off") == 0 || strcmp(s, "no") == 0) {
    *out = 0;
    return 1;
  }
  return 0;
}


void host_dir_op_log(Host *h, const char *action, const char *source,
                            const char *target, const char *mode,
                            const char *link_target, int ok, int response_ok,
                            const char *code, const char *reason,
                            int have_response) {
  const ServiceDirResponse *dr =
      have_response && h && h->svc
          ? service_client_last_dir_response(h->svc) : NULL;
  const char *a = dr && dr->action && dr->action[0]
                      ? dr->action : (action ? action : "");
  const char *t = dr && dr->target && dr->target[0]
                      ? dr->target : (target ? target : "");
  const char *m = dr && dr->mode && dr->mode[0]
                      ? dr->mode : (mode ? mode : "");
  const char *l = dr && dr->link_target && dr->link_target[0]
                      ? dr->link_target : (link_target ? link_target : "");
  int sh = dr && dr->has_show_hidden ? dr->show_hidden : -1;
  int sb = dr && dr->has_show_backups ? dr->show_backups : -1;
  char abuf[128], tbuf[512], mbuf[128], lbuf[512], cbuf[128], rbuf[160];

  log_escape_text(a, abuf, sizeof(abuf));
  log_escape_text(t, tbuf, sizeof(tbuf));
  log_escape_text(m, mbuf, sizeof(mbuf));
  log_escape_text(l, lbuf, sizeof(lbuf));
  log_escape_text(code ? code : "", cbuf, sizeof(cbuf));
  log_escape_text(reason ? reason : "", rbuf, sizeof(rbuf));
  printf("info host_dir_op action=%s source=%s target=\"%s\" mode=%s "
         "link_target=\"%s\" show_hidden=%d show_backups=%d ok=%d "
         "response_ok=%d code=%s reason=%s\n",
         abuf, source ? source : "", tbuf, mbuf, lbuf, sh, sb, ok,
         response_ok, cbuf, rbuf);
  fflush(stdout);
}


static int host_dir_visibility_request(Host *h, const ServiceViewEntry *e,
                                       const char *action,
                                       const char *source) {
  char fields[512];
  char view[128];
  int ok, response_ok;
  const char *code;

  if (!h || !e || !action)
    return 0;
  if (json_escape_string(e->id ? e->id : "", view, sizeof(view)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"action\":\"%s\",\"view\":\"%s\"",
           action, view);
  ok = host_send_window_request(h, "dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_dir_op_log(h, action, source, "", "", "", ok, response_ok, code,
                  ok ? (response_ok ? "" : "response_error") : "send_failed",
                  1);
  return ok;
}


static int host_dir_mark_child(const ServiceViewEntry *e, const char *mark,
                               char *out, size_t cap) {
  const char *lp;
  size_t n;

  if (!mark || !mark[0] || !out || cap == 0)
    return 0;
  lp = e && e->listing_path && e->listing_path[0] ? e->listing_path : ".";
  if (strcmp(lp, ".") == 0) {
    snprintf(out, cap, "%s", mark);
    return 1;
  }
  if (strcmp(lp, "/") == 0) {
    if (mark[0] == '/' && mark[1] != '\0') {
      snprintf(out, cap, "%s", mark + 1);
      return 1;
    }
    return 0;
  }
  n = strlen(lp);
  if (strncmp(mark, lp, n) == 0 && mark[n] == '/' && mark[n + 1]) {
    snprintf(out, cap, "%s", mark + n + 1);
    return 1;
  }
  return 0;
}


static int host_dir_collect_marked_children(const ServiceViewEntry *e,
                                            char out[][512], int max) {
  int i, n = 0;

  if (!e || !out || max <= 0)
    return 0;
  for (i = 0; i < e->n_listing_marks && n < max; i++) {
    char child[512];

    if (host_dir_mark_child(e, e->listing_marks[i], child, sizeof(child)))
      snprintf(out[n++], 512, "%s", child);
  }
  return n;
}


static int host_dir_touch_one(Host *h, const char *view, const char *path,
                              const char *source) {
  char fields[2048], epath[1024];
  int ok, response_ok;
  const char *code;

  if (json_escape_string(path ? path : "", epath, sizeof(epath)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"touch\",\"path\":\"%s\",\"view\":\"%s\"", epath,
           view);
  ok = host_send_window_request(h, "dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  host_dir_op_log(h, "touch", source, path ? path : "", "", "", ok,
                  response_ok, code,
                  ok ? (response_ok ? "" : "response_error") : "send_failed",
                  1);
  return ok;
}


static int host_dir_touch_action(Host *h, const ServiceViewEntry *e,
                                 const char *source) {
  char view[128];
  char child[512];
  char paths[64][512];
  int npaths, i, sent = 0;

  if (!h || !e || !host_entry_is_dir(e))
    return 0;
  if (json_escape_string(e->id ? e->id : "", view, sizeof(view)) != 0)
    return 0;
  if (e->n_listing_marks > 0) {
    npaths = host_dir_collect_marked_children(e, paths, 64);
    if (npaths <= 0) {
      host_dir_op_log(h, "touch", source, "", "", "", 0, 0, "",
                      "no_visible_marks", 0);
      return 0;
    }
    for (i = 0; i < npaths; i++)
      if (host_dir_touch_one(h, view, paths[i], source))
        sent++;
    return sent;
  }
  host_dir_child_selection(e, child, sizeof(child));
  if (!child[0]) {
    host_dir_op_log(h, "touch", source, "", "", "", 0, 0, "",
                    "no_selection", 0);
    return 0;
  }
  return host_dir_touch_one(h, view, child, source);
}


static void host_dir_mode_prefill(Host *h, const ServiceViewEntry *e,
                                  const char *sel_ws, char *out,
                                  size_t cap) {
  char full[4096];
  struct stat st;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  (void)e;
  if (!h || !sel_ws || !sel_ws[0])
    return;
  if (sel_ws[0] == '/')
    snprintf(full, sizeof(full), "%s", sel_ws);
  else {
    if (!h->opt.work_dir || !h->opt.work_dir[0] || !h->host_file_root[0])
      return;
    if (host_path_join(full, sizeof(full), h->host_file_root, sel_ws) != 0)
      return;
  }
  if (stat(full, &st) == 0)
    snprintf(out, cap, "%04o", (unsigned)(st.st_mode & 07777));
}


static int host_dir_chmod_prompt_open(Host *h, const ServiceViewEntry *e,
                                      const char *source) {
  char child[512];
  char sel[512];
  char prefill[64];
  char paths[64][512];
  int marked = 0;

  if (!h || !e || !host_entry_is_dir(e))
    return 0;
  prefill[0] = '\0';
  if (e->n_listing_marks > 0 &&
      host_dir_collect_marked_children(e, paths, 64) > 0) {
    marked = 1;
    snprintf(child, sizeof(child), "marks");
  }
  else {
    host_dir_child_selection(e, child, sizeof(child));
    if (!child[0]) {
      host_dir_op_log(h, "chmod", source, "", "", "", 0, 0, "",
                      "no_selection", 0);
      return 0;
    }
    host_dir_selection(e, sel, sizeof(sel));
    host_dir_mode_prefill(h, e, sel, prefill, sizeof(prefill));
  }
  host_prompt_open(h, "dir-chmod", child, e->id ? e->id : "", "", prefill);
  h->host_prompt_dir_marks = marked;
  host_dir_op_log(h, "chmod", source, marked ? "" : child, prefill, "", 1, 1,
                  "", marked ? "prompt_open_marks" : "prompt_open", 0);
  return 1;
}


static int host_dir_chmod_prompt_entry(Host *h, const ServiceViewEntry *e,
                                       const ServiceListingEntry *le,
                                       const char *source) {
  char child[512];
  char prefill[64];

  if (!h || !e || !le || !le->path || !le->path[0])
    return 0;
  if (!host_dir_mark_child(e, le->path, child, sizeof(child))) {
    /* Listing entries carry child-relative paths (marks hold workspace-relative
     * or absolute paths); accept a relative entry path as the child itself. */
    if (le->path[0] == '/')
      return 0;
    snprintf(child, sizeof(child), "%s", le->path);
  }
  prefill[0] = '\0';
  host_dir_mode_prefill(h, e, le->path, prefill, sizeof(prefill));
  host_prompt_open(h, "dir-chmod", child, e->id ? e->id : "", "", prefill);
  h->host_prompt_dir_marks = 0;
  host_dir_op_log(h, "chmod", source, child, prefill, "", 1, 1, "",
                  "prompt_open", 0);
  return 1;
}


int host_dir_header_segment_count(const ServiceViewEntry *ae) {
  int n;

  if (!ae)
    return 0;
  if (ae->n_listing_header_segments > 0) {
    n = ae->n_listing_header_segments;
    return n > HOST_DIR_HEADER_MAX_SEGS ? HOST_DIR_HEADER_MAX_SEGS : n;
  }
  if (ae->listing_path && ae->listing_path[0])
    return 1;
  return 0;
}

const char *host_dir_header_segment_label(const ServiceViewEntry *ae, int i) {
  if (i < 0 || i >= host_dir_header_segment_count(ae))
    return "";
  if (ae->n_listing_header_segments > 0) {
    const ServiceListingHeaderSegment *hs = &ae->listing_header_segments[i];

    return hs->label ? hs->label : "";
  }
  return ae->listing_path ? ae->listing_path : "";
}

const char *host_dir_header_segment_path(const ServiceViewEntry *ae, int i) {
  if (i < 0 || i >= host_dir_header_segment_count(ae))
    return "";
  if (ae->n_listing_header_segments > 0) {
    const ServiceListingHeaderSegment *hs = &ae->listing_header_segments[i];

    return hs->path ? hs->path : "";
  }
  return ae->listing_path ? ae->listing_path : "";
}

const char *host_dir_header_segment_kind(const ServiceViewEntry *ae, int i) {
  if (i < 0 || i >= host_dir_header_segment_count(ae))
    return "";
  if (ae->n_listing_header_segments > 0) {
    const ServiceListingHeaderSegment *hs = &ae->listing_header_segments[i];

    return hs->kind ? hs->kind : "";
  }
  return "segment";
}

int host_dir_header_geom(const ServiceViewEntry *ae, int cols,
                                HostDirHeaderGeom *g) {
  int n;
  int cursor;
  int i;
  int marks;

  if (!g)
    return 0;
  memset(g, 0, sizeof(*g));
  g->cols = cols > 0 ? cols : 1;
  g->path_col = HOST_DIR_HEADER_PATH_COL;
  g->path_limit = g->cols;
  g->clear_start = -1;
  g->close_start = -1;
  g->path_end = g->path_col;
  n = host_dir_header_segment_count(ae);
  g->n_segments = n;
  marks = ae && ae->n_listing_marks > 0;
  /* Trailing close-x slot (Bred .bred-close over the top line), hidden on
   * panes too narrow for a non-overlapping path area. The clear-marks tick
   * icon is only present (geometry, pixels, hit target) while marks exist. */
  g->close_w = HOST_DIR_HEADER_CLOSE_COLS;
  if (g->cols >= g->path_col + 8 + g->close_w) {
    g->close_present = 1;
    g->close_start = g->cols - g->close_w;
    g->path_limit = g->close_start - 1;
  }
  if (marks && g->close_present &&
      g->cols >= g->path_col + 8 + HOST_DIR_HEADER_CLEAR_COLS + 1 +
                    g->close_w) {
    g->clear_present = 1;
    g->clear_w = HOST_DIR_HEADER_CLEAR_COLS;
    g->clear_start = g->close_start - 1 - g->clear_w;
    g->path_limit = g->clear_start - 1;
  }
  cursor = g->path_col;
  for (i = 0; i < n; i++) {
    const char *label = host_dir_header_segment_label(ae, i);
    const char *kind = host_dir_header_segment_kind(ae, i);
    int width = display_width_segment(label, strlen(label), NULL);

    g->seg_sep[i] = -1;
    if (i > 0) {
      const char *prev_kind = host_dir_header_segment_kind(ae, i - 1);

      if (!prev_kind || strcmp(prev_kind, "root") != 0) {
        g->seg_sep[i] = cursor;
        cursor++;
      }
    }
    (void)kind;
    g->seg_start[i] = cursor;
    g->seg_width[i] = width;
    cursor += width;
    if (cursor > g->path_end)
      g->path_end = cursor;
  }
  return 1;
}

int host_dir_header_hit(const ServiceViewEntry *ae, int cols, int scroll_x,
                        int col, int *seg_index) {
  HostDirHeaderGeom g;
  int i;
  int logical;

  if (seg_index)
    *seg_index = -1;
  if (!ae || col < 0 || scroll_x < 0)
    return 0;
  host_dir_header_geom(ae, cols, &g);
  if (g.close_present && col >= g.close_start &&
      col < g.close_start + g.close_w)
    return 3;
  if (g.clear_present && col >= g.clear_start &&
      col < g.clear_start + g.clear_w)
    return 2;
  if (col < g.path_col || col >= g.path_limit)
    return 0;
  logical = col + scroll_x;
  for (i = 0; i < g.n_segments; i++) {
    if (g.seg_width[i] > 0 && logical >= g.seg_start[i] &&
        logical < g.seg_start[i] + g.seg_width[i]) {
      if (seg_index)
        *seg_index = i;
      return 1;
    }
  }
  return 0;
}

const char *host_dir_header_target_reason(const char *raw_path) {
  size_t plen;

  if (!raw_path || !raw_path[0])
    return "invalid_path";
  plen = strlen(raw_path);
  if (plen > HOST_DIR_HEADER_PATH_MAX)
    return "path_too_long";
  if (host_file_path_has_control(raw_path))
    return "invalid_path";
  if (plen >= 2 && raw_path[1] == ':' &&
      ((raw_path[0] >= 'A' && raw_path[0] <= 'Z') ||
       (raw_path[0] >= 'a' && raw_path[0] <= 'z')))
    return "invalid_path";
  return NULL;
}

int host_dir_header_click_request(Host *h, const ServiceViewEntry *ae,
                                  const ServicePane *p, int scroll_x, int col,
                                  const char *source) {
  char view[128];
  char path[HOST_DIR_HEADER_PATH_MAX + 1];
  char label[512];
  char esc_path[HOST_DIR_HEADER_PATH_MAX * 2 + 16];
  char log_path[512];
  char log_label[512];
  char fields[HOST_DIR_HEADER_PATH_MAX * 2 + 512];
  int cols;
  int seg = -1;
  int hit;

  if (!h || !ae || col < 0)
    return 0;
  if (json_escape_string(ae->id ? ae->id : "", view, sizeof(view)) != 0)
    return 0;
  cols = host_pane_content_cols_for(h, p, ae);
  hit = host_dir_header_hit(ae, cols, scroll_x, col, &seg);
  if (hit == 3) {
    const ServiceView *cv = service_client_view(h->svc);
    int index = -1;

    if (cv && p) {
      int ci;

      for (ci = 0; ci < cv->n_panes; ci++)
        if (&cv->panes[ci] == p || (cv->panes[ci].id && p->id &&
                                    strcmp(cv->panes[ci].id, p->id) == 0)) {
          index = ci;
          break;
        }
    }
    if (index >= 0)
      return host_modeline_close_request(h, index, source);
    printf("info dir_header_click action=close source=%s view=%s col=%d "
           "reason=no_pane\n",
           source ? source : "pointer", view, col);
    fflush(stdout);
    return 1;
  }
  if (hit == 1 && seg >= 0) {
    const char *raw_path = host_dir_header_segment_path(ae, seg);
    const char *raw_label = host_dir_header_segment_label(ae, seg);
    const char *reason = host_dir_header_target_reason(raw_path);

    if (reason) {
      printf("info dir_header_click action=none source=%s view=%s col=%d "
             "segment=%d reason=%s\n",
             source ? source : "pointer", view, col, seg, reason);
      fflush(stdout);
      return 1;
    }
    snprintf(path, sizeof(path), "%s", raw_path);
    snprintf(label, sizeof(label), "%s", raw_label ? raw_label : "");
    log_escape_text(path, log_path, sizeof(log_path));
    log_escape_text(label, log_label, sizeof(log_label));
    printf("info dir_header_click action=navigate source=%s view=%s col=%d "
           "scroll=%d segment=%d label=\"%s\" path=\"%s\"\n",
           source ? source : "pointer", view, col, scroll_x > 0 ? scroll_x : 0,
           seg, log_label, log_path);
    fflush(stdout);
    if (json_escape_string(path, esc_path, sizeof(esc_path)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"navigate\",\"path\":\"%s\",\"view\":\"%s\"",
             esc_path, view);
    return host_send_window_request(h, "dir", fields);
  }
  if (hit == 2) {
    printf("info dir_header_click action=clear-marks source=%s view=%s "
           "col=%d\n",
           source ? source : "pointer", view, col);
    fflush(stdout);
    snprintf(fields, sizeof(fields),
             "\"action\":\"clear-marks\",\"view\":\"%s\"", view);
    return host_send_window_request(h, "dir", fields);
  }
  printf("info dir_header_click action=none source=%s view=%s col=%d "
         "reason=no_segment\n",
         source ? source : "pointer", view, col);
  fflush(stdout);
  return 1;
}

int host_dir_click_target(const ServiceViewEntry *ae, int line,
                                 int logical_col, const ServiceRow **out_dr,
                                 const ServiceListingEntry **out_le) {
  const ServiceRow *dr;
  const ServiceListingEntry *le;
  int line_count;

  if (out_dr)
    *out_dr = NULL;
  if (out_le)
    *out_le = NULL;
  if (!ae)
    return HOST_DIR_CLICK_NONE;
  line_count = service_entry_line_count(ae);
  if (line < 0 || (line_count > 0 && line >= line_count))
    return HOST_DIR_CLICK_NONE;
  dr = service_entry_row_at(ae, line);
  le = host_dir_find_entry(ae, dr);
  if (out_dr)
    *out_dr = dr;
  if (out_le)
    *out_le = le;
  if (!dr)
    return HOST_DIR_CLICK_NO_ROW;
  if (!le)
    return HOST_DIR_CLICK_NO_ENTRY;
  if (logical_col < 2)
    return HOST_DIR_CLICK_MARK;
  if (logical_col >= HOST_DIR_MODE_COL &&
      logical_col < HOST_DIR_MODE_COL + 10)
    return HOST_DIR_CLICK_CHMOD;
  if (logical_col >= HOST_DIR_USER_COL)
    return HOST_DIR_CLICK_OPEN;
  return HOST_DIR_CLICK_NONE;
}


int host_dir_click_request(Host *h, const ServiceViewEntry *ae,
                                  const ServicePane *p, int line, int logical_col,
                                  const char *source) {
  const ServiceRow *dr = NULL;
  const ServiceListingEntry *le = NULL;
  char view[128];
  char esc[512];
  char fields[1024];
  int line_count = service_entry_line_count(ae);
  int target;

  if (!h || !ae || line < 0 || (line_count > 0 && line >= line_count))
    return 0;
  if (json_escape_string(ae->id ? ae->id : "", view, sizeof(view)) != 0)
    return 0;
  target = host_dir_click_target(ae, line, logical_col, &dr, &le);
  if (target == HOST_DIR_CLICK_NO_ROW) {
    printf("info dir_click action=none source=%s view=%s line=%d col=%d "
           "reason=no_row\n",
           source ? source : "pointer", view, line, logical_col);
    fflush(stdout);
    return 1;
  }
  if (target == HOST_DIR_CLICK_NO_ENTRY) {
    printf("info dir_click action=none source=%s view=%s line=%d col=%d "
           "reason=no_entry\n",
           source ? source : "pointer", view, line, logical_col);
    fflush(stdout);
    return 1;
  }
  if (target == HOST_DIR_CLICK_NONE)
    return 1;
  if (logical_col < 2) {
    if (json_escape_string(le && le->name ? le->name : "", esc,
                           sizeof(esc)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"mark\",\"path\":\"%s\",\"view\":\"%s\"",
             esc, view);
    printf("info dir_click action=mark source=%s view=%s line=%d col=%d "
           "name=\"%s\"\n",
           source ? source : "pointer", view, line, logical_col,
           le && le->name ? le->name : "");
    fflush(stdout);
    return host_send_window_request(h, "dir", fields);
  }
  if (target == HOST_DIR_CLICK_CHMOD) {
    printf("info dir_click action=chmod source=%s view=%s line=%d col=%d "
           "name=\"%s\"\n",
           source ? source : "pointer", view, line, logical_col,
           le && le->name ? le->name : "");
    fflush(stdout);
    return host_dir_chmod_prompt_entry(h, ae, le, source ? source : "pointer");
  }
  if (target == HOST_DIR_CLICK_OPEN) {
    char sel_fields[256];

    printf("info dir_click action=open source=%s view=%s line=%d col=%d "
           "name=\"%s\" kind=%s\n",
           source ? source : "pointer", view, line, logical_col,
           le && le->name ? le->name : "",
           dr && dr->kind ? dr->kind : "entry");
    fflush(stdout);
    snprintf(sel_fields, sizeof(sel_fields),
             "\"action\":\"select\",\"index\":%d,\"view\":\"%s\"", line,
             view);
    if (!host_send_window_request(h, "dir", sel_fields))
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"open\",\"replace\":true,\"view\":\"%s\"",
             view);
    return host_send_window_request(h, "dir", fields);
  }
  (void)p;
  return 1;
}


int host_dir_chmod_submit(Host *h, const char *source,
                                 const char *action) {
  char raw[2048];
  char rawin[2048];
  char mode[64];
  char target[512];
  char view[96];
  char esc_target[1024];
  char esc_view[256];
  char esc_mode[128];
  char fields[4096];
  char paths[64][512];
  int marked;
  int ok, response_ok = 0;
  const char *code = "";
  const ServiceDirResponse *dr;

  (void)action;
  snprintf(raw, sizeof(raw), "%s", h->host_prompt_text);
  host_dir_trim_copy(raw, rawin, sizeof(rawin));
  if (!host_dir_mode_valid(raw, mode, sizeof(mode))) {
    host_prompt_error_log(h, rawin[0] ? "invalid_mode" : "empty_mode");
    host_dir_op_log(h, "chmod", source, h->host_prompt_target, "", "", 0, 0,
                    "", rawin[0] ? "invalid_mode" : "empty_mode", 0);
    h->redraw_needed = 1;
    return 1;
  }
  marked = h->host_prompt_dir_marks;
  snprintf(target, sizeof(target), "%s", h->host_prompt_target);
  snprintf(view, sizeof(view), "%s", h->host_prompt_view);
  host_prompt_clear(h, "submit");
  if (marked) {
    const ServiceViewEntry *e = host_focused_entry(h);
    int npaths = e ? host_dir_collect_marked_children(e, paths, 64) : 0;
    int i;
    int all_ok = 1;

    if (npaths <= 0) {
      host_dir_op_log(h, "chmod", source, "", mode, "", 0, 0, "",
                      "no_visible_marks", 0);
      printf("info host_prompt_result kind=dir-chmod action=%s target=\"marks\" "
             "mode=%s ok=0 response_ok=0 code=no_visible_marks count=0\n",
             action ? action : "submit", mode);
      fflush(stdout);
      return 1;
    }
    if (view[0] &&
        json_escape_string(view, esc_view, sizeof(esc_view)) != 0)
      return 0;
    for (i = 0; i < npaths; i++) {
      if (json_escape_string(paths[i], esc_target, sizeof(esc_target)) != 0)
        continue;
      if (view[0])
        snprintf(fields, sizeof(fields),
                 "\"action\":\"chmod\",\"path\":\"%s\",\"mode\":\"%s\","
                 "\"view\":\"%s\"", esc_target, mode, esc_view);
      else
        snprintf(fields, sizeof(fields),
                 "\"action\":\"chmod\",\"path\":\"%s\",\"mode\":\"%s\"",
                 esc_target, mode);
      ok = host_send_window_request(h, "dir", fields);
      response_ok = ok ? service_client_last_ok(h->svc) : 0;
      code = ok ? service_client_last_code(h->svc) : "send_failed";
      if (!ok || !response_ok)
        all_ok = 0;
      host_dir_op_log(h, "chmod", source, paths[i], mode, "", ok,
                      response_ok, code,
                      ok ? (response_ok ? "" : "response_error")
                         : "send_failed",
                      1);
    }
    log_escape_text("marks", esc_target, sizeof(esc_target));
    log_escape_text(mode, esc_mode, sizeof(esc_mode));
    printf("info host_prompt_result kind=dir-chmod action=%s target=\"%s\" "
           "mode=%s ok=%d response_ok=%d code=%s count=%d\n",
           action ? action : "submit", esc_target, esc_mode, all_ok,
           all_ok ? 1 : response_ok, code ? code : "", npaths);
    fflush(stdout);
    return 1;
  }
  if (!target[0]) {
    host_dir_op_log(h, "chmod", source, "", mode, "", 0, 0, "",
                    "no_selection", 0);
    return 1;
  }
  if (json_escape_string(target, esc_target, sizeof(esc_target)) != 0 ||
      json_escape_string(view, esc_view, sizeof(esc_view)) != 0 ||
      json_escape_string(mode, esc_mode, sizeof(esc_mode)) != 0)
    return 0;
  if (view[0])
    snprintf(fields, sizeof(fields),
             "\"action\":\"chmod\",\"path\":\"%s\",\"mode\":\"%s\","
             "\"view\":\"%s\"", esc_target, esc_mode, esc_view);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"chmod\",\"path\":\"%s\",\"mode\":\"%s\"",
             esc_target, esc_mode);
  ok = host_send_window_request(h, "dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  dr = service_client_last_dir_response(h->svc);
  host_dir_op_log(h, "chmod", source, target, mode, "", ok, response_ok,
                  code,
                  ok ? (response_ok ? "" : "response_error") : "send_failed",
                  1);
  log_escape_text(dr && dr->target && dr->target[0] ? dr->target : target,
                  esc_target, sizeof(esc_target));
  log_escape_text(dr && dr->mode && dr->mode[0] ? dr->mode : mode,
                  esc_mode, sizeof(esc_mode));
  printf("info host_prompt_result kind=dir-chmod action=%s target=\"%s\" "
         "mode=%s ok=%d response_ok=%d code=%s count=1\n",
         action ? action : "submit", esc_target, esc_mode, ok, response_ok,
         code ? code : "");
  fflush(stdout);
  if (!response_ok && code && strcmp(code, "invalid_request") == 0) {
    host_prompt_open(h, "dir-chmod", target, view, "", rawin);
    h->host_prompt_dir_marks = 0;
    host_prompt_error_log(h, "invalid_mode");
  }
  return ok;
}


static int host_dir_link_prompt_open(Host *h, const ServiceViewEntry *e,
                                     const char *source) {
  char child[512];

  if (!h || !e || !host_entry_is_dir(e))
    return 0;
  if (e->n_listing_marks > 0) {
    host_dir_op_log(h, "link", source, "", "", "", 0, 0, "",
                    "clear_marks_first", 0);
    return 0;
  }
  host_dir_child_selection(e, child, sizeof(child));
  if (!child[0]) {
    host_dir_op_log(h, "link", source, "", "", "", 0, 0, "",
                    "no_selection", 0);
    return 0;
  }
  host_prompt_open(h, "dir-link", child, e->id ? e->id : "", "", "");
  h->host_prompt_dir_marks = 0;
  return 1;
}


int host_dir_link_submit(Host *h, const char *source,
                                const char *action) {
  char raw[2048];
  char dest[2048];
  char target[512];
  char view[96];
  char esc_dest[4096];
  char esc_target[1024];
  char esc_view[256];
  char fields[8192];
  char esc_disp_target[1024];
  char esc_disp_link[1024];
  char esc_disp_dest[4096];
  int ok, response_ok;
  const char *code;
  const ServiceDirResponse *dr;
  const char *disp_target;
  const char *disp_link;

  (void)action;
  snprintf(raw, sizeof(raw), "%s", h->host_prompt_text);
  host_dir_trim_copy(raw, dest, sizeof(dest));
  if (!dest[0]) {
    host_prompt_error_log(h, "empty_destination");
    host_dir_op_log(h, "link", source, h->host_prompt_target, "", "", 0, 0,
                    "", "empty_destination", 0);
    host_prompt_clear(h, "cancel");
    return 1;
  }
  snprintf(target, sizeof(target), "%s", h->host_prompt_target);
  snprintf(view, sizeof(view), "%s", h->host_prompt_view);
  host_prompt_history_add(h, dest);
  host_prompt_clear(h, "submit");
  if (!target[0]) {
    host_dir_op_log(h, "link", source, dest, "", "", 0, 0, "",
                    "no_target", 0);
    return 1;
  }
  if (json_escape_string(dest, esc_dest, sizeof(esc_dest)) != 0 ||
      json_escape_string(target, esc_target, sizeof(esc_target)) != 0 ||
      json_escape_string(view, esc_view, sizeof(esc_view)) != 0)
    return 0;
  if (view[0])
    snprintf(fields, sizeof(fields),
             "\"action\":\"link\",\"target\":\"%s\",\"to\":\"%s\","
             "\"view\":\"%s\"", esc_target, esc_dest, esc_view);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"link\",\"target\":\"%s\",\"to\":\"%s\"",
             esc_target, esc_dest);
  ok = host_send_window_request(h, "dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  dr = service_client_last_dir_response(h->svc);
  disp_target = dr && dr->target && dr->target[0] ? dr->target : dest;
  disp_link = dr && dr->link_target && dr->link_target[0]
                  ? dr->link_target : target;
  host_dir_op_log(h, "link", source, dest, "", target, ok, response_ok,
                  code,
                  ok ? (response_ok ? "" : "response_error") : "send_failed",
                  1);
  log_escape_text(disp_target, esc_disp_target, sizeof(esc_disp_target));
  log_escape_text(disp_link, esc_disp_link, sizeof(esc_disp_link));
  log_escape_text(dest, esc_disp_dest, sizeof(esc_disp_dest));
  printf("info host_prompt_result kind=dir-link action=%s target=\"%s\" "
         "link_target=\"%s\" destination=\"%s\" ok=%d response_ok=%d "
         "code=%s\n",
         action ? action : "submit", esc_disp_target, esc_disp_link,
         esc_disp_dest, ok, response_ok, code ? code : "");
  fflush(stdout);
  return ok;
}


static int host_markdown_filename(const char *p) {
  const char *base;
  size_t n;
  char ext[16];
  size_t i;
  size_t elen;

  if (!p || !p[0])
    return 0;
  base = strrchr(p, '/');
  base = base ? base + 1 : p;
  base = strrchr(base, '\\') ? strrchr(base, '\\') + 1 : base;
  n = strlen(base);
  if (n < 3)
    return 0;
  elen = n < sizeof(ext) - 1 ? n : sizeof(ext) - 1;
  for (i = 0; i < elen; i++)
    ext[i] = (char)tolower((unsigned char)base[i]);
  ext[elen] = '\0';
  return (strcmp(ext + strlen(ext) - 3, ".md") == 0) ||
         (n >= 9 && strcmp(ext + strlen(ext) - 9, ".markdown") == 0) ||
         (n >= 6 && strcmp(ext + strlen(ext) - 6, ".mdown") == 0) ||
         (n >= 4 && strcmp(ext + strlen(ext) - 4, ".mkd") == 0);
}


/* Known binary extensions mirror logic-go/binary.go binaryFileExts; `v`
 * opens these externally like Electron Bred shell.open instead of sending
 * the service dir open that refuses binary_file. */
static int host_dir_binary_extension(const char *p) {
  static const char *const exts[] = {
      ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".tif",
      ".tiff", ".xcf", ".psd", ".pdf", ".zip", ".gz", ".bz2", ".xz",
      ".zst", ".tar", ".7z", ".rar", ".so", ".o", ".a", ".class", ".wasm",
      ".woff", ".woff2", ".ttf", ".otf", ".mp3", ".mp4", ".ogg", ".wav",
      ".webm", ".mkv", ".avi", ".mov", ".sqlite", ".db"};
  const char *base;
  const char *dot;
  char ext[16];
  size_t i;
  size_t n;
  size_t j;

  if (!p || !p[0])
    return 0;
  base = strrchr(p, '/');
  base = base ? base + 1 : p;
  dot = strrchr(base, '.');
  if (!dot || dot == base || !dot[1])
    return 0;
  n = strlen(dot);
  if (n >= sizeof(ext))
    return 0;
  for (i = 0; i < n; i++)
    ext[i] = (char)tolower((unsigned char)dot[i]);
  ext[n] = '\0';
  for (j = 0; j < sizeof(exts) / sizeof(exts[0]); j++)
    if (strcmp(ext, exts[j]) == 0)
      return 1;
  return 0;
}


/* Mirror logic-go binaryFileAt: known binary extensions plus >64 KiB files
 * whose first 8 KiB holds a NUL byte. Unknown bases (aliases) fall through
 * to the service's own refusal. */
static int host_dir_is_binary_file(const char *abs_path, const char *name) {
  struct stat st;
  unsigned char buf[8192];
  ssize_t n;
  int fd;
  int is_binary;

  if (host_dir_binary_extension(name))
    return 1;
  if (!abs_path || abs_path[0] != '/' || stat(abs_path, &st) != 0 ||
      !S_ISREG(st.st_mode) || st.st_size <= 64 * 1024)
    return 0;
  fd = open(abs_path, O_RDONLY | O_CLOEXEC);
  if (fd < 0)
    return 0;
  n = read(fd, buf, sizeof(buf));
  close(fd);
  is_binary = n > 0 && memchr(buf, 0, (size_t)n) != NULL;
  return is_binary;
}


/* Absolute filesystem path for the selected Dir entry: service selection
 * paths are usually absolute already; otherwise resolve the child against
 * the Dir view's canonical absolute base (alias bases stay relative). */
static int host_dir_selected_abs_path(const ServiceViewEntry *e, char *out,
                                      size_t cap) {
  char sel[4096];
  char child[4096];
  char base[4096];
  const char *s;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  s = host_dir_selection(e, sel, sizeof(sel));
  if (!s[0])
    return 0;
  if (s[0] == '/') {
    snprintf(out, cap, "%s", s);
    return 1;
  }
  if (!host_profile_dir_abs_base(e, base, sizeof(base))) {
    if (e && e->listing_path && e->listing_path[0] == '/')
      snprintf(base, sizeof(base), "%s", e->listing_path);
    else
      return 0;
  }
  host_dir_child_selection(e, child, sizeof(child));
  if (child[0] == '/')
    snprintf(out, cap, "%s", child);
  else if (child[0])
    snprintf(out, cap, "%s/%s", base, child);
  else
    snprintf(out, cap, "%s", s);
  return out[0] == '/';
}


int host_dir_key(Host *h, const ServiceViewEntry *e, const char *tok) {
  char fields[1024];
  char view[128];
  char esc[512];
  char sel[512];
  char child[512];
  const char *dirpath;
  int edge;

  if (!tok || !tok[0] || !e)
    return 0;
  edge = host_buffer_edge_token(tok);
  if (edge >= 0)
    return host_dir_buffer_edge(h, e, edge);
  if (json_escape_string(e->id ? e->id : "", view, sizeof(view)) != 0)
    return 0;
  dirpath = e->listing_path ? e->listing_path : ".";
  if (strcmp(tok, "Page_Down") == 0 || strcmp(tok, "PageDown") == 0 ||
      strcmp(tok, "C-v") == 0 || strcmp(tok, "Page_Up") == 0 ||
      strcmp(tok, "PageUp") == 0 || strcmp(tok, "A-v") == 0) {
    const ServicePane *p = host_pane_for_entry(service_client_view(h->svc), e);
    int rows = p ? host_pane_content_rows(h, p)
                 : host_local_content_rows(h);
    int page = rows > 1 ? rows - 1 : 1;
    int down = strcmp(tok, "Page_Down") == 0 ||
               strcmp(tok, "PageDown") == 0 || strcmp(tok, "C-v") == 0;

    h->axis_pending_dy = 0;
    h->axis_accum_y = 0.0;
    printf("info host_dir_page action=%s source=key seq=%s page=%d\n",
           down ? "down" : "up", tok, page);
    fflush(stdout);
    if (p && p->id && p->id[0]) {
      char pane_esc[128];
      char scroll_fields[256];

      if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) == 0) {
        snprintf(scroll_fields, sizeof(scroll_fields),
                 "\"pane\":\"%s\",\"dy\":%d",
                 pane_esc, down ? page : -page);
        (void)host_send_window_request(h, "view-scroll", scroll_fields);
      }
    }
    snprintf(fields, sizeof(fields),
             "\"action\":\"move\",\"delta\":%d,\"view\":\"%s\"",
             down ? page : -page, view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "n") == 0 || strcmp(tok, "Down") == 0 ||
      strcmp(tok, "C-n") == 0) {
    int step = h->host_key_universal_arg > 1
                   ? h->host_key_universal_arg
                   : (h->host_active_universal_arg > 1
                          ? h->host_active_universal_arg : 1);

    snprintf(fields, sizeof(fields),
             "\"action\":\"move\",\"delta\":%d,\"view\":\"%s\"", step, view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "p") == 0 || strcmp(tok, "Up") == 0 ||
      strcmp(tok, "C-p") == 0) {
    int step = h->host_key_universal_arg > 1
                   ? h->host_key_universal_arg
                   : (h->host_active_universal_arg > 1
                          ? h->host_active_universal_arg : 1);

    snprintf(fields, sizeof(fields),
             "\"action\":\"move\",\"delta\":%d,\"view\":\"%s\"", -step, view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0) {
    snprintf(fields, sizeof(fields),
             "\"action\":\"open\",\"replace\":true,\"view\":\"%s\"", view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "^") == 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"up\",\"view\":\"%s\"",
             view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "g") == 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"refresh\",\"view\":\"%s\"",
             view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "s") == 0) {
    host_pending_set(h, "s", "dir_sort");
    return 1;
  }
  if (strcmp(tok, "s n") == 0)
    return host_dir_sort_request(h, e, "name");
  if (strcmp(tok, "s s") == 0)
    return host_dir_sort_request(h, e, "size");
  if (strcmp(tok, "s t") == 0)
    return host_dir_sort_request(h, e, "time");
  if (strcmp(tok, "s h") == 0)
    return host_dir_visibility_request(h, e, "show-hidden", "key");
  if (strcmp(tok, "s b") == 0)
    return host_dir_visibility_request(h, e, "show-backups", "key");
  if (tok[0] == 's' && tok[1] == ' ') {
    host_key_empty(h, tok, "key");
    return 1;
  }
  if (strcmp(tok, " ") == 0 || strcmp(tok, "Space") == 0) {
    int page = h->vis_rows > 1 ? h->vis_rows / 2 : 1;

    if (page < 1)
      page = 1;
    host_scroll_by(h, page);
    printf("info host_dir_page action=down source=key seq=Space page=%d "
           "mode=half\n", page);
    fflush(stdout);
    return 1;
  }
  if (strcmp(tok, "Backspace") == 0) {
    int page = h->vis_rows > 1 ? h->vis_rows / 2 : 1;

    if (page < 1)
      page = 1;
    host_scroll_by(h, -page);
    printf("info host_dir_page action=up source=key seq=Backspace page=%d "
           "mode=half\n", page);
    fflush(stdout);
    return 1;
  }
  if (strcmp(tok, "F") == 0) {
    host_prompt_open(h, "dir-filter", dirpath, e->id ? e->id : "", "",
                     e->listing_filter ? e->listing_filter : "");
    return 1;
  }
  if (strcmp(tok, "m") == 0 || strcmp(tok, "u") == 0) {
    int unmark = strcmp(tok, "u") == 0;
    int send = 0;

    host_dir_selection(e, sel, sizeof(sel));
    if (!sel[0])
      return 1;
    if (unmark == host_dir_is_marked(e, sel)) {
      snprintf(fields, sizeof(fields),
               "\"action\":\"mark\",\"view\":\"%s\"", view);
      send = 1;
    }
    if (send) {
      if (!host_send_window_request(h, "dir", fields))
        return 0;
      if (!service_client_last_ok(h->svc))
        return 1;
    }
    return 1;
  }
  if (strcmp(tok, "U") == 0) {
    snprintf(fields, sizeof(fields),
             "\"action\":\"clear-marks\",\"view\":\"%s\"", view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "t") == 0) {
    host_dir_toggle_marks(h, e, view);
    return 1;
  }
  if (strcmp(tok, "+") == 0) {
    host_prompt_open(h, "dir-mkdir", dirpath, e->id ? e->id : "", "", "");
    return 1;
  }
  if (strcmp(tok, "c") == 0 || strcmp(tok, "r") == 0) {
    const char *kind = strcmp(tok, "c") == 0 ? "dir-copy" : "dir-rename";

    host_dir_child_selection(e, child, sizeof(child));
    if (!child[0])
      return 1;
    host_prompt_open(h, kind, child, e->id ? e->id : "", "", "");
    return 1;
  }
  if (strcmp(tok, "d") == 0 || strcmp(tok, "D") == 0 ||
      strcmp(tok, "Delete") == 0) {
    host_dir_child_selection(e, child, sizeof(child));
    if (!child[0])
      return 1;
    host_prompt_open(h, "dir-delete-confirm", child, e->id ? e->id : "", "",
                     child);
    return 1;
  }
  if (strcmp(tok, "T") == 0) {
    (void)host_dir_touch_action(h, e, "key");
    return 1;
  }
  if (strcmp(tok, "M") == 0) {
    (void)host_dir_chmod_prompt_open(h, e, "key");
    return 1;
  }
  if (strcmp(tok, "l") == 0) {
    (void)host_dir_link_prompt_open(h, e, "key");
    return 1;
  }
  if (strcmp(tok, "e") == 0) {
    child[0] = '\0';
    host_dir_child_selection(e, child, sizeof(child));
    if (host_markdown_filename(child))
      snprintf(fields, sizeof(fields),
               "\"action\":\"open\",\"replace\":true,\"editable\":true,"
               "\"view\":\"%s\"", view);
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"open\",\"replace\":true,\"view\":\"%s\"",
               view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "v") == 0) {
    /* Electron Bred Dir `v` = view: open directories, render Markdown
     * read-only and open other files editable through the same dir open
     * path as Enter (no editable flag, unlike `e` markdown source). Binary
     * files (PDF/images/etc.) have no editable/rich surface and fall back
     * to the OS opener like Bred shell.open. */
    int is_dir = e->listing_selection_kind &&
                 strcmp(e->listing_selection_kind, "dir") == 0;
    char abs_path[4096];
    char sel_name[4096];
    const char *src = host_action_source(h, "key");
    int has_abs;

    child[0] = '\0';
    host_dir_child_selection(e, child, sizeof(child));
    snprintf(sel_name, sizeof(sel_name), "%s", child);
    has_abs = host_dir_selected_abs_path(e, abs_path, sizeof(abs_path));
    if (!is_dir && sel_name[0] &&
        host_dir_is_binary_file(has_abs ? abs_path : NULL, sel_name)) {
      int launched = has_abs ? host_open_external_path(abs_path) : -1;

      printf("info host_dir_external action=view ok=%d source=%s\n",
             launched == 0, src ? src : "");
      fflush(stdout);
      if (launched != 0)
        host_yell(h, src ? src : "key", "shell.open failed");
      return 1;
    }
    snprintf(fields, sizeof(fields),
             "\"action\":\"open\",\"replace\":true,\"view\":\"%s\"", view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "o") == 0) {
    const ServiceView *sv = h->svc ? service_client_view(h->svc) : NULL;
    int has_next = sv != NULL && sv->n_panes > 1;

    host_dir_selection(e, sel, sizeof(sel));
    if (e->listing_selection_kind &&
        strcmp(e->listing_selection_kind, "dir") == 0 && sel[0]) {
      if (json_escape_string(sel, esc, sizeof(esc)) != 0)
        return 0;
      if (has_next) {
        (void)host_service_pane_next_action(h);
        snprintf(fields, sizeof(fields),
                 "\"path\":\"%s\",\"replace\":true", esc);
      }
      else
        snprintf(fields, sizeof(fields),
                 "\"path\":\"%s\",\"open_in\":\"split\","
                 "\"orientation\":\"horizontal\"",
                 esc);
      return host_send_window_request(h, "open-dir", fields);
    }
    if (has_next) {
      (void)host_service_pane_next_action(h);
      snprintf(fields, sizeof(fields),
               "\"action\":\"open\",\"replace\":true,\"view\":\"%s\"",
               view);
    }
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"open\",\"open_in\":\"split\","
               "\"orientation\":\"horizontal\",\"view\":\"%s\"",
               view);
    return host_send_window_request(h, "dir", fields);
  }
  if (strcmp(tok, "N") == 0) {
    char cur[1024];
    char abs_dir[4096];

    cur[0] = '\0';
    abs_dir[0] = '\0';
    (void)host_entry_current_dir(h, e, cur, sizeof(cur));
    if (cur[0])
      (void)host_current_dir_abs(h, cur, abs_dir, sizeof(abs_dir));
    else if (e->listing_path && e->listing_path[0])
      (void)host_current_dir_abs(h, e->listing_path, abs_dir,
                                 sizeof(abs_dir));
    if (abs_dir[0])
      (void)host_open_code_new_prompt_in(h, "key", "", abs_dir);
    else
      (void)host_open_code_new_prompt(h, "key", "");
    return 1;
  }
  if (strcmp(tok, "q") == 0) {
    /* Electron Dir q = bury. With a single view/buffer the helper logs a
     * deterministic no-op without sending a request (preserves M7-T5). */
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  /* Unsupported Electron Dir commands (shell/browser/equal/show-in-folder),
   * removed legacy keys and unbound keys never go to the read-only service
   * view: show Trich's shrug like any missing command. C-g/Escape cancel
   * without a command, matching js/Em.mjs. */
  if (strcmp(tok, "C-g") != 0 && strcmp(tok, "Escape") != 0 &&
      strcmp(tok, "Esc") != 0)
    host_key_empty(h, tok, "key");
  return 1;
}


/* Activate the focused Code view's selected row action (or offscreen row /
 * surface open-file fallback). This is the explicit command/slow-path
 * behavior; plain Enter now opens a fresh Code prompt entry instead. */
static int host_code_row_activate_action(Host *h,
                                         const ServiceViewEntry *e) {
  char fields[1024];
  char esc[512];
  const ServiceRow *sr;
  const char *selid;
  int idx;

  if (!h || !e)
    return 0;
  sr = host_code_selected_row(e);
  selid = host_code_selected_row_id(e);
  idx = host_code_row_selected_index(e);
  if (!selid && sr && sr->id && sr->id[0])
    selid = sr->id;
  if (sr && sr->n_actions > 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"activate\"");
    return host_send_window_request(h, "code-row", fields);
  }
  if (!sr && idx >= 0) {
    /* Offscreen selected row: activate via global id/index; the service
     * resolves the row globally and the host reveals/refetches it. */
    if (selid && selid[0]) {
      if (json_escape_string(selid, esc, sizeof(esc)) != 0)
        return 0;
      snprintf(fields, sizeof(fields),
               "\"action\":\"activate\",\"row_id\":\"%s\"", esc);
    }
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"activate\",\"index\":%d", idx);
    return host_send_window_request(h, "code-row", fields);
  }
  if (e->action_open_path && e->action_open_path[0]) {
    char recent_path[512];
    int line = e->action_open_line > 0 ? e->action_open_line : 1;
    int col = e->action_open_col > 0 ? e->action_open_col : 1;

    /* host_send_window_request pumps a fresh view and frees e, so keep the
     * path needed for recent-file bookkeeping in a local copy. */
    snprintf(recent_path, sizeof(recent_path), "%s", e->action_open_path);
    if (json_escape_string(recent_path, esc, sizeof(esc)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true",
             esc, line, col);
    if (!host_send_window_request(h, "open-file", fields))
      return 0;
    if (service_client_last_ok(h->svc))
      (void)host_recent_add_path(h, 0, recent_path, "code-row");
    return 1;
  }
  return 0;
}

/* Plain Enter/Return in a focused Code view opens a fresh Code prompt entry
 * for the active/selected Code session through the existing editor-backed
 * `code-prompt` host prompt path (same flow as `code prompt`). */
static int host_code_enter_prompt_action(Host *h, const char *source) {
  char session[160];
  char view[96];
  char esc_s[360];
  char esc_v[240];
  const ServiceViewEntry *e;
  const char *src = source && source[0] ? source : "key";

  if (!h || !h->svc)
    return 0;
  if (h->host_prompt_active || host_special_on_active_pane(h))
    return 1;
  session[0] = '\0';
  view[0] = '\0';
  e = host_find_code_entry(h, NULL, session, sizeof(session), view,
                           sizeof(view));
  log_escape_text(session, esc_s, sizeof(esc_s));
  log_escape_text(view, esc_v, sizeof(esc_v));
  if (!e) {
    printf("info host_code_prompt action=open kind=code-prompt session=%s "
           "view=%s source=%s result=no_session no_mutation=1\n",
           esc_s, esc_v, src);
    fflush(stdout);
    host_yell(h, src, "Code: no Code session for prompt");
    return 1;
  }
  printf("info host_code_prompt action=open kind=code-prompt session=%s "
         "view=%s source=%s result=ok no_mutation=0\n",
         esc_s, esc_v, src);
  fflush(stdout);
  host_prompt_open(h, "code-prompt", session, view, session, "");
  return 1;
}

/* Bred `yn`/`promptBlocked` guards shared by the `yes`/`no` commands and
 * Code `y`/`n` keys. Logs a bounded no-mutation event and yells the exact
 * Bred reason so blocked prompts do not touch agent/session state. */
static int host_code_yesno_block(Host *h, const char *session,
                                 const char *source, const char *reason,
                                 const char *message) {
  char esc[384];

  log_escape_text(session ? session : "", esc, sizeof(esc));
  printf("info host_code_yesno action=blocked session=%s reason=%s source=%s "
         "no_mutation=1\n", esc, reason, source);
  fflush(stdout);
  host_yell(h, source, message);
  return 1;
}

/* Bred `yes` command (y) on a focused Code buffer: answer a pending
 * permission once first (in the key/command handlers); otherwise mirror Bred
 * `yn`: block when the Code prompt is open or `promptBlocked` rejects the
 * main session, switch Main's agent to build, then submit literal prompt text
 * "yes" to the Code session. (The former `no` command/key was removed so `n`
 * opens a new Code session.) */
static int host_code_yesno_action(Host *h, const ServiceViewEntry *e, int yes,
                                  const char *source) {
  char session[160];
  char fields[1024];
  char esc_s[384];
  const char *text = yes ? "yes" : "no";
  const char *src = source && source[0] ? source : "key";
  const char *status;
  const char *provider;
  const char *model;
  int is_lane;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !e)
    return 0;
  session[0] = '\0';
  if (e->session_id && e->session_id[0])
    snprintf(session, sizeof(session), "%s", e->session_id);
  /* Bred promptOpen(codeBuf): an open Code prompt/steer owns the send. */
  if (host_prompt_owned_by_view(h, e->id) &&
      (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
       strcmp(h->host_prompt_kind, "code-steer") == 0))
    return host_code_yesno_block(h, session, src, "prompt_open",
                                 "Close the prompt first");
  if (e->pending_permission && e->pending_permission[0])
    return host_code_yesno_block(h, session, src, "permission",
                                 "Permission check pending");
  is_lane = host_code_entry_subagent_lane(e);
  if (!is_lane) {
    /* Bred promptBlocked order: questions, session, startup busy, model. */
    if ((e->pending_question && e->pending_question[0]) ||
        e->n_questions > 0)
      return host_code_yesno_block(h, session, src, "question",
                                   "Question pending");
    if (!session[0])
      return host_code_yesno_block(h, session, src, "session",
                                   "ERR session missing");
    status = e->status ? e->status : "";
    if (!e->prompt_active &&
        (strcmp(status, "busy") == 0 || strcmp(status, "running") == 0))
      return host_code_yesno_block(h, session, src, "busy",
                                   "Agent is busy");
    provider = e->provider && e->provider[0] ? e->provider
                                             : h->code_default_provider;
    model = e->model && e->model[0] ? e->model : h->code_default_model;
    if (!provider || !provider[0] || !model || !model[0])
      return host_code_yesno_block(h, session, src, "model",
                                   "No model selected");
  }
  else if (!session[0]) {
    return host_code_yesno_block(h, session, src, "session",
                                 "ERR session missing");
  }
  /* Bred `yn`: `if (lane == 0) setAgent(codeBuf, 'build')` before sending;
   * a subagent lane keeps its own agent. Use the copied session because the
   * config request refreshes/reallocs the service view entries. */
  if (!is_lane && !host_code_apply_agent(h, "build", session, src))
    return 0;
  if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"session\":\"%s\",\"text\":\"%s\"",
           esc_s, text);
  ok = host_send_window_request(h, "code-prompt", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info host_code_yesno action=send session=%s text=%s source=%s "
         "ok=%d response_ok=%d code=%s\n",
         esc_s, text, src, ok, response_ok, code ? code : "");
  fflush(stdout);
  return ok ? 1 : 0;
}

/* Submit the initial prompt from the fresh-Code mount checklist prompt
 * (Bred fresh Code buffer behavior: its prompt input is the first message,
 * not just a session title). Sends code-prompt to the active/new Code view
 * and does not reopen an empty prompt on success. */
int host_code_send_initial_prompt(Host *h, const char *text,
                                  const char *source) {
  char session[160];
  char esc_s[384];
  char esc_t[16384];
  char fields[32768];
  const ServiceViewEntry *e;
  const char *src = source && source[0] ? source : "prompt";
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !text || !text[0])
    return 0;
  session[0] = '\0';
  e = host_find_code_entry(h, NULL, session, sizeof(session), NULL, 0);
  if (!e || !session[0]) {
    printf("info host_code_initial_prompt action=send session= source=%s "
           "ok=0 response_ok=0 code=no_session no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(text, esc_t, sizeof(esc_t)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"session\":\"%s\",\"text\":\"%s\"",
           esc_s, esc_t);
  ok = host_send_window_request(h, "code-prompt", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info host_code_initial_prompt action=send session=%s text_bytes=%zu "
         "source=%s ok=%d response_ok=%d code=%s\n",
         esc_s, strlen(text), src, ok, response_ok, code ? code : "");
  fflush(stdout);
  return ok && response_ok;
}

static int host_code_permission_reply(Host *h, const ServiceViewEntry *e,
                                      const char *decision) {
  char esc_s[256];
  char esc_p[256];
  char fields[1024];

  if (!h || !e || !e->pending_permission || !e->pending_permission[0] ||
      !e->session_id)
    return 0;
  if (json_escape_string(e->session_id, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(e->pending_permission, esc_p, sizeof(esc_p)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"session\":\"%s\",\"request_id\":\"%s\",\"decision\":\"%s\"",
           esc_s, esc_p, decision);
  return host_send_window_request(h, "code-permission", fields);
}

static void host_code_cycle_thinking(Host *h, const char *source);

static const ServiceSession *host_code_session_by_id(const ServiceView *v,
                                                     const char *id) {
  int i;

  if (!v || !id || !id[0])
    return NULL;
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, id) == 0)
      return &v->sessions[i];
  }
  return NULL;
}

static int host_code_lane_active(const ServiceSession *ss) {
  if (!ss)
    return 0;
  if (ss->prompt_active)
    return 1;
  if (!ss->status)
    return 0;
  return strcmp(ss->status, "running") == 0 ||
         strcmp(ss->status, "busy") == 0;
}

/* Bred `m` (`code main tab`): on a subagent/subsession lane return to its
 * root main Code session; on Main focus a child lane, preferring a running
 * one, then the lane last opened, then the last completed child. */
static int host_code_main_tab(Host *h, const ServiceViewEntry *e) {
  const ServiceView *v;
  const ServiceSession *cur;
  const ServiceSession *pick = NULL;
  const ServiceSession *running = NULL;
  const ServiceSession *recent = NULL;
  const ServiceSession *last = NULL;
  char target[160];
  char esc_cur[384];
  char esc_tgt[384];
  const char *session;
  int to_main;
  int found = 0;
  int ok = 0;
  int i;

  if (!h || !h->svc || !e)
    return 0;
  v = service_client_view(h->svc);
  session = e->session_id && e->session_id[0] ? e->session_id : "";
  cur = host_code_session_by_id(v, session);
  if (cur && cur->lane && strcmp(cur->lane, "subagent") == 0 &&
      cur->parent_id && cur->parent_id[0]) {
    to_main = 1;
    snprintf(target, sizeof(target), "%s", cur->parent_id);
    for (i = 0; i < 8; i++) {
      const ServiceSession *p = host_code_session_by_id(v, target);

      if (!p || !p->parent_id || !p->parent_id[0] ||
          (p->lane && strcmp(p->lane, "subagent") != 0))
        break;
      snprintf(target, sizeof(target), "%s", p->parent_id);
    }
  }
  else {
    to_main = 0;
    target[0] = '\0';
    if (!cur) {
      snprintf(target, sizeof(target), "%s", session);
    }
    else {
      for (i = 0; i < v->n_sessions; i++) {
        const ServiceSession *ss = &v->sessions[i];

        if (!ss->parent_id || !cur->id || strcmp(ss->parent_id, cur->id) != 0)
          continue;
        last = ss;
        if (!running && host_code_lane_active(ss))
          running = ss;
        if (ss->id && h->code_last_lane_session[0] &&
            strcmp(h->code_last_lane_session, ss->id) == 0 &&
            h->code_last_lane_parent[0] &&
            strcmp(h->code_last_lane_parent, cur->id) == 0)
          recent = ss;
      }
      pick = running ? running : (recent ? recent : last);
      if (pick && pick->id && pick->id[0]) {
        snprintf(target, sizeof(target), "%s", pick->id);
        found = 1;
      }
    }
  }
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, target) == 0) {
      found = 1;
      break;
    }
  }
  if (!target[0] || !found) {
    log_escape_text(session, esc_cur, sizeof(esc_cur));
    log_escape_text(target, esc_tgt, sizeof(esc_tgt));
    printf("info host_code_main_tab action=%s session=%s target=%s "
           "result=%s ok=0 no_mutation=1\n",
           to_main ? "to-main" : "to-lane", esc_cur, esc_tgt,
           to_main ? "no_parent" : "no_lane");
    fflush(stdout);
    return 1;
  }
  if (cur && cur->id && strcmp(cur->id, target) == 0) {
    log_escape_text(session, esc_cur, sizeof(esc_cur));
    log_escape_text(target, esc_tgt, sizeof(esc_tgt));
    printf("info host_code_main_tab action=%s session=%s target=%s "
           "result=current ok=1 no_mutation=1\n",
           to_main ? "to-main" : "to-lane", esc_cur, esc_tgt);
    fflush(stdout);
    return 1;
  }
  log_escape_text(session, esc_cur, sizeof(esc_cur));
  log_escape_text(target, esc_tgt, sizeof(esc_tgt));
  ok = host_session_select(h, target, "code-main-tab");
  printf("info host_code_main_tab action=%s session=%s target=%s "
         "result=%s ok=%d no_mutation=%d\n",
         to_main ? "to-main" : "to-lane", esc_cur, esc_tgt,
         ok ? "switched" : "failed", ok, ok ? 0 : 1);
  fflush(stdout);
  if (ok)
    h->redraw_needed = 1;
  return 1;
}

/* Bred `most recent agent` (profile binding A-g a): cycle Code buffers in
 * MRU order, preferring one not already visible in a pane. The cycle snapshot
 * is kept while the focused Code view stays on the last target; manually
 * focusing another view rebuilds it from the shared MRU ring. No agents yells
 * "Run an agent first"; a lone focused agent yells "Only agent". */
/* Bred mostRecentAgents holds Code buffers, not per-subagent tabs/lane
 * views. Each main Code view is one buffer; a lane view maps back to its
 * parent main buffer. */
static int host_code_entry_is_main_buffer(const ServiceViewEntry *e) {
  return e && host_entry_is_code(e) && e->session_id && e->session_id[0] &&
         !(e->lane && strcmp(e->lane, "subagent") == 0);
}

static const ServiceViewEntry *host_code_main_buffer_for(
    const ServiceView *v, const ServiceViewEntry *e) {
  int i;

  if (!v || !host_entry_is_code(e) || !e->session_id || !e->session_id[0])
    return NULL;
  if (host_code_entry_is_main_buffer(e))
    return e;
  if (e->parent_session_id && e->parent_session_id[0]) {
    for (i = 0; i < v->n_entries; i++) {
      const ServiceViewEntry *p = &v->entries[i];

      if (host_code_entry_is_main_buffer(p) &&
          strcmp(p->session_id, e->parent_session_id) == 0)
        return p;
    }
  }
  return NULL;
}

static int host_code_agent_visible_in_pane(const ServiceView *v,
                                           const ServiceViewEntry *main) {
  int i;

  if (!v || !main || !main->id || !main->id[0])
    return 0;
  for (i = 0; i < v->n_panes; i++) {
    const ServiceViewEntry *pe;

    if (!v->panes[i].view || !v->panes[i].view[0])
      continue;
    if (strcmp(v->panes[i].view, main->id) == 0)
      return 1;
    pe = service_view_find_entry(v, v->panes[i].view);
    if (pe && host_entry_is_code(pe) && pe->lane &&
        strcmp(pe->lane, "subagent") == 0 && pe->parent_session_id &&
        main->session_id &&
        strcmp(pe->parent_session_id, main->session_id) == 0)
      return 1;
  }
  return 0;
}

/* Record the active main Code buffer (mapped through lanes) in Bred
 * mostRecentAgents order: most recently looked-at first. */
void host_code_agent_recent_observe(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceViewEntry *main;
  int i;
  int found = -1;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  main = host_code_main_buffer_for(v, ae);
  if (!main || !main->id || !main->id[0])
    return;
  for (i = 0; i < h->code_agent_recent_count; i++) {
    if (strcmp(h->code_agent_recent[i], main->id) == 0) {
      found = i;
      break;
    }
  }
  if (found == 0)
    return;
  if (found < 0) {
    if (h->code_agent_recent_count < HOST_CODE_AGENT_CYCLE_CAP)
      h->code_agent_recent_count++;
    found = h->code_agent_recent_count - 1;
  }
  for (i = found; i > 0; i--)
    memcpy(h->code_agent_recent[i], h->code_agent_recent[i - 1],
           HOST_CODE_AGENT_VIEW_CAP);
  snprintf(h->code_agent_recent[0], HOST_CODE_AGENT_VIEW_CAP, "%s",
           main->id);
}

static void host_code_agent_add_id(char ids[][HOST_CODE_AGENT_VIEW_CAP],
                                   int *count, const char *id) {
  int i;

  if (!count || !id || !id[0])
    return;
  if (strlen(id) >= HOST_CODE_AGENT_VIEW_CAP)
    return;
  for (i = 0; i < *count; i++) {
    if (strcmp(ids[i], id) == 0)
      return;
  }
  if (*count >= HOST_CODE_AGENT_CYCLE_CAP)
    return;
  snprintf(ids[*count], HOST_CODE_AGENT_VIEW_CAP, "%s", id);
  (*count)++;
}

static void host_code_agent_rotate(char ids[][HOST_CODE_AGENT_VIEW_CAP],
                                   int count, int start) {
  char tmp[HOST_CODE_AGENT_CYCLE_CAP][HOST_CODE_AGENT_VIEW_CAP];
  int i;

  if (count <= 1 || start <= 0 || start >= count)
    return;
  for (i = 0; i < count; i++)
    snprintf(tmp[i], HOST_CODE_AGENT_VIEW_CAP, "%s",
             ids[(start + i) % count]);
  for (i = 0; i < count; i++)
    memcpy(ids[i], tmp[i], HOST_CODE_AGENT_VIEW_CAP);
}

static void host_code_agent_cycle_start(Host *h, const ServiceView *v,
                                        const char *cur_id) {
  char order[HOST_CODE_AGENT_CYCLE_CAP][HOST_CODE_AGENT_VIEW_CAP];
  int count = 0;
  int cur_idx = -1;
  int start = -1;
  int i;

  if (!h || !v)
    return;
  /* Bred recent order: buffers the user actually looked at, newest first,
   * then never-shown open buffers seeded in creation/entry order (Bred
   * seedAgents). Do not use service ring creation order for unseen views. */
  for (i = 0; i < h->code_agent_recent_count; i++) {
    const ServiceViewEntry *e =
        service_view_find_entry(v, h->code_agent_recent[i]);

    if (host_code_entry_is_main_buffer(e))
      host_code_agent_add_id(order, &count, e->id);
  }
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (host_code_entry_is_main_buffer(e))
      host_code_agent_add_id(order, &count, e->id);
  }
  if (cur_id && cur_id[0]) {
    for (i = 0; i < count; i++) {
      if (strcmp(order[i], cur_id) == 0) {
        cur_idx = i;
        break;
      }
    }
  }
  if (cur_idx >= 0)
    host_code_agent_rotate(order, count, cur_idx + 1);
  for (i = 0; i < count; i++) {
    const ServiceViewEntry *ce;

    if (cur_id && cur_id[0] && strcmp(order[i], cur_id) == 0)
      continue;
    ce = service_view_find_entry(v, order[i]);
    if (!host_code_agent_visible_in_pane(v, ce)) {
      start = i;
      break;
    }
  }
  if (start > 0)
    host_code_agent_rotate(order, count, start);
  h->code_agent_cycle_count = count;
  h->code_agent_cycle_index = 0;
  for (i = 0; i < count; i++)
    memcpy(h->code_agent_cycle[i], order[i], HOST_CODE_AGENT_VIEW_CAP);
  snprintf(h->code_agent_cycle_last, HOST_CODE_AGENT_VIEW_CAP, "%s",
           cur_id ? cur_id : "");
}

static void host_code_agent_cycle_prune(Host *h, const ServiceView *v) {
  char kept[HOST_CODE_AGENT_CYCLE_CAP][HOST_CODE_AGENT_VIEW_CAP];
  int idx;
  int n = 0;
  int i;

  if (!h || !v)
    return;
  idx = h->code_agent_cycle_index;
  for (i = 0; i < h->code_agent_cycle_count; i++) {
    const ServiceViewEntry *e =
        service_view_find_entry(v, h->code_agent_cycle[i]);

    if (!host_code_entry_is_main_buffer(e)) {
      if (i < idx)
        idx--;
      continue;
    }
    snprintf(kept[n], HOST_CODE_AGENT_VIEW_CAP, "%s",
             h->code_agent_cycle[i]);
    n++;
  }
  for (i = 0; i < n; i++)
    memcpy(h->code_agent_cycle[i], kept[i], HOST_CODE_AGENT_VIEW_CAP);
  h->code_agent_cycle_count = n;
  if (n <= 0) {
    h->code_agent_cycle_index = 0;
    return;
  }
  if (idx < 0)
    idx = 0;
  h->code_agent_cycle_index = idx % n;
}

static void host_code_agent_log(const char *src, const char *cur_session,
                                const char *cur_view, const char *tgt_session,
                                const char *tgt_view, const char *result,
                                int ok, int no_mutation) {
  char esc_src[128];
  char esc_cs[384];
  char esc_cv[384];
  char esc_ts[384];
  char esc_tv[384];

  log_escape_text(src ? src : "command", esc_src, sizeof(esc_src));
  log_escape_text(cur_session ? cur_session : "", esc_cs, sizeof(esc_cs));
  log_escape_text(cur_view ? cur_view : "", esc_cv, sizeof(esc_cv));
  log_escape_text(tgt_session ? tgt_session : "", esc_ts, sizeof(esc_ts));
  log_escape_text(tgt_view ? tgt_view : "", esc_tv, sizeof(esc_tv));
  printf("info host_code_most_recent_agent session=%s view=%s "
         "target_session=%s target_view=%s result=%s ok=%d no_mutation=%d "
         "source=%s\n",
         esc_cs, esc_cv, esc_ts, esc_tv, result ? result : "", ok,
         no_mutation, esc_src);
  fflush(stdout);
}

static int host_code_most_recent_agent(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceViewEntry *ce;
  const char *src;
  char cur_session[160];
  char cur_view[160];
  char tgt_session[160];
  char tgt_view[160];
  int restart = 1;
  int ok = 0;
  int next_idx = 0;
  int idx;
  int util_overlay;
  int util_kind = 0;

  if (!h || !h->svc)
    return 0;
  src = host_action_source(h, "command");
  v = service_client_view(h->svc);
  cur_session[0] = '\0';
  cur_view[0] = '\0';
  tgt_session[0] = '\0';
  tgt_view[0] = '\0';
  util_overlay = host_utility_on_active_pane(h);
  if (util_overlay)
    util_kind = host_utility_active_kind(h);
  ae = service_active_entry(v);
  /* A host-local utility overlay (ASCII / Describe Key) is a non-Code
   * current buffer even when layered over a Code view: A-g a switches to
   * the target agent and dismisses the overlay instead of reporting the
   * hidden Code buffer's "Only agent" state. */
  if (!util_overlay) {
    const ServiceViewEntry *cur_main = host_code_main_buffer_for(v, ae);

    if (cur_main) {
      snprintf(cur_session, sizeof(cur_session), "%s",
               cur_main->session_id ? cur_main->session_id : "");
      snprintf(cur_view, sizeof(cur_view), "%s",
               cur_main->id ? cur_main->id : "");
    }
  }
  if (h->code_agent_cycle_count > 0 &&
      strcmp(h->code_agent_cycle_last, cur_view) == 0)
    restart = 0;
  if (!restart) {
    host_code_agent_cycle_prune(h, v);
    if (h->code_agent_cycle_count <= 0)
      restart = 1;
  }
  if (restart)
    host_code_agent_cycle_start(h, v, cur_view);
  if (h->code_agent_cycle_count <= 0) {
    h->code_agent_cycle_index = 0;
    h->code_agent_cycle_last[0] = '\0';
    host_code_agent_log(src, cur_session, cur_view, "", "", "no_agent", 0, 1);
    host_yell(h, src, "Run an agent first");
    return 1;
  }
  if (h->code_agent_cycle_count == 1 && cur_view[0] &&
      strcmp(h->code_agent_cycle[0], cur_view) == 0) {
    h->code_agent_cycle_count = 0;
    h->code_agent_cycle_index = 0;
    h->code_agent_cycle_last[0] = '\0';
    host_code_agent_log(src, cur_session, cur_view, "", "", "only_agent", 0,
                        1);
    host_yell(h, src, "Only agent");
    return 1;
  }
  idx = h->code_agent_cycle_index;
  if (idx < 0 || idx >= h->code_agent_cycle_count)
    idx = 0;
  next_idx = (idx + 1) % h->code_agent_cycle_count;
  snprintf(tgt_view, sizeof(tgt_view), "%s", h->code_agent_cycle[idx]);
  ce = service_view_find_entry(v, tgt_view);
  if (!ce || !host_code_entry_is_main_buffer(ce)) {
    h->code_agent_cycle_count = 0;
    h->code_agent_cycle_index = 0;
    h->code_agent_cycle_last[0] = '\0';
    host_code_agent_log(src, cur_session, cur_view, "", "", "no_agent", 0, 1);
    host_yell(h, src, "Run an agent first");
    return 1;
  }
  snprintf(tgt_session, sizeof(tgt_session), "%s", ce->session_id);
  if (strcmp(tgt_view, cur_view) == 0) {
    h->code_agent_cycle_index = next_idx;
    snprintf(h->code_agent_cycle_last, HOST_CODE_AGENT_VIEW_CAP, "%s",
             tgt_view);
    host_code_agent_log(src, cur_session, cur_view, tgt_session, tgt_view,
                        "current", 1, 1);
    return 1;
  }
  ok = host_session_select(h, tgt_session, "most-recent-agent");
  if (ok) {
    if (util_overlay)
      host_utility_close_ui(h, util_kind, "most-recent-agent", "close");
    h->code_agent_cycle_index = next_idx;
    snprintf(h->code_agent_cycle_last, HOST_CODE_AGENT_VIEW_CAP, "%s",
             tgt_view);
    h->redraw_needed = 1;
    host_code_agent_log(src, cur_session, cur_view, tgt_session, tgt_view,
                        "switched", 1, 0);
  }
  else
    host_code_agent_log(src, cur_session, cur_view, tgt_session, tgt_view,
                        "failed", 0, 1);
  return 1;
}

static HostCmdResult host_cmd_most_recent_agent(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_code_most_recent_agent(h) ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static int host_code_question_cancel(Host *h, const ServiceViewEntry *e) {
  char fields[1024];
  char esc_s[256];
  char esc_q[256];

  if (!h || !e || !e->pending_question || !e->pending_question[0] ||
      !e->session_id)
    return 0;
  if (json_escape_string(e->session_id, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(e->pending_question, esc_q, sizeof(esc_q)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"session\":\"%s\",\"form_id\":\"%s\",\"cancel\":true",
           esc_s, esc_q);
  return host_send_window_request(h, "code-question", fields);
}

/* ---------- Bred-style Code question form (host/window-local state) ---------- */

static void host_question_data_clear(ServiceQuestion *q) {
  int i, j;

  if (!q)
    return;
  free(q->id);
  free(q->title);
  for (i = 0; i < q->n_fields; i++) {
    ServiceQuestionField *f = &q->fields[i];

    free(f->key);
    free(f->title);
    free(f->header);
    free(f->question);
    free(f->description);
    for (j = 0; j < f->n_options; j++) {
      free(f->options[j].value);
      free(f->options[j].label);
      free(f->options[j].description);
    }
    free(f->options);
  }
  free(q->fields);
  memset(q, 0, sizeof(*q));
}

static char *host_question_strdup(const char *s) {
  return s ? strdup(s) : NULL;
}

static int host_question_data_copy(ServiceQuestion *dst,
                                   const ServiceQuestion *src) {
  int i, j;

  host_question_data_clear(dst);
  if (!src)
    return 0;
  dst->id = host_question_strdup(src->id);
  dst->title = host_question_strdup(src->title);
  if (src->n_fields > 0) {
    dst->fields = calloc((size_t)src->n_fields, sizeof(ServiceQuestionField));
    if (!dst->fields)
      return 0;
    dst->n_fields = src->n_fields;
    for (i = 0; i < src->n_fields; i++) {
      const ServiceQuestionField *sf = &src->fields[i];
      ServiceQuestionField *df = &dst->fields[i];

      df->key = host_question_strdup(sf->key);
      df->title = host_question_strdup(sf->title);
      df->header = host_question_strdup(sf->header);
      df->question = host_question_strdup(sf->question);
      df->description = host_question_strdup(sf->description);
      df->custom = sf->custom;
      df->multiple = sf->multiple;
      if (sf->n_options > 0) {
        df->options = calloc((size_t)sf->n_options,
                             sizeof(ServiceQuestionOption));
        if (!df->options)
          return 0;
        df->n_options = sf->n_options;
        for (j = 0; j < sf->n_options; j++) {
          const ServiceQuestionOption *so = &sf->options[j];
          ServiceQuestionOption *dopt = &df->options[j];

          dopt->value = host_question_strdup(so->value);
          dopt->label = host_question_strdup(so->label);
          dopt->description = host_question_strdup(so->description);
        }
      }
    }
  }
  return 1;
}

static void host_question_editor_drop(Host *h) {
  if (h && h->question_editor) {
    slice_free(h->question_editor);
    h->question_editor = NULL;
  }
}

static int host_question_editor_ensure(Host *h) {
  int fi;
  SliceResult res;
  const char *args[1];
  char pbuf[32];
  size_t len;
  size_t cursor;

  if (!h || h->host_question_ui_custom_focus < 0 ||
      h->host_question_ui_custom_focus >= HOST_QUESTION_UI_MAX_FIELDS)
    return 0;
  fi = h->host_question_ui_custom_focus;
  if (h->question_editor) {
    if (strcmp(slice_current_text(h->question_editor),
               h->host_question_ui_custom[fi]) != 0) {
      host_question_editor_drop(h);
    }
    else
      return 1;
  }
  h->question_editor = slice_new(NULL);
  if (!h->question_editor)
    return 0;
  slice_result_init(&res);
  if (!slice_open_text(h->question_editor, "*question-custom*",
                       h->host_question_ui_custom[fi], &res)) {
    slice_result_free(&res);
    host_question_editor_drop(h);
    return 0;
  }
  slice_result_free(&res);
  len = strlen(h->host_question_ui_custom[fi]);
  cursor = h->host_question_ui_custom_cursor;
  if (cursor > len)
    cursor = len;
  snprintf(pbuf, sizeof(pbuf), "%zu", cursor);
  args[0] = pbuf;
  slice_result_init(&res);
  (void)slice_command(h->question_editor, "set-point", args, 1, &res);
  slice_result_free(&res);
  return 1;
}

static void host_question_editor_pull(Host *h) {
  int fi;
  const char *t;
  size_t len;
  size_t cursor;

  if (!h || !h->question_editor)
    return;
  fi = h->host_question_ui_custom_focus;
  if (fi < 0 || fi >= HOST_QUESTION_UI_MAX_FIELDS)
    return;
  t = slice_current_text(h->question_editor);
  if (!t)
    t = "";
  snprintf(h->host_question_ui_custom[fi],
           sizeof(h->host_question_ui_custom[fi]), "%s", t);
  len = strlen(h->host_question_ui_custom[fi]);
  cursor = slice_point(h->question_editor);
  if (cursor > len)
    cursor = len;
  h->host_question_ui_custom_cursor = cursor;
}

static void host_question_ui_reset_active(Host *h) {
  if (!h)
    return;
  host_question_editor_drop(h);
  host_question_data_clear(&h->host_question_ui_data);
  h->host_question_ui_active = 0;
  h->host_question_ui_view[0] = '\0';
  h->host_question_ui_form[0] = '\0';
  h->host_question_ui_session[0] = '\0';
  h->host_question_ui_n_fields = 0;
  memset(h->host_question_ui_n_options, 0,
         sizeof(h->host_question_ui_n_options));
  memset(h->host_question_ui_selected, 0,
         sizeof(h->host_question_ui_selected));
  memset(h->host_question_ui_custom, 0,
         sizeof(h->host_question_ui_custom));
  h->host_question_ui_custom_focus = -1;
  h->host_question_ui_custom_cursor = 0;
  h->host_question_ui_finish_status[0] = '\0';
}

void host_question_ui_reset(Host *h) {
  if (!h)
    return;
  host_question_ui_reset_active(h);
  host_question_data_clear(&h->host_question_ui_record);
  h->host_question_ui_record_status[0] = '\0';
  h->host_question_ui_record_view[0] = '\0';
  h->host_question_ui_record_form[0] = '\0';
  h->host_question_ui_record_session[0] = '\0';
  memset(h->host_question_ui_record_selected, 0,
         sizeof(h->host_question_ui_record_selected));
  memset(h->host_question_ui_record_custom, 0,
         sizeof(h->host_question_ui_record_custom));
}

static const ServiceQuestion *host_question_source(const ServiceViewEntry *e) {
  int i;

  if (!e || !e->pending_question || !e->pending_question[0])
    return NULL;
  if (e->pending_question_data.id && e->pending_question_data.id[0] &&
      strcmp(e->pending_question_data.id, e->pending_question) == 0)
    return &e->pending_question_data;
  for (i = 0; i < e->n_questions; i++) {
    if (e->questions[i].id &&
        strcmp(e->questions[i].id, e->pending_question) == 0)
      return &e->questions[i];
  }
  if (e->pending_question_data.id && e->pending_question_data.id[0])
    return &e->pending_question_data;
  return e->n_questions > 0 ? &e->questions[0] : NULL;
}

static void host_question_ui_finalize_record(Host *h, const char *status) {
  if (!h || !h->host_question_ui_active || !h->host_question_ui_data.id)
    return;
  host_question_data_clear(&h->host_question_ui_record);
  (void)host_question_data_copy(&h->host_question_ui_record,
                                &h->host_question_ui_data);
  snprintf(h->host_question_ui_record_status,
           sizeof(h->host_question_ui_record_status), "%s",
           status && status[0] ? status : "cancelled");
  snprintf(h->host_question_ui_record_view,
           sizeof(h->host_question_ui_record_view), "%s",
           h->host_question_ui_view);
  snprintf(h->host_question_ui_record_form,
           sizeof(h->host_question_ui_record_form), "%s",
           h->host_question_ui_form);
  snprintf(h->host_question_ui_record_session,
           sizeof(h->host_question_ui_record_session), "%s",
           h->host_question_ui_session);
  memcpy(h->host_question_ui_record_selected,
         h->host_question_ui_selected,
         sizeof(h->host_question_ui_record_selected));
  memcpy(h->host_question_ui_record_custom, h->host_question_ui_custom,
         sizeof(h->host_question_ui_record_custom));
  printf("info host_code_question_record action=store view=%s form=%s "
         "status=%s no_mutation=1\n",
         h->host_question_ui_record_view, h->host_question_ui_record_form,
         h->host_question_ui_record_status);
  fflush(stdout);
  h->host_question_ui_finish_status[0] = '\0';
  h->redraw_needed = 1;
}

const ServiceQuestion *host_question_ui_question(const Host *h,
                                                 const ServiceViewEntry *e) {
  (void)e;
  if (!h || !h->host_question_ui_active ||
      !h->host_question_ui_data.id)
    return NULL;
  return &h->host_question_ui_data;
}

int host_question_ui_sync(Host *h, const ServiceViewEntry *e) {
  const ServiceQuestion *q;
  const char *view;
  int have;
  int i;

  if (!h)
    return 0;
  have = e && host_entry_is_code(e) && e->pending_question &&
         e->pending_question[0] && e->session_id && e->session_id[0];
  if (!have) {
    if (h->host_question_ui_active) {
      const char *status = h->host_question_ui_finish_status[0]
                               ? h->host_question_ui_finish_status
                               : "cancelled";

      host_question_ui_finalize_record(h, status);
      host_question_ui_reset_active(h);
      h->redraw_needed = 1;
    }
    return 0;
  }
  view = e->id ? e->id : "";
  if (h->host_question_ui_active &&
      (strcmp(h->host_question_ui_view, view) != 0 ||
       strcmp(h->host_question_ui_form, e->pending_question) != 0 ||
       strcmp(h->host_question_ui_session, e->session_id) != 0)) {
    const char *status = h->host_question_ui_finish_status[0]
                             ? h->host_question_ui_finish_status
                             : "cancelled";

    host_question_ui_finalize_record(h, status);
    host_question_ui_reset_active(h);
  }
  if (!h->host_question_ui_active) {
    host_question_ui_reset_active(h);
    h->host_question_ui_active = 1;
    snprintf(h->host_question_ui_view, sizeof(h->host_question_ui_view),
             "%s", view);
    snprintf(h->host_question_ui_form, sizeof(h->host_question_ui_form),
             "%s", e->pending_question);
    snprintf(h->host_question_ui_session,
             sizeof(h->host_question_ui_session), "%s", e->session_id);
    q = host_question_source(e);
    if (q)
      (void)host_question_data_copy(&h->host_question_ui_data, q);
  }
  q = &h->host_question_ui_data;
  if (q->id) {
    int nf = q->n_fields;

    if (nf < 0)
      nf = 0;
    if (nf > HOST_QUESTION_UI_MAX_FIELDS)
      nf = HOST_QUESTION_UI_MAX_FIELDS;
    h->host_question_ui_n_fields = nf;
    for (i = 0; i < nf; i++) {
      int no = q->fields[i].n_options;

      if (no < 0)
        no = 0;
      if (no > HOST_QUESTION_UI_MAX_OPTIONS)
        no = HOST_QUESTION_UI_MAX_OPTIONS;
      h->host_question_ui_n_options[i] = no;
    }
  }
  else
    h->host_question_ui_n_fields = 0;
  if (h->host_question_ui_custom_focus >= h->host_question_ui_n_fields) {
    h->host_question_ui_custom_focus = -1;
    h->host_question_ui_custom_cursor = 0;
    host_question_editor_drop(h);
  }
  return 1;
}

int host_question_ui_row_count(const Host *h, const ServiceQuestion *q) {
  int total = 1;
  int i;
  int nf;

  (void)h;
  if (!q)
    return 0;
  nf = q->n_fields;
  if (nf > HOST_QUESTION_UI_MAX_FIELDS)
    nf = HOST_QUESTION_UI_MAX_FIELDS;
  if (nf < 0)
    nf = 0;
  for (i = 0; i < nf; i++) {
    const ServiceQuestionField *f = &q->fields[i];
    const char *txt = f->question && f->question[0] ? f->question
                      : (f->description && f->description[0] ? f->description
                                                             : "");
    int no = f->n_options;

    if (no > HOST_QUESTION_UI_MAX_OPTIONS)
      no = HOST_QUESTION_UI_MAX_OPTIONS;
    if (no < 0)
      no = 0;
    if (f->header && f->header[0])
      total++;
    if (txt[0])
      total++;
    total += no;
    if (f->custom)
      total++;
  }
  return total + 1;
}

int host_question_ui_row_map(const Host *h, const ServiceQuestion *q, int row,
                             int *kind, int *fi, int *oi) {
  int cur = 0;
  int i;
  int nf;

  (void)h;
  if (kind)
    *kind = -1;
  if (fi)
    *fi = -1;
  if (oi)
    *oi = -1;
  if (!q || row < 0)
    return 0;
  if (row == 0) {
    if (kind)
      *kind = HOST_QROW_TITLE;
    return 1;
  }
  cur = 1;
  nf = q->n_fields;
  if (nf > HOST_QUESTION_UI_MAX_FIELDS)
    nf = HOST_QUESTION_UI_MAX_FIELDS;
  if (nf < 0)
    nf = 0;
  for (i = 0; i < nf; i++) {
    const ServiceQuestionField *f = &q->fields[i];
    const char *txt = f->question && f->question[0] ? f->question
                      : (f->description && f->description[0] ? f->description
                                                             : "");
    int no = f->n_options;
    int j;

    if (no > HOST_QUESTION_UI_MAX_OPTIONS)
      no = HOST_QUESTION_UI_MAX_OPTIONS;
    if (no < 0)
      no = 0;
    if (f->header && f->header[0]) {
      if (cur == row) {
        if (kind)
          *kind = HOST_QROW_HEADER;
        if (fi)
          *fi = i;
        return 1;
      }
      cur++;
    }
    if (txt[0]) {
      if (cur == row) {
        if (kind)
          *kind = HOST_QROW_TEXT;
        if (fi)
          *fi = i;
        return 1;
      }
      cur++;
    }
    for (j = 0; j < no; j++) {
      if (cur == row) {
        if (kind)
          *kind = HOST_QROW_OPTION;
        if (fi)
          *fi = i;
        if (oi)
          *oi = j;
        return 1;
      }
      cur++;
    }
    if (f->custom) {
      if (cur == row) {
        if (kind)
          *kind = HOST_QROW_CUSTOM;
        if (fi)
          *fi = i;
        return 1;
      }
      cur++;
    }
  }
  if (cur == row) {
    if (kind)
      *kind = HOST_QROW_ACTIONS;
    return 1;
  }
  return 0;
}

int host_question_ui_toggle_option(Host *h, const ServiceViewEntry *e,
                                   const char *source, int fi, int oi) {
  const ServiceQuestion *q;
  int multiple;
  int selected;
  int j;

  if (!h || !host_question_ui_sync(h, e))
    return 0;
  q = host_question_ui_question(h, e);
  if (!q || fi < 0 || fi >= h->host_question_ui_n_fields ||
      fi >= q->n_fields || oi < 0 ||
      oi >= h->host_question_ui_n_options[fi])
    return 0;
  multiple = q->fields[fi].multiple != 0;
  if (!multiple) {
    for (j = 0; j < h->host_question_ui_n_options[fi]; j++)
      h->host_question_ui_selected[fi][j] = 0;
  }
  h->host_question_ui_selected[fi][oi] =
      !h->host_question_ui_selected[fi][oi];
  selected = h->host_question_ui_selected[fi][oi];
  printf("info host_code_question action=toggle view=%s form=%s field=%d "
         "option=%d multiple=%d selected=%d source=%s ok=1\n",
         h->host_question_ui_view, h->host_question_ui_form, fi, oi,
         multiple, selected, source ? source : "pointer");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

void host_question_ui_focus_custom(Host *h, const ServiceViewEntry *e,
                                   const char *source, int fi,
                                   int cursor_end) {
  const ServiceQuestion *q;
  size_t len;

  if (!h || !host_question_ui_sync(h, e))
    return;
  q = host_question_ui_question(h, e);
  if (!q || fi < 0 || fi >= h->host_question_ui_n_fields ||
      fi >= q->n_fields || !q->fields[fi].custom)
    return;
  host_question_editor_drop(h);
  h->host_question_ui_custom_focus = fi;
  len = strlen(h->host_question_ui_custom[fi]);
  h->host_question_ui_custom_cursor =
      cursor_end ? len : (len > 0 ? len : 0);
  (void)host_question_editor_ensure(h);
  printf("info host_code_question action=focus view=%s form=%s field=%d "
         "custom=1 cursor=%zu source=%s ok=1\n",
         h->host_question_ui_view, h->host_question_ui_form, fi,
         h->host_question_ui_custom_cursor, source ? source : "pointer");
  fflush(stdout);
  h->redraw_needed = 1;
}

int host_question_ui_text(Host *h, const ServiceViewEntry *e,
                          const char *source, const char *text) {
  int fi;
  size_t before;
  size_t after;
  SliceResult res;

  if (!h || !text || !text[0] || !host_question_ui_sync(h, e))
    return 0;
  fi = h->host_question_ui_custom_focus;
  if (fi < 0 || fi >= h->host_question_ui_n_fields)
    return 0;
  if (!host_question_editor_ensure(h))
    return 0;
  before = strlen(h->host_question_ui_custom[fi]);
  slice_result_init(&res);
  (void)slice_insert(h->question_editor, text, &res);
  slice_result_free(&res);
  host_question_editor_pull(h);
  after = strlen(h->host_question_ui_custom[fi]);
  printf("info host_code_question action=input view=%s form=%s field=%d "
         "bytes=%zu len=%zu cursor=%zu source=%s ok=1\n",
         h->host_question_ui_view, h->host_question_ui_form, fi,
         after >= before ? after - before : 0, after,
         h->host_question_ui_custom_cursor, source ? source : "text");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_question_ui_skip(Host *h, const ServiceViewEntry *e,
                          const char *source, const char *status) {
  char form[160];
  char view[96];
  int ok;
  int response_ok;

  if (!h || !host_question_ui_sync(h, e))
    return 0;
  snprintf(form, sizeof(form), "%s", h->host_question_ui_form);
  snprintf(view, sizeof(view), "%s", h->host_question_ui_view);
  snprintf(h->host_question_ui_finish_status,
           sizeof(h->host_question_ui_finish_status), "%s",
           status && status[0] ? status : "cancelled");
  ok = host_code_question_cancel(h, e);
  response_ok = ok && service_client_last_ok(h->svc);
  if (ok && response_ok) {
    if (h->host_question_ui_active &&
        strcmp(h->host_question_ui_form, form) == 0) {
      host_question_ui_finalize_record(h, status && status[0] ? status
                                                              : "cancelled");
      host_question_ui_reset_active(h);
    }
    printf("info host_code_question action=skip view=%s form=%s source=%s "
           "status=%s ok=1 no_mutation=0\n",
           view, form, source ? source : "key",
           status && status[0] ? status : "cancelled");
  }
  else {
    h->host_question_ui_finish_status[0] = '\0';
    printf("info host_code_question action=skip view=%s form=%s source=%s "
           "status=%s ok=0 no_mutation=1\n",
           view, form, source ? source : "key",
           status && status[0] ? status : "cancelled");
  }
  fflush(stdout);
  h->redraw_needed = 1;
  return ok && response_ok;
}

int host_question_ui_key_edit(Host *h, const ServiceViewEntry *e,
                              const char *tok, const char *source) {
  static const char *editor_keys[] = {
    "Left", "ArrowLeft", "Right", "ArrowRight", "Home", "End",
    "C-a", "C-e", "C-b", "C-f", "C-n", "C-p", "A-b", "A-f",
    "C-space", "C-@", "A-w", "C-w", "C-k", "C-y", "A-y",
    "A-d", "A-Delete", "A-Backspace", "A-BS",
    "A-c", "A-l", "A-u", "A-t",
    "C-x t", "C-x C-x", "C-x u", "C-x C-r", "C-x r", "C-z", "C-/",
    "Backspace", "BS", "Delete", "C-d", "A-<", "A->"
  };
  int fi;
  const char *key = tok;
  int i;
  int use_key = 0;
  size_t before;
  size_t cursor_before;
  SliceResult res;

  if (!h || !tok)
    return 0;
  fi = h->host_question_ui_custom_focus;
  if (fi < 0 || fi >= h->host_question_ui_n_fields)
    return 0;
  if (!host_question_editor_ensure(h))
    return 0;
  before = strlen(h->host_question_ui_custom[fi]);
  cursor_before = h->host_question_ui_custom_cursor;
  if (strcmp(tok, "Escape") == 0 || strcmp(tok, "C-g") == 0) {
    host_question_editor_pull(h);
    host_question_editor_drop(h);
    h->host_question_ui_custom_focus = -1;
    h->host_question_ui_custom_cursor = 0;
    printf("info host_code_question action=unfocus view=%s form=%s field=%d "
           "source=%s ok=1\n",
           h->host_question_ui_view, h->host_question_ui_form, fi,
           source ? source : "key");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
      strcmp(tok, "RET") == 0 || strcmp(tok, "C-m") == 0) {
    host_question_editor_pull(h);
    (void)host_question_ui_submit(h, e, source ? source : "key");
    return 1;
  }
  if (strcmp(tok, "C-j") == 0 || strcmp(tok, "A-j") == 0)
    return 1;
  if (strcmp(tok, "Space") == 0 || strcmp(tok, "SPC") == 0 ||
      strcmp(tok, " ") == 0)
    return host_question_ui_text(h, e, source ? source : "key", " ");
  if (tok[0] && !tok[1] && (unsigned char)tok[0] >= 32 &&
      (unsigned char)tok[0] < 127)
    return host_question_ui_text(h, e, source ? source : "key", tok);
  {
    if (strcmp(tok, "C-h") == 0)
      key = "Backspace";
    for (i = 0; i < (int)(sizeof(editor_keys) / sizeof(editor_keys[0])); i++) {
      if (strcmp(key, editor_keys[i]) == 0) {
        use_key = 1;
        break;
      }
    }
    if (!use_key)
      return 0;
    slice_result_init(&res);
    (void)slice_key(h->question_editor, key, &res);
    slice_result_free(&res);
    host_question_editor_pull(h);
  }
  printf("info host_code_question action=edit view=%s form=%s field=%d "
         "key=%s bytes=%zu len=%zu cursor=%zu source=%s ok=1\n",
         h->host_question_ui_view, h->host_question_ui_form, fi, key,
         strlen(h->host_question_ui_custom[fi]) >= before
             ? strlen(h->host_question_ui_custom[fi]) - before : 0,
         strlen(h->host_question_ui_custom[fi]),
         h->host_question_ui_custom_cursor, source ? source : "key");
  fflush(stdout);
  (void)cursor_before;
  h->redraw_needed = 1;
  return 1;
}

int host_question_ui_custom_key(Host *h, const char *seq) {
  const ServiceViewEntry *e;

  if (!h || !h->svc || host_prompt_focused(h) || !seq || !seq[0])
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_entry_is_code(e))
    return 0;
  if (!host_question_ui_sync(h, e))
    return 0;
  if (h->host_question_ui_custom_focus < 0)
    return 0;
  if (host_question_ui_key_edit(h, e, seq, "key"))
    return 1;
  if (strcmp(seq, "C-x") == 0 || strcmp(seq, "C-h") == 0 ||
      strcmp(seq, "C-c") == 0 || strcmp(seq, "A-g") == 0)
    return 0;
  return 1;
}

int host_question_ui_submit(Host *h, const ServiceViewEntry *e,
                            const char *source) {
  const ServiceQuestion *q;
  char answer[4096];
  char fields[4608];
  char esc_s[384];
  char esc_f[384];
  size_t used = 0;
  int i;
  int ok;
  int response_ok;
  const char *code;
  char session[160];
  char form[160];
  char view[96];
  int nfields_before;

  if (!h || !host_question_ui_sync(h, e))
    return 0;
  if (h->host_question_ui_custom_focus >= 0)
    host_question_editor_pull(h);
  q = host_question_ui_question(h, e);
  if (!q)
    return 0;
  nfields_before = h->host_question_ui_n_fields;
  snprintf(session, sizeof(session), "%s",
           h->host_question_ui_session);
  snprintf(form, sizeof(form), "%s", h->host_question_ui_form);
  snprintf(view, sizeof(view), "%s", h->host_question_ui_view);
  answer[0] = '\0';
  if (snprintf(answer + used, sizeof(answer) - used, "{") < 0)
    return 0;
  used++;
  for (i = 0; i < h->host_question_ui_n_fields && i < q->n_fields; i++) {
    const ServiceQuestionField *f = &q->fields[i];
    char key[256];
    char ek[1024];
    int j;

    if (f->key && f->key[0])
      snprintf(key, sizeof(key), "%s", f->key);
    else
      snprintf(key, sizeof(key), "%d", i);
    if (json_escape_string(key, ek, sizeof(ek)) != 0)
      return 0;
    if (i > 0)
      answer[used++] = ',';
    if (used + strlen(ek) + 8 >= sizeof(answer))
      return 0;
    used += (size_t)snprintf(answer + used, sizeof(answer) - used,
                             "\"%s\":", ek);
    if (f->multiple) {
      int first = 1;

      if (used + 2 >= sizeof(answer))
        return 0;
      answer[used++] = '[';
      for (j = 0; j < h->host_question_ui_n_options[i]; j++) {
        const ServiceQuestionOption *o;
        const char *val;
        char ev[2048];

        if (!h->host_question_ui_selected[i][j] || j >= f->n_options)
          continue;
        o = &f->options[j];
        val = o->value && o->value[0] ? o->value
              : (o->label ? o->label : "");
        if (json_escape_string(val, ev, sizeof(ev)) != 0)
          return 0;
        if (used + strlen(ev) + 8 >= sizeof(answer))
          return 0;
        used += (size_t)snprintf(answer + used, sizeof(answer) - used,
                                 "%s\"%s\"", first ? "" : ",", ev);
        first = 0;
      }
      if (h->host_question_ui_custom[i][0]) {
        char ev[2048];

        if (json_escape_string(h->host_question_ui_custom[i], ev,
                               sizeof(ev)) != 0)
          return 0;
        if (used + strlen(ev) + 8 >= sizeof(answer))
          return 0;
        used += (size_t)snprintf(answer + used, sizeof(answer) - used,
                                 "%s\"%s\"", first ? "" : ",", ev);
      }
      if (used + 2 >= sizeof(answer))
        return 0;
      answer[used++] = ']';
      answer[used] = '\0';
    }
    else {
      const char *val = NULL;
      char ev[2048];

      for (j = 0; j < h->host_question_ui_n_options[i]; j++) {
        if (h->host_question_ui_selected[i][j] && j < f->n_options) {
          const ServiceQuestionOption *o = &f->options[j];

          val = o->value && o->value[0] ? o->value
                : (o->label ? o->label : "");
          break;
        }
      }
      if (!val && h->host_question_ui_custom[i][0])
        val = h->host_question_ui_custom[i];
      if (!val)
        val = "";
      if (json_escape_string(val, ev, sizeof(ev)) != 0)
        return 0;
      if (used + strlen(ev) + 8 >= sizeof(answer))
        return 0;
      used += (size_t)snprintf(answer + used, sizeof(answer) - used,
                               "\"%s\"", ev);
    }
  }
  if (used + 2 >= sizeof(answer))
    return 0;
  answer[used++] = '}';
  answer[used] = '\0';
  if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(form, esc_f, sizeof(esc_f)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"session\":\"%s\",\"form_id\":\"%s\",\"answer\":%s",
           esc_s, esc_f, answer);
  snprintf(h->host_question_ui_finish_status,
           sizeof(h->host_question_ui_finish_status), "%s", "answered");
  ok = host_send_window_request(h, "code-question", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  printf("info host_code_question action=answer view=%s form=%s fields=%d "
         "source=%s ok=%d response_ok=%d code=%s no_mutation=%d\n",
         view, form, nfields_before,
         source ? source : "key", ok, response_ok, code ? code : "",
         ok && response_ok ? 0 : 1);
  fflush(stdout);
  if (ok && response_ok) {
    if (h->host_question_ui_active &&
        strcmp(h->host_question_ui_form, form) == 0) {
      host_question_ui_finalize_record(h, "answered");
      host_question_ui_reset_active(h);
    }
    h->redraw_needed = 1;
  }
  else
    h->host_question_ui_finish_status[0] = '\0';
  return ok && response_ok;
}

/* Bred `s` (`skip question or stop`): a pending question is skipped; otherwise
 * the first press arms the focused session/active lane for five seconds and
 * the second press interrupts that exact session. */
static int host_code_stop_or_arm(Host *h, const ServiceViewEntry *e) {
  char session[160];
  char target[160];
  char esc[384];
  char json[512];
  char fields[640];
  double now;
  int expired = 0;
  int confirm;
  int ok;

  if (!h || !e || !e->session_id || !e->session_id[0]) {
    printf("info host_code_stop action=noop session= result=no_session "
           "ok=0 no_mutation=1\n");
    fflush(stdout);
    return 1;
  }
  snprintf(session, sizeof(session), "%s", e->session_id);
  now = now_ms();
  confirm = h->code_stop_pending_session[0] &&
            now <= h->code_stop_pending_until_ms;
  if (!confirm && h->code_stop_pending_session[0]) {
    log_escape_text(h->code_stop_pending_session, esc, sizeof(esc));
    printf("info host_code_stop action=timeout session=%s result=expired "
           "ok=0 no_mutation=1\n", esc);
    fflush(stdout);
    h->code_stop_pending_session[0] = '\0';
    h->code_stop_pending_until_ms = 0.0;
    expired = 1;
  }
  if (confirm) {
    snprintf(target, sizeof(target), "%s", h->code_stop_pending_session);
    h->code_stop_pending_session[0] = '\0';
    h->code_stop_pending_until_ms = 0.0;
    log_escape_text(target, esc, sizeof(esc));
    if (json_escape_string(target, json, sizeof(json)) != 0)
      return 0;
    snprintf(fields, sizeof(fields), "\"session\":\"%s\"", json);
    ok = host_send_window_request(h, "code-interrupt", fields);
    printf("info host_code_stop action=stop session=%s result=%s ok=%d "
           "no_mutation=%d source=key\n",
           esc, ok ? "interrupted" : "failed", ok, ok ? 0 : 1);
    fflush(stdout);
    host_yell(h, "key", ok ? "Stopped agent" : "Stop failed");
    if (ok)
      h->redraw_needed = 1;
    return 1;
  }
  snprintf(h->code_stop_pending_session,
           sizeof(h->code_stop_pending_session), "%s", session);
  h->code_stop_pending_until_ms = now + 5000.0;
  log_escape_text(session, esc, sizeof(esc));
  printf("info host_code_stop action=arm session=%s timeout_ms=5000 "
         "result=armed ok=1 no_mutation=1 source=key%s\n",
         esc, expired ? " previous=expired" : "");
  fflush(stdout);
  host_yell(h, "key", "Again to stop agent");
  h->redraw_needed = 1;
  return 1;
}

static int host_code_row_select_request(Host *h,
                                        const ServiceViewEntry *e) {
  const ServiceRow *sr;
  const char *selid;
  int idx;
  char fields[1024];
  char esc[512];

  if (!h || !e)
    return 0;
  sr = host_code_selected_row(e);
  selid = host_code_selected_row_id(e);
  idx = host_code_row_selected_index(e);
  if (!selid && sr && sr->id && sr->id[0])
    selid = sr->id;
  if (selid && selid[0]) {
    if (json_escape_string(selid, esc, sizeof(esc)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"select\",\"row_id\":\"%s\"", esc);
    return host_send_window_request(h, "code-row", fields);
  }
  if (idx >= 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"select\",\"index\":%d",
             idx);
    return host_send_window_request(h, "code-row", fields);
  }
  return 0;
}

static int host_code_key(Host *h, const ServiceViewEntry *e, const char *tok) {
  char fields[1024];
  int edge;
  int question_active;

  if (!tok || !tok[0] || !e)
    return 0;
  question_active = host_question_ui_sync(h, e);
  if (question_active && h->host_question_ui_custom_focus >= 0) {
    if (host_question_ui_key_edit(h, e, tok, "key"))
      return 1;
    return 1;
  }
  /* Bred Code mode binds Space/Backspace (and Page/C-v/A-v) to display-style
   * page down/up, like every other non-editable display/view buffer. */
  {
    int pdir = host_display_page_key_dir(tok);

    if (pdir != 0) {
      host_scroll_page_dir(h, pdir, "key", tok);
      return 1;
    }
  }
  edge = host_buffer_edge_token(tok);
  if (edge >= 0)
    return host_scroll_to_edge(h, edge);
  if (strcmp(tok, "j") == 0 || strcmp(tok, "Down") == 0 ||
      strcmp(tok, "C-n") == 0) {
    host_scroll_by(h, 1);
    return 1;
  }
  if (strcmp(tok, "k") == 0 || strcmp(tok, "Up") == 0 ||
      strcmp(tok, "C-p") == 0) {
    host_scroll_by(h, -1);
    return 1;
  }
  if (strcmp(tok, "t") == 0) {
    host_code_cycle_thinking(h, "key");
    return 1;
  }
  if (strcmp(tok, "m") == 0)
    return host_code_main_tab(h, e);
  if (strcmp(tok, "s") == 0) {
    if (e->pending_question && e->pending_question[0] && e->session_id) {
      char session[160];
      char form[160];
      char esc_s[384];
      char esc_f[384];
      int ok;

      snprintf(session, sizeof(session), "%s", e->session_id);
      snprintf(form, sizeof(form), "%s", e->pending_question);
      ok = host_question_ui_skip(h, e, "key", "skipped");
      log_escape_text(session, esc_s, sizeof(esc_s));
      log_escape_text(form, esc_f, sizeof(esc_f));
      printf("info host_code_stop action=skip_question session=%s form=%s "
             "result=%s ok=%d no_mutation=%d source=key\n",
             esc_s, esc_f, ok ? "skipped" : "failed", ok, ok ? 0 : 1);
      fflush(stdout);
      return 1;
    }
    return host_code_stop_or_arm(h, e);
  }
  if (strcmp(tok, "[") == 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"move\",\"delta\":-1");
    return host_send_window_request(h, "code-row", fields);
  }
  if (strcmp(tok, "]") == 0) {
    snprintf(fields, sizeof(fields), "\"action\":\"move\",\"delta\":1");
    return host_send_window_request(h, "code-row", fields);
  }
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "Return") == 0 ||
      strcmp(tok, "RET") == 0 || strcmp(tok, "C-m") == 0)
    return host_code_enter_prompt_action(h, "key");
  if (strcmp(tok, "+") == 0 || strcmp(tok, "plus") == 0 ||
      strcmp(tok, "KP_Add") == 0) {
    /* The Code modeline + control and plain Enter both open a fresh Code
     * prompt; the keyboard + key matches them instead of falling through to
     * the empty-key shrug. */
    return host_code_enter_prompt_action(h, "key");
  }
  if (strcmp(tok, "b") == 0 || strcmp(tok, "p") == 0) {
    if (host_code_entry_subagent_lane(e)) {
      printf("info host_code_config action=agent session=%s source=key "
             "mode=code ok=0 response_ok=0 code=subagent_lane "
             "reason=subagent_lane no_mutation=1\n",
             e->session_id ? e->session_id : "");
      fflush(stdout);
      return 1;
    }
    (void)host_code_apply_agent(h, strcmp(tok, "b") == 0 ? "build" : "planner",
                                e->session_id, "key");
    return 1;
  }
  if (strcmp(tok, "y") == 0) {
    if (e->pending_permission && e->pending_permission[0] && e->session_id)
      return host_code_permission_reply(h, e, "once");
    return host_code_yesno_action(h, e, 1, "key");
  }
  if (strcmp(tok, "a") == 0) {
    if (e->pending_permission && e->pending_permission[0] && e->session_id)
      return host_code_permission_reply(h, e, "always");
    if (e->pending_question && e->pending_question[0] && e->session_id) {
      (void)host_question_ui_submit(h, e, "key");
      return 1;
    }
    return 1;
  }
  if (strcmp(tok, "q") == 0) {
    /* Bred Code: q is the shared bury key (answer question stays on the
     * command/row action, not on q). */
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(tok, "N") == 0) {
    (void)host_open_code_new_prompt(h, "key", "");
    return 1;
  }
  if (strcmp(tok, "Escape") == 0 || strcmp(tok, "C-g") == 0) {
    if (e->pending_question && e->pending_question[0] && e->session_id) {
      (void)host_question_ui_skip(h, e, "key", "cancelled");
      return 1;
    }
    return 0;
  }
  return 0;
}


static int host_output_rerun_request(Host *h, const ServiceViewEntry *e) {
  char esc[128];
  char fields[256];

  if (!h || !e || !e->id || !e->id[0])
    return 0;
  if (json_escape_string(e->id, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"rerun\",\"view\":\"%s\"", esc);
  return host_send_window_request(h, "shell-run", fields);
}


static int host_output_line_current(Host *h, const ServiceViewEntry *e) {
  const ServiceView *v;
  const ServicePane *p;
  int line = 0;

  if (!h || !e)
    return 0;
  if (e->has_point_offset && e->point_line >= 0)
    return e->point_line;
  if (e->id && h->host_output_line_view[0] &&
      strcmp(h->host_output_line_view, e->id) == 0)
    return h->host_output_line;
  v = service_client_view(h->svc);
  p = host_pane_for_entry(v, e);
  if (p && p->first_line > 0)
    line = p->first_line;
  return line;
}


/* Send shell-error (navigate/select diagnostic) and, when a valid diagnostic
 * is selected, follow with the existing interactive open-file replace request
 * so point/reveal/read-only behavior matches Enter/e elsewhere. */
static HostCmdResult host_output_error_request_ex(Host *h,
                                                   const ServiceViewEntry *e,
                                                   const char *action,
                                                   int line,
                                                   const char *source,
                                                   int other_pane) {
  char esc[160];
  char fields[512];
  char view_id[160];
  char path_esc[1024];
  char sev_esc[128];
  char msg_esc[1024];
  const ServiceErrorNav *nav;
  const char *st;
  const char *code;
  int ok;

  if (!h || !h->svc || !e || !e->id || !e->id[0] || !action)
    return HOST_CMD_CONTEXT;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(view_id, esc, sizeof(esc)) != 0)
    return HOST_CMD_FAILED;
  if (strcmp(action, "line") == 0)
    snprintf(fields, sizeof(fields),
             "\"action\":\"line\",\"view\":\"%s\",\"line\":%d",
             esc, line);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"%s\",\"view\":\"%s\"", action, esc);
  if (!host_send_window_request(h, "shell-error", fields))
    return HOST_CMD_FAILED;
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  nav = service_client_last_error_nav(h->svc);
  st = nav && nav->valid && nav->status[0] ? nav->status : "";
  path_esc[0] = '\0';
  sev_esc[0] = '\0';
  msg_esc[0] = '\0';
  if (nav && nav->valid) {
    log_escape_text(nav->path, path_esc, sizeof(path_esc));
    log_escape_text(nav->severity, sev_esc, sizeof(sev_esc));
    log_escape_text(nav->message, msg_esc, sizeof(msg_esc));
  }
  printf("info host_output action=%s view=%s source=%s ok=%d status=%s "
         "code=%s count=%d index=%d skipped=%d truncated=%d path=\"%s\" "
         "line=%d col=%d severity=%s message=\"%s\" output_line=%d\n",
         action, view_id, source ? source : "", ok, st, code ? code : "",
         nav && nav->valid ? nav->count : 0,
         nav && nav->valid ? nav->index : -1,
         nav && nav->valid ? nav->skipped : 0,
         nav && nav->valid ? nav->truncated : 0, path_esc,
         nav && nav->valid ? nav->line : 0,
         nav && nav->valid ? nav->col : 0, sev_esc, msg_esc,
         nav && nav->valid ? nav->output_line : 0);
  fflush(stdout);
  if (!ok)
    return HOST_CMD_FAILED;
  if (!nav || !nav->valid || strcmp(st, "selected") != 0)
    return HOST_CMD_NOOP;
  if (!nav->path[0] || nav->line < 1)
    return HOST_CMD_NOOP;
  if (json_escape_string(nav->path, path_esc, sizeof(path_esc)) != 0)
    return HOST_CMD_FAILED;
  {
    char open_fields[2048];
    int oline = nav->line > 0 ? nav->line : 1;
    int ocol = nav->col > 0 ? nav->col : 1;
    const ServiceView *v;
    const ServiceViewEntry *ae;
    int open_ok;
    const char *open_code;

    if (other_pane)
      snprintf(open_fields, sizeof(open_fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":%d,"
               "\"open_in\":\"split\",\"orientation\":\"vertical\","
               "\"base\":\"workspace\"",
               path_esc, oline, ocol);
    else
      snprintf(open_fields, sizeof(open_fields),
               "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true,"
               "\"base\":\"workspace\"",
               path_esc, oline, ocol);
    if (!host_send_window_request(h, "open-file", open_fields)) {
      printf("info host_output action=open_error view=%s source=%s ok=0 "
             "reason=send_failed\n", view_id, source ? source : "");
      fflush(stdout);
      return HOST_CMD_NOOP;
    }
    open_ok = service_client_last_ok(h->svc);
    open_code = service_client_last_code(h->svc);
    v = service_client_view(h->svc);
    ae = service_active_entry(v);
    printf("info host_output action=open_error view=%s source=%s ok=%d "
           "code=%s opened_view=%s point_line=%d point_col=%d\n",
           view_id, source ? source : "", open_ok,
           open_code ? open_code : "",
           ae && ae->id ? ae->id : "",
           ae ? ae->point_line : -1, ae ? ae->point_col : -1);
    fflush(stdout);
    return open_ok ? HOST_CMD_OK : HOST_CMD_NOOP;
  }
}


HostCmdResult host_output_error_request(Host *h, const ServiceViewEntry *e,
                                               const char *action, int line,
                                               const char *source) {
  return host_output_error_request_ex(h, e, action, line, source, 0);
}


/* JSON-escape arbitrary bytes (including C0 controls) into a string body. */
static int host_output_json_escape_bytes(const unsigned char *src, size_t len,
                                         char *dst, size_t cap) {
  static const char hex[] = "0123456789abcdef";
  size_t i, n = 0;

  if (!dst || cap < 8)
    return -1;
  for (i = 0; i < len; i++) {
    unsigned char c = src[i];
    if (c == '"' || c == '\\') {
      if (n + 3 >= cap)
        return -1;
      dst[n++] = '\\';
      dst[n++] = (char)c;
    }
    else if (c == '\n' || c == '\r' || c == '\t') {
      if (n + 3 >= cap)
        return -1;
      dst[n++] = '\\';
      dst[n++] = c == '\n' ? 'n' : (c == '\r' ? 'r' : 't');
    }
    else if (c < 0x20 || c == 0x7f) {
      if (n + 7 >= cap)
        return -1;
      dst[n++] = '\\';
      dst[n++] = 'u';
      dst[n++] = '0';
      dst[n++] = '0';
      dst[n++] = hex[(c >> 4) & 0xf];
      dst[n++] = hex[c & 0xf];
    }
    else {
      if (n + 2 >= cap)
        return -1;
      dst[n++] = (char)c;
    }
  }
  dst[n] = '\0';
  return 0;
}

/* Map a host key token to bytes for the focused running output's PTY. In
 * quoted phase (Emacs C-q), control keys become their literal bytes; ordinary
 * phase forwards printable text, Enter, Tab, Backspace, and readline arrows
 * while leaving Trich prefixes/chords (C-c, C-x, A-x, etc.) alone. */
static size_t host_output_token_bytes(const char *tok, int quoted,
                                      unsigned char *out, size_t cap) {
  size_t len;

  if (!tok || !tok[0])
    return 0;
  len = strlen(tok);
  if (strcmp(tok, "Left") == 0 || strcmp(tok, "ArrowLeft") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'D';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "Right") == 0 || strcmp(tok, "ArrowRight") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'C';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "Up") == 0 || strcmp(tok, "ArrowUp") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'A';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "Down") == 0 || strcmp(tok, "ArrowDown") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'B';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "Home") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'H';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "End") == 0) {
    if (cap >= 3) {
      out[0] = 0x1b; out[1] = '['; out[2] = 'F';
      return 3;
    }
    return 0;
  }
  if (strcmp(tok, "Delete") == 0) {
    if (cap >= 4) {
      out[0] = 0x1b; out[1] = '['; out[2] = '3'; out[3] = '~';
      return 4;
    }
    return 0;
  }
  if (strcmp(tok, "Space") == 0 || strcmp(tok, "SPC") == 0 ||
      strcmp(tok, " ") == 0) {
    if (cap >= 1) { out[0] = ' '; return 1; }
    return 0;
  }
  if (strcmp(tok, "Enter") == 0 || strcmp(tok, "RET") == 0 ||
      strcmp(tok, "Return") == 0 || strcmp(tok, "C-m") == 0) {
    if (cap >= 1) { out[0] = '\r'; return 1; }
    return 0;
  }
  if (strcmp(tok, "Tab") == 0) {
    if (cap >= 1) { out[0] = '\t'; return 1; }
    return 0;
  }
  if (strcmp(tok, "C-h") == 0) {
    if (cap >= 1) { out[0] = quoted ? 0x08 : 0x7f; return 1; }
    return 0;
  }
  if (strcmp(tok, "Backspace") == 0 || strcmp(tok, "BS") == 0 ||
      strcmp(tok, "Delete") == 0) {
    if (cap >= 1) { out[0] = 0x7f; return 1; }
    return 0;
  }
  if (strcmp(tok, "Escape") == 0 || strcmp(tok, "Esc") == 0) {
    if (!quoted)
      return 0;
    if (cap >= 1) { out[0] = 0x1b; return 1; }
    return 0;
  }
  if (len >= 3 && tok[0] == 'C' && tok[1] == '-') {
    char k = tok[2];
    if (tok[3] != '\0') {
      if (strcmp(tok, "C-space") == 0) {
        if (quoted && cap >= 1) { out[0] = 0x00; return 1; }
        return 0;
      }
      return 0;
    }
    if (!quoted) {
      /* Leave Trich's Ctrl bindings (C-c prefix, C-d delete-char, etc.) to
       * the normal host/service routing; C-q itself is handled separately. */
      return 0;
    }
    if (cap < 1)
      return 0;
    if (k >= 'a' && k <= 'z') { out[0] = (unsigned char)(k - 'a' + 1); return 1; }
    if (k >= 'A' && k <= 'Z') { out[0] = (unsigned char)(k - 'A' + 1); return 1; }
    if (k == '@' || k == ' ') { out[0] = 0x00; return 1; }
    if (k == '[') { out[0] = 0x1b; return 1; }
    if (k == '\\') { out[0] = 0x1c; return 1; }
    if (k == ']') { out[0] = 0x1d; return 1; }
    if (k == '^') { out[0] = 0x1e; return 1; }
    if (k == '_') { out[0] = 0x1f; return 1; }
    if (k == '?') { out[0] = 0x7f; return 1; }
    return 0;
  }
  if (quoted) {
    if (len == 1 && cap >= 1) {
      out[0] = (unsigned char)tok[0];
      return 1;
    }
    return 0;
  }
  if (len == 1 && (unsigned char)tok[0] >= 32 &&
      (unsigned char)tok[0] != 127) {
    if (cap >= 1) { out[0] = (unsigned char)tok[0]; return 1; }
    return 0;
  }
  if ((unsigned char)tok[0] >= 0x80 && len <= 8) {
    size_t i;
    for (i = 0; i < len; i++) {
      if ((unsigned char)tok[i] < 0x20 || (unsigned char)tok[i] == 0x7f)
        return 0;
    }
    if (len <= cap) {
      memcpy(out, tok, len);
      return len;
    }
  }
  return 0;
}

static int host_output_stdin_send(Host *h, const ServiceViewEntry *e,
                                  const unsigned char *bytes, size_t len,
                                  const char *source) {
  char view_esc[160];
  char view_id[160];
  char data_esc[32768];
  char fields[33152];
  int ok;

  if (!h || !h->svc || !e || !e->id || !e->id[0] || !len || len > 4096)
    return 0;
  snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (json_escape_string(view_id, view_esc, sizeof(view_esc)) != 0)
    return 0;
  if (host_output_json_escape_bytes(bytes, len, data_esc, sizeof(data_esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"view\":\"%s\",\"data\":\"%s\"", view_esc, data_esc);
  ok = host_send_window_request(h, "shell-stdin", fields);
  printf("info host_output_stdin action=input view=%s source=%s bytes=%zu ok=%d\n",
         view_id, source ? source : "key", len, ok);
  fflush(stdout);
  return ok;
}

int host_output_stdin_text(Host *h, const char *text, size_t len) {
  const ServiceViewEntry *e;
  const char *surface;

  if (!h || !h->svc || !text || !len)
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_entry_is_output(e) || !e->output_running ||
      e->output_interactive || host_apt_surface(e))
    return 0;
  surface = e->surface && e->surface[0] ? e->surface : e->output_kind;
  if (surface && strcmp(surface, "compile") == 0)
    return 0;
  return host_output_stdin_send(h, e, (const unsigned char *)text, len, "text");
}

int host_output_running_key(Host *h, const char *seq) {
  const ServiceViewEntry *e;
  const char *surface;
  unsigned char bytes[16];
  size_t n;
  int quoted;

  if (!h || !h->svc || !seq || !seq[0])
    return 0;
  e = host_focused_entry(h);
  if (!e || !host_entry_is_output(e) || !e->output_running ||
      e->output_interactive || host_apt_surface(e))
    return 0;
  surface = e->surface && e->surface[0] ? e->surface : e->output_kind;
  if (surface && strcmp(surface, "compile") == 0)
    return 0;
  quoted = h->host_output_quote_pending &&
           h->host_output_quote_view[0] &&
           e->id && strcmp(h->host_output_quote_view, e->id) == 0;
  if (h->host_output_quote_pending && !quoted)
    h->host_output_quote_pending = 0;
  if (quoted) {
    h->host_output_quote_pending = 0;
    h->host_output_quote_view[0] = '\0';
    n = host_output_token_bytes(seq, 1, bytes, sizeof(bytes));
    if (n) {
      (void)host_output_stdin_send(h, e, bytes, n, "key");
    }
    else {
      printf("info host_output_stdin action=quote_drop view=%s source=key\n",
             e->id ? e->id : "");
      fflush(stdout);
    }
    return 1;
  }
  if (strcmp(seq, "C-q") == 0) {
    h->host_output_quote_pending = 1;
    snprintf(h->host_output_quote_view, sizeof(h->host_output_quote_view), "%s",
             e->id ? e->id : "");
    printf("info host_output_stdin action=quote view=%s source=key\n",
           e->id ? e->id : "");
    fflush(stdout);
    return 1;
  }
  n = host_output_token_bytes(seq, 0, bytes, sizeof(bytes));
  if (!n)
    return 0;
  (void)host_output_stdin_send(h, e, bytes, n, "key");
  return 1;
}

/* Output views are read-only transient logs (interactive Shell/Apt retain their
 * editable prompts). Shell/Compile mode overrides:
 *  - q buries (both surfaces; existing Trich output override)
 *  - Compile: n/p diagnostic nav, e/Enter edit selected diagnostic (line),
 *    o edit in other pane (vertical split), Space/Backspace viewport scroll
 *  - Shell while running: plain text/Enter/Tab/Backspace/arrows and C-q
 *    quoted control bytes go to the PTY stdin (host_output_running_key)
 *  - Shell exited: g reruns the finished command
 *  - Shell/Compile otherwise: read-only line navigation/copy/diagnostics. */
static int host_output_key(Host *h, const ServiceViewEntry *e, const char *tok) {
  int compile;
  int commit_result;
  int page;

  if (!tok || !tok[0] || !e)
    return 0;
  compile = (e->surface && strcmp(e->surface, "compile") == 0) ||
            (e->output_kind && strcmp(e->output_kind, "compile") == 0);
  commit_result = e->output_command &&
                  strstr(e->output_command,
                         "git commit --allow-empty-message") != NULL;
  if (strcmp(tok, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (host_apt_surface(e))
    return host_apt_key(h, e, tok);
  if (host_entry_is_interactive_shell(e)) {
    if (host_shell_key(h, e, tok))
      return 1;
  }
  if (commit_result && strcmp(tok, "g") == 0)
    return 1;
  if (compile || commit_result) {
    if (strcmp(tok, "n") == 0 || strcmp(tok, "p") == 0) {
      (void)host_output_error_request(h, e,
                                      strcmp(tok, "n") == 0 ? "next" : "prev",
                                      -1, "key");
      return 1;
    }
    if (strcmp(tok, "e") == 0 || strcmp(tok, "Enter") == 0 ||
        strcmp(tok, "RET") == 0 || strcmp(tok, "Return") == 0 ||
        strcmp(tok, "C-m") == 0 || strcmp(tok, "o") == 0) {
      int line = host_output_line_current(h, e);
      int other = strcmp(tok, "o") == 0;

      (void)host_output_error_request_ex(h, e, "line", line, "key", other);
      return 1;
    }
    if (strcmp(tok, "Space") == 0 || strcmp(tok, " ") == 0 ||
        strcmp(tok, "Backspace") == 0) {
      page = h && h->vis_rows > 1 ? h->vis_rows - 1 : 1;
      host_scroll_by(h, strcmp(tok, "Backspace") == 0 ? -page : page);
      return 1;
    }
  }
  else if (strcmp(tok, "g") == 0) {
    if (e->output_running) {
      /* Bred Shell self-inserts while the process runs; the one-shot service
       * runner also keeps the output editable during streaming. */
      return 0;
    }
    if (e->output_restored ||
        !e->output_command || !e->output_command[0])
      return 0;
    if (host_output_rerun_request(h, e))
      return 1;
    return 1;
  }
  return 0;
}


int host_service_focused_key(Host *h, const char *tok) {
  const ServiceViewEntry *e = host_focused_entry(h);

  if (!e)
    return 0;
  if (host_entry_is_dir(e))
    return host_dir_key(h, e, tok);
  if (host_entry_is_code(e))
    return host_code_key(h, e, tok);
  if (host_entry_is_output(e))
    return host_output_key(h, e, tok);
  if (host_entry_is_processes(e))
    return host_processes_key(h, e, tok, "key");
  if (host_entry_is_markdown(e))
    return host_markdown_key(h, e, tok, "key");
  if (host_entry_is_compare(e))
    return host_compare_key(h, e, tok, "key");
  return 0;
}


/* Editable service keys handled by the Go editor core (logic-go core.go
 * handleKey/handlePromptKey/editops). Used only to distinguish typing and
 * bound editor commands from command-less keys so the host can show Trich's
 * shrug without changing service semantics. */
int host_service_editable_key_bound(const Host *h, const char *seq) {
  static const char *prompt_keys[] = {
    "Enter", "RET", "Return", "C-m", "C-g", "Escape", "Esc",
    "Backspace", "BS", "Delete", "C-d", "Left", "ArrowLeft", "C-b",
    "Right", "ArrowRight", "C-f", "Home", "C-a", "End", "C-e",
    "C-u", "C-w", "C-s", "C-r", "Space", "SPC", "!",
    "y", "n", "a", "c"
  };
  const ServiceView *v;
  size_t i;

  if (!seq || !seq[0])
    return 1;
  if (!seq[1]) {
    unsigned char c = (unsigned char)seq[0];

    if (c >= 32 && c < 127)
      return 1;
  }
  v = h && h->svc ? service_client_view(h->svc) : NULL;
  if (v && v->prompt_active) {
    if (v->prompt_kind && strcmp(v->prompt_kind, "search") == 0) {
      /* Todo 107: search_bar shares Electron Bred's mapSearch local keys
       * (printable chars already handled above, Enter/Backspace/C-g/Escape/
       * C-s/C-r/C-w/Space) and lets every normal editor binding exit search
       * and run. C-u/other unbound keys stay swallowed with no mutation. */
      static const char *search_local_keys[] = {
        "Enter", "RET", "Return", "C-m", "Backspace", "BS",
        "C-g", "Escape", "Esc", "Space", "SPC"
      };
      for (i = 0; i < sizeof(search_local_keys) /
                          sizeof(search_local_keys[0]); i++)
        if (strcmp(seq, search_local_keys[i]) == 0)
          return 1;
      return host_editable_binding_find(seq) != NULL;
    }
    for (i = 0; i < sizeof(prompt_keys) / sizeof(prompt_keys[0]); i++)
      if (strcmp(seq, prompt_keys[i]) == 0)
        return 1;
    return 0;
  }
  if (strcmp(seq, "Space") == 0 || strcmp(seq, "SPC") == 0 ||
      strcmp(seq, " ") == 0)
    return 1;
  return host_editable_binding_find(seq) != NULL;
}


/* Lexically normalize a path for parent navigation. Leading `/` is preserved
 * (absolute roots and outside-workspace absolute listings keep their canonical
 * prefix), leading `..` attempts are preserved for relative paths, and control
 * bytes/drive prefixes are rejected. */
static int host_parent_norm_rel(const char *raw, char *out, size_t cap) {
  const char *p;
  size_t n = 0;
  int absolute = 0;

  if (!raw || !raw[0] || cap == 0)
    return 0;
  if (isalpha((unsigned char)raw[0]) && raw[1] == ':')
    return 0;
  for (p = raw; *p; p++) {
    unsigned char c = (unsigned char)*p;

    if (c < 0x20 || c == 0x7f)
      return 0;
  }
  p = raw;
  if (*p == '/') {
    absolute = 1;
    if (cap < 2)
      return 0;
    out[n++] = '/';
    p++;
  }
  while (*p) {
    const char *seg = p;
    size_t len;

    while (*p && *p != '/')
      p++;
    len = (size_t)(p - seg);
    if (len == 0 || (len == 1 && seg[0] == '.')) {
      if (*p == '/')
        p++;
      continue;
    }
    if (len == 2 && seg[0] == '.' && seg[1] == '.') {
      if (absolute) {
        /* Clamp `..` at the filesystem root. */
      }
      else if (n == 0) {
        if (n + 2 >= cap)
          return 0;
        memcpy(out + n, "..", 2);
        n += 2;
      }
      else {
        size_t start = n;

        while (start > 0 && out[start - 1] != '/')
          start--;
        if (n - start == 2 && out[start] == '.' && out[start + 1] == '.') {
          if (n + 3 >= cap)
            return 0;
          out[n++] = '/';
          out[n++] = '.';
          out[n++] = '.';
        }
        else if (absolute && start <= 1)
          n = 1;
        else
          n = start > 0 ? start - 1 : 0;
      }
    }
    else {
      if (n > 0 && out[n - 1] != '/') {
        if (n + 1 >= cap)
          return 0;
        out[n++] = '/';
      }
      if (n + len >= cap)
        return 0;
      memcpy(out + n, seg, len);
      n += len;
    }
    if (*p == '/')
      p++;
  }
  if (n == 0) {
    if (cap < 2)
      return 0;
    out[0] = '.';
    out[1] = '\0';
    return 1;
  }
  out[n] = '\0';
  return 1;
}


static void host_parent_dirname(const char *path, char *out, size_t cap) {
  const char *slash;
  size_t plen;

  if (!path || !path[0]) {
    snprintf(out, cap, ".");
    return;
  }
  if (strcmp(path, "/") == 0) {
    snprintf(out, cap, "/");
    return;
  }
  plen = strlen(path);
  if (strcmp(path, "..") == 0 ||
      (plen >= 3 && strcmp(path + plen - 3, "/..") == 0)) {
    if (plen + 3 < cap) {
      snprintf(out, cap, "%s/..", path);
      return;
    }
    snprintf(out, cap, ".");
    return;
  }
  slash = strrchr(path, '/');
  if (!slash || slash == path) {
    if (!slash && path[0] == '/')
      snprintf(out, cap, "/");
    else if (slash == path && path[0] == '/')
      snprintf(out, cap, "/");
    else
      snprintf(out, cap, ".");
    return;
  }
  {
    size_t n = (size_t)(slash - path);

    if (n >= cap)
      n = cap - 1;
    memcpy(out, path, n);
    out[n] = '\0';
  }
}


int host_service_parent_action(Host *h) {
  char fields[2048];
  char esc_dir[1024];
  char esc_reveal[1024];
  const ServiceViewEntry *e;
  char dir[1024];
  char reveal[1024];
  char norm[1024];
  char listing[1024];
  char cur[1024];
  char fileabs[2048];

  if (!h->svc)
    return 0;
  dir[0] = '\0';
  reveal[0] = '\0';
  e = host_focused_entry(h);
  if (host_special_focused_builtin_kind(h) == HOST_SPECIAL_VIEW_DESCRIBE &&
      h->describe.target_view[0]) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *target =
        v ? service_view_find_entry(v, h->describe.target_view) : NULL;

    if (target)
      e = target;
  }
  if (host_entry_is_dir(e)) {
    snprintf(listing, sizeof(listing), "%s",
             e->listing_path && e->listing_path[0] ? e->listing_path : ".");
    if (listing[0] == '/') {
      if (host_parent_norm_rel(listing, norm, sizeof(norm))) {
        host_parent_dirname(norm, dir, sizeof(dir));
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
    else if (host_parent_norm_rel(listing, norm, sizeof(norm))) {
      if (strcmp(norm, ".") == 0) {
        snprintf(dir, sizeof(dir), ".");
        reveal[0] = '\0';
      }
      else {
        host_parent_dirname(norm, dir, sizeof(dir));
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
  }
  else if (host_entry_is_editable(e) && e->buffer_name &&
           e->buffer_name[0] && e->buffer_name[0] != '*') {
    if (e->buffer_name[0] == '/') {
      if (host_parent_norm_rel(e->buffer_name, norm, sizeof(norm)) &&
          strcmp(norm, ".") != 0) {
        host_parent_dirname(norm, dir, sizeof(dir));
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
    else if (host_entry_current_dir(h, e, cur, sizeof(cur)) &&
             cur[0] == '/') {
      const char *base = strrchr(e->buffer_name, '/');
      base = base ? base + 1 : e->buffer_name;
      if (snprintf(fileabs, sizeof(fileabs), "%s/%s", cur, base) > 0 &&
          host_parent_norm_rel(fileabs, norm, sizeof(norm))) {
        snprintf(dir, sizeof(dir), "%s", cur);
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
    else if (host_entry_current_dir(h, e, cur, sizeof(cur)) && cur[0] &&
             cur[0] != '/' && e->buffer_name[0] != '@' &&
             e->buffer_name[0] != '~' &&
             strncmp(e->buffer_name, "home:", 5) != 0 &&
             host_parent_norm_rel(e->buffer_name, norm, sizeof(norm))) {
      snprintf(dir, sizeof(dir), ".");
      snprintf(reveal, sizeof(reveal), "%s", norm);
    }
    else if (host_parent_norm_rel(e->buffer_name, norm, sizeof(norm)) &&
             strcmp(norm, ".") != 0) {
      host_parent_dirname(norm, dir, sizeof(dir));
      snprintf(reveal, sizeof(reveal), "%s", norm);
    }
  }
  else if (host_entry_is_markdown(e) && e->markdown.source_path &&
           e->markdown.source_path[0]) {
    if (e->markdown.source_path[0] == '/') {
      if (host_parent_norm_rel(e->markdown.source_path, norm, sizeof(norm)) &&
          strcmp(norm, ".") != 0) {
        host_parent_dirname(norm, dir, sizeof(dir));
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
    else if (host_entry_current_dir(h, e, cur, sizeof(cur)) &&
             cur[0] == '/') {
      const char *base = strrchr(e->markdown.source_path, '/');
      base = base ? base + 1 : e->markdown.source_path;
      if (snprintf(fileabs, sizeof(fileabs), "%s/%s", cur, base) > 0 &&
          host_parent_norm_rel(fileabs, norm, sizeof(norm))) {
        snprintf(dir, sizeof(dir), "%s", cur);
        snprintf(reveal, sizeof(reveal), "%s", norm);
      }
    }
    else if (host_entry_current_dir(h, e, cur, sizeof(cur)) && cur[0] &&
             cur[0] != '/' && e->markdown.source_path[0] != '@' &&
             e->markdown.source_path[0] != '~' &&
             strncmp(e->markdown.source_path, "home:", 5) != 0 &&
             host_parent_norm_rel(e->markdown.source_path, norm,
                                  sizeof(norm))) {
      snprintf(dir, sizeof(dir), ".");
      snprintf(reveal, sizeof(reveal), "%s", norm);
    }
    else if (host_parent_norm_rel(e->markdown.source_path, norm, sizeof(norm)) &&
             strcmp(norm, ".") != 0) {
      host_parent_dirname(norm, dir, sizeof(dir));
      snprintf(reveal, sizeof(reveal), "%s", norm);
    }
  }
  if (!dir[0])
    snprintf(dir, sizeof(dir), ".");
  if (reveal[0] && strcmp(reveal, dir) == 0)
    reveal[0] = '\0';
  if (json_escape_string(dir, esc_dir, sizeof(esc_dir)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
           esc_dir);
  if (reveal[0]) {
    if (json_escape_string(reveal, esc_reveal, sizeof(esc_reveal)) != 0)
      return 0;
    snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
             ",\"reveal\":\"%s\"", esc_reveal);
  }
  if (!host_send_window_request(h, "open-dir", fields))
    return 0;
  if (reveal[0] && service_client_last_ok(h->svc)) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    int matched = 0;

    if (ae && host_entry_is_dir(ae) && ae->listing_selection_path) {
      const char *sp = ae->listing_selection_path;
      size_t rl = strlen(reveal);
      size_t sl = strlen(sp);

      matched = strcmp(sp, reveal) == 0 ||
                (sl > rl && sp[sl - rl - 1] == '/' &&
                 strcmp(sp + sl - rl, reveal) == 0);
    }

    if (!matched) {
      /* Legacy service compatibility: old open-dir ignores reveal, so fall
       * back to a separate reveal only when selection did not land on it. */
      snprintf(fields, sizeof(fields),
               "\"action\":\"reveal\",\"path\":\"%s\"", esc_reveal);
      host_send_window_request(h, "dir", fields);
    }
  }
  return 1;
}


static int host_service_pane_next_action(Host *h) {
  const ServiceView *v;
  char fields[1024];
  int i;
  int found = -1;

  if (!h->svc)
    return 0;
  v = service_client_view(h->svc);
  if (v->n_panes > 1) {
    for (i = 0; i < v->n_panes; i++) {
      if (v->active_pane && v->panes[i].id &&
          strcmp(v->panes[i].id, v->active_pane) == 0) {
        found = i;
        break;
      }
    }
    if (found >= 0) {
      const char *nextid = v->panes[(found + 1) % v->n_panes].id;

      snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", nextid ? nextid : "");
      return host_send_window_request(h, "focus", fields);
    }
  }
  return 1;
}


int host_other_pane_prepare(Host *h, const char *source) {
  const ServiceView *v;
  int panes_before;
  int ok;

  if (!h || !h->svc)
    return 0;
  v = service_client_view(h->svc);
  panes_before = v ? v->n_panes : 0;
  if (panes_before <= 1)
    return 0;
  ok = host_service_pane_next_action(h);
  printf("info host_other_pane branch=%s panes=%d ok=%d source=%s\n",
         ok ? "next" : "focus_failed", panes_before, ok,
         source && source[0] ? source : "command");
  fflush(stdout);
  return ok ? 1 : -1;
}


static int host_app_dir_resolve(char *out, size_t cap) {
  char exe[4096];
  char cur[4096];
  char cand[4096];
  char rp[4096];
  ssize_t n;
  char *slash;
  int depth;

  if (!out || cap < 2)
    return 0;
  out[0] = '\0';
  n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
  if (n <= 0 || (size_t)n >= sizeof(exe))
    return 0;
  exe[n] = '\0';
  slash = strrchr(exe, '/');
  if (slash)
    *slash = '\0';
  else
    snprintf(exe, sizeof(exe), "%s", ".");
  if (!exe[0])
    snprintf(exe, sizeof(exe), "%s", "/");
  snprintf(cur, sizeof(cur), "%s", exe);
  for (depth = 0; depth < 16; depth++) {
    const char *base = strrchr(cur, '/');
    char *s;

    base = base ? base + 1 : cur;
    if (strcmp(base, "host-wayland") == 0) {
      struct stat st;

      snprintf(cand, sizeof(cand), "%s", cur);
      s = strrchr(cand, '/');
      if (s) {
        if (s == cand)
          snprintf(cand, sizeof(cand), "%s", "/");
        else
          *s = '\0';
        if (stat(cand, &st) == 0 && S_ISDIR(st.st_mode)) {
          if (realpath(cand, rp))
            snprintf(out, cap, "%s", rp);
          else
            snprintf(out, cap, "%s", cand);
          return 1;
        }
      }
    }
    {
      struct stat st;
      int k = snprintf(cand, sizeof(cand), "%s/package.json", cur);

      if (k > 0 && (size_t)k < sizeof(cand) &&
          stat(cand, &st) == 0 && S_ISREG(st.st_mode)) {
        if (realpath(cur, rp))
          snprintf(out, cap, "%s", rp);
        else
          snprintf(out, cap, "%s", cur);
        return 1;
      }
    }
    if (strcmp(cur, "/") == 0 || !cur[0])
      break;
    slash = strrchr(cur, '/');
    if (!slash)
      break;
    if (slash == cur)
      snprintf(cur, sizeof(cur), "%s", "/");
    else
      *slash = '\0';
  }
  return 0;
}


/* Todo 147: goto/open-dir targets under the 106 per-buffer current-dir
 * model. The service resolves relative open-dir/open-file path attempts
 * against the active buffer current dir, not the host --work root, so a host
 * caller that intends one specific directory must send an absolute normalized
 * path instead of "." or a host_file_root-relative suffix. */
static int host_goto_abs_target(const char *raw, char *out, size_t cap) {
  char norm[4096];

  if (!raw || !raw[0] || cap < 2 || raw[0] != '/')
    return 0;
  if (!host_parent_norm_rel(raw, norm, sizeof(norm)) || norm[0] != '/')
    return 0;
  snprintf(out, cap, "%s", norm);
  return 1;
}


static HostCmdResult host_goto_open_dir(Host *h, const char *command,
                                        const char *target_label,
                                        const char *target_abs,
                                        const char *key, const char *source) {
  char path[4096];
  char esc[8192];
  char fields[8600];
  char msg[384];
  const char *reason = NULL;
  const char *mode = host_command_mode_name(h);
  int ok;
  int response_ok;
  const char *ctx = h && h->svc ? "service"
                                : (h && h->core ? "core" : "host");

  if (!h || !h->svc || !target_abs || !target_abs[0]) {
    reason = "no_dir_context";
    goto fail;
  }
  if (!h->host_file_root[0] || strchr(target_abs, '\n') ||
      strchr(target_abs, '\r')) {
    reason = "no_workspace";
    goto fail;
  }
  if (!host_goto_abs_target(target_abs, path, sizeof(path)))
    snprintf(path, sizeof(path), "%s", target_abs);
  if (json_escape_string(path, esc, sizeof(esc)) != 0) {
    reason = "invalid_path";
    goto fail;
  }
  snprintf(fields, sizeof(fields),
           "\"path\":\"%s\",\"replace\":true",
           esc);
  ok = host_send_window_request(h, "open-dir", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  printf("info host_goto command=\"%s\" target=%s key=\"%s\" path=\"%s\" "
         "ok=%d response_ok=%d result=%s context=%s mode=%s source=%s\n",
         command, target_label, key ? key : "", esc, ok && response_ok,
         response_ok, ok && response_ok ? "ok" : "failed", ctx, mode,
         source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
  if (ok && response_ok)
    return HOST_CMD_OK;
  reason = ok ? (service_client_last_code(h->svc)[0]
                     ? service_client_last_code(h->svc) : "failed")
              : "send_failed";
  snprintf(msg, sizeof(msg), "%s: %s", command, reason);
  host_yell(h, source ? source : "key", msg);
  return HOST_CMD_FAILED;
fail:
  printf("info host_goto command=\"%s\" target=%s ok=0 result=noop "
         "reason=%s context=%s mode=%s source=%s\n",
         command, target_label, reason ? reason : "failed", ctx, mode,
         source ? source : "key");
  fflush(stdout);
  if (h) {
    const char *pretty = reason ? reason : "failed";

    if (strcmp(pretty, "no_workspace") == 0)
      pretty = "no workspace";
    else if (strcmp(pretty, "no_dir_context") == 0)
      pretty = "no service";
    snprintf(msg, sizeof(msg), "%s: %s", command, pretty);
    host_yell(h, source ? source : "key", msg);
    h->redraw_needed = 1;
  }
  return HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_goto_trich(Host *h, const char *arg) {
  char dir[4096];
  const char *src = host_action_source(h, "command");
  char msg[384];

  (void)arg;
  if (!host_app_dir_resolve(dir, sizeof(dir))) {
    printf("info host_goto command=\"goto trich\" target=trich ok=0 "
           "result=noop reason=app_dir_unavailable context=%s mode=%s "
           "source=%s\n",
           h && h->svc ? "service" : (h && h->core ? "core" : "host"),
           host_command_mode_name(h), src);
    fflush(stdout);
    snprintf(msg, sizeof(msg), "goto trich: app directory unavailable");
    host_yell(h, src, msg);
    return HOST_CMD_NOOP;
  }
  return host_goto_open_dir(h, "goto trich", "trich", dir, "A-g e", src);
}


static const char *host_goto_home_reason_text(const char *reason) {
  if (!reason || !reason[0])
    return "home unavailable";
  if (strcmp(reason, "home_unavailable") == 0)
    return "home unavailable";
  if (strcmp(reason, "dir_symlink") == 0)
    return "home is a symlink";
  if (strcmp(reason, "dir_missing") == 0)
    return "home not found";
  if (strcmp(reason, "dir_not_dir") == 0)
    return "home is not a directory";
  if (strcmp(reason, "dir_unreadable") == 0)
    return "home is unreadable";
  if (strcmp(reason, "invalid_path") == 0)
    return "invalid home path";
  return reason;
}


static HostCmdResult host_cmd_goto_home(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *mode = h ? host_command_mode_name(h) : "host";
  const char *ctx = h && h->svc ? "service"
                                : (h && h->core ? "core" : "host");
  char msg[384];
  int ok;
  int response_ok;
  const char *code;
  int files = 0;

  (void)arg;
  if (!h || !h->svc) {
    printf("info host_goto command=\"goto home\" target=home key=\"A-g h\" "
           "ok=0 result=noop reason=no_service context=%s mode=%s source=%s\n",
           ctx, mode, src);
    fflush(stdout);
    snprintf(msg, sizeof(msg), "goto home: service unavailable");
    host_yell(h, src, msg);
    return HOST_CMD_NOOP;
  }
  ok = host_send_window_request(h, "goto-home", "\"replace\":true");
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  if (ok && response_ok) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);

    if (host_entry_is_dir(ae))
      files = ae->listing_entries;
    printf("info host_goto command=\"goto home\" target=home key=\"A-g h\" "
           "path=\"~\" ok=1 response_ok=1 result=ok files=%d context=service "
           "mode=%s source=%s\n",
           files, mode, src);
    fflush(stdout);
    h->redraw_needed = 1;
    return HOST_CMD_OK;
  }
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  if (!code || !code[0])
    code = "failed";
  printf("info host_goto command=\"goto home\" target=home key=\"A-g h\" "
         "ok=0 result=noop reason=%s context=service mode=%s source=%s\n",
         code, mode, src);
  fflush(stdout);
  snprintf(msg, sizeof(msg), "goto home: %s",
           host_goto_home_reason_text(code));
  host_yell(h, src, msg);
  h->redraw_needed = 1;
  return HOST_CMD_NOOP;
}


/* ---------- todo 066 goto-definition candidate picker ---------- */
/* Picker selection lives in the existing host prompt cursor field (non-editable
 * list picker), candidate rows are borrowed from service-client's parsed
 * bounded candidate list; no host_internal.h struct change is required. */

static void host_goto_picker_escape(const char *src, char *dst, size_t cap) {
  log_escape_text(src ? src : "", dst, cap);
}

int host_goto_picker_selected(const Host *h);

static void host_goto_picker_preview_log(Host *h, const char *event,
                                         const char *source) {
  const ServiceCandidates *c;
  const ServiceCandidate *it;
  char path_esc[512];
  char root_esc[256];
  int sel;

  if (!h || !h->svc)
    return;
  c = service_client_last_candidates(h->svc);
  if (!c || !c->present || c->n_candidates <= 0)
    return;
  sel = host_goto_picker_selected(h);
  if (sel < 0 || sel >= c->n_candidates)
    return;
  it = &c->items[sel];
  log_escape_text(it->path ? it->path : "", path_esc, sizeof(path_esc));
  log_escape_text(it->root_path ? it->root_path : "", root_esc,
                  sizeof(root_esc));
  printf("info host_picker_preview event=%s source=%s selection=%d count=%d "
         "id=%s kind=%s role=%s provider=%s root_id=%s root_path=\"%s\" "
         "line=%d col=%d path=\"%s\"\n",
         event ? event : "", source ? source : "", sel, c->n_candidates,
         it->id ? it->id : "", it->kind ? it->kind : "",
         it->role ? it->role : "", it->provider ? it->provider : "",
         it->root_id ? it->root_id : "", root_esc, it->line, it->col,
         path_esc);
  fflush(stdout);
}

int host_goto_picker_count(const Host *h) {
  const ServiceCandidates *c;

  if (!h || !h->svc)
    return 0;
  c = service_client_last_candidates(h->svc);
  if (!c || !c->present || c->n_candidates <= 0)
    return 0;
  return c->n_candidates;
}

int host_goto_picker_selected(const Host *h) {
  int count = host_goto_picker_count(h);
  int sel;

  if (count <= 0)
    return 0;
  sel = h ? (int)h->host_prompt_cursor : 0;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  return sel;
}

int host_goto_picker_open(Host *h, const char *source) {
  int count;

  if (!h || !h->svc)
    return 0;
  count = host_goto_picker_count(h);
  if (count <= 0)
    return 0;
  host_prompt_open(h, "goto-picker", "", "", "", "");
  h->host_prompt_cursor = 0;
  printf("info host_picker action=open source=%s count=%d selection=0\n",
         source ? source : "command", count);
  fflush(stdout);
  host_goto_picker_preview_log(h, "open", source ? source : "command");
  h->redraw_needed = 1;
  return 1;
}

int host_goto_picker_move(Host *h, int delta, int page, const char *source) {
  int count;
  int sel;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-picker") != 0)
    return 0;
  count = host_goto_picker_count(h);
  if (count <= 0) {
    printf("info host_picker action=move source=%s selection=0 count=0\n",
           source ? source : "key");
    fflush(stdout);
    return 0;
  }
  sel = host_goto_picker_selected(h);
  if (page == 1)
    sel = 0;
  else if (page == -1)
    sel = count - 1;
  else if (page == 2)
    sel += 12;
  else if (page == -2)
    sel -= 12;
  else
    sel += delta;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->host_prompt_cursor = (size_t)sel;
  printf("info host_picker action=move source=%s selection=%d count=%d\n",
         source ? source : "key", sel, count);
  fflush(stdout);
  host_prompt_log(h, "edit");
  host_goto_picker_preview_log(h, "move", source ? source : "key");
  h->redraw_needed = 1;
  return 1;
}

int host_goto_picker_select(Host *h, int one_based_index, const char *candidate_id,
                            const char *source) {
  const ServiceCandidates *c;
  int count;
  int sel = -1;
  int i;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-picker") != 0)
    return 0;
  c = service_client_last_candidates(h->svc);
  if (!c || !c->present)
    return 0;
  count = host_goto_picker_count(h);
  if (count <= 0)
    return 0;
  if (candidate_id && candidate_id[0]) {
    for (i = 0; i < count; i++) {
      if (c->items[i].id && strcmp(c->items[i].id, candidate_id) == 0) {
        sel = i;
        break;
      }
    }
  }
  else if (one_based_index >= 1) {
    sel = one_based_index - 1;
  }
  if (sel < 0 || sel >= count)
    return 0;
  h->host_prompt_cursor = (size_t)sel;
  printf("info host_picker action=select source=%s selection=%d count=%d\n",
         source ? source : "script", sel, count);
  fflush(stdout);
  host_prompt_log(h, "edit");
  host_goto_picker_preview_log(h, "select", source ? source : "script");
  h->redraw_needed = 1;
  return 1;
}

int host_goto_picker_cancel(Host *h, const char *source) {
  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-picker") != 0)
    return 0;
  printf("info host_picker action=cancel source=%s selection=%d count=%d "
         "no_mutation=1\n",
         source ? source : "key", host_goto_picker_selected(h),
         host_goto_picker_count(h));
  fflush(stdout);
  host_prompt_clear(h, "cancel");
  h->redraw_needed = 1;
  return 1;
}

int host_goto_picker_activate_mode(Host *h, const char *source, int split) {
  const ServiceCandidates *c;
  char idbuf[80] = "";
  char namebuf[260] = "";
  char pathbuf[4100] = "";
  char pth_esc[8300];
  char name_esc[520];
  char fields[9000];
  int line = 0;
  int col = 0;
  int sel;
  int count;
  int ok = 0;
  int response_ok = 0;
  const char *code = "";

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-picker") != 0 || !h->svc)
    return 0;
  c = service_client_last_candidates(h->svc);
  if (!c || !c->present)
    return 0;
  count = host_goto_picker_count(h);
  if (count <= 0)
    return 0;
  sel = host_goto_picker_selected(h);
  if (sel < 0 || sel >= c->n_candidates)
    return 0;
  snprintf(idbuf, sizeof(idbuf), "%s", c->items[sel].id ? c->items[sel].id : "");
  snprintf(namebuf, sizeof(namebuf), "%s",
           c->items[sel].name ? c->items[sel].name : "");
  snprintf(pathbuf, sizeof(pathbuf), "%s",
           c->items[sel].path ? c->items[sel].path : "");
  line = c->items[sel].line;
  col = c->items[sel].col;
  host_goto_picker_escape(namebuf, name_esc, sizeof(name_esc));
  host_goto_picker_escape(pathbuf, pth_esc, sizeof(pth_esc));
  if (!pathbuf[0]) {
    printf("info host_picker action=activate source=%s selection=%d count=%d "
           "id=%s word=\"%s\" path=\"\" line=0 col=0 ok=0 response_ok=0 "
           "code=invalid_candidate no_mutation=1\n",
           source ? source : "key", sel, count, idbuf, name_esc);
    fflush(stdout);
    return 0;
  }
  if (json_escape_string(pathbuf, pth_esc, sizeof(pth_esc)) != 0)
    return 0;
  if (split)
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,"
             "\"open_in\":\"split\",\"orientation\":\"vertical\","
             "\"replace\":true,\"base\":\"workspace\"",
             pth_esc, line > 0 ? line : 1, col > 0 ? col : 1);
  else
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":%d,\"replace\":true,"
             "\"base\":\"workspace\"",
             pth_esc, line > 0 ? line : 1, col > 0 ? col : 1);
  host_prompt_clear(h, "submit");
  ok = host_send_window_request(h, "open-file", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  if (!(ok && response_ok)) {
    code = ok ? service_client_last_code(h->svc) : "send_failed";
    if (!code || !code[0])
      code = "failed";
  }
  printf("info host_picker action=activate source=%s selection=%d count=%d "
         "id=%s word=\"%s\" path=\"%s\" line=%d col=%d ok=%d "
         "response_ok=%d code=%s split=%d\n",
         source ? source : "key", sel, count, idbuf, name_esc, pth_esc,
         line, col, ok && response_ok ? 1 : 0, response_ok, code,
         split ? 1 : 0);
  printf("info host_goto command=\"goto definition\" target=definition "
         "key=\"A-g d\" ok=%d result=%s word=\"%s\" path=\"%s\" line=%d "
         "col=%d source=picker\n",
         ok && response_ok ? 1 : 0, ok && response_ok ? "ok" : "noop",
         name_esc, pth_esc, line, col);
  printf("info host_goto_definition command=\"goto definition\" "
         "target=definition key=\"A-g d\" word=\"%s\" path=\"%s\" line=%d "
         "col=%d ok=%d response_ok=%d result=%s source=picker\n",
         name_esc, pth_esc, line, col, ok && response_ok ? 1 : 0, response_ok,
         ok && response_ok ? "ok" : "noop");
  fflush(stdout);
  if (ok && response_ok)
    host_reveal_cursor(h);
  h->redraw_needed = 1;
  return ok && response_ok ? 1 : 0;
}

int host_goto_picker_activate(Host *h, const char *source) {
  return host_goto_picker_activate_mode(h, source, 0);
}

static const char *host_goto_definition_reason_text(const char *code) {
  if (!code || !code[0])
    return "failed";
  if (strcmp(code, "no_tags") == 0)
    return "no tags";
  if (strcmp(code, "tag_not_found") == 0)
    return "tag target not found";
  if (strcmp(code, "tag_unreadable") == 0)
    return "tag target unreadable";
  if (strcmp(code, "tag_path_escapes") == 0)
    return "invalid tag path";
  if (strcmp(code, "not_editable") == 0 || strcmp(code, "read_only_view") == 0)
    return "not editable";
  return code;
}


static HostCmdResult host_cmd_goto_definition(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *mode = h ? host_command_mode_name(h) : "host";
  const char *ctx = h && h->svc ? "service"
                                : (h && h->core ? "core" : "host");
  char word[256] = "";
  char pathbuf[512] = "";
  char msg[384];
  int line = 0;
  int col = 0;
  int ok = 0;
  int response_ok = 0;
  const char *code = "";

  (void)arg;
  if (!h || !h->svc) {
    printf("info host_goto command=\"goto definition\" target=definition "
           "key=\"A-g d\" ok=0 result=noop reason=no_service context=%s "
           "mode=%s source=%s\n",
           ctx, mode, src);
    printf("info host_goto_definition command=\"goto definition\" "
           "target=definition key=\"A-g d\" word=\"\" path=\"\" line=0 col=0 "
           "ok=0 response_ok=0 result=noop reason=no_service context=%s "
           "mode=%s source=%s\n",
           ctx, mode, src);
    fflush(stdout);
    snprintf(msg, sizeof(msg), "goto definition: service unavailable");
    host_yell(h, src, msg);
    return HOST_CMD_NOOP;
  }
  if (host_special_on_active_pane(h) ||
      host_entry_is_editable(host_focused_entry(h)) == 0) {
    printf("info host_goto command=\"goto definition\" target=definition "
           "key=\"A-g d\" ok=0 result=noop reason=not_editable context=service "
           "mode=%s source=%s\n",
           mode, src);
    printf("info host_goto_definition command=\"goto definition\" "
           "target=definition key=\"A-g d\" word=\"\" path=\"\" line=0 col=0 "
           "ok=0 response_ok=0 result=noop reason=not_editable context=service "
           "mode=%s source=%s\n",
           mode, src);
    fflush(stdout);
    snprintf(msg, sizeof(msg), "goto definition: not editable");
    host_yell(h, src, msg);
    return HOST_CMD_NOOP;
  }
  ok = host_send_window_request(h, "goto-definition", "");
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  {
    const ServiceGotoResponse *gr = service_client_last_goto(h->svc);

    if (gr && gr->present) {
      if (gr->word)
        snprintf(word, sizeof(word), "%s", gr->word);
      if (gr->path)
        snprintf(pathbuf, sizeof(pathbuf), "%s", gr->path);
      line = gr->line;
      col = gr->col;
    }
  }
  {
    const ServiceCandidates *sc = service_client_last_candidates(h->svc);

    if (ok && response_ok && sc && sc->present) {
      const char *st = sc->status;

      if (st && strcmp(st, "ambiguous") == 0 && sc->n_candidates > 1) {
        char eword[512], epath[1024];
        const char *w = sc->word && sc->word[0] ? sc->word : word;

        log_escape_text(w, eword, sizeof(eword));
        epath[0] = '\0';
        printf("info host_goto command=\"goto definition\" "
               "target=definition key=\"A-g d\" ok=1 result=ambiguous "
               "word=\"%s\" path=\"\" line=0 col=0 context=service "
               "mode=%s source=%s\n",
               eword, mode, src);
        printf("info host_goto_definition command=\"goto definition\" "
               "target=definition key=\"A-g d\" word=\"%s\" path=\"\" "
               "line=0 col=0 ok=1 response_ok=1 result=ambiguous "
               "context=service mode=%s source=%s\n",
               eword, mode, src);
        fflush(stdout);
        host_goto_picker_open(h, src);
        h->redraw_needed = 1;
        return HOST_CMD_OK;
      }
      if (st && (strcmp(st, "timed_out") == 0 ||
                 strcmp(st, "cancelled") == 0 || strcmp(st, "stale") == 0)) {
        const char *reason = st;
        char eword[512];

        log_escape_text(sc->word ? sc->word : word, eword, sizeof(eword));
        printf("info host_goto command=\"goto definition\" "
               "target=definition key=\"A-g d\" ok=0 result=noop "
               "reason=%s word=\"%s\" path=\"\" line=0 col=0 "
               "context=service mode=%s source=%s\n",
               reason, eword, mode, src);
        printf("info host_goto_definition command=\"goto definition\" "
               "target=definition key=\"A-g d\" word=\"%s\" path=\"\" "
               "line=0 col=0 ok=0 response_ok=1 result=noop reason=%s "
               "context=service mode=%s source=%s\n",
               eword, reason, mode, src);
        fflush(stdout);
        snprintf(msg, sizeof(msg), "goto definition: %s",
                 strcmp(st, "timed_out") == 0 ? "timed out" :
                 strcmp(st, "cancelled") == 0 ? "cancelled" : "stale");
        host_yell(h, src, msg);
        h->redraw_needed = 1;
        return HOST_CMD_NOOP;
      }
    }
  }
  if (ok && response_ok) {
    char eword[512], epath[1024];

    log_escape_text(word, eword, sizeof(eword));
    log_escape_text(pathbuf, epath, sizeof(epath));
    printf("info host_goto command=\"goto definition\" target=definition "
           "key=\"A-g d\" ok=1 result=ok word=\"%s\" path=\"%s\" line=%d "
           "col=%d context=service mode=%s source=%s\n",
           eword, epath, line, col, mode, src);
    printf("info host_goto_definition command=\"goto definition\" "
           "target=definition key=\"A-g d\" word=\"%s\" path=\"%s\" line=%d "
           "col=%d ok=1 response_ok=1 result=ok context=service mode=%s "
           "source=%s\n",
           eword, epath, line, col, mode, src);
    fflush(stdout);
    host_reveal_cursor(h);
    h->redraw_needed = 1;
    return HOST_CMD_OK;
  }
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  if (!code || !code[0])
    code = "failed";
  {
    char eword[512], epath[1024];

    log_escape_text(word, eword, sizeof(eword));
    log_escape_text(pathbuf, epath, sizeof(epath));
    printf("info host_goto command=\"goto definition\" target=definition "
           "key=\"A-g d\" ok=0 result=noop reason=%s word=\"%s\" path=\"%s\" "
           "line=%d col=%d context=service mode=%s source=%s\n",
           code, eword, epath, line, col, mode, src);
    printf("info host_goto_definition command=\"goto definition\" "
           "target=definition key=\"A-g d\" word=\"%s\" path=\"%s\" line=%d "
           "col=%d ok=0 response_ok=%d result=noop reason=%s context=service "
           "mode=%s source=%s\n",
           eword, epath, line, col, response_ok, code, mode, src);
  }
  fflush(stdout);
  if (strcmp(code, "missing_tag") == 0)
    snprintf(msg, sizeof(msg), "Missing: %s", word[0] ? word : "");
  else if (strcmp(code, "no_word") == 0)
    snprintf(msg, sizeof(msg), "Missing definition at point");
  else if (strcmp(code, "no_tags") == 0)
    snprintf(msg, sizeof(msg), "goto definition: no tags");
  else if (strcmp(code, "not_editable") == 0)
    snprintf(msg, sizeof(msg), "goto definition: not editable");
  else
    snprintf(msg, sizeof(msg), "goto definition: %s",
             host_goto_definition_reason_text(code));
  host_yell(h, src, msg);
  h->redraw_needed = 1;
  return HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_goto_line(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int editable = 0;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if ((host_special_on_active_pane(h) &&
       (host_options_active(h) || host_buffers_active(h) ||
        host_describe_active(h) || host_about_active(h) ||
        host_describe_command_active(h) ||
        host_describe_bindings_active(h) || host_man_active(h)))) {
    printf("info host_goto command=\"goto line\" target=line key=\"A-g l\" "
           "ok=0 result=noop reason=overlay_busy context=%s mode=%s "
           "source=%s\n",
           h->svc ? "service" : "core", host_command_mode_name(h), src);
    fflush(stdout);
    host_yell(h, src, "goto line: close the active overlay first");
    return HOST_CMD_NOOP;
  }
  if (h->svc)
    editable = host_entry_is_editable(host_focused_entry(h));
  else if (h->core)
    editable = slice_current_index(h->core) >= 0;
  if (!editable) {
    printf("info host_goto command=\"goto line\" target=line key=\"A-g l\" "
           "ok=0 result=noop reason=not_editable context=%s mode=%s "
           "source=%s\n",
           h->svc ? "service" : "core", host_command_mode_name(h), src);
    fflush(stdout);
    host_yell(h, src, "goto line: not editable");
    return HOST_CMD_NOOP;
  }
  host_prompt_open(h, "goto-line", "", "", "", "");
  printf("info host_goto command=\"goto line\" target=line key=\"A-g l\" "
         "action=prompt ok=1 context=%s mode=%s source=%s\n",
         h->svc ? "service" : "core", host_command_mode_name(h), src);
  fflush(stdout);
  return HOST_CMD_OK;
}


int host_goto_line_submit(Host *h, const char *source) {
  char text[128];
  char *p;
  size_t n;
  char *q;
  long line = 0;
  long col = 1;
  int neg = 0;
  int ok = 0;
  int response_ok = 1;
  size_t offset = 0;
  char offbuf[32];

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "goto-line") != 0)
    return 0;
  snprintf(text, sizeof(text), "%.127s", h->host_prompt_text);
  p = text;
  while (*p == ' ' || *p == '\t')
    p++;
  n = strlen(p);
  while (n > 0 && (p[n - 1] == ' ' || p[n - 1] == '\t' ||
                   p[n - 1] == '\r' || p[n - 1] == '\n'))
    p[--n] = '\0';
  if (!*p) {
    host_prompt_error_log(h, "empty_line");
    return 1;
  }
  q = p;
  if (*q == '-') {
    neg = 1;
    q++;
  }
  else if (*q == '+')
    q++;
  if (*q < '0' || *q > '9') {
    host_prompt_error_log(h, "invalid_line");
    return 1;
  }
  while (*q >= '0' && *q <= '9') {
    if (line < 1000000000L)
      line = line * 10 + (*q - '0');
    if (line > 1000000000L)
      line = 1000000000L;
    q++;
  }
  if (neg)
    line = -line;
  if (*q == ':' || *q == ',') {
    q++;
    if (*q < '0' || *q > '9') {
      host_prompt_error_log(h, "invalid_line");
      return 1;
    }
    col = 0;
    while (*q >= '0' && *q <= '9') {
      if (col < 1000000L)
        col = col * 10 + (*q - '0');
      if (col > 1000000L)
        col = 1000000L;
      q++;
    }
  }
  if (*q != '\0') {
    host_prompt_error_log(h, "invalid_line");
    return 1;
  }
  if (line < 1)
    line = 1;
  if (col < 1)
    col = 1;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = NULL;
    const char *body = NULL;
    int cur_line = 0;
    int cur_col = 0;
    int poff = -1;
    int has_poff = 0;
    int rows = 1;
    int lines = 1;
    int offset_int = -1;

    if (!host_service_edit_point_state(h, v, &ae, &cur_line, &cur_col, &poff,
                                       &has_poff, &rows, &lines, &body)) {
      host_prompt_clear(h, "cancel");
      printf("info host_goto_line action=jump line=%ld col=%ld offset=0 ok=0 "
             "response_ok=0 context=service source=%s reason=not_editable\n",
             line, col, source ? source : "prompt");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    if (lines < 1)
      lines = 1;
    if (line > lines)
      line = lines;
    if (line < 1)
      line = 1;
    if (col < 1)
      col = 1;
    if (body) {
      size_t len = strlen(body);
      size_t start = 0;
      size_t end = 0;
      long long off;

      line_bounds(body, len, (int)line - 1, &start, &end);
      off = (long long)start +
            (long long)offset_for_line_text(body + start, end - start,
                                            (int)(col - 1));
      if (off >= 0 && off <= 0x7fffffffLL)
        offset_int = (int)off;
    }
    if (offset_int < 0 && ae) {
      const char *lt = host_entry_line_for_render(h, ae, (int)line - 1);
      int lstart = 0;

      if (lt && ae->has_point_offset &&
          host_window_line_start_offset(h, ae, (int)line - 1, &lstart)) {
        long long off = (long long)lstart +
                        (long long)offset_for_line_text(
                            lt, strlen(lt), (int)(col - 1));

        if (off >= 0 && off <= 0x7fffffffLL)
          offset_int = (int)off;
      }
      if (offset_int < 0 && ae->id && ae->id[0] &&
          service_client_has_offered(h->svc, "view-point")) {
        char err[128];
        int off = -1;

        if (service_client_view_point(h->svc, ae->id, (int)line - 1,
                                      (int)(col - 1), &off, err,
                                      sizeof(err)) == 0 &&
            off >= 0)
          offset_int = off;
      }
    }
    if (offset_int < 0) {
      host_prompt_error_log(h, "no_buffer_text");
      printf("info host_goto_line action=jump line=%ld col=%ld offset=0 ok=0 "
             "response_ok=0 context=service source=%s reason=no_buffer_text\n",
             line, col, source ? source : "prompt");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    offset = (size_t)offset_int;
    snprintf(offbuf, sizeof(offbuf), "%d", offset_int);
    host_prompt_clear(h, "submit");
    {
      int saved_suppress = h->suppress_cursor_reveal;

      /* Trich goto-line reveals with reveal=2 (center), not bottom-edge
       * reveal. Defer centering until an async set-point completes; suppress
       * the ordinary nearest-edge cursor reveal in the meantime. */
      h->suppress_cursor_reveal = 1;
      h->goto_line_center_pending = 1;
      ok = host_apply_command(h, "set-point", offbuf);
      response_ok = ok ? service_client_last_ok(h->svc) : 0;
      if (host_input_has_work(h) || host_input_inflight(h))
        response_ok = ok;
      else {
        h->goto_line_center_pending = 0;
        h->suppress_cursor_reveal = saved_suppress;
        if (ok && response_ok)
          (void)host_recenter_action(h, "goto-line", "A-g l");
      }
    }
    printf("info host_goto_line action=jump line=%ld col=%ld offset=%zu "
           "ok=%d response_ok=%d context=service source=%s\n",
           line, col, offset, ok, response_ok,
           source ? source : "prompt");
    fflush(stdout);
    h->redraw_needed = 1;
    return ok ? 1 : 0;
  }
  if (!h->core) {
    host_prompt_clear(h, "cancel");
    return 0;
  }
  {
    const char *body;
    size_t len;
    int lines;
    size_t start = 0;
    size_t end = 0;
    long long off;

    if (slice_current_index(h->core) < 0) {
      host_prompt_clear(h, "cancel");
      printf("info host_goto_line action=jump line=%ld col=%ld offset=0 ok=0 "
             "response_ok=0 context=core source=%s reason=not_editable\n",
             line, col, source ? source : "prompt");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    body = slice_current_text(h->core);
    if (!body) {
      host_prompt_error_log(h, "no_buffer_text");
      printf("info host_goto_line action=jump line=%ld col=%ld offset=0 ok=0 "
             "response_ok=0 context=core source=%s reason=no_buffer_text\n",
             line, col, source ? source : "prompt");
      fflush(stdout);
      h->redraw_needed = 1;
      return 1;
    }
    len = strlen(body);
    lines = count_lines(body, len);
    if (lines < 1)
      lines = 1;
    if (line > lines)
      line = lines;
    if (line < 1)
      line = 1;
    if (col < 1)
      col = 1;
    line_bounds(body, len, (int)line - 1, &start, &end);
    off = (long long)start +
          (long long)offset_for_line_text(body + start, end - start,
                                          (int)(col - 1));
    if (off < 0 || off > 0x7fffffffLL) {
      host_prompt_error_log(h, "invalid_line");
      return 1;
    }
    offset = (size_t)off;
    snprintf(offbuf, sizeof(offbuf), "%zu", offset);
    host_prompt_clear(h, "submit");
    ok = host_apply_command(h, "set-point", offbuf);
    response_ok = ok;
    if (ok)
      (void)host_recenter_action(h, "goto-line", "A-g l");
    printf("info host_goto_line action=jump line=%ld col=%ld offset=%zu "
           "ok=%d response_ok=%d context=core source=%s\n",
           line, col, offset, ok, response_ok,
           source ? source : "prompt");
    fflush(stdout);
    h->redraw_needed = 1;
    return ok ? 1 : 0;
  }
  return 0;
}


static HostCmdResult host_pane_next_or_split_action(Host *h,
                                                    const char *source) {
  const ServiceView *v;
  int panes_before = 0;
  int panes_after = 0;
  int ok;
  int response_ok;
  const char *branch;
  const char *mode = host_command_mode_name(h);

  if (!h)
    return HOST_CMD_CONTEXT;
  if (!h->svc) {
    if (!h->core)
      return HOST_CMD_CONTEXT;
    printf("info host_pane_next_or_split command=\"pane next or split\" "
           "branch=noop reason=core_no_panes panes=0 ok=0 response_ok=1 "
           "context=core mode=%s source=%s\n",
           mode, source ? source : "command");
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  v = service_client_view(h->svc);
  panes_before = v ? v->n_panes : 0;
  if (panes_before > 1) {
    branch = "next";
    ok = host_service_pane_next_action(h);
  }
  else {
    branch = "split";
    ok = host_send_window_request(
        h, "pane", "\"action\":\"split\",\"orientation\":\"horizontal\"");
  }
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  v = service_client_view(h->svc);
  panes_after = v ? v->n_panes : 0;
  printf("info host_pane_next_or_split command=\"pane next or split\" "
         "branch=%s panes_before=%d panes=%d ok=%d response_ok=%d "
         "result=%s context=service mode=%s source=%s\n",
         branch, panes_before, panes_after, ok && response_ok, response_ok,
         ok && response_ok ? "ok" : "failed", mode,
         source ? source : "command");
  fflush(stdout);
  h->redraw_needed = 1;
  return ok && response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_easy_split_action(Host *h, const char *source) {
  const ServiceView *v;
  int panes_before = 0;
  int panes_after = 0;
  int ok;
  int response_ok;
  const char *branch;
  const char *src = source ? source : "command";
  const char *mode = host_command_mode_name(h);

  if (!h)
    return HOST_CMD_CONTEXT;
  if (!h->svc) {
    if (!h->core)
      return HOST_CMD_CONTEXT;
    printf("info host_easy_split command=\"easy split\" branch=noop "
           "reason=core_no_panes panes=0 ok=0 response_ok=1 context=core "
           "mode=%s source=%s\n", mode, src);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  v = service_client_view(h->svc);
  panes_before = v ? v->n_panes : 0;
  if (panes_before < 2) {
    branch = "split";
    ok = host_send_window_request(
        h, "pane", "\"action\":\"split\",\"orientation\":\"horizontal\"");
  }
  else {
    branch = "max";
    (void)host_assist_close_for_pane_max(h, src);
    ok = host_send_window_request(h, "pane", "\"action\":\"max\"");
  }
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  v = service_client_view(h->svc);
  panes_after = v ? v->n_panes : 0;
  printf("info host_easy_split command=\"easy split\" branch=%s "
         "panes_before=%d panes=%d ok=%d response_ok=%d result=%s "
         "context=service mode=%s source=%s\n", branch, panes_before,
         panes_after, ok && response_ok, response_ok,
         ok && response_ok ? "ok" : "failed", mode, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return ok && response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_easy_split(Host *h, const char *arg) {
  (void)arg;
  return host_easy_split_action(h, host_action_source(h, "command"));
}


static HostCmdResult host_cmd_pane_next_or_split(Host *h, const char *arg) {
  (void)arg;
  return host_pane_next_or_split_action(h, host_action_source(h, "command"));
}


void host_code_initial_prompt(Host *h) {
  if (!h || !h->svc)
    return;
  if (h->opt.script_path && h->opt.script_path[0])
    return;
  (void)host_service_code_prompt_action(h, 0);
}

static int host_service_code_prompt_action(Host *h, int steer) {
  char session[160];
  char view[96];
  const ServiceViewEntry *e;

  if (!h->svc)
    return 0;
  e = host_find_code_entry(h, NULL, session, sizeof(session), view,
                           sizeof(view));
  if (!e)
    return 0;
  host_prompt_open(h, steer ? "code-steer" : "code-prompt", session, view,
                   session, "");
  return 1;
}


static int host_service_code_interrupt_action(Host *h) {
  char fields[1024];
  char esc[512];
  char session[160];
  char view[96];
  const ServiceViewEntry *e;

  if (!h->svc)
    return 0;
  e = host_find_code_entry(h, NULL, session, sizeof(session), view,
                           sizeof(view));
  if (!e)
    return 0;
  if (json_escape_string(session, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"session\":\"%s\"", esc);
  return host_send_window_request(h, "code-interrupt", fields);
}


/* ---------- Code agent/model catalogs, selection and picker state ---------- */

static const ServiceViewEntry *host_code_focused_session_entry(Host *h) {
  const ServiceViewEntry *e = host_focused_entry(h);

  if (!host_entry_is_code(e) || !e->session_id || !e->session_id[0])
    return NULL;
  return e;
}

static int host_code_entry_subagent_lane(const ServiceViewEntry *e) {
  return e && e->lane && strcmp(e->lane, "subagent") == 0;
}

static void host_code_catalog_copy_agents(Host *h, const ServiceCodeConfig *cc) {
  int i;

  if (!h)
    return;
  h->code_agent_count = 0;
  if (!cc || cc->n_agents <= 0)
    return;
  for (i = 0; i < cc->n_agents && i < HOST_CODE_AGENT_CAP; i++) {
    const ServiceCodeAgent *a = &cc->agents[i];
    HostCodeAgentItem *dst = &h->code_agents[h->code_agent_count];

    if (!a->id || !a->id[0] || a->hidden)
      continue;
    snprintf(dst->id, sizeof(dst->id), "%s", a->id);
    snprintf(dst->name, sizeof(dst->name), "%s",
             a->name && a->name[0] ? a->name : a->id);
    snprintf(dst->mode, sizeof(dst->mode), "%s", a->mode ? a->mode : "");
    h->code_agent_count++;
  }
}

static void host_code_catalog_copy_providers(Host *h,
                                             const ServiceCodeConfig *cc) {
  int i;

  if (!h)
    return;
  h->code_provider_count = 0;
  if (!cc || cc->n_providers <= 0)
    return;
  for (i = 0; i < cc->n_providers && i < HOST_CODE_PROVIDER_CAP; i++) {
    const ServiceCodeProvider *p = &cc->providers[i];
    HostCodeProviderItem *dst = &h->code_providers[h->code_provider_count];

    if (!p->id || !p->id[0])
      continue;
    snprintf(dst->id, sizeof(dst->id), "%s", p->id);
    snprintf(dst->name, sizeof(dst->name), "%s",
             p->name && p->name[0] ? p->name : p->id);
    h->code_provider_count++;
  }
}

static void host_code_catalog_copy_models(Host *h, const ServiceCodeConfig *cc) {
  int i;
  int j;

  if (!h)
    return;
  h->code_model_count = 0;
  if (!cc || cc->n_models <= 0)
    return;
  for (i = 0; i < cc->n_models && i < HOST_CODE_MODEL_CAP; i++) {
    const ServiceCodeModel *m = &cc->models[i];
    HostCodeModelItem *dst = &h->code_models[h->code_model_count];

    if (!m->id || !m->id[0] || !m->provider_id || !m->provider_id[0])
      continue;
    snprintf(dst->id, sizeof(dst->id), "%s", m->id);
    snprintf(dst->provider, sizeof(dst->provider), "%s", m->provider_id);
    snprintf(dst->name, sizeof(dst->name), "%s",
             m->name && m->name[0] ? m->name : m->id);
    dst->n_variants = 0;
    for (j = 0; j < m->n_variants && j < HOST_CODE_VARIANT_CAP; j++) {
      if (!m->variants[j] || !m->variants[j][0])
        continue;
      snprintf(dst->variants[dst->n_variants],
               sizeof(dst->variants[dst->n_variants]), "%s",
               m->variants[j]);
      dst->n_variants++;
    }
    h->code_model_count++;
  }
}

static int host_code_agent_index(const Host *h, const char *agent) {
  int i;

  if (!h || !agent || !agent[0])
    return -1;
  for (i = 0; i < h->code_agent_count; i++) {
    if (strcmp(h->code_agents[i].id, agent) == 0)
      return i;
  }
  return -1;
}

static int host_code_provider_index(const Host *h, const char *provider) {
  int i;

  if (!h || !provider || !provider[0])
    return -1;
  for (i = 0; i < h->code_provider_count; i++) {
    if (strcmp(h->code_providers[i].id, provider) == 0)
      return i;
  }
  return -1;
}

static int host_code_model_filtered_index(const Host *h, const char *provider,
                                          int filter_index) {
  int i;
  int seen = 0;

  if (!h || filter_index < 0)
    return -1;
  for (i = 0; i < h->code_model_count; i++) {
    if (provider && provider[0] &&
        strcmp(h->code_models[i].provider, provider) != 0)
      continue;
    if (seen == filter_index)
      return i;
    seen++;
  }
  return -1;
}

static int host_code_model_filter_count(const Host *h, const char *provider) {
  int i;
  int count = 0;

  if (!h)
    return 0;
  for (i = 0; i < h->code_model_count; i++) {
    if (provider && provider[0] &&
        strcmp(h->code_models[i].provider, provider) != 0)
      continue;
    count++;
  }
  return count;
}

int host_code_picker_count(const Host *h) {
  if (!h || !h->host_prompt_active)
    return 0;
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0)
    return h->code_agent_count;
  if (strcmp(h->host_prompt_kind, "code-model-picker") != 0)
    return 0;
  if (h->code_picker_stage == 0)
    return h->code_provider_count;
  if (h->code_picker_stage == 1)
    return host_code_model_filter_count(h, h->code_picker_provider);
  if (h->code_picker_stage == 2 && h->code_picker_model_index >= 0 &&
      h->code_picker_model_index < h->code_model_count)
    return h->code_models[h->code_picker_model_index].n_variants;
  return 0;
}

const char *host_code_picker_selected_id(const Host *h) {
  int count;
  int sel;
  int idx;

  if (!h || !h->host_prompt_active)
    return "";
  count = host_code_picker_count(h);
  if (count <= 0)
    return "";
  sel = h->code_picker_selection;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0)
    return h->code_agents[sel].id;
  if (strcmp(h->host_prompt_kind, "code-model-picker") != 0)
    return "";
  if (h->code_picker_stage == 0)
    return h->code_providers[sel].id;
  if (h->code_picker_stage == 1) {
    idx = host_code_model_filtered_index(h, h->code_picker_provider, sel);
    return idx >= 0 ? h->code_models[idx].id : "";
  }
  if (h->code_picker_stage == 2 && h->code_picker_model_index >= 0 &&
      h->code_picker_model_index < h->code_model_count &&
      sel < h->code_models[h->code_picker_model_index].n_variants)
    return h->code_models[h->code_picker_model_index].variants[sel];
  return "";
}

const char *host_code_picker_row_label(const Host *h, int index,
                                       char *out, size_t cap) {
  int count;
  int idx;

  if (!out || cap == 0)
    return "";
  out[0] = '\0';
  if (!h || !h->host_prompt_active)
    return out;
  count = host_code_picker_count(h);
  if (index < 0 || index >= count)
    return out;
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0) {
    const HostCodeAgentItem *a = &h->code_agents[index];

    if (strcmp(a->name, a->id) == 0)
      snprintf(out, cap, "%s", a->id);
    else
      snprintf(out, cap, "%s  %s", a->id, a->name);
    if (a->mode[0])
      snprintf(out + strlen(out), cap - strlen(out), "  (%s)", a->mode);
    return out;
  }
  if (strcmp(h->host_prompt_kind, "code-model-picker") != 0)
    return out;
  if (h->code_picker_stage == 0) {
    const HostCodeProviderItem *p = &h->code_providers[index];

    if (strcmp(p->name, p->id) == 0)
      snprintf(out, cap, "%s", p->id);
    else
      snprintf(out, cap, "%s  %s", p->id, p->name);
    return out;
  }
  if (h->code_picker_stage == 1) {
    idx = host_code_model_filtered_index(h, h->code_picker_provider, index);
    if (idx < 0)
      return out;
    snprintf(out, cap, "%s  %s", h->code_models[idx].id,
             h->code_models[idx].name);
    return out;
  }
  if (h->code_picker_stage == 2 && h->code_picker_model_index >= 0 &&
      h->code_picker_model_index < h->code_model_count) {
    snprintf(out, cap, "%s",
             h->code_models[h->code_picker_model_index].variants[index]);
  }
  return out;
}

void host_code_picker_log(Host *h, const char *event) {
  const char *stage = "";
  const char *selected = "";
  int count = 0;

  if (!h || !h->host_prompt_active)
    return;
  if (strcmp(h->host_prompt_kind, "code-agent-picker") != 0 &&
      strcmp(h->host_prompt_kind, "code-model-picker") != 0)
    return;
  count = host_code_picker_count(h);
  if (strcmp(h->host_prompt_kind, "code-agent-picker") == 0)
    stage = "agent";
  else if (h->code_picker_stage == 0)
    stage = "provider";
  else if (h->code_picker_stage == 1)
    stage = "model";
  else if (h->code_picker_stage == 2)
    stage = "variant";
  selected = host_code_picker_selected_id(h);
  printf("info code_picker kind=%s stage=%s selection=%d count=%d "
         "selection_id=%s current_agent=%s current_model=%s "
         "current_provider=%s current_variant=%s event=%s\n",
         h->host_prompt_kind, stage, h->code_picker_selection, count,
         selected ? selected : "",
         h->code_picker_current_agent, h->code_picker_current_model,
         h->code_picker_current_provider, h->code_picker_current_variant,
         event ? event : "");
  fflush(stdout);
}

static void host_code_picker_store_current(Host *h, const char *agent,
                                           const char *model,
                                           const char *provider,
                                           const char *variant,
                                           const char *session,
                                           const char *view) {
  if (!h)
    return;
  snprintf(h->code_picker_current_agent,
           sizeof(h->code_picker_current_agent), "%s", agent ? agent : "");
  snprintf(h->code_picker_current_model,
           sizeof(h->code_picker_current_model), "%s", model ? model : "");
  snprintf(h->code_picker_current_provider,
           sizeof(h->code_picker_current_provider), "%s",
           provider ? provider : "");
  snprintf(h->code_picker_current_variant,
           sizeof(h->code_picker_current_variant), "%s",
           variant ? variant : "");
  snprintf(h->code_picker_session, sizeof(h->code_picker_session), "%s",
           session ? session : "");
  snprintf(h->code_picker_view, sizeof(h->code_picker_view), "%s",
           view ? view : "");
}

void host_code_picker_open_agent(Host *h, const ServiceViewEntry *e,
                                 const char *source) {
  char fields[1024];
  char esc_s[256];
  char esc_v[256];
  char session[160];
  char view[96];
  char cur_agent[HOST_CODE_ID_CAP];
  char cur_model[HOST_CODE_ID_CAP];
  char cur_provider[HOST_CODE_ID_CAP];
  char cur_variant[64];
  char target_view[96];
  const ServiceCodeConfig *cc;
  const ServiceViewEntry *catalog = NULL;
  int is_new = host_entry_is_code_new(e);
  int sel;
  size_t used;

  if (!h || !h->svc)
    return;
  h->code_picker_return_prompt = 0;
  snprintf(target_view, sizeof(target_view), "%s",
           e && e->id ? e->id : "");
  if (!is_new && (!e || !host_entry_is_code(e) || !e->session_id ||
                  !e->session_id[0])) {
    printf("info host_code_config action=list kind=agents source=%s ok=0 "
           "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return;
  }
  if (is_new) {
    catalog = host_find_code_entry(h, NULL, NULL, 0, NULL, 0);
    snprintf(session, sizeof(session), "%s",
             catalog && catalog->session_id ? catalog->session_id : "");
    snprintf(view, sizeof(view), "%s", catalog && catalog->id ? catalog->id : "");
    snprintf(cur_agent, sizeof(cur_agent), "%s",
             h->code_new_agent[0] ? h->code_new_agent
                                  : (e->builtin_agent && e->builtin_agent[0]
                                         ? e->builtin_agent
                                         : host_code_new_session_agent(h)));
    snprintf(cur_model, sizeof(cur_model), "%s", h->code_default_model);
    snprintf(cur_provider, sizeof(cur_provider), "%s", h->code_default_provider);
    snprintf(cur_variant, sizeof(cur_variant), "%s", h->code_default_variant);
  }
  else {
    snprintf(session, sizeof(session), "%s", e->session_id);
    snprintf(view, sizeof(view), "%s", e->id ? e->id : "");
    snprintf(cur_agent, sizeof(cur_agent), "%s", e->agent ? e->agent : "");
    snprintf(cur_model, sizeof(cur_model), "%s", e->model ? e->model : "");
    snprintf(cur_provider, sizeof(cur_provider), "%s",
             e->provider ? e->provider : "");
    snprintf(cur_variant, sizeof(cur_variant), "%s",
             e->variant ? e->variant : "");
  }
  if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(view, esc_v, sizeof(esc_v)) != 0)
    return;
  if (session[0])
    snprintf(fields, sizeof(fields),
             "\"action\":\"list\",\"kind\":\"agents\",\"session\":\"%s\","
             "\"view\":\"%s\"", esc_s, esc_v);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"list\",\"kind\":\"agents\"");
  (void)host_send_window_request(h, "code-config", fields);
  if (!service_client_last_ok(h->svc)) {
    printf("info host_code_config action=list kind=agents session=%s "
           "source=%s ok=0 response_ok=0 code=%s\n",
           session, source ? source : "command",
           service_client_last_code(h->svc));
    fflush(stdout);
    return;
  }
  cc = service_client_last_code_config(h->svc);
  host_code_catalog_copy_agents(h, cc);
  if (h->code_agent_count <= 0) {
    printf("info host_code_config action=list kind=agents session=%s "
           "source=%s ok=0 response_ok=1 code=no_agents no_mutation=1\n",
           session, source ? source : "command");
    fflush(stdout);
    return;
  }
  printf("info host_code_config action=list kind=agents session=%s view=%s "
         "source=%s ok=1 response_ok=1 agents=%d visible=%d\n",
         session, is_new && target_view[0] ? target_view : view,
         source ? source : "command",
         cc ? cc->n_agents : h->code_agent_count, h->code_agent_count);
  fflush(stdout);
  host_code_picker_store_current(h, cur_agent, cur_model, cur_provider,
                                 cur_variant, session, view);
  sel = host_code_agent_index(h, h->code_picker_current_agent);
  h->code_picker_selection = sel >= 0 ? sel : 0;
  h->code_picker_scroll = 0;
  h->code_picker_stage = 0;
  host_prompt_open(h, "code-agent-picker", "",
                   is_new && target_view[0] ? target_view : view, session, "");
  h->code_picker_code_new = is_new ? 1 : 0;
  snprintf(h->code_picker_save_scope, sizeof(h->code_picker_save_scope), "%s",
           "");
  if (is_new && target_view[0])
    snprintf(h->code_picker_view, sizeof(h->code_picker_view), "%s",
             target_view);
  used = 0;
  (void)used;
}

int host_code_picker_load_models(Host *h, const char *session, const char *view,
                                 const char *source) {
  char fields[1024];
  char esc_p[256];
  char esc_s[256] = "";
  char esc_v[256] = "";
  char provider[HOST_CODE_ID_CAP];
  const ServiceCodeConfig *cc;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !h->code_picker_provider[0])
    return 0;
  snprintf(provider, sizeof(provider), "%s", h->code_picker_provider);
  if (json_escape_string(provider, esc_p, sizeof(esc_p)) != 0)
    return 0;
  if (session && json_escape_string(session, esc_s, sizeof(esc_s)) != 0)
    return 0;
  if (view && json_escape_string(view, esc_v, sizeof(esc_v)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"list\",\"kind\":\"models\",\"provider\":\"%s\"", esc_p);
  if (session && session[0] && view && view[0])
    snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
             ",\"session\":\"%s\",\"view\":\"%s\"", esc_s, esc_v);
  else if (session && session[0])
    snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
             ",\"session\":\"%s\"", esc_s);
  else if (view && view[0])
    snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
             ",\"view\":\"%s\"", esc_v);
  ok = host_send_window_request(h, "code-config", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "";
  if (!ok || !response_ok) {
    h->code_model_count = 0;
    printf("info host_code_config action=list kind=models provider=%s "
           "session=%s view=%s source=%s ok=0 response_ok=%d code=%s\n",
           provider, session ? session : "", view ? view : "",
           source ? source : "command", response_ok, code ? code : "");
    fflush(stdout);
    return 0;
  }
  cc = service_client_last_code_config(h->svc);
  host_code_catalog_copy_models(h, cc);
  if (h->code_model_count <= 0) {
    printf("info host_code_config action=list kind=models provider=%s "
           "session=%s view=%s source=%s ok=0 response_ok=1 "
           "code=no_models no_mutation=1\n",
           provider, session ? session : "", view ? view : "",
           source ? source : "command");
    fflush(stdout);
    return 0;
  }
  printf("info host_code_config action=list kind=models provider=%s "
         "session=%s view=%s source=%s ok=1 response_ok=1 models=%d\n",
         provider, session ? session : "", view ? view : "",
         source ? source : "command", h->code_model_count);
  fflush(stdout);
  return 1;
}

void host_code_picker_open_model(Host *h, const ServiceViewEntry *e,
                                 const char *source) {
  char fields[1024];
  char esc_s[256];
  char esc_v[256];
  char session[160];
  char view[96];
  char target_view[96];
  char cur_agent[HOST_CODE_ID_CAP];
  char cur_model[HOST_CODE_ID_CAP];
  char cur_provider[HOST_CODE_ID_CAP];
  char cur_variant[64];
  char agentbuf[64];
  const ServiceCodeConfig *cc;
  const ServiceViewEntry *catalog = NULL;
  int is_new = host_entry_is_code_new(e);
  int sel;

  if (!h || !h->svc)
    return;
  h->code_picker_return_prompt = 0;
  snprintf(target_view, sizeof(target_view), "%s",
           e && e->id ? e->id : "");
  if (!is_new && (!e || !host_entry_is_code(e) || !e->session_id ||
                  !e->session_id[0])) {
    printf("info host_code_config action=list kind=providers source=%s ok=0 "
           "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return;
  }
  session[0] = view[0] = '\0';
  if (is_new) {
    catalog = host_find_code_entry(h, NULL, NULL, 0, NULL, 0);
    if (catalog) {
      snprintf(session, sizeof(session), "%s",
               catalog->session_id ? catalog->session_id : "");
      snprintf(view, sizeof(view), "%s", catalog->id ? catalog->id : "");
    }
    host_code_new_entry_agent(h, e, agentbuf, sizeof(agentbuf));
    snprintf(cur_agent, sizeof(cur_agent), "%s", agentbuf);
    host_code_new_entry_model(h, e, cur_provider, sizeof(cur_provider),
                              cur_model, sizeof(cur_model), cur_variant,
                              sizeof(cur_variant));
  }
  else {
    snprintf(session, sizeof(session), "%s", e->session_id);
    snprintf(view, sizeof(view), "%s", e->id ? e->id : "");
    snprintf(cur_agent, sizeof(cur_agent), "%s", e->agent ? e->agent : "");
    snprintf(cur_model, sizeof(cur_model), "%s", e->model ? e->model : "");
    snprintf(cur_provider, sizeof(cur_provider), "%s",
             e->provider ? e->provider : "");
    snprintf(cur_variant, sizeof(cur_variant), "%s",
             e->variant ? e->variant : "");
  }
  if (json_escape_string(session, esc_s, sizeof(esc_s)) != 0 ||
      json_escape_string(view, esc_v, sizeof(esc_v)) != 0)
    return;
  if (session[0] && view[0])
    snprintf(fields, sizeof(fields),
             "\"action\":\"list\",\"kind\":\"providers\","
             "\"session\":\"%s\",\"view\":\"%s\"", esc_s, esc_v);
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"list\",\"kind\":\"providers\"");
  (void)host_send_window_request(h, "code-config", fields);
  if (!service_client_last_ok(h->svc)) {
    printf("info host_code_config action=list kind=providers session=%s "
           "source=%s ok=0 response_ok=0 code=%s\n",
           session, source ? source : "command",
           service_client_last_code(h->svc));
    fflush(stdout);
    return;
  }
  cc = service_client_last_code_config(h->svc);
  host_code_catalog_copy_providers(h, cc);
  h->code_model_count = 0;
  if (h->code_provider_count <= 0) {
    printf("info host_code_config action=list kind=providers session=%s "
           "source=%s ok=0 response_ok=1 code=no_providers no_mutation=1\n",
           session, source ? source : "command");
    fflush(stdout);
    return;
  }
  printf("info host_code_config action=list kind=providers session=%s view=%s "
         "source=%s ok=1 response_ok=1 providers=%d\n",
         session, is_new && target_view[0] ? target_view : view,
         source ? source : "command", h->code_provider_count);
  fflush(stdout);
  host_code_picker_store_current(h, cur_agent, cur_model, cur_provider,
                                 cur_variant, session, view);
  h->code_picker_stage = 0;
  h->code_picker_provider[0] = '\0';
  h->code_picker_model_index = -1;
  sel = host_code_provider_index(h, h->code_picker_current_provider);
  h->code_picker_selection = sel >= 0 ? sel : 0;
  h->code_picker_scroll = 0;
  host_prompt_open(h, "code-model-picker", "",
                   is_new && target_view[0] ? target_view : view, session, "");
  h->code_picker_code_new = is_new ? 1 : 0;
  snprintf(h->code_picker_save_scope, sizeof(h->code_picker_save_scope), "%s",
           "");
  if (is_new && target_view[0])
    snprintf(h->code_picker_view, sizeof(h->code_picker_view), "%s",
             target_view);
  snprintf(h->code_picker_query_session,
           sizeof(h->code_picker_query_session), "%s", session);
  snprintf(h->code_picker_query_view, sizeof(h->code_picker_query_view),
           "%s", view);
}

void host_code_picker_open_default_agent(Host *h, const char *scope,
                                         const char *source) {
  char fields[640];
  const ServiceCodeConfig *cc;
  const char *sc = scope && scope[0] ? scope : "global";
  int sel;

  if (!h || !h->svc)
    return;
  h->code_picker_return_prompt = 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"list\",\"kind\":\"agents\"");
  (void)host_send_window_request(h, "code-config", fields);
  if (!service_client_last_ok(h->svc)) {
    printf("info host_code_config action=list kind=agents session= source=%s "
           "ok=0 response_ok=0 code=%s\n",
           source ? source : "command", service_client_last_code(h->svc));
    fflush(stdout);
    return;
  }
  cc = service_client_last_code_config(h->svc);
  host_code_catalog_copy_agents(h, cc);
  if (h->code_agent_count <= 0) {
    printf("info host_code_config action=list kind=agents session= source=%s "
           "ok=0 response_ok=1 code=no_agents no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return;
  }
  printf("info host_code_config action=list kind=agents session= source=%s "
         "ok=1 response_ok=1 agents=%d visible=%d default_scope=%s\n",
         source ? source : "command",
         cc ? cc->n_agents : h->code_agent_count, h->code_agent_count, sc);
  fflush(stdout);
  host_code_picker_store_current(h,
                                 h->code_default_agent[0]
                                     ? h->code_default_agent : "planner",
                                 h->code_default_model,
                                 h->code_default_provider,
                                 h->code_default_variant, "", "");
  sel = host_code_agent_index(h, h->code_picker_current_agent);
  h->code_picker_selection = sel >= 0 ? sel : 0;
  h->code_picker_scroll = 0;
  h->code_picker_stage = 0;
  host_prompt_open(h, "code-agent-picker", "", "", "", "");
  h->code_picker_code_new = 0;
  snprintf(h->code_picker_save_scope, sizeof(h->code_picker_save_scope),
           "%s", sc);
}

void host_code_picker_open_default_model(Host *h, const char *scope,
                                         const char *source) {
  char fields[1024];
  const ServiceCodeConfig *cc;
  const char *sc = scope && scope[0] ? scope : "global";
  int sel;

  if (!h || !h->svc)
    return;
  h->code_picker_return_prompt = 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"list\",\"kind\":\"providers\"");
  (void)host_send_window_request(h, "code-config", fields);
  if (!service_client_last_ok(h->svc)) {
    printf("info host_code_config action=list kind=providers session= "
           "source=%s ok=0 response_ok=0 code=%s\n",
           source ? source : "command", service_client_last_code(h->svc));
    fflush(stdout);
    return;
  }
  cc = service_client_last_code_config(h->svc);
  host_code_catalog_copy_providers(h, cc);
  h->code_model_count = 0;
  if (h->code_provider_count <= 0) {
    printf("info host_code_config action=list kind=providers session= "
           "source=%s ok=0 response_ok=1 code=no_providers no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return;
  }
  printf("info host_code_config action=list kind=providers session= "
         "source=%s ok=1 response_ok=1 providers=%d default_scope=%s\n",
         source ? source : "command", h->code_provider_count, sc);
  fflush(stdout);
  host_code_picker_store_current(h, h->code_default_agent[0]
                                       ? h->code_default_agent : "planner",
                                 h->code_default_model,
                                 h->code_default_provider,
                                 h->code_default_variant, "", "");
  h->code_picker_stage = 0;
  h->code_picker_provider[0] = '\0';
  h->code_picker_model_index = -1;
  sel = host_code_provider_index(h, h->code_picker_current_provider);
  h->code_picker_selection = sel >= 0 ? sel : 0;
  h->code_picker_scroll = 0;
  host_prompt_open(h, "code-model-picker", "", "", "", "");
  h->code_picker_code_new = 0;
  snprintf(h->code_picker_save_scope, sizeof(h->code_picker_save_scope),
           "%s", sc);
  snprintf(h->code_picker_query_session,
           sizeof(h->code_picker_query_session), "%s", "");
  snprintf(h->code_picker_query_view, sizeof(h->code_picker_query_view),
           "%s", "");
}


int host_code_apply_agent(Host *h, const char *agent, const char *session,
                          const char *source) {
  char fields[1024];
  char esc_a[256];
  char esc_s[256];
  char agentbuf[128];
  char sessionbuf[160];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  if (!agent || !agent[0]) {
    printf("info host_code_config action=agent source=%s ok=0 response_ok=0 "
           "code=invalid_request reason=empty_agent no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return 0;
  }
  snprintf(agentbuf, sizeof(agentbuf), "%s", agent);
  snprintf(sessionbuf, sizeof(sessionbuf), "%s", session ? session : "");
  if (json_escape_string(agentbuf, esc_a, sizeof(esc_a)) != 0)
    return 0;
  if (sessionbuf[0]) {
    if (json_escape_string(sessionbuf, esc_s, sizeof(esc_s)) != 0)
      return 0;
    snprintf(fields, sizeof(fields),
             "\"action\":\"agent\",\"session\":\"%s\",\"agent\":\"%s\"",
             esc_s, esc_a);
  }
  else
    snprintf(fields, sizeof(fields),
             "\"action\":\"agent\",\"agent\":\"%s\"", esc_a);
  ok = host_send_window_request(h, "code-config", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "";
  printf("info host_code_config action=agent agent=%s session=%s source=%s "
         "mode=%s ok=%d response_ok=%d code=%s no_mutation=%d\n",
         agentbuf, sessionbuf, source ? source : "",
         host_command_mode_name(h), ok && response_ok, response_ok,
         code ? code : "", ok && response_ok ? 0 : 1);
  fflush(stdout);
  if (ok && response_ok) {
    /* Per-buffer/session selection only; new Code buffers keep the configured
     * code.agent default. */
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

int host_code_apply_model(Host *h, const char *provider, const char *model,
                          const char *variant, const char *session,
                          const char *source) {
  char fields[2048];
  char esc_p[256];
  char esc_m[256];
  char esc_v[128];
  char esc_s[256];
  char providerbuf[128];
  char modelbuf[128];
  char variantbuf[96];
  char sessionbuf[160];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  if (!model || !model[0]) {
    printf("info host_code_config action=model source=%s ok=0 response_ok=0 "
           "code=invalid_request reason=empty_model no_mutation=1\n",
           source ? source : "command");
    fflush(stdout);
    return 0;
  }
  snprintf(providerbuf, sizeof(providerbuf), "%s", provider ? provider : "");
  snprintf(modelbuf, sizeof(modelbuf), "%s", model);
  snprintf(variantbuf, sizeof(variantbuf), "%s", variant ? variant : "");
  snprintf(sessionbuf, sizeof(sessionbuf), "%s", session ? session : "");
  if (json_escape_string(providerbuf, esc_p, sizeof(esc_p)) != 0 ||
      json_escape_string(modelbuf, esc_m, sizeof(esc_m)) != 0 ||
      json_escape_string(variantbuf, esc_v, sizeof(esc_v)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"action\":\"model\",\"model\":\"%s\"",
           esc_m);
  if (providerbuf[0]) {
    size_t used = strlen(fields);

    snprintf(fields + used, sizeof(fields) - used, ",\"provider\":\"%s\"",
             esc_p);
  }
  if (variantbuf[0]) {
    size_t used = strlen(fields);

    snprintf(fields + used, sizeof(fields) - used, ",\"variant\":\"%s\"",
             esc_v);
  }
  if (sessionbuf[0]) {
    size_t used = strlen(fields);

    if (json_escape_string(sessionbuf, esc_s, sizeof(esc_s)) != 0)
      return 0;
    snprintf(fields + used, sizeof(fields) - used, ",\"session\":\"%s\"",
             esc_s);
  }
  ok = host_send_window_request(h, "code-config", fields);
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "";
  printf("info host_code_config action=model provider=%s model=%s variant=%s "
         "session=%s source=%s mode=%s ok=%d response_ok=%d code=%s "
         "no_mutation=%d\n",
         providerbuf, modelbuf, variantbuf, sessionbuf, source ? source : "",
         host_command_mode_name(h), ok && response_ok, response_ok,
         code ? code : "", ok && response_ok ? 0 : 1);
  fflush(stdout);
  if (ok && response_ok) {
    /* Per-buffer/session selection only; new Code buffers keep the configured
     * code.provider.agent / code.model.agent / code.variant.agent defaults. */
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

const char *host_code_new_session_agent(const Host *h) {
  if (h && h->code_default_agent[0])
    return h->code_default_agent;
  /* Bred declares code.agent default "planner": a fresh Code buffer starts
   * in Planner unless a global/profile option changed the default. */
  return "planner";
}

static void host_code_new_model_extra(const char *provider, const char *model,
                                      const char *variant, char *out,
                                      size_t cap) {
  char esc_m[256];
  char esc_p[256];
  char esc_v[128];
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!model || !model[0])
    return;
  if (json_escape_string(model, esc_m, sizeof(esc_m)) != 0)
    return;
  used += (size_t)snprintf(out + used, cap - used, ",\"model\":\"%s\"", esc_m);
  if (provider && provider[0] &&
      json_escape_string(provider, esc_p, sizeof(esc_p)) == 0)
    used += (size_t)snprintf(out + used, cap - used,
                             ",\"provider\":\"%s\"", esc_p);
  if (variant && variant[0] &&
      json_escape_string(variant, esc_v, sizeof(esc_v)) == 0)
    used += (size_t)snprintf(out + used, cap - used,
                             ",\"variant\":\"%s\"", esc_v);
}

void host_code_new_session_extra(const Host *h, char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  host_code_new_model_extra(h->code_default_provider, h->code_default_model,
                            h->code_default_variant, out, cap);
}

void host_code_new_draft_extra(const Host *h, char *out, size_t cap) {
  const char *provider;
  const char *model;
  const char *variant;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!h)
    return;
  provider = h->code_new_provider[0] ? h->code_new_provider
                                     : h->code_default_provider;
  model = h->code_new_model[0] ? h->code_new_model : h->code_default_model;
  variant = h->code_new_variant[0] ? h->code_new_variant
                                   : h->code_default_variant;
  host_code_new_model_extra(provider, model, variant, out, cap);
}

/* Electron Bred's Code defaults come from the global/profile options
 * code.provider.agent / code.model.agent / code.variant.agent. Seed the
 * window defaults from the loaded options so an untouched native host still
 * omits model fields, while a configured profile uses its provider/model for
 * new Code sessions (the explicit model picker still overrides in memory). */
static void host_code_option_str(const PJson *v, char *out, size_t cap,
                                 size_t max_len) {
  if (!out || cap == 0)
    return;
  if (v && v->kind == PJ_STR && v->str &&
      host_profile_safe_str(v->str, max_len, 0))
    snprintf(out, cap, "%s", v->str);
  else
    out[0] = '\0';
}

void host_code_defaults_apply_option(Host *h, const HostOption *o) {
  if (!h || !o)
    return;
  if (strcmp(o->name, "code.agent") == 0)
    host_code_option_str(o->value, h->code_default_agent,
                         sizeof(h->code_default_agent),
                         sizeof(h->code_default_agent) - 1);
  else if (strcmp(o->name, "code.provider.agent") == 0)
    host_code_option_str(o->value, h->code_default_provider,
                         sizeof(h->code_default_provider),
                         HOST_CODE_ID_CAP - 1);
  else if (strcmp(o->name, "code.model.agent") == 0)
    host_code_option_str(o->value, h->code_default_model,
                         sizeof(h->code_default_model),
                         HOST_CODE_ID_CAP - 1);
  else if (strcmp(o->name, "code.variant.agent") == 0)
    host_code_option_str(o->value, h->code_default_variant,
                         sizeof(h->code_default_variant),
                         sizeof(h->code_default_variant) - 1);
  else if (strcmp(o->name, "code.thinking") == 0) {
    char buf[16];

    host_code_option_str(o->value, buf, sizeof(buf), sizeof(buf) - 1);
    if (strcmp(buf, "full") == 0)
      h->code_default_thinking_mode = 1;
    else if (strcmp(buf, "zen") == 0)
      h->code_default_thinking_mode = 2;
    else
      h->code_default_thinking_mode = 0;
  }
}

void host_code_defaults_load_options(Host *h) {
  int i;

  if (!h)
    return;
  for (i = 0; i < h->options.count; i++)
    host_code_defaults_apply_option(h, &h->options.items[i]);
}

int host_code_save_default_model(Host *h, const char *provider,
                                 const char *model, const char *variant,
                                 const char *scope, const char *source) {
  const char *sc = scope && scope[0] ? scope : "global";
  const char *p = provider ? provider : "";
  const char *v = variant ? variant : "";
  int okp;
  int okm;
  int okv;

  if (!h || !model || !model[0])
    return 0;
  okp = host_options_set_string_by_name(h, "code.provider.agent", p, sc,
                                        "code-default");
  okm = host_options_set_string_by_name(h, "code.model.agent", model, sc,
                                        "code-default");
  okv = host_options_set_string_by_name(h, "code.variant.agent", v, sc,
                                        "code-default");
  printf("info host_code_default action=model scope=%s provider=%s model=%s "
         "variant=%s source=%s ok=%d\n",
         sc, p, model, v, source ? source : "", okp && okm && okv);
  fflush(stdout);
  if (okp && okm && okv) {
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

int host_code_save_default_agent(Host *h, const char *agent,
                                 const char *scope, const char *source) {
  const char *sc = scope && scope[0] ? scope : "global";
  int ok;

  if (!h || !agent || !agent[0])
    return 0;
  ok = host_options_set_string_by_name(h, "code.agent", agent, sc,
                                       "code-default");
  printf("info host_code_default action=agent scope=%s agent=%s source=%s "
         "ok=%d\n",
         sc, agent, source ? source : "", ok);
  fflush(stdout);
  if (ok) {
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

int host_code_save_default_thinking(Host *h, const char *mode,
                                    const char *scope, const char *source) {
  const char *sc = scope && scope[0] ? scope : "global";
  int ok;

  if (!h || !mode || (strcmp(mode, "mid") != 0 &&
                      strcmp(mode, "full") != 0 &&
                      strcmp(mode, "zen") != 0))
    return 0;
  ok = host_options_set_string_by_name(h, "code.thinking", mode, sc,
                                       "code-default");
  printf("info host_code_default action=thinking scope=%s mode=%s source=%s "
         "ok=%d\n",
         sc, mode, source ? source : "", ok);
  fflush(stdout);
  if (ok) {
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

static int host_code_script_target(Host *h, char *session, size_t scap,
                                   char *view, size_t vcap, const char *action,
                                   int require, int reject_subagent) {
  const ServiceView *sv = service_client_view(h->svc);
  const ServiceViewEntry *e = NULL;
  int i;

  if (view[0])
    e = service_view_find_entry(sv, view);
  else if (session[0]) {
    for (i = 0; i < sv->n_entries; i++) {
      if (sv->entries[i].session_id &&
          strcmp(sv->entries[i].session_id, session) == 0) {
        e = &sv->entries[i];
        break;
      }
    }
  }
  else {
    e = host_focused_entry(h);
    if (e && host_entry_is_code(e) && e->session_id && e->session_id[0] &&
        e->id) {
      snprintf(view, vcap, "%s", e->id);
      snprintf(session, scap, "%s", e->session_id);
    }
    else if (require) {
      printf("info host_code_config action=%s source=script mode=%s ok=0 "
             "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
             action, host_command_mode_name(h));
      fflush(stdout);
      return -1;
    }
    else {
      e = NULL;
    }
  }
  if (e) {
    if (reject_subagent && host_code_entry_subagent_lane(e)) {
      printf("info host_code_config action=%s session=%s source=script "
             "mode=%s ok=0 response_ok=0 code=subagent_lane "
             "reason=subagent_lane no_mutation=1\n",
             action, e->session_id ? e->session_id : "",
             host_command_mode_name(h));
      fflush(stdout);
      return -1;
    }
    if (!session[0] && e->session_id)
      snprintf(session, scap, "%s", e->session_id);
    if (!view[0] && e->id)
      snprintf(view, vcap, "%s", e->id);
  }
  else if (view[0]) {
    printf("info host_code_config action=%s session=%s view=%s source=script "
           "mode=%s ok=0 response_ok=0 code=session_not_found "
           "reason=session_not_found no_mutation=1\n",
           action, session, view, host_command_mode_name(h));
    fflush(stdout);
    return -1;
  }
  if (require && !session[0] && !view[0]) {
    printf("info host_code_config action=%s source=script mode=%s ok=0 "
           "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
           action, host_command_mode_name(h));
    fflush(stdout);
    return -1;
  }
  return 0;
}

static void host_code_script_appended_opt(char *fields, size_t cap,
                                          const char *key, const char *val) {
  char esc[512];
  size_t used = strlen(fields);

  if (!val || !val[0] || used >= cap)
    return;
  if (json_escape_string(val, esc, sizeof(esc)) != 0)
    return;
  snprintf(fields + used, cap - used, ",\"%s\":\"%s\"", key, esc);
}

int host_code_config_script(Host *h, char *rest, const char *session_forced) {
  char *c = rest;
  char action[32];
  char tok[256];
  char session[256];
  char view[256];
  char kind[256];
  char provider[256];

  if (!h || !h->svc)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  session[0] = '\0';
  view[0] = '\0';
  kind[0] = '\0';
  provider[0] = '\0';
  if (session_forced && session_forced[0])
    snprintf(session, sizeof(session), "%s", session_forced);
  if (strcmp(action, "list") == 0 || strcmp(action, "status") == 0) {
    char fields[2048];
    const ServiceCodeConfig *cc;
    const char *code;

    if (strcmp(action, "list") == 0 && split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "agents") == 0 || strcmp(tok, "models") == 0 ||
          strcmp(tok, "providers") == 0 || strcmp(tok, "all") == 0)
        snprintf(kind, sizeof(kind), "%s", tok);
      else {
        char opt[256];
        char val[256];

        /* A non-kind token is the first trailing provider/session/view option. */
        if (strcmp(tok, "provider") != 0 && strcmp(tok, "session") != 0 &&
            strcmp(tok, "view") != 0)
          return -1;
        snprintf(opt, sizeof(opt), "%s", tok);
        if (!split_script_word(&c, val, sizeof(val)))
          return -1;
        if (strcmp(opt, "provider") == 0)
          snprintf(provider, sizeof(provider), "%s", val);
        else if (strcmp(opt, "session") == 0)
          snprintf(session, sizeof(session), "%s", val);
        else
          snprintf(view, sizeof(view), "%s", val);
      }
    }
    while (split_script_word(&c, tok, sizeof(tok))) {
      char val[256];

      if (strcmp(tok, "provider") != 0 && strcmp(tok, "session") != 0 &&
          strcmp(tok, "view") != 0)
        return -1;
      if (!split_script_word(&c, val, sizeof(val)))
        return -1;
      if (strcmp(tok, "provider") == 0)
        snprintf(provider, sizeof(provider), "%s", val);
      else if (strcmp(tok, "session") == 0)
        snprintf(session, sizeof(session), "%s", val);
      else
        snprintf(view, sizeof(view), "%s", val);
    }
    if (host_code_script_target(h, session, sizeof(session), view,
                                sizeof(view), action, 0, 0) != 0)
      return 0;
    snprintf(fields, sizeof(fields), "\"action\":\"%s\"", action);
    if (kind[0])
      snprintf(fields + strlen(fields), sizeof(fields) - strlen(fields),
               ",\"kind\":\"%s\"", kind);
    host_code_script_appended_opt(fields, sizeof(fields), "provider", provider);
    host_code_script_appended_opt(fields, sizeof(fields), "session", session);
    host_code_script_appended_opt(fields, sizeof(fields), "view", view);
    if (!host_send_window_request(h, "code-config", fields))
      return -1;
    if (!service_client_last_ok(h->svc)) {
      code = service_client_last_code(h->svc);
      printf("info host_code_config action=%s kind=%s session=%s view=%s "
             "source=script mode=%s ok=0 response_ok=0 code=%s\n",
             action, kind, session, view, host_command_mode_name(h),
             code ? code : "");
      fflush(stdout);
      return 0;
    }
    cc = service_client_last_code_config(h->svc);
    if (strcmp(action, "list") == 0) {
      printf("info host_code_config action=list kind=%s session=%s view=%s "
             "source=script mode=%s ok=1 response_ok=1 adapter=%s "
             "adapter_id=%s agents=%d models=%d providers=%d\n",
             kind[0] ? kind : "all", session, view,
             host_command_mode_name(h),
             cc && cc->adapter ? cc->adapter : "",
             cc && cc->adapter_id ? cc->adapter_id : "",
             cc ? cc->n_agents : 0, cc ? cc->n_models : 0,
             cc ? cc->n_providers : 0);
    }
    else {
      printf("info host_code_config action=status session=%s view=%s "
             "source=script mode=%s ok=1 response_ok=1 adapter=%s "
             "adapter_id=%s agent=%s model=%s provider=%s variant=%s "
             "status=%s\n",
             session, view, host_command_mode_name(h),
             cc && cc->adapter ? cc->adapter : "",
             cc && cc->adapter_id ? cc->adapter_id : "",
             cc && cc->agent ? cc->agent : "",
             cc && cc->model ? cc->model : "",
             cc && cc->provider ? cc->provider : "",
             cc && cc->variant ? cc->variant : "",
             cc && cc->status ? cc->status : "");
    }
    fflush(stdout);
    return 0;
  }
  if (strcmp(action, "agent") == 0) {
    char agent[128];

    if (!split_script_word(&c, agent, sizeof(agent)))
      return -1;
    while (split_script_word(&c, tok, sizeof(tok))) {
      char val[256];

      if (strcmp(tok, "session") != 0 && strcmp(tok, "view") != 0)
        return -1;
      if (!split_script_word(&c, val, sizeof(val)))
        return -1;
      if (strcmp(tok, "session") == 0)
        snprintf(session, sizeof(session), "%s", val);
      else
        snprintf(view, sizeof(view), "%s", val);
    }
    if (host_code_script_target(h, session, sizeof(session), view,
                                sizeof(view), action, 1, 1) != 0)
      return 0;
    (void)host_code_apply_agent(h, agent, session, "script");
    return 0;
  }
  if (strcmp(action, "model") == 0) {
    char provider[128];
    char model[128];
    char variant[256];

    if (!split_script_word(&c, provider, sizeof(provider)) ||
        !split_script_word(&c, model, sizeof(model)))
      return -1;
    variant[0] = '\0';
    if (split_script_word(&c, tok, sizeof(tok))) {
      if (strcmp(tok, "session") == 0 || strcmp(tok, "view") == 0) {
        char val[256];

        if (!split_script_word(&c, val, sizeof(val)))
          return -1;
        if (strcmp(tok, "session") == 0)
          snprintf(session, sizeof(session), "%s", val);
        else
          snprintf(view, sizeof(view), "%s", val);
      }
      else if (strcmp(tok, "-") != 0 && strcmp(tok, "none") != 0)
        snprintf(variant, sizeof(variant), "%s", tok);
    }
    while (split_script_word(&c, tok, sizeof(tok))) {
      char val[256];

      if (strcmp(tok, "session") != 0 && strcmp(tok, "view") != 0)
        return -1;
      if (!split_script_word(&c, val, sizeof(val)))
        return -1;
      if (strcmp(tok, "session") == 0)
        snprintf(session, sizeof(session), "%s", val);
      else
        snprintf(view, sizeof(view), "%s", val);
    }
    if (host_code_script_target(h, session, sizeof(session), view,
                                sizeof(view), action, 1, 1) != 0)
      return 0;
    (void)host_code_apply_model(h, provider, model, variant, session,
                                "script");
    return 0;
  }
  return -1;
}

HostCmdResult host_service_bury_action(Host *h, const char *source) {
  const ServiceView *v;
  char before[160];
  char after[160];
  int ring_before;
  int base_seq;
  int ok;
  const char *code;
  HostCmdResult r;
  int was_builtin;
  int was_builtin_kind;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (host_utility_on_active_pane(h)) {
    const ServiceView *uv = service_client_view(h->svc);
    const char *ufocus = uv && uv->focus ? uv->focus : "";

    printf("info host_bury action=bury source=%s ok=1 result=ok "
           "reason=closed_utility buried=%s focus=%s ring=%d base_seq=%d "
           "seq=%d no_mutation=1\n",
           source ? source : "key", ufocus, ufocus,
           uv ? uv->n_ring : 0, uv ? uv->seq : 0, uv ? uv->seq : 0);
    fflush(stdout);
    host_utility_close_active(h, source ? source : "key", "bury");
    h->redraw_needed = 1;
    return HOST_CMD_OK;
  }
  host_special_sync_ui(h);
  was_builtin = h->special.active &&
                h->special.kind != HOST_SPECIAL_VIEW_NONE;
  was_builtin_kind = h->special.kind;
  if (was_builtin)
    host_builtin_transition_ui(h, was_builtin_kind, source, "bury");
  v = service_client_view(h->svc);
  snprintf(before, sizeof(before), "%s", v->focus ? v->focus : "");
  ring_before = v->n_ring;
  if (ring_before <= 1) {
    if (was_builtin) {
      base_seq = v->seq;
      host_builtin_close_ui(h, was_builtin_kind, source, "bury");
      v = service_client_view(h->svc);
      ok = service_client_last_ok(h->svc);
      code = service_client_last_code(h->svc);
      snprintf(after, sizeof(after), "%s", v->focus ? v->focus : "");
      r = ok ? HOST_CMD_OK : HOST_CMD_FAILED;
      printf("info host_bury action=bury source=%s ok=%d result=%s reason=%s "
             "buried=%s focus=%s ring=%d base_seq=%d seq=%d no_mutation=%d\n",
             source ? source : "", r == HOST_CMD_OK ? 1 : 0,
             host_cmd_result_name(r),
             ok == 0 ? (code && code[0] ? code : "service_error")
                     : "closed_builtin",
             before, after, v->n_ring, base_seq, v->seq,
             r == HOST_CMD_OK ? 0 : 1);
      fflush(stdout);
      h->redraw_needed = 1;
      return r;
    }
    printf("info host_bury action=bury source=%s ok=0 result=noop "
           "reason=single_buffer no_mutation=1 focus=%s ring=%d seq=%d\n",
           source ? source : "", before, ring_before, v->seq);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  base_seq = v->seq;
  (void)host_send_window_request(h, "bury", "");
  host_builtin_restore_host_scroll(h, source);
  v = service_client_view(h->svc);
  ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  snprintf(after, sizeof(after), "%s", v->focus ? v->focus : "");
  if (ok == 0)
    r = HOST_CMD_FAILED;
  else if (strcmp(before, after) == 0)
    r = HOST_CMD_NOOP;
  else
    r = HOST_CMD_OK;
  printf("info host_bury action=bury source=%s ok=%d result=%s reason=%s "
         "buried=%s focus=%s ring=%d base_seq=%d seq=%d no_mutation=%d\n",
         source ? source : "", r == HOST_CMD_OK ? 1 : 0,
         host_cmd_result_name(r),
         ok == 0 ? (code && code[0] ? code : "service_error")
                 : (r == HOST_CMD_NOOP ? "no_change" : ""),
         before, after, v->n_ring, base_seq, v->seq,
         r == HOST_CMD_OK ? 0 : 1);
  fflush(stdout);
  h->redraw_needed = 1;
  return r;
}


int host_service_shortcut_handles(const char *seq) {
  static const char *keys[] = {
    "C-x C-c", "C-x C-z", "C-x C-w", "C-x C-s", "C-c A-r", "C-x C-b",
    "C-x A-b", "C-h k", "C-h a", "C-h C-a", "C-h c", "C-h b", "C-h B",
    "C-h s", "C-h u", "C-x d", "C-x C-d", "C-x C-j",
    "C-x 0", "C-x 1", "C-x 2", "C-x 3", "C-x b", "C-x j", "C-x k",
    "C-x l", "C-x v =", "C-x v v", "C-x v L", "C-x v l",
    "C-x v S", "C-x v s", "C-x v a", "C-x v b", "C-x v c", "C-x v d",
    "C-x v e", "C-x v g", "C-x v h", "C-x v H", "C-x v R", "C-x v i",
    "C-x v m", "C-x v o", "C-x v r", "C-x v u", "C-x v w", "C-x v n",
    "C-x v p", "C-x v q", "C-x C-f"
  };
  size_t i;

  if (!seq || seq[0] != 'C' || seq[1] != '-')
    return 0;
  for (i = 0; i < sizeof(keys) / sizeof(keys[0]); i++)
    if (strcmp(seq, keys[i]) == 0)
      return 1;
  return 0;
}

int host_service_shortcut(Host *h, const char *seq) {
  int universal_arg;

  if (!h->svc || !seq || !seq[0])
    return 0;
  if (!host_service_shortcut_handles(seq))
    return 0;
  /* Root service shortcuts are global bindings: cancel any active
   * non-describe-key prompt before executing (profiles and the global table
   * already do the same). The matcher above ensures unhandled prefixed keys
   * (prompt-local C-x u/C-c C-c/...) never cancel or consume universal state.
   * Buffer switching (C-x b / C-x A-b) keeps a Code prompt open: the Buffers
   * switch path parks it by owner view, so cancelling the switch with C-g (or
   * switching back later) restores it instead of losing it. */
  {
    int keep_code_prompt =
        h->host_prompt_active &&
        (strcmp(h->host_prompt_kind, "code-prompt") == 0 ||
         strcmp(h->host_prompt_kind, "code-steer") == 0) &&
        (strcmp(seq, "C-x b") == 0 || strcmp(seq, "C-x A-b") == 0 ||
         strcmp(seq, "C-x C-f") == 0 || strcmp(seq, "C-x d") == 0 ||
         strcmp(seq, "C-x C-d") == 0 || strcmp(seq, "C-x C-w") == 0 ||
         strcmp(seq, "C-x l") == 0 ||
         strcmp(seq, "C-x C-j") == 0 || strcmp(seq, "C-x j") == 0 ||
         strcmp(seq, "C-x 0") == 0 || strcmp(seq, "C-x 1") == 0 ||
         strcmp(seq, "C-x 2") == 0 || strcmp(seq, "C-x 3") == 0 ||
         strcmp(seq, "C-x C-b") == 0);
    int keep_man_section =
        h->host_prompt_active &&
        strcmp(h->host_prompt_kind, "man-section") == 0 &&
        (strcmp(seq, "C-x 0") == 0 || strcmp(seq, "C-x 1") == 0 ||
         strcmp(seq, "C-x 2") == 0 || strcmp(seq, "C-x 3") == 0);

    if (!keep_code_prompt && !keep_man_section && h->host_prompt_active &&
        strcmp(h->host_prompt_kind, "describe-key") != 0)
      host_prompt_clear(h, "cancel");
  }
  universal_arg = host_universal_take(h, seq);
  if (strcmp(seq, "C-x C-c") == 0 || strcmp(seq, "C-x C-z") == 0) {
    if (h->host_prompt_active &&
        strcmp(h->host_prompt_kind, "describe-key") != 0)
      host_prompt_clear(h, "cancel");
    (void)host_quit_request_event(h, 0, "key", seq);
    return 1;
  }
  if (strcmp(seq, "C-x C-w") == 0) {
    (void)host_open_save_as_prompt(h);
    return 1;
  }
  if (strcmp(seq, "C-x C-s") == 0) {
    /* Route editable saves through the host save command so a
     * file_changed_on_disk response can open the inline overwrite prompt. */
    if (host_entry_is_text_editable(host_focused_entry(h))) {
      (void)host_execute_named(h, "save", "key", "run");
      return 1;
    }
    return 0;
  }
  if (strcmp(seq, "C-c A-r") == 0) {
    (void)host_service_revert_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-x C-b") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-x A-b") == 0) {
    (void)host_buffers_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h k") == 0)
    return host_open_describe_key(h);
  if (strcmp(seq, "C-h a") == 0 || strcmp(seq, "C-h C-a") == 0) {
    (void)host_about_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h c") == 0) {
    (void)host_describe_command_prompt_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h b") == 0) {
    (void)host_describe_buffer_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h B") == 0) {
    (void)host_describe_bindings_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h s") == 0) {
    (void)host_messages_open(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-h u") == 0)
    return host_man_show_or_prompt(h, "key");
  if (strcmp(seq, "C-x d") == 0 || strcmp(seq, "C-x C-d") == 0) {
    host_prompt_open(h, "open-dir", "", "", "", "");
    return 1;
  }
  if (strcmp(seq, "C-x C-j") == 0)
    return host_service_parent_action(h);
  if (strcmp(seq, "C-x 0") == 0) {
    return host_send_window_request(h, "pane", "\"action\":\"close\"");
  }
  if (strcmp(seq, "C-x 1") == 0) {
    (void)host_assist_close_for_pane_max(h, "key");
    return host_send_window_request(h, "pane", "\"action\":\"max\"");
  }
  if (strcmp(seq, "C-x 2") == 0) {
    /* Electron split: horizontal pane split (stacked top/bottom, horizontal
     * divider). */
    return host_send_window_request(
        h, "pane", "\"action\":\"split\",\"orientation\":\"horizontal\"");
  }
  if (strcmp(seq, "C-x 3") == 0) {
    /* Native frame extension: vertical split (side-by-side frames, vertical
     * divider), corresponding to Electron Bred frames. */
    return host_send_window_request(
        h, "pane", "\"action\":\"split\",\"orientation\":\"vertical\"");
  }
  if (strcmp(seq, "C-x b") == 0) {
    (void)host_buffers_open_switch(h, "key");
    return 1;
  }
  if (strcmp(seq, "C-x j") == 0)
    return host_session_cycle(h, 1, "next");
  if (strcmp(seq, "C-x k") == 0) {
    (void)host_execute_named(h, "close buffer", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x l") == 0)
    return host_open_session_picker(h);
  if (strcmp(seq, "C-x v =") == 0) {
    (void)host_execute_named(h, "vc equal", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v v") == 0) {
    (void)host_execute_named(h, "vc status", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v L") == 0) {
    (void)host_execute_named(h, "vc log", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v l") == 0) {
    (void)host_execute_named(h, "vc log one-line", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v S") == 0) {
    (void)host_execute_named(h, "vc log search", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v s") == 0) {
    (void)host_execute_named(h, "vc log search one-line", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v a") == 0) {
    (void)host_execute_named(h, "vc stash apply", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v b") == 0) {
    (void)host_execute_named(h, "vc branch", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v c") == 0) {
    (void)host_execute_named(h, "vc commit", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v d") == 0) {
    (void)host_execute_named(h, "vc stash drop", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v e") == 0) {
    (void)host_execute_named(h, "vc stash enumerate", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v g") == 0) {
    (void)host_execute_named(h, "vc annotate", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v h") == 0) {
    (void)host_execute_named(h, "vc hub", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v H") == 0) {
    (void)host_execute_named(h, "vc prs", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v R") == 0) {
    (void)host_execute_named(h, "vc review", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v i") == 0) {
    (void)host_execute_named(h, "vc show", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v m") == 0) {
    (void)host_execute_named(h, "vc main", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v o") == 0) {
    (void)host_execute_named(h, "vc stash pop", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v r") == 0) {
    (void)host_execute_named(h, "vc reset", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v u") == 0) {
    (void)host_execute_named(h, "vc pull", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v w") == 0) {
    (void)host_execute_named(h, "vc stash", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v n") == 0) {
    (void)host_execute_named(h, "vc next hunk", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v p") == 0) {
    (void)host_execute_named(h, "vc push", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x v q") == 0) {
    (void)host_execute_named(h, "vc close", "key", "run");
    return 1;
  }
  if (strcmp(seq, "C-x C-f") == 0) {
    /* Service mode owns file opening in the host transient prompt for every
       focused surface (editable/Code/Dir); never fall through to the core
       editor's generic minibuffer prompt. Todo 159: universal_arg was taken
       above (C-u C-x C-f arrives via the C-u prefix branch). */
    (void)host_prompt_open_file(h, universal_arg, "key");
    return 1;
  }
  return 0;
}


/* ---------- M7-T14 command handlers/table/dispatch ---------- */

/* Todo 159 Bred Cmd.universal/setUniversal equivalent. C-u multiplies the
 * armed argument by 4 (1 -> 4 -> 16 ...); the next non-universal command
 * consumes it and resets to 1, while consecutive universal argument commands
 * keep multiplying. Bounded against overflow (predicate is u == 4). */
void host_universal_reset(Host *h) {
  if (!h)
    return;
  h->host_universal_arg = 1;
  h->host_universal_chain = 0;
}

int host_universal_current(const Host *h) {
  if (!h || h->host_universal_arg <= 0)
    return 1;
  return h->host_universal_arg;
}

int host_universal_take(Host *h, const char *command) {
  int u;
  int is_univ;

  if (!h)
    return 1;
  is_univ = command && strcmp(command, "universal argument") == 0;
  u = host_universal_current(h);
  if (is_univ) {
    if (h->host_universal_chain <= 0) {
      h->host_universal_arg = 1;
      h->host_universal_chain = 0;
    }
    return u;
  }
  h->host_universal_arg = 1;
  h->host_universal_chain = 0;
  return u;
}

void host_universal_press(Host *h, const char *source) {
  int arg;

  if (!h)
    return;
  arg = host_universal_current(h);
  if (h->host_universal_chain <= 0)
    arg = 1;
  if (arg <= (1 << 28))
    arg *= 4;
  else
    arg = 1 << 30;
  h->host_universal_arg = arg;
  if (h->host_universal_chain < 64)
    h->host_universal_chain++;
  printf("info host_universal action=press arg=%d chain=%d source=%s "
         "command=\"universal argument\"\n",
         h->host_universal_arg, h->host_universal_chain,
         source && source[0] ? source : "command");
  fflush(stdout);
}

static HostCmdResult host_cmd_universal_argument(Host *h, const char *arg) {
  (void)arg;
  host_universal_press(h, host_action_source(h, "command"));
  return HOST_CMD_OK;
}

int host_send_service_key_arg(Host *h, const char *seq, int u) {
  char esc[512];
  char ev[1200];

  if (!h->svc || !seq)
    return 0;
  if (json_escape_string(seq, esc, sizeof(esc)) != 0)
    return 0;
  if (u > 1)
    snprintf(ev, sizeof(ev), "[\"key\",\"%s\",%d]", esc, u);
  else
    snprintf(ev, sizeof(ev), "[\"key\",\"%s\"]", esc);
  return host_send_apply_json(h, ev);
}

int host_send_service_key(Host *h, const char *seq) {
  int u = h && h->host_key_universal_arg > 1 ? h->host_key_universal_arg : 1;

  return host_send_service_key_arg(h, seq, u);
}


static int host_command_service_editable(Host *h) {
  return h->svc && host_entry_is_text_editable(host_focused_entry(h));
}


static HostCmdResult host_cmd_save(Host *h, const char *arg) {
  const ServiceViewEntry *fe;
  (void)arg;
  /* Todo 162: a focused host special/utility buffer is not an editable target
   * even when it overlays an editable service view or core buffer. */
  if (host_special_on_active_pane(h) || host_utility_on_active_pane(h))
    return HOST_CMD_CONTEXT;
  if (h->svc) {
    const char *source;
    char titlebuf[256];
    char viewbuf[160];

    if (!host_command_service_editable(h))
      return HOST_CMD_CONTEXT;
    fe = host_focused_entry(h);
    if (host_entry_is_output(fe)) {
      source = h->host_active_source[0] ? h->host_active_source : "command";
      log_escape_text(fe->title ? fe->title : "", titlebuf, sizeof(titlebuf));
      log_escape_text(fe->id ? fe->id : "", viewbuf, sizeof(viewbuf));
      printf("info host_save_action source=%s action=request overwrite=0 "
             "path=\"%s\" view=%s ok=0 response_ok=0 "
             "response_code=not_file_buffer active_title=\"%s\" "
             "modified=0 modified_on_disk=0 no_mutation=1\n",
             source, titlebuf, viewbuf, titlebuf);
      fflush(stdout);
      host_yell(h, source, "Output buffer is not a file");
      return HOST_CMD_NOOP;
    }
    source = h->host_active_source[0] ? h->host_active_source : "command";
    return host_send_save_request(h, source, 0, NULL) ? HOST_CMD_OK
                                                       : HOST_CMD_FAILED;
  }
  if (!h->core || slice_current_index(h->core) < 0)
    return HOST_CMD_CONTEXT;
  return host_apply_command(h, "save", NULL) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_save_as(Host *h, const char *arg) {
  const ServiceViewEntry *fe;
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_command_service_editable(h))
    return HOST_CMD_CONTEXT;
  fe = host_focused_entry(h);
  if (host_entry_is_output(fe)) {
    const char *source =
        h->host_active_source[0] ? h->host_active_source : "command";
    char viewbuf[160];

    log_escape_text(fe->id ? fe->id : "", viewbuf, sizeof(viewbuf));
    printf("info host_save_as_action action=open source=%s ok=0 view=%s "
           "reason=not_file_buffer no_mutation=1\n",
           source, viewbuf);
    fflush(stdout);
    host_yell(h, source, "Output buffer is not a file");
    return HOST_CMD_NOOP;
  }
  return host_open_save_as_prompt(h) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_revert_buffer(Host *h, const char *arg) {
  const ServiceViewEntry *fe;
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  fe = host_focused_entry(h);
  if (host_entry_is_markdown(fe))
    return host_markdown_reload(h, "command") ? HOST_CMD_OK : HOST_CMD_FAILED;
  if (!host_command_service_editable(h))
    return HOST_CMD_CONTEXT;
  if (host_entry_is_output(fe)) {
    const char *source =
        h->host_active_source[0] ? h->host_active_source : "command";
    char viewbuf[160];

    log_escape_text(fe->id ? fe->id : "", viewbuf, sizeof(viewbuf));
    printf("info host_revert_action action=open source=%s ok=0 view=%s "
           "reason=not_file_buffer no_mutation=1\n", source, viewbuf);
    fflush(stdout);
    host_yell(h, source, "Output buffer is not a file");
    return HOST_CMD_NOOP;
  }
  return host_service_revert_action(h, "command") ? HOST_CMD_OK
                                                  : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_open_file(Host *h, const char *arg) {
  (void)arg;
  if (h->svc) {
    int u = h->host_active_universal_arg;
    const char *source =
        strcmp(h->host_active_source, "key") == 0 ? "key" : "command";

    (void)host_prompt_open_file(h, u, source);
    return HOST_CMD_OK;
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  return host_apply_command(h, "prompt-open", NULL) ? HOST_CMD_OK
                                                     : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_open_recent(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_open_recent_prompt(h) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_parent(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_service_parent_action(h) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_split(Host *h, const char *arg) {
  char fields[256];

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  snprintf(fields, sizeof(fields),
           "\"action\":\"split\",\"orientation\":\"%s\"", arg ? arg : "horizontal");
  return host_send_window_request(h, "pane", fields) ? HOST_CMD_OK
                                                      : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_pane_action(Host *h, const char *arg) {
  char fields[128];

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (arg && strcmp(arg, "max") == 0)
    (void)host_assist_close_for_pane_max(h, host_action_source(h, "command"));
  snprintf(fields, sizeof(fields), "\"action\":\"%s\"", arg ? arg : "");
  return host_send_window_request(h, "pane", fields) ? HOST_CMD_OK
                                                      : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_pane_next(Host *h, const char *arg) {
  const ServiceView *v;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  v = service_client_view(h->svc);
  if (v->n_panes <= 1)
    return HOST_CMD_NOOP;
  return host_service_pane_next_action(h) ? HOST_CMD_OK : HOST_CMD_FAILED;
}



/* Shared close-buffer entry execution (normal close-buffer semantics: dirty
 * inline close-buffer prompt, service close-buffer request, safe target log).
 * Used by the `close buffer` command and the per-pane modeline close-x. */
static int host_close_buffer_entry_exec(Host *h, const ServiceViewEntry *e,
                                        const char *source, const char *action) {
  const char *raw;
  char safe[256];
  char view_id[160];
  int file_backed;

  view_id[0] = '\0';
  if (e && e->id && e->id[0])
    snprintf(view_id, sizeof(view_id), "%s", e->id);
  if (!h || !e || !view_id[0]) {
    host_close_buffer_result_log(h, "close", source, action, "none",
                                 view_id, "", 0, 0, "no_target", 1);
    return 0;
  }
  if (host_entry_is_markdown(e) && e->markdown.source_path &&
      e->markdown.source_path[0])
    raw = e->markdown.source_path;
  else if (host_entry_is_dir(e))
    raw = e->title ? e->title
                   : (e->listing_path && e->listing_path[0] ? e->listing_path
                                                             : "Dir");
  else
    raw = (e->buffer_name && e->buffer_name[0]) ? e->buffer_name
                                                : (e->title ? e->title : "");
  host_close_buffer_safe_target(raw, safe, sizeof(safe));
  file_backed = host_entry_is_file_backed(e);
  if (file_backed && e->modified) {
    host_close_buffer_prompt_open(h, safe, view_id);
    host_close_buffer_result_log(h, "prompt", source, "prompt", "", view_id,
                                 safe, 1, 0, "", 1);
    printf("info host_prompt_result kind=close-buffer action=prompt "
           "choice=none ok=1 result=awaiting_choice view=%s path=\"%s\" "
           "no_mutation=1\n",
           view_id, safe);
    fflush(stdout);
    return 1;
  }
  if (host_close_buffer_send(h, view_id, safe, source, action, "none"))
    return 1;
  return 0;
}


static const char *host_close_special_kind_name(int kind) {
  switch (kind) {
  case HOST_SPECIAL_VIEW_BUFFERS:
    return "buffers";
  case HOST_SPECIAL_VIEW_DESCRIBE:
    return "describe";
  case HOST_SPECIAL_VIEW_ABOUT:
    return "about";
  case HOST_SPECIAL_VIEW_DESCRIBE_COMMAND:
    return "describe-command";
  case HOST_SPECIAL_VIEW_DESCRIBE_BINDINGS:
    return "describe-bindings";
  case HOST_SPECIAL_VIEW_OPTIONS:
    return "options";
  case HOST_SPECIAL_VIEW_MAN:
    return "man";
  case HOST_SPECIAL_VIEW_MESSAGES:
    return "messages";
  case HOST_SPECIAL_VIEW_ATTENTION:
    return "attention";
  case HOST_SPECIAL_VIEW_VC:
    return "vc";
  case HOST_SPECIAL_VIEW_SAMPLES:
    return "samples";
  case HOST_SPECIAL_VIEW_TEST_BUF:
    return "test-buf";
  default:
    return "special";
  }
}


/* Close the host-local prompt overlay or special/builtin buffer, if one is
 * focused: shared by C-x k and the `close buffer` command so key/profile/
 * command/script paths all dismiss prompts and built-in views consistently
 * (normal prompt cancel logs; service-backed builtins run normal close-buffer
 * semantics through host_builtin_close_ui). Returns 1 when a UI target was
 * closed, 0 when the focused buffer is a service/core buffer handled by the
 * service close-buffer path. */
int host_close_buffer_ui_target(Host *h, const char *source,
                                       const char *action) {
  int kind;

  if (!h)
    return 0;
  if (h->host_prompt_active) {
    if (!host_prompt_is_yesno(h->host_prompt_kind) &&
        !host_quit_kind(h->host_prompt_kind)) {
      char pkind[96];
      const ServiceView *cv = h->svc ? service_client_view(h->svc) : NULL;
      const ServiceViewEntry *ce = NULL;
      char view_id[160];
      char safe[256];

      snprintf(pkind, sizeof(pkind), "%s",
               h->host_prompt_kind[0] ? h->host_prompt_kind : "prompt");
      view_id[0] = '\0';
      safe[0] = '\0';
      if (h->host_prompt_owner[0])
        snprintf(view_id, sizeof(view_id), "%s", h->host_prompt_owner);
      if (!view_id[0] && h->host_prompt_view[0])
        snprintf(view_id, sizeof(view_id), "%s", h->host_prompt_view);
      if (cv && view_id[0])
        ce = service_view_find_entry(cv, view_id);
      if (!view_id[0] && cv) {
        ce = service_active_entry(cv);
        if (ce && ce->id && ce->id[0])
          snprintf(view_id, sizeof(view_id), "%s", ce->id);
      }
      if (ce)
        host_close_buffer_safe_target(
            ce->title && ce->title[0] ? ce->title : "", safe, sizeof(safe));
      /* A prompt is part of its owner buffer: C-x k closes that buffer and
       * takes the prompt with it, just like closing any other buffer. */
      host_prompt_clear(h, "cancel");
      if (h->svc && view_id[0]) {
        (void)host_close_buffer_send(h, view_id, safe, source, action, "none");
        return 1;
      }
      if (!h->svc && h->core) {
        host_close_buffer_result_log(h, "close", source, action, "none",
                                     "core", "core", 0, 0,
                                     "not_closable", 1);
        return 0;
      }
      (void)pkind;
      h->redraw_needed = 1;
      return 1;
    }
    {
      char pkind[96];

      snprintf(pkind, sizeof(pkind), "%s",
               h->host_prompt_kind[0] ? h->host_prompt_kind : "prompt");
      host_close_buffer_result_log(h, "close", source, action, "none",
                                   "prompt", pkind, 1, 1,
                                   "closed_prompt", 0);
      host_prompt_clear(h, "cancel");
      h->redraw_needed = 1;
      return 1;
    }
  }
  if (host_utility_on_active_pane(h)) {
    const char *ukind =
        host_utility_kind_name(host_utility_active_kind(h));

    host_close_buffer_result_log(h, "close", source, action, "none", "special",
                                 ukind, 1, 1, "closed_special", 0);
    host_utility_close_active(h, source, action);
    h->redraw_needed = 1;
    return 1;
  }
  if (!host_special_on_active_pane(h))
    return 0;
  kind = h->svc ? host_special_focused_builtin_kind(h) : h->special.kind;
  if (kind == HOST_SPECIAL_VIEW_NONE)
    kind = h->special.kind;
  host_close_buffer_result_log(h, "close", source, action, "none", "special",
                               host_close_special_kind_name(kind), 1, 1,
                               "closed_special", 0);
  if (h->svc && kind != HOST_SPECIAL_VIEW_NONE)
    host_builtin_close_ui(h, kind, source, action);
  else
    host_special_close_ui(h, source, action);
  h->redraw_needed = 1;
  return 1;
}


/* Per-pane top-line close-x request: invokes normal close buffer semantics
 * for the targeted pane's buffer/view (never direct host state deletion or
 * close-tab), including host-special built-in close fallback and dirty
 * close-buffer prompts. */
int host_modeline_close_request(Host *h, int pane_index, const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  const ServiceViewEntry *e;
  int bkind;

  if (!h)
    return 0;
  source = source && source[0] ? source : "pointer";
  if (!h->svc) {
    if (host_utility_on_active_pane(h)) {
      const char *ukind =
        host_utility_kind_name(host_utility_active_kind(h));

      host_close_buffer_result_log(h, "close", source, "close", "none",
                                   "special", ukind, 1, 1, "closed_special",
                                   0);
      host_utility_close_active(h, source, "close");
      h->redraw_needed = 1;
      return 1;
    }
    if (host_special_on_active_pane(h)) {
      int kind = h->special.kind;

      host_close_buffer_result_log(
          h, "close", source, "close", "none", "special",
          host_close_special_kind_name(kind), 1, 1, "closed_special", 0);
      host_special_close_ui(h, source, "close");
      h->redraw_needed = 1;
      return 1;
    }
    host_close_buffer_result_log(h, "close", source, "close", "none", "core",
                                 "core", 0, 0, "not_closable", 1);
    return 0;
  }
  v = service_client_view(h->svc);
  if (!v) {
    host_close_buffer_result_log(h, "close", source, "close", "none", "", "",
                                 0, 0, "no_target", 1);
    return 0;
  }
  if (pane_index >= 0 && pane_index < v->n_panes) {
    p = &v->panes[pane_index];
    e = p->view ? service_view_find_entry(v, p->view) : NULL;
    if (host_utility_view_visible_on_pane(h, p)) {
      const char *ukind =
        host_utility_kind_name(host_utility_active_kind(h));

      host_close_buffer_result_log(h, "close", source, "close", "none",
                                   "special", ukind, 1, 1, "closed_special",
                                   0);
      host_utility_close_for_pane(h, p, source, "close");
      h->redraw_needed = 1;
      return 1;
    }
    bkind = host_special_pane_builtin_kind(h, p);
    if (bkind != HOST_SPECIAL_VIEW_NONE) {
      host_close_buffer_result_log(
          h, "close", source, "close", "none", "special",
          host_close_special_kind_name(bkind), 1, 1, "closed_special", 0);
      host_builtin_close_ui(h, bkind, source, "close");
      h->redraw_needed = 1;
      return 1;
    }
    if (e && e->id && e->id[0])
      return host_close_buffer_entry_exec(h, e, source, "close");
    if (p->view && p->view[0]) {
      char view_id[160];
      int ok;

      snprintf(view_id, sizeof(view_id), "%s", p->view);
      ok = host_close_buffer_send(h, view_id, "", source, "close", "none");
      if (ok)
        h->redraw_needed = 1;
      return ok;
    }
    host_close_buffer_result_log(h, "close", source, "close", "none", "", "",
                                 0, 0, "no_target", 1);
    return 0;
  }
  if (v->n_panes == 0) {
    if (host_utility_on_active_pane(h)) {
      const char *ukind =
        host_utility_kind_name(host_utility_active_kind(h));

      host_close_buffer_result_log(h, "close", source, "close", "none",
                                   "special", ukind, 1, 1, "closed_special",
                                   0);
      host_utility_close_active(h, source, "close");
      h->redraw_needed = 1;
      return 1;
    }
    e = service_active_entry(v);
    if (e && e->id && e->id[0])
      return host_close_buffer_entry_exec(h, e, source, "close");
    if (v->focus && v->focus[0]) {
      char view_id[160];
      int ok;

      snprintf(view_id, sizeof(view_id), "%s", v->focus);
      ok = host_close_buffer_send(h, view_id, "", source, "close", "none");
      if (ok)
        h->redraw_needed = 1;
      return ok;
    }
    if (v->active_view && v->active_view[0]) {
      char view_id[160];
      int ok;

      snprintf(view_id, sizeof(view_id), "%s", v->active_view);
      ok = host_close_buffer_send(h, view_id, "", source, "close", "none");
      if (ok)
        h->redraw_needed = 1;
      return ok;
    }
  }
  host_close_buffer_result_log(h, "close", source, "close", "none", "", "", 0,
                               0, "no_target", 1);
  return 0;
}


/* Trich `close buffer`: remove the active buffer (and all its views), not
 * just its tab, on every surface: editable (clean/scratch/dirty), Dir,
 * Markdown, Code/external sessions, shell/compile output, top/processes,
 * persistent builtins, and host-local prompts/special views. Dirty
 * file-backed buffers open the inline y/n confirm (`close-buffer`); y saves
 * the target then closes only if the save succeeds, n discards+closes,
 * Esc/C-g cancels. Clean, scratch, Dir, Code, output, processes and builtins
 * close directly via the service close-buffer contract. Area/window tabs were
 * removed entirely (todo 157); use the buffer ring and pane splits instead. */
static HostCmdResult host_cmd_close_buffer(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const ServiceView *v;
  const char *source;
  char view_id[160];

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  source = h->host_active_source[0] ? h->host_active_source : "command";
  if (host_close_buffer_ui_target(h, source, "direct"))
    return HOST_CMD_OK;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (e && e->id && e->id[0]) {
    if (host_close_buffer_entry_exec(h, e, source, "direct"))
      return HOST_CMD_OK;
    return HOST_CMD_FAILED;
  }
  view_id[0] = '\0';
  v = service_client_view(h->svc);
  if (v && v->focus && v->focus[0])
    snprintf(view_id, sizeof(view_id), "%s", v->focus);
  else if (v && v->active_view && v->active_view[0])
    snprintf(view_id, sizeof(view_id), "%s", v->active_view);
  else if (v && v->n_panes > 0) {
    const ServicePane *ap = service_active_pane(v);

    if (ap && ap->view && ap->view[0])
      snprintf(view_id, sizeof(view_id), "%s", ap->view);
  }
  if (view_id[0]) {
    if (host_close_buffer_send(h, view_id, "", source, "direct", "none"))
      return HOST_CMD_OK;
    return HOST_CMD_FAILED;
  }
  host_close_buffer_result_log(h, "direct", source, "close", "", "", "", 0, 0,
                               "no_target", 1);
  return HOST_CMD_CONTEXT;
}



static HostCmdResult host_cmd_history(Host *h, const char *arg) {
  char fields[128];

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  snprintf(fields, sizeof(fields), "\"action\":\"%s\"", arg ? arg : "back");
  return host_send_window_request(h, "history", fields) ? HOST_CMD_OK
                                                        : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_attention_cycle(Host *h, const char *arg) {
  char fields[128];
  const ServiceView *v;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  v = service_client_view(h->svc);
  if ((!arg || strcmp(arg, "next") == 0) && (!v || v->n_attention <= 0))
    return host_attention_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
  snprintf(fields, sizeof(fields), "\"action\":\"%s\"", arg ? arg : "next");
  return host_send_window_request(h, "attention", fields) ? HOST_CMD_OK
                                                          : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_attention_show(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_attention_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_session_cycle(Host *h, const char *arg) {
  int dir = arg && strcmp(arg, "prev") == 0 ? -1 : 1;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_session_cycle(h, dir, dir > 0 ? "next" : "prev")
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_session_picker(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_open_session_picker(h) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static int host_code_question_home_dir(char *out, size_t cap) {
  const char *home = getenv("HOME");
  size_t n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!home || home[0] != '/' || host_file_path_has_control(home))
    return 0;
  snprintf(out, cap, "%s", home);
  n = strlen(out);
  while (n > 1 && out[n - 1] == '/')
    out[--n] = '\0';
  if (n + 15 >= cap)
    return 0;
  memcpy(out + n, "/tmp/question", 14);
  return 1;
}

static int host_code_question_mkdir_p(const char *path) {
  char tmp[4096];
  size_t len;
  char *p;

  if (!path || !path[0] || strlen(path) >= sizeof(tmp))
    return 0;
  snprintf(tmp, sizeof(tmp), "%s", path);
  len = strlen(tmp);
  while (len > 1 && tmp[len - 1] == '/')
    tmp[--len] = '\0';
  for (p = tmp + 1;; p++) {
    if (*p == '/' || *p == '\0') {
      char sep = *p;
      struct stat st;

      *p = '\0';
      if (mkdir(tmp, 0777) != 0 && errno != EEXIST)
        return 0;
      if (stat(tmp, &st) != 0 || !S_ISDIR(st.st_mode))
        return 0;
      *p = sep;
      if (sep == '\0')
        break;
    }
  }
  return 1;
}

static const ServiceViewEntry *host_find_code_question_entry(
    Host *h, const char *work_abs) {
  const ServiceView *v;
  int i;
  int pass;

  if (!h || !h->svc || !work_abs || !work_abs[0])
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  for (pass = 0; pass < 2; pass++) {
    for (i = 0; i < v->n_entries; i++) {
      const ServiceViewEntry *e = &v->entries[i];
      int is_session = host_entry_is_code(e) && e->session_id &&
                       e->session_id[0];
      int is_draft = host_entry_is_code_new(e);

      if (pass == 0 && !is_session)
        continue;
      if (pass == 1 && !is_draft)
        continue;
      if (host_code_entry_matches_work(h, e, work_abs))
        return e;
    }
  }
  return NULL;
}

/* Bred `code question`: create ~/tmp/question and open/reuse its Code buffer.
 * The draft opens the shared code-new prompt bound to that directory; an
 * existing Code session or draft for the directory is focused instead. */
static HostCmdResult host_cmd_code_question(Host *h, const char *arg) {
  char dir[4096];
  char view[96];
  char esc[256];
  char fields[384];
  const ServiceViewEntry *e;
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_code_question_home_dir(dir, sizeof(dir))) {
    printf("info code_question action=home_abs ok=0 source=%s no_mutation=1\n",
           src ? src : "command");
    fflush(stdout);
    host_yell(h, src, "code question: HOME must be an absolute path");
    return HOST_CMD_FAILED;
  }
  if (!host_code_question_mkdir_p(dir)) {
    printf("info code_question action=mkdir ok=0 source=%s no_mutation=1\n",
           src ? src : "command");
    fflush(stdout);
    host_yell(h, src, "code question: cannot create question directory");
    return HOST_CMD_FAILED;
  }
  e = host_find_code_question_entry(h, dir);
  if (e) {
    snprintf(view, sizeof(view), "%s", e->id ? e->id : "");
    if (!view[0] || json_escape_string(view, esc, sizeof(esc)) != 0)
      return HOST_CMD_FAILED;
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
    if (!host_send_window_request(h, "focus", fields) ||
        !service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
    printf("info code_question action=focus ok=1 source=%s view=%s "
           "no_mutation=0\n", src ? src : "command", view);
    fflush(stdout);
    host_say(h, "command", "Switched to Code buffer");
    return HOST_CMD_OK;
  }
  if (!host_open_code_new_prompt_in(h, "command", "", dir)) {
    printf("info code_question action=open ok=0 source=%s no_mutation=1\n",
           src ? src : "command");
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  printf("info code_question action=open ok=1 source=%s no_mutation=0\n",
         src ? src : "command");
  fflush(stdout);
  return HOST_CMD_OK;
}

/* Trich `code`: focus an existing Code view for the active buffer's
 * canonical cwd directly. When no Code view exists and the service offers
 * per-buffer containers, open the same code-new prompt as Bred's fresh Code
 * buffer so the mount checklist is shown before creating the session; on
 * static/non-container services create directly with default title/agent.
 * `new code session` (N in an existing Code or Dir buffer) always opens the
 * prompt for an additional session in the active directory. Failures surface
 * as Yell (via host_send_window_request) and leave the existing pane/view
 * untouched. */
static HostCmdResult host_cmd_code(Host *h, const char *arg) {
  char session[160];
  char view[96];
  char esc[256];
  char fields[8192];
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_find_code_entry(h, NULL, session, sizeof(session), view,
                           sizeof(view));
  if (e) {
    if (!view[0] || json_escape_string(view, esc, sizeof(esc)) != 0)
      return HOST_CMD_FAILED;
    snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
    if (!host_send_window_request(h, "focus", fields))
      return HOST_CMD_FAILED;
    if (!service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
    host_say(h, "command", "Switched to Code buffer");
    return HOST_CMD_OK;
  }
  if (service_client_has_offered(h->svc, "code-containers"))
    return host_open_code_new_prompt(h, "command", "") ? HOST_CMD_OK
                                                      : HOST_CMD_FAILED;
  {
    char extra[1024];
    char esc_a[256];
    char work[1024];
    char esc_w[2100];
    int have_work;

    have_work = host_code_active_work_abs(h, work, sizeof(work));
    if (have_work && json_escape_string(work, esc_w, sizeof(esc_w)) != 0)
      return HOST_CMD_FAILED;
    host_code_new_session_extra(h, extra, sizeof(extra));
    if (json_escape_string(host_code_new_session_agent(h), esc_a,
                           sizeof(esc_a)) != 0)
      return HOST_CMD_FAILED;
    if (have_work)
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"agent\":\"%s\"%s,\"work\":\"%s\"",
               esc_a, extra, esc_w);
    else
      snprintf(fields, sizeof(fields),
               "\"action\":\"create\",\"agent\":\"%s\"%s", esc_a, extra);
  }
  if (!host_send_window_request(h, "code-session", fields))
    return HOST_CMD_FAILED;
  if (!service_client_last_ok(h->svc))
    return HOST_CMD_FAILED;
  host_say(h, "command", "Created Code session");
  {
    const ServiceView *sv = service_client_view(h->svc);
    const ServiceViewEntry *ae = sv ? service_active_entry(sv) : NULL;

    if (ae && host_entry_is_code(ae))
      (void)host_code_set_thinking_for_entry(h, ae,
                                             h->code_default_thinking_mode,
                                             "create");
  }
  host_code_initial_prompt(h);
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_code_new(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_open_code_new_prompt(h, "command", "") ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_code_prompt(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_service_code_prompt_action(h, arg && strcmp(arg, "steer") == 0)
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static const char *host_code_thinking_mode_name(int mode) {
  if (mode == 1)
    return "full";
  if (mode == 2)
    return "zen";
  return "mid";
}

static int host_code_thinking_mode_from_name(const char *name) {
  if (name && strcmp(name, "full") == 0)
    return 1;
  if (name && strcmp(name, "zen") == 0)
    return 2;
  return 0;
}

static int host_code_thinking_find(const Host *h, const char *view) {
  int i;

  if (!h || !view || !view[0])
    return -1;
  for (i = 0; i < h->code_thinking_count; i++) {
    if (strcmp(h->code_thinking[i].view, view) == 0)
      return i;
  }
  return -1;
}

static void host_code_thinking_set(Host *h, const char *view, int mode) {
  int i;

  if (!h || !view || !view[0])
    return;
  i = host_code_thinking_find(h, view);
  if (i >= 0) {
    h->code_thinking[i].mode = mode;
    return;
  }
  if (h->code_thinking_count < HOST_CODE_THINKING_CAP) {
    i = h->code_thinking_count++;
  }
  else {
    i = 0;
  }
  snprintf(h->code_thinking[i].view,
           sizeof(h->code_thinking[i].view), "%s", view);
  h->code_thinking[i].mode = mode;
}

int host_code_thinking_mode_for_entry(const Host *h,
                                      const ServiceViewEntry *e) {
  int i;

  if (!e)
    return 0;
  if (e->id && e->id[0]) {
    i = host_code_thinking_find(h, e->id);
    if (i >= 0)
      return h->code_thinking[i].mode;
  }
  /* Seed from the service view (restored/persisted mode); a new Code buffer
   * without a service mode starts from the configured code.thinking default
   * (Bred default mid). */
  return (e->thinking && e->thinking[0])
             ? host_code_thinking_mode_from_name(e->thinking)
             : (h ? h->code_default_thinking_mode : 0);
}

static void host_code_thinking_prune(Host *h, const ServiceView *v) {
  int i;
  int n = 0;

  if (!h || !v)
    return;
  for (i = 0; i < h->code_thinking_count; i++) {
    const ServiceViewEntry *e =
        service_view_find_entry(v, h->code_thinking[i].view);

    if (!host_entry_is_code(e))
      continue;
    if (n != i)
      h->code_thinking[n] = h->code_thinking[i];
    n++;
  }
  h->code_thinking_count = n;
}

static int host_code_thinking_ensure(Host *h, const ServiceViewEntry *e) {
  int i;
  int mode;

  if (!h || !e)
    return 0;
  mode = (e->thinking && e->thinking[0])
             ? host_code_thinking_mode_from_name(e->thinking)
             : h->code_default_thinking_mode;
  if (e->id && e->id[0]) {
    i = host_code_thinking_find(h, e->id);
    if (i >= 0)
      return h->code_thinking[i].mode;
    host_code_thinking_set(h, e->id, mode);
  }
  return mode;
}

static int host_code_thinking_fields(const ServiceViewEntry *e, int mode,
                                     char *fields, size_t cap) {
  char esc_s[320];
  char esc_v[160];

  if (!e || !e->session_id || !e->session_id[0] || !fields || cap == 0)
    return 0;
  if (json_escape_string(e->session_id, esc_s, sizeof(esc_s)) != 0)
    return 0;
  if (json_escape_string(e->id ? e->id : "", esc_v, sizeof(esc_v)) != 0)
    return 0;
  if ((size_t)snprintf(fields, cap,
                       "\"action\":\"thinking\",\"session\":\"%s\","
                       "\"view\":\"%s\",\"mode\":\"%s\"",
                       esc_s, esc_v, host_code_thinking_mode_name(mode)) >= cap)
    return 0;
  return 1;
}

void host_code_thinking_sync(Host *h) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const char *want;
  const char *have;
  char fields[1024];
  int mode;

  if (!h || !h->svc || !host_input_async_enabled(h))
    return;
  v = service_client_view(h->svc);
  if (!v)
    return;
  host_code_thinking_prune(h, v);
  e = service_active_entry(v);
  if (!e || !host_entry_is_code(e) || !e->session_id || !e->session_id[0])
    return;
  mode = host_code_thinking_ensure(h, e);
  want = host_code_thinking_mode_name(mode);
  have = e->thinking && e->thinking[0] ? e->thinking : "full";
  if (strcmp(have, want) == 0) {
    if (e->id &&
        strcmp(h->code_thinking_sync_view, e->id) == 0)
      h->code_thinking_sync_view[0] = '\0';
    return;
  }
  if (e->id && strcmp(h->code_thinking_sync_view, e->id) == 0 &&
      h->code_thinking_sync_mode == mode)
    return;
  if (!host_code_thinking_fields(e, mode, fields, sizeof(fields)))
    return;
  if (host_input_enqueue_window(h, "code-config", fields)) {
    if (e->id)
      snprintf(h->code_thinking_sync_view,
               sizeof(h->code_thinking_sync_view), "%s", e->id);
    h->code_thinking_sync_mode = mode;
  }
}

static void host_code_cycle_thinking_for(Host *h,
                                         const ServiceViewEntry *e,
                                         const char *source) {
  char fields[1024];
  int mode;

  if (!h || !h->svc)
    return;
  mode = e ? host_code_thinking_mode_for_entry(h, e) : 0;
  mode = (mode + 1) % 3;
  if (e && e->id)
    host_code_thinking_set(h, e->id, mode);
  h->code_thinking_sync_view[0] = '\0';
  printf("info host_code_thinking action=cycle mode=%s source=%s\n",
         host_code_thinking_mode_name(mode),
         source ? source : "command");
  fflush(stdout);
  if (e && host_code_thinking_fields(e, mode, fields, sizeof(fields))) {
    if (host_input_async_enabled(h)) {
      int queued = 0;

      if (e->session_id && e->session_id[0]) {
        char esc_s[320];
        char needle[384];

        if (json_escape_string(e->session_id, esc_s, sizeof(esc_s)) == 0 &&
            (size_t)snprintf(needle, sizeof(needle),
                             "\"session\":\"%s\"", esc_s) < sizeof(needle))
          queued = host_input_replace_window(h, "code-config", needle,
                                             fields);
      }
      if (!queued)
        queued = host_input_enqueue_window(h, "code-config", fields);
      if (queued) {
        if (e->id)
          snprintf(h->code_thinking_sync_view,
                   sizeof(h->code_thinking_sync_view), "%s", e->id);
        h->code_thinking_sync_mode = mode;
      }
      else
        (void)host_send_window_request(h, "code-config", fields);
    }
    else
      (void)host_send_window_request(h, "code-config", fields);
  }
  h->redraw_needed = 1;
}

static void host_code_cycle_thinking(Host *h, const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !h->svc)
    return;
  v = service_client_view(h->svc);
  e = service_active_entry(v);
  if (!e || !host_entry_is_code(e))
    e = host_find_code_entry(h, NULL, NULL, 0, NULL, 0);
  host_code_cycle_thinking_for(h, e, source);
}

static HostCmdResult host_cmd_code_thinking(Host *h, const char *arg) {
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  host_code_cycle_thinking(h, source);
  return HOST_CMD_OK;
}

static const char *host_code_ml_control_name(int control) {
  switch (control) {
  case HOST_CODE_ML_DOCKER:
    return "docker";
  case HOST_CODE_ML_AGENT:
    return "agent";
  case HOST_CODE_ML_PLUS:
    return "plus";
  case HOST_CODE_ML_THINKING:
    return "thinking";
  case HOST_CODE_ML_UP:
    return "nav-up";
  case HOST_CODE_ML_DOWN:
    return "nav-down";
  default:
    return "none";
  }
}

static int host_code_modeline_jump(Host *h, const ServiceView *v,
                                   const ServicePane *p,
                                   const ServiceViewEntry *e, int dir) {
  char pane_esc[128];
  char fields[256];
  int cur = p ? p->first_line : 0;
  int rows = p ? host_pane_content_rows(h, p) : 1;
  int total = host_code_row_count(e);
  int max_scroll = total > rows ? total - rows : 0;
  int target = dir < 0 ? 0 : max_scroll;
  int i;

  if (!h || !p || !e)
    return 0;
  if (dir < 0) {
    int best = -1;

    for (i = 0; i < e->n_rows; i++) {
      const ServiceRow *r = &e->rows[i];

      if (r->kind && strcmp(r->kind, "user") == 0 && r->row < cur &&
          r->row > best)
        best = r->row;
    }
    target = best >= 0 ? best : 0;
  }
  else {
    int best = -1;

    for (i = 0; i < e->n_rows; i++) {
      const ServiceRow *r = &e->rows[i];

      if (r->kind && strcmp(r->kind, "user") == 0 && r->row > cur &&
          (best < 0 || r->row < best))
        best = r->row;
    }
    target = best >= 0 ? best : max_scroll;
  }
  if (target < 0)
    target = 0;
  if (target > max_scroll)
    target = max_scroll;
  if (!p->id || json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d",
           pane_esc, target);
  return host_send_window_request(h, "view-scroll", fields) &&
         service_client_last_ok(h->svc);
}

int host_code_modeline_click(Host *h, double lx, double ly,
                             const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const ServicePane *p;
  char pane_buf[128];
  char view_buf[160];
  char ctl_buf[24];
  int idx = -1;
  int control = HOST_CODE_ML_NONE;
  int ok = 1;
  const char *action = "click";
  const char *src = source && source[0] ? source : "pointer";

  if (!h || !h->svc)
    return 0;
  if (!host_code_modeline_hit_at(h, lx, ly, &idx, &control))
    return 0;
  v = service_client_view(h->svc);
  if (!v || idx < 0 || idx >= v->n_panes)
    return 0;
  p = &v->panes[idx];
  e = p->view ? service_view_find_entry(v, p->view) : NULL;
  if (!e || (!host_entry_is_code(e) && !host_entry_is_code_new(e)))
    return 0;
  snprintf(pane_buf, sizeof(pane_buf), "%s", p->id ? p->id : "-");
  snprintf(view_buf, sizeof(view_buf), "%s", e->id ? e->id : "-");
  snprintf(ctl_buf, sizeof(ctl_buf), "%s", host_code_ml_control_name(control));
  if (host_entry_is_code_new(e)) {
    if (control == HOST_CODE_ML_AGENT) {
      action = "agent-picker";
      host_code_picker_open_agent(h, e, src);
      ok = h->host_prompt_active &&
           strcmp(h->host_prompt_kind, "code-agent-picker") == 0;
    }
    else if (control == HOST_CODE_ML_THINKING) {
      char next[16];
      int mode = host_code_new_thinking_mode_for_entry(h, e);

      action = "cycle";
      mode = (mode + 1) % 3;
      snprintf(next, sizeof(next), "%s", host_code_thinking_mode_name(mode));
      ok = host_code_new_update_control(h, e, "thinking", next, src);
      printf("info host_code_thinking action=cycle mode=%s source=%s "
             "view=%s code_new=1\n", next, src, e->id ? e->id : "");
    }
    else {
      return 0;
    }
    printf("info host_code_modeline_click control=%s action=%s pane=%s "
           "view=%s ok=%d source=%s mode=%s\n",
           ctl_buf, action, pane_buf, view_buf, ok, src,
           host_code_thinking_mode_name(
               host_code_new_thinking_mode_for_entry(h, e)));
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  switch (control) {
  case HOST_CODE_ML_DOCKER:
    action = "docker";
    ok = host_docker_open(h, src);
    break;
  case HOST_CODE_ML_AGENT:
    action = "agent-picker";
    host_code_picker_open_agent(h, e, src);
    ok = h->host_prompt_active &&
         strcmp(h->host_prompt_kind, "code-agent-picker") == 0;
    break;
  case HOST_CODE_ML_PLUS:
    action = "prompt";
    ok = host_code_enter_prompt_action(h, src);
    break;
  case HOST_CODE_ML_THINKING:
    action = "cycle";
    host_code_cycle_thinking_for(h, e, src);
    break;
  case HOST_CODE_ML_UP:
    action = "prev-message";
    ok = host_code_modeline_jump(h, v, p, e, -1);
    break;
  case HOST_CODE_ML_DOWN:
    action = "next-message";
    ok = host_code_modeline_jump(h, v, p, e, 1);
    break;
  default:
    return 0;
  }
  printf("info host_code_modeline_click control=%s action=%s pane=%s "
         "view=%s ok=%d source=%s mode=%s\n",
         ctl_buf, action, pane_buf, view_buf, ok, src,
         host_code_thinking_mode_name(
             host_code_thinking_mode_for_entry(h, e)));
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

static HostCmdResult host_cmd_view_message_json(Host *h, const char *arg) {
  char fields[512];
  char esc_view[256];
  int ok = 0;
  int response_ok = 0;
  const char *code = "";
  const char *source = host_action_source(h, "command");
  const ServiceView *v;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!h->context_menu.click_dispatch ||
      !h->context_menu.code_target || !h->context_menu.click_message ||
      !h->context_menu.view[0]) {
    printf("info host_code_message_json action=view-json view=- row=- ok=0 "
           "response_ok=0 code=no_context result=no_context source=%s "
           "context_mismatch=1\n",
           source);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (json_escape_string(h->context_menu.view, esc_view, sizeof(esc_view)) != 0)
    return HOST_CMD_FAILED;
  snprintf(fields, sizeof(fields),
           "\"action\":\"view-json\",\"view\":\"%s\",\"row\":%d",
           esc_view, h->context_menu.click_line);
  ok = host_send_window_request(h, "code-row", fields);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  v = service_client_view(h->svc);
  printf("info host_code_message_json action=view-json view=%s row=%d ok=%d "
         "response_ok=%d code=%s focus=%s source=%s\n",
         esc_view, h->context_menu.click_line, ok, response_ok,
         code && code[0] ? code : "-", v && v->focus ? v->focus : "-",
         source);
  fflush(stdout);
  return ok && response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_copy_message(Host *h, const char *arg) {
  char fields[512];
  char esc_view[256];
  const char *text = "";
  const char *clip_action = "";
  size_t len = 0;
  int ok = 0;
  int response_ok = 0;
  int response_clipboard = 0;
  int copy_ok = 0;
  const char *code = "";
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!h->context_menu.click_dispatch ||
      !h->context_menu.code_target || !h->context_menu.click_message ||
      !h->context_menu.view[0]) {
    printf("info host_code_message_copy action=copy-markdown view=- row=- "
           "ok=0 response_ok=0 copy_ok=0 bytes=0 code=no_context "
           "result=no_context source=%s context_mismatch=1\n",
           source);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (json_escape_string(h->context_menu.view, esc_view, sizeof(esc_view)) != 0)
    return HOST_CMD_FAILED;
  snprintf(fields, sizeof(fields),
           "\"action\":\"copy-markdown\",\"view\":\"%s\",\"row\":%d",
           esc_view, h->context_menu.click_line);
  ok = host_send_window_request(h, "code-row", fields);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  response_clipboard =
      service_client_last_clipboard(h->svc, &text, &len, &clip_action);
  if (ok && response_ok && response_clipboard && len > 0) {
    copy_ok = host_clipboard_prompt_set(h, text, len, "copy-message", source)
                  ? 1 : 0;
    if (copy_ok)
      host_clipboard_prompt_publish_primary(h, text, len, "copy-message");
  }
  printf("info host_code_message_copy action=copy-markdown view=%s row=%d "
         "ok=%d response_ok=%d copy_ok=%d bytes=%zu code=%s source=%s\n",
         esc_view, h->context_menu.click_line, ok && copy_ok ? 1 : 0,
         response_ok, copy_ok, len, code && code[0] ? code : "-", source);
  fflush(stdout);
  if (ok && response_ok && copy_ok) {
    host_say(h, source, "Copied as markdown");
    h->redraw_needed = 1;
    return HOST_CMD_OK;
  }
  if (ok && response_ok && code && strcmp(code, "nothing_to_copy") == 0)
    host_yell(h, source, "Nothing to copy");
  return HOST_CMD_FAILED;
}

int host_code_message_remove_send(Host *h, const char *view,
                                         const char *row_id, int row,
                                         const char *source) {
  char fields[1024];
  char esc_view[256];
  char esc_row[512];
  char rowlog[512];
  char msg[320];
  int ok = 0;
  int response_ok = 0;
  const char *code = "";
  const char *err = "";
  const char *src = source && source[0] ? source : "prompt";

  if (!h || !h->svc)
    return 0;
  if (!view || !view[0] || !row_id || !row_id[0]) {
    printf("info host_code_message_remove action=remove-from-here view=- "
           "row=%d row_id=\"\" ok=0 response_ok=0 code=no_context "
           "result=no_context source=%s context_mismatch=1 no_mutation=1\n",
           row, src);
    fflush(stdout);
    return 0;
  }
  log_escape_text_limit(row_id, rowlog, sizeof(rowlog), 200);
  if (json_escape_string(view, esc_view, sizeof(esc_view)) != 0 ||
      json_escape_string(row_id, esc_row, sizeof(esc_row)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"remove-from-here\",\"view\":\"%s\",\"row\":%d,"
           "\"row_id\":\"%s\"",
           esc_view, row, esc_row);
  ok = host_send_window_request(h, "code-row", fields);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  printf("info host_code_message_remove action=remove-from-here view=%s "
         "row=%d row_id=\"%s\" ok=%d response_ok=%d code=%s source=%s\n",
         esc_view, row, rowlog, ok && response_ok ? 1 : 0, response_ok,
         code && code[0] ? code : "-", src);
  fflush(stdout);
  h->redraw_needed = 1;
  if (ok && response_ok) {
    host_say(h, src, "Removed");
    return 1;
  }
  if (ok && code && strcmp(code, "agent_busy") == 0) {
    host_yell(h, src, "Agent is busy");
    return 0;
  }
  err = service_client_last_error(h->svc);
  snprintf(msg, sizeof(msg), "Remove failed: %s",
           err && err[0] ? err : "request failed");
  host_yell(h, src, msg);
  return 0;
}

static HostCmdResult host_cmd_remove_from_here(Host *h, const char *arg) {
  char view[160];
  char row_id[256];
  char esc_view[256];
  char rowlog[512];
  int row;
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const char *source = host_action_source(h, "command");
  int busy;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!h->context_menu.click_dispatch ||
      !h->context_menu.code_target || !h->context_menu.click_message ||
      !h->context_menu.click_user_message ||
      !h->context_menu.view[0] || !h->context_menu.click_row_id[0]) {
    printf("info host_code_message_remove action=remove-from-here view=- "
           "row=- row_id=\"\" ok=0 response_ok=0 code=no_context "
           "result=no_context source=%s context_mismatch=1 no_mutation=1\n",
           source);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  snprintf(view, sizeof(view), "%s", h->context_menu.view);
  snprintf(row_id, sizeof(row_id), "%s", h->context_menu.click_row_id);
  row = h->context_menu.click_line;
  v = service_client_view(h->svc);
  ae = v ? service_view_find_entry(v, view) : NULL;
  busy = ae && ((ae->status &&
                 (strcmp(ae->status, "busy") == 0 ||
                  strcmp(ae->status, "running") == 0)) ||
                ae->prompt_active);
  if (json_escape_string(view, esc_view, sizeof(esc_view)) != 0)
    return HOST_CMD_FAILED;
  log_escape_text_limit(row_id, rowlog, sizeof(rowlog), 200);
  if (busy) {
    printf("info host_code_message_remove action=remove-from-here view=%s "
           "row=%d row_id=\"%s\" ok=0 response_ok=0 code=agent_busy "
           "result=busy source=%s no_mutation=1\n",
           esc_view, row, rowlog, source);
    fflush(stdout);
    host_yell(h, source, "Agent is busy");
    return HOST_CMD_NOOP;
  }
  host_prompt_open(h, "code-remove-confirm", "", view, "", "");
  snprintf(h->host_code_remove_view, sizeof(h->host_code_remove_view), "%s",
           view);
  snprintf(h->host_code_remove_row_id, sizeof(h->host_code_remove_row_id),
           "%s", row_id);
  h->host_code_remove_row = row;
  printf("info host_code_remove_confirm kind=code-remove-confirm view=%s "
         "row=%d row_id=\"%s\" ok=1 source=%s\n",
         esc_view, row, rowlog, source);
  fflush(stdout);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_code_interrupt(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_service_code_interrupt_action(h) ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_code_set_agent(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *source = host_action_source(h, "command");
  const char *agent;
  char toggle_agent[32];

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_code_focused_session_entry(h);
  if (!e) {
    printf("info host_code_config action=agent source=%s mode=%s ok=0 "
           "response_ok=0 code=no_session reason=no_session no_mutation=1\n",
           source, host_command_mode_name(h));
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (host_code_entry_subagent_lane(e)) {
    printf("info host_code_config action=agent session=%s source=%s mode=%s "
           "ok=0 response_ok=0 code=subagent_lane reason=subagent_lane "
           "no_mutation=1\n",
           e->session_id, source, host_command_mode_name(h));
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (!arg || !arg[0] || strcmp(arg, "chooser") == 0) {
    host_code_picker_open_agent(h, e, source);
    return h->host_prompt_active &&
                   strcmp(h->host_prompt_kind, "code-agent-picker") == 0
               ? HOST_CMD_OK : HOST_CMD_NOOP;
  }
  if (strcmp(arg, "toggle") == 0) {
    agent = e->agent && strcmp(e->agent, "planner") == 0 ? "build" : "planner";
  }
  else {
    agent = arg;
  }
  snprintf(toggle_agent, sizeof(toggle_agent), "%s", agent);
  return host_code_apply_agent(h, toggle_agent, e->session_id, source)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_code_set_model(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  {
    const ServiceViewEntry *fe = host_focused_entry(h);

    if (fe && host_entry_is_code_new(fe)) {
      host_code_picker_open_model(h, fe, source);
      return h->host_prompt_active &&
                     strcmp(h->host_prompt_kind, "code-model-picker") == 0
                 ? HOST_CMD_OK : HOST_CMD_NOOP;
    }
  }
  e = host_code_focused_session_entry(h);
  if (!e) {
    printf("info host_code_config action=list kind=providers source=%s mode=%s "
           "ok=0 response_ok=0 code=no_session reason=no_session "
           "no_mutation=1\n",
           source, host_command_mode_name(h));
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (host_code_entry_subagent_lane(e)) {
    printf("info host_code_config action=list kind=providers session=%s "
           "source=%s mode=%s ok=0 response_ok=0 code=subagent_lane "
           "reason=subagent_lane no_mutation=1\n",
           e->session_id, source, host_command_mode_name(h));
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  host_code_picker_open_model(h, e, source);
  return h->host_prompt_active &&
                 strcmp(h->host_prompt_kind, "code-model-picker") == 0
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_code_set_global_model(Host *h, const char *arg) {
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_code_picker_open_default_model(h, "global", source);
  return h->host_prompt_active &&
                 strcmp(h->host_prompt_kind, "code-model-picker") == 0 &&
                 strcmp(h->code_picker_save_scope, "global") == 0
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_code_set_global_agent(Host *h, const char *arg) {
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_code_picker_open_default_agent(h, "global", source);
  return h->host_prompt_active &&
                 strcmp(h->host_prompt_kind, "code-agent-picker") == 0 &&
                 strcmp(h->code_picker_save_scope, "global") == 0
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_code_toggle_global_thinking(Host *h,
                                                          const char *arg) {
  const char *source = host_action_source(h, "command");
  int mode;
  const char *name;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  mode = (h->code_default_thinking_mode + 1) % 3;
  name = host_code_thinking_mode_name(mode);
  return host_code_save_default_thinking(h, name, "global", source)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}


/* Run-this-line / run-code / run-region: the service resolves the command text
 * from the focused editable buffer using only line numbers/source (never the
 * command text in window request logs). Extra script line-range arguments are
 * forwarded for buffers/regions where host selection UI is not yet present. */
int host_run_source_send(Host *h, const char *source, int line,
                                int has_line, int col, int has_col,
                                int start_line, int has_start,
                                int end_line, int has_end) {
  char fields[512];
  size_t used;
  int n;
  int ok;
  int response_ok;
  const char *code;
  const ServiceView *nv;

  if (!h || !h->svc || !source || !source[0])
    return 0;
  used = (size_t)snprintf(fields, sizeof(fields),
                          "\"surface\":\"shell\",\"action\":\"run\","
                          "\"command_source\":\"%s\"", source);
  if (used >= sizeof(fields))
    return 0;
  if (has_line) {
    n = snprintf(fields + used, sizeof(fields) - used, ",\"line\":%d", line);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  if (has_col) {
    n = snprintf(fields + used, sizeof(fields) - used, ",\"col\":%d", col);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  if (has_start) {
    n = snprintf(fields + used, sizeof(fields) - used,
                 ",\"start_line\":%d", start_line);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  if (has_end) {
    n = snprintf(fields + used, sizeof(fields) - used, ",\"end_line\":%d",
                 end_line);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  ok = host_send_window_request(h, "shell-run", fields);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  nv = service_client_view(h->svc);
  printf("info host_runline command_source=%s line=%d col=%d start_line=%d "
         "end_line=%d ok=%d response_ok=%d code=%s focus=%s active_view=%s\n",
         source, has_line ? line : -1, has_col ? col : -1,
         has_start ? start_line : -1, has_end ? end_line : -1,
         ok, response_ok, code ? code : "",
         nv && nv->focus ? nv->focus : "",
         nv && nv->active_view ? nv->active_view : "");
  fflush(stdout);
  return ok;
}


static HostCmdResult host_cmd_run_source(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *source = arg && arg[0] ? arg : "line";

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_editable(e))
    return HOST_CMD_CONTEXT;
  if (!host_run_source_send(h, source, 0, 0, 0, 0, 0, 0, 0, 0))
    return HOST_CMD_FAILED;
  return service_client_last_ok(h->svc) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


/* Edit commands (indent/comment/whitespace) go through the service apply
 * command path; the host only owns key mapping and the editable-surface guard,
 * so Code/Dir/read-only surfaces never receive an apply event. */
int host_edit_send(Host *h, const char *command, const char *arg,
                          const char *source, const char *key) {
  const ServiceViewEntry *e;
  const char *code;
  int ok;
  int response_ok;

  if (!h || !h->svc || !command || !command[0])
    return -1;
  e = host_focused_entry(h);
  if (!host_entry_is_text_editable(e)) {
    printf("info edit_command command=\"%s\" source=%s%s%s ok=0 "
           "reason=not_editable no_mutation=1\n",
           command, source ? source : "", key ? " key=" : "",
           key ? key : "");
    fflush(stdout);
    return 0;
  }
  ok = host_apply_command(h, command, arg);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  printf("info edit_command command=\"%s\" source=%s%s%s ok=%d "
         "response_ok=%d code=%s\n",
         command, source ? source : "", key ? " key=" : "", key ? key : "",
         ok, response_ok, code ? code : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return ok ? 0 : -1;
}


static HostCmdResult host_cmd_edit(Host *h, const char *arg) {
  int u = h ? h->host_active_universal_arg : 1;
  const char *apply_arg = NULL;
  char ubuf[32];

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_command_service_editable(h))
    return HOST_CMD_CONTEXT;
  if (!arg || !arg[0])
    return HOST_CMD_CONTEXT;
  if (u > 1) {
    if (strcmp(arg, "comment region") == 0 && u == 4) {
      apply_arg = "uncomment";
    }
    else if (strcmp(arg, "indent rigidly") == 0) {
      int rem = u;

      while (rem > 0) {
        int step = rem > 16 ? 16 : rem;
        int ok;

        snprintf(ubuf, sizeof(ubuf), "%d", step);
        ok = host_apply_command(h, arg, ubuf);
        if (!ok)
          return HOST_CMD_FAILED;
        if (h->svc && !service_client_last_ok(h->svc))
          return HOST_CMD_FAILED;
        rem -= step;
      }
      return HOST_CMD_OK;
    }
    else if (strcmp(arg, "insert /") == 0 && u <= 16) {
      snprintf(ubuf, sizeof(ubuf), "%d", u);
      apply_arg = ubuf;
    }
    else if (strcmp(arg, "insert /") == 0) {
      char *slashes = malloc((size_t)u + 1);
      int i;
      int ok;

      if (!slashes)
        return HOST_CMD_FAILED;
      for (i = 0; i < u; i++)
        slashes[i] = '/';
      slashes[u] = '\0';
      ok = host_apply_command(h, "insert", slashes);
      free(slashes);
      if (!ok)
        return HOST_CMD_FAILED;
      return service_client_last_ok(h->svc) ? HOST_CMD_OK : HOST_CMD_FAILED;
    }
  }
  if (!host_apply_command(h, arg, apply_arg))
    return HOST_CMD_FAILED;
  return service_client_last_ok(h->svc) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static int host_command_editable_context(Host *h) {
  if (!h)
    return 0;
  if (h->svc)
    return host_command_service_editable(h);
  return h->core && slice_current_index(h->core) >= 0;
}


static HostCmdResult host_cmd_edit_both(Host *h, const char *arg) {
  int u = h ? h->host_active_universal_arg : 1;
  int reps = 1;
  int i;

  if (!arg || !arg[0])
    return HOST_CMD_CONTEXT;
  if (!host_command_editable_context(h))
    return HOST_CMD_CONTEXT;
  if (u > 1 &&
      (strcmp(arg, "forward char") == 0 ||
       strcmp(arg, "backward char") == 0 ||
       strcmp(arg, "word forward") == 0 ||
       strcmp(arg, "word backward") == 0))
    reps = u;
  for (i = 0; i < reps; i++) {
    if (!host_apply_command(h, arg, NULL))
      return HOST_CMD_FAILED;
    if (h->svc && !service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
  }
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_line_move(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  int delta = arg && strcmp(arg, "prev") == 0 ? -1 : 1;
  int u = h ? h->host_active_universal_arg : 1;
  int reps = u > 1 ? u : 1;
  const char *cmd = delta > 0 ? "next line" : "previous line";
  const char *src = h ? host_action_source(h, "command") : "command";
  int i;

  if (!h)
    return HOST_CMD_CONTEXT;
  if (h->svc) {
    e = host_focused_entry(h);
    if (e && host_apt_surface(e)) {
      for (i = 0; i < reps; i++) {
        if (!host_apt_move(h, delta, src))
          return HOST_CMD_NOOP;
      }
      return HOST_CMD_OK;
    }
  }
  if (!host_command_editable_context(h))
    return HOST_CMD_CONTEXT;
  for (i = 0; i < reps; i++) {
    if (!host_apply_command(h, cmd, NULL))
      return HOST_CMD_FAILED;
    if (h->svc && !service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
  }
  return HOST_CMD_OK;
}


static int host_command_key_single_char(const Host *h) {
  const char *s = h ? h->host_command_key_seq : NULL;

  return s && s[0] && !s[1] && (unsigned char)s[0] >= 0x20 &&
         (unsigned char)s[0] != 0x7f;
}


static HostCmdResult host_cmd_self_insert(Host *h, const char *arg) {
  int u = h ? h->host_active_universal_arg : 1;
  const char *key = h ? h->host_command_key_seq : "";
  char *text;
  int i;
  int ok;

  (void)arg;
  if (!host_command_editable_context(h))
    return HOST_CMD_CONTEXT;
  if (!host_command_key_single_char(h))
    return HOST_CMD_NOOP;
  if (u <= 1) {
    if (!host_apply_command(h, "insert", key))
      return HOST_CMD_FAILED;
    if (h->svc && !service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
    return HOST_CMD_OK;
  }
  if (u > 4096)
    u = 4096;
  text = malloc((size_t)u + 1);
  if (!text)
    return HOST_CMD_FAILED;
  for (i = 0; i < u; i++)
    text[i] = key[0];
  text[u] = '\0';
  ok = host_apply_command(h, "insert", text);
  free(text);
  if (!ok)
    return HOST_CMD_FAILED;
  if (h->svc && !service_client_last_ok(h->svc))
    return HOST_CMD_FAILED;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_page_or_self_insert(Host *h, const char *arg) {
  int backward = arg && strcmp(arg, "backward") == 0;
  const char *last = h ? h->host_last_command : "";
  int u = h ? h->host_active_universal_arg : 1;
  int reps = u > 1 ? u : 1;
  int last_page;
  int i;

  if (!host_command_editable_context(h))
    return HOST_CMD_CONTEXT;
  last_page = strcmp(last, "page forward") == 0 ||
              strcmp(last, "page backward") == 0 ||
              ((strcmp(last, "page forward or self insert") == 0 ||
                strcmp(last, "page backward or self insert") == 0) &&
               h->host_last_page_or_self_paged);
  if (!last_page && host_command_key_single_char(h)) {
    const char *key = h->host_command_key_seq;
    char *text;
    int ok;

    h->host_last_page_or_self_paged = 0;
    if (reps <= 1) {
      if (!host_apply_command(h, "insert", key))
        return HOST_CMD_FAILED;
    }
    else {
      if (reps > 4096)
        reps = 4096;
      text = malloc((size_t)reps + 1);
      if (!text)
        return HOST_CMD_FAILED;
      for (i = 0; i < reps; i++)
        text[i] = key[0];
      text[reps] = '\0';
      ok = host_apply_command(h, "insert", text);
      free(text);
      if (!ok)
        return HOST_CMD_FAILED;
    }
  }
  else {
    h->host_last_page_or_self_paged = 1;
    for (i = 0; i < reps; i++) {
      if (!host_apply_command(h, backward ? "page backward" : "page forward",
                              NULL))
        return HOST_CMD_FAILED;
      if (h->svc && !service_client_last_ok(h->svc))
        return HOST_CMD_FAILED;
    }
  }
  if (h->svc && !service_client_last_ok(h->svc))
    return HOST_CMD_FAILED;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_line_filter(Host *h, const char *arg) {
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_command_service_editable(h))
    return HOST_CMD_CONTEXT;
  if (!arg || !arg[0])
    return HOST_CMD_CONTEXT;
  host_prompt_open(h, arg, "", "", "", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_shell_command(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_prompt_open(h, "shell", "", "", "", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_compile(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_prompt_open(h, "compile", "", "", "", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_output_error(Host *h, const char *arg) {
  const ServiceViewEntry *e = host_focused_entry(h);
  const char *action = arg && strcmp(arg, "prev") == 0 ? "prev" : "next";

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_entry_is_output(e))
    return HOST_CMD_CONTEXT;
  return host_output_error_request(h, e, action, -1, "command");
}


static HostCmdResult host_cmd_output_rerun(Host *h, const char *arg) {
  const ServiceViewEntry *e = host_focused_entry(h);

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_entry_is_output(e))
    return HOST_CMD_CONTEXT;
  if (e->output_running) {
    printf("info host_output action=rerun view=%s ok=0 reason=running "
           "status=%s source=command\n",
           e->id ? e->id : "",
           e->output_status ? e->output_status : "");
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  if (!host_output_rerun_request(h, e))
    return HOST_CMD_FAILED;
  return service_client_last_ok(h->svc) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_output_interrupt(Host *h, const char *arg) {
  const ServiceViewEntry *e = host_focused_entry(h);
  char esc[128];
  char fields[256];

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_entry_is_output(e) || !e->id || !e->id[0])
    return HOST_CMD_NOOP;
  if (!e->output_running)
    return HOST_CMD_NOOP;
  if (json_escape_string(e->id, esc, sizeof(esc)) != 0)
    return HOST_CMD_FAILED;
  snprintf(fields, sizeof(fields), "\"view\":\"%s\"", esc);
  if (!host_send_window_request(h, "shell-interrupt", fields))
    return HOST_CMD_FAILED;
  return service_client_last_ok(h->svc) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_output_scroll(Host *h, const char *arg) {
  int page = h->vis_rows > 1 ? h->vis_rows - 1 : 1;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_scroll_by(h, arg && strcmp(arg, "up") == 0 ? -page : page);
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_scroll(Host *h, const char *arg) {
  int up = arg && strcmp(arg, "up") == 0;

  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  host_scroll_page_dir(h, up ? -1 : 1, "command", up ? "A-v" : "C-v");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_recenter(Host *h, const char *arg) {
  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_recenter_action(h, "command", "C-l");
}


static HostCmdResult host_cmd_hscroll(Host *h, const char *arg) {
  int page;

  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  page = host_active_view_cols(h);
  if (page > 1)
    page--;
  if (arg && strcmp(arg, "left") == 0)
    (void)host_hscroll_by(h, -HOST_HSCROLL_STEP, "command", "scroll left");
  else if (arg && strcmp(arg, "right") == 0)
    (void)host_hscroll_by(h, HOST_HSCROLL_STEP, "command", "scroll right");
  else if (arg && strcmp(arg, "page-left") == 0)
    (void)host_hscroll_by(h, -page, "command", "scroll left page");
  else if (arg && strcmp(arg, "page-right") == 0)
    (void)host_hscroll_by(h, page, "command", "scroll right page");
  else
    return HOST_CMD_CONTEXT;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_open_dir(Host *h, const char *arg) {
  char target[4096];
  char esc[8192];
  char fields[8600];

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  /* Todo 147: "open dir" means the workspace root, not the active buffer's
   * 106 current dir; send the absolute normalized host file root rather than
   * relying on "." resolving against whatever buffer is focused. */
  if (!host_goto_abs_target(h->host_file_root, target, sizeof(target)))
    snprintf(target, sizeof(target), "%s",
             h->host_file_root[0] ? h->host_file_root : ".");
  if (json_escape_string(target, esc, sizeof(esc)) != 0)
    return HOST_CMD_FAILED;
  snprintf(fields, sizeof(fields), "\"path\":\"%s\",\"replace\":true",
           esc);
  return host_send_window_request(h, "open-dir", fields) ? HOST_CMD_OK
                                                         : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_open_directory(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_prompt_open(h, "open-dir", "", "", "", "");
  return HOST_CMD_OK;
}


/* Lexically normalize an absolute path into "/a/b" form without touching the
 * filesystem. Returns 0 when the path is not absolute. */
static int host_profile_abs_norm(const char *raw, char *out, size_t cap) {
  char work[4096];
  char *save = NULL;
  char *tok;
  size_t used = 0;
  size_t len;

  if (!raw || raw[0] != '/')
    return 0;
  snprintf(work, sizeof(work), "%s", raw);
  if (cap < 2)
    return 0;
  out[0] = '\0';
  for (tok = strtok_r(work, "/", &save); tok; tok = strtok_r(NULL, "/", &save)) {
    if (strcmp(tok, ".") == 0 || !tok[0])
      continue;
    if (strcmp(tok, "..") == 0) {
      if (used > 0) {
        while (used > 0 && out[used - 1] != '/')
          used--;
        if (used > 0)
          used--;
        out[used] = '\0';
      }
      continue;
    }
    len = strlen(tok);
    if (used + 1 + len + 1 >= cap)
      return 0;
    out[used++] = '/';
    memcpy(out + used, tok, len);
    used += len;
    out[used] = '\0';
  }
  if (used == 0) {
    snprintf(out, cap, "/");
  }
  return 1;
}


/* Resolve the active pane's shown view entry first, matching service
 * activeViewRec and replace:true pane targeting for split/restored layouts. */
static const ServiceViewEntry *host_profile_active_entry(const Host *h) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServicePane *p = v ? service_active_pane(v) : NULL;

  if (v && p && p->view && p->view[0]) {
    const ServiceViewEntry *e = service_view_find_entry(v, p->view);

    if (e)
      return e;
  }
  return v ? service_active_entry(v) : NULL;
}

/* Authoritative absolute filesystem base for an ordinary Dir listing entry.
 * Prefer the service view's absolute current_dir (its exact relative-open
 * base); otherwise the canonical absolute path in the deepest Dir header
 * segment handles workspace-relative/legacy restored listing paths even when
 * host --work differs. Returns 0 for unknown bases; callers then send the
 * absolute resolved target. */
static int host_profile_dir_abs_base(const ServiceViewEntry *e, char *out,
                                     size_t cap) {
  const char *cand = NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (!e || !host_entry_is_dir(e))
    return 0;
  /* An absolute service current_dir is the exact path attempt the service
   * resolves relative open requests against (viewCurrentDirAttemptFor), so
   * prefer it over the canonicalized header fallback. */
  if (e->current_dir && e->current_dir[0] == '/')
    cand = e->current_dir;
  if (!cand && e->n_listing_header_segments > 0) {
    const ServiceListingHeaderSegment *s =
        &e->listing_header_segments[e->n_listing_header_segments - 1];

    if (s->path && s->path[0] == '/') {
      int ok = 1;

      if (s->kind && strcmp(s->kind, "root") == 0) {
        /* A >dirHeaderMaxPathBytes path falls back to root-only metadata;
         * only trust root "/" when the listing itself is root or workspace
         * base ".". */
        int genuine_root =
            (e->listing_path &&
             (strcmp(e->listing_path, "/") == 0 ||
              strcmp(e->listing_path, ".") == 0)) ||
            (e->current_dir &&
             (strcmp(e->current_dir, "/") == 0 ||
              strcmp(e->current_dir, ".") == 0));

        if (!genuine_root)
          ok = 0;
      }
      if (ok)
        cand = s->path;
    }
  }
  if (!cand && e->listing_header_path &&
      e->listing_header_path[0] == '/')
    cand = e->listing_header_path;
  if (!cand && e->listing_path && e->listing_path[0] == '/')
    cand = e->listing_path;
  if (!cand)
    return 0;
  if (!host_profile_abs_norm(cand, out, cap) || out[0] != '/') {
    out[0] = '\0';
    return 0;
  }
  return 1;
}

static int host_profile_relative_from_work(const Host *h, const char *target,
                                           char *out, size_t cap) {
  char cwd[4096];
  char work_raw[4096];
  char work[4096];
  char abs_target[4096];
  char *wsegs[256];
  char *tsegs[256];
  char wcopy[4096];
  char tcopy[4096];
  char *save = NULL;
  char *tok;
  int nw = 0;
  int nt = 0;
  int common = 0;
  int i;
  size_t used = 0;
  const ServiceViewEntry *ae =
      h && h->svc ? host_profile_active_entry(h) : NULL;

  if (!target || !target[0] || cap < 2)
    return 0;
  if (target[0] != '/') {
    snprintf(out, cap, "%s", target);
    return 1;
  }
  if (!host_profile_abs_norm(target, abs_target, sizeof(abs_target)))
    return 0;
  if (!h) {
    snprintf(out, cap, "%s", abs_target);
    return 1;
  }
  /* Per-buffer cwd (todo 106): relative open-dir/open-file targets resolve
   * against the active buffer current dir, not the host --work root. Prefer
   * the active current dir as the relative base so profile go commands land
   * at their exact resolved_path regardless of which Dir/file is focused.
   * Dir views use the authoritative absolute listing base from the service
   * Dir header when available (works for relative/restored Dir paths and
   * when host --work differs). */
  if (ae && host_entry_is_dir(ae)) {
    if (host_profile_dir_abs_base(ae, work_raw, sizeof(work_raw)))
      goto have_base;
    return 0;
  }
  {
    char cur[1024];
    char cur_abs[4096];

    if (host_active_current_dir(h, cur, sizeof(cur))) {
      if (host_current_dir_abs(h, cur, cur_abs, sizeof(cur_abs)) == 0 &&
          cur_abs[0] == '/') {
        snprintf(work_raw, sizeof(work_raw), "%s", cur_abs);
        goto have_base;
      }
    }
  }
  if (!h->opt.work_dir || !h->opt.work_dir[0]) {
    snprintf(out, cap, "%s", abs_target);
    return 1;
  }
  if (h->opt.work_dir[0] == '/') {
    snprintf(work_raw, sizeof(work_raw), "%s", h->opt.work_dir);
  }
  else {
    size_t clen;
    size_t wlen;

    if (!getcwd(cwd, sizeof(cwd)))
      snprintf(cwd, sizeof(cwd), "/");
    clen = strlen(cwd);
    wlen = strlen(h->opt.work_dir);
    if (clen + 1 + wlen >= sizeof(work_raw))
      snprintf(work_raw, sizeof(work_raw), "%s", cwd);
    else {
      memcpy(work_raw, cwd, clen);
      work_raw[clen] = '/';
      memcpy(work_raw + clen + 1, h->opt.work_dir, wlen + 1);
    }
  }
have_base:
  if (!host_profile_abs_norm(work_raw, work, sizeof(work))) {
    snprintf(out, cap, "%s", abs_target);
    return 1;
  }
  if (strcmp(work, abs_target) == 0) {
    snprintf(out, cap, ".");
    return 1;
  }
  snprintf(wcopy, sizeof(wcopy), "%s", work);
  snprintf(tcopy, sizeof(tcopy), "%s", abs_target);
  for (tok = strtok_r(wcopy, "/", &save); tok; tok = strtok_r(NULL, "/", &save))
    if (nw < 256)
      wsegs[nw++] = tok;
  save = NULL;
  for (tok = strtok_r(tcopy, "/", &save); tok; tok = strtok_r(NULL, "/", &save))
    if (nt < 256)
      tsegs[nt++] = tok;
  while (common < nw && common < nt &&
         strcmp(wsegs[common], tsegs[common]) == 0)
    common++;
  out[0] = '\0';
  for (i = common; i < nw; i++) {
    if (used + 3 + 1 >= cap)
      return 0;
    if (used > 0)
      out[used++] = '/';
    out[used++] = '.';
    out[used++] = '.';
    out[used] = '\0';
  }
  for (i = common; i < nt; i++) {
    size_t len = strlen(tsegs[i]);

    if (used + (used ? 1 : 0) + len + 1 >= cap)
      return 0;
    if (used > 0)
      out[used++] = '/';
    memcpy(out + used, tsegs[i], len);
    used += len;
    out[used] = '\0';
  }
  if (used == 0)
    snprintf(out, cap, ".");
  return 1;
}


static HostCmdResult host_cmd_profile_go(Host *h, const char *arg) {
  char canon[256];
  int idx;
  HostProfileCommand *pc;
  char target[4096];
  char esc_path[4096];
  char fields[8192];
  char esc_name[256];
  struct stat st;
  int is_dir = 0;
  const char *resolved;
  const char *rawpath;
  int ok;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg || !arg[0]) {
    printf("info host_profile_command name=\"\" kind=go action=go target=\"\" ok=0 reason=missing_arg\n");
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  host_command_canon(arg, canon, sizeof(canon));
  if (json_escape_string(canon, esc_name, sizeof(esc_name)) != 0)
    snprintf(esc_name, sizeof(esc_name), "%s", "");
  idx = host_profile_command_find((const Host *)h, canon);
  if (idx < 0) {
    printf("info host_profile_command name=\"%s\" kind=go action=go target=\"\" ok=0 reason=unknown_command\n",
           esc_name);
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  pc = &h->profile.commands[idx];
  resolved = pc->resolved_path;
  rawpath = pc->path;
  if (!resolved || !resolved[0]) {
    if (json_escape_string(pc->name, esc_name, sizeof(esc_name)) != 0)
      snprintf(esc_name, sizeof(esc_name), "%s", "");
    printf("info host_profile_command name=\"%s\" kind=go action=go target=\"\" ok=0 reason=missing_resolved\n",
           esc_name);
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  if (stat(resolved, &st) == 0)
    is_dir = S_ISDIR(st.st_mode) ? 1 : 0;
  else if (pc->place ||
           (rawpath && ((rawpath[0] &&
                         rawpath[strlen(rawpath) - 1] == '/') ||
                        strcmp(rawpath, "~") == 0 ||
                        strcmp(rawpath, ":") == 0 ||
                        strcmp(rawpath, "home:") == 0)))
    is_dir = 1;
  if (!host_profile_relative_from_work(h, resolved, target, sizeof(target)))
    snprintf(target, sizeof(target), "%s", resolved);
  if (json_escape_string(target, esc_path, sizeof(esc_path)) != 0 ||
      json_escape_string(pc->name, esc_name, sizeof(esc_name)) != 0) {
    if (json_escape_string(pc->name, esc_name, sizeof(esc_name)) != 0)
      snprintf(esc_name, sizeof(esc_name), "%s", "");
    printf("info host_profile_command name=\"%s\" kind=go action=go target=\"\" ok=0 reason=invalid_target\n",
           esc_name);
    fflush(stdout);
    return HOST_CMD_FAILED;
  }
  if (is_dir)
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"replace\":true",
             esc_path);
  else
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":1,\"col\":1,\"replace\":true",
             esc_path);
  if (is_dir)
    ok = host_send_window_request(h, "open-dir", fields);
  else
    ok = host_send_window_request(h, "open-file", fields);
  if (ok && !service_client_last_ok(h->svc))
    ok = 0;
  if (ok)
    printf("info host_profile_command name=\"%s\" kind=go action=%s target=\"%s\" ok=1\n",
           esc_name, is_dir ? "open-dir" : "open-file", esc_path);
  else
    printf("info host_profile_command name=\"%s\" kind=go action=%s target=\"%s\" ok=0 reason=request_failed\n",
           esc_name, is_dir ? "open-dir" : "open-file", esc_path);
  fflush(stdout);
  return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_zoom(Host *h, const char *arg) {
  return host_zoom_by(h, arg && strcmp(arg, "-1") == 0 ? -1 : 1)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_query_replace(Host *h, const char *arg) {
  (void)arg;
  if (h->svc) {
    if (!host_command_service_editable(h))
      return HOST_CMD_CONTEXT;
    if (!host_entry_is_editable(host_focused_entry(h)))
      return HOST_CMD_CONTEXT;
    return host_apply_command(h, "query-replace", NULL) ? HOST_CMD_OK
                                                        : HOST_CMD_FAILED;
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  /* The C slice core baseline does not implement query-replace; the Go
   * service core does, so keep this a structured no-op in core mode. */
  return HOST_CMD_UNSUPPORTED;
}


static HostCmdResult host_cmd_search(Host *h, const char *arg) {
  const char *seq = arg ? arg : "C-s";

  if (h->svc) {
    if (!host_command_service_editable(h))
      return HOST_CMD_CONTEXT;
    if (!host_entry_is_editable(host_focused_entry(h)))
      return HOST_CMD_CONTEXT;
    return host_send_service_key(h, seq) ? HOST_CMD_OK : HOST_CMD_FAILED;
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  if (strcmp(seq, "C-r") == 0)
    return HOST_CMD_UNSUPPORTED;
  return host_apply_key_seq(h, seq) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_undo_redo(Host *h, const char *arg) {
  const char *name = arg ? arg : "undo";

  if (h->svc) {
    if (!host_command_service_editable(h))
      return HOST_CMD_CONTEXT;
    return host_apply_command(h, name, NULL) ? HOST_CMD_OK : HOST_CMD_FAILED;
  }
  if (!h->core || slice_current_index(h->core) < 0)
    return HOST_CMD_CONTEXT;
  return host_apply_command(h, name, NULL) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_clipboard(Host *h, const char *arg) {
  const char *action = arg ? arg : "copy";
  int r;

  if (host_visual_active(h) && strcmp(action, "copy") == 0)
    return host_visual_copy_clipboard(h, "command", NULL) ? HOST_CMD_OK
                                                          : HOST_CMD_FAILED;
  if (!h->svc)
    return HOST_CMD_UNSUPPORTED;
  if (!host_command_service_editable(h))
    return HOST_CMD_CONTEXT;
  r = host_clipboard_action(h, action, "command", NULL);
  if (r < 0)
    return HOST_CMD_FAILED;
  if (r == 0)
    return HOST_CMD_NOOP;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_quit(Host *h, const char *arg) {
  const char *src = h && h->host_active_source[0]
                        ? h->host_active_source : "command";

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_quit_request(h, 0, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_restart(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_quit_request(h, 1, "command") ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_save_and_exit(Host *h, const char *arg) {
  const char *src = h && h->host_active_source[0]
                        ? h->host_active_source : "command";

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_quit_save_and_exit(h, 0, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_save_and_relaunch(Host *h, const char *arg) {
  const char *src = h && h->host_active_source[0]
                        ? h->host_active_source : "command";

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_quit_save_and_exit(h, 1, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_dir_key(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  return host_dir_key(h, e, arg ? arg : "") ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_display_pane_edge_log(Host *h, int bottom,
                                                      const char *src,
                                                      const char *key,
                                                      int no_cursor) {
  const char *action = bottom ? "bottom" : "top";
  const char *k = key && key[0] ? key : (bottom ? "A-." : "A-,");
  const char *mode = host_bindings_surface_name(h);
  const char *s = src && src[0] ? src : "command";

  if (no_cursor) {
    printf("info host_pane_edge action=%s key=%s source=%s context=service "
           "mode=%s display=1 result=noop reason=no_cursor no_mutation=1\n",
           action, k, s, mode && mode[0] ? mode : "-");
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  printf("info host_pane_edge action=%s key=%s source=%s context=service "
         "mode=%s display=1 result=ok no_mutation=1\n",
         action, k, s, mode && mode[0] ? mode : "-");
  fflush(stdout);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_display_pane_edge(Host *h, int bottom,
                                                 const char *src,
                                                 const char *key) {
  int handled = 0;
  int no_cursor = 0;

  if (!h || h->host_prompt_active)
    return HOST_CMD_CONTEXT;
  if (host_utility_on_active_pane(h)) {
    if (host_cuts_view_active(h))
      handled = host_cuts_view_pane_edge(h, bottom, src);
    else if (host_describe_key_view_active(h) ||
             host_ascii_view_active(h) || host_calendar_view_active(h)) {
      handled = 1;
      no_cursor = 1;
    }
    else
      return HOST_CMD_CONTEXT;
  }
  else if (host_special_on_active_pane(h)) {
    if (host_search_active(h))
      handled = host_search_pane_edge(h, bottom, src);
    else if (host_options_active(h))
      handled = host_options_pane_edge(h, bottom, src);
    else if (host_buffers_active(h))
      handled = host_buffers_pane_edge(h, bottom, src);
    else if (host_code_sessions_active(h))
      handled = host_code_sessions_pane_edge(h, bottom, src);
    else if (host_attention_active(h))
      handled = host_attention_pane_edge(h, bottom, src);
    else if (host_vc_active(h))
      handled = host_vc_pane_edge(h, bottom, src);
    else if (host_docker_active(h)) {
      if (host_docker_containers_active(h))
        handled = host_docker_pane_edge(h, bottom, src);
      else {
        handled = 1;
        no_cursor = 1;
      }
    }
    else {
      /* Scroll-only display/view buffers (Man, About, Describe*, Messages,
       * Samples, Test Buf, Code-new, etc.) have no cursor to move. */
      handled = 1;
      no_cursor = 1;
    }
  }
  else
    return HOST_CMD_CONTEXT;
  if (!handled)
    return HOST_CMD_CONTEXT;
  return host_cmd_display_pane_edge_log(h, bottom, src, key, no_cursor);
}

static HostCmdResult host_cmd_pane_edge(Host *h, const char *arg) {
  int bottom = arg && strcmp(arg, "bottom") == 0;
  const char *src = host_action_source(h, "command");
  const char *key = bottom ? "A-." : "A-,";
  const ServiceViewEntry *e;
  HostCmdResult dr;

  if (!h)
    return HOST_CMD_CONTEXT;
  dr = host_cmd_display_pane_edge(h, bottom, src, key);
  if (dr != HOST_CMD_CONTEXT)
    return dr;
  if (h->svc) {
    e = host_focused_entry(h);
    if (host_entry_is_dir(e))
      return host_dir_pane_edge_action(h, bottom, src, key);
    if (host_entry_is_processes(e)) {
      if (!host_processes_pane_edge(h, e, bottom, src))
        return HOST_CMD_NOOP;
      return host_cmd_display_pane_edge_log(h, bottom, src, key, 0);
    }
    if (host_entry_is_compare(e)) {
      if (!host_compare_pane_edge(h, e, bottom, src))
        return HOST_CMD_NOOP;
      return host_cmd_display_pane_edge_log(h, bottom, src, key, 0);
    }
    if (host_entry_is_code(e) || host_entry_is_markdown(e))
      return host_cmd_display_pane_edge_log(h, bottom, src, key, 1);
    if (!host_command_service_editable(h))
      return HOST_CMD_CONTEXT;
    return host_pane_edge_action(h, bottom, src, key);
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  return host_pane_edge_action(h, bottom, src, key);
}


static HostCmdResult host_cmd_display_edge(Host *h, int end, const char *tok,
                                            const char *src) {
  int ok = 0;

  if (!h || h->host_prompt_active)
    return HOST_CMD_CONTEXT;
  if (host_utility_on_active_pane(h)) {
    if (host_describe_key_view_active(h))
      ok = host_describe_key_view_key(h, tok);
    else if (host_ascii_view_active(h))
      ok = host_ascii_view_key(h, tok);
    else if (host_calendar_view_active(h))
      ok = host_calendar_view_key(h, tok);
    else if (host_cuts_view_active(h))
      ok = host_cuts_view_key(h, tok);
    else
      return HOST_CMD_CONTEXT;
    return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
  }
  if (host_special_on_active_pane(h)) {
    if (host_search_active(h))
      ok = host_search_key(h, tok);
    else if (host_options_active(h))
      ok = host_options_key(h, tok);
    else if (host_buffers_active(h))
      ok = host_buffers_key(h, tok);
    else if (host_code_sessions_active(h))
      ok = host_code_sessions_key(h, tok);
    else if (host_describe_active(h))
      ok = host_describe_key(h, tok);
    else if (host_about_active(h))
      ok = host_about_key(h, tok);
    else if (host_test_buf_active(h))
      ok = host_test_buf_key(h, tok);
    else if (host_describe_command_active(h))
      ok = host_describe_command_key(h, tok);
    else if (host_describe_bindings_active(h))
      ok = host_describe_bindings_key(h, tok);
    else if (host_man_active(h))
      ok = host_man_key(h, tok);
    else if (host_vc_active(h))
      ok = host_vc_buffer_edge(h, end, src);
    else if (host_docker_active(h))
      ok = host_docker_key(h, tok);
    else if (host_messages_active(h))
      ok = host_messages_key(h, tok);
    else if (host_attention_active(h))
      ok = host_attention_key(h, tok);
    else if (host_samples_active(h))
      ok = host_samples_key(h, tok);
    else
      return HOST_CMD_CONTEXT;
    return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
  }
  return HOST_CMD_CONTEXT;
}

static HostCmdResult host_cmd_buffer_edge(Host *h, const char *arg) {
  int end = arg && strcmp(arg, "end") == 0;
  const char *tok = end ? "A->" : "A-<";
  const char *name = end ? "buffer end" : "buffer start";
  const char *src = host_action_source(h, "command");
  const ServiceViewEntry *e;
  HostCmdResult dr;

  dr = host_cmd_display_edge(h, end, tok, src);
  if (dr != HOST_CMD_CONTEXT)
    return dr;
  if (h->svc) {
    e = host_focused_entry(h);
    if (host_entry_is_dir(e))
      return host_dir_key(h, e, tok) ? HOST_CMD_OK : HOST_CMD_FAILED;
    if (host_entry_is_code(e))
      return host_code_key(h, e, tok) ? HOST_CMD_OK : HOST_CMD_FAILED;
    if (host_entry_is_processes(e))
      return host_processes_key(h, e, tok, src) ? HOST_CMD_OK
                                                : HOST_CMD_FAILED;
    if (host_entry_is_markdown(e))
      return host_markdown_key(h, e, tok, src) ? HOST_CMD_OK
                                               : HOST_CMD_FAILED;
    if (host_entry_is_compare(e))
      return host_compare_key(h, e, tok, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
    if (host_entry_is_text_editable(e))
      return host_apply_command(h, name, NULL) ? HOST_CMD_OK : HOST_CMD_FAILED;
    return HOST_CMD_CONTEXT;
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  return host_apply_command(h, name, NULL) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_page(Host *h, const char *arg) {
  const char *name = arg && strcmp(arg, "backward") == 0
                         ? "page backward"
                         : "page forward";
  int u = h ? h->host_active_universal_arg : 1;
  int reps = u > 1 ? u : 1;
  const ServiceViewEntry *e;
  int i;

  if (h->svc) {
    e = host_focused_entry(h);
    if (!host_entry_is_text_editable(e))
      return HOST_CMD_CONTEXT;
  }
  else if (!h->core) {
    return HOST_CMD_CONTEXT;
  }
  for (i = 0; i < reps; i++) {
    if (!host_apply_command(h, name, NULL))
      return HOST_CMD_FAILED;
    if (h->svc && !service_client_last_ok(h->svc))
      return HOST_CMD_FAILED;
  }
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_select_all(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (h->svc) {
    e = host_focused_entry(h);
    if (!host_entry_is_text_editable(e))
      return HOST_CMD_CONTEXT;
    return host_apply_command(h, "select all", NULL) ? HOST_CMD_OK
                                                     : HOST_CMD_FAILED;
  }
  if (!h->core)
    return HOST_CMD_CONTEXT;
  return host_apply_command(h, "select all", NULL) ? HOST_CMD_OK
                                                   : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_dir_sort(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  return host_dir_sort_request(h, e, arg ? arg : "name") ? HOST_CMD_OK
                                                         : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_dir_visibility(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *action = arg && arg[0] ? arg : "show-hidden";

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  if (strcmp(action, "hidden") == 0)
    action = "show-hidden";
  else if (strcmp(action, "backups") == 0)
    action = "show-backups";
  return host_dir_visibility_request(h, e, action, "command")
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_dir_chmod(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  return host_dir_chmod_prompt_open(h, e, "command") ? HOST_CMD_OK
                                                     : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_dir_link(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  return host_dir_link_prompt_open(h, e, "command") ? HOST_CMD_OK
                                                    : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_dir_touch(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  return host_dir_touch_action(h, e, "command") ? HOST_CMD_OK
                                                : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_dir_create_file(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *dirpath;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_dir(e))
    return HOST_CMD_CONTEXT;
  dirpath = e->listing_path ? e->listing_path : ".";
  host_prompt_open(h, "dir-create", dirpath, e->id ? e->id : "", "", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_code_key(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *tok = arg ? arg : "";

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  if (strcmp(tok, "select") == 0)
    return host_code_row_select_request(h, e) ? HOST_CMD_OK : HOST_CMD_NOOP;
  return host_code_key(h, e, tok) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_code_subagents_filter(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  return host_assist_code_subagents_filter_toggle(h, source)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_code_row_activate(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const ServiceRow *sr;
  int sel;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  sr = host_code_selected_row(e);
  sel = host_code_row_selected_index(e);
  if (!(sr && sr->n_actions > 0) && !(sr == NULL && sel >= 0) &&
      !(e->action_open_path && e->action_open_path[0]))
    return HOST_CMD_NOOP;
  return host_code_row_activate_action(h, e) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_code_permission(Host *h, const char *arg) {
  const ServiceViewEntry *e;
  const char *decision = "once";

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  if (!e->pending_permission || !e->pending_permission[0] || !e->session_id)
    return HOST_CMD_NOOP;
  if (arg && strcmp(arg, "a") == 0)
    decision = "always";
  else if (arg && strcmp(arg, "n") == 0)
    decision = "reject";
  return host_code_permission_reply(h, e, decision) ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_code_answer_question(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  if (!e->pending_question || !e->pending_question[0] || !e->session_id)
    return HOST_CMD_NOOP;
  host_prompt_open_question(h, e);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_code_yes(Host *h, const char *arg) {
  const ServiceViewEntry *e;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  e = host_focused_entry(h);
  if (!host_entry_is_code(e))
    return HOST_CMD_CONTEXT;
  if (e->pending_permission && e->pending_permission[0] && e->session_id)
    return host_code_permission_reply(h, e, "once") ? HOST_CMD_OK
                                                     : HOST_CMD_FAILED;
  return host_code_yesno_action(h, e, 1, "command") ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_theme(Host *h, const char *arg) {
  const char *a = arg ? arg : "dark";

  if (strcmp(a, "dark") == 0 || strcmp(a, "mode-dark") == 0)
    return host_theme_apply_mode(h, 0, "command")
               ? HOST_CMD_OK : HOST_CMD_FAILED;
  if (strcmp(a, "light") == 0 || strcmp(a, "mode-light") == 0)
    return host_theme_apply_mode(h, 1, "command")
               ? HOST_CMD_OK : HOST_CMD_FAILED;
  return host_theme_apply(h, a, "command")
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_assist(Host *h, const char *arg) {
  const char *source = host_action_source(h, "command");

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_assist_script(h, "toggle", source) ? HOST_CMD_OK
                                                 : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_syntax(Host *h, const char *arg) {
  (void)arg;
  host_syntax_status_log(h);
  return HOST_CMD_OK;
}


/* Bred ext/outline `outline mode`: set Outline mode on the focused editable
 * buffer (window-only per-buffer override; idempotent like Bred's Mode.add
 * command). Outline heading colors and the fold service are native host/Go
 * equivalents of ext/outline's line decorators and outlineFoldService. */
static HostCmdResult host_cmd_outline_mode(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  char key[HOST_RULER_KEY_CAP];
  int i;
  int idx = -1;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (!host_editable_buffer_key(h, key, sizeof(key))) {
    printf("info outline_command action=set scope=buffer enabled=0 ok=0 "
           "reason=not_editable no_mutation=1 source=%s\n", src);
    fflush(stdout);
    return HOST_CMD_CONTEXT;
  }
  for (i = 0; i < h->outline_override_count &&
              i < HOST_OUTLINE_OVERRIDE_MAX; i++) {
    if (strcmp(h->outline_overrides[i].key, key) == 0) {
      idx = i;
      break;
    }
  }
  if (idx < 0) {
    if (h->outline_override_count >= HOST_OUTLINE_OVERRIDE_MAX) {
      for (i = 0; i + 1 < h->outline_override_count; i++)
        h->outline_overrides[i] = h->outline_overrides[i + 1];
      h->outline_override_count = HOST_OUTLINE_OVERRIDE_MAX - 1;
    }
    idx = h->outline_override_count++;
    memset(&h->outline_overrides[idx], 0,
           sizeof(h->outline_overrides[idx]));
    snprintf(h->outline_overrides[idx].key,
             sizeof(h->outline_overrides[idx].key), "%s", key);
  }
  h->outline_overrides[idx].enabled = 1;
  printf("info outline_command action=set scope=buffer enabled=1 ok=1 "
         "source=%s\n", src);
  fflush(stdout);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  host_say(h, src, "Outline on");
  return HOST_CMD_OK;
}


/* Native read-only Outline fold-service query at point (Bred
 * outlineFoldService exposed through the service `outline` op). */
static HostCmdResult host_cmd_outline_foldable(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const ServiceView *v;
  const ServiceViewEntry *ae;
  ServiceOutlineFold out;
  char errbuf[256];
  char view_id[160];
  char msg[96];
  int line;

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_editable(ae) || !ae->id || !ae->id[0]) {
    printf("info outline_fold action=query ok=0 reason=not_editable "
           "source=%s\n", src);
    fflush(stdout);
    return HOST_CMD_CONTEXT;
  }
  snprintf(view_id, sizeof(view_id), "%s", ae->id);
  line = ae->point_line < 0 ? 0 : ae->point_line;
  if (service_client_outline_foldable(h->svc, view_id, line, &out, errbuf,
                                      sizeof(errbuf)) != 0) {
    printf("info outline_fold action=query ok=0 reason=request_failed "
           "source=%s\n", src);
    fflush(stdout);
    host_yell(h, src, "Outline fold query failed");
    return HOST_CMD_FAILED;
  }
  printf("info outline_fold action=query ok=1 view=\"%s\" line=%d "
         "heading_level=%d foldable=%d from_line=%d from_offset=%d "
         "to_line=%d to_offset=%d line_count=%d content_revision=%d "
         "source=%s\n",
         view_id, out.line, out.heading_level, out.foldable, out.from_line,
         out.from_offset, out.to_line, out.to_offset, out.line_count,
         out.content_revision, src);
  fflush(stdout);
  if (out.foldable)
    snprintf(msg, sizeof(msg), "Foldable: lines %d-%d", out.from_line + 1,
             out.to_line + 1);
  else if (out.heading_level > 0)
    snprintf(msg, sizeof(msg), "%s", "Heading (no body)");
  else
    snprintf(msg, sizeof(msg), "%s", "Not a heading");
  host_say(h, src, msg);
  h->redraw_needed = 1;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_bury(Host *h, const char *arg) {
  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_service_bury_action(h, "command");
}


static HostCmdResult host_cmd_compare_buffers(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_buffers_open_compare(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_compare_goto(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int other = arg && strcmp(arg, "other") == 0;
  int r;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  r = host_compare_goto(h, -1, other, src);
  return r < 0 ? HOST_CMD_FAILED : (r > 0 ? HOST_CMD_OK : HOST_CMD_NOOP);
}


static HostCmdResult host_cmd_buffers(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_buffers_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_code_sessions(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_code_sessions_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_switch_buffer(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_buffers_open_switch(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_switch_move_buffer(Host *h, const char *arg) {
  int delta = arg && strcmp(arg, "prev") == 0 ? -1 : 1;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_buffers_active(h) || !h->buflist.prompt_mode) {
    if (!host_buffers_open_switch(h, "command"))
      return HOST_CMD_NOOP;
  }
  host_buffers_move(h, delta, delta > 0 ? "next" : "prev", "command");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_switch_selected_buffer(Host *h,
                                                     const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_buffers_active(h) || !h->buflist.prompt_mode)
    return HOST_CMD_NOOP;
  return host_buffers_activate_index(h, h->buflist.selection, "enter",
                                     "command") ? HOST_CMD_OK
                                                : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_test_buf(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_test_buf_open(h, src ? src : "command") ? HOST_CMD_OK
                                                      : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_move(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_test_buf_move_toggle(h, "command") ? HOST_CMD_OK
                                                 : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_about(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_about_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_describe_command(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_describe_command_prompt_open(h, "command") ? HOST_CMD_OK
                                                         : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_describe_bindings(Host *h, const char *arg) {
  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_describe_bindings_open(h, "command") ? HOST_CMD_OK
                                                   : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_describe_buffer(Host *h, const char *arg) {
  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_describe_buffer_open(h, "command") ? HOST_CMD_OK
                                                : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_describe_key(Host *h, const char *arg) {
  (void)arg;
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "describe-key") == 0)
    return HOST_CMD_NOOP;
  return host_open_describe_key(h) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_ascii(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_ascii_view_open(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_calendar(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_calendar_view_open(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_cuts(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  return host_cuts_view_open(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_insert_cut(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  if (!host_cuts_view_active(h)) {
    host_yell(h, src, "Missing cut");
    printf("info cuts_insert action=insert ok=0 index=-1 bytes=0 "
           "result=noop reason=missing_cut count=0 source=%s no_mutation=1\n",
           src ? src : "command");
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  return host_cuts_view_insert(h, src, -1) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_year(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  if (!host_calendar_view_active(h) || !host_utility_on_active_pane(h))
    return HOST_CMD_NOOP;
  return host_calendar_view_year(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_three(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || (!h->svc && !h->core))
    return HOST_CMD_CONTEXT;
  if (!host_calendar_view_active(h) || !host_utility_on_active_pane(h))
    return HOST_CMD_NOOP;
  return host_calendar_view_three(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_toggle_verbose(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_ascii_view_toggle_verbose(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_utility_refresh(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (host_ascii_view_active(h) && host_utility_on_active_pane(h))
    return host_ascii_view_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
  if (host_describe_key_view_active(h) && host_utility_on_active_pane(h))
    return host_describe_key_view_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
  if (host_calendar_view_active(h) && host_utility_on_active_pane(h))
    return host_calendar_view_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
  if (host_cuts_view_active(h) && host_utility_on_active_pane(h))
    return host_cuts_view_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
  return HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_source(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (!host_describe_key_view_active(h)) {
    printf("info describe_key_source action=source key=\"\" command=\"\" "
           "file=\"\" line=unavailable ok=0 result=noop reason=no_view "
           "source=%s no_mutation=1\n", src);
    fflush(stdout);
    return HOST_CMD_NOOP;
  }
  return host_describe_key_view_source(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_execute(Host *h, const char *arg) {
  (void)arg;
  return host_execute_open(h, "") ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_workspace_symbol(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_workspace_symbol_open(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_find_references(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_find_references(h, NULL, NULL, 0, 0, 0, src) ? HOST_CMD_OK
                                                           : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_search_files(Host *h, const char *arg) {
  int regex = arg && strncmp(arg, "regex", 5) == 0;
  int recursive = arg && strstr(arg, "recursive") != NULL;
  int recurse;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (recursive) {
    recurse = 1;
  } else {
    recurse = host_search_files_recurse_default(h);
    if (h->host_active_universal_arg == 4)
      recurse = !recurse;
  }
  host_search_open_prompt_kind(h, HOST_SEARCH_KIND_FILES, regex, recurse,
                               "command");
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_search_text(Host *h, const char *arg) {
  int kind;
  int regex = 0;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  kind = (arg && strstr(arg, "buffers")) ? HOST_SEARCH_KIND_BUFFERS
                                         : HOST_SEARCH_KIND_LINES;
  regex = arg && strstr(arg, "regex") != NULL;
  host_search_open_prompt_kind(h, kind, regex, 0, "command");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_apt_search(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_search_prompt(h, "command") ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_apt_info(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_action(h, "info", 0, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_apt_info_other(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_action(h, "info", 1, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_apt_contents(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_action(h, "contents", 0, "command") ? HOST_CMD_OK
                                                      : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_apt_install(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_action(h, "install", 0, "command") ? HOST_CMD_OK
                                                     : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_apt_remove(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_action(h, "remove", 0, "command") ? HOST_CMD_OK
                                                    : HOST_CMD_NOOP;
}



static HostCmdResult host_cmd_apt_open(Host *h, const char *arg) {
  int other = arg && strcmp(arg, "other") == 0;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_apt_open_current(h, other, "command") ? HOST_CMD_OK
                                                     : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_man(Host *h, const char *arg) {
  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_man_show_or_prompt(h, "command") ? HOST_CMD_OK
                                               : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_rich(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_markdown_render_current(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_markdown_edit(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_markdown_edit_action(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_markdown_reload(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_markdown_reload(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_markdown_link_move(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";
  int delta = arg && strcmp(arg, "prev") == 0 ? -1 : 1;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_markdown_link_move(h, delta, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_markdown_open(Host *h, const char *arg) {
  const char *src = h ? host_action_source(h, "command") : "command";

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_markdown_open_link(h, -1, 0, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_samples(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_samples_command(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_options(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_options_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_options_scope(Host *h, const char *arg) {
  if (!h)
    return HOST_CMD_CONTEXT;
  if (host_options_open(h, "command") == 0)
    return HOST_CMD_NOOP;
  return host_options_set_scope(h, arg ? arg : "profile", "command")
             ? HOST_CMD_OK : HOST_CMD_NOOP;
}


/* Todo 137 Bred ext/ruler command parity: `enable ruler` toggles the
 * profile-layer ruler.enabled option; `buffer enable ruler` toggles a
 * window-only per-buffer override keyed by the focused view id (never
 * persisted, never logs buffer names/paths). */
static int host_editable_buffer_key(Host *h, char *out, size_t cap) {
  if (!h || !out || cap == 0)
    return 0;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    const ServicePane *p = service_active_pane(v);
    const char *rid;

    if (!ae || !host_entry_is_text_editable(ae))
      return 0;
    rid = ae->id && ae->id[0] ? ae->id
                              : (p && p->view ? p->view : "");
    snprintf(out, cap, "svc:%s", rid);
    return 1;
  }
  if (h->core && slice_current_index(h->core) >= 0) {
    const char *nm = slice_current_name(h->core);

    snprintf(out, cap, "core:%s", nm ? nm : "");
    return 1;
  }
  return 0;
}

static int host_ruler_toggle_buffer_override(Host *h, const char *key,
                                             const char *source) {
  HostRulerOptions base;
  int i;
  int idx = -1;
  int newval;
  int enabled;

  if (!h || !key || !key[0])
    return -1;
  host_ruler_options_resolve(h, NULL, &base);
  for (i = 0; i < h->ruler_override_count &&
              i < HOST_RULER_OVERRIDE_MAX; i++) {
    if (strcmp(h->ruler_overrides[i].key, key) == 0) {
      idx = i;
      break;
    }
  }
  if (idx >= 0)
    newval = !h->ruler_overrides[idx].enabled;
  else
    newval = !base.enabled;
  if (newval == base.enabled) {
    if (idx >= 0) {
      for (i = idx; i + 1 < h->ruler_override_count; i++)
        h->ruler_overrides[i] = h->ruler_overrides[i + 1];
      h->ruler_override_count--;
      memset(&h->ruler_overrides[h->ruler_override_count], 0,
             sizeof(h->ruler_overrides[0]));
    }
  }
  else {
    if (idx < 0) {
      if (h->ruler_override_count >= HOST_RULER_OVERRIDE_MAX) {
        for (i = 0; i + 1 < h->ruler_override_count; i++)
          h->ruler_overrides[i] = h->ruler_overrides[i + 1];
        h->ruler_override_count = HOST_RULER_OVERRIDE_MAX - 1;
      }
      idx = h->ruler_override_count++;
      memset(&h->ruler_overrides[idx], 0,
             sizeof(h->ruler_overrides[idx]));
      snprintf(h->ruler_overrides[idx].key,
               sizeof(h->ruler_overrides[idx].key), "%s", key);
    }
    h->ruler_overrides[idx].enabled = newval;
  }
  {
    HostRulerOptions eff;

    host_ruler_options_resolve(h, key, &eff);
    enabled = eff.enabled;
  }
  (void)source;
  h->redraw_needed = 1;
  return enabled;
}

static int host_ruler_set_buffer_override(Host *h, const char *key,
                                          int want, const char *source) {
  HostRulerOptions eff;

  if (!h || !key || !key[0])
    return -1;
  host_ruler_options_resolve(h, key, &eff);
  if (eff.enabled == (want ? 1 : 0))
    return eff.enabled;
  return host_ruler_toggle_buffer_override(h, key, source);
}

static HostCmdResult host_cmd_enable_ruler(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  HostRulerOptions ro;
  int u = h ? h->host_active_universal_arg : 1;
  int fixed = u > 1;
  int ok;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (fixed)
    ok = host_options_set_bool_named(h, "ruler.enabled", 1, u == 4 ? 0 : 1,
                                     src);
  else
    ok = host_options_toggle_bool_named(h, "ruler.enabled", 1, src);
  host_ruler_options_resolve(h, NULL, &ro);
  printf("info ruler_command action=%s scope=profile name=\"ruler.enabled\" "
         "enabled=%d ok=%d source=%s\n", fixed ? "set" : "toggle", ro.enabled,
         ok, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_buffer_enable_ruler(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  char key[HOST_RULER_KEY_CAP];
  int u = h ? h->host_active_universal_arg : 1;
  int fixed = u > 1;
  int enabled;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (!host_editable_buffer_key(h, key, sizeof(key))) {
    printf("info ruler_command action=%s scope=buffer "
           "name=\"ruler.enabled\" enabled=0 ok=0 reason=not_editable "
           "no_mutation=1 source=%s\n",
           fixed ? "buffer-set" : "buffer-toggle", src);
    fflush(stdout);
    return HOST_CMD_CONTEXT;
  }
  if (fixed)
    enabled = host_ruler_set_buffer_override(h, key, u == 4 ? 0 : 1, src);
  else
    enabled = host_ruler_toggle_buffer_override(h, key, src);
  if (enabled < 0)
    return HOST_CMD_FAILED;
  printf("info ruler_command action=%s scope=buffer "
         "name=\"ruler.enabled\" enabled=%d ok=1 source=%s\n",
         fixed ? "buffer-set" : "buffer-toggle", enabled, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return HOST_CMD_OK;
}


static int host_occurrence_toggle_buffer_override(Host *h, const char *key,
                                                 const char *source) {
  HostOccurrenceOptions base;
  int i;
  int idx = -1;
  int newval;
  int enabled;

  if (!h || !key || !key[0])
    return -1;
  host_occurrence_options_resolve(h, NULL, &base);
  for (i = 0; i < h->occurrence_override_count &&
              i < HOST_OCCURRENCE_OVERRIDE_MAX; i++) {
    if (strcmp(h->occurrence_overrides[i].key, key) == 0) {
      idx = i;
      break;
    }
  }
  if (idx >= 0)
    newval = !h->occurrence_overrides[idx].enabled;
  else
    newval = !base.enabled;
  if (newval == base.enabled) {
    if (idx >= 0) {
      for (i = idx; i + 1 < h->occurrence_override_count; i++)
        h->occurrence_overrides[i] = h->occurrence_overrides[i + 1];
      h->occurrence_override_count--;
      memset(&h->occurrence_overrides[h->occurrence_override_count], 0,
             sizeof(h->occurrence_overrides[0]));
    }
  }
  else {
    if (idx < 0) {
      if (h->occurrence_override_count >= HOST_OCCURRENCE_OVERRIDE_MAX) {
        for (i = 0; i + 1 < h->occurrence_override_count; i++)
          h->occurrence_overrides[i] = h->occurrence_overrides[i + 1];
        h->occurrence_override_count = HOST_OCCURRENCE_OVERRIDE_MAX - 1;
      }
      idx = h->occurrence_override_count++;
      memset(&h->occurrence_overrides[idx], 0,
             sizeof(h->occurrence_overrides[idx]));
      snprintf(h->occurrence_overrides[idx].key,
               sizeof(h->occurrence_overrides[idx].key), "%s", key);
    }
    h->occurrence_overrides[idx].enabled = newval;
  }
  {
    HostOccurrenceOptions eff;

    host_occurrence_options_resolve(h, key, &eff);
    enabled = eff.enabled;
  }
  (void)source;
  h->redraw_needed = 1;
  return enabled;
}

static int host_occurrence_set_buffer_override(Host *h, const char *key,
                                               int want, const char *source) {
  HostOccurrenceOptions eff;

  if (!h || !key || !key[0])
    return -1;
  host_occurrence_options_resolve(h, key, &eff);
  if (eff.enabled == (want ? 1 : 0))
    return eff.enabled;
  return host_occurrence_toggle_buffer_override(h, key, source);
}

static HostCmdResult host_cmd_highlight_occurrences(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  HostOccurrenceOptions oo;
  int u = h ? h->host_active_universal_arg : 1;
  int fixed = u > 1;
  int ok;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (fixed)
    ok = host_options_set_bool_named(
        h, "core.highlight.occurrences.enabled", 1, u == 4 ? 0 : 1, src);
  else
    ok = host_options_toggle_bool_named(
        h, "core.highlight.occurrences.enabled", 1, src);
  host_occurrence_options_resolve(h, NULL, &oo);
  printf("info occurrence_command action=%s scope=profile "
         "name=\"core.highlight.occurrences.enabled\" enabled=%d ok=%d "
         "source=%s\n", fixed ? "set" : "toggle", oo.enabled, ok, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_buffer_highlight_occurrences(Host *h,
                                                           const char *arg) {
  const char *src = host_action_source(h, "command");
  char key[HOST_RULER_KEY_CAP];
  int u = h ? h->host_active_universal_arg : 1;
  int fixed = u > 1;
  int enabled;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (!host_editable_buffer_key(h, key, sizeof(key))) {
    printf("info occurrence_command action=%s scope=buffer "
           "name=\"core.highlight.occurrences.enabled\" enabled=0 ok=0 "
           "reason=not_editable no_mutation=1 source=%s\n",
           fixed ? "buffer-set" : "buffer-toggle", src);
    fflush(stdout);
    return HOST_CMD_CONTEXT;
  }
  if (fixed)
    enabled = host_occurrence_set_buffer_override(h, key, u == 4 ? 0 : 1, src);
  else
    enabled = host_occurrence_toggle_buffer_override(h, key, src);
  if (enabled < 0)
    return HOST_CMD_FAILED;
  printf("info occurrence_command action=%s scope=buffer "
         "name=\"core.highlight.occurrences.enabled\" enabled=%d ok=1 "
         "source=%s\n", fixed ? "buffer-set" : "buffer-toggle", enabled, src);
  fflush(stdout);
  h->redraw_needed = 1;
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_shrug(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  host_shrug_show(h, "command", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_say(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  host_say(h, "command", "Test of Mess.say");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_yell(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  {
    const char *src = host_action_source(h, "command");

    /* Preserve the command-source yell log contract for prompt/command/key
     * dispatch while keeping pointer clicks (Test Buf yell button) tagged
     * with their pointer source. */
    if (!src || strcmp(src, "pointer") != 0)
      src = "command";
    host_yell(h, src, "Test of Mess.yell");
  }
  return HOST_CMD_OK;
}


/* ---------- todo 151 Bred spell check word prompt/point ---------- */

static int host_spell_trim_word(const char *text, char *out, size_t cap) {
  const unsigned char *s = (const unsigned char *)(text ? text : "");
  size_t n;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  while (*s == ' ' || *s == '\t' || *s == '\r' || *s == '\n')
    s++;
  n = strlen((const char *)s);
  while (n > 0 && (s[n - 1] == ' ' || s[n - 1] == '\t' ||
                   s[n - 1] == '\r' || s[n - 1] == '\n'))
    n--;
  if (n >= cap)
    n = cap - 1;
  memcpy(out, s, n);
  out[n] = '\0';
  return (int)n;
}

static const char *host_spell_context_name(const Host *h) {
  if (h && h->svc)
    return "service";
  if (h && h->core)
    return "core";
  return "host";
}

static int host_spell_emit_result(Host *h, HostSpellResult *res,
                                  const char *mode, const char *source,
                                  const char *surface, int line, int col) {
  const char *status = host_spell_status_name(res->status);
  const char *reason = res->reason && res->reason[0] ? res->reason : "-";

  printf("info spell_check mode=%s surface=%s context=%s result=%s status=%s "
         "word_len=%d suggestions=%d alternatives=%d truncated=%d reason=%s "
         "line=%d col=%d no_raw_word=1 source=%s\n",
         mode ? mode : "at-point", surface ? surface : "-",
         host_spell_context_name(h), status, status, res->word_len,
         res->total_suggestions, res->alternatives, res->truncated, reason,
         line, col, source ? source : "command");
  fflush(stdout);
  if (res->status == HOST_SPELL_OK)
    host_say(h, "spell", res->message);
  else
    host_yell(h, "spell", res->message);
  h->redraw_needed = 1;
  return 1;
}

static void host_spell_no_word(Host *h, const char *mode, const char *source,
                               const char *surface, int line, int col,
                               const char *reason) {
  printf("info spell_check mode=%s surface=%s context=%s result=noop "
         "status=unknown word_len=0 suggestions=0 alternatives=0 truncated=0 "
         "reason=%s line=%d col=%d no_raw_word=1 source=%s\n",
         mode ? mode : "at-point", surface ? surface : "-",
         host_spell_context_name(h), reason ? reason : "no_word", line, col,
         source ? source : "command");
  fflush(stdout);
  host_yell(h, "spell", "??");
  h->redraw_needed = 1;
}

static const char *host_spell_service_line_at(Host *h,
                                              const ServiceViewEntry *e,
                                              int line,
                                              size_t *len_out) {
  const char *text;
  size_t p;
  size_t len;

  if (len_out)
    *len_out = 0;
  if (!e)
    return NULL;
  if (line < 0)
    line = 0;
  if (e->has_buffer_text && e->text) {
    text = e->text;
    len = strlen(text);
    p = 0;
    while (line > 0) {
      const char *nl = strchr(text + p, '\n');

      if (!nl)
        return NULL;
      p = (size_t)(nl - text) + 1;
      line--;
    }
    {
      size_t end = p;

      while (end < len && text[end] != '\n')
        end++;
      if (end > p && text[end - 1] == '\r')
        end--;
      if (len_out)
        *len_out = end - p;
      return text + p;
    }
  }
  text = host_entry_line_for_render(h, e, line);
  if (!text)
    return NULL;
  if (len_out)
    *len_out = strlen(text);
  return text;
}

static int host_spell_core_line(Host *h, const char **line_out,
                                size_t *len_out, int *line_no_out,
                                int *col_out) {
  const char *text;
  size_t len;
  size_t pt;
  size_t start;
  size_t end;
  size_t p;
  int line = 0;
  int col = 0;

  if (!h || !h->core)
    return 0;
  text = slice_current_text(h->core);
  if (!text)
    return 0;
  len = strlen(text);
  pt = slice_point(h->core);
  if (pt > len)
    pt = len;
  start = pt;
  while (start > 0 && text[start - 1] != '\n')
    start--;
  end = pt;
  while (end < len && text[end] != '\n')
    end++;
  if (end > start && text[end - 1] == '\r')
    end--;
  for (p = 0; p < start; p++)
    if (text[p] == '\n')
      line++;
  p = start;
  while (p < pt && p < end) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, end, p, &cp, &valid);

    if (step < 1)
      step = 1;
    p += step;
    col++;
  }
  *line_out = text + start;
  *len_out = end - start;
  *line_no_out = line;
  *col_out = col;
  return 1;
}

static HostCmdResult host_spell_at_point(Host *h, const char *mode,
                                         const char *source) {
  char word[HOST_SPELL_WORD_CAP];
  HostSpellResult res;
  const char *surface;
  const char *src;
  int line = -1;
  int col = 0;
  int click_ctx = 0;
  int click_line = -1;
  int click_col = 0;
  int have = 0;

  if (!h)
    return HOST_CMD_CONTEXT;
  src = source ? source : host_action_source(h, "command");
  surface = host_command_surface_name(h);
  if (strcmp(mode ? mode : "", "click") == 0) {
    if (host_context_menu_click_target(h, &click_line, &click_col))
      click_ctx = 1;
    printf("info spell_click surface=%s context=%s context_menu=%s "
           "fallback=%s no_mutation=1 source=%s\n",
           surface, host_spell_context_name(h),
           click_ctx ? "click" : "none", click_ctx ? "none" : "point", src);
    fflush(stdout);
  }
  if (h->svc) {
    const ServiceViewEntry *e = host_focused_entry(h);
    size_t llen = 0;
    const char *lt;

    if (!e || !host_entry_is_editable(e)) {
      host_spell_no_word(h, mode, src, surface, 0, 0, "not_editable");
      return HOST_CMD_NOOP;
    }
    if (click_ctx) {
      line = click_line;
      col = click_col;
    }
    else {
      line = e->point_line >= 0 ? e->point_line : 0;
      col = e->point_col >= 0 ? e->point_col : 0;
    }
    lt = host_spell_service_line_at(h, e, line, &llen);
    have = lt && lt != NULL &&
           host_spell_word_at_point(lt, llen, col, word, sizeof(word));
  }
  else if (h->core) {
    const char *lt = NULL;
    size_t llen = 0;

    if (host_special_on_active_pane(h) ||
        host_utility_on_active_pane(h)) {
      host_spell_no_word(h, mode, src, surface, 0, 0, "not_editable");
      return HOST_CMD_NOOP;
    }
    if (host_spell_core_line(h, &lt, &llen, &line, &col))
      have = host_spell_word_at_point(lt, llen, col, word, sizeof(word));
  }
  else {
    host_spell_no_word(h, mode, src, surface, 0, 0, "no_context");
    return HOST_CMD_NOOP;
  }
  if (!have) {
    host_spell_no_word(h, mode, src, surface, line, col, "no_word");
    return HOST_CMD_OK;
  }
  host_spell_check(word, &res);
  (void)host_spell_emit_result(h, &res, mode, src, surface, line, col);
  return HOST_CMD_OK;
}

int host_spell_prompt_check(Host *h, const char *text) {
  char word[HOST_SPELL_WORD_CAP];
  HostSpellResult res;

  if (!h)
    return 0;
  host_spell_trim_word(text, word, sizeof(word));
  host_spell_check(word, &res);
  (void)host_spell_emit_result(h, &res, "prompt", "prompt",
                               host_command_surface_name(h), -1, 0);
  printf("info host_prompt_result kind=spell-check action=submit ok=1 "
         "result=%s word_len=%d suggestions=%d alternatives=%d truncated=%d "
         "no_raw_word=1\n",
         host_spell_status_name(res.status), res.word_len,
         res.total_suggestions, res.alternatives, res.truncated);
  fflush(stdout);
  return 1;
}

static HostCmdResult host_cmd_spell_word(Host *h, const char *arg) {
  const char *src;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  src = host_action_source(h, "command");
  host_prompt_open(h, "spell-check", "", "", "", "");
  printf("info spell_command mode=prompt action=open source=%s\n", src);
  fflush(stdout);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_spell_at_point(Host *h, const char *arg) {
  const char *mode = arg && strcmp(arg, "click") == 0 ? "click" : "at-point";

  return host_spell_at_point(h, mode, host_action_source(h, "command"));
}


static HostCmdResult host_cmd_messages(Host *h, const char *arg) {
  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  return host_messages_open(h, "command") ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_open(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker_details(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_show_details(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker_refresh(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker_stop(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_stop(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker_show_details(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_show_details(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static HostCmdResult host_cmd_docker_show_details_other(Host *h,
                                                        const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  return host_docker_show_details_other(h, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}


static const ServiceViewEntry *host_top_focused_entry(Host *h) {
  const ServiceViewEntry *e;

  if (!h || !h->svc)
    return NULL;
  e = host_focused_entry(h);
  return host_entry_is_processes(e) ? e : NULL;
}


static HostCmdResult host_cmd_top(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *open_in = NULL;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "split") == 0 || strcmp(arg, "current") == 0)
      open_in = arg;
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_open(h, open_in, NULL, src) ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_top_move(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int delta = arg && strcmp(arg, "previous") == 0 ? -1 : 1;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_move(h, delta, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_top_sort(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_sort(h, arg ? arg : "cpu_pct", NULL, 0, 0, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_top_filter(Host *h, const char *arg) {
  const ServiceViewEntry *e = host_top_focused_entry(h);

  (void)arg;
  if (!e)
    return HOST_CMD_CONTEXT;
  host_prompt_open(h, "top-filter", e->id ? e->id : "", e->id ? e->id : "",
                   "", "");
  return HOST_CMD_OK;
}


static HostCmdResult host_cmd_top_clear_filter(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_clear_filter(h, src) ? HOST_CMD_OK
                                             : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_top_refresh(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_refresh(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}


static HostCmdResult host_cmd_top_close(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_close(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_command(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *mode = NULL;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "full") == 0 || strcmp(arg, "comm") == 0)
      mode = arg;
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_command(h, mode, src) ? HOST_CMD_OK
                                                     : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_attribution(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int visible = 0;
  int has_visible = 0;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "show") == 0 || strcmp(arg, "on") == 0) {
      visible = 1;
      has_visible = 1;
    }
    else if (strcmp(arg, "hide") == 0 || strcmp(arg, "off") == 0) {
      visible = 0;
      has_visible = 1;
    }
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_attribution(h, visible, has_visible, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_cpu_lines(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int visible = 0;
  int has_visible = 0;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "show") == 0 || strcmp(arg, "per_cpu") == 0 ||
        strcmp(arg, "on") == 0) {
      visible = 1;
      has_visible = 1;
    }
    else if (strcmp(arg, "hide") == 0 || strcmp(arg, "aggregate") == 0 ||
             strcmp(arg, "off") == 0) {
      visible = 0;
      has_visible = 1;
    }
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_cpu_lines(h, visible, has_visible, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_mem_lines(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int visible = 0;
  int has_visible = 0;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "show") == 0 || strcmp(arg, "on") == 0) {
      visible = 1;
      has_visible = 1;
    }
    else if (strcmp(arg, "hide") == 0 || strcmp(arg, "off") == 0) {
      visible = 0;
      has_visible = 1;
    }
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_mem_lines(h, visible, has_visible, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_pause(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int paused = 0;
  int has_paused = 0;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "on") == 0 || strcmp(arg, "pause") == 0 ||
        strcmp(arg, "paused") == 0) {
      paused = 1;
      has_paused = 1;
    }
    else if (strcmp(arg, "off") == 0 || strcmp(arg, "resume") == 0 ||
             strcmp(arg, "unpaused") == 0) {
      paused = 0;
      has_paused = 1;
    }
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_pause(h, paused, has_paused, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_toggle_tree(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int visible = 0;
  int has_visible = 0;

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && arg[0]) {
    if (strcmp(arg, "show") == 0 || strcmp(arg, "on") == 0 ||
        strcmp(arg, "tree") == 0) {
      visible = 1;
      has_visible = 1;
    }
    else if (strcmp(arg, "hide") == 0 || strcmp(arg, "off") == 0 ||
             strcmp(arg, "flat") == 0) {
      visible = 0;
      has_visible = 1;
    }
    else
      return HOST_CMD_FAILED;
  }
  return host_processes_toggle_tree(h, visible, has_visible, src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_detail(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  if (arg && strcmp(arg, "close") == 0)
    return host_processes_detail_close(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
  if (arg && strcmp(arg, "next") == 0)
    return host_processes_detail_scroll(h, 1, src) ? HOST_CMD_OK
                                                  : HOST_CMD_FAILED;
  if (arg && strcmp(arg, "previous") == 0)
    return host_processes_detail_scroll(h, -1, src) ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
  return host_processes_detail_toggle(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_copy(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_copy(h, arg && arg[0] ? arg : "pid", src)
             ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_focus_session(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_request_focus_session(h, src) ? HOST_CMD_OK
                                                      : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_open_log(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_request_open_log(h, src) ? HOST_CMD_OK
                                                 : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_close_log(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_log_close(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_top_signal(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!host_top_focused_entry(h))
    return HOST_CMD_CONTEXT;
  return host_processes_request_signal(h, NULL, src) ? HOST_CMD_OK
                                                    : HOST_CMD_FAILED;
}


/* Todo 039 VC/Git command handlers: dispatch to the bounded host VC viewer
 * which sends read-only service vc requests; only the scoped single-hunk
 * apply action mutates the worktree. vc status matches Bred by running
 * `git status` in the normal shell-run output view; vc push matches Bred by
 * running the `push` shell command through the normal shell-run output view. */
static HostCmdResult host_cmd_vc_diff(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  char path[HOST_VC_PATH_CAP];
  char mode[16];
  const char *p = NULL;
  const char *m = NULL;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  path[0] = '\0';
  mode[0] = '\0';
  if (arg && arg[0]) {
    const char *sp = strchr(arg, ' ');
    size_t n = sp ? (size_t)(sp - arg) : strlen(arg);

    if (n >= sizeof(path))
      n = sizeof(path) - 1;
    memcpy(path, arg, n);
    path[n] = '\0';
    if (sp && sp[1]) {
      snprintf(mode, sizeof(mode), "%.15s", sp + 1);
      if (strcmp(mode, "head") != 0 && strcmp(mode, "unstaged") != 0 &&
          strcmp(mode, "staged") != 0)
        return HOST_CMD_FAILED;
    }
    p = path;
    m = mode[0] ? mode : NULL;
  }
  if (!p) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *e = service_active_entry(v);

    if (e && host_entry_is_editable(e) &&
        e->buffer_name && e->buffer_name[0] &&
        strcmp(e->buffer_name, "*scratch*") != 0) {
      snprintf(path, sizeof(path), "%s", e->buffer_name);
      p = path;
    }
  }
  return host_vc_start_ex_public(h, "diff", p ? p : "", m ? m : "head",
                                 "file", "", -1, 0, src)
             ? HOST_CMD_OK
             : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_equal(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int branch = h && h->host_active_universal_arg != 1;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_equal(h, branch ? 1 : 0, src) ? HOST_CMD_OK
                                                       : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_equal_branch(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_equal(h, 1, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_commit(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int dir = arg && strcmp(arg, "prev") == 0 ? 1 : -1;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_vc_active(h)) {
    host_yell(h, src, "VC: no view");
    return HOST_CMD_NOOP;
  }
  (void)host_vc_commit_step(h, dir, src);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_vc_status(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_status_shell(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_log(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *range = h->host_active_universal_arg == 4 ? "main..HEAD" : "";

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_log(h, "full", "", range, 0, src) ? HOST_CMD_OK
                                                          : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_log_one_line(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  const char *range = h->host_active_universal_arg == 4 ? "main..HEAD" : "";

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_log(h, "one-line", "", range, 0, src) ? HOST_CMD_OK
                                                              : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_log_search(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_open_log_search_prompt(h, "full", src) ? HOST_CMD_OK
                                                       : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_log_search_one_line(Host *h,
                                                     const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_open_log_search_prompt(h, "one-line", src) ? HOST_CMD_OK
                                                           : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_refresh(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_vc_refresh(h, src)) {
    host_yell(h, src, "VC: no view");
    return HOST_CMD_NOOP;
  }
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_vc_hunk(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int delta = arg && strcmp(arg, "prev") == 0 ? -1 : 1;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_vc_active(h)) {
    host_yell(h, src, "VC: no view");
    return HOST_CMD_NOOP;
  }
  (void)host_vc_hunk_move(h, delta, src);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_vc_open(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_open_source(h, 0, 0, 0, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_apply(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!host_vc_active(h)) {
    host_yell(h, src, "VC: no view");
    return HOST_CMD_NOOP;
  }
  return host_vc_apply_hunk(h, 0, src) ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_push(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  char fields[256];
  int ok;
  int response_ok;
  const char *code;

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  snprintf(fields, sizeof(fields),
           "\"surface\":\"shell\",\"action\":\"run\","
           "\"command\":\"push\"");
  ok = host_send_window_request(h, "shell-run", fields);
  response_ok = service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  printf("info vc_push ok=%d response_ok=%d code=%s source=%s\n",
         ok, response_ok, code ? code : "", src);
  fflush(stdout);
  return ok && response_ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_annotate(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_annotate(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_branch(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_branch(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_branch_op(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int ok = 0;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg)
    return HOST_CMD_FAILED;
  if (strcmp(arg, "add") == 0)
    ok = host_vc_branch_add_prompt(h, src);
  else if (strcmp(arg, "main") == 0)
    ok = host_vc_branch_select_main(h, src);
  else if (strcmp(arg, "*") == 0)
    ok = host_vc_branch_select_current(h, src);
  else if (strcmp(arg, "switch") == 0)
    ok = host_vc_branch_switch_selected(h, src);
  else if (strcmp(arg, "update") == 0)
    ok = host_vc_branch_update(h, src);
  return ok ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_commit_message(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_vc_open_commit_prompt(h, src);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_vc_reset(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  host_vc_open_reset_prompt(h, src);
  return HOST_CMD_OK;
}

static HostCmdResult host_cmd_vc_show(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_show_head(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_main(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_main(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_pull(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_pull(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_stash(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int ok = 0;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg || strcmp(arg, "all") == 0)
    ok = host_vc_stash_all(h, src);
  else if (strcmp(arg, "apply") == 0)
    ok = host_vc_stash_apply_top(h, src);
  else if (strcmp(arg, "drop") == 0)
    ok = host_vc_stash_drop_top(h, src);
  else if (strcmp(arg, "enumerate") == 0)
    ok = host_vc_request_stash(h, src);
  else if (strcmp(arg, "pop") == 0)
    ok = host_vc_stash_pop(h, src);
  return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_stash_selected(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int ok = 0;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg)
    return HOST_CMD_FAILED;
  if (strcmp(arg, "open") == 0)
    ok = host_vc_stash_open_selected(h, src);
  else if (strcmp(arg, "apply") == 0)
    ok = host_vc_stash_apply_selected(h, src);
  else if (strcmp(arg, "drop") == 0)
    ok = host_vc_stash_drop_selected(h, src);
  return ok ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_hub(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_hub(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_hub_json(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_hub_json(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_prs(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_prs(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_prs_json(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_request_prs_json(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_review(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  return host_vc_review_start(h, src) ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static HostCmdResult host_cmd_vc_hub_action(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int ok = 0;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg || !arg[0])
    return HOST_CMD_FAILED;
  if (strcmp(arg, "next") == 0 || strcmp(arg, "prev") == 0) {
    int delta = strcmp(arg, "next") == 0 ? 1 : -1;
    const ServiceVcResult *r = &h->vc.result;

    if (!host_vc_active(h) || !r->ok || r->n_lines <= 0)
      return HOST_CMD_NOOP;
    h->vc.cursor_line += delta;
    if (h->vc.cursor_line < 0)
      h->vc.cursor_line = 0;
    if (h->vc.cursor_line >= r->n_lines)
      h->vc.cursor_line = r->n_lines - 1;
    host_vc_scroll_to(h, h->vc.cursor_line, "select", 0, src);
    return HOST_CMD_OK;
  }
  if (strcmp(arg, "mark done") == 0) {
    const ServiceVcResult *r = &h->vc.result;
    int idx = h->vc.cursor_line;

    if (!host_vc_active(h) || !r->ok || !r->web_rows || idx < 0 ||
        idx >= r->n_web_rows || !r->web_rows[idx].id ||
        !r->web_rows[idx].id[0]) {
      host_yell(h, src, "Missing thread ID");
      return HOST_CMD_NOOP;
    }
    host_prompt_open(h, "vc-hub-done-confirm", r->web_rows[idx].id, "", "",
                     "");
    return HOST_CMD_OK;
  }
  ok = host_vc_hub_selected_action(h, arg, src);
  return ok ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_prs_action(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");
  int ok = 0;

  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (!arg || !arg[0])
    return HOST_CMD_FAILED;
  if (strcmp(arg, "next") == 0 || strcmp(arg, "prev") == 0) {
    int delta = strcmp(arg, "next") == 0 ? 1 : -1;
    const ServiceVcResult *r = &h->vc.result;

    if (!host_vc_active(h) || !r->ok || r->n_lines <= 0)
      return HOST_CMD_NOOP;
    h->vc.cursor_line += delta;
    if (h->vc.cursor_line < 0)
      h->vc.cursor_line = 0;
    if (h->vc.cursor_line >= r->n_lines)
      h->vc.cursor_line = r->n_lines - 1;
    host_vc_scroll_to(h, h->vc.cursor_line, "select", 0, src);
    return HOST_CMD_OK;
  }
  ok = host_vc_prs_selected_action(h, arg, src);
  return ok ? HOST_CMD_OK : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_vc_close(Host *h, const char *arg) {
  const char *src = host_action_source(h, "command");

  (void)arg;
  if (!h->svc)
    return HOST_CMD_CONTEXT;
  if (host_vc_active(h)) {
    host_vc_cancel_ui(h, src);
    return HOST_CMD_OK;
  }
  printf("info vc_cancel kind= in_flight=0 ok=1 source=%s\n", src);
  fflush(stdout);
  return HOST_CMD_NOOP;
}

/* Truthful source metadata for Describe Key / `s` -> source (todo 131).
 * Built-in registry entries live in host-wayland/host_commands.c in the
 * static host_commands[] table. Per-entry line numbers are not stored, so the
 * line stays explicitly unavailable (0) rather than fabricated. Profile
 * commands are declarative JSON with no host source location yet. */
void host_command_source_info(const Host *h, const HostCommand *cmd,
                              char *file, size_t file_cap, int *line,
                              char *symbol, size_t symbol_cap) {
  int total = 0;
  const HostCommand *table = host_command_table(&total);

  (void)h;
  if (file && file_cap)
    file[0] = '\0';
  if (line)
    *line = 0;
  if (symbol && symbol_cap)
    symbol[0] = '\0';
  if (!cmd || !table)
    return;
  if (cmd >= table && cmd < table + total) {
    if (file && file_cap)
      snprintf(file, file_cap, "%s", "host-wayland/host_commands.c");
    if (line)
      *line = 0;
    if (symbol && symbol_cap)
      snprintf(symbol, symbol_cap, "%s", "host_commands[]");
  }
}

/* ---------- todo 160: Bred-style right-click context menu ---------- */

static const char *host_context_entry_surface(const ServiceViewEntry *e) {
  if (!e)
    return "service";
  if (e->has_builtin && e->builtin_surface) {
    int dk = host_special_kind_for_surface(e->builtin_surface);

    if (dk == HOST_SPECIAL_VIEW_DOCKER)
      return "docker";
    if (dk == HOST_SPECIAL_VIEW_DOCKER_DETAILS)
      return "docker-details";
  }
  if (host_entry_is_dir(e))
    return "dir";
  if (host_entry_is_code(e))
    return "code";
  if (host_entry_is_editable(e))
    return "editable";
  if (host_entry_is_output(e))
    return "output";
  if (host_entry_is_processes(e))
    return "processes";
  if (host_entry_is_markdown(e))
    return "markdown";
  return "service";
}

static HostContextMenuItem *host_context_add_item(HostContextMenu *m,
                                                  int kind,
                                                  const char *name,
                                                  const char *cmd) {
  HostContextMenuItem *it;

  if (!m || m->n_items >= HOST_CONTEXT_MENU_MAX_ITEMS)
    return NULL;
  it = &m->items[m->n_items++];
  memset(it, 0, sizeof(*it));
  it->kind = kind;
  it->enabled = 1;
  if (name)
    snprintf(it->name, sizeof(it->name), "%s", name);
  if (cmd)
    snprintf(it->cmd, sizeof(it->cmd), "%s", cmd);
  return it;
}

static void host_context_add_separator(HostContextMenu *m) {
  HostContextMenuItem *it;

  if (!m || m->n_items <= 0)
    return;
  if (m->items[m->n_items - 1].kind == HOST_CONTEXT_ITEM_SEPARATOR)
    return;
  it = host_context_add_item(m, HOST_CONTEXT_ITEM_SEPARATOR, "", "");
  if (it)
    it->enabled = 0;
}

static int host_context_cmd_available(Host *h, const char *surface,
                                      const char *cmd, const char **out_key,
                                      int *out_ctx_ok) {
  const HostCommand *c = host_command_find_name(h, cmd);

  if (out_key)
    *out_key = "";
  if (out_ctx_ok)
    *out_ctx_ok = 0;
  if (!c)
    return 0;
  if (out_key)
    *out_key = c->key ? c->key : "";
  if (out_ctx_ok)
    *out_ctx_ok = host_command_matches_surface(c, h, surface ? surface : "service");
  return 1;
}

static int host_context_item_from_cmd(Host *h, HostContextMenu *m,
                                      const char *surface, const char *name,
                                      const char *cmd, int state_ok) {
  HostContextMenuItem *it;
  const char *key = "";
  int ctx_ok = 0;
  int found;

  it = host_context_add_item(m, HOST_CONTEXT_ITEM_ITEM, name, cmd);
  if (!it)
    return 0;
  found = host_context_cmd_available(h, surface, cmd, &key, &ctx_ok);
  if (key && key[0])
    snprintf(it->key, sizeof(it->key), "%s", key);
  it->enabled = found && ctx_ok && state_ok;
  return it->enabled;
}

static int host_context_cmd_is_run(const char *cmd) {
  return cmd &&
         (strcmp(cmd, "run this line") == 0 ||
          strcmp(cmd, "run this line in other pane") == 0 ||
          strcmp(cmd, "run this code in shell") == 0 ||
          strcmp(cmd, "run this code in other pane") == 0);
}

/* Code-buffer context menu exposes the editable run commands on the clicked
 * transcript/prompt target even though direct key dispatch keeps rejecting
 * non-editable Code views. */
static int host_context_run_item_from_cmd(Host *h, HostContextMenu *m,
                                          const char *surface, const char *name,
                                          const char *cmd, int state_ok,
                                          int code_surface_ok) {
  HostContextMenuItem *it;
  const char *key = "";
  int ctx_ok = 0;
  int found;

  it = host_context_add_item(m, HOST_CONTEXT_ITEM_ITEM, name, cmd);
  if (!it)
    return 0;
  found = host_context_cmd_available(h, surface, cmd, &key, &ctx_ok);
  if (found && code_surface_ok && host_context_cmd_is_run(cmd))
    ctx_ok = 1;
  if (key && key[0])
    snprintf(it->key, sizeof(it->key), "%s", key);
  it->enabled = found && ctx_ok && state_ok;
  return it->enabled;
}

static int host_context_entry_has_selection(Host *h,
                                            const ServiceViewEntry *e) {
  if (h && h->svc) {
    if (!e || !e->has_mark || !e->mark_active)
      return 0;
    if (e->has_point_offset)
      return e->mark != e->point_offset;
    return 1;
  }
  if (h && h->core)
    return slice_has_mark(h->core) && slice_mark_active(h->core) &&
           slice_mark(h->core) != slice_point(h->core);
  return 0;
}

static int host_context_clipboard_available(const Host *h) {
  if (!h)
    return 0;
  if (h->clipboard_text && h->clipboard_len > 0)
    return 1;
  if (h->selection_available && h->selection_offer)
    return 1;
  return 0;
}

static int host_context_fence_open(const char *line, char *out_ch,
                                   int *out_run) {
  int indent = 0;
  const char *p = line ? line : "";
  char ch;
  int run = 0;

  while (*p == ' ' || *p == '\t') {
    indent++;
    p++;
  }
  if (!*p || indent > 3)
    return 0;
  ch = *p;
  if (ch != '`' && ch != '~')
    return 0;
  while (p[run] == ch)
    run++;
  if (run < 3)
    return 0;
  if (ch == '`' && strchr(p + run, '`') != NULL)
    return 0;
  if (out_ch)
    *out_ch = ch;
  if (out_run)
    *out_run = run;
  return 1;
}

static int host_context_fence_close(const char *line, char ch, int run) {
  int indent = 0;
  const char *p = line ? line : "";
  int r = 0;

  while (*p == ' ' || *p == '\t') {
    indent++;
    p++;
  }
  if (!*p || indent > 3)
    return 0;
  while (p[r] == ch)
    r++;
  if (r < run)
    return 0;
  for (; p[r]; r++)
    if (p[r] != ' ' && p[r] != '\t')
      return 0;
  return 1;
}

static int host_context_style_has_code(const char *style) {
  const char *p;
  size_t n = 5;

  if (!style || !style[0])
    return 0;
  p = style;
  while (*p) {
    while (*p == ' ' || *p == '\t')
      p++;
    if (!*p)
      break;
    if (strncmp(p, "code", 4) == 0 && (p[4] == '\0' || p[4] == ' ' ||
                                       p[4] == '\t'))
      return 1;
    while (*p && *p != ' ' && *p != '\t')
      p++;
  }
  (void)n;
  return 0;
}

/* Code prompt input hit -> logical line, display column and byte offset.
 * Bred exposes the prompt as an editable Markdown CodeMirror editor, so its
 * context menu runs the clicked prompt line or Markdown code. */
static size_t host_context_prompt_click_off(const char *text, size_t len,
                                            size_t start, size_t end,
                                            int target_col) {
  size_t pos;
  int col = 0;

  if (start > len)
    start = len;
  if (end > len)
    end = len;
  if (end < start)
    end = start;
  if (target_col <= 0)
    return start;
  pos = start;
  while (pos < end) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, end, pos, &cp, &valid);
    int w;

    if (step < 1)
      step = 1;
    w = host_cp_display_width(cp, valid);
    if (w < 0)
      w = 0;
    if (col + w > target_col)
      break;
    col += w;
    pos += step;
  }
  return pos > end ? end : pos;
}

static void host_context_prompt_line_at(const char *text, size_t len,
                                        int want_line, size_t *out_start,
                                        size_t *out_end, int *out_found) {
  size_t pos = 0;
  int line = 0;
  size_t start = 0;

  if (out_found)
    *out_found = 0;
  if (out_start)
    *out_start = 0;
  if (out_end)
    *out_end = 0;
  if (!text)
    text = "";
  if (want_line < 0)
    want_line = 0;
  while (line <= want_line) {
    start = pos;
    while (pos < len && text[pos] != '\n')
      pos++;
    if (line == want_line) {
      if (out_start)
        *out_start = start;
      if (out_end)
        *out_end = pos;
      if (out_found)
        *out_found = 1;
      return;
    }
    if (pos >= len)
      break;
    pos++;
    line++;
  }
  if (out_start)
    *out_start = len;
  if (out_end)
    *out_end = len;
}

static int host_context_inline_code_at_text(const char *line, size_t len,
                                            int col, int require_col,
                                            char *out, size_t cap) {
  size_t i = 0;
  int disp = 0;

  if (!line)
    line = "";
  while (i < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step;
    int w;

    if (line[i] != '`') {
      step = host_utf8_decode(line, len, i, &cp, &valid);
      if (step < 1)
        step = 1;
      w = host_cp_display_width(cp, valid);
      if (w < 0)
        w = 0;
      disp += w;
      i += step;
      continue;
    }
    {
      size_t start = i;
      int start_disp = disp;
      int run = 0;
      size_t content_start;
      size_t j;
      size_t close_start = 0;
      size_t close_end = 0;
      int close_disp = 0;
      int found = 0;

      while (i < len && line[i] == '`') {
        run++;
        i++;
        disp++;
      }
      content_start = i;
      j = i;
      close_disp = disp;
      while (j < len) {
        if (line[j] == '`') {
          int cr = 0;
          size_t cs = j;

          while (j < len && line[j] == '`') {
            cr++;
            j++;
            close_disp++;
          }
          if (cr == run) {
            close_start = cs;
            close_end = j;
            found = 1;
            break;
          }
        }
        else {
          step = host_utf8_decode(line, len, j, &cp, &valid);
          if (step < 1)
            step = 1;
          w = host_cp_display_width(cp, valid);
          if (w < 0)
            w = 0;
          close_disp += w;
          j += step;
        }
      }
      (void)start_disp;
      if (found) {
        if (!require_col || (col >= start_disp && col < close_disp)) {
          size_t n = close_start > content_start
                         ? close_start - content_start
                         : 0;
          if (n >= cap)
            return 0;
          memcpy(out, line + content_start, n);
          out[n] = '\0';
          return 1;
        }
        i = close_end;
        disp = close_disp;
      }
      else {
        (void)start;
        break;
      }
    }
  }
  return 0;
}

/* Count logical lines in prompt/transcript text (at least one). */
static int host_context_text_line_count(const char *text, size_t len) {
  int n = 1;
  size_t i;

  if (!text)
    return 1;
  for (i = 0; i < len; i++)
    if (text[i] == '\n')
      n++;
  return n;
}

static int host_context_copy_trimmed_line(const char *text, size_t len,
                                          int want_line, char *out,
                                          size_t cap) {
  size_t ls = 0, le = 0;
  int found = 0;

  if (out && cap > 0)
    out[0] = '\0';
  host_context_prompt_line_at(text, len, want_line, &ls, &le, &found);
  if (!found)
    return 0;
  if (le > ls && text[le - 1] == '\r')
    le--;
  if (le - ls >= cap)
    return 0;
  memcpy(out, text + ls, le - ls);
  out[le - ls] = '\0';
  return 1;
}

static int host_context_fence_code_text(const char *text, size_t len, int line,
                                        char *out, size_t cap) {
  int total = host_context_text_line_count(text, len);
  int li = 0;
  char linebuf[4097];

  if (out && cap > 0)
    out[0] = '\0';
  while (li < total) {
    char ch = 0;
    int run = 0;
    int open, close_li = -1, block_end;
    int j;
    size_t used = 0;

    if (!host_context_copy_trimmed_line(text, len, li, linebuf,
                                        sizeof(linebuf)))
      return 0;
    if (!host_context_fence_open(linebuf, &ch, &run)) {
      li++;
      continue;
    }
    open = li;
    j = li + 1;
    while (j < total && j - open <= 2048) {
      if (!host_context_copy_trimmed_line(text, len, j, linebuf,
                                          sizeof(linebuf)))
        break;
      if (host_context_fence_close(linebuf, ch, run)) {
        close_li = j;
        break;
      }
      j++;
    }
    block_end = close_li >= 0 ? close_li : total - 1;
    if (line >= open && line <= block_end) {
      int content_end = close_li >= 0 ? close_li : total;
      int k;

      for (k = open + 1; k < content_end; k++) {
        size_t ls = 0, le = 0;
        int found = 0;
        size_t n;

        host_context_prompt_line_at(text, len, k, &ls, &le, &found);
        if (!found)
          break;
        if (le > ls && text[le - 1] == '\r')
          le--;
        n = le - ls;
        if (used + n + (used ? 1 : 0) >= cap)
          return 0;
        if (used)
          out[used++] = '\n';
        memcpy(out + used, text + ls, n);
        used += n;
      }
      out[used] = '\0';
      return 1;
    }
    if (close_li < 0)
      return 0;
    li = close_li + 1;
  }
  return 0;
}

/* Extract fenced or inline code from prompt/Markdown text at logical
 * line/display column. Bounded by cap; returns 1 on code found. */
static int host_context_markdown_code_text(const char *text, size_t len,
                                           int line, int col,
                                           char *out, size_t cap) {
  char lcopy[4097];
  size_t ls = 0, le = 0;
  int found = 0;

  if (out && cap > 0)
    out[0] = '\0';
  if (!text)
    text = "";
  if (host_context_fence_code_text(text, len, line, out, cap))
    return 1;
  host_context_prompt_line_at(text, len, line, &ls, &le, &found);
  if (!found)
    return 0;
  if (le > ls && text[le - 1] == '\r')
    le--;
  if (le - ls >= sizeof(lcopy))
    return 0;
  memcpy(lcopy, text + ls, le - ls);
  lcopy[le - ls] = '\0';
  return host_context_inline_code_at_text(lcopy, strlen(lcopy), col, 1, out,
                                          cap);
}

static int host_context_prompt_click_target(Host *h, const ServicePane *p,
                                            int bx, int by, int *out_line,
                                            int *out_col, int *out_offset) {
  HostPromptPanelGeom g;
  int s;
  int win_w, win_h;
  int row;
  int visual_row;
  int raw;
  double cw;
  size_t len, start = 0, end = 0, off;
  size_t line_start;
  char copy[sizeof(h->host_prompt_text)];
  int k;

  if (!h || !p || !host_prompt_panel_kind(h) ||
      !host_prompt_on_pane(h, p))
    return 0;
  if (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
      strcmp(h->host_prompt_kind, "code-steer") != 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  win_w = h->width * s;
  win_h = h->height * s;
  memset(&g, 0, sizeof(g));
  if (!host_prompt_panel_geom_for_pane(h, p, win_w, win_h, &g))
    return 0;
  if (g.input_rows <= 0 || by < g.input_y0 || by >= g.input_y1 ||
      bx < g.input_x0 || bx >= g.input_x1)
    return 0;
  row = (by - g.input_y0) / (g.line_h > 0 ? g.line_h : 1);
  visual_row = g.input_scroll_line + row;
  cw = h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s;
  raw = (int)floor(((double)bx - (double)g.input_text_x0) / cw);
  if (raw < 0)
    raw = 0;
  snprintf(copy, sizeof(copy), "%s", h->host_prompt_text);
  len = strlen(copy);
  host_prompt_visual_row_bounds(copy, len, g.input_cols, visual_row, &start,
                                &end);
  off = host_context_prompt_click_off(copy, len, start, end, raw);
  line_start = off;
  while (line_start > 0 && copy[line_start - 1] != '\n')
    line_start--;
  k = 0;
  {
    size_t q;
    for (q = 0; q < line_start; q++)
      if (copy[q] == '\n')
        k++;
  }
  *out_line = k;
  *out_col = display_width_segment(copy + line_start, off - line_start, NULL);
  *out_offset = (int)off;
  return 1;
}

static int host_context_code_view_click_target(Host *h, const ServiceView *v,
                                               const ServicePane *p,
                                               const ServiceViewEntry *ae,
                                               int bx, int by, int *out_line,
                                               int *out_col, int *out_has) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int cell_row;
  int content_start;
  int line;
  int x0, x1, text_x0, text_x1, left;
  int scroll_x = 0;
  const ServiceRow *sr;
  int line_h;

  *out_line = 0;
  *out_col = 0;
  *out_has = 0;
  if (!h || !v || !p || !ae || !host_entry_is_code(ae))
    return 0;
  if (h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  line_h = h->line_h;
  cell_row = (by - h->content_top) / line_h;
  content_start = p->y + host_pane_modeline_rows(h, p);
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p) &&
      !host_prompt_panel_bottom_kind(h))
    content_start += host_prompt_panel_shift_rows(h, p);
  if (cell_row < content_start)
    return 0;
  line = p->first_line + (cell_row - content_start);
  if (line < 0)
    line = 0;
  if (service_entry_line_count(ae) > 0 &&
      line >= service_entry_line_count(ae))
    line = service_entry_line_count(ae) - 1;
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  x1 = h->margin_px +
       (int)llround((double)(p->x + p->cols) * h->cell_w);
  text_x0 = x0 + 4 * s;
  text_x1 = x1 - 8 * s;
  if (text_x1 < text_x0)
    text_x1 = text_x0;
  left = text_x0;
  sr = service_entry_row_at(ae, line);
  if (sr && sr->kind && strcmp(sr->kind, "user") == 0) {
    int fold_lo = line;
    int fold_hi = line;
    int max_cols = 0;
    int i;

    while (fold_lo > 0 && line - fold_lo < 512) {
      const ServiceRow *r = service_entry_row_at(ae, fold_lo - 1);

      if (!r || !r->kind || strcmp(r->kind, sr->kind) != 0)
        break;
      fold_lo--;
    }
    while (fold_hi + 1 < service_entry_line_count(ae) &&
           fold_hi - line < 512) {
      const ServiceRow *r = service_entry_row_at(ae, fold_hi + 1);

      if (!r || !r->kind || strcmp(r->kind, sr->kind) != 0)
        break;
      fold_hi++;
    }
    for (i = fold_lo; i <= fold_hi; i++) {
      const char *lt = host_entry_line_for_render((Host *)h, ae, i);
      int w = lt ? display_width_segment(lt, strlen(lt), NULL) : 0;

      if (w > max_cols)
        max_cols = w;
    }
    {
      int right = text_x1 - s;
      int border = HOST_CODE_ROLE_BORDER_PX * s;
      int pad = HOST_CODE_INNER_PAD_PX * s;
      int text_right = right - border - pad;
      int block_left = text_right -
                       (int)llround((double)max_cols * h->cell_w);

      if (block_left < text_x0)
        block_left = text_x0;
      left = block_left;
    }
  }
  if (sr && sr->kind && strcmp(sr->kind, "tool-output") == 0)
    scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
  {
    int raw = (int)floor(((double)bx - (double)left) / h->cell_w) + scroll_x;

    if (raw < 0)
      raw = 0;
    *out_line = line;
    *out_col = raw;
    *out_has = 1;
  }
  return 1;
}

/* Bred WodeAt.codeAtCoords / service markdownCodeAt equivalent for the clicked
 * editable line or Code transcript row: fenced code block (open..close
 * inclusive) or inline backtick span at the click column. Bounded scan; no
 * mutation/requests. */
int host_context_code_at_click(const Host *h, const ServiceViewEntry *ae,
                               int line, int col) {
  const char *lt;
  int total;
  int limit;
  int i;
  int idx = 0;

  if (!ae || (!host_entry_is_editable(ae) && !host_entry_is_code(ae)) ||
      line < 0)
    return 0;
  if (host_entry_is_code(ae)) {
    const ServiceRow *sr = service_entry_row_at(ae, line);

    if (sr && sr->code_block)
      return 1;
    if (sr && sr->n_spans > 0 && sr->text) {
      const char *txt = sr->text;

      total = (int)strlen(txt);
      for (i = 0; i < sr->n_spans; i++) {
        const ServiceRowSpan *sp = &sr->spans[i];
        int sc, ec;
        int end = sp->end;

        if (!host_context_style_has_code(sp->style) || sp->start < 0 ||
            sp->start >= sp->end || sp->start >= total)
          continue;
        if (end > total)
          end = total;
        sc = display_width_segment(txt, (size_t)sp->start, NULL);
        ec = display_width_segment(txt, (size_t)end, NULL);
        if (col >= sc && col < ec)
          return 1;
      }
    }
  }
  total = service_entry_line_count(ae);
  if (total < 1)
    return 0;
  if (line >= total)
    line = total - 1;
  limit = total;
  if (limit > 2048)
    limit = 2048;
  /* Walk fence blocks from the top (bounded) to know whether the clicked row
   * sits inside one. */
  i = 0;
  while (i < limit && i <= line) {
    char ch = 0;
    int run = 0;
    int close_line = -1;

    lt = host_entry_line_for_render((Host *)h, ae, i);
    if (!lt) {
      i++;
      continue;
    }
    if (!host_context_fence_open(lt, &ch, &run)) {
      i++;
      continue;
    }
    if (line == i)
      return 1;
    {
      int j;

      for (j = i + 1; j < limit; j++) {
        const char *cl = host_entry_line_for_render((Host *)h, ae, j);

        if (!cl)
          break;
        if (host_context_fence_close(cl, ch, run)) {
          close_line = j;
          break;
        }
      }
    }
    if (close_line < 0) {
      /* Unclosed fence runs to the end of the buffer. */
      return line > i ? 1 : 0;
    }
    if (line <= close_line)
      return 1;
    i = close_line + 1;
  }
  /* Not in a fence: inline backtick spans on the clicked line. */
  lt = host_entry_line_for_render((Host *)h, ae, line);
  if (!lt)
    return 0;
  {
    const char *p = lt;

    while (*p) {
      int start;
      int run;
      const char *q;
      int close_end = -1;

      if (*p != '`') {
        p++;
        idx++;
        continue;
      }
      start = idx;
      run = 0;
      while (*p == '`') {
        run++;
        p++;
        idx++;
      }
      q = p;
      {
        int qidx = idx;

        while (*q) {
          if (*q == '`') {
            const char *cs = q;
            int cr = 0;
            int cidx = qidx;

            while (*q == '`') {
              cr++;
              q++;
              qidx++;
            }
            if (cr == run) {
              close_end = cidx + cr;
              (void)cs;
              break;
            }
          }
          else {
            q++;
            qidx++;
          }
        }
      }
      if (close_end >= 0) {
        if (col >= start && col < close_end)
          return 1;
        p = lt + close_end;
        idx = close_end;
      }
      else
        break;
    }
  }
  return 0;
}

static int host_context_click_target(Host *h, const ServiceView *v,
                                     const ServicePane *p,
                                     const ServiceViewEntry *ae, int bx, int by,
                                     int *out_line, int *out_col,
                                     int *out_has) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int cell_w;
  int line_h;
  int cell_row;
  int content_start;
  int x0;
  int base_x0;
  int gutter_cols;
  int gutter_right;
  int text_x0;
  int raw;
  int scroll_x;
  int line;
  int col;

  *out_line = 0;
  *out_col = 0;
  *out_has = 0;
  if (!h || !p || !ae || !ae->editable || !host_entry_is_editable(ae))
    return 0;
  if (h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  line_h = h->line_h;
  cell_w = (int)llround(h->cell_w);
  cell_row = (by - h->content_top) / line_h;
  content_start = p->y + host_pane_modeline_rows(h, p);
  if (host_prompt_panel_kind(h) && host_prompt_on_pane(h, p) &&
      !host_prompt_panel_bottom_kind(h))
    content_start += host_prompt_panel_shift_rows(h, p);
  line = p->first_line + (cell_row - content_start);
  x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
  base_x0 = x0 + 4 * s;
  gutter_cols = host_entry_gutter_cols(h, ae);
  gutter_right = gutter_cols > 0
                     ? base_x0 + (int)llround((double)gutter_cols * h->cell_w)
                     : base_x0;
  text_x0 = host_gutter_text_x0(h, base_x0, gutter_cols);
  (void)cell_w;
  if (cell_row < content_start) {
    line = ae->point_line >= 0 ? ae->point_line : 0;
    col = ae->point_col >= 0 ? ae->point_col : 0;
    *out_line = line;
    *out_col = col;
    *out_has = 1;
    return 1;
  }
  if (gutter_cols > 0 && bx < gutter_right)
    raw = 0;
  else
    raw = (int)floor(((double)bx - (double)text_x0) / h->cell_w);
  if (raw < 0)
    raw = 0;
  scroll_x = host_pane_scroll_x_clamped(h, v, p, ae);
  col = raw + scroll_x;
  if (line < 0)
    line = 0;
  if (service_entry_line_count(ae) > 0 &&
      line >= service_entry_line_count(ae))
    line = service_entry_line_count(ae) - 1;
  *out_line = line;
  *out_col = col;
  *out_has = 1;
  return 1;
}

static int host_context_find_click_pane(const Host *h, const ServiceView *v,
                                        double lx, double ly,
                                        const ServicePane **out_pane,
                                        int *out_fallback) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int bx = (int)floor(lx * (double)s);
  int by = (int)floor(ly * (double)s);
  int i;

  *out_pane = NULL;
  if (out_fallback)
    *out_fallback = 0;
  if (!h || !v)
    return 0;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *p = &v->panes[i];
    int x0;
    int y0;
    int x1;
    int y1;

    if (p->cols <= 0 || p->rows <= 0)
      continue;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    if (bx >= x0 && bx < x1 && by >= y0 && by < y1) {
      *out_pane = p;
      return 1;
    }
  }
  *out_pane = service_active_pane(v);
  if (out_fallback && *out_pane)
    *out_fallback = 1;
  return *out_pane != NULL;
}

static int host_context_mode_items(Host *h, HostContextMenu *m,
                                   const ServiceViewEntry *ae,
                                   const char *surface) {
  int count = 0;

  if (!h || !m || !ae)
    return 0;
  if (host_entry_is_output(ae)) {
    if (!ae->output_running && ae->output_command &&
        ae->output_command[0]) {
      host_context_item_from_cmd(h, m, surface, "Rerun Command",
                                 "rerun command", 1);
      count++;
    }
  }
  else if (host_entry_is_dir(ae)) {
    host_context_item_from_cmd(h, m, surface, "Edit", "dir edit", 1);
    host_context_item_from_cmd(h, m, surface, "Open in Other Pane",
                               "dir open other pane", 1);
    host_context_item_from_cmd(h, m, surface, "Refresh", "dir refresh", 1);
    count += 3;
  }
  else if (host_entry_is_markdown(ae)) {
    host_context_item_from_cmd(h, m, surface, "Edit Source",
                               "markdown edit", 1);
    host_context_item_from_cmd(h, m, surface, "Reload", "markdown reload", 1);
    if (h->host_markdown_view[0] && ae->id &&
        strcmp(h->host_markdown_view, ae->id) == 0 &&
        h->host_markdown_link >= 0) {
      host_context_item_from_cmd(h, m, surface, "Open Link",
                                 "markdown link open", 1);
      count++;
    }
    count += 2;
  }
  else if (host_entry_is_processes(ae)) {
    host_context_item_from_cmd(h, m, surface, "Details", "top detail", 1);
    host_context_item_from_cmd(h, m, surface, "Refresh", "top refresh", 1);
    count += 2;
  }
  else if (host_entry_is_code(ae)) {
    host_context_item_from_cmd(h, m, surface, "Prompt", "code prompt", 1);
    host_context_item_from_cmd(h, m, surface, "Interrupt", "code interrupt",
                               1);
    count += 2;
  }
  return count;
}

static void host_context_menu_log_items(const Host *h, const char *event,
                                        const HostContextMenu *m) {
  int i;

  (void)h;
  if (!m)
    return;
  for (i = 0; i < m->n_items; i++) {
    const HostContextMenuItem *it = &m->items[i];
    char name[HOST_CONTEXT_MENU_NAME_CAP];
    char cmd[HOST_CONTEXT_MENU_CMD_CAP];
    char key[HOST_CONTEXT_MENU_KEY_CAP];
    const char *kind = "item";

    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR)
      kind = "separator";
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_PARENT)
      kind = "icon-parent";
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_BURY)
      kind = "icon-bury";
    log_escape_text_limit(it->name, name, sizeof(name), 80);
    log_escape_text_limit(it->cmd, cmd, sizeof(cmd), 60);
    log_escape_text_limit(it->key, key, sizeof(key), 30);
    printf("info host_context_menu_item event=%s index=%d kind=%s name=\"%s\" "
           "cmd=\"%s\" key=\"%s\" enabled=%d visible=%d x=%d y=%d w=%d h=%d\n",
           event ? event : "open", i, kind, name, cmd, key, it->enabled,
           it->visible, it->x0, it->y0, it->x1 - it->x0, it->y1 - it->y0);
    fflush(stdout);
  }
}

static void host_context_menu_log_open(Host *h, const HostContextMenu *m,
                                       const char *source, int fallback) {
  char pane[128];
  char view[160];
  char surface[64];
  int s = h && h->scale > 0 ? h->scale : 1;

  if (!h || !m)
    return;
  log_escape_text_limit(m->pane, pane, sizeof(pane), 80);
  log_escape_text_limit(m->view, view, sizeof(view), 120);
  log_escape_text_limit(m->surface, surface, sizeof(surface), 40);
  printf("info host_context_menu event=open source=%s pane=%s view=%s "
         "surface=%s editable=%d focused=%d pane_known=%d view_known=%d "
         "fallback=%d scale=%d click_x=%d click_y=%d x=%d y=%d w=%d h=%d "
         "border=%d row_h=%d content_h=%d view_h=%d scroll=%d max_scroll=%d "
         "rows=%d selected=%d items=%d click_line=%d click_col=%d has_click=%d "
         "code_at_click=%d selection=%d clipboard=%d readonly_role=%d "
         "ring=%d theme=%s target=%s message=%d\n",
         source ? source : "pointer", pane[0] ? pane : "-", view[0] ? view : "-",
         surface[0] ? surface : "-", m->editable, m->focused, m->pane_known,
         m->view_known, fallback, s, m->click_px, m->click_py, m->x0, m->y0,
         m->x1 - m->x0, m->y1 - m->y0, m->border, m->row_h, m->content_h,
         m->view_h, m->scroll_px, m->max_scroll, m->n_items, m->selected,
         m->n_items, m->click_line, m->click_col,
         m->has_click, m->code_at_click, m->has_selection,
         m->clipboard_available, m->role_readonly, m->ring_count,
         host_theme_name(h),
         m->prompt_target ? "code-prompt"
                          : (m->code_target ? "code"
                                            : (m->editable ? "editable"
                                                           : "surface")),
         m->click_message);
  fflush(stdout);
  host_context_menu_log_items(h, "open", m);
}

int host_context_menu_layout(Host *h) {
  HostContextMenu *m;
  int s;
  int W;
  int H;
  int cell = 0;
  int line_h;
  int widest = 0;
  int sum_h = 0;
  int i;
  int margin;
  int max_w;
  int max_h;
  int desired_w;
  int desired_h;
  int cur_y;
  int box_w;
  int box_h;
  int bx;
  int by;

  if (!h)
    return 0;
  m = &h->context_menu;
  if (!m->active)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width > 0 ? h->width * s : 0;
  H = h->height > 0 ? h->height * s : 0;
  if (W <= 0 || H <= 0)
    return 0;
  line_h = h->line_h > 0 ? h->line_h : 16 * s;
  cell = (int)llround(h->cell_w > 0.0 ? h->cell_w : 9.0 * (double)s);
  if (cell < 1)
    cell = 1;
  m->border = s;
  m->row_h = line_h + 4 * s;
  m->sep_h = 5 * s;
  m->icon_h = m->row_h > 18 * s ? m->row_h : 18 * s;
  m->icon_w = (int)llround(3.0 * (double)cell);
  if (m->icon_w < 18 * s)
    m->icon_w = 18 * s;
  m->pad_left = 8 * s;
  m->pad_right = 8 * s;
  m->pad_top = 3 * s;
  m->gap = 8 * s;
  desired_w = 0;
  for (i = 0; i < m->n_items; i++) {
    HostContextMenuItem *it = &m->items[i];
    int w = 0;

    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR)
      continue;
    if (it->kind == HOST_CONTEXT_ITEM_ICON_PARENT ||
        it->kind == HOST_CONTEXT_ITEM_ICON_BURY) {
      w = 2 * m->icon_w;
    }
    else {
      int name_cols = display_width_segment(it->name, strlen(it->name), NULL);
      int key_cols = it->key[0]
                         ? display_width_segment(it->key, strlen(it->key), NULL)
                         : 0;

      w = m->pad_left + name_cols * cell +
          (key_cols > 0 ? m->gap + key_cols * cell : 0) + m->pad_right;
    }
    if (w > widest)
      widest = w;
  }
  if (widest < 80 * s)
    widest = 80 * s;
  margin = 10 * s;
  max_w = W - 2 * margin;
  if (max_w < 8 * s)
    max_w = W;
  desired_w = widest < max_w ? widest : max_w;
  if (desired_w < 4 * s)
    desired_w = 4 * s;
  /* Desired content height. Icons are one shared row. */
  for (i = 0; i < m->n_items; i++) {
    HostContextMenuItem *it = &m->items[i];

    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR)
      sum_h += m->sep_h;
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_PARENT) {
      sum_h += m->icon_h;
    }
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_BURY) {
      /* paired with the preceding parent icon row */
    }
    else
      sum_h += m->row_h;
  }
  desired_h = m->border * 2 + m->pad_top + sum_h;
  max_h = H - 2 * margin;
  if (max_h < m->border * 2 + m->pad_top + m->row_h)
    max_h = H;
  box_w = desired_w;
  box_h = desired_h <= max_h ? desired_h : max_h;
  if (box_h < m->border * 2 + m->pad_top + s)
    box_h = m->border * 2 + m->pad_top + s;
  if (box_h > H)
    box_h = H;
  bx = m->click_px;
  by = m->click_py;
  if (bx + box_w > W)
    bx = W - box_w - margin;
  if (by + box_h > H)
    by = H - box_h - margin;
  if (bx < 0)
    bx = 0;
  if (by < 0)
    by = 0;
  if (bx + box_w > W)
    box_w = W - bx;
  if (by + box_h > H)
    box_h = H - by;
  m->x0 = bx;
  m->y0 = by;
  m->x1 = bx + box_w;
  m->y1 = by + box_h;
  m->content_y0 = m->y0 + m->border + m->pad_top;
  m->content_y1 = m->y1 - m->border;
  if (m->content_y1 < m->content_y0)
    m->content_y1 = m->content_y0;
  m->view_h = m->content_y1 - m->content_y0;
  m->content_h = sum_h;
  m->max_scroll = sum_h > m->view_h ? sum_h - m->view_h : 0;
  if (m->scroll_px < 0)
    m->scroll_px = 0;
  if (m->scroll_px > m->max_scroll)
    m->scroll_px = m->max_scroll;
  cur_y = m->content_y0 - m->scroll_px;
  for (i = 0; i < m->n_items; i++) {
    HostContextMenuItem *it = &m->items[i];

    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR) {
      it->x0 = m->x0 + m->border;
      it->x1 = m->x1 - m->border;
      it->y0 = cur_y;
      it->y1 = cur_y + m->sep_h;
      cur_y += m->sep_h;
    }
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_PARENT) {
      it->x0 = m->x0 + m->border + m->pad_left;
      it->x1 = it->x0 + m->icon_w;
      it->y0 = cur_y;
      it->y1 = cur_y + m->icon_h;
    }
    else if (it->kind == HOST_CONTEXT_ITEM_ICON_BURY) {
      it->x0 = m->x0 + m->border + m->pad_left + m->icon_w;
      it->x1 = it->x0 + m->icon_w;
      it->y0 = cur_y;
      it->y1 = cur_y + m->icon_h;
      cur_y += m->icon_h;
    }
    else {
      it->x0 = m->x0 + m->border;
      it->x1 = m->x1 - m->border;
      it->y0 = cur_y;
      it->y1 = cur_y + m->row_h;
      cur_y += m->row_h;
    }
    it->visible = it->y1 > m->content_y0 && it->y0 < m->content_y1 &&
                  it->x1 > it->x0 && it->y1 > it->y0;
  }
  return 1;
}

int host_context_menu_active(const Host *h) {
  return h && h->context_menu.active;
}

static void host_context_menu_mark_dirty(Host *h) {
  if (!h)
    return;
  h->redraw_needed = 1;
  if (h->canvas_valid)
    h->redraw_partial_ok = 1;
}

static void host_context_menu_close_clear(Host *h) {
  if (!h)
    return;
  h->context_menu.active = 0;
  h->context_menu.selected = -1;
  h->context_menu.hover = -1;
  h->context_menu.render_key[0] = '\0';
  host_context_menu_mark_dirty(h);
}

void host_context_menu_cancel(Host *h, const char *reason, const char *source) {
  char pane[128];
  char view[160];
  char reasonbuf[64];

  if (!h || !h->context_menu.active)
    return;
  log_escape_text_limit(h->context_menu.pane, pane, sizeof(pane), 80);
  log_escape_text_limit(h->context_menu.view, view, sizeof(view), 120);
  log_escape_text_limit(reason ? reason : "", reasonbuf, sizeof(reasonbuf), 48);
  printf("info host_context_menu event=cancel reason=%s source=%s pane=%s "
         "view=%s surface=%s selected=%d hover=%d no_mutation=1\n",
         reasonbuf[0] ? reasonbuf : "-", source ? source : "pointer",
         pane[0] ? pane : "-", view[0] ? view : "-",
         h->context_menu.surface[0] ? h->context_menu.surface : "-",
         h->context_menu.selected, h->context_menu.hover);
  fflush(stdout);
  host_context_menu_close_clear(h);
}

void host_context_menu_validate(Host *h) {
  HostContextMenu *m;

  if (!h || !h->context_menu.active)
    return;
  m = &h->context_menu;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = NULL;
    int i;

    if (!v) {
      host_context_menu_cancel(h, "detached", "validate");
      return;
    }
    if (m->pane_known && m->pane[0]) {
      for (i = 0; i < v->n_panes; i++) {
        if (v->panes[i].id && strcmp(v->panes[i].id, m->pane) == 0) {
          p = &v->panes[i];
          break;
        }
      }
      if (!p) {
        host_context_menu_cancel(h, "pane_closed", "validate");
        return;
      }
      if (m->view_known && m->view[0] &&
          (!p->view || strcmp(p->view, m->view) != 0)) {
        host_context_menu_cancel(h, "view_changed", "validate");
        return;
      }
    }
    if (m->view_known && m->view[0] &&
        service_view_find_entry(v, m->view) == NULL) {
      host_context_menu_cancel(h, "view_closed", "validate");
      return;
    }
  }
  else if (!h->core) {
    host_context_menu_cancel(h, "closed", "validate");
  }
}

int host_context_menu_open(Host *h, double lx, double ly, const char *source) {
  HostContextMenu *m;
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceViewEntry *ae = NULL;
  const char *surface = "service";
  int s;
  int fallback = 0;
  int editable = 0;
  int focused = 0;
  int has_sel = 0;
  int has_clip = 0;
  int role_ro = 0;
  int ring = 0;
  int click_line = 0;
  int click_col = 0;
  int click_offset = 0;
  int has_click = 0;
  int code_at_click = 0;
  int code_target = 0;
  int prompt_target = 0;
  int click_message = 0;
  int click_user_message = 0;
  char click_row_id[256];
  int mode_added = 0;
  const char *src = source ? source : "pointer";
  HostContextMenuItem *it;
  const char *key = "";
  int ctx_ok = 0;
  int found;

  if (!h)
    return 0;
  if (h->context_menu.active)
    host_context_menu_cancel(h, "reopen", src);
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    if (v->n_panes > 0) {
      (void)host_context_find_click_pane(h, v, lx, ly, &p, &fallback);
      if (p && p->view)
        ae = service_view_find_entry(v, p->view);
      if (!ae)
        ae = service_active_entry(v);
    }
    else {
      ae = service_active_entry(v);
      p = NULL;
    }
    if (ae) {
      surface = host_context_entry_surface(ae);
      editable = ae->editable && host_entry_is_editable(ae);
      has_sel = host_context_entry_has_selection(h, ae);
      ring = v->n_ring;
    }
    focused = p && p->id && v->active_pane &&
              strcmp(p->id, v->active_pane) == 0;
  }
  else if (h->core) {
    surface = "core";
    editable = 1;
    has_sel = host_context_entry_has_selection(h, NULL);
  }
  else {
    return 0;
  }
  has_clip = host_context_clipboard_available(h);
  role_ro = h->opt.role && strcmp(h->opt.role, "read-only") == 0;
  m = &h->context_menu;
  memset(m, 0, sizeof(*m));
  m->active = 1;
  m->selected = -1;
  m->hover = -1;
  snprintf(m->pane, sizeof(m->pane), "%s", p && p->id ? p->id : "");
  snprintf(m->view, sizeof(m->view), "%s", ae && ae->id ? ae->id : "");
  snprintf(m->surface, sizeof(m->surface), "%s", surface);
  m->pane_known = p != NULL;
  m->view_known = ae != NULL && ae->id && ae->id[0];
  m->editable = editable;
  m->focused = focused;
  m->has_selection = has_sel;
  m->clipboard_available = has_clip;
  m->role_readonly = role_ro;
  m->ring_count = ring;
  s = h->scale > 0 ? h->scale : 1;
  m->click_px = (int)floor(lx * (double)s);
  m->click_py = (int)floor(ly * (double)s);
  if (ae && editable) {
    if (v && p)
      host_context_click_target(h, v, p, ae, m->click_px, m->click_py,
                                &click_line, &click_col, &has_click);
    else {
      click_line = ae->point_line >= 0 ? ae->point_line : 0;
      click_col = ae->point_col >= 0 ? ae->point_col : 0;
      has_click = 1;
    }
    if (h->svc)
      code_at_click = host_context_code_at_click(h, ae, click_line, click_col);
  }
  else if (ae && h->svc && host_entry_is_code(ae)) {
    int prompt_offset = 0;

    if (p && host_context_prompt_click_target(h, p, m->click_px, m->click_py,
                                              &click_line, &click_col,
                                              &prompt_offset)) {
      char probe[4097];
      char copy[sizeof(h->host_prompt_text)];

      prompt_target = 1;
      click_offset = prompt_offset;
      has_click = 1;
      snprintf(copy, sizeof(copy), "%s", h->host_prompt_text);
      code_at_click = host_context_markdown_code_text(
          copy, strlen(copy), click_line, click_col, probe, sizeof(probe));
    }
    else if (p && host_context_code_view_click_target(
                         h, v, p, ae, m->click_px, m->click_py, &click_line,
                         &click_col, &has_click)) {
      code_target = 1;
      code_at_click =
          host_context_code_at_click(h, ae, click_line, click_col);
      {
        const ServiceRow *sr = service_entry_row_at(ae, click_line);

        if (sr && sr->id && strncmp(sr->id, "part:", 5) == 0) {
          click_message = 1;
          snprintf(click_row_id, sizeof(click_row_id), "%s", sr->id);
          if (sr->kind &&
              (strcmp(sr->kind, "user") == 0 ||
               strcmp(sr->kind, "user-meta") == 0))
            click_user_message = 1;
        }
      }
    }
  }
  m->click_line = click_line;
  m->click_col = click_col;
  m->click_offset = click_offset;
  m->has_click = has_click;
  m->code_at_click = code_at_click;
  m->code_target = code_target;
  m->prompt_target = prompt_target;
  m->click_message = click_message;
  m->click_user_message = click_user_message;
  snprintf(m->click_row_id, sizeof(m->click_row_id), "%s",
           click_row_id);

  /* Mode-specific items lead the menu: Bred mode.context equivalents first,
   * followed by the editable/Code buffer run actions, which are mode-scoped
   * commands for the clicked buffer. Generic pane/link icons, clipboard and
   * spell entries follow below. Keep this ordering invariant when adding
   * surface-specific context items. */
  if (h->svc) {
    int run_added = 0;

    /* Message-specific Code actions lead the mode block before Prompt/
     * Interrupt and the run actions, in Bred contextItems order (Copy As
     * Markdown, View JSON, Remove From Here on user messages); only rows
     * backed by a message part get the copy/view items, and only user message
     * rows get Remove From Here. */
    if (code_target && click_message) {
      host_context_item_from_cmd(h, m, surface, "Copy As Markdown",
                                 "copy message", 1);
      host_context_item_from_cmd(h, m, surface, "View JSON",
                                 "view message json", 1);
      mode_added += 2;
      if (click_user_message) {
        int busy = ae &&
            ((ae->status &&
              (strcmp(ae->status, "busy") == 0 ||
               strcmp(ae->status, "running") == 0)) ||
             ae->prompt_active);

        host_context_item_from_cmd(h, m, surface, "Remove From Here",
                                   "remove from here", !busy);
        mode_added++;
      }
    }
    mode_added += host_context_mode_items(h, m, ae, surface);
    if (editable || code_target || prompt_target) {
      int code_ok = code_target || prompt_target;

      host_context_run_item_from_cmd(h, m, surface, "Run This Line In Shell",
                                     "run this line", 1, code_ok);
      host_context_run_item_from_cmd(h, m, surface,
                                     "Run This Line In Other Pane",
                                     "run this line in other pane", 1, code_ok);
      run_added += 2;
      if (code_at_click) {
        host_context_run_item_from_cmd(h, m, surface,
                                       "Run This Code In Shell",
                                       "run this code in shell", 1, code_ok);
        host_context_run_item_from_cmd(h, m, surface,
                                       "Run This Code In Other Pane",
                                       "run this code in other pane", 1, code_ok);
        run_added += 2;
      }
    }
    if (mode_added > 0 || run_added > 0)
      host_context_add_separator(m);
  }
  /* Parent/bury icon row (only for a service pane target). */
  if (h->svc && m->pane_known) {
    it = host_context_add_item(m, HOST_CONTEXT_ITEM_ICON_PARENT,
                               "\xe2\x8b\x80", "parent");
    found = host_context_cmd_available(h, surface, "parent", &key, &ctx_ok);
    if (it)
      it->enabled = found && ctx_ok;
    it = host_context_add_item(m, HOST_CONTEXT_ITEM_ICON_BURY,
                               "\xe2\x9f\xb1", "bury");
    found = host_context_cmd_available(h, surface, "bury", &key, &ctx_ok);
    if (it)
      it->enabled = found && ctx_ok;
    host_context_add_separator(m);
  }
  /* Cut/Copy/Paste enable matrix: editable + selection + clipboard. */
  host_context_item_from_cmd(h, m, surface, "Cut", "cut",
                             editable && !role_ro && has_sel);
  host_context_item_from_cmd(h, m, surface, "Copy", "copy",
                             editable && has_sel);
  host_context_item_from_cmd(h, m, surface, "Paste", "paste",
                             editable && !role_ro && has_clip);
  host_context_add_separator(m);
  /* Spell Check Word (card 151 backend/command; disabled placeholder when the
   * command is not registered yet). */
  if (h->svc || editable) {
    it = host_context_add_item(m, HOST_CONTEXT_ITEM_ITEM,
                               "Spell Check Word",
                               "spell check word at click");
    found = host_context_cmd_available(h, surface, "spell check word at click",
                                       &key, &ctx_ok);
    if (it) {
      if (key && key[0])
        snprintf(it->key, sizeof(it->key), "%s", key);
      it->enabled = found && ctx_ok && editable;
    }
    host_context_add_separator(m);
  }
  /* Hex omitted (no real hex viewer command); Inspect Element / Dom And Css
   * Right are Electron devtools-only and omitted in native. */
  while (m->n_items > 0 &&
         m->items[m->n_items - 1].kind == HOST_CONTEXT_ITEM_SEPARATOR)
    m->n_items--;
  if (!host_context_menu_layout(h)) {
    host_context_menu_close_clear(h);
    return 0;
  }
  m->render_key[0] = '\0';
  host_context_menu_log_open(h, m, src, fallback);
  host_context_menu_mark_dirty(h);
  return 1;
}

static int host_context_item_hit(const HostContextMenu *m, int bx, int by) {
  int i;

  if (!m || !m->active)
    return -1;
  if (bx < m->x0 || bx >= m->x1 || by < m->y0 || by >= m->y1)
    return -1;
  if (by < m->content_y0 || by >= m->content_y1)
    return -1;
  for (i = 0; i < m->n_items; i++) {
    const HostContextMenuItem *it = &m->items[i];

    if (it->kind == HOST_CONTEXT_ITEM_SEPARATOR || !it->visible)
      continue;
    if (bx >= it->x0 && bx < it->x1 && by >= it->y0 && by < it->y1)
      return i;
  }
  return -1;
}

int host_context_menu_click_target(const Host *h, int *line, int *col) {
  if (!h || !h->context_menu.click_dispatch || !h->context_menu.has_click)
    return 0;
  if (line)
    *line = h->context_menu.click_line;
  if (col)
    *col = h->context_menu.click_col;
  return 1;
}

int host_context_menu_cursor_hit(const Host *h, double lx, double ly) {
  int s;
  int bx;
  int by;
  int idx;

  if (!h || !h->context_menu.active)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  idx = host_context_item_hit(&h->context_menu, bx, by);
  if (idx < 0)
    return 0;
  return h->context_menu.items[idx].enabled ? 1 : 0;
}

int host_context_menu_hover_command(const Host *h, double lx, double ly,
                                    char *out, size_t cap) {
  const HostContextMenu *m;
  const HostContextMenuItem *it;
  int s;
  int bx;
  int by;
  int idx;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !h->context_menu.active || !out || cap == 0)
    return 0;
  m = &h->context_menu;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  idx = host_context_item_hit(m, bx, by);
  if (idx < 0 || idx >= m->n_items)
    return 0;
  it = &m->items[idx];
  if (!it->enabled)
    return 0;
  snprintf(out, cap, "%s", it->cmd[0] ? it->cmd : it->name);
  return out[0] ? 1 : 0;
}

static uint64_t host_context_hash_i64(uint64_t ph, long long v) {
  const unsigned char *p = (const unsigned char *)&v;
  size_t i;

  for (i = 0; i < sizeof(v); i++) {
    ph ^= (uint64_t)p[i];
    ph *= 1099511628211ULL;
  }
  return ph;
}

static uint64_t host_context_hash_str(uint64_t ph, const char *s) {
  const unsigned char *p = (const unsigned char *)(s ? s : "");

  while (*p) {
    ph ^= (uint64_t)*p++;
    ph *= 1099511628211ULL;
  }
  ph ^= 0xffULL;
  ph *= 1099511628211ULL;
  return ph;
}

static uint64_t host_context_item_scene_hash(uint64_t ph,
                                             const HostContextMenuItem *it) {
  ph = host_context_hash_i64(ph, it->kind);
  ph = host_context_hash_str(ph, it->name);
  ph = host_context_hash_str(ph, it->cmd);
  ph = host_context_hash_str(ph, it->key);
  ph = host_context_hash_i64(ph, it->enabled);
  ph = host_context_hash_i64(ph, it->visible);
  ph = host_context_hash_i64(ph, it->x0);
  ph = host_context_hash_i64(ph, it->y0);
  ph = host_context_hash_i64(ph, it->x1);
  ph = host_context_hash_i64(ph, it->y1);
  return ph;
}

uint64_t host_context_menu_scene_hash(uint64_t ph, const Host *h) {
  const HostContextMenu *m;
  int i;

  if (!h || !h->context_menu.active)
    return host_context_hash_i64(ph, 0);
  m = &h->context_menu;
  ph = host_context_hash_i64(ph, 1);
  ph = host_context_hash_i64(ph, m->x0);
  ph = host_context_hash_i64(ph, m->y0);
  ph = host_context_hash_i64(ph, m->x1);
  ph = host_context_hash_i64(ph, m->y1);
  ph = host_context_hash_i64(ph, m->n_items);
  ph = host_context_hash_i64(ph, m->selected);
  ph = host_context_hash_i64(ph, m->hover);
  ph = host_context_hash_i64(ph, m->scroll_px);
  ph = host_context_hash_i64(ph, m->max_scroll);
  ph = host_context_hash_i64(ph, m->content_y0);
  ph = host_context_hash_i64(ph, m->content_y1);
  ph = host_context_hash_i64(ph, host_theme_cache_key(h));
  ph = host_context_hash_i64(ph, h->scale);
  for (i = 0; i < m->n_items; i++)
    ph = host_context_item_scene_hash(ph, &m->items[i]);
  return ph;
}

static void host_context_select_log(Host *h, const HostContextMenu *m,
                                    int idx, const char *event,
                                    const char *source) {
  char name[HOST_CONTEXT_MENU_NAME_CAP];
  char cmd[HOST_CONTEXT_MENU_CMD_CAP];
  char key[HOST_CONTEXT_MENU_KEY_CAP];
  const HostContextMenuItem *it;

  if (!h || !m || idx < 0 || idx >= m->n_items)
    return;
  it = &m->items[idx];
  log_escape_text_limit(it->name, name, sizeof(name), 80);
  log_escape_text_limit(it->cmd, cmd, sizeof(cmd), 60);
  log_escape_text_limit(it->key, key, sizeof(key), 30);
  printf("info host_context_menu event=%s item=%d name=\"%s\" cmd=\"%s\" "
         "key=\"%s\" enabled=%d source=%s\n",
         event ? event : "select", idx, name, cmd, key, it->enabled,
         source ? source : "key");
  fflush(stdout);
}

static void host_context_ensure_visible(Host *h, int idx) {
  HostContextMenu *m = &h->context_menu;
  int guard = 0;

  if (idx < 0 || idx >= m->n_items)
    return;
  while (guard++ < 4) {
    int y0;
    int y1;

    (void)host_context_menu_layout(h);
    y0 = m->items[idx].y0;
    y1 = m->items[idx].y1;
    if (y0 < m->content_y0) {
      m->scroll_px -= (m->content_y0 - y0);
      if (m->scroll_px < 0)
        m->scroll_px = 0;
    }
    else if (y1 > m->content_y1) {
      m->scroll_px += (y1 - m->content_y1);
      if (m->scroll_px > m->max_scroll)
        m->scroll_px = m->max_scroll;
    }
    else
      break;
  }
  (void)host_context_menu_layout(h);
}

static int host_context_focus_target_pane(Host *h, const char *pane,
                                          const char *source) {
  const ServiceView *v;
  char esc[256];
  char fields[320];

  if (!h || !h->svc || !pane || !pane[0])
    return 0;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  if (v->active_pane && strcmp(v->active_pane, pane) == 0)
    return 0;
  if (json_escape_string(pane, esc, sizeof(esc)) != 0)
    return -1;
  snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc);
  printf("info host_context_menu event=focus pane=%s source=%s\n", esc,
         source ? source : "context");
  fflush(stdout);
  return host_send_window_request(h, "focus", fields) ? 1 : -1;
}

/* Run the clicked Code prompt line or Markdown code span/block. The prompt is
 * host-owned editable text, not a service buffer; send the extracted command
 * through the existing explicit shell-run path with the Code view target so
 * the service still resolves cwd and owns execution/redaction. */
static int host_context_run_prompt_source(Host *h, const char *kind,
                                          const char *view,
                                          const char *pane, int other_pane,
                                          int line, int col,
                                          const char *action_source) {
  char command[4097];
  char copy[sizeof(h->host_prompt_text)];
  int has = 0;
  char fields[16384];
  char esc_view[256];
  char esc_pane[256];
  char esc_cmd[8192];
  size_t used;
  int ok = 0;
  int response_ok = 0;
  const char *code = "";
  int focus_rc = 0;
  int split_ok = 1;
  const char *src = action_source ? action_source : "context";

  if (!h || !h->svc || !kind || !kind[0] || !view || !view[0])
    return 0;
  if (!host_prompt_panel_kind(h) ||
      (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
       strcmp(h->host_prompt_kind, "code-steer") != 0))
    return 0;
  snprintf(copy, sizeof(copy), "%s", h->host_prompt_text);
  if (strcmp(kind, "line") == 0) {
    has = host_context_copy_trimmed_line(copy, strlen(copy), line, command,
                                         sizeof(command));
  }
  else if (strcmp(kind, "code") == 0) {
    has = host_context_markdown_code_text(copy, strlen(copy), line, col,
                                          command, sizeof(command));
  }
  if (!has || command[0] == '\0') {
    printf("info host_context_prompt_run command_source=prompt-%s line=%d "
           "col=%d ok=0 result=%s target_view=\"%s\" source=%s "
           "no_mutation=1\n",
           kind, line, col, has ? "empty" : "no_code", view, src);
    fflush(stdout);
    return 0;
  }
  if (other_pane && pane && pane[0]) {
    focus_rc = host_context_focus_target_pane(h, pane, src);
    if (focus_rc < 0)
      return 0;
    split_ok = host_pane_next_or_split_action(h, src) == HOST_CMD_OK;
  }
  if (json_escape_string(view, esc_view, sizeof(esc_view)) != 0 ||
      json_escape_string(command, esc_cmd, sizeof(esc_cmd)) != 0)
    return 0;
  used = (size_t)snprintf(fields, sizeof(fields),
                          "\"surface\":\"shell\",\"action\":\"run\","
                          "\"view\":\"%s\",\"command\":\"%s\"",
                          esc_view, esc_cmd);
  if (used >= sizeof(fields))
    return 0;
  if (split_ok) {
    ok = host_send_window_request(h, "shell-run", fields);
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  printf("info host_runline command_source=prompt-%s line=%d col=%d "
         "start_line=-1 end_line=-1 ok=%d response_ok=%d code=%s focus=%s "
         "target_view=\"%s\" other_pane=%d split_ok=%d source=%s\n",
         kind, line, strcmp(kind, "code") == 0 ? col : -1, ok, response_ok,
         code ? code : "",
         (service_client_view(h->svc) && service_client_view(h->svc)->focus)
             ? service_client_view(h->svc)->focus : "",
         esc_view, other_pane, split_ok, src);
  fflush(stdout);
  if (other_pane && pane && pane[0]) {
    if (json_escape_string(pane, esc_pane, sizeof(esc_pane)) == 0) {
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc_pane);
      (void)host_send_window_request(h, "focus", fields);
    }
  }
  return split_ok && ok && response_ok;
}

static int host_context_run_source(Host *h, const char *source,
                                   const char *kind, const char *view,
                                   const char *pane, int other_pane,
                                   int line, int has_line, int col,
                                   int has_col, const char *action_source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  char fields[768];
  char esc_view[256];
  char esc_pane[256];
  size_t used;
  int n;
  int ok = 0;
  int response_ok = 0;
  const char *code = "";
  int focus_rc = 0;
  int split_ok = 1;
  const char *src = action_source ? action_source : "context";

  (void)source;
  if (!h || !h->svc || !kind || !kind[0])
    return 0;
  if (!view || !view[0])
    return 0;
  v = service_client_view(h->svc);
  ae = v ? service_view_find_entry(v, view) : NULL;
  if (!ae ||
      (!host_entry_is_editable(ae) && !host_entry_is_code(ae)))
    return 0;
  if (other_pane && pane && pane[0]) {
    focus_rc = host_context_focus_target_pane(h, pane, src);
    if (focus_rc < 0)
      return 0;
    split_ok = host_pane_next_or_split_action(h, src) == HOST_CMD_OK;
  }
  used = (size_t)snprintf(fields, sizeof(fields),
                          "\"surface\":\"shell\",\"action\":\"run\","
                          "\"command_source\":\"%s\"", kind);
  if (used >= sizeof(fields))
    return 0;
  if (json_escape_string(view, esc_view, sizeof(esc_view)) != 0)
    return 0;
  n = snprintf(fields + used, sizeof(fields) - used,
               ",\"view\":\"%s\"", esc_view);
  if (n < 0 || (size_t)n >= sizeof(fields) - used)
    return 0;
  used += (size_t)n;
  if (has_line) {
    n = snprintf(fields + used, sizeof(fields) - used, ",\"line\":%d", line);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  if (has_col && strcmp(kind, "code") == 0) {
    n = snprintf(fields + used, sizeof(fields) - used, ",\"col\":%d", col);
    if (n < 0 || (size_t)n >= sizeof(fields) - used)
      return 0;
    used += (size_t)n;
  }
  if (split_ok) {
    ok = host_send_window_request(h, "shell-run", fields);
    response_ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
  }
  v = service_client_view(h->svc);
  printf("info host_runline command_source=%s line=%d col=%d start_line=-1 "
         "end_line=-1 ok=%d response_ok=%d code=%s focus=%s target_view=\"%s\" "
         "other_pane=%d split_ok=%d source=%s\n",
         kind, has_line ? line : -1,
         has_col && strcmp(kind, "code") == 0 ? col : -1,
         ok, response_ok, code ? code : "",
         v && v->focus ? v->focus : "", esc_view, other_pane, split_ok, src);
  fflush(stdout);
  if (other_pane && pane && pane[0]) {
    if (json_escape_string(pane, esc_pane, sizeof(esc_pane)) == 0) {
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", esc_pane);
      (void)host_send_window_request(h, "focus", fields);
    }
  }
  return split_ok && ok && response_ok;
}

/* Dispatch one context menu item. Returns 1 if enabled/ran, 0 otherwise. */
static int host_context_activate_item(Host *h, int idx, const char *source) {
  HostContextMenu *m = &h->context_menu;
  HostContextMenuItem item;
  char pane[96];
  char view[128];
  char surface[32];
  int click_line;
  int click_col;
  int code_at_click;
  int editable;
  int code_target;
  int prompt_target;
  int focus_rc = 0;
  int focus_changed = 0;
  int ok = 0;
  int rc = 0;
  const char *src = source ? source : "pointer";
  char esc_name[HOST_CONTEXT_MENU_NAME_CAP];
  char esc_cmd[HOST_CONTEXT_MENU_CMD_CAP];
  const char *result = "ok";

  if (!h || !m->active || idx < 0 || idx >= m->n_items)
    return 0;
  item = m->items[idx];
  if (item.kind == HOST_CONTEXT_ITEM_SEPARATOR)
    return 0;
  log_escape_text_limit(item.name, esc_name, sizeof(esc_name), 80);
  log_escape_text_limit(item.cmd, esc_cmd, sizeof(esc_cmd), 60);
  if (!item.enabled) {
    printf("info host_context_menu event=disabled pane=%s view=%s surface=%s "
           "item=%d name=\"%s\" cmd=\"%s\" enabled=0 ok=0 result=disabled "
           "no_mutation=1 source=%s\n",
           m->pane[0] ? m->pane : "-", m->view[0] ? m->view : "-",
           m->surface[0] ? m->surface : "-", idx, esc_name, esc_cmd, src);
    fflush(stdout);
    return 0;
  }
  snprintf(pane, sizeof(pane), "%s", m->pane);
  snprintf(view, sizeof(view), "%s", m->view);
  snprintf(surface, sizeof(surface), "%s", m->surface);
  click_line = m->click_line;
  click_col = m->click_col;
  editable = m->editable;
  code_at_click = m->code_at_click;
  code_target = m->code_target;
  prompt_target = m->prompt_target;
  /* Close before dispatch: the action may open a prompt/view or replace the
   * service snapshot. Mark render key empty; logs below carry the action. */
  host_context_menu_close_clear(h);

  if (strcmp(item.cmd, "run this line") == 0 ||
      strcmp(item.cmd, "run this code in shell") == 0 ||
      strcmp(item.cmd, "run this line in other pane") == 0 ||
      strcmp(item.cmd, "run this code in other pane") == 0) {
    const char *kind = strstr(item.cmd, "code") ? "code" : "line";
    int other = strstr(item.cmd, "other pane") != NULL;

    if (prompt_target) {
      if (!h->svc) {
        ok = 0;
        result = "no_context";
      }
      else {
        ok = host_context_run_prompt_source(h, kind, view, pane, other,
                                            click_line, click_col, src);
        result = ok ? "ok" : "failed";
      }
    }
    else if (!h->svc || (!editable && !code_target)) {
      ok = 0;
      result = "no_context";
    }
    else {
      ok = host_context_run_source(h, src, kind, view, pane, other,
                                   click_line, 1, click_col, 1, src);
      result = ok ? "ok" : "failed";
    }
    focus_changed = 0;
  }
  else {
    if (h->svc && pane[0]) {
      focus_rc = host_context_focus_target_pane(h, pane, src);
      if (focus_rc < 0) {
        ok = 0;
        result = "focus_failed";
      }
      focus_changed = focus_rc > 0 ? 1 : 0;
    }
    if (!(focus_rc < 0)) {
      if (strcmp(item.cmd, "spell check word at click") == 0 ||
          strcmp(item.cmd, "view message json") == 0 ||
          strcmp(item.cmd, "copy message") == 0 ||
          strcmp(item.cmd, "remove from here") == 0)
        h->context_menu.click_dispatch = 1;
      rc = host_execute_named(h, item.cmd, "context", "run");
      h->context_menu.click_dispatch = 0;
      ok = rc == 0;
      result = rc == 0 ? "ok" : "unknown";
      if (ok && h->svc) {
        /* host_execute_named returns 0 for a known command; service response
         * failure is reflected by the command handler/log. */
        result = service_client_last_ok(h->svc) ? "ok" : "error";
      }
    }
  }
  printf("info host_context_menu event=action pane=%s view=%s surface=%s "
         "item=%d name=\"%s\" cmd=\"%s\" enabled=1 ok=%d result=%s "
         "focus_changed=%d source=%s no_mutation=0\n",
         pane[0] ? pane : "-", view[0] ? view : "-",
         surface[0] ? surface : "-", idx, esc_name, esc_cmd, ok,
         result, focus_changed, src);
  fflush(stdout);
  (void)code_at_click;
  host_context_menu_mark_dirty(h);
  return 1;
}

int host_context_menu_pointer_press(Host *h, double lx, double ly,
                                    const char *source) {
  HostContextMenu *m;
  int s;
  int bx;
  int by;
  int idx;

  if (!h || !h->context_menu.active)
    return 0;
  host_context_menu_validate(h);
  if (!h->context_menu.active)
    return 1;
  m = &h->context_menu;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  if (bx < m->x0 || bx >= m->x1 || by < m->y0 || by >= m->y1) {
    host_context_menu_cancel(h, "outside", source);
    return 1;
  }
  idx = host_context_item_hit(m, bx, by);
  if (idx < 0) {
    /* Separator/padding/border click is consumed, menu stays open. */
    return 1;
  }
  m->hover = idx;
  if (!m->items[idx].enabled) {
    (void)host_context_activate_item(h, idx, source);
    host_context_menu_mark_dirty(h);
    return 1;
  }
  m->selected = idx;
  host_context_menu_mark_dirty(h);
  (void)host_context_activate_item(h, idx, source);
  return 1;
}

int host_context_menu_pointer_hover(Host *h, double lx, double ly,
                                    const char *source) {
  HostContextMenu *m;
  int s;
  int bx;
  int by;
  int idx;

  if (!h || !h->context_menu.active)
    return 0;
  host_context_menu_validate(h);
  if (!h->context_menu.active)
    return 0;
  m = &h->context_menu;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)floor(lx * (double)s);
  by = (int)floor(ly * (double)s);
  idx = host_context_item_hit(m, bx, by);
  if (idx != m->hover) {
    m->hover = idx;
    if (idx >= 0)
      host_context_select_log(h, m, idx, "hover", source ? source : "pointer");
    host_context_menu_mark_dirty(h);
  }
  return 1;
}

int host_context_menu_pointer_axis(Host *h, double dx, double dy,
                                   const char *source) {
  HostContextMenu *m;

  (void)dx;
  if (!h || !h->context_menu.active)
    return 0;
  host_context_menu_validate(h);
  if (!h->context_menu.active)
    return 1;
  m = &h->context_menu;
  if (m->max_scroll > 0) {
    int delta = (int)llround(dy * (double)m->row_h);

    if (delta == 0)
      delta = (dy > 0 ? 1 : (dy < 0 ? -1 : 0)) * m->row_h;
    if (delta != 0) {
      int old = m->scroll_px;

      m->scroll_px += delta;
      (void)host_context_menu_layout(h);
      if (m->scroll_px != old) {
        printf("info host_context_menu event=scroll pane=%s view=%s scroll=%d "
               "max_scroll=%d source=%s\n",
               m->pane[0] ? m->pane : "-", m->view[0] ? m->view : "-",
               m->scroll_px, m->max_scroll, source ? source : "pointer");
        fflush(stdout);
        host_context_menu_mark_dirty(h);
      }
    }
    return 1;
  }
  host_context_menu_cancel(h, "scroll", source);
  return 1;
}

static int host_context_selectable(int kind) {
  return kind == HOST_CONTEXT_ITEM_ITEM ||
         kind == HOST_CONTEXT_ITEM_ICON_PARENT ||
         kind == HOST_CONTEXT_ITEM_ICON_BURY;
}

static int host_context_next_enabled(const HostContextMenu *m, int from,
                                     int dir) {
  int i;

  if (!m || m->n_items <= 0)
    return -1;
  i = from;
  if (i < 0 || i >= m->n_items)
    i = dir > 0 ? -1 : m->n_items;
  for (;;) {
    i += dir;
    if (i < 0 || i >= m->n_items)
      return -1;
    if (host_context_selectable(m->items[i].kind) && m->items[i].enabled)
      return i;
  }
}

int host_context_menu_key(Host *h, const char *key, const char *source) {
  HostContextMenu *m;
  const char *src = source ? source : "key";
  int idx = -1;

  if (!h || !h->context_menu.active)
    return 0;
  host_context_menu_validate(h);
  if (!h->context_menu.active)
    return 1;
  m = &h->context_menu;
  if (!key)
    key = "";
  if (strcmp(key, "Escape") == 0 || strcmp(key, "Esc") == 0 ||
      strcmp(key, "C-g") == 0) {
    host_context_menu_cancel(h, "escape", src);
    return 1;
  }
  if (strcmp(key, "Down") == 0 || strcmp(key, "ArrowDown") == 0 ||
      strcmp(key, "Tab") == 0 || strcmp(key, "C-n") == 0) {
    idx = host_context_next_enabled(m, m->selected, 1);
    if (idx < 0)
      idx = host_context_next_enabled(m, -1, 1);
    if (idx >= 0) {
      m->selected = idx;
      m->hover = -1;
      host_context_ensure_visible(h, idx);
      host_context_select_log(h, m, idx, "select", src);
      host_context_menu_mark_dirty(h);
    }
    return 1;
  }
  if (strcmp(key, "Up") == 0 || strcmp(key, "ArrowUp") == 0 ||
      strcmp(key, "Back-Tab") == 0 || strcmp(key, "C-p") == 0) {
    idx = host_context_next_enabled(m, m->selected, -1);
    if (idx < 0)
      idx = host_context_next_enabled(m, m->n_items, -1);
    if (idx >= 0) {
      m->selected = idx;
      m->hover = -1;
      host_context_ensure_visible(h, idx);
      host_context_select_log(h, m, idx, "select", src);
      host_context_menu_mark_dirty(h);
    }
    return 1;
  }
  if (strcmp(key, "Home") == 0) {
    idx = host_context_next_enabled(m, -1, 1);
    if (idx >= 0) {
      m->selected = idx;
      m->hover = -1;
      host_context_ensure_visible(h, idx);
      host_context_select_log(h, m, idx, "select", src);
      host_context_menu_mark_dirty(h);
    }
    return 1;
  }
  if (strcmp(key, "End") == 0) {
    idx = host_context_next_enabled(m, m->n_items, -1);
    if (idx >= 0) {
      m->selected = idx;
      m->hover = -1;
      host_context_ensure_visible(h, idx);
      host_context_select_log(h, m, idx, "select", src);
      host_context_menu_mark_dirty(h);
    }
    return 1;
  }
  if (strcmp(key, "Enter") == 0 || strcmp(key, "Return") == 0 ||
      strcmp(key, "C-m") == 0 || strcmp(key, "Space") == 0) {
    if (m->selected < 0 || m->selected >= m->n_items ||
        !host_context_selectable(m->items[m->selected].kind) ||
        !m->items[m->selected].enabled)
      m->selected = host_context_next_enabled(m, -1, 1);
    if (m->selected >= 0)
      (void)host_context_activate_item(h, m->selected, src);
    return 1;
  }
  /* Any other key closes the menu safely and is consumed (never mutates the
   * underlying buffer). */
  host_context_menu_cancel(h, "key_other", src);
  return 1;
}

int host_context_menu_right_press(Host *h, double lx, double ly,
                                  const char *source) {
  if (!h)
    return 0;
  if (!h->pointer_in && !source)
    return 0;
  return host_context_menu_open(h, lx, ly, source ? source : "pointer");
}

void host_context_menu_right_release(Host *h, const char *source) {
  if (!h)
    return;
  printf("info host_context_menu event=right_release source=%s\n",
         source ? source : "pointer");
  fflush(stdout);
}

static int host_context_split_word(char **cursor, char *out, size_t cap) {
  char *p = cursor ? *cursor : NULL;
  size_t n = 0;

  if (!p || !out || cap == 0)
    return 0;
  while (*p == ' ' || *p == '\t')
    p++;
  if (!*p)
    return 0;
  while (*p && *p != ' ' && *p != '\t') {
    if (*p == '\\' && p[1]) {
      p++;
      if (n + 1 < cap)
        out[n++] = *p++;
    }
    else if (n + 1 < cap)
      out[n++] = *p++;
    else
      p++;
  }
  out[n] = '\0';
  *cursor = p;
  return 1;
}

static int host_context_parse_double(char **cursor, double *out) {
  char *p = cursor ? *cursor : NULL;
  char *end = NULL;
  double v;

  if (!p || !out)
    return 0;
  while (*p == ' ' || *p == '\t')
    p++;
  if (!*p)
    return 0;
  v = strtod(p, &end);
  if (end == p)
    return 0;
  *out = v;
  *cursor = end;
  return 1;
}

int host_context_menu_script(Host *h, char *rest) {
  char action[32];
  char *c = rest;
  char tok[64];

  if (!h)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    double lx;
    double ly;
    int has_xy = 0;

    if (host_context_parse_double(&c, &lx) &&
        host_context_parse_double(&c, &ly))
      has_xy = 1;
    (void)tok;
    if (!has_xy) {
      if (h->pointer_in) {
        lx = h->pointer_x;
        ly = h->pointer_y;
      }
      else if (h->svc) {
        const ServiceView *v = service_client_view(h->svc);
        const ServicePane *p = service_active_pane(v);

        if (!p)
          return -1;
        lx = (double)(h->margin_px +
                      (int)llround((double)(p->x + 1) * h->cell_w)) /
             (double)(h->scale > 0 ? h->scale : 1);
        ly = (double)(h->content_top +
                      (p->y + host_pane_modeline_rows(h, p) + 1) *
                          h->line_h) /
             (double)(h->scale > 0 ? h->scale : 1);
      }
      else
        return -1;
    }
    return host_context_menu_open(h, lx, ly, "script") ? 0 : -1;
  }
  if (strcmp(action, "click") == 0 || strcmp(action, "press") == 0) {
    double lx;
    double ly;

    if (!host_context_parse_double(&c, &lx) ||
        !host_context_parse_double(&c, &ly))
      return -1;
    return host_context_menu_pointer_press(h, lx, ly, "script") ? 0 : -1;
  }
  if (strcmp(action, "hover") == 0) {
    double lx;
    double ly;

    if (!host_context_parse_double(&c, &lx) ||
        !host_context_parse_double(&c, &ly))
      return -1;
    return host_context_menu_pointer_hover(h, lx, ly, "script") ? 0 : -1;
  }
  if (strcmp(action, "select") == 0) {
    int idx;
    char *end = NULL;
    long n;

    if (!host_context_split_word(&c, tok, sizeof(tok)))
      return -1;
    n = strtol(tok, &end, 10);
    if (!end || *end != '\0' || n < 0)
      return -1;
    idx = (int)n;
    if (!h->context_menu.active || idx >= h->context_menu.n_items)
      return -1;
    if (!host_context_selectable(h->context_menu.items[idx].kind) ||
        !h->context_menu.items[idx].enabled)
      return -1;
    h->context_menu.selected = idx;
    h->context_menu.hover = -1;
    host_context_ensure_visible(h, idx);
    host_context_select_log(h, &h->context_menu, idx, "select", "script");
    host_context_menu_mark_dirty(h);
    return 0;
  }
  if (strcmp(action, "activate") == 0) {
    int idx = h->context_menu.selected;

    if (host_context_split_word(&c, tok, sizeof(tok))) {
      char *end = NULL;
      long n = strtol(tok, &end, 10);

      if (end && *end == '\0' && n >= 0)
        idx = (int)n;
    }
    if (!h->context_menu.active || idx < 0 ||
        idx >= h->context_menu.n_items)
      return -1;
    return host_context_activate_item(h, idx, "script") ? 0 : -1;
  }
  if (strcmp(action, "key") == 0) {
    if (!host_context_split_word(&c, tok, sizeof(tok)))
      return -1;
    return host_context_menu_key(h, tok, "script") ? 0 : -1;
  }
  if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0 ||
      strcmp(action, "down") == 0 || strcmp(action, "up") == 0) {
    const char *k = (action[0] == 'n' || action[0] == 'd') ? "Down" : "Up";

    return host_context_menu_key(h, k, "script") ? 0 : -1;
  }
  if (strcmp(action, "enter") == 0 || strcmp(action, "submit") == 0) {
    return host_context_menu_key(h, "Enter", "script") ? 0 : -1;
  }
  if (strcmp(action, "cancel") == 0 || strcmp(action, "close") == 0) {
    host_context_menu_cancel(h, "script", "script");
    return 0;
  }
  if (strcmp(action, "scroll") == 0) {
    double delta;

    if (!host_context_parse_double(&c, &delta))
      return -1;
    return host_context_menu_pointer_axis(h, 0.0, delta, "script") ? 0 : -1;
  }
  if (strcmp(action, "status") == 0) {
    HostContextMenu *m = &h->context_menu;

    printf("info host_context_menu_status active=%d pane=%s view=%s surface=%s "
           "selected=%d hover=%d items=%d scroll=%d max_scroll=%d x=%d y=%d "
           "w=%d h=%d\n",
           m->active, m->active && m->pane[0] ? m->pane : "-",
           m->active && m->view[0] ? m->view : "-",
           m->active && m->surface[0] ? m->surface : "-", m->selected,
           m->hover, m->active ? m->n_items : 0, m->scroll_px, m->max_scroll,
           m->x0, m->y0, m->x1 - m->x0, m->y1 - m->y0);
    fflush(stdout);
    return 0;
  }
  return -1;
}

static HostCmdResult host_cmd_context_menu(Host *h, const char *arg) {
  double lx = h ? h->pointer_x : 0.0;
  double ly = h ? h->pointer_y : 0.0;

  (void)arg;
  if (!h)
    return HOST_CMD_CONTEXT;
  if (!h->pointer_in && h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = service_active_pane(v);

    if (p) {
      int s = h->scale > 0 ? h->scale : 1;

      lx = (double)(h->margin_px +
                    (int)llround((double)(p->x + 1) * h->cell_w)) /
           (double)s;
      ly = (double)(h->content_top +
                    (p->y + host_pane_modeline_rows(h, p) + 1) * h->line_h) /
           (double)s;
    }
  }
  else if (!h->pointer_in && h->core) {
    int s = h->scale > 0 ? h->scale : 1;

    lx = (double)(h->margin_px + (int)llround(4.0 * h->cell_w)) / (double)s;
    ly = (double)(h->content_top + (h->line_h > 0 ? h->line_h : 1 * s)) /
         (double)s;
  }
  return host_context_menu_open(h, lx, ly, "command") ? HOST_CMD_OK
                                                       : HOST_CMD_NOOP;
}

static HostCmdResult host_cmd_run_source_other(Host *h, const char *arg) {
  const char *kind = arg && arg[0] ? arg : "line";
  const ServiceView *v;
  const ServicePane *p;
  const ServiceViewEntry *e;
  char pane[96];
  char view[128];
  int ok;

  if (!h || !h->svc)
    return HOST_CMD_CONTEXT;
  v = service_client_view(h->svc);
  p = service_active_pane(v);
  e = host_focused_entry(h);
  if (!host_entry_is_editable(e))
    return HOST_CMD_CONTEXT;
  snprintf(pane, sizeof(pane), "%s", p && p->id ? p->id : "");
  snprintf(view, sizeof(view), "%s", e->id ? e->id : "");
  ok = host_context_run_source(h, "command", kind, view, pane, 1, 0, 0, 0,
                               0, "command");
  return ok ? HOST_CMD_OK : HOST_CMD_FAILED;
}

static const HostCommand host_commands[] = {
  { "about", "Open the About help buffer", "C-h a", HOST_CTX_BOTH,
    host_cmd_about, NULL, HOST_SURF_ALL },
  { "answer question", "Answer pending Code question", "", HOST_CTX_SERVICE,
    host_cmd_code_answer_question, NULL, HOST_SURF_CODE },
  { "ascii", "Show ASCII character table", "", HOST_CTX_BOTH,
    host_cmd_ascii, NULL, HOST_SURF_ALL },
  { "assist", "Toggle the Assist sidebar", "", HOST_CTX_BOTH, host_cmd_assist,
    NULL, HOST_SURF_ALL },
  { "apt search", "Search Apt packages", "", HOST_CTX_SERVICE,
    host_cmd_apt_search, NULL, HOST_SURF_ALL },
  { "contents", "List files in the selected package", "c",
    HOST_CTX_SERVICE, host_cmd_apt_contents, NULL, HOST_SURF_APT_SEARCH },
  { "info", "Show information for the selected package", "e",
    HOST_CTX_SERVICE, host_cmd_apt_info, NULL, HOST_SURF_APT_SEARCH },
  { "info in other pane", "Show package information in another pane", "o",
    HOST_CTX_SERVICE, host_cmd_apt_info_other, NULL, HOST_SURF_APT_SEARCH },
  { "install", "Install the selected package", "i", HOST_CTX_SERVICE,
    host_cmd_apt_install, NULL, HOST_SURF_APT_SEARCH },
  { "remove", "Remove the selected package", "r", HOST_CTX_SERVICE,
    host_cmd_apt_remove, NULL, HOST_SURF_APT_SEARCH },
  { "next line", "Move to the next line", "C-n", HOST_CTX_BOTH,
    host_cmd_line_move, "next", HOST_SURF_EDITABLE },
  { "previous line", "Move to the previous line", "C-p", HOST_CTX_BOTH,
    host_cmd_line_move, "prev", HOST_SURF_EDITABLE },
  { "backward", "Move point backward one character", "C-b", HOST_CTX_BOTH,
    host_cmd_edit_both, "backward char", HOST_SURF_EDITABLE },
  { "forward", "Move point forward one character", "C-f", HOST_CTX_BOTH,
    host_cmd_edit_both, "forward char", HOST_SURF_EDITABLE },
  { "line end", "Move point to end of line", "C-e", HOST_CTX_BOTH,
    host_cmd_edit_both, "line end", HOST_SURF_EDITABLE },
  { "line start", "Move point to start of line", "C-a", HOST_CTX_BOTH,
    host_cmd_edit_both, "line start", HOST_SURF_EDITABLE },
  { "word forward", "Move point forward one word", "A-f", HOST_CTX_BOTH,
    host_cmd_edit_both, "word forward", HOST_SURF_EDITABLE },
  { "word backward", "Move point backward one word", "A-b", HOST_CTX_BOTH,
    host_cmd_edit_both, "word backward", HOST_SURF_EDITABLE },
  { "delete next char", "Delete character after point", "Delete",
    HOST_CTX_BOTH, host_cmd_edit_both, "delete-char", HOST_SURF_EDITABLE },
  { "delete previous char", "Delete character before point", "Backspace",
    HOST_CTX_BOTH, host_cmd_edit_both, "delete-backward", HOST_SURF_EDITABLE },
  { "self insert", "Insert the key that invoked this command", "",
    HOST_CTX_BOTH, host_cmd_self_insert, NULL, HOST_SURF_EDITABLE },
  { "page forward or self insert",
    "Page forward after paging, otherwise insert the invoking key", "",
    HOST_CTX_BOTH, host_cmd_page_or_self_insert, "forward",
    HOST_SURF_EDITABLE },
  { "page backward or self insert",
    "Page backward after paging, otherwise insert the invoking key", "",
    HOST_CTX_BOTH, host_cmd_page_or_self_insert, "backward",
    HOST_SURF_EDITABLE },
  { "open", "Open the selected package file", "Enter", HOST_CTX_SERVICE,
    host_cmd_apt_open, NULL, HOST_SURF_APT_CONTENTS },
  { "open in other pane", "Open the selected package file in another pane", "o",
    HOST_CTX_SERVICE, host_cmd_apt_open, "other", HOST_SURF_APT_CONTENTS },
  { "attention next", "Focus next pending attention", "A-g n",
    HOST_CTX_SERVICE, host_cmd_attention_cycle, "next", HOST_SURF_ALL },
  { "attention prev", "Focus previous pending attention", "",
    HOST_CTX_SERVICE, host_cmd_attention_cycle, "prev", HOST_SURF_ALL },
  { "attention show", "Show the Code Overview buffer (legacy alias)",
    "", HOST_CTX_SERVICE, host_cmd_attention_show, NULL,
    HOST_SURF_ALL },
  { "code overview", "Show the Code Overview buffer", "A-g o",
    HOST_CTX_SERVICE, host_cmd_attention_show, NULL, HOST_SURF_ALL },
  { "bottom of pane", "Move to last visible line of focused pane", "A-.",
    HOST_CTX_BOTH, host_cmd_pane_edge, "bottom", HOST_SURF_ALL },
  { "buffer enable ruler", "Toggle the editor ruler guide for the focused buffer",
    "", HOST_CTX_BOTH, host_cmd_buffer_enable_ruler, NULL,
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "buffer highlight occurrences",
    "Toggle occurrence highlighting for the focused buffer",
    "", HOST_CTX_BOTH, host_cmd_buffer_highlight_occurrences, NULL,
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "buffer end", "Move to end of focused buffer/view", "A->", HOST_CTX_BOTH,
    host_cmd_buffer_edge, "end", HOST_SURF_ALL },
  { "buffer start", "Move to start of focused buffer/view", "A-<",
    HOST_CTX_BOTH, host_cmd_buffer_edge, "start", HOST_SURF_ALL },
  { "page backward", "Move to the previous form-feed page", "C-x [",
    HOST_CTX_BOTH, host_cmd_page, "backward",
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "page forward", "Move to the next form-feed page", "C-x ]",
    HOST_CTX_BOTH, host_cmd_page, "forward",
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "select all", "Select the whole focused buffer", "C-x h",
    HOST_CTX_BOTH, host_cmd_select_all, NULL,
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "buffers", "List open buffers", "C-x A-b", HOST_CTX_SERVICE,
    host_cmd_buffers, NULL, HOST_SURF_ALL },
  { "code sessions", "Open the Code Sessions browser", "", HOST_CTX_SERVICE,
    host_cmd_code_sessions, NULL, HOST_SURF_ALL },
  { "bury", "Bury current buffer and switch to next", "C-x C-b",
    HOST_CTX_SERVICE, host_cmd_bury, NULL, HOST_SURF_ALL },
  { "calendar", "Open the Calendar view", "", HOST_CTX_BOTH,
    host_cmd_calendar, NULL, HOST_SURF_ALL },
  { "capitalize word", "Capitalize next word or group", "A-c",
    HOST_CTX_SERVICE, host_cmd_edit, "capitalize word", HOST_SURF_EDITABLE },
  { "chmod", "Change mode of selected Dir entry", "M", HOST_CTX_SERVICE,
    host_cmd_dir_chmod, NULL, HOST_SURF_DIR },
  { "close buffer", "Close active buffer", "C-x k", HOST_CTX_BOTH,
    host_cmd_close_buffer, NULL, HOST_SURF_ALL },
  { "compile", "Prompt for a compile command and run it in a buffer", "",
    HOST_CTX_SERVICE, host_cmd_compile, NULL, HOST_SURF_ALL },
  { "compare buffers", "Compare current buffer with another buffer", "",
    HOST_CTX_SERVICE, host_cmd_compare_buffers, NULL, HOST_SURF_ALL },
  { "compare goto", "Jump to the source line for the compare diff line", "e",
    HOST_CTX_SERVICE, host_cmd_compare_goto, NULL, HOST_SURF_COMPARE },
  { "compare goto other pane", "Jump to the source line in another pane", "o",
    HOST_CTX_SERVICE, host_cmd_compare_goto, "other", HOST_SURF_COMPARE },
  { "context menu", "Open the right-click context menu at the pointer", "",
    HOST_CTX_BOTH, host_cmd_context_menu, NULL, HOST_SURF_ALL },
  { "create file", "Create a file in Dir", "", HOST_CTX_SERVICE,
    host_cmd_dir_create_file, NULL, HOST_SURF_DIR },
  { "copy", "Copy region to kill ring and clipboard", "A-w",
    HOST_CTX_SERVICE, host_cmd_clipboard, "copy", HOST_SURF_EDITABLE },
  { "cuts", "List cuts from the kill ring", "C-c C-r", HOST_CTX_BOTH,
    host_cmd_cuts, NULL, HOST_SURF_ALL },
  { "count region", "Count lines, words, and characters in region", "A-=",
    HOST_CTX_SERVICE, host_cmd_edit, "count region", HOST_SURF_EDITABLE },
  { "code interrupt", "Interrupt focused Code session", "",
    HOST_CTX_SERVICE, host_cmd_code_interrupt, NULL, HOST_SURF_CODE },
  { "code main tab", "Switch between a Code lane and its main session", "m",
    HOST_CTX_SERVICE, host_cmd_code_key, "m", HOST_SURF_CODE },
  { "code subagents filter",
    "Show only running Code lanes in Assist (toggle all/active)", "",
    HOST_CTX_SERVICE, host_cmd_code_subagents_filter, NULL, HOST_SURF_CODE },
  { "skip question or stop",
    "Skip pending Code question or press s twice to stop the agent", "s",
    HOST_CTX_SERVICE, host_cmd_code_key, "s", HOST_SURF_CODE },
  { "code prompt", "Send prompt to Code session", "", HOST_CTX_SERVICE,
    host_cmd_code_prompt, "prompt", HOST_SURF_CODE },
  { "code question",
    "Open a Code buffer in ~/tmp/question for a quick question", "",
    HOST_CTX_SERVICE, host_cmd_code_question, NULL, HOST_SURF_ALL },
  { "code row activate", "Activate selected Code row", "",
    HOST_CTX_SERVICE, host_cmd_code_row_activate, NULL, HOST_SURF_CODE },
  { "code row next", "Move Code row cursor down", "]", HOST_CTX_SERVICE,
    host_cmd_code_key, "]", HOST_SURF_CODE },
  { "code row previous", "Move Code row cursor up", "[", HOST_CTX_SERVICE,
    host_cmd_code_key, "[", HOST_SURF_CODE },
  { "code row select", "Select current Code row", "", HOST_CTX_SERVICE,
    host_cmd_code_key, "select", HOST_SURF_CODE },
  { "code scroll down", "Scroll focused Code view down", "j",
    HOST_CTX_SERVICE, host_cmd_code_key, "j", HOST_SURF_CODE },
  { "code scroll up", "Scroll focused Code view up", "k", HOST_CTX_SERVICE,
    host_cmd_code_key, "k", HOST_SURF_CODE },
  { "code steer", "Steer running Code session", "", HOST_CTX_SERVICE,
    host_cmd_code_prompt, "steer", HOST_SURF_CODE },
  { "toggle thinking", "Cycle Code thinking detail level", "t",
    HOST_CTX_SERVICE, host_cmd_code_thinking, NULL, HOST_SURF_CODE },
  { "complete", "Complete word before point from buffer text", "A-/",
    HOST_CTX_SERVICE, host_cmd_edit, "complete", HOST_SURF_EDITABLE },
  { "cut", "Cut region to kill ring and clipboard", "C-w",
    HOST_CTX_SERVICE, host_cmd_clipboard, "cut", HOST_SURF_EDITABLE },
  { "cut line", "Kill from point to end of line into kill ring", "C-k",
    HOST_CTX_SERVICE, host_cmd_clipboard, "cut-line", HOST_SURF_EDITABLE },
  { "dark mode", "Switch active theme family to dark", "", HOST_CTX_BOTH,
    host_cmd_theme, "mode-dark", HOST_SURF_ALL },
  { "delete next word", "Delete next word into kill ring", "A-d",
    HOST_CTX_SERVICE, host_cmd_clipboard, "delete-next-word",
    HOST_SURF_EDITABLE },
  { "delete previous word", "Delete previous word into kill ring",
    "A-Backspace", HOST_CTX_SERVICE, host_cmd_clipboard,
    "delete-previous-word", HOST_SURF_EDITABLE },
  { "describe bindings", "Show active key bindings for current buffer",
    "C-h B", HOST_CTX_BOTH, host_cmd_describe_bindings, NULL,
    HOST_SURF_ALL },
  { "describe buffer", "Describe current buffer", "C-h b",
    HOST_CTX_BOTH, host_cmd_describe_buffer, NULL, HOST_SURF_ALL },
  { "describe command", "Describe a command by name", "C-h c",
    HOST_CTX_BOTH, host_cmd_describe_command, NULL, HOST_SURF_ALL },
  { "describe key", "Describe command bound to a key sequence", "C-h k",
    HOST_CTX_BOTH, host_cmd_describe_key, NULL, HOST_SURF_ALL },
  { "dir clear marks", "Clear all Dir marks", "U", HOST_CTX_SERVICE,
    host_cmd_dir_key, "U", HOST_SURF_DIR },
  { "dir copy", "Copy selected Dir entry", "c", HOST_CTX_SERVICE,
    host_cmd_dir_key, "c", HOST_SURF_DIR },
  { "dir delete", "Delete selected Dir entry", "d", HOST_CTX_SERVICE,
    host_cmd_dir_key, "d", HOST_SURF_DIR },
  { "dir edit", "Open selected Dir entry", "e", HOST_CTX_SERVICE,
    host_cmd_dir_key, "e", HOST_SURF_DIR },
  { "dir enter", "Enter selected Dir entry", "Enter", HOST_CTX_SERVICE,
    host_cmd_dir_key, "Enter", HOST_SURF_DIR },
  { "dir filter", "Filter Dir listing", "F", HOST_CTX_SERVICE,
    host_cmd_dir_key, "F", HOST_SURF_DIR },
  { "dir mark", "Mark selected Dir entry", "m", HOST_CTX_SERVICE,
    host_cmd_dir_key, "m", HOST_SURF_DIR },
  { "dir mkdir", "Make directory in Dir", "+", HOST_CTX_SERVICE,
    host_cmd_dir_key, "+", HOST_SURF_DIR },
  { "dir next", "Move Dir cursor down", "n", HOST_CTX_SERVICE,
    host_cmd_dir_key, "n", HOST_SURF_DIR },
  { "dir open other pane", "Open selected Dir entry in split",
    "o", HOST_CTX_SERVICE, host_cmd_dir_key, "o",
    (HOST_SURF_EDITABLE | HOST_SURF_DIR | HOST_SURF_CORE | HOST_SURF_GLOBAL) },
  { "dir previous", "Move Dir cursor up", "p", HOST_CTX_SERVICE,
    host_cmd_dir_key, "p", HOST_SURF_DIR },
  { "dir refresh", "Refresh Dir listing", "g", HOST_CTX_SERVICE,
    host_cmd_dir_key, "g", HOST_SURF_DIR },
  { "dir rename", "Rename selected Dir entry", "r", HOST_CTX_SERVICE,
    host_cmd_dir_key, "r", HOST_SURF_DIR },
  { "dir scroll down", "Scroll Dir view down", "Space", HOST_CTX_SERVICE,
    host_cmd_dir_key, " ", HOST_SURF_DIR },
  { "dir scroll up", "Scroll Dir view up", "Backspace", HOST_CTX_SERVICE,
    host_cmd_dir_key, "Backspace", HOST_SURF_DIR },
  { "dir sort name", "Sort Dir by name", "s n", HOST_CTX_SERVICE,
    host_cmd_dir_sort, "name", HOST_SURF_DIR },
  { "dir sort size", "Sort Dir by size", "s s", HOST_CTX_SERVICE,
    host_cmd_dir_sort, "size", HOST_SURF_DIR },
  { "dir sort time", "Sort Dir by time", "s t", HOST_CTX_SERVICE,
    host_cmd_dir_sort, "time", HOST_SURF_DIR },
  { "dir toggle marks", "Toggle marks on visible Dir rows", "t",
    HOST_CTX_SERVICE, host_cmd_dir_key, "t", HOST_SURF_DIR },
  { "dir unmark", "Unmark selected Dir entry", "u", HOST_CTX_SERVICE,
    host_cmd_dir_key, "u", HOST_SURF_DIR },
  { "dir up", "Go to parent directory in Dir", "^", HOST_CTX_SERVICE,
    host_cmd_dir_key, "^", HOST_SURF_DIR },
  { "dir view", "View selected Dir entry (directory, Markdown or file)", "v",
    HOST_CTX_SERVICE, host_cmd_dir_key, "v", HOST_SURF_DIR },
  { "docker", "Open Docker containers", "", HOST_CTX_SERVICE,
    host_cmd_docker, NULL, HOST_SURF_ALL },
  { "docker details", "Show Docker container details", "", HOST_CTX_SERVICE,
    host_cmd_docker_details, NULL, HOST_SURF_DOCKER },
  { "easy split", "Split the pane, or maximize it when already split", "",
    HOST_CTX_SERVICE, host_cmd_easy_split, NULL, HOST_SURF_ALL },
  { "enable ruler", "Toggle the vertical editor ruler guide in editable buffers",
    "", HOST_CTX_BOTH, host_cmd_enable_ruler, NULL, HOST_SURF_ALL },
  { "highlight occurrences",
    "Toggle highlighting of occurrences of the selection/word at point",
    "", HOST_CTX_BOTH, host_cmd_highlight_occurrences, NULL, HOST_SURF_ALL },
  { "execute command", "Execute a command by name", "A-x", HOST_CTX_BOTH,
    host_cmd_execute, NULL, HOST_SURF_ALL },
  { "frame split", "Split into side-by-side frames (vertical split)", "C-x 3",
    HOST_CTX_SERVICE, host_cmd_split, "vertical", HOST_SURF_ALL },
  { "goto trich", "Open the Trich checkout directory", "A-g e",
    HOST_CTX_BOTH, host_cmd_goto_trich, NULL, HOST_SURF_ALL },
  { "goto definition", "Jump to definition at point", "A-g d",
    HOST_CTX_BOTH, host_cmd_goto_definition, NULL, HOST_SURF_ALL },
  { "find references", "Find references for symbol at point", "",
    HOST_CTX_SERVICE, host_cmd_find_references, NULL, HOST_SURF_ALL },
  { "workspace symbols", "Search workspace symbols across active roots",
    "", HOST_CTX_SERVICE, host_cmd_workspace_symbol, NULL,
    HOST_SURF_ALL },
  { "goto home", "Open home directory", "A-g h", HOST_CTX_BOTH,
    host_cmd_goto_home, NULL, HOST_SURF_ALL },
  { "goto line", "Jump to a line number", "A-g l", HOST_CTX_BOTH,
    host_cmd_goto_line, NULL, HOST_SURF_ALL },
  { "history back", "Go back in view history", "", HOST_CTX_SERVICE,
    host_cmd_history, "back", HOST_SURF_ALL },
  { "history forward", "Go forward in view history", "",
    HOST_CTX_SERVICE, host_cmd_history, "forward", HOST_SURF_ALL },
  { "insert cut", "Insert selected cut at point", "Enter", HOST_CTX_BOTH,
    host_cmd_insert_cut, NULL, HOST_SURF_CUTS },
  { "kill line", "Kill from point to end of line into kill ring", "",
    HOST_CTX_SERVICE, host_cmd_clipboard, "cut-line", HOST_SURF_EDITABLE },
  { "light mode", "Switch active theme family to light", "", HOST_CTX_BOTH,
    host_cmd_theme, "mode-light", HOST_SURF_ALL },
  { "lowercase word", "Lowercase next word or group", "A-l",
    HOST_CTX_SERVICE, host_cmd_edit, "lowercase word", HOST_SURF_EDITABLE },
  { "link", "Create symlink from selected Dir entry", "l", HOST_CTX_SERVICE,
    host_cmd_dir_link, NULL, HOST_SURF_DIR },
  { "man", "Read a system manual page", "C-h u", HOST_CTX_SERVICE,
    host_cmd_man, NULL, HOST_SURF_ALL },
  { "mark exchange", "Exchange point and mark", "C-x C-x",
    HOST_CTX_SERVICE, host_cmd_clipboard, "mark-exchange", HOST_SURF_EDITABLE },
  { "mark set", "Set region mark at point", "C-space",
    HOST_CTX_SERVICE, host_cmd_clipboard, "mark-set", HOST_SURF_EDITABLE },
  { "mark unset", "Unset region mark", "", HOST_CTX_SERVICE,
    host_cmd_clipboard, "mark-unset", HOST_SURF_EDITABLE },
  { "messages", "Show the host message log", "C-h s", HOST_CTX_BOTH,
    host_cmd_messages, NULL, HOST_SURF_ALL },
  { "most recent agent", "Switch to the most recent Code agent", "",
    HOST_CTX_SERVICE, host_cmd_most_recent_agent, NULL, HOST_SURF_ALL },
  { "code", "Open this directory's Code buffer or start one (mount checklist when container-backed)", "", HOST_CTX_SERVICE,
    host_cmd_code, NULL, HOST_SURF_ALL },
  { "new code session", "Start an additional Code session in this directory",
    "N", HOST_CTX_SERVICE, host_cmd_code_new, NULL,
    (HOST_SURF_CODE | HOST_SURF_DIR) },
  { "new line", "Insert a plain newline without indentation or comment continuation",
    "C-j", HOST_CTX_SERVICE, host_cmd_edit, "new line", HOST_SURF_EDITABLE },
  { "new line and indent", "Insert a newline and indent the new line",
    "Enter", HOST_CTX_SERVICE, host_cmd_edit, "new line and indent",
    HOST_SURF_EDITABLE },
  { "next error", "Jump to next error in shell/compile output", "n",
    HOST_CTX_SERVICE, host_cmd_output_error, "next", HOST_SURF_OUTPUT },
  { "output scroll down", "Scroll shell/compile output down", "Space",
    HOST_CTX_SERVICE, host_cmd_output_scroll, "down", HOST_SURF_OUTPUT },
  { "output scroll up", "Scroll shell/compile output up", "Backspace",
    HOST_CTX_SERVICE, host_cmd_output_scroll, "up", HOST_SURF_OUTPUT },
  { "previous error", "Jump to previous error in shell/compile output", "p",
    HOST_CTX_SERVICE, host_cmd_output_error, "prev", HOST_SURF_OUTPUT },
  { "open directory", "Open directory with path prompt", "C-x d",
    HOST_CTX_SERVICE, host_cmd_open_directory, NULL, HOST_SURF_ALL },
  { "open dir", "Open workspace root Dir directly", "", HOST_CTX_SERVICE,
    host_cmd_open_dir, NULL, HOST_SURF_ALL },
  { "open file", "Open file with path prompt", "C-x C-f", HOST_CTX_BOTH,
    host_cmd_open_file, NULL, HOST_SURF_ALL },
  { "open line", "Open a new line at point leaving point before the break",
    "C-x o", HOST_CTX_SERVICE, host_cmd_edit, "open line", HOST_SURF_EDITABLE },
  { "open recent", "Open a recent file", "", HOST_CTX_SERVICE,
    host_cmd_open_recent, NULL, HOST_SURF_ALL },
  { "options", "Show options", "", HOST_CTX_BOTH, host_cmd_options, NULL,
    HOST_SURF_ALL },
  { "options global", "Show options targeting the global layer", "",
    HOST_CTX_BOTH, host_cmd_options_scope, "global", HOST_SURF_ALL },
  { "options profile", "Show options targeting the profile layer", "",
    HOST_CTX_BOTH, host_cmd_options_scope, "profile", HOST_SURF_ALL },
  { "outline mode", "Enable Outline heading highlighting on this buffer",
    "", HOST_CTX_BOTH, host_cmd_outline_mode, NULL,
    (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "outline foldable", "Show Outline fold range at point", "",
    HOST_CTX_SERVICE, host_cmd_outline_foldable, NULL, HOST_SURF_EDITABLE },
  { "pane close", "Close active pane", "C-x 0", HOST_CTX_SERVICE,
    host_cmd_pane_action, "close", HOST_SURF_ALL },
  { "paste", "Paste kill-ring/clipboard text at point", "C-y",
    HOST_CTX_SERVICE, host_cmd_clipboard, "paste", HOST_SURF_EDITABLE },
  { "paste roll", "Rotate kill ring and replace last yank", "",
    HOST_CTX_SERVICE, host_cmd_clipboard, "paste-roll", HOST_SURF_EDITABLE },
  { "pane max", "Maximize active pane", "C-x 1", HOST_CTX_SERVICE,
    host_cmd_pane_action, "max", HOST_SURF_ALL },
  { "pane next", "Focus next pane", "", HOST_CTX_SERVICE,
    host_cmd_pane_next, NULL, HOST_SURF_ALL },
  { "pane next or split", "Focus next pane or split current pane", "C-o",
    HOST_CTX_BOTH, host_cmd_pane_next_or_split, NULL, HOST_SURF_ALL },
  { "parent", "Open/reveal parent Dir of current file", "C-x C-j",
    HOST_CTX_SERVICE, host_cmd_parent, NULL, HOST_SURF_ALL },
  { "permission always", "Always allow pending Code permission", "",
    HOST_CTX_SERVICE, host_cmd_code_permission, "a", HOST_SURF_CODE },
  { "permission once", "Allow pending Code permission once", "",
    HOST_CTX_SERVICE, host_cmd_code_permission, "y", HOST_SURF_CODE },
  { "permission reject", "Reject pending Code permission", "",
    HOST_CTX_SERVICE, host_cmd_code_permission, "n", HOST_SURF_CODE },
  { "query replace", "Query replace in editable buffer", "A-%",
    HOST_CTX_BOTH, host_cmd_query_replace, NULL, (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "rerun command", "Rerun focused shell/compile command", "g",
    HOST_CTX_SERVICE, host_cmd_output_rerun, NULL, HOST_SURF_OUTPUT },
  { "run this code in shell", "Run code at point in shell", "",
    HOST_CTX_SERVICE, host_cmd_run_source, "code", HOST_SURF_EDITABLE },
  { "run this code in other pane", "Run code at point in shell in another pane",
    "", HOST_CTX_SERVICE, host_cmd_run_source_other, "code",
    HOST_SURF_EDITABLE },
  { "run this line", "Run current line in shell", "",
    HOST_CTX_SERVICE, host_cmd_run_source, "line", HOST_SURF_EDITABLE },
  { "run this line in other pane", "Run current line in shell in another pane",
    "", HOST_CTX_SERVICE, host_cmd_run_source_other, "line",
    HOST_SURF_EDITABLE },
  { "run this region in shell", "Run selected region in shell", "",
    HOST_CTX_SERVICE, host_cmd_run_source, "region", HOST_SURF_EDITABLE },
  { "quit", "Quit editor", "C-x C-c", HOST_CTX_BOTH, host_cmd_quit, NULL, HOST_SURF_ALL },
  { "restart", "Restart Trich", "", HOST_CTX_BOTH, host_cmd_restart, NULL,
    HOST_SURF_ALL },
  { "redo", "Redo edit", "C-x C-r", HOST_CTX_BOTH, host_cmd_undo_redo,
    "redo", (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "recenter", "Center point line in viewport", "C-l", HOST_CTX_BOTH,
    host_cmd_recenter, NULL, HOST_SURF_ALL },
  { "rich", "Render current Markdown buffer in read-only view", "",
    HOST_CTX_SERVICE, host_cmd_rich, NULL, HOST_SURF_EDITABLE },
  { "view", "Render current Markdown buffer in read-only view", "",
    HOST_CTX_SERVICE, host_cmd_rich, NULL, HOST_SURF_EDITABLE },
  { "copy message", "Copy clicked Code message as Markdown", "",
    HOST_CTX_SERVICE, host_cmd_copy_message, NULL, HOST_SURF_CODE },
  { "remove from here", "Remove clicked Code prompt and messages after it", "",
    HOST_CTX_SERVICE, host_cmd_remove_from_here, NULL, HOST_SURF_CODE },
  { "view message json", "View clicked Code message as JSON", "",
    HOST_CTX_SERVICE, host_cmd_view_message_json, NULL, HOST_SURF_CODE },
  { "markdown edit", "Edit Markdown source buffer", "e", HOST_CTX_SERVICE,
    host_cmd_markdown_edit, NULL, HOST_SURF_MARKDOWN },
  { "markdown reload", "Reload rendered Markdown from disk", "r",
    HOST_CTX_SERVICE, host_cmd_markdown_reload, NULL, HOST_SURF_MARKDOWN },
  { "markdown link next", "Select next Markdown link or anchor", "Tab",
    HOST_CTX_SERVICE, host_cmd_markdown_link_move, "next", HOST_SURF_MARKDOWN },
  { "markdown link prev", "Select previous Markdown link or anchor",
    "Shift-Tab", HOST_CTX_SERVICE, host_cmd_markdown_link_move, "prev",
    HOST_SURF_MARKDOWN },
  { "markdown link open", "Open selected Markdown link or anchor", "Enter",
    HOST_CTX_SERVICE, host_cmd_markdown_open, NULL, HOST_SURF_MARKDOWN },
  { "revert buffer", "Reload current buffer from disk", "C-c A-r",
    HOST_CTX_SERVICE, host_cmd_revert_buffer, NULL,
    HOST_SURF_EDITABLE | HOST_SURF_MARKDOWN },
  { "say", "Show a test say in the status line", "", HOST_CTX_BOTH,
    host_cmd_say, NULL, HOST_SURF_ALL },
  { "samples", "Open bundled language samples", "", HOST_CTX_BOTH,
    host_cmd_samples, NULL, HOST_SURF_ALL },
  { "self insert and indent", "Insert character and reindent current line",
    "}", HOST_CTX_SERVICE, host_cmd_edit, "self insert and indent",
    HOST_SURF_EDITABLE },
  { "refresh", "Refresh current read-only view", "", HOST_CTX_BOTH,
    host_cmd_utility_refresh, NULL, HOST_SURF_ALL },
  { "refresh docker", "Refresh Docker containers", "g", HOST_CTX_SERVICE,
    host_cmd_docker_refresh, NULL, HOST_SURF_DOCKER },
  { "source", "Open described command source location", "", HOST_CTX_BOTH,
    host_cmd_source, NULL, HOST_SURF_ALL },
  { "spell check word", "Check spelling of a word", "", HOST_CTX_BOTH,
    host_cmd_spell_word, NULL, HOST_SURF_ALL },
  { "spell check word at click",
    "Check spelling of the word at the click/point position (context-menu "
    "fallback)", "", HOST_CTX_BOTH, host_cmd_spell_at_point, "click",
    HOST_SURF_ALL },
  { "spell check word at point", "Check spelling of the word at point",
    "A-$", HOST_CTX_BOTH, host_cmd_spell_at_point, NULL, HOST_SURF_ALL },
  { "save", "Save current buffer", "C-x C-s", HOST_CTX_BOTH, host_cmd_save,
    NULL, (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "save and exit", "Save all modified files and exit", "", HOST_CTX_BOTH,
    host_cmd_save_and_exit, NULL, HOST_SURF_ALL },
  { "save and relaunch", "Save all modified files and relaunch", "",
    HOST_CTX_BOTH, host_cmd_save_and_relaunch, NULL, HOST_SURF_ALL },
  { "set agent", "Choose the Code agent", "", HOST_CTX_SERVICE,
    host_cmd_code_set_agent, NULL, HOST_SURF_CODE },
  { "set agent build", "Switch focused Code session to build agent", "b",
    HOST_CTX_SERVICE, host_cmd_code_set_agent, "build", HOST_SURF_CODE },
  { "set agent planner", "Switch focused Code session to planner agent", "p",
    HOST_CTX_SERVICE, host_cmd_code_set_agent, "planner", HOST_SURF_CODE },
  { "set code model", "Choose the Code model and variant", "",
    HOST_CTX_SERVICE, host_cmd_code_set_model, NULL, HOST_SURF_CODE },
  { "set global code agent",
    "Choose the default Code agent for new buffers (global option)", "",
    HOST_CTX_SERVICE, host_cmd_code_set_global_agent, NULL, HOST_SURF_ALL },
  { "set global code model",
    "Choose the default Code model for new buffers (global option)", "",
    HOST_CTX_SERVICE, host_cmd_code_set_global_model, NULL, HOST_SURF_ALL },
  { "toggle global code thinking",
    "Cycle the default Code thinking level (global option)", "",
    HOST_CTX_SERVICE, host_cmd_code_toggle_global_thinking, NULL,
    HOST_SURF_ALL },
  { "toggle code agent", "Toggle focused Code session agent build/planner",
    "", HOST_CTX_SERVICE, host_cmd_code_set_agent, "toggle", HOST_SURF_CODE },
  { "toggle overwrite", "Toggle overwrite editing mode for the focused buffer",
    "Insert", HOST_CTX_BOTH, host_cmd_edit_both, "toggle overwrite",
    HOST_SURF_EDITABLE },
  { "save as", "Save current buffer to a new path", "C-x C-w",
    HOST_CTX_SERVICE, host_cmd_save_as, NULL, HOST_SURF_EDITABLE },
  { "search backward", "Start backward search", "C-r",
    HOST_CTX_BOTH, host_cmd_search, "C-r", (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "search files", "Search workspace files for literal text", "",
    HOST_CTX_SERVICE, host_cmd_search_files, "literal", HOST_SURF_ALL },
  { "search files recursively",
    "Search workspace files recursively for literal text", "",
    HOST_CTX_SERVICE, host_cmd_search_files, "literal-recursive", HOST_SURF_ALL },
  { "search lines", "Search lines in the focused buffer", "",
    HOST_CTX_SERVICE, host_cmd_search_text, "lines-literal", HOST_SURF_ALL },
  { "match lines", "Search lines matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_search_text, "lines-regex", HOST_SURF_ALL },
  { "search buffers", "Search lines across open buffers", "",
    HOST_CTX_SERVICE, host_cmd_search_text, "buffers-literal", HOST_SURF_ALL },
  { "match buffers", "Search open buffers matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_search_text, "buffers-regex", HOST_SURF_ALL },
  { "search forward", "Start forward search", "C-s",
    HOST_CTX_BOTH, host_cmd_search, "C-s", (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "scroll down", "Scroll view down by one page", "C-v", HOST_CTX_BOTH,
    host_cmd_scroll, "down", HOST_SURF_ALL },
  { "scroll left", "Scroll view left by 8 columns", "C-x ,", HOST_CTX_BOTH,
    host_cmd_hscroll, "left", HOST_SURF_ALL },
  { "scroll left page", "Scroll view left by one page", "C-x {",
    HOST_CTX_BOTH, host_cmd_hscroll, "page-left", HOST_SURF_ALL },
  { "scroll right", "Scroll view right by 8 columns", "C-x .", HOST_CTX_BOTH,
    host_cmd_hscroll, "right", HOST_SURF_ALL },
  { "scroll right page", "Scroll view right by one page", "C-x }",
    HOST_CTX_BOTH, host_cmd_hscroll, "page-right", HOST_SURF_ALL },
  { "scroll up", "Scroll view up by one page", "A-v", HOST_CTX_BOTH,
    host_cmd_scroll, "up", HOST_SURF_ALL },
  { "match files", "Search workspace files matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_search_files, "regex", HOST_SURF_ALL },
  { "match files recursively",
    "Search workspace files recursively matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_search_files, "regex-recursive", HOST_SURF_ALL },
  { "session next", "Switch to next Code session", "C-x j",
    HOST_CTX_SERVICE, host_cmd_session_cycle, "next", HOST_SURF_CODE },
  { "session picker", "Show Code session picker", "C-x l", HOST_CTX_SERVICE,
    host_cmd_session_picker, NULL, HOST_SURF_CODE },
  { "session previous", "Switch to previous Code session", "",
    HOST_CTX_SERVICE, host_cmd_session_cycle, "prev", HOST_SURF_CODE },
  { "show backups", "Toggle Dir backup entries", "s b", HOST_CTX_SERVICE,
    host_cmd_dir_visibility, "show-backups", HOST_SURF_DIR },
  { "show hidden", "Toggle Dir hidden entries", "s h", HOST_CTX_SERVICE,
    host_cmd_dir_visibility, "show-hidden", HOST_SURF_DIR },
  { "show details", "Show selected Docker container details", "Enter",
    HOST_CTX_SERVICE, host_cmd_docker_show_details, NULL, HOST_SURF_DOCKER },
  { "show details other pane", "Show Docker container details in another pane",
    "o", HOST_CTX_SERVICE, host_cmd_docker_show_details_other, NULL,
    HOST_SURF_DOCKER },
  { "shrug", "Show the shrug in the status line", "", HOST_CTX_BOTH,
    host_cmd_shrug, NULL, HOST_SURF_ALL },
  { "shell", "Open or reuse the persistent interactive Shell buffer", "",
    HOST_CTX_SERVICE, host_cmd_shell, NULL, HOST_SURF_ALL },
  { "shell clear", "Clear the interactive Shell buffer output", "",
    HOST_CTX_SERVICE, host_cmd_shell_clear, NULL, HOST_SURF_OUTPUT },
  { "shell command in buffer", "Prompt for a shell command and run it in a buffer",
    "", HOST_CTX_SERVICE, host_cmd_shell_command, NULL, HOST_SURF_ALL },
  { "shell interrupt", "Interrupt focused running shell/compile command", "",
    HOST_CTX_SERVICE, host_cmd_output_interrupt, NULL, HOST_SURF_OUTPUT },
  { "shell next", "Recall next Shell command from history", "",
    HOST_CTX_SERVICE, host_cmd_shell_next, NULL, HOST_SURF_OUTPUT },
  { "shell previous", "Recall previous Shell command from history", "",
    HOST_CTX_SERVICE, host_cmd_shell_previous, NULL, HOST_SURF_OUTPUT },
  { "shell run", "Run the interactive Shell command at the prompt", "",
    HOST_CTX_SERVICE, host_cmd_shell_run, NULL, HOST_SURF_OUTPUT },
  { "sort buffer lines", "Sort all lines in the buffer", "",
    HOST_CTX_SERVICE, host_cmd_edit, "sort buffer lines", HOST_SURF_EDITABLE },
  { "sort lines", "Sort lines in the marked region, or the whole buffer",
    "", HOST_CTX_SERVICE, host_cmd_edit, "sort lines", HOST_SURF_EDITABLE },
  { "split", "Split into stacked panes (horizontal split, top/bottom)",
    "C-x 2", HOST_CTX_SERVICE, host_cmd_split, "horizontal", HOST_SURF_ALL },
  { "stop container", "Stop selected Docker container", "s",
    HOST_CTX_SERVICE, host_cmd_docker_stop, NULL, HOST_SURF_DOCKER },
  { "switch to buffer", "Switch to another open buffer", "C-x b",
    HOST_CTX_SERVICE, host_cmd_switch_buffer, NULL, HOST_SURF_ALL },
  { "switch to next buffer", "Select next buffer in the buffer switcher",
    "", HOST_CTX_SERVICE, host_cmd_switch_move_buffer, "next",
    HOST_SURF_ALL },
  { "switch to previous buffer", "Select previous buffer in the buffer switcher",
    "", HOST_CTX_SERVICE, host_cmd_switch_move_buffer, "prev",
    HOST_SURF_ALL },
  { "switch to selected buffer", "Switch to selected buffer in the switch list",
    "", HOST_CTX_SERVICE, host_cmd_switch_selected_buffer, NULL,
    HOST_SURF_ALL },
  { "split frame", "Split into side-by-side frames (vertical split)", "C-x 3",
    HOST_CTX_SERVICE, host_cmd_split, "vertical", HOST_SURF_ALL },
  { "syntax status", "Show syntax status (tree-sitter or lexical fallback)", "", HOST_CTX_BOTH,
    host_cmd_syntax, NULL, HOST_SURF_ALL },
  { "test buf", "Open Test Buf rendering test buffer", "", HOST_CTX_BOTH,
    host_cmd_test_buf, NULL, HOST_SURF_ALL },
  { "move", "Toggle Test Buf click-to-change alignment", "", HOST_CTX_BOTH,
    host_cmd_move, NULL, HOST_SURF_TEST_BUF },
  { "catppuccin theme", "Switch to Catppuccin palette family (keep polarity)",
    "", HOST_CTX_BOTH, host_cmd_theme, "catppuccin", HOST_SURF_ALL },
  { "everforest theme", "Switch to Everforest palette family (keep polarity)",
    "", HOST_CTX_BOTH, host_cmd_theme, "everforest", HOST_SURF_ALL },
  { "gruvbox theme", "Switch to Gruvbox palette family (keep polarity)", "",
    HOST_CTX_BOTH, host_cmd_theme, "gruvbox", HOST_SURF_ALL },
  { "kanagawa theme", "Switch to Kanagawa palette family (keep polarity)", "",
    HOST_CTX_BOTH, host_cmd_theme, "kanagawa", HOST_SURF_ALL },
  { "nord theme", "Switch to Nord palette family (keep polarity)", "",
    HOST_CTX_BOTH, host_cmd_theme, "nord", HOST_SURF_ALL },
  { "modern theme", "Switch to modern palette family (keep polarity)", "",
    HOST_CTX_BOTH, host_cmd_theme, "modern", HOST_SURF_ALL },
  { "solarized theme", "Switch to Solarized palette family (keep polarity)",
    "", HOST_CTX_BOTH, host_cmd_theme, "solarized", HOST_SURF_ALL },
  { "tokyo theme", "Switch to Tokyo palette family (keep polarity)", "",
    HOST_CTX_BOTH, host_cmd_theme, "tokyo", HOST_SURF_ALL },
  { "next theme", "Cycle to the next built-in palette", "", HOST_CTX_BOTH,
    host_cmd_theme, "next", HOST_SURF_ALL },
  { "previous theme", "Cycle to the previous built-in palette", "",
    HOST_CTX_BOTH, host_cmd_theme, "previous", HOST_SURF_ALL },
  { "toggle theme", "Toggle light/dark in the active palette family", "",
    HOST_CTX_BOTH, host_cmd_theme, "toggle", HOST_SURF_ALL },
  { "top", "Open or focus the live process table", "", HOST_CTX_SERVICE,
    host_cmd_top, NULL, HOST_SURF_ALL },
  { "top clear filter", "Clear the process table filter", "",
    HOST_CTX_SERVICE, host_cmd_top_clear_filter, NULL, HOST_SURF_PROCESSES },
  { "top close", "Close the focused process table", "", HOST_CTX_SERVICE,
    host_cmd_top_close, NULL, HOST_SURF_PROCESSES },
  { "top close log", "Close the instance log overlay", "",
    HOST_CTX_SERVICE, host_cmd_top_close_log, NULL, HOST_SURF_PROCESSES },
  { "top copy detail", "Copy bounded selected row detail text", "",
    HOST_CTX_SERVICE, host_cmd_top_copy, "detail", HOST_SURF_PROCESSES },
  { "top copy pid", "Copy the selected process PID", "",
    HOST_CTX_SERVICE, host_cmd_top_copy, "pid", HOST_SURF_PROCESSES },
  { "top detail", "Toggle selected process detail overlay", "d",
    HOST_CTX_SERVICE, host_cmd_top_detail, NULL, HOST_SURF_PROCESSES },
  { "top detail close", "Close the process detail overlay", "",
    HOST_CTX_SERVICE, host_cmd_top_detail, "close", HOST_SURF_PROCESSES },
  { "top detail next", "Scroll the process detail overlay down", "",
    HOST_CTX_SERVICE, host_cmd_top_detail, "next", HOST_SURF_PROCESSES },
  { "top detail previous", "Scroll the process detail overlay up", "",
    HOST_CTX_SERVICE, host_cmd_top_detail, "previous", HOST_SURF_PROCESSES },
  { "top focus session", "Focus existing Code session for selected row", "",
    HOST_CTX_SERVICE, host_cmd_top_focus_session, NULL, HOST_SURF_PROCESSES },
  { "top open log", "Open this instance's bounded own log view", "",
    HOST_CTX_SERVICE, host_cmd_top_open_log, NULL, HOST_SURF_PROCESSES },
  { "top filter", "Filter the process table", "/", HOST_CTX_SERVICE,
    host_cmd_top_filter, NULL, HOST_SURF_PROCESSES },
  { "top next", "Move process table cursor down", "n", HOST_CTX_SERVICE,
    host_cmd_top_move, "next", HOST_SURF_PROCESSES },
  { "top previous", "Move process table cursor up", "p", HOST_CTX_SERVICE,
    host_cmd_top_move, "previous", HOST_SURF_PROCESSES },
  { "top refresh", "Refresh the process table now", "g", HOST_CTX_SERVICE,
    host_cmd_top_refresh, NULL, HOST_SURF_PROCESSES },
  { "top signal", "Send signal to selected process", "k", HOST_CTX_SERVICE,
    host_cmd_top_signal, NULL, HOST_SURF_PROCESSES },
  { "top sort comm", "Sort process table by command", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "comm", HOST_SURF_PROCESSES },
  { "top sort context", "Sort process table by trich context", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "context", HOST_SURF_PROCESSES },
  { "top sort cpu", "Sort process table by CPU", "s p", HOST_CTX_SERVICE,
    host_cmd_top_sort, "cpu_pct", HOST_SURF_PROCESSES },
  { "top sort kind", "Sort process table by trich kind", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "kind", HOST_SURF_PROCESSES },
  { "top sort mem", "Sort process table by memory", "s m", HOST_CTX_SERVICE,
    host_cmd_top_sort, "mem_pct", HOST_SURF_PROCESSES },
  { "top sort ni", "Sort process table by nice value", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "ni", HOST_SURF_PROCESSES },
  { "top sort pid", "Sort process table by PID", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "pid", HOST_SURF_PROCESSES },
  { "top sort ppid", "Sort process table by parent PID", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "ppid", HOST_SURF_PROCESSES },
  { "top sort pr", "Sort process table by priority", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "pr", HOST_SURF_PROCESSES },
  { "top sort profile", "Sort process table by trich profile", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "profile", HOST_SURF_PROCESSES },
  { "top sort ref", "Sort process table by container/session ref", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "ref", HOST_SURF_PROCESSES },
  { "top sort rss", "Sort process table by resident memory", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "rss_bytes", HOST_SURF_PROCESSES },
  { "top sort shr", "Sort process table by shared memory", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "shr_bytes", HOST_SURF_PROCESSES },
  { "top sort state", "Sort process table by state", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "state", HOST_SURF_PROCESSES },
  { "top sort threads", "Sort process table by thread count", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "threads", HOST_SURF_PROCESSES },
  { "top sort time", "Sort process table by CPU time", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "time", HOST_SURF_PROCESSES },
  { "top sort user", "Sort process table by user", "", HOST_CTX_SERVICE,
    host_cmd_top_sort, "user", HOST_SURF_PROCESSES },
  { "top sort virt", "Sort process table by virtual memory", "",
    HOST_CTX_SERVICE, host_cmd_top_sort, "virt_bytes", HOST_SURF_PROCESSES },
  { "top toggle attribution", "Toggle attribution columns", "T",
    HOST_CTX_SERVICE, host_cmd_top_toggle_attribution, NULL,
    HOST_SURF_PROCESSES },
  { "top toggle command", "Toggle full command line vs short command", "c",
    HOST_CTX_SERVICE, host_cmd_top_toggle_command, NULL, HOST_SURF_PROCESSES },
  { "top toggle cpu lines", "Toggle per-CPU %Cpu lines vs aggregate", "1",
    HOST_CTX_SERVICE, host_cmd_top_toggle_cpu_lines, NULL,
    HOST_SURF_PROCESSES },
  { "top toggle mem lines", "Toggle the two MiB Mem and MiB Swap lines", "m",
    HOST_CTX_SERVICE, host_cmd_top_toggle_mem_lines, NULL,
    HOST_SURF_PROCESSES },
  { "top toggle pause", "Pause or resume process table sampling", "S",
    HOST_CTX_SERVICE, host_cmd_top_toggle_pause, NULL, HOST_SURF_PROCESSES },
  { "top toggle tree", "Toggle process tree hierarchy", "t",
    HOST_CTX_SERVICE, host_cmd_top_toggle_tree, NULL, HOST_SURF_PROCESSES },
  { "top of pane", "Move to first visible line of focused pane", "A-,",
    HOST_CTX_BOTH, host_cmd_pane_edge, "top", HOST_SURF_ALL },
  { "top level end", "Move to end of top-level block", "C-A-e",
    HOST_CTX_SERVICE, host_cmd_edit, "top level end", HOST_SURF_EDITABLE },
  { "top level start", "Move to start of top-level block", "C-A-a",
    HOST_CTX_SERVICE, host_cmd_edit, "top level start", HOST_SURF_EDITABLE },
  { "three", "Show three months in Calendar", "", HOST_CTX_BOTH,
    host_cmd_three, NULL, HOST_SURF_ALL },
  { "transpose chars", "Transpose characters around point", "C-x t",
    HOST_CTX_SERVICE, host_cmd_edit, "transpose chars", HOST_SURF_EDITABLE },
  { "transpose words", "Transpose words around point", "A-t",
    HOST_CTX_SERVICE, host_cmd_edit, "transpose words", HOST_SURF_EDITABLE },
  { "touch", "Touch selected or marked Dir entries", "T", HOST_CTX_SERVICE,
    host_cmd_dir_touch, NULL, HOST_SURF_DIR },
  { "undo", "Undo edit", "C-x u", HOST_CTX_BOTH, host_cmd_undo_redo,
    "undo", (HOST_SURF_EDITABLE | HOST_SURF_CORE) },
  { "uppercase word", "Uppercase next word or group", "A-u",
    HOST_CTX_SERVICE, host_cmd_edit, "uppercase word", HOST_SURF_EDITABLE },
  { "branch *", "Select current branch in branch view", "",
    HOST_CTX_SERVICE, host_cmd_vc_branch_op, "*", HOST_SURF_ALL },
  { "branch add", "Create and switch to a new branch", "",
    HOST_CTX_SERVICE, host_cmd_vc_branch_op, "add", HOST_SURF_ALL },
  { "branch main", "Select main/master branch in branch view", "",
    HOST_CTX_SERVICE, host_cmd_vc_branch_op, "main", HOST_SURF_ALL },
  { "branch switch", "Switch to selected branch", "",
    HOST_CTX_SERVICE, host_cmd_vc_branch_op, "switch", HOST_SURF_ALL },
  { "branch update", "Fetch all remotes/tags and prune", "",
    HOST_CTX_SERVICE, host_cmd_vc_branch_op, "update", HOST_SURF_ALL },
  { "stash apply", "Apply selected stash", "",
    HOST_CTX_SERVICE, host_cmd_stash_selected, "apply", HOST_SURF_ALL },
  { "stash drop", "Drop selected stash", "",
    HOST_CTX_SERVICE, host_cmd_stash_selected, "drop", HOST_SURF_ALL },
  { "stash open", "Open selected stash patch", "",
    HOST_CTX_SERVICE, host_cmd_stash_selected, "open", HOST_SURF_ALL },
  { "vc annotate", "Annotate current file with Git blame", "C-x v g",
    HOST_CTX_SERVICE, host_cmd_vc_annotate, NULL, HOST_SURF_ALL },
  { "vc apply hunk", "Apply selected diff hunk", "a", HOST_CTX_SERVICE,
    host_cmd_vc_apply, NULL, HOST_SURF_ALL },
  { "vc branch", "List Git branches", "C-x v b",
    HOST_CTX_SERVICE, host_cmd_vc_branch, NULL, HOST_SURF_ALL },
  { "vc close", "Close the VC/Git view", "C-x v q", HOST_CTX_SERVICE,
    host_cmd_vc_close, NULL, HOST_SURF_ALL },
  { "vc commit", "Commit tracked changes with a message", "C-x v c",
    HOST_CTX_SERVICE, host_cmd_vc_commit_message, NULL, HOST_SURF_ALL },
  { "vc diff", "Diff current file or buffer against Git", "",
    HOST_CTX_SERVICE, host_cmd_vc_diff, NULL, HOST_SURF_ALL },
  { "vc equal", "Diff working tree across all changed files", "C-x v =",
    HOST_CTX_SERVICE, host_cmd_vc_equal, NULL, HOST_SURF_ALL },
  { "vc equal branch", "Diff working tree against merge base origin/main", "",
    HOST_CTX_SERVICE, host_cmd_vc_equal_branch, NULL, HOST_SURF_ALL },
  { "vc hub", "Show GitHub notifications hub", "C-x v h",
    HOST_CTX_SERVICE, host_cmd_vc_hub, NULL, HOST_SURF_ALL },
  { "vc hub branch", "Check out PR notification branch", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "branch", HOST_SURF_ALL },
  { "vc hub equal", "Show PR notification diff", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "equal", HOST_SURF_ALL },
  { "vc hub json", "Show notifications JSON", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_json, NULL, HOST_SURF_ALL },
  { "vc hub json pr", "Show selected PR notification JSON", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "json-pr", HOST_SURF_ALL },
  { "vc hub mark done", "Mark selected notification done", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "mark done", HOST_SURF_ALL },
  { "vc hub mark read", "Mark selected notification read", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "mark-read", HOST_SURF_ALL },
  { "vc hub next notification", "Select next notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "next", HOST_SURF_ALL },
  { "vc hub open notification", "Open selected notification in browser", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "open", HOST_SURF_ALL },
  { "vc hub previous notification", "Select previous notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "prev", HOST_SURF_ALL },
  { "vc hub refresh", "Refresh notifications", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "refresh", HOST_SURF_ALL },
  { "vc hub refresh full", "Refresh notifications fully", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "refresh-full", HOST_SURF_ALL },
  { "vc hub show", "Show selected notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "show", HOST_SURF_ALL },
  { "vc hub show pr", "Show selected PR notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "show", HOST_SURF_ALL },
  { "vc hub show release", "Show selected release notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "show", HOST_SURF_ALL },
  { "vc hub show issue", "Show selected issue notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "show", HOST_SURF_ALL },
  { "vc hub show discussion", "Show selected discussion notification", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "show", HOST_SURF_ALL },
  { "vc hub thread json", "Show selected notification thread JSON", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "json", HOST_SURF_ALL },
  { "vc hub toggle hidden", "Toggle all notifications visibility", "",
    HOST_CTX_SERVICE, host_cmd_vc_hub_action, "toggle-hidden", HOST_SURF_ALL },
  { "vc log", "Show full Git commit log", "C-x v L", HOST_CTX_SERVICE,
    host_cmd_vc_log, NULL, HOST_SURF_ALL },
  { "vc log one-line", "Show one-line Git commit log", "C-x v l",
    HOST_CTX_SERVICE, host_cmd_vc_log_one_line, NULL, HOST_SURF_ALL },
  { "vc log search", "Search full Git commit log", "C-x v S",
    HOST_CTX_SERVICE, host_cmd_vc_log_search, NULL, HOST_SURF_ALL },
  { "vc log search one-line", "Search one-line Git commit log", "C-x v s",
    HOST_CTX_SERVICE, host_cmd_vc_log_search_one_line, NULL, HOST_SURF_ALL },
  { "vc main", "Switch to main or master branch", "C-x v m",
    HOST_CTX_SERVICE, host_cmd_vc_main, NULL, HOST_SURF_ALL },
  { "vc next commit", "Show next/newer commit patch", ">", HOST_CTX_SERVICE,
    host_cmd_vc_commit, "next", HOST_SURF_ALL },
  { "vc next hunk", "Jump to next diff hunk", "C-x v n", HOST_CTX_SERVICE,
    host_cmd_vc_hunk, "next", HOST_SURF_ALL },
  { "vc open", "Open source file at selected diff hunk line", "",
    HOST_CTX_SERVICE, host_cmd_vc_open, NULL, HOST_SURF_ALL },
  { "vc previous commit", "Show previous/older commit patch", "<",
    HOST_CTX_SERVICE, host_cmd_vc_commit, "prev", HOST_SURF_ALL },
  { "vc prev hunk", "Jump to previous diff hunk", "", HOST_CTX_SERVICE,
    host_cmd_vc_hunk, "prev", HOST_SURF_ALL },
  { "vc prs", "Show authored GitHub PRs", "C-x v H",
    HOST_CTX_SERVICE, host_cmd_vc_prs, NULL, HOST_SURF_ALL },
  { "vc prs branch", "Check out selected PR branch", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "branch", HOST_SURF_ALL },
  { "vc prs equal", "Show selected PR diff", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "equal", HOST_SURF_ALL },
  { "vc prs json", "Show authored PRs JSON", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_json, NULL, HOST_SURF_ALL },
  { "vc prs next pr", "Select next PR", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "next", HOST_SURF_ALL },
  { "vc prs open pr", "Open selected PR in browser", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "open", HOST_SURF_ALL },
  { "vc prs previous pr", "Select previous PR", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "prev", HOST_SURF_ALL },
  { "vc prs refresh", "Refresh authored PRs", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "refresh", HOST_SURF_ALL },
  { "vc prs show pr", "Show selected PR", "",
    HOST_CTX_SERVICE, host_cmd_vc_prs_action, "show", HOST_SURF_ALL },
  { "vc pull", "Pull current branch from upstream remote", "C-x v u",
    HOST_CTX_SERVICE, host_cmd_vc_pull, NULL, HOST_SURF_ALL },
  { "vc push", "Push current branch to remote", "C-x v p", HOST_CTX_SERVICE,
    host_cmd_vc_push, NULL, HOST_SURF_ALL },
  { "vc refresh", "Refresh the current VC/Git view", "",
    HOST_CTX_SERVICE, host_cmd_vc_refresh, NULL, HOST_SURF_ALL },
  { "vc reset", "Reset Git dir to previous commit", "C-x v r",
    HOST_CTX_SERVICE, host_cmd_vc_reset, NULL, HOST_SURF_ALL },
  { "vc review", "Start a code review for the current PR branch", "C-x v R",
    HOST_CTX_SERVICE, host_cmd_vc_review, NULL, HOST_SURF_ALL },
  { "vc show", "Show HEAD commit patch", "C-x v i",
    HOST_CTX_SERVICE, host_cmd_vc_show, NULL, HOST_SURF_ALL },
  { "vc stash", "Stash changes including untracked files", "C-x v w",
    HOST_CTX_SERVICE, host_cmd_vc_stash, NULL, HOST_SURF_ALL },
  { "vc stash apply", "Apply top stash and reset index", "C-x v a",
    HOST_CTX_SERVICE, host_cmd_vc_stash, "apply", HOST_SURF_ALL },
  { "vc stash drop", "Drop top stash", "C-x v d",
    HOST_CTX_SERVICE, host_cmd_vc_stash, "drop", HOST_SURF_ALL },
  { "vc stash enumerate", "List stashes", "C-x v e",
    HOST_CTX_SERVICE, host_cmd_vc_stash, "enumerate", HOST_SURF_ALL },
  { "vc stash pop", "Pop top stash", "C-x v o",
    HOST_CTX_SERVICE, host_cmd_vc_stash, "pop", HOST_SURF_ALL },
  { "vc status", "Show Git working tree status", "C-x v v", HOST_CTX_SERVICE,
    host_cmd_vc_status, NULL, HOST_SURF_ALL },
  { "yank", "Yank kill-ring head at point", "", HOST_CTX_SERVICE,
    host_cmd_clipboard, "paste", HOST_SURF_EDITABLE },
  { "yank roll", "Rotate kill ring and replace last yank", "A-y",
    HOST_CTX_SERVICE, host_cmd_clipboard, "paste-roll", HOST_SURF_EDITABLE },
  { "year", "Show all 12 months in Calendar", "", HOST_CTX_BOTH,
    host_cmd_year, NULL, HOST_SURF_ALL },
  { "yell", "Show a test yell in the status line", "", HOST_CTX_BOTH,
    host_cmd_yell, NULL, HOST_SURF_ALL },
  { "zoom in", "Increase font size", "C-=", HOST_CTX_BOTH, host_cmd_zoom,
    "1", HOST_SURF_ALL },
  { "zoom out", "Decrease font size", "C--", HOST_CTX_BOTH, host_cmd_zoom,
    "-1", HOST_SURF_ALL },
  { "comment region", "Comment selected lines using language line-comment syntax",
    "C-c ;", HOST_CTX_SERVICE, host_cmd_edit, "comment region",
    HOST_SURF_EDITABLE },
  { "delete trailing whitespace",
    "Delete trailing whitespace in buffer or region", "", HOST_CTX_SERVICE,
    host_cmd_edit, "flush trailing whitespace", HOST_SURF_EDITABLE },
  { "flush lines", "Delete lines containing a string", "",
    HOST_CTX_SERVICE, host_cmd_line_filter, "flush lines",
    HOST_SURF_EDITABLE },
  { "flush lines regex", "Delete lines matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_line_filter, "flush lines regex",
    HOST_SURF_EDITABLE },
  { "flush trailing whitespace",
    "Delete trailing whitespace in buffer or region", "", HOST_CTX_SERVICE,
    host_cmd_edit, "flush trailing whitespace", HOST_SURF_EDITABLE },
  { "indent buffer", "Indent every non-blank line in buffer", "",
    HOST_CTX_SERVICE, host_cmd_edit, "indent buffer", HOST_SURF_EDITABLE },
  { "insert /", "Insert slash or close a JsDoc comment line", "/",
    HOST_CTX_SERVICE, host_cmd_edit, "insert /", HOST_SURF_EDITABLE },
  { "indent line", "Indent current line", "", HOST_CTX_SERVICE,
    host_cmd_edit, "indent line", HOST_SURF_EDITABLE },
  { "indent region", "Indent selected lines or current line", "Tab",
    HOST_CTX_SERVICE, host_cmd_edit, "indent region", HOST_SURF_EDITABLE },
  { "indent rigidly", "Rigidly indent selected lines by spaces", "C-x Tab",
    HOST_CTX_SERVICE, host_cmd_edit, "indent rigidly", HOST_SURF_EDITABLE },
  { "keep lines", "Keep only lines containing a string", "",
    HOST_CTX_SERVICE, host_cmd_line_filter, "keep lines",
    HOST_SURF_EDITABLE },
  { "keep lines regex", "Keep only lines matching a regex", "",
    HOST_CTX_SERVICE, host_cmd_line_filter, "keep lines regex",
    HOST_SURF_EDITABLE },
  { "toggle comment region", "Toggle line comments on selected lines", "",
    HOST_CTX_SERVICE, host_cmd_edit, "toggle comment region",
    HOST_SURF_EDITABLE },
  { "toggle verbose", "Toggle verbose ASCII table columns", "",
    HOST_CTX_BOTH, host_cmd_toggle_verbose, NULL, HOST_SURF_ALL },
  { "trim", "Delete whitespace around point on line", "A-z",
    HOST_CTX_SERVICE, host_cmd_edit, "trim", HOST_SURF_EDITABLE },
  { "uncomment region", "Uncomment selected lines", "", HOST_CTX_SERVICE,
    host_cmd_edit, "uncomment region", HOST_SURF_EDITABLE },
  { "unindent buffer", "Unindent every non-blank line in buffer", "",
    HOST_CTX_SERVICE, host_cmd_edit, "unindent buffer", HOST_SURF_EDITABLE },
  { "unindent line", "Unindent current line", "", HOST_CTX_SERVICE,
    host_cmd_edit, "unindent line", HOST_SURF_EDITABLE },
  { "unindent region", "Unindent selected lines", "", HOST_CTX_SERVICE,
    host_cmd_edit, "unindent region", HOST_SURF_EDITABLE },
  { "untabify", "Expand tabs to spaces in buffer or region", "",
    HOST_CTX_SERVICE, host_cmd_edit, "untabify", HOST_SURF_EDITABLE },
  { "universal argument", "Prefix next command with universal argument, C-u = 4",
    "C-u", HOST_CTX_BOTH, host_cmd_universal_argument, NULL, HOST_SURF_ALL },
  { "yes", "Send yes to focused Code session", "y", HOST_CTX_SERVICE,
    host_cmd_code_yes, NULL, HOST_SURF_CODE },
};


static const HostCommand *host_command_table(int *n_out) {
  if (n_out)
    *n_out = (int)(sizeof(host_commands) / sizeof(host_commands[0]));
  return host_commands;
}


static int host_command_find(const char *name) {
  char canon[256];
  int total;
  const HostCommand *table = host_command_table(&total);
  int i;

  host_command_canon(name, canon, sizeof(canon));
  if (!canon[0])
    return -1;
  for (i = 0; i < total; i++) {
    if (strcmp(table[i].name, canon) == 0)
      return i;
  }
  return -1;
}


int host_command_total(const Host *h) {
  int total = 0;

  (void)host_command_table(&total);
  if (h && h->profile.loaded && h->profile_cmds)
    total += h->n_profile_cmds;
  return total;
}


const HostCommand *host_command_at(Host *h, int index) {
  int total = 0;
  const HostCommand *table = host_command_table(&total);

  if (index < 0)
    return NULL;
  if (index < total)
    return &table[index];
  index -= total;
  if (h && h->profile_cmds && index >= 0 && index < h->n_profile_cmds)
    return &h->profile_cmds[index];
  return NULL;
}


const HostCommand *host_command_find_name(Host *h, const char *name) {
  char canon[256];
  int total = host_command_total(h);
  int i;

  host_command_canon(name, canon, sizeof(canon));
  if (!canon[0])
    return NULL;
  for (i = 0; i < total; i++) {
    const HostCommand *cmd = host_command_at(h, i);

    if (cmd && strcmp(cmd->name, canon) == 0)
      return cmd;
  }
  return NULL;
}


const char *host_command_contexts_text(const HostCommand *cmd,
                                              char *out, size_t cap) {
  if (!out || cap == 0)
    return out;
  out[0] = '\0';
  if (!cmd)
    return out;
  if (cmd->contexts == HOST_CTX_BOTH)
    snprintf(out, cap, "service,core");
  else if (cmd->contexts & HOST_CTX_SERVICE)
    snprintf(out, cap, "service");
  else if (cmd->contexts & HOST_CTX_CORE)
    snprintf(out, cap, "core");
  else
    snprintf(out, cap, "none");
  return out;
}


static const HostCommand *host_command_find_any(Host *h, const char *name) {
  char canon[256];
  int total = host_command_total(h);
  int i;

  host_command_canon(name, canon, sizeof(canon));
  if (!canon[0])
    return NULL;
  for (i = 0; i < total; i++) {
    const HostCommand *cmd = host_command_at(h, i);

    if (cmd && strcmp(cmd->name, canon) == 0)
      return cmd;
  }
  return NULL;
}


static int host_profile_command_find(const Host *h, const char *canon) {
  int i;

  if (!h || !canon || !canon[0])
    return -1;
  for (i = 0; i < h->profile.n_commands; i++) {
    if (strcmp(h->profile.commands[i].name, canon) == 0)
      return i;
  }
  return -1;
}


static void host_profile_norm_seq(const char *raw, char *out, size_t cap) {
  const char *p = raw ? raw : "";
  size_t used = 0;
  int pending_space = 0;

  if (!cap)
    return;
  while (*p == ' ' || *p == '\t')
    p++;
  while (*p) {
    if (*p == ' ' || *p == '\t') {
      pending_space = 1;
      p++;
      continue;
    }
    if (pending_space && used > 0 && used + 1 < cap)
      out[used++] = ' ';
    pending_space = 0;
    if (used + 1 < cap)
      out[used++] = *p;
    p++;
  }
  while (used > 0 && out[used - 1] == ' ')
    used--;
  out[used] = '\0';
}


/* Canonical host profile function-key token parity with trich-init/launcher
 * (`F1`..`F24`, optional uppercase `C-`/`A-` prefixes). Reject lowercase,
 * out-of-range, leading-zero and non-grammar aliases (M-F8, c-F8, C-f8) so a
 * hand-edited profile config cannot silently bind an inert spelling. Tokens
 * that do not look like function-key names keep the existing printable-key
 * acceptance. */
static int host_profile_key_token_valid(const char *tok, size_t len) {
  const char *last_dash = NULL;
  const char *rest;
  size_t restlen;
  size_t i;

  for (i = 0; i < len; i++) {
    if (tok[i] == '-')
      last_dash = tok + i;
  }
  rest = last_dash ? last_dash + 1 : tok;
  restlen = (size_t)((tok + len) - rest);
  if (restlen < 2 || (rest[0] != 'F' && rest[0] != 'f'))
    return 1;
  for (i = 1; i < restlen; i++) {
    if (rest[i] < '0' || rest[i] > '9')
      return 1;
  }
  if (last_dash) {
    size_t plen = (size_t)(last_dash - tok);
    size_t pos = 0;

    if (plen == 0 || tok[plen - 1] == '-' || tok[0] == '-')
      return 0;
    while (pos < plen) {
      size_t seg_start = pos;

      while (pos < plen && tok[pos] != '-')
        pos++;
      if (pos - seg_start != 1 ||
          (tok[seg_start] != 'C' && tok[seg_start] != 'A'))
        return 0;
      if (pos < plen)
        pos++;
    }
  }
  if (rest[0] == 'f')
    return 0;
  if (restlen == 2)
    return rest[1] >= '1' && rest[1] <= '9';
  if (restlen == 3) {
    if (rest[1] == '1')
      return rest[2] >= '0' && rest[2] <= '9';
    if (rest[1] == '2')
      return rest[2] >= '0' && rest[2] <= '4';
  }
  return 0;
}


static int host_profile_key_valid(const char *raw) {
  const char *p = raw ? raw : "";
  size_t len;
  int last_space = 0;
  const char *tok;

  if (!raw || !raw[0] || strcmp(raw, " ") == 0)
    return 0;
  len = strlen(raw);
  if (len > 127)
    return 0;
  if (raw[0] == ' ' || raw[len - 1] == ' ')
    return 0;
  for (p = raw; *p; p++) {
    unsigned char c = (unsigned char)*p;

    if (c < 0x20 || c >= 0x7f)
      return 0;
    if (c == ' ') {
      if (last_space)
        return 0;
      last_space = 1;
      continue;
    }
    last_space = 0;
  }
  for (tok = raw; *tok;) {
    const char *end = strchr(tok, ' ');
    size_t n = end ? (size_t)(end - tok) : strlen(tok);

    if (!host_profile_key_token_valid(tok, n))
      return 0;
    if (!end)
      break;
    tok = end + 1;
  }
  return 1;
}


static const char *const host_profile_binding_surface_names[] = {
  "about", "ascii", "buffers", "calendar", "code", "code-sessions", "core",
  "cuts", "describe", "describe-bindings", "describe-command", "describe-key",
  "dir",
  "docker", "docker-details", "editable", "global", "man", "markdown",
  "messages", "options", "output", "processes", "samples", "search",
  "test-buf", "vc"
};

static int host_profile_binding_surface_valid(const char *surface) {
  size_t i;

  if (!surface || !surface[0])
    return 0;
  for (i = 0;
       i < sizeof(host_profile_binding_surface_names) /
               sizeof(host_profile_binding_surface_names[0]);
       i++) {
    if (strcmp(surface, host_profile_binding_surface_names[i]) == 0)
      return 1;
  }
  return 0;
}

static int host_profile_binding_matches_surface(
    const HostProfileBinding *binding, const char *surface) {
  int i;

  if (!binding)
    return 0;
  if (binding->n_surfaces <= 0)
    return 1;
  if (!surface || !surface[0])
    return 0;
  for (i = 0; i < binding->n_surfaces; i++) {
    if (strcmp(binding->surfaces[i], surface) == 0)
      return 1;
  }
  return 0;
}

static const char *host_profile_binding_live_surface(const Host *h) {
  if (!h)
    return "";
  if (host_prompt_focused(h) || host_context_menu_active(h) ||
      h->proc_detail_open || h->proc_log_open)
    return "";
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->prompt_active)
      return "";
  }
  else if (h->core && slice_prompt_active(h->core)) {
    return "";
  }
  return host_bindings_surface_name((Host *)h);
}

static const char *host_profile_binding_command_for_surface(
    const Host *h, const char *seq, const char *surface) {
  char norm[128];
  int i;

  if (!h || !h->profile.loaded)
    return NULL;
  host_profile_norm_seq(seq, norm, sizeof(norm));
  if (!norm[0])
    return NULL;
  for (i = 0; i < h->profile.n_bindings; i++) {
    const HostProfileBinding *binding = &h->profile.bindings[i];

    if (strcmp(binding->key, norm) == 0 &&
        host_profile_binding_matches_surface(binding, surface))
      return binding->command;
  }
  return NULL;
}

const char *host_profile_binding_command(const Host *h,
                                                 const char *seq) {
  return host_profile_binding_command_for_surface(
      h, seq, host_profile_binding_live_surface(h));
}


static int host_profile_binding_prefix_for_surface(const Host *h,
                                                   const char *seq,
                                                   const char *surface) {
  char norm[128];
  size_t n;
  int i;

  if (!h || !h->profile.loaded)
    return 0;
  host_profile_norm_seq(seq, norm, sizeof(norm));
  n = strlen(norm);
  if (!n)
    return 0;
  for (i = 0; i < h->profile.n_bindings; i++) {
    const HostProfileBinding *binding = &h->profile.bindings[i];
    const char *key = binding->key;

    if (strncmp(key, norm, n) == 0 && key[n] == ' ' &&
        host_profile_binding_matches_surface(binding, surface))
      return 1;
  }
  return 0;
}

int host_profile_binding_prefix(const Host *h, const char *seq) {
  return host_profile_binding_prefix_for_surface(
      h, seq, host_profile_binding_live_surface(h));
}


int host_profile_binding_apply(Host *h, const char *seq,
                                      const char *source) {
  const char *command = host_profile_binding_command(h, seq);
  char kbuf[256];
  char cbuf[256];

  if (!command)
    return 0;
  log_escape_text(seq ? seq : "", kbuf, sizeof(kbuf));
  log_escape_text(command, cbuf, sizeof(cbuf));
  printf("info profile_binding key=\"%s\" command=\"%s\" source=%s\n",
         kbuf, cbuf, source ? source : "key");
  fflush(stdout);
  {
    char prev_key[sizeof(h->host_command_key_seq)];

    snprintf(prev_key, sizeof(prev_key), "%s", h->host_command_key_seq);
    snprintf(h->host_command_key_seq, sizeof(h->host_command_key_seq), "%s",
             seq ? seq : "");
    (void)host_execute_named(h, command, source ? source : "key", "run");
    snprintf(h->host_command_key_seq, sizeof(h->host_command_key_seq), "%s",
             prev_key);
  }
  return 1;
}


void pj_free(PJson *v) {
  int i;

  if (!v)
    return;
  if (v->kind == PJ_STR) {
    free(v->str);
  }
  else if (v->kind == PJ_ARR || v->kind == PJ_OBJ) {
    for (i = 0; i < v->n; i++) {
      pj_free(v->items[i]);
      if (v->keys)
        free(v->keys[i]);
    }
    free(v->items);
    free(v->keys);
  }
  free(v);
}


static void pj_ws(PjParser *ps) {
  while (ps->p < ps->end) {
    char c = *ps->p;

    if (c != ' ' && c != '\t' && c != '\n' && c != '\r')
      break;
    ps->p++;
  }
}


static int pj_hex4(PjParser *ps, unsigned int *out) {
  unsigned int v = 0;
  int i;

  if (ps->end - ps->p < 4)
    return 0;
  for (i = 0; i < 4; i++) {
    char c = *ps->p++;

    v <<= 4;
    if (c >= '0' && c <= '9')
      v |= (unsigned int)(c - '0');
    else if (c >= 'a' && c <= 'f')
      v |= (unsigned int)(c - 'a' + 10);
    else if (c >= 'A' && c <= 'F')
      v |= (unsigned int)(c - 'A' + 10);
    else
      return 0;
  }
  *out = v;
  return 1;
}


static int pj_buf_add(char **buf, size_t *len, size_t *cap, const char *src,
                      size_t n) {
  if (*len + n + 1 > *cap) {
    size_t ncap = *cap ? *cap * 2 : 64;
    char *nb;

    while (ncap < *len + n + 1)
      ncap *= 2;
    nb = realloc(*buf, ncap);
    if (!nb)
      return 0;
    *buf = nb;
    *cap = ncap;
  }
  memcpy(*buf + *len, src, n);
  *len += n;
  (*buf)[*len] = '\0';
  return 1;
}


static int pj_buf_utf8(char **buf, size_t *len, size_t *cap,
                       unsigned int cp) {
  char tmp[4];

  if (cp <= 0x7f) {
    tmp[0] = (char)cp;
    return pj_buf_add(buf, len, cap, tmp, 1);
  }
  if (cp <= 0x7ff) {
    tmp[0] = (char)(0xc0 | (cp >> 6));
    tmp[1] = (char)(0x80 | (cp & 0x3f));
    return pj_buf_add(buf, len, cap, tmp, 2);
  }
  if (cp == 0)
    return 0;
  if (cp >= 0xd800 && cp <= 0xdfff)
    cp = 0xfffd;
  if (cp > 0xffff) {
    tmp[0] = (char)(0xf0 | (cp >> 18));
    tmp[1] = (char)(0x80 | ((cp >> 12) & 0x3f));
    tmp[2] = (char)(0x80 | ((cp >> 6) & 0x3f));
    tmp[3] = (char)(0x80 | (cp & 0x3f));
    return pj_buf_add(buf, len, cap, tmp, 4);
  }
  tmp[0] = (char)(0xe0 | (cp >> 12));
  tmp[1] = (char)(0x80 | ((cp >> 6) & 0x3f));
  tmp[2] = (char)(0x80 | (cp & 0x3f));
  return pj_buf_add(buf, len, cap, tmp, 3);
}


static char *pj_parse_string(PjParser *ps) {
  char *buf = NULL;
  size_t len = 0;
  size_t cap = 0;

  if (ps->p >= ps->end || *ps->p != '"')
    return NULL;
  ps->p++;
  while (ps->p < ps->end) {
    unsigned char c = (unsigned char)*ps->p++;

    if (c == '"')
      return buf ? buf : strdup("");
    if (c < 0x20) {
      free(buf);
      return NULL;
    }
    if (c != '\\') {
      char ch = (char)c;

      if (!pj_buf_add(&buf, &len, &cap, &ch, 1)) {
        free(buf);
        return NULL;
      }
      continue;
    }
    if (ps->p >= ps->end) {
      free(buf);
      return NULL;
    }
    c = (unsigned char)*ps->p++;
    if (c == '"' || c == '\\' || c == '/') {
      char ch = (char)c;

      if (!pj_buf_add(&buf, &len, &cap, &ch, 1)) {
        free(buf);
        return NULL;
      }
    }
    else if (c == 'b' || c == 'f' || c == 'n' || c == 'r' || c == 't') {
      char ch = c == 'b' ? '\b' : c == 'f' ? '\f' : c == 'n' ? '\n'
                : c == 'r' ? '\r' : '\t';

      if (!pj_buf_add(&buf, &len, &cap, &ch, 1)) {
        free(buf);
        return NULL;
      }
    }
    else if (c == 'u') {
      unsigned int cp = 0;
      unsigned int low = 0;

      if (!pj_hex4(ps, &cp)) {
        free(buf);
        return NULL;
      }
      if (cp >= 0xd800 && cp <= 0xdbff && ps->end - ps->p >= 6 &&
          ps->p[0] == '\\' && ps->p[1] == 'u') {
        PjParser save = *ps;

        ps->p += 2;
        if (pj_hex4(ps, &low) && low >= 0xdc00 && low <= 0xdfff) {
          cp = 0x10000 + ((cp - 0xd800) << 10) + (low - 0xdc00);
        }
        else {
          *ps = save;
        }
      }
      if (!pj_buf_utf8(&buf, &len, &cap, cp)) {
        free(buf);
        return NULL;
      }
    }
    else {
      free(buf);
      return NULL;
    }
  }
  free(buf);
  return NULL;
}


static PJson *pj_new(int kind, PjParser *ps) {
  PJson *v;

  if (ps->nodes >= 8192)
    return NULL;
  v = calloc(1, sizeof(*v));
  if (!v)
    return NULL;
  v->kind = kind;
  ps->nodes++;
  return v;
}


static PJson *pj_parse_array(PjParser *ps) {
  PJson *v = pj_new(PJ_ARR, ps);

  if (!v)
    return NULL;
  ps->p++;
  pj_ws(ps);
  if (ps->p < ps->end && *ps->p == ']') {
    ps->p++;
    return v;
  }
  for (;;) {
    PJson *item;
    PJson **items;

    pj_ws(ps);
    item = pj_parse_value(ps);
    if (!item) {
      pj_free(v);
      return NULL;
    }
    items = realloc(v->items, (size_t)(v->n + 1) * sizeof(*items));
    if (!items) {
      pj_free(item);
      pj_free(v);
      return NULL;
    }
    v->items = items;
    v->items[v->n++] = item;
    pj_ws(ps);
    if (ps->p >= ps->end) {
      pj_free(v);
      return NULL;
    }
    if (*ps->p == ',') {
      ps->p++;
      continue;
    }
    if (*ps->p == ']') {
      ps->p++;
      return v;
    }
    pj_free(v);
    return NULL;
  }
}


static PJson *pj_parse_object(PjParser *ps) {
  PJson *v = pj_new(PJ_OBJ, ps);

  if (!v)
    return NULL;
  ps->p++;
  pj_ws(ps);
  if (ps->p < ps->end && *ps->p == '}') {
    ps->p++;
    return v;
  }
  for (;;) {
    char *key;
    PJson *item;
    PJson **items;
    char **keys;

    pj_ws(ps);
    key = pj_parse_string(ps);
    if (!key) {
      pj_free(v);
      return NULL;
    }
    pj_ws(ps);
    if (ps->p >= ps->end || *ps->p != ':') {
      free(key);
      pj_free(v);
      return NULL;
    }
    ps->p++;
    pj_ws(ps);
    item = pj_parse_value(ps);
    if (!item) {
      free(key);
      pj_free(v);
      return NULL;
    }
    items = realloc(v->items, (size_t)(v->n + 1) * sizeof(*items));
    keys = realloc(v->keys, (size_t)(v->n + 1) * sizeof(*keys));
    if (!items || !keys) {
      free(key);
      pj_free(item);
      pj_free(v);
      return NULL;
    }
    v->items = items;
    v->keys = keys;
    v->keys[v->n] = key;
    v->items[v->n++] = item;
    pj_ws(ps);
    if (ps->p >= ps->end) {
      pj_free(v);
      return NULL;
    }
    if (*ps->p == ',') {
      ps->p++;
      continue;
    }
    if (*ps->p == '}') {
      ps->p++;
      return v;
    }
    pj_free(v);
    return NULL;
  }
}


static PJson *pj_parse_value(PjParser *ps) {
  PJson *v;

  pj_ws(ps);
  if (ps->p >= ps->end || ps->depth >= 32)
    return NULL;
  ps->depth++;
  if (*ps->p == '{') {
    v = pj_parse_object(ps);
  }
  else if (*ps->p == '[') {
    v = pj_parse_array(ps);
  }
  else if (*ps->p == '"') {
    char *s = pj_parse_string(ps);

    if (!s) {
      ps->depth--;
      return NULL;
    }
    v = pj_new(PJ_STR, ps);
    if (!v) {
      free(s);
      ps->depth--;
      return NULL;
    }
    v->str = s;
  }
  else if (ps->end - ps->p >= 4 && strncmp(ps->p, "true", 4) == 0) {
    v = pj_new(PJ_BOOL, ps);
    if (v)
      v->boolean = 1;
    ps->p += 4;
  }
  else if (ps->end - ps->p >= 5 && strncmp(ps->p, "false", 5) == 0) {
    v = pj_new(PJ_BOOL, ps);
    ps->p += 5;
  }
  else if (ps->end - ps->p >= 4 && strncmp(ps->p, "null", 4) == 0) {
    v = pj_new(PJ_NULL, ps);
    ps->p += 4;
  }
  else {
    const char *start = ps->p;
    char *endp = NULL;
    double d;

    if (!((*ps->p >= '0' && *ps->p <= '9') || *ps->p == '-')) {
      ps->depth--;
      return NULL;
    }
    errno = 0;
    d = strtod(start, &endp);
    if (endp == start || endp > ps->end || !isfinite(d)) {
      ps->depth--;
      return NULL;
    }
    v = pj_new(PJ_NUM, ps);
    if (v)
      v->num = d;
    ps->p = endp;
  }
  ps->depth--;
  if (v && ps->depth >= 32) {
    pj_free(v);
    return NULL;
  }
  return v;
}


static PJson *pj_parse(const char *data, size_t len) {
  PjParser ps;
  PJson *root;

  memset(&ps, 0, sizeof(ps));
  ps.p = data;
  ps.end = data + len;
  pj_ws(&ps);
  root = pj_parse_value(&ps);
  if (!root)
    return NULL;
  pj_ws(&ps);
  if (ps.p != ps.end) {
    pj_free(root);
    return NULL;
  }
  return root;
}


PJson *host_json_parse(const char *data, size_t len) {
  if (!data)
    return NULL;
  return pj_parse(data, len);
}


PJson *pj_get(const PJson *obj, const char *key) {
  int i;

  if (!obj || obj->kind != PJ_OBJ || !key)
    return NULL;
  for (i = 0; i < obj->n; i++) {
    if (obj->keys[i] && strcmp(obj->keys[i], key) == 0)
      return obj->items[i];
  }
  return NULL;
}


static int host_profile_safe_str(const char *s, size_t max, int allow_empty) {
  size_t n;
  const unsigned char *p;

  if (!s)
    return 0;
  n = strlen(s);
  if ((!allow_empty && n == 0) || n > max)
    return 0;
  for (p = (const unsigned char *)s; *p; p++) {
    if (*p < 0x20 || *p == 0x7f)
      return 0;
  }
  return 1;
}


static int host_profile_safe_abs(const char *s) {
  return host_profile_safe_str(s, 4095, 0) && s[0] == '/' && strcmp(s, "/") != 0;
}


PJson *host_profile_read_json(const char *path, char *why,
                                     size_t whycap) {
  struct stat st;
  int fd;
  char *buf;
  size_t size;
  size_t got = 0;
  PJson *root;

  if (lstat(path, &st) != 0) {
    snprintf(why, whycap, "not found");
    return NULL;
  }
  if (S_ISLNK(st.st_mode)) {
    snprintf(why, whycap, "must not be a symlink");
    return NULL;
  }
  if (!S_ISREG(st.st_mode)) {
    snprintf(why, whycap, "must be a regular file");
    return NULL;
  }
  if ((int)st.st_uid != (int)geteuid()) {
    snprintf(why, whycap, "not owned by current user");
    return NULL;
  }
  if ((st.st_mode & 022) != 0) {
    snprintf(why, whycap, "group/other writable");
    return NULL;
  }
  if (st.st_size < 0 || st.st_size > (1 << 20)) {
    snprintf(why, whycap, "too large");
    return NULL;
  }
  fd = open(path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW);
  if (fd < 0) {
    snprintf(why, whycap, "cannot open");
    return NULL;
  }
  {
    struct stat fst;

    if (fstat(fd, &fst) != 0 || !S_ISREG(fst.st_mode) ||
        (int)fst.st_uid != (int)geteuid() || (fst.st_mode & 022) != 0 ||
        fst.st_dev != st.st_dev || fst.st_ino != st.st_ino ||
        fst.st_size < 0 || fst.st_size > (1 << 20)) {
      close(fd);
      snprintf(why, whycap, "changed or unsafe while opening");
      return NULL;
    }
    size = (size_t)fst.st_size;
  }
  buf = malloc(size + 1);
  if (!buf) {
    close(fd);
    snprintf(why, whycap, "out of memory");
    return NULL;
  }
  while (got < size) {
    ssize_t n = read(fd, buf + got, size - got);

    if (n <= 0)
      break;
    got += (size_t)n;
  }
  close(fd);
  if (got != size) {
    free(buf);
    snprintf(why, whycap, "cannot read");
    return NULL;
  }
  buf[size] = '\0';
  root = pj_parse(buf, size);
  free(buf);
  if (!root)
    snprintf(why, whycap, "invalid JSON");
  return root;
}


static int host_profile_command_add(Host *h, const char *raw_name,
                                    const char *desc, const char *path,
                                    const char *resolved, const char *key,
                                    int place) {
  char canon[128];
  int idx;
  HostProfileCommand *pc;

  if (!raw_name || !host_profile_safe_str(raw_name, 127, 0) ||
      !host_profile_safe_abs(resolved))
    return 0;
  host_command_canon(raw_name, canon, sizeof(canon));
  if (!canon[0])
    return 0;
  idx = host_profile_command_find(h, canon);
  if (idx < 0) {
    if (h->profile.n_commands >= HOST_PROFILE_MAX_COMMANDS)
      return 0;
    idx = h->profile.n_commands++;
    memset(&h->profile.commands[idx], 0, sizeof(h->profile.commands[idx]));
    snprintf(h->profile.commands[idx].name,
             sizeof(h->profile.commands[idx].name), "%s", canon);
  }
  pc = &h->profile.commands[idx];
  snprintf(pc->description, sizeof(pc->description), "%s",
           desc && host_profile_safe_str(desc, 1023, 1) ? desc
           : (path && host_profile_safe_str(path, 2047, 1) ? path
              : resolved));
  snprintf(pc->path, sizeof(pc->path), "%s",
           path && host_profile_safe_str(path, 4095, 1) ? path : resolved);
  snprintf(pc->resolved_path, sizeof(pc->resolved_path), "%s", resolved);
  pc->place = place ? 1 : 0;
  if (key && host_profile_key_valid(key)) {
    char norm[128];

    host_profile_norm_seq(key, norm, sizeof(norm));
    snprintf(pc->key, sizeof(pc->key), "%s", norm);
  }
  return 1;
}


static int host_profile_binding_parse_surfaces(
    const PJson *arr, char surfaces[][32], int max) {
  int i;
  int j;
  int n = 0;

  if (!arr)
    return 0;
  if (arr->kind != PJ_ARR || arr->n <= 0 || arr->n > max)
    return -1;
  for (i = 0; i < arr->n; i++) {
    const PJson *item = arr->items ? arr->items[i] : NULL;

    if (!item || item->kind != PJ_STR ||
        !host_profile_binding_surface_valid(item->str))
      return -1;
    for (j = 0; j < n; j++) {
      if (strcmp(surfaces[j], item->str) == 0)
        break;
    }
    if (j < n)
      continue;
    if (n >= max)
      return -1;
    snprintf(surfaces[n], 32, "%s", item->str);
    n++;
  }
  return n;
}

static void host_profile_binding_add(Host *h, const char *key,
                                     const char *command,
                                     const PJson *surfaces) {
  char nk[128];
  char nc[128];
  char parsed[HOST_PROFILE_MAX_BINDING_SURFACES][32];
  int n_surfaces;
  int i;
  int j;

  if (!h || !host_profile_key_valid(key) || !command)
    return;
  n_surfaces = host_profile_binding_parse_surfaces(
      surfaces, parsed, HOST_PROFILE_MAX_BINDING_SURFACES);
  if (n_surfaces < 0)
    return;
  host_profile_norm_seq(key, nk, sizeof(nk));
  host_command_canon(command, nc, sizeof(nc));
  if (!nc[0])
    return;
  if (host_command_find(nc) < 0 &&
      host_profile_command_find(h, nc) < 0)
    return;
  for (i = 0; i < h->profile.n_bindings; i++) {
    if (strcmp(h->profile.bindings[i].key, nk) == 0) {
      snprintf(h->profile.bindings[i].command,
               sizeof(h->profile.bindings[i].command), "%s", nc);
      memset(h->profile.bindings[i].surfaces, 0,
             sizeof(h->profile.bindings[i].surfaces));
      h->profile.bindings[i].n_surfaces = n_surfaces;
      for (j = 0; j < n_surfaces; j++)
        snprintf(h->profile.bindings[i].surfaces[j],
                 sizeof(h->profile.bindings[i].surfaces[j]), "%s",
                 parsed[j]);
      return;
    }
  }
  if (h->profile.n_bindings >= HOST_PROFILE_MAX_BINDINGS)
    return;
  i = h->profile.n_bindings++;
  snprintf(h->profile.bindings[i].key, sizeof(h->profile.bindings[i].key),
           "%s", nk);
  snprintf(h->profile.bindings[i].command,
           sizeof(h->profile.bindings[i].command), "%s", nc);
  h->profile.bindings[i].n_surfaces = n_surfaces;
  for (j = 0; j < n_surfaces; j++)
    snprintf(h->profile.bindings[i].surfaces[j],
             sizeof(h->profile.bindings[i].surfaces[j]), "%s", parsed[j]);
}


int host_profile_config_load(Host *h) {
  char why[128];
  PJson *root = NULL;
  PJson *v;
  PJson *options;
  PJson *arr;
  int i;
  int n;

  memset(&h->profile, 0, sizeof(h->profile));
  h->n_profile_cmds = 0;
  if (!h->opt.profile_config_path)
    return 0;
  root = host_profile_read_json(h->opt.profile_config_path, why, sizeof(why));
  if (!root) {
    fprintf(stderr, "host: warning: profile config unavailable (%s)\n", why);
    printf("info profile_config loaded=0 places=0 roots=0 commands=0 bindings=0\n");
    fflush(stdout);
    return -1;
  }
  if (root->kind != PJ_OBJ) {
    fprintf(stderr, "host: warning: profile config unavailable (not an object)\n");
    pj_free(root);
    printf("info profile_config loaded=0 places=0 roots=0 commands=0 bindings=0\n");
    fflush(stdout);
    return -1;
  }
  v = pj_get(root, "schema");
  if (!v || v->kind != PJ_STR || strcmp(v->str, "trich-init/v1") != 0) {
    fprintf(stderr, "host: warning: profile config unavailable (unsupported schema)\n");
    pj_free(root);
    printf("info profile_config loaded=0 places=0 roots=0 commands=0 bindings=0\n");
    fflush(stdout);
    return -1;
  }
  v = pj_get(root, "profile");
  if (v && v->kind == PJ_STR && host_profile_safe_str(v->str, 127, 0))
    snprintf(h->profile.profile, sizeof(h->profile.profile), "%s", v->str);
  arr = pj_get(root, "warnings");
  if (arr && arr->kind == PJ_ARR)
    h->profile.warnings = arr->n;

  options = pj_get(root, "options");
  if (options && options->kind == PJ_OBJ) {
    PJson *fs = pj_get(options, "core.fontSize");

    if (fs && fs->kind == PJ_NUM && isfinite(fs->num) &&
        fs->num == floor(fs->num) && fs->num >= HOST_FONT_MIN_PX &&
        fs->num <= HOST_FONT_MAX_PX) {
      if (!h->opt.size_px_explicit) {
        h->opt.size_px = (int)fs->num;
        h->profile.font_size_applied = 1;
      }
    }
    else if (fs) {
      fprintf(stderr, "host: warning: profile config ignored invalid core.fontSize\n");
    }
    {
      PJson *tm = pj_get(options, "core.theme.mode");

      if (tm && tm->kind == PJ_STR &&
          (strcmp(tm->str, "dark") == 0 || strcmp(tm->str, "light") == 0)) {
        h->opt.profile_theme = 1;
        h->opt.profile_theme_light = strcmp(tm->str, "light") == 0;
      }
      else if (tm) {
        fprintf(stderr, "host: warning: profile config ignored invalid core.theme.mode\n");
      }
    }
    {
      PJson *tp = pj_get(options, "core.theme.palette");

      if (tp && tp->kind == PJ_STR && host_theme_family_valid(tp->str)) {
        h->opt.profile_palette_set = 1;
        snprintf(h->opt.profile_palette_name,
                 sizeof(h->opt.profile_palette_name), "%s", tp->str);
      }
      else if (tp) {
        fprintf(stderr, "host: warning: profile config ignored invalid core.theme.palette\n");
      }
    }
  }

  arr = pj_get(root, "roots");
  if (arr && arr->kind == PJ_ARR) {
    for (i = 0; i < arr->n &&
                h->profile.n_roots < HOST_PROFILE_MAX_ROOTS; i++) {
      PJson *item = arr->items[i];
      char norm[4096];

      if (!item || item->kind != PJ_STR || !host_profile_safe_abs(item->str))
        continue;
      if (!host_profile_abs_norm(item->str, norm, sizeof(norm)))
        continue;
      snprintf(h->profile.roots[h->profile.n_roots],
               sizeof(h->profile.roots[h->profile.n_roots]), "%s", norm);
      h->profile.n_roots++;
    }
  }

  arr = pj_get(root, "places");
  if (arr && arr->kind == PJ_ARR) {
    for (i = 0; i < arr->n &&
                h->profile.n_places < HOST_PROFILE_MAX_PLACES; i++) {
      PJson *item = arr->items[i];
      PJson *pname;
      PJson *presolved;
      PJson *ppath;
      char norm[4096];
      int j;
      int dup = 0;

      if (!item || item->kind != PJ_OBJ)
        continue;
      pname = pj_get(item, "name");
      presolved = pj_get(item, "resolved_path");
      ppath = pj_get(item, "path");
      if (!pname || pname->kind != PJ_STR ||
          !host_profile_safe_str(pname->str, 127, 0) ||
          !presolved || presolved->kind != PJ_STR ||
          !host_profile_safe_abs(presolved->str) ||
          !host_profile_abs_norm(presolved->str, norm, sizeof(norm)))
        continue;
      for (j = 0; j < h->profile.n_places; j++) {
        if (strcmp(h->profile.places[j].name, pname->str) == 0) {
          dup = 1;
          break;
        }
      }
      if (dup)
        j = j;
      else
        j = h->profile.n_places++;
      snprintf(h->profile.places[j].name,
               sizeof(h->profile.places[j].name), "%s", pname->str);
      snprintf(h->profile.places[j].resolved_path,
               sizeof(h->profile.places[j].resolved_path), "%s", norm);
      snprintf(h->profile.places[j].path,
               sizeof(h->profile.places[j].path), "%s",
               ppath && ppath->kind == PJ_STR &&
               host_profile_safe_str(ppath->str, 4095, 1) ? ppath->str
               : norm);
    }
  }

  arr = pj_get(root, "commands");
  if (arr && arr->kind == PJ_ARR) {
    for (i = 0; i < arr->n; i++) {
      PJson *item = arr->items[i];
      PJson *name;
      PJson *kind;
      PJson *resolved;
      PJson *path;
      PJson *desc;
      PJson *key;
      PJson *place;
      char norm[4096];
      const char *keystr = NULL;

      if (!item || item->kind != PJ_OBJ)
        continue;
      name = pj_get(item, "name");
      kind = pj_get(item, "kind");
      resolved = pj_get(item, "resolved_path");
      path = pj_get(item, "path");
      desc = pj_get(item, "description");
      key = pj_get(item, "key");
      place = pj_get(item, "place");
      if (!name || name->kind != PJ_STR || !kind || kind->kind != PJ_STR ||
          strcmp(kind->str, "go") != 0 || !resolved ||
          resolved->kind != PJ_STR ||
          !host_profile_safe_abs(resolved->str) ||
          !host_profile_abs_norm(resolved->str, norm, sizeof(norm)))
        continue;
      if (key && key->kind == PJ_STR) {
        if (!host_profile_key_valid(key->str))
          continue;
        keystr = key->str;
      }
      else if (key && key->kind != PJ_NULL)
        continue;
      (void)host_profile_command_add(h, name->str,
                                     desc && desc->kind == PJ_STR ? desc->str
                                                                  : NULL,
                                     path && path->kind == PJ_STR ? path->str
                                                                  : NULL,
                                     norm, keystr,
                                     place && place->kind == PJ_BOOL
                                         ? place->boolean : 0);
    }
  }

  for (i = 0; i < h->profile.n_places; i++) {
    char cname[256];
    const HostProfilePlace *pl = &h->profile.places[i];

    snprintf(cname, sizeof(cname), "go %s", pl->name);
    {
      char *p = cname + 3;

      for (; *p; p++)
        *p = (char)tolower((unsigned char)*p);
    }
    if (host_profile_command_find(h, cname) < 0)
      (void)host_profile_command_add(h, cname, "Open place", pl->path,
                                     pl->resolved_path, NULL, 1);
  }

  arr = pj_get(root, "bindings");
  if (arr && arr->kind == PJ_ARR) {
    for (i = 0; i < arr->n; i++) {
      PJson *item = arr->items[i];
      PJson *key;
      PJson *cmd;
      PJson *surfaces;

      if (!item || item->kind != PJ_OBJ)
        continue;
      key = pj_get(item, "key");
      cmd = pj_get(item, "command");
      if (!key || key->kind != PJ_STR || !cmd || cmd->kind != PJ_STR)
        continue;
      surfaces = pj_get(item, "surfaces");
      host_profile_binding_add(h, key->str, cmd->str, surfaces);
    }
  }

  for (i = 0; i < h->profile.n_commands; i++) {
    HostProfileCommand *pc = &h->profile.commands[i];

    if (pc->key[0])
      host_profile_binding_add(h, pc->key, pc->name, NULL);
  }
  n = h->profile.n_commands;
  if (n > 0) {
    h->profile_cmds = calloc((size_t)n, sizeof(*h->profile_cmds));
    if (!h->profile_cmds) {
      pj_free(root);
      fprintf(stderr, "host: warning: profile config out of memory\n");
      return -1;
    }
    h->n_profile_cmds = n;
    for (i = 0; i < n; i++) {
      HostProfileCommand *pc = &h->profile.commands[i];
      HostCommand *hc = &h->profile_cmds[i];
      const char *key = NULL;
      int j;

      if (pc->key[0])
        key = pc->key;
      else {
        for (j = 0; j < h->profile.n_bindings; j++) {
          if (strcmp(h->profile.bindings[j].command, pc->name) == 0) {
            key = h->profile.bindings[j].key;
            break;
          }
        }
      }
      hc->name = pc->name;
      hc->description = pc->description;
      hc->key = key;
      hc->contexts = HOST_CTX_BOTH;
      hc->handler = host_cmd_profile_go;
      hc->arg = pc->name;
      hc->surfaces = HOST_SURF_ALL;
    }
  }
  h->profile.loaded = 1;
  host_options_load_from_root(h, root);
  printf("info profile_config loaded=1 profile=%s places=%d roots=%d "
         "commands=%d bindings=%d warnings=%d font_size_applied=%d\n",
         h->profile.profile, h->profile.n_places, h->profile.n_roots,
         h->profile.n_commands, h->profile.n_bindings, h->profile.warnings,
         h->profile.font_size_applied);
  fflush(stdout);
  pj_free(root);
  return 0;
}


void host_profile_bridge_apply(Host *h) {
  char why[128];
  PJson *root;
  PJson *v;
  PJson *schema;

  if (!h || h->opt.size_px_explicit || !h->opt.window_state_file)
    return;
  root = host_profile_read_json(h->opt.window_state_file, why, sizeof(why));
  if (!root)
    return;
  schema = pj_get(root, "schema");
  v = pj_get(root, "size_px");
  if (schema && schema->kind == PJ_STR &&
      strcmp(schema->str, "trich-window-state/v1") == 0 &&
      v && v->kind == PJ_NUM && isfinite(v->num) &&
      v->num == floor(v->num) && v->num >= HOST_FONT_MIN_PX &&
      v->num <= HOST_FONT_MAX_PX) {
    h->opt.size_px = (int)v->num;
    printf("info profile_config bridge_font_size=%d\n", h->opt.size_px);
    fflush(stdout);
  }
  pj_free(root);
}


/* ---------- todo 133: modified-on-disk popup actions/script hook ---------- */

static int host_disk_popup_focus_geom(Host *h, HostDiskPopupGeom *g) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h || !g || !h->svc)
    return 0;
  memset(g, 0, sizeof(*g));
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  if (v->n_panes > 0) {
    p = service_active_pane(v);
    if (!p)
      return 0;
    return host_disk_popup_pane_geom(h, v, p, g);
  }
  return host_disk_popup_local_geom(h, g);
}

static void host_disk_popup_action_log(Host *h, const char *action,
                                       int kind, const char *pane,
                                       const char *view, const char *buffer,
                                       const char *source, int ok,
                                       int response_ok, int prompt,
                                       const char *code, const char *result) {
  char pb[128];
  char vb[160];
  char bb[512];
  char cb[96];

  if (!h)
    return;
  log_escape_text_limit(pane ? pane : "", pb, sizeof(pb), 80);
  log_escape_text_limit(view ? view : "", vb, sizeof(vb), 120);
  log_escape_text_limit(buffer ? buffer : "", bb, sizeof(bb), 180);
  log_escape_text_limit(code ? code : "", cb, sizeof(cb), 80);
  printf("info host_disk_popup action=%s kind=%s pane=%s view=%s "
         "buffer=\"%s\" source=%s ok=%d response_ok=%d prompt=%d code=%s "
         "result=%s\n",
         action ? action : "-", kind == 1 ? "markdown" : "editable",
         pb[0] ? pb : "-", vb[0] ? vb : "-", bb, source ? source : "pointer",
         ok, response_ok, prompt, cb, result ? result : "-");
  fflush(stdout);
}

int host_disk_popup_action(Host *h, const HostDiskPopupGeom *g, int btn,
                           const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const char *src = source ? source : "pointer";
  const char *code = "";
  const char *result = "failed";
  const char *action = "revert";
  const char *buffer_src = "";
  char buffer[512];
  char pane[128];
  char view[160];
  int kind = 0;
  int ok = 0;
  int response_ok = 0;
  int prompt = 0;
  int flagged = 0;

  if (!h || !h->svc || !g || !g->visible)
    return 0;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  pane[0] = '\0';
  view[0] = '\0';
  buffer[0] = '\0';
  if (g->pane[0])
    snprintf(pane, sizeof(pane), "%s", g->pane);
  if (g->view[0])
    snprintf(view, sizeof(view), "%s", g->view);
  else if (ae && ae->id)
    snprintf(view, sizeof(view), "%s", ae->id);
  if (ae && ae->buffer_name && ae->buffer_name[0])
    buffer_src = ae->buffer_name;
  else if (ae && ae->title)
    buffer_src = ae->title;
  else if (g->buffer[0])
    buffer_src = g->buffer;
  snprintf(buffer, sizeof(buffer), "%s", buffer_src);
  kind = (ae && host_entry_is_markdown(ae)) ? 1 : g->kind;
  if (btn < 0 || btn > 1)
    btn = 0;
  action = kind == 1 ? (btn == 0 ? "revert" : "reload")
                     : (btn == 0 ? "revert" : "overwrite");
  flagged = ae && host_disk_popup_eligible(ae) &&
            (g->view[0] == '\0' ||
             (ae->id && strcmp(ae->id, g->view) == 0));
  if (!flagged) {
    host_disk_popup_action_log(h, action, kind, pane, view, buffer, src, 0,
                               0, 0, "no_popup", "noop");
    return 0;
  }
  if (kind == 0) {
    if (btn == 0) {
      int rc = host_service_revert_action(h, src);

      ok = rc ? 1 : 0;
      prompt = h->host_prompt_active &&
               strcmp(h->host_prompt_kind, "revert-buffer") == 0;
      response_ok = ok ? service_client_last_ok(h->svc) : 0;
      code = ok ? service_client_last_code(h->svc) : "send_failed";
      if (!ok)
        result = "failed";
      else if (prompt)
        result = "confirm";
      else if (response_ok)
        result = "reverted";
      else
        result = "denied";
    }
    else {
      ok = host_send_save_request(h, src, 0, NULL) ? 1 : 0;
      prompt = h->host_prompt_active &&
               strcmp(h->host_prompt_kind, "save-overwrite") == 0;
      response_ok = ok ? service_client_last_ok(h->svc) : 0;
      code = ok ? service_client_last_code(h->svc) : "send_failed";
      if (!ok)
        result = "failed";
      else if (prompt)
        result = "confirm";
      else if (response_ok)
        result = "saved";
      else
        result = "denied";
    }
  }
  else {
    if (btn == 0)
      ok = host_markdown_revert(h, src) ? 1 : 0;
    else
      ok = host_markdown_reload(h, src) ? 1 : 0;
    response_ok = ok ? 1 : 0;
    code = ok ? "" : service_client_last_code(h->svc);
    if (!code || !code[0])
      code = ok ? "" : "denied";
    result = ok ? "reloaded" : "denied";
  }
  host_disk_popup_action_log(h, action, kind, pane, view, buffer, src,
                             ok || prompt, response_ok, prompt, code, result);
  h->redraw_needed = 1;
  return ok || prompt;
}

int host_disk_popup_script(Host *h, char *rest) {
  char *c = rest;
  char action[64];
  char arg[64];
  HostDiskPopupGeom g;
  int btn = 0;
  int status_only = 0;

  if (!h || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "status") == 0 || strcmp(action, "geometry") == 0)
    status_only = 1;
  else if (strcmp(action, "button") == 0) {
    long n = 0;
    char *end = NULL;

    if (!split_script_word(&c, arg, sizeof(arg)))
      return -1;
    n = strtol(arg, &end, 10);
    if (!end || *end != '\0' || (n != 0 && n != 1))
      return -1;
    btn = (int)n;
  }
  else if (strcmp(action, "revert") == 0)
    btn = 0;
  else if (strcmp(action, "overwrite") == 0 || strcmp(action, "reload") == 0)
    btn = 1;
  else
    return -1;
  memset(&g, 0, sizeof(g));
  if (!host_disk_popup_focus_geom(h, &g)) {
    printf("info host_disk_popup_status active=0 pane=- view=- kind=- "
           "source=script\n");
    if (!status_only) {
      const char *name = action[0] ? action : (btn == 0 ? "revert" : "button1");
      int kind = host_entry_is_markdown(host_focused_entry(h)) ? 1 : 0;

      if (strcmp(name, "overwrite") == 0 && kind == 1)
        name = "reload";
      if (strcmp(name, "reload") == 0 && kind == 0)
        name = "overwrite";
      if (strcmp(name, "button") == 0)
        name = btn == 0 ? "revert" : (kind == 1 ? "reload" : "overwrite");
      host_disk_popup_action_log(h, name, kind, "", "", "",
                                 "script", 0, 0, 0, "no_popup", "noop");
    }
    fflush(stdout);
    return 0;
  }
  if (status_only) {
    printf("info host_disk_popup_status active=1 pane=%s view=%s kind=%s "
           "focused=%d x=%d y=%d w=%d h=%d rows=%d buttons=%d "
           "btn0=%s btn1=%s source=script\n",
           g.pane[0] ? g.pane : "-", g.view[0] ? g.view : "-",
           g.kind == 1 ? "markdown" : "editable", g.focused, g.box_x0,
           g.box_y0, g.box_x1 - g.box_x0, g.box_y1 - g.box_y0, g.rows,
           g.btn_count, g.btn_state[0], g.btn_state[1]);
    fflush(stdout);
    return 0;
  }
  {
    const char *name = action;

    if (strcmp(name, "button") == 0) {
      btn = btn == 0 ? 0 : 1;
    }
    else if (strcmp(name, "revert") == 0) {
      btn = 0;
    }
    else if (strcmp(name, "overwrite") == 0) {
      btn = 1;
    }
    else if (strcmp(name, "reload") == 0) {
      btn = 1;
    }
    else
      return -1;
    (void)host_disk_popup_action(h, &g, btn, "script");
  }
  return 0;
}

int host_modeline_icon_click(Host *h, const char *source) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  HostModeInfo mi;
  char pane_buf[96] = "-";
  char viewbuf[160] = "-";
  char iconbuf[64] = "-";
  char modebuf[64] = "-";
  int index = -1;
  int focused = 0;
  int ok;
  int opened;
  const char *src = source && source[0] ? source : "pointer";

  if (!h || !host_modeline_icon_hit(h, h->pointer_x, h->pointer_y))
    return 0;
  memset(&mi, 0, sizeof(mi));
  if (h->svc) {
    v = service_client_view(h->svc);
    if (!v)
      return 0;
    if (v->n_panes > 0) {
      if (!host_modeline_pane_at(h, h->pointer_x, h->pointer_y, &index))
        return 0;
      if (index < 0 || index >= v->n_panes)
        return 0;
      p = &v->panes[index];
      ok = host_mode_info_for_service_pane_with_host(h, v, p, &mi,
                                                     &focused);
      if (p->id && p->id[0])
        snprintf(pane_buf, sizeof(pane_buf), "%s", p->id);
      if (p->view) {
        const ServiceViewEntry *e = service_view_find_entry(v, p->view);

        log_escape_text(e && e->id ? e->id : p->view, viewbuf,
                        sizeof(viewbuf));
      }
      if (ok && mi.icon_name[0])
        snprintf(iconbuf, sizeof(iconbuf), "%s", mi.icon_name);
      if (ok && mi.mode_key[0])
        snprintf(modebuf, sizeof(modebuf), "%s", mi.mode_key);
      if (!focused && p->id && p->id[0]) {
        char fields[256];

        snprintf(fields, sizeof(fields), "\"pane\":\"%s\"", pane_buf);
        (void)host_send_window_request(h, "focus", fields);
      }
    }
    else if (v->has_buffer) {
      focused = 1;
      (void)host_mode_info_current(h, &mi, NULL, NULL);
      if (v->buffer_name)
        log_escape_text(v->buffer_name, viewbuf, sizeof(viewbuf));
      if (mi.icon_name[0])
        snprintf(iconbuf, sizeof(iconbuf), "%s", mi.icon_name);
      if (mi.mode_key[0])
        snprintf(modebuf, sizeof(modebuf), "%s", mi.mode_key);
    }
    else {
      return 0;
    }
  }
  else if (h->core && slice_current_index(h->core) >= 0) {
    const char *nm = slice_current_name(h->core);

    focused = 1;
    (void)host_mode_info_current(h, &mi, NULL, NULL);
    if (nm)
      log_escape_text(nm, viewbuf, sizeof(viewbuf));
    if (mi.icon_name[0])
      snprintf(iconbuf, sizeof(iconbuf), "%s", mi.icon_name);
    if (mi.mode_key[0])
      snprintf(modebuf, sizeof(modebuf), "%s", mi.mode_key);
  }
  else {
    return 0;
  }
  opened = host_describe_buffer_open(h, src);
  printf("info host_modeline_click ok=%d action=%s pane=%s view=\"%s\" "
         "icon=%s mode_key=%s source=%s focused=%d\n",
         opened ? 1 : 0, opened ? "describe" : "noop",
         pane_buf[0] ? pane_buf : "-", viewbuf, iconbuf, modebuf, src,
         focused);
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


const char *host_cmd_result_name(HostCmdResult r) {
  switch (r) {
  case HOST_CMD_OK:
    return "ok";
  case HOST_CMD_NOOP:
    return "noop";
  case HOST_CMD_CONTEXT:
    return "context_mismatch";
  case HOST_CMD_UNSUPPORTED:
    return "unsupported";
  default:
    return "error";
  }
}


void host_execute_overlay_log(Host *h, const char *event) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int n = host_picker_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  int sel = host_execute_selection_clamp(h, n);
  const char *pk = h && h->host_prompt_kind[0] ? h->host_prompt_kind : "execute";
  HostExecuteGeom g;
  int s = h->scale > 0 ? h->scale : 1;
  int win_w = h->width > 0 ? h->width * s : 0;
  int gx = 0;
  int gy = 0;
  int gw = 0;
  int gh = 0;
  char needle[512];
  char results[4096];
  size_t used = 0;
  int i;

  if (host_execute_geom(h, win_w, &g)) {
    gx = g.x0;
    gy = g.y0;
    gw = g.x1 - g.x0;
    gh = g.y1 - g.y0;
  }
  log_escape_text(h->host_prompt_text, needle, sizeof(needle));
  results[0] = '\0';
  for (i = 0; i < n; i++) {
    const char *name = list[i]->name;
    int k = snprintf(results + used, sizeof(results) - used, "%s%s",
                     i ? "|" : "", name);

    if (k < 0 || (size_t)k >= sizeof(results) - used)
      break;
    used += (size_t)k;
  }
  printf("info execute_overlay active=%d kind=%s needle=\"%s\" count=%d "
         "selection=%d command=\"%s\" results=\"%s\" pane=%s x=%d y=%d w=%d "
         "h=%d event=%s mode=%s\n",
         h->host_prompt_active, pk, needle, n, sel,
         sel >= 0 && sel < n ? list[sel]->name : "", results,
         g.pane[0] ? g.pane : "-", gx, gy, gw, gh,
         event ? event : "", host_command_mode_name(h));
  fflush(stdout);
}


static void host_execute_history_add(Host *h, const char *name) {
  int i;

  if (!name || !name[0])
    return;
  if (h->host_execute_history_count > 0 &&
      strcmp(h->host_execute_history[0], name) == 0)
    return;
  if (h->host_execute_history_count < 64)
    h->host_execute_history_count++;
  for (i = h->host_execute_history_count - 1; i > 0; i--)
    memcpy(h->host_execute_history[i], h->host_execute_history[i - 1],
           sizeof(h->host_execute_history[i]));
  snprintf(h->host_execute_history[0], sizeof(h->host_execute_history[0]),
           "%s", name);
  host_prompt_history_save(h);
}


int host_execute_open(Host *h, const char *needle) {
  if (h->host_prompt_active &&
      strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
      strcmp(h->host_prompt_kind, "code-steer") != 0)
    host_prompt_clear(h, "cancel");
  host_prompt_open(h, "execute", "", "", "", needle ? needle : "");
  return 1;
}


int host_describe_command_prompt_open(Host *h, const char *source) {
  if (!h)
    return 0;
  if (h->host_prompt_active) {
    if (strcmp(h->host_prompt_kind, "describe-command") == 0)
      return 0;
    if (strcmp(h->host_prompt_kind, "code-prompt") != 0 &&
        strcmp(h->host_prompt_kind, "code-steer") != 0)
      host_prompt_clear(h, "cancel");
  }
  host_prompt_open(h, "describe-command", "", "", "", "");
  printf("info describe_command_prompt active=1 mode=%s context=%s "
         "event=open source=%s\n",
         host_command_surface_name(h), h->svc ? "service" : "core",
         source ? source : "");
  fflush(stdout);
  return 1;
}


static int host_execute_named_impl(Host *h, const char *input,
                                   const char *source, const char *action);

int host_execute_named(Host *h, const char *input, const char *source,
                              const char *action) {
  char old_echo[256];
  unsigned long gen = 0;
  int outer;
  int rc;

  if (!h)
    return -1;
  outer = host_input_echo_guard_enter(h, old_echo, sizeof(old_echo), &gen);
  rc = host_execute_named_impl(h, input, source, action);
  host_input_echo_guard_leave(h, outer, old_echo, gen);
  return rc;
}

static int host_execute_named_impl(Host *h, const char *input,
                                   const char *source, const char *action) {
  char canon[256];
  char esc[512];
  const HostCommand *cmd;
  const char *ctx = h->svc ? "service" : "core";
  const char *mode = host_command_mode_name(h);
  int surface = host_command_surface(h);
  HostCmdResult r;
  int ok;
  int response_ok;
  int seq = 0;
  const char *rname;

  if (h) {
    host_pending_clear(h, "command");
    host_shrug_clear(h);
    host_message_echo_clear(h);
  }
  host_command_canon(input, canon, sizeof(canon));
  cmd = host_command_find_any(h, canon);
  log_escape_text(canon[0] ? canon : (input ? input : ""), esc,
                  sizeof(esc));
  if (!cmd) {
    if (h)
      host_universal_reset(h);
    printf("info host_command kind=execute command=\"%s\" source=%s "
           "context=%s ok=0 result=unknown response_ok=0 seq=0 "
           "reason=unknown_command mode=%s\n",
           esc, source ? source : "", ctx, mode);
    printf("info host_prompt_result kind=execute action=%s command=\"%s\" "
           "ok=0 source=%s context=%s result=unknown\n",
           action ? action : "run", esc, source ? source : "", ctx);
    fflush(stdout);
    return -1;
  }
  if (strcmp(cmd->name, "scroll up") != 0 &&
      strcmp(cmd->name, "scroll down") != 0 &&
      strcmp(cmd->name, "recenter") != 0)
    h->page_goal_valid = 0;
  if ((cmd->contexts & (h->svc ? HOST_CTX_SERVICE : HOST_CTX_CORE)) == 0 ||
      !host_command_surface_match(cmd, surface))
    r = HOST_CMD_CONTEXT;
  else {
    char prev_source[16];
    int prev_u = h->host_active_universal_arg;
    int key_u = h->host_key_universal_arg;

    if (key_u > 1)
      h->host_key_universal_arg = 0;
    snprintf(prev_source, sizeof(prev_source), "%s", h->host_active_source);
    snprintf(h->host_active_source, sizeof(h->host_active_source), "%s",
             source ? source : "command");
    h->host_active_universal_arg =
        key_u > 1 ? key_u : host_universal_take(h, cmd->name);
    r = cmd->handler(h, cmd->arg);
    h->host_active_universal_arg = prev_u;
    snprintf(h->host_active_source, sizeof(h->host_active_source), "%s",
             prev_source);
  }
  snprintf(h->host_last_command, sizeof(h->host_last_command), "%s",
           cmd->name);
  host_execute_history_add(h, cmd->name);
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    seq = v ? v->seq : 0;
    response_ok = service_client_last_ok(h->svc);
  }
  else
    response_ok = 1;
  ok = r == HOST_CMD_OK ? 1 : 0;
  rname = host_cmd_result_name(r);
  printf("info host_command kind=execute command=\"%s\" source=%s context=%s "
         "ok=%d result=%s response_ok=%d seq=%d reason=%s mode=%s\n",
         cmd->name, source ? source : "", ctx, ok, rname, response_ok, seq,
         rname, mode);
  printf("info host_prompt_result kind=execute action=%s command=\"%s\" "
         "ok=%d source=%s context=%s result=%s\n",
         action ? action : "run", cmd->name, ok, source ? source : "", ctx,
         rname);
  fflush(stdout);
  h->redraw_needed = 1;
  return 0;
}


static int host_execute_run_index(Host *h, int index, const char *source,
                                  const char *action) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int n = host_picker_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  int sel;
  char name[160];
  const char *ctx = h->svc ? "service" : "core";

  if (n <= 0) {
    host_prompt_error_log(h, "no_match");
    printf("info host_prompt_result kind=execute action=%s command=\"\" "
           "ok=0 source=%s context=%s result=no_match\n",
           action ? action : "submit", source ? source : "prompt", ctx);
    fflush(stdout);
    return 1;
  }
  if (index < 0 || index >= n)
    index = host_execute_selection_clamp(h, n);
  sel = index;
  snprintf(name, sizeof(name), "%s", list[sel]->name);
  host_prompt_clear(h, "submit");
  (void)host_execute_named(h, name, source ? source : "prompt",
                           action ? action : "submit");
  if (h->svc && !h->host_prompt_active)
    host_prompt_owner_sync(h);
  return 1;
}


int host_execute_prompt_submit(Host *h) {
  return host_execute_run_index(h, -1, "prompt", "submit");
}


int host_describe_command_prompt_submit_index(Host *h, int index) {
  const HostCommand *list[HOST_COMMAND_PICKER_MAX];
  int n;
  int sel;
  char name[256];
  const char *ctx = h->svc ? "service" : "core";
  char esc[512];
  int ok;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "describe-command") != 0)
    return 0;
  n = host_describe_command_filter(h, h->host_prompt_text, list, HOST_COMMAND_PICKER_MAX);
  if (n <= 0) {
    host_prompt_error_log(h, "no_match");
    printf("info host_prompt_result kind=describe-command action=submit "
           "command=\"\" ok=0 source=prompt context=%s result=no_match\n",
           ctx);
    fflush(stdout);
    return 1;
  }
  if (index < 0 || index >= n)
    index = host_execute_selection_clamp(h, n);
  sel = index;
  snprintf(name, sizeof(name), "%s", list[sel]->name);
  host_prompt_clear(h, "submit");
  ok = host_describe_command_open(h, name, "prompt");
  log_escape_text(name, esc, sizeof(esc));
  printf("info host_prompt_result kind=describe-command action=submit "
         "command=\"%s\" ok=%d source=prompt context=%s result=%s\n",
         esc, ok, ctx, ok ? "ok" : "failed");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}


int host_describe_command_prompt_submit(Host *h) {
  return host_describe_command_prompt_submit_index(h, -1);
}


int host_execute_pointer_click(Host *h, double lx, double ly) {
  int index = -1;

  if (!h || !host_prompt_is_execute_picker(h))
    return 0;
  if (!host_execute_hit_at(h, lx, ly, &index))
    return 0;
  if (index < 0) {
    h->redraw_needed = 1;
    return 1;
  }
  h->host_execute_selection = index;
  host_execute_overlay_log(h, "select");
  if (strcmp(h->host_prompt_kind, "describe-command") == 0)
    (void)host_describe_command_prompt_submit_index(h, index);
  else
    (void)host_execute_run_index(h, index, "pointer", "submit");
  return 1;
}


int host_code_new_script_control(Host *h, const char *action) {
  const ServiceView *v;
  const ServiceViewEntry *e;

  if (!h || !h->svc || !action)
    return 0;
  v = service_client_view(h->svc);
  e = v ? service_active_entry(v) : NULL;
  if (!e || !host_entry_is_code_new(e))
    return 0;
  if (strcmp(action, "agent") == 0) {
    host_code_picker_open_agent(h, e, "script");
    return h->host_prompt_active &&
           strcmp(h->host_prompt_kind, "code-agent-picker") == 0;
  }
  if (strcmp(action, "model") == 0) {
    host_code_picker_open_model(h, e, "script");
    return h->host_prompt_active &&
           strcmp(h->host_prompt_kind, "code-model-picker") == 0;
  }
  if (strcmp(action, "thinking") == 0) {
    int mode = host_code_new_thinking_mode_for_entry(h, e);
    const char *name;

    mode = (mode + 1) % 3;
    name = host_code_thinking_mode_name(mode);
    return host_code_new_update_control(h, e, "thinking", name, "script");
  }
  return 0;
}
