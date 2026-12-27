package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	// failOn names the one call that returns err: head, prefix, files or "ancestor of <commit>".
	failOn string
}

func (g fakeGraph) fail(call string) error {
	if g.failOn != call {
		return nil
	}
	return g.err
}

var fakeHistory = []string{"aaa1", "bbb1", "bbb2"}

func (g fakeGraph) HeadCommitSHA(context.Context) (string, error) { return "bbb2", g.fail("head") }

func (g fakeGraph) CommitsWithPrefix(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for _, sha := range slices.Backward(fakeHistory) {
		if strings.HasPrefix(sha, prefix) {
			out = append(out, sha)
		}
	}
	return out, g.fail("prefix")
}

func (g fakeGraph) FilesChangedBy(_ context.Context, sha string) ([]string, error) {
	if sha != "aaa1" {
		return nil, errors.New("unexpected commit " + sha)
	}
	return g.changed, g.fail("files")
}

func (g fakeGraph) IsAncestor(_ context.Context, sha, of string) (bool, error) {
	i, j := slices.Index(fakeHistory, sha), slices.Index(fakeHistory, of)
	return i >= 0 && j >= 0 && i <= j, g.fail("ancestor of " + of)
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
			name:    "a deploy that ended is not deploying",
			changed: []string{webCompose},
			arrange: func(r *commitStatusReader) {
				r.history.Add(events.DeployEvent{Stack: "web", Status: events.StatusDeploying})
				r.history.Add(events.DeployEvent{Stack: "web", Status: events.StatusFailed})
			},
			state:  commitstatus.Pending,
			stacks: []commitstatus.Stack{{Stack: "web", State: commitstatus.Pending}},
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
}

func TestCommitStatusReader_GitErrors(t *testing.T) {
	unreadable := errors.New("no clone")
	deployed := fakeDeployed{lastRun: &deploy.RunResult{Head: "bbb2"}, bases: map[string]string{"web": "bbb1"}}

	// "ancestor of bbb2" asks about the last run, "ancestor of bbb1" about the stack's base.
	for _, call := range []string{"head", "prefix", "files", "ancestor of bbb2", "ancestor of bbb1"} {
		t.Run(call, func(t *testing.T) {
			graph := fakeGraph{changed: []string{"/r/web/docker-compose.yml"}, err: unreadable, failOn: call}

			_, err := newCommitReader(graph, deployed).lookup(context.Background(), "aaa")

			if !errors.Is(err, unreadable) {
				t.Errorf("err = %v, want %v", err, unreadable)
			}
		})
	}
}

// Nothing is recorded for a stack that never deployed, so the clone's compose file has to name its inputs.
func TestCommitStatusReader_UnrecordedComposeReferences(t *testing.T) {
	base := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(base, "web", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("docker-compose.yml", "include:\n  - extra.yml\nservices:\n  app:\n    build: ./app\n")
	included := write("extra.yml", "services: {}\n")
	dockerfile := write("app/Dockerfile", "FROM scratch\n")
	override := write("docker-compose.override.yml", "include:\n  - more.yml\nservices:\n  job:\n    build: ./job\n")
	overrideIncluded := write("more.yml", "services: {}\n")
	overrideDockerfile := write("job/Dockerfile", "FROM scratch\n")

	for name, changed := range map[string]string{
		"Dockerfile": dockerfile, "included file": included,
		"override": override, "file the override includes": overrideIncluded, "Dockerfile the override names": overrideDockerfile,
	} {
		t.Run(name, func(t *testing.T) {
			r := newCommitReader(fakeGraph{changed: []string{changed}}, fakeDeployed{lastRun: &deploy.RunResult{Head: "bbb2"}})
			r.cfg.StacksBaseDir = base

			got, err := r.lookup(context.Background(), "aaa")

			want := []commitstatus.Stack{{Stack: "web", State: commitstatus.Failed}}
			if err != nil || got.State != commitstatus.Failed || !reflect.DeepEqual(got.Stacks, want) {
				t.Errorf("lookup = %+v, %v, want web failed", got, err)
			}
		})
	}

	t.Run("override with a project directory", func(t *testing.T) {
		r := newCommitReader(fakeGraph{changed: []string{override}}, fakeDeployed{lastRun: &deploy.RunResult{Head: "bbb2"}, discovered: []string{"web"}})
		r.cfg.StacksBaseDir = base
		r.stacks = func() []config.Stack { return []config.Stack{{Name: "web", ProjectDirectory: "/srv/web"}} }

		got, err := r.lookup(context.Background(), "aaa")

		if err != nil || got.State != commitstatus.NoChange {
			t.Errorf("lookup = %+v, %v, want no_change: compose loads no override", got, err)
		}
	})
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

func TestRegisterCommitRoute_CapsConcurrentLookups(t *testing.T) {
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	registerCommitRoute(mux, func(context.Context, string) (commitstatus.Status, error) {
		if calls.Add(1) <= maxCommitLookups {
			entered <- struct{}{}
			<-release
		}
		return commitstatus.Status{}, nil
	})
	serve := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/commits/ccccccc", nil))
		return rec
	}
	var held sync.WaitGroup
	for range maxCommitLookups {
		held.Go(func() { serve() })
		<-entered
	}

	rec := serve()
	close(release)
	held.Wait()

	const want = `{"error":"too many concurrent commit lookups; retry shortly"}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusTooManyRequests || got != want || rec.Header().Get("Retry-After") == "" {
		t.Errorf("lookup over the cap = %d %s (Retry-After %q), want 429 %s", rec.Code, got, rec.Header().Get("Retry-After"), want)
	}
}
