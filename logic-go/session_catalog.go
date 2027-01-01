package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// codeSessionCatalog v1 is a small non-secret index of Code sessions that
// trich has opened for per-buffer containers. It lets a closed Code session
// stay visible in the Code Sessions history and be reopened/restarted even
// after its container was stopped (the container data dir keeps the opencode
// store, while server.json is removed by stop).
//
// No credentials, tokens, URLs, or transcript content are stored here: only
// bounded titles/previews and the non-secret container spec needed to ensure
// a fresh container from the same workspace/mount selection.
type codeSessionCatalogEntry struct {
	SessionID    string           `json:"session_id"`
	ParentID     string           `json:"parent_id,omitempty"`
	Lane         string           `json:"lane,omitempty"`
	LaneKind     string           `json:"lane_kind,omitempty"`
	BufferID     string           `json:"buffer_id,omitempty"`
	WorkspaceID  string           `json:"workspace_id,omitempty"`
	AdapterID    string           `json:"adapter_id,omitempty"`
	Adapter      string           `json:"adapter,omitempty"`
	Work         string           `json:"work,omitempty"`
	Mounts       []containerMount `json:"mounts,omitempty"`
	MountRefs    []string         `json:"mount_refs,omitempty"`
	MountsHash   string           `json:"mounts_hash,omitempty"`
	Title        string           `json:"title,omitempty"`
	Agent        string           `json:"agent,omitempty"`
	Model        string           `json:"model,omitempty"`
	Provider     string           `json:"provider,omitempty"`
	Variant      string           `json:"variant,omitempty"`
	FirstMessage string           `json:"first_message,omitempty"`
	LastMessage  string           `json:"last_message,omitempty"`
	Status       string           `json:"status,omitempty"`
	CreatedAt    int64            `json:"created_at,omitempty"`
	UpdatedAt    int64            `json:"updated_at,omitempty"`
	Closed       bool             `json:"closed,omitempty"`
	Running      bool             `json:"running,omitempty"`
}

type codeSessionCatalogFile struct {
	Schema  string                              `json:"schema"`
	Entries map[string]*codeSessionCatalogEntry `json:"entries"`
}

// sessionCatalogSQLiteState is the decoded SQLite catalog: catalog entries
// plus the persisted per-store scan fingerprints/session metadata. Dropped
// store paths identify stale/invalid scan rows the next save removes.
type sessionCatalogSQLiteState struct {
	Entries           map[string]*codeSessionCatalogEntry
	StoreScans        map[string]sessionStoreScanCacheEntry
	DroppedStoreScans []string
	ResetStoreScans   bool
}

const (
	maxSessionCatalogSQLiteBytes        = 32 * 1024 * 1024
	maxSessionCatalogStoreScanBlobBytes = 8 * 1024 * 1024
)

func (s *contextService) sessionCatalogPath() string {
	if s == nil {
		return ""
	}
	if strings.TrimSpace(s.runtimeDir) != "" {
		return filepath.Join(s.runtimeDir, "code-sessions-catalog.sqlite")
	}
	// stdio/embedded runs without a socket runtime dir keep the catalog next
	// to the restore file when one is configured (same per-context directory,
	// same 0600/no-secret rules), otherwise the catalog is in-memory only.
	if rp := strings.TrimSpace(s.restorePath); rp != "" {
		return filepath.Join(filepath.Dir(rp), "code-sessions-catalog.sqlite")
	}
	return ""
}

func (s *contextService) markSessionCatalogDirty(sessionID string) {
	if s == nil || sessionID == "" {
		return
	}
	if s.sessionCatalogDirty == nil {
		s.sessionCatalogDirty = map[string]bool{}
	}
	s.sessionCatalogDirty[sessionID] = true
}

func (s *contextService) markStoreScanDirty(path string) {
	if s == nil || path == "" {
		return
	}
	if s.sessionStoreScanDirty == nil {
		s.sessionStoreScanDirty = map[string]bool{}
	}
	s.sessionStoreScanDirty[path] = true
}

// ensureSessionCatalogLoaded loads the catalog lazily once the runtime dir is
// known (socket setup assigns it after newContextService). All callers run on
// the serialized service loop.
func (s *contextService) ensureSessionCatalogLoaded() {
	if s == nil || s.sessionCatalog != nil {
		return
	}
	s.sessionCatalog = map[string]*codeSessionCatalogEntry{}
	path := s.sessionCatalogPath()
	if path == "" {
		return
	}
	if state, ok := sessionCatalogSQLiteLoadState(path); ok {
		if state.Entries != nil {
			s.sessionCatalog = state.Entries
		}
		if len(state.StoreScans) > 0 {
			s.sessionStoreScanCache = make(map[string]sessionStoreScanCacheEntry, len(state.StoreScans))
			for storePath, entry := range state.StoreScans {
				if storePath == "" || len(s.sessionStoreScanCache) >= maxSessionStoreScanCacheEntries {
					continue
				}
				s.sessionStoreScanCache[storePath] = entry
			}
		}
		for _, storePath := range state.DroppedStoreScans {
			s.markStoreScanDirty(storePath)
		}
		if state.ResetStoreScans {
			s.sessionStoreScanReset = true
		}
		return
	}
	// One-time migration read of the legacy v1 JSON catalog. Existing entries
	// are marked dirty so the next save persists them into SQLite.
	legacyPath := strings.TrimSuffix(path, ".sqlite") + ".json"
	fi, err := os.Lstat(legacyPath)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4*1024*1024 {
		return
	}
	data, err := os.ReadFile(legacyPath)
	if err != nil {
		return
	}
	var f codeSessionCatalogFile
	if err := json.Unmarshal(data, &f); err != nil {
		return
	}
	for key, e := range f.Entries {
		if e == nil || e.SessionID == "" || key != e.SessionID {
			continue
		}
		if len(e.Mounts) > 64 || len(e.MountRefs) > 64 {
			continue
		}
		s.sessionCatalog[e.SessionID] = sanitizeCatalogEntry(e)
		s.markSessionCatalogDirty(e.SessionID)
	}
}

func sanitizeCatalogEntry(e *codeSessionCatalogEntry) *codeSessionCatalogEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.SessionID = SanitizeCatalogText(cp.SessionID, 256)
	cp.ParentID = SanitizeCatalogText(cp.ParentID, 256)
	cp.Lane = SanitizeCatalogText(cp.Lane, 32)
	cp.LaneKind = SanitizeCatalogText(cp.LaneKind, 32)
	cp.BufferID = SanitizeCatalogText(cp.BufferID, 64)
	cp.WorkspaceID = SanitizeCatalogText(cp.WorkspaceID, 64)
	cp.AdapterID = SanitizeCatalogText(cp.AdapterID, 128)
	cp.Adapter = SanitizeCatalogText(cp.Adapter, 128)
	cp.Work = SanitizeCatalogText(cp.Work, 4096)
	cp.Title = SanitizeCatalogText(cp.Title, 240)
	cp.Agent = SanitizeCatalogText(cp.Agent, MaxOpenCodeCatalogID)
	cp.Model = SanitizeCatalogText(cp.Model, MaxOpenCodeCatalogID)
	cp.Provider = SanitizeCatalogText(cp.Provider, MaxOpenCodeCatalogID)
	cp.Variant = SanitizeCatalogText(cp.Variant, 64)
	cp.FirstMessage = SanitizeCatalogText(cp.FirstMessage, 240)
	cp.LastMessage = SanitizeCatalogText(cp.LastMessage, 240)
	cp.Status = SanitizeCatalogText(cp.Status, 32)
	cp.MountsHash = SanitizeCatalogText(cp.MountsHash, 128)
	mounts := make([]containerMount, 0, len(cp.Mounts))
	for _, m := range cp.Mounts {
		p := SanitizeCatalogText(m.Path, 4096)
		if p == "" || !strings.HasPrefix(p, "/") {
			continue
		}
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: p, Ro: ro})
	}
	cp.Mounts = mounts
	refs := make([]string, 0, len(cp.MountRefs))
	for _, r := range cp.MountRefs {
		if r = SanitizeCatalogText(r, 4096); r != "" {
			refs = append(refs, r)
		}
	}
	cp.MountRefs = refs
	return &cp
}

func (s *contextService) saveSessionCatalog() {
	path := s.sessionCatalogPath()
	if path == "" || s.sessionCatalog == nil {
		if path == "" {
			s.closeSessionCatalogWriter()
		}
		return
	}
	dirty := make(map[string]bool, len(s.sessionCatalogDirty))
	for sid := range s.sessionCatalogDirty {
		dirty[sid] = true
	}
	var scanDirty map[string]bool
	if len(s.sessionStoreScanDirty) > 0 {
		scanDirty = make(map[string]bool, len(s.sessionStoreScanDirty))
		for storePath := range s.sessionStoreScanDirty {
			scanDirty[storePath] = true
		}
	}
	scanReset := s.sessionStoreScanReset
	if len(dirty) == 0 && len(scanDirty) == 0 && !scanReset {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	if s.sessionCatalogWriter == nil {
		s.sessionCatalogWriter = &sessionCatalogSQLiteWriter{}
	}
	if err := s.sessionCatalogWriter.save(path, dirty, s.sessionCatalog, scanDirty, s.sessionStoreScanCache, scanReset); err != nil {
		return
	}
	for sid := range dirty {
		if s.sessionCatalogDirty[sid] {
			delete(s.sessionCatalogDirty, sid)
		}
	}
	for storePath := range scanDirty {
		if s.sessionStoreScanDirty[storePath] {
			delete(s.sessionStoreScanDirty, storePath)
		}
	}
	if scanReset {
		s.sessionStoreScanReset = false
	}
}

func (s *contextService) closeSessionCatalogWriter() {
	if s == nil || s.sessionCatalogWriter == nil {
		return
	}
	s.sessionCatalogWriter.close()
	s.sessionCatalogWriter = nil
}

func (s *contextService) catalogEntryCopy(sessionID string) *codeSessionCatalogEntry {
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return nil
	}
	e := s.sessionCatalog[sessionID]
	if e == nil {
		return nil
	}
	cp := *e
	cp.Mounts = append([]containerMount(nil), e.Mounts...)
	cp.MountRefs = append([]string(nil), e.MountRefs...)
	return &cp
}

func (s *contextService) catalogPut(entry *codeSessionCatalogEntry) {
	if entry == nil || entry.SessionID == "" {
		return
	}
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return
	}
	now := time.Now().UnixMilli()
	if entry.CreatedAt == 0 {
		entry.CreatedAt = now
		entry.UpdatedAt = now
	}
	clean := sanitizeCatalogEntry(entry)
	s.sessionCatalog[clean.SessionID] = clean
	s.markSessionCatalogDirty(clean.SessionID)
	s.saveSessionCatalog()
}

func (s *contextService) catalogRemove(sessionIDs ...string) bool {
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return false
	}
	removed := false
	for _, sid := range sessionIDs {
		if sid == "" {
			continue
		}
		if _, ok := s.sessionCatalog[sid]; ok {
			delete(s.sessionCatalog, sid)
			removed = true
			s.markSessionCatalogDirty(sid)
		}
		for id, e := range s.sessionCatalog {
			if e != nil && e.ParentID == sid {
				delete(s.sessionCatalog, id)
				removed = true
				s.markSessionCatalogDirty(id)
			}
		}
	}
	if removed {
		s.saveSessionCatalog()
	}
	return removed
}

// recordContainerBufferClosed snapshots the live external views of the buffer
// into the catalog and marks them closed before they are removed.
func (s *contextService) recordContainerBufferClosed(entry *containerBuffer) {
	if entry == nil || entry.BufferID == "" {
		return
	}
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return
	}
	changed := false
	if s.vm != nil {
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			ext := rec.External
			if ext.BufferID != entry.BufferID && extAdapterRef(ext) != entry.AdapterID {
				continue
			}
			if ext.SessionID == "" || strings.HasPrefix(ext.SessionID, "pending-") {
				continue
			}
			first, last := ext.firstAndLastMessages()
			ce := &codeSessionCatalogEntry{
				SessionID:    ext.SessionID,
				ParentID:     ext.ParentSessionID,
				Lane:         ext.Lane,
				LaneKind:     ext.LaneKind,
				BufferID:     entry.BufferID,
				WorkspaceID:  entry.WorkspaceID,
				AdapterID:    entry.AdapterID,
				Adapter:      entry.DisplayName,
				Work:         entry.WorkRel,
				Mounts:       entry.Mounts,
				MountRefs:    entry.MountRefs,
				MountsHash:   entry.MountsHash,
				Title:        ext.Title,
				Agent:        ext.Agent,
				Model:        ext.Model,
				Provider:     ext.Provider,
				Variant:      ext.Variant,
				FirstMessage: first,
				LastMessage:  last,
				Status:       ext.Status,
				Closed:       true,
			}
			now := time.Now().UnixMilli()
			ce.CreatedAt = now
			ce.UpdatedAt = now
			if prev := s.sessionCatalog[ext.SessionID]; prev != nil {
				if prev.CreatedAt != 0 {
					ce.CreatedAt = prev.CreatedAt
				}
				if ce.FirstMessage == "" {
					ce.FirstMessage = prev.FirstMessage
				}
				if ce.LastMessage == "" {
					ce.LastMessage = prev.LastMessage
				}
			}
			s.sessionCatalog[ce.SessionID] = sanitizeCatalogEntry(ce)
			s.markSessionCatalogDirty(ce.SessionID)
			changed = true
		}
	}
	if changed {
		s.saveSessionCatalog()
	}
}

// recordContainerSession records a freshly created per-buffer main session in
// the catalog (open, not closed).
func (s *contextService) recordContainerSession(entry *containerBuffer, sid, title, agent, modelID, provider, variant string) {
	if entry == nil || sid == "" {
		return
	}
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return
	}
	ce := &codeSessionCatalogEntry{
		SessionID:   sid,
		Lane:        "main",
		LaneKind:    "main",
		BufferID:    entry.BufferID,
		WorkspaceID: entry.WorkspaceID,
		AdapterID:   entry.AdapterID,
		Adapter:     entry.DisplayName,
		Work:        entry.WorkRel,
		Mounts:      entry.Mounts,
		MountRefs:   entry.MountRefs,
		MountsHash:  entry.MountsHash,
		Title:       title,
		Agent:       agent,
		Model:       modelID,
		Provider:    provider,
		Variant:     variant,
		Status:      "idle",
		Closed:      false,
	}
	now := time.Now().UnixMilli()
	ce.CreatedAt = now
	ce.UpdatedAt = now
	if prev := s.sessionCatalog[sid]; prev != nil {
		if prev.CreatedAt != 0 {
			ce.CreatedAt = prev.CreatedAt
		}
	}
	s.sessionCatalog[sid] = sanitizeCatalogEntry(ce)
	s.markSessionCatalogDirty(sid)
	s.saveSessionCatalog()
}

func (s *contextService) catalogSortedEntries(includeSubagents bool) []*codeSessionCatalogEntry {
	s.ensureSessionCatalogLoaded()
	out := make([]*codeSessionCatalogEntry, 0, len(s.sessionCatalog))
	for _, e := range s.sessionCatalog {
		if e == nil || e.SessionID == "" {
			continue
		}
		if !includeSubagents && e.ParentID != "" {
			continue
		}
		cp := *e
		cp.Mounts = append([]containerMount(nil), e.Mounts...)
		cp.MountRefs = append([]string(nil), e.MountRefs...)
		out = append(out, &cp)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out
}
