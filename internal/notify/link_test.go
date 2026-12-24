package notify

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const testUIURL = "https://skipper.example.org"

// ntfyRequest is mustFormat for a plain-text request.
func ntfyRequest(t *testing.T, f ntfyFormatter, ev events.DeployEvent) *http.Request {
	t.Helper()
	req, err := f.Format(context.Background(), ev)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestStackLink(t *testing.T) {
	for _, tc := range []struct {
		name, base, stack, want string
	}{
		{"empty base", "", "web", ""},
		{"plain name", testUIURL, "web", testUIURL + "/#stacks/web"},
		{"base with a path", "https://host/skipper", "web", "https://host/skipper/#stacks/web"},
		{"space", testUIURL, "my app", testUIURL + "/#stacks/my%20app"},
		{"header separators and slash", testUIURL, "a,b;c/d", testUIURL + "/#stacks/a%2Cb%3Bc%2Fd"},
		{"nixos pseudo stack", testUIURL, "_nixos", ""},
		{"config pseudo stack", testUIURL, config.ReservedConfigStackName, ""},
		{"project dir pseudo stack", testUIURL, config.ReservedProjectDirStackName, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stackLink(tc.base, tc.stack); got != tc.want {
				t.Errorf("stackLink(%q, %q) = %q, want %q", tc.base, tc.stack, got, tc.want)
			}
		})
	}
}

func TestNtfyDeploy_LinksToStack(t *testing.T) {
	const open = "view, Open in skipper, https://skipper.example.org/#stacks/immich, clear=false"
	for _, tc := range []struct {
		name string
		ev   events.DeployEvent
		want string
	}{
		{"alone", events.DeployEvent{Stack: "immich", Status: events.StatusFailed, Error: "boom"}, open},
		{"with release notes", events.DeployEvent{Stack: "immich", Status: events.StatusSuccess, ImageChanges: immichBump()},
			open + "; view, Release notes, https://github.com/immich-app/immich-server/releases/tag/v3.4.1, clear=false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ntfyFormatter{url: "https://ntfy.example/skipper", uiURL: testUIURL}
			req := ntfyRequest(t, f, tc.ev)
			if got := req.Header.Get("Actions"); got != tc.want {
				t.Errorf("Actions = %q, want %q", got, tc.want)
			}
			if got := req.Header.Values("Click"); len(got) != 0 {
				t.Errorf("Click = %q, want none", got)
			}
		})
	}
}

func TestSignalDeploy_AppendsLink(t *testing.T) {
	f := signalFormatter{base: "http://localhost:8020", number: "+49111", recipients: []string{"+49222"}, uiURL: testUIURL}
	req := mustFormat(t, f, events.DeployEvent{Stack: "immich", Status: events.StatusSuccess, ImageChanges: immichBump()})

	want := "immich: v3.4.0 → v3.4.1\napp, immich-machine-learning (openvino)\nhttps://skipper.example.org/#stacks/immich"
	if got := bodyOf(t, req)["message"]; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestNtfyHealth_LinksToStack(t *testing.T) {
	f := ntfyHealthFormatter{url: "https://ntfy.example/skipper", uiURL: testUIURL}
	req, err := f.Format(context.Background(), unhealthyAlert())
	if err != nil {
		t.Fatal(err)
	}
	want := "view, Open in skipper, https://skipper.example.org/#stacks/vaultwarden, clear=false"
	if got := req.Header.Get("Actions"); got != want {
		t.Errorf("Actions = %q, want %q", got, want)
	}
}

func TestSignalHealth_AppendsLink(t *testing.T) {
	f := signalHealthFormatter{base: "http://localhost:8020", number: "+49111", recipients: []string{"+49222"}, uiURL: testUIURL}
	req, err := f.Format(context.Background(), unhealthyAlert())
	if err != nil {
		t.Fatal(err)
	}
	want := "🚨 stack health: vaultwarden/vaultwarden healthy → unhealthy (was healthy 2h13m0s) — after deploy of a1b2c3d\nhttps://skipper.example.org/#stacks/vaultwarden"
	if got := bodyOf(t, req)["message"]; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestNtfyDeploy_NoLinkWithoutUIURL(t *testing.T) {
	doer := &fakeDoer{}
	n := mustNew(t, []config.NotificationTarget{{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper", On: []string{config.NotifyOnFailed}}}, doer)

	n.handle(context.Background(), events.DeployEvent{Stack: "api", Status: events.StatusFailed, Error: "boom"})

	if doer.count() != 1 {
		t.Fatalf("deliveries = %d, want 1", doer.count())
	}
	if got, ok := doer.reqs[0].Header["Actions"]; ok {
		t.Errorf("Actions = %q, want no header", got)
	}
	if got := doer.bodies[0]; got != "boom" {
		t.Errorf("body = %q, want %q", got, "boom")
	}
}

// The constructors hand the base to the formatters they build.
func TestConstructors_PassTheUIURLOn(t *testing.T) {
	targets := []config.NotificationTarget{{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper", On: []string{config.NotifyOnFailed}}}
	const want = "view, Open in skipper, https://skipper.example.org/#stacks/vaultwarden, clear=false"
	deployDoer, healthDoer := &fakeDoer{}, &fakeDoer{}

	n, err := New(targets, deployDoer, 0, testUIURL)
	if err != nil {
		t.Fatal(err)
	}
	n.handle(context.Background(), events.DeployEvent{Stack: "vaultwarden", Status: events.StatusFailed})
	a, err := NewHealthAlerter(targets, healthDoer, 0, testUIURL)
	if err != nil {
		t.Fatal(err)
	}
	a.handle(context.Background(), unhealthyAlert())

	for name, doer := range map[string]*fakeDoer{"deploy": deployDoer, "health": healthDoer} {
		if doer.count() != 1 {
			t.Fatalf("%s deliveries = %d, want 1", name, doer.count())
		}
		if got := doer.reqs[0].Header.Get("Actions"); got != want {
			t.Errorf("%s Actions = %q, want %q", name, got, want)
		}
	}
}

func TestDigest_HasNoLink(t *testing.T) {
	buf := digestBuffer{}
	buf.add(success("web"))
	buf.add(success("db"))
	d, _ := buf.take(digestEnd)
	const title = "2 Stacks deployt (0s)"

	ntfy, err := ntfyFormatter{url: "https://ntfy.example/skipper", uiURL: testUIURL}.FormatDigest(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeHeader(t, ntfy.Header.Get("Title")); got != title {
		t.Fatalf("Title = %q, want %q", got, title)
	}
	if got, ok := ntfy.Header["Actions"]; ok {
		t.Errorf("Actions = %q, want no header", got)
	}
	body, err := io.ReadAll(ntfy.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(body); got != "db, web" {
		t.Errorf("ntfy body = %q, want %q", got, "db, web")
	}

	signal, err := signalFormatter{base: "http://localhost:8020", uiURL: testUIURL}.FormatDigest(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := bodyOf(t, signal)["message"], title+"\ndb, web"; got != want {
		t.Errorf("signal message = %q, want %q", got, want)
	}
}

func TestDigest_SingleSuccessKeepsTheLink(t *testing.T) {
	doer := &fakeDoer{}
	n, err := New([]config.NotificationTarget{{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper", On: []string{config.NotifyOnSuccess}}}, doer, 0, testUIURL)
	if err != nil {
		t.Fatal(err)
	}

	n.handle(context.Background(), success("web"))
	if doer.count() != 0 {
		t.Fatalf("deliveries before the run ended = %d, want the success held for the digest", doer.count())
	}
	n.flushDigest(context.Background(), digestEnd)

	if doer.count() != 1 {
		t.Fatalf("deliveries = %d, want 1", doer.count())
	}
	want := "view, Open in skipper, https://skipper.example.org/#stacks/web, clear=false"
	if got := doer.reqs[0].Header.Get("Actions"); got != want {
		t.Errorf("Actions = %q, want %q", got, want)
	}
}

func TestNtfyDeploy_RemovedStackHasNoLink(t *testing.T) {
	ev := events.DeployEvent{Stack: "old-blog", Status: events.StatusRemoved}
	req := ntfyRequest(t, ntfyFormatter{url: "https://ntfy.example/skipper", uiURL: testUIURL}, ev)

	if got := decodeHeader(t, req.Header.Get("Title")); got != "old-blog: nicht mehr verwaltet" {
		t.Fatalf("Title = %q", got)
	}
	if got, ok := req.Header["Actions"]; ok {
		t.Errorf("Actions = %q, want no header", got)
	}
	signal := mustFormat(t, signalFormatter{base: "http://localhost:8020", uiURL: testUIURL}, ev)
	if got, want := bodyOf(t, signal)["message"], "old-blog: nicht mehr verwaltet\nContainer bleiben unverändert"; got != want {
		t.Errorf("signal message = %q, want %q", got, want)
	}
}
