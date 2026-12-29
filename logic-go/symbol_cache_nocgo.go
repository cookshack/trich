//go:build !cgo

package logic

import "errors"

// CGO_ENABLED=0 builds keep compiling but do not persist the symbol cache.
func sqliteSymbolCacheLoad(path string, roots []symbolRoot) (map[string]*indexFile, bool, int) {
	return map[string]*indexFile{}, false, 0
}

func sqliteSymbolCacheWrite(path string, dirty map[string]bool, files map[string]*indexFile) error {
	return errors.New("symbol sqlite cache unavailable in CGO_ENABLED=0 build")
}

func symbolCacheTestRead(path string) (string, string, string, []*indexFile, error) {
	return "", "", "", nil, errors.New("symbol sqlite cache unavailable in CGO_ENABLED=0 build")
}

func symbolCacheTestSetVersion(path, version string) error {
	return errors.New("symbol sqlite cache unavailable in CGO_ENABLED=0 build")
}
