package deploy

import (
	"fmt"
	"sort"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/imageref"
)

// rollbackPolicyOf is the resolved policy; nil (unresolved) means RollbackAlways.
func rollbackPolicyOf(stack config.Stack) config.RollbackPolicy {
	if stack.Rollback == nil {
		return config.RollbackAlways
	}
	return *stack.Rollback
}

// updateBeyondPatch says why the image step exceeds a patch or pinned digest, or ""; the largest step decides, unclassifiable counts as too far (ADR-0074).
func updateBeyondPatch(cf *composeFile, previous serviceImageByName) string {
	if hidden := cf.hiddenImage(); hidden != "" {
		return unknownLevel(hidden)
	}
	worst, reason := imageref.LevelNone, ""
	for _, c := range imageChanges(cf.images(), previous) {
		if level := imageref.Compare(c.Old, c.New); level > worst {
			worst, reason = level, describeUpdate(c.Service, c.Old, c.New, level)
		}
	}
	if worst <= imageref.LevelPatch {
		return ""
	}
	return reason
}

func unknownLevel(why string) string { return why + ", so its update level is unknown" }

// describeUpdate renders one step: "postgres 15 -> 16 is a major update".
func describeUpdate(service, oldRef, newRef string, level imageref.Level) string {
	switch {
	case oldRef == "":
		return unknownLevel(service + " is a new service")
	case newRef == "":
		return unknownLevel(service + " was removed")
	case level == imageref.LevelUnknown:
		return fmt.Sprintf("%s %s -> %s is not a classifiable update", service, oldRef, newRef)
	}
	_, oldTag, _ := imageref.Split(oldRef)
	_, newTag, _ := imageref.Split(newRef)
	return fmt.Sprintf("%s %s -> %s is a %s update", service, oldTag, newTag, level)
}

// builtServices returns the names of the services with a build: section, sorted.
func (cf *composeFile) builtServices() []string {
	var names []string
	for name := range cf.buildSpecs() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
