package logic

import (
	"errors"
	"sync"
	"time"
)

// Asynchronous Dir filesystem reads (todo 031).
//
// The serialized Go context service must stay responsive while a large Dir
// listing is being read, statted and sorted. Small directories complete within
// a tight synchronous budget on the service loop; large listings are handed to
// one background worker and their request is completed when the result returns.
// All open-dir/dir requests received while a read is in flight are queued in
// arrival order so per-op semantics (seq, base_seq, history, marks, response
// fields) stay deterministic, while unrelated typing/Code/scroll requests
// continue to be handled immediately.
const (
	dirSyncReadEntryBudget = 512
	dirSyncReadDurBudget   = 2 * time.Millisecond
	// dirAsyncQueueBound bounds open-dir/dir (and close-buffer/restore-save)
	// requests parked behind one in-flight large directory read. Each accepted
	// request keeps its own id/audit/response; overflow is rejected with a
	// structured queue_full error and no mutation.
	dirAsyncQueueBound = 64
)

var errDirReadCanceled = errors.New("dir read canceled")

type dirReadJob struct {
	workRoot      string
	homeRoot      string
	profileConfig *ProfileConfig
	rel           string
}

type dirReadResult struct {
	entries []dirEntry
	err     error
}

type dirAsyncWorker struct {
	reqCh    chan dirReadJob
	resCh    chan dirReadResult
	stopCh   chan struct{}
	mu       sync.Mutex
	started  bool
	stopOnce sync.Once
	wg       sync.WaitGroup
}

func newDirAsyncWorker() *dirAsyncWorker {
	return &dirAsyncWorker{
		reqCh:  make(chan dirReadJob, 1),
		resCh:  make(chan dirReadResult, 4),
		stopCh: make(chan struct{}),
	}
}

func (w *dirAsyncWorker) ensureStart() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.wg.Add(1)
	w.mu.Unlock()
	go w.run()
}

func (w *dirAsyncWorker) run() {
	defer w.wg.Done()
	for {
		select {
		case <-w.stopCh:
			return
		case job := <-w.reqCh:
			reader := &contextService{
				core:          &SliceCore{WorkRoot: job.workRoot, homeRoot: job.homeRoot},
				profileConfig: job.profileConfig,
			}
			entries, _, err := reader.dirReadEntriesBudgetCancel(job.rel, 0, 0, w.stopCh)
			select {
			case w.resCh <- dirReadResult{entries: entries, err: err}:
			case <-w.stopCh:
				return
			}
		}
	}
}

func (w *dirAsyncWorker) stop() {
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

type dirPendingRead struct {
	client *clientState
	cont   func([]dirEntry, error)
}

type dirQueuedRequest struct {
	client *clientState
	req    *JsonVal
	id     any
	audit  *auditMeta
}

func (s *contextService) dirReadResultCh() <-chan dirReadResult {
	if s == nil || s.dirAsyncWorker == nil {
		return nil
	}
	return s.dirAsyncWorker.resCh
}

// dirReadMaybeAsync resolves rel off the serialized service loop when the
// directory is larger than the synchronous budget. cont always runs on the
// service loop (immediately for sync completions, from handleDirReadResult for
// async ones). The boolean result reports whether the request is now pending.
func (s *contextService) dirReadMaybeAsync(rel string, cont func([]dirEntry, error)) bool {
	if s.dirAsyncReady == false {
		entries, err := s.dirReadEntries(rel)
		cont(entries, err)
		return false
	}
	entries, complete, err := s.dirReadEntriesCapped(rel)
	if complete || err != nil {
		cont(entries, err)
		return false
	}
	if s.dirPending != nil {
		// Defensive fallback: callers queue dir requests while one is pending,
		// so this should not happen; never advertise a partial listing.
		entries, err = s.dirReadEntries(rel)
		cont(entries, err)
		return false
	}
	if s.dirAsyncWorker == nil {
		s.dirAsyncWorker = newDirAsyncWorker()
	}
	workRoot := "."
	var profileCfg *ProfileConfig
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	if s.profileRootsActive() {
		profileCfg = s.profileConfig
	}
	s.dirPending = &dirPendingRead{client: s.cur, cont: cont}
	s.dirAsyncWorker.ensureStart()
	homeRoot := ""
	if isHomeAliasPath(rel) && s.core != nil {
		homeRoot = s.core.homeRoot
	}
	job := dirReadJob{workRoot: workRoot, homeRoot: homeRoot, profileConfig: profileCfg, rel: rel}
	select {
	case s.dirAsyncWorker.reqCh <- job:
	case <-s.stopCh:
		s.dirPending = nil
		cont(nil, newDirOpErr("event_failed", "service is shutting down"))
		return false
	}
	return true
}

func (s *contextService) handleDirReadResult(res dirReadResult) {
	pending := s.dirPending
	if pending == nil {
		return
	}
	s.dirPending = nil
	prev := s.cur
	s.cur = pending.client
	pending.cont(res.entries, res.err)
	s.cur = prev
	s.drainDirQueue()
}

func (s *contextService) drainDirQueue() {
	for s.dirPending == nil && len(s.dirQueued) > 0 {
		q := s.dirQueued[0]
		s.dirQueued[0] = dirQueuedRequest{}
		s.dirQueued = s.dirQueued[1:]
		prev := s.cur
		s.cur = q.client
		s.handleServiceRequest(q.req, q.id, q.audit)
		s.cur = prev
	}
	if len(s.dirQueued) == 0 && s.dirQueued != nil {
		// Release the backing array once the queue drains.
		s.dirQueued = nil
	}
}

// dirReadEntriesBudget runs the bounded synchronous probe used before handing a
// large listing to the worker.
func (s *contextService) dirReadEntriesCapped(rel string) ([]dirEntry, bool, error) {
	return s.dirReadEntriesBudget(rel, dirSyncReadEntryBudget, dirSyncReadDurBudget)
}
