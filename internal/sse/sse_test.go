package sse

import (
	"errors"
	"net/http/httptest"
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
