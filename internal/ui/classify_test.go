package ui

import "testing"

func TestSplitSeparatesTheLoggerStamp(t *testing.T) {
	stamp, msg := Split("2026/12/03 10:11:12.123456 task \"acme\": collected\n")
	if stamp != "2026/12/03 10:11:12.123456" {
		t.Errorf("stamp = %q, want the timestamp without the trailing space", stamp)
	}
	if msg != "task \"acme\": collected" {
		t.Errorf("msg = %q, want the message alone", msg)
	}
}

func TestSplitLeavesAnUnstampedLineWhole(t *testing.T) {
	for _, line := range []string{"no stamp at all", "progress: 1/2 queries", "2026/12/03 not a stamp"} {
		stamp, msg := Split(line)
		if stamp != "" || msg != line {
			t.Errorf("Split(%q) = (%q, %q), want (\"\", the line)", line, stamp, msg)
		}
	}
}

// Classify is what keeps a ten-hour crawl from printing a page of retry lines a
// minute. The table is the contract: these exact shapes come from the current
// call sites, so a rewording that silently stops matching shows up here.
func TestClassify(t *testing.T) {
	tests := []struct {
		msg  string
		want Level
	}{
		// One line per attempt — noise.
		{`task "acme" attempt 3: context deadline exceeded -> requeued (took 12.3s)`, LevelDebug},
		{`task "acme" attempt 2: blocked -> requeued (block streak 1, took 4s)`, LevelDebug},
		// One line per collected page — noise, the dashboard counts them.
		{`task "acme": page 7 (grid 7, 601-700 of 5000), 100 new rows, 700 in total`, LevelDebug},
		// One line per probed proxy — the aggregate below it is the useful one.
		{`proxy precheck http://10.0.0.1:8080: FAIL after 12s: dial tcp: connectex refused`, LevelDebug},
		{`proxy precheck http://10.0.0.1:8080: ok in 240ms`, LevelDebug},
		// Chromium housekeeping.
		{`browser: force-killing 3 process(es) for profiles/worker-0`, LevelDebug},
		{`browser: taskkill 1234: ok`, LevelDebug},
		// Per worker lifecycle.
		{`worker 0: browser ready (proxy="http://10.0.0.1:8080" headless=false)`, LevelDebug},
		{`worker 0: closing browser (stage "collect page 7", stalled for 0s)`, LevelDebug},
		// One-off migration.
		{`migration: moved results.txt -> results/results.txt`, LevelDebug},
		// Replay → browser fallback.
		{`task "acme" attempt 1: response is not JSON - falling back to the browser`, LevelDebug},

		// Worth reading live.
		{`task "acme": starting at page 12 (range 12..last, 1000 rows known, 12)`, LevelEvent},
		{`finished: 3/4 queries collected`, LevelEvent},
		{`proxy precheck: 17 of 200 endpoints dropped (dead port, refused tunnel)`, LevelEvent},
		{`input task.txt: 412 queries to collect (failed.lst entries are retried)`, LevelEvent},

		// Worth a human afterwards.
		{`task "acme": SHORT - the position line promised 5000 rows, 4900 were written (missing 100) - counted, NOT marked collected`, LevelWarn},
		{`task "acme": max attempts (18) reached, failed-listed`, LevelWarn},
		{`task "acme": dropped, no live workers left`, LevelWarn},
		{`proxy precheck: nothing survived - running WITHOUT proxies (direct)`, LevelWarn},
		{`worker 0: 3 block pages in a row (task "acme"), dropping the session and the proxy`, LevelWarn},
	}
	for _, tt := range tests {
		if got := Classify(tt.msg); got != tt.want {
			t.Errorf("Classify(%q) = %v, want %v", tt.msg, got, tt.want)
		}
	}
}
