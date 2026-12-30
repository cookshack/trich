package launcher

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	logic "trich"
)

// profile-config lives in package launcher so it can reuse the exact
// trich-init-input parser/global init evaluator already used by the Go
// launcher (init_config.go) and keep Node fallback-free startup for the
// trich-profile-config CLI.

type profileConfigCLIError struct {
	code    string
	message string
	exit    int
}

func (e *profileConfigCLIError) Error() string { return e.message }

func newProfileConfigCLIError(code, message string, exit int) error {
	return &profileConfigCLIError{code: code, message: message, exit: exit}
}

func profileConfigEnvMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			out[entry[:i]] = entry[i+1:]
		}
	}
	return out
}

func profileConfigContainsCode(codes []string, wanted string) bool {
	for _, code := range codes {
		if code == wanted {
			return true
		}
	}
	return false
}

func resolveProfileDirCLI(profile string, profileDirOpt *string, env map[string]string) (string, error) {
	if err := validateInitProfileName(profile); err != nil {
		return "", err
	}
	if profileDirOpt != nil {
		dir := *profileDirOpt
		if dir == "" || hasControl(dir) {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		return abs, nil
	}
	if dir := env["TRICH_NATIVE_PROFILE_DIR"]; dir != "" {
		if hasControl(dir) {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
		}
		return abs, nil
	}
	defaultDir := filepath.Join(configHomeDir(env), "trich", "profile", profile)
	if hasControl(defaultDir) {
		return "", newInitError("invalid_profile_dir", "invalid profile directory", 2)
	}
	return defaultDir, nil
}

func wrapProfileConfigStoreError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*initError); ok {
		return err
	}
	if _, ok := err.(*profileConfigCLIError); ok {
		return err
	}
	return newProfileConfigCLIError("profile_error", err.Error(), 1)
}

func hasPersistedStoreCLI(dir string) bool {
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false
		}
		return true
	}
	if !fi.IsDir() {
		return true
	}
	for _, name := range []string{logic.ProfileStoreProfileFilename, logic.LegacyProfileDBFilename} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		} else if !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

func readPersistedOptionsCLI(profile, dir string) (map[string]any, error) {
	if !hasPersistedStoreCLI(dir) {
		return map[string]any{}, nil
	}
	doc, err := logic.ReadProfileStore(dir, profile)
	if err != nil {
		return nil, wrapProfileConfigStoreError(err)
	}
	if doc == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, len(doc.Opt))
	for key, raw := range doc.Opt {
		value, derr := decodeJSONValue(raw)
		if derr != nil {
			return nil, wrapProfileConfigStoreError(errStoreInvalidCLI())
		}
		out[key] = value
	}
	return out, nil
}

func errStoreInvalidCLI() error {
	return fmt.Errorf("profile store is corrupt or invalid")
}

func resolveGlobalLayerCLI(env map[string]string) (map[string]any, string) {
	res := readGlobalState(env, true)
	if res == nil {
		return map[string]any{}, GlobalWarningCode
	}
	if res.State == "ok" {
		opts := res.Options
		if opts == nil {
			opts = map[string]any{}
		}
		return opts, ""
	}
	if res.State == "absent" {
		return map[string]any{}, ""
	}
	warning := GlobalWarningCode
	if res.Warning != nil && *res.Warning != "" {
		warning = *res.Warning
	}
	return map[string]any{}, warning
}

func buildProfileConfigCLI(profile, initFile string, merged *logic.MergeOptionResult, state map[string]any, warnings []string) map[string]any {
	warningCodes := sortedDedup(warnings)
	warningList := make([]any, 0, len(warningCodes))
	for _, code := range warningCodes {
		warningList = append(warningList, map[string]any{"code": code})
	}
	meta := logic.LauncherSanitizeOptionMeta(merged.OptionMeta, merged.Options)
	commands, _ := state["commands"]
	bindings, _ := state["bindings"]
	places, _ := state["places"]
	roots, _ := state["roots"]
	return map[string]any{
		"schema":      InitSchema,
		"profile":     profile,
		"init_file":   initFile,
		"options":     merged.Options,
		"option_meta": meta,
		"commands":    commands,
		"bindings":    bindings,
		"places":      places,
		"roots":       roots,
		"warnings":    warningList,
	}
}

func loadProfileConfigCLI(profile string, profileDirOpt *string, shouldWrite bool, env map[string]string) (map[string]any, error) {
	if err := validateInitProfileName(profile); err != nil {
		return nil, err
	}
	dir, err := resolveProfileDirCLI(profile, profileDirOpt, env)
	if err != nil {
		return nil, err
	}
	evaluated, err := evaluateProfileInit(profile, dir, userHome(env))
	if err != nil {
		return nil, err
	}
	initMissing := profileConfigContainsCode(evaluated.Result.Warnings, "init_missing")
	globalLayer, globalWarning := resolveGlobalLayerCLI(env)
	globalInit := evaluateGlobalInit(profile, env)
	var globalInitConfig *initConfig
	if globalInit.State == "ok" && globalInit.Config != nil {
		globalInitConfig = globalInit.Config
	}
	globalInitOptions := map[string]any{}
	if globalInitConfig != nil && globalInitConfig.Options != nil {
		globalInitOptions = globalInitConfig.Options
	}
	globalInitWarnings := []string{}
	if globalInitConfig != nil {
		globalInitWarnings = append(globalInitWarnings, globalInitConfig.Warnings...)
	}
	if globalInit.Warning != "" {
		globalInitWarnings = append(globalInitWarnings, globalInit.Warning)
	}
	baseWarnings := append([]string{}, evaluated.Result.Warnings...)
	baseWarnings = append(baseWarnings, globalInitWarnings...)
	if globalWarning != "" {
		baseWarnings = append(baseWarnings, globalWarning)
	}

	if !shouldWrite {
		persistedOptions, perr := readPersistedOptionsCLI(profile, dir)
		if perr != nil {
			return nil, perr
		}
		initLayer := map[string]any{}
		if !initMissing {
			initLayer = evaluated.Result.Options
		}
		merged := logic.MergeOptionLayersWithGlobalInit(globalLayer, globalInitOptions, persistedOptions, initLayer)
		allWarnings := append(baseWarnings, merged.Warnings...)
		profileState := emptyStateCounts()
		if !initMissing {
			profileState = initStateFromConfig(evaluated.Result)
		}
		state := mergeInitState(globalInitConfig, profileState)
		return buildProfileConfigCLI(profile, evaluated.Result.InitFile, merged, state, allWarnings), nil
	}

	store, serr := logic.EnsureProfileStore(dir, profile)
	if serr != nil {
		return nil, wrapProfileConfigStoreError(serr)
	}
	defer store.Close()
	if initMissing {
		persistedOptions, lerr := store.ListOpt()
		if lerr != nil {
			return nil, wrapProfileConfigStoreError(lerr)
		}
		merged := logic.MergeOptionLayersWithGlobalInit(globalLayer, globalInitOptions, persistedOptions, nil)
		allWarnings := append(baseWarnings, merged.Warnings...)
		state := mergeInitState(globalInitConfig, emptyStateCounts())
		return buildProfileConfigCLI(profile, evaluated.Result.InitFile, merged, state, allWarnings), nil
	}
	persistedOptions, lerr := store.ListOpt()
	if lerr != nil {
		return nil, wrapProfileConfigStoreError(lerr)
	}
	merged := logic.MergeOptionLayersWithGlobalInit(globalLayer, globalInitOptions, persistedOptions, evaluated.Result.Options)
	allWarnings := append(baseWarnings, merged.Warnings...)
	validInitOptions := merged.Layers["init"]
	if validInitOptions == nil {
		validInitOptions = map[string]any{}
	}
	initKeys := make([]string, 0, len(validInitOptions))
	for key := range validInitOptions {
		initKeys = append(initKeys, key)
	}
	sort.Strings(initKeys)
	optionChanges := []logic.StoreChange{}
	for _, key := range initKeys {
		value := validInitOptions[key]
		if existing, ok := persistedOptions[key]; ok && stableStringify(existing) == stableStringify(value) {
			continue
		}
		optionChanges = append(optionChanges, logic.StoreChange{Key: key, Value: value})
	}
	profileState := initStateFromConfig(evaluated.Result)
	persistedState, stateFound, gerr := store.GetState(ProfileConfigStateKey)
	if gerr != nil {
		return nil, wrapProfileConfigStoreError(gerr)
	}
	stateChanged := !stateFound || stableStringify(persistedState) != stableStringify(profileState)
	stateChanges := []logic.StoreChange{}
	if stateChanged {
		stateChanges = append(stateChanges, logic.StoreChange{Key: ProfileConfigStateKey, Value: profileState})
	}
	if len(optionChanges) > 0 || len(stateChanges) > 0 {
		if _, merr := store.SetMany(logic.StoreManyChanges{Opt: optionChanges, State: stateChanges}); merr != nil {
			return nil, wrapProfileConfigStoreError(merr)
		}
	}
	state := mergeInitState(globalInitConfig, profileState)
	return buildProfileConfigCLI(profile, evaluated.Result.InitFile, merged, state, allWarnings), nil
}

func profileConfigUsageText() string {
	return strings.Join([]string{
		"usage: trich-profile-config [options]",
		"",
		"Load optional <profile-dir>/init.json (schema trich-init-input/v1, no JS",
		"evaluation), merge it into the profile JSON store, and print the effective",
		"trich-init/v1 config as JSON.",
		"Stable JSON schema: " + InitSchema,
		"",
		"options:",
		"  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)",
		"  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)",
		"  --json              print stable JSON on stdout (default output is already JSON)",
		"  --no-write, --check validate/load without writing to the profile store",
		"  --write             persist init config into the profile JSON store (default)",
		"  -h, --help          show this help",
		"",
		"paths:",
		"  default profile dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>",
		"  env: TRICH_NATIVE_PROFILE_DIR overrides the profile dir; CLI --profile-dir wins",
		"  profile store: <profile-dir>/profile.json (created via trich-profile store rules)",
		"  global store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json",
		"                (optional read-only layer; never created by this loader)",
		"  global init: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json",
		"               (optional declarative config for every profile; read-only,",
		"                never persisted into the profile store; absent is silent)",
		"  init file: <profile-dir>/init.json; must be regular, non-symlink,",
		"             current-user owned, not group/other writable",
		"  invalid declarative config never falls back",
		"  missing init: not an error; reload persisted profile options with warning",
		"             init_missing; stale persisted init state (commands/bindings/places/",
		"             roots) is ignored",
		"  invalid/unsafe/corrupt global store: generic warning global_store_invalid and",
		"             acts as no global layer (absent global needs no warning)",
		"  invalid/unsafe global init: generic warning global_init_invalid and acts as",
		"             no global init layer (unsafe dir/file or symlink target, wrong",
		"             owner/mode, or invalid declarative content; absent global init",
		"             needs no warning); warnings include a specific secret-free reason",
		"             (mode, owner, symlink target, parse error) and doctor JSON has reason",
		"  global init security: parent dir must be current-user owned, non-symlink,",
		"             not group/other accessible (0700); init.json may be a regular file",
		"             or symlink whose resolved target is regular, current-user owned,",
		"             not group/other writable",
		"",
		"storage keys (profile.json, schema " + logic.ProfileStoreSchema + "):",
		"  opt table: each config.options key is stored directly in the opt map, e.g.",
		"             opt[\"core.fontSize\"], opt[\"code.mounts.extra\"] (JSON value; init",
		"             values written to profile)",
		"  option_meta: additive sorted per-option metadata (type/default/dynamic/source/",
		"             shadowed/sensitive/layers/enum/min/max) for the host Options overlay;",
		"             static defaults merge into options, dynamic defaults are metadata-only;",
		"             sensitive layer values are redacted to presence markers",
		"  global opt table: same flat opt map, scope=global, owned 0700/0600;",
		"             global values are merged read-only and never copied into profile store",
		"  state table: key \"" + ProfileConfigStateKey + "\" stores JSON",
		"               {\"bindings\":[...],\"commands\":[...],\"places\":[...],\"roots\":[...]}",
		"  merge/override: precedence defaults < global opt < global init < profile opt",
		"                  < profile init options; profile wins over global/global init per",
		"                  key; profile init options overwrite all lower layers",
		"                  (profile init values persist to profile opt in one batched transaction/atomic update with",
		"                  profile-config state; global init",
		"                  options/state are recomputed each launch and never persisted;",
		"                  unchanged launches write nothing); unrelated",
		"                  persisted opt keys stay; deleting a profile key falls back to global init then global;",
		"                  commands/bindings/places merge global init base with profile init",
		"                  overrides by name/key (bindings may carry optional surfaces);",
		"                  roots are a sorted union; without profile init, only global",
		"                  init state applies (persisted profile state is ignored); warnings are the current",
		"                  evaluation warnings (plus init_missing /",
		"                  global_store_invalid / global_init_invalid / option_value_invalid",
		"                  for invalid known layer values; values are never printed)",
		"",
		"errors:",
		"  JSON error on stderr: {\"schema\":\"" + InitSchema + "\",\"error\":{\"code\":\"...\",\"message\":\"...\"}}",
		"  exit: 0 ok/warnings, 1 init load/runtime or store error, 2 invalid args/profile/validation",
		"",
	}, "\n")
}

type profileConfigCLIOpts struct {
	profile    string
	profileDir *string
	write      bool
	json       bool
	help       bool
}

func parseProfileConfigCLI(argv []string) (profileConfigCLIOpts, []string, error) {
	opts := profileConfigCLIOpts{profile: ProfileDefault, write: true, json: true}
	positional := []string{}
	endOptions := false
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if !endOptions && arg == "--" {
			endOptions = true
			continue
		}
		if endOptions || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		if arg == "--json" {
			opts.json = true
			continue
		}
		if arg == "--no-write" || arg == "--check" {
			opts.write = false
			continue
		}
		if arg == "--write" {
			opts.write = true
			continue
		}
		if arg == "--help" || arg == "-h" {
			opts.help = true
			continue
		}
		optionValue := func(name string) (string, bool, error) {
			if arg == name {
				if i+1 >= len(argv) {
					return "", false, newProfileConfigCLIError("invalid_arguments", "missing value for "+name, 2)
				}
				i++
				return argv[i], true, nil
			}
			if strings.HasPrefix(arg, name+"=") {
				return arg[len(name)+1:], true, nil
			}
			return "", false, nil
		}
		if value, ok, err := optionValue("--profile"); err != nil {
			return opts, positional, err
		} else if ok {
			opts.profile = value
			continue
		}
		if value, ok, err := optionValue("--profile-dir"); err != nil {
			return opts, positional, err
		} else if ok {
			dir := value
			opts.profileDir = &dir
			continue
		}
		return opts, positional, newProfileConfigCLIError("invalid_arguments", "unknown option", 2)
	}
	return opts, positional, nil
}

func writeProfileConfigError(stderr io.Writer, code, message string) {
	payload := map[string]any{
		"schema": InitSchema,
		"error":  map[string]any{"code": code, "message": message},
	}
	io.WriteString(stderr, stableStringify(payload)+"\n")
}

// ProfileConfigMain is the Go entry point for bin/trich-profile-config.
func ProfileConfigMain(argv []string, envList []string, stdout, stderr io.Writer) int {
	opts, positional, err := parseProfileConfigCLI(argv)
	if err != nil {
		return profileConfigFail(stderr, err)
	}
	if opts.help || (len(positional) == 1 && positional[0] == "help") {
		io.WriteString(stdout, profileConfigUsageText())
		return 0
	}
	if len(positional) > 0 {
		return profileConfigFail(stderr, newProfileConfigCLIError("invalid_arguments", "unexpected argument", 2))
	}
	env := profileConfigEnvMap(envList)
	config, lerr := loadProfileConfigCLI(opts.profile, opts.profileDir, opts.write, env)
	if lerr != nil {
		return profileConfigFail(stderr, lerr)
	}
	io.WriteString(stdout, stableStringify(config)+"\n")
	return 0
}

func profileConfigFail(stderr io.Writer, err error) int {
	var code, message string
	exit := 1
	switch e := err.(type) {
	case *initError:
		code, message = e.Code, e.Message
		if e.ExitCode != 0 {
			exit = e.ExitCode
		}
	case *profileConfigCLIError:
		code, message = e.code, e.message
		if e.exit != 0 {
			exit = e.exit
		}
	default:
		code, message = "runtime_error", "runtime error"
		exit = 1
	}
	writeProfileConfigError(stderr, code, message)
	return exit
}
