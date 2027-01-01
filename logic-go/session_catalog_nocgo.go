//go:build !cgo

package logic

import "errors"

// CGO_ENABLED=0 builds keep the in-memory catalog only; writes report the
// same unavailable error as before and retain dirty entries for a later save.
type sessionCatalogSQLiteWriter struct{}

func (w *sessionCatalogSQLiteWriter) save(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry, scanDirty map[string]bool, scans map[string]sessionStoreScanCacheEntry, scanReset bool) error {
	return sessionCatalogSQLiteSave(path, dirty, entries)
}

func (w *sessionCatalogSQLiteWriter) close() {}

func sessionCatalogSQLiteLoad(path string) (map[string]*codeSessionCatalogEntry, bool) {
	return nil, false
}

func sessionCatalogSQLiteLoadState(path string) (sessionCatalogSQLiteState, bool) {
	return sessionCatalogSQLiteState{}, false
}

func sessionCatalogSQLiteLoadStateForCandidates(path string, live map[string]openCodeStoreScanState) (sessionCatalogSQLiteState, bool) {
	return sessionCatalogSQLiteState{}, false
}

func sessionCatalogSQLiteSave(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	return nil, errors.New("session catalog sqlite unavailable in CGO_ENABLED=0 build")
}
