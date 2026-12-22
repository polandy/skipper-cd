package containerlogs

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"

	"github.com/polandy/skipper-cd/internal/command"
)

// maxLogLine guards against output that never emits a newline.
const maxLogLine = 256 * 1024

// LogStreamer delivers each output line of name+args to onLine until exit or ctx cancel.
type LogStreamer interface {
	Stream(ctx context.Context, dir string, env []string, name string, args []string, onLine func(line string)) error
}

// ExecStreamer is the os/exec LogStreamer; cancelling ctx kills the child's process group.
type ExecStreamer struct{}

// Stream implements LogStreamer.
func (ExecStreamer) Stream(ctx context.Context, dir string, env []string, name string, args []string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, name, args...)
	command.KillGroupOnCancel(cmd)
	cmd.Dir = dir
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	// Serializes onLine across the concurrent stdout and stderr scanners.
	var mu sync.Mutex
	emit := func(s string) {
		mu.Lock()
		onLine(s)
		mu.Unlock()
	}
	var wg sync.WaitGroup
	scan := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), maxLogLine)
		for sc.Scan() {
			emit(strings.TrimRight(sc.Text(), "\r"))
		}
	}
	wg.Add(2)
	go scan(stdout)
	go scan(stderr)
	wg.Wait()

	return cmd.Wait()
}
