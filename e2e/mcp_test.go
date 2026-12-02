//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestE2E_MCPExplainsAHeldChange (P37): skipper-mcp, started over stdio against a real skipper, finds the held stack
// in the overview, explains it as held after start and not rolled back, and reads the held gauge from /metrics.
func TestE2E_MCPExplainsAHeldChange(t *testing.T) {
	readiness := filepath.Join(t.TempDir(), "readiness.json")
	s := newSkipper(t, map[string]string{"STUB_DOCKER_READINESS_FILE": readiness}, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    deploy_health_check:\n      timeout_seconds: 1\n"}
	s.bootstrap(t)
	writeFile(t, readiness, `{"ID":"c1","Name":"web-app-1","Service":"app","State":"running","Health":"starting"}`+"\n")
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})

	session := startMCP(t, "--api", s.baseURL, "--metrics", s.metricsURL)

	var overview struct {
		Attention []struct {
			Name string `json:"name"`
		} `json:"attention"`
	}
	callMCP(t, session, "skipper_overview", nil, &overview)
	if len(overview.Attention) != 1 || overview.Attention[0].Name != "web" {
		t.Errorf("attention = %+v, want web", overview.Attention)
	}

	var explained struct {
		Findings []struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		} `json:"findings"`
		NextSteps []string `json:"next_steps"`
	}
	callMCP(t, session, "skipper_explain", map[string]any{"stack": "web"}, &explained)
	if len(explained.Findings) == 0 || explained.Findings[0].Code != "held_after_start" ||
		!strings.Contains(explained.Findings[0].Reason, "not rolled back") {
		t.Fatalf("findings = %+v, want held_after_start, not rolled back first", explained.Findings)
	}
	if steps := strings.Join(explained.NextSteps, "\n"); !strings.Contains(steps, "POST /api/stacks/web/retry") {
		t.Errorf("next steps %q name no retry", steps)
	}

	var metrics struct {
		Metrics []struct {
			Name    string `json:"name"`
			Samples []struct {
				Value float64 `json:"value"`
			} `json:"samples"`
		} `json:"metrics"`
	}
	callMCP(t, session, "skipper_metrics", map[string]any{"stack": "web", "name": "skipper_stack_held"}, &metrics)
	if len(metrics.Metrics) != 1 || len(metrics.Metrics[0].Samples) != 1 || metrics.Metrics[0].Samples[0].Value != 1 {
		t.Errorf("metrics = %+v, want skipper_stack_held{stack=web} 1", metrics.Metrics)
	}
}

// startMCP runs skipper-mcp with args as a stdio MCP server and connects a client to it.
func startMCP(t *testing.T, args ...string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "test"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: exec.Command(mcpBin, args...)}, nil)
	if err != nil {
		t.Fatalf("connect skipper-mcp: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// callMCP calls tool and decodes its structured answer into out, failing on a tool error.
func callMCP(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		t.Fatalf("%s: tool error %+v", tool, res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: decode %s: %v", tool, raw, err)
	}
}
