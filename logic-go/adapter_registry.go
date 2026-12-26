package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	legacyPrimaryAdapterID = "default"
	adapterManifestMaxSize = 1 << 20
	maxAdapterManifestList = 64
)

type adapterManifestEntry struct {
	ID              string   `json:"id"`
	Name            string   `json:"name,omitempty"`
	URL             string   `json:"url,omitempty"`
	TokenEnv        string   `json:"token_env,omitempty"`
	Fixture         string   `json:"fixture,omitempty"`
	Sessions        []string `json:"sessions,omitempty"`
	ReattachDelayMs *int     `json:"reattach_delay_ms,omitempty"`
}

type adapterManifest struct {
	Adapters []adapterManifestEntry `json:"adapters"`
}

func validAdapterID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9')
		if i > 0 {
			ok = ok || r == '.' || r == '_' || r == '-'
		}
		if ok == false {
			return false
		}
	}
	return true
}

func validAdapterText(v string, max int) bool {
	if len(v) > max {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func loadAdapterManifest(path string) (*adapterManifest, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read adapters manifest: %s", StrerrorLike(err))
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("adapters manifest is not a regular file")
	}
	if fi.Size() > adapterManifestMaxSize {
		return nil, fmt.Errorf("adapters manifest is too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read adapters manifest: %s", StrerrorLike(err))
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var mf adapterManifest
	if err := dec.Decode(&mf); err != nil {
		return nil, fmt.Errorf("invalid adapters manifest: %s", TruncBytes(err.Error(), 160))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid adapters manifest: trailing data")
	}
	if len(mf.Adapters) == 0 {
		return nil, fmt.Errorf("adapters manifest must define at least one adapter")
	}
	if len(mf.Adapters) > maxAdapterManifestList {
		return nil, fmt.Errorf("adapters manifest has too many adapters (max %d)", maxAdapterManifestList)
	}
	seen := make(map[string]bool, len(mf.Adapters))
	for i := range mf.Adapters {
		a := &mf.Adapters[i]
		if validAdapterID(a.ID) == false {
			return nil, fmt.Errorf("adapter %d: invalid id (use letters, digits, . _ -; max 64)", i)
		}
		if seen[a.ID] {
			return nil, fmt.Errorf("duplicate adapter id: %s", a.ID)
		}
		seen[a.ID] = true
		a.Name = strings.TrimSpace(a.Name)
		if a.Name == "" {
			a.Name = a.ID
		}
		if validAdapterText(a.Name, 128) == false {
			return nil, fmt.Errorf("adapter %s: invalid name", a.ID)
		}
		a.URL = strings.TrimSpace(a.URL)
		a.TokenEnv = strings.TrimSpace(a.TokenEnv)
		a.Fixture = strings.TrimSpace(a.Fixture)
		if a.URL == "" && a.Fixture == "" {
			return nil, fmt.Errorf("adapter %s: needs url or fixture", a.ID)
		}
		if a.URL != "" && a.Fixture != "" {
			return nil, fmt.Errorf("adapter %s: choose one of url or fixture", a.ID)
		}
		if a.TokenEnv != "" && a.URL == "" {
			return nil, fmt.Errorf("adapter %s: token_env needs url", a.ID)
		}
		if a.TokenEnv != "" && (validAdapterText(a.TokenEnv, 128) == false || strings.ContainsAny(a.TokenEnv, "=")) {
			return nil, fmt.Errorf("adapter %s: invalid token_env name", a.ID)
		}
		if a.URL != "" {
			if _, err := ValidateOpenCodeURL(a.URL); err != nil {
				return nil, fmt.Errorf("adapter %s: %s", a.ID, err.Error())
			}
		}
		for _, sid := range a.Sessions {
			if validRestoreIdentifier(sid) == false {
				return nil, fmt.Errorf("adapter %s: invalid session id", a.ID)
			}
		}
		if a.ReattachDelayMs != nil && *a.ReattachDelayMs < 0 {
			return nil, fmt.Errorf("adapter %s: reattach_delay_ms must be non-negative", a.ID)
		}
	}
	return &mf, nil
}

type adapterEntry struct {
	ID            string
	Name          string
	Adapter       OpenCodeAdapter
	Legacy        bool
	Dynamic       bool
	BufferID      string
	Failed        string
	ReattachDelay time.Duration
	ImportLimit   int
	// Model context-window limits remembered from the adapter catalog (keyed
	// by provider/model and bare model); used for Code under-bar context %.
	modelContextLimits map[string]int64
}

type adapterDiagnosticsProvider interface {
	Diagnostics() map[string]any
}

func (e *adapterEntry) displayName() string {
	if e == nil {
		return ""
	}
	if e.Name != "" {
		return e.Name
	}
	if e.Adapter != nil {
		return e.Adapter.Name()
	}
	return e.ID
}

type adapterRegistry struct {
	entries  map[string]*adapterEntry
	order    []string
	primary  string
	manifest bool
}

func newAdapterRegistry() *adapterRegistry {
	return &adapterRegistry{entries: make(map[string]*adapterEntry)}
}

func (r *adapterRegistry) add(e *adapterEntry) {
	if r == nil || e == nil {
		return
	}
	r.entries[e.ID] = e
	r.order = append(r.order, e.ID)
}

func (r *adapterRegistry) get(id string) *adapterEntry {
	if r == nil {
		return nil
	}
	return r.entries[id]
}

func (r *adapterRegistry) primaryEntry() *adapterEntry {
	if r == nil || r.primary == "" {
		return nil
	}
	return r.entries[r.primary]
}

func (r *adapterRegistry) hasAnyLive() bool {
	if r == nil {
		return false
	}
	for _, id := range r.order {
		if e := r.entries[id]; e != nil && e.Adapter != nil {
			return true
		}
	}
	return false
}

func (r *adapterRegistry) hasDynamic() bool {
	if r == nil {
		return false
	}
	for _, id := range r.order {
		if e := r.entries[id]; e != nil && e.Dynamic {
			return true
		}
	}
	return false
}

func (r *adapterRegistry) staticConfigured() bool {
	if r == nil {
		return false
	}
	if r.manifest {
		return true
	}
	for _, id := range r.order {
		if e := r.entries[id]; e != nil && e.Legacy {
			return true
		}
	}
	return false
}

func (r *adapterRegistry) remove(id string) *adapterEntry {
	if r == nil {
		return nil
	}
	e := r.entries[id]
	if e == nil {
		return nil
	}
	delete(r.entries, id)
	keep := r.order[:0]
	for _, oid := range r.order {
		if oid != id {
			keep = append(keep, oid)
		}
	}
	r.order = keep
	if r.primary == id {
		r.primary = ""
		if len(r.order) > 0 {
			r.primary = r.order[0]
		}
	}
	return e
}

func (s *contextService) primaryAdapterID() string {
	if s.adapters != nil && s.adapters.primary != "" {
		return s.adapters.primary
	}
	return legacyPrimaryAdapterID
}

func (s *contextService) primaryAdapterName() string {
	if s.adapters != nil {
		if e := s.adapters.primaryEntry(); e != nil {
			return e.displayName()
		}
	}
	if s.vm != nil {
		return s.vm.adapterName
	}
	return ""
}

func (s *contextService) adapterEntryForID(id string) *adapterEntry {
	if s.adapters == nil {
		return nil
	}
	return s.adapters.get(id)
}

func (s *contextService) adapterDisplayNameForID(id string) string {
	if e := s.adapterEntryForID(id); e != nil {
		return e.displayName()
	}
	if s.vm != nil && s.vm.adapterName != "" && id == s.primaryAdapterID() {
		return s.vm.adapterName
	}
	return id
}

func extAdapterRef(ext *externalViewState) string {
	if ext == nil {
		return ""
	}
	if ext.adapterRef != "" {
		return ext.adapterRef
	}
	return ext.AdapterID
}

func (s *contextService) adapterRefForExt(ext *externalViewState) string {
	ref := extAdapterRef(ext)
	if ref != "" {
		return ref
	}
	return s.primaryAdapterID()
}

func (s *contextService) extAdapterRefField(ext *externalViewState) string {
	if ext == nil {
		return ""
	}
	if ext.AdapterID != "" {
		return s.adapterRefForExt(ext)
	}
	return ""
}

func (s *contextService) exposeAdapterID(ext *externalViewState) {
	if ext == nil {
		return
	}
	if ext.BufferID != "" || (s.adapters != nil && s.adapters.manifest) {
		ext.AdapterID = s.adapterRefForExt(ext)
	} else {
		ext.AdapterID = ""
	}
}

func (r *adapterRegistry) manifestMode() bool {
	return r != nil && r.manifest
}

func (s *contextService) closeAdapters() {
	if s.adapters == nil {
		return
	}
	for _, id := range s.adapters.order {
		if e := s.adapters.entries[id]; e != nil && e.Adapter != nil {
			e.Adapter.Close()
		}
	}
}

func sanitizeAdapterConfigError(msg string) string {
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.TrimSpace(msg)
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// resolveRestoredAdapterRef resolves a saved adapter ref deterministically.
// Explicit IDs win only when the same string is not also another adapter's
// display name; an ID/display-name alias collision is reported as ambiguous
// instead of silently routing to the wrong adapter. Legacy single-adapter
// aliases continue to resolve to the primary adapter.
func (s *contextService) resolveRestoredAdapterRef(raw string) (string, bool, bool) {
	reg := s.adapters
	if reg == nil || len(reg.order) == 0 {
		return "", false, false
	}
	if raw == "" {
		return reg.primary, true, false
	}
	var nameMatches []string
	for _, id := range reg.order {
		e := reg.get(id)
		if e == nil {
			continue
		}
		if e.Name == raw || (e.Adapter != nil && e.Adapter.Name() == raw) {
			nameMatches = append(nameMatches, id)
		}
	}
	if reg.get(raw) != nil {
		for _, id := range nameMatches {
			if id != raw {
				return "", false, true
			}
		}
		return raw, true, false
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], true, false
	}
	if len(nameMatches) > 1 {
		return "", false, true
	}
	if !reg.manifest {
		return reg.primary, true, false
	}
	if len(reg.order) == 1 && (raw == "opencode" || raw == "fake-opencode" || raw == "http-opencode") {
		return reg.primary, true, false
	}
	return "", false, false
}

func (s *contextService) rebindRestoredExternalAdapters() error {
	if s.vm == nil {
		return nil
	}
	reg := s.adapters
	seen := make(map[string]string)
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		if ext.BufferID != "" {
			continue
		}
		raw := extAdapterRef(ext)
		id, ok, ambiguous := s.resolveRestoredAdapterRef(raw)
		if ambiguous {
			return fmt.Errorf("ambiguous restore adapter reference: %s", TruncBytes(raw, 80))
		}
		if ok {
			ext.adapterRef = id
			if e := s.adapterEntryForID(id); e != nil {
				ext.Adapter = e.displayName()
			}
			ext.AdapterID = ""
			if reg != nil && reg.manifest {
				ext.AdapterID = id
			}
			key := externalLookupKey(id, ext.SessionID)
			if prev, dup := seen[key]; dup {
				return fmt.Errorf("duplicate restore session id: %s (views %s and %s)",
					TruncBytes(ext.SessionID, 80), TruncBytes(prev, 40), TruncBytes(rec.ID, 40))
			}
			seen[key] = rec.ID
		} else {
			ext.adapterRef = raw
			if ext.Adapter == "" {
				ext.Adapter = raw
			}
			ext.AdapterID = ""
			if reg != nil && reg.manifest {
				ext.AdapterID = raw
			}
		}
	}
	s.vm.rebuildExternalIndex()
	return nil
}

func (s *contextService) markRestoredAdapterErrors() {
	if s.vm == nil {
		return
	}
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		if ext.Reattach != "pending" || ext.BufferID != "" {
			continue
		}
		id := s.adapterRefForExt(ext)
		e := s.adapterEntryForID(id)
		if e == nil {
			s.markReattachError(rec,
				"opencode session "+ext.SessionID+" adapter "+TruncBytes(id, 64)+" is not configured to reattach")
			continue
		}
		if e.Adapter == nil {
			msg := "opencode session " + ext.SessionID + " adapter " + id + " unavailable"
			if e.Failed != "" {
				msg += ": " + e.Failed
			}
			s.markReattachError(rec, msg)
		}
	}
}

func adapterDiagnosticsForEntry(e *adapterEntry) map[string]any {
	diag := map[string]any{
		"state":               "ok",
		"last_error":          "",
		"sessions_discovered": 0,
		"sessions_imported":   0,
		"sessions_skipped":    0,
		"import_limit":        0,
		"sse_state":           "not_applicable",
		"sse_reconnects":      0,
	}
	if e == nil {
		return diag
	}
	diag["import_limit"] = e.ImportLimit
	if e.Adapter == nil {
		diag["state"] = "error"
		if e.Failed != "" {
			diag["last_error"] = e.Failed
		}
		return diag
	}
	if p, ok := e.Adapter.(adapterDiagnosticsProvider); ok {
		for k, v := range p.Diagnostics() {
			diag[k] = v
		}
	}
	return diag
}

func (s *contextService) adapterStatusRow(e *adapterEntry) map[string]any {
	if e == nil {
		return nil
	}
	row := map[string]any{
		"id":      e.ID,
		"name":    e.displayName(),
		"primary": s.adapters != nil && e.ID == s.adapters.primary,
	}
	if e.Dynamic {
		row["dynamic"] = true
		row["buffer_id"] = e.BufferID
	}
	if e.Adapter != nil {
		row["status"] = "ok"
		row["calls"] = e.Adapter.CallCount()
	} else {
		row["status"] = "error"
		if e.Failed != "" {
			row["error"] = e.Failed
		}
	}
	for k, v := range adapterDiagnosticsForEntry(e) {
		row[k] = v
	}
	return row
}

func (s *contextService) adapterStatusList() []map[string]any {
	out := []map[string]any{}
	if s.adapters == nil {
		return out
	}
	for _, id := range s.adapters.order {
		e := s.adapters.entries[id]
		if e == nil {
			continue
		}
		row := s.adapterStatusRow(e)
		if row != nil {
			out = append(out, row)
		}
	}
	return out
}

func (s *contextService) adapterSelectors(req *JsonVal) (id string, present bool, code string, msg string) {
	a := jsonGet(req, "adapter")
	b := jsonGet(req, "adapter_id")
	var av, bv string
	hasA, hasB := false, false
	if a != nil && a.Kind != JSONNull {
		if a.Kind != JSONString || strings.TrimSpace(a.Str) == "" {
			return "", false, "invalid_request", "adapter must be a non-empty string"
		}
		av = a.Str
		hasA = true
	}
	if b != nil && b.Kind != JSONNull {
		if b.Kind != JSONString || strings.TrimSpace(b.Str) == "" {
			return "", false, "invalid_request", "adapter_id must be a non-empty string"
		}
		bv = b.Str
		hasB = true
	}
	if hasA && hasB && av != bv {
		return "", false, "invalid_request", "adapter and adapter_id disagree"
	}
	if hasA {
		return av, true, "", ""
	}
	if hasB {
		return bv, true, "", ""
	}
	return "", false, "", ""
}

func (s *contextService) lookupAdapterID(id string) (*adapterEntry, string, string) {
	e := s.adapterEntryForID(id)
	if e == nil {
		return nil, "adapter_not_found", "unknown opencode adapter: " + TruncBytes(id, 80)
	}
	return e, "", ""
}

func (s *contextService) resolveExternalSessionTarget(req *JsonVal, sessionID string) (*serviceViewRec, string, string) {
	id, present, code, msg := s.adapterSelectors(req)
	if code != "" {
		return nil, code, msg
	}
	if present {
		if _, c, m := s.lookupAdapterID(id); c != "" {
			return nil, c, m
		}
		rec := s.vm.findExternal(id, sessionID)
		if rec == nil || rec.External == nil {
			return nil, "session_not_found", "unknown opencode session: " + sessionID
		}
		return rec, "", ""
	}
	matches := s.vm.findExternalBySession(sessionID)
	if len(matches) == 0 {
		return nil, "session_not_found", "unknown opencode session: " + sessionID
	}
	if len(matches) > 1 {
		return nil, "session_ambiguous",
			"opencode session " + sessionID + " exists on multiple adapters; specify adapter"
	}
	return matches[0], "", ""
}

func (s *contextService) resolveExplicitAdapter(id string) (*adapterEntry, string, string) {
	e := s.adapterEntryForID(id)
	if e == nil {
		return nil, "adapter_not_found", "unknown opencode adapter: " + TruncBytes(id, 80)
	}
	if e.Adapter == nil {
		msg := "opencode adapter " + e.ID + " is unavailable"
		if e.Failed != "" {
			msg += ": " + e.Failed
		}
		return nil, "adapter_unavailable", msg
	}
	return e, "", ""
}

func (s *contextService) adapterForRec(rec *serviceViewRec, op string) (*adapterEntry, string, string) {
	id := ""
	if rec != nil && rec.External != nil {
		id = s.adapterRefForExt(rec.External)
	}
	if s.adapters == nil || len(s.adapters.order) == 0 {
		return nil, "code_unavailable", "no opencode adapter configured for this context"
	}
	e := s.adapterEntryForID(id)
	if e == nil {
		return nil, "adapter_not_found", "opencode adapter " + TruncBytes(id, 80) + " is not configured"
	}
	if e.Adapter == nil {
		msg := "opencode adapter " + e.ID + " is unavailable"
		if e.Failed != "" {
			msg += ": " + e.Failed
		}
		return nil, "adapter_unavailable", msg
	}
	return e, "", ""
}

func (s *contextService) adapterEmitFunc(adapterID string) func(OpenCodeEvent) {
	return func(ev OpenCodeEvent) {
		ev.AdapterID = adapterID
		s.enqueueExternalEventDropOldest(ev)
	}
}

func (s *contextService) enqueueExternalEventDropOldest(ev OpenCodeEvent) {
	if s.extEvents == nil {
		return
	}
	// The queue never drops adapter events; bursts are coalesced into one
	// published snapshot by the serialized context loop (todo 025).
	s.extEvents.push(ev)
}

func (s *contextService) configureManifestAdapters(opts OpenCodeAdapterOptions) error {
	mf, err := loadAdapterManifest(opts.ManifestPath)
	if err != nil {
		return err
	}
	reg := newAdapterRegistry()
	reg.manifest = true
	reg.primary = mf.Adapters[0].ID
	for i := range mf.Adapters {
		m := mf.Adapters[i]
		delayMs := int(s.reattachDelay / time.Millisecond)
		if m.ReattachDelayMs != nil {
			delayMs = *m.ReattachDelayMs
		}
		var a OpenCodeAdapter
		var aerr error
		if m.Fixture != "" {
			var fa *fixtureAdapter
			fa, aerr = newFixtureAdapterWithOptions(m.Fixture, m.Name, m.Sessions)
			if fa != nil {
				fa.importLimit = opts.effectiveImportLimit()
			}
			a = fa
		} else {
			a, aerr = newHTTPOpenCodeAdapterNamed(m.URL, m.Name, m.TokenEnv, opts.workRoot, m.Sessions, delayMs, opts.effectiveImportLimit())
		}
		e := &adapterEntry{
			ID:            m.ID,
			Name:          m.Name,
			Adapter:       a,
			ReattachDelay: time.Duration(delayMs) * time.Millisecond,
			ImportLimit:   opts.effectiveImportLimit(),
		}
		if aerr != nil {
			e.Failed = sanitizeAdapterConfigError(aerr.Error())
			e.Adapter = nil
		}
		reg.add(e)
		s.seedAdapterModelLimits(e)
	}
	s.adapters = reg
	if e := reg.primaryEntry(); e != nil {
		s.vm.adapterName = e.displayName()
	}
	if reg.hasAnyLive() {
		s.extEvents = newExternalEventQueue()
	}
	if s.restoreLoaded {
		if err := s.rebindRestoredExternalAdapters(); err != nil {
			return err
		}
		s.markRestoredAdapterErrors()
	} else {
		for _, id := range reg.order {
			e := reg.get(id)
			if e == nil || e.Adapter == nil {
				continue
			}
			for _, ev := range e.Adapter.InitialEvents() {
				ev.AdapterID = id
				s.applyOpenCodeEvent(ev, false)
			}
		}
	}
	for _, id := range reg.order {
		e := reg.get(id)
		if e == nil || e.Adapter == nil {
			continue
		}
		emit := s.adapterEmitFunc(id)
		restored := s.restoredPendingSessionsFor(id)
		if s.restoreLoaded && len(restored) > 0 {
			if h, ok := e.Adapter.(restoringOpenCodeAdapter); ok {
				s.startRestoredHTTPAdapter(h, id, restored, emit)
			} else {
				e.Adapter.Start(emit)
				s.scheduleFixtureReattach(id, e.Adapter, restored, emit, e.ReattachDelay)
			}
			s.scheduleAdapterReattachTimeout(id)
		} else {
			e.Adapter.Start(emit)
		}
	}
	return nil
}

func sortedStringKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
