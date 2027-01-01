//go:build !cgo

package logic

import "time"

// CGO_ENABLED=0 builds keep compiling and use the authoritative scanner.
func (s *contextService) tryWorkspaceSearchFTS(workRoot, rootRel, fullRoot, searchID string,
	matcher *workspaceSearchMatcher, mode string, caseSensitive, recurse bool, limit, timeoutMs int,
	deadline time.Time, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool, bool) {
	return workspaceSearchResult{}, false, false
}

func (s *contextService) workspaceFTSWarmAvailable() bool { return false }

func (s *contextService) workspaceFTSWarmRefresh(ctrl *workspaceSearchControl) wsWarmResult {
	return wsWarmSkipped
}
