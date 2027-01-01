package contextscli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

// Go port of bin/trich-contexts.mjs. The Node module remains the parity
// reference/oracle; this CLI performs the same read-only, bounded, symlink-safe
// host inventory and never reads or prints credential file contents.

const (
	contextsSchema              = "trich-contexts/v1"
	contextsMarkerSock          = "context.sock"
	contextsProfileConfigFile   = "profile-config.json"
	contextsMountsExtraFile     = "opencode-mounts-extra.json"
	contextsProfileConfigSchema = "trich-init/v1"
	contextsContainerAuthPath   = "/home/matt/.local/share/opencode/auth.json"
	contextsMaxDepth            = 3
	contextsMaxEntries          = 4096
	contextsMaxArgvBytes        = 64 * 1024
	contextsMaxPidBytes         = 64
	contextsMaxMetadataBytes    = 64 * 1024
	contextsMaxManagedBytes     = 1024 * 1024
	contextsMaxBuffers          = 256
	contextsMaxMounts           = 256
	contextsMaxManagedIssues    = 8
	contextsSocketTimeoutMs     = 250
)

var (
	contextsMarkers         = []string{"context.sock", "service.pid", "service.argv", "restore.json", "service.log"}
	contextsArtifacts       = []string{"context.sock", "service.pid", "service.argv", "restore.json", "service.log", "token"}
	contextsManaged         = []string{contextsProfileConfigFile, contextsMountsExtraFile}
	contextsProfileNameRe   = regexp.MustCompile(`^[A-Z][a-z]+$`)
	contextsBufferIDRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	contextsContainerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	contextsContainerIDRe   = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
	contextsBufferSchemaRe  = regexp.MustCompile(`^trich-opencode-buffer/v[0-9]+$`)
	contextsPidRe           = regexp.MustCompile(`^[0-9]+$`)
	contextsURLRe           = regexp.MustCompile(`^http://127\.0\.0\.1:([0-9]+)$`)
	contextsBadSchemeRe     = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*://)[^/?#]*@`)
	contextsBadProtoRe      = regexp.MustCompile(`^(//)[^/?#]*@`)
)

type contextsCLIError struct {
	message string
	code    int
}

func (e *contextsCLIError) Error() string { return e.message }

func contextsErr(message string, code int) error {
	return &contextsCLIError{message: message, code: code}
}

type contextsOpts struct {
	roots   []string
	runtime *string
	live    bool
	json    bool
	help    bool
}

func contextsUsage(defaultScanRoot string) string {
	return `usage: trich-contexts [options]

Read-only inventory of trich context/runtime directories. Never starts,
stops, or signals anything, and never reads or prints token, password, or auth
file contents. Per-runtime managed files RUNTIME/` + contextsProfileConfigFile + ` and
RUNTIME/` + contextsMountsExtraFile + ` are inspected with bounded metadata-only reads:
presence/mode/owner/symlink/unsafe flags plus safe counts (profile name and
init/effective counts; mount count/valid/disabled/read-only). Option, mount
entry, and credential values are never read into output. Per-runtime opencode
metadata under RUNTIME/opencode (per-buffer buffers/<id>/server.json and legacy
server.json) is inspected with bounded safe reads; malformed entries are
reported invalid without failing the scan. Additive opencode summary fields
report sanitized mount counts and privacy flags (selected mounts, read-only
counts, auth mount ro/deny only when present in metadata, bounded container
names/ids). URLs with credentials or non-loopback hosts are omitted.

options:
  --root DIR       scan root (repeatable; default: ` + defaultScanRoot + `)
  --runtime DIR    inspect one runtime directory instead of scanning roots
  --live           show only live runtimes
  --json           print stable JSON (schema ` + contextsSchema + `; additive profileConfig,
                   mountsConfig, and opencode mount/privacy summary fields)
  --help, -h       show this help

--root and --runtime are mutually exclusive. A nonexistent root is an empty
successful scan (exit 0). Exit codes: 0 scan succeeded (even empty), 1 fatal
path error, 2 invalid arguments.
`
}

func resolveFrom(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if base == "" {
		if cwd, err := os.Getwd(); err == nil {
			base = cwd
		} else {
			base = "."
		}
	}
	return filepath.Clean(filepath.Join(base, p))
}

func contextsDefaultRoot(env map[string]string) string {
	if env != nil {
		if v := env["TRICH_CONTEXTS_ROOT"]; v != "" {
			if filepath.IsAbs(v) {
				return filepath.Clean(v)
			}
			if cwd, err := os.Getwd(); err == nil {
				return filepath.Clean(filepath.Join(cwd, v))
			}
			return filepath.Clean(v)
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == ".build" {
			parent := filepath.Dir(dir)
			if filepath.Base(parent) == "logic-go" {
				return filepath.Dir(parent)
			}
		}
		if filepath.Base(dir) == "bin" {
			return filepath.Dir(dir)
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

func contextsEnvMap(environ []string) map[string]string {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if idx := strings.IndexByte(kv, '='); idx >= 0 {
			env[kv[:idx]] = kv[idx+1:]
		}
	}
	return env
}

// ---- Stat helpers ----

type contextsStat struct {
	fi os.FileInfo
	st *syscall.Stat_t
}

func lstatInfo(path string) (*contextsStat, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	return &contextsStat{fi: fi, st: st}, nil
}

func lstatSafe(path string) (*contextsStat, error) {
	st, err := lstatInfo(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return nil, nil
		}
		return nil, err
	}
	return st, nil
}

func (s *contextsStat) isFile() bool    { return s.fi.Mode().IsRegular() }
func (s *contextsStat) isDir() bool     { return s.fi.IsDir() }
func (s *contextsStat) isSymlink() bool { return s.fi.Mode()&os.ModeSymlink != 0 }
func (s *contextsStat) isSocket() bool  { return s.fi.Mode()&os.ModeSocket != 0 }
func (s *contextsStat) size() int64     { return s.fi.Size() }
func (s *contextsStat) mtimeMs() int64  { return s.fi.ModTime().UnixNano() / int64(time.Millisecond) }

func (s *contextsStat) uid() int {
	if s.st != nil {
		return int(s.st.Uid)
	}
	return 0
}

func (s *contextsStat) rawMode() uint32 {
	if s.st != nil {
		return uint32(s.st.Mode)
	}
	return uint32(s.fi.Mode().Perm())
}

func (s *contextsStat) dev() uint64 {
	if s.st != nil {
		return uint64(s.st.Dev)
	}
	return 0
}

func (s *contextsStat) ino() uint64 {
	if s.st != nil {
		return s.st.Ino
	}
	return 0
}

func modeString(st *contextsStat) string {
	return fmt.Sprintf("%04o", st.rawMode()&0o7777)
}

func mtimeString(st *contextsStat) string {
	return time.UnixMilli(st.mtimeMs()).UTC().Format("2006-01-02T15:04:05.000Z")
}

func errnoName(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return ""
	}
	switch errno {
	case syscall.EPERM:
		return "EPERM"
	case syscall.ENOENT:
		return "ENOENT"
	case syscall.EIO:
		return "EIO"
	case syscall.ENXIO:
		return "ENXIO"
	case syscall.EBADF:
		return "EBADF"
	case syscall.EAGAIN:
		return "EAGAIN"
	case syscall.ENOMEM:
		return "ENOMEM"
	case syscall.EACCES:
		return "EACCES"
	case syscall.EFAULT:
		return "EFAULT"
	case syscall.EBUSY:
		return "EBUSY"
	case syscall.EEXIST:
		return "EEXIST"
	case syscall.ENODEV:
		return "ENODEV"
	case syscall.ENOTDIR:
		return "ENOTDIR"
	case syscall.EISDIR:
		return "EISDIR"
	case syscall.EINVAL:
		return "EINVAL"
	case syscall.ENFILE:
		return "ENFILE"
	case syscall.EMFILE:
		return "EMFILE"
	case syscall.ENOSPC:
		return "ENOSPC"
	case syscall.EROFS:
		return "EROFS"
	case syscall.ENAMETOOLONG:
		return "ENAMETOOLONG"
	case syscall.ENOTEMPTY:
		return "ENOTEMPTY"
	case syscall.ELOOP:
		return "ELOOP"
	case syscall.EOVERFLOW:
		return "EOVERFLOW"
	}
	return ""
}

func errCodeOrMessage(err error) string {
	if err == nil {
		return "error"
	}
	if code := errnoName(err); code != "" {
		return code
	}
	return err.Error()
}

func safeErrCode(err error) string {
	code := errnoName(err)
	if code != "" {
		return code
	}
	return "error"
}

func euid() int { return os.Geteuid() }

// ---- JSON model (field order mirrors the Node object insertion order) ----

type contextsFileMeta struct {
	Path    string  `json:"path"`
	Exists  bool    `json:"exists"`
	Regular bool    `json:"regular"`
	Bytes   *int64  `json:"bytes"`
	Mtime   *string `json:"mtime"`
	Mode    *string `json:"mode"`
}

type contextsTokenMeta struct {
	Path    string  `json:"path"`
	Exists  bool    `json:"exists"`
	Regular bool    `json:"regular"`
	Mode    *string `json:"mode"`
}

type contextsProfileCounts struct {
	Options  int `json:"options"`
	Commands int `json:"commands"`
	Bindings int `json:"bindings"`
	Places   int `json:"places"`
	Roots    int `json:"roots"`
	Warnings int `json:"warnings"`
}

type contextsManagedProfileConfig struct {
	Path    string                 `json:"path"`
	Exists  bool                   `json:"exists"`
	Regular bool                   `json:"regular"`
	Bytes   *int64                 `json:"bytes"`
	Mtime   *string                `json:"mtime"`
	Mode    *string                `json:"mode"`
	Owned   bool                   `json:"owned"`
	Symlink bool                   `json:"symlink"`
	Unsafe  bool                   `json:"unsafe"`
	State   string                 `json:"state"`
	Issues  []string               `json:"issues"`
	Schema  *string                `json:"schema"`
	Profile *string                `json:"profile"`
	Counts  *contextsProfileCounts `json:"counts"`
}

type contextsManagedMountsConfig struct {
	Path     string   `json:"path"`
	Exists   bool     `json:"exists"`
	Regular  bool     `json:"regular"`
	Bytes    *int64   `json:"bytes"`
	Mtime    *string  `json:"mtime"`
	Mode     *string  `json:"mode"`
	Owned    bool     `json:"owned"`
	Symlink  bool     `json:"symlink"`
	Unsafe   bool     `json:"unsafe"`
	State    string   `json:"state"`
	Issues   []string `json:"issues"`
	Count    *int     `json:"count"`
	Valid    *int     `json:"valid"`
	Invalid  *int     `json:"invalid"`
	Disabled *int     `json:"disabled"`
	ReadOnly *int     `json:"readOnly"`
}

type contextsMount struct {
	Path string `json:"path"`
	Ro   int    `json:"ro"`
}

type contextsPrivacy struct {
	SelectedMounts       int   `json:"selected_mounts"`
	Mounts               int   `json:"mounts"`
	ReadOnlyMounts       int   `json:"read_only_mounts"`
	WritableMounts       int   `json:"writable_mounts"`
	AuthPathPresent      bool  `json:"auth_path_present"`
	AuthMountRo          *bool `json:"auth_mount_ro"`
	AuthMountDeny        *bool `json:"auth_mount_deny"`
	ContainerNameBounded bool  `json:"container_name_bounded"`
	ContainerIDBounded   bool  `json:"container_id_bounded"`
}

type contextsPrivacySummary struct {
	AuthPathPresent      int `json:"auth_path_present"`
	AuthMountRo          int `json:"auth_mount_ro"`
	AuthMountRoFalse     int `json:"auth_mount_ro_false"`
	AuthMountRoUnknown   int `json:"auth_mount_ro_unknown"`
	AuthMountDeny        int `json:"auth_mount_deny"`
	AuthMountDenyFalse   int `json:"auth_mount_deny_false"`
	AuthMountDenyUnknown int `json:"auth_mount_deny_unknown"`
	ContainerNames       int `json:"container_names"`
	ContainerIDs         int `json:"container_ids"`
}

type contextsMountSummary struct {
	Selected int `json:"selected"`
	Total    int `json:"total"`
	ReadOnly int `json:"read_only"`
	Writable int `json:"writable"`
}

type contextsOpencodeSummary struct {
	Buffers int                    `json:"buffers"`
	Valid   int                    `json:"valid"`
	Invalid int                    `json:"invalid"`
	Legacy  int                    `json:"legacy"`
	Mounts  contextsMountSummary   `json:"mounts"`
	Privacy contextsPrivacySummary `json:"privacy"`
}

type contextsBuffersDir struct {
	Path      string  `json:"path"`
	Exists    bool    `json:"exists"`
	Regular   bool    `json:"regular"`
	Mode      *string `json:"mode"`
	Owned     bool    `json:"owned"`
	Truncated bool    `json:"truncated"`
}

type contextsServerView struct {
	Path         string   `json:"path"`
	Exists       bool     `json:"exists"`
	Regular      bool     `json:"regular"`
	Bytes        *int64   `json:"bytes"`
	Mtime        *string  `json:"mtime"`
	Mode         *string  `json:"mode"`
	Owned        bool     `json:"owned"`
	Valid        bool     `json:"valid"`
	Schema       *string  `json:"schema"`
	URL          *string  `json:"url"`
	Port         *int     `json:"port"`
	Pid          *float64 `json:"pid"`
	Container    *string  `json:"container"`
	ContainerID  *string  `json:"container_id"`
	Runtime      *string  `json:"runtime"`
	Context      *string  `json:"context"`
	Work         *string  `json:"work"`
	Worktree     *string  `json:"worktree"`
	WorktreeDir  *string  `json:"worktree_dir"`
	DataDir      *string  `json:"data_dir"`
	AuthPath     *string  `json:"auth_path"`
	Home         *string  `json:"home"`
	Image        *string  `json:"image"`
	Version      *string  `json:"version"`
	BufferID     *string  `json:"buffer_id"`
	WorkspaceID  *string  `json:"workspace_id"`
	PasswordFile *string  `json:"password_file"`
}

type contextsLegacy struct {
	Path           string             `json:"path"`
	Valid          bool               `json:"valid"`
	InvalidReasons []string           `json:"invalidReasons"`
	Server         contextsServerView `json:"server"`
	Mounts         []contextsMount    `json:"mounts"`
	SelectedMounts []string           `json:"selected_mounts"`
	Privacy        contextsPrivacy    `json:"privacy"`
}

type contextsBufferEntry struct {
	BufferID       string             `json:"buffer_id"`
	WorkspaceID    *string            `json:"workspace_id"`
	Context        *string            `json:"context"`
	Path           string             `json:"path"`
	Valid          bool               `json:"valid"`
	Server         contextsServerView `json:"server"`
	Mounts         []contextsMount    `json:"mounts"`
	SelectedMounts []string           `json:"selected_mounts"`
	Privacy        contextsPrivacy    `json:"privacy"`
	InvalidReasons []string           `json:"invalidReasons"`
}

type contextsOpencode struct {
	Path           string                  `json:"path"`
	Exists         bool                    `json:"exists"`
	Regular        bool                    `json:"regular"`
	Mode           *string                 `json:"mode"`
	Owned          bool                    `json:"owned"`
	Valid          bool                    `json:"valid"`
	InvalidReasons []string                `json:"invalidReasons"`
	BuffersDir     contextsBuffersDir      `json:"buffersDir"`
	Buffers        []contextsBufferEntry   `json:"buffers"`
	Legacy         *contextsLegacy         `json:"legacy"`
	Summary        contextsOpencodeSummary `json:"summary"`
}

type contextsRuntime struct {
	Path             string                       `json:"path"`
	State            string                       `json:"state"`
	InvalidReasons   []string                     `json:"invalidReasons"`
	Pid              *int                         `json:"pid"`
	PidVerified      bool                         `json:"pidVerified"`
	PidNote          string                       `json:"pidNote"`
	Work             *string                      `json:"work"`
	ContextID        *string                      `json:"contextId"`
	Restore          contextsFileMeta             `json:"restore"`
	Log              contextsFileMeta             `json:"log"`
	Token            contextsTokenMeta            `json:"token"`
	Adapter          string                       `json:"adapter"`
	OpencodeURL      *string                      `json:"opencodeUrl"`
	OpencodeTokenEnv *string                      `json:"opencodeTokenEnv"`
	Fixture          *string                      `json:"fixture"`
	ProfileConfig    contextsManagedProfileConfig `json:"profileConfig"`
	MountsConfig     contextsManagedMountsConfig  `json:"mountsConfig"`
	Opencode         contextsOpencode             `json:"opencode"`
}

type contextsResult struct {
	Schema   string            `json:"schema"`
	Mode     string            `json:"mode"`
	Roots    []string          `json:"roots"`
	LiveOnly bool              `json:"liveOnly"`
	Runtimes []contextsRuntime `json:"runtimes"`
}

func contextsStringPtr(s string) *string { return &s }
func contextsIntPtr(n int) *int          { return &n }
func contextsInt64Ptr(n int64) *int64    { return &n }
func contextsBoolPtr(b bool) *bool       { return &b }

func emptyMeta(path string) contextsFileMeta {
	return contextsFileMeta{Path: path}
}

func metaFromStat(path string, st *contextsStat) contextsFileMeta {
	if st == nil {
		return emptyMeta(path)
	}
	bytes := st.size()
	mtime := mtimeString(st)
	mode := modeString(st)
	return contextsFileMeta{
		Path: path, Exists: true, Regular: st.isFile(),
		Bytes: &bytes, Mtime: &mtime, Mode: &mode,
	}
}

func tokenMetaFromStat(path string, st *contextsStat) contextsTokenMeta {
	if st == nil {
		return contextsTokenMeta{Path: path}
	}
	mode := modeString(st)
	return contextsTokenMeta{Path: path, Exists: true, Regular: st.isFile(), Mode: &mode}
}

func emptyProfileConfig(runtimePath string) contextsManagedProfileConfig {
	return contextsManagedProfileConfig{
		Path:   filepath.Join(runtimePath, contextsProfileConfigFile),
		State:  "absent",
		Issues: []string{},
	}
}

func emptyMountsConfig(runtimePath string) contextsManagedMountsConfig {
	return contextsManagedMountsConfig{
		Path:   filepath.Join(runtimePath, contextsMountsExtraFile),
		State:  "absent",
		Issues: []string{},
	}
}

func emptyPrivacy() contextsPrivacy {
	return contextsPrivacy{}
}

func emptyPrivacySummary() contextsPrivacySummary {
	return contextsPrivacySummary{}
}

func emptyOpencode(runtimePath string) contextsOpencode {
	dirPath := filepath.Join(runtimePath, "opencode")
	return contextsOpencode{
		Path:           dirPath,
		Valid:          true,
		InvalidReasons: []string{},
		BuffersDir: contextsBuffersDir{
			Path: filepath.Join(dirPath, "buffers"),
		},
		Buffers: []contextsBufferEntry{},
		Legacy:  nil,
		Summary: contextsOpencodeSummary{
			Mounts:  contextsMountSummary{},
			Privacy: emptyPrivacySummary(),
		},
	}
}

func emptyServerView(path string) contextsServerView {
	return contextsServerView{Path: path}
}

func baseRuntime(runtimePath string) contextsRuntime {
	return contextsRuntime{
		Path:           runtimePath,
		State:          "invalid",
		InvalidReasons: []string{},
		PidNote:        "absent",
		Restore:        emptyMeta(filepath.Join(runtimePath, "restore.json")),
		Log:            emptyMeta(filepath.Join(runtimePath, "service.log")),
		Token:          contextsTokenMeta{Path: filepath.Join(runtimePath, "token")},
		Adapter:        "none",
		ProfileConfig:  emptyProfileConfig(runtimePath),
		MountsConfig:   emptyMountsConfig(runtimePath),
		Opencode:       emptyOpencode(runtimePath),
	}
}

func invalidCandidate(path, kind string) contextsRuntime {
	result := baseRuntime(path)
	switch kind {
	case "symlink":
		result.InvalidReasons = append(result.InvalidReasons, "symlink entry not followed")
	case "unowned":
		result.InvalidReasons = append(result.InvalidReasons, "directory is not owned by current user")
	default:
		result.InvalidReasons = append(result.InvalidReasons, "invalid runtime entry")
	}
	return result
}

// ---- Bounded file reads / JSON parsing ----

type contextsReadResult struct {
	ok     bool
	text   string
	reason string
	unsafe bool
}

func readRegularFileBounded(path string, maxBytes int64) contextsReadResult {
	st, err := lstatInfo(path)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return contextsReadResult{reason: "path is a symlink"}
		}
		return contextsReadResult{reason: "cannot read file safely (" + errCodeOrMessage(err) + ")"}
	}
	if st.isSymlink() || !st.isFile() {
		return contextsReadResult{reason: "path is not a regular file"}
	}
	if st.uid() != euid() {
		return contextsReadResult{reason: "file is not owned by current user"}
	}
	if st.size() > maxBytes {
		return contextsReadResult{reason: "file is too large (" + strconv.FormatInt(st.size(), 10) + " bytes)"}
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return contextsReadResult{reason: "path is a symlink"}
		}
		return contextsReadResult{reason: "cannot read file safely (" + errCodeOrMessage(err) + ")"}
	}
	defer syscall.Close(fd)
	var fst syscall.Stat_t
	if err := syscall.Fstat(fd, &fst); err != nil {
		return contextsReadResult{reason: "cannot read file safely (" + errCodeOrMessage(err) + ")"}
	}
	if fst.Mode&0o170000 != 0o100000 || int(fst.Uid) != euid() {
		return contextsReadResult{reason: "file changed or is not a regular owned file"}
	}
	if fst.Size > maxBytes {
		return contextsReadResult{reason: "file is too large (" + strconv.FormatInt(fst.Size, 10) + " bytes)"}
	}
	buf := make([]byte, fst.Size)
	total := 0
	for int64(total) < fst.Size {
		n, err := syscall.Read(fd, buf[total:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return contextsReadResult{reason: "cannot read file safely (" + errCodeOrMessage(err) + ")"}
		}
		if n <= 0 {
			break
		}
		total += n
	}
	return contextsReadResult{ok: true, text: string(buf[:total])}
}

type contextsArgvParse struct {
	ok     bool
	args   []string
	reason string
}

func parseArgvText(text string) contextsArgvParse {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 0 {
		return contextsArgvParse{reason: "empty argv file"}
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return contextsArgvParse{reason: "invalid JSON"}
	}
	arr, ok := parsed.([]any)
	if !ok {
		return contextsArgvParse{reason: "expected a JSON array of strings"}
	}
	args := make([]string, 0, len(arr))
	for _, v := range arr {
		s, ok := v.(string)
		if !ok {
			return contextsArgvParse{reason: "expected a JSON array of strings"}
		}
		args = append(args, s)
	}
	return contextsArgvParse{ok: true, args: args}
}

func findArgValue(args []string, flag string) *string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			v := args[i+1]
			return &v
		}
	}
	return nil
}

func readProcCmdline(pid int) []string {
	fd, err := syscall.Open("/proc/"+strconv.Itoa(pid)+"/cmdline", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer syscall.Close(fd)
	buf := make([]byte, 0, 4096)
	chunk := make([]byte, 1024)
	for len(buf) < contextsMaxArgvBytes {
		n, err := syscall.Read(fd, chunk)
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			break
		}
		buf = append(buf, chunk[:n]...)
	}
	if len(buf) == 0 {
		return nil
	}
	if len(buf) > contextsMaxArgvBytes {
		buf = buf[:contextsMaxArgvBytes]
	}
	raw := string(buf)
	rawParts := strings.Split(raw, "\x00")
	args := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if len(p) > 0 {
			args = append(args, p)
		}
	}
	return args
}

func procAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err != nil {
		if errors.Is(err, syscall.EPERM) {
			return true
		}
		return false
	}
	data, rerr := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if rerr == nil {
		text := string(data)
		closeIdx := strings.LastIndex(text, ")")
		if closeIdx >= 0 {
			rest := strings.TrimSpace(text[closeIdx+1:])
			fields := strings.Fields(rest)
			if len(fields) > 0 && (fields[0] == "Z" || fields[0] == "X") {
				return false
			}
		}
	}
	return true
}

type contextsPidVerify struct {
	ok   bool
	why  string
	args []string
}

func verifyServicePid(pid int, runtimePath, socketPath string) contextsPidVerify {
	if !procAlive(pid) {
		return contextsPidVerify{why: "process is not running"}
	}
	args := readProcCmdline(pid)
	if len(args) == 0 {
		return contextsPidVerify{why: "process has no readable cmdline"}
	}
	exe := filepath.Base(args[0])
	if exe != "trich-service" {
		return contextsPidVerify{why: "process is not trich-service (" + exe + ")"}
	}
	transport := findArgValue(args, "--service")
	if transport == nil || *transport == "" {
		transport = findArgValue(args, "--protocol")
	}
	if transport == nil || *transport != "socket" {
		return contextsPidVerify{why: "process is not a socket context service"}
	}
	rt := findArgValue(args, "--runtime-dir")
	sock := findArgValue(args, "--socket")
	cwd, _ := os.Getwd()
	matchRt := rt != nil && resolveFrom(cwd, *rt) == resolveFrom(cwd, runtimePath)
	matchSock := sock != nil && resolveFrom(cwd, *sock) == resolveFrom(cwd, socketPath)
	if !matchRt && !matchSock {
		return contextsPidVerify{why: "process runtime does not match " + runtimePath}
	}
	return contextsPidVerify{ok: true, args: args}
}

func connectable(socketPath string, timeoutMs int) bool {
	conn, err := net.DialTimeout("unix", socketPath, time.Duration(timeoutMs)*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func redactURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	text := *raw
	if len(text) == 0 {
		return contextsStringPtr(text)
	}
	u, err := url.Parse(text)
	if err == nil && u.Scheme != "" {
		if u.User != nil {
			username := u.User.Username()
			password, _ := u.User.Password()
			if username != "" || password != "" {
				u.User = url.User("redacted")
				out := u.String()
				return &out
			}
		}
		out := text
		return &out
	}
	out := contextsBadSchemeRe.ReplaceAllString(text, "${1}redacted@")
	out = contextsBadProtoRe.ReplaceAllString(out, "${1}redacted@")
	return &out
}

// ---- Managed files ----

func addManagedIssue(issues *[]string, message string) {
	if len(*issues) < contextsMaxManagedIssues {
		*issues = append(*issues, message)
	} else if len(*issues) == contextsMaxManagedIssues {
		*issues = append(*issues, "additional issues omitted")
	}
}

type contextsManagedMeta struct {
	ok bool
	st *contextsStat
}

func fillManagedBaseFromStat(base *contextsManagedBase, st *contextsStat) {
	base.Exists = true
	base.Regular = st.isFile()
	base.Bytes = contextsInt64Ptr(st.size())
	mtime := mtimeString(st)
	mode := modeString(st)
	base.Mtime = &mtime
	base.Mode = &mode
	base.Owned = st.uid() == euid()
	base.Symlink = st.isSymlink()
}

type contextsManagedBase struct {
	Path    string
	Exists  bool
	Regular bool
	Bytes   *int64
	Mtime   *string
	Mode    *string
	Owned   bool
	Symlink bool
	Unsafe  bool
	State   string
	Issues  *[]string
}

func inspectManagedMeta(runtimePath, name string, base *contextsManagedBase) contextsManagedMeta {
	st, err := lstatSafe(filepath.Join(runtimePath, name))
	if err != nil {
		base.State = "unavailable"
		base.Unsafe = true
		addManagedIssue(base.Issues, name+" is not accessible ("+safeErrCode(err)+")")
		return contextsManagedMeta{}
	}
	if st == nil {
		return contextsManagedMeta{}
	}
	fillManagedBaseFromStat(base, st)
	if base.Symlink {
		base.Unsafe = true
		base.State = "unsafe"
		addManagedIssue(base.Issues, name+" path is a symlink")
		return contextsManagedMeta{st: st}
	}
	if !base.Regular {
		base.Unsafe = true
		base.State = "unsafe"
		addManagedIssue(base.Issues, name+" is not a regular file")
		return contextsManagedMeta{st: st}
	}
	if !base.Owned {
		base.Unsafe = true
		base.State = "unsafe"
		addManagedIssue(base.Issues, name+" is not owned by current user")
		return contextsManagedMeta{st: st}
	}
	rawMode := st.rawMode()
	if rawMode&0o077 != 0 || rawMode&0o7000 != 0 {
		base.Unsafe = true
		base.State = "unsafe"
		addManagedIssue(base.Issues, name+" permissions are unsafe (got "+modeString(st)+")")
		return contextsManagedMeta{st: st}
	}
	if st.size() > contextsMaxManagedBytes {
		base.State = "invalid"
		addManagedIssue(base.Issues, name+" is too large ("+strconv.FormatInt(st.size(), 10)+" bytes)")
		return contextsManagedMeta{st: st}
	}
	return contextsManagedMeta{ok: true, st: st}
}

func readManagedJSONText(path string, expected *contextsStat) contextsReadResult {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return contextsReadResult{unsafe: true, reason: "path is a symlink"}
		}
		return contextsReadResult{reason: "cannot read file safely (" + safeErrCode(err) + ")"}
	}
	defer syscall.Close(fd)
	var fst syscall.Stat_t
	if err := syscall.Fstat(fd, &fst); err != nil {
		return contextsReadResult{reason: "cannot read file safely (" + safeErrCode(err) + ")"}
	}
	if fst.Mode&0o170000 != 0o100000 || int(fst.Uid) != euid() ||
		(expected.st != nil && (uint64(fst.Dev) != expected.dev() || fst.Ino != expected.ino())) ||
		fst.Mode&0o077 != 0 || fst.Mode&0o7000 != 0 ||
		fst.Size > contextsMaxManagedBytes {
		return contextsReadResult{unsafe: true, reason: "changed or unsafe while reading"}
	}
	buf := make([]byte, fst.Size)
	total := 0
	for int64(total) < fst.Size {
		n, rerr := syscall.Read(fd, buf[total:])
		if rerr == syscall.EINTR {
			continue
		}
		if rerr != nil {
			return contextsReadResult{reason: "cannot read file safely (" + safeErrCode(rerr) + ")"}
		}
		if n <= 0 {
			break
		}
		total += n
	}
	if int64(total) != fst.Size {
		return contextsReadResult{unsafe: true, reason: "short read"}
	}
	return contextsReadResult{ok: true, text: string(buf)}
}

func jsHasFinalLineTerminator(s string) (string, bool) {
	if len(s) == 0 {
		return s, false
	}
	rs := []rune(s)
	last := rs[len(rs)-1]
	if last == '\n' || last == '\r' || last == '\u2028' || last == '\u2029' {
		return string(rs[:len(rs)-1]), true
	}
	return s, false
}

func jsRegexTest(re *regexp.Regexp, s string) bool {
	if re.MatchString(s) {
		return true
	}
	if trimmed, ok := jsHasFinalLineTerminator(s); ok {
		return re.MatchString(trimmed)
	}
	return false
}

func jsRegexFind(re *regexp.Regexp, s string) []string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m
	}
	if trimmed, ok := jsHasFinalLineTerminator(s); ok {
		return re.FindStringSubmatch(trimmed)
	}
	return nil
}

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func inspectProfileConfig(runtimePath string) contextsManagedProfileConfig {
	out := emptyProfileConfig(runtimePath)
	base := &contextsManagedBase{
		Path: out.Path, State: out.State, Issues: &out.Issues,
	}
	meta := inspectManagedMeta(runtimePath, contextsProfileConfigFile, base)
	out.Exists = base.Exists
	out.Regular = base.Regular
	out.Bytes = base.Bytes
	out.Mtime = base.Mtime
	out.Mode = base.Mode
	out.Owned = base.Owned
	out.Symlink = base.Symlink
	out.Unsafe = base.Unsafe
	out.State = base.State
	if !meta.ok {
		return out
	}
	rd := readManagedJSONText(out.Path, meta.st)
	if !rd.ok {
		if rd.unsafe {
			out.State = "unsafe"
			out.Unsafe = true
		} else {
			out.State = "invalid"
		}
		addManagedIssue(&out.Issues, contextsProfileConfigFile+": "+rd.reason)
		return out
	}
	var raw any
	if err := json.Unmarshal([]byte(rd.text), &raw); err != nil {
		out.State = "corrupt"
		addManagedIssue(&out.Issues, contextsProfileConfigFile+" is not valid JSON")
		return out
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		out.State = "corrupt"
		addManagedIssue(&out.Issues, contextsProfileConfigFile+": expected a JSON object")
		return out
	}
	if schema, ok := obj["schema"].(string); !ok || schema != contextsProfileConfigSchema {
		out.State = "corrupt"
		addManagedIssue(&out.Issues, contextsProfileConfigFile+": schema is invalid")
		return out
	}
	options, ok := obj["options"].(map[string]any)
	if !ok {
		out.State = "corrupt"
		addManagedIssue(&out.Issues, contextsProfileConfigFile+": options are invalid")
		return out
	}
	for _, field := range []string{"commands", "bindings", "places", "roots", "warnings"} {
		if _, ok := obj[field].([]any); !ok {
			out.State = "corrupt"
			addManagedIssue(&out.Issues, contextsProfileConfigFile+": "+field+" are invalid")
			return out
		}
	}
	var profile *string
	if rawProfile, exists := obj["profile"]; exists {
		if s, ok := rawProfile.(string); ok {
			if jsRegexTest(contextsProfileNameRe, s) && utf16Length(s) <= 128 {
				profile = &s
			} else {
				out.State = "corrupt"
				addManagedIssue(&out.Issues, contextsProfileConfigFile+": profile name is invalid")
				return out
			}
		}
	}
	out.Schema = contextsStringPtr(contextsProfileConfigSchema)
	out.Profile = profile
	out.Counts = &contextsProfileCounts{
		Options:  len(options),
		Commands: len(obj["commands"].([]any)),
		Bindings: len(obj["bindings"].([]any)),
		Places:   len(obj["places"].([]any)),
		Roots:    len(obj["roots"].([]any)),
		Warnings: len(obj["warnings"].([]any)),
	}
	out.State = "ok"
	return out
}

func expandManagedMountPath(raw string, env map[string]string) string {
	home := env["HOME"]
	if home == "" {
		home = "/home/matt"
	}
	if raw == "~" {
		return home
	}
	if strings.HasPrefix(raw, "~/") {
		return filepath.Join(home, raw[2:])
	}
	return raw
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r <= 0x1f || r == 0x7f {
			return true
		}
	}
	return false
}

func validManagedMountPath(raw any, env map[string]string) bool {
	s, ok := raw.(string)
	if !ok {
		return false
	}
	n := utf16Length(s)
	if n == 0 || n > 4096 {
		return false
	}
	if hasControlChars(s) || strings.Contains(s, ":") {
		return false
	}
	expanded := expandManagedMountPath(s, env)
	if !strings.HasPrefix(expanded, "/") {
		return false
	}
	if hasControlChars(expanded) || strings.Contains(expanded, ":") {
		return false
	}
	for _, seg := range strings.Split(expanded, "/") {
		if seg == ".." {
			return false
		}
	}
	resolved := filepath.Clean(expanded)
	if resolved == "" || resolved == "/" {
		return false
	}
	return true
}

func normalizeManagedMountFlag(value any) *int {
	switch v := value.(type) {
	case bool:
		if v {
			return contextsIntPtr(1)
		}
		return contextsIntPtr(0)
	case float64:
		if v == 0 || v == 1 {
			return contextsIntPtr(int(v))
		}
	}
	return nil
}

func summarizeManagedMountConfig(raw any, out *contextsManagedMountsConfig, env map[string]string) contextsManagedMountsConfig {
	arr, ok := raw.([]any)
	if !ok {
		out.State = "invalid"
		addManagedIssue(&out.Issues, contextsMountsExtraFile+": expected a JSON array")
		return *out
	}
	entries := arr
	if len(arr) > contextsMaxMounts {
		addManagedIssue(&out.Issues, "too many mount entries (max "+strconv.Itoa(contextsMaxMounts)+")")
		entries = arr[:contextsMaxMounts]
	}
	valid := 0
	invalid := 0
	disabled := 0
	readOnly := 0
	for i, entry := range entries {
		entryOk := true
		entryRo := 0
		entryDisabled := 0
		if s, isStr := entry.(string); isStr {
			entryOk = validManagedMountPath(s, env)
		} else if obj, isObj := entry.(map[string]any); isObj && obj != nil {
			if pathVal, hasPath := obj["path"]; hasPath {
				if pathStr, isPathStr := pathVal.(string); isPathStr {
					entryOk = validManagedMountPath(pathStr, env)
					if entryOk {
						if roVal, hasRo := obj["ro"]; hasRo {
							ro := normalizeManagedMountFlag(roVal)
							if ro == nil {
								entryOk = false
							} else {
								entryRo = *ro
							}
						}
					}
					if entryOk {
						if val, hasValue := obj["value"]; hasValue {
							flag := normalizeManagedMountFlag(val)
							if flag == nil {
								entryOk = false
							} else if *flag == 0 {
								entryDisabled = 1
							} else {
								entryDisabled = 0
							}
						}
					}
				} else {
					entryOk = false
				}
			} else {
				entryOk = false
			}
		} else {
			entryOk = false
		}
		if entryOk {
			valid++
			disabled += entryDisabled
			readOnly += entryRo
		} else {
			invalid++
			addManagedIssue(&out.Issues, "entry["+strconv.Itoa(i)+"] is invalid")
		}
	}
	if len(arr) > len(entries) {
		invalid += len(arr) - len(entries)
	}
	out.Count = contextsIntPtr(len(arr))
	out.Valid = contextsIntPtr(valid)
	out.Invalid = contextsIntPtr(invalid)
	out.Disabled = contextsIntPtr(disabled)
	out.ReadOnly = contextsIntPtr(readOnly)
	if len(out.Issues) == 0 && invalid == 0 {
		out.State = "ok"
	} else {
		out.State = "invalid"
	}
	return *out
}

func inspectMountsConfig(runtimePath string, env map[string]string) contextsManagedMountsConfig {
	out := emptyMountsConfig(runtimePath)
	base := &contextsManagedBase{Path: out.Path, State: out.State, Issues: &out.Issues}
	meta := inspectManagedMeta(runtimePath, contextsMountsExtraFile, base)
	out.Exists = base.Exists
	out.Regular = base.Regular
	out.Bytes = base.Bytes
	out.Mtime = base.Mtime
	out.Mode = base.Mode
	out.Owned = base.Owned
	out.Symlink = base.Symlink
	out.Unsafe = base.Unsafe
	out.State = base.State
	if !meta.ok {
		return out
	}
	rd := readManagedJSONText(out.Path, meta.st)
	if !rd.ok {
		if rd.unsafe {
			out.State = "unsafe"
			out.Unsafe = true
		} else {
			out.State = "invalid"
		}
		addManagedIssue(&out.Issues, contextsMountsExtraFile+": "+rd.reason)
		return out
	}
	var raw any
	if err := json.Unmarshal([]byte(rd.text), &raw); err != nil {
		out.State = "corrupt"
		addManagedIssue(&out.Issues, contextsMountsExtraFile+" is not valid JSON")
		return out
	}
	return summarizeManagedMountConfig(raw, &out, env)
}

// ---- Opencode metadata ----

func normalizePrivacyFlag(value any) *bool {
	if v, ok := value.(bool); ok {
		return contextsBoolPtr(v)
	}
	if v, ok := value.(float64); ok {
		if v == 1 {
			return contextsBoolPtr(true)
		}
		if v == 0 {
			return contextsBoolPtr(false)
		}
	}
	return nil
}

type contextsAuthPrivacy struct {
	ro   *bool
	deny *bool
}

func extractAuthPrivacy(parsed any, safe contextsServerView, mounts []contextsMount) contextsAuthPrivacy {
	var ro, deny *bool
	take := func(value any, isRo bool) {
		flag := normalizePrivacyFlag(value)
		if flag == nil {
			return
		}
		if isRo {
			if ro == nil {
				ro = flag
			}
		} else if deny == nil {
			deny = flag
		}
	}
	if obj, ok := parsed.(map[string]any); ok {
		take(obj["auth_mount_ro"], true)
		take(obj["auth_mount_deny"], false)
		take(obj["auth_ro"], true)
		take(obj["auth_deny"], false)
		if authMount, ok := obj["auth_mount"].(map[string]any); ok {
			take(authMount["ro"], true)
			take(authMount["deny"], false)
		}
		for _, field := range []string{"privacy", "container_privacy"} {
			if block, ok := obj[field].(map[string]any); ok {
				take(block["auth_mount_ro"], true)
				take(block["auth_mount_deny"], false)
				take(block["auth_ro"], true)
				take(block["auth_deny"], false)
			}
		}
		var perm any
		if p, exists := obj["permission"]; exists && p != nil {
			perm = p
		} else {
			perm = obj["permissions"]
		}
		if deny == nil {
			if permObj, ok := perm.(map[string]any); ok {
				readObj, readOK := permObj["read"].(map[string]any)
				editObj, editOK := permObj["edit"].(map[string]any)
				if readOK && editOK {
					authPath := contextsContainerAuthPath
					if safe.AuthPath != nil && *safe.AuthPath != "" {
						authPath = *safe.AuthPath
					}
					readVal, _ := readObj[authPath].(string)
					editVal, _ := editObj[authPath].(string)
					if readVal == "deny" && editVal == "deny" {
						deny = contextsBoolPtr(true)
					} else {
						_, hasRead := readObj[authPath]
						_, hasEdit := editObj[authPath]
						if hasRead || hasEdit {
							deny = contextsBoolPtr(false)
						}
					}
				}
			}
		}
	}
	if ro == nil && safe.AuthPath != nil && *safe.AuthPath != "" {
		for _, m := range mounts {
			if m.Path == *safe.AuthPath {
				ro = contextsBoolPtr(m.Ro == 1)
				break
			}
		}
	}
	return contextsAuthPrivacy{ro: ro, deny: deny}
}

func buildPrivacy(parsed any, safe contextsServerView, mounts []contextsMount, selected []string) contextsPrivacy {
	privacy := emptyPrivacy()
	auth := extractAuthPrivacy(parsed, safe, mounts)
	privacy.SelectedMounts = len(selected)
	privacy.Mounts = len(mounts)
	for _, m := range mounts {
		if m.Ro == 1 {
			privacy.ReadOnlyMounts++
		} else {
			privacy.WritableMounts++
		}
	}
	privacy.AuthPathPresent = safe.AuthPath != nil && *safe.AuthPath != ""
	privacy.AuthMountRo = auth.ro
	privacy.AuthMountDeny = auth.deny
	privacy.ContainerNameBounded = safe.Container != nil && utf16Length(*safe.Container) <= 128 &&
		jsRegexTest(contextsContainerNameRe, *safe.Container)
	privacy.ContainerIDBounded = safe.ContainerID != nil &&
		utf16Length(*safe.ContainerID) > 0 && utf16Length(*safe.ContainerID) <= 128 &&
		jsRegexTest(contextsContainerIDRe, *safe.ContainerID)
	return privacy
}

type contextsServerFile struct {
	info    contextsServerView
	parsed  any
	reasons []string
}

func inspectServerFile(path string) contextsServerFile {
	info := contextsServerView{Path: path}
	reasons := []string{}
	st, err := lstatSafe(path)
	if err != nil {
		reasons = append(reasons, "server.json is not accessible ("+errCodeOrMessage(err)+")")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if st == nil {
		reasons = append(reasons, "server.json is missing")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	info.Exists = true
	info.Regular = st.isFile()
	bytes := st.size()
	info.Bytes = &bytes
	mtime := mtimeString(st)
	info.Mtime = &mtime
	mode := modeString(st)
	info.Mode = &mode
	info.Owned = st.uid() == euid()
	if st.isSymlink() {
		reasons = append(reasons, "server.json is a symlink")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if !st.isFile() {
		reasons = append(reasons, "server.json is not a regular file")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if !info.Owned {
		reasons = append(reasons, "server.json is not owned by current user")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if st.rawMode()&0o077 != 0 {
		reasons = append(reasons, "server.json permissions must not allow group/other access (got "+mode+")")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if st.size() > contextsMaxMetadataBytes {
		reasons = append(reasons, "server.json is too large ("+strconv.FormatInt(st.size(), 10)+" bytes)")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	rd := readRegularFileBounded(path, contextsMaxMetadataBytes)
	if !rd.ok {
		reason := rd.reason
		if reason == "" {
			reason = "cannot read safely"
		}
		reasons = append(reasons, "server.json: "+reason)
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	var parsed any
	if err := json.Unmarshal([]byte(rd.text), &parsed); err != nil {
		reasons = append(reasons, "server.json: invalid JSON")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	if _, ok := parsed.(map[string]any); !ok {
		reasons = append(reasons, "server.json: expected a JSON object")
		return contextsServerFile{info: info, parsed: nil, reasons: reasons}
	}
	return contextsServerFile{info: info, parsed: parsed, reasons: reasons}
}

type contextsValidatedServer struct {
	safe     contextsServerView
	mounts   []contextsMount
	selected []string
	reasons  []string
}

func isIntNumber(v any) (float64, bool) {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, false
	}
	return f, true
}

func jsTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0 && !math.IsNaN(t)
	case string:
		return t != ""
	default:
		return true
	}
}

func jsLooseNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	case nil:
		return 0, true
	}
	return 0, false
}

func isMountRoInvalid(v any) bool {
	if v == nil {
		return false
	}
	if _, ok := v.(bool); ok {
		return false
	}
	if f, ok := jsLooseNumber(v); ok && (f == 0 || f == 1) {
		return false
	}
	return true
}

func jsLooseEqualsEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case string:
		return t == ""
	case float64:
		return t == 0
	case bool:
		return !t
	case []any:
		return len(t) == 0
	}
	return false
}

func contextStringPtrFrom(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func validateServerFields(parsed map[string]any, kind string, bufferID *string) contextsValidatedServer {
	reasons := []string{}
	safe := contextsServerView{}
	requiredStrings := []string{"url", "container", "runtime", "work", "context", "image", "version"}
	for _, f := range requiredStrings {
		if _, ok := parsed[f].(string); !ok {
			reasons = append(reasons, "server.json: missing or invalid field "+f)
		}
	}
	if kind == "buffer" {
		schema, ok := parsed["schema"].(string)
		if !ok || !jsRegexTest(contextsBufferSchemaRe, schema) {
			reasons = append(reasons, "server.json: missing or invalid schema")
		} else {
			safe.Schema = &schema
		}
	} else if schema, ok := parsed["schema"].(string); ok {
		safe.Schema = &schema
	}
	portOk := false
	var portInt int
	if portVal, ok := parsed["port"]; ok {
		if f, isInt := isIntNumber(portVal); isInt && f >= 1 && f <= 65535 {
			portOk = true
			portInt = int(f)
			safe.Port = contextsIntPtr(portInt)
		}
	}
	if !portOk {
		reasons = append(reasons, "server.json: invalid port")
	}
	var pidValSafe *float64
	if pidVal, ok := parsed["pid"]; ok {
		if f, isInt := isIntNumber(pidVal); isInt && f >= 0 {
			v := f
			pidValSafe = &v
			safe.Pid = pidValSafe
		} else {
			reasons = append(reasons, "server.json: invalid pid")
		}
	} else {
		reasons = append(reasons, "server.json: invalid pid")
	}
	if urlStr, ok := parsed["url"].(string); ok {
		m := jsRegexFind(contextsURLRe, urlStr)
		urlPort := -1
		if m != nil {
			n, err := strconv.Atoi(m[1])
			if err == nil {
				urlPort = n
			}
		}
		if m == nil || !portOk || urlPort != portInt {
			reasons = append(reasons, "server.json: URL must be loopback-only and match port")
		} else {
			safe.URL = &urlStr
		}
	}
	for _, f := range []string{"context", "image", "version"} {
		if s, ok := parsed[f].(string); ok {
			v := s
			switch f {
			case "context":
				safe.Context = &v
			case "image":
				safe.Image = &v
			case "version":
				safe.Version = &v
			}
		}
	}
	if work, ok := parsed["work"].(string); ok {
		if filepath.IsAbs(work) {
			safe.Work = &work
		} else {
			reasons = append(reasons, "server.json: work must be an absolute path")
		}
	}
	if runtimeKind, ok := parsed["runtime"].(string); ok {
		if runtimeKind != "docker" && runtimeKind != "podman" {
			reasons = append(reasons, "server.json: invalid runtime kind")
		} else {
			safe.Runtime = &runtimeKind
		}
	}
	if container, ok := parsed["container"].(string); ok {
		if !jsRegexTest(contextsContainerNameRe, container) {
			reasons = append(reasons, "server.json: invalid container name")
		} else {
			safe.Container = &container
		}
	}
	if cidVal, exists := parsed["container_id"]; exists && cidVal != nil {
		cid, isStr := cidVal.(string)
		if !isStr || (utf16Length(cid) > 0 && !jsRegexTest(contextsContainerIDRe, cid)) {
			reasons = append(reasons, "server.json: invalid container_id")
		} else {
			safe.ContainerID = &cid
		}
	}
	pathFields := []struct {
		name string
		set  func(*string)
	}{
		{"worktree", func(s *string) { safe.Worktree = s }},
		{"worktree_dir", func(s *string) { safe.WorktreeDir = s }},
		{"data_dir", func(s *string) { safe.DataDir = s }},
		{"auth_path", func(s *string) { safe.AuthPath = s }},
		{"home", func(s *string) { safe.Home = s }},
	}
	for _, f := range pathFields {
		val, exists := parsed[f.name]
		if !exists || val == nil || jsLooseEqualsEmpty(val) {
			continue
		}
		s, isStr := val.(string)
		if !isStr || !filepath.IsAbs(s) {
			reasons = append(reasons, "server.json: "+f.name+" must be an absolute path")
			continue
		}
		v := s
		f.set(&v)
	}
	if pwVal, exists := parsed["password_file"]; exists && pwVal != nil && !jsLooseEqualsEmpty(pwVal) {
		s, isStr := pwVal.(string)
		if !isStr {
			reasons = append(reasons, "server.json: password_file must be a string")
		} else {
			safe.PasswordFile = &s
		}
	}
	if kind == "buffer" {
		var metaBuffer *string
		if s, ok := parsed["buffer_id"].(string); ok {
			metaBuffer = &s
		} else if s, ok := parsed["buffer"].(string); ok {
			metaBuffer = &s
		}
		if metaBuffer != nil && (bufferID == nil || *metaBuffer != *bufferID) {
			reasons = append(reasons, "server.json: buffer_id does not match buffer directory")
		}
		if metaBuffer != nil && !jsRegexTest(contextsBufferIDRe, *metaBuffer) {
			reasons = append(reasons, "server.json: invalid buffer_id")
		}
		if bufferID != nil {
			safe.BufferID = contextsStringPtr(*bufferID)
		} else if metaBuffer != nil {
			safe.BufferID = contextsStringPtr(*metaBuffer)
		}
		var wsRaw *string
		if s, ok := parsed["workspace_id"].(string); ok {
			wsRaw = &s
		} else if s, ok := parsed["workspace"].(string); ok {
			wsRaw = &s
		} else if metaBuffer != nil {
			wsRaw = metaBuffer
		} else if bufferID != nil {
			wsRaw = bufferID
		}
		if wsRaw == nil || !jsRegexTest(contextsBufferIDRe, *wsRaw) {
			reasons = append(reasons, "server.json: invalid workspace_id")
		} else {
			safe.WorkspaceID = contextsStringPtr(*wsRaw)
		}
	}
	mounts := []contextsMount{}
	if mountVal, exists := parsed["mounts"]; exists && mountVal != nil {
		arr, ok := mountVal.([]any)
		if !ok {
			reasons = append(reasons, "server.json: mounts must be an array")
		} else {
			if len(arr) > contextsMaxMounts {
				reasons = append(reasons, "server.json: too many mounts ("+strconv.Itoa(len(arr))+")")
			}
			limit := len(arr)
			if limit > contextsMaxMounts {
				limit = contextsMaxMounts
			}
			for _, item := range arr[:limit] {
				m, isObj := item.(map[string]any)
				if !isObj || m == nil {
					reasons = append(reasons, "server.json: invalid mount entry")
					continue
				}
				pathStr, ok := m["path"].(string)
				if !ok || !filepath.IsAbs(pathStr) {
					reasons = append(reasons, "server.json: invalid mount entry")
					continue
				}
				roVal := m["ro"]
				if isMountRoInvalid(roVal) {
					reasons = append(reasons, "server.json: invalid mount ro flag")
					continue
				}
				ro := 0
				if jsTruthy(roVal) {
					ro = 1
				}
				mounts = append(mounts, contextsMount{Path: pathStr, Ro: ro})
			}
		}
	}
	selected := []string{}
	if selectedVal, exists := parsed["selected_mounts"]; exists && selectedVal != nil {
		arr, ok := selectedVal.([]any)
		if !ok {
			reasons = append(reasons, "server.json: selected_mounts must be an array")
		} else {
			if len(arr) > contextsMaxMounts {
				reasons = append(reasons, "server.json: too many selected mounts")
			}
			limit := len(arr)
			if limit > contextsMaxMounts {
				limit = contextsMaxMounts
			}
			for _, p := range arr[:limit] {
				pathStr, ok := p.(string)
				if !ok || !filepath.IsAbs(pathStr) {
					reasons = append(reasons, "server.json: invalid selected mount path")
					continue
				}
				selected = append(selected, pathStr)
			}
		}
	} else {
		for _, m := range mounts {
			selected = append(selected, m.Path)
		}
	}
	return contextsValidatedServer{safe: safe, mounts: mounts, selected: selected, reasons: reasons}
}

type contextsDescribedServer struct {
	server         contextsServerView
	mounts         []contextsMount
	selectedMounts []string
	privacy        contextsPrivacy
	reasons        []string
}

func describeServer(path, kind string, bufferID *string) contextsDescribedServer {
	file := inspectServerFile(path)
	server := emptyServerView(path)
	server.Exists = file.info.Exists
	server.Regular = file.info.Regular
	server.Bytes = file.info.Bytes
	server.Mtime = file.info.Mtime
	server.Mode = file.info.Mode
	server.Owned = file.info.Owned
	reasons := append([]string{}, file.reasons...)
	mounts := []contextsMount{}
	selected := []string{}
	privacy := emptyPrivacy()
	if file.parsed != nil {
		obj, ok := file.parsed.(map[string]any)
		if ok {
			fields := validateServerFields(obj, kind, bufferID)
			reasons = append(reasons, fields.reasons...)
			applySafeServer(&server, fields.safe)
			mounts = fields.mounts
			selected = fields.selected
			if privacy2, ok := buildPrivacyFromFields(obj, fields, mounts, selected); ok {
				privacy = privacy2
			}
		}
	}
	server.Valid = len(reasons) == 0
	return contextsDescribedServer{
		server: server, mounts: mounts, selectedMounts: selected,
		privacy: privacy, reasons: reasons,
	}
}

func applySafeServer(dst *contextsServerView, safe contextsServerView) {
	if safe.Schema != nil {
		dst.Schema = contextsStringPtr(*safe.Schema)
	}
	if safe.URL != nil {
		dst.URL = contextsStringPtr(*safe.URL)
	}
	if safe.Port != nil {
		dst.Port = contextsIntPtr(*safe.Port)
	}
	if safe.Pid != nil {
		v := *safe.Pid
		dst.Pid = &v
	}
	if safe.Container != nil {
		dst.Container = contextsStringPtr(*safe.Container)
	}
	if safe.ContainerID != nil {
		dst.ContainerID = contextsStringPtr(*safe.ContainerID)
	}
	if safe.Runtime != nil {
		dst.Runtime = contextsStringPtr(*safe.Runtime)
	}
	if safe.Context != nil {
		dst.Context = contextsStringPtr(*safe.Context)
	}
	if safe.Work != nil {
		dst.Work = contextsStringPtr(*safe.Work)
	}
	if safe.Worktree != nil {
		dst.Worktree = contextsStringPtr(*safe.Worktree)
	}
	if safe.WorktreeDir != nil {
		dst.WorktreeDir = contextsStringPtr(*safe.WorktreeDir)
	}
	if safe.DataDir != nil {
		dst.DataDir = contextsStringPtr(*safe.DataDir)
	}
	if safe.AuthPath != nil {
		dst.AuthPath = contextsStringPtr(*safe.AuthPath)
	}
	if safe.Home != nil {
		dst.Home = contextsStringPtr(*safe.Home)
	}
	if safe.Image != nil {
		dst.Image = contextsStringPtr(*safe.Image)
	}
	if safe.Version != nil {
		dst.Version = contextsStringPtr(*safe.Version)
	}
	if safe.BufferID != nil {
		dst.BufferID = contextsStringPtr(*safe.BufferID)
	}
	if safe.WorkspaceID != nil {
		dst.WorkspaceID = contextsStringPtr(*safe.WorkspaceID)
	}
	if safe.PasswordFile != nil {
		dst.PasswordFile = contextsStringPtr(*safe.PasswordFile)
	}
}

func buildPrivacyFromFields(parsed map[string]any, fields contextsValidatedServer, mounts []contextsMount, selected []string) (contextsPrivacy, bool) {
	return buildPrivacy(parsed, fields.safe, mounts, selected), true
}

func inspectBufferEntry(buffersDir, name string) contextsBufferEntry {
	dirPath := filepath.Join(buffersDir, name)
	entry := contextsBufferEntry{
		BufferID:       name,
		Path:           dirPath,
		Server:         emptyServerView(filepath.Join(dirPath, "server.json")),
		Mounts:         []contextsMount{},
		SelectedMounts: []string{},
		Privacy:        emptyPrivacy(),
		InvalidReasons: []string{},
	}
	reasons := &entry.InvalidReasons
	st, err := lstatSafe(dirPath)
	if err != nil {
		*reasons = append(*reasons, "buffer metadata directory is not accessible ("+errCodeOrMessage(err)+")")
		return entry
	}
	if st == nil {
		*reasons = append(*reasons, "buffer metadata directory is missing")
		return entry
	}
	if st.isSymlink() {
		*reasons = append(*reasons, "buffer metadata directory is a symlink")
		return entry
	}
	if !st.isDir() {
		*reasons = append(*reasons, "buffer metadata directory is not a directory")
		return entry
	}
	if st.uid() != euid() {
		*reasons = append(*reasons, "buffer metadata directory is not owned by current user")
		return entry
	}
	if st.rawMode()&0o777 != 0o700 {
		*reasons = append(*reasons, "buffer metadata directory permissions must be 0700 (got "+modeString(st)+")")
		return entry
	}
	if !jsRegexTest(contextsBufferIDRe, name) {
		*reasons = append(*reasons, "buffer directory name is not a valid buffer id")
		return entry
	}
	described := describeServer(entry.Server.Path, "buffer", &name)
	entry.Server = described.server
	entry.Mounts = described.mounts
	entry.SelectedMounts = described.selectedMounts
	entry.Privacy = described.privacy
	entry.WorkspaceID = described.server.WorkspaceID
	entry.Context = described.server.Context
	entry.InvalidReasons = append(entry.InvalidReasons, described.reasons...)
	entry.Valid = len(entry.InvalidReasons) == 0
	return entry
}

func jsStringLess(a, b string) bool {
	if a == b {
		return false
	}
	for _, ar := range a {
		_ = ar
		break
	}
	ra := []rune(a)
	rb := []rune(b)
	ua := utf16.Encode(ra)
	ub := utf16.Encode(rb)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

func jsSortStrings(names []string) {
	sort.SliceStable(names, func(i, j int) bool { return jsStringLess(names[i], names[j]) })
}

func inspectOpencode(runtimePath string) contextsOpencode {
	out := emptyOpencode(runtimePath)
	reasons := &out.InvalidReasons
	st, err := lstatSafe(out.Path)
	if err != nil {
		out.Valid = false
		*reasons = append(*reasons, "opencode directory is not accessible ("+errCodeOrMessage(err)+")")
		return out
	}
	if st == nil {
		return out
	}
	out.Exists = true
	mode := modeString(st)
	out.Mode = &mode
	out.Regular = st.isFile()
	out.Owned = st.uid() == euid()
	if st.isSymlink() {
		out.Valid = false
		*reasons = append(*reasons, "opencode directory is a symlink")
		return out
	}
	if !st.isDir() {
		out.Valid = false
		*reasons = append(*reasons, "opencode path is not a directory")
		return out
	}
	if !out.Owned {
		out.Valid = false
		*reasons = append(*reasons, "opencode directory is not owned by current user")
		return out
	}
	if st.rawMode()&0o777 != 0o700 {
		out.Valid = false
		*reasons = append(*reasons, "opencode directory permissions must be 0700 (got "+mode+")")
		return out
	}
	bst, bstErr := lstatSafe(out.BuffersDir.Path)
	if bstErr != nil {
		out.Valid = false
		*reasons = append(*reasons, "opencode/buffers is not accessible ("+errCodeOrMessage(bstErr)+")")
	} else if bst != nil {
		out.BuffersDir.Exists = true
		bmode := modeString(bst)
		out.BuffersDir.Mode = &bmode
		out.BuffersDir.Regular = bst.isFile()
		out.BuffersDir.Owned = bst.uid() == euid()
		if bst.isSymlink() {
			out.Valid = false
			*reasons = append(*reasons, "opencode/buffers is a symlink")
		} else if !bst.isDir() {
			out.Valid = false
			*reasons = append(*reasons, "opencode/buffers is not a directory")
		} else if !out.BuffersDir.Owned {
			out.Valid = false
			*reasons = append(*reasons, "opencode/buffers is not owned by current user")
		} else if bst.rawMode()&0o777 != 0o700 {
			out.Valid = false
			*reasons = append(*reasons, "opencode/buffers permissions must be 0700 (got "+bmode+")")
		} else {
			var names []string
			entries, rerr := os.ReadDir(out.BuffersDir.Path)
			if rerr != nil {
				out.Valid = false
				*reasons = append(*reasons, "cannot read opencode/buffers ("+errCodeOrMessage(rerr)+")")
				names = []string{}
			} else {
				names = make([]string, 0, len(entries))
				for _, ent := range entries {
					names = append(names, ent.Name())
				}
				jsSortStrings(names)
			}
			if len(names) > contextsMaxBuffers {
				out.BuffersDir.Truncated = true
				names = names[:contextsMaxBuffers]
			}
			for _, name := range names {
				out.Buffers = append(out.Buffers, inspectBufferEntry(out.BuffersDir.Path, name))
			}
		}
	}
	legacyPath := filepath.Join(out.Path, "server.json")
	lst, lerr := lstatSafe(legacyPath)
	if lerr != nil {
		out.Valid = false
		*reasons = append(*reasons, "opencode/server.json is not accessible ("+errCodeOrMessage(lerr)+")")
	} else if lst != nil {
		described := describeServer(legacyPath, "legacy", nil)
		out.Legacy = &contextsLegacy{
			Path:           legacyPath,
			Valid:          described.server.Valid,
			InvalidReasons: described.reasons,
			Server:         described.server,
			Mounts:         described.mounts,
			SelectedMounts: described.selectedMounts,
			Privacy:        described.privacy,
		}
	}
	validCount := 0
	mountTotals := contextsMountSummary{}
	privacyTotals := emptyPrivacySummary()
	for _, b := range out.Buffers {
		if !b.Valid {
			continue
		}
		validCount++
		p := b.Privacy
		mountTotals.Selected += p.SelectedMounts
		mountTotals.Total += p.Mounts
		mountTotals.ReadOnly += p.ReadOnlyMounts
		mountTotals.Writable += p.WritableMounts
		if p.AuthPathPresent {
			privacyTotals.AuthPathPresent++
		}
		if p.AuthMountRo != nil {
			if *p.AuthMountRo {
				privacyTotals.AuthMountRo++
			} else {
				privacyTotals.AuthMountRoFalse++
			}
		} else {
			privacyTotals.AuthMountRoUnknown++
		}
		if p.AuthMountDeny != nil {
			if *p.AuthMountDeny {
				privacyTotals.AuthMountDeny++
			} else {
				privacyTotals.AuthMountDenyFalse++
			}
		} else {
			privacyTotals.AuthMountDenyUnknown++
		}
		if p.ContainerNameBounded {
			privacyTotals.ContainerNames++
		}
		if p.ContainerIDBounded {
			privacyTotals.ContainerIDs++
		}
	}
	legacyCount := 0
	if out.Legacy != nil {
		legacyCount = 1
	}
	out.Summary = contextsOpencodeSummary{
		Buffers: len(out.Buffers),
		Valid:   validCount,
		Invalid: len(out.Buffers) - validCount,
		Legacy:  legacyCount,
		Mounts:  mountTotals,
		Privacy: privacyTotals,
	}
	return out
}

func hasOpencodeMarker(dir string) bool {
	ocPath := filepath.Join(dir, "opencode")
	st, err := lstatSafe(ocPath)
	if err != nil {
		return false
	}
	if st == nil || st.isSymlink() || !st.isDir() || st.uid() != euid() {
		return false
	}
	server, err := lstatSafe(filepath.Join(ocPath, "server.json"))
	if err == nil && server != nil {
		return true
	}
	buffers, err := lstatSafe(filepath.Join(ocPath, "buffers"))
	if err != nil {
		return false
	}
	return buffers != nil && !buffers.isSymlink() && buffers.isDir()
}

func markerNames(dir string) ([]string, error) {
	found := []string{}
	for _, name := range contextsMarkers {
		st, err := lstatSafe(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if st != nil {
			found = append(found, name)
		}
	}
	if len(found) == 0 && hasOpencodeMarker(dir) {
		found = append(found, "opencode")
	}
	if len(found) == 0 {
		for _, name := range contextsManaged {
			st, err := lstatSafe(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			if st != nil {
				found = append(found, name)
				break
			}
		}
	}
	return found, nil
}

type contextsCandidate struct {
	path string
	kind string
}

func comparePath(a, b contextsCandidate) int {
	if jsStringLess(a.path, b.path) {
		return -1
	}
	if jsStringLess(b.path, a.path) {
		return 1
	}
	return 0
}

type contextsScanState struct {
	entries    int
	dirs       int
	candidates []contextsCandidate
}

func scanDir(dirPath string, depth int, state *contextsScanState) error {
	if state.dirs >= contextsMaxEntries {
		return nil
	}
	state.dirs++
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		if depth == 0 {
			return contextsErr("cannot read scan root "+dirPath+": "+err.Error(), 1)
		}
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		names = append(names, ent.Name())
	}
	jsSortStrings(names)
	for _, name := range names {
		if state.entries >= contextsMaxEntries {
			break
		}
		state.entries++
		p := filepath.Join(dirPath, name)
		st, lerr := lstatInfo(p)
		if lerr != nil {
			continue
		}
		if st.isSymlink() {
			state.candidates = append(state.candidates, contextsCandidate{path: p, kind: "symlink"})
			continue
		}
		if !st.isDir() {
			continue
		}
		if st.uid() != euid() {
			state.candidates = append(state.candidates, contextsCandidate{path: p, kind: "unowned"})
			continue
		}
		markers, merr := markerNames(p)
		if merr != nil {
			markers = nil
		}
		if len(markers) > 0 {
			state.candidates = append(state.candidates, contextsCandidate{path: p, kind: "runtime"})
			continue
		}
		if depth < contextsMaxDepth {
			if err := scanDir(p, depth+1, state); err != nil {
				return err
			}
		}
	}
	return nil
}

func inspectRuntime(runtimePath string, env map[string]string) (*contextsRuntime, error) {
	st, err := lstatSafe(runtimePath)
	if err != nil {
		return nil, err
	}
	result := baseRuntime(runtimePath)
	if st == nil {
		return nil, nil
	}
	if st.isSymlink() {
		result.InvalidReasons = append(result.InvalidReasons, "runtime path is a symlink")
		return &result, nil
	}
	if !st.isDir() {
		result.InvalidReasons = append(result.InvalidReasons, "runtime path is not a directory")
		return &result, nil
	}
	if st.uid() != euid() {
		result.InvalidReasons = append(result.InvalidReasons, "runtime directory is not owned by current user")
		return &result, nil
	}
	reasons := &result.InvalidReasons
	entries := map[string]*contextsStat{}
	for _, name := range contextsArtifacts {
		p := filepath.Join(runtimePath, name)
		s, lerr := lstatSafe(p)
		if lerr != nil {
			*reasons = append(*reasons, name+" is not accessible ("+errCodeOrMessage(lerr)+")")
			entries[name] = nil
			continue
		}
		entries[name] = s
		if s == nil {
			continue
		}
		if s.isSymlink() {
			*reasons = append(*reasons, name+" is a symlink")
			continue
		}
		if s.uid() != euid() {
			*reasons = append(*reasons, name+" is not owned by current user")
			continue
		}
		if name == "context.sock" {
			if !s.isSocket() {
				*reasons = append(*reasons, "context.sock is not a socket")
			}
		} else if !s.isFile() {
			*reasons = append(*reasons, name+" is not a regular file")
		}
	}
	result.ProfileConfig = inspectProfileConfig(runtimePath)
	result.MountsConfig = inspectMountsConfig(runtimePath, env)
	result.Opencode = inspectOpencode(runtimePath)
	anyMarker := false
	for _, name := range contextsMarkers {
		if entries[name] != nil {
			anyMarker = true
			break
		}
	}
	if !anyMarker && !result.Opencode.Exists &&
		result.ProfileConfig.State == "absent" &&
		result.MountsConfig.State == "absent" {
		return nil, nil
	}
	defaultRestore := filepath.Join(runtimePath, "restore.json")
	sockPath := filepath.Join(runtimePath, "context.sock")
	result.Restore = metaFromStat(defaultRestore, entries["restore.json"])
	result.Log = metaFromStat(filepath.Join(runtimePath, "service.log"), entries["service.log"])
	result.Token = tokenMetaFromStat(filepath.Join(runtimePath, "token"), entries["token"])

	var pid *int
	pidNote := "absent"
	pidVerified := false
	var pidProcArgs []string
	pidSt := entries["service.pid"]
	if pidSt != nil && !pidSt.isSymlink() && pidSt.isFile() && pidSt.uid() == euid() {
		rd := readRegularFileBounded(filepath.Join(runtimePath, "service.pid"), contextsMaxPidBytes)
		if rd.ok {
			text := strings.TrimSpace(rd.text)
			if jsRegexTest(contextsPidRe, text) {
				num, nerr := strconv.ParseUint(text, 10, 64)
				if nerr == nil && num > 1 && num <= 9007199254740991 {
					p := int(num)
					pid = &p
				} else {
					pidNote = "unverified: invalid service pid file"
				}
			} else {
				pidNote = "unverified: invalid service pid file"
			}
		} else {
			reason := rd.reason
			if reason == "" {
				reason = "cannot read service pid file"
			}
			pidNote = "unverified: " + reason
		}
	} else if pidSt != nil && pidSt.isSymlink() {
		pidNote = "unverified: service pid file is a symlink"
	} else if pidSt != nil && pidSt.uid() != euid() {
		pidNote = "unverified: service pid file is not owned by current user"
	} else if pidSt != nil && !pidSt.isFile() {
		pidNote = "unverified: service pid path is not a regular file"
	}
	if pid != nil {
		v := verifyServicePid(*pid, runtimePath, sockPath)
		if v.ok {
			pidVerified = true
			pidNote = "verified"
			pidProcArgs = v.args
		} else {
			pidVerified = false
			pidNote = "unverified: " + v.why
		}
	}
	args := []string{}
	argsKnown := false
	argvSt := entries["service.argv"]
	if argvSt != nil && !argvSt.isSymlink() && argvSt.isFile() && argvSt.uid() == euid() {
		rd := readRegularFileBounded(filepath.Join(runtimePath, "service.argv"), contextsMaxArgvBytes)
		if rd.ok {
			pr := parseArgvText(rd.text)
			if pr.ok {
				args = pr.args
				argsKnown = true
			} else {
				*reasons = append(*reasons, "service.argv: "+pr.reason)
			}
		} else {
			reason := rd.reason
			if reason == "" {
				reason = "cannot read safely"
			}
			*reasons = append(*reasons, "service.argv: "+reason)
		}
	} else if argvSt == nil && pidVerified && pidProcArgs != nil {
		args = pidProcArgs
		argsKnown = true
	}
	if argsKnown {
		contextID := findArgValue(args, "--context-id")
		fixture := findArgValue(args, "--opencode-fixture")
		opencodeURL := findArgValue(args, "--opencode-url")
		tokenEnv := findArgValue(args, "--opencode-token-env")
		restoreArg := findArgValue(args, "--restore-file")
		result.Work = nil
		result.ContextID = contextID
		result.Fixture = fixture
		if opencodeURL != nil {
			result.OpencodeURL = redactURL(opencodeURL)
		} else {
			result.OpencodeURL = nil
		}
		result.OpencodeTokenEnv = tokenEnv
		if fixture != nil {
			result.Adapter = "fixture"
		} else if opencodeURL != nil {
			result.Adapter = "http-opencode"
		} else {
			result.Adapter = "none"
		}
		if restoreArg != nil {
			var rp string
			if filepath.IsAbs(*restoreArg) {
				rp = *restoreArg
			} else {
				rp = filepath.Clean(filepath.Join(runtimePath, *restoreArg))
			}
			defaultResolved := filepath.Clean(defaultRestore)
			rpResolved := rp
			if !filepath.IsAbs(rpResolved) {
				rpResolved = filepath.Clean(filepath.Join(runtimePath, rpResolved))
			} else {
				rpResolved = filepath.Clean(rpResolved)
			}
			if rpResolved != defaultResolved {
				rs, rerr := lstatSafe(rp)
				if rerr != nil {
					*reasons = append(*reasons, "restore file is not accessible ("+errCodeOrMessage(rerr)+")")
				}
				result.Restore = metaFromStat(rp, rs)
				if rs != nil {
					if rs.isSymlink() {
						*reasons = append(*reasons, "restore file is a symlink")
					} else if rs.uid() != euid() {
						*reasons = append(*reasons, "restore file is not owned by current user")
					} else if !rs.isFile() {
						*reasons = append(*reasons, "restore file is not a regular file")
					}
				}
			}
		}
	}
	live := false
	if len(*reasons) == 0 {
		sockSt := entries["context.sock"]
		if sockSt != nil && sockSt.isSocket() && sockSt.uid() == euid() {
			live = connectable(sockPath, contextsSocketTimeoutMs)
		}
	}
	if live && pid == nil && pidNote == "absent" {
		pidNote = "unverified: service pid file missing"
	}
	result.Pid = pid
	result.PidVerified = pidVerified
	result.PidNote = pidNote
	if len(*reasons) > 0 {
		result.State = "invalid"
	} else if live {
		result.State = "live"
	} else if entries["context.sock"] != nil || entries["service.pid"] != nil ||
		entries["service.argv"] != nil || entries["token"] != nil {
		result.State = "stale"
	} else {
		result.State = "stopped"
	}
	return &result, nil
}

func runScan(opts contextsOpts, env map[string]string) (contextsResult, error) {
	roots := opts.roots
	if opts.runtime != nil {
		roots = []string{*opts.runtime}
	}
	candidates := map[string]contextsCandidate{}
	if opts.runtime != nil {
		st, err := lstatSafe(*opts.runtime)
		if err != nil {
			return contextsResult{}, err
		}
		if st != nil {
			candidates[*opts.runtime] = contextsCandidate{path: *opts.runtime, kind: "runtime"}
		}
	} else {
		for _, root := range opts.roots {
			st, err := lstatSafe(root)
			if err != nil {
				return contextsResult{}, err
			}
			if st == nil {
				continue
			}
			if st.isSymlink() {
				return contextsResult{}, contextsErr("scan root is a symlink: "+root, 1)
			}
			if !st.isDir() {
				return contextsResult{}, contextsErr("scan root is not a directory: "+root, 1)
			}
			markers, merr := markerNames(root)
			if merr != nil {
				return contextsResult{}, contextsErr("cannot read scan root "+root+": "+merr.Error(), 1)
			}
			if len(markers) > 0 {
				candidates[root] = contextsCandidate{path: root, kind: "runtime"}
			} else {
				state := &contextsScanState{}
				if err := scanDir(root, 0, state); err != nil {
					return contextsResult{}, err
				}
				for _, c := range state.candidates {
					if _, exists := candidates[c.path]; !exists {
						candidates[c.path] = c
					}
				}
			}
		}
	}
	ordered := make([]contextsCandidate, 0, len(candidates))
	for _, c := range candidates {
		ordered = append(ordered, c)
	}
	sort.SliceStable(ordered, func(i, j int) bool { return comparePath(ordered[i], ordered[j]) < 0 })
	runtimes := make([]contextsRuntime, 0)
	for _, c := range ordered {
		var rt *contextsRuntime
		var err error
		if c.kind == "runtime" {
			rt, err = inspectRuntime(c.path, env)
			if err != nil {
				return contextsResult{}, err
			}
		} else {
			r := invalidCandidate(c.path, c.kind)
			rt = &r
		}
		if rt != nil {
			runtimes = append(runtimes, *rt)
		}
	}
	sort.SliceStable(runtimes, func(i, j int) bool { return jsStringLess(runtimes[i].Path, runtimes[j].Path) })
	filtered := make([]contextsRuntime, 0, len(runtimes))
	for _, r := range runtimes {
		if opts.live && r.State != "live" {
			continue
		}
		filtered = append(filtered, r)
	}
	mode := "root"
	if opts.runtime != nil {
		mode = "runtime"
	}
	return contextsResult{
		Schema:   contextsSchema,
		Mode:     mode,
		Roots:    append([]string{}, roots...),
		LiveOnly: opts.live,
		Runtimes: filtered,
	}, nil
}

// ---- Human rendering ----

func cleanText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c < 0x20 {
			b.WriteByte(' ')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func nullableText(v *string) string {
	if v == nil {
		return "-"
	}
	return cleanText(*v)
}

func nullableNum(v *int64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatInt(*v, 10)
}

func formatMetaHuman(meta contextsFileMeta) string {
	if !meta.Exists {
		return cleanText(meta.Path) + " exists=no"
	}
	bytes := "-"
	if meta.Bytes != nil {
		bytes = strconv.FormatInt(*meta.Bytes, 10)
	}
	mtime := "-"
	if meta.Mtime != nil {
		mtime = *meta.Mtime
	}
	mode := "-"
	if meta.Mode != nil {
		mode = *meta.Mode
	}
	return cleanText(meta.Path) + " exists=yes regular=" + yesNo(meta.Regular) +
		" bytes=" + bytes + " mtime=" + mtime + " mode=" + mode
}

func formatManagedHumanProfile(meta contextsManagedProfileConfig) string {
	line := "  profile-config: " + cleanText(meta.Path) +
		" exists=" + yesNo(meta.Exists) +
		" regular=" + yesNo(meta.Regular) +
		" mode=" + nullableText(meta.Mode) +
		" owned=" + yesNo(meta.Owned) +
		" symlink=" + yesNo(meta.Symlink) +
		" unsafe=" + yesNo(meta.Unsafe) +
		" state=" + meta.State
	if meta.Profile != nil {
		line += " profile=" + cleanText(*meta.Profile)
	}
	if meta.Counts != nil {
		line += " options=" + strconv.Itoa(meta.Counts.Options) +
			" commands=" + strconv.Itoa(meta.Counts.Commands) +
			" bindings=" + strconv.Itoa(meta.Counts.Bindings) +
			" places=" + strconv.Itoa(meta.Counts.Places) +
			" roots=" + strconv.Itoa(meta.Counts.Roots) +
			" warnings=" + strconv.Itoa(meta.Counts.Warnings)
	}
	return line
}

func formatManagedHumanMounts(meta contextsManagedMountsConfig) string {
	line := "  mounts-config: " + cleanText(meta.Path) +
		" exists=" + yesNo(meta.Exists) +
		" regular=" + yesNo(meta.Regular) +
		" mode=" + nullableText(meta.Mode) +
		" owned=" + yesNo(meta.Owned) +
		" symlink=" + yesNo(meta.Symlink) +
		" unsafe=" + yesNo(meta.Unsafe) +
		" state=" + meta.State
	if meta.Count != nil {
		line += " count=" + strconv.Itoa(*meta.Count) +
			" valid=" + strconv.Itoa(derefInt(meta.Valid)) +
			" invalid=" + strconv.Itoa(derefInt(meta.Invalid)) +
			" disabled=" + strconv.Itoa(derefInt(meta.Disabled)) +
			" read-only=" + strconv.Itoa(derefInt(meta.ReadOnly))
	}
	return line
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func privacyFlagText(v *bool) string {
	if v == nil {
		return "unknown"
	}
	if *v {
		return "yes"
	}
	return "no"
}

func cleanJoin(items []string) string {
	cleaned := make([]string, len(items))
	for i, s := range items {
		cleaned[i] = cleanText(s)
	}
	return strings.Join(cleaned, "; ")
}

func renderHuman(result contextsResult) string {
	lines := []string{}
	prefix := "root: "
	if result.Mode == "runtime" {
		prefix = "runtime: "
	}
	for _, root := range result.Roots {
		lines = append(lines, prefix+cleanText(root))
	}
	if len(result.Runtimes) == 0 {
		if result.LiveOnly {
			lines = append(lines, "no live runtimes found")
		} else {
			lines = append(lines, "no runtimes found")
		}
		return strings.Join(lines, "\n") + "\n"
	}
	for _, rt := range result.Runtimes {
		lines = append(lines, "runtime "+cleanText(rt.Path))
		lines = append(lines, "  state: "+rt.State)
		if len(rt.InvalidReasons) > 0 {
			lines = append(lines, "  invalid: "+cleanJoin(rt.InvalidReasons))
		}
		pid := "-"
		if rt.Pid != nil {
			pid = strconv.Itoa(*rt.Pid)
		}
		lines = append(lines, "  pid: "+pid+" ("+cleanText(rt.PidNote)+")")
		lines = append(lines, "  work: "+nullableText(rt.Work))
		lines = append(lines, "  context: "+nullableText(rt.ContextID))
		lines = append(lines, "  restore: "+formatMetaHuman(rt.Restore))
		lines = append(lines, "  log: "+formatMetaHuman(rt.Log))
		lines = append(lines, "  adapter: "+rt.Adapter)
		lines = append(lines, "  fixture: "+nullableText(rt.Fixture))
		lines = append(lines, "  opencode-url: "+nullableText(rt.OpencodeURL))
		lines = append(lines, "  opencode-token-env: "+nullableText(rt.OpencodeTokenEnv))
		tokenMode := "-"
		if rt.Token.Mode != nil {
			tokenMode = *rt.Token.Mode
		}
		lines = append(lines, "  token: "+cleanText(rt.Token.Path)+
			" exists="+yesNo(rt.Token.Exists)+
			" regular="+yesNo(rt.Token.Regular)+
			" mode="+tokenMode)
		lines = append(lines, formatManagedHumanProfile(rt.ProfileConfig))
		if len(rt.ProfileConfig.Issues) > 0 {
			lines = append(lines, "  profile-config issues: "+cleanJoin(rt.ProfileConfig.Issues))
		}
		lines = append(lines, formatManagedHumanMounts(rt.MountsConfig))
		if len(rt.MountsConfig.Issues) > 0 {
			lines = append(lines, "  mounts-config issues: "+cleanJoin(rt.MountsConfig.Issues))
		}
		oc := rt.Opencode
		lines = append(lines, "  opencode: "+cleanText(oc.Path)+
			" exists="+yesNo(oc.Exists)+
			" mode="+nullableText(oc.Mode)+
			" valid="+yesNo(oc.Valid))
		if len(oc.InvalidReasons) > 0 {
			lines = append(lines, "  opencode invalid: "+cleanJoin(oc.InvalidReasons))
		}
		lines = append(lines, "  opencode buffers: "+strconv.Itoa(oc.Summary.Buffers)+
			" (valid "+strconv.Itoa(oc.Summary.Valid)+
			", invalid "+strconv.Itoa(oc.Summary.Invalid)+")")
		osm := oc.Summary.Mounts
		osp := oc.Summary.Privacy
		lines = append(lines, "  opencode mounts: selected="+strconv.Itoa(osm.Selected)+
			" total="+strconv.Itoa(osm.Total)+
			" read-only="+strconv.Itoa(osm.ReadOnly)+
			" writable="+strconv.Itoa(osm.Writable))
		lines = append(lines, "  opencode privacy: auth-path="+strconv.Itoa(osp.AuthPathPresent)+
			" auth-ro="+strconv.Itoa(osp.AuthMountRo)+
			"/"+strconv.Itoa(osp.AuthMountRoUnknown)+" unknown"+
			" auth-deny="+strconv.Itoa(osp.AuthMountDeny)+
			"/"+strconv.Itoa(osp.AuthMountDenyUnknown)+" unknown"+
			" containers="+strconv.Itoa(osp.ContainerNames)+
			" container-ids="+strconv.Itoa(osp.ContainerIDs))
		for _, b := range oc.Buffers {
			sv := b.Server
			container := "-"
			if sv.Container != nil {
				container = cleanText(*sv.Container)
			}
			runtimeKind := "-"
			if sv.Runtime != nil {
				runtimeKind = cleanText(*sv.Runtime)
			}
			line := "  opencode buffer " + cleanText(b.BufferID) +
				" valid=" + yesNo(b.Valid) +
				" workspace=" + nullableText(b.WorkspaceID) +
				" context=" + nullableText(b.Context) +
				" container=" + container +
				" runtime=" + runtimeKind +
				" mounts=" + strconv.Itoa(len(b.Mounts)) +
				" selected=" + strconv.Itoa(len(b.SelectedMounts)) +
				" read-only=" + strconv.Itoa(b.Privacy.ReadOnlyMounts) +
				" auth-path=" + yesNo(b.Privacy.AuthPathPresent) +
				" auth-ro=" + privacyFlagText(b.Privacy.AuthMountRo) +
				" auth-deny=" + privacyFlagText(b.Privacy.AuthMountDeny)
			lines = append(lines, line)
			if len(b.InvalidReasons) > 0 {
				lines = append(lines, "    invalid: "+cleanJoin(b.InvalidReasons))
			}
		}
		if oc.Legacy != nil {
			lg := oc.Legacy
			sv := lg.Server
			container := "-"
			if sv.Container != nil {
				container = cleanText(*sv.Container)
			}
			runtimeKind := "-"
			if sv.Runtime != nil {
				runtimeKind = cleanText(*sv.Runtime)
			}
			lines = append(lines, "  opencode legacy: "+cleanText(lg.Path)+
				" valid="+yesNo(lg.Valid)+
				" container="+container+
				" runtime="+runtimeKind+
				" read-only="+strconv.Itoa(lg.Privacy.ReadOnlyMounts)+
				" auth-path="+yesNo(lg.Privacy.AuthPathPresent)+
				" auth-ro="+privacyFlagText(lg.Privacy.AuthMountRo)+
				" auth-deny="+privacyFlagText(lg.Privacy.AuthMountDeny))
			if len(lg.InvalidReasons) > 0 {
				lines = append(lines, "    invalid: "+cleanJoin(lg.InvalidReasons))
			}
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// ---- Entry point ----

// Main is the Go entry point for bin/trich-contexts.
func Main(argv []string, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	args := []string{}
	if len(argv) > 1 {
		args = argv[1:]
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	env := contextsEnvMap(environ)
	defaultRoot := contextsDefaultRoot(env)
	opts, perr := contextsParseArgsWithDefault(args, cwd, filepath.Join(defaultRoot, "out"))
	if perr != nil {
		code := 2
		var ce *contextsCLIError
		if errors.As(perr, &ce) {
			code = ce.code
		}
		fmt.Fprintf(stderr, "trich-contexts: %s\n", perr.Error())
		return code
	}
	if opts.help {
		io.WriteString(stdout, contextsUsage(filepath.Join(defaultRoot, "out")))
		return 0
	}
	result, serr := runScan(opts, env)
	if serr != nil {
		code := 1
		var ce *contextsCLIError
		if errors.As(serr, &ce) {
			code = ce.code
		}
		fmt.Fprintf(stderr, "trich-contexts: %s\n", serr.Error())
		return code
	}
	if opts.json {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "trich-contexts: %s\n", err.Error())
			return 1
		}
		_, _ = io.Copy(stdout, &buf)
		return 0
	}
	io.WriteString(stdout, renderHuman(result))
	return 0
}

func contextsParseArgsWithDefault(argv []string, cwd, defaultScanRoot string) (contextsOpts, error) {
	opts := contextsOpts{}
	need := func(i int, arg string) (string, error) {
		if i+1 >= len(argv) {
			return "", contextsErr("missing value for "+arg, 2)
		}
		return argv[i+1], nil
	}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--help" || arg == "-h" {
			opts.help = true
			continue
		}
		if arg == "--json" {
			opts.json = true
			continue
		}
		if arg == "--live" {
			opts.live = true
			continue
		}
		if arg == "--root" {
			v, err := need(i, arg)
			if err != nil {
				return opts, err
			}
			opts.roots = append(opts.roots, resolveFrom(cwd, v))
			i++
			continue
		}
		if arg == "--runtime" {
			if opts.runtime != nil {
				return opts, contextsErr("--runtime may only be given once", 2)
			}
			v, err := need(i, arg)
			if err != nil {
				return opts, err
			}
			r := resolveFrom(cwd, v)
			opts.runtime = &r
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return opts, contextsErr("unknown option: "+arg+" (see --help)", 2)
		}
		return opts, contextsErr("unexpected argument: "+arg+" (see --help)", 2)
	}
	if opts.runtime != nil && len(opts.roots) > 0 {
		return opts, contextsErr("--root and --runtime are mutually exclusive", 2)
	}
	if opts.runtime == nil && len(opts.roots) == 0 {
		opts.roots = append(opts.roots, defaultScanRoot)
	}
	return opts, nil
}

// contextsParseArgsWithDefault parses arguments and applies defaultScanRoot
// when neither --root nor --runtime was given.
