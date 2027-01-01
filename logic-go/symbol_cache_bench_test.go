//go:build cgo

package logic

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func buildSymbolCacheFixture(b *testing.B, files, symbolsPer int) (string, []symbolRoot) {
	b.Helper()
	root := symbolRoot{ID: "root-0", Abs: "/bench/repo", Canon: "/bench/repo", Alias: "."}
	roots := []symbolRoot{root}
	rootKey := symbolIndexRootKey(root.Canon)
	lang := "c"
	parser := indexParserVersionForLanguage(lang)
	filesMap := make(map[string]*indexFile, files)
	dirty := make(map[string]bool, files)
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("src/file_%04d.c", i)
		f := &indexFile{
			RootKey: rootKey, RootPath: ".", RootRelPath: rel, Path: rel,
			Language: lang, ParserVersion: parser,
			ContentHash: strings.Repeat("a", 64),
			Size:        1024, MtimeNs: int64(i + 1),
		}
		for j := 0; j < symbolsPer; j++ {
			f.Symbols = append(f.Symbols, indexSymbol{
				Name: fmt.Sprintf("sym_%04d_%02d", i, j), Kind: "function", Role: "definition",
				Line: j + 1, Col: 1, EndLine: j + 1, EndCol: 4,
			})
			if j%4 == 0 {
				f.Refs = append(f.Refs, indexRef{
					Name: fmt.Sprintf("sym_%04d_%02d", i, j), Line: j + 2, Col: 1, EndLine: j + 2, EndCol: 4,
				})
			}
		}
		key := rootKey + "\x00" + rel
		filesMap[key] = f
		dirty[key] = true
	}
	dir := b.TempDir()
	path := filepath.Join(dir, "symbol-cache.db")
	if err := sqliteSymbolCacheWrite(path, dirty, filesMap); err != nil {
		b.Fatalf("write symbol cache fixture: %v", err)
	}
	return path, roots
}

func BenchmarkSymbolCacheLoad(b *testing.B) {
	for _, tc := range []struct {
		name    string
		files   int
		symbols int
	}{
		{"files_200_symbols_20", 200, 20},
		{"files_1000_symbols_20", 1000, 20},
	} {
		b.Run(tc.name, func(b *testing.B) {
			path, roots := buildSymbolCacheFixture(b, tc.files, tc.symbols)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				entries, ok, removed := sqliteSymbolCacheLoad(path, roots)
				if !ok || removed != 0 || len(entries) != tc.files {
					b.Fatalf("entries=%d ok=%v removed=%d", len(entries), ok, removed)
				}
			}
		})
	}
}

func BenchmarkSymbolCacheWrite(b *testing.B) {
	const files, symbolsPer = 200, 20
	root := symbolRoot{ID: "root-0", Abs: "/bench/repo", Canon: "/bench/repo", Alias: "."}
	rootKey := symbolIndexRootKey(root.Canon)
	lang := "c"
	parser := indexParserVersionForLanguage(lang)
	filesMap := make(map[string]*indexFile, files)
	dirty := make(map[string]bool, files)
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("src/file_%04d.c", i)
		f := &indexFile{
			RootKey: rootKey, RootPath: ".", RootRelPath: rel, Path: rel,
			Language: lang, ParserVersion: parser,
			ContentHash: strings.Repeat("a", 64),
			Size:        1024, MtimeNs: int64(i + 1),
		}
		for j := 0; j < symbolsPer; j++ {
			f.Symbols = append(f.Symbols, indexSymbol{
				Name: fmt.Sprintf("sym_%04d_%02d", i, j), Kind: "function", Role: "definition",
				Line: j + 1, Col: 1, EndLine: j + 1, EndCol: 4,
			})
		}
		key := rootKey + "\x00" + rel
		filesMap[key] = f
		dirty[key] = true
	}
	dir := b.TempDir()
	path := filepath.Join(dir, "symbol-cache.db")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := sqliteSymbolCacheWrite(path, dirty, filesMap); err != nil {
			b.Fatal(err)
		}
	}
}
