package logic

import (
	"os"
	"syscall"
)

// The session-store scan cache is bounded per context service and only keeps
// sanitized session metadata already loaded into the same process. Entries
// are invalidated whenever the SQLite database or its -wal sidecar changes
// identity/state, and any path no longer among the active store candidates is
// dropped on the next refresh.

const maxSessionStoreScanCacheEntries = 256

// storeSessionInfo is one read-only row from an opencode SQLite store.
// It lives here (without a cgo build tag) so the context service's scan-cache
// field type is available in both cgo and nocgo builds.
type storeSessionInfo struct {
	SessionID    string
	ParentID     string
	Title        string
	Agent        string
	Model        string
	Provider     string
	Variant      string
	Directory    string
	FirstMessage string
	LastMessage  string
	CreatedAt    int64
	UpdatedAt    int64
}

type storeFileScanState struct {
	Path    string
	Exists  bool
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
	state    openCodeStoreScanState
	sessions []storeSessionInfo
}

func storeFileScanStateFor(path string) storeFileScanState {
	state := storeFileScanState{Path: path}
	fi, err := os.Lstat(path)
	if err != nil || fi == nil {
		return state
	}
	state.Exists = true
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
