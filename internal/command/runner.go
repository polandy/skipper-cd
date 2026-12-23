// Package command abstracts os/exec so tests can inject fakes.
package command

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Runner executes shell commands.
type Runner interface {
	Run(ctx context.Context, dir string, env []string, name string, args ...string) error
}

type stackContextKey struct{}

// WithStack attributes a command's output to a stack in the log sink (ADR-0038).
func WithStack(ctx context.Context, stack string) context.Context {
	return context.WithValue(ctx, stackContextKey{}, stack)
}

// stackFromContext returns the stack set by WithStack, or "" if none.
func stackFromContext(ctx context.Context) string {
	s, _ := ctx.Value(stackContextKey{}).(string)
	return s
}

type quietContextKey struct{}

// WithQuietStderr keeps the stderr of a repeated read out of the log and sink (ADR-0013); a failure still carries it in ExitError.Tail.
func WithQuietStderr(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietContextKey{}, true)
}

// QuietStderr reports whether WithQuietStderr marked ctx.
func QuietStderr(ctx context.Context) bool {
	quiet, _ := ctx.Value(quietContextKey{}).(bool)
	return quiet
}

// defaultWaitDelay force-closes pipes a grandchild holds open after the command exits.
const defaultWaitDelay = 10 * time.Second

// ShellRunner runs commands via os/exec with an optional per-command timeout and line sink.
type ShellRunner struct {
	timeout   time.Duration
	sink      LineSink
	waitDelay time.Duration // bounds Wait's post-exit I/O drain; see defaultWaitDelay
}

// NewShellRunner returns a ShellRunner with a per-command timeout; zero disables it.
func NewShellRunner(timeout time.Duration) ShellRunner {
	return ShellRunner{timeout: timeout, waitDelay: defaultWaitDelay}
}

// NewShellRunnerWithSink also tees child output into sink; a nil sink behaves like NewShellRunner.
func NewShellRunnerWithSink(timeout time.Duration, sink LineSink) ShellRunner {
	return ShellRunner{timeout: timeout, sink: sink, waitDelay: defaultWaitDelay}
}

// Run executes name in dir; a non-nil env replaces the process environment (callers pass the full list), nil inherits it; a failure is an *ExitError.
func (r ShellRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	ctx, cancel := r.commandContext(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	KillGroupOnCancel(cmd)
	cmd.WaitDelay = r.waitDelay
	cmd.Dir = dir
	cmd.Env = env
	tail := newTailSink(stderrTailLines)
	tw := &lineWriter{sink: tail, cmd: name, stream: "stderr"}
	cmd.Stdout = os.Stdout
	cmd.Stderr = io.MultiWriter(os.Stderr, tw)
	if r.sink != nil {
		stack := stackFromContext(ctx)
		ow := &lineWriter{sink: r.sink, cmd: name, stream: "stdout", stack: stack}
		ew := &lineWriter{sink: r.sink, cmd: name, stream: "stderr", stack: stack}
		defer func() {
			_ = ow.Close()
			_ = ew.Close()
		}()
		cmd.Stdout = io.MultiWriter(os.Stdout, ow)
		cmd.Stderr = io.MultiWriter(os.Stderr, ew, tw)
	}
	err := cmd.Run()
	if err == nil {
		return nil
	}
	_ = tw.Close() // flushes an unterminated last line into tail; never fails
	return &ExitError{Err: err, Tail: tail.snapshot()}
}

// Output returns a command's stdout; stderr goes to the log (and sink) unless WithQuietStderr marked ctx, and a failure is an *ExitError.
func (r ShellRunner) Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	return r.OutputEnv(ctx, dir, nil, name, args...)
}

// OutputEnv is Output with env treated as in Run: non-nil replaces the process environment, nil inherits it.
func (r ShellRunner) OutputEnv(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := r.commandContext(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	KillGroupOnCancel(cmd)
	cmd.WaitDelay = r.waitDelay
	cmd.Dir = dir
	cmd.Env = env
	tail := newTailSink(stderrTailLines)
	tw := &lineWriter{sink: tail, cmd: name, stream: "stderr"}
	switch {
	case QuietStderr(ctx):
		cmd.Stderr = tw
	case r.sink != nil:
		ew := &lineWriter{sink: r.sink, cmd: name, stream: "stderr"}
		defer func() { _ = ew.Close() }()
		cmd.Stderr = io.MultiWriter(os.Stderr, ew, tw)
	default:
		cmd.Stderr = io.MultiWriter(os.Stderr, tw)
	}
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	_ = tw.Close() // flushes an unterminated last line into tail; never fails
	return out, &ExitError{Err: err, Tail: tail.snapshot()}
}

// KillGroupOnCancel puts cmd in its own process group and makes cancel kill the whole group.
// It does not reach a process that left the group or runs inside a container behind `docker exec`.
func KillGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

func (r ShellRunner) commandContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.timeout)
}
