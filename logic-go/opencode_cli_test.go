package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runOC(t *testing.T, cwd string, args ...string) (int, string, string) {
	t.Helper()
	var out, err bytes.Buffer
	code := TrichOpencodeMainWithIO(append([]string{"trich-opencode"}, args...), &out, &err, cwd)
	return code, out.String(), err.String()
}

func TestOpencodeCLIHelpAndArgErrors(t *testing.T) {
	tmp := t.TempDir()
	code, out, errOut := runOC(t, tmp, "--help")
	if code != 0 || errOut != "" {
		t.Fatalf("--help code=%d err=%q", code, errOut)
	}
	for _, want := range []string{"usage: trich-opencode ", "run", "ensure", "resume", "candidates", "prune", "status", "stop", "logs", "--buffer-id", "--selected"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help missing %q", want)
		}
	}

	cases := []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "missing command"},
		{[]string{"nope"}, 2, "unknown command"},
		{[]string{"buffer", "nope"}, 2, "unknown buffer subcommand"},
		{[]string{"run", "--port", "0"}, 2, "--port must be an integer"},
		{[]string{"run", "--runtime-kind", "bogus"}, 2, "invalid --runtime-kind"},
		{[]string{"ensure"}, 2, "--buffer-id or --workspace-id is required"},
		{[]string{"candidates", "--json"}, 2, "missing --cwd DIR"},
		{[]string{"stop", "--all", "--buffer-id", "buf-a"}, 2, "cannot be combined"},
		{[]string{"status", "--json", "--all", "--workspace-id", "ws-a"}, 2, "cannot be combined"},
		{[]string{"logs", "--all"}, 2, "--all is not valid"},
		{[]string{"ensure", "--buffer-id", "../evil"}, 2, "must match"},
		{[]string{"ensure", "--buffer-id", "buf-ok", "--cwd", "/tmp", "--selected", "[\"relative\"]"}, 2, "path must be absolute"},
	}
	for _, tc := range cases {
		code, _, errOut := runOC(t, tmp, tc.args...)
		if code != tc.code {
			t.Errorf("args %v: code=%d want %d err=%q", tc.args, code, tc.code, errOut)
		}
		if !strings.Contains(errOut, tc.want) {
			t.Errorf("args %v: stderr %q missing %q", tc.args, errOut, tc.want)
		}
	}
}

func TestOpencodeCLICandidatesAndSecurity(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	work := filepath.Join(home, "src", "trich")
	extra := filepath.Join(home, "extra-ok")
	hidden := filepath.Join(home, "extra-hidden")
	for _, dir := range []string{home, work, extra, hidden, filepath.Join(home, "src", "opencode"), filepath.Join(home, "fresh", "main")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A real host auth file with a sentinel secret must never be read into
	// candidates output.
	authDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(authDir, "auth.json"),
		[]byte(`{"test":{"type":"api","key":"sk-candidates-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	extraJSON := `[{"path":"` + extra + `","value":1},{"path":"` + hidden + `","value":0}]`
	code, out, errOut := runOC(t, tmp, "candidates", "--cwd", work, "--home", home, "--extra", extraJSON, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("candidates code=%d err=%q", code, errOut)
	}
	if strings.Contains(out, "sk-candidates-secret") {
		t.Fatal("candidates leaked auth key")
	}
	var res ocCandidatesOut
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("candidates JSON: %v", err)
	}
	if res.Schema != ocSchemaCandidates || res.Command != "candidates" || res.Work != work || res.Home != home {
		t.Fatalf("candidates header: %+v", res)
	}
	foundExtra, foundHidden, foundWork := false, false, false
	for _, c := range res.Candidates {
		switch c.Path {
		case extra:
			foundExtra = true
			if c.Value != 1 || c.Label != "~/extra-ok" {
				t.Fatalf("extra candidate: %+v", c)
			}
		case hidden:
			foundHidden = true
			if c.Value != 0 {
				t.Fatalf("hidden candidate value: %+v", c)
			}
		case work:
			foundWork = true
		}
	}
	if !foundExtra || !foundHidden || foundWork {
		t.Fatalf("candidates missing/excluded wrong: extra=%v hidden=%v work=%v", foundExtra, foundHidden, foundWork)
	}
	for _, p := range res.DefaultSelection {
		if p == hidden {
			t.Fatal("value 0 candidate in defaultSelection")
		}
	}
}

func TestOpencodeCLIMissingRuntimeStatusStopPrune(t *testing.T) {
	tmp := t.TempDir()
	runtime := filepath.Join(tmp, "rt-missing")

	code, out, errOut := runOC(t, tmp, "status", "--runtime", runtime, "--json")
	if code != 1 || errOut != "" {
		t.Fatalf("status missing code=%d out=%q err=%q", code, out, errOut)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status JSON: %v", err)
	}
	if st["state"] != "stopped" || st["running"] != false {
		t.Fatalf("status fields: %v", st)
	}

	code, out, errOut = runOC(t, tmp, "stop", "--runtime", runtime, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("stop missing code=%d out=%q err=%q", code, out, errOut)
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("stop JSON: %v", err)
	}
	if st["stopped"] != false || st["not_running"] != true {
		t.Fatalf("stop fields: %v", st)
	}

	code, out, errOut = runOC(t, tmp, "prune", "--runtime", runtime, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("prune missing code=%d out=%q err=%q", code, out, errOut)
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("prune JSON: %v", err)
	}
	if st["schema"] != ocSchemaPrune || st["context_id"] != nil {
		t.Fatalf("prune fields: %v", st)
	}
	if _, err := os.Lstat(runtime); !os.IsNotExist(err) {
		t.Fatalf("missing-runtime commands created runtime dir: %v", err)
	}
}

func TestOpencodeCLIRuntimeModeRefusalAndRedaction(t *testing.T) {
	tmp := t.TempDir()
	runtime := filepath.Join(tmp, "rt-badmode")
	if err := os.MkdirAll(filepath.Join(runtime, "opencode", "buffers", "buf-m"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runOC(t, tmp, "status", "--runtime", runtime, "--buffer-id", "buf-m", "--json")
	if code != 2 || !strings.Contains(errOut, "0700") {
		t.Fatalf("bad runtime mode code=%d err=%q", code, errOut)
	}

	ocResetState()
	ocRegisterSecret("super-secret-value")
	ocRegisterSecret("opencode:super-secret-value")
	got := ocRedact("x super-secret-value y OPENCODE_PASSWORD=another")
	if strings.Contains(got, "super-secret-value") || !strings.Contains(got, "[redacted]") ||
		!strings.Contains(got, "OPENCODE_PASSWORD=[redacted]") {
		t.Fatalf("redaction failed: %q", got)
	}
}

func TestOpencodeCLIBufferMetadataRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	metadataDir := filepath.Join(tmp, "metadata")
	if err := os.MkdirAll(metadataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	port := 45123
	meta := &ocBufferMeta{
		url: "http://127.0.0.1:45123", port: 45123, pid: 1234,
		container: "trich-code-0000001-buf-a", containerID: "cid-1",
		runtime: "docker", runtimeKind: "docker", runtimeKindPresent: true,
		context: "ctx", work: "/work", image: "trich-code", version: "2.4.4",
		bufferID: "buf-a", workspaceID: "ws-a",
		worktree: "/worktrees/ws-a", worktreePresent: true,
		dataDir: filepath.Join(metadataDir, "data"), dataDirPresent: true,
		authPath: "/auth.json", authPathPresent: true,
		home: "/home", homePresent: true,
		opencodeBin: "/bin/oc", opencodeBinPresent: true,
		explicitPort: &port, explicitPortPresent: true,
		mounts:        []containerMount{{Path: "/src/a", Ro: 0}, {Path: "/src/b", Ro: 1}},
		mountsPresent: true,
	}
	if err := ocWriteBufferMeta(metadataDir, meta); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(filepath.Join(metadataDir, "server.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("metadata file mode: %v err=%v", fi, err)
	}
	loaded, err := ocLoadBufferMeta(metadataDir, tmp, "buf-a", true)
	if err != nil || loaded == nil {
		t.Fatalf("loadBufferMeta: %v %v", loaded, err)
	}
	if loaded.container != meta.container || loaded.workspaceID != "ws-a" ||
		loaded.explicitPort == nil || *loaded.explicitPort != 45123 ||
		len(loaded.mounts) != 2 || loaded.mounts[1].Ro != 1 {
		t.Fatalf("loaded metadata mismatch: %+v", loaded)
	}
	// Secret-like field is refused.
	rawPath := filepath.Join(metadataDir, "server.json")
	raw, _ := os.ReadFile(rawPath)
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	obj["password"] = "do-not-store"
	if err := os.Remove(rawPath); err != nil {
		t.Fatal(err)
	}
	if err := ocWritePrivateFile(rawPath, ocJSONPretty(obj)+"\n", "server metadata"); err != nil {
		t.Fatal(err)
	}
	if _, err := ocLoadBufferMeta(metadataDir, tmp, "buf-a", true); err == nil {
		t.Fatal("loadBufferMeta accepted secret-like field")
	}
}
