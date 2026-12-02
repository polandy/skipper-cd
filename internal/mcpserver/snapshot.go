package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/peers"
	"github.com/polandy/skipper-cd/internal/roster"
)

// snapshot is GET /api/v1/snapshot in skipper's own types; nil means that subsystem is off.
type snapshot struct {
	Stacks   roster.State
	Autosync *autosync.Snapshot
	Queue    *autosync.QueueView
	Upcoming *deploy.RunPlan
	Health   *health.Snapshot
	Peers    *peers.State
}

// snapshot reads and decodes the current state snapshot.
func (c *Client) snapshot(ctx context.Context) (*snapshot, error) {
	var raw map[string]json.RawMessage
	if err := c.get(ctx, pathSnapshot, nil, &raw); err != nil {
		return nil, err
	}
	s, err := decodeStates(raw)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", pathSnapshot, err)
	}
	return s, nil
}

// decodeStates decodes the named states of a snapshot, a peer's subset included.
func decodeStates(raw map[string]json.RawMessage) (*snapshot, error) {
	s := &snapshot{}
	for name, dst := range map[string]any{
		events.StateStacks:   &s.Stacks,
		events.StateAutosync: &s.Autosync,
		events.StateQueue:    &s.Queue,
		events.StateUpcoming: &s.Upcoming,
		events.StateHealth:   &s.Health,
		events.StatePeers:    &s.Peers,
	} {
		if data, ok := raw[name]; ok {
			if err := json.Unmarshal(data, dst); err != nil {
				return nil, fmt.Errorf("decoding %q: %w", name, err)
			}
		}
	}
	return s, nil
}

// entry returns the roster entry of stack, or an error naming the valid stacks.
func (s *snapshot) entry(stack string) (roster.Entry, error) {
	names := make([]string, 0, len(s.Stacks.Roster))
	for _, e := range s.Stacks.Roster {
		if e.Name == stack {
			return e, nil
		}
		names = append(names, ident(e.Name))
	}
	slices.Sort(names)
	return roster.Entry{}, fmt.Errorf("unknown stack %q; valid stacks: %s", ident(stack), strings.Join(names, ", "))
}

// autosyncOf returns stack's autosync state, nil when the snapshot has none.
func (s *snapshot) autosyncOf(stack string) *autosync.StackState {
	if s.Autosync == nil {
		return nil
	}
	for _, st := range s.Autosync.Stacks {
		if st.Name == stack {
			return &st
		}
	}
	return nil
}

// queued returns stack's pending queue entry, nil when it is not queued.
func (s *snapshot) queued(stack string) *autosync.QueuePending {
	if s.Queue == nil {
		return nil
	}
	for _, p := range s.Queue.Pending {
		if p.Stack == stack {
			return &p
		}
	}
	return nil
}

// upcoming reports whether stack is in the plan of the run in progress.
func (s *snapshot) upcoming(stack string) bool {
	return s.Upcoming != nil && slices.Contains(s.Upcoming.Upcoming, stack)
}
