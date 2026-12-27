package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const laterDocument = "---\nservices:\n  app:\n    restart: always\n"

func TestDeployStack_RefusesANewVersionWithSeveralDocuments(t *testing.T) {
	const image = "services:\n  app:\n    image: nginx:2\n"
	for name, tc := range map[string]struct {
		files map[string]string
		named string // the file the error must name
	}{
		"compose file":  {map[string]string{"docker-compose.yml": image + laterDocument}, "docker-compose.yml"},
		"override":      {map[string]string{"docker-compose.yml": image, "compose.override.yml": "services: {}\n" + laterDocument}, "compose.override.yml"},
		"included file": {map[string]string{"docker-compose.yml": "include: [more.yml]\n" + image, "more.yml": "services: {}\n" + laterDocument}, "more.yml"},
		"extended file": {map[string]string{"docker-compose.yml": "services:\n  app:\n    extends: {file: base.yml, service: app}\n", "base.yml": image + laterDocument}, "base.yml"},
		"broken second": {map[string]string{"docker-compose.yml": image + "---\n: [\n"}, "docker-compose.yml"},
		"empty first":   {map[string]string{"docker-compose.yml": "---\n---\n" + image}, "docker-compose.yml"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, composeOnly(composeWithImage("nginx:1")), tc.files)
			env.stack.Hooks.PreDeploy = []string{"true"}
			recorded := env.state.hashesFor("web")

			err := env.deploy(t)

			if !errors.Is(err, ErrSeveralDocuments) || !strings.Contains(err.Error(), filepath.Join(env.dir, tc.named)) || !strings.Contains(err.Error(), "one document") {
				t.Errorf("err = %v, want ErrSeveralDocuments naming %s", err, tc.named)
			}
			if len(env.runner.calls) != 0 {
				t.Errorf("ran %v, want nothing", env.runner.calls)
			}
			if got := env.state.hashesFor("web"); len(changedFiles(got, recorded)) != 0 {
				t.Errorf("recorded %v, want %v kept", got, recorded)
			}
			if last := env.events[len(env.events)-1]; last.Status != events.StatusFailed {
				t.Errorf("events = %v, want failed last", env.events)
			}
		})
	}
}

func TestDeployStack_DeploysOneDocumentFollowedByNothing(t *testing.T) {
	for name, content := range map[string]string{
		"leading marker":        "---\n" + composeWithImage("nginx:2"),
		"trailing marker":       composeWithImage("nginx:2") + "---\n",
		"comment-only document": composeWithImage("nginx:2") + "---\n# nothing here\n",
		"null document":         composeWithImage("nginx:2") + "---\nnull\n",
		"end marker":            composeWithImage("nginx:2") + "...\n",
	} {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, composeOnly(composeWithImage("nginx:1")), composeOnly(content))

			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}

			assertUps(t, env.ups(), plainUp)
		})
	}
}

// An env_file of include: is no compose file, whatever it looks like.
func TestDeployStack_IgnoresDocumentMarkersInAnIncludedEnvFile(t *testing.T) {
	env := newNetworkEnv(t, composeOnly(composeWithImage("nginx:1")), map[string]string{
		"docker-compose.yml": "include:\n  - {path: more.yml, env_file: more.env}\n" + composeWithImage("nginx:2"),
		"more.yml":           "services: {}\n",
		"more.env":           "A: 1\n---\nB: 2\n",
	})

	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}

	assertUps(t, env.ups(), plainUp)
}

func TestDeployStack_OneDocumentAfterARefusalDeploysAtOnce(t *testing.T) {
	env := newNetworkEnv(t, composeOnly(composeWithImage("nginx:1")), composeOnly(composeWithImage("nginx:2")+laterDocument))
	if err := env.deploy(t); !errors.Is(err, ErrSeveralDocuments) {
		t.Fatalf("err = %v, want ErrSeveralDocuments", err)
	}
	writeFile(t, filepath.Join(env.dir, "docker-compose.yml"), composeWithImage("nginx:2"))

	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}

	assertUps(t, env.ups(), plainUp)
}

// runningWithSeveralDocuments is a stack an earlier release deployed from two documents, at commit old-sha.
func runningWithSeveralDocuments(t *testing.T) (*networkEnv, string) {
	t.Helper()
	running := composeWithImage("nginx:1") + laterDocument
	env := newNetworkEnv(t, composeOnly(running), composeOnly(running))
	d := New(Config{RepoDir: env.baseDir, StateDir: t.TempDir()})
	prep, err := d.prepareStackRun(context.Background(), env.stack, env.baseDir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	env.state.recordStack("web", prep.currentHashes)
	return env, running
}

func TestDeployStack_ARevertAfterARefusalStartsNothingNew(t *testing.T) {
	env, running := runningWithSeveralDocuments(t)
	composePath := filepath.Join(env.dir, "docker-compose.yml")
	writeFile(t, composePath, composeWithImage("nginx:2")+laterDocument)
	if err := env.deploy(t); !errors.Is(err, ErrSeveralDocuments) {
		t.Fatalf("err = %v, want ErrSeveralDocuments", err)
	}
	writeFile(t, composePath, running)

	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}

	// The hold is released as any other: one up of the recorded version, which changes nothing (ADR-0068).
	assertUps(t, env.ups(), plainUp)
	if _, held := env.state.heldFor("web"); held || env.events[len(env.events)-1].Status != events.StatusSkipped {
		t.Errorf("held=%v events=%v, want released and skipped", held, env.events)
	}
}

func TestHealStack_RunningSeveralDocumentsHealsAlsoAfterARefusal(t *testing.T) {
	for name, pending := range map[string]string{"nothing pending": "", "refused push pending": composeWithImage("nginx:2") + laterDocument} {
		t.Run(name, func(t *testing.T) {
			env, running := runningWithSeveralDocuments(t)
			if pending != "" {
				writeFile(t, filepath.Join(env.dir, "docker-compose.yml"), pending)
			}
			stateDir := t.TempDir()
			if err := saveDeployState(stateDir, env.state); err != nil {
				t.Fatal(err)
			}
			applied := restoredFiles(t, env.runner)
			d := New(Config{Runner: env.runner, Outputter: env.runner, CommitReader: env.reader, RepoDir: env.baseDir, StateDir: stateDir})
			cfg := &config.Config{StacksBaseDir: env.baseDir, Stacks: []config.Stack{env.stack}}

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)

			if !ran || err != nil || len(env.ups()) != 1 {
				t.Fatalf("ran=%v err=%v ups=%v, want one up", ran, err, env.ups())
			}
			// A pending change is healed from a restored copy, named by -f; the clone needs none.
			if pending != "" && !slices.Equal(*applied, []string{running}) {
				t.Errorf("applied %q, want the recorded version", *applied)
			}
		})
	}
}

func TestDeployStack_ARepeatedRefusalBacksOffAndIsHeld(t *testing.T) {
	env := newNetworkEnv(t, composeOnly(composeWithImage("nginx:1")), composeOnly(composeWithImage("nginx:2")+laterDocument))
	if err := env.deploy(t); !errors.Is(err, ErrSeveralDocuments) {
		t.Fatalf("err = %v, want ErrSeveralDocuments", err)
	}
	if err := env.deploy(t); !errors.Is(err, ErrHeld) {
		t.Fatalf("err = %v, want ErrHeld while backing off", err)
	}

	for range 5 {
		if h, ok := env.state.heldFor("web"); ok && h.backingOff() {
			h.RetryAt = time.Unix(1, 0) // due now
			env.state.hold("web", h)
		}
		_ = env.deploy(t) // the events are what counts
	}

	failed := 0
	for _, e := range env.events {
		if e.Status == events.StatusFailed {
			failed++
		}
	}
	if failed != preStartHoldAfter || env.events[len(env.events)-1].Status != events.StatusHeld {
		t.Errorf("%d failed events, last %q, want %d and then held", failed, env.events[len(env.events)-1].Status, preStartHoldAfter)
	}

	writeFile(t, filepath.Join(env.dir, "docker-compose.yml"), composeWithImage("nginx:2"))
	if err := env.deploy(t); err != nil {
		t.Fatalf("the fixed file must deploy at once: %v", err)
	}
	assertUps(t, env.ups(), plainUp)
}
