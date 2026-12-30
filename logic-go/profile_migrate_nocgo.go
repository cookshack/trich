//go:build !cgo

package logic

import "errors"

func readLegacySQLiteDatabase(path, scope, profileName string) (*legacySQLiteDatabase, error) {
	return nil, errors.New("legacy SQLite migration is unavailable in a CGO_ENABLED=0 build (requires cgo libsqlite3)")
}
