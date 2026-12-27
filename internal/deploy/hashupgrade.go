// Input-set upgrade: a hold stored before skipper tracked today's inputs must not read them as a push (ADR-0062).

package deploy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
)

// holdInputsMark starts the fingerprint of a stack hold over today's input set; one without it is from a skipper that tracked fewer inputs.
const holdInputsMark = "inputs2:"

// holdFingerprint is the form a stack's hold stores an input fingerprint in.
func holdFingerprint(fingerprint string) string {
	return holdInputsMark + fingerprint
}

// upgradeHold moves an older skipper's hold to today's input set when hashes, the inputs read at the stack's turn, still hold its content; any other hold stays as it is.
func (d *Deployer) upgradeHold(ctx context.Context, stack config.Stack, baseDir, varsFile string, hashes stackFileHashes, state *persistedState) error {
	h, held := state.heldFor(stack.Name)
	if !held || strings.HasPrefix(h.Fingerprint, holdInputsMark) {
		return nil
	}
	older, err := olderHashes(ctx, stack, baseDir, varsFile, hashes)
	if err != nil {
		return fmt.Errorf("compare the held change with its inputs: %w", err)
	}
	if older.fingerprint() != h.Fingerprint {
		return nil
	}
	current := hashes.fingerprint()
	d.upgradePending(stack.Name, h.Fingerprint, current)
	h.Fingerprint = holdFingerprint(current)
	state.hold(stack.Name, h)
	return nil
}

// olderHashes reduces hashes to the inputs an older skipper tracked, so both sets come from one read.
func olderHashes(ctx context.Context, stack config.Stack, baseDir, varsFile string, hashes stackFileHashes) (stackFileHashes, error) {
	repoDir := filepath.Join(baseDir, stack.Name)
	composePath := filepath.Join(repoDir, compose.FileName)
	tracked := slices.Concat(stack.EnvFiles, compose.ReferencedFiles(composePath))
	tracked = append(tracked, composePath, varsFile, filepath.Join(baseDir, config.RepoConfigFileName))

	older := stackFileHashes{}
	if cf, err := parseDeclaredComposeFile(composePath); err == nil { // the deploy reports a parse error
		dockerfiles, misread := olderDockerfilePaths(cf, repoDir)
		tracked = append(tracked, dockerfiles...)
		for _, path := range misread {
			hash, err := hashFile(ctx, path)
			if err != nil {
				return nil, fmt.Errorf("hash file %s: %w", path, err)
			}
			older[path] = hash
		}
	}
	for path, hash := range hashes {
		watched := slices.ContainsFunc(stack.WatchDirs, func(dir string) bool {
			_, inside := RelToDir(dir, path)
			return inside
		})
		if watched || slices.Contains(tracked, path) {
			older[path] = hash
		}
	}
	return older, nil
}

// olderDockerfilePaths returns the Dockerfiles an older skipper tracked, without the override's; misread are files it found by joining an absolute context to the stack directory.
func olderDockerfilePaths(cf *composeFile, repoDir string) (dockerfiles, misread []string) {
	for _, spec := range cf.buildSpecs() {
		if !filepath.IsAbs(spec.context) || filepath.IsAbs(spec.dockerfile) {
			dockerfiles = append(dockerfiles, dockerfilePath(repoDir, spec))
			continue
		}
		path := filepath.Join(repoDir, spec.context, spec.dockerfile)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			misread = append(misread, path)
		}
	}
	return dockerfiles, misread
}

// upgradePending moves the stack's record of the same change along, so Since stays; the next note reads the change anew.
func (d *Deployer) upgradePending(stack, older, current string) {
	next := d.CurrentPending()
	record, ok := next[stack]
	if !ok || older == current || record.Fingerprint != older {
		return
	}
	record.Fingerprint, record.Incomplete = current, true
	next[stack] = record
	d.publishPending(next)
}
