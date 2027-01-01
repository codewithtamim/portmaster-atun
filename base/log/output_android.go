//go:build android

package log

import (
	"strconv"
	"strings"
	"sync"
)

// ClearLastUnexpectedLogs clears the unexpected and the recent logs held in memory.
func ClearLastUnexpectedLogs() {
	lastUnexpectedLogsLock.Lock()
	for i := range lastUnexpectedLogs {
		lastUnexpectedLogs[i] = ""
	}
	lastUnexpectedLogsIndex = 0
	lastUnexpectedLogsLock.Unlock()

	recentLogs.clear()
}

const (
	recentLogCapacity = 300
	recentLogMaxLine  = 2048 // In bytes.
)

// logRing holds the most recent log lines.
type logRing struct {
	lock    sync.Mutex
	entries []logRingEntry
	next    int
	full    bool
	last    *logRingEntry
}

type logRingEntry struct {
	line    string
	shape   string
	repeats int // Number of similar lines that directly followed.
}

func newLogRing(capacity int) *logRing {
	return &logRing{entries: make([]logRingEntry, capacity)}
}

// add adds a line to the ring. Lines that only differ in numbers from the
// previous one are just counted, so that retries do not push out everything else.
func (r *logRing) add(line string) {
	if len(line) > recentLogMaxLine {
		line = line[:recentLogMaxLine] + " [cut]"
	}
	shape := lineShape(line)

	r.lock.Lock()
	defer r.lock.Unlock()

	if r.last != nil && r.last.shape == shape {
		r.last.repeats++
		return
	}

	r.entries[r.next] = logRingEntry{line: line, shape: shape}
	r.last = &r.entries[r.next]
	r.next++
	if r.next == len(r.entries) {
		r.next = 0
		r.full = true
	}
}

func (r *logRing) snapshot() []string {
	r.lock.Lock()
	defer r.lock.Unlock()

	ordered := r.entries[:r.next]
	if r.full {
		ordered = append(append([]logRingEntry(nil), r.entries[r.next:]...), r.entries[:r.next]...)
	}
	out := make([]string, 0, len(ordered))
	for _, entry := range ordered {
		line := entry.line
		if entry.repeats > 0 {
			line += " (and " + strconv.Itoa(entry.repeats) + " more like it)"
		}
		out = append(out, line)
	}
	return out
}

func (r *logRing) clear() {
	r.lock.Lock()
	defer r.lock.Unlock()

	for i := range r.entries {
		r.entries[i] = logRingEntry{}
	}
	r.next = 0
	r.full = false
	r.last = nil
}

// lineShape returns the line without its prefix and with all digits masked.
func lineShape(line string) string {
	if _, rest, found := strings.Cut(line, rightArrow); found {
		line = rest
	}
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '#'
		}
		return r
	}, line)
}

var recentLogs = newLogRing(recentLogCapacity)

// GetRecentLogs returns the most recent log lines, oldest first.
// They are not redacted and may contain sensitive data.
func GetRecentLogs() []string {
	return recentLogs.snapshot()
}

// severityOfLine returns the severity of a preformatted slog line or panic
// report. It defaults to InfoLevel.
func severityOfLine(text string) Severity {
	if strings.HasPrefix(text, "===== PANIC") || strings.HasPrefix(text, "===== Error Report") {
		return ErrorLevel
	}
	fields := strings.SplitN(text, " ", 4)
	if len(fields) < 3 {
		return InfoLevel
	}
	// Remove the level offset, eg. "ERR+4".
	switch level, _, _ := strings.Cut(fields[2], "+"); level {
	case "DBG":
		return DebugLevel
	case "WRN":
		return WarningLevel
	case "ERR":
		return ErrorLevel
	default:
		return InfoLevel
	}
}
