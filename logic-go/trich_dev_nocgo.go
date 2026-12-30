//go:build !cgo

package logic

import "errors"

// trichDevQueryWatch requires the cgo libsqlite3 read-only store helper.
// CGO_ENABLED=0 builds keep compiling; status/check work fully and watch
// reports an unavailable-store error instead of touching SQLite.
func trichDevQueryWatch(q trichDevWatchQuery) ([]trichDevSQLRaw, error) {
	return nil, errors.New("sqlite store unavailable in CGO_ENABLED=0 build")
}
