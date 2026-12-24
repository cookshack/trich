package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	logic "trich"
	opencodehttp "trich/internal/opencodehttp"
)

func usage(out *os.File, argv0 string) {
	fmt.Fprintf(out,
		"usage: %s run <scenario.scn> [--work DIR] [--state PATH] [--frame PATH] [--trace PATH]\n"+
			"       %s --protocol stdio [--protocol-version 0|1] [--work DIR]\n"+
			"              [--context-id ID] [--role ROLE] [--subscribe-queue N]\n"+
			"              [--dir-watch-interval MS] [--file-watch-interval MS] [--profile-config FILE]\n"+
			"              [--token-file PATH | --token-env VAR]\n"+
			"       %s --service stdio [--work DIR] [--context-id ID] [--role ROLE]\n"+
			"              [--subscribe-queue N] [--dir-watch-interval MS] [--file-watch-interval MS]\n"+
			"              [--profile-config FILE] [--token-file PATH | --token-env VAR]\n"+
			"       %s --service socket [--work DIR] [--runtime-dir DIR] [--socket PATH]\n"+
			"              [--token-file PATH | --token-env VAR] [--context-id ID]\n"+
			"              [--role ROLE] [--subscribe-queue N] [--response-queue N]\n"+
			"              [--dir-watch-interval MS] [--file-watch-interval MS] [--profile-config FILE]\n"+
			"              [--restore-file PATH] [--no-restore] [--opencode-reattach-delay MS]\n"+
			"              [--opencode-reattach-timeout MS]\n"+
			"              [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]\n"+
			"               | --opencode-adapters FILE]\n"+
			"              [--opencode-import-limit N]\n"+
			"              [--opencode-supervisor PATH] [--opencode-runtime-kind auto|docker|podman]\n"+
			"              [--opencode-image NAME] [--opencode-mounts-extra FILE]\n"+
			"              [--opencode-container-timeout-ms N] [--opencode-mounts-fixture FILE]\n"+
			"       %s --service pool [--pool-dir DIR] [--pool-size N]\n"+
			"       %s --version\n"+
			"       %s --help\n"+
			"\n"+
			"Runs a trich v0 event scenario headlessly. Fixture files are\n"+
			"written into --work (or a temporary workspace), events feed the\n"+
			"slice core, and canonical .state/.frame/.trace files are emitted.\n"+
			"Outputs default to ./<scenario-name>.{state,frame,trace}.\n"+
			"\n"+
			"--protocol stdio serves line-delimited JSON requests on stdin and\n"+
			"one JSON response per line on stdout until EOF. --work sets the\n"+
			"workspace root; without it a temporary workspace is removed on exit.\n"+
			"Default protocol version 0 is the legacy M2-T0 compatibility mode.\n"+
			"--protocol-version 1 (or --service stdio) starts the headless context\n"+
			"service with the typed protocol v1 envelope (see PROTOCOL.md).\n"+
			"--service socket exposes the same v1 JSONL protocol on a per-context\n"+
			"Unix stream socket in a 0700 runtime dir (socket 0600) with a\n"+
			"per-instance capability token checked at hello. Roles: read-only,\n"+
			"edit, command (see PROTOCOL.md). --restore-file PATH loads a v1\n"+
			"restore file on startup when it exists (fresh if absent) and enables\n"+
			"the command-role restore-save op. Per-view/entry salvage repairs or\n"+
			"skips invalid restore entries with a safe diagnostic log/status;\n"+
			"whole-file structural failures still exit 2. --no-restore skips\n"+
			"loading the restore file for a fresh startup (the file stays\n"+
			"untouched until an explicit restore-save). Restored editor/layout\n"+
			"frames are served immediately; opencode Code views reattach\n"+
			"asynchronously (--opencode-reattach-delay MS, default 0; timeout\n"+
			"default 2000).\n"+
			"--service pool runs a bounded version-keyed pool of pre-spawned idle\n"+
			"standby workers (no workspace/context/token/display/secrets until\n"+
			"activation) for warm per-context socket starts; each activation hands\n"+
			"off a fresh isolated context process (see PROTOCOL.md warm section).\n"+
			"--dir-watch-interval MS sets the live Dir filesystem watcher scan\n"+
			"interval for v1 stdio/socket services (default 300; 0 disables).\n"+
			"--file-watch-interval MS sets the open editable buffer file watcher\n"+
			"interval for v1 stdio/socket services (default 750; 0 disables).\n"+
			"--profile-config FILE loads a trich-init/v1 JSON profile config (regular,\n"+
			"current-user owned, not group/other writable) for place-root-aware Dir\n"+
			"default bases, navigation, and search roots (not access boundaries).\n"+
			"Config values are never logged.\n"+
			"--opencode-adapters FILE loads a JSON {\"adapters\":[{\"id\",\"name\",\n"+
			"\"url\",\"token_env\"}|{\"fixture\",\"sessions\",\"reattach_delay_ms\"}]} manifest.\n"+
			"The first adapter is primary; ids are unique safe names and no credential\n"+
			"values belong in the manifest. --opencode-url and manifest url values must\n"+
			"be http/https URLs with a host and no userinfo, query string or fragment;\n"+
			"auth belongs in --opencode-token-env/token_env. Cannot be combined with the\n"+
			"single-adapter opencode flags.\n"+
			"--opencode-import-limit N bounds automatic fresh session discovery/import\n"+
			"(default 100; 0 disables automatic discovery/import). Explicit restore\n"+
			"and code-session attach are not limited.\n"+
			"--opencode-supervisor PATH selects the trich-opencode supervisor (or env\n"+
			"TRICH_OPENCODE_SUPERVISOR / sibling ../bin/trich-opencode / PATH). Per-buffer\n"+
			"Code containers use loopback HTTP auth read from the 0600 password file;\n"+
			"urls and secrets never appear on argv, status, logs or restore files.\n"+
			"--opencode-mounts-fixture FILE supplies deterministic code-mounts candidates.\n",
		argv0, argv0, argv0, argv0, argv0, argv0, argv0)
}

func protocolMain(args []string, defaultVersion int) int {
	var workArg *string
	version := defaultVersion
	versionSet := false
	contextID := "ctx"
	role := "edit"
	queueBound := logic.DefaultSubscribeQueue
	responseQueue := logic.DefaultResponseQueue
	runtimeDir := ""
	socketPath := ""
	poolDir := ""
	poolSize := logic.DefaultWarmPoolSize
	poolSizeSet := false
	tokenFile := ""
	tokenEnv := ""
	restoreFile := ""
	noRestore := false
	reattachDelayMs := 0
	reattachTimeoutMs := 2000
	reattachDelaySet := false
	reattachTimeoutSet := false
	dirWatchIntervalMs := logic.DefaultDirWatchIntervalMs
	dirWatchSet := false
	fileWatchIntervalMs := logic.DefaultFileWatchIntervalMs
	fileWatchSet := false
	profileConfigFile := ""
	profileConfigSet := false
	procOpts := logic.DefaultProcessesOptions()
	procFlagsSet := false
	containerFlagsSet := false
	importLimitSet := false
	ocOpts := logic.OpenCodeAdapterOptions{
		RuntimeKind:        "auto",
		Image:              "opencode-bred",
		ContainerTimeoutMs: logic.DefaultContainerTimeoutMs,
		ImportLimit:        logic.DefaultOpenCodeImportLimit,
	}
	if len(args) < 3 {
		fmt.Fprintf(os.Stderr, "trich-slice: %s needs a transport\n", args[1])
		usage(os.Stderr, args[0])
		return 2
	}
	transport := args[2]
	if transport != "stdio" && transport != "socket" && transport != "pool" {
		fmt.Fprintf(os.Stderr, "trich-slice: unknown protocol transport: %s\n", transport)
		usage(os.Stderr, args[0])
		return 2
	}
	needValue := func(i int, name string) bool {
		if i+1 >= len(args) {
			fmt.Fprintf(os.Stderr, "trich-slice: unknown or incomplete option: %s\n", name)
			usage(os.Stderr, args[0])
			return false
		}
		return true
	}
	for i := 3; i < len(args); i++ {
		switch args[i] {
		case "--work":
			if !needValue(i, args[i]) {
				return 2
			}
			s := args[i+1]
			workArg = &s
			i++
		case "--protocol-version":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "trich-slice: invalid protocol version: %s\n", args[i+1])
				return 2
			}
			version = n
			versionSet = true
			i++
		case "--context-id":
			if !needValue(i, args[i]) {
				return 2
			}
			contextID = logic.SanitizeAudit(args[i+1])
			if contextID == "" {
				contextID = "ctx"
			}
			i++
		case "--role":
			if !needValue(i, args[i]) {
				return 2
			}
			role = logic.SanitizeAudit(args[i+1])
			if role == "" {
				role = "edit"
			}
			i++
		case "--subscribe-queue":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "trich-slice: --subscribe-queue must be a positive integer\n")
				return 2
			}
			queueBound = n
			i++
		case "--response-queue":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "trich-slice: --response-queue must be a positive integer\n")
				return 2
			}
			responseQueue = n
			i++
		case "--runtime-dir":
			if !needValue(i, args[i]) {
				return 2
			}
			runtimeDir = args[i+1]
			i++
		case "--socket":
			if !needValue(i, args[i]) {
				return 2
			}
			socketPath = args[i+1]
			i++
		case "--pool-dir":
			if !needValue(i, args[i]) {
				return 2
			}
			poolDir = args[i+1]
			i++
		case "--pool-size":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 || n > logic.MaxWarmPoolSize {
				fmt.Fprintf(os.Stderr, "trich-slice: --pool-size must be between 0 and %d\n", logic.MaxWarmPoolSize)
				return 2
			}
			poolSize = n
			poolSizeSet = true
			i++
		case "--token-file":
			if !needValue(i, args[i]) {
				return 2
			}
			tokenFile = args[i+1]
			i++
		case "--token-env":
			if !needValue(i, args[i]) {
				return 2
			}
			tokenEnv = args[i+1]
			i++
		case "--opencode-fixture":
			if !needValue(i, args[i]) {
				return 2
			}
			ocOpts.FixturePath = args[i+1]
			i++
		case "--opencode-url":
			if !needValue(i, args[i]) {
				return 2
			}
			ocOpts.URL = args[i+1]
			i++
		case "--opencode-token-env":
			if !needValue(i, args[i]) {
				return 2
			}
			ocOpts.TokenEnv = args[i+1]
			i++
		case "--opencode-adapters":
			if !needValue(i, args[i]) {
				return 2
			}
			ocOpts.ManifestPath = args[i+1]
			i++
		case "--opencode-import-limit":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 || n > logic.MaxOpenCodeImportLimit {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-import-limit must be an integer between 0 and %d\n", logic.MaxOpenCodeImportLimit)
				return 2
			}
			ocOpts.ImportLimit = n
			ocOpts.ImportLimitSet = true
			importLimitSet = true
			i++
		case "--opencode-supervisor":
			if !needValue(i, args[i]) {
				return 2
			}
			ocOpts.SupervisorPath = args[i+1]
			containerFlagsSet = true
			i++
		case "--opencode-runtime-kind":
			if !needValue(i, args[i]) {
				return 2
			}
			v := args[i+1]
			if v != "auto" && v != "docker" && v != "podman" {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-runtime-kind must be auto, docker, or podman\n")
				return 2
			}
			ocOpts.RuntimeKind = v
			containerFlagsSet = true
			i++
		case "--opencode-image":
			if !needValue(i, args[i]) {
				return 2
			}
			v := args[i+1]
			if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\x00\r\n") {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-image must be non-empty\n")
				return 2
			}
			ocOpts.Image = v
			containerFlagsSet = true
			i++
		case "--opencode-mounts-extra":
			if !needValue(i, args[i]) {
				return 2
			}
			v := args[i+1]
			if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\x00\r\n") {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-mounts-extra must be a file path\n")
				return 2
			}
			ocOpts.MountsExtra = v
			containerFlagsSet = true
			i++
		case "--opencode-container-timeout-ms":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 || n > 3600000 {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-container-timeout-ms must be 1..3600000\n")
				return 2
			}
			ocOpts.ContainerTimeoutMs = n
			containerFlagsSet = true
			i++
		case "--opencode-mounts-fixture":
			if !needValue(i, args[i]) {
				return 2
			}
			v := args[i+1]
			if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\x00\r\n") {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-mounts-fixture must be a file path\n")
				return 2
			}
			ocOpts.MountsFixture = v
			containerFlagsSet = true
			i++
		case "--restore-file":
			if !needValue(i, args[i]) {
				return 2
			}
			restoreFile = args[i+1]
			i++
		case "--no-restore":
			noRestore = true
			i++
		case "--opencode-reattach-delay":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-reattach-delay must be a non-negative integer\n")
				return 2
			}
			reattachDelayMs = n
			reattachDelaySet = true
			i++
		case "--opencode-reattach-timeout":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "trich-slice: --opencode-reattach-timeout must be a non-negative integer\n")
				return 2
			}
			reattachTimeoutMs = n
			reattachTimeoutSet = true
			i++
		case "--profile-config":
			if !needValue(i, args[i]) {
				return 2
			}
			profileConfigFile = args[i+1]
			profileConfigSet = true
			i++
		case "--dir-watch-interval":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "trich-slice: --dir-watch-interval must be a non-negative integer\n")
				return 2
			}
			dirWatchIntervalMs = n
			dirWatchSet = true
			i++
		case "--file-watch-interval":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "trich-slice: --file-watch-interval must be a non-negative integer\n")
				return 2
			}
			fileWatchIntervalMs = n
			fileWatchSet = true
			i++
		case "--proc-root":
			if !needValue(i, args[i]) {
				return 2
			}
			if strings.TrimSpace(args[i+1]) == "" || strings.ContainsAny(args[i+1], "\x00\r\n") {
				fmt.Fprintf(os.Stderr, "trich-slice: --proc-root must be a non-empty path\n")
				return 2
			}
			procOpts.Root = args[i+1]
			procFlagsSet = true
			i++
		case "--attrib-root":
			if !needValue(i, args[i]) {
				return 2
			}
			if strings.TrimSpace(args[i+1]) == "" || strings.ContainsAny(args[i+1], "\x00\r\n") {
				fmt.Fprintf(os.Stderr, "trich-slice: --attrib-root must be a non-empty path\n")
				return 2
			}
			procOpts.AttribRoot = args[i+1]
			procFlagsSet = true
			i++
		case "--proc-tick-ms":
			if !needValue(i, args[i]) {
				return 2
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 || n > 60000 {
				fmt.Fprintf(os.Stderr, "trich-slice: --proc-tick-ms must be an integer 1..60000\n")
				return 2
			}
			procOpts.TickMs = n
			procFlagsSet = true
			i++
		case "--proc-manual-tick":
			procOpts.ManualTick = true
			procFlagsSet = true
		case "--processes-access":
			if !needValue(i, args[i]) {
				return 2
			}
			v := args[i+1]
			if v != "host" && v != "socket" && v != "off" {
				fmt.Fprintf(os.Stderr, "trich-slice: --processes-access must be host, socket, or off\n")
				return 2
			}
			procOpts.Access = v
			procFlagsSet = true
			i++
		default:
			if len(args[i]) > 0 && args[i][0] == '-' {
				fmt.Fprintf(os.Stderr, "trich-slice: unknown or incomplete option: %s\n", args[i])
				usage(os.Stderr, args[0])
				return 2
			}
			fmt.Fprintf(os.Stderr, "trich-slice: unexpected argument: %s\n", args[i])
			return 2
		}
	}
	if transport == "pool" {
		if versionSet && version != logic.ServiceProtocolVer {
			fmt.Fprintf(os.Stderr, "trich-slice: warm pool supports protocol version 1 only\n")
			return 2
		}
		if workArg != nil || contextID != "ctx" || role != "edit" || queueBound != logic.DefaultSubscribeQueue ||
			responseQueue != logic.DefaultResponseQueue || runtimeDir != "" || socketPath != "" ||
			tokenFile != "" || tokenEnv != "" || restoreFile != "" || reattachDelaySet || reattachTimeoutSet ||
			dirWatchSet || fileWatchSet || profileConfigSet || ocOpts.FixturePath != "" || ocOpts.URL != "" || ocOpts.TokenEnv != "" ||
			ocOpts.ManifestPath != "" || containerFlagsSet || importLimitSet {
			fmt.Fprintf(os.Stderr, "trich-slice: --service pool accepts only --pool-dir and --pool-size\n")
			return 2
		}
		return logic.ProtocolRunPool(poolDir, poolSize)
	}
	if transport == "socket" {
		if versionSet && version != logic.ServiceProtocolVer {
			fmt.Fprintf(os.Stderr, "trich-slice: socket transport supports protocol version 1 only\n")
			return 2
		}
		if poolDir != "" || poolSizeSet {
			fmt.Fprintf(os.Stderr, "trich-slice: --pool-dir/--pool-size are pool-only options\n")
			return 2
		}
		version = logic.ServiceProtocolVer
	} else if runtimeDir != "" || socketPath != "" || responseQueue != logic.DefaultResponseQueue || poolDir != "" || poolSizeSet {
		fmt.Fprintf(os.Stderr, "trich-slice: --runtime-dir/--socket/--response-queue/--pool-dir/--pool-size are socket/pool-only options\n")
		return 2
	}
	if ocOpts.ManifestPath != "" &&
		(ocOpts.FixturePath != "" || ocOpts.URL != "" || ocOpts.TokenEnv != "") {
		fmt.Fprintf(os.Stderr, "trich-slice: cannot combine --opencode-adapters with --opencode-fixture/--opencode-url/--opencode-token-env\n")
		return 2
	}
	if ocOpts.FixturePath != "" && ocOpts.URL != "" {
		fmt.Fprintf(os.Stderr, "trich-slice: choose one of --opencode-fixture or --opencode-url\n")
		return 2
	}
	if ocOpts.TokenEnv != "" && ocOpts.URL == "" {
		fmt.Fprintf(os.Stderr, "trich-slice: --opencode-token-env needs --opencode-url\n")
		return 2
	}
	if ocOpts.URL != "" {
		validated, err := logic.ValidateOpenCodeURL(ocOpts.URL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "trich-slice: invalid --opencode-url: %s\n", err.Error())
			return 2
		}
		ocOpts.URL = validated
	}
	if restoreFile == "" && (reattachDelaySet || reattachTimeoutSet) {
		fmt.Fprintf(os.Stderr, "trich-slice: --opencode-reattach-delay/--opencode-reattach-timeout need --restore-file\n")
		return 2
	}
	if version == 0 {
		if tokenFile != "" || tokenEnv != "" {
			fmt.Fprintf(os.Stderr, "trich-slice: token auth is only supported for v1 service mode\n")
			return 2
		}
		if ocOpts.FixturePath != "" || ocOpts.URL != "" || ocOpts.TokenEnv != "" || ocOpts.ManifestPath != "" || containerFlagsSet || importLimitSet {
			fmt.Fprintf(os.Stderr, "trich-slice: opencode adapter options are only supported for v1 service mode\n")
			return 2
		}
		if restoreFile != "" || noRestore {
			fmt.Fprintf(os.Stderr, "trich-slice: restore is only supported for v1 service mode\n")
			return 2
		}
		if dirWatchSet {
			fmt.Fprintf(os.Stderr, "trich-slice: --dir-watch-interval is only supported for v1 service mode\n")
			return 2
		}
		if fileWatchSet {
			fmt.Fprintf(os.Stderr, "trich-slice: --file-watch-interval is only supported for v1 service mode\n")
			return 2
		}
		if profileConfigSet {
			fmt.Fprintf(os.Stderr, "trich-slice: --profile-config is only supported for v1 service mode\n")
			return 2
		}
		if procFlagsSet {
			fmt.Fprintf(os.Stderr, "trich-slice: processes options are only supported for v1 service mode\n")
			return 2
		}
		return logic.ProtocolRun(workArg)
	}
	if version != logic.ServiceProtocolVer {
		fmt.Fprintf(os.Stderr, "trich-slice: unsupported protocol version: %d (supported: 0, 1)\n", version)
		return 2
	}
	if !logic.KnownRole(role) {
		fmt.Fprintf(os.Stderr, "trich-slice: unsupported role: %s (roles: read-only, edit, command)\n", role)
		return 2
	}
	var profileCfg *logic.ProfileConfig
	if profileConfigSet {
		cfg, err := logic.LoadProfileConfigFile(profileConfigFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "trich-slice: profile config: %s\n", err.Error())
			return 2
		}
		profileCfg = cfg
	}
	if transport == "socket" {
		return logic.ProtocolRunSocket(logic.SocketServiceOptions{
			WorkArg:             workArg,
			ContextID:           contextID,
			Role:                role,
			QueueBound:          queueBound,
			RuntimeDirArg:       runtimeDir,
			SocketArg:           socketPath,
			TokenFileArg:        tokenFile,
			TokenEnv:            tokenEnv,
			ResponseQueue:       responseQueue,
			OCOpts:              ocOpts,
			RestorePath:         restoreFile,
			NoRestore:           noRestore,
			ReattachDelayMs:     reattachDelayMs,
			ReattachTimeoutMs:   reattachTimeoutMs,
			DirWatchIntervalMs:  &dirWatchIntervalMs,
			FileWatchIntervalMs: &fileWatchIntervalMs,
			ProfileConfig:       profileCfg,
			ProcOpts:            procOpts,
		})
	}
	if tokenFile != "" || tokenEnv != "" {
		if tokenFile != "" && tokenEnv != "" {
			fmt.Fprintf(os.Stderr, "trich-slice: choose one of --token-file or --token-env\n")
			return 2
		}
		token, _, _, _, _, err := logic.LoadOrCreateToken("", tokenFile, tokenEnv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "trich-slice: capability token: %s\n", logic.StrerrorLike(err))
			return 2
		}
		return logic.ProtocolRunV1(workArg, contextID, role, queueBound, true, token, ocOpts, restoreFile, noRestore, reattachDelayMs, reattachTimeoutMs, dirWatchIntervalMs, fileWatchIntervalMs, profileCfg, procOpts)
	}
	return logic.ProtocolRunV1(workArg, contextID, role, queueBound, false, "", ocOpts, restoreFile, noRestore, reattachDelayMs, reattachTimeoutMs, dirWatchIntervalMs, fileWatchIntervalMs, profileCfg, procOpts)
}

func cliMain(args []string) int {
	opt := logic.ScenarioOptions{}
	if len(args) < 2 {
		usage(os.Stderr, args[0])
		return 2
	}
	if args[1] == "--help" || args[1] == "-h" {
		usage(os.Stdout, args[0])
		return 0
	}
	if args[1] == "--version" {
		fmt.Printf("trich-service build_key=%s protocol=%d warm_pool_protocol=%d\n",
			logic.BuildKey, logic.ServiceProtocolVer, logic.WarmProtocolVersion)
		return 0
	}
	if args[1] == "--standby" {
		return logic.StandbyMain(args)
	}
	if args[1] == "--protocol" {
		return protocolMain(args, 0)
	}
	if args[1] == "--service" {
		return protocolMain(args, logic.ServiceProtocolVer)
	}
	if args[1] != "run" {
		fmt.Fprintf(os.Stderr, "trich-slice: unknown command: %s\n", args[1])
		usage(os.Stderr, args[0])
		return 2
	}
	opt.EmitDefaults = true
	haveScenario := false
	for i := 2; i < len(args); i++ {
		if args[i] == "--work" && i+1 < len(args) {
			s := args[i+1]
			opt.WorkArg = &s
			i++
		} else if args[i] == "--state" && i+1 < len(args) {
			s := args[i+1]
			opt.StateArg = &s
			i++
		} else if args[i] == "--frame" && i+1 < len(args) {
			s := args[i+1]
			opt.FrameArg = &s
			i++
		} else if args[i] == "--trace" && i+1 < len(args) {
			s := args[i+1]
			opt.TraceArg = &s
			i++
		} else if len(args[i]) > 0 && args[i][0] == '-' {
			fmt.Fprintf(os.Stderr, "trich-slice: unknown or incomplete option: %s\n", args[i])
			usage(os.Stderr, args[0])
			return 2
		} else if !haveScenario {
			opt.ScenarioPath = args[i]
			haveScenario = true
		} else {
			fmt.Fprintf(os.Stderr, "trich-slice: unexpected argument: %s\n", args[i])
			return 2
		}
	}
	if !haveScenario {
		fmt.Fprintf(os.Stderr, "trich-slice: run needs a scenario file\n")
		usage(os.Stderr, args[0])
		return 2
	}
	return logic.ScenarioRun(&opt)
}

func main() {
	logic.SetHTTPAdapterConstructors(opencodehttp.NewNamed, opencodehttp.NewWithRawToken)
	logic.StageMark("main")
	os.Exit(cliMain(os.Args))
}
