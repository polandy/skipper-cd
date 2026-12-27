package sse

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// deadlineWriter records the write deadline and fails the flush on demand.
type deadlineWriter struct {
	*httptest.ResponseRecorder
	deadline   time.Time
	flushErr   error
	deadlineEr error
}

func (d *deadlineWriter) SetWriteDeadline(t time.Time) error {
	d.deadline = t
	return d.deadlineEr
}

func (d *deadlineWriter) FlushError() error { return d.flushErr }

func TestFlush_SetsAFreshWriteDeadlineBeforeFlushing(t *testing.T) {
	w := &deadlineWriter{ResponseRecorder: httptest.NewRecorder()}

	before := time.Now()
	if err := Flush(w); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	after := time.Now()

	if w.deadline.Before(before.Add(WriteTimeout)) || w.deadline.After(after.Add(WriteTimeout)) {
		t.Errorf("deadline %v, want within [%v, %v]", w.deadline, before.Add(WriteTimeout), after.Add(WriteTimeout))
	}
}

func TestFlush_ReturnsTheFlushError(t *testing.T) {
	boom := errors.New("write timeout")
	w := &deadlineWriter{ResponseRecorder: httptest.NewRecorder(), flushErr: boom}

	if err := Flush(w); !errors.Is(err, boom) {
		t.Errorf("Flush = %v, want %v", err, boom)
	}
}

func TestFlush_ReturnsTheDeadlineError(t *testing.T) {
	boom := errors.New("conn closed")
	w := &deadlineWriter{ResponseRecorder: httptest.NewRecorder(), deadlineEr: boom}

	if err := Flush(w); !errors.Is(err, boom) {
		t.Errorf("Flush = %v, want %v", err, boom)
	}
}

// A writer without deadline support (the recorder, a wrapper) still flushes.
func TestFlush_ToleratesAWriterWithoutDeadlineSupport(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := Flush(rec); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if !rec.Flushed {
		t.Error("recorder was not flushed")
	}
}

// opsWriter records the order of deadline, write and flush, and fails the write on demand.
type opsWriter struct {
	deadlineWriter
	ops      []string
	writeErr error
}

func (o *opsWriter) SetWriteDeadline(t time.Time) error {
	o.ops = append(o.ops, "deadline")
	return o.deadlineWriter.SetWriteDeadline(t)
}

func (o *opsWriter) Write(p []byte) (int, error) {
	o.ops = append(o.ops, "write "+string(p))
	return len(p), o.writeErr
}

func (o *opsWriter) FlushError() error {
	o.ops = append(o.ops, "flush")
	return o.flushErr
}

func TestWrite_SetsTheDeadlineBeforeWritingAndFlushes(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name                            string
		deadlineErr, writeErr, flushErr error
		want                            error
		ops                             []string
	}{
		{name: "healthy", ops: []string{"deadline", "write frame", "flush"}},
		{name: "no deadline support", deadlineErr: http.ErrNotSupported, ops: []string{"deadline", "write frame", "flush"}},
		{name: "deadline fails", deadlineErr: boom, want: boom, ops: []string{"deadline"}},
		{name: "write fails", writeErr: boom, want: boom, ops: []string{"deadline", "write frame"}},
		{name: "flush fails", flushErr: boom, want: boom, ops: []string{"deadline", "write frame", "flush"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &opsWriter{deadlineWriter: deadlineWriter{ResponseRecorder: httptest.NewRecorder(), deadlineEr: tc.deadlineErr, flushErr: tc.flushErr}, writeErr: tc.writeErr}

			if err := Write(w, []byte("frame")); !errors.Is(err, tc.want) {
				t.Errorf("Write = %v, want %v", err, tc.want)
			}
			if !slices.Equal(w.ops, tc.ops) {
				t.Errorf("ops = %q, want %q", w.ops, tc.ops)
			}
		})
	}
}
