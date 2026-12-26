// Input-set upgrade: a hold stored before skipper tracked today's inputs must not read them as a push (ADR-0062).

package deploy

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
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

// upgradeHolds moves each hold of an older skipper whose inputs are unchanged to today's input set; any other hold stays as it is.
func (d *Deployer) upgradeHolds(ctx context.Context, cfg *config.Config, state *persistedState) {
	for _, stack := range cfg.Stacks {
		h, held := state.heldFor(stack.Name)
		if !held || strings.HasPrefix(h.Fingerprint, holdInputsMark) {
			continue
		}
		older, current, err := d.olderAndCurrentFingerprint(ctx, stack, cfg.StacksBaseDir, cfg.VarsFile)
		if err != nil {
			slog.Warn("could not compare a held change with its inputs", "stack", stack.Name, "err", err)
			continue
		}
		if older != h.Fingerprint {
			continue
		}
		d.upgradePending(stack.Name, older, current)
		h.Fingerprint = holdFingerprint(current)
		state.hold(stack.Name, h)
	}
}

// olderAndCurrentFingerprint returns the stack's fingerprint over the inputs an older skipper tracked and over today's.
func (d *Deployer) olderAndCurrentFingerprint(ctx context.Context, stack config.Stack, baseDir, varsFile string) (older, current string, err error) {
	repoDir := filepath.Join(baseDir, stack.Name)
	composePath := filepath.Join(repoDir, compose.FileName)
	cf, _ := parseComposeFile(composePath) // the deploy reports a parse error

	extra := compose.ReferencedFiles(composePath)
	if cf != nil {
		extra = append(extra, olderDockerfilePaths(cf, repoDir)...)
	}
	olderHashes, err := computePerFileHashes(ctx, repoDir, stack.EnvFiles, stack.WatchDirs, varsFile, extra)
	if err != nil {
		return "", "", err
	}
	d.addStackConfigHash(olderHashes, stack, baseDir)

	hashes, _, err := d.hashStackInputs(ctx, stack, baseDir, repoDir, varsFile, cf)
	if err != nil {
		return "", "", err
	}
	return olderHashes.fingerprint(), hashes.fingerprint(), nil
}

// olderDockerfilePaths resolves the Dockerfiles as an older skipper did: without the override, and an absolute context below the stack directory.
func olderDockerfilePaths(cf *composeFile, repoDir string) []string {
	var paths []string
	for _, spec := range cf.buildSpecs() {
		path := filepath.Clean(spec.dockerfile)
		if !filepath.IsAbs(path) {
			path = filepath.Join(repoDir, spec.context, path)
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			paths = append(paths, path)
		}
	}
	return paths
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
