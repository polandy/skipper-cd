package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/commitstatus"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
)

// commitAnswer is skipper_commit's structured answer as a client reads it.
type commitAnswer struct {
	Commit    string             `json:"commit"`
	State     commitstatus.State `json:"state"`
	Head      string             `json:"head"`
	AbortedBy string             `json:"aborted_by"`
	Error     *Untrusted         `json:"error"`
	Stacks    []struct {
		Stack   string             `json:"stack"`
		State   commitstatus.State `json:"state"`
		Status  events.Status      `json:"status"`
		Error   *Untrusted         `json:"error"`
		Reason  string             `json:"reason"`
		RetryAt *time.Time         `json:"retry_at"`
		Images  map[string]string  `json:"images"`
		Health  health.Status      `json:"health"`
	} `json:"stacks"`
}

func TestCommit_ListsTheTouchedStacks(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out commitAnswer
	res := h.ok(t, "skipper_commit", map[string]any{"commit": "4f1c2a9e"}, &out)

	if out.State != commitstatus.Failed || len(out.Stacks) != 2 {
		t.Fatalf("state %q stacks %+v, want failed with two stacks", out.State, out.Stacks)
	}
	applied, failed := out.Stacks[0], out.Stacks[1]
	if applied.Stack != "gitea" || applied.State != commitstatus.Applied || applied.Images["gitea"] != "gitea:1.25" ||
		applied.Health != health.Healthy || applied.Error != nil {
		t.Errorf("applied stack = %+v", applied)
	}
	if failed.Stack != "traefik" || failed.State != commitstatus.Failed || failed.Status != events.StatusRolledBackUnhealthy ||
		failed.Error == nil || failed.Error.Source != srcError {
		t.Errorf("failed stack = %+v", failed)
	}
	if want := "commit 4f1c2a9e: failed, 2 stacks touched."; !strings.HasPrefix(text(res), want+"\n") {
		t.Errorf("summary of %q, want %q", text(res), want)
	}
}

func TestCommit_CarriesWhatStoppedTheRunAndWhatAStackWaitsFor(t *testing.T) {
	f := newFakeSkipper()
	retryAt := t0.Add(5 * time.Minute)
	f.commits["aaaaaaa"] = commitstatus.Status{Commit: "aaaaaaa", State: commitstatus.Failed, Head: "bbbbbbb",
		AbortedBy: "_nixos", Error: "nixos-rebuild failed: " + injection,
		Stacks: []commitstatus.Stack{{Stack: "web", State: commitstatus.Failed, Reason: "the run was stopped by _nixos", RetryAt: &retryAt}}}
	var out commitAnswer
	connect(t, f, nil).ok(t, "skipper_commit", map[string]any{"commit": "aaaaaaa"}, &out)

	if out.Head != "bbbbbbb" || out.AbortedBy != "_nixos" || out.Error == nil || out.Error.Source != srcError {
		t.Errorf("run = head %q aborted_by %q error %+v", out.Head, out.AbortedBy, out.Error)
	}
	if len(out.Stacks) != 1 || out.Stacks[0].Reason != "the run was stopped by _nixos" ||
		out.Stacks[0].RetryAt == nil || !out.Stacks[0].RetryAt.Equal(retryAt) {
		t.Errorf("stacks = %+v", out.Stacks)
	}
}

func TestCommit_UnknownIsAnAnswerNotAnError(t *testing.T) {
	var out commitAnswer
	connect(t, scenario(), nil).ok(t, "skipper_commit", map[string]any{"commit": "0000000"}, &out)

	if out.State != commitstatus.Unknown || out.Stacks == nil || len(out.Stacks) != 0 {
		t.Errorf("state %q stacks %#v, want unknown with an empty list", out.State, out.Stacks)
	}
}

func TestCommit_RefusesWhatIsNoSHA(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, sha := range []string{"", ".", "..", "../deploys", "a/b"} {
		res := h.call(t, "skipper_commit", map[string]any{"commit": sha})
		if !res.IsError || !strings.Contains(text(res), "give a commit SHA of the deploy repo") {
			t.Errorf("%q: got %s", sha, text(res))
		}
	}
	if paths := h.fake.paths(); len(paths) != 0 {
		t.Fatalf("requests = %v, want none", paths)
	}

	res := h.call(t, "skipper_commit", map[string]any{"commit": "main-branch"})
	if !res.IsError || !strings.Contains(text(res), "7 to 64 hex characters") {
		t.Errorf("main-branch: got %s", text(res))
	}
}

func TestCommit_OlderSkipperNamesTheUpdate(t *testing.T) {
	f := scenario()
	f.noCommits = true
	res := connect(t, f, nil).call(t, "skipper_commit", map[string]any{"commit": "4f1c2a9e"})

	if !res.IsError || !strings.Contains(text(res), "has no commit status route; update skipper") {
		t.Errorf("got %s", text(res))
	}
}

func TestCommit_TruncationKeepsTheStacksThatAreNotApplied(t *testing.T) {
	f := scenario()
	long := strings.Repeat("up failed\n", 30)
	s := commitstatus.Status{Commit: "abcdef0", State: commitstatus.Failed}
	for _, name := range []string{"a1", "a2", "a3", "a4", "a5", "a6"} {
		s.Stacks = append(s.Stacks, commitstatus.Stack{Stack: name, State: commitstatus.Applied, Error: long})
	}
	s.Stacks = append(s.Stacks,
		commitstatus.Stack{Stack: "p", State: commitstatus.Pending, Error: long},
		commitstatus.Stack{Stack: "q", State: commitstatus.Blocked, Error: long},
		commitstatus.Stack{Stack: "z", State: commitstatus.Failed, Error: long})
	f.commits["abcdef0"] = s
	var out commitAnswer
	res := connect(t, f, func(o *Options) { o.MaxBytes = 4 << 10 }).ok(t, "skipper_commit", map[string]any{"commit": "abcdef0"}, &out)

	var kept []string
	for _, st := range out.Stacks {
		kept = append(kept, st.Stack)
	}
	if len(kept) == 0 || len(kept) >= len(s.Stacks) {
		t.Fatalf("kept %v, want a truncated list", kept)
	}
	if want := []string{"z", "q", "p", "a1"}; len(kept) < 2 || !slices.Equal(kept, want[:min(len(kept), len(want))]) {
		t.Errorf("kept %v, want the failed, blocked and pending stacks first", kept)
	}
	if !strings.Contains(text(res), "9 stacks touched") {
		t.Errorf("got %s, want the full count", text(res))
	}
}

func TestCommit_CleansNamesImagesAndReasons(t *testing.T) {
	const dirty, shown = "x\u202Ey", "x<U+202E>y"
	f := scenario()
	f.commits["abcdef0"] = commitstatus.Status{Commit: dirty, State: commitstatus.Failed, Head: dirty, AbortedBy: dirty,
		Stacks: []commitstatus.Stack{{Stack: dirty, State: commitstatus.Failed, Reason: dirty, Images: map[string]string{dirty: dirty}}}}
	var out commitAnswer
	connect(t, f, nil).ok(t, "skipper_commit", map[string]any{"commit": "abcdef0"}, &out)

	if len(out.Stacks) != 1 {
		t.Fatalf("stacks %+v, want one", out.Stacks)
	}
	st := out.Stacks[0]
	for field, got := range map[string]string{"commit": out.Commit, "head": out.Head, "aborted_by": out.AbortedBy,
		"stack": st.Stack, "reason": st.Reason, "image": st.Images[shown]} {
		if got != shown {
			t.Errorf("%s = %q, want %q", field, got, shown)
		}
	}
}
