//go:build !cgo

package logic

import "errors"

// CGO_ENABLED=0 builds keep the in-memory catalog only; writes report the
// same unavailable error as before and retain dirty entries for a later save.
type sessionCatalogSQLiteWriter struct{}

func (w *sessionCatalogSQLiteWriter) save(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return sessionCatalogSQLiteSave(path, dirty, entries)
}

func (w *sessionCatalogSQLiteWriter) close() {}

func sessionCatalogSQLiteLoad(path string) (map[string]*codeSessionCatalogEntry, bool) {
	return nil, false
}

func sessionCatalogSQLiteSave(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	return nil, errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}
