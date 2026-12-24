package relnotes

import "testing"

func TestParseSource_AcceptsTheThreeHosts(t *testing.T) {
	for _, tc := range []struct {
		label string
		want  Source
	}{
		{"https://github.com/o/r", Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}},
		{"https://GitHub.com/o/r.git", Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}},
		{"https://github.com/o/r/", Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}},
		{"https://github.com/o/.github", Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: ".github"}},
		{"https://gitlab.com/A_b.c-1/r2", Source{Kind: KindGitLab, Host: "gitlab.com", Owner: "A_b.c-1", Repo: "r2"}},
		{"https://codeberg.org/o/r", Source{Kind: KindGitea, Host: "codeberg.org", Owner: "o", Repo: "r"}},
	} {
		got, ok := ParseSource(tc.label)
		if !ok || got != tc.want {
			t.Errorf("ParseSource(%q) = %+v, %v, want %+v", tc.label, got, ok, tc.want)
		}
	}
}

func TestParseSource_RefusesEverythingElse(t *testing.T) {
	for _, label := range []string{
		"", "o/r", "http://github.com/o/r", "git@github.com:o/r.git",
		"https://github.com/o/r/tree/main", "https://user@github.com/o/r",
		"https://github.com.evil.example/o/r", "https://github.com:443/o/r",
		"https://github.com/o/..", "https://github.com/./r", "https://github.com/o/.git",
		"https://github.com/o", "https://github.com//o/r", "https://github.com/o/r//",
		"https://github.com/o/r?tab=x", "https://github.com/o/r?", "https://github.com/o/r#readme",
		"https://github.com/o/r#", "https://github.com/o/r,x", "https://github.com/%6f/r",
		"https://git.example.com/o/r",
	} {
		if got, ok := ParseSource(label); ok {
			t.Errorf("ParseSource(%q) = %+v, want refused", label, got)
		}
	}
}

func TestFromImage_GhcrFallsBackToGitHub(t *testing.T) {
	want := Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}
	for _, ref := range []string{"ghcr.io/o/r", "ghcr.io/o/r:1.2", "ghcr.io/o/r:1.2@sha256:abc", "ghcr.io/o/r@0123abcd"} {
		if got, ok := FromImage(ref); !ok || got != want {
			t.Errorf("FromImage(%q) = %+v, %v, want %+v", ref, got, ok, want)
		}
	}
	for _, ref := range []string{"", "nginx:1", "docker.io/o/r", "ghcr.io/o", "ghcr.io/o/r/sub:1", "ghcr.io/o/..", "ghcr.io.evil.example/o/r"} {
		if got, ok := FromImage(ref); ok {
			t.Errorf("FromImage(%q) = %+v, want refused", ref, got)
		}
	}
}
