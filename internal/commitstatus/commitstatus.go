// Package commitstatus answers whether one commit of the deploy repo is live: a pure join of what the deployer, the queue, the audit log and the health poll already publish.
package commitstatus

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
)

// State is the answer for a commit or for one stack it touched.
type State string

const (
	// Unknown means not HEAD of the synced clone nor one of its ancestors, so not synced yet or on another branch. Commit only.
	Unknown State = "unknown"
	// NoChange means the commit touched no input of any stack on this host. Commit only.
	NoChange State = "no_change"
	// Pending means no finished run has looked at the commit yet; for a commit also a queued stack.
	Pending State = "pending"
	// Deploying means a deploy is in progress.
	Deploying State = "deploying"
	// Applied means the stack deployed the commit or a later one.
	Applied State = "applied"
	// Failed means a run looked at the commit and the stack does not run it; for a commit also a blocked stack.
	Failed State = "failed"
	// Queued means deferred while autosync is paused, or behind a deferred dependency. Stack only.
	Queued State = "queued"
	// Blocked means a depends_on dependency failed. Stack only.
	Blocked State = "blocked"
)

// Status is the answer for one commit.
type Status struct {
	Commit string `json:"commit"`
	State  State  `json:"state"`
	// Head is the synced clone's HEAD the answer is about.
	Head string `json:"head"`
	// AbortedBy names what stopped the last run before it reached the stacks, with its Error; empty otherwise.
	AbortedBy string  `json:"aborted_by,omitempty"`
	Error     string  `json:"error,omitempty"`
	Stacks    []Stack `json:"stacks"`
}

// Stack is one stack the commit touched.
type Stack struct {
	Stack string `json:"stack"`
	State State  `json:"state"`
	// Status and Error are the last failed outcome of a failed stack.
	Status events.Status `json:"status,omitempty"`
	Error  string        `json:"error,omitempty"`
	// Reason says what a queued or blocked stack waits for.
	Reason string `json:"reason,omitempty"`
	// RetryAt is when skipper tries a failed change again on its own.
	RetryAt *time.Time `json:"retry_at,omitempty"`
	// Images maps service to the image recorded as running after the last deploy.
	Images map[string]string `json:"images,omitempty"`
	// Health is the last health poll's status, reported and never judged.
	Health health.Status `json:"health,omitempty"`
}

// Inputs are the paths whose change redeploys a stack.
type Inputs struct {
	Files []string
	Dirs  []string
}

// Touches reports whether one of the changed files is an input or lies in an input directory.
func (in Inputs) Touches(changed []string) bool {
	return slices.ContainsFunc(changed, func(f string) bool {
		return slices.Contains(in.Files, f) || slices.ContainsFunc(in.Dirs, func(dir string) bool {
			return strings.HasPrefix(f, filepath.Clean(dir)+string(filepath.Separator))
		})
	})
}

// Run is what the last finished run says about the commit.
type Run struct {
	// Covers: the run worked on a HEAD that contains the commit.
	Covers bool
	// AbortedBy names what stopped the run before the stacks, with its Error; empty for a complete run.
	AbortedBy, Error string
}

// Facts is what skipper knows about one touched stack.
type Facts struct {
	Stack string
	// Applied means the commit the stack runs is the asked one or a descendant.
	Applied   bool
	Deploying bool
	// Queued means the stack has a queue entry; Blocked: because a dependency failed.
	Queued, Blocked bool
	Reason          string
	// Status and Error are the newest failed outcome; RetryAt is zero without a planned retry.
	Status  events.Status
	Error   string
	RetryAt time.Time
	Images  map[string]string
	Health  health.Status
}

// Evaluate joins the facts of the touched stacks into the answer for commit.
func Evaluate(commit, head string, run Run, touched []Facts) Status {
	out := Status{Commit: commit, Head: head, Stacks: make([]Stack, 0, len(touched))}
	if run.Covers {
		out.AbortedBy, out.Error = run.AbortedBy, run.Error
	}
	seen := map[State]bool{}
	for _, f := range touched {
		s := f.evaluate(run)
		seen[s.State] = true
		out.Stacks = append(out.Stacks, s)
	}
	switch {
	case seen[Deploying]:
		out.State = Deploying
	case seen[Failed], seen[Blocked]:
		out.State = Failed
	case seen[Pending], seen[Queued]:
		out.State = Pending
	case len(touched) > 0:
		out.State = Applied
	case !run.Covers:
		// The stack set may still change with this commit.
		out.State = Pending
	case run.AbortedBy != "":
		out.State = Failed
	default:
		out.State = NoChange
	}
	return out
}

// evaluate decides one stack; the first rule that matches wins.
func (f Facts) evaluate(run Run) Stack {
	s := Stack{Stack: f.Stack, Images: f.Images, Health: f.Health}
	switch {
	case f.Applied:
		s.State = Applied
	case f.Deploying:
		s.State = Deploying
	case !run.Covers:
		s.State = Pending
	case run.AbortedBy != "":
		s.State, s.Reason = Failed, "the run was stopped by "+run.AbortedBy
	case f.Blocked:
		s.State, s.Reason = Blocked, f.Reason
	case f.Queued:
		s.State, s.Reason = Queued, f.Reason
	default:
		s.State, s.Status, s.Error = Failed, f.Status, f.Error
		if !f.RetryAt.IsZero() {
			at := f.RetryAt.UTC()
			s.RetryAt = &at
		}
	}
	return s
}
