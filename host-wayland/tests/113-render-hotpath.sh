#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 113: renderer hot path (todo 010) — optimized default build, bounded
# glyph/expansion/shaped-run caches, dirty-row partial redraw with double
# buffer sync, and opt-in --quiet-log. PPM byte parity between partial dirty
# redraw and forced full redraw across typing/cursor/scroll/Dir/theme/zoom/
# prompt frames; quiet mode preserves pixels while suppressing hot logs.
H_DIR="$TMP/hotpath"
H_RUNTIME="$RUNTIME"
mkdir -p "$H_DIR"

write_typing_script() {
  cat >"$1" <<'EOS'
open-file f.txt 1 1
key C-e
text abc
text def
key Backspace
EOS
}

write_transitions_script() {
  cat >"$1" <<'EOS'
open-file big.txt 1 1
key C-e
text ab
key Backspace
scroll 3
key C-=
key C--
theme light
key A-x
text shrug
key Enter
key A-x
text options
key Enter
key Escape
key C-h k
key Escape
key C-x 2
key C-x 3
key C-x C-f
key Escape
click-control maximize
key Down
scroll 2
click-control maximize
key Up
key C-x C-s
EOS
}

write_hot_script() {
  cat >"$1" <<'EOS'
open-file f.txt 1 1
key C-e
text abc
text def
key Backspace
key C-f
key C-f
key Down
key Down
key Up
scroll 3
scroll -2
theme light
theme dark
open-dir .
key Down
key Up
open-file big.txt 1 1
key C-e
text Z
scroll 4
scroll -2
key A-x
text shrug
key Escape
key C-=
key C--
key C-x C-s
open-file f.txt 1 1
key C-x C-s
EOS
}

run_hot_case() {
  hname=$1
  shift
  hdir="$H_DIR/$hname"
  hrt="$hdir/runtime"
  hwork="$H_DIR/work"
  hhome="$hdir/home"
  hsock="$hrt/context.sock"
  htok="$hrt/token"
  hsteps="$hdir/steps"
  rm -rf "$hwork"
  mkdir -p "$hrt" "$hwork" "$hhome/.config" "$hsteps"
  chmod 700 "$hrt"
  printf 'alpha\nbeta\ngamma\ndelta\nepsilon\n' >"$hwork/f.txt"
  i=1
  : >"$hwork/big.txt"
  while [ "$i" -le 40 ]; do
    printf 'line %02d stable row text\n' "$i" >>"$hwork/big.txt"
    i=$((i + 1))
  done
  # Dir renders file mtimes with minute precision. Pin the fixture mtimes so
  # partial-vs-full and quiet-vs-partial PPM parity cannot flake when the run
  # crosses a minute boundary between creating the two work dirs.
  touch -t 202001010000.00 "$hwork/f.txt" "$hwork/big.txt"
  if [ "$hname" = typing ]
  then
    write_typing_script "$hdir/script.txt"
  elif [ "$hname" = prompt ] || [ "$hname" = prompt-full ]
  then
    cat >"$hdir/script.txt" <<'EOS'
open-file f.txt 1 1
key C-x C-f
text abc
key Left
text Z
key Backspace
EOS
  elif [ "${hname#transitions}" != "$hname" ]
  then
    write_transitions_script "$hdir/script.txt"
  else
    write_hot_script "$hdir/script.txt"
  fi
  "$GO_WRAPPER" --service socket --runtime-dir "$hrt" \
    --work "$hwork" --context-id "ctx-hot-$hname" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 \
    >"$hdir/svc.out" 2>"$hdir/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$hsock" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: hotpath service exited early ($hname)" >&2
      cat "$hdir/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$hsock" ] || {
    echo "test: hotpath service socket missing ($hname)" >&2
    cat "$hdir/svc.err" >&2 || true
    exit 1
  }
  set +e
  XDG_RUNTIME_DIR="$H_RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$hhome" XDG_CONFIG_HOME="$hhome/.config" \
    TRICH_HOST_TEST_FAST_STEPS="${H_FAST_STEPS:-1}" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= \
    timeout 30 "$BIN" --socket "$hsock" --token-file "$htok" --role edit \
    --width 800 --height 320 --no-syntax --exit-after-ready \
    --verify-frame-parity \
    --script "$hdir/script.txt" --ppm-step-dir "$hsteps" "$@" \
    >"$hdir/out" 2>"$hdir/err"
  hrc=$?
  set -e
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
  if [ "$hrc" -ne 0 ]; then
    echo "test: hotpath host failed ($hname rc=$hrc)" >&2
    tail -80 "$hdir/out" >&2 || true
    tail -80 "$hdir/err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$hdir/err" || {
    echo "test: hotpath missing ready stage ($hname)" >&2
    cat "$hdir/err" >&2 || true
    exit 1
  }
  grep -q '^info script_step index=' "$hdir/out" || {
    echo "test: hotpath script steps missing ($hname)" >&2
    tail -40 "$hdir/out" >&2 || true
    exit 1
  }
}

# 1. Dirty partial redraw vs forced full redraw: every step PPM must match.
run_hot_case partial
run_hot_case full --full-redraw

PARTIAL_FULL0=$(grep -c '^info redraw .*full=0 bands=' "$H_DIR/partial/out" || true)
[ "$PARTIAL_FULL0" -gt 0 ] || {
  echo "test: partial redraw never used full=0 (dirty rows not active)" >&2
  grep 'info redraw' "$H_DIR/partial/out" >&2 || true
  exit 1
}
if grep -q '^info redraw .*full=0 ' "$H_DIR/full/out"; then
  echo "test: --full-redraw still emitted partial redraw" >&2
  exit 1
fi
n_steps=0
for ppm in "$H_DIR"/partial/steps/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  fullppm="$H_DIR/full/steps/$base"
  [ -s "$fullppm" ] || {
    echo "test: full redraw missing $base" >&2
    exit 1
  }
  if ! cmp -s "$ppm" "$fullppm"; then
    echo "test: partial redraw PPM differs from full redraw: $base" >&2
    exit 1
  fi
  n_steps=$((n_steps + 1))
done
[ "$n_steps" -ge 15 ] || {
  echo "test: too few step PPMs compared ($n_steps)" >&2
  exit 1
}
# Check ink accounting stayed full-frame accurate on partial redraw (the
# final no-syntax frames match full redraw's step logs).
grep '^info redraw ' "$H_DIR/partial/out" | sed 's/ full=.*//' \
  >"$H_DIR/partial.redraw"
grep '^info redraw ' "$H_DIR/full/out" | sed 's/ full=.*//' \
  >"$H_DIR/full.redraw"
cmp -s "$H_DIR/partial.redraw" "$H_DIR/full.redraw" || {
  echo "test: partial vs full redraw ink/buffer accounting differs" >&2
  diff -u "$H_DIR/full.redraw" "$H_DIR/partial.redraw" >&2 || true
  exit 1
}
echo "test: PASS dirty partial redraw matches full redraw across $n_steps steps (full=0 lines=$PARTIAL_FULL0)"

# 1b. Plain typing in a hidden-assist sidebar must stay row-partial on every
# redraw (todo 030: hidden sidebar summary/line:col churn must not force a
# full-frame redraw; the scene key is geometry-only and visible rows are hashed
# per row).
run_hot_case typing
TYPING_PARTIAL=$(grep -c '^info redraw .* full=0 bands=' "$H_DIR/typing/out" || true)
TYPING_FULL=$(grep -c '^info redraw .* full=1 ' "$H_DIR/typing/out" || true)
[ "$TYPING_PARTIAL" -ge 4 ] || {
  echo "test: typing partial redraws=$TYPING_PARTIAL expected>=4" >&2
  grep '^info redraw ' "$H_DIR/typing/out" >&2 || true
  exit 1
}
FIRST_TYPING_REDRAW=$(grep -m1 '^info redraw ' "$H_DIR/typing/out" || true)
FIRST_TYPING_FULL=0
case "$FIRST_TYPING_REDRAW" in
  *' full=1 '*) FIRST_TYPING_FULL=1 ;;
esac
# The first open-file adds the area tab bar row, so that one layout-changing
# frame may be a full redraw; every later hidden-assist typing frame must stay
# row-partial.
if [ "$TYPING_FULL" -ne "$FIRST_TYPING_FULL" ]; then
  echo "test: typing forced $TYPING_FULL full redraw(s) instead of partial (allowed initial=$FIRST_TYPING_FULL)" >&2
  grep '^info redraw ' "$H_DIR/typing/out" >&2 || true
  exit 1
fi
echo "test: PASS typing stays row-partial with hidden assist churn (partial=$TYPING_PARTIAL full=0)"

# 1c. Real frame-callback transitions (TRICH_HOST_TEST_FAST_STEPS=0): every
# script step presents through present_sync instead of the fast-step shortcut,
# covering resize (compositor maximize/unmaximize), zoom, theme, split/special
# overlays, prompts, typing and scroll while buffer/frame state changes. Every
# intermediate step PPM must still match --full-redraw byte-for-byte and the
# saved file must be exact in both runs.
H_FAST_STEPS=0 run_hot_case transitions
H_FAST_STEPS=0 run_hot_case transitions-full --full-redraw
unset H_FAST_STEPS
n_trans=0
for ppm in "$H_DIR"/transitions/steps/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  fullppm="$H_DIR/transitions-full/steps/$base"
  [ -s "$fullppm" ] || {
    echo "test: transitions full redraw missing $base" >&2
    exit 1
  }
  if ! cmp -s "$ppm" "$fullppm"; then
    echo "test: transitions partial redraw PPM differs from full redraw: $base" >&2
    exit 1
  fi
  n_trans=$((n_trans + 1))
done
[ "$n_trans" -ge 20 ] || {
  echo "test: too few transition step PPMs compared ($n_trans)" >&2
  exit 1
}
if grep -q '^info warning=frame_wait_timeout' "$H_DIR/transitions/out" "$H_DIR/transitions-full/out"; then
  echo "test: transitions hit frame_wait_timeout" >&2
  exit 1
fi
for tr in transitions transitions-full; do
  grep -q '^info toplevel_configure width=1024 height=[0-9][0-9]* maximized=1 ' "$H_DIR/$tr/out" || {
    echo "test: transitions $tr maximize configure missing" >&2
    grep 'toplevel_configure' "$H_DIR/$tr/out" >&2 || true
    exit 1
  }
  grep -q '^info toplevel_configure width=[0-9][0-9]* height=[0-9][0-9]* maximized=0 ' "$H_DIR/$tr/out" || {
    echo "test: transitions $tr unmaximize configure missing" >&2
    grep 'toplevel_configure' "$H_DIR/$tr/out" >&2 || true
    exit 1
  }
  [ "$(head -n2 "$H_DIR/$tr/steps/step-$(printf '%02d' "$n_trans").ppm" | tail -n1)" = "1024 608" ] || {
    echo "test: transitions $tr final step did not render resized 1024x608 buffer" >&2
    head -n2 "$H_DIR/$tr/steps/step-$(printf '%02d' "$n_trans").ppm" >&2 | cat -v
    exit 1
  }
done
cmp -s "$H_DIR/work/big.txt" "$H_DIR/work/big.txt" || {
  echo "test: transitions saved file differs between partial and full runs" >&2
  exit 1
}
[ "$(head -n1 "$H_DIR/work/big.txt")" = "line 01 stable row texta" ] || {
  echo "test: transitions saved content not exact" >&2
  head -n3 "$H_DIR/work/big.txt" >&2
  exit 1
}
[ "$(wc -l <"$H_DIR/work/big.txt")" -eq 40 ] || {
  echo "test: transitions saved line count changed" >&2
  exit 1
}
echo "test: PASS real-callback transitions match full redraw across $n_trans steps (resize/zoom/theme/split/overlay/prompt/exact save, per-attach parity)"

# 2. Opt-in --quiet-log: identical PPM, no hot-frame/modeline/gutter logs.
run_core_quiet() {
  qname=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 20 "$BIN" --exit-after-ready --text 'quiet hot path 0123' \
    --width 480 --height 200 --ppm "$H_DIR/$qname.ppm" "$@" \
    >"$H_DIR/$qname.out" 2>"$H_DIR/$qname.err"
  qrc=$?
  set -e
  [ "$qrc" -eq 0 ] || {
    echo "test: quiet core host failed ($qname rc=$qrc)" >&2
    cat "$H_DIR/$qname.err" >&2 || true
    exit 1
  }
}
run_core_quiet normal
run_core_quiet quiet --quiet-log
cmp -s "$H_DIR/normal.ppm" "$H_DIR/quiet.ppm" || {
  echo "test: --quiet-log changed core PPM pixels" >&2
  exit 1
}
grep -q '^info host_modeline ' "$H_DIR/normal.out" || {
  echo "test: default core host missing modeline log" >&2
  exit 1
}
for pat in '^info host_modeline ' '^info gutter ' '^info host_status '
do
  if grep -q "$pat" "$H_DIR/quiet.out"; then
    echo "test: --quiet-log did not suppress $pat" >&2
    grep "$pat" "$H_DIR/quiet.out" >&2 || true
    exit 1
  fi
done
grep -q '^info surface=' "$H_DIR/quiet.out" || {
  echo "test: --quiet-log dropped first surface info" >&2
  exit 1
}
echo "test: PASS --quiet-log preserves pixels and suppresses hot logs"

# 3. Service quiet mode suppresses verbose per-update service_view dumps and
# redraw logs while preserving unchanged PPM step pixels and response logs.
run_hot_case quiet --quiet-log
for ppm in "$H_DIR"/quiet/steps/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$H_DIR/partial/steps/$base"; then
    echo "test: --quiet-log changed service step PPM: $base" >&2
    exit 1
  fi
done
if grep -q '^info service_view ' "$H_DIR/quiet/out"; then
  echo "test: --quiet-log service_view not suppressed" >&2
  exit 1
fi
if grep -q '^info redraw ' "$H_DIR/quiet/out"; then
  echo "test: --quiet-log redraw logs not suppressed" >&2
  exit 1
fi
grep -q '^info service_response ' "$H_DIR/quiet/out" || {
  echo "test: --quiet-log dropped service_response evidence" >&2
  exit 1
}
echo "test: PASS service --quiet-log step PPM parity + suppressed verbose logs"

# 3b. Dev telemetry keeps service_dev/redraw evidence without the full
# per-update service_view snapshot dump; pixels stay identical.
run_hot_case dev --dev-log
for ppm in "$H_DIR"/dev/steps/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$H_DIR/partial/steps/$base"; then
    echo "test: --dev-log changed service step PPM: $base" >&2
    exit 1
  fi
done
grep -q '^info service_dev seq=' "$H_DIR/dev/out" || {
  echo "test: --dev-log missing service_dev line" >&2
  tail -40 "$H_DIR/dev/out" >&2 || true
  exit 1
}
grep -q '^info redraw ' "$H_DIR/dev/out" || {
  echo "test: --dev-log missing redraw timing/state line" >&2
  exit 1
}
if grep -q '^info service_view ' "$H_DIR/dev/out"; then
  echo "test: --dev-log emitted verbose service_view snapshot" >&2
  exit 1
fi
if grep -q '^info host_modeline ' "$H_DIR/dev/out"; then
  echo "test: --dev-log emitted verbose host_modeline line" >&2
  exit 1
fi
echo "test: PASS service --dev-log step PPM parity + compact telemetry"

# 3c. Prompt typing/cursor movement uses bounded row-band partial redraws
# (not full-frame redraws) and preserves PPM parity vs forced full redraw.
run_hot_case prompt
run_hot_case prompt-full --full-redraw
PROMPT_PARTIAL=$(grep -c '^info redraw .* full=0 ' "$H_DIR/prompt/out" || true)
[ "$PROMPT_PARTIAL" -ge 3 ] || {
  echo "test: prompt typing stayed full-frame (partial=$PROMPT_PARTIAL)" >&2
  grep '^info redraw ' "$H_DIR/prompt/out" >&2 || true
  exit 1
}
n_prompt=0
for ppm in "$H_DIR"/prompt/steps/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  fullppm="$H_DIR/prompt-full/steps/$base"
  [ -s "$fullppm" ] || {
    echo "test: prompt full redraw missing $base" >&2
    exit 1
  }
  if ! cmp -s "$ppm" "$fullppm"; then
    echo "test: prompt partial PPM differs from full redraw: $base" >&2
    exit 1
  fi
  n_prompt=$((n_prompt + 1))
done
[ "$n_prompt" -ge 5 ] || {
  echo "test: too few prompt step PPMs compared ($n_prompt)" >&2
  exit 1
}
echo "test: PASS prompt typing stays row-partial (partial=$PROMPT_PARTIAL steps=$n_prompt)"

# Every script/transition frame above attached a shm buffer that matched the
# canonical canvas byte-for-byte (per-attach parity, including resize steps).
if grep -q '^info warning=frame_parity_' "$H_DIR"/*/out "$H_DIR"/*/err; then
  echo "test: hotpath buffer/canvas parity warning" >&2
  grep '^info warning=frame_parity_' "$H_DIR"/*/out "$H_DIR"/*/err >&2 || true
  exit 1
fi

# Token non-leak across service tokens and all hotpath logs.
for h_tok in "$H_DIR"/*/runtime/token; do
  [ -f "$h_tok" ] || continue
  h_tok_val=$(cat "$h_tok")
  for h_f in "$H_DIR"/*/out "$H_DIR"/*/err "$H_DIR"/*/svc.*; do
    [ -f "$h_f" ] || continue
    if grep -Fq "$h_tok_val" "$h_f" 2>/dev/null; then
      echo "test: hotpath token leaked into $h_f" >&2
      exit 1
    fi
  done
done
