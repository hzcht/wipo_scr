package ui

import (
	"bytes"
	"strings"
	"testing"
)

type fakeSource struct{ snap Snapshot }

func (f fakeSource) Snapshot() Snapshot { return f.snap }

func TestConsoleDropsDebugLines(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{})

	c.Write([]byte("2026/12/03 10:11:12.123456 task \"a\" attempt 2: boom -> requeued (took 1s)\n"))
	if buf.Len() != 0 {
		t.Fatalf("a requeue line reached the console: %q", buf.String())
	}

	want := "2026/12/03 10:11:13.000000 finished: 1/2 queries collected\n"
	c.Write([]byte(want))
	if got := buf.String(); got != want {
		t.Errorf("console = %q, want the line verbatim %q", got, want)
	}
}

func TestConsoleVerboseKeepsDebugLines(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{Verbose: true})
	line := "2026/12/03 10:11:12.123456 task \"a\": page 7 (grid 7, 601-700 of 5000), 100 new rows, 700 in total\n"
	c.Write([]byte(line))
	if got := buf.String(); got != line {
		t.Errorf("verbose console = %q, want %q", got, line)
	}
}

// The dashboard must not scroll: a log line on a TUI console goes into the
// event panel of the next frame, not to the terminal.
func TestConsoleTUIKeepsEventsForTheFrame(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{Source: fakeSource{snap: Snapshot{Queries: 2, QueriesDone: 1}}})
	c.mu.Lock()
	c.tui = true
	c.mu.Unlock()

	c.Write([]byte("2026/12/03 10:11:12.123456 task \"a\": SHORT - 100 rows missing\n"))
	if buf.Len() != 0 {
		t.Fatalf("a TUI console wrote a line to the screen: %q", buf.String())
	}

	c.draw()
	out := buf.String()
	if !strings.HasPrefix(out, "\x1b[H\x1b[J") {
		t.Errorf("frame does not start with a home+clear: %q", out)
	}
	if !strings.Contains(out, "SHORT") || !strings.Contains(out, "!") {
		t.Errorf("the warning is not in the event panel:\n%s", out)
	}
	if !strings.Contains(out, "1/2") {
		t.Errorf("the snapshot is not in the frame (no 1/2):\n%s", out)
	}
}

func TestWarningsSurviveARoutineFlood(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{Source: fakeSource{snap: Snapshot{Queries: 10, QueriesDone: 5}}})
	c.mu.Lock()
	c.tui = true
	c.mu.Unlock()

	warn := "2026/12/03 10:11:12.123456 task \"x\": SHORT - 100 rows missing\n"
	c.Write([]byte(warn))
	// A real run writes ~55 routine lines a minute: a hundred of them must not
	// bury the shortfall the operator has to look at.
	for i := 0; i < 100; i++ {
		c.Write([]byte("2026/12/03 10:12:00.000000 task \"acme\": collected (proxy \"x\", took 2s)\n"))
	}
	c.draw()
	if got := buf.String(); !strings.Contains(got, "SHORT") {
		t.Errorf("the pinned warning fell out of the frame after 100 events:\n%s", got)
	}
}

func TestConsoleStartStopIsIdempotent(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{Source: fakeSource{}})
	c.Start()
	c.Start()
	c.Stop()
	c.Stop() // the deferred Stop on an early return path must not panic

	// After Stop the console is a plain stream again: that is how the final
	// summary lines reach the screen.
	c.Write([]byte("2026/12/03 10:11:13.000000 finished: 1/1 queries collected\n"))
	if !strings.Contains(buf.String(), "finished: 1/1") {
		t.Errorf("console after Stop did not print the summary: %q", buf.String())
	}
}

// A run without a source (a test, a maintenance mode) must draw nothing rather
// than panic on a nil snapshot source.
func TestConsoleWithoutASource(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{Source: nil})
	c.mu.Lock()
	c.tui = true
	c.mu.Unlock()
	c.draw()
	if buf.Len() != 0 {
		t.Errorf("console without a source wrote %q", buf.String())
	}
	c.refreshOnce()
}

func TestTUIRequestIsIgnoredOnANonTerminal(t *testing.T) {
	var buf bytes.Buffer
	c := NewConsole(&buf, Options{TUI: true})
	if c.TUI() {
		t.Error("TUI mode was enabled for a bytes.Buffer: escape codes would end up in a log file")
	}
}
