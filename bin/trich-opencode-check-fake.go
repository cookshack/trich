// Test-only fake docker/podman runtime and fake opencode HTTP server helper
// for bin/trich-opencode-check.sh. Compiled on demand into the test temp dir
// so the suite avoids paying Node startup for every simulated runtime call.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const fakeServerArg = "__fake_server__"

func fail(msg string, code int) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(code)
}

func compactJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fail(err.Error(), 1)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func writePrettyJSON(file string, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fail(err.Error(), 1)
	}
	tmp := file + "." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, buf.Bytes(), 0600); err != nil {
		fail(err.Error(), 1)
	}
	if err := os.Rename(tmp, file); err != nil {
		fail(err.Error(), 1)
	}
}

func appendJSONLine(file string, v any) {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fail(err.Error(), 1)
	}
	defer f.Close()
	line := append(compactJSON(v), '\n')
	if _, err := f.Write(line); err != nil {
		fail(err.Error(), 1)
	}
}

func readJSON(file string, fallback any) any {
	data, err := os.ReadFile(file)
	if err != nil {
		return fallback
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return fallback
	}
	return v
}

func readStringList(file string) []string {
	v := readJSON(file, nil)
	arr, ok := v.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func argAtOrUndef(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return "undefined"
}

func stringValue(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func boolValue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func numberValue(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func numberString(v any) string {
	n, ok := numberValue(v)
	if !ok {
		return "undefined"
	}
	if n == math.Trunc(n) && !math.IsInf(n, 0) {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'g', -1, 64)
}

func pidFromValue(v any) int {
	n, ok := numberValue(v)
	if !ok {
		if s, ok := v.(string); ok {
			p, err := strconv.Atoi(s)
			if err == nil {
				return p
			}
		}
		return 0
	}
	return int(n)
}

func killPid(v any) {
	pid := pidFromValue(v)
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
}

func envWith(overrides map[string]string) []string {
	out := make([]string, 0, len(os.Environ())+len(overrides))
	for _, item := range os.Environ() {
		key := item
		if idx := strings.IndexByte(item, '='); idx >= 0 {
			key = item[:idx]
		}
		if _, replaced := overrides[key]; !replaced {
			out = append(out, item)
		}
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	return out
}

func runRuntime(kind string, args []string) {
	state := os.Getenv("FAKE_RUNTIME_STATE_DIR")
	if state == "" {
		state = "/tmp/trich-opencode-fake-state"
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		fail(err.Error(), 1)
	}
	callsFile := filepath.Join(state, "calls.jsonl")
	containersFile := filepath.Join(state, "containers.json")
	imagesFile := filepath.Join(state, "images.json")

	type callEntry struct {
		Kind string   `json:"kind"`
		Argv []string `json:"argv"`
	}
	argv := append([]string{}, args...)
	appendJSONLine(callsFile, callEntry{Kind: kind, Argv: argv})
	if len(args) == 0 {
		return
	}
	containers := func() map[string]any {
		v := readJSON(containersFile, map[string]any{})
		if m, ok := v.(map[string]any); ok {
			return m
		}
		return map[string]any{}
	}
	writeContainers := func(c map[string]any) {
		writePrettyJSON(containersFile, c)
	}

	cmd := args[0]
	if cmd == "image" && len(args) > 1 && args[1] == "inspect" {
		image := argAtOrUndef(args, 2)
		imgs := readStringList(imagesFile)
		for _, existing := range imgs {
			if existing == image {
				type inspectEntry struct {
					RepoTags []string `json:"RepoTags"`
				}
				fmt.Printf("%s\n", compactJSON([]inspectEntry{{RepoTags: []string{image}}}))
				return
			}
		}
		fail("Error: No such image: "+image, 1)
	}
	if cmd == "build" {
		if os.Getenv("FAKE_BUILD_FAIL") == "1" {
			fail("simulated image build failure", 42)
		}
		var tag, context string
		hasTag, hasContext := false, false
		for i := 1; i < len(args); i++ {
			if args[i] == "-t" && i+1 < len(args) {
				i++
				tag = args[i]
				hasTag = true
				continue
			}
			if strings.HasPrefix(args[i], "-") {
				continue
			}
			context = args[i]
			hasContext = true
		}
		if !hasTag || !hasContext {
			fail("fake build: missing -t or context", 2)
		}
		imgs := readStringList(imagesFile)
		found := false
		for _, existing := range imgs {
			if existing == tag {
				found = true
				break
			}
		}
		if !found {
			imgs = append(imgs, tag)
		}
		writePrettyJSON(imagesFile, imgs)
		fmt.Printf("fake build %s from %s\n", tag, context)
		return
	}
	if cmd == "run" {
		type runOpts struct {
			labels     map[string]string
			volumes    []string
			envSpec    []string
			entrypoint *string
			init       bool
			rm         bool
			name       string
			publish    string
			image      string
			cmd        []string
			hasName    bool
			hasPublish bool
			hasImage   bool
			hasEntrypt bool
			memory     string
			memorySwap string
			pidsLimit  string
			hasMemory  bool
			hasMemSwap bool
			hasPidsLim bool
		}
		opts := runOpts{
			labels:  map[string]string{},
			volumes: []string{},
			envSpec: []string{},
			cmd:     []string{},
		}
		i := 1
		for ; i < len(args); i++ {
			a := args[i]
			if a == "-d" || a == "--detach" {
				continue
			}
			if a == "--rm" {
				opts.rm = true
				continue
			}
			if a == "--name" {
				i++
				opts.name = argAt(args, i)
				opts.hasName = true
				continue
			}
			if a == "-p" || a == "--publish" {
				i++
				opts.publish = argAt(args, i)
				opts.hasPublish = true
				continue
			}
			if a == "--label" {
				i++
				kv := argAt(args, i)
				if idx := strings.IndexByte(kv, '='); idx < 0 {
					opts.labels[kv] = ""
				} else {
					opts.labels[kv[:idx]] = kv[idx+1:]
				}
				continue
			}
			if a == "-v" || a == "--volume" {
				i++
				opts.volumes = append(opts.volumes, argAt(args, i))
				continue
			}
			if a == "-e" || a == "--env" {
				i++
				opts.envSpec = append(opts.envSpec, argAt(args, i))
				continue
			}
			if a == "--init" {
				opts.init = true
				continue
			}
			if a == "--entrypoint" {
				i++
				val := argAt(args, i)
				opts.entrypoint = &val
				opts.hasEntrypt = true
				continue
			}
			if a == "--memory" || a == "--memory-swap" || a == "--pids-limit" {
				i++
				val := argAt(args, i)
				if a == "--memory" {
					opts.memory = val
					opts.hasMemory = true
				} else if a == "--memory-swap" {
					opts.memorySwap = val
					opts.hasMemSwap = true
				} else {
					opts.pidsLimit = val
					opts.hasPidsLim = true
				}
				continue
			}
			if strings.HasPrefix(a, "-") {
				fail("fake run: unsupported option "+a, 2)
			}
			opts.image = a
			opts.hasImage = true
			opts.cmd = append([]string{}, args[i+1:]...)
			break
		}
		if opts.name == "" || opts.image == "" || opts.publish == "" {
			fail("fake run: missing name/image/publish", 2)
		}
		cs := containers()
		if _, exists := cs[opts.name]; exists {
			fail(`Error response from daemon: Conflict. The container name "/`+opts.name+`" is already in use`, 125)
		}
		env := map[string]string{}
		for _, spec := range opts.envSpec {
			if idx := strings.IndexByte(spec, '='); idx >= 0 {
				env[spec[:idx]] = spec[idx+1:]
			} else if val, ok := os.LookupEnv(spec); ok {
				env[spec] = val
			} else {
				env[spec] = ""
			}
		}
		parts := strings.Split(opts.publish, ":")
		hostPort := 0
		if len(parts) == 3 && parts[1] != "" {
			n, err := strconv.ParseFloat(parts[1], 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) {
				fail("fake run: bad publish "+opts.publish, 2)
			}
			hostPort = int(n)
		}
		if hostPort < 0 {
			fail("fake run: bad publish "+opts.publish, 2)
		}
		readyFile := filepath.Join(state, "server-"+opts.name+".ready")
		_ = os.Remove(readyFile)
		exe, err := os.Executable()
		if err != nil {
			fail(err.Error(), 1)
		}
		child := exec.Command(exe, fakeServerArg)
		child.Env = envWith(map[string]string{
			"FAKE_SERVER_STATE":    state,
			"FAKE_SERVER_NAME":     opts.name,
			"FAKE_SERVER_PORT":     strconv.Itoa(hostPort),
			"FAKE_SERVER_PASSWORD": env["OPENCODE_PASSWORD"],
		})
		child.Stdin = nil
		child.Stdout = nil
		child.Stderr = nil
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := child.Start(); err != nil {
			fail(err.Error(), 1)
		}
		exited := make(chan struct{})
		go func() {
			_ = child.Wait()
			close(exited)
		}()
		type readyInfo struct {
			Pid  int `json:"pid"`
			Port int `json:"port"`
		}
		var ready readyInfo
		readyOK := false
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(readyFile); err == nil {
				var parsed readyInfo
				if json.Unmarshal(data, &parsed) == nil {
					ready = parsed
					readyOK = true
					break
				}
			}
			select {
			case <-exited:
				fail("fake server exited before ready", 125)
			default:
			}
			time.Sleep(2 * time.Millisecond)
		}
		if !readyOK {
			fail("fake server did not become ready", 125)
		}
		extraLog := os.Getenv("FAKE_LOG_SECRET")
		logs := "fake-opencode listening\nsecret-check:" + env["OPENCODE_PASSWORD"] + "\n"
		if extraLog != "" {
			logs += "custom-secret-check:" + extraLog + "\n"
		}
		type containerRecord struct {
			Name       string            `json:"name"`
			Status     string            `json:"status"`
			Pid        int               `json:"pid"`
			Port       int               `json:"port"`
			Labels     map[string]string `json:"labels"`
			Volumes    []string          `json:"volumes"`
			Argv       []string          `json:"argv"`
			Env        map[string]string `json:"env"`
			Image      string            `json:"image"`
			Cmd        []string          `json:"cmd"`
			Entrypoint *string           `json:"entrypoint"`
			Init       bool              `json:"init"`
			Publish    string            `json:"publish"`
			Rm         bool              `json:"rm"`
			Logs       string            `json:"logs"`
			Kind       string            `json:"kind"`
		}
		rec := containerRecord{
			Name:       opts.name,
			Status:     "running",
			Pid:        ready.Pid,
			Port:       ready.Port,
			Labels:     opts.labels,
			Volumes:    opts.volumes,
			Argv:       append([]string{}, args...),
			Env:        env,
			Image:      opts.image,
			Cmd:        opts.cmd,
			Entrypoint: opts.entrypoint,
			Init:       opts.init,
			Publish:    opts.publish,
			Rm:         opts.rm,
			Logs:       logs,
			Kind:       kind,
		}
		cs[opts.name] = rec
		writeContainers(cs)
		sum := sha256.Sum256([]byte(opts.name))
		fmt.Printf("%s\n", hex.EncodeToString(sum[:])[:12])
		return
	}
	if cmd == "port" {
		name := argAtOrUndef(args, 1)
		cs := containers()
		rec, ok := cs[argAt(args, 1)].(map[string]any)
		status, _ := stringValue(rec["status"])
		if !ok || rec == nil || status != "running" {
			fail("Error: No such container: "+name, 1)
		}
		port := numberString(rec["port"])
		if os.Getenv("FAKE_BAD_PORT") == "1" {
			fmt.Printf("0.0.0.0:%s\n", port)
		} else {
			fmt.Printf("127.0.0.1:%s\n", port)
		}
		return
	}
	if cmd == "inspect" {
		format := ""
		name := ""
		hasName := false
		for i := 1; i < len(args); i++ {
			a := args[i]
			if strings.HasPrefix(a, "--format=") {
				format = a[len("--format="):]
			} else if a == "--format" || a == "-f" {
				i++
				format = argAt(args, i)
			} else if !strings.HasPrefix(a, "-") {
				name = a
				hasName = true
			}
		}
		cs := containers()
		rec, hasRec := cs[name].(map[string]any)
		if !hasName || !hasRec || rec == nil {
			shown := "null"
			if hasName {
				shown = name
			}
			fail("Error: No such object: "+shown, 1)
		}
		if format == "{{json .}}" {
			status, _ := stringValue(rec["status"])
			pid := rec["pid"]
			labels, _ := rec["labels"].(map[string]any)
			if labels == nil {
				labels = map[string]any{}
			}
			type stateObj struct {
				Status string `json:"Status"`
				Pid    any    `json:"Pid"`
			}
			type configObj struct {
				Labels map[string]any `json:"Labels"`
			}
			type obj struct {
				State  stateObj  `json:"State"`
				Config configObj `json:"Config"`
			}
			fmt.Printf("%s\n", compactJSON(obj{
				State:  stateObj{Status: status, Pid: pid},
				Config: configObj{Labels: labels},
			}))
		} else if strings.Contains(format, ".State.Status") {
			status, ok := stringValue(rec["status"])
			if !ok {
				status = "undefined"
			}
			fmt.Printf("%s\n", status)
		} else if strings.Contains(format, ".State.Pid") {
			fmt.Printf("%s\n", numberString(rec["pid"]))
		} else if strings.Contains(format, ".Config.Labels") {
			labels, _ := rec["labels"].(map[string]any)
			if labels == nil {
				labels = map[string]any{}
			}
			fmt.Printf("%s\n", compactJSON(labels))
		} else {
			fail("fake inspect: unsupported format "+format, 2)
		}
		return
	}
	if cmd == "logs" {
		name := argAtOrUndef(args, len(args)-1)
		cs := containers()
		rec, ok := cs[argAt(args, len(args)-1)].(map[string]any)
		if !ok || rec == nil {
			fail("Error: No such container: "+name, 1)
		}
		logs, _ := stringValue(rec["logs"])
		fmt.Print(logs)
		return
	}
	if cmd == "stop" {
		name := argAtOrUndef(args, len(args)-1)
		cs := containers()
		rec, ok := cs[argAt(args, len(args)-1)].(map[string]any)
		if !ok || rec == nil {
			fail("Error: No such container: "+name, 1)
		}
		killPid(rec["pid"])
		rec["status"] = "exited"
		if boolValue(rec["rm"]) {
			delete(cs, argAt(args, len(args)-1))
		}
		writeContainers(cs)
		return
	}
	if cmd == "rm" {
		name := argAtOrUndef(args, len(args)-1)
		force := false
		for _, a := range args {
			if a == "-f" || a == "--force" {
				force = true
			}
		}
		cs := containers()
		rec, ok := cs[argAt(args, len(args)-1)].(map[string]any)
		if !ok || rec == nil {
			if force {
				return
			}
			fail("Error: No such container: "+name, 1)
		}
		killPid(rec["pid"])
		delete(cs, argAt(args, len(args)-1))
		writeContainers(cs)
		return
	}
	if cmd == "ps" {
		filters := []string{}
		all := false
		for i := 1; i < len(args); i++ {
			a := args[i]
			if a == "-a" || a == "--all" {
				all = true
				continue
			}
			if a == "--filter" || a == "-f" {
				i++
				kv := argAt(args, i)
				if strings.HasPrefix(kv, "label=") {
					filters = append(filters, kv[len("label="):])
				}
				continue
			}
			if strings.HasPrefix(a, "--filter=") {
				kv := a[len("--filter="):]
				if strings.HasPrefix(kv, "label=") {
					filters = append(filters, kv[len("label="):])
				}
				continue
			}
			if a == "--format" || a == "-f" {
				i++
			}
		}
		cs := containers()
		names := make([]string, 0, len(cs))
		for name := range cs {
			names = append(names, name)
		}
		sort.Strings(names)
		out := []string{}
		for _, name := range names {
			rec, ok := cs[name].(map[string]any)
			if !ok || rec == nil {
				continue
			}
			status, _ := stringValue(rec["status"])
			if !all && status != "running" {
				continue
			}
			labels, _ := rec["labels"].(map[string]any)
			if labels == nil {
				labels = map[string]any{}
			}
			matched := true
			for _, f := range filters {
				idx := strings.IndexByte(f, '=')
				if idx < 0 {
					if _, ok := labels[f]; !ok {
						matched = false
					}
				} else {
					k := f[:idx]
					v := f[idx+1:]
					got, ok := labels[k]
					gotStr, okStr := stringValue(got)
					if !ok || !okStr || gotStr != v {
						matched = false
					}
				}
			}
			if matched {
				out = append(out, name)
			}
		}
		if len(out) > 0 {
			fmt.Print(strings.Join(out, "\n") + "\n")
		}
		return
	}
	fail("fake runtime: unsupported command "+cmd, 2)
}

type readyPayload struct {
	Pid  int `json:"pid"`
	Port int `json:"port"`
}

func runServer() {
	state := os.Getenv("FAKE_SERVER_STATE")
	name := os.Getenv("FAKE_SERVER_NAME")
	password := os.Getenv("FAKE_SERVER_PASSWORD")
	port := 0
	if parsed, err := strconv.Atoi(os.Getenv("FAKE_SERVER_PORT")); err == nil {
		port = parsed
	}
	infoFails := 0.0
	if parsed, err := strconv.ParseFloat(os.Getenv("FAKE_INFO_FAILS"), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
		infoFails = parsed
	}
	precred := os.Getenv("FAKE_PREBUILT_CRED")
	credFile := filepath.Join(state, "credentials-"+name+".json")
	reqFile := filepath.Join(state, "requests-"+name+".jsonl")
	readyFile := filepath.Join(state, "server-"+name+".ready")

	var mu sync.Mutex
	creds := map[string]any{}
	if data, err := os.ReadFile(credFile); err == nil {
		var parsed any
		if json.Unmarshal(data, &parsed) == nil {
			if m, ok := parsed.(map[string]any); ok && m != nil {
				creds = m
			}
		}
	}
	for _, id := range strings.Split(precred, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		creds[id] = map[string]any{
			"id":            id,
			"integrationID": "test",
			"label":         "API key",
			"value": map[string]any{
				"type": "key",
				"key":  "old-key",
			},
		}
	}
	saveCreds := func() {
		if err := os.WriteFile(credFile, compactJSON(creds), 0600); err != nil {
			fail(err.Error(), 1)
		}
	}
	saveCreds()
	logReq := func(entry map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		f, err := os.OpenFile(reqFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			fail(err.Error(), 1)
		}
		defer f.Close()
		line := append(compactJSON(entry), '\n')
		if _, err := f.Write(line); err != nil {
			fail(err.Error(), 1)
		}
	}
	expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("opencode:"+password))
	send := func(w http.ResponseWriter, status int, obj any) {
		body := compactJSON(obj)
		w.Header().Set("content-type", "application/json")
		w.Header().Set("content-length", strconv.Itoa(len(body)))
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
	failLeft := infoFails
	handler := func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		authOK := r.Header.Get("Authorization") == expected
		entry := map[string]any{
			"method": r.Method,
			"path":   path,
			"authOk": authOK,
			"status": nil,
		}
		status := 404
		switch {
		case !authOK:
			status = 401
			send(w, status, map[string]any{"error": "unauthorized"})
		case r.Method == "GET" && path == "/api/info":
			mu.Lock()
			fails := failLeft > 0
			if fails {
				failLeft--
			}
			mu.Unlock()
			if fails {
				status = 503
				send(w, status, map[string]any{"error": "starting"})
			} else {
				status = 200
				send(w, status, map[string]any{"version": "2.4.4"})
			}
		case r.Method == "POST" && path == "/api/credential":
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 1024*1024+1))
			var body any
			parsed := false
			if err := json.Unmarshal(raw, &body); err == nil {
				parsed = true
			}
			id := ""
			idOK := false
			var bodyObj map[string]any
			if parsed {
				if m, ok := body.(map[string]any); ok && m != nil {
					bodyObj = m
					if v, ok := m["id"].(string); ok {
						id = v
						idOK = true
					}
				}
			}
			if idOK {
				entry["id"] = id
				if val, present := bodyObj["integrationID"]; present {
					entry["integrationID"] = val
				}
				mu.Lock()
				_, exists := creds[id]
				if exists {
					mu.Unlock()
					status = 409
					send(w, status, map[string]any{"error": "conflict"})
				} else {
					creds[id] = bodyObj
					saveCreds()
					mu.Unlock()
					status = 201
					send(w, status, map[string]any{"id": id})
				}
			} else {
				status = 400
				send(w, status, map[string]any{"error": "bad request"})
			}
		case r.Method == "DELETE" && strings.HasPrefix(path, "/api/credential/"):
			rawID := strings.TrimPrefix(path, "/api/credential/")
			id, err := url.PathUnescape(rawID)
			if err != nil {
				id = rawID
			}
			entry["id"] = id
			mu.Lock()
			if _, exists := creds[id]; exists {
				delete(creds, id)
				saveCreds()
			}
			mu.Unlock()
			status = 200
			send(w, status, map[string]any{"ok": true})
		default:
			status = 404
			send(w, status, map[string]any{"error": "not found"})
		}
		entry["status"] = status
		logReq(entry)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	actualPort := 0
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = addr.Port
	}
	tmp := readyFile + "." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, compactJSON(readyPayload{Pid: os.Getpid(), Port: actualPort}), 0600); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	if err := os.Rename(tmp, readyFile); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	srv := &http.Server{
		Handler:  http.HandlerFunc(handler),
		ErrorLog: log.New(io.Discard, "", 0),
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sigCh
		_ = srv.Close()
		os.Exit(0)
	}()
	err = srv.Serve(ln)
	if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == fakeServerArg {
		runServer()
		return
	}
	kind := ""
	if len(os.Args) > 1 {
		kind = os.Args[1]
	}
	args := []string{}
	if len(os.Args) > 2 {
		args = append(args, os.Args[2:]...)
	}
	runRuntime(kind, args)
}
