package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"

	logic "trich"
)

const (
	legacyDefaultWindowWidth  = 800
	legacyDefaultWindowHeight = 200
	windowDefaultMigratedMeta = "window_default_migrated"
)

func windowWarn(w io.Writer, text string) {
	fmt.Fprintf(w, "trich: warning: %s\n", text)
}

func modeText3(fi os.FileInfo) string {
	return fmt.Sprintf("%03o", fi.Mode().Perm())
}

func modeText4(fi os.FileInfo) string {
	return fmt.Sprintf("%04o", fi.Mode().Perm()|(fi.Mode()&os.ModeSetuid>>0))
}

func profileDiagMode(fi os.FileInfo) string {
	m := fi.Mode().Perm()
	if fi.Mode()&os.ModeSetuid != 0 {
		m |= 0o4000
	}
	if fi.Mode()&os.ModeSetgid != 0 {
		m |= 0o2000
	}
	if fi.Mode()&os.ModeSticky != 0 {
		m |= 0o1000
	}
	return fmt.Sprintf("%04o", m)
}

type globalPathInfo struct {
	path    string
	dir     string
	legacy  string
	present bool
	safe    bool
	state   string
	mode    *string
	fi      os.FileInfo
	issue   *string
}

func strPtrOrNil(s string) *string { return &s }

func inspectGlobalPath(env map[string]string) *globalPathInfo {
	path := globalStorePath(env)
	dir := filepath.Dir(path)
	legacyPath := filepath.Join(dir, logic.LegacyGlobalDBFilename)
	info := &globalPathInfo{path: path, dir: dir, legacy: legacyPath, safe: true, state: "absent"}
	dirFi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			fileFi, ferr := os.Lstat(path)
			if ferr != nil {
				if os.IsNotExist(ferr) {
					return info
				}
				info.safe = false
				info.state = "unavailable"
				info.issue = strPtrOrNil("cannot inspect global option store")
				return info
			}
			info.present = true
			info.safe = false
			info.state = "unavailable"
			mode := modeText3(fileFi)
			info.mode = &mode
			info.fi = fileFi
			info.issue = strPtrOrNil("cannot inspect global option store directory")
			return info
		}
		info.safe = false
		info.state = "unavailable"
		info.issue = strPtrOrNil("cannot inspect global option store directory")
		return info
	}
	validGlobalDir := dirFi.Mode()&os.ModeSymlink == 0 && dirFi.IsDir() &&
		dirFi.Mode().Perm()&0o077 == 0 && sameUID(dirFi)
	if !validGlobalDir {
		fileFi, ferr := os.Lstat(path)
		if ferr != nil {
			fileFi, ferr = os.Lstat(legacyPath)
			if ferr != nil {
				fileFi = nil
			}
		}
		info.present = fileFi != nil
		info.safe = false
		info.state = "unsafe"
		if fileFi != nil {
			mode := modeText3(fileFi)
			info.mode = &mode
			info.fi = fileFi
		}
		info.issue = strPtrOrNil("global option store directory is unsafe")
		return info
	}
	fileFi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			legacyFi, lerr := os.Lstat(legacyPath)
			if lerr == nil {
				info.present = true
				info.safe = false
				info.state = "legacy"
				mode := modeText3(legacyFi)
				info.mode = &mode
				info.fi = legacyFi
				info.issue = strPtrOrNil("legacy global option database requires migration")
				return info
			}
			return info
		}
		info.safe = false
		info.state = "unavailable"
		info.issue = strPtrOrNil("cannot inspect global option store")
		return info
	}
	mode := modeText3(fileFi)
	validGlobalFile := fileFi.Mode()&os.ModeSymlink == 0 && fileFi.Mode().IsRegular() &&
		fileFi.Mode().Perm()&0o077 == 0 && sameUID(fileFi)
	if !validGlobalFile {
		info.present = true
		info.safe = false
		info.state = "unsafe"
		info.mode = &mode
		info.fi = fileFi
		info.issue = strPtrOrNil("global option store is unsafe")
		return info
	}
	info.present = true
	info.safe = true
	info.state = "ok"
	info.mode = &mode
	info.fi = fileFi
	return info
}

func sameUID(fi os.FileInfo) bool {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid) == os.Getuid()
	}
	return true
}

type globalDiag struct {
	Path    string
	OK      bool
	State   string
	Present bool
	Safe    bool
	Mode    *string
	Count   int
	Options map[string]any
	Warning *string
	Issue   *string
}

func readGlobalState(env map[string]string, withValues bool) *globalDiag {
	info := inspectGlobalPath(env)
	absent := &globalDiag{
		Path: info.path, OK: true, State: "absent", Present: false, Safe: true,
		Count: 0, Options: map[string]any{},
	}
	if info.state == "absent" {
		return absent
	}
	bad := func(state string, issue string) *globalDiag {
		safe := info.safe
		if state == "unsafe" {
			safe = false
		}
		if issue == "" {
			issue = "global option store is corrupt or invalid"
		}
		warn := GlobalWarningCode
		return &globalDiag{
			Path: info.path, OK: false, State: state, Present: info.present,
			Safe: safe, Mode: info.mode, Count: 0, Options: map[string]any{},
			Issue: strPtrOrNil(issue), Warning: &warn,
		}
	}
	if info.state != "ok" {
		return bad(info.state, derefStr(info.issue))
	}
	doc, err := logic.ReadGlobalStore(info.path)
	if err != nil || doc == nil {
		text := ""
		if err != nil {
			text = err.Error()
		}
		if strings.Contains(text, "symlink") || strings.Contains(text, "writable") ||
			strings.Contains(text, "unsafe") || strings.Contains(text, "owned") {
			return bad("unsafe", "")
		}
		return bad("corrupt", "")
	}
	after, aerr := os.Lstat(info.path)
	if aerr != nil || after.Mode()&os.ModeSymlink != 0 || !after.Mode().IsRegular() ||
		after.Mode().Perm()&0o077 != 0 || !sameUID(after) {
		return bad("unsafe", "")
	}
	if info.fi != nil {
		if st1, ok1 := info.fi.Sys().(*syscall.Stat_t); ok1 {
			if st2, ok2 := after.Sys().(*syscall.Stat_t); ok2 {
				if st1.Dev != st2.Dev || st1.Ino != st2.Ino {
					return bad("unsafe", "")
				}
			}
		}
	}
	options := map[string]any{}
	for key, raw := range doc.Opt {
		if withValues {
			var value any
			if derr := json.Unmarshal(raw, &value); derr == nil {
				options[key] = value
			}
		}
	}
	return &globalDiag{
		Path: info.path, OK: true, State: "ok", Present: true, Safe: true,
		Mode: info.mode, Count: len(doc.Opt), Options: options,
	}
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

type launchGlobalLayer struct {
	loaded  bool
	options map[string]any
	warning string
	warned  bool
}

func loadLaunchGlobalInit(cfg *launcherConfig, stderr io.Writer) *globalInitEvaluation {
	if cfg.globalInitLayer != nil {
		return cfg.globalInitLayer
	}
	res := evaluateGlobalInit(cfg.profile, cfg.env)
	if res.Warning != "" {
		windowWarn(stderr, "global init config unavailable ("+res.Warning+"); using profile init/config")
	}
	cfg.globalInitLayer = res
	return res
}

// requireLaunchGlobalInit validates the optional global init.json before a
// launch/restart starts a service or host. Invalid content and unsafe
// directories/files are fatal with an actionable warning instead of silently
// running without the configured bindings/options.
func requireLaunchGlobalInit(cfg *launcherConfig) error {
	res := evaluateGlobalInit(cfg.profile, cfg.env)
	if res == nil || res.Warning == "" {
		cfg.globalInitLayer = res
		return nil
	}
	detail := res.Issue
	if res.Code != "" {
		detail = res.Code + ": " + detail
	}
	if res.Reason != "" {
		detail += "; reason: " + res.Reason
	}
	return cliErr("warning: global init config "+res.State+" ("+res.Warning+"; "+detail+"; "+res.Path+"); fix or remove the global init config", 2)
}

// requireLaunchProfileInit validates the selected profile's init.json (and
// profile directory safety) before launch/restart starts any service or host.
// Missing profile init is allowed; invalid or unsafe init config is fatal.
func requireLaunchProfileInit(cfg *launcherConfig) error {
	dir, err := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env)
	if err != nil {
		code, msg := "invalid_profile_dir", err.Error()
		if ie, ok := err.(*initError); ok {
			code, msg = ie.Code, ie.Message
		}
		return cliErr("warning: profile init error ("+code+": "+msg+"); fix or remove the profile init config", 2)
	}
	path := filepath.Join(dir, DeclarativeInitFile)
	if abs, aerr := filepath.Abs(path); aerr == nil {
		path = abs
	}
	if _, err := evaluateProfileInit(cfg.profile, dir, userHome(cfg.env)); err != nil {
		code, msg := "init_invalid", err.Error()
		if ie, ok := err.(*initError); ok {
			code, msg = ie.Code, ie.Message
		}
		return cliErr("warning: profile init error ("+code+": "+msg+"; "+path+"); fix or remove the profile init config", 2)
	}
	return nil
}

func loadLaunchGlobalLayer(cfg *launcherConfig, stderr io.Writer) *launchGlobalLayer {
	if cfg.globalLayer != nil {
		return cfg.globalLayer
	}
	res := readGlobalState(cfg.env, true)
	if res == nil {
		res = &globalDiag{State: "unavailable", Options: map[string]any{}, Warning: strPtrOrNil(GlobalWarningCode)}
	}
	warning := ""
	if res.State != "ok" && res.State != "absent" {
		if res.Warning != nil && *res.Warning != "" {
			warning = *res.Warning
		} else {
			warning = GlobalWarningCode
		}
	}
	options := map[string]any{}
	if res.State == "ok" && res.Options != nil {
		options = res.Options
	}
	layer := &launchGlobalLayer{loaded: true, options: options, warning: warning}
	if warning != "" {
		layer.warned = true
		windowWarn(stderr, "global option store unavailable ("+warning+"); using profile options")
	}
	cfg.globalLayer = layer
	return layer
}

type savedWindow struct {
	width       *int
	height      *int
	maximized   bool
	fullscreen  bool
	assist      bool
	assistWidth int
}

type launchProfileState struct {
	ok                  bool
	profileDir          string
	window              *savedWindow
	zoom                *float64
	mounts              *mountsConfig
	configReady         bool
	initFile            string
	persistedOptions    map[string]any
	profileOptions      map[string]any
	optionMeta          map[string]any
	optionWarnings      []string
	persistedStateRaw   any
	persistedStateFound bool
	globalLoaded        bool
	globalOptions       map[string]any
	globalWarning       string
	globalInit          *globalInitEvaluation
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func docOptValues(doc *logic.ProfileStoreDoc) map[string]any {
	out := map[string]any{}
	if doc == nil {
		return out
	}
	for key, raw := range doc.Opt {
		if v, err := decodeJSONValue(raw); err == nil {
			out[key] = v
		}
	}
	return out
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := strconv.ParseFloat(string(n), 64)
		return f, err == nil
	}
	return 0, false
}

func saneFontSize(value any) bool {
	f, ok := asFloat(value)
	if !ok {
		return false
	}
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f >= HostMinFontPx && f <= HostMaxFontPx && math.Trunc(f) == f
}

func saneWindowWidth(value float64) bool {
	return math.Trunc(value) == value && value >= HostMinWidth && value <= HostMaxWidth
}

func saneWindowHeight(value float64) bool {
	return math.Trunc(value) == value && value >= HostMinHeight && value <= HostMaxHeight
}

func isLegacyDefaultWindow(w *logic.StoreWindow) bool {
	return w != nil && w.Bounds == nil &&
		w.Width == legacyDefaultWindowWidth && w.Height == legacyDefaultWindowHeight
}

func markSavedLegacyDefaultWindow(store *logic.ProfileStore, w *logic.StoreWindow) error {
	if !isLegacyDefaultWindow(w) {
		return nil
	}
	return store.SetMeta(windowDefaultMigratedMeta, "1")
}

func migrateLegacyDefaultWindow(dir, profile string, doc *logic.ProfileStoreDoc, stderr io.Writer) {
	if doc == nil || dir == "" || profile == "" ||
		doc.Meta[windowDefaultMigratedMeta] != "" || !isLegacyDefaultWindow(doc.Window) {
		return
	}
	store, err := logic.EnsureProfileStore(dir, profile)
	if err != nil {
		windowWarn(stderr, "cannot migrate legacy default window size: "+err.Error())
		w := *doc.Window
		w.Width = HostDefaultWidth
		w.Height = HostDefaultHeight
		doc.Window = &w
		return
	}
	defer store.Close()
	w := *doc.Window
	w.Width = HostDefaultWidth
	w.Height = HostDefaultHeight
	if _, err := store.SetWindow(&w); err != nil {
		windowWarn(stderr, "cannot migrate legacy default window size: "+err.Error())
		return
	}
	if err := store.SetMeta(windowDefaultMigratedMeta, "1"); err != nil {
		windowWarn(stderr, "cannot record window default migration: "+err.Error())
	}
	doc.Window = &w
	if doc.Meta == nil {
		doc.Meta = map[string]string{}
	}
	doc.Meta[windowDefaultMigratedMeta] = "1"
}

func normalizeSavedWindow(win *logic.StoreWindow, stderr io.Writer) *savedWindow {
	if win == nil {
		return nil
	}
	srcW, srcH := win.Width, win.Height
	if win.Bounds != nil {
		srcW, srcH = win.Bounds.Width, win.Bounds.Height
	}
	var width, height *int
	if saneWindowWidth(float64(srcW)) {
		v := int(srcW)
		width = &v
	} else {
		windowWarn(stderr, "ignoring invalid saved window width (using default)")
	}
	if saneWindowHeight(float64(srcH)) {
		v := int(srcH)
		height = &v
	} else {
		windowWarn(stderr, "ignoring invalid saved window height (using default)")
	}
	assistWidth := int(win.AssistWidth)
	if assistWidth < 0 || assistWidth > HostAssistMaxCols {
		windowWarn(stderr, "ignoring invalid saved assist width (using auto)")
		assistWidth = 0
	}
	return &savedWindow{width: width, height: height, maximized: win.Maximized, fullscreen: win.Fullscreen,
		assist: win.Assist, assistWidth: assistWidth}
}

// loadProfileDoc reads an existing profile store without taking the writer
// lock (and its lock-file fsync) on the common fast path. If the store does not
// exist yet it falls back to EnsureProfileStore's create semantics, then reads
// the created document. This preserves store validation/security errors while
// avoiding per-launch lock fsyncs for existing profiles.
func loadProfileDoc(dir, profile string) (*logic.ProfileStoreDoc, error) {
	doc, err := logic.ReadProfileStore(dir, profile)
	if err != nil {
		return nil, err
	}
	if doc != nil {
		return doc, nil
	}
	store, err := logic.EnsureProfileStore(dir, profile)
	if err != nil {
		return nil, err
	}
	_ = store.Close()
	doc, err = logic.ReadProfileStore(dir, profile)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, fmt.Errorf("profile store unavailable")
	}
	return doc, nil
}

func loadLaunchProfileState(cfg *launcherConfig, stderr io.Writer) (*launchProfileState, error) {
	out := &launchProfileState{
		persistedOptions: map[string]any{}, profileOptions: map[string]any{},
		optionMeta: map[string]any{}, optionWarnings: []string{},
		globalOptions: map[string]any{},
	}
	dir, derr := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env)
	if derr != nil {
		text := derr.Error()
		windowWarn(stderr, "cannot read profile window state: "+text+" (using defaults)")
		windowWarn(stderr, "cannot read profile zoom state: "+text+" (using default)")
		windowWarn(stderr, "cannot read profile mounts config: "+text+" (using no profile mounts)")
		return out, nil
	}
	out.profileDir = dir
	doc, err := loadProfileDoc(dir, cfg.profile)
	if err != nil {
		text := err.Error()
		windowWarn(stderr, "cannot read profile window state: "+text+" (using defaults)")
		windowWarn(stderr, "cannot read profile zoom state: "+text+" (using default)")
		windowWarn(stderr, "cannot read profile mounts config: "+text+" (using no profile mounts)")
		return out, nil
	}
	migrateLegacyDefaultWindow(dir, cfg.profile, doc, stderr)
	globalLayer := loadLaunchGlobalLayer(cfg, stderr)
	globalInit := loadLaunchGlobalInit(cfg, stderr)
	globalInitOpts := map[string]any{}
	if globalInit.State == "ok" && globalInit.Config != nil {
		globalInitOpts = globalInit.Config.Options
	}
	out.globalLoaded = true
	out.globalOptions = globalLayer.options
	out.globalWarning = globalLayer.warning
	out.globalInit = globalInit
	out.ok = true

	allOpts := map[string]any{}
	decodeFailed := false
	for key, raw := range doc.Opt {
		v, derr := decodeJSONValue(raw)
		if derr != nil {
			decodeFailed = true
			break
		}
		allOpts[key] = v
	}
	if !decodeFailed {
		out.profileOptions = allOpts
		merged := logic.MergeOptionLayersWithGlobalInit(globalLayer.options, globalInitOpts, allOpts, nil)
		out.persistedOptions = merged.Options
		out.optionMeta = merged.OptionMeta
		out.optionWarnings = merged.Warnings
	} else {
		out.persistedOptions = nil
	}
	effectiveOpts := out.persistedOptions
	readOpt := func(key string) (any, bool) {
		if effectiveOpts != nil {
			v, ok := effectiveOpts[key]
			return v, ok
		}
		merged := logic.MergeOptionLayersWithGlobalInit(globalLayer.options, globalInitOpts, nil, nil)
		if v, ok := merged.Options[key]; ok {
			return v, true
		}
		if v, ok := globalInitOpts[key]; ok {
			return v, true
		}
		v, ok := globalLayer.options[key]
		return v, ok
	}
	if value, ok := readOpt("core.fontSize"); ok {
		if !saneFontSize(value) {
			windowWarn(stderr, "ignoring invalid saved zoom (using default)")
		} else {
			f, _ := asFloat(value)
			out.zoom = &f
		}
	}
	if doc.Window != nil {
		out.window = normalizeSavedWindow(doc.Window, stderr)
	}
	var mountsRaw any
	hasMountsRaw := false
	if value, ok := readOpt(MountsExtraOption); ok {
		mountsRaw = value
		hasMountsRaw = true
	}
	if stateRaw, found := doc.State[ProfileConfigStateKey]; found {
		if stateVal, derr := decodeJSONValue(stateRaw); derr == nil {
			out.persistedStateRaw = stateVal
			out.persistedStateFound = true
		}
	}
	declarativeInit := filepath.Join(dir, DeclarativeInitFile)
	if abs, err := filepath.Abs(declarativeInit); err == nil {
		declarativeInit = abs
	}
	declSt, declErr := lstatOrNil(declarativeInit)
	out.initFile = declarativeInit
	out.configReady = declErr == nil && declSt == nil
	// Store closes on return.
	if hasMountsRaw {
		entries, merr := validateMountList(mountsRaw, "profile "+MountsExtraOption, cfg.env)
		if merr != nil {
			return nil, merr
		}
		out.mounts = &mountsConfig{entries: entries}
	}
	return out, nil
}

func profileConfigSafeStringVal(value any, max int) (string, bool) {
	s, ok := value.(string)
	if !ok || len(s) == 0 || len(s) > max || hasControl(s) {
		return "", false
	}
	return s, true
}

func profileConfigSafeOptionKey(key string) bool {
	return len(key) > 0 && len(key) <= 128 && profileConfigOptionPattern.MatchString(key)
}

// cloneProfileConfigJSON matches profileConfigCloneJson: objects/arrays are
// limited to 16 nested levels, scalars are accepted at any depth.
func cloneProfileConfigJSON(value any, depth int) (any, bool) {
	switch x := value.(type) {
	case nil, string, bool:
		return x, true
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		if f == 0 {
			return json.Number("0"), true
		}
		return x, true
	case float64, float32, int, int64, int32, uint64:
		if f, ok := asFloat(x); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return nil, false
		}
		return x, true
	}
	if depth >= 16 {
		return nil, false
	}
	switch x := value.(type) {
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			cloned, ok := cloneProfileConfigJSON(item, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, cloned)
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			cloned, ok := cloneProfileConfigJSON(val, depth+1)
			if !ok {
				return nil, false
			}
			out[k] = cloned
		}
		return out, true
	}
	return nil, false
}

func sanitizeProfileConfig(raw map[string]any, profile string) map[string]any {
	config := map[string]any{
		"schema": ProfileConfigSchema, "profile": profile,
		"init_file": "", "options": map[string]any{}, "option_meta": map[string]any{},
		"commands": []any{}, "bindings": []any{}, "places": []any{},
		"roots": []any{}, "warnings": []any{},
	}
	if raw == nil {
		return config
	}
	if initFile, ok := profileConfigSafeStringVal(raw["init_file"], ProfileConfigMaxString); ok {
		config["init_file"] = initFile
	}
	if rawProfile, ok := profileConfigSafeStringVal(raw["profile"], 128); ok {
		config["profile"] = rawProfile
	}
	optionsOut := map[string]any{}
	if opts, ok := raw["options"].(map[string]any); ok {
		keys := make([]string, 0, len(opts))
		for k := range opts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if !profileConfigSafeOptionKey(key) {
				continue
			}
			if value, ok := cloneProfileConfigJSON(opts[key], 0); ok {
				optionsOut[key] = value
			}
		}
	}
	config["options"] = optionsOut
	metaOut := map[string]any{}
	if rawMeta, ok := raw["option_meta"].(map[string]any); ok {
		meta := logic.LauncherSanitizeOptionMeta(rawMeta, optionsOut)
		metaKeys := make([]string, 0, len(meta))
		for k := range meta {
			metaKeys = append(metaKeys, k)
		}
		sort.Strings(metaKeys)
		for _, key := range metaKeys {
			if !profileConfigSafeOptionKey(key) {
				continue
			}
			entry, ok := meta[key].(map[string]any)
			if !ok {
				continue
			}
			clean := map[string]any{
				"type": entry["type"], "source": entry["source"],
				"shadowed":  entry["shadowed"] == true,
				"sensitive": entry["sensitive"] == true,
			}
			if def, present := entry["default"]; present && def != nil {
				if cloned, ok := cloneProfileConfigJSON(def, 0); ok {
					clean["default"] = cloned
				}
			} else if present && def == nil {
				clean["default"] = nil
			}
			if entry["dynamic"] == true {
				clean["dynamic"] = true
			}
			if enum, ok := entry["enum"].([]any); ok {
				if len(enum) > 32 {
					enum = enum[:32]
				}
				clean["enum"] = enum
			} else if enumS, ok := entry["enum"].([]string); ok {
				conv := make([]any, 0, len(enumS))
				for i, s := range enumS {
					if i >= 32 {
						break
					}
					conv = append(conv, s)
				}
				clean["enum"] = conv
			}
			if itemsRaw, ok := entry["items"].([]any); ok {
				if len(itemsRaw) > 32 {
					itemsRaw = itemsRaw[:32]
				}
				clean["items"] = itemsRaw
			} else if itemsS, ok := entry["items"].([]string); ok {
				conv := make([]any, 0, len(itemsS))
				for i, s := range itemsS {
					if i >= 32 {
						break
					}
					conv = append(conv, s)
				}
				clean["items"] = conv
			}
			if minV, ok := asFloat(entry["min"]); ok && !math.IsNaN(minV) && !math.IsInf(minV, 0) {
				clean["min"] = entry["min"]
			}
			if maxV, ok := asFloat(entry["max"]); ok && !math.IsNaN(maxV) && !math.IsInf(maxV, 0) {
				clean["max"] = entry["max"]
			}
			if entry["value_type"] == "str" {
				clean["value_type"] = "str"
			}
			if layers, ok := entry["layers"].(map[string]any); ok {
				cleanLayers := map[string]any{}
				sensitive := entry["sensitive"] == true
				for _, name := range []string{"global", "global_init", "profile", "init"} {
					val, present := layers[name]
					if !present {
						continue
					}
					if sensitive {
						cleanLayers[name] = true
					} else if cloned, ok := cloneProfileConfigJSON(val, 0); ok {
						cleanLayers[name] = cloned
					}
				}
				clean["layers"] = cleanLayers
			}
			metaOut[key] = clean
		}
	}
	config["option_meta"] = metaOut

	commandsOut := []any{}
	if rawCommands, ok := raw["commands"].([]any); ok {
		limit := len(rawCommands)
		if limit > ProfileConfigMaxArray {
			limit = ProfileConfigMaxArray
		}
		for _, item := range rawCommands[:limit] {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, ok := profileConfigSafeStringVal(obj["name"], 128)
			if !ok || obj["kind"] != "go" {
				continue
			}
			resolved, ok := profileConfigSafeStringVal(obj["resolved_path"], ProfileConfigMaxString)
			if !ok || !strings.HasPrefix(resolved, "/") || resolved == "/" {
				continue
			}
			path, _ := profileConfigSafeStringVal(obj["path"], ProfileConfigMaxString)
			desc, _ := profileConfigSafeStringVal(obj["description"], 1024)
			keyVal := obj["key"]
			var key any = nil
			if keyVal != nil {
				ks, ok := profileConfigSafeStringVal(keyVal, 128)
				if !ok {
					continue
				}
				key = ks
			}
			commandsOut = append(commandsOut, map[string]any{
				"name": name, "kind": "go", "key": key,
				"description": desc, "path": path,
				"resolved_path": resolved, "place": obj["place"] == true,
			})
		}
	}
	config["commands"] = commandsOut

	bindingsOut := []any{}
	placesOut := []any{}
	rootsOut := []any{}
	warningsOut := []any{}
	if rawList, ok := raw["bindings"].([]any); ok {
		limit := len(rawList)
		if limit > ProfileConfigMaxArray {
			limit = ProfileConfigMaxArray
		}
		for _, item := range rawList[:limit] {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			key, kok := profileConfigSafeStringVal(obj["key"], 128)
			cmd, cok := profileConfigSafeStringVal(obj["command"], 128)
			if !kok || !cok {
				continue
			}
			entry := map[string]any{"key": key, "command": cmd}
			if rawSurfaces, present := obj["surfaces"]; present {
				surfaces, serr := validateInitBindingSurfaces(rawSurfaces)
				if serr != nil {
					continue
				}
				normalized := make([]any, 0, len(surfaces))
				for _, surface := range surfaces {
					normalized = append(normalized, surface)
				}
				entry["surfaces"] = normalized
			}
			bindingsOut = append(bindingsOut, entry)
		}
	}
	if rawList, ok := raw["places"].([]any); ok {
		limit := len(rawList)
		if limit > ProfileConfigMaxArray {
			limit = ProfileConfigMaxArray
		}
		for _, item := range rawList[:limit] {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, nok := profileConfigSafeStringVal(obj["name"], 128)
			resolved, rok := profileConfigSafeStringVal(obj["resolved_path"], ProfileConfigMaxString)
			if !nok || !rok || !strings.HasPrefix(resolved, "/") || resolved == "/" {
				continue
			}
			path, _ := profileConfigSafeStringVal(obj["path"], ProfileConfigMaxString)
			placesOut = append(placesOut, map[string]any{
				"name": name, "path": path, "resolved_path": resolved,
			})
		}
	}
	if rawList, ok := raw["roots"].([]any); ok {
		limit := len(rawList)
		if limit > ProfileConfigMaxArray {
			limit = ProfileConfigMaxArray
		}
		for _, item := range rawList[:limit] {
			root, ok := profileConfigSafeStringVal(item, ProfileConfigMaxString)
			if ok && strings.HasPrefix(root, "/") && root != "/" {
				rootsOut = append(rootsOut, root)
			}
		}
	}
	if rawList, ok := raw["warnings"].([]any); ok {
		limit := len(rawList)
		if limit > ProfileConfigMaxArray {
			limit = ProfileConfigMaxArray
		}
		codeRe := regexp.MustCompile(`^[A-Za-z0-9_]+$`)
		for _, item := range rawList[:limit] {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			code, ok := profileConfigSafeStringVal(obj["code"], 64)
			if ok && codeRe.MatchString(code) {
				warningsOut = append(warningsOut, map[string]any{"code": code})
			}
		}
	}
	config["bindings"] = bindingsOut
	config["places"] = placesOut
	config["roots"] = rootsOut
	config["warnings"] = warningsOut
	return config
}

func profileConfigHasContent(config map[string]any) bool {
	for _, key := range []string{"options", "option_meta"} {
		if m, ok := config[key].(map[string]any); ok && len(m) > 0 {
			return true
		}
	}
	for _, key := range []string{"commands", "bindings", "places", "roots"} {
		if list, ok := config[key].([]any); ok && len(list) > 0 {
			return true
		}
	}
	return false
}

func globalInitConfigOf(lp *launchProfileState) *initConfig {
	if lp == nil || lp.globalInit == nil || lp.globalInit.State != "ok" || lp.globalInit.Config == nil {
		return nil
	}
	return lp.globalInit.Config
}

func globalInitOptionsOf(lp *launchProfileState) map[string]any {
	if cfg := globalInitConfigOf(lp); cfg != nil {
		return cfg.Options
	}
	return map[string]any{}
}

func globalInitWarningList(lp *launchProfileState) []string {
	if lp == nil || lp.globalInit == nil {
		return nil
	}
	codes := []string{}
	if cfg := globalInitConfigOf(lp); cfg != nil {
		codes = append(codes, cfg.Warnings...)
	}
	if lp.globalInit.Warning != "" {
		codes = append(codes, lp.globalInit.Warning)
	}
	return codes
}

func globalInitHasContent(lp *launchProfileState) bool {
	return initConfigHasContent(globalInitConfigOf(lp))
}

func mergedStateWithGlobalInit(lp *launchProfileState, profileState map[string]any) map[string]any {
	return mergeInitState(globalInitConfigOf(lp), profileState)
}

func buildProfileRawNoInit(cfg *launcherConfig, lp *launchProfileState, profileState map[string]any, initFile string, baseCodes []string) map[string]any {
	profileOpts := lp.profileOptions
	if profileOpts == nil {
		profileOpts = map[string]any{}
	}
	merged := logic.MergeOptionLayersWithGlobalInit(lp.globalOptions, globalInitOptionsOf(lp), profileOpts, nil)
	codes := append([]string{}, baseCodes...)
	codes = append(codes, globalInitWarningList(lp)...)
	if lp.globalWarning != "" {
		codes = append(codes, lp.globalWarning)
	}
	codes = append(codes, lp.optionWarnings...)
	codes = append(codes, merged.Warnings...)
	warningCodes := sortedDedup(codes)
	rawWarnings := make([]any, 0, len(warningCodes))
	for _, c := range warningCodes {
		rawWarnings = append(rawWarnings, map[string]any{"code": c})
	}
	state := mergedStateWithGlobalInit(lp, profileState)
	return map[string]any{
		"schema": ProfileConfigSchema, "profile": cfg.profile,
		"init_file": initFile, "options": merged.Options,
		"option_meta": merged.OptionMeta, "commands": state["commands"],
		"bindings": state["bindings"], "places": state["places"],
		"roots": state["roots"], "warnings": rawWarnings,
	}
}

func prepareProfileConfig(cfg *launcherConfig, lp *launchProfileState, stderr io.Writer) {
	cfg.profileText = nil
	if lp == nil || !lp.ok {
		windowWarn(stderr, "profile config unavailable (load_failed); continuing without profile config")
		return
	}
	profileDir := lp.profileDir
	if profileDir == "" {
		dir, err := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env)
		if err != nil {
			windowWarn(stderr, "profile config unavailable (invalid_profile_dir); continuing without profile config")
			return
		}
		profileDir = dir
	}
	var raw map[string]any
	warningsCodes := []string{}
	if lp.configReady {
		// Missing profile init: persisted profile options still apply, but
		// init-generated commands/bindings/places/roots are not reused.
		state := emptyStateCounts()
		if globalInitHasContent(lp) {
			raw = buildProfileRawNoInit(cfg, lp, state, lp.initFile, []string{"init_missing"})
		} else {
			codes := []string{"init_missing"}
			codes = append(codes, globalInitWarningList(lp)...)
			if lp.globalWarning != "" {
				codes = append(codes, lp.globalWarning)
			}
			codes = append(codes, lp.optionWarnings...)
			warningsCodes = sortedDedup(codes)
			rawWarnings := make([]any, 0, len(warningsCodes))
			for _, c := range warningsCodes {
				rawWarnings = append(rawWarnings, map[string]any{"code": c})
			}
			raw = map[string]any{
				"schema": ProfileConfigSchema, "profile": cfg.profile,
				"init_file": lp.initFile, "options": lp.persistedOptions,
				"option_meta": lp.optionMeta, "commands": state["commands"],
				"bindings": state["bindings"], "places": state["places"],
				"roots": state["roots"], "warnings": rawWarnings,
			}
		}
	} else {
		eval, err := evaluateProfileInit(cfg.profile, profileDir, userHome(cfg.env))
		if err != nil {
			code := "load_failed"
			var ie *initError
			if e, ok := err.(*initError); ok {
				ie = e
			} else if e, ok := err.(interface{ Unwrap() error }); ok {
				_ = e
			}
			if ie != nil && ie.Code != "" {
				code = ie.Code
			}
			windowWarn(stderr, "profile config unavailable ("+code+"); continuing without profile config")
			return
		}
		if eval.Missing {
			// Missing profile init: persisted profile options still apply, but
			// init-generated commands/bindings/places/roots are not reused.
			state := emptyStateCounts()
			if globalInitHasContent(lp) {
				raw = buildProfileRawNoInit(cfg, lp, state, eval.Result.InitFile, []string{"init_missing"})
			} else {
				codes := []string{"init_missing"}
				codes = append(codes, globalInitWarningList(lp)...)
				if lp.globalWarning != "" {
					codes = append(codes, lp.globalWarning)
				}
				codes = append(codes, lp.optionWarnings...)
				warningsCodes = sortedDedup(codes)
				rawWarnings := make([]any, 0, len(warningsCodes))
				for _, c := range warningsCodes {
					rawWarnings = append(rawWarnings, map[string]any{"code": c})
				}
				raw = map[string]any{
					"schema": ProfileConfigSchema, "profile": cfg.profile,
					"init_file": eval.Result.InitFile, "options": lp.persistedOptions,
					"option_meta": lp.optionMeta, "commands": state["commands"],
					"bindings": state["bindings"], "places": state["places"],
					"roots": state["roots"], "warnings": rawWarnings,
				}
			}
		} else {
			raw, warningsCodes, err = loadProfileConfigWithInit(cfg, lp, profileDir, eval.Result)
			if err != nil {
				code := "load_failed"
				if ie, ok := err.(*initError); ok && ie.Code != "" {
					code = ie.Code
				}
				windowWarn(stderr, "profile config unavailable ("+code+"); continuing without profile config")
				return
			}
		}
	}
	config := sanitizeProfileConfig(raw, cfg.profile)
	for _, w := range config["warnings"].([]any) {
		obj, ok := w.(map[string]any)
		if !ok {
			continue
		}
		code, _ := obj["code"].(string)
		if code == "init_missing" {
			continue
		}
		if lp.globalWarning != "" && lp.globalWarning == code {
			continue
		}
		windowWarn(stderr, "profile config warning: "+code)
	}
	if !profileConfigHasContent(config) {
		return
	}
	text := stableStringify(config) + "\n"
	cfg.profileText = &text
}

func loadProfileConfigWithInit(cfg *launcherConfig, lp *launchProfileState, profileDir string, initRes *initConfig) (map[string]any, []string, error) {
	doc, err := loadProfileDoc(profileDir, cfg.profile)
	if err != nil {
		return nil, nil, err
	}
	persistedOptions := map[string]any{}
	for key, raw := range doc.Opt {
		v, derr := decodeJSONValue(raw)
		if derr != nil {
			return nil, nil, derr
		}
		persistedOptions[key] = v
	}
	merged := logic.MergeOptionLayersWithGlobalInit(lp.globalOptions, globalInitOptionsOf(lp), persistedOptions, initRes.Options)
	warnings := append([]string{}, initRes.Warnings...)
	warnings = append(warnings, globalInitWarningList(lp)...)
	if lp.globalWarning != "" {
		warnings = append(warnings, lp.globalWarning)
	}
	warnings = append(warnings, merged.Warnings...)
	warningCodes := sortedDedup(warnings)

	validInitOpts := merged.Layers["init"]
	if validInitOpts == nil {
		validInitOpts = map[string]any{}
	}
	initKeys := make([]string, 0, len(validInitOpts))
	for k := range validInitOpts {
		initKeys = append(initKeys, k)
	}
	sort.Strings(initKeys)
	optChanges := []logic.StoreChange{}
	for _, key := range initKeys {
		value := validInitOpts[key]
		if existing, ok := persistedOptions[key]; ok && stableStringify(existing) == stableStringify(value) {
			continue
		}
		optChanges = append(optChanges, logic.StoreChange{Key: key, Value: value})
	}
	rootsAny := make([]any, 0, len(initRes.Roots))
	for _, r := range initRes.Roots {
		rootsAny = append(rootsAny, r)
	}
	persistState := map[string]any{
		"commands": initRes.Commands,
		"bindings": initRes.Bindings,
		"places":   initRes.Places,
		"roots":    rootsAny,
	}
	stateChanged := !lp.persistedStateFound || stableStringify(lp.persistedStateRaw) != stableStringify(persistState)
	stateChanges := []logic.StoreChange{}
	if stateChanged {
		stateChanges = append(stateChanges, logic.StoreChange{Key: ProfileConfigStateKey, Value: persistState})
	}
	if len(optChanges) > 0 || len(stateChanges) > 0 {
		store, err := logic.EnsureProfileStore(profileDir, cfg.profile)
		if err != nil {
			return nil, nil, err
		}
		_, err = store.SetMany(logic.StoreManyChanges{Opt: optChanges, State: stateChanges})
		_ = store.Close()
		if err != nil {
			return nil, nil, err
		}
	}
	state := mergedStateWithGlobalInit(lp, persistState)
	rawWarnings := make([]any, 0, len(warningCodes))
	for _, code := range warningCodes {
		rawWarnings = append(rawWarnings, map[string]any{"code": code})
	}
	raw := map[string]any{
		"schema": ProfileConfigSchema, "profile": cfg.profile,
		"init_file": initRes.InitFile, "options": merged.Options,
		"option_meta": merged.OptionMeta, "commands": state["commands"],
		"bindings": state["bindings"], "places": state["places"],
		"roots": state["roots"], "warnings": rawWarnings,
	}
	return raw, warningCodes, nil
}
