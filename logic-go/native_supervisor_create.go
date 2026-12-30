package logic

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Native fresh per-buffer opencode container creation for the default repo
// supervisor. This is the in-process fast path for `trich-opencode buffer
// ensure` when no running/healthy owned container exists. It mirrors the Node
// supervisor's per-buffer spec/config/mounts/run-arg/metadata/health/credential
// behavior and is deliberately conservative: any unsupported, uncertain, or
// error condition returns handled=false before side effects so invoke falls
// back to the Node supervisor with its exact behavior and error semantics.

const (
	nativeCreateContainerHome     = "/home/matt"
	nativeCreateContainerDataDir  = nativeCreateContainerHome + "/.local/share/opencode"
	nativeCreateContainerAuthPath = nativeCreateContainerDataDir + "/auth.json"
	nativeCreateDefaultImage      = "trich-code"
	nativeCreateLegacyDefaultImg  = "opencode-bred"
	nativeCreatePort              = 4096
)

var nativeCreateVersionRe = regexp.MustCompile(`^[A-Za-z0-9._+-]{0,64}$`)
var nativeCreatePasswordRe = regexp.MustCompile(`(OPENCODE_PASSWORD=)[^\s'"]+`)
var nativeCreateContainerIDRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
var nativeCreateDigitsRe = regexp.MustCompile(`^[0-9]+$`)

// nativeCreateTiming records opt-in stage timings for fresh native creates.
// It is only logged to opencode.log when TRICH_OPENCODE_NATIVE_TIMING is set;
// the log line contains stage names, milliseconds, and the image preflight
// path only - never passwords, tokens, paths, or other secrets.
type nativeCreateTiming struct {
	start       time.Time
	total       time.Duration
	stages      []nativeCreateTimingStage
	imagePath   string
	imageDirect bool
}

type nativeCreateTimingStage struct {
	name string
	dur  time.Duration
}

func nativeCreateTimingEnabled() bool {
	v := strings.TrimSpace(os.Getenv("TRICH_OPENCODE_NATIVE_TIMING"))
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

func (t *nativeCreateTiming) reset() {
	if t == nil {
		return
	}
	t.start = time.Now()
	t.total = 0
	t.stages = t.stages[:0]
	t.imagePath = ""
	t.imageDirect = false
}

func (t *nativeCreateTiming) mark(name string, start time.Time) {
	if t == nil {
		return
	}
	t.stages = append(t.stages, nativeCreateTimingStage{name: name, dur: time.Since(start)})
}

func (t *nativeCreateTiming) step(name string, stage *time.Time) {
	if t == nil {
		return
	}
	now := time.Now()
	t.stages = append(t.stages, nativeCreateTimingStage{name: name, dur: now.Sub(*stage)})
	*stage = now
}

func (t *nativeCreateTiming) setImagePath(path string, direct bool) {
	if t == nil {
		return
	}
	t.imagePath = path
	t.imageDirect = direct
}

func (t *nativeCreateTiming) finish() {
	if t == nil {
		return
	}
	t.total = time.Since(t.start)
}

func (t *nativeCreateTiming) logLine() string {
	if t == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("native timing total_ms=")
	b.WriteString(strconv.FormatFloat(float64(t.total)/float64(time.Millisecond), 'f', 3, 64))
	for _, st := range t.stages {
		b.WriteByte(' ')
		b.WriteString(st.name)
		b.WriteString("_ms=")
		b.WriteString(strconv.FormatFloat(float64(st.dur)/float64(time.Millisecond), 'f', 3, 64))
	}
	if t.imagePath != "" {
		b.WriteString(" image_path=")
		b.WriteString(t.imagePath)
	}
	return b.String()
}

type nativeCreateOptions struct {
	mountsExtra string
	repoRoot    string
	timeout     time.Duration
}

type nativeCreateSelection struct {
	// ordered follows the candidate-list order used for -v mount layering and
	// config reference insertion; selected is sorted by path like the metadata.
	ordered  []containerMount
	selected []containerMount
}

type nativeCreateMountEntry struct {
	src   string
	dest  string
	ro    int
	label string
	kind  string
}

type nativeCreateRedactor struct {
	secrets []string
}

func (r *nativeCreateRedactor) add(v string) {
	if r == nil || v == "" {
		return
	}
	r.secrets = append(r.secrets, v)
}

func (r *nativeCreateRedactor) redact(text string) string {
	if r == nil {
		return text
	}
	secrets := append([]string(nil), r.secrets...)
	sort.SliceStable(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	out := text
	for _, sec := range secrets {
		if sec == "" {
			continue
		}
		out = strings.ReplaceAll(out, sec, "[redacted]")
	}
	out = nativeCreatePasswordRe.ReplaceAllString(out, "${1}[redacted]")
	return out
}

func (c *supervisorClient) nativeRepoRoot() string {
	if c == nil || c.path == "" {
		return ""
	}
	dir := filepath.Dir(c.path)
	if filepath.Base(dir) == "bin" {
		return filepath.Dir(dir)
	}
	return filepath.Dir(dir)
}

func nativeCreateNormalizeImage(image string) string {
	if image == nativeCreateLegacyDefaultImg {
		return nativeCreateDefaultImage
	}
	return image
}

func nativeCreateHasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// nativeCanonicalPath mirrors trich-opencode.mjs canonicalizeHostPath: path
// syntax validation, no symlink path components, kind validation, and realpath
// normalization. Missing paths return the normalized input path unless
// mustExist is set.
func nativeCreateCanonicalPath(raw, label, home string, mustExist bool, kind string) (string, bool, error) {
	p, err := nativeMountPath(raw, label, home)
	if err != nil {
		return "", false, err
	}
	root := string(os.PathSeparator)
	rawParts := strings.Split(strings.TrimPrefix(p, root), "/")
	parts := make([]string, 0, len(rawParts))
	for _, part := range rawParts {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return "", false, fmt.Errorf("%s: path cannot be the filesystem root", label)
	}
	cur := root
	var final os.FileInfo
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, lerr := os.Lstat(cur)
		if lerr != nil {
			if os.IsNotExist(lerr) || errors.Is(lerr, syscall.ENOTDIR) {
				if errors.Is(lerr, syscall.ENOTDIR) {
					return "", false, fmt.Errorf("%s: path component is not a directory: %s", label, cur)
				}
				if mustExist {
					return "", false, fmt.Errorf("%s: path does not exist: %s", label, p)
				}
				return p, false, nil
			}
			return "", false, fmt.Errorf("%s: cannot inspect %s", label, cur)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", false, fmt.Errorf("%s: refusing symlink path component: %s", label, cur)
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return "", false, fmt.Errorf("%s: path component is not a directory: %s", label, cur)
		}
		final = fi
	}
	if final == nil {
		return "", false, fmt.Errorf("%s: path cannot be the filesystem root", label)
	}
	if kind == "dir" && !final.IsDir() {
		return "", false, fmt.Errorf("%s: not a directory: %s", label, p)
	}
	if kind == "file" && !final.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s: not a regular file: %s", label, p)
	}
	real, rerr := filepath.EvalSymlinks(p)
	if rerr != nil {
		return "", false, fmt.Errorf("%s: cannot resolve path %s", label, p)
	}
	return nativeNormalPath(real), true, nil
}

func nativeCreateOptionalPath(raw, label, home, kind string) (string, bool, bool) {
	p, exists, err := nativeCreateCanonicalPath(raw, label, home, false, "")
	if err != nil {
		return "", false, false
	}
	if !exists {
		return p, false, true
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", false, false
	}
	if kind == "file" && !fi.Mode().IsRegular() {
		return "", false, true
	}
	if kind == "dir" && !fi.IsDir() {
		return "", false, true
	}
	return p, true, true
}

func nativeCreateFileUIDMode(fi os.FileInfo) (int, uint32, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), st.Mode & 0o7777, true
}

func nativeCreatePrivateDirOK(fi os.FileInfo) bool {
	if fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return false
	}
	uid, mode, ok := nativeCreateFileUIDMode(fi)
	return ok && uid == os.Getuid() && mode == 0o700
}

func nativeCreateValidatePrivateDir(dir string) bool {
	fi, err := os.Lstat(dir)
	if err != nil {
		return false
	}
	return nativeCreatePrivateDirOK(fi)
}

func nativeCreateEnsurePrivateDir(dir, label string) bool {
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return false
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return false
		}
		fi, err = os.Lstat(dir)
	}
	if err != nil {
		return false
	}
	return nativeCreatePrivateDirOK(fi)
}

func nativeCreatePrivateFileOK(fi os.FileInfo, rejectGroupOther bool) bool {
	if fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false
	}
	uid, mode, ok := nativeCreateFileUIDMode(fi)
	if !ok || uid != os.Getuid() {
		return false
	}
	if rejectGroupOther && mode&0o077 != 0 {
		return false
	}
	return true
}

func nativeCreateWorktreeDirOK(fi os.FileInfo) bool {
	if fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return false
	}
	uid, mode, ok := nativeCreateFileUIDMode(fi)
	if !ok || uid != os.Getuid() {
		return false
	}
	switch mode {
	case 0o700, 0o750, 0o755, 0o775:
		return true
	default:
		return false
	}
}

func nativeCreateEnsureWorktreeRoot(dir string) bool {
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return false
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return false
		}
		fi, err = os.Lstat(dir)
	}
	if err != nil {
		return false
	}
	return nativeCreateWorktreeDirOK(fi)
}

func nativeCreatePreflightRuntime(runtime, metadataDir string) bool {
	if fi, err := os.Lstat(runtime); err == nil {
		if !nativeCreatePrivateDirOK(fi) {
			return false
		}
	} else if !os.IsNotExist(err) {
		return false
	}
	dirs := []string{
		filepath.Join(runtime, "opencode"),
		filepath.Join(runtime, "opencode", "buffers"),
		metadataDir,
	}
	for _, dir := range dirs {
		fi, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false
		}
		if !nativeCreatePrivateDirOK(fi) {
			return false
		}
	}
	mdFi, err := os.Lstat(metadataDir)
	if err == nil && mdFi.IsDir() {
		serverPath := filepath.Join(metadataDir, "server.json")
		if _, serr := os.Lstat(serverPath); serr == nil {
			// Existing metadata belongs to reuse/stale/foreign handling in
			// the Node supervisor; keep that logic and its errors on Node.
			return false
		} else if !os.IsNotExist(serr) {
			return false
		}
		for _, name := range []string{"password", "password.env", "auth-placeholder.json"} {
			p := filepath.Join(metadataDir, name)
			if fi, err := os.Lstat(p); err == nil {
				if !nativeCreatePrivateFileOK(fi, false) {
					return false
				}
			} else if !os.IsNotExist(err) {
				return false
			}
		}
		logPath := filepath.Join(metadataDir, "opencode.log")
		if fi, err := os.Lstat(logPath); err == nil {
			if !nativeCreatePrivateFileOK(fi, true) {
				return false
			}
		} else if !os.IsNotExist(err) {
			return false
		}
	} else if err != nil && !os.IsNotExist(err) {
		return false
	}
	return true
}

func nativeCreateEnsureRuntimeDir(runtime string) bool {
	return nativeCreateEnsurePrivateDir(runtime, "runtime directory")
}

func nativeCreateEnsureLogFile(logPath string) bool {
	fi, err := os.Lstat(logPath)
	if os.IsNotExist(err) {
		fd, oerr := syscall.Open(logPath,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if oerr != nil {
			return false
		}
		f := os.NewFile(uintptr(fd), logPath)
		_ = f.Chmod(0o600)
		return f.Close() == nil
	}
	if err != nil {
		return false
	}
	return nativeCreatePrivateFileOK(fi, true)
}

func nativeCreateAppendLog(logPath, text string) {
	if logPath == "" || text == "" {
		return
	}
	fi, err := os.Lstat(logPath)
	if err == nil {
		if !nativeCreatePrivateFileOK(fi, true) {
			return
		}
	} else if !os.IsNotExist(err) {
		return
	}
	fd, err := syscall.Open(logPath,
		syscall.O_WRONLY|syscall.O_CREAT|syscall.O_APPEND|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return
	}
	f := os.NewFile(uintptr(fd), logPath)
	_, werr := f.WriteString(text)
	if werr == nil {
		_ = f.Chmod(0o600)
	}
	_ = f.Close()
}

func nativeCreateLogLine(logPath string, red *nativeCreateRedactor, text string) {
	clean := text
	if red != nil {
		clean = red.redact(clean)
	}
	clean = strings.TrimRight(clean, " \t\r\n\f\v")
	nativeCreateAppendLog(logPath, "[trich-opencode] "+clean+"\n")
}

func nativeCreateRemovePrivateFile(path string) bool {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	if !nativeCreatePrivateFileOK(fi, false) {
		return false
	}
	return os.Remove(path) == nil
}

func nativeCreateCleanStaleMetadataFiles(metadataDir string) bool {
	for _, name := range []string{"server.json", "password", "password.env", "auth-placeholder.json"} {
		if !nativeCreateRemovePrivateFile(filepath.Join(metadataDir, name)) {
			return false
		}
	}
	return true
}

func nativeCreateCollectAuthSecrets(red *nativeCreateRedactor, authPath string) {
	if red == nil || authPath == "" {
		return
	}
	data, ok := nativeReadPrivateLoose(authPath)
	if !ok {
		return
	}
	_ = nativeParseHostAuthJSON(data, red)
}

func nativeCreateHostAuthKeys(red *nativeCreateRedactor, authPath string) []nativeAuthKey {
	if authPath == "" {
		return nil
	}
	data, ok := nativeReadPrivateLoose(authPath)
	if !ok {
		return nil
	}
	return nativeParseHostAuthJSON(data, red)
}

func nativeCreateDetectRuntime(kind string) (string, string, bool) {
	if kind == "" {
		kind = "auto"
	}
	if kind != "auto" && kind != "docker" && kind != "podman" {
		return "", "", false
	}
	if kind == "auto" {
		for _, name := range []string{"docker", "podman"} {
			if p := nativeLookPathRuntime(name); p != "" {
				return name, p, true
			}
		}
		return "", "", false
	}
	if p := nativeLookPathRuntime(kind); p != "" {
		return kind, p, true
	}
	return "", "", false
}

type nativeCreateInspectResult = nativeInspectResult

func nativeCreateInspect(rtPath, name string) (nativeCreateInspectResult, error) {
	return nativeInspect(rtPath, name)
}

func nativeCreateSelectionForMounts(reqMounts []containerMount, home, work, extraFile string) (nativeCreateSelection, bool) {
	type spec struct {
		src   string
		ro    int
		value int
	}
	seen := map[string]bool{}
	specs := make([]spec, 0, 16)
	for _, b := range nativeBuiltinMounts(home) {
		p, _, err := nativeCreateCanonicalPath(b.src, "builtin candidate", home, false, "")
		if err != nil {
			return nativeCreateSelection{}, false
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		specs = append(specs, spec{src: p, ro: b.ro, value: b.value})
	}
	if extraFile != "" {
		added, err := nativeMountExtras(extraFile, home)
		if err != nil {
			return nativeCreateSelection{}, false
		}
		for _, sp := range added {
			p, _, err := nativeCreateCanonicalPath(sp.src, "extra mount path", home, false, "dir")
			if err != nil {
				if sp.value == 0 {
					continue
				}
				return nativeCreateSelection{}, false
			}
			if seen[p] {
				continue
			}
			seen[p] = true
			specs = append(specs, spec{src: p, ro: sp.ro, value: sp.value})
		}
	}

	existing := make([]spec, 0, len(specs))
	for _, sp := range specs {
		if sp.src == work {
			continue
		}
		fi, err := os.Stat(sp.src)
		if err != nil || !fi.IsDir() {
			continue
		}
		existing = append(existing, sp)
	}

	wanted := map[string]spec{}
	for _, m := range reqMounts {
		p, exists, err := nativeCreateCanonicalPath(m.Path, "--selected", home, false, "dir")
		if err != nil || !exists {
			return nativeCreateSelection{}, false
		}
		if p == work {
			return nativeCreateSelection{}, false
		}
		var known spec
		found := false
		for _, sp := range existing {
			if sp.src == p {
				known = sp
				found = true
				break
			}
		}
		if !found {
			return nativeCreateSelection{}, false
		}
		if _, dup := wanted[p]; dup {
			return nativeCreateSelection{}, false
		}
		reqRo := 0
		if m.Ro != 0 {
			reqRo = 1
		}
		knownRo := 0
		if known.ro != 0 {
			knownRo = 1
		}
		if reqRo != knownRo {
			return nativeCreateSelection{}, false
		}
		wanted[p] = known
	}

	ordered := make([]containerMount, 0, len(wanted))
	for _, sp := range existing {
		if _, ok := wanted[sp.src]; !ok {
			continue
		}
		ro := 0
		if sp.ro != 0 {
			ro = 1
		}
		ordered = append(ordered, containerMount{Path: sp.src, Ro: ro})
	}
	selected := append([]containerMount(nil), ordered...)
	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	return nativeCreateSelection{ordered: ordered, selected: selected}, true
}

func nativeMountsCanonicalJSON(mounts []containerMount) string {
	sorted := make([]containerMount, 0, len(mounts))
	for _, m := range mounts {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		sorted = append(sorted, containerMount{Path: filepath.Clean(m.Path), Ro: ro})
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	data, _ := nativeCreateJSONMarshal(sorted)
	return string(data)
}

func nativeCreateValidateDest(dest, label string) (string, error) {
	if dest == "" {
		return "", fmt.Errorf("%s: mount destination must be a non-empty string", label)
	}
	if nativeCreateHasControl(dest) || strings.Contains(dest, ":") {
		return "", fmt.Errorf("%s: mount destination contains unsafe characters", label)
	}
	if !strings.HasPrefix(dest, "/") {
		return "", fmt.Errorf("%s: mount destination must be absolute", label)
	}
	for _, seg := range strings.Split(dest, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%s: mount destination must not contain \"..\"", label)
		}
	}
	p := nativeNormalPath(filepath.Clean(dest))
	if p == "/" || p == "" {
		return "", fmt.Errorf("%s: mount destination cannot be the filesystem root", label)
	}
	return p, nil
}

func nativeCreateValidateMountEntries(entries []nativeCreateMountEntry) bool {
	seenSrc := map[string]bool{}
	seenDest := map[string]bool{}
	for _, e := range entries {
		label := e.label
		if label == "" {
			label = "mount"
		}
		dest := e.dest
		if dest == "" {
			dest = e.src
		}
		dest, err := nativeCreateValidateDest(dest, label)
		if err != nil {
			return false
		}
		src, err := nativeMountPath(e.src, label, "/")
		if err != nil {
			return false
		}
		if _, _, err := nativeCreateCanonicalPath(src, label, "/", false, e.kind); err != nil {
			return false
		}
		if seenSrc[src] || seenDest[dest] {
			return false
		}
		seenSrc[src] = true
		seenDest[dest] = true
	}
	return true
}

type nativeCreateJSONEntry struct {
	key   string
	value any
}

type nativeCreateJSONObject struct {
	entries []nativeCreateJSONEntry
}

func (o *nativeCreateJSONObject) add(key string, value any) {
	o.entries = append(o.entries, nativeCreateJSONEntry{key: key, value: value})
}

func nativeCreateJSONString(s string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func (o *nativeCreateJSONObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o.entries {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := nativeCreateJSONString(e.key)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		if err := nativeCreateWriteJSONValue(&b, e.value); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func nativeCreateWriteJSONValue(b *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case string:
		enc, err := nativeCreateJSONString(x)
		if err != nil {
			return err
		}
		b.Write(enc)
	case int:
		b.WriteString(strconv.Itoa(x))
	case *nativeCreateJSONObject:
		data, err := x.MarshalJSON()
		if err != nil {
			return err
		}
		b.Write(data)
	default:
		data, err := nativeCreateJSONMarshal(v)
		if err != nil {
			return err
		}
		b.Write(data)
	}
	return nil
}

func nativeCreateJSONMarshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func nativeCreatePrettyJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func nativeCreateRefObj(path, description string) *nativeCreateJSONObject {
	o := &nativeCreateJSONObject{}
	o.add("path", path)
	o.add("description", description)
	return o
}

func nativeCreateRefName(home, src string) string {
	rel := src
	if strings.HasPrefix(src, home+"/") {
		rel = src[len(home)+1:]
	}
	return strings.ReplaceAll(rel, "/", "-")
}

func nativeBuildBufferConfig(home, work, worktreeDir string, selected []containerMount) []byte {
	refs := &nativeCreateJSONObject{}
	refs.add("workspace", nativeCreateRefObj(work,
		"Writable workspace directory mounted into the agent container for this session."))
	refs.add("worktrees", nativeCreateRefObj(worktreeDir,
		"Writable worktree root mounted into the agent container for this session."))
	seen := map[string]bool{"workspace": true, "worktrees": true}
	for _, m := range selected {
		key := nativeCreateRefName(home, m.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		desc := "Writable directory mounted into the agent container for this session."
		if m.Ro != 0 {
			desc = "Read-only directory mounted into the agent container for this session."
		}
		refs.add(key, nativeCreateRefObj(m.Path, desc))
	}

	permission := &nativeCreateJSONObject{}
	permission.add("external_directory", "allow")
	permission.add("websearch", "allow")
	authDeny := func() *nativeCreateJSONObject {
		o := &nativeCreateJSONObject{}
		o.add(nativeCreateContainerAuthPath, "deny")
		return o
	}
	permission.add("read", authDeny())
	permission.add("edit", authDeny())
	bash := &nativeCreateJSONObject{}
	bash.add("docker *", "deny")
	bash.add("podman *", "deny")
	bash.add("docker-compose *", "deny")
	bash.add("nerdctl *", "deny")
	permission.add("bash", bash)

	providers := &nativeCreateJSONObject{}
	goatSettings := &nativeCreateJSONObject{}
	goatSettings.add("headerTimeout", 60000)
	goatSettings.add("chunkTimeout", 60000)
	goat := &nativeCreateJSONObject{}
	goat.add("settings", goatSettings)
	providers.add("goat", goat)
	for _, name := range []string{"ollama", "openrouter", "deepinfra", "synthetic"} {
		settings := &nativeCreateJSONObject{}
		settings.add("headerTimeout", 60000)
		provider := &nativeCreateJSONObject{}
		provider.add("settings", settings)
		providers.add(name, provider)
	}

	root := &nativeCreateJSONObject{}
	websearch := &nativeCreateJSONObject{}
	websearch.add("provider", "exa")
	root.add("websearch", websearch)
	root.add("references", refs)
	root.add("permission", permission)
	root.add("providers", providers)
	data, _ := root.MarshalJSON()
	return data
}

func nativeCreateResolveTz() string {
	if v := strings.TrimSpace(os.Getenv("TZ")); v != "" {
		return v
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		const mark = "/zoneinfo/"
		if idx := strings.Index(target, mark); idx >= 0 {
			return target[idx+len(mark):]
		}
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

func nativeCreateEnvOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func nativeCreateBuildRunArgs(in struct {
	name         string
	image        string
	rhash        string
	context      string
	work         string
	worktreeDir  string
	dataDir      string
	authPath     string
	explicitPort int
	bufferID     string
	workspaceID  string
	mounts       []nativeCreateMountEntry
	config       []byte
	tz           string
	opencodeBin  string
}) []string {
	memory := nativeCreateEnvOr("TRICH_CODE_MEMORY", "8g")
	swap := os.Getenv("TRICH_CODE_SWAP")
	if swap == "" {
		swap = memory
	}
	pids := nativeCreateEnvOr("TRICH_CODE_PIDS", "4096")
	portBinding := "127.0.0.1::" + strconv.Itoa(nativeCreatePort)
	if in.explicitPort > 0 {
		portBinding = "127.0.0.1:" + strconv.Itoa(in.explicitPort) + ":" + strconv.Itoa(nativeCreatePort)
	}
	args := []string{
		"run", "-d", "--rm", "--name", in.name,
		"-p", portBinding,
		"--label", "trich.code=1",
		"--label", "trich.pid=" + strconv.Itoa(os.Getpid()),
		"--label", "trich.opencode=1",
		"--label", "trich.component=opencode",
		"--label", "trich.runtime=" + in.rhash,
		"--label", "trich.context=" + in.context,
		"--label", "trich.work=" + in.work,
		"--label", "trich.buffer=" + in.bufferID,
		"--label", "trich.workspace=" + in.workspaceID,
		"--memory", memory,
		"--memory-swap", swap,
		"--pids-limit", pids,
	}
	for _, m := range in.mounts {
		arg := m.src + ":" + m.dest
		if m.ro != 0 {
			arg += ":ro"
		}
		args = append(args, "-v", arg)
	}
	args = append(args,
		"-e", "BRED_WORKTREE_ROOT="+in.worktreeDir,
		"-e", "BRED_WORKSPACE="+in.workspaceID,
		"-e", "TRICH_BUFFER_ID="+in.bufferID,
		"-e", "EXA_API_KEY",
		"-e", "OPENCODE_WEBSEARCH_PROVIDER="+nativeCreateEnvOr("OPENCODE_WEBSEARCH_PROVIDER", "exa"),
		"-e", "OPENCODE_ENABLE_EXA="+nativeCreateEnvOr("OPENCODE_ENABLE_EXA", "true"),
		"-e", "OPENCODE_LOG_LEVEL="+nativeCreateEnvOr("OPENCODE_LOG_LEVEL", "DEBUG"),
		"-e", "OPENCODE_PASSWORD",
		"-e", "OPENCODE_CONFIG_CONTENT="+string(in.config),
	)
	if in.tz != "" {
		args = append(args, "-e", "TZ="+in.tz)
	}
	if in.opencodeBin != "" {
		args = append(args, "--init", "--entrypoint", in.opencodeBin)
	}
	args = append(args, in.image, "serve", "--hostname=0.0.0.0", "--port="+strconv.Itoa(nativeCreatePort))
	return args
}

func nativeCreateRunEnv(runtimePath string, args []string, env []string, timeout time.Duration) (int, string, string, error) {
	cmd := exec.Command(runtimePath, args...)
	cmd.Env = env
	stdout := &limitedBuffer{limit: 8 << 20}
	stderr := &limitedBuffer{limit: 8 << 20}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return -1, "", "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if asExitError(err, &ee) {
				code = ee.ExitCode()
			} else {
				return -1, stdout.String(), stderr.String(), err
			}
		}
		return code, stdout.String(), stderr.String(), nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return -1, stdout.String(), stderr.String(), fmt.Errorf("timed out")
	}
}

// nativeCreateImageStampFresh mirrors bin/oc-ensure's idempotence check in
// Go: the stamp must exist and every image input (recursively for directories)
// must be no newer than the stamp. Any error or missing input returns false so
// the caller falls back to the exact oc-ensure shell path.
func nativeCreateImageStampFresh(repoRoot string) bool {
	stamp := filepath.Join(repoRoot, ".oc-stamp")
	sfi, err := os.Stat(stamp)
	if err != nil || !sfi.Mode().IsRegular() {
		return false
	}
	stampTime := sfi.ModTime()
	inputs := []string{
		filepath.Join(repoRoot, "docker", "opencode"),
		filepath.Join(repoRoot, "bin", "trich-subsession.mjs"),
		filepath.Join(repoRoot, "bin", "trich-subsession-lib.mjs"),
		filepath.Join(repoRoot, ".dockerignore"),
	}
	for _, input := range inputs {
		if _, err := os.Stat(input); err != nil {
			return false
		}
		if err := filepath.WalkDir(input, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.Type()&os.ModeSymlink != 0 {
				return errNativeCreateImageStale
			}
			info, ierr := d.Info()
			if ierr != nil {
				return ierr
			}
			if info.ModTime().After(stampTime) {
				return errNativeCreateImageStale
			}
			return nil
		}); err != nil {
			return false
		}
	}
	return true
}

var errNativeCreateImageStale = fmt.Errorf("image input newer than stamp")

func nativeCreateEnsureScript(repoRoot string) (string, bool) {
	if repoRoot == "" {
		return "", false
	}
	ensureScript := filepath.Join(repoRoot, "bin", "oc-ensure")
	fi, err := os.Lstat(ensureScript)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return "", false
	}
	return ensureScript, true
}

func nativeCreateImageFastPathEligible(opts nativeCreateOptions, kind, image string) bool {
	if image != nativeCreateDefaultImage || kind != "docker" || opts.repoRoot == "" {
		return false
	}
	if _, ok := nativeCreateEnsureScript(opts.repoRoot); !ok {
		return false
	}
	return nativeCreateImageStampFresh(opts.repoRoot)
}

func nativeCreateDirectImageInspect(rtPath, image string, timeout time.Duration) bool {
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	code, _, _, err := nativeRun(rtPath, []string{"image", "inspect", image}, timeout)
	return err == nil && code == 0
}

func nativeCreateRunEnsureScript(script, repoRoot string, timeout time.Duration) ([]string, bool) {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	cmd := exec.Command(script)
	cmd.Dir = repoRoot
	env := append([]string(nil), os.Environ()...)
	replacedRoot := false
	for i := range env {
		if strings.HasPrefix(env[i], "TRICH_ROOT=") {
			env[i] = "TRICH_ROOT=" + repoRoot
			replacedRoot = true
		}
	}
	if !replacedRoot {
		env = append(env, "TRICH_ROOT="+repoRoot)
	}
	cmd.Env = env
	stdout := &limitedBuffer{limit: 16 << 20}
	stderr := &limitedBuffer{limit: 16 << 20}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, false
		}
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return nil, false
	}
	out := []string{}
	if stdout.String() != "" {
		out = append(out, stdout.String())
	}
	if stderr.String() != "" {
		out = append(out, stderr.String())
	}
	return out, true
}

func nativeCreateEnsureImage(opts nativeCreateOptions, kind, rtPath, image string) ([]string, bool) {
	return nativeCreateEnsureImageWithFastPath(opts, kind, rtPath, image, nil, nil)
}

// nativeCreateEnsureImageWithFastPath keeps the image preflight semantics of
// bin/oc-ensure but avoids spawning bash + find + docker on the common fresh
// stamp case by doing the same stamp check and single `image inspect` in Go.
// A failed direct inspect (or any stale/missing stamp input) falls through to
// the unchanged shell script so build output and errors stay identical.
func nativeCreateEnsureImageWithFastPath(opts nativeCreateOptions, kind, rtPath, image string, timing *nativeCreateTiming, directOK *bool) ([]string, bool) {
	if image != nativeCreateDefaultImage {
		return nil, true
	}
	if kind != "docker" || opts.repoRoot == "" {
		return nil, false
	}
	ensureScript, ok := nativeCreateEnsureScript(opts.repoRoot)
	if !ok {
		return nil, false
	}
	timeout := opts.timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	if directOK != nil {
		if *directOK {
			timing.setImagePath("direct", true)
			return []string{}, true
		}
		if timing != nil {
			timing.setImagePath("oc-ensure", false)
		}
		return nativeCreateRunEnsureScript(ensureScript, opts.repoRoot, timeout)
	}
	if nativeCreateImageStampFresh(opts.repoRoot) {
		if nativeCreateDirectImageInspect(rtPath, image, timeout) {
			timing.setImagePath("direct", true)
			return []string{}, true
		}
	}
	timing.setImagePath("oc-ensure", false)
	return nativeCreateRunEnsureScript(ensureScript, opts.repoRoot, timeout)
}

func nativeCreateSanitizeContainerID(output string) string {
	raw := strings.TrimSpace(output)
	if idx := strings.IndexAny(raw, "\r\n"); idx >= 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	if raw == "" {
		return ""
	}
	if nativeCreateContainerIDRe.MatchString(raw) {
		return raw
	}
	return ""
}

func nativeCreateParseLoopbackPort(output string) (int, string, bool) {
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	found := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "127.0.0.1:") {
			return 0, "non-loopback or unparsable port binding: " + line, false
		}
		portRaw := strings.TrimPrefix(line, "127.0.0.1:")
		if portRaw == "" {
			return 0, "non-loopback or unparsable port binding: " + line, false
		}
		allDigits := true
		for _, ch := range portRaw {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			return 0, "non-loopback or unparsable port binding: " + line, false
		}
		port, err := strconv.Atoi(portRaw)
		if err != nil || port < 1 || port > 65535 {
			return 0, "invalid published port: " + portRaw, false
		}
		if found != 0 && found != port {
			return 0, "multiple published ports returned", false
		}
		found = port
	}
	if found == 0 {
		return 0, "empty port output", false
	}
	return found, "", true
}

func nativeCreateDiscoverPort(rtPath, name string) (int, string, bool) {
	last := ""
	for i := 0; i < 50; i++ {
		code, out, stderr, err := nativeRun(rtPath, []string{"port", name, strconv.Itoa(nativeCreatePort)}, 5*time.Second)
		if err != nil {
			return 0, "container port discovery failed: " + err.Error(), false
		}
		if code == 0 && strings.TrimSpace(out) != "" {
			port, why, ok := nativeCreateParseLoopbackPort(out)
			if !ok {
				return 0, "refusing non-loopback container port for " + name + ": " + why, false
			}
			return port, "", true
		}
		last = strings.TrimSpace(stderr + " " + out)
		if i+1 < 50 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if last == "" {
		last = "no output"
	}
	return 0, "could not discover loopback port " + strconv.Itoa(nativeCreatePort) + " for container " + name + ": " + last, false
}

func nativeCreateHealthTimeout(defaultMs int, envName string) time.Duration {
	if raw := os.Getenv(envName); raw != "" && nativeCreateDigitsRe.MatchString(raw) {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 && n <= (1<<53) {
			return time.Duration(n) * time.Millisecond
		}
	}
	return time.Duration(defaultMs) * time.Millisecond
}

func nativeCreateCheckHealth(url, password string, timeout time.Duration, rtPath, name string) (string, string, bool) {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	attempts := 0
	lastErr := ""
	for !time.Now().After(deadline) {
		if attempts > 0 && attempts%10 == 0 && rtPath != "" && name != "" {
			info, ierr := nativeCreateInspect(rtPath, name)
			if ierr != nil {
				return "", "container inspect failed during health check", false
			}
			if !info.exists {
				return "", "container exited during health check", false
			}
			if !info.running {
				state := info.status
				if state == "" {
					state = "unknown"
				}
				return "", "container not running during health check (state: " + state + ")", false
			}
		}
		attempts++
		req, err := http.NewRequest("GET", url+"/api/info", nil)
		if err != nil {
			return "", "invalid health check URL", false
		}
		req.Header.Set("authorization", nativeBasicAuth(password))
		resp, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
			resp.Body.Close()
			if resp.StatusCode == 200 {
				var info map[string]any
				_ = json.Unmarshal(body, &info)
				rawVersion, _ := info["version"].(string)
				if rawVersion == "" {
					rawVersion, _ = info["opencode_version"].(string)
				}
				if !nativeCreateVersionRe.MatchString(rawVersion) {
					rawVersion = ""
				}
				return rawVersion, "", true
			}
			lastErr = "HTTP " + strconv.Itoa(resp.StatusCode)
		} else {
			lastErr = err.Error()
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	why := "timed out after " + strconv.FormatInt(int64(timeout/time.Millisecond), 10) + "ms waiting for " + url + "/api/info"
	if lastErr != "" {
		why += " (last error: " + lastErr + ")"
	}
	return "", why, false
}

func nativeCreateFetchLogsText(rtPath, name string, red *nativeCreateRedactor) (string, bool) {
	code, out, stderr, err := nativeRun(rtPath, []string{"logs", "--tail", "200", name}, 5*time.Second)
	if err != nil || code != 0 {
		return "", false
	}
	text := out + stderr
	if red != nil {
		text = red.redact(text)
	}
	if text == "" {
		return "", false
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, true
}

func nativeCreateFetchLogs(rtPath, name, logPath string, red *nativeCreateRedactor) {
	if text, ok := nativeCreateFetchLogsText(rtPath, name, red); ok {
		nativeCreateAppendLog(logPath, text)
	}
}

func nativeCreateCleanupOwnedContainer(rtPath, name string, rhash, context, work, bufferID, workspaceID string, stop bool) {
	info, err := nativeCreateInspect(rtPath, name)
	if err != nil || !info.exists || !info.labelsKnown {
		return
	}
	if !nativeLabelsOwnedBuffer(info.labels, rhash, context, work, bufferID, workspaceID) {
		return
	}
	if stop {
		nativeRun(rtPath, []string{"stop", "-t", "2", name}, 15*time.Second)
	}
	nativeRun(rtPath, []string{"rm", "-f", name}, 15*time.Second)
}

func nativeCreateCleanupFailedRun(rtPath, name, runStdout, rhash, context, work, bufferID, workspaceID string) {
	if nativeCreateSanitizeContainerID(runStdout) == "" {
		return
	}
	nativeCreateCleanupOwnedContainer(rtPath, name, rhash, context, work, bufferID, workspaceID, false)
}

type nativeBufferMetaDoc struct {
	Schema          string           `json:"schema"`
	URL             string           `json:"url"`
	Port            int              `json:"port"`
	Pid             int              `json:"pid"`
	Container       string           `json:"container"`
	ContainerID     string           `json:"container_id"`
	Runtime         string           `json:"runtime"`
	RuntimeKind     string           `json:"runtime_kind"`
	Context         string           `json:"context"`
	ContextID       string           `json:"context_id"`
	Work            string           `json:"work"`
	Worktree        string           `json:"worktree"`
	WorktreeDir     string           `json:"worktree_dir"`
	DataDir         string           `json:"data_dir"`
	AuthPath        string           `json:"auth_path"`
	Home            string           `json:"home"`
	BufferID        string           `json:"buffer_id"`
	Buffer          string           `json:"buffer"`
	WorkspaceID     string           `json:"workspace_id"`
	Workspace       string           `json:"workspace"`
	Image           string           `json:"image"`
	OpencodeBin     string           `json:"opencode_bin"`
	Entrypoint      string           `json:"entrypoint"`
	ExplicitPort    *int             `json:"explicit_port"`
	Version         string           `json:"version"`
	Mounts          []containerMount `json:"mounts"`
	SelectedMounts  []string         `json:"selected_mounts"`
	MountsCanonical string           `json:"mounts_canonical"`
	MountsHash      string           `json:"mounts_hash"`
}

// nativeCreateInspectAny inspects candidate container names concurrently
// (read-only). Any runtime error or existing container falls back to Node,
// matching the sequential loop's handled=false result.
func nativeCreateInspectAny(rtPath string, names []string) (bool, error) {
	if len(names) == 0 {
		return false, nil
	}
	if len(names) == 1 {
		info, err := nativeCreateInspect(rtPath, names[0])
		if err != nil {
			return false, err
		}
		return info.exists, nil
	}
	type result struct {
		info nativeInspectResult
		err  error
	}
	results := make([]result, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			info, err := nativeCreateInspect(rtPath, name)
			results[i] = result{info: info, err: err}
		}(i, name)
	}
	wg.Wait()
	for _, r := range results {
		if r.err != nil {
			return false, r.err
		}
		if r.info.exists {
			return true, nil
		}
	}
	return false, nil
}

func nativeEnsureCreate(req containerSupervisorRequest, action string, options ...nativeCreateOptions) (*containerSupervisorResponse, bool) {
	return nativeEnsureCreateWithTiming(req, action, nil, options...)
}

func nativeEnsureCreateWithTiming(req containerSupervisorRequest, action string, timing *nativeCreateTiming, options ...nativeCreateOptions) (*containerSupervisorResponse, bool) {
	if action != "ensure" && action != "resume" {
		return nil, false
	}
	if timing == nil && nativeCreateTimingEnabled() {
		timing = &nativeCreateTiming{}
	}
	logTiming := nativeCreateTimingEnabled() && timing != nil
	if timing != nil {
		timing.reset()
	}
	stage := time.Now()
	opts := nativeCreateOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	if req.Runtime == "" || req.BufferID == "" || req.WorkspaceID == "" || req.ContextID == "" || req.Work == "" {
		return nil, false
	}
	if !nativeBufIDRe.MatchString(req.BufferID) || !nativeBufIDRe.MatchString(req.WorkspaceID) {
		return nil, false
	}
	if nativeCreateHasControl(req.ContextID) {
		return nil, false
	}
	runtime := filepath.Clean(req.Runtime)
	if !filepath.IsAbs(runtime) || runtime == "/" || runtime == "." {
		return nil, false
	}
	runtimeKind := req.RuntimeKind
	if runtimeKind == "" {
		runtimeKind = "auto"
	}
	if runtimeKind != "auto" && runtimeKind != "docker" && runtimeKind != "podman" {
		return nil, false
	}
	image := nativeCreateNormalizeImage(req.Image)
	if image == "" {
		image = nativeCreateDefaultImage
	}
	if strings.TrimSpace(image) == "" || nativeCreateHasControl(image) {
		return nil, false
	}
	timing.step("validate", &stage)

	homeRaw := os.Getenv("HOME")
	if homeRaw == "" {
		homeRaw = nativeCreateContainerHome
	}
	home, _, err := nativeCreateCanonicalPath(homeRaw, "HOME", homeRaw, false, "")
	if err != nil {
		return nil, false
	}

	work, workExists, err := nativeCreateCanonicalPath(req.Work, "--cwd", home, true, "dir")
	if err != nil || !workExists {
		return nil, false
	}

	metadataDir := filepath.Join(runtime, "opencode", "buffers", req.BufferID)
	if !nativeCreatePreflightRuntime(runtime, metadataDir) {
		return nil, false
	}

	dataRaw := filepath.Join(metadataDir, "data")
	dataDir, dataExists, err := nativeCreateCanonicalPath(dataRaw, "--data-dir default", home, false, "dir")
	if err != nil {
		return nil, false
	}
	if dataExists && !nativeCreateValidatePrivateDir(dataDir) {
		return nil, false
	}

	worktreeRaw := filepath.Join(home, "worktrees", req.WorkspaceID)
	worktreeDir, worktreeExists, err := nativeCreateCanonicalPath(worktreeRaw, "--worktree-dir default", home, false, "dir")
	if err != nil {
		return nil, false
	}
	if worktreeExists {
		fi, lerr := os.Lstat(worktreeDir)
		if lerr != nil || !nativeCreateWorktreeDirOK(fi) {
			return nil, false
		}
	}

	authPath := ""
	authPlaceholder := false
	authExists := false
	if home != "" {
		hostRaw := filepath.Join(home, ".local", "share", "opencode", "auth.json")
		p, ex, aerr := nativeCreateCanonicalPath(hostRaw, "--auth-path default", home, false, "file")
		if aerr != nil {
			return nil, false
		}
		if ex {
			authPath = p
			authExists = true
		}
	}
	if !authExists {
		placeholderRaw := filepath.Join(metadataDir, "auth-placeholder.json")
		p, _, perr := nativeCreateCanonicalPath(placeholderRaw, "auth placeholder path", home, false, "")
		if perr != nil {
			return nil, false
		}
		authPath = p
		authPlaceholder = true
	}
	timing.step("paths", &stage)

	selection, ok := nativeCreateSelectionForMounts(req.Mounts, home, work, opts.mountsExtra)
	if !ok {
		return nil, false
	}
	reqMountsNorm := make([]containerMount, 0, len(req.Mounts))
	for _, m := range req.Mounts {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		reqMountsNorm = append(reqMountsNorm, containerMount{Path: filepath.Clean(m.Path), Ro: ro})
	}
	if canonicalMountsJSON(reqMountsNorm) != canonicalMountsJSON(selection.selected) {
		return nil, false
	}
	mountsCanonical := nativeMountsCanonicalJSON(selection.selected)
	mountsHashFull := sha256HexBytes([]byte(mountsCanonical))
	if req.MountsHash != "" && !strings.HasPrefix(mountsHashFull, req.MountsHash) {
		return nil, false
	}

	gitignore, gitignoreExists, ok := nativeCreateOptionalPath(
		filepath.Join(home, ".gitignore"), ".gitignore mount", home, "file")
	if !ok {
		return nil, false
	}
	configFile, configExists, ok := nativeCreateOptionalPath(
		filepath.Join(home, ".config", "opencode", "opencode.json"), "config mount", home, "file")
	if !ok {
		return nil, false
	}
	agentsDir, agentsExists, ok := nativeCreateOptionalPath(
		filepath.Join(work, "agents"), "agents mount", home, "dir")
	if !ok {
		return nil, false
	}

	entries := make([]nativeCreateMountEntry, 0, 9+len(selection.ordered))
	entries = append(entries, nativeCreateMountEntry{src: work, dest: work, label: "workspace", kind: "dir"})
	for _, m := range selection.ordered {
		entries = append(entries, nativeCreateMountEntry{
			src: m.Path, dest: m.Path, ro: m.Ro, label: "selected", kind: "dir",
		})
	}
	if gitignoreExists {
		entries = append(entries, nativeCreateMountEntry{
			src: gitignore, dest: nativeCreateContainerHome + "/.gitignore",
			ro: 1, label: "gitignore", kind: "file",
		})
	}
	entries = append(entries, nativeCreateMountEntry{
		src: dataDir, dest: nativeCreateContainerDataDir, label: "data", kind: "dir",
	})
	entries = append(entries, nativeCreateMountEntry{
		src: authPath, dest: nativeCreateContainerAuthPath, ro: 1, label: "auth", kind: "file",
	})
	entries = append(entries, nativeCreateMountEntry{
		src: worktreeDir, dest: worktreeDir, label: "worktree", kind: "dir",
	})
	if configExists {
		entries = append(entries, nativeCreateMountEntry{
			src: configFile, dest: nativeCreateContainerHome + "/.config/opencode/opencode.json",
			ro: 1, label: "config", kind: "file",
		})
	}
	if agentsExists {
		entries = append(entries, nativeCreateMountEntry{
			src: agentsDir, dest: nativeCreateContainerHome + "/.config/opencode/agent",
			ro: 1, label: "agents", kind: "dir",
		})
	}
	if !nativeCreateValidateMountEntries(entries) {
		return nil, false
	}
	timing.step("mounts", &stage)

	rtKind, rtPath, ok := nativeCreateDetectRuntime(runtimeKind)
	if !ok {
		return nil, false
	}
	timing.step("runtime_detect", &stage)

	names := nativeExpectedBufferNames(runtime, req.ContextID, req.BufferID)
	var imagePrecheckCh chan bool
	directPrechecked := false
	if nativeCreateImageFastPathEligible(opts, rtKind, image) {
		// The stamp-fresh direct image inspect is read-only; overlap it with
		// the candidate-container inspects. A stale stamp or failed inspect
		// still runs the unchanged oc-ensure path after candidate checks.
		directPrechecked = true
		imagePrecheckCh = make(chan bool, 1)
		go func() {
			imagePrecheckCh <- nativeCreateDirectImageInspect(rtPath, image, opts.timeout)
		}()
	}
	exists, ierr := nativeCreateInspectAny(rtPath, names)
	if ierr != nil || exists {
		if imagePrecheckCh != nil {
			<-imagePrecheckCh
		}
		// Existing containers (even stale/owned ones) are cleaned or
		// rejected by the Node supervisor; only handle clean fresh create.
		return nil, false
	}
	timing.step("inspect_candidates", &stage)

	var ensureOutput []string
	if directPrechecked {
		directResult := <-imagePrecheckCh
		ensureOutput, ok = nativeCreateEnsureImageWithFastPath(opts, rtKind, rtPath, image, timing, &directResult)
	} else {
		ensureOutput, ok = nativeCreateEnsureImageWithFastPath(opts, rtKind, rtPath, image, timing, nil)
	}
	if !ok {
		return nil, false
	}
	timing.step("image_ensure", &stage)

	// From here on we perform side effects. Any failure cleans up the created
	// container and stale metadata, then falls back to Node to reproduce its
	// exact error handling.
	if !nativeCreateEnsureRuntimeDir(runtime) {
		return nil, false
	}
	if !nativeCreateEnsurePrivateDir(filepath.Join(runtime, "opencode"), "opencode metadata dir") {
		return nil, false
	}
	if !nativeCreateEnsurePrivateDir(filepath.Join(runtime, "opencode", "buffers"), "buffer metadata root") {
		return nil, false
	}
	if !nativeCreateEnsurePrivateDir(metadataDir, "buffer metadata dir") {
		return nil, false
	}
	if !nativeCreateEnsurePrivateDir(dataDir, "private opencode data dir") {
		return nil, false
	}
	if !nativeCreateEnsureWorktreeRoot(worktreeDir) {
		return nil, false
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	if !nativeCreateEnsureLogFile(logPath) {
		return nil, false
	}
	timing.step("dirs", &stage)

	red := &nativeCreateRedactor{}
	authKeys := nativeCreateHostAuthKeys(red, authPath)
	red.add(os.Getenv("EXA_API_KEY"))
	for _, part := range ensureOutput {
		clean := red.redact(part)
		if strings.TrimSpace(clean) != "" {
			nativeCreateLogLine(logPath, red, strings.TrimSpace(clean))
		}
	}

	if !nativeCreateCleanStaleMetadataFiles(metadataDir) {
		return nil, false
	}
	if authPlaceholder {
		if err := nativeWritePrivate(authPath, []byte("{}\n")); err != nil {
			return nil, false
		}
	}
	pwBytes := make([]byte, 24)
	if _, err := rand.Read(pwBytes); err != nil {
		return nil, false
	}
	password := base64.RawURLEncoding.EncodeToString(pwBytes)
	red.add(password)
	red.add("opencode:" + password)
	red.add(nativeBasicAuth(password))
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte(password)); err != nil {
		return nil, false
	}
	timing.step("secrets", &stage)

	config := nativeBuildBufferConfig(home, work, worktreeDir, selection.ordered)
	rhash := nativeRuntimeHash(runtime)
	name := names[0]
	args := nativeCreateBuildRunArgs(struct {
		name         string
		image        string
		rhash        string
		context      string
		work         string
		worktreeDir  string
		dataDir      string
		authPath     string
		explicitPort int
		bufferID     string
		workspaceID  string
		mounts       []nativeCreateMountEntry
		config       []byte
		tz           string
		opencodeBin  string
	}{
		name: name, image: image, rhash: rhash, context: req.ContextID,
		work: work, worktreeDir: worktreeDir, dataDir: dataDir, authPath: authPath,
		explicitPort: 0, bufferID: req.BufferID, workspaceID: req.WorkspaceID,
		mounts: entries, config: config, tz: nativeCreateResolveTz(),
	})

	nativeCreateLogLine(logPath, red, fmt.Sprintf(
		"starting container=%s runtime=%s image=%s work=%s buffer=%s workspace=%s context=%s data=%s",
		name, rtKind, image, work, req.BufferID, req.WorkspaceID, req.ContextID, dataDir))
	runEnv := append([]string(nil), os.Environ()...)
	replaced := false
	for i := range runEnv {
		if strings.HasPrefix(runEnv[i], "OPENCODE_PASSWORD=") {
			runEnv[i] = "OPENCODE_PASSWORD=" + password
			replaced = true
		}
	}
	if !replaced {
		runEnv = append(runEnv, "OPENCODE_PASSWORD="+password)
	}
	timing.step("config_args", &stage)
	code, stdout, stderr, runErr := nativeCreateRunEnv(rtPath, args, runEnv, 30*time.Second)
	if strings.TrimSpace(stdout) != "" {
		nativeCreateLogLine(logPath, red, "docker run output: "+strings.TrimSpace(stdout))
	}
	if strings.TrimSpace(stderr) != "" {
		nativeCreateLogLine(logPath, red, "docker run stderr: "+strings.TrimSpace(stderr))
	}
	if runErr != nil || code != 0 {
		tail := strings.TrimSpace(stderr + " " + stdout)
		if runErr != nil {
			tail = runErr.Error()
		}
		if tail == "" {
			tail = "no output"
		}
		nativeCreateLogLine(logPath, red, "container start failed: "+tail)
		nativeCreateCleanupFailedRun(rtPath, name, stdout, rhash, req.ContextID, work, req.BufferID, req.WorkspaceID)
		_ = nativeCreateCleanStaleMetadataFiles(metadataDir)
		return nil, false
	}
	containerID := nativeCreateSanitizeContainerID(stdout)
	timing.step("run", &stage)

	// Resolve the container pid in parallel with port discovery and health
	// polling; it is only consumed after health succeeds.
	pidCh := make(chan nativeInspectResult, 1)
	go func() {
		info, ierr := nativeCreateInspect(rtPath, name)
		if ierr != nil || info.pid <= 0 {
			info.pid = 0
		}
		pidCh <- info
	}()
	port, portWhy, portOK := nativeCreateDiscoverPort(rtPath, name)
	if !portOK {
		<-pidCh
		nativeCreateLogLine(logPath, red, "port discovery failed: "+portWhy)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, req.ContextID, work, req.BufferID, req.WorkspaceID, false)
		_ = nativeCreateCleanStaleMetadataFiles(metadataDir)
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		return nil, false
	}
	timing.step("port", &stage)
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	healthTimeout := nativeCreateHealthTimeout(15000, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
	nativeCreateLogLine(logPath, red, "waiting for "+url+"/api/info")
	version, healthWhy, healthOK := nativeCreateCheckHealth(url, password, healthTimeout, rtPath, name)
	if !healthOK {
		<-pidCh
		nativeCreateLogLine(logPath, red, "health check failed: "+healthWhy)
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, req.ContextID, work, req.BufferID, req.WorkspaceID, true)
		_ = nativeCreateCleanStaleMetadataFiles(metadataDir)
		return nil, false
	}
	timing.step("health", &stage)

	// Fetch final container logs concurrently with metadata writes and
	// credential seeding, but append them at the same point in the log as the
	// sequential path (ready -> credential -> container logs).
	type logsResult struct {
		text string
		ok   bool
	}
	logsCh := make(chan logsResult, 1)
	go func() {
		text, ok := nativeCreateFetchLogsText(rtPath, name, red)
		logsCh <- logsResult{text: text, ok: ok}
	}()
	appendLogs := func() {
		if res := <-logsCh; res.ok {
			nativeCreateAppendLog(logPath, res.text)
		}
		logsCh = nil
	}

	pid := os.Getpid()
	if info := <-pidCh; info.pid > 0 {
		pid = info.pid
	}
	timing.step("inspect_pid", &stage)

	selectedPaths := make([]string, 0, len(selection.selected))
	for _, m := range selection.selected {
		selectedPaths = append(selectedPaths, m.Path)
	}
	metaDoc := nativeBufferMetaDoc{
		Schema:          "trich-opencode-buffer/v1",
		URL:             url,
		Port:            port,
		Pid:             pid,
		Container:       name,
		ContainerID:     containerID,
		Runtime:         rtKind,
		RuntimeKind:     rtKind,
		Context:         req.ContextID,
		ContextID:       req.ContextID,
		Work:            work,
		Worktree:        worktreeDir,
		WorktreeDir:     worktreeDir,
		DataDir:         dataDir,
		AuthPath:        authPath,
		Home:            home,
		BufferID:        req.BufferID,
		Buffer:          req.BufferID,
		WorkspaceID:     req.WorkspaceID,
		Workspace:       req.WorkspaceID,
		Image:           image,
		OpencodeBin:     "",
		Entrypoint:      "",
		ExplicitPort:    nil,
		Version:         version,
		Mounts:          selection.selected,
		SelectedMounts:  selectedPaths,
		MountsCanonical: mountsCanonical,
		MountsHash:      mountsHashFull,
	}
	metaData, err := nativeCreatePrettyJSON(metaDoc)
	if err != nil {
		if logsCh != nil {
			appendLogs()
		}
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, req.ContextID, work, req.BufferID, req.WorkspaceID, true)
		_ = nativeCreateCleanStaleMetadataFiles(metadataDir)
		return nil, false
	}
	if err := nativeWritePrivate(filepath.Join(metadataDir, "server.json"), metaData); err != nil {
		if logsCh != nil {
			appendLogs()
		}
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, req.ContextID, work, req.BufferID, req.WorkspaceID, true)
		_ = nativeCreateCleanStaleMetadataFiles(metadataDir)
		return nil, false
	}
	nativeCreateLogLine(logPath, red, fmt.Sprintf(
		"container ready container=%s buffer=%s runtime=%s url=%s version=%s",
		name, req.BufferID, rtKind, url, version))
	timing.step("metadata", &stage)
	nativeSeedCredentialsWithKeys(url, password, logPath, authKeys)
	timing.step("credentials", &stage)
	if logsCh != nil {
		appendLogs()
	}
	timing.step("logs", &stage)
	timing.finish()
	if logTiming && timing != nil {
		nativeCreateLogLine(logPath, red, timing.logLine())
	}

	trueVal := true
	respMounts := append([]containerMount(nil), selection.selected...)
	respSelected := append([]string(nil), selectedPaths...)
	return &containerSupervisorResponse{
		Schema:         "trich-opencode-ensure/v1",
		Action:         "started",
		OK:             &trueVal,
		URL:            url,
		PasswordFile:   filepath.Join(metadataDir, "password"),
		MetadataDir:    metadataDir,
		Container:      name,
		ContainerName:  name,
		ContainerID:    containerID,
		BufferID:       req.BufferID,
		WorkspaceID:    req.WorkspaceID,
		Context:        req.ContextID,
		Work:           work,
		Mounts:         respMounts,
		SelectedMounts: respSelected,
		MountsHash:     mountsHashFull,
		Runtime:        rtKind,
		Image:          image,
		Version:        version,
		State:          "running",
		Running:        &trueVal,
		Healthy:        &trueVal,
	}, true
}
