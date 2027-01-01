package logic

import (
	"encoding/hex"
	"errors"
	"hash"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Live Dir filesystem watcher (M5-T1)                                        */

const DefaultDirWatchIntervalMs = 300

const (
	syncDirWatchBudgetEntries = 256
	syncDirWatchBudgetDur     = 2 * time.Millisecond
)

const (
	dirWatchFullScanFactor   = 16
	dirWatchFullScanMaxWait  = 30 * time.Second
	dirWatchQuickScanFactor  = 32
	dirWatchQuickScanMaxWait = 2 * time.Second
	dirWatchQuickIdleMaxWait = 4 * time.Second

	// dirWatchScanCostPerEntry bounds the scan cost used for adaptive
	// throttling. Wall-clock scan duration spikes when the host is loaded
	// (the worker is descheduled), and multiplying that spike by
	// dirWatchFullScanFactor otherwise delays nested-change rescans for many
	// seconds. The entry count gives a stable upper bound on real scan work;
	// the raw duration still floors the delay below so scans never overlap.
	dirWatchScanCostPerEntry = 15 * time.Microsecond
)

var errDirWatchLimit = errors.New("dir watch scan limit")

type dirWatchFullData struct {
	sig       string
	topHashes map[string]string
	entries   int
	complete  bool
}

// dirWatchAppendLine encodes one deterministic entry line (name/kind/mode/
// size/mtime and, for symlinks, the link target without following it).
func dirWatchAppendLine(dst []byte, kind, relp string, info os.FileInfo, target string, includeTarget bool) []byte {
	return dirWatchAppendLineFlags(dst, kind, relp, info, target, includeTarget, false)
}

func dirWatchAppendLineFlags(dst []byte, kind, relp string, info os.FileInfo, target string, includeTarget, omitDirMeta bool) []byte {
	dst = append(dst, kind...)
	dst = append(dst, '|')
	dst = append(dst, relp...)
	dst = append(dst, '|')
	dst = strconv.AppendUint(dst, uint64(info.Mode()), 10)
	dst = append(dst, '|')
	size := info.Size()
	mtime := info.ModTime().UnixNano()
	if omitDirMeta && kind == "d" {
		// Directory size/mtime also change when a filtered-out hidden or
		// backup child is created/deleted; omit them while filtering so those
		// events stay invisible, while visible child lines still detect
		// creates/deletes/modifies.
		size = 0
		mtime = 0
	}
	dst = strconv.AppendInt(dst, size, 10)
	dst = append(dst, '|')
	dst = strconv.AppendInt(dst, mtime, 10)
	if includeTarget {
		dst = append(dst, '|')
		dst = append(dst, target...)
	}
	dst = append(dst, '\n')
	return dst
}

func dirWatchRelFromRoot(rootFull, p string) string {
	if p == rootFull {
		return "."
	}
	if len(p) > len(rootFull) && strings.HasPrefix(p, rootFull) {
		rel := p[len(rootFull):]
		if len(rel) > 0 && (rel[0] == os.PathSeparator || rel[0] == '/') {
			rel = rel[1:]
		}
		if rel == "" {
			return "."
		}
		return filepath.ToSlash(rel)
	}
	rel, err := filepath.Rel(rootFull, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}

func dirWatchFinishTopHashes(m map[string]hash.Hash) map[string]string {
	out := make(map[string]string, len(m))
	for name, h := range m {
		out[name] = hex.EncodeToString(h.Sum(nil))
	}
	return out
}

func dirWatchCloneTopHashes(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// dirWatchExcludePaths returns the runtime directory as an absolute path when
// it is nested under workRoot. Self-generated runtime files (notably host.log
// and transient profile/mount files) must not feed the workspace watcher or a
// log write becomes a watcher event that writes another log line.
func dirWatchExcludePaths(workRoot, runtimeDir string) []string {
	if workRoot == "" || runtimeDir == "" {
		return nil
	}
	workAbs, err1 := filepath.Abs(workRoot)
	runAbs, err2 := filepath.Abs(runtimeDir)
	if err1 != nil || err2 != nil {
		return nil
	}
	workAbs = filepath.Clean(workAbs)
	runAbs = filepath.Clean(runAbs)
	rel, err := filepath.Rel(workAbs, runAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return nil
	}
	return []string{runAbs}
}

func dirWatchPathExcluded(p string, excludes []string) bool {
	if len(excludes) == 0 {
		return false
	}
	clean := filepath.Clean(p)
	for _, ex := range excludes {
		if ex == "" {
			continue
		}
		ex = filepath.Clean(ex)
		if clean == ex || strings.HasPrefix(clean, ex+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func computeDirWatchWalk(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, collectTop bool) dirWatchFullData {
	return computeDirWatchWalkEx(workRoot, rel, entryBudget, durBudget, cancel, collectTop, nil)
}

func computeDirWatchWalkEx(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, collectTop bool, excludes []string) dirWatchFullData {
	return computeDirWatchWalkFilterEx(workRoot, rel, entryBudget, durBudget, cancel, collectTop, excludes, true, true)
}

func computeDirWatchWalkFilterEx(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, collectTop bool, excludes []string, showHidden, showBackups bool) dirWatchFullData {
	out, _, _ := computeDirWatchWalkFilterInternal(workRoot, rel, entryBudget, durBudget, cancel, collectTop, excludes, showHidden, showBackups, false, false)
	return out
}

// computeDirWatchFullWithImmediateFilterEx runs the full subtree scan and, in
// the same walk, derives the immediate-entry snapshot when no excludes are
// active. Large roots otherwise stat every top-level entry twice per full
// scan (once for the subtree signature and again for the immediate check).
func computeDirWatchFullWithImmediateFilterEx(workRoot, rel string, cancel <-chan struct{}, excludes []string, showHidden, showBackups bool, collectRootEntries bool) (dirWatchFullData, dirWatchImmediateSnapshot, bool) {
	return computeDirWatchWalkFilterInternal(workRoot, rel, 0, 0, cancel, true, excludes, showHidden, showBackups, true, collectRootEntries)
}

func computeDirWatchWalkFilterInternal(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, collectTop bool, excludes []string, showHidden, showBackups bool, collectImmediate, collectRootEntries bool) (dirWatchFullData, dirWatchImmediateSnapshot, bool) {
	h := fnv.New128a()
	out := dirWatchFullData{}
	if collectTop {
		out.topHashes = map[string]string{}
	}
	rootFull := resolveWorkPath(workRoot, rel)
	requestedImmediate := collectImmediate
	if collectImmediate && len(excludes) > 0 {
		// Excluded immediate entries still appear in the Dir listing but not
		// in the subtree signature; fall back to the standalone immediate scan
		// so the two snapshots keep their exact historical shape.
		collectImmediate = false
	}
	fi, err := os.Stat(rootFull)
	if err != nil {
		if os.IsNotExist(err) {
			h.Write([]byte("missing\n"))
		} else {
			h.Write([]byte("error\n"))
		}
		out.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		out.complete = true
		if requestedImmediate {
			return out, computeDirWatchImmediateFilterEx(workRoot, rel, cancel, excludes, showHidden, showBackups), true
		}
		return out, dirWatchImmediateSnapshot{}, false
	}
	if !fi.IsDir() {
		h.Write([]byte("notdir\n"))
		out.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		out.complete = true
		if requestedImmediate {
			return out, computeDirWatchImmediateFilterEx(workRoot, rel, cancel, excludes, showHidden, showBackups), true
		}
		return out, dirWatchImmediateSnapshot{}, false
	}
	// Follow a symlinked view root with normal OS semantics; nested symlink
	// entries remain links and are not recursed into by WalkDir.
	if resolved, rerr := filepath.EvalSymlinks(rootFull); rerr == nil {
		rootFull = resolved
	}
	h.Write([]byte("dir\n"))
	start := time.Now()
	entries := 0
	var topHashes map[string]hash.Hash
	if collectTop {
		topHashes = make(map[string]hash.Hash)
	}
	immReady := collectImmediate
	imm := dirWatchImmediateSnapshot{}
	var immHash hash.Hash
	if immReady {
		immHash = fnv.New128a()
		immHash.Write([]byte("dir\n"))
		imm.metas = make(map[string]string)
		if collectRootEntries {
			imm.entries = []dirEntry{}
		}
	}
	immTopLevel := func(relp string) bool {
		return relp != "." && strings.IndexByte(relp, '/') < 0
	}
	buf := make([]byte, 0, 256)
	writeTop := func(relp string, line []byte) {
		if collectTop == false || relp == "." {
			return
		}
		slash := strings.IndexByte(relp, '/')
		if slash <= 0 {
			return
		}
		top := relp[:slash]
		th := topHashes[top]
		if th == nil {
			th = fnv.New128a()
			topHashes[top] = th
		}
		th.Write(line)
	}
	writeImmLine := func(relp string, line []byte, info os.FileInfo) {
		if immReady == false {
			return
		}
		if relp != "." && immTopLevel(relp) == false {
			return
		}
		immHash.Write(line)
		if relp == "." {
			return
		}
		if collectRootEntries {
			entryKind := "file"
			if info.IsDir() {
				entryKind = "dir"
			}
			imm.entries = append(imm.entries, dirEntry{
				Name: relp, Path: dirChildPath(rel, relp), Kind: entryKind,
				Size: info.Size(), Mtime: info.ModTime().UnixNano(),
				Hidden: dirEntryHidden(relp), Backup: dirEntryBackup(relp),
			})
		}
		if info != nil {
			imm.metas[relp] = string(line[:len(line)-1])
		}
	}
	walkErr := filepath.WalkDir(rootFull, func(p string, d fs.DirEntry, werr error) error {
		if dirWatchPathExcluded(p, excludes) {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relp := dirWatchRelFromRoot(rootFull, p)
		if relp != "." && dirNameVisible(filepath.Base(p), showHidden, showBackups) == false {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entries++
		if cancel != nil {
			select {
			case <-cancel:
				return errDirWatchLimit
			default:
			}
		}
		if entryBudget > 0 && entries > entryBudget {
			return errDirWatchLimit
		}
		if durBudget > 0 && entries%64 == 0 && time.Since(start) >= durBudget {
			return errDirWatchLimit
		}
		if werr != nil {
			buf = append(buf[:0], "err|"...)
			buf = append(buf, relp...)
			buf = append(buf, '\n')
			h.Write(buf)
			writeTop(relp, buf)
			if immReady && (relp == "." || immTopLevel(relp)) {
				immReady = false
			}
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			buf = append(buf[:0], "infoerr|"...)
			buf = append(buf, relp...)
			buf = append(buf, '\n')
			h.Write(buf)
			writeTop(relp, buf)
			if immReady && (relp == "." || immTopLevel(relp)) {
				immReady = false
			}
			return nil
		}
		kind := "f"
		if info.IsDir() {
			kind = "d"
		} else if info.Mode()&os.ModeSymlink != 0 {
			kind = "l"
		} else if !info.Mode().IsRegular() {
			kind = "o"
		}
		target := ""
		includeTarget := false
		if kind == "l" {
			if t, lerr := os.Readlink(p); lerr == nil {
				target = t
				includeTarget = true
			}
		}
		omitDirMeta := (showHidden == false || showBackups == false) && kind == "d"
		buf = dirWatchAppendLineFlags(buf[:0], kind, relp, info, target, includeTarget, omitDirMeta)
		h.Write(buf)
		writeTop(relp, buf)
		writeImmLine(relp, buf, info)
		return nil
	})
	if walkErr == errDirWatchLimit {
		out.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		out.entries = entries
		out.complete = false
		if requestedImmediate {
			return out, computeDirWatchImmediateFilterEx(workRoot, rel, cancel, excludes, showHidden, showBackups), true
		}
		return out, dirWatchImmediateSnapshot{}, false
	}
	if walkErr != nil {
		h.Write([]byte("walkerr\n"))
	}
	out.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
	if collectTop {
		out.topHashes = dirWatchFinishTopHashes(topHashes)
	}
	out.entries = entries
	out.complete = true
	if requestedImmediate == false {
		return out, dirWatchImmediateSnapshot{}, false
	}
	if immReady == false {
		return out, computeDirWatchImmediateFilterEx(workRoot, rel, cancel, excludes, showHidden, showBackups), true
	}
	imm.sig = "v1:" + hex.EncodeToString(immHash.Sum(nil))
	imm.at = time.Now()
	return out, imm, true
}

// computeDirWatchSigLimited hashes a deterministic signature of the displayed
// directory subtree: entry names, kinds, sizes, modes and mtimes (including
// nested entries under the displayed directory only; symlinks are never
// followed). An always-non-empty string lets dirViewState.watchSig use "" to
// mean "not initialized yet". When entryBudget > 0 or durBudget > 0 the walk
// stops early and complete is false, so callers on the serialized service loop
// can bound synchronous work and hand large trees to the watcher worker.
func computeDirWatchSigLimited(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) (string, bool) {
	return computeDirWatchSigLimitedEx(workRoot, rel, entryBudget, durBudget, cancel, nil)
}

func computeDirWatchSigLimitedEx(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, excludes []string) (string, bool) {
	return computeDirWatchSigLimitedFilterEx(workRoot, rel, entryBudget, durBudget, cancel, excludes, true, true)
}

func computeDirWatchSigLimitedFilterEx(workRoot, rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}, excludes []string, showHidden, showBackups bool) (string, bool) {
	d := computeDirWatchWalkFilterEx(workRoot, rel, entryBudget, durBudget, cancel, false, excludes, showHidden, showBackups)
	return d.sig, d.complete
}

func computeDirWatchFullScan(workRoot, rel string, cancel <-chan struct{}) (dirWatchFullData, bool) {
	return computeDirWatchFullScanEx(workRoot, rel, cancel, nil)
}

func computeDirWatchFullScanEx(workRoot, rel string, cancel <-chan struct{}, excludes []string) (dirWatchFullData, bool) {
	return computeDirWatchFullScanFilterEx(workRoot, rel, cancel, excludes, true, true)
}

func computeDirWatchFullScanFilterEx(workRoot, rel string, cancel <-chan struct{}, excludes []string, showHidden, showBackups bool) (dirWatchFullData, bool) {
	d := computeDirWatchWalkFilterEx(workRoot, rel, 0, 0, cancel, true, excludes, showHidden, showBackups)
	return d, d.complete
}

// computeDirWatchSig returns the full subtree signature (unbounded).
func computeDirWatchSig(workRoot, rel string) string {
	sig, _ := computeDirWatchSigLimited(workRoot, rel, 0, 0, nil)
	return sig
}

type dirWatchImmediateSnapshot struct {
	sig     string
	entries []dirEntry
	metas   map[string]string
	at      time.Time
}

// computeDirWatchImmediate checks only the displayed directory's immediate
// entries (no recursive walk and no symlink following), hashing entry
// names/kinds/modes/sizes/mtimes and symlink targets in sorted order.
func computeDirWatchImmediate(workRoot, rel string, cancel <-chan struct{}) dirWatchImmediateSnapshot {
	return computeDirWatchImmediateEx(workRoot, rel, cancel, nil)
}

func computeDirWatchImmediateEx(workRoot, rel string, cancel <-chan struct{}, excludes []string) dirWatchImmediateSnapshot {
	return computeDirWatchImmediateFilterEx(workRoot, rel, cancel, excludes, true, true)
}

func computeDirWatchImmediateFilterEx(workRoot, rel string, cancel <-chan struct{}, excludes []string, showHidden, showBackups bool) dirWatchImmediateSnapshot {
	at := time.Now()
	h := fnv.New128a()
	snap := dirWatchImmediateSnapshot{at: at, metas: map[string]string{}}
	rootFull := resolveWorkPath(workRoot, rel)
	rootExcluded := dirWatchPathExcluded(rootFull, excludes)
	fi, err := os.Stat(rootFull)
	if err != nil {
		if os.IsNotExist(err) {
			h.Write([]byte("missing\n"))
		} else {
			h.Write([]byte("error\n"))
		}
		snap.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		return snap
	}
	if !fi.IsDir() {
		h.Write([]byte("notdir\n"))
		snap.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		return snap
	}
	if resolved, rerr := filepath.EvalSymlinks(rootFull); rerr == nil {
		rootFull = resolved
	}
	h.Write([]byte("dir\n"))
	buf := make([]byte, 0, 256)
	omitDirMeta := showHidden == false || showBackups == false
	buf = dirWatchAppendLineFlags(buf[:0], "d", ".", fi, "", false, omitDirMeta)
	h.Write(buf)
	des, err := os.ReadDir(rootFull)
	if err != nil {
		h.Write([]byte("error\n"))
		snap.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
		return snap
	}
	snap.entries = make([]dirEntry, 0, len(des))
	for _, de := range des {
		if cancel != nil {
			select {
			case <-cancel:
				snap.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
				return snap
			default:
			}
		}
		name := de.Name()
		if name == "." || name == ".." {
			continue
		}
		if dirNameVisible(name, showHidden, showBackups) == false {
			continue
		}
		childRel := dirChildPath(rel, name)
		childExcluded := rootExcluded || dirWatchPathExcluded(filepath.Join(rootFull, name), excludes)
		info, ierr := de.Info()
		if ierr != nil {
			if childExcluded == false {
				buf = append(buf[:0], "infoerr|"...)
				buf = append(buf, name...)
				buf = append(buf, '\n')
				h.Write(buf)
				snap.metas[name] = "infoerr|" + name
			}
			kind := "file"
			if de.IsDir() {
				kind = "dir"
			}
			snap.entries = append(snap.entries, dirEntry{
				Name: name, Path: childRel, Kind: kind,
				Hidden: dirEntryHidden(name), Backup: dirEntryBackup(name),
			})
			continue
		}
		if childExcluded {
			entryKind := "file"
			if info.IsDir() {
				entryKind = "dir"
			}
			snap.entries = append(snap.entries, dirEntry{
				Name: name, Path: childRel, Kind: entryKind,
				Size: info.Size(), Mtime: info.ModTime().UnixNano(),
				Hidden: dirEntryHidden(name), Backup: dirEntryBackup(name),
			})
			continue
		}
		kindSig := "f"
		if info.IsDir() {
			kindSig = "d"
		} else if info.Mode()&os.ModeSymlink != 0 {
			kindSig = "l"
		} else if !info.Mode().IsRegular() {
			kindSig = "o"
		}
		target := ""
		includeTarget := false
		if kindSig == "l" {
			if t, lerr := os.Readlink(filepath.Join(rootFull, name)); lerr == nil {
				target = t
				includeTarget = true
			}
		}
		buf = dirWatchAppendLineFlags(buf[:0], kindSig, name, info, target, includeTarget,
			omitDirMeta && kindSig == "d")
		h.Write(buf)
		snap.metas[name] = string(buf[:len(buf)-1])
		entryKind := "file"
		if info.IsDir() {
			entryKind = "dir"
		}
		snap.entries = append(snap.entries, dirEntry{
			Name: name, Path: childRel, Kind: entryKind,
			Size: info.Size(), Mtime: info.ModTime().UnixNano(),
			Hidden: dirEntryHidden(name), Backup: dirEntryBackup(name),
		})
	}
	snap.sig = "v1:" + hex.EncodeToString(h.Sum(nil))
	return snap
}

func formatInt64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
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

// dirWatchTicker ticks and signals a buffered channel. Expensive subtree
// signature scans run on dirWatchWorker; view mutation and publishing stay in
// the serialized service loop.
type dirWatchTicker struct {
	tick   chan time.Time
	stopCh chan struct{}
	done   chan struct{}
}

func startDirWatchTicker(intervalMs int) *dirWatchTicker {
	if intervalMs <= 0 {
		return nil
	}
	t := &dirWatchTicker{
		tick:   make(chan time.Time, 1),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}
	interval := time.Duration(intervalMs) * time.Millisecond
	go func() {
		defer close(t.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				select {
				case t.tick <- now:
				default:
				}
			case <-t.stopCh:
				return
			}
		}
	}()
	return t
}

func (t *dirWatchTicker) stop() {
	if t == nil {
		return
	}
	close(t.stopCh)
	<-t.done
}

func (t *dirWatchTicker) channel() <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.tick
}

// dirWatchJob is one subtree signature request. gen distinguishes a scan for
// an older listing refresh/navigation; stale results are discarded.
type dirWatchJob struct {
	workRoot    string
	recID       string
	path        string
	gen         int
	wantRoot    bool
	exclude     []string
	showHidden  bool
	showBackups bool
}

type dirWatchQuickResult struct {
	job      dirWatchJob
	imm      dirWatchImmediateSnapshot
	duration time.Duration
	entries  int
}

type dirWatchQuickBatch struct {
	jobs []dirWatchJob
}

type dirWatchResult struct {
	job          dirWatchJob
	quick        bool
	sig          string
	rootEntries  []dirEntry
	rootOK       bool
	imm          dirWatchImmediateSnapshot
	topHashes    map[string]string
	entries      int
	started      time.Time
	duration     time.Duration
	quickResults []dirWatchQuickResult
}

type dirWatchViewState struct {
	path        string
	gen         int
	showHidden  bool
	showBackups bool

	immReady bool
	immSig   string
	immMetas map[string]string
	immAt    time.Time

	topReady  bool
	topHashes map[string]string
	touched   map[string]bool

	throttled       bool
	nextFull        time.Time
	lastFullDur     time.Duration
	lastFullEntries int

	quickBusy        bool
	nextQuick        time.Time
	lastQuickDur     time.Duration
	lastQuickEntries int

	// Consecutive unchanged scan counts double the adaptive delay up to the
	// idle caps so a large unchanged tree stops burning CPU on rescans while
	// any observed change resets the schedule immediately.
	stableFull    int
	stableQuick   int
	lastBaseline  bool
	lastFullMoved bool
}

// dirWatchWorker owns background scanning goroutines: one full-subtree scan
// goroutine and one cheap immediate-entry check goroutine so a long full scan
// never blocks top-level change detection. Requests are serialized per kind,
// cancellation is checked every walked entry, and shutdown waits for both.
type dirWatchWorker struct {
	reqCh    chan dirWatchJob
	quickCh  chan dirWatchQuickBatch
	resCh    chan dirWatchResult
	stopCh   chan struct{}
	mu       sync.Mutex
	started  bool
	stopOnce sync.Once
	wg       sync.WaitGroup

	states map[string]*dirWatchViewState

	fullScans           int64
	fullScanNanos       int64
	fullScanEntries     int64
	lastFullScanNanos   int64
	quickBatches        int64
	quickChecks         int64
	quickCheckNanos     int64
	lastQuickCheckNanos int64
}

func newDirWatchWorker() *dirWatchWorker {
	return &dirWatchWorker{
		reqCh:   make(chan dirWatchJob, 1),
		quickCh: make(chan dirWatchQuickBatch, 8),
		resCh:   make(chan dirWatchResult, 16),
		stopCh:  make(chan struct{}),
		states:  make(map[string]*dirWatchViewState),
	}
}

func (w *dirWatchWorker) ensureStart() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.wg.Add(2)
	w.mu.Unlock()
	go w.runFull()
	go w.runQuick()
}

func (w *dirWatchWorker) runFull() {
	defer w.wg.Done()
	for {
		select {
		case <-w.stopCh:
			return
		case job := <-w.reqCh:
			started := time.Now()
			full, imm, _ := computeDirWatchFullWithImmediateFilterEx(job.workRoot, job.path, w.stopCh, job.exclude, job.showHidden, job.showBackups, job.wantRoot)
			duration := time.Since(started)
			if full.complete == false {
				select {
				case <-w.stopCh:
					return
				default:
				}
			}
			res := dirWatchResult{
				job: job, sig: full.sig, topHashes: full.topHashes,
				entries: full.entries, started: started, duration: duration,
				imm: imm,
			}
			if job.wantRoot {
				res.rootEntries = imm.entries
				res.rootOK = true
			}
			atomic.AddInt64(&w.fullScans, 1)
			atomic.AddInt64(&w.fullScanNanos, int64(duration))
			atomic.AddInt64(&w.fullScanEntries, int64(full.entries))
			atomic.StoreInt64(&w.lastFullScanNanos, int64(duration))
			select {
			case w.resCh <- res:
			case <-w.stopCh:
				return
			}
		}
	}
}

func (w *dirWatchWorker) runQuick() {
	defer w.wg.Done()
	for {
		select {
		case <-w.stopCh:
			return
		case batch := <-w.quickCh:
			ordered := make([]dirWatchQuickResult, 0, len(batch.jobs))
			for _, job := range batch.jobs {
				select {
				case <-w.stopCh:
					return
				default:
				}
				started := time.Now()
				imm := computeDirWatchImmediateFilterEx(job.workRoot, job.path, w.stopCh, job.exclude, job.showHidden, job.showBackups)
				dur := time.Since(started)
				atomic.AddInt64(&w.quickChecks, 1)
				atomic.AddInt64(&w.quickCheckNanos, int64(dur))
				atomic.StoreInt64(&w.lastQuickCheckNanos, int64(dur))
				ordered = append(ordered, dirWatchQuickResult{
					job: job, imm: imm, duration: dur, entries: len(imm.entries),
				})
			}
			atomic.AddInt64(&w.quickBatches, 1)
			select {
			case <-w.stopCh:
				return
			default:
			}
			select {
			case w.resCh <- dirWatchResult{quick: true, quickResults: ordered}:
			case <-w.stopCh:
				return
			}
		}
	}
}

func (w *dirWatchWorker) stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() { close(w.stopCh) })
	w.mu.Lock()
	started := w.started
	w.mu.Unlock()
	if started {
		w.wg.Wait()
	}
}

func dirWatchAdaptiveDelay(interval, scanDur time.Duration) (time.Duration, bool) {
	if interval <= 0 {
		return 0, false
	}
	scaled := scanDur * time.Duration(dirWatchFullScanFactor)
	if scaled <= interval {
		return interval, false
	}
	delay := scaled
	if delay > dirWatchFullScanMaxWait {
		delay = dirWatchFullScanMaxWait
	}
	if floor := scanDur + interval; delay < floor {
		delay = floor
	}
	return delay, true
}

// dirWatchScanCost clamps a measured scan duration to an entry-count based
// ceiling so a transient scheduling stall does not inflate the adaptive
// debounce interval. entries <= 0 keeps the raw duration for callers/tests
// without an entry count.
func dirWatchScanCost(scanDur time.Duration, entries int) time.Duration {
	if scanDur <= 0 || entries <= 0 {
		return scanDur
	}
	maxCost := time.Duration(entries) * dirWatchScanCostPerEntry
	if maxCost > 0 && scanDur > maxCost {
		return maxCost
	}
	return scanDur
}

// dirWatchAdaptiveDelayFor scales throttling by the bounded scan cost while
// keeping the raw scan duration + interval as a floor whenever the raw scan
// exceeded the unthrottled threshold, so a transient host stall never causes
// back-to-back full scans or disables quick top-level checks.
func dirWatchAdaptiveDelayFor(interval, scanDur time.Duration, entries int) (time.Duration, bool) {
	if interval <= 0 {
		return 0, false
	}
	cost := dirWatchScanCost(scanDur, entries)
	delay, throttled := dirWatchAdaptiveDelay(interval, cost)
	if throttled == false && (scanDur <= 0 || scanDur*time.Duration(dirWatchFullScanFactor) <= interval) {
		return delay, false
	}
	if floor := scanDur + interval; delay < floor {
		delay = floor
	}
	return delay, true
}

// dirWatchQuickDelay throttles the cheap immediate-entry poll on large
// directories where each poll still stats every top-level entry. Small
// top-level directories (the common huge-deep-tree case: a handful of dirs)
// keep the base interval so top-level changes are detected promptly, while a
// 5k-entry flat listing backs off proportionally to its measured cost.
func dirWatchQuickDelay(interval, quickDur time.Duration, entries int) (time.Duration, bool) {
	if interval <= 0 {
		return 0, false
	}
	cost := dirWatchScanCost(quickDur, entries)
	scaled := cost * time.Duration(dirWatchQuickScanFactor)
	if scaled <= interval {
		return interval, false
	}
	delay := scaled
	if delay > dirWatchQuickScanMaxWait {
		delay = dirWatchQuickScanMaxWait
	}
	if floor := quickDur + interval; delay < floor {
		delay = floor
	}
	return delay, true
}

// dirWatchIdleBackoff doubles a throttled base delay for each consecutive
// unchanged scan, capped at maxWait. A change resets the count so detection
// latency returns to the normal adaptive delay.
func dirWatchIdleBackoff(base time.Duration, stable int, maxWait time.Duration) time.Duration {
	if base <= 0 || stable <= 0 {
		return base
	}
	delay := base
	for i := 0; i < stable; i++ {
		if maxWait > 0 && delay >= maxWait {
			return maxWait
		}
		if maxWait > 0 && delay > maxWait/2 {
			delay = maxWait
			break
		}
		delay *= 2
	}
	if maxWait > 0 && delay > maxWait {
		return maxWait
	}
	return delay
}

// dirMarkExists reports whether a mark still names an existing entry. Missing
// paths do not exist for mark purposes. Lstat avoids following the final
// component so a symlink mark stays valid while its target is inaccessible.
func dirMarkExists(workRoot, rel string) bool {
	if !pathAttemptOK(rel) {
		return false
	}
	norm, err := normalizeDirPathWithParent(rel)
	if err != nil || norm == "." {
		return false
	}
	full := resolveWorkPath(workRoot, norm)
	_, lerr := os.Lstat(full)
	return lerr == nil
}

// pruneDirMarks drops marks whose paths no longer exist and normalizes the
// remaining marks workspace-relative, symlink-confined, sorted and unique.
// Pruning is path-based: an out-of-band rename is observed as delete+create,
// so the stale old-path mark is pruned and the new path is not marked (no
// remap is invented by the watcher; explicit dir rename still remaps).
func pruneDirMarks(workRoot string, marks []string) []string {
	return sanitizeDirMarks(workRoot, marks, func(m string) (string, bool) {
		if dirMarkExists(workRoot, m) == false {
			return "", false
		}
		return m, true
	})
}

// dirWatchPruneMarks prunes/normalizes one listing's marks and reports whether
// they changed. Callers bump revision once for the whole tick/view update.
func (s *contextService) dirWatchPruneMarks(d *dirViewState) bool {
	if d == nil {
		return false
	}
	old := append([]string(nil), d.Marks...)
	nw := s.dirPruneMarks(d.Marks)
	if dirMarksEqual(old, nw) {
		return false
	}
	d.Marks = nw
	return true
}

func (s *contextService) applyDirWatchEntries(rec *serviceViewRec, entries []dirEntry) {
	d := rec.Dir
	if d == nil || isHomeAliasPath(d.Path) {
		return
	}
	_, selPath := dirSelectedIdentity(d)
	d.Entries = entries
	d.contentGen++
	s.dirWatchPruneMarks(d)
	d.Revision++
	d.invalidMode = "watch"
	rec.Title = dirViewTitle(d.Path)
	if selPath != "" {
		if selectDirEntryByPath(d, selPath) {
			return
		}
	}
	clampDirCursor(d)
}

func (s *contextService) refreshDirFromWatch(rec *serviceViewRec) {
	d := rec.Dir
	if d == nil || isHomeAliasPath(d.Path) {
		return
	}
	// Never follow a watched path that has been replaced by an escaping symlink.
	entries := []dirEntry{}
	if _, exists, cerr := s.dirConfine(d.Path); cerr == nil && exists {
		if list, err := s.dirReadEntries(d.Path); err == nil {
			entries = list
		}
	}
	s.applyDirWatchEntries(rec, entries)
}

type dirWatchRefreshJob struct {
	recID       string
	path        string
	gen         int
	showHidden  bool
	showBackups bool
	workRoot    string
	profileCfg  *ProfileConfig
	dirty       bool
}

// refreshDirFromWatchMaybe applies a watcher-driven listing refresh on the
// serialized loop for small directories (bounded sync read) and hands large
// directories to a dedicated background reader so a 5k-entry refresh never
// stalls typing/Code input. It returns true when entries were applied now.
func (s *contextService) refreshDirFromWatchMaybe(rec *serviceViewRec) bool {
	d := rec.Dir
	if d == nil || isHomeAliasPath(d.Path) {
		return true
	}
	entries, complete, err := s.dirReadEntriesCapped(d.Path)
	if complete {
		if err != nil {
			entries = []dirEntry{}
		}
		s.applyDirWatchEntries(rec, entries)
		return true
	}
	if err != nil {
		s.applyDirWatchEntries(rec, []dirEntry{})
		return true
	}
	job := &dirWatchRefreshJob{
		recID: rec.ID, path: d.Path, gen: d.watchGen,
		showHidden: d.ShowHidden, showBackups: d.ShowBackups,
	}
	if s.dirWatchRefreshPending == nil {
		s.dirWatchRefreshPending = make(map[string]*dirWatchRefreshJob)
	}
	if a := s.dirWatchRefreshActive; a != nil && a.recID == job.recID &&
		a.path == job.path && a.gen == job.gen &&
		a.showHidden == job.showHidden && a.showBackups == job.showBackups {
		a.dirty = true
		return false
	}
	// Coalesce pending refreshes per listing: newest path/generation wins.
	s.dirWatchRefreshPending[rec.ID] = job
	s.pumpDirWatchRefresh()
	return false
}

func (s *contextService) dirWatchRefreshResultCh() <-chan dirReadResult {
	if s == nil || s.dirWatchRefreshWorker == nil {
		return nil
	}
	return s.dirWatchRefreshWorker.resCh
}

func (s *contextService) dirWatchRefreshJobValid(job *dirWatchRefreshJob) bool {
	if job == nil || s.vm == nil {
		return false
	}
	rec := s.vm.byID[job.recID]
	if rec == nil || rec.Kind != viewKindListing || rec.Dir == nil ||
		s.dirWatchAttached(rec) == false {
		return false
	}
	d := rec.Dir
	return d.Path == job.path && d.watchGen == job.gen &&
		d.ShowHidden == job.showHidden && d.ShowBackups == job.showBackups
}

func (s *contextService) pumpDirWatchRefresh() {
	w := s.dirWatchRefreshWorker
	if w == nil {
		return
	}
	for s.dirWatchRefreshActive == nil && len(s.dirWatchRefreshPending) > 0 {
		var job *dirWatchRefreshJob
		for _, j := range s.dirWatchRefreshPending {
			job = j
			break
		}
		delete(s.dirWatchRefreshPending, job.recID)
		if s.dirWatchRefreshJobValid(job) == false {
			continue
		}
		workRoot := "."
		if s.core != nil && s.core.WorkRoot != "" {
			workRoot = s.core.WorkRoot
		}
		var profileCfg *ProfileConfig
		if s.profileRootsActive() {
			profileCfg = s.profileConfig
		}
		job.workRoot = workRoot
		job.profileCfg = profileCfg
		job.dirty = false
		s.dirWatchRefreshActive = job
		w.ensureStart()
		select {
		case w.reqCh <- dirReadJob{workRoot: workRoot, profileConfig: profileCfg, rel: job.path}:
		default:
			// Worker unexpectedly busy: keep the job pending for the next pump.
			s.dirWatchRefreshActive = nil
			s.dirWatchRefreshPending[job.recID] = job
			return
		}
	}
}

func (s *contextService) handleDirWatchRefreshResult(res dirReadResult) {
	job := s.dirWatchRefreshActive
	s.dirWatchRefreshActive = nil
	if job != nil && s.dirWatchRefreshJobValid(job) {
		entries := res.entries
		if res.err != nil {
			entries = []dirEntry{}
		}
		if rec := s.vm.byID[job.recID]; rec != nil {
			s.applyDirWatchEntries(rec, entries)
			s.dirWatchChanged = true
			s.workspaceSearchWarmKick(wsWarmReasonWatch)
		}
		if job.dirty {
			// A newer watcher observation arrived while this read was in
			// flight; re-read once to land the latest entries deterministically.
			if s.dirWatchRefreshPending == nil {
				s.dirWatchRefreshPending = make(map[string]*dirWatchRefreshJob)
			}
			next := *job
			next.dirty = false
			s.dirWatchRefreshPending[job.recID] = &next
		}
	} else if job != nil && job.dirty {
		// Stale active job: drop; no re-read needed because path/gen changed.
	}
	s.pumpDirWatchRefresh()
	if s.dirWatchRefreshActive == nil && len(s.dirWatchRefreshPending) == 0 && s.dirWatchChanged {
		s.flushDirWatchPublish()
	}
}

// dirWatchAttached reports whether a listing view is currently attached to a
// pane. Closed tabs stay in vm.views and vm.byDirPath for reopen/reveal, but
// only pane-attached listings are watched and counted (M6-T8).
func (s *contextService) dirWatchAttached(rec *serviceViewRec) bool {
	if s.vm == nil || rec == nil || rec.Kind != viewKindListing || rec.Dir == nil {
		return false
	}
	return s.vm.paneContaining(rec.ID) != nil
}

func dirEntriesSame(a, b []dirEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Path != b[i].Path || a[i].Kind != b[i].Kind ||
			a[i].Size != b[i].Size || a[i].Mtime != b[i].Mtime ||
			a[i].Hidden != b[i].Hidden || a[i].Backup != b[i].Backup {
			return false
		}
	}
	return true
}

func dirWatchMetaDiff(oldMeta, newMeta map[string]string) map[string]bool {
	out := map[string]bool{}
	for name, oldLine := range oldMeta {
		if newLine, ok := newMeta[name]; ok == false || newLine != oldLine {
			out[name] = true
		}
	}
	for name, newLine := range newMeta {
		if oldLine, ok := oldMeta[name]; ok == false || oldLine != newLine {
			out[name] = true
		}
	}
	return out
}

func dirWatchMetaFromEntries(entries []dirEntry) map[string]string {
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.Name] = e.Kind + "|" + e.Path + "|" + formatInt64(e.Size) + "|" + formatInt64(e.Mtime)
	}
	return out
}

func (w *dirWatchWorker) ensureViewState(recID, path string, gen int) *dirWatchViewState {
	if w == nil {
		return nil
	}
	if w.states == nil {
		w.states = make(map[string]*dirWatchViewState)
	}
	st := w.states[recID]
	if st == nil || st.path != path || st.gen != gen {
		st = &dirWatchViewState{path: path, gen: gen}
		w.states[recID] = st
	}
	return st
}

func (w *dirWatchWorker) resetViewState(recID, path string, gen int) *dirWatchViewState {
	if w == nil {
		return nil
	}
	if w.states == nil {
		w.states = make(map[string]*dirWatchViewState)
	}
	st := &dirWatchViewState{path: path, gen: gen}
	w.states[recID] = st
	return st
}

// dirWatchRootTopOnly reports the filesystem root listing, whose watcher uses
// immediate top-level entries only instead of an unbounded recursive scan of
// the entire filesystem (which would also tie up the single full-scan worker).
func dirWatchRootTopOnly(path string) bool {
	return path == "/"
}

// dirWatchFlatListing reports a directory whose current visible listing has no
// subdirectories. For such a directory the recursive full scan and the cheap
// immediate-entry scan cover exactly the same entries; polling only the
// immediate entries avoids statting every file twice per watcher cycle.
func dirWatchFlatListing(d *dirViewState) bool {
	if d == nil {
		return false
	}
	if d.Filter == "" {
		ensureDirCache(d)
		return d.entryDirCount == 0
	}
	for i := range d.Entries {
		e := &d.Entries[i]
		if dirEntryVisible(*e, d.ShowHidden, d.ShowBackups) &&
			(e.Mode&syscall.S_IFMT == syscall.S_IFDIR || e.Kind == "dir") {
			return false
		}
	}
	return true
}

// dirWatchBaseline (re)establishes the signature baseline for a listing after
// open/refresh/navigation. Small trees complete synchronously within a small
// budget (preserving exact baseline semantics); larger trees leave watchSig
// empty and hand the full scan to the background worker.
func (s *contextService) dirWatchBaseline(rec *serviceViewRec) {
	if rec == nil || rec.Dir == nil {
		return
	}
	d := rec.Dir
	d.watchGen++
	d.watchSig = ""
	if isSamplesAliasPath(d.Path) || isHomeAliasPath(d.Path) || s.dirWatchEnabled() == false || s.core == nil {
		if s.dirWatchWorker != nil && s.dirWatchWorker.states != nil {
			delete(s.dirWatchWorker.states, rec.ID)
		}
		return
	}
	w := s.dirWatchWorker
	topOnly := dirWatchRootTopOnly(d.Path)
	if topOnly || dirWatchFlatListing(d) {
		// Root top-only and flat directories only use immediate-entry polling
		// and have no nested subtree to scan. Establish that immediate baseline
		// synchronously so a deletion that lands before the first ticker scan
		// (for example an ephemeral flat directory opened then removed) is still
		// observed as a change from the listing that was shown, rather than
		// silently adopting the already-missing directory as the baseline.
		// Flat listings keep watchSig empty so a later transition to a nested
		// tree starts a full-scan baseline as before.
		imm := computeDirWatchImmediateFilterEx(s.core.WorkRoot, d.Path, nil,
			s.dirWatchExclude, d.ShowHidden, d.ShowBackups)
		if topOnly {
			d.watchSig = imm.sig
		}
		st := w.resetViewState(rec.ID, d.Path, d.watchGen)
		if st != nil {
			st.immReady = true
			st.immSig = imm.sig
			st.immMetas = imm.metas
			st.immAt = imm.at
			st.throttled = true
			st.showHidden = d.ShowHidden
			st.showBackups = d.ShowBackups
		}
		return
	}
	var prev *dirWatchViewState
	if w != nil && w.states != nil {
		prev = w.states[rec.ID]
	}
	samePath := prev != nil && prev.path == d.Path &&
		prev.showHidden == d.ShowHidden && prev.showBackups == d.ShowBackups
	sig, complete := computeDirWatchSigLimitedFilterEx(s.core.WorkRoot, d.Path,
		syncDirWatchBudgetEntries, syncDirWatchBudgetDur, nil, s.dirWatchExclude, d.ShowHidden, d.ShowBackups)
	if complete {
		d.watchSig = sig
		st := w.resetViewState(rec.ID, d.Path, d.watchGen)
		if st != nil {
			st.throttled = false
			st.showHidden = d.ShowHidden
			st.showBackups = d.ShowBackups
		}
		return
	}
	st := (*dirWatchViewState)(nil)
	if samePath {
		// Refresh/reveal re-baselines the same directory. Preserve the
		// adaptive scan schedule and per-entry baselines so repeated reveal or
		// refresh on a huge tree does not bypass throttling and queue a full
		// subtree scan after every request. The new generation still discards
		// any in-flight result for the old baseline.
		st = prev
		st.gen = d.watchGen
		st.quickBusy = false
		st.stableQuick = 0
		if st.throttled && st.nextFull.After(time.Now()) {
			return
		}
	} else {
		st = w.resetViewState(rec.ID, d.Path, d.watchGen)
		if st != nil {
			// An async baseline scan is in flight; allow cheap immediate
			// checks to run in parallel so top-level edits still refresh
			// promptly.
			st.throttled = true
			st.showHidden = d.ShowHidden
			st.showBackups = d.ShowBackups
		}
	}
	s.enqueueDirWatchJob(dirWatchJob{
		workRoot:    s.core.WorkRoot,
		recID:       rec.ID,
		path:        d.Path,
		gen:         d.watchGen,
		wantRoot:    true,
		exclude:     s.dirWatchExclude,
		showHidden:  d.ShowHidden,
		showBackups: d.ShowBackups,
	})
}

func (s *contextService) dirWatchJobValid(job dirWatchJob) bool {
	if s.vm == nil || s.dirWatchAttached(s.vm.byID[job.recID]) == false {
		return false
	}
	rec := s.vm.byID[job.recID]
	return rec.Dir.Path == job.path && rec.Dir.watchGen == job.gen
}

func (s *contextService) startDirWatchJob(job dirWatchJob) {
	w := s.dirWatchWorker
	if w == nil {
		return
	}
	w.ensureStart()
	s.dirWatchBusy = true
	s.dirWatchActive = job
	select {
	case w.reqCh <- job:
	default:
		s.dirWatchPending[job.recID] = job
		s.dirWatchBusy = false
		s.dirWatchActive = dirWatchJob{}
	}
}

// enqueueDirWatchJob coalesces pending work per view and skips a duplicate
// request while the same view/path/generation is already being scanned.
func (s *contextService) enqueueDirWatchJob(job dirWatchJob) {
	if s.dirWatchWorker == nil {
		return
	}
	if s.dirWatchBusy {
		if s.dirWatchActive.recID == job.recID && s.dirWatchActive.path == job.path &&
			s.dirWatchActive.gen == job.gen {
			return
		}
		s.dirWatchPending[job.recID] = job
		return
	}
	s.startDirWatchJob(job)
}

func (s *contextService) flushDirWatchPublish() {
	if s.dirWatchChanged == false {
		return
	}
	s.dirWatchChanged = false
	s.seq++
	audit := &auditMeta{Source: "dir-watch", Actor: "watcher"}
	snap := s.makeSnapshot(audit)
	s.publish(snap)
}

func (s *contextService) startNextDirWatchJob() {
	for len(s.dirWatchPending) > 0 {
		var next dirWatchJob
		for _, job := range s.dirWatchPending {
			next = job
			break
		}
		delete(s.dirWatchPending, next.recID)
		if s.dirWatchJobValid(next) == false {
			continue
		}
		s.startDirWatchJob(next)
		return
	}
	s.dirWatchBusy = false
	s.dirWatchActive = dirWatchJob{}
	s.flushDirWatchPublish()
}

func (s *contextService) dirWatchScheduleAfterFull(st *dirWatchViewState, res dirWatchResult) {
	if st == nil {
		return
	}
	interval := time.Duration(s.dirWatchIntervalMs) * time.Millisecond
	st.lastFullDur = res.duration
	st.lastFullEntries = res.entries
	delay, throttled := dirWatchAdaptiveDelayFor(interval, res.duration, res.entries)
	st.throttled = throttled
	if interval > 0 && res.imm.sig != "" {
		// The full scan already refreshed the immediate-entry snapshot, so a
		// quick poll immediately after it would stat every top-level entry a
		// second time for no new information. Keep the quick schedule at a
		// backed-off interval bounded by its top-level entry count; a long
		// full scan still leaves quick polls running once one is in flight.
		quickEntries := len(res.imm.metas)
		quickCost := time.Duration(quickEntries) * dirWatchScanCostPerEntry
		quickDelay, _ := dirWatchQuickDelay(interval, quickCost, quickEntries)
		if quickDelay < interval {
			quickDelay = interval
		}
		quickDelay = dirWatchIdleBackoff(quickDelay, 1, dirWatchQuickIdleMaxWait)
		floor := time.Now().Add(quickDelay)
		if st.nextQuick.IsZero() || st.nextQuick.Before(floor) {
			st.nextQuick = floor
		}
	}
	if throttled {
		if st.lastBaseline || st.lastFullMoved {
			st.stableFull = 0
		} else {
			st.stableFull++
		}
		delay = dirWatchIdleBackoff(delay, st.stableFull, dirWatchFullScanMaxWait)
		next := res.started.Add(delay)
		if next.Before(time.Now()) {
			// Never queue a scan whose measured interval has already elapsed;
			// the next tick picks it up after at least one interval from now.
			next = time.Now().Add(interval)
		}
		st.nextFull = next
	} else {
		st.stableFull = 0
		st.nextFull = time.Time{}
	}
	st.lastBaseline = false
	st.lastFullMoved = false
}

func (s *contextService) applyDirWatchFullResult(rec *serviceViewRec, st *dirWatchViewState, res dirWatchResult) bool {
	d := rec.Dir
	prevFull := d.watchSig
	imm := res.imm
	topChanged := false
	baselineEntriesChanged := false
	nestedChanged := false
	staleImm := false
	touchedNow := map[string]bool{}

	visibleEntries := visibleDirEntries(d)
	if st.immReady {
		if imm.at.Before(st.immAt) {
			staleImm = true
		} else if imm.sig != st.immSig {
			touchedNow = dirWatchMetaDiff(st.immMetas, imm.metas)
			if st.touched == nil && len(touchedNow) > 0 {
				st.touched = make(map[string]bool)
			}
			for name := range touchedNow {
				st.touched[name] = true
			}
			st.immSig = imm.sig
			st.immMetas = imm.metas
			st.immAt = imm.at
			topChanged = true
		} else {
			st.immAt = imm.at
		}
	} else {
		st.immReady = true
		st.immSig = imm.sig
		st.immMetas = imm.metas
		st.immAt = imm.at
		if prevFull != "" && dirEntriesSame(visibleEntries, imm.entries) == false {
			topChanged = true
			touchedNow = dirWatchMetaDiff(dirWatchMetaFromEntries(visibleEntries), dirWatchMetaFromEntries(imm.entries))
			if st.touched == nil && len(touchedNow) > 0 {
				st.touched = make(map[string]bool)
			}
			for name := range touchedNow {
				st.touched[name] = true
			}
		}
	}

	if prevFull == "" {
		if res.job.wantRoot && res.rootOK && dirEntriesSame(visibleEntries, res.rootEntries) == false {
			// A change landed while the initial async baseline scan was in
			// flight; refresh once so the listing catches up instead of
			// silently baselining stale entries.
			baselineEntriesChanged = true
		}
	} else if st.topReady == false {
		if topChanged == false && len(st.touched) == 0 && res.sig != prevFull {
			nestedChanged = true
		}
	}

	if st.topReady == false {
		st.topHashes = dirWatchCloneTopHashes(res.topHashes)
		st.topReady = true
	} else {
		for name, oldHash := range st.topHashes {
			newHash, ok := res.topHashes[name]
			if ok == false || newHash != oldHash {
				if st.touched[name] == false && touchedNow[name] == false {
					nestedChanged = true
				}
			}
		}
		for name, newHash := range res.topHashes {
			oldHash, ok := st.topHashes[name]
			if ok == false || oldHash != newHash {
				if st.touched[name] == false && touchedNow[name] == false {
					nestedChanged = true
				}
			}
		}
		st.topHashes = dirWatchCloneTopHashes(res.topHashes)
	}
	if staleImm == false {
		st.touched = nil
	}

	d.watchSig = res.sig
	changed := topChanged || baselineEntriesChanged || nestedChanged
	st.lastBaseline = prevFull == ""
	st.lastFullMoved = changed
	if changed {
		st.stableQuick = 0
		return s.refreshDirFromWatchMaybe(rec)
	}
	if s.dirWatchPruneMarks(d) {
		d.Revision++
		d.invalidMode = "watch"
		st.lastFullMoved = true
		st.stableQuick = 0
		return true
	}
	return false
}

func (s *contextService) applyDirWatchImmediate(rec *serviceViewRec, st *dirWatchViewState, imm dirWatchImmediateSnapshot) bool {
	if st.immReady == false {
		st.immReady = true
		st.immSig = imm.sig
		st.immMetas = imm.metas
		st.immAt = imm.at
		return false
	}
	if imm.at.Before(st.immAt) {
		return false
	}
	if imm.sig == st.immSig {
		st.immAt = imm.at
		return false
	}
	touched := dirWatchMetaDiff(st.immMetas, imm.metas)
	if st.touched == nil && len(touched) > 0 {
		st.touched = make(map[string]bool)
	}
	for name := range touched {
		st.touched[name] = true
	}
	st.immSig = imm.sig
	st.immMetas = imm.metas
	st.immAt = imm.at
	return s.refreshDirFromWatchMaybe(rec)
}

func (s *contextService) dirWatchShouldDeferQuickPublish() bool {
	w := s.dirWatchWorker
	if w == nil {
		return false
	}
	if s.dirWatchBusy == false && len(s.dirWatchPending) == 0 {
		return false
	}
	interval := time.Duration(s.dirWatchIntervalMs) * time.Millisecond
	shortScan := func(job dirWatchJob) bool {
		st := w.states[job.recID]
		if st == nil || st.path != job.path || st.gen != job.gen {
			return false
		}
		if st.lastFullDur <= 0 {
			return false
		}
		return st.lastFullDur <= interval
	}
	if s.dirWatchBusy && shortScan(s.dirWatchActive) == false {
		return false
	}
	for _, job := range s.dirWatchPending {
		if shortScan(job) == false {
			return false
		}
	}
	return true
}

func (s *contextService) handleDirWatchQuickResult(res dirWatchResult) {
	w := s.dirWatchWorker
	if w == nil {
		return
	}
	for _, qr := range res.quickResults {
		st := w.states[qr.job.recID]
		if st == nil || st.path != qr.job.path || st.gen != qr.job.gen {
			continue
		}
		st.quickBusy = false
		st.lastQuickDur = qr.duration
		st.lastQuickEntries = qr.entries
		rec := (*serviceViewRec)(nil)
		if s.vm != nil {
			rec = s.vm.byID[qr.job.recID]
		}
		valid := rec != nil && rec.Kind == viewKindListing && rec.Dir != nil &&
			s.dirWatchAttached(rec) && rec.Dir.Path == qr.job.path &&
			rec.Dir.watchGen == qr.job.gen
		wasReady := st.immReady
		moved := wasReady && qr.imm.sig != st.immSig
		if moved {
			st.stableFull = 0
		}
		interval := time.Duration(s.dirWatchIntervalMs) * time.Millisecond
		delay, throttled := dirWatchQuickDelay(interval, qr.duration, qr.entries)
		if throttled {
			if moved == false && wasReady && valid {
				st.stableQuick++
			} else {
				st.stableQuick = 0
			}
			delay = dirWatchIdleBackoff(delay, st.stableQuick, dirWatchQuickIdleMaxWait)
			next := time.Now().Add(delay)
			st.nextQuick = next
		} else {
			st.stableQuick = 0
			st.nextQuick = time.Time{}
		}
		if valid == false {
			continue
		}
		if s.applyDirWatchImmediate(rec, st, qr.imm) {
			s.dirWatchChanged = true
			s.workspaceSearchWarmKick(wsWarmReasonWatch)
		}
	}
	if s.dirWatchChanged && s.dirWatchShouldDeferQuickPublish() == false {
		s.flushDirWatchPublish()
	}
}

func (s *contextService) handleDirWatchResult(res dirWatchResult) {
	if res.quick {
		s.handleDirWatchQuickResult(res)
		return
	}
	s.dirWatchBusy = false
	s.dirWatchActive = dirWatchJob{}
	rec := (*serviceViewRec)(nil)
	if s.vm != nil {
		rec = s.vm.byID[res.job.recID]
	}
	if rec != nil && rec.Kind == viewKindListing && rec.Dir != nil &&
		s.dirWatchAttached(rec) && rec.Dir.Path == res.job.path &&
		rec.Dir.watchGen == res.job.gen {
		st := s.dirWatchWorker.ensureViewState(rec.ID, rec.Dir.Path, rec.Dir.watchGen)
		changed := s.applyDirWatchFullResult(rec, st, res)
		s.dirWatchScheduleAfterFull(st, res)
		if changed {
			s.dirWatchChanged = true
			s.workspaceSearchWarmKick(wsWarmReasonWatch)
		}
	}
	s.startNextDirWatchJob()
}

func (s *contextService) initDirWatchSignatures() {
	if s.vm == nil {
		return
	}
	for _, rec := range s.vm.views {
		if s.dirWatchAttached(rec) && rec.Dir != nil && rec.Dir.watchSig == "" {
			s.dirWatchBaseline(rec)
		}
	}
}

func (s *contextService) scanDirWatcher() {
	if s.vm == nil || s.dirWatchIntervalMs <= 0 {
		return
	}
	w := s.dirWatchWorker
	if w == nil {
		return
	}
	s.pumpDirWatchRefresh()
	now := time.Now()
	var quickJobs []dirWatchJob
	for _, rec := range s.vm.views {
		if s.dirWatchAttached(rec) == false {
			continue
		}
		d := rec.Dir
		if d == nil {
			continue
		}
		st := w.ensureViewState(rec.ID, d.Path, d.watchGen)
		quickDue := st.nextQuick.IsZero() || !now.Before(st.nextQuick)
		if dirWatchRootTopOnly(d.Path) || dirWatchFlatListing(d) {
			if st.quickBusy == false && quickDue {
				quickJobs = append(quickJobs, dirWatchJob{
					workRoot:    s.core.WorkRoot,
					recID:       rec.ID,
					path:        d.Path,
					gen:         d.watchGen,
					exclude:     s.dirWatchExclude,
					showHidden:  d.ShowHidden,
					showBackups: d.ShowBackups,
				})
			}
			continue
		}
		due := st.nextFull.IsZero() || !now.Before(st.nextFull)
		if due {
			s.enqueueDirWatchJob(dirWatchJob{
				workRoot:    s.core.WorkRoot,
				recID:       rec.ID,
				path:        d.Path,
				gen:         d.watchGen,
				wantRoot:    d.watchSig == "",
				exclude:     s.dirWatchExclude,
				showHidden:  d.ShowHidden,
				showBackups: d.ShowBackups,
			})
			// Just starting a full scan: its immediate snapshot will cover
			// this tick without queueing a duplicate top-level poll.
			if s.dirWatchBusy && s.dirWatchActive.recID == rec.ID {
				continue
			}
		}
		if st.throttled && st.quickBusy == false && quickDue {
			quickJobs = append(quickJobs, dirWatchJob{
				workRoot:    s.core.WorkRoot,
				recID:       rec.ID,
				path:        d.Path,
				gen:         d.watchGen,
				exclude:     s.dirWatchExclude,
				showHidden:  d.ShowHidden,
				showBackups: d.ShowBackups,
			})
		}
	}
	if len(quickJobs) == 0 {
		return
	}
	w.ensureStart()
	batch := dirWatchQuickBatch{jobs: quickJobs}
	select {
	case w.quickCh <- batch:
		for _, job := range quickJobs {
			st := w.states[job.recID]
			if st != nil && st.path == job.path && st.gen == job.gen {
				st.quickBusy = true
			}
		}
	default:
	}
}

func (s *contextService) dirWatchEnabled() bool {
	return s.dirWatchIntervalMs > 0
}

func (s *contextService) dirWatchStatus() map[string]any {
	watched := 0
	if s.dirWatchEnabled() && s.vm != nil {
		for _, rec := range s.vm.views {
			if s.dirWatchAttached(rec) {
				watched++
			}
		}
	}
	out := map[string]any{
		"enabled":     s.dirWatchEnabled(),
		"interval_ms": s.dirWatchIntervalMs,
		"watched":     watched,
	}
	if w := s.dirWatchWorker; w != nil {
		out["stats"] = map[string]any{
			"full_scans":          atomic.LoadInt64(&w.fullScans),
			"full_scan_ms":        float64(atomic.LoadInt64(&w.fullScanNanos)) / 1e6,
			"full_scan_entries":   atomic.LoadInt64(&w.fullScanEntries),
			"last_full_scan_ms":   float64(atomic.LoadInt64(&w.lastFullScanNanos)) / 1e6,
			"quick_batches":       atomic.LoadInt64(&w.quickBatches),
			"quick_checks":        atomic.LoadInt64(&w.quickChecks),
			"quick_check_ms":      float64(atomic.LoadInt64(&w.quickCheckNanos)) / 1e6,
			"last_quick_check_ms": float64(atomic.LoadInt64(&w.lastQuickCheckNanos)) / 1e6,
		}
	}
	return out
}
