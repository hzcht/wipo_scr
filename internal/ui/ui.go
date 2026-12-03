package ui

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
)

// Snapshot is the state of a run at one frame. The crawl fills it from
// atomics, so taking one is cheap and never waits on a worker.
type Snapshot struct {
	Elapsed time.Duration

	Queries       int // tasks counted as queries, after -split-pages
	QueriesDone   int // collected (or accepted short)
	QueriesFailed int
	QueriesShort  int

	Tasks       int // tasks handed to the workers
	TasksDone   int // tasks finished, requeued ones not counted
	TasksActive int
	Requeues    int

	Pages, Rows       int64
	Blocks, Rotations int64
	Proxies           int // endpoints in the pool
	ProxiesUsable     int // endpoints usable right now

	Mode    string
	Workers []WorkerState
}

// WorkerState is one worker's current attempt. Busy is false between two tasks
// and while the worker is paused or relaunching.
type WorkerState struct {
	ID       int
	Busy     bool
	Query    string
	Stage    string
	Attempts int
	For      time.Duration // how long the current attempt has been running
}

// Rate is finished queries per hour since the run started.
func (s Snapshot) Rate() float64 {
	if s.Elapsed <= 0 || s.QueriesDone <= 0 {
		return 0
	}
	return float64(s.QueriesDone) / s.Elapsed.Hours()
}

// ETA is the time the remaining queries need at the current rate. Zero means
// unknown: nothing is finished yet, or the run is over.
func (s Snapshot) ETA() time.Duration {
	left := s.Queries - s.QueriesDone - s.QueriesFailed
	rate := s.Rate()
	if left <= 0 || rate <= 0 {
		return 0
	}
	return time.Duration(float64(left) / rate * float64(time.Hour))
}

// Source is the live state the dashboard draws.
type Source interface {
	Snapshot() Snapshot
}

// Options configures a Console.
type Options struct {
	Source  Source
	TUI     bool          // request the full-screen dashboard
	Verbose bool          // keep the debug lines on the console as well
	Refresh time.Duration // frame interval, 0 = one second
}

// Console is the run's console output. On a terminal it owns the screen and
// redraws a dashboard once a frame; otherwise it forwards the notable lines and
// prints a progress line now and then, so a redirected run still leaves a
// readable trace.
//
// It is an io.Writer because the standard logger writes into it: the log file
// stays the complete record, the console is the view.
type Console struct {
	out     io.Writer
	src     Source
	verbose bool
	refresh time.Duration

	mu     sync.Mutex
	tui    bool
	warns  []event // pinned: a shortfall stays visible long after it happened
	events []event // the routine tail: collected, no trademarks, rotations

	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
	begun bool
	wg    sync.WaitGroup
	last  time.Time // start of the last plain progress line
}

// event is one console-worthy line kept for the dashboard's event panel.
type event struct {
	at    time.Time
	level Level
	text  string
}

// progressEvery is how often a run without a terminal reports its progress.
// Short enough that a run in a log file shows life, long enough not to become
// the noise the console filter exists to remove.
const progressEvery = 30 * time.Second

// NewConsole builds the console writer. It does not touch the terminal until
// Start, so a caller can keep the plain stdout stream during startup.
func NewConsole(out io.Writer, opts Options) *Console {
	refresh := opts.Refresh
	if refresh <= 0 {
		refresh = time.Second
	}
	return &Console{
		out:     out,
		src:     opts.Source,
		verbose: opts.Verbose,
		refresh: refresh,
		tui:     opts.TUI && isTerminal(out),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		last:    time.Now(),
	}
}

// TUI reports whether the console is drawing the full-screen dashboard. It is
// false when the terminal does not take ANSI escapes or -tui was off.
func (c *Console) TUI() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tui
}

// Start enters the dashboard (when it fits) and begins the refresh loop.
func (c *Console) Start() {
	c.mu.Lock()
	if c.begun {
		c.mu.Unlock()
		return
	}
	c.begun = true
	c.mu.Unlock()

	if c.tui {
		if !c.enter() {
			c.mu.Lock()
			c.tui = false
			c.mu.Unlock()
		} else {
			c.watchInterrupt()
			c.draw()
		}
	}
	c.wg.Add(1)
	go c.loop()
}

// Stop ends the refresh loop and restores the terminal. It is idempotent, so a
// deferred call on the way out of a crash path costs nothing.
func (c *Console) Stop() {
	c.once.Do(func() {
		c.mu.Lock()
		begun := c.begun
		c.mu.Unlock()
		if begun {
			close(c.stop)
			c.wg.Wait()
		}
		c.mu.Lock()
		tui := c.tui
		c.tui = false
		c.mu.Unlock()
		if tui {
			c.leave()
		}
	})
}

// Write implements io.Writer for the standard logger. Every line reaches the
// run log through the caller's own writer; this decides what the console does
// with it.
func (c *Console) Write(p []byte) (int, error) {
	stamp, msg := Split(string(p))
	level := Classify(msg)

	c.mu.Lock()
	tui := c.tui
	if level != LevelDebug || c.verbose {
		c.pushLocked(stamp, level, msg)
	}
	c.mu.Unlock()

	if !tui && (level != LevelDebug || c.verbose) {
		if _, err := c.out.Write(p); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// pushLocked files one line: warnings in their own pinned ring so the routine
// stream cannot push a shortfall off the screen, everything else in the tail.
func (c *Console) pushLocked(stamp string, level Level, msg string) {
	at := time.Now()
	if t, err := time.Parse("2006/01/02 15:04:05.000000", stamp); err == nil {
		at = t
	}
	e := event{at: at, level: level, text: msg}
	if level == LevelWarn {
		c.warns = append(c.warns, e)
		if len(c.warns) > warnRows {
			c.warns = c.warns[len(c.warns)-warnRows:]
		}
		return
	}
	c.events = append(c.events, e)
	if len(c.events) > eventRows {
		c.events = c.events[len(c.events)-eventRows:]
	}
}

// loop refreshes the display until Stop.
func (c *Console) loop() {
	defer c.wg.Done()
	t := time.NewTicker(c.refresh)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
			c.refreshOnce()
		}
	}
}

// refreshOnce renders one frame in TUI mode or emits a plain progress line now
// and then. A run without a source (a test, a maintenance mode) draws nothing.
func (c *Console) refreshOnce() {
	if c.src == nil {
		return
	}
	if c.TUI() {
		c.draw()
		return
	}
	if time.Since(c.last) < progressEvery {
		return
	}
	c.last = time.Now()
	fmt.Fprintln(c.out, progressLine(c.src.Snapshot()))
}

// draw paints one dashboard frame in place.
func (c *Console) draw() {
	if c.src == nil {
		return
	}
	c.mu.Lock()
	warns := append([]event(nil), c.warns...)
	events := append([]event(nil), c.events...)
	c.mu.Unlock()

	var b strings.Builder
	b.WriteString("\x1b[H\x1b[J") // home, then clear to the end of the screen: a full clear flickers
	b.WriteString(renderFrame(c.src.Snapshot(), warns, events))
	fmt.Fprint(c.out, b.String())
}

// enter switches to the alternate screen and hides the cursor. It reports
// false when the terminal will not take the escapes, so the caller can fall
// back to the plain stream.
func (c *Console) enter() bool {
	f, ok := c.out.(*os.File)
	if !ok || !enableVT(f) {
		return false
	}
	if _, err := io.WriteString(c.out, "\x1b[?1049h\x1b[?25l"); err != nil {
		return false
	}
	return true
}

// leave restores the cursor and the original screen. The dashboard content goes
// with the alternate screen, so the summary lines that follow are readable.
func (c *Console) leave() {
	fmt.Fprint(c.out, "\x1b[?25h\x1b[?1049l")
}

// watchInterrupt restores the terminal on Ctrl+C. Without it the process dies
// on the alternate screen with a hidden cursor, and the window stays that way
// until the user runs `cls` or opens a new one.
func (c *Console) watchInterrupt() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	go func() {
		<-ch
		c.Stop()
		os.Exit(130)
	}()
}

// isTerminal reports whether w is a character device: a console, not a pipe or
// a redirected file.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
