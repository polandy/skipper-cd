package deploy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
)

// probeHealthURL runs the gate's optional HTTP probe (ADR-0022); no gate or no URL passes.
func (d *Deployer) probeHealthURL(ctx context.Context, hc *config.HealthCheck) error {
	if hc == nil || hc.URL == "" {
		return nil
	}
	return d.prober.waitHealthy(ctx, hc.URL, time.Duration(hc.TimeoutSeconds)*time.Second)
}

// resolveHealthCheck returns the effective deploy gate with its timeout resolved, leaving the stack's own field for ConfigHash.
// Explicit config wins (false suppresses); otherwise a compose healthcheck: infers a gate (ADR-0046), except with on_demand_containers (ADR-0049).
func resolveHealthCheck(stack config.Stack, cf *composeFile) *config.HealthCheck {
	if explicit := stack.DeployHealthCheck; explicit != nil {
		if explicit.IsDisabled() {
			return nil
		}
		resolved := *explicit
		resolved.TimeoutSeconds = readinessTimeoutSeconds(explicit.TimeoutSeconds, cf)
		return &resolved
	}
	if len(stack.OnDemandContainers) > 0 {
		return nil
	}
	if cf == nil || !cf.hasHealthcheck() {
		return nil
	}
	return &config.HealthCheck{TimeoutSeconds: readinessTimeoutSeconds(0, cf)}
}

// readinessTimeoutSeconds is the explicit timeout, else what the compose healthchecks need (ADR-0072), at least MinHealthCheckTimeoutSeconds.
func readinessTimeoutSeconds(explicit int, cf *composeFile) int {
	if explicit > 0 {
		return explicit
	}
	return max(budgetSeconds(cf), config.MinHealthCheckTimeoutSeconds)
}

// HTTPDoer is the HTTP client surface the probe needs, so tests inject a fake.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// defaultProbeInterval is the pause between two HTTP probe attempts.
const defaultProbeInterval = 2 * time.Second

// httpHealthProber GET-polls a URL until 2xx or a deadline, the gate's second stage after awaitReady (ADR-0022).
type httpHealthProber struct {
	doer     HTTPDoer
	interval time.Duration
}

// newHealthProber builds the prober, substituting defaults for zero values.
func newHealthProber(client HTTPDoer, interval time.Duration) *httpHealthProber {
	if client == nil {
		client = &http.Client{}
	}
	if interval <= 0 {
		interval = defaultProbeInterval
	}
	return &httpHealthProber{doer: client, interval: interval}
}

// waitHealthy polls url until 2xx or returns the last error at timeout; every attempt shares the deadline.
func (p *httpHealthProber) waitHealthy(ctx context.Context, url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		err := p.probeOnce(ctx, url)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("health probe %s did not pass within %s: %w", url, timeout, err)
		case <-time.After(p.interval):
		}
	}
}

// probeOnce performs a single GET and reports a non-2xx status as an error.
func (p *httpHealthProber) probeOnce(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := p.doer.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return nil
}
