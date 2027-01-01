package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	logic "trich"
)

const (
	ProfileDefault          = "Main"
	HostRestartExitCode     = 7
	RestoreSaveTimeoutMs    = 3000
	BakedGo                 = "/home/matt/tools/m2/go/bin/go"
	HostBuildCmd            = "make -C host-wayland"
	ServiceBuildCmd         = "make -C logic-go build"
	HealthProbeMs           = 750
	HealthHello             = `{"v":1,"id":"trich-health","op":"hello","protocol":"trich-context","protocol_version":1}` + "\n"
	HostMinWidth            = 64
	HostMaxWidth            = 4096
	HostMinHeight           = 32
	HostMaxHeight           = 4096
	HostDefaultWidth        = 1200
	HostDefaultHeight       = 800
	HostAssistMaxCols       = 1000
	HostMinFontPx           = 6
	HostMaxFontPx           = 128
	WindowStateSchema       = "trich-window-state/v1"
	BridgeStateMaxBytes     = 65536
	BridgeOptionsMaxKeys    = 64
	BridgeOptionsMaxDepth   = 16
	BridgeOptionsMaxNodes   = 2048
	BridgeOptionsMaxString  = 16384
	MountsExtraOption       = "code.mounts.extra"
	MountsExtraFile         = "opencode-mounts-extra.json"
	MaxMountsConfigBytes    = 1024 * 1024
	ProfileConfigSchema     = "trich-init/v1"
	ProfileConfigFile       = "profile-config.json"
	ProfileConfigStateKey   = "trich-profile-config/v1"
	ProfileDBFile           = "profile.json"
	ProfileConfigMaxString  = 4096
	ProfileConfigMaxArray   = 256
	ProfileConfigMaxManaged = 1024 * 1024
	RedactedValue           = "[redacted]"
	RedactedFingerprintPre  = "[redacted:sha256:"
	ClipboardTextMaxBytes   = 256 * 1024
	GlobalWarningCode       = "global_store_invalid"
	GlobalInitWarningCode   = "global_init_invalid"
	HostLogMaxBytes         = 32 * 1024 * 1024
	InternalRestartEnv      = "TRICH_INTERNAL_RESTART"
)

var profileConfigOptionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type cliError struct {
	Message string
	Code    int
}

func (e *cliError) Error() string { return e.Message }

func cliErr(message string, code int) error { return &cliError{Message: message, Code: code} }

type launcherState struct {
	started time.Time
	lastMs  float64
	timing  bool
	stderr  io.Writer
}

func (s *launcherState) timingLog(name, detail string) {
	if s == nil || !s.timing {
		return
	}
	ms := float64(time.Since(s.started).Nanoseconds()) / 1e6
	delta := ms - s.lastMs
	s.lastMs = ms
	line := fmt.Sprintf("trich: timing stage=%s ms=%.3f delta=%.3f", name, ms, delta)
	if detail != "" {
		line += " " + detail
	}
	fmt.Fprintln(s.stderr, line)
}

type launcherServiceOpts struct {
	fixture                  *string
	opencodeUrl              *string
	opencodeTokenEnv         *string
	opencodeSupervisor       *string
	opencodeRuntimeKind      *string
	opencodeImage            *string
	opencodeMountsExtra      *string
	opencodeContainerTimeout *int
	opencodeMountsFixture    *string
	contextId                string
	fileWatchIntervalMs      *int
	procRoot                 *string
	procTickMs               *int
}

type launcherServiceExplicit struct {
	fixture                  bool
	opencodeUrl              bool
	opencodeTokenEnv         bool
	opencodeSupervisor       bool
	opencodeRuntimeKind      bool
	opencodeImage            bool
	opencodeMountsExtra      bool
	opencodeContainerTimeout bool
	opencodeMountsFixture    bool
	restoreFile              bool
	contextId                bool
	fileWatchIntervalMs      bool
	procRoot                 bool
	procTickMs               bool
}

type parsedArgs struct {
	cmd           string
	runtime       *string
	profile       string
	profileDir    *string
	open          string
	noBuild       bool
	noRestore     bool
	noRestoreSave bool
	lines         *int
	follow        bool
	json          bool
	service       parsedService
	hostArgs      []string
	legacyView    bool
	verboseLog    bool
	help          bool
	version       bool
}

type parsedService struct {
	fixture                  *string
	opencodeUrl              *string
	opencodeTokenEnv         *string
	opencodeSupervisor       *string
	opencodeRuntimeKind      *string
	opencodeImage            *string
	opencodeMountsExtra      *string
	opencodeContainerTimeout *int
	opencodeMountsFixture    *string
	contextId                *string
	fileWatchIntervalMs      *int
	procRoot                 *string
	procTickMs               *int
	restoreFile              *string
}

type launcherConfig struct {
	cmd             string
	runtime         string
	socket          string
	tokenFile       string
	hostTokenFile   string
	pidFile         string
	logFile         string
	argvFile        string
	hostLog         string
	restoreFile     string
	mountsExtra     string
	mountsManaged   bool
	mountsText      *string
	profileConfig   string
	profileText     *string
	launchDir       string
	profile         string
	profileDir      *string
	open            string
	noBuild         bool
	noRestore       bool
	noRestoreSave   bool
	lines           int
	follow          bool
	json            bool
	service         launcherServiceOpts
	serviceExpl     launcherServiceExplicit
	legacyView      bool
	verboseLog      bool
	internalRestart bool
	hostArgs        []string
	globalLayer     *launchGlobalLayer
	globalInitLayer *globalInitEvaluation
	env             map[string]string
	repoRoot        string
	root            string
	generationID    string
	generationDir   string
	generationNote  string
	generationError string
	hostDir         string
	hostBin         string
	serviceDir      string
	serviceWrapper  string
	serviceBin      string
	sessionBin      string
	defaultRuntime  string
}

func envMap(environ []string) map[string]string {
	out := make(map[string]string, len(environ))
	for _, kv := range environ {
		if i := strings.IndexByte(kv, '='); i >= 0 {
			out[kv[:i]] = kv[i+1:]
		}
	}
	return out
}

func envGet(env map[string]string, key string) string { return env[key] }

func absClean(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func strPtr(s string) *string { return &s }
func intPtr(v int) *int       { return &v }

func usageText(defaultRuntime string) string {
	text := `usage: trich [options] [host options]

Start or reuse one persistent Go context service and open the native Wayland
host against it in the foreground. Closing the host detaches it; the service
stays alive for the next invocation. Choosing restart in the host (exit code 7)
auto-saves restore, stops and replaces the service, regenerates profile config,
and relaunches the host in the same launcher process. The capability token is
never printed.

commands:
  status, --status       probe the service/socket and print paths/pid/argv
  status --json          same probe as stable JSON (never includes the token value)
  logs                   print the service log tail (default last 80 lines);
                         works without a display and never prints the token
  doctor                 read-only diagnostics (binaries/runtime/display/
                         container readiness plus selected profile directory,
                         store, optional init.json, effective config counts,
                         profile mounts, managed runtime files, and bounded
                         metadata-only SQLite/backup cache hygiene sizes) with
                         actionable next steps; Node is not required for the
                         daily Go path (dev/test/oracle only); never starts/
                         stops a service, creates runtime state, or writes
                         profile/DB/init files. doctor --json prints schema
                         trich-doctor/v0
  stop, --stop           auto-save restore once, then stop the recorded service
                         pid after identity check; a save failure warns and
                         still stops; stale owned socket/token/pid are cleaned
                         or refused
  restart, --restart     auto-save restore once, stop the service, then start a
                         new one and the host; a save failure aborts before
                         stopping. An interactive host restart (host exit 7)
                         runs the same auto-save/stop/start cycle and relaunches
                         the host; --no-restore-save skips its save too.
  --help, -h             show this help

logs options:
  --lines N              number of trailing lines to print (default: 80)
  -f, --follow           follow appended lines until interrupted (SIGINT/TERM)

status options:
  --json                 print JSON with schema trich-status/v0
                         (state/running/responsive/reason + paths/pid/argv
                         + read-only profile health object: dir/db/init/
                         effective counts/mounts/managed runtime states);
                         exit 0 running, 1 not running, 2 unresponsive/wedged

doctor options:
  --json                 print JSON with schema trich-doctor/v0
                         (status/ok/blockers/warnings/nextSteps/lines +
                         node.required=false + profile health +
                         cacheHygiene read-only metadata counts/sizes;
                         exit 0 ok, 1 blocked)

launcher options:
  --runtime DIR          runtime state dir (default: __DEFAULT_RUNTIME__)
  --runtime-dir DIR      alias for --runtime
  --profile NAME         profile name matching ^[A-Z][a-z]+$ (default: __PROFILE_DEFAULT__);
                         selects saved window state, zoom, code.mounts.extra
                         mounts, and declarative init.json config from
                         the trich-profile JSON store (profile.json)
  --profile-dir DIR      explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR;
                         default: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/NAME)
  --open top             open/focus the built-in top processes tab in the context
                         service before the window attaches (launch/restart only;
                         validated, only "top" is accepted; launcher-only flag)
  --no-restore-save      skip automatic restore-save before stop/restart,
                         interactive host restart (host exit 7), and before
                         launch auto-upgrade/auto-recovery
                         (no-op for status/logs/doctor)
  --no-restore           start a fresh service without loading the restore file
                         (startup only; the restore file stays untouched until
                         an explicit restore-save; recovery for a bad restore)
  --no-build             skip the incremental "make -C host-wayland" build
                         Live reuse requires explicit context service options to match
                         the running service (the launch cwd is not a reuse identity)
                         (mismatch exits 2). A healthy service is upgraded
                         automatically when the current service binary is newer
                         than its start record; a verified unresponsive/wedged
                         service is saved if possible, stopped, and replaced.
                         An unverified wedged socket is refused, never reused
                         or unlinked.

service options (used when starting a new service):
  --opencode-fixture FILE  deterministic fixture events JSONL
  --opencode-url URL       live opencode HTTP/SSE adapter (http/https URL with
                           host; no userinfo, query string, or fragment)
  --opencode-token-env VAR env var holding the opencode bearer token name
  --opencode-supervisor PATH  supervisor script path (passed through)
  --opencode-runtime-kind auto|docker|podman  container runtime kind (default: auto)
  --opencode-image NAME    container image name (default: trich-code)
  --opencode-mounts-extra FILE  extra container mounts config file (JSON array
                           of path strings or {path,ro,value} entries); merged
                           with the profile's code.mounts.extra option with
                           explicit CLI entries taking precedence on duplicate
                           paths (see container mounts below)
  --opencode-container-timeout-ms N  positive container timeout in ms
  --opencode-mounts-fixture FILE  deterministic mounts fixture JSON (tests)
  --restore-file PATH      restore file (default: RUNTIME/restore.json)
  --context-id ID          context id (default: ctx)
  --file-watch-interval MS open editable buffer file watcher interval in ms
                           (default: 750; 0 disables; forwarded to the service)
  --proc-root PATH         procfs root for the built-in top/processes sampler
                           (default: /proc; forwarded to the service)
  --proc-tick-ms N         process sampler interval in ms (default: 1000;
                           integer 1..60000; forwarded to the service)

host options forwarded to trich-host (socket/token/role are set by launcher):
  --exit-after-ready       present first frame and exit (does not update saved window state)
  --script FILE            client script actions, line by line
  --width N --height N     preferred logical surface size (overrides saved window size)
  --maximized --fullscreen request window state (overrides saved window state)
  --size PX                logical font pixel size
  --theme NAME             host color theme (default dark; dark|light Solarized
                           aliases or family/named palette variants such as
                           gruvbox-dark, catppuccin-mocha, nord-light,
                           tokyo-night, kanagawa-wave, everforest-light);
                           interactive
                           commands A-x light mode / A-x dark mode remember
                           the chosen theme (profile opt core.theme.mode)
                           and A-x options edits current options (target layer
                           profile by default, t switches to global; changed
                           options persist through the scope-aware host state
                           bridge into the named profile/global opt store)
  --no-syntax              disable bounded lexical syntax coloring (plain text)
  --windowed-view          use negotiated windowed view v2 over --socket
                           (default; explicit flag accepted; host falls back
                           to legacy v1 if the service does not negotiate it)
  --legacy-view            use legacy v1 full views instead (debugging/tests;
                           also TRICH_LEGACY_VIEW=1)
  --verbose-log            keep the host's full per-update/per-frame verbose
                           host.log diagnostics (default is compact dev
                           telemetry: service_dev/redraw/service_render
                           timings + session/attention changes; host.log
                           rotates at 32 MiB; also TRICH_HOST_VERBOSE_LOG=1)
  --quiet-log              strict quiet host log (suppress redraw/render
                           timings too; bench/testing)
  --dev-log                compact dev telemetry (launcher default)
  --text STRING --font FAMILY --primary-text TEXT
  --ppm PATH --ppm-final --ppm-step-dir DIR
  --exit-after-seq N --exit-after-ms N --exit-on-external-update
  --send-key SEQ --send-text TEXT --send-point OFFSET --send-quit
  --clipboard-text TEXT     preseed CLIPBOARD text (test/automation; the value
                           is never written to host.log/status/errors, but is
                           visible in the host process argv while it runs)

Window state and zoom for a profile are read at launch and saved after the host
exits (unless --exit-after-ready is used). Saved width/height (bounds
width/height when present, else top-level) apply when CLI --width/--height are
absent; saved maximized/fullscreen apply when the matching CLI flag is absent;
saved zoom (profile opt core.fontSize) applies when CLI --size is absent. Invalid
profile names/CLI values exit 2; unreadable/corrupt profile state warns and
falls back to defaults without blocking launch.

Option layers and schema: defaults (static defaults from the shared
bin/trich-option-schema.mjs, dynamic host/CLI-derived defaults kept
metadata-only) < global opt store < profile opt store < init config options
(init.json schema trich-init-input/v1 only). Known native options carry
committed types/ranges/enums; invalid known layer values are ignored with a
generic option_value_invalid warning and fall back to the lower layer; unknown
names are preserved. The global store is
${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json (managed by
'trich-profile --global opt ...'), read once per launch only when present, and
never created by launch/status/doctor. Profile keys override global per key;
deleting a profile key falls back to global; deleting a global key falls back to
the layer below. Invalid/unsafe/corrupt global store warns generically
(global_store_invalid, no values) and acts as no global layer. Invalid/unsafe
global init.json exits launch/restart with a warning (global_init_invalid,
specific safe code and secret-free reason, no values) before
service/host/runtime side effects; doctor/status report it read-only, including
the same reason. Explicit CLI flags (--size, --theme, mounts,
etc.) still win downstream. Never store secrets in opt stores.

Container mounts for a profile: at launch the effective code.mounts.extra
option (profile over global) is read directly (no init.json is
loaded on the fast path) and validated as a JSON array of
path strings or {path,ro,value} entries (ro/value 0 or 1; value 0 starts offered
but unmounted). It is merged with --opencode-mounts-extra; explicit CLI entries
come first and win if both name the same resolved path, so explicit entries are
never silently dropped. The effective array is written to
RUNTIME/opencode-mounts-extra.json (0600) and that path is passed to the service;
entry values are never put on argv, in status/logs, or in errors. Invalid
entries exit 2 before runtime/service changes. The managed file is refreshed
before every launch, including live-service reuse, and the service reads it per
mount-candidates/ensure request: changing code.mounts.extra does not require a
service restart and applies to new Code buffers, while existing buffers keep
their already-selected mounts. Stop/restart and failed starts clean up the
managed file.

Profile config: at launch the profile's declarative init.json (schema
trich-init-input/v1, parsed as JSON without JS evaluation) merged with
persisted profile.json options, the global opt layer, and schema defaults is
loaded with trich-profile-config into a deterministic trich-init/v1 JSON file
RUNTIME/profile-config.json (0600), including additive sorted option_meta
(type/default/dynamic/source/shadowed/sensitive/layers) for the host Options
overlay. When init.json is missing, persisted profile options still apply with
warning init_missing, but persisted init-generated
commands/bindings/places/roots are ignored so removed init files cannot leave
stale commands behind. Options carry values only;
capability tokens and secrets are never placed on argv or printed. When
non-empty the file is passed to the service and host as --profile-config FILE.
Explicit CLI options (--size, --theme, etc.) always win over profile config
options (saved zoom precedes profile opt core.fontSize). Invalid/unsafe profile init.json or
profile directory exits launch/restart with a warning (exit 2) before
service/host/runtime side effects and before any profile-store write; missing
init.json keeps warning init_missing and persisted profile options only.
Init config contributes options, commands, bindings, places, and roots;
diagnostics report only counts and warning/error codes, never option values or
secrets. Host Options UI
changes arrive in the window-state bridge as
an optional bounded scope-aware "option_changes" map
({"<key>":{"scope":"profile|global","value":...}} or {...,"delete":true});
the legacy "options" map is still accepted as profile-layer sets, and a bridge
containing both maps is rejected whole with a generic warning. Changes are
written only to the named profile JSON store opt map or global store on host exit
(delete of an absent key is a no-op; global stores are created only for global
sets; init config options still override persisted values on the next launch).
The transient runtime file is removed when the host exits, on stop/restart, and
during stale cleanup.

Profile diagnostics (doctor and status): read-only inspection of the selected
profile reports profile directory and profile.json presence/mode/ownership safety,
plus the global opt store path/presence/safety/opt count from metadata only
(values never printed, absent global never created),
optional init.json presence and validity
(counts/error codes only), effective
commands/bindings/places/roots counts, and code.mounts.extra validation
(count/valid/disabled/read-only; entry paths and values are never printed).
Mount entries accept path strings or {path,ro,value} objects; value:0 starts
disabled/unmounted and ro:1 requests a read-only mount. It also reports the
managed transient runtime files RUNTIME/profile-config.json and
RUNTIME/opencode-mounts-extra.json (absent/present/unsafe/corrupt with counts
only). doctor emits [ok]/[warn]/[fail] profile lines and next steps; status human adds
a concise profile line (plus issue lines when needed) and status --json includes
the stable profile object. diagnostics never create runtime or profile
directories, never write profile/DB/init, and never print token values, option
values, or mount entry values. Corrupt, symlinked, or unsafe profile/managed
files are reported safely without following symlinks.

Runtime state (0700 dir): context.sock and token are service-owned (0600),
service.pid is written by the service, service.log, service.argv and host.log
(host stdout/stderr + exit status/signal) are written by the launcher,
restore.json is the default restore file, opencode-mounts-extra.json holds the
refreshed merged profile mount candidates when used, and profile-config.json is
the transient profile config while a launch is active. --runtime selects a separate session. The
Wayland host requires WAYLAND_DISPLAY plus a live socket
in XDG_RUNTIME_DIR; status/logs/doctor/stop work without a display.
`
	text = strings.ReplaceAll(text, "__DEFAULT_RUNTIME__", defaultRuntime)
	text = strings.ReplaceAll(text, "__PROFILE_DEFAULT__", ProfileDefault)
	return text
}

func sensitiveOptionName(arg string) *string {
	eq := strings.IndexByte(arg, '=')
	name := arg
	if eq > 0 {
		name = arg[:eq]
	}
	if !strings.HasPrefix(name, "--") {
		return nil
	}
	base := strings.ToLower(name[2:])
	sensitive := base == "text" || base == "env" || base == "env-file" ||
		strings.HasSuffix(base, "-env") || strings.HasSuffix(base, "-env-file")
	if !sensitive {
		sensitiveRe := regexp.MustCompile(`(^|[-_])(token|tokens|password|passwd|secret|secrets|credential|credentials|auth|api-key|apikey|clipboard|clipboard-text|primary-text|send-text)([-_]|$)`)
		sensitive = sensitiveRe.MatchString(base)
	}
	if sensitive {
		return &name
	}
	return nil
}

func fingerprintArgValue(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return RedactedFingerprintPre + hex.EncodeToString(sum[:]) + "]"
}

func isArgFingerprint(raw string) bool {
	return strings.HasPrefix(raw, RedactedFingerprintPre)
}

func redactUrl(raw string) string {
	text := raw
	m := regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*://)([^/?#]*)(.*)$`).FindStringSubmatch(text)
	if m == nil {
		if strings.Contains(text, "@") || strings.Contains(text, "?") || strings.Contains(text, "#") {
			return "[redacted-url]"
		}
		return text
	}
	authority := m[2]
	if idx := strings.LastIndex(authority, "@"); idx >= 0 {
		authority = "redacted@" + authority[idx+1:]
	}
	rest := m[3]
	if idx := strings.Index(rest, "#"); idx >= 0 {
		rest = rest[:idx] + "#[redacted]"
	}
	if idx := strings.Index(rest, "?"); idx >= 0 {
		rest = rest[:idx] + "?[redacted]"
	}
	return m[1] + authority + rest
}

func redactOrRecordArgv(args []string, fingerprint bool) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		eq := strings.IndexByte(arg, '=')
		optName := sensitiveOptionName(arg)
		if arg == "--opencode-url" {
			out = append(out, arg)
			if i+1 < len(args) {
				out = append(out, redactUrl(args[i+1]))
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "--opencode-url=") {
			out = append(out, "--opencode-url="+redactUrl(arg[len("--opencode-url="):]))
			continue
		}
		replacement := RedactedValue
		if fingerprint {
			replacement = ""
		}
		if optName != nil && eq > 0 {
			if fingerprint {
				out = append(out, *optName+"="+fingerprintArgValue(arg[eq+1:]))
			} else {
				out = append(out, *optName+"="+replacement)
			}
			continue
		}
		if optName != nil {
			out = append(out, arg)
			if i+1 < len(args) {
				if fingerprint {
					out = append(out, fingerprintArgValue(args[i+1]))
				} else {
					out = append(out, RedactedValue)
				}
				i++
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func redactArgv(args []string) []string { return redactOrRecordArgv(args, false) }
func recordArgv(args []string) []string { return redactOrRecordArgv(args, true) }

func shellQuote(s string) string {
	ok := len(s) > 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') &&
			!strings.ContainsRune("_@%+=:,./-", rune(c)) {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func validatePathOption(flag, raw string) (string, error) {
	if len(raw) == 0 || strings.TrimSpace(raw) == "" {
		return "", cliErr("invalid value for "+flag+": "+jsonString(raw)+" (want a non-empty path)", 2)
	}
	if hasControl(raw) {
		return "", cliErr("invalid value for "+flag+" (want a path without control characters)", 2)
	}
	return raw, nil
}

func validateRuntimeKindOption(raw string) (string, error) {
	if raw != "auto" && raw != "docker" && raw != "podman" {
		return "", cliErr("invalid value for --opencode-runtime-kind: "+raw+" (want auto|docker|podman)", 2)
	}
	return raw, nil
}

var imageOptionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]*$`)

func validateImageOption(raw string) (string, error) {
	if len(raw) == 0 || !imageOptionPattern.MatchString(raw) {
		shown := raw
		if len(raw) == 0 {
			shown = `""`
		}
		return "", cliErr("invalid value for --opencode-image: "+shown+" (want a non-empty safe image name)", 2)
	}
	return raw, nil
}

func validateProfileOption(raw string) (string, error) {
	if !profileNamePattern.MatchString(raw) {
		return "", cliErr("invalid value for --profile (want ^[A-Z][a-z]+$)", 2)
	}
	return raw, nil
}

func validateProfileDirOption(raw string) (string, error) {
	if len(raw) == 0 || hasControl(raw) {
		return "", cliErr("invalid value for --profile-dir (want a non-empty path without control characters)", 2)
	}
	return raw, nil
}

func validateOpenOption(raw string) (string, error) {
	if raw != "top" {
		return "", cliErr("invalid value for --open: "+raw+" (want top)", 2)
	}
	return raw, nil
}

func parseIntStrict(raw string) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	if len(raw) > 1 && raw[0] == '0' {
		// still valid decimal digits, Number("01") = 1
	}
	var n int64
	for i := 0; i < len(raw); i++ {
		n = n*10 + int64(raw[i]-'0')
		if n > 9007199254740991 {
			return 0, false
		}
	}
	return n, true
}

func validatePositiveIntOption(flag, raw string) (*int, error) {
	n, ok := parseIntStrict(raw)
	if !ok || n <= 0 {
		return nil, cliErr("invalid value for "+flag+": "+raw+" (want a positive integer)", 2)
	}
	v := int(n)
	return &v, nil
}

func validateNonNegativeIntOption(flag, raw string) (*int, error) {
	n, ok := parseIntStrict(raw)
	if !ok {
		return nil, cliErr("invalid value for "+flag+": "+raw+" (want a non-negative integer)", 2)
	}
	v := int(n)
	return &v, nil
}

func validateClipboardTextOption(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", cliErr("invalid value for --clipboard-text (want text without NUL bytes)", 2)
	}
	if len(raw) > ClipboardTextMaxBytes {
		return "", cliErr(fmt.Sprintf("invalid value for --clipboard-text (too large; max %d bytes)", ClipboardTextMaxBytes), 2)
	}
	return raw, nil
}

var urlSchemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:\/\/([^/?#]*)`)

func validateOpenCodeUrlOption(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	reject := func(why string) (string, error) {
		return "", cliErr("invalid value for --opencode-url: "+why, 2)
	}
	if len(trimmed) == 0 {
		return reject("url must not be empty")
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c <= 0x20 || c == 0x7f {
			return reject("url must not contain whitespace or control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return reject("want an http or https URL with a host")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return reject("url must use http or https")
	}
	if parsed.Hostname() == "" {
		return reject("url must include a host")
	}
	authMatch := urlSchemeRe.FindStringSubmatch(trimmed)
	authority := ""
	if authMatch != nil {
		authority = authMatch[1]
	}
	if strings.Contains(authority, "@") || parsed.User != nil || parsed.User.Username() != "" {
		return reject("url must not include credentials; use --opencode-token-env")
	}
	if strings.Contains(trimmed, "?") || parsed.RawQuery != "" {
		return reject("url must not include a query string")
	}
	if strings.Contains(trimmed, "#") || parsed.Fragment != "" {
		return reject("url must not include a fragment")
	}
	return trimmed, nil
}

func validLauncherTheme(theme string) bool {
	families := []string{"solarized", "modern", "gruvbox", "catppuccin",
		"nord", "tokyo", "kanagawa", "everforest"}
	switch theme {
	case "dark", "light", "solarized", "modern", "gruvbox", "catppuccin",
		"nord", "tokyo", "kanagawa", "everforest", "catppuccin-mocha",
		"catppuccin-latte", "tokyo-night", "tokyo-day", "kanagawa-wave",
		"kanagawa-lotus":
		return true
	}
	for _, fam := range families {
		if theme == fam+"-dark" || theme == fam+"-light" {
			return true
		}
	}
	return false
}

func parseArgs(argv []string, env map[string]string) (*parsedArgs, error) {
	opts := &parsedArgs{
		cmd: "launch", profile: ProfileDefault, service: parsedService{},
		hostArgs: []string{},
	}
	cmdSet := ""
	setCmd := func(name string) error {
		if cmdSet != "" && cmdSet != name {
			return cliErr("conflicting subcommands: "+cmdSet+" and "+name, 2)
		}
		cmdSet = name
		opts.cmd = name
		return nil
	}
	need := func(i int, arg string) (string, error) {
		if i+1 >= len(argv) {
			return "", cliErr("missing value for "+arg, 2)
		}
		return argv[i+1], nil
	}
	needService := func(i int, arg string) (string, error) {
		raw, err := need(i, arg)
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(raw, "--") {
			return "", cliErr("missing value for "+arg, 2)
		}
		return raw, nil
	}
	hostFlag := map[string]bool{
		"--exit-after-ready": true, "--exit-on-external-update": true,
		"--ppm-final": true, "--send-quit": true, "--no-syntax": true,
		"--windowed-view": true, "--maximized": true, "--fullscreen": true,
		"--quiet-log": true, "--dev-log": true,
	}
	hostValue := map[string]bool{
		"--text": true, "--font": true, "--size": true, "--width": true,
		"--height": true, "--ppm": true, "--primary-text": true,
		"--exit-after-seq": true, "--exit-after-ms": true, "--send-key": true,
		"--send-text": true, "--send-point": true, "--script": true,
		"--ppm-step-dir": true, "--history-file": true,
	}
	rejected := map[string]string{
		"--socket":            "launcher owns --socket",
		"--token-file":        "launcher owns the service token file",
		"--token-env":         "launcher owns the service token",
		"--role":              "launcher fixes service role=command and host role=edit",
		"--scenario":          "host --scenario is not used with the context service",
		"--state":             "host scenario contract options are not used with the context service",
		"--frame":             "host scenario contract options are not used with the context service",
		"--trace":             "host scenario contract options are not used with the context service",
		"--window-state-file": "launcher owns --window-state-file",
		"--profile-config":    "launcher owns --profile-config",
	}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--help" || arg == "-h" {
			opts.help = true
			return opts, nil
		}
		if arg == "--version" || (arg == "version" && i == 0) {
			opts.version = true
			return opts, nil
		}
		if arg == "status" || arg == "stop" || arg == "restart" || arg == "logs" || arg == "doctor" {
			if err := setCmd(arg); err != nil {
				return nil, err
			}
			continue
		}
		if arg == "--status" {
			if err := setCmd("status"); err != nil {
				return nil, err
			}
			continue
		}
		if arg == "--stop" {
			if err := setCmd("stop"); err != nil {
				return nil, err
			}
			continue
		}
		if arg == "--restart" {
			if err := setCmd("restart"); err != nil {
				return nil, err
			}
			continue
		}
		if arg == "--runtime" || arg == "--runtime-dir" {
			raw, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.runtime = strPtr(raw)
			i++
			continue
		}
		if arg == "--profile" || strings.HasPrefix(arg, "--profile=") {
			var raw string
			if arg == "--profile" {
				if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
					return nil, cliErr("missing value for --profile", 2)
				}
				raw = argv[i+1]
				i++
			} else {
				raw = arg[len("--profile="):]
			}
			valid, err := validateProfileOption(raw)
			if err != nil {
				return nil, err
			}
			opts.profile = valid
			continue
		}
		if arg == "--profile-dir" || strings.HasPrefix(arg, "--profile-dir=") {
			var raw string
			if arg == "--profile-dir" {
				if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
					return nil, cliErr("missing value for --profile-dir", 2)
				}
				raw = argv[i+1]
				i++
			} else {
				raw = arg[len("--profile-dir="):]
			}
			valid, err := validateProfileDirOption(raw)
			if err != nil {
				return nil, err
			}
			opts.profileDir = strPtr(valid)
			continue
		}
		if arg == "--open" || strings.HasPrefix(arg, "--open=") {
			var raw string
			if arg == "--open" {
				if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
					return nil, cliErr("missing value for --open (want top)", 2)
				}
				raw = argv[i+1]
				i++
			} else {
				raw = arg[len("--open="):]
			}
			valid, err := validateOpenOption(raw)
			if err != nil {
				return nil, err
			}
			opts.open = valid
			continue
		}
		if arg == "--no-build" {
			opts.noBuild = true
			continue
		}
		if arg == "--no-restore-save" {
			opts.noRestoreSave = true
			continue
		}
		if arg == "--no-restore" {
			opts.noRestore = true
			continue
		}
		if arg == "--lines" {
			raw, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			n, ok := parseIntStrict(raw)
			if !ok {
				return nil, cliErr("invalid value for --lines: "+raw+" (want a non-negative integer)", 2)
			}
			opts.lines = intPtr(int(n))
			i++
			continue
		}
		if arg == "-f" || arg == "--follow" {
			opts.follow = true
			continue
		}
		if arg == "--json" {
			opts.json = true
			continue
		}
		if arg == "--opencode-supervisor" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validatePathOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeSupervisor = strPtr(v)
			i++
			continue
		}
		if arg == "--opencode-runtime-kind" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validateRuntimeKindOption(raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeRuntimeKind = strPtr(v)
			i++
			continue
		}
		if arg == "--opencode-image" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validateImageOption(raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeImage = strPtr(v)
			i++
			continue
		}
		if arg == "--opencode-mounts-extra" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validatePathOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeMountsExtra = strPtr(v)
			i++
			continue
		}
		if arg == "--opencode-container-timeout-ms" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validatePositiveIntOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeContainerTimeout = v
			i++
			continue
		}
		if arg == "--opencode-mounts-fixture" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validatePathOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.opencodeMountsFixture = strPtr(v)
			i++
			continue
		}
		if arg == "--file-watch-interval" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validateNonNegativeIntOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.fileWatchIntervalMs = v
			i++
			continue
		}
		if arg == "--proc-root" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			v, err := validatePathOption(arg, raw)
			if err != nil {
				return nil, err
			}
			opts.service.procRoot = strPtr(v)
			i++
			continue
		}
		if arg == "--proc-tick-ms" {
			raw, err := needService(i, arg)
			if err != nil {
				return nil, err
			}
			n, ok := parseIntStrict(raw)
			if !ok || n < 1 || n > 60000 {
				return nil, cliErr("invalid value for --proc-tick-ms: "+raw+" (want an integer 1..60000)", 2)
			}
			v := int(n)
			opts.service.procTickMs = &v
			i++
			continue
		}
		if arg == "--opencode-fixture" || arg == "--opencode-url" || arg == "--opencode-token-env" ||
			arg == "--restore-file" || arg == "--context-id" {
			raw, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			switch arg {
			case "--opencode-fixture":
				opts.service.fixture = strPtr(raw)
			case "--opencode-url":
				v, err := validateOpenCodeUrlOption(raw)
				if err != nil {
					return nil, err
				}
				opts.service.opencodeUrl = strPtr(v)
			case "--opencode-token-env":
				opts.service.opencodeTokenEnv = strPtr(raw)
			case "--restore-file":
				opts.service.restoreFile = strPtr(raw)
			case "--context-id":
				opts.service.contextId = strPtr(raw)
			}
			i++
			continue
		}
		if arg == "--legacy-view" {
			opts.legacyView = true
			continue
		}
		if arg == "--verbose-log" {
			opts.verboseLog = true
			continue
		}
		if arg == "--theme" {
			if i+1 >= len(argv) {
				return nil, cliErr("missing value for --theme (want dark|light or a named palette)", 2)
			}
			theme := argv[i+1]
			if !validLauncherTheme(theme) {
				return nil, cliErr("invalid value for --theme: "+theme+
					" (want dark|light or a named palette)", 2)
			}
			opts.hostArgs = append(opts.hostArgs, arg, theme)
			i++
			continue
		}
		if arg == "--clipboard-text" || strings.HasPrefix(arg, "--clipboard-text=") {
			var raw string
			if arg == "--clipboard-text" {
				v, err := need(i, arg)
				if err != nil {
					return nil, err
				}
				raw = v
				i++
			} else {
				raw = arg[len("--clipboard-text="):]
			}
			v, err := validateClipboardTextOption(raw)
			if err != nil {
				return nil, err
			}
			opts.hostArgs = append(opts.hostArgs, "--clipboard-text", v)
			continue
		}
		if hostFlag[arg] {
			opts.hostArgs = append(opts.hostArgs, arg)
			continue
		}
		if hostValue[arg] {
			raw, err := need(i, arg)
			if err != nil {
				return nil, err
			}
			opts.hostArgs = append(opts.hostArgs, arg, raw)
			i++
			continue
		}
		if why, ok := rejected[arg]; ok {
			return nil, cliErr(why+" (got "+arg+")", 2)
		}
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			name := arg[:strings.Index(arg, "=")]
			if why, ok := rejected[name]; ok {
				return nil, cliErr(why+" (got "+name+")", 2)
			}
		}
		if strings.HasPrefix(arg, "-") {
			shown := arg
			if eq := strings.Index(arg, "="); eq > 0 {
				shown = arg[:eq]
			}
			return nil, cliErr("unknown option: "+shown+" (see --help)", 2)
		}
		return nil, cliErr("unexpected argument (host FILE is not used with the context service)", 2)
	}
	if opts.lines != nil && opts.cmd != "logs" {
		return nil, cliErr("--lines is only valid with logs (got "+opts.cmd+")", 2)
	}
	if opts.follow && opts.cmd != "logs" {
		return nil, cliErr("--follow/-f is only valid with logs (got "+opts.cmd+")", 2)
	}
	if opts.json && opts.cmd != "status" && opts.cmd != "doctor" {
		return nil, cliErr("--json is only valid with status or doctor (got "+opts.cmd+")", 2)
	}
	if opts.open != "" && opts.cmd != "launch" && opts.cmd != "restart" {
		return nil, cliErr("--open is only valid with launch or restart (got "+opts.cmd+")", 2)
	}
	hasWindowed := false
	for _, a := range opts.hostArgs {
		if a == "--windowed-view" {
			hasWindowed = true
		}
	}
	if opts.legacyView && hasWindowed {
		return nil, cliErr("--legacy-view conflicts with --windowed-view", 2)
	}
	if !opts.legacyView && !hasWindowed && (env["TRICH_LEGACY_VIEW"] == "1" || env["TRICH_LEGACY_VIEW"] == "true") {
		opts.legacyView = true
	}
	if env["TRICH_HOST_VERBOSE_LOG"] == "1" || env["TRICH_HOST_VERBOSE_LOG"] == "true" {
		opts.verboseLog = true
	}
	return opts, nil
}

func hasHostArg(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func resolveLauncherConfig(opts *parsedArgs, env map[string]string, exe string) *launcherConfig {
	ownGenID, ownGenDir, repoRoot := "", "", ""
	if id, dir, root, ok := generationFromExe(exe); ok {
		ownGenID, ownGenDir, repoRoot = id, dir, root
	}
	if repoRoot == "" && exe != "" {
		exeAbs := absClean(exe)
		if resolved, err := filepath.EvalSymlinks(exeAbs); err == nil {
			exeAbs = resolved
		}
		// <root>/logic-go/.build/trich
		buildDir := filepath.Dir(exeAbs)
		logicDir := filepath.Dir(buildDir)
		if filepath.Base(logicDir) == "logic-go" ||
			filepath.Base(buildDir) == ".build" {
			repoRoot = filepath.Dir(logicDir)
		}
	}
	if env["TRICH_ROOT"] != "" && env["TRICH_TEST_ROOT"] == "1" {
		repoRoot = absClean(env["TRICH_ROOT"])
		ownGenID, ownGenDir = "", ""
	}
	genID, genDir, genNote, genErr := "", "", "", ""
	if ownGenID != "" {
		genRoot := filepath.Join(repoRoot, generationRootRel)
		if validGenerationDir(genRoot, ownGenID) {
			genID, genDir = ownGenID, ownGenDir
		} else {
			genID, genDir, genNote, genErr = resolvePublishedGeneration(repoRoot)
		}
	} else {
		genID, genDir, genNote, genErr = resolvePublishedGeneration(repoRoot)
	}
	root := repoRoot
	hostDir := filepath.Join(repoRoot, "host-wayland")
	if resolved, err := filepath.EvalSymlinks(hostDir); err == nil {
		hostDir = resolved
	}
	serviceDir := filepath.Join(repoRoot, "logic-go")
	defaultRuntime := filepath.Join(repoRoot, "out", "session")
	runtimePath := defaultRuntime
	if opts.runtime != nil {
		runtimePath = absClean(*opts.runtime)
	}
	launchPath := absClean(".")
	if cwd, err := os.Getwd(); err == nil {
		launchPath = absClean(cwd)
	}
	cfg := &launcherConfig{
		cmd: opts.cmd, runtime: runtimePath,
		socket:          filepath.Join(runtimePath, "context.sock"),
		tokenFile:       filepath.Join(runtimePath, "token"),
		hostTokenFile:   filepath.Join(runtimePath, "host-token"),
		pidFile:         filepath.Join(runtimePath, "service.pid"),
		logFile:         filepath.Join(runtimePath, "service.log"),
		argvFile:        filepath.Join(runtimePath, "service.argv"),
		hostLog:         filepath.Join(runtimePath, "host.log"),
		mountsExtra:     filepath.Join(runtimePath, MountsExtraFile),
		profileConfig:   filepath.Join(runtimePath, ProfileConfigFile),
		launchDir:       launchPath,
		profile:         opts.profile,
		open:            opts.open,
		noBuild:         opts.noBuild,
		noRestore:       opts.noRestore,
		noRestoreSave:   opts.noRestoreSave,
		lines:           80,
		follow:          opts.follow,
		json:            opts.json,
		legacyView:      opts.legacyView,
		verboseLog:      opts.verboseLog,
		hostArgs:        append([]string{}, opts.hostArgs...),
		env:             env,
		repoRoot:        repoRoot,
		root:            root,
		generationID:    genID,
		generationDir:   genDir,
		generationNote:  genNote,
		generationError: genErr,
		hostDir:         hostDir,
		hostBin:         filepath.Join(hostDir, "trich-host"),
		serviceDir:      serviceDir,
		serviceWrapper:  filepath.Join(serviceDir, "trich-service"),
		serviceBin:      filepath.Join(serviceDir, ".build", "trich-service"),
		sessionBin:      filepath.Join(repoRoot, "bin", "trich-session"),
		defaultRuntime:  defaultRuntime,
	}
	if genDir != "" {
		cfg.hostBin = filepath.Join(genDir, "trich-host")
		cfg.serviceBin = filepath.Join(genDir, "trich-service")
		cfg.serviceWrapper = cfg.serviceBin
	}
	if opts.lines != nil {
		cfg.lines = *opts.lines
	}
	if opts.profileDir != nil {
		pd := absClean(*opts.profileDir)
		cfg.profileDir = &pd
	}
	restore := filepath.Join(runtimePath, "restore.json")
	if opts.service.restoreFile != nil {
		restore = absClean(*opts.service.restoreFile)
	}
	cfg.restoreFile = restore
	svc := opts.service
	cfg.service.contextId = "ctx"
	if svc.contextId != nil {
		cfg.service.contextId = *svc.contextId
	}
	if svc.fixture != nil {
		cfg.service.fixture = strPtr(absClean(*svc.fixture))
	}
	if svc.opencodeUrl != nil {
		cfg.service.opencodeUrl = strPtr(*svc.opencodeUrl)
	}
	if svc.opencodeTokenEnv != nil {
		cfg.service.opencodeTokenEnv = strPtr(*svc.opencodeTokenEnv)
	}
	if svc.opencodeSupervisor != nil {
		cfg.service.opencodeSupervisor = strPtr(*svc.opencodeSupervisor)
	}
	if svc.opencodeRuntimeKind != nil {
		cfg.service.opencodeRuntimeKind = strPtr(*svc.opencodeRuntimeKind)
	}
	if svc.opencodeImage != nil {
		cfg.service.opencodeImage = strPtr(*svc.opencodeImage)
	}
	if svc.opencodeMountsExtra != nil {
		cfg.service.opencodeMountsExtra = strPtr(absClean(*svc.opencodeMountsExtra))
	}
	if svc.opencodeContainerTimeout != nil {
		v := *svc.opencodeContainerTimeout
		cfg.service.opencodeContainerTimeout = &v
	}
	if svc.opencodeMountsFixture != nil {
		cfg.service.opencodeMountsFixture = strPtr(absClean(*svc.opencodeMountsFixture))
	}
	if svc.fileWatchIntervalMs != nil {
		v := *svc.fileWatchIntervalMs
		cfg.service.fileWatchIntervalMs = &v
	}
	if svc.procRoot != nil {
		cfg.service.procRoot = strPtr(absClean(*svc.procRoot))
	}
	if svc.procTickMs != nil {
		v := *svc.procTickMs
		cfg.service.procTickMs = &v
	}
	cfg.serviceExpl = launcherServiceExplicit{
		fixture: svc.fixture != nil, opencodeUrl: svc.opencodeUrl != nil,
		opencodeTokenEnv: svc.opencodeTokenEnv != nil, opencodeSupervisor: svc.opencodeSupervisor != nil,
		opencodeRuntimeKind: svc.opencodeRuntimeKind != nil, opencodeImage: svc.opencodeImage != nil,
		opencodeMountsExtra:      svc.opencodeMountsExtra != nil,
		opencodeContainerTimeout: svc.opencodeContainerTimeout != nil,
		opencodeMountsFixture:    svc.opencodeMountsFixture != nil,
		restoreFile:              svc.restoreFile != nil, contextId: svc.contextId != nil,
		fileWatchIntervalMs: svc.fileWatchIntervalMs != nil,
		procRoot:            svc.procRoot != nil, procTickMs: svc.procTickMs != nil,
	}
	return cfg
}

// Main is the Go launcher entry point. It preserves the public trich CLI,
// exit codes, streams, and timing stages without spawning Node.
func Main(argv []string, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	env := envMap(environ)
	internalRestart := env[InternalRestartEnv] == "1"
	delete(env, InternalRestartEnv)
	state := &launcherState{started: time.Now(), timing: env["TRICH_NATIVE_TIMING"] == "1", stderr: stderr}
	exe, _ := os.Executable()
	// Allow tests to run Main directly against a fixture root.
	if env["TRICH_TEST_ROOT"] == "1" && env["TRICH_NATIVE_TEST_EXE"] != "" {
		exe = env["TRICH_NATIVE_TEST_EXE"]
	}
	args := []string{}
	if len(argv) > 0 {
		args = argv[1:]
	}
	opts, err := parseArgs(args, env)
	if err != nil {
		return reportError(err, stderr)
	}
	if opts.help {
		cfg := resolveLauncherConfig(opts, env, exe)
		fmt.Fprint(stdout, usageText(cfg.defaultRuntime))
		return 0
	}
	if opts.version {
		fmt.Fprintf(stdout, "trich build_key=%s protocol=1\n", logic.BuildKey)
		return 0
	}
	cfg := resolveLauncherConfig(opts, env, exe)
	if internalRestart && opts.cmd == "launch" {
		cfg.internalRestart = true
	}
	code, err := runLauncher(cfg, state, stdin, stdout, stderr)
	if err != nil {
		return reportError(err, stderr)
	}
	return code
}

func reportError(err error, stderr io.Writer) int {
	var ce *cliError
	if errors.As(err, &ce) {
		fmt.Fprintf(stderr, "trich: %s\n", ce.Message)
		if ce.Code != 0 {
			return ce.Code
		}
		return 1
	}
	var ie *initError
	if errors.As(err, &ie) {
		fmt.Fprintf(stderr, "trich: %s\n", ie.Message)
		if ie.ExitCode != 0 {
			return ie.ExitCode
		}
		return 1
	}
	fmt.Fprintf(stderr, "trich: %s\n", err.Error())
	return 1
}

func sortedDedup(items []string) []string {
	set := map[string]bool{}
	for _, item := range items {
		if item != "" {
			set[item] = true
		}
	}
	out := make([]string, 0, len(set))
	for item := range set {
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
