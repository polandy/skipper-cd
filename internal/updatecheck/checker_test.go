package updatecheck

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/registry"
)

// fakeRegistry answers from canned maps and records every call.
type fakeRegistry struct {
	tags        map[string][]string
	digests     map[string]string
	err         error
	tagsErr     error // fails the listing alone
	tagCalls    []string
	digestCalls []string
}

func (f *fakeRegistry) Tags(_ context.Context, ref string) ([]string, error) {
	f.tagCalls = append(f.tagCalls, ref)
	if err := cmp.Or(f.tagsErr, f.err); err != nil {
		return nil, err
	}
	t, ok := f.tags[ref]
	if !ok {
		return nil, fmt.Errorf("no tags for %s", ref)
	}
	return t, nil
}

func (f *fakeRegistry) ManifestDigest(_ context.Context, ref string) (string, error) {
	f.digestCalls = append(f.digestCalls, ref)
	if f.err != nil {
		return "", f.err
	}
	d, ok := f.digests[ref]
	if !ok {
		return "", fmt.Errorf("no digest for %s", ref)
	}
	return d, nil
}

// fakeInspector answers docker image inspect keyed by the last argv element.
type fakeInspector struct {
	repoDigests map[string]string // image name → raw JSON output
	calls       [][]string
}

func (f *fakeInspector) Output(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	image := args[len(args)-1]
	out, ok := f.repoDigests[image]
	if !ok {
		return nil, errors.New("no such image: " + image)
	}
	return []byte(out + "\n"), nil
}

// testConfig builds a Config over fixed running images with everything else fake.
func testConfig(running map[string]map[string]string, reg *fakeRegistry, out *fakeInspector) Config {
	return Config{
		Registry:  reg,
		Outputter: out,
		Running:   func() map[string]map[string]string { return running },
		Include:   func(string) (bool, error) { return true, nil },
		Now:       func() time.Time { return time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC) },
	}
}

func TestRunOnce_NewerTagAdvertised(t *testing.T) {
	reg := &fakeRegistry{tags: map[string][]string{
		"gitea/gitea:1.22.3@40c2d6f1d8f0": {"1.21.0", "1.22.3", "1.22.6", "latest"},
	}}
	c := New(testConfig(map[string]map[string]string{
		"gitea": {"server": "gitea/gitea:1.22.3@40c2d6f1d8f0"},
	}, reg, &fakeInspector{}))

	c.RunOnce(context.Background())

	snap := c.Snapshot()
	if snap == nil {
		t.Fatal("no snapshot after a run")
	}
	got := snap.Stacks["gitea"]["server"]
	want := ServiceUpdate{Running: "1.22.3", Latest: "1.22.6", InMajor: "1.22.6", Level: "patch"}
	if got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	// A found tag answers the question; the digest is not also fetched.
	if len(reg.digestCalls) != 0 {
		t.Errorf("digest was fetched despite a newer tag: %v", reg.digestCalls)
	}
	if snap.CheckedAt.IsZero() {
		t.Error("CheckedAt not stamped")
	}
}

func TestRunOnce_RebuiltViaDigestForFloatingTag(t *testing.T) {
	reg := &fakeRegistry{
		tags:    map[string][]string{"traefik:v3.1@40c2d6f1d8f0": {"v3.1", "v3.0"}},
		digests: map[string]string{"traefik:v3.1@40c2d6f1d8f0": "sha256:new"},
	}
	out := &fakeInspector{repoDigests: map[string]string{
		"40c2d6f1d8f0": `["traefik@sha256:old"]`,
	}}
	c := New(testConfig(map[string]map[string]string{
		"proxy": {"traefik": "traefik:v3.1@40c2d6f1d8f0"},
	}, reg, out))

	c.RunOnce(context.Background())

	got := c.Snapshot().Stacks["proxy"]["traefik"]
	want := ServiceUpdate{Running: "v3.1", Rebuilt: true}
	if got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if len(out.calls) != 1 || out.calls[0][len(out.calls[0])-1] != "40c2d6f1d8f0" {
		t.Errorf("inspect calls = %v", out.calls)
	}
}

func TestRunOnce_RepulledTagIsRebuiltWhileTheOldImageRuns(t *testing.T) {
	const ref = "traefik:v3.1@40c2d6f1d8f0"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"v3.1"}}, digests: map[string]string{ref: "sha256:new"}}
	out := &fakeInspector{repoDigests: map[string]string{
		"traefik:v3.1": `["traefik@sha256:new"]`,
		"40c2d6f1d8f0": `["traefik@sha256:old"]`,
	}}
	c := New(testConfig(map[string]map[string]string{"proxy": {"traefik": ref}}, reg, out))
	c.RunOnce(context.Background())
	if got, want := c.Snapshot().Stacks["proxy"]["traefik"], (ServiceUpdate{Running: "v3.1", Rebuilt: true}); got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
}

func TestRunOnce_UpToDateYieldsNoEntry(t *testing.T) {
	reg := &fakeRegistry{
		tags:    map[string][]string{"traefik:v3.1@40c2d6f1d8f0": {"v3.1"}},
		digests: map[string]string{"traefik:v3.1@40c2d6f1d8f0": "sha256:same"},
	}
	out := &fakeInspector{repoDigests: map[string]string{
		"40c2d6f1d8f0": `["traefik@sha256:same"]`,
	}}
	c := New(testConfig(map[string]map[string]string{
		"proxy": {"traefik": "traefik:v3.1@40c2d6f1d8f0"},
	}, reg, out))

	c.RunOnce(context.Background())

	if snap := c.Snapshot(); len(snap.Stacks) != 0 {
		t.Errorf("expected no entries, got %+v", snap.Stacks)
	}
}

func TestRunOnce_DigestPinnedComparesWithoutInspect(t *testing.T) {
	const pinned = "postgres:16@sha256:old"
	reg := &fakeRegistry{
		tags:    map[string][]string{pinned: {"16"}},
		digests: map[string]string{pinned: "sha256:new"},
	}
	out := &fakeInspector{}
	c := New(testConfig(map[string]map[string]string{
		"db": {"postgres": pinned},
	}, reg, out))

	c.RunOnce(context.Background())

	got := c.Snapshot().Stacks["db"]["postgres"]
	if !got.Rebuilt {
		t.Errorf("update = %+v, want rebuilt", got)
	}
	// The reference itself carries the digest; docker is not consulted.
	if len(out.calls) != 0 {
		t.Errorf("unexpected inspect calls: %v", out.calls)
	}
}

func TestRunOnce_NonVersionTagSkipsTagListing(t *testing.T) {
	reg := &fakeRegistry{
		digests: map[string]string{"redis:latest@40c2d6f1d8f0": "sha256:new"},
	}
	out := &fakeInspector{repoDigests: map[string]string{
		"40c2d6f1d8f0": `["redis@sha256:old"]`,
	}}
	c := New(testConfig(map[string]map[string]string{
		"cache": {"redis": "redis:latest@40c2d6f1d8f0"},
	}, reg, out))

	c.RunOnce(context.Background())

	if len(reg.tagCalls) != 0 {
		t.Errorf("tags were listed for a non-version tag: %v", reg.tagCalls)
	}
	if got := c.Snapshot().Stacks["cache"]["redis"]; !got.Rebuilt {
		t.Errorf("update = %+v, want rebuilt", got)
	}
}

func TestRunOnce_LocallyBuiltImageIsSkipped(t *testing.T) {
	reg := &fakeRegistry{}
	out := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `[]`}}
	c := New(testConfig(map[string]map[string]string{
		"app": {"web": "myapp:latest@40c2d6f1d8f0"},
	}, reg, out))

	c.RunOnce(context.Background())

	if snap := c.Snapshot(); len(snap.Stacks) != 0 {
		t.Errorf("expected no entries, got %+v", snap.Stacks)
	}
}

func TestRunOnce_OptedOutStackNeverTouchesTheRegistry(t *testing.T) {
	reg := &fakeRegistry{tags: map[string][]string{
		"gitea/gitea:1.22.3": {"1.22.6"},
	}}
	cfg := testConfig(map[string]map[string]string{
		"gitea": {"server": "gitea/gitea:1.22.3"},
	}, reg, &fakeInspector{})
	cfg.Include = func(stack string) (bool, error) { return stack != "gitea", nil }
	c := New(cfg)

	c.RunOnce(context.Background())

	if len(reg.tagCalls)+len(reg.digestCalls) != 0 {
		t.Errorf("registry was asked about an opted-out stack: %v %v", reg.tagCalls, reg.digestCalls)
	}
	if snap := c.Snapshot(); len(snap.Stacks) != 0 {
		t.Errorf("expected no entries, got %+v", snap.Stacks)
	}
}

func newerTagFixture() (map[string]map[string]string, *fakeRegistry) {
	reg := &fakeRegistry{tags: map[string][]string{
		"gitea/gitea:1.22.3": {"1.22.3", "1.22.6"},
	}}
	running := map[string]map[string]string{
		"gitea": {"server": "gitea/gitea:1.22.3"},
	}
	return running, reg
}

func TestNotify_OncePerAdvertisedVersion(t *testing.T) {
	running, reg := newerTagFixture()
	var alerts []Alert
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())
	c.RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Fatalf("alerts = %+v, want exactly one", alerts)
	}
	want := Alert{Stack: "gitea", Service: "server", Image: "gitea/gitea:1.22.3", Running: "1.22.3", Latest: "1.22.6"}
	if alerts[0] != want {
		t.Errorf("alert = %+v, want %+v", alerts[0], want)
	}

	// A newer advertised version alerts again.
	reg.tags["gitea/gitea:1.22.3"] = []string{"1.22.3", "1.22.7"}
	c.RunOnce(context.Background())
	if len(alerts) != 2 || alerts[1].Latest != "1.22.7" {
		t.Errorf("alerts = %+v, want a second one for 1.22.7", alerts)
	}
}

func TestNotify_DedupSurvivesRestart(t *testing.T) {
	running, reg := newerTagFixture()
	statePath := filepath.Join(t.TempDir(), "update-check.yaml")

	var alerts []Alert
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	cfg.StatePath = statePath
	New(cfg).RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Fatalf("first process: alerts = %+v", alerts)
	}

	// A new Checker over the same state file must not re-send the standing update.
	New(cfg).RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Errorf("restart re-sent a standing update: %+v", alerts)
	}
}

func TestNotify_ClearedUpdateReAlertsWhenItReturns(t *testing.T) {
	running, reg := newerTagFixture()
	out := &fakeInspector{}
	var alerts []Alert
	cfg := testConfig(running, reg, out)
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())

	running["gitea"]["server"] = "gitea/gitea:1.22.6"
	reg.tags["gitea/gitea:1.22.6"] = []string{"1.22.3", "1.22.6"}
	reg.digests = map[string]string{"gitea/gitea:1.22.6": "sha256:x"}
	out.repoDigests = map[string]string{"gitea/gitea:1.22.6": `["gitea/gitea@sha256:x"]`}
	c.RunOnce(context.Background())

	// A later update to the same version string as before alerts again.
	running["gitea"]["server"] = "gitea/gitea:1.22.3"
	c.RunOnce(context.Background())
	if len(alerts) != 2 {
		t.Errorf("alerts = %+v, want re-alert after the update had cleared", alerts)
	}
}

func TestNotify_RegistryErrorKeepsDedup(t *testing.T) {
	running, reg := newerTagFixture()
	var alerts []Alert
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Fatalf("alerts = %+v", alerts)
	}

	// Registry down: the service is skipped, but the dedup record survives …
	reg.err = errors.New("registry unreachable")
	c.RunOnce(context.Background())
	if _, listed := c.Snapshot().Failed["gitea"]["server"]; !listed {
		t.Errorf("the failed check is not listed: %v", c.Snapshot().Failed)
	}
	if len(alerts) != 1 {
		t.Errorf("a kept result alerted: %+v", alerts)
	}

	// … so recovery with the same standing update does not page again.
	reg.err = nil
	c.RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Errorf("a registry outage caused a duplicate alert: %+v", alerts)
	}
}

// A failed check must not read as "up to date": the last result stays until the image changes.
func TestRunOnce_AStackThatCannotBeReadCountsAsAFailedCheck(t *testing.T) {
	running, reg := newerTagFixture()
	statePath := filepath.Join(t.TempDir(), "update-check.yaml")
	var alerts []Alert
	var broken error
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.StatePath = statePath
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	cfg.Include = func(string) (bool, error) { return broken == nil, broken }
	c := New(cfg)
	c.RunOnce(context.Background())
	asked := len(reg.tagCalls)

	broken = errors.New("stack has a configuration error")
	c.RunOnce(context.Background())

	snap := c.Snapshot()
	if goodAt := snap.Failed["gitea"]["server"]; goodAt == nil || snap.Stacks["gitea"]["server"].Latest != "1.22.6" {
		t.Errorf("snapshot = %+v, want the last result marked as failed", snap)
	}
	if len(reg.tagCalls) != asked {
		t.Errorf("the registry was asked about a broken stack: %v", reg.tagCalls)
	}

	// A restart while the stack is broken knows no result, but still what was sent.
	c = New(cfg)
	c.RunOnce(context.Background())
	if goodAt, failed := c.Snapshot().Failed["gitea"]["server"]; !failed || goodAt != nil || len(c.Snapshot().Stacks) != 0 {
		t.Errorf("snapshot after a restart = %+v, want failed without a result", c.Snapshot())
	}

	broken = nil
	c.RunOnce(context.Background())
	if len(alerts) != 1 {
		t.Errorf("alerts = %+v, want only the first one", alerts)
	}
}

func TestRunOnce_FailedCheckKeepsTheLastResultAndSaysSo(t *testing.T) {
	running, reg := newerTagFixture()
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	good := now
	out := &fakeInspector{}
	cfg := testConfig(running, reg, out)
	cfg.Now = func() time.Time { return now }
	c := New(cfg)

	c.RunOnce(context.Background())
	if c.Snapshot().Failed != nil {
		t.Fatalf("a good check reports failures: %v", c.Snapshot().Failed)
	}

	reg.err = errors.New("registry unreachable")
	for range 2 { // the time is the last good check's, not the previous check's
		now = now.Add(6 * time.Hour)
		c.RunOnce(context.Background())
	}
	snap := c.Snapshot()
	if got := snap.Stacks["gitea"]["server"].Latest; got != "1.22.6" {
		t.Errorf("kept update = %q, want 1.22.6", got)
	}
	if at := snap.Failed["gitea"]["server"]; at == nil || !at.Equal(good) {
		t.Errorf("last good check = %v, want %v", at, good)
	}

	// Another image runs now: the kept result is not about it.
	running["gitea"]["server"] = "gitea/gitea:1.22.6"
	c.RunOnce(context.Background())
	snap = c.Snapshot()
	at, listed := snap.Failed["gitea"]["server"]
	if len(snap.Stacks) != 0 || !listed || at != nil {
		t.Errorf("after the image changed: stacks %v, failed %v (listed %v)", snap.Stacks, at, listed)
	}

	reg.err = nil
	reg.tags["gitea/gitea:1.22.6"] = []string{"1.22.6"}
	reg.digests = map[string]string{"gitea/gitea:1.22.6": "sha256:x"}
	out.repoDigests = map[string]string{"gitea/gitea:1.22.6": `["gitea/gitea@sha256:x"]`}
	c.RunOnce(context.Background())
	if c.Snapshot().Failed != nil {
		t.Errorf("a recovered check still reports failures: %v", c.Snapshot().Failed)
	}
	data, err := json.Marshal(c.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"failed"`) {
		t.Errorf("a recovered snapshot still carries failed: %s", data)
	}
}

// A half-failed check updates the tags it could list and keeps the rebuild it could not ask about.
func TestRunOnce_FailedRebuildCheckKeepsTheLastRebuildBesideTheFreshMajor(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"16", "17"}}, digests: map[string]string{ref: "sha256:new"}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())
	reg.tags[ref] = []string{"16", "18"}
	reg.digests = nil
	c.RunOnce(context.Background())

	want := ServiceUpdate{Running: "16", Latest: "18", Level: "major", Rebuilt: true}
	if got := c.Snapshot().Stacks["db"]["postgres"]; got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if at := c.Snapshot().Failed["db"]["postgres"]; at == nil {
		t.Errorf("failed = %v, want the last good time", c.Snapshot().Failed)
	}
	wantAlerts := []Alert{
		{Stack: "db", Service: "postgres", Image: ref, Running: "16", Rebuilt: true},
		{Stack: "db", Service: "postgres", Image: ref, Running: "16", Latest: "17"},
		{Stack: "db", Service: "postgres", Image: ref, Running: "16", Latest: "18"},
	}
	if !slices.Equal(alerts, wantAlerts) {
		t.Errorf("alerts = %+v, want %+v", alerts, wantAlerts)
	}
}

// errTooLongList is the error of a repository whose tag list the client gives up on.
var errTooLongList = fmt.Errorf("app: %w (10 pages)", registry.ErrTooManyTagPages)

func TestRunOnce_TooLongTagListStillChecksForARebuild(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	reg := &fakeRegistry{tagsErr: errTooLongList, digests: map[string]string{ref: "sha256:new"}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	for range 2 {
		c.RunOnce(context.Background())
	}

	want := ServiceUpdate{Running: "16", Rebuilt: true}
	if got := c.Snapshot().Stacks["db"]["postgres"]; got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if at, listed := c.Snapshot().Failed["db"]["postgres"]; !listed || at != nil {
		t.Errorf("failed = %v, want the service without a good check", c.Snapshot().Failed)
	}
	if wantAlerts := []Alert{{Stack: "db", Service: "postgres", Image: ref, Running: "16", Rebuilt: true}}; !slices.Equal(alerts, wantAlerts) {
		t.Errorf("alerts = %+v, want %+v", alerts, wantAlerts)
	}
}

// The digest answer is fresh even though the listing is not: it replaces the kept rebuild and nothing else.
func TestRunOnce_TooLongTagListKeepsTheLastTagsBesideTheFreshRebuildAnswer(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	tests := []struct {
		name     string
		tags     []string
		digest   string // upstream once the list is too long; "" fails the lookup
		rebuilt  bool   // upstream had moved at the last good check
		want     ServiceUpdate
		wantNone bool
		alerts   int // after the good check
	}{
		{name: "moved", tags: []string{"16", "17"}, digest: "sha256:new",
			want: ServiceUpdate{Running: "16", Latest: "17", Level: "major", Rebuilt: true}, alerts: 1},
		{name: "moved back", tags: []string{"16", "17"}, digest: "sha256:old", rebuilt: true,
			want: ServiceUpdate{Running: "16", Latest: "17", Level: "major"}},
		{name: "moved back without a major", tags: []string{"16"}, digest: "sha256:old", rebuilt: true, wantNone: true},
		{name: "digest unanswered", tags: []string{"16"}, rebuilt: true,
			want: ServiceUpdate{Running: "16", Rebuilt: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := "sha256:old"
			if tt.rebuilt {
				upstream = "sha256:new"
			}
			reg := &fakeRegistry{tags: map[string][]string{ref: tt.tags}, digests: map[string]string{ref: upstream}}
			var alerts []Alert
			cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
			cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
			c := New(cfg)
			c.RunOnce(context.Background())
			alerts = nil

			reg.tagsErr = errTooLongList
			reg.digests = map[string]string{}
			if tt.digest != "" {
				reg.digests[ref] = tt.digest
			}
			c.RunOnce(context.Background())

			got, listed := c.Snapshot().Stacks["db"]["postgres"]
			if listed == tt.wantNone || got != tt.want {
				t.Errorf("update = %+v (listed %v), want %+v", got, listed, tt.want)
			}
			if at := c.Snapshot().Failed["db"]["postgres"]; at == nil {
				t.Errorf("failed = %v, want the last good time", c.Snapshot().Failed)
			}
			if len(alerts) != tt.alerts {
				t.Errorf("alerts = %+v, want %d", alerts, tt.alerts)
			}
		})
	}
}

// A rebuild that the kept newer tag of the running major hides is not announced either.
func TestRunOnce_TooLongTagListDoesNotAlertARebuildBelowAKeptTag(t *testing.T) {
	const ref = "gitea/gitea:1.22.3@sha256:old"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"1.22.3", "1.22.6"}}, digests: map[string]string{ref: "sha256:new"}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"gitea": {"server": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)
	c.RunOnce(context.Background())
	alerts = nil

	reg.tagsErr = errTooLongList
	c.RunOnce(context.Background())

	if len(reg.digestCalls) != 1 {
		t.Fatalf("digest calls = %v, want the rebuild asked", reg.digestCalls)
	}
	want := ServiceUpdate{Running: "1.22.3", Latest: "1.22.6", InMajor: "1.22.6", Level: "patch"}
	if got := c.Snapshot().Stacks["gitea"]["server"]; got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if len(alerts) != 0 {
		t.Errorf("alerts = %+v, want none", alerts)
	}
}

// Without a local digest nothing can be said about a rebuild, so the kept one stays.
func TestRunOnce_TooLongTagListWithoutALocalDigestKeepsTheRebuild(t *testing.T) {
	const ref = "traefik:v3.1@40c2d6f1d8f0"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"v3.1"}}, digests: map[string]string{ref: "sha256:new"}}
	out := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `["traefik@sha256:old"]`}}
	c := New(testConfig(map[string]map[string]string{"proxy": {"traefik": ref}}, reg, out))
	c.RunOnce(context.Background())

	reg.tagsErr = errTooLongList
	out.repoDigests["40c2d6f1d8f0"] = `[]`
	c.RunOnce(context.Background())

	if len(out.calls) != 2 || len(reg.digestCalls) != 1 {
		t.Fatalf("inspect calls = %v, digest calls = %v, want a second inspect and no second digest call", out.calls, reg.digestCalls)
	}
	want := ServiceUpdate{Running: "v3.1", Rebuilt: true}
	if got := c.Snapshot().Stacks["proxy"]["traefik"]; got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if at := c.Snapshot().Failed["proxy"]["traefik"]; at == nil {
		t.Errorf("failed = %v, want the last good time", c.Snapshot().Failed)
	}
}

func TestRunOnce_OtherListingErrorDoesNotAskForARebuild(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	reg := &fakeRegistry{tagsErr: errors.New("registry unavailable"), digests: map[string]string{ref: "sha256:new"}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())

	if _, listed := c.Snapshot().Failed["db"]["postgres"]; !listed {
		t.Fatalf("failed = %v, want the service listed", c.Snapshot().Failed)
	}
	if len(reg.digestCalls) != 0 {
		t.Errorf("digest calls = %v, want none", reg.digestCalls)
	}
	if got := c.Snapshot().Stacks; len(got) != 0 {
		t.Errorf("updates = %+v, want none", got)
	}
	if len(alerts) != 0 {
		t.Errorf("alerts = %+v, want none", alerts)
	}
}

// What a half-failed check published must survive the next failed one.
func TestRunOnce_FailedCheckKeepsWhatTheHalfFailedOnePublished(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	for name, hadGoodCheck := range map[string]bool{"after a good check": true, "with no good check": false} {
		t.Run(name, func(t *testing.T) {
			reg := &fakeRegistry{tags: map[string][]string{ref: {"16", "17"}}, digests: map[string]string{ref: "sha256:old"}}
			c := New(testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{}))
			if hadGoodCheck {
				c.RunOnce(context.Background())
			}
			reg.tags[ref] = []string{"16", "18"}
			reg.digests = nil
			c.RunOnce(context.Background())
			reg.err = errors.New("registry unreachable")
			c.RunOnce(context.Background())

			want := ServiceUpdate{Running: "16", Latest: "18", Level: "major"}
			if got := c.Snapshot().Stacks["db"]["postgres"]; got != want {
				t.Errorf("update = %+v, want %+v", got, want)
			}
			at, listed := c.Snapshot().Failed["db"]["postgres"]
			if !listed || (at != nil) != hadGoodCheck {
				t.Errorf("last good check = %v (listed %v), had one: %v", at, listed, hadGoodCheck)
			}
		})
	}
}

// Listed tags win even when they offer nothing: a withdrawn tag must not come back.
func TestRunOnce_HalfFailedCheckDropsAWithdrawnTag(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	tests := []struct {
		name, firstDigest string
		want              map[string]ServiceUpdate
	}{
		{"nothing left to say", "sha256:old", nil},
		{"the rebuild stays", "sha256:new", map[string]ServiceUpdate{"postgres": {Running: "16", Rebuilt: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := &fakeRegistry{tags: map[string][]string{ref: {"16", "17"}}, digests: map[string]string{ref: tt.firstDigest}}
			c := New(testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{}))
			c.RunOnce(context.Background())

			reg.tags[ref] = []string{"16"}
			reg.digests = nil
			c.RunOnce(context.Background())

			if got := c.Snapshot().Stacks["db"]; !maps.Equal(got, tt.want) {
				t.Errorf("updates = %+v, want %+v", got, tt.want)
			}
			if _, listed := c.Snapshot().Failed["db"]["postgres"]; !listed {
				t.Errorf("failed = %v, want the service listed", c.Snapshot().Failed)
			}
		})
	}
}

func TestRunOnce_RegistryErrorLeavesServiceUnclaimed(t *testing.T) {
	running, reg := newerTagFixture()
	reg.err = errors.New("boom")
	c := New(testConfig(running, reg, &fakeInspector{}))

	c.RunOnce(context.Background())

	if snap := c.Snapshot(); len(snap.Stacks) != 0 {
		t.Errorf("an errored check must not claim anything, got %+v", snap.Stacks)
	}
}

func TestRunOnce_ReportsTheApplicableUpdateAndTheMajorSeparately(t *testing.T) {
	tests := []struct {
		name, running string
		tags          []string
		digest        string
		want          ServiceUpdate
	}{
		{"minor and major", "16.4", []string{"16.4", "16.6", "17.2"}, "sha256:old", ServiceUpdate{Running: "16.4", Latest: "17.2", InMajor: "16.6", Level: "minor"}},
		{"0.x keeps its line", "0.9.0", []string{"0.10.0", "0.11.2", "1.0.0"}, "sha256:old", ServiceUpdate{Running: "0.9.0", Latest: "1.0.0", InMajor: "0.11.2", Level: "minor"}},
		{"only a major", "16.4", []string{"16.4", "17.2"}, "sha256:old", ServiceUpdate{Running: "16.4", Latest: "17.2", Level: "major"}},
		{"only a patch", "1.22.3", []string{"1.22.6"}, "sha256:old", ServiceUpdate{Running: "1.22.3", Latest: "1.22.6", InMajor: "1.22.6", Level: "patch"}},
		{"a rebuilt tag beside a major", "16", []string{"16", "17"}, "sha256:new", ServiceUpdate{Running: "16", Latest: "17", Level: "major", Rebuilt: true}},
		{"nothing", "16.4", []string{"16.4", "15.9"}, "sha256:old", ServiceUpdate{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := "postgres:" + tt.running + "@40c2d6f1d8f0"
			reg := &fakeRegistry{tags: map[string][]string{ref: tt.tags}, digests: map[string]string{ref: tt.digest}}
			out := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `["postgres@sha256:old"]`}}
			c := New(testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, out))

			c.RunOnce(context.Background())

			if len(reg.tagCalls) != 1 {
				t.Fatalf("tag listings = %d, want 1", len(reg.tagCalls))
			}
			if got := c.Snapshot().Stacks["db"]["postgres"]; got != tt.want {
				t.Errorf("update = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNotify_MajorRecordedUnderTheServiceKeyIsNotSentAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-check.yaml")
	writeState(t, path, "notified:\n  db/postgres: tag:17.2\n")
	const ref = "postgres:16.4"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"16.6", "17.2"}}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.StatePath = path
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }

	New(cfg).RunOnce(context.Background())

	if want := (Alert{Stack: "db", Service: "postgres", Image: ref, Running: "16.4", Latest: "16.6"}); len(alerts) != 1 || alerts[0] != want {
		t.Errorf("alerts = %+v, want only %+v", alerts, want)
	}
	got := loadNotified(path)
	if len(got) != 2 || got["db/postgres"] != "tag:16.6" || got["db/postgres#major"] != "tag:17.2" {
		t.Errorf("persisted dedup = %v", got)
	}
}

// A rebuild and a major version are separate facts: each alerts once, and an outage forgets neither.
func TestNotify_RebuildAndMajorAlertOnceEachAcrossAnOutage(t *testing.T) {
	const ref = "postgres:16@sha256:old"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"16", "17"}}, digests: map[string]string{ref: "sha256:new"}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())
	reg.err = errors.New("registry unreachable")
	c.RunOnce(context.Background())
	reg.err = nil
	c.RunOnce(context.Background())

	want := []Alert{
		{Stack: "db", Service: "postgres", Image: ref, Running: "16", Rebuilt: true},
		{Stack: "db", Service: "postgres", Image: ref, Running: "16", Latest: "17"},
	}
	if !slices.Equal(alerts, want) {
		t.Errorf("alerts = %+v, want %+v", alerts, want)
	}
}

// A rebuild check that fails must not take the major version found before it down with it.
func TestRunOnce_FailedRebuildCheckKeepsTheMajor(t *testing.T) {
	const ref = "postgres:16.4@40c2d6f1d8f0"
	inspectable := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `["postgres@sha256:old"]`}}
	tests := []struct {
		name      string
		digests   map[string]string // none: ManifestDigest fails
		outputter *fakeInspector
		wantLog   string
	}{
		{"manifest digest fails", nil, inspectable, "no digest for " + ref},
		{"inspect fails", nil, &fakeInspector{}, "no such image: 40c2d6f1d8f0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "update-check.yaml")
			writeState(t, path, "notified:\n  db/postgres: digest:sha256:seen\n")
			reg := &fakeRegistry{tags: map[string][]string{ref: {"17.2"}}, digests: tt.digests}
			var alerts []Alert
			cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, tt.outputter)
			cfg.StatePath = path
			cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
			c := New(cfg)
			logs := captureLogs(t)

			c.RunOnce(context.Background())
			c.RunOnce(context.Background())

			want := ServiceUpdate{Running: "16.4", Latest: "17.2", Level: "major"}
			if got := c.Snapshot().Stacks["db"]["postgres"]; got != want {
				t.Errorf("update = %+v, want %+v", got, want)
			}
			if want := (Alert{Stack: "db", Service: "postgres", Image: ref, Running: "16.4", Latest: "17.2"}); len(alerts) != 1 || alerts[0] != want {
				t.Errorf("alerts = %+v, want only %+v", alerts, want)
			}
			if !strings.Contains(logs.String(), tt.wantLog) {
				t.Errorf("log = %q, want it to name %q", logs.String(), tt.wantLog)
			}
			got := loadNotified(path)
			if len(got) != 2 || got["db/postgres"] != "digest:sha256:seen" || got["db/postgres#major"] != "tag:17.2" {
				t.Errorf("persisted dedup = %v", got)
			}
		})
	}
}

// The upgrade case: a standing major alone, recorded under the plain key, sends nothing.
func TestNotify_OnlyMajorRecordedUnderTheServiceKeyMovesSilently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-check.yaml")
	writeState(t, path, "notified:\n  db/postgres: tag:17.2\n")
	const ref = "postgres:16.4"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"17.2"}}}
	var alerts []Alert
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Outputter = nil
	cfg.StatePath = path
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }

	New(cfg).RunOnce(context.Background())

	if len(alerts) != 0 {
		t.Errorf("alerts = %+v, want none", alerts)
	}
	got := loadNotified(path)
	if len(got) != 1 || got["db/postgres#major"] != "tag:17.2" {
		t.Errorf("persisted dedup = %v", got)
	}
}

func TestSnapshot_NilBeforeFirstRun(t *testing.T) {
	running, reg := newerTagFixture()
	if snap := New(testConfig(running, reg, &fakeInspector{})).Snapshot(); snap != nil {
		t.Errorf("snapshot before any run = %+v, want nil", snap)
	}
}

func TestRun_TicksAndStopsOnCancel(t *testing.T) {
	running, reg := newerTagFixture()
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.Interval = time.Millisecond
	ran := make(chan struct{}, 16)
	cfg.OnChange = func() { ran <- struct{}{} }
	c := New(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()

	// One immediate run plus at least one tick — blocking receives, no sleeps.
	<-ran
	<-ran
	cancel()
	<-done
}

func TestRunOnceIfChanged_SkipsWhileRunningImagesAreUnchanged(t *testing.T) {
	running, reg := newerTagFixture()
	c := New(testConfig(running, reg, &fakeInspector{}))

	c.RunOnce(context.Background())
	calls := len(reg.tagCalls)

	// Same running images: the nudge reports false and asks the registry nothing.
	if c.RunOnceIfChanged(context.Background()) {
		t.Error("RunOnceIfChanged ran despite unchanged running images")
	}
	if len(reg.tagCalls) != calls {
		t.Errorf("registry was consulted on a skipped nudge: %v", reg.tagCalls)
	}

	running["gitea"]["server"] = "gitea/gitea:1.22.6"
	reg.tags["gitea/gitea:1.22.6"] = []string{"1.22.3", "1.22.6"}
	reg.digests = map[string]string{"gitea/gitea:1.22.6": "sha256:x"}
	if !c.RunOnceIfChanged(context.Background()) {
		t.Fatal("RunOnceIfChanged skipped despite changed running images")
	}
	if len(c.Snapshot().Stacks) != 0 {
		t.Errorf("applied update still advertised: %+v", c.Snapshot().Stacks)
	}
}

func TestRunOnce_BeforeTheStackSetIsKnownTouchesNothing(t *testing.T) {
	running, reg := newerTagFixture()
	statePath := filepath.Join(t.TempDir(), "update-check.yaml")
	var alerts []Alert
	changes := 0
	cfg := testConfig(running, reg, &fakeInspector{})
	cfg.StatePath = statePath
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	cfg.OnChange = func() { changes++ }
	New(cfg).RunOnce(context.Background()) // the process before the restart
	saved, err := os.ReadFile(statePath)
	if err != nil || len(alerts) != 1 || changes != 1 {
		t.Fatalf("setup: alerts = %+v, changes = %d, err = %v", alerts, changes, err)
	}

	pending := true
	cfg.Pending = func() bool { return pending }
	cfg.Include = func(string) (bool, error) { return !pending, nil }
	c := New(cfg)
	c.RunOnce(context.Background())
	if c.RunOnceIfChanged(context.Background()) {
		t.Error("RunOnceIfChanged reports a check while the stack set is unknown")
	}

	if after, err := os.ReadFile(statePath); err != nil || !bytes.Equal(after, saved) {
		t.Errorf("state = %q, %v, want it untouched: %q", after, err, saved)
	}
	if c.Snapshot() != nil || changes != 1 {
		t.Errorf("snapshot = %+v, changes = %d, want nothing published", c.Snapshot(), changes)
	}

	pending = false
	if !c.RunOnceIfChanged(context.Background()) {
		t.Fatal("the first check after the stack set is known did not run")
	}
	if got := c.Snapshot().Stacks["gitea"]["server"].Latest; got != "1.22.6" {
		t.Errorf("latest = %q, want 1.22.6", got)
	}
	if len(alerts) != 1 {
		t.Errorf("alerts = %+v, want nothing sent again", alerts)
	}
}

func TestRunOnceIfChanged_FirstCallRuns(t *testing.T) {
	running, reg := newerTagFixture()
	c := New(testConfig(running, reg, &fakeInspector{}))
	if !c.RunOnceIfChanged(context.Background()) {
		t.Fatal("first RunOnceIfChanged must run (nothing was checked yet)")
	}
}

// A non-zero CheckedAt is the positive signal the default clock applied.
func TestNew_DefaultsTheClock(t *testing.T) {
	c := New(Config{Running: func() map[string]map[string]string { return nil }})

	c.RunOnce(context.Background())

	if c.Snapshot().CheckedAt.IsZero() {
		t.Fatal("CheckedAt is zero; New did not default the clock")
	}
}

// time.NewTicker panics on zero; OnChange signals the single run.
func TestRun_NonPositiveIntervalRunsOnceAndReturns(t *testing.T) {
	for _, interval := range []time.Duration{0, -time.Minute} {
		t.Run(interval.String(), func(t *testing.T) {
			var runs int
			c := New(Config{
				Interval: interval,
				Running:  func() map[string]map[string]string { return nil },
				OnChange: func() { runs++ },
			})

			c.Run(context.Background())

			if runs != 1 {
				t.Fatalf("OnChange ran %d times, want exactly 1", runs)
			}
		})
	}
}

func TestCheckService_ErrorAndSkipPaths(t *testing.T) {
	registryDown := errors.New("registry down")
	isRegistryDown := func(err error) bool { return errors.Is(err, registryDown) }
	isSyntaxErr := func(err error) bool {
		var syntaxErr *json.SyntaxError
		return errors.As(err, &syntaxErr)
	}
	isAnyErr := func(err error) bool { return err != nil }
	inspectable := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `["redis@sha256:old"]`}}

	tests := []struct {
		name            string
		ref             string
		registry        *fakeRegistry
		outputter       Outputter
		wantErr         func(error) bool
		wantClaim       bool
		wantTagCalls    int
		wantDigestCalls int
	}{
		{
			// No registry call proves it failed at parsing, before any lookup.
			name:     "unparseable reference errors",
			ref:      ":latest",
			registry: &fakeRegistry{},
			wantErr:  isAnyErr,
		},
		{
			name:         "tag listing failure errors",
			ref:          "gitea/gitea:1.22.3",
			registry:     &fakeRegistry{err: registryDown},
			wantErr:      isRegistryDown,
			wantTagCalls: 1,
		},
		{
			// A non-version tag skips the tag listing, so the error surfaces from the digest lookup.
			name:            "manifest digest failure errors",
			ref:             "redis:latest@40c2d6f1d8f0",
			registry:        &fakeRegistry{err: registryDown},
			outputter:       inspectable,
			wantErr:         isRegistryDown,
			wantDigestCalls: 1,
		},
		{
			// Positive control for the next case: with an outputter, a moved digest is claimed.
			name:            "moved digest is a rebuilt claim",
			ref:             "redis:latest@40c2d6f1d8f0",
			registry:        &fakeRegistry{digests: map[string]string{"redis:latest@40c2d6f1d8f0": "sha256:new"}},
			outputter:       inspectable,
			wantClaim:       true,
			wantDigestCalls: 1,
		},
		{
			name:      "no outputter means no digest claim",
			ref:       "redis:latest@40c2d6f1d8f0",
			registry:  &fakeRegistry{},
			outputter: nil,
			wantClaim: false,
		},
		{
			name:      "unparseable inspect output errors",
			ref:       "redis:latest@40c2d6f1d8f0",
			registry:  &fakeRegistry{},
			outputter: &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": "not-json"}},
			wantErr:   isSyntaxErr,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New(Config{Registry: tt.registry, Outputter: tt.outputter})

			upd, _, _, _, err := c.checkService(context.Background(), "stack", "service", tt.ref)

			if got := len(tt.registry.tagCalls); got != tt.wantTagCalls {
				t.Errorf("checkService(%q) listed tags %d times, want %d", tt.ref, got, tt.wantTagCalls)
			}
			if got := len(tt.registry.digestCalls); got != tt.wantDigestCalls {
				t.Errorf("checkService(%q) looked up digests %d times, want %d", tt.ref, got, tt.wantDigestCalls)
			}
			if tt.wantErr != nil {
				if !tt.wantErr(err) {
					t.Fatalf("checkService(%q) err = %v, not the expected error", tt.ref, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("checkService(%q) unexpected error: %v", tt.ref, err)
			}
			if (upd != nil) != tt.wantClaim {
				t.Errorf("checkService(%q) update = %+v, want a claim = %v", tt.ref, upd, tt.wantClaim)
			}
		})
	}
}

func TestRunningEqual(t *testing.T) {
	base := map[string]map[string]string{"a": {"x": "img:1"}}

	tests := []struct {
		name string
		a, b map[string]map[string]string
		want bool
	}{
		{"equal maps", base, map[string]map[string]string{"a": {"x": "img:1"}}, true},
		{"different stack count", base, map[string]map[string]string{}, false},
		{"different stack name", base, map[string]map[string]string{"b": {"x": "img:1"}}, false},
		{"different service", base, map[string]map[string]string{"a": {"y": "img:1"}}, false},
		{"different image", base, map[string]map[string]string{"a": {"x": "img:2"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runningEqual(tt.a, tt.b); got != tt.want {
				t.Errorf("runningEqual(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestRunOnce_CandidatesAreFilteredBeforeTheComparison(t *testing.T) {
	const ref = "app:0.9.0"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"0.9.0", "0.11.2", "1.0.0"}}}
	var alerts []Alert
	var asked []string
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{})
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	cfg.Candidates = func(stack, service string, tags []string) []string {
		asked = append(asked, stack+"/"+service)
		return slices.DeleteFunc(slices.Clone(tags), func(tag string) bool { return tag == "1.0.0" })
	}
	c := New(cfg)

	c.RunOnce(context.Background())

	if len(asked) != 1 || asked[0] != "web/app" {
		t.Fatalf("filter asked for %v, want web/app once", asked)
	}
	want := ServiceUpdate{Running: "0.9.0", Latest: "0.11.2", InMajor: "0.11.2", Level: "minor"}
	if got := c.Snapshot().Stacks["web"]["app"]; got != want {
		t.Errorf("update = %+v, want %+v", got, want)
	}
	if len(alerts) != 1 || alerts[0].Latest != "0.11.2" {
		t.Errorf("alerts = %+v, want only 0.11.2", alerts)
	}
}

func hiddenConfig(tags ...string) Config {
	const ref = "app:0.9.0"
	reg := &fakeRegistry{tags: map[string][]string{ref: tags}}
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{})
	cfg.Outputter = nil // no digest check: only the tags decide
	return cfg
}

func dropTag(drop string) func(string, string, []string) []string {
	return func(_, _ string, tags []string) []string {
		return slices.DeleteFunc(slices.Clone(tags), func(t string) bool { return t == drop })
	}
}

func hiddenByIgnore(_, _, _ string) (rule, limit string) { return "ignore", "" }

func TestCheck_ReportsTagHiddenByRule(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "0.11.2", "1.0.0")
	cfg.Candidates = dropTag("1.0.0")
	cfg.HiddenBy = hiddenByIgnore
	var alerts []Alert
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())

	if got, want := c.Snapshot().Hidden["web"]["app"], (HiddenUpdate{Tag: "1.0.0", Rule: "ignore"}); got != want {
		t.Errorf("hidden = %+v, want %+v", got, want)
	}
	if got := c.Snapshot().Stacks["web"]["app"].Latest; got != "0.11.2" {
		t.Errorf("latest = %q, want 0.11.2", got)
	}
	if len(alerts) != 1 || alerts[0].Latest != "0.11.2" {
		t.Errorf("alerts = %+v, want only 0.11.2", alerts)
	}
}

func TestCheck_ReportsTagHiddenByCap(t *testing.T) {
	const ref = "postgres:16.4"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"16.4", "16.6", "17.2"}}}
	cfg := testConfig(map[string]map[string]string{"db": {"postgres": ref}}, reg, &fakeInspector{})
	cfg.Candidates = dropTag("17.2")
	cfg.HiddenBy = func(_, _, _ string) (rule, limit string) { return "max", "<17" }
	c := New(cfg)

	c.RunOnce(context.Background())

	if got, want := c.Snapshot().Hidden["db"]["postgres"], (HiddenUpdate{Tag: "17.2", Rule: "max", Limit: "<17"}); got != want {
		t.Errorf("hidden = %+v, want %+v", got, want)
	}
	if got := c.Snapshot().Stacks["db"]["postgres"].InMajor; got != "16.6" {
		t.Errorf("in_major = %q, want 16.6", got)
	}
}

func TestCheck_HiddenTagIsReportedWithoutAnUpdate(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "1.0.0")
	cfg.Candidates = dropTag("1.0.0")
	cfg.HiddenBy = hiddenByIgnore
	var alerts []Alert
	cfg.Notify = func(a Alert) { alerts = append(alerts, a) }
	c := New(cfg)

	c.RunOnce(context.Background())

	if got, want := c.Snapshot().Hidden["web"]["app"], (HiddenUpdate{Tag: "1.0.0", Rule: "ignore"}); got != want {
		t.Errorf("hidden = %+v, want %+v", got, want)
	}
	if n := len(c.Snapshot().Stacks); n != 0 {
		t.Errorf("stacks with an update = %d, want none", n)
	}
	if len(alerts) != 0 || len(c.notified) != 0 {
		t.Errorf("alerts = %+v, dedup = %v, want none for a hidden tag", alerts, c.notified)
	}
}

func TestCheck_OlderIgnoredTagIsNotReported(t *testing.T) {
	cfg := hiddenConfig("0.8.0", "0.9.0", "0.11.2")
	cfg.Candidates = dropTag("0.8.0")
	cfg.HiddenBy = hiddenByIgnore
	c := New(cfg)

	c.RunOnce(context.Background())

	if got := c.Snapshot().Stacks["web"]["app"].Latest; got != "0.11.2" {
		t.Fatalf("latest = %q, want 0.11.2: the check did not run", got)
	}
	if got := c.Snapshot().Hidden; got != nil {
		t.Errorf("hidden = %v, want none", got)
	}
}

func TestCheck_HiddenTagInsideTheRunningMajorBelowAnOfferedMajor(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "0.11.2", "1.0.0")
	cfg.Candidates = dropTag("0.11.2")
	cfg.HiddenBy = hiddenByIgnore
	c := New(cfg)

	c.RunOnce(context.Background())

	if got, want := c.Snapshot().Hidden["web"]["app"], (HiddenUpdate{Tag: "0.11.2", Rule: "ignore"}); got != want {
		t.Errorf("hidden = %+v, want %+v", got, want)
	}
	if got := c.Snapshot().Stacks["web"]["app"].Latest; got != "1.0.0" {
		t.Errorf("latest = %q, want 1.0.0", got)
	}
}

func TestCheck_NoHiddenForAFailedCheck(t *testing.T) {
	const ref = "app:0.9.0"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"0.9.0", "1.0.0"}}}
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{repoDigests: map[string]string{ref: `["app@sha256:local"]`}})
	cfg.Candidates = dropTag("1.0.0")
	cfg.HiddenBy = hiddenByIgnore
	c := New(cfg)

	c.RunOnce(context.Background())

	if _, failed := c.Snapshot().Failed["web"]["app"]; !failed {
		t.Fatal("the check did not fail")
	}
	if got := c.Snapshot().Hidden; got != nil {
		t.Errorf("hidden = %v, want none", got)
	}
}

func TestCheck_IgnoredTagBelowAnOfferedOneIsNotReported(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "0.10.0", "0.11.0")
	cfg.Candidates = dropTag("0.10.0")
	cfg.HiddenBy = hiddenByIgnore
	c := New(cfg)

	c.RunOnce(context.Background())

	if got := c.Snapshot().Stacks["web"]["app"].Latest; got != "0.11.0" {
		t.Fatalf("latest = %q, want 0.11.0: the check did not run", got)
	}
	if got := c.Snapshot().Hidden; got != nil {
		t.Errorf("hidden = %v, want none", got)
	}
}

func TestCheck_HiddenTagSurvivesTheDigestCheck(t *testing.T) {
	const ref = "app:0.9.0"
	for _, tt := range []struct {
		name, upstream string
		rebuilt        bool
	}{
		{"matching digest", "sha256:local", false},
		{"rebuilt tag", "sha256:upstream", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg := &fakeRegistry{tags: map[string][]string{ref: {"0.9.0", "1.0.0"}}, digests: map[string]string{ref: tt.upstream}}
			cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{repoDigests: map[string]string{ref: `["app@sha256:local"]`}})
			cfg.Candidates = dropTag("1.0.0")
			cfg.HiddenBy = hiddenByIgnore
			c := New(cfg)

			c.RunOnce(context.Background())

			if got, want := c.Snapshot().Hidden["web"]["app"], (HiddenUpdate{Tag: "1.0.0", Rule: "ignore"}); got != want {
				t.Errorf("hidden = %+v, want %+v", got, want)
			}
			if got := c.Snapshot().Stacks["web"]["app"].Rebuilt; got != tt.rebuilt || len(reg.digestCalls) != 1 {
				t.Errorf("rebuilt = %v after %d digest requests, want %v after one", got, len(reg.digestCalls), tt.rebuilt)
			}
		})
	}
}

func TestCheck_NoHiddenWithoutHook(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "0.11.2", "1.0.0")
	cfg.Candidates = dropTag("1.0.0")
	c := New(cfg)

	c.RunOnce(context.Background())

	b, err := json.Marshal(c.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, "0.11.2") || strings.Contains(s, "hidden") {
		t.Errorf("snapshot = %s, want the update and no hidden key", s)
	}
}

func TestCheck_UpdateCarriesReleaseNotes(t *testing.T) {
	cfg := hiddenConfig("0.9.0", "0.11.2", "1.0.0")
	var calls []string
	cfg.ReleaseNotes = func(_ context.Context, ref, tag string) string {
		calls = append(calls, ref+" "+tag)
		return "https://example.com/" + tag
	}
	c := New(cfg)

	c.RunOnce(context.Background())

	if got := c.Snapshot().Stacks["web"]["app"].ReleaseNotes; got != "https://example.com/0.11.2" {
		t.Errorf("release notes = %q, want the link of 0.11.2", got)
	}
	if !slices.Equal(calls, []string{"app:0.9.0 0.11.2"}) {
		t.Errorf("hook calls = %v, want exactly one for 0.11.2", calls)
	}
}

func TestCheck_NoReleaseNotesHook(t *testing.T) {
	c := New(hiddenConfig("0.9.0", "0.11.2"))

	c.RunOnce(context.Background())

	b, err := json.Marshal(c.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, "0.11.2") || strings.Contains(s, "release_notes") {
		t.Errorf("snapshot = %s, want the update and no release_notes key", s)
	}
}

func TestCheck_RebuildGetsNoReleaseNotes(t *testing.T) {
	const ref = "app:latest@40c2d6f1d8f0"
	reg := &fakeRegistry{digests: map[string]string{ref: "sha256:new"}}
	inspect := &fakeInspector{repoDigests: map[string]string{"40c2d6f1d8f0": `["app@sha256:old"]`}}
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, inspect)
	calls := 0
	cfg.ReleaseNotes = func(context.Context, string, string) string { calls++; return "https://example.com" }
	c := New(cfg)

	c.RunOnce(context.Background())

	if got := c.Snapshot().Stacks["web"]["app"]; !got.Rebuilt || got.ReleaseNotes != "" {
		t.Errorf("update = %+v, want a rebuild without a link", got)
	}
	if calls != 0 {
		t.Errorf("hook calls = %d, want none", calls)
	}
}

func TestCheck_ReleaseNotesStayWithTheLastGoodCheckAndAlertNothing(t *testing.T) {
	const ref = "app:0.9.0"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"0.9.0", "0.11.2"}}}
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{})
	cfg.Outputter = nil
	link, calls, alerts := "https://example.com/first", 0, 0
	cfg.ReleaseNotes = func(context.Context, string, string) string { calls++; return link }
	cfg.Notify = func(Alert) { alerts++ }
	c := New(cfg)
	c.RunOnce(context.Background())

	link = "https://example.com/second"
	c.RunOnce(context.Background())
	reg.err = errors.New("registry down")
	c.RunOnce(context.Background())

	if got := c.Snapshot().Stacks["web"]["app"].ReleaseNotes; got != "https://example.com/second" {
		t.Errorf("release notes = %q, want the last good check's link", got)
	}
	if calls != 2 || alerts != 1 {
		t.Errorf("hook calls = %d, alerts = %d; want 2 and 1", calls, alerts)
	}
}

func TestCheck_FreshTagsBesideAFailedDigestCarryReleaseNotes(t *testing.T) {
	const ref = "app:1.0.0@sha256:local"
	reg := &fakeRegistry{tags: map[string][]string{ref: {"1.0.0", "2.0.0"}}} // no digest: that question fails
	cfg := testConfig(map[string]map[string]string{"web": {"app": ref}}, reg, &fakeInspector{})
	cfg.ReleaseNotes = func(_ context.Context, _, tag string) string { return "https://example.com/" + tag }
	c := New(cfg)

	c.RunOnce(context.Background())

	snap := c.Snapshot()
	if _, failed := snap.Failed["web"]["app"]; !failed {
		t.Fatalf("failed = %v, want the digest question recorded", snap.Failed)
	}
	if got := snap.Stacks["web"]["app"].ReleaseNotes; got != "https://example.com/2.0.0" {
		t.Errorf("release notes = %q, want the link of 2.0.0", got)
	}
}
