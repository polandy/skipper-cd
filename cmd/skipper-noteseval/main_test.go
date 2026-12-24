package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

func TestMain_AFailedBarExitsOne(t *testing.T) {
	status, out, _ := runTool("-url", silentModel(t), "-model", "m1", "-case", "C03", "-runs", "3")

	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	wantOutput(t, out, "Run 3 of 3", "| C03 | nothing | no | yes | 0/1 |",
		"Same verdict in all 3 runs: 1 of 1 model cases.", "\nFAIL: run 1: false all-clear: C03")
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
