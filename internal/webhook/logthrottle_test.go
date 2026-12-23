package webhook

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/safego"
	dto "github.com/prometheus/client_model/go"
)

type noTrigger struct{}

func (noTrigger) SyncAndDeployAll(context.Context, *config.Config) {}

func signatureRejections(t *testing.T) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.WebhooksRejected.WithLabelValues(rejectReasonSignature).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

func TestHandler_BadSignatureBurstLogsAtMostTheLimit(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	clock := time.Unix(1000, 0)
	h := newHandler(context.Background(), &config.Config{WebhookSecret: "s"}, noTrigger{},
		newLogThrottle(func() time.Time { return clock }, 3, time.Minute), safego.Go)

	before := signatureRejections(t)
	const burst = 20
	for range burst {
		req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader("{}"))
		req.Header.Set("X-Hub-Signature-256", "sha256=00")
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("got %d, want 401", rec.Code)
		}
	}
	if got := signatureRejections(t) - before; got != burst {
		t.Errorf("counter rose by %v, want %d", got, burst)
	}
	if got := strings.Count(buf.String(), "invalid signature"); got != 3 {
		t.Errorf("logged %d lines, want 3", got)
	}

	clock = clock.Add(2 * time.Minute)
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader("{}"))
	req.Header.Set("X-Hub-Signature-256", "sha256=00")
	h(httptest.NewRecorder(), req)
	if !strings.Contains(buf.String(), "suppressed_previous_window=17") {
		t.Errorf("next window should report 17 suppressed, log: %s", buf.String())
	}
}
