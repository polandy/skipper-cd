package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The fixed read paths of skipper's HTTP API; the client never requests any other.
const (
	pathVersion  = "/api/version"
	pathSnapshot = "/api/v1/snapshot"
	pathDeploys  = "/api/v1/deploys"
	pathAudit    = "/api/v1/audit"
)

// Client limits per request: a timeout and a refused body size.
const (
	requestTimeout   = 15 * time.Second
	maxResponseBytes = 16 << 20
)

// errNotFound marks a 404 from the API, so a tool can name what is missing.
var errNotFound = errors.New("not found")

// Client reads skipper's HTTP API.
type Client struct {
	base *url.URL
	host string
	http *http.Client
}

// NewClient returns a client for the API at api (scheme and host only) sending hostHeader, default the api host.
func NewClient(api, hostHeader string) (*Client, error) {
	u, err := url.Parse(api)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("--api %q: want an http(s) base URL such as http://127.0.0.1:8080", api)
	}
	if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
		return nil, fmt.Errorf("--api %q: give scheme and host only, no path, query or credentials", api)
	}
	u.Path = ""
	if hostHeader == "" {
		hostHeader = u.Host
	}
	return &Client{base: u, host: hostHeader, http: &http.Client{Timeout: requestTimeout, CheckRedirect: refuseRedirect}}, nil
}

// refuseRedirect keeps every request on the configured host and fixed paths; the 3xx becomes a status error.
func refuseRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// get decodes the JSON answer of GET path?query into out.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := *c.base
	u.Path = path
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Host = c.host
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("skipper API unreachable at %s: %w", c.base.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("GET %s: reading the answer: %w", path, err)
	}
	if len(body) > maxResponseBytes {
		return fmt.Errorf("GET %s: answer exceeds %d bytes", path, maxResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return statusError(path, resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: decoding the answer: %w", path, err)
	}
	return nil
}

// statusError describes a non-200 answer, wrapping errNotFound for a 404.
func statusError(path string, status int, body string) error {
	var v1 struct {
		Error string `json:"error"`
	}
	msg := strings.TrimSpace(body)
	if json.Unmarshal([]byte(body), &v1) == nil && v1.Error != "" {
		msg = v1.Error
	}
	msg = capRunes(msg, 200, "…")
	switch status {
	case http.StatusNotFound:
		return fmt.Errorf("GET %s: %w: %s", path, errNotFound, msg)
	case http.StatusMisdirectedRequest:
		return fmt.Errorf("GET %s: skipper refused the Host header (%s); set --host-header to a name in allowed_hosts", path, msg)
	}
	return fmt.Errorf("GET %s: HTTP %d: %s", path, status, msg)
}

// deployPath is the path of one deploy event.
func deployPath(id int64) string { return pathDeploys + "/" + strconv.FormatInt(id, 10) }
