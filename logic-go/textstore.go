package logic

import "strings"

// textStore is a compact piece table for large editable buffers. The initial
// content is referenced directly from the immutable buffer string; edits append
// replacement bytes to add and update a small ordered piece list. Repeated
// typing at the same offset merges adjacent add pieces, so a burst stays O(1)
// pieces and never copies the whole buffer on every keystroke.
type textStore struct {
	orig   string
	add    []byte
	pieces []textPiece
	length int
}

type textPiece struct {
	source uint8 // 0 = orig, 1 = add
	start  int
	length int
}

type textStoreSnapshot struct {
	orig   string
	add    []byte
	pieces []textPiece
	length int
}

func newTextStore(text string) *textStore {
	ts := &textStore{orig: text, length: len(text)}
	if len(text) > 0 {
		ts.pieces = []textPiece{{source: 0, start: 0, length: len(text)}}
	}
	return ts
}

func (ts *textStore) snapshot() *textStoreSnapshot {
	if ts == nil {
		return nil
	}
	return &textStoreSnapshot{
		orig:   ts.orig,
		add:    ts.add,
		pieces: append([]textPiece(nil), ts.pieces...),
		length: ts.length,
	}
}

func (ts *textStore) restoreSnapshot(snap *textStoreSnapshot) *textStore {
	if snap == nil {
		return nil
	}
	return &textStore{
		orig:   snap.orig,
		add:    snap.add[:len(snap.add):len(snap.add)],
		pieces: append([]textPiece(nil), snap.pieces...),
		length: snap.length,
	}
}

func (ts *textStore) String() string {
	if ts == nil {
		return ""
	}
	if ts.length == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(ts.length)
	for _, p := range ts.pieces {
		if p.length <= 0 {
			continue
		}
		if p.source == 0 {
			b.WriteString(ts.orig[p.start : p.start+p.length])
		} else {
			b.Write(ts.add[p.start : p.start+p.length])
		}
	}
	return b.String()
}

func (ts *textStore) ByteAt(pos int) byte {
	if ts == nil || pos < 0 || pos >= ts.length {
		return 0
	}
	off := 0
	for _, p := range ts.pieces {
		if pos < off+p.length {
			if p.source == 0 {
				return ts.orig[p.start+pos-off]
			}
			return ts.add[p.start+pos-off]
		}
		off += p.length
	}
	return 0
}

// Slice returns logical bytes [start,end) without materializing the whole text.
func (ts *textStore) Slice(start, end int) string {
	if ts == nil || start >= end || end <= 0 || start >= ts.length {
		return ""
	}
	if start < 0 {
		start = 0
	}
	if end > ts.length {
		end = ts.length
	}
	if start >= end {
		return ""
	}
	// Fast path: range lies within one piece (common for line slices).
	off := 0
	for _, p := range ts.pieces {
		pStart := off
		pEnd := off + p.length
		off = pEnd
		if end <= pStart || start >= pEnd {
			continue
		}
		if start >= pStart && end <= pEnd {
			from := p.start + (start - pStart)
			n := end - start
			if p.source == 0 {
				return ts.orig[from : from+n]
			}
			return string(ts.add[from : from+n])
		}
		break
	}
	var b strings.Builder
	b.Grow(end - start)
	off = 0
	for _, p := range ts.pieces {
		pStart := off
		pEnd := off + p.length
		off = pEnd
		if end <= pStart || start >= pEnd {
			continue
		}
		lo := start
		if lo < pStart {
			lo = pStart
		}
		hi := end
		if hi > pEnd {
			hi = pEnd
		}
		from := p.start + (lo - pStart)
		n := hi - lo
		if p.source == 0 {
			b.WriteString(ts.orig[from : from+n])
		} else {
			b.Write(ts.add[from : from+n])
		}
		if hi >= end {
			break
		}
	}
	return b.String()
}

func (ts *textStore) mergePieces(out []textPiece) []textPiece {
	if len(out) == 0 {
		return out
	}
	keep := out[:1]
	for _, p := range out[1:] {
		if p.length <= 0 {
			continue
		}
		last := &keep[len(keep)-1]
		if last.source == p.source && last.start+last.length == p.start {
			last.length += p.length
			continue
		}
		keep = append(keep, p)
	}
	return keep
}

// Replace applies one logical replacement via piece edits; replacement bytes
// are appended once to add and adjacent pieces are merged.
func (ts *textStore) Replace(start, end int, repl string) {
	if ts == nil {
		return
	}
	if start < 0 {
		start = 0
	}
	if start > ts.length {
		start = ts.length
	}
	if end < start {
		end = start
	}
	if end > ts.length {
		end = ts.length
	}
	addStart := len(ts.add)
	if len(repl) > 0 {
		ts.add = append(ts.add, repl...)
	}
	out := make([]textPiece, 0, len(ts.pieces)+2)
	off := 0
	inserted := false
	for _, p := range ts.pieces {
		pStart := off
		pEnd := off + p.length
		off = pEnd
		if p.length <= 0 {
			continue
		}
		if pEnd <= start {
			out = append(out, p)
			continue
		}
		if pStart >= end {
			if !inserted {
				if len(repl) > 0 {
					out = append(out, textPiece{source: 1, start: addStart, length: len(repl)})
				}
				inserted = true
			}
			out = append(out, p)
			continue
		}
		// Overlapping piece: keep prefix before start, insert once, keep suffix.
		if pStart < start {
			out = append(out, textPiece{source: p.source, start: p.start, length: start - pStart})
		}
		if !inserted {
			if len(repl) > 0 {
				out = append(out, textPiece{source: 1, start: addStart, length: len(repl)})
			}
			inserted = true
		}
		if pEnd > end {
			skip := end - pStart
			out = append(out, textPiece{source: p.source, start: p.start + skip, length: p.length - skip})
		}
	}
	if !inserted && len(repl) > 0 {
		out = append(out, textPiece{source: 1, start: addStart, length: len(repl)})
	}
	ts.pieces = ts.mergePieces(out)
	ts.length += len(repl) - (end - start)
}

/* Buffer views over textStore (string fast path for small/unconverted buffers). */

const textStoreThreshold = 64 << 10

func (b *Buffer) text() string {
	if b == nil {
		return ""
	}
	if b.store != nil {
		return b.store.String()
	}
	return b.Text
}

func (b *Buffer) textLen() int {
	if b == nil {
		return 0
	}
	if b.store != nil {
		return b.store.length
	}
	return len(b.Text)
}

func (b *Buffer) textSlice(start, end int) string {
	if b == nil {
		return ""
	}
	if b.store != nil {
		return b.store.Slice(start, end)
	}
	if start < 0 {
		start = 0
	}
	if end > len(b.Text) {
		end = len(b.Text)
	}
	if end < start {
		end = start
	}
	if start > len(b.Text) {
		start = len(b.Text)
	}
	return b.Text[start:end]
}

func (b *Buffer) textByte(pos int) byte {
	if b == nil {
		return 0
	}
	if b.store != nil {
		return b.store.ByteAt(pos)
	}
	if pos < 0 || pos >= len(b.Text) {
		return 0
	}
	return b.Text[pos]
}

func (b *Buffer) canUseTextStore() bool {
	if b == nil {
		return false
	}
	return b.store != nil || len(b.Text) >= textStoreThreshold
}

// ensureTextStore starts piece-table storage for a large buffer without copying
// its initial text (orig references the immutable string directly).
func (b *Buffer) ensureTextStore() *textStore {
	if b.store == nil {
		b.store = newTextStore(b.Text)
	}
	return b.store
}

// replaceTextRangeStore mutates the fast piece-table path for large service
// edits. Callers that need canonical old/new text diffs use replaceTextRange.
func (b *Buffer) replaceTextRangeStore(start, end int, repl string) {
	length := b.textLen()
	if start < 0 {
		start = 0
	}
	if start > length {
		start = length
	}
	if end < start {
		end = start
	}
	if end > length {
		end = length
	}
	if end > start && end-start == len(repl) && b.textSlice(start, end) == repl {
		return
	}
	if start == end && repl == "" {
		return
	}
	line, _ := lineOffsetIn(b.ensureLineStarts(), start)
	b.updateLineStartsForReplace("", start, end, repl)
	b.ensureTextStore().Replace(start, end, repl)
	b.invalidatePointCache()
	b.textGen++
	if b.textGen < 1 {
		b.textGen = 1
	}
	b.lastEditLine = line
}

// prevRunePos/nextRunePos operate on the logical bytes without materializing a
// piece-table buffer; identical semantics to utf8PrevPos/utf8NextPos.
func (b *Buffer) prevRunePos(pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos > b.textLen() {
		pos = b.textLen()
	}
	pos--
	if b.store == nil {
		for pos > 0 && (b.Text[pos]&0xc0) == 0x80 {
			pos--
		}
		return pos
	}
	for pos > 0 && (b.store.ByteAt(pos)&0xc0) == 0x80 {
		pos--
	}
	return pos
}

func (b *Buffer) nextRunePos(pos int) int {
	length := b.textLen()
	if pos >= length {
		return length
	}
	pos++
	if b.store == nil {
		for pos < length && (b.Text[pos]&0xc0) == 0x80 {
			pos++
		}
		return pos
	}
	for pos < length && (b.store.ByteAt(pos)&0xc0) == 0x80 {
		pos++
	}
	return pos
}
