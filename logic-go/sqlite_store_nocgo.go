//go:build !cgo

package logic

// readOpenCodeStoreSessions/refreshSessionHistory require the cgo libsqlite3
// store reader. CGO_ENABLED=0 builds keep compiling but do not backfill or
// list stored sessions.
func (s *contextService) refreshSessionHistory() {}
