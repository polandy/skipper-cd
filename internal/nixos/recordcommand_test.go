package nixos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A reload escapes a `$` in the property once more, so systemd must leave it alone and the script must work as it stands.
func TestRecordResult_WritesWhatReadResultReadsBack(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh not available")
	}
	command, ok := strings.CutPrefix(recordResult, "ExecStopPost=")
	if !ok {
		t.Fatalf("recordResult = %q, want an ExecStopPost", recordResult)
	}
	command, verbatim := strings.CutPrefix(command, ":")
	if !verbatim {
		t.Errorf("recordResult = %q, want the `:` prefix that keeps systemd from expanding `$`", recordResult)
	}
	script, ok := strings.CutPrefix(command, "/bin/sh -c '")
	if !ok {
		t.Fatalf("recordResult = %q, want it to run /bin/sh", recordResult)
	}
	path := resultPath(t)
	cmd := exec.Command("/bin/sh", "-c", strings.TrimSuffix(script, "'"))
	cmd.Dir = t.TempDir()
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

// userUnitRunner runs the systemd commands for real in the user manager, under a unit name of its own.
type userUnitRunner struct{ unit string }

func (r userUnitRunner) command(ctx context.Context, dir, name string, args []string) *exec.Cmd {
	userArgs := []string{"--user"}
	for _, a := range args {
		userArgs = append(userArgs, strings.ReplaceAll(a, rebuildUnit, r.unit))
	}
	cmd := exec.CommandContext(ctx, name, userArgs...)
	cmd.Dir = dir
	return cmd
}

func (r userUnitRunner) Run(ctx context.Context, dir string, _ []string, name string, args ...string) error {
	if out, err := r.command(ctx, dir, name, args).CombinedOutput(); err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, out)
	}
	return nil
}

func (r userUnitRunner) Output(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return r.command(ctx, dir, name, args).Output()
}

// Every switch reloads systemd while its unit runs.
func TestRebuild_RecordSurvivesASystemdReload(t *testing.T) {
	if out, err := exec.Command("systemctl", "--user", "show", "-p", "Version").CombinedOutput(); err != nil {
		t.Skipf("no systemd user manager reachable: %v: %s", err, out)
	}
	for _, tc := range []struct{ reloads, exit int }{{0, 0}, {1, 0}, {2, 0}, {1, 3}} {
		t.Run(fmt.Sprintf("%d reloads, exit %d", tc.reloads, tc.exit), func(t *testing.T) {
			bin, repo := t.TempDir(), t.TempDir()
			reload := strings.Repeat("systemctl --user daemon-reload || exit 99\n", tc.reloads)
			fake := fmt.Sprintf("#!/bin/sh\n%secho \"$@\" >args\nexit %d\n", reload, tc.exit)
			if err := os.WriteFile(filepath.Join(bin, "nixos-rebuild"), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			runner := userUnitRunner{unit: fmt.Sprintf("%s-test-%d-%d-%d", rebuildUnit, os.Getpid(), tc.reloads, tc.exit)}
			t.Cleanup(func() {
				_ = runner.Run(context.Background(), "", nil, "systemctl", "reset-failed", rebuildUnit+".service")
			})
			r := New(runner, runner)
			r.pollInterval = 10 * time.Millisecond
			path := resultPath(t)

			err := r.Rebuild(context.Background(), repo, ".#host-a", time.Minute, path)

			if tc.exit == 0 && err != nil {
				t.Errorf("err = %v, want success", err)
			}
			if tc.exit != 0 && (err == nil || !strings.Contains(err.Error(), "nixos-rebuild switch failed")) {
				t.Errorf("err = %v, want a failed switch", err)
			}
			got, err := readResult(path)
			if err != nil {
				t.Fatal(err)
			}
			want := unitResult{service: "success", code: "exited", status: "0", invocationID: got.invocationID}
			if tc.exit != 0 {
				want.service, want.status = "exit-code", fmt.Sprint(tc.exit)
			}
			if got != want || got.invocationID == "" {
				t.Errorf("record = %+v, want %+v with an invocation ID", got, want)
			}
			if args, err := os.ReadFile(filepath.Join(repo, "args")); err != nil || string(args) != "switch --flake .#host-a\n" {
				t.Errorf("nixos-rebuild arguments = %q, %v", args, err)
			}
			if files, err := filepath.Glob(filepath.Join(repo, "*"+resultEnv)); err != nil || len(files) != 0 {
				t.Errorf("files left in the checkout: %v, %v", files, err)
			}
		})
	}
}
