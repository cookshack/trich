#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Native host man page buffer (read-only async man + man-cancel) under headless
# Weston with a deterministic fake man on PATH. Covers A-x command man and
# C-h u prompt, safe page+section input, rendered indented page/title/section/
# line header, scrolling keys/hooks, section and link navigation, man link
# open, missing/ambiguous/failed errors, timeout/cancel/close, service-op
# auto-close, stale response isolation, pane-local special buffer drawing/
# bury/restore and global key routing, PPM/ink and page/title/path/topic/link/
# token non-leak with no seq/view mutation.
MAN_DIR="$TMP/man"
MAN_RUNTIME="$MAN_DIR/runtime"
MAN_WORK="$MAN_DIR/work"
MAN_FAKEBIN="$MAN_DIR/bin"
MAN_SOCK="$MAN_RUNTIME/context.sock"
MAN_TOKEN="$MAN_RUNTIME/token"
MAN_STEPS="$MAN_DIR/steps"
mkdir -p "$MAN_RUNTIME" "$MAN_WORK" "$MAN_FAKEBIN" "$MAN_STEPS"
chmod 700 "$MAN_RUNTIME"
printf 'before\nhit line\n' >"$MAN_WORK/hit.txt"
cat >"$MAN_FAKEBIN/man" <<'SH'
#!/bin/sh
isw=0
hass=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  [ "$a" = "-s" ] && hass=1
  last="$a"
done
case "$last" in
  body)
    if [ "$isw" = 1 ]; then printf '/fake/man1/body.1.gz\n'; exit 0; fi
    printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - marker BODY_MARKER_XYZ\n\nSEE ALSO\n       printf(3)\n'
    exit 0
    ;;
  printf)
    if [ "$isw" = 1 ]; then printf '/fake/man3/printf.3.gz\n'; exit 0; fi
    printf 'PRINTF(3)                          Library Functions                      PRINTF(3)\n\nNAME\n       printf - format PRINTF_TARGET_MARKER\n\nSEE ALSO\n       body(1)\n'
    exit 0
    ;;
  longpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/longpage.1.gz\n'; exit 0; fi
    printf 'LONG(1)                            User Commands                           LONG(1)\n\nNAME\n       longpage - indented demo\n\nSYNOPSIS\n       longpage [OPTIONS]\n\nOPTIONS\n'
    i=0
    while [ "$i" -lt 50 ]; do
      printf '       option %02d - indented line marker %02d\n' "$i" "$i"
      i=$((i+1))
    done
    printf '\nSEE ALSO\n       printf(3), ls(1)\n'
    exit 0
    ;;
  ambig)
    if [ "$isw" = 1 ]; then
      if [ "$hass" = 1 ]; then
        printf '/fake/man5/ambig.5.gz\n'
      else
        printf '/fake/man3/ambig.3.gz\n/fake/man5/ambig.5.gz\n'
      fi
      exit 0
    fi
    printf 'AMBIG(5)                           User Commands                          AMBIG(5)\n\nNAME\n       ambig - test page\n\nSEE ALSO\n       printf(3)\n'
    exit 0
    ;;
  slow)
    if [ "$isw" = 1 ]; then printf '/fake/man1/slow.1.gz\n'; exit 0; fi
    sleep 5
    printf 'SLOW(1)\n       slow page\n'
    exit 0
    ;;
  failpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/failpage.1.gz\n'; exit 0; fi
    printf 'SECRET_TOKEN_VALUE /fake/secret\n' >&2
    exit 1
    ;;
  secretmanpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/secretmanpage.1.gz\n'; exit 0; fi
    printf 'SECRETMAN(1)                       User Commands                      SECRETMAN(1)\n\nNAME\n       secretmanpage - SECRET_MAN_BODY_TOKEN\n\nSEE ALSO\n       printf(3)\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
SH
chmod +x "$MAN_FAKEBIN/man"
PATH="$MAN_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$MAN_RUNTIME" --work "$MAN_WORK" \
  --context-id ctx-host-man --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$MAN_DIR/svc.out" 2>"$MAN_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MAN_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: man viewer service exited early" >&2
    cat "$MAN_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MAN_SOCK" ] || {
  echo "test: man viewer socket did not appear" >&2
  cat "$MAN_DIR/svc.err" >&2 || true
  exit 1
}
MAN_TOKEN_VALUE=$(cat "$MAN_TOKEN")
cat >"$MAN_DIR/script.txt" <<'EOF'
command list
command open man
command select man
command submit
key Escape
key C-h
key u
man query body 1
man submit
man wait 5000
man status
man scroll down 2
key Escape
man open longpage
man wait 5000
man status
man scroll down 3
man scroll page-down 1
man scroll up 2
man scroll top
key Down
key j
key Up
key k
key Page_Down
key Space
key Backspace
key Page_Up
man section-next
man section-next
man section-prev
key n
key p
man section 2
man link-next
man link-prev
key Tab
key Shift-Tab
man status
man open body 1
man wait 5000
man open-link
man wait 5000
man status
man open missingpage
man wait 5000
man status
man query ambig
man submit
man wait 5000
man status
key Escape
man open ambig 5
man wait 5000
man status
man open failpage
man wait 5000
man status
key Escape
man open secretmanpage
man wait 5000
man status
key Escape
man timeout 120
man run slow
man wait 5000
man status
man timeout 5000
man open
man query -ls
man submit
key Escape
man open
man query secretmanpage
man submit
man wait 5000
man status
key Escape
man open
man query body 1
key Enter
man wait 5000
man status
key C-g
man status
key C-h u
man query body 1
man submit
man wait 5000
key q
man status
man open body 1
man wait 5000
key g
man wait 5000
man status
key Escape
man status
man run slow
open-file hit.txt 1 1
man status
man cancel
man wait 5000
man status
man run slow
man run body 1
man wait 5000
man status
key Escape
man run slow
key Escape
man wait 5000
man status
man run slow
man close
man wait 5000
man status
man open ambig
man wait 5000
key Enter
man wait 5000
man status
man open ambig
man wait 5000
text 9
key Enter
key Backspace
key Down
key Enter
man wait 5000
man status
man open ambig
man wait 5000
text 5
key Enter
man wait 5000
man status
key Escape
man open ambig
man wait 5000
key Escape
man status
key Escape
man open ambig
man wait 5000
key n
key p
key n
key Enter
man wait 5000
man status
key Escape
man open ambig
man wait 5000
key C-x 2
man wait 5000
man status
key n
key Enter
man wait 5000
man status
key C-x 1
key Escape
man open ambig
man wait 5000
key C-o
man wait 5000
key n
key Enter
man wait 5000
man status
key C-x 1
key Escape
man open ambig
man wait 5000
click-control split
man wait 5000
key n
key Enter
man wait 5000
man status
key C-x 1
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  PATH="$MAN_FAKEBIN:$PATH" timeout 60 "$BIN" \
  --socket "$MAN_SOCK" --token-file "$MAN_TOKEN" --role edit \
  --work "$MAN_WORK" --exit-after-ready --script "$MAN_DIR/script.txt" \
  --ppm-step-dir "$MAN_STEPS" --ppm "$MAN_DIR/man.ppm" \
  --width 800 --height 400 >"$MAN_DIR/run.out" 2>"$MAN_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: man viewer host exited $rc" >&2
  cat "$MAN_DIR/run.out" "$MAN_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$MAN_DIR/run.err" || {
  echo "test: man viewer host missing ready stage" >&2
  cat "$MAN_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$MAN_DIR/run.out"; then
  echo "test: man viewer host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$MAN_DIR/run.out" >&2 || true
  exit 1
fi
node - "$MAN_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { lines: [], prompts: [], errors: [], statuses: [], commands: [], overlays: [], reqs: [], lists: [], misc: [], man: [], svc: [], core: [] }
}
function fail(msg) { console.error('test: man viewer ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info core pending=')) pending.core.push(line)
  else if (line.startsWith('info man_')) pending.man.push(line)
  else if (line.startsWith('info service_man_response ')) pending.svc.push(line)
  else if (line.startsWith('info service_response ')) pending.svc.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function seqOf(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
function numLine(stepObj, re, desc) {
  for (const l of stepObj.man) {
    const m = l.match(re)
    if (m) return Number(m[1])
  }
  fail(desc + ' missing ' + re)
}
function manRequestId(n) {
  const l = step(n).man.find(x => x.startsWith('info man_request '))
  if (!l) fail('missing man_request in step ' + n)
  const m = l.match(/ id=(m\d+)/)
  if (!m) fail('missing man id in step ' + n)
  return m[1]
}
function oneLine(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re)
}
const listLines = step(1).lists
one(listLines, / host_command_list index=\d+ name="man" key="C-h u" contexts=service description="[^"]+" modes=global/, 'command list man')
one(step(2).overlays, /execute_overlay active=1 .*command="man".*event=open/, 'A-x man overlay')
one(step(4).commands, /host_command kind=execute command="man" source=prompt context=service ok=1/, 'execute man command')
one(step(4).prompts, /host_prompt active=1 kind=man-query .*text="" event=open/, 'man prompt opens')
one(step(4).man, /^info man_open action=prompt timeout_ms=5000 source=command$/, 'man open command log')
one(step(5).prompts, /host_prompt active=1 kind=man-query .*event=cancel/, 'Escape cancels man prompt')
one(step(5).man, /^info man_cancel kind=man-query in_flight=0 ok=1 source=key$/, 'man prompt cancel log')
one(step(6).core, /^info core pending=C-h$/, 'C-h pending')
one(step(7).prompts, /host_prompt active=1 kind=man-query .*event=open/, 'C-h u prompt')
one(step(7).prompts, /host_prompt_placeholder active=1 kind=man-query present=1 len=14/, 'man prompt fallback placeholder')
one(step(7).man, /^info man_open action=prompt timeout_ms=5000 source=key$/, 'C-h u open log')
one(step(8).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>" event=edit/, 'man query prompt redacted')
one([step(8).line], /command=man query <redacted> /, 'man query script step redacted')
if (/body|secretmanpage|-ls/.test(step(8).line)) fail('man query script step leaked topic')
one(step(9).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>" event=submit/, 'man prompt submit redacted')
one(step(9).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'man body request')
const bodyId = manRequestId(9)
oneLine(new RegExp('^info service_man_response id=' + bodyId + ' ok=1 status=ok lines=7 line_count=7 output_bytes=\\d+ sections=2 links=1 ambiguous_sections=0 truncated=0 .*timed_out=0 cancelled=0 timeout_ms=5000 code=$'), 'man body service response')
oneLine(new RegExp('^info man_result id=' + bodyId + ' ok=1 status=ok lines=7 line_count=7 output_bytes=\\d+ sections=2 links=1 ambiguous_sections=0 .*timed_out=0 cancelled=0 timeout_ms=5000 code= line_index=0 section_index=0 link_index=0 source=poll$'), 'man body result')
one(step(10).man, /^info man_wait ok=1 pending=0 timeout_ms=5000 source=script$/, 'man wait')
one(step(11).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=7 line_count=7 line_index=0 sections=2 section_index=0 links=1 link_index=0 /, 'man body status')
one(step(12).man, /^info man_scroll action=line-down delta=2 line_index=0 max_line=0 line_count=7 rows=\d+ source=script$/, 'man short scroll clamp')
one(step(13).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'man close key')
// Man is a persistent service builtin view; reads use builtin/view-scroll/
// man lifecycle ops without applying text mutations.
one(step(13).reqs, /^info window_request .*op=close-buffer /, 'man close-buffer lifecycle')
// Long page rendering/scroll/section/link navigation.
one(step(14).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=5000 source=script$/, 'longpage request')
const longId = manRequestId(14)
oneLine(new RegExp('^info man_result id=' + longId + ' ok=1 status=ok lines=62 line_count=62 output_bytes=\\d+ sections=4 links=2 ambiguous_sections=0 '), 'longpage result')
one(step(16).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=62 line_count=62 line_index=0 sections=4 section_index=0 links=2 link_index=0 /, 'longpage status')
one(step(17).man, /^info man_scroll action=line-down delta=3 line_index=3 max_line=\d+ line_count=62 rows=\d+ source=script$/, 'scroll down 3')
const rows = numLine(step(25), /rows=(\d+)/, 'page rows')
one(step(18).man, new RegExp('^info man_scroll action=page-down delta=' + rows + ' line_index=' + (3 + rows) + ' '), 'scroll page-down')
one(step(19).man, new RegExp('^info man_scroll action=line-up delta=-2 line_index=' + (1 + rows) + ' '), 'scroll up 2')
one(step(20).man, /^info man_scroll action=top delta=0 line_index=0 /, 'scroll top')
one(step(21).man, /^info man_scroll action=line-down delta=1 line_index=1 .*source=key$/, 'key Down')
one(step(22).man, /^info man_scroll action=line-down delta=1 line_index=2 .*source=key$/, 'key j')
one(step(23).man, /^info man_scroll action=line-up delta=-1 line_index=1 .*source=key$/, 'key Up')
one(step(24).man, /^info man_scroll action=line-up delta=-1 line_index=0 .*source=key$/, 'key k')
one(step(25).man, new RegExp('^info man_scroll action=page-down delta=' + rows + ' line_index=' + rows + ' '), 'key Page_Down')
one(step(26).man, new RegExp('^info man_scroll action=page-down delta=' + rows + ' line_index=' + (2 * rows) + ' '), 'key Space')
one(step(27).man, new RegExp('^info man_scroll action=page-up delta=-' + rows + ' line_index=' + rows + ' '), 'key Backspace')
one(step(28).man, /^info man_scroll action=page-up .*line_index=0 /, 'key Page_Up')
one(step(29).man, /^info man_section action=next index=1 count=4 line=5 source=script$/, 'section-next 1')
one(step(30).man, /^info man_section action=next index=2 count=4 line=8 source=script$/, 'section-next 2')
one(step(31).man, /^info man_section action=prev index=1 count=4 line=5 source=script$/, 'section-prev')
one(step(32).man, /^info man_section action=next index=2 count=4 line=8 source=key$/, 'key n')
one(step(33).man, /^info man_section action=prev index=1 count=4 line=5 source=key$/, 'key p')
one(step(34).man, /^info man_section action=select index=2 count=4 line=8 source=script$/, 'man section 2')
one(step(35).man, /^info man_link action=next index=1 count=2 line=\d+ source=script$/, 'link-next')
one(step(36).man, /^info man_link action=prev index=0 count=2 line=\d+ source=script$/, 'link-prev')
one(step(37).man, /^info man_link action=next index=1 count=2 .*source=key$/, 'key Tab link')
one(step(38).man, /^info man_link action=prev index=0 count=2 .*source=key$/, 'key Shift-Tab link')
one(step(39).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=62 .*sections=4 section_index=2 links=2 link_index=0 /, 'nav status')
// man:name(section) link open via new request.
one(step(40).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'body open with section')
const body2Id = manRequestId(40)
oneLine(new RegExp('^info man_result id=' + body2Id + ' ok=1 status=ok lines=7 line_count=7 .*sections=2 links=1 '), 'body result')
one(step(42).man, /^info man_open_link ok=1 link_index=0 link_count=1 has_section=1 line=6 source=script$/, 'open link log')
one(step(42).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'open link request')
const printfId = manRequestId(42)
oneLine(new RegExp('^info man_result id=' + printfId + ' ok=1 status=ok lines=7 line_count=7 .*sections=2 links=1 '), 'printf target result')
one(step(44).man, /^info man_status active=1 .*have_result=1 ok=1 status=ok lines=7 .*links=1 link_index=0 /, 'printf target status')
// Missing / ambiguous / failed errors.
one(step(45).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 /, 'missing request')
const missingId = manRequestId(45)
oneLine(new RegExp('^info man_result id=' + missingId + ' ok=0 status=error lines=0 line_count=0 .*code=not_found '), 'missing result')
oneLine(new RegExp('^info service_man_response id=' + missingId + ' ok=0 status=error lines=0 line_count=0 .*code=not_found$'), 'missing service response')
one(step(47).man, /^info man_status active=1 .*have_result=1 ok=0 status=error .*code=not_found /, 'missing status')
one(step(48).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>"/, 'ambig initial prompt redacted')
one(step(49).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 /, 'ambig request')
const ambigId = manRequestId(49)
oneLine(new RegExp('^info service_man_response id=' + ambigId + ' ok=0 status=error lines=0 line_count=0 .*ambiguous_sections=2 .*code=man_ambiguous$'), 'ambiguous service response')
oneLine(new RegExp('^info man_result id=' + ambigId + ' ok=0 status=error lines=0 line_count=0 .*ambiguous_sections=2 .*code=man_ambiguous '), 'ambiguous result')
oneLine(/^info man_section_pick action=open count=2 source=poll$/, 'ambiguous picker open')
oneLine(/host_prompt active=1 kind=man-section .*event=open/, 'ambiguous section prompt opens')
one(step(51).man, /^info man_status active=1 .*ok=0 status=error .*code=man_ambiguous /, 'ambiguous status')
one(step(52).prompts, /host_prompt active=1 kind=man-section .*event=cancel/, 'Escape cancels ambiguous section prompt')
one(step(53).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 /, 'ambig section 5 request')
const ambig5Id = manRequestId(53)
oneLine(new RegExp('^info man_result id=' + ambig5Id + ' ok=1 status=ok lines=7 line_count=7 .*sections=2 links=1 '), 'ambig section 5 result')
one(step(55).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'ambig section 5 status')
one(step(56).man, /^info man_request id=m\d+ op=man ok=1 /, 'failpage request')
const failId = manRequestId(56)
oneLine(new RegExp('^info man_result id=' + failId + ' ok=0 status=error lines=0 line_count=0 .*code=man_failed '), 'failed result')
one(step(58).man, /^info man_status active=1 .*ok=0 status=error .*code=man_failed /, 'failed status')
// Secret page/topic/prompt and timeout.
one(step(60).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 /, 'secret page request')
const secretId = manRequestId(60)
oneLine(new RegExp('^info man_result id=' + secretId + ' ok=1 status=ok lines=7 line_count=7 .*sections=2 links=1 '), 'secret page result')
one(step(62).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'secret page status')
one(step(64).man, /^info man_option timeout_ms=120 event=script$/, 'timeout option')
one(step(65).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=120 source=script$/, 'slow timeout request')
const timeoutId = manRequestId(65)
oneLine(new RegExp('^info service_man_response id=' + timeoutId + ' ok=1 status=timed_out lines=0 line_count=0 .*timed_out=1 cancelled=0 '), 'timeout service response')
oneLine(new RegExp('^info man_result id=' + timeoutId + ' ok=1 status=timed_out lines=0 line_count=0 .*timed_out=1 cancelled=0 timeout_ms=120 '), 'timeout result')
one(step(67).man, /^info man_status active=1 .*ok=1 status=timed_out .*timed_out=1 /, 'timeout status')
one(step(68).man, /^info man_option timeout_ms=5000 event=script$/, 'restore timeout option')
// Prompt validation rejects unsafe/empty input without request or echo.
one(step(69).man, /^info man_open action=prompt timeout_ms=5000 source=script$/, 'prompt reopen')
one(step(70).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>" event=edit/, 'unsafe prompt redacted')
one(step(71).errors, /^info host_prompt_error kind=man-query target= reason=invalid_page$/, 'unsafe page rejected')
none(step(71).man, /^info man_request /, 'unsafe page no request')
if (step(70).line.includes(' -ls ') || step(71).line.includes(' -ls ')) fail('unsafe page leaked in script step')
one(step(72).man, /^info man_cancel kind=man-query in_flight=0 ok=1 source=key$/, 'cancel unsafe prompt')
one(step(73).man, /^info man_open action=prompt timeout_ms=5000 source=script$/, 'secret prompt open')
one(step(74).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>" event=edit/, 'secret topic prompt redacted')
one(step(75).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=5000 source=script$/, 'secret prompt submit')
const secretPromptId = manRequestId(75)
oneLine(new RegExp('^info man_result id=' + secretPromptId + ' ok=1 status=ok lines=7 line_count=7 '), 'secret prompt result')
one(step(77).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'secret prompt status')
one(step(78).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'secret close')
// Keyboard prompt submit, C-g/q close, C-h u chord and g refresh.
one(step(79).man, /^info man_open action=prompt /, 'keyboard prompt open')
one(step(80).prompts, /host_prompt active=1 kind=man-query .*text="<redacted>" event=edit/, 'keyboard prompt text redacted')
one(step(81).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'keyboard Enter submit')
one(step(83).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'keyboard submit result')
one(step(84).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'C-g close man view')
one(step(85).man, /^info man_status active=0 .*have_result=0 .*source=script$/, 'closed status')
one(step(86).man, /^info man_open action=prompt timeout_ms=5000 source=key$/, 'C-h u chord opens prompt')
one(step(86).prompts, /host_prompt active=1 kind=man-query .*event=open/, 'C-h u chord prompt')
one(step(90).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'q closes man view')
one(step(91).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'q closed status')
one(step(92).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 /, 'refresh base request')
one(step(94).man, /^info man_refresh action=refresh page_len=4 has_section=1 source=key$/, 'refresh log')
one(step(94).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=refresh$/, 'refresh request')
one(step(96).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=7 /, 'refresh status')
one(step(98).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'refresh closed')
// A successful non-man service op auto-closes the pane-local man view and
// cancels its in-flight request; explicit close/cancel still sends man-cancel.
one(step(99).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=5000 source=script$/, 'slow async request')
one(step(100).reqs, /op=open-file .*"path":"hit\.txt","line":1,"col":1/, 'sync open-file during man')
one([step(100).line], /active_kind=editable active_title="hit\.txt"/, 'sync open-file applied')
one(step(100).man, /^info man_cancel kind=man-view in_flight=1 ok=1 source=service$/, 'service op auto-closes man')
one(step(100).man, /^info man_cancel_request id=m\d+ ok=1 response_ok=1 code= source=service$/, 'service close cancels inflight')
one(step(100).reqs, /op=man-cancel .*"request_id":"m\d+"/, 'service close man-cancel request')
one(step(101).man, /^info man_status active=0 .*in_flight=0 pending=0 have_result=0 ok=0 status=idle .*source=script$/, 'man closed after sync op')
one(step(102).man, /^info man_cancel kind= in_flight=0 ok=1 source=script$/, 'man cancel after closed')
none(step(102).man, /^info man_cancel_request /, 'no man cancel request after closed')
none(step(102).reqs, /op=man-cancel /, 'no man cancel window request after closed')
one(step(103).man, /^info man_wait ok=1 pending=0 /, 'wait after cancel')
one(step(104).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'cancelled clean')
if (seqOf(100) !== seqOf(104))
  fail('man cancellation/completion bumped seq after other op ' + seqOf(100) + ' -> ' + seqOf(104))
// Stale isolation: old slow response ignored, new fast page wins.
const staleId = manRequestId(105)
one(step(105).man, /^info man_request id=m\d+ op=man ok=1 /, 'stale request old')
one(step(106).man, new RegExp('^info man_cancel_request id=' + staleId + ' ok=1 response_ok=1 '), 'stale cancel old')
const newId = manRequestId(106)
if (newId === staleId) fail('new man request reused stale id')
oneLine(new RegExp('^info man_result id=' + newId + ' ok=1 status=ok lines=7 line_count=7 '), 'new result wins')
one(step(108).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=7 .*line_index=0 /, 'stale final status')
one(step(108).man, /^info man_status active=1 .*status=ok lines=7 /, 'stale final ok')
const allLines = lines
if (!allLines.some(l => l.startsWith('info man_stale ')))
  fail('missing stale man response handling')
if (!allLines.some(l => /^info man_result id=m\d+ .* status=ok lines=7 /.test(l)))
  fail('missing successful man result')
const staleResult = new RegExp('man_result id=' + staleId + ' ')
if (allLines.some(l => staleResult.test(l)))
  fail('stale slow result was applied')
// Escape/close while in-flight cancels via man-cancel.
one(step(110).man, /^info man_request id=m\d+ op=man ok=1 /, 'escape cancel starts slow')
one(step(111).man, /^info man_cancel kind=man-view in_flight=1 ok=1 source=key$/, 'Escape cancel inflight')
one(step(111).reqs, /op=man-cancel .*"request_id":"m\d+"/, 'Escape cancel request')
one(step(112).man, /^info man_wait ok=1 pending=0 /, 'wait after Escape cancel')
one(step(113).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'Escape cancel clean')
one(step(115).man, /^info man_cancel kind=man-view in_flight=1 ok=1 source=script$/, 'man close cancel inflight')
one(step(115).reqs, /op=man-cancel .*"request_id":"m\d+"/, 'man close cancel request')
one(step(116).man, /^info man_wait ok=1 pending=0 /, 'wait after close cancel')
one(step(117).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'close cancel clean')
// Ambiguous section picker: default row, invalid input, list move, typed section, cancel.
one(step(118).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=5000 source=script$/, 'picker default request')
oneLine(/^info man_result id=m\d+ ok=0 status=error lines=0 line_count=0 .*ambiguous_sections=2 .*code=man_ambiguous /, 'picker ambiguous result')
oneLine(/^info man_section_pick action=open count=2 source=poll$/, 'picker open log')
oneLine(/host_prompt active=1 kind=man-section .*event=open/, 'picker prompt opens')
one(step(120).man, /^info man_section_pick action=activate index=0 count=2 ok=1 source=key$/, 'picker Enter activates default section')
one(step(120).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'picker default section request')
one(step(122).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'picker default section opens')
one(step(126).errors, /^info host_prompt_error kind=man-section target= reason=invalid_section$/, 'picker invalid section rejected')
none(step(126).man, /^info man_request /, 'picker invalid section no request')
one(step(128).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'picker Down moves selection')
one(step(129).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'picker Enter activates moved section')
one(step(129).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'picker moved section request')
one(step(131).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'picker moved section opens')
one(step(134).prompts, /host_prompt active=1 kind=man-section .*text="<redacted>" event=edit/, 'picker typed section redacted')
one(step(135).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'picker typed section activates')
one(step(135).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'picker typed section request')
one(step(135).prompts, /host_prompt active=1 kind=man-section .*text="<redacted>" event=submit/, 'picker typed submit redacted')
one(step(137).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'picker typed section opens')
one(step(141).prompts, /host_prompt active=1 kind=man-section .*event=cancel/, 'picker cancel closes prompt')
one(step(142).man, /^info man_status active=1 .*have_result=1 ok=0 status=error .*code=man_ambiguous /, 'picker cancel leaves ambiguous view')
one(step(143).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'picker cancel then close view')
// Pane-local panel kind + n/p movement conventions.
oneLine(/^info host_prompt_panel active=1 kind=man-section .* h=(\d+) .*under_kind=3 under_count=2 under_visible=2 under_selected=0 under_top=0 .*title="Man section" /, 'man section prompt panel geometry')
oneLine(/^info host_prompt_panel active=1 kind=man-section .*title="Man section \(invalid section\)" /, 'man section prompt inline invalid error')
{
  const pl = lines.find(l => l.startsWith('info host_prompt_panel active=1 kind=man-section '))
  const m = pl && pl.match(/ h=(\d+) /)
  const ph = m ? Number(m[1]) : 0
  if (!(ph > 0 && ph < 200))
    fail('man section prompt panel not pane-local h=' + ph)
}
one(step(144).man, /^info man_request id=m\d+ op=man ok=1 has_section=0 timeout_ms=5000 source=script$/, 'n/p picker request')
oneLine(/^info man_section_pick action=open count=2 source=poll$/, 'n/p picker open')
one(step(146).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'n moves selection down')
one(step(147).man, /^info man_section_pick action=move index=0 count=2 source=key$/, 'p moves selection up')
one(step(148).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'n moves selection down again')
one(step(149).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'n/p Enter activates section')
one(step(149).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'n/p section request')
one(step(151).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'n/p section opens')
one(step(152).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'n/p final close')
// Section chooser survives pane splits (C-x 2, C-o, topbar split control) and
// stays attached to the duplicated man view; selection still works in the new pane.
one(step(155).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'C-x 2 split with chooser')
none(step(155).prompts, /kind=man-section .*event=cancel/, 'C-x 2 did not cancel chooser')
one(step(157).man, /^info man_status active=1 .*ok=0 status=error .*code=man_ambiguous /, 'chooser view remains after C-x 2 split')
one(step(158).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'n after split moves chooser')
one(step(159).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'Enter after split activates chooser')
one(step(159).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'chooser split request has section')
one(step(161).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'chooser split opens section')
one(step(162).reqs, /op=pane .*"action":"max"/, 'C-x 1 max after chooser split')
one(step(163).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'close man after chooser split max')
one(step(166).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'C-o split with chooser')
none(step(166).prompts, /kind=man-section .*event=cancel/, 'C-o split did not cancel chooser')
one(step(168).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'n after C-o split moves chooser')
one(step(169).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'Enter after C-o split activates chooser')
one(step(169).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'C-o chooser split request has section')
one(step(171).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'C-o chooser split opens section')
one(step(172).reqs, /op=pane .*"action":"max"/, 'C-x 1 max after C-o chooser split')
one(step(173).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'close man after C-o chooser split max')
one(step(176).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'topbar split with chooser')
none(step(176).prompts, /kind=man-section .*event=cancel/, 'topbar split did not cancel chooser')
one(step(178).man, /^info man_section_pick action=move index=1 count=2 source=key$/, 'n after topbar split moves chooser')
one(step(179).man, /^info man_section_pick action=activate index=1 count=2 ok=1 source=key$/, 'Enter after topbar split activates chooser')
one(step(179).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/, 'topbar chooser split request has section')
one(step(181).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'topbar chooser split opens section')
one(step(182).reqs, /op=pane .*"action":"max"/, 'C-x 1 max after topbar chooser split')
one(step(183).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'close man after topbar chooser split max')
if (!allLines.some(l => /^info service_man_response .*status=cancelled .*cancelled=1 /.test(l)))
  fail('missing cancelled service man response')
// Read-only content: man operations before open-file never emit apply events;
// lifecycle requests are limited to builtin/view-scroll/close-buffer/man ops.
for (let n = 1; n <= 98; n++) {
  if (!steps[n]) continue
  for (const r of step(n).reqs || []) {
    if (!/ op=(builtin|view-scroll|close-buffer|man|man-cancel|bury) /.test(r))
      fail('man step ' + n + ' unexpected request ' + r)
  }
}
console.log('  man viewer normal/error/nav/async/stale assertions PASS')
NODE
check_ppm_ink "$MAN_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-17.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-30.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-41.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-43.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-46.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-77.ppm" 800 400 100
check_ppm_ink "$MAN_STEPS/step-83.ppm" 800 400 100
check_ppm_ink "$MAN_DIR/man.ppm" 800 400 100
if cmp -s "$MAN_STEPS/step-15.ppm" "$MAN_STEPS/step-17.ppm"; then
  echo "test: man viewer PPM scroll did not change page" >&2
  exit 1
fi
if cmp -s "$MAN_STEPS/step-29.ppm" "$MAN_STEPS/step-30.ppm"; then
  echo "test: man viewer PPM section jump did not change view" >&2
  exit 1
fi
if cmp -s "$MAN_STEPS/step-41.ppm" "$MAN_STEPS/step-43.ppm"; then
  echo "test: man viewer PPM link open did not change page" >&2
  exit 1
fi
if cmp -s "$MAN_STEPS/step-43.ppm" "$MAN_STEPS/step-46.ppm"; then
  echo "test: man viewer PPM error view did not change page" >&2
  exit 1
fi
if cmp -s "$MAN_STEPS/step-73.ppm" "$MAN_STEPS/step-74.ppm"; then
  echo "test: man viewer PPM prompt text did not render" >&2
  exit 1
fi
if cmp -s "$MAN_STEPS/step-77.ppm" "$MAN_STEPS/step-78.ppm"; then
  echo "test: man viewer PPM close did not change view" >&2
  exit 1
fi
# Pointer selection on the ambiguous section picker overlay.
MAN_PICK_DIR="$MAN_DIR/pick"
MAN_PICK_STEPS="$MAN_PICK_DIR/steps"
mkdir -p "$MAN_PICK_DIR" "$MAN_PICK_STEPS"
node - "$MAN_DIR/run.out" "$MAN_PICK_DIR/script.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) {
  console.error('test: man picker missing viewport geometry')
  process.exit(1)
}
const scale = Number(vp[3])
const lineH = Number(vp[5])
const panelLine = text.split('\n').find(l => l.startsWith('info host_prompt_panel active=1 kind=man-section '))
if (!panelLine) {
  console.error('test: man picker missing prompt panel geometry')
  process.exit(1)
}
const panel = { line: panelLine }
const field = k => {
  const m = panelLine.match(new RegExp(' ' + k + '=(-?\\d+)'))
  return m ? Number(m[1]) : NaN
}
const panelX = field('x')
const panelW = field('w')
const underY = field('under_y')
if (!Number.isFinite(panelX) || !Number.isFinite(panelW) ||
    !Number.isFinite(underY) || field('under_visible') < 2 ||
    field('under_kind') !== 3) {
  console.error('test: man picker panel geometry invalid: ' + panelLine)
  process.exit(1)
}
const x = (panelX + panelW / 2) / scale
const rowY = r => (underY + (r + 0.5) * lineH) / scale
const at = r => x.toFixed(3) + ' ' + rowY(r).toFixed(3)
const script = [
  'man open ambig',
  'man wait 5000',
  'click-at ' + at(1),
  'man wait 5000',
  'man status',
  'key Escape',
]
fs.writeFileSync(process.argv[3], script.join('\n') + '\n')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  PATH="$MAN_FAKEBIN:$PATH" timeout 30 "$BIN" \
  --socket "$MAN_SOCK" --token-file "$MAN_TOKEN" --role edit \
  --work "$MAN_WORK" --exit-after-ready --script "$MAN_PICK_DIR/script.txt" \
  --ppm-step-dir "$MAN_PICK_STEPS" --ppm "$MAN_PICK_DIR/pick.ppm" \
  --width 800 --height 400 >"$MAN_PICK_DIR/run.out" 2>"$MAN_PICK_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: man picker host exited $rc" >&2
  cat "$MAN_PICK_DIR/run.out" "$MAN_PICK_DIR/run.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$MAN_PICK_DIR/run.out"; then
  echo "test: man picker rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$MAN_PICK_DIR/run.out" >&2 || true
  exit 1
fi
node - "$MAN_PICK_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
function fail(msg) { console.error('test: man picker ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, lines: pending.slice() }
      pending = []
    }
  }
  pending.push(line)
}
function list(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n].lines
}
function has(n, re, desc) {
  if (!list(n).some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' missing ' + re + ' in ' + JSON.stringify(list(n).slice(-10)))
}
if (!lines.some(l => /host_prompt active=1 kind=man-section .*event=open/.test(l)))
  fail('picker prompt open missing')
has(3, /^info prompt_pointer kind=man-section action=activate source=pointer row=3 index=1 count=2 reason=row$/, 'pointer activates row2')
has(3, /^info man_section_pick action=activate index=1 count=2 ok=1 source=pointer$/, 'pointer section pick')
has(3, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=pointer$/, 'pointer section request')
has(5, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'pointer section opens')
console.log('  man picker pointer assertions PASS')
NODE
check_ppm_ink "$MAN_PICK_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$MAN_PICK_STEPS/step-04.ppm" 800 400 100
if cmp -s "$MAN_PICK_STEPS/step-02.ppm" "$MAN_PICK_STEPS/step-04.ppm"; then
  echo "test: man picker PPM pointer open did not change view" >&2
  exit 1
fi
# Page/title/path/topic/link/secret text must not appear in logs/output/service.
if grep -E 'BODY_MARKER_XYZ|PRINTF_TARGET_MARKER|SECRET_MAN_BODY_TOKEN|SECRETMAN|secretmanpage|longpage|missingpage|failpage|/fake/man|SECRET_TOKEN_VALUE' \
   "$MAN_DIR/run.out" "$MAN_DIR/run.err" "$MAN_DIR/pick/run.out" "$MAN_DIR/pick/run.err" "$MAN_DIR"/svc.* 2>/dev/null; then
  echo "test: man viewer leaked page/title/path/topic/link text into logs" >&2
  exit 1
fi
if grep -E 'man query (body|secret|ambig|-ls)|man open (body|longpage|missing|ambig|fail|secret)|man run (body|slow|ambig)' \
   "$MAN_DIR/run.out" 2>/dev/null; then
  echo "test: man viewer script step leaked page/topic argument" >&2
  exit 1
fi
if grep -Fq "$MAN_TOKEN_VALUE" "$MAN_DIR"/run.out "$MAN_DIR"/run.err "$MAN_DIR"/svc.* 2>/dev/null; then
  echo "test: man viewer capability token leaked into logs" >&2
  exit 1
fi
# Man query prompt history + placeholder: persisted "man" history, fallback hint,
# word-at-point placeholder, Up/A-p recall, and placeholder submit.
MAN_HIST_DIR="$MAN_DIR/history"
MAN_HIST_FILE="$MAN_HIST_DIR/hist.json"
mkdir -p "$MAN_HIST_DIR"
cat >"$MAN_HIST_DIR/run1.txt" <<'EOF'
command run about
man open
key Escape
man open
man query body 1
man submit
man wait 5000
key Escape
man open
key A-p
key Enter
man wait 5000
man status
key Escape
EOF
printf 'alpha\n' >"$MAN_WORK/hist.txt"
cat >"$MAN_HIST_DIR/run2.txt" <<'EOF'
open-file hist.txt 1 1
man open
key Escape
command run about
man open
key A-p
key Enter
man wait 5000
man status
key Escape
EOF
for run in run1 run2; do
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    PATH="$MAN_FAKEBIN:$PATH" timeout 30 "$BIN" \
    --socket "$MAN_SOCK" --token-file "$MAN_TOKEN" --role edit \
    --work "$MAN_WORK" --exit-after-ready --script "$MAN_HIST_DIR/$run.txt" \
    --history-file "$MAN_HIST_FILE" \
    --width 800 --height 400 >"$MAN_HIST_DIR/$run.out" 2>"$MAN_HIST_DIR/$run.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: man history host $run exited $rc" >&2
    cat "$MAN_HIST_DIR/$run.out" "$MAN_HIST_DIR/$run.err" >&2 || true
    exit 1
  fi
  if grep -q 'script_step .*response_ok=0' "$MAN_HIST_DIR/$run.out"; then
    echo "test: man history $run rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$MAN_HIST_DIR/$run.out" >&2 || true
    exit 1
  fi
done
node - "$MAN_HIST_DIR/run1.out" "$MAN_HIST_DIR/run2.out" "$MAN_HIST_FILE" <<'NODE'
const fs = require('fs')
const [ run1File, run2File, histFile ] = process.argv.slice(2)
function fail(msg) { console.error('test: man history ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const run1 = fs.readFileSync(run1File, 'utf8').split('\n')
const run2 = fs.readFileSync(run2File, 'utf8').split('\n')
const ph1 = run1.filter(l => l.startsWith('info host_prompt_placeholder '))
const ph2 = run2.filter(l => l.startsWith('info host_prompt_placeholder '))
check(ph1.filter(l => /^info host_prompt_placeholder active=1 kind=man-query present=1 len=14$/.test(l)).length >= 2,
  'fallback placeholder missing in run1: ' + JSON.stringify(ph1))
check(ph1.some(l => /^info host_prompt_placeholder active=1 kind=man-query present=1 len=6$/.test(l)),
  'newest-history placeholder missing in run1: ' + JSON.stringify(ph1))
check(ph2.some(l => /^info host_prompt_placeholder active=1 kind=man-query present=1 len=5$/.test(l)),
  'word-at-point placeholder missing in run2: ' + JSON.stringify(ph2))
check(ph2.some(l => /^info host_prompt_placeholder active=1 kind=man-query present=1 len=6$/.test(l)),
  'loaded-history placeholder missing in run2: ' + JSON.stringify(ph2))
check(run1.some(l => /host_prompt active=1 kind=man-query .*text="<redacted>" event=history$/.test(l)),
  'run1 history recall missing')
check(run2.some(l => /host_prompt active=1 kind=man-query .*text="<redacted>" event=history$/.test(l)),
  'run2 history recall missing')
check(run1.some(l => /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/.test(l)),
  'run1 history submit request missing')
check(run2.some(l => /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=key$/.test(l)),
  'run2 history submit request missing')
check(run1.some(l => /^info man_status active=1 .*ok=1 status=ok lines=7 /.test(l)),
  'run1 history result status missing')
check(run2.some(l => /^info man_status active=1 .*ok=1 status=ok lines=7 /.test(l)),
  'run2 history result status missing')
for (const [name, lines] of [['run1', run1], ['run2', run2]]) {
  if (lines.some(l => l.includes('body 1')))
    fail(name + ' leaked man prompt history text')
}
const saved = JSON.parse(fs.readFileSync(histFile, 'utf8'))
check(saved && saved.histories && Array.isArray(saved.histories.man) &&
      saved.histories.man[0] === 'body 1',
  'persisted man history missing: ' + JSON.stringify(saved && saved.histories && saved.histories.man))
console.log('  man prompt history/placeholder assertions PASS')
NODE
if grep -Fq 'body 1' "$MAN_HIST_DIR/run1.out" "$MAN_HIST_DIR/run2.out" 2>/dev/null; then
  echo "test: man history leaked prompt text into logs" >&2
  exit 1
fi
# Pane-local normal man special buffer: draws in the active pane, q and
# C-x C-b bury leaving the previous/next service buffer visible, man/C-h u
# brings the buried buffer back or opens the prompt, and global C-h k,
# C-x C-j, C-o, C-x A-b and C-h b still route instead of being swallowed.
MAN_LOCAL_DIR="$MAN_DIR/local"
MAN_LOCAL_STEPS="$MAN_LOCAL_DIR/steps"
mkdir -p "$MAN_LOCAL_DIR" "$MAN_LOCAL_STEPS" "$MAN_WORK/notes"
printf 'alpha\n' >"$MAN_WORK/a.txt"
printf 'note\n' >"$MAN_WORK/notes/n.txt"
cat >"$MAN_LOCAL_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file notes/n.txt 1 1
man open body 1
man wait 5000
man status
key q
man status
man open
man status
key C-x
key C-b
man status
key C-h
key u
man status
key q
command run man
man status
key q
key C-x
key A-b
buffers status
key Escape
man open body 1
man wait 5000
key C-h
key k
key C-x
key A-b
man status
key q
man open body 1
man wait 5000
key C-x
key C-j
man status
man open body 1
man wait 5000
key C-h
key b
man status
key Escape
man open body 1
man wait 5000
key C-x
key A-b
man status
key Escape
man open body 1
man wait 5000
key C-o
man status
key C-o
man status
key C-o
man status
key q
man status
key C-o
man status
key Escape
man status
key C-h
key u
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$MAN_SOCK" --token-file "$MAN_TOKEN" --role edit \
  --work "$MAN_WORK" --exit-after-ready --script "$MAN_LOCAL_DIR/script.txt" \
  --ppm-step-dir "$MAN_LOCAL_STEPS" --ppm "$MAN_LOCAL_DIR/man-local.ppm" \
  --width 800 --height 400 \
  >"$MAN_LOCAL_DIR/run.out" 2>"$MAN_LOCAL_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: man local special buffer host exited $rc" >&2
  cat "$MAN_LOCAL_DIR/run.out" "$MAN_LOCAL_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$MAN_LOCAL_DIR/run.out"; then
  echo "test: man local special buffer rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$MAN_LOCAL_DIR/run.out" >&2 || true
  exit 1
fi
node - "$MAN_LOCAL_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { man: [], prompts: [], reqs: [], status: [], describe: [], buffers: [] }
}
function fail(msg) { console.error('test: man local special ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info man_')) pending.man.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_status ')) pending.status.push(line)
  else if (line.startsWith('info describe_')) pending.describe.push(line)
  else if (line.startsWith('info buffers_')) pending.buffers.push(line)
  else if (line.startsWith('info host_bury ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(step(3).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'direct man page request')
one(step(5).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'man page visible')
one(step(6).reqs, /^info host_bury action=bury source=key ok=1 result=ok /, 'q buries man and service ring')
one(step(7).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'q hides man view')
one(step(8).man, /^info man_open action=restore timeout_ms=5000 source=script$/, 'man open restores buried buffer')
if (step(8).prompts.length) fail('man open restore unexpectedly opened prompt')
one(step(9).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'restored man page visible')
one([step(10).line], /command=key C-x /, 'global C-x prefix step')
one(step(11).reqs, /^info host_bury action=bury source=key ok=1 result=ok /, 'C-x C-b buries man and service ring')
one(step(12).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'C-x C-b hides man view')
one([step(13).line], /command=key C-h /, 'global C-h prefix step')
one(step(14).man, /^info man_open action=restore timeout_ms=5000 source=key$/, 'C-h u restores buried buffer')
one(step(15).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'C-h u restored man page')
one(step(17).man, /^info man_open action=restore timeout_ms=5000 source=command$/, 'man command restores buried buffer')
one(step(18).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'command restored man page')
one(step(21).buffers, /^info buffers_open ok=1 active=1 /, 'C-x A-b buffers opens')
one(step(22).buffers, /^info buffers_status active=1 /, 'buffers list visible')
one(step(24).man, /^info man_request id=m\d+ op=man ok=1 has_section=1 timeout_ms=5000 source=script$/, 'man reopens after buffers')
one(step(29).describe, /^info describe_key key="C-x A-b" command="buffers" .*found=1$/, 'C-h k describe-key runs while man active')
one(step(30).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'man survives describe-key prompt')
one(step(35).reqs, /^info window_request .*op=open-dir .*fields="path":"\."/, 'C-x C-j parent routes while man active')
one(step(35).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=service$/, 'parent service op auto-closes man')
one(step(36).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'man closed after parent')
one(step(40).describe, /^info describe_buffer_open ok=1 active=1 /, 'C-h b describe buffer opens while man active')
one(step(40).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'describe closes man')
one(step(41).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'man closed after describe')
one(step(46).buffers, /^info buffers_open ok=1 active=1 /, 'C-x A-b buffers opens while man active')
one(step(46).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'buffers closes man')
one(step(47).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'man closed after buffers')
one(step(51).reqs, /^info window_request .*op=pane .*fields="action":"split","orientation":"horizontal"/, 'C-o pane next-or-split routes while man active')
none(step(51).man, /^info man_cancel /, 'C-o split must not cancel man')
one(step(52).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=7 /, 'man remains visible after C-o split')
const splitPane = (step(52).line.match(/ active_pane=(\S+) /) || [])[1]
const originalPane = (step(53).reqs.join('\n').match(/op=focus .*fields="pane":"([^"]+)"/) || [])[1]
one([step(52).line], / panes=2 /, 'C-o split focuses new pane')
if (!splitPane || !originalPane || splitPane === originalPane)
  fail('C-o split pane ids missing or unchanged: split=' + splitPane + ' original=' + originalPane)
one(step(53).reqs, new RegExp('^info window_request .*op=focus .*fields="pane":"' + originalPane + '"'), 'second C-o focuses next pane')
one([step(54).line], new RegExp(' active_pane=' + originalPane + ' panes=2 '), 'second C-o active pane focused next')
one(step(54).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'man visible in focused original pane')
one(step(55).reqs, new RegExp('^info window_request .*op=focus .*fields="pane":"' + splitPane + '"'), 'third C-o cycles back to split pane')
one(step(56).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'man visible after pane cycle')
one(step(57).reqs, /^info host_bury action=bury source=key ok=1 result=ok /, 'q from one split pane buries service view')
one(step(58).man, /^info man_status active=1 kind= in_flight=0 pending=0 have_result=1 ok=1 status=ok lines=7 /, 'q in one split pane leaves man visible in other pane')
one(step(59).reqs, new RegExp('^info window_request .*op=focus .*fields="pane":"' + originalPane + '"'), 'C-o focuses remaining man pane')
one(step(60).man, /^info man_status active=1 .*ok=1 status=ok lines=7 /, 'man visible in remaining pane')
one(step(61).man, /^info man_cancel kind=man-view in_flight=0 ok=1 source=key$/, 'Escape closes last split pane man view')
one(step(62).man, /^info man_status active=0 .*in_flight=0 pending=0 /, 'man closed after last pane Escape')
one([step(63).line], /command=key C-h /, 'global C-h prefix step after split close')
one(step(64).prompts, /host_prompt active=1 kind=man-query .*event=open/, 'C-h u opens prompt when no man view exists')
one(step(64).man, /^info man_open action=prompt timeout_ms=5000 source=key$/, 'C-h u prompt after man closed')
console.log('  man local special buffer pane/bury/restore/global-key assertions PASS')
NODE
check_ppm_ink "$MAN_LOCAL_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$MAN_LOCAL_STEPS/step-07.ppm" 800 400 100
check_ppm_halves_ink "$MAN_LOCAL_STEPS/step-51.ppm" 800 400 1000
check_ppm_halves_ink "$MAN_LOCAL_STEPS/step-53.ppm" 800 400 1000
if cmp -s "$MAN_LOCAL_STEPS/step-50.ppm" "$MAN_LOCAL_STEPS/step-51.ppm"; then
  echo "test: man C-o split did not change rendered PPM" >&2
  exit 1
fi
if cmp -s "$MAN_LOCAL_STEPS/step-05.ppm" "$MAN_LOCAL_STEPS/step-07.ppm"; then
  echo "test: man local q bury did not change rendered view" >&2
  exit 1
fi
if grep -E 'BODY_MARKER_XYZ|PRINTF_TARGET_MARKER|SECRET_MAN_BODY_TOKEN|SECRETMAN|secretmanpage|longpage|missingpage|failpage|/fake/man|SECRET_TOKEN_VALUE' \
   "$MAN_LOCAL_DIR/run.out" "$MAN_LOCAL_DIR/run.err" 2>/dev/null; then
  echo "test: man local special buffer leaked page/title/path/topic/link text into logs" >&2
  exit 1
fi
if grep -Fq "$MAN_TOKEN_VALUE" "$MAN_LOCAL_DIR/run.out" "$MAN_LOCAL_DIR/run.err" \
   "$MAN_LOCAL_DIR/man-local.ppm" 2>/dev/null; then
  echo "test: man local special buffer leaked capability token" >&2
  exit 1
fi
echo "test: PASS man pane-local special buffer (bury/restore/global keys/PPM/no-leak)"
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: man viewer service died after host detach" >&2
  exit 1
}
cat >"$MAN_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$MAN_SOCK" --token-file "$MAN_TOKEN" --role command \
  --session ses_man_quit <"$MAN_DIR/quit.jsonl" \
  >"$MAN_DIR/quit.out" 2>"$MAN_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: man viewer service quit exit want 0 got $rc" >&2
  cat "$MAN_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$MAN_SOCK" ] && [ ! -e "$MAN_TOKEN" ] || {
  echo "test: man viewer service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS native host man page viewer UI (async/viewer/prompt/nav/link/error/cancel/PPM/no-leak) under Weston"


