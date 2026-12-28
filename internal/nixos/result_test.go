package nixos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRebuild_UnitRecordsItsOwnEnd(t *testing.T) {
	runner := &fakeUnitRunner{}
	r := New(runner, runner)
	r.pollInterval = 0
	path := resultPath(t)

	if err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, path); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	c := findCall(t, runner, "systemd-run")
	for _, want := range []string{"--setenv=SKIPPER_REBUILD_RESULT=" + path, "--property=" + recordResult} {
		if i := slices.Index(c.args, want); i < 0 || i > slices.Index(c.args, "nixos-rebuild") {
			t.Errorf("want %q before the command, got %v", want, c.args)
		}
	}
}

func TestResume_JudgesAGoneUnitByItsRecord(t *testing.T) {
	failed := "nixos-rebuild switch failed"
	for name, tc := range map[string]struct {
		record string
		want   error
		text   string
	}{
		"ran to its end":       {record: "success exited 0 id"},
		"no record":            {want: ErrNoRecord},
		"started, never ended": {record: "started", want: ErrInterrupted},
		"incomplete record":    {record: "success exited", want: ErrInterrupted},
		"stopped by systemd":   {record: "success killed TERM id", want: ErrInterrupted},
		"runtime limit":        {record: "timeout killed TERM id", text: failed},
		"limit, exit 0":        {record: "timeout exited 0 id", text: failed},
		"killed for memory":    {record: "oom-kill killed KILL id", text: failed},
		"exit status":          {record: "exit-code exited 1 id", text: failed},
		"stopped, wrapper":     {record: "exit-code exited 143 id", want: ErrInterrupted},
		"limit, wrapper":       {record: "timeout exited 143 id", text: failed},
		"limit, exit 4":        {record: "timeout exited 4 id", text: failed},
		"units failed":         {record: "exit-code exited 4 id", want: ErrActivatedUnitsFailed, text: "a.service"},
		"units, no invocation": {record: "exit-code exited 4", want: ErrActivatedUnitsFailed, text: "some units failed"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeUnitRunner{journal: "the following units failed: a.service\n"}
			r := New(runner, runner)
			path := resultPath(t)
			if tc.record != "" {
				if err := os.WriteFile(path, []byte(tc.record+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			err := r.Resume(context.Background(), path, time.Hour)

			switch {
			case tc.want == nil && tc.text == "":
				if err != nil {
					t.Fatalf("err = %v, want success", err)
				}
			case tc.want != nil && !errors.Is(err, tc.want):
				t.Fatalf("err = %v, want %v", err, tc.want)
			case tc.text != "" && (err == nil || !strings.Contains(err.Error(), tc.text)):
				t.Fatalf("err = %v, want it to contain %q", err, tc.text)
			}
			if runner.hasCall("systemd-run", "nixos-rebuild") {
				t.Error("Resume must not start a rebuild")
			}
		})
	}
}

func TestResume_WaitsWhileTheUnitRuns(t *testing.T) {
	path := resultPath(t)
	runner := &fakeUnitRunner{activePolls: 2}
	// The record appears only as the unit ends.
	runner.onCall = func(string, []string) {
		if runner.activeSeen == 2 {
			if err := os.WriteFile(path, []byte("success exited 0 id\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := New(runner, runner)
	r.pollInterval = 0

	if err := r.Resume(context.Background(), path, time.Hour); err != nil {
		t.Fatalf("err = %v, want success once the unit ended", err)
	}
}

func TestResumeUnrecorded_FollowsTheUnitAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		runner fakeUnitRunner
		reads  int
		want   error
	}{
		"gone":         {reads: 1},
		"still runs":   {runner: fakeUnitRunner{activePolls: 2}, reads: 3},
		"units failed": {runner: fakeUnitRunner{endState: "ActiveState=failed\nResult=exit-code\n", unitShow: "ExecMainCode=1\nExecMainStatus=4\nInvocationID=0f3e\n"}, reads: 1, want: ErrActivatedUnitsFailed},
		"unreadable":   {runner: fakeUnitRunner{stateErr: errors.New("dbus gone")}, want: ErrUnitUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			r := New(&tc.runner, &tc.runner)
			r.pollInterval = 0

			if err := r.ResumeUnrecorded(context.Background(), time.Hour); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.runner.activeSeen != tc.reads {
				t.Errorf("state reads = %d, want %d", tc.runner.activeSeen, tc.reads)
			}
		})
	}
}

func TestResume_UnreadableUnitLeavesTheOutcomeOpen(t *testing.T) {
	runner := &fakeUnitRunner{stateErr: errors.New("dbus gone")}
	r := New(runner, runner)
	r.pollInterval = 0

	if err := r.Resume(context.Background(), resultPath(t), time.Hour); !errors.Is(err, ErrUnitUnreadable) {
		t.Fatalf("err = %v, want ErrUnitUnreadable", err)
	}
}

func TestResetResult_LeavesOnlyAStartedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "nixos-rebuild.result")
	for _, before := range []string{"", "success exited 0 id\n"} {
		if before != "" {
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if err := ResetResult(path); err != nil {
			t.Fatalf("record %q: err = %v", before, err)
		}

		if data, err := os.ReadFile(path); err != nil || string(data) != startedRecord {
			t.Errorf("record %q became %q, %v, want %q", before, data, err, startedRecord)
		}
	}
}

func TestResetResult_ReportsAnUnwritableRecord(t *testing.T) {
	path := resultPath(t)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := ResetResult(path); err == nil || !strings.Contains(err.Error(), "reset the rebuild record") {
		t.Errorf("err = %v, want the reset to fail", err)
	}
}
