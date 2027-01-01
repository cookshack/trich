package logic

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Go port of bin/trich-opencode.mjs. The Node module remains the parity
// reference/oracle. All identifiers are prefixed with oc to avoid colliding
// with the in-process native supervisor helpers.

const (
	ocDefaultImage           = "trich-code"
	ocLegacyDefaultImage     = "opencode-bred"
	ocContainerPort          = 4096
	ocDefaultContainerMemory = "8g"
	ocDefaultContainerPids   = "4096"
	ocContainerHome          = "/home/matt"
	ocContainerDataDir       = ocContainerHome + "/.local/share/opencode"
	ocContainerAuthPath      = ocContainerDataDir + "/auth.json"
	ocAuthEnv                = "TRICH_OPENCODE_AUTH"
	ocDefaultLines           = 80
	ocDefaultHealthTimeoutMs = 15000
	ocStatusHealthTimeoutMs  = 3000
	ocMaxMetadataBytes       = 64 * 1024
	ocMaxExtraEntries        = 256
	ocMaxExtraPathBytes      = 4096
	ocSchemaStatus           = "trich-opencode-status/v1"
	ocSchemaStatusAll        = "trich-opencode-status-all/v1"
	ocSchemaStop             = "trich-opencode-stop/v1"
	ocSchemaStopAll          = "trich-opencode-stop-all/v1"
	ocSchemaEnsure           = "trich-opencode-ensure/v1"
	ocSchemaCandidates       = "trich-opencode-candidates/v1"
	ocSchemaPrune            = "trich-opencode-prune/v1"
	ocSchemaError            = "trich-opencode-error/v1"
)

var (
	ocBufferIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	ocUnsafePathRe = regexp.MustCompile(`[\x00-\x1f\x7f:]`)
)

type ocCliError struct {
	message  string
	code     int
	jsonCode string
}

func (e *ocCliError) Error() string { return e.message }

func ocNewErr(message string, code int) error {
	if code == 0 {
		code = 1
	}
	jc := "error"
	if code == 2 {
		jc = "refused"
	}
	return &ocCliError{message: message, code: code, jsonCode: jc}
}

func ocNewErrCode(message string, code int, jsonCode string) error {
	if code == 0 {
		code = 1
	}
	if jsonCode == "" {
		if code == 2 {
			jsonCode = "refused"
		} else {
			jsonCode = "error"
		}
	}
	return &ocCliError{message: message, code: code, jsonCode: jsonCode}
}

func ocErrDetails(err error, fallback int) (int, string) {
	var ce *ocCliError
	if errors.As(err, &ce) {
		jc := ce.jsonCode
		if jc == "" {
			if ce.code == 2 {
				jc = "refused"
			} else {
				jc = "error"
			}
		}
		return ce.code, jc
	}
	return fallback, "error"
}

var ocSecrets = map[string]struct{}{}
var ocStdout io.Writer = os.Stdout
var ocStderr io.Writer = os.Stderr
var ocCwd = ""

func ocResetState() {
	ocSecrets = map[string]struct{}{}
}

func ocRegisterSecret(value string) {
	if value != "" {
		ocSecrets[value] = struct{}{}
	}
}

var ocPasswordAssignRe = regexp.MustCompile(`(OPENCODE_PASSWORD=)[^\s'"]+`)

func ocRedact(text string) string {
	out := text
	if len(ocSecrets) == 0 && !strings.Contains(out, "OPENCODE_PASSWORD=") {
		return out
	}
	ordered := make([]string, 0, len(ocSecrets))
	for s := range ocSecrets {
		ordered = append(ordered, s)
	}
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	for _, secret := range ordered {
		if secret != "" {
			out = strings.ReplaceAll(out, secret, "[redacted]")
		}
	}
	out = ocPasswordAssignRe.ReplaceAllString(out, "${1}[redacted]")
	return out
}

func ocWorkCwd() string {
	if ocCwd != "" {
		return ocCwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "/"
}

func ocEnvOr(name, fallback string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return fallback
}

func ocHomeFallback() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return ocContainerHome
}

func ocUserHome() string {
	return os.Getenv("HOME")
}

func ocLstatSafe(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return nil, nil
		}
		return nil, err
	}
	return fi, nil
}

func ocModeOct(fi os.FileInfo) string {
	return fmt.Sprintf("0%03o", uint32(fi.Mode().Perm())&0o777)
}

func ocUID(fi os.FileInfo) (uint32, bool) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid, true
	}
	return 0, false
}

func ocDevIno(fi os.FileInfo) (uint64, uint64, bool) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino), true
	}
	return 0, 0, false
}

func ocPidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		s := string(data)
		if closeIdx := strings.LastIndex(s, ")"); closeIdx >= 0 && closeIdx+2 < len(s) {
			state := s[closeIdx+2]
			if state == 'Z' || state == 'X' {
				return false
			}
		}
	}
	return true
}

func ocSha256(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func ocRuntimeHash(runtime string) string {
	return ocSha256("trich-opencode-runtime:" + runtime)[:16]
}

func ocSanitizeContext(context string) string {
	re := regexp.MustCompile(`[^A-Za-z0-9_.-]`)
	s := re.ReplaceAllString(context, "-")
	s = strings.TrimLeftFunc(s, func(r rune) bool {
		return !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	if len(s) > 20 {
		s = s[:20]
	}
	if s == "" {
		return "ctx"
	}
	return s
}

func ocContainerOwnerToken(runtime, context string) string {
	digest := ocSha256("trich-opencode-name:" + runtime + "\x00" + context)
	n, err := strconv.ParseInt(digest[:8], 16, 64)
	if err != nil {
		return "0000000"
	}
	return fmt.Sprintf("%07d", n%10000000)
}

func ocExpectedContainerName(runtime, context string) string {
	return "trich-code-" + ocContainerOwnerToken(runtime, context)
}

func ocValidateIdentity(value, label string) (string, error) {
	if !ocBufferIDRe.MatchString(value) {
		return "", ocNewErr(label+" must match [A-Za-z0-9][A-Za-z0-9_.-]{0,63} (got "+ocJSONQuote(value)+")", 2)
	}
	return value, nil
}

func ocJSONQuote(s string) string {
	b, _ := json.Marshal(s)
	// Node JSON.stringify escapes control chars similarly, but does not escape
	// HTML characters.
	return string(b)
}

func ocBufferNameToken(bufferID string) string {
	if m := nativeBufferTokenRe.FindStringSubmatch(bufferID); m != nil {
		return m[1]
	}
	re := regexp.MustCompile(`[^A-Za-z0-9_.-]`)
	safe := re.ReplaceAllString(bufferID, "-")
	safe = strings.TrimLeftFunc(safe, func(r rune) bool {
		return !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	if safe == "" {
		safe = "buf"
	}
	if len(safe) <= 12 {
		if nativeCreateDigitsRe.MatchString(safe) {
			return "id-" + safe
		}
		return safe
	}
	tail := ocSha256("trich-opencode-name-buffer:" + bufferID)[:4]
	return safe[:7] + "-" + tail
}

func ocExpectedBufferContainerName(runtime, context, bufferID string) (string, error) {
	buf, err := ocValidateIdentity(bufferID, "--buffer-id")
	if err != nil {
		return "", err
	}
	return "trich-code-" + ocContainerOwnerToken(runtime, context) + "-" + ocBufferNameToken(buf), nil
}

func ocLegacyContainerName(runtime, context string) string {
	ctx := ocSanitizeContext(context)
	digest := ocSha256("trich-opencode-name:" + runtime + "\x00" + context)[:12]
	return "trich-opencode-" + ctx + "-" + digest
}

func ocLegacyBufferContainerName(runtime, context, bufferID string) (string, error) {
	ctx := ocSanitizeContext(context)
	buf, err := ocValidateIdentity(bufferID, "--buffer-id")
	if err != nil {
		return "", err
	}
	digest := ocSha256("trich-opencode-name:" + runtime + "\x00" + context + "\x00buffer\x00" + bufferID)[:12]
	return "trich-opencode-" + ctx + "-" + buf + "-" + digest, nil
}

func ocExpectedContainerNames(runtime, context string) []string {
	return []string{ocExpectedContainerName(runtime, context), ocLegacyContainerName(runtime, context)}
}

func ocExpectedBufferContainerNames(runtime, context, bufferID string) ([]string, error) {
	a, err := ocExpectedBufferContainerName(runtime, context, bufferID)
	if err != nil {
		return nil, err
	}
	b, err := ocLegacyBufferContainerName(runtime, context, bufferID)
	if err != nil {
		return nil, err
	}
	return []string{a, b}, nil
}

func ocIsExpectedContainerName(name, runtime, context string) bool {
	for _, n := range ocExpectedContainerNames(runtime, context) {
		if n == name {
			return true
		}
	}
	return false
}

func ocIsExpectedBufferContainerName(name, runtime, context, bufferID string) bool {
	names, err := ocExpectedBufferContainerNames(runtime, context, bufferID)
	if err != nil {
		return false
	}
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// ---- buffer lock ----

type ocBufferLock struct {
	path  string
	token string
}

type ocLockInfo struct {
	pid   int
	token string
}

func ocReadBufferLock(lockPath string) (os.FileInfo, *ocLockInfo, string, error) {
	st, err := ocLstatSafe(lockPath)
	if err != nil {
		return nil, nil, "", ocNewErr("cannot inspect buffer lock "+lockPath+": "+err.Error(), 1)
	}
	if st == nil {
		return nil, nil, "", nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return nil, nil, "", ocNewErr("refusing buffer lock path (not a regular file): "+lockPath, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, nil, "", ocNewErr("buffer lock is not owned by current user: "+lockPath, 2)
	}
	raw, rerr := os.ReadFile(lockPath)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return nil, nil, "", nil
		}
		return nil, nil, "", ocNewErr("cannot read buffer lock "+lockPath+": "+rerr.Error(), 1)
	}
	var info *ocLockInfo
	var parsed map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&parsed) == nil && parsed != nil {
		if pid, ok := ocJSONInt(parsed["pid"]); ok {
			info = &ocLockInfo{pid: pid}
			if tok, ok := parsed["token"].(string); ok {
				info.token = tok
			}
		}
	}
	return st, info, string(raw), nil
}

func ocAcquireBufferLock(runtime, bufferID string) (*ocBufferLock, error) {
	if _, err := ocValidateRuntimePath(runtime, true); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(filepath.Join(runtime, "opencode"), "opencode metadata dir"); err != nil {
		return nil, err
	}
	locksDir := filepath.Join(runtime, "opencode", "locks")
	if _, err := ocEnsurePrivateDir(locksDir, "buffer lock dir"); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(locksDir, bufferID+".lock")
	randBytes := make([]byte, 16)
	_, _ = rand.Read(randBytes)
	token := hex.EncodeToString(randBytes)
	timeoutMs := int64(30000)
	if raw, ok := os.LookupEnv("TRICH_OPENCODE_LOCK_TIMEOUT_MS"); ok && nativeCreateDigitsRe.MatchString(raw) {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			timeoutMs = n
		}
	}
	deadline := time.Now().UnixMilli() + timeoutMs
	for {
		fd, err := syscall.Open(lockPath,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if err == nil {
			f := os.NewFile(uintptr(fd), lockPath)
			content := fmt.Sprintf(`{"pid":%d,"token":%q,"buffer_id":%q,"created":%d}`+"\n",
				os.Getpid(), token, bufferID, time.Now().UnixMilli())
			_, werr := f.WriteString(content)
			if werr == nil {
				_ = f.Chmod(0o600)
			}
			_ = f.Close()
			if werr != nil {
				return nil, ocNewErr("cannot write buffer lock "+lockPath+": "+werr.Error(), 1)
			}
			return &ocBufferLock{path: lockPath, token: token}, nil
		}
		if !errors.Is(err, syscall.EEXIST) {
			return nil, ocNewErr("cannot create buffer lock "+lockPath+": "+err.Error(), 1)
		}
		st, info, _, rerr := ocReadBufferLock(lockPath)
		if rerr != nil {
			return nil, rerr
		}
		if st == nil {
			continue
		}
		stale := false
		if info != nil && info.pid > 0 {
			if !ocPidAlive(info.pid) {
				stale = true
			}
		} else if time.Now().UnixMilli()-st.ModTime().UnixMilli() > 1000 {
			stale = true
		}
		if stale {
			again, aerr := ocLstatSafe(lockPath)
			if aerr == nil && again != nil && again.Mode().IsRegular() {
				d1, i1, ok1 := ocDevIno(again)
				d2, i2, ok2 := ocDevIno(st)
				if ok1 && ok2 && d1 == d2 && i1 == i2 {
					_ = os.Remove(lockPath)
				}
			}
			continue
		}
		if time.Now().UnixMilli() > deadline {
			holder := ""
			if info != nil && info.pid > 0 {
				holder = fmt.Sprintf(" (pid %d)", info.pid)
			}
			return nil, ocNewErr("timed out waiting for buffer lock "+lockPath+holder, 1)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func ocReleaseBufferLock(lock *ocBufferLock) {
	if lock == nil {
		return
	}
	st, info, _, err := ocReadBufferLock(lock.path)
	if err != nil || st == nil || info == nil {
		return
	}
	if info.token == lock.token && info.pid == os.Getpid() {
		_ = os.Remove(lock.path)
	}
}

// ---- path helpers ----

func ocIsPathInside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	if rel == "" || rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." && !filepath.IsAbs(rel)
}

func ocJSONInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		if int64(int(x)) == x {
			return int(x), true
		}
	case float64:
		if x == float64(int64(x)) && x >= -9007199254740991 && x <= 9007199254740991 {
			return int(x), true
		}
	case json.Number:
		s := x.String()
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && int64(int(n)) == n {
			return int(n), true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && f == float64(int64(f)) &&
			f >= -9007199254740991 && f <= 9007199254740991 {
			return int(f), true
		}
	}
	return 0, false
}

func ocNormalDir(dir string) string {
	s := dir
	for len(s) > 1 && strings.HasSuffix(s, "/") {
		s = s[:len(s)-1]
	}
	if s == "" {
		return "/"
	}
	return s
}

func ocExpandHomePath(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func ocHasUnsafePathChars(text string) bool {
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func ocPathResolve(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(ocWorkCwd(), p))
}

func ocValidatePathSyntax(raw, label, home string) (string, error) {
	if raw == "" {
		return "", ocNewErr(label+": path must be a non-empty string", 2)
	}
	if ocHasUnsafePathChars(raw) {
		return "", ocNewErr(label+": path contains control characters", 2)
	}
	if strings.Contains(raw, ":") {
		return "", ocNewErr(label+": path contains ':' which is unsafe in docker -v mount arguments", 2)
	}
	rawExpanded := ocExpandHomePath(raw, home)
	if ocHasUnsafePathChars(rawExpanded) {
		return "", ocNewErr(label+": path contains control characters", 2)
	}
	if strings.Contains(rawExpanded, ":") {
		return "", ocNewErr(label+": path contains ':' which is unsafe in docker -v mount arguments", 2)
	}
	for _, seg := range strings.Split(rawExpanded, "/") {
		if seg == ".." {
			return "", ocNewErr(label+": path must not contain \"..\" segments: "+rawExpanded, 2)
		}
	}
	expanded := rawExpanded
	if !strings.HasPrefix(expanded, "/") {
		expanded = ocPathResolve(rawExpanded)
	}
	p := ocNormalDir(filepath.Clean(expanded))
	if ocHasUnsafePathChars(p) {
		return "", ocNewErr(label+": path contains control characters", 2)
	}
	if strings.Contains(p, ":") {
		return "", ocNewErr(label+": path contains ':' which is unsafe in docker -v mount arguments", 2)
	}
	if p == "" || p == "/" {
		return "", ocNewErr(label+": path cannot be the filesystem root", 2)
	}
	return p, nil
}

// ocErrnoLabel mimics Node's String(err.code) for the common cases.
func ocErrnoLabel(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT:
			return "ENOENT"
		case syscall.ENOTDIR:
			return "ENOTDIR"
		case syscall.EACCES:
			return "EACCES"
		case syscall.EPERM:
			return "EPERM"
		case syscall.ELOOP:
			return "ELOOP"
		case syscall.EEXIST:
			return "EEXIST"
		case syscall.EISDIR:
			return "EISDIR"
		case syscall.ENAMETOOLONG:
			return "ENAMETOOLONG"
		}
		return fmt.Sprintf("E%d", int(errno))
	}
	return "error"
}

func ocAssertNoSymlinkComponents(p, label string) (os.FileInfo, error) {
	abs := ocPathResolve(p)
	root := "/"
	trimmed := strings.TrimPrefix(abs, root)
	parts := []string{}
	for _, part := range strings.Split(trimmed, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	cur := root
	var st os.FileInfo
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			if errors.Is(err, syscall.ENOTDIR) {
				return nil, ocNewErr(label+": path component is not a directory: "+cur, 2)
			}
			return nil, ocNewErr(label+": cannot inspect "+cur+" ("+ocErrnoLabel(err)+")", 2)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, ocNewErr(label+": refusing symlink path component: "+cur, 2)
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return nil, ocNewErr(label+": path component is not a directory: "+cur, 2)
		}
		st = fi
	}
	return st, nil
}

type ocCanonOpts struct {
	mustExist bool
	kind      string // "", "dir", "file"
}

func ocCanonicalizeHostPath(raw, label, home string, opts ocCanonOpts) (string, os.FileInfo, error) {
	p, err := ocValidatePathSyntax(raw, label, home)
	if err != nil {
		return "", nil, err
	}
	st, err := ocAssertNoSymlinkComponents(p, label)
	if err != nil {
		return "", nil, err
	}
	if st == nil {
		if opts.mustExist {
			return "", nil, ocNewErr(label+": path does not exist: "+p, 2)
		}
		return p, nil, nil
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return "", nil, ocNewErr(label+": refusing symlink path: "+p, 2)
	}
	if opts.kind == "dir" && !st.IsDir() {
		return "", nil, ocNewErr(label+": not a directory: "+p, 2)
	}
	if opts.kind == "file" && !st.Mode().IsRegular() {
		return "", nil, ocNewErr(label+": not a regular file: "+p, 2)
	}
	real, rerr := filepath.EvalSymlinks(p)
	if rerr != nil {
		return "", nil, ocNewErr(label+": cannot resolve path "+p+" ("+ocErrnoLabel(rerr)+")", 2)
	}
	return ocNormalDir(real), st, nil
}

func ocCanonicalizeIfExists(raw, label, home, kind string) (string, bool, error) {
	p, st, err := ocCanonicalizeHostPath(raw, label, home, ocCanonOpts{})
	if err != nil {
		return "", false, err
	}
	if st == nil {
		return "", false, nil
	}
	if kind == "dir" && !st.IsDir() {
		return "", false, nil
	}
	if kind == "file" && !st.Mode().IsRegular() {
		return "", false, nil
	}
	return p, true, nil
}

func ocNormalizeMountPath(p, home string) (string, error) {
	if home == "" {
		home = ocHomeFallback()
	}
	canon, _, err := ocCanonicalizeHostPath(p, "mount path", home, ocCanonOpts{kind: "dir"})
	return canon, err
}

func ocIsExistingDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func ocIsExistingFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// ---- mounts ----

type ocMountSpec struct {
	src   string
	ro    int
	value int
}

type ocMountEntry struct {
	src   string
	dest  string
	ro    int
	label string
	kind  string
}

type ocCandidate struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Ro    int    `json:"ro"`
	Value int    `json:"value"`
}

func ocBuiltinMounts(home string) []ocMountSpec {
	h := ocNormalDir(home)
	return []ocMountSpec{
		{src: h + "/fresh/main", ro: 0, value: 1},
		{src: h + "/src/review", ro: 0, value: 1},
		{src: h + "/src/review2", ro: 0, value: 1},
		{src: h + "/src/trich", ro: 0, value: 1},
		{src: h + "/src/uoc", ro: 0, value: 1},
		{src: h + "/src/bin", ro: 0, value: 1},
		{src: h + "/src/conventions", ro: 0, value: 1},
		{src: h + "/sessions", ro: 0, value: 1},
		{src: h + "/alts/main/openvas/plugins", ro: 1, value: 1},
		{src: h + "/alts/main/gvm/cert-data", ro: 1, value: 1},
		{src: h + "/alts/main/gvm/scap-data", ro: 1, value: 1},
		{src: h + "/alts/main/gvm/data-objects/gvmd/22.04", ro: 1, value: 1},
		{src: h + "/src/opencode", ro: 1, value: 1},
	}
}

func ocCheckExtraFlag(v any, label string) (int, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case json.Number:
		s := x.String()
		if s == "0" {
			return 0, true
		}
		if s == "1" {
			return 1, true
		}
	case float64:
		if x == 0 || x == 1 {
			return int(x), true
		}
	}
	return 0, false
}

// ocExtraEntry mirrors the JS normalized extra object accepted by parseExtra*.
type ocExtraEntry struct {
	path  string
	ro    *int
	value *int
}

func ocNormalizeExtraFlagValue(v any, label string) (int, error) {
	n, ok := ocCheckExtraFlag(v, label)
	if !ok {
		return 0, ocNewErr(label+": expected 0/1 or boolean", 2)
	}
	return n, nil
}

func ocValidateExtraPathShape(raw, label string) error {
	if raw == "" {
		return ocNewErr(label+": path must be a non-empty string", 2)
	}
	if len(raw) > ocMaxExtraPathBytes {
		return ocNewErr(label+": path is too long", 2)
	}
	if ocHasUnsafePathChars(raw) {
		return ocNewErr(label+": path contains control characters", 2)
	}
	if strings.Contains(raw, ":") {
		return ocNewErr(label+": path contains ':' which is unsafe in docker -v mount arguments", 2)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return ocNewErr(label+`: path must not contain ".." segments`, 2)
		}
	}
	if !strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "~/") && raw != "~" {
		return ocNewErr(label+": path must be absolute or start with ~/", 2)
	}
	if ocNormalDir(raw) == "/" {
		return ocNewErr(label+": path cannot be the filesystem root", 2)
	}
	return nil
}

func ocParseJsonArrayText(raw, label string) ([]any, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, ocNewErr("invalid JSON for "+label+": "+err.Error(), 2)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, ocNewErr("invalid JSON for "+label+": unexpected trailing data", 2)
	}
	arr, ok := value.([]any)
	if !ok {
		return nil, ocNewErr(label+" must be a JSON array", 2)
	}
	return arr, nil
}

func ocReadJsonArrayFile(file, label string) ([]any, error) {
	if file == "" {
		return nil, ocNewErr(label+" file path must be a non-empty string", 2)
	}
	if ocHasUnsafePathChars(file) || strings.Contains(file, ":") {
		return nil, ocNewErr(label+" file path contains unsafe characters", 2)
	}
	p := ocPathResolve(file)
	if ocHasUnsafePathChars(p) || strings.Contains(p, ":") {
		return nil, ocNewErr(label+" file path contains unsafe characters", 2)
	}
	st, err := ocAssertNoSymlinkComponents(p, label+" file path")
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, ocNewErr(label+" file not readable: "+p, 2)
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return nil, ocNewErr(label+" is not a regular file: "+p, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr(label+" is not owned by current user: "+p, 2)
	}
	perm := st.Mode().Perm()
	if perm&0o022 != 0 || perm&0o7000 != 0 {
		return nil, ocNewErr(label+" unsafe file mode "+ocModeOct(st)+": "+p, 2)
	}
	if st.Size() > 1024*1024 {
		return nil, ocNewErr(label+" is too large: "+p, 2)
	}
	fd, oerr := syscall.Open(p, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if oerr != nil {
		return nil, ocNewErr("cannot read "+label+" file "+p+": "+oerr.Error(), 2)
	}
	f := os.NewFile(uintptr(fd), p)
	defer f.Close()
	fst, ferr := f.Stat()
	if ferr != nil {
		return nil, ocNewErr("cannot read "+label+" file "+p+": "+ferr.Error(), 2)
	}
	if !fst.Mode().IsRegular() {
		return nil, ocNewErr(label+" changed during validation: "+p, 2)
	}
	if uid, ok := ocUID(fst); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr(label+" changed during validation: "+p, 2)
	}
	d1, i1, ok1 := ocDevIno(st)
	d2, i2, ok2 := ocDevIno(fst)
	if ok1 && ok2 && (d1 != d2 || i1 != i2) {
		return nil, ocNewErr(label+" file changed during validation: "+p, 2)
	}
	fperm := fst.Mode().Perm()
	nlink := uint64(0)
	if sys, ok := fst.Sys().(*syscall.Stat_t); ok {
		nlink = uint64(sys.Nlink)
	}
	if fperm&0o022 != 0 || fperm&0o7000 != 0 || nlink > 1 || fst.Size() > 1024*1024 {
		return nil, ocNewErr(label+" changed or unsafe during validation: "+p, 2)
	}
	buf := make([]byte, fst.Size())
	got := 0
	for got < len(buf) {
		n, rerr := f.Read(buf[got:])
		if n > 0 {
			got += n
		}
		if rerr != nil || n <= 0 {
			break
		}
	}
	if got != len(buf) {
		return nil, ocNewErr(label+" short read: "+p, 2)
	}
	if bytes.IndexByte(buf, 0) >= 0 {
		return nil, ocNewErr(label+" is binary: "+p, 2)
	}
	if !utf8.Valid(buf) {
		return nil, ocNewErr(label+" is not valid UTF-8: "+p, 2)
	}
	return ocParseJsonArrayText(string(buf), label+" ("+p+")")
}

func ocParseExtraEntries(arr []any, label string, added *[]ocExtraEntry) error {
	if len(arr) > ocMaxExtraEntries {
		return ocNewErr(fmt.Sprintf("%s: too many entries (max %d)", label, ocMaxExtraEntries), 2)
	}
	for i, entry := range arr {
		entryLabel := fmt.Sprintf("%s[%d]", label, i)
		switch x := entry.(type) {
		case string:
			if x == "" {
				return ocNewErr(label+" entries must be non-empty", 2)
			}
			if err := ocValidateExtraPathShape(x, entryLabel); err != nil {
				return err
			}
			*added = append(*added, ocExtraEntry{path: x})
		case map[string]any:
			pathVal, ok := x["path"].(string)
			if !ok || pathVal == "" {
				return ocNewErr(label+" entries must be strings or objects with a non-empty string path", 2)
			}
			if err := ocValidateExtraPathShape(pathVal, entryLabel+".path"); err != nil {
				return err
			}
			copyEntry := ocExtraEntry{path: pathVal}
			if rv, present := x["ro"]; present {
				n, err := ocNormalizeExtraFlagValue(rv, entryLabel+".ro")
				if err != nil {
					return err
				}
				copyEntry.ro = &n
			}
			if vv, present := x["value"]; present {
				n, err := ocNormalizeExtraFlagValue(vv, entryLabel+".value")
				if err != nil {
					return err
				}
				copyEntry.value = &n
			}
			*added = append(*added, copyEntry)
		default:
			return ocNewErr(label+" entries must be strings or objects with a non-empty string path", 2)
		}
	}
	return nil
}

func ocParseExtraOption(raw string, opts *ocContainerOpts, label string) error {
	arr, err := ocParseJsonArrayText(raw, label)
	if err != nil {
		return err
	}
	return ocParseExtraEntries(arr, label, &opts.added)
}

func ocParseExtraFileOption(file string, opts *ocContainerOpts, label string) error {
	arr, err := ocReadJsonArrayFile(file, label)
	if err != nil {
		return err
	}
	return ocParseExtraEntries(arr, label, &opts.added)
}

func ocParseSelectedOption(raw string, opts *ocContainerOpts) error {
	trimmed := strings.TrimSpace(raw)
	var arr []any
	var err error
	if strings.HasPrefix(trimmed, "[") {
		arr, err = ocParseJsonArrayText(trimmed, "--selected")
	} else {
		arr, err = ocReadJsonArrayFile(raw, "--selected")
	}
	if err != nil {
		return err
	}
	if len(arr) > ocMaxExtraEntries {
		return ocNewErr(fmt.Sprintf("--selected: too many entries (max %d)", ocMaxExtraEntries), 2)
	}
	for i, item := range arr {
		p, ok := item.(string)
		if !ok || p == "" {
			return ocNewErr("--selected entries must be non-empty path strings", 2)
		}
		if err := ocValidateExtraPathShape(p, fmt.Sprintf("--selected[%d]", i)); err != nil {
			return err
		}
	}
	for _, item := range arr {
		opts.selected = append(opts.selected, item.(string))
	}
	opts.selectedProvided = true
	return nil
}

func ocNormalizeExtraEntry(spec any, home string) (*ocMountSpec, error) {
	path := ""
	var ro, value *int
	roVal, valueVal := 0, 1
	switch x := spec.(type) {
	case string:
		path = x
	case map[string]any:
		p, ok := x["path"].(string)
		if !ok {
			return nil, nil
		}
		path = p
		if rv, present := x["ro"]; present && rv != nil {
			n, ok := ocCheckExtraFlag(rv, "")
			if !ok {
				return nil, nil
			}
			rown := n
			ro = &rown
		}
		if vv, present := x["value"]; present && vv != nil {
			n, ok := ocCheckExtraFlag(vv, "")
			if !ok {
				return nil, nil
			}
			valn := n
			value = &valn
		}
	default:
		return nil, nil
	}
	if path == "" {
		return nil, nil
	}
	_ = ro
	_ = value
	if ro != nil {
		roVal = *ro
	}
	if value != nil {
		valueVal = *value
	}
	baseHome := home
	if baseHome == "" {
		baseHome = ocHomeFallback()
	}
	if _, err := ocValidatePathSyntax(path, "extra mount path", baseHome); err != nil {
		return nil, err
	}
	canon, _, err := ocCanonicalizeHostPath(path, "extra mount path", baseHome, ocCanonOpts{kind: "dir"})
	if err != nil {
		var ce *ocCliError
		if valueVal == 0 && errors.As(err, &ce) && ce.code == 2 {
			return nil, nil
		}
		return nil, err
	}
	return &ocMountSpec{src: canon, ro: roVal, value: valueVal}, nil
}

func ocExtrasList(home string, added []ocExtraEntry) ([]ocMountSpec, error) {
	out := []ocMountSpec{}
	seen := map[string]bool{}
	for _, m := range ocBuiltinMounts(home) {
		canon, _, err := ocCanonicalizeHostPath(m.src, "builtin candidate", home, ocCanonOpts{})
		if err != nil {
			return nil, err
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		out = append(out, ocMountSpec{src: canon, ro: m.ro, value: m.value})
	}
	for _, spec := range added {
		var anySpec any = spec.path
		// Reconstruct a map so normalizeExtraEntry applies ro/value presence.
		// Direct callers only have normalized entries; treat them as objects.
		if spec.ro != nil || spec.value != nil {
			m := map[string]any{"path": spec.path}
			if spec.ro != nil {
				m["ro"] = json.Number(strconv.Itoa(*spec.ro))
			}
			if spec.value != nil {
				m["value"] = json.Number(strconv.Itoa(*spec.value))
			}
			anySpec = m
		}
		e, err := ocNormalizeExtraEntry(anySpec, home)
		if err != nil {
			return nil, err
		}
		if e == nil || seen[e.src] {
			continue
		}
		seen[e.src] = true
		out = append(out, *e)
	}
	return out, nil
}

func ocExtraEntryAny(entries []ocExtraEntry) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		if e.ro == nil && e.value == nil {
			out = append(out, e.path)
			continue
		}
		m := map[string]any{"path": e.path}
		if e.ro != nil {
			m["ro"] = json.Number(strconv.Itoa(*e.ro))
		}
		if e.value != nil {
			m["value"] = json.Number(strconv.Itoa(*e.value))
		}
		out = append(out, m)
	}
	return out
}

func ocCandidateList(workingDir, home string, exists func(string) bool, added []ocExtraEntry) ([]ocCandidate, error) {
	work := ocNormalDir(ocPathResolve(workingDir))
	if home == "" {
		home = ocHomeFallback()
	}
	homeDir := ocNormalDir(ocPathResolve(home))
	check := exists
	if check == nil {
		check = ocIsExistingDir
	}
	list, err := ocExtrasList(homeDir, added)
	if err != nil {
		return nil, err
	}
	out := []ocCandidate{}
	for _, m := range list {
		if !check(m.src) {
			continue
		}
		if m.src == work {
			continue
		}
		label := m.src
		if strings.HasPrefix(label, homeDir+"/") {
			label = "~" + label[len(homeDir):]
		}
		out = append(out, ocCandidate{Path: m.src, Label: label, Ro: m.ro, Value: m.value})
	}
	return out, nil
}

type ocMountSelection struct {
	ordered  []containerMount
	selected []containerMount
}

func ocSelectExtraMounts(home string, added []ocExtraEntry, selected []string, selectedProvided bool, work string) (ocMountSelection, error) {
	homeDir := ocNormalDir(ocPathResolve(home))
	workRaw := ocPathResolve(work)
	workDir := ocNormalDir(workRaw)
	if ocIsExistingDir(workRaw) {
		if real, err := filepath.EvalSymlinks(workRaw); err == nil {
			workDir = ocNormalDir(real)
		}
	}
	all, err := ocExtrasList(homeDir, added)
	if err != nil {
		return ocMountSelection{}, err
	}
	existing := []ocMountSpec{}
	for _, m := range all {
		if !ocIsExistingDir(m.src) {
			continue
		}
		if m.src == workDir {
			continue
		}
		existing = append(existing, m)
	}
	var ordered []ocMountSpec
	if selectedProvided {
		wanted := map[string]ocMountSpec{}
		for _, p := range selected {
			canon, _, err := ocCanonicalizeHostPath(p, "--selected", homeDir, ocCanonOpts{kind: "dir"})
			if err != nil {
				return ocMountSelection{}, err
			}
			if canon == workDir {
				return ocMountSelection{}, ocNewErrCode("--selected refuses the workspace directory: "+canon, 2, "refused")
			}
			var known *ocMountSpec
			for i := range existing {
				if existing[i].src == canon {
					known = &existing[i]
					break
				}
			}
			if known == nil {
				overlap := ocIsPathInside(canon, workDir) || ocIsPathInside(workDir, canon)
				if !overlap {
					for _, m := range existing {
						if ocIsPathInside(canon, m.src) || ocIsPathInside(m.src, canon) {
							overlap = true
							break
						}
					}
				}
				word := "is not"
				if overlap {
					word = "overlaps"
				}
				return ocMountSelection{}, ocNewErrCode("--selected path "+word+" a known Trich candidate: "+p+
					" (resolved "+canon+"); only builtins and code.mounts.extra candidates may be selected", 2, "refused")
			}
			wanted[canon] = *known
		}
		for _, m := range existing {
			if _, ok := wanted[m.src]; ok {
				ordered = append(ordered, m)
			}
		}
	} else {
		for _, m := range existing {
			if m.value == 1 {
				ordered = append(ordered, m)
			}
		}
	}
	deduped := []containerMount{}
	seen := map[string]bool{}
	for _, m := range ordered {
		if seen[m.src] {
			continue
		}
		seen[m.src] = true
		deduped = append(deduped, containerMount{Path: m.src, Ro: m.ro})
	}
	sorted := append([]containerMount(nil), deduped...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	return ocMountSelection{ordered: deduped, selected: sorted}, nil
}

func ocMountsCanon(list []containerMount) string {
	arr := make([]containerMount, 0, len(list))
	for _, m := range list {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		arr = append(arr, containerMount{Path: m.Path, Ro: ro})
	}
	sort.Slice(arr, func(i, j int) bool { return arr[i].Path < arr[j].Path })
	data := ocJSONString(arr)
	return data
}

func ocJSONString(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

func ocJSONPretty(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

func ocValidateContainerDestPath(dest, label string) (string, error) {
	if dest == "" {
		return "", ocNewErr(label+": mount destination must be a non-empty string", 2)
	}
	if ocUnsafePathRe.MatchString(dest) {
		return "", ocNewErr(label+": mount destination contains unsafe characters: "+dest, 2)
	}
	if !strings.HasPrefix(dest, "/") {
		return "", ocNewErr(label+": mount destination must be absolute: "+dest, 2)
	}
	for _, seg := range strings.Split(dest, "/") {
		if seg == ".." {
			return "", ocNewErr(label+`: mount destination must not contain "..": `+dest, 2)
		}
	}
	p := ocNormalDir(filepath.Clean(dest))
	if p == "/" {
		return "", ocNewErr(label+": mount destination cannot be the filesystem root", 2)
	}
	return p, nil
}

func ocValidateMountEntries(entries []ocMountEntry) ([]ocMountEntry, error) {
	out := []ocMountEntry{}
	seenSrc := map[string]bool{}
	for _, e := range entries {
		label := e.label
		if label == "" {
			label = "mount"
		}
		rawDest := e.dest
		if rawDest == "" {
			rawDest = e.src
		}
		dest, err := ocValidateContainerDestPath(rawDest, label)
		if err != nil {
			return nil, err
		}
		if e.src == "" {
			return nil, ocNewErr(label+": mount source must be a non-empty string", 2)
		}
		src, err := ocValidatePathSyntax(e.src, label, "/")
		if err != nil {
			return nil, err
		}
		st, err := ocAssertNoSymlinkComponents(src, label)
		if err != nil {
			return nil, err
		}
		if st != nil {
			if e.kind == "dir" && !st.IsDir() {
				return nil, ocNewErr(label+": not a directory: "+src, 2)
			}
			if e.kind == "file" && !st.Mode().IsRegular() {
				return nil, ocNewErr(label+": not a regular file: "+src, 2)
			}
		}
		if seenSrc[src] {
			return nil, ocNewErr("duplicate mount source "+src+"; refusing duplicate mounts", 2)
		}
		seenSrc[src] = true
		ro := 0
		if e.ro != 0 {
			ro = 1
		}
		out = append(out, ocMountEntry{src: src, dest: dest, ro: ro, label: label, kind: e.kind})
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[i].dest == out[j].dest {
				return nil, ocNewErr("duplicate mount destination "+out[i].dest+"; refusing container-breaking mounts", 2)
			}
		}
	}
	return out, nil
}

func ocMountArgFor(m ocMountEntry) (string, error) {
	src, err := ocValidatePathSyntax(m.src, "mount source", "/")
	if err != nil {
		return "", err
	}
	st, err := ocAssertNoSymlinkComponents(src, "mount source")
	if err != nil {
		return "", err
	}
	if st != nil && !st.IsDir() && !st.Mode().IsRegular() {
		return "", ocNewErr("mount source is not a regular file or directory: "+src, 2)
	}
	rawDest := m.dest
	if rawDest == "" {
		rawDest = m.src
	}
	dest, err := ocValidateContainerDestPath(rawDest, "mount destination")
	if err != nil {
		return "", err
	}
	if m.ro != 0 {
		return src + ":" + dest + ":ro", nil
	}
	return src + ":" + dest, nil
}

func ocBuildBufferMountList(o ocBufferRunSpec) ([]ocMountEntry, error) {
	baseHome := o.home
	if baseHome == "" {
		baseHome = ocHomeFallback()
	}
	home, _, err := ocCanonicalizeHostPath(baseHome, "--home", ocHomeFallback(), ocCanonOpts{kind: "dir"})
	if err != nil {
		return nil, err
	}
	work, _, err := ocCanonicalizeHostPath(o.work, "--cwd", home, ocCanonOpts{mustExist: true, kind: "dir"})
	if err != nil {
		return nil, err
	}
	dataDir, _, err := ocCanonicalizeHostPath(o.dataDir, "--data-dir", home, ocCanonOpts{kind: "dir"})
	if err != nil {
		return nil, err
	}
	authPath, _, err := ocCanonicalizeHostPath(o.authPath, "--auth-path", home, ocCanonOpts{kind: "file"})
	if err != nil {
		return nil, err
	}
	list := []ocMountEntry{{src: work, dest: work, label: "workspace", kind: "dir"}}
	selectedSeen := map[string]bool{}
	for _, m := range o.selectedMounts {
		info, _, err := ocCanonicalizeHostPath(m.Path, "selected mount", home, ocCanonOpts{mustExist: true, kind: "dir"})
		if err != nil {
			return nil, err
		}
		if selectedSeen[info] {
			continue
		}
		selectedSeen[info] = true
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		list = append(list, ocMountEntry{src: info, dest: info, ro: ro, label: "selected", kind: "dir"})
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(home, ".gitignore"), ".gitignore mount", home, "file"); err != nil {
		return nil, err
	} else if ok {
		list = append(list, ocMountEntry{src: p, dest: ocContainerHome + "/.gitignore", ro: 1, label: "gitignore", kind: "file"})
	}
	list = append(list, ocMountEntry{src: dataDir, dest: ocContainerDataDir, label: "data", kind: "dir"})
	list = append(list, ocMountEntry{src: authPath, dest: ocContainerAuthPath, ro: 1, label: "auth", kind: "file"})
	if o.worktreeDir != "" {
		wt, _, err := ocCanonicalizeHostPath(o.worktreeDir, "--worktree-dir", home, ocCanonOpts{kind: "dir"})
		if err != nil {
			return nil, err
		}
		list = append(list, ocMountEntry{src: wt, dest: wt, label: "worktree", kind: "dir"})
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(home, ".config", "opencode", "opencode.json"),
		"config mount", home, "file"); err != nil {
		return nil, err
	} else if ok {
		list = append(list, ocMountEntry{src: p, dest: ocContainerHome + "/.config/opencode/opencode.json", ro: 1, label: "config", kind: "file"})
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(work, "agents"), "agents mount", home, "dir"); err != nil {
		return nil, err
	} else if ok {
		list = append(list, ocMountEntry{src: p, dest: ocContainerHome + "/.config/opencode/agent", ro: 1, label: "agents", kind: "dir"})
	}
	return ocValidateMountEntries(list)
}

func ocBuildBufferMountArgs(o ocBufferRunSpec) ([]string, error) {
	list, err := ocBuildBufferMountList(o)
	if err != nil {
		return nil, err
	}
	args := []string{}
	for _, m := range list {
		arg, err := ocMountArgFor(m)
		if err != nil {
			return nil, err
		}
		args = append(args, "-v", arg)
	}
	return args, nil
}

func ocContainerLimitArgs() []string {
	memory := os.Getenv("TRICH_CODE_MEMORY")
	if memory == "" {
		memory = ocDefaultContainerMemory
	}
	swap := os.Getenv("TRICH_CODE_SWAP")
	if swap == "" {
		swap = memory
	}
	pids := os.Getenv("TRICH_CODE_PIDS")
	if pids == "" {
		pids = ocDefaultContainerPids
	}
	return []string{"--memory", memory, "--memory-swap", swap, "--pids-limit", pids}
}

func ocRefNameFor(home, src string) string {
	rel := src
	if strings.HasPrefix(src, home+"/") {
		rel = src[len(home)+1:]
	}
	return strings.ReplaceAll(rel, "/", "-")
}

func ocConfigMap(work, worktreeDir, home string, selected []containerMount) map[string]any {
	refs := map[string]any{
		"workspace": map[string]any{
			"path":        work,
			"description": "Writable workspace directory mounted into the agent container for this session.",
		},
		"worktrees": map[string]any{
			"path":        worktreeDir,
			"description": "Writable worktree root mounted into the agent container for this session.",
		},
	}
	for _, m := range selected {
		key := ocRefNameFor(home, m.Path)
		if _, exists := refs[key]; !exists {
			desc := "Writable directory mounted into the agent container for this session."
			if m.Ro != 0 {
				desc = "Read-only directory mounted into the agent container for this session."
			}
			refs[key] = map[string]any{"path": m.Path, "description": desc}
		}
	}
	return map[string]any{
		"websearch":  map[string]any{"provider": "exa"},
		"references": refs,
		"permission": map[string]any{
			"external_directory": "allow",
			"websearch":          "allow",
			"read":               map[string]any{ocContainerAuthPath: "deny"},
			"edit":               map[string]any{ocContainerAuthPath: "deny"},
			"bash": map[string]any{
				"docker *":         "deny",
				"podman *":         "deny",
				"docker-compose *": "deny",
				"nerdctl *":        "deny",
			},
		},
		"providers": map[string]any{
			"goat":       map[string]any{"settings": map[string]any{"headerTimeout": 60000, "chunkTimeout": 60000}},
			"ollama":     map[string]any{"settings": map[string]any{"headerTimeout": 60000}},
			"openrouter": map[string]any{"settings": map[string]any{"headerTimeout": 60000}},
			"deepinfra":  map[string]any{"settings": map[string]any{"headerTimeout": 60000}},
			"synthetic":  map[string]any{"settings": map[string]any{"headerTimeout": 60000}},
		},
	}
}

func ocBuildBufferConfig(o ocBufferRunSpec) map[string]any {
	home := ocNormalDir(ocPathResolve(o.home))
	work := ocNormalDir(ocPathResolve(o.work))
	return ocConfigMap(work, o.worktreeDir, home, o.selectedMounts)
}

func ocBuildConfig(work, worktreeDir string) map[string]any {
	return ocConfigMap(work, worktreeDir, "", nil)
}

type ocBuildRunStruct struct {
	name         string
	image        string
	rhash        string
	context      string
	work         string
	worktreeDir  string
	dataDir      string
	authPath     string
	home         string
	bufferID     string
	workspaceID  string
	port         *int
	selected     []containerMount
	config       map[string]any
	tz           string
	opencodeBin  string
	extraMounts  []ocMountEntry
	authSource   string
	runtimeKind  string
	opencodeBinG string
}

func ocBuildBufferRunArgs(o ocBuildRunStruct) ([]string, error) {
	portStr := ""
	if o.port != nil {
		portStr = strconv.Itoa(*o.port)
	}
	args := []string{
		"run", "-d", "--rm", "--name", o.name,
		"-p", "127.0.0.1:" + portStr + ":" + strconv.Itoa(ocContainerPort),
		"--label", "trich.code=1",
		"--label", "trich.pid=" + strconv.Itoa(os.Getpid()),
		"--label", "trich.opencode=1",
		"--label", "trich.component=opencode",
		"--label", "trich.runtime=" + o.rhash,
		"--label", "trich.context=" + o.context,
		"--label", "trich.work=" + o.work,
		"--label", "trich.buffer=" + o.bufferID,
		"--label", "trich.workspace=" + o.workspaceID,
	}
	args = append(args, ocContainerLimitArgs()...)
	mountArgs, err := ocBuildBufferMountArgs(ocBufferRunSpec{
		home: o.home, work: o.work, dataDir: o.dataDir, authPath: o.authPath,
		worktreeDir: o.worktreeDir, selectedMounts: o.selected,
	})
	if err != nil {
		return nil, err
	}
	args = append(args, mountArgs...)
	args = append(args,
		"-e", "BRED_WORKTREE_ROOT="+o.worktreeDir,
		"-e", "BRED_WORKSPACE="+o.workspaceID,
		"-e", "TRICH_BUFFER_ID="+o.bufferID,
		"-e", "EXA_API_KEY",
		"-e", "OPENCODE_WEBSEARCH_PROVIDER="+ocEnvOr("OPENCODE_WEBSEARCH_PROVIDER", "exa"),
		"-e", "OPENCODE_ENABLE_EXA="+ocEnvOr("OPENCODE_ENABLE_EXA", "true"),
		"-e", "OPENCODE_LOG_LEVEL="+ocEnvOr("OPENCODE_LOG_LEVEL", "DEBUG"),
		"-e", "OPENCODE_PASSWORD",
		"-e", "OPENCODE_CONFIG_CONTENT="+ocJSONString(o.config),
	)
	if o.tz != "" {
		args = append(args, "-e", "TZ="+o.tz)
	}
	if o.opencodeBin != "" {
		args = append(args, "--init", "--entrypoint", o.opencodeBin)
	}
	args = append(args, o.image, "serve", "--hostname=0.0.0.0", "--port="+strconv.Itoa(ocContainerPort))
	return args, nil
}

type ocBufferRunSpec struct {
	home           string
	work           string
	worktreeDir    string
	dataDir        string
	authPath       string
	selectedMounts []containerMount
}

func ocBuildRunArgs(o ocBuildRunStruct) ([]string, error) {
	portStr := ""
	if o.port != nil {
		portStr = strconv.Itoa(*o.port)
	}
	args := []string{
		"run", "-d", "--rm", "--name", o.name,
		"-p", "127.0.0.1:" + portStr + ":" + strconv.Itoa(ocContainerPort),
		"--label", "trich.code=1",
		"--label", "trich.pid=" + strconv.Itoa(os.Getpid()),
		"--label", "trich.opencode=1",
		"--label", "trich.component=opencode",
		"--label", "trich.runtime=" + o.rhash,
		"--label", "trich.context=" + o.context,
		"--label", "trich.work=" + o.work,
	}
	args = append(args, ocContainerLimitArgs()...)
	entries := []ocMountEntry{
		{src: o.work, dest: o.work, label: "workspace", kind: "dir"},
		{src: o.worktreeDir, dest: o.worktreeDir, label: "worktree", kind: "dir"},
		{src: o.dataDir, dest: ocContainerDataDir, label: "data", kind: "dir"},
		{src: o.authSource, dest: ocContainerAuthPath, ro: 1, label: "auth", kind: "file"},
	}
	entries = append(entries, o.extraMounts...)
	validated, err := ocValidateMountEntries(entries)
	if err != nil {
		return nil, err
	}
	for _, m := range validated {
		arg, err := ocMountArgFor(m)
		if err != nil {
			return nil, err
		}
		args = append(args, "-v", arg)
	}
	args = append(args,
		"-e", "BRED_WORKTREE_ROOT="+o.worktreeDir,
		"-e", "BRED_WORKSPACE="+o.context,
		"-e", "EXA_API_KEY",
		"-e", "OPENCODE_WEBSEARCH_PROVIDER="+ocEnvOr("OPENCODE_WEBSEARCH_PROVIDER", "exa"),
		"-e", "OPENCODE_ENABLE_EXA="+ocEnvOr("OPENCODE_ENABLE_EXA", "true"),
		"-e", "OPENCODE_LOG_LEVEL="+ocEnvOr("OPENCODE_LOG_LEVEL", "DEBUG"),
		"-e", "OPENCODE_PASSWORD",
		"-e", "OPENCODE_CONFIG_CONTENT="+ocJSONString(o.config),
	)
	if o.tz != "" {
		args = append(args, "-e", "TZ="+o.tz)
	}
	if o.opencodeBin != "" {
		args = append(args, "--init", "--entrypoint", o.opencodeBin)
	}
	args = append(args, o.image, "serve", "--hostname=0.0.0.0", "--port="+strconv.Itoa(ocContainerPort))
	return args, nil
}

func ocBase64URL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}
