package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// sanitizeCatalogTextFast returns raw unchanged when it already has exactly the
// SanitizeCatalogText output (trimmed, valid UTF-8, no ASCII controls, within
// the byte bound). Persisted catalog rows are written sanitized, so reloads and
// refresh merges avoid allocating a Builder per field for clean text while
// still falling back to the canonical sanitizer for anything unusual.
func sanitizeCatalogTextFast(raw string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(raw) <= max && raw == strings.TrimSpace(raw) {
		nonASCII := false
		clean := true
		for i := 0; i < len(raw); i++ {
			b := raw[i]
			if b < 0x20 || b == 0x7f {
				clean = false
				break
			}
			if b >= 0x80 {
				nonASCII = true
			}
		}
		if clean && (!nonASCII || utf8.ValidString(raw)) {
			return raw
		}
	}
	return SanitizeCatalogText(raw, max)
}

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

// Coalesced background catalog persistence. Normal catalog mutations enqueue
// immutable dirty snapshots on the serialized service loop and wake a single
// per-context writer goroutine (no fsync on the service loop). The writer
// debounces burst updates, bounds their maximum delay, retries failed writes
// with backoff, and clears context dirty markers only after a durable commit.
// Explicit flush/shutdown/restore-save boundaries use flushSessionCatalog,
// which synchronously drains and commits through the same writer handle.
const (
	sessionCatalogSaveDebounce  = 25 * time.Millisecond
	sessionCatalogSaveMaxDelay  = 200 * time.Millisecond
	sessionCatalogSaveRetryBase = 250 * time.Millisecond
	sessionCatalogSaveRetryMax  = 5 * time.Second
)

type catalogPersistMutation struct {
	entry *codeSessionCatalogEntry // nil means delete
	gen   uint64
}

type catalogPersistScanMutation struct {
	entry *sessionStoreScanCacheEntry // nil means delete
	gen   uint64
}

type catalogPersistBatch struct {
	path         string
	entries      map[string]catalogPersistMutation
	scans        map[string]catalogPersistScanMutation
	scansAll     map[string]sessionStoreScanCacheEntry // full snapshot when scanReset
	scanReset    bool
	scanResetGen uint64
}

type sessionCatalogPersister struct {
	svc           *contextService
	writer        *sessionCatalogSQLiteWriter
	wakeCh        chan struct{}
	syncCh        chan catalogPersistSyncRequest
	stopCh        chan struct{}
	doneCh        chan struct{}
	stopOnce      sync.Once
	queue         []*catalogPersistBatch // guarded by svc.sessionCatalogStateMu
	retryAttempt  int                    // worker goroutine only
	writeAttempts int64                  // guarded by svc.sessionCatalogStateMu
}

type catalogPersistSyncRequest struct {
	path           string
	snapshot       *catalogPersistBatch
	retryOnFailure bool
	done           chan error
}

func cloneCatalogEntry(e *codeSessionCatalogEntry) *codeSessionCatalogEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Mounts = append([]containerMount(nil), e.Mounts...)
	cp.MountRefs = append([]string(nil), e.MountRefs...)
	return &cp
}

func cloneScanEntry(e *sessionStoreScanCacheEntry) *sessionStoreScanCacheEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.sessions = append([]storeSessionInfo(nil), e.sessions...)
	return &cp
}

func mergeCatalogPersistBatch(dst, src *catalogPersistBatch) {
	if dst == nil || src == nil {
		return
	}
	for sid, m := range src.entries {
		if dst.entries == nil {
			dst.entries = map[string]catalogPersistMutation{}
		}
		if cur, ok := dst.entries[sid]; !ok || m.gen >= cur.gen {
			dst.entries[sid] = catalogPersistMutation{entry: cloneCatalogEntry(m.entry), gen: m.gen}
		}
	}
	for sp, m := range src.scans {
		if dst.scans == nil {
			dst.scans = map[string]catalogPersistScanMutation{}
		}
		if cur, ok := dst.scans[sp]; !ok || m.gen >= cur.gen {
			dst.scans[sp] = catalogPersistScanMutation{entry: cloneScanEntry(m.entry), gen: m.gen}
			if dst.scanReset {
				if dst.scansAll == nil {
					dst.scansAll = map[string]sessionStoreScanCacheEntry{}
				}
				if m.entry == nil {
					delete(dst.scansAll, sp)
				} else {
					dst.scansAll[sp] = *cloneScanEntry(m.entry)
				}
			}
		}
	}
	if src.scanReset && (!dst.scanReset || src.scanResetGen >= dst.scanResetGen) {
		dst.scanReset = true
		dst.scanResetGen = src.scanResetGen
		dst.scansAll = make(map[string]sessionStoreScanCacheEntry, len(src.scansAll))
		for sp, e := range src.scansAll {
			dst.scansAll[sp] = *cloneScanEntry(&e)
		}
	}
}

func (s *contextService) enqueueCatalogBatchLocked(p *sessionCatalogPersister, batch *catalogPersistBatch) {
	if p == nil || batch == nil {
		return
	}
	for _, existing := range p.queue {
		if existing.path == batch.path {
			mergeCatalogPersistBatch(existing, batch)
			return
		}
	}
	p.queue = append(p.queue, batch)
}

func (s *contextService) ensureCatalogPersisterLocked() *sessionCatalogPersister {
	if s.sessionCatalogPersist != nil {
		return s.sessionCatalogPersist
	}
	p := &sessionCatalogPersister{
		svc:    s,
		writer: &sessionCatalogSQLiteWriter{},
		wakeCh: make(chan struct{}, 1),
		syncCh: make(chan catalogPersistSyncRequest, 1),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	s.sessionCatalogPersist = p
	s.sessionCatalogWriter = p.writer
	go p.run()
	return p
}

func (s *contextService) notifyCatalogPersistLocked(p *sessionCatalogPersister) {
	if p == nil {
		return
	}
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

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

func (s *contextService) markSessionCatalogDirty(sessionID string) uint64 {
	if s == nil || sessionID == "" {
		return 0
	}
	catalogPath := s.sessionCatalogPath()
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	if s.sessionCatalogDirty == nil {
		s.sessionCatalogDirty = map[string]bool{}
	}
	if s.sessionCatalogDirtyGen == nil {
		s.sessionCatalogDirtyGen = map[string]uint64{}
	}
	if s.sessionCatalogDirtyPath == nil {
		s.sessionCatalogDirtyPath = map[string]string{}
	}
	s.sessionCatalogGenSeq++
	gen := s.sessionCatalogGenSeq
	s.sessionCatalogDirty[sessionID] = true
	s.sessionCatalogDirtyGen[sessionID] = gen
	s.sessionCatalogDirtyPath[sessionID] = catalogPath
	return gen
}

func (s *contextService) markStoreScanDirty(path string) uint64 {
	if s == nil || path == "" {
		return 0
	}
	catalogPath := s.sessionCatalogPath()
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	if s.sessionStoreScanDirty == nil {
		s.sessionStoreScanDirty = map[string]bool{}
	}
	if s.sessionStoreScanDirtyGen == nil {
		s.sessionStoreScanDirtyGen = map[string]uint64{}
	}
	if s.sessionStoreScanDirtyPath == nil {
		s.sessionStoreScanDirtyPath = map[string]string{}
	}
	s.sessionCatalogGenSeq++
	gen := s.sessionCatalogGenSeq
	s.sessionStoreScanDirty[path] = true
	s.sessionStoreScanDirtyGen[path] = gen
	s.sessionStoreScanDirtyPath[path] = catalogPath
	return gen
}

func (s *contextService) hasDirtyStoreScanState() bool {
	if s == nil {
		return false
	}
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	return len(s.sessionStoreScanDirty) > 0 || s.sessionStoreScanReset
}

func (s *contextService) markStoreScanReset() {
	if s == nil {
		return
	}
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	s.sessionCatalogGenSeq++
	s.sessionStoreScanReset = true
	s.sessionStoreScanResetGen = s.sessionCatalogGenSeq
}

// ensureSessionCatalogLoaded loads the catalog lazily once the runtime dir is
// known (socket setup assigns it after newContextService). All callers run on
// the serialized service loop.
func (s *contextService) ensureSessionCatalogLoaded() {
	s.ensureSessionCatalogLoadedWith(nil)
}

// ensureSessionCatalogLoadedForRefresh decodes persisted store-scan session
// payloads only for candidate stores whose live fingerprint matches the
// persisted row. Other persisted scan rows still load their fingerprints for
// pruning/invalidation.
func (s *contextService) ensureSessionCatalogLoadedForRefresh(live map[string]openCodeStoreScanState) {
	s.ensureSessionCatalogLoadedWith(live)
}

func (s *contextService) ensureSessionCatalogLoadedWith(live map[string]openCodeStoreScanState) {
	if s == nil || s.sessionCatalog != nil {
		return
	}
	s.sessionCatalog = map[string]*codeSessionCatalogEntry{}
	path := s.sessionCatalogPath()
	if path == "" {
		return
	}
	if state, ok := sessionCatalogSQLiteLoadStateForCandidates(path, live); ok {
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
			s.markStoreScanReset()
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
	loaded := false
	for key, e := range f.Entries {
		if e == nil || e.SessionID == "" || key != e.SessionID {
			continue
		}
		if len(e.Mounts) > 64 || len(e.MountRefs) > 64 {
			continue
		}
		s.sessionCatalog[e.SessionID] = sanitizeCatalogEntry(e)
		s.markSessionCatalogDirty(e.SessionID)
		loaded = true
	}
	if loaded {
		s.saveSessionCatalog()
	}
}

func sanitizeCatalogEntry(e *codeSessionCatalogEntry) *codeSessionCatalogEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.SessionID = sanitizeCatalogTextFast(cp.SessionID, 256)
	cp.ParentID = sanitizeCatalogTextFast(cp.ParentID, 256)
	cp.Lane = sanitizeCatalogTextFast(cp.Lane, 32)
	cp.LaneKind = sanitizeCatalogTextFast(cp.LaneKind, 32)
	cp.BufferID = sanitizeCatalogTextFast(cp.BufferID, 64)
	cp.WorkspaceID = sanitizeCatalogTextFast(cp.WorkspaceID, 64)
	cp.AdapterID = sanitizeCatalogTextFast(cp.AdapterID, 128)
	cp.Adapter = sanitizeCatalogTextFast(cp.Adapter, 128)
	cp.Work = sanitizeCatalogTextFast(cp.Work, 4096)
	cp.Title = sanitizeCatalogTextFast(cp.Title, 240)
	cp.Agent = sanitizeCatalogTextFast(cp.Agent, MaxOpenCodeCatalogID)
	cp.Model = sanitizeCatalogTextFast(cp.Model, MaxOpenCodeCatalogID)
	cp.Provider = sanitizeCatalogTextFast(cp.Provider, MaxOpenCodeCatalogID)
	cp.Variant = sanitizeCatalogTextFast(cp.Variant, 64)
	cp.FirstMessage = sanitizeCatalogTextFast(cp.FirstMessage, 240)
	cp.LastMessage = sanitizeCatalogTextFast(cp.LastMessage, 240)
	cp.Status = sanitizeCatalogTextFast(cp.Status, 32)
	cp.MountsHash = sanitizeCatalogTextFast(cp.MountsHash, 128)
	mounts := make([]containerMount, 0, len(cp.Mounts))
	for _, m := range cp.Mounts {
		p := sanitizeCatalogTextFast(m.Path, 4096)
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
		if r = sanitizeCatalogTextFast(r, 4096); r != "" {
			refs = append(refs, r)
		}
	}
	cp.MountRefs = refs
	return &cp
}

func (s *contextService) catalogSnapshotBatchLocked(path string) *catalogPersistBatch {
	if s.sessionCatalog == nil || path == "" {
		return nil
	}
	if s.sessionCatalogDirtyGen == nil {
		s.sessionCatalogDirtyGen = map[string]uint64{}
	}
	if s.sessionStoreScanDirtyGen == nil {
		s.sessionStoreScanDirtyGen = map[string]uint64{}
	}
	batch := &catalogPersistBatch{path: path}
	if len(s.sessionCatalogDirty) > 0 {
		entries := make(map[string]catalogPersistMutation, len(s.sessionCatalogDirty))
		for sid := range s.sessionCatalogDirty {
			if sid == "" {
				continue
			}
			if dirtyPath, ok := s.sessionCatalogDirtyPath[sid]; ok && dirtyPath != "" && dirtyPath != path {
				continue
			}
			gen := s.sessionCatalogDirtyGen[sid]
			if gen == 0 {
				s.sessionCatalogGenSeq++
				gen = s.sessionCatalogGenSeq
				s.sessionCatalogDirtyGen[sid] = gen
			}
			entries[sid] = catalogPersistMutation{entry: cloneCatalogEntry(s.sessionCatalog[sid]), gen: gen}
		}
		if len(entries) > 0 {
			batch.entries = entries
		}
	}
	if len(s.sessionStoreScanDirty) > 0 {
		scans := make(map[string]catalogPersistScanMutation, len(s.sessionStoreScanDirty))
		for storePath := range s.sessionStoreScanDirty {
			if storePath == "" {
				continue
			}
			if dirtyPath, ok := s.sessionStoreScanDirtyPath[storePath]; ok && dirtyPath != "" && dirtyPath != path {
				continue
			}
			gen := s.sessionStoreScanDirtyGen[storePath]
			if gen == 0 {
				s.sessionCatalogGenSeq++
				gen = s.sessionCatalogGenSeq
				s.sessionStoreScanDirtyGen[storePath] = gen
			}
			var entry *sessionStoreScanCacheEntry
			if cached, ok := s.sessionStoreScanCache[storePath]; ok {
				entry = cloneScanEntry(&cached)
			}
			scans[storePath] = catalogPersistScanMutation{entry: entry, gen: gen}
		}
		if len(scans) > 0 {
			batch.scans = scans
		}
	}
	if s.sessionStoreScanReset {
		gen := s.sessionStoreScanResetGen
		if gen == 0 {
			s.sessionCatalogGenSeq++
			gen = s.sessionCatalogGenSeq
			s.sessionStoreScanResetGen = gen
		}
		batch.scanReset = true
		batch.scanResetGen = gen
		batch.scansAll = make(map[string]sessionStoreScanCacheEntry, len(s.sessionStoreScanCache))
		for storePath, entry := range s.sessionStoreScanCache {
			if storePath == "" {
				continue
			}
			batch.scansAll[storePath] = *cloneScanEntry(&entry)
		}
	}
	if len(batch.entries) == 0 && len(batch.scans) == 0 && !batch.scanReset {
		return nil
	}
	return batch
}

// saveSessionCatalog schedules a coalesced background snapshot save. It never
// blocks the serialized service loop on filesystem fsync; explicit boundaries
// use flushSessionCatalog or closeSessionCatalogWriter.
func (s *contextService) saveSessionCatalog() {
	if s == nil {
		return
	}
	s.sessionCatalogStateMu.Lock()
	path := s.sessionCatalogPath()
	if s.sessionCatalog == nil || path == "" {
		p := s.sessionCatalogPersist
		s.sessionCatalogStateMu.Unlock()
		if path == "" && p != nil {
			s.closeSessionCatalogWriter()
		}
		return
	}
	batch := s.catalogSnapshotBatchLocked(path)
	if batch == nil {
		s.sessionCatalogStateMu.Unlock()
		return
	}
	p := s.ensureCatalogPersisterLocked()
	s.enqueueCatalogBatchLocked(p, batch)
	s.notifyCatalogPersistLocked(p)
	s.sessionCatalogStateMu.Unlock()
}

// scheduleCatalogEntryMutation enqueues one catalog upsert/delete (entry nil)
// captured on the service loop without copying the whole dirty map.
func (s *contextService) scheduleCatalogEntryMutation(sessionID string, entry *codeSessionCatalogEntry, gen uint64) {
	if s == nil || sessionID == "" {
		return
	}
	path := s.sessionCatalogPath()
	if path == "" {
		s.sessionCatalogStateMu.Lock()
		p := s.sessionCatalogPersist
		s.sessionCatalogStateMu.Unlock()
		if p != nil {
			s.closeSessionCatalogWriter()
		}
		return
	}
	batch := &catalogPersistBatch{
		path: path,
		entries: map[string]catalogPersistMutation{
			sessionID: {entry: cloneCatalogEntry(entry), gen: gen},
		},
	}
	s.sessionCatalogStateMu.Lock()
	p := s.ensureCatalogPersisterLocked()
	s.enqueueCatalogBatchLocked(p, batch)
	s.notifyCatalogPersistLocked(p)
	s.sessionCatalogStateMu.Unlock()
}

// flushSessionCatalog synchronously drains pending catalog/scan dirty state
// through the per-context writer and waits for the commit (or error). Dirty
// markers remain on failure so a later mutation/flush can retry.
func (s *contextService) flushSessionCatalog() error {
	if s == nil {
		return nil
	}
	s.sessionCatalogStateMu.Lock()
	path := s.sessionCatalogPath()
	var batch *catalogPersistBatch
	if s.sessionCatalog != nil && path != "" {
		batch = s.catalogSnapshotBatchLocked(path)
	}
	p := s.sessionCatalogPersist
	if p == nil && batch != nil {
		p = s.ensureCatalogPersisterLocked()
	}
	s.sessionCatalogStateMu.Unlock()
	if p == nil {
		return nil
	}
	req := catalogPersistSyncRequest{
		path:     path,
		snapshot: batch,
		done:     make(chan error, 1),
	}
	select {
	case p.syncCh <- req:
	case <-p.doneCh:
		return nil
	}
	select {
	case err := <-req.done:
		return err
	case <-p.doneCh:
		return nil
	}
}

func (s *contextService) closeSessionCatalogWriter() {
	if s == nil {
		return
	}
	_ = s.flushSessionCatalog()
	s.sessionCatalogStateMu.Lock()
	p := s.sessionCatalogPersist
	s.sessionCatalogPersist = nil
	s.sessionCatalogWriter = nil
	s.sessionCatalogStateMu.Unlock()
	if p != nil {
		p.stop()
	}
}

func stopCatalogTimer(t *time.Timer, c *<-chan time.Time) {
	if *c == nil {
		return
	}
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	*c = nil
}

func resetCatalogTimer(t *time.Timer, c *<-chan time.Time, d time.Duration) {
	if *c != nil {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}
	t.Reset(d)
	*c = t.C
}

func (p *sessionCatalogPersister) retryDelay() time.Duration {
	attempt := p.retryAttempt
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	d := sessionCatalogSaveRetryBase << uint(attempt-1)
	if d > sessionCatalogSaveRetryMax {
		d = sessionCatalogSaveRetryMax
	}
	return d
}

func (p *sessionCatalogPersister) writeBatch(batch *catalogPersistBatch) error {
	if batch == nil {
		return nil
	}
	p.svc.sessionCatalogStateMu.Lock()
	p.writeAttempts++
	p.svc.sessionCatalogStateMu.Unlock()
	dirty := make(map[string]bool, len(batch.entries))
	entries := make(map[string]*codeSessionCatalogEntry, len(batch.entries))
	for sid, m := range batch.entries {
		if sid == "" {
			continue
		}
		dirty[sid] = true
		if m.entry != nil {
			entries[sid] = m.entry
		}
	}
	var scanDirty map[string]bool
	scans := map[string]sessionStoreScanCacheEntry{}
	if len(batch.scans) > 0 {
		scanDirty = make(map[string]bool, len(batch.scans))
		for storePath, m := range batch.scans {
			if storePath == "" {
				continue
			}
			scanDirty[storePath] = true
			if m.entry != nil {
				scans[storePath] = *m.entry
			}
		}
	}
	if batch.scanReset {
		scans = make(map[string]sessionStoreScanCacheEntry, len(batch.scansAll))
		for storePath, entry := range batch.scansAll {
			if storePath != "" {
				scans[storePath] = entry
			}
		}
	}
	if len(dirty) == 0 && len(scanDirty) == 0 && !batch.scanReset {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(batch.path), 0o700); err != nil {
		return err
	}
	return p.writer.save(batch.path, dirty, entries, scanDirty, scans, batch.scanReset)
}

func (p *sessionCatalogPersister) clearDirty(batch *catalogPersistBatch) {
	if batch == nil {
		return
	}
	s := p.svc
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	for sid, m := range batch.entries {
		if s.sessionCatalogDirty[sid] && s.sessionCatalogDirtyGen[sid] == m.gen {
			delete(s.sessionCatalogDirty, sid)
			delete(s.sessionCatalogDirtyGen, sid)
			delete(s.sessionCatalogDirtyPath, sid)
		}
	}
	for storePath, m := range batch.scans {
		if s.sessionStoreScanDirty[storePath] && s.sessionStoreScanDirtyGen[storePath] == m.gen {
			delete(s.sessionStoreScanDirty, storePath)
			delete(s.sessionStoreScanDirtyGen, storePath)
			delete(s.sessionStoreScanDirtyPath, storePath)
		}
	}
	if batch.scanReset && s.sessionStoreScanReset && s.sessionStoreScanResetGen == batch.scanResetGen {
		s.sessionStoreScanReset = false
		s.sessionStoreScanResetGen = 0
	}
}

func (p *sessionCatalogPersister) requeueBatches(batches []*catalogPersistBatch) {
	if len(batches) == 0 {
		return
	}
	p.svc.sessionCatalogStateMu.Lock()
	for _, b := range batches {
		p.svc.enqueueCatalogBatchLocked(p, b)
	}
	p.svc.sessionCatalogStateMu.Unlock()
}

func (p *sessionCatalogPersister) flushAsync() bool {
	p.svc.sessionCatalogStateMu.Lock()
	queue := p.queue
	p.queue = nil
	p.svc.sessionCatalogStateMu.Unlock()
	if len(queue) == 0 {
		return false
	}
	for i, batch := range queue {
		if err := p.writeBatch(batch); err != nil {
			p.requeueBatches(append([]*catalogPersistBatch{batch}, queue[i+1:]...))
			p.retryAttempt++
			return true
		}
		p.clearDirty(batch)
	}
	p.retryAttempt = 0
	return false
}

func (p *sessionCatalogPersister) handleSync(req catalogPersistSyncRequest) (error, bool) {
	p.svc.sessionCatalogStateMu.Lock()
	queue := p.queue
	p.queue = nil
	p.svc.sessionCatalogStateMu.Unlock()
	var others, requeue []*catalogPersistBatch
	for _, batch := range queue {
		if batch.path != req.path {
			others = append(others, batch)
		}
		// Same-path pending batches are superseded by req.snapshot, which was
		// captured from the complete dirty maps at flush time.
	}
	var err error
	retry := false
	for _, batch := range others {
		if werr := p.writeBatch(batch); werr != nil {
			requeue = append(requeue, batch)
			retry = true
			if err == nil {
				err = werr
			}
		} else {
			p.clearDirty(batch)
		}
	}
	if req.snapshot != nil {
		if werr := p.writeBatch(req.snapshot); werr != nil {
			if err == nil {
				err = werr
			}
			if req.retryOnFailure {
				requeue = append(requeue, req.snapshot)
				retry = true
			}
		} else {
			p.clearDirty(req.snapshot)
		}
	}
	if len(requeue) > 0 {
		p.requeueBatches(requeue)
	}
	if err == nil {
		p.retryAttempt = 0
	}
	return err, retry
}

func (p *sessionCatalogPersister) run() {
	debounce := time.NewTimer(time.Hour)
	if !debounce.Stop() {
		select {
		case <-debounce.C:
		default:
		}
	}
	maxDelay := time.NewTimer(time.Hour)
	if !maxDelay.Stop() {
		select {
		case <-maxDelay.C:
		default:
		}
	}
	retry := time.NewTimer(time.Hour)
	if !retry.Stop() {
		select {
		case <-retry.C:
		default:
		}
	}
	var debounceC, maxC, retryC <-chan time.Time
	hasPending := func() bool {
		p.svc.sessionCatalogStateMu.Lock()
		n := len(p.queue)
		p.svc.sessionCatalogStateMu.Unlock()
		return n > 0
	}
	finish := func() {
		stopCatalogTimer(debounce, &debounceC)
		stopCatalogTimer(maxDelay, &maxC)
		stopCatalogTimer(retry, &retryC)
	}
	for {
		select {
		case <-p.wakeCh:
			if !hasPending() {
				continue
			}
			stopCatalogTimer(retry, &retryC)
			if debounceC != nil {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
			} else {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
			}
			if maxC == nil {
				resetCatalogTimer(maxDelay, &maxC, sessionCatalogSaveMaxDelay)
			}
		case req := <-p.syncCh:
			finish()
			err, retryOnFailure := p.handleSync(req)
			req.done <- err
			if retryOnFailure {
				p.retryAttempt++
				resetCatalogTimer(retry, &retryC, p.retryDelay())
			} else if hasPending() {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
				resetCatalogTimer(maxDelay, &maxC, sessionCatalogSaveMaxDelay)
			}
		case <-debounceC:
			debounceC = nil
			stopCatalogTimer(maxDelay, &maxC)
			failed := p.flushAsync()
			if failed {
				resetCatalogTimer(retry, &retryC, p.retryDelay())
			} else if hasPending() {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
				resetCatalogTimer(maxDelay, &maxC, sessionCatalogSaveMaxDelay)
			}
		case <-maxC:
			maxC = nil
			stopCatalogTimer(debounce, &debounceC)
			failed := p.flushAsync()
			if failed {
				resetCatalogTimer(retry, &retryC, p.retryDelay())
			} else if hasPending() {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
				resetCatalogTimer(maxDelay, &maxC, sessionCatalogSaveMaxDelay)
			}
		case <-retryC:
			retryC = nil
			stopCatalogTimer(debounce, &debounceC)
			stopCatalogTimer(maxDelay, &maxC)
			failed := p.flushAsync()
			if failed {
				resetCatalogTimer(retry, &retryC, p.retryDelay())
			} else if hasPending() {
				resetCatalogTimer(debounce, &debounceC, sessionCatalogSaveDebounce)
				resetCatalogTimer(maxDelay, &maxC, sessionCatalogSaveMaxDelay)
			}
		case <-p.stopCh:
			finish()
			p.writer.close()
			close(p.doneCh)
			return
		}
	}
}

func (p *sessionCatalogPersister) stop() {
	p.stopOnce.Do(func() { close(p.stopCh) })
	<-p.doneCh
}

func (s *contextService) catalogPersistWriteCount() int64 {
	if s == nil {
		return 0
	}
	s.sessionCatalogStateMu.Lock()
	defer s.sessionCatalogStateMu.Unlock()
	if s.sessionCatalogPersist == nil {
		return 0
	}
	return s.sessionCatalogPersist.writeAttempts
}

// catalogEntryValue returns a shallow value copy for refresh updates. Callers
// that replace slice fields assign new slices, so the catalog's backing arrays
// are never mutated in place; avoiding a per-row slice allocation keeps warm
// refreshes allocation-light.
func (s *contextService) catalogEntryValue(sessionID string) (codeSessionCatalogEntry, bool) {
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return codeSessionCatalogEntry{}, false
	}
	e := s.sessionCatalog[sessionID]
	if e == nil {
		return codeSessionCatalogEntry{}, false
	}
	return *e, true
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
	gen := s.markSessionCatalogDirty(clean.SessionID)
	s.scheduleCatalogEntryMutation(clean.SessionID, clean, gen)
}

func (s *contextService) catalogRemove(sessionIDs ...string) bool {
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return false
	}
	removed := false
	mutations := map[string]uint64{}
	for _, sid := range sessionIDs {
		if sid == "" {
			continue
		}
		if _, ok := s.sessionCatalog[sid]; ok {
			delete(s.sessionCatalog, sid)
			removed = true
			mutations[sid] = s.markSessionCatalogDirty(sid)
		}
		for id, e := range s.sessionCatalog {
			if e != nil && e.ParentID == sid {
				delete(s.sessionCatalog, id)
				removed = true
				mutations[id] = s.markSessionCatalogDirty(id)
			}
		}
	}
	for sid, gen := range mutations {
		s.scheduleCatalogEntryMutation(sid, nil, gen)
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
	mutations := map[string]uint64{}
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
			clean := sanitizeCatalogEntry(ce)
			s.sessionCatalog[clean.SessionID] = clean
			mutations[clean.SessionID] = s.markSessionCatalogDirty(clean.SessionID)
			changed = true
		}
	}
	if changed {
		for sid, gen := range mutations {
			s.scheduleCatalogEntryMutation(sid, s.sessionCatalog[sid], gen)
		}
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
	clean := sanitizeCatalogEntry(ce)
	s.sessionCatalog[sid] = clean
	gen := s.markSessionCatalogDirty(sid)
	s.scheduleCatalogEntryMutation(sid, clean, gen)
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
