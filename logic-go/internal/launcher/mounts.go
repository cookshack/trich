package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type mountEntry struct {
	key  string
	wire any
}

type mountsConfig struct {
	entries []mountEntry
}

func expandMountHome(raw string, env map[string]string) string {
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

func validateMountPathEntry(raw any, source, label string, env map[string]string) (string, string, error) {
	fail := func(detail string) error {
		return cliErr("invalid "+source+": "+label+": "+detail, 2)
	}
	s, ok := raw.(string)
	if !ok || len(s) == 0 {
		return "", "", fail("path must be a non-empty string")
	}
	if hasControl(s) {
		return "", "", fail("path contains control characters")
	}
	if strings.Contains(s, ":") {
		return "", "", fail("path contains ':' which is unsafe in mount arguments")
	}
	expanded := expandMountHome(s, env)
	if !strings.HasPrefix(expanded, "/") {
		return "", "", fail("path must be absolute or start with ~/")
	}
	if hasControl(expanded) || strings.Contains(expanded, ":") {
		return "", "", fail("path contains unsafe characters")
	}
	for _, seg := range strings.Split(expanded, "/") {
		if seg == ".." {
			return "", "", fail(`path must not contain ".." segments`)
		}
	}
	resolved := filepath.Clean(expanded)
	if resolved == "" || resolved == "/" {
		return "", "", fail("path cannot be the filesystem root")
	}
	return s, resolved, nil
}

func normalizeMountFlag(value any, source, label string) (int, error) {
	switch v := value.(type) {
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case float64:
		if v == 0 {
			return 0, nil
		}
		if v == 1 {
			return 1, nil
		}
	case int:
		if v == 0 || v == 1 {
			return v, nil
		}
	case int64:
		if v == 0 || v == 1 {
			return int(v), nil
		}
	case json.Number:
		if f, ok := asFloat(v); ok && (f == 0 || f == 1) {
			return int(f), nil
		}
	}
	return 0, cliErr("invalid "+source+": "+label+": expected 0/1 or boolean", 2)
}

func normalizeMountEntry(spec any, source, label string, env map[string]string) (mountEntry, error) {
	if s, ok := spec.(string); ok {
		_, key, err := validateMountPathEntry(s, source, label, env)
		if err != nil {
			return mountEntry{}, err
		}
		return mountEntry{key: key, wire: s}, nil
	}
	if obj, ok := spec.(map[string]any); ok {
		if pathVal, has := obj["path"]; has {
			if _, isStr := pathVal.(string); isStr {
				raw, key, err := validateMountPathEntry(pathVal, source, label+".path", env)
				if err != nil {
					return mountEntry{}, err
				}
				wire := map[string]any{"path": raw}
				if v, present := obj["ro"]; present {
					flag, err := normalizeMountFlag(v, source, label+".ro")
					if err != nil {
						return mountEntry{}, err
					}
					wire["ro"] = flag
				}
				if v, present := obj["value"]; present {
					flag, err := normalizeMountFlag(v, source, label+".value")
					if err != nil {
						return mountEntry{}, err
					}
					wire["value"] = flag
				}
				return mountEntry{key: key, wire: wire}, nil
			}
		}
	}
	return mountEntry{}, cliErr("invalid "+source+": "+label+": expected a path string or object with a string path", 2)
}

func validateMountList(raw any, source string, env map[string]string) ([]mountEntry, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, cliErr("invalid "+source+": expected a JSON array", 2)
	}
	out := make([]mountEntry, 0, len(list))
	for i, item := range list {
		entry, err := normalizeMountEntry(item, source, fmt.Sprintf("entry[%d]", i), env)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

func encodeMountWire(entries []any) string {
	// Entries are strings or maps with keys path, ro, value. stableStringify
	// sorts map keys; path, ro, value is already lexicographic, matching JS
	// JSON.stringify insertion order.
	return stableStringify(entries) + "\n"
}

func mountWireList(entries []mountEntry) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.wire)
	}
	return out
}

func readMountsConfigFile(path string, env map[string]string) ([]mountEntry, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, cliErr("cannot access --opencode-mounts-extra file: "+path, 2)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, cliErr("--opencode-mounts-extra: not a regular file: "+path, 2)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, cliErr("--opencode-mounts-extra: file not owned by current user: "+path, 2)
	}
	if fi.Mode().Perm()&0o022 != 0 || fi.Mode().Perm()&0o7000 != 0 {
		return nil, cliErr("--opencode-mounts-extra: unsafe file mode: "+path, 2)
	}
	if fi.Size() > MaxMountsConfigBytes {
		return nil, cliErr("--opencode-mounts-extra: file too large: "+path, 2)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, cliErr("cannot read --opencode-mounts-extra file: "+path, 2)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, cliErr("cannot read --opencode-mounts-extra file: "+path, 2)
	}
	fStat, _ := fst.Sys().(*syscall.Stat_t)
	fiStat, _ := fi.Sys().(*syscall.Stat_t)
	nlink := uint64(1)
	if fStat != nil {
		nlink = uint64(fStat.Nlink)
	}
	same := true
	if fStat != nil && fiStat != nil {
		same = fStat.Dev == fiStat.Dev && fStat.Ino == fiStat.Ino
	}
	if !fst.Mode().IsRegular() || (fStat != nil && int(fStat.Uid) != os.Getuid()) ||
		nlink > 1 || !same || fst.Mode().Perm()&0o022 != 0 ||
		fst.Mode().Perm()&0o7000 != 0 || fst.Size() > MaxMountsConfigBytes {
		return nil, cliErr("--opencode-mounts-extra: file changed or unsafe during validation: "+path, 2)
	}
	buf := make([]byte, fst.Size())
	got, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return nil, cliErr("cannot read --opencode-mounts-extra file: "+path, 2)
	}
	if got != len(buf) {
		return nil, cliErr("--opencode-mounts-extra: short read: "+path, 2)
	}
	if strings.IndexByte(string(buf), 0) >= 0 {
		return nil, cliErr("invalid --opencode-mounts-extra: file is binary: "+path, 2)
	}
	parsed, perr := parseJSONUseNumber(buf)
	if perr != nil {
		return nil, cliErr("invalid --opencode-mounts-extra: file is not valid JSON", 2)
	}
	return validateMountList(parsed, "--opencode-mounts-extra", env)
}

func readManagedMountsText(path string) (string, string) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "file is missing"
		}
		return "", "cannot inspect"
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", "not a private owned regular file"
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return "", "not a private owned regular file"
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", "not a private owned regular file"
	}
	if fi.Size() > MaxMountsConfigBytes {
		return "", "file is too large"
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", "cannot open"
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return "", "cannot read"
	}
	fStat, _ := fst.Sys().(*syscall.Stat_t)
	fiStat, _ := fi.Sys().(*syscall.Stat_t)
	same := true
	if fStat != nil && fiStat != nil {
		same = fStat.Dev == fiStat.Dev && fStat.Ino == fiStat.Ino
	}
	if !fst.Mode().IsRegular() || (fStat != nil && int(fStat.Uid) != os.Getuid()) ||
		fst.Mode().Perm()&0o077 != 0 || !same || fst.Size() > MaxMountsConfigBytes {
		return "", "changed or unsafe while opening"
	}
	buf := make([]byte, fst.Size())
	got, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return "", "cannot read"
	}
	if got != len(buf) {
		return "", "short read"
	}
	return string(buf), ""
}

func configureMountsExtra(cfg *launcherConfig, mounts *mountsConfig) error {
	cfg.mountsManaged = false
	cfg.mountsText = nil
	profileEntries := []mountEntry{}
	if mounts != nil {
		profileEntries = mounts.entries
	}
	explicit := []mountEntry{}
	if cfg.service.opencodeMountsExtra != nil {
		list, err := readMountsConfigFile(*cfg.service.opencodeMountsExtra, cfg.env)
		if err != nil {
			return err
		}
		explicit = list
	}
	merged := []mountEntry{}
	seen := map[string]bool{}
	for _, list := range [][]mountEntry{explicit, profileEntries} {
		for _, item := range list {
			if seen[item.key] {
				continue
			}
			seen[item.key] = true
			merged = append(merged, item)
		}
	}
	text := encodeMountWire(mountWireList(merged))
	if len(text) > MaxMountsConfigBytes {
		return cliErr("invalid profile "+MountsExtraOption+": merged mounts config is too large", 2)
	}
	cfg.mountsManaged = true
	cfg.mountsText = &text
	cfg.service.opencodeMountsExtra = &cfg.mountsExtra
	return nil
}

// writeLaunchMountsConfig refreshes RUNTIME/opencode-mounts-extra.json before
// every launch, including when reusing a live service. The service passes this
// path to the mount helper on each candidates/ensure call rather than caching
// its contents, so profile mount edits affect new Code buffers without a
// service restart. Existing containers keep their already-selected mounts.
func writeLaunchMountsConfig(cfg *launcherConfig) error {
	if cfg.mountsManaged {
		if cfg.mountsText == nil {
			return nil
		}
		return writeOwnedFile(cfg.mountsExtra, *cfg.mountsText)
	}
	fi, err := lstatOrNil(cfg.mountsExtra)
	if err != nil {
		return cliErr("cannot inspect managed mounts config: "+errText(err), 1)
	}
	if fi == nil {
		return nil
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return cliErr("refusing non-regular managed mounts config path: "+cfg.mountsExtra, 1)
	}
	if !sameUID(fi) {
		return cliErr("managed mounts config is not owned by current user: "+cfg.mountsExtra, 1)
	}
	// Keep an existing service pointing at this stable path from reading stale
	// candidates after the profile removes all mounts.
	return writeOwnedFile(cfg.mountsExtra, "[]\n")
}

func removeManagedMountsFile(cfg *launcherConfig, stderr io.Writer) {
	fi, err := os.Lstat(cfg.mountsExtra)
	if err != nil {
		return
	}
	unsafe := fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		unsafe = true
	}
	if unsafe {
		fmt.Fprintf(stderr, "trich: warning: refusing to remove unsafe managed mounts config path: %s\n", cfg.mountsExtra)
		return
	}
	if err := os.Remove(cfg.mountsExtra); err != nil {
		code := errText(err)
		fmt.Fprintf(stderr, "trich: warning: cannot remove managed mounts config: %s\n", code)
	}
}
