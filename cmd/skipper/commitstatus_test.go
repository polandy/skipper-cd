package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/commitstatus"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/ui"
)

// fakeGraph is the linear history aaa1, bbb1, bbb2 (oldest first); changed lists what aaa1 changed.
type fakeGraph struct {
	changed []string
	err     error
}

var fakeHistory = []string{"aaa1", "bbb1", "bbb2"}

func (g fakeGraph) HeadCommitSHA(context.Context) (string, error) { return "bbb2", g.err }

func (g fakeGraph) CommitsWithPrefix(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for _, sha := range slices.Backward(fakeHistory) {
		if strings.HasPrefix(sha, prefix) {
			out = append(out, sha)
		}
	}
	return out, nil
}

func (g fakeGraph) FilesChangedBy(_ context.Context, sha string) ([]string, error) {
	if sha != "aaa1" {
		return nil, errors.New("unexpected commit " + sha)
	}
	return g.changed, nil
}

func (g fakeGraph) IsAncestor(_ context.Context, sha, of string) (bool, error) {
	i, j := slices.Index(fakeHistory, sha), slices.Index(fakeHistory, of)
	return i >= 0 && j >= 0 && i <= j, nil
}

type fakeDeployed struct {
	lastRun    *deploy.RunResult
	bases      map[string]string
	tracked    map[string][]string
	images     map[string]map[string]string
	discovered []string
	disabled   []string
	held       map[string]deploy.HeldStack
}

func (d fakeDeployed) LastRun() (deploy.RunResult, bool) {
	if d.lastRun == nil {
		return deploy.RunResult{}, false
	}
	return *d.lastRun, true
}
func (d fakeDeployed) CurrentCommitBases() map[string]string    { return d.bases }
func (d fakeDeployed) CurrentTrackedFiles() map[string][]string { return d.tracked }
func (d fakeDeployed) CurrentRunningImages() map[string]map[string]string {
	return d.images
}
func (d fakeDeployed) CurrentDiscoveredStacks() []string       { return d.discovered }
func (d fakeDeployed) CurrentDisabledStacks() []string         { return d.disabled }
func (d fakeDeployed) HeldStacks() map[string]deploy.HeldStack { return d.held }

// newCommitReader wires a reader over the stacks web (watching /r/web/conf) and db with empty logs and queue.
func newCommitReader(graph commitGraph, deployed fakeDeployed) commitStatusReader {
	return commitStatusReader{
		cfg: &config.Config{StacksBaseDir: "/r", VarsFile: "/r/vars.env", NixOSRebuild: &config.NixOSRebuild{}},
		stacks: func() []config.Stack {
			return []config.Stack{{Name: "web", WatchDirs: []string{"/r/web/conf"}}, {Name: "db"}}
		},
		graph:    graph,
		deployer: deployed,
		queue:    autosync.NewQueue(),
		auditLog: audit.NewLog(""),
		history:  events.NewHistory(""),
		health:   func() health.Snapshot { return health.Snapshot{} },
	}
}

func TestCommitStatusReader_Lookup(t *testing.T) {
	const (
		webCompose = "/r/web/docker-compose.yml"
		dbCompose  = "/r/db/docker-compose.yml"
	)
	complete := &deploy.RunResult{Head: "bbb2"}
	retryAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	applied := func(name string) commitstatus.Stack {
		return commitstatus.Stack{Stack: name, State: commitstatus.Applied}
	}
	record := func(r commitStatusReader, stack string, status events.Status, msg string) {
		r.auditLog.Record(events.DeployEvent{Stack: stack, Status: status, Error: msg})
	}

	tests := []struct {
		name      string
		changed   []string
		deployed  fakeDeployed
		arrange   func(r *commitStatusReader)
		state     commitstatus.State
		abortedBy string
		err       string
		stacks    []commitstatus.Stack
	}{
		{
			name:     "applied through a later commit",
			changed:  []string{webCompose},
			deployed: fakeDeployed{lastRun: complete, bases: map[string]string{"web": "bbb2"}, images: map[string]map[string]string{"web": {"app": "nginx:1"}}},
			arrange: func(r *commitStatusReader) {
				r.health = func() health.Snapshot {
					return health.Snapshot{Stacks: map[string]health.StackHealth{"web": {Status: health.Healthy}}}
				}
			},
			state:  commitstatus.Applied,
			stacks: []commitstatus.Stack{{Stack: "web", State: commitstatus.Applied, Images: map[string]string{"app": "nginx:1"}, Health: health.Healthy}},
		},
		{
			name:    "not looked at by the last run",
			changed: []string{webCompose},
			deployed: fakeDeployed{
				lastRun: &deploy.RunResult{Head: "older"},
			},
			state:  commitstatus.Pending,
			stacks: []commitstatus.Stack{{Stack: "web", State: commitstatus.Pending}},
		},
		{
			name:    "deploying",
			changed: []string{webCompose},
			arrange: func(r *commitStatusReader) {
				r.history.Add(events.DeployEvent{Stack: "web", Status: events.StatusFailed})
				r.history.Add(events.DeployEvent{Stack: "web", Status: events.StatusDeploying})
				r.history.Add(events.DeployEvent{Stack: "db", Status: events.StatusSkipped})
			},
			state:  commitstatus.Deploying,
			stacks: []commitstatus.Stack{{Stack: "web", State: commitstatus.Deploying}},
		},
		{
			name:    "vars_file touches every stack and a heal does not hide the failure",
			changed: []string{"/r/vars.env"},
			deployed: fakeDeployed{
				lastRun: complete,
				bases:   map[string]string{"web": "bbb2"},
				held:    map[string]deploy.HeldStack{"db": {RetryAt: retryAt}},
			},
			arrange: func(r *commitStatusReader) {
				record(*r, "db", events.StatusRolledBack, "boom")
				record(*r, "db", events.StatusHealed, "")
			},
			state: commitstatus.Failed,
			stacks: []commitstatus.Stack{
				{Stack: "db", State: commitstatus.Failed, Status: events.StatusRolledBack, Error: "boom", RetryAt: &retryAt},
				applied("web"),
			},
		},
		{
			name:    "deleted watched file and recorded Dockerfile",
			changed: []string{"/r/web/conf/gone.yml", "/r/db/Dockerfile"},
			deployed: fakeDeployed{
				lastRun: complete,
				bases:   map[string]string{"web": "bbb2", "db": "aaa1"},
				tracked: map[string][]string{"db": {"/r/db/Dockerfile"}},
			},
			state:  commitstatus.Applied,
			stacks: []commitstatus.Stack{applied("db"), applied("web")},
		},
		{
			name:     "queued and blocked",
			changed:  []string{"/r/vars.env"},
			deployed: fakeDeployed{lastRun: complete},
			arrange: func(r *commitStatusReader) {
				r.queue.Mark("web", nil, "blocked by db")
				r.queue.Mark("db", nil, "global")
			},
			state: commitstatus.Failed,
			stacks: []commitstatus.Stack{
				{Stack: "db", State: commitstatus.Queued, Reason: "global"},
				{Stack: "web", State: commitstatus.Blocked, Reason: "blocked by db"},
			},
		},
		{
			name:     "discovered stack with a config error",
			changed:  []string{"/r/broken/docker-compose.yml"},
			deployed: fakeDeployed{lastRun: complete, discovered: []string{"web", "db", "broken"}},
			state:    commitstatus.Failed,
			stacks:   []commitstatus.Stack{{Stack: "broken", State: commitstatus.Failed}},
		},
		{
			name:     "disabled stack",
			changed:  []string{"/r/broken/docker-compose.yml"},
			deployed: fakeDeployed{lastRun: complete, discovered: []string{"broken"}, disabled: []string{"broken"}},
			state:    commitstatus.NoChange,
			stacks:   []commitstatus.Stack{},
		},
		{
			name:    "run aborted by the nixos rebuild",
			changed: []string{"/r/flake.nix"},
			deployed: fakeDeployed{
				lastRun: &deploy.RunResult{Head: "bbb2", AbortedBy: deploy.NixosStateKey},
				tracked: map[string][]string{deploy.NixosStateKey: {"/r/flake.nix"}},
			},
			arrange: func(r *commitStatusReader) {
				record(*r, deploy.NixosStateKey, events.StatusFailed, "rebuild broke")
			},
			state:     commitstatus.Failed,
			abortedBy: deploy.NixosStateKey,
			err:       "rebuild broke",
			stacks:    []commitstatus.Stack{{Stack: deploy.NixosStateKey, State: commitstatus.Failed, Reason: "the run was stopped by " + deploy.NixosStateKey}},
		},
		{
			name:    "nixos rebuild done",
			changed: []string{"/r/flake.nix"},
			deployed: fakeDeployed{
				lastRun: complete,
				tracked: map[string][]string{deploy.NixosStateKey: {"/r/flake.nix"}},
			},
			state:  commitstatus.Applied,
			stacks: []commitstatus.Stack{applied(deploy.NixosStateKey)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCommitReader(fakeGraph{changed: tt.changed}, tt.deployed)
			if tt.arrange != nil {
				tt.arrange(&r)
			}
			got, err := r.lookup(context.Background(), "aaa")
			if err != nil {
				t.Fatal(err)
			}
			want := commitstatus.Status{Commit: "aaa1", Head: "bbb2", State: tt.state, AbortedBy: tt.abortedBy, Error: tt.err, Stacks: tt.stacks}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("lookup = %+v, want %+v", got, want)
			}
		})
	}
}

func TestCommitStatusReader_UnresolvedPrefix(t *testing.T) {
	r := newCommitReader(fakeGraph{}, fakeDeployed{})

	got, err := r.lookup(context.Background(), "ccc")
	want := commitstatus.Status{Commit: "ccc", State: commitstatus.Unknown, Head: "bbb2", Stacks: []commitstatus.Stack{}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("unknown prefix = %+v, %v, want %+v", got, err, want)
	}

	_, err = r.lookup(context.Background(), "bbb")
	var ambiguous *ui.AmbiguousCommitError
	if !errors.As(err, &ambiguous) || !slices.Equal(ambiguous.Matches, []string{"bbb2", "bbb1"}) {
		t.Errorf("ambiguous prefix err = %v, want both bbb commits", err)
	}

	unreadable := errors.New("no clone")
	r.graph = fakeGraph{err: unreadable}
	if _, err = r.lookup(context.Background(), "aaa"); !errors.Is(err, unreadable) {
		t.Errorf("unreadable clone err = %v, want %v", err, unreadable)
	}
}

func TestRegisterCommitRoute_ServesTheLookup(t *testing.T) {
	r := newCommitReader(fakeGraph{}, fakeDeployed{})
	mux := http.NewServeMux()
	registerCommitRoute(mux, r.lookup)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/commits/ccccccc", nil))

	const want = `{"commit":"ccccccc","state":"unknown","head":"bbb2","stacks":[]}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Errorf("GET commit = %d %s, want 200 %s", rec.Code, got, want)
	}
}
