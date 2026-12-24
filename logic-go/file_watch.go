package logic

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Open editable buffer filesystem watcher and save-conflict guard            */

const DefaultFileWatchIntervalMs = 750

// fileStat is the minimal bounded disk baseline tracked per open editable
// buffer. Exists/size/mtime/dev/ino detect edits, atomic replacements,
// deletions and recreations without reading file contents on every tick.
type fileStat struct {
	exists  bool
	size    int64
	mtimeNS int64
	dev     uint64
	ino     uint64
}

type fileBaseline struct {
	root           string
	rel            string
	stat           fileStat
	modifiedOnDisk bool
}

func fileStatEqual(a, b fileStat) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return a.size == b.size && a.mtimeNS == b.mtimeNS &&
		a.dev == b.dev && a.ino == b.ino
}

func fileStatFromSyscall(st syscall.Stat_t) fileStat {
	return fileStat{
		exists:  true,
		size:    st.Size,
		mtimeNS: st.Mtim.Sec*1e9 + st.Mtim.Nsec,
		dev:     uint64(st.Dev),
		ino:     uint64(st.Ino),
	}
}

func fileStatFromInfo(fi os.FileInfo) fileStat {
	if fi == nil {
		return fileStat{}
	}
	out := fileStat{
		exists:  true,
		size:    fi.Size(),
		mtimeNS: fi.ModTime().UnixNano(),
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		out.dev = uint64(st.Dev)
		out.ino = uint64(st.Ino)
	}
	return out
}

func isMissingStatErr(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR)
}

// statConfinedFile stats rel under an already-open confinedRoot using the
// same symlink-confined rules as open/save. Missing targets are a normal
// exists:false baseline; other errors are returned for callers to handle.
func statConfinedFile(cr *confinedRoot, rel string) (fileStat, error) {
	st, err := cr.statPathFollow(rel)
	if err != nil {
		if isMissingStatErr(err) {
			return fileStat{}, nil
		}
		return fileStat{}, err
	}
	return fileStatFromSyscall(st), nil
}

func statFilePath(root, rel string) (fileStat, error) {
	cr, err := openConfinedRoot(root)
	if err != nil {
		return fileStat{}, err
	}
	defer cr.Close()
	return statConfinedFile(cr, rel)
}

func (s *contextService) fileWatchEnabled() bool {
	return s != nil && s.fileWatchIntervalMs > 0
}

func (s *contextService) fileBaselinesInit() map[int]*fileBaseline {
	if s.fileBaselines == nil {
		s.fileBaselines = make(map[int]*fileBaseline)
	}
	return s.fileBaselines
}

// refreshFileBaseline records the current disk stat as the buffer's baseline
// and clears modified_on_disk. Called after open (if absent), successful
// save/save-as/revert, and restore load.
func (s *contextService) refreshFileBaseline(b *Buffer) {
	if s == nil || s.core == nil || b == nil {
		return
	}
	baselines := s.fileBaselinesInit()
	if b.Name == "" || strings.HasPrefix(b.Name, "*") {
		delete(baselines, b.ID)
		b.modifiedOnDisk = false
		return
	}
	root, rel, ok := resolveCoreFilePath(s.core, b.Name)
	if !ok {
		delete(baselines, b.ID)
		b.modifiedOnDisk = false
		return
	}
	st, err := statFilePath(root, rel)
	if err != nil {
		// Unreadable/escaping paths are not tracked; save/open/conflict paths
		// still report their existing structured errors.
		delete(baselines, b.ID)
		b.modifiedOnDisk = false
		return
	}
	baselines[b.ID] = &fileBaseline{root: root, rel: rel, stat: st}
	b.modifiedOnDisk = false
}

func (s *contextService) setFileBaselineFromInfo(b *Buffer, root, rel string, fi os.FileInfo) {
	if s == nil || b == nil {
		return
	}
	st := fileStatFromInfo(fi)
	if st.exists == false {
		s.refreshFileBaseline(b)
		return
	}
	s.fileBaselinesInit()[b.ID] = &fileBaseline{
		root: root, rel: rel, stat: st,
	}
	b.modifiedOnDisk = false
}

func (s *contextService) ensureFileBaseline(b *Buffer) {
	if s == nil || b == nil {
		return
	}
	if _, ok := s.fileBaselinesInit()[b.ID]; ok {
		return
	}
	s.refreshFileBaseline(b)
}

func (s *contextService) recomputeFileBaselines() {
	s.fileBaselines = make(map[int]*fileBaseline)
	for _, b := range s.core.Buffers {
		s.refreshFileBaseline(b)
	}
}

func (s *contextService) logFileWatchTransition(b *Buffer, changed bool) {
	if b == nil {
		return
	}
	event := "cleared"
	if changed {
		event = "changed"
	}
	path := SanitizeAudit(b.Name)
	if len(path) > 160 {
		path = path[:160]
	}
	fmt.Fprintf(os.Stderr, "trich-slice: info file_watch event=%s buffer=%s path=%s\n",
		event, path, path)
}

// scanFileWatcher performs one bounded poll of the open editable buffers. It
// stats each unique confined path at most once, updates runtime-only
// modified_on_disk metadata, logs only transitions, and publishes one normal
// state/view update when anything changed. No recursive scans and no disk
// stats when no file-backed editable buffers are open.
func (s *contextService) scanFileWatcher() bool {
	if s == nil || s.core == nil {
		return false
	}
	s.scheduleSymbolIndexRefresh()
	scanStart := time.Now()
	s.fileWatchScans++
	defer func() { s.fileWatchLastScanNanos = int64(time.Since(scanStart)) }()
	baselines := s.fileBaselinesInit()

	// Prune baselines for buffers that are no longer open.
	live := make(map[int]bool, len(s.core.Buffers))
	for _, b := range s.core.Buffers {
		if b != nil {
			live[b.ID] = true
		}
	}
	for id := range baselines {
		if live[id] == false {
			delete(baselines, id)
		}
	}

	type bufPath struct {
		buf  *Buffer
		root string
		rel  string
		ok   bool
	}
	items := make([]bufPath, 0, len(s.core.Buffers))
	unique := make(map[string]bool)
	roots := make(map[string]bool)
	tracked := 0
	for _, b := range s.core.Buffers {
		if b == nil || b.Name == "" || strings.HasPrefix(b.Name, "*") {
			continue
		}
		if _, exists := baselines[b.ID]; exists {
			tracked++
		}
		root, rel, ok := resolveCoreFilePath(s.core, b.Name)
		if ok {
			items = append(items, bufPath{buf: b, root: root, rel: rel, ok: true})
			unique[root+"\x00"+rel] = true
			roots[root] = true
		} else {
			items = append(items, bufPath{buf: b})
		}
	}
	if len(items) == 0 {
		if tracked > 0 {
			s.recomputeFileBaselines()
		}
		return false
	}

	// Open each unique confined root once and stat each unique path once.
	openRoots := make(map[string]*confinedRoot, len(roots))
	defer func() {
		for _, cr := range openRoots {
			cr.Close()
		}
	}()
	for root := range roots {
		cr, err := openConfinedRoot(root)
		if err != nil {
			continue
		}
		openRoots[root] = cr
	}
	type statResult struct {
		st  fileStat
		err error
	}
	stats := make(map[string]statResult, len(unique))
	s.fileWatchPathStats += len(unique)
	for key := range unique {
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		cr := openRoots[parts[0]]
		if cr == nil {
			stats[key] = statResult{err: syscall.ENOENT}
			continue
		}
		st, err := statConfinedFile(cr, parts[1])
		stats[key] = statResult{st: st, err: err}
	}

	changedAny := false
	for _, item := range items {
		b := item.buf
		if item.ok == false {
			if _, exists := baselines[b.ID]; exists {
				delete(baselines, b.ID)
				if b.modifiedOnDisk {
					b.modifiedOnDisk = false
					changedAny = true
				}
			}
			continue
		}
		sr := stats[item.root+"\x00"+item.rel]
		base := baselines[b.ID]
		if base == nil || base.root != item.root || base.rel != item.rel {
			// Lazily establish a baseline for buffers created outside the
			// normal open/restore paths; never flag on first observation.
			if sr.err != nil && isMissingStatErr(sr.err) == false {
				continue
			}
			baselines[b.ID] = &fileBaseline{
				root: item.root, rel: item.rel, stat: sr.st,
			}
			if b.modifiedOnDisk {
				b.modifiedOnDisk = false
				changedAny = true
			}
			continue
		}
		changed := false
		if sr.err != nil && isMissingStatErr(sr.err) == false {
			// Cannot safely stat (for example a symlink swapped outside the
			// workspace): treat as externally changed rather than crashing.
			changed = true
		} else {
			changed = !fileStatEqual(sr.st, base.stat)
		}
		if changed != base.modifiedOnDisk || changed != b.modifiedOnDisk {
			base.modifiedOnDisk = changed
			b.modifiedOnDisk = changed
			changedAny = true
			s.logFileWatchTransition(b, changed)
		}
	}
	if changedAny {
		s.fileWatchPublishes++
		s.seq++
		audit := &auditMeta{Source: "file-watch", Actor: "watcher"}
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
	return changedAny
}

func (s *contextService) fileWatchStatus() map[string]any {
	watched := 0
	modified := 0
	if s != nil && s.core != nil {
		for _, b := range s.core.Buffers {
			if b == nil {
				continue
			}
			if _, ok := s.fileBaselines[b.ID]; ok {
				watched++
			}
			if b.modifiedOnDisk {
				modified++
			}
		}
	}
	return map[string]any{
		"enabled":          s.fileWatchEnabled(),
		"interval_ms":      s.fileWatchIntervalMs,
		"watched":          watched,
		"modified_on_disk": modified,
		"stats": map[string]any{
			"scans":        s.fileWatchScans,
			"paths_stat":   s.fileWatchPathStats,
			"publishes":    s.fileWatchPublishes,
			"last_scan_ms": float64(s.fileWatchLastScanNanos) / 1e6,
		},
	}
}

func parseOverwriteOption(req *JsonVal) (bool, string, string) {
	v := jsonGet(req, "overwrite")
	if v == nil || v.Kind == JSONNull {
		return false, "", ""
	}
	if v.Kind != JSONBool {
		return false, "invalid_request", "overwrite must be a boolean"
	}
	return v.Boolean, "", ""
}

func isSaveEvent(ev SliceEvent) bool {
	_, ok := saveEventTarget(nil, ev)
	return ok
}

// saveEventTarget returns the resolved save target path for any event that
// invokes the core save operation (save event, save command, C-x C-s key).
func saveEventTarget(core *SliceCore, ev SliceEvent) (string, bool) {
	current := func() string {
		if core == nil {
			return ""
		}
		if b := curBuf(core); b != nil {
			return b.Name
		}
		return ""
	}
	switch ev.Type {
	case SLICE_EVENT_SAVE:
		if ev.HasS1 && ev.S1 != "" {
			return ev.S1, true
		}
		return current(), true
	case SLICE_EVENT_COMMAND:
		if ev.S1 == "save" {
			if len(ev.Args) > 0 && ev.Args[0] != "" {
				return ev.Args[0], true
			}
			return current(), true
		}
	case SLICE_EVENT_KEY:
		if ev.S1 == "C-x C-s" {
			if core != nil && core.PromptActive {
				return "", false
			}
			return current(), true
		}
	}
	return "", false
}

// saveTargetMatchesBuffer reports whether target names the same confined file
// as the buffer's tracked baseline/current name.
func (s *contextService) saveTargetMatchesBuffer(b *Buffer, target string) bool {
	if s == nil || s.core == nil || b == nil || target == "" {
		return false
	}
	if target == b.Name {
		return true
	}
	troot, trel, tok := resolveCoreFilePath(s.core, target)
	if tok == false {
		return false
	}
	if base, ok := s.fileBaselines[b.ID]; ok && base != nil {
		return base.root == troot && base.rel == trel
	}
	root, rel, ok := resolveCoreFilePath(s.core, b.Name)
	return ok && root == troot && rel == trel
}

// checkSaveConflict rejects a stale save when the disk stat differs from the
// buffer baseline and the caller did not pass overwrite:true. Missing disk
// files (deleted externally) follow Electron's policy and are treated as a
// new file (safe recreate) without requiring overwrite. Returns false after
// sending the structured error response (no file/buffer/seq mutation).
func (s *contextService) checkSaveConflict(ev SliceEvent, overwrite bool, id any, audit *auditMeta) bool {
	if s == nil || s.core == nil || s.vm == nil {
		return true
	}
	target, ok := saveEventTarget(s.core, ev)
	if ok == false || target == "" {
		return true
	}
	b := curBuf(s.core)
	if b == nil {
		return true
	}
	base := s.fileBaselines[b.ID]
	if base == nil {
		return true
	}
	root, rel, ok := resolveCoreFilePath(s.core, target)
	if ok == false || root != base.root || rel != base.rel {
		return true
	}
	st, err := statFilePath(root, rel)
	if err != nil {
		// Preserve existing save error semantics for escape/symlink/permission
		// failures instead of masking them as a conflict.
		return true
	}
	if fileStatEqual(st, base.stat) {
		return true
	}
	if st.exists == false && base.stat.exists {
		// External deletion: Electron cmdSave treats a missing disk file as a
		// new file; allow saving to recreate it safely.
		return true
	}
	if overwrite {
		return true
	}
	s.respondError(id, "file_changed_on_disk",
		"save target changed on disk: "+TruncBytes(rel, 120), audit,
		map[string]any{
			"path":               rel,
			"overwrite_required": true,
			"modified_on_disk":   true,
		})
	return false
}

/* ------------------------------------------------------------------------- */
/* File watcher ticker (bounded interval; 0/negative disables)                */

type fileWatchTicker struct {
	tick   chan time.Time
	stopCh chan struct{}
	done   chan struct{}
}

func startFileWatchTicker(intervalMs int) *fileWatchTicker {
	if intervalMs <= 0 {
		return nil
	}
	t := &fileWatchTicker{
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

func (t *fileWatchTicker) stop() {
	if t == nil {
		return
	}
	close(t.stopCh)
	<-t.done
}

func (t *fileWatchTicker) channel() <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.tick
}
