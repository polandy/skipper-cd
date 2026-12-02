package main

import (
	"net/http"
	"net/http/httptest"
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
