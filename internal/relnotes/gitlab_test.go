package relnotes

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	gitlabList  = "https://gitlab.com/api/v4/projects/o%2Fr/releases?per_page=100"
	gitlabPage2 = "https://gitlab.com/api/v4/projects/1/releases?page=2&per_page=100"
	gitlabPage3 = "https://gitlab.com/api/v4/projects/1/releases?page=3&per_page=100"
)

var gitlabSrc = Source{Kind: KindGitLab, Host: "gitlab.com", Owner: "o", Repo: "r"}

func TestReleases_GitLabReadsUpToThreePages(t *testing.T) {
	doer := newFake(t,
		reply{gitlabList, 200, next(gitlabPage2), `[{"tag_name":"app/v3","released_at":"2026-01-02T03:04:05Z","description":"# Three\r\nfixed","_links":{"self":"https://evil.example"}}]`},
		reply{gitlabPage2, 200, next(gitlabPage3), `[{"tag_name":"v2","released_at":null,"description":null}]`},
		reply{gitlabPage3, 200, next(gitlabList + "&page=4"), `[{"tag_name":"v1"}]`},
	)
	got, err := New(doer).Releases(context.Background(), gitlabSrc)
	if err != nil {
		t.Fatal(err)
	}
	want := []Release{
		{Tag: "app/v3", URL: "https://gitlab.com/o/r/-/releases/app%2Fv3", Published: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "# Three\nfixed"},
		{Tag: "v2", URL: "https://gitlab.com/o/r/-/releases/v2"},
		{Tag: "v1", URL: "https://gitlab.com/o/r/-/releases/v1"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("releases = %+v, want %+v", got, want)
	}
	if len(doer.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(doer.requests))
	}
	for _, req := range doer.requests {
		if a, u := req.Header.Get("Accept"), req.Header.Get("User-Agent"); a != "application/json" || u != "skipper-cd" {
			t.Errorf("headers = Accept %q, User-Agent %q", a, u)
		}
	}
}

func TestReleases_GitLabSkipsUpcomingReleases(t *testing.T) {
	doer := newFake(t, reply{gitlabList, 200, nil, `[{"tag_name":"v2","upcoming_release":true},{"tag_name":"v1","upcoming_release":false}]`})
	got, err := New(doer).Releases(context.Background(), gitlabSrc)
	if err != nil || !slices.Equal(tags(got), []string{"v1"}) {
		t.Errorf("releases = %v, %v, want v1", tags(got), err)
	}
}

func TestReleases_GitLabNamesWhatWentWrong(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		reply reply
		check func(error) bool
	}{
		{"not found", reply{gitlabList, 404, nil, ""}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"429", reply{gitlabList, 429, map[string]string{"RateLimit-Reset": "1767272400"}, ""}, func(err error) bool {
			var limited RateLimitedError
			return errors.As(err, &limited) && limited.Host == "gitlab.com" && limited.Until.Equal(now.Add(time.Hour))
		}},
		{"retry after", reply{gitlabList, 503, map[string]string{"Retry-After": "90"}, ""}, func(err error) bool {
			var limited RateLimitedError
			return errors.As(err, &limited) && limited.Until.Equal(now.Add(90*time.Second))
		}},
		{"server error", reply{gitlabList, 500, nil, ""}, func(err error) bool { return err.Error() == "relnotes: gitlab.com answered 500" }},
		{"too large", reply{gitlabList, 200, nil, strings.Repeat(" ", 32<<20+1)}, func(err error) bool { return errors.Is(err, ErrTooLarge) }},
		{"bad JSON", reply{gitlabList, 200, nil, "["}, func(err error) bool {
			return err.Error() == "relnotes: decode answer of gitlab.com: unexpected end of JSON input"
		}},
		{"next page on another host", reply{gitlabList, 200, next("https://evil.example/x"), "[]"}, func(err error) bool {
			return err.Error() == `relnotes: gitlab.com links the next page to "https://evil.example/x"`
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(newFake(t, tc.reply))
			c.now = func() time.Time { return now }
			if _, err := c.Releases(context.Background(), gitlabSrc); err == nil || !tc.check(err) {
				t.Errorf("error = %v", err)
			}
		})
	}
}
