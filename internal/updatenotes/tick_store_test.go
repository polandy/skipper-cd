package updatenotes

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func tickRecord() Record {
	return Record{Stack: "db", Service: "pg", Steps: []Step{{ID: "a"}, {ID: "b"}}}
}

func TestStore_SetDoneTicksAndUnticks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-notes.yaml")
	s := OpenStore(path)
	if err := s.Put(tickRecord()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   string
		done bool
		want []string
	}{
		{"b", true, []string{"b"}},
		{"b", true, []string{"b"}},
		{"a", true, []string{"b", "a"}},
		{"b", false, []string{"a"}},
		{"b", false, []string{"a"}},
	} {
		if err := s.SetDone("db", "pg", c.id, c.done); err != nil {
			t.Fatal(err)
		}
		got, _ := OpenStore(path).Get("db", "pg")
		if !slices.Equal(got.Done, c.want) {
			t.Fatalf("after %s=%t: stored done = %v, want %v", c.id, c.done, got.Done, c.want)
		}
	}
}

func TestStore_SetDoneUnknownRecord(t *testing.T) {
	s := OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))

	if err := s.SetDone("db", "pg", "a", true); !errors.Is(err, ErrUnknownRecord) {
		t.Errorf("SetDone = %v, want ErrUnknownRecord", err)
	}
	if got := s.All(); len(got) != 0 {
		t.Errorf("All = %+v, want no record created", got)
	}
}

func TestStore_SetDoneUnknownStep(t *testing.T) {
	s := OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))
	if err := s.Put(tickRecord()); err != nil {
		t.Fatal(err)
	}

	if err := s.SetDone("db", "pg", "zz", true); !errors.Is(err, ErrUnknownStep) {
		t.Errorf("SetDone = %v, want ErrUnknownStep", err)
	}
	if got, _ := s.Get("db", "pg"); len(got.Done) != 0 {
		t.Errorf("done = %v, want none", got.Done)
	}
}

func TestStore_SetDoneWriteFailureLeavesOldValue(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := OpenStore(filepath.Join(file, "update-notes.yaml"))
	rec := tickRecord()
	rec.Done = []string{"a"}
	if err := s.Put(rec); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("Put = %v, want ENOTDIR", err)
	}

	for _, c := range []struct {
		id   string
		done bool
	}{{"b", true}, {"a", false}} {
		if err := s.SetDone("db", "pg", c.id, c.done); !errors.Is(err, syscall.ENOTDIR) {
			t.Errorf("SetDone(%s) = %v, want ENOTDIR", c.id, err)
		}
		if got, _ := s.Get("db", "pg"); !slices.Equal(got.Done, []string{"a"}) {
			t.Errorf("after SetDone(%s): done = %v, want [a]", c.id, got.Done)
		}
	}
}
