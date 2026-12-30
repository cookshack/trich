#!/bin/sh
# weight: 4800
set -eu

. "$(dirname "$0")/lib.sh"

# 194. Todo 162 global key/chord routing from every surface:
#   - C-x C-c / C-x C-z normal safe quit handling from About/special/core and
#     clean/dirty/busy prompts via host_quit_request_event source/keyseq;
#   - global key matrix (C-x C-s, C-x C-f, C-x k, C-x C-b, C-x A-b, C-x C-j,
#     C-o, C-h k/a/C-a/c/b/s/u, A-x/A-x, A-$, profile bindings, pending
#     prefix display/cancel and unbound C-x z key_empty/shrug) across host
#     special/utility/overlay/prompt/context-menu/core surfaces;
#   - preserved local keys (About q/n/p/scroll, Options edit, prompt text,
#     y/n prompt answers, describe-key verbatim capture) and docs precedence;
#   - PPM/ink evidence and token/secret non-leak.

GK_ROOT="$TMP/gk194"
EMPTY_FIX="$GK_ROOT/empty.events.jsonl"
BUSY_FIX="$GK_ROOT/busy.events.jsonl"
GK_BIN="$GK_ROOT/bin"
GK_HOME="$GK_ROOT/home"
mkdir -p "$GK_ROOT" "$GK_BIN" "$GK_HOME"
printf '{"type":"server.connected","data":{}}\n' >"$EMPTY_FIX"
cat >"$BUSY_FIX" <<'EOF'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_one","title":"Fix parser","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_one"}}
{"type":"session.created","data":{"sessionID":"ses_two","title":"Scan tests","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_two"}}
EOF
cat >"$GK_BIN/man" <<'EOF'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - live key test page\n\nSEE ALSO\n       printf(3)\n'
exit 0
EOF
chmod +x "$GK_BIN/man"

cat >"$GK_ROOT/profile.json" <<'JSON'
{"schema":"trich-init/v1","profile":"GlobalKeys162","options":{},"commands":[],"bindings":[{"key":"C-c t","command":"toggle theme"},{"key":"C-h t","command":"toggle theme"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$GK_ROOT/profile.json"

fail() {
  echo "test: 194 global keys $*" >&2
  exit 1
}

must() {
  file=$1
  pat=$2
  desc=$3
  grep -q -- "$pat" "$file" || {
    echo "test: 194 global keys $desc missing $pat" >&2
    grep -E '^info (host_|about_|options_|buffers_|man_|vc_|messages_|describe_|describe_key|ascii_|spell_|pending_sequence|host_context_menu|script_step|window_request|core input)' "$file" >&2 | tail -120 || true
    fail "$desc"
  }
}

must_not() {
  file=$1
  pat=$2
  desc=$3
  if grep -q -- "$pat" "$file"; then
    echo "test: 194 global keys $desc unexpected $pat" >&2
    grep -- "$pat" "$file" >&2 | tail -80 || true
    fail "$desc"
  fi
}

count_is() {
  file=$1
  pat=$2
  want=$3
  desc=$4
  got=$(grep -c -- "$pat" "$file" || true)
  if [ "$got" -ne "$want" ]; then
    grep -- "$pat" "$file" >&2 || true
    fail "$desc count $got != $want"
  fi
}

# Start a fresh service for each scenario; sets GK_SOCK/GK_TOKEN/GK_*_PID.
start_svc() {
  name=$1
  fixture=$2
  work=$3
  shift 3
  GK_NAME=$name
  GK_DIR="$GK_ROOT/$name"
  GK_RT="$GK_DIR/runtime"
  GK_SOCK="$GK_RT/context.sock"
  GK_TOKEN="$GK_RT/token"
  GK_WORK=$work
  mkdir -p "$GK_RT" "$GK_WORK"
  chmod 700 "$GK_RT"
  PATH="$GK_BIN:$PATH" HOME="$GK_HOME" "$GO_WRAPPER" --service socket \
    --runtime-dir "$GK_RT" --work "$GK_WORK" \
    --context-id "ctx-gk194-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$fixture" "$@" \
    >"$GK_DIR/svc.out" 2>"$GK_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$GK_SOCK" ] && [ "$i" -lt 400 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || {
      cat "$GK_DIR/svc.err" >&2 || true
      fail "$name service exited early"
    }
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$GK_SOCK" ] || {
    cat "$GK_DIR/svc.err" >&2 || true
    fail "$name service socket missing"
  }
  GK_TOKEN_VALUE=$(cat "$GK_TOKEN")
  printf '%s\n' "$GK_TOKEN_VALUE" >"$GK_ROOT/token.$name"
}

stop_svc() {
  name=$GK_NAME
  printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' \
    >"$GK_DIR/quit.jsonl"
  node "$AGENT_CLI" --socket "$GK_SOCK" --token-file "$GK_TOKEN" \
    --role command --session "ses_gk194_$name" <"$GK_DIR/quit.jsonl" \
    >"$GK_DIR/quit.out" 2>"$GK_DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || {
    cat "$GK_DIR/quit.out" "$GK_DIR/quit.err" >&2 || true
    fail "$name service quit exit $rc"
  }
  [ ! -e "$GK_SOCK" ] || fail "$name socket not removed"
  [ ! -e "$GK_TOKEN" ] || fail "$name token not removed"
}

svc_alive() {
  kill -0 "$SVC_PID" 2>/dev/null || fail "$GK_NAME service died"
  [ -S "$GK_SOCK" ] && [ -f "$GK_TOKEN" ] || fail "$GK_NAME socket/token missing"
}

run_host() {
  name=$1
  script=$2
  shift 2
  H_DIR="$GK_DIR/$name"
  mkdir -p "$H_DIR"
  set +e
  PATH="$GK_BIN:$PATH" HOME="$GK_HOME" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY=wayland-test timeout -k 5 40 "$BIN" \
    --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role edit \
    --work "$GK_WORK" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$H_DIR/steps" --ppm "$H_DIR/final.ppm" \
    --width 800 --height 400 "$@" \
    >"$H_DIR/out" 2>"$H_DIR/err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    cat "$H_DIR/out" "$H_DIR/err" >&2 || true
    fail "$name/$GK_NAME host exit $rc"
  }
  grep -q '^stage ready ' "$H_DIR/err" || {
    cat "$H_DIR/err" >&2 || true
    fail "$name/$GK_NAME missing ready stage"
  }
  if grep -q 'script_step .*response_ok=0' "$H_DIR/out"; then
    grep 'script_step .*response_ok=0' "$H_DIR/out" >&2 || true
    fail "$name/$GK_NAME rejected script action"
  fi
  H_OUT="$H_DIR/out"
  H_PPM="$H_DIR/final.ppm"
  H_STEPS="$H_DIR/steps"
}

run_core() {
  name=$1
  script=$2
  text=$3
  shift 3
  H_DIR="$GK_ROOT/core-$name"
  mkdir -p "$H_DIR"
  set +e
  PATH="$GK_BIN:$PATH" HOME="$GK_HOME" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
    --exit-after-ready --text "$text" --script "$script" \
    --ppm-step-dir "$H_DIR/steps" --ppm "$H_DIR/final.ppm" \
    --width 800 --height 400 "$@" \
    >"$H_DIR/out" 2>"$H_DIR/err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    cat "$H_DIR/out" "$H_DIR/err" >&2 || true
    fail "core $name exit $rc"
  }
  grep -q '^stage ready ' "$H_DIR/err" || {
    cat "$H_DIR/err" >&2 || true
    fail "core $name missing ready stage"
  }
  H_OUT="$H_DIR/out"
  H_PPM="$H_DIR/final.ppm"
  H_STEPS="$H_DIR/steps"
}

# Prepare the shared clean service workspace (git for VC, md for Markdown).
GS_WORK="$GK_ROOT/clean-work"
mkdir -p "$GS_WORK"
printf 'alpha\n' >"$GS_WORK/a.txt"
printf '# Title\n\nalpha markdown body\n' >"$GS_WORK/doc.md"
(cd "$GS_WORK" && git init -q -b main && \
  git config user.name "GK194" && git config user.email "gk194@example.test" && \
  git add a.txt doc.md && git commit -q -m "initial") || fail "git setup"
printf 'alpha changed\n' >"$GS_WORK/a.txt"

# =====================================================================
# 1. Quit / restart alias from About + core About (clean).
# =====================================================================
start_svc clean "$EMPTY_FIX" "$GS_WORK"
cat >"$GK_ROOT/about-exit-service.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-c
EOF
run_host about-exit-service "$GK_ROOT/about-exit-service.txt"
must "$H_OUT" '^info about_status active=1 ' "About active before service quit"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "About service C-x C-c host_exit"
must_not "$H_OUT" 'host_key_empty' "About service C-x C-c no key_empty"
must_not "$H_OUT" 'read_only_view' "About service C-x C-c no read_only_view"
must_not "$H_OUT" 'window_event type=apply .*event=\["key","C-[xc]"\]' "About service C-x C-c no service key fallthrough"
check_ppm_ink "$H_PPM" 800 400 100
svc_alive

cat >"$GK_ROOT/about-exit-z.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-z
EOF
run_host about-exit-z "$GK_ROOT/about-exit-z.txt"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-z"$' 1 "About service C-x C-z host_exit"
must_not "$H_OUT" 'host_key_empty' "About service C-x C-z no key_empty"
svc_alive
stop_svc

cat >"$GK_ROOT/core-about-exit.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-c
EOF
run_core about-exit "$GK_ROOT/core-about-exit.txt" "core global keys"
must "$H_OUT" '^info about_status active=1 ' "core About active"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core About C-x C-c host_exit"
must_not "$H_OUT" 'host_key_empty' "core About C-x C-c no key_empty"
must_not "$H_OUT" '^info core input=.*C-x' "core About C-x C-c no core key leak"
check_ppm_ink "$H_PPM" 800 400 100

cat >"$GK_ROOT/core-about-exit-z.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-z
EOF
run_core about-exit-z "$GK_ROOT/core-about-exit-z.txt" "core global keys z"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-z"$' 1 "core About C-x C-z host_exit"
must_not "$H_OUT" 'host_key_empty' "core About C-x C-z no key_empty"

# =====================================================================
# 2. Dirty About quit prompt: open/ignore/cancel/fresh/discard/exit.
# =====================================================================
GD_WORK="$GK_ROOT/dirty-work"
mkdir -p "$GD_WORK"
printf 'alpha\n' >"$GD_WORK/a.txt"
start_svc dirty "$EMPTY_FIX" "$GD_WORK"
cat >"$GK_ROOT/dirty-about.txt" <<'EOF'
open-file a.txt 1 1
text DIRTY-
key C-h
key a
about status
key C-x
key C-c
key C-x
key C-c
key Escape
about status
key C-x
key C-c
key n
EOF
run_host dirty-about "$GK_ROOT/dirty-about.txt"
must "$H_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "dirty About quit open from special"
must "$H_OUT" '^info host_prompt_dialog active=1 kind=quit-unsaved .*inline=1 .*key_hints=y/n/c ' "dirty About inline prompt render"
must_not "$H_OUT" '^info host_quit action=ignore kind=quit-unsaved .*reason=prompt_active$' "dirty About second C-x C-c not ignored"
count_is "$H_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled ' 2 "dirty About second C-x C-c cancel + Escape cancel"
must "$H_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "dirty About Escape cancel"
must "$H_OUT" '^info about_status active=1 .*source=script$' "About survives cancelled dirty quit"
must "$H_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no restart=0 source=key state=discarding' "dirty About discard no"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "dirty About discard exit"
count_is "$H_OUT" '^info host_quit action=open kind=quit-unsaved ' 3 "dirty About fresh retry prompt count"
must_not "$H_OUT" 'host_key_empty' "dirty About no key_empty"
must_not "$H_OUT" 'read_only_view' "dirty About no read_only_view"
[ "$(cat "$GD_WORK/a.txt")" = "alpha" ] || fail "dirty About discard mutated disk"
if [ -f "$H_STEPS/step-05.ppm" ] && [ -f "$H_STEPS/step-07.ppm" ]; then
  cmp -s "$H_STEPS/step-05.ppm" "$H_STEPS/step-07.ppm" && \
    fail "dirty About prompt frame did not change PPM"
  check_ppm_ink "$H_STEPS/step-07.ppm" 800 400 100
fi
check_ppm_ink "$H_PPM" 800 400 100
svc_alive
stop_svc

# =====================================================================
# 3. Busy Code About quit: no busy-agent prompt; clean About exits directly.
# =====================================================================
GB_WORK="$GK_ROOT/busy-work"
mkdir -p "$GB_WORK"
printf 'alpha\n' >"$GB_WORK/a.txt"
start_svc busy "$BUSY_FIX" "$GB_WORK"
cat >"$GK_ROOT/busy-about.txt" <<'EOF'
open-file a.txt 1 1
key C-h
key a
about status
key C-x
key C-c
EOF
run_host busy-about "$GK_ROOT/busy-about.txt"
must "$H_OUT" '^info about_status active=1 .*source=script$' "About active before busy-agent exit"
must_not "$H_OUT" 'kind=quit-busy' "busy agents no longer open a busy prompt"
must_not "$H_OUT" 'kind=quit-unsaved' "clean busy quit no dirty prompt"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "busy About direct exit"
must_not "$H_OUT" 'host_key_empty' "busy About no key_empty"
check_ppm_ink "$H_PPM" 800 400 100
svc_alive
stop_svc

# =====================================================================
# 4. Global key matrix across host special/utility surfaces + Dir/
#    Markdown/output. Each surface stays active through global actions
#    and exits with C-x C-c.
# =====================================================================
start_svc matrix "$EMPTY_FIX" "$GS_WORK"
mk_matrix() {
  surf=$1
  file="$GK_ROOT/matrix-$surf.txt"
  status_cmd=""
  case "$surf" in
    about)
      cat >"$file" <<'EOF'
key C-h
key a
about status
EOF
      status_cmd="about status"
      ;;
    options)
      cat >"$file" <<'EOF'
command run options
options status
EOF
      status_cmd="options status"
      ;;
    buffers)
      cat >"$file" <<'EOF'
command run buffers
buffers status
EOF
      status_cmd="buffers status"
      ;;
    man)
      cat >"$file" <<'EOF'
man open body 1
man wait 5000
man status
EOF
      status_cmd="man status"
      ;;
    vc)
      cat >"$file" <<'EOF'
vc open diff
vc wait 5000
vc status
EOF
      status_cmd="vc status"
      ;;
    messages)
      cat >"$file" <<'EOF'
command run messages
messages status
EOF
      status_cmd="messages status"
      ;;
    describe)
      cat >"$file" <<'EOF'
command run describe buffer
describe-buffer status
EOF
      status_cmd="describe-buffer status"
      ;;
    describe_cmd)
      cat >"$file" <<'EOF'
describe-command view about
describe-command status
EOF
      status_cmd="describe-command status"
      ;;
    describe_key)
      cat >"$file" <<'EOF'
describe-key open
describe-key key C-x C-b
describe-key status
EOF
      status_cmd="describe-key status"
      ;;
    ascii)
      cat >"$file" <<'EOF'
command run ascii
ascii status
EOF
      status_cmd="ascii status"
      ;;
    dir)
      cat >"$file" <<'EOF'
open-dir .
EOF
      ;;
    markdown)
      cat >"$file" <<'EOF'
open-file doc.md 1 1
command run rich
EOF
      ;;
    output)
      cat >"$file" <<'EOF'
command run shell command in buffer
text true
key Enter
shell-wait 3000
EOF
      ;;
    *) fail "unknown matrix surface $surf" ;;
  esac
  cat >>"$file" <<'EOF'
key C-x C-s
key A-$
key A-x
key Escape
key A-x
key Escape
key C-x C-f
key Escape
key C-h k
key Escape
key C-h c
key Escape
key C-x
key z
EOF
  [ -z "$status_cmd" ] || printf '%s\n' "$status_cmd" >>"$file"
  cat >>"$file" <<'EOF'
key C-x
key C-c
EOF
}

for surf in about options buffers man vc messages describe describe_cmd \
            describe_key ascii dir markdown output; do
  mk_matrix "$surf"
  run_host "matrix-$surf" "$GK_ROOT/matrix-$surf.txt"
  case "$surf" in
    about) must "$H_OUT" '^info about_status active=1 ' "matrix About active" ;;
    options) must "$H_OUT" '^info options_status active=1 ' "matrix Options active" ;;
    buffers) must "$H_OUT" '^info buffers_status active=1 ' "matrix Buffers active" ;;
    man) must "$H_OUT" '^info man_status active=1 ' "matrix Man active" ;;
    vc) must "$H_OUT" '^info vc_status active=1 ' "matrix VC active" ;;
    messages) must "$H_OUT" '^info messages_status active=1 ' "matrix Messages active" ;;
    describe) must "$H_OUT" '^info describe_buffer_status active=1 ' "matrix Describe active" ;;
    describe_cmd) must "$H_OUT" '^info describe_command_status active=1 ' "matrix Describe Cmd active" ;;
    describe_key) must "$H_OUT" '^info describe_key_view_status active=1 ' "matrix Describe Key utility active" ;;
    ascii) must "$H_OUT" '^info ascii_status active=1 ' "matrix ASCII utility active" ;;
    dir) must "$H_OUT" 'active_kind=listing active_title="Dir ' "matrix Dir active" ;;
    markdown) must "$H_OUT" 'active_kind=markdown ' "matrix Markdown active" ;;
    output) must "$H_OUT" 'active_kind=output ' "matrix output active" ;;
  esac
  must "$H_OUT" '^info host_command kind=execute command="save" source=key context=service ' "matrix $surf C-x C-s handled"
  must "$H_OUT" '^info host_command kind=execute command="spell check word at point" source=key ' "matrix $surf A-\$ handled"
  count_is "$H_OUT" '^info host_prompt active=1 kind=execute .* event=open$' 2 "matrix $surf A-x/A-x execute prompts"
  count_is "$H_OUT" '^info host_prompt active=1 kind=execute .* event=cancel$' 2 "matrix $surf A-x/A-x cancels"
  must "$H_OUT" '^info host_prompt active=1 kind=open-file .* event=open$' "matrix $surf C-x C-f prompt"
  must "$H_OUT" '^info host_prompt active=1 kind=open-file .* event=cancel$' "matrix $surf C-x C-f cancel"
  must "$H_OUT" '^info host_prompt active=1 kind=describe-key .* event=open$' "matrix $surf C-h k prompt"
  must "$H_OUT" '^info host_prompt active=1 kind=describe-key .* event=cancel$' "matrix $surf C-h k cancel"
  must "$H_OUT" '^info host_prompt active=1 kind=describe-command .* event=open$' "matrix $surf C-h c prompt"
  must "$H_OUT" '^info host_prompt active=1 kind=describe-command .* event=cancel$' "matrix $surf C-h c cancel"
  must "$H_OUT" '^info host_key_empty seq="C-x z" source=key ' "matrix $surf unbound C-x z key_empty"
  must "$H_OUT" '^info host_shrug source=key seq="C-x z" ' "matrix $surf unbound C-x z shrug"
  must "$H_OUT" '^info pending_sequence action=clear seq="C-x" context=service reason=resolved$' "matrix $surf pending C-x resolved"
  count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "matrix $surf C-x C-c exit"
  must_not "$H_OUT" 'host_key_empty seq="C-x C-c"' "matrix $surf quit not key_empty"
  must_not "$H_OUT" 'read_only_view' "matrix $surf no read_only_view"
  check_ppm_ink "$H_PPM" 800 400 100
  svc_alive
done

# =====================================================================
# 5. Global transformations from About: C-x C-b bury, C-x C-j parent,
#    C-x k close, C-x A-b buffers, C-o pane split, C-h b/s/u/a/C-a.
# =====================================================================
cat >"$GK_ROOT/about-global-actions.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-b
EOF
run_host about-bury "$GK_ROOT/about-global-actions.txt"
must "$H_OUT" '^info host_bury action=bury source=key ok=1 result=ok' "About C-x C-b service bury"
must "$H_OUT" '^info window_request .* op=bury ' "About C-x C-b bury request"
must_not "$H_OUT" 'host_key_empty' "About C-x C-b no key_empty"

cat >"$GK_ROOT/about-parent.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-j
EOF
run_host about-parent "$GK_ROOT/about-parent.txt"
must "$H_OUT" '^info window_request .* op=open-dir ' "About C-x C-j parent request"
must_not "$H_OUT" 'host_key_empty' "About C-x C-j no key_empty"

cat >"$GK_ROOT/about-close-buffer.txt" <<'EOF'
key C-h
key a
about status
key C-x
key k
about status
EOF
run_host about-close-buffer "$GK_ROOT/about-close-buffer.txt"
must "$H_OUT" '^info host_close_buffer phase=close source=key action=close choice=none view=special path="about" ok=1 response_ok=1 code=closed_special' "About C-x k closes special"
must "$H_OUT" '^info about_status active=0 ' "About closed after C-x k"
must_not "$H_OUT" 'host_key_empty' "About C-x k no key_empty"

cat >"$GK_ROOT/about-buffers.txt" <<'EOF'
key C-h
key a
about status
key C-x
key A-b
buffers status
key C-x
key C-c
EOF
run_host about-buffers "$GK_ROOT/about-buffers.txt"
must "$H_OUT" '^info buffers_open .*source=key$' "About C-x A-b opens Buffers"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Buffers opened from About C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "About C-x A-b no key_empty"

cat >"$GK_ROOT/about-split.txt" <<'EOF'
key C-h
key a
about status
key C-o
about status
key C-x
key C-c
EOF
run_host about-split "$GK_ROOT/about-split.txt"
must "$H_OUT" '^info host_pane_next_or_split command="pane next or split" branch=split ' "About C-o split"
must "$H_OUT" '^info window_request .* op=pane .*"action":"split"' "About C-o pane split request"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "About C-o then C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "About C-o no key_empty"

cat >"$GK_ROOT/about-help-keys.txt" <<'EOF'
key C-h
key a
about status
key C-h
key a
about status
key C-h
key C-a
about status
key C-h
key b
describe-buffer status
key C-x
key C-c
EOF
run_host about-help-keys "$GK_ROOT/about-help-keys.txt"
must "$H_OUT" '^info about_open ok=1 active=1 .*refreshed=1 source=key$' "About C-h a refresh"
must "$H_OUT" '^info about_open ok=1 active=1 .*source=key$' "About C-h C-a reopen"
must "$H_OUT" '^info describe_buffer_open ok=1 active=1 .* source=key$' "About C-h b describe buffer"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Describe opened from About C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "About help keys no key_empty"

cat >"$GK_ROOT/about-messages-man.txt" <<'EOF'
key C-h
key a
about status
key C-h
key s
messages status
key C-h
key a
about status
key C-h
key u
key Escape
about status
key C-x
key C-c
EOF
run_host about-messages-man "$GK_ROOT/about-messages-man.txt"
must "$H_OUT" '^info messages_open ok=1 active=1 .*source=key$' "About C-h s messages"
must "$H_OUT" '^info about_open ok=1 active=1 .*source=key$' "Messages C-h a About"
must "$H_OUT" '^info host_prompt active=1 kind=man-query .*event=open$' "About C-h u man prompt"
must "$H_OUT" '^info host_prompt active=1 kind=man-query .*event=cancel$' "About C-h u prompt cancel"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "About C-h u then C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "About messages/man keys no key_empty"

# Pending prefix display/cancel and About local navigation preserved.
cat >"$GK_ROOT/about-pending-local.txt" <<'EOF'
key C-h
key a
about status
about page-down
about status
key n
about status
key p
about status
key C-x
key C-g
about status
key C-x
key Escape
about status
key C-x
key C-c
EOF
run_host about-pending-local "$GK_ROOT/about-pending-local.txt"
must "$H_OUT" '^info about_scroll action=scroll .* moved=1 source=script$' "About local page-down preserved"
count_is "$H_OUT" '^info pending_sequence action=clear seq="C-x" context=service reason=cancel$' 2 "About pending C-x cancel C-g/Escape"
must "$H_OUT" '^info about_status active=1 ' "About still active after pending cancel"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "About pending then exit"
must_not "$H_OUT" 'host_key_empty' "About pending/local no key_empty"

# Profile binding works from special view and prompts; global commands cancel
# an active prompt before running.
cat >"$GK_ROOT/about-profile.txt" <<'EOF'
key C-h
key a
about status
key C-c
key t
about status
key C-x
key C-f
key C-c
key t
about status
key C-x
key C-c
EOF
run_host about-profile "$GK_ROOT/about-profile.txt" --profile-config "$GK_ROOT/profile.json"
count_is "$H_OUT" '^info profile_binding key="C-c t" command="toggle theme" source=key$' 2 "Profile binding applies on About special and open-file prompt"
count_is "$H_OUT" '^info host_command kind=execute command="toggle theme" source=key context=service ok=1 result=ok ' 2 "Profile command executes from About and prompt"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=open$' "Profile test open-file prompt opened"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=cancel$' "Profile binding cancels open-file prompt before executing"
must "$H_OUT" '^info about_status active=1 ' "About still active after profile prompt cancel"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Profile test exit"
must_not "$H_OUT" 'host_key_empty seq="C-c t"' "Profile binding no longer swallowed in prompt"
must_not "$H_OUT" 'host_key_empty seq="C-x C-c"' "Profile test quit not key_empty"
stop_svc

# =====================================================================
# 6. Core/no-service special + utility global matrix, C-x C-f core.
# =====================================================================
cat >"$GK_ROOT/core-about-matrix.txt" <<'EOF'
key C-h
key a
about status
key C-x C-s
key A-$
key A-x
key Escape
key A-x
key Escape
key C-h k
key Escape
key C-h c
key Escape
key C-x
key z
about status
key C-x
key C-c
EOF
run_core core-about-matrix "$GK_ROOT/core-about-matrix.txt" "core matrix"
must "$H_OUT" '^info about_status active=1 ' "core About matrix active"
must "$H_OUT" '^info host_command kind=execute command="save" source=key context=core ' "core About C-x C-s structured"
must "$H_OUT" '^info host_command kind=execute command="spell check word at point" source=key context=core ' "core About A-\$ structured"
count_is "$H_OUT" '^info host_prompt active=1 kind=execute .* event=open$' 2 "core About A-x/A-x prompts"
must "$H_OUT" '^info host_prompt active=1 kind=describe-key .*event=open$' "core About C-h k prompt"
must "$H_OUT" '^info host_prompt active=1 kind=describe-command .*event=open$' "core About C-h c prompt"
must "$H_OUT" '^info host_key_empty seq="C-x z" source=key context=core ' "core About C-x z key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core About matrix exit"
must_not "$H_OUT" 'host_key_empty seq="C-x C-c"' "core About quit not key_empty"
check_ppm_ink "$H_PPM" 800 400 100

cat >"$GK_ROOT/core-ascii-matrix.txt" <<'EOF'
command run ascii
ascii status
key C-x C-s
key A-$
key A-x
key Escape
key A-x
key Escape
key C-h k
key Escape
key C-h c
key Escape
key C-x
key z
ascii status
key C-x
key C-c
EOF
run_core core-ascii-matrix "$GK_ROOT/core-ascii-matrix.txt" "core ascii matrix"
must "$H_OUT" '^info ascii_status active=1 ' "core ASCII utility active"
must "$H_OUT" '^info host_command kind=execute command="save" source=key context=core ' "core ASCII C-x C-s structured"
must "$H_OUT" '^info host_command kind=execute command="spell check word at point" source=key context=core ' "core ASCII A-\$ structured"
must "$H_OUT" '^info host_key_empty seq="C-x z" source=key context=core ' "core ASCII C-x z key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core ASCII matrix exit"
must_not "$H_OUT" 'host_key_empty seq="C-x C-c"' "core ASCII quit not key_empty"

cat >"$GK_ROOT/core-describe-key-matrix.txt" <<'EOF'
describe-key open
describe-key key C-x C-b
describe-key status
key C-x C-s
key A-$
key A-x
key Escape
key C-x
key z
describe-key status
key C-x
key C-c
EOF
run_core core-describe-key-matrix "$GK_ROOT/core-describe-key-matrix.txt" "core describe key"
must "$H_OUT" '^info describe_key_view_status active=1 ' "core Describe Key utility active"
must "$H_OUT" '^info host_command kind=execute command="save" source=key context=core ' "core Describe Key C-x C-s structured"
must "$H_OUT" '^info host_key_empty seq="C-x z" source=key context=core ' "core Describe Key C-x z key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core Describe Key exit"

cat >"$GK_ROOT/core-about-actions.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-j
about status
key C-x
key A-b
about status
key C-o
about status
key C-h
key u
about status
key C-x
key C-b
about status
key C-h
key a
about status
key C-x
key k
about status
key C-x
key C-c
EOF
run_core core-about-actions "$GK_ROOT/core-about-actions.txt" "core about actions"
must "$H_OUT" '^info host_key_noop key="C-x C-j" command="parent" reason=no_parent_context context=core ' "core About C-x C-j structured noop"
must "$H_OUT" '^info host_key_noop key="C-x A-b" command="buffers" reason=no_service context=core ' "core About C-x A-b structured noop"
must "$H_OUT" '^info host_key_noop key="C-h u" command="man" reason=no_service context=core ' "core About C-h u structured noop"
must "$H_OUT" '^info host_pane_next_or_split command="pane next or split" branch=noop reason=core_no_panes ' "core About C-o core no-panes noop"
must "$H_OUT" '^info about_close action=bury .*source=key' "core About C-x C-b bury"
must "$H_OUT" '^info about_close action=close .*source=key' "core About C-x k close"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core About actions exit"
must_not "$H_OUT" 'host_key_empty' "core About actions no key_empty"

cat >"$GK_ROOT/core-about-openfile.txt" <<'EOF'
key C-h
key a
about status
key C-x
key C-f
key Escape
key C-x
key C-c
EOF
run_core core-about-openfile "$GK_ROOT/core-about-openfile.txt" "core about openfile"
must "$H_OUT" '^info about_close action=close .*source=key' "core About dismissed by C-x C-f"
must "$H_OUT" '^info core input=key command="prompt-open" ok=1' "core C-x C-f slice prompt-open"
must "$H_OUT" '^info core input=key command="prompt-cancel" ok=1' "core C-x C-f Escape prompt-cancel"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "core About openfile then exit"
must_not "$H_OUT" 'host_key_empty' "core About C-x C-f no key_empty"

# =====================================================================
# 7. Prompts/overlays: global keys from prompt, safe quit other_prompt,
#    prompt text editing and y/n preserved.
# =====================================================================
start_svc prompts "$EMPTY_FIX" "$GS_WORK"
cat >"$GK_ROOT/prompt-global.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-f
key A-x
key Escape
key C-x C-f
key A-$
key C-x C-f
key C-x C-s
key C-x C-f
text draft
key C-g
key C-x
key C-c
EOF
run_host prompt-global "$GK_ROOT/prompt-global.txt"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=open$' "prompt open-file open"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=cancel$' "prompt cancelled by global action"
count_is "$H_OUT" '^info host_prompt active=1 kind=execute .*event=open$' 1 "prompt A-x global execute open"
must "$H_OUT" '^info host_command kind=execute command="save" source=key context=service ok=1 result=ok ' "prompt C-x C-s global save"
must "$H_OUT" '^info host_command kind=execute command="spell check word at point" source=key context=service ' "prompt A-\$ global spell"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*text="draft" event=edit$' "prompt text editing preserved"
must_not "$H_OUT" 'host_key_empty seq="C-x C-s"' "prompt C-x C-s not key_empty"
must_not "$H_OUT" 'host_key_empty seq="A-\$"' "prompt A-\$ not key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "prompt test final exit"
svc_alive

# C-x C-c is a global key in every prompt: cancels the active prompt then
# runs the normal safe quit (clean exit here), with no other_prompt block.
cat >"$GK_ROOT/prompt-quit.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-f
key C-x C-c
EOF
run_host prompt-quit "$GK_ROOT/prompt-quit.txt"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=open$' "prompt-quit open-file open"
must "$H_OUT" '^info host_prompt active=1 kind=open-file .*event=cancel$' "prompt-quit open-file cancelled"
must_not "$H_OUT" '^info host_quit action=ignore ' "prompt-quit no other_prompt block"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "prompt-quit clean exit"
must_not "$H_OUT" 'host_key_empty' "prompt-quit no key_empty"
svc_alive

# y/n prompt local y/n/c and describe-key verbatim capture preserved.
cat >"$GK_ROOT/yn-capture.txt" <<'EOF'
open-file a.txt 1 1
text X
key C-x k
key n
key C-h k
key C-x C-c
key C-x C-c
EOF
run_host yn-capture "$GK_ROOT/yn-capture.txt"
must "$H_OUT" '^info host_prompt active=1 kind=close-buffer ' "close-buffer y/n prompt opened"
must "$H_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard' "y/n prompt n local answer"
must "$H_OUT" '^info describe_key key="C-x C-c" ' "describe-key captures C-x C-c verbatim"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "describe-key capture consumed quit then later exit"
must_not "$H_OUT" 'host_key_empty' "y/n capture no key_empty"
stop_svc

# =====================================================================
# 7b. Code prompt global routing: every C-h chord (including C-h s),
#     profile C-h binding and C-x root service shortcuts work from an
#     active Code prompt, cancel/replace it and never backspace+type.
# =====================================================================
start_svc codeprompt "$SCRIPT_DIR/m5-cockpit.events.jsonl" "$GS_WORK"

cat >"$GK_ROOT/cp-ch-s.txt" <<'EOF'
focus ses_main
key Enter
text abc
key C-h
key s
messages status
key q
focus ses_main
text x
key Escape
key C-x
key C-c
EOF
run_host cp-ch-s "$GK_ROOT/cp-ch-s.txt"
must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*event=open$' "Code prompt C-h s open"
must "$H_OUT" '^info messages_open ok=1 active=1 .*source=key$' "Code prompt C-h s opens Messages"
must "$H_OUT" '^info host_prompt_park active=0 kind=code-prompt owner=view-1 session=ses_main cursor=3 len=3 reason=switch ' "Code prompt C-h s parks prompt"
must "$H_OUT" '^info host_prompt_restore active=1 kind=code-prompt owner=view-1 session=ses_main cursor=3 len=3 reason=focus source=parked$' "Code prompt restored after Messages closes"
must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*text="abcx" event=edit$' "typing resumes in restored Code prompt after C-h s"
must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*text="abcx" event=cancel$' "restored Code prompt Escape cancels"
must_not "$H_OUT" 'text="abs"' "Code prompt C-h s did not backspace+s"
must_not "$H_OUT" 'host_key_empty seq="C-h s"' "Code prompt C-h s not key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Code prompt C-h s exit"

for spec in \
  "k|host_prompt active=1 kind=describe-key .* event=open" \
  "a|about_open ok=1 active=1 .*source=key" \
  "C-a|about_open ok=1 active=1 .*source=key" \
  "c|host_prompt active=1 kind=describe-command .* event=open" \
  "b|describe_buffer_open ok=1 active=1 .* source=key" \
  "B|describe_bindings_open ok=1 active=1 .*source=key" \
  "u|host_prompt active=1 kind=man-query .*event=open"; do
  chord=${spec%%|*}
  cp_expect=${spec#*|}
  f="$GK_ROOT/cp-ch-$chord.txt"
  cat >"$f" <<EOF
focus ses_main
key Enter
text abc
key C-h
key $chord
key Escape
key C-x
key C-c
EOF
  run_host "cp-ch-$chord" "$f"
  must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*event=cancel$' "Code prompt C-h $chord cancels prompt"
  must "$H_OUT" "^info $cp_expect" "Code prompt C-h $chord dispatch"
  must_not "$H_OUT" "host_key_empty seq=\"C-h $chord\"" "Code prompt C-h $chord not key_empty"
  count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Code prompt C-h $chord exit"
done

cat >"$GK_ROOT/cp-profile.txt" <<'EOF'
focus ses_main
key Enter
text abc
key C-h
key t
key C-x
key C-c
EOF
run_host cp-profile "$GK_ROOT/cp-profile.txt" --profile-config "$GK_ROOT/profile.json"
must "$H_OUT" '^info profile_binding key="C-h t" command="toggle theme" source=key$' "Code prompt profile C-h t binding"
must "$H_OUT" '^info host_command kind=execute command="toggle theme" source=key context=service ok=1 result=ok ' "Code prompt profile C-h t dispatch"
must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*event=cancel$' "Code prompt profile C-h t cancels prompt"
must_not "$H_OUT" 'host_key_empty seq="C-h t"' "Code prompt profile C-h t not key_empty"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Code prompt profile C-h t exit"

# A-g table bindings routed globally from an active Code prompt.
cp_shortcut() {
  name=$1
  label=$2
  shift 2
  f="$GK_ROOT/cp-svc-$name.txt"
  {
    printf 'focus ses_main\nkey Enter\ntext abc\n'
    for k in "$@"; do printf 'key %s\n' "$k"; done
    printf 'key Escape\nkey C-x\nkey C-c\n'
  } >"$f"
  run_host "cp-svc-$name" "$f"
  must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*event=cancel$' "Code prompt $label cancels prompt"
  must_not "$H_OUT" "host_key_empty seq=\"$label\"" "Code prompt $label not key_empty"
  count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Code prompt $label exit"
}
cp_shortcut d "C-x d" C-x d
must "$H_OUT" '^info host_prompt active=1 kind=open-dir .* event=open$' "Code prompt C-x d opens directory prompt"

cp_shortcut C-w "C-x C-w" C-x C-w
must "$H_OUT" '^info host_save_as_action action=open source=key ok=0 reason=not_editable$' "Code prompt C-x C-w save-as from Code"

cp_shortcut b "C-x b" C-x b
must "$H_OUT" '^info buffers_filter event=prompt active=1 .*source=key$' "Code prompt C-x b switch prompt"

cp_shortcut a "C-x a" C-x a
must "$H_OUT" '^info attention_buffer_open ok=1 active=1 .* source=key$' "Code prompt C-x a attention buffer"

cp_shortcut n "A-g n" A-g n
must "$H_OUT" '^info window_request .* op=attention .*"action":"next"' "Code prompt A-g n attention next"

cp_shortcut vc-status "C-x v v" C-x v v
must "$H_OUT" '^info host_command kind=execute command="vc status" source=key context=service ' "Code prompt C-x v v VC status"

cat >"$GK_ROOT/cp-svc-cxi.txt" <<'EOF'
focus ses_main
key Enter
text abc
key C-x i
key Escape
key C-x
key C-c
EOF
run_host "cp-svc-cxi" "$GK_ROOT/cp-svc-cxi.txt"
must "$H_OUT" '^info host_prompt active=1 kind=code-prompt .*event=cancel$' "Code prompt removed C-x i cancels prompt"
must_not "$H_OUT" 'op=code-interrupt' "Code prompt removed C-x i must not interrupt"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "Code prompt removed C-x i exit"

cp_shortcut revert "C-c A-r" C-c A-r
must "$H_OUT" '^info host_revert_action action=open source=key ok=0 reason=not_editable$' "Code prompt C-c A-r revert from Code"

cp_shortcut picker "C-x l" C-x l
must "$H_OUT" '^info host_prompt active=1 kind=session-picker .*event=open$' "Code prompt C-x l session picker"

cp_shortcut split "C-x 2" C-x 2
must "$H_OUT" '^info window_request .* op=pane .*"action":"split","orientation":"horizontal"' "Code prompt C-x 2 pane split"

stop_svc

# =====================================================================
# 8. Context menu preemption: global C-x C-c cancels menu then quits
#    (script and live rawkey paths), while other keys still cancel menu.
# =====================================================================
start_svc cm "$EMPTY_FIX" "$GS_WORK"
cat >"$GK_ROOT/context-menu-global.txt" <<'EOF'
open-file a.txt 1 1
right-click-at 60 60
context-menu status
key C-x
key C-c
EOF
run_host context-menu-global "$GK_ROOT/context-menu-global.txt"
must "$H_OUT" '^info host_context_menu event=cancel reason=key_global source=key .*no_mutation=1$' "context menu global key cancels menu"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "context menu global C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "context menu global no key_empty"
must_not "$H_OUT" 'read_only_view' "context menu global no read_only_view"
svc_alive

cat >"$GK_ROOT/context-menu-live.txt" <<'EOF'
open-file a.txt 1 1
right-click-at 60 60
context-menu status
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
rawkey 46 down
rawkey 46 up
rawkey 29 up
EOF
run_host context-menu-live "$GK_ROOT/context-menu-live.txt"
must "$H_OUT" '^info host_context_menu event=cancel reason=key_global source=key ' "live context menu global key cancels menu"
count_is "$H_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "live context menu C-x C-c exit"
must_not "$H_OUT" 'host_key_empty' "live context menu no key_empty"
stop_svc

# Token/secret non-leak across all retained logs/PPMs.
for f in "$GK_ROOT"/*/out "$GK_ROOT"/*/err "$GK_ROOT"/*/steps/*.ppm \
         "$GK_ROOT"/*/final.ppm "$GK_ROOT"/*/svc.out "$GK_ROOT"/*/svc.err; do
  [ -f "$f" ] || continue
  for tokf in "$GK_ROOT"/token.*; do
    [ -f "$tokf" ] || continue
    tok=$(cat "$tokf")
    if grep -aFq "$tok" "$f"; then
      fail "capability token leaked in $f"
    fi
  done
done

echo "test: PASS 194 global keys everywhere (quit/dirty/busy/About/special/utility/prompt/context-menu/core, pending/profile/local precedence, PPM/no-leak)"
