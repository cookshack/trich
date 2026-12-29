//go:build !cgo

package logic

import "errors"

// readOpenCodeStoreSessions/refreshSessionHistory require the cgo libsqlite3
// store reader. CGO_ENABLED=0 builds keep compiling but do not backfill or
// list stored sessions.
func (s *contextService) refreshSessionHistory() {}

func backupOpenCodeStore(dbPath, backupDir string, keep int) (string, error) {
	return "", errors.New("sqlite store backup unavailable in CGO_ENABLED=0 build")
}

func (s *contextService) backupContainerStore(bufferID string) {}
