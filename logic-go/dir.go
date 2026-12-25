package logic

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type dirEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Size       int64  `json:"size"`
	Mtime      int64  `json:"mtime,omitempty"`
	Mode       uint32 `json:"mode,omitempty"`
	Uid        uint32 `json:"uid,omitempty"`
	Gid        uint32 `json:"gid,omitempty"`
	User       string `json:"user,omitempty"`
	Group      string `json:"group,omitempty"`
	LinkTarget string `json:"link_target,omitempty"`
	LinkBroken bool   `json:"link_broken,omitempty"`
	Hidden     bool   `json:"hidden"`
	Backup     bool   `json:"backup"`
}

var dirIdNames struct {
	once   sync.Once
	users  map[uint32]string
	groups map[uint32]string
}

func dirParseIdFile(path string) map[uint32]string {
	out := map[uint32]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) < 3 || fields[0] == "" {
			continue
		}
		id, perr := strconv.ParseUint(fields[2], 10, 32)
		if perr != nil {
			continue
		}
		if _, exists := out[uint32(id)]; exists == false {
			out[uint32(id)] = fields[0]
		}
	}
	return out
}

func dirUserName(uid uint32) string {
	dirIdNames.once.Do(func() {
		dirIdNames.users = dirParseIdFile("/etc/passwd")
		dirIdNames.groups = dirParseIdFile("/etc/group")
	})
	return dirIdNames.users[uid]
}

func dirGroupName(gid uint32) string {
	dirIdNames.once.Do(func() {
		dirIdNames.users = dirParseIdFile("/etc/passwd")
		dirIdNames.groups = dirParseIdFile("/etc/group")
	})
	return dirIdNames.groups[gid]
}

type dirColumn struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

type dirSelectionInfo struct {
	ID   string `json:"id"`
	Row  int    `json:"row"`
	Path string `json:"path"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

type dirInvalidation struct {
	Mode     string `json:"mode"`
	Revision int    `json:"revision"`
}

type dirListingHeaderSegment struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
}

type dirListingHeader struct {
	Icon     string                    `json:"icon"`
	Path     string                    `json:"path"`
	Segments []dirListingHeaderSegment `json:"segments"`
}

type dirListingState struct {
	Kind         string            `json:"kind"`
	Path         string            `json:"path"`
	Parent       string            `json:"parent,omitempty"`
	Header       *dirListingHeader `json:"header,omitempty"`
	Worktree     string            `json:"worktree"`
	ShowHidden   bool              `json:"show_hidden"`
	ShowBackups  bool              `json:"show_backups"`
	Entries      []dirEntry        `json:"entries"`
	Columns      []dirColumn       `json:"columns"`
	Cursor       int               `json:"cursor"`
	Selection    *dirSelectionInfo `json:"selection,omitempty"`
	Sort         string            `json:"sort"`
	Filter       string            `json:"filter"`
	Marks        []string          `json:"marks"`
	Status       string            `json:"status"`
	Revision     int               `json:"revision"`
	Invalidation dirInvalidation   `json:"invalidation"`

	// Additive windowed v2 listing metadata (omitted from legacy v1). In
	// negotiated windowed v2 Entries is a bounded subset aligned with the
	// active viewport window rows; totals/counts describe the full listing.
	EntriesStart  int `json:"entries_start,omitempty"`
	EntriesTotal  int `json:"entries_total,omitempty"`
	EntriesHidden int `json:"entries_hidden,omitempty"`
	EntriesBackup int `json:"entries_backup,omitempty"`
	EntryDirs     int `json:"entry_dirs,omitempty"`
	EntryFiles    int `json:"entry_files,omitempty"`
	EntryLinks    int `json:"entry_links,omitempty"`
}

type dirViewState struct {
	Path        string
	WorktreeID  string
	ShowHidden  bool
	ShowBackups bool
	Entries     []dirEntry
	Cursor      int
	Sort        string
	Filter      string
	Marks       []string
	History     []string
	Revision    int

	// Unexported canonical absolute filesystem path shown/clicked by the Dir
	// header chrome (derived, never serialized/restored). Alias listings leave
	// it empty and use their bounded virtual alias path.
	headerAbs string

	// Unexported watch/invalidation state (not part of the JSON contract).
	watchSig    string
	watchGen    int
	invalidMode string

	// Parent navigation state is computed by the service; when parentSet is
	// false the legacy lexical parent rule is used.
	parentSet  bool
	parentPath string
	hasParent  bool

	// contentGen advances only when the directory's actual entry content or
	// metadata changes (open/refresh/navigate/watch/file ops/aliases). Cursor,
	// selection, marks, listing revision and invalidMode changes never
	// invalidate derived entries/rows.
	contentGen int

	// Per-view derived caches keyed by contentGen + derivation state (path,
	// visibility, sort, filter, parent), never by global seq or marks/cursor.
	cacheKeyValid    bool
	cacheKey         dirCacheKey
	cachedEntries    []dirEntry
	entryIndexByName map[string]int
	entryIndexByPath map[string]int
	entryHiddenCount int
	entryBackupCount int
	entryDirCount    int
	entryFileCount   int
	entryLinkCount   int
	cachedRows       []viewRowItem
	rowsKeyValid     bool
	rowsKey          dirCacheKey
}

type dirCacheKey struct {
	contentGen  int
	path        string
	sort        string
	filter      string
	showHidden  bool
	showBackups bool
	entries     int
	parentSet   bool
	parentPath  string
	hasParent   bool
}

func dirCacheKeyFor(d *dirViewState) dirCacheKey {
	return dirCacheKey{
		contentGen: d.contentGen, path: d.Path, sort: d.Sort, filter: d.Filter,
		showHidden: d.ShowHidden, showBackups: d.ShowBackups,
		entries:   len(d.Entries),
		parentSet: d.parentSet, parentPath: d.parentPath, hasParent: d.hasParent,
	}
}

// ensureDirCache validates the derived entries cache against the actual
// listing content/derivation key and rebuilds entries + lookup maps/counts
// when needed. Rows are invalidated with the same key.
func ensureDirCache(d *dirViewState) dirCacheKey {
	key := dirCacheKeyFor(d)
	if d.cacheKeyValid && d.cacheKey == key {
		return key
	}
	entries := sortDirEntries(visibleDirEntries(d), d.Sort, d.Filter)
	if entries == nil {
		entries = []dirEntry{}
	}
	d.cachedEntries = entries
	d.entryIndexByName = make(map[string]int, len(entries))
	d.entryIndexByPath = make(map[string]int, len(entries))
	hidden, backup, dirs, files, links := 0, 0, 0, 0, 0
	for i := range entries {
		e := &entries[i]
		if _, exists := d.entryIndexByName[e.Name]; exists == false {
			d.entryIndexByName[e.Name] = i
		}
		if _, exists := d.entryIndexByPath[e.Path]; exists == false {
			d.entryIndexByPath[e.Path] = i
		}
		if e.Hidden {
			hidden++
		}
		if e.Backup {
			backup++
		}
		switch e.Mode & syscall.S_IFMT {
		case syscall.S_IFDIR:
			dirs++
		case syscall.S_IFLNK:
			links++
		default:
			files++
		}
	}
	d.entryHiddenCount = hidden
	d.entryBackupCount = backup
	d.entryDirCount = dirs
	d.entryFileCount = files
	d.entryLinkCount = links
	d.cacheKey = key
	d.cacheKeyValid = true
	d.rowsKeyValid = false
	return key
}

func dirRowCount(d *dirViewState) int {
	if d == nil {
		return 0
	}
	ensureDirCache(d)
	return len(d.cachedEntries)
}

// dirListingHeaderForPath builds the Trich-style breadcrumb metadata for a Dir
// buffer's top chrome header. Segments are entry-only presentation metadata:
// they are never listing rows. For ordinary Dir listings the header shows the
// canonical absolute filesystem path and every segment (root `/` and each
// absolute prefix) is a clickable target sent through normal Dir navigation.
// Bounded `@samples`/`@home` read-only aliases deliberately keep their virtual
// alias path/targets so absolute host alias roots never enter views/logs.
func dirListingHeaderForPath(rel, absPath string) *dirListingHeader {
	header := &dirListingHeader{Icon: "dir", Path: rel, Segments: []dirListingHeaderSegment{}}
	add := func(label, target, kind string) {
		if len(header.Segments) >= dirHeaderMaxSegments {
			return
		}
		header.Segments = append(header.Segments, dirListingHeaderSegment{
			Label: label, Path: target, Kind: kind,
		})
	}
	if isSamplesAliasPath(rel) {
		header.Path = rel
		add(samplesDirAlias, samplesDirAlias, "alias")
		return header
	}
	if isHomeAliasPath(rel) {
		header.Path = rel
		add(homeDirAlias, homeDirAlias, "alias")
		rest := strings.TrimPrefix(rel, homeDirAlias)
		rest = strings.TrimPrefix(rest, "/")
		if rest != "" && rest != "." {
			acc := homeDirAlias
			for _, seg := range strings.Split(rest, "/") {
				if seg == "" || seg == "." {
					continue
				}
				acc += "/" + seg
				add(dirHeaderBoundedLabel(seg), acc, "segment")
			}
		}
		return header
	}
	abs := absPath
	if abs == "" {
		if strings.HasPrefix(rel, "/") {
			abs = rel
		} else if rel == "" || rel == "." {
			abs = "/"
		} else {
			abs = rel
		}
		if !strings.HasPrefix(abs, "/") {
			if converted, err := filepath.Abs(filepath.FromSlash(abs)); err == nil {
				abs = filepath.ToSlash(converted)
			} else {
				abs = "/" + strings.TrimPrefix(filepath.ToSlash(abs), "./")
			}
		}
	}
	abs = filepath.ToSlash(filepath.Clean(filepath.FromSlash(abs)))
	if abs == "" || abs == "." {
		abs = "/"
	}
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	if len(abs) > dirHeaderMaxPathBytes {
		// A listing path this long is not a real bounded filesystem target; keep
		// metadata bounded rather than emitting an unusable click target.
		header.Path = dirHeaderBoundedLabel(abs)
		add("/", "/", "root")
		return header
	}
	header.Path = abs
	add("/", "/", "root")
	if abs == "/" {
		return header
	}
	comps := make([]string, 0, 8)
	for _, seg := range strings.Split(strings.TrimPrefix(abs, "/"), "/") {
		if seg == "" || seg == "." {
			continue
		}
		comps = append(comps, seg)
	}
	skip := 0
	if len(comps) > dirHeaderMaxSegments-1 {
		// Keep root plus the deepest bounded suffix so the current directory and
		// its nearest parent segments stay visible/clickable.
		skip = len(comps) - (dirHeaderMaxSegments - 1)
	}
	acc := ""
	for i, seg := range comps {
		acc += "/" + seg
		if i < skip {
			continue
		}
		add(dirHeaderBoundedLabel(seg), acc, "segment")
	}
	return header
}

const (
	dirHeaderMaxSegments   = 64
	dirHeaderMaxPathBytes  = 4096
	dirHeaderMaxLabelBytes = 256
)

func dirHeaderBoundedLabel(s string) string {
	if len(s) <= dirHeaderMaxLabelBytes {
		return s
	}
	out := make([]byte, 0, dirHeaderMaxLabelBytes)
	for _, r := range s {
		b := []byte(string(r))
		if len(out)+len(b) > dirHeaderMaxLabelBytes-3 {
			break
		}
		out = append(out, b...)
	}
	lbl := string(out) + "..."
	if len(lbl) > dirHeaderMaxLabelBytes {
		lbl = lbl[:dirHeaderMaxLabelBytes]
	}
	return lbl
}

// dirCanonicalAbsPath cleans an absolute path attempt and resolves existing
// symlink components (leaving missing trailing components lexical), matching
// the canonical paths used by root/absolute Dir navigation.
func dirCanonicalAbsPath(abs string) string {
	if abs == "" {
		return ""
	}
	slash := filepath.ToSlash(filepath.Clean(filepath.FromSlash(abs)))
	if !strings.HasPrefix(slash, "/") {
		if converted, err := filepath.Abs(filepath.FromSlash(slash)); err == nil {
			slash = filepath.ToSlash(filepath.Clean(converted))
		}
	}
	if canon, ok := resolveCanonicalAllowMissing(filepath.FromSlash(slash)); ok {
		return filepath.ToSlash(filepath.Clean(canon))
	}
	return slash
}

// dirHeaderAbsPath computes the canonical absolute filesystem path displayed
// by the Dir header for an ordinary listing path. Workspace-relative paths
// resolve against the launch WorkRoot base; absolute paths resolve directly.
// Bounded @samples/@home aliases return "" and keep their virtual alias path.
func (s *contextService) dirHeaderAbsPath(p string) string {
	if isSamplesAliasPath(p) || isHomeAliasPath(p) {
		return ""
	}
	if strings.HasPrefix(p, "/") {
		return dirCanonicalAbsPath(p)
	}
	work := s.dirWorkAbs()
	if canon, ok := resolveCanonicalAllowMissing(filepath.FromSlash(work)); ok {
		work = filepath.ToSlash(filepath.Clean(canon))
	}
	if p == "" {
		p = "."
	}
	joined := filepath.Clean(filepath.Join(filepath.FromSlash(work), filepath.FromSlash(p)))
	return dirCanonicalAbsPath(joined)
}

func dirViewTitle(rel string) string {
	if rel == "." || rel == "" {
		return "Dir ."
	}
	if rel == samplesDirAlias {
		return "Dir samples"
	}
	if isHomeAliasPath(rel) {
		return homeDirViewTitle(rel)
	}
	return "Dir " + rel
}

func normalizeDirPath(raw string) (string, error) {
	return normalizeDirPathWithParent(raw)
}

func readDirEntries(workRoot, rel string) ([]dirEntry, error) {
	entries, _, err := readDirEntriesBudget(workRoot, rel, 0, 0)
	return entries, err
}

// readDirEntriesBudget lists one directory under workRoot with optional entry
// and time budgets. Incomplete budget results return no partial entries.
func readDirEntriesBudget(workRoot, rel string, entryBudget int, durBudget time.Duration) ([]dirEntry, bool, error) {
	return readDirEntriesBudgetCancel(workRoot, rel, entryBudget, durBudget, nil)
}

func readDirEntriesBudgetCancel(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) ([]dirEntry, bool, error) {
	if !pathAttemptOK(rel) {
		return nil, false, newDirOpErr("invalid_path", "invalid directory path: %s", TruncBytes(rel, 120))
	}
	root, err := openConfinedRoot(workRoot)
	if err != nil {
		return nil, false, fmt.Errorf("cannot open directory %s: %s", TruncBytes(rel, 120), StrerrorLike(err))
	}
	defer root.Close()
	entries, complete, err := root.readDirEntriesBudgetCancel(rel, entryBudget, durBudget, cancel)
	if err != nil {
		if errors.Is(err, syscall.ENOTDIR) {
			return nil, false, fmt.Errorf("not a directory: %s", TruncBytes(rel, 120))
		}
		return nil, false, fmt.Errorf("cannot open directory %s: %s", TruncBytes(rel, 120), StrerrorLike(err))
	}
	return entries, complete, nil
}

// dirParentPath returns the canonical parent path attempt for a normalized Dir
// path, or "" when the path has no canonical parent (workspace base ".", root
// "/", and empty). Absolute and workspace-relative paths are distinguished:
// the lexical parent of "/tmp" is "/", while a single workspace component's
// parent is ".".
func dirParentPath(rel string) string {
	if rel == "." || rel == "" || rel == "/" {
		return ""
	}
	if rel == ".." || strings.HasSuffix(rel, "/..") {
		return rel + "/.."
	}
	if strings.HasPrefix(rel, "/") {
		parent := filepath.ToSlash(filepath.Dir(rel))
		if parent == rel {
			return ""
		}
		return parent
	}
	segments := strings.Split(rel, "/")
	if len(segments) == 1 {
		return "."
	}
	return strings.Join(segments[:len(segments)-1], "/")
}

// dirChildPath joins a child entry name onto a normalized listing path without
// producing double slashes for the filesystem root: "/" + "tmp" -> "/tmp" and
// "." + "sub" -> "sub". Workspace-relative and `..` attempts keep their
// existing lexical form.
func dirChildPath(parent, name string) string {
	if parent == "" || parent == "." {
		return name
	}
	if parent == "/" {
		return "/" + name
	}
	return parent + "/" + name
}

// validDirSortMode reports whether mode is an accepted dir sort value.
// Bare legacy values follow Electron Bred's normalization: name/name-asc are
// name ascending, size/size-asc are size ascending, and time/time-desc are
// mtime descending (Electron's default Dir time sort). Explicit -asc/-desc
// suffixes always win.
func validDirSortMode(mode string) bool {
	switch mode {
	case "name", "name-asc", "name-desc",
		"size", "size-asc", "size-desc",
		"time", "time-asc", "time-desc":
		return true
	}
	return false
}

// dirSortField resolves a sort value to its field and descending direction.
// Bare legacy values match Electron Bred: name -> name-asc, size -> size-asc,
// time -> time-desc. Unknown values fall back to legacy name ascending.
func dirSortField(mode string) (string, bool) {
	switch mode {
	case "name", "name-asc":
		return "name", false
	case "name-desc":
		return "name", true
	case "size", "size-asc":
		return "size", false
	case "size-desc":
		return "size", true
	case "time", "time-desc":
		return "time", true
	case "time-asc":
		return "time", false
	}
	return "name", false
}

func dirSortDirection(desc bool) string {
	if desc {
		return "desc"
	}
	return "asc"
}

// canonicalDirSortMode normalizes any accepted sort value to its explicit
// field-direction form (Electron Bred stores the normalized dir.sort value).
func canonicalDirSortMode(mode string) string {
	field, desc := dirSortField(mode)
	return field + "-" + dirSortDirection(desc)
}

// sortDirEntries filters and sorts entries deterministically. Directories and
// files are sorted as one intermingled list by the requested field/direction
// (matching Electron Bred's single co.sort); entry kind never affects order.
// Equal size/mtime keys break ties by entry name ascending then path. Time
// sorting uses entry mtime in Unix nanoseconds.
func sortDirEntries(entries []dirEntry, sortMode, filter string) []dirEntry {
	out := make([]dirEntry, 0, len(entries))
	needle := strings.ToLower(filter)
	for _, e := range entries {
		if needle != "" && !strings.Contains(strings.ToLower(e.Name), needle) {
			continue
		}
		out = append(out, e)
	}
	field, desc := dirSortField(sortMode)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch field {
		case "size":
			if a.Size != b.Size {
				if desc {
					return a.Size > b.Size
				}
				return a.Size < b.Size
			}
		case "time":
			if a.Mtime != b.Mtime {
				if desc {
					return a.Mtime > b.Mtime
				}
				return a.Mtime < b.Mtime
			}
		default:
			if a.Name != b.Name {
				if desc {
					return a.Name > b.Name
				}
				return a.Name < b.Name
			}
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Path < b.Path
	})
	return out
}

func displayDirEntries(d *dirViewState) []dirEntry {
	if d == nil {
		return nil
	}
	ensureDirCache(d)
	return d.cachedEntries
}

// dirEntryHidden/dirEntryBackup match Electron Bred's Dir filtering: names
// starting with "." are hidden and names ending with "~" are backups. Listings
// contain only actual entries (there is no synthetic `..` parent row).
func dirEntryHidden(name string) bool {
	return strings.HasPrefix(name, ".")
}

func dirEntryBackup(name string) bool {
	return strings.HasSuffix(name, "~")
}

func dirNameVisible(name string, showHidden, showBackups bool) bool {
	if dirEntryHidden(name) && showHidden == false {
		return false
	}
	if dirEntryBackup(name) && showBackups == false {
		return false
	}
	return true
}

func dirEntryVisible(e dirEntry, showHidden, showBackups bool) bool {
	hidden := e.Hidden || dirEntryHidden(e.Name)
	backup := e.Backup || dirEntryBackup(e.Name)
	if hidden && showHidden == false {
		return false
	}
	if backup && showBackups == false {
		return false
	}
	return true
}

func filterDirEntriesVisible(entries []dirEntry, showHidden, showBackups bool) []dirEntry {
	out := make([]dirEntry, 0, len(entries))
	for _, e := range entries {
		if dirEntryVisible(e, showHidden, showBackups) {
			out = append(out, e)
		}
	}
	return out
}

func visibleDirEntries(d *dirViewState) []dirEntry {
	if d == nil {
		return nil
	}
	return filterDirEntriesVisible(d.Entries, d.ShowHidden, d.ShowBackups)
}

func dirRelPathVisible(rel string, showHidden, showBackups bool) bool {
	if rel == "" || rel == "." {
		return true
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "." || seg == ".." {
			continue
		}
		if dirEntryHidden(seg) && showHidden == false {
			return false
		}
		if dirEntryBackup(seg) && showBackups == false {
			return false
		}
	}
	return true
}

// visibleDirMarks filters workspace-relative marks to paths whose components
// are currently visible. Hidden marks stay stored (and round-trip through
// restore) but are omitted from the active listing state while filtered.
func visibleDirMarks(d *dirViewState) []string {
	if d == nil {
		return []string{}
	}
	out := make([]string, 0, len(d.Marks))
	for _, m := range d.Marks {
		if dirRelPathVisible(m, d.ShowHidden, d.ShowBackups) {
			out = append(out, m)
		}
	}
	return out
}

func dirEntryRow(e dirEntry, rowIndex int) viewRowItem {
	sizeStr := ""
	if e.Kind != "dir" {
		sizeStr = fmt.Sprintf("%d", e.Size)
	}
	text := e.Name + "  " + e.Kind
	if sizeStr != "" {
		text += "  " + sizeStr
	}
	var actions []map[string]any
	if e.Kind == "dir" {
		actions = []map[string]any{{"op": "dir", "action": "enter", "path": e.Path}}
	} else {
		actions = []map[string]any{
			{"op": "open-file", "path": e.Path, "line": 1, "col": 1},
			{"op": "open-file", "path": e.Path, "line": 1, "col": 1, "open_in": "split"},
		}
	}
	return viewRowItem{
		Row:  rowIndex,
		ID:   "dir:" + e.Name,
		Kind: e.Kind,
		Text: text,
		Cells: []viewCell{
			{Text: e.Name, Kind: "name", X: 0, Cols: len(e.Name)},
			{Text: e.Kind, Kind: "kind", X: len(e.Name) + 2, Cols: len(e.Kind)},
			{Text: sizeStr, Kind: "size", X: len(e.Name) + 2 + len(e.Kind) + 2, Cols: len(sizeStr)},
		},
		Status:  e.Kind,
		Actions: actions,
		Hit:     &viewHitRegion{X: 0, Y: rowIndex, Cols: len(text), Rows: 1},
	}
}

// dirBuildRowAt builds one display row lazily from the cached sorted/filtered
// entries without materializing the full row slice.
func dirBuildRowAt(d *dirViewState, rowIndex int) (viewRowItem, bool) {
	if d == nil || rowIndex < 0 {
		return viewRowItem{}, false
	}
	ensureDirCache(d)
	if rowIndex < 0 || rowIndex >= len(d.cachedEntries) {
		return viewRowItem{}, false
	}
	return dirEntryRow(d.cachedEntries[rowIndex], rowIndex), true
}

func dirDisplayRows(d *dirViewState) []viewRowItem {
	if d == nil {
		return nil
	}
	key := ensureDirCache(d)
	if d.rowsKeyValid && d.rowsKey == key {
		return d.cachedRows
	}
	rows := make([]viewRowItem, 0, len(d.cachedEntries))
	for i, e := range d.cachedEntries {
		rows = append(rows, dirEntryRow(e, i))
	}
	d.cachedRows = rows
	d.rowsKey = key
	d.rowsKeyValid = true
	return rows
}

func buildDirRows(d *dirViewState) []viewRowItem {
	return dirDisplayRows(d)
}

// dirWindowRows builds only the rows in [start, end) for an active windowed
// listing viewport, leaving Cells/Actions/Hit unmaterialized for entries
// outside the window.
func dirWindowRows(d *dirViewState, start, end int) []viewRowItem {
	if d == nil || end <= start {
		return nil
	}
	rows := make([]viewRowItem, 0, end-start)
	for i := start; i < end; i++ {
		r, _ := dirBuildRowAt(d, i)
		rows = append(rows, r)
	}
	return rows
}

// dirEntryRangeForRows maps a row window [startRow, endRow) to the aligned
// entry index range. Dir rows are entry-only (the path header is chrome).
func dirEntryRangeForRows(d *dirViewState, startRow, endRow int) (int, int) {
	if d == nil {
		return 0, 0
	}
	entries := displayDirEntries(d)
	start := startRow
	end := endRow
	if start < 0 {
		start = 0
	}
	if end < 0 {
		end = 0
	}
	if start > len(entries) {
		start = len(entries)
	}
	if end > len(entries) {
		end = len(entries)
	}
	if end < start {
		end = start
	}
	return start, end
}

// dirWindowEntries returns the aligned bounded entry slice for row window
// [startRow, endRow) without mutating cached slices.
func dirWindowEntries(d *dirViewState, startRow, endRow int) ([]dirEntry, int) {
	entries := displayDirEntries(d)
	start, end := dirEntryRangeForRows(d, startRow, endRow)
	if end <= start {
		return []dirEntry{}, start
	}
	return entries[start:end], start
}

func buildDirListing(d *dirViewState, windowed bool, windowEntries []dirEntry, entriesStart int) *dirListingState {
	entries := displayDirEntries(d)
	if entries == nil {
		entries = []dirEntry{}
	}
	rowCount := len(entries)
	cursor := d.Cursor
	if cursor < 0 {
		cursor = 0
	}
	if rowCount > 0 && cursor >= rowCount {
		cursor = rowCount - 1
	}
	if rowCount == 0 {
		cursor = 0
	}
	marks := visibleDirMarks(d)
	mode := d.invalidMode
	if mode == "" {
		mode = "refresh"
	}
	parentPath, hasParent := dirStateParent(d)
	if hasParent == false {
		parentPath = ""
	}
	listing := &dirListingState{
		Kind:        "dir",
		Path:        d.Path,
		Parent:      parentPath,
		Header:      dirListingHeaderForPath(d.Path, d.headerAbs),
		Worktree:    "workspace-0",
		ShowHidden:  d.ShowHidden,
		ShowBackups: d.ShowBackups,
		Entries:     entries,
		Columns: []dirColumn{
			{Key: "name", Title: "Name"},
			{Key: "kind", Title: "Kind"},
			{Key: "size", Title: "Size"},
		},
		Cursor:   cursor,
		Sort:     d.Sort,
		Filter:   d.Filter,
		Marks:    marks,
		Revision: d.Revision,
		Invalidation: dirInvalidation{
			Mode:     mode,
			Revision: d.Revision,
		},
	}
	listing.Status = fmt.Sprintf("%d entries", len(entries))
	if windowed {
		if windowEntries == nil {
			windowEntries = []dirEntry{}
		}
		listing.Entries = windowEntries
		listing.EntriesStart = entriesStart
		listing.EntriesTotal = len(entries)
		listing.EntriesHidden = d.entryHiddenCount
		listing.EntriesBackup = d.entryBackupCount
		listing.EntryDirs = d.entryDirCount
		listing.EntryFiles = d.entryFileCount
		listing.EntryLinks = d.entryLinkCount
	}
	if rowCount > 0 && cursor >= 0 && cursor < rowCount {
		e := entries[cursor]
		sel := &dirSelectionInfo{Row: cursor, ID: "dir:" + e.Name, Kind: e.Kind, Path: d.Path}
		if e.Kind == "dir" || e.Kind == "file" {
			sel.Path = e.Path
		}
		if windowed {
			sel.Name = e.Name
		}
		listing.Selection = sel
	}
	return listing
}

func buildDirSurface(d *dirViewState) ([]viewRowItem, *dirListingState) {
	rows := dirDisplayRows(d)
	listing := buildDirListing(d, false, nil, 0)
	return rows, listing
}

func dirSurfaceActions(rel string) []map[string]any {
	return []map[string]any{
		{"op": "dir", "action": "move", "label": "Move selection"},
		{"op": "dir", "action": "select", "label": "Select row"},
		{"op": "dir", "action": "open", "label": "Open selected"},
		{"op": "dir", "action": "up", "label": "Up"},
		{"op": "dir", "action": "back", "label": "Back"},
		{"op": "dir", "action": "refresh", "label": "Refresh"},
		{"op": "dir", "action": "show-hidden", "label": "Show hidden"},
		{"op": "dir", "action": "show-backups", "label": "Show backups"},
		{"op": "open-dir", "path": rel, "label": "Reload directory"},
	}
}

func (s *contextService) dirApplyRefreshEntries(rec *serviceViewRec, entries []dirEntry) {
	d := rec.Dir
	s.dirUpdateParent(d)
	d.Entries = entries
	d.contentGen++
	d.Revision++
	d.invalidMode = "refresh"
	s.dirWatchBaseline(rec)
	rec.Title = dirViewTitle(d.Path)
	rows := dirRowCount(d)
	if rows == 0 {
		d.Cursor = 0
	} else if d.Cursor >= rows {
		d.Cursor = rows - 1
	}
	if d.Cursor < 0 {
		d.Cursor = 0
	}
}

func (s *contextService) dirRefresh(rec *serviceViewRec) error {
	d := rec.Dir
	if d == nil {
		return fmt.Errorf("not a listing view")
	}
	if isSamplesAliasPath(d.Path) {
		entries, err := s.samplesAliasEntries()
		if err != nil {
			return newDirOpErr("event_failed", "cannot read samples directory")
		}
		d.Entries = entries
		d.contentGen++
		d.Revision++
		d.invalidMode = "refresh"
		rec.Title = "Dir samples"
		rows := dirRowCount(d)
		if rows == 0 {
			d.Cursor = 0
		} else if d.Cursor >= rows {
			d.Cursor = rows - 1
		}
		if d.Cursor < 0 {
			d.Cursor = 0
		}
		return nil
	}
	entries, err := s.dirReadEntries(d.Path)
	if err != nil {
		return err
	}
	s.dirApplyRefreshEntries(rec, entries)
	return nil
}

// dirNavigatePrepare performs the path validation/confine checks for a target
// directory without reading its entries, so the filesystem read can be handed
// to the async worker.
func (s *contextService) dirNavigatePrepare(d *dirViewState, newPath string) (string, error) {
	if d == nil {
		return "", fmt.Errorf("not a listing view")
	}
	if isSamplesAliasPath(d.Path) {
		if newPath == d.Path {
			return d.Path, nil
		}
		return "", newDirOpErr("invalid_path", "samples directory is read-only")
	}
	if isHomeAliasPath(d.Path) || isHomeAliasPath(newPath) {
		if !isHomeAliasPath(newPath) {
			return "", newDirOpErr("invalid_path", "invalid directory path")
		}
		norm, err := normalizeHomeAliasPath(newPath)
		if err != nil {
			return "", err
		}
		if s.homeAliasDirConfined(norm) == false {
			return "", newDirOpErr("invalid_path", "invalid home directory path: %s", TruncBytes(norm, 120))
		}
		return norm, nil
	}
	norm, err := s.normalizeDirPathFor(newPath)
	if err != nil {
		return "", err
	}
	if !pathAttemptOK(norm) {
		return "", newDirOpErr("invalid_path", "invalid directory path: %s", TruncBytes(norm, 120))
	}
	return norm, nil
}

func (s *contextService) dirApplyNavigateEntries(rec *serviceViewRec, norm string, entries []dirEntry, pushHistory bool) {
	d := rec.Dir
	if pushHistory && d.Path != norm {
		d.History = append(d.History, d.Path)
		if len(d.History) > 32 {
			d.History = d.History[len(d.History)-32:]
		}
	}
	old := d.Path
	d.Path = norm
	d.headerAbs = s.dirHeaderAbsPath(norm)
	delete(s.vm.byDirPath, old)
	s.vm.byDirPath[norm] = rec
	s.dirUpdateParent(d)
	rec.Title = dirViewTitle(norm)
	d.Entries = entries
	d.contentGen++
	d.Cursor = 0
	d.Revision++
	d.invalidMode = "refresh"
	s.dirWatchBaseline(rec)
}

func (s *contextService) dirNavigate(rec *serviceViewRec, newPath string, pushHistory bool) error {
	d := rec.Dir
	if d == nil {
		return fmt.Errorf("not a listing view")
	}
	norm, err := s.dirNavigatePrepare(d, newPath)
	if err != nil {
		return err
	}
	entries, err := s.dirReadEntries(norm)
	if err != nil {
		return err
	}
	s.dirApplyNavigateEntries(rec, norm, entries, pushHistory)
	return nil
}

// deferDirRefresh reads the current listing asynchronously when large and
// applies it before invoking cont on the service loop.
func (s *contextService) deferDirRefresh(rec *serviceViewRec, cont func(error)) {
	d := rec.Dir
	if d == nil {
		cont(fmt.Errorf("not a listing view"))
		return
	}
	if isSamplesAliasPath(d.Path) {
		cont(s.dirRefresh(rec))
		return
	}
	s.dirReadMaybeAsync(d.Path, func(entries []dirEntry, err error) {
		if err != nil {
			cont(err)
			return
		}
		s.dirApplyRefreshEntries(rec, entries)
		cont(nil)
	})
}

func (s *contextService) deferDirNavigate(rec *serviceViewRec, norm string, pushHistory bool, cont func(error)) {
	s.dirReadMaybeAsync(norm, func(entries []dirEntry, err error) {
		if err != nil {
			cont(err)
			return
		}
		s.dirApplyNavigateEntries(rec, norm, entries, pushHistory)
		cont(nil)
	})
}

func (s *contextService) deferDirSetVisibility(rec *serviceViewRec, showHidden, showBackups bool, cont func(error)) {
	if rec == nil || rec.Dir == nil {
		cont(newDirOpErr("event_failed", "not a listing view"))
		return
	}
	d := rec.Dir
	oldHidden, oldBackups := d.ShowHidden, d.ShowBackups
	selID, selPath := dirSelectedIdentity(d)
	d.ShowHidden = showHidden
	d.ShowBackups = showBackups
	s.deferDirRefresh(rec, func(err error) {
		if err != nil {
			d.ShowHidden = oldHidden
			d.ShowBackups = oldBackups
			cont(err)
			return
		}
		dirRestoreSelection(d, selID, selPath)
		cont(nil)
	})
}

func (s *contextService) dirSelectedRow(d *dirViewState) (viewRowItem, bool) {
	rowCount := dirRowCount(d)
	if rowCount == 0 {
		return viewRowItem{}, false
	}
	i := d.Cursor
	if i < 0 {
		i = 0
	}
	if i >= rowCount {
		i = rowCount - 1
	}
	return dirBuildRowAt(d, i)
}

func dirSelectedIdentity(d *dirViewState) (string, string) {
	if d == nil {
		return "", ""
	}
	rowCount := dirRowCount(d)
	if rowCount == 0 {
		return "", ""
	}
	i := d.Cursor
	if i < 0 {
		i = 0
	}
	if i >= rowCount {
		i = rowCount - 1
	}
	entries := displayDirEntries(d)
	if i < 0 || i >= len(entries) {
		return "", ""
	}
	e := entries[i]
	return "dir:" + e.Name, e.Path
}

func dirRestoreSelection(d *dirViewState, selID, selPath string) {
	if d == nil {
		return
	}
	_ = selID
	if selPath != "" && selectDirEntryByPath(d, selPath) {
		return
	}
	clampDirCursor(d)
}

// dirSetVisibility applies show-hidden/show-backups flags, refreshes the
// listing (so entries that were filtered out are re-read and the watcher
// baseline uses the new visibility), and preserves the selected row when it is
// still visible. Errors leave flags and listing untouched.
func (s *contextService) dirSetVisibility(rec *serviceViewRec, showHidden, showBackups bool) error {
	var outErr error
	s.deferDirSetVisibility(rec, showHidden, showBackups, func(err error) {
		outErr = err
	})
	return outErr
}

func (s *contextService) handleOpenDir(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	rawPath := "."
	if v := jsonGet(req, "path"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "open-dir path must be a string", audit, nil)
			return
		}
		rawPath = v.Str
	}
	if isHomeAliasPath(rawPath) {
		norm, nerr := normalizeHomeAliasPath(rawPath)
		if nerr != nil {
			code, msg := dirOpErrorCode(nerr)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		if s.homeAliasDirConfined(norm) == false {
			s.respondError(id, "invalid_path",
				"invalid home directory path: "+TruncBytes(norm, 120), audit, nil)
			return
		}
		replaceAlias := false
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
				return
			}
			replaceAlias = v.Boolean
		}
		if openInAlias := jsonGet(req, "open_in"); openInAlias != nil && openInAlias.Kind != JSONNull {
			if openInAlias.Kind != JSONString || openInAlias.Str != "current" {
				s.respondError(id, "invalid_request", "open_in must be current", audit, nil)
				return
			}
		}
		if s.openHomeAliasDir(req, id, audit, norm, replaceAlias) {
			return
		}
		s.respondError(id, "event_failed", "home directory unavailable", audit, nil)
		return
	}
	if isSamplesAliasPath(rawPath) {
		replaceAlias := false
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
				return
			}
			replaceAlias = v.Boolean
		}
		openInAlias := "current"
		if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
				s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
				return
			}
			openInAlias = v.Str
		}
		if openInAlias != "current" {
			s.respondError(id, "event_failed", "cannot split samples directory", audit, nil)
			return
		}
		revealAlias := ""
		if v := jsonGet(req, "reveal"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "open-dir reveal must be a string", audit, nil)
				return
			}
			rn, rerr := s.normalizeRevealPathFor(v.Str)
			if rerr != nil {
				code, msg := dirOpErrorCode(rerr)
				s.respondError(id, code, msg, audit, nil)
				return
			}
			if isSamplesAliasPath(rn) {
				revealAlias = rn
			}
		}
		if s.openSamplesAliasDir(req, id, audit, rawPath, replaceAlias, revealAlias) {
			return
		}
		s.respondError(id, "event_failed", "samples directory unavailable", audit, nil)
		return
	}
	resolvedPath, _, baseCode, baseMsg := s.requestPathAttempt(req, rawPath)
	if baseCode != "" {
		s.respondError(id, baseCode, baseMsg, audit, nil)
		return
	}
	norm, err := s.normalizeDirPathFor(resolvedPath)
	if err != nil {
		s.respondError(id, "event_failed", err.Error(), audit, nil)
		return
	}
	if !pathAttemptOK(norm) {
		s.respondError(id, "event_failed",
			"invalid directory path: "+TruncBytes(norm, 120), audit, nil)
		return
	}
	openIn := "current"
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
			return
		}
		openIn = v.Str
	}
	orientation := "vertical"
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit, nil)
			return
		}
		orientation = v.Str
	}
	replace := false
	if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
			return
		}
		replace = v.Boolean
	}
	showHiddenArg, err := dirReqOptBoolPtr(req, "show_hidden")
	if err != nil {
		code, msg := dirOpErrorCode(err)
		s.respondError(id, code, msg, audit, nil)
		return
	}
	showBackupsArg, err := dirReqOptBoolPtr(req, "show_backups")
	if err != nil {
		code, msg := dirOpErrorCode(err)
		s.respondError(id, code, msg, audit, nil)
		return
	}
	revealNorm := ""
	if v := jsonGet(req, "reveal"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "open-dir reveal must be a string", audit, nil)
			return
		}
		rnorm, rerr := s.normalizeRevealPathFor(v.Str)
		if rerr != nil {
			code, msg := dirOpErrorCode(rerr)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		_, rexists, rerr := s.dirConfine(rnorm)
		if rerr != nil {
			code, msg := dirOpErrorCode(rerr)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		if !rexists {
			s.respondError(id, "not_found",
				"path not found: "+TruncBytes(rnorm, 120), audit, nil)
			return
		}
		revealNorm = rnorm
	}
	rec := s.vm.byDirPath[norm]
	created := rec == nil
	if !created {
		rec.currentDir = norm
	}
	if created {
		if s.dirReadMaybeAsync(norm, func(entries []dirEntry, rerr error) {
			if rerr != nil {
				s.respondError(id, "event_failed", rerr.Error(), audit, nil)
				return
			}
			rec = s.vm.newView(viewKindListing, "dir", dirViewTitle(norm))
			rec.currentDir = norm
			showHidden := false
			if showHiddenArg != nil {
				showHidden = *showHiddenArg
			}
			showBackups := false
			if showBackupsArg != nil {
				showBackups = *showBackupsArg
			}
			rec.Dir = &dirViewState{
				Path: norm, headerAbs: s.dirHeaderAbsPath(norm),
				Entries: entries, Sort: "time-desc", Filter: "",
				ShowHidden: showHidden, ShowBackups: showBackups,
				Marks: []string{}, Revision: 1, History: []string{}, Cursor: 0,
				WorktreeID: "workspace-0",
			}
			s.dirUpdateParent(rec.Dir)
			// A new Dir buffer selects the first real entry row (0); an empty
			// listing clamps to 0 with no synthetic parent row.
			rec.Dir.Cursor = 0
			clampDirCursor(rec.Dir)
			s.vm.byDirPath[norm] = rec
			s.dirWatchBaseline(rec)
			s.finishOpenDir(rec, norm, openIn, orientation, replace, revealNorm, id, audit, created)
		}) {
			return
		}
		return
	}
	if rec.Dir != nil && s.dirWatchPruneMarks(rec.Dir) {
		// Reopening a detached listing normalizes/prunes marks that went stale
		// while closed (closed views themselves are never watched).
		rec.Dir.Revision++
		rec.Dir.invalidMode = "refresh"
	}
	flagsProvided := showHiddenArg != nil || showBackupsArg != nil
	if rec.Dir != nil && flagsProvided {
		nextHidden := rec.Dir.ShowHidden
		if showHiddenArg != nil {
			nextHidden = *showHiddenArg
		}
		nextBackups := rec.Dir.ShowBackups
		if showBackupsArg != nil {
			nextBackups = *showBackupsArg
		}
		s.deferDirSetVisibility(rec, nextHidden, nextBackups, func(rerr error) {
			if rerr != nil {
				s.respondError(id, "event_failed", rerr.Error(), audit, nil)
				return
			}
			s.finishOpenDir(rec, norm, openIn, orientation, replace, revealNorm, id, audit, created)
		})
		return
	} else if rec.Dir != nil && revealNorm != "" {
		s.deferDirRefresh(rec, func(rerr error) {
			if rerr != nil {
				s.respondError(id, "event_failed", rerr.Error(), audit, nil)
				return
			}
			s.finishOpenDir(rec, norm, openIn, orientation, replace, revealNorm, id, audit, created)
		})
		return
	}
	s.finishOpenDir(rec, norm, openIn, orientation, replace, revealNorm, id, audit, created)
}

// ensureStartupDirView creates the single initial Dir buffer from the launch
// directory on a blank startup. The launch directory is consumed here once;
// no context-wide workspace root or fallback cwd is stored afterwards.
func (s *contextService) ensureStartupDirView(dir string) error {
	if s == nil || s.vm == nil || s.core == nil {
		return nil
	}
	if len(s.vm.views) > 0 || s.restoreLoaded {
		return nil
	}
	abs, ok := absCwdForAttempt("", dir)
	if !ok || !filepath.IsAbs(filepath.FromSlash(abs)) {
		return fmt.Errorf("invalid launch directory")
	}
	abs = filepath.Clean(filepath.FromSlash(abs))
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	entries, err := readDirEntries(abs, ".")
	if err != nil {
		return err
	}
	rec := s.vm.newView(viewKindListing, "dir", dirViewTitle(abs))
	rec.currentDir = abs
	rec.Title = dirViewTitle(abs)
	rec.Dir = &dirViewState{
		Path: abs, headerAbs: abs, Entries: entries, Sort: "time-desc", Filter: "",
		Marks: []string{}, Revision: 1, History: []string{}, Cursor: 0,
		WorktreeID: "workspace-0",
	}
	s.dirUpdateParent(rec.Dir)
	clampDirCursor(rec.Dir)
	s.vm.byDirPath[abs] = rec
	s.vm.appendViewAsTab(s.core, rec.ID, true)
	s.vm.focus = rec.ID
	s.vm.ringMoveFront(rec.ID)
	// Blank startup hides the tab bar: the implicit initial Dir tab stays live
	// in the hidden-bar/tabless state with no reserved row until an explicit
	// new tab/file/Dir opens and reveals the bar normally.
	s.vm.tabBarHidden = true
	return nil
}

func (s *contextService) finishOpenDir(rec *serviceViewRec, norm, openIn, orientation string, replace bool, revealNorm string, id any, audit *auditMeta, created bool) {
	if openIn == "split" {
		p := s.vm.activePaneState()
		if p == nil {
			s.respondError(id, "event_failed", "no active pane", audit, nil)
			return
		}
		pane, ok := s.vm.splitPane(p.ID, orientation, rec.ID, s.core)
		if !ok || pane == nil {
			s.respondError(id, "event_failed", "cannot split pane", audit, nil)
			return
		}
	} else if replace {
		p := s.vm.activePaneState()
		if p == nil {
			s.respondError(id, "event_failed", "no active pane", audit, nil)
			return
		}
		s.vm.replaceActiveTab(s.core, p, rec.ID, true)
	} else {
		p := s.vm.paneContaining(rec.ID)
		if p != nil {
			s.vm.activateView(s.core, p, rec.ID, true)
		} else {
			if np := s.vm.appendViewAsTab(s.core, rec.ID, true); np == nil {
				s.respondError(id, "event_failed", "no active pane", audit, nil)
				return
			}
		}
	}
	if created && openIn != "split" && rec.Dir != nil {
		if p := s.vm.activePaneState(); p != nil && p.View == rec.ID {
			p.ScrollX = 0
			p.ScrollY = 0
		}
	}
	if revealNorm != "" && rec.Dir != nil {
		if revealNorm != "." {
			selectDirEntryByPath(rec.Dir, revealNorm)
		}
	}
	if rec.Dir != nil {
		s.ensureDirSelectionVisible(rec)
	}
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID, "path": norm,
		"show_hidden": rec.Dir.ShowHidden, "show_backups": rec.Dir.ShowBackups,
	}
	if revealNorm != "" {
		fields["reveal"] = revealNorm
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) resolveListingTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view: " + v.Str
		}
		if rec.Kind != viewKindListing || rec.Dir == nil {
			return nil, "listing_required", "view " + v.Str + " is not a listing"
		}
		return rec, "", ""
	}
	if s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindListing && rec.Dir != nil {
			return rec, "", ""
		}
	}
	if p := s.vm.activePaneState(); p != nil && p.View != "" {
		if rec := s.vm.byID[p.View]; rec != nil && rec.Kind == viewKindListing && rec.Dir != nil {
			return rec, "", ""
		}
	}
	return nil, "listing_required", "no focused directory listing view"
}

/* ------------------------------------------------------------------------- */
/* Workspace-confined Dir file operations (M5-T1)                              */

type dirOpErr struct {
	code string
	msg  string
}

func (e *dirOpErr) Error() string { return e.msg }

func newDirOpErr(code, format string, args ...any) error {
	return &dirOpErr{code: code, msg: fmt.Sprintf(format, args...)}
}

func dirOpErrorCode(err error) (string, string) {
	if err == nil {
		return "", ""
	}
	if de, ok := err.(*dirOpErr); ok {
		return de.code, de.msg
	}
	return "event_failed", err.Error()
}

func validateDirChildPath(raw string) (string, error) {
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
	clean := path.Clean(filepath.ToSlash(raw))
	if clean == "" || clean == "." {
		return clean, nil
	}
	return clean, nil
}

func normalizeRevealPath(raw string) (string, error) {
	if raw == "" {
		return "", newDirOpErr("invalid_path", "path is required")
	}
	if strings.HasPrefix(raw, "/") {
		return "", newDirOpErr("invalid_path", "absolute paths are not allowed")
	}
	if len(raw) >= 2 && raw[1] == ':' {
		return "", newDirOpErr("invalid_path", "drive-like paths are not allowed")
	}
	for _, r := range raw {
		if r == 0 || r < 0x20 || r == 0x7f {
			return "", newDirOpErr("invalid_path", "path contains NUL or control characters")
		}
	}
	for strings.HasSuffix(raw, "/") {
		raw = strings.TrimSuffix(raw, "/")
	}
	if raw == "" {
		return "", newDirOpErr("invalid_path", "path is required")
	}
	if raw == "." {
		return ".", nil
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", newDirOpErr("invalid_path", "invalid path")
		}
	}
	return raw, nil
}

func pathInsideRoot(baseRoot, target string) bool {
	rel, err := filepath.Rel(baseRoot, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

// dirConfine resolves a workspace-relative path and verifies that both its
// parent chain and (when it exists) the target itself stay inside the launch cwd after
// symlink resolution. It returns exists=false for a missing target when its
// parent is a confined directory.
func (s *contextService) dirConfine(relNorm string) (string, bool, error) {
	if relNorm == "" {
		return "", false, newDirOpErr("invalid_path", "empty path")
	}
	if servicePathHasControl(relNorm) {
		return "", false, newDirOpErr("invalid_path", "path contains NUL or control characters")
	}
	if len(relNorm) >= 2 && isAlphaASCII(relNorm[0]) && relNorm[1] == ':' {
		return "", false, newDirOpErr("invalid_path", "drive-like path rejected")
	}
	if isHomeAliasPath(relNorm) {
		if s.core == nil || s.core.homeRoot == "" {
			return "", false, newDirOpErr("invalid_path", "home directory is not available")
		}
		rel, ok := s.core.homeAliasSubpath(relNorm)
		if ok == false {
			return "", false, newDirOpErr("invalid_path", "invalid home directory path")
		}
		full := filepath.Join(s.core.homeRoot, filepath.FromSlash(rel))
		_, lerr := os.Lstat(full)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				return full, false, nil
			}
			if errors.Is(lerr, syscall.EACCES) || errors.Is(lerr, syscall.EPERM) {
				return "", false, newDirOpErr("event_failed", "permission denied: %s", TruncBytes(relNorm, 120))
			}
			return "", false, newDirOpErr("event_failed", "cannot inspect path: %s", StrerrorLike(lerr))
		}
		return full, true, nil
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	full := resolveWorkPath(workRoot, relNorm)
	parent := filepath.Dir(full)
	pfi, serr := os.Stat(parent)
	if serr != nil {
		if os.IsNotExist(serr) {
			return "", false, newDirOpErr("not_found", "parent directory does not exist: %s", TruncBytes(dirParentPath(relNorm), 120))
		}
		if errors.Is(serr, syscall.EACCES) || errors.Is(serr, syscall.EPERM) {
			return "", false, newDirOpErr("event_failed", "permission denied: %s", TruncBytes(relNorm, 120))
		}
		if errors.Is(serr, syscall.ENOTDIR) {
			return "", false, newDirOpErr("invalid_path", "parent is not a directory: %s", TruncBytes(dirParentPath(relNorm), 120))
		}
		return "", false, newDirOpErr("event_failed", "cannot access %s: %s", TruncBytes(relNorm, 120), StrerrorLike(serr))
	}
	if !pfi.IsDir() {
		return "", false, newDirOpErr("invalid_path", "parent is not a directory: %s", TruncBytes(dirParentPath(relNorm), 120))
	}
	if _, lerr := os.Lstat(full); lerr != nil {
		if os.IsNotExist(lerr) {
			return full, false, nil
		}
		if errors.Is(lerr, syscall.EACCES) || errors.Is(lerr, syscall.EPERM) {
			return "", false, newDirOpErr("event_failed", "permission denied: %s", TruncBytes(relNorm, 120))
		}
		if errors.Is(lerr, syscall.ENOTDIR) {
			return "", false, newDirOpErr("invalid_path", "parent is not a directory: %s", TruncBytes(relNorm, 120))
		}
		return "", false, newDirOpErr("event_failed", "cannot inspect path: %s", StrerrorLike(lerr))
	}
	return full, true, nil
}

func (s *contextService) dirResolveChild(d *dirViewState, raw string) (string, error) {
	rel, err := validateDirChildPath(raw)
	if err != nil {
		return "", err
	}
	var joined string
	if strings.HasPrefix(rel, "/") {
		joined = path.Clean(rel)
	} else {
		joined = path.Clean(dirChildPath(d.Path, rel))
	}
	if joined == "." {
		return "", newDirOpErr("invalid_path", "base directory is not a valid target")
	}
	return joined, nil
}

func (s *contextService) dirSelectedEntryPath(d *dirViewState) (string, error) {
	if dirRowCount(d) == 0 {
		return "", newDirOpErr("not_found", "no selected directory entry")
	}
	_, entryPath := dirSelectedIdentity(d)
	if entryPath == "" {
		return "", newDirOpErr("not_found", "selected entry not found")
	}
	return entryPath, nil
}

func clampDirCursor(d *dirViewState) {
	rowCount := dirRowCount(d)
	if rowCount == 0 {
		d.Cursor = 0
		return
	}
	if d.Cursor < 0 {
		d.Cursor = 0
	}
	if d.Cursor >= rowCount {
		d.Cursor = rowCount - 1
	}
}

func selectDirEntryByPath(d *dirViewState, target string) bool {
	ensureDirCache(d)
	if idx, ok := d.entryIndexByPath[target]; ok {
		d.Cursor = idx
		clampDirCursor(d)
		return true
	}
	// Startup/absolute listings may key entries by an absolute path while the
	// reveal request carries the listing-relative path (or vice versa); match a
	// single-component filename through the entry-name index.
	slash := filepath.ToSlash(target)
	if !strings.Contains(slash, "/") {
		if idx, ok := d.entryIndexByName[slash]; ok {
			d.Cursor = idx
			clampDirCursor(d)
			return true
		}
	}
	clampDirCursor(d)
	return false
}

func (s *contextService) dirRefreshAndSelect(rec *serviceViewRec, target string) error {
	if err := s.dirRefresh(rec); err != nil {
		return err
	}
	if target != "" {
		selectDirEntryByPath(rec.Dir, target)
	}
	return nil
}

func dirReqOptString(req *JsonVal, key string) (*string, error) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return nil, nil
	}
	if v.Kind != JSONString {
		return nil, newDirOpErr("invalid_request", "%s must be a string", key)
	}
	str := v.Str
	return &str, nil
}

func dirReqOptBool(req *JsonVal, key string) (bool, error) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return false, nil
	}
	if v.Kind != JSONBool {
		return false, newDirOpErr("invalid_request", "%s must be a boolean", key)
	}
	return v.Boolean, nil
}

func dirReqOptBoolPtr(req *JsonVal, key string) (*bool, error) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return nil, nil
	}
	if v.Kind != JSONBool {
		return nil, newDirOpErr("invalid_request", "%s must be a boolean", key)
	}
	b := v.Boolean
	return &b, nil
}

func (s *contextService) dirOpCreate(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	nameArg, err := dirReqOptString(req, "name")
	if err != nil {
		return "", err
	}
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", err
	}
	var raw string
	if pathArg != nil {
		raw = *pathArg
	} else if nameArg != nil {
		raw = *nameArg
	} else {
		return "", newDirOpErr("invalid_request", "dir create needs path or name")
	}
	contentArg, err := dirReqOptString(req, "content")
	if err != nil {
		return "", err
	}
	content := ""
	if contentArg != nil {
		content = *contentArg
	}
	relNorm, err := s.dirResolveChild(d, raw)
	if err != nil {
		return "", err
	}
	if _, exists, cerr := s.dirConfine(relNorm); cerr != nil {
		return "", cerr
	} else if exists {
		return "", newDirOpErr("already_exists", "path already exists: %s", TruncBytes(relNorm, 120))
	}
	root, trel, rerr := s.confinedRootForRel(relNorm)
	if rerr != nil {
		return "", rerr
	}
	defer root.Close()
	parentFd, base, _, oerr := root.openParent(trel)
	if oerr != nil {
		return "", dirOpFsError(oerr, relNorm, "create")
	}
	defer syscall.Close(parentFd)
	fd, operr := syscall.Openat(parentFd, base, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0644)
	if operr != nil {
		if errors.Is(operr, syscall.EEXIST) {
			return "", newDirOpErr("already_exists", "path already exists: %s", TruncBytes(relNorm, 120))
		}
		if errors.Is(operr, syscall.ELOOP) || errors.Is(operr, syscall.EISDIR) {
			return "", newDirOpErr("already_exists", "path already exists: %s", TruncBytes(relNorm, 120))
		}
		return "", newDirOpErr("event_failed", "cannot create %s: %s", TruncBytes(relNorm, 120), StrerrorLike(operr))
	}
	f := os.NewFile(uintptr(fd), base)
	_, werr := io.WriteString(f, content)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = unlinkAt(parentFd, base, 0)
		if werr != nil {
			return "", newDirOpErr("event_failed", "cannot write %s: %s", TruncBytes(relNorm, 120), StrerrorLike(werr))
		}
		return "", newDirOpErr("event_failed", "cannot write %s: %s", TruncBytes(relNorm, 120), StrerrorLike(cerr))
	}
	if rerr := s.dirRefreshAndSelect(rec, relNorm); rerr != nil {
		_ = unlinkAt(parentFd, base, 0)
		return "", rerr
	}
	return relNorm, nil
}

func (s *contextService) dirOpMkdir(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	nameArg, err := dirReqOptString(req, "name")
	if err != nil {
		return "", err
	}
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", err
	}
	var raw string
	if pathArg != nil {
		raw = *pathArg
	} else if nameArg != nil {
		raw = *nameArg
	} else {
		return "", newDirOpErr("invalid_request", "dir mkdir needs path or name")
	}
	relNorm, err := s.dirResolveChild(d, raw)
	if err != nil {
		return "", err
	}
	if _, exists, cerr := s.dirConfine(relNorm); cerr != nil {
		return "", cerr
	} else if exists {
		return "", newDirOpErr("already_exists", "path already exists: %s", TruncBytes(relNorm, 120))
	}
	root, trel, rerr := s.confinedRootForRel(relNorm)
	if rerr != nil {
		return "", rerr
	}
	defer root.Close()
	parentFd, base, _, oerr := root.openParent(trel)
	if oerr != nil {
		return "", dirOpFsError(oerr, relNorm, "mkdir")
	}
	defer syscall.Close(parentFd)
	if merr := syscall.Mkdirat(parentFd, base, 0755); merr != nil {
		if errors.Is(merr, syscall.EEXIST) {
			return "", newDirOpErr("already_exists", "path already exists: %s", TruncBytes(relNorm, 120))
		}
		return "", newDirOpErr("event_failed", "cannot mkdir %s: %s", TruncBytes(relNorm, 120), StrerrorLike(merr))
	}
	if rerr := s.dirRefreshAndSelect(rec, relNorm); rerr != nil {
		_ = unlinkAt(parentFd, base, fsAtRemoveDir)
		return "", rerr
	}
	return relNorm, nil
}

func (s *contextService) dirOpRename(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	fromArg, err := dirReqOptString(req, "from")
	if err != nil {
		return "", err
	}
	toArg, err := dirReqOptString(req, "to")
	if err != nil {
		return "", err
	}
	if toArg == nil || *toArg == "" {
		return "", newDirOpErr("invalid_request", "dir rename needs to")
	}
	var fromRel string
	if fromArg != nil {
		fromRel, err = s.dirResolveChild(d, *fromArg)
	} else {
		fromRel, err = s.dirSelectedEntryPath(d)
	}
	if err != nil {
		return "", err
	}
	toRel, err := s.dirResolveChild(d, *toArg)
	if err != nil {
		return "", err
	}
	if fromRel == "." || toRel == "." {
		return "", newDirOpErr("invalid_path", "workspace root cannot be renamed")
	}
	if _, fromExists, cerr := s.dirConfine(fromRel); cerr != nil {
		return "", cerr
	} else if !fromExists {
		return "", newDirOpErr("not_found", "source not found: %s", TruncBytes(fromRel, 120))
	}
	if _, toExists, cerr := s.dirConfine(toRel); cerr != nil {
		return "", cerr
	} else if toExists {
		return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
	}
	fromRoot, fromTRel, rerr := s.confinedRootForRel(fromRel)
	if rerr != nil {
		return "", rerr
	}
	defer fromRoot.Close()
	toRoot, toTRel, rerr := s.confinedRootForRel(toRel)
	if rerr != nil {
		return "", rerr
	}
	defer toRoot.Close()
	fromParent, fromBase, _, oerr := fromRoot.openParent(fromTRel)
	if oerr != nil {
		return "", dirOpFsError(oerr, fromRel, "rename")
	}
	defer syscall.Close(fromParent)
	toParent, toBase, _, oerr := toRoot.openParent(toTRel)
	if oerr != nil {
		return "", dirOpFsError(oerr, toRel, "rename")
	}
	defer syscall.Close(toParent)
	fromSt, fromExists, serr := fromRoot.statAtNoFollow(fromParent, fromBase)
	if serr != nil {
		return "", dirOpFsError(serr, fromRel, "rename")
	}
	if !fromExists {
		return "", newDirOpErr("not_found", "source not found: %s", TruncBytes(fromRel, 120))
	}
	if _, toExists, serr := toRoot.statAtNoFollow(toParent, toBase); serr != nil {
		return "", dirOpFsError(serr, toRel, "rename")
	} else if toExists {
		return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
	}
	if fromSt.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		if fromRel == toRel || strings.HasPrefix(toRel, fromRel+"/") ||
			fdWithinAncestor(toParent, uint64(fromSt.Dev), uint64(fromSt.Ino)) {
			return "", newDirOpErr("invalid_path", "cannot move a directory into itself")
		}
	} else if fromRel == toRel {
		return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
	}
	if rerr := renameNoReplaceAt(fromParent, fromBase, toParent, toBase); rerr != nil {
		if errors.Is(rerr, syscall.EEXIST) {
			return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
		}
		if errors.Is(rerr, syscall.ENOENT) {
			return "", newDirOpErr("not_found", "source not found: %s", TruncBytes(fromRel, 120))
		}
		return "", newDirOpErr("event_failed", "cannot rename %s: %s", TruncBytes(fromRel, 120), StrerrorLike(rerr))
	}
	if rerr := s.dirRefreshAndSelect(rec, toRel); rerr != nil {
		_ = renameNoReplaceAt(toParent, toBase, fromParent, fromBase)
		return "", rerr
	}
	renamedDir := fromSt.Mode&syscall.S_IFMT == syscall.S_IFDIR
	s.dirApplyMarkTransform(rec, func(m string) (string, bool) {
		if m == fromRel {
			return toRel, true
		}
		if renamedDir && strings.HasPrefix(m, fromRel+"/") {
			return toRel + m[len(fromRel):], true
		}
		return m, true
	})
	return toRel, nil
}

func (s *contextService) dirOpDelete(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", err
	}
	recursive, err := dirReqOptBool(req, "recursive")
	if err != nil {
		return "", err
	}
	var targetRel string
	if pathArg != nil {
		targetRel, err = s.dirResolveChild(d, *pathArg)
	} else {
		targetRel, err = s.dirSelectedEntryPath(d)
	}
	if err != nil {
		return "", err
	}
	if targetRel == "." {
		return "", newDirOpErr("invalid_path", "workspace root cannot be deleted")
	}
	full, exists, cerr := s.dirConfine(targetRel)
	if cerr != nil {
		return "", cerr
	}
	if !exists {
		return "", newDirOpErr("not_found", "path not found: %s", TruncBytes(targetRel, 120))
	}
	root, trel, rerr := s.confinedRootForRel(targetRel)
	if rerr != nil {
		return "", rerr
	}
	defer root.Close()
	parentFd, base, _, oerr := root.openParent(trel)
	if oerr != nil {
		return "", dirOpFsError(oerr, targetRel, "delete")
	}
	defer syscall.Close(parentFd)
	fiSt, fexists, serr := root.statAtNoFollow(parentFd, base)
	if serr != nil {
		return "", dirOpFsError(serr, targetRel, "delete")
	}
	if !fexists {
		return "", newDirOpErr("not_found", "path not found: %s", TruncBytes(targetRel, 120))
	}
	if fiSt.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		if !recursive {
			dirFd, derr := syscall.Openat(parentFd, base, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
			if derr != nil {
				return "", newDirOpErr("event_failed", "cannot read directory %s: %s", TruncBytes(targetRel, 120), StrerrorLike(derr))
			}
			des, rerr := readDirFd(dirFd)
			_ = syscall.Close(dirFd)
			if rerr != nil {
				return "", newDirOpErr("event_failed", "cannot read directory %s: %s", TruncBytes(targetRel, 120), StrerrorLike(rerr))
			}
			if len(des) > 0 {
				return "", newDirOpErr("not_empty", "directory is not empty: %s", TruncBytes(targetRel, 120))
			}
			if uerr := unlinkAt(parentFd, base, fsAtRemoveDir); uerr != nil {
				return "", newDirOpErr("event_failed", "cannot delete %s: %s", TruncBytes(targetRel, 120), StrerrorLike(uerr))
			}
		} else {
			if perr := dirPreflightDeleteTree(s.core.WorkRoot, targetRel, full); perr != nil {
				return "", perr
			}
			if uerr := removeAllAt(parentFd, base); uerr != nil {
				return "", newDirOpErr("event_failed", "cannot delete %s: %s", TruncBytes(targetRel, 120), StrerrorLike(uerr))
			}
		}
	} else {
		if uerr := unlinkAt(parentFd, base, 0); uerr != nil {
			if errors.Is(uerr, syscall.ENOENT) {
				return "", newDirOpErr("not_found", "path not found: %s", TruncBytes(targetRel, 120))
			}
			return "", newDirOpErr("event_failed", "cannot delete %s: %s", TruncBytes(targetRel, 120), StrerrorLike(uerr))
		}
	}
	if rerr := s.dirRefresh(rec); rerr != nil {
		return "", rerr
	}
	s.dirApplyMarkTransform(rec, func(m string) (string, bool) {
		if m == targetRel || strings.HasPrefix(m, targetRel+"/") {
			return "", false
		}
		return m, true
	})
	return targetRel, nil
}

func (s *contextService) dirOpCopy(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	fromArg, err := dirReqOptString(req, "from")
	if err != nil {
		return "", err
	}
	toArg, err := dirReqOptString(req, "to")
	if err != nil {
		return "", err
	}
	if toArg == nil || *toArg == "" {
		return "", newDirOpErr("invalid_request", "dir copy needs to")
	}
	recursive, err := dirReqOptBool(req, "recursive")
	if err != nil {
		return "", err
	}
	var fromRel string
	if fromArg != nil {
		fromRel, err = s.dirResolveChild(d, *fromArg)
	} else {
		fromRel, err = s.dirSelectedEntryPath(d)
	}
	if err != nil {
		return "", err
	}
	toRel, err := s.dirResolveChild(d, *toArg)
	if err != nil {
		return "", err
	}
	if fromRel == "." || toRel == "." {
		return "", newDirOpErr("invalid_path", "workspace root cannot be copied")
	}
	fromFull, fromExists, cerr := s.dirConfine(fromRel)
	if cerr != nil {
		return "", cerr
	}
	if !fromExists {
		return "", newDirOpErr("not_found", "source not found: %s", TruncBytes(fromRel, 120))
	}
	if _, toExists, cerr := s.dirConfine(toRel); cerr != nil {
		return "", cerr
	} else if toExists {
		return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
	}
	fromRoot, fromTRel, rerr := s.confinedRootForRel(fromRel)
	if rerr != nil {
		return "", rerr
	}
	defer fromRoot.Close()
	toRoot, toTRel, rerr := s.confinedRootForRel(toRel)
	if rerr != nil {
		return "", rerr
	}
	defer toRoot.Close()
	fromParent, fromBase, _, oerr := fromRoot.openParent(fromTRel)
	if oerr != nil {
		return "", dirOpFsError(oerr, fromRel, "copy")
	}
	defer syscall.Close(fromParent)
	toParent, toBase, _, oerr := toRoot.openParent(toTRel)
	if oerr != nil {
		return "", dirOpFsError(oerr, toRel, "copy")
	}
	defer syscall.Close(toParent)
	fromSt, fromExists, serr := fromRoot.statAtNoFollow(fromParent, fromBase)
	if serr != nil {
		return "", dirOpFsError(serr, fromRel, "copy")
	}
	if !fromExists {
		return "", newDirOpErr("not_found", "source not found: %s", TruncBytes(fromRel, 120))
	}
	if _, toExists, serr := toRoot.statAtNoFollow(toParent, toBase); serr != nil {
		return "", dirOpFsError(serr, toRel, "copy")
	} else if toExists {
		return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(toRel, 120))
	}
	if fromSt.Mode&syscall.S_IFMT == syscall.S_IFLNK {
		return "", newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(fromRel, 120))
	}
	if fromSt.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		if !recursive {
			return "", newDirOpErr("invalid_request", "copying a directory requires recursive:true")
		}
		if strings.HasPrefix(toRel, fromRel+"/") ||
			fdWithinAncestor(toParent, uint64(fromSt.Dev), uint64(fromSt.Ino)) {
			return "", newDirOpErr("invalid_path", "cannot copy a directory into itself")
		}
		if perr := dirPreflightCopyTree(s.core.WorkRoot, fromRel, fromFull); perr != nil {
			return "", perr
		}
		if cerr := copyDirAt(fromParent, fromBase, toParent, toBase, os.FileMode(fromSt.Mode).Perm()); cerr != nil {
			if de, ok := cerr.(*dirOpErr); !ok || de.code != "already_exists" {
				_ = removeAllAt(toParent, toBase)
			}
			return "", cerr
		}
	} else if fromSt.Mode&syscall.S_IFMT == syscall.S_IFREG {
		if cerr := copyFileAt(fromParent, fromBase, toParent, toBase, os.FileMode(fromSt.Mode).Perm()); cerr != nil {
			if de, ok := cerr.(*dirOpErr); !ok || de.code != "already_exists" {
				_ = removeAllAt(toParent, toBase)
			}
			return "", cerr
		}
	} else {
		return "", newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(fromRel, 120))
	}
	if rerr := s.dirRefreshAndSelect(rec, toRel); rerr != nil {
		_ = removeAllAt(toParent, toBase)
		return "", rerr
	}
	s.dirApplyMarkTransform(rec, nil)
	return toRel, nil
}

func (s *contextService) dirOpMark(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", err
	}
	var targetRel string
	if pathArg != nil {
		targetRel, err = s.dirResolveChild(d, *pathArg)
	} else {
		targetRel, err = s.dirSelectedEntryPath(d)
	}
	if err != nil {
		return "", err
	}
	if targetRel == "." {
		return "", newDirOpErr("invalid_path", "workspace root cannot be marked")
	}
	_, exists, err := s.dirConfine(targetRel)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", newDirOpErr("not_found", "path not found: %s", TruncBytes(targetRel, 120))
	}
	found := false
	marks := make([]string, 0, len(d.Marks)+1)
	for _, m := range d.Marks {
		if m == targetRel {
			found = true
			continue
		}
		marks = append(marks, m)
	}
	if !found {
		marks = append(marks, targetRel)
	}
	d.Marks = s.dirSanitizeMarks(marks, nil)
	d.Revision++
	return targetRel, nil
}

func (s *contextService) dirOpClearMarks(rec *serviceViewRec) {
	d := rec.Dir
	d.Marks = []string{}
	d.Revision++
}

func dirMarksEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sanitizeDirMarks keeps marks syntactically valid, sorted and unique.
// A nil transform leaves valid marks in place; otherwise transform may remap or
// prune a mark (keep=false drops it).
func sanitizeDirMarks(workRoot string, marks []string, transform func(string) (string, bool)) []string {
	out := make([]string, 0, len(marks))
	seen := make(map[string]bool, len(marks))
	for _, m := range marks {
		nm := m
		if transform != nil {
			var keep bool
			nm, keep = transform(m)
			if !keep {
				continue
			}
		}
		if !pathAttemptOK(nm) {
			continue
		}
		norm, err := normalizeDirPathWithParent(nm)
		if err != nil || norm == "." {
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

func (s *contextService) dirApplyMarkTransform(rec *serviceViewRec, transform func(string) (string, bool)) {
	apply := func(d *dirViewState) {
		if d == nil {
			return
		}
		old := append([]string(nil), d.Marks...)
		nw := s.dirSanitizeMarks(d.Marks, transform)
		if dirMarksEqual(old, nw) {
			return
		}
		d.Marks = nw
		d.Revision++
	}
	seen := make(map[*dirViewState]bool)
	if s.vm != nil {
		for _, r := range s.vm.views {
			if r.Kind == viewKindListing && r.Dir != nil && seen[r.Dir] == false {
				seen[r.Dir] = true
				apply(r.Dir)
			}
		}
	}
	if rec != nil && rec.Dir != nil && seen[rec.Dir] == false {
		seen[rec.Dir] = true
		apply(rec.Dir)
	}
}

const (
	dirAccessX = 1
	dirAccessW = 2
	dirAccessR = 4
)

func dirPreflightDeleteTree(workRoot, rootRel, rootFull string) error {
	return filepath.WalkDir(rootFull, func(p string, de os.DirEntry, err error) error {
		relp := rootRel
		if r, rerr := filepath.Rel(workRoot, p); rerr == nil {
			relp = filepath.ToSlash(r)
		}
		if err != nil {
			return newDirOpErr("event_failed", "cannot inspect %s: %s", TruncBytes(relp, 120), StrerrorLike(err))
		}
		info, lerr := os.Lstat(p)
		if lerr != nil {
			return newDirOpErr("event_failed", "cannot inspect %s: %s", TruncBytes(relp, 120), StrerrorLike(lerr))
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if info.IsDir() {
			if aerr := syscall.Access(p, dirAccessR|dirAccessW|dirAccessX); aerr != nil {
				return newDirOpErr("event_failed", "permission denied deleting %s", TruncBytes(relp, 120))
			}
		}
		return nil
	})
}

func dirPreflightCopyTree(workRoot, rootRel, rootFull string) error {
	return filepath.WalkDir(rootFull, func(p string, de os.DirEntry, err error) error {
		relp := rootRel
		if r, rerr := filepath.Rel(workRoot, p); rerr == nil {
			relp = filepath.ToSlash(r)
		}
		if err != nil {
			return newDirOpErr("event_failed", "cannot read %s: %s", TruncBytes(relp, 120), StrerrorLike(err))
		}
		info, lerr := os.Lstat(p)
		if lerr != nil {
			return newDirOpErr("event_failed", "cannot inspect %s: %s", TruncBytes(relp, 120), StrerrorLike(lerr))
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(relp, 120))
		}
		if info.IsDir() {
			if aerr := syscall.Access(p, dirAccessR|dirAccessX); aerr != nil {
				return newDirOpErr("event_failed", "cannot read directory %s: %s", TruncBytes(relp, 120), StrerrorLike(aerr))
			}
		} else if info.Mode().IsRegular() {
			if aerr := syscall.Access(p, dirAccessR); aerr != nil {
				return newDirOpErr("event_failed", "cannot read %s: %s", TruncBytes(relp, 120), StrerrorLike(aerr))
			}
		} else {
			return newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(relp, 120))
		}
		return nil
	})
}

func validateDirBulkDest(raw string) (string, error) {
	if raw == "" {
		return "", newDirOpErr("invalid_request", "dir copy-marks needs to")
	}
	if raw == "." {
		return ".", nil
	}
	return validateDirChildPath(raw)
}

type dirBulkDeletePlan struct {
	rel   string
	full  string
	isDir bool
}

type dirBulkCopyPlan struct {
	rel      string
	full     string
	destRel  string
	destFull string
	isDir    bool
	mode     os.FileMode
}

func (s *contextService) dirOpDeleteMarks(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	recursive, err := dirReqOptBool(req, "recursive")
	if err != nil {
		return "", err
	}
	if len(d.Marks) == 0 {
		return "", newDirOpErr("invalid_request", "no marked paths")
	}
	marks := make([]string, 0, len(d.Marks))
	seen := make(map[string]bool, len(d.Marks))
	for _, raw := range d.Marks {
		norm, verr := s.dirValidateMarkPath(raw)
		if verr != nil || norm == "." {
			if verr == nil {
				return "", newDirOpErr("invalid_path", "workspace root cannot be deleted")
			}
			return "", verr
		}
		if seen[norm] {
			continue
		}
		seen[norm] = true
		marks = append(marks, norm)
	}
	sort.Strings(marks)
	plans := make([]dirBulkDeletePlan, 0, len(marks))
	for _, rel := range marks {
		if d.Path != "." && d.Path != "" &&
			(rel == d.Path || strings.HasPrefix(d.Path, rel+"/")) {
			return "", newDirOpErr("invalid_path", "cannot delete the current listing directory: %s", TruncBytes(rel, 120))
		}
		full, exists, cerr := s.dirConfine(rel)
		if cerr != nil {
			return "", cerr
		}
		if exists == false {
			return "", newDirOpErr("not_found", "marked path not found: %s", TruncBytes(rel, 120))
		}
		srcRoot, srcTRel, srootErr := s.confinedRootForRel(rel)
		if srootErr != nil {
			return "", srootErr
		}
		srcParent, srcBase, _, operr := srcRoot.openParent(srcTRel)
		if operr != nil {
			srcRoot.Close()
			return "", dirOpFsError(operr, rel, "delete")
		}
		fiSt, fiExists, lerr := srcRoot.statAtNoFollow(srcParent, srcBase)
		if lerr != nil || !fiExists {
			_ = syscall.Close(srcParent)
			srcRoot.Close()
			return "", newDirOpErr("not_found", "marked path not found: %s", TruncBytes(rel, 120))
		}
		isDir := fiSt.Mode&syscall.S_IFMT == syscall.S_IFDIR
		if isDir {
			if recursive == false {
				dirFd, derr := syscall.Openat(srcParent, srcBase, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
				if derr != nil {
					_ = syscall.Close(srcParent)
					srcRoot.Close()
					return "", newDirOpErr("event_failed", "cannot read directory %s: %s", TruncBytes(rel, 120), StrerrorLike(derr))
				}
				entries, rerr := readDirFd(dirFd)
				_ = syscall.Close(dirFd)
				_ = syscall.Close(srcParent)
				srcRoot.Close()
				if rerr != nil {
					return "", newDirOpErr("event_failed", "cannot read directory %s: %s", TruncBytes(rel, 120), StrerrorLike(rerr))
				}
				if len(entries) > 0 {
					return "", newDirOpErr("not_empty", "directory is not empty: %s", TruncBytes(rel, 120))
				}
				return "", newDirOpErr("invalid_request", "deleting a directory requires recursive:true")
			}
			_ = syscall.Close(srcParent)
			srcRoot.Close()
			if perr := dirPreflightDeleteTree(s.core.WorkRoot, rel, full); perr != nil {
				return "", perr
			}
		} else {
			_ = syscall.Close(srcParent)
			srcRoot.Close()
		}
		parentFull := filepath.Dir(full)
		if aerr := syscall.Access(parentFull, dirAccessW|dirAccessX); aerr != nil {
			return "", newDirOpErr("event_failed", "permission denied deleting %s", TruncBytes(rel, 120))
		}
		plans = append(plans, dirBulkDeletePlan{rel: rel, full: full, isDir: isDir})
	}
	deleted := make([]string, 0, len(plans))
	for _, p := range plans {
		root, trel, rerr := s.confinedRootForRel(p.rel)
		if rerr != nil {
			return "", rerr
		}
		parentFd, base, _, oerr := root.openParent(trel)
		if oerr != nil {
			root.Close()
			if errors.Is(oerr, syscall.ENOENT) {
				continue
			}
			return "", dirOpFsError(oerr, p.rel, "delete")
		}
		_, exists, serr := root.statAtNoFollow(parentFd, base)
		if serr != nil {
			_ = syscall.Close(parentFd)
			root.Close()
			return "", dirOpFsError(serr, p.rel, "delete")
		}
		if !exists {
			_ = syscall.Close(parentFd)
			root.Close()
			continue
		}
		var derr error
		if p.isDir && recursive {
			derr = removeAllAt(parentFd, base)
		} else {
			derr = unlinkAt(parentFd, base, 0)
		}
		_ = syscall.Close(parentFd)
		root.Close()
		if derr != nil {
			if errors.Is(derr, syscall.ENOENT) {
				continue
			}
			return "", newDirOpErr("event_failed", "cannot delete %s: %s", TruncBytes(p.rel, 120), StrerrorLike(derr))
		}
		deleted = append(deleted, p.rel)
	}
	if rerr := s.dirRefresh(rec); rerr != nil {
		return "", rerr
	}
	s.dirApplyMarkTransform(rec, func(m string) (string, bool) {
		for _, p := range plans {
			if m == p.rel || strings.HasPrefix(m, p.rel+"/") {
				return "", false
			}
		}
		return m, true
	})
	return strings.Join(deleted, ","), nil
}

func (s *contextService) dirOpCopyMarks(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	toArg, err := dirReqOptString(req, "to")
	if err != nil {
		return "", err
	}
	if toArg == nil {
		return "", newDirOpErr("invalid_request", "dir copy-marks needs to")
	}
	recursive, err := dirReqOptBool(req, "recursive")
	if err != nil {
		return "", err
	}
	if len(d.Marks) == 0 {
		return "", newDirOpErr("invalid_request", "no marked paths")
	}
	toNorm, terr := validateDirBulkDest(*toArg)
	if terr != nil {
		return "", terr
	}
	toFull, toExists, cerr := s.dirConfine(toNorm)
	if cerr != nil {
		return "", cerr
	}
	if toExists == false {
		return "", newDirOpErr("not_found", "destination directory not found: %s", TruncBytes(toNorm, 120))
	}
	toRoot, toTRel, rerr := s.confinedRootForRel(toNorm)
	if rerr != nil {
		return "", rerr
	}
	defer toRoot.Close()
	toDirFd, _, derr := toRoot.openDirNoFollow(toTRel)
	if derr != nil {
		if errors.Is(derr, syscall.ELOOP) || errors.Is(derr, syscall.ENOTDIR) {
			return "", newDirOpErr("invalid_path", "destination directory must not be a symlink: %s", TruncBytes(toNorm, 120))
		}
		if errors.Is(derr, syscall.ENOENT) {
			return "", newDirOpErr("not_found", "destination directory not found: %s", TruncBytes(toNorm, 120))
		}
		return "", dirOpFsError(derr, toNorm, "copy")
	}
	defer syscall.Close(toDirFd)
	toSt, serr := fstatFd(toDirFd)
	if serr != nil {
		return "", newDirOpErr("event_failed", "cannot inspect destination %s: %s", TruncBytes(toNorm, 120), StrerrorLike(serr))
	}
	if toSt.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return "", newDirOpErr("invalid_path", "destination is not a directory: %s", TruncBytes(toNorm, 120))
	}
	if aerr := syscall.Access(toFull, dirAccessW|dirAccessX); aerr != nil {
		return "", newDirOpErr("event_failed", "destination directory is not writable: %s", TruncBytes(toNorm, 120))
	}
	marks := make([]string, 0, len(d.Marks))
	seenMark := make(map[string]bool, len(d.Marks))
	for _, raw := range d.Marks {
		norm, verr := s.dirValidateMarkPath(raw)
		if verr != nil || norm == "." {
			if verr == nil {
				return "", newDirOpErr("invalid_path", "workspace root cannot be copied")
			}
			return "", verr
		}
		if seenMark[norm] {
			continue
		}
		seenMark[norm] = true
		marks = append(marks, norm)
	}
	sort.Strings(marks)
	plans := make([]dirBulkCopyPlan, 0, len(marks))
	destSeen := make(map[string]bool, len(marks))
	for _, rel := range marks {
		full, exists, ferr := s.dirConfine(rel)
		if ferr != nil {
			return "", ferr
		}
		if exists == false {
			return "", newDirOpErr("not_found", "marked path not found: %s", TruncBytes(rel, 120))
		}
		srcRoot, srcTRel, srootErr := s.confinedRootForRel(rel)
		if srootErr != nil {
			return "", srootErr
		}
		srcParent, srcBase, _, operr := srcRoot.openParent(srcTRel)
		if operr != nil {
			srcRoot.Close()
			return "", dirOpFsError(operr, rel, "copy")
		}
		fiSt, fiExists, lerr := srcRoot.statAtNoFollow(srcParent, srcBase)
		_ = syscall.Close(srcParent)
		srcRoot.Close()
		if lerr != nil {
			return "", dirOpFsError(lerr, rel, "copy")
		}
		if !fiExists {
			return "", newDirOpErr("not_found", "marked path not found: %s", TruncBytes(rel, 120))
		}
		if fiSt.Mode&syscall.S_IFMT == syscall.S_IFLNK {
			return "", newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(rel, 120))
		}
		isDir := fiSt.Mode&syscall.S_IFMT == syscall.S_IFDIR
		if isDir {
			if recursive == false {
				return "", newDirOpErr("invalid_request", "copying a directory requires recursive:true")
			}
			if perr := dirPreflightCopyTree(s.core.WorkRoot, rel, full); perr != nil {
				return "", perr
			}
		} else if fiSt.Mode&syscall.S_IFMT == syscall.S_IFREG {
			if aerr := syscall.Access(full, dirAccessR); aerr != nil {
				return "", newDirOpErr("event_failed", "cannot read %s: %s", TruncBytes(rel, 120), StrerrorLike(aerr))
			}
		} else {
			return "", newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(rel, 120))
		}
		base := path.Base(rel)
		destRel := base
		if toNorm != "." {
			destRel = toNorm + "/" + base
		}
		if destSeen[destRel] {
			return "", newDirOpErr("already_exists", "destination conflict: %s", TruncBytes(destRel, 120))
		}
		destSeen[destRel] = true
		if isDir && (toNorm == rel || strings.HasPrefix(toNorm, rel+"/") ||
			strings.HasPrefix(destRel, rel+"/") ||
			fdWithinAncestor(toDirFd, uint64(fiSt.Dev), uint64(fiSt.Ino))) {
			return "", newDirOpErr("invalid_path", "cannot copy a directory into itself")
		}
		if _, dexists, derr := toRoot.statAtNoFollow(toDirFd, base); derr != nil {
			return "", newDirOpErr("event_failed", "cannot inspect destination %s: %s", TruncBytes(destRel, 120), StrerrorLike(derr))
		} else if dexists {
			return "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(destRel, 120))
		}
		plans = append(plans, dirBulkCopyPlan{
			rel: rel, full: full, destRel: destRel, destFull: filepath.Join(toFull, base),
			isDir: isDir, mode: os.FileMode(fiSt.Mode).Perm(),
		})
	}
	created := make([]string, 0, len(plans))
	cleanup := func() {
		for i := len(created) - 1; i >= 0; i-- {
			_ = removeAllAt(toDirFd, created[i])
		}
	}
	for _, p := range plans {
		base := path.Base(p.rel)
		srcRoot, srcTRel, srootErr := s.confinedRootForRel(p.rel)
		if srootErr != nil {
			cleanup()
			return "", srootErr
		}
		srcParent, srcBase, _, operr := srcRoot.openParent(srcTRel)
		if operr != nil {
			srcRoot.Close()
			cleanup()
			return "", dirOpFsError(operr, p.rel, "copy")
		}
		var copyErr error
		if p.isDir {
			copyErr = copyDirAt(srcParent, srcBase, toDirFd, base, p.mode)
		} else {
			copyErr = copyFileAt(srcParent, srcBase, toDirFd, base, p.mode)
		}
		_ = syscall.Close(srcParent)
		srcRoot.Close()
		if copyErr != nil {
			if de, ok := copyErr.(*dirOpErr); !ok || de.code != "already_exists" {
				_ = removeAllAt(toDirFd, base)
			}
			cleanup()
			return "", copyErr
		}
		created = append(created, base)
	}
	if rerr := s.dirRefresh(rec); rerr != nil {
		cleanup()
		return "", rerr
	}
	s.dirApplyMarkTransform(rec, nil)
	return toNorm, nil
}

func (s *contextService) dirOpRevealMaybeAsync(rec *serviceViewRec, req *JsonVal, cont func(string, error)) {
	d := rec.Dir
	var raw string
	havePath := false
	if v := jsonGet(req, "path"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			cont("", newDirOpErr("invalid_request", "path must be a string"))
			return
		}
		raw = v.Str
		havePath = true
	} else if s.vm != nil {
		if frec := s.vm.byID[s.vm.focus]; frec != nil && frec.Kind == viewKindEditable {
			name := ""
			for _, b := range s.core.Buffers {
				if b.ID == frec.BufferID {
					name = b.Name
					break
				}
			}
			if name == "" {
				name = frec.Title
			}
			if name != "" {
				raw = name
				havePath = true
			}
		}
	}
	if !havePath {
		raw = d.Path
	}
	norm, err := s.normalizeRevealPathFor(raw)
	if err != nil {
		cont("", err)
		return
	}
	_, exists, err := s.dirConfine(norm)
	if err != nil {
		cont("", err)
		return
	}
	if !exists {
		cont("", newDirOpErr("not_found", "path not found: %s", TruncBytes(norm, 120)))
		return
	}
	root, trel, rerr := s.confinedRootForRel(norm)
	if rerr != nil {
		cont("", rerr)
		return
	}
	fiSt, serr := root.statPathFollow(trel)
	root.Close()
	if serr != nil {
		if errors.Is(serr, errConfineEscape) || errors.Is(serr, errConfineLoop) ||
			errors.Is(serr, errConfinePath) || errors.Is(serr, syscall.ELOOP) {
			cont("", newDirOpErr("event_failed", "cannot reveal %s: too many levels of symbolic links", TruncBytes(norm, 120)))
			return
		}
		if errors.Is(serr, syscall.EACCES) || errors.Is(serr, syscall.EPERM) {
			cont("", newDirOpErr("event_failed", "cannot reveal %s: permission denied", TruncBytes(norm, 120)))
			return
		}
		cont("", newDirOpErr("not_found", "path not found: %s", TruncBytes(norm, 120)))
		return
	}
	isDir := fiSt.Mode&syscall.S_IFMT == syscall.S_IFDIR
	dest := norm
	selectPath := ""
	if !isDir {
		dest = dirParentPath(norm)
		if dest == "" {
			dest = "."
		}
		selectPath = norm
	}
	finishSelection := func() {
		if isDir {
			clampDirCursor(d)
		} else {
			selectDirEntryByPath(d, selectPath)
		}
	}
	wrapErr := func(nerr error) {
		cont("", newDirOpErr("event_failed", "%s", nerr.Error()))
	}
	if dest != d.Path {
		normDest, nerr := s.dirNavigatePrepare(d, dest)
		if nerr != nil {
			wrapErr(nerr)
			return
		}
		s.deferDirNavigate(rec, normDest, true, func(nerr error) {
			if nerr != nil {
				wrapErr(nerr)
				return
			}
			finishSelection()
			cont(norm, nil)
		})
	} else {
		s.deferDirRefresh(rec, func(nerr error) {
			if nerr != nil {
				wrapErr(nerr)
				return
			}
			finishSelection()
			cont(norm, nil)
		})
	}
}

// ensureDirSelectionVisible keeps the active listing cursor inside its pane
// viewport (Electron Bred's putByIndex reveal behavior) by updating the pane
// scroll the snapshot/layout exposes to hosts.
func (s *contextService) ensureDirSelectionVisible(rec *serviceViewRec) {
	if s.vm == nil || rec == nil || rec.Kind != viewKindListing || rec.Dir == nil || s.core == nil {
		return
	}
	d := rec.Dir
	rows := dirRowCount(d)
	if rows == 0 {
		return
	}
	cursor := d.Cursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= rows {
		cursor = rows - 1
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	for _, p := range s.vm.allPanes() {
		if p.View != rec.ID {
			continue
		}
		paneRows := 1
		if vp := viewports[p.ID]; vp != nil && vp.Rows > 0 {
			paneRows = vp.Rows
		}
		rowsInPane := paneTableRowsFor(rec, paneRows)
		maxScroll := rows - rowsInPane
		if maxScroll < 0 {
			maxScroll = 0
		}
		y := p.ScrollY
		if y < 0 {
			y = 0
		}
		if cursor < y {
			y = cursor
		} else if cursor >= y+rowsInPane {
			y = cursor - rowsInPane + 1
		}
		if y > maxScroll {
			y = maxScroll
		}
		if y < 0 {
			y = 0
		}
		p.ScrollY = y
	}
}

func (s *contextService) handleDirOp(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "refresh"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "dir action must be a string", audit, nil)
			return
		}
		action = v.Str
	}
	rec, code, msg := s.resolveListingTarget(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	d := rec.Dir
	if isSamplesAliasPath(d.Path) {
		switch action {
		case "create", "mkdir", "rename", "delete", "copy", "delete-marks",
			"copy-marks", "chmod", "touch", "link":
			s.respondError(id, "event_failed", "samples directory is read-only", audit, nil)
			return
		}
	}
	if isHomeAliasPath(d.Path) {
		switch action {
		case "create", "mkdir", "rename", "delete", "copy", "delete-marks",
			"copy-marks", "chmod", "touch", "link", "mark", "clear-marks":
			s.respondError(id, "event_failed",
				"home directory does not support file operations", audit, nil)
			return
		}
	}
	errMsg := ""
	openIn := "current"
	orientation := "vertical"
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
			return
		}
		openIn = v.Str
	}
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit, nil)
			return
		}
		orientation = v.Str
	}
	replace := false
	if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
			return
		}
		replace = v.Boolean
	}
	editableOpen := false
	if v := jsonGet(req, "editable"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "editable must be a boolean", audit, nil)
			return
		}
		editableOpen = v.Boolean
	}
	showHiddenArg, serr := dirReqOptBoolPtr(req, "show_hidden")
	if serr != nil {
		code, msg := dirOpErrorCode(serr)
		s.respondError(id, code, msg, audit, nil)
		return
	}
	showBackupsArg, serr := dirReqOptBoolPtr(req, "show_backups")
	if serr != nil {
		code, msg := dirOpErrorCode(serr)
		s.respondError(id, code, msg, audit, nil)
		return
	}
	flagsApplied := false
	var openedFile *serviceViewRec
	var derr error
	target := ""
	chmodMode := ""
	linkTarget := ""
	finishTail := func() {
		if derr != nil {
			code, msg := dirOpErrorCode(derr)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		if errMsg != "" {
			s.respondError(id, "event_failed", errMsg, audit, nil)
			return
		}
		if rec.Dir != nil {
			s.ensureDirSelectionVisible(rec)
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{"ok": true, "view": s.snapView(&snap), "action": action, "path": d.Path}
		if target != "" {
			fields["target"] = target
		}
		if action == "chmod" && chmodMode != "" {
			fields["mode"] = chmodMode
		}
		if action == "link" && linkTarget != "" {
			fields["link_target"] = linkTarget
		}
		if action == "mark" || action == "clear-marks" || action == "delete-marks" ||
			action == "copy-marks" || action == "rename" || action == "delete" || action == "copy" {
			fields["marks"] = visibleDirMarks(d)
		}
		if action == "show-hidden" || action == "show-backups" ||
			showHiddenArg != nil || showBackupsArg != nil {
			fields["show_hidden"] = d.ShowHidden
			fields["show_backups"] = d.ShowBackups
		}
		if openedFile != nil {
			fields["view_id"] = openedFile.ID
			fields["opened_path"] = openedFile.Title
		} else {
			fields["view_id"] = rec.ID
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	}
	finish := func() {
		if derr == nil && errMsg == "" && flagsApplied == false &&
			(showHiddenArg != nil || showBackupsArg != nil) {
			nextHidden := d.ShowHidden
			if showHiddenArg != nil {
				nextHidden = *showHiddenArg
			}
			nextBackups := d.ShowBackups
			if showBackupsArg != nil {
				nextBackups = *showBackupsArg
			}
			s.deferDirSetVisibility(rec, nextHidden, nextBackups, func(uerr error) {
				derr = uerr
				if derr == nil {
					flagsApplied = true
				}
				finishTail()
			})
			return
		}
		finishTail()
	}
	switch action {
	case "refresh":
		s.deferDirRefresh(rec, func(err error) {
			if err != nil {
				derr = err
			}
			finish()
		})
		return
	case "navigate":
		pathArg, perr := dirReqOptString(req, "path")
		if perr != nil {
			s.respondError(id, "invalid_request", perr.Error(), audit, nil)
			return
		}
		if pathArg == nil || *pathArg == "" {
			s.respondError(id, "invalid_request", "dir navigate needs path", audit, nil)
			return
		}
		norm, nerr := s.dirNavigatePrepare(d, *pathArg)
		if nerr != nil {
			errMsg = nerr.Error()
			break
		}
		s.deferDirNavigate(rec, norm, true, func(err error) {
			if err != nil {
				errMsg = err.Error()
			}
			finish()
		})
		return
	case "up":
		parent, hasParent := s.dirParentTarget(d)
		if hasParent == false && (d.Path == "." || d.Path == "") {
			// launch cwd is the default/base directory, not a navigation boundary:
			// up from the base attempts the OS parent directory.
			parent, hasParent = "..", true
		}
		if hasParent == false || parent == d.Path || parent == "" {
			// already at the confinement root: still refresh so callers see a
			// deterministic no-op
			s.deferDirRefresh(rec, func(err error) {
				if err != nil {
					derr = err
				}
				finish()
			})
			return
		}
		norm, nerr := s.dirNavigatePrepare(d, parent)
		if nerr != nil {
			errMsg = nerr.Error()
			break
		}
		s.deferDirNavigate(rec, norm, true, func(err error) {
			if err != nil {
				errMsg = err.Error()
			}
			finish()
		})
		return
	case "back":
		if len(d.History) == 0 {
			s.respondError(id, "event_failed", "no previous directory", audit, nil)
			return
		}
		prev := d.History[len(d.History)-1]
		d.History = d.History[:len(d.History)-1]
		norm, nerr := s.dirNavigatePrepare(d, prev)
		if nerr != nil {
			errMsg = nerr.Error()
			break
		}
		s.deferDirNavigate(rec, norm, false, func(err error) {
			if err != nil {
				errMsg = err.Error()
			}
			finish()
		})
		return
	case "move":
		delta := 0
		if v := jsonGet(req, "delta"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok {
				s.respondError(id, "invalid_request", "dir move delta must be an integer", audit, nil)
				return
			}
			delta = n
		}
		rows := dirRowCount(d)
		if rows > 0 {
			nc := d.Cursor + delta
			if nc < 0 {
				nc = 0
			}
			if nc >= rows {
				nc = rows - 1
			}
			d.Cursor = nc
		}
	case "select":
		idx, ok := 0, false
		if v := jsonGet(req, "index"); v != nil && v.Kind != JSONNull {
			n, ok2 := jsonIntStrict(v)
			if !ok2 || n < 0 {
				s.respondError(id, "invalid_request", "dir select index must be a non-negative integer", audit, nil)
				return
			}
			idx, ok = n, true
		}
		if !ok {
			if v := jsonGet(req, "row"); v != nil && v.Kind != JSONNull {
				n, ok2 := jsonIntStrict(v)
				if !ok2 || n < 0 {
					s.respondError(id, "invalid_request", "dir select row must be a non-negative integer", audit, nil)
					return
				}
				idx = n
			} else {
				s.respondError(id, "invalid_request", "dir select needs index", audit, nil)
				return
			}
		}
		rows := dirRowCount(d)
		if rows == 0 {
			d.Cursor = 0
		} else {
			if idx >= rows {
				idx = rows - 1
			}
			d.Cursor = idx
		}
	case "filter":
		val := ""
		if v := jsonGet(req, "value"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "dir filter value must be a string", audit, nil)
				return
			}
			val = v.Str
		}
		if len(val) > 256 {
			val = TruncBytes(val, 256)
		}
		d.Filter = val
		rows := dirRowCount(d)
		if rows > 0 && d.Cursor >= rows {
			d.Cursor = rows - 1
		}
		if rows == 0 {
			d.Cursor = 0
		}
		d.Revision++
	case "sort":
		val := ""
		if v := jsonGet(req, "value"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "dir sort value must be a string", audit, nil)
				return
			}
			val = v.Str
		}
		toggle, terr := dirReqOptBool(req, "toggle")
		if terr != nil {
			s.respondError(id, "invalid_request", terr.Error(), audit, nil)
			return
		}
		if !validDirSortMode(val) {
			s.respondError(id, "invalid_request",
				"dir sort supports name, size, time, name-asc, name-desc, size-asc, size-desc, time-asc, time-desc",
				audit, nil)
			return
		}
		next := canonicalDirSortMode(val)
		if toggle {
			reqField, reqDesc := dirSortField(val)
			curField, curDesc := dirSortField(d.Sort)
			if reqField == curField {
				reqDesc = curDesc == false
			}
			next = reqField + "-" + dirSortDirection(reqDesc)
		}
		selID, selPath := dirSelectedIdentity(d)
		d.Sort = next
		d.Revision++
		// Keep the selected entry across re-sorting (Bred selectFile by name);
		// if it disappeared while filtered, clamp the cursor safely.
		dirRestoreSelection(d, selID, selPath)
	case "enter":
		row, ok := s.dirSelectedRow(d)
		if !ok {
			errMsg = "no selected directory entry"
			break
		}
		targetPath := ""
		if row.Kind == "dir" {
			// row text first cell is the entry name
			name := row.Cells[0].Text
			targetPath = dirChildPath(d.Path, name)
		} else {
			errMsg = "selected entry is not a directory"
			break
		}
		norm, nerr := s.dirNavigatePrepare(d, targetPath)
		if nerr != nil {
			errMsg = nerr.Error()
			break
		}
		s.deferDirNavigate(rec, norm, true, func(err error) {
			if err != nil {
				errMsg = err.Error()
			}
			finish()
		})
		return
	case "open":
		row, ok := s.dirSelectedRow(d)
		if !ok {
			errMsg = "no selected directory entry"
			break
		}
		if row.Kind == "dir" {
			name := row.Cells[0].Text
			targetPath := dirChildPath(d.Path, name)
			norm, nerr := s.dirNavigatePrepare(d, targetPath)
			if nerr != nil {
				errMsg = nerr.Error()
				break
			}
			s.deferDirNavigate(rec, norm, true, func(err error) {
				if err != nil {
					errMsg = err.Error()
				}
				finish()
			})
			return
		}
		name := row.Cells[0].Text
		filePath := dirChildPath(d.Path, name)
		// A symlink row pointing at a directory opens as a directory view
		// using normal OS symlink semantics.
		if full, exists, cerr := s.dirConfine(filePath); cerr == nil && exists {
			if fi, sterr := os.Stat(full); sterr == nil && fi.IsDir() {
				norm, nerr := s.dirNavigatePrepare(d, filePath)
				if nerr != nil {
					errMsg = nerr.Error()
					break
				}
				s.deferDirNavigate(rec, norm, true, func(err error) {
					if err != nil {
						errMsg = err.Error()
					}
					finish()
				})
				return
			}
		}
		var opened *serviceViewRec
		var code, msg string
		if isMarkdownPath(filePath) && !editableOpen {
			opened, code, msg = s.openMarkdownInternal(filePath, openIn, orientation, replace, nil)
		} else {
			opened, code, msg = s.openFileInternal(filePath, filePath, 1, 1, openIn, orientation, replace)
		}
		if opened == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		openedFile = opened
	case "create":
		target, derr = s.dirOpCreate(rec, req)
	case "mkdir":
		target, derr = s.dirOpMkdir(rec, req)
	case "rename":
		target, derr = s.dirOpRename(rec, req)
	case "delete":
		target, derr = s.dirOpDelete(rec, req)
	case "copy":
		target, derr = s.dirOpCopy(rec, req)
	case "mark":
		target, derr = s.dirOpMark(rec, req)
	case "clear-marks":
		s.dirOpClearMarks(rec)
	case "delete-marks":
		target, derr = s.dirOpDeleteMarks(rec, req)
	case "copy-marks":
		target, derr = s.dirOpCopyMarks(rec, req)
	case "chmod":
		target, chmodMode, derr = s.dirOpChmod(rec, req)
	case "touch":
		target, derr = s.dirOpTouch(rec, req)
	case "link":
		target, linkTarget, derr = s.dirOpLink(rec, req)
	case "reveal":
		s.dirOpRevealMaybeAsync(rec, req, func(t string, err error) {
			target = t
			derr = err
			finish()
		})
		return
	case "show-hidden":
		nextHidden := d.ShowHidden == false
		if showHiddenArg != nil {
			nextHidden = *showHiddenArg
		}
		nextBackups := d.ShowBackups
		if showBackupsArg != nil {
			nextBackups = *showBackupsArg
		}
		s.deferDirSetVisibility(rec, nextHidden, nextBackups, func(err error) {
			derr = err
			if derr == nil {
				flagsApplied = true
			}
			finish()
		})
		return
	case "show-backups":
		nextBackups := d.ShowBackups == false
		if showBackupsArg != nil {
			nextBackups = *showBackupsArg
		}
		nextHidden := d.ShowHidden
		if showHiddenArg != nil {
			nextHidden = *showHiddenArg
		}
		s.deferDirSetVisibility(rec, nextHidden, nextBackups, func(err error) {
			derr = err
			if derr == nil {
				flagsApplied = true
			}
			finish()
		})
		return
	default:
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown dir action: %s (supported: refresh, up, back, navigate, move, select, enter, open, filter, sort, create, mkdir, rename, delete, copy, mark, clear-marks, delete-marks, copy-marks, chmod, touch, link, reveal, show-hidden, show-backups)", TruncBytes(action, 60)),
			audit, nil)
		return
	}
	finish()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
