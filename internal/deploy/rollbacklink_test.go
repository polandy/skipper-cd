package deploy

import (
	"context"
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

func TestNetworksAt_ReadsTheTargetOfALinkGitDoesNotHold(t *testing.T) {
	f := newOverrideFixture(t)
	f.linkOut(t, "docker-compose.yml", composeWithNetworks("nginx:1", subnet("10.1.0.0/24")))
	run := stackRun{composePath: filepath.Join(f.stackDir, "docker-compose.yml")}

	got, err := f.d.networksAt(context.Background(), run, "old-sha")

	if err != nil || len(got["default"]) != 1 {
		t.Fatalf("networks = %v, err = %v, want the target's default network", got, err)
	}
}
