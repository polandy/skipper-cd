package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPeerLogsHandler_RefusesStreamsBeyondTheCap(t *testing.T) {
	arrived := make(chan struct{}, maxPeerLogStreams)
	release := make(chan struct{})
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		arrived <- struct{}{}
		<-release
	}))
	defer peer.Close()
	defer close(release)

	proxy := httptest.NewServer(peerLogsHandler(func(string, string) (string, bool) { return peer.URL, true }))
	defer proxy.Close()

	for i := 0; i < maxPeerLogStreams; i++ {
		resp, err := http.Get(proxy.URL)
		if err != nil {
			t.Fatalf("stream %d: %v", i, err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stream %d: status %d, want 200", i, resp.StatusCode)
		}
		<-arrived // the slot is held once the upstream is connected
	}

	resp, err := http.Get(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("stream over the cap: status %d, want 429", resp.StatusCode)
	}
}

func TestPeerProxies_RefuseRedirects(t *testing.T) {
	var followed atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		followed.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer elsewhere.Close()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusFound)
	}))
	defer peer.Close()

	mux := http.NewServeMux()
	mux.Handle("GET /diffs/{name}/{id}", peerDiffsHandler(func(string, int64) (string, bool) { return peer.URL, true }))
	mux.Handle("GET /logs/{name}/{stack}", peerLogsHandler(func(string, string) (string, bool) { return peer.URL, true }))

	for _, path := range []string{"/diffs/b/1", "/logs/b/web"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadGateway {
			t.Errorf("%s: status %d, want 502", path, rec.Code)
		}
	}
	if n := followed.Load(); n != 0 {
		t.Errorf("the redirect target was called %d times, want 0", n)
	}
}
