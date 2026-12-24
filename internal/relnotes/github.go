package relnotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Release is one release of a forge's list.
type Release struct {
	Tag               string
	URL               string // the release's page, built by code
	Published         time.Time
	Text              string
	Draft, Prerelease bool
	Cut               bool // the text was longer than the limit
	LinkOnly          bool // the text is only a pointer to another page
}

// Doer sends an HTTP request. *http.Client satisfies it; tests inject a fake.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

const (
	githubAPI = "https://api.github.com"
	userAgent = "skipper-cd"
	maxPages  = 3
	// Every release lists its assets: 100 releases of a large repository are 15 MB.
	maxPageBytes  = 32 << 20
	maxDrainBytes = 4 << 10
)

var nextLinkRe = regexp.MustCompile(`<([^>]*)>\s*;\s*rel="next"`)

// Client reads release lists and keeps each list with its ETag in memory.
type Client struct {
	doer Doer
	now  func() time.Time

	mu   sync.Mutex
	kept map[Source]keptList
}

type keptList struct {
	etag     string // of the first page
	releases []Release
}

// New returns a Client that sends its requests through doer.
func New(doer Doer) *Client {
	return &Client{doer: doer, now: time.Now, kept: map[Source]keptList{}}
}

// The errors a caller tells apart.
var (
	ErrNotFound = errors.New("relnotes: repository or release list not found")
	ErrTooLarge = errors.New("relnotes: answer larger than the limit")
)

// RateLimitedError says that a host refuses requests until Until; zero when the host named no time.
type RateLimitedError struct {
	Host  string
	Until time.Time
}

func (e RateLimitedError) Error() string {
	if e.Until.IsZero() {
		return fmt.Sprintf("relnotes: %s limits the request rate", e.Host)
	}
	return fmt.Sprintf("relnotes: %s limits the request rate until %s", e.Host, e.Until.UTC().Format(time.RFC3339))
}

// Releases returns the release list of src; the caller's context sets the time limit.
func (c *Client) Releases(ctx context.Context, src Source) ([]Release, error) {
	if src.Kind != KindGitHub {
		return nil, fmt.Errorf("relnotes: releases of a %q source are not read", src.Kind)
	}
	c.mu.Lock()
	kept := c.kept[src]
	c.mu.Unlock()

	repo := url.PathEscape(src.Owner) + "/" + url.PathEscape(src.Repo)
	next := githubAPI + "/repos/" + repo + "/releases?per_page=100"
	var releases []Release
	etag := ""
	for page := 0; page < maxPages && next != ""; page++ {
		ifNoneMatch := ""
		if page == 0 {
			ifNoneMatch = kept.etag
		}
		answer, err := c.get(ctx, next, ifNoneMatch)
		if err != nil {
			return nil, err
		}
		if answer.unchanged {
			return slices.Clone(kept.releases), nil
		}
		if page == 0 {
			etag = answer.etag
		}
		for _, r := range answer.releases {
			releases = append(releases, r.release(repo))
		}
		next = answer.next
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if etag == "" {
		delete(c.kept, src)
	} else {
		c.kept[src] = keptList{etag: etag, releases: slices.Clone(releases)}
	}
	return releases, nil
}

// githubRelease is the part of the API's answer that is read; its html_url is not trusted.
type githubRelease struct {
	Tag        string    `json:"tag_name"`
	Published  time.Time `json:"published_at"`
	Body       string    `json:"body"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
}

func (r githubRelease) release(repo string) Release {
	text, cut, linkOnly := noteText(r.Body)
	return Release{
		Tag:       r.Tag,
		URL:       "https://" + hostGitHub + "/" + repo + "/releases/tag/" + url.PathEscape(r.Tag),
		Published: r.Published,
		Text:      text,
		Draft:     r.Draft, Prerelease: r.Prerelease,
		Cut: cut, LinkOnly: linkOnly,
	}
}

type page struct {
	releases  []githubRelease
	etag      string
	next      string // "" on the last page
	unchanged bool   // 304 to If-None-Match
}

// get reads one page of a list.
func (c *Client) get(ctx context.Context, pageURL, ifNoneMatch string) (page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return page{}, fmt.Errorf("relnotes: build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	host := req.URL.Host
	resp, err := c.doer.Do(req)
	if err != nil {
		return page{}, fmt.Errorf("relnotes: request to %s: %w", host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified && ifNoneMatch != "" {
		return page{unchanged: true}, nil
	}
	if resp.StatusCode != http.StatusOK {
		// Capped drain keeps the connection reusable.
		_, _ = io.CopyN(io.Discard, resp.Body, maxDrainBytes)
		return page{}, c.statusError(host, resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return page{}, fmt.Errorf("relnotes: read answer of %s: %w", host, err)
	}
	if len(data) > maxPageBytes {
		return page{}, fmt.Errorf("%w: a page of %s is over %d bytes", ErrTooLarge, host, maxPageBytes)
	}
	p := page{etag: resp.Header.Get("ETag")}
	if err := json.Unmarshal(data, &p.releases); err != nil {
		return page{}, fmt.Errorf("relnotes: decode answer of %s: %w", host, err)
	}
	p.next, err = nextPage(resp.Header.Get("Link"), req.URL)
	return p, err
}

func (c *Client) statusError(host string, resp *http.Response) error {
	status := resp.StatusCode
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	retryAfter := resp.Header.Get("Retry-After")
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	if (status == http.StatusForbidden || status == http.StatusTooManyRequests) && (exhausted || retryAfter != "") {
		return RateLimitedError{Host: host, Until: c.retryTime(retryAfter, resp.Header.Get("X-RateLimit-Reset"))}
	}
	return fmt.Errorf("relnotes: %s answered %d", host, status)
}

// retryTime prefers Retry-After: it belongs to the refusal, the reset time to the hourly window.
func (c *Client) retryTime(retryAfter, reset string) time.Time {
	if seconds, err := strconv.Atoi(retryAfter); err == nil {
		return c.now().Add(time.Duration(seconds) * time.Second)
	}
	if at, err := http.ParseTime(retryAfter); err == nil {
		return at
	}
	if unix, err := strconv.ParseInt(reset, 10, 64); err == nil {
		return time.Unix(unix, 0)
	}
	return time.Time{}
}

// nextPage returns the rel="next" target of a Link header, refused when it leaves the host.
func nextPage(link string, current *url.URL) (string, error) {
	m := nextLinkRe.FindStringSubmatch(link)
	if m == nil {
		return "", nil
	}
	target, err := current.Parse(m[1])
	if err != nil || target.Scheme != current.Scheme || target.Host != current.Host || target.User != nil {
		return "", fmt.Errorf("relnotes: %s links the next page to %q", current.Host, m[1])
	}
	return target.String(), nil
}
