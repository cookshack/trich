package mountscli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// Go port of bin/trich-mounts.mjs. The Node module remains the parity
// reference/oracle; this CLI emits the same JSON schema, human output, errors
// and exit codes while reading no auth/config file contents and executing no
// user code.

const (
	mountsSchema           = "trich-mounts/v1"
	mountsMaxInputBytes    = 1024 * 1024
	mountsMaxExtraEntries  = 256
	mountsMaxMountPathLen  = 4096
	mountsContainerHome    = "/home/matt"
	mountsDefaultExtraEnv  = "TRICH_MOUNTS_EXTRA"
	mountsDefaultRootEnv   = "TRICH_MOUNTS_ROOT"
	mountsBinaryName       = "trich-mounts"
	mountsModeIFMT         = 0o170000
	mountsModeIFREG        = 0o100000
	mountsModePermsSpecial = 0o7777
)

type cliError struct {
	message string
	code    int
}

func (e *cliError) Error() string { return e.message }

func newCliError(message string) error {
	return &cliError{message: message, code: 2}
}

func cliErrorCode(err error, fallback int) int {
	var ce *cliError
	if errors.As(err, &ce) {
		return ce.code
	}
	return fallback
}

type mountsSource struct {
	kind  string
	value string
}

type mountsOpts struct {
	command      string
	json         bool
	help         bool
	work         *string
	home         *string
	dataDir      *string
	authPath     *string
	worktreeDir  *string
	selectedSpec *mountsSource
	extraSources []mountsSource
}

func strPtr(s string) *string { return &s }

func mountsUsage() string {
	return `usage: trich-mounts <candidates|references|mounts|args> [options]

Per-buffer mount candidates and selections mirroring Electron Bred.

commands:
  candidates          candidate dirs plus default selection (default)
  references          opencode references for --selected
  mounts              structured mounts plus docker -v args
  args                docker -v arg tokens only

options:
  --cwd DIR           working directory (required; absolute or ~/)
  --home DIR          home directory (default: $HOME)
  --data-dir DIR      private data dir (default: Electron code-data path)
  --auth-path PATH    auth mount path; never read (default: ~/.local/share/opencode/auth.json)
  --worktree-dir DIR  worktree dir mounted rw at the same path
  --selected VALUE    JSON array, null, or file containing JSON
  --extra-json JSON   extra entries JSON array (repeatable)
  --extra-file FILE   JSON file with extra entries (repeatable)
  --extra VALUE       JSON array or JSON file (repeatable; alias)
  --json              stable JSON output (schema ` + mountsSchema + `)
  --help, -h          show this help

TRICH_MOUNTS_EXTRA (JSON) supplies extras when no extra flag is given.
Input files must be regular, owned, non-symlink, non-hardlinked files.
Auth/config file contents are never read; errors exit 2.
`
}

func parseMountsArgs(argv []string) (*mountsOpts, error) {
	opts := &mountsOpts{}
	commands := map[string]bool{
		"candidates": true,
		"references": true,
		"mounts":     true,
		"args":       true,
	}
	need := func(i int, arg string) (string, error) {
		if i+1 >= len(argv) {
			return "", newCliError("missing value for " + arg)
		}
		return argv[i+1], nil
	}

	for i := 0; i < len(argv); i++ {
		arg := argv[i]

		switch {
		case arg == "--help" || arg == "-h":
			opts.help = true
			continue
		case arg == "--json":
			opts.json = true
			continue
		case arg == "--cwd":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.work = strPtr(v)
			i++
			continue
		case arg == "--home":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.home = strPtr(v)
			i++
			continue
		case arg == "--data-dir":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.dataDir = strPtr(v)
			i++
			continue
		case arg == "--auth-path":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.authPath = strPtr(v)
			i++
			continue
		case arg == "--worktree-dir":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.worktreeDir = strPtr(v)
			i++
			continue
		case arg == "--selected":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.selectedSpec = &mountsSource{kind: "auto", value: v}
			i++
			continue
		case arg == "--selected-file":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.selectedSpec = &mountsSource{kind: "file", value: v}
			i++
			continue
		case arg == "--extra-json" || arg == "--extras-json":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.extraSources = append(opts.extraSources, mountsSource{kind: "json", value: v})
			i++
			continue
		case arg == "--extra-file" || arg == "--extras-file":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.extraSources = append(opts.extraSources, mountsSource{kind: "file", value: v})
			i++
			continue
		case arg == "--extra" || arg == "--extras":
			v, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.extraSources = append(opts.extraSources, mountsSource{kind: "auto", value: v})
			i++
			continue
		case strings.HasPrefix(arg, "-"):
			return nil, newCliError("unknown option: " + arg + " (see --help)")
		default:
			if opts.command != "" {
				return nil, newCliError("unexpected argument: " + arg + " (see --help)")
			}
			if arg == "help" {
				opts.help = true
				continue
			}
			if !commands[arg] {
				return nil, newCliError("unknown command: " + arg + " (see --help)")
			}
			opts.command = arg
		}
	}
	if opts.command == "" {
		opts.command = "candidates"
	}
	return opts, nil
}

func envMap(environ []string) map[string]string {
	out := make(map[string]string, len(environ))
	for _, entry := range environ {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			out[entry[:i]] = entry[i+1:]
		}
	}
	return out
}

func mountsContainerHomePath() string { return mountsContainerHome }

func mountsContainerAuthPath() string {
	return mountsContainerHomePath() + "/.local/share/opencode/auth.json"
}

func resolveHome(home string, env map[string]string) string {
	if home != "" {
		return home
	}
	if h := env["HOME"]; h != "" {
		return h
	}
	return mountsContainerHomePath()
}

// mountsNormal mirrors JS normal(dir): strip exactly one trailing '/'.
func mountsNormal(dir string) string {
	if strings.HasSuffix(dir, "/") {
		return dir[:len(dir)-1]
	}
	return dir
}

func expandTilde(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return home + path[1:]
	}
	return path
}

func mountsHasControl(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] <= 0x1f || text[i] == 0x7f {
			return true
		}
	}
	return false
}

func mountsJSStringLen(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		if size <= 0 {
			size = 1
		}
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
		s = s[size:]
	}
	return n
}

func validateMountPath(raw, label, home string) (string, error) {
	if raw == "" {
		return "", newCliError(label + ": path must be a non-empty string")
	}
	if mountsJSStringLen(raw) > mountsMaxMountPathLen {
		return "", newCliError(label + ": path is too long")
	}
	p := expandTilde(raw, home)
	if mountsHasControl(p) {
		return "", newCliError(label + ": path contains control characters")
	}
	if strings.Contains(p, ":") {
		return "", newCliError(label + ": path contains ':' which is unsafe in docker -v mount arguments")
	}
	if !strings.HasPrefix(p, "/") {
		return "", newCliError(label + ": path must be absolute or start with ~/")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", newCliError(label + `: path must not contain ".." segments`)
		}
	}
	p = mountsNormal(p)
	if p == "" || p == "/" {
		return "", newCliError(label + ": path cannot be the filesystem root")
	}
	return p, nil
}

func mountsResolvePath(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}
	if cwd == "" {
		cwd = "."
	}
	return filepath.Clean(filepath.Join(cwd, p))
}

func resolveInputPath(raw, label, home, cwd string) (string, error) {
	if raw == "" {
		return "", newCliError(label + ": path must be a non-empty string")
	}
	p := expandTilde(raw, home)
	if mountsHasControl(p) {
		return "", newCliError(label + ": path contains control characters")
	}
	return mountsResolvePath(cwd, p), nil
}

type mountsStat struct {
	dev   uint64
	ino   uint64
	mode  uint32
	nlink uint64
	uid   uint32
	size  int64
}

func statFromSyscall(st *syscall.Stat_t) mountsStat {
	return mountsStat{
		dev:   uint64(st.Dev),
		ino:   uint64(st.Ino),
		mode:  uint32(st.Mode),
		nlink: uint64(st.Nlink),
		uid:   uint32(st.Uid),
		size:  int64(st.Size),
	}
}

func mountsErrnoCode(err error) string {
	if err == nil {
		return "error"
	}
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return "error"
	}
	switch errno {
	case syscall.EPERM:
		return "EPERM"
	case syscall.ENOENT:
		return "ENOENT"
	case syscall.ESRCH:
		return "ESRCH"
	case syscall.EINTR:
		return "EINTR"
	case syscall.EIO:
		return "EIO"
	case syscall.ENXIO:
		return "ENXIO"
	case syscall.E2BIG:
		return "E2BIG"
	case syscall.ENOEXEC:
		return "ENOEXEC"
	case syscall.EBADF:
		return "EBADF"
	case syscall.ECHILD:
		return "ECHILD"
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
	case syscall.EXDEV:
		return "EXDEV"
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
	case syscall.ENOTTY:
		return "ENOTTY"
	case syscall.ETXTBSY:
		return "ETXTBSY"
	case syscall.EFBIG:
		return "EFBIG"
	case syscall.ENOSPC:
		return "ENOSPC"
	case syscall.ESPIPE:
		return "ESPIPE"
	case syscall.EROFS:
		return "EROFS"
	case syscall.EMLINK:
		return "EMLINK"
	case syscall.EPIPE:
		return "EPIPE"
	case syscall.EDOM:
		return "EDOM"
	case syscall.ERANGE:
		return "ERANGE"
	case syscall.EDEADLK:
		return "EDEADLK"
	case syscall.ENAMETOOLONG:
		return "ENAMETOOLONG"
	case syscall.ENOLCK:
		return "ENOLCK"
	case syscall.ENOSYS:
		return "ENOSYS"
	case syscall.ENOTEMPTY:
		return "ENOTEMPTY"
	case syscall.ELOOP:
		return "ELOOP"
	case syscall.EOVERFLOW:
		return "EOVERFLOW"
	default:
		return fmt.Sprintf("E%d", int(errno))
	}
}

func currentUid() int { return os.Geteuid() }

func modeOct(mode uint32) string {
	return fmt.Sprintf("0o%04o", mode&mountsModePermsSpecial)
}

func unsafeMode(mode uint32) bool {
	return mode&0o022 != 0 || mode&0o7000 != 0
}

type mountsIdentity struct {
	dev uint64
	ino uint64
}

func authIdentity(path string) *mountsIdentity {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err == nil {
		m := statFromSyscall(&st)
		return &mountsIdentity{dev: m.dev, ino: m.ino}
	}
	if err := syscall.Lstat(path, &st); err == nil {
		m := statFromSyscall(&st)
		return &mountsIdentity{dev: m.dev, ino: m.ino}
	}
	return nil
}

func readInputFile(path, label, forbiddenAuth, cwd string) (string, error) {
	if forbiddenAuth != "" &&
		mountsResolvePath(cwd, path) == mountsResolvePath(cwd, forbiddenAuth) {
		return "", newCliError(label + ": refusing to read auth path")
	}
	var preStat syscall.Stat_t
	if err := syscall.Lstat(path, &preStat); err != nil {
		return "", newCliError(label + ": cannot read " + path + " (" + mountsErrnoCode(err) + ")")
	}
	pre := statFromSyscall(&preStat)
	if pre.mode&syscall.S_IFMT == syscall.S_IFLNK {
		return "", newCliError(label + ": refusing symlink input: " + path)
	}
	if pre.mode&mountsModeIFMT != mountsModeIFREG {
		return "", newCliError(label + ": not a regular file: " + path)
	}
	if int(pre.uid) != currentUid() {
		return "", newCliError(label + ": not owned by current user: " + path)
	}
	if unsafeMode(pre.mode) {
		return "", newCliError(label + ": unsafe file mode " + modeOct(pre.mode) + ": " + path)
	}
	if pre.size > mountsMaxInputBytes {
		return "", newCliError(label + ": file too large (> " + strconv.Itoa(mountsMaxInputBytes) + " bytes): " + path)
	}
	if forbiddenAuth != "" {
		if aid := authIdentity(forbiddenAuth); aid != nil &&
			pre.dev == aid.dev && pre.ino == aid.ino {
			return "", newCliError(label + ": refusing to read auth path")
		}
	}

	fd := -1
	for {
		var err error
		fd, err = syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			if mountsErrnoCode(err) == "ELOOP" {
				return "", newCliError(label + ": refusing symlink input: " + path)
			}
			return "", newCliError(label + ": cannot read " + path + " (" + mountsErrnoCode(err) + ")")
		}
		break
	}
	defer syscall.Close(fd)

	var fstStat syscall.Stat_t
	if err := syscall.Fstat(fd, &fstStat); err != nil {
		return "", newCliError(label + ": cannot read " + path + " (" + mountsErrnoCode(err) + ")")
	}
	fst := statFromSyscall(&fstStat)
	if fst.mode&mountsModeIFMT != mountsModeIFREG {
		return "", newCliError(label + ": not a regular file: " + path)
	}
	if pre.dev != fst.dev || pre.ino != fst.ino {
		return "", newCliError(label + ": file changed during validation: " + path)
	}
	if int(fst.uid) != currentUid() {
		return "", newCliError(label + ": not owned by current user: " + path)
	}
	if unsafeMode(fst.mode) {
		return "", newCliError(label + ": unsafe file mode " + modeOct(fst.mode) + ": " + path)
	}
	if fst.nlink > 1 {
		return "", newCliError(label + ": refusing hardlinked input file: " + path)
	}
	if fst.size > mountsMaxInputBytes {
		return "", newCliError(label + ": file too large (> " + strconv.Itoa(mountsMaxInputBytes) + " bytes): " + path)
	}
	if forbiddenAuth != "" {
		if mountsResolvePath(cwd, path) == mountsResolvePath(cwd, forbiddenAuth) {
			return "", newCliError(label + ": refusing to read auth path")
		}
		if aid := authIdentity(forbiddenAuth); aid != nil &&
			fst.dev == aid.dev && fst.ino == aid.ino {
			return "", newCliError(label + ": refusing to read auth path")
		}
	}

	buf := make([]byte, mountsMaxInputBytes+1)
	total := 0
	for total <= mountsMaxInputBytes {
		n, err := syscall.Read(fd, buf[total:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return "", &cliError{message: label + ": cannot read " + path + " (" + mountsErrnoCode(err) + ")", code: 1}
		}
		if n <= 0 {
			break
		}
		total += n
	}
	if total > mountsMaxInputBytes {
		return "", newCliError(label + ": file too large (> " + strconv.Itoa(mountsMaxInputBytes) + " bytes): " + path)
	}
	data := buf[:total]
	if bytes.IndexByte(data, 0) >= 0 {
		return "", newCliError(label + ": refusing binary input: " + path)
	}
	if !utf8.Valid(data) {
		return "", newCliError(label + ": file is not valid UTF-8: " + path)
	}
	if len(data) >= 3 && data[0] == 0xef && data[1] == 0xbb && data[2] == 0xbf {
		data = data[3:]
	}
	return string(data), nil
}

func parseMountsJSON(text, source string, allowNull bool) ([]any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return nil, newCliError("invalid JSON in " + source)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, newCliError("invalid JSON in " + source)
	}
	if parsed == nil {
		if allowNull {
			return nil, nil
		}
		return nil, newCliError(source + " must be a JSON array")
	}
	arr, ok := parsed.([]any)
	if !ok {
		return nil, newCliError(source + " must be a JSON array")
	}
	return arr, nil
}

func normalizeMountFlag(value any, label string) (int, error) {
	switch v := value.(type) {
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case json.Number:
		f, err := strconv.ParseFloat(string(v), 64)
		if err == nil && (f == 0 || f == 1) {
			if f == 0 {
				return 0, nil
			}
			return 1, nil
		}
	case float64:
		if v == 0 || v == 1 {
			if v == 0 {
				return 0, nil
			}
			return 1, nil
		}
	case int:
		if v == 0 || v == 1 {
			return v, nil
		}
	}
	return 0, newCliError(label + ": expected 0/1 or boolean")
}

type mountsExtraEntry struct {
	path  string
	ro    int
	value int
}

func validateMountsExtras(entries []any, source, home string) ([]mountsExtraEntry, error) {
	if len(entries) > mountsMaxExtraEntries {
		return nil, newCliError(source + ": too many entries (max " + strconv.Itoa(mountsMaxExtraEntries) + ")")
	}
	out := make([]mountsExtraEntry, 0, len(entries))
	for i, item := range entries {
		label := source + "[" + strconv.Itoa(i) + "]"
		if s, ok := item.(string); ok {
			p, err := validateMountPath(s, label, home)
			if err != nil {
				return nil, err
			}
			out = append(out, mountsExtraEntry{path: p, ro: 0, value: 1})
			continue
		}
		if obj, ok := item.(map[string]any); ok {
			if pathVal, ok := obj["path"].(string); ok {
				p, err := validateMountPath(pathVal, label+".path", home)
				if err != nil {
					return nil, err
				}
				entry := mountsExtraEntry{path: p, ro: 0, value: 1}
				if rv, present := obj["ro"]; present {
					flag, err := normalizeMountFlag(rv, label+".ro")
					if err != nil {
						return nil, err
					}
					entry.ro = flag
				}
				if vv, present := obj["value"]; present {
					flag, err := normalizeMountFlag(vv, label+".value")
					if err != nil {
						return nil, err
					}
					entry.value = flag
				}
				out = append(out, entry)
				continue
			}
		}
		return nil, newCliError(label + ": expected path string or object with string path")
	}
	return out, nil
}

func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\ufeff'
	})
}

func loadExtras(opts *mountsOpts, home, authPath string, env map[string]string, cwd string) ([]mountsExtraEntry, error) {
	all := []mountsExtraEntry{}
	if len(opts.extraSources) > 0 {
		for _, src := range opts.extraSources {
			var entries []any
			var source string
			var err error
			switch {
			case src.kind == "json":
				source = "--extra-json"
				entries, err = parseMountsJSON(src.value, source, false)
			case src.kind == "auto" && strings.HasPrefix(jsTrim(src.value), "["):
				source = "--extra"
				entries, err = parseMountsJSON(src.value, source, false)
			case src.kind == "file" || src.kind == "auto":
				label := "--extra"
				if src.kind == "file" {
					label = "--extra-file"
				}
				var path string
				path, err = resolveInputPath(src.value, label, home, cwd)
				if err != nil {
					return nil, err
				}
				var text string
				text, err = readInputFile(path, label, authPath, cwd)
				if err != nil {
					return nil, err
				}
				source = label + " " + path
				entries, err = parseMountsJSON(text, source, false)
			}
			if err != nil {
				return nil, err
			}
			validated, err := validateMountsExtras(entries, source, home)
			if err != nil {
				return nil, err
			}
			all = append(all, validated...)
		}
		return all, nil
	}
	if raw := env[mountsDefaultExtraEnv]; jsTrim(raw) != "" {
		entries, err := parseMountsJSON(raw, mountsDefaultExtraEnv, false)
		if err != nil {
			return nil, err
		}
		return validateMountsExtras(entries, mountsDefaultExtraEnv, home)
	}
	return all, nil
}

func loadSelected(spec *mountsSource, home, authPath, cwd string) ([]string, error) {
	if spec == nil {
		return nil, nil
	}
	var parsed []any
	var err error
	if spec.kind == "file" {
		path, err := resolveInputPath(spec.value, "--selected-file", home, cwd)
		if err != nil {
			return nil, err
		}
		text, err := readInputFile(path, "--selected-file", authPath, cwd)
		if err != nil {
			return nil, err
		}
		source := "--selected-file " + path
		parsed, err = parseMountsJSON(text, source, true)
		if err != nil {
			return nil, err
		}
	} else if jsTrim(spec.value) == "null" {
		return nil, nil
	} else if strings.HasPrefix(jsTrim(spec.value), "[") {
		parsed, err = parseMountsJSON(spec.value, "--selected", false)
		if err != nil {
			return nil, err
		}
	} else {
		path, err := resolveInputPath(spec.value, "--selected", home, cwd)
		if err != nil {
			return nil, err
		}
		text, err := readInputFile(path, "--selected", authPath, cwd)
		if err != nil {
			return nil, err
		}
		source := "--selected " + path
		parsed, err = parseMountsJSON(text, source, true)
		if err != nil {
			return nil, err
		}
	}
	if parsed == nil {
		return nil, nil
	}
	out := make([]string, 0, len(parsed))
	for i, item := range parsed {
		s, ok := item.(string)
		if !ok {
			return nil, newCliError("--selected[" + strconv.Itoa(i) + "]: path must be a string")
		}
		label := "--selected[" + strconv.Itoa(i) + "]"
		p, err := validateMountPath(s, label, home)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

type mountSpec struct {
	src   string
	ro    int
	value int
}

func builtinMounts(home string, env map[string]string) []mountSpec {
	home = resolveHome(home, env)
	return []mountSpec{
		{src: home + "/fresh/main", ro: 0, value: 1},
		{src: home + "/src/review", ro: 0, value: 1},
		{src: home + "/src/review2", ro: 0, value: 1},
		{src: home + "/src/trich", ro: 0, value: 1},
		{src: home + "/src/uoc", ro: 0, value: 1},
		{src: home + "/src/bin", ro: 0, value: 1},
		{src: home + "/src/conventions", ro: 0, value: 1},
		{src: home + "/sessions", ro: 0, value: 1},
		{src: home + "/alts/main/openvas/plugins", ro: 1, value: 1},
		{src: home + "/alts/main/gvm/cert-data", ro: 1, value: 1},
		{src: home + "/alts/main/gvm/scap-data", ro: 1, value: 1},
		{src: home + "/alts/main/gvm/data-objects/gvmd/22.04", ro: 1, value: 1},
		{src: home + "/src/opencode", ro: 1, value: 1},
	}
}

func mountsExtras(home string, added []mountsExtraEntry, env map[string]string) []mountSpec {
	home = resolveHome(home, env)
	out := make([]mountSpec, 0, 13+len(added))
	seen := map[string]bool{}
	for _, m := range builtinMounts(home, env) {
		ro := 0
		if m.ro != 0 {
			ro = 1
		}
		value := 0
		if m.value != 0 {
			value = 1
		}
		e := mountSpec{src: mountsNormal(m.src), ro: ro, value: value}
		seen[e.src] = true
		out = append(out, e)
	}
	for _, m := range added {
		src := mountsNormal(expandTilde(m.path, home))
		if seen[src] {
			continue
		}
		seen[src] = true
		ro := 0
		if m.ro != 0 {
			ro = 1
		}
		value := 0
		if m.value != 0 {
			value = 1
		}
		out = append(out, mountSpec{src: src, ro: ro, value: value})
	}
	return out
}

func existsPath(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func labelFor(home, src string) string {
	if strings.HasPrefix(src, home+"/") {
		return "~" + src[len(home):]
	}
	return src
}

func refName(home, src string) string {
	rel := src
	if strings.HasPrefix(src, home+"/") {
		rel = src[len(home)+1:]
	}
	return strings.Join(strings.Split(rel, "/"), "-")
}

func picked(selected []string, m mountSpec) bool {
	if selected == nil {
		return m.value != 0
	}
	for _, s := range selected {
		if s == m.src {
			return true
		}
	}
	return false
}

func argFor(m mountSpec, dest string, ro int) string {
	if dest == "" {
		dest = m.src
	}
	arg := m.src + ":" + dest
	if ro != 0 {
		arg += ":ro"
	}
	return arg
}

type mountsCandidate struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Ro    int    `json:"ro"`
	Value int    `json:"value"`
}

func candidateList(workingDir, home string, env map[string]string, added []mountsExtraEntry) []mountsCandidate {
	home = resolveHome(home, env)
	workingDir = mountsNormal(workingDir)
	out := make([]mountsCandidate, 0)
	for _, m := range mountsExtras(home, added, env) {
		if !existsPath(m.src) {
			continue
		}
		if m.src == workingDir {
			continue
		}
		out = append(out, mountsCandidate{
			Path:  m.src,
			Label: labelFor(home, m.src),
			Ro:    m.ro,
			Value: m.value,
		})
	}
	return out
}

func defaultSelection(candidates []mountsCandidate) []string {
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if c.Value != 0 {
			out = append(out, c.Path)
		}
	}
	return out
}

type mountsReferenceValue struct {
	Path        string `json:"path"`
	Description string `json:"description"`
}

type mountRefEntry struct {
	name        string
	path        string
	description string
}

type mountsReferencesMap struct {
	entries []mountRefEntry
	index   map[string]int
}

func newMountsReferences() mountsReferencesMap {
	return mountsReferencesMap{entries: []mountRefEntry{}, index: map[string]int{}}
}

func (r *mountsReferencesMap) set(name, path, desc string) {
	if i, ok := r.index[name]; ok {
		r.entries[i].path = path
		r.entries[i].description = desc
		return
	}
	r.index[name] = len(r.entries)
	r.entries = append(r.entries, mountRefEntry{name: name, path: path, description: desc})
}

func compactJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// jsArrayIndex reports whether name is an ECMAScript canonical array index
// property key (0..2^32-2 without leading zeros); such keys enumerate first in
// ascending numeric order for plain JS objects.
func jsArrayIndex(name string) (uint64, bool) {
	if name == "" || len(name) > 10 {
		return 0, false
	}
	if len(name) > 1 && name[0] == '0' {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= 4294967295 {
		return 0, false
	}
	return n, true
}

func (r mountsReferencesMap) orderedEntries() []mountRefEntry {
	var indexed []mountRefEntry
	out := make([]mountRefEntry, 0, len(r.entries))
	for _, e := range r.entries {
		if _, ok := jsArrayIndex(e.name); ok {
			indexed = append(indexed, e)
		} else {
			out = append(out, e)
		}
	}
	sort.SliceStable(indexed, func(i, j int) bool {
		a, _ := jsArrayIndex(indexed[i].name)
		b, _ := jsArrayIndex(indexed[j].name)
		return a < b
	})
	return append(indexed, out...)
}

func (r mountsReferencesMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range r.orderedEntries() {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := compactJSON(e.name)
		if err != nil {
			return nil, err
		}
		vb, err := compactJSON(mountsReferenceValue{Path: e.path, Description: e.description})
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func referencesFor(selected []string, workingDir, home string, env map[string]string, added []mountsExtraEntry) mountsReferencesMap {
	home = resolveHome(home, env)
	workingDir = mountsNormal(workingDir)
	refs := newMountsReferences()
	for _, m := range mountsExtras(home, added, env) {
		if !existsPath(m.src) {
			continue
		}
		if m.src == workingDir {
			continue
		}
		if !picked(selected, m) {
			continue
		}
		desc := "Writable directory mounted into the agent container for this session."
		if m.ro != 0 {
			desc = "Read-only directory mounted into the agent container for this session."
		}
		refs.set(refName(home, m.src), m.src, desc)
	}
	return refs
}

type mountsMount struct {
	Src  string `json:"src"`
	Dest string `json:"dest"`
	Ro   int    `json:"ro"`
	Arg  string `json:"arg"`
}

type mountsMountEntry struct {
	src  string
	dest string
	ro   int
}

func mountList(workingDir, dataDir, authPath string, selected []string, home string, env map[string]string, worktreeDir *string, added []mountsExtraEntry) []mountsMount {
	home = resolveHome(home, env)
	workingDir = mountsNormal(workingDir)
	list := []mountsMountEntry{{src: workingDir}}
	for _, m := range mountsExtras(home, added, env) {
		if !existsPath(m.src) {
			continue
		}
		if m.src == workingDir {
			continue
		}
		if !picked(selected, m) {
			continue
		}
		list = append(list, mountsMountEntry{src: m.src, ro: m.ro})
	}
	list = append(list, infraMounts(home, dataDir, authPath, env, worktreeDir, workingDir)...)
	out := make([]mountsMount, 0, len(list))
	for _, m := range list {
		dest := m.dest
		if dest == "" {
			dest = m.src
		}
		ro := 0
		if m.ro != 0 {
			ro = 1
		}
		out = append(out, mountsMount{
			Src:  m.src,
			Dest: dest,
			Ro:   ro,
			Arg:  argFor(mountSpec{src: m.src}, dest, ro),
		})
	}
	return out
}

func infraMounts(home, dataDir, authPath string, env map[string]string, worktreeDir *string, workingDir string) []mountsMountEntry {
	list := []mountsMountEntry{
		{src: home + "/.gitignore", dest: mountsContainerHomePath() + "/.gitignore", ro: 1},
		{src: dataDir, dest: mountsContainerHomePath() + "/.local/share/opencode"},
		{src: authPath, dest: mountsContainerAuthPath(), ro: 1},
	}
	if worktreeDir != nil && *worktreeDir != "" {
		list = append(list, mountsMountEntry{src: *worktreeDir})
	}
	configFile := home + "/.config/opencode/opencode.json"
	if existsPath(configFile) {
		list = append(list, mountsMountEntry{
			src:  configFile,
			dest: mountsContainerHomePath() + "/.config/opencode/opencode.json",
			ro:   1,
		})
	}
	if workingDir != "" && existsPath(workingDir+"/agents") {
		list = append(list, mountsMountEntry{
			src:  workingDir + "/agents",
			dest: mountsContainerHomePath() + "/.config/opencode/agent",
			ro:   1,
		})
	}
	return list
}

type mountsCandidatesResult struct {
	Schema           string            `json:"schema"`
	Command          string            `json:"command"`
	Home             string            `json:"home"`
	WorkingDir       string            `json:"workingDir"`
	Candidates       []mountsCandidate `json:"candidates"`
	DefaultSelection []string          `json:"defaultSelection"`
}

type mountsReferencesResult struct {
	Schema     string              `json:"schema"`
	Command    string              `json:"command"`
	Home       string              `json:"home"`
	WorkingDir string              `json:"workingDir"`
	Selected   []string            `json:"selected"`
	References mountsReferencesMap `json:"references"`
}

type mountsMountsResult struct {
	Schema      string        `json:"schema"`
	Command     string        `json:"command"`
	Home        string        `json:"home"`
	WorkingDir  string        `json:"workingDir"`
	DataDir     string        `json:"dataDir"`
	AuthPath    string        `json:"authPath"`
	WorktreeDir *string       `json:"worktreeDir"`
	Selected    []string      `json:"selected"`
	Mounts      []mountsMount `json:"mounts"`
	Args        []string      `json:"args"`
}

type mountsComputed struct {
	command string
	result  any
}

func mountsRepoRoot(env map[string]string) string {
	if r := env[mountsDefaultRootEnv]; r != "" {
		if abs, err := filepath.Abs(r); err == nil {
			return abs
		}
		return filepath.Clean(r)
	}
	hasVersion := func(dir string) bool {
		fi, err := os.Stat(filepath.Join(dir, "docker", "opencode", "opencode-version.json"))
		return err == nil && !fi.IsDir()
	}
	if exe, err := os.Executable(); err == nil {
		if real, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = real
		}
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == ".build" && filepath.Base(filepath.Dir(dir)) == "logic-go" {
			return filepath.Dir(filepath.Dir(dir))
		}
		for d := dir; ; {
			if hasVersion(d) {
				return d
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		for d := cwd; ; {
			if hasVersion(d) {
				return d
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
		return cwd
	}
	return "."
}

func defaultDataDir(workingDir, home, root string) (string, error) {
	versionFile := filepath.Join(root, "docker", "opencode", "opencode-version.json")
	var version string
	if data, err := os.ReadFile(versionFile); err == nil {
		var parsed any
		if jerr := json.Unmarshal(data, &parsed); jerr == nil {
			if obj, ok := parsed.(map[string]any); ok {
				if v, ok := obj["version"].(string); ok && v != "" {
					version = v
				}
			}
		}
	}
	if version == "" {
		return "", newCliError("missing --data-dir and cannot resolve OpenCode version from " + versionFile)
	}
	return validateMountPath(home+"/.local/state/trich/code-data-"+version+workingDir, "--data-dir default", home)
}

func computeMounts(opts *mountsOpts, env map[string]string, cwd string) (*mountsComputed, error) {
	baseHome := env["HOME"]
	if baseHome == "" {
		baseHome = mountsContainerHomePath()
	}
	homeLabel := "HOME"
	homeRaw := baseHome
	if opts.home != nil {
		homeLabel = "--home"
		homeRaw = *opts.home
	}
	home, err := validateMountPath(homeRaw, homeLabel, baseHome)
	if err != nil {
		return nil, err
	}
	if opts.work == nil {
		return nil, newCliError("missing --cwd DIR")
	}
	workingDir, err := validateMountPath(*opts.work, "--cwd", home)
	if err != nil {
		return nil, err
	}
	var authPath string
	if opts.authPath != nil {
		authPath, err = validateMountPath(*opts.authPath, "--auth-path", home)
	} else {
		authPath, err = validateMountPath(home+"/.local/share/opencode/auth.json", "--auth-path default", home)
	}
	if err != nil {
		return nil, err
	}
	var worktreeDir *string
	if opts.worktreeDir != nil {
		v, err := validateMountPath(*opts.worktreeDir, "--worktree-dir", home)
		if err != nil {
			return nil, err
		}
		worktreeDir = &v
	}
	added, err := loadExtras(opts, home, authPath, env, cwd)
	if err != nil {
		return nil, err
	}
	selected, err := loadSelected(opts.selectedSpec, home, authPath, cwd)
	if err != nil {
		return nil, err
	}

	if opts.command == "candidates" {
		candidates := candidateList(workingDir, home, env, added)
		return &mountsComputed{command: "candidates", result: &mountsCandidatesResult{
			Schema:           mountsSchema,
			Command:          "candidates",
			Home:             home,
			WorkingDir:       workingDir,
			Candidates:       candidates,
			DefaultSelection: defaultSelection(candidates),
		}}, nil
	}
	if opts.command == "references" {
		refs := referencesFor(selected, workingDir, home, env, added)
		return &mountsComputed{command: "references", result: &mountsReferencesResult{
			Schema:     mountsSchema,
			Command:    "references",
			Home:       home,
			WorkingDir: workingDir,
			Selected:   selected,
			References: refs,
		}}, nil
	}
	var dataDir string
	if opts.dataDir != nil {
		dataDir, err = validateMountPath(*opts.dataDir, "--data-dir", home)
	} else {
		dataDir, err = defaultDataDir(workingDir, home, mountsRepoRoot(env))
	}
	if err != nil {
		return nil, err
	}
	mounts := mountList(workingDir, dataDir, authPath, selected, home, env, worktreeDir, added)
	args := make([]string, 0, len(mounts)*2)
	for _, m := range mounts {
		args = append(args, "-v", m.Arg)
	}
	return &mountsComputed{command: opts.command, result: &mountsMountsResult{
		Schema:      mountsSchema,
		Command:     opts.command,
		Home:        home,
		WorkingDir:  workingDir,
		DataDir:     dataDir,
		AuthPath:    authPath,
		WorktreeDir: worktreeDir,
		Selected:    selected,
		Mounts:      mounts,
		Args:        args,
	}}, nil
}

func cleanText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c <= 0x1f || c == 0x7f {
			b.WriteByte(' ')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func renderCandidates(result *mountsCandidatesResult) string {
	lines := make([]string, 0, len(result.Candidates)+len(result.DefaultSelection))
	for _, c := range result.Candidates {
		lines = append(lines, "candidate "+cleanText(c.Path)+" label="+cleanText(c.Label)+
			" ro="+strconv.Itoa(c.Ro)+" value="+strconv.Itoa(c.Value))
	}
	for _, p := range result.DefaultSelection {
		lines = append(lines, "default "+cleanText(p))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderReferences(result *mountsReferencesResult) string {
	entries := result.References.orderedEntries()
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		kind := "writable"
		if strings.HasPrefix(e.description, "Read-only") {
			kind = "read-only"
		}
		lines = append(lines, "reference "+cleanText(e.name)+" "+cleanText(e.path)+" "+kind)
	}
	if len(lines) == 0 {
		return "no references\n"
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderMounts(result *mountsMountsResult) string {
	lines := make([]string, 0, len(result.Mounts))
	for _, m := range result.Mounts {
		lines = append(lines, "mount "+cleanText(m.Src)+" -> "+cleanText(m.Dest)+" ro="+strconv.Itoa(m.Ro))
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderArgs(result *mountsMountsResult) string {
	var b strings.Builder
	for _, line := range result.Args {
		b.WriteString(cleanText(line))
		b.WriteByte('\n')
	}
	return b.String()
}

// jsJSONLineSeparators matches JS JSON.stringify by leaving U+2028/U+2029
// literal; encoding/json always escapes them. Only an odd run of backslashes
// marks an active JSON escape (even runs encode literal backslashes).
func jsJSONLineSeparators(s string) string {
	if !strings.Contains(s, "\\u202") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '\\' {
			j++
		}
		n := j - i
		if n%2 == 1 && j+5 <= len(s) && s[j] == 'u' &&
			(s[j+1:j+5] == "2028" || s[j+1:j+5] == "2029") {
			for k := 0; k < n-1; k++ {
				b.WriteByte('\\')
			}
			if s[j+1:j+5] == "2028" {
				b.WriteRune('\u2028')
			} else {
				b.WriteRune('\u2029')
			}
			i = j + 5
			continue
		}
		b.WriteString(s[i:j])
		i = j
	}
	return b.String()
}

func renderJSON(result any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		return "", err
	}
	return jsJSONLineSeparators(b.String()), nil
}

func renderHuman(c *mountsComputed) string {
	switch c.command {
	case "candidates":
		return renderCandidates(c.result.(*mountsCandidatesResult))
	case "references":
		return renderReferences(c.result.(*mountsReferencesResult))
	case "mounts":
		return renderMounts(c.result.(*mountsMountsResult))
	default:
		return renderArgs(c.result.(*mountsMountsResult))
	}
}

// Main is the Go entry point for bin/trich-mounts.
func Main(argv []string, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	args := []string{}
	if len(argv) > 1 {
		args = argv[1:]
	}
	opts, err := parseMountsArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s\n", mountsBinaryName, err.Error())
		return cliErrorCode(err, 2)
	}
	if opts.help {
		fmt.Fprint(stdout, mountsUsage())
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	env := envMap(environ)
	result, err := computeMounts(opts, env, cwd)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s\n", mountsBinaryName, err.Error())
		return cliErrorCode(err, 1)
	}
	if opts.json {
		out, jerr := renderJSON(result.result)
		if jerr != nil {
			fmt.Fprintf(stderr, "%s: %s\n", mountsBinaryName, jerr.Error())
			return 1
		}
		fmt.Fprint(stdout, out)
		return 0
	}
	fmt.Fprint(stdout, renderHuman(result))
	return 0
}
