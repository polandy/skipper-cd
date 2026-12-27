package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

var (
	plainUp    = []string{"compose", "up", "-d", "--remove-orphans"}
	recreateUp = []string{"compose", "up", "-d", "--remove-orphans", "--force-recreate"}
)

// composeWithNetworks is a one-service stack with the given top-level networks block.
func composeWithNetworks(image, networks string) string {
	return composeWithImage(image) + networks
}

func subnet(cidr string) string {
	return fmt.Sprintf("networks:\n  default:\n    ipam:\n      config:\n        - subnet: %s\n", cidr)
}

// networkEnv is stack "web", deployed at commit old-sha from the before files and now at the after files.
type networkEnv struct {
	dir     string
	baseDir string
	runner  *recordingRunner
	reader  *fakeCommitReader
	state   *persistedState
	stack   config.Stack
	events  []events.DeployEvent
	config  func(*Config) // further deployer settings
}

func newNetworkEnv(t *testing.T, before, after map[string]string) *networkEnv {
	t.Helper()
	baseDir := t.TempDir()
	env := &networkEnv{
		baseDir: baseDir,
		dir:     filepath.Join(baseDir, "web"),
		runner:  &recordingRunner{},
		reader:  &fakeCommitReader{files: map[string][]byte{}},
		state:   newEmptyState(),
		stack:   config.Stack{Name: "web"},
	}
	if err := os.MkdirAll(env.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	env.commit("old-sha", before)
	for name, content := range after {
		writeFile(t, filepath.Join(env.dir, name), content)
	}
	env.state.LastDeployedCommit = "old-sha"
	env.state.Stacks["web"] = stackFileHashes{filepath.Join(env.dir, "docker-compose.yml"): "old"}
	return env
}

// commit makes files readable at sha.
func (env *networkEnv) commit(sha string, files map[string]string) {
	for name, content := range files {
		env.reader.files[sha+":"+filepath.Join(env.dir, name)] = []byte(content)
	}
}

func (env *networkEnv) deploy(t *testing.T) error {
	t.Helper()
	cfg := Config{
		Runner:       env.runner,
		Outputter:    env.runner,
		CommitReader: env.reader,
		RepoDir:      env.baseDir,
		StateDir:     t.TempDir(),
		EventSink:    func(e events.DeployEvent) { env.events = append(env.events, e) },
	}
	if env.config != nil {
		env.config(&cfg)
	}
	d := New(cfg)
	return d.deployStackIfChanged(context.Background(), env.stack, env.baseDir, "", nil, env.state)
}

// ups returns the argv of every recorded up.
func (env *networkEnv) ups() [][]string {
	var out [][]string
	for _, c := range upCalls(env.runner.calls) {
		out = append(out, c.args)
	}
	return out
}

func assertUps(t *testing.T, got [][]string, want ...[]string) {
	t.Helper()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("up calls = %v, want %v", got, want)
	}
}

func composeOnly(content string) map[string]string {
	return map[string]string{"docker-compose.yml": content}
}

func TestDeployStack_ChangedOwnNetworkRecreatesContainers(t *testing.T) {
	const named = "networks:\n  back:\n    driver_opts: {mtu: %q}\n"
	const included = "include: [net.yml]\nservices:\n  app:\n    image: nginx:1\n"
	tests := map[string]struct{ before, after map[string]string }{
		"changed subnet": {
			composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))),
			composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))),
		},
		"default network configured for the first time": {
			composeOnly(composeWithImage("nginx:1")),
			composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))),
		},
		"default network configuration dropped": {
			composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))),
			composeOnly(composeWithImage("nginx:1")),
		},
		"named network": {
			composeOnly(composeWithNetworks("nginx:1", fmt.Sprintf(named, "1400"))),
			composeOnly(composeWithNetworks("nginx:1", fmt.Sprintf(named, "1500"))),
		},
		"network of an included file": {
			map[string]string{"docker-compose.yml": included, "net.yml": subnet("10.1.0.0/24")},
			map[string]string{"docker-compose.yml": included, "net.yml": subnet("10.2.0.0/24")},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, tt.before, tt.after)
			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}
			assertUps(t, env.ups(), recreateUp)
			for _, c := range env.runner.calls {
				if slices.Contains(c.args, "down") || slices.Contains(c.args, "-v") || slices.Contains(c.args, "--volumes") || slices.Contains(c.args, "--renew-anon-volumes") {
					t.Errorf("a network change must not remove volumes, got %v", c.args)
				}
			}
		})
	}
}

func TestDeployStack_UnchangedNetworkRecreatesNothing(t *testing.T) {
	const external = "networks:\n  proxy:\n    external: true\n    name: %s\n"
	tests := map[string]struct{ before, after string }{
		"no networks block": {composeWithImage("nginx:1"), composeWithImage("nginx:2")},
		"same subnet": {
			composeWithNetworks("nginx:1", subnet("10.1.0.0/24")),
			composeWithNetworks("nginx:2", subnet("10.1.0.0/24")),
		},
		"only the notation changed": {
			composeWithNetworks("nginx:1", subnet("10.1.0.0/24")),
			composeWithNetworks("nginx:2", "networks:\n  # the stack's own\n  default: {ipam: {config: [{subnet: \"10.1.0.0/24\"}]}}\n"),
		},
		"empty default network declared": {
			composeWithImage("nginx:1"),
			composeWithNetworks("nginx:2", "networks:\n  default:\n"),
		},
		"external network changed": {
			composeWithNetworks("nginx:1", fmt.Sprintf(external, "a")),
			composeWithNetworks("nginx:2", fmt.Sprintf(external, "b")),
		},
		"network added": {
			composeWithImage("nginx:1"),
			composeWithNetworks("nginx:2", "networks:\n  back:\n    internal: true\n"),
		},
		"literal replaced by a variable with the same value": {
			composeWithNetworks("nginx:1", subnet("10.1.0.0/24")),
			composeWithNetworks("nginx:2", subnet("${UNSET_SUBNET:-10.1.0.0/24}")),
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, composeOnly(tt.before), composeOnly(tt.after))
			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}
			assertUps(t, env.ups(), plainUp)
		})
	}
}

func TestDeployStack_NetworkChangedThroughEnvFileRecreatesContainers(t *testing.T) {
	compose := composeWithNetworks("nginx:1", subnet("${SUBNET}"))
	tests := map[string]struct {
		oldEnv, newEnv string
		want           []string
	}{
		"value used by the network": {"SUBNET=10.1.0.0/24\n", "SUBNET=10.2.0.0/24\n", recreateUp},
		"another value":             {"SUBNET=10.1.0.0/24\nTZ=UTC\n", "SUBNET=10.1.0.0/24\nTZ=CET\n", plainUp},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t,
				map[string]string{"docker-compose.yml": compose, "net.env": tt.oldEnv},
				map[string]string{"docker-compose.yml": compose, "net.env": tt.newEnv})
			env.stack.EnvFiles = []string{filepath.Join(env.dir, "net.env")}
			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}
			assertUps(t, env.ups(), tt.want)
		})
	}
}

// Without the deployed revision a change cannot be told, so nothing healthy is restarted on a guess.
func TestDeployStack_UnreadableDeployedNetworksKeepPlainUp(t *testing.T) {
	env := newNetworkEnv(t, nil, composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))))
	var err error
	out := captureLogAt(t, -4, func(t *testing.T) { err = env.deploy(t) })
	if err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), plainUp)
	if !strings.Contains(out, "could not compare the stack's networks") {
		t.Errorf("expected the skipped comparison logged, got %s", out)
	}
}

// The rollback changes the network back, so its up needs new containers as much as the deploy's.
func TestDeployStack_RollbackOfNetworkChangeRecreatesContainers(t *testing.T) {
	env := newNetworkEnv(t,
		composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))),
		composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))))
	env.runner.failFn = func(_ string, args []string) error {
		if isDeployUp(args) {
			return errors.New("new version failed to start")
		}
		return nil
	}
	if err := env.deploy(t); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected ErrRolledBack, got %v", err)
	}
	ups := env.ups()
	if len(ups) != 2 {
		t.Fatalf("expected deploy + rollback up, got %v", ups)
	}
	if !slices.Contains(ups[1], "--force-recreate") {
		t.Errorf("rollback up = %v, want --force-recreate", ups[1])
	}
}

// Replacing the network stops every container, so a canary would have no old version to stand beside.
func TestDeployStack_NetworkChangeReplacesRolloutWithRecreate(t *testing.T) {
	env := newNetworkEnv(t,
		composeOnly(rolloutCompose+subnet("10.1.0.0/24")),
		composeOnly(rolloutCompose+subnet("10.2.0.0/24")))
	env.stack.Rollout = &config.Rollout{Services: []string{"web"}}
	env.runner.outputFn = func(_ int, args []string) ([]byte, error) {
		if slices.Contains(args, "ps") {
			return psArray(cl("w1", "web", "healthy")), nil
		}
		return nil, nil
	}
	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), append(slices.Clone(recreateUp), "--", "db", "web"))
	webRead := slices.ContainsFunc(env.runner.outputCalls, func(c runCall) bool {
		return slices.Contains(c.args, "ps") && slices.Equal(afterDashes(c.args), []string{"web"})
	})
	if !webRead {
		t.Error("the deploy must wait for web's own health after the ups")
	}
}

// attempt runs one deploy with the clone at files, committed as sha; fail names the compose subcommand that fails ("" for none).
func (env *networkEnv) attempt(t *testing.T, sha string, files map[string]string, fail string) error {
	t.Helper()
	env.reader.head = sha
	env.commit(sha, files)
	for name, content := range files {
		writeFile(t, filepath.Join(env.dir, name), content)
	}
	env.runner.calls = nil
	env.runner.errOnCommand = fail
	if h, ok := env.state.heldFor("web"); ok {
		h.RetryAt = time.Unix(1, 0) // due, so the same inputs are tried again like by an operator's retry
		env.state.hold("web", h)
	}
	return env.deploy(t)
}

// A failed version left running still holds its network, whatever fails or is reverted after it.
func TestDeployStack_NetworkOfVersionLeftRunningIsRemembered(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	leftRunning := composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24")))
	fix := composeOnly(composeWithNetworks("nginx:2", subnet("10.1.0.0/24")))
	setup := func(t *testing.T) *networkEnv {
		t.Helper()
		env := newNetworkEnv(t, recorded, recorded)
		env.recordCurrent(t)
		env.state.recordImages("web", serviceImageByName{"app": "nginx:1"})
		env.stack.Rollback = rollbackPolicy(config.RollbackNever)
		if err := env.attempt(t, "a-sha", leftRunning, "up"); !errors.Is(err, ErrNewVersionFailed) {
			t.Fatalf("setup: want the failed version left running, got %v", err)
		}
		return env
	}

	t.Run("fix", func(t *testing.T) {
		env := setup(t)
		if err := env.attempt(t, "b-sha", fix, ""); err != nil {
			t.Fatal(err)
		}
		assertUps(t, env.ups(), recreateUp)
	})
	t.Run("plain revert", func(t *testing.T) {
		env := setup(t)
		if err := env.attempt(t, "b-sha", recorded, ""); err != nil {
			t.Fatal(err)
		}
		assertUps(t, env.ups(), recreateUp)
	})
	t.Run("retry after a failure before start", func(t *testing.T) {
		env := setup(t)
		if err := env.attempt(t, "b-sha", fix, "pull"); err == nil {
			t.Fatal("setup: the pull must fail")
		}
		if err := env.attempt(t, "b-sha", fix, ""); err != nil {
			t.Fatal(err)
		}
		assertUps(t, env.ups(), recreateUp)
	})
	t.Run("revert after a failure before start", func(t *testing.T) {
		env := setup(t)
		if err := env.attempt(t, "b-sha", fix, "pull"); err == nil {
			t.Fatal("setup: the pull must fail")
		}
		if err := env.attempt(t, "c-sha", recorded, ""); err != nil {
			t.Fatal(err)
		}
		assertUps(t, env.ups(), recreateUp)
	})
	t.Run("next deploy after the fix", func(t *testing.T) {
		env := setup(t)
		if err := env.attempt(t, "b-sha", fix, ""); err != nil {
			t.Fatal(err)
		}
		env.state.advanceCommitBases("b-sha")
		next := composeOnly(composeWithNetworks("nginx:3", subnet("10.1.0.0/24")))
		if err := env.attempt(t, "c-sha", next, ""); err != nil {
			t.Fatal(err)
		}
		assertUps(t, env.ups(), plainUp)
	})
}

// A failed converge may have put the recorded network back, so the one left running before it is a change again.
func TestDeployStack_FailedConvergeMakesTheRecordedNetworkPossibleAgain(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	leftRunning := composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24")))
	env := newNetworkEnv(t, recorded, recorded)
	env.recordCurrent(t)
	env.stack.Rollback = rollbackPolicy(config.RollbackNever)
	env.stack.Hooks.PostDeploy = []string{"hook"}
	// The up succeeds and only the hook fails, so a-sha alone is known to run.
	if err := env.attempt(t, "a-sha", leftRunning, "hook"); !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("setup: want a failed version left running, got %v", err)
	}
	if got := env.state.possiblyRunningCommits("web"); !slices.Equal(got, []string{"a-sha"}) {
		t.Fatalf("setup: possibly running = %v, want only a-sha", got)
	}
	if err := env.attempt(t, "b-sha", recorded, "up"); !errors.Is(err, errReleaseConverge) {
		t.Fatalf("setup: want the converge to fail, got %v", err)
	}
	assertUps(t, env.ups(), recreateUp)

	next := composeOnly(composeWithNetworks("nginx:2", subnet("10.2.0.0/24")))
	if err := env.attempt(t, "c-sha", next, ""); err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), recreateUp)
}

func TestDeployStack_RevertOfRolledBackNetworkChangeRecreatesNothing(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	env := newNetworkEnv(t, recorded, recorded)
	env.recordCurrent(t)
	env.stack.Hooks.PostDeploy = []string{"false"}
	env.runner.failFn = func(_ string, args []string) error {
		if !slices.Contains(args, "compose") {
			return errors.New("hook failed")
		}
		return nil
	}
	changed := composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24")))
	if err := env.attempt(t, "a-sha", changed, ""); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("setup: want a rollback, got %v", err)
	}
	if err := env.attempt(t, "b-sha", recorded, ""); err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), plainUp)
}

// An up that failed, or was cut short by a shutdown, may or may not have replaced the network.
func TestDeployStack_FailedUpLeavesBothVersionsPossiblyRunning(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	env := newNetworkEnv(t, recorded, recorded)
	env.recordCurrent(t)
	changed := composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24")))
	if err := env.attempt(t, "a-sha", changed, "up"); err == nil {
		t.Fatal("setup: the up must fail")
	}
	if got, want := env.state.possiblyRunningCommits("web"), []string{"old-sha", "a-sha"}; !slices.Equal(got, want) {
		t.Errorf("possibly running = %v, want %v", got, want)
	}
}

// recordCurrent records the clone's inputs as deployed.
func (env *networkEnv) recordCurrent(t *testing.T) {
	t.Helper()
	prep, err := New(Config{}).prepareStackRun(context.Background(), env.stack, env.baseDir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	env.state.recordStack("web", prep.currentHashes)
}

func TestHealStack_RecreatesContainersAfterAFailedRollbackOfANetworkChange(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	for name, tt := range map[string]struct {
		running []string
		want    bool
	}{
		"failed rollback":     {[]string{"old-sha", "failed-sha"}, true},
		"successful rollback": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, recorded, recorded)
			env.recordCurrent(t)
			failed := composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))
			env.commit("failed-sha", composeOnly(failed))
			writeFile(t, filepath.Join(env.dir, "docker-compose.yml"), failed)
			if tt.running != nil {
				env.state.PossiblyRunning = map[string][]string{"web": tt.running}
			}
			stateDir := t.TempDir()
			if err := saveDeployState(stateDir, env.state); err != nil {
				t.Fatal(err)
			}
			d := New(Config{Runner: env.runner, Outputter: env.runner, CommitReader: env.reader, RepoDir: env.baseDir, StateDir: stateDir})
			cfg := &config.Config{StacksBaseDir: env.baseDir, Stacks: []config.Stack{env.stack}}

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)
			if err != nil || !ran {
				t.Fatalf("ran=%v err=%v, want a heal", ran, err)
			}
			ups := env.ups()
			if len(ups) != 1 {
				t.Fatalf("up calls = %v, want one", ups)
			}
			if got := slices.Contains(ups[0], "--force-recreate"); got != tt.want {
				t.Errorf("heal up = %v, want --force-recreate: %v", ups[0], tt.want)
			}
			healed, err := loadPersistedDeployState(stateDir, env.baseDir)
			if err != nil {
				t.Fatal(err)
			}
			if got := healed.possiblyRunningCommits("web"); !slices.Equal(got, []string{"old-sha"}) {
				t.Errorf("possibly running after the heal = %v, want the deployed version", got)
			}
		})
	}
}

// A still-starting version is retried once healthy, so the retry must leave its containers alone.
func TestDeployStack_RetryOfNetworkChangeLeftRunning(t *testing.T) {
	recorded := composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	changed := composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24")))
	for name, tt := range map[string]struct {
		failOn string
		want   []string
	}{
		"up done, a later step failed": {"hook", plainUp},
		"up failed":                    {"up", recreateUp},
	} {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, recorded, recorded)
			env.recordCurrent(t)
			env.stack.Rollback = rollbackPolicy(config.RollbackNever)
			env.stack.Hooks.PostDeploy = []string{"hook"}
			if err := env.attempt(t, "a-sha", changed, tt.failOn); !errors.Is(err, ErrNewVersionFailed) {
				t.Fatalf("setup: want a failed version left running, got %v", err)
			}
			assertUps(t, env.ups(), recreateUp)
			if err := env.attempt(t, "a-sha", changed, ""); err != nil {
				t.Fatal(err)
			}
			assertUps(t, env.ups(), tt.want)
		})
	}
}

func TestDeployStack_NetworkChangeWithNewEnvFileRecreatesContainers(t *testing.T) {
	env := newNetworkEnv(t,
		composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))),
		map[string]string{
			"docker-compose.yml": composeWithNetworks("nginx:1", subnet("${SUBNET}")),
			"net.env":            "SUBNET=10.2.0.0/24\n",
		})
	env.stack.EnvFiles = []string{filepath.Join(env.dir, "net.env")}
	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), recreateUp)
}

// One env file the old commit does not have must not hide what the others held there.
func TestDeployStack_AddedEnvFileDoesNotHideAChangeInAnother(t *testing.T) {
	compose := composeWithNetworks("nginx:1", subnet("${SUBNET}"))
	env := newNetworkEnv(t,
		map[string]string{"docker-compose.yml": compose, "net.env": "SUBNET=10.1.0.0/24\n"},
		map[string]string{"docker-compose.yml": compose, "net.env": "SUBNET=10.2.0.0/24\n", "added.env": "TZ=UTC\n"})
	env.stack.EnvFiles = []string{filepath.Join(env.dir, "net.env"), filepath.Join(env.dir, "added.env")}
	if err := env.deploy(t); err != nil {
		t.Fatal(err)
	}
	assertUps(t, env.ups(), recreateUp)
}

func TestSubstitute_ReplacesVariablesLikeCompose(t *testing.T) {
	env := map[string]string{"SET": "x", "EMPTY": ""}
	for in, want := range map[string]string{
		"$SET/${SET}":   "x/x",
		"$$SET":         "$SET",
		"${UNSET}":      "",
		"${EMPTY:-def}": "def",
		"${EMPTY-def}":  "",
		"${UNSET-def}":  "def",
		"${SET:-def}":   "x",
		"${SET:?msg}":   "x",
		"${SET:+alt}":   "alt",
		"${EMPTY:+alt}": "",
		"${EMPTY+alt}":  "alt",
		"${UNSET+alt}":  "",

		"${UNSET:-${SET}}":             "x",
		"${UNSET:-$SET}/24":            "x/24",
		"${UNSET:-${EMPTY:-${SET}}}.1": "x.1",
		"${SET:+a${SET}b}":             "axb",
		"${UNSET:-$${SET}}":            "${SET}",
		"${SET":                        "${SET",
		"${1}$":                        "${1}$",
	} {
		if got := substitute(in, env); got != want {
			t.Errorf("substitute(%q) = %q, want %q", in, got, want)
		}
	}
}
