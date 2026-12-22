package peers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/events"
)

// peerAuditLimit bounds the deploy records pulled per peer per poll.
const peerAuditLimit = 100

// auditPathV1 is the contract route (ADR-0039).
const auditPathV1 = "/api/v1/audit"

// fannedStates is the snapshot subset the merged views need (ADR-0048); control state like autosync is dropped.
var fannedStates = []string{events.StateStacks, events.StateHealth, events.StateHealthWatch, events.StateAppLinks}

// httpClient is the production Client.
type httpClient struct {
	hc *http.Client
}

// NewHTTPClient returns a Client reading peers through a copy of hc that follows no redirect.
func NewHTTPClient(hc *http.Client) Client {
	own := *hc
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &httpClient{hc: &own}
}

// Fetch errors when the snapshot fails; audit is best-effort and never marks the peer unreachable.
func (c *httpClient) Fetch(ctx context.Context, baseURL string) (Data, error) {
	baseURL = normalizeBaseURL(baseURL)
	snap, err := getJSON[map[string]json.RawMessage](ctx, c.hc, baseURL+"/api/v1/snapshot")
	if err != nil {
		return Data{}, err
	}
	data := Data{State: make(map[string]json.RawMessage, len(fannedStates))}
	for _, name := range fannedStates {
		if v, ok := (*snap)[name]; ok {
			data.State[name] = v
		}
	}

	deploys, err := c.fetchAudit(ctx, baseURL)
	if err != nil {
		// Best-effort: keep the peer's live state, just omit its deploy rows.
		slog.Warn("peer audit fetch failed", "peer", baseURL, "err", err)
	} else {
		data.Deploys = deploys
	}
	return data, nil
}

func (c *httpClient) fetchAudit(ctx context.Context, baseURL string) ([]audit.Record, error) {
	deploys, err := getJSON[[]audit.Record](ctx, c.hc, fmt.Sprintf("%s%s?limit=%d", baseURL, auditPathV1, peerAuditLimit))
	if err != nil {
		return nil, err
	}
	return *deploys, nil
}

// maxPeerResponseBytes caps one peer response; a larger body fails the decode as truncated JSON.
const maxPeerResponseBytes = 32 << 20

// getJSON ignores unknown fields, the version-skew tolerance the fan-in relies on.
func getJSON[T any](ctx context.Context, hc *http.Client, url string) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(url, resp)
	}
	var v T
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxPeerResponseBytes)).Decode(&v); err != nil {
		return nil, fmt.Errorf("GET %s: decode: %w", url, err)
	}
	return &v, nil
}

func statusError(url string, resp *http.Response) error {
	// Location fails on a response without that header, leaving nothing to name.
	if target, err := resp.Location(); err == nil && resp.StatusCode/100 == 3 {
		return fmt.Errorf("GET %s: status %s: redirect to %s is not followed; set peers[].url to the address the peer itself answers on",
			url, resp.Status, target.Redacted())
	}
	return fmt.Errorf("GET %s: status %s", url, resp.Status)
}

func normalizeBaseURL(u string) string { return strings.TrimRight(u, "/") }
