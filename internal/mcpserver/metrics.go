package mcpserver

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// skipperMetricPrefix keeps skipper's own families; the Go runtime and process families are left out.
const skipperMetricPrefix = "skipper_"

// metricRunStarted is the gauge that is non-zero while a deploy run is in progress.
const metricRunStarted = "skipper_run_started_timestamp_seconds"

// labelStack is the label skipper's per-stack metrics carry.
const labelStack = "stack"

var metricsTool = mcp.Tool{
	Name: "skipper_metrics",
	Description: "skipper's own Prometheus metrics: standing conditions (skipper_stack_held, skipper_stack_config_error, " +
		"skipper_project_dir_sync_error), error and rollback counters, and whether a deploy run is in progress. " +
		"Filter by stack or by a part of the metric name.",
}

type metricsIn struct {
	Stack string `json:"stack,omitempty" jsonschema:"only samples labeled with this stack"`
	Name  string `json:"name,omitempty" jsonschema:"only metrics whose name contains this text, e.g. held or rollback"`
}

type metricsOut struct {
	page
	RunInProgress bool           `json:"run_in_progress"`
	RunStartedAt  *time.Time     `json:"run_started_at,omitempty"`
	Metrics       []metricFamily `json:"metrics"`
}

type metricFamily struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Help    string         `json:"help,omitempty"`
	Samples []metricSample `json:"samples"`
}

// metricSample is one series; a histogram or summary reports its sum as Value and its observations as Count.
type metricSample struct {
	Labels map[string]string `json:"labels,omitempty"`
	Value  float64           `json:"value"`
	Count  uint64            `json:"count,omitempty"`
}

func (o *metricsOut) shrink() bool { return halve(&o.Metrics) }

func (t *tools) metrics(ctx context.Context, in metricsIn) (*metricsOut, string, error) {
	body, err := t.opts.Metrics.read(ctx, pathMetrics, "text/plain")
	if err != nil {
		return nil, "", err
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("GET %s: parsing the metrics: %w", pathMetrics, err)
	}
	out := &metricsOut{Metrics: []metricFamily{}}
	if mf, ok := families[metricRunStarted]; ok && len(mf.GetMetric()) == 1 {
		if v := mf.GetMetric()[0].GetGauge().GetValue(); v > 0 {
			at := time.Unix(int64(v), 0).UTC()
			out.RunInProgress, out.RunStartedAt = true, &at
		}
	}
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for n := range families {
			if !yield(n) {
				return
			}
		}
	}) {
		if !strings.HasPrefix(name, skipperMetricPrefix) || !strings.Contains(name, in.Name) {
			continue
		}
		if f, ok := familyOf(families[name], in.Stack); ok {
			out.Metrics = append(out.Metrics, f)
		}
	}
	summary := fmt.Sprintf("%d skipper metrics", len(out.Metrics))
	if out.RunInProgress {
		summary += ", a deploy run in progress since " + out.RunStartedAt.Format(time.RFC3339)
	}
	return out, summary + ".", nil
}

// familyOf converts mf, keeping only the samples of stack when it is set; false when none are left.
func familyOf(mf *dto.MetricFamily, stack string) (metricFamily, bool) {
	f := metricFamily{Name: ident(mf.GetName()), Type: strings.ToLower(mf.GetType().String()), Help: clean(mf.GetHelp())}
	for _, m := range mf.GetMetric() {
		s := metricSample{}
		for _, l := range m.GetLabel() {
			if s.Labels == nil {
				s.Labels = map[string]string{}
			}
			s.Labels[ident(l.GetName())] = ident(l.GetValue())
		}
		if stack != "" && s.Labels[labelStack] != ident(stack) {
			continue
		}
		s.Value, s.Count = sampleValue(m)
		f.Samples = append(f.Samples, s)
	}
	return f, len(f.Samples) > 0
}

func sampleValue(m *dto.Metric) (float64, uint64) {
	switch {
	case m.Counter != nil:
		return m.GetCounter().GetValue(), 0
	case m.Gauge != nil:
		return m.GetGauge().GetValue(), 0
	case m.Histogram != nil:
		return m.GetHistogram().GetSampleSum(), m.GetHistogram().GetSampleCount()
	case m.Summary != nil:
		return m.GetSummary().GetSampleSum(), m.GetSummary().GetSampleCount()
	}
	return m.GetUntyped().GetValue(), 0
}
