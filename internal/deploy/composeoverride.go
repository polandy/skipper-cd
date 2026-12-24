// Override file: the second compose file compose loads by itself, which a restore must pass explicitly (ADR-0004).

package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// overrideFileNames are the names compose looks for beside the compose file; it loads the first that exists.
var overrideFileNames = []string{
	"compose.override.yml",
	"compose.override.yaml",
	"docker-compose.override.yml",
	"docker-compose.override.yaml",
}

// overrideAtCommit returns the override a deploy of the commit auto-loads, "" for none: a temp copy, or the file itself when Git does not hold it.
func (d *Deployer) overrideAtCommit(ctx context.Context, run stackRun, commit string) (path string, cleanup func(), err error) {
	noCleanup := func() {}
	dir := filepath.Dir(run.composePath)
	paths := make([]string, len(overrideFileNames))
	for i, name := range overrideFileNames {
		paths[i] = filepath.Join(dir, name)
	}

	var atCommit, atHead []string
	if d.inClone(run.composePath) {
		// An error is not "absent": the restore would remove the override's services.
		if atCommit, err = d.commitReader.FilesAtCommit(ctx, commit, paths); err != nil {
			return "", nil, fmt.Errorf("look for a compose override at the base commit: %w", err)
		}
		if atHead, err = d.commitReader.FilesAtCommit(ctx, "HEAD", paths); err != nil {
			return "", nil, fmt.Errorf("look for a compose override in the clone: %w", err)
		}
	}
	for _, path := range paths {
		if slices.Contains(atCommit, path) {
			content, err := d.commitReader.FileAtCommit(ctx, commit, path)
			if err != nil {
				return "", nil, fmt.Errorf("retrieve old compose override: %w", err)
			}
			return writeRestoredCompose("skipper-restored-override-*.yml", content)
		}
		if slices.Contains(atHead, path) {
			continue // added since the commit
		}
		_, err := os.Stat(path)
		if err == nil {
			return path, noCleanup, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, fmt.Errorf("look for a compose override: %w", err)
		}
	}
	return "", noCleanup, nil
}
