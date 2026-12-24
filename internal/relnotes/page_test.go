package relnotes

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

var pageSrc = Source{Kind: KindPage, Host: "example.com", Page: "https://example.com/releases/{version}"}

const pageURL = "https://example.com/releases/1.2.0"

func TestPage_ReducesTheAnswerToText(t *testing.T) {
	document := "<!DOCTYPE html>\n<html lang=\"en\">\n<head><meta charset=\"utf-8\"><title>Site</title></head>\n" +
		"<body class=\"x\"><header></header><nav></nav><main><article><section>\n<h1>1.2.0</h1>\n<p>Set <code>&lt;hostname&gt;</code>.</p>\n</section></article><aside></aside></main><footer></footer></body></html>"
	for _, tc := range []struct{ name, body, want string }{
		{"an HTML document", document, "## 1.2.0\n\nSet <hostname>."},
		{"an HTML document with a byte order mark", "\ufeff" + document, "## 1.2.0\n\nSet <hostname>."},
		{"Markdown keeps its placeholders", "# 1.2.0\r\nSet <main> to `<head>`.", "# 1.2.0\nSet <main> to `<head>`."},
		{"an empty answer", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doer := newFake(t, reply{pageURL, 200, nil, tc.body})
			got, err := New(doer).Page(context.Background(), pageSrc, "1.2.0")
			want := Release{Tag: "1.2.0", URL: pageURL, Text: tc.want}
			if err != nil || got != want {
				t.Errorf("Page = %+v, %v, want %+v", got, err, want)
			}
			if len(doer.requests) != 1 || doer.requests[0].Header.Get("User-Agent") != "skipper-cd" {
				t.Errorf("requests = %v", doer.requests)
			}
		})
	}
}

func TestPage_CutsALongText(t *testing.T) {
	body := strings.Repeat(strings.Repeat("a", 1023)+"\n", 300)
	got, err := New(newFake(t, reply{pageURL, 200, nil, body})).Page(context.Background(), pageSrc, "1.2.0")
	if err != nil || !got.Cut || len(got.Text) != 256<<10-1 {
		t.Errorf("Cut = %v, %d bytes, %v", got.Cut, len(got.Text), err)
	}
}

func TestPage_EscapesTheVersion(t *testing.T) {
	const escaped = "https://example.com/releases/1.0.0%2F..%2Fx"
	doer := newFake(t, reply{escaped, 200, nil, "notes"})
	got, err := New(doer).Page(context.Background(), pageSrc, "1.0.0/../x")
	if err != nil || got.URL != escaped || len(doer.requests) != 1 {
		t.Errorf("Page = %+v, %v in %d requests", got, err, len(doer.requests))
	}
	for _, version := range []string{"", ".", ".."} {
		doer := newFake(t)
		_, err := New(doer).Page(context.Background(), pageSrc, version)
		if err == nil || !strings.Contains(err.Error(), "is no version") || len(doer.requests) != 0 {
			t.Errorf("Page(%q) error = %v in %d requests", version, err, len(doer.requests))
		}
	}
}

func TestPage_RedirectToAnotherHostIsRefused(t *testing.T) {
	doer := newFake(t, reply{pageURL, 302, map[string]string{"Location": "https://evil.example/x"}, ""})
	_, err := New(doer).Page(context.Background(), pageSrc, "1.2.0")
	if err == nil || err.Error() != "relnotes: example.com answered 302" {
		t.Errorf("error = %v", err)
	}
	if len(doer.requests) != 1 {
		t.Errorf("requests = %d, want 1", len(doer.requests))
	}
}

// followingDoer answers as *http.Client does after a redirect: with the last request on the response.
type followingDoer struct{ to string }

func (d followingDoer) Do(*http.Request) (*http.Response, error) {
	last, err := http.NewRequest(http.MethodGet, d.to, nil)
	body := io.NopCloser(strings.NewReader("notes"))
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body, Request: last}, err
}

func TestPage_AnswerOfAFollowedRedirect(t *testing.T) {
	for _, to := range []string{"https://evil.example/x", "http://example.com/releases/1.2.0"} {
		got, err := New(followingDoer{to}).Page(context.Background(), pageSrc, "1.2.0")
		want := "relnotes: example.com redirected to " + to + ", which is not read"
		if err == nil || err.Error() != want || got != (Release{}) {
			t.Errorf("Page = %+v, %v, want %s", got, err, want)
		}
	}
	got, err := New(followingDoer{"https://example.com/moved"}).Page(context.Background(), pageSrc, "1.2.0")
	if err != nil || got.Text != "notes" || got.URL != pageURL {
		t.Errorf("same host: Page = %+v, %v", got, err)
	}
}

func TestPage_NamesWhatWentWrong(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply reply
		check func(error) bool
	}{
		{"not found", reply{pageURL, 404, nil, ""}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"429", reply{pageURL, 429, nil, ""}, func(err error) bool {
			var limited RateLimitedError
			return errors.As(err, &limited) && limited.Host == "example.com"
		}},
		{"too large to read", reply{pageURL, 200, nil, strings.Repeat(" ", 32<<20+1)}, func(err error) bool { return errors.Is(err, ErrTooLarge) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(newFake(t, tc.reply)).Page(context.Background(), pageSrc, "1.2.0"); err == nil || !tc.check(err) {
				t.Errorf("error = %v", err)
			}
		})
	}
	t.Run("a source that is no page", func(t *testing.T) {
		_, err := New(newFake(t)).Page(context.Background(), giteaSrc, "1.2.0")
		if want := `relnotes: a "gitea" source has no page per version`; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	})
}
