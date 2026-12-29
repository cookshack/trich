package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeMountCandidatesParityBasics(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "src", "trich")
	for _, d := range []string{
		filepath.Join(home, "fresh", "main"),
		filepath.Join(home, "src", "review"),
		work,
		filepath.Join(home, "src", "sync"),
		filepath.Join(home, "src", "infra"),
		filepath.Join(home, "src", "disabled"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	extra := filepath.Join(t.TempDir(), "mounts.json")
	if err := os.WriteFile(extra, []byte(`[
		"~/src/sync",
		{"path":"~/src/infra","ro":1},
		{"path":"~/src/disabled","value":0},
		{"path":"~/src/trich"}
	]`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("TRICH_MOUNTS_EXTRA", "")
	cands, serr := nativeMountCandidates(work, extra)
	if serr != nil {
		t.Fatalf("native candidates: %v", serr)
	}
	want := []mountCandidate{
		{Path: filepath.Join(home, "fresh", "main"), Label: "~/fresh/main", Ro: 0, Value: 1},
		{Path: filepath.Join(home, "src", "review"), Label: "~/src/review", Ro: 0, Value: 1},
		{Path: filepath.Join(home, "src", "sync"), Label: "~/src/sync", Ro: 0, Value: 1},
		{Path: filepath.Join(home, "src", "infra"), Label: "~/src/infra", Ro: 1, Value: 1},
		{Path: filepath.Join(home, "src", "disabled"), Label: "~/src/disabled", Ro: 0, Value: 0},
	}
	if len(cands) != len(want) {
		t.Fatalf("candidates=%#v want=%#v", cands, want)
	}
	for i := range want {
		if cands[i] != want[i] {
			t.Fatalf("candidate[%d]=%#v want=%#v", i, cands[i], want[i])
		}
	}
	def := defaultMountCandidates(cands, work)
	if len(def) != 4 || def[0].Path != want[0].Path || def[3].Path != want[3].Path {
		t.Fatalf("defaults=%#v", def)
	}
	// Symlinked extra files and unsafe modes are refused.
	link := extra + ".link"
	if err := os.Symlink(extra, link); err != nil {
		t.Fatal(err)
	}
	if _, serr := nativeMountCandidates(work, link); serr == nil {
		t.Fatal("symlink mounts extra accepted")
	}
	_ = os.Chmod(extra, 0o666)
	if _, serr := nativeMountCandidates(work, extra); serr == nil {
		t.Fatal("world-writable mounts extra accepted")
	}
}
