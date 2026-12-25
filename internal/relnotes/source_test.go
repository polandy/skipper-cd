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

func TestParseConfigSource_ReadsTheThreeHosts(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  Source
	}{
		{"https://github.com/o/r", Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}},
		{"https://gitlab.com/o/r", Source{Kind: KindGitLab, Host: "gitlab.com", Owner: "o", Repo: "r"}},
		{"https://codeberg.org/o/r", Source{Kind: KindGitea, Host: "codeberg.org", Owner: "o", Repo: "r"}},
	} {
		if got, ok := ParseConfigSource(tc.value); !ok || got != tc.want {
			t.Errorf("ParseConfigSource(%q) = %+v, %v, want %+v", tc.value, got, ok, tc.want)
		}
	}
}

func TestParseConfigSource_GiteaPrefixNamesTheHost(t *testing.T) {
	for _, tc := range []struct{ value, host string }{
		{"gitea+https://git.example.com/o/r", "git.example.com"},
		{"gitea+https://Git.Example.com:3000/o/r", "git.example.com:3000"},
	} {
		want := Source{Kind: KindGitea, Host: tc.host, Owner: "o", Repo: "r"}
		if got, ok := ParseConfigSource(tc.value); !ok || got != want {
			t.Errorf("ParseConfigSource(%q) = %+v, %v, want %+v", tc.value, got, ok, want)
		}
	}
}

func TestParseConfigSource_VersionAddressIsAPage(t *testing.T) {
	for _, tc := range []struct{ value, host string }{
		{"https://example.com/releases/{version}", "example.com"},
		{"https://example.com/notes?v={version}", "example.com"},
		{"https://github.com/o/r/blob/main/docs/{version}.md", "github.com"},
	} {
		want := Source{Kind: KindPage, Host: tc.host, Page: tc.value}
		if got, ok := ParseConfigSource(tc.value); !ok || got != want {
			t.Errorf("ParseConfigSource(%q) = %+v, %v, want %+v", tc.value, got, ok, want)
		}
	}
}

func TestParseConfigSource_RefusesEverythingElse(t *testing.T) {
	for _, value := range []string{
		"", "o/r", "https://example.com/CHANGELOG.md",
		"http://example.com/{version}", "https://user@example.com/{version}",
		"https:///{version}", "https://{version}.example.com/",
		"gitea+http://host/o/r", "gitea+https://host/o", "gitea+https://host/o/r/s",
		"gitea+https://user@host/o/r", "gitea+https://host/o/r?x", "gitea+https:///o/r",
		"gitea+https://host:/o/r", "gitea+https://host/o/{version}",
	} {
		if got, ok := ParseConfigSource(value); ok {
			t.Errorf("ParseConfigSource(%q) = %+v, want refused", value, got)
		}
	}
}

func TestAPIHost(t *testing.T) {
	cases := map[string]Source{
		"api.github.com": {Kind: KindGitHub, Host: "github.com"},
		"gitlab.com":     {Kind: KindGitLab, Host: "gitlab.com"},
		"git.example":    {Kind: KindGitea, Host: "git.example"},
		"github.com":     {Kind: KindPage, Host: "github.com"},
	}
	for want, src := range cases {
		if got := src.APIHost(); got != want {
			t.Errorf("APIHost(%+v) = %q, want %q", src, got, want)
		}
	}
}
