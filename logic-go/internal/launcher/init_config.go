package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode"
)

const (
	InitSchema          = "trich-init/v1"
	InitInputSchema     = "trich-init-input/v1"
	DeclarativeInitFile = "init.json"
)

var (
	profileNamePattern = regexp.MustCompile(`^[A-Z][a-z]+$`)
	optionNamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	namedKeyPattern    = regexp.MustCompile(`^(?:F(?:[1-9]|1[0-9]|2[0-4])|SPC|SPACE|RET|ENTER|TAB|ESC|DEL|BS|BACKSPACE|UP|DOWN|LEFT|RIGHT|HOME|END|PAGEUP|PAGEDOWN|INSERT|INS)$`)
)

const (
	maxInitNameLen         = 128
	maxInitKeyLen          = 128
	maxInitPathLen         = 4096
	maxInitKeyTokens       = 16
	maxInitInputBytes      = 1024 * 1024
	maxInitSectionCount    = 1024
	maxInitOptionDepth     = 64
	maxInitBindingSurfaces = 16
)

var initBindingSurfaces = map[string]bool{
	"about": true, "ascii": true, "buffers": true, "calendar": true,
	"code": true, "code-sessions": true, "core": true, "describe": true,
	"describe-bindings": true, "describe-command": true, "describe-key": true,
	"dir": true, "docker": true, "docker-details": true, "editable": true,
	"global": true, "man": true, "markdown": true, "messages": true,
	"options": true, "output": true, "processes": true, "samples": true,
	"search": true, "test-buf": true, "vc": true,
}

type initError struct {
	Code     string
	Message  string
	ExitCode int
}

func (e *initError) Error() string { return e.Message }

func newInitError(code, message string, exit int) error {
	return &initError{Code: code, Message: message, ExitCode: exit}
}

func validateInitProfileName(name string) error {
	if !profileNamePattern.MatchString(name) {
		return newInitError("invalid_profile", "profile name must match ^[A-Z][a-z]+$", 2)
	}
	return nil
}

func configHomeDir(env map[string]string) string {
	if xdg := env["XDG_CONFIG_HOME"]; xdg != "" {
		return xdg
	}
	home := env["HOME"]
	if home == "" {
		home = fallbackHomeDir()
	}
	return filepath.Join(home, ".config")
}

func resolveLauncherProfileDir(profile string, profileDirOpt *string, env map[string]string) (string, error) {
	if err := validateInitProfileName(profile); err != nil {
		return "", err
	}
	if profileDirOpt != nil && *profileDirOpt != "" {
		if hasControl(*profileDirOpt) {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		abs, err := filepath.Abs(*profileDirOpt)
		if err != nil {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		return abs, nil
	}
	if envDir := env["TRICH_NATIVE_PROFILE_DIR"]; envDir != "" {
		if hasControl(envDir) {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		abs, err := filepath.Abs(envDir)
		if err != nil {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		return abs, nil
	}
	base := configHomeDir(env)
	defaultDir := filepath.Join(base, "trich", "profile", profile)
	if hasControl(defaultDir) {
		return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
	}
	abs, err := filepath.Abs(defaultDir)
	if err != nil {
		return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
	}
	return abs, nil
}

func globalStorePath(env map[string]string) string {
	return filepath.Join(configHomeDir(env), "trich", "global.json")
}

func globalInitPath(env map[string]string) string {
	return filepath.Join(configHomeDir(env), "trich", DeclarativeInitFile)
}

func fallbackHomeDir() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	return "/home/matt"
}

func userHome(env map[string]string) string {
	if h := env["HOME"]; h != "" {
		return h
	}
	return fallbackHomeDir()
}

func lstatOrNil(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return fi, nil
}

func inspectInitProfileDir(dir string) (string, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "missing", nil
		}
		return "", newInitError("invalid_profile_dir", "cannot inspect profile directory", 2)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", newInitError("invalid_profile_dir", "profile directory must not be a symlink", 2)
	}
	if !fi.IsDir() {
		return "", newInitError("invalid_profile_dir", "profile directory must be a directory", 2)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return "", newInitError("invalid_profile_dir", "profile directory is not owned by the current user", 2)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return "", newInitError("invalid_profile_dir", "profile directory is group/other writable", 2)
	}
	return "dir", nil
}

func inspectInitFile(file string) (missing bool, err error) {
	fi, err := os.Lstat(file)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, newInitError("invalid_init_file", "cannot inspect init file", 2)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, newInitError("init_symlink", "init file must not be a symlink", 2)
	}
	if !fi.Mode().IsRegular() {
		return false, newInitError("init_not_regular", "init file must be a regular file", 2)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return false, newInitError("init_not_owned", "init file is not owned by the current user", 2)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return false, newInitError("init_unsafe_permissions", "init file is group/other writable", 2)
	}
	return false, nil
}

func normalizeLexical(absPath string) string {
	segs := strings.Split(absPath, "/")
	out := make([]string, 0, len(segs))
	for _, seg := range segs {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, seg)
	}
	if len(out) == 0 {
		return "/"
	}
	return "/" + strings.Join(out, "/")
}

type expandedInitPath struct {
	raw       string
	lexical   string
	dirIntent bool
}

func expandInitPath(raw any, home, kind string) (*expandedInitPath, error) {
	code := "invalid_path"
	if kind == "root" {
		code = "invalid_root"
	}
	s, ok := raw.(string)
	if !ok || len(s) == 0 || jsStringLength(s) > maxInitPathLen || hasControl(s) {
		return nil, newInitError(code, "invalid path", 2)
	}
	dirIntent := strings.HasSuffix(s, "/") || s == "~" || s == ":" || s == "home:"
	homeClean := home
	if strings.HasSuffix(homeClean, "/") {
		homeClean = homeClean[:len(homeClean)-1]
	}
	var expanded string
	switch {
	case s == "~" || s == ":" || s == "home:":
		expanded = homeClean
	case strings.HasPrefix(s, "~/"):
		expanded = homeClean + "/" + s[2:]
	case strings.HasPrefix(s, "~"):
		return nil, newInitError(code, "invalid path", 2)
	case strings.HasPrefix(s, "home:"):
		expanded = homeClean + "/" + s[5:]
	case strings.HasPrefix(s, ":"):
		expanded = homeClean + "/" + s[1:]
	case strings.HasPrefix(s, "/"):
		expanded = s
	default:
		return nil, newInitError(code, "invalid path", 2)
	}
	if !strings.HasPrefix(expanded, "/") {
		return nil, newInitError(code, "invalid path", 2)
	}
	lexical := normalizeLexical(expanded)
	if lexical == "/" {
		return nil, newInitError(code, "invalid path", 2)
	}
	return &expandedInitPath{raw: s, lexical: lexical, dirIntent: dirIntent}, nil
}

type resolvedInitTarget struct {
	raw       string
	resolved  string
	isDir     bool
	dirIntent bool
	missing   bool
}

func resolveInitTarget(raw any, home, kind string) (*resolvedInitTarget, error) {
	code := "invalid_path"
	if kind == "root" {
		code = "invalid_root"
	}
	expanded, err := expandInitPath(raw, home, kind)
	if err != nil {
		return nil, err
	}
	resolved := expanded.lexical
	missing := false
	isDir := false
	real, rerr := filepath.EvalSymlinks(expanded.lexical)
	if rerr != nil {
		if errors.Is(rerr, os.ErrNotExist) || errors.Is(rerr, syscall.ENOTDIR) || errors.Is(rerr, syscall.ENOENT) {
			missing = true
		} else {
			return nil, newInitError(code, "cannot inspect path", 2)
		}
	} else {
		resolved = real
		fi, serr := os.Stat(resolved)
		if serr != nil {
			if errors.Is(serr, os.ErrNotExist) || errors.Is(serr, syscall.ENOTDIR) {
				missing = true
			} else {
				return nil, newInitError(code, "cannot inspect path", 2)
			}
		} else {
			isDir = fi.IsDir()
		}
	}
	if resolved == "/" {
		return nil, newInitError(code, "invalid path", 2)
	}
	return &resolvedInitTarget{raw: expanded.raw, resolved: resolved, isDir: isDir, dirIntent: expanded.dirIntent, missing: missing}, nil
}

func deriveInitRoot(target *resolvedInitTarget, kind string) (string, error) {
	if kind == "root" {
		if !target.missing && !target.isDir {
			return "", newInitError("invalid_root", "root path must be a directory", 2)
		}
		return target.resolved, nil
	}
	if target.isDir || target.dirIntent {
		return target.resolved, nil
	}
	parent := filepath.Dir(target.resolved)
	if parent == "/" || parent == "." || parent == "" {
		return "", newInitError("invalid_path", "path root would be filesystem root", 2)
	}
	return parent, nil
}

func validateInitCommandName(name any) (string, error) {
	s, ok := name_val(name)
	if !ok || len(s) == 0 || jsStringLength(s) > maxInitNameLen || jsTrimSpace(s) != s || hasControl(s) {
		return "", newInitError("invalid_command", "invalid command name", 2)
	}
	return s, nil
}

func validateInitPlaceName(name any) (string, error) {
	s, ok := name_val(name)
	if !ok || len(s) == 0 || jsStringLength(s) > maxInitNameLen || jsTrimSpace(s) != s || hasControl(s) {
		return "", newInitError("invalid_place", "invalid place name", 2)
	}
	return s, nil
}

func name_val(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func jsStringLength(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, size := decodeWTF8Unit(s, i)
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
		i += size
	}
	return n
}

func jsTrimSpace(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', '\u00a0', '\u2028', '\u2029', '\ufeff':
			return true
		}
		return unicode.Is(unicode.Zs, r)
	})
}

func validateInitOptionName(name string) error {
	if len(name) == 0 || jsStringLength(name) > maxInitNameLen || !optionNamePattern.MatchString(name) {
		return newInitError("invalid_option_name", "invalid option name", 2)
	}
	return nil
}

func validateInitKeyToken(token string) error {
	rest := token
	for len(rest) > 2 && (strings.HasPrefix(rest, "C-") || strings.HasPrefix(rest, "A-")) {
		rest = rest[2:]
	}
	if namedKeyPattern.MatchString(rest) {
		return nil
	}
	if len(rest) == 1 {
		code := rest[0]
		if code >= 0x21 && code <= 0x7e {
			return nil
		}
	}
	return newInitError("invalid_key", "invalid key sequence", 2)
}

func validateInitBindingSurfaces(value any) ([]string, error) {
	var items []any
	switch v := value.(type) {
	case []any:
		items = v
	case []string:
		items = make([]any, 0, len(v))
		for _, item := range v {
			items = append(items, item)
		}
	default:
		return nil, newInitError("invalid_surfaces", "invalid binding surfaces", 2)
	}
	if len(items) == 0 || len(items) > maxInitBindingSurfaces {
		return nil, newInitError("invalid_surfaces", "invalid binding surfaces", 2)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s, ok := raw.(string)
		if !ok || !initBindingSurfaces[s] {
			return nil, newInitError("invalid_surfaces", "invalid binding surfaces", 2)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, newInitError("invalid_surfaces", "invalid binding surfaces", 2)
	}
	sortJSStrings(out)
	return out, nil
}

func validateInitKey(key any) (string, error) {
	s, ok := key.(string)
	if !ok || len(s) == 0 || len(s) > maxInitKeyLen || hasControl(s) {
		return "", newInitError("invalid_key", "invalid key sequence", 2)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return "", newInitError("invalid_key", "invalid key sequence", 2)
		}
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", newInitError("invalid_key", "invalid key sequence", 2)
	}
	// JS split(/ +/) collapses runs of spaces.
	tokens := regexp.MustCompile(` +`).Split(trimmed, -1)
	if len(tokens) == 0 || len(tokens) > maxInitKeyTokens {
		return "", newInitError("invalid_key", "invalid key sequence", 2)
	}
	for _, tok := range tokens {
		if err := validateInitKeyToken(tok); err != nil {
			return "", err
		}
	}
	return strings.Join(tokens, " "), nil
}

func cloneInitOption(value any) (any, error) {
	return cloneInitOptionValue(value, 0)
}

func cloneInitOptionValue(value any, depth int) (any, error) {
	switch v := value.(type) {
	case nil, string, bool:
		return v, nil
	case json.Number:
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, newInitError("invalid_option_value", "option value must be a finite number", 2)
		}
		if f == 0 {
			return json.Number("0"), nil
		}
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, newInitError("invalid_option_value", "option value must be a finite number", 2)
		}
		return v, nil
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, newInitError("invalid_option_value", "option value must be a finite number", 2)
		}
		return v, nil
	case int, int64, int32, uint64:
		return v, nil
	case []any:
		if maxInitOptionDepth > 0 && depth > maxInitOptionDepth {
			return nil, newInitError("invalid_option_value", "option value exceeds nesting limit", 2)
		}
		out := make([]any, 0, len(v))
		for _, item := range v {
			cloned, err := cloneInitOptionValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, cloned)
		}
		return out, nil
	case map[string]any:
		if maxInitOptionDepth > 0 && depth > maxInitOptionDepth {
			return nil, newInitError("invalid_option_value", "option value exceeds nesting limit", 2)
		}
		out := make(map[string]any, len(v))
		for k, val := range v {
			cloned, err := cloneInitOptionValue(val, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = cloned
		}
		return out, nil
	default:
		return nil, newInitError("invalid_option_value", "option value is not JSON-serializable", 2)
	}
}

type initCommand struct {
	name         string
	kind         string
	key          *string
	description  string
	path         string
	resolvedPath string
	place        bool

	root    string
	missing bool
}

type initPlace struct {
	name         string
	path         string
	resolvedPath string

	root    string
	missing bool
}

type initBinding struct {
	command  string
	surfaces []string
}

type initCollector struct {
	home             string
	options          map[string]any
	commands         map[string]*initCommand
	bindings         map[string]*initBinding
	places           map[string]*initPlace
	explicitRoots    map[string]bool
	explicitRootList []string
	warnings         map[string]bool
}

func newInitCollector(home string) *initCollector {
	return &initCollector{
		home:          home,
		options:       map[string]any{},
		commands:      map[string]*initCommand{},
		bindings:      map[string]*initBinding{},
		places:        map[string]*initPlace{},
		explicitRoots: map[string]bool{},
		warnings:      map[string]bool{},
	}
}

func (c *initCollector) addOption(name string, value any) error {
	if err := validateInitOptionName(name); err != nil {
		return err
	}
	cloned, err := cloneInitOption(value)
	if err != nil {
		return err
	}
	c.options[name] = cloned
	return nil
}

func (c *initCollector) registerGo(keyVal, nameVal, pathVal any, isPlace bool) error {
	normKey, err := validateInitKey(keyVal)
	if err != nil {
		return err
	}
	name, err := validateInitCommandName(nameVal)
	if err != nil {
		return err
	}
	target, err := resolveInitTarget(pathVal, c.home, "path")
	if err != nil {
		return err
	}
	root, err := deriveInitRoot(target, "path")
	if err != nil {
		return err
	}
	cmd := &initCommand{
		name: name, kind: "go", key: &normKey,
		description: "Open " + target.raw, path: target.raw,
		resolvedPath: target.resolved, place: isPlace,
		root: root, missing: target.missing,
	}
	c.commands[name] = cmd
	c.bindings[normKey] = &initBinding{command: name}
	return nil
}

func (c *initCollector) addBind(keyVal, commandVal any, surfaces []string) error {
	normKey, err := validateInitKey(keyVal)
	if err != nil {
		return err
	}
	cmdName, err := validateInitCommandName(commandVal)
	if err != nil {
		return err
	}
	binding := &initBinding{command: cmdName}
	if len(surfaces) > 0 {
		binding.surfaces = append([]string(nil), surfaces...)
	}
	c.bindings[normKey] = binding
	return nil
}

func (c *initCollector) registerPlace(nameVal, pathVal any, keyProvided bool, keyVal any) error {
	name, err := validateInitPlaceName(nameVal)
	if err != nil {
		return err
	}
	var normKey string
	var commandName string
	if keyProvided {
		normKey, err = validateInitKey(keyVal)
		if err != nil {
			return err
		}
		commandName, err = validateInitCommandName("go " + strings.ToLower(name))
		if err != nil {
			return err
		}
	}
	target, err := resolveInitTarget(pathVal, c.home, "path")
	if err != nil {
		return err
	}
	root, err := deriveInitRoot(target, "path")
	if err != nil {
		return err
	}
	if keyProvided {
		cmd := &initCommand{
			name: commandName, kind: "go", key: &normKey,
			description: "Open " + target.raw, path: target.raw,
			resolvedPath: target.resolved, place: true,
			root: root, missing: target.missing,
		}
		c.commands[commandName] = cmd
		c.bindings[normKey] = &initBinding{command: commandName}
	}
	c.places[name] = &initPlace{
		name: name, path: target.raw, resolvedPath: target.resolved,
		root: root, missing: target.missing,
	}
	return nil
}

func (c *initCollector) addOpenCommand(nameVal, pathVal any) error {
	name, err := validateInitCommandName(nameVal)
	if err != nil {
		return err
	}
	target, err := resolveInitTarget(pathVal, c.home, "path")
	if err != nil {
		return err
	}
	root, err := deriveInitRoot(target, "path")
	if err != nil {
		return err
	}
	c.commands[name] = &initCommand{
		name: name, kind: "go", key: nil,
		description: "Open " + target.raw, path: target.raw,
		resolvedPath: target.resolved, place: false,
		root: root, missing: target.missing,
	}
	return nil
}

func (c *initCollector) addRoot(rawPath any) error {
	target, err := resolveInitTarget(rawPath, c.home, "root")
	if err != nil {
		return err
	}
	root, err := deriveInitRoot(target, "root")
	if err != nil {
		return err
	}
	wasMissing := c.explicitRoots[root]
	c.explicitRoots[root] = target.missing || wasMissing
	c.explicitRootList = append(c.explicitRootList, target.raw)
	return nil
}

type initConfig struct {
	Schema   string
	Profile  string
	InitFile string
	Options  map[string]any
	Commands []any
	Bindings []any
	Places   []any
	Roots    []string
	Warnings []string
	// ExplicitRoots keeps raw path strings (collector explicitRootPaths) for
	// potential conversion/parity tests.
	ExplicitRoots []string
}

func (c *initCollector) finalize(profile, initFile string) *initConfig {
	opts := make(map[string]any, len(c.options))
	optKeys := make([]string, 0, len(c.options))
	for k := range c.options {
		optKeys = append(optKeys, k)
	}
	sortJSStrings(optKeys)
	for _, k := range optKeys {
		opts[k] = c.options[k]
	}

	cmdNames := make([]string, 0, len(c.commands))
	for k := range c.commands {
		cmdNames = append(cmdNames, k)
	}
	sortJSStrings(cmdNames)
	commands := make([]any, 0, len(cmdNames))
	for _, name := range cmdNames {
		cmd := c.commands[name]
		var key any = nil
		if cmd.key != nil {
			key = *cmd.key
		}
		commands = append(commands, map[string]any{
			"name":          cmd.name,
			"kind":          cmd.kind,
			"key":           key,
			"description":   cmd.description,
			"path":          cmd.path,
			"resolved_path": cmd.resolvedPath,
			"place":         cmd.place,
		})
	}

	bindingKeys := make([]string, 0, len(c.bindings))
	for k := range c.bindings {
		bindingKeys = append(bindingKeys, k)
	}
	sortJSStrings(bindingKeys)
	bindings := make([]any, 0, len(bindingKeys))
	for _, k := range bindingKeys {
		binding := c.bindings[k]
		entry := map[string]any{"key": k, "command": binding.command}
		if len(binding.surfaces) > 0 {
			surfaces := make([]any, 0, len(binding.surfaces))
			for _, surface := range binding.surfaces {
				surfaces = append(surfaces, surface)
			}
			entry["surfaces"] = surfaces
		}
		bindings = append(bindings, entry)
	}

	placeNames := make([]string, 0, len(c.places))
	for k := range c.places {
		placeNames = append(placeNames, k)
	}
	sortJSStrings(placeNames)
	places := make([]any, 0, len(placeNames))
	for _, name := range placeNames {
		p := c.places[name]
		places = append(places, map[string]any{
			"name":          p.name,
			"path":          p.path,
			"resolved_path": p.resolvedPath,
		})
	}

	rootSet := map[string]bool{}
	pathMissing := false
	for root, missing := range c.explicitRoots {
		rootSet[root] = true
		if missing {
			pathMissing = true
		}
	}
	for name, cmd := range c.commands {
		if c.commands[name] != nil {
			rootSet[cmd.root] = true
			if cmd.missing {
				pathMissing = true
			}
		}
	}
	for name, p := range c.places {
		if c.places[name] != nil {
			rootSet[p.root] = true
			if p.missing {
				pathMissing = true
			}
		}
	}
	roots := make([]string, 0, len(rootSet))
	for r := range rootSet {
		roots = append(roots, r)
	}
	sortJSStrings(roots)

	warnSet := map[string]bool{}
	for code := range c.warnings {
		warnSet[code] = true
	}
	if pathMissing {
		warnSet["path_missing"] = true
	}
	warnings := make([]string, 0, len(warnSet))
	for code := range warnSet {
		warnings = append(warnings, code)
	}
	sortJSStrings(warnings)

	explicitRoots := append([]string(nil), c.explicitRootList...)
	return &initConfig{
		Schema:        InitSchema,
		Profile:       profile,
		InitFile:      initFile,
		Options:       opts,
		Commands:      commands,
		Bindings:      bindings,
		Places:        places,
		Roots:         roots,
		Warnings:      warnings,
		ExplicitRoots: explicitRoots,
	}
}

func (c *initCollector) warn(code string) { c.warnings[code] = true }

func readDeclarativeSource(file string) (any, error) {
	fd, err := syscall.Open(file, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if err == syscall.ELOOP {
			return nil, newInitError("init_symlink", "init file must not be a symlink", 2)
		}
		return nil, newInitError("invalid_init_file", "cannot inspect init file", 2)
	}
	f := os.NewFile(uintptr(fd), file)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, newInitError("invalid_init_file", "cannot inspect init file", 2)
	}
	if fst.Mode()&os.ModeSymlink != 0 {
		return nil, newInitError("init_symlink", "init file must not be a symlink", 2)
	}
	if !fst.Mode().IsRegular() {
		return nil, newInitError("init_not_regular", "init file must be a regular file", 2)
	}
	if st, ok := fst.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, newInitError("init_not_owned", "init file is not owned by the current user", 2)
	}
	if fst.Mode().Perm()&0o022 != 0 {
		return nil, newInitError("init_unsafe_permissions", "init file is group/other writable", 2)
	}
	if fst.Size() > maxInitInputBytes {
		return nil, newInitError("init_file_too_large", "init file exceeds size limit", 2)
	}
	data, rerr := io.ReadAll(io.LimitReader(f, maxInitInputBytes+1))
	if rerr != nil {
		return nil, newInitError("invalid_init_file", "cannot read init file", 2)
	}
	if len(data) > maxInitInputBytes {
		return nil, newInitError("init_file_too_large", "init file exceeds size limit", 2)
	}
	parsed, perr := parseInitJSON(data)
	if perr != nil {
		return nil, newInitError("invalid_init_json", "init file is not valid JSON", 2)
	}
	return parsed, nil
}

func readDeclarativeSection(raw map[string]any, field string, required []string, optional []string) ([]map[string]any, error) {
	value, present := raw[field]
	if !present {
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, newInitError("invalid_init_config", "init config "+field+" must be an array", 2)
	}
	if len(list) > maxInitSectionCount {
		return nil, newInitError("init_config_too_large", "init config has too many entries", 2)
	}
	allowed := map[string]bool{}
	for _, k := range required {
		allowed[k] = true
	}
	for _, k := range optional {
		allowed[k] = true
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, newInitError("invalid_init_config", "init config "+field+" entries must be objects", 2)
		}
		for key := range obj {
			if !allowed[key] {
				return nil, newInitError("invalid_init_field", "unknown field in init config entry", 2)
			}
		}
		for _, key := range required {
			if _, ok := obj[key]; !ok {
				return nil, newInitError("invalid_init_field", "missing field in init config entry", 2)
			}
		}
		out = append(out, obj)
	}
	return out, nil
}

func evaluateDeclarative(raw any, profile, initFile, home string) (*initConfig, error) {
	root, ok := raw.(map[string]any)
	if !ok {
		return nil, newInitError("invalid_init_config", "init config must be a JSON object", 2)
	}
	schema, _ := root["schema"].(string)
	if schema != InitInputSchema {
		return nil, newInitError("invalid_init_schema", "init config schema must be "+InitInputSchema, 2)
	}
	allowedTop := map[string]bool{
		"schema": true, "options": true, "go": true, "bindings": true,
		"places": true, "commands": true, "roots": true,
	}
	for key := range root {
		if !allowedTop[key] {
			return nil, newInitError("invalid_init_field", "unknown field in init config", 2)
		}
	}
	var rawOptions map[string]any
	if v, present := root["options"]; !present {
		rawOptions = map[string]any{}
	} else if obj, ok := v.(map[string]any); ok {
		rawOptions = obj
	} else {
		return nil, newInitError("invalid_init_config", "init config options must be an object", 2)
	}
	optionKeys := make([]string, 0, len(rawOptions))
	for k := range rawOptions {
		optionKeys = append(optionKeys, k)
	}
	sortJSStrings(optionKeys)
	if len(optionKeys) > maxInitSectionCount {
		return nil, newInitError("init_config_too_large", "init config has too many entries", 2)
	}
	goEntries, err := readDeclarativeSection(root, "go", []string{"key", "name", "path"}, nil)
	if err != nil {
		return nil, err
	}
	bindingEntries, err := readDeclarativeSection(root, "bindings", []string{"key", "command"}, []string{"surfaces"})
	if err != nil {
		return nil, err
	}
	placeEntries, err := readDeclarativeSection(root, "places", []string{"name", "path"}, []string{"key"})
	if err != nil {
		return nil, err
	}
	commandEntries, err := readDeclarativeSection(root, "commands", []string{"name", "path"}, nil)
	if err != nil {
		return nil, err
	}
	var rawRoots []any
	if v, present := root["roots"]; !present {
		rawRoots = nil
	} else if list, ok := v.([]any); ok {
		rawRoots = list
	} else {
		return nil, newInitError("invalid_init_config", "init config roots must be an array", 2)
	}
	if len(rawRoots) > maxInitSectionCount {
		return nil, newInitError("init_config_too_large", "init config has too many entries", 2)
	}
	c := newInitCollector(home)
	for _, key := range optionKeys {
		if err := c.addOption(key, rawOptions[key]); err != nil {
			return nil, err
		}
	}
	for _, entry := range goEntries {
		if err := c.registerGo(entry["key"], entry["name"], entry["path"], false); err != nil {
			return nil, err
		}
	}
	for _, entry := range placeEntries {
		_, hasKey := entry["key"]
		var keyVal any
		if hasKey {
			keyVal = entry["key"]
		}
		if err := c.registerPlace(entry["name"], entry["path"], hasKey, keyVal); err != nil {
			return nil, err
		}
	}
	for _, entry := range commandEntries {
		if err := c.addOpenCommand(entry["name"], entry["path"]); err != nil {
			return nil, err
		}
	}
	for _, entry := range bindingEntries {
		var surfaces []string
		if rawSurfaces, present := entry["surfaces"]; present {
			var err error
			surfaces, err = validateInitBindingSurfaces(rawSurfaces)
			if err != nil {
				return nil, err
			}
		}
		if err := c.addBind(entry["key"], entry["command"], surfaces); err != nil {
			return nil, err
		}
	}
	for _, rawPath := range rawRoots {
		if err := c.addRoot(rawPath); err != nil {
			return nil, err
		}
	}
	return c.finalize(profile, initFile), nil
}

func loadDeclarativeConfig(profile, initFile, home string) (*initConfig, error) {
	parsed, err := readDeclarativeSource(initFile)
	if err != nil {
		return nil, err
	}
	return evaluateDeclarative(parsed, profile, initFile, home)
}

func emptyInitResult(profile, initFile string, codes ...string) *initConfig {
	sortJSStrings(codes)
	return &initConfig{
		Schema: InitSchema, Profile: profile, InitFile: initFile,
		Options: map[string]any{}, Commands: []any{}, Bindings: []any{},
		Places: []any{}, Roots: []string{}, Warnings: codes,
	}
}

// initEvaluation is the result of looking at a profile dir's declarative init
// config (init.json only).
type initEvaluation struct {
	Result  *initConfig
	Missing bool
}

func evaluateProfileInit(profile, profileDir, home string) (*initEvaluation, error) {
	if err := validateInitProfileName(profile); err != nil {
		return nil, err
	}
	declarativeFile := filepath.Join(profileDir, DeclarativeInitFile)
	if abs, err := filepath.Abs(declarativeFile); err == nil {
		declarativeFile = abs
	}
	dirState, err := inspectInitProfileDir(profileDir)
	if err != nil {
		return nil, err
	}
	if dirState == "missing" {
		return &initEvaluation{Result: emptyInitResult(profile, declarativeFile, "init_missing"), Missing: true}, nil
	}
	declMissing, err := inspectInitFile(declarativeFile)
	if err != nil {
		return nil, err
	}
	if declMissing {
		return &initEvaluation{Result: emptyInitResult(profile, declarativeFile, "init_missing"), Missing: true}, nil
	}
	cfg, err := loadDeclarativeConfig(profile, declarativeFile, home)
	if err != nil {
		return nil, err
	}
	return &initEvaluation{Result: cfg}, nil
}

// globalInitEvaluation is the result of loading the optional global
// declarative init file (~/.config/trich/init.json). It applies to every
// profile below profile options/init; invalid or unsafe files are reported by
// diagnostics and rejected by launch/restart before side effects.
type globalInitEvaluation struct {
	Path    string
	State   string
	Present bool
	Safe    bool
	Mode    *string
	Code    string
	Issue   string
	// Reason is a specific, secret-free explanation for a non-ok state
	// (e.g. which permission/owner/symlink check failed). Empty when ok/absent.
	Reason  string
	Warning string
	Config  *initConfig
}

func fileOwnerUID(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

func globalInitDirUnsafeReason(dir string, fi os.FileInfo) string {
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return "directory " + dir + " is a symlink (expected a real directory)"
	case !fi.IsDir():
		return "directory " + dir + " is not a directory"
	case !sameUID(fi):
		return fmt.Sprintf("directory %s is not owned by current user (uid %d, expected %d)",
			dir, fileOwnerUID(fi), os.Getuid())
	default:
		return fmt.Sprintf("directory %s mode %s is accessible to group/other (expected 700)",
			dir, modeText3(fi))
	}
}

func globalInitFileUnsafeReason(label string, fi os.FileInfo) string {
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return label + " is a symlink"
	case !fi.Mode().IsRegular():
		if fi.IsDir() {
			return label + " is a directory (expected a regular file)"
		}
		return label + " is not a regular file"
	case !sameUID(fi):
		return fmt.Sprintf("%s is not owned by current user (uid %d, expected %d)",
			label, fileOwnerUID(fi), os.Getuid())
	default:
		return fmt.Sprintf("%s mode %s is group/other writable (expected no group/other write)",
			label, modeText3(fi))
	}
}

func globalInitSymlinkUnsafeReason(path string, err error) string {
	target, _ := os.Readlink(path)
	if target == "" {
		target = "<unreadable>"
	}
	switch {
	case errors.Is(err, syscall.ELOOP) || (err != nil && strings.Contains(err.Error(), "too many links")):
		return "global init config symlink is a loop (link -> " + target + ")"
	case errors.Is(err, syscall.ENOTDIR):
		return "global init config symlink target path is not a directory (link -> " + target + ")"
	case os.IsNotExist(err):
		return "global init config symlink target is missing (link -> " + target + ")"
	default:
		return "global init config symlink cannot be resolved (link -> " + target + ")"
	}
}

func evaluateGlobalInit(profile string, env map[string]string) *globalInitEvaluation {
	path := globalInitPath(env)
	dir := filepath.Dir(path)
	out := &globalInitEvaluation{Path: path, State: "absent", Safe: true}
	fail := func(state, issue string, reason ...string) *globalInitEvaluation {
		out.State = state
		out.Safe = state == "absent"
		out.Issue = issue
		if len(reason) > 0 {
			out.Reason = reason[0]
		}
		out.Warning = GlobalInitWarningCode
		return out
	}
	dirFi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			fileFi, ferr := os.Lstat(path)
			if ferr == nil {
				out.Present = true
				mode := modeText3(fileFi)
				out.Mode = &mode
				return fail("unsafe", "global init directory is unsafe",
					"directory "+dir+" is missing (init.json exists at "+path+")")
			}
			if os.IsNotExist(ferr) {
				return out
			}
			return fail("unavailable", "cannot inspect global init config")
		}
		return fail("unavailable", "cannot inspect global init directory")
	}
	validDir := dirFi.Mode()&os.ModeSymlink == 0 && dirFi.IsDir() &&
		dirFi.Mode().Perm()&0o077 == 0 && sameUID(dirFi)
	fileFi, fileErr := os.Lstat(path)
	if fileErr == nil {
		out.Present = true
		mode := modeText3(fileFi)
		out.Mode = &mode
	}
	if !validDir {
		return fail("unsafe", "global init directory is unsafe", globalInitDirUnsafeReason(dir, dirFi))
	}
	if fileErr != nil {
		if os.IsNotExist(fileErr) {
			return out
		}
		return fail("unavailable", "cannot inspect global init config")
	}
	// Global init may be a symlink into a user-managed config repo (for
	// example ~/src/sync/init.json). Resolve it lexically and validate the
	// target with the same regular/owner/mode rules; profile init remains
	// non-symlink-only.
	sourcePath := path
	fileInfo := fileFi
	if fileFi.Mode()&os.ModeSymlink != 0 {
		resolved, rerr := filepath.EvalSymlinks(path)
		if rerr != nil {
			if errors.Is(rerr, os.ErrPermission) {
				return fail("unavailable", "cannot inspect global init config")
			}
			return fail("unsafe", "global init config is unsafe",
				globalInitSymlinkUnsafeReason(path, rerr))
		}
		sourcePath = resolved
		targetFi, serr := os.Lstat(resolved)
		if serr != nil {
			if os.IsNotExist(serr) || errors.Is(serr, syscall.ENOTDIR) {
				return fail("unsafe", "global init config is unsafe",
					"global init config symlink target "+resolved+" is missing")
			}
			return fail("unavailable", "cannot inspect global init config")
		}
		fileInfo = targetFi
		mode := modeText3(fileInfo)
		out.Mode = &mode
	}
	validFile := fileInfo.Mode()&os.ModeSymlink == 0 && fileInfo.Mode().IsRegular() &&
		fileInfo.Mode().Perm()&0o022 == 0 && sameUID(fileInfo)
	if !validFile {
		label := "global init config"
		if sourcePath != path {
			label = "global init config symlink target " + sourcePath
		}
		return fail("unsafe", "global init config is unsafe", globalInitFileUnsafeReason(label, fileInfo))
	}
	cfg, err := loadDeclarativeConfig(profile, sourcePath, userHome(env))
	if err != nil {
		out.Present = true
		reason := ""
		if ie, ok := err.(*initError); ok {
			if ie.Code != "" {
				out.Code = ie.Code
			}
			reason = ie.Message
		}
		return fail("invalid", "global init config is invalid", reason)
	}
	cfg.InitFile = path
	out.State = "ok"
	out.Safe = true
	out.Config = cfg
	return out
}

func initConfigHasContent(cfg *initConfig) bool {
	if cfg == nil {
		return false
	}
	return len(cfg.Options) > 0 || len(cfg.Commands) > 0 || len(cfg.Bindings) > 0 ||
		len(cfg.Places) > 0 || len(cfg.Roots) > 0
}

func mergeInitNamedEntries(base, overlay []any, keyField string) []any {
	merged := map[string]any{}
	for _, list := range [][]any{base, overlay} {
		for _, raw := range list {
			obj, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			key, _ := obj[keyField].(string)
			if key == "" {
				continue
			}
			merged[key] = obj
		}
	}
	keys := make([]string, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sortJSStrings(keys)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		out = append(out, merged[key])
	}
	return out
}

func mergeInitRoots(base, overlay []any) []any {
	set := map[string]bool{}
	out := make([]any, 0, len(base)+len(overlay))
	add := func(list []any) {
		for _, raw := range list {
			s, ok := raw.(string)
			if !ok || set[s] {
				continue
			}
			set[s] = true
			out = append(out, s)
		}
	}
	add(base)
	add(overlay)
	sort.SliceStable(out, func(i, j int) bool { return compareJSStrings(out[i].(string), out[j].(string)) < 0 })
	return out
}

func initStateFromConfig(cfg *initConfig) map[string]any {
	roots := make([]any, 0, len(cfg.Roots))
	for _, r := range cfg.Roots {
		roots = append(roots, r)
	}
	return map[string]any{
		"commands": cfg.Commands,
		"bindings": cfg.Bindings,
		"places":   cfg.Places,
		"roots":    roots,
	}
}

func mergeInitState(globalCfg *initConfig, profileState map[string]any) map[string]any {
	empty := map[string]any{"commands": []any{}, "bindings": []any{}, "places": []any{}, "roots": []any{}}
	if globalCfg == nil {
		if profileState == nil {
			return empty
		}
		return profileState
	}
	base := initStateFromConfig(globalCfg)
	if profileState == nil {
		return base
	}
	return map[string]any{
		"commands": mergeInitNamedEntries(base["commands"].([]any), toAnySlice(profileState["commands"]), "name"),
		"bindings": mergeInitNamedEntries(base["bindings"].([]any), toAnySlice(profileState["bindings"]), "key"),
		"places":   mergeInitNamedEntries(base["places"].([]any), toAnySlice(profileState["places"]), "name"),
		"roots":    mergeInitRoots(base["roots"].([]any), toAnySlice(profileState["roots"])),
	}
}

func mergeInitConfigs(globalCfg, profileCfg *initConfig, profile string, initFile string) *initConfig {
	out := &initConfig{
		Schema: InitSchema, Profile: profile, InitFile: initFile,
		Options: map[string]any{}, Commands: []any{}, Bindings: []any{},
		Places: []any{}, Roots: []string{}, Warnings: []string{},
	}
	if globalCfg != nil {
		for k, v := range globalCfg.Options {
			out.Options[k] = v
		}
		out.Commands = append(out.Commands, globalCfg.Commands...)
		out.Bindings = append(out.Bindings, globalCfg.Bindings...)
		out.Places = append(out.Places, globalCfg.Places...)
		out.Roots = append(out.Roots, globalCfg.Roots...)
		out.Warnings = append(out.Warnings, globalCfg.Warnings...)
		out.ExplicitRoots = append(out.ExplicitRoots, globalCfg.ExplicitRoots...)
	}
	if profileCfg != nil {
		for k, v := range profileCfg.Options {
			out.Options[k] = v
		}
		out.Commands = mergeInitNamedEntries(out.Commands, profileCfg.Commands, "name")
		out.Bindings = mergeInitNamedEntries(out.Bindings, profileCfg.Bindings, "key")
		out.Places = mergeInitNamedEntries(out.Places, profileCfg.Places, "name")
		rootSet := map[string]bool{}
		roots := make([]string, 0, len(out.Roots)+len(profileCfg.Roots))
		for _, r := range out.Roots {
			if !rootSet[r] {
				rootSet[r] = true
				roots = append(roots, r)
			}
		}
		for _, r := range profileCfg.Roots {
			if !rootSet[r] {
				rootSet[r] = true
				roots = append(roots, r)
			}
		}
		sortJSStrings(roots)
		out.Roots = roots
		out.Warnings = append(out.Warnings, profileCfg.Warnings...)
		out.ExplicitRoots = append(out.ExplicitRoots, profileCfg.ExplicitRoots...)
	}
	out.Warnings = sortedDedup(out.Warnings)
	return out
}
