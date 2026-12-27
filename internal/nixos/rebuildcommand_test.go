package nixos

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// unitCommand returns the command Rebuild hands to systemd-run, with a fake nixos-rebuild running script first on PATH.
func unitCommand(t *testing.T, script string) *exec.Cmd {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh not available")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "nixos-rebuild"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	runner := &fakeUnitRunner{}
	if err := New(runner, runner).Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t)); err != nil {
		t.Fatal(err)
	}
	args := findCall(t, runner, "systemd-run").args
	start := slices.IndexFunc(args, func(a string) bool { return !strings.HasPrefix(a, "--") })
	if start < 0 {
		t.Fatalf("no command in the systemd-run args %v", args)
	}
	cmd := exec.Command(args[start], args[start+1:]...)
	// Its own process group, so a signal reaches every process as systemd's stop does.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// exitCodeOf returns the exit code of a finished command, -1 when a signal ended it.
func exitCodeOf(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("the command did not run: %v", err)
	}
	return exit.ExitCode()
}

// systemd reads a unit that died from SIGTERM, SIGINT or SIGHUP as a success, so the unit's command must exit instead (ADR-0014).
func TestRebuildCommand_ASignalEndsInAFailingExitCode(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skipf("%v is ignored by the parent, and a shell cannot trap it then", sig)
			}
			cmd := unitCommand(t, "echo running; exec cat")
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stdin.Close() }()
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "running\n" {
				t.Fatalf("first line = %q, %v, want the running rebuild", line, err)
			}

			if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
				t.Fatal(err)
			}

			if got := exitCodeOf(t, cmd.Wait()); got != 143 {
				t.Errorf("exit code = %d, want 143", got)
			}
		})
	}
}

// A rebuild that catches the stop and ends well was still stopped.
func TestRebuildCommand_ASignalTheRebuildCatchesIsStillAFailingExitCode(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		for _, code := range []string{"0", "4"} {
			t.Run(sig.String()+" exit "+code, func(t *testing.T) {
				if signal.Ignored(sig) {
					t.Skipf("%v is ignored by the parent, and a shell cannot trap it then", sig)
				}
				// The child says it runs itself, so the signal cannot reach it between fork and exec with the trap still set.
				cmd := unitCommand(t, `trap "exit `+code+`" TERM INT; sh -c 'echo running; exec cat'; exit 1`)
				stdin, err := cmd.StdinPipe()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = stdin.Close() }()
				stdout, err := cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "running\n" {
					t.Fatalf("first line = %q, %v, want the running rebuild", line, err)
				}

				if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
					t.Fatal(err)
				}

				if got := exitCodeOf(t, cmd.Wait()); got != 143 {
					t.Errorf("exit code = %d, want 143", got)
				}
			})
		}
	}
}

// Only nixos-rebuild itself is killed, not the whole unit.
func TestRebuildCommand_AKilledRebuildAloneIsAFailingExitCode(t *testing.T) {
	cmd := unitCommand(t, "kill -TERM $$")

	if got := exitCodeOf(t, cmd.Run()); got != 143 {
		t.Errorf("exit code = %d, want 143", got)
	}
}

// 4 means activated with failed units (ADR-0071), so the code must arrive unchanged.
func TestRebuildCommand_PassesArgumentsAndExitCodeThrough(t *testing.T) {
	for code, script := range map[int]string{0: "exit 0", 1: "exit 1", 4: "exit 4"} {
		t.Run(script, func(t *testing.T) {
			cmd := unitCommand(t, `echo "$@"; `+script)
			var out strings.Builder
			cmd.Stdout = &out

			if got := exitCodeOf(t, cmd.Run()); got != code {
				t.Errorf("exit code = %d, want %d", got, code)
			}
			if want := "switch --flake .#host-a\n"; out.String() != want {
				t.Errorf("nixos-rebuild arguments = %q, want %q", out.String(), want)
			}
		})
	}
}
