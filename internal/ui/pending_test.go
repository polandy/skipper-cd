package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
)

func TestPendingHandler(t *testing.T) {
	record := deploy.PendingChange{
		Kind:         deploy.PendingPaused,
		Commit:       "4f2a9c1",
		Base:         "9b1e0d3",
		Since:        time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC),
		ImageChanges: []events.ServiceImageChange{{Service: "app", Old: "app:1.0", New: "app:1.1"}},
		FileChanges:  []events.FileChange{{File: "web/docker-compose.yml", Kind: events.ChangeKindCompose}},
		Diffs:        map[string]string{"web/docker-compose.yml": "+x"},
		Commits:      []events.CommitInfo{{SHA: "4f2a9c1", Subject: "bump app"}},
		Fingerprint:  "secret-fingerprint",
		Incomplete:   true,
	}
	const full = `{"kind":"paused","commit":"4f2a9c1","base":"9b1e0d3","since":"2026-12-24T09:30:00Z",` +
		`"image_changes":[{"service":"app","old":"app:1.0","new":"app:1.1"}],` +
		`"file_changes":[{"file":"web/docker-compose.yml","kind":"compose"}],` +
		`"diffs":{"web/docker-compose.yml":"+x"},` +
		`"commits":[{"sha":"4f2a9c1","subject":"bump app","author":"","date":"0001-01-01T00:00:00Z"}]}` + "\n"
	const none = `{"error":"no pending change"}` + "\n"
	// idle is a known stack with nothing waiting, ghost an unknown one.
	records := map[string]deploy.PendingChange{"web": record}
	lookup := func(stack string) (any, bool) {
		p, ok := records[stack]
		return p, ok
	}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/stacks/{stack}/pending", PendingHandler(lookup))

	tests := []struct {
		name, method, stack string
		wantCode            int
		wantBody            string
	}{
		{"a record", http.MethodGet, "web", http.StatusOK, full},
		{"no record", http.MethodGet, "idle", http.StatusNotFound, none},
		{"unknown stack", http.MethodGet, "ghost", http.StatusNotFound, none},
		{"post", http.MethodPost, "web", http.StatusMethodNotAllowed, `{"error":"method not allowed"}` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(tt.method, "/api/v1/stacks/"+tt.stack+"/pending", nil))
			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := rec.Body.String(); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
		})
	}
}
