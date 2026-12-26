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

	"github.com/polandy/skipper-cd/internal/config"
)

// overrideFileNames are the names compose looks for beside the compose file; it loads the first that exists.
var overrideFileNames = []string{
	"compose.override.yml",
	"compose.override.yaml",
	"docker-compose.override.yml",
	"docker-compose.override.yaml",
}

// loadedOverride returns the override a deploy of the stack auto-loads from dir, "" for none; with a project directory compose gets -f and loads none.
func loadedOverride(stack config.Stack, dir string) (string, error) {
	if stack.ProjectDirectory != "" {
		return "", nil
	}
	for _, path := range overridePaths(dir) {
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("look for a compose override: %w", err)
		}
	}
	return "", nil
}

// changedOverride returns the first override file of dir among the changed paths, "" for none.
func changedOverride(changed []string, dir string) string {
	for _, path := range overridePaths(dir) {
		if slices.Contains(changed, path) {
			return path
		}
	}
	return ""
}

// changedOverrideInput is changedOverride, or else the first changed file the override pulls in.
func (r stackRun) changedOverrideInput(changed []string) string {
	if override := changedOverride(changed, filepath.Dir(r.composePath)); override != "" || r.effective == nil {
		return override
	}
	for _, path := range r.effective.overrideFiles {
		if slices.Contains(changed, path) {
			return path
		}
	}
	return ""
}

// overrideBeyondPatch says why what the override contributes leaves the update level unknown, or "" (ADR-0074).
func (r stackRun) overrideBeyondPatch() string {
	switch {
	case r.changedOverride != "":
		return filepath.Base(r.changedOverride) + " changed, so the update level is unknown"
	case r.effective == nil:
		return "" // updateBeyondPatch reports the unparsed compose file
	case r.effective.overrideUnknown:
		return "the compose override could not be parsed, so its update level is unknown"
	case r.effective.override == nil:
		return ""
	}
	// Compared with itself, only its builds can exceed a patch.
	return updateBeyondPatch(r.effective.override, r.effective.override.images())
}

// overrideAtCommit returns the override a deploy of the commit auto-loads, "" for none: a temp copy, or the file itself when Git does not hold it.
func (d *Deployer) overrideAtCommit(ctx context.Context, run stackRun, commit string) (path string, cleanup func(), err error) {
	noCleanup := func() {}
	dir := filepath.Dir(run.composePath)
	paths := overridePaths(dir)

	var atCommit, addedSince []string
	if d.inClone(run.composePath) {
		if atCommit, paths, addedSince, err = d.overridesInClone(ctx, commit, dir); err != nil {
			return "", nil, err
		}
	}
	for _, path := range paths {
		if slices.Contains(atCommit, path) {
			return d.composeFileAtCommit(ctx, "skipper-restored-override-*.yml", commit, path)
		}
		if slices.Contains(addedSince, path) {
			continue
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

// overridesInClone looks in the directory the commit reaches dir's files in: paths are the candidates, addedSince those the commit did not load from disk.
func (d *Deployer) overridesInClone(ctx context.Context, commit, dir string) (atCommit, paths, addedSince []string, err error) {
	var link unheldLink
	held, err := d.commitReader.DirAtCommit(ctx, commit, dir)
	if errors.As(err, &link) {
		return nil, overridePaths(link.UnheldTarget()), nil, nil // the linked directory, used as it is
	}
	if err != nil {
		return nil, nil, nil, fmt.Errorf("look for a compose override at the base commit: %w", err)
	}
	paths = overridePaths(held)
	// An error is not "absent": the restore would remove the override's services.
	if atCommit, err = d.commitReader.FilesAtCommit(ctx, commit, paths); err != nil {
		return nil, nil, nil, fmt.Errorf("look for a compose override at the base commit: %w", err)
	}
	now, err := d.commitReader.DirAtCommit(ctx, "HEAD", held)
	switch {
	case errors.As(err, &link) || (err == nil && now != held):
		return atCommit, paths, paths, nil // the change linked the directory away: nothing on disk there is the old version's
	case err != nil:
		return nil, nil, nil, fmt.Errorf("look for a compose override in the clone: %w", err)
	}
	if addedSince, err = d.commitReader.FilesAtCommit(ctx, "HEAD", paths); err != nil {
		return nil, nil, nil, fmt.Errorf("look for a compose override in the clone: %w", err)
	}
	return atCommit, paths, addedSince, nil
}

func overridePaths(dir string) []string {
	paths := make([]string, len(overrideFileNames))
	for i, name := range overrideFileNames {
		paths[i] = filepath.Join(dir, name)
	}
	return paths
}
