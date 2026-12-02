// Timeouts below the healthcheck budget end a slow start as "still starting" and hold the change (ADR-0072); skipper warns once per finding.

package deploy

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
)

// The timeout keys a shortfall can name; ParseShortfalls reads back no other key.
const (
	healthCheckTimeoutKey   = "deploy_health_check.timeout_seconds"
	rolloutHealthTimeoutKey = "rollout.health_timeout_seconds"
)

// budgetSeconds is the healthchecks' readiness budget, rounded up; 0 without one.
func budgetSeconds(cf *composeFile) int {
	if cf == nil {
		return 0
	}
	return int((cf.ReadinessBudget() + time.Second - 1) / time.Second)
}

// shortfall renders a timeout key below the budget, or "".
func shortfall(key string, seconds, budget int, consequence string) string {
	if seconds <= 0 || seconds >= budget {
		return ""
	}
	return fmt.Sprintf("%s: %d is below the compose healthcheck budget of %ds (start_period + (retries+1)×interval + timeout of the slowest service), so %s — remove the key to wait the budget, or set it to at least %d",
		key, seconds, budget, consequence, budget)
}

// shortfallPattern reads back the head of what shortfall renders.
var shortfallPattern = regexp.MustCompile(`([a-z_.]+): (\d+) is below the compose healthcheck budget of (\d+)s`)

// Shortfall is one timeout key below the compose healthcheck budget.
type Shortfall struct {
	Key     string
	Seconds int
	Budget  int
}

// ParseShortfalls returns the shortfalls a deploy error or warning names, in order; an unknown key is dropped, it comes from untrusted output.
func ParseShortfalls(msg string) []Shortfall {
	var out []Shortfall
	for _, m := range shortfallPattern.FindAllStringSubmatch(msg, -1) {
		seconds, err1 := strconv.Atoi(m[2])
		budget, err2 := strconv.Atoi(m[3])
		if err1 == nil && err2 == nil && (m[1] == healthCheckTimeoutKey || m[1] == rolloutHealthTimeoutKey) {
			out = append(out, Shortfall{Key: m[1], Seconds: seconds, Budget: budget})
		}
	}
	return out
}

// healthCheckShortfall reports an explicit gate timeout below the budget.
func healthCheckShortfall(stack config.Stack, cf *composeFile) string {
	hc := stack.DeployHealthCheck
	if hc == nil || hc.IsDisabled() {
		return ""
	}
	return shortfall(healthCheckTimeoutKey, hc.TimeoutSeconds, budgetSeconds(cf),
		"a container still starting at the timeout fails the deploy and holds it")
}

// rolloutShortfall reports an explicit rollout.health_timeout_seconds below the budget.
func rolloutShortfall(stack config.Stack, cf *composeFile) string {
	if stack.Rollout == nil {
		return ""
	}
	return shortfall(rolloutHealthTimeoutKey, stack.Rollout.HealthTimeoutSeconds, budgetSeconds(cf),
		"a canary still starting at the timeout fails the rollout and holds it")
}

// timeoutShortfalls joins every shortfall of the stack; "" when there is none.
func timeoutShortfalls(stack config.Stack, cf *composeFile) string {
	var found []string
	for _, s := range []string{healthCheckShortfall(stack, cf), rolloutShortfall(stack, cf)} {
		if s != "" {
			found = append(found, s)
		}
	}
	return strings.Join(found, "; ")
}

// warnShortTimeouts logs short timeouts once per finding; unparseable compose files are reported elsewhere.
func (d *Deployer) warnShortTimeouts(stacks []config.Stack, stacksBaseDir string) {
	current := make(map[string]bool, len(stacks))
	for _, stack := range stacks {
		cf, err := parseComposeFile(filepath.Join(stacksBaseDir, stack.Name, compose.FileName))
		if err != nil {
			continue
		}
		finding := timeoutShortfalls(stack, cf)
		if finding == "" {
			if d.shortTimeouts.clear(stack.Name) {
				slog.Info("timeouts now cover the compose healthcheck budget", "stack", stack.Name)
			}
			continue
		}
		current[stack.Name] = true
		if d.shortTimeouts.record(stack.Name, finding) {
			slog.Warn("timeout below the compose healthcheck budget: "+finding, "stack", stack.Name)
		}
	}
	d.shortTimeouts.forgetOthers(current)
}
