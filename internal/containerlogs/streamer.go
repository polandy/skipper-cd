package containerlogs

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/redact"
)

// maxLogLine guards against output that never emits a newline; a longer line is delivered in pieces of this size.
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

	// Serializes onLine across the concurrent stdout and stderr readers.
	var mu sync.Mutex
	emit := func(s string) {
		mu.Lock()
		onLine(s)
		mu.Unlock()
	}
	var wg sync.WaitGroup
	scan := func(r io.Reader, publish func(string) (string, bool)) {
		defer wg.Done()
		readLines(r, func(s string) {
			if line, ok := publish(s); ok {
				emit(line)
			}
		})
	}
	wg.Add(2)
	go scan(stdout, func(s string) (string, bool) { return s, true })
	go scan(stderr, composeStderr())
	wg.Wait()

	return cmd.Wait()
}

// readLines passes each line of r without its line end to onLine until r ends.
func readLines(r io.Reader, onLine func(string)) {
	br := bufio.NewReaderSize(r, maxLogLine)
	inLine := false // the previous read was a piece of a line still going on
	for {
		part, err := br.ReadSlice('\n')
		full := errors.Is(err, bufio.ErrBufferFull)
		ended := len(part) > 0 && part[len(part)-1] == '\n'
		line := strings.TrimRight(string(part), "\r\n")
		if line != "" || ended && !inLine {
			onLine(line)
		}
		if err != nil && !full {
			return
		}
		inLine = full
	}
}

// composeStderr filters compose's own env-file error; a container's line never starts with it, being timestamped.
func composeStderr() func(string) (string, bool) {
	filter := redact.EnvFileFilter{FromCompose: true}
	var failed bool
	return func(line string) (string, bool) {
		if !failed && !strings.HasPrefix(line, "failed to read /") {
			return line, true
		}
		failed = true
		return filter.Line(line)
	}
}
