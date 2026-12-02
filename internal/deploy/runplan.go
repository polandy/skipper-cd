package deploy

import (
	"context"

	"github.com/polandy/skipper-cd/internal/config"
)

// RunPlan is the SSE snapshot of the stacks still to deploy in the active run, distinct from the autosync queue.
type RunPlan struct {
	Upcoming []string `json:"upcoming"`
}

// CurrentRunPlan returns the latest plan, for a client connecting mid-run; concurrent-safe.
func (d *Deployer) CurrentRunPlan() RunPlan {
	if p := d.currentRunPlan.Load(); p != nil {
		return *p
	}
	return RunPlan{}
}

// computeRunPlan returns, in deploy order, the stacks that will deploy this run; read-only look-ahead, _nixos excluded since it may restart skipper.
func (d *Deployer) computeRunPlan(ctx context.Context, cfg *config.Config, state *persistedState) []string {
	var plan []string
	// Deploy order, so "next up" matches the real sequence (ADR-0032).
	for _, stack := range orderStacks(cfg.Stacks) {
		if d.isPaused(stack.Name) {
			continue
		}
		if _, _, changed := d.pendingChanges(ctx, stack, cfg.StacksBaseDir, cfg.VarsFile, state); changed {
			plan = append(plan, stack.Name)
		}
	}
	return plan
}

// publishUpcomingAfter publishes the stacks after stack, right after its deploying event.
func (d *Deployer) publishUpcomingAfter(stack string) {
	if d.runPlanSink == nil {
		return
	}
	var upcoming []string
	for i, s := range d.plan {
		if s == stack {
			upcoming = append(upcoming, d.plan[i+1:]...)
			break
		}
	}
	d.publishRunPlan(upcoming)
}

// publishRunPlan stores the plan for late joiners and forwards it to the sink.
func (d *Deployer) publishRunPlan(upcoming []string) {
	plan := RunPlan{Upcoming: upcoming}
	d.currentRunPlan.Store(&plan)
	if d.runPlanSink != nil {
		d.runPlanSink(plan)
	}
}
