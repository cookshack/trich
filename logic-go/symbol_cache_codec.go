package logic

import (
	"encoding/binary"
	"math"
)

// Compact binary codec for the non-columnar parts of one cached indexFile
// (symbols, references, imports, scopes). Cached hot metadata lives in SQLite
// columns so warm loads avoid JSON decoding of the whole entry.
const symbolCachePayloadVersion = byte(1)

func appendSymCacheUvarint(b []byte, v uint64) []byte {
	return binary.AppendUvarint(b, v)
}

func appendSymCacheVarint(b []byte, v int64) []byte {
	return binary.AppendVarint(b, v)
}

func appendSymCacheString(b []byte, s string) []byte {
	b = appendSymCacheUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func encodeSymbolCachePayload(f *indexFile) []byte {
	if f == nil {
		return []byte{symbolCachePayloadVersion}
	}
	b := make([]byte, 0, 64+len(f.Symbols)*24+len(f.Refs)*16+len(f.Imports)*12+len(f.Scopes)*12)
	b = append(b, symbolCachePayloadVersion)
	b = appendSymCacheUvarint(b, uint64(len(f.Symbols)))
	for i := range f.Symbols {
		s := &f.Symbols[i]
		b = appendSymCacheString(b, s.Name)
		b = appendSymCacheString(b, s.Kind)
		b = appendSymCacheString(b, s.Role)
		b = appendSymCacheString(b, s.Scope)
		b = appendSymCacheString(b, s.ScopeKind)
		b = appendSymCacheVarint(b, int64(s.Line))
		b = appendSymCacheVarint(b, int64(s.Col))
		b = appendSymCacheVarint(b, int64(s.EndLine))
		b = appendSymCacheVarint(b, int64(s.EndCol))
	}
	b = appendSymCacheUvarint(b, uint64(len(f.Refs)))
	for i := range f.Refs {
		r := &f.Refs[i]
		b = appendSymCacheString(b, r.Name)
		b = appendSymCacheVarint(b, int64(r.Line))
		b = appendSymCacheVarint(b, int64(r.Col))
		b = appendSymCacheVarint(b, int64(r.EndLine))
		b = appendSymCacheVarint(b, int64(r.EndCol))
		b = appendSymCacheString(b, r.Scope)
	}
	b = appendSymCacheUvarint(b, uint64(len(f.Imports)))
	for i := range f.Imports {
		imp := &f.Imports[i]
		b = appendSymCacheString(b, imp.Path)
		b = appendSymCacheString(b, imp.Kind)
		if imp.Angled {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	b = appendSymCacheUvarint(b, uint64(len(f.Scopes)))
	for i := range f.Scopes {
		sc := &f.Scopes[i]
		b = appendSymCacheString(b, sc.Name)
		b = appendSymCacheString(b, sc.Kind)
		b = appendSymCacheVarint(b, int64(sc.StartLine))
		b = appendSymCacheVarint(b, int64(sc.EndLine))
	}
	return b
}

type symCacheReader struct {
	b   string
	pos int
	ok  bool
}

// uvarint/varint decode directly from the immutable payload string without
// copying it into a []byte for encoding/binary.
func (r *symCacheReader) uvarint() uint64 {
	if !r.ok {
		return 0
	}
	b := r.b
	var x uint64
	var s uint
	for i := 0; i < 10; i++ {
		if r.pos+i >= len(b) {
			r.ok = false
			return 0
		}
		c := b[r.pos+i]
		if c < 0x80 {
			if i == 9 && c > 1 {
				r.ok = false
				return 0
			}
			r.pos += i + 1
			return x | uint64(c)<<s
		}
		if i == 9 {
			r.ok = false
			return 0
		}
		x |= uint64(c&0x7f) << s
		s += 7
	}
	r.ok = false
	return 0
}

func (r *symCacheReader) varint() int64 {
	u := r.uvarint()
	if !r.ok {
		return 0
	}
	x := int64(u >> 1)
	if u&1 != 0 {
		x = ^x
	}
	return x
}

func (r *symCacheReader) smallInt() int {
	v := r.varint()
	if !r.ok || v < 0 || v > math.MaxInt32 {
		r.ok = false
		return 0
	}
	return int(v)
}

func (r *symCacheReader) str() string {
	n := r.uvarint()
	if !r.ok || n > uint64(len(r.b)-r.pos) {
		r.ok = false
		return ""
	}
	s := r.b[r.pos : r.pos+int(n)]
	r.pos += int(n)
	return s
}

func (r *symCacheReader) count(max int) int {
	n := r.uvarint()
	if !r.ok || n > uint64(max) || n > uint64(len(r.b)-r.pos) {
		r.ok = false
		return 0
	}
	return int(n)
}

// decodeSymbolCachePayload decodes the compact payload into f's slice fields.
// Malformed/truncated payloads fail without assigning partial data.
func decodeSymbolCachePayload(payload []byte, f *indexFile) bool {
	return decodeSymbolCachePayloadText(string(payload), f)
}

func decodeSymbolCachePayloadText(payload string, f *indexFile) bool {
	if f == nil || len(payload) == 0 || payload[0] != symbolCachePayloadVersion {
		return false
	}
	r := &symCacheReader{b: payload, pos: 1, ok: true}
	ns := r.count(indexMaxFileSymbols)
	symbols := make([]indexSymbol, 0, ns)
	for i := 0; i < ns && r.ok; i++ {
		var s indexSymbol
		s.Name = r.str()
		s.Kind = r.str()
		s.Role = r.str()
		s.Scope = r.str()
		s.ScopeKind = r.str()
		s.Line = r.smallInt()
		s.Col = r.smallInt()
		s.EndLine = r.smallInt()
		s.EndCol = r.smallInt()
		symbols = append(symbols, s)
	}
	nr := r.count(indexMaxFileRefs)
	refs := make([]indexRef, 0, nr)
	for i := 0; i < nr && r.ok; i++ {
		var ref indexRef
		ref.Name = r.str()
		ref.Line = r.smallInt()
		ref.Col = r.smallInt()
		ref.EndLine = r.smallInt()
		ref.EndCol = r.smallInt()
		ref.Scope = r.str()
		refs = append(refs, ref)
	}
	ni := r.count(indexMaxFileImports)
	imports := make([]indexImport, 0, ni)
	for i := 0; i < ni && r.ok; i++ {
		if r.pos >= len(r.b) {
			r.ok = false
			break
		}
		var imp indexImport
		imp.Path = r.str()
		imp.Kind = r.str()
		if !r.ok || r.pos >= len(r.b) {
			r.ok = false
			break
		}
		angled := r.b[r.pos]
		r.pos++
		if angled > 1 {
			r.ok = false
			break
		}
		imp.Angled = angled == 1
		imports = append(imports, imp)
	}
	nsc := r.count(indexMaxFileScopes)
	scopes := make([]indexScope, 0, nsc)
	for i := 0; i < nsc && r.ok; i++ {
		var sc indexScope
		sc.Name = r.str()
		sc.Kind = r.str()
		sc.StartLine = r.smallInt()
		sc.EndLine = r.smallInt()
		scopes = append(scopes, sc)
	}
	if !r.ok || r.pos != len(r.b) {
		return false
	}
	f.Symbols = symbols
	f.Refs = refs
	f.Imports = imports
	f.Scopes = scopes
	return true
}
