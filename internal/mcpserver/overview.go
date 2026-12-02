package mcpserver

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/roster"
)

var overviewTool = mcp.Tool{
	Name: "skipper_overview",
	Description: "What is broken or unusual right now: versions, stack counts by last status, the stacks that need attention " +
		"(held, failed or rolled back, unhealthy, autosync paused, queued) with the reasons, incidents of the last 24 h, " +
		"the latest failed _nixos/_config/_project_dir event, autosync, queue, the run in progress and peer hosts. Start here. " +
		"With host set, the same for that peer as the primary last polled it (no autosync, queue or run plan).",
}

// systemStacks are the pseudo-stacks skipper reports host-level phases under.
var systemStacks = []string{config.ReservedStackName, config.ReservedConfigStackName, config.ReservedProjectDirStackName}

type overviewIn struct {
	Host string `json:"host,omitempty" jsonschema:"a peer host from skipper_overview hosts; empty means the instance skipper-mcp talks to"`
}

type overviewOut struct {
	page
	Host           *hostBrief      `json:"host,omitempty"`
	SkipperVersion string          `json:"skipper_version,omitempty"`
	MCPVersion     string          `json:"mcp_version"`
	Stacks         stackCounts     `json:"stacks"`
	Attention      []stackBrief    `json:"attention,omitempty"`
	System         []deploySummary `json:"system,omitempty"`
	Incidents24h   []outcome       `json:"incidents_24h,omitempty"`
	Autosync       *autosyncBrief  `json:"autosync,omitempty"`
	Queue          []string        `json:"queue,omitempty"`
	Upcoming       []string        `json:"upcoming,omitempty"`
	Hosts          []hostBrief     `json:"hosts,omitempty"`
}

type stackCounts struct {
	Total    int            `json:"total"`
	Disabled int            `json:"disabled,omitempty"`
	Held     int            `json:"held,omitempty"`
	ByStatus map[string]int `json:"by_status"`
}

// stackBrief is one stack that needs attention, with why.
type stackBrief struct {
	Name       string        `json:"name"`
	Reasons    []string      `json:"reasons"`
	LastStatus events.Status `json:"last_status,omitempty"`
	LastAt     *time.Time    `json:"last_at,omitempty"`
	Held       *heldOut      `json:"held,omitempty"`
	Health     health.Status `json:"health,omitempty"`
}

type autosyncBrief struct {
	Global           bool     `json:"global"`
	GlobalOverridden bool     `json:"global_overridden,omitempty"`
	Paused           []string `json:"paused_stacks,omitempty"`
}

type hostBrief struct {
	Name      string     `json:"name"`
	Self      bool       `json:"self,omitempty"`
	Reachable bool       `json:"reachable"`
	Stale     bool       `json:"stale,omitempty"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
}

func (o *overviewOut) shrink() bool {
	switch longest(len(o.Attention), len(o.Incidents24h), len(o.System), len(o.Queue), len(o.Upcoming), len(o.Hosts)) {
	case 0:
		return halve(&o.Attention)
	case 1:
		return halve(&o.Incidents24h)
	case 2:
		return halve(&o.System)
	case 3:
		return halve(&o.Queue)
	case 4:
		return halve(&o.Upcoming)
	case 5:
		return halve(&o.Hosts)
	}
	return false
}

func (t *tools) overview(ctx context.Context, in overviewIn) (*overviewOut, string, error) {
	v, err := t.view(ctx, in.Host)
	if err != nil {
		return nil, "", err
	}
	snap := v.snap
	out := &overviewOut{
		Host: v.host, MCPVersion: t.opts.Version,
		Stacks:       stackCounts{ByStatus: map[string]int{}},
		Incidents24h: outcomesOf(snap.Stacks.Incidents24h),
		Autosync:     autosyncBriefOf(snap),
	}
	for _, e := range snap.Stacks.Roster {
		out.Stacks.Total++
		if e.Disabled {
			out.Stacks.Disabled++
			continue
		}
		if e.Held != nil {
			out.Stacks.Held++
		}
		status := string(e.LastStatus)
		if status == "" {
			status = "never_deployed"
		}
		out.Stacks.ByStatus[status]++
		if b, ok := briefOf(snap, e); ok {
			out.Attention = append(out.Attention, b)
		}
	}
	if snap.Queue != nil {
		for _, p := range snap.Queue.Pending {
			out.Queue = append(out.Queue, ident(p.Stack))
		}
	}
	if snap.Upcoming != nil {
		out.Upcoming = identAll(snap.Upcoming.Upcoming)
	}
	if !v.isPeer() {
		var version struct {
			Version string `json:"version"`
		}
		if err := t.opts.Client.get(ctx, pathVersion, nil, &version); err != nil {
			return nil, "", err
		}
		out.SkipperVersion = ident(version.Version)
	}
	out.Hosts = v.hosts
	if out.System, err = t.systemEvents(ctx, v); err != nil {
		return nil, "", err
	}
	summary := fmt.Sprintf("%d stacks, %d need attention, %d incidents in 24 h, %d system phases failed%s.",
		out.Stacks.Total, len(out.Attention), len(out.Incidents24h), len(out.System), v.hostNote())
	if out.SkipperVersion != "" {
		summary = "skipper " + out.SkipperVersion + ": " + summary
	}
	return out, summary, nil
}

// briefOf returns why an enabled stack needs attention; false when nothing stands out.
func briefOf(snap *snapshot, e roster.Entry) (stackBrief, bool) {
	b := stackBrief{Name: ident(e.Name), LastStatus: e.LastStatus, Held: heldOf(e.Held)}
	if e.LastAt != nil {
		at := e.LastAt.UTC()
		b.LastAt = &at
	}
	if e.Held != nil {
		b.Reasons = append(b.Reasons, "held")
	}
	if events.Repeatable(e.LastStatus) {
		b.Reasons = append(b.Reasons, "last deploy "+string(e.LastStatus))
	}
	if snap.Health != nil {
		if h, ok := snap.Health.Stacks[e.Name]; ok && h.Status != health.Healthy {
			b.Health = h.Status
			b.Reasons = append(b.Reasons, "health "+string(h.Status))
		}
	}
	if as := snap.autosyncOf(e.Name); as != nil && !as.Effective {
		b.Reasons = append(b.Reasons, "autosync paused")
	}
	if snap.queued(e.Name) != nil {
		b.Reasons = append(b.Reasons, "queued")
	}
	return b, len(b.Reasons) > 0
}

func autosyncBriefOf(snap *snapshot) *autosyncBrief {
	if snap.Autosync == nil {
		return nil
	}
	b := &autosyncBrief{Global: snap.Autosync.Global, GlobalOverridden: snap.Autosync.GlobalOverridden}
	for _, s := range snap.Autosync.Stacks {
		if !s.Effective {
			b.Paused = append(b.Paused, ident(s.Name))
		}
	}
	return b
}

func hostsOf(snap *snapshot) []hostBrief {
	if snap.Peers == nil {
		return nil
	}
	hosts := []hostBrief{{Name: ident(snap.Peers.Self), Self: true, Reachable: true}}
	for _, p := range snap.Peers.Peers {
		h := hostBrief{Name: ident(p.Name), Reachable: p.Reachable, Stale: p.Stale}
		if p.LastSeen != nil {
			at := p.LastSeen.UTC()
			h.LastSeen = &at
		}
		hosts = append(hosts, h)
	}
	return hosts
}

// systemEvents returns the latest event of each system pseudo-stack that is not a success.
func (t *tools) systemEvents(ctx context.Context, v *view) ([]deploySummary, error) {
	var out []deploySummary
	for _, name := range systemStacks {
		rows, err := t.rows(ctx, v, eventFilter{Stack: name, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(rows) == 1 && rows[0].Status != events.StatusSuccess {
			out = append(out, rows[0].summary())
		}
	}
	return out, nil
}
