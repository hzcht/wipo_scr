package main

import (
	"sync/atomic"
	"time"

	"wipos/internal/proxy"
	"wipos/internal/queue"
	"wipos/internal/ui"
)

// runStats is the live state behind the progress dashboard: the counters the
// workers bump as they collect, plus one slot per worker saying what it is
// doing right now.
//
// Everything is atomic and every method tolerates a nil receiver. The last part
// is not decoration: the tests build workers with hand-written Deps literals
// that know nothing about the display, and a crawl must never depend on a
// dashboard being there.
type runStats struct {
	start     time.Time
	queries   int
	mode      string
	collected *atomic.Int64 // finished queries, the same counter main reports at the end
	q         *queue.Queue
	pool      *proxy.Pool
	failed    *queue.Store
	short     *queue.Store

	pages     atomic.Int64
	rows      atomic.Int64
	blocks    atomic.Int64
	rotations atomic.Int64

	workers []workerSlot
}

// workerSlot is one worker's current attempt, written only by that worker's
// goroutine and read by the refresh loop.
type workerSlot struct {
	query    atomic.Value // string, the query being worked on
	stage    atomic.Value // string, the watchdog's phase name
	attempts atomic.Int64
	since    atomic.Int64 // unix nanos of the attempt start, 0 = idle
}

// newRunStats builds the counters for a run of n queries over the given queue.
func newRunStats(
	queries int,
	mode string,
	workers int,
	collected *atomic.Int64,
	q *queue.Queue,
	pool *proxy.Pool,
	failed, short *queue.Store,
) *runStats {
	s := &runStats{
		start:     time.Now(),
		queries:   queries,
		mode:      mode,
		collected: collected,
		q:         q,
		pool:      pool,
		failed:    failed,
		short:     short,
		workers:   make([]workerSlot, workers),
	}
	// atomic.Value panics on a Load before the first Store: seed the two string
	// fields a fresh worker would otherwise read as nil.
	for i := range s.workers {
		s.workers[i].query.Store("")
		s.workers[i].stage.Store("")
	}
	return s
}

// Begin records that the worker picked up a query. Idle is its counterpart and
// runs on every exit path of handle, which is why it is deferred there.
func (s *runStats) Begin(id int, query string, attempts int) {
	if s == nil || id < 0 || id >= len(s.workers) {
		return
	}
	w := &s.workers[id]
	w.query.Store(query)
	w.stage.Store("starting")
	w.attempts.Store(int64(attempts))
	w.since.Store(time.Now().UnixNano())
}

// Attempt records the current attempt number of the worker's query.
func (s *runStats) Attempt(id, n int) {
	if s == nil || id < 0 || id >= len(s.workers) {
		return
	}
	s.workers[id].attempts.Store(int64(n))
	s.workers[id].since.Store(time.Now().UnixNano())
}

// Stage records the phase the attempt is in. It runs on every watchdog beat, so
// the dashboard follows a 15k-page walk instead of showing "starting" for hours.
func (s *runStats) Stage(id int, stage string) {
	if s == nil || id < 0 || id >= len(s.workers) {
		return
	}
	s.workers[id].stage.Store(stage)
}

// Idle clears a worker's slot when it goes back to the queue.
func (s *runStats) Idle(id int) {
	if s == nil || id < 0 || id >= len(s.workers) {
		return
	}
	w := &s.workers[id]
	w.since.Store(0)
	w.stage.Store("")
	w.query.Store("")
	w.attempts.Store(0)
}

// Page records one collected page and the rows it added.
func (s *runStats) Page(rows int) {
	if s == nil {
		return
	}
	s.pages.Add(1)
	s.rows.Add(int64(rows))
}

// Block records one block-classified failure.
func (s *runStats) Block() {
	if s == nil {
		return
	}
	s.blocks.Add(1)
}

// Rotation records one move to a different proxy.
func (s *runStats) Rotation() {
	if s == nil {
		return
	}
	s.rotations.Add(1)
}

// Snapshot assembles one dashboard frame. It takes only atomics and short-held
// store/pool locks, so the refresh loop never stalls a worker.
func (s *runStats) Snapshot() ui.Snapshot {
	if s == nil {
		return ui.Snapshot{}
	}
	snap := ui.Snapshot{
		Elapsed:   time.Since(s.start),
		Queries:   s.queries,
		Pages:     s.pages.Load(),
		Rows:      s.rows.Load(),
		Blocks:    s.blocks.Load(),
		Rotations: s.rotations.Load(),
		Mode:      s.mode,
		Workers:   make([]ui.WorkerState, len(s.workers)),
	}
	if s.collected != nil {
		snap.QueriesDone = int(s.collected.Load())
	}
	if s.q != nil {
		p := s.q.Progress()
		snap.Tasks, snap.TasksDone, snap.TasksActive, snap.Requeues = p.Total, p.Done, p.Active, p.Requeued
	}
	if s.failed != nil {
		snap.QueriesFailed = s.failed.Len()
	}
	if s.short != nil {
		snap.QueriesShort = s.short.Len()
	}
	if s.pool != nil {
		snap.Proxies, snap.ProxiesUsable = s.pool.Status()
	}
	now := time.Now()
	for i := range s.workers {
		slot := &s.workers[i]
		since := slot.since.Load()
		state := ui.WorkerState{
			ID:       i,
			Attempts: int(slot.attempts.Load()),
		}
		if since > 0 {
			state.Busy = true
			state.For = now.Sub(time.Unix(0, since)).Round(time.Second)
			state.Query, _ = slot.query.Load().(string)
			state.Stage, _ = slot.stage.Load().(string)
		}
		snap.Workers[i] = state
	}
	return snap
}
