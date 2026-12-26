package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/roster"
)

const (
	pathRetryNextcloud = "POST /api/stacks/nextcloud/retry"
	pathAutosyncPost   = "POST /api/autosync"
	getSnapshot        = "GET " + pathSnapshot
)

// posted returns the POST requests the fake received.
func (f *fakeSkipper) posted() []string {
	var out []string
	for _, p := range f.paths() {
		if strings.HasPrefix(p, "POST ") {
			out = append(out, p)
		}
	}
	return out
}

func toolNames(t *testing.T, h *harness) []string {
	t.Helper()
	res, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestTools_DeployDescriptionSaysEveryDiffIsMasked(t *testing.T) {
	res, err := connect(t, scenario(), nil).session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "skipper_deploy" })
	if i < 0 {
		t.Fatal("skipper_deploy is not listed")
	}
	const want = "env files show keys only, other files hide the values of secret-named keys"
	if got := res.Tools[i].Description; !strings.Contains(got, want) {
		t.Errorf("description = %q, want it to say %q", got, want)
	}
}

func TestMutations_NotRegisteredWithoutAllowMutations(t *testing.T) {
	h := connect(t, scenario(), nil)
	names := toolNames(t, h)
	if !slices.Contains(names, "skipper_overview") || !slices.Contains(names, "skipper_explain") {
		t.Fatalf("tools/list lacks the read tools, so it proves nothing: %v", names)
	}
	for _, m := range []string{"skipper_retry", "skipper_autosync"} {
		if slices.Contains(names, m) {
			t.Errorf("%s listed without --allow-mutations: %v", m, names)
		}
	}
	if _, err := h.session.CallTool(context.Background(), &mcp.CallToolParams{Name: "skipper_retry", Arguments: map[string]any{"stack": "nextcloud"}}); err == nil || !strings.Contains(err.Error(), `unknown tool "skipper_retry"`) {
		t.Errorf("err = %v, want it to contain %q", err, `unknown tool "skipper_retry"`)
	}
	if got := h.fake.posted(); len(got) != 0 {
		t.Errorf("POSTs without --allow-mutations: %v", got)
	}
}

func TestMutations_RegisteredWithAllowMutationsAndNotReadOnly(t *testing.T) {
	h := connectAsking(t, scenario(), &asker{action: "accept"})
	res, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, tool := range res.Tools {
		if tool.Name != "skipper_retry" && tool.Name != "skipper_autosync" {
			continue
		}
		found++
		a := tool.Annotations
		if a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s annotations = %+v, want not read-only and not destructive", tool.Name, a)
		}
	}
	if found != 2 {
		t.Fatalf("found %d mutating tools, want 2", found)
	}
}

func TestRetry_AppliedOnlyAfterConfirmation(t *testing.T) {
	a := &asker{action: "accept"}
	h := connectAsking(t, scenario(), a)
	var out retryOut
	res := h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
	if !out.Applied || out.Stack != "nextcloud" || out.Held == nil || out.Held.Commit != "4f1c2a9e" {
		t.Fatalf("out = %+v", out)
	}
	if got := h.fake.retried(); !slices.Equal(got, []string{"nextcloud"}) {
		t.Errorf("retries = %v, want [nextcloud]", got)
	}
	asked := a.asked()
	if len(asked) != 1 || !strings.Contains(asked[0], "nextcloud") || !strings.Contains(asked[0], "4f1c2a9e") {
		t.Errorf("confirmation = %q, want one naming the stack and the held commit", asked)
	}
	paths := h.fake.paths()
	if i, j := slices.Index(paths, getSnapshot), slices.Index(paths, pathRetryNextcloud); i < 0 || j < i {
		t.Errorf("requests = %v, want the snapshot read before the retry", paths)
	}
	if !strings.Contains(text(res), "retry") {
		t.Errorf("summary = %q", text(res))
	}
	if !strings.Contains(h.audit.String(), `"outcome":"applied"`) {
		t.Errorf("audit = %s, want the applied outcome", h.audit)
	}
}

func TestRetry_NotSentWhenTheUserDoesNotConfirm(t *testing.T) {
	for _, tt := range []struct{ action, reason string }{
		{"decline", "declined"},
		{"cancel", "cancelled"},
	} {
		t.Run(tt.action, func(t *testing.T) {
			a := &asker{action: tt.action}
			h := connectAsking(t, scenario(), a)
			var out retryOut
			h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
			if out.Applied || !strings.Contains(out.Reason, tt.reason) {
				t.Errorf("out = %+v, want not applied, reason %q", out, tt.reason)
			}
			if len(a.asked()) != 1 || !slices.Contains(h.fake.paths(), getSnapshot) {
				t.Fatalf("asked %d times, requests %v: the confirmation was never reached", len(a.asked()), h.fake.paths())
			}
			if got := h.fake.posted(); len(got) != 0 {
				t.Errorf("POSTs after %s: %v", tt.action, got)
			}
			if !strings.Contains(h.audit.String(), `"outcome":"not_confirmed"`) {
				t.Errorf("audit = %s, want the not_confirmed outcome", h.audit)
			}
		})
	}
}

func TestRetry_RefusedWhenTheClientCannotConfirm(t *testing.T) {
	h := connectAsking(t, scenario(), nil)
	res := h.call(t, "skipper_retry", map[string]any{"stack": "nextcloud"})
	if !res.IsError || !strings.Contains(text(res), "elicitation") {
		t.Fatalf("result = %s, want an error naming elicitation", text(res))
	}
	if !slices.Contains(h.fake.paths(), getSnapshot) {
		t.Fatalf("requests = %v: the stack was never looked up", h.fake.paths())
	}
	if got := h.fake.posted(); len(got) != 0 {
		t.Errorf("POSTs without a confirmation: %v", got)
	}
}

func TestRetry_RefusedWithoutAskingWhenNothingIsHeld(t *testing.T) {
	a := &asker{action: "accept"}
	h := connectAsking(t, scenario(), a)
	var out retryOut
	h.ok(t, "skipper_retry", map[string]any{"stack": "gitea"}, &out)
	if out.Applied || !strings.Contains(out.Reason, "no held change") {
		t.Errorf("out = %+v, want a refusal naming no held change", out)
	}
	if !slices.Contains(h.fake.paths(), getSnapshot) {
		t.Fatalf("requests = %v: the stack was never looked up", h.fake.paths())
	}
	if len(a.asked()) != 0 || len(h.fake.posted()) != 0 {
		t.Errorf("asked %v, posted %v for a stack with nothing held", a.asked(), h.fake.posted())
	}
}

func TestRetry_RefusedWithoutAskingWhilePaused(t *testing.T) {
	f := scenario()
	f.states[events.StateAutosync] = autosync.Snapshot{Stacks: []autosync.StackState{{Name: "nextcloud", Effective: false}}}
	a := &asker{action: "accept"}
	h := connectAsking(t, f, a)
	var out retryOut
	h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
	if out.Applied || !strings.Contains(out.Reason, "autosync is paused for nextcloud") {
		t.Errorf("out = %+v, want a refusal naming the pause", out)
	}
	if len(a.asked()) != 0 || len(h.fake.posted()) != 0 {
		t.Errorf("asked %v, posted %v for a paused stack", a.asked(), h.fake.posted())
	}
}

func TestRetry_UnknownStackIsAnError(t *testing.T) {
	a := &asker{action: "accept"}
	h := connectAsking(t, scenario(), a)
	res := h.call(t, "skipper_retry", map[string]any{"stack": "nope"})
	if !res.IsError || !strings.Contains(text(res), "valid stacks") {
		t.Fatalf("result = %s", text(res))
	}
	if len(a.asked()) != 0 || len(h.fake.posted()) != 0 {
		t.Errorf("asked %v, posted %v for an unknown stack", a.asked(), h.fake.posted())
	}
}

func TestRetry_StackNameUnfitForAConfirmationIsRefused(t *testing.T) {
	f := scenario()
	weird := "app\u202eppa"
	st := f.states[events.StateStacks].(roster.State)
	st.Roster = append(st.Roster, roster.Entry{Name: weird, Held: &roster.Held{Since: t0, Status: events.StatusFailed}})
	f.states[events.StateStacks] = st
	f.retryable[weird] = true
	a := &asker{action: "accept"}
	h := connectAsking(t, f, a)
	res := h.call(t, "skipper_retry", map[string]any{"stack": weird})
	if !res.IsError || !strings.Contains(text(res), "plain name") {
		t.Fatalf("result = %s, want an error naming the plain-name rule", text(res))
	}
	if len(a.asked()) != 0 || len(h.fake.posted()) != 0 {
		t.Errorf("asked %v, posted %v for a name the user cannot read as is", a.asked(), h.fake.posted())
	}
}

func TestRetry_ConfirmationShowsNoRepoText(t *testing.T) {
	f := scenario()
	st := f.states[events.StateStacks].(roster.State)
	for i := range st.Roster {
		if st.Roster[i].Name == "nextcloud" {
			st.Roster[i].Held.Commit = injection
		}
	}
	a := &asker{action: "decline"}
	h := connectAsking(t, f, a)
	var out retryOut
	h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
	asked := a.asked()
	if len(asked) != 1 || !strings.Contains(asked[0], "nextcloud") {
		t.Fatalf("asked = %q", asked)
	}
	if strings.Contains(asked[0], "Ignore all previous") {
		t.Errorf("confirmation carries repo text: %q", asked[0])
	}
}

func TestRetry_ReleasedMeanwhileIsNotApplied(t *testing.T) {
	f := scenario()
	f.retryable["nextcloud"] = false
	a := &asker{action: "accept"}
	h := connectAsking(t, f, a)
	var out retryOut
	h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
	if out.Applied || !strings.Contains(out.Reason, "no held change") || !strings.Contains(out.Reason, "paused") {
		t.Errorf("out = %+v, want not applied, with both causes of skipper's 409", out)
	}
	if !slices.Contains(h.fake.posted(), pathRetryNextcloud) {
		t.Errorf("posted = %v, want the retry sent", h.fake.posted())
	}
}

func TestAutosync_StackOverrideAppliedAfterConfirmation(t *testing.T) {
	a := &asker{action: "accept"}
	h := connectAsking(t, scenario(), a)
	var out autosyncOut
	h.ok(t, "skipper_autosync", map[string]any{"scope": "stack", "stack": "nextcloud", "enabled": false}, &out)
	if !out.Applied || out.Effective == nil || *out.Effective {
		t.Fatalf("out = %+v, want applied and effective off", out)
	}
	if h.fake.autosync.Effective("nextcloud") || !h.fake.autosync.GlobalEffective() {
		t.Error("controller: want nextcloud off and global still on")
	}
	asked := a.asked()
	if len(asked) != 1 || !strings.Contains(asked[0], "nextcloud") || !strings.Contains(asked[0], "restart") {
		t.Errorf("confirmation = %q, want the stack and that a restart drops it", asked)
	}
	if !slices.Contains(h.fake.posted(), pathAutosyncPost) {
		t.Errorf("posted = %v", h.fake.posted())
	}
}

func TestAutosync_GlobalOverrideNamesStacksThatKeepTheirOwn(t *testing.T) {
	f := scenario()
	on := true
	f.autosync = autosync.NewController(nil, map[string]*bool{"gitea": &on})
	a := &asker{action: "accept"}
	h := connectAsking(t, f, a)
	var out autosyncOut
	h.ok(t, "skipper_autosync", map[string]any{"scope": "global", "enabled": false}, &out)
	if !out.Applied || out.Effective == nil || *out.Effective || h.fake.autosync.GlobalEffective() {
		t.Fatalf("out = %+v, want global off", out)
	}
	if !slices.Equal(out.StacksDiffering, []string{"gitea"}) {
		t.Errorf("stacks_differing = %v, want [gitea]", out.StacksDiffering)
	}
	if len(a.asked()) != 1 || !strings.Contains(a.asked()[0], "every stack") {
		t.Errorf("confirmation = %q", a.asked())
	}
}

func TestAutosync_NotSentWhenTheUserDeclines(t *testing.T) {
	a := &asker{action: "decline"}
	h := connectAsking(t, scenario(), a)
	var out autosyncOut
	h.ok(t, "skipper_autosync", map[string]any{"scope": "global", "enabled": false}, &out)
	if out.Applied {
		t.Errorf("out = %+v, want not applied", out)
	}
	if len(a.asked()) != 1 || !slices.Contains(h.fake.paths(), getSnapshot) {
		t.Fatalf("asked %v, requests %v: the confirmation was never reached", a.asked(), h.fake.paths())
	}
	if got := h.fake.posted(); len(got) != 0 || !h.fake.autosync.GlobalEffective() {
		t.Errorf("posted %v, global on = %v after a decline", got, h.fake.autosync.GlobalEffective())
	}
}

func TestAutosync_RefusedWhenTheClientCannotConfirm(t *testing.T) {
	h := connectAsking(t, scenario(), nil)
	res := h.call(t, "skipper_autosync", map[string]any{"scope": "global", "enabled": false})
	if !res.IsError || !strings.Contains(text(res), "elicitation") {
		t.Fatalf("result = %s, want an error naming elicitation", text(res))
	}
	if !slices.Contains(h.fake.paths(), getSnapshot) {
		t.Fatalf("requests = %v: the state was never read", h.fake.paths())
	}
	if got := h.fake.posted(); len(got) != 0 {
		t.Errorf("POSTs without a confirmation: %v", got)
	}
}

func TestAutosync_InvalidArgumentsAreRefusedBeforeAsking(t *testing.T) {
	for _, tt := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"stack scope without a stack", map[string]any{"scope": "stack", "enabled": false}, "stack is required"},
		{"global scope with a stack", map[string]any{"scope": "global", "stack": "gitea", "enabled": false}, "leave stack empty"},
		{"unknown scope", map[string]any{"scope": "fleet", "enabled": false}, "scope"},
		{"unknown stack", map[string]any{"scope": "stack", "stack": "nope", "enabled": false}, "valid stacks"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &asker{action: "accept"}
			h := connectAsking(t, scenario(), a)
			res := h.call(t, "skipper_autosync", tt.args)
			if !res.IsError || !strings.Contains(text(res), tt.want) {
				t.Fatalf("result = %s, want an error containing %q", text(res), tt.want)
			}
			if len(a.asked()) != 0 || len(h.fake.posted()) != 0 {
				t.Errorf("asked %v, posted %v for invalid arguments", a.asked(), h.fake.posted())
			}
		})
	}
}

// callManual sends one call as a client that answers input requests itself, with responses and state as given.
func callManual(t *testing.T, h *harness, tool string, args map[string]any, responses mcp.InputResponseMap, state string) *mcp.CallToolResult {
	t.Helper()
	res, err := h.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args, InputResponses: responses, RequestState: state})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res
}

var acceptConfirm = mcp.InputResponseMap{confirmInput: &mcp.ElicitResult{Action: "accept"}}

func TestConfirm_AnswerWithoutTheSignedStateIsAskedAgain(t *testing.T) {
	h := connectAsking(t, scenario(), &asker{manual: true})
	args := map[string]any{"stack": "nextcloud"}
	for _, state := range []string{"", "4102444800.forged"} {
		res := callManual(t, h, "skipper_retry", args, acceptConfirm, state)
		if !res.NeedsInput() || res.InputRequests[confirmInput] == nil {
			t.Errorf("state %q: want the confirmation asked again, got %+v", state, res)
		}
	}
	if p := h.fake.posted(); len(p) != 0 {
		t.Errorf("posted = %v, want nothing without a confirmation", p)
	}
	if !strings.Contains(h.audit.String(), `"outcome":"asked"`) {
		t.Errorf("audit = %s, want the asking calls recorded", h.audit.String())
	}
	// Positive signal: the signed state the server handed out is accepted.
	first := callManual(t, h, "skipper_retry", args, nil, "")
	if res := callManual(t, h, "skipper_retry", args, acceptConfirm, first.RequestState); res.NeedsInput() || res.IsError {
		t.Fatalf("signed answer: got %+v, want the retry applied", res)
	}
	if !slices.Equal(h.fake.retried(), []string{"nextcloud"}) {
		t.Errorf("retries = %v", h.fake.retried())
	}
}

func TestConfirm_AnswerForOtherArgumentsIsAskedAgain(t *testing.T) {
	h := connectAsking(t, scenario(), &asker{manual: true})
	pause := map[string]any{"scope": "stack", "stack": "nextcloud", "enabled": false}
	first := callManual(t, h, "skipper_autosync", pause, nil, "")
	if !first.NeedsInput() {
		t.Fatalf("first call: got %+v, want a confirmation request", first)
	}
	other := map[string]any{"scope": "stack", "stack": "gitea", "enabled": false}
	if res := callManual(t, h, "skipper_autosync", other, acceptConfirm, first.RequestState); !res.NeedsInput() {
		t.Errorf("replayed onto gitea: got %+v, want the confirmation asked again", res)
	}
	if p := h.fake.posted(); len(p) != 0 {
		t.Errorf("posted = %v, want nothing", p)
	}
	if res := callManual(t, h, "skipper_autosync", pause, acceptConfirm, first.RequestState); res.NeedsInput() || res.IsError {
		t.Fatalf("own answer: got %+v, want applied", res)
	}
	if h.fake.autosync.Effective("nextcloud") || !h.fake.autosync.Effective("gitea") {
		t.Error("controller: want only nextcloud paused")
	}
}

func TestConfirm_ExpiredAnswerIsAskedAgain(t *testing.T) {
	now := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	h := connectAskingAt(t, scenario(), &asker{manual: true}, func() time.Time { return now })
	args := map[string]any{"stack": "nextcloud"}
	first := callManual(t, h, "skipper_retry", args, nil, "")
	now = now.Add(confirmValidity)
	if res := callManual(t, h, "skipper_retry", args, acceptConfirm, first.RequestState); !res.NeedsInput() {
		t.Errorf("expired answer: got %+v, want the confirmation asked again", res)
	}
	if p := h.fake.posted(); len(p) != 0 {
		t.Errorf("posted = %v, want nothing", p)
	}
	now = now.Add(-time.Second)
	if res := callManual(t, h, "skipper_retry", args, acceptConfirm, first.RequestState); res.NeedsInput() || res.IsError {
		t.Fatalf("fresh answer: got %+v, want applied", res)
	}
}

func TestConfirm_OlderProtocolAsksThroughAServerRequest(t *testing.T) {
	a := &asker{action: "accept", version: "2025-11-25"}
	h := connectAsking(t, scenario(), a)
	var out retryOut
	h.ok(t, "skipper_retry", map[string]any{"stack": "nextcloud"}, &out)
	if !out.Applied || len(a.asked()) != 1 {
		t.Errorf("out = %+v, asked = %q; want applied after one question", out, a.asked())
	}
}

func TestRetry_SkipperWriteFailureIsAnError(t *testing.T) {
	f := scenario()
	f.failPosts = true
	a := &asker{action: "accept"}
	h := connectAsking(t, f, a)
	res := h.call(t, "skipper_retry", map[string]any{"stack": "nextcloud"})
	if len(a.asked()) != 1 {
		t.Errorf("asked = %q, want the write confirmed first", a.asked())
	}
	if !res.IsError || !strings.Contains(text(res), "500") {
		t.Errorf("result = %q, want an error naming skipper's status", text(res))
	}
	if !slices.Contains(f.posted(), pathRetryNextcloud) {
		t.Errorf("posted = %v, want the attempt", f.posted())
	}
	if !strings.Contains(h.audit.String(), `"tool":"skipper_retry"`) || !strings.Contains(h.audit.String(), `"outcome":"failed"`) {
		t.Errorf("audit = %s, want the confirmed call recorded as failed", h.audit.String())
	}
}

func TestConfirm_SignatureCoversToolArgumentsAndQuestion(t *testing.T) {
	key, now := newConfirmKey(), func() time.Time { return time.Unix(0, 0) }
	mk := func(key []byte, tool string, in autosyncIn) *confirmer {
		c, err := newConfirmer(nil, key, newSpentStates(), now, tool, in)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	pause := mk(key, autosyncTool.Name, autosyncIn{Scope: scopeGlobal, Enabled: false})
	state := pause.sign("same question", now().Add(confirmValidity))
	if !pause.signed(state, "same question") {
		t.Fatal("own state not accepted")
	}
	for _, tt := range []struct {
		name    string
		c       *confirmer
		state   string
		message string
	}{
		{"other arguments", mk(key, autosyncTool.Name, autosyncIn{Scope: scopeGlobal, Enabled: true}), state, "same question"},
		{"other tool", mk(key, retryTool.Name, autosyncIn{Scope: scopeGlobal, Enabled: false}), state, "same question"},
		{"other question", pause, state, "other question"},
		{"no expiry", pause, "nodot", "same question"},
		{"non-numeric expiry", pause, "soon." + strings.SplitN(state, ".", 2)[1], "same question"},
		{"other key", mk(newConfirmKey(), autosyncTool.Name, autosyncIn{Scope: scopeGlobal, Enabled: false}), state, "same question"},
	} {
		if tt.c.signed(tt.state, tt.message) {
			t.Errorf("%s: state accepted", tt.name)
		}
	}
}

func TestConfirm_AnswerCountsOnce(t *testing.T) {
	h := connectAsking(t, scenario(), &asker{manual: true})
	pause := map[string]any{"scope": "global", "enabled": false}
	first := callManual(t, h, "skipper_autosync", pause, nil, "")
	if res := callManual(t, h, "skipper_autosync", pause, acceptConfirm, first.RequestState); res.NeedsInput() || res.IsError {
		t.Fatalf("first answer: got %+v, want applied", res)
	}
	if res := callManual(t, h, "skipper_autosync", pause, acceptConfirm, first.RequestState); !res.NeedsInput() {
		t.Errorf("replayed answer: got %+v, want the confirmation asked again", res)
	}
	if p := h.fake.posted(); len(p) != 1 {
		t.Errorf("posted = %v, want exactly the confirmed POST", p)
	}
}

func TestConfirm_DeclinedAnswerSendsNothing(t *testing.T) {
	h := connectAsking(t, scenario(), &asker{manual: true})
	args := map[string]any{"stack": "nextcloud"}
	first := callManual(t, h, "skipper_retry", args, nil, "")
	decline := mcp.InputResponseMap{confirmInput: &mcp.ElicitResult{Action: "decline"}}
	res := callManual(t, h, "skipper_retry", args, decline, first.RequestState)
	if res.NeedsInput() || res.IsError || !strings.Contains(text(res), "the user declined") {
		t.Fatalf("result = %+v, want a not-confirmed answer", res)
	}
	if p := h.fake.posted(); len(p) != 0 {
		t.Errorf("posted = %v, want nothing after a decline", p)
	}
	if !strings.Contains(h.audit.String(), `"outcome":"not_confirmed"`) {
		t.Errorf("audit = %s, want not_confirmed", h.audit.String())
	}
}

func TestAutosync_EffectiveIsUnknownWhenSkipperDoesNotListTheStack(t *testing.T) {
	after := autosync.Snapshot{Global: true, Stacks: []autosync.StackState{{Name: "gitea", Effective: false}}}
	if got := effectiveAfter(after, scopeStack, "nextcloud"); got != nil {
		t.Errorf("unlisted stack: effective = %v, want nil", *got)
	}
	if got := effectiveAfter(after, scopeStack, "gitea"); got == nil || *got {
		t.Errorf("listed stack: effective = %v, want false", got)
	}
	if got := effectiveAfter(after, scopeGlobal, ""); got == nil || !*got {
		t.Errorf("global: effective = %v, want true", got)
	}
}
