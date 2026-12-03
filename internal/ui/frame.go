package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Dashboard geometry. The frame is plain ASCII: a Windows console with an old
// raster font has no block glyphs, and a character count is what keeps the
// columns straight. frameWidth is the clip bound for free-form text; longer
// lines are cut rather than wrapped, so the worker and event blocks never grow
// a frame.
const (
	barWidth   = 20
	frameWidth = 100
	warnRows   = 3 // warnings are pinned: the newest three stay on screen
	eventRows  = 5 // the routine tail below them
)

// renderFrame lays out one dashboard frame. It contains no escape sequences —
// the caller owns the cursor — so a test can read it as text.
func renderFrame(s Snapshot, warns, events []event) string {
	var b strings.Builder
	fmt.Fprintf(&b, " WIPO collector | %s | %d threads | elapsed %s | %s | ETA %s\n",
		orDash(s.Mode), len(s.Workers), dur(s.Elapsed), rateText(s), etaText(s))
	b.WriteString("\n")
	writeBar(&b, "queries", s.QueriesDone, s.Queries)
	writeBar(&b, "tasks", s.TasksDone, s.Tasks)
	fmt.Fprintf(&b, " active %d | requeued %d | failed %d | short %d\n",
		s.TasksActive, s.Requeues, s.QueriesFailed, s.QueriesShort)
	b.WriteString("\n")
	fmt.Fprintf(&b, " pages %s | rows %s | blocks %d | rotations %d | proxies %d/%d usable\n",
		num(s.Pages), num(s.Rows), s.Blocks, s.Rotations, s.ProxiesUsable, s.Proxies)

	b.WriteString("\n workers\n")
	if len(s.Workers) == 0 {
		b.WriteString("  (none)\n")
	}
	for _, w := range s.Workers {
		if !w.Busy {
			fmt.Fprintf(&b, "  %2d idle\n", w.ID)
			continue
		}
		line := fmt.Sprintf("%q | attempt %d | %s | %s", w.Query, w.Attempts, orDash(w.Stage), dur(w.For))
		fmt.Fprintf(&b, "  %2d %s\n", w.ID, clip(line, frameWidth-5))
	}

	b.WriteString("\n events\n")
	if len(warns) == 0 && len(events) == 0 {
		b.WriteString("  (nothing yet)\n")
		return b.String()
	}
	for _, e := range warns {
		fmt.Fprintf(&b, "  %s ! %s\n", e.at.Format("15:04:05"), clip(e.text, frameWidth-12))
	}
	for _, e := range events {
		fmt.Fprintf(&b, "  %s   %s\n", e.at.Format("15:04:05"), clip(e.text, frameWidth-12))
	}
	return b.String()
}

// writeBar renders one labelled progress bar with its raw numbers, because the
// percentage alone hides whether the run is at 3 of 4 or 3000 of 4000.
func writeBar(b *strings.Builder, label string, done, total int) {
	fmt.Fprintf(b, " %-7s [%s] %s/%s %5.1f%%\n",
		label, bar(done, total), num(int64(done)), num(int64(total)), percent(done, total))
}

// bar is the filled/empty track. A total of zero draws an empty bar rather than
// dividing by it.
func bar(done, total int) string {
	frac := 0.0
	if total > 0 {
		frac = float64(done) / float64(total)
	}
	frac = math.Max(0, math.Min(1, frac))
	filled := int(math.Round(frac * barWidth))
	return strings.Repeat("#", filled) + strings.Repeat("-", barWidth-filled)
}

// percent is the completion percentage, clamped to what the bar can show.
func percent(done, total int) float64 {
	if total <= 0 {
		return 0
	}
	p := float64(done) / float64(total) * 100
	return math.Max(0, math.Min(100, p))
}

// rateText renders the finished-queries rate for the header.
func rateText(s Snapshot) string {
	if r := s.Rate(); r > 0 {
		return fmt.Sprintf("%.1f q/min", r/60)
	}
	return "- q/min"
}

// etaText renders the estimate, "?" while there is no rate to build one from.
func etaText(s Snapshot) string {
	if eta := s.ETA(); eta > 0 {
		return dur(eta)
	}
	return "?"
}

// progressLine is the one-line report of a run without a terminal. It is
// written straight to the console instead of through the logger: the run log
// already carries the full event stream, and a progress line there would be
// just another line nobody reads twice.
func progressLine(s Snapshot) string {
	return fmt.Sprintf("progress: %d/%d queries (%.1f%%), %d running, %s pages, %s rows, %d requeued, %d failed, ETA %s",
		s.QueriesDone, s.Queries, percent(s.QueriesDone, s.Queries), s.TasksActive,
		num(s.Pages), num(s.Rows), s.Requeues, s.QueriesFailed, etaText(s))
}

// dur renders a span for the console: seconds, minutes, hours, days — never
// more than two units, because the difference between 3h05m and 3h05m12s is
// not what a person reads off a dashboard.
func dur(d time.Duration) string {
	switch {
	case d < 0:
		return "?"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%02dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// num groups thousands: six-digit row counts are unreadable otherwise.
func num(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	out := make([]byte, 0, len(s)+len(s)/3)
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// clip cuts a field down to width runes and marks the cut, so a long query name
// cannot push the rest of the frame out of line.
func clip(s string, width int) string {
	if width <= 0 || len([]rune(s)) <= width {
		return s
	}
	r := []rune(s)
	if width <= 3 {
		return string(r[:width])
	}
	return string(r[:width-3]) + "..."
}

// orDash renders an empty field as a dash, so the frame keeps its columns.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
