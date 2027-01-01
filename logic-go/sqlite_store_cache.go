package logic

import (
	"os"
	"syscall"
)

// The session-store scan cache is bounded per context service and keeps only
// sanitized session metadata. It is persisted in the Code Sessions catalog
// SQLite database (bounded rows/bytes, strict owned 0600 file checks) so a
// restarted context can reuse unchanged stores, and entries are invalidated
// whenever the SQLite database or its -wal sidecar changes identity/state. Any
// path no longer among the active store candidates is dropped on the next
// refresh and its persisted row is removed.

const maxSessionStoreScanCacheEntries = 256

// storeSessionInfo is one read-only row from an opencode SQLite store.
// It lives here (without a cgo build tag) so the context service's scan-cache
// field type is available in both cgo and nocgo builds.
type storeSessionInfo struct {
	SessionID    string `json:"session_id"`
	ParentID     string `json:"parent_id,omitempty"`
	Title        string `json:"title,omitempty"`
	Agent        string `json:"agent,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Variant      string `json:"variant,omitempty"`
	Directory    string `json:"directory,omitempty"`
	FirstMessage string `json:"first_message,omitempty"`
	LastMessage  string `json:"last_message,omitempty"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	UpdatedAt    int64  `json:"updated_at,omitempty"`
}

type storeFileScanState struct {
	Path    string
	Exists  bool
	Regular bool
	Dev     uint64
	Ino     uint64
	Size    int64
	MtimeNs int64
}

type openCodeStoreScanState struct {
	DB  storeFileScanState
	WAL storeFileScanState
}

type sessionStoreScanCacheEntry struct {
	state          openCodeStoreScanState
	sessions       []storeSessionInfo
	sessionsLoaded bool
}

func storeFileScanStateFor(path string) storeFileScanState {
	state := storeFileScanState{Path: path}
	fi, err := os.Lstat(path)
	if err != nil || fi == nil {
		return state
	}
	state.Exists = true
	state.Regular = fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular()
	state.Size = fi.Size()
	state.MtimeNs = fi.ModTime().UnixNano()
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		state.Dev = uint64(st.Dev)
		state.Ino = uint64(st.Ino)
	}
	return state
}

func openCodeStoreScanStateFor(path string) openCodeStoreScanState {
	return openCodeStoreScanState{
		DB:  storeFileScanStateFor(path),
		WAL: storeFileScanStateFor(path + "-wal"),
	}
}

// sanitizeStoreSessionInfo mirrors readOpenCodeStoreSessions' bounded,
// control-character-free metadata sanitization so persisted scan rows never
// carry raw store text beyond the same bounded previews.
func sanitizeStoreSessionInfo(info storeSessionInfo) storeSessionInfo {
	info.SessionID = sanitizeCatalogTextFast(info.SessionID, 256)
	info.ParentID = sanitizeCatalogTextFast(info.ParentID, 256)
	info.Title = sanitizeCatalogTextFast(info.Title, 240)
	info.Agent = sanitizeCatalogTextFast(info.Agent, MaxOpenCodeCatalogID)
	info.Model = sanitizeCatalogTextFast(info.Model, MaxOpenCodeCatalogID)
	info.Provider = sanitizeCatalogTextFast(info.Provider, MaxOpenCodeCatalogID)
	info.Variant = sanitizeCatalogTextFast(info.Variant, MaxOpenCodeCatalogID)
	info.Directory = sanitizeCatalogTextFast(info.Directory, 4096)
	info.FirstMessage = sanitizeCatalogTextFast(info.FirstMessage, 240)
	info.LastMessage = sanitizeCatalogTextFast(info.LastMessage, 240)
	return info
}

// sanitizeStoreSessionInfos bounds and dedupes persisted per-store scan rows.
// Empty session ids are dropped; at most MaxCodeSessionList rows are kept.
func sanitizeStoreSessionInfos(infos []storeSessionInfo) []storeSessionInfo {
	out := make([]storeSessionInfo, 0, len(infos))
	if len(infos) == 0 {
		return out
	}
	seen := make(map[string]bool, len(infos))
	for _, info := range infos {
		clean := sanitizeStoreSessionInfo(info)
		if clean.SessionID == "" || seen[clean.SessionID] {
			continue
		}
		seen[clean.SessionID] = true
		out = append(out, clean)
		if len(out) >= MaxCodeSessionList {
			break
		}
	}
	return out
}

func storeSessionInfosEqual(a, b []storeSessionInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
