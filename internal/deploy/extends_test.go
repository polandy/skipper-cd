package deploy

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
)

const (
	extendingCompose = "services:\n  app:\n    extends:\n      file: shared/base.yml\n      service: base\n"
	buildingBase     = "services:\n  base:\n    build: .\n"
)

func TestDeployStack_BuildsAServiceThatInheritsBuildThroughExtends(t *testing.T) {
	env := newInputEnv(t, extendingCompose)
	env.write("shared/base.yml", buildingBase)
	env.write("shared/Dockerfile", "FROM nginx:1.25\n")
	env.expectRun("first run", events.StatusSuccess, "build", "up")

	env.write("shared/Dockerfile", "FROM nginx:1.27\n")
	env.expectRun("inherited Dockerfile changed", events.StatusSuccess, "build", "up")
	env.expectRun("nothing changed", events.StatusSkipped)
}

func TestDeployStack_BuildsThroughAChainAndAnOverridesExtends(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"chain": {
			"docker-compose.yml": extendingCompose,
			"shared/base.yml":    "services:\n  base:\n    extends:\n      file: deeper/root.yml\n      service: root\n",
			"shared/deeper/root.yml": "services:\n  root:\n    extends: builder\n" +
				"  builder:\n    build: https://git.example.com/app.git\n",
		},
		"override": {
			"docker-compose.yml":          "services:\n  app:\n    image: app:local\n",
			"docker-compose.override.yml": extendingCompose,
			"shared/base.yml":             buildingBase,
		},
		"variable in the path": {
			"docker-compose.yml": "services:\n  app:\n    extends:\n      file: ${SHARED}/base.yml\n      service: base\n    image: app:local\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newInputEnv(t, "services: {}\n")
			for path, content := range files {
				env.write(path, content)
			}
			got, status := env.run()
			if !slices.Contains(got, "build") || status != events.StatusSuccess {
				t.Fatalf("compose calls %v with status %s, want a build", got, status)
			}
		})
	}
}

func TestDeployStack_DoesNotBuildWhenExtendsInheritsNoBuild(t *testing.T) {
	for name, tc := range map[string]struct{ app, base string }{
		"base without build":   {extendingCompose, "services:\n  base:\n    image: nginx:1.25\n"},
		"build reset":          {extendingCompose + "    build: !reset null\n    image: nginx:1.25\n", buildingBase},
		"cycle":                {extendingCompose, "services:\n  base:\n    extends: other\n  other:\n    extends: base\n"},
		"unknown base service": {extendingCompose, "services: {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newInputEnv(t, tc.app)
			env.write("shared/base.yml", tc.base)
			got, status := env.run()
			if slices.Contains(got, "build") || !slices.Contains(got, "up") || status != events.StatusSuccess {
				t.Fatalf("compose calls %v with status %s, want an up without a build", got, status)
			}
		})
	}
}

func TestComposeFile_PullableServices_ExcludesInheritedBuildsAndTheirImages(t *testing.T) {
	dir := t.TempDir()
	env := newInputEnv(t, "services: {}\n")
	env.dir = dir
	env.write("shared/base.yml", "services:\n  base:\n    build: .\n    image: app:local\n")
	env.write("docker-compose.yml", extendingCompose+"  cron:\n    image: app:local\n  db:\n    image: postgres:16\n")

	got := mustParseCompose(t, filepath.Join(dir, "docker-compose.yml")).pullableServices()
	if want := []string{"db"}; !slices.Equal(got, want) {
		t.Errorf("pullableServices = %v, want %v", got, want)
	}
}

// Compose would otherwise read the inherited context from the project directory (ADR-0057).
func TestDeployStack_PinsAnInheritedBuildContextToTheClone(t *testing.T) {
	env := newInputEnv(t, extendingCompose)
	env.stack.ProjectDirectory = t.TempDir()
	env.write("shared/base.yml", buildingBase)
	env.write("shared/Dockerfile", "FROM nginx:1.27\n")
	var override []byte
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "build") {
			override = readOverrideFile(t, args)
		}
		return nil
	}

	env.expectRun("first run", events.StatusSuccess, "build", "up")

	assertOverrideContexts(t, override, map[string]string{"app": filepath.Join(env.dir, "shared")})
}

func TestComposeFile_DockerfilePaths_MergesALocalBuildOverAnInheritedOne(t *testing.T) {
	for name, tc := range map[string]struct{ build, want string }{
		"keys merge, the context stays the base's": {"    build:\n      dockerfile: Dockerfile.local\n", "shared/Dockerfile.local"},
		"!override takes nothing over":             {"    build: !override\n      dockerfile: Dockerfile.local\n", "Dockerfile.local"},
		"a local context wins":                     {"    build:\n      context: own\n", "own/Dockerfile"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newInputEnv(t, extendingCompose+tc.build)
			env.write("shared/base.yml", buildingBase)
			env.write(tc.want, "FROM nginx:1.27\n")

			got := mustParseCompose(t, filepath.Join(env.dir, "docker-compose.yml")).dockerfilePaths(env.dir)
			if want := []string{filepath.Join(env.dir, tc.want)}; !slices.Equal(got, want) {
				t.Errorf("dockerfilePaths = %v, want %v", got, want)
			}
		})
	}
}

func TestDeployStack_AnOverrideFilesTagReplacesAnInheritedBuild(t *testing.T) {
	env := newInputEnv(t, extendingCompose)
	env.write("docker-compose.override.yml", "services:\n  app:\n    build: !override\n      dockerfile: Dockerfile.local\n")
	env.write("shared/base.yml", buildingBase)
	env.write("Dockerfile.local", "FROM nginx:1.25\n")
	env.expectRun("first run", events.StatusSuccess, "build", "up")

	env.write("Dockerfile.local", "FROM nginx:1.27\n")
	env.expectRun("replacing Dockerfile changed", events.StatusSuccess, "build", "up")
}

func TestDeployStack_AnOverrideFilesResetDropsAnInheritedBuild(t *testing.T) {
	env := newInputEnv(t, extendingCompose+"    image: nginx:1.25\n")
	env.write("docker-compose.override.yml", "services:\n  app:\n    build: !reset null\n")
	env.write("shared/base.yml", buildingBase)

	got, status := env.run()
	if slices.Contains(got, "build") || !slices.Contains(got, "up") || status != events.StatusSuccess {
		t.Fatalf("compose calls %v with status %s, want an up without a build", got, status)
	}
}

// The image a reset service would have built is nobody's local image any more.
func TestComposeFile_PullableServices_AfterAnOverrideResetsAnInheritedBuild(t *testing.T) {
	env := newInputEnv(t, extendingCompose+"  cron:\n    image: app:local\n")
	env.write("shared/base.yml", "services:\n  base:\n    build: .\n    image: app:local\n")
	env.write("docker-compose.override.yml", "services:\n  app:\n    build: !reset null\n")

	cf := mustParseCompose(t, filepath.Join(env.dir, "docker-compose.yml"))
	got := cf.withOverride(filepath.Join(env.dir, "docker-compose.override.yml")).pullableServices()
	if want := []string{"cron"}; !slices.Equal(got, want) {
		t.Errorf("pullableServices = %v, want %v", got, want)
	}
}

// The held attempt never hashed that Dockerfile, so it gets one more; a hold from before the mark stays.
func TestDeployAllStacks_HoldStoredWithoutTheInheritedDockerfile(t *testing.T) {
	for name, tc := range map[string]struct {
		mark     string
		wantHeld bool
	}{
		"current mark": {holdInputsMark, false},
		"no mark":      {"", true},
	} {
		t.Run(name, func(t *testing.T) {
			env := newUpgradeEnv(t, map[string]string{
				"docker-compose.yml": "services:\n  signal:\n    extends:\n      file: shared/base.yml\n      service: base\n",
				"shared/base.yml":    buildingBase,
				"shared/Dockerfile":  "FROM nginx:1.27\n",
			}, rolledBackHold(), "shared/Dockerfile")
			state, err := loadPersistedDeployState(env.stateDir, env.cfg.StacksBaseDir)
			if err != nil {
				t.Fatal(err)
			}
			h, _ := state.heldFor("signal")
			h.Fingerprint = tc.mark + h.Fingerprint
			state.hold("signal", h)
			if err := saveDeployState(env.stateDir, state); err != nil {
				t.Fatal(err)
			}
			env.restart()

			env.expect("first run after the upgrade", tc.wantHeld)
		})
	}
}
