package fsatomic_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/polandy/skipper-cd/internal/fsatomic"
)

func TestWriteFile_CreatesFileWithContentAndPerm(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.yaml")

	if err := fsatomic.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("content = %q, want %q", data, "hello")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("perm = %v, want 0644", info.Mode().Perm())
	}
}

func TestWriteFile_OverwritesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := fsatomic.WriteFile(path, []byte("new"), 0o644); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, _ := os.ReadFile(path)
	if string(data) != "new" {
		t.Errorf("content = %q, want %q", data, "new")
	}
}

func TestWriteFile_MissingDirReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope", "state.yaml")

	if err := fsatomic.WriteFile(path, []byte("x"), 0o644); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	// WriteFile must not create the tree: a typo'd path has to surface as an error.
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Errorf("parent directory should not have been created, stat err = %v", err)
	}
}

func TestWriteFile_RenameFailureLeavesNoTempFileBehind(t *testing.T) {
	dir := t.TempDir()
	// A non-empty directory at path makes the final rename fail.
	path := filepath.Join(dir, "state.yaml")
	if err := os.MkdirAll(filepath.Join(path, "occupied"), 0o755); err != nil {
		t.Fatal(err)
	}

	var linkErr *os.LinkError
	if err := fsatomic.WriteFile(path, []byte("x"), 0o644); !errors.As(err, &linkErr) || linkErr.Op != "rename" {
		t.Fatalf("err = %v, want a failed rename", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.yaml" {
		t.Errorf("expected the deferred cleanup to remove the temp file, got %v", entries)
	}
}

func TestWriteFile_LeavesNoTempFileBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.yaml")

	if err := fsatomic.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.yaml" {
		t.Errorf("expected only state.yaml in dir, got %v", entries)
	}
}

func TestWriteFile_FailedWriteLeavesTheExistingFileIntact(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.yaml")
	const original = "committed: true\n"
	if err := os.WriteFile(path, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}

	if os.Geteuid() == 0 {
		t.Skip("running as root: the directory mode below would not deny the write")
	}
	// A non-writable parent makes CreateTemp fail; restored so t.TempDir can clean up.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Errorf("restoring the directory mode: %v", err)
		}
	})

	if err := fsatomic.WriteFile(path, []byte("committed: false\n"), 0o640); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want fs.ErrPermission", err)
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("existing file was modified by a failed write: got %q, want %q", got, original)
	}
}

func TestWriteFile_ReplacingAnExistingFileAppliesTheRequestedMode(t *testing.T) {
	// A replace must get the requested mode, not inherit the old file's.
	dir := t.TempDir()
	path := filepath.Join(dir, "state.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o666); err != nil {
		t.Fatal(err)
	}

	if err := fsatomic.WriteFile(path, []byte("new"), fsatomic.PrivateFileMode); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != fsatomic.PrivateFileMode {
		t.Errorf("mode = %v, want %v", info.Mode().Perm(), fsatomic.PrivateFileMode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new" {
		t.Errorf("content = %q, want %q", data, "new")
	}
}

// A write+exec, no-read directory makes the directory fsync fail after the rename.
func TestWriteFile_DirectorySyncFailureIsReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: the directory mode below would not deny the open")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "state.yaml")
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Errorf("restoring the directory mode: %v", err)
		}
	})

	if err := fsatomic.WriteFile(path, []byte("new"), 0o640); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want fs.ErrPermission", err)
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.yaml" {
		t.Errorf("expected only the renamed state.yaml in dir, got %v", entries)
	}
}

// A temp file in the default temp directory would make the rename fail across file systems.
func TestWriteFile_DoesNotUseTheDefaultTempDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.yaml")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	if err := fsatomic.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile needs the default temp directory: %v", err)
	}
}
