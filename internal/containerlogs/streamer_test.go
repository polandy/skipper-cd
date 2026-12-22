package containerlogs

import (
	"context"
	"os/exec"
	"slices"
	"sync"
	"testing"
	"time"
)

// Real child processes: faking exec at this boundary would test nothing.

func TestExecStreamer_ScansLines(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	var mu sync.Mutex
	var got []string
	err := ExecStreamer{}.Stream(context.Background(), "", nil, "sh",
		[]string{"-c", "printf 'a\\nb\\nc\\n'"},
		func(l string) { mu.Lock(); got = append(got, l); mu.Unlock() })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Errorf("lines = %v, want [a b c]", got)
	}
}

func TestExecStreamer_MergesStderr(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	err := ExecStreamer{}.Stream(context.Background(), "", nil, "sh",
		[]string{"-c", "printf 'out\\n'; printf 'err\\n' 1>&2"},
		func(l string) { mu.Lock(); seen[l] = true; mu.Unlock() })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if !seen["out"] || !seen["err"] {
		t.Errorf("want both stdout and stderr lines, got %v", seen)
	}
}

func TestExecStreamer_ContextCancelStops(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ExecStreamer{}.Stream(ctx, "", nil, "sh",
			[]string{"-c", "sleep 30"}, func(string) {})
	}()
	cancel()
	select {
	case err := <-done:
		_ = err
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not stop promptly after context cancel")
	}
}

// A broken .env makes `compose logs` fail with the faulty line on stderr; see ADR-0070.
func TestExecStreamer_WithholdsAnEnvFilesContent(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh not available: %v", err)
	}
	var got []string
	script := `echo 'failed to read /srv/.env: line 1: unterminated quoted value "Zx9-invented' >&2; echo Zx9-continued >&2`

	err := ExecStreamer{}.Stream(context.Background(), "", nil, "sh", []string{"-c", script}, func(s string) { got = append(got, s) })

	if err != nil {
		t.Fatal(err)
	}
	want := []string{"failed to read /srv/.env: line 1: unterminated quoted value"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}
