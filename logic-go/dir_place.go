package logic

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

func (s *contextService) profileRootsActive() bool {
	return s != nil && s.profileConfig != nil && len(s.profileConfig.Roots) > 0
}

func (s *contextService) dirWorkAbs() string {
	work := "."
	if s != nil && s.core != nil && s.core.WorkRoot != "" {
		work = s.core.WorkRoot
	}
	abs, err := filepath.Abs(work)
	if err != nil {
		return filepath.Clean(work)
	}
	return filepath.Clean(abs)
}

func pathDepthCount(p string) int {
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "/" || clean == "." {
		return 0
	}
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		return 0
	}
	return strings.Count(clean, "/") + 1
}

func splitAbsPathSegments(p string) []string {
	slash := filepath.ToSlash(p)
	slash = strings.TrimPrefix(slash, "/")
	if slash == "" {
		return nil
	}
	return strings.Split(slash, "/")
}

// resolveCanonicalAllowMissing resolves symlinks in every existing component
// and appends missing trailing components lexically. It fails on symlink loops
// or unreadable components so callers can reject escapes deterministically.
func resolveCanonicalAllowMissing(abs string) (string, bool) {
	if abs == "" || servicePathHasControl(abs) {
		return "", false
	}
	if filepath.IsAbs(abs) == false {
		converted, err := filepath.Abs(abs)
		if err != nil {
			return "", false
		}
		abs = converted
	}
	abs = filepath.Clean(abs)
	if abs == "/" {
		return "/", true
	}
	queue := splitAbsPathSegments(abs)
	cur := "/"
	links := 0
	for len(queue) > 0 {
		seg := queue[0]
		queue = queue[1:]
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, seg)
		fi, err := os.Lstat(next)
		if err != nil {
			if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
				rest := append([]string{next}, queue...)
				clean := filepath.Clean(filepath.Join(rest...))
				if filepath.IsAbs(clean) == false {
					return "", false
				}
				return clean, true
			}
			return "", false
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			links++
			if links > 40 {
				return "", false
			}
			target, lerr := os.Readlink(next)
			if lerr != nil {
				return "", false
			}
			var targetPath string
			if filepath.IsAbs(target) {
				targetPath = target
			} else {
				targetPath = cur + "/" + target
			}
			parts := strings.Split(strings.TrimPrefix(filepath.ToSlash(targetPath), "/"), "/")
			queue = append(parts, queue...)
			cur = "/"
			continue
		}
		cur = next
	}
	return filepath.Clean(cur), true
}

// dirRootBoundary returns the deepest configured place/root containing abs, or
// the context WorkRoot as fallback. Both paths are compared after symlink
// resolution so a link pointing outside every configured root never matches.
func (s *contextService) dirRootBoundary(abs string) (string, bool) {
	canon, ok := resolveCanonicalAllowMissing(abs)
	if ok == false {
		return "", false
	}
	if s.profileRootsActive() {
		best := ""
		bestDepth := -1
		for _, rawRoot := range s.profileConfig.Roots {
			if normalizeProfileConfigPathValid(rawRoot) == false {
				continue
			}
			rootCanon, rok := resolveCanonicalAllowMissing(rawRoot)
			if rok == false || pathInsideRoot(rootCanon, canon) == false {
				continue
			}
			depth := pathDepthCount(rootCanon)
			if depth > bestDepth || (depth == bestDepth && rootCanon < best) {
				best = rootCanon
				bestDepth = depth
			}
		}
		if best != "" {
			return best, true
		}
	}
	work := s.dirWorkAbs()
	workCanon, wok := resolveCanonicalAllowMissing(work)
	if wok == false {
		workCanon = work
	}
	if pathInsideRoot(workCanon, canon) {
		return workCanon, true
	}
	return "", false
}

func normalizeProfileConfigPathValid(raw string) bool {
	_, ok := normalizeProfileConfigPath(raw)
	return ok
}

// normalizeDirPathWithParent normalizes a Dir path attempt while preserving
// absolute paths and leading `..` traversal. Base roots are defaults, not
// security boundaries.
func normalizeDirPathWithParent(raw string) (string, error) {
	if raw == "" {
		raw = "."
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return "", fmt.Errorf("invalid directory path")
		}
	}
	if len(raw) >= 2 && isAlphaASCII(raw[0]) && raw[1] == ':' {
		return "", fmt.Errorf("invalid directory path")
	}
	clean := path.Clean(filepath.ToSlash(raw))
	if clean == "" {
		clean = "."
	}
	return clean, nil
}

func (s *contextService) normalizeDirPathFor(raw string) (string, error) {
	return normalizeDirPath(raw)
}

func dirRelPathSegmentsValid(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") {
		return false
	}
	if len(rel) >= 2 && rel[1] == ':' {
		return false
	}
	if rel == "." {
		return true
	}
	seenNormal := false
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." {
			return false
		}
		if seg == ".." {
			if seenNormal {
				return false
			}
			continue
		}
		seenNormal = true
	}
	return true
}

func (s *contextService) dirConfineProfile(relNorm string) (string, bool, error) {
	return s.dirConfine(relNorm)
}

func (s *contextService) dirReadEntries(rel string) ([]dirEntry, error) {
	entries, _, err := s.dirReadEntriesBudget(rel, 0, 0)
	return entries, err
}

// dirReadEntriesBudget is dirReadEntries with optional bounded work. When a
// budget is exceeded it returns complete=false and no partial entries.
func (s *contextService) dirReadEntriesBudget(rel string, entryBudget int, durBudget time.Duration) ([]dirEntry, bool, error) {
	return s.dirReadEntriesBudgetCancel(rel, entryBudget, durBudget, nil)
}

func (s *contextService) dirReadEntriesBudgetCancel(rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) ([]dirEntry, bool, error) {
	if isSamplesAliasPath(rel) {
		entries, err := s.samplesAliasEntries()
		return entries, true, err
	}
	if isHomeAliasPath(rel) {
		return s.homeAliasEntriesBudgetCancel(rel, entryBudget, durBudget, cancel)
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	full, complete, err := readDirEntriesBudgetCancel(workRoot, rel, entryBudget, durBudget, cancel)
	if complete == false && entryBudget > 0 && err == nil {
		return nil, false, nil
	}
	return full, complete, err
}

func (s *contextService) dirParentInfo(rel string) (string, bool) {
	parent := dirParentPath(rel)
	if parent == "" {
		if (rel == "." || rel == "") && s.profileRootsActive() {
			return "..", true
		}
		return "", false
	}
	return parent, true
}

func (s *contextService) dirBoundaryForRel(rel string) (string, bool) {
	workAbs := s.dirWorkAbs()
	abs := filepath.Clean(filepath.Join(workAbs, filepath.FromSlash(rel)))
	return s.dirRootBoundary(abs)
}

func (s *contextService) dirTargetWithinBoundary(rel, boundaryRoot string) bool {
	if boundaryRoot == "" {
		return false
	}
	workAbs := s.dirWorkAbs()
	abs := filepath.Clean(filepath.Join(workAbs, filepath.FromSlash(rel)))
	canon, ok := resolveCanonicalAllowMissing(abs)
	if ok == false {
		return false
	}
	return pathInsideRoot(boundaryRoot, canon)
}

func (s *contextService) dirUpdateParent(d *dirViewState) {
	if d == nil {
		return
	}
	if isSamplesAliasPath(d.Path) {
		d.parentSet = true
		d.parentPath = ""
		d.hasParent = false
		return
	}
	if isHomeAliasPath(d.Path) {
		parent, ok := homeAliasParentPath(d.Path)
		d.parentSet = true
		d.parentPath = parent
		d.hasParent = ok
		if ok == false {
			d.parentPath = ""
		}
		return
	}
	parent, ok := s.dirParentInfo(d.Path)
	d.parentSet = true
	d.parentPath = parent
	d.hasParent = ok
	if ok == false {
		d.parentPath = ""
	}
}

func dirStateParent(d *dirViewState) (string, bool) {
	if d == nil {
		return "", false
	}
	if d.parentSet {
		return d.parentPath, d.hasParent
	}
	parent := dirParentPath(d.Path)
	if parent == "" {
		return "", false
	}
	return parent, true
}

func (s *contextService) normalizeRevealPathFor(raw string) (string, error) {
	if isHomeAliasPath(raw) {
		return normalizeHomeAliasPath(raw)
	}
	if raw == "" {
		return "", newDirOpErr("invalid_path", "path is required")
	}
	if len(raw) >= 2 && isAlphaASCII(raw[0]) && raw[1] == ':' {
		return "", newDirOpErr("invalid_path", "drive-like paths are not allowed")
	}
	for _, r := range raw {
		if r == 0 || r < 0x20 || r == 0x7f {
			return "", newDirOpErr("invalid_path", "path contains NUL or control characters")
		}
	}
	norm, err := normalizeDirPathWithParent(raw)
	if err != nil {
		return "", newDirOpErr("invalid_path", "%s", TruncBytes(err.Error(), 120))
	}
	return norm, nil
}

func (s *contextService) dirValidateMarkPath(raw string) (string, error) {
	if raw == "" {
		return "", newDirOpErr("invalid_path", "path is required")
	}
	if len(raw) >= 2 && isAlphaASCII(raw[0]) && raw[1] == ':' {
		return "", newDirOpErr("invalid_path", "drive-like paths are not allowed")
	}
	for _, r := range raw {
		if r == 0 || r < 0x20 || r == 0x7f {
			return "", newDirOpErr("invalid_path", "path contains NUL or control characters")
		}
	}
	norm, err := normalizeDirPathWithParent(raw)
	if err != nil || norm == "." {
		return "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(raw, 120))
	}
	if _, _, cerr := s.dirConfineProfile(norm); cerr != nil {
		return "", cerr
	}
	return norm, nil
}

func (s *contextService) dirMarkConfined(norm string) bool {
	_, _, err := s.dirConfineProfile(norm)
	return err == nil
}

func (s *contextService) dirSanitizeMarks(marks []string, transform func(string) (string, bool)) []string {
	out := make([]string, 0, len(marks))
	seen := make(map[string]bool, len(marks))
	for _, m := range marks {
		nm := m
		if transform != nil {
			var keep bool
			nm, keep = transform(m)
			if keep == false {
				continue
			}
		}
		norm, err := normalizeDirPathWithParent(nm)
		if err != nil || norm == "." {
			continue
		}
		if s.dirMarkConfined(norm) == false {
			continue
		}
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	sort.Strings(out)
	return out
}

func (s *contextService) dirMarkExists(rel string) bool {
	norm, err := normalizeDirPathWithParent(rel)
	if err != nil || norm == "." {
		return false
	}
	full, exists, cerr := s.dirConfineProfile(norm)
	if cerr != nil || exists == false {
		return false
	}
	_, lerr := os.Lstat(full)
	return lerr == nil
}

func (s *contextService) dirPruneMarks(marks []string) []string {
	return s.dirSanitizeMarks(marks, func(m string) (string, bool) {
		if s.dirMarkExists(m) == false {
			return "", false
		}
		return m, true
	})
}

func (s *contextService) dirParentTarget(d *dirViewState) (string, bool) {
	if d == nil {
		return "", false
	}
	if d.parentSet {
		return d.parentPath, d.hasParent
	}
	parent := dirParentPath(d.Path)
	if parent == "" {
		return ".", false
	}
	return parent, true
}
