package launcher

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	logic "trich"
)

type globalInitTestEnv struct {
	base  string
	home  string
	xdg   string
	prof  string
	work  string
	work2 string
	work3 string
	env   map[string]string
}

func setupGlobalInitTestEnv(t *testing.T) *globalInitTestEnv {
	t.Helper()
	base := t.TempDir()
	e := &globalInitTestEnv{
		base:  base,
		home:  filepath.Join(base, "home"),
		xdg:   filepath.Join(base, "xdg"),
		prof:  filepath.Join(base, "profile"),
		work:  filepath.Join(base, "work"),
		work2: filepath.Join(base, "work2"),
		work3: filepath.Join(base, "work3"),
	}
	for _, d := range []string{e.home, e.xdg, e.prof, e.work, e.work2, e.work3} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	e.env = map[string]string{
		"HOME": e.home, "XDG_CONFIG_HOME": e.xdg, "PATH": os.Getenv("PATH"),
	}
	return e
}

func (e *globalInitTestEnv) config() *launcherConfig {
	return &launcherConfig{
		profile: "Work", profileDir: &e.prof, env: e.env,
		runtime: filepath.Join(e.base, "rt"), socket: filepath.Join(e.base, "rt", "context.sock"),
		tokenFile: filepath.Join(e.base, "rt", "token"), pidFile: filepath.Join(e.base, "rt", "service.pid"),
		logFile: filepath.Join(e.base, "rt", "service.log"), argvFile: filepath.Join(e.base, "rt", "service.argv"),
		hostLog: filepath.Join(e.base, "rt", "host.log"), restoreFile: filepath.Join(e.base, "rt", "restore.json"),
		mountsExtra:   filepath.Join(e.base, "rt", MountsExtraFile),
		profileConfig: filepath.Join(e.base, "rt", ProfileConfigFile),
		launchDir:     e.base, lines: 80, repoRoot: e.base, root: e.base,
	}
}

func globalInitTestWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func (e *globalInitTestEnv) writeGlobalInit(t *testing.T, raw map[string]any) string {
	t.Helper()
	dir := filepath.Join(e.xdg, "trich")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, DeclarativeInitFile)
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, path, string(data)+"\n", 0o600)
	return path
}

func (e *globalInitTestEnv) prepare(t *testing.T) (map[string]any, string, *launchProfileState) {
	t.Helper()
	cfg := e.config()
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatalf("loadLaunchProfileState: %v (stderr: %s)", err, stderr.String())
	}
	prepareProfileConfig(cfg, lp, &stderr)
	if cfg.profileText == nil {
		t.Fatalf("no profile config (stderr: %s)", stderr.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(*cfg.profileText), &parsed); err != nil {
		t.Fatalf("parse profile config: %v", err)
	}
	return parsed, stderr.String(), lp
}

func globalInitWarningCodes(t *testing.T, cfg map[string]any) []string {
	t.Helper()
	raw, _ := cfg["warnings"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		obj, _ := item.(map[string]any)
		code, _ := obj["code"].(string)
		out = append(out, code)
	}
	return out
}

func hasString(list []any, want string) bool {
	for _, item := range list {
		if s, ok := item.(string); ok && s == want {
			return true
		}
	}
	return false
}

func TestGlobalInitPrecedenceMergeAndNoPersistence(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	e.writeGlobalInit(t, map[string]any{
		"schema": "trich-init-input/v1",
		"options": map[string]any{
			"core.fontSize": 16, "core.theme.mode": "dark",
			"auth.secret": "GI_SECRET_SENTINEL", "global.only": "gi",
		},
		"commands": []any{
			map[string]any{"name": "shared", "path": e.work},
			map[string]any{"name": "globalcmd", "path": e.work},
		},
		"bindings": []any{
			map[string]any{"key": "C-g s", "command": "save"},
			map[string]any{"key": "C-g x", "command": "globalcmd"},
		},
		"places": []any{
			map[string]any{"name": "Shared", "path": e.work},
			map[string]any{"name": "GlobalPlace", "path": e.work},
		},
		"roots": []any{e.work, e.work2},
	})
	gs, err := logic.EnsureGlobalStore(globalStorePath(e.env))
	if err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt("core.fontSize", 14); err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt("core.theme.mode", "light"); err != nil {
		t.Fatal(err)
	}
	if err := gs.Close(); err != nil {
		t.Fatal(err)
	}
	profileInit := map[string]any{
		"schema": "trich-init-input/v1",
		"options": map[string]any{
			"core.fontSize": 18,
			"auth.secret":   "PROFILE_SECRET_SENTINEL", "profile.only": "p",
		},
		"commands": []any{
			map[string]any{"name": "shared", "path": e.work3},
		},
		"bindings": []any{
			map[string]any{"key": "C-g s", "command": "save2"},
			map[string]any{"key": "C-g y", "command": "profilecmd"},
			map[string]any{"key": "q", "command": "quit", "surfaces": []any{"processes"}},
		},
		"places": []any{
			map[string]any{"name": "Shared", "path": e.work3},
		},
		"roots": []any{e.work, e.work3},
	}
	data, err := json.Marshal(profileInit)
	if err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, filepath.Join(e.prof, DeclarativeInitFile), string(data)+"\n", 0o600)

	cfg, stderr, _ := e.prepare(t)
	if strings.Contains(stderr, GlobalInitWarningCode) {
		t.Fatalf("unexpected global init warning: %s", stderr)
	}
	if codes := globalInitWarningCodes(t, cfg); len(codes) != 0 {
		t.Fatalf("unexpected warnings: %v", codes)
	}
	opts := cfg["options"].(map[string]any)
	if opts["core.fontSize"] != float64(18) || opts["core.theme.mode"] != "dark" ||
		opts["global.only"] != "gi" || opts["profile.only"] != "p" ||
		opts["auth.secret"] != "PROFILE_SECRET_SENTINEL" {
		t.Fatalf("option precedence mismatch: %v", opts)
	}
	meta := cfg["option_meta"].(map[string]any)
	fontMeta := meta["core.fontSize"].(map[string]any)
	fontLayers := fontMeta["layers"].(map[string]any)
	if fontMeta["source"] != "init" || fontMeta["shadowed"] != true ||
		fontLayers["global"] != float64(14) || fontLayers["global_init"] != float64(16) ||
		fontLayers["init"] != float64(18) {
		t.Fatalf("font precedence metadata mismatch: %v", fontMeta)
	}
	themeMeta := meta["core.theme.mode"].(map[string]any)
	themeLayers := themeMeta["layers"].(map[string]any)
	if themeMeta["source"] != "global_init" || themeMeta["shadowed"] != true ||
		themeLayers["global"] != "light" || themeLayers["global_init"] != "dark" {
		t.Fatalf("theme metadata mismatch: %v", themeMeta)
	}
	secretMeta := meta["auth.secret"].(map[string]any)
	secretLayers := secretMeta["layers"].(map[string]any)
	if secretMeta["source"] != "init" || secretMeta["sensitive"] != true ||
		secretLayers["global_init"] != true || secretLayers["init"] != true {
		t.Fatalf("secret metadata mismatch: %v", secretMeta)
	}
	secretJSON, _ := json.Marshal(secretMeta)
	if strings.Contains(string(secretJSON), "SECRET_SENTINEL") {
		t.Fatalf("sensitive value leaked in option_meta: %s", secretJSON)
	}
	// Commands/bindings/places merge by name/key with profile override; roots
	// are a sorted union.
	commands := cfg["commands"].([]any)
	commandPaths := map[string]string{}
	for _, item := range commands {
		obj := item.(map[string]any)
		commandPaths[obj["name"].(string)] = obj["path"].(string)
	}
	if len(commandPaths) != 2 || commandPaths["shared"] != e.work3 || commandPaths["globalcmd"] != e.work {
		t.Fatalf("command merge mismatch: %v", commandPaths)
	}
	bindings := cfg["bindings"].([]any)
	bindingCommands := map[string]string{}
	bindingSurfaces := map[string][]any{}
	for _, item := range bindings {
		obj := item.(map[string]any)
		bindingCommands[obj["key"].(string)] = obj["command"].(string)
		if surfaces, ok := obj["surfaces"].([]any); ok {
			bindingSurfaces[obj["key"].(string)] = surfaces
		}
	}
	if len(bindingCommands) != 4 || bindingCommands["C-g s"] != "save2" ||
		bindingCommands["C-g x"] != "globalcmd" || bindingCommands["C-g y"] != "profilecmd" ||
		bindingCommands["q"] != "quit" {
		t.Fatalf("binding merge mismatch: %v", bindingCommands)
	}
	if surfaces := bindingSurfaces["q"]; len(surfaces) != 1 || surfaces[0] != "processes" {
		t.Fatalf("scoped binding surfaces mismatch: %v", bindingSurfaces)
	}
	if _, present := bindingSurfaces["C-g s"]; present {
		t.Fatalf("unscoped binding surfaces present: %v", bindingSurfaces)
	}
	places := cfg["places"].([]any)
	placePaths := map[string]string{}
	for _, item := range places {
		obj := item.(map[string]any)
		placePaths[obj["name"].(string)] = obj["path"].(string)
	}
	if len(placePaths) != 2 || placePaths["Shared"] != e.work3 || placePaths["GlobalPlace"] != e.work {
		t.Fatalf("place merge mismatch: %v", placePaths)
	}
	roots := cfg["roots"].([]any)
	if len(roots) != 3 || !hasString(roots, e.work) || !hasString(roots, e.work2) || !hasString(roots, e.work3) {
		t.Fatalf("roots union mismatch: %v", roots)
	}

	// Profile store persists only profile init data/options, never global init.
	doc, err := logic.ReadProfileStore(e.prof, "Work")
	if err != nil || doc == nil {
		t.Fatalf("read profile store: %v", err)
	}
	if _, ok := doc.Opt["global.only"]; ok {
		t.Fatalf("global init option persisted into profile opt: %v", doc.Opt["global.only"])
	}
	if _, ok := doc.Opt["core.theme.mode"]; ok {
		t.Fatalf("global init theme persisted into profile opt")
	}
	var rawState map[string]any
	if err := json.Unmarshal(doc.State[ProfileConfigStateKey], &rawState); err != nil {
		t.Fatalf("parse persisted state: %v", err)
	}
	if cmds := rawState["commands"].([]any); len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "shared" ||
		cmds[0].(map[string]any)["path"] != e.work3 {
		t.Fatalf("persisted state included global init commands: %v", rawState)
	}
	if bindings := rawState["bindings"].([]any); len(bindings) != 3 {
		t.Fatalf("persisted state included global init bindings: %v", rawState)
	} else {
		foundScoped := false
		for _, item := range bindings {
			obj := item.(map[string]any)
			if obj["key"] == "q" && obj["command"] == "quit" {
				if surfaces, ok := obj["surfaces"].([]any); ok && len(surfaces) == 1 && surfaces[0] == "processes" {
					foundScoped = true
				}
			}
		}
		if !foundScoped {
			t.Fatalf("persisted scoped binding surfaces missing: %v", bindings)
		}
	}
	if roots := rawState["roots"].([]any); len(roots) != 2 || !hasString(roots, e.work) || !hasString(roots, e.work3) {
		t.Fatalf("persisted state included global init roots: %v", rawState)
	}

	// Repeating with unchanged inputs must not write the profile store.
	storePath := filepath.Join(e.prof, ProfileDBFile)
	beforeBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeStat, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	cfg2, _, _ := e.prepare(t)
	afterBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	afterStat, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) || !beforeStat.ModTime().Equal(afterStat.ModTime()) {
		t.Fatalf("steady-state launch wrote profile store (mtime %v -> %v)", beforeStat.ModTime(), afterStat.ModTime())
	}
	if cfg2["option_meta"].(map[string]any)["core.fontSize"].(map[string]any)["source"] != "init" {
		t.Fatalf("config differs on steady-state launch: %v", cfg2["options"])
	}

	// Changing global init recomputes runtime config without touching profile store.
	e.writeGlobalInit(t, map[string]any{
		"schema": "trich-init-input/v1",
		"options": map[string]any{
			"core.fontSize": 16, "core.theme.mode": "light",
			"auth.secret": "GI_SECRET_2", "global.only": "gi2",
		},
		"commands": []any{
			map[string]any{"name": "shared", "path": e.work},
			map[string]any{"name": "globalcmd", "path": e.work},
		},
		"bindings": []any{
			map[string]any{"key": "C-g x", "command": "globalcmd"},
		},
		"places": []any{
			map[string]any{"name": "Shared", "path": e.work},
		},
		"roots": []any{e.work, e.work2},
	})
	cfg3, stderr3, _ := e.prepare(t)
	if strings.Contains(stderr3, GlobalInitWarningCode) {
		t.Fatalf("unexpected warning after global change: %s", stderr3)
	}
	opts3 := cfg3["options"].(map[string]any)
	if opts3["core.fontSize"] != float64(18) || opts3["core.theme.mode"] != "light" || opts3["global.only"] != "gi2" {
		t.Fatalf("global init change not recomputed: %v", opts3)
	}
	cmd3 := cfg3["commands"].([]any)
	foundGlobal := false
	for _, item := range cmd3 {
		obj := item.(map[string]any)
		if obj["name"] == "globalcmd" && obj["path"] == e.work {
			foundGlobal = true
		}
	}
	if !foundGlobal {
		t.Fatalf("global init command missing after change: %v", cmd3)
	}
	afterChangeBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	afterChangeStat, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeBytes, afterChangeBytes) || !beforeStat.ModTime().Equal(afterChangeStat.ModTime()) {
		t.Fatalf("global init change wrote profile store")
	}
}

func TestMissingProfileInitIgnoresPersistedStateKeepsOptions(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	store, err := logic.EnsureProfileStore(e.prof, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("profile.only", "p"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("core.fontSize", 19); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMany(logic.StoreManyChanges{State: []logic.StoreChange{{
		Key: ProfileConfigStateKey,
		Value: map[string]any{
			"commands": []any{map[string]any{
				"name": "code question", "kind": "go",
				"description": "Open :tmp/question", "path": ":tmp/question",
				"resolved_path": e.work2, "place": false,
			}},
			"bindings": []any{map[string]any{"key": "A-g q", "command": "code question"}},
			"places":   []any{map[string]any{"name": "old", "path": e.work2, "resolved_path": e.work2}},
			"roots":    []any{e.work2},
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	storePath := filepath.Join(e.prof, ProfileDBFile)
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}

	cfg, _, _ := e.prepare(t)
	if codes := globalInitWarningCodes(t, cfg); len(codes) != 1 || codes[0] != "init_missing" {
		t.Fatalf("warnings mismatch: %v", codes)
	}
	opts := cfg["options"].(map[string]any)
	if opts["profile.only"] != "p" || opts["core.fontSize"] != float64(19) {
		t.Fatalf("persisted profile options lost: %v", opts)
	}
	for _, field := range []string{"commands", "bindings", "places", "roots"} {
		if arr, ok := cfg[field].([]any); !ok || len(arr) != 0 {
			t.Fatalf("stale persisted init %s reused: %v", field, cfg[field])
		}
	}
	after, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("missing profile init modified profile store")
	}
}

func TestProfileInitChangeReplacesStateAndOptions(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	initPath := filepath.Join(e.prof, DeclarativeInitFile)
	write := func(raw map[string]any) {
		t.Helper()
		data, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		globalInitTestWrite(t, initPath, string(data)+"\n", 0o600)
	}
	write(map[string]any{
		"schema":  "trich-init-input/v1",
		"options": map[string]any{"core.fontSize": 17},
		"commands": []any{
			map[string]any{"name": "code question", "path": e.work2},
		},
		"bindings": []any{map[string]any{"key": "A-g q", "command": "code question"}},
		"roots":    []any{e.work2},
	})
	cfg, _, _ := e.prepare(t)
	if opts := cfg["options"].(map[string]any); opts["core.fontSize"] != float64(17) {
		t.Fatalf("first init option mismatch: %v", opts)
	}
	if cmds := cfg["commands"].([]any); len(cmds) != 1 ||
		cmds[0].(map[string]any)["name"] != "code question" {
		t.Fatalf("first init commands mismatch: %v", cmds)
	}

	write(map[string]any{
		"schema":  "trich-init-input/v1",
		"options": map[string]any{"core.fontSize": 19},
		"commands": []any{
			map[string]any{"name": "go work", "path": e.work3},
		},
		"bindings": []any{map[string]any{"key": "A-g w", "command": "go work"}},
		"roots":    []any{e.work3},
	})
	cfg2, _, _ := e.prepare(t)
	if opts := cfg2["options"].(map[string]any); opts["core.fontSize"] != float64(19) {
		t.Fatalf("changed init option mismatch: %v", opts)
	}
	cmds := cfg2["commands"].([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "go work" {
		t.Fatalf("changed init commands did not replace old state: %v", cmds)
	}
	if bindings := cfg2["bindings"].([]any); len(bindings) != 1 ||
		bindings[0].(map[string]any)["key"] != "A-g w" {
		t.Fatalf("changed init bindings did not replace old state: %v", bindings)
	}
	doc, err := logic.ReadProfileStore(e.prof, "Work")
	if err != nil || doc == nil {
		t.Fatalf("read profile store: %v", err)
	}
	var stored map[string]any
	if err := json.Unmarshal(doc.State[ProfileConfigStateKey], &stored); err != nil {
		t.Fatalf("parse stored state: %v", err)
	}
	storedCmds := stored["commands"].([]any)
	if len(storedCmds) != 1 || storedCmds[0].(map[string]any)["name"] != "go work" {
		t.Fatalf("stored state not replaced on init change: %v", stored)
	}
}

func TestGlobalInitMissingAndLegacyProfileInheritance(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	e.writeGlobalInit(t, map[string]any{
		"schema": "trich-init-input/v1",
		"options": map[string]any{
			"core.fontSize": 23, "global.only": "gi",
			"code.mounts.extra": []any{
				map[string]any{"path": e.work, "value": 0},
				map[string]any{"path": e.work2, "ro": 1},
			},
		},
		"commands": []any{
			map[string]any{"name": "globalcmd", "path": e.work},
		},
		"bindings": []any{
			map[string]any{"key": "C-g x", "command": "globalcmd"},
		},
		"roots": []any{e.work},
	})
	store, err := logic.EnsureProfileStore(e.prof, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("profile.only", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMany(logic.StoreManyChanges{State: []logic.StoreChange{{
		Key: ProfileConfigStateKey,
		Value: map[string]any{
			"commands": []any{map[string]any{
				"name": "shared", "kind": "go", "key": nil,
				"description": "Open " + e.work2, "path": e.work2,
				"resolved_path": e.work2, "place": false,
			}},
			"bindings": []any{}, "places": []any{}, "roots": []any{e.work2},
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	storePath := filepath.Join(e.prof, ProfileDBFile)
	snapshot := func() ([]byte, time.Time) {
		data, rerr := os.ReadFile(storePath)
		if rerr != nil {
			t.Fatal(rerr)
		}
		st, serr := os.Stat(storePath)
		if serr != nil {
			t.Fatal(serr)
		}
		return data, st.ModTime()
	}
	beforeBytes, beforeTime := snapshot()

	// Missing profile init: global init layers over persisted profile options;
	// stale persisted init state (commands/bindings/places/roots) is ignored.
	cfg, _, lp := e.prepare(t)
	if lp.mounts == nil || len(lp.mounts.entries) != 2 {
		t.Fatalf("global init mounts missing: %+v", lp.mounts)
	}
	if lp.zoom == nil || *lp.zoom != 23 {
		t.Fatalf("global init zoom missing: %v", lp.zoom)
	}
	opts := cfg["options"].(map[string]any)
	if opts["global.only"] != "gi" || opts["profile.only"] != "p" {
		t.Fatalf("missing-init option merge mismatch: %v", opts)
	}
	if codes := globalInitWarningCodes(t, cfg); len(codes) != 1 || codes[0] != "init_missing" {
		t.Fatalf("missing-init warnings mismatch: %v", codes)
	}
	if cmds := cfg["commands"].([]any); len(cmds) != 1 ||
		cmds[0].(map[string]any)["name"] != "globalcmd" {
		t.Fatalf("missing-init command merge mismatch (want global only, stale persisted ignored): %v", cmds)
	}
	if roots := cfg["roots"].([]any); len(roots) != 1 || !hasString(roots, e.work) {
		t.Fatalf("missing-init root merge mismatch (want global only, stale persisted ignored): %v", roots)
	}
	afterBytes, afterTime := snapshot()
	if !bytes.Equal(beforeBytes, afterBytes) || !beforeTime.Equal(afterTime) {
		t.Fatalf("missing-init global layer wrote profile store")
	}

	// An init.mjs file is ignored completely; behavior stays init_missing.
	time.Sleep(10 * time.Millisecond)
	globalInitTestWrite(t, filepath.Join(e.prof, "init.mjs"), "export function init() {}\n", 0o600)
	cfgIgnored, stderrIgnored, _ := e.prepare(t)
	if strings.Contains(stderrIgnored, "legacy") || strings.Contains(stderrIgnored, "init.mjs") {
		t.Fatalf("init.mjs produced legacy warning: %s", stderrIgnored)
	}
	codes := globalInitWarningCodes(t, cfgIgnored)
	if len(codes) != 1 || codes[0] != "init_missing" {
		t.Fatalf("ignored init.mjs warnings mismatch: %v", codes)
	}
	if optsIgnored := cfgIgnored["options"].(map[string]any); optsIgnored["global.only"] != "gi" ||
		optsIgnored["profile.only"] != "p" {
		t.Fatalf("ignored init.mjs option merge mismatch: %v", optsIgnored)
	}
	if cmds := cfgIgnored["commands"].([]any); len(cmds) != 1 ||
		cmds[0].(map[string]any)["name"] != "globalcmd" {
		t.Fatalf("ignored init.mjs command merge mismatch: %v", cmds)
	}
	afterIgnoredBytes, afterIgnoredTime := snapshot()
	if !bytes.Equal(beforeBytes, afterIgnoredBytes) || !beforeTime.Equal(afterIgnoredTime) {
		t.Fatalf("ignored init.mjs launch wrote profile store")
	}
}

func TestGlobalInitInvalidUnsafeAndAbsent(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	// Absent (no trich dir at all): silent absent.
	res := evaluateGlobalInit("Work", e.env)
	if res.State != "absent" || !res.Safe || res.Present || res.Warning != "" || res.Config != nil {
		t.Fatalf("absent global init mismatch: %+v", res)
	}
	// Empty trich dir: still absent/silent.
	dir := filepath.Join(e.xdg, "trich")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	res = evaluateGlobalInit("Work", e.env)
	if res.State != "absent" || res.Warning != "" {
		t.Fatalf("missing file global init mismatch: %+v", res)
	}
	path := filepath.Join(dir, DeclarativeInitFile)

	cases := []struct {
		name        string
		setup       func(t *testing.T)
		wantState   string
		wantCode    string
		wantPresent bool
		wantSafe    bool
		wantIssue   string
		wantReason  string
	}{
		{
			name: "invalid-json",
			setup: func(t *testing.T) {
				globalInitTestWrite(t, path, "{invalid", 0o600)
			},
			wantState: "invalid", wantCode: "invalid_init_json", wantPresent: true,
			wantSafe: false, wantIssue: "global init config is invalid",
			wantReason: "init file is not valid JSON",
		},
		{
			name: "invalid-schema",
			setup: func(t *testing.T) {
				globalInitTestWrite(t, path, `{"schema":"wrong"}`, 0o600)
			},
			wantState: "invalid", wantCode: "invalid_init_schema", wantPresent: true,
			wantSafe: false, wantIssue: "global init config is invalid",
			wantReason: "init config schema must be trich-init-input/v1",
		},
		{
			name: "unsafe-file-mode",
			setup: func(t *testing.T) {
				globalInitTestWrite(t, path, `{"schema":"trich-init-input/v1"}`, 0o666)
			},
			wantState: "unsafe", wantCode: "", wantPresent: true,
			wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: "global init config mode 666 is group/other writable (expected no group/other write)",
		},
		{
			name: "unsafe-file-directory",
			setup: func(t *testing.T) {
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantCode: "", wantPresent: true,
			wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: "global init config is a directory (expected a regular file)",
		},
		{
			name: "unsafe-dir-mode",
			setup: func(t *testing.T) {
				globalInitTestWrite(t, path, `{"schema":"trich-init-input/v1"}`, 0o600)
				if err := os.Chmod(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantCode: "", wantPresent: true,
			wantSafe: false, wantIssue: "global init directory is unsafe",
			wantReason: "directory " + dir + " mode 755 is accessible to group/other (expected 700)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Reset dir/file state before each case.
			_ = os.RemoveAll(dir)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			tc.setup(t)
			got := evaluateGlobalInit("Work", e.env)
			if got.State != tc.wantState || got.Safe != tc.wantSafe ||
				got.Present != tc.wantPresent || got.Warning != GlobalInitWarningCode ||
				got.Code != tc.wantCode || got.Issue != tc.wantIssue || got.Reason != tc.wantReason {
				t.Fatalf("global init eval mismatch: got=%+v want state=%s code=%q present=%v safe=%v issue=%q reason=%q warning=%s",
					got, tc.wantState, tc.wantCode, tc.wantPresent, tc.wantSafe, tc.wantIssue, tc.wantReason, GlobalInitWarningCode)
			}
		})
	}

	// Invalid global init warns and continues with profile init values.
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, path, `{"schema":"trich-init-input/v1","options":{"auth.secret":"BAD_GI_SECRET",`, 0o600)
	profileInit := `{"schema":"trich-init-input/v1","options":{"core.fontSize":19},"roots":["` + e.work + `"]}`
	globalInitTestWrite(t, filepath.Join(e.prof, DeclarativeInitFile), profileInit, 0o600)
	cfg, stderr, _ := e.prepare(t)
	if !strings.Contains(stderr, "global init config unavailable ("+GlobalInitWarningCode+")") {
		t.Fatalf("missing global init warning in stderr: %s", stderr)
	}
	codes := globalInitWarningCodes(t, cfg)
	if len(codes) != 1 || codes[0] != GlobalInitWarningCode {
		t.Fatalf("config warnings mismatch: %v", codes)
	}
	if opts := cfg["options"].(map[string]any); opts["core.fontSize"] != float64(19) {
		t.Fatalf("profile init lost after invalid global init: %v", opts)
	}
	if roots := cfg["roots"].([]any); len(roots) != 1 || !hasString(roots, e.work) {
		t.Fatalf("profile init state lost after invalid global init: %v", roots)
	}
}

func TestGlobalInitSymlinkValidation(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	dir := filepath.Join(e.xdg, "trich")
	path := filepath.Join(dir, DeclarativeInitFile)
	cases := []struct {
		name      string
		setup     func(t *testing.T, target string)
		wantState string
		wantSafe    bool
		wantIssue   string
		wantMode    string
		wantReason  func(target string) string
	}{
		{
			name: "safe-target",
			setup: func(t *testing.T, target string) {
				globalInitTestWrite(t, target, `{"schema":"trich-init-input/v1","options":{"core.fontSize":21}}`, 0o600)
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "ok", wantSafe: true, wantMode: "600",
		},
		{
			name: "chained-safe-target",
			setup: func(t *testing.T, target string) {
				globalInitTestWrite(t, target, `{"schema":"trich-init-input/v1","options":{"core.fontSize":21}}`, 0o600)
				link := target + ".link"
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(link, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "ok", wantSafe: true, wantMode: "600",
		},
		{
			name: "unsafe-target-mode",
			setup: func(t *testing.T, target string) {
				globalInitTestWrite(t, target, `{"schema":"trich-init-input/v1"}`, 0o666)
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: func(target string) string {
				return "global init config symlink target " + target + " mode 666 is group/other writable (expected no group/other write)"
			},
		},
		{
			name: "target-directory",
			setup: func(t *testing.T, target string) {
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(target, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: func(target string) string {
				return "global init config symlink target " + target + " is a directory (expected a regular file)"
			},
		},
		{
			name: "dangling-symlink",
			setup: func(t *testing.T, target string) {
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: func(target string) string {
				return "global init config symlink target is missing (link -> " + target + ")"
			},
		},
		{
			name: "symlink-loop",
			setup: func(t *testing.T, target string) {
				link := target + ".loop"
				if err := os.Symlink(link, link); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(link, path); err != nil {
					t.Fatal(err)
				}
			},
			wantState: "unsafe", wantSafe: false, wantIssue: "global init config is unsafe",
			wantReason: func(target string) string {
				return "global init config symlink is a loop (link -> " + target + ".loop)"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.RemoveAll(dir)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "target-init.json")
			tc.setup(t, target)
			got := evaluateGlobalInit("Work", e.env)
			wantWarning := ""
			if tc.wantState != "ok" {
				wantWarning = GlobalInitWarningCode
			}
			wantReason := ""
			if tc.wantReason != nil {
				wantReason = tc.wantReason(target)
			}
			if got.State != tc.wantState || got.Safe != tc.wantSafe ||
				!got.Present || got.Warning != wantWarning || got.Issue != tc.wantIssue ||
				got.Reason != wantReason {
				t.Fatalf("global init symlink mismatch: got=%+v want state=%s safe=%v warning=%q issue=%q reason=%q",
					got, tc.wantState, tc.wantSafe, wantWarning, tc.wantIssue, wantReason)
			}
			if tc.wantMode != "" && (got.Mode == nil || *got.Mode != tc.wantMode) {
				t.Fatalf("global init symlink mode = %v, want %s", got.Mode, tc.wantMode)
			}
			if tc.wantState == "ok" {
				if got.Config == nil || got.Config.InitFile != path || len(got.Config.Options) != 1 {
					t.Fatalf("global init symlink config mismatch: %+v", got.Config)
				}
			}
		})
	}
}

func TestGlobalInitInvalidAndUnsafeLaunchExitWithWarning(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	dir := filepath.Join(e.xdg, "trich")
	path := filepath.Join(dir, DeclarativeInitFile)
	envList := []string{
		"HOME=" + e.home,
		"XDG_CONFIG_HOME=" + e.xdg,
		"PATH=" + os.Getenv("PATH"),
	}
	run := func(args ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		rc := Main(append([]string{"trich"}, args...), envList,
			strings.NewReader(""), &stdout, &stderr)
		return rc, stderr.String()
	}

	secret := "BAD_GI_SECRET_SENTINEL"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, path,
		`{"schema":"trich-init-input/v1","options":{"auth.secret":"`+secret+`",`, 0o600)
	runtimeInvalid := filepath.Join(e.base, "rt-invalid")
	rc, stderr := run("--runtime", runtimeInvalid)
	if rc != 2 {
		t.Fatalf("invalid global init launch exit = %d, want 2 (stderr: %s)", rc, stderr)
	}
	for _, needle := range []string{
		"trich: warning: global init config invalid",
		"global_init_invalid",
		"invalid_init_json",
		"reason: init file is not valid JSON",
		path,
	} {
		if !strings.Contains(stderr, needle) {
			t.Fatalf("invalid global init launch warning missing %q: %s", needle, stderr)
		}
	}
	if strings.Contains(stderr, secret) {
		t.Fatalf("invalid global init launch leaked secret: %s", stderr)
	}
	if _, err := os.Stat(runtimeInvalid); !os.IsNotExist(err) {
		t.Fatalf("invalid global init launch created runtime state")
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, path, `{"schema":"trich-init-input/v1"}`, 0o600)
	runtimeUnsafe := filepath.Join(e.base, "rt-unsafe")
	rc, stderr = run("--runtime", runtimeUnsafe)
	if rc != 2 {
		t.Fatalf("unsafe global init dir launch exit = %d, want 2 (stderr: %s)", rc, stderr)
	}
	for _, needle := range []string{
		"trich: warning: global init config unsafe",
		"global_init_invalid",
		"global init directory is unsafe",
		"reason: directory " + dir + " mode 755 is accessible to group/other (expected 700)",
		path,
	} {
		if !strings.Contains(stderr, needle) {
			t.Fatalf("unsafe global init dir launch warning missing %q: %s", needle, stderr)
		}
	}
	if _, err := os.Stat(runtimeUnsafe); !os.IsNotExist(err) {
		t.Fatalf("unsafe global init dir launch created runtime state")
	}
	restartEnv := append(append([]string{}, envList...), InternalRestartEnv+"=1")
	runtimeRestart := filepath.Join(e.base, "rt-internal-restart-unsafe")
	var restartStdout, restartStderr bytes.Buffer
	rc = Main([]string{"trich", "--runtime", runtimeRestart}, restartEnv,
		strings.NewReader(""), &restartStdout, &restartStderr)
	if rc != 2 || !strings.Contains(restartStderr.String(), "global init config unsafe") {
		t.Fatalf("internal restart unsafe global init exit=%d stderr=%s", rc, restartStderr.String())
	}
	if _, err := os.Stat(runtimeRestart); !os.IsNotExist(err) {
		t.Fatalf("internal restart unsafe global init created runtime state")
	}
}

func TestLaunchProfileInitInvalidAndUnsafeExitsWithWarning(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	envList := []string{
		"HOME=" + e.home,
		"XDG_CONFIG_HOME=" + e.xdg,
		"PATH=" + os.Getenv("PATH"),
	}
	run := func(runtime string, extra ...string) (int, string) {
		args := []string{"trich", "--profile", "Work", "--profile-dir", e.prof,
			"--runtime", runtime}
		args = append(args, extra...)
		var stdout, stderr bytes.Buffer
		rc := Main(args, envList, strings.NewReader(""), &stdout, &stderr)
		return rc, stderr.String()
	}
	initPath := filepath.Join(e.prof, DeclarativeInitFile)
	secret := "PROFILE_INIT_SECRET_SENTINEL"
	globalInitTestWrite(t, initPath,
		`{"schema":"trich-init-input/v1","options":{"auth.secret":"`+secret+`",`, 0o600)
	runtimeInvalid := filepath.Join(e.base, "rt-profile-invalid")
	rc, stderr := run(runtimeInvalid)
	if rc != 2 {
		t.Fatalf("invalid profile init launch exit = %d, want 2 (stderr: %s)", rc, stderr)
	}
	for _, needle := range []string{
		"trich: warning: profile init error",
		"invalid_init_json",
		"init file is not valid JSON",
		initPath,
	} {
		if !strings.Contains(stderr, needle) {
			t.Fatalf("invalid profile init launch warning missing %q: %s", needle, stderr)
		}
	}
	if strings.Contains(stderr, secret) {
		t.Fatalf("invalid profile init launch leaked secret: %s", stderr)
	}
	if _, err := os.Stat(runtimeInvalid); !os.IsNotExist(err) {
		t.Fatalf("invalid profile init launch created runtime state")
	}

	if err := os.Remove(initPath); err != nil {
		t.Fatal(err)
	}
	linkTarget := filepath.Join(e.base, "profile-init-target.json")
	globalInitTestWrite(t, linkTarget, `{"schema":"trich-init-input/v1"}`, 0o600)
	if err := os.Symlink(linkTarget, initPath); err != nil {
		t.Fatal(err)
	}
	runtimeSymlink := filepath.Join(e.base, "rt-profile-symlink")
	rc, stderr = run(runtimeSymlink)
	if rc != 2 {
		t.Fatalf("symlink profile init launch exit = %d, want 2 (stderr: %s)", rc, stderr)
	}
	for _, needle := range []string{
		"trich: warning: profile init error",
		"init_symlink",
		initPath,
	} {
		if !strings.Contains(stderr, needle) {
			t.Fatalf("symlink profile init launch warning missing %q: %s", needle, stderr)
		}
	}
	if _, err := os.Stat(runtimeSymlink); !os.IsNotExist(err) {
		t.Fatalf("symlink profile init launch created runtime state")
	}

	if err := os.Remove(initPath); err != nil {
		t.Fatal(err)
	}
	globalInitTestWrite(t, initPath, `{"schema":"trich-init-input/v1"}`, 0o600)
	if err := os.Chmod(e.prof, 0o775); err != nil {
		t.Fatal(err)
	}
	runtimeUnsafe := filepath.Join(e.base, "rt-profile-dir-unsafe")
	rc, stderr = run(runtimeUnsafe)
	if rc != 2 {
		t.Fatalf("unsafe profile dir launch exit = %d, want 2 (stderr: %s)", rc, stderr)
	}
	for _, needle := range []string{
		"trich: warning: profile init error",
		"invalid_profile_dir",
		"profile directory is group/other writable",
		initPath,
	} {
		if !strings.Contains(stderr, needle) {
			t.Fatalf("unsafe profile dir launch warning missing %q: %s", needle, stderr)
		}
	}
	if _, err := os.Stat(runtimeUnsafe); !os.IsNotExist(err) {
		t.Fatalf("unsafe profile dir launch created runtime state")
	}
}

func TestGlobalInitBridgeInheritedValuesNotPersisted(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	e.writeGlobalInit(t, map[string]any{
		"schema":  "trich-init-input/v1",
		"options": map[string]any{"core.theme.mode": "dark", "core.fontSize": 24},
	})
	cfg := e.config()
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatalf("loadLaunchProfileState: %v", err)
	}
	if !bridgeValueInheritsGlobal(lp, "core.theme.mode", "dark") ||
		!bridgeValueInheritsGlobal(lp, "core.fontSize", 24) ||
		bridgeValueInheritsGlobal(lp, "core.theme.mode", "light") {
		t.Fatalf("global_init inherited-value detection failed")
	}
	saveProfileWindowState(cfg, &bridgeState{
		width: 640, height: 480, sizePx: 24, hasSize: true,
		theme: "dark", hasTheme: true,
	}, lp, &stderr)
	doc, err := logic.ReadProfileStore(e.prof, "Work")
	if err != nil || doc == nil {
		t.Fatalf("read profile store: %v", err)
	}
	if _, ok := doc.Opt["core.theme.mode"]; ok {
		t.Fatalf("unchanged global_init theme persisted to profile opt")
	}
	if _, ok := doc.Opt["core.fontSize"]; ok {
		t.Fatalf("unchanged global_init fontSize persisted to profile opt")
	}
}

func TestGlobalInitMountsZoomDiagnosticsAndRedaction(t *testing.T) {
	e := setupGlobalInitTestEnv(t)
	e.writeGlobalInit(t, map[string]any{
		"schema": "trich-init-input/v1",
		"options": map[string]any{
			"core.fontSize": 23,
			"auth.secret":   "GI_DIAG_SECRET_SENTINEL",
			"code.mounts.extra": []any{
				map[string]any{"path": e.work, "value": 0},
				map[string]any{"path": e.work2, "ro": 1},
			},
		},
		"commands": []any{
			map[string]any{"name": "globalcmd", "path": e.work},
		},
		"bindings": []any{
			map[string]any{"key": "C-g x", "command": "globalcmd"},
		},
		"roots": []any{e.work},
	})
	cfg := e.config()
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatalf("loadLaunchProfileState: %v", err)
	}
	if lp.zoom == nil || *lp.zoom != 23 {
		t.Fatalf("global init zoom not applied: %v", lp.zoom)
	}
	if lp.mounts == nil || len(lp.mounts.entries) != 2 {
		t.Fatalf("global init mounts not applied: %+v", lp.mounts)
	}
	diag := buildProfileDiagnostics(cfg, &stderr)
	if diag.Summary.GlobalInit.State != "ok" || !diag.Summary.GlobalInit.Present ||
		!diag.Summary.GlobalInit.Safe || diag.Summary.GlobalInit.Counts.Options != 3 ||
		diag.Summary.GlobalInit.Counts.Commands != 1 ||
		diag.Summary.GlobalInit.Counts.Bindings != 1 ||
		diag.Summary.GlobalInit.Counts.Roots != 1 {
		t.Fatalf("global init diagnostics mismatch: %+v", diag.Summary.GlobalInit)
	}
	if diag.Summary.Effective.Options < 3 || diag.Summary.Effective.Commands != 1 ||
		diag.Summary.Effective.Bindings != 1 || diag.Summary.Effective.Roots != 1 {
		t.Fatalf("effective diagnostics missing global init: %+v", diag.Summary.Effective)
	}
	if diag.Summary.Mounts.State != "ok" || diag.Summary.Mounts.Count != 2 ||
		diag.Summary.Mounts.Valid != 2 || diag.Summary.Mounts.Disabled != 1 ||
		diag.Summary.Mounts.ReadOnly != 1 {
		t.Fatalf("mount diagnostics missing global init: %+v", diag.Summary.Mounts)
	}
	human := profileStatusSummaryText(diag.Summary)
	if !strings.Contains(human, "global-init=ok(present=1,safe=1,options=3,commands=1,bindings=1,places=0,roots=1,warnings=0)") {
		t.Fatalf("status summary missing global init: %s", human)
	}
	diagJSON, err := json.Marshal(diag.Summary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(diagJSON), "GI_DIAG_SECRET_SENTINEL") {
		t.Fatalf("diagnostics leaked sensitive global init value")
	}

	// Invalid global init shows warning/code and continues as no global layer.
	globalInitTestWrite(t, filepath.Join(e.xdg, "trich", DeclarativeInitFile), "{bad", 0o600)
	cfgBad := e.config()
	diagBad := buildProfileDiagnostics(cfgBad, &stderr)
	if diagBad.Summary.GlobalInit.State != "invalid" || !diagBad.Summary.GlobalInit.Present ||
		diagBad.Summary.GlobalInit.Safe || diagBad.Summary.GlobalInit.Code != "invalid_init_json" ||
		diagBad.Summary.GlobalInit.Warning != GlobalInitWarningCode ||
		diagBad.Summary.GlobalInit.Reason != "init file is not valid JSON" ||
		len(diagBad.Summary.GlobalInit.Warnings) != 1 ||
		diagBad.Summary.GlobalInit.Warnings[0] != GlobalInitWarningCode {
		t.Fatalf("invalid global init diagnostics mismatch: %+v", diagBad.Summary.GlobalInit)
	}
	humanBad := profileStatusSummaryText(diagBad.Summary)
	if !strings.Contains(humanBad, "global-init=invalid(present=1,safe=0,options=0,") {
		t.Fatalf("invalid global init status summary mismatch: %s", humanBad)
	}
	if diagBad.Summary.Health != "warn" {
		t.Fatalf("invalid global init health = %s, want warn", diagBad.Summary.Health)
	}
}
