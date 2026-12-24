package relnotes

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var giteaSrc = Source{Kind: KindGitea, Host: "git.example.com:3000", Owner: "o", Repo: "r"}

func giteaList(page int) string {
	return "https://git.example.com:3000/api/v1/repos/o/r/releases?limit=50&page=" + strconv.Itoa(page)
}

// giteaReleases is a list body of n releases.
func giteaReleases(n int) string {
	return "[" + strings.TrimSuffix(strings.Repeat(`{"tag_name":"v1"},`, n), ",") + "]"
}

func TestReleases_GiteaStopsAtAShortPage(t *testing.T) {
	first := `[{"tag_name":"app/v3","published_at":"2026-01-02T03:04:05Z","body":"# Three\r\nfixed","draft":true,"prerelease":true,"html_url":"https://evil.example"},` +
		strings.TrimPrefix(giteaReleases(49), "[")
	doer := newFake(t,
		reply{giteaList(1), 200, nil, first},
		reply{giteaList(2), 200, nil, `[{"tag_name":"v0"}]`},
	)
	got, err := New(doer).Releases(context.Background(), giteaSrc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 51 || len(doer.requests) != 2 {
		t.Fatalf("releases = %d in %d requests, want 51 in 2", len(got), len(doer.requests))
	}
	want := Release{Tag: "app/v3", URL: "https://git.example.com:3000/o/r/releases/tag/app%2Fv3", Published: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "# Three\nfixed", Draft: true, Prerelease: true}
	if got[0] != want || got[50].Tag != "v0" {
		t.Errorf("first = %+v, last = %q", got[0], got[50].Tag)
	}
	if a, u := doer.requests[0].Header.Get("Accept"), doer.requests[0].Header.Get("User-Agent"); a != "application/json" || u != "skipper-cd" {
		t.Errorf("headers = Accept %q, User-Agent %q", a, u)
	}
}

func TestReleases_GiteaReadsAtMostSixPages(t *testing.T) {
	var replies []reply
	for page := 1; page <= 6; page++ {
		replies = append(replies, reply{giteaList(page), 200, nil, giteaReleases(50)})
	}
	doer := newFake(t, replies...)
	got, err := New(doer).Releases(context.Background(), giteaSrc)
	if err != nil || len(got) != 300 || len(doer.requests) != 6 {
		t.Errorf("releases = %d in %d requests, %v, want 300 in 6", len(got), len(doer.requests), err)
	}
}

func TestReleases_GiteaNamesWhatWentWrong(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply reply
		check func(error) bool
	}{
		{"not found", reply{giteaList(1), 404, nil, ""}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"429 with no time", reply{giteaList(1), 429, nil, ""}, func(err error) bool {
			var limited RateLimitedError
			return errors.As(err, &limited) && limited.Host == "git.example.com:3000" && limited.Until.IsZero()
		}},
		{"redirect", reply{giteaList(1), 301, nil, ""}, func(err error) bool { return err.Error() == "relnotes: git.example.com:3000 answered 301" }},
		{"too large", reply{giteaList(1), 200, nil, strings.Repeat(" ", 32<<20+1)}, func(err error) bool { return errors.Is(err, ErrTooLarge) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := New(newFake(t, tc.reply)).Releases(context.Background(), giteaSrc); err == nil || !tc.check(err) || got != nil {
				t.Errorf("releases = %v, error = %v", got, err)
			}
		})
	}
	t.Run("an empty list is no error", func(t *testing.T) {
		doer := newFake(t, reply{giteaList(1), 200, nil, "[]"})
		got, err := New(doer).Releases(context.Background(), giteaSrc)
		if err != nil || !slices.Equal(tags(got), nil) || len(doer.requests) != 1 {
			t.Errorf("releases = %v, %v in %d requests", tags(got), err, len(doer.requests))
		}
	})
}
