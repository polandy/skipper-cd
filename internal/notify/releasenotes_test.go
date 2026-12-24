package notify

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

func TestLabelReleaseURL(t *testing.T) {
	for _, tc := range []struct{ name, source, tag, want string }{
		{"github", "https://github.com/acme/api", "v1.5", "https://github.com/acme/api/releases/tag/v1.5"},
		{".git suffix", "https://GitHub.com/acme/api.git", "v1.5", "https://github.com/acme/api/releases/tag/v1.5"},
		{"trailing slash", "https://github.com/acme/api/", "v1.5", "https://github.com/acme/api/releases/tag/v1.5"},
		{"codeberg", "https://codeberg.org/acme/api", "1.5", "https://codeberg.org/acme/api/releases/tag/1.5"},
		{"gitlab", "https://gitlab.com/acme/api", "1.5", "https://gitlab.com/acme/api/-/releases/1.5"},
		{"no label", "", "v1.5", ""},
		{"not a URL", "acme/api", "v1.5", ""},
		{"unknown host", "https://git.example.com/acme/api", "v1.5", ""},
		{"lookalike host", "https://github.com.example.com/acme/api", "v1.5", ""},
		{"plain http", "http://github.com/acme/api", "v1.5", ""},
		{"credentials", "https://user:pw@github.com/acme/api", "v1.5", ""},
		{"port", "https://github.com:8443/acme/api", "v1.5", ""},
		{"query", "https://github.com/acme/api?x=1", "v1.5", ""},
		{"a path below the repo", "https://github.com/acme/api/tree/main", "v1.5", ""},
		{"a name starting with a dot", "https://github.com/acme/.name", "v1.5", ""},
		{"doubled trailing slash", "https://github.com/acme/api//", "v1.5", ""},
		{"owner only", "https://github.com/acme", "v1.5", ""},
		{"dot segments", "https://github.com/acme/..", "v1.5", ""},
		{"a comma would split the ntfy header", "https://github.com/acme/api,x", "v1.5", ""},
		{"no tag", "https://github.com/acme/api", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := labelReleaseURL(tc.source, tc.tag); got != tc.want {
				t.Errorf("labelReleaseURL(%q, %q) = %q, want %q", tc.source, tc.tag, got, tc.want)
			}
		})
	}
}

type recordingOutputter struct {
	argv      [][]string
	deadlines []time.Time // zero: the call had no deadline
	out       string
	err       error
}

func (o *recordingOutputter) Output(ctx context.Context, _ string, name string, args ...string) ([]byte, error) {
	o.argv = append(o.argv, append([]string{name}, args...))
	deadline, _ := ctx.Deadline()
	o.deadlines = append(o.deadlines, deadline)
	return []byte(o.out), o.err
}

func TestDockerImageSource_LimitsTheLookupToThreeSeconds(t *testing.T) {
	out := &recordingOutputter{}

	if _, err := DockerImageSource(out)(context.Background(), "app:1.5"); err != nil {
		t.Fatal(err)
	}

	if len(out.deadlines) != 1 || out.deadlines[0].IsZero() || time.Until(out.deadlines[0]) > 3*time.Second {
		t.Errorf("deadlines = %v, want one at most 3s ahead", out.deadlines)
	}
}

func TestNotifier_ReleaseNotesComeFromTheImageLabel(t *testing.T) {
	const label = "https://github.com/acme/api"
	bump := func(oldRef, newRef string) []events.ServiceImageChange {
		return []events.ServiceImageChange{{Service: "app", Old: oldRef, New: newRef}}
	}
	const labelled = "view, Release notes, https://github.com/acme/api/releases/tag/1.5, clear=false"
	const ghcr = "view, Release notes, https://github.com/acme/img/releases/tag/1.5, clear=false"
	for _, tc := range []struct {
		name    string
		changes []events.ServiceImageChange
		out     recordingOutputter
		inspect string // the inspected reference, "" for no lookup
		want    string
	}{
		{"label on a floating tag", bump("acme/img:1.4@aaaaaaaaaaaa", "acme/img:1.5@bbbbbbbbbbbb"), recordingOutputter{out: label + "\n"}, "bbbbbbbbbbbb", labelled},
		{"label on a pinned digest", bump("acme/img:1.4@sha256:aa", "acme/img:1.5@sha256:bb"), recordingOutputter{out: label}, "acme/img@sha256:bb", labelled},
		{"label wins over the ghcr rule", bump("ghcr.io/acme/img:1.4", "ghcr.io/acme/img:1.5"), recordingOutputter{out: label}, "ghcr.io/acme/img:1.5", labelled},
		{"no label keeps the ghcr rule", bump("ghcr.io/acme/img:1.4", "ghcr.io/acme/img:1.5"), recordingOutputter{out: "\n"}, "ghcr.io/acme/img:1.5", ghcr},
		{"docker failing keeps the ghcr rule", bump("ghcr.io/acme/img:1.4", "ghcr.io/acme/img:1.5"), recordingOutputter{out: label, err: errors.New("no such image")}, "ghcr.io/acme/img:1.5", ghcr},
		{"no label elsewhere", bump("acme/img:1.4", "acme/img:1.5"), recordingOutputter{}, "acme/img:1.5", ""},
		{"a rebuild has no release", bump("acme/img:1.5@aa", "acme/img:1.5@bb"), recordingOutputter{out: label}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doer := &fakeDoer{}
			n := mustNew(t, []config.NotificationTarget{{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper", On: []string{config.NotifyOnSuccess}, Digest: config.NotifyDigestOff}}, doer)
			n.UseImageSource(DockerImageSource(&tc.out))

			n.handle(context.Background(), events.DeployEvent{Stack: "api", Status: events.StatusSuccess, ImageChanges: tc.changes})

			if doer.count() != 1 {
				t.Fatalf("deliveries = %d, want 1", doer.count())
			}
			if got := doer.reqs[0].Header.Get("Actions"); got != tc.want {
				t.Errorf("Actions = %q, want %q", got, tc.want)
			}
			var want [][]string
			if tc.inspect != "" {
				want = [][]string{{"docker", "image", "inspect", "--format", `{{index .Config.Labels "org.opencontainers.image.source"}}`, tc.inspect}}
			}
			if !slices.EqualFunc(tc.out.argv, want, slices.Equal) {
				t.Errorf("docker calls = %q, want %q", tc.out.argv, want)
			}
		})
	}
}

func TestReleaseNotesURL(t *testing.T) {
	label := func(url string, err error) ImageSource {
		return func(context.Context, string) (string, error) { return url, err }
	}
	for _, tc := range []struct {
		name     string
		src      ImageSource
		ref, tag string
		want     string
	}{
		{"github label", label("https://github.com/acme/api", nil), "registry.example/app:1.4.2", "1.5.0", "https://github.com/acme/api/releases/tag/1.5.0"},
		{"codeberg label", label("https://codeberg.org/acme/api", nil), "app:1.4.2", "1.5.0", "https://codeberg.org/acme/api/releases/tag/1.5.0"},
		{"shared suffix", label("https://github.com/acme/api", nil), "app:1.4.2-alpine", "1.5.0-alpine", "https://github.com/acme/api/releases/tag/1.5.0"},
		{"no label on ghcr.io", label("", nil), "ghcr.io/acme/img:1.4", "1.5", "https://github.com/acme/img/releases/tag/1.5"},
		{"lookup error on ghcr.io", label("", errors.New("no such image")), "ghcr.io/acme/img:1.4", "1.5", "https://github.com/acme/img/releases/tag/1.5"},
		{"no source on ghcr.io", nil, "ghcr.io/acme/img:1.4", "1.5", "https://github.com/acme/img/releases/tag/1.5"},
		{"no label elsewhere", label("", nil), "registry.example/app:1.4.2", "1.5.0", ""},
		{"odd tag", label("https://github.com/acme/api", nil), "ghcr.io/acme/img:1.4", "1.5,x", ""},
		{"empty tag on ghcr.io", nil, "ghcr.io/acme/img:1.4", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReleaseNotesURL(context.Background(), tc.src, tc.ref, tc.tag); got != tc.want {
				t.Errorf("ReleaseNotesURL(%q, %q) = %q, want %q", tc.ref, tc.tag, got, tc.want)
			}
		})
	}
}
