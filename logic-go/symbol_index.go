package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Per-context live syntactic symbol index (todo 067, SYMBOLS.md §5)          */

const (
	symbolIndexProviderVersion   = "trich-index-1"
	symbolIndexSchema            = "trich-symbol-cache"
	symbolIndexCacheVersion      = 2
	symbolIndexMaxFiles          = 10000
	symbolIndexMaxSymbols        = 250000
	symbolIndexMaxScanBytes      = 64 << 20
	symbolIndexMaxMemoryEstimate = 64 << 20
	symbolIndexEstimatePerRecord = 128
	symbolIndexMaxFileBytes      = 4 << 20
	symbolIndexCacheMaxFileBytes = 16 << 20
	symbolIndexCacheMaxDirBytes  = 64 << 20
	symbolIndexDefaultWatchMs    = 100
	symbolIndexMaxOverlayBytes   = 4 << 20
	symbolIndexCacheStaleTmpAge  = time.Hour
)

var (
	errIndexCancelled   = errors.New("index cancelled")
	errIndexTimedOut    = errors.New("index timed out")
	errIndexStopped     = errors.New("index stopped")
	errIndexUnsupported = errors.New("index language unsupported")
	errIndexDisabled    = errors.New("index disabled")

	errSymbolCacheTooLarge = errors.New("symbol cache entry too large")
)

var symbolIndexSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "third_party": true,
	"dist": true, "build": true, "target": true, ".cache": true,
	".venv": true, "venv": true, "__pycache__": true,
}

var symbolIndexBinaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true,
	".ico": true, ".pdf": true, ".zip": true, ".gz": true, ".tgz": true,
	".bz2": true, ".xz": true, ".7z": true, ".rar": true, ".so": true,
	".a": true, ".o": true, ".obj": true, ".exe": true, ".dll": true,
	".dylib": true, ".class": true, ".jar": true, ".war": true, ".pyc": true,
	".pyo": true, ".wasm": true, ".ttf": true, ".otf": true, ".woff": true,
	".woff2": true, ".mp3": true, ".mp4": true, ".mov": true, ".avi": true,
	".sqlite": true, ".db": true, ".bin": true, ".dat": true, ".DS_Store": true,
}

type symbolBufferSnapshot struct {
	Name     string
	Text     string
	Modified bool
}

type indexFile struct {
	RootKey       string        `json:"root_key"`
	RootPath      string        `json:"root_path"`
	Path          string        `json:"path"`
	RootRelPath   string        `json:"root_rel_path"`
	Language      string        `json:"language"`
	Size          int64         `json:"size"`
	MtimeNs       int64         `json:"mtime_ns"`
	ContentHash   string        `json:"content_sha256"`
	ParserVersion string        `json:"parser_version"`
	Symbols       []indexSymbol `json:"symbols,omitempty"`
	Refs          []indexRef    `json:"refs,omitempty"`
	Imports       []indexImport `json:"imports,omitempty"`
	Scopes        []indexScope  `json:"scopes,omitempty"`
	Truncated     bool          `json:"truncated,omitempty"`

	// Runtime-only fields (never persisted).
	RootID    string `json:"-"`
	RootAlias string `json:"-"`
	canonAbs  string
	buffer    bool
}

func (f *indexFile) isBuffer() bool { return f != nil && f.buffer }

type symbolIndex struct {
	workAbs   string
	workCanon string
	contextID string

	buildSem chan struct{}

	mu             sync.Mutex
	roots          []symbolRoot
	rootsKey       string
	contextKey     string
	files          map[string]*indexFile
	overlays       map[string]*indexFile
	cacheMemory    map[string]*indexFile
	cacheLoaded    bool
	cacheOK        bool
	cacheDirty     bool
	cacheDirtyKeys map[string]bool
	cacheLastMs    float64
	lastCacheAt    time.Time
	cacheEnabled   bool
	cacheRemoved   int
	built          bool
	active         bool
	revision       int
	filesCount     int
	bytesScanned   int64
	symbolCount    int
	skipped        map[string]int64
	truncated      bool
	lastScanNs     int64
	watchBusy      bool
	watchLast      time.Time
	cacheWarm      bool
	fsWatchFD      int
	fsWatchOK      bool
	fsWatchDirs    map[string]bool
	combinedCache  []*indexFile
	combinedRev    int
	combinedValid  bool
}

func newSymbolIndex(workAbs, workCanon, contextID string, roots []symbolRoot) *symbolIndex {
	contextID = safeSymbolText(contextID, 128)
	return &symbolIndex{
		workAbs: workAbs, workCanon: workCanon, contextID: contextID,
		buildSem: make(chan struct{}, 1),
		files:    map[string]*indexFile{}, overlays: map[string]*indexFile{},
		skipped: map[string]int64{}, fsWatchFD: -1,
		cacheEnabled: true,
		rootsKey:     symbolRootsSignature(roots),
		contextKey:   symbolIndexCacheKey(roots),
	}
}

func symbolIndexRootKey(canon string) string {
	sum := sha256.Sum256([]byte("trich-symbol-root-v1\x00" + canon))
	return hex.EncodeToString(sum[:])[:16]
}

func symbolRootsSignature(roots []symbolRoot) string {
	parts := make([]string, 0, len(roots))
	for _, r := range roots {
		key := r.Canon
		if key == "" {
			key = r.Abs
		}
		parts = append(parts, r.ID+"\x00"+key)
	}
	sort.Strings(parts)
	return strings.Join(parts, "\x01")
}

func symbolIndexCacheKey(roots []symbolRoot) string {
	// Shared symbol cache key: same canonical root set across contexts,
	// profiles and work-root aliases maps to one database, while a different
	// root set yields a different file. Schema/provider/version are mixed in
	// so an upgrade never mistakes an old database for the new format.
	keys := make([]string, 0, len(roots))
	for _, r := range roots {
		keys = append(keys, symbolIndexRootKey(rootKeyCanon(r)))
	}
	sort.Strings(keys)
	input := "trich-symbol-cache-roots-v1\x00" +
		symbolIndexSchema + "\x00" +
		strconvItoa(int64(symbolIndexCacheVersion)) + "\x00" +
		strconvItoa(int64(symbolCachePayloadVersion)) + "\x00" +
		symbolIndexProviderVersion + "\x00" +
		strings.Join(keys, "\x00")
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:32]
}

// symbolIndexContextKey is the legacy per-context cache key. It is retained to
// locate and migrate an old cache database on first start after upgrade.
func symbolIndexContextKey(workCanon, contextID string, roots []symbolRoot) string {
	keys := make([]string, 0, len(roots))
	for _, r := range roots {
		key := r.Canon
		if key == "" {
			key = r.Abs
		}
		keys = append(keys, symbolIndexRootKey(key))
	}
	sort.Strings(keys)
	input := "trich-symbol-cache-context-v1\x00" + workCanon + "\x00" + strings.Join(keys, "\x00") + "\x00" + contextID
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:32]
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func indexHasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == 0 || c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

func safeIndexRootAlias(alias string) bool {
	if alias == "." || alias == ".." {
		return true
	}
	if alias == "" || len(alias) > 4096 || indexHasControl(alias) || strings.HasPrefix(alias, "/") {
		return false
	}
	if len(alias) >= 2 && isAlphaASCII(alias[0]) && alias[1] == ':' {
		return false
	}
	clean := path.Clean(alias)
	if clean != alias || clean == "." || clean == ".." {
		return false
	}
	segments := strings.Split(alias, "/")
	seenNormal := false
	for _, seg := range segments {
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

func safeIndexRootRelPath(rel string) bool {
	if rel == "" || rel == "." || len(rel) > 4096 || indexHasControl(rel) || strings.HasPrefix(rel, "/") {
		return false
	}
	if len(rel) >= 2 && isAlphaASCII(rel[0]) && rel[1] == ':' {
		return false
	}
	if strings.Contains(rel, "\\") {
		return false
	}
	clean := path.Clean(rel)
	if clean != rel {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func combineRootAliasPath(alias, rel string) string {
	if alias == "" || alias == "." {
		return rel
	}
	p := path.Clean(alias + "/" + rel)
	if p == "." {
		return rel
	}
	return p
}

func indexRelFromRoot(root symbolRoot, absOrCanon string) (string, bool) {
	base := root.Canon
	if base == "" {
		base = root.Abs
	}
	target := absOrCanon
	if root.Canon != "" && filepath.IsAbs(absOrCanon) {
		if c, ok := resolveCanonicalAllowMissing(absOrCanon); ok {
			target = c
		}
	}
	if !pathInsideCanonical(base, target) {
		return "", false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if !safeIndexRootRelPath(rel) {
		return "", false
	}
	return rel, true
}

func indexOwnerRoot(roots []symbolRoot, absPath string) (int, string, string, bool) {
	// Deepest active root containing the path; canonical first, then lexical.
	canon := absPath
	usedCanon := false
	if filepath.IsAbs(absPath) {
		if c, ok := resolveCanonicalAllowMissing(absPath); ok {
			canon = c
			usedCanon = true
		}
	}
	best := -1
	bestLen := -1
	for i, r := range roots {
		base := r.Canon
		if base == "" {
			base = r.Abs
		}
		if pathInsideCanonical(base, canon) && len(base) > bestLen {
			best = i
			bestLen = len(base)
		}
	}
	if best >= 0 && usedCanon {
		rel, ok := indexRelFromRoot(roots[best], canon)
		return best, rel, canon, ok
	}
	best = -1
	bestLen = -1
	cleanAbs := filepath.Clean(absPath)
	for i, r := range roots {
		if pathInsideCanonical(r.Abs, cleanAbs) && len(r.Abs) > bestLen {
			best = i
			bestLen = len(r.Abs)
		}
	}
	if best < 0 {
		return -1, "", canon, false
	}
	rel, err := filepath.Rel(roots[best].Abs, cleanAbs)
	if err != nil {
		return -1, "", canon, false
	}
	rel = filepath.ToSlash(rel)
	if !safeIndexRootRelPath(rel) {
		return -1, "", canon, false
	}
	return best, rel, canon, true
}

func indexOwnerRootIDByAbs(roots []symbolRoot, absPath string) string {
	bestID := ""
	bestLen := -1
	clean := filepath.Clean(absPath)
	for _, r := range roots {
		if pathInsideCanonical(r.Abs, clean) && len(r.Abs) > bestLen {
			bestLen = len(r.Abs)
			bestID = r.ID
		}
	}
	return bestID
}

func indexLooksBinary(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	for i := 0; i < n; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}

func indexIsBinaryExt(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	if ext == "" {
		return false
	}
	return symbolIndexBinaryExts[ext]
}

func cloneIndexFileMeta(ex *indexFile, size, mtime int64) *indexFile {
	cp := *ex
	cp.Size = size
	cp.MtimeNs = mtime
	return &cp
}

func cloneCacheEntry(ce *indexFile, root symbolRoot, lang, rel string) *indexFile {
	cp := *ce
	cp.RootKey = symbolIndexRootKey(root.Canon)
	if cp.RootKey == "" && root.Canon == "" {
		cp.RootKey = symbolIndexRootKey(root.Abs)
	}
	cp.RootID = root.ID
	cp.RootAlias = root.Alias
	cp.RootPath = root.Alias
	cp.RootRelPath = rel
	cp.Path = combineRootAliasPath(root.Alias, rel)
	cp.Language = lang
	cp.ParserVersion = indexParserVersionForLanguage(lang)
	cp.buffer = false
	base := root.Canon
	if base == "" {
		base = root.Abs
	}
	cp.canonAbs = filepath.Join(base, filepath.FromSlash(rel))
	return &cp
}

func (idx *symbolIndex) acquireBuild(ctx *symbolQueryCtx) error {
	var timer *time.Timer
	var timeout <-chan time.Time
	if ctx != nil && !ctx.deadline.IsZero() {
		rem := time.Until(ctx.deadline)
		if rem <= 0 {
			return errIndexTimedOut
		}
		timer = time.NewTimer(rem)
		timeout = timer.C
		defer timer.Stop()
	}
	var cancel <-chan struct{}
	var stop <-chan struct{}
	if ctx != nil {
		cancel = ctx.cancel
		if ctx.stopCh != nil {
			stop = ctx.stopCh
			// copy channel
		}
	}
	select {
	case idx.buildSem <- struct{}{}:
		return nil
	case <-cancel:
		return errIndexCancelled
	case <-stop:
		return errIndexStopped
	case <-timeout:
		return errIndexTimedOut
	}
}

func (idx *symbolIndex) releaseBuild() {
	select {
	case <-idx.buildSem:
	default:
	}
}

func ctxCheckIndex(ctx *symbolQueryCtx) error {
	if ctx == nil {
		return nil
	}
	if ctx.cancelled() {
		return errIndexCancelled
	}
	if ctx.stopped() {
		return errIndexStopped
	}
	if ctx.timedOut() {
		return errIndexTimedOut
	}
	return nil
}

/* ------------------------------------------------------------------------- */
/* Cache directory, load, write, prune */

func symbolCacheBaseDir() (string, bool) {
	if x := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); x != "" {
		if !filepath.IsAbs(x) {
			return "", false
		}
		return filepath.Join(x, "trich", "symbols"), true
	}
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" || !filepath.IsAbs(home) {
		return "", false
	}
	return filepath.Join(home, ".cache", "trich", "symbols"), true
}

func symbolCacheFileInfoOwned(fi os.FileInfo) bool {
	if fi == nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return int(st.Uid) == os.Getuid()
}

var errSymbolCacheUnsafeFile = errors.New("symbol cache file unsafe")

// validateSymbolCacheFileInfo enforces owner-only regular files with mode 0600,
// no symlink/hardlink, current-user ownership, and no setuid/setgid/sticky bits.
func validateSymbolCacheFileInfo(fi os.FileInfo) error {
	if fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return errSymbolCacheUnsafeFile
	}
	if fi.Mode().Perm() != 0o600 || fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errSymbolCacheUnsafeFile
	}
	if !symbolCacheFileInfoOwned(fi) {
		return errSymbolCacheUnsafeFile
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
		return errSymbolCacheUnsafeFile
	}
	return nil
}

func removeSymbolCacheFileIfSame(path string, expect os.FileInfo) int {
	fi, err := os.Lstat(path)
	if err != nil || validateSymbolCacheFileInfo(fi) != nil {
		return 0
	}
	if expect != nil && !os.SameFile(expect, fi) {
		return 0
	}
	if os.Remove(path) != nil {
		return 0
	}
	// A crash with synchronous=OFF may leave a rollback journal sidecar;
	// remove it safely alongside a discarded cache database so it cannot
	// be replayed into the rebuilt database. Never follow symlinks.
	if jfi, jerr := os.Lstat(path + "-journal"); jerr == nil &&
		jfi.Mode()&os.ModeSymlink == 0 && jfi.Mode().IsRegular() &&
		symbolCacheFileInfoOwned(jfi) {
		// Only remove the sidecar if no replacement database was recreated
		// at the path while we discarded the old inode.
		if _, derr := os.Lstat(path); os.IsNotExist(derr) {
			_ = os.Remove(path + "-journal")
		}
	}
	return 1
}

func removeSymbolCacheFile(path string) int {
	return removeSymbolCacheFileIfSame(path, nil)
}

func ensureSymbolCacheDir() (string, bool) {
	dir, ok := symbolCacheBaseDir()
	if !ok {
		return "", false
	}
	parent := filepath.Dir(dir)
	checkDir := func(p string, wantMode os.FileMode) bool {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() || !symbolCacheFileInfoOwned(fi) {
			return false
		}
		if wantMode != 0 && fi.Mode().Perm() != wantMode {
			if os.Chmod(p, wantMode) != nil {
				return false
			}
			fi, err = os.Lstat(p)
			if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() ||
				!symbolCacheFileInfoOwned(fi) || fi.Mode().Perm() != wantMode {
				return false
			}
		}
		return true
	}
	if fi, err := os.Lstat(parent); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() || !symbolCacheFileInfoOwned(fi) {
			return "", false
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if gfi, gerr := os.Lstat(filepath.Dir(parent)); gerr == nil {
		if gfi.Mode()&os.ModeSymlink != 0 || !gfi.IsDir() {
			return "", false
		}
	} else if !errors.Is(gerr, os.ErrNotExist) {
		return "", false
	}
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() || !symbolCacheFileInfoOwned(fi) {
			return "", false
		}
		if !checkDir(dir, 0o700) {
			return "", false
		}
		return dir, true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	// Create parents; verify neither the parent nor final component is a
	// symlink and both stay owner-only.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false
	}
	if !checkDir(parent, 0) || !checkDir(dir, 0o700) {
		return "", false
	}
	return dir, true
}

func (idx *symbolIndex) cacheFilePath() (string, bool) {
	idx.mu.Lock()
	contextKey := idx.contextKey
	idx.mu.Unlock()
	dir, ok := ensureSymbolCacheDir()
	if !ok || contextKey == "" {
		return "", false
	}
	return filepath.Join(dir, contextKey+".db"), true
}

func validateCachedFileEntry(ce *indexFile, roots map[string]symbolRoot) *indexFile {
	if ce == nil {
		return nil
	}
	root, ok := roots[ce.RootKey]
	if !ok {
		return nil
	}
	lang := ce.Language
	if lang != "c" && lang != "go" && lang != "js" && lang != "python" {
		return nil
	}
	if ce.ParserVersion != indexParserVersionForLanguage(lang) || ce.RootKey != symbolIndexRootKey(rootKeyCanon(root)) {
		return nil
	}
	if !safeIndexRootRelPath(ce.RootRelPath) || ce.RootRelPath != filepath.ToSlash(filepath.Clean(ce.RootRelPath)) {
		return nil
	}
	if ce.Size < 0 || ce.Size > symbolIndexMaxFileBytes {
		return nil
	}
	if len(ce.ContentHash) != 64 {
		return nil
	}
	// The cache database is shared across contexts with the same canonical
	// roots even when their work-root-relative aliases differ. Validate that
	// the stored path pair is safe and internally consistent; cloneCacheEntry
	// below re-derives the active context's root alias/path, so cached alias
	// strings are never returned directly.
	if !safeIndexRootAlias(ce.RootPath) {
		return nil
	}
	wantPath := combineRootAliasPath(ce.RootPath, ce.RootRelPath)
	if ce.Path != wantPath || !safeIndexRootAlias(ce.Path) {
		return nil
	}
	if len(ce.Symbols) > indexMaxFileSymbols || len(ce.Refs) > indexMaxFileRefs ||
		len(ce.Imports) > indexMaxFileImports || len(ce.Scopes) > indexMaxFileScopes {
		return nil
	}
	for _, s := range ce.Symbols {
		if s.Name == "" || len(s.Name) > symbolMaxCandidateName || indexHasControl(s.Name) ||
			s.Line < 1 || s.Col < 1 || len(s.Scope) > symbolMaxScopeBytes || indexHasControl(s.Scope) {
			return nil
		}
		if s.Role != "definition" && s.Role != "declaration" && s.Role != "reference" {
			return nil
		}
	}
	for _, r := range ce.Refs {
		if r.Name == "" || len(r.Name) > symbolMaxCandidateName || indexHasControl(r.Name) || r.Line < 1 || r.Col < 1 {
			return nil
		}
	}
	for _, imp := range ce.Imports {
		if imp.Path == "" || len(imp.Path) > indexMaxImportPathByte || indexHasControl(imp.Path) {
			return nil
		}
	}
	return cloneCacheEntry(ce, root, lang, ce.RootRelPath)
}

func rootKeyCanon(r symbolRoot) string {
	if r.Canon != "" {
		return r.Canon
	}
	return r.Abs
}

func (idx *symbolIndex) noteCacheRemoved(n int) {
	if idx == nil || n <= 0 {
		return
	}
	idx.mu.Lock()
	idx.cacheRemoved += n
	idx.mu.Unlock()
}

func (idx *symbolIndex) loadCache(roots []symbolRoot) map[string]*indexFile {
	empty := map[string]*indexFile{}
	if !idx.cacheEnabled {
		return empty
	}
	dir, ok := ensureSymbolCacheDir()
	if !ok {
		return empty
	}
	cacheKey := symbolIndexCacheKey(roots)
	if cacheKey == "" {
		return empty
	}
	primary := filepath.Join(dir, cacheKey+".db")
	_, statErr := os.Lstat(primary)
	primaryExisted := statErr == nil
	out, loaded, removed := sqliteSymbolCacheLoad(primary, roots)
	if removed > 0 {
		idx.noteCacheRemoved(removed)
	}
	if loaded || primaryExisted {
		return out
	}
	// Fallback/migration from the old per-context cache name when the shared
	// root-set database does not exist yet. The legacy file is only read with
	// the same strict validation and is removed once copied safely.
	legacyKey := symbolIndexContextKey(idx.workCanon, idx.contextID, roots)
	if legacyKey == "" || legacyKey == cacheKey {
		return out
	}
	legacyPath := filepath.Join(dir, legacyKey+".db")
	legacyEntries, legacyLoaded, legacyRemoved := sqliteSymbolCacheLoad(legacyPath, roots)
	if legacyRemoved > 0 {
		idx.noteCacheRemoved(legacyRemoved)
	}
	if !legacyLoaded {
		return out
	}
	dirty := make(map[string]bool, len(legacyEntries))
	for key := range legacyEntries {
		dirty[key] = true
	}
	if len(dirty) > 0 {
		if err := sqliteSymbolCacheWrite(primary, dirty, legacyEntries); err != nil {
			// Keep the warm legacy entries in memory and retry migration on
			// the next start; the old cache is discarded only after success.
			return legacyEntries
		}
	}
	if r := removeSymbolCacheFile(legacyPath); r > 0 {
		idx.noteCacheRemoved(r)
	}
	return legacyEntries
}

func (idx *symbolIndex) writeCache(ctx *symbolQueryCtx) {
	if !idx.cacheEnabled {
		return
	}
	dir, ok := ensureSymbolCacheDir()
	if !ok {
		return
	}
	start := time.Now()
	idx.mu.Lock()
	contextKey := idx.contextKey
	files := make(map[string]*indexFile, len(idx.files))
	for key, f := range idx.files {
		if f == nil || f.buffer {
			continue
		}
		cp := *f
		cp.RootID = ""
		cp.RootAlias = ""
		cp.canonAbs = ""
		cp.buffer = false
		files[key] = &cp
	}
	dirty := make(map[string]bool, len(idx.cacheDirtyKeys))
	for key := range idx.cacheDirtyKeys {
		dirty[key] = true
	}
	idx.mu.Unlock()
	if ctx != nil {
		if err := ctxCheckIndex(ctx); err != nil {
			return
		}
	}
	final := filepath.Join(dir, contextKey+".db")
	if err := sqliteSymbolCacheWrite(final, dirty, files); err != nil {
		if errors.Is(err, errSymbolCacheTooLarge) {
			if _, lerr := os.Lstat(final); os.IsNotExist(lerr) {
				idx.noteCacheRemoved(1)
			}
		}
		return
	}
	// Prune total cache directory budget (64 MiB) deterministically by mtime
	// ascending then lexical name, keeping the new database bounded. Stale
	// leftover temp/legacy JSON cache files are removed safely (regular files
	// only, never following symlinks). Live SQLite journals belong to an
	// active writer and are never removed by another process's prune pass.
	removed := 0
	if entries, derr := os.ReadDir(dir); derr == nil {
		type oldFile struct {
			name string
			size int64
			mod  time.Time
		}
		var olds []oldFile
		var total int64
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			name := de.Name()
			full := filepath.Join(dir, name)
			if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".tmp") {
				fi, serr := os.Lstat(full)
				if serr == nil && fi.Mode()&os.ModeSymlink == 0 &&
					fi.Mode().IsRegular() && symbolCacheFileInfoOwned(fi) &&
					time.Since(fi.ModTime()) > symbolIndexCacheStaleTmpAge {
					if os.Remove(full) == nil {
						removed++
					}
				}
				continue
			}
			if strings.HasPrefix(name, ".") {
				continue
			}
			if strings.HasSuffix(name, ".json") {
				// Legacy JSON symbol caches are replaced by SQLite caches.
				fi, serr := os.Lstat(full)
				if serr == nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular() &&
					symbolCacheFileInfoOwned(fi) && os.Remove(full) == nil {
					removed++
				}
				continue
			}
			if strings.HasSuffix(name, ".db-journal") {
				base := strings.TrimSuffix(name, "-journal")
				if _, berr := os.Lstat(filepath.Join(dir, base)); berr == nil {
					// Live database journal: leave for SQLite/the owner writer.
					continue
				}
				fi, serr := os.Lstat(full)
				if serr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() ||
					!symbolCacheFileInfoOwned(fi) {
					continue
				}
				total += fi.Size()
				olds = append(olds, oldFile{name: name, size: fi.Size(), mod: fi.ModTime()})
				continue
			}
			if !strings.HasSuffix(name, ".db") {
				continue
			}
			if name == contextKey+".db" {
				fi, serr := os.Lstat(full)
				if serr == nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular() &&
					symbolCacheFileInfoOwned(fi) {
					total += fi.Size()
				}
				continue
			}
			fi, serr := os.Lstat(full)
			if serr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() ||
				!symbolCacheFileInfoOwned(fi) {
				continue
			}
			total += fi.Size()
			olds = append(olds, oldFile{name: name, size: fi.Size(), mod: fi.ModTime()})
		}
		sort.Slice(olds, func(i, j int) bool {
			if !olds[i].mod.Equal(olds[j].mod) {
				return olds[i].mod.Before(olds[j].mod)
			}
			return olds[i].name < olds[j].name
		})
		for _, old := range olds {
			if total <= symbolIndexCacheMaxDirBytes {
				break
			}
			full := filepath.Join(dir, old.name)
			fi, serr := os.Lstat(full)
			if serr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() ||
				!symbolCacheFileInfoOwned(fi) || fi.ModTime().After(old.mod) {
				continue
			}
			if os.Remove(full) == nil {
				removed++
				total -= old.size
				if strings.HasSuffix(old.name, ".db") {
					// Best-effort cleanup of an orphaned journal only after its
					// database is gone and only for a safe regular owned file.
					jp := full + "-journal"
					if jfi, jerr := os.Lstat(jp); jerr == nil && jfi.Mode()&os.ModeSymlink == 0 &&
						jfi.Mode().IsRegular() && symbolCacheFileInfoOwned(jfi) {
						_ = os.Remove(jp)
					}
				}
			}
		}
		idx.noteCacheRemoved(removed)
	}
	idx.mu.Lock()
	for key := range dirty {
		delete(idx.cacheDirtyKeys, key)
	}
	idx.cacheDirty = len(idx.cacheDirtyKeys) > 0
	idx.cacheLastMs = float64(time.Since(start).Microseconds()) / 1000.0
	idx.lastCacheAt = time.Now()
	idx.mu.Unlock()
}

func strconvItoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [24]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

/* ------------------------------------------------------------------------- */
/* Discovery and incremental sync */

func (idx *symbolIndex) cacheFileName() string {
	idx.mu.Lock()
	key := idx.contextKey
	idx.mu.Unlock()
	return key
}

func (idx *symbolIndex) ensureSynced(ctx *symbolQueryCtx) error {
	if err := idx.acquireBuild(ctx); err != nil {
		return err
	}
	defer idx.releaseBuild()
	buffersSet := ctx != nil && ctx.buffersSet
	var buffers []symbolBufferSnapshot
	if ctx != nil {
		buffers = ctx.buffers
	}
	if err := idx.syncDiskLocked(ctx); err != nil {
		return err
	}
	if buffersSet {
		if err := idx.syncOverlaysLocked(ctx, buffers); err != nil {
			return err
		}
	}
	return nil
}

func (idx *symbolIndex) syncDiskLocked(ctx *symbolQueryCtx) error {
	if err := ctxCheckIndex(ctx); err != nil {
		return err
	}
	start := time.Now()
	var roots []symbolRoot
	if ctx != nil && len(ctx.roots) > 0 {
		roots = ctx.roots
	} else {
		roots = idx.rootsSnapshot()
	}
	rootsSig := symbolRootsSignature(roots)
	contextKey := symbolIndexCacheKey(roots)
	// Lightweight directory watch (Linux inotify) lets warm queries skip the
	// full stat walk when nothing changed while still surfacing external
	// create/modify/delete/rename immediately. Falls back to full scans when
	// inotify is unavailable.
	idx.initFSWatches(roots)
	fsDirty := idx.drainFSWatches()
	idx.mu.Lock()
	alreadyBuilt := idx.built
	watchOK := idx.fsWatchOK
	idx.mu.Unlock()
	idx.mu.Lock()
	rootsChanged := rootsSig != idx.rootsKey || contextKey != idx.contextKey
	if rootsChanged {
		idx.closeFSWatchesLocked()
		idx.roots = append([]symbolRoot(nil), roots...)
		idx.rootsKey = rootsSig
		idx.contextKey = contextKey
		idx.files = map[string]*indexFile{}
		idx.overlays = map[string]*indexFile{}
		idx.built = false
		idx.cacheLoaded = false
		idx.cacheMemory = nil
		idx.cacheWarm = false
		// Old root-set dirty keys must never flush into the new root-set
		// cache database (even if the walk is cancelled before commit).
		idx.cacheDirtyKeys = map[string]bool{}
		idx.cacheDirty = false
		idx.revision++
	}
	existing := idx.files
	cacheEntries := idx.cacheEntriesLocked()
	cacheLoaded := idx.cacheLoaded
	idx.mu.Unlock()
	if alreadyBuilt && !rootsChanged && watchOK && !fsDirty {
		idx.mu.Lock()
		idx.lastScanNs = time.Since(start).Nanoseconds()
		idx.mu.Unlock()
		return nil
	}
	if rootsChanged {
		cacheEntries = nil
	}
	if !cacheLoaded {
		cacheEntries = idx.loadCache(roots)
		idx.mu.Lock()
		idx.cacheEntriesSetLocked(cacheEntries)
		idx.cacheLoaded = true
		idx.mu.Unlock()
	}
	rootsByKey := make(map[string]symbolRoot, len(roots))
	for _, r := range roots {
		rootsByKey[symbolIndexRootKey(rootKeyCanon(r))] = r
	}
	newFiles := make(map[string]*indexFile, len(existing))
	changed := false
	cacheUsed := false
	filesCount := 0
	symbolCount := 0
	records := 0
	var bytesScanned int64
	truncated := false
	skipped := map[string]int64{}
	persistDirty := map[string]bool{}
	stopWalk := false
	processedSupported := map[string]bool{}
	for _, root := range roots {
		if stopWalk {
			break
		}
		rootKey := symbolIndexRootKey(rootKeyCanon(root))
		rootAbs := root.Abs
		walkErr := filepath.WalkDir(rootAbs, func(p string, d fs.DirEntry, err error) error {
			if cerr := ctxCheckIndex(ctx); cerr != nil {
				return cerr
			}
			if err != nil {
				skipped["unreadable"]++
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			rel, rerr := filepath.Rel(rootAbs, p)
			if rerr != nil {
				return nil
			}
			if rel == "." {
				return nil
			}
			nameLower := strings.ToLower(d.Name())
			if d.Type()&os.ModeSymlink != 0 {
				skipped["symlink"]++
				return nil
			}
			if d.IsDir() {
				if symbolIndexSkipDirs[nameLower] {
					skipped["skip_dir"]++
					return fs.SkipDir
				}
				// Nested active root owns its files.
				if ownerID := indexOwnerRootIDByAbs(roots, p); ownerID != root.ID {
					return fs.SkipDir
				}
				idx.addFSWatchPath(p)
				return nil
			}
			if d.Type()&os.ModeType != 0 {
				skipped["other"]++
				return nil
			}
			if ownerID := indexOwnerRootIDByAbs(roots, p); ownerID != root.ID {
				return nil
			}
			lang := indexLanguageForPath(p)
			if lang == "" {
				return nil
			}
			if indexIsBinaryExt(p) {
				skipped["binary"]++
				return nil
			}
			if filesCount >= symbolIndexMaxFiles {
				truncated = true
				stopWalk = true
				return fs.SkipAll
			}
			info, ierr := d.Info()
			if ierr != nil {
				skipped["unreadable"]++
				return nil
			}
			if info.Size() > symbolIndexMaxFileBytes {
				skipped["large"]++
				return nil
			}
			if bytesScanned+info.Size() > symbolIndexMaxScanBytes {
				truncated = true
				stopWalk = true
				return fs.SkipAll
			}
			relSlash := filepath.ToSlash(rel)
			if !safeIndexRootRelPath(relSlash) {
				return nil
			}
			filesCount++
			bytesScanned += info.Size()
			key := rootKey + "\x00" + relSlash
			processedSupported[key] = true
			ex := existing[key]
			size, mtime := info.Size(), info.ModTime().UnixNano()
			var ent *indexFile
			needRead := true
			keyNeedsPersist := false
			pv := indexParserVersionForLanguage(lang)
			if ex != nil && ex.Language == lang && ex.ParserVersion == pv && ex.Size == size && ex.MtimeNs == mtime {
				ent = ex
				needRead = false
			} else if ce, ok := cacheEntries[key]; ok && ce != nil && ce.Language == lang && ce.ParserVersion == pv &&
				ce.Size == size && ce.MtimeNs == mtime {
				ent = cloneCacheEntry(ce, root, lang, relSlash)
				ent.Size = size
				ent.MtimeNs = mtime
				needRead = false
				changed = true
				cacheUsed = true
			}
			if needRead {
				data, rerr := readPathBounded(p, symbolIndexMaxFileBytes+1)
				if rerr != nil {
					skipped["unreadable"]++
					return nil
				}
				if len(data) > symbolIndexMaxFileBytes {
					skipped["large"]++
					return nil
				}
				if indexLooksBinary(data) {
					skipped["binary"]++
					return nil
				}
				hash := sha256Hex(data)
				if ex != nil && ex.Language == lang && ex.ParserVersion == pv && ex.ContentHash == hash {
					ent = cloneIndexFileMeta(ex, size, mtime)
					changed = true
					keyNeedsPersist = true
				} else if ce, ok := cacheEntries[key]; ok && ce != nil && ce.Language == lang && ce.ParserVersion == pv && ce.ContentHash == hash {
					ent = cloneCacheEntry(ce, root, lang, relSlash)
					ent.Size = size
					ent.MtimeNs = mtime
					changed = true
					cacheUsed = true
					keyNeedsPersist = true
				} else {
					res := parseSourceIndex(lang, string(data))
					ent = &indexFile{
						RootKey: rootKey, RootPath: root.Alias, Path: combineRootAliasPath(root.Alias, relSlash),
						RootRelPath: relSlash, Language: lang, Size: size, MtimeNs: mtime,
						ContentHash: hash, ParserVersion: pv,
						Symbols: res.Symbols, Refs: res.Refs, Imports: res.Imports, Scopes: res.Scopes,
						Truncated: res.Truncated,
					}
					ent.RootID = root.ID
					ent.RootAlias = root.Alias
					base := root.Canon
					if base == "" {
						base = root.Abs
					}
					ent.canonAbs = filepath.Join(base, filepath.FromSlash(relSlash))
					changed = true
					keyNeedsPersist = true
				}
			}
			if ent == nil {
				return nil
			}
			// Cap records/symbols/memory estimate.
			if symbolCount+len(ent.Symbols) > symbolIndexMaxSymbols ||
				(records+len(ent.Symbols)+len(ent.Refs))*symbolIndexEstimatePerRecord > symbolIndexMaxMemoryEstimate {
				truncated = true
				stopWalk = true
				return fs.SkipAll
			}
			symbolCount += len(ent.Symbols)
			records += len(ent.Symbols) + len(ent.Refs)
			if ex != ent {
				changed = true
			}
			if keyNeedsPersist {
				persistDirty[key] = true
			}
			newFiles[key] = ent
			return nil
		})
		if walkErr != nil {
			if errors.Is(walkErr, errIndexCancelled) || errors.Is(walkErr, errIndexTimedOut) || errors.Is(walkErr, errIndexStopped) {
				return walkErr
			}
			// Walk errors on individual entries are skipped; a root-level error
			// is recorded but does not fail the query.
			skipped["walk_error"]++
		}
	}
	// Only files whose cached data actually changed (or disappeared) need a
	// cache write; materializing unchanged files from the warm cache must not
	// rewrite the whole database.
	for key := range existing {
		if _, ok := newFiles[key]; !ok {
			changed = true
			persistDirty[key] = true
		}
	}
	if !cacheLoaded {
		for key := range cacheEntries {
			if _, ok := newFiles[key]; !ok {
				persistDirty[key] = true
			}
		}
	}
	if rootsChanged {
		persistDirty = map[string]bool{}
		for key := range newFiles {
			persistDirty[key] = true
		}
	}
	idx.mu.Lock()
	initial := !idx.built
	if changed || initial || rootsChanged {
		if rootsChanged {
			idx.cacheDirtyKeys = map[string]bool{}
		}
		if idx.cacheDirtyKeys == nil {
			idx.cacheDirtyKeys = map[string]bool{}
		}
		for key := range persistDirty {
			idx.cacheDirtyKeys[key] = true
		}
		idx.files = newFiles
		idx.revision++
		idx.built = true
		idx.active = true
		idx.cacheDirty = len(idx.cacheDirtyKeys) > 0
	}
	if idx.active {
		idx.roots = append([]symbolRoot(nil), roots...)
		idx.filesCount = filesCount
		idx.bytesScanned = bytesScanned
		idx.symbolCount = symbolCount
		idx.skipped = skipped
		idx.truncated = truncated
		idx.lastScanNs = time.Since(start).Nanoseconds()
	}
	if cacheUsed {
		idx.cacheWarm = true
	}
	needCache := (initial || rootsChanged) && !cacheUsed
	writeCache := needCache ||
		(initial && len(persistDirty) > 0) ||
		(len(persistDirty) > 0 && time.Since(idx.lastCacheAt) > 5*time.Second)
	if writeCache {
		idx.cacheDirty = true
	}
	idx.mu.Unlock()
	if writeCache {
		if err := ctxCheckIndex(ctx); err == nil {
			idx.writeCache(ctx)
		}
	}
	return nil
}

// cacheEntries are stored on a side slot guarded by mu in symbolIndex; kept as
// methods to avoid persisting them in memory snapshots.
func (idx *symbolIndex) cacheEntriesLocked() map[string]*indexFile {
	if idx.cacheMemory == nil {
		return nil
	}
	return idx.cacheMemory
}

func (idx *symbolIndex) cacheEntriesSetLocked(m map[string]*indexFile) {
	idx.cacheMemory = m
}

func (idx *symbolIndex) rootsSnapshot() []symbolRoot {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return append([]symbolRoot(nil), idx.roots...)
}

func (idx *symbolIndex) syncOverlaysLocked(ctx *symbolQueryCtx, buffers []symbolBufferSnapshot) error {
	if err := ctxCheckIndex(ctx); err != nil {
		return err
	}
	var roots []symbolRoot
	if ctx != nil && len(ctx.roots) > 0 {
		roots = ctx.roots
	} else {
		roots = idx.rootsSnapshot()
	}
	idx.mu.Lock()
	existing := idx.overlays
	idx.mu.Unlock()
	newOverlays := make(map[string]*indexFile, len(buffers))
	changed := false
	workAbs := idx.workAbs
	if ctx != nil && ctx.workAbs != "" {
		workAbs = ctx.workAbs
	}
	// Deterministic order independent of buffer slice ordering? Buffers are in
	// core order; duplicate paths resolve to first buffer.
	for _, b := range buffers {
		if err := ctxCheckIndex(ctx); err != nil {
			return err
		}
		rawName := strings.TrimSpace(b.Name)
		if rawName == "" || strings.HasPrefix(rawName, "*") {
			continue
		}
		if len(b.Text) > symbolIndexMaxOverlayBytes {
			continue
		}
		lang := indexLanguageForPath(rawName)
		if lang == "" {
			continue
		}
		if indexIsBinaryExt(rawName) || indexLooksBinary(indexBytePrefix(b.Text, 8192)) {
			continue
		}
		abs := rawName
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(workAbs, filepath.FromSlash(rawName))
		}
		abs = filepath.Clean(abs)
		ownerIdx, rel, canon, inside := indexOwnerRoot(roots, abs)
		if !b.Modified && inside && canon == abs {
			// Unmodified regular in-root open buffers track disk; external
			// changes refresh from disk/watcher (modified buffers keep their
			// overlay until revert/close; outside-root or symlink-path
			// buffers need their overlay because discovery skips symlinks).
			if fi, serr := os.Lstat(abs); serr == nil && fi.Mode().IsRegular() {
				continue
			}
		}
		var key, rootKey, rootID, rootAlias, relPath, pathOut string
		if inside && ownerIdx >= 0 && ownerIdx < len(roots) {
			r := roots[ownerIdx]
			rootKey = symbolIndexRootKey(rootKeyCanon(r))
			key = rootKey + "\x00" + rel
			rootID = r.ID
			rootAlias = r.Alias
			relPath = rel
			pathOut = combineRootAliasPath(r.Alias, rel)
		} else {
			key = "out\x00" + canon
			rootKey = ""
			rootID = "root-0"
			rootAlias = "."
			relPath = filepath.ToSlash(filepath.Base(abs))
			if filepath.IsAbs(rawName) {
				pathOut = filepath.ToSlash(abs)
			} else {
				if r, err := filepath.Rel(workAbs, abs); err == nil {
					pathOut = filepath.ToSlash(r)
				} else {
					pathOut = filepath.ToSlash(abs)
				}
			}
			if pathOut == "" || len(pathOut) > 4096 || indexHasControl(pathOut) {
				continue
			}
		}
		if !safeIndexRootRelPath(relPath) {
			continue
		}
		hash := sha256Hex([]byte(b.Text))
		pv := indexParserVersionForLanguage(lang)
		if ex, ok := existing[key]; ok && ex != nil && ex.Language == lang && ex.ParserVersion == pv && ex.ContentHash == hash && ex.Path == pathOut {
			newOverlays[key] = ex
			continue
		}
		res := parseSourceIndex(lang, b.Text)
		ent := &indexFile{
			RootKey: rootKey, RootID: rootID, RootAlias: rootAlias, RootPath: rootAlias,
			Path: pathOut, RootRelPath: relPath, Language: lang,
			Size: int64(len(b.Text)), MtimeNs: 0, ContentHash: hash, ParserVersion: pv,
			Symbols: res.Symbols, Refs: res.Refs, Imports: res.Imports, Scopes: res.Scopes,
			Truncated: res.Truncated, buffer: true, canonAbs: canon,
		}
		newOverlays[key] = ent
		changed = true
	}
	if len(existing) != len(newOverlays) {
		changed = true
	} else if !changed {
		for key := range existing {
			if _, ok := newOverlays[key]; !ok {
				changed = true
				break
			}
		}
	}
	if changed {
		idx.mu.Lock()
		idx.overlays = newOverlays
		idx.revision++
		idx.active = true
		idx.mu.Unlock()
	}
	return nil
}

func indexBytePrefix(s string, max int) []byte {
	if len(s) > max {
		s = s[:max]
	}
	return []byte(s)
}

func (idx *symbolIndex) combinedEntries() []*indexFile {
	idx.mu.Lock()
	if idx.combinedValid && idx.combinedRev == idx.revision {
		out := idx.combinedCache
		idx.mu.Unlock()
		return out
	}
	files := make([]*indexFile, 0, len(idx.files)+len(idx.overlays))
	overlayKeys := make(map[string]bool, len(idx.overlays))
	for key := range idx.overlays {
		overlayKeys[key] = true
	}
	for key, f := range idx.files {
		if f == nil || overlayKeys[key] {
			continue
		}
		files = append(files, f)
	}
	for _, f := range idx.overlays {
		if f != nil {
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].RootID != files[j].RootID {
			return files[i].RootID < files[j].RootID
		}
		if files[i].Path != files[j].Path {
			return files[i].Path < files[j].Path
		}
		if files[i].RootRelPath != files[j].RootRelPath {
			return files[i].RootRelPath < files[j].RootRelPath
		}
		return files[i].Language < files[j].Language
	})
	idx.combinedCache = files
	idx.combinedRev = idx.revision
	idx.combinedValid = true
	idx.mu.Unlock()
	return files
}

func (idx *symbolIndex) revisionNow() int {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if !idx.built && len(idx.overlays) == 0 {
		return 0
	}
	return idx.revision
}

func (idx *symbolIndex) isActive() bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.built || len(idx.overlays) > 0
}

func (idx *symbolIndex) statsSnapshot() map[string]any {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	sk := map[string]any{}
	for k, v := range idx.skipped {
		sk[k] = v
	}
	return map[string]any{
		"active": idx.built, "revision": idx.revision, "files": idx.filesCount,
		"bytes_scanned": idx.bytesScanned, "symbols": idx.symbolCount,
		"truncated": idx.truncated, "skipped": sk,
		"last_scan_ms":        float64(idx.lastScanNs) / 1e6,
		"cache_last_write_ms": idx.cacheLastMs, "cache_warm": idx.cacheWarm,
		"cache_enabled": idx.cacheEnabled, "cache_removed": idx.cacheRemoved,
	}
}

func (idx *symbolIndex) beginWatch() bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.watchBusy {
		return false
	}
	if !idx.built && len(idx.overlays) == 0 {
		return false
	}
	if time.Since(idx.watchLast) < symbolIndexDefaultWatchMs*time.Millisecond {
		return false
	}
	idx.watchBusy = true
	idx.watchLast = time.Now()
	return true
}

func (idx *symbolIndex) endWatch() {
	idx.mu.Lock()
	idx.watchBusy = false
	idx.mu.Unlock()
}

func (idx *symbolIndex) flushCache() {
	idx.mu.Lock()
	active := idx.active || idx.built
	dirty := idx.cacheDirty
	enabled := idx.cacheEnabled
	idx.mu.Unlock()
	if !active || !dirty || !enabled {
		return
	}
	idx.acquireBuild(nil)
	defer idx.releaseBuild()
	idx.writeCache(nil)
}

func (idx *symbolIndex) closeFSWatchesLocked() {
	if idx.fsWatchFD >= 0 {
		_ = syscall.Close(idx.fsWatchFD)
	}
	idx.fsWatchFD = -1
	idx.fsWatchOK = false
	idx.fsWatchDirs = nil
	idx.combinedValid = false
}

func (idx *symbolIndex) closeFSWatches() {
	idx.mu.Lock()
	idx.closeFSWatchesLocked()
	idx.mu.Unlock()
}

func (idx *symbolIndex) initFSWatches(roots []symbolRoot) {
	idx.mu.Lock()
	if idx.fsWatchOK || idx.fsWatchFD >= 0 {
		idx.mu.Unlock()
		return
	}
	idx.mu.Unlock()
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil || fd < 0 {
		return
	}
	_ = syscall.SetNonblock(fd, true)
	watched := map[string]bool{}
	mask := symbolIndexFSWatchMask
	for _, r := range roots {
		_ = filepath.WalkDir(r.Abs, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if p != r.Abs && symbolIndexSkipDirs[strings.ToLower(d.Name())] {
				return fs.SkipDir
			}
			if p != r.Abs && indexOwnerRootIDByAbs(roots, p) != r.ID {
				return fs.SkipDir
			}
			if watched[p] {
				return nil
			}
			if wd, aerr := syscall.InotifyAddWatch(fd, p, mask); aerr == nil && wd >= 0 {
				watched[p] = true
			}
			return nil
		})
	}
	idx.mu.Lock()
	if idx.fsWatchFD >= 0 {
		idx.mu.Unlock()
		_ = syscall.Close(fd)
		return
	}
	if len(watched) == 0 {
		idx.mu.Unlock()
		_ = syscall.Close(fd)
		return
	}
	idx.fsWatchFD = fd
	idx.fsWatchOK = true
	idx.fsWatchDirs = watched
	idx.mu.Unlock()
}

const symbolIndexFSWatchMask = uint32(syscall.IN_CLOSE_WRITE | syscall.IN_MODIFY | syscall.IN_CREATE |
	syscall.IN_DELETE | syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO |
	syscall.IN_ATTRIB | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF)

func (idx *symbolIndex) addFSWatchPath(p string) {
	idx.mu.Lock()
	ok := idx.fsWatchOK && idx.fsWatchFD >= 0
	fd := idx.fsWatchFD
	if ok && idx.fsWatchDirs != nil && idx.fsWatchDirs[p] {
		idx.mu.Unlock()
		return
	}
	idx.mu.Unlock()
	if !ok {
		return
	}
	if wd, err := syscall.InotifyAddWatch(fd, p, symbolIndexFSWatchMask); err == nil && wd >= 0 {
		idx.mu.Lock()
		if idx.fsWatchDirs == nil {
			idx.fsWatchDirs = map[string]bool{}
		}
		idx.fsWatchDirs[p] = true
		idx.mu.Unlock()
	}
}

func (idx *symbolIndex) drainFSWatches() bool {
	idx.mu.Lock()
	ok := idx.fsWatchOK && idx.fsWatchFD >= 0
	fd := idx.fsWatchFD
	idx.mu.Unlock()
	if !ok {
		return false
	}
	dirty := false
	buf := make([]byte, 4096)
	for {
		n, err := syscall.Read(fd, buf)
		if n > 0 {
			dirty = true
			continue
		}
		if err == syscall.EINTR {
			continue
		}
		break
	}
	return dirty
}
