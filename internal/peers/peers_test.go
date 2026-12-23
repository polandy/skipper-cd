package peers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/peers"
)

// fakeClient is an injected Client whose per-URL result the test controls.
type fakeClient struct {
	mu    sync.Mutex
	data  map[string]peers.Data
	fail  map[string]bool
	calls int
}

func (f *fakeClient) Fetch(_ context.Context, baseURL string) (peers.Data, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail[baseURL] {
		return peers.Data{}, errors.New("unreachable")
	}
	return f.data[baseURL], nil
}

func testPeers() []config.Peer {
	return []config.Peer{
		{Name: "host-b", URL: "http://host-b:8001"},
		{Name: "host-c", URL: "http://host-c:8001"},
	}
}

func dataWith(deploys ...audit.Record) peers.Data {
	return peers.Data{
		State:   map[string]json.RawMessage{"health": json.RawMessage(`{"stacks":{}}`)},
		Deploys: deploys,
	}
}

func peerView(t *testing.T, s peers.State, name string) peers.PeerView {
	t.Helper()
	for _, pv := range s.Peers {
		if pv.Name == name {
			return pv
		}
	}
	t.Fatalf("peer %q not in state %+v", name, s)
	return peers.PeerView{}
}

func TestState_TagsSelfAndPeers(t *testing.T) {
	fc := &fakeClient{data: map[string]peers.Data{
		"http://host-b:8001": dataWith(audit.Record{Stack: "gitea", Status: "success"}),
		"http://host-c:8001": dataWith(),
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background())

	s := reg.State()
	if s.Self != "host-a" {
		t.Errorf("Self = %q, want host-a", s.Self)
	}
	if len(s.Peers) != 2 {
		t.Fatalf("expected 2 peers, got %d", len(s.Peers))
	}
	b := peerView(t, s, "host-b")
	if !b.Reachable || b.Stale {
		t.Errorf("host-b reachable=%v stale=%v, want reachable/not-stale", b.Reachable, b.Stale)
	}
	if len(b.Deploys) != 1 || b.Deploys[0].Stack != "gitea" {
		t.Errorf("host-b deploys = %+v, want one gitea record", b.Deploys)
	}
	if b.LastSeen == nil {
		t.Errorf("host-b LastSeen is nil after a successful poll")
	}
}

func TestState_PeerOrderFollowsConfig(t *testing.T) {
	fc := &fakeClient{data: map[string]peers.Data{
		"http://host-b:8001": dataWith(),
		"http://host-c:8001": dataWith(),
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background())
	s := reg.State()
	if s.Peers[0].Name != "host-b" || s.Peers[1].Name != "host-c" {
		t.Errorf("peer order = [%s %s], want [host-b host-c]", s.Peers[0].Name, s.Peers[1].Name)
	}
}

func TestState_UnreachablePeerKeepsLastKnownAndMarksStale(t *testing.T) {
	fc := &fakeClient{data: map[string]peers.Data{
		"http://host-b:8001": dataWith(audit.Record{Stack: "gitea", Status: "success"}),
		"http://host-c:8001": dataWith(),
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background()) // first poll succeeds

	before := peerView(t, reg.State(), "host-b").LastSeen

	// host-b now unreachable; host-c still fine.
	fc.fail = map[string]bool{"http://host-b:8001": true}
	reg.Poll(context.Background())

	b := peerView(t, reg.State(), "host-b")
	if b.Reachable {
		t.Errorf("host-b Reachable = true after failure, want false")
	}
	if !b.Stale {
		t.Errorf("host-b Stale = false, want true (last-known kept)")
	}
	if len(b.Deploys) != 1 || b.Deploys[0].Stack != "gitea" {
		t.Errorf("host-b lost its last-known deploys: %+v", b.Deploys)
	}
	if b.LastSeen == nil || !b.LastSeen.Equal(*before) {
		t.Errorf("host-b LastSeen changed on a failed poll: was %v now %v", before, b.LastSeen)
	}
	if c := peerView(t, reg.State(), "host-c"); !c.Reachable || c.Stale {
		t.Errorf("host-c should stay live: reachable=%v stale=%v", c.Reachable, c.Stale)
	}
}

func TestState_NeverReachedPeerIsEmptyNotStale(t *testing.T) {
	fc := &fakeClient{fail: map[string]bool{
		"http://host-b:8001": true,
		"http://host-c:8001": true,
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background())

	b := peerView(t, reg.State(), "host-b")
	if b.Reachable {
		t.Errorf("never-reached peer Reachable = true")
	}
	if b.Stale {
		t.Errorf("never-reached peer Stale = true, want false (no last-known data to show)")
	}
	if b.LastSeen != nil || len(b.Deploys) != 0 || len(b.State) != 0 {
		t.Errorf("never-reached peer carries data: %+v", b)
	}
}

func TestState_RecoveryClearsStale(t *testing.T) {
	fc := &fakeClient{data: map[string]peers.Data{
		"http://host-b:8001": dataWith(),
		"http://host-c:8001": dataWith(),
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background())
	fc.fail = map[string]bool{"http://host-b:8001": true}
	reg.Poll(context.Background())
	fc.fail = nil // host-b back
	reg.Poll(context.Background())

	if b := peerView(t, reg.State(), "host-b"); !b.Reachable || b.Stale {
		t.Errorf("recovered peer reachable=%v stale=%v, want reachable/not-stale", b.Reachable, b.Stale)
	}
}

func TestPoll_LogsReachabilityEdgesOncePerTransition(t *testing.T) {
	prev := slog.Default()
	var buf bytes.Buffer // slog's TextHandler guards its writer; Poll joins its goroutines before we read
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(prev)

	fc := &fakeClient{
		data: map[string]peers.Data{"http://host-b:8001": dataWith(), "http://host-c:8001": dataWith()},
		fail: map[string]bool{"http://host-c:8001": true}, // host-c down from the first poll
	}
	reg := peers.New("host-a", testPeers(), fc, time.Second)

	reg.Poll(context.Background()) // host-c → one "unreachable"; host-b reachable on first contact stays silent
	reg.Poll(context.Background()) // host-c still down → no repeat (edge-triggered)

	afterDown := buf.String()
	if got := strings.Count(afterDown, peers.MsgPeerUnreachable); got != 1 {
		t.Fatalf("want 1 unreachable log (host-c), got %d in %q", got, afterDown)
	}
	if strings.Contains(afterDown, "peer=host-b") {
		t.Errorf("a peer reachable from the first poll must log nothing, got %q", afterDown)
	}

	fc.fail = nil                                         // host-c recovers
	reg.Poll(context.Background())                        // → one "reachable again" for host-c
	fc.fail = map[string]bool{"http://host-b:8001": true} // host-b now drops
	reg.Poll(context.Background())                        // → one "unreachable" for host-b

	out := buf.String()
	if got := strings.Count(out, peers.MsgPeerReachable); got != 1 {
		t.Errorf("want 1 recovery log (host-c), got %d in %q", got, out)
	}
	if got := strings.Count(out, peers.MsgPeerUnreachable); got != 2 {
		t.Errorf("want 2 unreachable logs total (host-c start + host-b drop), got %d in %q", got, out)
	}
}

func TestPeerDiffsURL(t *testing.T) {
	reg := peers.New("host-a", []config.Peer{{Name: "host-b", URL: "http://host-b:8001/"}}, &fakeClient{}, time.Second)

	url, ok := reg.PeerDiffsURL("host-b", 42)
	if !ok || url != "http://host-b:8001/api/events/42/diffs" {
		t.Errorf("PeerDiffsURL(host-b, 42) = %q, %v; want the peer's diff endpoint", url, ok)
	}
	if _, ok := reg.PeerDiffsURL("host-a", 42); ok {
		t.Error("PeerDiffsURL resolved self, want false")
	}
	if _, ok := reg.PeerDiffsURL("nope", 42); ok {
		t.Error("PeerDiffsURL resolved an unknown host, want false")
	}
}

func TestPeerContainerLogsURL(t *testing.T) {
	reg := peers.New("host-a", []config.Peer{{Name: "host-b", URL: "http://host-b:8001/"}}, &fakeClient{}, time.Second)

	// Stack logs endpoint; service selection rides the proxied ?services= query, not the path.
	if u, ok := reg.PeerContainerLogsURL("host-b", "gitea"); !ok || u != "http://host-b:8001/api/container-logs/gitea" {
		t.Errorf("PeerContainerLogsURL(host-b, gitea) = %q, %v; want the peer's stack logs endpoint", u, ok)
	}
	if _, ok := reg.PeerContainerLogsURL("host-a", "gitea"); ok {
		t.Error("PeerContainerLogsURL resolved self, want false")
	}
	if _, ok := reg.PeerContainerLogsURL("nope", "gitea"); ok {
		t.Error("PeerContainerLogsURL resolved an unknown host, want false")
	}
}

func TestHosts_SelfFirstThenPeers(t *testing.T) {
	fc := &fakeClient{data: map[string]peers.Data{
		"http://host-b:8001": dataWith(),
		"http://host-c:8001": dataWith(),
	}}
	reg := peers.New("host-a", testPeers(), fc, time.Second)
	reg.Poll(context.Background())

	hosts := reg.Hosts()
	if len(hosts) != 3 {
		t.Fatalf("expected 3 hosts (self + 2 peers), got %d", len(hosts))
	}
	if !hosts[0].Self || hosts[0].Name != "host-a" || !hosts[0].Reachable {
		t.Errorf("hosts[0] = %+v, want self host-a reachable", hosts[0])
	}
	if hosts[1].Name != "host-b" || hosts[1].Self {
		t.Errorf("hosts[1] = %+v, want peer host-b", hosts[1])
	}
}

// --- HTTP client (real transport, version-skew tolerance) ---

func TestHTTPClient_FetchCuratesAndToleratesUnknownFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/snapshot":
			// Curated states, a dropped one (autosync) and an unknown key the primary must ignore.
			_, _ = w.Write([]byte(`{
				"health": {"stacks": {"gitea": {"status": "healthy"}}},
				"healthwatch": {"stacks": {"gitea": {"web": []}}},
				"app_links": {"stacks": {"gitea": ["gitea.example.com"]}},
				"autosync": {"global": true},
				"future_state_v99": {"anything": 1}
			}`))
		case "/api/v1/audit":
			// A record with an unknown field — must not break decoding.
			_, _ = w.Write([]byte(`[{"stack":"gitea","status":"success","future_field":"x"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := peers.NewHTTPClient(srv.Client())
	data, err := c.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	for _, name := range []string{"health", "healthwatch", "app_links"} {
		if _, ok := data.State[name]; !ok {
			t.Errorf("curated state missing %s: %v", name, data.State)
		}
	}
	if _, ok := data.State["autosync"]; ok {
		t.Errorf("autosync should be dropped from the merged view")
	}
	if _, ok := data.State["future_state_v99"]; ok {
		t.Errorf("unknown future state should not be curated in")
	}
	if len(data.Deploys) != 1 || data.Deploys[0].Stack != "gitea" {
		t.Errorf("deploys = %+v, want one gitea record", data.Deploys)
	}
}

func TestHTTPClient_FetchPrefersVersionedAuditRoute(t *testing.T) {
	legacyHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/snapshot":
			_, _ = w.Write([]byte(`{"health": {"stacks": {}}}`))
		case "/api/v1/audit":
			_, _ = w.Write([]byte(`[{"stack":"from-v1","status":"success"}]`))
		case "/api/audit":
			legacyHits++
			_, _ = w.Write([]byte(`[{"stack":"from-legacy","status":"success"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := peers.NewHTTPClient(srv.Client())
	data, err := c.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(data.Deploys) != 1 || data.Deploys[0].Stack != "from-v1" {
		t.Errorf("deploys = %+v, want the /api/v1/audit record", data.Deploys)
	}
	if legacyHits != 0 {
		t.Errorf("legacy /api/audit was hit %d times, want 0 when the peer serves /api/v1/audit", legacyHits)
	}
}

func TestHTTPClient_AuditFailureNeverFallsBackToLegacyRoute(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		legacyHits, v1Hits := 0, 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/snapshot":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"health": {"stacks": {}}}`))
			case "/api/v1/audit":
				v1Hits++
				http.Error(w, "nope", status)
			case "/api/audit":
				legacyHits++
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`[{"stack":"from-legacy","status":"success"}]`))
			default:
				http.NotFound(w, r)
			}
		}))

		c := peers.NewHTTPClient(srv.Client())
		data, err := c.Fetch(context.Background(), srv.URL)
		srv.Close()
		if err != nil {
			t.Fatalf("status %d: a failed audit must not fail the whole fetch: %v", status, err)
		}
		if v1Hits != 1 {
			t.Errorf("status %d: versioned route tried %d times, want 1", status, v1Hits)
		}
		if legacyHits != 0 {
			t.Errorf("status %d: legacy /api/audit was hit %d times, want 0", status, legacyHits)
		}
		if len(data.Deploys) != 0 {
			t.Errorf("status %d: expected no deploys, got %+v", status, data.Deploys)
		}
	}
}

func TestHTTPClient_SnapshotFailureIsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := peers.NewHTTPClient(srv.Client())
	_, err := c.Fetch(context.Background(), srv.URL)
	for _, want := range []string{"/api/v1/snapshot", "status 500"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
	}
}

func TestHTTPClient_AuditFailureIsBestEffort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/snapshot" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"health": {"stacks": {}}}`))
			return
		}
		http.Error(w, "no audit", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := peers.NewHTTPClient(srv.Client())
	data, err := c.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("a failed audit must not fail the whole fetch: %v", err)
	}
	if len(data.Deploys) != 0 {
		t.Errorf("expected no deploys on audit failure, got %+v", data.Deploys)
	}
	if _, ok := data.State["health"]; !ok {
		t.Errorf("live state should still come through on audit failure")
	}
}

func TestHTTPClient_OversizedSnapshotFailsTheFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"health":"`))
		chunk := bytes.Repeat([]byte("x"), 1<<20)
		for range 33 {
			_, _ = w.Write(chunk)
		}
		_, _ = w.Write([]byte(`"}`))
	}))
	defer srv.Close()

	_, err := peers.NewHTTPClient(srv.Client()).Fetch(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("expected a decode error for a body past the cap, got %v", err)
	}
}

func TestHTTPClient_RefusesRedirects(t *testing.T) {
	for _, redirected := range []string{"/api/v1/snapshot", "/api/v1/audit"} {
		t.Run(redirected, func(t *testing.T) {
			var followed atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				followed.Add(1)
				if r.URL.Path == "/api/v1/audit" {
					_, _ = w.Write([]byte(`[{"stack":"elsewhere"}]`))
					return
				}
				_, _ = w.Write([]byte(`{}`))
			}))
			defer target.Close()
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == redirected {
					http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
					return
				}
				_, _ = w.Write([]byte(`{}`))
			}))
			defer peer.Close()

			data, err := peers.NewHTTPClient(&http.Client{}).Fetch(context.Background(), peer.URL)

			if n := followed.Load(); n != 0 {
				t.Errorf("redirect target got %d requests, want 0", n)
			}
			if redirected == "/api/v1/audit" {
				if err != nil {
					t.Fatalf("Fetch: %v (a redirected audit is best-effort)", err)
				}
				if len(data.Deploys) != 0 {
					t.Errorf("deploys = %+v, want none", data.Deploys)
				}
				return
			}
			want := "GET " + peer.URL + "/api/v1/snapshot: status 302 Found: redirect to " + target.URL +
				"/api/v1/snapshot is not followed; set peers[].url to the address the peer itself answers on"
			if err == nil || err.Error() != want {
				t.Errorf("Fetch error = %v, want %q", err, want)
			}
		})
	}
}

func TestHTTPClient_RedirectWithoutLocationReportsTheStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	_, err := peers.NewHTTPClient(&http.Client{}).Fetch(context.Background(), srv.URL)

	want := "GET " + srv.URL + "/api/v1/snapshot: status 302 Found"
	if err == nil || err.Error() != want {
		t.Errorf("Fetch error = %v, want %q", err, want)
	}
}
