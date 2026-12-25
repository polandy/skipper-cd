package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/llm"
	"github.com/polandy/skipper-cd/internal/relnotes"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

const envMarker = "MARKER-7f3a"

func oneUpdate(stack, service string, upd updatecheck.ServiceUpdate) *updatecheck.Snapshot {
	return &updatecheck.Snapshot{Stacks: map[string]map[string]updatecheck.ServiceUpdate{stack: {service: upd}}}
}

func fixedLabel(string, string) (image, label string) { return "postgres", "https://github.com/o/r" }

func noCompose(string) (*compose.File, error) { return nil, os.ErrNotExist }

func TestTargets_MajorUpdateTargetsTheMajor(t *testing.T) {
	cfg := &config.Config{}
	stacks := []config.Stack{{Name: "db", ReleaseNotes: map[string]string{"major": "github:o/notes"}}}
	snap := &updatecheck.Snapshot{Stacks: map[string]map[string]updatecheck.ServiceUpdate{"db": {
		"major": {Running: "2.9", InMajor: "2.10", Latest: "3.0"},
		"minor": {Running: "2.9", InMajor: "2.10", Latest: "2.10"},
	}}}

	got := updateTargets(snap, stacks, cfg, noCompose, fixedLabel)

	if len(got) != 2 || got[0].Target != "3.0" || got[1].Target != "2.10" {
		t.Fatalf("targets = %+v, want major 3.0 then minor 2.10", got)
	}
	want := updatenotes.Update{Stack: "db", Service: "major", Image: "postgres", Running: "2.9", Target: "3.0"}
	if g := got[0].Update; g.Stack != want.Stack || g.Service != want.Service || g.Image != want.Image || g.Running != want.Running {
		t.Errorf("update = %+v, want %+v", g, want)
	}
	if got[0].ConfigSource != "github:o/notes" || got[0].SourceLabel != "https://github.com/o/r" || got[1].ConfigSource != "" {
		t.Errorf("sources = %q %q %q", got[0].ConfigSource, got[0].SourceLabel, got[1].ConfigSource)
	}
}

func TestTargets_RebuiltTagTargetsTheRunningTag(t *testing.T) {
	got := updateTargets(oneUpdate("db", "pg", updatecheck.ServiceUpdate{Running: "16", Rebuilt: true}),
		nil, &config.Config{}, noCompose, fixedLabel)

	if len(got) != 1 || got[0].Target != "16" {
		t.Errorf("targets = %+v, want one with target 16", got)
	}
}

func TestTargets_ServiceWithoutARunningImageIsLeftOut(t *testing.T) {
	got := updateTargets(oneUpdate("db", "pg", updatecheck.ServiceUpdate{Running: "16", Latest: "17"}),
		nil, &config.Config{}, noCompose, func(string, string) (string, string) { return "", "" })

	if len(got) != 0 {
		t.Errorf("targets = %+v, want none", got)
	}
}

func TestTargets_UnreadableComposeFileGivesEmptyFacts(t *testing.T) {
	env := filepath.Join(t.TempDir(), "db.env")
	writeFile(t, env, "PGDATA=/x\n")

	got := updateTargets(oneUpdate("db", "pg", updatecheck.ServiceUpdate{Running: "16", Latest: "17"}),
		[]config.Stack{{Name: "db", EnvFiles: []string{env}}}, &config.Config{}, noCompose, fixedLabel)

	if len(got) != 1 || len(got[0].Facts.Names()) != 0 || len(got[0].Siblings) != 0 {
		t.Errorf("targets = %+v, want one target without facts and siblings", got)
	}
}

func TestTargets_EnvValuesNeverReachATarget(t *testing.T) {
	dir := t.TempDir()
	composePath := filepath.Join(dir, compose.FileName)
	writeFile(t, composePath, `services:
  pg:
    image: postgres:16
    environment:
      POSTGRES_PASSWORD: `+envMarker+`
    volumes:
      - `+envMarker+`:/var/lib/postgresql/data
  web:
    image: nginx:1.27
    environment:
      - TOKEN=`+envMarker+`
`)
	env := filepath.Join(dir, "db.env")
	writeFile(t, env, "# "+envMarker+"\nDB_SECRET="+envMarker+"\n"+envMarker+"\nexport X="+envMarker+"\n")

	got := updateTargets(oneUpdate("db", "pg", updatecheck.ServiceUpdate{Running: "16", Latest: "17"}),
		[]config.Stack{{Name: "db", EnvFiles: []string{env, filepath.Join(dir, "missing.env")}}}, &config.Config{},
		func(string) (*compose.File, error) { return compose.Parse(composePath) }, fixedLabel)

	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"POSTGRES_PASSWORD", "DB_SECRET", "/var/lib/postgresql/data", "nginx:1.27"} {
		if !strings.Contains(string(data), name) {
			t.Errorf("targets %s lack %q", data, name)
		}
	}
	if strings.Contains(string(data), envMarker) {
		t.Errorf("a value reached the targets: %s", data)
	}
}

func TestEnvFileKeys_SkipsTheLinesOfAMultiLineValue(t *testing.T) {
	env := filepath.Join(t.TempDir(), "db.env")
	writeFile(t, env, "PEM=\"-----BEGIN\n"+
		"AbCd==\n"+
		"say \\\"x=1\n"+
		"-----END\"\n"+
		"JSON='{\n"+
		"Zm9v=\n"+
		"}'\n"+
		"ONE=\"closed\"\n"+
		"LAST=v\n")

	got := envFileKeys([]string{env})

	if want := []string{"PEM", "JSON", "ONE", "LAST"}; !slices.Equal(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func captureLogs(t *testing.T) func() string {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return buf.String
}

func TestRefuseOtherHost_RefusesRedirectsElsewhereAndLoops(t *testing.T) {
	get := func(url string) *http.Request { return httptest.NewRequest(http.MethodGet, url, nil) }
	first := []*http.Request{get("https://api.github.com/a")}

	if err := refuseOtherHost(get("https://api.github.com/b"), first); err != nil {
		t.Errorf("same host: %v", err)
	}
	err := refuseOtherHost(get("https://evil.example/b"), first)
	if err == nil || err.Error() != "redirect from api.github.com to another host evil.example refused" {
		t.Errorf("other host: err = %v", err)
	}
	err = refuseOtherHost(get("https://api.github.com/c"), slices.Repeat(first, 10))
	if err == nil || err.Error() != "stopped after 10 redirects" {
		t.Errorf("loop: err = %v", err)
	}
}

func TestReleaseNotesHTTPClient_TimesOutAndRefusesOtherHosts(t *testing.T) {
	client := newReleaseNotesHTTPClient()

	if client.Timeout != 15*time.Second {
		t.Errorf("timeout = %s, want 15s", client.Timeout)
	}
	first := httptest.NewRequest(http.MethodGet, "https://api.github.com/a", nil)
	other := httptest.NewRequest(http.MethodGet, "https://evil.example/b", nil)
	if client.CheckRedirect == nil {
		t.Fatal("no redirect check")
	}
	err := client.CheckRedirect(other, []*http.Request{first})
	if err == nil || err.Error() != "redirect from api.github.com to another host evil.example refused" {
		t.Errorf("redirect: err = %v", err)
	}
}

func TestBuildUpdateNotes_NilWithTheCheckOff(t *testing.T) {
	off := 0
	cfg := &config.Config{UpdateCheck: &config.UpdateCheck{IntervalSeconds: &off}}

	if n := buildUpdateNotes(cfg, t.TempDir(), time.Second, stackViews{cfg: cfg}, &deployerRef{}); n != nil {
		t.Errorf("buildUpdateNotes = %+v, want nil", n)
	}
	var n *updateNotes
	if n.summary() != nil {
		t.Error("a switched-off feature has no summary")
	}
	published := 0
	n.afterCheck(context.Background(), &updatecheck.Snapshot{}, func() { published++ })
	if published != 1 {
		t.Errorf("published %d times, want once", published)
	}
}

type recordingBuilder struct {
	noteBuilder
	calls [][]updatenotes.Target
	err   error
}

func (b *recordingBuilder) Build(_ context.Context, targets []updatenotes.Target) error {
	b.calls = append(b.calls, targets)
	return b.err
}

type tagRegistry []string

func (r tagRegistry) Tags(context.Context, string) ([]string, error) { return r, nil }
func (r tagRegistry) ManifestDigest(context.Context, string) (string, error) {
	return "sha256:1", nil
}

func testUpdateNotes(t *testing.T, running map[string]map[string]string) *updateNotes {
	t.Helper()
	cfg := &config.Config{StacksBaseDir: t.TempDir()}
	store := updatenotes.OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))
	return &updateNotes{
		cfg:     cfg,
		stacks:  func() []config.Stack { return []config.Stack{{Name: "db"}} },
		pending: func() bool { return false },
		running: func() map[string]map[string]string { return running },
		label:   func(context.Context, string) (string, error) { return "", errors.New("no docker") },
		store:   store,
		builder: updatenotes.NewBuilder(nil, store, false, time.Now),
	}
}

func TestWiring_BuildRunsAfterEachCheckAndPublishes(t *testing.T) {
	running := map[string]map[string]string{"db": {"postgres": "postgres:16.4@abc"}}
	n := testUpdateNotes(t, running)
	stateB := events.NewStateBroadcaster()
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	publisher := newAutosyncPublisher(t, uiConfig(true), stateB, ref)
	publisher.notes = n
	ch, cancel := stateB.Subscribe()
	defer cancel()
	var checker *updatecheck.Checker
	checker = updatecheck.New(updatecheck.Config{
		Registry: tagRegistry{"16.4", "17.0"},
		Running:  n.running,
		OnChange: func() { n.afterCheck(context.Background(), checker.Snapshot(), publisher.publishStacks) },
	})

	for range 2 {
		checker.RunOnce(context.Background())

		var last []byte
		for range 2 { // the check's own publish, then the one with the records
			select {
			case e := <-ch:
				data, err := json.Marshal(e.Data)
				if err != nil {
					t.Fatal(err)
				}
				last = data
			default:
				t.Fatal("expected two stacks states per check")
			}
		}
		if want := `"update_notes":{"stacks":{"db":{"postgres":{"target":"17.0","state":"todo"`; !strings.Contains(string(last), want) {
			t.Errorf("state = %s, want %s", last, want)
		}
	}
}

func TestWiring_FailedBuildStillPublishes(t *testing.T) {
	n := testUpdateNotes(t, nil)
	builder := &recordingBuilder{err: errors.New("disk full")}
	n.builder = builder
	logs := captureLogs(t)
	published := 0

	n.afterCheck(context.Background(), &updatecheck.Snapshot{}, func() { published++ })

	if len(builder.calls) != 1 || published != 2 {
		t.Errorf("builds = %d, publishes = %d, want 1 and 2", len(builder.calls), published)
	}
	if !strings.Contains(logs(), `msg="update notes build failed" err="disk full"`) {
		t.Errorf("log = %q", logs())
	}
}

func TestWiring_NoBuildFromACheckThatCouldNotSeeTheStacks(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := map[string]func(n *updateNotes) context.Context{
		"stack set pending at the end": func(n *updateNotes) context.Context {
			n.pending = func() bool { return true }
			return context.Background()
		},
		"stack set pending during the check": func(n *updateNotes) context.Context {
			n.pending = func() bool { return true }
			n.noteBlind()
			n.pending = func() bool { return false }
			return context.Background()
		},
		"shut down": func(*updateNotes) context.Context { return cancelled },
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			n := testUpdateNotes(t, nil)
			builder := &recordingBuilder{}
			n.builder = builder
			ctx := arrange(n)
			published := 0

			n.afterCheck(ctx, &updatecheck.Snapshot{}, func() { published++ })

			if published != 1 || len(builder.calls) != 0 {
				t.Errorf("publishes = %d, builds = %d, want 1 and 0", published, len(builder.calls))
			}
		})
	}
}

func TestWiring_FailedServiceCheckKeepsItsRecord(t *testing.T) {
	n := testUpdateNotes(t, map[string]map[string]string{"db": {"pg": "postgres:16@abc", "moved": "postgres:17@def"}})
	builder := &recordingBuilder{}
	n.builder = builder
	for _, r := range []updatenotes.Record{
		{Stack: "db", Service: "pg", Running: "16", Target: "17"},
		{Stack: "db", Service: "moved", Running: "16", Target: "17"},
	} {
		if err := n.store.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	snap := &updatecheck.Snapshot{Failed: map[string]map[string]*time.Time{"db": {"pg": nil, "moved": nil, "new": nil}}}

	n.afterCheck(context.Background(), snap, func() {})

	if len(builder.calls) != 1 || len(builder.calls[0]) != 1 {
		t.Fatalf("builds = %+v, want one with one target", builder.calls)
	}
	if got := builder.calls[0][0]; got.Service != "pg" || got.Running != "16" || got.Target != "17" {
		t.Errorf("target = %+v, want pg 16 -> 17", got.Update)
	}
	if snap.Stacks != nil {
		t.Errorf("the check's snapshot was changed: %+v", snap.Stacks)
	}
}

func TestWiring_FailedCheckKeepsTheRecordOfAnUntaggedImage(t *testing.T) {
	n := testUpdateNotes(t, map[string]map[string]string{"web": {"app": "nginx@sha256:abc"}})
	builder := &recordingBuilder{}
	n.builder = builder
	if err := n.store.Put(updatenotes.Record{Stack: "web", Service: "app", Running: "latest", Target: "latest"}); err != nil {
		t.Fatal(err)
	}
	snap := &updatecheck.Snapshot{Failed: map[string]map[string]*time.Time{"web": {"app": nil}}}

	n.afterCheck(context.Background(), snap, func() {})

	if len(builder.calls) != 1 || len(builder.calls[0]) != 1 {
		t.Fatalf("builds = %+v, want one with one target", builder.calls)
	}
	if got := builder.calls[0][0]; got.Service != "app" || got.Running != "latest" || got.Target != "latest" {
		t.Errorf("target = %+v, want app latest rebuilt", got.Update)
	}
}

func TestSummary_NamesTheModelNeverItsAddress(t *testing.T) {
	n := testUpdateNotes(t, nil)
	n.cfg.UpdateNotes = &config.UpdateNotes{URL: "http://model-host:11434", Model: "gemma"}

	got := n.summary()

	if got == nil || got.Model != "gemma" {
		t.Errorf("summary = %+v, want model gemma", got)
	}
}

func TestUpdateNotesRoute_ServedOnlyWithTheFeatureOn(t *testing.T) {
	for _, on := range []bool{true, false} {
		var n *updateNotes
		if on {
			n = testUpdateNotes(t, nil)
			if err := n.store.Put(updatenotes.Record{Stack: "db", Service: "pg"}); err != nil {
				t.Fatal(err)
			}
		}
		mux := http.NewServeMux()
		registerUpdateNotesRoute(mux, n)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/update-notes/db/pg", nil))

		want := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[on]
		if rec.Code != want {
			t.Errorf("on=%t: status = %d, want %d", on, rec.Code, want)
		}
	}
}

func TestBuildUpdateCheck_FeedsEachCheckToTheNotes(t *testing.T) {
	n := testUpdateNotes(t, nil)
	builder := &recordingBuilder{}
	n.builder = builder
	cfg := &config.Config{}
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	published := 0
	checker, err := buildUpdateCheck(context.Background(), cfg, t.TempDir(), time.Second,
		stackViews{cfg: cfg, deployer: ref}, ref, func() { published++ }, n)
	if err != nil {
		t.Fatal(err)
	}

	checker.RunOnce(context.Background()) // nothing runs yet, so no registry request

	if len(builder.calls) != 1 || published != 2 {
		t.Errorf("builds = %d, publishes = %d, want 1 and 2", len(builder.calls), published)
	}
}

const readPath = "/api/update-notes/db/pg/read"

// fakeModel is an Ollama-compatible server that answers "no steps"; with block set it waits for the request to end.
type fakeModel struct {
	*httptest.Server
	asked chan string
	ended chan struct{}
}

func newFakeModel(t *testing.T, block bool) *fakeModel {
	t.Helper()
	m := &fakeModel{asked: make(chan string, 8), ended: make(chan struct{}, 8)}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.asked <- string(body)
		if block {
			<-r.Context().Done()
			m.ended <- struct{}{}
			return
		}
		_, _ = io.WriteString(w, `{"message":{"content":"{\"items\":[]}"}}`)
	}))
	t.Cleanup(m.Close)
	return m
}

type fakeReleases struct{}

func (fakeReleases) Releases(context.Context, relnotes.Source) ([]relnotes.Release, error) {
	return []relnotes.Release{{Tag: "17.0", URL: "https://github.com/o/r/releases/tag/17.0", Text: "Breaking: you must migrate."}}, nil
}

func (fakeReleases) Page(context.Context, relnotes.Source, string) (relnotes.Release, error) {
	return relnotes.Release{}, relnotes.ErrNotFound
}

// readerNotes is the feature with a model at url and one unread major update; the channel gets each published summary.
func readerNotes(t *testing.T, url string) (*updateNotes, chan *updatenotes.Summary) {
	t.Helper()
	n := testUpdateNotes(t, map[string]map[string]string{"db": {"pg": "ghcr.io/o/r:16.4"}})
	n.cfg.UpdateNotes = &config.UpdateNotes{URL: url, Model: "gemma"}
	n.builder = updatenotes.NewBuilder(fakeReleases{}, n.store, false, time.Now)
	if err := n.store.Put(updatenotes.Record{Stack: "db", Service: "pg", Image: "ghcr.io/o/r", Running: "16.4", Target: "17.0",
		Level: "major", State: updatenotes.StateNotRead,
		Releases: []updatenotes.ReleaseRef{{Tag: "17.0", URL: "https://github.com/o/r/releases/tag/17.0"}},
	}); err != nil {
		t.Fatal(err)
	}
	published := make(chan *updatenotes.Summary, 16)
	var loops bgLoops
	ctx, cancel := context.WithCancel(context.Background())
	n.startReader(ctx, &loops, func() { published <- n.summary() })
	t.Cleanup(func() {
		cancel()
		if err := loops.Wait(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return n, published
}

func post(n *updateNotes, path, fetchSite string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	registerUpdateNotesRoute(mux, n)
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set("Sec-Fetch-Site", fetchSite)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// awaitLine returns the first published line in the wanted state.
func awaitLine(published chan *updatenotes.Summary, state updatenotes.State) updatenotes.Line {
	for s := range published {
		if line := s.Stacks["db"]["pg"]; line.State == state {
			return line
		}
	}
	return updatenotes.Line{}
}

func TestRead_PostStartsAndAnswers202(t *testing.T) {
	model := newFakeModel(t, false)
	n, published := readerNotes(t, model.URL)

	res := post(n, readPath, "same-origin")

	if res.Code != http.StatusAccepted || res.Body.Len() != 0 {
		t.Fatalf("status = %d, body = %q, want 202", res.Code, res.Body)
	}
	if line := awaitLine(published, updatenotes.StateNothing); !line.ByModel {
		t.Errorf("line = %+v, want by_model", line)
	}
}

func TestRead_PostWithoutModelIs409(t *testing.T) {
	n := testUpdateNotes(t, nil)
	var loops bgLoops
	n.startReader(context.Background(), &loops, func() {})

	for _, path := range []string{readPath, "/api/update-notes/db/pg/cancel"} {
		res := post(n, path, "same-origin")
		const want = `{"error":"no model is configured (update_notes.url)"}` + "\n"
		if res.Code != http.StatusConflict || res.Body.String() != want || res.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: status = %d, body = %q, want 409 %q", path, res.Code, res.Body, want)
		}
	}
	if n.queue != nil {
		t.Error("a queue exists without a model")
	}
}

func TestRead_PostUnknownIs404(t *testing.T) {
	n, _ := readerNotes(t, newFakeModel(t, false).URL)

	res := post(n, "/api/update-notes/db/nope/read", "same-origin")

	const want = `{"error":"no update record for db/nope"}` + "\n"
	if res.Code != http.StatusNotFound || res.Body.String() != want {
		t.Errorf("status = %d, body = %q, want 404 %q", res.Code, res.Body, want)
	}
}

func TestRead_CrossOriginIsRefused(t *testing.T) {
	model := newFakeModel(t, false)
	n, _ := readerNotes(t, model.URL)

	for _, path := range []string{readPath, "/api/update-notes/db/pg/cancel"} {
		res := post(n, path, "cross-site")
		if res.Code != http.StatusForbidden || res.Body.String() != "cross-site request rejected\n" {
			t.Errorf("%s: status = %d, body = %q, want 403", path, res.Code, res.Body)
		}
	}
}

func TestCancel_PostStops(t *testing.T) {
	model := newFakeModel(t, true)
	n, published := readerNotes(t, model.URL)
	if res := post(n, readPath, "same-origin"); res.Code != http.StatusAccepted {
		t.Fatalf("read: status = %d", res.Code)
	}
	<-model.asked

	res := post(n, "/api/update-notes/db/pg/cancel", "same-origin")

	if res.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", res.Code)
	}
	<-model.ended // the request in flight was dropped
	awaitLine(published, updatenotes.StateNotRead)
	if again := post(n, "/api/update-notes/db/pg/cancel", "same-origin"); again.Code != http.StatusNoContent {
		t.Errorf("cancel with nothing running: status = %d, want 204", again.Code)
	}
}

func TestAdapter_LLMClientSatisfiesChatter(t *testing.T) {
	model := newFakeModel(t, false)
	chat := newChatter(model.URL, "gemma", time.Minute)

	content, err := chat.Chat(context.Background(), "be brief", "hello", json.RawMessage(`{"type":"object"}`))

	if err != nil || content != `{"items":[]}` {
		t.Fatalf("Chat = %q, %v", content, err)
	}
	const want = `{"model":"gemma","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"hello"}],"format":{"type":"object"},"stream":false,"think":false,"options":{"temperature":0}}`
	if body := <-model.asked; body != want {
		t.Errorf("body = %s\nwant   %s", body, want)
	}
}

func TestAdapter_RefusesARedirectToAnotherHost(t *testing.T) {
	other := newFakeModel(t, false)
	redirecting := httptest.NewServer(http.RedirectHandler(other.URL+"/api/chat", http.StatusTemporaryRedirect))
	t.Cleanup(redirecting.Close)

	_, err := newChatter(redirecting.URL, "gemma", time.Minute).Chat(context.Background(), "s", "u", nil)

	if !errors.Is(err, llm.ErrOffline) || !strings.Contains(err.Error(), "to another host") {
		t.Errorf("err = %v, want the refused redirect", err)
	}
	if len(other.asked) != 0 {
		t.Errorf("the other host got %d requests", len(other.asked))
	}
}

func TestAdapter_TimeoutBoundsEachRequest(t *testing.T) {
	model := newFakeModel(t, true)

	_, err := newChatter(model.URL, "gemma", time.Nanosecond).Chat(context.Background(), "s", "u", nil)

	if !errors.Is(err, llm.ErrTimeout) {
		t.Errorf("err = %v, want ErrTimeout", err)
	}
}

func TestWiring_ReadsAheadAfterACheck(t *testing.T) {
	model := newFakeModel(t, false)
	n, published := readerNotes(t, model.URL)
	n.builder = &recordingBuilder{noteBuilder: n.builder} // an empty check would drop the record

	n.afterCheck(context.Background(), &updatecheck.Snapshot{}, func() {})

	<-model.asked
	awaitLine(published, updatenotes.StateNothing)
}
