package buildcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
)

// Go port of bin/trich-build.mjs: deterministic build/check helper for the Go
// service and Wayland host. The Node module remains the parity
// reference/oracle. Builds use the container's Go/make toolchain (or report
// read-only freshness and the service build_key); credential files are never
// read.

const (
	buildSchema           = "trich-build/v1"
	buildBakedGo          = "/home/matt/tools/m2/go/bin/go"
	buildVersionTimeoutMs = 2000
	buildMaxCapture       = 8 * 1024 * 1024
	buildMaxTail          = 4000
)

type buildCLIError struct {
	message string
	code    int
}

func (e *buildCLIError) Error() string { return e.message }

func buildErr(message string, code int) error {
	return &buildCLIError{message: message, code: code}
}

type buildOpts struct {
	service bool
	host    bool
	all     bool
	check   bool
	json    bool
	quiet   bool
	help    bool
}

func buildUsage() string {
	return `usage: trich-build [--service] [--host] [--all] [--check] [--json] [--quiet]

Build or check the trich Go service and Wayland host.

Targets (default: both):
  --service       logic-go/.build/trich-service via make -C logic-go build
  --host          host-wayland/trich-host via make -C host-wayland (incremental)
  --all           both service and host

Modes:
  (default)       build selected targets and print path/build_key per target
  --check         read-only: report exists/executable/fresh/stale and the
                  service build_key from --version; never builds or writes
  --json          stable JSON schema ` + buildSchema + `
  --quiet         suppress normal stdout (errors still go to stderr; --json
                  output is still printed)

Freshness follows the launcher preflight: service = go.mod, Makefile, optional
go.sum and all non-test *.go recursively (test files are excluded); host = host-wayland/Makefile plus its derived
inputs (HOST_SOURCES, HOST_HEADERS, CLIENT_SOURCE, CORE_OBJS -> ../slice/*.c,
CORE_HEADERS, SYNTAX_HEADERS, SYNTAX_DEPS, SYNTAX_LIB and XDG_SHELL_XML/
VIEWPORTER_XML, honoring WAYLAND_PROTOCOLS_DIR). The binary must be executable,
not older than any derived input, and every derived input must be present and
readable; missing/unreadable inputs report stale with the path. The service
build_key is the binary's --version build_key (Makefile semantics: hash of
toolchain, go.mod and non-test Go sources).

Toolchain: GO if set (must be executable), else ` + buildBakedGo + `, else go on PATH.
Builds need make; the host also needs a C compiler and pkg-config. Builds use
GOPROXY=off GOTOOLCHAIN=local. TRICH_BUILD_ROOT overrides the trich root.

Exit codes: 0 fresh/build ok, 1 stale/missing or build failed, 2 invalid args
or missing build tooling.
`
}

func parseBuildArgs(argv []string) (buildOpts, error) {
	opts := buildOpts{}
	for _, arg := range argv {
		if arg == "--help" || arg == "-h" {
			opts.help = true
			return opts, nil
		}
	}
	for _, arg := range argv {
		switch arg {
		case "--service":
			opts.service = true
		case "--host":
			opts.host = true
		case "--all":
			opts.all = true
		case "--check":
			opts.check = true
		case "--json":
			opts.json = true
		case "--quiet":
			opts.quiet = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, buildErr("unknown option: "+arg+" (see --help)", 2)
			}
			return opts, buildErr("unexpected argument: "+arg+" (see --help)", 2)
		}
	}
	if opts.all || (!opts.service && !opts.host) {
		opts.service = true
		opts.host = true
	}
	return opts, nil
}

type buildEnv map[string]string

func envMapFromList(environ []string) buildEnv {
	env := buildEnv{}
	for _, kv := range environ {
		if idx := strings.IndexByte(kv, '='); idx >= 0 {
			env[kv[:idx]] = kv[idx+1:]
		}
	}
	return env
}

func (e buildEnv) list() []string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+e[k])
	}
	return out
}

func (e buildEnv) clone() buildEnv {
	out := make(buildEnv, len(e))
	for k, v := range e {
		out[k] = v
	}
	return out
}

func executableFile(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if err := syscall.Access(path, 1); err != nil {
		return false
	}
	return true
}

type buildStat struct {
	exists  bool
	isFile  bool
	mtimeNs int64
	mtimeMs int64
}

func statPath(path string) *buildStat {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &buildStat{
		exists:  true,
		isFile:  fi.Mode().IsRegular(),
		mtimeNs: fi.ModTime().UnixNano(),
		mtimeMs: fi.ModTime().UnixNano() / int64(time.Millisecond),
	}
}

func mtimeIso(st *buildStat) *string {
	if st == nil {
		return nil
	}
	s := time.UnixMilli(st.mtimeMs).UTC().Format("2006-01-02T15:04:05.000Z")
	return &s
}

func findOnPath(name string, env buildEnv) *string {
	if strings.Contains(name, "/") {
		if executableFile(name) {
			return &name
		}
		return nil
	}
	for _, dir := range strings.Split(env["PATH"], ":") {
		candidateDir := dir
		if candidateDir == "" {
			candidateDir = "."
		}
		candidate := filepath.Join(candidateDir, name)
		if !filepath.IsAbs(candidate) {
			if cwd, err := os.Getwd(); err == nil {
				candidate = filepath.Join(cwd, candidate)
			}
		}
		candidate = filepath.Clean(candidate)
		if executableFile(candidate) {
			v := candidate
			return &v
		}
	}
	return nil
}

type buildGoResolution struct {
	ok   bool
	path string
	why  string
}

func resolveGo(env buildEnv) buildGoResolution {
	goEnv := env["GO"]
	if goEnv != "" {
		if executableFile(goEnv) {
			return buildGoResolution{ok: true, path: goEnv}
		}
		return buildGoResolution{why: "GO=" + goEnv + " is not an executable Go toolchain"}
	}
	if executableFile(buildBakedGo) {
		return buildGoResolution{ok: true, path: buildBakedGo}
	}
	if onPath := findOnPath("go", env); onPath != nil {
		return buildGoResolution{ok: true, path: *onPath}
	}
	return buildGoResolution{
		why: "no Go toolchain found (set GO=/path/to/go or run in the dev container with " + buildBakedGo + ")",
	}
}

type buildHostTools struct {
	ok        bool
	makeBin   string
	cc        string
	pkgConfig string
	why       string
}

func resolveHostTools(env buildEnv) buildHostTools {
	makeBin := findOnPath("make", env)
	ccEnv := env["CC"]
	var cc *string
	if ccEnv != "" && !strings.Contains(ccEnv, " ") && executableFile(ccEnv) {
		v := ccEnv
		cc = &v
	}
	if cc == nil {
		for _, name := range []string{"cc", "gcc", "clang"} {
			if onPath := findOnPath(name, env); onPath != nil {
				cc = onPath
				break
			}
		}
	}
	pkgConfig := findOnPath("pkg-config", env)
	missing := []string{}
	if makeBin == nil {
		missing = append(missing, "make")
	}
	if cc == nil {
		missing = append(missing, "C compiler (cc)")
	}
	if pkgConfig == nil {
		missing = append(missing, "pkg-config")
	}
	if len(missing) > 0 {
		return buildHostTools{why: strings.Join(missing, ", ") + " not found on PATH"}
	}
	result := buildHostTools{ok: true, makeBin: *makeBin}
	if cc != nil {
		result.cc = *cc
	}
	if pkgConfig != nil {
		result.pkgConfig = *pkgConfig
	}
	return result
}

func buildRoot(env buildEnv) string {
	override := env["TRICH_BUILD_ROOT"]
	if override != "" {
		if filepath.IsAbs(override) {
			return filepath.Clean(override)
		}
		if cwd, err := os.Getwd(); err == nil {
			return filepath.Clean(filepath.Join(cwd, override))
		}
		return filepath.Clean(override)
	}
	if def := env["TRICH_BUILD_DEFAULT_ROOT"]; def != "" {
		if filepath.IsAbs(def) {
			return filepath.Clean(def)
		}
		if cwd, err := os.Getwd(); err == nil {
			return filepath.Clean(filepath.Join(cwd, def))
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
		if filepath.Base(dir) == "logic-go" {
			return filepath.Dir(dir)
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

type buildPaths struct {
	root            string
	serviceDir      string
	serviceBin      string
	serviceMakefile string
	hostDir         string
	hostBin         string
	hostMakefile    string
	sliceDir        string
}

func pathsFor(root string) buildPaths {
	serviceDir := filepath.Join(root, "logic-go")
	hostDir := filepath.Join(root, "host-wayland")
	sliceDir := filepath.Clean(filepath.Join(hostDir, "..", "slice"))
	return buildPaths{
		root:            root,
		serviceDir:      serviceDir,
		serviceBin:      filepath.Join(serviceDir, ".build", "trich-service"),
		serviceMakefile: filepath.Join(serviceDir, "Makefile"),
		hostDir:         hostDir,
		hostBin:         filepath.Join(hostDir, "trich-host"),
		hostMakefile:    filepath.Join(hostDir, "Makefile"),
		sliceDir:        sliceDir,
	}
}

func jsStringLess(a, b string) bool {
	if a == b {
		return false
	}
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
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

func jsErrCodeOrMessage(err error) string {
	if err == nil {
		return "error"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.EPERM:
			return "EPERM"
		case syscall.ENOENT:
			return "ENOENT"
		case syscall.EACCES:
			return "EACCES"
		case syscall.ENOTDIR:
			return "ENOTDIR"
		case syscall.EISDIR:
			return "EISDIR"
		case syscall.ENAMETOOLONG:
			return "ENAMETOOLONG"
		case syscall.ELOOP:
			return "ELOOP"
		}
	}
	return err.Error()
}

type buildInputs struct {
	inputs     []string
	syntaxLib  *string
	syntaxDeps []string
	error      *string
}

func serviceInputs(paths buildPaths) buildInputs {
	inputs := []string{
		filepath.Join(paths.serviceDir, "go.mod"),
		paths.serviceMakefile,
	}
	var walkErr error
	var walk func(rel string) error
	walk = func(rel string) error {
		dir := paths.serviceDir
		if rel != "" {
			dir = filepath.Join(paths.serviceDir, rel)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(entries))
		byName := make(map[string]os.DirEntry, len(entries))
		for _, ent := range entries {
			names = append(names, ent.Name())
			byName[ent.Name()] = ent
		}
		jsSortStrings(names)
		for _, name := range names {
			ent := byName[name]
			child := name
			if rel != "" {
				child = filepath.Join(rel, name)
			}
			if ent.IsDir() {
				if rel == "" && name == ".build" {
					continue
				}
				if name == ".git" {
					continue
				}
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				inputs = append(inputs, filepath.Join(paths.serviceDir, child))
			}
		}
		return nil
	}
	walkErr = walk("")
	if walkErr != nil {
		msg := "cannot read service sources in " + paths.serviceDir + ": " + jsErrCodeOrMessage(walkErr)
		return buildInputs{inputs: inputs, syntaxLib: nil, syntaxDeps: []string{}, error: &msg}
	}
	if _, err := os.Stat(filepath.Join(paths.serviceDir, "go.sum")); err == nil {
		inputs = append(inputs, filepath.Join(paths.serviceDir, "go.sum"))
	}
	return buildInputs{inputs: inputs, syntaxLib: nil, syntaxDeps: []string{}}
}

func makefileLogicalLines(text string) []string {
	out := []string{}
	cur := ""
	rawLines := strings.Split(text, "\n")
	for _, raw := range rawLines {
		line := strings.TrimSuffix(raw, "\r")
		if strings.HasSuffix(line, "\\") {
			cur += line[:len(line)-1] + " "
			continue
		}
		cur += line
		out = append(out, cur)
		cur = ""
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

var buildMakeVarRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)[\t\n\f\r ]*(\?=|:=|\+=|=)[\t\n\f\r ]*(.*)$`)

func parseMakeVariables(text string, env buildEnv) map[string]string {
	vars := map[string]string{}
	for _, line := range makefileLogicalLines(text) {
		if strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := buildMakeVarRe.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		name := m[1]
		op := m[2]
		value := m[3]
		switch op {
		case "+=":
			vars[name] = vars[name] + " " + value
		case "?=":
			if _, has := vars[name]; !has {
				if _, defined := env[name]; !defined {
					vars[name] = value
				}
			}
		default:
			vars[name] = value
		}
	}
	return vars
}

type buildStatCacheEntry struct {
	st  *buildStat
	err error
}

type buildDirCacheEntry struct {
	names []string
	ok    bool
}

type buildCache struct {
	stats map[string]buildStatCacheEntry
	dirs  map[string]buildDirCacheEntry
}

func newBuildCache() *buildCache {
	return &buildCache{stats: map[string]buildStatCacheEntry{}, dirs: map[string]buildDirCacheEntry{}}
}

func cachedStat(path string, cache *buildCache) buildStatCacheEntry {
	if cache != nil {
		if entry, ok := cache.stats[path]; ok {
			return entry
		}
	}
	st, err := os.Stat(path)
	var result buildStatCacheEntry
	if err != nil {
		result.err = err
	} else {
		result.st = &buildStat{
			exists:  true,
			isFile:  st.Mode().IsRegular(),
			mtimeNs: st.ModTime().UnixNano(),
			mtimeMs: st.ModTime().UnixNano() / int64(time.Millisecond),
		}
	}
	if cache != nil {
		cache.stats[path] = result
	}
	return result
}

func readDirCached(dir string, cache *buildCache) []string {
	if cache != nil {
		if entry, ok := cache.dirs[dir]; ok {
			if !entry.ok {
				return nil
			}
			return entry.names
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if cache != nil {
			cache.dirs[dir] = buildDirCacheEntry{ok: false}
		}
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		names = append(names, ent.Name())
	}
	jsSortStrings(names)
	if cache != nil {
		cache.dirs[dir] = buildDirCacheEntry{names: names, ok: true}
	}
	return names
}

func regexEscapeMake(part string) string {
	var b strings.Builder
	for _, r := range part {
		switch r {
		case '.', '+', '^', '$', '{', '}', '(', ')', '|', '[', ']', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func expandMakeWildcard(pattern, cwd string, cache *buildCache) []string {
	full := pattern
	if !filepath.IsAbs(pattern) {
		if cwd != "" {
			full = filepath.Clean(filepath.Join(cwd, pattern))
		} else if cwdAbs, err := os.Getwd(); err == nil {
			full = filepath.Clean(filepath.Join(cwdAbs, pattern))
		}
	}
	rawParts := strings.Split(full, "/")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p != "" {
			parts = append(parts, p)
		}
	}
	bases := []string{"/"}
	if !strings.HasPrefix(full, "/") {
		bases = []string{"."}
	}
	var walk func(dirs []string, index int) []string
	walk = func(dirs []string, index int) []string {
		if index >= len(parts) {
			out := make([]string, len(dirs))
			copy(out, dirs)
			return out
		}
		part := parts[index]
		if !strings.Contains(part, "*") && !strings.Contains(part, "?") {
			out := make([]string, 0, len(dirs))
			for _, dir := range dirs {
				out = append(out, filepath.Join(dir, part))
			}
			return walk(out, index+1)
		}
		patternRe := regexp.MustCompile("^" + regexEscapeMake(part) + "$")
		out := []string{}
		for _, dir := range dirs {
			names := readDirCached(dir, cache)
			if names == nil {
				continue
			}
			for _, name := range names {
				if patternRe.MatchString(name) {
					out = append(out, filepath.Join(dir, name))
				}
			}
		}
		return walk(out, index+1)
	}
	if len(parts) == 0 {
		return []string{full}
	}
	matched := walk(bases, 0)
	filtered := make([]string, 0, len(matched))
	for _, p := range matched {
		result := cachedStat(p, cache)
		if result.err == nil && result.st != nil && result.st.isFile {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

func expandMakeValue(text string, vars map[string]string, cache *buildCache, cwd string, depth int) (string, error) {
	if depth > 16 {
		return "", errors.New("host build Makefile variable expansion too deep")
	}
	var out strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '$' && i+1 < len(text) && text[i+1] == '$' {
			out.WriteByte('$')
			i += 2
			continue
		}
		if text[i] != '$' || i+1 >= len(text) || (text[i+1] != '(' && text[i+1] != '{') {
			out.WriteByte(text[i])
			i++
			continue
		}
		open := text[i+1]
		closeCh := byte(')')
		if open == '{' {
			closeCh = '}'
		}
		level := 1
		j := i + 2
		for j < len(text) && level > 0 {
			if text[j] == open {
				level++
			} else if text[j] == closeCh {
				level--
			}
			j++
		}
		if level != 0 {
			return "", errors.New("unterminated Makefile variable reference")
		}
		inner := text[i+2 : j-1]
		if strings.HasPrefix(inner, "wildcard ") {
			pattern, err := expandMakeValue(strings.TrimSpace(inner[len("wildcard "):]), vars, cache, cwd, depth+1)
			if err != nil {
				return "", err
			}
			out.WriteString(strings.Join(expandMakeWildcard(pattern, cwd, cache), " "))
		} else {
			nameExpanded, err := expandMakeValue(inner, vars, cache, cwd, depth+1)
			if err != nil {
				return "", err
			}
			name := strings.TrimSpace(nameExpanded)
			value, exists := vars[name]
			if !exists {
				return "", errors.New("undefined host build Makefile variable: " + name)
			}
			expanded, err := expandMakeValue(value, vars, cache, cwd, depth+1)
			if err != nil {
				return "", err
			}
			out.WriteString(expanded)
		}
		i = j
	}
	return out.String(), nil
}

type buildHostDeps struct {
	hostSources   []string
	hostHeaders   []string
	clientSources []string
	coreSources   []string
	coreHeaders   []string
	syntaxHeaders []string
	syntaxDeps    []string
	syntaxLib     *string
	protocolXmls  []string
}

func hostMakefileDeps(paths buildPaths, cache *buildCache, env buildEnv) (*buildHostDeps, error) {
	makefile := paths.hostMakefile
	data, err := os.ReadFile(makefile)
	if err != nil {
		return nil, errors.New("cannot read host build Makefile " + makefile + ": " + jsErrCodeOrMessage(err))
	}
	text := string(data)
	vars := parseMakeVariables(text, env)
	if wpd, defined := env["WAYLAND_PROTOCOLS_DIR"]; defined {
		vars["WAYLAND_PROTOCOLS_DIR"] = wpd
	}
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Clean(filepath.Join(paths.hostDir, p))
	}
	words := func(name string) ([]string, error) {
		value, exists := vars[name]
		if !exists {
			return nil, errors.New("host build Makefile " + makefile + " missing variable: " + name)
		}
		expanded, err := expandMakeValue(value, vars, cache, paths.hostDir, 0)
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(expanded)
		if trimmed == "" {
			return []string{}, nil
		}
		return strings.Fields(trimmed), nil
	}
	pathsFrom := func(name string) ([]string, error) {
		ws, err := words(name)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ws))
		for _, w := range ws {
			out = append(out, resolve(w))
		}
		return out, nil
	}
	buildDirWords, err := words("BUILD_DIR")
	if err != nil {
		return nil, err
	}
	buildDir := "build"
	if len(buildDirWords) > 0 {
		buildDir = buildDirWords[0]
	}
	coreDirWords, err := words("CORE_DIR")
	if err != nil {
		return nil, err
	}
	coreDir := "../slice"
	if len(coreDirWords) > 0 {
		coreDir = coreDirWords[0]
	}
	coreObjs, err := words("CORE_OBJS")
	if err != nil {
		return nil, err
	}
	coreSources := make([]string, 0, len(coreObjs))
	for _, obj := range coreObjs {
		rel := obj
		if strings.HasPrefix(rel, buildDir+"/") {
			rel = rel[len(buildDir)+1:]
		}
		if strings.HasSuffix(rel, ".o") {
			rel = rel[:len(rel)-2]
		}
		joined := filepath.Join(coreDir, rel+".c")
		coreSources = append(coreSources, resolve(joined))
	}
	hostSources, err := pathsFrom("HOST_SOURCES")
	if err != nil {
		return nil, err
	}
	hostHeaders, err := pathsFrom("HOST_HEADERS")
	if err != nil {
		return nil, err
	}
	clientSources, err := pathsFrom("CLIENT_SOURCE")
	if err != nil {
		return nil, err
	}
	coreHeaders, err := pathsFrom("CORE_HEADERS")
	if err != nil {
		return nil, err
	}
	syntaxHeaders, err := pathsFrom("SYNTAX_HEADERS")
	if err != nil {
		return nil, err
	}
	syntaxDeps, err := pathsFrom("SYNTAX_DEPS")
	if err != nil {
		return nil, err
	}
	syntaxLibs, err := pathsFrom("SYNTAX_LIB")
	if err != nil {
		return nil, err
	}
	var syntaxLib *string
	if len(syntaxLibs) > 0 {
		v := syntaxLibs[0]
		syntaxLib = &v
	}
	xdg, err := pathsFrom("XDG_SHELL_XML")
	if err != nil {
		return nil, err
	}
	viewporter, err := pathsFrom("VIEWPORTER_XML")
	if err != nil {
		return nil, err
	}
	protocolXmls := append(append([]string{}, xdg...), viewporter...)
	return &buildHostDeps{
		hostSources:   hostSources,
		hostHeaders:   hostHeaders,
		clientSources: clientSources,
		coreSources:   coreSources,
		coreHeaders:   coreHeaders,
		syntaxHeaders: syntaxHeaders,
		syntaxDeps:    syntaxDeps,
		syntaxLib:     syntaxLib,
		protocolXmls:  protocolXmls,
	}, nil
}

func uniquePaths(paths []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func hostInputs(paths buildPaths, env buildEnv) buildInputs {
	cache := newBuildCache()
	makefile := paths.hostMakefile
	deps, err := hostMakefileDeps(paths, cache, env)
	if err != nil {
		message := err.Error()
		why := message
		if !strings.Contains(message, makefile) {
			why = "host build Makefile " + makefile + ": " + message
		}
		return buildInputs{inputs: []string{makefile}, syntaxLib: nil, syntaxDeps: []string{}, error: &why}
	}
	all := []string{makefile}
	all = append(all, deps.hostSources...)
	all = append(all, deps.hostHeaders...)
	all = append(all, deps.clientSources...)
	all = append(all, deps.coreSources...)
	all = append(all, deps.coreHeaders...)
	all = append(all, deps.syntaxHeaders...)
	all = append(all, deps.syntaxDeps...)
	all = append(all, deps.protocolXmls...)
	if deps.syntaxLib != nil {
		all = append(all, *deps.syntaxLib)
	}
	inputs := uniquePaths(all)
	var inputErr *string
	if deps.syntaxLib == nil {
		msg := "host build Makefile " + makefile + " missing variable: SYNTAX_LIB"
		inputErr = &msg
	}
	return buildInputs{inputs: inputs, syntaxLib: deps.syntaxLib, syntaxDeps: deps.syntaxDeps, error: inputErr}
}

type buildInputStat struct {
	path    string
	mtimeNs int64
	mtimeMs int64
}

func newestSource(sources []buildInputStat) *buildInputStat {
	var best *buildInputStat
	for i := range sources {
		source := &sources[i]
		if best == nil || source.mtimeNs > best.mtimeNs {
			best = source
		}
	}
	return best
}

type buildTargetInfo struct {
	Path         string  `json:"path"`
	Exists       bool    `json:"exists"`
	Executable   bool    `json:"executable"`
	Fresh        bool    `json:"fresh"`
	Stale        bool    `json:"stale"`
	Why          string  `json:"why"`
	NewestSource *string `json:"newest_source"`
	BinaryMtime  *string `json:"binary_mtime"`
	BuildKey     *string `json:"build_key"`
}

type buildResult struct {
	Schema  string           `json:"schema"`
	Mode    string           `json:"mode"`
	Ok      bool             `json:"ok"`
	Service *buildTargetInfo `json:"service"`
	Host    *buildTargetInfo `json:"host"`
}

type buildLimitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *buildLimitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		if len(p) > 0 {
			b.overflow = true
		}
		return len(p), nil
	}
	if len(p) > remaining {
		b.buf.Write(p[:remaining])
		b.overflow = true
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

func (b *buildLimitedBuffer) String() string { return b.buf.String() }

func runProcess(argv []string, cwd string, env buildEnv, timeout time.Duration, kill bool, maxCapture int) (stdout, stderr string, status int, spawnErr error, overflow bool) {
	if len(argv) == 0 {
		return "", "", 1, errors.New("empty argv"), false
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if timeout > 0 && kill {
		cmd.Cancel = func() error { return cmd.Process.Kill() }
	}
	cmd.Dir = cwd
	cmd.Env = env.list()
	outBuf := &buildLimitedBuffer{limit: maxCapture}
	errBuf := &buildLimitedBuffer{limit: maxCapture}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	err := cmd.Run()
	overflow = outBuf.overflow || errBuf.overflow
	stdout = outBuf.String()
	stderr = errBuf.String()
	if ctx.Err() != nil {
		return stdout, stderr, 1, ctx.Err(), overflow
	}
	if err == nil {
		return stdout, stderr, 0, nil, overflow
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code := ee.ExitCode()
		if code < 0 {
			code = 1
		}
		return stdout, stderr, code, nil, overflow
	}
	return stdout, stderr, 1, err, overflow
}

func serviceBuildKey(paths buildPaths) *string {
	env := buildEnv{"LC_ALL": "C", "LANG": "C"}
	stdout, stderr, status, spawnErr, overflow := runProcess(
		[]string{paths.serviceBin, "--version"}, paths.serviceDir, env,
		time.Duration(buildVersionTimeoutMs)*time.Millisecond, true, 64*1024)
	if spawnErr != nil || overflow || status != 0 {
		return nil
	}
	out := stdout + "\n" + stderr
	re := regexp.MustCompile(`(^|[\t\n\f\r ])build_key=([^\t\n\f\r ]+)`)
	m := re.FindStringSubmatch(out)
	if m == nil {
		return nil
	}
	v := m[2]
	return &v
}

func statusWord(info buildTargetInfo) string {
	if info.Fresh {
		return "fresh"
	}
	if !info.Exists {
		return "missing"
	}
	if !info.Executable {
		return "not-executable"
	}
	return "stale"
}

func inspectTarget(kind string, paths buildPaths, env buildEnv) buildTargetInfo {
	binPath := paths.serviceBin
	if kind == "host" {
		binPath = paths.hostBin
	}
	var collected buildInputs
	if kind == "service" {
		collected = serviceInputs(paths)
	} else {
		collected = hostInputs(paths, env)
	}
	binSt := statPath(binPath)
	executable := binSt != nil && binSt.isFile && executableFile(binPath)
	inputStats := []buildInputStat{}
	byPath := map[string]buildInputStat{}
	seen := map[string]bool{}
	var inputError *string
	if collected.error != nil {
		v := *collected.error
		inputError = &v
	}
	for _, path := range collected.inputs {
		if seen[path] {
			continue
		}
		seen[path] = true
		st := statPath(path)
		if st == nil || !st.isFile {
			if inputError == nil {
				var msg string
				if st == nil {
					prefix := "missing or unreadable build input: "
					if kind == "service" {
						prefix = "missing or unreadable service build input: "
					}
					msg = prefix + path
				} else {
					msg = "build input is not a regular file: " + path
				}
				inputError = &msg
			}
			continue
		}
		entry := buildInputStat{path: path, mtimeNs: st.mtimeNs, mtimeMs: st.mtimeMs}
		inputStats = append(inputStats, entry)
		byPath[path] = entry
	}
	newSrc := newestSource(inputStats)
	exists := false
	fresh := false
	stale := false
	why := "missing"
	var binaryMtime *string
	if binSt != nil {
		exists = true
		binaryMtime = mtimeIso(binSt)
	}
	if !exists {
		why = "missing: " + binPath
	} else if !executable {
		why = "not executable: " + binPath
	} else if inputError != nil {
		stale = true
		why = *inputError
	} else if newSrc != nil && binSt != nil && newSrc.mtimeNs > binSt.mtimeNs {
		stale = true
		why = "source newer than binary: " + newSrc.path
	} else if kind == "host" && collected.syntaxLib != nil {
		libStat, hasLib := byPath[*collected.syntaxLib]
		var staleDep *buildInputStat
		if hasLib {
			for _, path := range collected.syntaxDeps {
				depStat, has := byPath[path]
				if has && depStat.mtimeNs > libStat.mtimeNs &&
					(staleDep == nil || depStat.mtimeNs > staleDep.mtimeNs) {
					v := depStat
					staleDep = &v
				}
			}
		}
		if staleDep != nil {
			stale = true
			why = "syntax source newer than syntax archive: " + staleDep.path
		} else {
			fresh = true
			why = "fresh"
		}
	} else {
		fresh = true
		why = "fresh"
	}
	var newestSourcePath *string
	if newSrc != nil {
		v := newSrc.path
		newestSourcePath = &v
	}
	info := buildTargetInfo{
		Path:         binPath,
		Exists:       exists,
		Executable:   executable,
		Fresh:        fresh,
		Stale:        stale,
		Why:          why,
		NewestSource: newestSourcePath,
		BinaryMtime:  binaryMtime,
		BuildKey:     nil,
	}
	if kind == "service" && executable {
		info.BuildKey = serviceBuildKey(paths)
	}
	return info
}

var (
	buildRedactTokenRe  = regexp.MustCompile(`(?i)\b(token|secret|password|passwd|authorization|api[_-]?key)\b([\t\n\f\r ]*[=:][\t\n\f\r ]*)("[^"]*"|'[^']*'|[^\t\n\f\r ]+)`)
	buildRedactBearerRe = regexp.MustCompile(`(?i)\bBearer[\t\n\f\r ]+[A-Za-z0-9._~+/=-]+`)
	buildRedactURLRe    = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\t\n\f\r :@]+:[^/\t\n\f\r @]+@`)
)

func redact(text string) string {
	out := text
	out = buildRedactTokenRe.ReplaceAllString(out, "${1}${2}[redacted]")
	out = buildRedactBearerRe.ReplaceAllString(out, "Bearer [redacted]")
	out = buildRedactURLRe.ReplaceAllString(out, "${1}[redacted]@")
	return out
}

func jsTrimEnd(s string) string {
	return strings.TrimRightFunc(s, unicode.IsSpace)
}

func tailOutput(stdout, stderr string) string {
	parts := []string{}
	if strings.TrimSpace(stdout) != "" {
		parts = append(parts, jsTrimEnd(stdout))
	}
	if strings.TrimSpace(stderr) != "" {
		parts = append(parts, jsTrimEnd(stderr))
	}
	text := redact(strings.Join(parts, "\n"))
	if utf16Len(text) > buildMaxTail {
		units := utf16.Encode([]rune(text))
		text = "...\n" + string(utf16.Decode(units[len(units)-buildMaxTail:]))
	}
	return text
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

type buildCommandResult struct {
	ok     bool
	status int
	detail string
}

func runCommand(argv []string, cwd string, env buildEnv) buildCommandResult {
	stdout, stderr, status, spawnErr, overflow := runProcess(argv, cwd, env, 0, false, buildMaxCapture)
	if spawnErr != nil {
		detail := spawnErr.Error()
		if overflow {
			detail = "spawnSync " + argv[0] + " ENOBUFS"
		}
		return buildCommandResult{ok: false, status: 1, detail: detail}
	}
	if overflow {
		return buildCommandResult{ok: false, status: 1, detail: "spawnSync " + argv[0] + " ENOBUFS"}
	}
	detail := tailOutput(stdout, stderr)
	return buildCommandResult{ok: status == 0, status: status, detail: detail}
}

func makefileNewer(binPath, makefilePath string) bool {
	binSt := statPath(binPath)
	makeSt := statPath(makefilePath)
	if binSt == nil || makeSt == nil {
		return false
	}
	return makeSt.mtimeNs > binSt.mtimeNs
}

func buildEnvironment(kind string, env buildEnv, goPath string) buildEnv {
	out := env.clone()
	out["GOPROXY"] = "off"
	out["GOTOOLCHAIN"] = "local"
	out["GOSUMDB"] = "off"
	if kind == "service" {
		out["GO"] = goPath
		out["CGO_ENABLED"] = "0"
	}
	return out
}

func buildService(paths buildPaths, env buildEnv) (buildTargetInfo, error) {
	goRes := resolveGo(env)
	if !goRes.ok {
		return buildTargetInfo{}, buildErr(
			"service build requires Go: "+goRes.why+
				"; build in the dev container (make -C logic-go build) or set GO=/path/to/go", 2)
	}
	makeBin := findOnPath("make", env)
	if makeBin == nil {
		return buildTargetInfo{}, buildErr(
			"service build requires make (not found on PATH); run make -C logic-go build in the dev container", 2)
	}
	argv := []string{*makeBin, "-C", paths.serviceDir}
	if makefileNewer(paths.serviceBin, paths.serviceMakefile) {
		argv = append(argv, "-B")
	}
	argv = append(argv, "build")
	r := runCommand(argv, paths.serviceDir, buildEnvironment("service", env, goRes.path))
	if !r.ok {
		msg := "service build failed (" + strings.Join(argv, " ") + " exit " + strconv.Itoa(r.status) + ")"
		if len(r.detail) > 0 {
			msg += ":\n" + r.detail
		}
		code := r.status
		if code == 0 {
			code = 1
		}
		return buildTargetInfo{}, buildErr(msg, code)
	}
	info := inspectTarget("service", paths, env)
	if !info.Fresh {
		return buildTargetInfo{}, buildErr("service build finished but binary is not fresh: "+info.Why, 1)
	}
	return info, nil
}

func buildHost(paths buildPaths, env buildEnv) (buildTargetInfo, error) {
	tools := resolveHostTools(env)
	if !tools.ok {
		return buildTargetInfo{}, buildErr(
			"host build requires "+tools.why+"; build in the dev container (make -C host-wayland)", 2)
	}
	argv := []string{tools.makeBin, "-C", paths.hostDir}
	if makefileNewer(paths.hostBin, paths.hostMakefile) {
		argv = append(argv, "-B")
	}
	r := runCommand(argv, paths.hostDir, buildEnvironment("host", env, ""))
	if !r.ok {
		msg := "host build failed (" + strings.Join(argv, " ") + " exit " + strconv.Itoa(r.status) + ")"
		if len(r.detail) > 0 {
			msg += ":\n" + r.detail
		}
		code := r.status
		if code == 0 {
			code = 1
		}
		return buildTargetInfo{}, buildErr(msg, code)
	}
	info := inspectTarget("host", paths, env)
	if !info.Fresh {
		return buildTargetInfo{}, buildErr("host build finished but binary is not fresh: "+info.Why, 1)
	}
	return info, nil
}

func jsonQuoteString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

func humanLine(kind, action string, info buildTargetInfo) string {
	line := kind + ": " + action + " path=" + info.Path
	if action == "fresh" || action == "stale" || action == "missing" || action == "not-executable" {
		exists := "0"
		if info.Exists {
			exists = "1"
		}
		executable := "0"
		if info.Executable {
			executable = "1"
		}
		newest := "-"
		if info.NewestSource != nil {
			newest = *info.NewestSource
		}
		binaryMtime := "-"
		if info.BinaryMtime != nil {
			binaryMtime = *info.BinaryMtime
		}
		line += " exists=" + exists +
			" executable=" + executable +
			" why=" + jsonQuoteString(info.Why) +
			" newest_source=" + newest +
			" binary_mtime=" + binaryMtime
	}
	if info.BuildKey != nil {
		line += " build_key=" + *info.BuildKey
	}
	return line
}

func printJSON(w io.Writer, obj any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(obj); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func checkMode(opts buildOpts, paths buildPaths, env buildEnv, stdout io.Writer) int {
	var service *buildTargetInfo
	var host *buildTargetInfo
	if opts.service {
		v := inspectTarget("service", paths, env)
		service = &v
	}
	if opts.host {
		v := inspectTarget("host", paths, env)
		host = &v
	}
	ok := (service == nil || service.Fresh) && (host == nil || host.Fresh)
	if opts.json {
		_ = printJSON(stdout, buildResult{
			Schema: buildSchema, Mode: "check", Ok: ok,
			Service: service, Host: host,
		})
	} else if !opts.quiet {
		if service != nil {
			fmt.Fprintln(stdout, humanLine("service", statusWord(*service), *service))
		}
		if host != nil {
			fmt.Fprintln(stdout, humanLine("host", statusWord(*host), *host))
		}
	}
	if ok {
		return 0
	}
	return 1
}

func buildMode(opts buildOpts, paths buildPaths, env buildEnv, stdout, stderr io.Writer) int {
	var service *buildTargetInfo
	var host *buildTargetInfo
	if opts.service {
		v := inspectTarget("service", paths, env)
		service = &v
	}
	if opts.host {
		v := inspectTarget("host", paths, env)
		host = &v
	}
	resultService := service
	resultHost := host
	code := 0
	if opts.service {
		v, err := buildService(paths, env)
		if err == nil {
			resultService = &v
			if !opts.json && !opts.quiet {
				fmt.Fprintln(stdout, humanLine("service", "ok", v))
			}
		} else {
			var ce *buildCLIError
			if !errors.As(err, &ce) {
				fmt.Fprintf(stderr, "trich-build: %s\n", redact(err.Error()))
				return 1
			}
			fmt.Fprintf(stderr, "trich-build: %s\n", redact(err.Error()))
			if code == 0 {
				code = ce.code
				if code == 0 {
					code = 1
				}
			}
			fi := inspectTarget("service", paths, env)
			resultService = &fi
		}
	}
	if opts.host {
		v, err := buildHost(paths, env)
		if err == nil {
			resultHost = &v
			if !opts.json && !opts.quiet {
				fmt.Fprintln(stdout, humanLine("host", "ok", v))
			}
		} else {
			var ce *buildCLIError
			if !errors.As(err, &ce) {
				fmt.Fprintf(stderr, "trich-build: %s\n", redact(err.Error()))
				return 1
			}
			fmt.Fprintf(stderr, "trich-build: %s\n", redact(err.Error()))
			if code == 0 {
				code = ce.code
				if code == 0 {
					code = 1
				}
			}
			fi := inspectTarget("host", paths, env)
			resultHost = &fi
		}
	}
	ok := code == 0
	var finalService *buildTargetInfo
	var finalHost *buildTargetInfo
	if opts.service {
		finalService = resultService
	}
	if opts.host {
		finalHost = resultHost
	}
	if opts.json {
		_ = printJSON(stdout, buildResult{
			Schema: buildSchema, Mode: "build", Ok: ok,
			Service: finalService, Host: finalHost,
		})
	}
	return code
}

// Main is the Go entry point for bin/trich-build.
func Main(argv []string, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	args := []string{}
	if len(argv) > 1 {
		args = argv[1:]
	}
	env := envMapFromList(environ)
	opts, err := parseBuildArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "trich-build: %s\n", redact(err.Error()))
		var ce *buildCLIError
		if errors.As(err, &ce) && ce.code != 0 {
			return ce.code
		}
		return 1
	}
	if opts.help {
		io.WriteString(stdout, buildUsage())
		return 0
	}
	paths := pathsFor(buildRoot(env))
	if opts.check {
		return checkMode(opts, paths, env, stdout)
	}
	return buildMode(opts, paths, env, stdout, stderr)
}
