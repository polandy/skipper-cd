package relnotes

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	listURL = "https://api.github.com/repos/o/r/releases?per_page=100"
	page2   = "https://api.github.com/repositories/1/releases?per_page=100&page=2"
	page3   = "https://api.github.com/repositories/1/releases?per_page=100&page=3"
	page4   = "https://api.github.com/repositories/1/releases?per_page=100&page=4"
)

var src = Source{Kind: KindGitHub, Host: "github.com", Owner: "o", Repo: "r"}

type reply struct {
	url    string
	status int
	header map[string]string
	body   string
}

// countingBody records whether the answer's body was read.
type countingBody struct {
	io.Reader
	reads *int
}

func (b countingBody) Read(p []byte) (int, error) { *b.reads++; return b.Reader.Read(p) }
func (countingBody) Close() error                 { return nil }

// fakeDoer answers the expected requests in order and fails the test on any other.
type fakeDoer struct {
	t        *testing.T
	replies  []reply
	requests []*http.Request
	reads    []int
}

func newFake(t *testing.T, replies ...reply) *fakeDoer {
	return &fakeDoer{t: t, replies: replies, reads: make([]int, len(replies))}
}

func (f *fakeDoer) Do(req *http.Request) (*http.Response, error) {
	i := len(f.requests)
	f.requests = append(f.requests, req)
	if i >= len(f.replies) || req.URL.String() != f.replies[i].url || req.Method != http.MethodGet {
		f.t.Errorf("unexpected request %d: %s %s", i, req.Method, req.URL)
		return nil, errors.New("unexpected request")
	}
	r := f.replies[i]
	header := http.Header{}
	for k, v := range r.header {
		header.Set(k, v)
	}
	return &http.Response{StatusCode: r.status, Header: header, Body: countingBody{strings.NewReader(r.body), &f.reads[i]}}, nil
}

func next(url string) map[string]string {
	return map[string]string{"Link": `<` + url + `>; rel="next", <` + page4 + `>; rel="last"`}
}

func tags(rs []Release) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Tag)
	}
	return out
}

func TestReleases_GitHubReadsUpToThreePages(t *testing.T) {
	doer := newFake(t,
		reply{listURL, 200, next(page2), `[{"tag_name":"app/v3","html_url":"https://evil.example","published_at":"2026-01-02T03:04:05Z","body":"# Three\r\nfixed","draft":true,"prerelease":true}]`},
		reply{page2, 200, next(page3), `[{"tag_name":"v2","published_at":null,"body":null}]`},
		reply{page3, 200, next(page4), `[{"tag_name":"v1"}]`},
	)
	got, err := New(doer).Releases(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	want := []Release{
		{Tag: "app/v3", URL: "https://github.com/o/r/releases/tag/app%2Fv3", Published: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "# Three\nfixed", Draft: true, Prerelease: true},
		{Tag: "v2", URL: "https://github.com/o/r/releases/tag/v2"},
		{Tag: "v1", URL: "https://github.com/o/r/releases/tag/v1"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("releases = %+v, want %+v", got, want)
	}
	if len(doer.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(doer.requests))
	}
	for _, req := range doer.requests {
		if a, u := req.Header.Get("Accept"), req.Header.Get("User-Agent"); a != "application/vnd.github+json" || u != "skipper-cd" {
			t.Errorf("headers = Accept %q, User-Agent %q", a, u)
		}
	}
}

func TestReleases_SendsETagAndReusesTheListOn304(t *testing.T) {
	doer := newFake(t,
		reply{listURL, 200, map[string]string{"ETag": `"a"`}, `[{"tag_name":"v1"}]`},
		reply{listURL, 304, nil, `[{"tag_name":"other"}]`},
		reply{listURL, 200, nil, `[{"tag_name":"v2"}]`},
		reply{listURL, 200, nil, `[{"tag_name":"v3"}]`},
	)
	c := New(doer)
	for i, want := range []string{"v1", "v1", "v2", "v3"} {
		got, err := c.Releases(context.Background(), src)
		if err != nil || !slices.Equal(tags(got), []string{want}) {
			t.Fatalf("call %d = %v, %v, want %s", i, tags(got), err, want)
		}
		got[0].Tag = "changed by the caller"
	}
	var sent []string
	for _, req := range doer.requests {
		sent = append(sent, req.Header.Get("If-None-Match"))
	}
	if want := []string{"", `"a"`, `"a"`, ""}; !slices.Equal(sent, want) {
		t.Errorf("If-None-Match = %q, want %q", sent, want)
	}
	if doer.reads[0] == 0 {
		t.Fatal("the first body was not read, the counter proves nothing")
	}
	if doer.reads[1] != 0 {
		t.Errorf("the 304 answer's body was read %d times", doer.reads[1])
	}
}

func TestReleases_RateLimitedNamesTheTime(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	reset := strconv.FormatInt(now.Add(time.Hour).Unix(), 10)
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		until  time.Time
	}{
		{"primary limit", 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": reset}, now.Add(time.Hour)},
		{"retry after seconds", 429, map[string]string{"Retry-After": "90"}, now.Add(90 * time.Second)},
		{"retry after a date", 403, map[string]string{"Retry-After": now.Add(time.Minute).Format(http.TimeFormat)}, now.Add(time.Minute)},
		{"no usable time", 429, map[string]string{"X-RateLimit-Remaining": "0"}, time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(newFake(t, reply{listURL, tc.status, tc.header, ""}))
			c.now = func() time.Time { return now }
			_, err := c.Releases(context.Background(), src)
			var limited RateLimitedError
			if !errors.As(err, &limited) || limited.Host != "api.github.com" || !limited.Until.Equal(tc.until) {
				t.Errorf("error = %#v, want rate limited until %v", err, tc.until)
			}
		})
	}
	t.Run("a 403 without the headers is no rate limit", func(t *testing.T) {
		_, err := New(newFake(t, reply{listURL, 403, map[string]string{"X-RateLimit-Remaining": "12"}, ""})).Releases(context.Background(), src)
		if err == nil || err.Error() != "relnotes: api.github.com answered 403" {
			t.Errorf("error = %v", err)
		}
	})
}

func TestReleases_UnknownRepositoryIsNotFound(t *testing.T) {
	_, err := New(newFake(t, reply{listURL, 404, nil, ""})).Releases(context.Background(), src)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
	for _, tc := range []struct {
		name, want string
		replies    []reply
		src        Source
	}{
		{"server error", "relnotes: api.github.com answered 500", []reply{{listURL, 500, nil, ""}}, src},
		{"304 with nothing kept", "relnotes: api.github.com answered 304", []reply{{listURL, 304, nil, ""}}, src},
		{"bad JSON", "relnotes: decode answer of api.github.com: unexpected end of JSON input", []reply{{listURL, 200, nil, "["}}, src},
		{"next page on another host", `relnotes: api.github.com links the next page to "https://evil.example/x"`, []reply{{listURL, 200, next("https://evil.example/x"), "[]"}}, src},
		{"a GitLab source without its host", `relnotes: releases of a "gitlab" source are not read`, nil, Source{Kind: KindGitLab}},
		{"a Gitea source without its host", `relnotes: releases of a "gitea" source are not read`, nil, Source{Kind: KindGitea, Owner: "o", Repo: "r"}},
		{"a page source", `relnotes: releases of a "page" source are not read`, nil, pageSrc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(newFake(t, tc.replies...)).Releases(context.Background(), tc.src)
			if err == nil || err.Error() != tc.want {
				t.Errorf("error = %v, want %s", err, tc.want)
			}
		})
	}
}

// The 100 releases of go-gitea/gitea, assets included, were 15 MB when measured.
func TestReleases_ReadsAPageAsLargeAsRealRepositoriesSend(t *testing.T) {
	body := `[{"tag_name":"v1","assets":[{"name":"` + strings.Repeat("a", 16<<20) + `"}]}]`
	got, err := New(newFake(t, reply{listURL, 200, nil, body})).Releases(context.Background(), src)
	if err != nil || !slices.Equal(tags(got), []string{"v1"}) {
		t.Errorf("releases = %v, %v, want v1", tags(got), err)
	}
}

func TestReleases_OversizedAnswerIsRefused(t *testing.T) {
	atLimit := "[]" + strings.Repeat(" ", 32<<20-2)
	if _, err := New(newFake(t, reply{listURL, 200, nil, atLimit})).Releases(context.Background(), src); err != nil {
		t.Errorf("a page of exactly 32 MB: %v", err)
	}
	doer := newFake(t, reply{listURL, 200, next(page2), "[]"}, reply{page2, 200, nil, atLimit + " "})
	if _, err := New(doer).Releases(context.Background(), src); !errors.Is(err, ErrTooLarge) {
		t.Errorf("error = %v, want ErrTooLarge", err)
	}
}
