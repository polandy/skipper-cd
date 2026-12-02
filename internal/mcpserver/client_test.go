package mcpserver

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// streamServer serves n SSE events and then, when abort, drops the connection instead of ending the stream.
func streamServer(t *testing.T, n int, abort bool) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range n {
			_, _ = fmt.Fprintf(w, "data: line %d\n\n", i)
		}
		w.(http.Flusher).Flush()
		if abort {
			panic(http.ErrAbortHandler)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTailEvents_BrokenStreamKeepsTheLinesRead(t *testing.T) {
	got, cut, err := streamServer(t, 3, true).tailEvents(t.Context(), pathContainerLogs+"x", nil, 2, 100)
	if err != nil || !cut {
		t.Fatalf("cut=%v err=%v, want the lines read so far marked cut", cut, err)
	}
	if want := []string{"line 1", "line 2"}; !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestTailEvents_CompleteStreamIsNotCut(t *testing.T) {
	got, cut, err := streamServer(t, 3, false).tailEvents(t.Context(), pathContainerLogs+"x", nil, 5, 100)
	if err != nil || cut || len(got) != 3 {
		t.Errorf("events=%q cut=%v err=%v", got, cut, err)
	}
}

func TestTailEvents_BrokenStreamWithoutLinesIsAnError(t *testing.T) {
	if _, _, err := streamServer(t, 0, true).tailEvents(t.Context(), pathContainerLogs+"x", nil, 5, 100); err == nil {
		t.Error("a stream that broke before any line must fail")
	}
}
