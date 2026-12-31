package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func editBenchText(lines int) string {
	line := strings.Repeat("abcdefghijklmnopqrstuvwxyz0123456789 ", 2) + "\n"
	return strings.Repeat(line, lines)
}

func intBenchStr(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func editBenchCore(lines int) *SliceCore {
	text := editBenchText(lines)
	core := sliceNew("/tmp")
	b := createBuffer(core, "big.txt", text)
	core.Current = 0
	b.Point = len(text) / 2
	return core
}

func BenchmarkEditTypeLargeFile(b *testing.B) {
	for _, lines := range []int{200, 5000, 20000} {
		b.Run("lines_"+intBenchStr(lines), func(b *testing.B) {
			core := editBenchCore(lines)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var res SliceResult
				insertTextCore(core, "x", &res)
			}
		})
	}
}

type benchDiscardIO struct{}

func (benchDiscardIO) writeResponse([]byte) error { return nil }
func (benchDiscardIO) writeEvent([]byte) error    { return nil }

func BenchmarkServiceTypeLargeFile(b *testing.B) {
	for _, lines := range []int{200, 20000} {
		b.Run("lines_"+intBenchStr(lines), func(b *testing.B) {
			work := b.TempDir()
			path := filepath.Join(work, "big.txt")
			text := editBenchText(lines)
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				b.Fatal(err)
			}
			svc := newContextService(sliceNew(work), benchDiscardIO{}, "ctx-bench", "edit", 8)
			svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","capabilities":["view-window-v1","view-only-events"]}`)
			svc.handleLine(`{"v":1,"id":"o","op":"open-file","path":"big.txt"}`)
			line := (lines / 2) + 1
			svc.handleLine(`{"v":1,"id":"p","op":"apply","event":["command","goto-line",` + intBenchStr(line) + `]}`)
			b.ResetTimer()
			seq := svc.seq
			for i := 0; i < b.N; i++ {
				line := `{"v":1,"id":"t","op":"apply","event":["type","x"],"base_seq":` + intBenchStr(seq) + `,"source":"window","actor":"window"}`
				svc.handleLine(line)
				seq = svc.seq
			}
		})
	}
}

func BenchmarkServiceTypeDeltaLargeFile(b *testing.B) {
	for _, lines := range []int{200, 20000} {
		b.Run("lines_"+intBenchStr(lines), func(b *testing.B) {
			work := b.TempDir()
			path := filepath.Join(work, "big.txt")
			text := editBenchText(lines)
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				b.Fatal(err)
			}
			svc := newContextService(sliceNew(work), benchDiscardIO{}, "ctx-bench-delta", "edit", 8)
			svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","capabilities":["view-window-v1","view-only-events","view-deltas-v1"]}`)
			svc.handleLine(`{"v":1,"id":"o","op":"open-file","path":"big.txt"}`)
			line := (lines / 2) + 1
			svc.handleLine(`{"v":1,"id":"p","op":"apply","event":["command","goto-line",` + intBenchStr(line) + `]}`)
			b.ResetTimer()
			seq := svc.seq
			for i := 0; i < b.N; i++ {
				line := `{"v":1,"id":"t","op":"apply","event":["type","x"],"base_seq":` + intBenchStr(seq) + `,"source":"window","actor":"window"}`
				svc.handleLine(line)
				seq = svc.seq
			}
		})
	}
}

func TestPointColumnCacheAfterInsertAndDelete(t *testing.T) {
	core := sliceNew("/tmp")
	b := createBuffer(core, "cache.txt", "alpha\nbeta gamma\n")
	core.Current = 0
	b.Point = 3
	if line, col := b.pointLineCol(b.Point); line != 0 || col != 3 {
		t.Fatalf("initial pointLineCol=%d,%d", line, col)
	}
	var res SliceResult
	if !insertTextCore(core, "XY", &res) {
		t.Fatal("insert failed")
	}
	if line, col := b.pointLineCol(b.Point); line != 0 || col != 5 {
		t.Fatalf("cached insert pointLineCol=%d,%d", line, col)
	}
	// Invalidate cache and compare against a fresh line scan.
	b.invalidatePointCache()
	if line, col := b.pointLineCol(b.Point); line != 0 || col != 5 {
		t.Fatalf("fresh insert pointLineCol=%d,%d", line, col)
	}
	res = SliceResult{}
	deleteBackward(core, &res)
	if line, col := b.pointLineCol(b.Point); line != 0 || col != 4 {
		t.Fatalf("cached backspace pointLineCol=%d,%d", line, col)
	}
	res = SliceResult{}
	if !insertTextCore(core, "\n", &res) {
		t.Fatal("newline insert failed")
	}
	if line, col := b.pointLineCol(b.Point); line != 1 || col != 0 {
		t.Fatalf("newline pointLineCol=%d,%d", line, col)
	}
	// Unicode insertion advances by runes, not bytes.
	b.Point = 0
	b.invalidatePointCache()
	b.pointLineCol(0)
	res = SliceResult{}
	if !insertTextCore(core, "é", &res) {
		t.Fatal("unicode insert failed")
	}
	if line, col := b.pointLineCol(b.Point); line != 0 || col != 1 {
		t.Fatalf("unicode cached pointLineCol=%d,%d", line, col)
	}
}

func TestJSONStringEncodedLenASCIIFastPathMatchesSlow(t *testing.T) {
	cases := []string{
		"", "plain ascii text", `quote " and \\ slash`,
		"tab\tnl\nctrl\x01", "unicode é 漢字", "line\u2028sep",
		"invalid \xff byte",
	}
	slow := func(s string) int {
		n := 2
		for i := 0; i < len(s); {
			c := s[i]
			if c < 128 {
				switch c {
				case '"', '\\', '\b', '\f', '\n', '\r', '\t':
					n += 2
				default:
					if c < 0x20 {
						n += 6
					} else {
						n++
					}
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == '\uFFFD' && size == 1 {
				n += 6
				i++
				continue
			}
			if r == '\u2028' || r == '\u2029' {
				n += 6
			} else {
				n += size
			}
			i += size
		}
		return n
	}
	for _, s := range cases {
		if got, want := jsonStringEncodedLen(s), slow(s); got != want {
			t.Fatalf("jsonStringEncodedLen(%q)=%d want %d", s, got, want)
		}
	}
}
