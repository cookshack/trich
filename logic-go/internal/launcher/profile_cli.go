package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	logic "trich"
)

// Go implementation of bin/trich-profile.mjs. The wrapper bin/trich-profile
// execs the Go binary built from cmd/trich-profile; legacy SQLite migration is
// native Go (cgo libsqlite3 via the logic migration package), with no Node
// invocation.

type profileCLIError struct {
	message string
	code    int
}

func (e *profileCLIError) Error() string { return e.message }

func profileErr(message string, code int) error {
	return &profileCLIError{message: message, code: code}
}

func wrapProfileCLIError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*profileCLIError); ok {
		return err
	}
	return &profileCLIError{message: err.Error(), code: 1}
}

func profileEnvMapCLI(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			out[entry[:i]] = entry[i+1:]
		}
	}
	return out
}

func configHomeCLI(env map[string]string) string {
	return configHomeDir(env)
}

func profileRootCLI(env map[string]string) string {
	return filepath.Join(configHomeCLI(env), "trich", "profile")
}

func globalPathCLI(env map[string]string) string {
	return globalStorePath(env)
}

func validateProfileNameCLI(name string) error {
	if !profileNamePattern.MatchString(name) {
		return profileErr("invalid profile name (expected ^[A-Z][a-z]+$)", 2)
	}
	return nil
}

func resolveStoreProfileDirCLI(name string, dirOpt *string, env map[string]string) (string, error) {
	if err := validateProfileNameCLI(name); err != nil {
		return "", err
	}
	dir := ""
	explicit := false
	if dirOpt != nil {
		dir = *dirOpt
		explicit = true
	} else if envDir := env["TRICH_NATIVE_PROFILE_DIR"]; envDir != "" {
		dir = envDir
		explicit = true
	}
	if !explicit {
		return filepath.Join(profileRootCLI(env), name), nil
	}
	if dir == "" || strings.ContainsRune(dir, '\x00') {
		return "", profileErr("invalid profile directory", 2)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", profileErr("invalid profile directory", 2)
	}
	return abs, nil
}

func absCleanCLI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

type profileCLIOpts struct {
	profile         string
	profileExplicit bool
	profileDir      *string
	global          bool
	json            bool
	stringMode      bool
	help            bool
	yes             bool
	root            bool
	width           *int64
	height          *int64
	maximized       *bool
	fullscreen      *bool
}

func parsePositiveFlagCLI(raw, label string) (*int64, error) {
	if raw == "" {
		return nil, profileErr("invalid --"+label, 2)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return nil, profileErr("invalid --"+label, 2)
		}
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n == 0 || n > uint64(maxSafeIntegerCLI) {
		return nil, profileErr("invalid --"+label, 2)
	}
	v := int64(n)
	return &v, nil
}

const maxSafeIntegerCLI = int64(9007199254740991)

func parseBoolFlagCLI(raw, label string) (*bool, error) {
	if raw == "0" {
		v := false
		return &v, nil
	}
	if raw == "1" {
		v := true
		return &v, nil
	}
	return nil, profileErr("invalid --"+label+" (expected 0 or 1)", 2)
}

type profileCLIParse struct {
	opts       profileCLIOpts
	positional []string
}

func parseProfileCLI(argv []string) (profileCLIParse, error) {
	parsed := profileCLIParse{opts: profileCLIOpts{profile: ProfileDefault}}
	opts := &parsed.opts
	endOptions := false
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if !endOptions && arg == "--" {
			endOptions = true
			continue
		}
		if endOptions || (!strings.HasPrefix(arg, "--") && arg != "-h" && arg != "-y") {
			parsed.positional = append(parsed.positional, arg)
			continue
		}
		if arg == "--json" {
			opts.json = true
			continue
		}
		if arg == "--string" {
			opts.stringMode = true
			continue
		}
		if arg == "--global" {
			opts.global = true
			continue
		}
		if arg == "--root" {
			opts.root = true
			continue
		}
		if arg == "--yes" || arg == "--force" || arg == "--confirm" || arg == "-y" {
			opts.yes = true
			continue
		}
		if arg == "--help" || arg == "-h" {
			opts.help = true
			continue
		}
		optionValue := func(name string) (string, bool, error) {
			if arg == name {
				if i+1 >= len(argv) {
					return "", false, profileErr("missing value for "+name, 2)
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
			return parsed, err
		} else if ok {
			opts.profile = value
			opts.profileExplicit = true
			continue
		}
		if value, ok, err := optionValue("--profile-dir"); err != nil {
			return parsed, err
		} else if ok {
			dir := value
			opts.profileDir = &dir
			opts.profileExplicit = true
			continue
		}
		if value, ok, err := optionValue("--width"); err != nil {
			return parsed, err
		} else if ok {
			v, perr := parsePositiveFlagCLI(value, "width")
			if perr != nil {
				return parsed, perr
			}
			opts.width = v
			continue
		}
		if value, ok, err := optionValue("--height"); err != nil {
			return parsed, err
		} else if ok {
			v, perr := parsePositiveFlagCLI(value, "height")
			if perr != nil {
				return parsed, perr
			}
			opts.height = v
			continue
		}
		if value, ok, err := optionValue("--maximized"); err != nil {
			return parsed, err
		} else if ok {
			v, perr := parseBoolFlagCLI(value, "maximized")
			if perr != nil {
				return parsed, perr
			}
			opts.maximized = v
			continue
		}
		if value, ok, err := optionValue("--fullscreen"); err != nil {
			return parsed, err
		} else if ok {
			v, perr := parseBoolFlagCLI(value, "fullscreen")
			if perr != nil {
				return parsed, perr
			}
			opts.fullscreen = v
			continue
		}
		return parsed, profileErr("unknown option", 2)
	}
	return parsed, nil
}

const (
	profileCLIManagedProfileJSON = "profile.json"
	profileCLIManagedProfileDB   = "profile.db"
	profileCLIManagedProfileBAK  = "profile.db.bak"
	profileCLIManagedProfileWAL  = "profile.db-wal"
	profileCLIManagedProfileSHM  = "profile.db-shm"
	profileCLIManagedProfileJrnl = "profile.db-journal"
	profileCLIManagedInitJSON    = "init.json"
	profileCLIManagedMountsExtra = "opencode-mounts-extra.json"
)

var profileCLIManagedFiles = map[string]bool{
	profileCLIManagedProfileJSON: true,
	profileCLIManagedProfileDB:   true,
	profileCLIManagedProfileBAK:  true,
	profileCLIManagedProfileWAL:  true,
	profileCLIManagedProfileSHM:  true,
	profileCLIManagedProfileJrnl: true,
	profileCLIManagedInitJSON:    true,
	profileCLIManagedMountsExtra: true,
}

var profileCLIDBSidecars = []string{profileCLIManagedProfileWAL, profileCLIManagedProfileSHM, profileCLIManagedProfileJrnl}

type profilePlan struct {
	kind      string
	opts      profileCLIOpts
	name      string
	source    string
	dest      string
	storeType string
	key       string
	value     any
	window    *logic.StoreWindow
	migrateD  string
}

func rejectManagementFlagsCLI(opts profileCLIOpts) error {
	if opts.global {
		return profileErr("--global is only valid with opt get/set/delete/list and path", 2)
	}
	if opts.profileDir != nil {
		return profileErr("--profile-dir is only valid with store commands", 2)
	}
	if opts.stringMode {
		return profileErr("--string is only valid with set", 2)
	}
	if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
		return profileErr("window flags are only valid with window set", 2)
	}
	if opts.root {
		return profileErr("--root is only valid with path", 2)
	}
	return nil
}

func rejectMigrateFlagsCLI(opts profileCLIOpts) error {
	if opts.stringMode {
		return profileErr("--string is only valid with set", 2)
	}
	if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
		return profileErr("window flags are only valid with window set", 2)
	}
	if opts.root {
		return profileErr("--root is only valid with path", 2)
	}
	if opts.yes {
		return profileErr("--yes is only valid with profile management deletes", 2)
	}
	return nil
}

func confirmRequiredCLI(opts profileCLIOpts) error {
	if !opts.yes {
		return profileErr("refusing to delete profile without --yes", 2)
	}
	return nil
}

func planDeleteProfileCLI(opts profileCLIOpts, name string) (*profilePlan, error) {
	if err := rejectManagementFlagsCLI(opts); err != nil {
		return nil, err
	}
	if err := validateProfileNameCLI(name); err != nil {
		return nil, err
	}
	if err := confirmRequiredCLI(opts); err != nil {
		return nil, err
	}
	return &profilePlan{kind: "profile-delete", opts: opts, name: name}, nil
}

func planCopyProfileCLI(opts profileCLIOpts, args []string) (*profilePlan, error) {
	if err := rejectManagementFlagsCLI(opts); err != nil {
		return nil, err
	}
	var source, dest string
	if len(args) == 2 {
		source, dest = args[0], args[1]
	} else if len(args) == 1 {
		source, dest = opts.profile, args[0]
	} else {
		return nil, profileErr("usage: copy <source> <dest>", 2)
	}
	if err := validateProfileNameCLI(source); err != nil {
		return nil, err
	}
	if err := validateProfileNameCLI(dest); err != nil {
		return nil, err
	}
	return &profilePlan{kind: "profile-copy", opts: opts, source: source, dest: dest}, nil
}

func normalizeProfileTypeCLI(raw string, opts profileCLIOpts) (string, error) {
	if raw != "opt" && raw != "state" {
		return "", profileErr("store type must be opt or state", 2)
	}
	if opts.global && raw != "opt" {
		return "", profileErr("--global only supports the opt store", 2)
	}
	return raw, nil
}

func planProfileCommandCLI(parsed profileCLIParse) (*profilePlan, error) {
	opts := parsed.opts
	args := append([]string{}, parsed.positional...)
	if len(args) == 0 {
		return nil, profileErr("missing command (try --help)", 2)
	}
	command := args[0]
	args = args[1:]
	if command == "help" {
		if len(args) > 0 {
			return nil, profileErr("too many arguments", 2)
		}
		return &profilePlan{kind: "help", opts: opts}, nil
	}
	if opts.global && (opts.profileExplicit || opts.profileDir != nil) {
		return nil, profileErr("--global cannot be combined with --profile or --profile-dir", 2)
	}
	if err := validateProfileNameCLI(opts.profile); err != nil {
		return nil, err
	}
	if opts.profileDir != nil && (*opts.profileDir == "" || strings.ContainsRune(*opts.profileDir, '\x00')) {
		return nil, profileErr("invalid profile directory", 2)
	}
	if opts.global && command == "migrate" {
		if len(args) > 0 {
			return nil, profileErr("usage: migrate --global", 2)
		}
		if err := rejectMigrateFlagsCLI(opts); err != nil {
			return nil, err
		}
		return &profilePlan{kind: "migrate-global", opts: opts}, nil
	}
	if command == "migrate" {
		if len(args) > 0 {
			return nil, profileErr("usage: migrate [--global | --profile NAME | --profile-dir DIR]", 2)
		}
		if opts.global {
			if err := rejectMigrateFlagsCLI(opts); err != nil {
				return nil, err
			}
			return &profilePlan{kind: "migrate-global", opts: opts}, nil
		}
		if opts.profileExplicit {
			if err := rejectMigrateFlagsCLI(opts); err != nil {
				return nil, err
			}
			if opts.profileDir != nil {
				return &profilePlan{kind: "migrate-profile-dir", opts: opts, migrateD: *opts.profileDir, name: opts.profile}, nil
			}
			return &profilePlan{kind: "migrate-profile", opts: opts, name: opts.profile}, nil
		}
		if err := rejectMigrateFlagsCLI(opts); err != nil {
			return nil, err
		}
		return &profilePlan{kind: "migrate-all", opts: opts}, nil
	}
	if command == "opt" || command == "state" {
		if len(args) == 0 {
			return nil, profileErr("missing store command (get/set/delete/list)", 2)
		}
		storeType := command
		sub := args[0]
		args = args[1:]
		if sub != "get" && sub != "set" && sub != "delete" && sub != "list" {
			return nil, profileErr("invalid store command (expected get/set/delete/list)", 2)
		}
		command = sub
		args = append([]string{storeType}, args...)
	}
	if command == "profiles" || command == "list-profiles" {
		if len(args) > 0 {
			return nil, profileErr("usage: profiles", 2)
		}
		if err := rejectManagementFlagsCLI(opts); err != nil {
			return nil, err
		}
		return &profilePlan{kind: "profiles", opts: opts}, nil
	}
	if command == "profile" {
		if len(args) == 0 {
			return nil, profileErr("missing profile command (list/delete/remove/copy/clone)", 2)
		}
		sub := args[0]
		args = args[1:]
		if sub == "list" || sub == "profiles" {
			if len(args) > 0 {
				return nil, profileErr("usage: profile list", 2)
			}
			if err := rejectManagementFlagsCLI(opts); err != nil {
				return nil, err
			}
			return &profilePlan{kind: "profiles", opts: opts}, nil
		}
		if sub == "delete" || sub == "remove" {
			var name string
			if len(args) == 1 {
				name = args[0]
			} else if len(args) == 0 {
				name = opts.profile
			} else {
				return nil, profileErr("usage: profile delete <name> --yes", 2)
			}
			return planDeleteProfileCLI(opts, name)
		}
		if sub == "copy" || sub == "clone" {
			return planCopyProfileCLI(opts, args)
		}
		return nil, profileErr("invalid profile command (expected list/delete/remove/copy/clone)", 2)
	}
	if command == "delete-profile" || command == "remove-profile" {
		var name string
		if len(args) == 1 {
			name = args[0]
		} else if len(args) == 0 {
			name = opts.profile
		} else {
			return nil, profileErr("usage: delete-profile <name> --yes", 2)
		}
		return planDeleteProfileCLI(opts, name)
	}
	if command == "remove" {
		if len(args) > 0 && (args[0] == "profile" || args[0] == "profiles") {
			args = args[1:]
		}
		var name string
		if len(args) == 1 {
			name = args[0]
		} else if len(args) == 0 {
			name = opts.profile
		} else {
			return nil, profileErr("usage: remove <name> --yes", 2)
		}
		return planDeleteProfileCLI(opts, name)
	}
	if command == "copy" || command == "clone" || command == "copy-profile" || command == "clone-profile" {
		return planCopyProfileCLI(opts, args)
	}
	if command == "path" {
		if len(args) > 0 {
			return nil, profileErr("too many arguments", 2)
		}
		if opts.stringMode {
			return nil, profileErr("--string is only valid with set", 2)
		}
		if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
			return nil, profileErr("window flags are only valid with window set", 2)
		}
		if opts.global {
			if opts.root {
				return nil, profileErr("--global cannot be combined with --root", 2)
			}
			return &profilePlan{kind: "path-global", opts: opts}, nil
		}
		if opts.root {
			return &profilePlan{kind: "path-root", opts: opts}, nil
		}
		return &profilePlan{kind: "path", opts: opts}, nil
	}
	if command == "get" {
		if len(args) != 2 {
			return nil, profileErr("usage: get <opt|state> <key>", 2)
		}
		if opts.stringMode {
			return nil, profileErr("--string is only valid with set", 2)
		}
		if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
			return nil, profileErr("window flags are only valid with window set", 2)
		}
		storeType, err := normalizeProfileTypeCLI(args[0], opts)
		if err != nil {
			return nil, err
		}
		key, err := validateProfileKeyCLI(args[1])
		if err != nil {
			return nil, err
		}
		return &profilePlan{kind: "get", opts: opts, storeType: storeType, key: key}, nil
	}
	if command == "set" {
		if len(args) != 3 {
			return nil, profileErr("usage: set <opt|state> <key> <value>", 2)
		}
		if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
			return nil, profileErr("window flags are only valid with window set", 2)
		}
		storeType, err := normalizeProfileTypeCLI(args[0], opts)
		if err != nil {
			return nil, err
		}
		key, err := validateProfileKeyCLI(args[1])
		if err != nil {
			return nil, err
		}
		valueText := args[2]
		var value any
		if opts.stringMode {
			value = valueText
		} else {
			value, err = parseProfileJSONCLI(valueText)
			if err != nil {
				return nil, err
			}
		}
		if err := validateProfileStoreValueCLI(key, value); err != nil {
			return nil, err
		}
		if storeType == "opt" {
			ok, code, msg := logic.ValidateOptionValue(key, value)
			if !ok {
				return nil, profileErr(code+": "+msg, 2)
			}
		}
		return &profilePlan{kind: "set", opts: opts, storeType: storeType, key: key, value: value}, nil
	}
	if command == "delete" {
		if len(args) > 0 && (args[0] == "profile" || args[0] == "profiles") {
			args = args[1:]
			var name string
			if len(args) == 1 {
				name = args[0]
			} else if len(args) == 0 {
				name = opts.profile
			} else {
				return nil, profileErr("usage: delete profile <name> --yes", 2)
			}
			return planDeleteProfileCLI(opts, name)
		}
		if len(args) == 2 {
			if opts.stringMode {
				return nil, profileErr("--string is only valid with set", 2)
			}
			if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
				return nil, profileErr("window flags are only valid with window set", 2)
			}
			storeType, err := normalizeProfileTypeCLI(args[0], opts)
			if err != nil {
				return nil, err
			}
			key, err := validateProfileKeyCLI(args[1])
			if err != nil {
				return nil, err
			}
			return &profilePlan{kind: "delete", opts: opts, storeType: storeType, key: key}, nil
		}
		if len(args) == 1 || len(args) == 0 {
			name := opts.profile
			if len(args) == 1 {
				name = args[0]
			}
			return planDeleteProfileCLI(opts, name)
		}
		return nil, profileErr("usage: delete <opt|state> <key>", 2)
	}
	if command == "list" {
		if len(args) == 0 || (len(args) == 1 && (args[0] == "profiles" || args[0] == "profile")) {
			if err := rejectManagementFlagsCLI(opts); err != nil {
				return nil, err
			}
			return &profilePlan{kind: "profiles", opts: opts}, nil
		}
		if len(args) != 1 {
			return nil, profileErr("usage: list <opt|state>", 2)
		}
		if opts.stringMode {
			return nil, profileErr("--string is only valid with set", 2)
		}
		if opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil {
			return nil, profileErr("window flags are only valid with window set", 2)
		}
		storeType, err := normalizeProfileTypeCLI(args[0], opts)
		if err != nil {
			return nil, err
		}
		return &profilePlan{kind: "list", opts: opts, storeType: storeType}, nil
	}
	if command == "window" {
		if opts.global {
			return nil, profileErr("--global only supports opt get/set/delete/list and path", 2)
		}
		if opts.stringMode {
			return nil, profileErr("--string is only valid with set", 2)
		}
		hasFlags := opts.width != nil || opts.height != nil || opts.maximized != nil || opts.fullscreen != nil
		if len(args) == 0 {
			if hasFlags {
				return nil, profileErr("window flags are only valid with window set", 2)
			}
			return &profilePlan{kind: "window-get", opts: opts}, nil
		}
		sub := args[0]
		args = args[1:]
		if sub == "get" {
			if len(args) > 0 || hasFlags {
				return nil, profileErr("usage: window", 2)
			}
			return &profilePlan{kind: "window-get", opts: opts}, nil
		}
		if sub == "clear" {
			if len(args) > 0 || hasFlags {
				return nil, profileErr("usage: window clear", 2)
			}
			return &profilePlan{kind: "window-clear", opts: opts}, nil
		}
		if sub != "set" {
			return nil, profileErr("invalid window command (expected set/clear)", 2)
		}
		if len(args) > 1 {
			return nil, profileErr("usage: window set <json> | window set --width N --height N", 2)
		}
		var state *logic.StoreWindow
		if len(args) == 1 {
			if hasFlags {
				return nil, profileErr("use either window JSON or window flags, not both", 2)
			}
			raw, err := parseProfileJSONCLI(args[0])
			if err != nil {
				return nil, err
			}
			state, err = validateProfileWindowStateCLI(raw)
			if err != nil {
				return nil, err
			}
		} else {
			if opts.width == nil || opts.height == nil {
				return nil, profileErr("window set requires <json> or both --width and --height", 2)
			}
			maximized := false
			if opts.maximized != nil {
				maximized = *opts.maximized
			}
			fullscreen := false
			if opts.fullscreen != nil {
				fullscreen = *opts.fullscreen
			}
			raw := map[string]any{
				"width":      *opts.width,
				"height":     *opts.height,
				"maximized":  maximized,
				"fullscreen": fullscreen,
			}
			var err error
			state, err = validateProfileWindowStateCLI(raw)
			if err != nil {
				return nil, err
			}
		}
		return &profilePlan{kind: "window-set", opts: opts, window: state}, nil
	}
	return nil, profileErr("unknown command (try --help)", 2)
}

func validateProfileKeyCLI(key string) (string, error) {
	if key == "" || len(key) > logic.ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
		return "", profileErr("invalid store key", 2)
	}
	return key, nil
}

func parseProfileJSONCLI(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, profileErr("invalid JSON value", 2)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, profileErr("invalid JSON value", 2)
	}
	return value, nil
}

type profileBoundsState struct{ nodes int }

func validateProfileJSONBoundsCLI(value any, state *profileBoundsState, depth int) error {
	if depth > logic.ProfileStoreMaxDepth {
		return profileErr("value exceeds store bounds", 2)
	}
	state.nodes++
	if state.nodes > logic.ProfileStoreMaxNodes {
		return profileErr("value exceeds store bounds", 2)
	}
	switch x := value.(type) {
	case nil, bool:
		return nil
	case string:
		if len(x) > logic.ProfileStoreMaxString {
			return profileErr("value exceeds store bounds", 2)
		}
		return nil
	case json.Number, float64:
		return nil
	case []any:
		if len(x) > logic.ProfileStoreMaxNodes {
			return profileErr("value exceeds store bounds", 2)
		}
		for _, item := range x {
			if err := validateProfileJSONBoundsCLI(item, state, depth+1); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		if len(x) > logic.ProfileStoreMaxMapKeys {
			return profileErr("value exceeds store bounds", 2)
		}
		for key, item := range x {
			if key == "" || len(key) > logic.ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
				return profileErr("value exceeds store bounds", 2)
			}
			if err := validateProfileJSONBoundsCLI(item, state, depth+1); err != nil {
				return err
			}
		}
		return nil
	default:
		return profileErr("value exceeds store bounds", 2)
	}
}

func validateProfileStoreValueCLI(key string, value any) error {
	if _, err := validateProfileKeyCLI(key); err != nil {
		return err
	}
	return validateProfileJSONBoundsCLI(value, &profileBoundsState{}, 0)
}

func profileSafeIntegerCLI(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		s := string(v)
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			if n < -maxSafeIntegerCLI || n > maxSafeIntegerCLI {
				return 0, false
			}
			return n, true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < -float64(maxSafeIntegerCLI) || f > float64(maxSafeIntegerCLI) {
			return 0, false
		}
		return int64(f), true
	case int:
		n := int64(v)
		if n < -maxSafeIntegerCLI || n > maxSafeIntegerCLI {
			return 0, false
		}
		return n, true
	case int64:
		if v < -maxSafeIntegerCLI || v > maxSafeIntegerCLI {
			return 0, false
		}
		return v, true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < -float64(maxSafeIntegerCLI) || v > float64(maxSafeIntegerCLI) {
			return 0, false
		}
		return int64(v), true
	default:
		return 0, false
	}
}

func validateProfileWindowStateCLI(input any) (*logic.StoreWindow, error) {
	obj, ok := input.(map[string]any)
	if input == nil || !ok {
		return nil, profileErr("window state must be a JSON object", 2)
	}
	allowed := map[string]bool{"width": true, "height": true, "maximized": true, "fullscreen": true, "bounds": true, "assist": true, "assist_width": true}
	for key := range obj {
		if !allowed[key] {
			return nil, profileErr("unknown window field", 2)
		}
	}
	for _, key := range []string{"width", "height", "maximized", "fullscreen"} {
		if _, present := obj[key]; !present {
			return nil, profileErr("missing window "+key, 2)
		}
	}
	width, ok := profileSafeIntegerCLI(obj["width"])
	if !ok || width <= 0 {
		return nil, profileErr("invalid window width", 2)
	}
	height, ok := profileSafeIntegerCLI(obj["height"])
	if !ok || height <= 0 {
		return nil, profileErr("invalid window height", 2)
	}
	maximized, ok := obj["maximized"].(bool)
	if !ok {
		return nil, profileErr("invalid window maximized", 2)
	}
	fullscreen, ok := obj["fullscreen"].(bool)
	if !ok {
		return nil, profileErr("invalid window fullscreen", 2)
	}
	w := &logic.StoreWindow{Width: width, Height: height, Maximized: maximized, Fullscreen: fullscreen}
	if raw, present := obj["assist"]; present {
		b, ok := raw.(bool)
		if !ok {
			return nil, profileErr("invalid window assist", 2)
		}
		w.Assist = b
	}
	if raw, present := obj["assist_width"]; present {
		n, ok := profileSafeIntegerCLI(raw)
		if !ok || n < 0 || n > logic.ProfileStoreMaxAssistWidth {
			return nil, profileErr("invalid window assist width", 2)
		}
		w.AssistWidth = n
	}
	if raw, present := obj["bounds"]; present {
		bounds, ok := raw.(map[string]any)
		if raw == nil || !ok {
			return nil, profileErr("invalid window bounds", 2)
		}
		allowedBounds := map[string]bool{"x": true, "y": true, "width": true, "height": true}
		for key := range bounds {
			if !allowedBounds[key] {
				return nil, profileErr("unknown window bounds field", 2)
			}
		}
		for _, key := range []string{"x", "y", "width", "height"} {
			if _, present := bounds[key]; !present {
				return nil, profileErr("missing window bounds "+key, 2)
			}
		}
		x, ok := profileSafeIntegerCLI(bounds["x"])
		if !ok {
			return nil, profileErr("invalid window bounds x", 2)
		}
		y, ok := profileSafeIntegerCLI(bounds["y"])
		if !ok {
			return nil, profileErr("invalid window bounds y", 2)
		}
		bw, ok := profileSafeIntegerCLI(bounds["width"])
		if !ok || bw <= 0 {
			return nil, profileErr("invalid window bounds width", 2)
		}
		bh, ok := profileSafeIntegerCLI(bounds["height"])
		if !ok || bh <= 0 {
			return nil, profileErr("invalid window bounds height", 2)
		}
		w.Bounds = &logic.StoreWindowBounds{X: x, Y: y, Width: bw, Height: bh}
	}
	return w, nil
}

func windowMapCLI(w *logic.StoreWindow) any {
	if w == nil {
		return nil
	}
	m := map[string]any{
		"width":      w.Width,
		"height":     w.Height,
		"maximized":  w.Maximized,
		"fullscreen": w.Fullscreen,
	}
	if w.Assist || w.AssistWidth > 0 {
		m["assist"] = w.Assist
		m["assist_width"] = w.AssistWidth
	}
	if w.Bounds != nil {
		m["bounds"] = map[string]any{
			"x":      w.Bounds.X,
			"y":      w.Bounds.Y,
			"width":  w.Bounds.Width,
			"height": w.Bounds.Height,
		}
	}
	return m
}

func validateOwnershipCLI(stat os.FileInfo, label string, expectDir bool) error {
	if stat.Mode()&os.ModeSymlink != 0 {
		return profileErr(label+" must not be a symlink", 1)
	}
	if expectDir {
		if !stat.IsDir() {
			return profileErr(label+" must be a directory", 1)
		}
	} else if !stat.Mode().IsRegular() {
		return profileErr(label+" must be a regular file", 1)
	}
	if st, ok := stat.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return profileErr(label+" is not owned by the current user", 1)
	}
	if stat.Mode().Perm()&0o022 != 0 {
		return profileErr(label+" is group/other writable (refusing unsafe permissions)", 1)
	}
	return nil
}

func lstatNullCLI(path, label string) (os.FileInfo, error) {
	stat, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, profileErr("cannot inspect "+label, 1)
	}
	return stat, nil
}

type profileEntryKind struct {
	exists  bool
	present bool
	safe    bool
	mode    *string
}

func inspectProfileEntryKindCLI(path, kind, label string) (profileEntryKind, error) {
	stat, err := lstatNullCLI(path, label)
	if err != nil {
		return profileEntryKind{}, err
	}
	if stat == nil {
		return profileEntryKind{}, nil
	}
	mode := modeText3(stat)
	var typeOK bool
	if kind == "dir" {
		typeOK = stat.Mode()&os.ModeSymlink == 0 && stat.IsDir()
	} else {
		typeOK = stat.Mode()&os.ModeSymlink == 0 && stat.Mode().IsRegular()
	}
	if !typeOK {
		return profileEntryKind{exists: true, present: false, safe: false, mode: &mode}, nil
	}
	sameOwner := true
	if st, ok := stat.Sys().(*syscall.Stat_t); ok {
		sameOwner = int(st.Uid) == os.Getuid()
	}
	return profileEntryKind{exists: true, present: true, safe: sameOwner && stat.Mode().Perm()&0o022 == 0, mode: &mode}, nil
}

type profileEntryCLI struct {
	name     string
	dir      bool
	db       bool
	init     bool
	dirSafe  bool
	dbSafe   bool
	initSafe bool
	dirMode  *string
	dbMode   *string
	initMode *string
	safe     bool
}

func modeAnyCLI(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func (p profileEntryCLI) mapValue() map[string]any {
	return map[string]any{
		"name":      p.name,
		"dir":       p.dir,
		"db":        p.db,
		"init":      p.init,
		"dir_safe":  p.dirSafe,
		"db_safe":   p.dbSafe,
		"init_safe": p.initSafe,
		"dir_mode":  modeAnyCLI(p.dirMode),
		"db_mode":   modeAnyCLI(p.dbMode),
		"init_mode": modeAnyCLI(p.initMode),
		"safe":      p.safe,
	}
}

func describeProfileCLI(root, name string) (profileEntryCLI, error) {
	dirPath := filepath.Join(root, name)
	dir, err := inspectProfileEntryKindCLI(dirPath, "dir", "profile directory")
	if err != nil {
		return profileEntryCLI{}, err
	}
	db := profileEntryKind{}
	init := profileEntryKind{}
	if dir.present {
		db, err = inspectProfileEntryKindCLI(filepath.Join(dirPath, profileCLIManagedProfileJSON), "file", "profile store")
		if err != nil {
			return profileEntryCLI{}, err
		}
		init, err = inspectProfileEntryKindCLI(filepath.Join(dirPath, profileCLIManagedInitJSON), "file", "profile init file")
		if err != nil {
			return profileEntryCLI{}, err
		}
	}
	safe := dir.present && dir.safe && (!db.exists || db.safe) && (!init.exists || init.safe)
	return profileEntryCLI{
		name: name, dir: dir.present, db: db.present, init: init.present,
		dirSafe: dir.safe, dbSafe: db.safe, initSafe: init.safe,
		dirMode: dir.mode, dbMode: db.mode, initMode: init.mode, safe: safe,
	}, nil
}

func inspectProfileRootCLI(env map[string]string, requireExists bool) (string, os.FileInfo, error) {
	root := profileRootCLI(env)
	resolved := absCleanCLI(root)
	if resolved == "/" {
		return "", nil, profileErr("refusing unsafe profile root", 1)
	}
	stat, err := lstatNullCLI(root, "profile root")
	if err != nil {
		return "", nil, err
	}
	if stat == nil {
		if requireExists {
			return "", nil, profileErr("profile root not found", 1)
		}
		return root, nil, nil
	}
	if err := validateOwnershipCLI(stat, "profile root", true); err != nil {
		return "", nil, err
	}
	return root, stat, nil
}

func inspectProfileTargetCLI(root, name string) (string, os.FileInfo, error) {
	if err := validateProfileNameCLI(name); err != nil {
		return "", nil, err
	}
	target := filepath.Join(root, name)
	resolvedRoot := absCleanCLI(root)
	resolvedTarget := absCleanCLI(target)
	if filepath.Dir(target) != root || resolvedTarget == resolvedRoot || filepath.Dir(resolvedTarget) != resolvedRoot {
		return "", nil, profileErr("invalid profile path", 1)
	}
	stat, err := lstatNullCLI(target, "profile directory")
	if err != nil {
		return "", nil, err
	}
	if stat == nil {
		return "", nil, profileErr("profile not found", 1)
	}
	if err := validateOwnershipCLI(stat, "profile directory", true); err != nil {
		return "", nil, err
	}
	return target, stat, nil
}

func listProfileEntriesCLI(env map[string]string) (string, []profileEntryCLI, error) {
	root, stat, err := inspectProfileRootCLI(env, false)
	if err != nil {
		return "", nil, err
	}
	if stat == nil {
		return root, []profileEntryCLI{}, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", nil, profileErr("cannot read profile root", 1)
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		names = append(names, ent.Name())
	}
	sort.Strings(names)
	out := []profileEntryCLI{}
	for _, name := range names {
		if !profileNamePattern.MatchString(name) {
			continue
		}
		stat, err := lstatNullCLI(filepath.Join(root, name), "profile directory")
		if err != nil {
			return "", nil, err
		}
		if stat == nil {
			continue
		}
		entry, err := describeProfileCLI(root, name)
		if err != nil {
			return "", nil, err
		}
		out = append(out, entry)
	}
	return root, out, nil
}

func statDevInoCLI(stat os.FileInfo) (uint64, uint64, bool) {
	if st, ok := stat.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino), true
	}
	return 0, 0, false
}

type deleteFileRecord struct {
	path string
	dev  uint64
	ino  uint64
}

func preflightDeleteFilesCLI(dir string) ([]deleteFileRecord, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, profileErr("cannot read profile directory", 1)
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		names = append(names, ent.Name())
	}
	sort.Strings(names)
	files := []deleteFileRecord{}
	for _, name := range names {
		if !profileCLIManagedFiles[name] {
			return nil, profileErr("refusing to delete profile with unexpected entry", 1)
		}
		path := filepath.Join(dir, name)
		stat, err := lstatNullCLI(path, "profile file")
		if err != nil {
			return nil, err
		}
		if stat == nil {
			continue
		}
		if stat.Mode()&os.ModeSymlink != 0 {
			return nil, profileErr("refusing to delete profile containing symlink", 1)
		}
		if err := validateOwnershipCLI(stat, "profile file", false); err != nil {
			return nil, err
		}
		dev, ino, _ := statDevInoCLI(stat)
		files = append(files, deleteFileRecord{path: path, dev: dev, ino: ino})
	}
	return files, nil
}

func deleteProfileCLI(name string, opts profileCLIOpts, env map[string]string) error {
	if err := validateProfileNameCLI(name); err != nil {
		return err
	}
	if err := confirmRequiredCLI(opts); err != nil {
		return err
	}
	root, _, err := inspectProfileRootCLI(env, true)
	if err != nil {
		return err
	}
	target, targetStat, err := inspectProfileTargetCLI(root, name)
	if err != nil {
		return err
	}
	files, err := preflightDeleteFilesCLI(target)
	if err != nil {
		return err
	}
	for _, file := range files {
		stat, err := lstatNullCLI(file.path, "profile file")
		if err != nil {
			return err
		}
		if stat == nil {
			return profileErr("profile file changed during delete", 1)
		}
		if stat.Mode()&os.ModeSymlink != 0 || !stat.Mode().IsRegular() {
			return profileErr("refusing to delete unsafe profile file", 1)
		}
		if err := validateOwnershipCLI(stat, "profile file", false); err != nil {
			return err
		}
		dev, ino, _ := statDevInoCLI(stat)
		if dev != file.dev || ino != file.ino {
			return profileErr("profile file changed during delete", 1)
		}
		if err := os.Remove(file.path); err != nil {
			return profileErr("cannot delete profile file", 1)
		}
	}
	dirStat, err := lstatNullCLI(target, "profile directory")
	if err != nil {
		return err
	}
	if dirStat == nil {
		return profileErr("profile directory changed during delete", 1)
	}
	if dirStat.Mode()&os.ModeSymlink != 0 || !dirStat.IsDir() {
		return profileErr("refusing to delete unsafe profile directory", 1)
	}
	dev, ino, _ := statDevInoCLI(dirStat)
	tdev, tino, _ := statDevInoCLI(targetStat)
	if dev != tdev || ino != tino {
		return profileErr("refusing to delete unsafe profile directory", 1)
	}
	if err := validateOwnershipCLI(dirStat, "profile directory", true); err != nil {
		return err
	}
	if err := os.Remove(target); err != nil {
		return profileErr("cannot delete profile directory", 1)
	}
	return nil
}

func copyRegularFileSecureCLI(srcPath, destPath, label string) error {
	srcFd, err := syscall.Open(srcPath, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return profileErr("cannot open "+label+" securely", 1)
	}
	srcFile := os.NewFile(uintptr(srcFd), srcPath)
	defer srcFile.Close()
	srcStat, err := srcFile.Stat()
	if err != nil {
		return profileErr("cannot copy "+label, 1)
	}
	if err := validateOwnershipCLI(srcStat, label, false); err != nil {
		return err
	}
	destFd, err := syscall.Open(destPath, syscall.O_RDWR|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return profileErr("cannot create copied "+label+" securely", 1)
	}
	destFile := os.NewFile(uintptr(destFd), destPath)
	defer destFile.Close()
	if err := destFile.Chmod(0o600); err != nil {
		return profileErr("cannot copy "+label, 1)
	}
	buffer := make([]byte, 64*1024)
	for {
		count, rerr := srcFile.Read(buffer)
		if rerr != nil && rerr != io.EOF {
			return profileErr("cannot copy "+label, 1)
		}
		if count == 0 {
			break
		}
		offset := 0
		for offset < count {
			written, werr := destFile.Write(buffer[offset:count])
			if werr != nil || written <= 0 {
				return profileErr("cannot write copied "+label, 1)
			}
			offset += written
		}
		if rerr == io.EOF {
			break
		}
	}
	if err := destFile.Sync(); err != nil {
		return profileErr("cannot copy "+label, 1)
	}
	destStat, err := destFile.Stat()
	if err != nil {
		return profileErr("cannot copy "+label, 1)
	}
	if err := validateOwnershipCLI(destStat, label, false); err != nil {
		return err
	}
	return nil
}

func tightenFileModeCLI(path, label string) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return profileErr("cannot secure copied "+label, 1)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return profileErr("cannot secure copied "+label, 1)
	}
	if err := validateOwnershipCLI(stat, label, false); err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		return profileErr("cannot secure copied "+label, 1)
	}
	return nil
}

func writeCopiedProfileStoreCLI(doc *logic.ProfileStoreDoc, destPath, destName string) error {
	copied := *doc
	meta := map[string]string{}
	for key, value := range doc.Meta {
		meta[key] = value
	}
	meta["profile_name"] = destName
	copied.Profile = destName
	copied.Scope = "profile"
	copied.Meta = meta
	text, err := logic.SerializeStoreDocumentGo(&copied, "profile", destName)
	if err != nil {
		return profileErr("cannot copy profile store", 1)
	}
	fd, err := syscall.Open(destPath, syscall.O_RDWR|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return profileErr("cannot create copied profile store securely", 1)
	}
	f := os.NewFile(uintptr(fd), destPath)
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return profileErr("cannot copy profile store", 1)
	}
	offset := 0
	for offset < len(text) {
		written, werr := f.Write(text[offset:])
		if werr != nil || written <= 0 {
			return profileErr("cannot write copied profile store", 1)
		}
		offset += written
	}
	if err := f.Sync(); err != nil {
		return profileErr("cannot copy profile store", 1)
	}
	stat, err := f.Stat()
	if err != nil {
		return profileErr("cannot copy profile store", 1)
	}
	if err := validateOwnershipCLI(stat, "profile store", false); err != nil {
		return err
	}
	return nil
}

func cleanupPartialCopyCLI(destDir string, created []string) {
	for i := len(created) - 1; i >= 0; i-- {
		path := filepath.Join(destDir, created[i])
		stat, err := os.Lstat(path)
		if err != nil {
			continue
		}
		if stat.Mode()&os.ModeSymlink != 0 || !stat.Mode().IsRegular() {
			continue
		}
		if err := validateOwnershipCLI(stat, "profile file", false); err != nil {
			continue
		}
		_ = os.Remove(path)
	}
	dirStat, err := lstatNullCLI(destDir, "profile directory")
	if err != nil || dirStat == nil || dirStat.Mode()&os.ModeSymlink != 0 || !dirStat.IsDir() {
		return
	}
	if err := validateOwnershipCLI(dirStat, "profile directory", true); err != nil {
		return
	}
	_ = os.Remove(destDir)
}

func copyProfileCLI(source, dest string, opts profileCLIOpts, env map[string]string) (map[string]any, error) {
	if err := validateProfileNameCLI(source); err != nil {
		return nil, err
	}
	if err := validateProfileNameCLI(dest); err != nil {
		return nil, err
	}
	if source == dest {
		return nil, profileErr("source and destination profiles must differ", 2)
	}
	root, _, err := inspectProfileRootCLI(env, true)
	if err != nil {
		return nil, err
	}
	srcTarget, _, err := inspectProfileTargetCLI(root, source)
	if err != nil {
		return nil, err
	}
	destDir := filepath.Join(root, dest)
	resolvedRoot := absCleanCLI(root)
	resolvedDest := absCleanCLI(destDir)
	if filepath.Dir(destDir) != root || resolvedDest == resolvedRoot {
		return nil, profileErr("invalid profile path", 1)
	}
	if stat, lerr := lstatNullCLI(destDir, "profile directory"); lerr != nil {
		return nil, lerr
	} else if stat != nil {
		return nil, profileErr("destination profile already exists", 1)
	}
	srcStore := filepath.Join(srcTarget, profileCLIManagedProfileJSON)
	srcStoreStat, err := lstatNullCLI(srcStore, "profile store")
	if err != nil {
		return nil, err
	}
	if srcStoreStat == nil {
		legacy, lerr := lstatNullCLI(filepath.Join(srcTarget, profileCLIManagedProfileDB), "legacy profile database")
		if lerr != nil {
			return nil, lerr
		}
		if legacy != nil {
			return nil, profileErr("legacy profile database found; run trich-profile migrate first", 1)
		}
		return nil, profileErr("source profile store not found", 1)
	}
	if err := validateOwnershipCLI(srcStoreStat, "profile store", false); err != nil {
		return nil, err
	}
	if legacy, lerr := lstatNullCLI(filepath.Join(srcTarget, profileCLIManagedProfileDB), "legacy profile database"); lerr != nil {
		return nil, lerr
	} else if legacy != nil {
		return nil, profileErr("source profile has an un-migrated legacy database; run trich-profile migrate first", 1)
	}
	for _, sidecar := range profileCLIDBSidecars {
		if stat, lerr := lstatNullCLI(filepath.Join(srcTarget, sidecar), "profile database"); lerr != nil {
			return nil, lerr
		} else if stat != nil {
			return nil, profileErr("source profile database has sidecar files; refusing to copy", 1)
		}
	}
	srcDoc, err := logic.ReadProfileStore(srcTarget, source)
	if err != nil {
		return nil, wrapProfileCLIError(err)
	}
	if srcDoc == nil {
		return nil, profileErr("source profile store not found", 1)
	}
	srcInitFiles := []string{}
	srcInit := filepath.Join(srcTarget, profileCLIManagedInitJSON)
	srcInitStat, err := lstatNullCLI(srcInit, "profile init file")
	if err != nil {
		return nil, err
	}
	if srcInitStat != nil {
		if err := validateOwnershipCLI(srcInitStat, "profile init file", false); err != nil {
			return nil, err
		}
		srcInitFiles = append(srcInitFiles, profileCLIManagedInitJSON)
	}
	hasInit := len(srcInitFiles) > 0
	if err := os.Mkdir(destDir, 0o700); err != nil {
		if os.IsExist(err) {
			return nil, profileErr("destination profile already exists", 1)
		}
		return nil, profileErr("cannot create destination profile directory", 1)
	}
	if err := os.Chmod(destDir, 0o700); err != nil {
		_ = os.Remove(destDir)
		return nil, profileErr("cannot create destination profile directory", 1)
	}
	created := []string{}
	cleanupAndReturn := func(retErr error) (map[string]any, error) {
		cleanupPartialCopyCLI(destDir, created)
		return nil, retErr
	}
	destDirStat, err := lstatNullCLI(destDir, "profile directory")
	if err != nil {
		return cleanupAndReturn(err)
	}
	if destDirStat == nil {
		return cleanupAndReturn(profileErr("cannot inspect destination profile directory", 1))
	}
	if err := validateOwnershipCLI(destDirStat, "profile directory", true); err != nil {
		return cleanupAndReturn(err)
	}
	destStore := filepath.Join(destDir, profileCLIManagedProfileJSON)
	created = append(created, profileCLIManagedProfileJSON)
	if err := writeCopiedProfileStoreCLI(srcDoc, destStore, dest); err != nil {
		return cleanupAndReturn(err)
	}
	if err := tightenFileModeCLI(destStore, "profile store"); err != nil {
		return cleanupAndReturn(err)
	}
	for _, filename := range srcInitFiles {
		destInit := filepath.Join(destDir, filename)
		created = append(created, filename)
		if err := copyRegularFileSecureCLI(filepath.Join(srcTarget, filename), destInit, "profile init file"); err != nil {
			return cleanupAndReturn(err)
		}
		if err := tightenFileModeCLI(destInit, "profile init file"); err != nil {
			return cleanupAndReturn(err)
		}
	}
	return map[string]any{
		"ok": true, "from": source, "to": dest, "dir": destDir, "db": true, "init": hasInit,
	}, nil
}

func profileUsageText() string {
	return strings.Join([]string{
		"usage: trich-profile [options] <command> [args]",
		"",
		"Native profile/global store (versioned JSON; see PROFILE-STORE.md) for",
		"window state, options and state, readable by Node and the Go launcher.",
		"",
		"options:",
		"  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)",
		"  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)",
		"  --global            use the user-level global opt store (opt commands and path only)",
		"  --json              print stable machine-readable JSON",
		"  --string            for set: store the argument as a JSON string",
		"  --root              for path: print the profile root instead of one profile",
		"  --yes, --force, --confirm, -y  confirm deleting a profile (never prompts)",
		"  -h, --help          show this help",
		"",
		"commands:",
		"  path                                  print the profile directory",
		"  path --root                           print the profile root (creates nothing)",
		"  --global path                         print the global opt store path (creates nothing)",
		"  profiles                              list profiles under the profile root, sorted",
		"  list | list profiles | profile list   aliases for profiles",
		"  get <opt|state> <key>                 print a value as JSON",
		"  set <opt|state> <key> <json>          store a JSON value (or use --string)",
		"  delete <opt|state> <key>              delete a key",
		"  list <opt|state>                      list keys and values, sorted",
		"  opt|state <get|set|delete|list> ...   shorthand for the store commands",
		"  --global opt <get|set|delete|list> .. user-level global opt store commands",
		"  migrate                               migrate all legacy profile.db/global.db stores",
		"  migrate --profile NAME | --profile-dir DIR  migrate one legacy profile store",
		"  migrate --global (or --global migrate) migrate legacy global.db -> global.json",
		"  delete-profile <name> --yes           delete a profile dir and managed files",
		"  remove <name> --yes                   alias for delete-profile",
		"  delete <name> --yes | delete --profile <name> --yes",
		"  profile delete|remove <name> --yes    alias for delete-profile",
		"  copy <source> <dest>                  copy profile.json and optional init.json",
		"  clone <source> <dest>                 alias for copy",
		"  copy --profile <source> <dest>        copy named profile to dest",
		"  profile copy|clone <source> <dest>    alias for copy",
		"  window                                print window state (or none)",
		"  window set <json>                     set width/height/maximized/fullscreen/bounds",
		"  window set --width N --height N [--maximized 0|1] [--fullscreen 0|1]",
		"  window clear                          clear saved window state",
		"  help                                  show this help",
		"",
		"default dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>",
		"profile root: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile",
		"profile store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>/profile.json",
		"global store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json",
		"  (legacy SQLite profile.db/global.db require explicit migrate; backup kept as *.db.bak)",
		"  --global is opt-only and cannot be combined with --profile, --profile-dir,",
		"  --root, or profile management commands; missing global reads do not create it;",
		"  opt get/set/delete/list precedence: defaults < global < profile < init config",
		"  (set creates the global store safely; never store secrets in opt stores)",
		"  option schema (trich-option-schema.mjs): known native options are type/range/enum",
		"  checked on opt set with structured option_value_invalid errors and no value",
		"  echo; unknown option names remain allowed for forward compatibility",
		"env: TRICH_NATIVE_PROFILE_DIR overrides the profile directory (store commands only)",
		"",
		"profile listing: valid names only (^[A-Z][a-z]+$), sorted by name; JSON has",
		"  root and profiles[] with dir/db/init presence, *_mode octal, *_safe and safe",
		"  flags. Listing only reads metadata; it never prints stored values or secrets.",
		"",
		"safety rules:",
		"  management commands always stay under the profile root (--profile-dir is rejected)",
		"  profile dirs/files must be current-user owned, non-symlink, and not group/other",
		"  writable; symlinked roots, directories, stores or init files are refused",
		"  delete requires explicit --yes/--force (no prompt), refuses unexpected entries,",
		"  and removes only owned regular managed files: profile.json, legacy profile.db/SQLite",
		"  sidecars/backup, init.json, opencode-mounts-extra.json; it never follows",
		"  symlinks or recurses",
		"  copy refuses to overwrite any existing destination and writes dir 0700,",
		"  profile.json 0600 and init config files 0600; copied store profile_name is updated",
		"  global store parent dir must be 0700 and global.json 0600, current-user owned,",
		"  non-symlink, with a valid schema_version/scope=global meta; invalid/unsafe",
		"  reads warn generically without values; profiles never list or delete it",
		"  writes use an explicit lock file and atomic temp+fsync+rename; no partial writes",
		"",
		"exit: 0 ok, 1 runtime/refused/safety error or missing profile, 2 invalid arguments/profile",
		"",
	}, "\n")
}

func profileEmitCLI(w io.Writer, text string) {
	io.WriteString(w, text+"\n")
}

func profileMissingKeyCLI(stderr io.Writer) (int, error) {
	io.WriteString(stderr, "trich-profile: key not found\n")
	return 1, nil
}

func profileGlobalReadErrorCLI(err error, create bool) error {
	text := err.Error()
	if !create && (strings.Contains(text, "symlink") || strings.Contains(text, "writable") ||
		strings.Contains(text, "unsafe") || strings.Contains(text, "owned")) {
		return profileErr("global option store is unavailable or unsafe ("+GlobalWarningCode+")", 1)
	}
	return profileErr("global option store is corrupt or invalid ("+GlobalWarningCode+")", 1)
}

func profileOpenGlobalReadCLI(env map[string]string, create bool) (map[string]any, error) {
	info := inspectGlobalPath(env)
	if info.state == "absent" {
		return map[string]any{}, nil
	}
	if info.state == "legacy" {
		return nil, profileErr("legacy global option database found; run trich-profile migrate --global first", 1)
	}
	if info.state != "ok" {
		return nil, profileErr("global option store is unavailable or unsafe ("+GlobalWarningCode+")", 1)
	}
	doc, err := logic.ReadGlobalStore(info.path)
	if err != nil {
		return nil, profileGlobalReadErrorCLI(err, create)
	}
	if doc == nil {
		return nil, profileErr("global option store is corrupt or invalid ("+GlobalWarningCode+")", 1)
	}
	options := make(map[string]any, len(doc.Opt))
	for key, raw := range doc.Opt {
		value, derr := decodeJSONValue(raw)
		if derr != nil {
			return nil, profileErr("global option store is corrupt or invalid ("+GlobalWarningCode+")", 1)
		}
		options[key] = value
	}
	return options, nil
}

func executeGlobalProfileCommandCLI(plan *profilePlan, env map[string]string, stdout, stderr io.Writer) (int, error) {
	opts := plan.opts
	if plan.kind == "get" {
		values, err := profileOpenGlobalReadCLI(env, false)
		if err != nil {
			return 0, err
		}
		value, ok := values[plan.key]
		if !ok {
			return profileMissingKeyCLI(stderr)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"scope": "global", "type": plan.storeType, "key": plan.key, "value": value,
			}))
		} else {
			profileEmitCLI(stdout, stableStringify(value))
		}
		return 0, nil
	}
	if plan.kind == "set" {
		store, err := logic.EnsureGlobalStore(globalPathCLI(env))
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		defer store.Close()
		if err := store.SetOpt(plan.key, plan.value); err != nil {
			return 0, wrapProfileCLIError(err)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"ok": true, "scope": "global", "type": plan.storeType, "key": plan.key, "value": plan.value,
			}))
		} else {
			profileEmitCLI(stdout, "ok")
		}
		return 0, nil
	}
	if plan.kind == "delete" {
		if _, err := profileOpenGlobalReadCLI(env, false); err != nil {
			return 0, err
		}
		deleted := false
		info := inspectGlobalPath(env)
		if info.state == "ok" {
			store, serr := logic.EnsureGlobalStore(info.path)
			if serr != nil {
				return 0, wrapProfileCLIError(serr)
			}
			var derr error
			deleted, derr = store.DeleteOpt(plan.key)
			store.Close()
			if derr != nil {
				return 0, wrapProfileCLIError(derr)
			}
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"ok": true, "scope": "global", "type": plan.storeType, "key": plan.key, "deleted": deleted,
			}))
		} else if deleted {
			profileEmitCLI(stdout, "deleted")
		} else {
			profileEmitCLI(stdout, "absent")
		}
		return 0, nil
	}
	if plan.kind == "list" {
		values, err := profileOpenGlobalReadCLI(env, false)
		if err != nil {
			return 0, err
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"scope": "global", "type": plan.storeType, "values": values,
			}))
		} else {
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				profileEmitCLI(stdout, key+"\t"+stableStringify(values[key]))
			}
		}
		return 0, nil
	}
	return 0, profileErr("unsupported command", 2)
}

func executeMigratePlanCLI(plan *profilePlan, env map[string]string, stdout io.Writer) (int, error) {
	var results []logic.MigrationResult
	switch plan.kind {
	case "migrate-global":
		res, err := logic.MigrateGlobalStore(globalPathCLI(env))
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		results = []logic.MigrationResult{res}
	case "migrate-profile":
		dir, err := resolveStoreProfileDirCLI(plan.name, nil, env)
		if err != nil {
			return 0, err
		}
		res, err := logic.MigrateProfileStore(dir, plan.name)
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		results = []logic.MigrationResult{res}
	case "migrate-profile-dir":
		dir, err := resolveStoreProfileDirCLI(plan.name, &plan.migrateD, env)
		if err != nil {
			return 0, err
		}
		res, err := logic.MigrateProfileDir(dir, plan.name)
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		results = []logic.MigrationResult{res}
	case "migrate-all":
		res, err := logic.MigrateAllStores(profileRootCLI(env), globalPathCLI(env))
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		results = res
	default:
		return 0, profileErr("unsupported command", 2)
	}
	if plan.opts.json {
		items := make([]any, 0, len(results))
		for _, result := range results {
			items = append(items, result.Map())
		}
		profileEmitCLI(stdout, stableStringify(map[string]any{"ok": true, "results": items}))
	} else {
		for _, result := range results {
			profileEmitCLI(stdout, logic.MigrationLine(result))
		}
	}
	return 0, nil
}

func executeProfilePlanCLI(plan *profilePlan, env map[string]string, stdout, stderr io.Writer) (int, error) {
	opts := plan.opts
	if plan.kind == "help" {
		return 0, nil
	}
	if strings.HasPrefix(plan.kind, "migrate-") {
		return executeMigratePlanCLI(plan, env, stdout)
	}
	if plan.kind == "path-root" {
		root := profileRootCLI(env)
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"root": root}))
		} else {
			profileEmitCLI(stdout, root)
		}
		return 0, nil
	}
	if plan.kind == "path-global" {
		path := globalPathCLI(env)
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"scope": "global", "path": path}))
		} else {
			profileEmitCLI(stdout, path)
		}
		return 0, nil
	}
	if opts.global {
		return executeGlobalProfileCommandCLI(plan, env, stdout, stderr)
	}
	if plan.kind == "profiles" {
		root, entries, err := listProfileEntriesCLI(env)
		if err != nil {
			return 0, err
		}
		if opts.json {
			profiles := make([]any, 0, len(entries))
			for _, entry := range entries {
				profiles = append(profiles, entry.mapValue())
			}
			profileEmitCLI(stdout, stableStringify(map[string]any{"root": root, "profiles": profiles}))
		} else {
			for _, profile := range entries {
				dirMode := "-"
				if profile.dirMode != nil {
					dirMode = *profile.dirMode
				}
				dbMode := "-"
				if profile.dbMode != nil {
					dbMode = *profile.dbMode
				}
				initMode := "-"
				if profile.initMode != nil {
					initMode = *profile.initMode
				}
				profileEmitCLI(stdout, profile.name+
					"\tdir="+bool01CLI(profile.dir)+
					"\tdb="+bool01CLI(profile.db)+
					"\tinit="+bool01CLI(profile.init)+
					"\tsafe="+bool01CLI(profile.safe)+
					"\tdir_mode="+dirMode+
					"\tdb_mode="+dbMode+
					"\tinit_mode="+initMode)
			}
		}
		return 0, nil
	}
	if plan.kind == "profile-delete" {
		if err := deleteProfileCLI(plan.name, opts, env); err != nil {
			return 0, err
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"ok": true, "profile": plan.name, "deleted": true}))
		} else {
			profileEmitCLI(stdout, "deleted "+plan.name)
		}
		return 0, nil
	}
	if plan.kind == "profile-copy" {
		result, err := copyProfileCLI(plan.source, plan.dest, opts, env)
		if err != nil {
			return 0, err
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(result))
		} else {
			profileEmitCLI(stdout, "copied "+plan.source+" -> "+plan.dest)
		}
		return 0, nil
	}
	dir, err := resolveStoreProfileDirCLI(opts.profile, opts.profileDir, env)
	if err != nil {
		return 0, err
	}
	store, err := logic.EnsureProfileStore(dir, opts.profile)
	if err != nil {
		return 0, wrapProfileCLIError(err)
	}
	defer store.Close()
	if plan.kind == "path" {
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"profile": store.Name(), "dir": dir, "db": store.Path()}))
		} else {
			profileEmitCLI(stdout, dir)
		}
		return 0, nil
	}
	if plan.kind == "get" {
		var value any
		var ok bool
		if plan.storeType == "opt" {
			value, ok, err = store.GetOpt(plan.key)
		} else {
			value, ok, err = store.GetState(plan.key)
		}
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		if !ok {
			return profileMissingKeyCLI(stderr)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"profile": store.Name(), "type": plan.storeType, "key": plan.key, "value": value,
			}))
		} else {
			profileEmitCLI(stdout, stableStringify(value))
		}
		return 0, nil
	}
	if plan.kind == "set" {
		if plan.storeType == "opt" {
			err = store.SetOpt(plan.key, plan.value)
		} else {
			err = store.SetState(plan.key, plan.value)
		}
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"ok": true, "profile": store.Name(), "type": plan.storeType, "key": plan.key, "value": plan.value,
			}))
		} else {
			profileEmitCLI(stdout, "ok")
		}
		return 0, nil
	}
	if plan.kind == "delete" {
		var deleted bool
		if plan.storeType == "opt" {
			deleted, err = store.DeleteOpt(plan.key)
		} else {
			deleted, err = store.DeleteState(plan.key)
		}
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"ok": true, "profile": store.Name(), "type": plan.storeType, "key": plan.key, "deleted": deleted,
			}))
		} else if deleted {
			profileEmitCLI(stdout, "deleted")
		} else {
			profileEmitCLI(stdout, "absent")
		}
		return 0, nil
	}
	if plan.kind == "list" {
		var values map[string]any
		if plan.storeType == "opt" {
			values, err = store.ListOpt()
		} else {
			values, err = store.ListState()
		}
		if err != nil {
			return 0, wrapProfileCLIError(err)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{
				"profile": store.Name(), "type": plan.storeType, "values": values,
			}))
		} else {
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				profileEmitCLI(stdout, key+"\t"+stableStringify(values[key]))
			}
		}
		return 0, nil
	}
	if plan.kind == "window-get" {
		w, werr := store.GetWindow()
		if werr != nil {
			return 0, wrapProfileCLIError(werr)
		}
		var window any
		if w != nil {
			window = windowMapCLI(w)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"profile": store.Name(), "window": window}))
		} else if w == nil {
			profileEmitCLI(stdout, "none")
		} else {
			profileEmitCLI(stdout, stableStringify(window))
		}
		return 0, nil
	}
	if plan.kind == "window-set" {
		if werr := markSavedLegacyDefaultWindow(store, plan.window); werr != nil {
			return 0, wrapProfileCLIError(werr)
		}
		normalized, werr := store.SetWindow(plan.window)
		if werr != nil {
			return 0, wrapProfileCLIError(werr)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"ok": true, "profile": store.Name(), "window": windowMapCLI(normalized)}))
		} else {
			profileEmitCLI(stdout, "ok")
		}
		return 0, nil
	}
	if plan.kind == "window-clear" {
		cleared, werr := store.ClearWindow()
		if werr != nil {
			return 0, wrapProfileCLIError(werr)
		}
		if opts.json {
			profileEmitCLI(stdout, stableStringify(map[string]any{"ok": true, "profile": store.Name(), "cleared": cleared}))
		} else {
			profileEmitCLI(stdout, "ok")
		}
		return 0, nil
	}
	return 0, profileErr("unsupported command", 2)
}

func bool01CLI(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func profileCLIFail(stderr io.Writer, err error) int {
	code := 1
	message := "runtime error"
	if perr, ok := err.(*profileCLIError); ok {
		code = perr.code
		message = perr.message
	} else if err != nil {
		message = err.Error()
	}
	fmt.Fprintf(stderr, "trich-profile: %s\n", message)
	if code == 2 {
		io.WriteString(stderr, "trich-profile: try --help\n")
	}
	return code
}

// ProfileMain is the Go entry point for bin/trich-profile.
func ProfileMain(argv []string, envList []string, stdout, stderr io.Writer) int {
	env := profileEnvMapCLI(envList)
	parsed, err := parseProfileCLI(argv)
	if err != nil {
		return profileCLIFail(stderr, err)
	}
	if parsed.opts.help {
		io.WriteString(stdout, profileUsageText())
		return 0
	}
	plan, err := planProfileCommandCLI(parsed)
	if err != nil {
		return profileCLIFail(stderr, err)
	}
	code, err := executeProfilePlanCLI(plan, env, stdout, stderr)
	if err != nil {
		return profileCLIFail(stderr, wrapProfileCLIError(err))
	}
	return code
}
