package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// --- event sink tests ---

func TestDeployStack_EmitsDeployingAndSuccessEvents(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	var emitted []events.DeployEvent
	d := New(Config{Runner: runner, EventSink: func(e events.DeployEvent) {
		emitted = append(emitted, e)
	}})

	stack := config.Stack{Name: "gitea"}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(emitted) != 2 {
		t.Fatalf("expected 2 events (deploying + success), got %d", len(emitted))
	}
	if emitted[0].Status != events.StatusDeploying {
		t.Errorf("expected first event to be deploying, got %s", emitted[0].Status)
	}
	if emitted[0].Stack != "gitea" {
		t.Errorf("expected stack 'gitea', got %q", emitted[0].Stack)
	}
	if emitted[1].Status != events.StatusSuccess {
		t.Errorf("expected second event to be success, got %s", emitted[1].Status)
	}
	if emitted[1].DurationMs < 0 {
		t.Error("expected non-negative duration for success event")
	}
}

// A success after a rollback carries follows_rollback and the rollback's event ID (UI_SPEC.md "Rollback linkage").
func TestDeployStack_SuccessAfterRollbackMarksFollowsRollback(t *testing.T) {
	tests := []struct {
		name        string
		lastOutcome func(string) (events.Status, int64, bool)
		wantFollows bool
		wantEventID int64
	}{
		{
			name:        "previous outcome was a rollback",
			lastOutcome: func(string) (events.Status, int64, bool) { return events.StatusRolledBack, 42, true },
			wantFollows: true,
			wantEventID: 42,
		},
		{
			name:        "previous outcome was an unhealthy rollback, event evicted",
			lastOutcome: func(string) (events.Status, int64, bool) { return events.StatusRolledBackUnhealthy, 0, true },
			wantFollows: true,
			wantEventID: 0,
		},
		{
			name:        "previous outcome was a plain success",
			lastOutcome: func(string) (events.Status, int64, bool) { return events.StatusSuccess, 41, true },
			wantFollows: false,
		},
		{
			name:        "no previous outcome",
			lastOutcome: func(string) (events.Status, int64, bool) { return "", 0, false },
			wantFollows: false,
		},
		{
			name:        "no lookup wired (headless)",
			lastOutcome: nil,
			wantFollows: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			baseDir := t.TempDir()
			stackDir := filepath.Join(baseDir, "gitea")
			if err := os.MkdirAll(stackDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

			var emitted []events.DeployEvent
			d := New(Config{
				Runner:      &recordingRunner{},
				EventSink:   func(e events.DeployEvent) { emitted = append(emitted, e) },
				LastOutcome: tc.lastOutcome,
			})
			if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "gitea"}, baseDir, "", nil, newEmptyState()); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(emitted) != 2 || emitted[1].Status != events.StatusSuccess {
				t.Fatalf("expected deploying + success, got %+v", emitted)
			}
			success := emitted[1]
			if success.FollowsRollback != tc.wantFollows {
				t.Errorf("FollowsRollback = %v, want %v", success.FollowsRollback, tc.wantFollows)
			}
			if success.RollbackEventID != tc.wantEventID {
				t.Errorf("RollbackEventID = %d, want %d", success.RollbackEventID, tc.wantEventID)
			}
			// Only the settled success carries the pairing, never the deploying event.
			if emitted[0].FollowsRollback || emitted[0].RollbackEventID != 0 {
				t.Errorf("deploying event must not carry follows_rollback: %+v", emitted[0])
			}
		})
	}
}

func TestDeployStack_EmitsSkippedEvent(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	var emitted []events.DeployEvent
	d := New(Config{Runner: runner, EventSink: func(e events.DeployEvent) {
		emitted = append(emitted, e)
	}})

	stack := config.Stack{Name: "gitea"}

	hashes, err := computePerFileHashes(context.Background(), stackDir, nil, nil, "", nil)
	if err != nil {
		t.Fatalf("unexpected error computing hashes: %v", err)
	}
	state := &persistedState{
		Stacks: map[string]stackFileHashes{"gitea": hashes},
		Images: map[string]serviceImageByName{},
	}

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(emitted) != 1 {
		t.Fatalf("expected 1 skipped event, got %d", len(emitted))
	}
	if emitted[0].Status != events.StatusSkipped {
		t.Errorf("expected skipped, got %s", emitted[0].Status)
	}
}

func TestDeployAllStacks_EmitsFailedEventOnError(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	// `up`, not `pull`: a first run over empty state is a bootstrap run and skips the pull (ADR-0051).
	runner := &recordingRunner{errOnCommand: "up"}
	var emitted []events.DeployEvent
	d := New(Config{Runner: runner, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		emitted = append(emitted, e)
	}})

	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: baseDir,
		Stacks:        []config.Stack{{Name: "gitea"}},
	}

	d.DeployAllStacks(context.Background(), cfg)

	// Expect: deploying, then failed (from DeployAllStacks error handler).
	var failed *events.DeployEvent
	for i := range emitted {
		if emitted[i].Status == events.StatusFailed {
			failed = &emitted[i]
			break
		}
	}
	if failed == nil {
		t.Fatal("expected a failed event")
	}
	if failed.Error == "" {
		t.Error("expected error message in failed event")
	}
}

func TestDeployStack_NoEventsWithoutSink(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	d := newDeployerWithRunner(runner)
	// No SetEventSink called — should not panic.

	stack := config.Stack{Name: "gitea"}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeployStack_EventIDsAreMonotonic(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	var ids []int64
	d := New(Config{Runner: runner, StartEventID: 100, EventSink: func(e events.DeployEvent) {
		ids = append(ids, e.ID)
	}})

	stack := config.Stack{Name: "gitea"}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(ids) < 2 {
		t.Fatalf("expected at least 2 events, got %d", len(ids))
	}
	if ids[0] != 101 {
		t.Errorf("expected first ID 101, got %d", ids[0])
	}
	if ids[1] != 102 {
		t.Errorf("expected second ID 102, got %d", ids[1])
	}
}

func TestDeployStack_DeployingEventIncludesChangedFiles(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	var deploying *events.DeployEvent
	d := New(Config{Runner: runner, EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusDeploying {
			deploying = &e
		}
	}})

	stack := config.Stack{Name: "gitea"}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if deploying == nil {
		t.Fatal("expected a deploying event")
	}
	if len(deploying.ChangedFiles) == 0 {
		t.Error("expected changed files in deploying event")
	}
}

// --- collectDiffs tests ---

func TestCollectDiffs_ReturnsDiffs(t *testing.T) {
	cr := &fakeCommitReader{
		diffs: map[string]string{
			"/repo/docker-compose.yml": "+new line\n-old line\n",
		},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	diffs, _ := d.collectDiffs(context.Background(), []string{"/repo/docker-compose.yml"}, "old-sha", nil)

	if diffs == nil {
		t.Fatal("expected diffs to be returned")
	}
	if diffs["/repo/docker-compose.yml"] != "+new line\n-old line\n" {
		t.Errorf("unexpected diff: %q", diffs["/repo/docker-compose.yml"])
	}
}

// The console renders the diff from the log record (internal/prettylog), so the attr is part of the contract.
func TestCollectDiffs_FileChangedLogCarriesTheDiff(t *testing.T) {
	cr := &fakeCommitReader{
		diffs: map[string]string{
			"/repo/docker-compose.yml": "@@ -1 +1 @@\n-old line\n+new line\n",
		},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	out := captureLogAt(t, slog.LevelInfo, func(t *testing.T) {
		d.collectDiffs(context.Background(), []string{"/repo/docker-compose.yml"}, "old-sha", nil)
	})

	if !strings.Contains(out, "file changed") || !strings.Contains(out, "docker-compose.yml") {
		t.Fatalf("expected the file-changed line, got %q", out)
	}
	if !strings.Contains(out, "+new line") {
		t.Errorf("expected the diff attached to the record, got %q", out)
	}
}

// A truncated diff logs the truncated form: the console prints exactly what the event stored.
func TestCollectDiffs_LoggedDiffMatchesTheStoredOne(t *testing.T) {
	big := strings.Repeat("+x\n", maxDiffPerFile) // well past the per-file cap
	cr := &fakeCommitReader{diffs: map[string]string{"/repo/big.yml": big}}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	var stored map[string]string
	out := captureLogAt(t, slog.LevelInfo, func(t *testing.T) {
		stored, _ = d.collectDiffs(context.Background(), []string{"/repo/big.yml"}, "old-sha", nil)
	})

	// Both end at the cap, so a huge file cannot flood the journal.
	if !strings.HasSuffix(stored["/repo/big.yml"], "... (truncated)") {
		t.Fatal("expected the stored diff to be truncated at the per-file cap")
	}
	if !strings.Contains(out, "... (truncated)") {
		t.Errorf("expected the logged diff truncated like the stored one, got %d bytes", len(out))
	}
}

// A rotated secret in an env file must not reach UI viewers or logs: the key stays, the value is masked.
func TestCollectDiffs_MasksEnvFileValues(t *testing.T) {
	cr := &fakeCommitReader{diffs: map[string]string{
		"/repo/app.env":            "-TOKEN=old-secret\n+TOKEN=new-secret\n",
		"/repo/docker-compose.yml": "+FOO=visible\n",
	}}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	var diffs map[string]string
	out := captureLogAt(t, slog.LevelInfo, func(t *testing.T) {
		diffs, _ = d.collectDiffs(context.Background(), []string{"/repo/app.env", "/repo/docker-compose.yml"}, "old-sha",
			map[string]bool{"/repo/app.env": true})
	})

	if got := diffs["/repo/app.env"]; got != "-TOKEN=***\n+TOKEN=***\n" {
		t.Errorf("expected masked env diff, got %q", got)
	}
	if got := diffs["/repo/docker-compose.yml"]; got != "+FOO=visible\n" {
		t.Errorf("expected a non-env diff unmasked, got %q", got)
	}
	if strings.Contains(out, "secret") {
		t.Errorf("expected no env value in the log, got %q", out)
	}
}

func TestCollectDiffs_MasksInlineComposeSecrets(t *testing.T) {
	cr := &fakeCommitReader{diffs: map[string]string{
		"/repo/docker-compose.yml": "-      - DB_PASSWORD=old-hunter\n+      - DB_PASSWORD=new-hunter\n     image: app:1\n",
	}}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	var diffs map[string]string
	out := captureLogAt(t, slog.LevelInfo, func(t *testing.T) {
		diffs, _ = d.collectDiffs(context.Background(), []string{"/repo/docker-compose.yml"}, "old-sha", nil)
	})

	want := "-      - DB_PASSWORD=***\n+      - DB_PASSWORD=***\n     image: app:1\n"
	if got := diffs["/repo/docker-compose.yml"]; got != want {
		t.Errorf("stored diff = %q, want %q", got, want)
	}
	if !strings.Contains(out, "image: app:1") || strings.Contains(out, "hunter") {
		t.Errorf("logged diff must keep the image line and hide the password, got %q", out)
	}
}

func TestCollectDiffs_MasksAHunkDeepInsideASecret(t *testing.T) {
	const path = "/repo/docker-compose.yml"
	old := "x:\n  PRIVATE_KEY: |\n    hunter1\n    hunter2\n  image: app:1\n"
	cr := &fakeCommitReader{
		diffs: map[string]string{path: "@@ -4,2 +4,2 @@\n-    hunter2\n+    hunter3\n   image: app:1\n"},
		files: map[string][]byte{"old-sha:" + path: []byte(old), "HEAD:" + path: []byte(strings.Replace(old, "hunter2", "hunter3", 1))},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	diffs, _ := d.collectDiffs(context.Background(), []string{path}, "old-sha", nil)

	if got, want := diffs[path], "@@ -4,2 +4,2 @@\n-    ***\n+    ***\n   image: app:1\n"; got != want {
		t.Errorf("stored diff = %q, want %q", got, want)
	}
}

func TestCollectDiffs_NilWithoutCommitReader(t *testing.T) {
	d := New(Config{Runner: &recordingRunner{}, StateDir: t.TempDir()})
	diffs, _ := d.collectDiffs(context.Background(), []string{"file.yml"}, "old-sha", nil)
	if diffs != nil {
		t.Error("expected nil diffs without commit reader")
	}
}

func TestCollectDiffs_NilWithEmptyCommit(t *testing.T) {
	cr := &fakeCommitReader{diffs: map[string]string{}}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, StateDir: t.TempDir()})
	diffs, _ := d.collectDiffs(context.Background(), []string{"file.yml"}, "", nil)
	if diffs != nil {
		t.Error("expected nil diffs with empty last deployed commit")
	}
}

func TestCollectDiffs_TruncatesLargeDiff(t *testing.T) {
	largeDiff := strings.Repeat("x", 12*1024)
	cr := &fakeCommitReader{
		diffs: map[string]string{"/repo/big.yml": largeDiff},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	diffs, _ := d.collectDiffs(context.Background(), []string{"/repo/big.yml"}, "old-sha", nil)

	if diffs == nil {
		t.Fatal("expected diffs")
	}
	if len(diffs["/repo/big.yml"]) > maxDiffPerFile+20 { // +20 for truncation message
		t.Errorf("diff should be truncated, got %d bytes", len(diffs["/repo/big.yml"]))
	}
	if !strings.Contains(diffs["/repo/big.yml"], "truncated") {
		t.Error("truncated diff should contain truncation marker")
	}
}

func TestCollectDiffs_SkipsFilesOutsideRepo(t *testing.T) {
	cr := &fakeCommitReader{
		diffs: map[string]string{"/other/file.yml": "+diff"},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	diffs, _ := d.collectDiffs(context.Background(), []string{"/other/file.yml"}, "old-sha", nil)
	if diffs != nil {
		t.Error("expected nil for files outside repo")
	}
}

// --- collectCommits tests ---

func TestCollectCommits_ReturnsCommits(t *testing.T) {
	cr := &fakeCommitReader{
		commits: map[string][]events.CommitInfo{
			"/repo/docker-compose.yml": {{SHA: "def456", Subject: "feat: bump", Author: "Jane Doe"}},
		},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})

	commits, _ := d.collectCommits(context.Background(), []string{"/repo/docker-compose.yml"}, "old-sha")

	if len(commits) != 1 || commits[0].SHA != "def456" {
		t.Fatalf("expected the def456 commit, got %+v", commits)
	}
}

func TestCollectCommits_NilWithoutCommitReader(t *testing.T) {
	d := New(Config{Runner: &recordingRunner{}, StateDir: t.TempDir()})
	if commits, _ := d.collectCommits(context.Background(), []string{"file.yml"}, "old-sha"); commits != nil {
		t.Error("expected nil commits without commit reader")
	}
}

func TestCollectCommits_NilWithEmptyCommit(t *testing.T) {
	cr := &fakeCommitReader{commits: map[string][]events.CommitInfo{}}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, StateDir: t.TempDir()})
	if commits, _ := d.collectCommits(context.Background(), []string{"file.yml"}, ""); commits != nil {
		t.Error("expected nil commits with empty last deployed commit")
	}
}

func TestCollectCommits_SkipsFilesOutsideRepo(t *testing.T) {
	cr := &fakeCommitReader{
		commits: map[string][]events.CommitInfo{
			"/other/file.yml": {{SHA: "def456", Subject: "feat: bump"}},
		},
	}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})
	if commits, _ := d.collectCommits(context.Background(), []string{"/other/file.yml"}, "old-sha"); commits != nil {
		t.Error("expected nil for files outside repo")
	}
}

func TestCollectCommits_NilOnReaderError(t *testing.T) {
	cr := &fakeCommitReader{commitErr: context.DeadlineExceeded}
	d := New(Config{Runner: &recordingRunner{}, CommitReader: cr, RepoDir: "/repo", StateDir: t.TempDir()})
	if commits, _ := d.collectCommits(context.Background(), []string{"/repo/file.yml"}, "old-sha"); commits != nil {
		t.Error("expected nil commits when the reader errors (deploy must not fail over metadata)")
	}
}

func TestDeployStack_SuccessEventIncludesDiffs(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	composePath := filepath.Join(stackDir, "docker-compose.yml")
	cr := &fakeCommitReader{
		diffs: map[string]string{
			composePath: "+image: nginx:1.25\n",
		},
		commits: map[string][]events.CommitInfo{
			composePath: {{SHA: "def456", Subject: "feat: bump gitea image", Author: "Jane Doe"}},
		},
	}
	runner := &recordingRunner{}
	var successEvt *events.DeployEvent
	d := New(Config{Runner: runner, CommitReader: cr, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	stack := config.Stack{Name: "gitea"}
	state := &persistedState{
		Stacks:             map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
		Images:             map[string]serviceImageByName{},
		LastDeployedCommit: "old-sha",
	}

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if successEvt == nil {
		t.Fatal("expected success event")
	}
	if successEvt.Diffs == nil {
		t.Fatal("expected diffs in success event")
	}
	if !strings.Contains(successEvt.Diffs["gitea/docker-compose.yml"], "nginx:1.25") {
		t.Error("expected diff content in success event")
	}
	if len(successEvt.Commits) != 1 || successEvt.Commits[0].Subject != "feat: bump gitea image" {
		t.Errorf("expected commit metadata in success event, got %+v", successEvt.Commits)
	}
}

func TestDeployStack_SuccessEventNamesChangedServiceVersions(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.27"))

	runner := &recordingRunner{}
	var successEvt *events.DeployEvent
	d := New(Config{Runner: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	stack := config.Stack{Name: "gitea"}
	state := &persistedState{
		Stacks: map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
		// Previously deployed image differs, so the deploy reports old → new.
		Images: map[string]serviceImageByName{"gitea": {"app": "nginx:1.25"}},
	}

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if successEvt == nil {
		t.Fatal("expected success event")
	}
	want := []events.ServiceImageChange{{Service: "app", Old: "nginx:1.25", New: "nginx:1.27"}}
	if !reflect.DeepEqual(successEvt.ImageChanges, want) {
		t.Errorf("success event ImageChanges = %+v, want %+v", successEvt.ImageChanges, want)
	}
}

// outputRunningImage answers runningImages' `ps` (reference) and `images` (image id) reads for service app in container stack-app-1.
func outputRunningImage(ref, id string) func(int, []string) ([]byte, error) {
	const container = "stack-app-1"
	return func(_ int, args []string) ([]byte, error) {
		switch {
		case slices.Contains(args, "ps"):
			return fmt.Appendf(nil, `[{"Service":"app","Name":%q,"Image":%q}]`, container, ref), nil
		case slices.Contains(args, "images"):
			return fmt.Appendf(nil, `[{"ContainerName":%q,"ID":%q}]`, container, id), nil
		}
		return nil, nil
	}
}

// A floating tag keeps its compose reference across a re-pull; only the running images show the move.
func TestDeployStack_SuccessEventReportsMovedFloatingTag(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "cloud")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nextcloud:34-ghostscript"))

	runner := &recordingRunner{outputFn: outputRunningImage("nextcloud:34-ghostscript", "sha256:9f8e7d6c5b4a0011")}
	var successEvt *events.DeployEvent
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	state := &persistedState{
		Stacks: map[string]stackFileHashes{"cloud": {"old": "oldhash"}},
		// The compose reference is unchanged — only the image behind the tag moved.
		Images:        map[string]serviceImageByName{"cloud": {"app": "nextcloud:34-ghostscript"}},
		RunningImages: map[string]serviceImageByName{"cloud": {"app": "nextcloud:34-ghostscript@a1b2c3d4e5f6"}},
	}

	if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "cloud"}, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if successEvt == nil {
		t.Fatal("expected success event")
	}
	want := []events.ServiceImageChange{
		{Service: "app", Old: "nextcloud:34-ghostscript@a1b2c3d4e5f6", New: "nextcloud:34-ghostscript@9f8e7d6c5b4a"},
	}
	if !reflect.DeepEqual(successEvt.ImageChanges, want) {
		t.Errorf("success event ImageChanges = %+v, want %+v", successEvt.ImageChanges, want)
	}
	// The next deploy measures against what this one left running.
	if got := state.runningImagesFor("cloud")["app"]; got != "nextcloud:34-ghostscript@9f8e7d6c5b4a" {
		t.Errorf("recorded running image = %q, want the version just deployed", got)
	}
}

func TestDeployStack_WithoutRunningBaselineKeepsComposeReferenceDelta(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.27"))

	runner := &recordingRunner{outputFn: outputRunningImage("nginx:1.27", "sha256:9f8e7d6c5b4a0011")}
	var successEvt *events.DeployEvent
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	// No running_images yet (first deploy after an upgrade): every service would read as newly added.
	state := &persistedState{
		Stacks: map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
		Images: map[string]serviceImageByName{"gitea": {"app": "nginx:1.25"}},
	}

	if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "gitea"}, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if successEvt == nil {
		t.Fatal("expected success event")
	}
	want := []events.ServiceImageChange{{Service: "app", Old: "nginx:1.25", New: "nginx:1.27"}}
	if !reflect.DeepEqual(successEvt.ImageChanges, want) {
		t.Errorf("success event ImageChanges = %+v, want the compose-reference delta %+v", successEvt.ImageChanges, want)
	}
	// This deploy's read becomes the next one's baseline.
	if got := state.runningImagesFor("gitea")["app"]; got != "nginx:1.27@9f8e7d6c5b4a" {
		t.Errorf("recorded running image = %q, want this deploy's read", got)
	}
}

func TestDeployStack_FailedRunningImageReadKeepsPreviousBaseline(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.27"))

	runner := &recordingRunner{outputFn: func(_ int, _ []string) ([]byte, error) { return nil, errFakeOutput }}
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir()})

	state := &persistedState{
		Stacks:        map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
		Images:        map[string]serviceImageByName{"gitea": {"app": "nginx:1.25"}},
		RunningImages: map[string]serviceImageByName{"gitea": {"app": "nginx:1.25@a1b2c3d4e5f6"}},
	}

	if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "gitea"}, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Clearing it would cost the next deploy its version delta; the next successful read corrects it.
	if got := state.runningImagesFor("gitea")["app"]; got != "nginx:1.25@a1b2c3d4e5f6" {
		t.Errorf("recorded running image = %q, want the previous baseline kept", got)
	}
}

// A service with no container (inactive profile, scale zero) is not listed by `ps` and must not be reported removed.
func TestDeployStack_ServiceWithoutContainerIsNotReportedRemoved(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "cloud")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// worker is declared but has no container: `ps` below reports only app.
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"),
		composeWithImage("nginx:1.27")+"  worker:\n    image: acme/worker:1.0\n    profiles: [batch]\n")

	runner := &recordingRunner{outputFn: outputRunningImage("nginx:1.27", "sha256:9f8e7d6c5b4a0011")}
	var successEvt *events.DeployEvent
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	state := &persistedState{
		Stacks: map[string]stackFileHashes{"cloud": {"old": "oldhash"}},
		Images: map[string]serviceImageByName{"cloud": {"app": "nginx:1.25", "worker": "acme/worker:1.0"}},
		RunningImages: map[string]serviceImageByName{"cloud": {
			"app":    "nginx:1.25@a1b2c3d4e5f6",
			"worker": "acme/worker:1.0@c0ffee000000",
		}},
	}

	if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "cloud"}, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if successEvt == nil {
		t.Fatal("expected success event")
	}
	want := []events.ServiceImageChange{
		{Service: "app", Old: "nginx:1.25@a1b2c3d4e5f6", New: "nginx:1.27@9f8e7d6c5b4a"},
	}
	if !reflect.DeepEqual(successEvt.ImageChanges, want) {
		t.Errorf("success event ImageChanges = %+v, want only the app change (worker is not removed): %+v",
			successEvt.ImageChanges, want)
	}
}

func TestDeployStack_SuccessEventMarksTheHealthGate(t *testing.T) {
	tests := []struct {
		name    string
		compose string
		want    bool
	}{
		// The gate is inferred from a compose healthcheck (ADR-0046).
		{name: "gated", compose: composeWithHealthcheck("nginx:1.27"), want: true},
		{name: "ungated", compose: composeWithImage("nginx:1.27"), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			baseDir := t.TempDir()
			stackDir := filepath.Join(baseDir, "gitea")
			if err := os.MkdirAll(stackDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), tc.compose)

			var successEvt *events.DeployEvent
			runner := &recordingRunner{}
			d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
				if e.Status == events.StatusSuccess {
					successEvt = &e
				}
			}})

			state := &persistedState{
				Stacks: map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
				Images: map[string]serviceImageByName{"gitea": {"app": "nginx:1.25"}},
			}
			if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "gitea"}, baseDir, "", nil, state); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if successEvt == nil {
				t.Fatal("expected success event")
			}
			if successEvt.HealthGated != tc.want {
				t.Errorf("success event HealthGated = %v, want %v", successEvt.HealthGated, tc.want)
			}
		})
	}
}

func TestDeployStack_UnparseableComposeReportsNoImageRemovals(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Invalid YAML leaves currentImages nil: the image diff is skipped instead of reporting every prior service removed.
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), "services: [this is not valid compose")

	runner := &recordingRunner{}
	var terminalEvt *events.DeployEvent
	d := New(Config{Runner: runner, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess || e.Status == events.StatusFailed {
			terminalEvt = &e
		}
	}})

	stack := config.Stack{Name: "gitea"}
	state := &persistedState{
		Stacks: map[string]stackFileHashes{"gitea": {"old": "oldhash"}},
		// A previously deployed image exists; the naive diff would report it removed.
		Images: map[string]serviceImageByName{"gitea": {"app": "nginx:1.25"}},
	}

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if terminalEvt == nil {
		t.Fatal("expected a terminal event")
	}
	if len(terminalEvt.ImageChanges) != 0 {
		t.Errorf("expected no image changes when compose failed to parse, got %+v", terminalEvt.ImageChanges)
	}
}

func TestRebuildNixOS_SuccessEventIncludesDiffs(t *testing.T) {
	baseDir := t.TempDir()
	nixFile := filepath.Join(baseDir, "configuration.nix")
	writeFile(t, nixFile, "{ services.foo.enable = true; }")

	cr := &fakeCommitReader{
		diffs: map[string]string{
			nixFile: "+  services.foo.enable = true;\n",
		},
	}
	var successEvt *events.DeployEvent
	nixRunner := &recordingRunner{}
	d := New(Config{Runner: nixRunner, Outputter: nixRunner, CommitReader: cr, RepoDir: baseDir, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey && e.Status == events.StatusSuccess {
			successEvt = &e
		}
	}})

	state := newEmptyState()
	state.LastDeployedCommit = "old-sha"

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	if ok := d.rebuildNixOSIfChanged(context.Background(), cfg, state); !ok {
		t.Fatal("expected nixos-rebuild to succeed")
	}
	if successEvt == nil {
		t.Fatal("expected a _nixos success event")
	}
	if successEvt.Diffs == nil {
		t.Fatal("expected diffs in the _nixos success event, got nil")
	}
	if !strings.Contains(successEvt.Diffs["configuration.nix"], "services.foo.enable") {
		t.Errorf("expected nix diff content in the _nixos success event, got %q", successEvt.Diffs["configuration.nix"])
	}
}

func TestDeployStack_LogsEventIDForDiffLookupOnSuccess(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	runner := &recordingRunner{}
	var successID int64
	d := New(Config{Runner: runner, EventSink: func(e events.DeployEvent) {
		if e.Status == events.StatusSuccess {
			successID = e.ID
		}
	}})

	stack := config.Stack{Name: "gitea"}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if successID == 0 {
		t.Fatal("expected a success event with an ID")
	}
	want := fmt.Sprintf("event_id=%d", successID)
	found := false
	for _, line := range strings.Split(logBuf.String(), "\n") {
		if strings.Contains(line, "deploy complete") && strings.Contains(line, want) {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'deploy complete' log line with %s, got:\n%s", want, logBuf.String())
	}
}

func TestDeployStack_LogsNoEventIDWithoutSink(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	d := newDeployerWithRunner(&recordingRunner{})

	if err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "gitea"}, baseDir, "", nil, newEmptyState()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(logBuf.String(), "event_id=") {
		t.Errorf("expected no event_id attr without an event sink, got:\n%s", logBuf.String())
	}
}

// --- the run an event belongs to ---

// newRunFixture builds a Deployer over two never-deployed stacks, collecting its events.
func newRunFixture(t *testing.T, clock *testClock) (*Deployer, *config.Config, *[]events.DeployEvent) {
	t.Helper()
	baseDir := t.TempDir()
	for _, name := range []string{"gitea", "mealie"} {
		if err := os.MkdirAll(filepath.Join(baseDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(baseDir, name, "docker-compose.yml"), composeWithImage("nginx:1.25"))
	}
	runner := &recordingRunner{}
	emitted := &[]events.DeployEvent{}
	d := New(Config{Runner: runner, Outputter: runner, CommitReader: &fakeCommitReader{}, RepoDir: baseDir, StateDir: t.TempDir(), Now: clock.Now,
		EventSink: func(e events.DeployEvent) { *emitted = append(*emitted, e) }})
	cfg := &config.Config{StacksBaseDir: baseDir, Stacks: []config.Stack{{Name: "gitea"}, {Name: "mealie"}}}
	return d, cfg, emitted
}

func TestEmit_CarriesRunAndHead(t *testing.T) {
	clock := newTestClock()
	d, cfg, emitted := newRunFixture(t, clock)

	d.DeployAllStacks(context.Background(), cfg)

	if len(*emitted) != 4 {
		t.Fatalf("expected deploying and success for two stacks, got %+v", *emitted)
	}
	for _, e := range *emitted {
		if e.Run != clock.Now().UnixMilli() || e.Head != "abc123" {
			t.Errorf("%s %s: run = %d, head = %q, want %d, \"abc123\"", e.Stack, e.Status, e.Run, e.Head, clock.Now().UnixMilli())
		}
	}
}

func TestEmit_TwoRunsDiffer(t *testing.T) {
	clock := newTestClock()
	d, cfg, emitted := newRunFixture(t, clock)

	d.DeployAllStacks(context.Background(), cfg)
	first := len(*emitted)
	d.DeployAllStacks(context.Background(), cfg)

	if len(*emitted) <= first {
		t.Fatalf("expected the second run to emit something, got %+v", *emitted)
	}
	want := clock.Now().UnixMilli()
	for i, e := range *emitted {
		run := want
		if i >= first {
			run = want + 1
		}
		if e.Run != run {
			t.Errorf("event %d (%s %s): run = %d, want %d", i, e.Stack, e.Status, e.Run, run)
		}
	}
}

func TestHealEvents_HaveNoRun(t *testing.T) {
	d, _, emitted := newRunFixture(t, newTestClock())
	d.beginRun(context.Background())

	d.EmitHealed("gitea", 0, nil)
	d.EmitHealExhausted("gitea")

	if len(*emitted) != 2 {
		t.Fatalf("expected a healed and a heal_exhausted event, got %+v", *emitted)
	}
	for _, e := range *emitted {
		if e.Run != 0 || e.Head != "" {
			t.Errorf("%s: run = %d, head = %q, want neither", e.Status, e.Run, e.Head)
		}
	}
}

// headlessCommitReader cannot read HEAD.
type headlessCommitReader struct{ fakeCommitReader }

func (*headlessCommitReader) HeadCommitSHA(context.Context) (string, error) {
	return "", errors.New("not a git repository")
}

func TestEmit_AnUnreadableHeadKeepsTheRun(t *testing.T) {
	clock := newTestClock()
	d, cfg, emitted := newRunFixture(t, clock)
	d.commitReader = &headlessCommitReader{}

	d.DeployAllStacks(context.Background(), cfg)

	if len(*emitted) != 4 {
		t.Fatalf("expected deploying and success for two stacks, got %+v", *emitted)
	}
	for _, e := range *emitted {
		if e.Run != clock.Now().UnixMilli() || e.Head != "" {
			t.Errorf("%s %s: run = %d, head = %q, want %d and no head", e.Stack, e.Status, e.Run, e.Head, clock.Now().UnixMilli())
		}
	}
}
