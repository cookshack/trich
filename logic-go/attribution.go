package logic

// Best-effort read-only trich attribution for the built-in `top` surface
// (todo 062). Metadata reads are confined to a small whitelist of
// non-symlink, current-user-owned, owner-only runtime/container metadata
// files. Capability tokens, host tokens, passwords/auth files, logs, restore
// files, environment blocks and process command lines are never opened or
// emitted; only bounded safe identifiers are surfaced.

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

const (
	attrMaxRuntimeChildren   = 256
	attrMaxContainerDirs     = 256
	attrMaxMetadataBytes     = 64 * 1024
	attrMaxServiceArgvBytes  = 64 * 1024
	attrMaxAttrPidBytes      = 64
	attrMaxAttrProfileBytes  = 64
	attrMaxAttrContextBytes  = 64
	attrMaxAttrSessionBytes  = 64
	attrMaxAttrContainerName = 128

	attribKindService   = "service"
	attribKindHost      = "host"
	attribKindContainer = "container"
	attribKindAgent     = "agent"
	attribKindOther     = "other"
)

var (
	attribProfileRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	attribContextRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)
	attribContainerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	attribContainerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	attribBufferIDRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

// processesTrich is the additive per-row attribution object. Kind is always
// one of service/host/container/agent/other; unknown PIDs fall back to other.
type processesTrich struct {
	Kind      string `json:"kind"`
	Profile   string `json:"profile,omitempty"`
	Context   string `json:"context,omitempty"`
	Container string `json:"container,omitempty"`
	Session   string `json:"session,omitempty"`
}

type processesAttributionKinds struct {
	Service   int `json:"service"`
	Host      int `json:"host"`
	Container int `json:"container"`
	Agent     int `json:"agent"`
	Other     int `json:"other"`
	Total     int `json:"total"`
}

type processesAttributionProfile struct {
	Profile   string `json:"profile,omitempty"`
	Context   string `json:"context,omitempty"`
	Total     int    `json:"total"`
	Service   int    `json:"service"`
	Host      int    `json:"host"`
	Container int    `json:"container"`
	Agent     int    `json:"agent"`
	Other     int    `json:"other"`
}

type processesAttributionMetadata struct {
	Available      bool `json:"available"`
	Roots          int  `json:"roots"`
	Runtimes       int  `json:"runtimes"`
	Services       int  `json:"services"`
	Hosts          int  `json:"hosts"`
	Containers     int  `json:"containers"`
	UnsafeSkipped  int  `json:"unsafe_skipped"`
	MissingSkipped int  `json:"missing_skipped"`
	Truncated      bool `json:"truncated"`
}

type processesAttributionSummary struct {
	Kinds    processesAttributionKinds     `json:"kinds"`
	Profiles []processesAttributionProfile `json:"profiles"`
	Metadata processesAttributionMetadata  `json:"metadata"`
}

func defaultProcessesAttribution() processesAttributionSummary {
	return processesAttributionSummary{
		Profiles: []processesAttributionProfile{},
		Metadata: processesAttributionMetadata{},
	}
}

func normalizeProcessesTrich(b processesTrich) processesTrich {
	switch b.Kind {
	case attribKindService, attribKindHost, attribKindContainer, attribKindAgent, attribKindOther:
	default:
		b = processesTrich{Kind: attribKindOther}
	}
	if b.Kind == attribKindOther {
		b.Profile = ""
		b.Context = ""
		b.Container = ""
		b.Session = ""
	}
	return b
}

func processesRowTrich(r processesRow) processesTrich {
	return normalizeProcessesTrich(r.Trich)
}

// processesTrichRef returns the safe container/session reference column value:
// session/buffer ref when known, else container name/id, else empty.
func processesTrichRef(r processesRow) string {
	b := processesRowTrich(r)
	if b.Session != "" {
		return b.Session
	}
	return b.Container
}

func computeProcessesAttribution(rows []processesRow, meta processesAttributionMetadata) processesAttributionSummary {
	out := defaultProcessesAttribution()
	out.Metadata = meta
	type key struct{ profile, context string }
	byProfile := make(map[key]*processesAttributionProfile)
	for _, r := range rows {
		b := processesRowTrich(r)
		out.Kinds.Total++
		switch b.Kind {
		case attribKindService:
			out.Kinds.Service++
		case attribKindHost:
			out.Kinds.Host++
		case attribKindContainer:
			out.Kinds.Container++
		case attribKindAgent:
			out.Kinds.Agent++
		default:
			out.Kinds.Other++
		}
		if b.Profile == "" && b.Context == "" {
			continue
		}
		k := key{profile: b.Profile, context: b.Context}
		p := byProfile[k]
		if p == nil {
			p = &processesAttributionProfile{Profile: b.Profile, Context: b.Context}
			byProfile[k] = p
		}
		p.Total++
		switch b.Kind {
		case attribKindService:
			p.Service++
		case attribKindHost:
			p.Host++
		case attribKindContainer:
			p.Container++
		case attribKindAgent:
			p.Agent++
		default:
			p.Other++
		}
	}
	if len(byProfile) > 0 {
		out.Profiles = make([]processesAttributionProfile, 0, len(byProfile))
		for _, p := range byProfile {
			out.Profiles = append(out.Profiles, *p)
		}
		sort.Slice(out.Profiles, func(i, j int) bool {
			if out.Profiles[i].Profile != out.Profiles[j].Profile {
				return out.Profiles[i].Profile < out.Profiles[j].Profile
			}
			return out.Profiles[i].Context < out.Profiles[j].Context
		})
	}
	return out
}

/* ------------------------------------------------------------------------- */
/* Metadata reader: safe, bounded, symlink-refusing */

// attribOpenObserver is a test-only hook notified of every relative metadata
// path the attribution reader attempts to open (never a production log).
var attribOpenObserver func(string)

func attribNotifyOpen(rel string) {
	if attribOpenObserver != nil {
		attribOpenObserver(rel)
	}
}

type attribEntry struct {
	Kind      string
	Profile   string
	Context   string
	Container string
	Session   string
}

type attribContainer struct {
	PID     int
	Name    string
	ID      string
	Profile string
	Context string
	Session string
}

type attribIndex struct {
	services      map[int]attribEntry
	hosts         map[int]attribEntry
	containerPids map[int]attribEntry
	containers    []attribContainer
	hasContainers bool
	meta          processesAttributionMetadata
}

func newAttribIndex(configured bool) *attribIndex {
	return &attribIndex{
		services:      make(map[int]attribEntry),
		hosts:         make(map[int]attribEntry),
		containerPids: make(map[int]attribEntry),
		meta:          processesAttributionMetadata{Available: configured},
	}
}

func (idx *attribIndex) match(pid int, comm, cgroup string) processesTrich {
	if idx == nil {
		return processesTrich{Kind: attribKindOther}
	}
	if e, ok := idx.services[pid]; ok {
		return normalizeProcessesTrich(processesTrich{Kind: e.Kind, Profile: e.Profile, Context: e.Context})
	}
	if e, ok := idx.hosts[pid]; ok {
		return normalizeProcessesTrich(processesTrich{Kind: e.Kind, Profile: e.Profile, Context: e.Context})
	}
	if e, ok := idx.containerPids[pid]; ok {
		return normalizeProcessesTrich(processesTrich{
			Kind: e.Kind, Profile: e.Profile, Context: e.Context,
			Container: e.Container, Session: e.Session,
		})
	}
	if cgroup != "" && idx.hasContainers {
		for _, c := range idx.containers {
			matched := false
			if c.ID != "" && attrCgroupMatches(cgroup, c.ID) {
				matched = true
			}
			if !matched && c.Name != "" && attrCgroupMatches(cgroup, c.Name) {
				matched = true
			}
			if !matched {
				continue
			}
			if c.PID > 0 && pid == c.PID {
				return normalizeProcessesTrich(processesTrich{
					Kind: attribKindContainer, Profile: c.Profile, Context: c.Context,
					Container: c.Name, Session: c.Session,
				})
			}
			if c.Session != "" {
				return normalizeProcessesTrich(processesTrich{
					Kind: attribKindAgent, Profile: c.Profile, Context: c.Context,
					Container: c.Name, Session: c.Session,
				})
			}
			return normalizeProcessesTrich(processesTrich{
				Kind: attribKindContainer, Profile: c.Profile, Context: c.Context,
				Container: c.Name,
			})
		}
	}
	// Best-effort host window heuristic when no host.pid metadata was
	// available: the Wayland host's process comm is "trich-host".
	if comm == "trich-host" {
		return processesTrich{Kind: attribKindHost}
	}
	return processesTrich{Kind: attribKindOther}
}

func attrCgroupMatches(cgroup, token string) bool {
	if len(token) < 4 {
		return false
	}
	for pos := 0; pos < len(cgroup); {
		i := strings.Index(cgroup[pos:], token)
		if i < 0 {
			return false
		}
		s := pos + i
		e := s + len(token)
		leftOK := s == 0 || !attrTokenChar(cgroup[s-1])
		rightOK := e == len(cgroup) || !attrTokenChar(cgroup[e])
		if leftOK && rightOK {
			return true
		}
		pos = s + 1
	}
	return false
}

func attrTokenChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func attrReadFileAt(dirfd int, name string, maxBytes int) ([]byte, int) {
	// Returns status: 0 ok, 1 missing, 2 unsafe/denied.
	attribNotifyOpen(name)
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if err == syscall.ENOENT || err == syscall.ENOTDIR {
			return nil, 1
		}
		return nil, 2
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, 2
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, 2
	}
	if st.Uid != uint32(os.Geteuid()) {
		return nil, 2
	}
	if st.Mode&0o077 != 0 || st.Mode&0o7000 != 0 {
		return nil, 2
	}
	if st.Size < 0 || st.Size > int64(maxBytes) {
		return nil, 2
	}
	buf := make([]byte, 0, int(st.Size)+1)
	tmp := make([]byte, 4096)
	for len(buf) <= maxBytes {
		n, rerr := syscall.Read(fd, tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if len(buf) > maxBytes {
				return nil, 2
			}
		}
		if rerr != nil {
			return nil, 2
		}
		if n == 0 {
			break
		}
	}
	return buf, 0
}

func attrOpenDirAt(parentFd int, name string, ownerOnly bool) (int, int, []string) {
	// Returns fd, status (0 ok, 1 missing/non-dir, 2 unsafe/denied) and names.
	attribNotifyOpen(name)
	fd, err := syscall.Openat(parentFd, name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if err == syscall.ENOENT {
			return -1, 1, nil
		}
		if err == syscall.ENOTDIR {
			// Distinguish a symlink (ELOOP with O_NOFOLLOW) from a plain file.
			tryFd, tryErr := syscall.Openat(parentFd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
			if tryErr == syscall.ELOOP {
				return -1, 2, nil
			}
			if tryErr == nil {
				syscall.Close(tryFd)
			}
			return -1, 1, nil
		}
		return -1, 2, nil
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		syscall.Close(fd)
		return -1, 2, nil
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		syscall.Close(fd)
		return -1, 1, nil
	}
	if st.Uid != uint32(os.Geteuid()) {
		syscall.Close(fd)
		return -1, 2, nil
	}
	if ownerOnly {
		if st.Mode&0o077 != 0 || st.Mode&0o7000 != 0 {
			syscall.Close(fd)
			return -1, 2, nil
		}
	} else if st.Mode&0o022 != 0 || st.Mode&0o7000 != 0 {
		syscall.Close(fd)
		return -1, 2, nil
	}
	return fd, 0, nil
}

func attrReadDirNames(fd int, max int) ([]string, bool) {
	dup, err := syscall.Dup(fd)
	if err != nil {
		return nil, false
	}
	dirFile := os.NewFile(uintptr(dup), "attrib-dir")
	names, rerr := dirFile.Readdirnames(max + 1)
	_ = dirFile.Close()
	if rerr != nil && rerr != io.EOF {
		return nil, false
	}
	truncated := false
	if len(names) > max {
		names = names[:max]
		truncated = true
	}
	sort.Strings(names)
	return names, truncated
}

func attrSafeProfile(raw string) string {
	if !attribProfileRe.MatchString(raw) {
		return ""
	}
	return raw
}

func attrSafeContext(raw string) string {
	if !attribContextRe.MatchString(raw) {
		return ""
	}
	return raw
}

func attrSafeContainerName(raw string) string {
	if !attribContainerRe.MatchString(raw) {
		return ""
	}
	return raw
}

func attrSafeContainerID(raw string) string {
	if !attribContainerID.MatchString(raw) {
		return ""
	}
	return raw
}

func attrSafeBufferID(raw string) string {
	if !attribBufferIDRe.MatchString(raw) {
		return ""
	}
	return raw
}

func attrParsePid(data []byte) int {
	s := strings.TrimSpace(string(data))
	if s == "" || len(s) > 16 || !isAllDecimalDigits(s) {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 || v > 1<<30 {
		return 0
	}
	return int(v)
}

func attrParseProfileConfig(data []byte) string {
	var cfg struct {
		Profile string `json:"profile"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return attrSafeProfile(cfg.Profile)
}

func attrArgValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func attrParseServiceArgv(data []byte) string {
	var args []string
	if err := json.Unmarshal(data, &args); err != nil {
		return ""
	}
	if len(args) > 512 {
		return ""
	}
	return attrSafeContext(attrArgValue(args, "--context-id"))
}

func attrAddContainer(idx *attribIndex, data []byte, runtimeProfile, runtimeContext, dirBufferID string) {
	var m struct {
		Container   string `json:"container"`
		ContainerID string `json:"container_id"`
		PID         int    `json:"pid"`
		Context     string `json:"context"`
		ContextID   string `json:"context_id"`
		BufferID    string `json:"buffer_id"`
		Buffer      string `json:"buffer"`
		WorkspaceID string `json:"workspace_id"`
		Workspace   string `json:"workspace"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return
	}
	name := attrSafeContainerName(m.Container)
	id := attrSafeContainerID(m.ContainerID)
	if name == "" && id == "" {
		return
	}
	profile := runtimeProfile
	context := runtimeContext
	if context == "" {
		context = attrSafeContext(m.Context)
	}
	if context == "" {
		context = attrSafeContext(m.ContextID)
	}
	session := attrSafeBufferID(m.BufferID)
	if session == "" {
		session = attrSafeBufferID(m.Buffer)
	}
	if session == "" {
		session = attrSafeBufferID(m.WorkspaceID)
	}
	if session == "" {
		session = attrSafeBufferID(m.Workspace)
	}
	if session == "" && dirBufferID != "" {
		session = attrSafeBufferID(dirBufferID)
	}
	pid := m.PID
	if pid <= 0 || pid > 1<<30 {
		pid = 0
	}
	idx.containers = append(idx.containers, attribContainer{
		PID: pid, Name: name, ID: id, Profile: profile, Context: context, Session: session,
	})
	idx.hasContainers = true
	idx.meta.Containers++
	if pid > 0 {
		idx.containerPids[pid] = attribEntry{
			Kind: attribKindContainer, Profile: profile, Context: context,
			Container: name, Session: session,
		}
	}
}

func attrScanOpenCode(idx *attribIndex, runtimeFd int, profile, context string) {
	ocFd, st, _ := attrOpenDirAt(runtimeFd, "opencode", true)
	if st == 2 {
		idx.meta.UnsafeSkipped++
		return
	}
	if st != 0 {
		return
	}
	defer syscall.Close(ocFd)
	if data, fs := attrReadFileAt(ocFd, "server.json", attrMaxMetadataBytes); fs == 0 {
		attrAddContainer(idx, data, profile, context, "")
	} else if fs == 2 {
		idx.meta.UnsafeSkipped++
	}
	bufFd, bs, _ := attrOpenDirAt(ocFd, "buffers", true)
	if bs == 2 {
		idx.meta.UnsafeSkipped++
		return
	}
	if bs != 0 {
		return
	}
	defer syscall.Close(bufFd)
	names, truncated := attrReadDirNames(bufFd, attrMaxContainerDirs)
	if truncated {
		idx.meta.Truncated = true
	}
	for _, name := range names {
		childFd, cs, _ := attrOpenDirAt(bufFd, name, true)
		if cs == 2 {
			idx.meta.UnsafeSkipped++
			continue
		}
		if cs != 0 {
			continue
		}
		if data, fs := attrReadFileAt(childFd, "server.json", attrMaxMetadataBytes); fs == 0 {
			attrAddContainer(idx, data, profile, context, name)
		} else if fs == 2 {
			idx.meta.UnsafeSkipped++
		}
		syscall.Close(childFd)
	}
}

func attrParseRuntimeDir(idx *attribIndex, fd int) {
	profile := ""
	context := ""
	if data, st := attrReadFileAt(fd, "profile-config.json", attrMaxMetadataBytes); st == 0 {
		profile = attrParseProfileConfig(data)
	} else if st == 2 {
		idx.meta.UnsafeSkipped++
	}
	if data, st := attrReadFileAt(fd, "service.argv", attrMaxServiceArgvBytes); st == 0 {
		context = attrParseServiceArgv(data)
	} else if st == 2 {
		idx.meta.UnsafeSkipped++
	}
	if data, st := attrReadFileAt(fd, "service.pid", attrMaxAttrPidBytes); st == 0 {
		if pid := attrParsePid(data); pid > 0 {
			idx.services[pid] = attribEntry{Kind: attribKindService, Profile: profile, Context: context}
			idx.meta.Services++
		}
	} else if st == 2 {
		idx.meta.UnsafeSkipped++
	}
	if data, st := attrReadFileAt(fd, "host.pid", attrMaxAttrPidBytes); st == 0 {
		if pid := attrParsePid(data); pid > 0 {
			idx.hosts[pid] = attribEntry{Kind: attribKindHost, Profile: profile, Context: context}
			idx.meta.Hosts++
		}
	} else if st == 2 {
		idx.meta.UnsafeSkipped++
	}
	attrScanOpenCode(idx, fd, profile, context)
}

func attrHasRuntimeMarker(root string) bool {
	for _, name := range []string{"service.pid", "service.argv", "profile-config.json", "host.pid", "opencode"} {
		if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
			return true
		}
	}
	return false
}

// scanAttribution refreshes the best-effort attribution index for one scan.
// A configured root may be a runtime directory itself or a parent directory
// whose immediate owner-only children are runtime directories. Missing,
// symlinked, unowned, or group/other-readable/writable metadata is skipped
// silently and only counted; no errors or paths are surfaced.
func scanAttribution(root string) *attribIndex {
	idx := newAttribIndex(root != "")
	if root == "" {
		return idx
	}
	idx.meta.Roots = 1
	fi, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			idx.meta.MissingSkipped++
		} else {
			idx.meta.UnsafeSkipped++
		}
		return idx
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		idx.meta.UnsafeSkipped++
		return idx
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if st.Uid != uint32(os.Geteuid()) || fi.Mode().Perm()&0o022 != 0 {
			idx.meta.UnsafeSkipped++
			return idx
		}
	}
	rootFd, err := syscall.Open(root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		idx.meta.UnsafeSkipped++
		return idx
	}
	defer syscall.Close(rootFd)
	var rst syscall.Stat_t
	if err := syscall.Fstat(rootFd, &rst); err != nil || rst.Uid != uint32(os.Geteuid()) ||
		rst.Mode&syscall.S_IFMT != syscall.S_IFDIR || rst.Mode&0o022 != 0 {
		idx.meta.UnsafeSkipped++
		return idx
	}
	if attrHasRuntimeMarker(root) {
		idx.meta.Runtimes++
		attrParseRuntimeDir(idx, rootFd)
		return idx
	}
	names, truncated := attrReadDirNames(rootFd, attrMaxRuntimeChildren)
	if truncated {
		idx.meta.Truncated = true
	}
	for _, name := range names {
		childFd, st, _ := attrOpenDirAt(rootFd, name, true)
		if st == 2 {
			idx.meta.UnsafeSkipped++
			continue
		}
		if st != 0 {
			continue
		}
		idx.meta.Runtimes++
		attrParseRuntimeDir(idx, childFd)
		syscall.Close(childFd)
	}
	return idx
}
