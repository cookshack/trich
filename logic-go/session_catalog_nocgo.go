//go:build !cgo

package logic

import "errors"

func sessionCatalogSQLiteLoad(path string) (map[string]*codeSessionCatalogEntry, bool) {
	return nil, false
}

func sessionCatalogSQLiteSave(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	return nil, errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}
