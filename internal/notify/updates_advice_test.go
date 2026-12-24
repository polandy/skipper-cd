package notify

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/updatecheck"
)

const (
	majorLine   = "A database major: the data of 16 does not start under 17. It needs a dump and a restore."
	rebuildLine = "Same version, new image. A rebuild has no release notes."
	stepsURL    = testUIURL + "/#updates/db/postgres/needs"
)

func adviceTargets() []config.NotificationTarget {
	return []config.NotificationTarget{
		signalHealthTarget("host-a"),
		{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper"},
		{Format: config.NotifyFormatGeneric, URL: "https://target.example/u"},
	}
}

type renderedUpdate struct{ signal, ntfyBody, ntfyActions, generic string }

// renderUpdate delivers one alert to all three formats.
func renderUpdate(t *testing.T, uiURL string, advise UpdateAdvice, al updatecheck.Alert) renderedUpdate {
	t.Helper()
	doer := &fakeDoer{}
	a, err := NewUpdateAlerter(adviceTargets(), doer, 0, uiURL, advise)
	if err != nil {
		t.Fatal(err)
	}
	a.handle(context.Background(), al)
	if doer.count() != 3 {
		t.Fatalf("deliveries = %d, want 3", doer.count())
	}
	message := func(body string) string {
		var payload struct{ Message string }
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("payload not JSON: %v", err)
		}
		return payload.Message
	}
	return renderedUpdate{
		signal:      message(doer.bodies[0]),
		ntfyBody:    doer.bodies[1],
		ntfyActions: doer.reqs[1].Header.Get("Actions"),
		generic:     message(doer.bodies[2]),
	}
}

func TestUpdateAlerter_SaysLevelAndRuleAndLinksTheSteps(t *testing.T) {
	var asked []string
	advise := func(stack, service, image, running, target string) (string, string) {
		asked = []string{stack, service, image, running, target}
		return "major", majorLine
	}
	got := renderUpdate(t, testUIURL, advise, updatecheck.Alert{
		Stack: "db", Service: "postgres", Image: "postgres:16@sha256:a", Running: "16", Latest: "17",
	})

	want := renderedUpdate{
		signal:      "[host-a] ⬆️ image update: db/postgres 17 available (running 16)\nmajor. " + majorLine + "\n" + stepsURL,
		ntfyBody:    "16 → 17\nmajor. " + majorLine,
		ntfyActions: "view, Steps, " + stepsURL + ", clear=false",
		generic:     "⬆️ image update: db/postgres 17 available (running 16)\nmajor. " + majorLine + "\n" + stepsURL,
	}
	if got != want {
		t.Errorf("rendered = %#v\nwant %#v", got, want)
	}
	if want := []string{"db", "postgres", "postgres:16@sha256:a", "16", "17"}; !slices.Equal(asked, want) {
		t.Errorf("advise asked with %q, want %q", asked, want)
	}
}

func TestUpdateAlerter_SaysOnlyTheLevelWithoutARule(t *testing.T) {
	advise := func(string, string, string, string, string) (string, string) { return "patch", "" }
	got := renderUpdate(t, "", advise, updatecheck.Alert{Stack: "db", Service: "postgres", Running: "1.0.0", Latest: "1.0.1"})

	want := renderedUpdate{
		signal:   "[host-a] ⬆️ image update: db/postgres 1.0.1 available (running 1.0.0)\npatch.",
		ntfyBody: "1.0.0 → 1.0.1\npatch.",
		generic:  "⬆️ image update: db/postgres 1.0.1 available (running 1.0.0)\npatch.",
	}
	if got != want {
		t.Errorf("rendered = %#v\nwant %#v", got, want)
	}
}

func TestUpdateAlerter_RebuildSaysTheRuleLineWithoutALevelWord(t *testing.T) {
	var target string
	advise := func(_, _, _, _, to string) (string, string) {
		target = to
		return "digest", rebuildLine
	}
	got := renderUpdate(t, "", advise, updatecheck.Alert{Stack: "db", Service: "postgres", Running: "16", Rebuilt: true})

	want := renderedUpdate{
		signal:   "[host-a] ⬆️ image update: db/postgres tag 16 was rebuilt upstream\n" + rebuildLine,
		ntfyBody: "tag 16 was rebuilt upstream\n" + rebuildLine,
		generic:  "⬆️ image update: db/postgres tag 16 was rebuilt upstream\n" + rebuildLine,
	}
	if got != want {
		t.Errorf("rendered = %#v\nwant %#v", got, want)
	}
	if target != "16" {
		t.Errorf("target = %q, want the running tag", target)
	}
}

func TestUpdateAlerter_WithoutAdviceSaysOnlyThatTheUpdateExists(t *testing.T) {
	got := renderUpdate(t, "", nil, updatecheck.Alert{Stack: "db", Service: "postgres", Running: "16", Latest: "17"})

	want := renderedUpdate{
		signal:   "[host-a] ⬆️ image update: db/postgres 17 available (running 16)",
		ntfyBody: "16 → 17",
		generic:  "⬆️ image update: db/postgres 17 available (running 16)",
	}
	if got != want {
		t.Errorf("rendered = %#v\nwant %#v", got, want)
	}
}

func TestNeedsLink(t *testing.T) {
	for _, tc := range []struct {
		name, base, stack, service, want string
	}{
		{"empty base", "", "db", "postgres", ""},
		{"plain", testUIURL, "db", "postgres", stepsURL},
		{"base with a path", "https://host/skipper", "db", "pg", "https://host/skipper/#updates/db/pg/needs"},
		{"escaped parts", testUIURL, "my app", "a,b;c/d", testUIURL + "/#updates/my%20app/a%2Cb%3Bc%2Fd/needs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := needsLink(tc.base, tc.stack, tc.service); got != tc.want {
				t.Errorf("needsLink = %q, want %q", got, tc.want)
			}
		})
	}
}
