package deploy

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

func TestDeployAllStacks_RunEndHookFollowsPostRunHook(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"alpha"}, nil)
	var calls []string
	d := New(Config{
		Runner:      &recordingRunner{},
		RepoDir:     repoDir,
		StateDir:    t.TempDir(),
		PostRunHook: func() { calls = append(calls, "post") },
		RunEndHook:  func() { calls = append(calls, "end") },
	})

	d.DeployAllStacks(context.Background(), cfg)

	if want := []string{"post", "end"}; !slices.Equal(calls, want) {
		t.Errorf("hook calls = %v, want %v", calls, want)
	}
}

func TestDeployAllStacks_RunEndHookFiresOnAbortedRun(t *testing.T) {
	tests := []struct {
		name string
		cfg  func(t *testing.T) (string, *config.Config)
	}{
		{"unreadable vars_file", func(t *testing.T) (string, *config.Config) {
			repoDir, cfg := discoveryRepo(t, []string{"alpha"}, nil)
			cfg.VarsFile = filepath.Join(t.TempDir(), "missing.env")
			return repoDir, cfg
		}},
		{"stack discovery failure", func(t *testing.T) (string, *config.Config) {
			repoDir, cfg := discoveryRepo(t, []string{"alpha"}, nil)
			writeFile(t, filepath.Join(repoDir, "stacks", "skipper.yaml"), "stacks: {}\n")
			return repoDir, cfg
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoDir, cfg := tt.cfg(t)
			var post, end int
			d := New(Config{
				Runner:      &recordingRunner{},
				RepoDir:     repoDir,
				StateDir:    t.TempDir(),
				PostRunHook: func() { post++ },
				RunEndHook:  func() { end++ },
			})

			d.DeployAllStacks(context.Background(), cfg)

			if post != 0 {
				t.Fatalf("PostRunHook ran %d times; the case no longer aborts the run", post)
			}
			if end != 1 {
				t.Errorf("RunEndHook ran %d times, want 1", end)
			}
		})
	}
}

// cancelDuringUp makes the first `up` cancel the run, as shutdown does once the drain has timed out.
func cancelDuringUp(r *recordingRunner) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	r.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			cancel()
			return context.Canceled
		}
		return nil
	}
	return ctx
}

// The stacks behind the interrupted one were never looked at, so they must not be reported as failed.
func TestDeployAllStacks_CancelledRunEmitsNothingForRemainingStacks(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"a", "b", "c"}, nil)
	r := &recordingRunner{}
	var got []string
	d := New(Config{Runner: r, RepoDir: repoDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		got = append(got, e.Stack+" "+string(e.Status))
	}})
	d.DeployAllStacks(context.Background(), cfg)
	writeFile(t, filepath.Join(repoDir, "stacks", "a", "docker-compose.yml"), composeWithImage("nginx:1.26"))
	got = nil

	d.DeployAllStacks(cancelDuringUp(r), cfg)

	if want := []string{"a deploying", "a failed"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// A cancelled first run records nothing, so its resume does not refresh images either (ADR-0051).
func TestDeployAllStacks_CancelledBootstrapRunLeavesStateEmpty(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"a", "b"}, nil)
	r := &recordingRunner{}
	d := New(Config{Runner: r, RepoDir: repoDir, StateDir: t.TempDir(), CommitReader: &fakeCommitReader{}})

	d.DeployAllStacks(cancelDuringUp(r), cfg)

	assertCommandCalled(t, r.calls, "up")
	state, err := loadPersistedDeployState(d.stateDir, repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if !state.isEmpty() {
		t.Errorf("state = %+v, want empty after a cancelled bootstrap run", state)
	}
}
