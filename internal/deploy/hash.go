package deploy

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

// hashStackInputs is the single definition of a stack's tracked inputs (Invariant 2), shared by deploy and look-ahead; effective is cf with the override merged in, both nil for an unparseable compose file.
// refusal says why these inputs must not be deployed as a new version; they are then the ones an older skipper tracked.
func (d *Deployer) hashStackInputs(ctx context.Context, stack config.Stack, baseDir, repoDir, varsFile string, cf *composeFile) (hashes stackFileHashes, effective *composeFile, refusal, err error) {
	override, err := loadedOverride(stack, repoDir)
	if err != nil {
		return nil, nil, nil, err
	}
	var extra []string
	if cf != nil {
		effective = cf.withOverride(override)
		extra = effective.dockerfilePaths(repoDir)
	}
	composePath := filepath.Join(repoDir, compose.FileName)
	referenced, refusal := referencedComposeFiles(composePath, override)
	if refusal != nil {
		// An unchanged stack must compare equal to what was recorded for it.
		referenced = firstDocumentReferences(composePath, override)
		if first, err := compose.ParseFirstDocument(composePath); err == nil {
			effective = (&composeFile{File: *first}).withFirstDocumentOf(override)
			extra = effective.dockerfilePaths(repoDir)
		}
	}
	extra = append(extra, referenced...)
	hashes, err = computePerFileHashes(ctx, repoDir, stack.EnvFiles, stack.WatchDirs, varsFile, extra)
	if err != nil {
		return nil, nil, nil, err
	}
	d.addStackConfigHash(hashes, stack, baseDir)
	return hashes, effective, refusal, nil
}

// referencedComposeFiles returns what shapes the effective compose config beside the compose file: the override, if any, and the include:/extends: files of both.
// The error says why the files cannot be deployed as a new version; the list is then incomplete.
func referencedComposeFiles(composePath, override string) ([]string, error) {
	files, err := compose.ReferencedFiles(composePath)
	if override == "" {
		return files, err
	}
	more, overrideErr := compose.ReferencedFiles(override)
	return append(append(files, override), more...), cmp.Or(err, overrideErr)
}

// firstDocumentReferences is referencedComposeFiles as a skipper that ignored later documents saw it.
func firstDocumentReferences(composePath, override string) []string {
	files := compose.ReferencedFilesOfFirstDocuments(composePath)
	if override == "" {
		return files
	}
	return append(append(files, override), compose.ReferencedFilesOfFirstDocuments(override)...)
}

// ComposeRefusal says why the stack in dir must not be deployed as a new version, nil when it may.
func ComposeRefusal(stack config.Stack, dir string) error {
	override, err := loadedOverride(stack, dir)
	if err != nil {
		return err
	}
	_, refusal := referencedComposeFiles(filepath.Join(dir, compose.FileName), override)
	return refusal
}

// maxHashedFileBytes caps one hashed input so a giant file cannot stall the deploy mutex.
const maxHashedFileBytes = 64 << 20

// computePerFileHashes returns a SHA-256 per tracked file, vars_file included when set.
func computePerFileHashes(ctx context.Context, workDir string, envFiles []string, watchDirs []string, varsFile string, extraFiles []string) (stackFileHashes, error) {
	filePaths := append([]string{filepath.Join(workDir, compose.FileName)}, envFiles...)
	if varsFile != "" {
		filePaths = append(filePaths, varsFile)
	}
	filePaths = append(filePaths, extraFiles...)
	hashes := make(stackFileHashes)

	for _, path := range filePaths {
		hash, err := hashFile(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("hash file %s: %w", path, err)
		}
		hashes[path] = hash
	}

	for _, dir := range watchDirs {
		if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			hash, err := hashFile(ctx, path)
			if err != nil {
				return fmt.Errorf("hash file %s: %w", path, err)
			}
			hashes[path] = hash
			return nil
		}); err != nil {
			return nil, fmt.Errorf("walk watch_dir %s: %w", dir, err)
		}
	}

	return hashes, nil
}

// changedFiles returns the paths whose hash differs between current and last, including one present on only one side.
func changedFiles(current, last stackFileHashes) []string {
	var changed []string
	for path, hash := range current {
		if last[path] != hash {
			changed = append(changed, path)
		}
	}
	return append(changed, droppedInputs(current, last)...)
}

// droppedInputs returns the recorded paths that are no input anymore: deleted files and files the stack stopped using.
func droppedInputs(current, last stackFileHashes) []string {
	var dropped []string
	for path := range last {
		if _, ok := current[path]; !ok {
			dropped = append(dropped, path)
		}
	}
	return dropped
}

// hashFile follows a symlink (an env file may be a host secret behind one) but requires a regular target: a FIFO or device would block.
func hashFile(ctx context.Context, path string) (string, error) {
	file, err := regularfile.Open(path, regularfile.FollowLinks)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	hasher := sha256.New()
	n, err := io.Copy(hasher, ctxReader{ctx, io.LimitReader(file, maxHashedFileBytes+1)})
	if err != nil {
		return "", err
	}
	if n > maxHashedFileBytes {
		return "", regularfile.TooLarge(path, maxHashedFileBytes)
	}
	return fmt.Sprintf("%x", hasher.Sum(nil)), nil
}

// ctxReader stops between chunks once ctx is done, so shutdown is not held up by a large hash.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
