package healthwatch

import (
	"time"

	"github.com/polandy/skipper-cd/internal/health"
)

// PhaseView is a phase plus its deploy correlation, derived at view time and never stored (ADR-0031).
type PhaseView struct {
	Status           health.Status `json:"status"`
	Since            time.Time     `json:"since"`
	Commit           string        `json:"commit,omitempty"`
	DeployCorrelated bool          `json:"deploy_correlated,omitempty"`
}

// View is stack → service → phases (newest first), published as the healthwatch SSE state.
type View struct {
	Stacks map[string]map[string][]PhaseView `json:"stacks"`
}

// Current returns the watcher's state as a View. Safe for concurrent use.
func (w *Watcher) Current() View {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.view()
}

// view builds the View. Callers hold w.mu.
func (w *Watcher) view() View {
	v := View{Stacks: make(map[string]map[string][]PhaseView, len(w.state.stacks))}
	for stack, ss := range w.state.stacks {
		if len(ss.Services) == 0 {
			continue
		}
		svcs := make(map[string][]PhaseView, len(ss.Services))
		for svc, phases := range ss.Services {
			pv := make([]PhaseView, len(phases))
			for i, p := range phases {
				pv[i] = PhaseView{
					Status:           p.Status,
					Since:            p.Since,
					Commit:           p.Commit,
					DeployCorrelated: w.deployCorrelated(ss, p.Since),
				}
			}
			svcs[svc] = pv
		}
		v.Stacks[stack] = svcs
	}
	return v
}
