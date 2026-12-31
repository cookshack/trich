package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validBufferID(id string) bool {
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

func dynamicAdapterID(bufferID string) string {
	id := "buf-" + bufferID
	if validAdapterID(id) {
		return id
	}
	return "buf-" + sha256HexBytes([]byte(bufferID))[:24]
}

func dynamicDisplayName(bufferID string) string {
	s := strings.TrimSpace("opencode-" + bufferID)
	if len(s) > 128 {
		s = s[:128]
	}
	if s == "" {
		s = "opencode-container"
	}
	return s
}

func validBufferWorkRel(work string) bool {
	if work == "" || len(work) > 4096 {
		return false
	}
	if servicePathHasControl(work) || strings.ContainsAny(work, "\r\n\x00") {
		return false
	}
	if work == "." {
		return true
	}
	if filepath.IsAbs(work) || strings.HasPrefix(work, "/") || strings.HasPrefix(work, "\\") {
		// Current dirs are absolute; reject filesystem root as a container cwd
		// mount target and otherwise allow any normalized absolute directory.
		return pathAttemptOK(work)
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(work)))
	if clean == "." {
		return true
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	return relPathOK(clean) && sliceSafeRelPath(clean)
}

func validMountRef(ref string) bool {
	if ref == "" || len(ref) > 256 || servicePathHasControl(ref) {
		return false
	}
	if strings.HasPrefix(ref, "/") || strings.ContainsAny(ref, "\\\x00\r\n") ||
		strings.Contains(ref, "://") || strings.Contains(ref, "..") {
		return false
	}
	return strings.HasPrefix(ref, "l:") || strings.HasPrefix(ref, "h:")
}

func validContainerRefValue(ref string) bool {
	if ref == "" || len(ref) > 256 || servicePathHasControl(ref) {
		return false
	}
	if strings.ContainsAny(ref, "/\\\x00\r\n") || strings.Contains(ref, "://") ||
		strings.HasPrefix(ref, "/") {
		return false
	}
	return true
}

func containerNameValid(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-'
		if i == 0 {
			ok = (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		}
		if ok == false {
			return false
		}
	}
	return true
}

func validateLoopbackURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 512 {
		return "", fmt.Errorf("invalid loopback url")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Host == "" {
		return "", fmt.Errorf("invalid loopback url")
	}
	if u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("invalid loopback url")
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return "", fmt.Errorf("invalid loopback url")
	}
	port := u.Port()
	if port == "" {
		return "", fmt.Errorf("invalid loopback url")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("invalid loopback url")
	}
	return strings.TrimRight("http://"+u.Host, "/"), nil
}

type containerBuffer struct {
	BufferID        string
	WorkspaceID     string
	AdapterID       string
	DisplayName     string
	WorkRel         string
	WorkAbs         string
	Mounts          []containerMount
	MountsHash      string
	MountRefs       []string
	Container       string
	ContainerID     string
	Runtime         string
	Version         string
	SessionID       string
	Placeholder     string
	ViewID          string
	ViewIDs         []string
	SessionIDs      []string
	ContainerRef    string
	Title           string
	Agent           string
	Model           string
	Provider        string
	Variant         string
	Pending         bool
	Creating        bool
	State           string
	ErrorMsg        string
	Secrets         []string
	Prompts         []containerPendingPrompt
	NetStale        bool
	NetFingerprint  string
	Restarting      bool
	closed          bool
	Reopening       bool
	ReopenSessionID string
	cancel          context.CancelFunc
	opDone          chan struct{}
}

type containerPendingPrompt struct {
	Text     string
	Delivery string
	Agent    string
}

type containerEvent struct {
	Kind       string
	Entry      *containerBuffer
	Resp       *containerSupervisorResponse
	SupErr     *supervisorError
	Result     AdapterResult
	Err        error
	Message    string
	Mounts     []containerMount
	MountsHash string
	// closed-delete completion payload (catalog entry to restore on failure).
	ClosedDeleteEntry *codeSessionCatalogEntry
	ClosedDeleteErr   string
}

func (s *contextService) containerEntry(bufferID string) *containerBuffer {
	if s == nil || s.containers == nil {
		return nil
	}
	return s.containers[bufferID]
}

func (s *contextService) staticAdaptersConfigured() bool {
	return s.adapters != nil && s.adapters.staticConfigured()
}

func (s *contextService) ensureExtEvents() {
	if s.extEvents == nil {
		s.extEvents = newExternalEventQueue()
	}
}

func (s *contextService) configureContainers(opts OpenCodeAdapterOptions) {
	timeoutMs := opts.ContainerTimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = DefaultContainerTimeoutMs
	}
	cfg := containerConfig{
		supervisorPath:  opts.SupervisorPath,
		runtimeKind:     opts.RuntimeKind,
		image:           opts.Image,
		mountsExtra:     opts.MountsExtra,
		timeout:         time.Duration(timeoutMs) * time.Millisecond,
		timeoutMs:       timeoutMs,
		mountsFixture:   opts.MountsFixture,
		reattachDelayMs: int(s.reattachDelay / 1e6),
	}
	if cfg.runtimeKind == "" {
		cfg.runtimeKind = "auto"
	}
	if cfg.image == "" {
		cfg.image = "trich-code"
	}
	s.containerCfg = cfg
	s.supervisor = newSupervisorClient(cfg)
	if s.containers == nil {
		s.containers = make(map[string]*containerBuffer)
	}
	if s.restoreLoaded {
		s.scheduleRestoredContainers()
	}
}

func (s *contextService) canonicalCwd(raw string) (string, string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "."
	}
	if servicePathHasControl(raw) || len(raw) > 4096 {
		return "", "invalid_request", "cwd must be a valid directory path"
	}
	clean := filepath.Clean(filepath.FromSlash(raw))
	var abs string
	if filepath.IsAbs(clean) {
		abs = clean
	} else {
		base := ""
		if rec := s.activeViewRec(); rec != nil {
			base = s.viewCurrentDirAttempt(rec)
		}
		if base == "" || !filepath.IsAbs(filepath.FromSlash(base)) {
			if lb := s.legacyBaseCwd(); lb != "" {
				base = resolveWorkPath(lb, ".")
			}
		}
		if base == "" || !filepath.IsAbs(filepath.FromSlash(base)) {
			return "", "no_buffer", "no active buffer current directory"
		}
		abs = filepath.Join(filepath.FromSlash(base), clean)
	}
	if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		abs = resolved
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.IsDir() {
		return "", "invalid_request", "cwd must be an existing directory: " + TruncBytes(raw, 120)
	}
	return filepath.ToSlash(filepath.Clean(abs)), "", ""
}

// resolveWorkDir resolves a Code buffer cwd. Every buffer has an absolute cwd;
// there is no context workspace root or containment check. Relative request
// paths resolve against the active buffer's cwd (legacy fixture tests may use
// the explicit fixture base).
func (s *contextService) resolveWorkDir(raw string) (string, string, string, string) {
	abs, code, msg := s.canonicalCwd(raw)
	if code != "" {
		return "", "", code, msg
	}
	return abs, abs, "", ""
}

func (s *contextService) handleCodeMountsOp(req *JsonVal, id any, audit *auditMeta) {
	if s.supervisor == nil {
		s.respondError(id, "supervisor_unavailable", "container supervisor is not available", audit,
			map[string]any{"op": "code-mounts"})
		return
	}
	rawWork := "."
	if v := jsonGet(req, "work"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "work must be a string", audit, nil)
			return
		}
		rawWork = v.Str
	}
	abs, code, msg := s.canonicalCwd(rawWork)
	if code != "" {
		s.respondError(id, code, msg, audit, map[string]any{"op": "code-mounts"})
		return
	}
	cands, serr := s.supervisor.listMountCandidates(context.Background(), abs)
	if serr != nil {
		s.respondError(id, serr.code, serr.message, audit, map[string]any{"op": "code-mounts"})
		return
	}
	out := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		out = append(out, map[string]any{
			"path": c.Path, "label": c.Label, "ro": c.Ro, "value": c.Value,
		})
	}
	defaults := []string{}
	for _, c := range defaultMountCandidates(cands, abs) {
		defaults = append(defaults, c.Path)
	}
	createMode := "unavailable"
	if s.supervisor != nil && s.supervisor.available() {
		if s.staticAdaptersConfigured() {
			createMode = "static"
		} else {
			createMode = "container"
		}
	} else if s.staticAdaptersConfigured() {
		createMode = "static"
	}
	s.respond(id, map[string]any{
		"ok":          true,
		"work":        abs,
		"candidates":  out,
		"defaults":    defaults,
		"create_mode": createMode,
		"container":   createMode == "container",
	}, audit)
}

func defaultMountCandidates(cands []mountCandidate, workAbs string) []mountCandidate {
	work := filepath.Clean(workAbs)
	out := make([]mountCandidate, 0, len(cands))
	for _, c := range cands {
		if c.Value == 0 {
			continue
		}
		if filepath.Clean(c.Path) == work {
			continue
		}
		out = append(out, c)
	}
	return out
}

func parseRequestedMounts(req *JsonVal) ([]string, bool, string, string) {
	v := jsonGet(req, "mounts")
	if v == nil || v.Kind == JSONNull {
		return []string{}, false, "", ""
	}
	if v.Kind != JSONArray {
		return nil, true, "invalid_request", "mounts must be an array of paths"
	}
	out := []string{}
	for _, it := range v.Items {
		path := ""
		switch it.Kind {
		case JSONString:
			path = it.Str
		case JSONObject:
			pv := jsonGet(it, "path")
			if pv == nil || pv.Kind != JSONString {
				return nil, true, "invalid_request", "mounts entries must be path strings"
			}
			path = pv.Str
		default:
			return nil, true, "invalid_request", "mounts entries must be path strings"
		}
		if strings.TrimSpace(path) == "" || len(path) > 4096 || servicePathHasControl(path) {
			return nil, true, "invalid_request", "invalid mount path"
		}
		normSlash := filepath.ToSlash(filepath.FromSlash(path))
		for _, seg := range strings.Split(normSlash, "/") {
			if seg == ".." {
				return nil, true, "invalid_request", "invalid mount path"
			}
		}
		out = append(out, path)
	}
	return out, true, "", ""
}

func mountRefForCandidate(c mountCandidate) string {
	label := strings.TrimSpace(c.Label)
	if label != "" && len(label) <= 200 && !filepath.IsAbs(label) &&
		!strings.HasPrefix(label, "/") && !strings.HasPrefix(label, "\\") &&
		!strings.ContainsAny(label, "\\\x00\r\n") && !strings.Contains(label, "://") &&
		!strings.Contains(label, "..") {
		return "l:" + label
	}
	return "h:" + sha256HexBytes([]byte(c.Path))[:24]
}

func (s *contextService) selectContainerMounts(req *JsonVal, workRel, workAbs string) ([]containerMount, []string, string, string) {
	requested, present, code, msg := parseRequestedMounts(req)
	if code != "" {
		return nil, nil, code, msg
	}
	cands, serr := s.supervisor.listMountCandidates(context.Background(), workAbs)
	if serr != nil {
		return nil, nil, serr.code, serr.message
	}
	byPath := make(map[string]mountCandidate, len(cands))
	for _, c := range cands {
		byPath[filepath.Clean(c.Path)] = c
	}
	seen := map[string]bool{}
	selected := make([]mountCandidate, 0, len(cands))
	if present {
		for _, reqPath := range requested {
			norm := filepath.Clean(reqPath)
			c, ok := byPath[norm]
			if ok == false {
				return nil, nil, "invalid_request", "mount is not in the current candidate list"
			}
			if seen[c.Path] {
				continue
			}
			seen[c.Path] = true
			selected = append(selected, c)
		}
	} else {
		// mounts omitted/null selects Trich's default candidates (value != 0,
		// excluding the workspace); explicit [] selects none.
		for _, c := range defaultMountCandidates(cands, workAbs) {
			if seen[c.Path] {
				continue
			}
			seen[c.Path] = true
			selected = append(selected, c)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	mounts := make([]containerMount, 0, len(selected))
	refs := make([]string, 0, len(selected))
	for _, c := range selected {
		ro := 0
		if c.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: c.Path, Ro: ro})
		refs = append(refs, mountRefForCandidate(c))
	}
	return mounts, refs, "", ""
}

func resolveMountRefs(refs []string, cands []mountCandidate) ([]containerMount, error) {
	if len(refs) == 0 {
		return []containerMount{}, nil
	}
	byRef := make(map[string]mountCandidate, len(cands))
	ambiguous := map[string]bool{}
	for _, c := range cands {
		ref := mountRefForCandidate(c)
		if prev, ok := byRef[ref]; ok && filepath.Clean(prev.Path) != filepath.Clean(c.Path) {
			ambiguous[ref] = true
		}
		byRef[ref] = c
	}
	seen := map[string]bool{}
	out := []containerMount{}
	for _, ref := range refs {
		c, ok := byRef[ref]
		if ok == false {
			return nil, fmt.Errorf("selected mount is no longer available")
		}
		if ambiguous[ref] {
			return nil, fmt.Errorf("selected mount reference is ambiguous")
		}
		if seen[c.Path] {
			continue
		}
		seen[c.Path] = true
		ro := 0
		if c.Ro != 0 {
			ro = 1
		}
		out = append(out, containerMount{Path: c.Path, Ro: ro})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (s *contextService) bufferIDInUse(id string) bool {
	if s.containerEntry(id) != nil {
		return true
	}
	if s.vm != nil {
		for _, rec := range s.vm.views {
			if rec != nil && rec.Kind == viewKindExternal && rec.External != nil &&
				rec.External.BufferID == id {
				return true
			}
		}
	}
	return false
}

func (s *contextService) allocateBufferID() string {
	for {
		s.nextContainerID++
		id := "buf-" + strconv.Itoa(s.nextContainerID)
		if s.bufferIDInUse(id) == false {
			return id
		}
	}
}

func (s *contextService) handleContainerCreate(req *JsonVal, id any, audit *auditMeta, title, agent, modelID, provider, variant string) {
	bufferID := ""
	if v := jsonGet(req, "buffer_id"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || validBufferID(v.Str) == false {
			s.respondError(id, "invalid_request",
				"buffer_id must match [A-Za-z0-9][A-Za-z0-9_.-]{0,63}", audit,
				map[string]any{"op": "code-session"})
			return
		}
		bufferID = v.Str
	}
	rawWork := "."
	if v := jsonGet(req, "work"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "work must be a string", audit, nil)
			return
		}
		rawWork = v.Str
	}
	workAbs, code, msg := s.canonicalCwd(rawWork)
	if code != "" {
		s.respondError(id, code, msg, audit, map[string]any{"op": "code-session"})
		return
	}
	if bufferID != "" && s.bufferIDInUse(bufferID) {
		s.respondError(id, "invalid_request", "duplicate buffer_id: "+bufferID, audit,
			map[string]any{"op": "code-session", "buffer_id": bufferID})
		return
	}
	mounts, mountRefs, code, msg := s.selectContainerMounts(req, workAbs, workAbs)
	if code != "" {
		s.respondError(id, code, msg, audit, map[string]any{"op": "code-session"})
		return
	}
	if bufferID == "" {
		bufferID = s.allocateBufferID()
	}
	modelRef := AdapterModelRef{}
	if modelID != "" {
		modelID = SanitizeCatalogText(modelID, MaxOpenCodeCatalogID)
		provider = SanitizeCatalogText(provider, MaxOpenCodeCatalogID)
		variant = SanitizeCatalogText(variant, 64)
		if modelID == "" {
			s.respondError(id, "invalid_request", "model must be a non-empty string", audit,
				map[string]any{"op": "code-session"})
			return
		}
		modelRef = AdapterModelRef{ID: modelID, ProviderID: provider, Variant: variant}
	}
	adapterID := dynamicAdapterID(bufferID)
	displayName := dynamicDisplayName(bufferID)
	placeholder := "pending-" + bufferID
	rec := s.vm.createExternalView(adapterID, displayName, placeholder, "", title, agent, "main", s.core)
	rec.currentDir = workAbs
	ext := rec.External
	if ext != nil {
		ext.adapterRef = adapterID
		ext.Adapter = displayName
		ext.AdapterID = adapterID
		ext.BufferID = bufferID
		ext.bufferWork = workAbs
		ext.mountRefs = append([]string(nil), mountRefs...)
		ext.ContainerRef = ""
		ext.Title = title
		ext.Agent = agent
		if modelRef.ID != "" {
			extApplyAgentModel(ext, "", modelRef, true)
		}
		ext.Reattach = "pending"
		ext.Status = "idle"
		ext.refreshDerived()
	}
	rec.Surface = "code-session"
	rec.Title = "Code: " + title
	p := s.vm.paneForView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	mhash := mountsHash(mounts)
	entry := &containerBuffer{
		BufferID:    bufferID,
		WorkspaceID: bufferID,
		AdapterID:   adapterID,
		DisplayName: displayName,
		WorkRel:     workAbs,
		WorkAbs:     workAbs,
		Mounts:      append([]containerMount(nil), mounts...),
		MountsHash:  mhash,
		MountRefs:   append([]string(nil), mountRefs...),
		ViewID:      rec.ID,
		ViewIDs:     []string{rec.ID},
		SessionIDs:  []string{placeholder},
		Placeholder: placeholder,
		Title:       title,
		Agent:       agent,
		Model:       modelRef.ID,
		Provider:    modelRef.ProviderID,
		Variant:     modelRef.Variant,
		Pending:     true,
		State:       "starting",
	}
	ctx, cancel := context.WithCancel(context.Background())
	entry.cancel = cancel
	s.containers[bufferID] = entry
	supervisor := s.supervisor
	cfg := s.containerCfg
	done := make(chan struct{})
	entry.opDone = done
	entry.NetFingerprint = s.networkFingerprintKey()
	go func() {
		defer close(done)
		supReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "ensure",
			Runtime:     supervisor.runtimeDir(),
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    entry.BufferID,
			WorkspaceID: entry.WorkspaceID,
			Work:        entry.WorkAbs,
			Mounts:      entry.Mounts,
			MountsHash:  entry.MountsHash,
			Image:       cfg.image,
		}
		resp, serr := supervisor.invoke(ctx, "ensure", supReq)
		select {
		case s.containerEvents <- containerEvent{Kind: "ensure_done", Entry: entry, Resp: resp, SupErr: serr}:
		case <-s.stopCh:
		}
	}()
	s.seq++
	snap := s.makeSnapshot(audit)
	resp := map[string]any{
		"ok":           true,
		"view":         s.snapView(&snap),
		"view_id":      rec.ID,
		"focus":        s.vm.focus,
		"session_id":   "",
		"title":        title,
		"agent":        agent,
		"adapter":      displayName,
		"adapter_id":   adapterID,
		"buffer_id":    bufferID,
		"container":    "",
		"mounts_count": len(mounts),
		"pending":      true,
		"created":      true,
		"action":       "container.ensure",
	}
	if modelRef.ID != "" {
		resp["model"] = modelRef.ID
		resp["provider"] = modelRef.ProviderID
		resp["variant"] = modelRef.Variant
	}
	s.respond(id, resp, audit)
	s.publish(snap)
}

func (s *contextService) containerSecretsList() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range s.containers {
		if e == nil {
			continue
		}
		for _, sec := range e.Secrets {
			if sec != "" && seen[sec] == false {
				seen[sec] = true
				out = append(out, sec)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func (s *contextService) sanitizeContainerError(msg string) string {
	for _, sec := range s.containerSecretsList() {
		if sec != "" {
			msg = strings.ReplaceAll(msg, sec, "[redacted]")
		}
	}
	return sanitizeContainerText(msg, 255)
}

func readSupervisorPassword(resp *containerSupervisorResponse) (string, []string, error) {
	if resp == nil {
		return "", nil, fmt.Errorf("container supervisor returned no response")
	}
	path := strings.TrimSpace(resp.PasswordFile)
	if path == "" {
		md := strings.TrimSpace(resp.MetadataDir)
		if md != "" {
			path = filepath.Join(md, "password")
		}
	}
	if path == "" || servicePathHasControl(path) || len(path) > 4096 {
		return "", nil, fmt.Errorf("container supervisor response has no password file")
	}
	f, fi, err := openBoundedRegularFile(path, 4096)
	if err != nil {
		switch err.Error() {
		case "file is missing":
			return "", nil, fmt.Errorf("container password file is missing")
		case "not a regular file":
			return "", nil, fmt.Errorf("container password file is not a regular file")
		case "file is too large", "file changed during validation":
			return "", nil, fmt.Errorf("container password file is invalid")
		default:
			return "", nil, fmt.Errorf("cannot read container password file")
		}
	}
	defer f.Close()
	if fi.Mode().Perm()&0077 != 0 {
		return "", nil, fmt.Errorf("container password file permissions must be 0600")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if st.Uid != uint32(os.Geteuid()) {
			return "", nil, fmt.Errorf("container password file is not owned by current user")
		}
		if st.Nlink > 1 {
			return "", nil, fmt.Errorf("container password file must not be hardlinked")
		}
	}
	if fi.Size() <= 0 || fi.Size() > 4096 {
		return "", nil, fmt.Errorf("container password file is invalid")
	}
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) > 4096 {
		return "", nil, fmt.Errorf("cannot read container password file")
	}
	pw := strings.TrimSpace(string(data))
	if pw == "" || servicePathHasControl(pw) {
		return "", nil, fmt.Errorf("container password file is invalid")
	}
	auth := AuthHeaderFromValue("opencode:" + pw)
	b64 := strings.TrimPrefix(auth, "Basic ")
	secrets := []string{pw, "opencode:" + pw, b64, auth}
	return pw, secrets, nil
}

func responseContainerName(resp *containerSupervisorResponse) string {
	if resp == nil {
		return ""
	}
	name := strings.TrimSpace(resp.Container)
	if name == "" {
		name = strings.TrimSpace(resp.ContainerName)
	}
	return name
}

func (s *contextService) validateContainerResponse(e *containerBuffer, resp *containerSupervisorResponse, resume bool) string {
	if resp == nil {
		return "container supervisor returned no response"
	}
	if _, err := validateLoopbackURL(resp.URL); err != nil {
		return "container supervisor returned an invalid loopback url"
	}
	name := responseContainerName(resp)
	if !containerNameValid(name) {
		return "container supervisor returned an invalid container name"
	}
	if resp.BufferID != e.BufferID {
		return "container belongs to a different buffer"
	}
	if resp.WorkspaceID != e.WorkspaceID {
		return "container belongs to a different workspace"
	}
	if resp.Context != s.contextID {
		return "container belongs to a different context"
	}
	if CleanDirPath(resp.Work) != CleanDirPath(e.WorkAbs) {
		return "container belongs to a different work directory"
	}
	if resume && e.ContainerRef != "" {
		if strings.HasPrefix(e.ContainerRef, "buffer:") {
			if e.ContainerRef != "buffer:"+e.BufferID {
				return "container identity does not match restore reference"
			}
		} else if name != e.ContainerRef {
			return "container identity does not match restore reference"
		}
	}
	if resp.Mounts == nil {
		return "container supervisor response is missing mounts selection"
	}
	got := canonicalMountsJSON(resp.Mounts)
	want := canonicalMountsJSON(e.Mounts)
	if got != want {
		return "container mounts do not match selection"
	}
	if resp.MountsHash != "" && resp.MountsHash != e.MountsHash &&
		strings.HasPrefix(resp.MountsHash, e.MountsHash) == false {
		return "container mounts hash does not match selection"
	}
	if resp.SelectedMounts != nil {
		paths := make([]string, 0, len(e.Mounts))
		for _, m := range e.Mounts {
			paths = append(paths, filepath.Clean(m.Path))
		}
		sort.Strings(paths)
		gotPaths := make([]string, 0, len(resp.SelectedMounts))
		for _, p := range resp.SelectedMounts {
			gotPaths = append(gotPaths, filepath.Clean(p))
		}
		sort.Strings(gotPaths)
		if strings.Join(gotPaths, "\x00") != strings.Join(paths, "\x00") {
			return "container selected mounts do not match selection"
		}
	}
	return ""
}

func canonicalMountsJSON(list []containerMount) string {
	cp := make([]containerMount, 0, len(list))
	for _, m := range list {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		cp = append(cp, containerMount{Path: filepath.Clean(m.Path), Ro: ro})
	}
	sort.Slice(cp, func(i, j int) bool { return cp[i].Path < cp[j].Path })
	parts := make([]string, 0, len(cp))
	for _, m := range cp {
		parts = append(parts, m.Path+"\x00"+strconv.Itoa(m.Ro))
	}
	return strings.Join(parts, "\x01")
}

func (s *contextService) addDynamicAdapter(e *containerBuffer, adapter OpenCodeAdapter) error {
	if s.adapters == nil {
		s.adapters = newAdapterRegistry()
	}
	if existing := s.adapters.get(e.AdapterID); existing != nil {
		if existing.Adapter != nil {
			existing.Adapter.Close()
		}
		s.adapters.remove(e.AdapterID)
	}
	entry := &adapterEntry{
		ID:            e.AdapterID,
		Name:          e.DisplayName,
		Adapter:       adapter,
		Dynamic:       true,
		BufferID:      e.BufferID,
		ReattachDelay: s.reattachDelay,
	}
	if s.adapters.primary == "" {
		s.adapters.primary = entry.ID
	}
	s.adapters.add(entry)
	if s.vm != nil {
		if s.adapters.manifest == false && s.adapters.hasDynamic() {
			if pe := s.adapters.primaryEntry(); pe != nil && pe.Dynamic {
				s.vm.adapterName = pe.displayName()
			}
		} else if s.vm.adapterName == "" {
			s.vm.adapterName = entry.displayName()
		}
	}
	return nil
}

func (s *contextService) removeDynamicAdapter(adapterID string) {
	if s.adapters == nil || adapterID == "" {
		return
	}
	e := s.adapters.get(adapterID)
	if e == nil {
		return
	}
	if e.Adapter != nil {
		e.Adapter.Close()
	}
	s.adapters.remove(adapterID)
	if pe := s.adapters.primaryEntry(); pe != nil {
		s.vm.adapterName = pe.displayName()
	} else if s.vm != nil {
		s.vm.adapterName = ""
	}
}

func (s *contextService) addAdapterRedaction(adapter OpenCodeAdapter, resp *containerSupervisorResponse, password string) {
	if adapter == nil || resp == nil {
		return
	}
	r, ok := adapter.(redactingOpenCodeAdapter)

	if ok == false {
		return
	}
	extra := []string{strings.TrimSpace(resp.URL), strings.TrimRight(strings.TrimSpace(resp.URL), "/"), password}
	r.AddRedactionTerms(extra)
}

func (s *contextService) handleContainerEvent(ev containerEvent) {
	if ev.Kind == "closed_delete_done" {
		s.handleClosedDeleteDone(ev)
		return
	}
	e := ev.Entry
	if e == nil {
		return
	}
	if s.containers[e.BufferID] != e || e.closed {
		return
	}
	switch ev.Kind {
	case "ensure_done":
		if e.Reopening {
			s.handleContainerReopenDone(e, ev)
		} else {
			s.handleContainerEnsureDone(e, ev)
		}
	case "session_done":
		s.handleContainerSessionDone(e, ev)
	case "restore_mounts_done":
		if ev.SupErr != nil {
			s.failContainerBuffer(e, ev.SupErr.message, true)
			return
		}
		e.Mounts = ev.Mounts
		e.MountsHash = ev.MountsHash
		s.startRestoredContainerResume(e)
	case "resume_done":
		s.handleContainerResumeDone(e, ev)
	case "restart_done":
		s.handleContainerResumeDone(e, ev)
	case "resume_fail":
		s.failContainerBuffer(e, ev.Message, true)
	case "restart_fail":
		e.Restarting = false
		s.failContainerBuffer(e, ev.Message, true)
	}
}

func (s *contextService) handleContainerEnsureDone(e *containerBuffer, ev containerEvent) {
	if ev.SupErr != nil {
		s.failContainerBuffer(e, ev.SupErr.message, true)
		return
	}
	resp := ev.Resp
	if msg := s.validateContainerResponse(e, resp, false); msg != "" {
		s.failContainerBuffer(e, msg, true)
		return
	}
	password, pwSecrets, err := readSupervisorPassword(resp)
	if err != nil {
		s.failContainerBuffer(e, err.Error(), true)
		return
	}
	e.Secrets = append(e.Secrets, pwSecrets...)
	urlStr, _ := validateLoopbackURL(resp.URL)
	e.Container = responseContainerName(resp)
	e.ContainerID = strings.TrimSpace(resp.ContainerID)
	e.Runtime = strings.TrimSpace(resp.Runtime)
	e.Version = strings.TrimSpace(resp.Version)
	e.ContainerRef = e.Container
	e.State = "creating"
	rec := s.vm.byID[e.ViewID]
	if rec != nil && rec.External != nil {
		rec.External.ContainerRef = e.Container
		rec.External.Adapter = e.DisplayName
		rec.External.AdapterID = e.AdapterID
		rec.External.BufferID = e.BufferID
	}
	// Fresh per-buffer containers are dedicated to the session created below.
	adapter, aerr := newHTTPOpenCodeAdapterWithRawToken(urlStr, e.DisplayName,
		"opencode:"+password, e.WorkAbs, nil, int(s.reattachDelay/1e6))
	if aerr != nil {
		s.failContainerBuffer(e, "cannot create container adapter", true)
		return
	}
	s.addAdapterRedaction(adapter, resp, password)
	if err := s.addDynamicAdapter(e, adapter); err != nil {
		adapter.Close()
		s.failContainerBuffer(e, "cannot register container adapter", true)
		return
	}
	s.ensureExtEvents()
	emit := s.adapterEmitFunc(e.AdapterID)
	adapter.Start(emit)
	title := e.Title
	agent := e.Agent
	modelID, provider, variant := e.Model, e.Provider, e.Variant
	e.Creating = true
	go func() {
		res, cerr := s.createContainerSession(adapter, title, agent, modelID, provider, variant)
		select {
		case s.containerEvents <- containerEvent{Kind: "session_done", Entry: e, Result: res, Err: cerr}:
		case <-s.stopCh:
		}
	}()
}

// createContainerSession creates the opencode session for a per-buffer
// container and applies any requested model selection directly. The live
// opencode model snapshot may still be empty immediately after container
// startup (plugin settlement), so container creates cannot pre-validate
// against ListModels; SwitchModel persists the selection and the server
// resolves it against the settled catalog when the session runs.
func (s *contextService) createContainerSession(adapter OpenCodeAdapter, title, agent, modelID, provider, variant string) (AdapterResult, error) {
	modelRef := AdapterModelRef{}
	if modelID != "" {
		modelID = SanitizeCatalogText(modelID, MaxOpenCodeCatalogID)
		provider = SanitizeCatalogText(provider, MaxOpenCodeCatalogID)
		variant = SanitizeCatalogText(variant, 64)
		if modelID == "" {
			return AdapterResult{}, fmt.Errorf("invalid_request: model must be a non-empty string")
		}
		modelRef = AdapterModelRef{ID: modelID, ProviderID: provider, Variant: variant}
	}
	res, err := adapter.CreateSession(title, agent)
	if err != nil {
		return AdapterResult{}, err
	}
	if modelRef.ID == "" {
		return res, nil
	}
	mres, merr := adapter.SwitchModel(res.SessionID, modelRef)
	if merr != nil {
		return AdapterResult{}, fmt.Errorf("%s: %s", codeConfigErrorCode(merr, "adapter_error"), merr.Error())
	}
	if mres.Model != "" {
		res.Model = mres.Model
	} else {
		res.Model = modelRef.ID
	}
	if mres.Provider != "" {
		res.Provider = mres.Provider
	} else {
		res.Provider = modelRef.ProviderID
	}
	if mres.Variant != "" {
		res.Variant = mres.Variant
	} else {
		res.Variant = modelRef.Variant
	}
	return res, nil
}

// finishContainerNetworkState clears stale markers only when the container
// was started under the current host network identity; a network change while
// it was starting leaves it stale for the next restart.
func (s *contextService) finishContainerNetworkState(e *containerBuffer) bool {
	if e == nil {
		return false
	}
	if e.NetFingerprint == "" || !s.netFingerprintSet {
		e.NetFingerprint = s.networkFingerprintKey()
		return s.clearContainerNetStale(e)
	}
	if e.NetFingerprint != s.networkFingerprintKey() {
		return s.markContainerNetStale(e)
	}
	return s.clearContainerNetStale(e)
}

func (s *contextService) sendContainerPendingPrompts(e *containerBuffer, sid string) bool {
	if e == nil || len(e.Prompts) == 0 {
		return false
	}
	rec := s.vm.byID[e.ViewID]
	if entry := s.adapterEntryForID(e.AdapterID); entry != nil && entry.Adapter != nil {
		appliedPrompt := false
		for _, pending := range e.Prompts {
			res, perr := entry.Adapter.Prompt(sid, pending.Text, pending.Delivery)
			if perr != nil {
				if rec != nil && rec.External != nil {
					rec.External.Prompt.Active = false
					rec.External.setActiveError("error:"+sid,
						"queued prompt failed: "+s.sanitizeContainerError(perr.Error()), 0)
					rec.External.refreshDerived()
				}
				break
			}
			appliedPrompt = true
			if rec != nil && rec.External != nil {
				agent := pending.Agent
				if agent == "" {
					agent = rec.External.Agent
				}
				applyExternalPromptStarted(rec.External, pending.Delivery,
					pending.Text, res.SubmissionID, agent)
				rec.External.clearRetry()
			}
		}
		if rec != nil && rec.External != nil {
			rec.External.refreshDerived()
			if appliedPrompt {
				s.pinCodeViewBottom(rec.ID)
			}
		}
	}
	e.Prompts = nil
	return true
}

// beginContainerRestart replaces a stale container with a fresh one from the
// saved supervisor spec (session store/data survive), reattaching the same
// sessions and then sending any queued prompts.
func (s *contextService) beginContainerRestart(e *containerBuffer) bool {
	if s == nil || e == nil || e.closed || e.Restarting || e.Pending ||
		s.supervisor == nil || !s.supervisor.available() {
		return false
	}
	e.Restarting = true
	e.State = "restarting"
	e.NetFingerprint = s.networkFingerprintKey()
	s.removeDynamicAdapter(e.AdapterID)
	wait := e.opDone
	if e.cancel != nil {
		e.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	done := make(chan struct{})
	e.opDone = done
	supervisor := s.supervisor
	cfg := s.containerCfg
	go func() {
		defer close(done)
		if wait != nil {
			select {
			case <-wait:
			case <-s.stopCh:
				return
			}
		}
		supReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "restart",
			Runtime:     supervisor.runtimeDir(),
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    e.BufferID,
			WorkspaceID: e.WorkspaceID,
			Work:        e.WorkAbs,
			Mounts:      e.Mounts,
			MountsHash:  e.MountsHash,
			Image:       cfg.image,
		}
		resp, serr := supervisor.invoke(ctx, "restart", supReq)
		select {
		case s.containerEvents <- containerEvent{Kind: "restart_done", Entry: e, Resp: resp, SupErr: serr}:
		case <-s.stopCh:
		}
	}()
	return true
}

func (s *contextService) handleContainerSessionDone(e *containerBuffer, ev containerEvent) {
	e.Creating = false
	if ev.Err != nil {
		s.removeDynamicAdapter(e.AdapterID)
		s.failContainerBuffer(e, ev.Err.Error(), true)
		s.stopContainerBestEffort(e)
		return
	}
	sid := strings.TrimSpace(ev.Result.SessionID)
	if sid == "" {
		s.removeDynamicAdapter(e.AdapterID)
		s.failContainerBuffer(e, "opencode session create returned empty session id", true)
		s.stopContainerBestEffort(e)
		return
	}
	e.SessionID = sid
	e.Pending = false
	e.State = "attached"
	recTitle := strings.TrimSpace(ev.Result.Title)
	if recTitle == "" {
		recTitle = e.Title
	}
	s.recordContainerSession(e, sid, recTitle, e.Agent, e.Model, e.Provider, e.Variant)
	rec := s.vm.byID[e.ViewID]
	if rec != nil && rec.External != nil {
		ext := rec.External
		oldSID := ext.SessionID
		if oldSID != sid {
			if oldSID != "" {
				delete(s.vm.byAdapterSession, externalLookupKey(e.AdapterID, oldSID))
			}
			ext.SessionID = sid
			s.vm.registerExternal(e.AdapterID, sid, rec)
		}
		effTitle := strings.TrimSpace(ev.Result.Title)
		if effTitle == "" {
			effTitle = e.Title
		}
		ext.Title = effTitle
		ext.Agent = e.Agent
		if ev.Result.Model != "" {
			extApplyAgentModel(ext, "", AdapterModelRef{
				ID: ev.Result.Model, ProviderID: ev.Result.Provider, Variant: ev.Result.Variant,
			}, true)
		}
		ext.Status = "idle"
		ext.Reattach = "attached"
		ext.clearActiveError()
		ext.Adapter = e.DisplayName
		ext.AdapterID = e.AdapterID
		ext.BufferID = e.BufferID
		ext.bufferWork = e.WorkRel
		rec.currentDir = e.WorkRel
		ext.mountRefs = append([]string(nil), e.MountRefs...)
		ext.ContainerRef = e.Container
		ext.refreshDerived()
		rec.Title = "Code: " + effTitle
		rec.Surface = "code-session"
	}
	s.finishContainerNetworkState(e)
	if e.NetStale && s.beginContainerRestart(e) {
		// The host network changed while this container was starting: replace
		// it before delivering prompts so they use the current resolver.
	} else {
		s.sendContainerPendingPrompts(e, sid)
	}
	e.SessionIDs = []string{sid}
	s.seq++
	audit := &auditMeta{Source: "container", Actor: "adapter:" + e.AdapterID}
	snap := s.makeSnapshot(audit)
	s.publish(snap)
}

// stopContainerAsync detaches and finalizes a closing container buffer
// immediately, then runs the supervisor stop in the background so UI
// close-buffer requests never block on Docker/container teardown.
func (s *contextService) stopContainerAsync(entry *containerBuffer, adapterID string) {
	if entry == nil {
		return
	}
	if adapterID == "" {
		adapterID = entry.AdapterID
		if adapterID == "" {
			adapterID = dynamicAdapterID(entry.BufferID)
		}
	}
	supervisor := s.supervisor
	cfg := s.containerCfg
	req := containerSupervisorRequest{
		Schema:      "trich-opencode-buffer-request/v1",
		Action:      "stop",
		RuntimeKind: cfg.runtimeKind,
		ContextID:   s.contextID,
		BufferID:    entry.BufferID,
		WorkspaceID: entry.WorkspaceID,
		Work:        entry.WorkAbs,
		Mounts:      append([]containerMount(nil), entry.Mounts...),
		MountsHash:  entry.MountsHash,
		Image:       cfg.image,
	}
	wait := entry.opDone
	cancel := entry.cancel
	s.finalizeContainerClose(entry, adapterID)
	if supervisor == nil || supervisor.available() == false {
		if cancel != nil {
			cancel()
		}
		return
	}
	go func() {
		// If a per-buffer ensure/resume is still in flight, let it settle so
		// its container (if any) is stopped rather than leaked/raced.
		if wait != nil {
			<-wait
		}
		if cancel != nil {
			cancel()
		}
		_, _ = supervisor.invoke(context.Background(), "stop", req)
		if runtime := strings.TrimSpace(supervisor.runtimeDir()); runtime != "" {
			md := filepath.Join(runtime, "opencode", "buffers", entry.BufferID)
			db := filepath.Join(md, "data", "opencode.db")
			if _, err := os.Lstat(db); err == nil {
				_, _ = backupOpenCodeStore(db, filepath.Join(md, "backups"), 3)
			}
		}
	}()
}

func (s *contextService) stopContainerBestEffort(e *containerBuffer) {
	if e == nil || s.supervisor == nil || s.supervisor.available() == false {
		return
	}
	supervisor := s.supervisor
	req := containerSupervisorRequest{
		Schema:      "trich-opencode-buffer-request/v1",
		Action:      "stop",
		RuntimeKind: s.containerCfg.runtimeKind,
		ContextID:   s.contextID,
		BufferID:    e.BufferID,
		WorkspaceID: e.WorkspaceID,
		Work:        e.WorkAbs,
	}
	go func() {
		_, _ = supervisor.invoke(context.Background(), "stop", req)
		if runtime := strings.TrimSpace(supervisor.runtimeDir()); runtime != "" {
			md := filepath.Join(runtime, "opencode", "buffers", e.BufferID)
			db := filepath.Join(md, "data", "opencode.db")
			if _, err := os.Lstat(db); err == nil {
				_, _ = backupOpenCodeStore(db, filepath.Join(md, "backups"), 3)
			}
		}
	}()
}

func (s *contextService) failContainerBuffer(e *containerBuffer, msg string, publish bool) {
	if e == nil {
		return
	}
	clean := s.sanitizeContainerError(msg)
	if clean == "" {
		clean = "container failed"
	}
	e.Pending = false
	e.Creating = false
	e.Restarting = false
	e.Prompts = nil
	e.State = "error"
	e.ErrorMsg = clean
	seen := map[string]bool{}
	for _, vid := range append([]string{e.ViewID}, e.ViewIDs...) {
		if vid == "" || seen[vid] {
			continue
		}
		seen[vid] = true
		rec := s.vm.byID[vid]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		ext.BufferID = e.BufferID
		ext.Adapter = e.DisplayName
		ext.AdapterID = e.AdapterID
		ext.bufferWork = e.WorkRel
		rec.currentDir = e.WorkRel
		ext.mountRefs = append([]string(nil), e.MountRefs...)
		s.markReattachError(rec, clean)
	}
	if publish {
		s.seq++
		audit := &auditMeta{Source: "container", Actor: "buffer:" + e.BufferID}
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
}

func normalizedBufferWorkRel(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(v)))
}

// restoredBufferViewMismatch rejects a second restored view that claims the
// same buffer but disagrees about work directory, mount selection, or
// container identity. Empty-vs-nonempty mount selections are a mismatch too.
func restoredBufferViewMismatch(first, rec *externalViewState, workRel string) string {
	if first == nil || rec == nil {
		return "container reference does not match buffer"
	}
	if normalizedBufferWorkRel(first.bufferWork) != normalizedBufferWorkRel(rec.bufferWork) ||
		normalizedBufferWorkRel(workRel) != normalizedBufferWorkRel(rec.bufferWork) {
		return "container work does not match buffer"
	}
	if strings.Join(first.mountRefs, "\x00") != strings.Join(rec.mountRefs, "\x00") {
		return "container mount selection does not match"
	}
	if strings.TrimSpace(first.ContainerRef) != strings.TrimSpace(rec.ContainerRef) {
		return "container reference does not match buffer"
	}
	return ""
}

func (s *contextService) scheduleRestoredContainers() {
	if s.vm == nil || s.supervisor == nil {
		return
	}
	groups := map[string][]*serviceViewRec{}
	order := []string{}
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		if ext.BufferID == "" {
			continue
		}
		if _, ok := groups[ext.BufferID]; ok == false {
			order = append(order, ext.BufferID)
		}
		groups[ext.BufferID] = append(groups[ext.BufferID], rec)
	}
	sort.Strings(order)
	type restoredMountGroup struct {
		workAbs string
		entries []*containerBuffer
	}
	mountGroups := map[string]*restoredMountGroup{}
	mountOrder := []string{}
	queueMountResume := func(entry *containerBuffer) {
		g := mountGroups[entry.WorkAbs]
		if g == nil {
			g = &restoredMountGroup{workAbs: entry.WorkAbs}
			mountGroups[entry.WorkAbs] = g
			mountOrder = append(mountOrder, entry.WorkAbs)
		}
		g.entries = append(g.entries, entry)
	}
	for _, bufferID := range order {
		group := groups[bufferID]
		valid := []*serviceViewRec{}
		for _, rec := range group {
			ext := rec.External
			if ext.restoreError != "" {
				s.markReattachError(rec, s.sanitizeContainerError(ext.restoreError))
				continue
			}
			valid = append(valid, rec)
		}
		if len(valid) == 0 {
			continue
		}
		if s.supervisor.available() == false {
			msg := "container supervisor is not available"
			if s.supervisor.unavailable != "" {
				msg = s.supervisor.unavailable
			}
			clean := s.sanitizeContainerError(msg)
			for _, rec := range valid {
				s.markReattachError(rec, clean)
			}
			continue
		}
		first := valid[0]
		meta := first.External
		workCwd := meta.bufferWork
		if workCwd == "" {
			workCwd = "."
		}
		workAbs, code, _ := s.canonicalCwd(workCwd)
		if code != "" {
			clean := s.sanitizeContainerError("buffer current directory is missing or not accessible")
			for _, rec := range valid {
				s.markReattachError(rec, clean)
			}
			continue
		}
		adapterID := extAdapterRef(meta)
		if adapterID == "" {
			adapterID = dynamicAdapterID(bufferID)
		}
		derived := dynamicAdapterID(bufferID)
		mountRefs := append([]string(nil), meta.mountRefs...)
		okViews := []*serviceViewRec{}
		for _, rec := range valid {
			if extAdapterRef(rec.External) != adapterID {
				s.markReattachError(rec, s.sanitizeContainerError("container reference does not match buffer"))
				continue
			}
			if adapterID != derived {
				s.markReattachError(rec, s.sanitizeContainerError("container reference does not match buffer"))
				continue
			}
			if msg := restoredBufferViewMismatch(meta, rec.External, workAbs); msg != "" {
				s.markReattachError(rec, s.sanitizeContainerError(msg))
				continue
			}
			okViews = append(okViews, rec)
		}
		if len(okViews) == 0 {
			continue
		}
		firstRef := strings.TrimSpace(meta.ContainerRef)
		if firstRef != "" {
			if strings.HasPrefix(firstRef, "buffer:") {
				if firstRef != "buffer:"+bufferID {
					clean := s.sanitizeContainerError("container reference does not match buffer")
					for _, rec := range okViews {
						s.markReattachError(rec, clean)
					}
					continue
				}
			} else if !containerNameValid(firstRef) {
				clean := s.sanitizeContainerError("container reference does not match buffer")
				for _, rec := range okViews {
					s.markReattachError(rec, clean)
				}
				continue
			}
		}
		workRel := workAbs
		placeholder := ""
		if strings.HasPrefix(first.External.SessionID, "pending-") {
			placeholder = first.External.SessionID
		}
		entry := &containerBuffer{
			BufferID:     bufferID,
			WorkspaceID:  bufferID,
			AdapterID:    adapterID,
			DisplayName:  first.External.Adapter,
			WorkRel:      workRel,
			WorkAbs:      workAbs,
			MountRefs:    mountRefs,
			ContainerRef: first.External.ContainerRef,
			Title:        first.External.Title,
			Agent:        first.External.Agent,
			Model:        first.External.Model,
			Provider:     first.External.Provider,
			Variant:      first.External.Variant,
			Placeholder:  placeholder,
			Pending:      true,
			State:        "resuming",
		}
		if entry.DisplayName == "" {
			entry.DisplayName = dynamicDisplayName(bufferID)
		}
		viewIDs := []string{}
		sessionIDs := []string{}
		for _, rec := range okViews {
			viewIDs = append(viewIDs, rec.ID)
			if rec.ID == first.ID || entry.ViewID == "" {
				entry.ViewID = rec.ID
			}
			rec.External.Adapter = entry.DisplayName
			rec.External.AdapterID = adapterID
			rec.External.BufferID = bufferID
			rec.External.bufferWork = workRel
			rec.currentDir = workRel
			rec.External.mountRefs = append([]string(nil), mountRefs...)
			sessionIDs = append(sessionIDs, rec.External.SessionID)
		}
		entry.ViewIDs = viewIDs
		entry.SessionIDs = sessionIDs
		entry.NetFingerprint = s.networkFingerprintKey()
		s.containers[bufferID] = entry
		if len(mountRefs) == 0 {
			entry.Mounts = []containerMount{}
			entry.MountsHash = mountsHash(entry.Mounts)
			s.startRestoredContainerResume(entry)
			continue
		}
		// Mount candidate discovery spawns a helper (and touches the
		// filesystem), so resolve restored mounts asynchronously off the
		// startup/accept path. Group restored buffers by work directory so one
		// helper invocation serves every Code buffer sharing that cwd; the loop
		// applies the result and then starts the resume request, while the
		// restored frame is served immediately meanwhile.
		queueMountResume(entry)
	}
	if len(mountOrder) == 0 {
		return
	}
	supervisor := s.supervisor
	for _, workAbs := range mountOrder {
		group := mountGroups[workAbs]
		go func(group *restoredMountGroup) {
			cands, serr := supervisor.listMountCandidates(context.Background(), group.workAbs)
			if serr != nil {
				for _, entry := range group.entries {
					select {
					case s.containerEvents <- containerEvent{Kind: "restore_mounts_done", Entry: entry, SupErr: serr}:
					case <-s.stopCh:
						return
					}
				}
				return
			}
			for _, entry := range group.entries {
				resolved, merr := resolveMountRefs(entry.MountRefs, cands)
				if merr != nil {
					select {
					case s.containerEvents <- containerEvent{Kind: "restore_mounts_done", Entry: entry, SupErr: newSupervisorError("supervisor_error", merr.Error())}:
					case <-s.stopCh:
						return
					}
					continue
				}
				select {
				case s.containerEvents <- containerEvent{Kind: "restore_mounts_done", Entry: entry, Mounts: resolved, MountsHash: mountsHash(resolved)}:
				case <-s.stopCh:
					return
				}
			}
		}(group)
	}
}

func (s *contextService) startRestoredContainerResume(entry *containerBuffer) {
	if entry == nil || entry.cancel != nil || entry.opDone != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	entry.cancel = cancel
	supervisor := s.supervisor
	cfg := s.containerCfg
	done := make(chan struct{})
	entry.opDone = done
	go func() {
		defer close(done)
		supReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "resume",
			Runtime:     supervisor.runtimeDir(),
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    entry.BufferID,
			WorkspaceID: entry.WorkspaceID,
			Work:        entry.WorkAbs,
			Mounts:      entry.Mounts,
			MountsHash:  entry.MountsHash,
			Image:       cfg.image,
		}
		resp, serr := supervisor.invoke(ctx, "resume", supReq)
		select {
		case s.containerEvents <- containerEvent{Kind: "resume_done", Entry: entry, Resp: resp, SupErr: serr}:
		case <-s.stopCh:
		}
	}()
}

func (s *contextService) handleContainerResumeDone(e *containerBuffer, ev containerEvent) {
	e.Restarting = false
	if ev.SupErr != nil {
		s.failContainerBuffer(e, ev.SupErr.message, true)
		return
	}
	resp := ev.Resp
	if msg := s.validateContainerResponse(e, resp, true); msg != "" {
		s.failContainerBuffer(e, msg, true)
		return
	}
	password, pwSecrets, err := readSupervisorPassword(resp)
	if err != nil {
		s.failContainerBuffer(e, err.Error(), true)
		return
	}
	urlStr, _ := validateLoopbackURL(resp.URL)
	e.Secrets = append(e.Secrets, pwSecrets...)
	e.Container = responseContainerName(resp)
	e.ContainerID = strings.TrimSpace(resp.ContainerID)
	e.Runtime = strings.TrimSpace(resp.Runtime)
	e.Version = strings.TrimSpace(resp.Version)
	if e.ContainerRef == "" || strings.HasPrefix(e.ContainerRef, "buffer:") {
		e.ContainerRef = e.Container
	}
	adapter, aerr := newHTTPOpenCodeAdapterWithRawToken(urlStr, e.DisplayName,
		"opencode:"+password, e.WorkAbs, nil, int(s.reattachDelay/1e6))
	if aerr != nil {
		s.failContainerBuffer(e, "cannot create container adapter", true)
		return
	}
	s.addAdapterRedaction(adapter, resp, password)
	if err := s.addDynamicAdapter(e, adapter); err != nil {
		adapter.Close()
		s.failContainerBuffer(e, "cannot register container adapter", true)
		return
	}
	s.ensureExtEvents()
	s.finishContainerNetworkState(e)
	sessions := []string{}
	seen := map[string]bool{}
	placeholders := []*serviceViewRec{}
	for _, vid := range e.ViewIDs {
		rec := s.vm.byID[vid]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		ext.Adapter = e.DisplayName
		ext.AdapterID = e.AdapterID
		ext.BufferID = e.BufferID
		ext.bufferWork = e.WorkRel
		rec.currentDir = e.WorkRel
		ext.mountRefs = append([]string(nil), e.MountRefs...)
		ext.ContainerRef = e.Container
		s.exposeAdapterID(ext)
		if strings.HasPrefix(ext.SessionID, "pending-") {
			placeholders = append(placeholders, rec)
			continue
		}
		if seen[ext.SessionID] == false {
			seen[ext.SessionID] = true
			sessions = append(sessions, ext.SessionID)
		}
	}
	e.Pending = false
	e.State = "reattaching"
	emit := s.adapterEmitFunc(e.AdapterID)
	if len(sessions) > 0 {
		if h, ok := adapter.(restoringOpenCodeAdapter); ok {
			s.startRestoredHTTPAdapter(h, e.AdapterID, sessions, emit)
		}
		s.scheduleAdapterReattachTimeout(e.AdapterID)
	} else if len(placeholders) == 0 {
		adapter.Start(emit)
	}
	if len(placeholders) > 0 {
		// Restored while a create was still pending: start a fresh session for
		// the first placeholder view; remaining placeholders stay pending and
		// settle on the reattach timeout.
		rec := placeholders[0]
		title := e.Title
		agent := e.Agent
		if rec.External.Title != "" {
			title = rec.External.Title
		}
		modelID := rec.External.Model
		if modelID == "" {
			modelID = e.Model
		}
		provider := rec.External.Provider
		if provider == "" {
			provider = e.Provider
		}
		variant := rec.External.Variant
		if variant == "" {
			variant = e.Variant
		}
		e.Creating = true
		go func() {
			res, cerr := s.createContainerSession(adapter, title, agent, modelID, provider, variant)
			select {
			case s.containerEvents <- containerEvent{Kind: "session_done", Entry: e, Result: res, Err: cerr}:
			case <-s.stopCh:
			}
		}()
		if len(sessions) > 0 {
			// sessions already start restored above; placeholders need timeout.
		}
		// Register restored sessions too when both kinds exist.
		if len(sessions) == 0 {
			s.scheduleAdapterReattachTimeout(e.AdapterID)
		}
	}
	if len(e.Prompts) > 0 {
		// Restart/reattach queued prompts against the existing main session.
		if len(sessions) > 0 {
			s.sendContainerPendingPrompts(e, sessions[0])
		} else if len(placeholders) == 0 {
			e.Prompts = nil
		}
	}
	s.seq++
	audit := &auditMeta{Source: "container", Actor: "adapter:" + e.AdapterID}
	snap := s.makeSnapshot(audit)
	s.publish(snap)
}

func (s *contextService) syncContainerReattachStates() {
	if s.vm == nil || len(s.containers) == 0 {
		return
	}
	for _, e := range s.containers {
		if e == nil || e.AdapterID == "" || e.closed {
			continue
		}
		pending, attached, errored := 0, 0, 0
		matched := 0
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			if rec.External.BufferID != e.BufferID && extAdapterRef(rec.External) != e.AdapterID {
				continue
			}
			matched++
			switch rec.External.Reattach {
			case "pending":
				pending++
			case "attached":
				attached++
			case "error":
				errored++
			}
		}
		if matched == 0 {
			continue
		}
		if pending > 0 {
			e.State = "reattaching"
		} else if attached > 0 {
			e.State = "attached"
			e.Pending = false
		} else if errored > 0 {
			e.State = "error"
		}
	}
}

func (s *contextService) syncDynamicExternalFields(adapterID string, rec *serviceViewRec) {
	if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
		return
	}
	ext := rec.External
	var bufferID string
	if s.adapters != nil {
		if e := s.adapters.get(adapterID); e != nil && e.Dynamic {
			bufferID = e.BufferID
		}
	}
	if bufferID == "" && ext.BufferID == "" {
		return
	}
	if bufferID == "" {
		bufferID = ext.BufferID
	}
	ext.BufferID = bufferID
	if ce := s.containerEntry(bufferID); ce != nil {
		ext.bufferWork = ce.WorkRel
		rec.currentDir = ce.WorkRel
		ext.mountRefs = append([]string(nil), ce.MountRefs...)
		if ce.Container != "" {
			ext.ContainerRef = ce.Container
		}
		if ce.DisplayName != "" {
			ext.Adapter = ce.DisplayName
		}
	}
	ext.AdapterID = adapterID
	s.exposeAdapterID(ext)
}

func (s *contextService) handleContainerClose(req *JsonVal, id any, audit *auditMeta) {
	bufPtr, errMsg := optStringField(req, "buffer_id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	viewPtr, errMsg := optStringField(req, "view")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if viewPtr == nil {
		viewPtr, errMsg = optStringField(req, "view_id")
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, nil)
			return
		}
	}
	sessionPtr, errMsg := optStringField(req, "session")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	adapterPtr, errMsg := optStringField(req, "adapter_id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if adapterPtr == nil {
		adapterPtr, errMsg = optStringField(req, "adapter")
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, nil)
			return
		}
	}
	bufferID := ""
	if bufPtr != nil {
		if validBufferID(*bufPtr) == false {
			s.respondError(id, "invalid_request",
				"buffer_id must match [A-Za-z0-9][A-Za-z0-9_.-]{0,63}", audit,
				map[string]any{"op": "code-session", "action": "close"})
			return
		}
		bufferID = *bufPtr
	}
	requestedAdapter := ""
	if adapterPtr != nil {
		if strings.TrimSpace(*adapterPtr) == "" {
			s.respondError(id, "invalid_request", "adapter_id must be non-empty", audit, nil)
			return
		}
		requestedAdapter = *adapterPtr
	}
	var rec *serviceViewRec
	if viewPtr != nil {
		if *viewPtr == "" {
			s.respondError(id, "invalid_request", "view must be non-empty", audit, nil)
			return
		}
		rec = s.vm.byID[*viewPtr]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+TruncBytes(*viewPtr, 120), audit, nil)
			return
		}
	} else if sessionPtr != nil {
		matches := s.vm.findExternalBySession(*sessionPtr)
		filtered := []*serviceViewRec{}
		for _, m := range matches {
			if requestedAdapter != "" && s.adapterRefForExt(m.External) != requestedAdapter {
				continue
			}
			filtered = append(filtered, m)
		}
		if len(filtered) == 0 {
			s.respondError(id, "session_not_found", "unknown opencode session: "+TruncBytes(*sessionPtr, 120), audit, nil)
			return
		}
		if len(filtered) > 1 {
			s.respondError(id, "session_ambiguous", "opencode session exists on multiple adapters; specify adapter", audit, nil)
			return
		}
		rec = filtered[0]
	}
	if rec != nil {
		if rec.Kind != viewKindExternal || rec.External == nil || rec.External.BufferID == "" {
			s.respondError(id, "container_error", "view is not a per-buffer container view", audit,
				map[string]any{"op": "code-session", "action": "close", "view_id": rec.ID})
			return
		}
		derivedBuffer := rec.External.BufferID
		derivedAdapter := s.adapterRefForExt(rec.External)
		if bufferID != "" && bufferID != derivedBuffer {
			s.respondError(id, "invalid_request", "buffer_id does not match view", audit,
				map[string]any{"op": "code-session", "action": "close"})
			return
		}
		if requestedAdapter != "" && requestedAdapter != derivedAdapter {
			s.respondError(id, "invalid_request", "adapter_id does not match buffer_id", audit,
				map[string]any{"op": "code-session", "action": "close"})
			return
		}
		bufferID = derivedBuffer
		if requestedAdapter == "" {
			requestedAdapter = derivedAdapter
		}
	}
	if bufferID == "" {
		if s.vm.focus != "" {
			if frec := s.vm.byID[s.vm.focus]; frec != nil && frec.Kind == viewKindExternal &&
				frec.External != nil && frec.External.BufferID != "" {
				bufferID = frec.External.BufferID
			}
		}
	}
	if bufferID == "" {
		s.respondError(id, "invalid_request",
			"code-session close needs buffer_id or a per-buffer view/session", audit,
			map[string]any{"op": "code-session", "action": "close"})
		return
	}
	entry := s.containerEntry(bufferID)
	if entry == nil {
		s.respondError(id, "container_error", "unknown container buffer_id: "+bufferID, audit,
			map[string]any{"op": "code-session", "action": "close", "buffer_id": bufferID})
		return
	}
	effectiveAdapter := entry.AdapterID
	if effectiveAdapter == "" {
		effectiveAdapter = dynamicAdapterID(entry.BufferID)
	}
	if requestedAdapter != "" && requestedAdapter != effectiveAdapter {
		s.respondError(id, "invalid_request", "adapter_id does not match buffer_id", audit,
			map[string]any{"op": "code-session", "action": "close", "buffer_id": bufferID})
		return
	}
	adapterID, containerName, serr := s.stopContainerEntry(entry)
	if serr != nil {
		s.respondError(id, "supervisor_error", s.sanitizeContainerError(serr.message), audit,
			map[string]any{"op": "code-session", "action": "close",
				"buffer_id": bufferID, "adapter_id": adapterID,
				"container": containerName})
		return
	}
	s.recordContainerBufferClosed(entry)
	s.backupContainerStore(entry.BufferID)
	closedViews := s.removeContainerViews(entry.BufferID, adapterID)
	s.finalizeContainerClose(entry, adapterID)
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok":              true,
		"view":            s.snapView(&snap),
		"action":          "close",
		"buffer_id":       bufferID,
		"adapter_id":      adapterID,
		"container":       containerName,
		"closed":          true,
		"closed_view_ids": closedViews,
		"focus":           s.vm.focus,
	}, audit)
	s.publish(snap)
}

// stopContainerEntry performs the shared supervisor stop preflight for
// code-session close and close-buffer. It does not remove views/adapters/
// container entries or mutate layouts/seq; callers finalize only after the
// supervisor reports success so unavailable/failed stops stay no-mutation.
func (s *contextService) stopContainerEntry(entry *containerBuffer) (string, string, *supervisorError) {
	if entry == nil {
		return "", "", nil
	}
	adapterID := entry.AdapterID
	if adapterID == "" {
		adapterID = dynamicAdapterID(entry.BufferID)
	}
	containerName := entry.Container
	if s.supervisor == nil || s.supervisor.available() == false {
		msg := "container supervisor is not available"
		if s.supervisor != nil && s.supervisor.unavailable != "" {
			msg = s.supervisor.unavailable
		}
		return adapterID, containerName, &supervisorError{code: "supervisor_unavailable", message: msg}
	}
	stopReq := containerSupervisorRequest{
		Schema:      "trich-opencode-buffer-request/v1",
		Action:      "stop",
		RuntimeKind: s.containerCfg.runtimeKind,
		ContextID:   s.contextID,
		BufferID:    entry.BufferID,
		WorkspaceID: entry.WorkspaceID,
		Work:        entry.WorkAbs,
		Mounts:      entry.Mounts,
		MountsHash:  entry.MountsHash,
	}
	if entry.cancel != nil {
		entry.cancel()
	}
	_, serr := s.supervisor.invoke(context.Background(), "stop", stopReq)
	return adapterID, containerName, serr
}

// finalizeContainerClose removes the dynamic adapter, marks the entry closed,
// clears secrets and drops the container map entry after a successful stop.
func (s *contextService) finalizeContainerClose(entry *containerBuffer, adapterID string) {
	if entry == nil {
		return
	}
	s.removeDynamicAdapter(adapterID)
	entry.closed = true
	entry.Secrets = nil
	delete(s.containers, entry.BufferID)
}

func (s *contextService) removeContainerViews(bufferID, adapterID string) []string {
	if s.vm == nil {
		return []string{}
	}
	removed := map[string]bool{}
	keepViews := make([]*serviceViewRec, 0, len(s.vm.views))
	removedList := []string{}
	for _, rec := range s.vm.views {
		if rec != nil && rec.Kind == viewKindExternal && rec.External != nil &&
			(rec.External.BufferID == bufferID ||
				(adapterID != "" && extAdapterRef(rec.External) == adapterID)) {
			removed[rec.ID] = true
			removedList = append(removedList, rec.ID)
			delete(s.vm.byID, rec.ID)
			continue
		}
		keepViews = append(keepViews, rec)
	}
	if len(removedList) == 0 {
		return removedList
	}
	s.vm.views = keepViews
	s.vm.ringRemoveSet(removed)
	// Remove closed views from every area tab/pane view and history. Panes
	// that showed a removed view take a deterministic fallback view below.
	var emptyPanes []*paneState
	s.vm.syncActiveTab()
	for _, t := range s.vm.tabs {
		if t == nil {
			continue
		}
		for _, p := range walkPanes(t.Root) {
			if p == nil {
				continue
			}
			newHist := make([]string, 0, len(p.History))
			for _, h := range p.History {
				if removed[h] == false {
					newHist = append(newHist, h)
				}
			}
			p.History = newHist
			if p.HistoryIndex >= len(p.History) {
				p.HistoryIndex = len(p.History) - 1
			}
			if p.View != "" && removed[p.View] {
				p.View = ""
				emptyPanes = append(emptyPanes, p)
			}
		}
	}
	if len(emptyPanes) > 0 {
		fallback := ""
		for _, rec := range s.vm.views {
			if rec != nil && s.vm.byID[rec.ID] != nil {
				fallback = rec.ID
				break
			}
		}
		for _, p := range emptyPanes {
			p.View = fallback
		}
	}
	for _, t := range s.vm.tabs {
		if t == nil {
			continue
		}
		panes := walkPanes(t.Root)
		if len(panes) == 0 {
			continue
		}
		hasActive := false
		for _, p := range panes {
			if p.ID == t.ActivePane {
				hasActive = true
				break
			}
		}
		if !hasActive {
			t.ActivePane = panes[0].ID
		}
		t.Focus = ""
		if p := firstPaneByID(t.Root, t.ActivePane); p != nil && p.View != "" {
			t.Focus = p.View
		} else {
			for _, p := range panes {
				if p.View != "" {
					t.Focus = p.View
					break
				}
			}
		}
	}
	s.vm.syncActiveTab()
	if s.vm.activeTab >= 0 && s.vm.activeTab < len(s.vm.tabs) && s.vm.tabs[s.vm.activeTab] != nil {
		s.vm.loadActiveTab()
	}
	if removed[s.vm.focus] || s.vm.focus == "" || s.vm.byID[s.vm.focus] == nil {
		s.vm.focus = ""
		if p := s.vm.activePaneState(); p != nil && p.View != "" {
			s.vm.focus = p.View
		} else {
			for _, p := range s.vm.allPanes() {
				if p.View != "" {
					s.vm.focus = p.View
					break
				}
			}
		}
		s.vm.syncActiveTab()
	}
	if s.vm.focus != "" {
		s.vm.ringMoveFront(s.vm.focus)
	}
	s.vm.rebuildExternalIndex()
	return removedList
}

func (s *contextService) containerStatusList() []map[string]any {
	if len(s.containers) == 0 {
		return []map[string]any{}
	}
	ids := make([]string, 0, len(s.containers))
	for id := range s.containers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		e := s.containers[id]
		if e == nil {
			continue
		}
		row := map[string]any{
			"buffer_id":    e.BufferID,
			"adapter_id":   e.AdapterID,
			"container":    e.Container,
			"state":        e.State,
			"pending":      e.Pending,
			"mounts_count": len(e.Mounts),
		}
		if e.Runtime != "" {
			row["runtime"] = e.Runtime
		}
		if e.Version != "" {
			row["version"] = e.Version
		}
		if e.ErrorMsg != "" {
			row["error"] = e.ErrorMsg
		}
		out = append(out, row)
	}
	return out
}

func (s *contextService) fillMountsFromCandidates(selected []mountCandidate) ([]containerMount, []string) {
	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	mounts := make([]containerMount, 0, len(selected))
	refs := make([]string, 0, len(selected))
	for _, c := range selected {
		ro := 0
		if c.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: c.Path, Ro: ro})
		refs = append(refs, mountRefForCandidate(c))
	}
	return mounts, refs
}
