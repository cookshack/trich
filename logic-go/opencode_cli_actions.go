package logic

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// ---- status ----

type ocStatusOut struct {
	Schema       string           `json:"schema"`
	State        string           `json:"state"`
	Running      bool             `json:"running"`
	Healthy      bool             `json:"healthy"`
	RuntimeDir   string           `json:"runtime_dir"`
	MetadataDir  string           `json:"metadata_dir"`
	PasswordFile *string          `json:"password_file,omitempty"`
	Log          string           `json:"log"`
	BufferID     *string          `json:"buffer_id,omitempty"`
	WorkspaceID  *string          `json:"workspace_id"`
	Container    *string          `json:"container"`
	ContainerID  *string          `json:"container_id,omitempty"`
	Runtime      *string          `json:"runtime"`
	URL          *string          `json:"url"`
	Port         *int             `json:"port"`
	Pid          *int             `json:"pid"`
	Work         *string          `json:"work"`
	Context      *string          `json:"context"`
	Worktree     *string          `json:"worktree,omitempty"`
	DataDir      *string          `json:"data_dir,omitempty"`
	Image        *string          `json:"image"`
	Version      *string          `json:"version"`
	Mounts       []containerMount `json:"mounts,omitempty"`
	Reason       *string          `json:"reason"`
}

func ocStrPtr(s string) *string { return &s }
func ocIntPtr(n int) *int       { return &n }

func ocStatusBase(runtime string) *ocStatusOut {
	return &ocStatusOut{
		Schema: ocSchemaStatus, State: "stopped", Running: false, Healthy: false,
		RuntimeDir: runtime, MetadataDir: filepath.Join(runtime, "opencode"),
		Log: filepath.Join(runtime, "opencode", "opencode.log"),
	}
}

func ocHumanStatus(out *ocStatusOut) {
	line := ""
	if out.State == "stopped" {
		line = "not running"
	} else {
		line = out.State
	}
	if out.BufferID != nil {
		line += " buffer=" + *out.BufferID
	}
	if out.WorkspaceID != nil {
		line += " workspace=" + *out.WorkspaceID
	}
	if out.Container != nil {
		line += " container=" + *out.Container
	}
	if out.Runtime != nil {
		line += " runtime=" + *out.Runtime
	}
	if out.URL != nil {
		line += " url=" + *out.URL
	}
	if out.Port != nil {
		line += " port=" + strconv.Itoa(*out.Port)
	}
	if out.Pid != nil {
		line += " pid=" + strconv.Itoa(*out.Pid)
	}
	if out.Work != nil {
		line += " work=" + *out.Work
	}
	if out.Context != nil {
		line += " context=" + *out.Context
	}
	if out.Image != nil {
		line += " image=" + *out.Image
	}
	if out.Version != nil {
		line += " version=" + *out.Version
	}
	line += " runtime-dir=" + out.RuntimeDir + " log=" + out.Log
	if out.Reason != nil {
		line += " reason=" + ocRedact(*out.Reason)
	}
	fmt.Fprint(ocStdout, ocRedact(line)+"\n")
}

func ocBufferStatusBase(runtime, bufferID string) *ocStatusOut {
	metadataDir := filepath.Join(runtime, "opencode", "buffers", bufferID)
	return &ocStatusOut{
		Schema: ocSchemaStatus, State: "stopped", Running: false, Healthy: false,
		RuntimeDir: runtime, MetadataDir: metadataDir,
		PasswordFile: ocStrPtr(filepath.Join(metadataDir, "password")),
		Log:          filepath.Join(metadataDir, "opencode.log"),
		BufferID:     ocStrPtr(bufferID), WorkspaceID: nil,
		ContainerID: nil, Worktree: ocStrPtr(""), DataDir: ocStrPtr(""),
		Mounts: []containerMount{},
	}
}

func ocEmitStatusOut(out *ocStatusOut, jsonOut bool) {
	if jsonOut {
		ocPrintJSON(out)
	} else {
		ocHumanStatus(out)
	}
}

func ocComputeBufferStatus(runtime, bufferID string, expectedWorkspaceID string, explicitWorkspace bool) (*ocStatusOut, int, error) {
	out := ocBufferStatusBase(runtime, bufferID)
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return nil, 0, err
	}
	if rtSt == nil {
		out.Reason = ocStrPtr("runtime missing: " + runtime)
		return out, 1, nil
	}
	metadataDir := out.MetadataDir
	if st, _ := ocLstatSafe(metadataDir); st == nil {
		out.Reason = ocStrPtr("buffer metadata missing: " + metadataDir)
		return out, 1, nil
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
		return nil, 0, err
	}
	meta, err := ocLoadBufferMeta(metadataDir, runtime, bufferID, true)
	if err != nil {
		return nil, 0, err
	}
	if meta == nil {
		out.Reason = ocStrPtr("server metadata missing: " + filepath.Join(metadataDir, "server.json"))
		return out, 1, nil
	}
	ocRegisterHostAuthSecrets()
	ocRegisterAuthSecretsForPath(meta.authPath)
	out.WorkspaceID = ocStrPtr(meta.workspaceID)
	out.Container = ocStrPtr(meta.container)
	if meta.containerID != "" {
		out.ContainerID = ocStrPtr(meta.containerID)
	}
	out.Runtime = ocStrPtr(meta.runtime)
	out.URL = ocStrPtr(meta.url)
	out.Port = ocIntPtr(meta.port)
	out.Pid = ocIntPtr(meta.pid)
	out.Work = ocStrPtr(meta.work)
	out.Context = ocStrPtr(meta.context)
	out.Worktree = ocStrPtr(meta.worktree)
	out.DataDir = ocStrPtr(meta.dataDir)
	out.Image = ocStrPtr(meta.image)
	out.Version = ocStrPtr(meta.version)
	mounts := make([]containerMount, 0, len(meta.mounts))
	for _, m := range meta.mounts {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: m.Path, Ro: ro})
	}
	out.Mounts = mounts
	if meta.bufferID != bufferID || (explicitWorkspace && meta.workspaceID != expectedWorkspaceID) {
		out.State = "mismatch"
		out.Reason = ocStrPtr("metadata identity does not match requested buffer/workspace")
		return out, 2, nil
	}
	rt, rerr := ocFindRecordedRuntime(meta.runtime)
	if rerr != nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(rerr.Error())
		return out, 2, nil
	}
	info, ierr := ocInspectContainer(rt, meta.container)
	if ierr != nil {
		return nil, 0, ierr
	}
	if !info.exists {
		out.State = "stale"
		out.Reason = ocStrPtr("recorded container is not present")
		return out, 2, nil
	}
	if !info.running {
		state := info.status
		if state == "" {
			state = "unknown"
		}
		out.State = "stale"
		out.Reason = ocStrPtr("recorded container is not running (state: " + state + ")")
		return out, 2, nil
	}
	if !info.labelsKnown || !ocLabelsOwnedBuffer(info.labels, ocRuntimeHash(runtime), meta.context,
		meta.work, meta.bufferID, meta.workspaceID) {
		out.State = "mismatch"
		out.Reason = ocStrPtr("container labels do not identify this runtime/context/buffer")
		return out, 2, nil
	}
	passwordPtr, pwErr := ocReadPassword(metadataDir)
	if pwErr != nil {
		return nil, 0, pwErr
	}
	if passwordPtr == nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr("password metadata missing or invalid")
		return out, 2, nil
	}
	health := ocCheckHealth(meta.url, *passwordPtr, ocStatusHealthTimeoutMs*1e6, nil, "", "")
	if !health.ok {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(health.why)
		return out, 2, nil
	}
	if health.version != "" {
		out.Version = ocStrPtr(health.version)
	}
	out.State = "running"
	out.Running = true
	out.Healthy = true
	return out, 0, nil
}

func ocStatusBufferCmd(runtime string, opts *ocLookupOpts) int {
	containerOpts := &ocContainerOpts{bufferID: opts.bufferID, workspaceID: opts.workspaceID}
	ident, err := ocResolveBufferIdentityLookup(runtime, containerOpts)
	if err != nil {
		return ocHandleTopError(err)
	}
	if ident == nil {
		return ocHandleTopError(ocNewErr("--buffer-id or --workspace-id is required for per-buffer status", 2))
	}
	out, code, cerr := ocComputeBufferStatus(runtime, ident.bufferID, ident.workspaceID, ident.explicitWorkspace)
	if cerr != nil {
		return ocHandleTopError(cerr)
	}
	ocEmitStatusOut(out, opts.json)
	return code
}

func ocListBufferIds(runtime string) ([]string, error) {
	buffersDir := filepath.Join(runtime, "opencode", "buffers")
	st, err := ocLstatSafe(buffersDir)
	if err != nil {
		return nil, ocNewErr("cannot inspect buffer metadata root "+buffersDir+": "+err.Error(), 1)
	}
	if st == nil {
		return []string{}, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil, ocNewErr("buffer metadata root is not a directory (symlinks refused): "+buffersDir, 2)
	}
	entries, rerr := os.ReadDir(buffersDir)
	if rerr != nil {
		return []string{}, nil
	}
	names := []string{}
	for _, entry := range entries {
		if entry.IsDir() && ocBufferIDRe.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func ocHasBufferDirs(runtime string) bool {
	if st, _ := ocLstatSafe(runtime); st == nil {
		return false
	}
	ids, err := ocListBufferIds(runtime)
	if err != nil {
		return false
	}
	return len(ids) > 0
}

func ocStatusListCmd(runtime string, opts *ocLookupOpts) int {
	ocRegisterHostAuthSecrets()
	type statusAll struct {
		Schema      string         `json:"schema"`
		RuntimeDir  string         `json:"runtime_dir"`
		MetadataDir string         `json:"metadata_dir"`
		Buffers     []*ocStatusOut `json:"buffers"`
		Reason      *string        `json:"reason"`
	}
	out := statusAll{
		Schema: ocSchemaStatusAll, RuntimeDir: runtime,
		MetadataDir: filepath.Join(runtime, "opencode"), Buffers: []*ocStatusOut{},
	}
	rtSt, _ := ocValidateRuntimePath(runtime, false)
	if rtSt == nil {
		out.Reason = ocStrPtr("runtime missing: " + runtime)
		if opts.json {
			ocPrintJSON(out)
		} else {
			fmt.Fprint(ocStdout, ocRedact("not running runtime-dir="+runtime+" reason="+*out.Reason)+"\n")
		}
		return 1
	}
	buffersDir := filepath.Join(runtime, "opencode", "buffers")
	if st, _ := ocLstatSafe(buffersDir); st != nil {
		if _, err := ocEnsurePrivateDir(buffersDir, "buffer metadata root"); err != nil {
			return ocHandleTopError(err)
		}
	}
	ids, err := ocListBufferIds(runtime)
	if err != nil {
		return ocHandleTopError(err)
	}
	for _, id := range ids {
		bout, _, cerr := ocComputeBufferStatus(runtime, id, "", false)
		if cerr != nil {
			return ocHandleTopError(cerr)
		}
		out.Buffers = append(out.Buffers, bout)
	}
	if opts.json {
		ocPrintJSON(out)
	} else if len(out.Buffers) == 0 {
		fmt.Fprint(ocStdout, "no buffers runtime-dir="+runtime+"\n")
	} else {
		for _, b := range out.Buffers {
			ocHumanStatus(b)
		}
	}
	return 0
}

func ocStatusCmd(opts *ocLookupOpts) int {
	runtime := ocResolveRuntimeArg(opts.runtime)
	ocRegisterHostAuthSecrets()
	if opts.all {
		return ocStatusListCmd(runtime, opts)
	}
	if opts.bufferID != nil || opts.workspaceID != nil {
		return ocStatusBufferCmd(runtime, opts)
	}
	if st, _ := ocLstatSafe(runtime); st != nil {
		if sst, _ := ocLstatSafe(filepath.Join(runtime, "opencode", "server.json")); sst == nil && ocHasBufferDirs(runtime) {
			return ocStatusListCmd(runtime, opts)
		}
	}
	out := ocStatusBase(runtime)
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return ocHandleTopError(err)
	}
	if rtSt == nil {
		out.Reason = ocStrPtr("runtime missing: " + runtime)
		ocEmitStatusOut(out, opts.json)
		return 1
	}
	metadataDir := out.MetadataDir
	if st, _ := ocLstatSafe(metadataDir); st == nil {
		out.Reason = ocStrPtr("opencode metadata missing: " + metadataDir)
		ocEmitStatusOut(out, opts.json)
		return 1
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "opencode metadata dir"); err != nil {
		return ocHandleTopError(err)
	}
	meta, merr := ocLoadServerMeta(metadataDir, runtime)
	if merr != nil {
		return ocHandleTopError(merr)
	}
	if meta == nil {
		out.Reason = ocStrPtr("server metadata missing: " + filepath.Join(metadataDir, "server.json"))
		ocEmitStatusOut(out, opts.json)
		return 1
	}
	out.Container = ocStrPtr(metaString(meta, "container"))
	out.Runtime = ocStrPtr(metaString(meta, "runtime"))
	out.URL = ocStrPtr(metaString(meta, "url"))
	out.Port = ocIntPtr(metaPortOf(meta))
	pid, _ := ocJSONInt(meta["pid"])
	out.Pid = ocIntPtr(pid)
	out.Work = ocStrPtr(metaString(meta, "work"))
	out.Context = ocStrPtr(metaString(meta, "context"))
	out.Image = ocStrPtr(metaString(meta, "image"))
	out.Version = ocStrPtr(metaString(meta, "version"))
	rt, rerr := ocFindRecordedRuntime(metaString(meta, "runtime"))
	if rerr != nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(rerr.Error())
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	info, ierr := ocInspectContainer(rt, metaString(meta, "container"))
	if ierr != nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(ierr.Error())
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	if !info.exists {
		out.State = "stale"
		out.Reason = ocStrPtr("recorded container is not present")
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	if !info.running {
		state := info.status
		if state == "" {
			state = "unknown"
		}
		out.State = "stale"
		out.Reason = ocStrPtr("recorded container is not running (state: " + state + ")")
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	if !info.labelsKnown || !ocLabelsOwned(info.labels, ocRuntimeHash(runtime),
		metaString(meta, "context"), metaString(meta, "work")) {
		out.State = "mismatch"
		out.Reason = ocStrPtr("container labels do not identify this runtime/context")
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	passwordPtr, pwErr := ocReadPassword(metadataDir)
	if pwErr != nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(pwErr.Error())
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	if passwordPtr == nil {
		out.State = "unhealthy"
		out.Reason = ocStrPtr("password metadata missing or invalid")
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	health := ocCheckHealth(metaString(meta, "url"), *passwordPtr, ocStatusHealthTimeoutMs*1e6, nil, "", "")
	if !health.ok {
		out.State = "unhealthy"
		out.Reason = ocStrPtr(health.why)
		ocEmitStatusOut(out, opts.json)
		return 2
	}
	if health.version != "" {
		out.Version = ocStrPtr(health.version)
	}
	out.State = "running"
	out.Running = true
	out.Healthy = true
	ocEmitStatusOut(out, opts.json)
	return 0
}

// ---- stop ----

type ocStopOut struct {
	Schema       string   `json:"schema"`
	Stopped      bool     `json:"stopped"`
	NotRunning   bool     `json:"not_running"`
	RuntimeDir   string   `json:"runtime_dir"`
	MetadataDir  string   `json:"metadata_dir"`
	PasswordFile *string  `json:"password_file,omitempty"`
	Log          string   `json:"log"`
	BufferID     *string  `json:"buffer_id,omitempty"`
	WorkspaceID  *string  `json:"workspace_id,omitempty"`
	Container    *string  `json:"container"`
	Runtime      *string  `json:"runtime"`
	Cleaned      []string `json:"cleaned"`
}

func ocStopBase(runtime string) *ocStopOut {
	return &ocStopOut{
		Schema: ocSchemaStop, NotRunning: true, RuntimeDir: runtime,
		MetadataDir: filepath.Join(runtime, "opencode"),
		Log:         filepath.Join(runtime, "opencode", "opencode.log"),
		Cleaned:     []string{},
	}
}

func ocHumanStop(out *ocStopOut) {
	line := "not running"
	if out.Stopped {
		line = "stopped container=" + *out.Container + " runtime=" + *out.Runtime
	}
	if out.BufferID != nil {
		line += " buffer=" + *out.BufferID
	}
	line += " runtime-dir=" + out.RuntimeDir
	if len(out.Cleaned) > 0 {
		line += " cleaned=" + strings.Join(out.Cleaned, ",")
	}
	line += " log=" + out.Log
	fmt.Fprint(ocStdout, ocRedact(line)+"\n")
}

func ocEmitStopOut(out *ocStopOut, jsonOut bool) {
	if jsonOut {
		ocPrintJSON(out)
	} else {
		ocHumanStop(out)
	}
}

var (
	ocCorruptMetaExcludeRe = regexp.MustCompile(`(?i)permission|symlink|owned|non-regular|not a directory|changed during|too large|cannot open|cannot read`)
	ocCorruptMetaPrefixRe  = regexp.MustCompile(`^(invalid/unsafe server metadata|invalid server metadata|server metadata |refusing server metadata with secret-like|duplicate server metadata)`)
)

func ocIsCorruptMetadataError(err error) bool {
	var ce *ocCliError
	if !errors.As(err, &ce) || ce.code != 2 {
		return false
	}
	m := ce.message
	if ocCorruptMetaExcludeRe.MatchString(m) {
		return false
	}
	return ocCorruptMetaPrefixRe.MatchString(m)
}

func ocAvailableRuntimes(kindHint string) []ocRuntime {
	out := []ocRuntime{}
	kinds := []string{"docker", "podman"}
	if kindHint != "" {
		kinds = []string{kindHint}
	}
	for _, kind := range kinds {
		if kind != "docker" && kind != "podman" {
			continue
		}
		if p := ocFindOnPath(kind); p != "" {
			out = append(out, ocRuntime{kind: kind, path: p})
		}
	}
	return out
}

func ocSafeLabelContext(context string) bool {
	return context != "" && !ocHasUnsafePathChars(context)
}

func ocSafeLabelPath(work string) bool {
	return strings.HasPrefix(work, "/") && work != "/" && !ocHasUnsafePathChars(work) &&
		!strings.Contains(work, ":") && !hasDotDot(work)
}

func ocScannedNameMatches(runtime, name, context, bufferID string, hasBuffer bool) bool {
	if strings.HasPrefix(name, "trich-code-") {
		if !hasBuffer {
			return name == ocExpectedContainerName(runtime, context)
		}
		exp, err := ocExpectedBufferContainerName(runtime, context, bufferID)
		return err == nil && name == exp
	}
	if !strings.HasPrefix(name, "trich-opencode-") {
		return true
	}
	if !hasBuffer {
		if name == ocExpectedContainerName(runtime, context) {
			return true
		}
		return strings.HasPrefix(name, "trich-opencode-"+ocSanitizeContext(context)+"-")
	}
	if exp, err := ocExpectedBufferContainerName(runtime, context, bufferID); err == nil && name == exp {
		return true
	}
	return strings.HasPrefix(name, "trich-opencode-"+ocSanitizeContext(context)+"-"+bufferID+"-")
}

type ocScannedIdentity struct {
	context   string
	workspace string
	work      string
}

func ocVerifyScannedLegacyLabels(runtime, name string, labels map[string]string) *ocScannedIdentity {
	rhash := ocRuntimeHash(runtime)
	if !ocContainerNameValid(name) {
		return nil
	}
	if labels == nil || labels["trich.opencode"] != "1" || labels["trich.component"] != "opencode" ||
		labels["trich.runtime"] != rhash {
		return nil
	}
	if b, ok := labels["trich.buffer"]; ok && b != "" {
		return nil
	}
	context := labels["trich.context"]
	work := labels["trich.work"]
	if !ocSafeLabelContext(context) || !ocSafeLabelPath(work) {
		return nil
	}
	if !ocScannedNameMatches(runtime, name, context, "", false) {
		return nil
	}
	if !ocLabelsOwned(labels, rhash, context, work) {
		return nil
	}
	return &ocScannedIdentity{context: context, work: work}
}

func ocVerifyScannedBufferLabels(runtime, name, bufferID string, labels map[string]string) *ocScannedIdentity {
	rhash := ocRuntimeHash(runtime)
	if !ocContainerNameValid(name) {
		return nil
	}
	if labels == nil || labels["trich.buffer"] != bufferID {
		return nil
	}
	if labels["trich.opencode"] != "1" || labels["trich.component"] != "opencode" ||
		labels["trich.runtime"] != rhash {
		return nil
	}
	context := labels["trich.context"]
	workspace := labels["trich.workspace"]
	work := labels["trich.work"]
	if !ocSafeLabelContext(context) || !ocSafeLabelPath(work) || !ocBufferIDRe.MatchString(workspace) {
		return nil
	}
	if !ocScannedNameMatches(runtime, name, context, bufferID, true) {
		return nil
	}
	if !ocLabelsOwnedBuffer(labels, rhash, context, work, bufferID, workspace) {
		return nil
	}
	return &ocScannedIdentity{context: context, workspace: workspace, work: work}
}

type ocScanEntry struct {
	rt          ocRuntime
	name        string
	info        ocInspectInfo
	labels      map[string]string
	kind        string
	ident       *ocScannedIdentity
	bufferID    string
	workspaceID string
	context     string
}

type ocScanSkipped struct {
	Container   string  `json:"container"`
	Runtime     string  `json:"runtime"`
	Reason      string  `json:"reason"`
	BufferID    *string `json:"buffer_id,omitempty"`
	hasBufferID bool
}

type ocScanOpts struct {
	mode        string // buffer | legacy | any
	bufferID    string
	workspaceID string
	contextID   *string
	kindHint    string
}

func ocScanOwnedRuntimeContainers(runtime string, opts ocScanOpts) ([]ocScanEntry, []ocScanSkipped, error) {
	mode := opts.mode
	if mode == "" {
		if opts.bufferID != "" {
			mode = "buffer"
		} else {
			mode = "legacy"
		}
	}
	owned := []ocScanEntry{}
	skipped := []ocScanSkipped{}
	seen := map[string]bool{}
	for _, rt := range ocAvailableRuntimes(opts.kindHint) {
		names := ocListRuntimeContainers(rt, ocRuntimeHash(runtime))
		for _, name := range names {
			key := rt.kind + ":" + name
			if seen[key] {
				continue
			}
			seen[key] = true
			info, err := ocInspectContainer(rt, name)
			if err != nil {
				return nil, nil, err
			}
			if !info.exists {
				continue
			}
			if !info.labelsKnown {
				skipped = append(skipped, ocScanSkipped{Container: name, Runtime: rt.kind, Reason: "labels_unverifiable"})
				continue
			}
			labels := info.labels
			hasBuffer := labels["trich.buffer"] != ""
			kind := ""
			var ident *ocScannedIdentity
			if mode == "buffer" {
				if labels["trich.buffer"] != opts.bufferID {
					continue
				}
				kind = "buffer"
				ident = ocVerifyScannedBufferLabels(runtime, name, opts.bufferID, labels)
			} else if mode == "legacy" {
				if hasBuffer {
					continue
				}
				kind = "legacy"
				ident = ocVerifyScannedLegacyLabels(runtime, name, labels)
			} else {
				if hasBuffer {
					kind = "buffer"
					ident = ocVerifyScannedBufferLabels(runtime, name, labels["trich.buffer"], labels)
				} else {
					kind = "legacy"
					ident = ocVerifyScannedLegacyLabels(runtime, name, labels)
				}
			}
			if ident == nil {
				s := ocScanSkipped{Container: name, Runtime: rt.kind, Reason: "foreign_or_mismatched_labels"}
				if hasBuffer {
					b := labels["trich.buffer"]
					s.BufferID = &b
					s.hasBufferID = true
				}
				skipped = append(skipped, s)
				continue
			}
			if opts.contextID != nil && ident.context != *opts.contextID {
				skipped = append(skipped, ocScanSkipped{Container: name, Runtime: rt.kind, Reason: "context_mismatch"})
				continue
			}
			if opts.workspaceID != "" && ident.workspace != "" && ident.workspace != opts.workspaceID {
				skipped = append(skipped, ocScanSkipped{Container: name, Runtime: rt.kind, Reason: "workspace_mismatch"})
				continue
			}
			entry := ocScanEntry{
				rt: rt, name: name, info: info, labels: labels, kind: kind, ident: ident,
				context: ident.context,
			}
			if kind == "buffer" {
				entry.bufferID = labels["trich.buffer"]
				entry.workspaceID = ident.workspace
			}
			owned = append(owned, entry)
		}
	}
	return owned, skipped, nil
}

func ocListRuntimeContainers(rt ocRuntime, rhash string) []string {
	res := ocRunRuntime(rt.path, []string{"ps", "-a", "--filter", "label=trich.opencode=1",
		"--filter", "label=trich.runtime=" + rhash, "--format", "{{.Names}}"}, 5000, nil)
	if res.hasErr || res.status != 0 {
		return []string{}
	}
	names := []string{}
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(res.stdout, "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(raw)
		if ocContainerNameValid(name) && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func ocStopScannedContainer(rt ocRuntime, name string, verifyLabels func(map[string]string) bool) (bool, error) {
	info, err := ocInspectContainer(rt, name)
	if err != nil {
		return false, err
	}
	if !info.exists {
		return false, nil
	}
	if !info.labelsKnown {
		return false, ocNewErr("refusing to stop container "+name+": cannot verify labels/identity", 2)
	}
	if !verifyLabels(info.labels) {
		return false, ocNewErr("refusing to stop container "+name+
			": labels do not identify it as owned by this runtime/context/identity (foreign or mismatched)", 2)
	}
	if info.running {
		stop := ocRunRuntime(rt.path, []string{"stop", "-t", "2", name}, 15000, nil)
		if stop.status != 0 {
			after, aerr := ocInspectContainer(rt, name)
			if aerr == nil && after.exists && after.running {
				tail := ocRuntimeTail(&stop, 500)
				if tail == "" {
					tail = "no output"
				}
				return false, ocNewErr("failed to stop container "+name+": "+tail, 1)
			}
		}
	}
	rm := ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
	if rm.status != 0 {
		after, aerr := ocInspectContainer(rt, name)
		if aerr == nil && after.exists {
			tail := ocRuntimeTail(&rm, 500)
			if tail == "" {
				tail = "no output"
			}
			return false, ocNewErr("failed to remove container "+name+": "+tail, 1)
		}
	}
	return true, nil
}

func ocCleanupOrphanMetadataDir(metadataDir string) ([]string, bool, error) {
	st, err := ocLstatSafe(metadataDir)
	if err != nil {
		return nil, false, ocNewErr("cannot inspect metadata path "+metadataDir+": "+err.Error(), 1)
	}
	if st == nil {
		return []string{}, false, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil, false, ocNewErr("refusing to clean non-directory metadata path: "+metadataDir, 2)
	}
	cleaned, cerr := ocCleanStaleMetadataFiles(metadataDir)
	if cerr != nil {
		return nil, false, cerr
	}
	removedDir := false
	if entries, rerr := os.ReadDir(metadataDir); rerr == nil && len(entries) == 0 {
		if os.Remove(metadataDir) == nil {
			removedDir = true
		}
	}
	return cleaned, removedDir, nil
}

func ocStopLegacyCmd(runtime string) (*ocStopOut, error) {
	out := ocStopBase(runtime)
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return nil, err
	}
	if rtSt == nil {
		return out, nil
	}
	metadataDir := out.MetadataDir
	mdSt, _ := ocLstatSafe(metadataDir)
	var meta map[string]any
	if mdSt != nil {
		if _, err := ocEnsurePrivateDir(metadataDir, "opencode metadata dir"); err != nil {
			return nil, err
		}
		m, merr := ocLoadServerMeta(metadataDir, runtime)
		if merr != nil {
			return nil, merr
		}
		meta = m
	}
	if meta == nil {
		owned, skipped, serr := ocScanOwnedRuntimeContainers(runtime, ocScanOpts{mode: "legacy"})
		if serr != nil {
			return nil, serr
		}
		hasSkippedOther := false
		for _, s := range skipped {
			if s.Reason != "context_mismatch" {
				hasSkippedOther = true
			}
		}
		if hasSkippedOther && len(owned) == 0 {
			return nil, ocNewErr("refusing to stop legacy container: labels do not identify "+
				"an owned container for runtime/context", 2)
		}
		stopped := []ocScanEntry{}
		for _, entry := range owned {
			ok, serr := ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
				return ocVerifyScannedLegacyLabels(runtime, entry.name, labels) != nil
			})
			if serr != nil {
				return nil, serr
			}
			if ok {
				stopped = append(stopped, entry)
			}
		}
		if len(stopped) > 0 {
			out.Container = ocStrPtr(stopped[0].name)
			out.Runtime = ocStrPtr(stopped[0].rt.kind)
			out.Stopped = true
			out.NotRunning = false
		}
		if mdSt != nil {
			cleaned, _, cerr := ocCleanupOrphanMetadataDir(metadataDir)
			if cerr != nil {
				return nil, cerr
			}
			out.Cleaned = cleaned
		}
		if len(stopped) > 0 {
			if st, _ := ocLstatSafe(out.Log); st != nil {
				ocLogLine(out.Log, "stopped orphan container="+*out.Container)
			}
		}
		return out, nil
	}
	metaCtx := metaString(meta, "context")
	metaContainer := metaString(meta, "container")
	expected := ocExpectedContainerName(runtime, metaCtx)
	if !ocIsExpectedContainerName(metaContainer, runtime, metaCtx) {
		return nil, ocNewErr("refusing to stop container \""+metaContainer+
			"\": metadata container does not match runtime/context container \""+expected+"\"", 2)
	}
	rt, rerr := ocFindRecordedRuntime(metaString(meta, "runtime"))
	if rerr != nil {
		return nil, rerr
	}
	info, ierr := ocInspectContainer(rt, metaContainer)
	if ierr != nil {
		return nil, ierr
	}
	if !info.exists {
		cleaned, cerr := ocCleanStaleMetadataFiles(metadataDir)
		if cerr != nil {
			return nil, cerr
		}
		out.Cleaned = cleaned
		return out, nil
	}
	if !info.labelsKnown {
		return nil, ocNewErr("refusing to stop container "+metaContainer+": cannot verify labels/identity", 2)
	}
	if !ocLabelsOwned(info.labels, ocRuntimeHash(runtime), metaCtx, metaString(meta, "work")) {
		return nil, ocNewErr("refusing to stop container "+metaContainer+
			": labels do not identify it as owned by this runtime/context (foreign container)", 2)
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	ocRegisterHostAuthSecrets()
	ocRegisterAuthSecretsForPath(metaString(meta, "auth_path"))
	_, _ = ocReadPassword(metadataDir)
	if st, _ := ocLstatSafe(logPath); st != nil {
		if _, rerr := ocRequirePrivateFile(logPath, "opencode log"); rerr != nil {
			return nil, rerr
		}
		ocFetchContainerLogs(rt, metaContainer, logPath)
	}
	if info.running {
		stop := ocRunRuntime(rt.path, []string{"stop", "-t", "2", metaContainer}, 15000, nil)
		if stop.status != 0 {
			after, aerr := ocInspectContainer(rt, metaContainer)
			if aerr == nil && after.exists && after.running {
				tail := ocRuntimeTail(&stop, 500)
				if tail == "" {
					tail = "no output"
				}
				return nil, ocNewErr("failed to stop container "+metaContainer+": "+tail, 1)
			}
		}
	}
	rm := ocRunRuntime(rt.path, []string{"rm", "-f", metaContainer}, 15000, nil)
	if rm.status != 0 {
		after, aerr := ocInspectContainer(rt, metaContainer)
		if aerr == nil && after.exists {
			tail := ocRuntimeTail(&rm, 500)
			if tail == "" {
				tail = "no output"
			}
			return nil, ocNewErr("failed to remove container "+metaContainer+": "+tail, 1)
		}
	}
	out.Container = ocStrPtr(metaContainer)
	out.Runtime = ocStrPtr(metaString(meta, "runtime"))
	out.Stopped = true
	out.NotRunning = false
	cleaned, cerr := ocCleanStaleMetadataFiles(metadataDir)
	if cerr != nil {
		return nil, cerr
	}
	out.Cleaned = cleaned
	if st, _ := ocLstatSafe(logPath); st != nil {
		ocLogLine(logPath, "stopped container="+metaContainer)
	}
	return out, nil
}

func ocBufferStopBase(runtime, bufferID string) *ocStopOut {
	metadataDir := filepath.Join(runtime, "opencode", "buffers", bufferID)
	return &ocStopOut{
		Schema: ocSchemaStop, NotRunning: true, RuntimeDir: runtime, MetadataDir: metadataDir,
		PasswordFile: ocStrPtr(filepath.Join(metadataDir, "password")),
		Log:          filepath.Join(metadataDir, "opencode.log"),
		BufferID:     ocStrPtr(bufferID), WorkspaceID: nil, Cleaned: []string{},
	}
}

func ocStopOneBufferLocked(runtime, bufferID, requestedWorkspaceID string, explicitWorkspace bool) (*ocStopOut, error) {
	out := ocBufferStopBase(runtime, bufferID)
	metadataDir := out.MetadataDir
	mdSt, _ := ocLstatSafe(metadataDir)
	var meta *ocBufferMeta
	if mdSt != nil {
		if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
			return nil, err
		}
		if st, _ := ocLstatSafe(filepath.Join(metadataDir, "server.json")); st != nil {
			m, merr := ocLoadBufferMeta(metadataDir, runtime, bufferID, true)
			if merr != nil {
				return nil, merr
			}
			meta = m
		}
	}
	if meta == nil {
		scanOpts := ocScanOpts{mode: "buffer", bufferID: bufferID}
		if explicitWorkspace {
			scanOpts.workspaceID = requestedWorkspaceID
		}
		owned, skipped, serr := ocScanOwnedRuntimeContainers(runtime, scanOpts)
		if serr != nil {
			return nil, serr
		}
		hasWorkspaceMismatch := false
		for _, s := range skipped {
			if s.Reason == "workspace_mismatch" {
				hasWorkspaceMismatch = true
			}
		}
		if hasWorkspaceMismatch && len(owned) == 0 {
			return nil, ocNewErr("refusing to stop buffer "+bufferID+
				": container workspace labels do not match requested --workspace-id \""+requestedWorkspaceID+"\"", 2)
		}
		if len(skipped) > 0 && len(owned) == 0 {
			return nil, ocNewErr("refusing to stop buffer "+bufferID+
				": container labels do not identify it as owned by this runtime/context/buffer (foreign container)", 2)
		}
		stopped := []ocScanEntry{}
		for _, entry := range owned {
			ok, sserr := ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
				return ocVerifyScannedBufferLabels(runtime, entry.name, entry.bufferID, labels) != nil
			})
			if sserr != nil {
				return nil, sserr
			}
			if ok {
				stopped = append(stopped, entry)
			}
		}
		if len(stopped) > 0 {
			out.Container = ocStrPtr(stopped[0].name)
			out.Runtime = ocStrPtr(stopped[0].rt.kind)
			out.Stopped = true
			out.NotRunning = false
		}
		if mdSt != nil {
			cleaned, _, cerr := ocCleanupOrphanMetadataDir(metadataDir)
			if cerr != nil {
				return nil, cerr
			}
			out.Cleaned = cleaned
		}
		if len(stopped) > 0 {
			if st, _ := ocLstatSafe(out.Log); st != nil {
				ocLogLine(out.Log, "stopped orphan container="+*out.Container+" buffer="+bufferID)
			}
		}
		return out, nil
	}
	if meta.bufferID != bufferID {
		return nil, ocNewErr("refusing to stop buffer "+bufferID+": metadata buffer_id \""+meta.bufferID+"\" does not match", 2)
	}
	if meta.workspaceID != "" {
		out.WorkspaceID = ocStrPtr(meta.workspaceID)
	}
	if explicitWorkspace && meta.workspaceID != requestedWorkspaceID {
		return nil, ocNewErr("refusing to stop container "+meta.container+
			": metadata workspace_id \""+meta.workspaceID+"\" does not match requested --workspace-id \""+
			requestedWorkspaceID+"\"", 2)
	}
	expected, _ := ocExpectedBufferContainerName(runtime, meta.context, meta.bufferID)
	if !ocIsExpectedBufferContainerName(meta.container, runtime, meta.context, meta.bufferID) {
		return nil, ocNewErr("refusing to stop container \""+meta.container+
			"\": metadata container does not match runtime/context/buffer container \""+expected+"\"", 2)
	}
	rt, rerr := ocFindRecordedRuntime(meta.runtime)
	if rerr != nil {
		return nil, rerr
	}
	info, ierr := ocInspectContainer(rt, meta.container)
	if ierr != nil {
		return nil, ierr
	}
	if !info.exists {
		cleaned, cerr := ocCleanStaleMetadataFiles(metadataDir)
		if cerr != nil {
			return nil, cerr
		}
		out.Cleaned = cleaned
		return out, nil
	}
	if !info.labelsKnown {
		return nil, ocNewErr("refusing to stop container "+meta.container+": cannot verify labels/identity", 2)
	}
	if !ocLabelsOwnedBuffer(info.labels, ocRuntimeHash(runtime), meta.context, meta.work, meta.bufferID, meta.workspaceID) {
		return nil, ocNewErr("refusing to stop container "+meta.container+
			": labels do not identify it as owned by this runtime/context/buffer (foreign container)", 2)
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	ocRegisterHostAuthSecrets()
	ocRegisterAuthSecretsForPath(meta.authPath)
	_, _ = ocReadPassword(metadataDir)
	if st, _ := ocLstatSafe(logPath); st != nil {
		if _, rerr := ocRequirePrivateFile(logPath, "opencode log"); rerr != nil {
			return nil, rerr
		}
		ocFetchContainerLogs(rt, meta.container, logPath)
	}
	if info.running {
		stop := ocRunRuntime(rt.path, []string{"stop", "-t", "2", meta.container}, 15000, nil)
		if stop.status != 0 {
			after, aerr := ocInspectContainer(rt, meta.container)
			if aerr == nil && after.exists && after.running {
				tail := ocRuntimeTail(&stop, 500)
				if tail == "" {
					tail = "no output"
				}
				return nil, ocNewErr("failed to stop container "+meta.container+": "+tail, 1)
			}
		}
	}
	rm := ocRunRuntime(rt.path, []string{"rm", "-f", meta.container}, 15000, nil)
	if rm.status != 0 {
		after, aerr := ocInspectContainer(rt, meta.container)
		if aerr == nil && after.exists {
			tail := ocRuntimeTail(&rm, 500)
			if tail == "" {
				tail = "no output"
			}
			return nil, ocNewErr("failed to remove container "+meta.container+": "+tail, 1)
		}
	}
	out.Container = ocStrPtr(meta.container)
	out.Runtime = ocStrPtr(meta.runtime)
	out.Stopped = true
	out.NotRunning = false
	cleaned, cerr := ocCleanStaleMetadataFiles(metadataDir)
	if cerr != nil {
		return nil, cerr
	}
	out.Cleaned = cleaned
	if st, _ := ocLstatSafe(logPath); st != nil {
		ocLogLine(logPath, "stopped container="+meta.container+" buffer="+bufferID)
	}
	return out, nil
}

func ocStopOneBuffer(runtime, bufferID, requestedWorkspaceID string, explicitWorkspace bool) (*ocStopOut, error) {
	out := ocBufferStopBase(runtime, bufferID)
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return nil, err
	}
	if rtSt == nil {
		return out, nil
	}
	lock, err := ocAcquireBufferLock(runtime, bufferID)
	if err != nil {
		return nil, err
	}
	defer ocReleaseBufferLock(lock)
	return ocStopOneBufferLocked(runtime, bufferID, requestedWorkspaceID, explicitWorkspace)
}

func ocStopBufferCmd(runtime string, opts *ocLookupOpts) int {
	containerOpts := &ocContainerOpts{bufferID: opts.bufferID, workspaceID: opts.workspaceID}
	ident, err := ocResolveBufferIdentityLookup(runtime, containerOpts)
	if err != nil {
		return ocHandleTopError(err)
	}
	if ident == nil {
		return ocHandleTopError(ocNewErr("--buffer-id or --workspace-id is required for per-buffer stop", 2))
	}
	out, serr := ocStopOneBuffer(runtime, ident.bufferID, ident.workspaceID, ident.explicitWorkspace)
	if serr != nil {
		return ocHandleTopError(serr)
	}
	ocEmitStopOut(out, opts.json)
	return 0
}

func ocStopCmd(opts *ocLookupOpts) int {
	runtime := ocResolveRuntimeArg(opts.runtime)
	if opts.all {
		return ocStopAllCmd(&ocLookupOpts{runtime: &runtime, json: opts.json})
	}
	if opts.bufferID != nil || opts.workspaceID != nil {
		return ocStopBufferCmd(runtime, opts)
	}
	out, err := ocStopLegacyCmd(runtime)
	if err != nil {
		return ocHandleTopError(err)
	}
	ocEmitStopOut(out, opts.json)
	return 0
}

func ocStopAllCmd(opts *ocLookupOpts) int {
	runtime := ocResolveRuntimeArg(opts.runtime)
	if opts.bufferID != nil || opts.workspaceID != nil {
		return ocHandleTopError(ocNewErr("--buffer-id/--workspace-id cannot be combined with --all/stop-all", 2))
	}
	type stopAllOut struct {
		Schema      string   `json:"schema"`
		RuntimeDir  string   `json:"runtime_dir"`
		MetadataDir string   `json:"metadata_dir"`
		Results     []any    `json:"results"`
		Stopped     []string `json:"stopped"`
		NotRunning  []string `json:"not_running"`
		Cleaned     []string `json:"cleaned"`
		Skipped     []any    `json:"skipped"`
		Errors      []string `json:"errors"`
	}
	out := stopAllOut{
		Schema: ocSchemaStopAll, RuntimeDir: runtime,
		MetadataDir: filepath.Join(runtime, "opencode"),
		Results:     []any{}, Stopped: []string{}, NotRunning: []string{},
		Cleaned: []string{}, Skipped: []any{}, Errors: []string{},
	}
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return ocHandleTopError(err)
	}
	if rtSt == nil {
		if opts.json {
			ocPrintJSON(out)
		} else {
			fmt.Fprint(ocStdout, "not running runtime-dir="+runtime+"\n")
		}
		return 0
	}
	ocRegisterHostAuthSecrets()
	opencodeDir := filepath.Join(runtime, "opencode")
	if st, _ := ocLstatSafe(opencodeDir); st != nil {
		if _, err := ocEnsurePrivateDir(opencodeDir, "opencode metadata dir"); err != nil {
			return ocHandleTopError(err)
		}
		serverPath := filepath.Join(opencodeDir, "server.json")
		if sst, _ := ocLstatSafe(serverPath); sst != nil {
			res, serr := ocStopLegacyCmd(runtime)
			if serr == nil {
				out.Results = append(out.Results, ocStopResultWithNulls(res))
				if res.Stopped {
					out.Stopped = append(out.Stopped, *res.Container)
				} else {
					out.NotRunning = append(out.NotRunning, "legacy")
				}
				for _, name := range res.Cleaned {
					out.Cleaned = append(out.Cleaned, "legacy:"+name)
				}
			} else if ocIsCorruptMetadataError(serr) {
				owned, skipped, scanErr := ocScanOwnedRuntimeContainers(runtime, ocScanOpts{mode: "legacy"})
				if scanErr != nil {
					out.Errors = append(out.Errors, ocRedact(scanErr.Error()))
				} else if len(skipped) > 0 && len(owned) == 0 {
					for _, s := range skipped {
						out.Skipped = append(out.Skipped, ocSkippedMap(s, "legacy"))
					}
					names := []string{}
					for _, s := range skipped {
						names = append(names, s.Container+" ("+s.Reason+")")
					}
					out.Errors = append(out.Errors, ocRedact("refusing to touch unowned/mismatched legacy container: "+strings.Join(names, ", ")))
				} else {
					res := ocStopBase(runtime)
					for _, entry := range owned {
						ok, sterr := ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
							return ocVerifyScannedLegacyLabels(runtime, entry.name, labels) != nil
						})
						if sterr != nil {
							out.Errors = append(out.Errors, ocRedact(sterr.Error()))
							continue
						}
						if ok {
							res.Container = ocStrPtr(entry.name)
							res.Runtime = ocStrPtr(entry.rt.kind)
							res.Stopped = true
							res.NotRunning = false
							out.Stopped = append(out.Stopped, entry.name)
						}
					}
					cleaned, _, cerr := ocCleanupOrphanMetadataDir(opencodeDir)
					if cerr != nil {
						out.Errors = append(out.Errors, ocRedact(cerr.Error()))
					}
					res.Cleaned = cleaned
					for _, name := range cleaned {
						out.Cleaned = append(out.Cleaned, "legacy:"+name)
					}
					out.Results = append(out.Results, ocStopResultWithNulls(res))
					if !res.Stopped {
						out.NotRunning = append(out.NotRunning, "legacy")
					}
					for _, s := range skipped {
						out.Skipped = append(out.Skipped, ocSkippedMap(s, "legacy"))
					}
				}
			} else {
				out.Errors = append(out.Errors, ocRedact(serr.Error()))
			}
		} else {
			owned, skipped, scanErr := ocScanOwnedRuntimeContainers(runtime, ocScanOpts{mode: "legacy"})
			if scanErr != nil {
				out.Errors = append(out.Errors, ocRedact(scanErr.Error()))
			} else {
				for _, s := range skipped {
					out.Skipped = append(out.Skipped, ocSkippedMap(s, "legacy"))
				}
				for _, entry := range owned {
					ok, sterr := ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
						return ocVerifyScannedLegacyLabels(runtime, entry.name, labels) != nil
					})
					if sterr != nil {
						out.Errors = append(out.Errors, ocRedact(sterr.Error()))
						continue
					}
					if ok {
						out.Stopped = append(out.Stopped, entry.name)
						res := ocStopBase(runtime)
						res.Container = ocStrPtr(entry.name)
						res.Runtime = ocStrPtr(entry.rt.kind)
						res.Stopped = true
						res.NotRunning = false
						out.Results = append(out.Results, ocStopResultWithNulls(res))
					}
				}
				cleaned, _, cerr := ocCleanupOrphanMetadataDir(opencodeDir)
				if cerr != nil {
					out.Errors = append(out.Errors, ocRedact(cerr.Error()))
				}
				for _, name := range cleaned {
					out.Cleaned = append(out.Cleaned, "legacy:"+name)
				}
			}
		}
		buffersDir := filepath.Join(opencodeDir, "buffers")
		if bst, _ := ocLstatSafe(buffersDir); bst != nil {
			if _, err := ocEnsurePrivateDir(buffersDir, "buffer metadata root"); err != nil {
				return ocHandleTopError(err)
			}
			ids, lerr := ocListBufferIds(runtime)
			if lerr != nil {
				out.Errors = append(out.Errors, ocRedact(lerr.Error()))
			}
			for _, id := range ids {
				res, berr := ocStopOneBuffer(runtime, id, "", false)
				if berr != nil {
					if ocIsCorruptMetadataError(berr) {
						lock, lkerr := ocAcquireBufferLock(runtime, id)
						if lkerr != nil {
							out.Errors = append(out.Errors, ocRedact(lkerr.Error()))
							continue
						}
						metadataDir := filepath.Join(buffersDir, id)
						owned, skipped, scanErr := ocScanOwnedRuntimeContainers(runtime, ocScanOpts{mode: "buffer", bufferID: id})
						var orphanRes *ocStopOut
						orphanErr := ""
						if scanErr != nil {
							orphanErr = scanErr.Error()
						} else if len(skipped) > 0 && len(owned) == 0 {
							names := []string{}
							for _, s := range skipped {
								names = append(names, s.Container+" ("+s.Reason+")")
							}
							orphanErr = "refusing to touch unowned/mismatched container for " + id + ": " + strings.Join(names, ", ")
						} else {
							orphanRes = ocBufferStopBase(runtime, id)
							stopped := []ocScanEntry{}
							for _, entry := range owned {
								ok, sserr := ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
									return ocVerifyScannedBufferLabels(runtime, entry.name, entry.bufferID, labels) != nil
								})
								if sserr != nil {
									orphanErr = sserr.Error()
									break
								}
								if ok {
									stopped = append(stopped, entry)
								}
							}
							if orphanRes != nil {
								if len(stopped) > 0 {
									orphanRes.Container = ocStrPtr(stopped[0].name)
									orphanRes.Runtime = ocStrPtr(stopped[0].rt.kind)
									orphanRes.Stopped = true
									orphanRes.NotRunning = false
									if st, _ := ocLstatSafe(orphanRes.Log); st != nil {
										ocLogLine(orphanRes.Log, "stopped orphan container="+*orphanRes.Container+" buffer="+id)
									}
								}
								cleaned, _, cerr := ocCleanupOrphanMetadataDir(metadataDir)
								if cerr != nil {
									orphanErr = cerr.Error()
								} else {
									orphanRes.Cleaned = cleaned
								}
							}
						}
						ocReleaseBufferLock(lock)
						for _, s := range skipped {
							out.Skipped = append(out.Skipped, ocSkippedMap(s, id))
						}
						if orphanErr != "" {
							out.Errors = append(out.Errors, ocRedact(orphanErr))
						} else if orphanRes != nil {
							out.Results = append(out.Results, ocStopResultWithNullsID(orphanRes, id))
							if orphanRes.Stopped {
								out.Stopped = append(out.Stopped, *orphanRes.Container)
							} else {
								out.NotRunning = append(out.NotRunning, id)
							}
							for _, name := range orphanRes.Cleaned {
								out.Cleaned = append(out.Cleaned, id+":"+name)
							}
						}
					} else {
						out.Errors = append(out.Errors, ocRedact(berr.Error()))
					}
					continue
				}
				out.Results = append(out.Results, res)
				if res.Stopped {
					out.Stopped = append(out.Stopped, *res.Container)
				} else {
					out.NotRunning = append(out.NotRunning, id)
				}
				for _, name := range res.Cleaned {
					out.Cleaned = append(out.Cleaned, id+":"+name)
				}
			}
		}
	}
	owned, skipped, scanErr := ocScanOwnedRuntimeContainers(runtime, ocScanOpts{mode: "any"})
	if scanErr != nil {
		out.Errors = append(out.Errors, ocRedact(scanErr.Error()))
	} else {
		for _, s := range skipped {
			out.Skipped = append(out.Skipped, ocSkippedMapNoPrefix(s))
		}
		for _, entry := range owned {
			var ok bool
			var sterr error
			stopEntry := func() (bool, error) {
				return ocStopScannedContainer(entry.rt, entry.name, func(labels map[string]string) bool {
					if entry.kind == "buffer" {
						return ocVerifyScannedBufferLabels(runtime, entry.name, entry.bufferID, labels) != nil
					}
					return ocVerifyScannedLegacyLabels(runtime, entry.name, labels) != nil
				})
			}
			if entry.kind == "buffer" && entry.bufferID != "" && ocBufferIDRe.MatchString(entry.bufferID) {
				lock, lkerr := ocAcquireBufferLock(runtime, entry.bufferID)
				if lkerr != nil {
					sterr = lkerr
				} else {
					ok, sterr = stopEntry()
					ocReleaseBufferLock(lock)
				}
			} else {
				ok, sterr = stopEntry()
			}
			if sterr != nil {
				out.Errors = append(out.Errors, ocRedact(sterr.Error()))
				continue
			}
			if ok {
				out.Stopped = append(out.Stopped, entry.name)
				if entry.kind == "buffer" && entry.bufferID != "" {
					res := ocBufferStopBase(runtime, entry.bufferID)
					res.Container = ocStrPtr(entry.name)
					res.Runtime = ocStrPtr(entry.rt.kind)
					res.Stopped = true
					res.NotRunning = false
					out.Results = append(out.Results, ocStopResultWithNullsID(res, entry.bufferID))
				}
			}
		}
	}
	if opts.json {
		ocPrintJSON(out)
	} else {
		if len(out.Stopped) == 0 && len(out.NotRunning) == 0 && len(out.Errors) == 0 && len(out.Skipped) == 0 {
			fmt.Fprint(ocStdout, "not running runtime-dir="+runtime+"\n")
		}
		for _, name := range out.Stopped {
			fmt.Fprint(ocStdout, ocRedact("stopped container="+name+" runtime-dir="+runtime)+"\n")
		}
		for _, id := range out.NotRunning {
			fmt.Fprint(ocStdout, ocRedact("not running buffer="+id+" runtime-dir="+runtime)+"\n")
		}
		for _, raw := range out.Skipped {
			if m, ok := raw.(map[string]any); ok {
				fmt.Fprint(ocStdout, ocRedact("skipped container="+fmt.Sprint(m["container"])+
					" reason="+fmt.Sprint(m["reason"]))+"\n")
			}
		}
	}
	if len(out.Errors) > 0 {
		fmt.Fprint(ocStderr, "trich-opencode: stop-all failed: "+ocRedact(strings.Join(out.Errors, "; "))+"\n")
		return 2
	}
	return 0
}

func ocStopResultWithNulls(res *ocStopOut) map[string]any {
	return ocStopResultMap(res, nil, nil)
}

func ocStopResultWithNullsID(res *ocStopOut, id string) map[string]any {
	return ocStopResultMap(res, nil, &id)
}

func ocStopResultMap(res *ocStopOut, bufferID, workspaceID *string) map[string]any {
	m := map[string]any{
		"schema": res.Schema, "stopped": res.Stopped, "not_running": res.NotRunning,
		"runtime_dir": res.RuntimeDir, "metadata_dir": res.MetadataDir,
		"log": res.Log, "container": res.Container, "runtime": res.Runtime,
		"cleaned": res.Cleaned, "buffer_id": bufferID, "workspace_id": workspaceID,
	}
	if res.PasswordFile != nil {
		m["password_file"] = *res.PasswordFile
	}
	return m
}

func ocSkippedMap(s ocScanSkipped, bufferID string) map[string]any {
	m := map[string]any{
		"container": s.Container, "runtime": s.Runtime, "reason": s.Reason,
		"buffer_id": bufferID,
	}
	return m
}

func ocSkippedMapNoPrefix(s ocScanSkipped) map[string]any {
	m := map[string]any{
		"container": s.Container, "runtime": s.Runtime, "reason": s.Reason,
	}
	if s.hasBufferID && s.BufferID != nil {
		m["buffer_id"] = *s.BufferID
	}
	return m
}

// ---- logs ----

func ocTailFile(path string, lineCount int) (*string, error) {
	st, err := ocRequirePrivateFile(path, "opencode log")
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	fd, oerr := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if oerr != nil {
		return nil, ocNewErr("cannot open opencode log "+path+": "+oerr.Error(), 1)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, ferr := f.Stat()
	if ferr != nil {
		return nil, ocNewErr("cannot open opencode log "+path+": "+ferr.Error(), 1)
	}
	if !fst.Mode().IsRegular() {
		return nil, ocNewErr("refusing opencode log changed during read: "+path, 2)
	}
	if uid, ok := ocUID(fst); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr("refusing opencode log changed during read: "+path, 2)
	}
	if lineCount == 0 {
		s := ""
		return &s, nil
	}
	const maxRead = int64(512 * 1024)
	start := int64(0)
	if fst.Size() > maxRead {
		start = fst.Size() - maxRead
	}
	buf := make([]byte, fst.Size()-start)
	if len(buf) > 0 {
		if _, rerr := f.ReadAt(buf, start); rerr != nil && rerr.Error() != "EOF" {
			return nil, ocNewErr("cannot read opencode log "+path+": "+rerr.Error(), 1)
		}
	}
	text := string(buf)
	if start > 0 {
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			text = text[nl+1:]
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if lineCount < len(lines) {
		lines = lines[len(lines)-lineCount:]
	}
	res := strings.Join(lines, "\n")
	if len(lines) > 0 {
		res += "\n"
	}
	return &res, nil
}

func ocLogsCmd(opts *ocLookupOpts) int {
	runtime := ocResolveRuntimeArg(opts.runtime)
	lines := ocDefaultLines
	if opts.lines != nil {
		lines = *opts.lines
	}
	containerOpts := &ocContainerOpts{bufferID: opts.bufferID, workspaceID: opts.workspaceID}
	ident, err := ocResolveBufferIdentityLookup(runtime, containerOpts)
	if err != nil {
		return ocHandleTopError(err)
	}
	ocRegisterHostAuthSecrets()
	if ident != nil {
		metadataDir := filepath.Join(runtime, "opencode", "buffers", ident.bufferID)
		if meta, merr := ocLoadBufferMeta(metadataDir, runtime, ident.bufferID, true); merr == nil && meta != nil {
			ocRegisterAuthSecretsForPath(meta.authPath)
		}
	}
	logPath := filepath.Join(runtime, "opencode", "opencode.log")
	if ident != nil {
		logPath = filepath.Join(runtime, "opencode", "buffers", ident.bufferID, "opencode.log")
	}
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return ocHandleTopError(err)
	}
	if rtSt == nil {
		return ocHandleTopError(ocNewErr("opencode log missing (runtime missing: "+runtime+"): "+logPath, 1))
	}
	text, terr := ocTailFile(logPath, lines)
	if terr != nil {
		return ocHandleTopError(terr)
	}
	if text == nil {
		return ocHandleTopError(ocNewErr("opencode log missing: "+logPath, 1))
	}
	fmt.Fprint(ocStdout, ocRedact(*text))
	return 0
}
