package containerlogs

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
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

// A line over the limit comes in pieces; the lines after it still arrive and the child is not left blocked on a full pipe.
func TestExecStreamer_SplitsALineOverTheLimitAndGoesOn(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh not available: %v", err)
	}
	for _, tc := range []struct {
		name  string
		size  int
		redir string
		want  []int // length of each piece
	}{
		{"at the limit", maxLogLine, "", []int{maxLogLine}},
		{"over the limit", maxLogLine + 1, "", []int{maxLogLine, 1}},
		{"several times the limit", 3*maxLogLine + 7, "", []int{maxLogLine, maxLogLine, maxLogLine, 7}},
		{"on stderr", 2*maxLogLine + 7, " >&2", []int{maxLogLine, maxLogLine, 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Only bounds a frozen stream; a passing run never depends on it.
			ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
			defer cancel()
			var got []string
			script := fmt.Sprintf(`{ echo before; head -c %d /dev/zero | tr '\0' x; printf '\n\nafter'; }%s`, tc.size, tc.redir)

			err := ExecStreamer{}.Stream(ctx, "", nil, "sh", []string{"-c", script}, func(s string) { got = append(got, s) })

			if err != nil {
				t.Fatalf("Stream: %v", err)
			}
			want := []string{"before"}
			for _, n := range tc.want {
				want = append(want, strings.Repeat("x", n))
			}
			want = append(want, "", "after")
			if !slices.Equal(got, want) {
				lengths := make([]int, len(got))
				for i, l := range got {
					lengths[i] = len(l)
				}
				t.Errorf("got %d lines of lengths %v, want before, pieces of %v, an empty line, after", len(got), lengths, tc.want)
			}
		})
	}
}

// The rest of an over-long env-file error is file content like its next line.
func TestExecStreamer_WithholdsThePiecesOfAnOverlongEnvFileError(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh not available: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	var got []string
	script := fmt.Sprintf(`{ printf 'failed to read /srv/.env: line 1: unterminated quoted value "'; head -c %d /dev/zero | tr '\0' x; echo; echo Zx9-continued; } >&2`, 2*maxLogLine)

	err := ExecStreamer{}.Stream(ctx, "", nil, "sh", []string{"-c", script}, func(s string) { got = append(got, s) })

	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if want := []string{"failed to read /srv/.env: line 1: unterminated quoted value"}; !slices.Equal(got, want) {
		t.Errorf("got %d lines, the first %.80q, want only %q", len(got), got, want)
	}
}
