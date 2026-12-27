package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// unheldTarget stands for the reader's answer to a link that leads out of Git.
type unheldTarget string

func (u unheldTarget) Error() string        { return "git does not hold " + string(u) }
func (u unheldTarget) UnheldTarget() string { return string(u) }

func (f *overrideFixture) linkOut(t *testing.T, name, content string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), name)
	writeFile(t, target, content)
	f.commit("old-sha", name, "")
	f.cr.unheld["old-sha:"+filepath.Join(f.stackDir, name)] = unheldTarget(target)
	return target
}

func TestRollback_UsesTheTargetOfAnOverrideLinkGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	target := f.linkOut(t, "docker-compose.override.yml", oldOverride)

	f.rollBack(t)

	if len(f.files) != 2 || f.files[1] != target {
		t.Fatalf("-f files = %q, want the restored compose file and %s", f.files, target)
	}
}

func TestRollback_UsesTheTargetOfAComposeLinkGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	target := f.linkOut(t, "docker-compose.yml", composeWithImage("nginx:1.25"))

	f.rollBack(t)

	if !slices.Equal(f.files, []string{target}) {
		t.Fatalf("-f files = %q, want %s", f.files, target)
	}
}

func TestRollback_UsesTheTargetsOfEnvLinksGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	envTarget := f.linkOut(t, "app.env", "TOKEN=fromlink\n")
	varsTarget := f.linkOut(t, "vars.env", "REGION=fromlink\n")
	f.stack.EnvFiles = []string{filepath.Join(f.stackDir, "app.env")}
	writeFile(t, f.stack.EnvFiles[0], "TOKEN=fromlink\n")
	varsFile := filepath.Join(f.stackDir, "vars.env")
	writeFile(t, varsFile, "REGION=fromlink\n")

	upEnvs, _ := f.deploy(t, varsFile)

	if len(upEnvs) != 2 {
		t.Fatalf("ups = %d, want the failed one and the restoring one", len(upEnvs))
	}
	for _, want := range []string{"TOKEN=fromlink", "REGION=fromlink"} {
		if !slices.Contains(upEnvs[1], want) {
			t.Errorf("restoring up lacks %s (targets %s, %s)", want, envTarget, varsTarget)
		}
	}
}

func TestRollback_LooksForTheOverrideInADirectoryGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	hostDir := t.TempDir()
	target := filepath.Join(hostDir, "docker-compose.override.yml")
	writeFile(t, target, oldOverride)
	f.cr.listUnheld = map[string]error{"old-sha": unheldTarget(hostDir)}
	f.checkedOut(t, "docker-compose.override.yml", newOverride)

	f.rollBack(t)

	if len(f.files) != 2 || f.files[1] != target {
		t.Fatalf("-f files = %q, want the restored compose file and %s", f.files, target)
	}
}

// The override on disk is what the clone shows through the link the failed change added.
func TestRollback_LeavesOutAnOverrideReachedThroughANewDirectoryLink(t *testing.T) {
	links := map[string]func(*testing.T, *overrideFixture){
		"out of git": func(t *testing.T, f *overrideFixture) {
			f.cr.listUnheld = map[string]error{"HEAD": unheldTarget(t.TempDir())}
		},
		"to a tracked directory": func(_ *testing.T, f *overrideFixture) {
			f.cr.linkedDirs = map[string]string{"HEAD:" + f.stackDir: filepath.Join(f.baseDir, "other")}
		},
	}
	for name, link := range links {
		t.Run(name, func(t *testing.T) {
			f := newOverrideFixture(t)
			link(t, f)
			writeFile(t, filepath.Join(f.stackDir, "docker-compose.override.yml"), newOverride)

			f.rollBack(t)

			if want := []string{composeWithImage("nginx:1.25")}; !slices.Equal(f.restored, want) {
				t.Errorf("restored files = %q, want %q", f.restored, want)
			}
		})
	}
}

func TestRollback_RestoresTheTrackedOverrideOfADirectoryTheChangeLinkedAway(t *testing.T) {
	f := newOverrideFixture(t)
	f.commit("old-sha", "docker-compose.override.yml", oldOverride)
	f.cr.listUnheld = map[string]error{"HEAD": unheldTarget(t.TempDir())}
	writeFile(t, filepath.Join(f.stackDir, "docker-compose.override.yml"), newOverride)

	f.rollBack(t)

	if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(f.restored, want) {
		t.Errorf("restored files = %q, want %q", f.restored, want)
	}
}

func TestRollback_LooksForTheUntrackedOverrideWhereTheBaseCommitsLinkLed(t *testing.T) {
	f := newOverrideFixture(t)
	linked := filepath.Join(f.baseDir, "shared")
	f.cr.linkedDirs = map[string]string{"old-sha:" + f.stackDir: linked}
	target := filepath.Join(linked, "docker-compose.override.yml")
	if err := os.Mkdir(linked, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, oldOverride)
	writeFile(t, filepath.Join(f.stackDir, "docker-compose.override.yml"), newOverride)

	f.rollBack(t)

	if len(f.files) != 2 || f.files[1] != target {
		t.Fatalf("-f files = %q, want the restored compose file and %s", f.files, target)
	}
}

func TestNetworksAt_ReadsTheTargetOfALinkGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	f.linkOut(t, "docker-compose.yml", composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	run := stackRun{composePath: filepath.Join(f.stackDir, "docker-compose.yml")}

	got, _, err := f.d.networksAt(context.Background(), run, "old-sha", false)

	if err != nil || len(got["default"]) != 1 {
		t.Fatalf("networks = %v, err = %v, want the target's default network", got, err)
	}
}
