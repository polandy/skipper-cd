// Package fsatomic writes files atomically and durably (temp file, fsync, rename, directory fsync).
package fsatomic

import (
	"errors"
	"os"
	"path/filepath"
)

// PrivateFileMode keeps persisted state files out of reach of other users.
const PrivateFileMode os.FileMode = 0o640

// PrivateDirMode stops other users from listing a directory of private files.
const PrivateDirMode os.FileMode = 0o750

// tempFile is the part of *os.File the temp-file half of WriteFile uses.
type tempFile interface {
	Name() string
	Write(b []byte) (int, error)
	Chmod(mode os.FileMode) error
	Sync() error
	Close() error
}

// syncCloser is the part of *os.File the directory fsync uses.
type syncCloser interface {
	Sync() error
	Close() error
}

// fileSystem is the seam tests use to inject failures (ENOSPC, EIO) a temp directory cannot produce.
type fileSystem struct {
	createTemp func(dir, pattern string) (tempFile, error)
	rename     func(oldpath, newpath string) error
	openDir    func(name string) (syncCloser, error)
}

var osFileSystem = fileSystem{
	createTemp: func(dir, pattern string) (tempFile, error) { return os.CreateTemp(dir, pattern) },
	rename:     os.Rename,
	openDir:    func(name string) (syncCloser, error) { return os.Open(name) },
}

// WriteFile writes data atomically; a directory fsync error means the content is in place but maybe not durable.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return osFileSystem.writeFile(path, data, perm)
}

func (fs fileSystem) writeFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := fs.createTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Chmod(perm); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := fs.rename(tmp.Name(), path); err != nil {
		return err
	}
	return fs.syncDir(dir)
}

// syncDir fsyncs a directory, persisting the entries just renamed into it.
func (fs fileSystem) syncDir(dir string) error {
	d, err := fs.openDir(dir)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		return errors.Join(err, d.Close())
	}
	return d.Close()
}
