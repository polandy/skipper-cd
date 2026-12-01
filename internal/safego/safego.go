// Package safego launches goroutines that recover from a panic instead of crashing the process.
package safego

import (
	"log/slog"
	"runtime/debug"
)

// Go runs fn in a goroutine, recovering and logging a panic so one task cannot crash every other.
func Go(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("recovered from panic in background goroutine", "name", name, "panic", r, "stack", string(debug.Stack()))
			}
		}()
		fn()
	}()
}
