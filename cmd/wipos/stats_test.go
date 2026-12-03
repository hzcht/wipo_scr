package main

import (
	"path/filepath"
	"sync/atomic"
	"testing"

	"wipos/internal/proxy"
	"wipos/internal/queue"
)

// TestRunStatsSnapshot is the contract between the crawl and the dashboard: the
// counters the workers bump, the queue's own accounting, and the stores main
// already keeps must add up to one coherent frame.
func TestRunStatsSnapshot(t *testing.T) {
	dir := t.TempDir()
	failed, err := queue.LoadStore(filepath.Join(dir, "failed.lst"))
	if err != nil {
		t.Fatalf("LoadStore(failed): %v", err)
	}
	short, err := queue.LoadStore(filepath.Join(dir, "short.lst"))
	if err != nil {
		t.Fatalf("LoadStore(short): %v", err)
	}
	failed.Append("beta")
	short.Append("gamma")

	q := queue.NewQueue([]queue.Task{{Name: "a"}, {Name: "b"}, {Name: "c"}}, 2, 0)
	if _, ok := q.Get(); !ok {
		t.Fatal("the queue handed out no task")
	}
	collected := &atomic.Int64{}
	collected.Add(1)

	p := proxy.New([]string{"http://127.0.0.1:1", "http://127.0.0.1:2"}, proxy.DefaultOptions())
	p.CoolDown("http://127.0.0.1:1")

	s := newRunStats(3, "replay", 2, collected, q, p, failed, short)
	s.Begin(0, "alpha", 0)
	s.Attempt(0, 2)
	s.Stage(0, "collect page 7")
	s.Page(100)
	s.Page(80)
	s.Block()
	s.Rotation()

	snap := s.Snapshot()
	if snap.Queries != 3 || snap.QueriesDone != 1 || snap.QueriesFailed != 1 || snap.QueriesShort != 1 {
		t.Errorf("queries = %d done, %d failed, %d short of %d; want 1, 1, 1 of 3",
			snap.QueriesDone, snap.QueriesFailed, snap.QueriesShort, snap.Queries)
	}
	if snap.Tasks != 3 || snap.TasksActive != 1 || snap.TasksDone != 0 || snap.Requeues != 0 {
		t.Errorf("tasks = total %d, active %d, done %d, requeued %d; want 3, 1, 0, 0",
			snap.Tasks, snap.TasksActive, snap.TasksDone, snap.Requeues)
	}
	if snap.Pages != 2 || snap.Rows != 180 {
		t.Errorf("pages/rows = %d/%d, want 2/180", snap.Pages, snap.Rows)
	}
	if snap.Blocks != 1 || snap.Rotations != 1 {
		t.Errorf("blocks/rotations = %d/%d, want 1/1", snap.Blocks, snap.Rotations)
	}
	if snap.Proxies != 2 || snap.ProxiesUsable != 1 {
		t.Errorf("proxies = %d/%d usable, want 1 of 2 (one is cooling down)", snap.ProxiesUsable, snap.Proxies)
	}
	if len(snap.Workers) != 2 {
		t.Fatalf("workers = %d, want one slot per thread (2)", len(snap.Workers))
	}
	if w := snap.Workers[0]; !w.Busy || w.Query != "alpha" || w.Stage != "collect page 7" || w.Attempts != 2 {
		t.Errorf("worker 0 = %+v, want alpha on attempt 2 at collect page 7", w)
	}
	if w := snap.Workers[1]; w.Busy {
		t.Errorf("worker 1 = %+v, want idle", w)
	}

	// Idle must clear the slot, or a finished worker keeps its last query on
	// the dashboard for the rest of the run.
	s.Idle(0)
	if w := s.Snapshot().Workers[0]; w.Busy || w.Query != "" || w.Stage != "" {
		t.Errorf("worker 0 after Idle = %+v, want an empty idle slot", w)
	}
}

// The tests build workers with hand-written Deps literals that carry no stats.
// A nil runStats must absorb the calls instead of taking the crawl down.
func TestRunStatsNilIsQuiet(t *testing.T) {
	var s *runStats
	s.Begin(0, "x", 0)
	s.Attempt(0, 1)
	s.Stage(0, "x")
	s.Page(1)
	s.Block()
	s.Rotation()
	s.Idle(0)
	if snap := s.Snapshot(); snap.Queries != 0 || snap.Workers != nil {
		t.Errorf("nil stats snapshot = %+v, want the zero value", snap)
	}

	// Out-of-range worker ids are ignored too: a worker count that changes
	// between the console and the pool must not panic the refresh loop.
	s2 := newRunStats(1, "replay", 1, &atomic.Int64{}, queue.NewQueue(nil, 1, 0), nil, nil, nil)
	s2.Begin(5, "x", 0)
	s2.Stage(-1, "x")
	s2.Idle(9)
}
