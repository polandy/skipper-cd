package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const unknownSHA = "0000000000000000000000000000000000000000"

// commitFile commits content as name in dir and returns the new commit's SHA.
func commitFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	writeFile(t, filepath.Join(dir, name), content)
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", name)
	return runGit(t, dir, "rev-parse", "HEAD")
}

func TestIntegration_CommitsWithPrefix(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	first := runGit(t, origin, "rev-parse", "HEAD")
	second := commitFile(t, origin, "a.yml", "a")
	runGit(t, origin, "checkout", "-b", "side")
	side := commitFile(t, origin, "side.yml", "side")
	runGit(t, origin, "checkout", "main")
	r := NewRepoReader(origin, time.Minute, nil)

	for prefix, want := range map[string][]string{
		"": {second, first}, first[:12]: {first}, second: {second}, side: nil, unknownSHA: nil,
	} {
		got, err := r.CommitsWithPrefix(context.Background(), prefix)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("CommitsWithPrefix(%q) = %v, %v; want %v", prefix, got, err, want)
		}
	}
}

func TestIntegration_FilesChangedBy(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	root := runGit(t, origin, "rev-parse", "HEAD")

	if err := os.Rename(filepath.Join(origin, "docker-compose.yml"), filepath.Join(origin, "ä b.yml")); err != nil {
		t.Fatal(err)
	}
	runGit(t, origin, "add", "-A")
	runGit(t, origin, "commit", "-m", "rename")
	rename := runGit(t, origin, "rev-parse", "HEAD")

	runGit(t, origin, "checkout", "-b", "side")
	commitFile(t, origin, "side.yml", "side")
	runGit(t, origin, "checkout", "main")
	runGit(t, origin, "merge", "--no-ff", "-m", "merge side", "side")
	merge := runGit(t, origin, "rev-parse", "HEAD")

	runGit(t, origin, "commit", "--allow-empty", "-m", "empty")
	empty := runGit(t, origin, "rev-parse", "HEAD")
	r := NewRepoReader(origin, time.Minute, nil)

	for sha, names := range map[string][]string{
		root: {"docker-compose.yml"}, rename: {"docker-compose.yml", "ä b.yml"}, merge: {"side.yml"}, empty: nil,
	} {
		var want []string
		for _, name := range names {
			want = append(want, filepath.Join(origin, name))
		}
		got, err := r.FilesChangedBy(context.Background(), sha)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("FilesChangedBy(%s) = %q, %v; want %q", sha, got, err, want)
		}
	}
}

func TestIntegration_IsAncestor(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	older := runGit(t, origin, "rev-parse", "HEAD")
	newer := commitFile(t, origin, "a.yml", "a")
	r := NewRepoReader(origin, time.Minute, nil)

	for _, tc := range []struct {
		sha, of string
		want    bool
	}{{older, newer, true}, {newer, newer, true}, {newer, older, false}} {
		got, err := r.IsAncestor(context.Background(), tc.sha, tc.of)
		if err != nil || got != tc.want {
			t.Errorf("IsAncestor(%s, %s) = %v, %v; want %v", tc.sha, tc.of, got, err, tc.want)
		}
	}
	got, err := r.IsAncestor(context.Background(), unknownSHA, newer)
	if err == nil || !strings.Contains(err.Error(), "git merge-base --is-ancestor") {
		t.Errorf("IsAncestor(unknown) = %v, %v; want a git merge-base error", got, err)
	}
}
