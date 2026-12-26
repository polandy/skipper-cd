package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/updatenotes"
)

const tickPath = "/api/update-notes/db/pg/steps/a"

type tickServer struct {
	notes     *updateNotes
	mux       *http.ServeMux
	published int
}

// newTickServer serves the routes of a store holding one record with the step "a", in dir.
func newTickServer(t *testing.T, dir string) *tickServer {
	t.Helper()
	s := &tickServer{notes: testUpdateNotes(t, nil), mux: http.NewServeMux()}
	s.notes.store = updatenotes.OpenStore(filepath.Join(dir, "update-notes.yaml"))
	s.notes.startReader(context.Background(), &bgLoops{}, func() { s.published++ })
	// A write failure still leaves the record in memory, which is all the failure case needs.
	_ = s.notes.store.Put(updatenotes.Record{Stack: "db", Service: "pg", Steps: []updatenotes.Step{{ID: "a"}}})
	registerUpdateNotesRoute(s.mux, s.notes)
	return s
}

func (s *tickServer) post(path, body string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res := httptest.NewRecorder()
	s.mux.ServeHTTP(res, req)
	return res
}

func (s *tickServer) done() []string {
	rec, _ := s.notes.store.Get("db", "pg")
	return rec.Done
}

func (s *tickServer) wantRefused(t *testing.T, res *httptest.ResponseRecorder, code int, body string) {
	t.Helper()
	if res.Code != code || res.Body.String() != body+"\n" {
		t.Errorf("answer = %d %q, want %d %q", res.Code, res.Body.String(), code, body)
	}
	if s.published != 0 || len(s.done()) != 0 {
		t.Errorf("published = %d, done = %v, want nothing changed", s.published, s.done())
	}
}

func TestTick_SavesAnswers204AndPublishes(t *testing.T) {
	s := newTickServer(t, t.TempDir())

	res := s.post(tickPath, `{"done": true}`, "Sec-Fetch-Site", "same-origin")

	if res.Code != http.StatusNoContent || !slices.Equal(s.done(), []string{"a"}) || s.published != 1 {
		t.Fatalf("status = %d, done = %v, published = %d", res.Code, s.done(), s.published)
	}
	if got := s.notes.summary().Stacks["db"]["pg"].Done; got != 1 {
		t.Errorf("summary done = %d, want 1", got)
	}
	res = s.post(tickPath, `{"done": false}`)
	if res.Code != http.StatusNoContent || len(s.done()) != 0 || s.published != 2 {
		t.Errorf("untick: status = %d, done = %v, published = %d", res.Code, s.done(), s.published)
	}
}

func TestTick_UnknownStepIs404(t *testing.T) {
	s := newTickServer(t, t.TempDir())

	res := s.post("/api/update-notes/db/pg/steps/zz", `{"done": true}`)

	s.wantRefused(t, res, http.StatusNotFound, `{"error":"no such step"}`)
}

func TestTick_UnknownRecordIs404(t *testing.T) {
	s := newTickServer(t, t.TempDir())

	res := s.post("/api/update-notes/db/nope/steps/a", `{"done": true}`)

	s.wantRefused(t, res, http.StatusNotFound, `{"error":"no update record for db/nope"}`)
}

func TestTick_BadBodyIs400(t *testing.T) {
	for _, body := range []string{
		"", "null", "{}", `{"done": "yes"}`, `{"done": null}`, `{"done": true, "x": 1}`,
		`{"done": true} {}`, `{"done": true}` + strings.Repeat(" ", 64),
	} {
		t.Run(body, func(t *testing.T) {
			s := newTickServer(t, t.TempDir())

			s.wantRefused(t, s.post(tickPath, body), http.StatusBadRequest, `{"error":"body must be {\"done\": true|false}"}`)
		})
	}
}

func TestTick_WriteFailureIs500(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTickServer(t, file)

	res := s.post(tickPath, `{"done": true}`)

	s.wantRefused(t, res, http.StatusInternalServerError, `{"error":"the tick could not be saved"}`)
}

func TestTick_CrossOriginIsRefused(t *testing.T) {
	s := newTickServer(t, t.TempDir())

	res := s.post(tickPath, `{"done": true}`, "Sec-Fetch-Site", "cross-site")

	s.wantRefused(t, res, http.StatusForbidden, "cross-site request rejected")
}
