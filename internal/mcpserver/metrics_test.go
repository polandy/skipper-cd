package mcpserver

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// metricsText is a /metrics answer with a run in progress, one held stack and runtime families skipper_metrics drops.
const metricsText = `# HELP skipper_stack_held Stacks whose change is held after its new version failed (1 = held).
# TYPE skipper_stack_held gauge
skipper_stack_held{stack="nextcloud"} 1
skipper_stack_held{stack="gitea"} 0
# HELP skipper_deploy_errors_total Total number of deploy errors per stack.
# TYPE skipper_deploy_errors_total counter
skipper_deploy_errors_total{stack="nextcloud"} 3
skipper_deploy_errors_total{stack="traefik"} 1
# HELP skipper_run_started_timestamp_seconds Unix timestamp the deploy run in progress started; 0 when no run is in progress.
# TYPE skipper_run_started_timestamp_seconds gauge
skipper_run_started_timestamp_seconds 1.7639e+09
# HELP skipper_nixos_evaluation_seconds Duration of the last successful evaluation.
# TYPE skipper_nixos_evaluation_seconds histogram
skipper_nixos_evaluation_seconds_bucket{le="+Inf"} 2
skipper_nixos_evaluation_seconds_sum 7.5
skipper_nixos_evaluation_seconds_count 2
# HELP go_goroutines Number of goroutines that currently exist.
# TYPE go_goroutines gauge
go_goroutines 12
`

// withMetrics serves body as /metrics and points the server's metrics client at it.
func withMetrics(t *testing.T, body string) func(*Options) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != pathMetrics {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := NewMetricsClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return func(o *Options) { o.Metrics = c }
}

func TestMetrics_ListsSkipperFamiliesAndTheRunInProgress(t *testing.T) {
	h := connect(t, scenario(), withMetrics(t, metricsText))
	var out metricsOut
	res := h.ok(t, "skipper_metrics", nil, &out)

	if !out.RunInProgress || out.RunStartedAt == nil || !out.RunStartedAt.Equal(time.Unix(1763900000, 0)) {
		t.Errorf("run = %v %v", out.RunInProgress, out.RunStartedAt)
	}
	var names []string
	for _, m := range out.Metrics {
		names = append(names, m.Name)
	}
	want := []string{"skipper_deploy_errors_total", "skipper_nixos_evaluation_seconds", "skipper_run_started_timestamp_seconds", "skipper_stack_held"}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	hist := out.Metrics[1]
	if hist.Type != "histogram" || len(hist.Samples) != 1 || hist.Samples[0].Count != 2 || hist.Samples[0].Value != 7.5 {
		t.Errorf("histogram = %+v", hist)
	}
	if !strings.Contains(text(res), "deploy run in progress since") {
		t.Errorf("summary = %q", text(res))
	}
}

func TestMetrics_StackFilterKeepsOnlyThatStacksSamples(t *testing.T) {
	h := connect(t, scenario(), withMetrics(t, metricsText))
	var out metricsOut
	h.ok(t, "skipper_metrics", map[string]any{"stack": "nextcloud"}, &out)
	got := map[string]float64{}
	for _, m := range out.Metrics {
		for _, s := range m.Samples {
			if s.Labels["stack"] != "nextcloud" {
				t.Errorf("%s: sample of another stack %+v", m.Name, s)
			}
			got[m.Name] = s.Value
		}
	}
	if got["skipper_stack_held"] != 1 || got["skipper_deploy_errors_total"] != 3 || len(got) != 2 {
		t.Errorf("samples = %v", got)
	}
}

func TestMetrics_NameFilterKeepsMatchingFamilies(t *testing.T) {
	h := connect(t, scenario(), withMetrics(t, metricsText))
	var out metricsOut
	h.ok(t, "skipper_metrics", map[string]any{"name": "held"}, &out)
	if len(out.Metrics) != 1 || out.Metrics[0].Name != "skipper_stack_held" {
		t.Errorf("metrics = %+v", out.Metrics)
	}
}

func TestMetrics_NoRunInProgressAtZero(t *testing.T) {
	body := strings.Replace(metricsText, "skipper_run_started_timestamp_seconds 1.7639e+09", "skipper_run_started_timestamp_seconds 0", 1)
	h := connect(t, scenario(), withMetrics(t, body))
	var out metricsOut
	res := h.ok(t, "skipper_metrics", nil, &out)
	if out.RunInProgress || out.RunStartedAt != nil || strings.Contains(text(res), "deploy run in progress since") {
		t.Errorf("run = %v %v, summary %q", out.RunInProgress, out.RunStartedAt, text(res))
	}
}

func TestMetrics_UnparsableAnswerIsAnError(t *testing.T) {
	h := connect(t, scenario(), withMetrics(t, "not a metric line {\n"))
	res := h.call(t, "skipper_metrics", nil)
	if !res.IsError || !strings.Contains(text(res), "parsing") {
		t.Errorf("got %q", text(res))
	}
}

func TestMetrics_ToolOnlyWithAMetricsURL(t *testing.T) {
	h := connect(t, scenario(), nil)
	res, err := h.session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "skipper_metrics" {
			t.Fatal("skipper_metrics is listed without --metrics")
		}
	}
	if len(res.Tools) == 0 {
		t.Fatal("no tools listed at all")
	}
}

func TestNewMetricsClient_RefusesAPath(t *testing.T) {
	if _, err := NewMetricsClient("http://127.0.0.1:9120/metrics"); err == nil || !strings.Contains(err.Error(), "--metrics") {
		t.Errorf("err = %v", err)
	}
}
