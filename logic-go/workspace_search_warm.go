package logic

import (
	"sync"
	"time"
)

const (
	workspaceSearchWarmDefaultDebounce    = 75 * time.Millisecond
	workspaceSearchWarmDefaultMinGap      = 250 * time.Millisecond
	workspaceSearchWarmDefaultTimeout     = 3 * time.Second
	workspaceSearchWarmDefaultBackoffBase = 500 * time.Millisecond
	workspaceSearchWarmDefaultBackoffMax  = 30 * time.Second
)

type wsWarmResult uint8

const (
	wsWarmOK wsWarmResult = iota
	wsWarmSkipped
	wsWarmBusy
	wsWarmFailed
)

type wsWarmReason uint8

const (
	wsWarmReasonStartup wsWarmReason = 1 << iota
	wsWarmReasonSearch
	wsWarmReasonWatch
)

type workspaceSearchWarmConfig struct {
	Debounce    time.Duration
	MinGap      time.Duration
	Timeout     time.Duration
	BackoffBase time.Duration
	BackoffMax  time.Duration
}

func defaultWorkspaceSearchWarmConfig() workspaceSearchWarmConfig {
	return workspaceSearchWarmConfig{
		Debounce:    workspaceSearchWarmDefaultDebounce,
		MinGap:      workspaceSearchWarmDefaultMinGap,
		Timeout:     workspaceSearchWarmDefaultTimeout,
		BackoffBase: workspaceSearchWarmDefaultBackoffBase,
		BackoffMax:  workspaceSearchWarmDefaultBackoffMax,
	}
}

func normalizeWorkspaceSearchWarmConfig(c workspaceSearchWarmConfig) workspaceSearchWarmConfig {
	if c.Timeout <= 0 {
		c.Timeout = workspaceSearchWarmDefaultTimeout
	}
	if c.BackoffBase <= 0 {
		c.BackoffBase = workspaceSearchWarmDefaultBackoffBase
	}
	if c.BackoffMax <= 0 {
		c.BackoffMax = workspaceSearchWarmDefaultBackoffMax
	}
	if c.BackoffMax < c.BackoffBase {
		c.BackoffMax = c.BackoffBase
	}
	return c
}

// workspaceSearchWarmManager serializes background index maintenance for one
// context: at most one goroutine/refresh at a time, debounced coalescing,
// gap/backoff throttling, and stopCh shutdown. The refresh itself uses the
// search fast path's TryLock so foreground searches never block on it.
type workspaceSearchWarmManager struct {
	s      *contextService
	cfg    workspaceSearchWarmConfig
	hook   func(ok bool)
	stopCh <-chan struct{}
	wakeCh chan struct{}
	wg     sync.WaitGroup

	mu          sync.Mutex
	pending     wsWarmReason
	lastKick    time.Time
	lastRun     time.Time
	backoff     time.Duration
	nextAllowed time.Time
	runs        uint64
	oks         uint64
	lastResult  wsWarmResult
}

func (s *contextService) workspaceSearchWarmKick(reason wsWarmReason) {
	if s == nil || reason == 0 || s.wsWarmDisabled {
		return
	}
	select {
	case <-s.stopCh:
		return
	default:
	}
	if !s.workspaceFTSWarmAvailable() {
		return
	}
	s.wsWarmMu.Lock()
	select {
	case <-s.stopCh:
		s.wsWarmMu.Unlock()
		return
	default:
	}
	m := s.wsWarmMgr
	if m == nil {
		if s.stopCh == nil {
			s.wsWarmMu.Unlock()
			return
		}
		cfg := defaultWorkspaceSearchWarmConfig()
		if s.wsWarmConfig != nil {
			cfg = normalizeWorkspaceSearchWarmConfig(*s.wsWarmConfig)
		}
		m = &workspaceSearchWarmManager{
			s:      s,
			cfg:    cfg,
			hook:   s.wsWarmHook,
			stopCh: s.stopCh,
			wakeCh: make(chan struct{}, 1),
		}
		s.wsWarmMgr = m
		m.wg.Add(1)
		go m.loop()
	}
	s.wsWarmMu.Unlock()
	m.kick(reason)
}

func (m *workspaceSearchWarmManager) kick(reason wsWarmReason) {
	m.mu.Lock()
	m.pending |= reason
	m.lastKick = time.Now()
	m.mu.Unlock()
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (s *contextService) waitWorkspaceSearchWarm() {
	if s == nil {
		return
	}
	s.wsWarmMu.Lock()
	m := s.wsWarmMgr
	s.wsWarmMu.Unlock()
	if m != nil {
		m.wg.Wait()
	}
}

func (s *contextService) workspaceSearchWarmStats() (runs, oks uint64) {
	if s == nil {
		return 0, 0
	}
	s.wsWarmMu.Lock()
	m := s.wsWarmMgr
	s.wsWarmMu.Unlock()
	if m == nil {
		return 0, 0
	}
	m.mu.Lock()
	runs, oks = m.runs, m.oks
	m.mu.Unlock()
	return runs, oks
}

func (m *workspaceSearchWarmManager) run() wsWarmResult {
	s := m.s
	if s == nil {
		return wsWarmSkipped
	}
	ctrl := newWorkspaceSearchControl(time.Now().Add(m.cfg.Timeout), nil, s.stopCh)
	defer ctrl.close()
	if ctrl.check() {
		return wsWarmSkipped
	}
	return s.workspaceFTSWarmRefresh(ctrl)
}

func (m *workspaceSearchWarmManager) loop() {
	defer m.wg.Done()
	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer = nil
		}
	}
	defer stopTimer()
	for {
		m.mu.Lock()
		pending := m.pending
		if pending == 0 {
			m.mu.Unlock()
			select {
			case <-m.stopCh:
				return
			case <-m.wakeCh:
			}
			continue
		}
		now := time.Now()
		due := m.lastKick.Add(m.cfg.Debounce)
		if g := m.lastRun.Add(m.cfg.MinGap); g.After(due) {
			due = g
		}
		if m.nextAllowed.After(due) {
			due = m.nextAllowed
		}
		if !now.Before(due) {
			captured := m.pending
			m.pending = 0
			m.mu.Unlock()
			result := m.run()
			m.mu.Lock()
			m.runs++
			m.lastRun = time.Now()
			switch result {
			case wsWarmOK:
				m.oks++
				m.backoff = 0
				m.nextAllowed = time.Time{}
			case wsWarmFailed, wsWarmBusy:
				base := m.cfg.BackoffBase
				if m.backoff < base {
					m.backoff = base
				} else {
					m.backoff *= 2
					if m.backoff > m.cfg.BackoffMax {
						m.backoff = m.cfg.BackoffMax
					}
				}
				m.nextAllowed = time.Now().Add(m.backoff)
				m.pending |= captured
			}
			m.lastResult = result
			hook := m.hook
			m.mu.Unlock()
			if hook != nil {
				hook(result == wsWarmOK)
			}
			continue
		}
		wait := due.Sub(now)
		m.mu.Unlock()
		stopTimer()
		timer = time.NewTimer(wait)
		select {
		case <-m.stopCh:
			return
		case <-m.wakeCh:
			stopTimer()
		case <-timer.C:
			stopTimer()
		}
	}
}
