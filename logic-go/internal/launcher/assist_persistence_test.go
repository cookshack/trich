package launcher

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	logic "trich"
)

func assistTestConfig(t *testing.T, base string) (*launcherConfig, string) {
	t.Helper()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	profDir := filepath.Join(base, "profile", "Assist")
	for _, d := range []string{home, xdg, profDir, filepath.Join(base, "runtime")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg}
	cfg := &launcherConfig{
		runtime: filepath.Join(base, "runtime"), profile: "Assist",
		profileDir: &profDir, env: env, lines: 80,
	}
	return cfg, profDir
}

func TestAssistBridgeReadSaveSeedAndFallback(t *testing.T) {
	base := t.TempDir()
	cfg, profDir := assistTestConfig(t, base)
	ps, err := logicEnsureProfile(profDir, "Assist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.SetWindow(&logic.StoreWindow{
		Width: 640, Height: 480, Maximized: true, Fullscreen: false,
		Assist: true, AssistWidth: 26,
	}); err != nil {
		t.Fatal(err)
	}
	_ = ps.Close()

	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if lp.window == nil || !lp.window.assist || lp.window.assistWidth != 26 ||
		lp.window.width == nil || *lp.window.width != 640 || lp.window.height == nil || *lp.window.height != 480 {
		t.Fatalf("saved assist window = %+v", lp.window)
	}

	// Seeding writes a 0600 owner-only bridge with assist keys before host spawn.
	seedPath := filepath.Join(base, "seed.json")
	seed := seedWindowStateBridge(seedPath, lp.window, &stderr)
	if seed == nil {
		t.Fatalf("seed failed: %s", stderr.String())
	}
	fi, err := os.Lstat(seedPath)
	if err != nil || fi.Mode().Perm() != 0o600 || !sameUID(fi) || !fi.Mode().IsRegular() {
		t.Fatalf("seed mode/owner = %v err=%v", fi, err)
	}
	raw, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	var seeded map[string]any
	if err := json.Unmarshal(raw, &seeded); err != nil {
		t.Fatal(err)
	}
	if seeded["schema"] != WindowStateSchema || seeded["width"] != float64(640) ||
		seeded["height"] != float64(480) || seeded["maximized"] != true ||
		seeded["fullscreen"] != false || seeded["assist"] != true ||
		seeded["assist_width"] != float64(26) {
		t.Fatalf("seeded bridge = %#v", seeded)
	}
	br := readBridgeState(seedPath)
	if !br.ok || len(br.warnings) != 0 || !br.state.assist || br.state.assistWidth != 26 ||
		br.state.width != 640 || br.state.height != 480 {
		t.Fatalf("read seeded bridge = %+v state=%+v", br, br.state)
	}

	// An untouched seed means the host never wrote state: warn and do not save.
	stderr.Reset()
	syncWindowStateBridge(cfg, seedPath, 0, lp, seed, &stderr)
	if !strings.Contains(stderr.String(), "window state bridge missing after host exit") {
		t.Fatalf("unchanged seed warning missing: %q", stderr.String())
	}
	if _, err := os.Stat(seedPath); !os.IsNotExist(err) {
		t.Fatalf("seed bridge not removed: %v", err)
	}
	if strings.Contains(stderr.String(), base) {
		t.Fatalf("warning leaked raw path: %q", stderr.String())
	}
	ps2, _ := logicEnsureProfile(profDir, "Assist")
	win, err := ps2.GetWindow()
	if err != nil || win == nil || !win.Assist || win.AssistWidth != 26 {
		t.Fatalf("unchanged seed altered saved state: %#v err=%v", win, err)
	}
	_ = ps2.Close()

	// A host-written bridge (assist off with retained width) saves final state.
	path2 := filepath.Join(base, "host.json")
	seed2 := seedWindowStateBridge(path2, lp.window, &stderr)
	if seed2 == nil {
		t.Fatal("seed2 failed")
	}
	writeFileTest(t, path2, `{"schema":"trich-window-state/v1","width":700,"height":320,"maximized":false,"fullscreen":false,"assist":false,"assist_width":18}`+"\n", 0o600)
	stderr.Reset()
	syncWindowStateBridge(cfg, path2, 0, lp, seed2, &stderr)
	if strings.TrimSpace(stderr.String()) != "" {
		t.Fatalf("valid save warnings: %q", stderr.String())
	}
	if _, err := os.Stat(path2); !os.IsNotExist(err) {
		t.Fatalf("host bridge not removed: %v", err)
	}
	ps3, _ := logicEnsureProfile(profDir, "Assist")
	win, err = ps3.GetWindow()
	if err != nil || win == nil || win.Width != 700 || win.Height != 320 ||
		win.Assist || win.AssistWidth != 18 {
		t.Fatalf("saved assist window = %#v err=%v", win, err)
	}
	_ = ps3.Close()

	// Old saved window without assist keys defaults hidden/auto and seeds them.
	ps4, _ := logicEnsureProfile(profDir, "Assist")
	if _, err := ps4.SetWindow(&logic.StoreWindow{Width: 800, Height: 400}); err != nil {
		t.Fatal(err)
	}
	_ = ps4.Close()
	lpOld, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil || lpOld.window == nil || lpOld.window.assist || lpOld.window.assistWidth != 0 {
		t.Fatalf("old saved assist defaults = %+v err=%v", lpOld.window, err)
	}
	oldPath := filepath.Join(base, "old-seed.json")
	if seedOld := seedWindowStateBridge(oldPath, lpOld.window, &stderr); seedOld == nil {
		t.Fatal("old seed failed")
	}
	brOld := readBridgeState(oldPath)
	if !brOld.ok || len(brOld.warnings) != 0 || brOld.state.assist || brOld.state.assistWidth != 0 {
		t.Fatalf("old seeded bridge = %+v state=%+v", brOld, brOld.state)
	}

	// Bridge variants: valid false/absent/width, and invalid fields warn/fallback.
	write := func(name, body string) bridgeRead {
		p := filepath.Join(base, name)
		writeFileTest(t, p, body, 0o600)
		return readBridgeState(p)
	}
	baseFields := `"schema":"trich-window-state/v1","width":640,"height":480,"maximized":false,"fullscreen":false`
	if b := write("absent.json", `{`+baseFields+`}`); !b.ok || len(b.warnings) != 0 || b.state.assist || b.state.assistWidth != 0 {
		t.Fatalf("absent assist fields = %+v", b)
	}
	if b := write("false.json", `{`+baseFields+`,"assist":false,"assist_width":0}`); !b.ok || len(b.warnings) != 0 || b.state.assist || b.state.assistWidth != 0 {
		t.Fatalf("false assist fields = %+v", b)
	}
	if b := write("true.json", `{`+baseFields+`,"assist":true,"assist_width":1000}`); !b.ok || len(b.warnings) != 0 || !b.state.assist || b.state.assistWidth != 1000 {
		t.Fatalf("true assist fields = %+v", b)
	}
	for name, extra := range map[string]string{
		"bad-assist-type.json":  `,"assist":"yes"`,
		"bad-assist-null.json":  `,"assist":null`,
		"bad-width-neg.json":    `,"assist_width":-1`,
		"bad-width-huge.json":   `,"assist_width":1001`,
		"bad-width-float.json":  `,"assist_width":1.5`,
		"bad-width-string.json": `,"assist_width":"26"`,
	} {
		b := write(name, `{`+baseFields+extra+`}`)
		if !b.ok || len(b.warnings) == 0 || b.state.assist || b.state.assistWidth != 0 ||
			b.state.width != 640 || b.state.height != 480 {
			t.Fatalf("%s fallback = %+v state=%+v", name, b, b.state)
		}
		if strings.Contains(strings.Join(b.warnings, " "), "yes") {
			t.Fatalf("%s warning leaked value: %v", name, b.warnings)
		}
	}
	invalidPath := filepath.Join(base, "invalid-sync.json")
	writeFileTest(t, invalidPath, `{`+baseFields+`,"assist":"yes","assist_width":-1}`+"\n", 0o600)
	stderr.Reset()
	syncWindowStateBridge(cfg, invalidPath, 0, lpOld, nil, &stderr)
	if !strings.Contains(stderr.String(), "ignoring invalid window state bridge assist field (using default)") ||
		!strings.Contains(stderr.String(), "ignoring invalid window state bridge assist_width field (using auto)") {
		t.Fatalf("invalid field warnings missing: %q", stderr.String())
	}
	ps5, _ := logicEnsureProfile(profDir, "Assist")
	win, err = ps5.GetWindow()
	if err != nil || win == nil || win.Assist || win.AssistWidth != 0 {
		t.Fatalf("invalid bridge assist not defaulted: %#v err=%v", win, err)
	}
	_ = ps5.Close()

	// Seed refuses symlink paths without touching the target.
	target := filepath.Join(base, "seed-target")
	writeFileTest(t, target, "sentinel\n", 0o600)
	link := filepath.Join(base, "seed-link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if got := seedWindowStateBridge(link, lp.window, &stderr); got != nil {
		t.Fatal("symlink seed path accepted")
	}
	if data, _ := os.ReadFile(target); string(data) != "sentinel\n" {
		t.Fatalf("symlink seed target changed: %q", data)
	}
	tfi, _ := os.Lstat(link)
	if tfi == nil || tfi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink seed path was replaced")
	}
	if fi, _ := os.Stat(target); fi == nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("symlink seed target mode changed")
	}

	// Normalization rejects invalid assist width with warning and auto fallback.
	stderr.Reset()
	norm := normalizeSavedWindow(&logic.StoreWindow{Width: 800, Height: 400, AssistWidth: -1}, &stderr)
	if norm == nil || norm.assistWidth != 0 || !strings.Contains(stderr.String(), "ignoring invalid saved assist width") {
		t.Fatalf("normalize invalid assist width = %+v err=%q", norm, stderr.String())
	}
}
