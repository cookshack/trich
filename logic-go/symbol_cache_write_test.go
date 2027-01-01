//go:build cgo

package logic

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func symbolCacheTestFile(rootKey, rel, lang string) *indexFile {
	return &indexFile{
		RootKey: rootKey, RootPath: "../repo", Path: "../repo/" + rel,
		RootRelPath: rel, Language: lang, ParserVersion: indexParserVersionForLanguage(lang),
		ContentHash: strings.Repeat("b", 64), Size: 1234, MtimeNs: 567890,
		Symbols: []indexSymbol{{Name: "alpha", Kind: "function", Role: "definition", Line: 1, Col: 1, EndLine: 3, EndCol: 2}},
		Refs:    []indexRef{{Name: "beta", Line: 4, Col: 2, EndLine: 4, EndCol: 6}},
		Imports: []indexImport{{Path: "common.h", Kind: "include", Angled: true}},
		Scopes:  []indexScope{{Name: "alpha", Kind: "function", StartLine: 1, EndLine: 3}},
	}
}

func TestSymbolCacheWritePackedBindRoundTripAndDeletes(t *testing.T) {
	path := t.TempDir() + "/symbol-cache.db"
	rootKey := "0123456789abcdef"
	f1 := symbolCacheTestFile(rootKey, "src/a.c", "c")
	f1.Truncated = true
	f2 := &indexFile{
		RootKey: rootKey, RootPath: "root\x00path", Path: "  ünïcode/path.c",
		RootRelPath: "dir/b.c", Language: "c", ParserVersion: "",
		ContentHash: "", Size: 0, MtimeNs: -7,
		Symbols: []indexSymbol{{Name: "empty\x00name", Kind: "", Role: "definition", Scope: "s", ScopeKind: "module"}},
	}
	f3 := symbolCacheTestFile(rootKey, "src/c.c", "javascript")
	files := map[string]*indexFile{
		rootKey + "\x00" + f1.RootRelPath: f1,
		rootKey + "\x00" + f2.RootRelPath: f2,
		rootKey + "\x00" + f3.RootRelPath: f3,
	}
	dirty := map[string]bool{
		rootKey + "\x00" + f1.RootRelPath: true,
		rootKey + "\x00" + f2.RootRelPath: true,
		rootKey + "\x00" + f3.RootRelPath: true,
	}
	if err := sqliteSymbolCacheWrite(path, dirty, files); err != nil {
		t.Fatalf("first write: %v", err)
	}
	schema, version, provider, entries, err := symbolCacheTestRead(path)
	if err != nil {
		t.Fatalf("read after first write: %v", err)
	}
	if schema != symbolIndexSchema || version != symbolCacheVersionText() ||
		provider != symbolIndexProviderVersion || len(entries) != 3 {
		t.Fatalf("meta/entries mismatch: schema=%q version=%q provider=%q entries=%d",
			schema, version, provider, len(entries))
	}
	got := map[string]*indexFile{}
	for _, e := range entries {
		got[e.RootKey+"\x00"+e.RootRelPath] = e
	}
	for key, want := range files {
		gotFile := got[key]
		if gotFile == nil {
			t.Fatalf("missing entry %q", key)
		}
		if gotFile.RootKey != want.RootKey || gotFile.RootRelPath != want.RootRelPath ||
			gotFile.Language != want.Language || gotFile.ParserVersion != want.ParserVersion ||
			gotFile.ContentHash != want.ContentHash || gotFile.RootPath != want.RootPath ||
			gotFile.Path != want.Path || gotFile.Size != want.Size ||
			gotFile.MtimeNs != want.MtimeNs || gotFile.Truncated != want.Truncated ||
			!slices.Equal(gotFile.Symbols, want.Symbols) ||
			!slices.Equal(gotFile.Refs, want.Refs) ||
			!slices.Equal(gotFile.Imports, want.Imports) ||
			!slices.Equal(gotFile.Scopes, want.Scopes) {
			t.Fatalf("entry %q mismatch:\n got=%+v\nwant=%+v", key, gotFile, want)
		}
	}

	// Mix update, insert and delete in one dirty flush.
	f1Updated := symbolCacheTestFile(rootKey, "src/a.c", "c")
	f1Updated.Size = 9999
	f1Updated.Symbols = append(f1Updated.Symbols, indexSymbol{Name: "gamma", Kind: "function", Role: "definition", Line: 8, Col: 1, EndLine: 9, EndCol: 2})
	f4 := symbolCacheTestFile("fedcba9876543210", "src/d.py", "python")
	files[rootKey+"\x00"+f1Updated.RootRelPath] = f1Updated
	files["fedcba9876543210\x00"+f4.RootRelPath] = f4
	delete(files, rootKey+"\x00"+f2.RootRelPath)
	dirty = map[string]bool{
		rootKey + "\x00" + f1Updated.RootRelPath: true,
		rootKey + "\x00" + f2.RootRelPath:        true,
		"fedcba9876543210\x00" + f4.RootRelPath:  true,
	}
	if err := sqliteSymbolCacheWrite(path, dirty, files); err != nil {
		t.Fatalf("second write: %v", err)
	}
	_, version, _, entries, err = symbolCacheTestRead(path)
	if err != nil || version != symbolCacheVersionText() {
		t.Fatalf("read after second write: version=%q err=%v", version, err)
	}
	got = map[string]*indexFile{}
	for _, e := range entries {
		got[e.RootKey+"\x00"+e.RootRelPath] = e
	}
	if len(got) != 3 || got[rootKey+"\x00"+f2.RootRelPath] != nil ||
		got[rootKey+"\x00"+f3.RootRelPath] == nil ||
		got["fedcba9876543210\x00"+f4.RootRelPath] == nil {
		t.Fatalf("mixed dirty batch entries mismatch: %#v", got)
	}
	if upd := got[rootKey+"\x00"+f1Updated.RootRelPath]; upd == nil ||
		upd.Size != 9999 || len(upd.Symbols) != 2 || upd.Symbols[1].Name != "gamma" {
		t.Fatalf("updated entry mismatch: %#v", upd)
	}
}

func TestSymbolCacheWriteReusesAndRepairsSchemaMeta(t *testing.T) {
	path := t.TempDir() + "/symbol-cache.db"
	rootKey := "0123456789abcdef"
	f1 := symbolCacheTestFile(rootKey, "src/a.c", "c")
	f2 := symbolCacheTestFile(rootKey, "src/b.c", "c")
	f3 := symbolCacheTestFile(rootKey, "src/c.c", "c")
	files := map[string]*indexFile{
		rootKey + "\x00" + f1.RootRelPath: f1,
		rootKey + "\x00" + f2.RootRelPath: f2,
		rootKey + "\x00" + f3.RootRelPath: f3,
	}
	if err := sqliteSymbolCacheWrite(path,
		map[string]bool{rootKey + "\x00" + f1.RootRelPath: true}, files); err != nil {
		t.Fatalf("initial write: %v", err)
	}
	// Repeated write to an already-initialized matching cache keeps prior rows.
	if err := sqliteSymbolCacheWrite(path,
		map[string]bool{rootKey + "\x00" + f2.RootRelPath: true}, files); err != nil {
		t.Fatalf("repeat write: %v", err)
	}
	_, _, _, entries, err := symbolCacheTestRead(path)
	if err != nil || len(entries) != 2 {
		t.Fatalf("repeat write entries=%d err=%v", len(entries), err)
	}

	// Version mismatch repairs meta via the schema/meta init path.
	if err := symbolCacheTestSetVersion(path, "bogus-version"); err != nil {
		t.Fatalf("set version: %v", err)
	}
	if err := sqliteSymbolCacheWrite(path,
		map[string]bool{rootKey + "\x00" + f3.RootRelPath: true}, files); err != nil {
		t.Fatalf("write after version mismatch: %v", err)
	}
	_, version, provider, entries, err := symbolCacheTestRead(path)
	if err != nil || version != symbolCacheVersionText() || provider != symbolIndexProviderVersion || len(entries) != 3 {
		t.Fatalf("version repair failed: version=%q provider=%q entries=%d err=%v",
			version, provider, len(entries), err)
	}

	// Missing files table with matching meta is repaired (not assumed ready).
	db, err := openOwnedSQLite(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.execSQL("DROP TABLE files"); err != nil {
		db.close()
		t.Fatalf("drop files table: %v", err)
	}
	db.close()
	f4 := symbolCacheTestFile(rootKey, "src/d.c", "c")
	files[rootKey+"\x00"+f4.RootRelPath] = f4
	if err := sqliteSymbolCacheWrite(path,
		map[string]bool{rootKey + "\x00" + f4.RootRelPath: true}, files); err != nil {
		t.Fatalf("write after missing files table: %v", err)
	}
	_, _, _, entries, err = symbolCacheTestRead(path)
	if err != nil || len(entries) != 1 || entries[0].RootRelPath != "src/d.c" {
		t.Fatalf("files table repair mismatch: entries=%v err=%v", entries, err)
	}

	// Missing meta table is recreated while preserving existing files rows.
	db, err = openOwnedSQLite(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.execSQL("DROP TABLE meta"); err != nil {
		db.close()
		t.Fatalf("drop meta table: %v", err)
	}
	db.close()
	f5 := symbolCacheTestFile(rootKey, "src/e.c", "c")
	files[rootKey+"\x00"+f5.RootRelPath] = f5
	if err := sqliteSymbolCacheWrite(path,
		map[string]bool{rootKey + "\x00" + f5.RootRelPath: true}, files); err != nil {
		t.Fatalf("write after missing meta table: %v", err)
	}
	schema, version, provider, entries, err := symbolCacheTestRead(path)
	if err != nil || schema != symbolIndexSchema || version != symbolCacheVersionText() ||
		provider != symbolIndexProviderVersion || len(entries) != 2 {
		t.Fatalf("meta repair mismatch: schema=%q version=%q provider=%q entries=%d err=%v",
			schema, version, provider, len(entries), err)
	}
	for _, e := range entries {
		if e.RootRelPath != "src/d.c" && e.RootRelPath != "src/e.c" {
			t.Fatalf("unexpected entry after meta repair: %s", fmt.Sprint(e.RootRelPath))
		}
	}
}
