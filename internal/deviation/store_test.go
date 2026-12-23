package deviation

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/fsatomic"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestStore_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deviation.yaml")
	want := map[string]Deviation{"web": {Since: at(1), RecordedAt: at(0), Items: []Item{
		{Service: "app", Kind: KindNetworks, Deployed: "a", Running: "a, b", Stays: true},
	}}}
	logged := captureLog(t)

	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}

	if got := Load(path); !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "stacks:\n") {
		t.Errorf("file = %q (%v), want a stacks map", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != fsatomic.PrivateFileMode {
		t.Errorf("mode = %v (%v), want %v", info.Mode(), err, fsatomic.PrivateFileMode)
	}
	if logged.Len() != 0 {
		t.Errorf("unexpected log: %s", logged)
	}
}

func TestStore_UnusableFileLoadsEmptyWithOneWarning(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken.yaml")
	if err := os.WriteFile(broken, []byte("stacks: [unclosed"), fsatomic.PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"broken":     broken,
		"unreadable": t.TempDir(),
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)

			got := Load(path)

			if got == nil || len(got) != 0 {
				t.Errorf("Load() = %+v, want an empty map", got)
			}
			if n := strings.Count(logged.String(), "level=WARN"); n != 1 {
				t.Errorf("warnings = %d, want 1: %s", n, logged)
			}
		})
	}
}

func TestStore_EmptyFileLoadsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deviation.yaml")
	if err := Save(path, nil); err != nil {
		t.Fatal(err)
	}

	if got := Load(path); got == nil || len(got) != 0 {
		t.Errorf("Load() = %+v, want an empty map", got)
	}
}

func TestStore_SaveReportsAFailedWrite(t *testing.T) {
	err := Save(filepath.Join(t.TempDir(), "no", "dir.yaml"), nil)

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Save() = %v, want fs.ErrNotExist", err)
	}
}

func TestLoad_AMissingFileIsSilent(t *testing.T) {
	logs := captureLog(t)

	got := Load(filepath.Join(t.TempDir(), "deviation.yaml"))

	if len(got) != 0 || logs.Len() != 0 {
		t.Errorf("got %v, logs %q; want empty and silent", got, logs)
	}
}
