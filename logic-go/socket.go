package logic

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const DefaultResponseQueue = 64

var errSocketClosed = errors.New("socket connection closed")
var errSocketOverflow = errors.New("socket response queue overflow")

/* ------------------------------------------------------------------------- */
/* Per-connection socket writer: bounded response queue, event snapshots */

type socketIO struct {
	conn       net.Conn
	mu         sync.Mutex
	cond       *sync.Cond
	pending    [][]byte
	maxPending int
	closing    bool
	closed     bool
	busy       bool
	writeMu    sync.Mutex
	closeOnce  sync.Once
	done       chan struct{}
}

func newSocketIO(conn net.Conn, maxPending int) *socketIO {
	if maxPending < 1 {
		maxPending = DefaultResponseQueue
	}
	io := &socketIO{
		conn:       conn,
		maxPending: maxPending,
		done:       make(chan struct{}),
	}
	io.cond = sync.NewCond(&io.mu)
	go io.pumpWriter()
	return io
}

func (io *socketIO) writeRaw(line []byte) error {
	io.mu.Lock()
	closed := io.closed
	io.mu.Unlock()
	if closed {
		return errSocketClosed
	}
	io.writeMu.Lock()
	defer io.writeMu.Unlock()
	io.mu.Lock()
	closed = io.closed
	io.mu.Unlock()
	if closed {
		return errSocketClosed
	}
	_ = io.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	for len(line) > 0 {
		n, err := io.conn.Write(line)
		if n > 0 {
			line = line[n:]
		}
		if err != nil {
			io.closeNow()
			return err
		}
	}
	return nil
}

// writeResponse never blocks the serialized editor loop. Responses are queued
// to the per-connection writer; if the bounded queue overflows the slow client
// is disconnected so it can never stall the context or other clients.
func (io *socketIO) writeResponse(line []byte) error {
	io.mu.Lock()
	if io.closed || io.closing {
		io.mu.Unlock()
		return errSocketClosed
	}
	if len(io.pending) >= io.maxPending {
		io.mu.Unlock()
		io.closeNow()
		return errSocketOverflow
	}
	cp := append([]byte(nil), line...)
	io.pending = append(io.pending, cp)
	io.cond.Signal()
	io.mu.Unlock()
	return nil
}

// writeEvent is called from a subscriber's own pump goroutine. The subscriber
// mailbox already bounds/coalesces snapshots; this write may block only that
// client's pump (with a write deadline), never the editor loop.
func (io *socketIO) writeEvent(line []byte) error {
	return io.writeRaw(line)
}

func (io *socketIO) pumpWriter() {
	defer close(io.done)
	defer io.closeNow()
	for {
		io.mu.Lock()
		for len(io.pending) == 0 && !io.closing && !io.closed {
			io.cond.Wait()
		}
		if io.closed {
			io.mu.Unlock()
			return
		}
		if len(io.pending) == 0 && io.closing {
			io.mu.Unlock()
			return
		}
		line := io.pending[0]
		io.pending = io.pending[1:]
		io.busy = true
		io.mu.Unlock()
		err := io.writeRaw(line)
		io.mu.Lock()
		io.busy = false
		io.cond.Broadcast()
		io.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (io *socketIO) shutdownGraceful() {
	io.mu.Lock()
	if !io.closed {
		io.closing = true
		io.cond.Broadcast()
	}
	io.mu.Unlock()
}

// isClosingOrClosed gates queued request jobs so a connection that failed auth
// (graceful shutdown pending) or overflowed/disconnected can never execute
// further pipelined requests against the shared context.
func (io *socketIO) isClosingOrClosed() bool {
	io.mu.Lock()
	defer io.mu.Unlock()
	return io.closing || io.closed
}

func (io *socketIO) closeNow() {
	io.closeOnce.Do(func() {
		io.mu.Lock()
		io.closed = true
		io.closing = true
		io.pending = nil
		io.cond.Broadcast()
		io.mu.Unlock()
		_ = io.conn.Close()
	})
}

func (io *socketIO) flush(timeout time.Duration) {
	done := make(chan struct{})
	expired := false
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-timer.C:
			io.mu.Lock()
			expired = true
			io.cond.Broadcast()
			io.mu.Unlock()
		case <-done:
		}
	}()
	io.mu.Lock()
	for (len(io.pending) > 0 || io.busy) && !io.closed && !io.closing && !expired {
		io.cond.Wait()
	}
	io.mu.Unlock()
	close(done)
}

/* ------------------------------------------------------------------------- */
/* Runtime dir / token / socket setup                                        */

func prepareRuntimeDir(arg string) (string, bool, error) {
	if arg == "" {
		base := "/tmp/opencode"
		if err := os.MkdirAll(base, 0700); err != nil {
			base = os.TempDir()
		}
		dir, err := os.MkdirTemp(base, "trich-ctx-")
		if err != nil {
			return "", false, err
		}
		if err := os.Chmod(dir, 0700); err != nil {
			_ = os.Remove(dir)
			return "", false, err
		}
		return dir, true, nil
	}
	dir := filepath.Clean(arg)
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return "", false, fmt.Errorf("runtime dir is not a directory: %s", dir)
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", false, err
		}
	} else {
		return "", false, err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "", false, err
	}
	if !fi.IsDir() {
		return "", false, fmt.Errorf("runtime dir is not a directory: %s", dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if int(st.Uid) != os.Geteuid() {
			return "", false, fmt.Errorf("runtime dir is not owned by current user: %s", dir)
		}
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return "", false, err
	}
	return dir, false, nil
}

func readTokenFile(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("token file is not a regular file: %s", path)
	}
	if fi.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("token file %s permissions must not allow group/other access (want 0600)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) > 4096 {
		return "", fmt.Errorf("token file %s is too large", path)
	}
	tok := strings.TrimSpace(string(data))
	if tok == "" {
		return "", fmt.Errorf("token file %s is empty", path)
	}
	if strings.ContainsAny(tok, "\r\n\x00") {
		return "", fmt.Errorf("token file %s contains an invalid token", path)
	}
	return tok, nil
}

func statDevIno(path string) (uint64, uint64, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, nil
	}
	return uint64(st.Dev), uint64(st.Ino), nil
}

func LoadOrCreateToken(runtimeDir, tokenFile, tokenEnv string) (token, path string, created bool, dev, ino uint64, err error) {
	if tokenFile != "" {
		tok, err := readTokenFile(tokenFile)
		if err != nil {
			return "", "", false, 0, 0, err
		}
		return tok, tokenFile, false, 0, 0, nil
	}
	if tokenEnv != "" {
		tok := strings.TrimSpace(os.Getenv(tokenEnv))
		if tok == "" {
			return "", "", false, 0, 0, fmt.Errorf("token env %s is empty or unset", tokenEnv)
		}
		if strings.ContainsAny(tok, "\r\n\x00") {
			return "", "", false, 0, 0, fmt.Errorf("token env %s contains an invalid token", tokenEnv)
		}
		return tok, "", false, 0, 0, nil
	}
	if runtimeDir == "" {
		return "", "", false, 0, 0, fmt.Errorf("cannot auto-generate token without runtime dir")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", false, 0, 0, err
	}
	tok := hex.EncodeToString(buf)
	path = filepath.Join(runtimeDir, "token")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", "", false, 0, 0, err
	}
	_, werr := f.WriteString(tok + "\n")
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(path)
		if werr != nil {
			return "", "", false, 0, 0, werr
		}
		return "", "", false, 0, 0, cerr
	}
	dev, ino, _ = statDevIno(path)
	return tok, path, true, dev, ino, nil
}

func createRuntimeTokenFile(runtimeDir, filename string) (token, path string, created bool, dev, ino uint64, err error) {
	if runtimeDir == "" {
		return "", "", false, 0, 0, fmt.Errorf("cannot auto-generate token without runtime dir")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", false, 0, 0, err
	}
	tok := hex.EncodeToString(buf)
	path = filepath.Join(runtimeDir, filename)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", "", false, 0, 0, err
	}
	_, werr := f.WriteString(tok + "\n")
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(path)
		if werr != nil {
			return "", "", false, 0, 0, werr
		}
		return "", "", false, 0, 0, cerr
	}
	dev, ino, _ = statDevIno(path)
	return tok, path, true, dev, ino, nil
}

func createUnixSocket(path string) (net.Listener, uint64, uint64, error) {
	path = filepath.Clean(path)
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, 0, 0, fmt.Errorf("refusing to remove non-socket path: %s", path)
		}
		probe, derr := net.DialTimeout("unix", path, 200*time.Millisecond)
		if derr == nil {
			_ = probe.Close()
			return nil, 0, 0, fmt.Errorf("socket already in use: %s", path)
		}
		lfi, lerr := os.Lstat(path)
		if lerr != nil || lfi.Mode()&os.ModeSocket == 0 {
			return nil, 0, 0, fmt.Errorf("socket path changed during stale cleanup: %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, 0, 0, fmt.Errorf("cannot remove stale socket %s: %v", path, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, 0, 0, err
	}
	// Bind/listen on a temporary path first, then publish it at the public
	// path with an atomic link once the socket is listening and has mode 0600.
	// The path therefore never exists in the bind-before-listen window where
	// a client waiting for the socket file could connect and get ECONNREFUSED.
	tmpPath := path + ".tmp." + strconv.Itoa(os.Getpid())
	if fi, terr := os.Lstat(tmpPath); terr == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, 0, 0, fmt.Errorf("refusing to remove non-socket path: %s", tmpPath)
		}
		if rerr := os.Remove(tmpPath); rerr != nil {
			return nil, 0, 0, rerr
		}
	} else if !os.IsNotExist(terr) {
		return nil, 0, 0, terr
	}
	oldMask := syscall.Umask(0077)
	ln, err := net.Listen("unix", tmpPath)
	syscall.Umask(oldMask)
	if err != nil {
		return nil, 0, 0, err
	}
	if ul, ok := ln.(*net.UnixListener); ok {
		// The listener is published under path; cleanup is owned by the
		// service via removeOwnedPath, not by Close unlinking tmpPath.
		ul.SetUnlinkOnClose(false)
	}
	cleanup := func() {
		_ = ln.Close()
		_ = os.Remove(tmpPath)
	}
	if err := os.Chmod(tmpPath, 0600); err != nil {
		cleanup()
		return nil, 0, 0, err
	}
	if fi, terr := os.Lstat(tmpPath); terr != nil || fi.Mode()&os.ModeSocket == 0 {
		cleanup()
		if terr == nil {
			terr = fmt.Errorf("socket did not appear as a socket: %s", path)
		}
		return nil, 0, 0, terr
	}
	if err := os.Link(tmpPath, path); err != nil {
		cleanup()
		if os.IsExist(err) {
			return nil, 0, 0, fmt.Errorf("socket already in use: %s", path)
		}
		return nil, 0, 0, err
	}
	if err := os.Remove(tmpPath); err != nil {
		_ = os.Remove(path)
		_ = ln.Close()
		return nil, 0, 0, err
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		_ = ln.Close()
		_ = os.Remove(path)
		if err == nil {
			err = fmt.Errorf("socket did not appear as a socket: %s", path)
		}
		return nil, 0, 0, err
	}
	dev, ino, _ := statDevIno(path)
	return ln, dev, ino, nil
}

func removeOwnedPath(path string, dev, ino uint64, wantSocket bool) {
	if path == "" || (dev == 0 && ino == 0) {
		return
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return
	}
	if wantSocket {
		if fi.Mode()&os.ModeSocket == 0 {
			return
		}
	} else if !fi.Mode().IsRegular() {
		return
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || uint64(st.Dev) != dev || uint64(st.Ino) != ino {
		return
	}
	_ = os.Remove(path)
}

/* ------------------------------------------------------------------------- */
/* Socket service server                                                        */

const (
	jobLine = iota
	jobDisconnect
)

type serviceJob struct {
	kind   int
	client *clientState
	line   string
}

type SocketServiceOptions struct {
	WorkArg             *string
	ContextID           string
	Role                string
	QueueBound          int
	RuntimeDirArg       string
	SocketArg           string
	TokenFileArg        string
	TokenEnv            string
	ResponseQueue       int
	OCOpts              OpenCodeAdapterOptions
	RestorePath         string
	NoRestore           bool
	ReattachDelayMs     int
	ReattachTimeoutMs   int
	DirWatchIntervalMs  *int
	FileWatchIntervalMs *int
	ProfileConfig       *ProfileConfig
	ProcOpts            ProcessesOptions
}

type socketReadyInfo struct {
	SocketPath string
	RuntimeDir string
	TokenPath  string
	ContextID  string
	Role       string
}

type socketLifecycleHook struct {
	onReady func(info socketReadyInfo) error
	onError func(stage, message string)
}

func hookSetupError(hook *socketLifecycleHook, stage, message string) {
	if hook != nil && hook.onError != nil {
		hook.onError(stage, message)
	}
}

func writeServicePidFile(dir string) (string, uint64, uint64, error) {
	path := filepath.Join(dir, "service.pid")
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return "", 0, 0, fmt.Errorf("service pid path is not a regular file: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return "", 0, 0, err
	}
	if err := os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())+"\n"), 0600); err != nil {
		return "", 0, 0, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = os.Remove(path)
		return "", 0, 0, err
	}
	dev, ino, _ := statDevIno(path)
	return path, dev, ino, nil
}

func ProtocolRunSocket(opts SocketServiceOptions) int {
	return runSocketService(opts, nil)
}

func runSocketService(opts SocketServiceOptions, hook *socketLifecycleHook) int {
	if !KnownRole(opts.Role) {
		msg := fmt.Sprintf("unsupported role %q (roles: read-only, edit, command)", opts.Role)
		hookSetupError(hook, "role", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	work, tempWork, err := workInit(opts.WorkArg)
	if err != nil {
		msg := fmt.Sprintf("cannot create temp workspace: %s", StrerrorLike(err))
		hookSetupError(hook, "work", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	defer workCleanup(work, tempWork)
	StageMark("work")

	runtimeDir, tempRuntime, err := prepareRuntimeDir(opts.RuntimeDirArg)
	if err != nil {
		msg := fmt.Sprintf("runtime dir: %s", StrerrorLike(err))
		hookSetupError(hook, "runtime_dir", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	defer func() {
		if tempRuntime {
			_ = os.Remove(runtimeDir)
		}
	}()
	StageMark("runtime_dir")

	token, tokenPath, tokenCreated, tokenDev, tokenIno, err := LoadOrCreateToken(runtimeDir, opts.TokenFileArg, opts.TokenEnv)
	if err != nil {
		msg := fmt.Sprintf("capability token: %s", StrerrorLike(err))
		hookSetupError(hook, "token", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	if tokenCreated {
		defer removeOwnedPath(tokenPath, tokenDev, tokenIno, false)
	}
	hostToken, hostTokenPath, hostTokenCreated, hostDev, hostIno, herr := createRuntimeTokenFile(runtimeDir, "host-token")
	if herr != nil {
		msg := fmt.Sprintf("host capability token: %s", StrerrorLike(herr))
		hookSetupError(hook, "token", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	if hostTokenCreated {
		defer removeOwnedPath(hostTokenPath, hostDev, hostIno, false)
	}
	StageMark("token")

	socketPath := opts.SocketArg
	if socketPath == "" {
		socketPath = filepath.Join(runtimeDir, "context.sock")
	}
	listener, sockDev, sockIno, err := createUnixSocket(socketPath)
	if err != nil {
		msg := fmt.Sprintf("socket %s: %s", socketPath, StrerrorLike(err))
		hookSetupError(hook, "socket", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	defer func() {
		_ = listener.Close()
		removeOwnedPath(socketPath, sockDev, sockIno, true)
	}()
	StageMark("socket")

	pidPath, pidDev, pidIno, err := writeServicePidFile(runtimeDir)
	if err != nil {
		msg := fmt.Sprintf("service pid: %s", StrerrorLike(err))
		hookSetupError(hook, "pid", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	defer removeOwnedPath(pidPath, pidDev, pidIno, false)

	respQueue := opts.ResponseQueue
	if respQueue < 1 {
		respQueue = DefaultResponseQueue
	}
	svc := newContextService(sliceNew(work), nil, opts.ContextID, opts.Role, opts.QueueBound)
	svc.symbolLoop = true
	svc.requireToken = true
	svc.authToken = token
	svc.stdio = &clientState{role: opts.Role, transport: "stdio", strictRole: true}
	svc.runtimeDir = runtimeDir
	svc.restorePath = opts.RestorePath
	svc.restoreSkipped = opts.NoRestore && opts.RestorePath != ""
	svc.reattachDelay = time.Duration(opts.ReattachDelayMs) * time.Millisecond
	svc.reattachTimeout = time.Duration(opts.ReattachTimeoutMs) * time.Millisecond
	svc.profileConfig = opts.ProfileConfig
	svc.hostToken = hostToken
	svc.applyProcessesOptions(opts.ProcOpts)
	if svc.procAttribRoot == "" && runtimeDir != "" {
		parent := filepath.Dir(runtimeDir)
		if parent != "/" && parent != "." && parent != runtimeDir {
			svc.procAttribRoot = parent
		}
	}
	svc.dirAsyncReady = true
	svc.dirWatchExclude = dirWatchExcludePaths(work, runtimeDir)
	if opts.DirWatchIntervalMs != nil {
		svc.dirWatchIntervalMs = *opts.DirWatchIntervalMs
	} else {
		svc.dirWatchIntervalMs = DefaultDirWatchIntervalMs
	}
	if opts.FileWatchIntervalMs != nil {
		svc.fileWatchIntervalMs = *opts.FileWatchIntervalMs
	} else {
		svc.fileWatchIntervalMs = DefaultFileWatchIntervalMs
	}
	defer svc.closeAsync()
	if opts.RestorePath != "" && opts.NoRestore {
		fmt.Fprintf(os.Stderr, "trich-slice: restore: skipped restore load (--no-restore)\n")
	} else if opts.RestorePath != "" {
		if _, err := svc.loadRestoreIfExists(opts.RestorePath); err != nil {
			msg := fmt.Sprintf("restore: %s", StrerrorLike(err))
			hookSetupError(hook, "restore", msg)
			fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
			return 2
		}
		svc.logRestoreSalvage(os.Stderr)
	}
	StageMark("restore_loaded")
	if err := svc.ensureStartupDirView(work); err != nil {
		msg := fmt.Sprintf("startup directory: %s", StrerrorLike(err))
		hookSetupError(hook, "startup_dir", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	StageMark("startup_dir")
	if err := svc.configureAdapter(opts.OCOpts); err != nil {
		msg := fmt.Sprintf("opencode adapter: %s", StrerrorLike(err))
		hookSetupError(hook, "adapter", msg)
		fmt.Fprintf(os.Stderr, "trich-slice: %s\n", msg)
		return 2
	}
	StageMark("adapter")
	svc.startNetworkWatch()
	StageMark("network")
	svc.configureContainers(opts.OCOpts)
	defer svc.closeAdapters()
	StageMark("containers")
	svc.initDirWatchSignatures()
	StageMark("dirwatch")

	jobs := make(chan serviceJob, 128)
	done := make(chan struct{})
	acceptCh := make(chan net.Conn, 8)
	clients := make(map[*clientState]*socketIO)
	svc.statusExtra = func() map[string]any {
		return map[string]any{
			"clients":  len(clients),
			"max_role": svc.role,
			"socket":   socketPath,
		}
	}
	adapterName := svc.primaryAdapterName()
	StageMark("ready")
	fmt.Fprintf(os.Stderr, "trich-slice: info socket=%s runtime_dir=%s token_file=%s context=%s role=%s adapter=%s\n",
		socketPath, runtimeDir, tokenPath, svc.contextID, svc.role, adapterName)
	if hook != nil && hook.onReady != nil {
		if err := hook.onReady(socketReadyInfo{
			SocketPath: socketPath,
			RuntimeDir: runtimeDir,
			TokenPath:  tokenPath,
			ContextID:  svc.contextID,
			Role:       svc.role,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "trich-slice: activate: %s\n", StrerrorLike(err))
			return 2
		}
	}

	go func() {
		defer close(acceptCh)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			select {
			case acceptCh <- conn:
			case <-done:
				_ = conn.Close()
				return
			}
		}
	}()

	var readerWG sync.WaitGroup
	startReader := func(c *clientState, conn net.Conn) {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			reader := bufio.NewReader(conn)
			for {
				line, readErr := reader.ReadString('\n')
				if len(line) > 0 {
					for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
						line = line[:len(line)-1]
					}
					select {
					case jobs <- serviceJob{kind: jobLine, client: c, line: line}:
					case <-done:
						return
					}
				}
				if readErr != nil {
					select {
					case jobs <- serviceJob{kind: jobDisconnect, client: c}:
					case <-done:
					}
					return
				}
			}
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)

	watch := startDirWatchTicker(svc.dirWatchIntervalMs)
	defer watch.stop()
	fileWatch := startFileWatchTicker(svc.fileWatchIntervalMs)
	defer fileWatch.stop()

loop:
	for {
		select {
		case conn, ok := <-acceptCh:
			if !ok {
				acceptCh = nil
				continue
			}
			sio := newSocketIO(conn, respQueue)
			c := &clientState{ioc: sio, sock: sio, transport: "socket", strictRole: false}
			clients[c] = sio
			startReader(c, conn)
		case job := <-jobs:
			if job.kind == jobLine {
				if job.client.sock != nil && job.client.sock.isClosingOrClosed() {
					continue
				}
				svc.handleLineFor(job.client, job.line)
				if job.client.closeAfter && job.client.sock != nil {
					job.client.closeAfter = false
					job.client.sock.shutdownGraceful()
				}
				if svc.quitRequested {
					if job.client.sock != nil {
						job.client.sock.flush(500 * time.Millisecond)
					}
					break loop
				}
			} else {
				if _, exists := clients[job.client]; exists {
					delete(clients, job.client)
					svc.removeClientSubscribers(job.client)
					if job.client.sock != nil {
						job.client.sock.closeNow()
					}
				}
			}
		case <-svc.procNotifyCh():
			svc.handleProcessesPending()
		case <-svc.extEventCh():
			svc.handleExternalEventBatchNonBlocking()
		case <-svc.extPublishTimerCh():
			svc.flushExternalPublish()
		case cev := <-svc.containerEvents:
			svc.handleContainerEvent(cev)
		case fp := <-svc.netEvents:
			svc.handleNetworkChanged(fp)
		case sev := <-svc.shellEvents:
			svc.handleShellEvent(sev)
		case sev := <-svc.searchEvents:
			svc.handleSearchEvent(sev)
		case mev := <-svc.manEvents:
			svc.handleManEvent(mev)
		case vev := <-svc.vcEvents:
			svc.handleVCEvent(vev)
		case dev := <-svc.dockerEvents:
			svc.handleDockerEvent(dev)
		case sev := <-svc.symbolEvents:
			svc.handleSymbolEvent(sev)
		case <-watch.channel():
			svc.scanDirWatcher()
		case <-fileWatch.channel():
			svc.scanFileWatcher()
			svc.scanMarkdownWatch()
		case res := <-svc.dirWatchWorker.resCh:
			svc.handleDirWatchResult(res)
		case res := <-svc.dirReadResultCh():
			svc.handleDirReadResult(res)
		case res := <-svc.dirWatchRefreshResultCh():
			svc.handleDirWatchRefreshResult(res)
		case <-sigCh:
			break loop
		}
	}

	close(done)
	_ = listener.Close()
	// The accept goroutine closes acceptCh after it exits; drain any accepted
	// connections it raced to enqueue so none leak their socket fd.
	for conn := range acceptCh {
		_ = conn.Close()
	}
	for c, sio := range clients {
		svc.removeClientSubscribers(c)
		sio.closeNow()
	}
	svc.closeAsync()
	svc.stopSubscribers()
	svc.waitSubscribers()
	readerWG.Wait()
	return 0
}
