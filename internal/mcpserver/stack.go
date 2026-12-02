package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/roster"
)

var stackTool = mcp.Tool{
	Name: "skipper_stack",
	Description: "Everything skipper publishes about one stack: last outcome, a held change (since, status, commit, attempts, retry_at), " +
		"autosync and its source, queue entry, container health, the input files whose change redeploys it, hooks, rollout, " +
		"the latest deploy events and the documented next steps. Errors are framed as untrusted data.",
}

// stackRecentDeploys is how many of the stack's newest deploy events skipper_stack includes.
const stackRecentDeploys = 5

// Where a stack's effective autosync comes from.
const (
	autosyncFromOverride = "ui_override"
	autosyncFromStack    = "stack_config"
	autosyncFromGlobal   = "global"
)

type stackIn struct {
	Stack string `json:"stack" jsonschema:"stack name as skipper_overview lists it"`
	Host  string `json:"host,omitempty" jsonschema:"a peer host from skipper_overview hosts; empty means the instance skipper-mcp talks to"`
}

type stackOut struct {
	page
	Host          *hostBrief      `json:"host,omitempty"`
	Name          string          `json:"name"`
	Disabled      bool            `json:"disabled,omitempty"`
	LastStatus    events.Status   `json:"last_status,omitempty"`
	LastAt        *time.Time      `json:"last_at,omitempty"`
	LastCommit    string          `json:"last_commit,omitempty"`
	Held          *heldOut        `json:"held,omitempty"`
	LastIncident  *outcome        `json:"last_incident,omitempty"`
	Recent        []outcome       `json:"recent,omitempty"`
	Autosync      *autosyncState  `json:"autosync,omitempty"`
	Queued        *queuedOut      `json:"queued,omitempty"`
	InCurrentRun  bool            `json:"in_current_run,omitempty"`
	Health        *stackHealth    `json:"health,omitempty"`
	Watched       []string        `json:"watched,omitempty"`
	WatchedConfig bool            `json:"watched_config,omitempty"`
	Hooks         *roster.Hooks   `json:"hooks,omitempty"`
	Rollout       *roster.Rollout `json:"rollout,omitempty"`
	RecentDeploys []deploySummary `json:"recent_deploys,omitempty"`
	NextSteps     []string        `json:"next_steps,omitempty"`
}

type autosyncState struct {
	Effective bool   `json:"effective"`
	Source    string `json:"source"`
}

type queuedOut struct {
	Position     int       `json:"position"`
	Since        time.Time `json:"since"`
	Reason       string    `json:"reason,omitempty"`
	ChangedFiles []string  `json:"changed_files,omitempty"`
}

type stackHealth struct {
	Stack    string                 `json:"stack,omitempty"`
	Status   health.Status          `json:"status"`
	Services []health.ServiceHealth `json:"services,omitempty"`
}

func (o *stackOut) shrink() bool {
	var queued, services, pre, post []string
	var svcHealth []health.ServiceHealth
	if o.Queued != nil {
		queued = o.Queued.ChangedFiles
	}
	if o.Rollout != nil {
		services = o.Rollout.Services
	}
	if o.Health != nil {
		svcHealth = o.Health.Services
	}
	if o.Hooks != nil {
		pre, post = o.Hooks.PreDeploy, o.Hooks.PostDeploy
	}
	switch longest(len(o.RecentDeploys), len(o.Recent), len(o.Watched), len(queued), len(services), len(svcHealth), len(pre), len(post)) {
	case 0:
		return halve(&o.RecentDeploys)
	case 1:
		return halve(&o.Recent)
	case 2:
		return halve(&o.Watched)
	case 3:
		return halve(&o.Queued.ChangedFiles)
	case 4:
		return halve(&o.Rollout.Services)
	case 5:
		return halve(&o.Health.Services)
	case 6:
		return halve(&o.Hooks.PreDeploy)
	case 7:
		return halve(&o.Hooks.PostDeploy)
	}
	return false
}

func (t *tools) stack(ctx context.Context, in stackIn) (*stackOut, string, error) {
	v, err := t.view(ctx, in.Host)
	if err != nil {
		return nil, "", err
	}
	snap := v.snap
	e, err := snap.entry(in.Stack)
	if err != nil {
		return nil, "", err
	}
	out := &stackOut{
		Host: v.host, Name: ident(e.Name), Disabled: e.Disabled, LastStatus: e.LastStatus, LastCommit: ident(e.LastCommit),
		Held: heldOf(e.Held), Recent: outcomesOf(e.Recent), Autosync: autosyncStateOf(snap, e.Name),
		InCurrentRun: snap.upcoming(e.Name), Watched: identAll(e.Watched), WatchedConfig: e.WatchedConfig,
		Hooks: hooksOf(e.Hooks), Rollout: rolloutOf(e.Rollout),
	}
	if e.LastAt != nil {
		at := e.LastAt.UTC()
		out.LastAt = &at
	}
	if e.LastIncident != nil {
		inc := outcomeOf(*e.LastIncident)
		out.LastIncident = &inc
	}
	if q := snap.queued(e.Name); q != nil {
		out.Queued = queuedOf(q)
	}
	if snap.Health != nil {
		if h, ok := snap.Health.Stacks[e.Name]; ok {
			out.Health = healthOf("", h)
		}
	}
	rows, err := t.rows(ctx, v, eventFilter{Stack: e.Name, Limit: stackRecentDeploys})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		out.RecentDeploys = append(out.RecentDeploys, r.summary())
	}
	out.NextSteps = nextSteps(out)
	return out, stackSummary(out) + v.hostNote(), nil
}

func autosyncStateOf(snap *snapshot, stack string) *autosyncState {
	st := snap.autosyncOf(stack)
	if st == nil {
		return nil
	}
	source := autosyncFromGlobal
	switch {
	case st.Overridden:
		source = autosyncFromOverride
	case st.Config != nil:
		source = autosyncFromStack
	}
	return &autosyncState{Effective: st.Effective, Source: source}
}

func queuedOf(q *autosync.QueuePending) *queuedOut {
	return &queuedOut{Position: q.Position, Since: q.Since.UTC(), Reason: ident(q.Reason), ChangedFiles: identAll(q.ChangedFiles)}
}

func healthOf(stack string, h health.StackHealth) *stackHealth {
	out := &stackHealth{Stack: ident(stack), Status: h.Status}
	for _, s := range h.Services {
		s.Name, s.Image, s.State, s.Health = ident(s.Name), ident(s.Image), ident(s.State), ident(s.Health)
		out.Services = append(out.Services, s)
	}
	return out
}

// hooksOf cleans the hook command lines, which may carry inline credentials.
func hooksOf(h *roster.Hooks) *roster.Hooks {
	if h == nil {
		return nil
	}
	out := &roster.Hooks{}
	for _, c := range h.PreDeploy {
		out.PreDeploy = append(out.PreDeploy, clean(c))
	}
	for _, c := range h.PostDeploy {
		out.PostDeploy = append(out.PostDeploy, clean(c))
	}
	return out
}

func rolloutOf(r *roster.Rollout) *roster.Rollout {
	if r == nil {
		return nil
	}
	return &roster.Rollout{Services: identAll(r.Services)}
}

// nextSteps names the documented ways out of the stack's current state.
func nextSteps(s *stackOut) []string {
	var steps []string
	switch {
	case s.Disabled:
		steps = append(steps, "The stack is parked with disabled: true; it deploys again once that is removed from its config.")
	case s.Held != nil && s.Held.RetryAt != nil:
		steps = append(steps, fmt.Sprintf("The change failed before any container changed (attempt %d); skipper tries it again on its own at %s. A new commit also releases it.",
			s.Held.Attempts, s.Held.RetryAt.Format(time.RFC3339)))
	case s.Held != nil:
		steps = append(steps, "The change is held because its new version failed after it started. A new commit with a fix, or a revert of "+
			commitOrChange(s.Held.Commit)+" in the deploy repo, releases it; an operator retry in the UI tries the same change once more.")
	}
	if s.Queued != nil {
		steps = append(steps, "The change waits in the queue while autosync is paused; it deploys once autosync is resumed.")
	}
	return steps
}

func commitOrChange(commit string) string {
	if commit == "" {
		return "the change"
	}
	return "commit " + commit
}

func stackSummary(s *stackOut) string {
	parts := []string{"stack " + s.Name}
	if s.LastStatus != "" {
		parts = append(parts, "last "+string(s.LastStatus))
	}
	if s.Held != nil {
		parts = append(parts, "held since "+s.Held.Since.Format(time.RFC3339))
	}
	if s.Health != nil {
		parts = append(parts, "health "+string(s.Health.Status))
	}
	if s.Autosync != nil && !s.Autosync.Effective {
		parts = append(parts, "autosync paused ("+s.Autosync.Source+")")
	}
	return strings.Join(parts, ", ") + "."
}
