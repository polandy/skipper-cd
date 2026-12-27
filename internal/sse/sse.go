// Package sse holds what every long-lived event stream shares: bounded writes and flushes, so a client that stopped reading cannot hold the stream open.
package sse

import (
	"errors"
	"net/http"
	"time"
)

// WriteTimeout bounds one write or flush; the server has no WriteTimeout of its own because it would cut the streams.
const WriteTimeout = 15 * time.Second

// Write sends one frame under a fresh write deadline and flushes it; an error means the client cannot be written to and the stream must end.
// The deadline comes first because a frame larger than the response buffer reaches the connection before the flush.
func Write(w http.ResponseWriter, frame []byte) error {
	rc := http.NewResponseController(w)
	if err := extendDeadline(rc); err != nil {
		return err
	}
	if _, err := w.Write(frame); err != nil {
		return err
	}
	return rc.Flush()
}

// Flush sends what is buffered, such as the headers of a stream without a frame yet, under a fresh write deadline; an error ends the stream like Write's.
func Flush(w http.ResponseWriter) error {
	rc := http.NewResponseController(w)
	if err := extendDeadline(rc); err != nil {
		return err
	}
	return rc.Flush()
}

// extendDeadline allows WriteTimeout from now; a writer without deadline support is fine.
func extendDeadline(rc *http.ResponseController) error {
	if err := rc.SetWriteDeadline(time.Now().Add(WriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}
