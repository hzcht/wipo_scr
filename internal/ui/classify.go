// Package ui is the console side of a run: a live progress dashboard on a
// terminal and a filtered plain stream everywhere else.
//
// The crawl is long and chatty. logs/run.log keeps every line — every attempt,
// every page, every proxy probe — because that is what a post-mortem reads.
// The console is for the person watching, so it shows progress, the lines that
// change what the run is doing, and nothing else; see Classify.
//
// The package draws with plain ASCII and ANSI escapes only: no external
// dependency, and nothing a Windows conhost without free fonts cannot show.
package ui

import "strings"

// Level is how the console treats one log line.
type Level int

const (
	// LevelDebug is the per-attempt, per-page and per-endpoint chatter. The run
	// log keeps it; the console only shows it with -verbose.
	LevelDebug Level = iota
	// LevelEvent is a line worth reading while the run is live: a query
	// collected, a walk resumed, a profile relaunched.
	LevelEvent
	// LevelWarn is an event that wants a human afterwards: a shortfall, a
	// failed listing, a block streak, a worker that dropped its task.
	LevelWarn
)

// Split separates the standard logger's "2006/01/02 15:04:05.000000" prefix from
// one log line. A line without the prefix comes back whole with an empty stamp,
// so a caller that formats its own output is not misread.
func Split(line string) (stamp, msg string) {
	line = strings.TrimRight(line, "\r\n")
	const stampLen = len("2006/01/02 15:04:05.000000 ")
	if len(line) >= stampLen &&
		line[4] == '/' && line[7] == '/' && line[10] == ' ' &&
		line[13] == ':' && line[16] == ':' && line[19] == '.' {
		return line[:stampLen-1], line[stampLen:]
	}
	return "", line
}

// Classify grades a log message for the console.
//
// The rules are textual on purpose. The messages belong to this project, the
// log stays a plain line stream, and adding a severity prefix to ~150 call
// sites would buy the same result for a much larger diff. A rule that stops
// matching after a wording change only costs a line on the console; the run log
// is unaffected either way.
func Classify(msg string) Level {
	for _, frag := range warnFragments {
		if strings.Contains(msg, frag) {
			return LevelWarn
		}
	}
	for _, prefix := range debugPrefixes {
		if strings.HasPrefix(msg, prefix) {
			return LevelDebug
		}
	}
	for _, frag := range debugFragments {
		if strings.Contains(msg, frag) {
			return LevelDebug
		}
	}
	return LevelEvent
}

// debugPrefixes are whole families of lines the console drops: the one-off
// output migration, one line per probed proxy, and the chromium housekeeping
// that the sweep already reports in aggregate.
var debugPrefixes = []string{
	"migration: ",
	"proxy precheck ",
	"browser: ",
}

// debugFragments are the per-attempt, per-page and per-worker lines that a long
// run repeats until they bury everything else.
var debugFragments = []string{
	" -> requeued",                 // every retry: the attempt count is on the dash
	" new rows, ",                  // per collected page
	"home loaded in ",              // per query, browser mode
	"browser ready (proxy=",        // per launch
	"closing browser (stage",       // per rotation
	"browser closed in ",           // per rotation
	"proxy switch failed: ",        // per rotation
	" falling back to the browser", // replay → browser fallback
}

// warnFragments are the events the dashboard flags with a '!' and a human
// should look at in the run log afterwards.
var warnFragments = []string{
	"SHORT",
	"max attempts",
	"no live workers",
	"nothing survived",
	"block pages in a row",
	"failed-listed",
}
