package events

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// captureLogs routes slog into a buffer so a warning is an assertable signal.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestHistory_SaveLeavesOnlyHistoryFile(t *testing.T) {
	dir := t.TempDir()
	h := NewHistory(dir)

	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != historyFileName {
		t.Errorf("expected only %s in state dir, got %v", historyFileName, entries)
	}
}

func TestHistory_AddAndRetrieve(t *testing.T) {
	h := NewHistory("")

	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})
	h.Add(DeployEvent{ID: 2, Stack: "traefik", Status: StatusFailed})

	events := h.Events()
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].ID != 1 || events[1].ID != 2 {
		t.Errorf("events not in expected order: %+v", events)
	}
}

func TestHistory_TrimsToMaxSize(t *testing.T) {
	h := NewHistory("")

	for i := range 150 {
		h.Add(DeployEvent{ID: int64(i + 1), Stack: "test"})
	}

	events := h.Events()
	if len(events) != maxHistorySize {
		t.Errorf("expected %d events, got %d", maxHistorySize, len(events))
	}
	// Oldest should be event 51 (150 - 100 + 1).
	if events[0].ID != 51 {
		t.Errorf("expected oldest event ID 51, got %d", events[0].ID)
	}
}

func TestHistory_EventsAfterID(t *testing.T) {
	h := NewHistory("")

	for i := range 5 {
		h.Add(DeployEvent{ID: int64(i + 1), Stack: "test"})
	}

	after := h.EventsAfterID(3)
	if len(after) != 2 {
		t.Fatalf("expected 2 events after ID 3, got %d", len(after))
	}
	if after[0].ID != 4 || after[1].ID != 5 {
		t.Errorf("unexpected events: %+v", after)
	}
}

func TestHistory_EventsAfterID_ReturnsEmpty(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{ID: 1, Stack: "test"})

	after := h.EventsAfterID(999)
	if len(after) != 0 {
		t.Errorf("expected no events after ID 999, got %d", len(after))
	}
}

func TestHistory_MaxEventID(t *testing.T) {
	h := NewHistory("")

	if h.MaxEventID() != 0 {
		t.Errorf("expected 0 for empty history, got %d", h.MaxEventID())
	}

	h.Add(DeployEvent{ID: 10, Stack: "a"})
	h.Add(DeployEvent{ID: 5, Stack: "b"})
	h.Add(DeployEvent{ID: 20, Stack: "c"})

	if h.MaxEventID() != 20 {
		t.Errorf("expected max ID 20, got %d", h.MaxEventID())
	}
}

func TestHistory_PersistsToDisk(t *testing.T) {
	dir := t.TempDir()

	h1 := NewHistory(dir)
	h1.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess, Timestamp: time.Now()})
	h1.Add(DeployEvent{ID: 2, Stack: "traefik", Status: StatusFailed, Error: "timeout"})

	// Load from same directory — should recover events.
	h2 := NewHistory(dir)
	events := h2.Events()
	if len(events) != 2 {
		t.Fatalf("expected 2 persisted events, got %d", len(events))
	}
	if events[0].Stack != "gitea" || events[1].Stack != "traefik" {
		t.Errorf("unexpected persisted events: %+v", events)
	}
	if events[1].Error != "timeout" {
		t.Errorf("expected error 'timeout', got %q", events[1].Error)
	}
}

func TestHistory_MaxEventID_FromDisk(t *testing.T) {
	dir := t.TempDir()

	h1 := NewHistory(dir)
	h1.Add(DeployEvent{ID: 42, Stack: "test"})

	h2 := NewHistory(dir)
	if h2.MaxEventID() != 42 {
		t.Errorf("expected max ID 42 from disk, got %d", h2.MaxEventID())
	}
}

func TestHistory_EmptyDirNoPersistence(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{ID: 1, Stack: "test"})
	// No crash, no file written.
	if len(h.Events()) != 1 {
		t.Error("expected 1 event in memory-only history")
	}
}

func TestHistory_MissingFileIsOK(t *testing.T) {
	dir := t.TempDir()
	// No file exists — should load fine with empty history.
	h := NewHistory(filepath.Join(dir, "subdir"))
	if len(h.Events()) != 0 {
		t.Error("expected empty history for non-existent file")
	}
}

func TestHistory_AddWarnsWhenSaveFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: the directory mode below would not deny the write")
	}
	dir := t.TempDir()
	h := NewHistory(dir)

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Errorf("restoring the directory mode: %v", err)
		}
	})

	buf := captureLogs(t)
	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})

	if !strings.Contains(buf.String(), "persist deploy history failed") {
		t.Errorf("expected a warning about the failed save, got logs: %q", buf.String())
	}
	if len(h.Events()) != 1 {
		t.Error("the event must still be kept in memory despite the failed save")
	}
}

// A corrupt file warns (positive control); a missing first-run file stays silent.
func TestNewHistory_WarnsOnUnreadableFileButNotOnMissingFile(t *testing.T) {
	dir := t.TempDir()
	// A directory at the file path makes the read fail deterministically.
	if err := os.Mkdir(filepath.Join(dir, historyFileName), 0o755); err != nil {
		t.Fatal(err)
	}
	buf := captureLogs(t)
	NewHistory(dir)
	if !strings.Contains(buf.String(), "load deploy history failed") {
		t.Errorf("expected a warning about the failed load, got logs: %q", buf.String())
	}

	buf.Reset()
	NewHistory(t.TempDir())
	if buf.Len() != 0 {
		t.Errorf("a missing history file is normal on first run and must not warn, got logs: %q", buf.String())
	}
}

func TestHistory_EventByID_Found(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})
	h.Add(DeployEvent{ID: 2, Stack: "traefik", Status: StatusFailed})

	evt, ok := h.EventByID(2)
	if !ok {
		t.Fatal("expected event to be found")
	}
	if evt.Stack != "traefik" {
		t.Errorf("expected stack 'traefik', got %q", evt.Stack)
	}
}

func TestHistory_EventByID_NotFound(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{ID: 1, Stack: "gitea"})

	_, ok := h.EventByID(999)
	if ok {
		t.Error("expected event not to be found")
	}
}

func TestHistory_EventByID_WithDiffs(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{
		ID:    1,
		Stack: "gitea",
		Diffs: map[string]string{"docker-compose.yml": "+new line"},
	})

	evt, ok := h.EventByID(1)
	if !ok {
		t.Fatal("expected event to be found")
	}
	if evt.Diffs == nil || evt.Diffs["docker-compose.yml"] != "+new line" {
		t.Errorf("expected diffs to be preserved, got %v", evt.Diffs)
	}
}

func TestHistory_EventsReturnsCopy(t *testing.T) {
	h := NewHistory("")
	h.Add(DeployEvent{ID: 1, Stack: "test"})

	events := h.Events()
	events[0].Stack = "modified"

	if h.Events()[0].Stack != "test" {
		t.Error("Events() should return a copy, not a reference to internal slice")
	}
}

// --- repeated-outcome collapse (ADR-0056) ---

// repeatEvent builds a failing event for stack at id/minute with the given error.
func repeatEvent(id int64, stack, errText string, minute int) DeployEvent {
	return DeployEvent{
		ID:        id,
		Stack:     stack,
		Status:    StatusFailed,
		Error:     errText,
		Timestamp: time.Date(2026, 8, 18, 2, minute, 0, 0, time.UTC),
	}
}

func TestHistory_CollapsesRepeatedFailure(t *testing.T) {
	h := NewHistory("")
	const boom = "no stack directory /repo/modules/ryot with a docker-compose.yml"

	h.Add(repeatEvent(1, "ryot", boom, 0))
	h.Add(repeatEvent(2, "ryot", boom, 5))
	h.Add(repeatEvent(3, "ryot", boom, 10))

	got := h.Events()
	if len(got) != 1 {
		t.Fatalf("expected the repeats to collapse into 1 event, got %d: %+v", len(got), got)
	}
	e := got[0]
	if e.ID != 3 {
		t.Errorf("collapsed event should carry the newest id, got %d", e.ID)
	}
	if e.RepeatCount != 3 {
		t.Errorf("RepeatCount = %d, want 3", e.RepeatCount)
	}
	if want := time.Date(2026, 8, 18, 2, 0, 0, 0, time.UTC); !e.FirstSeen.Equal(want) {
		t.Errorf("FirstSeen = %v, want the first occurrence %v", e.FirstSeen, want)
	}
	if want := time.Date(2026, 8, 18, 2, 10, 0, 0, time.UTC); !e.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want the newest occurrence %v", e.Timestamp, want)
	}
	if e.SupersedesID != 2 {
		t.Errorf("SupersedesID = %d, want the replaced event 2", e.SupersedesID)
	}
}

func TestHistory_CollapseKeepsOtherStacksHistory(t *testing.T) {
	h := NewHistory("")
	const boom = "compose file missing"

	// The flood that pushed every other stack out of the 100-slot ring.
	for i := range 150 {
		h.Add(repeatEvent(int64(i+1), "ryot", boom, i%60))
	}
	h.Add(DeployEvent{ID: 1000, Stack: "gitea", Status: StatusSuccess})

	got := h.Events()
	if len(got) != 2 {
		t.Fatalf("expected 1 collapsed ryot event + 1 gitea event, got %d: %+v", len(got), got)
	}
	if got[1].Stack != "gitea" {
		t.Errorf("gitea's deploy should have survived the flood, got %+v", got)
	}
	if got[0].RepeatCount != 150 {
		t.Errorf("RepeatCount = %d, want 150", got[0].RepeatCount)
	}
}

func TestHistory_DoesNotCollapseWhenErrorChanges(t *testing.T) {
	h := NewHistory("")

	h.Add(repeatEvent(1, "ryot", "compose file missing", 0))
	h.Add(repeatEvent(2, "ryot", "port 8080 already allocated", 5))

	if got := h.Events(); len(got) != 2 {
		t.Fatalf("a different error is a different incident; want 2 events, got %d: %+v", len(got), got)
	}
}

func TestHistory_DoesNotCollapseSuccess(t *testing.T) {
	h := NewHistory("")

	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})
	h.Add(DeployEvent{ID: 2, Stack: "gitea", Status: StatusSuccess})

	if got := h.Events(); len(got) != 2 {
		t.Fatalf("successive deploys are distinct outcomes; want 2 events, got %d: %+v", len(got), got)
	}
}

func TestHistory_DoesNotCollapseAcrossAnotherOutcome(t *testing.T) {
	h := NewHistory("")
	const boom = "compose file missing"

	h.Add(repeatEvent(1, "ryot", boom, 0))
	h.Add(DeployEvent{ID: 2, Stack: "ryot", Status: StatusSuccess})
	h.Add(repeatEvent(3, "ryot", boom, 10))

	got := h.Events()
	if len(got) != 3 {
		t.Fatalf("the failure recurred after a success — a new incident; want 3 events, got %d: %+v", len(got), got)
	}
	if got[2].RepeatCount != 0 {
		t.Errorf("the recurrence starts a fresh count, got RepeatCount = %d", got[2].RepeatCount)
	}
}

func TestHistory_CollapsedRepeatIsDeliveredOnReconnect(t *testing.T) {
	h := NewHistory("")
	const boom = "compose file missing"

	h.Add(repeatEvent(1, "ryot", boom, 0))
	h.Add(repeatEvent(2, "ryot", boom, 5))

	after := h.EventsAfterID(1)
	if len(after) != 1 || after[0].ID != 2 || after[0].RepeatCount != 2 {
		t.Fatalf("EventsAfterID(1) should replay the collapsed repeat, got %+v", after)
	}
}

func TestHistory_LoadCollapsesExistingRepeats(t *testing.T) {
	dir := t.TempDir()
	const boom = "compose file missing"

	h := NewHistory(dir)
	h.Add(DeployEvent{ID: 1, Stack: "gitea", Status: StatusSuccess})
	// Write the flood past the collapse by going straight at the slice.
	h.mu.Lock()
	for i := range 20 {
		h.events = append(h.events, repeatEvent(int64(i+2), "ryot", boom, i))
	}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	h.mu.Unlock()

	reloaded := NewHistory(dir)
	got := reloaded.Events()
	if len(got) != 2 {
		t.Fatalf("expected gitea + 1 collapsed ryot event after load, got %d: %+v", len(got), got)
	}
	if got[1].RepeatCount != 20 {
		t.Errorf("RepeatCount = %d, want 20", got[1].RepeatCount)
	}
	if got[1].ID != 21 {
		t.Errorf("collapsed event should keep the newest id 21, got %d", got[1].ID)
	}
}

// Each reconcile emits deploying first, so the collapse must look past in-progress phases.
func TestHistory_CollapsesAcrossTheDeployingEventBetweenRepeats(t *testing.T) {
	h := NewHistory("")
	const boom = "docker compose up: exit status 1"

	h.Add(DeployEvent{ID: 1, Stack: "wiki", Status: StatusDeploying})
	h.Add(repeatEvent(2, "wiki", boom, 0))
	h.Add(DeployEvent{ID: 3, Stack: "wiki", Status: StatusDeploying})
	h.Add(repeatEvent(4, "wiki", boom, 5))
	h.Add(DeployEvent{ID: 5, Stack: "wiki", Status: StatusDeploying})
	h.Add(repeatEvent(6, "wiki", boom, 10))

	got := h.Events()
	// The first deploying stays: it belongs to the run that first failed.
	if len(got) != 2 {
		t.Fatalf("want the first deploying + one collapsed failure, got %d: %+v", len(got), got)
	}
	if got[0].Status != StatusDeploying || got[1].RepeatCount != 3 {
		t.Fatalf("unexpected shape: %+v", got)
	}
	if got[1].SupersedesID != 4 {
		t.Errorf("SupersedesID = %d, want the replaced terminal event 4", got[1].SupersedesID)
	}
}

func TestHistory_CollapseKeepsInterleavedOtherStacks(t *testing.T) {
	h := NewHistory("")
	const boom = "docker compose up: exit status 1"

	h.Add(repeatEvent(1, "wiki", boom, 0))
	h.Add(DeployEvent{ID: 2, Stack: "gitea", Status: StatusDeploying})
	h.Add(DeployEvent{ID: 3, Stack: "gitea", Status: StatusSuccess})
	h.Add(DeployEvent{ID: 4, Stack: "wiki", Status: StatusDeploying})
	h.Add(repeatEvent(5, "wiki", boom, 5))

	got := h.Events()
	if len(got) != 3 {
		t.Fatalf("want gitea's two events + one collapsed wiki failure, got %d: %+v", len(got), got)
	}
	if got[0].ID != 2 || got[1].ID != 3 {
		t.Errorf("gitea's events must survive untouched and in order, got %+v", got)
	}
	if got[2].Stack != "wiki" || got[2].RepeatCount != 2 {
		t.Errorf("want the collapsed wiki failure last, got %+v", got[2])
	}
}

func TestStatusClassification(t *testing.T) {
	tests := []struct {
		status     Status
		terminal   bool
		repeatable bool
	}{
		{StatusDeploying, false, false},
		{StatusQueued, false, false},
		{StatusBlocked, false, false},
		{StatusHeld, false, false},
		{StatusSkipped, false, false},
		{StatusSuccess, true, false},
		{StatusHealed, true, false},
		{StatusRemoved, true, false},
		{StatusFailed, true, true},
		{StatusRolledBack, true, true},
		{StatusRolledBackUnhealthy, true, true},
		{StatusHealExhausted, true, true},
	}
	for _, tc := range tests {
		t.Run(string(tc.status), func(t *testing.T) {
			if got := Terminal(tc.status); got != tc.terminal {
				t.Errorf("Terminal(%s) = %t, want %t", tc.status, got, tc.terminal)
			}
			if got := Repeatable(tc.status); got != tc.repeatable {
				t.Errorf("Repeatable(%s) = %t, want %t", tc.status, got, tc.repeatable)
			}
		})
	}
}

func countingHistory(t *testing.T) (*History, *int) {
	t.Helper()
	h := NewHistory(t.TempDir())
	writes := 0
	inner := h.write
	h.write = func(p string, d []byte) error { writes++; return inner(p, d) }
	return h, &writes
}

func TestHistory_InFlightEventsCauseNoWrite(t *testing.T) {
	h, writes := countingHistory(t)
	h.Add(DeployEvent{ID: 1, Stack: "a", Status: StatusDeploying})
	h.Add(DeployEvent{ID: 2, Stack: "a", Status: StatusDeploying})
	if *writes != 0 {
		t.Fatalf("in-flight events wrote %d times, want 0", *writes)
	}
	if got := len(h.Events()); got != 2 {
		t.Errorf("in-flight events must stay in memory, got %d", got)
	}
}

func TestHistory_TerminalEventPersistsWithoutInFlight(t *testing.T) {
	h, writes := countingHistory(t)
	h.Add(DeployEvent{ID: 1, Stack: "a", Status: StatusDeploying})
	h.Add(DeployEvent{ID: 2, Stack: "a", Status: StatusSuccess})
	if *writes != 1 {
		t.Fatalf("terminal event wrote %d times, want 1", *writes)
	}
	got := NewHistory(filepath.Dir(h.filePath)).Events()
	if len(got) != 1 || got[0].ID != 2 {
		t.Errorf("reloaded %+v, want only the terminal event 2", got)
	}
}

// runEvent is an event of one run about the change whose newest commit is commit.
func runEvent(id int64, status Status, commit string, run int64, head string) DeployEvent {
	return DeployEvent{
		ID: id, Stack: "web", Status: status, Run: run, Head: head,
		ChangedFiles: []string{"web/docker-compose.yml"},
		Commits:      []CommitInfo{{SHA: commit}},
	}
}

func TestHistory_ARepeatedDeferralReplacesTheEarlierOneAndKeepsItsRun(t *testing.T) {
	for _, status := range []Status{StatusQueued, StatusBlocked} {
		t.Run(string(status), func(t *testing.T) {
			h := NewHistory("")
			h.Add(runEvent(1, status, "c1", 100, "head1"))

			stored := h.Add(runEvent(2, status, "c1", 200, "head2"))

			got := h.Events()
			if len(got) != 1 {
				t.Fatalf("expected the repeat to replace the earlier event, got %+v", got)
			}
			e := got[0]
			if e.ID != 2 || e.Run != 100 || e.Head != "head1" || e.SupersedesID != 1 || e.RepeatCount != 0 {
				t.Errorf("got id %d run %d head %q supersedes %d count %d, want 2 100 head1 1 0", e.ID, e.Run, e.Head, e.SupersedesID, e.RepeatCount)
			}
			if stored.SupersedesID != 1 || stored.Run != 100 {
				t.Errorf("the returned event is not the stored one: %+v", stored)
			}

			h.Add(runEvent(3, status, "c2", 300, "head3"))

			got = h.Events()
			if len(got) != 2 {
				t.Fatalf("expected a newer commit to be an event of its own, got %+v", got)
			}
			if got[1].Run != 300 || got[1].Head != "head3" || got[1].SupersedesID != 0 {
				t.Errorf("newer commit: run %d head %q supersedes %d, want 300 head3 0", got[1].Run, got[1].Head, got[1].SupersedesID)
			}
		})
	}
}

func TestHistory_ARepeatedFailureOfTheSameChangeKeepsRunAndHead(t *testing.T) {
	h := NewHistory("")
	h.Add(runEvent(1, StatusFailed, "c1", 100, "head1"))

	same := h.Add(runEvent(2, StatusFailed, "c1", 200, "head2"))

	if same.Run != 100 || same.Head != "head1" || same.RepeatCount != 2 {
		t.Errorf("same change: run %d head %q count %d, want 100 head1 2", same.Run, same.Head, same.RepeatCount)
	}

	newer := h.Add(runEvent(3, StatusFailed, "c2", 300, "head3"))

	if newer.Run != 300 || newer.Head != "head3" || newer.RepeatCount != 3 {
		t.Errorf("newer commit: run %d head %q count %d, want 300 head3 3", newer.Run, newer.Head, newer.RepeatCount)
	}
}

func TestHistory_LoadsAFileWrittenWithoutRunAndHead(t *testing.T) {
	dir := t.TempDir()
	old := "- id: 7\n  timestamp: 2026-08-18T02:00:00Z\n  stack: web\n  status: success\n  changed_files:\n    - web/docker-compose.yml\n"
	if err := os.WriteFile(filepath.Join(dir, historyFileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	got := NewHistory(dir).Events()

	want := []DeployEvent{{
		ID: 7, Timestamp: time.Date(2026, 8, 18, 2, 0, 0, 0, time.UTC), Stack: "web", Status: StatusSuccess,
		ChangedFiles: []string{"web/docker-compose.yml"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// The deployer lists changed files from a map, so their order differs between runs.
func TestHistory_ARepeatIsTheSameChangeInAnyFileOrder(t *testing.T) {
	for _, status := range []Status{StatusQueued, StatusBlocked, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			h := NewHistory("")
			first := runEvent(1, status, "c1", 100, "head1")
			first.ChangedFiles = []string{"web/docker-compose.yml", "web/app.env", "web/conf"}
			second := runEvent(2, status, "c1", 200, "head2")
			second.ChangedFiles = []string{"web/conf", "web/docker-compose.yml", "web/app.env"}
			h.Add(first)

			stored := h.Add(second)

			if got := h.Events(); len(got) != 1 {
				t.Fatalf("expected one event, got %+v", got)
			}
			if stored.Run != 100 || stored.Head != "head1" {
				t.Errorf("run %d head %q, want 100 head1", stored.Run, stored.Head)
			}
			if want := []string{"web/conf", "web/docker-compose.yml", "web/app.env"}; !slices.Equal(stored.ChangedFiles, want) {
				t.Errorf("comparing must not reorder the event's files: %v", stored.ChangedFiles)
			}
		})
	}
}

// The limit ADR-0056 states: without a newest commit the file names alone decide.
func TestHistory_WithoutACommitTheSameFilesAreTheSameChange(t *testing.T) {
	h := NewHistory("")
	event := func(id, run int64, head string) DeployEvent {
		e := runEvent(id, StatusQueued, "", run, head)
		e.Commits = nil
		return e
	}
	h.Add(event(1, 100, "head1"))

	stored := h.Add(event(2, 200, "head2"))

	if stored.Run != 100 || stored.Head != "head1" || stored.SupersedesID != 1 {
		t.Errorf("run %d head %q supersedes %d, want 100 head1 1", stored.Run, stored.Head, stored.SupersedesID)
	}
}
