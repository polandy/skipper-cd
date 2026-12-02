package mcpserver

import (
	"bufio"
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
	pathLogs     = "/api/v1/logs"
	// pathContainerLogs is followed by the stack name.
	pathContainerLogs = "/api/container-logs/"
)

// Client limits per request: a timeout and a refused body size.
const (
	requestTimeout   = 15 * time.Second
	maxResponseBytes = 16 << 20
	maxErrorBytes    = 4 << 10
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
	resp, err := c.open(ctx, path, query, "application/json")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("GET %s: reading the answer: %w", path, err)
	}
	if len(body) > maxResponseBytes {
		return fmt.Errorf("GET %s: answer exceeds %d bytes", path, maxResponseBytes)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: decoding the answer: %w", path, err)
	}
	return nil
}

// open sends GET path?query and returns a 200 response; any other status becomes a statusError.
func (c *Client) open(ctx context.Context, path string, query url.Values, accept string) (*http.Response, error) {
	u := *c.base
	u.Path = path
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Host = c.host
	req.Header.Set("Accept", accept)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("skipper API unreachable at %s: %w", c.base.Host, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
		return nil, statusError(path, resp.StatusCode, string(body))
	}
	return resp, nil
}

// tailEvents returns the data of the last n events of the finite SSE stream at GET path?query, each cut to maxBytes;
// cut reports a stream that broke off (a timeout, a dropped connection) after some events, which it still returns.
func (c *Client) tailEvents(ctx context.Context, path string, query url.Values, n, maxBytes int) (events []string, cut bool, err error) {
	resp, err := c.open(ctx, path, query, "text/event-stream")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	r := bufio.NewReader(resp.Body)
	ring := make([]string, 0, n)
	for {
		line, err := readCapped(r, maxBytes)
		if data, ok := strings.CutPrefix(line, "data: "); ok && err == nil {
			if len(ring) == n {
				ring = append(ring[:0], ring[1:]...)
			}
			ring = append(ring, data)
		}
		switch {
		case errors.Is(err, io.EOF):
			return ring, false, nil
		case err != nil && len(ring) > 0 && ctx.Err() == nil:
			return ring, true, nil
		case err != nil:
			return nil, false, fmt.Errorf("GET %s: reading the stream: %w", path, err)
		}
	}
}

// readCapped reads one line without its line ending, keeping at most maxBytes of it; a line the stream cut short comes with the error.
func readCapped(r *bufio.Reader, maxBytes int) (string, error) {
	var b []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if room := maxBytes - len(b); room > 0 {
			b = append(b, chunk[:min(len(chunk), room)]...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), err
		}
	}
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

// containerLogsPath is the unescaped container-log stream path of one stack; open escapes it.
func containerLogsPath(stack string) string { return pathContainerLogs + stack }

// deployPath is the path of one deploy event.
func deployPath(id int64) string { return pathDeploys + "/" + strconv.FormatInt(id, 10) }
