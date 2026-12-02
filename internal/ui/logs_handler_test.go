package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/logbuf"
)

// logFixture holds lines one minute apart starting at t0: two stacks, all four levels.
func logFixture(t0 time.Time) *logbuf.Log {
	l := logbuf.New(100)
	l.Append(t0, "DEBUG", "hash computed", map[string]string{"stack": "gitea"})
	l.Append(t0.Add(time.Minute), "INFO", "deploy complete", map[string]string{"stack": "gitea"})
	l.Append(t0.Add(2*time.Minute), "WARN", "pull slow", map[string]string{"stack": "nextcloud"})
	l.Append(t0.Add(3*time.Minute), "ERROR", "deploy failed", map[string]string{"stack": "nextcloud"})
	l.Append(t0.Add(4*time.Minute), "INFO", "run complete", nil)
	return l
}

func getLogs(t *testing.T, l *logbuf.Log, query string) (int, []logbuf.Entry) {
	t.Helper()
	rec := httptest.NewRecorder()
	LogsHandler(l).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs?"+query, nil))
	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}
	var out []logbuf.Entry
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec.Code, out
}

func msgs(es []logbuf.Entry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Msg)
	}
	return out
}

func TestLogsHandler_Filters(t *testing.T) {
	t0 := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name, query string
		want        []string
	}{
		{"all oldest first", "", []string{"hash computed", "deploy complete", "pull slow", "deploy failed", "run complete"}},
		{"stack", "stack=nextcloud", []string{"pull slow", "deploy failed"}},
		{"minimum level", "level=warn", []string{"pull slow", "deploy failed"}},
		{"level is case insensitive", "level=ERROR", []string{"deploy failed"}},
		{"since is inclusive", "since=" + t0.Add(3*time.Minute).Format(time.RFC3339), []string{"deploy failed", "run complete"}},
		{"limit keeps the newest", "limit=2", []string{"deploy failed", "run complete"}},
		{"limit above the cap is clamped", "limit=100000", []string{"hash computed", "deploy complete", "pull slow", "deploy failed", "run complete"}},
		{"combined", "stack=gitea&level=info&limit=5", []string{"deploy complete"}},
		{"no match", "stack=unknown", []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, got := getLogs(t, logFixture(t0), tc.query)
			if code != http.StatusOK {
				t.Fatalf("status %d", code)
			}
			if !slices.Equal(msgs(got), tc.want) {
				t.Errorf("got %q, want %q", msgs(got), tc.want)
			}
		})
	}
}

func TestLogsHandler_EmptyIsArray(t *testing.T) {
	rec := httptest.NewRecorder()
	LogsHandler(logbuf.New(10)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil))
	if got := rec.Body.String(); got != "[]\n" {
		t.Errorf("body %q, want []", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
}

func TestLogsHandler_RejectsBadParams(t *testing.T) {
	for _, q := range []string{"limit=0", "limit=-1", "limit=x", "level=loud", "level=info%2B2", "since=yesterday", "since=" + strconv.Itoa(1700000000)} {
		t.Run(q, func(t *testing.T) {
			rec := httptest.NewRecorder()
			LogsHandler(logbuf.New(10)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs?"+q, nil))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400", rec.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
				t.Errorf("want a v1 error body, got %q", rec.Body.String())
			}
		})
	}
}
