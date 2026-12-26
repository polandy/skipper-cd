package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/imageref"
	"gopkg.in/yaml.v3"
)

// Environment variables that tell a hook what the deploy changes (ADR-0038).
const (
	hookEnvCommit       = "SKIPPER_COMMIT"
	hookEnvChangeKinds  = "SKIPPER_CHANGE_KINDS"
	hookEnvImageChanges = "SKIPPER_IMAGE_CHANGES"
	hookEnvUpdateLevel  = "SKIPPER_UPDATE_LEVEL"
)

// hookContextEnv describes the deploy to the stack's hooks; nil when it has none.
func (d *Deployer) hookContextEnv(ctx context.Context, run stackRun, cs changeSet, lastDeployedCommit string, otherMayRun bool) []string {
	if len(run.stack.Hooks.PreDeploy)+len(run.stack.Hooks.PostDeploy) == 0 {
		return nil
	}
	return []string{
		hookEnvCommit + "=" + run.commit,
		hookEnvChangeKinds + "=" + changeKinds(cs.fileChanges),
		hookEnvImageChanges + "=" + imageChangeLines(cs.imageChanges),
		hookEnvUpdateLevel + "=" + d.hookUpdateLevel(ctx, run, cs, lastDeployedCommit, otherMayRun),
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
func (d *Deployer) hookUpdateLevel(ctx context.Context, run stackRun, cs changeSet, lastDeployedCommit string, otherMayRun bool) string {
	level := imageref.LevelNone
	for _, c := range cs.imageChanges {
		step := imageref.Compare(c.Old, c.New)
		if step == imageref.LevelNone { // a changed line must never read as no change
			step = imageref.LevelUnknown
		}
		level = max(level, step)
	}
	switch {
	case otherMayRun,
		run.changedOverride != "",
		run.effective.hidesImages(),
		len(cs.imageChanges) > 0 && run.effective.pullsFloatingTag(),
		slices.Contains(cs.files, run.composePath) && d.deployedComposeHidImages(ctx, run.composePath, lastDeployedCommit):
		level = imageref.LevelUnknown
	}
	if level == imageref.LevelNone {
		return ""
	}
	return level.String()
}

// mayRunAnotherVersion reports containers that may not run the base commit's version, which the image lines compare with.
func (s *persistedState) mayRunAnotherVersion(stack, base string) bool {
	commits, recorded := s.PossiblyRunning[stack]
	return recorded && !slices.Equal(commits, []string{base})
}

// hidesImages reports whether an image can move without an image: line showing it, the merged override included; true without a parse.
func (cf *composeFile) hidesImages() bool { return cf.hiddenImage() != "" }

// hiddenImage says why an image can move without an image: line showing it, the merged override included, or "".
func (cf *composeFile) hiddenImage() string {
	if cf == nil {
		return "the compose file could not be parsed"
	}
	if cf.overrideUnknown {
		return "the compose override could not be parsed"
	}
	if built := cf.builtServices(); len(built) > 0 {
		return built[0] + " is built from a Dockerfile"
	}
	if len(cf.Include) > 0 {
		return "the compose file uses include:"
	}
	for _, name := range slices.Sorted(maps.Keys(cf.Services)) {
		svc := cf.Services[name]
		if svc.Extends != nil {
			return name + " uses extends:"
		}
		// An unhashed .env can move an interpolated tag, so any deploy may.
		if strings.Contains(svc.Image, "$") {
			return fmt.Sprintf("%s's image %s uses a variable", name, svc.Image)
		}
	}
	if cf.override == nil {
		return ""
	}
	if len(cf.override.Include) > 0 {
		return "the compose override uses include:"
	}
	return cf.override.hiddenImage()
}

// pullsFloatingTag reports a pulled image, the merged override included, whose tag is no version and not pinned by digest.
func (cf *composeFile) pullsFloatingTag() bool {
	if cf.override != nil && cf.override.pullsFloatingTag() {
		return true
	}
	return slices.ContainsFunc(cf.pullableServices(), func(service string) bool {
		_, tag, digest := imageref.Split(cf.Services[service].Image)
		_, versioned := imageref.ParseShape(tag)
		return digest == "" && !versioned
	})
}

// deployedComposeHidImages applies hidesImages to the previous revision, so a dropped include: or build: counts; true when unreadable.
func (d *Deployer) deployedComposeHidImages(ctx context.Context, composePath, commit string) bool {
	if d.commitReader == nil || commit == "" {
		return true
	}
	content, err := d.commitReader.FileAtCommit(ctx, commit, composePath)
	if err != nil {
		slog.Debug("could not read the previously deployed compose file, reporting an unclassifiable update level", "file", composePath, "err", err)
		return true
	}
	var previous composeFile
	if err := yaml.Unmarshal(content, &previous.File); err != nil {
		slog.Debug("could not parse the previously deployed compose file, reporting an unclassifiable update level", "file", composePath, "err", err)
		return true
	}
	return previous.hidesImages()
}
