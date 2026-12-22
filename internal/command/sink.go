package command

import (
	"bytes"

	"github.com/polandy/skipper-cd/internal/redact"
)

// LineSink receives child output lines; must be concurrency-safe since stdout and stderr write concurrently.
type LineSink interface {
	ChildLine(cmd, stream, line, stack string)
}

// maxLineLength bounds memory against binary or progress-bar output.
const maxLineLength = 8 * 1024

// composeCommand is the program compose runs as; its env-file errors are filtered in any form.
const composeCommand = "docker"

// lineWriter is one per stream, not safe for concurrent use, and never returns an error: io.MultiWriter would abort the child's writes on one.
type lineWriter struct {
	sink   LineSink
	cmd    string
	stream string
	stack  string // deploy stack for attribution (empty for unattributed output)
	buf    bytes.Buffer
	envErr redact.EnvFileFilter
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		line, rest, found := bytes.Cut(w.buf.Bytes(), []byte("\n"))
		if !found {
			break
		}
		w.emit(line)
		remainder := append([]byte(nil), rest...)
		w.buf.Reset()
		w.buf.Write(remainder)
	}
	for w.buf.Len() >= maxLineLength {
		w.emit(w.buf.Next(maxLineLength))
	}
	return len(p), nil
}

// Close flushes a trailing unterminated line.
func (w *lineWriter) Close() error {
	if w.buf.Len() > 0 {
		w.emit(w.buf.Bytes())
		w.buf.Reset()
	}
	return nil
}

func (w *lineWriter) emit(line []byte) {
	line = bytes.TrimSuffix(line, []byte("\r"))
	w.envErr.FromCompose = w.cmd == composeCommand
	if published, ok := w.envErr.Line(string(line)); ok {
		w.sink.ChildLine(w.cmd, w.stream, published, w.stack)
	}
}
