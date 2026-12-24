package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// tagsPageSize is requested per page; registries may cap it and paginate via Link.
const tagsPageSize = "1000"

// maxTagsPages stops a misbehaving registry looping the client forever.
const maxTagsPages = 10

// requestTimeout bounds one request, body included, so a silent registry cannot hang the check.
const requestTimeout = 15 * time.Second

// maxBodyBytes caps a decoded body; maxDrainBytes caps the drain that keeps a connection reusable.
const (
	maxBodyBytes  = 4 << 20
	maxDrainBytes = 64 << 10
)

var (
	errBodyTooLarge = errors.New("registry response body too large")
	// ErrTooManyTagPages reports a tag list cut off at maxTagsPages, whose newest tag is unknown.
	ErrTooManyTagPages = errors.New("registry tag list is longer than the check reads")
	// errForeignURL refuses a server-supplied URL pointing away from the registry asked.
	errForeignURL = errors.New("registry named a URL it may not send the client to")
)

// Index types lead: a per-arch digest would never match the local RepoDigests.
const manifestAccept = "application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json"

// Doer sends an HTTP request. *http.Client satisfies it; tests inject a fake.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Credentials resolves a registry host's login; ok=false means anonymous.
type Credentials func(host string) (user, pass string, ok bool)

// Client lists a repository's tags and resolves a tag's digest, using the v2 challenge auth flow.
type Client struct {
	doer  Doer
	creds Credentials
	// scheme forces one scheme for every host (tests); "" uses schemeFor.
	scheme string
}

// New builds a Client; a nil doer is bounded by requestTimeout, nil creds is anonymous.
func New(doer Doer, creds Credentials) *Client {
	if doer == nil {
		doer = &http.Client{Timeout: requestTimeout}
	}
	return &Client{doer: doer, creds: creds}
}

// schemeFor uses HTTPS except plain HTTP for loopback hosts, as docker does.
func (c *Client) schemeFor(host string) string {
	if c.scheme != "" {
		return c.scheme
	}
	bare := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		bare = h
	}
	if bare == "localhost" || net.ParseIP(bare).IsLoopback() {
		return "http"
	}
	return "https"
}

// Tags lists the repository's tags for imageRef, following pagination.
func (c *Client) Tags(ctx context.Context, imageRef string) ([]string, error) {
	ref, err := ParseReference(imageRef)
	if err != nil {
		return nil, err
	}
	scheme := c.schemeFor(ref.Host)
	next := fmt.Sprintf("%s://%s/v2/%s/tags/list?n=%s", scheme, ref.Host, ref.Repo, tagsPageSize)
	var tags []string
	for page := 0; next != "" && page < maxTagsPages; page++ {
		resp, err := c.do(ctx, http.MethodGet, next, "", ref)
		if err != nil {
			return nil, err
		}
		var body struct {
			Tags []string `json:"tags"`
		}
		err = decodeJSON(resp.Body, &body)
		closeBody(resp)
		if err != nil {
			return nil, fmt.Errorf("%s: parse tags list: %w", ref, err)
		}
		tags = append(tags, body.Tags...)
		if next, err = nextPageURL(resp, next); err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
	}
	if next != "" {
		return nil, fmt.Errorf("%s: %w (%d pages)", ref, ErrTooManyTagPages, maxTagsPages)
	}
	return tags, nil
}

// ManifestDigest resolves the tag's current digest by HEAD, which spends no Docker Hub pull tokens.
func (c *Client) ManifestDigest(ctx context.Context, imageRef string) (string, error) {
	ref, err := ParseReference(imageRef)
	if err != nil {
		return "", err
	}
	u := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", c.schemeFor(ref.Host), ref.Host, ref.Repo, ref.Tag)
	resp, err := c.do(ctx, http.MethodHead, u, manifestAccept, ref)
	if err != nil {
		return "", err
	}
	defer closeBody(resp)
	digest := resp.Header.Get("Docker-Content-Digest")
	if digest == "" {
		return "", fmt.Errorf("%s: registry returned no Docker-Content-Digest", ref)
	}
	return digest, nil
}

// do answers a 401 challenge with one authenticated retry; the caller closes the body.
func (c *Client) do(ctx context.Context, method, rawURL, accept string, ref Reference) (*http.Response, error) {
	resp, err := c.send(ctx, method, rawURL, accept, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		closeBody(resp)
		auth, err := c.authorization(ctx, challenge, ref)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		if resp, err = c.send(ctx, method, rawURL, accept, auth); err != nil {
			return nil, err
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		closeBody(resp)
		return nil, fmt.Errorf("%s: registry returned %s", ref, resp.Status)
	}
	return resp, nil
}

func (c *Client) send(ctx context.Context, method, rawURL, accept, authorization string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	return c.doer.Do(req)
}

// authorization answers a challenge with a bearer token or basic credentials; anonymous basic cannot succeed.
func (c *Client) authorization(ctx context.Context, challenge string, ref Reference) (string, error) {
	scheme, params := parseChallenge(challenge)
	user, pass, haveCreds := "", "", false
	if c.creds != nil {
		user, pass, haveCreds = c.creds(ref.Host)
	}
	switch scheme {
	case "bearer":
		token, err := c.fetchToken(ctx, params, c.schemeFor(ref.Host), ref, user, pass, haveCreds)
		if err != nil {
			return "", err
		}
		return "Bearer " + token, nil
	case "basic":
		if !haveCreds {
			return "", fmt.Errorf("registry requires credentials and none are configured")
		}
		return "Basic " + basicAuth(user, pass), nil
	default:
		return "", fmt.Errorf("unsupported auth challenge %q", challenge)
	}
}

// fetchToken requests a bearer token from a realm that passed checkRealm.
func (c *Client) fetchToken(ctx context.Context, params map[string]string, scheme string, ref Reference, user, pass string, haveCreds bool) (string, error) {
	realm := params["realm"]
	if realm == "" {
		return "", fmt.Errorf("bearer challenge without realm")
	}
	if err := checkRealm(realm, scheme, ref); err != nil {
		return "", err
	}
	q := url.Values{}
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + ref.Repo + ":pull"
	}
	q.Set("scope", scope)

	auth := ""
	if haveCreds {
		auth = "Basic " + basicAuth(user, pass)
	}
	resp, err := c.send(ctx, http.MethodGet, realm+"?"+q.Encode(), "", auth)
	if err != nil {
		return "", err
	}
	defer closeBody(resp)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token endpoint returned %s", resp.Status)
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := decodeJSON(resp.Body, &body); err != nil {
		return "", fmt.Errorf("parse token response: %w", err)
	}
	if body.Token != "" {
		return body.Token, nil
	}
	if body.AccessToken != "" {
		return body.AccessToken, nil
	}
	return "", fmt.Errorf("token endpoint returned no token")
}

// parseChallenge splits WWW-Authenticate into a lowercased scheme and its parameters.
func parseChallenge(header string) (string, map[string]string) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(header), " ")
	params := map[string]string{}
	for _, part := range strings.Split(rest, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			params[strings.ToLower(k)] = strings.Trim(v, `"`)
		}
	}
	return strings.ToLower(scheme), params
}

// checkRealm keeps a challenge from aiming credentials at an unrelated host: HTTPS and the registry's own site only.
func checkRealm(realm, scheme string, ref Reference) error {
	u, err := url.Parse(realm)
	if err != nil || !u.IsAbs() {
		return fmt.Errorf("%w: token realm %q is not an absolute URL", errForeignURL, realm)
	}
	if u.Scheme != "https" && u.Scheme != scheme {
		return fmt.Errorf("%w: token realm %q is not HTTPS", errForeignURL, realm)
	}
	if siteOf(u.Hostname()) != siteOf(hostname(ref.Host)) {
		return fmt.Errorf("%w: token realm %q is not on registry %s's domain", errForeignURL, realm, ref.Host)
	}
	return nil
}

// siteOf drops the first label of a 3+ label host (no public-suffix list); an IP is its own site.
func siteOf(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if net.ParseIP(host) != nil {
		return host
	}
	if labels := strings.Split(host, "."); len(labels) >= 3 {
		return strings.Join(labels[1:], ".")
	}
	return host
}

// hostname strips an optional port from a registry host.
func hostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// nextPageURL returns the rel="next" target; errForeignURL when it leaves the registry's scheme and host.
func nextPageURL(resp *http.Response, pageURL string) (string, error) {
	link := resp.Header.Get("Link")
	if link == "" || !strings.Contains(link, `rel="next"`) {
		return "", nil
	}
	start := strings.Index(link, "<")
	end := strings.Index(link, ">")
	if start < 0 || end <= start {
		return "", nil
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return "", err
	}
	target, err := base.Parse(link[start+1 : end])
	if err != nil {
		return "", fmt.Errorf("parse pagination link: %w", err)
	}
	if target.Scheme != base.Scheme || target.Host != base.Host {
		return "", fmt.Errorf("%w: pagination link %q", errForeignURL, target.Redacted())
	}
	return target.String(), nil
}

// decodeJSON reads at most maxBodyBytes; longer is errBodyTooLarge.
func decodeJSON(body io.Reader, v any) error {
	data, err := io.ReadAll(io.LimitReader(body, maxBodyBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBodyBytes {
		return fmt.Errorf("%w (over %d bytes)", errBodyTooLarge, maxBodyBytes)
	}
	return json.Unmarshal(data, v)
}

func closeBody(resp *http.Response) {
	// Capped drain keeps the connection reusable without reading an endless body.
	_, _ = io.CopyN(io.Discard, resp.Body, maxDrainBytes)
	_ = resp.Body.Close()
}
