//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"testing"
)

func (s *skipper) originHead() string {
	s.t.Helper()
	out, err := exec.Command("git", "-C", s.origin, "rev-parse", "HEAD").Output()
	if err != nil {
		s.t.Fatalf("rev-parse origin HEAD: %v", err)
	}
	return strings.TrimSpace(string(out))
}

type commitAnswer struct {
	State  string `json:"state"`
	Stacks []struct {
		Stack string `json:"stack"`
		State string `json:"state"`
	} `json:"stacks"`
}

func (s *skipper) commitAnswer(sha string) commitAnswer {
	s.t.Helper()
	resp, err := http.Get(s.baseURL + "/api/v1/commits/" + sha)
	if err != nil {
		s.t.Fatalf("get commit: %v", err)
	}
	defer resp.Body.Close()
	var got commitAnswer
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("get commit: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		s.t.Fatalf("decode commit answer: %v", err)
	}
	return got
}

// TestE2E_CommitStatusReportsAPushedCommitApplied (P48): the pushed commit turns applied once its webhook run ran it.
func TestE2E_CommitStatusReportsAPushedCommitApplied(t *testing.T) {
	s := startSkipper(t, "web")
	s.setStackImage("web", "1.26")
	sha := s.originHead()
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}

	var got commitAnswer
	s.waitFor("the pushed commit to be applied", func() bool {
		got = s.commitAnswer(sha)
		return got.State == "applied"
	})

	if len(got.Stacks) != 1 || got.Stacks[0].Stack != "web" || got.Stacks[0].State != "applied" {
		t.Errorf("stacks = %+v, want web applied", got.Stacks)
	}
	if ups := s.dockerUps("web"); ups != 2 {
		t.Errorf("web ups = %d, want the startup deploy and the pushed one", ups)
	}
}
