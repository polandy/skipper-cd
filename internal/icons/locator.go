package icons

import (
	"path/filepath"

	"github.com/polandy/skipper-cd/internal/config"
)

// NewStackLocator resolves a stack's icon inputs from its directory in the clone.
func NewStackLocator(cfg *config.Config, stacks func() []config.Stack) StackLocator {
	return func(name string) (Request, bool) {
		// The NixOS pseudo-stack has no directory; auto-match the "nixos" slug.
		if name == config.ReservedStackName {
			return Request{Name: "nixos"}, true
		}
		// These pseudo-stacks are about the repo, so the git logo stands in.
		if name == config.ReservedConfigStackName || name == config.ReservedProjectDirStackName {
			return Request{Name: "git"}, true
		}
		for _, s := range stacks() {
			if s.Name == name {
				return Request{
					Name: s.Name,
					Slug: s.Icon,
					Dir:  filepath.Join(cfg.StacksBaseDir, s.Name),
				}, true
			}
		}
		return Request{}, false
	}
}
