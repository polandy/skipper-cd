package command

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// This package is the process boundary, so these tests run real commands.

func requireCommands(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s not available: %v", name, err)
		}
	}
}

func TestShellRunner_RunsCommand(t *testing.T) {
	requireCommands(t, "true")

	if err := NewShellRunner(0).Run(context.Background(), "", nil, "true"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func assertKilled(t *testing.T, err error) {
	t.Helper()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("err = %v, want an *exec.ExitError from a killed command", err)
	}
	if status, ok := exitErr.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGKILL {
		t.Fatalf("err = %v, want the command killed by SIGKILL", err)
	}
}

func TestShellRunner_KillsCommandAfterTimeout(t *testing.T) {
	requireCommands(t, "sleep")

	runner := NewShellRunner(100 * time.Millisecond)

	start := time.Now()
	err := runner.Run(context.Background(), "", nil, "sleep", "5")
	elapsed := time.Since(start)

	assertKilled(t, err)
	if elapsed > 2*time.Second {
		t.Fatalf("command was not killed by the timeout, ran %v", elapsed)
	}
}

func TestShellRunner_OutputEnvReplacesTheEnvironment(t *testing.T) {
	requireCommands(t, "sh")

	out, err := NewShellRunner(0).OutputEnv(context.Background(), "", []string{"VAR=from-env"}, "sh", "-c", `printf %s "$VAR"`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(out) != "from-env" {
		t.Errorf("expected the passed env to reach the command, got %q", string(out))
	}
}

func TestShellRunner_OutputCapturesStdout(t *testing.T) {
	requireCommands(t, "echo")

	out, err := NewShellRunner(0).Output(context.Background(), "", "echo", "hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(out) != "hello\n" {
		t.Errorf("expected %q, got %q", "hello\n", string(out))
	}
}

func TestShellRunner_OutputKillsCommandAfterTimeout(t *testing.T) {
	requireCommands(t, "sleep")

	start := time.Now()
	_, err := NewShellRunner(100*time.Millisecond).Output(context.Background(), "", "sleep", "5")
	elapsed := time.Since(start)

	assertKilled(t, err)
	if elapsed > 2*time.Second {
		t.Fatalf("command was not killed by the timeout, ran %v", elapsed)
	}
}

func TestShellRunner_RunSendsChildStdoutAndStderrToSink(t *testing.T) {
	requireCommands(t, "sh")

	sink := &recordingSink{}
	runner := NewShellRunnerWithSink(0, sink)

	if err := runner.Run(context.Background(), "", nil, "sh", "-c", "echo out; echo err >&2"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var stdout, stderr []string
	for _, l := range sink.all() {
		if l.cmd != "sh" {
			t.Errorf("expected cmd %q, got %q", "sh", l.cmd)
		}
		switch l.stream {
		case "stdout":
			stdout = append(stdout, l.line)
		case "stderr":
			stderr = append(stderr, l.line)
		default:
			t.Errorf("unexpected stream %q", l.stream)
		}
	}
	if len(stdout) != 1 || stdout[0] != "out" {
		t.Errorf("unexpected stdout lines: %v", stdout)
	}
	if len(stderr) != 1 || stderr[0] != "err" {
		t.Errorf("unexpected stderr lines: %v", stderr)
	}
}

func TestShellRunner_AttributesOutputToStackFromContext(t *testing.T) {
	requireCommands(t, "sh")
	sink := &recordingSink{}
	runner := NewShellRunnerWithSink(0, sink)

	ctx := WithStack(context.Background(), "nextcloud")
	if err := runner.Run(ctx, "", nil, "sh", "-c", "echo backing up"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := sink.all()
	if len(got) != 1 || got[0].stack != "nextcloud" {
		t.Fatalf("expected the line attributed to nextcloud, got %+v", got)
	}

	sink.lines = nil
	if err := runner.Run(context.Background(), "", nil, "sh", "-c", "echo plain"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := sink.all(); len(got) != 1 || got[0].stack != "" {
		t.Errorf("a command with no WithStack must carry an empty stack, got %+v", got)
	}
}

func TestShellRunner_RunFlushesUnterminatedLastLine(t *testing.T) {
	requireCommands(t, "printf")

	sink := &recordingSink{}
	if err := NewShellRunnerWithSink(0, sink).Run(context.Background(), "", nil, "printf", "no newline"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := sink.all()
	if len(got) != 1 || got[0].line != "no newline" {
		t.Errorf("expected the unterminated line flushed after exit, got %+v", got)
	}
}

func TestShellRunner_OutputTeesStderrButReturnsStdoutUncaptured(t *testing.T) {
	requireCommands(t, "sh")

	sink := &recordingSink{}
	out, err := NewShellRunnerWithSink(0, sink).Output(context.Background(), "", "sh", "-c", "echo data; echo progress >&2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if string(out) != "data\n" {
		t.Errorf("expected stdout returned as data, got %q", string(out))
	}
	got := sink.all()
	if len(got) != 1 || got[0] != (sinkLine{"sh", "stderr", "progress", ""}) {
		t.Errorf("expected only the stderr line in the sink, got %+v", got)
	}
}

// Reproduces the self-update shutdown wedge (ADR-0014): a grandchild holding the stdout pipe open.
func TestShellRunner_ReturnsWhenGrandchildHoldsPipeOpen(t *testing.T) {
	requireCommands(t, "sh", "sleep")

	// Only a sink routes stdout through a pipe that can wedge.
	runner := ShellRunner{sink: &recordingSink{}, waitDelay: 200 * time.Millisecond}

	start := time.Now()
	// sh exits immediately; the backgrounded sleep holds stdout open for 10s.
	_ = runner.Run(context.Background(), "", nil, "sh", "-c", "sleep 10 &")
	elapsed := time.Since(start)

	if elapsed > 3*time.Second {
		t.Fatalf("Run blocked on a pipe held open by a grandchild (%v); WaitDelay did not force it closed", elapsed)
	}
}

func TestShellRunner_RespectsCallerContext(t *testing.T) {
	requireCommands(t, "sleep")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled

	if err := NewShellRunner(time.Minute).Run(ctx, "", nil, "sleep", "5"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestShellRunner_RunErrorCarriesStderrTail(t *testing.T) {
	requireCommands(t, "sh")

	err := NewShellRunner(0).Run(context.Background(), "", nil, "sh", "-c", "echo noise; echo first >&2; printf 'last' >&2; exit 3")
	if err == nil {
		t.Fatal("expected an error from a failing command")
	}
	if got := StderrTail(err); !slices.Equal(got, []string{"first", "last"}) {
		t.Errorf("StderrTail = %q, want the stderr lines only, the unterminated last one included", got)
	}
	if err.Error() != "exit status 3" {
		t.Errorf("Error() = %q, want the unchanged exit status", err.Error())
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Errorf("the *exec.ExitError must stay reachable, got %v", err)
	}
}

func TestShellRunner_OutputErrorCarriesStderrTail(t *testing.T) {
	requireCommands(t, "sh")

	out, err := NewShellRunner(0).Output(context.Background(), "", "sh", "-c", "echo data; echo 'error: attribute missing' >&2; exit 1")
	if err == nil {
		t.Fatal("expected an error from a failing command")
	}
	if got := StderrTail(err); !slices.Equal(got, []string{"error: attribute missing"}) {
		t.Errorf("StderrTail = %q, want the stderr line", got)
	}
	if string(out) != "data\n" {
		t.Errorf("stdout = %q, want it still returned", out)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Errorf("the *exec.ExitError must stay reachable, got %v", err)
	}
}

// The tail is bounded: a chatty failing command keeps only its last lines.
func TestShellRunner_RunErrorTailIsBounded(t *testing.T) {
	requireCommands(t, "sh")

	script := "i=0; while [ $i -lt 200 ]; do echo line$i >&2; i=$((i+1)); done; exit 1"
	tail := StderrTail(NewShellRunnerWithSink(0, &recordingSink{}).Run(context.Background(), "", nil, "sh", "-c", script))
	if len(tail) != stderrTailLines {
		t.Fatalf("tail holds %d lines, want %d", len(tail), stderrTailLines)
	}
	if tail[0] != "line136" || tail[len(tail)-1] != "line199" {
		t.Errorf("tail = %q … %q, want the newest lines line136 … line199", tail[0], tail[len(tail)-1])
	}
}

// A successful command returns nil, not an empty ExitError.
func TestShellRunner_RunSuccessReturnsNil(t *testing.T) {
	requireCommands(t, "sh")

	if err := NewShellRunner(0).Run(context.Background(), "", nil, "sh", "-c", "echo warn >&2"); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
}

// An error that did not come from Run carries no tail.
func TestStderrTail_NilForOtherErrors(t *testing.T) {
	if got := StderrTail(errors.New("boom")); got != nil {
		t.Errorf("StderrTail = %q, want nil", got)
	}
	if got := StderrTail(nil); got != nil {
		t.Errorf("StderrTail(nil) = %q, want nil", got)
	}
}

// The hook and backup case: the direct child is a shell, the real work runs in its children.
func TestShellRunner_CancelKillsGrandchildren(t *testing.T) {
	requireCommands(t, "sh", "cat")

	runs := map[string]func(ShellRunner, context.Context, []string, string) error{
		"Run": func(r ShellRunner, ctx context.Context, env []string, script string) error {
			return r.Run(ctx, "", env, "sh", "-c", script)
		},
		"OutputEnv": func(r ShellRunner, ctx context.Context, env []string, script string) error {
			_, err := r.OutputEnv(ctx, "", env, "sh", "-c", script)
			return err
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			gatePath, outPath := filepath.Join(dir, "gate"), filepath.Join(dir, "out")
			for _, p := range []string{gatePath, outPath} {
				if err := syscall.Mkfifo(p, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// O_RDWR keeps the gate open, so the grandchild blocks on it and never sees EOF.
			gate, err := os.OpenFile(gatePath, os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			env := append(os.Environ(), "GATE="+gatePath, "OUT="+outPath)
			// The braces are a pipeline member, so they run in a child of the shell skipper started.
			const script = `{ echo started; read -r _; echo survived; } <"$GATE" >"$OUT" 2>/dev/null | cat`
			done := make(chan error, 1)
			go func() { done <- run(ShellRunner{waitDelay: time.Millisecond}, ctx, env, script) }()

			out, err := os.Open(outPath) // returns once the grandchild holds the other end
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			lines := bufio.NewReader(out)
			if got, err := lines.ReadString('\n'); got != "started\n" {
				t.Fatalf("grandchild said %q (%v), want started", got, err)
			}

			cancel()
			assertKilled(t, <-done)
			// A survivor reads this line and answers; a killed one leaves only EOF.
			if _, err := gate.WriteString("go\n"); err != nil {
				t.Fatal(err)
			}
			rest, err := io.ReadAll(lines)
			if err != nil {
				t.Fatal(err)
			}
			if string(rest) != "" {
				t.Errorf("grandchild outlived the cancelled command and wrote %q", rest)
			}
		})
	}
}

// captureStderr points os.Stderr at a file while fn runs and returns what was written.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	prev := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = prev }()
	fn()
	written, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

// A quiet read forwards no stderr, neither to the console nor to the sink; the unmarked call proves both are wired.
func TestShellRunner_QuietStderrIsNotForwarded(t *testing.T) {
	requireCommands(t, "sh")
	const script = "echo data; echo warning >&2"

	for _, tc := range []struct {
		name       string
		ctx        context.Context
		wantStderr string
		wantLines  int
	}{
		{"unmarked", context.Background(), "warning\n", 1},
		{"quiet", WithQuietStderr(context.Background()), "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &recordingSink{}
			got := captureStderr(t, func() {
				out, err := NewShellRunnerWithSink(0, sink).OutputEnv(tc.ctx, "", nil, "sh", "-c", script)
				if err != nil || string(out) != "data\n" {
					t.Errorf("OutputEnv = %q, %v; want the stdout and no error", out, err)
				}
			})
			if got != tc.wantStderr {
				t.Errorf("console stderr = %q, want %q", got, tc.wantStderr)
			}
			if lines := sink.all(); len(lines) != tc.wantLines {
				t.Errorf("sink lines = %+v, want %d", lines, tc.wantLines)
			}
		})
	}
}

func TestShellRunner_QuietFailureKeepsItsStderrTail(t *testing.T) {
	requireCommands(t, "sh")

	_, err := NewShellRunner(0).OutputEnv(WithQuietStderr(context.Background()), "", nil, "sh", "-c", "echo 'no such project' >&2; exit 1")
	if got := StderrTail(err); !slices.Equal(got, []string{"no such project"}) {
		t.Errorf("StderrTail = %q, want the stderr line of the failed quiet read", got)
	}
}
