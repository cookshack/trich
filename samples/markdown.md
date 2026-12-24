# Trich Markdown Showcase

A practical **Markdown** reference for the bundled samples Dir. Open it from
the Samples listing and press `Enter` to render this read-only Rich view; the
source stays editable with `e`. Every section below shows a supported construct
in context, with edge cases labeled so the rendered output matches the source.

## Samples Quick Start

1. Open the samples Dir with `A-x samples`.
2. Move the selection with `j` / `k`.
3. Press `Enter` on `markdown.md` to render the Rich view.
4. Press `e` to edit the source buffer and `C-x C-s` to save.
5. Press `r` or `C-c A-r` on the Rich view to reload the current buffer.
6. Press `C-x C-j` to return to the parent `Dir samples` listing.

| Key | Action |
| --- | --- |
| `j` / `k` | next / previous line |
| `Space` | page down |
| `Tab` / `Shift-Tab` | next / previous link |
| `Enter` | open the selected link |
| `e` | edit markdown source |
| `r` / `C-c A-r` | reload rendered view |
| `C-x C-j` | reveal parent Dir |

## Headings at a Glance

Headings register safe anchors and scale by level, from H1 down to H6.

### Heading Level Three

#### Heading Level Four

##### Heading Level Five

###### Heading Level Six

Setext Heading Level One
========================

Setext Level Two
----------------

### Heading with *Emphasis* and `Code`

Inline styling in a heading still produces a readable anchor.

## Text, Emphasis, and Escapes

This paragraph mixes *italic*, **strong**, ***bold italic***, ~~strikethrough~~,
`inline code`, and `code with *stars* and _underscores_` in one place. A second
line in the same paragraph joins with a soft break; the next line ends with two
spaces to force a hard break.  
This line starts after the hard break.

Escape Markdown punctuation to show it literally: \*not italic\*,
\_not emphasis\_, \`not code\`, \[not a link\], and \# is not a heading.

Named and numeric entities decode as text: &amp; &copy; &mdash; &rarr; &nbsp;,
&#65; &#x42; and an unknown &notanentity; stays literal. Unicode and CJK text
wrap cleanly: café, naïve, 日本語のサンプル, 한국어 예시, Ελληνικά, and emoji
🌱 🚀 ✅ 👀.

This deliberately long paragraph exercises width-aware word wrapping and
truncation in the Rich viewer across narrow and wide panes. It keeps going
with plain ordinary words so the renderer has ample opportunities to reflow,
trim trailing spaces, preserve inline `code spans`, and never leave a dangling
pipe or half a surrogate pair at a wrap boundary. The final words are included
only to make this paragraph comfortably longer than one or two rendered lines.

## Lists

Unordered items nest several levels deep and support continuation paragraphs:

- First bullet with **inline styling**
  - Nested bullet
    - Third-level bullet
  - Back to level two with `code`
- Second bullet with a continuation paragraph

  Continuation paragraphs align under the item text.

- [ ] Open task with an unchecked box
- [x] Completed task with a checked box
  - [x] Nested checked task
  - [ ] Nested open task

Ordered lists follow their written start number:

3. Start at three
4. Continue at four
   1. Nested ordered item
   2. Another nested item
5. Finish at five

* A star marker also starts an unordered item
* With the same nested-list behavior

## Block Quotes

> A simple quote with **emphasis** and `code`.
>
> > A nested quote keeps its own bar and can contain a list:
> >
> > - quoted item one
> > - quoted item two
>
> Back to the outer quote after a blank quoted line.

> A quoted code fence is parsed as a code block:
>
> ```sh
> echo "quoted code stays highlighted"
> ```

---

## Code Blocks

Fenced blocks carry a language hint for host syntax highlighting.

```go
package main

import "fmt"

func main() {
    fmt.Println("hello from a Go fence")
}
```

```css
.sample {
    color: #268bd2;
    padding: 0.5rem 1rem;
}
```

```javascript
const samples = ["go", "css", "json"];
for (const name of samples) {
    console.log(`sample: ${name}`);
}
```

```json
{
  "sample": "markdown.md",
  "features": ["tables", "quotes", "links"],
  "bounded": true
}
```

```python
def greet(name: str) -> str:
    return f"hello, {name}!"

print(greet("samples"))
```

```sh
set -eu
for f in go.go css.css markdown.md; do
    printf 'sample: %s\n' "$f"
done
```

```diff
- old line
+ new line
  unchanged context
```

An indented code block needs no fence and preserves spacing literally:

    indented code keeps
      leading indentation
    and renders in a muted block style

Inline code can contain special characters such as `a | b`, `<tag>`, `$HOME`,
and double backticks ``like `this` inside``.

## Tables

Tables support alignment, multiple columns, inline formatting, code spans,
escaped pipes, and quoted pipes inside code spans.

| Left | Center | Right | Default |
| :--- | :---: | ---: | --- |
| `code` | **bold** | 10 | plain |
| *italic* | ~~strike~~ | 200 | [Docs](https://example.invalid/showcase/docs) |
| pipe a \| b | `x | y` | 3 | &copy; 2026 |
| long cell content stays on one row to exercise column overflow and truncation | short | 7 | |

| Name | Note | Count |
| --- | --- | ---: |
| alpha | present | 12 |
| beta |  | 0 |
| gamma | missing value edge |  |

## Links, Anchors, Images, and Autolinks

Link demos below use only safe `example.invalid` hosts or internal anchors.

- [Docs](https://example.invalid/showcase/docs) — safe external link.
- [Quick Start](#samples-quick-start), [Tables](#tables), and
  [Back to top](#trich-markdown-showcase) — internal anchors.
- Autolinks: <https://example.invalid/autolink> and
  <samples@example.invalid>, plus a bare URL
  https://example.invalid/bare-url.
- Image alt text: ![Sample diagram alt text](https://example.invalid/diagram.png)
- Missing relative target: [missing relative target](missing-sample.md) is
  highlighted and fails safely when opened.

Edge: reference-style link syntax is not resolved by this viewer, so
`[reference style][ref]` and its definition line render as literal text rather
than as a link.

## HTML, Math, and Edge Notes

Raw inline HTML <span>stays literal</span> and is never executed.

<div>
HTML block content renders literally as muted source text.
</div>

Math runs render with the math style: inline \(a^2 + b^2 = c^2\) and display:

$$
\int_0^1 x^2 \, dx = \frac{1}{3}
$$

Some long code lines intentionally overflow horizontally rather than wrap:
```sh
printf '%s\n' "this-is-a-deliberately-long-code-line-used-to-check-horizontal-scroll-and-truncation-in-code-blocks-without-wrapping"
```

---

### Supported Showcase Summary

- Headings: ATX H1-H6, setext H1/H2, heading anchors, and scaled rows.
- Inline: emphasis, strong, bold-italic, strike, code spans, escapes, and
  entities.
- Blocks: paragraphs, soft/hard breaks, nested lists, tasks, ordered starts,
  nested quotes, horizontal rules, fenced highlighted code, indented code,
  aligned tables, and safe literal HTML blocks.
- Links: inline external, internal anchors, URL/email autolinks, bare URLs,
  images as alt text, and safely reported missing relative targets.
- Boundaries: reference-style links and raw HTML render as literal text;
  display math uses `$$...$$` or `\[...\]` and inline math uses `\(...\)`.
