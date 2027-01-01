//go:build !cgo

package logic

import "time"

// CGO_ENABLED=0 builds keep compiling and report search unavailable safely
// (the host keeps its local substring filter fallback). No index file is
// created or read.
func (s *contextService) runCodeSessionSearch(req sessionSearchRequest, terms []string, deadline time.Time) sessionSearchOutcome {
	return sessionSearchOutcome{
		Available: false, Reason: "cgo_sqlite_unavailable",
		QueryTerms: len(terms),
	}
}
