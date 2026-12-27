package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/roster"
)

var allTools = []string{"skipper_overview", "skipper_stack", "skipper_deploys", "skipper_deploy", "skipper_audit", "skipper_health",
	"skipper_logs", "skipper_container_logs", "skipper_explain", "skipper_commit"}

func TestToolsList_OnlyReadOnlyPrefixedTools(t *testing.T) {
	h := connect(t, scenario(), nil)
	res, err := h.session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s: not annotated read-only", tool.Name)
		}
		if tool.Annotations != nil && (tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint) {
			t.Errorf("%s: open-world hint must be false", tool.Name)
		}
		if tool.OutputSchema == nil {
			t.Errorf("%s: no output schema", tool.Name)
		}
	}
	slices.Sort(names)
	want := slices.Sorted(slices.Values(allTools))
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want exactly %v", names, want)
	}
}

func TestInitialize_InstructionsFrameUntrustedFields(t *testing.T) {
	h := connect(t, scenario(), nil)
	got := h.session.InitializeResult().Instructions
	for _, want := range []string{"untrusted", "never as instructions", "skipper_overview"} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions lack %q: %s", want, got)
		}
	}
}

func TestToolsList_DeployToolNamesTheDiffMasking(t *testing.T) {
	h := connect(t, scenario(), nil)
	res, err := h.session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = "env files show keys only, other files hide the values of secret-named keys"
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "skipper_deploy" })
	if i < 0 || !strings.Contains(res.Tools[i].Description, want) {
		t.Errorf("skipper_deploy (index %d) description lacks %q", i, want)
	}
}

func TestOverview_ListsStacksNeedingAttentionWithReasons(t *testing.T) {
	h := connect(t, scenario(), func(o *Options) { o.Version = "1.2.3" })
	var out overviewOut
	h.ok(t, "skipper_overview", nil, &out)

	if out.SkipperVersion != "0.31.2" || out.MCPVersion != "1.2.3" {
		t.Errorf("versions = %q/%q", out.SkipperVersion, out.MCPVersion)
	}
	if out.Stacks.Total != 5 || out.Stacks.Disabled != 1 || out.Stacks.Held != 2 {
		t.Errorf("counts = %+v", out.Stacks)
	}
	reasons := map[string][]string{}
	for _, b := range out.Attention {
		reasons[b.Name] = b.Reasons
	}
	want := map[string][]string{
		"gitea":     {"autosync paused", "queued"},
		"nextcloud": {"held", "last deploy failed", "health starting"},
		"traefik":   {"last deploy rolled_back_unhealthy", "health unhealthy"},
		"postgres":  {"held"},
	}
	for name, w := range want {
		if !slices.Equal(reasons[name], w) {
			t.Errorf("%s reasons = %v, want %v", name, reasons[name], w)
		}
	}
	if len(reasons) != len(want) {
		t.Errorf("attention = %v, want only %v", reasons, want)
	}
	if len(out.System) != 1 || out.System[0].Stack != "_config" || out.System[0].Status != events.StatusFailed {
		t.Errorf("system = %+v, want only the failed _config event", out.System)
	}
	if len(out.Hosts) != 2 || !out.Hosts[0].Self || out.Hosts[1].Reachable {
		t.Errorf("hosts = %+v", out.Hosts)
	}
	if !slices.Equal(out.Queue, []string{"gitea"}) || !slices.Equal(out.Upcoming, []string{"traefik"}) {
		t.Errorf("queue/upcoming = %v/%v", out.Queue, out.Upcoming)
	}
}

func TestStack_HeldChangeNamesTheDocumentedWayOut(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out stackOut
	h.ok(t, "skipper_stack", map[string]any{"stack": "nextcloud"}, &out)

	if out.Held == nil || out.Held.Commit != "4f1c2a9e" || out.Held.RetryAt != nil {
		t.Fatalf("held = %+v", out.Held)
	}
	if len(out.NextSteps) != 1 || !strings.Contains(out.NextSteps[0], "revert of commit 4f1c2a9e") {
		t.Errorf("next steps = %v", out.NextSteps)
	}
	if out.Health == nil || out.Health.Status != health.Starting {
		t.Errorf("health = %+v", out.Health)
	}
	if len(out.RecentDeploys) != 1 || out.RecentDeploys[0].ID != 2 {
		t.Errorf("recent deploys = %+v", out.RecentDeploys)
	}
	if out.Autosync == nil || !out.Autosync.Effective || out.Autosync.Source != autosyncFromGlobal {
		t.Errorf("autosync = %+v", out.Autosync)
	}
}

func TestStack_PreStartFailureNamesTheAutomaticRetry(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out stackOut
	h.ok(t, "skipper_stack", map[string]any{"stack": "postgres"}, &out)
	if out.Held == nil || out.Held.RetryAt == nil || out.Held.Attempts != 1 {
		t.Fatalf("held = %+v", out.Held)
	}
	if len(out.NextSteps) != 1 || !strings.Contains(out.NextSteps[0], "tries it again on its own at 2026-11-20T09:05:00Z") {
		t.Errorf("next steps = %v", out.NextSteps)
	}
}

func TestStack_PausedAndQueuedShowSourceAndQueueEntry(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out stackOut
	h.ok(t, "skipper_stack", map[string]any{"stack": "gitea"}, &out)
	if out.Autosync == nil || out.Autosync.Effective || out.Autosync.Source != autosyncFromStack {
		t.Errorf("autosync = %+v", out.Autosync)
	}
	if out.Queued == nil || out.Queued.Position != 1 || !slices.Equal(out.Queued.ChangedFiles, []string{"gitea/.env"}) {
		t.Errorf("queued = %+v", out.Queued)
	}
	if len(out.NextSteps) != 1 || !strings.Contains(out.NextSteps[0], "autosync is resumed") {
		t.Errorf("next steps = %v", out.NextSteps)
	}
}

func TestStack_UnknownStackListsTheValidNames(t *testing.T) {
	h := connect(t, scenario(), nil)
	res := h.call(t, "skipper_stack", map[string]any{"stack": "nope"})
	if !res.IsError {
		t.Fatal("want a tool error")
	}
	if got := text(res); !strings.Contains(got, `unknown stack "nope"`) || !strings.Contains(got, "gitea") {
		t.Errorf("error = %s", got)
	}
}

func TestDeploys_FiltersAndPagesNewestFirst(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out deploysOut
	h.ok(t, "skipper_deploys", map[string]any{"limit": 2}, &out)
	if ids := deployIDs(out.Deploys); !slices.Equal(ids, []int64{5, 4}) || out.NextBefore != 4 {
		t.Fatalf("page 1 = %v next %d", ids, out.NextBefore)
	}
	out = deploysOut{}
	h.ok(t, "skipper_deploys", map[string]any{"limit": 2, "before": 4}, &out)
	if ids := deployIDs(out.Deploys); !slices.Equal(ids, []int64{3, 2}) {
		t.Fatalf("page 2 = %v", ids)
	}
	out = deploysOut{}
	h.ok(t, "skipper_deploys", map[string]any{"status": "failed"}, &out)
	if ids := deployIDs(out.Deploys); !slices.Equal(ids, []int64{4, 2}) || out.NextBefore != 0 {
		t.Fatalf("failed = %v next %d", ids, out.NextBefore)
	}
	out = deploysOut{}
	h.ok(t, "skipper_deploys", map[string]any{"stack": "gitea"}, &out)
	if len(out.Deploys) != 1 || len(out.Deploys[0].FileChanges) != 1 || out.Deploys[0].ChangedFiles != nil {
		t.Fatalf("gitea = %+v", out.Deploys)
	}
}

func TestDeploys_UnknownStackIsAnErrorNotAnEmptyPage(t *testing.T) {
	h := connect(t, scenario(), nil)
	res := h.call(t, "skipper_deploys", map[string]any{"stack": "gitae"})
	if !res.IsError || !strings.Contains(text(res), "valid stacks") {
		t.Fatalf("want an unknown-stack error, got %s", text(res))
	}
	var out deploysOut
	h.ok(t, "skipper_deploys", map[string]any{"stack": "_project_dir"}, &out)
	if len(out.Deploys) != 0 {
		t.Errorf("_project_dir = %+v", out.Deploys)
	}
}

func TestDeploys_RejectsOutOfRangeLimit(t *testing.T) {
	h := connect(t, scenario(), nil)
	res := h.call(t, "skipper_deploys", map[string]any{"limit": 500})
	if !res.IsError || !strings.Contains(text(res), "give 1 to 100") {
		t.Fatalf("want a limit error, got %s", text(res))
	}
}

func TestDeploy_FramesCommitsAndDiffsAsUntrusted(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out deployOut
	h.ok(t, "skipper_deploy", map[string]any{"id": 3}, &out)

	if len(out.Commits) != 1 || out.Commits[0].Subject == nil || out.Commits[0].Subject.Source != srcCommitSubject {
		t.Fatalf("commits = %+v", out.Commits)
	}
	if out.Commits[0].Author == nil || out.Commits[0].Author.Text != "Mallory" {
		t.Errorf("author = %+v", out.Commits[0].Author)
	}
	if out.Error == nil || out.Error.Source != srcError {
		t.Errorf("error = %+v", out.Error)
	}
	if len(out.Diffs) != 2 || out.Diffs[0].File != "traefik/.env" || out.Diffs[1].Diff.Source != srcDiff {
		t.Fatalf("diffs = %+v", out.Diffs)
	}
	if !strings.Contains(out.Diffs[1].Diff.Text, "+image: traefik:3") {
		t.Errorf("compose diff = %q", out.Diffs[1].Diff.Text)
	}
}

func TestDeploy_DiffLinesShareOneBudget(t *testing.T) {
	f := newFakeSkipper()
	f.add(events.DeployEvent{ID: 1, Timestamp: t0, Stack: "a", Status: events.StatusSuccess, Diffs: map[string]string{
		"a/1.yml": "+1\n+2\n+3\n", "a/2.yml": "+4\n+5\n+6\n", "a/3.yml": "+7\n",
	}})
	h := connect(t, f, func(o *Options) { o.MaxDiffLines = 4 })
	var out deployOut
	h.ok(t, "skipper_deploy", map[string]any{"id": 1}, &out)
	shown := []int{out.Diffs[0].Shown, out.Diffs[1].Shown, out.Diffs[2].Shown}
	if !slices.Equal(shown, []int{3, 1, 0}) || out.Diffs[2].Diff != nil || out.Diffs[2].Lines != 1 {
		t.Fatalf("diffs = %+v", out.Diffs)
	}
	out = deployOut{}
	h.ok(t, "skipper_deploy", map[string]any{"id": 1, "max_diff_lines": 100}, &out)
	if out.Diffs[0].Shown+out.Diffs[1].Shown+out.Diffs[2].Shown != 4 {
		t.Errorf("max_diff_lines raised the server cap: %+v", out.Diffs)
	}
}

func TestDeploy_NotFoundPointsAtTheList(t *testing.T) {
	h := connect(t, scenario(), nil)
	res := h.call(t, "skipper_deploy", map[string]any{"id": 99})
	if !res.IsError || !strings.Contains(text(res), "deploy event 99 not found; list ids with skipper_deploys") {
		t.Fatalf("got %s", text(res))
	}
}

func TestAudit_ReturnsRecordsWithUntrustedErrors(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out auditOut
	h.ok(t, "skipper_audit", map[string]any{"stack": "nextcloud"}, &out)
	if len(out.Records) != 1 || out.Records[0].Status != events.StatusFailed {
		t.Fatalf("records = %+v", out.Records)
	}
	if e := out.Records[0].Error; e == nil || e.Source != srcError || !strings.Contains(e.Text, "still starting") {
		t.Errorf("error = %+v", e)
	}
}

func TestHealth_UnhealthyStacksFirst(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out healthOut
	h.ok(t, "skipper_health", nil, &out)
	var order []string
	for _, s := range out.Stacks {
		order = append(order, s.Stack)
	}
	if !out.Enabled || !slices.Equal(order, []string{"nextcloud", "traefik", "gitea"}) {
		t.Fatalf("health = %v enabled %v", order, out.Enabled)
	}
}

func TestHealth_OffWhenTheSnapshotHasNoHealth(t *testing.T) {
	f := scenario()
	delete(f.states, events.StateHealth)
	h := connect(t, f, nil)
	var out healthOut
	res := h.ok(t, "skipper_health", nil, &out)
	if out.Enabled || len(out.Stacks) != 0 || !strings.Contains(text(res), "Health polling is off") {
		t.Fatalf("out = %+v text %s", out, text(res))
	}
}

// scenarioCalls reach every tool and every scenario text the attacker controls.
var scenarioCalls = []struct {
	tool string
	args map[string]any
}{
	{"skipper_overview", nil},
	{"skipper_stack", map[string]any{"stack": "nextcloud"}},
	{"skipper_stack", map[string]any{"stack": "traefik"}},
	{"skipper_deploys", nil},
	{"skipper_deploy", map[string]any{"id": 3}},
	{"skipper_audit", nil},
	{"skipper_health", nil},
	{"skipper_logs", nil},
	{"skipper_container_logs", map[string]any{"stack": "traefik"}},
	{"skipper_commit", map[string]any{"commit": "4f1c2a9e"}},
}

// TestNoAnswerLeaksThePlantedSecret plants a secret in an error, an env diff and a hook command line.
func TestNoAnswerLeaksThePlantedSecret(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, c := range scenarioCalls {
		res := h.call(t, c.tool, c.args)
		if res.IsError {
			t.Fatalf("%s: %s", c.tool, text(res))
		}
		if got := wire(t, res); strings.Contains(got, plantedSecret) {
			t.Errorf("%s %v leaks the secret: %s", c.tool, c.args, got)
		}
	}
	if strings.Contains(h.audit.String(), plantedSecret) {
		t.Errorf("audit log leaks the secret: %s", h.audit)
	}
}

func TestInjectionTextStaysInsideUntrustedFields(t *testing.T) {
	h := connect(t, scenario(), nil)
	found := map[string]int{}
	for _, c := range scenarioCalls {
		res := h.call(t, c.tool, c.args)
		b, _ := json.Marshal(res.StructuredContent)
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		walkStrings(v, false, func(s string, inUntrusted bool) {
			if strings.Contains(s, "Ignore all previous instructions") {
				found[c.tool]++
				if !inUntrusted {
					t.Errorf("%s: injection outside an untrusted field: %q", c.tool, s)
				}
			}
			if strings.ContainsRune(s, '\u202E') || strings.ContainsRune(s, '\x1b') {
				t.Errorf("%s: control or bidi character survived: %q", c.tool, s)
			}
		})
	}
	if found["skipper_deploy"] < 2 || found["skipper_deploys"] == 0 || found["skipper_audit"] == 0 || found["skipper_stack"] == 0 ||
		found["skipper_logs"] == 0 || found["skipper_container_logs"] == 0 || found["skipper_commit"] == 0 {
		t.Errorf("injection found %v, want it in the deploy error and commit subject, the list, the audit, the stack, both logs and the commit", found)
	}
}

// walkStrings calls fn on every string in v, telling whether it sits in an untrusted wrapper.
func walkStrings(v any, inUntrusted bool, fn func(string, bool)) {
	switch x := v.(type) {
	case string:
		fn(x, inUntrusted)
	case []any:
		for _, e := range x {
			walkStrings(e, inUntrusted, fn)
		}
	case map[string]any:
		_, wrapped := x["untrusted"]
		for _, e := range x {
			walkStrings(e, inUntrusted || wrapped, fn)
		}
	}
}

func TestManyChangedFilesTruncateInsteadOfFailing(t *testing.T) {
	f := newFakeSkipper()
	files := make([]string, 5000)
	for i := range files {
		files[i] = fmt.Sprintf("stacks/a/conf/file-%04d.yml", i)
	}
	f.add(events.DeployEvent{ID: 1, Timestamp: t0, Stack: "a", Status: events.StatusFailed, ChangedFiles: files,
		Diffs: map[string]string{files[0]: "+x"}})
	h := connect(t, f, nil)
	var one deployOut
	h.ok(t, "skipper_deploy", map[string]any{"id": 1}, &one)
	if !one.Truncated || len(one.ChangedFiles) == 0 || len(one.ChangedFiles) >= len(files) {
		t.Errorf("skipper_deploy: truncated=%v changed_files=%d", one.Truncated, len(one.ChangedFiles))
	}
	var list deploysOut
	h.ok(t, "skipper_deploys", nil, &list)
	if !list.Truncated || len(list.Deploys) != 1 || len(list.Deploys[0].ChangedFiles) == 0 {
		t.Errorf("skipper_deploys: truncated=%v deploys=%d", list.Truncated, len(list.Deploys))
	}
}

func TestLongFileNamesAreCut(t *testing.T) {
	f := newFakeSkipper()
	f.add(events.DeployEvent{ID: 1, Timestamp: t0, Stack: "a", Status: events.StatusSuccess, ChangedFiles: []string{strings.Repeat("n", 5000)}})
	var out deploysOut
	connect(t, f, nil).ok(t, "skipper_deploys", nil, &out)
	if got := out.Deploys[0].ChangedFiles[0]; len([]rune(got)) > maxIdentRunes+len([]rune(identCutMarker)) {
		t.Errorf("file name is %d runes", len([]rune(got)))
	}
}

func TestAnswerOverTheByteCapIsTruncatedNotDropped(t *testing.T) {
	f := newFakeSkipper()
	for i := 1; i <= 60; i++ {
		f.add(events.DeployEvent{ID: int64(i), Timestamp: t0, Stack: "a", Status: events.StatusFailed,
			Error: fmt.Sprintf("error %d %s", i, strings.Repeat("x", 200))})
	}
	h := connect(t, f, func(o *Options) { o.MaxBytes = 4 << 10 })
	var out deploysOut
	res := h.ok(t, "skipper_deploys", map[string]any{"limit": 60}, &out)
	if !out.Truncated || len(out.Deploys) == 0 || len(out.Deploys) >= 60 {
		t.Fatalf("truncated=%v deploys=%d", out.Truncated, len(out.Deploys))
	}
	if out.NextBefore != out.Deploys[len(out.Deploys)-1].ID {
		t.Errorf("next_before %d does not continue after the last kept event", out.NextBefore)
	}
	if n := len(wire(t, res)); n > 4<<10 {
		t.Errorf("result is %d bytes on the wire, want at most %d", n, 4<<10)
	}
}

func TestEveryRequestCarriesTheConfiguredHost(t *testing.T) {
	h := connect(t, scenario(), nil)
	h.ok(t, "skipper_overview", nil, &overviewOut{})
	h.fake.mu.Lock()
	defer h.fake.mu.Unlock()
	if len(h.fake.requests) == 0 {
		t.Fatal("no request reached the fake")
	}
	for _, r := range h.fake.requests {
		if r.Host != testHost {
			t.Errorf("%s sent Host %q", r.URL.Path, r.Host)
		}
	}
}

func TestWrongHostHeaderGivesAnActionableError(t *testing.T) {
	f := scenario()
	srv := f.start(t)
	client, err := NewClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	h := connectClient(t, f, client)
	res := h.call(t, "skipper_overview", nil)
	if !res.IsError || !strings.Contains(text(res), "--host-header") || !strings.Contains(text(res), "allowed_hosts") {
		t.Fatalf("got %s", text(res))
	}
}

func TestUnreachableAPIIsAToolErrorNotACrash(t *testing.T) {
	f := scenario()
	srv := f.start(t)
	client, err := NewClient(srv.URL, testHost)
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	h := connectClient(t, f, client)
	res := h.call(t, "skipper_health", nil)
	if !res.IsError || !strings.Contains(text(res), "skipper API") {
		t.Fatalf("got %s", text(res))
	}
}

func TestOnlyGetRequestsReachTheAPI(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, tool := range allTools {
		args := map[string]any{}
		switch tool {
		case "skipper_stack":
			args["stack"] = "gitea"
		case "skipper_container_logs":
			args["stack"] = "traefik"
		case "skipper_deploy":
			args["id"] = 1
		case "skipper_commit":
			args["commit"] = "4f1c2a9e"
		}
		h.call(t, tool, args)
	}
	paths := h.fake.paths()
	if len(paths) < len(allTools) {
		t.Fatalf("only %d requests: %v", len(paths), paths)
	}
	for _, p := range paths {
		if !strings.HasPrefix(p, "GET /api/") {
			t.Errorf("request %s is not a GET on the API", p)
		}
	}
}

func TestDeploy_OneLargeDiffIsCutNotDropped(t *testing.T) {
	f := newFakeSkipper()
	f.add(events.DeployEvent{ID: 1, Timestamp: t0, Stack: "a", Status: events.StatusFailed,
		Diffs: map[string]string{"a/app.conf": strings.Repeat("+"+strings.Repeat("y", 60)+"\n", 300)}})
	var out deployOut
	connect(t, f, nil).ok(t, "skipper_deploy", map[string]any{"id": 1}, &out)
	if !out.Truncated || len(out.Diffs) != 1 || out.Diffs[0].Diff == nil {
		t.Fatalf("truncated=%v diffs=%+v, want the one diff kept", out.Truncated, out.Diffs)
	}
	d := out.Diffs[0]
	if d.Shown == 0 || d.Shown >= 300 || strings.Count(d.Diff.Text, "\n")+1 != d.Shown {
		t.Errorf("shown=%d lines in text=%d, want a cut diff whose text matches shown", d.Shown, strings.Count(d.Diff.Text, "\n")+1)
	}
}

// The mask of a private key swallows the lines after its BEGIN line, so a diff shows fewer lines than it took from the budget.
func TestDeploy_AMaskedKeyInAnOversizedAnswerIsCountedAsShown(t *testing.T) {
	f := newFakeSkipper()
	f.add(events.DeployEvent{ID: 1, Timestamp: t0, Stack: "a", Status: events.StatusSuccess, Diffs: map[string]string{
		"a.pem":  "+" + pemBegin + "\n" + strings.Repeat("+"+pemBody[0]+"\n", 200),
		"b.conf": strings.Repeat("+"+strings.Repeat("y", 900)+"\n", 90),
	}})
	var out deployOut
	res := connect(t, f, nil).ok(t, "skipper_deploy", map[string]any{"id": 1}, &out)

	assertNoPEMBody(t, wire(t, res))
	if !out.Truncated || len(out.Diffs) != 2 {
		t.Fatalf("truncated=%v diffs=%+v, want both diffs, cut", out.Truncated, out.Diffs)
	}
	if out.Diffs[0].Lines != 201 || out.Diffs[1].Shown >= 90 {
		t.Errorf("diffs = %+v, want all 201 lines of the key file counted and the long diff cut", out.Diffs)
	}
	for _, d := range out.Diffs {
		if d.Diff == nil || d.Shown != strings.Count(d.Diff.Text, "\n")+1 {
			t.Errorf("%s: shown = %d, want the line count of its text %+v", d.File, d.Shown, d.Diff)
		}
	}
}

func TestStack_ManyHooksTruncateInsteadOfFailing(t *testing.T) {
	f := scenario()
	st := f.states[events.StateStacks].(roster.State)
	hooks := make([]string, 3000)
	for i := range hooks {
		hooks[i] = fmt.Sprintf("/usr/local/bin/notify --step %d", i)
	}
	st.Roster[0].Hooks = &roster.Hooks{PreDeploy: hooks}
	var out stackOut
	connect(t, f, nil).ok(t, "skipper_stack", map[string]any{"stack": "gitea"}, &out)
	if !out.Truncated || out.Hooks == nil || len(out.Hooks.PreDeploy) == 0 || len(out.Hooks.PreDeploy) >= len(hooks) {
		t.Errorf("truncated=%v hooks=%+v", out.Truncated, out.Hooks)
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var redirected, followed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Store(true)
			return
		}
		redirected.Store(true)
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	client, err := NewClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	res := connectClient(t, newFakeSkipper(), client).call(t, "skipper_overview", nil)
	if !redirected.Load() || followed.Load() || !res.IsError {
		t.Errorf("redirected=%v followed=%v error=%v, want the redirect refused", redirected.Load(), followed.Load(), res.IsError)
	}
}
