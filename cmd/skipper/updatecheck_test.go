package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/updatecheck"
)

const (
	goodCompose   = "services:\n  pg:\n    image: postgres:16\n"
	brokenCompose = "services: [unterminated"
)

// updateCheckEnv is a discovered stack "db" whose recorded state says postgres:16 runs.
type updateCheckEnv struct {
	cfg   *config.Config
	views stackViews
	ref   *deployerRef
}

func newUpdateCheckEnv(t *testing.T) *updateCheckEnv {
	t.Helper()
	cfg := discoveryConfig(t)
	writeFile(t, filepath.Join(cfg.StateDir, "state.yaml"), "version: 5\nrunning_images:\n  db:\n    pg: postgres:16\n")
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{StateDir: cfg.StateDir, Runner: noopRunner{}, RepoDir: cfg.RepoDir}))
	return &updateCheckEnv{cfg: &cfg, ref: ref, views: stackViews{cfg: &cfg, deployer: ref}}
}

// push writes the compose file of db and runs a deploy over it.
func (e *updateCheckEnv) push(t *testing.T, composeFile string) {
	t.Helper()
	dir := filepath.Join(e.cfg.StacksBaseDir, "db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeFile)
	e.ref.get().DeployAllStacks(context.Background(), e.cfg)
}

func TestUpdateCheck_AConfigErrorKeepsTheTicksAndSendsNothingAgain(t *testing.T) {
	env := newUpdateCheckEnv(t)
	n := testUpdateNotes(t, nil)
	n.cfg, n.stacks, n.pending = env.cfg, env.views.effective, env.views.discoveryPending
	n.running = env.ref.get().CurrentRunningImages
	var alerts []updatecheck.Alert
	var checker *updatecheck.Checker
	checker = updatecheck.New(updatecheck.Config{
		Registry: tagRegistry{"16", "17"},
		Running:  n.running,
		Include:  updateCheckInclude(env.cfg, env.views),
		Notify:   func(a updatecheck.Alert) { alerts = append(alerts, a) },
		OnChange: func() { n.afterCheck(context.Background(), checker.Snapshot(), func() {}) },
	})

	env.push(t, goodCompose)
	checker.RunOnce(context.Background())
	record, ok := n.store.Get("db", "pg")
	if !ok || len(record.Steps) == 0 {
		t.Fatalf("record = %+v, want the steps of a database major", record)
	}
	tick := record.Steps[0].ID
	if err := n.store.SetDone("db", "pg", tick, true); err != nil {
		t.Fatal(err)
	}

	env.push(t, brokenCompose)
	checker.RunOnce(context.Background())
	if _, failed := checker.Snapshot().Failed["db"]["pg"]; !failed {
		t.Errorf("failed = %v, want db/pg while its compose file is broken", checker.Snapshot().Failed)
	}

	env.push(t, goodCompose)
	checker.RunOnce(context.Background())

	if record, _ := n.store.Get("db", "pg"); !slices.Equal(record.Done, []string{tick}) {
		t.Errorf("done = %v, want the tick %q kept", record.Done, tick)
	}
	if len(alerts) != 1 {
		t.Errorf("alerts = %+v, want only the first one", alerts)
	}
}

func TestUpdateCheckInclude(t *testing.T) {
	off := &config.StackUpdateCheck{Enabled: ptr(false)}
	cases := []struct {
		name    string
		compose string // "" for no stack directory
		entry   *config.Stack
		want    bool
		wantErr error
	}{
		{name: "deployable", compose: goodCompose, want: true},
		{name: "opted out", compose: goodCompose, entry: &config.Stack{Name: "db", UpdateCheck: off}},
		{name: "config error", compose: brokenCompose, wantErr: errStackConfig},
		{name: "config error, opted out", compose: brokenCompose, entry: &config.Stack{Name: "db", UpdateCheck: off}},
		{name: "config error, disabled", compose: brokenCompose, entry: &config.Stack{Name: "db", Disabled: true}},
		{name: "disabled", compose: goodCompose, entry: &config.Stack{Name: "db", Disabled: true}},
		{name: "removed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newUpdateCheckEnv(t)
			if tc.entry != nil {
				env.cfg.Stacks = []config.Stack{*tc.entry}
			}
			other := filepath.Join(env.cfg.StacksBaseDir, "web")
			if err := os.MkdirAll(other, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(other, "docker-compose.yml"), goodCompose)
			if tc.compose == "" {
				env.ref.get().DeployAllStacks(context.Background(), env.cfg)
			} else {
				env.push(t, tc.compose)
			}

			got, err := updateCheckInclude(env.cfg, env.views)("db")

			if got != tc.want || err != tc.wantErr { //nolint:errorlint // the exact sentinel, nil included
				t.Errorf("include = %t, %v, want %t, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestBuildUpdateCheck_WaitsForTheFirstDiscovery(t *testing.T) {
	env := newUpdateCheckEnv(t)
	statePath := filepath.Join(env.cfg.StateDir, "update-check.yaml")
	const saved = "notified:\n    db/pg#major: tag:17\n"
	writeFile(t, statePath, saved)
	published := 0
	checker, err := buildUpdateCheck(context.Background(), env.cfg, env.cfg.StateDir, time.Second,
		env.views, env.ref, func() { published++ }, nil)
	if err != nil {
		t.Fatal(err)
	}

	checker.RunOnce(context.Background())

	if data, err := os.ReadFile(statePath); err != nil || string(data) != saved {
		t.Errorf("state = %q, %v, want it untouched", data, err)
	}
	if checker.Snapshot() != nil || published != 0 {
		t.Errorf("snapshot = %+v, published = %d, want nothing before the discovery", checker.Snapshot(), published)
	}

	env.push(t, brokenCompose) // known now, and a broken stack asks no registry
	if !checker.RunOnceIfChanged(context.Background()) || published == 0 {
		t.Errorf("published = %d, want a check after the discovery", published)
	}
	if data, err := os.ReadFile(statePath); err != nil || string(data) != saved {
		t.Errorf("state after the check = %q, %v, want it untouched", data, err)
	}
}
