//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// deployEvt is the subset of a `deploy` SSE payload the tests assert on.
type deployEvt struct {
	ID     int64  `json:"id"`
	Stack  string `json:"stack"`
	Status string `json:"status"`
	Error  string `json:"error"`
	// Run, Head and SupersedesID tie an event to its push.
	Run          int64  `json:"run"`
	Head         string `json:"head"`
	SupersedesID int64  `json:"supersedes_id"`
}

// last returns the newest event received for the stack and status.
func (es *eventStream) last(stack, status string) deployEvt {
	es.t.Helper()
	es.mu.Lock()
	defer es.mu.Unlock()
	for i := len(es.deploys) - 1; i >= 0; i-- {
		if e := es.deploys[i]; e.Stack == stack && e.Status == status {
			return e
		}
	}
	es.t.Fatalf("no %s/%s event", stack, status)
	return deployEvt{}
}

// eventStream accumulates the `deploy` events (replayed and live) from /api/events.
type eventStream struct {
	t       *testing.T
	mu      sync.Mutex
	deploys []deployEvt
}

// openEvents subscribes in the background. `skipped` events are live-only, so open
// before the triggering run and gate on awaitStreamReady.
func (s *skipper) openEvents() *eventStream {
	s.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/api/events", nil)
	if err != nil {
		cancel()
		s.t.Fatalf("build events request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		s.t.Fatalf("open events stream: %v", err)
	}
	es := &eventStream{t: s.t}
	go es.read(resp)
	s.t.Cleanup(func() {
		cancel()
		resp.Body.Close()
	})
	return es
}

func (es *eventStream) read(resp *http.Response) {
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)

	var event, data string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "":
			if event == "deploy" && data != "" {
				var e deployEvt
				if json.Unmarshal([]byte(data), &e) == nil {
					es.mu.Lock()
					es.deploys = append(es.deploys, e)
					es.mu.Unlock()
				}
			}
			event, data = "", ""
		}
	}
}

func (es *eventStream) has(stack, status string) bool {
	return es.count(stack, status) > 0
}

func (es *eventStream) count(stack, status string) int {
	es.mu.Lock()
	defer es.mu.Unlock()
	n := 0
	for _, e := range es.deploys {
		if e.Stack == stack && e.Status == status {
			n++
		}
	}
	return n
}

func (es *eventStream) errors(stack, status string) []string {
	es.mu.Lock()
	defer es.mu.Unlock()
	var out []string
	for _, e := range es.deploys {
		if e.Stack == stack && e.Status == status {
			out = append(out, e.Error)
		}
	}
	return out
}

func (es *eventStream) waitEvent(stack, status string) {
	es.t.Helper()
	es.waitEventCount(stack, status, 1)
}

// waitEventCount waits for at least n events, e.g. a second success after the startup one.
func (es *eventStream) waitEventCount(stack, status string, n int) {
	es.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if es.count(stack, status) >= n {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	es.t.Fatalf("timed out waiting for %d %s/%s events", n, stack, status)
}

// awaitStreamReady waits for the replayed startup `success`: history replay is done and the
// subscription is live, so a later live event (e.g. `skipped`) cannot be missed.
func (es *eventStream) awaitStreamReady(stack string) {
	es.t.Helper()
	es.waitEvent(stack, "success")
}
