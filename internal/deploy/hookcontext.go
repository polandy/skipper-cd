package deploy

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/imageref"
)

// Environment variables that tell a hook what the deploy changes (ADR-0038).
const (
	hookEnvCommit       = "SKIPPER_COMMIT"
	hookEnvChangeKinds  = "SKIPPER_CHANGE_KINDS"
	hookEnvImageChanges = "SKIPPER_IMAGE_CHANGES"
	hookEnvUpdateLevel  = "SKIPPER_UPDATE_LEVEL"
)

// hookContextEnv describes the deploy to the stack's hooks; nil when it has none.
func (d *Deployer) hookContextEnv(ctx context.Context, run stackRun, cf *composeFile, cs changeSet, envFiles map[string]bool) []string {
	if len(run.stack.Hooks.PreDeploy)+len(run.stack.Hooks.PostDeploy) == 0 {
		return nil
	}
	return []string{
		hookEnvCommit + "=" + d.headCommit(ctx),
		hookEnvChangeKinds + "=" + changeKinds(cs.fileChanges),
		hookEnvImageChanges + "=" + imageChangeLines(cs.imageChanges),
		hookEnvUpdateLevel + "=" + hookUpdateLevel(run.composePath, cf, cs, envFiles),
	}
}

// changeKinds lists the distinct change kinds, sorted and comma-separated.
func changeKinds(changes []events.FileChange) string {
	kinds := make([]string, 0, len(changes))
	for _, c := range changes {
		kinds = append(kinds, c.Kind)
	}
	slices.Sort(kinds)
	return strings.Join(slices.Compact(kinds), ",")
}

// imageChangeLines renders one "service=old->new" line per change; a side is empty for a new or removed service.
func imageChangeLines(changes []events.ServiceImageChange) string {
	lines := make([]string, 0, len(changes))
	for _, c := range changes {
		lines = append(lines, c.Service+"="+c.Old+"->"+c.New)
	}
	return strings.Join(lines, "\n")
}

// hookUpdateLevel names the largest image step, or "" when no image can change.
func hookUpdateLevel(composePath string, cf *composeFile, cs changeSet, envFiles map[string]bool) string {
	level := imageref.LevelNone
	for _, c := range cs.imageChanges {
		level = max(level, imageref.Compare(c.Old, c.New))
	}
	if mayMoveImageUnseen(composePath, cf, cs.files, envFiles) {
		level = imageref.LevelUnknown
	}
	if level == imageref.LevelNone {
		return ""
	}
	return level.String()
}

// mayMoveImageUnseen reports whether the deploy can change an image without an image: line showing it, so a backup hook never skips on a wrong guess.
func mayMoveImageUnseen(composePath string, cf *composeFile, changed []string, envFiles map[string]bool) bool {
	if cf == nil || len(cf.builtServices()) > 0 {
		return true
	}
	envCanMoveImage := cf.readsImagesElsewhere()
	for _, image := range cf.images() {
		envCanMoveImage = envCanMoveImage || strings.Contains(image, "$")
	}
	referenced := compose.ReferencedFiles(filepath.Clean(composePath))
	return slices.ContainsFunc(changed, func(path string) bool {
		return (envCanMoveImage && envFiles[path]) || slices.Contains(referenced, path)
	})
}

// readsImagesElsewhere reports include: or extends:, whose images the parsed file does not show.
func (cf *composeFile) readsImagesElsewhere() bool {
	if len(cf.Include) > 0 {
		return true
	}
	for _, svc := range cf.Services {
		if svc.Extends != nil {
			return true
		}
	}
	return false
}
