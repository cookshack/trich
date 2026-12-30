package launcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Go implementation of bin/trich-session.mjs: command-role session control
// CLI (status/save/save-restore/quit) speaking trich-context protocol v1 over
// the per-context Unix socket. Tokens are read only in memory and never
// printed, logged, or placed in argv. bin/trich-session is the POSIX wrapper
// that executes the .build/trich-session binary built from
// cmd/trich-session; bin/trich-session.mjs remains the parity reference.

const (
	sessionDefaultTimeoutMs int64 = 5000
	sessionMaxTokenBytes    int64 = 4096
	sessionMaxLineBytes           = 4 * 1024 * 1024
)

type sessionUsageError struct {
	message string
}

func (e *sessionUsageError) Error() string { return e.message }

func sessionUsageErr(message string) error { return &sessionUsageError{message: message} }

type sessionCLIError struct {
	message  string
	exitCode int
	code     string
}

func (e *sessionCLIError) Error() string { return e.message }

func sessionCliErr(message string, exitCode int, code string) error {
	return &sessionCLIError{message: message, exitCode: exitCode, code: code}
}

type sessionTransportError struct {
	message string
}

func (e *sessionTransportError) Error() string { return e.message }

func sessionTransportErr(message string) error { return &sessionTransportError{message: message} }

type sessionOptions struct {
	runtime   *string
	socket    *string
	tokenFile *string
	tokenEnv  *string
	json      bool
	timeoutMs int64
	help      bool
	cmd       string
	hasCmd    bool
}

func sessionUsageText(defaultRuntime string) string {
	return `usage: trich-session [options] <status|save|save-restore|quit>

Control a live trich context over its Unix socket using command role.

options:
  --runtime DIR        runtime layout DIR/context.sock + DIR/token
                       (default: ` + defaultRuntime + `)
  --socket PATH        connect directly to a Unix socket (needs --token-file
                       or --token-env)
  --token-file PATH    capability token file (regular, owned, mode 0600)
  --token-env VAR      read capability token from environment variable VAR
  --json               print one stable JSON object
  --timeout MS         overall operation timeout in ms (default: ` + strconv.FormatInt(sessionDefaultTimeoutMs, 10) + `)
  --help, -h           show this help

commands:
  status               lifecycle status (context, role, subscribers, restore)
  save, save-restore   write the session restore file (restore-save)
  quit                 request clean shutdown and wait for socket cleanup

--runtime cannot be combined with --socket, --token-file, or --token-env.
Tokens are read only in memory and never printed, logged, or passed in argv.
Exit codes: 0 ok, 2 usage/auth/startup, 3 service rejected, 5 transport.
`
}

func sessionParseTimeout(text string) (int64, error) {
	if text == "" {
		return 0, sessionUsageErr("--timeout must be a positive integer")
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, sessionUsageErr("--timeout must be a positive integer")
		}
	}
	n, err := strconv.ParseUint(text, 10, 64)
	if err != nil || n < 1 || n > 9007199254740991 {
		return 0, sessionUsageErr("--timeout must be >= 1")
	}
	return int64(n), nil
}

func sessionTakeValue(argv []string, i int, name string, inline *string) (string, int, error) {
	if inline != nil {
		return *inline, i, nil
	}
	if i+1 >= len(argv) {
		return "", i, sessionUsageErr("missing value for " + name)
	}
	return argv[i+1], i + 1, nil
}

func sessionParseArgs(argv []string) (*sessionOptions, error) {
	opts := &sessionOptions{timeoutMs: sessionDefaultTimeoutMs}
	for i := 0; i < len(argv); i++ {
		raw := argv[i]
		name := raw
		var inline *string
		if strings.HasPrefix(raw, "--") {
			if eq := strings.IndexByte(raw, '='); eq >= 0 {
				name = raw[:eq]
				v := raw[eq+1:]
				inline = &v
			}
		}
		if name == "--help" || name == "-h" {
			opts.help = true
			continue
		}
		if name == "--json" {
			if inline != nil {
				return nil, sessionUsageErr("--json takes no value")
			}
			opts.json = true
			continue
		}
		if name == "--runtime" || name == "--socket" || name == "--token-file" || name == "--token-env" {
			v, ni, err := sessionTakeValue(argv, i, name, inline)
			if err != nil {
				return nil, err
			}
			i = ni
			if v == "" {
				return nil, sessionUsageErr(name + " requires a non-empty value")
			}
			switch name {
			case "--runtime":
				opts.runtime = &v
			case "--socket":
				opts.socket = &v
			case "--token-file":
				opts.tokenFile = &v
			default:
				opts.tokenEnv = &v
			}
			continue
		}
		if name == "--timeout" {
			v, ni, err := sessionTakeValue(argv, i, name, inline)
			if err != nil {
				return nil, err
			}
			i = ni
			ms, err := sessionParseTimeout(v)
			if err != nil {
				return nil, err
			}
			opts.timeoutMs = ms
			continue
		}
		if strings.HasPrefix(raw, "-") && raw != "-" {
			return nil, sessionUsageErr("unknown option: " + raw)
		}
		if opts.hasCmd {
			return nil, sessionUsageErr("unexpected argument: " + raw)
		}
		opts.cmd = raw
		opts.hasCmd = true
	}
	if opts.help {
		return opts, nil
	}
	if !opts.hasCmd {
		return nil, sessionUsageErr("missing command (want status|save|save-restore|quit)")
	}
	if opts.cmd != "status" && opts.cmd != "save" && opts.cmd != "save-restore" && opts.cmd != "quit" {
		return nil, sessionUsageErr("unknown command: " + opts.cmd + " (want status|save|save-restore|quit)")
	}
	runtime := opts.runtime != nil
	socket := opts.socket != nil
	tokenFile := opts.tokenFile != nil
	tokenEnv := opts.tokenEnv != nil
	if runtime && (socket || tokenFile || tokenEnv) {
		return nil, sessionUsageErr("--runtime cannot be combined with --socket, --token-file, or --token-env")
	}
	if tokenFile && tokenEnv {
		return nil, sessionUsageErr("choose one of --token-file or --token-env")
	}
	if socket {
		if !tokenFile && !tokenEnv {
			return nil, sessionUsageErr("--socket needs --token-file or --token-env")
		}
	} else if !runtime && tokenFile {
		return nil, sessionUsageErr("--token-file needs --socket")
	}
	return opts, nil
}

func sessionHasExactArg(argv []string, want string) bool {
	for _, a := range argv {
		if a == want {
			return true
		}
	}
	return false
}

func sessionRepoRoot(env map[string]string, exe string) string {
	if root := env["TRICH_SESSION_ROOT"]; root != "" {
		return absClean(root)
	}
	if env["TRICH_TEST_ROOT"] == "1" && env["TRICH_ROOT"] != "" {
		return absClean(env["TRICH_ROOT"])
	}
	if exe != "" {
		exeAbs := absClean(exe)
		if resolved, err := filepath.EvalSymlinks(exeAbs); err == nil {
			exeAbs = resolved
		}
		buildDir := filepath.Dir(exeAbs)
		logicDir := filepath.Dir(buildDir)
		switch {
		case filepath.Base(buildDir) == ".build" && filepath.Base(logicDir) == "logic-go":
			return filepath.Dir(logicDir)
		case filepath.Base(buildDir) == "logic-go":
			return filepath.Dir(buildDir)
		case filepath.Base(logicDir) == "logic-go":
			return filepath.Dir(logicDir)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return absClean(wd)
	}
	return "."
}

func sessionLstatOrNull(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return nil, nil
		}
		return nil, err
	}
	return fi, nil
}

func sessionSameUID(fi os.FileInfo) bool {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid) == os.Geteuid()
	}
	return true
}

func sessionValidateRuntimeDir(path string) error {
	st, err := sessionLstatOrNull(path)
	if err != nil {
		return sessionCliErr("cannot inspect runtime directory: "+err.Error(), 2, "runtime_invalid")
	}
	if st == nil {
		return sessionCliErr("runtime directory not found: "+path, 2, "runtime_invalid")
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return sessionCliErr("runtime path is a symlink: "+path, 2, "runtime_invalid")
	}
	if !st.IsDir() {
		return sessionCliErr("runtime path is not a directory: "+path, 2, "runtime_invalid")
	}
	if !sessionSameUID(st) {
		return sessionCliErr("runtime directory is not owned by current user: "+path, 2, "runtime_invalid")
	}
	return nil
}

func sessionValidateSocketPath(path string) error {
	st, err := sessionLstatOrNull(path)
	if err != nil {
		return sessionCliErr("cannot inspect socket: "+err.Error(), 2, "socket_invalid")
	}
	if st == nil {
		return sessionCliErr("socket not found: "+path, 2, "socket_invalid")
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return sessionCliErr("socket path is a symlink: "+path, 2, "socket_invalid")
	}
	if st.Mode()&os.ModeSocket == 0 {
		return sessionCliErr("socket path is not a Unix socket: "+path, 2, "socket_invalid")
	}
	if !sessionSameUID(st) {
		return sessionCliErr("socket is not owned by current user: "+path, 2, "socket_invalid")
	}
	return nil
}

func sessionCheckTokenStat(st os.FileInfo, path string) error {
	if st == nil {
		return sessionCliErr("token file not found: "+path, 2, "token_invalid")
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return sessionCliErr("token file is a symlink: "+path, 2, "token_invalid")
	}
	if !st.Mode().IsRegular() {
		return sessionCliErr("token file is not a regular file: "+path, 2, "token_invalid")
	}
	if !sessionSameUID(st) {
		return sessionCliErr("token file is not owned by current user: "+path, 2, "token_invalid")
	}
	if st.Mode().Perm()&0o077 != 0 {
		return sessionCliErr("token file permissions must not allow group/other access (want 0600): "+path, 2, "token_invalid")
	}
	return nil
}

func sessionReadTokenFile(path string) (string, error) {
	st, err := sessionLstatOrNull(path)
	if err != nil {
		return "", sessionCliErr("cannot inspect token file: "+err.Error(), 2, "token_invalid")
	}
	if err := sessionCheckTokenStat(st, path); err != nil {
		return "", err
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return "", sessionCliErr("token file is a symlink: "+path, 2, "token_invalid")
		}
		return "", sessionCliErr("cannot read token file: "+errnoCode(err), 2, "token_invalid")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return "", sessionCliErr("cannot read token file: "+errnoCode(err), 2, "token_invalid")
	}
	if err := sessionCheckTokenStat(fst, path); err != nil {
		return "", err
	}
	if fst.Size() > sessionMaxTokenBytes {
		return "", sessionCliErr("token file is too large: "+path, 2, "token_invalid")
	}
	buf := make([]byte, int(fst.Size()))
	total := 0
	for total < len(buf) {
		n, rerr := f.Read(buf[total:])
		if n > 0 {
			total += n
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			if errors.Is(rerr, syscall.EINTR) {
				continue
			}
			return "", sessionCliErr("cannot read token file: "+errnoCode(rerr), 2, "token_invalid")
		}
		if n <= 0 {
			break
		}
	}
	tok := strings.TrimSpace(string(buf[:total]))
	if tok == "" {
		return "", sessionCliErr("token file is empty: "+path, 2, "token_invalid")
	}
	if strings.ContainsAny(tok, "\r\n\x00") {
		return "", sessionCliErr("token file contains an invalid token: "+path, 2, "token_invalid")
	}
	return tok, nil
}

func sessionReadTokenEnv(env map[string]string, name string) (string, error) {
	raw, ok := env[name]
	if !ok || strings.TrimSpace(raw) == "" {
		return "", sessionCliErr("token environment variable is unset or empty: "+name, 2, "token_env_invalid")
	}
	tok := strings.TrimSpace(raw)
	if strings.ContainsAny(tok, "\r\n\x00") {
		return "", sessionCliErr("token environment variable contains an invalid token: "+name, 2, "token_env_invalid")
	}
	return tok, nil
}

type sessionEndpoint struct {
	runtimeMode bool
	socketPath  string
	tokenPath   *string
	token       string
}

func sessionResolvePath(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func sessionResolveLayout(runtimePath string) (*sessionEndpoint, error) {
	runtime := sessionResolvePath(runtimePath)
	if err := sessionValidateRuntimeDir(runtime); err != nil {
		return nil, err
	}
	socketPath := filepath.Join(runtime, "context.sock")
	tokenPath := filepath.Join(runtime, "token")
	if err := sessionValidateSocketPath(socketPath); err != nil {
		return nil, err
	}
	token, err := sessionReadTokenFile(tokenPath)
	if err != nil {
		return nil, err
	}
	return &sessionEndpoint{
		runtimeMode: true,
		socketPath:  socketPath,
		tokenPath:   &tokenPath,
		token:       token,
	}, nil
}

func sessionResolveEndpoint(opts *sessionOptions, env map[string]string, defaultRuntime string) (*sessionEndpoint, error) {
	if opts.runtime != nil {
		return sessionResolveLayout(*opts.runtime)
	}
	if opts.socket != nil {
		socketPath := sessionResolvePath(*opts.socket)
		if err := sessionValidateSocketPath(socketPath); err != nil {
			return nil, err
		}
		var tokenPath *string
		var token string
		var err error
		if opts.tokenFile != nil {
			tp := sessionResolvePath(*opts.tokenFile)
			token, err = sessionReadTokenFile(tp)
			if err != nil {
				return nil, err
			}
			tokenPath = &tp
		} else {
			token, err = sessionReadTokenEnv(env, *opts.tokenEnv)
			if err != nil {
				return nil, err
			}
		}
		return &sessionEndpoint{runtimeMode: false, socketPath: socketPath, tokenPath: tokenPath, token: token}, nil
	}
	if opts.tokenEnv != nil {
		runtime := sessionResolvePath(defaultRuntime)
		socketPath := filepath.Join(runtime, "context.sock")
		if err := sessionValidateRuntimeDir(runtime); err != nil {
			return nil, err
		}
		if err := sessionValidateSocketPath(socketPath); err != nil {
			return nil, err
		}
		token, err := sessionReadTokenEnv(env, *opts.tokenEnv)
		if err != nil {
			return nil, err
		}
		return &sessionEndpoint{runtimeMode: false, socketPath: socketPath, tokenPath: nil, token: token}, nil
	}
	return sessionResolveLayout(defaultRuntime)
}

type sessionRedactor struct {
	token string
}

func (r *sessionRedactor) redactString(s string) string {
	if r != nil && r.token != "" {
		return strings.ReplaceAll(s, r.token, RedactedValue)
	}
	return s
}

func (r *sessionRedactor) redactStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := r.redactString(*p)
	return &v
}

func (r *sessionRedactor) redactValue(v any) any {
	switch x := v.(type) {
	case string:
		return r.redactString(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = r.redactValue(x[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = r.redactValue(val)
		}
		return out
	default:
		return v
	}
}

var errSessionLineTooLarge = errors.New("service response line too large")

type sessionSocketClient struct {
	socketPath string
	timeoutMs  int64
	deadline   time.Time
	conn       net.Conn
	reader     *bufio.Reader
	closed     bool
	fatal      error
	counter    int
}

func sessionTimeoutDuration(ms int64) time.Duration {
	const maxMs = int64(9223372036854775807) / int64(time.Millisecond)
	if ms > maxMs {
		return time.Duration(9223372036854775807)
	}
	if ms < 1 {
		ms = 1
	}
	return time.Duration(ms) * time.Millisecond
}

func sessionNewClient(socketPath string, timeoutMs int64) *sessionSocketClient {
	return &sessionSocketClient{
		socketPath: socketPath,
		timeoutMs:  timeoutMs,
		deadline:   time.Now().Add(sessionTimeoutDuration(timeoutMs)),
	}
}

func (c *sessionSocketClient) remaining() time.Duration {
	return time.Until(c.deadline)
}

func sessionIsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (c *sessionSocketClient) connect() error {
	rem := c.remaining()
	if rem <= 0 {
		return sessionCliErr("timed out connecting to socket: "+c.socketPath, 2, "connect_failed")
	}
	dialer := net.Dialer{Timeout: rem}
	conn, err := dialer.Dial("unix", c.socketPath)
	if err != nil {
		if sessionIsTimeout(err) {
			return sessionCliErr("timed out connecting to socket: "+c.socketPath, 2, "connect_failed")
		}
		return sessionCliErr("cannot connect to socket "+c.socketPath+": "+errnoCode(err), 2, "connect_failed")
	}
	c.conn = conn
	c.reader = bufio.NewReader(conn)
	_ = conn.SetDeadline(c.deadline)
	return nil
}

func (c *sessionSocketClient) destroy() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func (c *sessionSocketClient) writeLine(v any) error {
	raw := append(sessionJSONBytes(v), '\n')
	for len(raw) > 0 {
		n, err := c.conn.Write(raw)
		if n > 0 {
			raw = raw[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func (c *sessionSocketClient) readLine() ([]byte, error) {
	var line []byte
	for {
		frag, err := c.reader.ReadSlice('\n')
		if len(frag) > 0 {
			if len(line)+len(frag) > sessionMaxLineBytes {
				return nil, errSessionLineTooLarge
			}
			line = append(line, frag...)
		}
		if err == nil {
			if len(line) > 0 && line[len(line)-1] == '\n' {
				return line[:len(line)-1], nil
			}
			return line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return nil, err
	}
}

func sessionSlice200(s string) string {
	r := []rune(s)
	if len(r) <= 200 {
		return s
	}
	return string(r[:200])
}

func (c *sessionSocketClient) request(req map[string]any) (map[string]any, error) {
	if c.fatal != nil {
		return nil, c.fatal
	}
	if c.closed {
		return nil, sessionTransportErr("service socket closed")
	}
	if c.remaining() <= 0 {
		return nil, sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for service response", c.timeoutMs))
	}
	idVal, hasID := req["id"]
	var id any
	if hasID && idVal != nil {
		id = idVal
	} else {
		c.counter++
		id = "bs" + strconv.Itoa(c.counter)
	}
	ids, isStringID := id.(string)
	payload := make(map[string]any, len(req)+2)
	for k, v := range req {
		payload[k] = v
	}
	payload["v"] = 1
	payload["id"] = id
	key := string(sessionJSONBytes(id))
	if err := c.writeLine(payload); err != nil {
		if sessionIsTimeout(err) {
			return nil, sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for service response id=%s", c.timeoutMs, key))
		}
		return nil, sessionTransportErr("cannot write to service socket: " + err.Error())
	}
	for {
		raw, err := c.readLine()
		if err != nil {
			if errors.Is(err, errSessionLineTooLarge) {
				c.fatal = sessionTransportErr("service response line too large")
				c.destroy()
				return nil, c.fatal
			}
			if errors.Is(err, io.EOF) {
				c.closed = true
				return nil, sessionTransportErr("service socket closed before response")
			}
			if sessionIsTimeout(err) {
				return nil, sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for service response id=%s", c.timeoutMs, key))
			}
			return nil, sessionTransportErr("socket error: " + errnoCode(err))
		}
		rawStr := string(raw)
		trimmed := strings.TrimSpace(rawStr)
		if trimmed == "" {
			continue
		}
		var value any
		if jerr := json.Unmarshal([]byte(trimmed), &value); jerr != nil {
			c.fatal = sessionTransportErr("non-JSON response from service: " + sessionSlice200(rawStr))
			c.destroy()
			return nil, c.fatal
		}
		obj, ok := value.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := obj["type"].(string)
		if typ != "response" {
			continue
		}
		outID, hasOutID := obj["id"]
		matched := false
		if !hasOutID || outID == nil {
			matched = true
		} else if isStringID {
			if s, ok := outID.(string); ok && s == ids {
				matched = true
			}
		}
		if !matched {
			continue
		}
		return obj, nil
	}
}

func (c *sessionSocketClient) waitClose() error {
	if c.closed {
		return nil
	}
	if c.remaining() <= 0 {
		return sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for service socket to close", c.timeoutMs))
	}
	buf := make([]byte, 4096)
	for {
		_, err := c.reader.Read(buf)
		if err != nil {
			if errors.Is(err, io.EOF) {
				c.closed = true
				return nil
			}
			if sessionIsTimeout(err) {
				return sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for service socket to close", c.timeoutMs))
			}
			// The service socket closed after an error; Node resolves close
			// waiters on the socket 'close' event regardless of fatal state.
			c.closed = true
			c.fatal = sessionTransportErr("socket error: " + errnoCode(err))
			return nil
		}
	}
}

func sessionWaitForPathsGone(client *sessionSocketClient, paths []string) error {
	pending := make([]string, 0, len(paths))
	for _, p := range paths {
		if p != "" {
			pending = append(pending, p)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	for {
		anyLeft := false
		for i := len(pending) - 1; i >= 0; i-- {
			st, err := sessionLstatOrNull(pending[i])
			if err != nil {
				return sessionTransportErr("cannot inspect cleanup path " + pending[i] + ": " + err.Error())
			}
			if st == nil {
				pending = append(pending[:i], pending[i+1:]...)
			} else {
				anyLeft = true
			}
		}
		if !anyLeft {
			return nil
		}
		rem := client.remaining()
		if rem <= 0 {
			return sessionTransportErr(fmt.Sprintf("timeout after %dms waiting for cleanup of %s", client.timeoutMs, strings.Join(pending, ", ")))
		}
		sleep := 10 * time.Millisecond
		if rem < sleep {
			sleep = rem
		}
		if sleep > 0 {
			time.Sleep(sleep)
		}
	}
}

func sessionServiceRejection(r map[string]any, what string) error {
	code := "service_rejected"
	if s, ok := r["code"].(string); ok {
		code = s
	}
	message := "service rejected " + what
	if s, ok := r["error"].(string); ok {
		message = s
	}
	return sessionCliErr(message, 3, code)
}

func sessionStringField(m map[string]any, key string) *string {
	if s, ok := m[key].(string); ok {
		return &s
	}
	return nil
}

func sessionIntField(m map[string]any, key string) *int64 {
	v, ok := m[key]
	if !ok {
		return nil
	}
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return nil
		}
		if n < -9223372036854775808.0 || n >= 9223372036854775808.0 {
			return nil
		}
		i := int64(n)
		return &i
	case int:
		i := int64(n)
		return &i
	case int64:
		i := n
		return &i
	default:
		return nil
	}
}

func sessionBoolTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

type sessionSaveResult struct {
	Ok          bool    `json:"ok"`
	RestoreFile *string `json:"restore_file"`
	Bytes       *int64  `json:"bytes"`
	Buffers     *int64  `json:"buffers"`
	Views       *int64  `json:"views"`
	Focus       *string `json:"focus"`
}

func sessionNormalizeSave(r map[string]any, red *sessionRedactor) *sessionSaveResult {
	return &sessionSaveResult{
		Ok:          true,
		RestoreFile: red.redactStringPtr(sessionStringField(r, "restore_file")),
		Bytes:       sessionIntField(r, "bytes"),
		Buffers:     sessionIntField(r, "buffers"),
		Views:       sessionIntField(r, "views"),
		Focus:       red.redactStringPtr(sessionStringField(r, "focus")),
	}
}

type sessionStatusResult struct {
	Ok              bool    `json:"ok"`
	Lifecycle       *string `json:"lifecycle"`
	ContextID       *string `json:"context_id"`
	Role            *string `json:"role"`
	Subscribers     int64   `json:"subscribers"`
	RestoreFile     *string `json:"restore_file"`
	RestoreLoaded   *bool   `json:"restore_loaded"`
	ReattachPending []any   `json:"reattach_pending"`
}

func sessionNormalizeStatus(r map[string]any, red *sessionRedactor) *sessionStatusResult {
	subscribers := int64(0)
	if p := sessionIntField(r, "subscribers"); p != nil {
		subscribers = *p
	}
	var loaded *bool
	if b, ok := r["restore_loaded"].(bool); ok {
		loaded = &b
	}
	pending := make([]any, 0)
	if arr, ok := r["reattach_pending"].([]any); ok {
		redArr := red.redactValue(arr)
		if slice, ok := redArr.([]any); ok && slice != nil {
			pending = slice
		}
	}
	return &sessionStatusResult{
		Ok:              true,
		Lifecycle:       red.redactStringPtr(sessionStringField(r, "lifecycle")),
		ContextID:       red.redactStringPtr(sessionStringField(r, "context_id")),
		Role:            red.redactStringPtr(sessionStringField(r, "role")),
		Subscribers:     subscribers,
		RestoreFile:     red.redactStringPtr(sessionStringField(r, "restore_file")),
		RestoreLoaded:   loaded,
		ReattachPending: pending,
	}
}

type sessionQuitResult struct {
	Ok        bool   `json:"ok"`
	Lifecycle string `json:"lifecycle"`
	Quitting  bool   `json:"quitting"`
}

func sessionNormalizeQuit(r map[string]any, red *sessionRedactor) *sessionQuitResult {
	lifecycle := "quitting"
	if s, ok := r["lifecycle"].(string); ok {
		lifecycle = s
	}
	return &sessionQuitResult{
		Ok:        true,
		Lifecycle: red.redactString(lifecycle),
		Quitting:  sessionBoolTrue(r["quitting"]),
	}
}

type sessionErrorResult struct {
	Ok    bool   `json:"ok"`
	Code  string `json:"code"`
	Error string `json:"error"`
}

func sessionJSONBytes(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte("null")
	}
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return append([]byte(nil), b...)
}

func sessionWriteJSON(w io.Writer, v any) {
	_, _ = w.Write(append(sessionJSONBytes(v), '\n'))
}

func sessionNullableString(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

func sessionNullableInt(p *int64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatInt(*p, 10)
}

func sessionNullableBool(p *bool) string {
	if p == nil {
		return "-"
	}
	if *p {
		return "true"
	}
	return "false"
}

func sessionArrayElementString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		if s, ok := jsNumberString(x); ok {
			return s
		}
		return ""
	case map[string]any:
		return "[object Object]"
	case []any:
		return sessionArrayJoin(x)
	default:
		return fmt.Sprint(x)
	}
}

func sessionArrayJoin(arr []any) string {
	parts := make([]string, len(arr))
	for i, v := range arr {
		parts[i] = sessionArrayElementString(v)
	}
	return strings.Join(parts, ",")
}

func sessionRenderArray(arr []any) string {
	if len(arr) == 0 {
		return "none"
	}
	return sessionArrayJoin(arr)
}

func sessionRenderSaveHuman(r *sessionSaveResult) string {
	var b strings.Builder
	b.WriteString("ok: true\n")
	b.WriteString("restore_file: " + sessionNullableString(r.RestoreFile) + "\n")
	b.WriteString("bytes: " + sessionNullableInt(r.Bytes) + "\n")
	b.WriteString("buffers: " + sessionNullableInt(r.Buffers) + "\n")
	b.WriteString("views: " + sessionNullableInt(r.Views) + "\n")
	b.WriteString("focus: " + sessionNullableString(r.Focus) + "\n")
	return b.String()
}

func sessionRenderStatusHuman(r *sessionStatusResult) string {
	var b strings.Builder
	b.WriteString("ok: true\n")
	b.WriteString("lifecycle: " + sessionNullableString(r.Lifecycle) + "\n")
	b.WriteString("context_id: " + sessionNullableString(r.ContextID) + "\n")
	b.WriteString("role: " + sessionNullableString(r.Role) + "\n")
	b.WriteString("subscribers: " + strconv.FormatInt(r.Subscribers, 10) + "\n")
	b.WriteString("restore_file: " + sessionNullableString(r.RestoreFile) + "\n")
	b.WriteString("restore_loaded: " + sessionNullableBool(r.RestoreLoaded) + "\n")
	b.WriteString("reattach_pending: " + sessionRenderArray(r.ReattachPending) + "\n")
	return b.String()
}

func sessionRenderQuitHuman(r *sessionQuitResult) string {
	var b strings.Builder
	b.WriteString("ok: true\n")
	b.WriteString("lifecycle: " + r.Lifecycle + "\n")
	if r.Quitting {
		b.WriteString("quitting: true\n")
	} else {
		b.WriteString("quitting: false\n")
	}
	return b.String()
}

func sessionClassifyError(err error, red *sessionRedactor) (int, string, string) {
	exitCode := 5
	code := "transport_error"
	message := err.Error()
	var ce *sessionCLIError
	if errors.As(err, &ce) {
		exitCode = ce.exitCode
		code = ce.code
		message = ce.message
	} else {
		var te *sessionTransportError
		if errors.As(err, &te) {
			message = te.message
		}
	}
	code = red.redactString(code)
	message = red.redactString(message)
	return exitCode, code, message
}

// SessionMain is the Go entry point for bin/trich-session.
func SessionMain(argv []string, envList []string, stdout, stderr io.Writer) int {
	env := envMap(envList)
	opts, err := sessionParseArgs(argv)
	if err != nil {
		var ue *sessionUsageError
		if errors.As(err, &ue) {
			if sessionHasExactArg(argv, "--json") {
				sessionWriteJSON(stdout, sessionErrorResult{Ok: false, Code: "usage_error", Error: ue.message})
			}
			fmt.Fprintf(stderr, "trich-session: usage_error: %s\n", ue.message)
			return 2
		}
		if sessionHasExactArg(argv, "--json") {
			sessionWriteJSON(stdout, sessionErrorResult{Ok: false, Code: "cli_error", Error: err.Error()})
		}
		fmt.Fprintf(stderr, "trich-session: cli_error: %s\n", err.Error())
		return 2
	}
	exe, _ := os.Executable()
	root := sessionRepoRoot(env, exe)
	defaultRuntime := filepath.Join(root, "out", "session")
	if opts.help {
		_, _ = io.WriteString(stdout, sessionUsageText(defaultRuntime))
		return 0
	}

	red := &sessionRedactor{}
	var client *sessionSocketClient
	defer func() {
		if client != nil {
			client.destroy()
		}
	}()

	var result any
	var human string
	runErr := func() error {
		endpoint, err := sessionResolveEndpoint(opts, env, defaultRuntime)
		if err != nil {
			return err
		}
		red.token = endpoint.token
		client = sessionNewClient(endpoint.socketPath, opts.timeoutMs)
		if err := client.connect(); err != nil {
			return err
		}
		hello, err := client.request(map[string]any{
			"id":               "hello",
			"op":               "hello",
			"protocol":         "trich-context",
			"protocol_version": 1,
			"role":             "command",
			"token":            endpoint.token,
		})
		if err != nil {
			return err
		}
		if hello == nil || !sessionBoolTrue(hello["ok"]) {
			code := "hello_failed"
			if s, ok := hello["code"].(string); ok {
				code = s
			}
			message := "service rejected hello"
			if s, ok := hello["error"].(string); ok {
				message = s
			}
			return sessionCliErr(message, 2, code)
		}
		switch opts.cmd {
		case "status":
			r, err := client.request(map[string]any{"id": "status", "op": "lifecycle", "action": "status"})
			if err != nil {
				return err
			}
			if r == nil || !sessionBoolTrue(r["ok"]) {
				return sessionServiceRejection(r, "status")
			}
			sr := sessionNormalizeStatus(r, red)
			result = sr
			human = sessionRenderStatusHuman(sr)
		case "save", "save-restore":
			r, err := client.request(map[string]any{"id": "save", "op": "restore-save"})
			if err != nil {
				return err
			}
			if r == nil || !sessionBoolTrue(r["ok"]) {
				return sessionServiceRejection(r, "save")
			}
			sr := sessionNormalizeSave(r, red)
			result = sr
			human = sessionRenderSaveHuman(sr)
		case "quit":
			r, err := client.request(map[string]any{"id": "quit", "op": "lifecycle", "action": "quit"})
			if err != nil {
				return err
			}
			if r == nil || !sessionBoolTrue(r["ok"]) {
				return sessionServiceRejection(r, "quit")
			}
			if err := client.waitClose(); err != nil {
				return err
			}
			cleanup := []string{endpoint.socketPath}
			if endpoint.runtimeMode && endpoint.tokenPath != nil {
				cleanup = append(cleanup, *endpoint.tokenPath)
			}
			if err := sessionWaitForPathsGone(client, cleanup); err != nil {
				return err
			}
			qr := sessionNormalizeQuit(r, red)
			result = qr
			human = sessionRenderQuitHuman(qr)
		}
		return nil
	}()
	if runErr == nil {
		if opts.json {
			sessionWriteJSON(stdout, result)
		} else {
			_, _ = io.WriteString(stdout, human)
		}
		return 0
	}
	exitCode, code, message := sessionClassifyError(runErr, red)
	if opts.json {
		sessionWriteJSON(stdout, sessionErrorResult{Ok: false, Code: code, Error: message})
	}
	fmt.Fprintf(stderr, "trich-session: %s: %s\n", code, message)
	return exitCode
}
