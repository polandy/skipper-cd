package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/health"
)

var healthTool = mcp.Tool{
	Name: "skipper_health",
	Description: "Container health per stack and service from skipper's health poll (healthy, starting, unhealthy, stopped, unknown) " +
		"with the image each container runs. Stacks that are not healthy come first. enabled=false means health polling is off.",
}

type healthIn struct {
	Stack string `json:"stack,omitempty" jsonschema:"only this stack"`
}

type healthOut struct {
	page
	Enabled bool          `json:"enabled"`
	Stacks  []stackHealth `json:"stacks,omitempty"`
}

func (o *healthOut) shrink() bool { return halve(&o.Stacks) }

func (t *tools) health(ctx context.Context, in healthIn) (*healthOut, string, error) {
	snap, err := t.opts.Client.snapshot(ctx)
	if err != nil {
		return nil, "", err
	}
	if in.Stack != "" {
		if _, err := snap.entry(in.Stack); err != nil {
			return nil, "", err
		}
	}
	if snap.Health == nil {
		return &healthOut{}, "Health polling is off on this instance.", nil
	}
	out := &healthOut{Enabled: true}
	for name, h := range snap.Health.Stacks {
		if in.Stack == "" || name == in.Stack {
			out.Stacks = append(out.Stacks, *healthOf(name, h))
		}
	}
	slices.SortFunc(out.Stacks, func(a, b stackHealth) int {
		if ah, bh := a.Status == health.Healthy, b.Status == health.Healthy; ah != bh {
			if ah {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Stack, b.Stack)
	})
	bad := 0
	for _, s := range out.Stacks {
		if s.Status != health.Healthy {
			bad++
		}
	}
	return out, fmt.Sprintf("%d stacks polled, %d not healthy.", len(out.Stacks), bad), nil
}
