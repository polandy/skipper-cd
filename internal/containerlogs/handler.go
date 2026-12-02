// Package containerlogs streams a stack's `docker compose logs` to the UI over SSE (ADR-0037).
package containerlogs

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/sse"
)

// dockerBin is the compose driver; skipper always shells out to the docker CLI.
const dockerBin = "docker"

const (
	defaultTail = 200
	minTail     = 1
	maxTail     = 1000
)

// maxConcurrentStreams bounds the `docker compose logs --follow` children that forgotten tabs could pile up.
const maxConcurrentStreams = 16

// Invocation mirrors the deploy path's compose call so logs target the same project.
type Invocation struct {
	Dir  string
	Env  []string
	Args []string
}

// Resolver supplies a known stack's Invocation and service names; ok is false for an unknown stack.
type Resolver interface {
	Resolve(stack string) (inv Invocation, services []string, ok bool, err error)
}

// keepaliveInterval is how often a quiet stream proves its client still reads, so a vanished one frees its docker child.
const keepaliveInterval = 30 * time.Second

// tickFunc returns a tick channel and its stop; tests inject their own.
type tickFunc func() (<-chan time.Time, func())

func realTicks() (<-chan time.Time, func()) {
	t := time.NewTicker(keepaliveInterval)
	return t.C, t.Stop
}

// Handler streams GET /api/container-logs/{stack} (optionally ?services=a,b, ?follow=false to end after the backlog), refusing with 429 beyond maxConcurrentStreams.
func Handler(streamer LogStreamer, resolver Resolver) http.Handler {
	return handler(streamer, resolver, realTicks)
}

func handler(streamer LogStreamer, resolver Resolver, ticks tickFunc) http.Handler {
	slots := make(chan struct{}, maxConcurrentStreams)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		stack := r.PathValue("stack")
		selected := parseServices(r) // comma-separated ?services=; empty = whole stack

		inv, services, known, err := resolver.Resolve(stack)
		if err != nil {
			http.Error(w, "cannot resolve stack", http.StatusInternalServerError)
			return
		}
		if !known {
			http.NotFound(w, r)
			return
		}
		for _, s := range selected {
			if !contains(services, s) {
				http.NotFound(w, r)
				return
			}
		}

		// After validation (a 404 keeps its slot) and before the 200, so a refusal can carry a status.
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "5")
			http.Error(w, "too many concurrent log streams", http.StatusTooManyRequests)
			return
		}

		args := logsArgs(inv.Args, selected, tailParam(r), sinceParam(r), followParam(r))

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		if sse.Flush(w) != nil {
			return
		}

		// A failed or stalled write means the client left; cancel kills the docker child.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		// The keepalive goroutine and the line callback share w.
		var mu sync.Mutex
		write := func(frame string) {
			mu.Lock()
			defer mu.Unlock()
			if _, err := fmt.Fprint(w, frame); err != nil || sse.Flush(w) != nil {
				cancel()
			}
		}

		tick, stopTick := ticks()
		defer stopTick()
		var keepalive sync.WaitGroup
		keepalive.Add(1)
		go func() {
			defer keepalive.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick:
					write(": keepalive\n\n")
				}
			}
		}()
		// w is invalid once the handler returns, so the goroutine must be gone first.
		defer keepalive.Wait()
		defer cancel()

		if err := streamer.Stream(ctx, inv.Dir, inv.Env, dockerBin, args, func(line string) {
			// A bare \r would end the SSE line and let the log forge frames.
			write("data: " + strings.ReplaceAll(line, "\r", "") + "\n\n")
		}); err != nil && ctx.Err() == nil {
			slog.Warn("container logs stream ended with error", "stack", stack, "services", selected, "err", err)
		}
	})
}

// logsArgs builds the compose logs argv; a single service drops the line prefix, a valid since replaces the tail.
func logsArgs(projectArgs []string, services []string, tail int, since string, follow bool) []string {
	args := append([]string(nil), projectArgs...)
	args = append(args, "logs", "--no-color", "--timestamps")
	if follow {
		args = append(args, "--follow")
	}
	if len(services) == 1 {
		args = append(args, "--no-log-prefix")
	}
	if since != "" {
		args = append(args, "--since", since)
	} else {
		args = append(args, "--tail", strconv.Itoa(tail))
	}
	if len(services) == 0 {
		return args
	}
	return append(append(args, "--"), services...)
}

// parseServices drops empty tokens so a bare ?services= means the whole stack, not a 404.
func parseServices(r *http.Request) []string {
	raw := r.URL.Query().Get("services")
	if raw == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// followParam is false only for ?follow=false, so the UI's stream keeps following by default.
func followParam(r *http.Request) bool {
	return r.URL.Query().Get("follow") != "false"
}

// tailParam reads ?tail clamped to [minTail, maxTail], else defaultTail.
func tailParam(r *http.Request) int {
	v := r.URL.Query().Get("tail")
	if v == "" {
		return defaultTail
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return defaultTail
	}
	if n < minTail {
		return minTail
	}
	if n > maxTail {
		return maxTail
	}
	return n
}

// sinceParam accepts only an RFC3339 ?since, else falls back to a tail backlog.
func sinceParam(r *http.Request) string {
	v := r.URL.Query().Get("since")
	if v == "" {
		return ""
	}
	if _, err := time.Parse(time.RFC3339, v); err != nil {
		return ""
	}
	return v
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
