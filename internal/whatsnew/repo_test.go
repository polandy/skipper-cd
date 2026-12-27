package whatsnew

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var baseRef = flag.String("base", "", "git ref whose released sections are frozen (rule R5)")

const (
	repoRoot      = "../.."
	textPath      = "internal/whatsnew/whatsnew.md"
	changelogPath = "CHANGELOG.md"
	manifestPath  = ".release-please-manifest.json"
)

// TestRepository_ReleaseText is the release text check itself (make check-whatsnew).
func TestRepository_ReleaseText(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	head := tree{text: read(textPath), changelog: read(changelogPath), manifest: read(manifestPath)}
	var base *tree
	if *baseRef != "" {
		var err error
		if base, err = baseTree(gitIn(repoRoot), *baseRef); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range check(head, base) {
		t.Error(p)
	}
}

type gitFunc func(args ...string) (string, error)

func gitIn(dir string) gitFunc {
	return func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
		return string(out), err
	}
}

func baseTree(git gitFunc, ref string) (*tree, error) {
	fail := func(err error) (*tree, error) {
		return nil, fmt.Errorf("cannot read base %q, run git fetch origin (see the whatsnew skill: /whatsnew): %w", ref, err)
	}
	listed, err := git("ls-tree", "--name-only", ref, "--", textPath)
	if err != nil {
		return fail(err)
	}
	var base tree
	for path, into := range map[string]*string{textPath: &base.text, changelogPath: &base.changelog, manifestPath: &base.manifest} {
		if path == textPath && strings.TrimSpace(listed) == "" {
			continue
		}
		if *into, err = git("show", ref+":"+path); err != nil {
			return fail(err)
		}
	}
	return &base, nil
}

func TestBaseTree(t *testing.T) {
	broken := errors.New("unknown revision")
	fake := func(listed, failOn string, calls *[]string) gitFunc {
		return func(args ...string) (string, error) {
			call := strings.Join(args, " ")
			*calls = append(*calls, call)
			if args[0] == failOn {
				return "", broken
			}
			if args[0] == "ls-tree" {
				return listed, nil
			}
			return call, nil
		}
	}
	var calls []string
	base, err := baseTree(fake(textPath+"\n", "", &calls), "origin/main")
	if err != nil || base.text != "show origin/main:"+textPath || base.changelog != "show origin/main:CHANGELOG.md" ||
		base.manifest != "show origin/main:.release-please-manifest.json" {
		t.Errorf("base = %+v, %v", base, err)
	}
	if calls[0] != "ls-tree --name-only origin/main -- "+textPath {
		t.Errorf("calls = %q", calls)
	}

	calls = nil
	base, err = baseTree(fake("", "", &calls), "origin/main")
	if err != nil || base.text != "" || base.manifest == "" || slices.Contains(calls, "show origin/main:"+textPath) {
		t.Errorf("a base without the file: %+v, %v, %q", base, err, calls)
	}

	for _, failOn := range []string{"ls-tree", "show"} {
		calls = nil
		if _, err := baseTree(fake(textPath, failOn, &calls), "nope"); !errors.Is(err, broken) || !strings.Contains(err.Error(), "nope") {
			t.Errorf("failing %s: %v", failOn, err)
		}
	}
}
