//go:build cgo

package logic

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkSymbolCacheWriteSingleDirty(b *testing.B) {
	path, _ := buildSymbolCacheFixture(b, 200, 20)
	root := symbolRoot{ID: "root-0", Abs: "/bench/repo", Canon: "/bench/repo", Alias: "."}
	rootKey := symbolIndexRootKey(root.Canon)
	rel := "src/file_0000.c"
	key := rootKey + "\x00" + rel
	lang := "c"
	f := &indexFile{
		RootKey: rootKey, RootPath: ".", RootRelPath: rel, Path: rel,
		Language: lang, ParserVersion: indexParserVersionForLanguage(lang),
		ContentHash: strings.Repeat("a", 64),
		Size:        1024, MtimeNs: 1,
	}
	for j := 0; j < 20; j++ {
		f.Symbols = append(f.Symbols, indexSymbol{
			Name: fmt.Sprintf("sym_0000_%02d", j), Kind: "function", Role: "definition",
			Line: j + 1, Col: 1, EndLine: j + 1, EndCol: 4,
		})
	}
	filesMap := map[string]*indexFile{key: f}
	dirty := map[string]bool{key: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.MtimeNs = int64(i + 2)
		if err := sqliteSymbolCacheWrite(path, dirty, filesMap); err != nil {
			b.Fatal(err)
		}
	}
}
