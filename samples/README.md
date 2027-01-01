# Bundled Samples

Small, self-contained language samples opened by the native host's `samples`
command (`A-x samples` by default) as a normal Dir view in the current pane.
Each file is intentionally concise (the Markdown showcase is the largest and
stays a bounded reference) so it opens quickly. Pressing `Enter` on a Markdown
sample (`.md`/`.markdown`/`.mdown`/`.mkd`) opens the rendered read-only Rich
view; press `e` there to switch to the editable source buffer (edits and saves
use the ordinary buffer and workspace/samples-save path). Other samples open
directly as editable buffers.

Included samples (language-named so the Dir entry and buffer title identify the
language; `Makefile` keeps Make's conventional filename and CMake uses
`cmake.cmake`):

- `go.go` — Go (tree-sitter)
- `c.c` — C (tree-sitter)
- `cxx.cxx` — C++ (tree-sitter C grammar)
- `javascript.js` — JavaScript (tree-sitter)
- `json.json` — JSON (tree-sitter)
- `python.py` — Python (tree-sitter)
- `sql.sql` — SQL (tree-sitter)
- `html.html` — HTML (tree-sitter)
- `xml.xml` — XML (tree-sitter)
- `Makefile` — Make (tree-sitter)
- `cmake.cmake` — CMake (tree-sitter; `.cmake` extension)
- `css.css` — CSS (tree-sitter)
- `sh.sh` — Shell (lexical fallback)
- `markdown.md` — Markdown (extended Rich view showcase: ATX/setext headings
  and anchors, emphasis/strong/bold-italic/strike, escapes/entities, Unicode
  and long-line wrapping, nested/task/ordered lists, nested multi-block quotes,
  horizontal rules, highlighted go/css/javascript/json/python/sh/diff fences
  plus indented and inline code, aligned tables with inline cells/escaped
  pipes, inline/anchor/autolink/email/image/missing-relative links, and labeled
  literal HTML/math/reference-style edge notes; rendered Rich view on `Enter`,
  `e` edits source, `r`/`C-c A-r` reloads)
- `diff.patch` — Diff/patch (lexical fallback)

Pass `--samples-dir DIR` or set `TRICH_SAMPLES_DIR` to open a different
directory. The directory opens as a normal Dir view: a directory inside the
workspace uses its workspace-relative path, while an external directory opens
as an ordinary absolute Dir path (displayed normally, with HOME paths shortened
to `~`). Hidden files follow the normal Dir visibility toggle; there is no
virtual `@` alias, filtering, or cap.
