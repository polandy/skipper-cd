// Package peers fans in read data from other skipper instances (ADR-0048); read-only, it touches no deploy state.
package peers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
)

// Reachability messages, logged once per edge, not every poll.
const (
	// MsgPeerUnreachable is logged (Warn) when a peer goes or starts down.
	MsgPeerUnreachable = "peer unreachable"
	// MsgPeerReachable is logged (Info) when a peer responds again.
	MsgPeerReachable = "peer reachable again"
)

// Client reads one peer's /api/v1 surface (ADR-0039); an error means unreachable this cycle.
type Client interface {
	Fetch(ctx context.Context, baseURL string) (Data, error)
}

// Data is one peer's read data; State stays raw JSON so unknown peer fields never break parsing (ADR-0048).
type Data struct {
	State   map[string]json.RawMessage
	Deploys []audit.Record
}

// State is the peers UI payload: self plus each peer's reachability and last-known data (ADR-0048).
type State struct {
	// Self is the primary's host_name label.
	Self string `json:"self"`
	// Peers is one view per configured peer, in config order.
	Peers []PeerView `json:"peers"`
}

// PeerView is one peer's entry; after a failed poll the last-known data stays and Stale is set.
type PeerView struct {
	Name      string                     `json:"name"`
	URL       string                     `json:"url"`
	Reachable bool                       `json:"reachable"`
	LastSeen  *time.Time                 `json:"last_seen,omitempty"`
	Stale     bool                       `json:"stale"`
	State     map[string]json.RawMessage `json:"state,omitempty"`
	Deploys   []audit.Record             `json:"deploys,omitempty"`
}

// HostMeta is a host's identity and reachability, as GET /api/peers returns it.
type HostMeta struct {
	Name      string     `json:"name"`
	URL       string     `json:"url,omitempty"`
	Self      bool       `json:"self,omitempty"`
	Reachable bool       `json:"reachable"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
	Stale     bool       `json:"stale"`
}

// Registry polls peers, caches their last-known data and builds the merged state; safe for concurrent use.
type Registry struct {
	self    string
	peers   []config.Peer
	client  Client
	timeout time.Duration

	mu    sync.RWMutex
	cache map[string]*cacheEntry
}

// cacheEntry keeps data after a failure (stale); polled tells a first poll apart from a real transition.
type cacheEntry struct {
	data      Data
	lastSeen  time.Time
	reachable bool
	hasData   bool
	polled    bool
}

// New builds a Registry; self is the primary's label, timeout bounds each fetch.
func New(self string, peers []config.Peer, client Client, timeout time.Duration) *Registry {
	cache := make(map[string]*cacheEntry, len(peers))
	for _, p := range peers {
		cache[p.Name] = &cacheEntry{}
	}
	return &Registry{self: self, peers: peers, client: client, timeout: timeout, cache: cache}
}

// Poll fetches all peers concurrently, blocking until each has been tried.
func (r *Registry) Poll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, p := range r.peers {
		wg.Add(1)
		go func(p config.Peer) {
			defer wg.Done()
			fctx, cancel := context.WithTimeout(ctx, r.timeout)
			defer cancel()
			data, err := r.client.Fetch(fctx, p.URL)

			r.mu.Lock()
			e := r.cache[p.Name]
			wasReachable := e.reachable
			firstPoll := !e.polled
			e.polled = true
			if err != nil {
				// Keep the last-known data; State() marks it stale.
				e.reachable = false
			} else {
				e.data = data
				e.reachable = true
				e.hasData = true
				e.lastSeen = time.Now()
			}
			r.mu.Unlock()

			// Narrate edges once, outside the lock; a reachable first contact stays silent.
			switch {
			case err != nil && (wasReachable || firstPoll):
				slog.Warn(MsgPeerUnreachable, "peer", p.Name, "err", err)
			case err == nil && !wasReachable && !firstPoll:
				slog.Info(MsgPeerReachable, "peer", p.Name)
			}
		}(p)
	}
	wg.Wait()
}

// State builds the `peers` UI state payload from the current cache.
func (r *Registry) State() State {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := State{Self: r.self, Peers: make([]PeerView, 0, len(r.peers))}
	for _, p := range r.peers {
		e := r.cache[p.Name]
		pv := PeerView{Name: p.Name, URL: p.URL, Reachable: e.reachable}
		if e.hasData {
			ls := e.lastSeen
			pv.LastSeen = &ls
			pv.Stale = !e.reachable // have data, but the last poll failed
			pv.State = e.data.State
			pv.Deploys = e.data.Deploys
		}
		s.Peers = append(s.Peers, pv)
	}
	return s
}

// PeerDiffsURL resolves a peer's diff endpoint for proxying (ADR-0048); false when name is not a peer.
func (r *Registry) PeerDiffsURL(name string, eventID int64) (string, bool) {
	for _, p := range r.peers {
		if p.Name == name {
			return normalizeBaseURL(p.URL) + "/api/events/" + strconv.FormatInt(eventID, 10) + "/diffs", true
		}
	}
	return "", false
}

// PeerContainerLogsURL resolves a peer's container-logs SSE endpoint with the stack escaped; false when name is not a peer.
func (r *Registry) PeerContainerLogsURL(name, stack string) (string, bool) {
	for _, p := range r.peers {
		if p.Name == name {
			return normalizeBaseURL(p.URL) + "/api/container-logs/" + url.PathEscape(stack), true
		}
	}
	return "", false
}

// Hosts returns self then each peer, without read data; it backs GET /api/peers.
func (r *Registry) Hosts() []HostMeta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	hosts := make([]HostMeta, 0, len(r.peers)+1)
	hosts = append(hosts, HostMeta{Name: r.self, Self: true, Reachable: true})
	for _, p := range r.peers {
		e := r.cache[p.Name]
		h := HostMeta{Name: p.Name, URL: p.URL, Reachable: e.reachable}
		if e.hasData {
			ls := e.lastSeen
			h.LastSeen = &ls
			h.Stale = !e.reachable
		}
		hosts = append(hosts, h)
	}
	return hosts
}
