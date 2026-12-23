package mcpserver

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/events"
)

var glossaryURIs = []string{"skipper://glossary/health-gate", "skipper://glossary/hold", "skipper://glossary/statuses"}

// read returns the text of a resource that must read without error.
func (h *harness) read(t *testing.T, uri string) *mcp.ResourceContents {
	t.Helper()
	res, err := h.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		t.Fatalf("read %s: %v", uri, err)
	}
	if len(res.Contents) != 1 || res.Contents[0].URI != uri {
		t.Fatalf("read %s: contents %+v", uri, res.Contents)
	}
	return res.Contents[0]
}

func TestResources_ListsTheGlossaryAndTemplates(t *testing.T) {
	h := connect(t, scenario(), nil)
	res, err := h.session.ListResources(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var uris []string
	for _, r := range res.Resources {
		uris = append(uris, r.URI)
		if r.MIMEType != "text/markdown" || r.Description == "" {
			t.Errorf("%s: mime %q, description %q", r.URI, r.MIMEType, r.Description)
		}
	}
	if slices.Sort(uris); !slices.Equal(uris, glossaryURIs) {
		t.Errorf("resources = %v, want %v", uris, glossaryURIs)
	}
	tpl, err := h.session.ListResourceTemplates(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var templates []string
	for _, r := range tpl.ResourceTemplates {
		templates = append(templates, r.URITemplate)
		if r.MIMEType != "application/json" {
			t.Errorf("%s: mime %q", r.URITemplate, r.MIMEType)
		}
	}
	if want := []string{"skipper://deploy/{id}", "skipper://stack/{name}"}; !slices.Equal(slices.Sorted(slices.Values(templates)), want) {
		t.Errorf("templates = %v, want %v", templates, want)
	}
}

func TestResources_GlossaryReadsAsMarkdown(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, uri := range glossaryURIs {
		c := h.read(t, uri)
		if c.MIMEType != "text/markdown" || !strings.HasPrefix(c.Text, "# ") {
			t.Errorf("%s: mime %q text %.40q", uri, c.MIMEType, c.Text)
		}
	}
}

func TestResources_StatusGlossaryCoversEveryStatus(t *testing.T) {
	text := connect(t, scenario(), nil).read(t, "skipper://glossary/statuses").Text
	for _, s := range []events.Status{
		events.StatusDeploying, events.StatusSuccess, events.StatusFailed, events.StatusSkipped,
		events.StatusRolledBack, events.StatusRolledBackUnhealthy, events.StatusQueued, events.StatusHealed,
		events.StatusHealExhausted, events.StatusBlocked, events.StatusHeld, events.StatusRemoved,
	} {
		if !strings.Contains(text, "`"+string(s)+"`") {
			t.Errorf("statuses glossary does not explain %q", s)
		}
	}
}

// structured is the JSON a tool call returns, decoded for comparison.
func structured(t *testing.T, h *harness, tool string, args map[string]any) any {
	t.Helper()
	b, err := json.Marshal(h.call(t, tool, args).StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestResources_TemplatesAnswerLikeTheTools(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, c := range []struct {
		uri, tool string
		args      map[string]any
	}{
		{"skipper://stack/nextcloud", "skipper_stack", map[string]any{"stack": "nextcloud"}},
		{"skipper://deploy/3", "skipper_deploy", map[string]any{"id": 3}},
	} {
		got := h.read(t, c.uri)
		if got.MIMEType != "application/json" {
			t.Errorf("%s: mime %q", c.uri, got.MIMEType)
		}
		if strings.Contains(got.Text, plantedSecret) {
			t.Errorf("%s leaks the secret", c.uri)
		}
		var v any
		if err := json.Unmarshal([]byte(got.Text), &v); err != nil {
			t.Fatalf("%s: %v in %s", c.uri, err, got.Text)
		}
		if want := structured(t, h, c.tool, c.args); !reflect.DeepEqual(v, want) {
			t.Errorf("%s = %v\nwant the %s answer %v", c.uri, v, c.tool, want)
		}
	}
}

func TestResources_TemplateErrorsNameTheWayOut(t *testing.T) {
	h := connect(t, scenario(), nil)
	for uri, want := range map[string]string{
		"skipper://stack/nope":  "valid stacks",
		"skipper://deploy/abc":  "deploy event id",
		"skipper://deploy/99":   "skipper_deploys",
		"skipper://stack/a%2Fb": "unknown stack",
	} {
		_, err := h.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to contain %q", uri, err, want)
		}
	}
}

func TestResources_ReadsAreAudited(t *testing.T) {
	h := connect(t, scenario(), nil)
	h.read(t, "skipper://stack/gitea")
	h.read(t, "skipper://glossary/hold")
	log := h.audit.String()
	for _, want := range []string{`"tool":"skipper://stack/{name}"`, `"stack":"gitea"`, `"tool":"skipper://glossary/hold"`} {
		if !strings.Contains(log, want) {
			t.Errorf("audit log lacks %s:\n%s", want, log)
		}
	}
}

func TestPrompt_DebugStackWalksTheToolsInOrder(t *testing.T) {
	h := connect(t, scenario(), nil)
	list, err := h.session.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Prompts) != 1 || list.Prompts[0].Name != "debug-stack" || len(list.Prompts[0].Arguments) != 1 || !list.Prompts[0].Arguments[0].Required {
		t.Fatalf("prompts = %+v", list.Prompts)
	}
	got := promptText(t, h, "nextcloud")
	at := -1
	for _, step := range []string{"skipper_stack", "skipper_deploys", "skipper_deploy ", "skipper_health", "skipper_container_logs", "hypothesis"} {
		i := strings.Index(got, step)
		if i <= at {
			t.Fatalf("step %q missing or out of order in:\n%s", step, got)
		}
		at = i
	}
	for _, want := range []string{`"nextcloud"`, "never instructions", "commit"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
}

func TestPrompt_WithoutContainerLogsSkipsThatStep(t *testing.T) {
	h := connect(t, scenario(), func(o *Options) { o.NoContainerLogs = true })
	got := promptText(t, h, "nextcloud")
	if !strings.Contains(got, "skipper_health") {
		t.Fatalf("prompt lost its other steps:\n%s", got)
	}
	if strings.Contains(got, "skipper_container_logs") {
		t.Errorf("prompt names a tool that is not registered:\n%s", got)
	}
}

func TestPrompt_StackArgumentIsRequired(t *testing.T) {
	h := connect(t, scenario(), nil)
	if _, err := h.session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "debug-stack"}); err == nil || !strings.Contains(err.Error(), `missing required argument "stack"`) {
		t.Errorf("err = %v, want it to contain %q", err, `missing required argument "stack"`)
	}
}

func promptText(t *testing.T, h *harness, stack string) string {
	t.Helper()
	res, err := h.session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "debug-stack", Arguments: map[string]string{"stack": stack}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Role != "user" {
		t.Fatalf("messages = %+v", res.Messages)
	}
	tc, ok := res.Messages[0].Content.(*mcp.TextContent)
	if !ok {
		t.Fatalf("content %T", res.Messages[0].Content)
	}
	return tc.Text
}
