#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 232. Native Apt browser over the additive Go service `apt` op: prompt +
# history, Apt Search Result package list/highlight, info/info-other-pane,
# contents, install/remove, contents file open/open-other-pane, Bred keys,
# command registry entries, empty prompt error, capability denial, PPM,
# and no token/secret leaks.
APT_DIR="$TMP/apt232"
APT_WORK="$APT_DIR/work"
APT_FAKEBIN="$APT_DIR/bin"
APT_LOG="$APT_DIR/calls.log"
APT_ENVLOG="$APT_DIR/env.log"
APT_HIST="$APT_DIR/hist.json"
mkdir -p "$APT_WORK" "$APT_FAKEBIN" "$APT_DIR"
printf 'contents-one\nneedle\n' >"$APT_WORK/contents.txt"
printf 'other-file\nneedle\n' >"$APT_WORK/other.txt"
cat >"$APT_FAKEBIN/apt-cache" <<SH
#!/bin/sh
{
  printf 'CALL apt-cache\n'
  for a in "\$@"; do printf 'ARGV:%s\n' "\$a"; done
} >> "$APT_LOG"
/usr/bin/env >> "$APT_ENVLOG"
case "\$1" in
  search)
    i=1
    while [ "\$i" -le 40 ]; do
      printf 'pkg%02d - demo package %02d with marker APT_TERM_LINE\n' "\$i" "\$i"
      i=\$((i + 1))
    done
    ;;
  show)
    printf 'Package: %s\nVersion: 1.0-demo\nDescription: apt info marker APT_INFO_MARKER\n' "\$2"
    ;;
esac
SH
cat >"$APT_FAKEBIN/dpkg" <<SH
#!/bin/sh
{
  printf 'CALL dpkg\n'
  for a in "\$@"; do printf 'ARGV:%s\n' "\$a"; done
} >> "$APT_LOG"
/usr/bin/env >> "$APT_ENVLOG"
printf '%s\n%s\n' "$APT_WORK/contents.txt" "$APT_WORK/other.txt"
SH
cat >"$APT_FAKEBIN/sudo" <<SH
#!/bin/sh
{
  printf 'CALL sudo\n'
  for a in "\$@"; do printf 'ARGV:%s\n' "\$a"; done
} >> "$APT_LOG"
/usr/bin/env >> "$APT_ENVLOG"
printf 'sudo-ran %s\n' "\$*"
SH
chmod +x "$APT_FAKEBIN/apt-cache" "$APT_FAKEBIN/dpkg" "$APT_FAKEBIN/sudo"

run_apt_scenario() {
  name=$1
  script=$2
  hosttoken=$3
  shift 3
  d="$APT_DIR/$name"
  rt="$d/runtime"
  sock="$rt/context.sock"
  tok="$rt/token"
  htok="$rt/host-token"
  mkdir -p "$rt" "$d/steps"
  chmod 700 "$rt"
  PATH="$APT_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
    --runtime-dir "$rt" --work "$APT_WORK" \
    --context-id "ctx-host-apt-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$d/svc.out" 2>"$d/svc.err" &
  svc_pid=$!
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$svc_pid" 2>/dev/null; then
      echo "test: apt service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sock" ] || {
    echo "test: apt service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
  set -- --socket "$sock" --token-file "$tok" --role edit \
    --work "$APT_WORK" --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width 800 --height 400 "$@"
  if [ "$hosttoken" = 1 ]; then
    set -- "$@" --host-token-file "$htok"
  fi
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    PATH="$APT_FAKEBIN:$PATH" timeout 55 "$BIN" "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  kill -TERM "$svc_pid" 2>/dev/null || true
  wait "$svc_pid" 2>/dev/null || true
  if [ "$rc" -ne 0 ]; then
    echo "test: apt host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    cat "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: apt host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

fail() { echo "test: 232 apt $1" >&2; exit 1; }
log_has() { grep -q -- "$2" "$1" || fail "$3 (missing: $2)"; }

cat >"$APT_DIR/main.txt" <<'SCRIPTEOF'
command list
command run apt search
key Escape
command run apt search
key Enter
key Escape
command run apt search
text bash
key Enter
shell-wait 5000
command list
key Space
key Backspace
key n
key p
key e
shell-wait 5000
command run bury
key c
shell-wait 5000
command list
key Enter
SCRIPTEOF
run_apt_scenario main "$APT_DIR/main.txt" 1 \
  --history-file "$APT_HIST" --theme dark --ppm "$APT_DIR/main/final.ppm"
M_OUT="$APT_DIR/main/host.out"
log_has "$M_OUT" '^info host_apt action=search ok=1 response_ok=1 code= view=.* surface=apt-search ' "apt search result view missing"
log_has "$M_OUT" '^info host_apt action=info ok=1 response_ok=1 code= view=.* surface=apt-info ' "apt info view missing"
log_has "$M_OUT" '^info host_apt action=contents ok=1 response_ok=1 code= view=.* surface=apt-contents ' "apt contents view missing"
log_has "$M_OUT" '^info host_apt action=open ok=1 response_ok=1 code= view=.* surface=document other=0 ' "apt contents open current missing"
log_has "$M_OUT" '^info host_apt action=next-line ok=1 surface=apt-search ' "apt n next line missing"
log_has "$M_OUT" '^info host_apt action=previous-line ok=1 surface=apt-search source=key' "apt p previous line missing"
log_has "$M_OUT" '^info host_prompt_error kind=apt-search target= reason=empty_search_term$' "empty search term error missing"
log_has "$M_OUT" '^info window_request .*op=apt base_seq=[0-9]* fields=<redacted>$' "apt window request fields not redacted"
log_has "$M_OUT" 'name="apt search" key="" contexts=service description="Search Apt packages" modes=global' "apt search global command entry missing"
log_has "$M_OUT" 'name="info" key="e" contexts=service .*modes=apt-search' "info command entry on apt-search missing"
log_has "$M_OUT" 'name="contents" key="c" contexts=service .*modes=apt-search' "contents command entry on apt-search missing"
log_has "$M_OUT" 'name="install" key="i" contexts=service .*modes=apt-search' "install command entry on apt-search missing"
log_has "$M_OUT" 'name="remove" key="r" contexts=service .*modes=apt-search' "remove command entry on apt-search missing"
log_has "$M_OUT" 'name="info in other pane" key="o" contexts=service .*modes=apt-search' "info other pane command entry missing"
log_has "$M_OUT" 'name="open" key="Enter" contexts=service .*modes=apt-contents' "open command entry on apt-contents missing"
log_has "$M_OUT" 'name="open in other pane" key="o" contexts=service .*modes=apt-contents' "open other pane command entry missing"
[ -s "$APT_DIR/main/final.ppm" ] || fail "apt PPM missing"
check_ppm_ink "$APT_DIR/main/final.ppm" 800 400 100
grep -q '"apt search"' "$APT_HIST" || fail "apt search history not persisted"
grep -q '"bash"' "$APT_HIST" || fail "apt search history value missing"
# Exact fixed argv calls reached the service helpers.
grep -q '^CALL apt-cache$' "$APT_LOG" || fail "apt-cache not invoked"
grep -q '^ARGV:search$' "$APT_LOG" || fail "apt-cache search argv missing"
grep -q '^ARGV:bash$' "$APT_LOG" || fail "apt-cache term argv missing"
grep -q '^ARGV:--listfiles$' "$APT_LOG" || fail "dpkg --listfiles argv missing"
# No token/secret in host logs or frame evidence.
for rtok in "$APT_DIR/main/runtime/token" "$APT_DIR/main/runtime/host-token"; do
  [ -f "$rtok" ] || continue
  secret=$(cat "$rtok")
  if grep -Fq "$secret" "$APT_DIR/main/host.out" "$APT_DIR/main/host.err" "$APT_DIR/main/final.ppm" \
      "$APT_DIR/main/svc.out" "$APT_DIR/main/svc.err"; then
    fail "token leaked into host/service evidence"
  fi
done
if grep -q 'TOKEN\|SECRET\|PASSWORD' "$APT_ENVLOG"; then
  fail "secret-like env passed to apt child"
fi

cat >"$APT_DIR/actions.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
key i
shell-wait 5000
command run bury
key r
shell-wait 5000
SCRIPTEOF
run_apt_scenario actions "$APT_DIR/actions.txt" 1 --history-file "$APT_HIST"
A_OUT="$APT_DIR/actions/host.out"
log_has "$A_OUT" '^info host_apt action=install ok=1 response_ok=1 code= view=.* surface=apt-install ' "apt install view missing"
log_has "$A_OUT" '^info host_apt action=remove ok=1 response_ok=1 code= view=.* surface=apt-remove ' "apt remove view missing"
grep -q '^CALL sudo$' "$APT_LOG" || fail "sudo not invoked"
grep -q '^ARGV:-n$' "$APT_LOG" || fail "sudo -n flag missing"
grep -q '^ARGV:install$' "$APT_LOG" || fail "apt-get install argv missing"
grep -q '^ARGV:remove$' "$APT_LOG" || fail "apt-get remove argv missing"
grep -q '^ARGV:--yes$' "$APT_LOG" || fail "apt-get --yes argv missing"
grep -q '^ARGV:dash$' "$APT_LOG" || grep -q '^ARGV:pkg01$' "$APT_LOG" || fail "package argv missing"

cat >"$APT_DIR/infoother.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
key o
shell-wait 5000
SCRIPTEOF
run_apt_scenario infoother "$APT_DIR/infoother.txt" 1
IO_OUT="$APT_DIR/infoother/host.out"
log_has "$IO_OUT" '^info host_apt action=info ok=1 response_ok=1 code= view=.* surface=apt-info other=1 ' "apt info other pane missing"
log_has "$IO_OUT" 'service_layout .*panes=2' "info other pane split missing"

cat >"$APT_DIR/contentsother.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
key c
shell-wait 5000
key n
key o
SCRIPTEOF
run_apt_scenario contentsother "$APT_DIR/contentsother.txt" 1
CO_OUT="$APT_DIR/contentsother/host.out"
log_has "$CO_OUT" '^info host_apt action=open ok=1 response_ok=1 code= view=.* surface=document other=1 ' "apt contents open other pane missing"
log_has "$CO_OUT" '^info window_request .*op=open-file .*"open_in":"split"' "open in other pane split request missing"
log_has "$CO_OUT" 'service_layout .*panes=2' "contents open other pane split missing"

# Direct pointer activation: click package prefix opens info, click outside
# package prefix only selects; click an Apt Contents row opens the file.
cat >"$APT_DIR/click.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
cursor-probe 48 48
click active 0 0
shell-wait 5000
SCRIPTEOF
run_apt_scenario click "$APT_DIR/click.txt" 1
CL_OUT="$APT_DIR/click/host.out"
log_has "$CL_OUT" '^info host_cursor kind=pointer .* source=probe ' "apt search package prefix pointer cursor missing"
log_has "$CL_OUT" '^info host_apt_click surface=apt-search action=info line=0 col=0 source=pointer' "apt search package click missing"
log_has "$CL_OUT" '^info host_apt action=info ok=1 response_ok=1 code= view=.* surface=apt-info .*source=pointer' "apt search package click did not open info"

cat >"$APT_DIR/clickmiss.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
cursor-probe 150 48
click active 0 10
shell-wait 5000
SCRIPTEOF
run_apt_scenario clickmiss "$APT_DIR/clickmiss.txt" 1
CM_OUT="$APT_DIR/clickmiss/host.out"
if grep -q '^info host_cursor kind=pointer .* source=probe ' "$CM_OUT"; then
  fail "apt search non-clickable description showed pointer cursor"
fi
if grep -q '^info host_apt_click ' "$CM_OUT" ||
   grep -q '^info host_apt action=info ' "$CM_OUT"; then
  fail "apt search click outside package prefix activated info"
fi

cat >"$APT_DIR/clickcontents.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
shell-wait 5000
key c
shell-wait 5000
cursor-probe 48 48
click active 0 0
SCRIPTEOF
run_apt_scenario clickcontents "$APT_DIR/clickcontents.txt" 1
CC_OUT="$APT_DIR/clickcontents/host.out"
log_has "$CC_OUT" '^info host_cursor kind=pointer .* source=probe ' "apt contents row pointer cursor missing"
log_has "$CC_OUT" '^info host_apt_click surface=apt-contents action=open line=0 col=0 source=pointer' "apt contents row click missing"
log_has "$CC_OUT" '^info host_apt action=open ok=1 response_ok=1 code= view=.* surface=document other=0 .*source=pointer' "apt contents row click did not open file"

# Other-pane commands reuse an adjacent pane instead of adding a third pane.
cat >"$APT_DIR/adjacent-info.txt" <<'SCRIPTEOF'
command run split
command run apt search
text bash
key Enter
shell-wait 5000
key o
shell-wait 5000
SCRIPTEOF
run_apt_scenario adjacent-info "$APT_DIR/adjacent-info.txt" 1
AI_OUT="$APT_DIR/adjacent-info/host.out"
log_has "$AI_OUT" '^info host_other_pane branch=next panes=2 ok=1 source=key' "apt info other pane did not focus adjacent pane"
log_has "$AI_OUT" '^info host_apt action=info ok=1 response_ok=1 code= view=.* surface=apt-info other=1 .*source=key' "apt info adjacent pane missing"
if grep -q 'service_layout .*panes=3' "$AI_OUT"; then
  fail "apt info other pane split despite adjacent pane"
fi

cat >"$APT_DIR/adjacent-open.txt" <<'SCRIPTEOF'
command run split
command run apt search
text bash
key Enter
shell-wait 5000
key c
shell-wait 5000
key n
key o
SCRIPTEOF
run_apt_scenario adjacent-open "$APT_DIR/adjacent-open.txt" 1
AO_OUT="$APT_DIR/adjacent-open/host.out"
log_has "$AO_OUT" '^info host_other_pane branch=next panes=2 ok=1 source=key' "apt contents other pane did not focus adjacent pane"
log_has "$AO_OUT" '^info host_apt action=open ok=1 response_ok=1 code= view=.* surface=document other=1 .*source=key' "apt contents adjacent pane open missing"
if grep -q 'service_layout .*panes=3' "$AO_OUT"; then
  fail "apt contents other pane split despite adjacent pane"
fi

# Visible history placeholder submits on bare Enter instead of empty error.
cat >"$APT_DIR/placeholder.txt" <<'SCRIPTEOF'
command run apt search
key Enter
shell-wait 5000
SCRIPTEOF
run_apt_scenario placeholder "$APT_DIR/placeholder.txt" 1 --history-file "$APT_HIST"
PH_OUT="$APT_DIR/placeholder/host.out"
log_has "$PH_OUT" '^info host_prompt_placeholder active=1 kind=apt-search present=1 ' "apt placeholder missing"
if grep -q 'empty_search_term' "$PH_OUT"; then
  fail "bare Enter with visible apt placeholder reported empty search term"
fi
log_has "$PH_OUT" '^info host_apt action=search ok=1 response_ok=1 code= view=.* surface=apt-search ' "bare Enter apt placeholder did not search"

# History recall across host restart.
cat >"$APT_DIR/recall.txt" <<'SCRIPTEOF'
command run apt search
key A-p
key Enter
shell-wait 5000
SCRIPTEOF
run_apt_scenario recall "$APT_DIR/recall.txt" 1 --history-file "$APT_HIST"
log_has "$APT_DIR/recall/host.out" '^info host_prompt .*kind=apt-search .*event=history' "persisted apt history recall missing"
log_has "$APT_DIR/recall/host.out" '^info host_apt action=search ok=1 response_ok=1 code= view=.* surface=apt-search ' "recalled apt search failed"

# Without the host capability token the host requests no apt capability and
# the apt search command fails closed with a visible capability denial.
cat >"$APT_DIR/denied.txt" <<'SCRIPTEOF'
command run apt search
text bash
key Enter
SCRIPTEOF
run_apt_scenario denied "$APT_DIR/denied.txt" 0
log_has "$APT_DIR/denied/host.out" '^info host_apt action=search ok=0 response_ok=0 code=capability_denied .*reason=host_window_required' "apt capability denial missing"
log_has "$APT_DIR/denied/host.out" 'host_yell .*code=capability_denied' "apt denial yell missing"
grep -q '^info window_request .*op=apt ' "$APT_DIR/denied/host.out" && fail "denied apt request reached service"

# Light theme + windowed view PPM evidence.
run_apt_scenario light "$APT_DIR/recall.txt" 1 --history-file "$APT_HIST" --theme light --windowed-view --ppm "$APT_DIR/light/final.ppm"
log_has "$APT_DIR/light/host.out" '^info service_window mode=windowed schema=2' "windowed apt negotiation missing"
log_has "$APT_DIR/light/host.out" '^info host_apt action=search ok=1 ' "light apt search missing"
[ -s "$APT_DIR/light/final.ppm" ] || fail "light apt PPM missing"
check_ppm_ink "$APT_DIR/light/final.ppm" 800 400 100
if grep -Eq 'script_step .*response_ok=0' "$APT_DIR/main/host.out"; then
  echo "test: 232 apt script step failed" >&2
  grep 'script_step .*response_ok=0' "$APT_DIR/main/host.out" >&2 || true
  exit 1
fi
echo "test: PASS 232 apt browser prompt/history/results/actions/keys/click/adjacent-pane/open/registry/capability/PPM"
