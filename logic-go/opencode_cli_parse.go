package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type ocContainerOpts struct {
	runtime             *string
	work                *string
	contextID           string
	port                *int
	runtimeKind         string
	image               string
	nativeBin           string
	opencodeBin         *string
	json                bool
	bufferID            *string
	workspaceID         *string
	worktreeDir         *string
	dataDir             *string
	authPath            *string
	home                *string
	added               []ocExtraEntry
	selected            []string
	selectedProvided    bool
	extraProvided       bool
	workProvided        bool
	contextProvided     bool
	portProvided        bool
	runtimeKindProvided bool
	imageProvided       bool
	opencodeBinProvided bool
	worktreeProvided    bool
	dataProvided        bool
	authProvided        bool
	homeProvided        bool
	forwarded           []string
	lines               *int
	all                 bool
	restart             bool
	help                bool
}

func ocDefaultNativeBin() string {
	if root := os.Getenv("TRICH_OPENCODE_ROOT"); root != "" {
		return filepath.Join(root, "bin", "trich")
	}
	return filepath.Join(ocRepoRoot(), "bin", "trich")
}

func ocUsage() string {
	defaultRuntime := filepath.Join(ocEnvOr("XDG_STATE_HOME", filepath.Join(ocEnvOr("HOME", "/home/matt"), ".local", "state")),
		"trich", "opencode")
	return `usage: trich-opencode <command> [options]
       trich-opencode buffer <subcommand> [options]

One ` + ocDefaultImage + ` container per native runtime/context in legacy mode, or one
per Code buffer (--buffer-id/--workspace-id) with per-buffer mount selection.

commands:
  run [options] [--] [trich args...]
        start/reuse the container, then run trich attached to it
        (legacy runtime mode without ids; per-buffer with --buffer-id/--workspace-id)
  ensure [options] [--json]      (aliases: start, up)
        per-buffer: start/reuse container and print a non-secret JSON summary
  resume [options] [--json]
        per-buffer: reuse running container, or restart from saved server.json
        spec (fresh password, exact saved work/mounts/ro/data/worktree/image/
        runtime/entrypoint/port); no work/mounts flags needed
  restart [options] [--json]
        per-buffer: stop/remove the container and start a fresh one from the
        saved server.json spec (used after a host network change; data/session
        store preserved)
  candidates --cwd DIR [--extra JSON|--extra-json FILE] [--home DIR] [--json]
        read-only list of Trich-style mount candidates and defaultSelection
  prune [--runtime DIR] [--context-id ID] [--json]
        remove stale owned per-buffer containers/metadata and orphan dirs;
        never touches foreign/mismatched containers or live healthy containers
  status [--runtime DIR] [--json] [--all]
        inspect recorded container/labels/health (read-only); legacy runtime
        status without ids, per-buffer with --buffer-id/--workspace-id, all
        buffers with --all (or with no legacy metadata when buffers exist)
  stop [--runtime DIR] [--json] [--all]
        verify labels/identity, stop/remove the container, clean metadata
        and password (keeps opencode.log); legacy runtime, one buffer with
        --buffer-id/--workspace-id, or all buffers with --all
  stop-all [--runtime DIR] [--json]
        stop/remove all owned per-buffer (and legacy) containers in runtime
  logs [--runtime DIR] [--buffer-id ID|--workspace-id ID] [-n N]
        print the last N lines of opencode.log (default 80)

buffer <subcommand> is an alias for ensure/start/up/resume/stop/status/logs/
candidates/prune (e.g. trich-opencode buffer ensure ...).

container options:
  --runtime DIR           runtime dir (default: ` + defaultRuntime + `)
  --cwd DIR               buffer current dir (default: current directory)
  --context-id ID         native context id (default: ctx)
  --port N                fixed loopback host port (default: ephemeral)
  --runtime-kind KIND     auto|docker|podman (default: auto)
  --image NAME            container image (default: ` + ocDefaultImage + `)
  --native-bin PATH       trich executable (default: bin/trich)
  --opencode-bin PATH     container entrypoint override (default: image entrypoint;
                          runtime --init keeps PID 1 reaping)
  --buffer-id ID          Code buffer id for per-buffer mode
  --workspace-id ID       Code workspace/session id (defaults to --buffer-id)
  --worktree-dir DIR      per-buffer worktree root (default: <home>/worktrees/<workspace-id>;
        existing user-owned 0700/0750/0755/0775 ok, new roots 0700)
  --data-dir DIR          private opencode data dir (default: <metadata>/data)
  --auth-path FILE        host auth.json mounted read-only (default: <home>/.local/share/opencode/auth.json)
  --home DIR              host home for ~ expansion and .gitignore/config/agents (default: $HOME)
  --extra JSON            code.mounts.extra JSON array: string or {path,ro,value}
  --extra-json FILE       file containing that JSON array
  --selected JSON|FILE    explicit subset of known candidate dirs (builtins plus
        --extra); cannot add paths or flip ro; defaults to candidates with value 1
  --json                  JSON output for ensure/status/stop/resume/prune/candidates (ensure always prints JSON)
  --                      end of trich-opencode options; rest goes to trich
  -h, --help              show this help

Per-buffer metadata lives under RUNTIME/opencode/buffers/<buffer-id>/ (0700,
server.json/password/log 0600). server.json persists the full non-secret spec
(buffer/workspace/context, work/worktree/data/auth/home, image/runtime_kind/
opencode_bin, explicit port, selected mounts/ro, hash/canonical). ensure/resume
JSON includes password_file (path only; read 0600 in memory). Only selected
extra directories are mounted (same-path workspace rw, selected extras with
ro, private data dir, read-only auth.json/.gitignore/config/agents, worktree
root rw). OPENCODE_PASSWORD and TRICH_OPENCODE_AUTH never appear on argv,
status/ensure/resume outputs, server.json, logs or errors. Containers outlive
the host; use stop/stop-all/prune for cleanup.
`
}

var ocPortRe = regexp.MustCompile(`^[0-9]+$`)

func ocNeed(argv []string, i int, arg string) (string, error) {
	if i+1 >= len(argv) {
		return "", ocNewErr("missing value for "+arg, 2)
	}
	return argv[i+1], nil
}

func ocParseContainerArgs(argv []string, mode string) (*ocContainerOpts, error) {
	isRun := mode == "run"
	opts := &ocContainerOpts{
		contextID:           "ctx",
		runtimeKind:         "auto",
		image:               ocDefaultImage,
		nativeBin:           ocDefaultNativeBin(),
		runtimeKindProvided: false,
	}
	owned := map[string]bool{
		"--runtime": true, "--runtime-dir": true, "--cwd": true, "--opencode-url": true,
		"--opencode-token-env": true, "--buffer-id": true, "--workspace-id": true,
		"--worktree-dir": true, "--data-dir": true, "--auth-path": true, "--home": true,
		"--extra": true, "--extra-json": true, "--selected": true,
	}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			if !isRun {
				return nil, ocNewErr("unexpected argument: -- (see --help)", 2)
			}
			opts.forwarded = append(opts.forwarded, argv[i+1:]...)
			break
		}
		switch arg {
		case "--runtime", "--runtime-dir":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.runtime = &v
			i++
			continue
		case "--cwd":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.work = &v
			opts.workProvided = true
			i++
			continue
		case "--context-id":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.contextID = v
			opts.contextProvided = true
			i++
			continue
		case "--port":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			n, perr := strconv.Atoi(raw)
			if !ocPortRe.MatchString(raw) || perr != nil || n < 1 || n > 65535 {
				return nil, ocNewErr("--port must be an integer in 1..65535 (got "+raw+")", 2)
			}
			opts.port = &n
			opts.portProvided = true
			i++
			continue
		case "--runtime-kind":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			kind, verr := ocValidateRuntimeKind(raw)
			if verr != nil {
				return nil, verr
			}
			opts.runtimeKind = kind
			opts.runtimeKindProvided = true
			i++
			continue
		case "--image":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.image = raw
			if strings.TrimSpace(opts.image) == "" {
				return nil, ocNewErr("--image must be non-empty", 2)
			}
			opts.imageProvided = true
			i++
			continue
		case "--native-bin":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.nativeBin = raw
			i++
			continue
		case "--opencode-bin":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw) == "" {
				return nil, ocNewErr("--opencode-bin must be non-empty", 2)
			}
			v := raw
			opts.opencodeBin = &v
			opts.opencodeBinProvided = true
			i++
			continue
		case "--buffer-id":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			v, verr := ocValidateIdentity(raw, "--buffer-id")
			if verr != nil {
				return nil, verr
			}
			opts.bufferID = &v
			i++
			continue
		case "--workspace-id":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			v, verr := ocValidateIdentity(raw, "--workspace-id")
			if verr != nil {
				return nil, verr
			}
			opts.workspaceID = &v
			i++
			continue
		case "--worktree-dir":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw) == "" {
				return nil, ocNewErr("--worktree-dir must be non-empty", 2)
			}
			v := raw
			opts.worktreeDir = &v
			opts.worktreeProvided = true
			i++
			continue
		case "--data-dir":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw) == "" {
				return nil, ocNewErr("--data-dir must be non-empty", 2)
			}
			v := raw
			opts.dataDir = &v
			opts.dataProvided = true
			i++
			continue
		case "--auth-path":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw) == "" {
				return nil, ocNewErr("--auth-path must be non-empty", 2)
			}
			v := raw
			opts.authPath = &v
			opts.authProvided = true
			i++
			continue
		case "--home":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw) == "" {
				return nil, ocNewErr("--home must be non-empty", 2)
			}
			v := raw
			opts.home = &v
			opts.homeProvided = true
			i++
			continue
		case "--extra":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if err := ocParseExtraOption(raw, opts, "--extra"); err != nil {
				return nil, err
			}
			opts.extraProvided = true
			i++
			continue
		case "--extra-json":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if err := ocParseExtraFileOption(raw, opts, "--extra-json"); err != nil {
				return nil, err
			}
			opts.extraProvided = true
			i++
			continue
		case "--selected":
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if err := ocParseSelectedOption(raw, opts); err != nil {
				return nil, err
			}
			i++
			continue
		case "--json":
			if !isRun {
				opts.json = true
				continue
			}
		case "--help", "-h":
			return nil, ocNewErr("HELP", 0)
		}
		if isRun {
			name := arg
			if idx := strings.Index(arg, "="); idx >= 0 {
				name = arg[:idx]
			}
			if owned[name] {
				return nil, ocNewErr("trich-opencode owns "+name+"; pass trich options after --", 2)
			}
			opts.forwarded = append(opts.forwarded, arg)
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return nil, ocNewErr("unknown option: "+arg+" (see --help)", 2)
		}
		return nil, ocNewErr("unexpected argument: "+arg+" (see --help)", 2)
	}
	if opts.contextID == "" || ocHasUnsafePathChars(opts.contextID) {
		return nil, ocNewErr("--context-id must be a non-empty string without control characters", 2)
	}
	opts.image = ocNormalizeImageName(opts.image)
	return opts, nil
}

type ocLookupOpts struct {
	runtime     *string
	json        bool
	lines       *int
	help        bool
	all         bool
	bufferID    *string
	workspaceID *string
}

func ocParseLookupArgs(argv []string, command string) (*ocLookupOpts, error) {
	opts := &ocLookupOpts{}
	allowJson := command == "status" || command == "stop" || command == "stop-all"
	allowAll := command == "status" || command == "stop"
	allowLines := command == "logs"
	allowBuffer := command != "stop-all"
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--help" || arg == "-h":
			opts.help = true
		case arg == "--json":
			if !allowJson {
				return nil, ocNewErr("--json is not valid for this command", 2)
			}
			opts.json = true
		case arg == "--all":
			if !allowAll {
				return nil, ocNewErr("--all is not valid for this command", 2)
			}
			opts.all = true
		case arg == "--runtime":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.runtime = &v
			i++
		case arg == "--buffer-id":
			if !allowBuffer {
				return nil, ocNewErr("--buffer-id is not valid for this command", 2)
			}
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			id, verr := ocValidateIdentity(v, "--buffer-id")
			if verr != nil {
				return nil, verr
			}
			opts.bufferID = &id
			i++
		case arg == "--workspace-id":
			if !allowBuffer {
				return nil, ocNewErr("--workspace-id is not valid for this command", 2)
			}
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			id, verr := ocValidateIdentity(v, "--workspace-id")
			if verr != nil {
				return nil, verr
			}
			opts.workspaceID = &id
			i++
		case arg == "-n" || arg == "--lines":
			if !allowLines {
				return nil, ocNewErr(arg+" is only valid with logs", 2)
			}
			raw, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if !ocPortRe.MatchString(raw) {
				return nil, ocNewErr("invalid line count: "+raw+" (want a non-negative integer)", 2)
			}
			n, _ := strconv.Atoi(raw)
			opts.lines = &n
			i++
		case strings.HasPrefix(arg, "-n") && len(arg) > 2 && allowLines:
			raw := arg[2:]
			if !ocPortRe.MatchString(raw) {
				return nil, ocNewErr("invalid line count: "+raw+" (want a non-negative integer)", 2)
			}
			n, _ := strconv.Atoi(raw)
			opts.lines = &n
		case strings.HasPrefix(arg, "-"):
			return nil, ocNewErr("unknown option: "+arg+" (see --help)", 2)
		default:
			return nil, ocNewErr("unexpected argument: "+arg+" (see --help)", 2)
		}
	}
	if opts.all && (opts.bufferID != nil || opts.workspaceID != nil) {
		return nil, ocNewErr("--all cannot be combined with --buffer-id/--workspace-id", 2)
	}
	return opts, nil
}

type ocCandidatesOpts struct {
	work  *string
	home  *string
	added []ocExtraEntry
	json  bool
	help  bool
}

func ocParseCandidatesArgs(argv []string) (*ocCandidatesOpts, error) {
	opts := &ocCandidatesOpts{}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "--help", "-h":
			opts.help = true
		case "--json":
			opts.json = true
		case "--cwd":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.work = &v
			i++
		case "--home":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" {
				return nil, ocNewErr("--home must be non-empty", 2)
			}
			opts.home = &v
			i++
		case "--extra":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			containerOpts := &ocContainerOpts{}
			if err := ocParseExtraOption(v, containerOpts, "--extra"); err != nil {
				return nil, err
			}
			opts.added = append(opts.added, containerOpts.added...)
			i++
		case "--extra-json":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			containerOpts := &ocContainerOpts{}
			if err := ocParseExtraFileOption(v, containerOpts, "--extra-json"); err != nil {
				return nil, err
			}
			opts.added = append(opts.added, containerOpts.added...)
			i++
		default:
			if strings.HasPrefix(arg, "-") {
				return nil, ocNewErr("unknown option: "+arg+" (see --help)", 2)
			}
			return nil, ocNewErr("unexpected argument: "+arg+" (see --help)", 2)
		}
	}
	if !opts.help && opts.work == nil {
		return nil, ocNewErr("missing --cwd DIR for candidates", 2)
	}
	return opts, nil
}

type ocPruneOpts struct {
	runtime         *string
	contextID       string
	contextProvided bool
	json            bool
	help            bool
}

func ocParsePruneArgs(argv []string) (*ocPruneOpts, error) {
	opts := &ocPruneOpts{contextID: "ctx"}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "--help", "-h":
			opts.help = true
		case "--json":
			opts.json = true
		case "--runtime", "--runtime-dir":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.runtime = &v
			i++
		case "--context-id":
			v, err := ocNeed(argv, i, arg)
			if err != nil {
				return nil, err
			}
			opts.contextID = v
			opts.contextProvided = true
			i++
		default:
			if strings.HasPrefix(arg, "-") {
				return nil, ocNewErr("unknown option: "+arg+" (see --help)", 2)
			}
			return nil, ocNewErr("unexpected argument: "+arg+" (see --help)", 2)
		}
	}
	if opts.contextID == "" || ocHasUnsafePathChars(opts.contextID) {
		return nil, ocNewErr("--context-id must be a non-empty string without control characters", 2)
	}
	return opts, nil
}

func ocResolveRuntimeArg(value *string) string {
	raw := ""
	if value != nil {
		raw = *value
	} else {
		raw = filepath.Join(ocEnvOr("XDG_STATE_HOME", filepath.Join(ocEnvOr("HOME", "/home/matt"), ".local", "state")),
			"trich", "opencode")
	}
	return ocPathResolve(raw)
}

func ocValidateWork(value *string, homeOpt *string) (string, error) {
	baseHome := ocHomeFallback()
	if homeOpt != nil && *homeOpt != "" {
		baseHome = *homeOpt
	}
	raw := ""
	if value != nil {
		raw = *value
	} else {
		raw = ocWorkCwd()
	}
	canon, _, err := ocCanonicalizeHostPath(raw, "--cwd", baseHome, ocCanonOpts{mustExist: true, kind: "dir"})
	if err != nil {
		var ce *ocCliError
		if errorsAs(err, &ce) {
			return "", err
		}
		return "", ocNewErr("--cwd is not accessible: "+raw+" ("+err.Error()+")", 2)
	}
	return canon, nil
}

func errorsAs(err error, target **ocCliError) bool {
	if ce, ok := err.(*ocCliError); ok {
		*target = ce
		return true
	}
	return false
}

func ocResolveHomeDir(opts *ocContainerOpts) (string, error) {
	baseHome := ocHomeFallback()
	raw := baseHome
	label := "HOME"
	if opts.home != nil {
		raw = *opts.home
		label = "--home"
	}
	p, err := ocValidatePathSyntax(raw, label, baseHome)
	if err != nil {
		return "", err
	}
	st, err := ocAssertNoSymlinkComponents(p, label)
	if err != nil {
		return "", err
	}
	if st == nil {
		if opts.home != nil {
			return "", ocNewErr("--home is not accessible: "+p, 2)
		}
		return p, nil
	}
	if !st.IsDir() {
		if opts.home != nil {
			return "", ocNewErr("--home is not a directory: "+p, 2)
		}
		return p, nil
	}
	real, rerr := filepath.EvalSymlinks(p)
	if rerr != nil {
		return p, nil
	}
	return ocNormalDir(real), nil
}

func ocExtraMountsFor(work string, homeOpt *string) []ocMountEntry {
	out := []ocMountEntry{}
	homeRaw := os.Getenv("HOME")
	if homeOpt != nil {
		homeRaw = *homeOpt
	}
	if homeRaw == "" {
		return out
	}
	baseHome := ocHomeFallback()
	home, _, err := ocCanonicalizeHostPath(homeRaw, "HOME", baseHome, ocCanonOpts{kind: "dir"})
	if err != nil {
		return out
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(home, ".gitignore"), ".gitignore mount", home, "file"); err == nil && ok {
		out = append(out, ocMountEntry{src: p, dest: ocContainerHome + "/.gitignore", ro: 1, label: "gitignore", kind: "file"})
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(home, ".config", "opencode", "opencode.json"),
		"config mount", home, "file"); err == nil && ok {
		out = append(out, ocMountEntry{src: p, dest: ocContainerHome + "/.config/opencode/opencode.json", ro: 1, label: "config", kind: "file"})
	}
	if p, ok, err := ocCanonicalizeIfExists(filepath.Join(work, "agents"), "agents mount", home, "dir"); err == nil && ok {
		out = append(out, ocMountEntry{src: p, dest: ocContainerHome + "/.config/opencode/agent", ro: 1, label: "agents", kind: "dir"})
	}
	return out
}

func ocPrepareAuthSource(metadataDir string) (string, error) {
	baseHome := ocHomeFallback()
	host := ocHostAuthPath(baseHome)
	if host != "" {
		info, st, err := ocCanonicalizeHostPath(host, "auth source", baseHome, ocCanonOpts{})
		if err != nil {
			return "", err
		}
		if st != nil && st.Mode().IsRegular() {
			return info, nil
		}
		if st == nil {
			if err := os.MkdirAll(filepath.Dir(info), 0o700); err == nil {
				if werr := ocWritePrivateFile(info, "{}\n", "host auth file"); werr == nil {
					if stat, serr := os.Stat(info); serr == nil && stat.Mode().IsRegular() {
						return info, nil
					}
				}
			}
		}
	}
	placeholder := filepath.Join(metadataDir, "auth-placeholder.json")
	if err := ocWritePrivateFile(placeholder, "{}\n", "auth placeholder"); err != nil {
		return "", err
	}
	return placeholder, nil
}

func ocMetaMismatch(option, runningValue, requestedValue, runtime string) error {
	return ocNewErr("live opencode container for runtime "+runtime+" has different "+option+
		": running="+runningValue+" requested="+requestedValue+
		"; refusing to reuse/replace; run: trich-opencode stop --runtime "+runtime+
		" (or use another --runtime)", 2)
}

func ocMetaMismatchBuffer(option, runningValue, requestedValue, runtime, bufferID string) error {
	return ocNewErr("live opencode container for buffer "+bufferID+" has different "+option+
		": running="+runningValue+" requested="+requestedValue+
		"; refusing to reuse/replace; run: trich-opencode stop --runtime "+runtime+
		" --buffer-id "+bufferID+" (or use another --runtime/--buffer-id)", 2)
}

var _ = fmt.Sprintf
