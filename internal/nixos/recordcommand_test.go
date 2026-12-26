package nixos

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The unit's ExecStopPost runs for real, since only a shell shows whether its quoting writes a readable record.
func TestRecordResult_WritesWhatReadResultReadsBack(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh not available")
	}
	script, ok := strings.CutPrefix(recordResult, "ExecStopPost=/bin/sh -c '")
	if !ok {
		t.Fatalf("recordResult = %q, want an ExecStopPost running /bin/sh", recordResult)
	}
	// systemd turns `$$` into `$` before the shell sees it.
	script = strings.ReplaceAll(strings.TrimSuffix(script, "'"), "$$", "$")
	path := resultPath(t)
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = append(os.Environ(),
		resultEnv+"="+path,
		"SERVICE_RESULT=success", "EXIT_CODE=killed", "EXIT_STATUS=TERM", "INVOCATION_ID=abc123")

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("record script: %v: %s", err, out)
	}

	got, err := readResult(path)
	if err != nil {
		t.Fatal(err)
	}
	want := unitResult{service: "success", code: "killed", status: "TERM", invocationID: "abc123"}
	if got != want {
		t.Errorf("record = %+v, want %+v", got, want)
	}
	if !got.cutOff() {
		t.Error("a unit stopped by a signal must read as cut off")
	}
}
