package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/updatenotes/evalset"
)

// silentModel answers every request with no statement.
func silentModel(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"message":{"role":"assistant","content":"{\"items\":[]}"}}`)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func runTool(args ...string) (status int, stdout, stderr string) {
	var out, errs strings.Builder
	status = run(context.Background(), args, &out, &errs)
	return status, out.String(), errs.String()
}

func wantOutput(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("output lacks %q:\n%s", w, got)
		}
	}
}

func TestMain_PrintsTableAndVerdict(t *testing.T) {
	status, out, _ := runTool("-url", silentModel(t), "-model", "m1", "-case", "C18", "-case", "C14")

	if status != 0 {
		t.Errorf("exit status %d, want 0", status)
	}
	wantOutput(t, out, "Model m1", "| Case | Verdict | Right | False all-clear | Required | Forbidden | Kept | Dropped | Requests | Seconds |",
		"| C14 | nothing | yes |", "| C18 | no_notes | yes |", "Partial set: 2 of 19 cases.", "\nPASS\n")
}

func TestMain_PrintsWhatIsReadByHand(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"message":{"role":"assistant","content":"{\"items\":[{\"kind\":\"before\",`+
			`\"text\":\"Back up.\",\"quote\":\"take a full backup before upgrading\",\"fact\":\"\"}]}"}}`)
	}))
	t.Cleanup(server.Close)

	_, out, _ := runTool("-url", server.URL, "-model", "m1", "-case", "C07")

	wantOutput(t, out, "Kept statements:\n- C07 \"[before] Back up.\"\n", "\nRequests under 2m0s: ")
}

func TestUnderLimit_CountsTheRequestsBelowIt(t *testing.T) {
	report := evalset.Report{Results: []evalset.Result{
		{Took: []time.Duration{time.Second, 2 * time.Minute}},
		{Took: []time.Duration{3 * time.Minute, 119 * time.Second}},
	}}

	if under, of := underLimit(report, 2*time.Minute); under != 2 || of != 4 {
		t.Errorf("underLimit = %d of %d, want 2 of 4", under, of)
	}
}

func TestMain_AFailedBarExitsOne(t *testing.T) {
	status, out, _ := runTool("-url", silentModel(t), "-model", "m1", "-case", "C03", "-runs", "3")

	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	wantOutput(t, out, "Run 3 of 3", "| C03 | nothing | no | yes | 0/1 |",
		"Same verdict in all 3 runs: 1 of 1 model cases.", "\nFAIL: run 1: false all-clear: C03")
}

// forgetfulModel reads a part the first time it sees it and answers it unreadably after that,
// so a second run turns "nothing" into "unclear".
func forgetfulModel(t *testing.T) string {
	t.Helper()
	var mu sync.Mutex
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		content := `{\"items\":[]}`
		if seen[string(body)] {
			content = "unreadable"
		}
		seen[string(body)] = true
		_, _ = io.WriteString(w, `{"message":{"role":"assistant","content":"`+content+`"}}`)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestMain_UnstableVerdictsExitOne(t *testing.T) {
	// C01 wrong in one run and C08 are both within the other bars.
	status, out, _ := runTool("-url", forgetfulModel(t), "-model", "m1", "-case", "C01", "-case", "C08", "-runs", "2")

	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	wantOutput(t, out, "Same verdict in all 2 runs: 0 of 2 model cases.",
		"\nFAIL: 2 model cases changed their verdict between runs, at most 1 may\n")
}

func TestMain_ARequestOverTheTimeoutFailsItsCase(t *testing.T) {
	// The server never answers: without the time limit this test does not end.
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // only then does the server see the client leave
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	status, out, _ := runTool("-url", server.URL, "-model", "m1", "-case", "C07", "-timeout", "20ms")

	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	wantOutput(t, out, "| C07 | error |", "FAIL: C07: llm: no answer within the time limit")
}

func TestMain_WrongUsageExitsTwo(t *testing.T) {
	for want, args := range map[string][]string{
		"-url is required":            {"-model", "m1"},
		"-model is required":          {"-url", "http://127.0.0.1:1"},
		"-runs must be at least 1":    {"-url", "http://127.0.0.1:1", "-model", "m1", "-runs", "0"},
		"-timeout must be positive":   {"-url", "http://127.0.0.1:1", "-model", "m1", "-timeout", "0s"},
		`-case "C99": no such case`:   {"-url", "http://127.0.0.1:1", "-model", "m1", "-case", "C99"},
		`unexpected argument "extra"`: {"-url", "http://127.0.0.1:1", "-model", "m1", "extra"},
	} {
		status, out, errs := runTool(args...)
		if status != 2 || out != "" {
			t.Errorf("%v: exit status %d, stdout %q; want 2 and nothing", args, status, out)
		}
		wantOutput(t, errs, want)
	}
}
