package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/commitstatus"
)

func TestCommitHandler(t *testing.T) {
	full := strings.Repeat("a1", 20)
	ambiguous := &AmbiguousCommitError{Prefix: "4f1c2a9", Matches: []string{"4f1c2a9aa", "4f1c2a9bb"}}
	crowded := &AmbiguousCommitError{Prefix: "4f1c2a9", Matches: []string{"m1", "m2", "m3", "m4", "m5", "m6"}}
	for _, tc := range []struct {
		sha, asked string
		err        error
		code       int
		body       string
	}{
		{full, full, nil, http.StatusOK, `"state":"applied"`},
		{"4F1C2A9", "4f1c2a9", nil, http.StatusOK, `"state":"applied"`},
		{"4f1c2a", "", nil, http.StatusBadRequest, "7 to 64 hex characters"},
		{"main-branch", "", nil, http.StatusBadRequest, "7 to 64 hex characters"},
		{"--all-refs", "", nil, http.StatusBadRequest, "7 to 64 hex characters"},
		{"4f1c2a9", "4f1c2a9", ambiguous, http.StatusBadRequest, "(4f1c2a9aa, 4f1c2a9bb)"},
		{"4f1c2a9", "4f1c2a9", crowded, http.StatusBadRequest, "(m1, m2, m3, m4, m5); give more characters"},
		{"4f1c2a9", "4f1c2a9", errors.New("secret path"), http.StatusServiceUnavailable, "could not read the repo clone"},
	} {
		var asked string
		mux := http.NewServeMux()
		mux.Handle("GET /api/v1/commits/{sha}", CommitHandler(func(_ context.Context, sha string) (commitstatus.Status, error) {
			asked = sha
			return commitstatus.Status{State: commitstatus.Applied}, tc.err
		}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/commits/"+tc.sha, nil))
		body := rec.Body.String()
		if rec.Code != tc.code || asked != tc.asked || !strings.Contains(body, tc.body) || strings.Contains(body, "secret path") {
			t.Errorf("%s: %d %q, lookup asked %q; want %d containing %q, asked %q", tc.sha, rec.Code, body, asked, tc.code, tc.body, tc.asked)
		}
	}
}
