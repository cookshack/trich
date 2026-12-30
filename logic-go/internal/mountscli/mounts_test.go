package mountscli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runMain(t *testing.T, env []string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(append([]string{"trich-mounts"}, args...), env, &bytes.Buffer{}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func mkdirAll(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestCandidatesJSONHumanAndExtras(t *testing.T) {
	fx := t.TempDir()
	home := filepath.Join(fx, "home")
	work := filepath.Join(home, "src", "trich")
	mkdirAll(t,
		filepath.Join(home, "fresh", "main"),
		filepath.Join(home, "src", "review"),
		work,
		filepath.Join(home, "src", "sync"),
		filepath.Join(home, "src", "infra"),
		filepath.Join(home, "4"),
	)
	extra := filepath.Join(fx, "extras.json")
	writeFile(t, extra, `[
		"~/src/sync",
		{"path":"~/src/infra","value":0,"ro":1},
		{"path":"~/4","value":0},
		{"path":"~/src/trich"}
	]`, 0o600)
	env := []string{"HOME=" + home}
	code, out, errOut := runMain(t, env, "candidates", "--cwd", work, "--home", home,
		"--extra-file", extra, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("candidates code=%d stderr=%q", code, errOut)
	}
	var got struct {
		Schema           string            `json:"schema"`
		Command          string            `json:"command"`
		Home             string            `json:"home"`
		WorkingDir       string            `json:"workingDir"`
		Candidates       []mountsCandidate `json:"candidates"`
		DefaultSelection []string          `json:"defaultSelection"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if got.Schema != "trich-mounts/v1" || got.Command != "candidates" ||
		got.Home != home || got.WorkingDir != work {
		t.Fatalf("header mismatch: %+v", got)
	}
	wantPaths := []string{
		filepath.Join(home, "fresh", "main"),
		filepath.Join(home, "src", "review"),
		filepath.Join(home, "src", "sync"),
		filepath.Join(home, "src", "infra"),
		filepath.Join(home, "4"),
	}
	if len(got.Candidates) != len(wantPaths) {
		t.Fatalf("candidates=%+v", got.Candidates)
	}
	for i, p := range wantPaths {
		if got.Candidates[i].Path != p {
			t.Fatalf("candidate[%d]=%+v want path %s", i, got.Candidates[i], p)
		}
	}
	if got.Candidates[3].Ro != 1 || got.Candidates[3].Value != 0 ||
		got.Candidates[4].Value != 0 {
		t.Fatalf("extra flags: %+v", got.Candidates)
	}
	if len(got.DefaultSelection) != 3 || got.DefaultSelection[0] != wantPaths[0] ||
		got.DefaultSelection[1] != wantPaths[1] || got.DefaultSelection[2] != wantPaths[2] {
		t.Fatalf("defaultSelection=%v", got.DefaultSelection)
	}
	// Explicit selection includes value:0 entries.
	code, out, errOut = runMain(t, env, "references", "--cwd", work, "--home", home,
		"--extra-file", extra, "--selected", `["`+filepath.Join(home, "4")+`","`+
			filepath.Join(home, "src", "opencode")+`"]`, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("references code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, `"4"`) {
		t.Fatalf("selected value0 ref missing: %s", out)
	}
}

func TestReferencesJSObjectKeyOrder(t *testing.T) {
	fx := t.TempDir()
	home := filepath.Join(fx, "home")
	work := filepath.Join(home, "src", "trich")
	mkdirAll(t, work, filepath.Join(home, "src", "ro"), filepath.Join(home, "4"))
	extra := filepath.Join(fx, "extras.json")
	writeFile(t, extra, `[{"path":"~/src/ro","ro":1},{"path":"~/4","value":0}]`, 0o600)
	code, out, errOut := runMain(t, []string{"HOME=" + home}, "references",
		"--cwd", work, "--home", home, "--extra-file", extra,
		"--selected", `["`+filepath.Join(home, "src", "ro")+`","`+filepath.Join(home, "4")+`"]`,
		"--json")
	if code != 0 || errOut != "" {
		t.Fatalf("references code=%d stderr=%q", code, errOut)
	}
	four := strings.Index(out, `"4"`)
	ro := strings.Index(out, `"src-ro"`)
	if four < 0 || ro < 0 || four > ro {
		t.Fatalf("references key order not JS object order: %s", out)
	}
	code, human, errOut := runMain(t, []string{"HOME=" + home}, "references",
		"--cwd", work, "--home", home, "--extra-file", extra,
		"--selected", `["`+filepath.Join(home, "src", "ro")+`","`+filepath.Join(home, "4")+`"]`)
	if code != 0 || errOut != "" {
		t.Fatalf("references human code=%d stderr=%q", code, errOut)
	}
	if strings.Index(human, "reference 4 ") > strings.Index(human, "reference src-ro ") {
		t.Fatalf("human reference order mismatch: %q", human)
	}
}

func TestMountsArgsDefaultDataDirAndVersion(t *testing.T) {
	fx := t.TempDir()
	root := filepath.Join(fx, "repo")
	home := filepath.Join(fx, "home")
	work := filepath.Join(home, "src", "trich")
	mkdirAll(t, work, filepath.Join(root, "docker", "opencode"))
	writeFile(t, filepath.Join(root, "docker", "opencode", "opencode-version.json"),
		`{ "version": "9.8.7" }`, 0o644)
	data := filepath.Join(fx, "data")
	auth := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	writeFile(t, auth, `{"secret":"sentinel"}`, 0o600)
	wt := filepath.Join(fx, "worktree")
	mkdirAll(t, data, wt, filepath.Join(home, ".config", "opencode"), filepath.Join(work, "agents"))
	writeFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"), `{}`, 0o600)
	writeFile(t, filepath.Join(home, ".gitignore"), "# fixture\n", 0o644)
	env := []string{"HOME=" + home, "TRICH_MOUNTS_ROOT=" + root}
	code, out, errOut := runMain(t, env, "args", "--cwd", work, "--home", home,
		"--data-dir", data, "--auth-path", auth, "--worktree-dir", wt, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("args code=%d stderr=%q", code, errOut)
	}
	var got mountsMountsResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(got.Args) == 0 || got.Args[0] != "-v" || len(got.Args) != len(got.Mounts)*2 {
		t.Fatalf("args mismatch: %+v", got)
	}
	code, out, errOut = runMain(t, env, "mounts", "--cwd", work, "--home", home, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("default mounts code=%d stderr=%q", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid default JSON: %v", err)
	}
	wantData := filepath.Join(home, ".local", "state", "trich", "code-data-9.8.7") + work
	if got.DataDir != wantData {
		t.Fatalf("dataDir=%q want %q", got.DataDir, wantData)
	}
	if got.AuthPath != auth {
		t.Fatalf("authPath=%q want %q", got.AuthPath, auth)
	}
}

func TestErrorsPathSafetyAndSecretNonLeak(t *testing.T) {
	fx := t.TempDir()
	home := filepath.Join(fx, "home")
	work := filepath.Join(home, "src", "trich")
	mkdirAll(t, work)
	auth := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	sentinel := "mounts-test-sentinel"
	writeFile(t, auth, `{"key":"`+sentinel+`"}`, 0o600)
	extra := filepath.Join(fx, "extras.json")
	writeFile(t, extra, `[]`, 0o600)
	link := filepath.Join(fx, "extras-link.json")
	if err := os.Symlink(extra, link); err != nil {
		t.Fatal(err)
	}
	hardSrc := filepath.Join(fx, "extras-hard-src.json")
	writeFile(t, hardSrc, `[]`, 0o600)
	hard := filepath.Join(fx, "extras-hard.json")
	if err := os.Link(hardSrc, hard); err != nil {
		t.Fatal(err)
	}
	unsafe := filepath.Join(fx, "unsafe.json")
	writeFile(t, unsafe, `[]`, 0o666)
	if err := os.Chmod(unsafe, 0o666); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home}
	cases := [][]string{
		{"candidates", "--home", home},
		{"candidates", "--cwd", "relative", "--home", home},
		{"candidates", "--cwd", work, "--home", home, "--extra-file", link},
		{"candidates", "--cwd", work, "--home", home, "--extra-file", hard},
		{"candidates", "--cwd", work, "--home", home, "--extra-file", unsafe},
		{"candidates", "--cwd", work, "--home", home, "--auth-path", auth,
			"--extra-file", auth},
		{"references", "--cwd", work, "--home", home, "--selected", "[123]"},
		{"references", "--cwd", work, "--home", home, "--selected", `{"x":1}`},
		{"candidates", "--cwd", work, "--home", home, "--extra-json", "[$bad"},
	}
	for _, args := range cases {
		code, out, errOut := runMain(t, env, args...)
		if code != 2 || out != "" || errOut == "" {
			t.Fatalf("args=%v code=%d out=%q err=%q", args, code, out, errOut)
		}
		if strings.Contains(errOut, sentinel) || strings.Contains(out, sentinel) {
			t.Fatalf("secret leaked for args=%v: %q %q", args, out, errOut)
		}
	}
	code, out, errOut := runMain(t, env, "candidates", "--cwd", work, "--home", home,
		"--auth-path", auth, "--extra-file", extra)
	if code != 0 || errOut != "" || strings.Contains(out, sentinel) {
		t.Fatalf("clean run code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestHelpAndParseErrors(t *testing.T) {
	code, out, errOut := runMain(t, nil, "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "usage: trich-mounts") ||
		!strings.Contains(out, "trich-mounts/v1") || !strings.Contains(out, "--selected") {
		t.Fatalf("help code=%d out=%q err=%q", code, out, errOut)
	}
	for _, args := range [][]string{
		{"--bogus"},
		{"bogus"},
		{"candidates", "--cwd"},
		{"references", "--selected"},
	} {
		code, out, errOut := runMain(t, nil, args...)
		if code != 2 || out != "" || !strings.HasPrefix(errOut, "trich-mounts: ") {
			t.Fatalf("args=%v code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
}
