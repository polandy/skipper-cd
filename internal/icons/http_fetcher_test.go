package icons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Mirrors dashboard-icons' one-directory-per-format layout.
func iconSetServer(t *testing.T, routes map[string]struct {
	code int
	body string
}) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if route.code != http.StatusOK {
			http.Error(w, "err", route.code)
			return
		}
		_, _ = w.Write([]byte(route.body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPFetcher_Fetch(t *testing.T) {
	srv := iconSetServer(t, map[string]struct {
		code int
		body string
	}{
		"/svg/jellyfin.svg": {200, "<svg>jf</svg>"},
		"/svg/boom.svg":     {500, ""},
	})
	f := &HTTPFetcher{BaseURL: srv.URL, Client: srv.Client()}

	t.Run("svg hit", func(t *testing.T) {
		data, ct, found, err := f.Fetch(context.Background(), "jellyfin")
		if err != nil || !found {
			t.Fatalf("found=%v err=%v", found, err)
		}
		if string(data) != "<svg>jf</svg>" || ct != "image/svg+xml" {
			t.Errorf("got %q / %q", data, ct)
		}
	})

	t.Run("definitive miss when no format exists", func(t *testing.T) {
		_, _, found, err := f.Fetch(context.Background(), "ghost")
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		if found {
			t.Error("found=true, want false")
		}
	})

	t.Run("transient error on 5xx", func(t *testing.T) {
		_, _, found, err := f.Fetch(context.Background(), "boom")
		if want := "icon source returned 500"; err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
		if found {
			t.Error("found=true, want false on error")
		}
	})
}

func TestHTTPFetcher_FallsBackSvgPngWebp(t *testing.T) {
	srv := iconSetServer(t, map[string]struct {
		code int
		body string
	}{
		// svg preferred when present, even though png also exists.
		"/svg/prefer.svg": {200, "SVG"},
		"/png/prefer.png": {200, "PNG"},
		// png fallback when svg is missing.
		"/png/pngonly.png": {200, "PNG"},
		// webp fallback when svg and png are missing.
		"/webp/webponly.webp": {200, "WEBP"},
		// svg missing, png transient error → surfaces as error, no webp attempt.
		"/png/pngboom.png": {500, ""},
	})
	f := &HTTPFetcher{BaseURL: srv.URL, Client: srv.Client()}

	cases := []struct {
		slug    string
		data    string
		ct      string
		found   bool
		wantErr string
	}{
		{slug: "prefer", data: "SVG", ct: "image/svg+xml", found: true},
		{slug: "pngonly", data: "PNG", ct: "image/png", found: true},
		{slug: "webponly", data: "WEBP", ct: "image/webp", found: true},
		{slug: "pngboom", wantErr: "icon source returned 500"},
	}
	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			data, ct, found, err := f.Fetch(context.Background(), tc.slug)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err=%v", err)
			}
			if found != tc.found {
				t.Fatalf("found=%v want %v", found, tc.found)
			}
			if string(data) != tc.data || ct != tc.ct {
				t.Errorf("got %q / %q, want %q / %q", data, ct, tc.data, tc.ct)
			}
		})
	}
}

func TestHTTPFetcher_OversizedIconIsAnError(t *testing.T) {
	srv := iconSetServer(t, map[string]struct {
		code int
		body string
	}{
		"/svg/huge.svg": {200, strings.Repeat("x", maxIconBytes+1)},
		"/svg/edge.svg": {200, strings.Repeat("x", maxIconBytes)},
	})
	f := &HTTPFetcher{BaseURL: srv.URL, Client: srv.Client()}

	if _, _, found, err := f.Fetch(context.Background(), "huge"); err == nil || !strings.Contains(err.Error(), "returned more than") || found {
		t.Errorf("found=%v err=%v, want the cap error for a body past the cap", found, err)
	}
	if data, _, found, err := f.Fetch(context.Background(), "edge"); err != nil || !found || len(data) != maxIconBytes {
		t.Errorf("a body exactly at the cap must pass: found=%v err=%v len=%d", found, err, len(data))
	}
}
