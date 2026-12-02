package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/polandy/skipper-cd/internal/sse"
)

// PeersHandler serves GET /api/peers (ADR-0048); hosts is opaque so this package need not import internal/peers, which would cycle.
func PeersHandler(hosts func() any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// A failed body write cannot be reported to the client anymore.
		_ = json.NewEncoder(w).Encode(map[string]any{"hosts": hosts()})
	})
}

// maxPeerDiffsBytes caps a proxied peer diff body.
const maxPeerDiffsBytes = 32 << 20

// PeerDiffsHandler proxies a peer's event diffs, which the browser cannot fetch cross-origin (ADR-0048); a non-2xx is forwarded as-is.
func PeerDiffsHandler(resolve func(name string, id int64) (string, bool), hc *http.Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "invalid event id", http.StatusBadRequest)
			return
		}
		url, ok := resolve(r.PathValue("name"), id)
		if !ok {
			http.Error(w, "unknown peer", http.StatusNotFound)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
		if err != nil {
			http.Error(w, "bad peer request", http.StatusInternalServerError)
			return
		}
		req.Header.Set("Accept", "application/json")
		resp, err := hc.Do(req)
		if err != nil {
			http.Error(w, "peer unreachable", http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, maxPeerDiffsBytes))
	})
}

// PeerContainerLogsHandler proxies a peer's container-logs SSE stream (ADR-0048), flushing every frame; a non-2xx is forwarded as-is.
// The query (?services=/tail/since) is forwarded as-is; the peer validates it. hc must have no timeout: a client disconnect cancels the request, which tears down the upstream stream.
func PeerContainerLogsHandler(resolve func(name, stack string) (string, bool), hc *http.Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		target, ok := resolve(r.PathValue("name"), r.PathValue("stack"))
		if !ok {
			http.Error(w, "unknown peer", http.StatusNotFound)
			return
		}
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
		if err != nil {
			http.Error(w, "bad peer request", http.StatusInternalServerError)
			return
		}
		req.Header.Set("Accept", "text/event-stream")
		resp, err := hc.Do(req)
		if err != nil {
			http.Error(w, "peer unreachable", http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			http.Error(w, "peer rejected the logs request", resp.StatusCode)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		if sse.Flush(w) != nil {
			return
		}
		// The read unblocks when the client disconnects and r.Context() cancels the upstream request.
		buf := make([]byte, 4096)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if sse.Flush(w) != nil {
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	})
}
