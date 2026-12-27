package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// errStillStarting marks a readiness wait that ran out undecided; it never rolls back (ADR-0072).
var errStillStarting = errors.New("still starting")

// notRolledBackNote follows the cause in a still-starting deploy error; IsStillStarting reads it back.
const notRolledBackNote = "; not rolled back — retry once it is healthy"

// Compose `ps` states and health values the readiness wait decides on.
const (
	containerStateRunning = "running"
	containerStateExited  = "exited"
	containerStateDead    = "dead"
	containerRestarting   = "restarting"
	containerHealthy      = "healthy"
	containerUnhealthy    = "unhealthy"
)

// awaitReady polls `docker compose ps` until the gated services are ready; errStillStarting when undecided at timeout, any other error is a decided failure.
func (d *Deployer) awaitReady(ctx context.Context, run stackRun, services ...string) error {
	hc := run.stack.DeployHealthCheck
	if hc == nil {
		return nil
	}
	if d.outputter == nil {
		return fmt.Errorf("no command outputter configured (cannot read container state)")
	}
	timeout := time.Duration(hc.TimeoutSeconds) * time.Second
	deadline := d.now().Add(timeout)
	interval := d.rolloutPollInterval
	if interval <= 0 {
		interval = defaultRolloutPollInterval
	}
	args := append([]string{"ps", "--all", "--format", "json", "--"}, services...)

	var pending string
	for {
		lines, err := composeJSONRead[containerLine](ctx, d, run, args...)
		if err != nil {
			pending = err.Error()
		} else {
			lines = slices.DeleteFunc(lines, containerLine.isOneOff)
			waiting, failure := readinessOf(lines)
			if failure != nil {
				return failure
			}
			if waiting == "" {
				waiting = d.missingHealth(ctx, lines)
			}
			if waiting == "" {
				return nil
			}
			pending = waiting
		}
		if !d.now().Before(deadline) {
			return fmt.Errorf("%w after %s (%s)", errStillStarting, timeout, pending)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// readinessOf decides one ps snapshot; exit 0 is a finished one-shot, a restart after non-zero exit is crash-looping.
func readinessOf(lines []containerLine) (waiting string, failure error) {
	for _, c := range lines {
		name := c.Name
		if name == "" {
			name = c.Service
		}
		state := strings.ToLower(c.State)
		switch {
		case strings.EqualFold(c.Health, containerUnhealthy):
			return "", fmt.Errorf("container %s is unhealthy", name)
		case state == containerStateExited || state == containerStateDead:
			if c.ExitCode != 0 {
				return "", fmt.Errorf("container %s exited with code %d", name, c.ExitCode)
			}
		case state == containerRestarting && c.ExitCode != 0:
			return "", fmt.Errorf("container %s is restarting after exit code %d", name, c.ExitCode)
		case state != containerStateRunning || (c.Health != "" && !strings.EqualFold(c.Health, containerHealthy)):
			if waiting == "" {
				waiting = fmt.Sprintf("container %s is %s", name, strings.ToLower(firstNonEmpty(c.Health, c.State)))
			}
		}
	}
	return waiting, nil
}

// healthcheckFormat prints one line of JSON per inspected container, "null" without a healthcheck.
const healthcheckFormat = "{{json .Config.Healthcheck}}"

// missingHealth names a running container that has a healthcheck but no health value, which compose reports for a moment of every restart; "" when there is none.
func (d *Deployer) missingHealth(ctx context.Context, lines []containerLine) string {
	var ids []string
	for _, c := range lines {
		if c.ID != "" && c.Health == "" && strings.EqualFold(c.State, containerStateRunning) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	out, err := d.outputter.Output(ctx, "", "docker", append([]string{"inspect", "--format", healthcheckFormat, "--"}, ids...)...)
	if err != nil {
		return fmt.Sprintf("read container healthchecks: %v", err)
	}
	checks, err := parseComposeJSON[*struct {
		Test []string `json:"Test"`
	}](out)
	if err != nil {
		return fmt.Sprintf("read container healthchecks: %v", err)
	}
	if len(checks) != len(ids) {
		return fmt.Sprintf("read container healthchecks: got %d of %d", len(checks), len(ids))
	}
	for i, hc := range checks {
		if hc != nil && len(hc.Test) > 0 && hc.Test[0] != "NONE" {
			return fmt.Sprintf("container %s reports no health yet", containerName(lines, ids[i]))
		}
	}
	return ""
}

// containerName returns the name of the container with the given ID.
func containerName(lines []containerLine, id string) string {
	for _, c := range lines {
		if c.ID == id {
			return firstNonEmpty(c.Name, c.Service)
		}
	}
	return id
}

// stillStartingError makes an undecided wait the deploy's failure: held, never rolled back, with how to release it and the likely timeout shortfall.
func stillStartingError(run stackRun, err error, shortfall string) error {
	slog.Error("deploy health check ran out while the new version is still starting; not rolling back", "stack", run.stack.Name, "err", err)
	if shortfall != "" {
		shortfall = "; " + shortfall
	}
	return fmt.Errorf("health check: %w"+notRolledBackNote+": POST /api/stacks/%s/retry%s%w", err, run.stack.Name, shortfall, errLeftRunningMark)
}

// IsStillStarting reports whether a deploy event error is a still-starting hold that was not rolled back.
func IsStillStarting(msg string) bool {
	return strings.Contains(msg, notRolledBackNote)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
