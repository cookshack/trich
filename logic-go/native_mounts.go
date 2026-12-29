package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Native Go implementation of the pure mount-candidate resolver that mirrors
// bin/trich-mounts.mjs candidates. Keeping it in-process avoids spawning a
// Node interpreter (and a trich-mounts process) on every Code mounts menu,
// Code session create, and restored container attach.

const (
	nativeMountsMaxInputBytes = 1024 * 1024
	nativeMountsMaxEntries    = 256
	nativeMountsMaxPathBytes  = 4096
	nativeMountsContainerHome = "/home/matt"
)

type nativeMountSpec struct {
	src   string
	ro    int
	value int
}

func nativeMountHome() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return nativeMountsContainerHome
}

func nativeExpandTilde(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return home + p[1:]
	}
	return p
}

func nativeNormalPath(p string) string {
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		return strings.TrimRight(p, "/")
	}
	if p == "" {
		return "/"
	}
	return p
}

func nativeMountPath(raw, label, home string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%s: path must be a non-empty string", label)
	}
	if len(raw) > nativeMountsMaxPathBytes {
		return "", fmt.Errorf("%s: path is too long", label)
	}
	p := nativeExpandTilde(raw, home)
	if servicePathHasControl(p) {
		return "", fmt.Errorf("%s: path contains control characters", label)
	}
	if strings.Contains(p, ":") {
		return "", fmt.Errorf("%s: path contains ':' which is unsafe in docker -v mount arguments", label)
	}
	if !strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("%s: path must be absolute or start with ~/", label)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%s: path must not contain \"..\" segments", label)
		}
	}
	p = nativeNormalPath(p)
	if p == "" || p == "/" {
		return "", fmt.Errorf("%s: path cannot be the filesystem root", label)
	}
	return p, nil
}

func nativeCanonicalHostPath(raw, label, home string, mustExist, wantDir bool) (string, error) {
	p, err := nativeMountPath(raw, label, home)
	if err != nil {
		return "", err
	}
	root := "/"
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := root
	var final os.FileInfo
	for i, part := range parts {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		st, lerr := os.Lstat(cur)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				if mustExist {
					return "", fmt.Errorf("%s: path does not exist: %s", label, p)
				}
				return p, nil
			}
			return "", fmt.Errorf("%s: cannot inspect %s (%s)", label, cur, lerr)
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s: refusing symlink path component: %s", label, cur)
		}
		if i < len(parts)-1 && !st.IsDir() {
			return "", fmt.Errorf("%s: path component is not a directory: %s", label, cur)
		}
		final = st
	}
	if final == nil {
		return "", fmt.Errorf("%s: path cannot be the filesystem root", label)
	}
	if wantDir && !final.IsDir() {
		return "", fmt.Errorf("%s: not a directory: %s", label, p)
	}
	real, rerr := filepath.EvalSymlinks(p)
	if rerr != nil {
		return "", fmt.Errorf("%s: cannot resolve path %s", label, p)
	}
	return nativeNormalPath(real), nil
}

func nativeBuiltinMounts(home string) []nativeMountSpec {
	h := nativeNormalPath(home)
	return []nativeMountSpec{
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

func nativeMountFlag(v any, label string) (int, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case json.Number:
		n, err := x.Int64()
		if err == nil && (n == 0 || n == 1) {
			return int(n), nil
		}
	case float64:
		if x == 0 || x == 1 {
			return int(x), nil
		}
	}
	return 0, fmt.Errorf("%s: expected 0/1 or boolean", label)
}

func nativeExtrasEntries(data []byte, source, home string) ([]nativeMountSpec, error) {
	var raw any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s", source)
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a JSON array", source)
	}
	if len(arr) > nativeMountsMaxEntries {
		return nil, fmt.Errorf("%s: too many entries (max %d)", source, nativeMountsMaxEntries)
	}
	out := make([]nativeMountSpec, 0, len(arr))
	for i, item := range arr {
		label := fmt.Sprintf("%s[%d]", source, i)
		switch x := item.(type) {
		case string:
			p, err := nativeMountPath(x, label, home)
			if err != nil {
				return nil, err
			}
			out = append(out, nativeMountSpec{src: p, value: 1})
		case map[string]any:
			pathVal, ok := x["path"].(string)
			if !ok {
				return nil, fmt.Errorf("%s: expected path string or object with string path", label)
			}
			p, err := nativeMountPath(pathVal, label+".path", home)
			if err != nil {
				return nil, err
			}
			spec := nativeMountSpec{src: p, value: 1}
			if rv, present := x["ro"]; present {
				n, err := nativeMountFlag(rv, label+".ro")
				if err != nil {
					return nil, err
				}
				spec.ro = n
			}
			if vv, present := x["value"]; present {
				n, err := nativeMountFlag(vv, label+".value")
				if err != nil {
					return nil, err
				}
				spec.value = n
			}
			out = append(out, spec)
		default:
			return nil, fmt.Errorf("%s: expected path string or object with string path", label)
		}
	}
	return out, nil
}

func nativeReadMountsExtraFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot access extra mounts file")
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("extra mounts file is not a regular file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("extra mounts file is not owned by current user")
	}
	if fi.Mode().Perm()&0o022 != 0 || fi.Mode().Perm()&0o7000 != 0 {
		return nil, fmt.Errorf("extra mounts file has unsafe mode")
	}
	if fi.Size() > nativeMountsMaxInputBytes {
		return nil, fmt.Errorf("extra mounts file is too large")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot open extra mounts file")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil || !os.SameFile(fi, fst) || !fst.Mode().IsRegular() || fst.Size() > nativeMountsMaxInputBytes {
		return nil, fmt.Errorf("extra mounts file changed or unsafe")
	}
	if st, ok := fst.Sys().(*syscall.Stat_t); ok && (int(st.Uid) != os.Getuid() || st.Nlink > 1) {
		return nil, fmt.Errorf("extra mounts file is not safe")
	}
	data := make([]byte, fst.Size())
	if _, rerr := io.ReadFull(f, data); rerr != nil {
		return nil, fmt.Errorf("cannot read extra mounts file")
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, fmt.Errorf("extra mounts file is not valid UTF-8 JSON")
	}
	return data, nil
}

func nativeMountExtras(extraFile, home string) ([]nativeMountSpec, error) {
	if strings.TrimSpace(extraFile) != "" {
		data, err := nativeReadMountsExtraFile(extraFile)
		if err != nil {
			return nil, err
		}
		return nativeExtrasEntries(data, "--extra-file", home)
	}
	if env := strings.TrimSpace(os.Getenv("TRICH_MOUNTS_EXTRA")); env != "" {
		return nativeExtrasEntries([]byte(os.Getenv("TRICH_MOUNTS_EXTRA")), "TRICH_MOUNTS_EXTRA", home)
	}
	return nil, nil
}

func nativeExtraCandidateSpecs(home string, added []nativeMountSpec) ([]nativeMountSpec, error) {
	out := make([]nativeMountSpec, 0, len(added))
	for _, spec := range added {
		canon, err := nativeCanonicalHostPath(spec.src, "extra mount path", home, true, true)
		if err != nil {
			if spec.value == 0 {
				continue
			}
			return nil, err
		}
		ro := 0
		if spec.ro != 0 {
			ro = 1
		}
		value := 0
		if spec.value != 0 {
			value = 1
		}
		out = append(out, nativeMountSpec{src: canon, ro: ro, value: value})
	}
	return out, nil
}

func nativeMountCandidateList(workAbs, home string, added []nativeMountSpec) ([]mountCandidate, error) {
	home = nativeResolveHomeForCandidates(home)
	work := nativeNormalPath(workAbs)
	seen := map[string]bool{}
	specs := make([]nativeMountSpec, 0, len(added)+16)
	for _, b := range nativeBuiltinMounts(home) {
		canon, err := nativeCanonicalHostPath(b.src, "builtin candidate", home, false, false)
		if err != nil {
			return nil, err
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		specs = append(specs, nativeMountSpec{src: canon, ro: b.ro, value: b.value})
	}
	extraCanon, err := nativeExtraCandidateSpecs(home, added)
	if err != nil {
		return nil, err
	}
	for _, e := range extraCanon {
		if seen[e.src] {
			continue
		}
		seen[e.src] = true
		specs = append(specs, e)
	}
	out := make([]mountCandidate, 0, len(specs))
	for _, spec := range specs {
		if _, err := os.Stat(spec.src); err != nil {
			continue
		}
		if spec.src == work {
			continue
		}
		label := spec.src
		if strings.HasPrefix(spec.src, home+"/") {
			label = "~" + spec.src[len(home):]
		}
		out = append(out, mountCandidate{
			Path: spec.src, Label: label, Ro: spec.ro, Value: spec.value,
		})
	}
	return out, nil
}

func nativeResolveHomeForCandidates(home string) string {
	if home != "" {
		return nativeNormalPath(home)
	}
	return nativeNormalPath(nativeMountHome())
}

// nativeMountCandidates returns candidates exactly in the shape produced by
// bin/trich-mounts.mjs candidates --json, but without spawning Node.
func nativeMountCandidates(workAbs, extraFile string) ([]mountCandidate, *supervisorError) {
	home := nativeResolveHomeForCandidates("")
	work, err := nativeCanonicalHostPath(workAbs, "--cwd", home, true, true)
	if err != nil {
		return nil, newSupervisorError("invalid_request", err.Error())
	}
	added, err := nativeMountExtras(extraFile, home)
	if err != nil {
		return nil, newSupervisorError("supervisor_error", err.Error())
	}
	cands, err := nativeMountCandidateList(work, home, added)
	if err != nil {
		return nil, newSupervisorError("supervisor_error", err.Error())
	}
	return cands, nil
}


