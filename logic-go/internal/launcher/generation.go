package launcher

import (
	"os"
	"path/filepath"
	"strings"
)

// Published build generations live under <repo>/.build/trich-generations.
// The active/previous files hold generation ids; each generation directory is
// an immutable, complete launcher+service+host trio published by
// bin/trich-merge-build only after both builds validated. Launch and restart
// prefer the active complete generation so a merge or an in-progress rebuild
// can never strand the daily instance on stale/missing working-tree binaries.

const generationRootRel = ".build/trich-generations"

func validGenerationID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

func readGenerationPointer(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func validGenerationDir(genRoot, id string) bool {
	if !validGenerationID(id) {
		return false
	}
	dir := filepath.Join(genRoot, id)
	return executableFile(filepath.Join(dir, "trich")) &&
		executableFile(filepath.Join(dir, "trich-service")) &&
		executableFile(filepath.Join(dir, "trich-host"))
}

// generationFromExe recognises <repo>/.build/trich-generations/<id>/trich
// and returns the generation id/directory and repository root.
func generationFromExe(exe string) (id, dir, root string, ok bool) {
	if exe == "" {
		return "", "", "", false
	}
	abs := absClean(exe)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	if filepath.Base(abs) != "trich" {
		return "", "", "", false
	}
	dir = filepath.Dir(abs)
	genRoot := filepath.Dir(dir)
	if filepath.Base(genRoot) != "trich-generations" {
		return "", "", "", false
	}
	buildDir := filepath.Dir(genRoot)
	if filepath.Base(buildDir) != ".build" {
		return "", "", "", false
	}
	id = filepath.Base(dir)
	return id, dir, filepath.Dir(buildDir), true
}

// resolvePublishedGeneration selects the active complete generation for a
// repository. A missing pointer keeps the legacy working-tree path (first
// install/tests). A present but broken active pointer falls back to the
// previous complete generation with a notice, and fails closed when none is
// usable.
func resolvePublishedGeneration(repoRoot string) (id, dir, note, why string) {
	if repoRoot == "" {
		return "", "", "", ""
	}
	genRoot := filepath.Join(repoRoot, generationRootRel)
	activePath := filepath.Join(genRoot, "active")
	if _, err := os.Stat(activePath); err != nil {
		if os.IsNotExist(err) {
			return "", "", "", ""
		}
		return "", "", "", "cannot inspect build generation pointer " + activePath + ": " + errText(err)
	}
	active := readGenerationPointer(activePath)
	if validGenerationDir(genRoot, active) {
		return active, filepath.Join(genRoot, active), "", ""
	}
	previous := readGenerationPointer(filepath.Join(genRoot, "previous"))
	if validGenerationDir(genRoot, previous) && previous != active {
		return previous, filepath.Join(genRoot, previous),
			"active build generation " + active + " is missing/incomplete; starting previous complete generation " + previous + "", ""
	}
	return "", "", "", "no complete build generation is available under " + genRoot +
		" (run bin/trich-merge-build in the dev container)"
}

// activeGenerationLauncher returns the launcher path for the current active
// (or previous complete) published generation, or "" when generations are
// not in use. Restart re-execs this path so a completed publish is picked up.
func activeGenerationLauncher(repoRoot string) string {
	_, dir, _, why := resolvePublishedGeneration(repoRoot)
	if why != "" || dir == "" {
		return ""
	}
	exe := filepath.Join(dir, "trich")
	if executableFile(exe) {
		return exe
	}
	return ""
}
