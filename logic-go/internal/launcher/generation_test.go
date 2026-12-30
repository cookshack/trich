package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestGeneration(t *testing.T, root, id string, complete bool) string {
	t.Helper()
	dir := filepath.Join(root, ".build", "trich-generations", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"trich", "trich-service", "trich-host"} {
		if name == "trich-host" && !complete {
			continue
		}
		body := "#!/bin/sh\necho " + name + " " + id + "\n"
		writeFileTest(t, filepath.Join(dir, name), body, 0o755)
	}
	return dir
}

func writeTestPointer(t *testing.T, root, name, value string) {
	t.Helper()
	genRoot := filepath.Join(root, ".build", "trich-generations")
	if err := os.MkdirAll(genRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFileTest(t, filepath.Join(genRoot, name), value+"\n", 0o600)
}

func TestPublishedGenerationResolutionAndFallback(t *testing.T) {
	root := t.TempDir()
	genA := writeTestGeneration(t, root, "gen-a", true)
	genB := writeTestGeneration(t, root, "gen-b", true)
	if id, dir, note, why := resolvePublishedGeneration(root); why != "" || id != "" || note != "" || dir != "" {
		t.Fatalf("no pointer should keep legacy mode: id=%q dir=%q note=%q why=%q", id, dir, note, why)
	}
	writeTestPointer(t, root, "active", "gen-b")
	writeTestPointer(t, root, "previous", "gen-a")
	if id, dir, note, why := resolvePublishedGeneration(root); why != "" || note != "" || id != "gen-b" || dir != genB {
		t.Fatalf("active generation: id=%q dir=%q note=%q why=%q", id, dir, note, why)
	}
	// An incomplete active generation must fall back to the previous complete
	// pair with a warning, never fail the daily instance while a build runs.
	if err := os.Remove(filepath.Join(genB, "trich-host")); err != nil {
		t.Fatal(err)
	}
	id, dir, note, why := resolvePublishedGeneration(root)
	if why != "" || id != "gen-a" || dir != genA || !strings.Contains(note, "previous complete generation gen-a") {
		t.Fatalf("fallback generation: id=%q dir=%q note=%q why=%q", id, dir, note, why)
	}
	if got := activeGenerationLauncher(root); got != filepath.Join(genA, "trich") {
		t.Fatalf("fallback restart launcher = %q", got)
	}
	// Invalid pointer values are ignored for fallback as well.
	writeTestPointer(t, root, "active", "../outside")
	if id, dir, _, why := resolvePublishedGeneration(root); why != "" || id != "gen-a" || dir != genA {
		t.Fatalf("invalid active pointer fallback: id=%q dir=%q why=%q", id, dir, why)
	}
	// No complete generation remains: fail closed with a build command hint.
	writeTestPointer(t, root, "previous", "../../also-bad")
	id, dir, note, why = resolvePublishedGeneration(root)
	if id != "" || dir != "" || note != "" || !strings.Contains(why, "no complete build generation") ||
		!strings.Contains(why, "bin/trich-merge-build") {
		t.Fatalf("broken generations should fail closed: id=%q dir=%q note=%q why=%q", id, dir, note, why)
	}
	if got := activeGenerationLauncher(root); got != "" {
		t.Fatalf("broken generations restart launcher = %q", got)
	}
}

func TestGenerationConfigUsesPublishedPairWithoutToolchain(t *testing.T) {
	root := t.TempDir()
	genDir := writeTestGeneration(t, root, "gen-new", true)
	writeTestPointer(t, root, "active", "gen-new")
	// Source files newer than any working-tree binaries and no Go toolchain:
	// the complete published pair must still pass host/service preflight.
	logic := filepath.Join(root, "logic-go")
	writeFileTest(t, filepath.Join(logic, "go.mod"), "module trich\n", 0o600)
	writeFileTest(t, filepath.Join(logic, "Makefile"), "all:\n", 0o600)
	writeFileTest(t, filepath.Join(logic, "a.go"), "package x\n", 0o600)
	writeFileTest(t, filepath.Join(root, "host-wayland", "Makefile"), "all:\n", 0o600)
	old := time.Now().Add(-24 * time.Hour)
	writeFileTest(t, filepath.Join(logic, ".build", "trich-service"), "#!/bin/sh\n", 0o755)
	writeFileTest(t, filepath.Join(root, "host-wayland", "trich-host"), "#!/bin/sh\n", 0o755)
	_ = os.Chtimes(filepath.Join(logic, ".build", "trich-service"), old, old)
	_ = os.Chtimes(filepath.Join(root, "host-wayland", "trich-host"), old, old)
	future := time.Now().Add(time.Hour)
	_ = os.Chtimes(filepath.Join(logic, "a.go"), future, future)
	cfg := resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go", "PATH": "/usr/bin:/bin"}, filepath.Join(genDir, "trich"))
	if cfg.repoRoot != root || cfg.generationID != "gen-new" || cfg.generationDir != genDir {
		t.Fatalf("generation config not resolved: repo=%q id=%q dir=%q", cfg.repoRoot, cfg.generationID, cfg.generationDir)
	}
	if cfg.hostBin != filepath.Join(genDir, "trich-host") ||
		cfg.serviceBin != filepath.Join(genDir, "trich-service") ||
		cfg.serviceWrapper != cfg.serviceBin {
		t.Fatalf("generation paths not paired: host=%q service=%q wrapper=%q", cfg.hostBin, cfg.serviceBin, cfg.serviceWrapper)
	}
	if err := servicePreflight(cfg); err != nil {
		t.Fatalf("generation service preflight: %v", err)
	}
	if _, err := buildHost(cfg, &launcherState{stderr: &bytes.Buffer{}}); err != nil {
		t.Fatalf("generation host build/preflight: %v", err)
	}
	var doc bytes.Buffer
	if _, err := doctorCmd(cfg, &doc, &bytes.Buffer{}); err != nil {
		t.Fatalf("doctor: %v", err)
	}
	if !strings.Contains(doc.String(), "build generation: active gen-new") ||
		strings.Contains(doc.String(), "service binary is stale") ||
		strings.Contains(doc.String(), "host binary is stale") {
		t.Fatalf("doctor generation output:\n%s", doc.String())
	}
	// Legacy launcher path resolution also selects the active published pair.
	legacyCfg := resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go"}, filepath.Join(root, "logic-go", ".build", "trich"))
	if legacyCfg.generationID != "gen-new" || legacyCfg.serviceBin != filepath.Join(genDir, "trich-service") {
		t.Fatalf("legacy launcher did not select active generation: %+v", legacyCfg)
	}
}

func TestGenerationRestartTargetAndFallbackConfig(t *testing.T) {
	root := t.TempDir()
	genOld := writeTestGeneration(t, root, "gen-old", true)
	genNew := writeTestGeneration(t, root, "gen-new", true)
	writeTestPointer(t, root, "active", "gen-new")
	writeTestPointer(t, root, "previous", "gen-old")
	if got := launcherRestartPathFor(filepath.Join(genOld, "trich")); got != filepath.Join(genNew, "trich") {
		t.Fatalf("restart target = %q, want active gen-new", got)
	}
	if err := os.Remove(filepath.Join(genNew, "trich-service")); err != nil {
		t.Fatal(err)
	}
	if got := launcherRestartPathFor(filepath.Join(genOld, "trich")); got != filepath.Join(genOld, "trich") {
		t.Fatalf("restart target with incomplete active = %q, want previous/self gen-old", got)
	}
	cfg := resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go"}, filepath.Join(root, "logic-go", ".build", "trich"))
	if cfg.generationID != "gen-old" || !strings.Contains(cfg.generationNote, "previous complete generation gen-old") {
		t.Fatalf("fallback config: id=%q note=%q err=%q", cfg.generationID, cfg.generationNote, cfg.generationError)
	}
	if err := os.Remove(filepath.Join(genOld, "trich-host")); err != nil {
		t.Fatal(err)
	}
	writeTestPointer(t, root, "previous", "missing-gen")
	cfg = resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go"}, filepath.Join(root, "logic-go", ".build", "trich"))
	if cfg.generationError == "" || !strings.Contains(cfg.generationError, "no complete build generation") {
		t.Fatalf("broken generation config should carry error: %q", cfg.generationError)
	}
}

func TestHostEnvExposesGenerationIndicatorContext(t *testing.T) {
	root := t.TempDir()
	genDir := writeTestGeneration(t, root, "gen-a", true)
	writeTestPointer(t, root, "active", "gen-a")
	cfg := resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go"}, filepath.Join(genDir, "trich"))
	env := hostEnv(cfg)
	foundID, foundRoot := false, false
	for _, kv := range env {
		if kv == "TRICH_BUILD_GENERATION_ID=gen-a" {
			foundID = true
		}
		if kv == "TRICH_BUILD_GENERATION_ROOT="+filepath.Join(root, ".build", "trich-generations") {
			foundRoot = true
		}
	}
	if !foundID || !foundRoot {
		t.Fatalf("host env missing generation indicator context: id=%t root=%t env=%v", foundID, foundRoot, env)
	}
	legacy := resolveLauncherConfig(&parsedArgs{cmd: "launch"}, map[string]string{"GO": "/nonexistent/go"}, filepath.Join(root, "logic-go", ".build", "trich"))
	for _, kv := range legacy.env {
		if strings.HasPrefix(kv, "TRICH_BUILD_GENERATION_") {
			t.Fatalf("legacy env unexpectedly has generation context: %q", kv)
		}
	}
}
