package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/commitstatus"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
)

var commitTool = mcp.Tool{
	Name: "skipper_commit",
	Description: "Whether one commit of the deploy repo is live: applied, failed and no_change are answers; unknown (not synced yet, or on another branch), " +
		"pending and deploying mean ask again later, but a queued stack stays pending until autosync is resumed. Lists each stack the commit touched with its state, " +
		"the last failure (untrusted data), the running images and the current health, which is reported and does not change the state.",
}

type commitIn struct {
	Commit string `json:"commit" jsonschema:"commit SHA of the deploy repo, full or at least 7 characters"`
}

type commitStatusOut struct {
	page
	Commit    string             `json:"commit"`
	State     commitstatus.State `json:"state"`
	Head      string             `json:"head,omitempty"`
	AbortedBy string             `json:"aborted_by,omitempty"`
	Error     *Untrusted         `json:"error,omitempty"`
	Stacks    []commitStack      `json:"stacks"`
}

type commitStack struct {
	Stack   string             `json:"stack"`
	State   commitstatus.State `json:"state"`
	Status  events.Status      `json:"status,omitempty"`
	Error   *Untrusted         `json:"error,omitempty"`
	Reason  string             `json:"reason,omitempty"`
	RetryAt *time.Time         `json:"retry_at,omitempty"`
	Images  map[string]string  `json:"images,omitempty"`
	Health  health.Status      `json:"health,omitempty"`
}

// shrink puts the stacks that are not applied first, so the cap drops them last.
func (o *commitStatusOut) shrink() bool {
	slices.SortStableFunc(o.Stacks, func(a, b commitStack) int { return cutRank(a.State) - cutRank(b.State) })
	return halve(&o.Stacks)
}

func cutRank(s commitstatus.State) int {
	switch s {
	case commitstatus.Failed:
		return 0
	case commitstatus.Blocked:
		return 1
	case commitstatus.Applied:
		return 3
	}
	return 2
}

func (t *tools) commit(ctx context.Context, in commitIn) (*commitStatusOut, string, error) {
	if in.Commit == "" || in.Commit == "." || in.Commit == ".." || strings.Contains(in.Commit, "/") {
		return nil, "", errors.New("commit: give a commit SHA of the deploy repo, at least 7 characters")
	}
	var s commitstatus.Status
	if err := t.opts.Client.get(ctx, pathCommits+in.Commit, nil, &s); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, "", errors.New("this skipper has no commit status route; update skipper to the version of skipper-mcp")
		}
		return nil, "", err
	}
	out := commitStatusOf(s)
	return out, fmt.Sprintf("commit %s: %s, %d stacks touched.", out.Commit, out.State, len(out.Stacks)), nil
}

func commitStatusOf(s commitstatus.Status) *commitStatusOut {
	out := &commitStatusOut{Commit: ident(s.Commit), State: s.State, Head: ident(s.Head), AbortedBy: ident(s.AbortedBy),
		Error: untrusted(srcError, s.Error), Stacks: make([]commitStack, 0, len(s.Stacks))}
	for _, st := range s.Stacks {
		row := commitStack{Stack: ident(st.Stack), State: st.State, Status: st.Status, Error: untrusted(srcError, st.Error),
			Reason: ident(st.Reason), RetryAt: st.RetryAt, Health: st.Health}
		for svc, image := range st.Images {
			if row.Images == nil {
				row.Images = make(map[string]string, len(st.Images))
			}
			row.Images[ident(svc)] = ident(image)
		}
		out.Stacks = append(out.Stacks, row)
	}
	return out
}
