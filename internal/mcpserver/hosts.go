package mcpserver

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/peers"
)

// view is what one host publishes: the instance itself, or a peer as the primary's fan-in carries it (ADR-0048).
type view struct {
	snap *snapshot
	// host is nil on an instance without peers; hosts are all of them, the instance itself first.
	host  *hostBrief
	hosts []hostBrief
	// peer is nil for the instance itself.
	peer *peers.PeerView
}

// view resolves host against the snapshot's peers, or fails naming the valid hosts.
func (t *tools) view(ctx context.Context, host string) (*view, error) {
	snap, err := t.opts.Client.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	if snap.Peers == nil {
		if host != "" {
			return nil, fmt.Errorf("host %q: this skipper has no peers configured; leave host empty", ident(host))
		}
		return &view{snap: snap}, nil
	}
	hosts := hostsOf(snap)
	if host == "" || host == snap.Peers.Self {
		return &view{snap: snap, host: &hosts[0], hosts: hosts}, nil
	}
	for i := range snap.Peers.Peers {
		p := &snap.Peers.Peers[i]
		if p.Name != host {
			continue
		}
		ps, err := decodeStates(p.State)
		if err != nil {
			return nil, fmt.Errorf("peer %q: %w", ident(host), err)
		}
		return &view{snap: ps, host: &hosts[i+1], hosts: hosts, peer: p}, nil
	}
	names := make([]string, 0, len(hosts))
	for _, h := range hosts {
		names = append(names, h.Name)
	}
	return nil, fmt.Errorf("unknown host %q; valid hosts: %s", ident(host), strings.Join(names, ", "))
}

// target is view for an explicit host; the instance itself needs no snapshot to read its events.
func (t *tools) target(ctx context.Context, host string) (*view, error) {
	if host == "" {
		return &view{}, nil
	}
	return t.view(ctx, host)
}

// isPeer reports whether the view is a peer's, which carries no autosync, queue, run plan, logs or full events.
func (v *view) isPeer() bool { return v.peer != nil }

// hostNote is the summary suffix naming a peer and a stale copy of its data.
func (v *view) hostNote() string {
	switch {
	case !v.isPeer():
		return ""
	case v.host.Stale:
		return " (host " + v.host.Name + ": last-known data, the peer did not answer the latest poll)"
	}
	return " (host " + v.host.Name + ")"
}

// eventFilter selects deploy events newest first; zero fields do not filter.
type eventFilter struct {
	Stack, Status string
	Limit         int
	Before        int64
}

// row is one deploy event as its host publishes it: the event itself locally, its audit record from a peer.
type row struct {
	events.DeployEvent
	// commit and fileCount come from a peer's audit record, which has no per-file list.
	commit    string
	fileCount int
}

func (r row) summary() deploySummary {
	s := summaryOf(r.DeployEvent)
	s.Commit, s.ChangedFileCount = ident(r.commit), r.fileCount
	return s
}

// rows returns the view's deploy events matching f, newest first; a peer has only its last audit records.
func (t *tools) rows(ctx context.Context, v *view, f eventFilter) ([]row, error) {
	if v.isPeer() {
		return peerRows(v.peer.Deploys, f), nil
	}
	q := url.Values{"limit": {strconv.Itoa(f.Limit)}}
	if f.Stack != "" {
		q.Set("stack", f.Stack)
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.Before > 0 {
		q.Set("before", strconv.FormatInt(f.Before, 10))
	}
	var evts []events.DeployEvent
	if err := t.opts.Client.get(ctx, pathDeploys, q, &evts); err != nil {
		return nil, err
	}
	out := make([]row, 0, len(evts))
	for _, e := range evts {
		out = append(out, row{DeployEvent: e})
	}
	return out, nil
}

// peerRows filters a peer's audit records, newest first as the fan-in keeps them.
func peerRows(records []audit.Record, f eventFilter) []row {
	var out []row
	for _, r := range records {
		if len(out) == f.Limit {
			break
		}
		if (f.Stack != "" && r.Stack != f.Stack) || (f.Status != "" && string(r.Status) != f.Status) || (f.Before > 0 && r.ID >= f.Before) {
			continue
		}
		out = append(out, rowOf(r))
	}
	return out
}

func rowOf(r audit.Record) row {
	return row{DeployEvent: events.DeployEvent{
		ID: r.ID, Timestamp: r.Timestamp, Stack: r.Stack, Status: r.Status, DurationMs: r.DurationMs,
		Error: r.Error, RepeatCount: r.RepeatCount, FirstSeen: r.FirstSeen,
	}, commit: r.CommitSHA, fileCount: r.ChangedFiles}
}

// peerRecord returns the peer's audit record of event id.
func peerRecord(p *peers.PeerView, id int64) (audit.Record, bool) {
	i := slices.IndexFunc(p.Deploys, func(r audit.Record) bool { return r.ID == id })
	if i < 0 {
		return audit.Record{}, false
	}
	return p.Deploys[i], true
}
