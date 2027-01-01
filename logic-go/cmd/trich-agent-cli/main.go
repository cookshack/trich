// trich-agent-cli is the Go-native socket-mode agent client used by the host
// test harness. It speaks the trich-context JSONL protocol with the same
// command-script semantics as agent-cli/agent-cli.mjs for the subset the host
// tests use (hello cache, raw, semantic ops, mutations with base_seq, quit,
// lifecycle, restore-save). Node remains for the full agent-cli dev/oracle
// scripts; this binary removes Node startup from host tests.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = `usage: trich-agent-cli --socket PATH --token-file PATH [options] [script.jsonl | -]

Go-native socket-mode agent client for the trich-context protocol (host test
harness subset; see agent-cli/agent-cli.mjs for the full reference CLI).

options:
  --socket PATH           connect to an existing Unix socket (required unless --runtime)
  --runtime DIR           resolve DIR/context.sock + DIR/token (owned runtime dir)
  --token-file PATH       capability token file (0600)
  --token-env VAR         read capability token from environment variable VAR
  --session ID            audit session id; actor defaults to agent:<ID>
  --actor VALUE           explicit audit actor
  --source VALUE          audit source (default: agent)
  --role ROLE             hello role: read-only | edit | command (default edit)
  --timeout MS            request timeout milliseconds (default 30000)
  --help                  print this help
`

// (No --work flag here: the host test shim translates legacy --work to cwd.)

type cliOpts struct {
	socket    string
	runtime   string
	tokenFile string
	tokenEnv  string
	session   string
	actor     string
	source    string
	role      string
	timeoutMS int
	script    string
	help      bool
}

type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func takeValue(argv []string, i int, arg string) (string, int, error) {
	if eq := strings.IndexByte(arg, '='); eq >= 0 {
		return arg[eq+1:], i, nil
	}
	if i+1 >= len(argv) {
		return "", i, &usageError{"missing value for " + arg}
	}
	return argv[i+1], i + 1, nil
}

func parseArgs(argv []string) (*cliOpts, error) {
	o := &cliOpts{
		source:    envOr("TRICH_AGENT_SOURCE", "agent"),
		actor:     os.Getenv("TRICH_AGENT_ACTOR"),
		session:   os.Getenv("TRICH_AGENT_SESSION"),
		socket:    os.Getenv("TRICH_AGENT_SOCKET"),
		runtime:   os.Getenv("TRICH_AGENT_RUNTIME"),
		tokenFile: os.Getenv("TRICH_AGENT_TOKEN_FILE"),
		tokenEnv:  os.Getenv("TRICH_AGENT_TOKEN_ENV"),
		timeoutMS: 30000,
	}
	if o.source == "" {
		o.source = "agent"
	}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		name := arg
		if strings.HasPrefix(arg, "--") {
			if eq := strings.IndexByte(arg, '='); eq >= 0 {
				name = arg[:eq]
			}
		}
		switch name {
		case "--help", "-h":
			o.help = true
		case "--socket":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.socket, i = v, ni
		case "--runtime":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.runtime, i = v, ni
		case "--token-file":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.tokenFile, i = v, ni
		case "--token-env":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.tokenEnv, i = v, ni
		case "--session":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.session, i = v, ni
		case "--actor":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.actor, i = v, ni
		case "--source":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.source, i = v, ni
		case "--role":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			o.role, i = v, ni
		case "--timeout":
			v, ni, err := takeValue(argv, i, arg)
			if err != nil {
				return nil, err
			}
			n, perr := strconv.Atoi(v)
			if perr != nil || n < 1 {
				return nil, &usageError{"--timeout must be an integer >= 1"}
			}
			o.timeoutMS, i = n, ni
		default:
			if strings.HasPrefix(arg, "-") && arg != "-" {
				return nil, &usageError{"unknown option: " + arg}
			}
			if o.script != "" {
				return nil, &usageError{"unexpected argument: " + arg}
			}
			o.script = arg
		}
	}
	if o.help {
		return o, nil
	}
	if o.script == "" {
		o.script = "-"
	}
	if o.session != "" && o.actor == "" {
		o.actor = "agent:" + o.session
	}
	if o.actor == "" {
		o.actor = "agent:cli"
	}
	if o.runtime != "" {
		if err := resolveRuntime(o); err != nil {
			return nil, err
		}
	}
	if o.socket == "" {
		return nil, &usageError{"--socket or --runtime is required"}
	}
	return o, nil
}

func resolveRuntime(o *cliOpts) error {
	runtime := o.runtime
	fi, err := os.Lstat(runtime)
	if err != nil {
		return &usageError{"runtime directory not found: " + runtime}
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return &usageError{"runtime path is not a directory: " + runtime}
	}
	if uid, ok := fileOwnerUID(fi); ok && uid != os.Geteuid() {
		return &usageError{"runtime directory is not owned by current user: " + runtime}
	}
	sockPath := runtime + "/context.sock"
	sfi, err := os.Lstat(sockPath)
	if err != nil {
		return &usageError{"runtime socket not found: " + sockPath}
	}
	if sfi.Mode()&os.ModeSymlink != 0 || sfi.Mode()&os.ModeSocket == 0 {
		return &usageError{"runtime socket is not a Unix socket: " + sockPath}
	}
	if uid, ok := fileOwnerUID(sfi); ok && uid != os.Geteuid() {
		return &usageError{"runtime socket is not owned by current user: " + sockPath}
	}
	tokenPath := runtime + "/token"
	tfi, err := os.Lstat(tokenPath)
	if err != nil {
		return &usageError{"runtime token file not found: " + tokenPath}
	}
	if tfi.Mode()&os.ModeSymlink != 0 || !tfi.Mode().IsRegular() {
		return &usageError{"runtime token file is not a regular file: " + tokenPath}
	}
	if uid, ok := fileOwnerUID(tfi); ok && uid != os.Geteuid() {
		return &usageError{"runtime token file is not owned by current user: " + tokenPath}
	}
	o.socket = sockPath
	o.tokenFile = tokenPath
	return nil
}

func fileOwnerUID(fi os.FileInfo) (int, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func resolveToken(o *cliOpts) (string, error) {
	if o.tokenFile != "" {
		b, err := os.ReadFile(o.tokenFile)
		if err != nil {
			return "", &usageError{"cannot read token file: " + err.Error()}
		}
		tok := strings.TrimSpace(string(b))
		if tok == "" {
			return "", &usageError{"token file is empty"}
		}
		return tok, nil
	}
	if o.tokenEnv != "" {
		tok := strings.TrimSpace(os.Getenv(o.tokenEnv))
		if tok == "" {
			return "", &usageError{"token environment variable is unset or empty: " + o.tokenEnv}
		}
		return tok, nil
	}
	if tok := strings.TrimSpace(os.Getenv("TRICH_AGENT_TOKEN")); tok != "" {
		return tok, nil
	}
	return "", &usageError{"socket mode needs --token-file, --token-env, or TRICH_AGENT_TOKEN"}
}

type response struct {
	raw    []byte
	id     any
	ok     bool
	hasOK  bool
	seq    int64
	hasSeq bool
	fields map[string]any
}

type session struct {
	conn    net.Conn
	reader  *bufio.Reader
	source  string
	actor   string
	counter int
	timeout time.Duration
	lines   chan []byte
	readErr chan error
}

func dialSession(o *cliOpts, token string) (*session, error) {
	conn, err := net.Dial("unix", o.socket)
	if err != nil {
		return nil, err
	}
	s := &session{
		conn: conn, reader: bufio.NewReader(conn), source: o.source, actor: o.actor,
		timeout: time.Duration(o.timeoutMS) * time.Millisecond,
		lines:   make(chan []byte, 64), readErr: make(chan error, 1),
	}
	go func() {
		defer close(s.lines)
		for {
			line, err := s.reader.ReadBytes('\n')
			if len(line) > 0 {
				trimmed := bytes.TrimRight(line, "\r\n")
				if len(bytes.TrimSpace(trimmed)) > 0 {
					cp := make([]byte, len(trimmed))
					copy(cp, trimmed)
					s.lines <- cp
				}
			}
			if err != nil {
				s.readErr <- err
				return
			}
		}
	}()
	return s, nil
}

func decodeObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	return obj, nil
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimRight(b.Bytes(), "\n")
}

func (s *session) request(req map[string]any) (*response, error) {
	payload := map[string]any{}
	for k, v := range req {
		payload[k] = v
	}
	if _, ok := payload["v"]; !ok {
		payload["v"] = json.Number("1")
	}
	if _, ok := payload["id"]; !ok || payload["id"] == nil {
		s.counter++
		payload["id"] = fmt.Sprintf("c%d", s.counter)
	}
	if _, ok := payload["source"]; !ok {
		payload["source"] = s.source
	}
	if _, ok := payload["actor"]; !ok {
		payload["actor"] = s.actor
	}
	idKey, _ := json.Marshal(payload["id"])
	line := append(marshal(payload), '\n')
	if _, err := s.conn.Write(line); err != nil {
		return nil, err
	}
	deadline := time.NewTimer(s.timeout)
	defer deadline.Stop()
	for {
		select {
		case raw, ok := <-s.lines:
			if !ok {
				err := <-s.readErr
				if err == io.EOF {
					return nil, errors.New("service socket closed before response")
				}
				return nil, err
			}
			obj, err := decodeObject(raw)
			if err != nil {
				return nil, fmt.Errorf("non-JSON service line: %s", truncate(string(raw), 200))
			}
			if t, _ := obj["type"].(string); t != "response" {
				continue
			}
			rid, _ := json.Marshal(obj["id"])
			if !bytes.Equal(rid, idKey) && !(obj["id"] == nil && len(idKey) == 0) {
				// Responses to other ids (only possible if ids collide); keep waiting.
				if !(obj["id"] == nil) {
					continue
				}
			}
			res := &response{raw: raw, id: obj["id"], fields: obj}
			if okv, has := obj["ok"].(bool); has {
				res.ok, res.hasOK = okv, true
			}
			if seq, ok := numberInt64(obj["seq"]); ok {
				res.seq, res.hasSeq = seq, true
			}
			return res, nil
		case <-deadline.C:
			return nil, fmt.Errorf("timeout waiting for response id=%s after %dms", string(idKey), s.timeout.Milliseconds())
		}
	}
}

func numberInt64(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	if i, err := n.Int64(); err == nil {
		return i, true
	}
	f, err := n.Float64()
	if err != nil {
		return 0, false
	}
	return int64(f), true
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func main() {
	o, err := parseArgs(os.Args[1:])
	if err != nil {
		if ue, ok := err.(*usageError); ok {
			fmt.Fprintf(os.Stderr, "agent-cli: %s\n\n%s\n", ue.msg, usage)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "agent-cli:", err)
		os.Exit(2)
	}
	if o.help {
		fmt.Print(usage)
		return
	}
	token, err := resolveToken(o)
	if err != nil {
		if ue, ok := err.(*usageError); ok {
			fmt.Fprintf(os.Stderr, "agent-cli: %s\n\n%s\n", ue.msg, usage)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "agent-cli:", err)
		os.Exit(2)
	}
	sess, err := dialSession(o, token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent-cli: cannot start service: %v\n", err)
		os.Exit(2)
	}
	defer sess.conn.Close()

	writeJSONRaw := func(raw []byte) {
		b := append(append([]byte{}, raw...), '\n')
		_, _ = os.Stdout.Write(b)
	}
	writeJSON := func(v any) { fmt.Println(string(marshal(v))) }
	cliError := func(lastSeq int64, id any, code, msg string) map[string]any {
		return map[string]any{
			"v": json.Number("1"), "type": "cli_error",
			"id": id, "ok": false, "code": code, "error": msg,
			"seq": json.Number(strconv.FormatInt(lastSeq, 10)),
		}
	}

	helloReq := map[string]any{
		"id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": json.Number("1"),
		"capabilities":     []any{"processes"},
		"token":            token,
		"role":             "edit",
	}
	if o.role != "" {
		helloReq["role"] = o.role
	}
	helloRes, herr := sess.request(helloReq)
	if herr != nil {
		writeJSON(cliError(0, nil, "cli_transport", herr.Error()))
		fmt.Fprintf(os.Stderr, "agent-cli: hello failed: %v\n", herr)
		os.Exit(2)
	}
	if !helloRes.ok {
		errMsg := "unknown error"
		if v, ok := helloRes.fields["error"].(string); ok && v != "" {
			errMsg = v
		} else if v, ok := helloRes.fields["code"].(string); ok && v != "" {
			errMsg = v
		}
		fmt.Fprintf(os.Stderr, "agent-cli: hello failed: %s\n", errMsg)
		os.Exit(2)
	}
	helloRaw := append([]byte{}, helloRes.raw...)
	lastSeq := helloRes.seq
	var hadServiceError, hadCLIError, hadTransportError bool
	hed := false
	stop := false

	markResponse := func(res *response) {
		if res == nil {
			return
		}
		if res.ok && res.hasSeq && res.seq >= 0 {
			lastSeq = res.seq
		}
		if res.hasOK && !res.ok {
			hadServiceError = true
		}
	}
	baseSeqFor := func(cmd map[string]any) int64 {
		if v, ok := cmd["base_seq"]; ok && v != nil {
			if n, ok := numberInt64(v); ok {
				return n
			}
		}
		return lastSeq
	}
	readScript := func() (io.Reader, func(), error) {
		if o.script == "-" {
			return os.Stdin, func() {}, nil
		}
		f, err := os.Open(o.script)
		if err != nil {
			return nil, nil, err
		}
		return f, func() { _ = f.Close() }, nil
	}
	reader, cleanup, err := readScript()
	if err != nil {
		writeJSON(cliError(0, nil, "cli_transport", err.Error()))
		os.Exit(5)
	}
	defer cleanup()

	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		if stop {
			break
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var cmdAny any
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if derr := dec.Decode(&cmdAny); derr != nil {
			writeJSON(cliError(lastSeq, nil, "cli_invalid_json", "invalid JSON command line: "+derr.Error()))
			continue
		}
		cmd, ok := cmdAny.(map[string]any)
		if !ok {
			writeJSON(cliError(lastSeq, nil, "cli_invalid_command", "command must be a JSON object"))
			continue
		}
		op, _ := cmd["op"].(string)
		if op == "" {
			writeJSON(cliError(lastSeq, nil, "cli_invalid_command", "command needs a string op"))
			continue
		}
		var cmdID any
		if v, exists := cmd["id"]; exists {
			cmdID = v
		}
		failCLI := func(code, msg string) {
			hadCLIError = true
			writeJSON(cliError(lastSeq, cmdID, code, msg))
		}
		send := func(req map[string]any) *response {
			if _, exists := req["id"]; !exists && cmdID != nil {
				req["id"] = cmdID
			}
			res, rerr := sess.request(req)
			if rerr != nil {
				hadTransportError = true
				writeJSON(cliError(lastSeq, cmdID, "cli_transport", rerr.Error()))
				return nil
			}
			writeJSONRaw(res.raw)
			markResponse(res)
			return res
		}
		sendNoBase := func(req map[string]any) *response { return send(req) }

		switch op {
		case "hello":
			writeJSONRaw(helloRaw)
		case "view", "seq":
			sendNoBase(map[string]any{"op": "view"})
		case "state":
			sendNoBase(map[string]any{"op": "state"})
		case "open":
			path, ok := cmd["path"].(string)
			if !ok {
				failCLI("cli_invalid_command", "open needs a string path")
				continue
			}
			send(map[string]any{"op": "open", "path": path, "base_seq": json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))})
		case "type":
			text, ok := cmd["text"].(string)
			if !ok {
				failCLI("cli_invalid_command", "type needs a string text")
				continue
			}
			res := send(map[string]any{"op": "apply", "event": []any{"type", text},
				"base_seq": json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))})
			_ = res
		case "key":
			keys, ok := cmd["keys"].(string)
			if !ok {
				failCLI("cli_invalid_command", "key needs a string keys")
				continue
			}
			send(map[string]any{"op": "apply", "event": []any{"key", keys},
				"base_seq": json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))})
		case "save":
			req := map[string]any{"op": "save", "base_seq": json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))}
			if p, exists := cmd["path"]; exists {
				req["path"] = p
			}
			send(req)
		case "raw":
			reqObj, ok := cmd["request"].(map[string]any)
			if !ok {
				failCLI("cli_invalid_command", "raw needs a request object")
				continue
			}
			req := map[string]any{}
			for k, v := range reqObj {
				req[k] = v
			}
			if _, exists := req["id"]; !exists && cmdID != nil {
				req["id"] = cmdID
			}
			res, rerr := sess.request(req)
			if rerr != nil {
				hadTransportError = true
				writeJSON(cliError(lastSeq, cmdID, "cli_transport", rerr.Error()))
				break
			}
			writeJSONRaw(res.raw)
			if res.hasOK && !res.ok {
				hadServiceError = true
			}
			if tr, _ := cmd["track"].(bool); tr && res.ok && res.hasSeq {
				lastSeq = res.seq
			}
		case "quit":
			res := send(map[string]any{"op": "apply", "event": []any{"command", "quit"},
				"base_seq": json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))})
			if res != nil && res.ok {
				stop = true
			}
		case "lifecycle":
			req := map[string]any{"op": "lifecycle"}
			if a, exists := cmd["action"]; exists {
				req["action"] = a
			}
			res := send(req)
			if res != nil && res.ok {
				if a, _ := cmd["action"].(string); a == "quit" {
					stop = true
				}
			}
		case "restore-save":
			sendNoBase(map[string]any{"op": "restore-save"})
		default:
			// Pass-through semantic command: copy fields (except agent-cli
			// control fields), add base_seq for mutating/ordinary ops and omit
			// it for documented read-only ops.
			req := map[string]any{"op": op}
			for k, v := range cmd {
				if k == "op" || k == "id" || k == "base_seq" || k == "track" {
					continue
				}
				req[k] = v
			}
			noBase := false
			switch op {
			case "symbol-at-point", "symbol-cancel", "workspace-search",
				"workspace-search-cancel", "man", "man-cancel", "code-mounts",
				"subscribe", "processes":
				noBase = true
			case "code-config":
				if a, _ := cmd["action"].(string); a != "agent" && a != "model" {
					noBase = true
				}
			}
			if !noBase {
				if _, exists := req["base_seq"]; !exists {
					req["base_seq"] = json.Number(strconv.FormatInt(baseSeqFor(cmd), 10))
				}
			}
			res := send(req)
			if res != nil && !hed {
				hed = true
			}
		}
	}
	if serr := sc.Err(); serr != nil && !stop {
		hadTransportError = true
		writeJSON(cliError(lastSeq, nil, "cli_transport", serr.Error()))
	}
	_ = sess.conn.Close()
	code := 0
	if hadTransportError {
		code = 5
	} else if hadCLIError {
		code = 4
	} else if hadServiceError {
		code = 3
	}
	os.Exit(code)
}
