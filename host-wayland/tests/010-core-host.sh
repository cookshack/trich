#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 1. Legacy --exit-after-ready/--ppm path, now rendering the scratch core buffer.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --exit-after-ready --ppm "$PPM" --width 800 --height 200 >"$OUT" 2>"$ERR"
rc=$?
set -e

if [ "$rc" -ne 0 ]; then
  echo "test: trich-host exited $rc" >&2
  echo "--- stdout ---" >&2
  cat "$OUT" >&2 || true
  echo "--- stderr ---" >&2
  cat "$ERR" >&2 || true
  echo "--- weston log ---" >&2
  cat "$LOG" >&2 || true
  exit 1
fi

for stage in libs_loaded display_connect fontconfig freetype shape core_ready \
             window_configure buffer_surface first_present ready; do
  require_stage "$ERR" "$stage"
done

if ! grep -q '^info core buffer=\*scratch\*' "$OUT"; then
  echo "test: host did not open scratch core buffer" >&2
  cat "$OUT" >&2
  exit 1
fi

surface_line=$(grep -m1 '^info surface=' "$OUT" || true)
if [ -z "$surface_line" ]; then
  echo "test: missing surface info line" >&2
  cat "$OUT" >&2
  exit 1
fi
ink_count=$(printf '%s\n' "$surface_line" | sed -n 's/.* ink_pixels=\([0-9][0-9]*\).*/\1/p')
if [ -z "$ink_count" ] || [ "$ink_count" -le 0 ]; then
  echo "test: shaped text rendered no ink pixels" >&2
  cat "$OUT" >&2
  exit 1
fi
buffer_ink=$(printf '%s\n' "$surface_line" | sed -n 's/.* buffer_ink_pixels=\([0-9][0-9]*\).*/\1/p')
if [ -z "$buffer_ink" ] || [ "$buffer_ink" -le 0 ]; then
  echo "test: core buffer rendered no ink pixels" >&2
  cat "$OUT" >&2
  exit 1
fi

text_line=$(grep -m1 '^info text=' "$OUT" || true)
glyph_count=$(printf '%s\n' "$text_line" | sed -n 's/.* glyphs=\([0-9][0-9]*\).*/\1/p')
if [ -z "$glyph_count" ] || [ "$glyph_count" -le 0 ]; then
  echo "test: missing/zero shaped glyph count" >&2
  cat "$OUT" >&2
  exit 1
fi

check_ppm_ink "$PPM" 800 200 100

if ! grep -q "app_id=trich" "$OUT"; then
  echo "test: missing trich app_id window info" >&2
  cat "$OUT" >&2
  exit 1
fi

echo "test: PASS legacy ink_pixels=$ink_count buffer_ink_pixels=$buffer_ink glyphs=$glyph_count"
grep '^stage ' "$ERR" | sed 's/^/  /'

# 2. Deterministic host+core scenarios with real presented frames.
run_scenario() {
  name=$1
  scn=$2
  work=$3
  w=$4
  h=$5
  out="$TMP/$name.out"
  err="$TMP/$name.err"
  state="$TMP/$name.state"
  frame="$TMP/$name.frame"
  trace="$TMP/$name.trace"
  ppm="$TMP/$name.ppm"

  rm -rf "$work"
  mkdir -p "$work"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 20 "$BIN" --scenario "$scn" --work "$work" \
    --state "$state" --frame "$frame" --trace "$trace" --ppm "$ppm" \
    --width "$w" --height "$h" >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: scenario $name exited $rc" >&2
    cat "$out" >&2 || true
    cat "$err" >&2 || true
    cat "$LOG" >&2 || true
    exit 1
  fi
  if ! grep -q "^PASS $name " "$out"; then
    echo "test: scenario $name did not PASS" >&2
    cat "$out" >&2
    exit 1
  fi
  if grep -q '^info warning=frame_wait_timeout' "$out"; then
    echo "test: scenario $name had frame wait timeout" >&2
    cat "$out" >&2
    exit 1
  fi
  for stage in libs_loaded display_connect fontconfig freetype shape core_ready \
               window_configure buffer_surface first_present ready scenario; do
    require_stage "$err" "$stage"
  done

  frame_lines=$(grep '^info scenario_frame ' "$out" || true)
  if [ -z "$frame_lines" ]; then
    echo "test: scenario $name rendered no scenario frames" >&2
    cat "$out" >&2
    exit 1
  fi
  final_frame=$(printf '%s\n' "$frame_lines" | tail -n 1)
  final_buffer_ink=$(printf '%s\n' "$final_frame" | sed -n 's/.* buffer_ink_pixels=\([0-9][0-9]*\).*/\1/p')
  if [ -z "$final_buffer_ink" ] || [ "$final_buffer_ink" -le 0 ]; then
    echo "test: scenario $name final frame rendered no buffer ink" >&2
    cat "$out" >&2
    exit 1
  fi
  if ! printf '%s\n' "$frame_lines" | grep -q 'buffer_ink_pixels=[1-9][0-9]*'; then
    echo "test: scenario $name frames missing buffer ink" >&2
    cat "$out" >&2
    exit 1
  fi

  node "$ROOT/contracts/trich-contract.mjs" check \
    "$state" "$frame" "$trace" >/dev/null
  check_ppm_ink "$ppm" "$w" "$h" 100
  echo "test: PASS scenario $name final_buffer_ink=$final_buffer_ink"
  printf '%s\n' "$frame_lines" | sed 's/^/  /'
  grep '^stage ' "$err" | sed 's/^/  /'
}

OPEN_SCN="$ROOT/scenarios/open-edit-save.scn"
OPEN_WORK="$TMP/open-work"
run_scenario open-edit-save "$OPEN_SCN" "$OPEN_WORK" 800 320
printf 'alpha\nbeta\n' >"$TMP/expected-a.txt"
if ! cmp -s "$OPEN_WORK/a.txt" "$TMP/expected-a.txt"; then
  echo "test: open-edit-save workspace file mismatch" >&2
  od -An -tc "$OPEN_WORK/a.txt" >&2 || true
  exit 1
fi
if ! grep -q '(text "alpha\\nbeta\\n")' "$TMP/open-edit-save.state"; then
  echo "test: open-edit-save state missing expected buffer text" >&2
  cat "$TMP/open-edit-save.state" >&2
  exit 1
fi
if ! grep -q '(modified 0)' "$TMP/open-edit-save.state"; then
  echo "test: open-edit-save state buffer still modified" >&2
  cat "$TMP/open-edit-save.state" >&2
  exit 1
fi

SEARCH_SCN="$SCRIPT_DIR/search-forward.scn"
SEARCH_WORK="$TMP/search-work"
run_scenario search-forward "$SEARCH_SCN" "$SEARCH_WORK" 800 320
printf 'one\ntwo\nthree\nfour\n' >"$TMP/expected-search.txt"
if ! cmp -s "$SEARCH_WORK/search.txt" "$TMP/expected-search.txt"; then
  echo "test: search-forward fixture file changed unexpectedly" >&2
  exit 1
fi
if ! grep -q '(kind "search")' "$TMP/search-forward.state" ||
   ! grep -q '(text "three")' "$TMP/search-forward.state" ||
   ! grep -q '(active 1)' "$TMP/search-forward.state" ||
   ! grep -q '(point 13)' "$TMP/search-forward.state"; then
  echo "test: search-forward state missing search prompt/point" >&2
  cat "$TMP/search-forward.state" >&2
  exit 1
fi
if ! grep -q 'cursor_line=2' "$TMP/search-forward.out"; then
  echo "test: search-forward rendered cursor not on match line" >&2
  cat "$TMP/search-forward.out" >&2
  exit 1
fi

