package webhook

import (
	"sync"
	"time"
)

const (
	rejectLogBurst  = 5
	rejectLogWindow = time.Minute
)

// logThrottle admits at most burst log lines per fixed window; the rest are counted, not logged.
type logThrottle struct {
	mu         sync.Mutex
	now        func() time.Time
	burst      int
	window     time.Duration
	windowEnd  time.Time
	admitted   int
	suppressed int
}

func newLogThrottle(now func() time.Time, burst int, window time.Duration) *logThrottle {
	return &logThrottle{now: now, burst: burst, window: window}
}

// allow reports whether to log now, plus how many lines the previous window suppressed.
func (t *logThrottle) allow() (ok bool, suppressedBefore int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now := t.now(); !now.Before(t.windowEnd) {
		suppressedBefore = t.suppressed
		t.windowEnd, t.admitted, t.suppressed = now.Add(t.window), 0, 0
	}
	if t.admitted >= t.burst {
		t.suppressed++
		return false, 0
	}
	t.admitted++
	return true, suppressedBefore
}
