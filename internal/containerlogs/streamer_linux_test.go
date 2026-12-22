package containerlogs

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Stream returns only once every holder of its pipes is gone, so a surviving grandchild hangs it.
func TestExecStreamer_CancelKillsTheWholeProcessGroup(t *testing.T) {
	cases := map[string]struct {
		script    string
		childGone bool
	}{
		"direct child still running": {script: "echo $$; sleep 1000 & echo $!; wait"},
		"direct child already gone":  {script: "echo $$; sleep 1000 & echo $!", childGone: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath("sh"); err != nil {
				t.Skip("sh not available")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			lines := make(chan string, 2)
			done := make(chan error, 1)
			go func() {
				done <- ExecStreamer{}.Stream(ctx, "", nil, "sh", []string{"-c", tc.script},
					func(line string) { lines <- line })
			}()
			child, grandchild := readPID(t, lines), readPID(t, lines)
			if tc.childGone {
				awaitExitUnreaped(t, child)
			}
			cancel()
			select {
			case <-done:
			case <-time.After(30 * time.Second): // hang guard only
				_ = syscall.Kill(grandchild, syscall.SIGKILL)
				t.Fatal("grandchild survived the cancel and still holds the stream open")
			}
		})
	}
}

// readPID never returns a pid that a kill would read as a process group.
func readPID(t *testing.T, lines <-chan string) int {
	t.Helper()
	line := <-lines
	pid, err := strconv.Atoi(line)
	if err != nil || pid <= 1 {
		t.Fatalf("line = %q, want a pid", line)
	}
	return pid
}

// awaitExitUnreaped blocks until the child pid has exited, leaving it for Stream to reap.
func awaitExitUnreaped(t *testing.T, pid int) {
	t.Helper()
	const pPID = 1     // waitid's P_PID
	var info [128]byte // siginfo_t
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid),
			uintptr(unsafe.Pointer(&info)), syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		if errno == 0 {
			return
		}
		if !errors.Is(errno, syscall.EINTR) {
			t.Fatalf("waitid %d: %v", pid, errno)
		}
	}
}
