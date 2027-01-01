#!/bin/sh
# weight: 4500 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 142. Todo 076 native rendered Markdown viewer under headless Weston:
# Enter on markdown renders a read-only styled Rich view, e edits source and
# saves, rich/view command renders editable buffer, read-only keys/undo/save
# no-op, link/anchor activation (external argv-only xdg-open, relative markdown
# render, editable target, safe escape/missing errors), multi-view split/tab/
# close/restore, binary/oversized/unclosed-fence fallback, theme/scale/PPM,
# samples Dir flow (expanded bundled markdown.md showcase coverage/counts),
# and secret/token/path-free logs.
M_TOP="$TMP/markdown"
M_RUNTIME="$M_TOP/runtime"
M_WORK="$M_TOP/work"
M_STEPS="$M_TOP/steps"
M_FAKEBIN="$M_TOP/bin"
M_XDG_LOG="$M_TOP/xdg-open.log"
M_SAMPLES="$M_TOP/samples-src"
M_SOCK="$M_RUNTIME/context.sock"
M_TOKEN="$M_RUNTIME/token"
M_SECRET="MARKDOWN_SECRET_076"
mkdir -p "$M_RUNTIME" "$M_WORK/docs" "$M_WORK/samples" "$M_STEPS" \
  "$M_FAKEBIN" "$M_SAMPLES"
chmod 700 "$M_RUNTIME"
cp "$ROOT/samples/markdown.md" "$M_SAMPLES/markdown.md"
cp "$ROOT/samples/go.go" "$M_SAMPLES/go.go"

cat >"$M_FAKEBIN/xdg-open" <<'SH'
#!/bin/sh
printf '%s' "$1" >"$MARKDOWN_XDG_LOG"
exit 0
SH
chmod +x "$M_FAKEBIN/xdg-open"

cat >"$M_WORK/docs/sample.md" <<EOF
# Sample Document

A **bold** _italic_ ~~strike~~ and \`inline code\` paragraph with a
soft break and a [link](https://example.invalid/docs).

## Section Two

- one
- [x] task done
  - nested
- [ ] task todo

> quoted body

\`\`\`go
package main

func main() {
    println("$M_SECRET")
}
\`\`\`

| Name | Count |
| :--- | ---: |
| a | 10 |
| b | 2 |

---

Escaped \\*literal\\* &amp; &#65; and <script>raw()</script> are safe and literal.
Seed line: $M_SECRET
EOF

cat >"$M_WORK/docs/other.md" <<'EOF'
# Other Document

Other rendered markdown body.
EOF

cat >"$M_WORK/docs/links.md" <<'EOF'
# Links

[Anchor](#section-two) [External](https://example.invalid/x?q=1&z=2) [Other](other.md) [Plain](plain.txt) [Escape](../../escape.md) [Missing](missing.md)

## Section Two

EOF
i=1
while [ "$i" -le 28 ]; do
  printf 'filler line %02d\n\n' "$i" >>"$M_WORK/docs/links.md"
  i=$((i + 1))
done
printf 'end marker\n' >>"$M_WORK/docs/links.md"

printf 'plain editable body\n' >"$M_WORK/docs/plain.txt"
printf '# Unclosed\n\n```go\nopen fence never closes\n[bad link(\n' >"$M_WORK/docs/bad.md"
python3 - "$M_WORK/docs/binary.md" <<'PY'
import sys
open(sys.argv[1], 'wb').write(b'a\x00b\x00secret-binary\n')
PY
python3 - "$M_WORK/docs/large.md" <<'PY'
import sys
with open(sys.argv[1], 'w') as f:
    for i in range(9000):
        f.write("large markdown line %05d with padding text\n" % i)
PY
cat >"$M_WORK/docs/click.md" <<'EOF'
# Click Test

Click [Target](#section-two) here

## Section Two

EOF
i=1
while [ "$i" -le 30 ]; do
  printf 'click filler %02d\n\n' "$i" >>"$M_WORK/docs/click.md"
  i=$((i + 1))
done
cat >"$M_WORK/docs/wide.md" <<'EOF'
# Wide Table

| FirstColumnIdentifier | SecondColumnIdentifier | ThirdColumnIdentifier | FourthColumnIdentifier | FifthColumnIdentifier | SixthColumnIdentifier |
| --- | --- | --- | --- | --- | --- |
| alphaIdentifierBeta | betaIdentifierGamma | gammaIdentifierDelta | deltaIdentifierEpsilon | epsilonIdentifierZeta | zetaIdentifierEta |
EOF

start_m_service() {
  "$GO_WRAPPER" --service socket --runtime-dir "$M_RUNTIME" \
    --work "$M_WORK" --context-id "ctx-host-markdown" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 \
    >"$M_TOP/svc.out" 2>"$M_TOP/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: markdown service exited early" >&2
      cat "$M_TOP/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M_SOCK" ] || {
    echo "test: markdown service socket did not appear" >&2
    cat "$M_TOP/svc.err" >&2 || true
    exit 1
  }
}

stop_m_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_m_host() {
  name=$1
  script=$2
  allow_reject=${3:-0}
  shift 3 || true
  mkdir -p "$M_STEPS/$name"
  set +e
  MARKDOWN_XDG_LOG="$M_XDG_LOG" PATH="$M_FAKEBIN:$PATH" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M_WAYLAND_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" --socket "$M_SOCK" --token-file "$M_TOKEN" \
    --role edit --work "$M_WORK" --samples-dir "$M_SAMPLES" \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$M_STEPS/$name" --ppm "$M_TOP/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$M_TOP/$name.out" 2>"$M_TOP/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: markdown host $name exited $rc" >&2
    cat "$M_TOP/$name.out" "$M_TOP/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M_TOP/$name.err" || {
    echo "test: markdown host $name missing ready stage" >&2
    cat "$M_TOP/$name.err" >&2 || true
    exit 1
  }
  if [ "$allow_reject" != 1 ] && grep -q 'script_step .*response_ok=0' "$M_TOP/$name.out"; then
    echo "test: markdown host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M_TOP/$name.out" >&2 || true
    exit 1
  fi
  if [ "$allow_reject" != 1 ] && grep -q '^info service_response .*ok=0' "$M_TOP/$name.out"; then
    echo "test: markdown host $name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$M_TOP/$name.out" >&2 || true
    exit 1
  fi
}

start_m_service

# ---------- A. samples Dir Enter -> rendered markdown -> e edit/save ----------
cat >"$M_TOP/script-samples.txt" <<SCRIPT
open-file docs/plain.txt 1 1
samples open
samples status
dir select 1
key Enter
markdown status
key r
markdown status
key Tab
key Shift-Tab
key e
markdown status
key Home
text EDITED_
key C-x C-s
rich
markdown status
key C-x C-j
samples status
SCRIPT
run_m_host samples "$M_TOP/script-samples.txt" 0 --theme dark

node - "$M_TOP/samples.out" "$M_SAMPLES/markdown.md" "$M_SECRET" \
  "$ROOT/samples/markdown.md" <<'NODE'
const Fs = require('fs')
const [ outFile, sampleFile, secret, sampleSrc ] = process.argv.slice(2)
const text = Fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: markdown samples ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const sampleAbs = Fs.realpathSync(sampleFile)
const samplesDir = require('path').dirname(sampleAbs)
const statusRe = new RegExp('^info host_markdown_status active=1 view=view-\\d+ status=ok reason= lines=(\\d+) links=(\\d+) anchors=(\\d+) scaled_lines=(\\d+) code_blocks=(\\d+) link_index=-?\\d+ truncated=0 path="' + esc(sampleAbs) + '"')
const statuses = lines.map(l => {
  const m = l.match(statusRe)
  return m ? {
    lines: Number(m[1]), links: Number(m[2]), anchors: Number(m[3]),
    scaled: Number(m[4]), code: Number(m[5]),
  } : null
}).filter(Boolean)
const original = statuses.find(s => s.anchors === 18)
if (!original || original.links !== 9 || original.scaled !== 18 || original.code !== 10) {
  fail('samples rendered status missing links=9 anchors=18 scaled_lines=18 code_blocks=10 (saw '
    + JSON.stringify(lines.filter(l => l.includes('host_markdown_status'))) + ')')
}
if (original.lines < 180) fail('expanded sample rendered too few lines: ' + original.lines)
if (!statuses.some(s => s.anchors === 17 && s.links === 9)) {
  fail('edited markdown rich status missing links=9 anchors=17 (saw ' + JSON.stringify(statuses) + ')')
}
if (!statuses.every(s => s.lines >= 150)) fail('rendered line count unexpectedly small: ' + JSON.stringify(statuses))
one(/^info script_step .* command=key Enter .* active_kind=markdown active_title="Rich: markdown\.md" /, 'samples Enter rendered markdown')
one(/^info script_step .* command=key r .* active_kind=markdown active_title="Rich: markdown\.md" /, 'samples r reloads rendered markdown')
one(new RegExp('^info script_step .* command=key e .* active_kind=editable active_title="' + esc(sampleAbs) + '" '), 'samples e opens editable source')
one(/^info script_step .* command=rich .* active_kind=markdown active_title="Rich: markdown\.md" /, 'samples rich re-renders editable')
one(new RegExp('^info script_step .* command=key C-x C-j .* active_kind=listing active_title="Dir ' + esc(samplesDir) + '" '), 'samples parent from markdown')
one(/^info host_markdown_link action=(next|prev) index=0 count=9 line=\d+ /, 'samples keyboard link select')
const edited = Fs.readFileSync(sampleFile, 'utf8')
if (!edited.startsWith('EDITED_'))
  fail('samples e edit/save did not update source file')
if (edited.includes(secret) || text.includes(secret) || text.includes('println("MARKDOWN_SECRET_076")'))
  fail('markdown source/content leaked into host logs')
// Source showcase coverage: the bundled sample stays a bounded, practical
// reference covering every supported Rich viewer construct with safe URLs.
const src = Fs.readFileSync(sampleSrc, 'utf8')
const srcLines = src.split('\n')
if (srcLines.length < 100 || srcLines.length > 400)
  fail('markdown.md showcase line count out of bounds: ' + srcLines.length)
for (const [desc, re] of [
  ['H1 heading', /^# /m], ['H2 heading', /^## /m], ['H3 heading', /^### /m],
  ['H4 heading', /^#### /m], ['H5 heading', /^##### /m], ['H6 heading', /^###### /m],
  ['setext H1', /^Setext Heading Level One\n=+/m], ['setext H2', /^Setext Level Two\n-+/m],
  ['bold italic', /\*\*\*bold italic\*\*\*/], ['strikethrough', /~~strikethrough~~/],
  ['unchecked task', /- \[ \] /], ['checked task', /- \[x\] /],
  ['nested quote', /^> > /m], ['indented code', /^    indented code/m],
  ['go fence', /^```go$/m], ['css fence', /^```css$/m],
  ['javascript fence', /^```javascript$/m], ['json fence', /^```json$/m],
  ['python fence', /^```python$/m], ['sh fence', /^```sh$/m],
  ['diff fence', /^```diff$/m],
  ['aligned table delimiter', /\| :--- \| :---: \| ---: \| --- \|/],
  ['escaped table pipe', /\\\|/],
  ['inline anchor link', /\(#samples-quick-start\)/],
  ['url autolink', /<https:\/\/example\.invalid\/autolink>/],
  ['email autolink', /<samples@example\.invalid>/],
  ['image alt text', /!\[Sample diagram alt text\]/],
  ['missing relative link', /\(missing-sample\.md\)/],
  ['math', /\\\(a\^2 \+ b\^2 = c\^2\\\)/],
  ['display math', /\$\$/],
  ['unicode', /日本語/], ['emoji', /🌱/],
  ['inline html', /<span>stays literal<\/span>/],
  ['html block', /^<div>$/m],
  ['escaped punctuation', /\\\*not italic\\\*/],
]) {
  if (!re.test(src)) fail('markdown.md showcase missing ' + desc)
}
if (!srcLines.some(l => l.length > 120)) fail('markdown.md missing long line coverage')
const urls = src.match(/https?:\/\/[^\s)>"']+/g) || []
if (urls.length < 5) fail('markdown.md expected multiple safe example.invalid URLs')
for (const u of urls) {
  if (!u.startsWith('https://example.invalid/'))
    fail('markdown.md URL outside example.invalid: ' + u)
}
console.log('  samples Dir Enter/r/rich/e/save/parent + expanded showcase assertions PASS')
NODE
check_ppm_ink "$M_TOP/samples.ppm" 800 400 120

# ---------- B. docs links/anchors/external/relative + read-only no-op + light/scale ----------
rm -f "$M_XDG_LOG"
cat >"$M_TOP/script-links.txt" <<SCRIPT
open-markdown $M_WORK/docs/links.md
markdown status
key x
text Y
key C-x u
key C-x C-s
markdown status
call markdown-link 0
markdown status
call markdown-link 1
call markdown-link 2
markdown status
command run history back
call markdown-link 3
markdown status
command run history back
cmd markdown status
SCRIPT
# 'call'/'cmd' are not script verbs; replace with real markdown-link/command lines.
cat >"$M_TOP/script-links.txt" <<SCRIPT
open-markdown $M_WORK/docs/links.md
markdown status
key x
text Y
key C-x u
key C-x C-s
markdown status
markdown-link 0
markdown status
markdown-link 1
markdown-link 2
markdown status
command run history back
markdown-link 3
markdown status
command run history back
markdown status
SCRIPT
run_m_host links "$M_TOP/script-links.txt" 0 --theme light
check_ppm_ink "$M_TOP/links.ppm" 800 400 120

node - "$M_TOP/links.out" "$M_XDG_LOG" "$M_SECRET" <<'NODE'
const Fs = require('fs')
const [ outFile, xdgFile, secret ] = process.argv.slice(2)
const text = Fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: markdown links ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
function count(re) { return lines.filter(l => re.test(l)).length }
one(/^info host_markdown_status active=1 view=view-\d+ status=ok reason= lines=\d+ links=6 anchors=2 scaled_lines=2 /, 'links status')
one(/^info host_markdown_link action=open index=0 count=6 kind=anchor .* ok=1 response_ok=1 /, 'anchor link open')
one(/^info script_step .* command=markdown-link 0 .* active_kind=markdown /, 'anchor no view change')
one(/^info host_markdown_link action=external scheme=https ok=1 reason= /, 'external safe launch log')
if (!Fs.existsSync(xdgFile) || Fs.readFileSync(xdgFile, 'utf8') !== 'https://example.invalid/x?q=1&z=2')
  fail('xdg-open did not receive exact argv URL')
one(/^info host_markdown_link action=open index=2 count=6 kind=file .* ok=1 response_ok=1 /, 'relative markdown link open')
one(/^info script_step .* command=markdown-link 2 .* active_kind=markdown active_title="Rich: other\.md" /, 'relative markdown rendered')
one(/^info script_step .* command=markdown-link 3 .* active_kind=editable active_title="[^"]*docs\/plain\.txt" /, 'editable file link open')
if (!lines.some(l => l.includes('active_kind=markdown active_title="Rich: links.md"') && l.includes('command=command run history back')))
  fail('history back did not return to links markdown')
if (count(/^info script_step .* active_kind=markdown active_title="Rich: links\.md"/) < 3)
  fail('read-only typing/undo/save changed view')
if (lines.some(l => /window_request .*op=(apply|save) /.test(l) && l.includes('docs/links.md')))
  fail('read-only markdown sent apply/save mutation')
if (!/^info redraw .* full=0 /m.test(text)) fail('expected partial redraw (full=0) on markdown frame')
if (text.includes(secret)) fail('secret leaked in markdown logs')
console.log('  markdown links/anchors/external/read-only PPM light+scale assertions PASS')
NODE

# ---------- C. multi-view split/close-buffer, fallbacks, wide overflow, dark PPM ----------
cat >"$M_TOP/script-multi.txt" <<SCRIPT
open-markdown $M_WORK/docs/sample.md
open-markdown $M_WORK/docs/other.md split horizontal
markdown status
command run pane next
open-markdown $M_WORK/docs/bad.md
markdown status
open-markdown $M_WORK/docs/binary.md
markdown status
open-markdown $M_WORK/docs/large.md
markdown status
open-markdown $M_WORK/docs/wide.md
markdown status
key C-x .
markdown status
command run close buffer
key Escape
markdown status
SCRIPT
run_m_host multi "$M_TOP/script-multi.txt" 0 --theme dark
check_ppm_ink "$M_TOP/multi.ppm" 800 400 120

node - "$M_TOP/multi.out" "$M_SECRET" <<'NODE'
const Fs = require('fs')
const [ outFile, secret ] = process.argv.slice(2)
const text = Fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: markdown multi ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info script_step .* command=open-markdown \S*docs\/other\.md split horizontal .* panes=2 .* active_kind=markdown active_title="Rich: other\.md" /, 'split markdown view')
one(/^info script_step .* command=command run pane next .* panes=2 .* active_kind=markdown /, 'pane next markdown')
one(/^info host_markdown_status active=1 view=view-\d+ status=ok .* links=.* anchors=/, 'bad/unclosed markdown renders')
one(/^info host_markdown_status active=1 view=view-\d+ status=fallback reason=binary_file .* path="[^"]*docs\/binary\.md"/, 'binary fallback')
one(/^info host_markdown_status active=1 view=view-\d+ status=fallback reason=too_large .*truncated=1 .*path="[^"]*docs\/large\.md"/, 'oversized fallback')
one(/^info script_step .* command=open-markdown \S*docs\/wide\.md .* active_kind=markdown active_title="Rich: wide\.md"/, 'wide table rendered')
one(/^info script_step .* command=key C-x . .* active_kind=markdown .* scroll_x=[1-9]/, 'wide markdown horizontal scroll')
if (/op=tab /.test(text)) fail('markdown multi sent removed area tab request')
if (/^info script_step .* command=command run (add|close) tab /m.test(text))
  fail('removed area tab command still dispatched')
if (text.includes('secret-binary') || text.includes('large markdown line 00001'))
  fail('fallback leaked raw source/binary content into logs')
if (text.includes(secret)) fail('secret leaked in multi logs')
console.log('  markdown multi/fallback/wide assertions PASS')
NODE

# ---------- D. error links: escape/missing/broken/malformed safe no-op ----------
cat >"$M_TOP/script-errors.txt" <<SCRIPT
open-markdown $M_WORK/docs/links.md
markdown-link 4
markdown-link 5
markdown-link 99
markdown status
SCRIPT
run_m_host errors "$M_TOP/script-errors.txt" 1 --theme dark
node - "$M_TOP/errors.out" <<'NODE'
const Fs = require('fs')
const [ outFile ] = process.argv.slice(2)
const text = Fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: markdown errors ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info service_response .*ok=0 .*code=link_escape/, 'escape link rejected')
one(/^info service_response .*ok=0 .*code=link_not_found/, 'missing link rejected')
one(/^info service_response .*ok=0 .*code=link_not_found/, 'bad link index rejected')
one(/^info host_markdown_link action=error reason=link_escape/, 'host safe error for escape')
one(/^info script_step .* command=markdown status .* active_kind=markdown active_title="Rich: links\.md"/, 'errors left rendered view intact')
if (/https:\/\/example\.invalid|\.\.\/\.\.\/escape\.md|missing\.md/.test(text.replace(/info service_markdown.*/g, '')))
  fail('link target path/href leaked in host logs')
console.log('  markdown link error safety assertions PASS')
NODE

# ---------- D1b. Dir e opens editable source, Dir Enter/v renders markdown ----------
cat >"$M_TOP/script-dire.txt" <<SCRIPT
open-dir .
dir sort name-asc
dir select 7
key v
markdown status
open-dir .
dir sort name-asc
dir select 7
key e
markdown status
key C-x C-j
dir sort name-asc
dir select 7
key Enter
markdown status
SCRIPT
run_m_host dire "$M_TOP/script-dire.txt" 0 --theme dark
node - "$M_TOP/dire.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: markdown dir-e ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info script_step .* command=key v .* active_kind=markdown active_title="Rich: sample\.md"/, 'Dir v rendered markdown')
one(/^info script_step .* command=key e .* active_kind=editable active_title="[^"]*docs\/sample\.md"/, 'Dir e editable')
one(/^info script_step .* command=key C-x C-j .* active_kind=listing active_title="Dir [^"]*docs"/, 'parent Dir from editable markdown')
one(/^info script_step .* command=key Enter .* active_kind=markdown active_title="Rich: sample\.md"/, 'Dir Enter rendered markdown')
if (lines.filter(l => /^info host_markdown_status active=1 view=view-\d+ status=ok .* path="[^"]*docs\/sample\.md"/.test(l)).length < 2)
  fail('Dir v/Enter markdown status missing')
console.log('  markdown Dir e/Enter/v assertions PASS')
NODE

# ---------- D2. commands/A-x/profile/describe-key and pointer link click ----------
cat >"$M_TOP/profile.json" <<'JSON'
{"schema":"trich-init/v1","profile":"MarkdownProfile","options":{},"commands":[],"bindings":[{"key":"C-c m","command":"rich"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$M_TOP/profile.json"
cat >"$M_TOP/script-commands.txt" <<SCRIPT
command list
open-markdown $M_WORK/docs/sample.md
describe-key open
describe-key key e
describe-key open
describe-key key Tab
describe-key open
describe-key key Enter
describe-key open
describe-key key r
describe-key open
describe-key key C-c A-r
describe-key close
key e
command run rich
markdown status
key e
key C-c m
markdown status
SCRIPT
run_m_host commands "$M_TOP/script-commands.txt" 0 --theme dark --profile-config "$M_TOP/profile.json"
node - "$M_TOP/commands.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: markdown commands ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info host_command_list .* name="rich" key="" contexts=service description="Render current Markdown buffer in read-only view" modes=editable$/, 'rich command listing')
one(/^info host_command_list .* name="view" key="" contexts=service description="Render current Markdown buffer in read-only view" modes=editable$/, 'view command listing')
one(/^info host_command_list .* name="markdown edit" key="e" contexts=service description="Edit Markdown source buffer" modes=markdown$/, 'markdown edit command listing')
one(/^info host_command_list .* name="markdown link next" key="Tab" contexts=service .* modes=markdown$/, 'markdown link next listing')
one(/^info host_command_list .* name="markdown link open" key="Enter" contexts=service .* modes=markdown$/, 'markdown link open listing')
one(/^info host_command_list .* name="revert buffer" key="C-c A-r" contexts=service description="Reload current buffer from disk" modes=editable$/, 'revert buffer legacy mode metadata')
one(/^info describe_key key="C-c A-r" command="revert buffer" .* mode=markdown found=1$/, 'revert buffer markdown surface')
one(/^info describe_key key="e" command="markdown edit" .* context="service" mode=markdown found=1$/, 'describe-key e on markdown')
one(/^info describe_key key="Tab" command="markdown link next" .* context="service" mode=markdown found=1$/, 'describe-key Tab on markdown')
one(/^info describe_key key="Enter" command="markdown link open" .* context="service" mode=markdown found=1$/, 'describe-key Enter on markdown')
one(/^info describe_key key="r" command="markdown reload" .* context="service" mode=markdown found=1$/, 'describe-key r on markdown')
one(/^info describe_key key="C-c A-r" command="revert buffer" .* context="service" mode=markdown found=1$/, 'describe-key C-c A-r on markdown')
one(/^info profile_binding key="C-c m" command="rich" source=key$/, 'profile binding rich')
one(/^info script_step .* command=command run rich .* active_kind=markdown active_title="Rich: sample\.md"/, 'A-x rich command renders')
one(/^info script_step .* command=key C-c m .* active_kind=markdown active_title="Rich: sample\.md"/, 'profile C-c m rich renders')
if (!lines.some(l => l.includes('command=key e') && l.includes('active_kind=editable')))
  fail('markdown e did not switch to editable before rich')
console.log('  markdown commands/A-x/profile/describe-key assertions PASS')
NODE

cat >"$M_TOP/probe.txt" <<SCRIPT
open-markdown $M_WORK/docs/click.md
markdown status
SCRIPT
run_m_host probe "$M_TOP/probe.txt" 0 --theme dark
M_WORK="$M_WORK" node - "$M_TOP/probe.out" "$M_TOP/script-click.txt" <<'NODE'
const Fs = require('fs')
const [ probeFile, scriptFile ] = process.argv.slice(2)
const text = Fs.readFileSync(probeFile, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('missing viewport geometry')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const top = Number(vp[6])
const margin = 0 * scale
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const active = panes.filter(x => x[7] === "1")
const p = active[active.length - 1] || panes[panes.length - 1]
if (!p) throw new Error('missing pane geometry')
const px = Number(p[1]), py = Number(p[2]), prows = Number(p[4]), vprows = Number(p[6])
const px0 = margin + Math.round(px * cell)
const contentRows = vprows > 0 ? vprows : prows
const contentY0 = top + (py + 1) * lineH
const textX0 = px0 + 4 * scale
if (contentRows < 4) throw new Error('unexpected content rows')
const line = 2
const linkCol = 7
const noopCol = 0
const xLink = (textX0 + (linkCol + 0.5) * cell) / scale
const xNoop = (textX0 + (noopCol + 0.5) * cell) / scale
const y = (contentY0 + (line + 0.5) * lineH) / scale
const f = n => n.toFixed(3)
Fs.writeFileSync(scriptFile, [
  'open-markdown ' + process.env.M_WORK + '/docs/click.md',
  'click-at ' + f(xNoop) + ' ' + f(y),
  'markdown status',
  'click-at ' + f(xLink) + ' ' + f(y),
  'markdown status',
].join('\n') + '\n')
NODE
run_m_host click "$M_TOP/script-click.txt" 0 --theme light
check_ppm_ink "$M_TOP/click.ppm" 800 400 120
node - "$M_TOP/click.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: markdown click ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info host_markdown_pointer action=noop source=pointer region=body reason=non_link line=2 /, 'pointer body noop')
one(/^info host_markdown_pointer action=select source=pointer region=link line=2 .* link_index=0 link_count=1/, 'pointer link select')
one(/^info host_markdown_link action=open index=0 count=1 kind=anchor .* ok=1 response_ok=1/, 'pointer anchor activation')
one(/^info service_pane .* scroll_y=[1-9]\d* /, 'anchor jump scrolled document')
one(/^info script_step .* command=click-at .* active_kind=markdown active_title="Rich: click\.md"/, 'pointer kept markdown view')
console.log('  markdown pointer link/body/anchor jump assertions PASS')
NODE

# ---------- scale=2 under a private headless Weston ----------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M_TOP/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M_TOP/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$M_TOP/weston-s2.log" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$M_TOP/weston-s2.log" >&2; exit 1; }
cat >"$M_TOP/script-scale.txt" <<SCRIPT
open-markdown $M_WORK/docs/sample.md
markdown status
SCRIPT
M_WAYLAND_DISPLAY=wayland-test-s2 run_m_host scale "$M_TOP/script-scale.txt" 0 --theme dark
grep -q '^info viewport .* scale=2 ' "$M_TOP/scale.out" || {
  echo "test: markdown scale=2 viewport missing" >&2
  grep '^info viewport ' "$M_TOP/scale.out" >&2 || true
  exit 1
}
grep -q '^info script_step .* command=open-markdown .* active_kind=markdown active_title="Rich: sample\.md"' "$M_TOP/scale.out" || {
  echo "test: markdown scale=2 render missing" >&2
  exit 1
}
node - "$M_TOP/scale.ppm" <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.argv[2])
let pos = 0
function tok() {
  while (pos < b.length && b[pos] <= 32) pos++
  const s = pos
  while (pos < b.length && b[pos] > 32) pos++
  return b.toString('ascii', s, pos)
}
if (tok() !== 'P6') throw new Error('scale PPM not P6')
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (w < 800 || h < 400 || max !== 255) throw new Error('scale PPM dimensions wrong ' + w + 'x' + h)
if (b.length <= pos + 100) throw new Error('scale PPM empty')
console.log('  markdown scale=2 PPM ' + w + 'x' + h + ' assertions PASS')
NODE
kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# ---------- E. restore file reopens/re-renders markdown, updated source, no content leak ----------
stop_m_service
M_RESTORE="$M_TOP/restore.json"
printf 'ORIGINAL_OTHER_BODY\n' >"$M_WORK/docs/other.md"
cat >"$M_WORK/docs/other.md" <<'EOF'
# Other Document

ORIGINAL_OTHER_BODY
EOF
cat >"$M_TOP/restore-mode.sh" <<SCRIPT
open-markdown $M_WORK/docs/sample.md
open-markdown $M_WORK/docs/other.md split vertical
command run restore-save
SCRIPT
# restart service with restore file enabled (same context id as first service)
rm -f "$M_RESTORE"
"$GO_WRAPPER" --service socket --runtime-dir "$M_RUNTIME" \
  --work "$M_WORK" --context-id "ctx-host-markdown" --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 0 --restore-file "$M_RESTORE" \
  >"$M_TOP/svc-restore1.out" 2>"$M_TOP/svc-restore1.err" &
SVC_PID=$!
i=0
while [ ! -S "$M_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$M_TOP/svc-restore1.err" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
cat >"$M_TOP/restore-build.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"markdown","action":"open","path":"docs/sample.md","replace":true,"base":"workspace"}}
{"op":"raw","request":{"op":"markdown","action":"open","path":"docs/other.md","replace":true,"open_in":"split","orientation":"vertical","base":"workspace"}}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$M_SOCK" --token-file "$M_TOKEN" --role command \
  --session ses_md_restore_build <"$M_TOP/restore-build.jsonl" \
  >"$M_TOP/restore-build.out" 2>"$M_TOP/restore-build.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: markdown restore save service exit $rc" >&2; cat "$M_TOP/svc-restore1.err" >&2; exit 1; }
[ -s "$M_RESTORE" ] || { echo "test: markdown restore file not written" >&2; cat "$M_TOP/restore-build.out" >&2 || true; exit 1; }
if grep -Fq "$M_SECRET" "$M_RESTORE"; then
  echo "test: markdown restore file leaked source content" >&2
  exit 1
fi
grep -q '"kind": "markdown"' "$M_RESTORE" || {
  echo "test: markdown view missing from restore file" >&2
  cat "$M_RESTORE" >&2 || true
  exit 1
}
# Change the source after restore-save; restored view must re-render disk content.
cat >"$M_WORK/docs/other.md" <<'EOF'
# Other Document

RESTORED_UPDATED_BODY
EOF
"$GO_WRAPPER" --service socket --runtime-dir "$M_RUNTIME" \
  --work "$M_WORK" --context-id "ctx-host-markdown" --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 0 --restore-file "$M_RESTORE" \
  >"$M_TOP/svc-restore2.out" 2>"$M_TOP/svc-restore2.err" &
SVC_PID=$!
i=0
while [ ! -S "$M_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$M_TOP/svc-restore2.err" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
cat >"$M_TOP/script-restore.txt" <<SCRIPT
markdown status
key r
markdown status
key e
key End
text RESTORED_
key C-x C-s
rich
markdown status
SCRIPT
run_m_host restored "$M_TOP/script-restore.txt" 0 --theme dark
node - "$M_TOP/restored.out" "$M_WORK/docs/other.md" <<'NODE'
const Fs = require('fs')
const [ outFile, otherFile ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: markdown restore ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info script_step .* command=markdown status .* active_kind=markdown active_title="Rich: other\.md"/, 'restored active markdown')
one(/^info host_markdown_status active=1 .* status=ok .* path="[^"]*docs\/other\.md"/, 'restored markdown status')
one(/^info script_step .* command=key e .* active_kind=editable active_title="[^"]*docs\/other\.md"/, 'restored markdown e edit')
one(/^info script_step .* command=rich .* active_kind=markdown active_title="Rich: other\.md"/, 'restored markdown rich')
if (!Fs.readFileSync(otherFile, 'utf8').includes('RESTORED_'))
  fail('restored markdown edit/save did not update source')
console.log('  markdown restore/re-render/edit assertions PASS')
NODE
stop_m_service
# restart base service for any trailing checks
start_m_service

# ---------- F. Todo 133 rendered Markdown modified-on-disk popup (additive
#             entry modified_on_disk contract; Reload clears; no write) ------
MP_DIR="$M_TOP/mdpopup"
MP_RT="$MP_DIR/runtime"
MP_SOCK="$MP_RT/context.sock"
MP_TOKEN="$MP_RT/token"
mkdir -p "$MP_RT"
chmod 700 "$MP_RT"
printf 'md-popup-token-165\n' >"$MP_TOKEN"
chmod 600 "$MP_TOKEN"
cat >"$MP_DIR/fake-service.mjs" <<'NODE'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, logFile ] = process.argv.slice(2)
let flagged = true
let revision = 1
let seq = 1
function view() {
  const lines = [ '# Popup Doc', '', 'Rendered body line', 'tail line' ]
  return {
    seq, size: { cols: 80, rows: 20 },
    buffer: { name: 'Rich: popup.md', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: lines, view_schema: 1,
    layout: {
      active_pane: 'pane-1', focus: 'view-1',
      tabs: [ { id: 'tab-1', view: 'view-1', title: 'Rich: popup.md', kind: 'markdown' } ],
      active_tab: 'tab-1', active_tab_index: 0,
      root: {
        kind: 'pane', id: 'pane-1', rect: { x: 0, y: 1, cols: 80, rows: 19 },
        view: 'view-1', scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: 19, first_line: 0 }
      }
    },
    views: [ {
      id: 'view-1', kind: 'markdown', surface: 'markdown', title: 'Rich: popup.md',
      editable: false, line_count: 4, content_revision: revision,
      lines, modified_on_disk: flagged,
      markdown: {
        source_path: 'popup.md', source_name: 'popup.md', status: 'ok',
        reason: '', read_only: true, revision, line_count: 4,
        line_scales: [ 1, 1, 1, 1 ], spans: [], links: [], anchors: [],
        headings: [], code_blocks: [],
      },
      cursor: { kind: 'line', line: 0, col: 0 },
      selection: { kind: 'none' }, scroll: { x: 0, y: 0 },
      viewport: { cols: 80, rows: 19, first_line: 0 },
      actions: [],
    } ],
    domain: { attention: [], sessions: [], files: [] },
  }
}
const log = Fs.createWriteStream(logFile, { flags: 'a' })
const server = Net.createServer((s) => {
  let buf = ''
  const respond = (obj) => { s.write(JSON.stringify(obj) + '\n') }
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n'); if (nl < 0) break
      const line = buf.slice(0, nl); buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      const req = JSON.parse(line)
      log.write(JSON.stringify({ op: req.op, action: req.action || '' }) + '\n')
      const base = { v: 1, id: req.id, type: 'response', ok: true }
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          respond({ ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        respond({ ...base, protocol: 'trich-context', protocol_version: 1,
          capabilities: [ 'hello', 'view', 'state', 'frame', 'subscribe' ], view_schema: 1 })
      } else if (req.op === 'view') {
        respond({ ...base, view: view() })
      } else if (req.op === 'subscribe') {
        respond({ ...base, subscriber: 'sub-0', seq })
      } else if (req.op === 'markdown' && (req.action === 'reload' || req.action === 'revert')) {
        flagged = false; revision++; seq++
        respond({ ...base, seq, action: req.action, view_id: 'view-1',
          path: 'popup.md', reverted: true, reloaded: true, changed: true,
          status: 'ok', reason: '', line_count: 4, truncated: false, view: view() })
      } else {
        respond({ ...base, seq })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => { server.close(); try { Fs.unlinkSync(sock) } catch {} process.exit(0) })
NODE
node "$MP_DIR/fake-service.mjs" "$MP_SOCK" "$MP_TOKEN" "$MP_DIR/svc.log" \
  >"$MP_DIR/svc.out" 2>"$MP_DIR/svc.err" &
MP_PID=$!
i=0
while [ ! -S "$MP_SOCK" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MP_SOCK" ] || { echo "test: markdown popup fake socket missing" >&2; cat "$MP_DIR/svc.err" >&2; exit 1; }
cat >"$MP_DIR/script.txt" <<'SCRIPT'
disk-popup status
disk-popup reload
disk-popup status
SCRIPT
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$MP_SOCK" --token-file "$MP_TOKEN" \
  --role edit --work "$M_WORK" --exit-after-ready --script "$MP_DIR/script.txt" \
  --ppm "$MP_DIR/final.ppm" --width 800 --height 400 --theme dark \
  >"$MP_DIR/host.out" 2>"$MP_DIR/host.err"
kill -TERM "$MP_PID" 2>/dev/null || true
wait "$MP_PID" 2>/dev/null || true
grep -q '^stage ready ' "$MP_DIR/host.err" || {
  echo "test: markdown popup host missing ready stage" >&2
  cat "$MP_DIR/host.out" "$MP_DIR/host.err" >&2 || true
  exit 1
}
grep -q '^info host_disk_popup event=show .*kind=markdown buffer="Rich: popup.md" .*text="Buffer modified on disk" .*buttons=2 btn0=revert label0="Revert" .*btn1=reload label1="Reload"' \
  "$MP_DIR/host.out" || {
  echo "test: markdown modified-on-disk popup show log missing" >&2
  grep 'host_disk_popup' "$MP_DIR/host.out" >&2 | head -6 || true
  exit 1
}
grep -q '^info host_markdown_action action=reload view=view-[0-9]* source=script ok=1 response_ok=1 code=' \
  "$MP_DIR/host.out" || {
  echo "test: markdown popup reload action missing" >&2
  grep -E 'host_markdown_action|host_disk_popup action' "$MP_DIR/host.out" >&2 || true
  exit 1
}
grep -q '^info host_disk_popup action=reload kind=markdown .*source=script ok=1 response_ok=1 prompt=0 .*result=reloaded' \
  "$MP_DIR/host.out" || {
  echo "test: markdown popup reload evidence missing" >&2
  grep 'host_disk_popup' "$MP_DIR/host.out" >&2 || true
  exit 1
}
grep -q '^info host_disk_popup event=hide .*kind=markdown .*reason=cleared' \
  "$MP_DIR/host.out" || {
  echo "test: markdown popup hide after reload missing" >&2
  exit 1
}
grep -q '^info host_disk_popup_status active=0 ' "$MP_DIR/host.out" || {
  echo "test: markdown popup status remained after reload" >&2
  exit 1
}
if grep -q 'window_request .*op=\(apply\|save\|save-as\) ' "$MP_DIR/host.out" \
   || grep -q '"op":"\(save\|save-as\)"' "$MP_DIR/svc.log"; then
  echo "test: markdown popup reload sent write request" >&2
  exit 1
fi
grep -q '"op":"markdown","action":"reload"' "$MP_DIR/svc.log" || {
  echo "test: markdown popup reload request missing at service" >&2
  cat "$MP_DIR/svc.log" >&2 || true
  exit 1
}
MP_DIR="$MP_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.MP_DIR
const out = Fs.readFileSync(dir + '/host.out', 'utf8').split('\n')
const show = out.find(l => l.startsWith('info host_disk_popup event=show '))
if (!show) { console.error('test: markdown popup show missing'); process.exit(1) }
const v = k => Number(show.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
const rx = v('x'), ry = v('y'), rw = v('w'), rh = v('h')
const b = Fs.readFileSync(dir + '/final.ppm')
let p = 0
function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
tok(); const w = Number(tok()), h = Number(tok()); tok(); p++
let fill = 0
for (let y = ry; y < ry + rh; y++)
  for (let x = rx; x < rx + rw; x++) {
    const i = p + (y * w + x) * 3
    if (b[i] === 132 && b[i + 1] === 47 && b[i + 2] === 50) fill++
  }
if (fill > 2) {
  console.error('test: markdown popup stale fill pixels after reload: ' + fill)
  process.exit(1)
}
console.log('  markdown popup Reload clears popup (fill pixels=' + fill + ')')
NODE

# ---------- E. token/path leak and capability token scan ----------
if grep -aFq "$(cat "$M_TOKEN")" "$M_TOP/svc.out" "$M_TOP/svc.err" \
  "$M_TOP"/*.out "$M_TOP"/*.err "$M_TOP"/*.ppm 2>/dev/null; then
  echo "test: markdown capability token leaked" >&2
  exit 1
fi
if grep -Fq '@samples' "$M_TOP/svc.out" "$M_TOP/svc.err" "$M_TOP"/*.out "$M_TOP"/*.err 2>/dev/null; then
  echo "test: markdown legacy @samples alias surfaced in logs" >&2
  exit 1
fi

echo "test: PASS markdown rendered viewer (samples Enter/e/rich, links/anchors, read-only, fallbacks, multi-view, PPM themes/scales) under Weston"
