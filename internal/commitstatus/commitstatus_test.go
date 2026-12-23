package commitstatus

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
)

func TestInputs_Touches(t *testing.T) {
	in := Inputs{Files: []string{"/r/web/docker-compose.yml"}, Dirs: []string{"/r/web/conf/"}}
	for _, tc := range []struct {
		name    string
		in      Inputs
		changed []string
		want    bool
	}{
		{"nothing changed", in, nil, false},
		{"input file among others", in, []string{"/r/x", "/r/web/docker-compose.yml"}, true},
		{"below input dir", in, []string{"/r/web/conf/a/b.yml"}, true},
		{"sibling sharing the prefix", in, []string{"/r/web/conf-old/b.yml"}, false},
		{"unrelated file", in, []string{"/r/web/README.md"}, false},
		{"empty inputs", Inputs{}, []string{"/r/web/docker-compose.yml"}, false},
	} {
		if got := tc.in.Touches(tc.changed); got != tc.want {
			t.Errorf("%s: Touches = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEvaluate(t *testing.T) {
	waiting, complete := Run{}, Run{Covers: true}
	applied := Facts{Applied: true}
	failed := Facts{Status: events.StatusFailed, Error: "boom"}
	for _, tc := range []struct {
		name    string
		run     Run
		touched []Facts
		want    State
		stacks  []State
	}{
		{"not synced, nothing touched", waiting, nil, Pending, nil},
		{"nothing touched", complete, nil, NoChange, nil},
		{"applied despite an older failure", complete, []Facts{{Applied: true, Status: events.StatusFailed}, applied}, Applied, []State{Applied, Applied}},
		{"applied and not looked at", waiting, []Facts{applied, {}}, Pending, []State{Applied, Pending}},
		{"rolled back", complete, []Facts{applied, {Status: events.StatusRolledBack}}, Failed, []State{Applied, Failed}},
		{"failed and deploying", complete, []Facts{failed, {Deploying: true}}, Deploying, []State{Failed, Deploying}},
		{"queued", complete, []Facts{applied, {Queued: true}}, Pending, []State{Applied, Queued}},
		{"blocked", complete, []Facts{{Queued: true, Blocked: true}}, Failed, []State{Blocked}},
		{"old failure before the run", waiting, []Facts{failed}, Pending, []State{Pending}},
		{"run aborted by nixos", Run{Covers: true, AbortedBy: "_nixos"}, []Facts{applied, {}}, Failed, []State{Applied, Failed}},
		{"run aborted, nothing touched", Run{Covers: true, AbortedBy: "_config"}, nil, Failed, nil},
	} {
		got := Evaluate("c1", "h1", tc.run, tc.touched)
		var stacks []State
		for _, s := range got.Stacks {
			stacks = append(stacks, s.State)
		}
		if got.State != tc.want || !slices.Equal(stacks, tc.stacks) || got.Commit != "c1" || got.Head != "h1" {
			t.Errorf("%s: got %s %v for %s at %s, want %s %v", tc.name, got.State, stacks, got.Commit, got.Head, tc.want, tc.stacks)
		}
	}
}

func TestEvaluate_JSONShape(t *testing.T) {
	retry := time.Date(2026, 1, 2, 5, 4, 5, 0, time.FixedZone("", 2*60*60))
	for _, tc := range []struct {
		run     Run
		touched []Facts
		want    string
	}{
		{Run{Covers: true}, nil, `{"commit":"c1","state":"no_change","head":"c1","stacks":[]}`},
		{Run{Covers: true}, []Facts{{Stack: "a", Applied: true, Error: "old", RetryAt: retry, Images: map[string]string{"web": "nginx:1"}, Health: "healthy"}},
			`{"commit":"c1","state":"applied","head":"c1","stacks":[{"stack":"a","state":"applied","images":{"web":"nginx:1"},"health":"healthy"}]}`},
		{Run{Covers: true}, []Facts{{Stack: "a", Status: events.StatusFailed, Error: "boom", RetryAt: retry}},
			`{"commit":"c1","state":"failed","head":"c1","stacks":[{"stack":"a","state":"failed","status":"failed","error":"boom","retry_at":"2026-01-02T03:04:05Z"}]}`},
		{Run{Covers: true, AbortedBy: "_nixos", Error: "eval"}, []Facts{{Stack: "a"}},
			`{"commit":"c1","state":"failed","head":"c1","aborted_by":"_nixos","error":"eval","stacks":[{"stack":"a","state":"failed","reason":"the run was stopped by _nixos"}]}`},
		{Run{Covers: true}, []Facts{{Stack: "a", Queued: true, Reason: "autosync is paused"}},
			`{"commit":"c1","state":"pending","head":"c1","stacks":[{"stack":"a","state":"queued","reason":"autosync is paused"}]}`},
		{Run{Covers: true}, []Facts{{Stack: "a", Queued: true, Blocked: true, Reason: "dependency db failed"}},
			`{"commit":"c1","state":"failed","head":"c1","stacks":[{"stack":"a","state":"blocked","reason":"dependency db failed"}]}`},
		{Run{AbortedBy: "_nixos", Error: "eval"}, []Facts{{Stack: "a"}},
			`{"commit":"c1","state":"pending","head":"c1","stacks":[{"stack":"a","state":"pending"}]}`},
	} {
		got, err := json.Marshal(Evaluate("c1", "c1", tc.run, tc.touched))
		if err != nil || string(got) != tc.want {
			t.Errorf("JSON = %s (err %v), want %s", got, err, tc.want)
		}
	}
}
