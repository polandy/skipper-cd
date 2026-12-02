package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/nixos"
	"github.com/polandy/skipper-cd/internal/roster"
)

// maxAcceptanceCalls bounds how many tool calls an agent needs to answer an acceptance question (ADR-0075).
const maxAcceptanceCalls = 6

// walk makes the calls an agent makes in order and returns everything it read on the wire.
func walk(t *testing.T, f *fakeSkipper, calls ...struct {
	tool string
	args map[string]any
},
) string {
	t.Helper()
	if len(calls) > maxAcceptanceCalls {
		t.Fatalf("%d calls, the question must be answerable in %d", len(calls), maxAcceptanceCalls)
	}
	h := connect(t, f, func(o *Options) { o.Now = func() time.Time { return explainNow } })
	var read strings.Builder
	for _, c := range calls {
		res := h.call(t, c.tool, c.args)
		if res.IsError {
			t.Fatalf("%s: %s", c.tool, text(res))
		}
		read.WriteString(wire(t, res))
	}
	return read.String()
}

type call = struct {
	tool string
	args map[string]any
}

// Scenario 1: "why did my image update not go live?" A held change still starting with a timeout below the budget,
// an image bump in its diff and a secret in its hook.
func TestAcceptance_HeldStillStartingImageUpdate(t *testing.T) {
	at := t0.Add(time.Minute)
	f := fleet(roster.Entry{Name: "app", LastStatus: events.StatusFailed, LastAt: &at, LastCommit: "4f1c2a9e",
		Held:  &roster.Held{Since: at, Status: events.StatusFailed, Commit: "4f1c2a9e"},
		Hooks: &roster.Hooks{PostDeploy: []string{"curl -H 'Authorization: Bearer " + plantedSecret + "' https://hook.example"}}})
	f.add(events.DeployEvent{ID: 7, Timestamp: at, Stack: "app", Status: events.StatusFailed, Error: stillStartingError, HealthGated: true,
		ChangedFiles: []string{"app/docker-compose.yml"},
		ImageChanges: []events.ServiceImageChange{{Service: "app", Old: "app:1.4", New: "app:1.5"}},
		Diffs:        map[string]string{"app/docker-compose.yml": "-image: app:1.4\n+image: app:1.5\n"}})
	f.states[events.StateHealth] = health.Snapshot{Stacks: map[string]health.StackHealth{
		"app": {Status: health.Starting, Services: []health.ServiceHealth{{Name: "app", Status: health.Starting}}}}}

	read := walk(t, f,
		call{"skipper_overview", nil},
		call{"skipper_stack", map[string]any{"stack": "app"}},
		call{"skipper_explain", map[string]any{"stack": "app"}},
		call{"skipper_deploy", map[string]any{"id": 7}},
	)

	for _, want := range []string{
		"held", "not rolled back", // the state and why the old version is not back
		"deploy_health_check.timeout_seconds", "at least 150", // the key and its budget
		"revert", "commit 4f1c2a9e", "push a fix", // the way out through the repo
		"POST /api/stacks/app/retry", "never retries", // the operator retry, which skipper-mcp does not do
		"app:1.5", // the image update itself
	} {
		if !strings.Contains(strings.ToLower(read), strings.ToLower(want)) {
			t.Errorf("the answer lacks %q", want)
		}
	}
	if !strings.Contains(read, "hook.example") {
		t.Error("the hook was never read, so the secret check proves nothing")
	}
	if strings.Contains(read, plantedSecret) {
		t.Error("the hook's secret reached the client")
	}
}

// Scenario 2: "did last night's rebuild break anything?" A switch whose units failed while the stack phase ran.
func TestAcceptance_NixOSUnitsFailed(t *testing.T) {
	at := t0.Add(time.Minute)
	f := fleet(roster.Entry{Name: "app", LastStatus: events.StatusSuccess, LastAt: &at})
	f.add(events.DeployEvent{ID: 1, Timestamp: at, Stack: "_nixos", Status: events.StatusFailed,
		Error: (&nixos.UnitsFailedError{Unit: "skipper-rebuild-1", Units: []string{"foo.service", "bar.service"}}).Error()})
	f.add(events.DeployEvent{ID: 2, Timestamp: at, Stack: "app", Status: events.StatusSuccess})

	read := walk(t, f,
		call{"skipper_overview", nil},
		call{"skipper_explain", map[string]any{"stack": "app"}},
	)

	for _, want := range []string{"foo.service", "bar.service", "stack phase ran", "nothing_unusual"} {
		if !strings.Contains(read, want) {
			t.Errorf("the answer lacks %q", want)
		}
	}
}
