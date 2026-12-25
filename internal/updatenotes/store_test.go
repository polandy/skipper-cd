package updatenotes

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStore_RoundTripsThroughTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-notes.yaml")
	if got := OpenStore(path).All(); len(got) != 0 {
		t.Fatalf("All of a missing file = %v, want none", got)
	}
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	rec := Record{
		Stack: "web", Service: "app", Image: "ghcr.io/o/r", Running: "1.0.0", Target: "2.0.0",
		Level: "major", State: StateNotRead, BuiltAt: at, ReadAt: at, Seconds: 1.5, Model: "m", FetchOwed: true,
		Steps:    []Step{{ID: "a", When: WhenBefore, Text: "t", Origin: OriginRule, Backup: true}},
		Done:     []string{"a"},
		Releases: []ReleaseRef{{Tag: "2.0.0", URL: "https://example.org/r", Words: []string{"breaking"}, Cut: true}},
		Dropped:  []Dropped{{Text: "d", Reason: "r"}},
	}
	second := Record{Stack: "db", Service: "pg", State: StateTodo}
	s := OpenStore(path)
	for _, r := range []Record{rec, second} {
		if err := s.Put(r); err != nil {
			t.Fatal(err)
		}
	}

	reopened := OpenStore(path)
	got, ok := reopened.Get("web", "app")
	if !ok || !reflect.DeepEqual(got, rec) {
		t.Errorf("Get = %+v, %v\nwant %+v", got, ok, rec)
	}
	if all := reopened.All(); len(all) != 2 || all[0].Stack != "db" || all[1].Stack != "web" {
		t.Errorf("All = %+v, want db before web", all)
	}
	// A caller's change does not reach the store.
	got.Done[0], got.Releases[0].Words[0] = "x", "x"
	if again, _ := reopened.Get("web", "app"); again.Done[0] != "a" || again.Releases[0].Words[0] != "breaking" {
		t.Errorf("stored record was changed through a returned one: %+v", again)
	}

	if err := reopened.Keep(map[string]bool{Key("db", "pg"): true}); err != nil {
		t.Fatal(err)
	}
	if all := OpenStore(path).All(); len(all) != 1 || all[0].Stack != "db" {
		t.Errorf("All after Keep = %+v, want only db", all)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "version: 1\n") {
		t.Errorf("file = %q, %v, want it to start with version: 1", data, err)
	}
}

func TestStore_UnreadableFileStartsEmpty(t *testing.T) {
	cases := map[string]struct{ content, reason string }{
		"not yaml":       {"records: [", "yaml:"},
		"higher version": {"version: 2\nrecords:\n  - {stack: a, service: b}\n", "version 2 is newer than 1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			defer slog.SetDefault(previous)
			path := filepath.Join(t.TempDir(), "update-notes.yaml")
			if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			s := OpenStore(path)
			if got := s.All(); len(got) != 0 {
				t.Errorf("All = %+v, want none", got)
			}
			for _, want := range []string{"update notes state unreadable, starting empty", path, c.reason} {
				if !strings.Contains(log.String(), want) {
					t.Errorf("log %q lacks %q", log.String(), want)
				}
			}
			if err := s.Put(Record{Stack: "s", Service: "a"}); err != nil {
				t.Fatal(err)
			}
			if got := OpenStore(path).All(); len(got) != 1 {
				t.Errorf("All after Put = %+v, want the one record", got)
			}
		})
	}
}

func TestStore_SecretsAreMaskedBeforeStoring(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-notes.yaml")
	const secret = "hunter2"
	leak := "set DB_PASSWORD=" + secret
	rec := Record{
		Stack: "s", Service: "a", Level: leak, Rule: leak, Line: leak, Stop: leak, Why: leak, Model: leak,
		Steps:    []Step{{Text: leak, Why: leak, Quote: leak, Version: leak, URL: leak, Touches: leak}},
		Releases: []ReleaseRef{{Tag: leak, URL: "https://u:" + secret + "@example.org/", Words: []string{leak}, Names: []string{leak}}},
		Dropped:  []Dropped{{Text: leak, Reason: leak}},
	}
	s := OpenStore(path)
	if err := s.Put(rec); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "DB_PASSWORD=") {
		t.Fatalf("file = %q, %v, want the stored text", data, err)
	}
	if strings.Contains(string(data), secret) {
		t.Errorf("file holds the secret:\n%s", data)
	}
	if got, _ := s.Get("s", "a"); strings.Contains(got.Steps[0].Text+got.Why+got.Releases[0].URL, secret) {
		t.Errorf("memory holds the secret: %+v", got)
	}
	if rec.Steps[0].Text != leak {
		t.Errorf("Put changed the caller's record: %q", rec.Steps[0].Text)
	}
}

func TestStore_WriteFailureKeepsMemoryAndReturnsError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := OpenStore(filepath.Join(file, "update-notes.yaml"))
	err := s.Put(Record{Stack: "s", Service: "a", State: StateTodo})
	if !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("Put = %v, want ENOTDIR", err)
	}
	if got, ok := s.Get("s", "a"); !ok || got.State != StateTodo {
		t.Errorf("Get = %+v, %v, want the record kept in memory", got, ok)
	}
	if err := s.Keep(map[string]bool{}); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("Keep = %v, want ENOTDIR", err)
	}
	if got := s.All(); len(got) != 0 {
		t.Errorf("All = %+v, want the record dropped from memory", got)
	}
}

func TestStore_UpdateMasksSecrets(t *testing.T) {
	const secret = "hunter2"
	path := filepath.Join(t.TempDir(), "update-notes.yaml")
	s := OpenStore(path)
	if err := s.Put(Record{Stack: "s", Service: "a"}); err != nil {
		t.Fatal(err)
	}

	err := s.Update("s", "a", func(r *Record) {
		r.Steps = []Step{{ID: "1", Text: "set DB_PASSWORD=" + secret, Quote: "DB_PASSWORD=" + secret}}
	})
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "DB_PASSWORD=") || strings.Contains(string(data), secret) {
		t.Errorf("file = %s, %v; want the step with the secret masked", data, err)
	}
	if got, _ := s.Get("s", "a"); strings.Contains(got.Steps[0].Text+got.Steps[0].Quote, secret) {
		t.Errorf("memory holds the secret: %+v", got.Steps)
	}
}
