package icons

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// fetchFormats are tried in order; not every dashboard-icons icon exists as SVG.
var fetchFormats = []struct {
	dir         string // icon-set subdirectory and file extension (without dot)
	contentType string
}{
	{"svg", "image/svg+xml"},
	{"png", "image/png"},
	{"webp", "image/webp"},
}

// maxIconBytes caps one fetched icon.
const maxIconBytes = 1 << 20

// HTTPFetcher fetches from an HTTP icon set; a slug missing in every format is a definitive miss.
type HTTPFetcher struct {
	// BaseURL is the icon set root; a request path is BaseURL/<fmt>/<slug>.<fmt>.
	BaseURL string
	// Client sends the requests (nil = http.DefaultClient); give it a Timeout in production.
	Client *http.Client
}

// NewHTTPFetcher returns an HTTPFetcher for baseURL; a nil client selects http.DefaultClient.
func NewHTTPFetcher(baseURL string, client *http.Client) *HTTPFetcher {
	return &HTTPFetcher{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

// Fetch implements Fetcher, trying each format in fetchFormats until one hits.
func (f *HTTPFetcher) Fetch(ctx context.Context, slug string) (data []byte, contentType string, found bool, err error) {
	for _, fmtSpec := range fetchFormats {
		data, found, err = f.fetchOne(ctx, fmtSpec.dir, slug)
		if err != nil {
			return nil, "", false, err
		}
		if found {
			return data, fmtSpec.contentType, true, nil
		}
	}
	return nil, "", false, nil
}

// fetchOne reports found=false only for a 404; other non-200 statuses are transient errors.
func (f *HTTPFetcher) fetchOne(ctx context.Context, format, slug string) (data []byte, found bool, err error) {
	url := f.BaseURL + "/" + format + "/" + slug + "." + format
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}

	resp, err := f.client().Do(req)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		data, err = io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
		if err != nil {
			return nil, false, err
		}
		if len(data) > maxIconBytes {
			return nil, false, fmt.Errorf("icon source %q returned more than %d bytes", url, maxIconBytes)
		}
		return data, true, nil
	case http.StatusNotFound:
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("icon source returned %s for %q", resp.Status, url)
	}
}

func (f *HTTPFetcher) client() *http.Client {
	if f.Client != nil {
		return f.Client
	}
	return http.DefaultClient
}
