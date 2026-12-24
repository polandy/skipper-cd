package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/metrics"
)

func imageItem(service string) deviation.Item {
	return deviation.Item{Service: service, Kind: deviation.KindImage, Deployed: "nginx:1", Running: "nginx:2"}
}

func imageItems(n int) []deviation.Item {
	items := make([]deviation.Item, n)
	for i := range items {
		items[i] = imageItem("s" + string(rune('1'+i)))
	}
	return items
}

func imageLine(service string) string {
	return `"` + service + `" runs nginx:2, skipper deployed nginx:1.` + "\n"
}

func TestRenderDeviationMessage(t *testing.T) {
	five := imageLine("s1") + imageLine("s2") + imageLine("s3") + imageLine("s4") + imageLine("s5")
	for name, tc := range map[string]struct {
		prefix      string
		alert       DeviationAlert
		title, body string
	}{
		"one item": {
			alert: DeviationAlert{Stack: "web", Items: []deviation.Item{imageItem("app")}},
			title: "web: changed on the host",
			body:  imageLine("app") + "Nothing was corrected.",
		},
		"five items": {
			alert: DeviationAlert{Stack: "web", Items: imageItems(5)},
			title: "web: changed on the host",
			body:  five + "Nothing was corrected.",
		},
		"six items": {
			alert: DeviationAlert{Stack: "web", Items: imageItems(6)},
			title: "web: changed on the host",
			body:  five + "and 1 more.\nNothing was corrected.",
		},
		"cleared": {
			alert: DeviationAlert{Stack: "web", Cleared: true},
			title: "web: runs as deployed again",
			body:  "The running containers match what skipper deployed. skipper corrected nothing.",
		},
		"prefix": {
			prefix: "host-a",
			alert:  DeviationAlert{Stack: "web", Cleared: true},
			title:  "[host-a] web: runs as deployed again",
			body:   "The running containers match what skipper deployed. skipper corrected nothing.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			title, body := renderDeviationMessage(tc.prefix, tc.alert)
			if title != tc.title || body != tc.body {
				t.Errorf("got %q / %q, want %q / %q", title, body, tc.title, tc.body)
			}
		})
	}
}

func TestRenderDeviationMessage_MasksURLCredentials(t *testing.T) {
	_, body := renderDeviationMessage("", DeviationAlert{Stack: "web", Items: []deviation.Item{{
		Service: "app", Kind: deviation.KindExtra, Running: "https://user:pw@registry.example/app:1",
	}}})

	if !strings.Contains(body, "registry.example/app:1") || strings.Contains(body, "pw") {
		t.Errorf("body = %q, want the image without its password", body)
	}
}

func mustNewDeviationAlerter(t *testing.T, targets []config.NotificationTarget, doer Doer, uiURL string) *DeviationAlerter {
	t.Helper()
	a, err := NewDeviationAlerter(targets, doer, 0, uiURL)
	if err != nil {
		t.Fatalf("NewDeviationAlerter: %v", err)
	}
	return a
}

func TestDeviationAlerter_OneRequestPerTarget(t *testing.T) {
	raised := DeviationAlert{Stack: "web", Items: []deviation.Item{imageItem("app")}}
	cleared := DeviationAlert{Stack: "web", Cleared: true}
	text := imageLine("app") + "Nothing was corrected."
	allClear := "The running containers match what skipper deployed. skipper corrected nothing."
	signal := signalHealthTarget("host-a")
	ntfy := config.NotificationTarget{Format: config.NotifyFormatNtfy, URL: "http://ntfy.example/skipper", Prefix: "host-a"}
	generic := config.NotificationTarget{Format: config.NotifyFormatGeneric, URL: "http://hook.example/x", Prefix: "host-a"}
	signalBody := func(message string) map[string]any {
		return map[string]any{"message": message, "number": "+4100000000", "recipients": []any{"+4111111111"}}
	}
	const uiURL, link = "http://ui.example", "http://ui.example/#stacks/web"
	const open = "view, Open in skipper, " + link + ", clear=false"

	for name, tc := range map[string]struct {
		target  config.NotificationTarget
		alert   DeviationAlert
		uiURL   string
		url     string
		json    map[string]any    // signal and generic
		body    string            // ntfy
		headers map[string]string // ntfy
	}{
		"signal": {
			target: signal, alert: raised, url: "http://signal.example:8020/v2/send",
			json: signalBody("[host-a] web: changed on the host\n" + text),
		},
		"signal with a link": {
			target: signal, alert: cleared, uiURL: uiURL, url: "http://signal.example:8020/v2/send",
			json: signalBody("[host-a] web: runs as deployed again\n" + allClear + "\n" + link),
		},
		"generic has no link": {
			target: generic, alert: raised, uiURL: uiURL, url: "http://hook.example/x",
			json: map[string]any{"type": "deviation", "stack": "web", "cleared": false, "message": "web: changed on the host\n" + text},
		},
		"generic cleared": {
			target: generic, alert: cleared, url: "http://hook.example/x",
			json: map[string]any{"type": "deviation", "stack": "web", "cleared": true, "message": "web: runs as deployed again\n" + allClear},
		},
		"ntfy": {
			target: ntfy, alert: raised, uiURL: uiURL, url: "http://ntfy.example/skipper", body: text,
			headers: map[string]string{"Title": "[host-a] web: changed on the host", "Tags": "warning", "Priority": "high", "Actions": open},
		},
		"ntfy cleared without a link": {
			target: ntfy, alert: cleared, url: "http://ntfy.example/skipper", body: allClear,
			headers: map[string]string{"Title": "[host-a] web: runs as deployed again", "Tags": "white_check_mark", "Priority": "low", "Actions": ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			doer := &fakeDoer{}
			a := mustNewDeviationAlerter(t, []config.NotificationTarget{tc.target}, doer, tc.uiURL)

			a.handle(context.Background(), tc.alert)

			if doer.count() != 1 {
				t.Fatalf("deliveries = %d, want 1", doer.count())
			}
			req := doer.reqs[0]
			if req.Method != http.MethodPost || req.URL.String() != tc.url {
				t.Errorf("request = %s %s, want POST %s", req.Method, req.URL, tc.url)
			}
			if tc.json != nil {
				var got map[string]any
				if err := json.Unmarshal([]byte(doer.bodies[0]), &got); err != nil || !reflect.DeepEqual(got, tc.json) {
					t.Errorf("body = %s (%v), want %#v", doer.bodies[0], err, tc.json)
				}
				return
			}
			if doer.bodies[0] != tc.body {
				t.Errorf("body = %q, want %q", doer.bodies[0], tc.body)
			}
			for header, want := range tc.headers {
				if got := req.Header.Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
		})
	}
}

func TestDeviationAlerter_RunDeliversToEveryTargetAndCounts(t *testing.T) {
	doer := &fakeDoer{}
	only := signalHealthTarget("")
	only.On = []string{config.NotifyOnFailed} // on: filters deploy statuses only
	a := mustNewDeviationAlerter(t, []config.NotificationTarget{
		only, {Format: config.NotifyFormatGeneric, URL: "http://hook.example/x"},
	}, doer, "")
	sent := metrics.HealthAlertsSent.WithLabelValues(config.NotifyFormatGeneric, sendResultOK)
	before := counterValue(t, sent)

	a.Fire(DeviationAlert{Stack: "web", Cleared: true})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.Run(ctx)

	if doer.count() != 2 {
		t.Errorf("deliveries = %d, want one per target", doer.count())
	}
	if got := counterValue(t, sent) - before; got != 1 {
		t.Errorf("sent counter grew by %v, want 1", got)
	}
}

func TestDeviationAlerter_NoTargetsIsANoOp(t *testing.T) {
	doer := &fakeDoer{}
	a := mustNewDeviationAlerter(t, nil, doer, "")

	a.Fire(DeviationAlert{Stack: "web", Cleared: true})

	if a.Enabled() || len(a.items) != 0 {
		t.Errorf("enabled = %v, queued = %d; want neither", a.Enabled(), len(a.items))
	}
}

func TestDeviationAlerter_AFullBufferDropsWithItsOwnMessage(t *testing.T) {
	logs := &bytes.Buffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	a := mustNewDeviationAlerter(t, []config.NotificationTarget{signalHealthTarget("")}, &fakeDoer{}, "")

	for range notifyBufferSize + 1 {
		a.Fire(DeviationAlert{Stack: "web", Cleared: true})
	}

	if len(a.items) != notifyBufferSize || !strings.Contains(logs.String(), `msg="deviation notification dropped: buffer full" stack=web`) {
		t.Errorf("queued = %d, logs = %s", len(a.items), logs)
	}
}

func TestNewDeviationAlerter_RejectsAnUnknownFormat(t *testing.T) {
	_, err := NewDeviationAlerter([]config.NotificationTarget{{Format: "pager"}}, nil, 0, "")

	if want := `notifications[0]: unknown format "pager"`; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %s", err, want)
	}
}
