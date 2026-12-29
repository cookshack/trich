package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	logic "trich"
)

type diagLine struct {
	level string
	text  string
}

type profileInitCounts struct {
	Options  int `json:"options"`
	Commands int `json:"commands"`
	Bindings int `json:"bindings"`
	Places   int `json:"places"`
	Roots    int `json:"roots"`
}

type managedConfigCounts struct {
	Options  int `json:"options"`
	Commands int `json:"commands"`
	Bindings int `json:"bindings"`
	Places   int `json:"places"`
	Roots    int `json:"roots"`
	Warnings int `json:"warnings"`
}

type profileDbDiag struct {
	Path    any `json:"path"`
	State   any `json:"state"`
	Mode    any `json:"mode"`
	Issue   any `json:"issue"`
	warning any `json:"-"`
}

type profileInitDiag struct {
	Path     any               `json:"path"`
	State    any               `json:"state"`
	Code     any               `json:"code"`
	Error    any               `json:"error"`
	Warnings []string          `json:"warnings"`
	Counts   profileInitCounts `json:"counts"`
}

type profileEffectiveDiag struct {
	Source   any      `json:"source"`
	Options  int      `json:"options"`
	Commands int      `json:"commands"`
	Bindings int      `json:"bindings"`
	Places   int      `json:"places"`
	Roots    int      `json:"roots"`
	Warnings []string `json:"warnings"`
}

type profileMountsDiag struct {
	Option   string `json:"option"`
	Present  bool   `json:"present"`
	State    string `json:"state"`
	Count    int    `json:"count"`
	Valid    int    `json:"valid"`
	Invalid  int    `json:"invalid"`
	Disabled int    `json:"disabled"`
	ReadOnly int    `json:"readOnly"`
	Error    any    `json:"error"`
}

type profileGlobalDiag struct {
	Path    any  `json:"path"`
	State   any  `json:"state"`
	Present bool `json:"present"`
	Safe    bool `json:"safe"`
	Mode    any  `json:"mode"`
	Options int  `json:"options"`
	Count   int  `json:"count"`
	Warning any  `json:"warning"`
	Issue   any  `json:"issue"`
}

type profileGlobalInitDiag struct {
	Path     any               `json:"path"`
	State    any               `json:"state"`
	Present  bool              `json:"present"`
	Safe     bool              `json:"safe"`
	Mode     any               `json:"mode"`
	Code     any               `json:"code"`
	Error    any               `json:"error"`
	Warning  any               `json:"warning"`
	Issue    any               `json:"issue"`
	Warnings []string          `json:"warnings"`
	Counts   profileInitCounts `json:"counts"`
}

type managedProfileConfigDiag struct {
	Path   any                  `json:"path"`
	State  string               `json:"state"`
	Mode   any                  `json:"mode"`
	Issue  any                  `json:"issue"`
	Counts *managedConfigCounts `json:"counts"`
}

type managedMountsConfigDiag struct {
	Path     any    `json:"path"`
	State    string `json:"state"`
	Mode     any    `json:"mode"`
	Issue    any    `json:"issue"`
	Count    int    `json:"count"`
	Valid    int    `json:"valid"`
	Invalid  int    `json:"invalid"`
	Disabled int    `json:"disabled"`
	ReadOnly int    `json:"readOnly"`
}

type profileRuntimeDiag struct {
	ProfileConfig managedProfileConfigDiag `json:"profileConfig"`
	MountsConfig  managedMountsConfigDiag  `json:"mountsConfig"`
}

type profileSummary struct {
	Name       string                `json:"name"`
	Health     string                `json:"health"`
	Dir        any                   `json:"dir"`
	DirState   any                   `json:"dirState"`
	DirMode    any                   `json:"dirMode"`
	DirIssue   any                   `json:"dirIssue"`
	DB         profileDbDiag         `json:"db"`
	Init       profileInitDiag       `json:"init"`
	Effective  profileEffectiveDiag  `json:"effective"`
	Mounts     profileMountsDiag     `json:"mounts"`
	Global     profileGlobalDiag     `json:"global"`
	GlobalInit profileGlobalInitDiag `json:"globalInit"`
	Runtime    profileRuntimeDiag    `json:"runtime"`
	Blockers   []string              `json:"blockers"`
	Warnings   []string              `json:"warnings"`
	NextSteps  []string              `json:"nextSteps"`
}

type profileDiagResult struct {
	Summary   *profileSummary
	Lines     []diagLine
	Blockers  []string
	Warnings  []string
	NextSteps []string
}

type profileDirInfo struct {
	path    string
	state   string
	mode    any
	issue   any
	blocker bool
	warning any
}

func profileDiagSafeCode(err error, fallback string) string {
	if ie, ok := err.(*initError); ok && ie.Code != "" {
		return ie.Code
	}
	return fallback
}

func inspectProfileDirDiag(dir string) profileDirInfo {
	fi, err := os.Lstat(dir)
	if err != nil {
		issue := "cannot inspect profile directory (" + profileDiagSafeCode(err, "error") + ")"
		if os.IsNotExist(err) {
			return profileDirInfo{path: dir, state: "absent"}
		}
		return profileDirInfo{path: dir, state: "unsafe", issue: issue, blocker: true}
	}
	mode := profileDiagMode(fi)
	if fi.Mode()&os.ModeSymlink != 0 {
		return profileDirInfo{path: dir, state: "unsafe", mode: mode, issue: "profile directory must not be a symlink", blocker: true}
	}
	if !fi.IsDir() {
		return profileDirInfo{path: dir, state: "unsafe", mode: mode, issue: "profile directory must be a directory", blocker: true}
	}
	if !sameUID(fi) {
		return profileDirInfo{path: dir, state: "unsafe", mode: mode, issue: "profile directory is not owned by current user", blocker: true}
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return profileDirInfo{path: dir, state: "unsafe", mode: mode, issue: "profile directory is group/other writable", blocker: true}
	}
	var warning any = nil
	if fi.Mode().Perm()&0o077 != 0 {
		warning = "profile directory mode " + mode + " allows group/other access (expected 0700)"
	}
	return profileDirInfo{path: dir, state: "ok", mode: mode, warning: warning}
}

func inspectProfileDbDiag(dirInfo profileDirInfo) profileDbDiag {
	path := filepath.Join(dirInfo.path, ProfileDBFile)
	if dirInfo.state == "absent" {
		return profileDbDiag{Path: path, State: "absent"}
	}
	if dirInfo.state != "ok" {
		return profileDbDiag{Path: path, State: "unavailable", Issue: "profile directory is unavailable or unsafe"}
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return profileDbDiag{Path: path, State: "absent"}
		}
		return profileDbDiag{Path: path, State: "unsafe",
			Issue: "cannot inspect profile store (" + profileDiagSafeCode(err, "error") + ")"}
	}
	mode := profileDiagMode(fi)
	wrap := func(state, issue string) profileDbDiag {
		return profileDbDiag{Path: path, State: state, Mode: mode, Issue: issue}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return wrap("unsafe", "profile store must not be a symlink")
	}
	if !fi.Mode().IsRegular() {
		return wrap("unsafe", "profile store must be a regular file")
	}
	if !sameUID(fi) {
		return wrap("unsafe", "profile store is not owned by current user")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return wrap("unsafe", "profile store is group/other writable")
	}
	var warning any = nil
	if fi.Mode().Perm()&0o077 != 0 {
		warning = "profile store mode " + mode + " allows group/other access (expected 0600)"
	}
	return profileDbDiag{Path: path, State: "ok", Mode: mode, Issue: nil, warning: warning}
}

type profileDbRead struct {
	ok        bool
	state     string
	issue     string
	options   map[string]any
	stateData map[string]any
}

func emptyProfileStateData() map[string]any {
	return map[string]any{"commands": []any{}, "bindings": []any{}, "places": []any{}, "roots": []any{}}
}

func emptyProfileStreamsState() []string {
	return []string{}
}

func emptyStateCounts() map[string]any {
	return map[string]any{"commands": []any{}, "bindings": []any{}, "places": []any{}, "roots": []any{}}
}

func readProfileStoreReadOnly(dbInfo profileDbDiag, profileName string) profileDbRead {
	fail := func(state, issue string) profileDbRead {
		return profileDbRead{state: state, issue: issue, options: map[string]any{}, stateData: emptyStateCounts()}
	}
	if dbInfo.State == "absent" {
		return profileDbRead{ok: true, state: "absent", options: map[string]any{}, stateData: emptyStateCounts()}
	}
	if dbInfo.State != "ok" {
		issue, _ := dbInfo.Issue.(string)
		if issue == "" {
			issue = "profile store is unavailable"
		}
		return fail("unavailable", issue)
	}
	dir := filepath.Dir(dbInfo.Path.(string))
	doc, err := logic.ReadProfileStore(dir, profileName)
	if err != nil {
		text := err.Error()
		state := "corrupt"
		issue := "profile store is not readable"
		if strings.Contains(text, "migration") {
			state = "corrupt"
			issue = "legacy profile database requires migration"
		} else if strings.Contains(text, "symlink") || strings.Contains(text, "unsafe") ||
			strings.Contains(text, "owned") || strings.Contains(text, "writable") ||
			strings.Contains(text, "permissions") {
			state = "unsafe"
			issue = text
		} else if strings.Contains(text, "corrupt") || strings.Contains(text, "invalid") {
			issue = text
		}
		return fail(state, issue)
	}
	if doc == nil {
		return profileDbRead{ok: true, state: "absent", options: map[string]any{}, stateData: emptyStateCounts()}
	}
	options := map[string]any{}
	for key, raw := range doc.Opt {
		if v, derr := decodeJSONValue(raw); derr == nil {
			options[key] = v
		}
	}
	stateData := emptyStateCounts()
	if raw, has := doc.State[ProfileConfigStateKey]; has {
		var val any
		if derr := json.Unmarshal(raw, &val); derr != nil {
			return fail("corrupt", "persisted profile config is invalid")
		}
		obj, ok := val.(map[string]any)
		if !ok {
			return fail("corrupt", "persisted profile config is invalid")
		}
		cleaned := map[string]any{}
		for _, field := range []string{"commands", "bindings", "places", "roots"} {
			v, present := obj[field]
			if !present {
				cleaned[field] = []any{}
				continue
			}
			arr, ok := v.([]any)
			if !ok {
				return fail("corrupt", "persisted profile config is invalid")
			}
			cleaned[field] = arr
		}
		stateData = cleaned
	}
	return profileDbRead{ok: true, state: "ok", options: options, stateData: stateData}
}

type mountDiagSummary struct {
	present  bool
	state    string
	count    int
	valid    int
	invalid  int
	disabled int
	readOnly int
	error    string
}

func summarizeMountConfigDiag(raw any, hasRaw bool, source string, env map[string]string) mountDiagSummary {
	out := mountDiagSummary{present: hasRaw, state: "none"}
	if !hasRaw {
		return out
	}
	list, ok := raw.([]any)
	if !ok {
		out.state = "invalid"
		out.error = "expected a JSON array"
		return out
	}
	out.count = len(list)
	for i, item := range list {
		entry, err := normalizeMountEntry(item, source, fmt.Sprintf("entry[%d]", i), env)
		if err != nil {
			out.invalid++
			if out.error == "" {
				msg := err.Error()
				if len(msg) > 300 {
					msg = msg[:300]
				}
				out.error = msg
			}
			continue
		}
		out.valid++
		if wire, ok := entry.wire.(map[string]any); ok {
			if v, ok := wire["value"]; ok {
				if n, ok := asFloat(v); ok && n == 0 {
					out.disabled++
				}
			}
			if v, ok := wire["ro"]; ok {
				if n, ok := asFloat(v); ok && n == 1 {
					out.readOnly++
				}
			}
		}
	}
	if out.invalid == 0 {
		out.state = "ok"
	} else {
		out.state = "invalid"
	}
	return out
}

type managedFileDiag struct {
	path    string
	state   string
	mode    any
	issue   any
	blocker bool
	warning bool
	text    string
}

func inspectManagedRuntimeFileDiag(path, runtimeState, label string) managedFileDiag {
	base := managedFileDiag{path: path, state: "absent"}
	if runtimeState == "absent" {
		return base
	}
	if runtimeState != "ok" {
		base.state = "unavailable"
		base.issue = "runtime directory is unavailable or unsafe"
		return base
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return base
		}
		base.state = "unsafe"
		base.issue = "cannot inspect " + label + " path (" + profileDiagSafeCode(err, "error") + ")"
		base.blocker = true
		return base
	}
	res := managedFileDiag{path: path, state: "unsafe", mode: profileDiagMode(fi)}
	if fi.Mode()&os.ModeSymlink != 0 {
		res.issue = label + " path must not be a symlink"
		res.blocker = true
		return res
	}
	if !fi.Mode().IsRegular() {
		res.issue = label + " path must be a regular file"
		res.blocker = true
		return res
	}
	if !sameUID(fi) {
		res.issue = label + " is not owned by current user"
		res.blocker = true
		return res
	}
	if fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o7000 != 0 {
		res.issue = label + " permissions " + profileDiagMode(fi) + " allow group/other access or unsafe bits (expected 0600)"
		res.warning = true
		return res
	}
	if fi.Size() > ProfileConfigMaxManaged {
		res.issue = label + " is too large"
		res.warning = true
		return res
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		res.issue = "cannot open " + label
		res.blocker = true
		return res
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		res.issue = "cannot read " + label + " (" + profileDiagSafeCode(err, "error") + ")"
		res.blocker = true
		return res
	}
	same := true
	if st1, ok1 := fi.Sys().(*syscall.Stat_t); ok1 {
		if st2, ok2 := fst.Sys().(*syscall.Stat_t); ok2 {
			same = st1.Dev == st2.Dev && st1.Ino == st2.Ino
		}
	}
	if !fst.Mode().IsRegular() || !sameUID(fst) || fst.Mode().Perm()&0o077 != 0 ||
		fst.Mode().Perm()&0o7000 != 0 || !same || fst.Size() > ProfileConfigMaxManaged {
		res.issue = label + " changed or unsafe while reading"
		res.blocker = true
		return res
	}
	buf := make([]byte, fst.Size())
	got, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		res.issue = "cannot read " + label + " (" + profileDiagSafeCode(rerr, "error") + ")"
		res.blocker = true
		return res
	}
	if got != len(buf) {
		res.issue = label + " short read"
		res.blocker = true
		return res
	}
	res.state = "ok"
	res.text = string(buf)
	return res
}

func summarizeManagedProfileConfigText(text string) (string, string, *managedConfigCounts) {
	parsed, err := parseJSONUseNumber([]byte(text))
	if err != nil {
		return "corrupt", "managed profile config is not valid JSON", nil
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj["schema"] != ProfileConfigSchema {
		return "corrupt", "managed profile config schema is invalid", nil
	}
	opts, ok := obj["options"].(map[string]any)
	if !ok {
		return "corrupt", "managed profile config options are invalid", nil
	}
	fields := map[string][]any{}
	for _, field := range []string{"commands", "bindings", "places", "roots", "warnings"} {
		arr, ok := obj[field].([]any)
		if !ok {
			return "corrupt", "managed profile config " + field + " are invalid", nil
		}
		fields[field] = arr
	}
	return "ok", "", &managedConfigCounts{
		Options: len(opts), Commands: len(fields["commands"]),
		Bindings: len(fields["bindings"]), Places: len(fields["places"]),
		Roots: len(fields["roots"]), Warnings: len(fields["warnings"]),
	}
}

func buildProfileDiagnostics(cfg *launcherConfig, stderr io.Writer) *profileDiagResult {
	out := &profileSummary{
		Name: cfg.profile, Health: "ok",
		Dir: nil, DirState: "absent", DirMode: nil, DirIssue: nil,
		DB:         profileDbDiag{Path: nil, State: "absent", Mode: nil, Issue: nil},
		Init:       profileInitDiag{Path: nil, State: "missing", Code: nil, Error: nil, Warnings: []string{}, Counts: profileInitCounts{}},
		Effective:  profileEffectiveDiag{Source: "none", Warnings: []string{}},
		Mounts:     profileMountsDiag{Option: MountsExtraOption, State: "none"},
		Global:     profileGlobalDiag{Path: nil, State: "absent", Safe: true},
		GlobalInit: profileGlobalInitDiag{State: "absent", Safe: true, Warnings: []string{}, Counts: profileInitCounts{}},
		Runtime: profileRuntimeDiag{
			ProfileConfig: managedProfileConfigDiag{Path: cfg.profileConfig, State: "absent"},
			MountsConfig:  managedMountsConfigDiag{Path: cfg.mountsExtra, State: "absent"},
		},
		Blockers: []string{}, Warnings: []string{}, NextSteps: []string{},
	}
	lines := []diagLine{}
	addLine := func(level, text string) { lines = append(lines, diagLine{level: level, text: text}) }
	addBlocker := func(text string) {
		for _, b := range out.Blockers {
			if b == text {
				return
			}
		}
		out.Blockers = append(out.Blockers, text)
		lines = append(lines, diagLine{"fail", text})
	}
	addWarning := func(text string) {
		for _, w := range out.Warnings {
			if w == text {
				return
			}
		}
		out.Warnings = append(out.Warnings, text)
		lines = append(lines, diagLine{"warn", text})
	}
	addNext := func(text string) {
		for _, s := range out.NextSteps {
			if s == text {
				return
			}
		}
		out.NextSteps = append(out.NextSteps, text)
	}
	dir, derr := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env)
	if derr != nil {
		dir = ""
		if cfg.profileDir != nil {
			dir = *cfg.profileDir
		}
		dirInfo := profileDirInfo{path: dir, state: "unsafe", blocker: true,
			issue: "cannot resolve profile directory (" + profileDiagSafeCode(derr, "error") + ")"}
		out.Dir = dir
		out.DirState = dirInfo.state
		out.DirMode = nil
		out.DirIssue = dirInfo.issue
		addBlocker("profile: blocked (" + dirInfo.issue.(string) + ": " + dir + ")")
		addNext("fix or move the profile directory, or pass --profile-dir: " + dir)
	} else {
		dirInfo := inspectProfileDirDiag(dir)
		out.Dir = dirInfo.path
		out.DirState = dirInfo.state
		out.DirMode = dirInfo.mode
		out.DirIssue = dirInfo.issue
		if dirInfo.state == "absent" {
			addLine("info", "profile: "+cfg.profile+" dir="+dirInfo.path+" (absent; defaults; no profile config/store yet)")
		} else if dirInfo.state == "ok" {
			addLine("ok", "profile: "+cfg.profile+" dir="+dirInfo.path+" (mode "+dirInfo.mode.(string)+")")
			if dirInfo.warning != nil {
				addWarning(dirInfo.warning.(string) + " (" + dirInfo.path + ")")
				addNext("restrict profile directory permissions: chmod 700 " + shellQuote(dirInfo.path))
			}
		} else {
			addBlocker("profile: blocked (" + dirInfo.issue.(string) + ": " + dirInfo.path + ")")
			addNext("fix or move the profile directory, or pass --profile-dir: " + dirInfo.path)
		}
	}
	_ = stderr
	// Re-run dirInfo in scope for db/init (when resolve failed, treat unsafe).
	var dirInfo profileDirInfo
	if derr != nil {
		dirInfo = profileDirInfo{path: dir, state: "unsafe", blocker: true, issue: out.DirIssue}
	} else {
		dirInfo = inspectProfileDirDiag(dir)
	}
	dbInfo := inspectProfileDbDiag(dirInfo)
	var store *profileDbRead
	if dbInfo.State == "ok" {
		r := readProfileStoreReadOnly(dbInfo, cfg.profile)
		store = &r
		if !r.ok {
			dbInfo.State = r.state
			dbInfo.Issue = r.issue
		}
	}
	out.DB = dbInfo
	if dbInfo.State == "ok" {
		addLine("ok", "profile store: present ("+toStr(dbInfo.Path)+", mode "+toStr(dbInfo.Mode)+")")
		if w, ok := dbInfoWarning(dbInfo); ok {
			addWarning(w + " (" + toStr(dbInfo.Path) + ")")
			addNext("restrict profile store permissions: chmod 600 " + shellQuote(toStr(dbInfo.Path)))
		}
	} else if dbInfo.State == "absent" {
		addLine("info", "profile store: absent ("+toStr(dbInfo.Path)+"; created on launch)")
	} else if dbInfo.State == "corrupt" {
		addBlocker("profile store: corrupt (" + toStr(dbInfo.Issue) + ": " + toStr(dbInfo.Path) + ")")
		addNext("repair or move the corrupt profile store: " + toStr(dbInfo.Path))
	} else if dbInfo.State == "unsafe" {
		addBlocker("profile store: unsafe (" + toStr(dbInfo.Issue) + ": " + toStr(dbInfo.Path) + ")")
		addNext("fix or remove the unsafe profile store path: " + toStr(dbInfo.Path))
	} else {
		addWarning("profile store: unavailable (" + toStr(dbInfo.Issue) + ": " + toStr(dbInfo.Path) + ")")
		addNext("check profile store readability: " + toStr(dbInfo.Path))
	}

	globalDiag := readGlobalState(cfg.env, true)
	globalOptions := map[string]any{}
	if globalDiag.State == "ok" {
		globalOptions = globalDiag.Options
	}
	globalOut := profileGlobalDiag{
		Path: globalDiag.Path, State: globalDiag.State, Present: globalDiag.Present,
		Safe: globalDiag.Safe, Mode: globalDiag.Mode, Options: globalDiag.Count,
		Count: globalDiag.Count, Warning: ptrAsAny(globalDiag.Warning), Issue: ptrAsAny(globalDiag.Issue),
	}
	out.Global = globalOut
	if globalDiag.State == "absent" {
		addLine("info", "global options: absent ("+globalDiag.Path+")")
	} else if globalDiag.State == "ok" {
		addLine("ok", fmt.Sprintf("global options: present (%s; mode %s; opt_count=%d)", globalDiag.Path, toStr(globalOut.Mode), globalDiag.Count))
	} else {
		warnCode := GlobalWarningCode
		if globalDiag.Warning != nil && *globalDiag.Warning != "" {
			warnCode = *globalDiag.Warning
		}
		issue := "global option store is invalid"
		if globalDiag.Issue != nil && *globalDiag.Issue != "" {
			issue = *globalDiag.Issue
		}
		addWarning("global options: " + globalDiag.State + " (" + warnCode + ": " + issue + "; " + globalDiag.Path + ")")
		addNext("fix or remove the unsafe/corrupt global option store: " + globalDiag.Path)
	}

	globalInit := evaluateGlobalInit(cfg.profile, cfg.env)
	globalInitOptions := map[string]any{}
	globalInitWarnings := []string{}
	var globalInitCfg *initConfig
	if globalInit.State == "ok" && globalInit.Config != nil {
		globalInitCfg = globalInit.Config
		globalInitOptions = globalInit.Config.Options
		globalInitWarnings = append(globalInitWarnings, globalInit.Config.Warnings...)
	}
	if globalInit.Warning != "" {
		globalInitWarnings = append(globalInitWarnings, globalInit.Warning)
	}
	globalInitWarnings = sortedDedup(globalInitWarnings)
	globalInitOut := profileGlobalInitDiag{
		Path: globalInit.Path, State: globalInit.State, Present: globalInit.Present,
		Safe: globalInit.Safe, Mode: ptrAsAny(globalInit.Mode),
		Code: ptrAsAny(nilOrString(globalInit.Code)), Error: ptrAsAny(nilOrString(globalInit.Issue)),
		Warning: ptrAsAny(nilOrString(globalInit.Warning)), Issue: ptrAsAny(nilOrString(globalInit.Issue)),
		Warnings: append([]string{}, globalInitWarnings...),
	}
	if globalInitCfg != nil {
		globalInitOut.Counts = profileInitCounts{
			Options: len(globalInitCfg.Options), Commands: len(globalInitCfg.Commands),
			Bindings: len(globalInitCfg.Bindings), Places: len(globalInitCfg.Places),
			Roots: len(globalInitCfg.Roots),
		}
	}
	out.GlobalInit = globalInitOut
	if globalInit.State == "absent" {
		addLine("info", "global init: absent ("+globalInit.Path+")")
	} else if globalInit.State == "ok" {
		addLine("ok", fmt.Sprintf("global init: valid (%s; options=%d commands=%d bindings=%d places=%d roots=%d warnings=%d)",
			globalInit.Path, globalInitOut.Counts.Options, globalInitOut.Counts.Commands,
			globalInitOut.Counts.Bindings, globalInitOut.Counts.Places,
			globalInitOut.Counts.Roots, len(globalInitWarnings)))
		for _, code := range globalInitWarnings {
			addWarning("global init warning: " + code)
		}
	} else {
		code := globalInit.Warning
		if globalInit.Code != "" {
			code = globalInit.Code
		}
		if code == "" {
			code = GlobalInitWarningCode
		}
		issue := globalInit.Issue
		if issue == "" {
			issue = "global init config is invalid"
		}
		addWarning("global init: " + globalInit.State + " (" + code + ": " + issue + "; " + globalInit.Path + ")")
		addNext("fix or remove the global init config: " + globalInit.Path)
	}

	persistedOptions := map[string]any{}
	persistedState := emptyStateCounts()
	if store != nil && store.ok {
		persistedOptions = store.options
		persistedState = store.stateData
	}
	legacyPath := filepath.Join(dirInfo.path, LegacyInitFile)
	declPath := filepath.Join(dirInfo.path, DeclarativeInitFile)
	if abs, err := filepath.Abs(legacyPath); err == nil {
		legacyPath = abs
	}
	if abs, err := filepath.Abs(declPath); err == nil {
		declPath = abs
	}
	initPath := legacyPath
	out.Init.Path = initPath
	var initResult *initConfig
	initOK := false
	if dirInfo.state == "absent" {
		addLine("info", "profile init: missing ("+initPath+"; optional, using persisted profile options; init state ignored)")
	} else if dirInfo.state != "ok" {
		out.Init.State = "unavailable"
		addLine("info", "profile init: unavailable (profile directory unsafe)")
	} else {
		var initSt os.FileInfo
		var initErr error
		declSt, derr := lstatOrNil(declPath)
		if derr != nil {
			initErr = derr
		} else if declSt != nil {
			initPath = declPath
			initSt = declSt
		} else {
			legacySt, lerr := lstatOrNil(legacyPath)
			if lerr != nil {
				initErr = lerr
			} else {
				initSt = legacySt
			}
		}
		out.Init.Path = initPath
		if initErr != nil {
			out.Init.State = "unsafe"
			out.Init.Code = "init_unreadable"
			out.Init.Error = "cannot inspect init file"
			addBlocker("profile init: unsafe (init_unreadable: cannot inspect init file; " + initPath + ")")
			addNext("fix permissions or remove the profile init path: " + initPath)
		} else if initSt == nil {
			out.Init.State = "missing"
			addLine("info", "profile init: missing ("+initPath+"; optional, using persisted profile options; init state ignored)")
		} else {
			unsafeCode := ""
			unsafeMsg := ""
			if initSt.Mode()&os.ModeSymlink != 0 {
				unsafeCode = "init_symlink"
				unsafeMsg = "init file must not be a symlink"
			} else if !initSt.Mode().IsRegular() {
				unsafeCode = "init_not_regular"
				unsafeMsg = "init file must be a regular file"
			} else if !sameUID(initSt) {
				unsafeCode = "init_not_owned"
				unsafeMsg = "init file is not owned by the current user"
			} else if initSt.Mode().Perm()&0o022 != 0 {
				unsafeCode = "init_unsafe_permissions"
				unsafeMsg = "init file is group/other writable"
			}
			if unsafeCode != "" {
				out.Init.State = "unsafe"
				out.Init.Code = unsafeCode
				out.Init.Error = unsafeMsg
				addBlocker("profile init: unsafe (" + unsafeCode + ": " + unsafeMsg + "; " + initPath + ")")
				addNext("fix or replace the profile init file safely: " + initPath)
			} else if strings.HasSuffix(strings.ToLower(initPath), ".json") {
				cfgResult, eerr := loadDeclarativeConfig(cfg.profile, initPath, userHome(cfg.env), hasLegacyEntry(legacyPath))
				if eerr != nil {
					code := profileDiagSafeCode(eerr, "load_failed")
					msg := "init failed"
					if ie, ok := eerr.(*initError); ok && ie.Message != "" {
						msg = ie.Message
					}
					state := "invalid"
					if code == "init_symlink" || code == "init_not_regular" || code == "init_not_owned" || code == "init_unsafe_permissions" {
						state = "unsafe"
					}
					out.Init.State = state
					out.Init.Code = code
					out.Init.Error = msg
					if state == "unsafe" {
						addBlocker("profile init: unsafe (" + code + ": " + msg + "; " + initPath + ")")
						addNext("fix or replace the profile init file safely: " + initPath)
					} else {
						addWarning("profile init: " + state + " (" + code + ": " + msg + "); launch falls back without profile config")
						addNext("fix or remove the profile init file: " + initPath)
					}
				} else {
					initResult = cfgResult
					initOK = true
					out.Init.State = "ok"
					out.Init.Code = nil
					out.Init.Error = nil
					out.Init.Warnings = append([]string{}, cfgResult.Warnings...)
					out.Init.Counts = profileInitCounts{
						Options: len(cfgResult.Options), Commands: len(cfgResult.Commands),
						Bindings: len(cfgResult.Bindings), Places: len(cfgResult.Places),
						Roots: len(cfgResult.Roots),
					}
					addLine("ok", fmt.Sprintf("profile init: valid (%s; options=%d commands=%d bindings=%d places=%d roots=%d warnings=%d)",
						initPath, out.Init.Counts.Options, out.Init.Counts.Commands,
						out.Init.Counts.Bindings, out.Init.Counts.Places, out.Init.Counts.Roots, len(out.Init.Warnings)))
					for _, code := range out.Init.Warnings {
						if code == "init_missing" {
							continue
						}
						addWarning("profile init warning: " + code)
					}
					if len(out.Init.Warnings) > 0 {
						addNext("review profile init warnings: " + strings.Join(out.Init.Warnings, ", "))
					}
				}
			} else {
				// Legacy init.mjs is never evaluated by the Node-free launcher.
				msg := "legacy init.mjs is not evaluated by the Node-free launcher; convert with: trich-init --to-declarative " + initPath
				out.Init.State = "unavailable"
				out.Init.Code = "legacy_init_mjs"
				out.Init.Error = msg
				addWarning("profile init: unavailable (legacy_init_mjs: " + msg + "; " + initPath + ")")
				addNext("convert legacy init.mjs to init.json: trich-init --init " + initPath + " --to-declarative " + declPath)
			}
		}
	}
	effectiveWarnings := func(base string) []string {
		codes := []string{base}
		codes = append(codes, globalInitWarnings...)
		if globalDiag.Warning != nil && *globalDiag.Warning != "" {
			codes = append(codes, *globalDiag.Warning)
		}
		return sortedDedup(codes)
	}
	effectiveOptions := map[string]any{}
	var mountRaw any
	hasMountRaw := false
	isLegacyOnly := out.Init.Code != nil && toStr(out.Init.Code) == "legacy_init_mjs"
	if initOK && (dbInfo.State == "ok" || dbInfo.State == "absent") {
		for k, v := range globalOptions {
			effectiveOptions[k] = v
		}
		for k, v := range globalInitOptions {
			effectiveOptions[k] = v
		}
		for k, v := range persistedOptions {
			effectiveOptions[k] = v
		}
		for k, v := range initResult.Options {
			effectiveOptions[k] = v
		}
		mergedCfg := mergeInitConfigs(globalInitCfg, initResult, cfg.profile, initPath)
		out.Effective.Source = "init"
		out.Effective.Options = len(effectiveOptions)
		out.Effective.Commands = len(mergedCfg.Commands)
		out.Effective.Bindings = len(mergedCfg.Bindings)
		out.Effective.Places = len(mergedCfg.Places)
		out.Effective.Roots = len(mergedCfg.Roots)
		warnings := append([]string{}, out.Init.Warnings...)
		warnings = append(warnings, globalInitWarnings...)
		if globalDiag.Warning != nil && *globalDiag.Warning != "" {
			warnings = append(warnings, *globalDiag.Warning)
		}
		out.Effective.Warnings = sortedDedup(warnings)
		mountRaw, hasMountRaw = effectiveOptions[MountsExtraOption]
	} else if (out.Init.State == "missing" || isLegacyOnly) && (dbInfo.State == "ok" || dbInfo.State == "absent") {
		for k, v := range globalOptions {
			effectiveOptions[k] = v
		}
		for k, v := range globalInitOptions {
			effectiveOptions[k] = v
		}
		profileState := map[string]any(nil)
		if dbInfo.State == "ok" {
			for k, v := range persistedOptions {
				effectiveOptions[k] = v
			}
			if isLegacyOnly {
				profileState = persistedState
			}
		}
		state := mergeInitState(globalInitCfg, profileState)
		options := len(effectiveOptions)
		commands := len(toAnySlice(state["commands"]))
		bindings := len(toAnySlice(state["bindings"]))
		places := len(toAnySlice(state["places"]))
		roots := len(toAnySlice(state["roots"]))
		persistedContent := false
		if dbInfo.State == "ok" {
			persistedContent = len(persistedOptions) > 0 ||
				(isLegacyOnly && (len(toAnySlice(persistedState["commands"])) > 0 ||
					len(toAnySlice(persistedState["bindings"])) > 0 ||
					len(toAnySlice(persistedState["places"])) > 0 ||
					len(toAnySlice(persistedState["roots"])) > 0))
		}
		hasContent := options > 0 || commands > 0 || bindings > 0 || places > 0 || roots > 0
		if persistedContent {
			out.Effective.Source = "persisted"
		} else if hasContent {
			out.Effective.Source = "global"
		} else {
			out.Effective.Source = "none"
		}
		out.Effective.Options = options
		out.Effective.Commands = commands
		out.Effective.Bindings = bindings
		out.Effective.Places = places
		out.Effective.Roots = roots
		baseCode := "init_missing"
		if isLegacyOnly {
			baseCode = "legacy_init_mjs"
		}
		// Preserve the historical missing-profile/no-content case (db absent and
		// no effective content leaves effective warnings/mounts unset), while
		// legacy-only always reports its conversion warning and global init
		// content reports effective warnings/mounts.
		if isLegacyOnly || dbInfo.State == "ok" || hasContent {
			out.Effective.Warnings = effectiveWarnings(baseCode)
			mountRaw, hasMountRaw = effectiveOptions[MountsExtraOption]
		}
	} else {
		out.Effective.Source = "unavailable"
		for k, v := range globalOptions {
			effectiveOptions[k] = v
		}
		for k, v := range globalInitOptions {
			effectiveOptions[k] = v
		}
		for k, v := range persistedOptions {
			effectiveOptions[k] = v
		}
		if dbInfo.State == "ok" {
			mountRaw, hasMountRaw = effectiveOptions[MountsExtraOption]
		}
	}
	if out.Effective.Source == "unavailable" || out.Effective.Source == "none" {
		addLine("info", fmt.Sprintf("profile effective: source=%s options=0 commands=0 bindings=0 places=0 roots=0", toStr(out.Effective.Source)))
	} else {
		addLine("ok", fmt.Sprintf("profile effective: source=%s options=%d commands=%d bindings=%d places=%d roots=%d",
			toStr(out.Effective.Source), out.Effective.Options, out.Effective.Commands,
			out.Effective.Bindings, out.Effective.Places, out.Effective.Roots))
	}
	mounts := summarizeMountConfigDiag(mountRaw, hasMountRaw, "profile "+MountsExtraOption, cfg.env)
	out.Mounts.Present = mounts.present
	out.Mounts.State = mounts.state
	out.Mounts.Count = mounts.count
	out.Mounts.Valid = mounts.valid
	out.Mounts.Invalid = mounts.invalid
	out.Mounts.Disabled = mounts.disabled
	out.Mounts.ReadOnly = mounts.readOnly
	if mounts.error != "" {
		out.Mounts.Error = mounts.error
	}
	if !mounts.present {
		addLine("info", "profile mounts "+MountsExtraOption+": none configured")
	} else if mounts.state == "ok" {
		addLine("ok", fmt.Sprintf("profile mounts %s: count=%d valid=%d disabled=%d read-only=%d",
			MountsExtraOption, mounts.count, mounts.valid, mounts.disabled, mounts.readOnly))
	} else {
		addBlocker(fmt.Sprintf("profile mounts %s: invalid (%d of %d invalid; %s)",
			MountsExtraOption, mounts.invalid, mounts.count, mounts.error))
		addNext("fix " + MountsExtraOption + " in the profile init config or profile store")
	}

	runtimeState := "ok"
	rtFi, rerr := lstatOrNil(cfg.runtime)
	if rerr != nil {
		runtimeState = "unsafe"
	} else if rtFi == nil {
		runtimeState = "absent"
	} else if rtFi.Mode()&os.ModeSymlink != 0 || !rtFi.IsDir() || !sameUID(rtFi) {
		runtimeState = "unsafe"
	}
	pcInfo := inspectManagedRuntimeFileDiag(cfg.profileConfig, runtimeState, "managed profile config")
	pcOut := managedProfileConfigDiag{Path: pcInfo.path, State: pcInfo.state, Mode: pcInfo.mode, Issue: pcInfo.issue}
	if pcInfo.state == "ok" {
		state, issue, counts := summarizeManagedProfileConfigText(pcInfo.text)
		pcOut.State = state
		if issue != "" {
			pcOut.Issue = issue
		} else {
			pcOut.Issue = nil
		}
		pcOut.Counts = counts
		if state == "ok" {
			addLine("ok", fmt.Sprintf("runtime profile-config: present (%s; mode %s; options=%d commands=%d bindings=%d places=%d roots=%d)",
				toStr(pcOut.Path), toStr(pcInfo.mode), counts.Options, counts.Commands,
				counts.Bindings, counts.Places, counts.Roots))
		} else {
			addWarning("runtime profile-config: " + state + " (" + issue + ": " + toStr(pcOut.Path) + ")")
			addNext("replace or clean managed runtime profile config: " + toStr(pcOut.Path))
		}
	} else if pcInfo.blocker {
		addBlocker("runtime profile-config: unsafe (" + toStr(pcInfo.issue) + ": " + toStr(pcOut.Path) + ")")
		addNext("fix or remove the unsafe managed profile config path: " + toStr(pcOut.Path))
	} else if pcInfo.warning {
		addWarning("runtime profile-config: unsafe (" + toStr(pcInfo.issue) + ": " + toStr(pcOut.Path) + ")")
		addNext("fix or remove the unsafe managed profile config path: " + toStr(pcOut.Path))
	} else if pcInfo.state == "absent" {
		addLine("info", "runtime profile-config: absent ("+toStr(pcOut.Path)+")")
	} else {
		addLine("info", "runtime profile-config: "+pcInfo.state+" ("+toStr(pcInfo.issue)+")")
	}
	out.Runtime.ProfileConfig = pcOut

	mcInfo := inspectManagedRuntimeFileDiag(cfg.mountsExtra, runtimeState, "managed mounts config")
	mcOut := managedMountsConfigDiag{Path: mcInfo.path, State: mcInfo.state, Mode: mcInfo.mode, Issue: mcInfo.issue}
	if mcInfo.state == "ok" {
		parsed, perr := parseJSONUseNumber([]byte(mcInfo.text))
		if perr != nil {
			mcOut.State = "corrupt"
			mcOut.Issue = "managed mounts config is not valid JSON"
			addWarning("runtime mounts config: corrupt (" + toStr(mcOut.Issue) + ": " + toStr(mcOut.Path) + ")")
			addNext("replace or clean managed runtime mounts config: " + toStr(mcOut.Path))
		} else {
			hasRaw := true
			parsedSum := summarizeMountConfigDiag(parsed, hasRaw, "managed mounts config", cfg.env)
			mcOut.Count = parsedSum.count
			mcOut.Valid = parsedSum.valid
			mcOut.Invalid = parsedSum.invalid
			mcOut.Disabled = parsedSum.disabled
			mcOut.ReadOnly = parsedSum.readOnly
			mcOut.State = parsedSum.state
			if parsedSum.error != "" {
				mcOut.Issue = parsedSum.error
			} else {
				mcOut.Issue = nil
			}
			if parsedSum.state == "ok" {
				addLine("ok", fmt.Sprintf("runtime mounts config: present (%s; mode %s; count=%d valid=%d disabled=%d read-only=%d)",
					toStr(mcOut.Path), toStr(mcInfo.mode), parsedSum.count, parsedSum.valid,
					parsedSum.disabled, parsedSum.readOnly))
			} else {
				addWarning("runtime mounts config: invalid (" + parsedSum.error + ": " + toStr(mcOut.Path) + ")")
				addNext("replace or clean managed runtime mounts config: " + toStr(mcOut.Path))
			}
		}
	} else if mcInfo.blocker {
		addBlocker("runtime mounts config: unsafe (" + toStr(mcInfo.issue) + ": " + toStr(mcOut.Path) + ")")
		addNext("fix or remove the unsafe managed mounts config path: " + toStr(mcOut.Path))
	} else if mcInfo.warning {
		addWarning("runtime mounts config: unsafe (" + toStr(mcInfo.issue) + ": " + toStr(mcOut.Path) + ")")
		addNext("fix or remove the unsafe managed mounts config path: " + toStr(mcOut.Path))
	} else if mcInfo.state == "absent" {
		addLine("info", "runtime mounts config: absent ("+toStr(mcOut.Path)+")")
	} else {
		addLine("info", "runtime mounts config: "+mcInfo.state+" ("+toStr(mcInfo.issue)+")")
	}
	out.Runtime.MountsConfig = mcOut
	if len(out.Blockers) > 0 {
		out.Health = "blocked"
	} else if len(out.Warnings) > 0 {
		out.Health = "warn"
	}
	return &profileDiagResult{
		Summary: out, Lines: lines, Blockers: out.Blockers,
		Warnings: out.Warnings, NextSteps: out.NextSteps,
	}
}

func nilOrString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func dbInfoWarning(db profileDbDiag) (string, bool) {
	if db.warning == nil {
		return "", false
	}
	return db.warning.(string), true
}

func toStr(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	default:
		return fmt.Sprintf("%v", x)
	}
}

func ptrAsAny(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func toAnySlice(v any) []any {
	if arr, ok := v.([]any); ok {
		return arr
	}
	return nil
}

func profileStatusSummaryText(s *profileSummary) string {
	dirText := toStr(s.Dir) + " (" + toStr(s.DirState)
	if s.DirMode != nil {
		dirText += ",mode=" + toStr(s.DirMode)
	}
	dirText += ")"
	dbText := toStr(s.DB.State)
	if s.DB.Mode != nil {
		dbText += "(mode=" + toStr(s.DB.Mode) + ")"
	}
	initText := toStr(s.Init.State)
	if toStr(s.Init.State) == "ok" {
		initText = fmt.Sprintf("ok(options=%d,commands=%d,bindings=%d,places=%d,roots=%d)",
			s.Init.Counts.Options, s.Init.Counts.Commands, s.Init.Counts.Bindings,
			s.Init.Counts.Places, s.Init.Counts.Roots)
	} else if s.Init.Code != nil {
		initText += "(" + toStr(s.Init.Code) + ")"
	}
	return fmt.Sprintf("name=%s dir=%s db=%s init=%s effective=%s(options=%d,commands=%d,bindings=%d,places=%d,roots=%d) mounts=%s(count=%d,valid=%d,disabled=%d,read-only=%d) global=%s(present=%d,safe=%d,options=%d) global-init=%s(present=%d,safe=%d,options=%d,commands=%d,bindings=%d,places=%d,roots=%d,warnings=%d) profile-config=%s mounts-config=%s health=%s blockers=%d warnings=%d",
		s.Name, dirText, dbText, initText, toStr(s.Effective.Source),
		s.Effective.Options, s.Effective.Commands, s.Effective.Bindings,
		s.Effective.Places, s.Effective.Roots, s.Mounts.State,
		s.Mounts.Count, s.Mounts.Valid, s.Mounts.Disabled, s.Mounts.ReadOnly,
		toStr(s.Global.State), boolInt(s.Global.Present), boolInt(s.Global.Safe),
		s.Global.Options, toStr(s.GlobalInit.State), boolInt(s.GlobalInit.Present),
		boolInt(s.GlobalInit.Safe), s.GlobalInit.Counts.Options,
		s.GlobalInit.Counts.Commands, s.GlobalInit.Counts.Bindings,
		s.GlobalInit.Counts.Places, s.GlobalInit.Counts.Roots,
		len(s.GlobalInit.Warnings), s.Runtime.ProfileConfig.State,
		s.Runtime.MountsConfig.State, s.Health, len(s.Blockers), len(s.Warnings))
}

var _ = sort.Strings
