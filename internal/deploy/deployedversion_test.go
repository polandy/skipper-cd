package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// Later documents an older skipper deployed, ignoring them, and that are refused today; each follows a first document with a service app.
var refusedLaterDocuments = map[string]string{
	"a tagged value":     "---\nservices:\n  app:\n    restart: !foo always\n",
	"a change of kind":   "---\nservices:\n  app:\n    sysctls: {a: 1}\n---\nservices:\n  app:\n    sysctls: [b=1]\n",
	"reset in overrides": "---\nservices:\n  app: !override {image: a, build: !reset .}\n",
}

// refusedFor is a refused later document for service.
func refusedFor(service string) string {
	return "---\nservices:\n  " + service + ":\n    restart: !foo always\n"
}

func TestDeployStack_RollbackToARefusedFileNamesTheProfiledServices(t *testing.T) {
	for shape, inPlace := range map[string]bool{"rolling": false, "in place": true} {
		t.Run(shape, func(t *testing.T) {
			env := newImageEnv(t, webAndProfiledJob+refusedFor("web"), toVersion2(webAndProfiledJob), inPlace, map[string][]containerLine{"web:2": {cl("", "", "healthy")}, "web:1": {cl("", "", "healthy")}})
			env.docker.containers["job"] = []imageContainer{{cl("job-new", "job", "healthy"), "job:2"}}
			env.run.stack.Hooks.PostDeploy = []string{"false"}
			env.runner.(*recordingRunner).failFn = func(_ string, args []string) error {
				if args[0] == "-c" {
					return errors.New("hook failed")
				}
				return env.docker.apply(args)
			}

			env.assertHeldAs(t, env.deploy(), events.StatusRolledBack)

			if got := env.docker.ids("job"); got != "job:1#1" {
				t.Errorf("job runs %q, want the restored version", got)
			}
		})
	}
}

func TestDeployStack_RollbackToARefusedFileReplacesAProfiledRolledService(t *testing.T) {
	for shape, inPlace := range map[string]bool{"rolling": false, "in place": true} {
		t.Run(shape, func(t *testing.T) {
			env := newImageEnv(t, profiledWeb+refusedFor("web"), toVersion2(profiledWeb), inPlace, map[string][]containerLine{"web:2": {cl("", "", "healthy")}, "web:1": {cl("", "", "healthy")}})
			env.run.stack.Hooks.PostDeploy = []string{"false"}
			env.runner.(*recordingRunner).failFn = func(_ string, args []string) error {
				if args[0] == "-c" {
					return errors.New("hook failed")
				}
				return env.docker.apply(args)
			}

			env.assertHeldAs(t, env.deploy(), events.StatusRolledBack)

			if got := env.docker.ids("web"); got != "web:1#1" {
				t.Errorf("web runs %q, want the restored version", got)
			}
		})
	}
}

func TestDeployStack_SubnetChangeFromARefusedFileRecreatesContainers(t *testing.T) {
	for name, later := range refusedLaterDocuments {
		for flow, fails := range map[string]bool{"deploy": false, "rollback": true} {
			t.Run(name+" on "+flow, func(t *testing.T) {
				env := newNetworkEnv(t,
					composeOnly(composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))+later),
					composeOnly(composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))))
				env.runner.failFn = func(_ string, args []string) error {
					if fails && isDeployUp(args) {
						return errors.New("new version failed to start")
					}
					return nil
				}

				if err := env.deploy(t); errors.Is(err, ErrRolledBack) != fails {
					t.Fatalf("err = %v, want rolled back: %v", err, fails)
				}

				ups := env.ups()
				if len(ups) == 0 {
					t.Fatal("nothing was upped")
				}
				for _, up := range ups {
					if !slices.Contains(up, "--force-recreate") {
						t.Errorf("up = %v, want --force-recreate", up)
					}
				}
			})
		}
	}
}

// recordAsOlder records the compose file alone, as the skipper that ignored its later documents did.
func (env *networkEnv) recordAsOlder(t *testing.T) {
	t.Helper()
	hashes, err := computePerFileHashes(context.Background(), env.dir, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	env.state.recordStack("web", hashes)
}

func TestHealStack_UpsAnUnchangedStackWithARefusedFile(t *testing.T) {
	for name, later := range refusedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			recorded := composeOnly(composeWithImage("nginx:1") + later)
			env := newNetworkEnv(t, recorded, recorded)
			env.recordAsOlder(t)
			stateDir := t.TempDir()
			if err := saveDeployState(stateDir, env.state); err != nil {
				t.Fatal(err)
			}
			d := New(Config{Runner: env.runner, Outputter: env.runner, CommitReader: env.reader, RepoDir: env.baseDir, StateDir: stateDir})
			cfg := &config.Config{StacksBaseDir: env.baseDir, Stacks: []config.Stack{env.stack}}

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)

			if err != nil || !ran || len(env.ups()) != 1 {
				t.Errorf("ran=%v err=%v ups=%v, want one corrective up", ran, err, env.ups())
			}
		})
	}
}

func TestDeployStack_SkipsAnUnchangedStackWithARefusedFile(t *testing.T) {
	for name, later := range refusedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			recorded := composeOnly(composeWithImage("nginx:1") + later)
			env := newNetworkEnv(t, recorded, recorded)
			env.recordAsOlder(t)

			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}

			if len(env.events) != 1 || env.events[0].Status != events.StatusSkipped || len(env.ups()) != 0 {
				t.Errorf("events = %+v ups = %v, want one skipped event and no up", env.events, env.ups())
			}
		})
	}
}

// The older skipper tracked what the first documents name, also where an included file is the refused one.
func TestDeployStack_SkipsAnUnchangedStackWithARefusedIncludedFile(t *testing.T) {
	recorded := map[string]string{
		"docker-compose.yml": "include: [db.yml, ok.yml]\n" + composeWithImage("nginx:1"),
		"db.yml":             "services:\n  db: {image: db:1}\n" + refusedFor("db"),
		"ok.yml":             "services: {}\n---\ninclude: [later.yml]\n",
		"later.yml":          "services: {}\n",
	}
	env := newNetworkEnv(t, recorded, recorded)
	hashes, err := computePerFileHashes(context.Background(), env.dir, nil, nil, "", []string{filepath.Join(env.dir, "db.yml"), filepath.Join(env.dir, "ok.yml")})
	if err != nil {
		t.Fatal(err)
	}
	env.state.recordStack("web", hashes)

	if err := env.deploy(t); err != nil || len(env.ups()) != 0 {
		t.Errorf("err = %v ups = %v, want the stack skipped", err, env.ups())
	}
}

func TestDeployStack_RefusesARefusedFileAsANewVersion(t *testing.T) {
	for name, later := range refusedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t,
				composeOnly(composeWithImage("nginx:1")+later),
				composeOnly(composeWithImage("nginx:2")+later))

			err := env.deploy(t)

			if !errors.Is(err, compose.ErrLaterDocument) || len(env.ups()) != 0 {
				t.Errorf("err = %v ups = %v, want ErrLaterDocument and no up", err, env.ups())
			}
			if len(env.events) != 1 || env.events[0].Status != events.StatusFailed {
				t.Errorf("events = %+v, want one failed event", env.events)
			}
		})
	}
}

// A network only a later document writes, beside later documents that are refused.
const (
	laterNetwork  = "---\nnetworks:\n  default:\n    driver_opts: {mtu: \"1400\"}\n"
	refusedSysctl = "---\nservices:\n  web:\n    sysctls: {a: 1}\n---\nservices:\n  web:\n    sysctls: [b=1]\n"
	acceptedLater = "---\nservices:\n  web:\n    sysctls: {a: 1}\n"
)

func TestDeployStack_RefusedDeployedFileKeepsTheRolloutDespiteALaterNetwork(t *testing.T) {
	const included = "include: [net.yml]\n"
	tests := map[string]struct {
		before, after map[string]string
		rolls         bool // a stack with include: is deployed in place (ADR-0040)
	}{
		"compose file": {
			composeOnly(rolloutCompose + refusedSysctl + laterNetwork),
			composeOnly(rolloutCompose + acceptedLater + laterNetwork),
			true,
		},
		"included file": {
			map[string]string{"docker-compose.yml": included + rolloutCompose, "net.yml": "services: {}\n" + refusedSysctl + laterNetwork},
			map[string]string{"docker-compose.yml": included + rolloutCompose, "net.yml": "services: {}\n" + acceptedLater + laterNetwork},
			false,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, tt.before, tt.after)
			env.stack.Rollout = &config.Rollout{Services: []string{"web"}}
			env.config = func(c *Config) {
				c.RolloutPollInterval, c.RolloutTimeoutOverride = time.Millisecond, time.Second
			}
			canaryReads := 0
			env.runner.outputFn = withStackListing(func(_ int, args []string) ([]byte, error) {
				if isHealthcheckInspect(args) {
					return []byte("null\n"), nil
				}
				if isReadinessRead(args) {
					return psArray(cl("db1", "db", ""), cl("new1", "web", "healthy")), nil
				}
				if canaryReads++; canaryReads == 1 {
					return psArray(cl("old1", "web", "healthy")), nil
				}
				return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
			}, cl("old1", "web", "healthy"))

			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}

			ups := env.ups()
			if slices.ContainsFunc(ups, func(args []string) bool { return slices.Contains(args, "--scale") }) != tt.rolls {
				t.Errorf("up calls = %v, want a rollout: %v", ups, tt.rolls)
			}
			if slices.ContainsFunc(ups, func(args []string) bool { return slices.Contains(args, "--force-recreate") }) {
				t.Errorf("up calls = %v, want no --force-recreate", ups)
			}
		})
	}
}

func TestDeployStack_RollbackToARefusedFileIgnoresALaterNetwork(t *testing.T) {
	env := newNetworkEnv(t,
		composeOnly(composeWithImage("nginx:1")+refusedFor("app")+laterNetwork),
		composeOnly(composeWithImage("nginx:2")+laterNetwork))
	env.runner.failFn = func(_ string, args []string) error {
		if isDeployUp(args) {
			return errors.New("new version failed to start")
		}
		return nil
	}

	if err := env.deploy(t); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}

	ups := env.ups()
	if len(ups) != 2 || slices.Contains(ups[0], "--force-recreate") || slices.Contains(ups[1], "--force-recreate") {
		t.Errorf("up calls = %v, want a plain deploy and rollback", ups)
	}
}

// A refused push hides what the recorded version's later documents name; those files are unchanged.
func TestHealStack_WithARefusedPushPendingComparesTheFilesLaterDocumentsNamed(t *testing.T) {
	recorded := composeWithImage("nginx:1") + "---\ninclude: [db.yml]\n"
	const db = "services:\n  db:\n    image: postgres:16\n"
	for name, tc := range map[string]struct {
		pend  func(t *testing.T, dbPath string)
		heals bool
	}{
		"unchanged": {func(*testing.T, string) {}, true},
		"changed":   {func(t *testing.T, p string) { writeFile(t, p, db+"    restart: always\n") }, false},
		"deleted": {func(t *testing.T, p string) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := &recordingRunner{}
			cfg := healConfig(t, "web")
			dir := filepath.Join(cfg.StacksBaseDir, "web")
			composePath, dbPath := filepath.Join(dir, "docker-compose.yml"), filepath.Join(dir, "db.yml")
			writeFile(t, composePath, recorded)
			writeFile(t, dbPath, db)
			cr := &fakeCommitReader{files: map[string][]byte{"v1:" + composePath: []byte(recorded)}}
			d := New(Config{Runner: r, CommitReader: cr, RepoDir: cfg.StacksBaseDir, StateDir: t.TempDir()})
			recordDeployed(t, d, cfg, "web", "v1")
			writeFile(t, composePath, composeWithImage("nginx:2")+refusedFor("app"))
			tc.pend(t, dbPath)
			applied := restoredFiles(t, r)

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)

			if tc.heals {
				if !ran || err != nil || !slices.Equal(*applied, []string{recorded}) {
					t.Errorf("ran=%v err=%v applied=%q, want the recorded version", ran, err, *applied)
				}
			} else if !errors.Is(err, ErrHealDeferred) || len(upCalls(r.calls)) != 0 {
				t.Errorf("err=%v ups=%v, want deferred", err, upCalls(r.calls))
			}
		})
	}
}

func TestDeployStack_SubnetChangeBesideAnUnreadableLaterIncludeRecreatesContainers(t *testing.T) {
	const gone = "---\ninclude: [gone.yml]\n"
	before := composeWithNetworks("nginx:1", subnet("10.1.0.0/24"))
	after := composeWithNetworks("nginx:1", subnet("10.2.0.0/24"))
	for name, tc := range map[string]struct{ before, after string }{
		"unreadable on the new side":      {before, after + gone},
		"unreadable on the deployed side": {before + gone, after},
		"unreadable on both sides":        {before + gone, after + gone},
	} {
		t.Run(name, func(t *testing.T) {
			env := newNetworkEnv(t, composeOnly(tc.before), composeOnly(tc.after))

			if err := env.deploy(t); err != nil {
				t.Fatal(err)
			}

			assertUps(t, env.ups(), recreateUp)
		})
	}
}
