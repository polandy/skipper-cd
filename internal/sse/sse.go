// Package sse holds what every long-lived event stream shares: a bounded flush, so a client that stopped reading cannot hold the stream open.
package sse

import (
	"errors"
	"net/http"
	"time"
)

// WriteTimeout bounds one flush; the server has no WriteTimeout of its own because it would cut the streams.
const WriteTimeout = 15 * time.Second

// Flush sets a fresh write deadline and flushes w; an error means the client cannot be written to and the stream must end.
func Flush(w http.ResponseWriter) error {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(WriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return rc.Flush()
}
