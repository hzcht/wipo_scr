package ui

import (
	"strings"
	"testing"
	"time"
)

func TestRenderFrameShowsTheWholeRun(t *testing.T) {
	s := Snapshot{
		Elapsed:       90 * time.Minute,
		Queries:       100,
		QueriesDone:   40,
		QueriesFailed: 2,
		QueriesShort:  1,
		Tasks:         200,
		TasksDone:     80,
		TasksActive:   3,
		Requeues:      9,
		Pages:         41233,
		Rows:          6812004,
		Blocks:        88,
		Rotations:     317,
		Proxies:       187,
		ProxiesUsable: 12,
		Mode:          "replay",
		Workers: []WorkerState{
			{ID: 0, Busy: true, Query: "acme corp", Stage: "collect page 7", Attempts: 2, For: 64 * time.Second},
			{ID: 1},
		},
	}
	events := []event{{
		at:    time.Date(2026, 12, 3, 10, 11, 12, 0, time.Local),
		level: LevelWarn,
		text:  `task "acme": SHORT - the position line promised 5000 rows`,
	}}

	frame := renderFrame(s, events, nil)
	for _, want := range []string{
		"WIPO collector | replay | 2 threads",
		"40/100",
		"40.0%",
		"80/200",
		"active 3 | requeued 9 | failed 2 | short 1",
		"pages 41,233",
		"rows 6,812,004",
		"proxies 12/187 usable",
		`"acme corp" | attempt 2 | collect page 7 | 1m04s`,
		" 1 idle",
		"10:11:12 ! ",
		"SHORT",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame is missing %q:\n%s", want, frame)
		}
	}
}

func TestRenderFrameWithNothingCollectedYet(t *testing.T) {
	// A fresh run: no rate, no ETA, no workers busy, no events. Nothing may
	// divide by zero or print NaN.
	frame := renderFrame(Snapshot{Queries: 6000, Tasks: 24000}, nil, nil)
	if strings.Contains(frame, "NaN") || strings.Contains(frame, "Inf") {
		t.Errorf("frame has a non-number in it:\n%s", frame)
	}
	for _, want := range []string{"0/6,000", "- q/min", "ETA ?", "(nothing yet)"} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame is missing %q:\n%s", want, frame)
		}
	}
}

func TestBarClampsToTheTrack(t *testing.T) {
	tests := []struct {
		done, total int
		want        string
	}{
		{0, 0, strings.Repeat("-", barWidth)},
		{0, 10, strings.Repeat("-", barWidth)},
		{5, 5, strings.Repeat("#", barWidth)},
		{10, 5, strings.Repeat("#", barWidth)}, // more done than asked is still a full bar
	}
	for _, tt := range tests {
		if got := bar(tt.done, tt.total); got != tt.want {
			t.Errorf("bar(%d, %d) = %q, want %q", tt.done, tt.total, got, tt.want)
		}
	}
}

func TestETAFromTheMeasuredRate(t *testing.T) {
	s := Snapshot{Elapsed: time.Hour, Queries: 10, QueriesDone: 4, QueriesFailed: 1}
	if got, want := s.Rate(), 4.0; got != want {
		t.Fatalf("Rate = %g, want %g queries per hour", got, want)
	}
	// 5 queries left at 4/h = 1h15m.
	if got, want := s.ETA(), 75*time.Minute; got != want {
		t.Errorf("ETA = %s, want %s", got, want)
	}
	if got := (Snapshot{Queries: 10}).ETA(); got != 0 {
		t.Errorf("ETA without a rate = %s, want 0 (unknown)", got)
	}
}

func TestDurationFormatting(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "?"},
		{0, "0s"},
		{5 * time.Second, "5s"},
		{90 * time.Second, "1m30s"},
		{90 * time.Minute, "1h30m"},
		{50 * time.Hour, "2d02h"},
	}
	for _, tt := range tests {
		if got := dur(tt.d); got != tt.want {
			t.Errorf("dur(%s) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestNumberGrouping(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{6812004, "6,812,004"},
		{-1234567, "-1,234,567"},
	}
	for _, tt := range tests {
		if got := num(tt.n); got != tt.want {
			t.Errorf("num(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestProgressLine(t *testing.T) {
	s := Snapshot{
		Elapsed: time.Hour, Queries: 10, QueriesDone: 4, QueriesFailed: 1,
		TasksActive: 3, Pages: 1200, Rows: 34000, Requeues: 7,
	}
	got := progressLine(s)
	want := "progress: 4/10 queries (40.0%), 3 running, 1,200 pages, 34,000 rows, 7 requeued, 1 failed, ETA 1h15m"
	if got != want {
		t.Errorf("progressLine =\n%s\nwant\n%s", got, want)
	}
}

func TestClipKeepsTheFrameWidth(t *testing.T) {
	if got := clip("short", 20); got != "short" {
		t.Errorf("clip of a short string changed it to %q", got)
	}
	got := clip(strings.Repeat("x", 30), 10)
	if len(got) != 10 || !strings.HasSuffix(got, "...") {
		t.Errorf("clip(30 x's, 10) = %q, want 10 chars ending in ...", got)
	}
}
