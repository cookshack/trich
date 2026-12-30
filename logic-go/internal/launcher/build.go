package launcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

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

func findExecutableOnPath(name string, env map[string]string) string {
	if strings.Contains(name, "/") {
		if executableFile(name) {
			return name
		}
		return ""
	}
	for _, dir := range strings.Split(env["PATH"], ":") {
		if dir == "" {
			dir = "."
		}
		candidate := absClean(filepath.Join(dir, name))
		if executableFile(candidate) {
			return candidate
		}
	}
	return ""
}

func findGoToolchain(env map[string]string) (string, string) {
	goEnv := env["GO"]
	if goEnv != "" {
		if executableFile(goEnv) {
			return goEnv, ""
		}
		return "", "GO=" + goEnv + " is not an executable Go toolchain"
	}
	if executableFile(BakedGo) {
		return BakedGo, ""
	}
	for _, dir := range strings.Split(env["PATH"], ":") {
		if dir == "" {
			dir = "."
		}
		candidate := absClean(filepath.Join(dir, "go"))
		if executableFile(candidate) {
			return candidate, ""
		}
	}
	return "", "no Go toolchain on this host"
}

type buildDecision struct {
	rebuild bool
	why     string
	rebuilt bool
}

type statResult struct {
	fi  os.FileInfo
	err error
}

type makeCache struct {
	stats map[string]statResult
	dirs  map[string][]string
}

func newMakeCache() *makeCache {
	return &makeCache{stats: map[string]statResult{}, dirs: map[string][]string{}}
}

func (c *makeCache) stat(path string) statResult {
	if res, ok := c.stats[path]; ok {
		return res
	}
	fi, err := os.Stat(path)
	res := statResult{fi: fi, err: err}
	c.stats[path] = res
	return res
}

func (c *makeCache) readDir(dir string) ([]string, bool) {
	if names, ok := c.dirs[dir]; ok {
		return names, names != nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.dirs[dir] = nil
		return nil, false
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	c.dirs[dir] = names
	return names, true
}

func makefileLogicalLines(text string) []string {
	out := []string{}
	cur := ""
	for _, raw := range strings.Split(text, "\n") {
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

var makeVarRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(\?=|:=|\+=|=)\s*(.*)$`)

func parseMakeVariables(text string, env map[string]string) map[string]string {
	vars := map[string]string{}
	for _, line := range makefileLogicalLines(text) {
		if strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := makeVarRe.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		name, op, value := m[1], m[2], m[3]
		switch op {
		case "+=":
			prev := vars[name]
			if prev != "" {
				vars[name] = prev + " " + value
			} else {
				vars[name] = " " + value
			}
		case "?=":
			if _, has := vars[name]; !has {
				if _, inEnv := env[name]; !inEnv {
					vars[name] = value
				}
			}
		default:
			vars[name] = value
		}
	}
	return vars
}

func expandMakeWildcard(pattern, cwd string, cache *makeCache) []string {
	full := pattern
	if !filepath.IsAbs(full) {
		full = absClean(filepath.Join(cwd, pattern))
	}
	parts := []string{}
	for _, p := range strings.Split(full, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	bases := []string{"."}
	if strings.HasPrefix(full, "/") {
		bases = []string{"/"}
	}
	var walk func(dirs []string, index int) []string
	walk = func(dirs []string, index int) []string {
		out := []string{}
		if index >= len(parts) {
			return dirs
		}
		part := parts[index]
		if !strings.ContainsAny(part, "*?") {
			for _, dir := range dirs {
				out = append(out, filepath.Join(dir, part))
			}
			return walk(out, index+1)
		}
		escaped := regexp.QuoteMeta(part)
		pattern := "^" + strings.ReplaceAll(strings.ReplaceAll(escaped, `\*`, ".*"), `\?`, ".") + "$"
		re := regexp.MustCompile(pattern)
		next := []string{}
		for _, dir := range dirs {
			names, ok := cache.readDir(dir)
			if !ok {
				continue
			}
			for _, name := range names {
				if re.MatchString(name) {
					next = append(next, filepath.Join(dir, name))
				}
			}
		}
		return walk(next, index+1)
	}
	if len(parts) == 0 {
		return []string{full}
	}
	results := walk(bases, 0)
	out := []string{}
	for _, p := range results {
		res := cache.stat(p)
		if res.err == nil && res.fi.Mode().IsRegular() {
			out = append(out, p)
		}
	}
	return out
}

func expandMakeValue(text string, vars map[string]string, cache *makeCache, depth int, hostDir string) (string, error) {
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
			pat, err := expandMakeValue(strings.TrimSpace(inner[len("wildcard "):]), vars, cache, depth+1, hostDir)
			if err != nil {
				return "", err
			}
			out.WriteString(strings.Join(expandMakeWildcard(pat, hostDir, cache), " "))
		} else {
			nameExp, err := expandMakeValue(inner, vars, cache, depth+1, hostDir)
			if err != nil {
				return "", err
			}
			name := strings.TrimSpace(nameExp)
			value, ok := vars[name]
			if !ok {
				return "", fmt.Errorf("undefined host build Makefile variable: %s", name)
			}
			expanded, err := expandMakeValue(value, vars, cache, depth+1, hostDir)
			if err != nil {
				return "", err
			}
			out.WriteString(expanded)
		}
		i = j
	}
	return out.String(), nil
}

type hostDeps struct {
	hostSources   []string
	hostHeaders   []string
	clientSources []string
	coreSources   []string
	coreHeaders   []string
	syntaxHeaders []string
	syntaxDeps    []string
	syntaxLib     string
	protocolXmls  []string
}

func hostMakefileDeps(hostDir string, env map[string]string, cache *makeCache) (*hostDeps, error) {
	makefile := filepath.Join(hostDir, "Makefile")
	data, err := os.ReadFile(makefile)
	if err != nil {
		return nil, fmt.Errorf("cannot read host build Makefile %s: %s", makefile, errText(err))
	}
	vars := parseMakeVariables(string(data), env)
	if val, ok := env["WAYLAND_PROTOCOLS_DIR"]; ok {
		vars["WAYLAND_PROTOCOLS_DIR"] = val
	}
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return absClean(filepath.Join(hostDir, p))
	}
	words := func(name string) ([]string, error) {
		value, ok := vars[name]
		if !ok {
			return nil, fmt.Errorf("host build Makefile missing variable: %s", name)
		}
		expanded, err := expandMakeValue(value, vars, cache, 0, hostDir)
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
	buildWords, err := words("BUILD_DIR")
	if err != nil {
		return nil, err
	}
	buildDir := "build"
	if len(buildWords) > 0 {
		buildDir = buildWords[0]
	}
	coreWords, err := words("CORE_DIR")
	if err != nil {
		return nil, err
	}
	coreDir := "../slice"
	if len(coreWords) > 0 {
		coreDir = coreWords[0]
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
		rel = strings.TrimSuffix(rel, ".o")
		coreSources = append(coreSources, resolve(filepath.Join(coreDir, rel+".c")))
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
	syntaxLib := ""
	if len(syntaxLibs) > 0 {
		syntaxLib = syntaxLibs[0]
	}
	protocolXmls := []string{}
	xdp, err := pathsFrom("XDG_SHELL_XML")
	if err != nil {
		return nil, err
	}
	vp, err := pathsFrom("VIEWPORTER_XML")
	if err != nil {
		return nil, err
	}
	protocolXmls = append(protocolXmls, xdp...)
	protocolXmls = append(protocolXmls, vp...)
	return &hostDeps{
		hostSources: hostSources, hostHeaders: hostHeaders,
		clientSources: clientSources, coreSources: coreSources,
		coreHeaders: coreHeaders, syntaxHeaders: syntaxHeaders,
		syntaxDeps: syntaxDeps, syntaxLib: syntaxLib,
		protocolXmls: protocolXmls,
	}, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err.Error()
	}
	return err.Error()
}

func requiredInputMtime(path string, cache *makeCache) (int64, string) {
	res := cache.stat(path)
	if res.err != nil {
		return 0, "missing or unreadable build input " + path + ": " + errText(res.err)
	}
	if !res.fi.Mode().IsRegular() {
		return 0, "build input is not a regular file: " + path
	}
	return res.fi.ModTime().UnixNano(), ""
}

func hostBuildRequired(cfg *launcherConfig) buildDecision {
	fi, err := os.Stat(cfg.hostBin)
	if err != nil || !fi.Mode().IsRegular() || !executableFile(cfg.hostBin) {
		return buildDecision{rebuild: true, why: "missing or not executable host binary"}
	}
	binMtime := fi.ModTime().UnixNano()
	cache := newMakeCache()
	deps, err := hostMakefileDeps(cfg.hostDir, cfg.env, cache)
	if err != nil {
		return buildDecision{rebuild: true, why: err.Error()}
	}
	inputs := []string{filepath.Join(cfg.hostDir, "Makefile")}
	inputs = append(inputs, deps.hostSources...)
	inputs = append(inputs, deps.hostHeaders...)
	inputs = append(inputs, deps.clientSources...)
	inputs = append(inputs, deps.coreSources...)
	inputs = append(inputs, deps.coreHeaders...)
	inputs = append(inputs, deps.syntaxHeaders...)
	inputs = append(inputs, deps.syntaxDeps...)
	seen := map[string]bool{}
	for _, p := range inputs {
		if seen[p] {
			continue
		}
		seen[p] = true
		mtime, why := requiredInputMtime(p, cache)
		if why != "" {
			return buildDecision{rebuild: true, why: why}
		}
		if mtime > binMtime {
			return buildDecision{rebuild: true, why: "source newer than host binary: " + p}
		}
	}
	for _, p := range deps.protocolXmls {
		if seen[p] {
			continue
		}
		seen[p] = true
		mtime, why := requiredInputMtime(p, cache)
		if why != "" {
			return buildDecision{rebuild: true, why: why}
		}
		if mtime > binMtime {
			return buildDecision{rebuild: true, why: "protocol newer than host binary: " + p}
		}
	}
	if deps.syntaxLib == "" {
		return buildDecision{rebuild: true, why: "host build Makefile missing variable: SYNTAX_LIB"}
	}
	syntaxMtime, why := requiredInputMtime(deps.syntaxLib, cache)
	if why != "" {
		return buildDecision{rebuild: true, why: "missing syntax archive: " + deps.syntaxLib}
	}
	for _, p := range deps.syntaxDeps {
		mtime, why := requiredInputMtime(p, cache)
		if why != "" {
			return buildDecision{rebuild: true, why: why}
		}
		if mtime > syntaxMtime {
			return buildDecision{rebuild: true, why: "syntax source newer than syntax archive: " + p}
		}
	}
	if syntaxMtime > binMtime {
		return buildDecision{rebuild: true, why: "syntax archive newer than host binary: " + deps.syntaxLib}
	}
	return buildDecision{rebuild: false, why: "host binary up to date"}
}

func buildHost(cfg *launcherConfig, state *launcherState) (buildDecision, error) {
	if cfg.generationDir != "" {
		if !executableFile(cfg.hostBin) {
			return buildDecision{}, cliErr("published build generation is missing executable host binary: "+cfg.hostBin+
				"; run bin/trich-merge-build in the dev container", 1)
		}
		return buildDecision{rebuilt: false, why: "published build generation " + cfg.generationID + " (host " + cfg.hostBin + ")"}, nil
	}
	if cfg.noBuild {
		if !executableFile(cfg.hostBin) {
			return buildDecision{}, cliErr("host binary missing or not executable (build with: "+HostBuildCmd+"): "+cfg.hostBin, 1)
		}
		return buildDecision{rebuilt: false, why: "disabled by --no-build"}, nil
	}
	need := hostBuildRequired(cfg)
	if !need.rebuild {
		return need, nil
	}
	cmd := exec.Command("make", "-C", cfg.hostDir)
	cmd.Dir = cfg.root
	cmd.Env = envSlice(cfg.env)
	out, err := cmd.CombinedOutput()
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return buildDecision{}, cliErr("host build failed: cannot run make ("+HostBuildCmd+"): "+err.Error(), 1)
		}
		text := strings.TrimSpace(string(out))
		msg := fmt.Sprintf("host build failed (%s exit %d)", HostBuildCmd, ee.ExitCode())
		if text != "" {
			msg += ":\n" + text
		}
		msg += "\nBuild the host in the dev container: " + HostBuildCmd +
			" (needs a C compiler and Wayland/xkbcommon/fontconfig/freetype2/harfbuzz dev packages)"
		return buildDecision{}, cliErr(msg, 1)
	}
	if !executableFile(cfg.hostBin) {
		return buildDecision{}, cliErr("host build succeeded but binary is missing (expected from "+HostBuildCmd+"): "+cfg.hostBin, 1)
	}
	return buildDecision{rebuilt: true, why: need.why}, nil
}

func serviceBinaryRebuild(cfg *launcherConfig) buildDecision {
	fi, err := os.Stat(cfg.serviceBin)
	if err != nil || !fi.Mode().IsRegular() || !executableFile(cfg.serviceBin) {
		return buildDecision{rebuild: true, why: "missing or not executable: " + cfg.serviceBin}
	}
	binMtime := fi.ModTime().UnixNano()
	names := []string{"go.mod", "Makefile"}
	var walk func(rel string) error
	walk = func(rel string) error {
		abs := cfg.serviceDir
		if rel != "" {
			abs = filepath.Join(cfg.serviceDir, rel)
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			child := ent.Name()
			if rel != "" {
				child = filepath.Join(rel, ent.Name())
			}
			if ent.IsDir() {
				if rel == "" && ent.Name() == ".build" {
					continue
				}
				if ent.Name() == ".git" {
					continue
				}
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			if strings.HasSuffix(ent.Name(), ".go") &&
				!strings.HasSuffix(ent.Name(), "_test.go") {
				names = append(names, child)
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return buildDecision{rebuild: true, why: "cannot read service sources in " + cfg.serviceDir + ": " + errText(err)}
	}
	rootEntries, err := os.ReadDir(cfg.serviceDir)
	if err != nil {
		return buildDecision{rebuild: true, why: "cannot read service sources in " + cfg.serviceDir + ": " + errText(err)}
	}
	for _, ent := range rootEntries {
		if ent.Name() == "go.sum" {
			names = append(names, "go.sum")
			break
		}
	}
	for _, name := range names {
		p := filepath.Join(cfg.serviceDir, name)
		sfi, err := os.Stat(p)
		if err != nil || !sfi.Mode().IsRegular() {
			return buildDecision{rebuild: true, why: "missing or unreadable service build input: " + p}
		}
		if sfi.ModTime().UnixNano() > binMtime {
			return buildDecision{rebuild: true, why: "older than " + p}
		}
	}
	return buildDecision{rebuild: false}
}

func servicePreflight(cfg *launcherConfig) error {
	if cfg.generationDir != "" {
		if !executableFile(cfg.serviceBin) {
			return cliErr("published build generation is missing executable service binary: "+cfg.serviceBin+
				"; run bin/trich-merge-build in the dev container", 1)
		}
		return nil
	}
	build := serviceBinaryRebuild(cfg)
	if !build.rebuild {
		return nil
	}
	goBin, goWhy := findGoToolchain(cfg.env)
	if goBin != "" {
		return nil
	}
	return cliErr("service binary is stale/missing ("+build.why+"); "+goWhy+
		". Build it in the dev container: "+ServiceBuildCmd+" (or set GO=/path/to/go).", 1)
}

type hostTooling struct {
	ok        bool
	makeBin   string
	cc        string
	pkgConfig string
	why       string
}

func hostBuildTooling(cfg *launcherConfig) hostTooling {
	makeBin := findExecutableOnPath("make", cfg.env)
	ccEnv := cfg.env["CC"]
	cc := ""
	if ccEnv != "" && !strings.Contains(ccEnv, " ") && executableFile(ccEnv) {
		cc = ccEnv
	}
	if cc == "" {
		cc = findExecutableOnPath("cc", cfg.env)
	}
	if cc == "" {
		cc = findExecutableOnPath("gcc", cfg.env)
	}
	if cc == "" {
		cc = findExecutableOnPath("clang", cfg.env)
	}
	pkgConfig := findExecutableOnPath("pkg-config", cfg.env)
	missing := []string{}
	if makeBin == "" {
		missing = append(missing, "make")
	}
	if cc == "" {
		missing = append(missing, "C compiler (cc)")
	}
	if pkgConfig == "" {
		missing = append(missing, "pkg-config")
	}
	if len(missing) > 0 {
		return hostTooling{ok: false, why: strings.Join(missing, ", ") + " not found on PATH"}
	}
	return hostTooling{ok: true, makeBin: makeBin, cc: cc, pkgConfig: pkgConfig}
}

func envSlice(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func envMapFromSlice(environ []string) map[string]string { return envMap(environ) }
