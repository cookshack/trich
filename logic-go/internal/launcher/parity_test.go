package launcher

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func nodeParityAvailable(t *testing.T) (string, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable for JS reference parity")
	}
	script := filepath.Join("..", "..", "..", "bin", "trich-profile-config.mjs")
	abs, err := filepath.Abs(script)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Skipf("JS reference %s unavailable: %v", abs, err)
	}
	return node, abs
}

func runJSProfileConfig(t *testing.T, node, script, home, xdg, prof string) string {
	t.Helper()
	cmd := exec.Command(node, script, "--profile", "Main", "--profile-dir", prof, "--json", "--no-write")
	cmd.Env = []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + xdg,
		"PATH=" + os.Getenv("PATH"),
		"TMPDIR=" + os.Getenv("TMPDIR"),
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("JS profile-config failed: %v\nstderr: %s", err, errBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("JS profile-config stderr: %s", errBuf.String())
	}
	return out.String()
}

func prepareGoProfileConfigForParity(t *testing.T, home, xdg, prof string) string {
	t.Helper()
	env := map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": xdg,
		"PATH":            os.Getenv("PATH"),
	}
	base := filepath.Dir(prof)
	cfg := &launcherConfig{
		profile: "Main", profileDir: &prof, env: env,
		runtime: filepath.Join(base, "rt"), socket: filepath.Join(base, "rt", "context.sock"),
		tokenFile: filepath.Join(base, "rt", "token"), pidFile: filepath.Join(base, "rt", "service.pid"),
		logFile: filepath.Join(base, "rt", "service.log"), argvFile: filepath.Join(base, "rt", "service.argv"),
		hostLog: filepath.Join(base, "rt", "host.log"), restoreFile: filepath.Join(base, "rt", "restore.json"),
		mountsExtra:   filepath.Join(base, "rt", MountsExtraFile),
		profileConfig: filepath.Join(base, "rt", ProfileConfigFile),
		launchDir:          base, lines: 80, repoRoot: base, root: base,
	}
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatalf("Go loadLaunchProfileState: %v (stderr: %s)", err, stderr.String())
	}
	prepareProfileConfig(cfg, lp, &stderr)
	if cfg.profileText == nil {
		t.Fatalf("Go generated no profile config (stderr: %s)", stderr.String())
	}
	return *cfg.profileText
}

func setupParityDir(t *testing.T) (home, xdg, prof string) {
	t.Helper()
	base := t.TempDir()
	home = filepath.Join(base, "home")
	xdg = filepath.Join(base, "xdg")
	prof = filepath.Join(base, "profile")
	for _, d := range []string{home, xdg, prof} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home, xdg, prof
}

func writeInitJSON(t *testing.T, prof string, raw map[string]any) {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(prof, DeclarativeInitFile)
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeGlobalInitJSON(t *testing.T, xdg string, raw map[string]any) string {
	t.Helper()
	dir := filepath.Join(xdg, "trich")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, DeclarativeInitFile)
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertGoJSProfileConfigParity(t *testing.T, label, home, xdg, prof string) {
	t.Helper()
	node, script := nodeParityAvailable(t)
	jsOut := runJSProfileConfig(t, node, script, home, xdg, prof)
	goOut := prepareGoProfileConfigForParity(t, home, xdg, prof)
	if goOut != jsOut {
		// Show first differing position to keep failures readable.
		idx := 0
		min := len(goOut)
		if len(jsOut) < min {
			min = len(jsOut)
		}
		for idx < min && goOut[idx] == jsOut[idx] {
			idx++
		}
		start := idx - 120
		if start < 0 {
			start = 0
		}
		goEnd := idx + 240
		if goEnd > len(goOut) {
			goEnd = len(goOut)
		}
		jsEnd := idx + 240
		if jsEnd > len(jsOut) {
			jsEnd = len(jsOut)
		}
		t.Fatalf("%s profile-config bytes differ at offset %d (go=%d js=%d):\n go[%d:%d]=%q\n js[%d:%d]=%q", label, idx, len(goOut), len(jsOut), start, goEnd, goOut[start:goEnd], start, jsEnd, jsOut[start:jsEnd])
	}
}

func TestProfileConfigParityWithJSReference(t *testing.T) {
	nodeParityAvailable(t)

	t.Run("absent-with-global-option", func(t *testing.T) {
		home, xdg, prof := setupParityDir(t)
		// Seed only the global store; neither init.json nor init.mjs exists.
		globalPath := filepath.Join(xdg, "trich", "global.json")
		if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
			t.Fatal(err)
		}
		gs, err := logicEnsureGlobal(globalPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := gs.SetOpt("core.fontSize", 21); err != nil {
			t.Fatal(err)
		}
		if err := gs.Close(); err != nil {
			t.Fatal(err)
		}
		// Reference first (--no-write) before Go persists anything.
		assertGoJSProfileConfigParity(t, "absent", home, xdg, prof)
		// Absent profile with no global options also matches the JS reference
		// (including schema defaults and init_missing warning).
		home2, xdg2, prof2 := setupParityDir(t)
		assertGoJSProfileConfigParity(t, "absent-empty", home2, xdg2, prof2)
	})

	t.Run("owner-shape", func(t *testing.T) {
		home, xdg, prof := setupParityDir(t)
		// Arrange the same path targets the 083 owner-shape fixture uses.
		src := filepath.Join(home, "src")
		places := filepath.Join(home, "places")
		if err := os.MkdirAll(src, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(places, 0o700); err != nil {
			t.Fatal(err)
		}
		letters := "abcdefghijklmnopqrstuv"
		goItems := []any{}
		for i := 0; i < 22; i++ {
			nn := itoa(i)
			if i < 10 {
				nn = "0" + nn
			}
			dir := filepath.Join(src, "repo"+nn)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			goItems = append(goItems, map[string]any{
				"key": "A-g " + string(letters[i]), "name": "go cmd " + nn, "path": "~/src/repo" + nn,
			})
		}
		bindings := []any{map[string]any{"key": "C-x a", "command": "go cmd extra 0"}}
		for i := 1; i < 9; i++ {
			bindings = append(bindings, map[string]any{"key": "C-x " + string(letters[i]), "command": "native command " + itoa(i)})
		}
		placeList := []any{}
		for i := 0; i < 10; i++ {
			nn := itoa(i)
			if i < 10 {
				nn = "0" + nn
			}
			dir := filepath.Join(places, "p"+nn)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			placeList = append(placeList, map[string]any{
				"name": "Place " + nn, "path": "~/places/p" + nn, "key": "A-p " + string(letters[i]),
			})
		}
		commands := []any{
			map[string]any{"name": "go cmd extra 0", "path": "~/src/repo00"},
			map[string]any{"name": "go cmd extra 1", "path": "~/missing-file.txt"},
		}
		raw := map[string]any{
			"schema": "trich-init-input/v1",
			"options": map[string]any{
				"core.fontSize":   17,
				"core.theme.mode": "light",
				"code.mounts.extra": []any{
					map[string]any{"path": "~/src/repo00", "value": 0},
					map[string]any{"path": "~/places/p00", "ro": 1},
				},
				"fixture.nested": map[string]any{"z": 9, "a": []any{1, 2, 3}},
				"fixture.dup":    map[string]any{"v": 2},
			},
			"go": goItems, "bindings": bindings, "places": placeList,
			"commands": commands, "roots": []any{"~/src", "~/places"},
		}
		writeInitJSON(t, prof, raw)
		assertGoJSProfileConfigParity(t, "owner-shape", home, xdg, prof)
	})

	t.Run("large-options-and-entries", func(t *testing.T) {
		home, xdg, prof := setupParityDir(t)
		opts := map[string]any{}
		for i := 0; i < 200; i++ {
			key := "perf.opt" + pad4(i)
			opts[key] = map[string]any{"i": i, "s": "value-" + itoa(i)}
		}
		goItems := []any{}
		bindings := []any{}
		places := []any{}
		for i := 0; i < 22; i++ {
			goItems = append(goItems, map[string]any{
				"key": "A-g " + string(rune('a'+i)), "name": "go cmd " + itoa(i), "path": "~",
			})
		}
		for i := 0; i < 9; i++ {
			bindings = append(bindings, map[string]any{"key": "C-x " + string(rune('a'+i)), "command": "save"})
		}
		for i := 0; i < 10; i++ {
			places = append(places, map[string]any{
				"name": "Place " + itoa(i), "path": "~", "key": "A-p " + string(rune('a'+i)),
			})
		}
		raw := map[string]any{
			"schema": "trich-init-input/v1", "options": opts,
			"go": goItems, "bindings": bindings, "places": places,
		}
		writeInitJSON(t, prof, raw)
		assertGoJSProfileConfigParity(t, "large", home, xdg, prof)
	})

	t.Run("global-init-precedence-and-merge", func(t *testing.T) {
		home, xdg, prof := setupParityDir(t)
		for _, d := range []string{"src/a", "src/b", "src/c", "places/p0", "places/p1", "places/p2", "extra"} {
			if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		writeGlobalInitJSON(t, xdg, map[string]any{
			"schema": "trich-init-input/v1",
			"options": map[string]any{
				"core.fontSize": 16, "core.theme.mode": "light",
				"auth.secret": "gi-secret", "global.only": "gi",
			},
			"go": []any{
				map[string]any{"key": "C-g g", "name": "go shared", "path": "~/src/a"},
				map[string]any{"key": "C-g h", "name": "go global", "path": "~/src/b"},
			},
			"bindings": []any{
				map[string]any{"key": "C-g s", "command": "save"},
				map[string]any{"key": "C-g x", "command": "globalcmd"},
			},
			"places": []any{
				map[string]any{"name": "Shared", "path": "~/places/p0", "key": "C-g p"},
				map[string]any{"name": "Global", "path": "~/places/p1"},
			},
			"commands": []any{
				map[string]any{"name": "shared", "path": "~/src/a"},
				map[string]any{"name": "globalcmd", "path": "~/src/b"},
			},
			"roots": []any{"~/src", "~/places"},
		})
		writeInitJSON(t, prof, map[string]any{
			"schema": "trich-init-input/v1",
			"options": map[string]any{
				"core.fontSize": 18, "auth.secret": "profile-secret", "profile.only": "p",
			},
			"bindings": []any{
				map[string]any{"key": "C-g s", "command": "save2"},
				map[string]any{"key": "C-g y", "command": "profilecmd"},
			},
			"places": []any{
				map[string]any{"name": "Shared", "path": "~/places/p2"},
			},
			"commands": []any{
				map[string]any{"name": "shared", "path": "~/src/c"},
			},
			"roots": []any{"~/src", "~/extra"},
		})
		assertGoJSProfileConfigParity(t, "global-init-merge", home, xdg, prof)
	})

	t.Run("global-init-missing-profile-and-invalid", func(t *testing.T) {
		home, xdg, prof := setupParityDir(t)
		writeGlobalInitJSON(t, xdg, map[string]any{
			"schema":  "trich-init-input/v1",
			"options": map[string]any{"core.fontSize": 17, "global.only": "gi"},
			"bindings": []any{
				map[string]any{"key": "C-g x", "command": "globalcmd"},
			},
			"commands": []any{
				map[string]any{"name": "globalcmd", "path": "~"},
			},
			"roots": []any{"~"},
		})
		assertGoJSProfileConfigParity(t, "global-init-missing-profile", home, xdg, prof)

		home2, xdg2, prof2 := setupParityDir(t)
		bad := filepath.Join(xdg2, "trich", DeclarativeInitFile)
		if err := os.MkdirAll(filepath.Dir(bad), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bad, []byte("{invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		writeInitJSON(t, prof2, map[string]any{
			"schema":  "trich-init-input/v1",
			"options": map[string]any{"core.fontSize": 19},
		})
		assertGoJSProfileConfigParity(t, "global-init-invalid", home2, xdg2, prof2)
	})
}

func pad4(n int) string {
	s := itoa(n)
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}
