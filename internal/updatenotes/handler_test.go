package updatenotes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func getRecord(t *testing.T, store *Store, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/update-notes/{stack}/{service}", Handler(store))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandler_ServesTheRecordAsJSON(t *testing.T) {
	store := OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))
	if err := store.Put(Record{Stack: "db", Service: "postgres", Target: "17.0", State: StateTodo}); err != nil {
		t.Fatal(err)
	}

	res := getRecord(t, store, "/api/v1/update-notes/db/postgres")

	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, type = %q", res.Code, res.Header().Get("Content-Type"))
	}
	var got Record
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Stack != "db" || got.Service != "postgres" || got.Target != "17.0" || got.State != StateTodo {
		t.Errorf("record = %+v", got)
	}
}

func TestHandler_UnknownServiceIs404(t *testing.T) {
	store := OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))

	res := getRecord(t, store, "/api/v1/update-notes/db/nope")

	const want = `{"error":"no update record for db/nope"}` + "\n"
	if res.Code != http.StatusNotFound || res.Body.String() != want || res.Header().Get("Content-Type") != "application/json" {
		t.Errorf("status = %d, type = %q, body = %q, want 404 %q", res.Code, res.Header().Get("Content-Type"), res.Body.String(), want)
	}
}
