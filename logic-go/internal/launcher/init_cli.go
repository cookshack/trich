package launcher

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// Go implementation of bin/trich-init.mjs (declarative init.json extractor).
// The wrapper bin/trich-init execs the binary built from cmd/trich-init; the
// Node .mjs remains as the reference/oracle for parity tests.

type initCLIOpts struct {
	profile    string
	profileDir *string
	initFile   *string
	json       bool
	quiet      bool
	check      bool
	help       bool
}

func initUsageText() string {
	return strings.Join([]string{
		"usage: trich-init [options]",
		"",
		"Validate a native profile init config (init.json) and emit a deterministic",
		"config (read-only). Input schema: " + InitInputSchema + "; stable JSON output schema: " + InitSchema,
		"",
		"options:",
		"  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)",
		"  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)",
		"  --init FILE         explicit init.json source path",
		"                      (default: <profile-dir>/init.json)",
		"  --json              print stable JSON on stdout (keys recursively sorted)",
		"  --quiet             suppress the human summary (does not suppress --json)",
		"  --check             validate/generate without writing (normal mode is also read-only)",
		"  -h, --help          show this help",
		"",
		"paths:",
		"  default profile dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>",
		"  env: TRICH_NATIVE_PROFILE_DIR overrides the profile dir; CLI --profile-dir wins",
		"  missing init: exit 0 with empty config and warning init_missing",
		"  init file: regular, non-symlink, current-user owned, not group/other writable",
		"  profile dir (default init path): non-symlink, current-user owned, not group/other writable",
		"  --init FILE resolves relative to cwd; tool never writes the profile store or reads secrets/auth",
		"",
		"declarative init.json (parsed as JSON with no JS evaluation):",
		"  schema \"trich-init-input/v1\" (required, exact match; unknown fields rejected)",
		"  fields (all optional except schema):",
		"    options:  { \"<option name>\": <JSON value>, ... }  option value; last JSON key wins",
		"              finite JSON only, bounded nesting depth; option name ^[A-Za-z0-9][A-Za-z0-9._-]*$",
		"    go:       [ { \"key\": \"...\", \"name\": \"...\", \"path\": \"...\" }, ... ]",
		"    bindings: [ { \"key\": \"...\", \"command\": \"...\", \"surfaces\": [\"processes\"]? }, ... ]",
		"              (optional non-empty surfaces scope to named host surfaces;",
		"               omitted scope is global, valid names: about, ascii, buffers,",
		"               calendar, code, code-sessions, core, describe, describe-bindings,",
		"               describe-command, describe-key, dir, docker, docker-details,",
		"               editable, global, man, markdown, messages, options, output,",
		"               processes, samples, search, test-buf, vc)",
		"    places:   [ { \"name\": \"...\", \"path\": \"...\", \"key\": \"...\"? }, ... ]",
		"              with key also registers \"go <lower name>\" command + binding",
		"    commands: [ { \"name\": \"...\", \"path\": \"...\" }, ... ]",
		"              declarative open-path command",
		"    roots:    [ \"/path\", ... ]  (explicit root entries)",
		"  fixed processing order: options, go, places, commands, bindings, roots",
		"  bounds: file <= 1 MiB, each section <= 1024 entries, option depth <= 64;",
		"          names/keys/paths/places validated before output",
		"  derived fields (resolved_path, warnings, effective roots) are rejected as unknown",
		"",
		"paths (go/place/root):",
		"  must start with /, ~/~/, :, or home:; ~user rejected; relative paths rejected",
		"  :foo and home:foo expand to $HOME/foo; ~ is $HOME; duplicate / and .. collapsed",
		"  existing paths use realpath; nonexistent paths stay lexical and add warning path_missing",
		"  roots: path itself when existing dir or raw ends with /; otherwise its parent dir;",
		"         plus explicit roots. / is rejected. roots sorted unique.",
		"",
		"json output:",
		"  fields: schema, profile, init_file, options, commands, bindings, places, roots, warnings",
		"  command: {name, kind:\"go\", key|null, description, path, resolved_path, place}",
		"  binding: {key, command}; place: {name, path, resolved_path}; warning: {code}",
		"  arrays sorted: commands/places by name, bindings by key, roots/warnings by value",
		"  options object keys sorted; option value object keys sorted recursively",
		"  warnings codes: init_missing, path_missing",
		"",
		"human output: profile/init/options/commands/bindings/places/roots counts + warnings",
		"",
		"exit: 0 ok/warnings, 1 init load/runtime failure, 2 invalid args/profile/syntax/validation",
		"",
	}, "\n")
}

func parseInitCLI(argv []string) (initCLIOpts, []string, error) {
	opts := initCLIOpts{profile: ProfileDefault}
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
		if arg == "--quiet" {
			opts.quiet = true
			continue
		}
		if arg == "--check" {
			opts.check = true
			continue
		}
		if arg == "--help" || arg == "-h" {
			opts.help = true
			continue
		}
		optionValue := func(name string) (string, bool, error) {
			if arg == name {
				if i+1 >= len(argv) {
					return "", false, newInitError("invalid_arguments", "missing value for "+name, 2)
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
		if value, ok, err := optionValue("--init"); err != nil {
			return opts, positional, err
		} else if ok {
			file := value
			opts.initFile = &file
			continue
		}
		return opts, positional, newInitError("invalid_arguments", "unknown option", 2)
	}
	return opts, positional, nil
}

func initHomeDir(env map[string]string) string {
	return userHome(env)
}

func resolveInitFileCLI(initOverride string) (string, error) {
	if initOverride == "" || hasControl(initOverride) {
		return "", newInitError("invalid_init_path", "invalid init file path", 2)
	}
	abs, err := filepath.Abs(initOverride)
	if err != nil {
		return "", newInitError("invalid_init_path", "invalid init file path", 2)
	}
	return abs, nil
}

func loadInitConfigCLI(profile string, profileDirOpt, initFileOpt *string, env map[string]string) (*initConfig, error) {
	if err := validateInitProfileName(profile); err != nil {
		return nil, err
	}
	home := initHomeDir(env)
	profileDir, err := resolveProfileDirCLI(profile, profileDirOpt, env)
	if err != nil {
		return nil, err
	}
	if initFileOpt != nil {
		initFile, err := resolveInitFileCLI(*initFileOpt)
		if err != nil {
			return nil, err
		}
		missing, err := inspectInitFile(initFile)
		if err != nil {
			return nil, err
		}
		if missing {
			return emptyInitResult(profile, initFile, "init_missing"), nil
		}
		return loadDeclarativeConfig(profile, initFile, home)
	}
	evaluated, err := evaluateProfileInit(profile, profileDir, home)
	if err != nil {
		return nil, err
	}
	return evaluated.Result, nil
}

func initConfigJSONObject(cfg *initConfig) map[string]any {
	warnings := make([]any, 0, len(cfg.Warnings))
	for _, code := range cfg.Warnings {
		warnings = append(warnings, map[string]any{"code": code})
	}
	options := cfg.Options
	if options == nil {
		options = map[string]any{}
	}
	commands := cfg.Commands
	if commands == nil {
		commands = []any{}
	}
	bindings := cfg.Bindings
	if bindings == nil {
		bindings = []any{}
	}
	places := cfg.Places
	if places == nil {
		places = []any{}
	}
	roots := cfg.Roots
	if roots == nil {
		roots = []string{}
	}
	return map[string]any{
		"schema":    cfg.Schema,
		"profile":   cfg.Profile,
		"init_file": cfg.InitFile,
		"options":   options,
		"commands":  commands,
		"bindings":  bindings,
		"places":    places,
		"roots":     roots,
		"warnings":  warnings,
	}
}

func formatInitHuman(cfg *initConfig) string {
	lines := []string{
		"profile: " + cfg.Profile,
		"init: " + cfg.InitFile,
		"options: " + strconv.Itoa(len(cfg.Options)),
		"commands: " + strconv.Itoa(len(cfg.Commands)),
		"bindings: " + strconv.Itoa(len(cfg.Bindings)),
		"places: " + strconv.Itoa(len(cfg.Places)),
		"roots: " + strconv.Itoa(len(cfg.Roots)),
	}
	for _, warning := range cfg.Warnings {
		lines = append(lines, "warning: "+warning)
	}
	return strings.Join(lines, "\n") + "\n"
}

func initCLIFail(stderr io.Writer, err error, jsonMode bool) int {
	code := "runtime_error"
	message := "runtime error"
	exit := 1
	if ie, ok := err.(*initError); ok {
		code = ie.Code
		message = ie.Message
		if ie.ExitCode != 0 {
			exit = ie.ExitCode
		}
	}
	if jsonMode {
		payload := map[string]any{
			"schema": InitSchema,
			"error":  map[string]any{"code": code, "message": message},
		}
		io.WriteString(stderr, stableStringify(payload)+"\n")
	} else {
		fmt.Fprintf(stderr, "trich-init: error: %s: %s\n", code, message)
		if exit == 2 {
			io.WriteString(stderr, "trich-init: try --help\n")
		}
	}
	return exit
}

// InitMain is the Go entry point for bin/trich-init.
func InitMain(argv []string, envList []string, stdout, stderr io.Writer) int {
	jsonMode := false
	for _, arg := range argv {
		if arg == "--json" {
			jsonMode = true
			break
		}
	}
	opts, positional, err := parseInitCLI(argv)
	if err != nil {
		return initCLIFail(stderr, err, jsonMode)
	}
	jsonMode = opts.json
	if opts.help || (len(positional) == 1 && positional[0] == "help") {
		io.WriteString(stdout, initUsageText())
		return 0
	}
	if len(positional) > 0 {
		return initCLIFail(stderr, newInitError("invalid_arguments", "unexpected argument", 2), jsonMode)
	}
	env := profileConfigEnvMap(envList)
	config, lerr := loadInitConfigCLI(opts.profile, opts.profileDir, opts.initFile, env)
	if lerr != nil {
		return initCLIFail(stderr, lerr, jsonMode)
	}
	if opts.json {
		io.WriteString(stdout, stableStringify(initConfigJSONObject(config))+"\n")
	} else if !opts.quiet {
		io.WriteString(stdout, formatInitHuman(config))
	}
	return 0
}
