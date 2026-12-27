# 188 — Pad prompt input field inside the panel

Status: implemented 2026-12-27 on branch `agent/trich-prompt-padding`:
owner reported prompt text inputs looked flush against panel edges compared to
Bred, where padding outside the input field makes the field easier to see.
Added Bred-style outer padding around the prompt panel input field.
Priority: p1
Area: host prompt panel geometry/render/pointer hit area
Verified against: main `0c8cc29` (2026-12-27)
Touches: `host-wayland/{host_commands.c,host_render.c,host_prompts.c,README.md,tests/167-prompt-panel.sh}`.

## Change

- `host_prompt_panel_geom`: inset `input_x0/input_x1` by `8*s` each side
  inside the pane-width panel (fallback to full row width when very narrow);
  input text remains `6*s` inside the field. Panel/header/under/border widths
  and row/height/content-shift geometry are unchanged.
- Renderer fills the input only inside the inset field and vertical `2*s`
  inset; selection/placeholder/cursor clips share the same inner rect.
- Pointer clicks require the field x-range (padding outside the field no
  longer positions the cursor).
- Extended `tests/167-prompt-panel.sh` to assert symmetric horizontal input
  padding and background-colored outer padding pixels (left/right/top).

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 167` PASS
- focused prompt tests 086/097/111/115/139/156/167/183/198 PASS
- `host-wayland/build/host-unit-tests` 3749/0 PASS
