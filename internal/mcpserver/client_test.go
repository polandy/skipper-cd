package mcpserver

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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
	if _, _, err := streamServer(t, 0, true).tailEvents(t.Context(), pathContainerLogs+"x", nil, 5, 100); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("err = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestTailEvents_HalfLineAtTheBreakIsDropped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "data: whole\n\ndata: hal")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	got, cut, err := c.tailEvents(t.Context(), pathContainerLogs+"x", nil, 5, 100)
	if err != nil || !cut || !slices.Equal(got, []string{"whole"}) {
		t.Errorf("events=%q cut=%v err=%v, want only the whole line", got, cut, err)
	}
}

func TestTailEvents_LongLineIsCutAndTheNextStillRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "data: %s\r\n\ndata: next\n\n", strings.Repeat("x", 10000))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	got, cut, err := c.tailEvents(t.Context(), pathContainerLogs+"x", nil, 5, 100)
	if err != nil || cut || len(got) != 2 || got[0] != strings.Repeat("x", 94) || got[1] != "next" {
		t.Errorf("events=%.60q cut=%v err=%v", got, cut, err)
	}
}
